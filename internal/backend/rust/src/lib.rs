//! Rust implementation of the monitor backend native module.

#![allow(non_snake_case, clippy::too_many_arguments, clippy::type_complexity)]

mod api;
mod bsatn;
mod derive;
mod game;
mod hub;
mod model;
#[rustfmt::skip]
mod mygo;
mod protocol;
mod query;
mod region;
mod schema;
mod static_parse;
mod store;
mod traffic;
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

    fn env_secs(name: &str, default: u64) -> u64 {
        std::env::var(name)
            .ok()
            .and_then(|s| s.parse().ok())
            .unwrap_or(default)
    }

    fn traffic_names() -> Vec<String> {
        let raw = std::env::var("BITCRAFT_LIVE_USERS")
            .or_else(|_| std::env::var("BITCRAFT_LIVE_USER"))
            .unwrap_or_else(|_| "Maplesugar".to_string());
        let names: Vec<String> = raw
            .split(',')
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(str::to_string)
            .collect();
        if names.is_empty() {
            vec!["Maplesugar".to_string()]
        } else {
            names
        }
    }

    fn scenario_fetch(name: &str) -> Fetch {
        let mut f = Fetch {
            health: true,
            satiation: true,
            current: true,
            passive: true,
            placeables: true,
            spawns: false,
        };
        match name {
            "default" | "default2" => {}
            "spawns" => f.spawns = true,
            "no_health" => f.health = false,
            "no_satiation" => f.satiation = false,
            "no_current" => f.current = false,
            "no_passive" => f.passive = false,
            "no_placeables" => f.placeables = false,
            "minimal" => {
                f.health = false;
                f.satiation = false;
                f.current = false;
                f.passive = false;
                f.placeables = false;
            }
            other => panic!("unknown traffic scenario {other}"),
        }
        f
    }

    // Opt-in relay traffic measurement. Set BITCRAFT_LIVE_USERS and optionally
    // BITCRAFT_LIVE_CACHE, BITCRAFT_TRAFFIC_SCENARIOS, BITCRAFT_TRAFFIC_SETTLE
    // and BITCRAFT_TRAFFIC_WINDOW, then run the ignored live_traffic test.
    #[test]
    #[ignore]
    fn live_traffic() {
        let rt = tokio::runtime::Builder::new_multi_thread()
            .enable_all()
            .build()
            .unwrap();
        let names = traffic_names();
        let cache = std::env::var("BITCRAFT_LIVE_CACHE").unwrap_or_else(|_| {
            format!("{}/../../../.mygo/test-cache", env!("CARGO_MANIFEST_DIR"))
        });
        let verbose = std::env::var("BITCRAFT_LIVE_LOG").is_ok();
        let api = Api::new("BitCraft_Monitor/traffic-test");
        let mut accounts = Vec::new();
        for name in &names {
            let found = rt
                .block_on(api.search(name))
                .unwrap_or_else(|e| panic!("search {name}: {e}"));
            let player = found
                .iter()
                .find(|p| p.username.eq_ignore_ascii_case(name))
                .or_else(|| found.first())
                .unwrap_or_else(|| panic!("no player found for {name}"));
            eprintln!(
                "found {} id={} region={} online_search={}",
                player.username, player.entity_id, player.region, player.signed_in
            );
            accounts.push(Account {
                entity_id: player.entity_id,
                username: player.username.clone(),
                region: player.region,
                asset_regions: Vec::new(),
                window_key: String::new(),
            });
        }
        let on_events: EventCallback = Arc::new(|_| Ok(()));
        let on_accounts: AccountsCallback = Arc::new(|_| Ok(()));
        let on_log: LogCallback = Arc::new(move |level, msg| {
            if verbose {
                eprintln!("log[{level}] {msg}");
            }
            Ok(())
        });
        let cfg = Config {
            cache_dir: cache,
            user_agent: "BitCraft_Monitor/traffic-test".into(),
        };
        let hub = Hub::new(
            cfg,
            accounts.clone(),
            on_events,
            on_accounts,
            on_log,
            rt.handle().clone(),
        );
        hub.start();
        let settle = env_secs("BITCRAFT_TRAFFIC_SETTLE", 18);
        let window = env_secs("BITCRAFT_TRAFFIC_WINDOW", 30);
        let scenarios: Vec<String> = std::env::var("BITCRAFT_TRAFFIC_SCENARIOS")
            .unwrap_or_else(|_| {
                "default,spawns,no_health,no_satiation,no_current,no_passive,no_placeables,default2"
                    .to_string()
            })
            .split(',')
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(str::to_string)
            .collect();
        rt.block_on(async {
            let start = std::time::Instant::now();
            loop {
                let snap = hub.snapshot();
                let ready = snap.accounts.len() == names.len()
                    && snap.r#static == StaticState::StaticReady
                    && snap
                        .accounts
                        .iter()
                        .all(|a| a.connected && a.has_data);
                if ready {
                    break;
                }
                if start.elapsed() > Duration::from_secs(180) {
                    eprintln!(
                        "not ready after 180s: relay={:?} static={:?} accounts={}",
                        snap.relay,
                        snap.r#static,
                        snap.accounts.len()
                    );
                    for a in &snap.accounts {
                        eprintln!(
                            "  pending {} region={} connected={} has_data={} online={}",
                            a.username, a.region, a.connected, a.has_data, a.online
                        );
                    }
                    panic!("live traffic test did not become ready");
                }
                tokio::time::sleep(Duration::from_secs(1)).await;
            }
            let snap = hub.snapshot();
            let stored = hub.inner.lock().unwrap().accounts.clone();
            eprintln!(
                "ready after {:.1}s accounts={} relay={:?}",
                start.elapsed().as_secs_f64(),
                snap.accounts.len(),
                snap.relay
            );
            for a in &snap.accounts {
                let extra = stored
                    .iter()
                    .find(|s| s.entity_id == a.entity_id)
                    .map(|s| s.asset_regions.clone())
                    .unwrap_or_default();
                let current = match &a.current {
                    Some(c) => format!(
                        "type={} value={:.0}/{:.0}",
                        c.action_type, c.value, c.max
                    ),
                    None => "none".to_string(),
                };
                eprintln!(
                    "account {} id={} region={} asset_regions={:?} online={} current=[{}] passive={} placeables={} buffs={}",
                    a.username,
                    a.entity_id,
                    a.region,
                    extra,
                    a.online,
                    current,
                    a.passive.len(),
                    a.placeables.len(),
                    a.buffs.len()
                );
            }
            {
                let regions: Vec<(i64, Arc<crate::region::RegionShared>)> = {
                    let inner = hub.inner.lock().unwrap();
                    inner.regions.iter().map(|(r, reg)| (*r, reg.clone())).collect()
                };
                for a in &snap.accounts {
                    let Some(c) = &a.current else { continue };
                    let Some((_, reg)) = regions.iter().find(|(r, _)| *r == a.region) else {
                        continue;
                    };
                    let inner = reg.inner.lock().unwrap();
                    let craft_project = inner.store.craft_project(a.entity_id);
                    if c.action_type == crate::model::ACTION_CRAFT {
                        eprintln!(
                            "craft owner={} target={} recipe={} value={:.0}/{:.0} craft_project={:?}",
                            a.entity_id, c.target, c.recipe_id, c.value, c.max, craft_project
                        );
                    }
                }
            }
            let mut snapshot_us = Vec::with_capacity(100);
            for _ in 0..100 {
                let started = std::time::Instant::now();
                std::hint::black_box(hub.snapshot());
                snapshot_us.push(started.elapsed().as_micros());
            }
            snapshot_us.sort_unstable();
            eprintln!(
                "snapshot_us p50={} p95={} max={}",
                snapshot_us[50], snapshot_us[95], snapshot_us[99]
            );
            eprintln!("=== traffic setup (initial sync, before reset) ===");
            eprintln!("{}", hub.traffic.report());
            for name in &scenarios {
                hub.set_fetch(scenario_fetch(name));
                tokio::time::sleep(Duration::from_secs(settle)).await;
                hub.traffic.reset();
                tokio::time::sleep(Duration::from_secs(window)).await;
                let (rx, tx) = hub.traffic.totals();
                eprintln!(
                    "=== traffic scenario {name} window={window}s rx={rx} tx={tx} ==="
                );
                eprintln!("{}", hub.traffic.report());
            }
        });
        hub.stop();
        std::thread::sleep(Duration::from_millis(300));
    }
}
