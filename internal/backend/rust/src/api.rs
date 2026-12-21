//! Relay HTTP API: metadata, player search/profile and clock sync.

use crate::mygo::Player;
use crate::store::now_micros;
use std::collections::HashMap;
use std::sync::Mutex;
use std::time::{Duration, Instant};

const API_BASE: &str = "https://relay.bitcraftsync.app";

#[derive(Default)]
struct PortsCache {
    at: Option<Instant>,
    ports: HashMap<i64, i64>,
}

#[derive(Default)]
struct NamesCache {
    at: Option<Instant>,
    names: HashMap<i64, String>,
}

#[derive(Clone)]
struct SearchEntry {
    at: Instant,
    players: Vec<Player>,
}

#[derive(Clone)]
struct ProfileEntry {
    at: Instant,
    player: Player,
    err: Option<String>,
}

pub struct Api {
    client: reqwest::Client,
    user_agent: String,
    ports: Mutex<PortsCache>,
    names: Mutex<NamesCache>,
    searches: Mutex<HashMap<String, SearchEntry>>,
    profiles: Mutex<HashMap<u64, ProfileEntry>>,
}

impl Api {
    pub fn new(user_agent: &str) -> Self {
        let client = reqwest::Client::builder()
            .timeout(Duration::from_secs(20))
            .build()
            .unwrap_or_default();
        Api {
            client,
            user_agent: if user_agent.is_empty() {
                "BitCraft_Monitor/0.1 (+https://github.com/hu-ja-ja/BitCraft_Monitor)".into()
            } else {
                user_agent.to_string()
            },
            ports: Mutex::new(PortsCache::default()),
            names: Mutex::new(NamesCache::default()),
            searches: Mutex::new(HashMap::new()),
            profiles: Mutex::new(HashMap::new()),
        }
    }

    pub async fn get_json(&self, path: &str) -> Result<serde_json::Value, String> {
        let resp = self
            .client
            .get(format!("{API_BASE}{path}"))
            .header("User-Agent", &self.user_agent)
            .header("x-app-identifier", "BitCraft_Monitor")
            .send()
            .await
            .map_err(|e| format!("{path}: {e}"))?;
        let status = resp.status();
        let text = resp.text().await.map_err(|e| format!("{path}: {e}"))?;
        if !status.is_success() {
            return Err(format!("{path}: {status} {}", error_excerpt(&text)));
        }
        serde_json::from_str(&text).map_err(|e| format!("{path}: {e}"))
    }

    pub async fn ports(&self) -> (HashMap<i64, i64>, bool) {
        {
            let cache = self.ports.lock().unwrap();
            if let Some(at) = cache.at {
                if at.elapsed() < Duration::from_secs(6 * 3600) && !cache.ports.is_empty() {
                    return (cache.ports.clone(), true);
                }
            }
        }
        let mut ports = HashMap::new();
        if let Ok(doc) = self.get_json("/health").await {
            if let Some(sources) = doc.get("sources").and_then(|v| v.as_object()) {
                for (key, src) in sources {
                    if let Some(region) =
                        key.strip_prefix("idc-").and_then(|s| s.parse::<i64>().ok())
                    {
                        if let Some(port) = src.get("port").and_then(|v| v.as_i64()) {
                            if port > 0 {
                                ports.insert(region, port);
                            }
                        }
                    }
                }
            }
        }
        if ports.is_empty() {
            let mut fallback = HashMap::new();
            for region in [7, 8, 9, 12, 13, 14, 17, 18, 19] {
                fallback.insert(region, 3000 + region);
            }
            return (fallback, false);
        }
        let mut cache = self.ports.lock().unwrap();
        cache.ports = ports.clone();
        cache.at = Some(Instant::now());
        (ports, true)
    }

    pub async fn region_names(&self) -> HashMap<i64, String> {
        {
            let cache = self.names.lock().unwrap();
            if let Some(at) = cache.at {
                if at.elapsed() < Duration::from_secs(6 * 3600) && !cache.names.is_empty() {
                    return cache.names.clone();
                }
            }
        }
        let mut names = HashMap::new();
        if let Ok(doc) = self.get_json("/leaderboard/options").await {
            if let Some(regions) = doc.get("regions").and_then(|v| v.as_array()) {
                for r in regions {
                    let Some(region) = r.get("region").and_then(|v| v.as_i64()) else {
                        continue;
                    };
                    let Some(name) = r.get("name").and_then(|v| v.as_str()) else {
                        continue;
                    };
                    if !name.is_empty() {
                        names.insert(region, name.to_string());
                    }
                }
            }
        }
        if !names.is_empty() {
            let mut cache = self.names.lock().unwrap();
            cache.names = names.clone();
            cache.at = Some(Instant::now());
        }
        names
    }

    pub async fn search(&self, query: &str) -> Result<Vec<Player>, String> {
        let mut query = query.trim().to_string();
        let chars: Vec<char> = query.chars().collect();
        if chars.len() > 64 {
            query = chars[..64].iter().collect();
        }
        if query.chars().count() < 2 {
            return Err("name too short".into());
        }
        let key = query.to_lowercase();
        {
            let cache = self.searches.lock().unwrap();
            if let Some(c) = cache.get(&key) {
                if c.at.elapsed() < Duration::from_secs(60) {
                    return Ok(c.players.clone());
                }
            }
        }
        let resp = self
            .client
            .get(format!("{API_BASE}/player"))
            .query(&[("name", &query)])
            .header("User-Agent", &self.user_agent)
            .header("x-app-identifier", "BitCraft_Monitor")
            .send()
            .await
            .map_err(|e| format!("/player: {e}"))?;
        let status = resp.status();
        let text = resp.text().await.map_err(|e| format!("/player: {e}"))?;
        if !status.is_success() {
            return Err(format!("/player: {status} {}", text.trim()));
        }
        let doc: serde_json::Value =
            serde_json::from_str(&text).map_err(|e| format!("/player: {e}"))?;
        let mut players = parse_players(&doc);
        if players.len() > 50 {
            players.truncate(50);
        }
        let mut cache = self.searches.lock().unwrap();
        if cache.len() >= 64 {
            cache.clear();
        }
        cache.insert(
            key,
            SearchEntry {
                at: Instant::now(),
                players: players.clone(),
            },
        );
        Ok(players)
    }

    pub async fn profile(&self, id: u64) -> Result<Player, String> {
        {
            let cache = self.profiles.lock().unwrap();
            if let Some(c) = cache.get(&id) {
                if c.at.elapsed() < Duration::from_secs(60) {
                    return match &c.err {
                        Some(e) => Err(e.clone()),
                        None => Ok(c.player.clone()),
                    };
                }
            }
        }
        let result = match self.get_json(&format!("/player/{id}")).await {
            Ok(doc) => parse_player(&doc).ok_or_else(|| "profile: invalid response".to_string()),
            Err(e) => Err(e),
        };
        let mut cache = self.profiles.lock().unwrap();
        cache.insert(
            id,
            ProfileEntry {
                at: Instant::now(),
                player: result.as_ref().cloned().unwrap_or_default(),
                err: result.as_ref().err().cloned(),
            },
        );
        result
    }

    pub async fn sample_clock(&self, port: u16, db: &str) -> Option<i64> {
        let url = format!("{API_BASE}:{port}/v1/database/{db}/unstable/timestamp");
        let mut best: Option<(i64, i64)> = None; // (rtt, offset)
        for _ in 0..5 {
            let t0 = now_micros();
            let ok = async {
                let resp = self
                    .client
                    .get(&url)
                    .header("User-Agent", &self.user_agent)
                    .header("x-app-identifier", "BitCraft_Monitor")
                    .timeout(Duration::from_secs(5))
                    .send()
                    .await
                    .ok()?;
                if !resp.status().is_success() {
                    return None;
                }
                let text = resp.text().await.ok()?;
                let doc: serde_json::Value = serde_json::from_str(&text).ok()?;
                let v = doc.get("__timestamp_micros_since_unix_epoch__")?;
                parse_i64(v)
            }
            .await;
            let t1 = now_micros();
            if let Some(server_micros) = ok {
                let rtt = t1 - t0;
                let offset = server_micros - (t0 + rtt / 2);
                if best.map(|(brtt, _)| rtt < brtt).unwrap_or(true) {
                    best = Some((rtt, offset));
                }
            }
        }
        best.map(|(_, offset)| offset)
    }
}

fn parse_players(doc: &serde_json::Value) -> Vec<Player> {
    let mut out = Vec::new();
    if let Some(arr) = doc.as_array() {
        for v in arr {
            if let Some(p) = parse_player(v) {
                out.push(p);
            }
        }
    }
    out
}

fn parse_player(v: &serde_json::Value) -> Option<Player> {
    let entity_id = v.get("entity_id").and_then(parse_u64).unwrap_or(0);
    if entity_id == 0 {
        return None;
    }
    Some(Player {
        entity_id,
        username: v
            .get("username")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string(),
        region: v.get("region").and_then(parse_i64).unwrap_or(0),
        signed_in: v
            .get("signed_in")
            .and_then(|v| v.as_bool())
            .unwrap_or(false),
        last_active: v
            .get("last_active_timestamp")
            .and_then(parse_i64)
            .unwrap_or(0),
        last_login: v
            .get("last_login_timestamp")
            .and_then(parse_i64)
            .unwrap_or(0),
    })
}

fn parse_u64(v: &serde_json::Value) -> Option<u64> {
    match v {
        serde_json::Value::Number(n) => n
            .as_u64()
            .or_else(|| n.as_i64().and_then(|i| u64::try_from(i).ok())),
        serde_json::Value::String(s) => s.trim().parse::<u64>().ok(),
        _ => None,
    }
}

fn parse_i64(v: &serde_json::Value) -> Option<i64> {
    match v {
        serde_json::Value::Number(n) => n.as_i64().or_else(|| n.as_u64().map(|u| u as i64)),
        serde_json::Value::String(s) => s.trim().parse::<i64>().ok(),
        _ => None,
    }
}

/// Trims a relay error body to a short, char-safe excerpt.
fn error_excerpt(text: &str) -> String {
    text.trim().chars().take(200).collect()
}

#[cfg(test)]
mod tests {
    #[test]
    fn error_excerpt_truncates_on_char_boundary() {
        let long = "あ".repeat(300);
        let excerpt = super::error_excerpt(&long);
        assert_eq!(excerpt.chars().count(), 200);
        assert_eq!(super::error_excerpt("  short  "), "short");
    }
}
