//! Rust implementation of the monitor backend native module.

#![allow(
    dead_code,
    non_snake_case,
    clippy::too_many_arguments,
    clippy::type_complexity
)]

mod api;
mod bsatn;
mod derive;
mod game;
mod hub;
mod model;
mod mygo;
mod protocol;
mod query;
mod region;
mod schema;
mod static_parse;
mod store;
mod translate;
mod value;

use hub::Hub;
use mygo::*;
use std::sync::{Arc, Mutex};

pub fn make_backend() -> Result<Arc<dyn Backend>, Error> {
    let rt = tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .thread_name("bitcraft-backend")
        .build()
        .map_err(|e| Error::other(format!("tokio runtime: {e}")))?;
    Ok(Arc::new(NativeBackend {
        rt,
        hub: Mutex::new(None),
        pending_fetch: Mutex::new(None),
        pending_locale: Mutex::new(None),
        pending_ping: Mutex::new(None),
    }))
}

struct NativeBackend {
    rt: tokio::runtime::Runtime,
    hub: Mutex<Option<Arc<Hub>>>,
    pending_fetch: Mutex<Option<Fetch>>,
    pending_locale: Mutex<Option<String>>,
    pending_ping: Mutex<Option<i64>>,
}

impl NativeBackend {
    fn hub(&self) -> Option<Arc<Hub>> {
        self.hub.lock().unwrap().clone()
    }
}

impl Backend for NativeBackend {
    fn start(
        &self,
        cfg: Config,
        accounts: Vec<Account>,
        on_events: Arc<dyn Fn(Vec<Event>) -> Result<(), Error> + Send + Sync>,
        on_accounts: Arc<dyn Fn(Vec<Account>) -> Result<(), Error> + Send + Sync>,
        on_log: Arc<dyn Fn(i64, String) -> Result<(), Error> + Send + Sync>,
    ) -> Box<dyn Closer> {
        if let Some(old) = self.hub.lock().unwrap().take() {
            old.stop();
        }
        let hub = Hub::new(
            cfg,
            accounts,
            on_events,
            on_accounts,
            on_log,
            self.rt.handle().clone(),
        );
        if let Some(f) = self.pending_fetch.lock().unwrap().clone() {
            hub.set_fetch(f);
        }
        if let Some(loc) = self.pending_locale.lock().unwrap().clone() {
            hub.set_game_locale(loc);
        }
        if let Some(ms) = *self.pending_ping.lock().unwrap() {
            hub.set_ping_interval_millis(ms);
        }
        *self.hub.lock().unwrap() = Some(hub.clone());
        hub.start();
        closer(move || {
            hub.stop();
        })
    }

    fn snapshot(&self) -> Snapshot {
        match self.hub() {
            Some(hub) => hub.snapshot(),
            None => Snapshot {
                now_micros: store::now_micros(),
                relay: RelayState::RelayConnecting,
                r#static: StaticState::StaticLoading,
                ..Default::default()
            },
        }
    }

    fn catalog(&self) -> Catalog {
        match self.hub() {
            Some(hub) => hub.catalog(),
            None => Catalog::default(),
        }
    }

    fn accounts(&self) -> Vec<Account> {
        match self.hub() {
            Some(hub) => hub.accounts(),
            None => Vec::new(),
        }
    }

    fn add_account(&self, p: Player) -> bool {
        match self.hub() {
            Some(hub) => hub.add_account(p),
            None => false,
        }
    }

    fn remove_account(&self, id: u64) {
        if let Some(hub) = self.hub() {
            hub.remove_account(id);
        }
    }

    fn set_account_window_key(&self, id: u64, key: String) {
        if let Some(hub) = self.hub() {
            hub.set_account_window_key(id, key);
        }
    }

    fn move_account(&self, id: u64, to: i64) -> bool {
        match self.hub() {
            Some(hub) => hub.move_account(id, to),
            None => false,
        }
    }

    fn set_fetch(&self, f: Fetch) {
        *self.pending_fetch.lock().unwrap() = Some(f.clone());
        if let Some(hub) = self.hub() {
            hub.set_fetch(f);
        }
    }

    fn set_game_locale(&self, locale: String) {
        *self.pending_locale.lock().unwrap() = Some(locale.clone());
        if let Some(hub) = self.hub() {
            hub.set_game_locale(locale);
        }
    }

    fn set_ping_interval_millis(&self, ms: i64) {
        *self.pending_ping.lock().unwrap() = Some(ms);
        if let Some(hub) = self.hub() {
            hub.set_ping_interval_millis(ms);
        }
    }

    fn search(&self, ctx: &Context, query: String) -> Result<Vec<Player>, Error> {
        ctx.check()?;
        let Some(hub) = self.hub() else {
            return Ok(Vec::new());
        };
        let res = self.rt.block_on(hub.api.search(&query));
        ctx.check()?;
        res.map_err(Error::other)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::api::Api;
    use crate::hub::{AccountsCallback, EventCallback, LogCallback};
    use std::time::Duration;

    #[test]
    #[ignore]
    fn live_hub_snapshot() {
        let rt = tokio::runtime::Builder::new_multi_thread()
            .enable_all()
            .build()
            .unwrap();
        let api = Api::new("BitCraft_Monitor/test");
        let player = rt
            .block_on(api.search("Maplesugar"))
            .unwrap()
            .into_iter()
            .next()
            .expect("search result");
        eprintln!("player: {player:?}");
        let on_events: EventCallback = Arc::new(|events| {
            eprintln!("events: {}", events.len());
            Ok(())
        });
        let on_accounts: AccountsCallback = Arc::new(|accounts| {
            eprintln!("accounts callback: {}", accounts.len());
            Ok(())
        });
        let on_log: LogCallback = Arc::new(|level, msg| {
            eprintln!("log[{level}] {msg}");
            Ok(())
        });
        let cfg = Config {
            cache_dir: "P:/GitHub/BitCraft_Monitor/.mygo/test-cache".into(),
            user_agent: "BitCraft_Monitor/test".into(),
        };
        let account = Account {
            entity_id: player.entity_id,
            username: player.username.clone(),
            region: player.region,
            asset_regions: Vec::new(),
            window_key: String::new(),
        };
        let hub = Hub::new(
            cfg,
            vec![account],
            on_events,
            on_accounts,
            on_log,
            rt.handle().clone(),
        );
        hub.start();
        rt.block_on(async {
            for i in 0..12 {
                tokio::time::sleep(Duration::from_secs(1)).await;
                let snap = hub.snapshot();
                let acc = snap.accounts.first().unwrap();
                eprintln!(
                    "tick {i}: relay={:?} static={:?} connected={} has_data={} online={} current={:?}",
                    snap.relay, snap.r#static, acc.connected, acc.has_data, acc.online, acc.current
                );
                if acc.has_data {
                    let cat = hub.catalog();
                    eprintln!(
                        "catalog: recipes={} items={} buffs={} buildings={} size={}",
                        cat.recipes.len(),
                        cat.items.len(),
                        cat.buffs.len(),
                        cat.buildings.len(),
                        cat.recipes.len() + cat.items.len()
                    );
                    if acc.has_data && snap.r#static == StaticState::StaticReady {
                        break;
                    }
                }
            }
        });
        hub.stop();
        std::thread::sleep(Duration::from_millis(200));
    }
}
