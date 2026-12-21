//! Local cache of subscribed rows and the sticky/idle/completion memory ported
//! from the Go backend.

use crate::model::*;
use crate::value::{row_id, row_key, timestamp_micros, to_f64, to_i64, to_u64, Row};
use std::collections::{HashMap, HashSet};

pub const MOVE_TOLERANCE: f64 = 500.0;

#[derive(Clone, Debug, Default)]
pub struct TableUpdate {
    pub table: String,
    pub inserts: Vec<Row>,
    pub deletes: Vec<Row>,
    pub events: Vec<Row>,
}

#[derive(Clone, Debug, Default)]
pub struct Batch {
    pub tables: Vec<TableUpdate>,
    pub at_micros: i64,
}

#[derive(Clone, Debug)]
pub struct Change {
    pub table: String,
    pub key: u64,
    pub before: Option<Row>,
    pub after: Option<Row>,
}

#[derive(Clone, Debug)]
pub struct CraftRef {
    pub building: u64,
    pub recipe: i64,
    pub at_micros: i64,
}

#[derive(Clone, Debug, Default)]
pub struct MobilePos {
    x: f64,
    z: f64,
    dimension: i64,
    ok: bool,
}

#[derive(Clone, Debug)]
pub struct StickyWork {
    pub row: Row,
    pub pos: MobilePos,
    pub project: u64,
}

#[derive(Clone, Debug)]
pub struct StickyEntry {
    pub account: u64,
    pub work: StickyWork,
}

#[derive(Default)]
pub struct Store {
    tables: HashMap<String, HashMap<u64, Row>>,
    pub craft_project: HashMap<u64, u64>,
    pub last_craft: HashMap<u64, CraftRef>,
    completed: HashMap<u64, i64>,
    stamina_low: HashMap<u64, f64>,
    sticky: HashMap<u64, StickyWork>,
    last_active: HashMap<u64, i64>,
    pub epoch: u64,
    pub seq: u64,
    stamps: HashMap<String, HashMap<u64, u64>>,
}

impl Store {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn Replace(&mut self, b: &Batch) {
        let at = if b.at_micros == 0 {
            now_micros()
        } else {
            b.at_micros
        };
        let mut next: HashMap<String, HashMap<u64, Row>> = HashMap::new();
        for t in &b.tables {
            if t.table == "craft_event" {
                continue;
            }
            let mut rows = HashMap::new();
            for row in &t.inserts {
                if let Some(id) = row_key(&t.table, row) {
                    rows.insert(id, row.clone());
                }
            }
            next.insert(t.table.clone(), rows);
        }
        self.apply_idle_snapshot_locked(&next, at);
        let old_projects = self.craft_project.clone();
        self.tables = next;
        self.craft_project = HashMap::new();
        self.epoch = self.epoch.wrapping_add(1);
        self.stamps = HashMap::new();
        self.apply_sticky_snapshot_locked(&old_projects);
    }

    fn apply_idle_snapshot_locked(&mut self, next: &HashMap<String, HashMap<u64, Row>>, at: i64) {
        let mut ids: HashSet<u64> = self.last_active.keys().copied().collect();
        if let Some(old) = self.tables.get("player_state") {
            ids.extend(old.keys().copied());
        }
        if let Some(new) = next.get("player_state") {
            ids.extend(new.keys().copied());
        }
        for id in ids {
            let old_p = self.tables.get("player_state").and_then(|m| m.get(&id));
            let new_p = next.get("player_state").and_then(|m| m.get(&id));
            if !signed_in(new_p) {
                self.last_active.remove(&id);
                continue;
            }
            if !self.last_active.contains_key(&id)
                || !signed_in(old_p)
                || idle_activity_changed(&self.tables, next, id)
            {
                self.last_active.insert(id, at);
            }
        }
    }

    /// mergeTargetRows folds rows from a targeted snapshot into the cache
    /// without touching event detection. It reports false when a full snapshot
    /// replaced the cache since the fetch started.
    pub fn merge_target_rows(&mut self, b: &Batch, epoch: u64, seq: u64) -> bool {
        if self.epoch != epoch {
            return false;
        }
        for t in &b.tables {
            if t.table == "craft_event" {
                continue;
            }
            let rows = self.tables.entry(t.table.clone()).or_default();
            for row in &t.inserts {
                let Some(id) = row_key(&t.table, row) else {
                    continue;
                };
                if rows.contains_key(&id) {
                    continue;
                }
                if let Some(m) = self.stamps.get(&t.table) {
                    if m.get(&id).copied().unwrap_or(0) > seq {
                        continue;
                    }
                }
                rows.insert(id, row.clone());
            }
        }
        true
    }

    pub fn Apply(&mut self, b: &Batch) -> Vec<Change> {
        let at = if b.at_micros == 0 {
            now_micros()
        } else {
            b.at_micros
        };
        let mut changes = Vec::new();
        for t in &b.tables {
            if t.table == "craft_event" {
                let rows = if t.events.is_empty() {
                    &t.inserts
                } else {
                    &t.events
                };
                self.note_craft_event(rows);
                continue;
            }
            let table = t.table.clone();
            let mut table_changes: Vec<Change> = Vec::new();
            {
                let rows = self.tables.entry(table.clone()).or_default();
                let mut touched: HashMap<u64, (Option<Row>, Option<Row>)> = HashMap::new();
                for row in &t.deletes {
                    let Some(id) = row_key(&table, row) else {
                        continue;
                    };
                    let entry = touched.entry(id).or_insert((None, None));
                    entry.0 = rows.get(&id).cloned();
                }
                for row in &t.inserts {
                    let Some(id) = row_key(&table, row) else {
                        continue;
                    };
                    let before = rows.get(&id).cloned();
                    let entry = touched.entry(id).or_insert((None, None));
                    if entry.0.is_none() {
                        entry.0 = before;
                    }
                    entry.1 = Some(row.clone());
                }
                for (id, (before, after)) in touched {
                    if after.is_none() {
                        rows.remove(&id);
                    } else if let Some(row) = &after {
                        rows.insert(id, row.clone());
                    }
                    table_changes.push(Change {
                        table: table.clone(),
                        key: id,
                        before,
                        after,
                    });
                }
            }
            for ch in &table_changes {
                if table == "player_action_state" {
                    self.note_craft(ch.before.as_ref(), ch.after.as_ref(), at);
                }
            }
            changes.extend(table_changes);
        }
        self.note_craft_project(&changes);
        self.record_row_stamps_locked(&changes);
        self.apply_sticky_changes_locked(&changes);
        self.note_idle_activity_locked(&changes, at);
        changes
    }

    fn record_row_stamps_locked(&mut self, changes: &[Change]) {
        if changes.is_empty() {
            return;
        }
        self.seq = self.seq.wrapping_add(1);
        for ch in changes {
            if !target_fetch_table(&ch.table) {
                continue;
            }
            if ch.after.is_some() {
                if let Some(m) = self.stamps.get_mut(&ch.table) {
                    m.remove(&ch.key);
                }
                continue;
            }
            self.stamps
                .entry(ch.table.clone())
                .or_default()
                .insert(ch.key, self.seq);
        }
    }

    #[allow(clippy::collapsible_match)]
    fn note_idle_activity_locked(&mut self, changes: &[Change], at: i64) {
        for ch in changes {
            match ch.table.as_str() {
                "mobile_entity_state" | "stamina_state" | "health_state" => {
                    self.note_active_locked(ch.key, at)
                }
                "player_action_state" => {
                    if let Some(id) = ch.after.as_ref().and_then(|r| row_u64(r, "entity_id")) {
                        self.note_active_locked(id, at);
                    } else if let Some(id) =
                        ch.before.as_ref().and_then(|r| row_u64(r, "entity_id"))
                    {
                        self.note_active_locked(id, at);
                    }
                }
                "player_state" => {
                    if ch.before.is_some() != ch.after.is_some()
                        || signed_in(ch.before.as_ref()) != signed_in(ch.after.as_ref())
                    {
                        self.note_active_locked(ch.key, at);
                    }
                }
                _ => {}
            }
        }
    }

    fn note_active_locked(&mut self, account: u64, at: i64) {
        let prev = self.last_active.get(&account).copied();
        if prev.map(|p| at > p).unwrap_or(true) {
            self.last_active.insert(account, at);
        }
    }

    fn apply_sticky_changes_locked(&mut self, changes: &[Change]) {
        let mut moved = HashSet::new();
        let mut offline = HashSet::new();
        let mut action_accounts = HashSet::new();
        for ch in changes {
            match ch.table.as_str() {
                "mobile_entity_state" => {
                    if self.mobile_moved_locked(ch.key, ch.after.as_ref()) {
                        moved.insert(ch.key);
                    }
                }
                "player_state" => {
                    if ch.after.is_none() {
                        offline.insert(ch.key);
                    } else if let Some(after) = &ch.after {
                        if row_bool(after, "signed_in") == Some(false) {
                            offline.insert(ch.key);
                        }
                    }
                }
                "player_action_state" => {
                    if let Some(id) = ch.after.as_ref().and_then(|r| row_u64(r, "entity_id")) {
                        action_accounts.insert(id);
                    } else if let Some(id) =
                        ch.before.as_ref().and_then(|r| row_u64(r, "entity_id"))
                    {
                        action_accounts.insert(id);
                    }
                }
                _ => {}
            }
        }
        for id in moved {
            self.sticky.remove(&id);
        }
        let rows = self
            .tables
            .get("player_action_state")
            .cloned()
            .unwrap_or_default();
        let mobile = self
            .tables
            .get("mobile_entity_state")
            .cloned()
            .unwrap_or_default();
        for id in action_accounts {
            self.apply_sticky_rows_locked(id, &rows, &mobile, None);
        }
        self.sync_sticky_projects_locked();
        let keys: Vec<u64> = self.sticky.keys().copied().collect();
        for id in keys {
            let work = self.sticky.get(&id).cloned().unwrap();
            if sticky_target_deleted(changes, &work) && !self.work_target_present_locked(&work) {
                self.sticky.remove(&id);
            }
        }
        for id in offline {
            self.sticky.remove(&id);
        }
    }

    fn sync_sticky_projects_locked(&mut self) {
        let ids: Vec<u64> = self.sticky.keys().copied().collect();
        for id in ids {
            let mut work = self.sticky.get(&id).cloned().unwrap();
            if action_type(&work.row) != Some(ACTION_CRAFT) {
                continue;
            }
            let Some(&project) = self.craft_project.get(&id) else {
                continue;
            };
            if project == 0 {
                continue;
            }
            let Some(row) = self
                .tables
                .get("progressive_action_state")
                .and_then(|m| m.get(&project))
            else {
                continue;
            };
            let Some((_, building, recipe)) = craft_row_target(Some(&work.row)) else {
                continue;
            };
            if !project_matches(row, building, recipe) {
                continue;
            }
            work.project = project;
            self.sticky.insert(id, work);
        }
    }

    fn resolve_craft_project_locked(
        &self,
        owner: u64,
        building: u64,
        recipe_id: i64,
        preferred: Option<&HashMap<u64, u64>>,
    ) -> u64 {
        for projects in [Some(&self.craft_project), preferred] {
            let Some(projects) = projects else { continue };
            let Some(&id) = projects.get(&owner) else {
                continue;
            };
            if id == 0 {
                continue;
            }
            if let Some(row) = self
                .tables
                .get("progressive_action_state")
                .and_then(|m| m.get(&id))
            {
                if project_matches(row, building, recipe_id) {
                    return id;
                }
            }
        }
        let mut best_id = 0u64;
        let mut best_lock: i64 = -1;
        if let Some(projects) = self.tables.get("progressive_action_state") {
            for (id, row) in projects {
                if !project_matches(row, building, recipe_id) {
                    continue;
                }
                if owner != 0 && row_u64(row, "owner_entity_id") == Some(owner) {
                    return *id;
                }
                let lock = timestamp_micros(row.get("lock_expiration")).unwrap_or(0);
                if best_id == 0 || lock > best_lock {
                    best_id = *id;
                    best_lock = lock;
                }
            }
        }
        best_id
    }

    fn work_target_present_locked(&self, work: &StickyWork) -> bool {
        let row = &work.row;
        match action_type(row) {
            Some(ACTION_EXTRACT) => action_target(Some(row))
                .map(|t| {
                    self.tables
                        .get("resource_health_state")
                        .map(|m| m.contains_key(&t))
                        .unwrap_or(false)
                })
                .unwrap_or(false),
            Some(ACTION_BUILD) => action_target(Some(row))
                .map(|t| {
                    self.tables
                        .get("project_site_state")
                        .map(|m| m.contains_key(&t))
                        .unwrap_or(false)
                })
                .unwrap_or(false),
            Some(ACTION_TERRAFORM) => action_target(Some(row))
                .map(|t| {
                    self.tables
                        .get("terraform_progress_state")
                        .map(|m| m.contains_key(&t))
                        .unwrap_or(false)
                })
                .unwrap_or(false),
            Some(ACTION_CRAFT) => {
                let Some((_, building, recipe)) = craft_row_target(Some(row)) else {
                    return false;
                };
                let Some(projects) = self.tables.get("progressive_action_state") else {
                    return false;
                };
                if work.project != 0 {
                    return projects
                        .get(&work.project)
                        .map(|p| project_matches(p, building, recipe))
                        .unwrap_or(false);
                }
                projects
                    .values()
                    .any(|p| project_matches(p, building, recipe))
            }
            _ => false,
        }
    }

    fn apply_sticky_snapshot_locked(&mut self, old_projects: &HashMap<u64, u64>) {
        let new_mobile = self
            .tables
            .get("mobile_entity_state")
            .cloned()
            .unwrap_or_default();
        let mut moved = HashSet::new();
        let mut offline = HashSet::new();
        let sticky_ids: Vec<u64> = self.sticky.keys().copied().collect();
        for id in sticky_ids {
            let mut work = self.sticky.get(&id).cloned().unwrap();
            if let Some(after) = new_mobile.get(&id) {
                let pos = mobile_position(after);
                if work.pos.ok && pos.ok && moved_from(&work.pos, &pos) {
                    moved.insert(id);
                } else if !work.pos.ok && pos.ok {
                    work.pos = pos;
                    self.sticky.insert(id, work);
                }
            }
        }
        if let Some(players) = self.tables.get("player_state") {
            for (id, after) in players {
                if row_bool(after, "signed_in") == Some(false) {
                    offline.insert(*id);
                }
            }
        }
        for id in moved {
            self.sticky.remove(&id);
        }
        let actions = self
            .tables
            .get("player_action_state")
            .cloned()
            .unwrap_or_default();
        if !actions.is_empty() {
            let mut entities = HashSet::new();
            for row in actions.values() {
                if let Some(id) = row_u64(row, "entity_id") {
                    entities.insert(id);
                }
            }
            for id in entities {
                self.apply_sticky_rows_locked(id, &actions, &new_mobile, Some(old_projects));
            }
        }
        if let Some(projects) = self.tables.get("progressive_action_state").cloned() {
            let ids: Vec<u64> = self.sticky.keys().copied().collect();
            for id in ids {
                let work = self.sticky.get(&id).cloned().unwrap();
                if action_type(&work.row) != Some(ACTION_CRAFT) || work.project == 0 {
                    continue;
                }
                let exists = projects
                    .get(&work.project)
                    .map(|p| {
                        craft_row_target(Some(&work.row))
                            .map(|(_, b, r)| project_matches(p, b, r))
                            .unwrap_or(false)
                    })
                    .unwrap_or(false);
                if !exists {
                    self.sticky.remove(&id);
                    continue;
                }
                self.craft_project.insert(id, work.project);
            }
        }
        for id in offline {
            self.sticky.remove(&id);
        }
    }

    fn apply_sticky_rows_locked(
        &mut self,
        id: u64,
        rows: &HashMap<u64, Row>,
        mobile: &HashMap<u64, Row>,
        preferred: Option<&HashMap<u64, u64>>,
    ) {
        let own: Vec<&Row> = rows
            .values()
            .filter(|r| row_u64(r, "entity_id") == Some(id))
            .collect();
        if own.is_empty() {
            return;
        }
        let Some(row) = select_action_row(&own) else {
            return;
        };
        let Some(atype) = action_type(&row) else {
            return;
        };
        if is_work_action(atype) && !work_row_paused(&row) {
            let mut work = StickyWork {
                row: row.clone(),
                pos: MobilePos::default(),
                project: 0,
            };
            if atype == ACTION_CRAFT {
                if let Some((_, building, recipe)) = craft_row_target(Some(&row)) {
                    work.project =
                        self.resolve_craft_project_locked(id, building, recipe, preferred);
                    if work.project != 0 {
                        self.craft_project.insert(id, work.project);
                    }
                }
            }
            if let Some(m) = mobile.get(&id) {
                work.pos = mobile_position(m);
            }
            self.sticky.insert(id, work);
        }
    }

    fn mobile_moved_locked(&self, id: u64, after: Option<&Row>) -> bool {
        let Some(after) = after else {
            return true;
        };
        let Some(work) = self.sticky.get(&id) else {
            return false;
        };
        if !work.pos.ok {
            return false;
        }
        let pos = mobile_position(after);
        pos.ok && moved_from(&work.pos, &pos)
    }

    fn note_craft(&mut self, before: Option<&Row>, after: Option<&Row>, at: i64) {
        let row = if is_craft_action(after) {
            after
        } else {
            before
        };
        let Some((account, building, recipe)) = craft_row_target(row) else {
            return;
        };
        self.last_craft.insert(
            account,
            CraftRef {
                building,
                recipe,
                at_micros: at,
            },
        );
    }

    fn note_craft_project(&mut self, changes: &[Change]) {
        let mut projects: Vec<&Row> = Vec::new();
        for ch in changes {
            if ch.table != "progressive_action_state" {
                continue;
            }
            if let Some(row) = ch.after.as_ref().or(ch.before.as_ref()) {
                projects.push(row);
            }
        }
        if projects.is_empty() {
            return;
        }
        for ch in changes {
            if ch.table != "player_action_state" {
                continue;
            }
            let mut row = ch.after.as_ref();
            if !is_craft_action(row) {
                row = ch.before.as_ref();
            }
            let Some((account, building, recipe_id)) = craft_row_target(row) else {
                continue;
            };
            let mut matched_id = 0u64;
            let mut matches = 0;
            for project in &projects {
                if !project_matches(project, building, recipe_id) {
                    continue;
                }
                matched_id = row_u64(project, "entity_id").unwrap_or(0);
                matches += 1;
            }
            if matches == 1 && matched_id != 0 {
                self.craft_project.insert(account, matched_id);
            }
        }
    }

    pub fn note_craft_event(&mut self, rows: &[Row]) {
        for row in rows {
            let Some(actor) = row_u64(row, "actor_entity_id") else {
                continue;
            };
            let Some(target) = row_u64(row, "target_entity_id") else {
                continue;
            };
            if target == 0 {
                continue;
            }
            self.craft_project.insert(actor, target);
        }
    }

    pub fn row(&self, table: &str, id: u64) -> Option<&Row> {
        self.tables.get(table).and_then(|m| m.get(&id))
    }

    pub fn rows(&self, table: &str) -> Vec<Row> {
        self.tables
            .get(table)
            .map(|m| m.values().cloned().collect())
            .unwrap_or_default()
    }

    pub fn rows_where(&self, table: &str, field: &str, id: u64) -> Vec<Row> {
        self.tables
            .get(table)
            .map(|m| {
                m.values()
                    .filter(|r| row_u64(r, field) == Some(id))
                    .cloned()
                    .collect()
            })
            .unwrap_or_default()
    }

    pub fn sticky_work_for(&self, account: u64) -> Option<StickyWork> {
        self.sticky.get(&account).cloned()
    }

    pub fn sticky_entries(&self) -> Vec<StickyEntry> {
        self.sticky
            .iter()
            .map(|(&account, work)| StickyEntry {
                account,
                work: work.clone(),
            })
            .collect()
    }

    pub fn sticky_accounts(&self) -> Vec<u64> {
        self.sticky.keys().copied().collect()
    }

    pub fn last_active(&self, account: u64) -> Option<i64> {
        self.last_active.get(&account).copied()
    }

    pub fn rebase_idle(&mut self, at_micros: i64) {
        if at_micros == 0 {
            return;
        }
        for v in self.last_active.values_mut() {
            *v = at_micros;
        }
    }

    pub fn drop_sticky(&mut self, account: u64) {
        self.sticky.remove(&account);
    }

    pub fn clear_sticky(&mut self, account: u64) {
        let own: Vec<&Row> = self
            .tables
            .get("player_action_state")
            .map(|m| {
                m.values()
                    .filter(|r| row_u64(r, "entity_id") == Some(account))
                    .collect()
            })
            .unwrap_or_default();
        if let Some(row) = select_action_row(&own) {
            if is_work_row(&row) && !work_row_paused(&row) {
                return;
            }
        }
        self.sticky.remove(&account);
    }

    pub fn mark_completed(&mut self, project: u64, now_micros: i64) {
        self.completed.insert(project, now_micros);
        let cutoff = now_micros - 3600 * 1_000_000;
        self.completed.retain(|_, at| *at >= cutoff);
    }

    pub fn is_completed(&self, project: u64, now_micros: i64) -> bool {
        self.completed
            .get(&project)
            .map(|at| now_micros - *at <= 3600 * 1_000_000)
            .unwrap_or(false)
    }

    pub fn stamina_refill(
        &mut self,
        account: u64,
        before: f64,
        after: f64,
        max: f64,
    ) -> (f64, bool) {
        let low = self.stamina_low.get(&account).copied();
        if before < max && after >= max {
            let low_val = match low {
                Some(l) if before >= l => l,
                _ => before,
            };
            self.stamina_low.remove(&account);
            return (max - low_val, true);
        }
        if after >= max {
            self.stamina_low.remove(&account);
        } else if before >= max {
            self.stamina_low.insert(account, after);
        } else {
            let low_val = match low {
                Some(l) if before >= l => l,
                _ => before,
            };
            let low_val = if after < low_val { after } else { low_val };
            self.stamina_low.insert(account, low_val);
        }
        (0.0, false)
    }

    pub fn reset_stamina_cycles(&mut self) {
        self.stamina_low.clear();
    }

    pub fn last_craft(&self, account: u64) -> Option<&CraftRef> {
        self.last_craft.get(&account)
    }

    pub fn craft_project(&self, account: u64) -> Option<u64> {
        self.craft_project.get(&account).copied()
    }

    pub fn target_fetch_token(&self) -> (u64, u64) {
        (self.epoch, self.seq)
    }
}

fn signed_in(row: Option<&Row>) -> bool {
    row.map(|r| row_bool(r, "signed_in") == Some(true))
        .unwrap_or(false)
}

fn idle_activity_changed(
    old: &HashMap<String, HashMap<u64, Row>>,
    next: &HashMap<String, HashMap<u64, Row>>,
    id: u64,
) -> bool {
    for table in ["mobile_entity_state", "stamina_state", "health_state"] {
        let a = old.get(table).and_then(|m| m.get(&id));
        let b = next.get(table).and_then(|m| m.get(&id));
        if a != b {
            return true;
        }
    }
    action_rows_by_layer(old.get("player_action_state"), id)
        != action_rows_by_layer(next.get("player_action_state"), id)
}

fn action_rows_by_layer(rows: Option<&HashMap<u64, Row>>, id: u64) -> HashMap<i64, Row> {
    let mut out = HashMap::new();
    if let Some(rows) = rows {
        for row in rows.values() {
            if row_u64(row, "entity_id") == Some(id) {
                let layer = enum_tag(row.get("layer"));
                out.insert(layer, row.clone());
            }
        }
    }
    out
}

fn mobile_position(row: &Row) -> MobilePos {
    let Some(x) = row_f64(row, "location_x") else {
        return MobilePos::default();
    };
    let Some(z) = row_f64(row, "location_z") else {
        return MobilePos::default();
    };
    let dimension = row_i64(row, "dimension").unwrap_or(0);
    MobilePos {
        x,
        z,
        dimension,
        ok: true,
    }
}

fn moved_from(from: &MobilePos, to: &MobilePos) -> bool {
    if from.dimension != 0 && to.dimension != 0 && from.dimension != to.dimension {
        return true;
    }
    (to.x - from.x).abs() >= MOVE_TOLERANCE || (to.z - from.z).abs() >= MOVE_TOLERANCE
}

fn target_fetch_table(table: &str) -> bool {
    matches!(
        table,
        "resource_state"
            | "resource_health_state"
            | "project_site_state"
            | "terraform_progress_state"
            | "progressive_action_state"
    )
}

fn sticky_target_deleted(changes: &[Change], work: &StickyWork) -> bool {
    let row = &work.row;
    let Some(atype) = action_type(row) else {
        return false;
    };
    let target = action_target(Some(row));
    for ch in changes {
        if ch.after.is_some() || ch.before.is_none() {
            continue;
        }
        match atype {
            ACTION_EXTRACT => {
                if let Some(t) = target {
                    if (ch.table == "resource_health_state" || ch.table == "resource_state")
                        && ch.key == t
                    {
                        return true;
                    }
                }
            }
            ACTION_BUILD => {
                if let Some(t) = target {
                    if ch.table == "project_site_state" && ch.key == t {
                        return true;
                    }
                }
            }
            ACTION_TERRAFORM => {
                if let Some(t) = target {
                    if ch.table == "terraform_progress_state" && ch.key == t {
                        return true;
                    }
                }
            }
            ACTION_CRAFT => {
                if ch.table != "progressive_action_state" {
                    continue;
                }
                if work.project != 0 {
                    if ch.key == work.project {
                        return true;
                    }
                    continue;
                }
                let Some((_, building, recipe)) = craft_row_target(Some(row)) else {
                    continue;
                };
                let Some(t) = target else { continue };
                if building != t {
                    continue;
                }
                let Some(before) = ch.before.as_ref() else {
                    continue;
                };
                if row_u64(before, "building_entity_id") != Some(building) {
                    continue;
                }
                if row_i64(before, "recipe_id") == Some(recipe) {
                    return true;
                }
            }
            _ => {}
        }
    }
    false
}

pub fn now_micros() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_micros() as i64)
        .unwrap_or(0)
}

// Keep imports used by ported helpers available.
#[allow(dead_code)]
fn _keep(_: fn(Option<&crate::value::Val>) -> Option<u64>) {}
#[allow(dead_code)]
fn _keep2() {
    let _ = (
        row_id,
        schedule_at_micros,
        to_f64,
        to_i64,
        to_u64,
        MOVE_TOLERANCE,
    );
}
