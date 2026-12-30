//! Derived UI state and notification detection.

use crate::game::*;
use crate::model::*;
use crate::mygo::{
    AccountView, ActiveBuff, ActiveBuffStat, CurrentAction, Event, EventKind, PassiveCraft,
    Placeable, Position, SpawnRef, SpawnType, Travel,
};
use crate::store::{Change, Store};
use crate::value::{option_value, timestamp_micros, to_f64, to_i64, to_u64, Row};
use std::collections::{HashMap, HashSet};

pub const TRAVEL_GRACE_MS: i64 = 3000;
pub const MOBILE_MOTION_GRACE_MS: i64 = 500;

pub fn build_account_view(
    acc: &crate::mygo::Account,
    st: Option<&Store>,
    static_data: Option<&StaticData>,
    region_name: &str,
    now: i64,
    extras: &[(i64, &Store)],
) -> AccountView {
    let mut v = AccountView {
        entity_id: acc.entity_id,
        username: acc.username.clone(),
        region: acc.region,
        window_key: acc.window_key.clone(),
        region_name: region_name.to_string(),
        ..Default::default()
    };
    let mut stores: Vec<(&Store, i64)> = Vec::new();
    if let Some(s) = st {
        stores.push((s, acc.region));
    }
    for (region, store) in extras {
        stores.push((*store, *region));
    }
    if stores.is_empty() {
        return v;
    }
    if let Some(s) = st {
        fill_vitals(&mut v, s, static_data, now);
    }
    v.passive = passive_crafts(&stores, acc.entity_id, static_data, now);
    let raw_stores: Vec<&Store> = stores.iter().map(|(store, _)| *store).collect();
    v.placeables = placeables(&raw_stores, acc.entity_id, static_data, now);
    v
}

fn fill_vitals(v: &mut AccountView, st: &Store, static_data: Option<&StaticData>, now: i64) {
    if let Some(row) = st.row("player_state", v.entity_id) {
        v.has_data = true;
        v.online = row_bool(row, "signed_in").unwrap_or(false);
    } else {
        for table in [
            "stamina_state",
            "satiation_state",
            "health_state",
            "character_stats_state",
            "mobile_entity_state",
        ] {
            if st.row(table, v.entity_id).is_some() {
                v.has_data = true;
                break;
            }
        }
    }
    if let Some(row) = st.row("stamina_state", v.entity_id) {
        v.stamina = row_f64(row, "stamina").unwrap_or(0.0);
    }
    if let Some(row) = st.row("satiation_state", v.entity_id) {
        v.satiation = row_f64(row, "satiation").unwrap_or(0.0);
    }
    if let Some(row) = st.row("health_state", v.entity_id) {
        v.health = row_f64(row, "health").unwrap_or(0.0);
    }
    if let Some(row) = st.row("character_stats_state", v.entity_id) {
        if let Some(values) = row.get("values").and_then(|v| v.as_array()) {
            if let Some(x) = values.first() {
                v.max_health = to_f64(Some(x)).unwrap_or(0.0);
            }
            if let Some(x) = values.get(1) {
                v.max_stamina = to_f64(Some(x)).unwrap_or(0.0);
            }
            if let Some(x) = values.get(MAX_SATIATION_STAT) {
                v.max_satiation = to_f64(Some(x)).unwrap_or(0.0);
            }
        }
    }
    v.travel = travel_state(st, v.entity_id, now);
    v.position = mobile_position(st.row("mobile_entity_state", v.entity_id));
    v.attacking = attacking(st, v.entity_id);
    v.current = current_action(st, static_data, v.entity_id);
    v.buffs = active_buffs(st, static_data, v.entity_id, now);
    let health_low = st
        .row("health_state", v.entity_id)
        .and_then(|r| row_f64(r, "health"))
        .map(|h| h <= 0.0)
        .unwrap_or(false);
    let death = death_state(st, v.entity_id, now, health_low);
    v.stunned = death.stunned;
    v.knocked_out = death.knocked_out;
    v.idle_since_micros = idle_since(st, v, now, &death);
}

#[derive(Default)]
struct DeathState {
    stunned: bool,
    knocked_out: bool,
    knocked_out_since: Option<i64>,
    suppress_idle: bool,
}

fn death_state(st: &Store, id: u64, now: i64, health_low: bool) -> DeathState {
    let death_row = st
        .iter_rows_where("player_action_state", "entity_id", id)
        .find(|row| enum_tag(row.get("action_type")) == ACTION_DEATH);
    if let Some(row) = death_row {
        let Some(end_ms) = action_end_ms(row) else {
            return DeathState {
                knocked_out: true,
                suppress_idle: true,
                ..Default::default()
            };
        };
        let end = end_ms.saturating_mul(1000);
        if now < end {
            return DeathState {
                stunned: true,
                suppress_idle: true,
                ..Default::default()
            };
        }
        return DeathState {
            knocked_out: true,
            knocked_out_since: Some(end),
            ..Default::default()
        };
    }
    if health_low {
        return DeathState {
            suppress_idle: true,
            ..Default::default()
        };
    }
    DeathState::default()
}

fn idle_since(st: &Store, v: &AccountView, now: i64, death: &DeathState) -> i64 {
    if !v.online || death.suppress_idle {
        return 0;
    }
    if let Some(at) = death.knocked_out_since {
        return if at > now { now } else { at };
    }
    let working = v.current.as_ref().map(|c| !c.paused).unwrap_or(false);
    let walking = v.travel.as_ref().map(|t| t.walking).unwrap_or(false);
    if working || v.attacking || walking {
        return 0;
    }
    if has_active_action(st, v.entity_id, now) {
        return 0;
    }
    let Some(mut at) = st.last_active(v.entity_id) else {
        return 0;
    };
    if at == 0 {
        return 0;
    }
    for t in [
        st.last_stamina_change(v.entity_id),
        st.last_health_change(v.entity_id),
    ]
    .into_iter()
    .flatten()
    {
        if t > at {
            at = t;
        }
    }
    if let Some(end) = last_move_end(st, v.entity_id) {
        if end > at {
            at = end;
        }
    }
    if at > now {
        return now;
    }
    at
}

fn has_active_action(st: &Store, id: u64, now: i64) -> bool {
    for row in st.iter_rows_where("player_action_state", "entity_id", id) {
        let atype = enum_tag(row.get("action_type"));
        if atype == ACTION_NONE || atype == ACTION_DEATH {
            continue;
        }
        if atype == ACTION_PLAYER_MOVE || atype == ACTION_DEPLOYABLE_MOVE {
            if let Some(end) = move_end_micros(row) {
                if now <= end + TRAVEL_GRACE_MS * 1000 {
                    return true;
                }
            }
            continue;
        }
        if is_work_action(atype) && work_row_paused(row) {
            continue;
        }
        return true;
    }
    false
}

fn last_move_end(st: &Store, id: u64) -> Option<i64> {
    let mut latest: Option<i64> = None;
    for row in st.iter_rows_where("player_action_state", "entity_id", id) {
        let atype = enum_tag(row.get("action_type"));
        if atype != ACTION_PLAYER_MOVE && atype != ACTION_DEPLOYABLE_MOVE {
            continue;
        }
        if let Some(end) = move_end_micros(row) {
            latest = Some(latest.map(|v| v.max(end)).unwrap_or(end));
        }
    }
    latest
}

fn passive_crafts(
    stores: &[(&Store, i64)],
    owner: u64,
    static_data: Option<&StaticData>,
    now: i64,
) -> Vec<PassiveCraft> {
    struct Raw<'a> {
        store: &'a Store,
        region: i64,
        recipe_id: i64,
        status: i64,
        city_id: u64,
        building_desc: Option<i64>,
        eta_micros: i64,
        remaining_ms: i64,
        count: i64,
    }
    let mut crafts: Vec<Raw> = Vec::new();
    let mut merged: HashMap<(u64, i64, i64), usize> = HashMap::new();
    for &(store, region) in stores {
        for row in store.iter_rows_where("passive_craft_state", "owner_entity_id", owner) {
            let recipe_id = row_i64(row, "recipe_id").unwrap_or(0);
            let status = enum_tag(row.get("status"));
            let building =
                row_u64(row, "building_entity_id").and_then(|id| store.row("building_state", id));
            let city_id = building
                .and_then(|b| row_u64(b, "claim_entity_id"))
                .unwrap_or(0);
            let building_desc = building.and_then(|b| row_i64(b, "building_description_id"));
            let (mut eta_micros, mut remaining_ms) = (0, 0);
            if status == PASSIVE_PROCESSING {
                if let (Some(s), Some(micros)) = (
                    static_data.and_then(|s| s.recipe(recipe_id)),
                    timestamp_micros(row.get("timestamp")),
                ) {
                    eta_micros = micros + (s.time * 1_000_000.0) as i64;
                    remaining_ms = (eta_micros - now) / 1000;
                }
            }
            if let Some(&i) = merged.get(&(city_id, recipe_id, status)) {
                let current = &mut crafts[i];
                current.count += 1;
                if remaining_ms > current.remaining_ms {
                    let count = current.count;
                    *current = Raw {
                        store,
                        region,
                        recipe_id,
                        status,
                        city_id,
                        building_desc,
                        eta_micros,
                        remaining_ms,
                        count,
                    };
                }
                continue;
            }
            merged.insert((city_id, recipe_id, status), crafts.len());
            crafts.push(Raw {
                store,
                region,
                recipe_id,
                status,
                city_id,
                building_desc,
                eta_micros,
                remaining_ms,
                count: 1,
            });
        }
    }
    let mut out: Vec<PassiveCraft> = crafts
        .into_iter()
        .map(|raw| {
            let city = if raw.city_id == 0 {
                String::new()
            } else {
                raw.store
                    .row("claim_state", raw.city_id)
                    .map(|c| row_str(c, "name").unwrap_or("").to_string())
                    .unwrap_or_default()
            };
            PassiveCraft {
                recipe_id: raw.recipe_id,
                name: static_data
                    .map(|s| s.recipe_name(raw.recipe_id))
                    .unwrap_or_default(),
                building: raw
                    .building_desc
                    .and_then(|id| static_data.map(|s| s.building_name(id)))
                    .unwrap_or_default(),
                city_id: raw.city_id,
                city,
                region: raw.region,
                status: raw.status,
                eta_micros: raw.eta_micros,
                remaining_ms: raw.remaining_ms,
                count: raw.count,
            }
        })
        .collect();
    out.sort_by(|a, b| {
        passive_city_rank(a)
            .cmp(&passive_city_rank(b))
            .then_with(|| a.city.cmp(&b.city))
            .then_with(|| a.city_id.cmp(&b.city_id))
            .then_with(|| a.status.cmp(&b.status))
            .then_with(|| {
                if a.status == PASSIVE_PROCESSING {
                    a.eta_micros.cmp(&b.eta_micros)
                } else {
                    std::cmp::Ordering::Equal
                }
            })
            .then_with(|| a.name.cmp(&b.name))
    });
    out
}

fn passive_city_rank(c: &PassiveCraft) -> u8 {
    if c.city_id == 0 {
        2
    } else if c.city.is_empty() {
        1
    } else {
        0
    }
}

fn placeables(
    stores: &[&Store],
    owner: u64,
    static_data: Option<&StaticData>,
    now: i64,
) -> Vec<Placeable> {
    let mut items: Vec<Placeable> = Vec::new();
    for store in stores {
        let mut timers: HashMap<u64, &Row> = HashMap::new();
        for row in store.iter_rows("placeable_growth_timer") {
            if let Some(id) = row_u64(row, "entity_id") {
                timers.insert(id, row);
            }
        }
        for row in store.iter_rows_where("placeable_state", "owner_entity_id", owner) {
            let Some(entity_id) = row_u64(row, "entity_id") else {
                continue;
            };
            let Some(timer) = timers.get(&entity_id) else {
                continue;
            };
            let Some(micros) = schedule_at_micros(timer.get("scheduled_at")) else {
                continue;
            };
            let placeable_id = row_i64(row, "placeable_id").unwrap_or(0);
            let name = static_data
                .map(|s| s.placeable_name(placeable_id))
                .unwrap_or_default();
            items.push(Placeable {
                placeable_id,
                name,
                remaining_ms: (micros - now) / 1000,
                count: 1,
            });
        }
    }
    let mut merged: HashMap<i64, usize> = HashMap::new();
    let mut out: Vec<Placeable> = Vec::new();
    for p in items {
        if let Some(&i) = merged.get(&p.placeable_id) {
            out[i].count += p.count;
            if p.remaining_ms > out[i].remaining_ms {
                let mut p = p;
                p.count = out[i].count;
                out[i] = p;
            }
            continue;
        }
        merged.insert(p.placeable_id, out.len());
        out.push(p);
    }
    out.sort_by(|a, b| {
        a.remaining_ms
            .cmp(&b.remaining_ms)
            .then_with(|| a.name.cmp(&b.name))
    });
    out
}

// ---- actions ----

pub fn attacking(st: &Store, id: u64) -> bool {
    st.iter_rows_where("player_action_state", "entity_id", id)
        .any(|r| enum_tag(r.get("action_type")) == ACTION_ATTACK)
}

fn resolve_action(
    st: &Store,
    static_data: Option<&StaticData>,
    owner: u64,
    row: &Row,
    project: u64,
) -> Option<CurrentAction> {
    match action_type(row)? {
        ACTION_EXTRACT => gather_action(st, static_data, row),
        ACTION_BUILD => Some(build_action(st, static_data, row)),
        ACTION_TERRAFORM => Some(terraform_action(st, static_data, row)),
        ACTION_CRAFT => Some(craft_action(st, static_data, owner, row, project)),
        _ => None,
    }
}

fn current_action(st: &Store, static_data: Option<&StaticData>, id: u64) -> Option<CurrentAction> {
    if attacking(st, id) {
        return None;
    }
    let rows: Vec<&Row> = st
        .iter_rows_where("player_action_state", "entity_id", id)
        .collect();
    if let Some(row) = select_action_row(&rows) {
        let atype = enum_tag(row.get("action_type"));
        if is_work_action(atype) {
            if !work_row_paused(row) {
                return resolve_action(st, static_data, id, row, 0);
            }
        } else if atype != ACTION_NONE {
            return None;
        }
    }
    let work = st.sticky_work_for(id)?;
    let mut action = resolve_action(st, static_data, id, &work.row, work.project)?;
    if sticky_action_finished(st, static_data, id, &work.row, work.project) {
        // Stale sticky state is dropped by clear_finished_sticky when the Hub
        // builds the next snapshot.
        return None;
    }
    action.paused = true;
    Some(action)
}

/// Drops a paused-work memory whose action can no longer be displayed because
/// the target is finished or gone. Matches the Go view, which cleared stale
/// sticky state while building the account view.
pub fn clear_finished_sticky(st: &mut Store, static_data: Option<&StaticData>, owner: u64) {
    if !st.has_sticky(owner) || attacking(st, owner) {
        return;
    }
    let rows: Vec<&Row> = st
        .iter_rows_where("player_action_state", "entity_id", owner)
        .collect();
    if let Some(row) = select_action_row(&rows) {
        let atype = enum_tag(row.get("action_type"));
        if is_work_action(atype) {
            if !work_row_paused(row) {
                return;
            }
        } else if atype != ACTION_NONE {
            return;
        }
    }
    let Some(work) = st.sticky_work_for(owner) else {
        return;
    };
    if resolve_action(st, static_data, owner, &work.row, work.project).is_none()
        || sticky_action_finished(st, static_data, owner, &work.row, work.project)
    {
        st.clear_sticky(owner);
    }
}

fn sticky_action_finished(
    st: &Store,
    static_data: Option<&StaticData>,
    owner: u64,
    row: &Row,
    project: u64,
) -> bool {
    match action_type(row) {
        Some(ACTION_EXTRACT) => {
            let Some(target) = action_target(Some(row)) else {
                return true;
            };
            let Some(health) = st.row("resource_health_state", target) else {
                return false;
            };
            row_f64(health, "health").unwrap_or(0.0) <= 0.0
        }
        Some(ACTION_BUILD) => {
            let Some(target) = action_target(Some(row)) else {
                return true;
            };
            let Some(site) = st.row("project_site_state", target) else {
                return false;
            };
            let mut recipe = row_i64(row, "recipe_id").unwrap_or(0);
            if recipe == 0 {
                recipe = row_i64(site, "construction_recipe_id").unwrap_or(0);
            }
            if recipe == 0 {
                return true;
            }
            let Some(c) = static_data.and_then(|s| s.construction(recipe)) else {
                return false;
            };
            if c.actions <= 0 {
                return false;
            }
            let progress = row_i64(site, "progress").unwrap_or(0);
            progress >= c.actions
        }
        Some(ACTION_CRAFT) => {
            let Some((_, building, recipe)) = craft_row_target(Some(row)) else {
                return true;
            };
            let Some(project_row) = resolve_craft_project_for(st, owner, building, recipe, project)
            else {
                return false;
            };
            let Some(r) = static_data.and_then(|s| s.recipe(recipe)) else {
                return false;
            };
            let count = row_i64(&project_row, "craft_count").unwrap_or(0);
            let progress = row_i64(&project_row, "progress").unwrap_or(0);
            if r.actions <= 0 || count <= 0 {
                return false;
            }
            progress >= r.actions * count
        }
        Some(ACTION_TERRAFORM) => action_target(Some(row)).is_none(),
        _ => true,
    }
}

fn build_action(st: &Store, static_data: Option<&StaticData>, row: &Row) -> CurrentAction {
    let mut action = CurrentAction {
        action_type: ACTION_BUILD,
        recipe_id: -1,
        ..Default::default()
    };
    let Some(target) = option_value(row.get("target")) else {
        return action;
    };
    let Some(site) = to_u64(Some(target)) else {
        return action;
    };
    action.target = site;
    action.has_target = true;
    let mut recipe = option_value(row.get("recipe_id"))
        .and_then(|v| to_i64(Some(v)))
        .unwrap_or(0);
    let mut progress = 0;
    if let Some(site_row) = st.row("project_site_state", site) {
        if recipe == 0 {
            recipe = row_i64(site_row, "construction_recipe_id").unwrap_or(0);
        }
        progress = row_i64(site_row, "progress").unwrap_or(0);
    }
    if recipe == 0 {
        return action;
    }
    action.recipe_id = recipe;
    if let Some(c) = static_data.and_then(|s| s.construction(recipe)) {
        action.name = static_data
            .map(|s| s.construction_name(recipe))
            .unwrap_or_default();
        action.value = progress as f64;
        action.max = c.actions as f64;
    }
    action
}

fn terraform_action(st: &Store, static_data: Option<&StaticData>, row: &Row) -> CurrentAction {
    let mut action = CurrentAction {
        action_type: ACTION_TERRAFORM,
        recipe_id: -1,
        ..Default::default()
    };
    let Some(site) = option_value(row.get("target")).and_then(|v| to_u64(Some(v))) else {
        return action;
    };
    let Some(diff) = option_value(row.get("recipe_id")).and_then(|v| to_i64(Some(v))) else {
        return action;
    };
    action.recipe_id = diff;
    action.max = static_data
        .map(|s| s.terraform_actions(diff) as f64)
        .unwrap_or(0.0);
    if let Some(site_row) = st.row("terraform_progress_state", site) {
        if let Some(p) = row_i64(site_row, "progress") {
            action.value = p.max(0) as f64;
        }
    }
    action
}

fn craft_action(
    st: &Store,
    static_data: Option<&StaticData>,
    owner: u64,
    row: &Row,
    project: u64,
) -> CurrentAction {
    let mut action = CurrentAction {
        action_type: ACTION_CRAFT,
        recipe_id: -1,
        ..Default::default()
    };
    if let Some(id) = option_value(row.get("recipe_id")).and_then(|v| to_i64(Some(v))) {
        action.recipe_id = id;
        action.name = static_data.map(|s| s.recipe_name(id)).unwrap_or_default();
    }
    if let Some(id) = option_value(row.get("target")).and_then(|v| to_u64(Some(v))) {
        action.target = id;
        action.has_target = true;
    }
    let Some(project_row) =
        resolve_craft_project_for(st, owner, action.target, action.recipe_id, project)
    else {
        return action;
    };
    let count = row_i64(&project_row, "craft_count").unwrap_or(0);
    let progress = row_i64(&project_row, "progress").unwrap_or(0);
    if let Some(r) = static_data.and_then(|s| s.recipe(action.recipe_id)) {
        if r.actions > 0 && count > 0 {
            action.value = progress as f64;
            action.max = (r.actions * count) as f64;
        }
    }
    action
}

fn resolve_craft_project_for(
    st: &Store,
    owner: u64,
    building: u64,
    recipe_id: i64,
    project: u64,
) -> Option<Row> {
    if project == 0 {
        return resolve_craft_project(st, owner, building, recipe_id, 0, None).map(|r| r.0);
    }
    let row = st.row("progressive_action_state", project)?;
    if !project_matches(row, building, recipe_id) {
        return None;
    }
    Some(row.clone())
}

fn gather_action(st: &Store, static_data: Option<&StaticData>, row: &Row) -> Option<CurrentAction> {
    let id = option_value(row.get("target")).and_then(|v| to_u64(Some(v)))?;
    let mut action = CurrentAction {
        action_type: ACTION_EXTRACT,
        recipe_id: -1,
        target: id,
        has_target: true,
        ..Default::default()
    };
    if let Some(health) = st.row("resource_health_state", id) {
        action.value = row_f64(health, "health").unwrap_or(0.0);
    }
    if let Some(state) = st.row("resource_state", id) {
        if let Some(resource_id) = row_i64(state, "resource_id") {
            if let Some(res) = static_data.and_then(|s| s.resource(resource_id)) {
                action.name = res.name.clone();
                action.max = res.max_health;
            }
        }
    }
    Some(action)
}

fn resolve_craft_project(
    st: &Store,
    owner: u64,
    building: u64,
    recipe_id: i64,
    extra_id: u64,
    extra_row: Option<&Row>,
) -> Option<(Row, u64)> {
    if let Some(id) = st.craft_project(owner) {
        if let Some(row) = st.row("progressive_action_state", id) {
            if project_matches(row, building, recipe_id) {
                return Some((row.clone(), id));
            }
        }
        if id == extra_id {
            if let Some(row) = extra_row {
                if project_matches(row, building, recipe_id) {
                    return Some((row.clone(), id));
                }
            }
        }
    }
    find_project(st, owner, recipe_id, building, extra_row)
}

fn find_project(
    st: &Store,
    owner: u64,
    recipe_id: i64,
    building: u64,
    extra_row: Option<&Row>,
) -> Option<(Row, u64)> {
    let mut best: Option<Row> = None;
    let mut best_id = 0u64;
    let mut best_lock: i64 = -1;
    let mut consider = |row: &Row| -> bool {
        if !project_matches(row, building, recipe_id) {
            return false;
        }
        if owner != 0 && row_u64(row, "owner_entity_id") == Some(owner) {
            best = Some(row.clone());
            best_id = row_u64(row, "entity_id").unwrap_or(0);
            return true;
        }
        let lock = timestamp_micros(row.get("lock_expiration")).unwrap_or(0);
        if best.is_none() || lock > best_lock {
            best = Some(row.clone());
            best_id = row_u64(row, "entity_id").unwrap_or(0);
            best_lock = lock;
        }
        false
    };
    for row in st.iter_rows("progressive_action_state") {
        if consider(row) {
            return Some((best.unwrap(), best_id));
        }
    }
    if let Some(extra) = extra_row {
        if consider(extra) {
            return Some((best.unwrap(), best_id));
        }
    }
    best.map(|r| (r, best_id))
}

// ---- buffs ----

fn active_buffs(
    st: &Store,
    static_data: Option<&StaticData>,
    id: u64,
    now: i64,
) -> Vec<ActiveBuff> {
    let Some(row) = st.row("active_buff_state", id) else {
        return Vec::new();
    };
    let mut buffs = Vec::new();
    for entry in active_buff_rows(row) {
        let buff_id = entry.id;
        if buff_id == 11 {
            // Carrying Cargo has no meaningful badge content.
            continue;
        }
        let Some(desc) = static_data.and_then(|s| s.buff(buff_id)) else {
            continue;
        };
        let Some(static_inner) = static_data else {
            continue;
        };
        if desc.name.is_empty() {
            continue;
        }
        let mut values: Vec<f64> = Vec::new();
        if let Some(arr) = entry.values.and_then(|v| v.as_array()) {
            for raw in arr {
                if let Some(v) = to_f64(Some(raw)) {
                    values.push(v);
                }
            }
        }
        let category = if desc.category.is_empty() {
            classify_buff(&desc.name, &desc.buff_type, desc.beneficial)
        } else {
            desc.category.clone()
        };
        let mut b = ActiveBuff {
            id: buff_id,
            name: desc.name.clone(),
            category,
            family: buff_family_key(buff_id, desc),
            icon: desc.icon,
            beneficial: desc.beneficial,
            remaining_ms: 0,
            persistent: false,
            stats: Vec::new(),
        };
        for (i, stat) in desc.stats.iter().enumerate() {
            let value = values.get(i).copied().unwrap_or(stat.value);
            let name = static_inner.stat_name(stat.r#type);
            if name.is_empty() {
                continue;
            }
            b.stats.push(ActiveBuffStat {
                name,
                value,
                percent: stat.percent,
            });
        }
        if let Some(end) = buff_end_micros(entry.start, entry.duration) {
            if now >= end {
                continue;
            }
            b.remaining_ms = (end - now) / 1000;
        } else {
            b.persistent = true;
        }
        buffs.push(b);
    }
    buffs.sort_by(|a, b| {
        b.beneficial
            .cmp(&a.beneficial)
            .then_with(|| a.persistent.cmp(&b.persistent))
            .then_with(|| a.remaining_ms.cmp(&b.remaining_ms))
            .then_with(|| a.name.cmp(&b.name))
    });
    buffs
}

// mobile_position reads the row's offset coordinates, which are fixed-point
// small hex tiles scaled by 1000.
fn mobile_position(row: Option<&Row>) -> Option<Position> {
    let row = row?;
    Some(Position {
        x: row_f64(row, "location_x")? / 1000.0,
        z: row_f64(row, "location_z")? / 1000.0,
        dimension: row_i64(row, "dimension").unwrap_or(0),
    })
}

// ---- travel ----

fn travel_state(st: &Store, id: u64, now: i64) -> Option<Travel> {
    let action_end = move_action_end_micros(st, id, now);
    let end_micros = match action_end {
        Some(end) => end,
        None => st
            .last_moved(id)
            .filter(|&at| now >= at && now - at <= MOBILE_MOTION_GRACE_MS * 1000)?,
    };
    Some(Travel {
        walking: true,
        ends_at_micros: end_micros,
    })
}

fn move_action_end_micros(st: &Store, id: u64, now: i64) -> Option<i64> {
    let mut chosen: Option<(bool, i64)> = None;
    for r in st.iter_rows_where("player_action_state", "entity_id", id) {
        let atype = enum_tag(r.get("action_type"));
        if atype != ACTION_PLAYER_MOVE && atype != ACTION_DEPLOYABLE_MOVE {
            continue;
        }
        let Some(end_ms) = move_end_micros(r) else {
            continue;
        };
        let end_micros = end_ms * 1000;
        if now > end_micros + TRAVEL_GRACE_MS * 1000 {
            continue;
        }
        let base = enum_tag(r.get("layer")) == 0;
        if base || chosen.is_none() {
            chosen = Some((base, end_micros));
            if base {
                break;
            }
        }
    }
    chosen.map(|(_, end)| end)
}

// ---- event detection ----

pub fn detect_events(
    changes: &[Change],
    st: &mut Store,
    static_data: Option<&StaticData>,
    tracked: &HashSet<u64>,
    now: i64,
) -> Vec<Event> {
    let placeable_rows = placeable_rows_of(changes);
    let mut inserted_placeables: Vec<InsertedPlaceable> = changes
        .iter()
        .filter(|ch| ch.table == "placeable_state" && ch.before.is_none())
        .filter_map(|ch| {
            let row = ch.after.as_ref()?;
            Some(InsertedPlaceable {
                owner: row_u64(row, "owner_entity_id").unwrap_or(0),
                placeable_id: row_i64(row, "placeable_id").unwrap_or(0),
                used: false,
            })
        })
        .collect();
    let mut passive: HashMap<(u64, i64), PassiveCandidate> = HashMap::new();
    let mut placeables: HashMap<(u64, i64), i64> = HashMap::new();
    let mut grown: HashSet<u64> = HashSet::new();
    let mut ctx = EventCtx {
        st,
        static_data,
        tracked,
        now,
        changes,
        placeable_rows: &placeable_rows,
        inserted_placeables: &mut inserted_placeables,
        events: Vec::new(),
    };
    for ch in changes {
        match ch.table.as_str() {
            "stamina_state" => ctx.stamina(ch),
            "passive_craft_state" => ctx.passive_craft(ch, &mut passive),
            "placeable_state" => ctx.placeable(ch, &mut placeables, &mut grown),
            "placeable_growth_timer" => ctx.placeable_timer(ch, &mut placeables, &mut grown),
            "progressive_action_state" => ctx.progressive(ch),
            "project_site_state" => ctx.project_site(ch),
            "terraform_progress_state" => ctx.terraform(ch),
            "resource_health_state" => ctx.resource_health(ch),
            "satiation_state" => ctx.satiation(ch),
            "health_state" => ctx.health(ch),
            _ => {}
        }
    }
    let EventCtx { st, mut events, .. } = ctx;
    for (_, c) in passive {
        if has_open_passive(st, c.account, c.recipe) {
            continue;
        }
        events.push(Event {
            kind: EventKind::EventPassiveDone,
            account_id: c.account,
            recipe_id: c.recipe,
            building: c.building,
            building_name: c.building_name,
            building_description_id: c.building_desc,
            count: completed_passives(st, c.account, c.recipe),
            ..Default::default()
        });
    }
    for ((account, placeable_id), count) in placeables {
        events.push(Event {
            kind: EventKind::EventPlaceableGrown,
            account_id: account,
            placeable_id,
            count,
            ..Default::default()
        });
    }
    events
}

struct PassiveCandidate {
    account: u64,
    building: u64,
    building_name: String,
    building_desc: i64,
    recipe: i64,
}

struct InsertedPlaceable {
    owner: u64,
    placeable_id: i64,
    used: bool,
}

struct EventCtx<'a> {
    st: &'a mut Store,
    static_data: Option<&'a StaticData>,
    tracked: &'a HashSet<u64>,
    now: i64,
    changes: &'a [Change],
    placeable_rows: &'a HashMap<u64, Row>,
    inserted_placeables: &'a mut Vec<InsertedPlaceable>,
    events: Vec<Event>,
}

impl<'a> EventCtx<'a> {
    fn stamina(&mut self, ch: &Change) {
        if !self.tracked.contains(&ch.key) || ch.before.is_none() || ch.after.is_none() {
            return;
        }
        let before = row_f64(ch.before.as_ref().unwrap(), "stamina");
        let after = row_f64(ch.after.as_ref().unwrap(), "stamina");
        let (Some(before), Some(after)) = (before, after) else {
            return;
        };
        let max = max_stamina(self.st, ch.key);
        if max <= 0.0 {
            return;
        }
        let (used, full) = self.st.stamina_refill(ch.key, before, after, max);
        if full {
            self.events.push(Event {
                kind: EventKind::EventStaminaFull,
                account_id: ch.key,
                value: after,
                max,
                used,
                ..Default::default()
            });
        }
    }

    fn satiation(&mut self, ch: &Change) {
        if !self.tracked.contains(&ch.key) || ch.before.is_none() || ch.after.is_none() {
            return;
        }
        let before = row_f64(ch.before.as_ref().unwrap(), "satiation");
        let after = row_f64(ch.after.as_ref().unwrap(), "satiation");
        let (Some(before), Some(after)) = (before, after) else {
            return;
        };
        if before == after {
            return;
        }
        let max = max_satiation(self.st, ch.key);
        if max <= 0.0 {
            return;
        }
        self.events.push(Event {
            kind: EventKind::EventSatiationChanged,
            account_id: ch.key,
            value: after,
            max,
            ..Default::default()
        });
    }

    fn health(&mut self, ch: &Change) {
        if !self.tracked.contains(&ch.key) || ch.before.is_none() || ch.after.is_none() {
            return;
        }
        let before = row_f64(ch.before.as_ref().unwrap(), "health");
        let after = row_f64(ch.after.as_ref().unwrap(), "health");
        let (Some(before), Some(after)) = (before, after) else {
            return;
        };
        if before == after {
            return;
        }
        let max = max_health(self.st, ch.key);
        if max <= 0.0 {
            return;
        }
        self.events.push(Event {
            kind: EventKind::EventHealthChanged,
            account_id: ch.key,
            value: after,
            max,
            loss: before - after,
            ..Default::default()
        });
    }

    fn passive_craft(&mut self, ch: &Change, passive: &mut HashMap<(u64, i64), PassiveCandidate>) {
        let Some(after) = ch.after.as_ref() else {
            return;
        };
        let owner = owner_of(ch);
        if !self.tracked.contains(&owner) {
            return;
        }
        if enum_tag(after.get("status")) != PASSIVE_COMPLETE {
            return;
        }
        if let Some(before) = ch.before.as_ref() {
            if enum_tag(before.get("status")) == PASSIVE_COMPLETE {
                return;
            }
        }
        let building = row_u64(after, "building_entity_id").unwrap_or(0);
        let recipe = row_i64(after, "recipe_id").unwrap_or(0);
        let key = (owner, recipe);
        passive.entry(key).or_insert_with(|| {
            let building_name = building_name_of_row(self.st, self.static_data, after);
            let building_desc = building_description_id(self.st, after);
            PassiveCandidate {
                account: owner,
                building,
                building_name,
                building_desc,
                recipe,
            }
        });
    }

    fn placeable(
        &mut self,
        ch: &Change,
        placeables: &mut HashMap<(u64, i64), i64>,
        grown: &mut HashSet<u64>,
    ) {
        if ch.after.is_some() || ch.before.is_none() {
            return;
        }
        let before = ch.before.as_ref().unwrap();
        let entity_id = row_u64(before, "entity_id").unwrap_or(ch.key);
        let timer = self.timer_for(entity_id);
        self.report_grown(entity_id, Some(before), timer.as_ref(), placeables, grown);
    }

    fn timer_for(&self, entity_id: u64) -> Option<Row> {
        for ch in self.changes {
            if ch.table != "placeable_growth_timer" {
                continue;
            }
            if let Some(before) = ch.before.as_ref() {
                if row_u64(before, "entity_id") == Some(entity_id) {
                    return Some(before.clone());
                }
            }
        }
        self.st
            .iter_rows("placeable_growth_timer")
            .find(|row| row_u64(row, "entity_id") == Some(entity_id))
            .cloned()
    }

    fn placeable_timer(
        &mut self,
        ch: &Change,
        placeables: &mut HashMap<(u64, i64), i64>,
        grown: &mut HashSet<u64>,
    ) {
        if ch.after.is_some() || ch.before.is_none() {
            return;
        }
        let before = ch.before.as_ref().unwrap();
        let Some(entity_id) = row_u64(before, "entity_id") else {
            return;
        };
        let row = self
            .placeable_rows
            .get(&entity_id)
            .cloned()
            .or_else(|| self.st.row("placeable_state", entity_id).cloned());
        self.report_grown(entity_id, row.as_ref(), Some(before), placeables, grown);
    }

    fn report_grown(
        &mut self,
        entity_id: u64,
        row: Option<&Row>,
        timer: Option<&Row>,
        placeables: &mut HashMap<(u64, i64), i64>,
        grown: &mut HashSet<u64>,
    ) {
        if grown.contains(&entity_id) {
            return;
        }
        let (Some(row), Some(timer)) = (row, timer) else {
            return;
        };
        let Some(micros) = schedule_at_micros(timer.get("scheduled_at")) else {
            return;
        };
        if self.now < micros {
            return;
        }
        let owner = row_u64(row, "owner_entity_id").unwrap_or(0);
        if !self.tracked.contains(&owner) {
            return;
        }
        grown.insert(entity_id);
        let source_id = row_i64(row, "placeable_id").unwrap_or(0);
        let placeable_id = self.growth_outcome_id(owner, source_id);
        *placeables.entry((owner, placeable_id)).or_insert(0) += 1;
    }

    // growth_outcome_id finds the placeable spawned as this growth timer's
    // outcome in the same transaction. Expiry outcomes keep the old id.
    fn growth_outcome_id(&mut self, owner: u64, source_id: i64) -> i64 {
        let Some(targets) = self
            .static_data
            .and_then(|s| s.placeable_growth_transforms.get(&source_id))
        else {
            return source_id;
        };
        for inserted in self.inserted_placeables.iter_mut() {
            if !inserted.used && inserted.owner == owner && targets.contains(&inserted.placeable_id)
            {
                inserted.used = true;
                return inserted.placeable_id;
            }
        }
        source_id
    }

    fn progressive(&mut self, ch: &Change) {
        let row = ch.after.as_ref().or(ch.before.as_ref());
        let Some(row) = row else {
            return;
        };
        let owner = owner_of(ch);
        let recipe_id = row_i64(row, "recipe_id").unwrap_or(0);
        let count = row_i64(row, "craft_count").unwrap_or(0);
        let progress = row_i64(row, "progress").unwrap_or(0);
        let Some(recipe) = self.static_data.and_then(|s| s.recipe(recipe_id)) else {
            return;
        };
        if recipe.actions <= 0 || count <= 0 {
            return;
        }
        let total = recipe.actions * count;
        if progress < total {
            return;
        }
        if ch.after.is_none() && self.st.is_completed(ch.key, self.now) {
            return;
        }
        if let (Some(after), Some(before)) = (&ch.after, &ch.before) {
            let _ = after;
            if row_i64(before, "progress").unwrap_or(0) >= total {
                return;
            }
        }
        let building = row_u64(row, "building_entity_id").unwrap_or(0);
        let label = building_name_of_row(self.st, self.static_data, row);
        let building_desc = building_description_id(self.st, row);
        let mut accounts: HashSet<u64> = HashSet::new();
        if self.tracked.contains(&owner) {
            accounts.insert(owner);
        }
        for worker in project_workers(
            self.st,
            self.changes,
            ch.key,
            row,
            building,
            recipe_id,
            self.tracked,
            self.now,
        ) {
            accounts.insert(worker);
        }
        for account in accounts {
            self.events.push(Event {
                kind: EventKind::EventCraftDone,
                account_id: account,
                recipe_id,
                building,
                building_name: label.clone(),
                building_description_id: building_desc,
                ..Default::default()
            });
        }
        self.st.mark_completed(ch.key, self.now);
    }

    fn project_site(&mut self, ch: &Change) {
        let row = ch.after.as_ref().or(ch.before.as_ref());
        let Some(row) = row else {
            return;
        };
        let recipe_id = row_i64(row, "construction_recipe_id").unwrap_or(0);
        let Some(recipe) = self.static_data.and_then(|s| s.construction(recipe_id)) else {
            return;
        };
        if recipe.actions <= 0 {
            return;
        }
        let progress = row_i64(row, "progress").unwrap_or(0);
        if progress < recipe.actions {
            return;
        }
        if ch.after.is_none() && self.st.is_completed(ch.key, self.now) {
            return;
        }
        if let Some(before) = &ch.before {
            if row_i64(before, "progress").unwrap_or(0) >= recipe.actions {
                return;
            }
        }
        let name = self
            .static_data
            .map(|s| s.construction_name(recipe_id))
            .unwrap_or_default();
        let accounts =
            action_target_accounts(self.st, self.changes, ACTION_BUILD, ch.key, self.tracked);
        for account in accounts {
            self.events.push(Event {
                kind: EventKind::EventBuildDone,
                account_id: account,
                recipe_id,
                building: ch.key,
                building_name: name.clone(),
                ..Default::default()
            });
        }
        self.st.mark_completed(ch.key, self.now);
    }

    fn terraform(&mut self, ch: &Change) {
        let (Some(before), Some(after)) = (ch.before.as_ref(), ch.after.as_ref()) else {
            return;
        };
        let final_h = row_i64(after, "final_height_target").unwrap_or(0);
        let next = row_i64(after, "next_height_target").unwrap_or(0);
        let progress = row_i64(after, "progress").unwrap_or(0);
        let old_final = row_i64(before, "final_height_target").unwrap_or(0);
        let old_next = row_i64(before, "next_height_target").unwrap_or(0);
        let old_progress = row_i64(before, "progress").unwrap_or(0);
        if old_final == i16::MAX as i64 || old_progress < 0 {
            return;
        }
        if !(final_h == old_final && old_next == final_h && old_next != next && progress == 0) {
            return;
        }
        let accounts = action_target_accounts(
            self.st,
            self.changes,
            ACTION_TERRAFORM,
            ch.key,
            self.tracked,
        );
        for account in accounts {
            self.events.push(Event {
                kind: EventKind::EventTerraformDone,
                account_id: account,
                building: ch.key,
                ..Default::default()
            });
        }
    }

    fn resource_health(&mut self, ch: &Change) {
        let before = ch.before.as_ref().and_then(|r| row_f64(r, "health"));
        let after = ch.after.as_ref().and_then(|r| row_f64(r, "health"));
        let Some(before) = before else {
            return;
        };
        if before <= 0.0 || after.map(|v| v > 0.0).unwrap_or(false) {
            return;
        }
        let mut owner = extract_owner_from_changes(self.changes, ch.key, self.tracked);
        if owner == 0 {
            owner = extract_owner(self.st, ch.key, self.tracked);
        }
        if owner == 0 {
            return;
        }
        let mut name = resource_name_from_changes(self.changes, self.static_data, ch.key);
        if name.is_empty() {
            name = resource_name(self.st, self.static_data, ch.key);
        }
        let mut resource_id = resource_id_from_changes(self.changes, ch.key);
        if resource_id == 0 {
            resource_id = self
                .st
                .row("resource_state", ch.key)
                .and_then(|r| row_i64(r, "resource_id"))
                .unwrap_or(0);
        }
        self.events.push(Event {
            kind: EventKind::EventGatherDone,
            account_id: owner,
            building: ch.key,
            resource_id,
            target_name: name,
            ..Default::default()
        });
    }
}

fn placeable_rows_of(changes: &[Change]) -> HashMap<u64, Row> {
    let mut rows = HashMap::new();
    for ch in changes {
        if ch.table != "placeable_state" {
            continue;
        }
        if let Some(row) = ch.after.as_ref().or(ch.before.as_ref()) {
            rows.insert(ch.key, row.clone());
        }
    }
    rows
}

fn action_target_accounts(
    st: &Store,
    changes: &[Change],
    action_type_want: i64,
    target: u64,
    tracked: &HashSet<u64>,
) -> HashSet<u64> {
    let mut accounts = HashSet::new();
    let mut include = |row: Option<&Row>| {
        let Some(row) = row else {
            return;
        };
        if enum_tag(row.get("action_type")) != action_type_want {
            return;
        }
        let Some(t) = option_value(row.get("target")).and_then(|v| to_u64(Some(v))) else {
            return;
        };
        if t != target {
            return;
        }
        if let Some(owner) = row_u64(row, "entity_id") {
            if tracked.contains(&owner) {
                accounts.insert(owner);
            }
        }
    };
    for row in st.iter_rows("player_action_state") {
        include(Some(row));
    }
    for ch in changes {
        if ch.table == "player_action_state" {
            include(ch.before.as_ref());
            include(ch.after.as_ref());
        }
    }
    accounts
}

fn owner_of(ch: &Change) -> u64 {
    if let Some(id) = ch
        .after
        .as_ref()
        .and_then(|r| row_u64(r, "owner_entity_id"))
    {
        return id;
    }
    ch.before
        .as_ref()
        .and_then(|r| row_u64(r, "owner_entity_id"))
        .unwrap_or(0)
}

fn stat_max(st: &Store, account: u64, index: usize) -> f64 {
    let Some(row) = st.row("character_stats_state", account) else {
        return 0.0;
    };
    let Some(values) = row.get("values").and_then(|v| v.as_array()) else {
        return 0.0;
    };
    values
        .get(index)
        .and_then(|v| to_f64(Some(v)))
        .unwrap_or(0.0)
}

fn max_health(st: &Store, account: u64) -> f64 {
    stat_max(st, account, 0)
}

fn max_stamina(st: &Store, account: u64) -> f64 {
    stat_max(st, account, 1)
}

fn max_satiation(st: &Store, account: u64) -> f64 {
    stat_max(st, account, MAX_SATIATION_STAT)
}

fn extract_action_owner(row: Option<&Row>, target: u64, tracked: &HashSet<u64>) -> Option<u64> {
    let row = row?;
    let owner = row_u64(row, "entity_id")?;
    if !tracked.contains(&owner) {
        return None;
    }
    if enum_tag(row.get("action_type")) != ACTION_EXTRACT {
        return None;
    }
    let t = option_value(row.get("target")).and_then(|v| to_u64(Some(v)))?;
    if t == target {
        Some(owner)
    } else {
        None
    }
}

fn extract_owner(st: &Store, target: u64, tracked: &HashSet<u64>) -> u64 {
    for row in st.iter_rows("player_action_state") {
        if let Some(owner) = extract_action_owner(Some(row), target, tracked) {
            return owner;
        }
    }
    0
}

fn extract_owner_from_changes(changes: &[Change], target: u64, tracked: &HashSet<u64>) -> u64 {
    for ch in changes {
        if ch.table != "player_action_state" {
            continue;
        }
        for row in [ch.before.as_ref(), ch.after.as_ref()] {
            if let Some(owner) = extract_action_owner(row, target, tracked) {
                return owner;
            }
        }
    }
    0
}

fn building_description_id(st: &Store, row: &Row) -> i64 {
    let Some(building_id) = row_u64(row, "building_entity_id") else {
        return 0;
    };
    let Some(building) = st.row("building_state", building_id) else {
        return 0;
    };
    row_i64(building, "building_description_id").unwrap_or(0)
}

fn building_name_of_row(st: &Store, static_data: Option<&StaticData>, row: &Row) -> String {
    let Some(building_id) = row_u64(row, "building_entity_id") else {
        return String::new();
    };
    let Some(building) = st.row("building_state", building_id) else {
        return String::new();
    };
    let Some(desc_id) = row_i64(building, "building_description_id") else {
        return String::new();
    };
    static_data
        .map(|s| s.building_name(desc_id))
        .unwrap_or_default()
}

fn resource_name_of_row(row: Option<&Row>, static_data: Option<&StaticData>) -> Option<String> {
    let row = row?;
    let resource_id = row_i64(row, "resource_id")?;
    let res = static_data?.resource(resource_id)?;
    Some(res.name.clone())
}

fn resource_name(st: &Store, static_data: Option<&StaticData>, target: u64) -> String {
    let Some(state) = st.row("resource_state", target) else {
        return String::new();
    };
    resource_name_of_row(Some(state), static_data).unwrap_or_default()
}

fn resource_id_from_changes(changes: &[Change], target: u64) -> i64 {
    for ch in changes {
        if ch.table != "resource_state" {
            continue;
        }
        for row in [ch.before.as_ref(), ch.after.as_ref()]
            .into_iter()
            .flatten()
        {
            if let Some(id) = row_i64(row, "resource_id") {
                let _ = target;
                return id;
            }
        }
    }
    0
}

fn resource_name_from_changes(
    changes: &[Change],
    static_data: Option<&StaticData>,
    target: u64,
) -> String {
    for ch in changes {
        if ch.table != "resource_state" {
            continue;
        }
        for row in [ch.before.as_ref(), ch.after.as_ref()] {
            if let Some(name) = resource_name_of_row(row, static_data) {
                return name;
            }
        }
    }
    let _ = target;
    String::new()
}

fn craft_row_matches(row: Option<&Row>, building: u64, recipe: i64) -> bool {
    let Some((_, b, r)) = craft_row_target(row) else {
        return false;
    };
    b == building && r == recipe
}

fn project_workers(
    st: &Store,
    changes: &[Change],
    project: u64,
    project_row: &Row,
    building: u64,
    recipe: i64,
    tracked: &HashSet<u64>,
    now: i64,
) -> Vec<u64> {
    let mut candidates: HashSet<u64> = HashSet::new();
    let mut include = |row: Option<&Row>| {
        if !craft_row_matches(row, building, recipe) {
            return;
        }
        if let Some(owner) = row.and_then(|r| row_u64(r, "entity_id")) {
            if tracked.contains(&owner) {
                candidates.insert(owner);
            }
        }
    };
    for row in st.iter_rows("player_action_state") {
        include(Some(row));
    }
    for ch in changes {
        if ch.table == "player_action_state" {
            include(ch.before.as_ref());
            include(ch.after.as_ref());
        }
    }
    for id in tracked {
        if let Some(c) = st.last_craft(*id) {
            if c.building == building
                && c.recipe == recipe
                && now - c.at_micros < RECENT_CRAFT_MICROS
            {
                candidates.insert(*id);
            }
        }
    }
    let mut out = Vec::new();
    for id in candidates {
        if let Some((_, resolved_id)) =
            resolve_craft_project(st, id, building, recipe, project, Some(project_row))
        {
            if resolved_id == project {
                out.push(id);
            }
        }
    }
    out
}

fn has_open_passive(st: &Store, account: u64, recipe: i64) -> bool {
    for row in st.iter_rows_where("passive_craft_state", "owner_entity_id", account) {
        if row_i64(row, "recipe_id") != Some(recipe) {
            continue;
        }
        let status = enum_tag(row.get("status"));
        if status == PASSIVE_QUEUED || status == PASSIVE_PROCESSING {
            return true;
        }
    }
    false
}

fn completed_passives(st: &Store, account: u64, recipe: i64) -> i64 {
    let mut n = 0;
    for row in st.iter_rows_where("passive_craft_state", "owner_entity_id", account) {
        if row_i64(row, "recipe_id") != Some(recipe) {
            continue;
        }
        if enum_tag(row.get("status")) == PASSIVE_COMPLETE {
            n += 1;
        }
    }
    n.max(1)
}

// ---- spawn detection ----

pub fn detect_spawns(
    changes: &[Change],
    static_data: Option<&StaticData>,
    tracked: &HashSet<u64>,
) -> Vec<Event> {
    let mut events = Vec::new();
    let mut extractor = 0u64;
    for ch in changes {
        if ch.before.is_some() || ch.after.is_none() {
            continue;
        }
        let after = ch.after.as_ref().unwrap();
        match ch.table.as_str() {
            "placeable_state" => {
                let Some(placeable_id) = row_i64(after, "placeable_id") else {
                    continue;
                };
                let Some(owner) = row_u64(after, "owner_entity_id") else {
                    continue;
                };
                if !tracked.contains(&owner) {
                    continue;
                }
                let ref_ = if static_data.map(|s| s.spawn_data_ready()).unwrap_or(false) {
                    let Some((_, id, group)) =
                        static_data.unwrap().personal_spawn_ref(placeable_id)
                    else {
                        continue;
                    };
                    SpawnRef {
                        r#type: SpawnType::SpawnPlaceable,
                        id,
                        group,
                    }
                } else {
                    SpawnRef {
                        r#type: SpawnType::SpawnPlaceable,
                        id: placeable_id,
                        group: String::new(),
                    }
                };
                events.push(Event {
                    kind: EventKind::EventSpawn,
                    spawn: ref_,
                    entity_id: ch.key,
                    account_id: owner,
                    ..Default::default()
                });
            }
            "resource_state" => {
                let Some(resource_id) = row_i64(after, "resource_id") else {
                    continue;
                };
                let Some(&active) = gypsite_pits().get(&resource_id) else {
                    continue;
                };
                if extractor == 0 {
                    extractor = tracked_extract_actor(changes, tracked);
                }
                if extractor == 0 {
                    continue;
                }
                events.push(Event {
                    kind: EventKind::EventSpawn,
                    spawn: SpawnRef {
                        r#type: SpawnType::SpawnResource,
                        id: active,
                        group: SPAWN_GROUP_GYPSITE.to_string(),
                    },
                    entity_id: ch.key,
                    account_id: extractor,
                    ..Default::default()
                });
            }
            "building_state" => {
                let Some(desc_id) = row_i64(after, "building_description_id") else {
                    continue;
                };
                if !spawn_buildings().contains_key(&desc_id) {
                    continue;
                }
                if extractor == 0 {
                    extractor = tracked_extract_actor(changes, tracked);
                }
                if extractor == 0 {
                    continue;
                }
                events.push(Event {
                    kind: EventKind::EventSpawn,
                    spawn: SpawnRef {
                        r#type: SpawnType::SpawnBuilding,
                        id: desc_id,
                        group: SPAWN_GROUP_MUD_HOLE.to_string(),
                    },
                    entity_id: ch.key,
                    account_id: extractor,
                    ..Default::default()
                });
            }
            _ => {}
        }
    }
    let _ = static_data;
    events
}

fn tracked_extract_actor(changes: &[Change], tracked: &HashSet<u64>) -> u64 {
    for ch in changes {
        if ch.table != "player_action_state" {
            continue;
        }
        for row in [ch.after.as_ref(), ch.before.as_ref()] {
            let Some(row) = row else {
                continue;
            };
            if enum_tag(row.get("action_type")) != ACTION_EXTRACT {
                continue;
            }
            if let Some(owner) = row_u64(row, "entity_id") {
                if tracked.contains(&owner) {
                    return owner;
                }
            }
        }
    }
    0
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::store::{Batch, TableUpdate};
    use crate::value::Val;
    use std::collections::HashMap;

    fn obj(pairs: &[(&str, Val)]) -> Val {
        let mut m = HashMap::new();
        for (k, v) in pairs {
            m.insert(std::sync::Arc::from(*k), v.clone());
        }
        Val::Object(m)
    }
    fn u(n: u64) -> Val {
        Val::UInt(n)
    }
    fn i(n: i64) -> Val {
        Val::Int(n)
    }
    fn f(n: f64) -> Val {
        Val::Float(n)
    }
    fn some(v: Val) -> Val {
        Val::Array(vec![i(0), v])
    }
    fn enum_v(tag: i64) -> Val {
        Val::Array(vec![i(tag), obj(&[])])
    }

    fn row(pairs: &[(&str, Val)]) -> Row {
        Row::new(obj(pairs))
    }

    fn tracked(ids: &[u64]) -> HashSet<u64> {
        ids.iter().copied().collect()
    }

    fn stats_row(id: u64, max_health: f64, max_stamina: f64, max_sat: f64) -> Val {
        let mut vals = vec![f(0.0); 52];
        vals[0] = f(max_health);
        vals[1] = f(max_stamina);
        vals[51] = f(max_sat);
        obj(&[("entity_id", u(id)), ("values", Val::Array(vals))])
    }

    fn snapshot_batch(tables: Vec<(&str, Vec<Val>)>) -> Batch {
        Batch {
            tables: tables
                .into_iter()
                .map(|(t, rows)| TableUpdate {
                    table: t.into(),
                    inserts: rows.into_iter().map(std::sync::Arc::new).collect(),
                    deletes: Vec::new(),
                    events: Vec::new(),
                })
                .collect(),
            at_micros: 1_000_000,
        }
    }

    #[test]
    fn stamina_full_event_and_refill_cycle() {
        let mut st = Store::new();
        st.Replace(&snapshot_batch(vec![
            (
                "player_state",
                vec![obj(&[("entity_id", u(1)), ("signed_in", Val::Bool(true))])],
            ),
            (
                "character_stats_state",
                vec![stats_row(1, 100.0, 100.0, 100.0)],
            ),
            (
                "stamina_state",
                vec![obj(&[("entity_id", u(1)), ("stamina", f(50.0))])],
            ),
        ]));
        let b = Batch {
            tables: vec![TableUpdate {
                table: "stamina_state".into(),
                inserts: vec![row(&[("entity_id", u(1)), ("stamina", f(100.0))])],
                deletes: vec![row(&[("entity_id", u(1))])],
                events: vec![],
            }],
            at_micros: 2_000_000,
        };
        let changes = st.Apply(&b);
        let events = detect_events(&changes, &mut st, None, &tracked(&[1]), 2_000_000);
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].kind, EventKind::EventStaminaFull);
        assert_eq!(events[0].used, 50.0);
        assert_eq!(events[0].max, 100.0);
    }

    #[test]
    fn health_satiation_and_passive_events() {
        let mut static_data = StaticData::new();
        static_data.recipes.insert(
            10,
            Recipe {
                id: 10,
                name: "Make {0}".into(),
                time: 5.0,
                actions: 2,
                outputs: vec![Stack {
                    item_type: 0,
                    item_id: 5,
                    quantity: 1,
                }],
                inputs: vec![],
            },
        );
        static_data.items.insert(5, "Plank".into());
        static_data.buildings.insert(7, "Loom".into());
        let mut st = Store::new();
        st.Replace(&snapshot_batch(vec![
            (
                "player_state",
                vec![obj(&[("entity_id", u(1)), ("signed_in", Val::Bool(true))])],
            ),
            (
                "character_stats_state",
                vec![stats_row(1, 100.0, 100.0, 50.0)],
            ),
            (
                "health_state",
                vec![obj(&[("entity_id", u(1)), ("health", f(100.0))])],
            ),
            (
                "satiation_state",
                vec![obj(&[("entity_id", u(1)), ("satiation", f(40.0))])],
            ),
            (
                "passive_craft_state",
                vec![obj(&[
                    ("entity_id", u(99)),
                    ("owner_entity_id", u(1)),
                    ("building_entity_id", u(7)),
                    ("recipe_id", i(10)),
                    ("status", enum_v(1)),
                ])],
            ),
            (
                "building_state",
                vec![obj(&[
                    ("entity_id", u(7)),
                    ("building_description_id", i(7)),
                ])],
            ),
        ]));
        let b = Batch {
            tables: vec![
                TableUpdate {
                    table: "health_state".into(),
                    inserts: vec![row(&[("entity_id", u(1)), ("health", f(80.0))])],
                    deletes: vec![row(&[("entity_id", u(1))])],
                    events: vec![],
                },
                TableUpdate {
                    table: "satiation_state".into(),
                    inserts: vec![row(&[("entity_id", u(1)), ("satiation", f(25.0))])],
                    deletes: vec![row(&[("entity_id", u(1))])],
                    events: vec![],
                },
                TableUpdate {
                    table: "passive_craft_state".into(),
                    inserts: vec![row(&[
                        ("entity_id", u(99)),
                        ("owner_entity_id", u(1)),
                        ("building_entity_id", u(7)),
                        ("recipe_id", i(10)),
                        ("status", enum_v(2)),
                    ])],
                    deletes: vec![row(&[("entity_id", u(99))])],
                    events: vec![],
                },
            ],
            at_micros: 2_000_000,
        };
        let changes = st.Apply(&b);
        let events = detect_events(
            &changes,
            &mut st,
            Some(&static_data),
            &tracked(&[1]),
            2_000_000,
        );
        let kinds: Vec<EventKind> = events.iter().map(|e| e.kind).collect();
        assert!(kinds.contains(&EventKind::EventHealthChanged));
        assert!(kinds.contains(&EventKind::EventSatiationChanged));
        let passive = events
            .iter()
            .find(|e| e.kind == EventKind::EventPassiveDone)
            .expect("passive event");
        assert_eq!(passive.recipe_id, 10);
        assert_eq!(passive.building_name, "Loom");
        assert_eq!(passive.count, 1);
    }

    #[test]
    fn passive_crafts_split_by_city_and_merge_within_city_and_status() {
        let mut static_data = StaticData::new();
        static_data.recipes.insert(
            10,
            Recipe {
                id: 10,
                name: "Cloth".into(),
                time: 1.0,
                actions: 1,
                outputs: vec![],
                inputs: vec![],
            },
        );
        static_data.buildings.insert(7, "Loom".into());
        let craft = |id: u64, building: u64, status: i64| {
            obj(&[
                ("entity_id", u(id)),
                ("owner_entity_id", u(1)),
                ("building_entity_id", u(building)),
                ("recipe_id", i(10)),
                ("status", enum_v(status)),
            ])
        };
        let building = |id: u64, claim: u64| {
            obj(&[
                ("entity_id", u(id)),
                ("building_description_id", i(7)),
                ("claim_entity_id", u(claim)),
            ])
        };
        let mut st = Store::new();
        st.Replace(&snapshot_batch(vec![
            (
                "passive_craft_state",
                vec![
                    craft(91, 71, 0),
                    craft(92, 72, 0),
                    craft(93, 73, 0),
                    craft(94, 74, 0),
                    craft(95, 75, 0),
                    craft(96, 71, 1),
                ],
            ),
            (
                "building_state",
                vec![
                    building(71, 100),
                    building(72, 100),
                    building(73, 200),
                    building(74, 0),
                    building(75, 300),
                ],
            ),
            (
                "claim_state",
                vec![
                    obj(&[("entity_id", u(100)), ("name", Val::Str("Beta".into()))]),
                    obj(&[("entity_id", u(200)), ("name", Val::Str("Alpha".into()))]),
                ],
            ),
        ]));
        let acc = crate::mygo::Account {
            entity_id: 1,
            region: 12,
            ..Default::default()
        };
        let view = build_account_view(&acc, Some(&st), Some(&static_data), "Dalen", 10, &[]);
        let got: Vec<(u64, &str, i64, i64)> = view
            .passive
            .iter()
            .map(|c| (c.city_id, c.city.as_str(), c.status, c.count))
            .collect();
        assert_eq!(
            got,
            vec![
                (200, "Alpha", 0, 1),
                (100, "Beta", 0, 2),
                (100, "Beta", 1, 1),
                (300, "", 0, 1),
                (0, "", 0, 1),
            ]
        );
        assert!(view
            .passive
            .iter()
            .all(|c| c.building == "Loom" && c.name == "Cloth" && c.region == 12));

        let mut extra = Store::new();
        extra.Replace(&snapshot_batch(vec![
            (
                "passive_craft_state",
                vec![obj(&[
                    ("entity_id", u(96)),
                    ("owner_entity_id", u(1)),
                    ("building_entity_id", u(76)),
                    ("recipe_id", i(10)),
                    ("status", enum_v(0)),
                ])],
            ),
            (
                "building_state",
                vec![obj(&[
                    ("entity_id", u(76)),
                    ("building_description_id", i(7)),
                    ("claim_entity_id", u(400)),
                ])],
            ),
            (
                "claim_state",
                vec![obj(&[
                    ("entity_id", u(400)),
                    ("name", Val::Str("Gamma".into())),
                ])],
            ),
        ]));
        let extras = vec![(18, &extra)];
        let extra_view = build_account_view(
            &acc,
            Some(&st),
            Some(&static_data),
            "Old World",
            10,
            &extras,
        );
        let gamma = extra_view
            .passive
            .iter()
            .find(|c| c.city_id == 400)
            .expect("asset-store craft");
        assert_eq!(gamma.city, "Gamma");
        assert_eq!(gamma.region, 18);
    }

    #[test]
    fn active_buffs_read_named_product_fields() {
        let mut static_data = StaticData::new();
        static_data.stat_names.insert(15, "Movement Speed".into());
        static_data.buffs.insert(
            42,
            BuffInfo {
                name: "Tea".into(),
                raw_name: "Tea".into(),
                buff_type: "Teas".into(),
                category: "food".into(),
                beneficial: true,
                icon: 0x16,
                stats: vec![BuffStat {
                    r#type: 15,
                    value: 0.1,
                    percent: true,
                }],
            },
        );
        let now = 200_000_000i64;
        let mut st = Store::new();
        st.Replace(&snapshot_batch(vec![(
            "active_buff_state",
            vec![obj(&[
                ("entity_id", u(1)),
                (
                    "active_buffs",
                    Val::Array(vec![obj(&[
                        ("buff_id", i(42)),
                        ("buff_start_timestamp", obj(&[("value", i(100))])),
                        ("buff_duration", i(3600)),
                        ("values", Val::Array(vec![f(0.25)])),
                    ])]),
                ),
            ])],
        )]));
        let buffs = active_buffs(&st, Some(&static_data), 1, now);
        assert_eq!(buffs.len(), 1);
        assert_eq!(buffs[0].id, 42);
        assert_eq!(buffs[0].stats.len(), 1);
        assert_eq!(buffs[0].stats[0].value, 0.25);
        assert!(buffs[0].remaining_ms > 0);
        assert_eq!(buffs[0].category, "food");
        assert!(buffs[0].family.starts_with("buff:food:"));
    }

    #[test]
    fn sticky_work_survives_cancel_but_clears_on_move() {
        let mut st = Store::new();
        let action = obj(&[
            ("auto_id", u(1)),
            ("entity_id", u(5)),
            ("action_type", enum_v(ACTION_CRAFT)),
            ("layer", enum_v(0)),
            ("target", some(u(77))),
            ("recipe_id", some(i(12))),
            ("client_cancel", Val::Bool(false)),
            ("last_action_result", enum_v(0)),
        ]);
        st.Replace(&snapshot_batch(vec![
            ("player_action_state", vec![action.clone()]),
            (
                "mobile_entity_state",
                vec![obj(&[
                    ("entity_id", u(5)),
                    ("location_x", f(100.0)),
                    ("location_z", f(100.0)),
                    ("dimension", i(0)),
                ])],
            ),
        ]));
        assert!(st.sticky_work_for(5).is_some());
        let mut paused = action.clone();
        if let Val::Object(m) = &mut paused {
            m.insert("client_cancel".into(), Val::Bool(true));
            m.insert("last_action_result".into(), enum_v(3));
        }
        st.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "player_action_state".into(),
                inserts: vec![Row::new(paused)],
                deletes: vec![],
                events: vec![],
            }],
            at_micros: 2_000_000,
        });
        assert!(st.sticky_work_for(5).is_some());
        st.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "mobile_entity_state".into(),
                inserts: vec![row(&[
                    ("entity_id", u(5)),
                    ("location_x", f(900.0)),
                    ("location_z", f(100.0)),
                    ("dimension", i(0)),
                ])],
                deletes: vec![row(&[("entity_id", u(5))])],
                events: vec![],
            }],
            at_micros: 3_000_000,
        });
        assert!(st.sticky_work_for(5).is_none());
    }

    #[test]
    fn finished_sticky_is_cleared_while_incomplete_work_stays() {
        let mut static_data = StaticData::new();
        static_data.constructions.insert(
            9,
            Construction {
                name: "Wall".into(),
                actions: 2,
                building_id: 0,
            },
        );
        let build = |paused: bool| {
            obj(&[
                ("auto_id", u(1)),
                ("entity_id", u(5)),
                ("action_type", enum_v(ACTION_BUILD)),
                ("layer", enum_v(0)),
                ("target", some(u(50))),
                ("client_cancel", Val::Bool(paused)),
                ("last_action_result", enum_v(if paused { 3 } else { 0 })),
            ])
        };
        let site = |progress: i64| {
            obj(&[
                ("entity_id", u(50)),
                ("construction_recipe_id", i(9)),
                ("progress", i(progress)),
            ])
        };
        let mut st = Store::new();
        st.Replace(&snapshot_batch(vec![
            ("player_action_state", vec![build(false)]),
            ("project_site_state", vec![site(1)]),
        ]));
        assert!(st.sticky_work_for(5).is_some());
        st.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "player_action_state".into(),
                inserts: vec![Row::new(build(true))],
                deletes: vec![Row::new(build(false))],
                events: vec![],
            }],
            at_micros: 2_000_000,
        });
        assert!(st.sticky_work_for(5).is_some(), "paused work stays");
        clear_finished_sticky(&mut st, Some(&static_data), 5);
        assert!(st.sticky_work_for(5).is_some(), "incomplete work stays");

        st.Replace(&snapshot_batch(vec![("project_site_state", vec![site(2)])]));
        clear_finished_sticky(&mut st, Some(&static_data), 5);
        assert!(
            st.sticky_work_for(5).is_none(),
            "finished sticky is dropped"
        );
    }

    #[test]
    fn mobile_position_uses_small_hex_tile_units() {
        let r = row(&[
            ("location_x", f(123_500.0)),
            ("location_z", f(456_000.0)),
            ("dimension", i(2)),
        ]);
        assert_eq!(
            mobile_position(Some(&r)),
            Some(Position {
                x: 123.5,
                z: 456.0,
                dimension: 2
            })
        );
        assert_eq!(mobile_position(None), None);
        assert_eq!(mobile_position(Some(&row(&[("location_x", f(1.0))]))), None);
    }

    fn travel_mobile(location: (i64, i64), destination: (i64, i64), is_walking: bool) -> Val {
        obj(&[
            ("entity_id", u(1)),
            ("location_x", i(location.0)),
            ("location_z", i(location.1)),
            ("destination_x", i(destination.0)),
            ("destination_z", i(destination.1)),
            ("dimension", i(0)),
            ("is_walking", Val::Bool(is_walking)),
        ])
    }

    fn travel_mobile_update(
        at: i64,
        location: (i64, i64),
        destination: (i64, i64),
        is_walking: bool,
    ) -> Batch {
        Batch {
            tables: vec![TableUpdate {
                table: "mobile_entity_state".into(),
                inserts: vec![std::sync::Arc::new(travel_mobile(
                    location,
                    destination,
                    is_walking,
                ))],
                deletes: vec![],
                events: vec![],
            }],
            at_micros: at,
        }
    }

    fn travel_action(
        auto_id: u64,
        action: i64,
        layer: i64,
        start_ms: i64,
        duration_ms: i64,
    ) -> Val {
        obj(&[
            ("auto_id", u(auto_id)),
            ("entity_id", u(1)),
            ("action_type", enum_v(action)),
            ("layer", enum_v(layer)),
            ("start_time", u(start_ms as u64)),
            ("duration", u(duration_ms as u64)),
        ])
    }

    fn travel_batch(mobile: Option<Val>, actions: Vec<Val>) -> Batch {
        let mut tables = Vec::new();
        if let Some(mobile) = mobile {
            tables.push(("mobile_entity_state", vec![mobile]));
        }
        if !actions.is_empty() {
            tables.push(("player_action_state", actions));
        }
        snapshot_batch(tables)
    }

    #[test]
    fn travel_uses_move_rows_and_motion_history() {
        let stationary = || travel_mobile((100, 200), (100, 200), false);
        let mut st = Store::new();

        // RP walking is a character mode, not movement.
        st.Replace(&travel_batch(
            Some(travel_mobile((100, 200), (100, 200), true)),
            vec![],
        ));
        assert!(travel_state(&st, 1, 10_000_000).is_none());

        // Timed move legs keep their own end time and 3-second grace.
        let end_micros = 4_000_000i64;
        let in_grace = end_micros + TRAVEL_GRACE_MS * 1000;
        st.Replace(&travel_batch(
            Some(stationary()),
            vec![travel_action(1, ACTION_PLAYER_MOVE, 0, 1_000, 3_000)],
        ));
        let travel = travel_state(&st, 1, in_grace).expect("move leg grace");
        assert_eq!(travel.ends_at_micros, end_micros);

        // Deployable movement covers every passenger, without a driver slot.
        st.Replace(&travel_batch(
            Some(stationary()),
            vec![travel_action(1, ACTION_DEPLOYABLE_MOVE, 0, 1_000, 3_000)],
        ));
        let travel = travel_state(&st, 1, in_grace).expect("deployable move leg");
        assert_eq!(travel.ends_at_micros, end_micros);

        // A stale base-layer row does not hide a valid upper-layer row.
        st.Replace(&travel_batch(
            Some(stationary()),
            vec![
                travel_action(1, ACTION_PLAYER_MOVE, 0, 1_000, 1_000),
                travel_action(2, ACTION_DEPLOYABLE_MOVE, 1, 1_000, 3_000),
            ],
        ));
        let travel = travel_state(&st, 1, in_grace).expect("valid upper move row");
        assert_eq!(travel.ends_at_micros, end_micros);

        // Expired rows and RP walking alone do not report walking.
        st.Replace(&travel_batch(
            Some(travel_mobile((100, 200), (100, 200), true)),
            vec![travel_action(1, ACTION_PLAYER_MOVE, 0, 1_000, 3_000)],
        ));
        assert!(travel_state(&st, 1, in_grace + 1).is_none());

        // A single location jump (mount or teleport) is not continuous movement.
        let now = 10_000_000i64;
        st.Replace(&travel_batch(Some(stationary()), vec![]));
        st.Apply(&travel_mobile_update(now, (150, 200), (180, 200), false));
        assert!(travel_state(&st, 1, now).is_none());

        // Chained location changes within 500 ms report walking until grace ends.
        let t2 = now + 100_000;
        st.Apply(&travel_mobile_update(t2, (180, 200), (200, 200), false));
        let travel = travel_state(&st, 1, t2).expect("continuous movement");
        assert!(travel.walking);
        assert_eq!(travel.ends_at_micros, t2);
        assert!(travel_state(&st, 1, t2 + MOBILE_MOTION_GRACE_MS * 1000).is_some());
        assert!(travel_state(&st, 1, t2 + MOBILE_MOTION_GRACE_MS * 1000 + 1).is_none());

        // Mounted movement is tracked from location changes without a move row.
        st.Replace(&travel_batch(Some(stationary()), vec![]));
        st.Apply(&travel_mobile_update(now, (120, 200), (140, 200), false));
        st.Apply(&travel_mobile_update(t2, (140, 200), (160, 200), false));
        assert!(travel_state(&st, 1, t2).is_some());

        // A mounting transition clears motion history from location updates.
        st.Apply(&Batch {
            tables: vec![TableUpdate {
                table: "mounting_state".into(),
                inserts: vec![std::sync::Arc::new(obj(&[
                    ("entity_id", u(1)),
                    ("deployable_entity_id", u(9)),
                    ("deployable_slot", i(1)),
                ]))],
                deletes: vec![],
                events: vec![],
            }],
            at_micros: t2 + 10_000,
        });
        assert!(travel_state(&st, 1, t2 + 10_000).is_none());

        // Mounted movement still chains after the mount transition.
        let m1 = t2 + 100_000;
        let m2 = m1 + 100_000;
        st.Apply(&travel_mobile_update(m1, (160, 200), (180, 200), false));
        st.Apply(&travel_mobile_update(m2, (180, 200), (200, 200), false));
        let travel = travel_state(&st, 1, m2).expect("mounted motion");
        assert_eq!(travel.ends_at_micros, m2);

        // A clock rebase discards motion history instead of making it current.
        st.rebase_idle(m2 + 100_000);
        assert!(travel_state(&st, 1, m2 + 100_000).is_none());
    }
}

#[cfg(test)]
mod event_tests {
    use super::*;
    use crate::store::{Batch, TableUpdate};
    use crate::value::Val;
    use std::collections::HashMap;

    fn obj(pairs: &[(&str, Val)]) -> Val {
        let mut m = HashMap::new();
        for (k, v) in pairs {
            m.insert(std::sync::Arc::from(*k), v.clone());
        }
        Val::Object(m)
    }
    fn u(n: u64) -> Val {
        Val::UInt(n)
    }
    fn i(n: i64) -> Val {
        Val::Int(n)
    }
    fn b(v: bool) -> Val {
        Val::Bool(v)
    }
    fn some(v: Val) -> Val {
        Val::Array(vec![i(0), v])
    }
    fn row(pairs: &[(&str, Val)]) -> Row {
        Row::new(obj(pairs))
    }
    fn enum_v(tag: i64) -> Val {
        Val::Array(vec![i(tag), obj(&[])])
    }
    fn ts(micros: i64) -> Val {
        obj(&[("__timestamp_micros_since_unix_epoch__", i(micros))])
    }
    fn tracked(ids: &[u64]) -> HashSet<u64> {
        ids.iter().copied().collect()
    }
    fn snapshot(tables: Vec<(&str, Vec<Val>)>, at: i64) -> Batch {
        Batch {
            tables: tables
                .into_iter()
                .map(|(t, rows)| TableUpdate {
                    table: t.into(),
                    inserts: rows.into_iter().map(std::sync::Arc::new).collect(),
                    deletes: vec![],
                    events: vec![],
                })
                .collect(),
            at_micros: at,
        }
    }
    fn update(table: &str, inserts: Vec<Val>, deletes: Vec<Val>, at: i64) -> Batch {
        Batch {
            tables: vec![TableUpdate {
                table: table.into(),
                inserts: inserts.into_iter().map(std::sync::Arc::new).collect(),
                deletes: deletes.into_iter().map(std::sync::Arc::new).collect(),
                events: vec![],
            }],
            at_micros: at,
        }
    }

    fn action_row(id: u64, action: i64, target: u64) -> Val {
        obj(&[
            ("auto_id", u(id)),
            ("entity_id", u(1)),
            ("action_type", enum_v(action)),
            ("layer", enum_v(0)),
            ("target", some(u(target))),
            ("client_cancel", b(false)),
            ("last_action_result", enum_v(0)),
        ])
    }

    #[test]
    fn build_done_once_and_terraform_done() {
        let mut static_data = StaticData::new();
        static_data.constructions.insert(
            9,
            Construction {
                name: "Wall".into(),
                actions: 2,
                building_id: 0,
            },
        );
        let mut st = Store::new();
        st.Replace(&snapshot(
            vec![
                (
                    "player_action_state",
                    vec![
                        action_row(1, ACTION_BUILD, 50),
                        action_row(2, ACTION_TERRAFORM, 60),
                    ],
                ),
                (
                    "project_site_state",
                    vec![obj(&[
                        ("entity_id", u(50)),
                        ("construction_recipe_id", i(9)),
                        ("progress", i(1)),
                    ])],
                ),
                (
                    "terraform_progress_state",
                    vec![obj(&[
                        ("entity_id", u(60)),
                        ("final_height_target", i(5)),
                        ("next_height_target", i(5)),
                        ("progress", i(1)),
                    ])],
                ),
            ],
            1_000_000,
        ));
        let mut batch = update(
            "project_site_state",
            vec![obj(&[
                ("entity_id", u(50)),
                ("construction_recipe_id", i(9)),
                ("progress", i(2)),
            ])],
            vec![obj(&[("entity_id", u(50))])],
            2_000_000,
        );
        batch.tables.push(TableUpdate {
            table: "terraform_progress_state".into(),
            inserts: vec![row(&[
                ("entity_id", u(60)),
                ("final_height_target", i(5)),
                ("next_height_target", i(0)),
                ("progress", i(0)),
            ])],
            deletes: vec![row(&[("entity_id", u(60))])],
            events: vec![],
        });
        let changes = st.Apply(&batch);
        let events = detect_events(
            &changes,
            &mut st,
            Some(&static_data),
            &tracked(&[1]),
            2_000_000,
        );
        let build: Vec<&Event> = events
            .iter()
            .filter(|e| e.kind == EventKind::EventBuildDone)
            .collect();
        assert_eq!(build.len(), 1);
        assert_eq!(build[0].building_name, "Wall");
        assert_eq!(build[0].recipe_id, 9);
        let terra: Vec<&Event> = events
            .iter()
            .filter(|e| e.kind == EventKind::EventTerraformDone)
            .collect();
        assert_eq!(terra.len(), 1);
        assert_eq!(terra[0].building, 60);
        // Removing the completed site afterwards must not notify again.
        let del = update(
            "project_site_state",
            vec![],
            vec![obj(&[("entity_id", u(50))])],
            3_000_000,
        );
        let changes = st.Apply(&del);
        let events = detect_events(
            &changes,
            &mut st,
            Some(&static_data),
            &tracked(&[1]),
            3_000_000,
        );
        assert!(!events.iter().any(|e| e.kind == EventKind::EventBuildDone));
    }

    #[test]
    fn placeable_grown_and_spawn_events() {
        let mut static_data = StaticData::new();
        static_data.spawn_placeables.insert(600);
        static_data.placeable_tags.insert(600, "Geode".into());
        let mut st = Store::new();
        st.Replace(&snapshot(
            vec![
                (
                    "placeable_state",
                    vec![obj(&[
                        ("entity_id", u(80)),
                        ("owner_entity_id", u(1)),
                        ("placeable_id", i(600)),
                    ])],
                ),
                (
                    "placeable_growth_timer",
                    vec![obj(&[
                        ("scheduled_id", u(81)),
                        ("entity_id", u(80)),
                        ("scheduled_at", Val::Array(vec![i(1), ts(1_000_000)])),
                    ])],
                ),
            ],
            500_000,
        ));
        let del = update(
            "placeable_state",
            vec![],
            vec![obj(&[
                ("entity_id", u(80)),
                ("owner_entity_id", u(1)),
                ("placeable_id", i(600)),
            ])],
            2_000_000,
        );
        let changes = st.Apply(&del);
        let events = detect_events(
            &changes,
            &mut st,
            Some(&static_data),
            &tracked(&[1]),
            2_000_000,
        );
        let grown = events
            .iter()
            .find(|e| e.kind == EventKind::EventPlaceableGrown)
            .expect("grown");
        assert_eq!(grown.account_id, 1);
        assert_eq!(grown.placeable_id, 600);
        assert_eq!(grown.count, 1);

        let changes = vec![
            Change {
                table: "player_action_state".into(),
                key: 1,
                before: None,
                after: Some(Row::new(action_row(1, ACTION_EXTRACT, 999))),
            },
            Change {
                table: "resource_state".into(),
                key: 777,
                before: None,
                after: Some(Row::new(obj(&[
                    ("entity_id", u(777)),
                    ("resource_id", i(938536485)),
                ]))),
            },
            Change {
                table: "placeable_state".into(),
                key: 888,
                before: None,
                after: Some(Row::new(obj(&[
                    ("entity_id", u(888)),
                    ("owner_entity_id", u(1)),
                    ("placeable_id", i(600)),
                ]))),
            },
            Change {
                table: "building_state".into(),
                key: 889,
                before: None,
                after: Some(Row::new(obj(&[
                    ("entity_id", u(889)),
                    ("building_description_id", i(1829010548)),
                ]))),
            },
        ];
        let spawns = detect_spawns(&changes, Some(&static_data), &tracked(&[1]));
        assert_eq!(spawns.len(), 3);
        let gypsite = spawns
            .iter()
            .find(|e| e.spawn.id == 974225980)
            .expect("gypsite");
        assert_eq!(gypsite.spawn.group, "gypsite_pit");
        assert_eq!(gypsite.account_id, 1);
        let geode = spawns.iter().find(|e| e.spawn.id == 600).expect("geode");
        assert_eq!(geode.spawn.group, "Geode");
        let mud = spawns
            .iter()
            .find(|e| e.spawn.id == 1829010548)
            .expect("mud hole");
        assert_eq!(mud.spawn.group, "mud_hole");
    }

    #[test]
    fn placeable_growth_reports_spawned_outcome() {
        let mut static_data = StaticData::new();
        static_data
            .placeable_growth_transforms
            .insert(700, vec![701]);
        let mut st = Store::new();
        st.Replace(&snapshot(
            vec![
                (
                    "placeable_state",
                    vec![obj(&[
                        ("entity_id", u(80)),
                        ("owner_entity_id", u(1)),
                        ("placeable_id", i(700)),
                    ])],
                ),
                (
                    "placeable_growth_timer",
                    vec![obj(&[
                        ("scheduled_id", u(81)),
                        ("entity_id", u(80)),
                        ("scheduled_at", Val::Array(vec![i(1), ts(1_000_000)])),
                    ])],
                ),
            ],
            500_000,
        ));
        let batch = Batch {
            tables: vec![
                TableUpdate {
                    table: "placeable_state".into(),
                    inserts: vec![std::sync::Arc::new(obj(&[
                        ("entity_id", u(90)),
                        ("owner_entity_id", u(1)),
                        ("placeable_id", i(701)),
                    ]))],
                    deletes: vec![std::sync::Arc::new(obj(&[
                        ("entity_id", u(80)),
                        ("owner_entity_id", u(1)),
                        ("placeable_id", i(700)),
                    ]))],
                    events: vec![],
                },
                TableUpdate {
                    table: "placeable_growth_timer".into(),
                    inserts: vec![],
                    deletes: vec![std::sync::Arc::new(obj(&[
                        ("scheduled_id", u(81)),
                        ("entity_id", u(80)),
                        ("scheduled_at", Val::Array(vec![i(1), ts(1_000_000)])),
                    ]))],
                    events: vec![],
                },
            ],
            at_micros: 2_000_000,
        };
        let changes = st.Apply(&batch);
        let events = detect_events(
            &changes,
            &mut st,
            Some(&static_data),
            &tracked(&[1]),
            2_000_000,
        );
        let grown = events
            .iter()
            .find(|e| e.kind == EventKind::EventPlaceableGrown)
            .expect("grown");
        assert_eq!(grown.account_id, 1);
        assert_eq!(grown.placeable_id, 701);
        assert_eq!(grown.count, 1);
    }

    fn idle_f(n: f64) -> Val {
        Val::Float(n)
    }

    fn idle_account() -> crate::mygo::Account {
        crate::mygo::Account {
            entity_id: 1,
            username: "X".into(),
            region: 12,
            asset_regions: Vec::new(),
            window_key: String::new(),
        }
    }

    fn idle_view(st: &Store, static_data: &StaticData, now: i64) -> AccountView {
        build_account_view(&idle_account(), Some(st), Some(static_data), "", now, &[])
    }

    fn idle_snapshot(at: i64) -> Batch {
        snapshot(
            vec![
                (
                    "player_state",
                    vec![obj(&[("entity_id", u(1)), ("signed_in", Val::Bool(true))])],
                ),
                (
                    "mobile_entity_state",
                    vec![obj(&[
                        ("entity_id", u(1)),
                        ("location_x", idle_f(100.0)),
                        ("location_z", idle_f(200.0)),
                        ("dimension", i(0)),
                    ])],
                ),
                (
                    "stamina_state",
                    vec![obj(&[("entity_id", u(1)), ("stamina", idle_f(50.0))])],
                ),
                (
                    "health_state",
                    vec![obj(&[("entity_id", u(1)), ("health", idle_f(50.0))])],
                ),
            ],
            at,
        )
    }

    fn buff_stat(buff_type: i64) -> BuffStat {
        BuffStat {
            r#type: buff_type,
            ..Default::default()
        }
    }

    fn active_buff_row(entries: &[(i64, i64, i64)]) -> Val {
        let list = entries
            .iter()
            .map(|(id, start_sec, dur_sec)| {
                Val::Array(vec![
                    i(*id),
                    Val::Array(vec![u(*start_sec as u64)]),
                    i(*dur_sec),
                    Val::Array(vec![]),
                ])
            })
            .collect();
        obj(&[("entity_id", u(1)), ("active_buffs", Val::Array(list))])
    }

    #[test]
    fn idle_ignores_recovery_without_buffs() {
        let mut static_data = StaticData::new();
        static_data.buffs.insert(
            100,
            BuffInfo {
                name: "Stamina".into(),
                stats: vec![buff_stat(48)],
                ..Default::default()
            },
        );
        static_data.buffs.insert(
            200,
            BuffInfo {
                name: "Health".into(),
                stats: vec![buff_stat(2)],
                ..Default::default()
            },
        );
        let t0 = 1_700_000_000_000_000i64;
        let mut st = Store::new();
        st.replace_with(&idle_snapshot(t0), Some(&static_data));
        let t1 = t0 + 10_000_000;
        let b = update(
            "stamina_state",
            vec![obj(&[("entity_id", u(1)), ("stamina", idle_f(60.0))])],
            vec![obj(&[("entity_id", u(1))])],
            t1,
        );
        st.apply_with(&b, Some(&static_data));
        let v = idle_view(&st, &static_data, t1 + 5_000_000);
        if v.idle_since_micros != t0 {
            panic!("stamina without buff moved idle: {}", v.idle_since_micros);
        }
        let t2 = t0 + 20_000_000;
        let b = update(
            "health_state",
            vec![obj(&[("entity_id", u(1)), ("health", idle_f(60.0))])],
            vec![obj(&[("entity_id", u(1))])],
            t2,
        );
        st.apply_with(&b, Some(&static_data));
        let v = idle_view(&st, &static_data, t2 + 5_000_000);
        if v.idle_since_micros != t0 {
            panic!("health without buff moved idle: {}", v.idle_since_micros);
        }
        let t3 = t0 + 30_000_000;
        let b = update(
            "mobile_entity_state",
            vec![obj(&[
                ("entity_id", u(1)),
                ("location_x", idle_f(301.0)),
                ("location_z", idle_f(200.0)),
                ("dimension", i(0)),
            ])],
            vec![obj(&[("entity_id", u(1))])],
            t3,
        );
        st.apply_with(&b, Some(&static_data));
        let v = idle_view(&st, &static_data, t3 + 5_000_000);
        if v.idle_since_micros != t3 {
            panic!("movement did not move idle: {}", v.idle_since_micros);
        }
    }

    #[test]
    fn idle_counts_recovery_while_buffs_active() {
        let mut static_data = StaticData::new();
        static_data.buffs.insert(
            100,
            BuffInfo {
                name: "Stamina".into(),
                stats: vec![buff_stat(48)],
                ..Default::default()
            },
        );
        static_data.buffs.insert(
            200,
            BuffInfo {
                name: "Health".into(),
                stats: vec![buff_stat(2)],
                ..Default::default()
            },
        );
        let t0 = 1_700_000_000_000_000i64;
        let start_sec = t0 / 1_000_000;
        let mut snap = idle_snapshot(t0);
        snap.tables.push(TableUpdate {
            table: "active_buff_state".into(),
            inserts: vec![std::sync::Arc::new(active_buff_row(&[
                (100, start_sec, 60),
                (200, start_sec, 60),
            ]))],
            deletes: vec![],
            events: vec![],
        });
        let mut st = Store::new();
        st.replace_with(&snap, Some(&static_data));
        let t1 = t0 + 10_000_000;
        let b = update(
            "stamina_state",
            vec![obj(&[("entity_id", u(1)), ("stamina", idle_f(60.0))])],
            vec![obj(&[("entity_id", u(1))])],
            t1,
        );
        st.apply_with(&b, Some(&static_data));
        let v = idle_view(&st, &static_data, t1 + 5_000_000);
        if v.idle_since_micros != t1 {
            panic!("stamina buff did not move idle: {}", v.idle_since_micros);
        }
        let t2 = t0 + 20_000_000;
        let b = update(
            "health_state",
            vec![obj(&[("entity_id", u(1)), ("health", idle_f(60.0))])],
            vec![obj(&[("entity_id", u(1))])],
            t2,
        );
        st.apply_with(&b, Some(&static_data));
        let v = idle_view(&st, &static_data, t2 + 5_000_000);
        if v.idle_since_micros != t2 {
            panic!("health buff did not move idle: {}", v.idle_since_micros);
        }
        // After both buffs expire, further recovery ticks must not move idle.
        let t3 = t0 + 70_000_000;
        let b = update(
            "stamina_state",
            vec![obj(&[("entity_id", u(1)), ("stamina", idle_f(70.0))])],
            vec![obj(&[("entity_id", u(1))])],
            t3,
        );
        st.apply_with(&b, Some(&static_data));
        let v = idle_view(&st, &static_data, t3 + 5_000_000);
        if v.idle_since_micros != t2 {
            panic!("expired buff still moved idle: {}", v.idle_since_micros);
        }
    }

    #[test]
    fn idle_snapshot_counts_buffed_recovery_and_rebases_clocks() {
        let mut static_data = StaticData::new();
        static_data.buffs.insert(
            100,
            BuffInfo {
                name: "Stamina".into(),
                stats: vec![buff_stat(48)],
                ..Default::default()
            },
        );
        static_data.buffs.insert(
            200,
            BuffInfo {
                name: "Health".into(),
                stats: vec![buff_stat(2)],
                ..Default::default()
            },
        );
        let t0 = 1_700_000_000_000_000i64;
        let start_sec = t0 / 1_000_000;
        let mut snap0 = idle_snapshot(t0);
        snap0.tables.push(TableUpdate {
            table: "active_buff_state".into(),
            inserts: vec![std::sync::Arc::new(active_buff_row(&[
                (100, start_sec, 60),
                (200, start_sec, 60),
            ]))],
            deletes: vec![],
            events: vec![],
        });
        let mut st = Store::new();
        st.replace_with(&snap0, Some(&static_data));

        let t1 = t0 + 10_000_000;
        let mut snap1 = idle_snapshot(t1);
        for t in &mut snap1.tables {
            match t.table.as_str() {
                "stamina_state" => {
                    t.inserts = vec![std::sync::Arc::new(obj(&[
                        ("entity_id", u(1)),
                        ("stamina", idle_f(60.0)),
                    ]))];
                }
                "health_state" => {
                    t.inserts = vec![std::sync::Arc::new(obj(&[
                        ("entity_id", u(1)),
                        ("health", idle_f(60.0)),
                    ]))];
                }
                _ => {}
            }
        }
        snap1.tables.push(TableUpdate {
            table: "active_buff_state".into(),
            inserts: vec![std::sync::Arc::new(active_buff_row(&[
                (100, start_sec, 60),
                (200, start_sec, 60),
            ]))],
            deletes: vec![],
            events: vec![],
        });
        st.replace_with(&snap1, Some(&static_data));
        let v = idle_view(&st, &static_data, t1 + 5_000_000);
        if v.idle_since_micros != t1 {
            panic!("snapshot buffed recovery idle = {}", v.idle_since_micros);
        }

        let t2 = t1 + 100_000_000;
        st.rebase_idle(t2);
        assert_eq!(st.last_active(1), Some(t2));
        assert_eq!(st.last_stamina_change(1), Some(t2));
        assert_eq!(st.last_health_change(1), Some(t2));
    }

    fn death_action_row(auto_id: u64, start_ms: i64, duration_ms: i64) -> Val {
        obj(&[
            ("auto_id", u(auto_id)),
            ("entity_id", u(1)),
            ("action_type", enum_v(ACTION_DEATH)),
            ("layer", enum_v(0)),
            ("start_time", u(start_ms as u64)),
            ("duration", u(duration_ms as u64)),
            ("client_cancel", Val::Bool(false)),
            ("last_action_result", enum_v(0)),
        ])
    }

    #[test]
    fn idle_stun_then_knocked_out_timeline() {
        let static_data = StaticData::new();
        let t0 = 1_700_000_000_000_000i64;
        let start_ms = t0 / 1000;
        let stun_end_ms = start_ms + 15_000;
        let mut snap = idle_snapshot(t0);
        snap.tables.push(TableUpdate {
            table: "health_state".into(),
            inserts: vec![std::sync::Arc::new(obj(&[
                ("entity_id", u(1)),
                ("health", idle_f(0.0)),
            ]))],
            deletes: vec![],
            events: vec![],
        });
        snap.tables.push(TableUpdate {
            table: "player_action_state".into(),
            inserts: vec![std::sync::Arc::new(death_action_row(1, start_ms, 15_000))],
            deletes: vec![],
            events: vec![],
        });
        let mut st = Store::new();
        st.replace_with(&snap, Some(&static_data));

        let stunned = idle_view(&st, &static_data, t0 + 5_000_000);
        if !stunned.stunned || stunned.knocked_out || stunned.idle_since_micros != 0 {
            panic!(
                "stun state = stunned {} knocked {} idle {}",
                stunned.stunned, stunned.knocked_out, stunned.idle_since_micros
            );
        }
        let knocked = idle_view(&st, &static_data, (stun_end_ms + 2_000) * 1000);
        if knocked.stunned
            || !knocked.knocked_out
            || knocked.idle_since_micros != stun_end_ms * 1000
        {
            panic!(
                "knocked state = stunned {} knocked {} idle {}",
                knocked.stunned, knocked.knocked_out, knocked.idle_since_micros
            );
        }
        // Reviving clears the death row and starts a fresh idle clock.
        let revive = (stun_end_ms + 20_000) * 1000;
        let b = Batch {
            tables: vec![
                TableUpdate {
                    table: "player_action_state".into(),
                    inserts: vec![std::sync::Arc::new(obj(&[
                        ("auto_id", u(1)),
                        ("entity_id", u(1)),
                        ("action_type", enum_v(0)),
                        ("layer", enum_v(0)),
                        ("client_cancel", Val::Bool(false)),
                        ("last_action_result", enum_v(0)),
                    ]))],
                    deletes: vec![row(&[("auto_id", u(1))])],
                    events: vec![],
                },
                TableUpdate {
                    table: "health_state".into(),
                    inserts: vec![std::sync::Arc::new(obj(&[
                        ("entity_id", u(1)),
                        ("health", idle_f(10.0)),
                    ]))],
                    deletes: vec![],
                    events: vec![],
                },
            ],
            at_micros: revive,
        };
        st.apply_with(&b, Some(&static_data));
        let alive = idle_view(&st, &static_data, revive + 5_000_000);
        if alive.stunned || alive.knocked_out || alive.idle_since_micros != revive {
            panic!(
                "alive state = stunned {} knocked {} idle {}",
                alive.stunned, alive.knocked_out, alive.idle_since_micros
            );
        }
    }

    #[test]
    fn idle_suppressed_while_health_zero_before_death_action() {
        let static_data = StaticData::new();
        let t0 = 1_700_000_000_000_000i64;
        let mut snap = idle_snapshot(t0);
        snap.tables.push(TableUpdate {
            table: "health_state".into(),
            inserts: vec![std::sync::Arc::new(obj(&[
                ("entity_id", u(1)),
                ("health", idle_f(0.0)),
            ]))],
            deletes: vec![],
            events: vec![],
        });
        let mut st = Store::new();
        st.replace_with(&snap, Some(&static_data));
        let v = idle_view(&st, &static_data, t0 + 5_000_000);
        if v.stunned || v.knocked_out || v.idle_since_micros != 0 {
            panic!(
                "health zero state = stunned {} knocked {} idle {}",
                v.stunned, v.knocked_out, v.idle_since_micros
            );
        }
    }
}
