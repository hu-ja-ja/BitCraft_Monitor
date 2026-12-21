//! Region and global relay connections, query planning and update handling.

use crate::derive::{detect_events, detect_spawns};
use crate::game::*;
use crate::hub::Hub;
use crate::model::*;
use crate::mygo::{Account, EventKind, Fetch};
use crate::protocol::{
    subscribe_url, Connection, QuerySetUpdate, ServerMessage, TableRows, GLOBAL_PORT,
};
use crate::schema::{load_schema, Schema};
use crate::static_parse::fetch_snapshot;
use crate::store::{Batch, Store, TableUpdate};
use crate::translate::merge_text;
use crate::value::{row_key, to_u64};
use std::collections::{HashMap, HashSet};
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex, Weak};
use std::time::{Duration, Instant};
use tokio::sync::{watch, Notify};

const RELOAD_DEBOUNCE: Duration = Duration::from_secs(1);
const RELOAD_GAP: Duration = Duration::from_secs(30);
const TARGET_FETCH_DEBOUNCE: Duration = Duration::from_millis(250);
const TARGET_FETCH_TIMEOUT: Duration = Duration::from_secs(10);

pub struct RegionInner {
    pub accounts: Vec<Account>,
    pub live_ids: Option<HashSet<u64>>,
    pub store: Store,
    pub live: bool,
    pub synced: bool,
    pub buildings: Vec<u64>,
    pub placeables: Vec<u64>,
    pub resources: Vec<u64>,
    pub sites: Vec<u64>,
    pub terraforms: Vec<u64>,
    pub stamina_stale: bool,
    pub reload_scheduled: bool,
    pub last_reload: Option<Instant>,
    pub ping_ms: i64,
    pub target_running: bool,
    pub schema: Option<Arc<Schema>>,
}

pub struct RegionShared {
    pub hub: Weak<Hub>,
    pub region: i64,
    port: AtomicI64,
    pub inner: Mutex<RegionInner>,
    reload_notify: Notify,
    stop_tx: watch::Sender<bool>,
}

impl RegionShared {
    pub fn new(
        hub: &Arc<Hub>,
        region: i64,
        port: i64,
        accounts: Vec<Account>,
        live: Option<HashMap<u64, bool>>,
    ) -> Arc<Self> {
        let live_ids: Option<HashSet<u64>> =
            live.map(|m| m.into_iter().filter(|(_, v)| *v).map(|(k, _)| k).collect());
        let (stop_tx, _) = watch::channel(false);
        Arc::new(RegionShared {
            hub: Arc::downgrade(hub),
            region,
            port: AtomicI64::new(port),
            inner: Mutex::new(RegionInner {
                accounts,
                live_ids,
                store: Store::new(),
                live: false,
                synced: false,
                buildings: Vec::new(),
                placeables: Vec::new(),
                resources: Vec::new(),
                sites: Vec::new(),
                terraforms: Vec::new(),
                stamina_stale: false,
                reload_scheduled: false,
                last_reload: None,
                ping_ms: 0,
                target_running: false,
                schema: None,
            }),
            reload_notify: Notify::new(),
            stop_tx,
        })
    }

    pub fn port(&self) -> i64 {
        self.port.load(Ordering::Relaxed)
    }

    pub fn stop(&self) {
        let _ = self.stop_tx.send(true);
    }

    pub fn connected(&self) -> bool {
        self.inner.lock().unwrap().live
    }

    pub fn synced(&self) -> bool {
        self.inner.lock().unwrap().synced
    }

    pub fn set_accounts(
        self: &Arc<Self>,
        accounts: Vec<Account>,
        live: Option<HashMap<u64, bool>>,
    ) {
        let hub = self.hub.upgrade();
        let mut inner = self.inner.lock().unwrap();
        let old_ids: HashSet<u64> = inner.accounts.iter().map(|a| a.entity_id).collect();
        let new_ids: HashSet<u64> = accounts.iter().map(|a| a.entity_id).collect();
        let live_ids: Option<HashSet<u64>> =
            live.map(|m| m.into_iter().filter(|(_, v)| *v).map(|(k, _)| k).collect());
        let live_changed = match (&inner.live_ids, &live_ids) {
            (None, None) => false,
            (Some(a), Some(b)) => {
                let check: HashSet<u64> = old_ids.iter().chain(new_ids.iter()).copied().collect();
                check.iter().any(|id| a.contains(id) != b.contains(id))
            }
            _ => {
                // Compare per tracked id: None means every id is live.
                let check: HashSet<u64> = old_ids.iter().chain(new_ids.iter()).copied().collect();
                let is_live = |m: &Option<HashSet<u64>>, id: u64| match m {
                    None => true,
                    Some(s) => s.contains(&id),
                };
                check
                    .iter()
                    .any(|id| is_live(&inner.live_ids, *id) != is_live(&live_ids, *id))
            }
        };
        let ids_changed = old_ids != new_ids;
        inner.accounts = accounts;
        inner.live_ids = live_ids;
        if ids_changed || live_changed {
            inner.synced = false;
        }
        let live_set = inner.live_ids.clone();
        drop(inner);
        if let (Some(hub), Some(live_set)) = (hub, live_set) {
            let mut inner = self.inner.lock().unwrap();
            let sticky = inner.store.sticky_accounts();
            for id in sticky {
                if !live_set.contains(&id) {
                    inner.store.drop_sticky(id);
                }
            }
            drop(inner);
            let _ = &hub;
        }
        if ids_changed || live_changed {
            self.schedule_reload(true);
        }
    }

    pub fn schedule_reload(self: &Arc<Self>, pace: bool) {
        let Some(hub) = self.hub.upgrade() else {
            return;
        };
        let wait = {
            let mut inner = self.inner.lock().unwrap();
            if inner.reload_scheduled {
                return;
            }
            inner.reload_scheduled = true;
            if !pace {
                RELOAD_DEBOUNCE
            } else {
                reload_wait(inner.last_reload, Instant::now())
            }
        };
        let reg = self.clone();
        hub.handle.spawn(async move {
            tokio::time::sleep(wait).await;
            let mut inner = reg.inner.lock().unwrap();
            inner.reload_scheduled = false;
            if pace {
                inner.last_reload = Some(Instant::now());
            } else {
                inner.last_reload = None;
            }
            drop(inner);
            if !*reg.stop_tx.borrow() {
                reg.reload_notify.notify_one();
            }
        });
    }

    pub fn reload_pending(&self) -> bool {
        self.inner.lock().unwrap().reload_scheduled
    }

    pub fn set_ping_interval_ms(&self, _ms: i64) {}

    pub fn set_ping_ms(&self, ms: i64) {
        self.inner.lock().unwrap().ping_ms = ms;
    }

    pub fn queries(&self) -> Vec<String> {
        let Some(hub) = self.hub.upgrade() else {
            return Vec::new();
        };
        let f = hub.fetch_options();
        let inner = self.inner.lock().unwrap();
        region_queries(&inner, &f)
    }

    fn refresh_derived_locked(&self, inner: &mut RegionInner, f: &Fetch) -> bool {
        let tracked: HashSet<u64> = inner.accounts.iter().map(|a| a.entity_id).collect();
        let mut next_b = Vec::new();
        let mut next_p = Vec::new();
        let mut next_r = Vec::new();
        let mut next_s = Vec::new();
        let mut next_t = Vec::new();
        if f.passive || f.current {
            next_b = building_ids_for(&inner.store, &tracked, f);
        }
        if f.placeables {
            next_p = placeable_ids_for(&inner.store, &tracked);
        }
        if f.current {
            next_r = action_target_ids(&inner.store, ACTION_EXTRACT, &tracked);
            next_s = action_target_ids(&inner.store, ACTION_BUILD, &tracked);
            next_t = action_target_ids(&inner.store, ACTION_TERRAFORM, &tracked);
        }
        let changed = next_b != inner.buildings
            || next_p != inner.placeables
            || next_r != inner.resources
            || next_s != inner.sites
            || next_t != inner.terraforms;
        inner.buildings = next_b;
        inner.placeables = next_p;
        inner.resources = next_r;
        inner.sites = next_s;
        inner.terraforms = next_t;
        changed
    }
}

fn reload_wait(last: Option<Instant>, now: Instant) -> Duration {
    let Some(last) = last else {
        return RELOAD_DEBOUNCE;
    };
    if last > now {
        return RELOAD_DEBOUNCE;
    }
    let elapsed = now.duration_since(last);
    if elapsed < RELOAD_GAP {
        let rest = RELOAD_GAP - elapsed;
        if rest > RELOAD_DEBOUNCE {
            return rest;
        }
    }
    RELOAD_DEBOUNCE
}

fn id_condition(col: &str, ids: &[u64]) -> String {
    let mut b = String::new();
    for (i, id) in ids.iter().enumerate() {
        if i > 0 {
            b.push_str(" OR ");
        }
        b.push_str(col);
        b.push_str(" = ");
        b.push_str(&id.to_string());
    }
    b
}

fn sorted_ids(seen: HashSet<u64>) -> Vec<u64> {
    let mut ids: Vec<u64> = seen.into_iter().collect();
    ids.sort_unstable();
    ids
}

fn spawn_resource_ids() -> Vec<u64> {
    let mut ids: Vec<u64> = gypsite_pits().keys().map(|&id| id as u64).collect();
    ids.sort_unstable();
    ids
}

fn spawn_building_ids() -> Vec<u64> {
    let mut ids: Vec<u64> = spawn_buildings().keys().map(|&id| id as u64).collect();
    ids.sort_unstable();
    ids
}

fn region_queries(inner: &RegionInner, f: &Fetch) -> Vec<String> {
    let mut ids: Vec<u64> = inner.accounts.iter().map(|a| a.entity_id).collect();
    ids.sort_unstable();
    ids.dedup();
    if ids.is_empty() {
        return Vec::new();
    }
    let live: Vec<u64> = inner
        .accounts
        .iter()
        .filter(|a| {
            inner
                .live_ids
                .as_ref()
                .map(|s| s.contains(&a.entity_id))
                .unwrap_or(true)
        })
        .map(|a| a.entity_id)
        .collect();
    let mut live_sorted = live.clone();
    live_sorted.sort_unstable();
    live_sorted.dedup();
    let mut q: Vec<String> = Vec::new();
    if !live_sorted.is_empty() {
        let cond = id_condition("entity_id", &live_sorted);
        q.push(format!("SELECT * FROM player_state WHERE {cond}"));
        q.push(format!("SELECT * FROM stamina_state WHERE {cond}"));
        q.push(format!("SELECT * FROM mobile_entity_state WHERE {cond}"));
        q.push(format!("SELECT * FROM character_stats_state WHERE {cond}"));
        q.push(format!("SELECT * FROM player_action_state WHERE {cond}"));
        q.push(format!("SELECT * FROM mounting_state WHERE {cond}"));
        q.push(format!("SELECT * FROM active_buff_state WHERE {cond}"));
        q.push(format!(
            "SELECT * FROM craft_event WHERE {}",
            id_condition("actor_entity_id", &live_sorted)
        ));
        if f.satiation {
            q.push(format!("SELECT * FROM satiation_state WHERE {cond}"));
        }
        if f.health {
            q.push(format!("SELECT * FROM health_state WHERE {cond}"));
        }
        if f.spawns {
            q.push(format!(
                "SELECT * FROM resource_state WHERE {}",
                id_condition("resource_id", &spawn_resource_ids())
            ));
            q.push(format!(
                "SELECT * FROM building_state WHERE {}",
                id_condition("building_description_id", &spawn_building_ids())
            ));
        }
    }
    if f.passive {
        q.push(format!(
            "SELECT * FROM passive_craft_state WHERE {}",
            id_condition("owner_entity_id", &ids)
        ));
    }
    if f.placeables {
        q.push(format!(
            "SELECT * FROM placeable_state WHERE {}",
            id_condition("owner_entity_id", &ids)
        ));
        let p = placeable_ids_for(
            &inner.store,
            &inner.accounts.iter().map(|a| a.entity_id).collect(),
        );
        if !p.is_empty() {
            q.push(format!(
                "SELECT * FROM placeable_growth_timer WHERE {}",
                id_condition("entity_id", &p)
            ));
        }
    }
    if f.passive || f.current {
        let tracked: HashSet<u64> = ids.iter().copied().collect();
        let b = building_ids_for(&inner.store, &tracked, f);
        if !b.is_empty() {
            q.push(format!(
                "SELECT * FROM building_state WHERE {}",
                id_condition("entity_id", &b)
            ));
            if f.current {
                q.push(format!(
                    "SELECT * FROM progressive_action_state WHERE {}",
                    id_condition("building_entity_id", &b)
                ));
            }
        }
    }
    if f.current {
        let tracked: HashSet<u64> = ids.iter().copied().collect();
        let s = action_target_ids(&inner.store, ACTION_BUILD, &tracked);
        if !s.is_empty() {
            q.push(format!(
                "SELECT * FROM project_site_state WHERE {}",
                id_condition("entity_id", &s)
            ));
        }
        let t = action_target_ids(&inner.store, ACTION_TERRAFORM, &tracked);
        if !t.is_empty() {
            q.push(format!(
                "SELECT * FROM terraform_progress_state WHERE {}",
                id_condition("entity_id", &t)
            ));
        }
        let res = action_target_ids(&inner.store, ACTION_EXTRACT, &tracked);
        if !res.is_empty() {
            q.push(format!(
                "SELECT * FROM resource_health_state WHERE {}",
                id_condition("entity_id", &res)
            ));
            q.push(format!(
                "SELECT * FROM resource_state WHERE {}",
                id_condition("entity_id", &res)
            ));
        }
    }
    q
}

fn building_ids_for(store: &Store, tracked: &HashSet<u64>, f: &Fetch) -> Vec<u64> {
    let mut seen = HashSet::new();
    if f.passive {
        for row in store.rows("passive_craft_state") {
            let Some(owner) = to_u64(row.get("owner_entity_id")) else {
                continue;
            };
            if !tracked.contains(&owner) {
                continue;
            }
            if let Some(id) = to_u64(row.get("building_entity_id")) {
                seen.insert(id);
            }
        }
    }
    if f.current {
        for id in action_target_ids(store, ACTION_CRAFT, tracked) {
            seen.insert(id);
        }
    }
    sorted_ids(seen)
}

fn placeable_ids_for(store: &Store, tracked: &HashSet<u64>) -> Vec<u64> {
    let mut seen = HashSet::new();
    for row in store.rows("placeable_state") {
        let Some(owner) = to_u64(row.get("owner_entity_id")) else {
            continue;
        };
        if !tracked.contains(&owner) {
            continue;
        }
        if let Some(id) = to_u64(row.get("entity_id")) {
            seen.insert(id);
        }
    }
    sorted_ids(seen)
}

fn action_target_ids(store: &Store, action_type_want: i64, tracked: &HashSet<u64>) -> Vec<u64> {
    let mut seen = HashSet::new();
    let mut include = |row: &crate::value::Row| {
        let Some(owner) = to_u64(row.get("entity_id")) else {
            return;
        };
        if !tracked.contains(&owner) {
            return;
        }
        let action = crate::value::enum_index(row.get("action_type")).unwrap_or(0);
        if action != action_type_want {
            return;
        }
        if let Some(t) = crate::value::option_value(row.get("target")).and_then(|v| to_u64(Some(v)))
        {
            seen.insert(t);
        }
    };
    for row in store.rows("player_action_state") {
        include(&row);
    }
    for e in store.sticky_entries() {
        include(&e.work.row);
    }
    sorted_ids(seen)
}

fn tables_to_batch(tables: Vec<TableRows>) -> Batch {
    Batch {
        tables: tables
            .into_iter()
            .map(|t| TableUpdate {
                table: t.table,
                inserts: t.rows,
                deletes: Vec::new(),
                events: Vec::new(),
            })
            .collect(),
        at_micros: 0,
    }
}

fn updates_to_tables(updates: Vec<QuerySetUpdate>) -> Vec<TableUpdate> {
    let mut out = Vec::new();
    for q in updates {
        for t in q.tables {
            out.push(TableUpdate {
                table: t.table,
                inserts: t.inserts,
                deletes: t.deletes,
                events: t.events,
            });
        }
    }
    out
}

impl RegionShared {
    pub fn handle_snapshot(self: &Arc<Self>, hub: &Arc<Hub>, rows: Vec<TableRows>) {
        let mut b = tables_to_batch(rows);
        if b.at_micros == 0 {
            b.at_micros = hub.server_now();
        }
        let f = hub.fetch_options();
        let counts: Vec<(String, usize)> = b
            .tables
            .iter()
            .map(|t| (t.table.clone(), t.inserts.len()))
            .collect();
        let (changed, active_ids, reload_pending) = {
            let mut inner = self.inner.lock().unwrap();
            inner.store.Replace(&b);
            if let Some(live_ids) = inner.live_ids.clone() {
                for id in inner.store.sticky_accounts() {
                    if !live_ids.contains(&id) {
                        inner.store.drop_sticky(id);
                    }
                }
            }
            if inner.stamina_stale {
                inner.store.reset_stamina_cycles();
                inner.stamina_stale = false;
            }
            inner.synced = true;
            inner.live = true;
            let changed = self.refresh_derived_locked(&mut inner, &f);
            let active = active_asset_owners(&inner.store);
            let reload_pending = inner.reload_scheduled;
            (changed, active, reload_pending)
        };
        hub.log(
            0,
            format!(
                "region snapshot region={} tables={} rows={:?}",
                self.region,
                counts.len(),
                counts
            ),
        );
        if !changed && !reload_pending {
            let hub2 = hub.clone();
            let region = self.region;
            hub.handle.spawn(async move {
                hub2.prune_asset_regions_with(region, &active_ids);
            });
        }
        if changed {
            self.schedule_reload(true);
        }
        self.request_target_fetch(hub.clone());
    }

    pub fn handle_update(self: &Arc<Self>, hub: &Arc<Hub>, tables: Vec<TableUpdate>) {
        if tables.is_empty() {
            return;
        }
        let at = hub.server_now();
        let f = hub.fetch_options();
        let static_view = hub.static_view();
        let has_player_action = tables.iter().any(|t| t.table == "player_action_state");
        let has_dynamic = tables.iter().any(|t| {
            matches!(
                t.table.as_str(),
                "passive_craft_state" | "placeable_state" | "player_action_state"
            )
        });
        let has_asset = tables.iter().any(|t| {
            matches!(
                t.table.as_str(),
                "passive_craft_state" | "placeable_state" | "placeable_growth_timer"
            )
        });
        let tracked: HashSet<u64> = self
            .inner
            .lock()
            .unwrap()
            .accounts
            .iter()
            .map(|a| a.entity_id)
            .collect();
        let mut events = Vec::new();
        let (synced, dynamic_changed, active_ids, reload_pending) = {
            let mut inner = self.inner.lock().unwrap();
            let changes = inner.store.Apply(&Batch {
                tables,
                at_micros: at,
            });
            let synced = inner.synced;
            events.extend(detect_spawns(&changes, static_view.as_deref(), &tracked));
            if synced {
                events.extend(detect_events(
                    &changes,
                    &mut inner.store,
                    static_view.as_deref(),
                    &tracked,
                    at,
                ));
            }
            for e in &events {
                match e.kind {
                    EventKind::EventCraftDone
                    | EventKind::EventGatherDone
                    | EventKind::EventBuildDone
                    | EventKind::EventTerraformDone => {
                        inner.store.clear_sticky(e.account_id);
                    }
                    _ => {}
                }
            }
            let dynamic_changed = if has_dynamic {
                self.refresh_derived_locked(&mut inner, &f)
            } else {
                false
            };
            let active = active_asset_owners(&inner.store);
            let reload_pending = inner.reload_scheduled;
            (synced, dynamic_changed, active, reload_pending)
        };
        if !events.is_empty() {
            hub.emit_events(events);
        }
        let mut prune = synced && has_asset && !reload_pending;
        if dynamic_changed {
            self.schedule_reload(true);
            prune = false;
        }
        if prune {
            let hub2 = hub.clone();
            let region = self.region;
            hub.handle.spawn(async move {
                hub2.prune_asset_regions_with(region, &active_ids);
            });
        }
        if has_player_action {
            self.request_target_fetch(hub.clone());
        }
    }

    fn request_target_fetch(self: &Arc<Self>, hub: Arc<Hub>) {
        if hub.stopped() {
            return;
        }
        let queries = self.missing_target_queries();
        if queries.is_empty() {
            return;
        }
        {
            let mut inner = self.inner.lock().unwrap();
            if inner.target_running {
                return;
            }
            inner.target_running = true;
        }
        let reg = self.clone();
        hub.handle.spawn(async move {
            tokio::time::sleep(TARGET_FETCH_DEBOUNCE).await;
            let hub2 = reg.hub.upgrade();
            if let Some(hub) = hub2 {
                reg.run_target_fetch(&hub, queries).await;
            }
            let mut inner = reg.inner.lock().unwrap();
            inner.target_running = false;
        });
    }

    async fn run_target_fetch(self: &Arc<Self>, hub: &Arc<Hub>, queries: Vec<String>) {
        if hub.stopped() || queries.is_empty() {
            return;
        }
        let schema = {
            let inner = self.inner.lock().unwrap();
            inner.schema.clone()
        };
        let schema = match schema {
            Some(s) => s,
            None => {
                let db = format!("idc-{}", self.region);
                match load_schema(&hub.http, &hub.cache_dir, self.port() as u16, &db).await {
                    Ok(s) => Arc::new(s),
                    Err(_) => return,
                }
            }
        };
        let (epoch, seq) = {
            let inner = self.inner.lock().unwrap();
            inner.store.target_fetch_token()
        };
        let db = format!("idc-{}", self.region);
        let rows = match fetch_snapshot(
            self.port() as u16,
            &db,
            &queries,
            &schema,
            &hub.user_agent,
            TARGET_FETCH_TIMEOUT,
        )
        .await
        {
            Ok(r) => r,
            Err(e) => {
                hub.log(0, format!("target fetch failed: {e}"));
                return;
            }
        };
        let batch = tables_to_batch(rows);
        let mut inner = self.inner.lock().unwrap();
        inner.store.merge_target_rows(&batch, epoch, seq);
    }

    fn missing_target_queries(&self) -> Vec<String> {
        let hub = match self.hub.upgrade() {
            Some(h) => h,
            None => return Vec::new(),
        };
        if !hub.fetch_options().current {
            return Vec::new();
        }
        let inner = self.inner.lock().unwrap();
        let st = &inner.store;
        let mut by_entity: HashMap<u64, Vec<crate::value::Row>> = HashMap::new();
        for row in st.rows("player_action_state") {
            if let Some(id) = to_u64(row.get("entity_id")) {
                by_entity.entry(id).or_default().push(row);
            }
        }
        let mut work: Vec<(crate::value::Row, u64)> = Vec::new();
        for rows in by_entity.values() {
            let refs: Vec<&crate::value::Row> = rows.iter().collect();
            if let Some(row) = crate::model::select_action_row(&refs) {
                if crate::model::action_type(&row)
                    .map(crate::model::is_work_action)
                    .unwrap_or(false)
                {
                    work.push((row, 0));
                }
            }
        }
        for e in st.sticky_entries() {
            work.push((e.work.row, e.work.project));
        }
        let mut seen: HashSet<String> = HashSet::new();
        for (row, project) in work {
            let atype = crate::model::action_type(&row).unwrap_or(0);
            match atype {
                ACTION_EXTRACT => {
                    if let Some(target) = crate::model::action_target(Some(&row)) {
                        let id = target.to_string();
                        if st.row("resource_state", target).is_none() {
                            seen.insert(format!(
                                "SELECT * FROM resource_state WHERE entity_id = {id}"
                            ));
                        }
                        if st.row("resource_health_state", target).is_none() {
                            seen.insert(format!(
                                "SELECT * FROM resource_health_state WHERE entity_id = {id}"
                            ));
                        }
                    }
                }
                ACTION_BUILD => {
                    if let Some(target) = crate::model::action_target(Some(&row)) {
                        if st.row("project_site_state", target).is_none() {
                            seen.insert(format!(
                                "SELECT * FROM project_site_state WHERE entity_id = {target}"
                            ));
                        }
                    }
                }
                ACTION_TERRAFORM => {
                    if let Some(target) = crate::model::action_target(Some(&row)) {
                        if st.row("terraform_progress_state", target).is_none() {
                            seen.insert(format!(
                                "SELECT * FROM terraform_progress_state WHERE entity_id = {target}"
                            ));
                        }
                    }
                }
                ACTION_CRAFT => {
                    if let Some((owner, building, recipe)) =
                        crate::model::craft_row_target(Some(&row))
                    {
                        let found = if project != 0 {
                            st.row("progressive_action_state", project)
                                .map(|r| crate::model::project_matches(r, building, recipe))
                                .unwrap_or(false)
                        } else {
                            st.craft_project(owner)
                                .and_then(|id| st.row("progressive_action_state", id))
                                .map(|r| crate::model::project_matches(r, building, recipe))
                                .unwrap_or(false)
                                || st
                                    .rows("progressive_action_state")
                                    .iter()
                                    .any(|r| crate::model::project_matches(r, building, recipe))
                        };
                        if !found {
                            seen.insert(format!(
                                "SELECT * FROM progressive_action_state WHERE building_entity_id = {building}"
                            ));
                        }
                    }
                }
                _ => {}
            }
        }
        let mut out: Vec<String> = seen.into_iter().collect();
        out.sort();
        out
    }
}

fn active_asset_owners(st: &Store) -> HashSet<u64> {
    let mut out = HashSet::new();
    for row in st.rows("passive_craft_state") {
        if let Some(owner) = to_u64(row.get("owner_entity_id")) {
            out.insert(owner);
        }
    }
    let mut timers = HashSet::new();
    for row in st.rows("placeable_growth_timer") {
        if let Some(id) = to_u64(row.get("entity_id")) {
            timers.insert(id);
        }
    }
    for row in st.rows("placeable_state") {
        if let Some(id) = to_u64(row.get("entity_id")) {
            if timers.contains(&id) {
                if let Some(owner) = to_u64(row.get("owner_entity_id")) {
                    out.insert(owner);
                }
            }
        }
    }
    out
}

// ---- region connection task ----

fn jitter(base: Duration) -> Duration {
    let nanos = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.subsec_nanos())
        .unwrap_or(0) as u64;
    let spread = (base.as_millis() as u64 * 2 / 5).max(1);
    let offset = nanos % (spread * 2);
    let ms = base.as_millis() as u64 + offset;
    Duration::from_millis(ms.saturating_sub(spread))
}

fn next_backoff(d: Duration) -> Duration {
    let min = Duration::from_secs(5);
    let max = Duration::from_secs(60);
    if d < min {
        return min;
    }
    (d * 2).min(max)
}

async fn sleep_stop(hub: &Arc<Hub>, reg: &Arc<RegionShared>, dur: Duration) -> bool {
    let mut hs = hub.stop_tx.subscribe();
    let mut rs = reg.stop_tx.subscribe();
    if *hs.borrow() || *rs.borrow() {
        return true;
    }
    tokio::select! {
        _ = hs.changed() => true,
        _ = rs.changed() => true,
        _ = tokio::time::sleep(dur) => false,
    }
}

pub async fn run_region(hub: Arc<Hub>, reg: Arc<RegionShared>) {
    let mut base = Duration::from_secs(5);
    loop {
        if hub.stopped() || *reg.stop_tx.borrow() {
            return;
        }
        let started = Instant::now();
        let res = run_region_connection(&hub, &reg).await;
        let live_for = started.elapsed();
        if hub.stopped() || *reg.stop_tx.borrow() {
            return;
        }
        match res {
            Ok(()) => {}
            Err(e) => {
                if !e.is_empty() {
                    hub.log(1, format!("region {} relay: {e}", reg.region));
                }
            }
        }
        {
            let mut inner = reg.inner.lock().unwrap();
            if inner.live {
                inner.live = false;
            }
            inner.stamina_stale = true;
            inner.ping_ms = 0;
        }
        if live_for >= Duration::from_secs(30) {
            base = Duration::from_secs(5);
        }
        let wait = jitter(base);
        if sleep_stop(&hub, &reg, wait).await {
            return;
        }
        base = next_backoff(base);
    }
}

async fn run_region_connection(hub: &Arc<Hub>, reg: &Arc<RegionShared>) -> Result<(), String> {
    let port = reg.port();
    let db = format!("idc-{}", reg.region);
    let schema = Arc::new(
        load_schema(&hub.http, &hub.cache_dir, port as u16, &db)
            .await
            .map_err(|e| format!("schema: {e}"))?,
    );
    {
        reg.inner.lock().unwrap().schema = Some(schema.clone());
    }
    let url = subscribe_url(port as u16, &db);
    hub.dials.fetch_add(1, Ordering::Relaxed);
    let mut conn = Connection::connect(&url, &hub.user_agent).await?;
    let _ = conn.handshake().await?;
    let mut next_set_id: u32 = 1;
    let mut next_req: u32 = 1;
    let mut queries = reg.queries();
    if queries.is_empty() {
        return Err("no subscription queries".into());
    }
    hub.subscribes.fetch_add(1, Ordering::Relaxed);
    conn.subscribe(next_req, next_set_id, &queries).await?;
    next_req += 1;
    // Wait for the initial SubscribeApplied.
    let applied = wait_applied(&mut conn, &schema, hub, reg, Duration::from_secs(60), None).await?;
    reg.handle_snapshot(hub, applied);
    hub.bytes_read
        .fetch_add(conn.bytes_read as i64, Ordering::Relaxed);
    hub.request_clock_sync(port as u16, &db);
    let ping_ms = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
    let mut next_ping = tokio::time::Instant::now() + Duration::from_millis(ping_ms as u64);
    let mut hub_stop = hub.stop_tx.subscribe();
    let mut reg_stop = reg.stop_tx.subscribe();
    loop {
        if *hub_stop.borrow() || *reg_stop.borrow() {
            conn.close().await;
            return Ok(());
        }
        tokio::select! {
            _ = hub_stop.changed() => {
                conn.close().await;
                return Ok(());
            }
            _ = reg_stop.changed() => {
                conn.close().await;
                return Ok(());
            }
            _ = tokio::time::sleep_until(next_ping) => {
                let every = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
                next_ping = tokio::time::Instant::now() + Duration::from_millis(every as u64);
                if conn.ping().await.is_ok() {
                    reg.set_ping_ms(conn.ping_ms());
                }
            }
            _ = reg.reload_notify.notified() => {
                // Unsubscribe the current set, then subscribe the fresh query set.
                let old_set = next_set_id;
                {
                    let mut inner = reg.inner.lock().unwrap();
                    inner.synced = false;
                }
                hub.subscribes.fetch_add(1, Ordering::Relaxed);
                if let Err(e) = conn.unsubscribe(next_req, old_set).await {
                    conn.close().await;
                    return Err(e);
                }
                next_req += 1;
                // Wait for UnsubscribeApplied, still applying updates to the store.
                let deadline = tokio::time::Instant::now() + Duration::from_secs(30);
                loop {
                    let msg = tokio::select! {
                        _ = hub_stop.changed() => { conn.close().await; return Ok(()); }
                        _ = reg_stop.changed() => { conn.close().await; return Ok(()); }
                        m = tokio::time::timeout_at(deadline, conn.next_message(&schema)) => {
                            match m {
                                Ok(Ok(m)) => m,
                                Ok(Err(e)) => { conn.close().await; return Err(e); }
                                Err(_) => { conn.close().await; return Err("unsubscribe timed out".into()); }
                            }
                        }
                    };
                    match msg {
                        ServerMessage::UnsubscribeApplied { query_set_id, .. } if query_set_id == old_set => break,
                        ServerMessage::TransactionUpdate { query_sets } => {
                            let tables = updates_to_tables(query_sets);
                            reg.handle_update(hub, tables);
                        }
                        ServerMessage::SubscriptionError { error, .. } => {
                            conn.close().await;
                            return Err(format!("subscription error: {error}"));
                        }
                        _ => {}
                    }
                }
                queries = reg.queries();
                if queries.is_empty() {
                    conn.close().await;
                    return Err("no subscription queries".into());
                }
                next_set_id = next_set_id.wrapping_add(1).max(1);
                let set_id = next_set_id;
                hub.subscribes.fetch_add(1, Ordering::Relaxed);
                if let Err(e) = conn.subscribe(next_req, set_id, &queries).await {
                    conn.close().await;
                    return Err(e);
                }
                next_req += 1;
                next_set_id = set_id;
                let applied = match wait_applied(&mut conn, &schema, hub, reg, Duration::from_secs(60), Some(set_id)).await {
                    Ok(a) => a,
                    Err(e) => { conn.close().await; return Err(e); }
                };
                reg.handle_snapshot(hub, applied);
            }
            msg = conn.next_message(&schema) => {
                reg.set_ping_ms(conn.ping_ms());
                match msg {
                    Ok(ServerMessage::TransactionUpdate { query_sets }) => {
                        let tables = updates_to_tables(query_sets);
                        reg.handle_update(hub, tables);
                    }
                    Ok(ServerMessage::SubscriptionError { error, .. }) => {
                        conn.close().await;
                        return Err(format!("subscription error: {error}"));
                    }
                    Ok(ServerMessage::SubscribeApplied { .. }) => {}
                    Ok(ServerMessage::UnsubscribeApplied { .. }) => {}
                    Ok(ServerMessage::InitialConnection { .. }) => {}
                    Ok(ServerMessage::Other(t)) => {
                        if t == 255 {
                            // Pong: ping_ms was already refreshed above.
                        } else {
                            hub.log(0, format!("unknown server message tag {t}"));
                        }
                    }
                    Err(e) => {
                        conn.close().await;
                        return Err(e);
                    }
                }
            }
        }
    }
}

async fn wait_applied(
    conn: &mut Connection,
    schema: &Schema,
    hub: &Arc<Hub>,
    reg: &Arc<RegionShared>,
    timeout: Duration,
    want_set: Option<u32>,
) -> Result<Vec<TableRows>, String> {
    let deadline = tokio::time::Instant::now() + timeout;
    let mut hub_stop = hub.stop_tx.subscribe();
    let mut reg_stop = reg.stop_tx.subscribe();
    loop {
        if *hub_stop.borrow() || *reg_stop.borrow() {
            return Err("stopped".into());
        }
        let msg = tokio::select! {
            _ = hub_stop.changed() => return Err("stopped".into()),
            _ = reg_stop.changed() => return Err("stopped".into()),
            m = tokio::time::timeout_at(deadline, conn.next_message(schema)) => {
                match m {
                    Ok(Ok(m)) => m,
                    Ok(Err(e)) => return Err(e),
                    Err(_) => return Err("subscription timed out".into()),
                }
            }
        };
        match msg {
            ServerMessage::SubscribeApplied {
                query_set_id, rows, ..
            } => {
                if want_set.map(|w| w == query_set_id).unwrap_or(true) {
                    return Ok(rows);
                }
            }
            ServerMessage::SubscriptionError { error, .. } => {
                return Err(format!("subscription rejected: {error}"));
            }
            ServerMessage::TransactionUpdate { query_sets } => {
                let tables = updates_to_tables(query_sets);
                reg.handle_update(hub, tables);
            }
            _ => {}
        }
    }
}

// ---- global connection ----

pub async fn run_global(hub: Arc<Hub>) {
    let mut base = Duration::from_secs(5);
    loop {
        if hub.stopped() {
            return;
        }
        let started = Instant::now();
        let res = run_global_connection(&hub).await;
        if hub.stopped() {
            return;
        }
        if let Err(e) = res {
            hub.log(1, format!("global relay: {e}"));
        }
        {
            let mut inner = hub.inner.lock().unwrap();
            inner.global_live = false;
        }
        if started.elapsed() >= Duration::from_secs(30) {
            base = Duration::from_secs(5);
        }
        let wait = jitter(base);
        let mut stop = hub.stop_tx.subscribe();
        if *stop.borrow() {
            return;
        }
        tokio::select! {
            _ = stop.changed() => return,
            _ = tokio::time::sleep(wait) => {}
        }
        base = next_backoff(base);
    }
}

async fn run_global_connection(hub: &Arc<Hub>) -> Result<(), String> {
    let port = GLOBAL_PORT;
    let schema = Arc::new(
        load_schema(&hub.http, &hub.cache_dir, port, "idc-global")
            .await
            .map_err(|e| format!("schema: {e}"))?,
    );
    let url = subscribe_url(port, "idc-global");
    hub.dials.fetch_add(1, Ordering::Relaxed);
    let mut conn = Connection::connect(&url, &hub.user_agent).await?;
    let _ = conn.handshake().await?;
    let mut set_id: u32 = 1;
    let mut req = 1u32;
    let queries = hub.global_queries();
    hub.subscribes.fetch_add(1, Ordering::Relaxed);
    conn.subscribe(req, set_id, &queries).await?;
    req += 1;
    let applied =
        wait_global_applied(&mut conn, &schema, hub, Duration::from_secs(60), None).await?;
    handle_global_snapshot(hub, applied);
    {
        let mut inner = hub.inner.lock().unwrap();
        inner.global_live = true;
    }
    hub.request_clock_sync(port, "idc-global");
    let ping_ms = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
    let mut next_ping = tokio::time::Instant::now() + Duration::from_millis(ping_ms as u64);
    let mut stop = hub.stop_tx.subscribe();
    loop {
        if *stop.borrow() {
            conn.close().await;
            return Ok(());
        }
        tokio::select! {
            _ = stop.changed() => { conn.close().await; return Ok(()); }
            _ = tokio::time::sleep_until(next_ping) => {
                let every = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
                next_ping = tokio::time::Instant::now() + Duration::from_millis(every as u64);
                let _ = conn.ping().await;
            }
            _ = hub.global_reload.notified() => {
                hub.subscribes.fetch_add(1, Ordering::Relaxed);
                if let Err(e) = conn.unsubscribe(req, set_id).await {
                    conn.close().await;
                    return Err(e);
                }
                req += 1;
                let deadline = tokio::time::Instant::now() + Duration::from_secs(30);
                loop {
                    let msg = tokio::select! {
                        _ = stop.changed() => { conn.close().await; return Ok(()); }
                        m = tokio::time::timeout_at(deadline, conn.next_message(&schema)) => {
                            match m {
                                Ok(Ok(m)) => m,
                                Ok(Err(e)) => { conn.close().await; return Err(e); }
                                Err(_) => { conn.close().await; return Err("global unsubscribe timed out".into()); }
                            }
                        }
                    };
                    match msg {
                        ServerMessage::UnsubscribeApplied { query_set_id, .. } if query_set_id == set_id => break,
                        ServerMessage::TransactionUpdate { query_sets } => {
                            handle_global_update(hub, query_sets);
                        }
                        _ => {}
                    }
                }
                let queries = hub.global_queries();
                set_id = set_id.wrapping_add(1).max(1);
                let new_set = set_id;
                hub.subscribes.fetch_add(1, Ordering::Relaxed);
                if let Err(e) = conn.subscribe(req, new_set, &queries).await {
                    conn.close().await;
                    return Err(e);
                }
                req += 1;
                set_id = new_set;
                let applied = match wait_global_applied(&mut conn, &schema, hub, Duration::from_secs(60), Some(set_id)).await {
                    Ok(a) => a,
                    Err(e) => { conn.close().await; return Err(e); }
                };
                handle_global_snapshot(hub, applied);
            }
            msg = conn.next_message(&schema) => {
                match msg {
                    Ok(ServerMessage::TransactionUpdate { query_sets }) => {
                        handle_global_update(hub, query_sets);
                    }
                    Ok(ServerMessage::SubscriptionError { error, .. }) => {
                        conn.close().await;
                        return Err(format!("global subscription error: {error}"));
                    }
                    Ok(_) => {}
                    Err(e) => { conn.close().await; return Err(e); }
                }
            }
        }
    }
}

fn q_tables_deletes_placeholder() -> Vec<()> {
    Vec::new()
}

async fn wait_global_applied(
    conn: &mut Connection,
    schema: &Schema,
    hub: &Arc<Hub>,
    timeout: Duration,
    want_set: Option<u32>,
) -> Result<Vec<TableRows>, String> {
    let deadline = tokio::time::Instant::now() + timeout;
    let mut stop = hub.stop_tx.subscribe();
    loop {
        if *stop.borrow() {
            return Err("stopped".into());
        }
        let msg = tokio::select! {
            _ = stop.changed() => return Err("stopped".into()),
            m = tokio::time::timeout_at(deadline, conn.next_message(schema)) => {
                match m {
                    Ok(Ok(m)) => m,
                    Ok(Err(e)) => return Err(e),
                    Err(_) => return Err("global subscription timed out".into()),
                }
            }
        };
        match msg {
            ServerMessage::SubscribeApplied {
                query_set_id, rows, ..
            } => {
                if want_set.map(|w| w == query_set_id).unwrap_or(true) {
                    return Ok(rows);
                }
            }
            ServerMessage::SubscriptionError { error, .. } => {
                return Err(format!("global subscription rejected: {error}"));
            }
            ServerMessage::TransactionUpdate { query_sets } => {
                handle_global_update(hub, query_sets);
            }
            _ => {}
        }
    }
}

fn handle_global_snapshot(hub: &Arc<Hub>, tables: Vec<TableRows>) {
    let updates: Vec<TableUpdate> = tables
        .iter()
        .filter(|t| t.table == "translation_corrections")
        .map(|t| TableUpdate {
            table: t.table.clone(),
            inserts: t.rows.clone(),
            deletes: Vec::new(),
            events: Vec::new(),
        })
        .collect();
    handle_global_tables(hub, updates, true);
    let ids: Vec<u64> = hub.accounts().iter().map(|a| a.entity_id).collect();
    let mut identities: HashMap<u64, String> = HashMap::new();
    for t in &tables {
        if t.table != "user_state" {
            continue;
        }
        for row in &t.rows {
            let Some(id) = to_u64(row.get("entity_id")) else {
                continue;
            };
            if !ids.contains(&id) {
                continue;
            }
            if let Some(ident) = crate::value::identity_string(row.get("identity")) {
                identities.insert(id, ident);
            }
        }
    }
    let changed = {
        let mut inner = hub.inner.lock().unwrap();
        let mut changed = false;
        for (id, ident) in identities {
            if inner.global_identities.get(&id) != Some(&ident) {
                inner.global_identities.insert(id, ident);
                changed = true;
            }
        }
        changed
    };
    if changed {
        hub.global_reload.notify_one();
    }
    let mut regions: HashMap<u64, i64> = HashMap::new();
    for t in &tables {
        if t.table != "user_region_state" {
            continue;
        }
        let inner = hub.inner.lock().unwrap();
        for row in &t.rows {
            let Some(ident) = crate::value::identity_string(row.get("identity")) else {
                continue;
            };
            let Some(region) = crate::value::to_i64(row.get("region_id")) else {
                continue;
            };
            if region <= 0 {
                continue;
            }
            for (id, known) in &inner.global_identities {
                if *known == ident {
                    regions.insert(*id, region);
                }
            }
        }
    }
    for (id, region) in regions {
        hub.update_account_region(id, region);
    }
}
fn handle_global_update(hub: &Arc<Hub>, query_sets: Vec<QuerySetUpdate>) {
    let mut updates = Vec::new();
    for q in query_sets {
        for t in q.tables {
            updates.push(TableUpdate {
                table: t.table,
                inserts: t.inserts,
                deletes: t.deletes,
                events: t.events,
            });
        }
    }
    handle_global_tables(hub, updates, false);
}

fn handle_global_tables(hub: &Arc<Hub>, tables: Vec<TableUpdate>, snapshot: bool) {
    let mut changed_identity = false;
    let mut changed_text = false;
    let mut regions: HashMap<u64, i64> = HashMap::new();
    for t in &tables {
        match t.table.as_str() {
            "translation_corrections" => {
                if hub.apply_translation_corrections(t, snapshot) {
                    changed_text = true;
                }
            }
            "user_state" => {
                let ids: Vec<u64> = hub.accounts().iter().map(|a| a.entity_id).collect();
                let mut inner = hub.inner.lock().unwrap();
                for row in &t.inserts {
                    let Some(id) = to_u64(row.get("entity_id")) else {
                        continue;
                    };
                    if !ids.contains(&id) {
                        continue;
                    }
                    let Some(ident) = crate::value::identity_string(row.get("identity")) else {
                        continue;
                    };
                    if inner.global_identities.get(&id) != Some(&ident) {
                        inner.global_identities.insert(id, ident);
                        changed_identity = true;
                    }
                }
            }
            "user_region_state" => {
                let inner = hub.inner.lock().unwrap();
                for row in &t.inserts {
                    let Some(ident) = crate::value::identity_string(row.get("identity")) else {
                        continue;
                    };
                    let Some(region) = crate::value::to_i64(row.get("region_id")) else {
                        continue;
                    };
                    if region <= 0 {
                        continue;
                    }
                    for (id, known) in &inner.global_identities {
                        if *known == ident {
                            regions.insert(*id, region);
                        }
                    }
                }
            }
            _ => {}
        }
    }
    if changed_identity {
        hub.global_reload.notify_one();
    }
    if changed_text {
        hub.rebuild_static_view();
    }
    for (id, region) in regions {
        hub.update_account_region(id, region);
    }
}
#[allow(dead_code)]
fn _unused(_: fn(&str, u64) -> Option<u64>, _: fn(Option<&str>) -> Option<String>, _: &Schema) {
    let _ = (row_key, merge_text);
}
