//! Region and global relay connections, query planning and update handling.

use crate::derive::{detect_events, detect_spawns};
use crate::game::*;
use crate::hub::Hub;
use crate::model::*;
use crate::mygo::{Account, EventKind, Fetch};
use crate::protocol::{is_decode_error, subscribe_url, Connection, ServerMessage, GLOBAL_PORT};
use crate::query::{ClientEvent, QueryClient};
use crate::store::{Batch, Store, TableUpdate};
use crate::value::to_u64;
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex, Weak};
use std::time::{Duration, Instant};
use tokio::sync::{watch, Notify};

pub struct RegionInner {
    pub accounts: Vec<Account>,
    pub live_ids: Option<HashSet<u64>>,
    pub store: Store,
    pub live: bool,
    pub synced: bool,
    pub stamina_stale: bool,
    pub ping_ms: i64,
}

pub struct RegionShared {
    pub hub: Weak<Hub>,
    pub region: i64,
    port: AtomicI64,
    pub inner: Mutex<RegionInner>,
    reconcile_notify: Notify,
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
                stamina_stale: false,
                ping_ms: 0,
            }),
            reconcile_notify: Notify::new(),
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

    pub fn set_accounts(
        self: &Arc<Self>,
        accounts: Vec<Account>,
        live: Option<HashMap<u64, bool>>,
    ) {
        let live_ids: Option<HashSet<u64>> =
            live.map(|m| m.into_iter().filter(|(_, v)| *v).map(|(k, _)| k).collect());
        let changed = {
            let mut inner = self.inner.lock().unwrap();
            let old_ids: HashSet<u64> = inner.accounts.iter().map(|a| a.entity_id).collect();
            let new_ids: HashSet<u64> = accounts.iter().map(|a| a.entity_id).collect();
            let changed = old_ids != new_ids || inner.live_ids != live_ids;
            inner.accounts = accounts;
            inner.live_ids = live_ids;
            if let Some(live_set) = inner.live_ids.clone() {
                for id in inner.store.sticky_accounts() {
                    if !live_set.contains(&id) {
                        inner.store.drop_sticky(id);
                    }
                }
            }
            changed
        };
        if changed {
            self.request_reconcile();
        }
    }

    pub fn request_reconcile(&self) {
        self.reconcile_notify.notify_one();
    }

    pub fn set_ping_ms(&self, ms: i64) {
        self.inner.lock().unwrap().ping_ms = ms;
    }

    pub fn desired_queries(&self, base_only: bool) -> BTreeMap<String, Vec<String>> {
        let Some(hub) = self.hub.upgrade() else {
            return BTreeMap::new();
        };
        let f = hub.fetch_options();
        let now = hub.server_now();
        let inner = self.inner.lock().unwrap();
        region_desired(
            &inner.accounts,
            inner.live_ids.as_ref(),
            &inner.store,
            &f,
            base_only,
            now,
        )
    }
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

fn region_desired(
    accounts: &[Account],
    live_ids: Option<&HashSet<u64>>,
    store: &Store,
    f: &Fetch,
    base_only: bool,
    now: i64,
) -> BTreeMap<String, Vec<String>> {
    let mut desired: BTreeMap<String, Vec<String>> = BTreeMap::new();
    let mut ids: Vec<u64> = accounts.iter().map(|a| a.entity_id).collect();
    ids.sort_unstable();
    ids.dedup();
    if ids.is_empty() {
        return desired;
    }
    let live: Vec<u64> = ids
        .iter()
        .copied()
        .filter(|id| live_ids.map(|s| s.contains(id)).unwrap_or(true))
        .collect();

    for &id in &live {
        let cond = format!("entity_id = {id}");
        let mut queries = vec![
            format!("SELECT * FROM player_state WHERE {cond}"),
            format!("SELECT * FROM stamina_state WHERE {cond}"),
            format!("SELECT * FROM mobile_entity_state WHERE {cond}"),
            format!("SELECT * FROM character_stats_state WHERE {cond}"),
            format!("SELECT * FROM player_action_state WHERE {cond}"),
            format!("SELECT * FROM mounting_state WHERE {cond}"),
            format!("SELECT * FROM active_buff_state WHERE {cond}"),
            format!("SELECT * FROM craft_event WHERE actor_entity_id = {id}"),
        ];
        if f.satiation {
            queries.push(format!("SELECT * FROM satiation_state WHERE {cond}"));
        }
        if f.health {
            queries.push(format!("SELECT * FROM health_state WHERE {cond}"));
        }
        desired.insert(format!("player:{id}"), queries);
    }

    for &id in &ids {
        let mut queries = Vec::new();
        if f.passive {
            queries.push(format!(
                "SELECT * FROM passive_craft_state WHERE owner_entity_id = {id}"
            ));
        }
        if f.placeables {
            queries.push(format!(
                "SELECT * FROM placeable_state WHERE owner_entity_id = {id}"
            ));
        }
        if !queries.is_empty() {
            desired.insert(format!("assets:{id}"), queries);
        }
    }

    if f.spawns && !live.is_empty() {
        let mut queries = Vec::new();
        let resources = spawn_resource_ids();
        if !resources.is_empty() {
            queries.push(format!(
                "SELECT * FROM resource_state WHERE {}",
                id_condition("resource_id", &resources)
            ));
        }
        let buildings = spawn_building_ids();
        if !buildings.is_empty() {
            queries.push(format!(
                "SELECT * FROM building_state WHERE {}",
                id_condition("building_description_id", &buildings)
            ));
        }
        if !queries.is_empty() {
            desired.insert("spawns".to_string(), queries);
        }
    }

    if base_only {
        return desired;
    }

    if f.placeables {
        let tracked: HashSet<u64> = ids.iter().copied().collect();
        let mut by_owner: BTreeMap<u64, Vec<u64>> = BTreeMap::new();
        for row in store.iter_rows("placeable_state") {
            let Some(owner) = to_u64(row.get("owner_entity_id")) else {
                continue;
            };
            if !tracked.contains(&owner) {
                continue;
            }
            if let Some(entity_id) = to_u64(row.get("entity_id")) {
                by_owner.entry(owner).or_default().push(entity_id);
            }
        }
        for (owner, mut placeables) in by_owner {
            placeables.sort_unstable();
            placeables.dedup();
            if !placeables.is_empty() {
                desired.insert(
                    format!("placeable-timers:{owner}"),
                    vec![format!(
                        "SELECT * FROM placeable_growth_timer WHERE {}",
                        id_condition("entity_id", &placeables)
                    )],
                );
            }
        }
    }

    let tracked: HashSet<u64> = ids.iter().copied().collect();
    let craft_filters = if f.current {
        craft_filters_by_building(store, &tracked, now)
    } else {
        BTreeMap::new()
    };
    if f.passive || f.current {
        for id in building_ids_for(store, &tracked, f) {
            let mut queries = vec![format!(
                "SELECT * FROM building_state WHERE entity_id = {id}"
            )];
            if f.current {
                queries.push(progressive_query(id, craft_filters.get(&id), &ids));
            }
            desired.insert(format!("building:{id}"), queries);
        }
    }
    if f.passive {
        for id in passive_claim_ids(store, &tracked) {
            desired.insert(
                format!("claim:{id}"),
                vec![format!("SELECT * FROM claim_state WHERE entity_id = {id}")],
            );
        }
    }
    if f.current {
        for id in action_target_ids(store, ACTION_EXTRACT, &tracked) {
            desired.insert(
                format!("target:extract:{id}"),
                vec![
                    format!("SELECT * FROM resource_health_state WHERE entity_id = {id}"),
                    format!("SELECT * FROM resource_state WHERE entity_id = {id}"),
                ],
            );
        }
        for id in action_target_ids(store, ACTION_BUILD, &tracked) {
            desired.insert(
                format!("target:build:{id}"),
                vec![format!(
                    "SELECT * FROM project_site_state WHERE entity_id = {id}"
                )],
            );
        }
        for id in action_target_ids(store, ACTION_TERRAFORM, &tracked) {
            desired.insert(
                format!("target:terraform:{id}"),
                vec![format!(
                    "SELECT * FROM terraform_progress_state WHERE entity_id = {id}"
                )],
            );
        }
    }
    desired
}

#[derive(Default)]
struct CraftFilter {
    projects: BTreeSet<u64>,
    fallback_recipes: BTreeSet<i64>,
    unrestricted: bool,
}

fn craft_filters_by_building(
    store: &Store,
    tracked: &HashSet<u64>,
    now: i64,
) -> BTreeMap<u64, CraftFilter> {
    let mut out: BTreeMap<u64, CraftFilter> = BTreeMap::new();
    let mut add_filter = |owner: u64, building: u64, recipe: Option<i64>| {
        let entry = out.entry(building).or_default();
        let Some(recipe) = recipe.filter(|r| *r >= 0) else {
            entry.unrestricted = true;
            return;
        };
        if let Some(project) = store.craft_project(owner) {
            if store
                .row("progressive_action_state", project)
                .map(|p| project_matches(p, building, recipe))
                .unwrap_or(false)
            {
                entry.projects.insert(project);
                return;
            }
        }
        entry.fallback_recipes.insert(recipe);
    };
    let mut include = |row: &crate::value::Row| {
        if !is_craft_action(Some(row)) {
            return;
        }
        let Some(owner) = to_u64(row.get("entity_id")) else {
            return;
        };
        if !tracked.contains(&owner) {
            return;
        }
        let Some(building) =
            crate::value::option_value(row.get("target")).and_then(|v| to_u64(Some(v)))
        else {
            return;
        };
        let recipe = crate::value::option_value(row.get("recipe_id"))
            .and_then(|v| crate::value::to_i64(Some(v)));
        add_filter(owner, building, recipe);
    };
    for row in store.iter_rows("player_action_state") {
        include(row);
    }
    for e in store.sticky_entries() {
        include(&e.work.row);
    }
    for (&owner, c) in &store.last_craft {
        if !tracked.contains(&owner) || now - c.at_micros >= RECENT_CRAFT_MICROS {
            continue;
        }
        add_filter(owner, c.building, Some(c.recipe));
    }
    out
}

fn progressive_query(building: u64, filter: Option<&CraftFilter>, owners: &[u64]) -> String {
    let Some(filter) = filter else {
        let conditions: Vec<String> = owners
            .iter()
            .map(|owner| format!("owner_entity_id = {owner}"))
            .collect();
        return progressive_query_conditions(building, &conditions);
    };
    if filter.unrestricted {
        return format!(
            "SELECT * FROM progressive_action_state WHERE building_entity_id = {building}"
        );
    }
    let mut conditions = Vec::new();
    for project in &filter.projects {
        conditions.push(format!("entity_id = {project}"));
    }
    for recipe in &filter.fallback_recipes {
        conditions.push(format!("recipe_id = {recipe}"));
    }
    for owner in owners {
        conditions.push(format!("owner_entity_id = {owner}"));
    }
    progressive_query_conditions(building, &conditions)
}

fn progressive_query_conditions(building: u64, conditions: &[String]) -> String {
    if conditions.is_empty() {
        return format!(
            "SELECT * FROM progressive_action_state WHERE building_entity_id = {building}"
        );
    }
    format!(
        "SELECT * FROM progressive_action_state WHERE building_entity_id = {building} AND ({})",
        conditions.join(" OR ")
    )
}

fn building_ids_for(store: &Store, tracked: &HashSet<u64>, f: &Fetch) -> Vec<u64> {
    let mut seen = HashSet::new();
    if f.passive {
        for row in store.iter_rows("passive_craft_state") {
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

fn passive_claim_ids(store: &Store, tracked: &HashSet<u64>) -> Vec<u64> {
    let mut buildings = HashSet::new();
    for row in store.iter_rows("passive_craft_state") {
        let Some(owner) = to_u64(row.get("owner_entity_id")) else {
            continue;
        };
        if !tracked.contains(&owner) {
            continue;
        }
        if let Some(id) = to_u64(row.get("building_entity_id")) {
            buildings.insert(id);
        }
    }
    let mut seen = HashSet::new();
    for id in buildings {
        let Some(claim) = store
            .row("building_state", id)
            .and_then(|row| row_u64(row, "claim_entity_id"))
        else {
            continue;
        };
        if claim != 0 {
            seen.insert(claim);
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
    for row in store.iter_rows("player_action_state") {
        include(row);
    }
    for e in store.sticky_entries() {
        include(&e.work.row);
    }
    sorted_ids(seen)
}

fn tables_touch_assets(tables: &[TableUpdate]) -> bool {
    tables.iter().any(|t| {
        matches!(
            t.table.as_str(),
            "passive_craft_state" | "placeable_state" | "placeable_growth_timer"
        )
    })
}

fn tables_need_basic_replan(tables: &[TableUpdate]) -> bool {
    tables.iter().any(|t| {
        matches!(
            t.table.as_str(),
            "player_action_state" | "passive_craft_state" | "placeable_state" | "building_state"
        )
    })
}

impl RegionShared {
    fn handle_initial_snapshot(self: &Arc<Self>, hub: &Arc<Hub>, tables: Vec<TableUpdate>) {
        let counts: Vec<(String, usize)> = tables
            .iter()
            .map(|t| (t.table.clone(), t.inserts.len()))
            .collect();
        let static_view = hub.static_view();
        let batch = Batch {
            tables,
            at_micros: hub.server_now(),
        };
        {
            let mut inner = self.inner.lock().unwrap();
            inner.store.replace_with(&batch, static_view.as_deref());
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
        }
        hub.log(
            0,
            format!(
                "region snapshot region={} tables={} rows={:?}",
                self.region,
                counts.len(),
                counts
            ),
        );
    }

    fn apply_snapshot_tables(self: &Arc<Self>, hub: &Arc<Hub>, tables: Vec<TableUpdate>) -> bool {
        let touched = tables_touch_assets(&tables);
        if tables.is_empty() {
            return touched;
        }
        let static_view = hub.static_view();
        let batch = Batch {
            tables,
            at_micros: hub.server_now(),
        };
        let mut inner = self.inner.lock().unwrap();
        inner.store.apply_with(&batch, static_view.as_deref());
        touched
    }

    fn apply_live_update(self: &Arc<Self>, hub: &Arc<Hub>, tables: Vec<TableUpdate>) -> LiveUpdate {
        if tables.is_empty() {
            return LiveUpdate::default();
        }
        let at = hub.server_now();
        let static_view = hub.static_view();
        let tracked: HashSet<u64> = self
            .inner
            .lock()
            .unwrap()
            .accounts
            .iter()
            .map(|a| a.entity_id)
            .collect();
        let touched = tables_touch_assets(&tables);
        let basic_replan = tables_need_basic_replan(&tables);
        let sticky_input = tables.iter().any(|t| {
            matches!(
                t.table.as_str(),
                "mobile_entity_state"
                    | "player_state"
                    | "resource_health_state"
                    | "resource_state"
                    | "project_site_state"
                    | "progressive_action_state"
                    | "terraform_progress_state"
            )
        });
        let mut events = Vec::new();
        let needs_replan = {
            let mut inner = self.inner.lock().unwrap();
            let sticky_before = inner.store.sticky_count();
            let changes = inner.store.apply_with(
                &Batch {
                    tables,
                    at_micros: at,
                },
                static_view.as_deref(),
            );
            events.extend(detect_spawns(&changes, static_view.as_deref(), &tracked));
            if inner.synced {
                events.extend(detect_events(
                    &changes,
                    &mut inner.store,
                    static_view.as_deref(),
                    &tracked,
                    at,
                ));
            }
            let mut completion_event = false;
            for e in &events {
                match e.kind {
                    EventKind::EventCraftDone
                    | EventKind::EventGatherDone
                    | EventKind::EventBuildDone
                    | EventKind::EventTerraformDone => {
                        completion_event = true;
                        inner.store.clear_sticky(e.account_id);
                    }
                    _ => {}
                }
            }
            let sticky_after = inner.store.sticky_count();
            basic_replan
                || touched
                || completion_event
                || sticky_before != sticky_after
                || (sticky_input && (sticky_before > 0 || sticky_after > 0))
        };
        if !events.is_empty() {
            hub.emit_events(events);
        }
        LiveUpdate {
            touched_assets: touched,
            needs_replan,
        }
    }
}

fn active_asset_owners(st: &Store) -> HashSet<u64> {
    let mut out = HashSet::new();
    for row in st.iter_rows("passive_craft_state") {
        if let Some(owner) = to_u64(row.get("owner_entity_id")) {
            out.insert(owner);
        }
    }
    let mut timers = HashSet::new();
    for row in st.iter_rows("placeable_growth_timer") {
        if let Some(id) = to_u64(row.get("entity_id")) {
            timers.insert(id);
        }
    }
    for row in st.iter_rows("placeable_state") {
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

#[derive(Default)]
struct LiveUpdate {
    touched_assets: bool,
    needs_replan: bool,
}

const DERIVED_RETENTION: Duration = Duration::from_secs(15);

fn is_derived_key(key: &str) -> bool {
    key.starts_with("target:")
        || key.starts_with("building:")
        || key.starts_with("claim:")
        || key.starts_with("placeable-timers:")
}

#[derive(Default)]
struct Retention {
    previous: BTreeMap<String, Vec<String>>,
    until: HashMap<String, Instant>,
}

impl Retention {
    fn plan(
        &mut self,
        want: BTreeMap<String, Vec<String>>,
        now: Instant,
    ) -> BTreeMap<String, Vec<String>> {
        let previous = std::mem::take(&mut self.previous);
        let mut planned = want.clone();
        for (key, queries) in previous {
            if want.contains_key(&key) || !is_derived_key(&key) {
                self.until.remove(&key);
                continue;
            }
            match self.until.get(&key).copied() {
                Some(deadline) if now >= deadline => {
                    self.until.remove(&key);
                }
                Some(_) => {
                    planned.insert(key, queries);
                }
                None => {
                    self.until.insert(key.clone(), now + DERIVED_RETENTION);
                    planned.insert(key, queries);
                }
            }
        }
        self.until.retain(|key, _| planned.contains_key(key));
        self.previous = planned.clone();
        planned
    }

    fn next_deadline(&self) -> Option<Instant> {
        self.until.values().copied().min()
    }
}

async fn reconcile_region(
    hub: &Arc<Hub>,
    reg: &Arc<RegionShared>,
    client: &mut QueryClient,
    synced: bool,
    retention: &mut Retention,
    prune_pending: &mut bool,
) -> Result<(), String> {
    let want = reg.desired_queries(!synced);
    let desired = if synced {
        retention.plan(want, Instant::now())
    } else {
        want
    };
    let n = client.reconcile(&desired).await?;
    hub.subscribes.fetch_add(n as i64, Ordering::Relaxed);
    if synced && *prune_pending && client.state().all_desired_applied(&desired) {
        *prune_pending = false;
        spawn_prune_assets(hub, reg);
    }
    Ok(())
}

fn spawn_prune_assets(hub: &Arc<Hub>, reg: &Arc<RegionShared>) {
    let active = active_asset_owners(&reg.inner.lock().unwrap().store);
    let hub2 = hub.clone();
    let region = reg.region;
    hub.handle.spawn(async move {
        hub2.prune_asset_regions_with(region, &active);
    });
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
            inner.live = false;
            inner.synced = false;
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

fn is_required_region_key(key: &str) -> bool {
    key.starts_with("player:") || key.starts_with("assets:")
}

async fn run_region_connection(hub: &Arc<Hub>, reg: &Arc<RegionShared>) -> Result<(), String> {
    let port = reg.port();
    let db = format!("idc-{}", reg.region);
    let schema = hub
        .schema_for(port as u16, &db)
        .await
        .map_err(|e| format!("schema: {e}"))?;
    let url = subscribe_url(port as u16, &db);
    hub.dials.fetch_add(1, Ordering::Relaxed);
    let mut conn = Connection::connect(&url, &hub.user_agent).await?;
    let _ = conn.handshake().await?;
    let mut client = QueryClient::new(conn, schema.clone());
    client.set_traffic(hub.traffic.clone(), format!("region:{}", reg.region));

    let initial = reg.desired_queries(true);
    let subscribed = client.reconcile(&initial).await?;
    hub.subscribes
        .fetch_add(subscribed as i64, Ordering::Relaxed);

    let mut synced = false;
    let mut prune_pending = false;
    let mut retention = Retention::default();
    let ping_ms = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
    let mut next_ping = tokio::time::Instant::now() + Duration::from_millis(ping_ms as u64);
    let mut hub_stop = hub.stop_tx.subscribe();
    let mut reg_stop = reg.stop_tx.subscribe();

    enum Step {
        Message(Result<ServerMessage, String>),
        Reconcile,
        Ping,
    }

    loop {
        if *hub_stop.borrow() || *reg_stop.borrow() {
            client.close().await;
            return Ok(());
        }
        let grace_at = retention.next_deadline();
        let grace_sleep = grace_at.unwrap_or_else(|| Instant::now() + Duration::from_secs(3600));
        let step = tokio::select! {
            _ = hub_stop.changed() => { client.close().await; return Ok(()); }
            _ = reg_stop.changed() => { client.close().await; return Ok(()); }
            _ = tokio::time::sleep_until(next_ping) => Step::Ping,
            _ = reg.reconcile_notify.notified() => Step::Reconcile,
            _ = tokio::time::sleep_until(tokio::time::Instant::from_std(grace_sleep)), if grace_at.is_some() => Step::Reconcile,
            msg = client.read_message() => Step::Message(msg),
        };
        match step {
            Step::Ping => {
                let every = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
                next_ping = tokio::time::Instant::now() + Duration::from_millis(every as u64);
                if client.ping().await.is_ok() {
                    reg.set_ping_ms(client.ping_ms());
                }
            }
            Step::Reconcile => {
                if let Err(e) = reconcile_region(
                    hub,
                    reg,
                    &mut client,
                    synced,
                    &mut retention,
                    &mut prune_pending,
                )
                .await
                {
                    client.close().await;
                    return Err(e);
                }
            }
            Step::Message(msg) => {
                let msg = match msg {
                    Ok(msg) => msg,
                    Err(e) => {
                        if is_decode_error(&e) {
                            hub.invalidate_schema(&db);
                        }
                        client.close().await;
                        return Err(e);
                    }
                };
                let (ops, event) = match client.handle_message(msg) {
                    Ok(value) => value,
                    Err(e) => {
                        client.close().await;
                        return Err(e);
                    }
                };
                if let Err(e) = client.send_ops(ops).await {
                    client.close().await;
                    return Err(e);
                }
                reg.set_ping_ms(client.ping_ms());
                let mut replan = false;
                if let Some(event) = event {
                    match event {
                        ClientEvent::Ping => {}
                        ClientEvent::Transaction { tables } => {
                            if synced {
                                let effect = reg.apply_live_update(hub, tables);
                                if effect.touched_assets {
                                    prune_pending = true;
                                }
                                replan = effect.needs_replan;
                            }
                        }
                        ClientEvent::Applied { tables, .. } => {
                            replan = true;
                            if !synced {
                                let base = reg.desired_queries(true);
                                if !base.is_empty() && client.state().all_desired_applied(&base) {
                                    let tables = client.state().full_tables();
                                    reg.handle_initial_snapshot(hub, tables);
                                    synced = true;
                                    prune_pending = true;
                                    hub.bytes_read
                                        .fetch_add(client.bytes_read() as i64, Ordering::Relaxed);
                                    hub.request_clock_sync(port as u16, &db);
                                }
                            } else if reg.apply_snapshot_tables(hub, tables) {
                                prune_pending = true;
                            }
                        }
                        ClientEvent::Removed { tables, .. } => {
                            replan = true;
                            if synced && reg.apply_snapshot_tables(hub, tables) {
                                prune_pending = true;
                            }
                        }
                        ClientEvent::Rejected { key, tables, error } => {
                            replan = true;
                            if is_required_region_key(&key) {
                                hub.invalidate_schema(&db);
                                client.close().await;
                                return Err(format!(
                                    "region {} subscription rejected key={key}: {error}",
                                    reg.region
                                ));
                            }
                            hub.log(
                                2,
                                format!(
                                    "region {} subscription rejected key={key}: {error}",
                                    reg.region
                                ),
                            );
                            if synced
                                && !tables.is_empty()
                                && reg.apply_snapshot_tables(hub, tables)
                            {
                                prune_pending = true;
                            }
                        }
                    }
                }
                if replan {
                    if let Err(e) = reconcile_region(
                        hub,
                        reg,
                        &mut client,
                        synced,
                        &mut retention,
                        &mut prune_pending,
                    )
                    .await
                    {
                        client.close().await;
                        return Err(e);
                    }
                }
            }
        }
    }
}

// ---- global connection ----

fn global_desired(hub: &Arc<Hub>) -> BTreeMap<String, Vec<String>> {
    let inner = hub.inner.lock().unwrap();
    global_desired_for(
        &inner.accounts,
        &inner.global_identities,
        &inner.translation.locale,
    )
}

fn global_desired_for(
    accounts: &[Account],
    global_identities: &HashMap<u64, String>,
    locale: &str,
) -> BTreeMap<String, Vec<String>> {
    let mut desired = BTreeMap::new();
    if !locale.is_empty() && locale != "en" && crate::translate::valid_game_locale(locale) {
        desired.insert(
            format!("translations:{locale}"),
            vec![format!(
                "SELECT * FROM translation_corrections WHERE lang = '{locale}'"
            )],
        );
    }
    let mut ids: Vec<u64> = accounts.iter().map(|a| a.entity_id).collect();
    ids.sort_unstable();
    ids.dedup();
    for id in &ids {
        desired.insert(
            format!("user:{id}"),
            vec![format!("SELECT * FROM user_state WHERE entity_id = {id}")],
        );
    }
    let mut identities: Vec<String> = accounts
        .iter()
        .filter_map(|a| global_identities.get(&a.entity_id).cloned())
        .collect();
    identities.sort();
    identities.dedup();
    for ident in identities {
        desired.insert(
            format!("region:{ident}"),
            vec![format!(
                "SELECT * FROM user_region_state WHERE identity = {ident}"
            )],
        );
    }
    desired
}

fn settle_global(
    hub: &Arc<Hub>,
    client: &QueryClient,
    port: u16,
    desired: &BTreeMap<String, Vec<String>>,
    live: &mut bool,
    clock_requested: &mut bool,
) {
    if *live || !client.state().all_desired_applied(desired) {
        return;
    }
    *live = true;
    {
        let mut inner = hub.inner.lock().unwrap();
        inner.global_live = true;
    }
    if !*clock_requested {
        *clock_requested = true;
        hub.request_clock_sync(port, "idc-global");
    }
}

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
    let schema = hub
        .schema_for(port, "idc-global")
        .await
        .map_err(|e| format!("schema: {e}"))?;
    let url = subscribe_url(port, "idc-global");
    hub.dials.fetch_add(1, Ordering::Relaxed);
    let mut conn = Connection::connect(&url, &hub.user_agent).await?;
    let _ = conn.handshake().await?;
    let mut client = QueryClient::new(conn, schema);
    client.set_traffic(hub.traffic.clone(), "global".to_string());

    let mut live = false;
    let mut clock_requested = false;
    let initial = global_desired(hub);
    let subscribed = client.reconcile(&initial).await?;
    hub.subscribes
        .fetch_add(subscribed as i64, Ordering::Relaxed);
    settle_global(
        hub,
        &client,
        port,
        &initial,
        &mut live,
        &mut clock_requested,
    );
    let ping_ms = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
    let mut next_ping = tokio::time::Instant::now() + Duration::from_millis(ping_ms as u64);
    let mut stop = hub.stop_tx.subscribe();

    enum Step {
        Message(Result<ServerMessage, String>),
        Reconcile,
        Ping,
    }

    loop {
        if *stop.borrow() {
            client.close().await;
            return Ok(());
        }
        let step = tokio::select! {
            _ = stop.changed() => { client.close().await; return Ok(()); }
            _ = tokio::time::sleep_until(next_ping) => Step::Ping,
            _ = hub.global_reload.notified() => Step::Reconcile,
            msg = client.read_message() => Step::Message(msg),
        };
        match step {
            Step::Ping => {
                let every = hub.ping_every_ms.load(Ordering::Relaxed).max(1000);
                next_ping = tokio::time::Instant::now() + Duration::from_millis(every as u64);
                let _ = client.ping().await;
            }
            Step::Reconcile => {
                let desired = global_desired(hub);
                let n = match client.reconcile(&desired).await {
                    Ok(n) => n,
                    Err(e) => {
                        client.close().await;
                        return Err(e);
                    }
                };
                hub.subscribes.fetch_add(n as i64, Ordering::Relaxed);
                settle_global(
                    hub,
                    &client,
                    port,
                    &desired,
                    &mut live,
                    &mut clock_requested,
                );
            }
            Step::Message(msg) => {
                let msg = match msg {
                    Ok(msg) => msg,
                    Err(e) => {
                        if is_decode_error(&e) {
                            hub.invalidate_schema("idc-global");
                        }
                        client.close().await;
                        return Err(e);
                    }
                };
                let (ops, event) = match client.handle_message(msg) {
                    Ok(value) => value,
                    Err(e) => {
                        client.close().await;
                        return Err(e);
                    }
                };
                if let Err(e) = client.send_ops(ops).await {
                    client.close().await;
                    return Err(e);
                }
                if let Some(event) = event {
                    match event {
                        ClientEvent::Ping => {}
                        ClientEvent::Applied { key, tables } => {
                            let replace = key.starts_with("translations");
                            handle_global_tables(hub, &tables, replace);
                        }
                        ClientEvent::Removed { tables, .. }
                        | ClientEvent::Transaction { tables } => {
                            handle_global_tables(hub, &tables, false);
                        }
                        ClientEvent::Rejected { key, tables, error } => {
                            hub.log(
                                2,
                                format!("global subscription rejected key={key}: {error}"),
                            );
                            if !tables.is_empty() {
                                handle_global_tables(hub, &tables, false);
                            }
                        }
                    }
                }
                let desired = global_desired(hub);
                let n = match client.reconcile(&desired).await {
                    Ok(n) => n,
                    Err(e) => {
                        client.close().await;
                        return Err(e);
                    }
                };
                hub.subscribes.fetch_add(n as i64, Ordering::Relaxed);
                settle_global(
                    hub,
                    &client,
                    port,
                    &desired,
                    &mut live,
                    &mut clock_requested,
                );
            }
        }
    }
}

fn handle_global_tables(hub: &Arc<Hub>, tables: &[TableUpdate], replace_translations: bool) {
    let mut changed_text = false;
    let mut regions: HashMap<u64, i64> = HashMap::new();
    for t in tables {
        match t.table.as_str() {
            "translation_corrections" => {
                if hub.apply_translation_corrections(t, replace_translations) {
                    changed_text = true;
                }
            }
            "user_state" => {
                let ids: Vec<u64> = hub.accounts().iter().map(|a| a.entity_id).collect();
                let mut inner = hub.inner.lock().unwrap();
                // A region transfer deletes and reinserts user_state, so a
                // delete alone must not forget the identity: the region update
                // that follows is matched through it. sync_regions drops
                // identities of accounts no longer tracked.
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
    if changed_text {
        hub.rebuild_static_view();
    }
    for (id, region) in regions {
        hub.update_account_region(id, region);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::value::{Row, Val};
    use std::collections::HashMap as Map;

    fn account(id: u64) -> Account {
        Account {
            entity_id: id,
            username: format!("user{id}"),
            region: 1,
            asset_regions: Vec::new(),
            window_key: String::new(),
        }
    }

    fn row(pairs: &[(&str, Val)]) -> Row {
        let mut map = Map::new();
        for (key, value) in pairs {
            map.insert(std::sync::Arc::from(*key), value.clone());
        }
        Row::new(Val::Object(map))
    }

    fn all_fetch() -> Fetch {
        Fetch {
            health: true,
            satiation: true,
            current: true,
            passive: true,
            placeables: true,
            spawns: true,
        }
    }

    fn store_with(rows: &[(&str, Vec<Row>)]) -> Store {
        let mut store = Store::new();
        store.Replace(&Batch {
            tables: rows
                .iter()
                .map(|(table, rows)| TableUpdate {
                    table: (*table).to_string(),
                    inserts: rows.clone(),
                    deletes: Vec::new(),
                    events: Vec::new(),
                })
                .collect(),
            at_micros: 1,
        });
        store
    }

    fn enum_val(variant: i64) -> Val {
        Val::Array(vec![Val::Int(variant)])
    }

    fn some_val(value: u64) -> Val {
        Val::Array(vec![Val::Int(0), Val::UInt(value)])
    }

    #[test]
    fn base_queries_split_player_assets_and_spawns() {
        let accounts = vec![account(1), account(2)];
        let live: HashSet<u64> = [1].into_iter().collect();
        let desired = region_desired(&accounts, Some(&live), &Store::new(), &all_fetch(), true, 0);
        let player = desired.get("player:1").expect("live player set");
        assert!(player.iter().any(|q| q.contains("FROM player_state")));
        assert!(player
            .iter()
            .any(|q| q.contains("FROM craft_event") && q.contains("actor_entity_id = 1")));
        assert!(player.iter().any(|q| q.contains("FROM satiation_state")));
        assert!(player.iter().any(|q| q.contains("FROM health_state")));
        assert!(player.iter().all(|q| !q.contains(" OR ")));
        assert!(!desired.contains_key("player:2"));
        assert!(desired
            .get("assets:1")
            .unwrap()
            .iter()
            .any(|q| q.contains("passive_craft_state") && q.contains("owner_entity_id = 1")));
        assert!(desired
            .get("assets:2")
            .unwrap()
            .iter()
            .any(|q| q.contains("placeable_state") && q.contains("owner_entity_id = 2")));
        let spawns = desired.get("spawns").expect("spawns set");
        assert!(spawns.iter().any(|q| q.contains("FROM resource_state")));
        assert!(spawns.iter().any(|q| q.contains("FROM building_state")));
        assert!(!desired.keys().any(|k| k.starts_with("building:")
            || k.starts_with("target:")
            || k.starts_with("placeable-timers:")));

        let mut f = all_fetch();
        f.spawns = false;
        f.health = false;
        let desired = region_desired(&accounts, Some(&live), &Store::new(), &f, true, 0);
        assert!(!desired.contains_key("spawns"));
        assert!(desired["player:1"]
            .iter()
            .all(|q| !q.contains("health_state")));
    }

    #[test]
    fn retention_keeps_derived_sets_briefly_and_drops_base_immediately() {
        let t0 = Instant::now();
        let mut retention = Retention::default();
        let map = |items: &[(&str, &str)]| -> BTreeMap<String, Vec<String>> {
            items
                .iter()
                .map(|(key, query)| ((*key).to_string(), vec![(*query).to_string()]))
                .collect()
        };
        let base = map(&[("target:extract:1", "q"), ("player:1", "p")]);
        assert_eq!(retention.plan(base, t0).len(), 2);

        let player_only = map(&[("player:1", "p")]);
        let retained = retention.plan(player_only.clone(), t0 + Duration::from_secs(1));
        assert!(retained.contains_key("target:extract:1"));
        assert_eq!(
            retention.next_deadline(),
            Some(t0 + Duration::from_secs(1) + DERIVED_RETENTION)
        );

        let expired = retention.plan(player_only.clone(), t0 + Duration::from_secs(16));
        assert!(!expired.contains_key("target:extract:1"));
        assert!(retention.next_deadline().is_none());

        let dropped = retention.plan(BTreeMap::new(), t0 + Duration::from_secs(17));
        assert!(dropped.is_empty(), "base sets drop without grace");
        assert!(is_derived_key("claim:55"));

        let target = map(&[("target:build:2", "q")]);
        assert!(retention
            .plan(target.clone(), t0 + Duration::from_secs(18))
            .contains_key("target:build:2"));
        let held = retention.plan(BTreeMap::new(), t0 + Duration::from_secs(19));
        assert!(held.contains_key("target:build:2"));
        let again = retention.plan(target, t0 + Duration::from_secs(20));
        assert!(again.contains_key("target:build:2"));
        assert!(retention.next_deadline().is_none());
    }

    #[test]
    fn global_queries_split_translations_users_and_regions() {
        let accounts = vec![account(1), account(2)];
        let mut identities = Map::new();
        identities.insert(1u64, "0xabc".to_string());
        let desired = global_desired_for(&accounts, &identities, "jp");
        assert_eq!(
            desired["translations:jp"],
            vec!["SELECT * FROM translation_corrections WHERE lang = 'jp'"]
        );
        assert_eq!(
            desired["user:1"],
            vec!["SELECT * FROM user_state WHERE entity_id = 1"]
        );
        assert_eq!(
            desired["user:2"],
            vec!["SELECT * FROM user_state WHERE entity_id = 2"]
        );
        assert_eq!(
            desired["region:0xabc"],
            vec!["SELECT * FROM user_region_state WHERE identity = 0xabc"]
        );
        assert!(!desired.contains_key("region:user2"));
        assert_eq!(desired.len(), 4);
        let en = global_desired_for(&accounts, &identities, "en");
        assert!(!en.keys().any(|key| key.starts_with("translations")));
        assert_eq!(en.len(), 3);
    }

    #[test]
    fn basic_replan_tables_include_building_state() {
        let update = |table: &str| TableUpdate {
            table: table.into(),
            inserts: Vec::new(),
            deletes: Vec::new(),
            events: Vec::new(),
        };
        for table in [
            "player_action_state",
            "passive_craft_state",
            "placeable_state",
            "building_state",
        ] {
            assert!(
                tables_need_basic_replan(&[update(table)]),
                "{table} should trigger a replan"
            );
        }
        assert!(!tables_need_basic_replan(&[update("claim_state")]));
    }

    #[test]
    fn derived_queries_follow_store_targets_and_fetch_flags() {
        let accounts = vec![account(1), account(2)];
        let live: HashSet<u64> = [1].into_iter().collect();
        let store = store_with(&[
            (
                "placeable_state",
                vec![
                    row(&[
                        ("entity_id", Val::UInt(10)),
                        ("owner_entity_id", Val::UInt(1)),
                    ]),
                    row(&[
                        ("entity_id", Val::UInt(11)),
                        ("owner_entity_id", Val::UInt(1)),
                    ]),
                    row(&[
                        ("entity_id", Val::UInt(12)),
                        ("owner_entity_id", Val::UInt(2)),
                    ]),
                ],
            ),
            (
                "passive_craft_state",
                vec![row(&[
                    ("entity_id", Val::UInt(900)),
                    ("owner_entity_id", Val::UInt(1)),
                    ("building_entity_id", Val::UInt(20)),
                ])],
            ),
            (
                "building_state",
                vec![row(&[
                    ("entity_id", Val::UInt(20)),
                    ("claim_entity_id", Val::UInt(55)),
                ])],
            ),
            (
                "player_action_state",
                vec![
                    row(&[
                        ("auto_id", Val::UInt(1)),
                        ("entity_id", Val::UInt(1)),
                        ("action_type", enum_val(ACTION_EXTRACT)),
                        ("target", some_val(30)),
                    ]),
                    row(&[
                        ("auto_id", Val::UInt(2)),
                        ("entity_id", Val::UInt(1)),
                        ("action_type", enum_val(ACTION_CRAFT)),
                        ("target", some_val(40)),
                        ("recipe_id", some_val(5)),
                    ]),
                ],
            ),
        ]);

        let desired = region_desired(&accounts, Some(&live), &store, &all_fetch(), false, 0);
        let timers = desired.get("placeable-timers:1").expect("owner 1 timers");
        assert_eq!(
            timers[0],
            "SELECT * FROM placeable_growth_timer WHERE entity_id = 10 OR entity_id = 11"
        );
        assert!(desired.get("placeable-timers:2").unwrap()[0].contains("entity_id = 12"));
        let b20 = desired.get("building:20").expect("passive building");
        assert!(b20.iter().any(|q| q.contains("building_state")));
        let b20_progressive = b20
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(b20_progressive.contains("building_entity_id = 20"));
        assert!(b20_progressive.contains("owner_entity_id = 1"));
        assert!(b20_progressive.contains("owner_entity_id = 2"));
        assert!(!b20_progressive.contains("recipe_id"));
        assert_eq!(
            desired.get("claim:55").expect("passive city claim"),
            &vec!["SELECT * FROM claim_state WHERE entity_id = 55".to_string()]
        );
        let b40 = desired.get("building:40").expect("craft target building");
        assert!(b40
            .iter()
            .any(|q| q.contains("building_state WHERE entity_id = 40")));
        let b40_progressive = b40
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(b40_progressive.contains("building_entity_id = 40"));
        assert!(b40_progressive.contains("recipe_id = 5"));
        assert!(b40_progressive.contains("owner_entity_id = 1"));
        assert!(b40_progressive.contains("owner_entity_id = 2"));
        let target = desired.get("target:extract:30").expect("extract target");
        assert!(target.iter().any(|q| q.contains("resource_health_state")));
        assert!(target.iter().any(|q| q.contains("resource_state")));

        let mut f = all_fetch();
        f.current = false;
        let desired = region_desired(&accounts, Some(&live), &store, &f, false, 0);
        assert!(!desired.keys().any(|k| k.starts_with("target:")));
        assert!(!desired.contains_key("building:40"));
        let b20 = desired.get("building:20").expect("passive building");
        assert_eq!(b20.len(), 1);
        assert!(b20[0].contains("building_state"));
        assert!(desired.contains_key("claim:55"));
        assert!(desired.contains_key("placeable-timers:1"));

        let mut f = all_fetch();
        f.placeables = false;
        let desired = region_desired(&accounts, Some(&live), &store, &f, false, 0);
        assert!(!desired.keys().any(|k| k.starts_with("placeable-timers:")));
        assert!(desired["assets:1"]
            .iter()
            .all(|q| !q.contains("placeable_state")));

        let mut f = all_fetch();
        f.passive = false;
        let desired = region_desired(&accounts, Some(&live), &store, &f, false, 0);
        assert!(!desired.keys().any(|k| k.starts_with("claim:")));
        assert!(!desired.contains_key("building:20"));
        assert!(desired["assets:1"]
            .iter()
            .all(|q| !q.contains("passive_craft_state")));
    }

    #[test]
    fn progressive_query_uses_craft_project_and_falls_back_to_recipe() {
        let accounts = vec![account(1), account(2)];
        let live: HashSet<u64> = [1, 2].into_iter().collect();
        let craft = |auto_id: u64, owner: u64| {
            row(&[
                ("auto_id", Val::UInt(auto_id)),
                ("entity_id", Val::UInt(owner)),
                ("action_type", enum_val(ACTION_CRAFT)),
                ("target", some_val(40)),
                ("recipe_id", some_val(5)),
            ])
        };
        let project = |id: u64| {
            row(&[
                ("entity_id", Val::UInt(id)),
                ("owner_entity_id", Val::UInt(999)),
                ("building_entity_id", Val::UInt(40)),
                ("recipe_id", Val::Int(5)),
            ])
        };
        let mut store = store_with(&[("player_action_state", vec![craft(1, 1), craft(2, 2)])]);
        let desired = region_desired(&accounts, Some(&live), &store, &all_fetch(), false, 0);
        let b40 = desired.get("building:40").unwrap();
        let q = b40
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(q.contains("recipe_id = 5"));
        assert!(!q.contains("entity_id = 50"));
        assert!(!q.contains("entity_id = 51"));

        store.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "progressive_action_state".into(),
                inserts: vec![project(50), project(51)],
                deletes: Vec::new(),
                events: Vec::new(),
            }],
            at_micros: 1,
        });
        store.note_craft_event(&[row(&[
            ("actor_entity_id", Val::UInt(1)),
            ("target_entity_id", Val::UInt(50)),
        ])]);
        let desired = region_desired(&accounts, Some(&live), &store, &all_fetch(), false, 0);
        let b40 = desired.get("building:40").unwrap();
        let q = b40
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(q.contains("entity_id = 50"));
        assert!(
            q.contains("recipe_id = 5"),
            "unknown actor keeps recipe filter"
        );
        assert!(!q.contains("entity_id = 51"));

        store.note_craft_event(&[row(&[
            ("actor_entity_id", Val::UInt(2)),
            ("target_entity_id", Val::UInt(51)),
        ])]);
        let desired = region_desired(&accounts, Some(&live), &store, &all_fetch(), false, 0);
        let b40 = desired.get("building:40").unwrap();
        let q = b40
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(q.contains("entity_id = 50"));
        assert!(q.contains("entity_id = 51"));
        assert!(!q.contains("recipe_id"));
    }

    #[test]
    fn progressive_query_keeps_recent_craft_after_action_ends() {
        let accounts = vec![account(1), account(2)];
        let live: HashSet<u64> = [1, 2].into_iter().collect();
        let craft = |auto_id: u64, owner: u64, recipe: u64| {
            row(&[
                ("auto_id", Val::UInt(auto_id)),
                ("entity_id", Val::UInt(owner)),
                ("action_type", enum_val(ACTION_CRAFT)),
                ("target", some_val(40)),
                ("recipe_id", some_val(recipe)),
            ])
        };
        let project = row(&[
            ("entity_id", Val::UInt(51)),
            ("owner_entity_id", Val::UInt(999)),
            ("building_entity_id", Val::UInt(40)),
            ("recipe_id", Val::Int(5)),
        ]);
        let mut store =
            store_with(&[("player_action_state", vec![craft(1, 1, 5), craft(2, 2, 6)])]);
        store.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "progressive_action_state".into(),
                inserts: vec![project],
                deletes: Vec::new(),
                events: Vec::new(),
            }],
            at_micros: 10,
        });
        store.note_craft_event(&[row(&[
            ("actor_entity_id", Val::UInt(1)),
            ("target_entity_id", Val::UInt(51)),
        ])]);
        store.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "player_action_state".into(),
                inserts: Vec::new(),
                deletes: vec![craft(1, 1, 5)],
                events: Vec::new(),
            }],
            at_micros: 1_000,
        });
        store.drop_sticky(1);

        let desired = region_desired(&accounts, Some(&live), &store, &all_fetch(), false, 1_001);
        let b40 = desired.get("building:40").unwrap();
        let q = b40
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(q.contains("entity_id = 51"));

        let desired = region_desired(
            &accounts,
            Some(&live),
            &store,
            &all_fetch(),
            false,
            1_000 + RECENT_CRAFT_MICROS,
        );
        let b40 = desired.get("building:40").unwrap();
        let q = b40
            .iter()
            .find(|q| q.contains("progressive_action_state"))
            .unwrap();
        assert!(!q.contains("entity_id = 51"));
        assert!(!q.contains("recipe_id = 5"));
    }

    #[tokio::test]
    async fn user_state_delete_keeps_identity() {
        use crate::hub::{AccountsCallback, EventCallback, LogCallback};
        let cfg = crate::mygo::Config {
            cache_dir: std::env::temp_dir()
                .join("bitcraft-monitor-review-test")
                .to_string_lossy()
                .to_string(),
            user_agent: String::new(),
        };
        let on_events: EventCallback = Arc::new(|_| Ok(()));
        let on_accounts: AccountsCallback = Arc::new(|_| Ok(()));
        let on_log: LogCallback = Arc::new(|_, _| Ok(()));
        let hub = Hub::new(
            cfg,
            vec![account(1)],
            on_events,
            on_accounts,
            on_log,
            tokio::runtime::Handle::current(),
        );
        let ident = format!("0x{}", "ab".repeat(32));
        let row = row(&[
            ("entity_id", Val::UInt(1)),
            (
                "identity",
                Val::Object(Map::from([(
                    std::sync::Arc::from("__identity__"),
                    Val::Str(ident.clone()),
                )])),
            ),
        ]);
        handle_global_tables(
            &hub,
            &[TableUpdate {
                table: "user_state".into(),
                inserts: vec![row.clone()],
                deletes: Vec::new(),
                events: Vec::new(),
            }],
            false,
        );
        assert_eq!(
            hub.inner.lock().unwrap().global_identities.get(&1),
            Some(&ident)
        );
        handle_global_tables(
            &hub,
            &[TableUpdate {
                table: "user_state".into(),
                inserts: Vec::new(),
                deletes: vec![row],
                events: Vec::new(),
            }],
            false,
        );
        assert_eq!(
            hub.inner.lock().unwrap().global_identities.get(&1),
            Some(&ident),
            "delete alone must not forget the identity"
        );
    }
}
