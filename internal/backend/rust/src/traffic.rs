//! Relay traffic accounting used by the opt-in live measurement test.

use std::collections::BTreeMap;
use std::sync::Mutex;

#[derive(Default, Clone)]
pub struct TableRecord {
    pub table: String,
    pub bytes: u64,
    pub snapshot_rows: u64,
    pub inserts: u64,
    pub deletes: u64,
    pub events: u64,
}

#[derive(Default, Clone)]
pub struct SetRecord {
    pub key: String,
    pub bytes: u64,
    pub tables: Vec<TableRecord>,
}

#[derive(Default, Clone)]
pub struct OpRecord {
    pub subscribe: bool,
    pub key: String,
    pub query_bytes: u64,
}

#[derive(Default, Clone)]
struct TableStats {
    bytes: u64,
    snapshot_rows: u64,
    inserts: u64,
    deletes: u64,
    events: u64,
}

#[derive(Default, Clone)]
struct KeyStats {
    rx_bytes: u64,
    frames: u64,
    subscribe_msgs: u64,
    unsubscribe_msgs: u64,
    query_bytes: u64,
}

#[derive(Default, Clone)]
pub struct ConnStats {
    pub rx_bytes: u64,
    pub tx_bytes: u64,
    pub rx_frames: u64,
    pub messages: BTreeMap<String, u64>,
    pub subscribe_msgs: u64,
    pub unsubscribe_msgs: u64,
    pub query_bytes: u64,
}

#[derive(Default)]
struct Inner {
    conns: BTreeMap<String, ConnStats>,
    keys: BTreeMap<String, BTreeMap<String, KeyStats>>,
    tables: BTreeMap<String, BTreeMap<String, TableStats>>,
    overhead: BTreeMap<String, u64>,
}

#[derive(Default)]
pub struct Traffic {
    inner: Mutex<Inner>,
}

impl Traffic {
    pub fn record_rx(&self, conn: &str, kind: &str, frame_bytes: u64, sets: &[SetRecord]) {
        let mut inner = self.inner.lock().unwrap();
        let stats = inner.conns.entry(conn.to_string()).or_default();
        stats.rx_bytes += frame_bytes;
        stats.rx_frames += 1;
        *stats.messages.entry(kind.to_string()).or_default() += 1;
        let mut attributed = 0u64;
        for set in sets {
            attributed = attributed.saturating_add(set.bytes);
            let key = inner
                .keys
                .entry(conn.to_string())
                .or_default()
                .entry(set.key.clone())
                .or_default();
            key.rx_bytes += set.bytes;
            key.frames += 1;
            for table in &set.tables {
                let t = inner
                    .tables
                    .entry(conn.to_string())
                    .or_default()
                    .entry(table.table.clone())
                    .or_default();
                t.bytes += table.bytes;
                t.snapshot_rows += table.snapshot_rows;
                t.inserts += table.inserts;
                t.deletes += table.deletes;
                t.events += table.events;
            }
        }
        if frame_bytes > attributed {
            *inner.overhead.entry(conn.to_string()).or_default() += frame_bytes - attributed;
        }
    }

    pub fn record_tx(&self, conn: &str, bytes: u64) {
        self.inner
            .lock()
            .unwrap()
            .conns
            .entry(conn.to_string())
            .or_default()
            .tx_bytes += bytes;
    }

    pub fn record_ops(&self, conn: &str, ops: &[OpRecord]) {
        let mut inner = self.inner.lock().unwrap();
        let Inner { conns, keys, .. } = &mut *inner;
        let stats = conns.entry(conn.to_string()).or_default();
        let keys = keys.entry(conn.to_string()).or_default();
        for op in ops {
            let key = keys.entry(op.key.clone()).or_default();
            if op.subscribe {
                stats.subscribe_msgs += 1;
                key.subscribe_msgs += 1;
                let n = op.query_bytes;
                stats.query_bytes += n;
                key.query_bytes += n;
            } else {
                stats.unsubscribe_msgs += 1;
                key.unsubscribe_msgs += 1;
            }
        }
    }

    #[allow(dead_code)]
    pub fn reset(&self) {
        *self.inner.lock().unwrap() = Inner::default();
    }

    #[allow(dead_code)]
    pub fn totals(&self) -> (u64, u64) {
        let inner = self.inner.lock().unwrap();
        let mut rx = 0;
        let mut tx = 0;
        for c in inner.conns.values() {
            rx += c.rx_bytes;
            tx += c.tx_bytes;
        }
        (rx, tx)
    }

    #[allow(dead_code)]
    pub fn report(&self) -> String {
        let inner = self.inner.lock().unwrap();
        let mut out = String::new();
        let (mut total_rx, mut total_tx) = (0u64, 0u64);
        for (conn, c) in &inner.conns {
            total_rx += c.rx_bytes;
            total_tx += c.tx_bytes;
            out.push_str(&format!(
                "[{conn}] rx={} tx={} frames={} messages={:?} sub={} unsub={} queryBytes={}\n",
                c.rx_bytes,
                c.tx_bytes,
                c.rx_frames,
                c.messages,
                c.subscribe_msgs,
                c.unsubscribe_msgs,
                c.query_bytes
            ));
            if let Some(keys) = inner.keys.get(conn) {
                let mut rows: Vec<_> = keys.iter().collect();
                rows.sort_by_key(|a| std::cmp::Reverse(a.1.rx_bytes));
                for (key, k) in rows {
                    if k.rx_bytes == 0 && k.subscribe_msgs == 0 && k.unsubscribe_msgs == 0 {
                        continue;
                    }
                    out.push_str(&format!(
                        "  key {key}: rx={} frames={} sub={} unsub={} queryBytes={}\n",
                        k.rx_bytes, k.frames, k.subscribe_msgs, k.unsubscribe_msgs, k.query_bytes
                    ));
                }
            }
            if let Some(tables) = inner.tables.get(conn) {
                let mut rows: Vec<_> = tables.iter().collect();
                rows.sort_by_key(|a| std::cmp::Reverse(a.1.bytes));
                for (table, t) in rows {
                    out.push_str(&format!(
                        "  table {table}: bytes={} snapshotRows={} ins={} del={} ev={}\n",
                        t.bytes, t.snapshot_rows, t.inserts, t.deletes, t.events
                    ));
                }
            }
            if let Some(overhead) = inner.overhead.get(conn) {
                out.push_str(&format!("  frame overhead={overhead}\n"));
            }
        }
        out.push_str(&format!("[total] rx={total_rx} tx={total_tx}\n"));
        out
    }
}
