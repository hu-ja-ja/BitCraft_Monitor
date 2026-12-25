//! Local cache of subscribed rows and the sticky/idle/completion memory ported
//! from the Go backend.

use crate::game::StaticData;
use crate::model::*;
use crate::value::{row_key, timestamp_micros, Row};
use std::collections::{HashMap, HashSet};

pub const MOVE_TOLERANCE: f64 = 500.0;
const MOBILE_MOTION_CHAIN_MICROS: i64 = 500_000;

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
    last_stamina_change: HashMap<u64, i64>,
    last_health_change: HashMap<u64, i64>,
    last_moved: HashMap<u64, i64>,
    last_pos_change: HashMap<u64, i64>,
}

impl Store {
    pub fn new() -> Self {
        Self::default()
    }

    #[cfg(test)]
    pub fn Replace(&mut self, b: &Batch) {
        self.replace_with(b, None);
    }

    pub fn replace_with(&mut self, b: &Batch, static_data: Option<&StaticData>) {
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
        self.apply_idle_snapshot_locked(&next, at, static_data);
        let old_projects = self.craft_project.clone();
        self.tables = next;
        self.craft_project = HashMap::new();
        self.apply_sticky_snapshot_locked(&old_projects);
    }

    fn apply_idle_snapshot_locked(
        &mut self,
        next: &HashMap<String, HashMap<u64, Row>>,
        at: i64,
        static_data: Option<&StaticData>,
    ) {
        let mut ids: HashSet<u64> = self.last_active.keys().copied().collect();
        ids.extend(self.last_stamina_change.keys().copied());
        ids.extend(self.last_health_change.keys().copied());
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
                self.last_stamina_change.remove(&id);
                self.last_health_change.remove(&id);
                continue;
            }
            let fresh = !self.last_active.contains_key(&id)
                || !signed_in(old_p)
                || !self.last_stamina_change.contains_key(&id)
                || !self.last_health_change.contains_key(&id);
            if fresh {
                self.last_active.insert(id, at);
                self.last_stamina_change.insert(id, at);
                self.last_health_change.insert(id, at);
                continue;
            }
            if core_activity_changed(&self.tables, next, id) {
                self.last_active.insert(id, at);
            }
            let new_buffs = next.get("active_buff_state").and_then(|m| m.get(&id));
            let old_health = health_value(self.tables.get("health_state").and_then(|m| m.get(&id)));
            let new_health_row = next.get("health_state").and_then(|m| m.get(&id));
            let new_health = health_value(new_health_row);
            if revived(old_health, new_health) {
                self.last_active.insert(id, at);
            } else if row_changed(
                self.tables.get("health_state").and_then(|m| m.get(&id)),
                new_health_row,
            ) && has_active_effect_buff(new_buffs, static_data, at, &HEALTH_BUFF_STATS)
            {
                self.last_health_change.insert(id, at);
            }
            let old_stamina = self.tables.get("stamina_state").and_then(|m| m.get(&id));
            let new_stamina = next.get("stamina_state").and_then(|m| m.get(&id));
            if row_changed(old_stamina, new_stamina)
                && has_active_effect_buff(new_buffs, static_data, at, &STAMINA_BUFF_STATS)
            {
                self.last_stamina_change.insert(id, at);
            }
        }
    }

    #[cfg(test)]
    pub fn Apply(&mut self, b: &Batch) -> Vec<Change> {
        self.apply_with(b, None)
    }

    pub fn apply_with(&mut self, b: &Batch, static_data: Option<&StaticData>) -> Vec<Change> {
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
        self.apply_sticky_changes_locked(&changes);
        self.note_idle_activity_locked(&changes, at, static_data);
        for ch in &changes {
            if ch.table == "mounting_state" {
                self.last_moved.remove(&ch.key);
                self.last_pos_change.remove(&ch.key);
            }
        }
        changes
    }

    #[allow(clippy::collapsible_match)]
    fn note_idle_activity_locked(
        &mut self,
        changes: &[Change],
        at: i64,
        static_data: Option<&StaticData>,
    ) {
        for ch in changes {
            if ch.before == ch.after {
                continue;
            }
            match ch.table.as_str() {
                "mobile_entity_state" => {
                    self.note_mobile_motion_locked(
                        ch.key,
                        ch.before.as_ref(),
                        ch.after.as_ref(),
                        at,
                    );
                    self.note_active_locked(ch.key, at);
                }
                "stamina_state" => {
                    if has_active_effect_buff(
                        self.tables
                            .get("active_buff_state")
                            .and_then(|m| m.get(&ch.key)),
                        static_data,
                        at,
                        &STAMINA_BUFF_STATS,
                    ) {
                        note_time_locked(&mut self.last_stamina_change, ch.key, at);
                    }
                }
                "health_state" => {
                    let old_health = health_value(ch.before.as_ref());
                    let new_health = health_value(ch.after.as_ref());
                    if revived(old_health, new_health) {
                        self.note_active_locked(ch.key, at);
                    } else if has_active_effect_buff(
                        self.tables
                            .get("active_buff_state")
                            .and_then(|m| m.get(&ch.key)),
                        static_data,
                        at,
                        &HEALTH_BUFF_STATS,
                    ) {
                        note_time_locked(&mut self.last_health_change, ch.key, at);
                    }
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
        note_time_locked(&mut self.last_active, account, at);
    }

    fn note_mobile_motion_locked(
        &mut self,
        account: u64,
        before: Option<&Row>,
        after: Option<&Row>,
        at: i64,
    ) {
        let Some(from) = before.and_then(mobile_location) else {
            return;
        };
        let Some(to) = after.and_then(mobile_location) else {
            return;
        };
        if from == to {
            return;
        }
        if let Some(&prev) = self.last_pos_change.get(&account) {
            let gap = at - prev;
            if (0..=MOBILE_MOTION_CHAIN_MICROS).contains(&gap) {
                self.last_moved.insert(account, at);
            }
        }
        self.last_pos_change.insert(account, at);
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
        let Some(atype) = action_type(row) else {
            return;
        };
        if is_work_action(atype) && !work_row_paused(row) {
            let mut work = StickyWork {
                row: row.clone(),
                pos: MobilePos::default(),
                project: 0,
            };
            if atype == ACTION_CRAFT {
                if let Some((_, building, recipe)) = craft_row_target(Some(row)) {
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

    pub fn iter_rows(&self, table: &str) -> impl Iterator<Item = &Row> {
        self.tables.get(table).into_iter().flat_map(|m| m.values())
    }

    pub fn iter_rows_where<'a>(
        &'a self,
        table: &'a str,
        field: &'a str,
        id: u64,
    ) -> impl Iterator<Item = &'a Row> + 'a {
        self.tables
            .get(table)
            .into_iter()
            .flat_map(|m| m.values())
            .filter(move |r| row_u64(r, field) == Some(id))
    }

    pub fn sticky_work_for(&self, account: u64) -> Option<StickyWork> {
        self.sticky.get(&account).cloned()
    }

    pub fn has_sticky(&self, account: u64) -> bool {
        self.sticky.contains_key(&account)
    }

    pub fn sticky_entries(&self) -> Vec<StickyEntry> {
        self.sticky
            .values()
            .map(|work| StickyEntry { work: work.clone() })
            .collect()
    }

    pub fn sticky_accounts(&self) -> Vec<u64> {
        self.sticky.keys().copied().collect()
    }

    pub fn sticky_count(&self) -> usize {
        self.sticky.len()
    }

    pub fn last_active(&self, account: u64) -> Option<i64> {
        self.last_active.get(&account).copied()
    }

    pub fn last_stamina_change(&self, account: u64) -> Option<i64> {
        self.last_stamina_change.get(&account).copied()
    }

    pub fn last_health_change(&self, account: u64) -> Option<i64> {
        self.last_health_change.get(&account).copied()
    }

    pub fn last_moved(&self, account: u64) -> Option<i64> {
        self.last_moved.get(&account).copied()
    }

    pub fn rebase_idle(&mut self, at_micros: i64) {
        if at_micros == 0 {
            return;
        }
        for map in [
            &mut self.last_active,
            &mut self.last_stamina_change,
            &mut self.last_health_change,
        ] {
            for v in map.values_mut() {
                *v = at_micros;
            }
        }
        self.last_moved.clear();
        self.last_pos_change.clear();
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
            if is_work_row(row) && !work_row_paused(row) {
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
}

fn signed_in(row: Option<&Row>) -> bool {
    row.map(|r| row_bool(r, "signed_in") == Some(true))
        .unwrap_or(false)
}

fn note_time_locked(map: &mut HashMap<u64, i64>, account: u64, at: i64) {
    let prev = map.get(&account).copied();
    if prev.map(|p| at > p).unwrap_or(true) {
        map.insert(account, at);
    }
}

fn row_changed(old: Option<&Row>, new: Option<&Row>) -> bool {
    old != new
}

fn health_value(row: Option<&Row>) -> Option<f64> {
    row.and_then(|r| row_f64(r, "health"))
}

fn revived(before: Option<f64>, after: Option<f64>) -> bool {
    matches!((before, after), (Some(b), Some(a)) if b <= 0.0 && a > 0.0)
}

fn has_active_effect_buff(
    row: Option<&Row>,
    static_data: Option<&StaticData>,
    now: i64,
    stats: &[i64],
) -> bool {
    let Some(static_data) = static_data else {
        return false;
    };
    let Some(row) = row else {
        return false;
    };
    for entry in active_buff_rows(row) {
        if let Some(end) = buff_end_micros(entry.start, entry.duration) {
            if now >= end {
                continue;
            }
        }
        if let Some(desc) = static_data.buff(entry.id) {
            if desc.stats.iter().any(|s| stats.contains(&s.r#type)) {
                return true;
            }
        }
    }
    false
}

fn core_activity_changed(
    old: &HashMap<String, HashMap<u64, Row>>,
    next: &HashMap<String, HashMap<u64, Row>>,
    id: u64,
) -> bool {
    let a = old.get("mobile_entity_state").and_then(|m| m.get(&id));
    let b = next.get("mobile_entity_state").and_then(|m| m.get(&id));
    if a != b {
        return true;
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

fn mobile_location(row: &Row) -> Option<(i64, i64)> {
    Some((row_i64(row, "location_x")?, row_i64(row, "location_z")?))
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
