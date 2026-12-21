//! Rust implementation of the monitor backend native module.

mod bsatn;
mod mygo;
mod protocol;
mod schema;
mod value;

use mygo::*;
use std::sync::{Arc, Mutex};

pub fn make_backend() -> Result<Arc<dyn Backend>, Error> {
    Ok(Arc::new(NativeBackend::default()))
}

#[derive(Default)]
struct NativeBackend {
    accounts: Mutex<Vec<Account>>,
    cfg: Mutex<Config>,
}

impl Backend for NativeBackend {
    fn start(
        &self,
        cfg: Config,
        accounts: Vec<Account>,
        _on_events: Arc<dyn Fn(Vec<Event>) -> Result<(), Error> + Send + Sync>,
        _on_accounts: Arc<dyn Fn(Vec<Account>) -> Result<(), Error> + Send + Sync>,
        on_log: Arc<dyn Fn(i64, String) -> Result<(), Error> + Send + Sync>,
    ) -> Box<dyn Closer> {
        *self.cfg.lock().unwrap() = cfg;
        *self.accounts.lock().unwrap() = accounts;
        let _ = on_log(2, "backend started".to_string());
        closer(|| {})
    }

    fn snapshot(&self) -> Snapshot {
        Snapshot {
            now_micros: now_micros(),
            relay: RelayState::RelayConnecting,
            r#static: StaticState::StaticLoading,
            accounts: Vec::new(),
            ..Default::default()
        }
    }

    fn catalog(&self) -> Catalog {
        Catalog::default()
    }

    fn accounts(&self) -> Vec<Account> {
        self.accounts.lock().unwrap().clone()
    }

    fn add_account(&self, p: Player) -> bool {
        let mut accounts = self.accounts.lock().unwrap();
        if accounts.iter().any(|a| a.entity_id == p.entity_id) {
            return false;
        }
        accounts.push(Account {
            entity_id: p.entity_id,
            username: p.username,
            region: p.region,
            ..Default::default()
        });
        true
    }

    fn remove_account(&self, id: u64) {
        self.accounts.lock().unwrap().retain(|a| a.entity_id != id);
    }

    fn set_account_window_key(&self, id: u64, key: String) {
        for a in self.accounts.lock().unwrap().iter_mut() {
            if a.entity_id == id {
                a.window_key = key.clone();
            }
        }
    }

    fn move_account(&self, id: u64, to: i64) -> bool {
        let mut accounts = self.accounts.lock().unwrap();
        let Some(from) = accounts.iter().position(|a| a.entity_id == id) else {
            return false;
        };
        let acc = accounts.remove(from);
        let to = to.clamp(0, accounts.len() as i64) as usize;
        if to == from {
            accounts.insert(from, acc);
            return false;
        }
        accounts.insert(to, acc);
        true
    }

    fn set_fetch(&self, _f: Fetch) {}
    fn set_game_locale(&self, _locale: String) {}
    fn set_ping_interval_millis(&self, _ms: i64) {}

    fn search(&self, _ctx: &Context, _query: String) -> Result<Vec<Player>, Error> {
        Ok(Vec::new())
    }
}

fn now_micros() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_micros() as i64)
        .unwrap_or(0)
}
