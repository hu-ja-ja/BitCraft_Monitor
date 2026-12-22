//! Backend hub: accounts, regions, static data, translations and lifecycle.

use crate::api::Api;
use crate::game::*;
use crate::mygo::{Account, Config, Event, Fetch, Player, RelayState, Snapshot, StaticState};
use crate::protocol::is_decode_error;
use crate::schema::SchemaCache;
use crate::static_parse::*;
use crate::store::{now_micros, Store, TableUpdate};
use crate::traffic::Traffic;
use crate::translate::{
    corrected_overrides, load_game_text, valid_game_locale, GameText, TranslationCorrection,
};
use std::collections::{HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::sync::watch;

pub type EventCallback = Arc<dyn Fn(Vec<Event>) -> Result<(), crate::mygo::Error> + Send + Sync>;
pub type AccountsCallback =
    Arc<dyn Fn(Vec<Account>) -> Result<(), crate::mygo::Error> + Send + Sync>;
pub type LogCallback = Arc<dyn Fn(i64, String) -> Result<(), crate::mygo::Error> + Send + Sync>;

#[derive(Clone)]
pub struct TranslationState {
    pub locale: String,
    pub base: Option<Arc<GameText>>,
    pub overrides: Arc<HashMap<String, String>>,
    pub corrections: HashMap<u64, TranslationCorrection>,
}

impl Default for TranslationState {
    fn default() -> Self {
        TranslationState {
            locale: "en".into(),
            base: None,
            overrides: Arc::new(HashMap::new()),
            corrections: HashMap::new(),
        }
    }
}

pub struct HubInner {
    pub accounts: Vec<Account>,
    pub regions: HashMap<i64, Arc<crate::region::RegionShared>>,
    pub ports: HashMap<i64, i64>,
    pub names: HashMap<i64, String>,
    pub fetch: Fetch,
    pub global_identities: HashMap<u64, String>,
    pub global_live: bool,
    pub global_region_at: HashMap<u64, Instant>,
    pub static_base: Option<Arc<StaticData>>,
    pub static_view: Option<Arc<StaticData>>,
    pub static_state: StaticState,
    pub static_err: String,
    pub translation: TranslationState,
    pub catalog_version: i64,
    pub text_seq: i64,
}

pub struct Hub {
    pub cache_dir: PathBuf,
    pub user_agent: String,
    pub http: reqwest::Client,
    pub schemas: SchemaCache,
    pub api: Api,
    pub handle: tokio::runtime::Handle,
    pub on_events: EventCallback,
    pub on_accounts: AccountsCallback,
    pub on_log: LogCallback,
    pub stop_tx: watch::Sender<bool>,
    pub inner: Mutex<HubInner>,
    pub server_offset_micros: AtomicI64,
    pub clock_synced: AtomicBool,
    clock_mu: Mutex<ClockState>,
    pub ping_every_ms: AtomicI64,
    pub static_fetches: AtomicI64,
    pub dials: AtomicI64,
    pub subscribes: AtomicI64,
    pub bytes_read: AtomicI64,
    pub traffic: Arc<Traffic>,
    pub global_reload: tokio::sync::Notify,
    pub static_rebuild_lock: Mutex<()>,
}

#[derive(Default)]
struct ClockState {
    running: bool,
    at: Option<Instant>,
}

impl Hub {
    pub fn new(
        cfg: Config,
        accounts: Vec<Account>,
        on_events: EventCallback,
        on_accounts: AccountsCallback,
        on_log: LogCallback,
        handle: tokio::runtime::Handle,
    ) -> Arc<Hub> {
        let cache_dir = PathBuf::from(&cfg.cache_dir);
        let user_agent = if cfg.user_agent.is_empty() {
            "BitCraft_Monitor/0.1 (+https://github.com/hu-ja-ja/BitCraft_Monitor)".into()
        } else {
            cfg.user_agent.clone()
        };
        let http = reqwest::Client::builder()
            .timeout(Duration::from_secs(20))
            .build()
            .unwrap_or_default();
        let api = Api::new(&user_agent);
        let (stop_tx, _) = watch::channel(false);
        let mut inner = HubInner {
            accounts,
            regions: HashMap::new(),
            ports: HashMap::new(),
            names: HashMap::new(),
            fetch: Fetch {
                health: true,
                satiation: true,
                current: true,
                passive: true,
                placeables: true,
                spawns: true,
            },
            global_identities: HashMap::new(),
            global_live: false,
            global_region_at: HashMap::new(),
            static_base: None,
            static_view: None,
            static_state: StaticState::StaticLoading,
            static_err: String::new(),
            translation: TranslationState::default(),
            catalog_version: 0,
            text_seq: 0,
        };
        let static_path = cache_dir.join("static.json");
        if let Some(s) = load_static_cache(&static_path) {
            let complete = static_complete(&s);
            let arc = Arc::new(s);
            inner.static_base = Some(arc.clone());
            inner.static_view = Some(arc);
            inner.static_state = if complete {
                StaticState::StaticReady
            } else {
                StaticState::StaticLoading
            };
            inner.catalog_version = 1;
        }
        Arc::new(Hub {
            cache_dir,
            user_agent,
            http,
            schemas: SchemaCache::new(),
            api,
            handle,
            on_events,
            on_accounts,
            on_log,
            stop_tx,
            inner: Mutex::new(inner),
            server_offset_micros: AtomicI64::new(0),
            clock_synced: AtomicBool::new(false),
            clock_mu: Mutex::new(ClockState::default()),
            ping_every_ms: AtomicI64::new(30_000),
            static_fetches: AtomicI64::new(0),
            dials: AtomicI64::new(0),
            subscribes: AtomicI64::new(0),
            bytes_read: AtomicI64::new(0),
            traffic: Arc::new(Traffic::default()),
            global_reload: tokio::sync::Notify::new(),
            static_rebuild_lock: Mutex::new(()),
        })
    }

    pub fn log(&self, level: i64, msg: impl Into<String>) {
        let _ = (self.on_log)(level, msg.into());
    }

    pub fn stopped(&self) -> bool {
        *self.stop_tx.borrow()
    }

    pub async fn schema_for(
        &self,
        port: u16,
        db: &str,
    ) -> Result<Arc<crate::schema::Schema>, String> {
        self.schemas
            .load(&self.http, &self.cache_dir, port, db)
            .await
    }

    pub fn invalidate_schema(&self, db: &str) {
        self.schemas.invalidate(db);
        crate::schema::invalidate_schema_cache(&self.cache_dir, db);
    }

    pub fn server_now(&self) -> i64 {
        now_micros() + self.server_offset_micros.load(Ordering::Relaxed)
    }

    pub fn stop(&self) {
        let _ = self.stop_tx.send(true);
    }

    pub fn start(self: &Arc<Self>) {
        let hub = self.clone();
        self.handle.spawn(async move {
            hub.bootstrap().await;
        });
    }

    async fn bootstrap(self: Arc<Self>) {
        self.log(1, "hub start");
        self.spawn_static_loop();
        self.sync_regions();
        self.spawn_global_task();
        let hub = self.clone();
        self.handle.spawn(async move { hub.meta_loop().await });
        let hub = self.clone();
        self.handle.spawn(async move { hub.profile_loop().await });
        let hub = self.clone();
        self.handle.spawn(async move { hub.usage_loop().await });
        let hub = self.clone();
        self.handle.spawn(async move { hub.clock_task().await });
        self.refresh_profiles().await;
    }

    pub fn fetch_options(&self) -> Fetch {
        self.inner.lock().unwrap().fetch.clone()
    }

    pub fn set_fetch(self: &Arc<Self>, f: Fetch) {
        let changed = {
            let mut inner = self.inner.lock().unwrap();
            let same = inner.fetch == f;
            if !same {
                inner.fetch = f;
            }
            !same
        };
        if !changed {
            return;
        }
        let old_regions: HashSet<i64> = {
            let inner = self.inner.lock().unwrap();
            inner.regions.keys().copied().collect()
        };
        self.sync_regions();
        let regions: Vec<Arc<crate::region::RegionShared>> = {
            let inner = self.inner.lock().unwrap();
            inner
                .regions
                .iter()
                .filter(|(k, _)| old_regions.contains(k))
                .map(|(_, v)| v.clone())
                .collect()
        };
        for r in regions {
            r.request_reconcile();
        }
    }

    pub fn set_ping_interval_millis(&self, ms: i64) {
        self.ping_every_ms
            .store(if ms <= 0 { 30_000 } else { ms }, Ordering::Relaxed);
    }

    pub fn snapshot(&self) -> Snapshot {
        let now = self.server_now();
        let (accounts, static_state, catalog_version, static_view, names) = {
            let inner = self.inner.lock().unwrap();
            (
                inner.accounts.clone(),
                inner.static_state,
                inner.catalog_version,
                inner.static_view.clone(),
                inner.names.clone(),
            )
        };
        let regions: HashMap<i64, Arc<crate::region::RegionShared>> = {
            let inner = self.inner.lock().unwrap();
            inner.regions.clone()
        };
        let mut relay_ping = 0i64;
        let mut any_live = false;
        let mut any_down = false;
        let mut any_region = false;
        for reg in regions.values() {
            let (connected, ping) = {
                let ri = reg.inner.lock().unwrap();
                (ri.live, ri.ping_ms)
            };
            if connected {
                any_live = true;
                relay_ping = relay_ping.max(ping);
            } else {
                any_down = true;
            }
        }
        let mut views = Vec::with_capacity(accounts.len());
        for acc in &accounts {
            let mut region_ids: Vec<i64> = Vec::new();
            if acc.region > 0 {
                region_ids.push(acc.region);
            }
            let mut extra_ids: Vec<i64> = Vec::new();
            for ar in &acc.asset_regions {
                if *ar > 0 && *ar != acc.region {
                    extra_ids.push(*ar);
                }
            }
            region_ids.extend(extra_ids.iter().copied());
            region_ids.sort_unstable();
            region_ids.dedup();
            let connected = if acc.region > 0 {
                regions
                    .get(&acc.region)
                    .map(|r| r.connected())
                    .unwrap_or(false)
            } else {
                false
            };
            if acc.region > 0 {
                any_region = true;
                if !connected {
                    any_down = true;
                }
            }
            for ar in &acc.asset_regions {
                if let Some(r) = regions.get(ar) {
                    any_region = true;
                    if r.connected() {
                        any_live = true;
                    } else {
                        any_down = true;
                    }
                }
            }
            let mut guards = Vec::new();
            for id in &region_ids {
                if let Some(r) = regions.get(id) {
                    guards.push((*id, r.inner.lock().unwrap()));
                }
            }
            let main = guards
                .iter()
                .find(|(id, _)| *id == acc.region)
                .map(|(_, g)| &g.store);
            let extras: Vec<(i64, &Store)> = extra_ids
                .iter()
                .filter_map(|id| {
                    guards
                        .iter()
                        .find(|(rid, _)| rid == id)
                        .map(|(rid, g)| (*rid, &g.store))
                })
                .collect();
            let region_name = names.get(&acc.region).cloned().unwrap_or_default();
            let mut view = crate::derive::build_account_view(
                acc,
                main,
                static_view.as_deref(),
                &region_name,
                now,
                &extras,
            );
            view.connected = connected;
            if let Some((_, guard)) = guards.iter_mut().find(|(rid, _)| *rid == acc.region) {
                crate::derive::clear_finished_sticky(
                    &mut guard.store,
                    static_view.as_deref(),
                    acc.entity_id,
                );
            }
            views.push(view);
        }
        let relay = if any_live && !any_down {
            RelayState::RelayLive
        } else if any_region {
            RelayState::RelayReconnecting
        } else {
            RelayState::RelayConnecting
        };
        Snapshot {
            now_micros: now,
            relay,
            relay_ping_ms: relay_ping,
            r#static: static_state,
            catalog_version,
            accounts: views,
        }
    }

    pub fn catalog(&self) -> crate::mygo::Catalog {
        let view = {
            let inner = self.inner.lock().unwrap();
            inner.static_view.clone()
        };
        match view {
            Some(s) => build_catalog(&s),
            None => crate::mygo::Catalog::default(),
        }
    }

    pub fn accounts(&self) -> Vec<Account> {
        self.inner.lock().unwrap().accounts.clone()
    }

    pub fn persist_accounts(&self, accounts: Vec<Account>) {
        let _ = (self.on_accounts)(accounts);
    }

    pub fn emit_events(&self, events: Vec<Event>) {
        if !events.is_empty() {
            let _ = (self.on_events)(events);
        }
    }

    pub fn add_account(self: &Arc<Self>, p: Player) -> bool {
        {
            let mut inner = self.inner.lock().unwrap();
            if inner.accounts.iter().any(|a| a.entity_id == p.entity_id) {
                return false;
            }
            inner.accounts.push(Account {
                entity_id: p.entity_id,
                username: p.username.clone(),
                region: p.region,
                asset_regions: Vec::new(),
                window_key: String::new(),
            });
        }
        self.sync_regions();
        let accounts = self.accounts();
        self.persist_accounts(accounts);
        true
    }

    pub fn remove_account(self: &Arc<Self>, id: u64) {
        {
            let mut inner = self.inner.lock().unwrap();
            inner.accounts.retain(|a| a.entity_id != id);
            inner.global_identities.remove(&id);
        }
        self.sync_regions();
        let accounts = self.accounts();
        self.persist_accounts(accounts);
    }

    pub fn set_account_window_key(&self, id: u64, key: String) {
        let accounts = {
            let mut inner = self.inner.lock().unwrap();
            let mut changed = false;
            for a in inner.accounts.iter_mut() {
                if a.entity_id == id && a.window_key != key {
                    a.window_key = key.clone();
                    changed = true;
                }
            }
            if changed {
                Some(inner.accounts.clone())
            } else {
                None
            }
        };
        if let Some(accounts) = accounts {
            self.persist_accounts(accounts);
        }
    }

    pub fn move_account(&self, id: u64, to: i64) -> bool {
        let accounts = {
            let mut inner = self.inner.lock().unwrap();
            let Some(from) = inner.accounts.iter().position(|a| a.entity_id == id) else {
                return false;
            };
            let acc = inner.accounts.remove(from);
            let to = to.clamp(0, inner.accounts.len() as i64) as usize;
            if to == from {
                inner.accounts.insert(from, acc);
                return false;
            }
            inner.accounts.insert(to, acc);
            Some(inner.accounts.clone())
        };
        if let Some(accounts) = accounts {
            self.persist_accounts(accounts);
        }
        true
    }

    pub fn sync_regions(self: &Arc<Self>) {
        let f = self.fetch_options();
        type Update = (
            Arc<crate::region::RegionShared>,
            Vec<Account>,
            Option<HashMap<u64, bool>>,
        );
        let (stop, updates, start, ids): (
            Vec<Arc<crate::region::RegionShared>>,
            Vec<Update>,
            Vec<Arc<crate::region::RegionShared>>,
            Vec<u64>,
        ) = {
            let mut inner = self.inner.lock().unwrap();
            let accounts = inner.accounts.clone();
            let ids: Vec<u64> = accounts.iter().map(|a| a.entity_id).collect();
            let mut desired: HashMap<i64, Vec<Account>> = HashMap::new();
            let mut live_by_region: HashMap<i64, HashMap<u64, bool>> = HashMap::new();
            for a in &accounts {
                desired.entry(a.region).or_default().push(a.clone());
                live_by_region
                    .entry(a.region)
                    .or_default()
                    .insert(a.entity_id, true);
                if !f.passive && !f.placeables {
                    continue;
                }
                for ar in &a.asset_regions {
                    if *ar <= 0 || *ar == a.region {
                        continue;
                    }
                    let m = live_by_region.entry(*ar).or_default();
                    m.entry(a.entity_id).or_insert(false);
                    let list = desired.entry(*ar).or_default();
                    if !list.iter().any(|d| d.entity_id == a.entity_id) {
                        list.push(a.clone());
                    }
                }
            }
            let mut stop = Vec::new();
            let mut updates = Vec::new();
            let mut start = Vec::new();
            let existing: Vec<i64> = inner.regions.keys().copied().collect();
            for region in existing {
                if !desired.contains_key(&region) {
                    if let Some(reg) = inner.regions.remove(&region) {
                        stop.push(reg);
                    }
                }
            }
            for (region, accounts) in &desired {
                if let Some(reg) = inner.regions.get(region) {
                    let live = live_by_region.get(region).cloned();
                    updates.push((reg.clone(), accounts.clone(), live));
                } else {
                    let port = inner.ports.get(region).copied().unwrap_or(3000 + *region);
                    let live = live_by_region.get(region).cloned();
                    let reg = crate::region::RegionShared::new(
                        self,
                        *region,
                        port,
                        accounts.clone(),
                        live,
                    );
                    inner.regions.insert(*region, reg.clone());
                    start.push(reg);
                }
            }
            (stop, updates, start, ids)
        };
        for reg in stop {
            reg.stop();
        }
        for (reg, accounts, live) in updates {
            reg.set_accounts(accounts, live);
        }
        for reg in start {
            let hub = self.clone();
            let r = reg.clone();
            self.handle.spawn(async move {
                crate::region::run_region(hub, r).await;
            });
        }
        // Drop identities of accounts that are no longer tracked.
        {
            let mut inner = self.inner.lock().unwrap();
            let mut sorted = ids;
            sorted.sort_unstable();
            inner.global_identities.retain(|id, _| sorted.contains(id));
        }
        self.global_reload.notify_one();
    }

    pub fn apply_account_region(&self, id: u64, region: i64, from_global: bool) -> bool {
        let mut inner = self.inner.lock().unwrap();
        if region <= 0 {
            return false;
        }
        let global_live = inner.global_live;
        let now = Instant::now();
        let Some(idx) = inner.accounts.iter().position(|a| a.entity_id == id) else {
            return false;
        };
        if from_global {
            inner.global_region_at.insert(id, now);
        } else if global_live && inner.accounts[idx].region != region {
            if let Some(at) = inner.global_region_at.get(&id) {
                if at.elapsed() < Duration::from_secs(5 * 60) {
                    return false;
                }
            }
        }
        if inner.accounts[idx].region == region {
            let before = inner.accounts[idx].asset_regions.len();
            inner.accounts[idx].asset_regions.retain(|r| *r != region);
            return inner.accounts[idx].asset_regions.len() != before;
        }
        let old = inner.accounts[idx].region;
        let tracking_off = !inner.fetch.passive || !inner.fetch.placeables;
        let keep = if old > 0 && old != region {
            if tracking_off {
                true
            } else {
                match inner.regions.get(&old) {
                    Some(reg) => {
                        let ri = reg.inner.lock().unwrap();
                        !ri.synced || has_active_assets(&ri.store, id)
                    }
                    None => true,
                }
            }
        } else {
            false
        };
        let acc = &mut inner.accounts[idx];
        acc.region = region;
        acc.asset_regions.retain(|r| *r != region);
        if keep && !acc.asset_regions.contains(&old) {
            acc.asset_regions.push(old);
        }
        true
    }

    pub fn update_account_region(self: &Arc<Self>, id: u64, region: i64) {
        if !self.apply_account_region(id, region, true) {
            return;
        }
        self.sync_regions();
        let accounts = self.accounts();
        self.persist_accounts(accounts);
    }

    pub fn prune_asset_regions_with(self: &Arc<Self>, region: i64, active: &HashSet<u64>) {
        if region <= 0 {
            return;
        }
        let accounts = {
            let mut inner = self.inner.lock().unwrap();
            // A hidden group is no longer subscribed, so its empty store says
            // nothing about owned assets; keep the regions until both are back.
            if !inner.fetch.passive || !inner.fetch.placeables {
                return;
            }
            let mut changed = false;
            for acc in inner.accounts.iter_mut() {
                if !acc.asset_regions.contains(&region) {
                    continue;
                }
                if acc.region == region || !active.contains(&acc.entity_id) {
                    acc.asset_regions.retain(|r| *r != region);
                    changed = true;
                }
            }
            if changed {
                Some(inner.accounts.clone())
            } else {
                None
            }
        };
        if let Some(accounts) = accounts {
            self.sync_regions();
            self.persist_accounts(accounts);
        }
    }

    pub async fn refresh_profiles(self: &Arc<Self>) {
        let accounts = self.accounts();
        let mut changed = false;
        for a in accounts {
            let p = match self.api.profile(a.entity_id).await {
                Ok(p) if p.entity_id != 0 => p,
                _ => continue,
            };
            {
                let mut inner = self.inner.lock().unwrap();
                for acc in inner.accounts.iter_mut() {
                    if acc.entity_id == a.entity_id && acc.username != p.username {
                        acc.username = p.username.clone();
                        changed = true;
                    }
                }
            }
            if self.apply_account_region(a.entity_id, p.region, false) {
                changed = true;
            }
        }
        if changed {
            self.sync_regions();
            let accounts = self.accounts();
            self.persist_accounts(accounts);
        }
    }

    async fn profile_loop(self: Arc<Self>) {
        let mut stop = self.stop_tx.subscribe();
        loop {
            if *stop.borrow() {
                return;
            }
            tokio::select! {
                _ = stop.changed() => return,
                _ = tokio::time::sleep(Duration::from_secs(30 * 60)) => self.refresh_profiles().await,
            }
        }
    }

    pub async fn refresh_meta(self: &Arc<Self>) -> bool {
        let ((ports, ports_ok), names) = tokio::join!(self.api.ports(), self.api.region_names());
        let restart = {
            let mut inner = self.inner.lock().unwrap();
            let mut restart = Vec::new();
            for (region, reg) in inner.regions.iter() {
                if let Some(port) = ports.get(region) {
                    if *port > 0 && *port != reg.port() {
                        restart.push(*region);
                    }
                }
            }
            for region in &restart {
                if let Some(reg) = inner.regions.remove(region) {
                    reg.stop();
                }
            }
            for (region, port) in &ports {
                inner.ports.insert(*region, *port);
            }
            if !names.is_empty() {
                inner.names = names.clone();
            }
            restart
        };
        if !restart.is_empty() {
            self.sync_regions();
        }
        ports_ok && !names.is_empty()
    }

    async fn meta_loop(self: Arc<Self>) {
        let mut ok = self.refresh_meta().await;
        let mut delay = if ok {
            Duration::from_secs(6 * 3600)
        } else {
            Duration::from_secs(60)
        };
        let mut stop = self.stop_tx.subscribe();
        loop {
            if *stop.borrow() {
                return;
            }
            tokio::select! {
                _ = stop.changed() => return,
                _ = tokio::time::sleep(delay) => {
                    ok = self.refresh_meta().await;
                    delay = if ok { Duration::from_secs(6 * 3600) } else { retry_delay(delay) };
                }
            }
        }
    }

    async fn usage_loop(self: Arc<Self>) {
        let mut stop = self.stop_tx.subscribe();
        loop {
            if *stop.borrow() {
                return;
            }
            tokio::select! {
                _ = stop.changed() => return,
                _ = tokio::time::sleep(Duration::from_secs(60)) => {
                    self.log(1, format!(
                        "relay usage: dials={} subscribes={} kib={} staticFetches={}",
                        self.dials.load(Ordering::Relaxed),
                        self.subscribes.load(Ordering::Relaxed),
                        self.bytes_read.load(Ordering::Relaxed) / 1024,
                        self.static_fetches.load(Ordering::Relaxed),
                    ));
                }
            }
        }
    }

    // ---- static data ----

    fn apply_static_part(
        &self,
        part: &'static StaticPart,
        data: StaticData,
        sig: &str,
        cache_path: &Path,
    ) {
        let _rebuild = self.static_rebuild_lock.lock().unwrap();
        let (mut base, text, overrides) = {
            let mut inner = self.inner.lock().unwrap();
            (
                inner
                    .static_base
                    .take()
                    .unwrap_or_else(|| Arc::new(StaticData::new())),
                inner.translation.base.clone(),
                inner.translation.overrides.clone(),
            )
        };
        {
            let dst = Arc::make_mut(&mut base);
            part.merge(dst, data);
            dst.fetched_at = now_micros();
            dst.schema_sig = sig.to_string();
            dst.part_sigs.insert(part.name.to_string(), sig.to_string());
            dst.part_versions
                .insert(part.name.to_string(), part.version);
            dst.parts.insert(part.name.to_string(), dst.fetched_at);
        }
        let complete = static_complete(&base);
        let view = translated_view(&base, text.as_deref(), &overrides);
        let save_base = base.clone();
        {
            let mut inner = self.inner.lock().unwrap();
            inner.static_base = Some(base);
            inner.static_view = view;
            inner.static_state = if complete {
                StaticState::StaticReady
            } else {
                StaticState::StaticLoading
            };
            inner.static_err.clear();
            inner.catalog_version = inner.catalog_version.wrapping_add(1);
        }
        drop(_rebuild);
        if let Err(e) = save_static_cache(cache_path, &save_base) {
            self.log(2, format!("static cache save failed: {e}"));
        }
    }

    pub fn set_static_failed(&self, err: String) {
        let mut inner = self.inner.lock().unwrap();
        if inner.static_base.is_none() {
            inner.static_state = StaticState::StaticFailed;
            inner.static_err = err;
        }
    }

    pub fn static_view(&self) -> Option<Arc<StaticData>> {
        self.inner.lock().unwrap().static_view.clone()
    }

    pub fn rebuild_static_view(&self) {
        let _guard = self.static_rebuild_lock.lock().unwrap();
        let (base, text, overrides) = {
            let inner = self.inner.lock().unwrap();
            (
                inner.static_base.clone(),
                inner.translation.base.clone(),
                inner.translation.overrides.clone(),
            )
        };
        let view = base
            .as_ref()
            .and_then(|b| translated_view(b, text.as_deref(), &overrides));
        let mut inner = self.inner.lock().unwrap();
        inner.static_view = view;
        inner.catalog_version = inner.catalog_version.wrapping_add(1);
    }

    fn spawn_static_loop(self: &Arc<Self>) {
        let hub = self.clone();
        self.handle.spawn(async move {
            hub.static_loop().await;
        });
    }

    async fn static_loop(self: Arc<Self>) {
        let mut stop = self.stop_tx.subscribe();
        let mut fail_delay = Duration::ZERO;
        let mut wake = Duration::ZERO;
        loop {
            if *stop.borrow() {
                return;
            }
            tokio::select! {
                _ = stop.changed() => return,
                _ = tokio::time::sleep(wake) => {}
            }
            let (usable, wait) = self.refresh_static_if_needed().await;
            if usable {
                fail_delay = Duration::ZERO;
                wake = Duration::from_secs(6 * 3600);
            } else if wait > Duration::ZERO {
                wake = wait;
            } else {
                fail_delay = retry_delay(fail_delay);
                wake = fail_delay;
            }
        }
    }

    async fn refresh_static_if_needed(&self) -> (bool, Duration) {
        let base = self.inner.lock().unwrap().static_base.clone();
        let had_base = base.is_some();
        let now = now_micros();
        let urls = self.static_ws_regions();
        let mut schema_sig = String::new();
        if let Some((region, port)) = urls.first().copied() {
            let db = format!("idc-{region}");
            match self.schema_for(port as u16, &db).await {
                Ok(schema) => schema_sig = schema.signature(),
                Err(e) => self.log(0, format!("static schema check failed: {e}")),
            }
        }
        let pending = static_stale_parts(
            base.as_deref(),
            now,
            if schema_sig.is_empty() {
                None
            } else {
                Some(&schema_sig)
            },
        );
        if pending.is_empty() {
            return (true, Duration::ZERO);
        }
        drop(base);
        self.log(
            0,
            format!(
                "static refresh pending={:?}",
                pending.iter().map(|p| p.name).collect::<Vec<_>>()
            ),
        );
        let attempt_path = self.cache_dir.join("static-attempt");
        if let Some(since) = static_attempt_age(&attempt_path) {
            if since < Duration::from_secs(10 * 60) {
                return (false, Duration::from_secs(10 * 60) - since);
            }
        }
        self.static_fetches.fetch_add(1, Ordering::Relaxed);
        if !had_base {
            let mut inner = self.inner.lock().unwrap();
            inner.static_state = StaticState::StaticLoading;
        }
        let mut left: HashSet<&'static str> = pending.iter().map(|p| p.name).collect();
        let mut last_err = String::new();
        let cache_path = self.cache_dir.join("static.json");
        'regions: for (region, port) in urls {
            if self.stopped() {
                return (false, Duration::ZERO);
            }
            let db = format!("idc-{region}");
            let schema = match self.schema_for(port as u16, &db).await {
                Ok(s) => s,
                Err(e) => {
                    last_err = e.clone();
                    self.log(2, format!("static schema failed: {e}"));
                    continue;
                }
            };
            let sig = schema.signature();
            let parts: Vec<&'static StaticPart> = STATIC_PARTS
                .iter()
                .filter(|part| left.contains(part.name))
                .collect();
            let result = fetch_static_parts(
                port as u16,
                &db,
                &schema,
                &parts,
                &self.user_agent,
                Duration::from_secs(120),
                |part, result| match result {
                    Ok(data) => {
                        self.apply_static_part(part, data, &sig, &cache_path);
                        self.log(1, format!("static part fetched: {} from {db}", part.name));
                        left.remove(part.name);
                    }
                    Err(e) => {
                        last_err = e.clone();
                        self.log(
                            2,
                            format!("static part fetch failed: {} {db}: {e}", part.name),
                        );
                    }
                },
            )
            .await;
            if let Err(e) = result {
                last_err = e.clone();
                self.log(2, format!("static fetch failed: {db}: {e}"));
                if is_decode_error(&e) {
                    self.invalidate_schema(&db);
                    break 'regions;
                }
            }
            if left.is_empty() {
                break;
            }
        }
        if left.is_empty() {
            let _ = std::fs::remove_file(&attempt_path);
            return (true, Duration::ZERO);
        }
        if !self.stopped() {
            std::fs::create_dir_all(&self.cache_dir).ok();
            let _ = std::fs::write(&attempt_path, format!("{}", now_micros() / 1_000_000));
        }
        if !had_base
            && self
                .inner
                .lock()
                .unwrap()
                .static_base
                .as_ref()
                .map(|s| s.parts.is_empty())
                .unwrap_or(true)
        {
            self.set_static_failed(last_err);
        }
        (false, Duration::ZERO)
    }

    fn static_ws_regions(&self) -> Vec<(i64, i64)> {
        let inner = self.inner.lock().unwrap();
        let mut regions: Vec<i64> = inner
            .accounts
            .iter()
            .filter(|a| a.region > 0)
            .map(|a| a.region)
            .collect();
        if regions.is_empty() {
            regions.push(14);
        }
        let mut out = Vec::new();
        let mut seen = HashSet::new();
        let mut add = |r: i64| {
            if r <= 0 || seen.contains(&r) || out.len() >= 3 {
                return;
            }
            seen.insert(r);
            let port = inner.ports.get(&r).copied().unwrap_or(3000 + r);
            out.push((r, port));
        };
        for r in regions {
            add(r);
        }
        let mut known: Vec<i64> = inner.ports.keys().copied().collect();
        known.sort_unstable();
        for r in known {
            add(r);
        }
        add(14);
        out
    }

    // ---- translations ----

    pub fn set_game_locale(self: &Arc<Self>, locale: String) {
        let locale = if locale.is_empty() {
            "en".to_string()
        } else {
            locale
        };
        let (seq, locale_changed) = {
            let mut inner = self.inner.lock().unwrap();
            inner.text_seq += 1;
            let seq = inner.text_seq;
            let changed = inner.translation.locale != locale;
            if changed {
                inner.translation.corrections.clear();
            }
            if locale == "en" || !valid_game_locale(&locale) {
                inner.translation.locale = locale.clone();
                inner.translation.base = None;
                inner.translation.overrides = Arc::new(HashMap::new());
            } else {
                inner.translation.locale = locale.clone();
            }
            (seq, changed)
        };
        if locale_changed {
            self.global_reload.notify_one();
        }
        if locale == "en" || !valid_game_locale(&locale) {
            self.rebuild_static_view();
            return;
        }
        let hub = self.clone();
        let loc = locale.clone();
        self.handle.spawn(async move {
            let g = load_game_text(&hub.http, &hub.cache_dir, &loc, &hub.user_agent).await;
            let changed = {
                let mut inner = hub.inner.lock().unwrap();
                if inner.text_seq != seq || inner.translation.locale != loc {
                    return;
                }
                match g {
                    None => {
                        inner.translation.base = None;
                        inner.translation.overrides = Arc::new(HashMap::new());
                    }
                    Some(g) => {
                        let locale = inner.translation.locale.clone();
                        let base = Arc::new(g);
                        inner.translation.overrides = Arc::new(corrected_overrides(
                            &base,
                            &locale,
                            &inner.translation.corrections,
                        ));
                        inner.translation.base = Some(base);
                    }
                }
                true
            };
            if changed {
                hub.rebuild_static_view();
            }
        });
    }

    pub fn apply_translation_corrections(&self, t: &TableUpdate, replace: bool) -> bool {
        let mut inner = self.inner.lock().unwrap();
        let locale = inner.translation.locale.clone();
        let mut changed = false;
        if replace {
            if inner
                .translation
                .corrections
                .values()
                .any(|c| c.lang == locale)
            {
                changed = true;
            }
            inner.translation.corrections.clear();
        }
        for row in &t.deletes {
            if let Some(id) = crate::value::to_u64(row.get("id")) {
                if let Some(c) = inner.translation.corrections.remove(&id) {
                    if c.lang == locale {
                        changed = true;
                    }
                }
            }
        }
        for row in &t.inserts {
            let Some(id) = crate::value::to_u64(row.get("id")) else {
                continue;
            };
            let Some(index) = crate::value::to_i64(row.get("string_index")) else {
                continue;
            };
            if index <= 0 {
                continue;
            }
            let Some(lang) = row.get("lang").and_then(|v| v.as_str()) else {
                continue;
            };
            if lang.is_empty() {
                continue;
            }
            let Some(translation) = row.get("translation").and_then(|v| v.as_str()) else {
                continue;
            };
            if let Some(old) = inner.translation.corrections.get(&id) {
                if old.lang == locale {
                    changed = true;
                }
            }
            if translation.trim().is_empty() {
                inner.translation.corrections.remove(&id);
                continue;
            }
            inner.translation.corrections.insert(
                id,
                TranslationCorrection {
                    lang: lang.to_string(),
                    string_index: index,
                    translation: translation.to_string(),
                },
            );
            if lang == locale {
                changed = true;
            }
        }
        if changed {
            let translation = &mut inner.translation;
            if let Some(base) = &translation.base {
                if base.locale == locale {
                    translation.overrides =
                        Arc::new(corrected_overrides(base, &locale, &translation.corrections));
                }
            }
        }
        changed
    }

    // ---- clock ----

    pub fn request_clock_sync(self: &Arc<Self>, port: u16, db: &str) {
        {
            let mut c = self.clock_mu.lock().unwrap();
            if c.running {
                return;
            }
            if let Some(at) = c.at {
                if at.elapsed() < Duration::from_secs(5 * 60) {
                    return;
                }
            }
            c.running = true;
        }
        let hub = self.clone();
        let db = db.to_string();
        self.handle.spawn(async move {
            let offset = hub.api.sample_clock(port, &db).await;
            {
                let mut c = hub.clock_mu.lock().unwrap();
                c.running = false;
                c.at = Some(Instant::now());
            }
            match offset {
                Some(off) => {
                    let old = hub.server_offset_micros.swap(off, Ordering::Relaxed);
                    hub.clock_synced.store(true, Ordering::Relaxed);
                    hub.log(0, format!("clock sync offsetMs={}", off / 1000));
                    if old != off {
                        hub.rebase_idle_clocks();
                    }
                }
                None => hub.log(0, "clock sync failed"),
            }
        });
    }

    fn rebase_idle_clocks(&self) {
        let at = self.server_now();
        let regions: Vec<Arc<crate::region::RegionShared>> = {
            let inner = self.inner.lock().unwrap();
            inner.regions.values().cloned().collect()
        };
        for r in regions {
            let mut ri = r.inner.lock().unwrap();
            ri.store.rebase_idle(at);
        }
    }

    async fn clock_task(self: Arc<Self>) {
        let mut stop = self.stop_tx.subscribe();
        loop {
            if *stop.borrow() {
                return;
            }
            tokio::select! {
                _ = stop.changed() => return,
                _ = tokio::time::sleep(Duration::from_secs(60)) => {
                    // Retry a failed sync or refresh a stale clock offset.
                    let due = {
                        let c = self.clock_mu.lock().unwrap();
                        !c.running
                            && (!self.clock_synced.load(Ordering::Relaxed)
                                || c.at
                                    .map(|at| at.elapsed() >= Duration::from_secs(6 * 3600))
                                    .unwrap_or(true))
                    };
                    if due {
                        let target = {
                            let inner = self.inner.lock().unwrap();
                            inner.regions.iter().find_map(|(region, reg)| {
                                if reg.connected() {
                                    Some((reg.port() as u16, format!("idc-{region}")))
                                } else {
                                    None
                                }
                            })
                        };
                        if let Some((port, db)) = target {
                            self.request_clock_sync(port, &db);
                        }
                    }
                }
            }
        }
    }

    // Global supervisor and starts are in region.rs.
    fn spawn_global_task(self: &Arc<Self>) {
        let hub = self.clone();
        self.handle.spawn(async move {
            crate::region::run_global(hub).await;
        });
    }
}

fn translated_view(
    base: &Arc<StaticData>,
    text: Option<&GameText>,
    overrides: &HashMap<String, String>,
) -> Option<Arc<StaticData>> {
    let Some(t) = text else {
        return Some(base.clone());
    };
    Some(Arc::new(base.localized(&|s: &str| -> String {
        if s.is_empty() {
            return String::new();
        }
        if let Some(v) = overrides.get(s) {
            return v.clone();
        }
        if let Some(v) = t.by_source.get(s) {
            return v.clone();
        }
        s.to_string()
    })))
}

fn has_active_assets(st: &Store, owner: u64) -> bool {
    if st
        .iter_rows_where("passive_craft_state", "owner_entity_id", owner)
        .next()
        .is_some()
    {
        return true;
    }
    let mut timers = HashSet::new();
    for row in st.iter_rows("placeable_growth_timer") {
        if let Some(id) = crate::value::to_u64(row.get("entity_id")) {
            timers.insert(id);
        }
    }
    for row in st.iter_rows_where("placeable_state", "owner_entity_id", owner) {
        if let Some(id) = crate::value::to_u64(row.get("entity_id")) {
            if timers.contains(&id) {
                return true;
            }
        }
    }
    false
}

fn retry_delay(d: Duration) -> Duration {
    if d == Duration::from_secs(60) {
        Duration::from_secs(5 * 60)
    } else if d == Duration::from_secs(5 * 60) {
        Duration::from_secs(15 * 60)
    } else if d == Duration::from_secs(15 * 60) {
        Duration::from_secs(6 * 3600)
    } else {
        Duration::from_secs(60)
    }
}

fn static_attempt_age(path: &Path) -> Option<Duration> {
    let text = std::fs::read_to_string(path).ok()?;
    let sec: i64 = text.trim().parse().ok()?;
    let now = now_micros() / 1_000_000;
    if sec > now {
        return None;
    }
    Some(Duration::from_secs((now - sec) as u64))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::static_parse::{load_static_cache, StaticPart, STATIC_PARTS};

    fn make_hub(dir: &Path) -> Arc<Hub> {
        let on_events: EventCallback = Arc::new(|_| Ok(()));
        let on_accounts: AccountsCallback = Arc::new(|_| Ok(()));
        let on_log: LogCallback = Arc::new(|_, _| Ok(()));
        Hub::new(
            Config {
                cache_dir: dir.to_string_lossy().into_owned(),
                user_agent: String::new(),
            },
            Vec::new(),
            on_events,
            on_accounts,
            on_log,
            tokio::runtime::Handle::current(),
        )
    }

    fn items_part() -> StaticData {
        let mut s = StaticData::new();
        s.items.insert(1, "A".into());
        s.cargo.insert(1, "C".into());
        s
    }

    fn places_part() -> StaticData {
        let mut s = StaticData::new();
        s.buildings.insert(1, "B".into());
        s.placeables.insert(1, "P".into());
        s.placeable_tags.insert(1, "T".into());
        s.placeable_tiers.insert(1, 1);
        s.placeable_growth.insert(1, true);
        s.placeable_placed.insert(1);
        s
    }

    #[tokio::test]
    async fn apply_static_part_publishes_caches_and_localizes() {
        let dir =
            std::env::temp_dir().join(format!("bitcraft-hub-static-test-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let cache_path = dir.join("static.json");
        let hub = make_hub(&dir);
        hub.apply_static_part(&STATIC_PARTS[0], items_part(), "sig1", &cache_path);
        {
            let inner = hub.inner.lock().unwrap();
            assert_eq!(inner.catalog_version, 1);
            assert_eq!(inner.static_state, StaticState::StaticLoading);
            let base = inner.static_base.as_ref().unwrap();
            assert_eq!(base.schema_sig, "sig1");
            assert!(base.parts.contains_key("items"));
            let view = inner.static_view.as_ref().unwrap();
            assert!(Arc::ptr_eq(base, view));
        }
        let view = hub.static_view().unwrap();
        assert_eq!(view.items.get(&1).map(String::as_str), Some("A"));
        let cached = load_static_cache(&cache_path).unwrap();
        assert_eq!(cached.items.get(&1).map(String::as_str), Some("A"));
        assert!(cached.parts.contains_key("items"));

        {
            let mut inner = hub.inner.lock().unwrap();
            inner.translation.locale = "jp".into();
            let mut by_source: HashMap<Arc<str>, String> = HashMap::new();
            by_source.insert(Arc::from("A"), "あ".into());
            by_source.insert(Arc::from("B"), "び".into());
            let mut source_at = HashMap::new();
            source_at.insert(1, Arc::from("A"));
            source_at.insert(2, Arc::from("B"));
            inner.translation.base = Some(Arc::new(GameText {
                locale: "jp".into(),
                by_source,
                source_at,
            }));
            inner.translation.overrides = Arc::new(HashMap::new());
        }
        let places: &'static StaticPart = &STATIC_PARTS[1];
        hub.apply_static_part(places, places_part(), "sig1", &cache_path);
        let view = hub.static_view().unwrap();
        assert_eq!(view.items.get(&1).map(String::as_str), Some("あ"));
        assert_eq!(view.buildings.get(&1).map(String::as_str), Some("び"));
        assert_eq!(view.cargo.get(&1).map(String::as_str), Some("C"));
        {
            let inner = hub.inner.lock().unwrap();
            assert_eq!(inner.catalog_version, 2);
        }
        let cached = load_static_cache(&cache_path).unwrap();
        assert_eq!(cached.items.get(&1).map(String::as_str), Some("A"));
        assert_eq!(cached.buildings.get(&1).map(String::as_str), Some("B"));
        assert!(cached.parts.contains_key("places"));
        let places = STATIC_PARTS.iter().find(|p| p.name == "places").unwrap();
        assert_eq!(cached.part_versions.get("places"), Some(&places.version));
        let _ = std::fs::remove_dir_all(&dir);
    }
}
