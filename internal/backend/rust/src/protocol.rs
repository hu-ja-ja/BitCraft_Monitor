//! Minimal SpacetimeDB v2 BSATN WebSocket protocol client.

use crate::bsatn::{decode_row_type, hex_be_from_le, Reader};
use crate::schema::Schema;
use crate::value::Row;
use futures_util::{SinkExt, StreamExt};
use std::time::{Duration, Instant};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::tungstenite::http::HeaderValue;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::{connect_async, MaybeTlsStream, WebSocketStream};

pub const BIN_PROTOCOL: &str = "v2.bsatn.spacetimedb";
pub const RELAY_HOST: &str = "relay.bitcraftsync.app";
pub const GLOBAL_PORT: u16 = 3000;

const DECODE_ERROR_PREFIX: &str = "decode: ";

/// True when a receive error likely came from a stale or mismatched schema.
pub fn is_decode_error(err: &str) -> bool {
    err.starts_with(DECODE_ERROR_PREFIX) || err.contains("unsupported compression tag")
}

fn decode_err(err: impl std::fmt::Display) -> String {
    format!("{DECODE_ERROR_PREFIX}{err}")
}

pub fn subscribe_url(port: u16, db: &str) -> String {
    format!("wss://{RELAY_HOST}:{port}/v1/database/{db}/subscribe?compression=None")
}

#[derive(Debug, Clone, Default)]
pub struct TableRows {
    pub table: String,
    pub rows: Vec<Row>,
    pub wire_bytes: usize,
}

#[derive(Debug, Clone, Default)]
pub struct TableUpdate {
    pub table: String,
    pub inserts: Vec<Row>,
    pub deletes: Vec<Row>,
    pub events: Vec<Row>,
    pub wire_bytes: usize,
}

#[derive(Debug, Clone, Default)]
pub struct QuerySetUpdate {
    pub query_set_id: u32,
    pub tables: Vec<TableUpdate>,
    pub wire_bytes: usize,
}

#[derive(Debug, Clone)]
#[allow(dead_code)]
pub enum ServerMessage {
    InitialConnection {
        identity: String,
        token: String,
    },
    SubscribeApplied {
        request_id: u32,
        query_set_id: u32,
        rows: Vec<TableRows>,
    },
    UnsubscribeApplied {
        request_id: u32,
        query_set_id: u32,
        rows: Option<Vec<TableRows>>,
    },
    SubscriptionError {
        request_id: Option<u32>,
        query_set_id: u32,
        error: String,
    },
    TransactionUpdate {
        query_sets: Vec<QuerySetUpdate>,
    },
    Other(u8),
}

pub struct Connection {
    stream: WebSocketStream<MaybeTlsStream<TcpStream>>,
    pub bytes_read: u64,
    pub bytes_written: u64,
    last_frame_bytes: usize,
    ping_sent: Option<Instant>,
    last_ping_ms: i64,
}

fn put_u32(out: &mut Vec<u8>, v: u32) {
    out.extend_from_slice(&v.to_le_bytes());
}

fn put_str(out: &mut Vec<u8>, s: &str) {
    put_u32(out, s.len() as u32);
    out.extend_from_slice(s.as_bytes());
}

pub fn encode_subscribe(request_id: u32, query_set_id: u32, queries: &[String]) -> Vec<u8> {
    // Client -> server frames are bare BSATN, without the server's
    // compression-tag byte.
    let mut out = vec![0u8]; // ClientMessage::Subscribe
    put_u32(&mut out, request_id);
    put_u32(&mut out, query_set_id);
    put_u32(&mut out, queries.len() as u32);
    for q in queries {
        put_str(&mut out, q);
    }
    out
}

/// UnsubscribeFlags::Default: do not send dropped rows back; the client
/// already owns the rows it drops.
pub const UNSUBSCRIBE_FLAGS_DEFAULT: u8 = 0;

pub fn encode_unsubscribe(request_id: u32, query_set_id: u32) -> Vec<u8> {
    let mut out = vec![1u8]; // ClientMessage::Unsubscribe
    put_u32(&mut out, request_id);
    put_u32(&mut out, query_set_id);
    out.push(UNSUBSCRIBE_FLAGS_DEFAULT);
    out
}

impl Connection {
    pub async fn connect(url: &str, user_agent: &str) -> Result<Self, String> {
        let mut req = url
            .into_client_request()
            .map_err(|e| format!("websocket request: {e}"))?;
        req.headers_mut().insert(
            "Sec-WebSocket-Protocol",
            HeaderValue::from_static(BIN_PROTOCOL),
        );
        req.headers_mut().insert(
            "User-Agent",
            HeaderValue::from_str(user_agent)
                .unwrap_or(HeaderValue::from_static("BitCraft_Monitor")),
        );
        let (stream, _resp) = tokio::time::timeout(Duration::from_secs(20), connect_async(req))
            .await
            .map_err(|_| "websocket connect timed out".to_string())?
            .map_err(|e| format!("websocket connect: {e}"))?;
        Ok(Connection {
            stream,
            bytes_read: 0,
            bytes_written: 0,
            last_frame_bytes: 0,
            ping_sent: None,
            last_ping_ms: 0,
        })
    }

    pub fn last_frame_bytes(&self) -> usize {
        self.last_frame_bytes
    }

    pub async fn send_binary(&mut self, data: Vec<u8>) -> Result<(), String> {
        let len = data.len() as u64;
        self.stream
            .send(Message::Binary(data.into()))
            .await
            .map_err(|e| format!("websocket send: {e}"))?;
        self.bytes_written += len;
        Ok(())
    }

    /// Reads frames until the server greeting arrives and returns its token.
    pub async fn handshake(&mut self) -> Result<(String, String), String> {
        loop {
            match tokio::time::timeout(Duration::from_secs(20), self.stream.next())
                .await
                .map_err(|_| "greeting timed out".to_string())?
            {
                Some(Ok(Message::Binary(data))) => {
                    self.bytes_read += data.len() as u64;
                    let mut r = Reader::new(&data);
                    let compression = r
                        .u8()
                        .map_err(|e| decode_err(format!("greeting compression: {e}")))?;
                    if compression != 0 {
                        return Err(decode_err(format!(
                            "unsupported compression tag {compression}"
                        )));
                    }
                    let msg = decode_message_payload(&mut r, None).map_err(decode_err)?;
                    if let ServerMessage::InitialConnection { identity, token } = msg {
                        return Ok((identity, token));
                    }
                    return Err(format!("unexpected greeting message: {msg:?}"));
                }
                Some(Ok(Message::Ping(payload))) => {
                    let len = payload.len() as u64;
                    self.stream
                        .send(Message::Pong(payload))
                        .await
                        .map_err(|e| format!("websocket pong: {e}"))?;
                    self.bytes_written += len;
                }
                Some(Ok(Message::Pong(_))) | Some(Ok(Message::Text(_))) => continue,
                Some(Ok(Message::Close(_))) => {
                    return Err("connection closed before greeting".to_string())
                }
                Some(Ok(_)) => continue,
                Some(Err(e)) => return Err(format!("websocket read: {e}")),
                None => return Err("connection ended before greeting".to_string()),
            }
        }
    }

    pub async fn subscribe(
        &mut self,
        request_id: u32,
        query_set_id: u32,
        queries: &[String],
    ) -> Result<(), String> {
        self.send_binary(encode_subscribe(request_id, query_set_id, queries))
            .await
    }

    pub async fn unsubscribe(&mut self, request_id: u32, query_set_id: u32) -> Result<(), String> {
        self.send_binary(encode_unsubscribe(request_id, query_set_id))
            .await
    }

    pub async fn next_message(&mut self, schema: &Schema) -> Result<ServerMessage, String> {
        self.last_frame_bytes = 0;
        loop {
            match self.stream.next().await {
                Some(Ok(Message::Binary(data))) => {
                    self.bytes_read += data.len() as u64;
                    self.last_frame_bytes = data.len();
                    let mut r = Reader::new(&data);
                    let compression = r
                        .u8()
                        .map_err(|e| decode_err(format!("frame compression: {e}")))?;
                    if compression != 0 {
                        return Err(decode_err(format!(
                            "unsupported compression tag {compression}"
                        )));
                    }
                    return decode_message_payload(&mut r, Some(schema)).map_err(decode_err);
                }
                Some(Ok(Message::Ping(payload))) => {
                    let len = payload.len() as u64;
                    self.stream
                        .send(Message::Pong(payload))
                        .await
                        .map_err(|e| format!("websocket pong: {e}"))?;
                    self.bytes_written += len;
                }
                Some(Ok(Message::Pong(_))) => {
                    self.record_pong();
                    return Ok(ServerMessage::Other(255));
                }
                Some(Ok(Message::Text(_))) => continue,
                Some(Ok(Message::Close(frame))) => {
                    return Err(format!("websocket closed: {frame:?}"));
                }
                Some(Ok(_)) => continue,
                Some(Err(e)) => return Err(format!("websocket read: {e}")),
                None => return Err("websocket ended".to_string()),
            }
        }
    }

    pub async fn close(&mut self) {
        let _ = self.stream.close(None).await;
    }

    pub async fn ping(&mut self) -> Result<(), String> {
        if self.ping_sent.is_none() {
            self.ping_sent = Some(Instant::now());
        }
        self.stream
            .send(Message::Ping(Vec::new().into()))
            .await
            .map_err(|e| format!("websocket ping: {e}"))
    }

    fn record_pong(&mut self) {
        if let Some(sent) = self.ping_sent.take() {
            let ms = sent.elapsed().as_millis() as i64;
            self.last_ping_ms = ms.max(1);
        }
    }

    pub fn ping_ms(&self) -> i64 {
        self.last_ping_ms
    }
}

fn decode_message_payload(
    r: &mut Reader,
    schema: Option<&Schema>,
) -> Result<ServerMessage, String> {
    let tag = r.u8().map_err(|e| format!("message tag: {e}"))?;
    match tag {
        0 => {
            let id_bytes = r.take(32)?;
            let identity = hex_be_from_le(id_bytes);
            r.take(16)?; // ConnectionId
            let token = r.string()?;
            Ok(ServerMessage::InitialConnection { identity, token })
        }
        1 => {
            let request_id = r.u32()?;
            let query_set_id = r.u32()?;
            let rows = decode_query_rows(r, schema.ok_or("no schema for rows")?)?;
            Ok(ServerMessage::SubscribeApplied {
                request_id,
                query_set_id,
                rows,
            })
        }
        2 => {
            let request_id = r.u32()?;
            let query_set_id = r.u32()?;
            let present = r.u8()?;
            let rows = match present {
                0 => Some(decode_query_rows(r, schema.ok_or("no schema for rows")?)?),
                1 => None,
                other => return Err(format!("bad option tag {other}")),
            };
            Ok(ServerMessage::UnsubscribeApplied {
                request_id,
                query_set_id,
                rows,
            })
        }
        3 => {
            let present = r.u8()?;
            let request_id = match present {
                0 => Some(r.u32()?),
                1 => None,
                other => return Err(format!("bad option tag {other}")),
            };
            let query_set_id = r.u32()?;
            let error = r.string()?;
            Ok(ServerMessage::SubscriptionError {
                request_id,
                query_set_id,
                error,
            })
        }
        4 => {
            let schema = schema.ok_or("no schema for transaction update")?;
            let n = r.u32()? as usize;
            let mut query_sets = Vec::with_capacity(n);
            for _ in 0..n {
                let qs_start = r.pos();
                let query_set_id = r.u32()?;
                let tn = r.u32()? as usize;
                let mut tables = Vec::with_capacity(tn);
                for _ in 0..tn {
                    let table_start = r.pos();
                    let table = r.string()?;
                    let rn = r.u32()? as usize;
                    let mut tu = TableUpdate {
                        table: table.clone(),
                        ..Default::default()
                    };
                    for _ in 0..rn {
                        let kind = r.u8()?;
                        match kind {
                            0 => {
                                tu.inserts.extend(decode_row_list(r, schema, &table)?);
                                tu.deletes.extend(decode_row_list(r, schema, &table)?);
                            }
                            1 => {
                                tu.events.extend(decode_row_list(r, schema, &table)?);
                            }
                            other => return Err(format!("unknown TableUpdateRows tag {other}")),
                        }
                    }
                    tu.wire_bytes = r.pos() - table_start;
                    tables.push(tu);
                }
                query_sets.push(QuerySetUpdate {
                    query_set_id,
                    tables,
                    wire_bytes: r.pos() - qs_start,
                });
            }
            Ok(ServerMessage::TransactionUpdate { query_sets })
        }
        other => Ok(ServerMessage::Other(other)),
    }
}

fn decode_query_rows(r: &mut Reader, schema: &Schema) -> Result<Vec<TableRows>, String> {
    let n = r.u32()? as usize;
    let mut out = Vec::with_capacity(n);
    for _ in 0..n {
        let start = r.pos();
        let table = r.string()?;
        let rows = decode_row_list(r, schema, &table)?;
        let wire_bytes = r.pos() - start;
        out.push(TableRows {
            table,
            rows,
            wire_bytes,
        });
    }
    Ok(out)
}

fn decode_row_list(r: &mut Reader, schema: &Schema, table: &str) -> Result<Vec<Row>, String> {
    let Some(ty) = schema.table_type(table) else {
        return Err(format!("unknown table {table}"));
    };
    match r.u8()? {
        0 => {
            let size = r.u16()? as usize;
            if size == 0 {
                return Err("row list fixed size 0".to_string());
            }
            let bytes = r.bytes()?;
            if bytes.len() % size != 0 {
                return Err("row list fixed size overrun".to_string());
            }
            let mut out = Vec::with_capacity(bytes.len() / size);
            for chunk in bytes.chunks_exact(size) {
                out.push(decode_row_type(schema, ty, chunk)?);
            }
            Ok(out)
        }
        1 => {
            let n = r.u32()? as usize;
            let mut offsets = Vec::with_capacity(n);
            for _ in 0..n {
                offsets.push(r.u64()? as usize);
            }
            let bytes = r.bytes()?;
            let mut out = Vec::with_capacity(n);
            for i in 0..n {
                let start = offsets[i];
                let end = if i + 1 < n {
                    offsets[i + 1]
                } else {
                    bytes.len()
                };
                if end > bytes.len() || start > end {
                    return Err("row list offsets out of range".to_string());
                }
                out.push(decode_row_type(schema, ty, &bytes[start..end])?);
            }
            Ok(out)
        }
        other => Err(format!("unknown RowSizeHint tag {other}")),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::schema::load_schema;
    use std::path::Path;

    #[test]
    fn decodes_fixed_and_offset_row_lists() {
        let schema = Schema {
            types: vec![crate::schema::AlgType::Product(vec![(
                std::sync::Arc::from("entity_id"),
                crate::schema::AlgType::U64,
            )])],
            tables: std::collections::HashMap::from([(
                "demo".to_string(),
                crate::schema::TableSchema {
                    name: "demo".to_string(),
                    product_type_ref: 0,
                    columns: vec![std::sync::Arc::from("entity_id")],
                    pk: Some(0),
                },
            )]),
        };
        let mut rows = Vec::new();
        rows.extend_from_slice(&7u64.to_le_bytes());
        rows.extend_from_slice(&9u64.to_le_bytes());

        let mut fixed = vec![0u8];
        fixed.extend_from_slice(&8u16.to_le_bytes());
        fixed.extend_from_slice(&(rows.len() as u32).to_le_bytes());
        fixed.extend_from_slice(&rows);
        let decoded = decode_row_list(&mut Reader::new(&fixed), &schema, "demo").unwrap();
        assert_eq!(decoded.len(), 2);
        assert_eq!(
            decoded[0].get("entity_id"),
            Some(&crate::value::Val::UInt(7))
        );
        assert_eq!(
            decoded[1].get("entity_id"),
            Some(&crate::value::Val::UInt(9))
        );

        let mut offsets = vec![1u8];
        offsets.extend_from_slice(&2u32.to_le_bytes());
        offsets.extend_from_slice(&0u64.to_le_bytes());
        offsets.extend_from_slice(&8u64.to_le_bytes());
        offsets.extend_from_slice(&(rows.len() as u32).to_le_bytes());
        offsets.extend_from_slice(&rows);
        let decoded = decode_row_list(&mut Reader::new(&offsets), &schema, "demo").unwrap();
        assert_eq!(decoded.len(), 2);
        assert_eq!(
            decoded[0].get("entity_id"),
            Some(&crate::value::Val::UInt(7))
        );
        assert_eq!(
            decoded[1].get("entity_id"),
            Some(&crate::value::Val::UInt(9))
        );

        let bad = [0u8, 8, 0, 9, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9];
        let err = decode_row_list(&mut Reader::new(&bad), &schema, "demo").unwrap_err();
        assert!(err.contains("fixed size overrun"), "{err}");

        let mut bad_offsets = vec![1u8];
        bad_offsets.extend_from_slice(&2u32.to_le_bytes());
        bad_offsets.extend_from_slice(&0u64.to_le_bytes());
        bad_offsets.extend_from_slice(&20u64.to_le_bytes());
        bad_offsets.extend_from_slice(&(rows.len() as u32).to_le_bytes());
        bad_offsets.extend_from_slice(&rows);
        let err = decode_row_list(&mut Reader::new(&bad_offsets), &schema, "demo").unwrap_err();
        assert!(err.contains("offsets out of range"), "{err}");
    }

    #[test]
    fn encodes_subscribe_and_unsubscribe_frames() {
        let sub = encode_subscribe(7, 3, &["SELECT 1".to_string()]);
        assert_eq!(sub[0], 0);
        assert_eq!(&sub[1..5], &7u32.to_le_bytes());
        assert_eq!(&sub[5..9], &3u32.to_le_bytes());
        assert_eq!(&sub[9..13], &1u32.to_le_bytes());
        assert_eq!(&sub[13..17], &8u32.to_le_bytes());
        assert_eq!(&sub[17..], b"SELECT 1");

        let unsub = encode_unsubscribe(8, 4);
        assert_eq!(unsub[0], 1);
        assert_eq!(&unsub[1..5], &8u32.to_le_bytes());
        assert_eq!(&unsub[5..9], &4u32.to_le_bytes());
        assert_eq!(unsub[9], 0, "default flags never request dropped rows");
    }

    #[tokio::test]
    #[ignore]
    async fn live_v2_snapshot() {
        let client = reqwest::Client::new();
        let cache = Path::new("P:/GitHub/BitCraft_Monitor/.mygo/test-cache");
        let schema = load_schema(&client, cache, 3014, "idc-14").await.unwrap();
        eprintln!(
            "schema tables={} types={}",
            schema.tables.len(),
            schema.types.len()
        );
        let url = subscribe_url(3014, "idc-14");
        let mut conn = Connection::connect(&url, "BitCraft_Monitor/test")
            .await
            .unwrap();
        let (identity, token) = conn.handshake().await.unwrap();
        eprintln!("identity={identity} token_len={}", token.len());
        let query = "SELECT * FROM skill_desc WHERE id = 1".to_string();
        conn.subscribe(1, 1, &[query]).await.unwrap();
        for _ in 0..10 {
            let msg = conn.next_message(&schema).await.unwrap();
            eprintln!("message: {msg:?}");
            if let ServerMessage::SubscribeApplied { rows, .. } = msg {
                eprintln!("applied tables={}", rows.len());
                for t in rows {
                    eprintln!("table {} rows {}", t.table, t.rows.len());
                    for row in t.rows.iter().take(2) {
                        eprintln!("  {row:?}");
                    }
                }
                break;
            }
            if let ServerMessage::SubscriptionError { error, .. } = msg {
                panic!("subscription error: {error}");
            }
        }
        conn.close().await;
    }
}
