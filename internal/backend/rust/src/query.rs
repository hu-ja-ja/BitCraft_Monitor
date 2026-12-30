//! v2 additive subscription state: logical query sets, per-set owned rows and
//! the merged row view used by Store and the global tracker.

use crate::protocol::{
    Connection, QuerySetUpdate, ServerMessage, TableRows, TableUpdate as ProtoTableUpdate,
};
use crate::schema::Schema;
use crate::store::TableUpdate;
use crate::traffic::{OpRecord, SetRecord, TableRecord, Traffic};
use crate::value::{identity_bytes, to_u64, Row};
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::sync::Arc;

#[derive(Debug, Clone)]
pub enum SendOp {
    Subscribe {
        request_id: u32,
        set_id: u32,
        queries: Vec<String>,
    },
    Unsubscribe {
        request_id: u32,
        set_id: u32,
    },
}

#[derive(Debug, Clone)]
pub enum ClientEvent {
    Applied {
        key: String,
        tables: Vec<TableUpdate>,
    },
    Removed {
        #[allow(dead_code)]
        key: String,
        tables: Vec<TableUpdate>,
    },
    Transaction {
        tables: Vec<TableUpdate>,
    },
    Rejected {
        key: String,
        tables: Vec<TableUpdate>,
        error: String,
    },
    Ping,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
enum RowKey {
    Number(u64),
    Identity([u8; 32]),
}

type Affected = HashMap<String, HashSet<RowKey>>;

#[derive(Clone)]
struct OwnedRow {
    seq: u64,
    row: Row,
}

#[derive(Clone)]
struct SetEntry {
    key: String,
    queries: Vec<String>,
    rows: HashMap<String, HashMap<RowKey, OwnedRow>>,
    applied: bool,
    active: bool,
    retiring: bool,
    unsub_sent: bool,
}

pub struct QueryState {
    next_req: u32,
    next_set: u32,
    seq: u64,
    sets: HashMap<u32, SetEntry>,
    by_key: HashMap<String, u32>,
    failed: HashMap<String, Vec<String>>,
}

impl Default for QueryState {
    fn default() -> Self {
        Self::new()
    }
}

impl QueryState {
    pub fn new() -> Self {
        QueryState {
            next_req: 0,
            next_set: 0,
            seq: 0,
            sets: HashMap::new(),
            by_key: HashMap::new(),
            failed: HashMap::new(),
        }
    }

    fn alloc_req(&mut self) -> u32 {
        self.next_req = self.next_req.wrapping_add(1);
        if self.next_req == 0 {
            self.next_req = 1;
        }
        self.next_req
    }

    fn alloc_set(&mut self) -> u32 {
        self.next_set = self.next_set.wrapping_add(1);
        if self.next_set == 0 {
            self.next_set = 1;
        }
        self.next_set
    }

    fn alloc_seq(&mut self) -> u64 {
        self.seq = self.seq.wrapping_add(1);
        if self.seq == 0 {
            self.seq = 1;
        }
        self.seq
    }

    /// Diffs the desired query sets against the current ones and returns the
    /// messages to send. Replacements keep the old set active until the new
    /// set is applied, so no target disappears while it is reloaded.
    pub fn reconcile(&mut self, desired: &BTreeMap<String, Vec<String>>) -> Vec<SendOp> {
        self.failed
            .retain(|key, queries| desired.get(key) == Some(queries));
        let mut ops = Vec::new();
        for (key, queries) in desired {
            if self.failed.get(key) == Some(queries) {
                continue;
            }
            let existing = self.by_key.get(key).and_then(|sid| {
                self.sets
                    .get(sid)
                    .map(|entry| (entry.queries.clone(), entry.applied, entry.retiring))
            });
            if let Some((old_queries, applied, retiring)) = existing {
                if retiring || old_queries == *queries {
                    continue;
                }
                if !applied {
                    // Wait for the pending subscribe to apply; the Applied
                    // handler triggers another reconcile.
                    continue;
                }
            }
            let new_id = self.alloc_set();
            let req = self.alloc_req();
            self.sets.insert(
                new_id,
                SetEntry {
                    key: key.clone(),
                    queries: queries.clone(),
                    rows: HashMap::new(),
                    applied: false,
                    active: false,
                    retiring: false,
                    unsub_sent: false,
                },
            );
            self.by_key.insert(key.clone(), new_id);
            ops.push(SendOp::Subscribe {
                request_id: req,
                set_id: new_id,
                queries: queries.clone(),
            });
        }

        let remove_keys: Vec<String> = self
            .by_key
            .keys()
            .filter(|key| !desired.contains_key(*key))
            .cloned()
            .collect();
        for key in remove_keys {
            self.by_key.remove(&key);
            let ids: Vec<u32> = self
                .sets
                .iter()
                .filter(|(_, entry)| entry.key == key && !entry.retiring)
                .map(|(id, _)| *id)
                .collect();
            for id in ids {
                let need_op = match self.sets.get_mut(&id) {
                    Some(entry) => {
                        entry.retiring = true;
                        if entry.unsub_sent {
                            false
                        } else {
                            entry.unsub_sent = true;
                            true
                        }
                    }
                    None => false,
                };
                if need_op {
                    let request_id = self.alloc_req();
                    ops.push(SendOp::Unsubscribe {
                        request_id,
                        set_id: id,
                    });
                }
            }
        }
        ops
    }

    pub fn on_message(
        &mut self,
        msg: ServerMessage,
    ) -> Result<(Vec<SendOp>, Option<ClientEvent>), String> {
        match msg {
            ServerMessage::InitialConnection { .. } => Ok((Vec::new(), None)),
            ServerMessage::Other(255) => Ok((Vec::new(), Some(ClientEvent::Ping))),
            ServerMessage::Other(_) => Ok((Vec::new(), None)),
            ServerMessage::SubscribeApplied {
                query_set_id, rows, ..
            } => Ok(self.on_subscribe_applied(query_set_id, rows)),
            ServerMessage::UnsubscribeApplied { query_set_id, .. } => {
                Ok((Vec::new(), self.on_unsubscribe_applied(query_set_id)))
            }
            ServerMessage::SubscriptionError {
                query_set_id,
                error,
                ..
            } => Ok(self.on_subscription_error(query_set_id, error)),
            ServerMessage::TransactionUpdate { query_sets } => {
                Ok((Vec::new(), Some(self.on_transaction(query_sets))))
            }
        }
    }

    fn on_subscribe_applied(
        &mut self,
        set_id: u32,
        tables: Vec<TableRows>,
    ) -> (Vec<SendOp>, Option<ClientEvent>) {
        let Some(entry) = self.sets.get(&set_id) else {
            return (Vec::new(), None);
        };
        let key = entry.key.clone();
        let is_current = self.by_key.get(&key) == Some(&set_id) && !entry.retiring;
        if !is_current {
            return (Vec::new(), None);
        }
        let raw_rows = rows_to_maps(tables);
        let seq = self.alloc_seq();
        let new_rows = version_rows(raw_rows, seq);

        let old_ids: Vec<u32> = self
            .sets
            .iter()
            .filter(|(id, entry)| **id != set_id && entry.key == key && entry.active)
            .map(|(id, _)| *id)
            .collect();
        let mut affected = row_keys(&new_rows);
        for id in &old_ids {
            if let Some(entry) = self.sets.get(id) {
                extend_affected(&mut affected, &entry.rows);
            }
        }
        let before = self.capture_aggregate(&affected);

        let mut ops = Vec::new();
        for id in old_ids {
            let need_op = match self.sets.get_mut(&id) {
                Some(entry) => {
                    entry.active = false;
                    entry.retiring = true;
                    if entry.unsub_sent {
                        false
                    } else {
                        entry.unsub_sent = true;
                        true
                    }
                }
                None => false,
            };
            if need_op {
                let request_id = self.alloc_req();
                ops.push(SendOp::Unsubscribe {
                    request_id,
                    set_id: id,
                });
            }
        }
        if let Some(entry) = self.sets.get_mut(&set_id) {
            entry.rows = new_rows;
            entry.applied = true;
            entry.active = true;
        }
        let tables = self.diff_tables(&affected, &before);
        (ops, Some(ClientEvent::Applied { key, tables }))
    }

    fn on_unsubscribe_applied(&mut self, set_id: u32) -> Option<ClientEvent> {
        let entry = self.sets.get(&set_id)?;
        let key = entry.key.clone();
        if !entry.active {
            self.sets.remove(&set_id);
            return None;
        }
        let affected = row_keys(&entry.rows);
        let before = self.capture_aggregate(&affected);
        self.sets.remove(&set_id);
        let tables = self.diff_tables(&affected, &before);
        Some(ClientEvent::Removed { key, tables })
    }

    fn on_subscription_error(
        &mut self,
        set_id: u32,
        error: String,
    ) -> (Vec<SendOp>, Option<ClientEvent>) {
        let Some(entry) = self.sets.get(&set_id) else {
            return (
                Vec::new(),
                Some(ClientEvent::Rejected {
                    key: format!("set:{set_id}"),
                    tables: Vec::new(),
                    error,
                }),
            );
        };
        let key = entry.key.clone();
        let queries = entry.queries.clone();
        let was_active = entry.active;
        let affected = if was_active {
            row_keys(&entry.rows)
        } else {
            Affected::new()
        };
        let before = self.capture_aggregate(&affected);
        self.sets.remove(&set_id);
        if self.by_key.get(&key) == Some(&set_id) {
            let fallback = self
                .sets
                .iter()
                .filter(|(_, other)| other.key == key && other.active && !other.retiring)
                .map(|(id, _)| *id)
                .max();
            match fallback {
                Some(id) => {
                    self.by_key.insert(key.clone(), id);
                }
                None => {
                    self.by_key.remove(&key);
                }
            }
        }
        let tables = if was_active {
            self.diff_tables(&affected, &before)
        } else {
            Vec::new()
        };
        self.failed.insert(key.clone(), queries);
        (
            Vec::new(),
            Some(ClientEvent::Rejected { key, tables, error }),
        )
    }

    fn on_transaction(&mut self, query_sets: Vec<QuerySetUpdate>) -> ClientEvent {
        let active_ids: HashSet<u32> = query_sets
            .iter()
            .filter(|q| {
                self.sets
                    .get(&q.query_set_id)
                    .map(|entry| entry.active)
                    .unwrap_or(false)
            })
            .map(|q| q.query_set_id)
            .collect();
        let mut affected = Affected::new();
        let mut craft_events: Vec<Row> = Vec::new();
        for q in &query_sets {
            if !active_ids.contains(&q.query_set_id) {
                continue;
            }
            for t in &q.tables {
                if t.table == "craft_event" {
                    if !t.events.is_empty() {
                        craft_events.extend(t.events.iter().cloned());
                    } else {
                        craft_events.extend(t.inserts.iter().cloned());
                    }
                    continue;
                }
                let keys = affected.entry(t.table.clone()).or_default();
                for row in t.deletes.iter().chain(t.inserts.iter()) {
                    if let Some(key) = row_key(&t.table, row) {
                        keys.insert(key);
                    }
                }
            }
        }
        let before = self.capture_aggregate(&affected);
        let seq = self.alloc_seq();
        for q in &query_sets {
            if !active_ids.contains(&q.query_set_id) {
                continue;
            }
            let Some(entry) = self.sets.get_mut(&q.query_set_id) else {
                continue;
            };
            for t in &q.tables {
                if t.table == "craft_event" {
                    continue;
                }
                for row in &t.deletes {
                    if let Some(key) = row_key(&t.table, row) {
                        if let Some(map) = entry.rows.get_mut(&t.table) {
                            map.remove(&key);
                        }
                    }
                }
                if t.inserts.is_empty() {
                    continue;
                }
                let map = entry.rows.entry(t.table.clone()).or_default();
                for row in &t.inserts {
                    if let Some(key) = row_key(&t.table, row) {
                        map.insert(
                            key,
                            OwnedRow {
                                seq,
                                row: row.clone(),
                            },
                        );
                    }
                }
            }
        }
        let mut tables = self.diff_tables(&affected, &before);
        if !craft_events.is_empty() {
            tables.push(TableUpdate {
                table: "craft_event".to_string(),
                inserts: Vec::new(),
                deletes: Vec::new(),
                events: craft_events,
            });
        }
        ClientEvent::Transaction { tables }
    }

    /// True when every desired set is active, applied and has these queries,
    /// and no other set is still active.
    pub fn all_desired_applied(&self, desired: &BTreeMap<String, Vec<String>>) -> bool {
        for (key, queries) in desired {
            if self.failed.get(key) == Some(queries) {
                continue;
            }
            let Some(&set_id) = self.by_key.get(key) else {
                return false;
            };
            let Some(entry) = self.sets.get(&set_id) else {
                return false;
            };
            if !(entry.active && entry.applied && !entry.retiring && entry.queries == *queries) {
                return false;
            }
        }
        self.sets
            .iter()
            .all(|(set_id, entry)| !entry.active || self.by_key.get(&entry.key) == Some(set_id))
    }

    pub fn key_for_set(&self, set_id: u32) -> Option<&str> {
        self.sets.get(&set_id).map(|entry| entry.key.as_str())
    }

    pub fn full_tables(&self) -> Vec<TableUpdate> {
        let mut keys: BTreeMap<String, BTreeSet<RowKey>> = BTreeMap::new();
        for entry in self.sets.values().filter(|entry| entry.active) {
            for (table, rows) in &entry.rows {
                let keys = keys.entry(table.clone()).or_default();
                for key in rows.keys() {
                    keys.insert(*key);
                }
            }
        }
        let mut out = Vec::with_capacity(keys.len());
        for (table, keys) in keys {
            let mut rows = Vec::with_capacity(keys.len());
            for key in keys {
                if let Some(row) = self.aggregate_row(&table, key) {
                    rows.push(row);
                }
            }
            if !rows.is_empty() {
                out.push(TableUpdate {
                    table,
                    inserts: rows,
                    deletes: Vec::new(),
                    events: Vec::new(),
                });
            }
        }
        out
    }

    fn aggregate_row(&self, table: &str, key: RowKey) -> Option<Row> {
        let mut best: Option<(u64, u32, &Row)> = None;
        for (set_id, entry) in &self.sets {
            if !entry.active {
                continue;
            }
            let Some(owned) = entry.rows.get(table).and_then(|map| map.get(&key)) else {
                continue;
            };
            let better = match best {
                None => true,
                Some((seq, sid, _)) => owned.seq > seq || (owned.seq == seq && *set_id < sid),
            };
            if better {
                best = Some((owned.seq, *set_id, &owned.row));
            }
        }
        best.map(|(_, _, row)| row.clone())
    }

    fn capture_aggregate(&self, keys: &Affected) -> HashMap<String, HashMap<RowKey, Option<Row>>> {
        let mut out = HashMap::with_capacity(keys.len());
        for (table, keys) in keys {
            let mut rows = HashMap::with_capacity(keys.len());
            for key in keys {
                rows.insert(*key, self.aggregate_row(table, *key));
            }
            out.insert(table.clone(), rows);
        }
        out
    }

    fn diff_tables(
        &self,
        keys: &Affected,
        before: &HashMap<String, HashMap<RowKey, Option<Row>>>,
    ) -> Vec<TableUpdate> {
        #[derive(Default)]
        struct Diff {
            inserts: Vec<(RowKey, Row)>,
            deletes: Vec<(RowKey, Row)>,
        }
        let mut by_table: BTreeMap<String, Diff> = BTreeMap::new();
        for (table, keys) in keys {
            for key in keys {
                let old = before
                    .get(table)
                    .and_then(|rows| rows.get(key))
                    .cloned()
                    .flatten();
                let new = self.aggregate_row(table, *key);
                if old == new {
                    continue;
                }
                let diff = by_table.entry(table.clone()).or_default();
                if let Some(row) = &new {
                    diff.inserts.push((*key, row.clone()));
                } else if let Some(row) = &old {
                    diff.deletes.push((*key, row.clone()));
                }
            }
        }
        by_table
            .into_iter()
            .map(|(table, mut diff)| {
                diff.inserts.sort_by_key(|a| a.0);
                diff.deletes.sort_by_key(|a| a.0);
                TableUpdate {
                    table,
                    inserts: diff.inserts.into_iter().map(|(_, row)| row).collect(),
                    deletes: diff.deletes.into_iter().map(|(_, row)| row).collect(),
                    events: Vec::new(),
                }
            })
            .collect()
    }
}

fn rows_to_maps(tables: Vec<TableRows>) -> HashMap<String, HashMap<RowKey, Row>> {
    let mut out: HashMap<String, HashMap<RowKey, Row>> = HashMap::new();
    for table_rows in tables {
        if table_rows.table == "craft_event" {
            continue;
        }
        let mut rows = HashMap::new();
        for row in table_rows.rows {
            if let Some(key) = row_key(&table_rows.table, &row) {
                rows.insert(key, row);
            }
        }
        if !rows.is_empty() {
            out.entry(table_rows.table).or_default().extend(rows);
        }
    }
    out
}

fn version_rows(
    rows: HashMap<String, HashMap<RowKey, Row>>,
    seq: u64,
) -> HashMap<String, HashMap<RowKey, OwnedRow>> {
    rows.into_iter()
        .map(|(table, map)| {
            let owned = map
                .into_iter()
                .map(|(key, row)| (key, OwnedRow { seq, row }))
                .collect();
            (table, owned)
        })
        .collect()
}

fn row_keys(rows: &HashMap<String, HashMap<RowKey, OwnedRow>>) -> Affected {
    let mut out = Affected::new();
    extend_affected(&mut out, rows);
    out
}

fn extend_affected(out: &mut Affected, rows: &HashMap<String, HashMap<RowKey, OwnedRow>>) {
    for (table, map) in rows {
        let keys = out.entry(table.clone()).or_default();
        for key in map.keys() {
            keys.insert(*key);
        }
    }
}

fn row_key(table: &str, row: &Row) -> Option<RowKey> {
    match table {
        "user_region_state" => identity_bytes(row.get("identity")).map(RowKey::Identity),
        "player_action_state" => to_u64(row.get("auto_id")).map(RowKey::Number),
        "placeable_growth_timer" => to_u64(row.get("scheduled_id")).map(RowKey::Number),
        _ => to_u64(row.get("entity_id"))
            .or_else(|| to_u64(row.get("id")))
            .map(RowKey::Number)
            .or_else(|| identity_bytes(row.get("identity")).map(RowKey::Identity)),
    }
}

pub struct QueryClient {
    conn: Connection,
    schema: Arc<Schema>,
    state: QueryState,
    stats: Option<Arc<Traffic>>,
    label: String,
    tx_reported: u64,
    last_frame_bytes: u64,
}

impl QueryClient {
    pub fn new(conn: Connection, schema: Arc<Schema>) -> Self {
        let tx_reported = conn.bytes_written;
        QueryClient {
            conn,
            schema,
            state: QueryState::new(),
            stats: None,
            label: String::new(),
            tx_reported,
            last_frame_bytes: 0,
        }
    }

    pub fn set_traffic(&mut self, traffic: Arc<Traffic>, label: String) {
        self.stats = Some(traffic);
        self.label = label;
    }

    pub fn state(&self) -> &QueryState {
        &self.state
    }

    fn record_ops(&self, ops: &[SendOp]) {
        let Some(stats) = &self.stats else {
            return;
        };
        let recs: Vec<OpRecord> = ops
            .iter()
            .map(|op| match op {
                SendOp::Subscribe {
                    set_id, queries, ..
                } => OpRecord {
                    subscribe: true,
                    key: self
                        .state
                        .key_for_set(*set_id)
                        .unwrap_or("unknown")
                        .to_string(),
                    query_bytes: queries.iter().map(|q| q.len() as u64).sum(),
                },
                SendOp::Unsubscribe { set_id, .. } => OpRecord {
                    subscribe: false,
                    key: self
                        .state
                        .key_for_set(*set_id)
                        .unwrap_or("unknown")
                        .to_string(),
                    query_bytes: 0,
                },
            })
            .collect();
        stats.record_ops(&self.label, &recs);
    }

    fn sync_tx(&mut self) {
        let total = self.conn.bytes_written;
        let delta = total.saturating_sub(self.tx_reported);
        self.tx_reported = total;
        let Some(stats) = &self.stats else {
            return;
        };
        if delta > 0 {
            stats.record_tx(&self.label, delta);
        }
    }

    pub async fn reconcile(
        &mut self,
        desired: &BTreeMap<String, Vec<String>>,
    ) -> Result<usize, String> {
        let ops = self.state.reconcile(desired);
        self.record_ops(&ops);
        let mut subscribed = 0;
        for op in ops {
            match op {
                SendOp::Subscribe {
                    request_id,
                    set_id,
                    queries,
                } => {
                    self.conn.subscribe(request_id, set_id, &queries).await?;
                    subscribed += 1;
                }
                SendOp::Unsubscribe { request_id, set_id } => {
                    self.conn.unsubscribe(request_id, set_id).await?;
                }
            }
        }
        self.sync_tx();
        Ok(subscribed)
    }

    pub async fn read_message(&mut self) -> Result<ServerMessage, String> {
        let res = self.conn.next_message(&self.schema).await;
        self.last_frame_bytes = self.conn.last_frame_bytes() as u64;
        self.sync_tx();
        res
    }

    pub fn handle_message(
        &mut self,
        msg: ServerMessage,
    ) -> Result<(Vec<SendOp>, Option<ClientEvent>), String> {
        if let Some(stats) = &self.stats {
            let (kind, sets) = classify_rx(&msg, &self.state);
            stats.record_rx(&self.label, kind, self.last_frame_bytes, &sets);
        }
        self.state.on_message(msg)
    }

    pub async fn send_ops(&mut self, ops: Vec<SendOp>) -> Result<(), String> {
        self.record_ops(&ops);
        for op in ops {
            match op {
                SendOp::Subscribe {
                    request_id,
                    set_id,
                    queries,
                } => self.conn.subscribe(request_id, set_id, &queries).await?,
                SendOp::Unsubscribe { request_id, set_id } => {
                    self.conn.unsubscribe(request_id, set_id).await?
                }
            }
        }
        self.sync_tx();
        Ok(())
    }

    pub async fn ping(&mut self) -> Result<(), String> {
        let res = self.conn.ping().await;
        self.sync_tx();
        res
    }

    pub fn ping_ms(&self) -> i64 {
        self.conn.ping_ms()
    }

    pub async fn close(&mut self) {
        self.conn.close().await;
    }

    pub fn bytes_read(&self) -> u64 {
        self.conn.bytes_read
    }
}

fn classify_rx(msg: &ServerMessage, state: &QueryState) -> (&'static str, Vec<SetRecord>) {
    let key_for = |set_id: u32| {
        state
            .key_for_set(set_id)
            .map(str::to_string)
            .unwrap_or_else(|| format!("unknown:{set_id}"))
    };
    match msg {
        ServerMessage::InitialConnection { .. } => ("initial", Vec::new()),
        ServerMessage::SubscribeApplied {
            query_set_id, rows, ..
        } => {
            let tables: Vec<TableRecord> = rows
                .iter()
                .map(|t| TableRecord {
                    table: t.table.clone(),
                    bytes: t.wire_bytes as u64,
                    snapshot_rows: t.rows.len() as u64,
                    ..Default::default()
                })
                .collect();
            let bytes = tables.iter().map(|t| t.bytes).sum();
            (
                "applied",
                vec![SetRecord {
                    key: key_for(*query_set_id),
                    bytes,
                    tables,
                }],
            )
        }
        ServerMessage::UnsubscribeApplied {
            query_set_id, rows, ..
        } => {
            let tables: Vec<TableRecord> = rows
                .iter()
                .flatten()
                .map(|t| TableRecord {
                    table: t.table.clone(),
                    bytes: t.wire_bytes as u64,
                    snapshot_rows: t.rows.len() as u64,
                    ..Default::default()
                })
                .collect();
            let bytes = tables.iter().map(|t| t.bytes).sum();
            (
                "unsubscribe_applied",
                vec![SetRecord {
                    key: key_for(*query_set_id),
                    bytes,
                    tables,
                }],
            )
        }
        ServerMessage::SubscriptionError { query_set_id, .. } => (
            "error",
            vec![SetRecord {
                key: key_for(*query_set_id),
                ..Default::default()
            }],
        ),
        ServerMessage::TransactionUpdate { query_sets } => {
            let sets = query_sets
                .iter()
                .map(|qs| SetRecord {
                    key: key_for(qs.query_set_id),
                    bytes: qs.wire_bytes as u64,
                    tables: qs.tables.iter().map(table_record).collect(),
                })
                .collect();
            ("transaction", sets)
        }
        ServerMessage::Other(255) => ("pong", Vec::new()),
        ServerMessage::Other(_) => ("other", Vec::new()),
    }
}

fn table_record(t: &ProtoTableUpdate) -> TableRecord {
    TableRecord {
        table: t.table.clone(),
        bytes: t.wire_bytes as u64,
        snapshot_rows: 0,
        inserts: t.inserts.len() as u64,
        deletes: t.deletes.len() as u64,
        events: t.events.len() as u64,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::protocol::TableUpdate as ProtoTableUpdate;
    use crate::value::Val;
    use std::collections::HashMap as Map;

    fn obj(pairs: &[(&str, Val)]) -> Row {
        let mut map = Map::new();
        for (key, value) in pairs {
            map.insert(std::sync::Arc::from(*key), value.clone());
        }
        Row::new(Val::Object(map))
    }

    fn row(table: &str, id: u64, v: u64) -> Row {
        match table {
            "player_action_state" => obj(&[
                ("auto_id", Val::UInt(id)),
                ("entity_id", Val::UInt(1)),
                ("v", Val::UInt(v)),
            ]),
            "user_region_state" => obj(&[
                ("identity", Val::Str(format!("0x{:064x}", id))),
                ("region_id", Val::UInt(v)),
            ]),
            _ => obj(&[("entity_id", Val::UInt(id)), ("v", Val::UInt(v))]),
        }
    }

    fn applied(id: u32, rows: Vec<(&str, Vec<Row>)>) -> ServerMessage {
        ServerMessage::SubscribeApplied {
            request_id: id,
            query_set_id: id,
            rows: rows
                .into_iter()
                .map(|(table, rows)| TableRows {
                    table: table.to_string(),
                    rows,
                    wire_bytes: 0,
                })
                .collect(),
        }
    }

    fn unsubscribe_applied(id: u32) -> ServerMessage {
        ServerMessage::UnsubscribeApplied {
            request_id: 99,
            query_set_id: id,
            rows: None,
        }
    }

    fn tx(sets: Vec<(u32, Vec<(&str, Vec<Row>, Vec<Row>)>)>) -> ServerMessage {
        ServerMessage::TransactionUpdate {
            query_sets: sets
                .into_iter()
                .map(|(id, tables)| QuerySetUpdate {
                    query_set_id: id,
                    tables: tables
                        .into_iter()
                        .map(|(table, inserts, deletes)| ProtoTableUpdate {
                            table: table.to_string(),
                            inserts,
                            deletes,
                            events: Vec::new(),
                            wire_bytes: 0,
                        })
                        .collect(),
                    wire_bytes: 0,
                })
                .collect(),
        }
    }

    fn event_tx(set_id: u32, table: &str, events: Vec<Row>) -> ServerMessage {
        ServerMessage::TransactionUpdate {
            query_sets: vec![QuerySetUpdate {
                query_set_id: set_id,
                tables: vec![ProtoTableUpdate {
                    table: table.to_string(),
                    inserts: Vec::new(),
                    deletes: Vec::new(),
                    events,
                    wire_bytes: 0,
                }],
                wire_bytes: 0,
            }],
        }
    }

    fn desired(items: &[(&str, &str)]) -> BTreeMap<String, Vec<String>> {
        items
            .iter()
            .map(|(key, query)| ((*key).to_string(), vec![(*query).to_string()]))
            .collect()
    }

    fn subscribe_ids(ops: &[SendOp]) -> Vec<u32> {
        ops.iter()
            .filter_map(|op| match op {
                SendOp::Subscribe { set_id, .. } => Some(*set_id),
                _ => None,
            })
            .collect()
    }

    fn unsubscribe_ids(ops: &[SendOp]) -> Vec<u32> {
        ops.iter()
            .filter_map(|op| match op {
                SendOp::Unsubscribe { set_id, .. } => Some(*set_id),
                _ => None,
            })
            .collect()
    }

    fn table<'a>(tables: &'a [TableUpdate], name: &str) -> Option<&'a TableUpdate> {
        tables.iter().find(|t| t.table == name)
    }

    fn ids(rows: &[Row]) -> Vec<u64> {
        rows.iter()
            .map(|row| {
                to_u64(row.get("entity_id"))
                    .or_else(|| to_u64(row.get("auto_id")))
                    .unwrap_or(0)
            })
            .collect()
    }

    fn value_of(row: &Row) -> u64 {
        to_u64(row.get("v")).unwrap_or(0)
    }

    #[test]
    fn subscribe_applied_merges_row_lists_for_same_table() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("a", "qa")])));
        let (_, event) = st
            .on_message(applied(
                ids_set[0],
                vec![("t", vec![row("t", 1, 10)]), ("t", vec![row("t", 2, 20)])],
            ))
            .unwrap();
        let tables = match event {
            Some(ClientEvent::Applied { tables, .. }) => tables,
            other => panic!("unexpected event: {other:?}"),
        };
        assert_eq!(ids(&table(&tables, "t").unwrap().inserts), vec![1, 2]);
    }

    #[test]
    fn reconcile_adds_replaces_and_removes() {
        let mut st = QueryState::new();
        let ops = st.reconcile(&desired(&[("a", "SELECT a"), ("b", "SELECT b")]));
        let sets = subscribe_ids(&ops);
        assert_eq!(sets, vec![1, 2]);
        st.on_message(applied(sets[0], vec![("t", vec![row("t", 1, 10)])]))
            .unwrap();
        st.on_message(applied(sets[1], vec![("t", vec![row("t", 2, 20)])]))
            .unwrap();

        // Change a's query and drop b. Old a stays active until new a applies.
        let ops = st.reconcile(&desired(&[("a", "SELECT a2")]));
        let new_sets = subscribe_ids(&ops);
        assert_eq!(new_sets.len(), 1);
        let new_a = new_sets[0];
        assert!(unsubscribe_ids(&ops).contains(&2));
        assert!(!unsubscribe_ids(&ops).contains(&sets[0]));
        let old = desired(&[("a", "SELECT a2")]);
        assert!(!st.all_desired_applied(&old));

        // Dropping b removes its row while old a remains active.
        let (_, event) = st.on_message(unsubscribe_applied(2)).unwrap();
        match event {
            Some(ClientEvent::Removed { key, tables }) => {
                assert_eq!(key, "b");
                assert_eq!(ids(&table(&tables, "t").unwrap().deletes), vec![2]);
            }
            other => panic!("unexpected event: {other:?}"),
        }

        let (ops, event) = st
            .on_message(applied(new_a, vec![("t", vec![row("t", 1, 11)])]))
            .unwrap();
        assert!(unsubscribe_ids(&ops).contains(&sets[0]));
        match event {
            Some(ClientEvent::Applied { key, tables }) => {
                assert_eq!(key, "a");
                let ins = table(&tables, "t").unwrap();
                assert_eq!(ids(&ins.inserts), vec![1]);
                assert_eq!(value_of(&ins.inserts[0]), 11);
            }
            other => panic!("unexpected event: {other:?}"),
        }
        assert!(st.all_desired_applied(&old));

        let (_, removed) = st.on_message(unsubscribe_applied(sets[0])).unwrap();
        assert!(removed.is_none());
        assert_eq!(st.state_full_ids(), vec![1]);
    }

    impl QueryState {
        fn state_full_ids(&self) -> Vec<u64> {
            self.full_tables()
                .iter()
                .flat_map(|t| ids(&t.inserts))
                .collect()
        }
    }

    #[test]
    fn overlapping_rows_survive_removal_and_transactions_merge() {
        let mut st = QueryState::new();
        let desired_map = desired(&[("a", "qa"), ("b", "qb"), ("c", "qc")]);
        let ids_set = subscribe_ids(&st.reconcile(&desired_map));
        // a and b share (t, entity 1); c has entity 2.
        st.on_message(applied(ids_set[0], vec![("t", vec![row("t", 1, 10)])]))
            .unwrap();
        st.on_message(applied(ids_set[1], vec![("t", vec![row("t", 1, 10)])]))
            .unwrap();
        st.on_message(applied(ids_set[2], vec![("t", vec![row("t", 2, 20)])]))
            .unwrap();

        // Transaction updating a and deleting from b: one merged insert,
        // no delete because a still owns the row.
        let (_, event) = st
            .on_message(tx(vec![
                (
                    ids_set[0],
                    vec![("t", vec![row("t", 1, 11)], vec![row("t", 1, 10)])],
                ),
                (ids_set[1], vec![("t", vec![], vec![row("t", 1, 10)])]),
            ]))
            .unwrap();
        let tables = match event {
            Some(ClientEvent::Transaction { tables }) => tables,
            other => panic!("unexpected event: {other:?}"),
        };
        let t = table(&tables, "t").unwrap();
        assert_eq!(ids(&t.inserts), vec![1]);
        assert_eq!(value_of(&t.inserts[0]), 11);
        assert!(t.deletes.is_empty());

        // Now only a owns entity 1. Remove a -> entity 1 is deleted.
        let ops = st.reconcile(&desired(&[("b", "qb"), ("c", "qc")]));
        assert_eq!(unsubscribe_ids(&ops), vec![ids_set[0]]);
        let (_, event) = st.on_message(unsubscribe_applied(ids_set[0])).unwrap();
        let tables = match event {
            Some(ClientEvent::Removed { key, tables }) => {
                assert_eq!(key, "a");
                tables
            }
            other => panic!("unexpected event: {other:?}"),
        };
        let t = table(&tables, "t").unwrap();
        assert_eq!(ids(&t.deletes), vec![1]);
        assert_eq!(st.state_full_ids(), vec![2]);
    }

    #[test]
    fn removed_set_deletes_only_rows_no_other_set_owns() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("a", "qa"), ("b", "qb")])));
        st.on_message(applied(
            ids_set[0],
            vec![("t", vec![row("t", 1, 10), row("t", 2, 20)])],
        ))
        .unwrap();
        st.on_message(applied(
            ids_set[1],
            vec![("t", vec![row("t", 1, 10), row("t", 3, 30)])],
        ))
        .unwrap();
        let ops = st.reconcile(&desired(&[("b", "qb")]));
        let unsub = unsubscribe_ids(&ops)[0];
        assert_eq!(unsub, ids_set[0]);
        let (_, event) = st.on_message(unsubscribe_applied(unsub)).unwrap();
        let tables = match event {
            Some(ClientEvent::Removed { tables, .. }) => tables,
            other => panic!("unexpected event: {other:?}"),
        };
        let t = table(&tables, "t").unwrap();
        assert_eq!(ids(&t.deletes), vec![2]);
        let mut full = st.state_full_ids();
        full.sort_unstable();
        assert_eq!(full, vec![1, 3]);
    }

    #[test]
    fn events_are_forwarded_once_and_not_cached() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("a", "qa")])));
        // Snapshot rows for the event table are ignored in the cache.
        st.on_message(applied(
            ids_set[0],
            vec![("craft_event", vec![row("craft_event", 1, 99)])],
        ))
        .unwrap();
        let event_row = row("craft_event", 1, 42);
        let (_, event) = st
            .on_message(event_tx(ids_set[0], "craft_event", vec![event_row]))
            .unwrap();
        let tables = match event {
            Some(ClientEvent::Transaction { tables }) => tables,
            other => panic!("unexpected event: {other:?}"),
        };
        let t = table(&tables, "craft_event").unwrap();
        assert_eq!(t.events.len(), 1);
        assert_eq!(value_of(&t.events[0]), 42);
        assert!(t.inserts.is_empty());
        assert!(st.full_tables().is_empty());
    }

    #[test]
    fn latest_updated_row_wins_when_sets_overlap() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("a", "qa"), ("b", "qb")])));
        // b (higher set id) has the latest row after its applied event.
        st.on_message(applied(ids_set[0], vec![("t", vec![row("t", 1, 10)])]))
            .unwrap();
        st.on_message(applied(ids_set[1], vec![("t", vec![row("t", 1, 20)])]))
            .unwrap();
        let full = st.full_tables();
        assert_eq!(value_of(&full[0].inserts[0]), 20);

        // Updating only set a must still surface the new value.
        let (_, event) = st
            .on_message(tx(vec![(
                ids_set[0],
                vec![("t", vec![row("t", 1, 30)], vec![row("t", 1, 10)])],
            )]))
            .unwrap();
        let tables = match event {
            Some(ClientEvent::Transaction { tables }) => tables,
            other => panic!("unexpected event: {other:?}"),
        };
        assert_eq!(value_of(&tables[0].inserts[0]), 30);
        assert_eq!(value_of(&st.full_tables()[0].inserts[0]), 30);
    }

    #[test]
    fn pending_replace_waits_for_apply_before_next_reconcile() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("a", "qa")])));
        st.on_message(applied(ids_set[0], vec![("t", vec![row("t", 1, 1)])]))
            .unwrap();
        let first = st.reconcile(&desired(&[("a", "qa1")]));
        assert_eq!(subscribe_ids(&first).len(), 1);
        // Desired changes again while the replacement is still pending.
        let ops = st.reconcile(&desired(&[("a", "qa2")]));
        assert!(ops.is_empty());
        let new_id = subscribe_ids(&first)[0];
        st.on_message(applied(new_id, vec![("t", vec![row("t", 1, 2)])]))
            .unwrap();
        // After apply, reconcile replaces with the latest desired query.
        let ops = st.reconcile(&desired(&[("a", "qa2")]));
        let final_id = subscribe_ids(&ops)[0];
        assert_eq!(ops.len(), 1);
        st.on_message(applied(final_id, vec![("t", vec![row("t", 1, 3)])]))
            .unwrap();
        assert!(st.all_desired_applied(&desired(&[("a", "qa2")])));
        assert_eq!(st.state_full_ids(), vec![1]);
    }

    #[test]
    fn global_style_keys_can_be_cached_and_removed() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[
            ("translations", "SELECT * FROM translation_corrections"),
            (
                "region:0x01",
                "SELECT * FROM user_region_state WHERE identity = 0x01",
            ),
        ])));
        st.on_message(applied(
            ids_set[0],
            vec![(
                "translation_corrections",
                vec![obj(&[("id", Val::UInt(7)), ("v", Val::UInt(1))])],
            )],
        ))
        .unwrap();
        st.on_message(applied(
            ids_set[1],
            vec![("user_region_state", vec![row("user_region_state", 1, 18)])],
        ))
        .unwrap();
        let full = st.full_tables();
        assert_eq!(full.len(), 2);
        let (_, event) = st
            .on_message(tx(vec![(
                ids_set[0],
                vec![(
                    "translation_corrections",
                    vec![],
                    vec![obj(&[("id", Val::UInt(7)), ("v", Val::UInt(1))])],
                )],
            )]))
            .unwrap();
        let tables = match event {
            Some(ClientEvent::Transaction { tables }) => tables,
            other => panic!("unexpected event: {other:?}"),
        };
        let t = table(&tables, "translation_corrections").unwrap();
        assert_eq!(t.deletes.len(), 1);
        assert_eq!(st.full_tables().len(), 1);
    }

    #[test]
    fn subscription_error_restores_old_set_and_blocks_retry() {
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("a", "q1")])));
        st.on_message(applied(ids_set[0], vec![("t", vec![row("t", 1, 10)])]))
            .unwrap();
        let new_ids = subscribe_ids(&st.reconcile(&desired(&[("a", "q2")])));
        let new_id = new_ids[0];
        let (ops, event) = st
            .on_message(ServerMessage::SubscriptionError {
                request_id: Some(1),
                query_set_id: new_id,
                error: "bad query".into(),
            })
            .unwrap();
        assert!(ops.is_empty());
        match event {
            Some(ClientEvent::Rejected { key, error, .. }) => {
                assert_eq!(key, "a");
                assert!(error.contains("bad query"));
            }
            other => panic!("unexpected event: {other:?}"),
        }
        // The old set is still active and serves its row.
        assert_eq!(st.state_full_ids(), vec![1]);

        // The same rejected query is not sent again.
        let a2 = desired(&[("a", "q2")]);
        assert!(st.reconcile(&a2).is_empty());
        assert!(st.all_desired_applied(&a2));

        // A different query retries.
        let ops = st.reconcile(&desired(&[("a", "q3")]));
        assert_eq!(subscribe_ids(&ops).len(), 1);

        // A rejected set with no fallback also stops retrying.
        let mut st = QueryState::new();
        let ids_set = subscribe_ids(&st.reconcile(&desired(&[("b", "q1")])));
        let (_, event) = st
            .on_message(ServerMessage::SubscriptionError {
                request_id: Some(1),
                query_set_id: ids_set[0],
                error: "nope".into(),
            })
            .unwrap();
        assert!(matches!(event, Some(ClientEvent::Rejected { .. })));
        assert!(st.reconcile(&desired(&[("b", "q1")])).is_empty());
        assert!(st.all_desired_applied(&desired(&[("b", "q1")])));
    }

    #[test]
    fn all_desired_applied_tracks_initial_sets() {
        let mut st = QueryState::new();
        let desired_map = desired(&[("a", "qa"), ("b", "qb")]);
        let ids_set = subscribe_ids(&st.reconcile(&desired_map));
        assert!(!st.all_desired_applied(&desired_map));
        st.on_message(applied(ids_set[0], vec![])).unwrap();
        assert!(!st.all_desired_applied(&desired_map));
        st.on_message(applied(ids_set[1], vec![])).unwrap();
        assert!(st.all_desired_applied(&desired_map));
    }
}
