//! Game localization CSVs and remote translation corrections.

use std::collections::HashMap;
use std::path::Path;
use std::time::{Duration, SystemTime};

pub const GAME_LOCALES: &[&str] = &[
    "en", "de", "es", "fr", "jp", "pl", "pt-BR", "ru", "zh-Hans", "zh-Hant",
];

pub fn valid_game_locale(code: &str) -> bool {
    GAME_LOCALES.contains(&code)
}

#[derive(Clone, Debug)]
pub struct GameText {
    pub locale: String,
    pub by_source: HashMap<String, String>,
    pub source_at: HashMap<i64, String>,
}

#[derive(Clone, Debug)]
pub struct TranslationCorrection {
    pub lang: String,
    pub string_index: i64,
    pub translation: String,
}

const GAME_TEXT_MAX_AGE: Duration = Duration::from_secs(7 * 24 * 3600);
const GAME_TEXT_MAX_SIZE: u64 = 8 << 20;

impl GameText {
    pub fn parse(locale: &str, data: &[u8]) -> Result<Self, String> {
        let mut rdr = csv::ReaderBuilder::new()
            .has_headers(false)
            .flexible(true)
            .from_reader(data);
        let mut by_source = HashMap::new();
        let mut source_at = HashMap::new();
        for (i, rec) in rdr.records().enumerate() {
            let rec = rec.map_err(|e| format!("game text csv: {e}"))?;
            if i == 0 || rec.len() < 3 {
                continue;
            }
            let source = &rec[1];
            let translation = &rec[2];
            if source.is_empty() || translation.is_empty() || source.trim().is_empty() {
                continue;
            }
            if !by_source.contains_key(source) {
                by_source.insert(source.to_string(), translation.to_string());
            }
            if let Ok(idx) = rec[0].trim().parse::<i64>() {
                if idx > 0 {
                    source_at.insert(idx, source.to_string());
                }
            }
        }
        if by_source.is_empty() {
            return Err("game text: no translations".into());
        }
        Ok(GameText {
            locale: locale.to_string(),
            by_source,
            source_at,
        })
    }
}

pub async fn load_game_text(
    client: &reqwest::Client,
    cache_dir: &Path,
    locale: &str,
    user_agent: &str,
) -> Option<GameText> {
    if locale.is_empty() || locale == "en" || !valid_game_locale(locale) {
        return None;
    }
    std::fs::create_dir_all(cache_dir).ok();
    let path = cache_dir.join(format!("game_text_{locale}.csv"));
    let cached = std::fs::read(&path).ok().and_then(|data| {
        let age = std::fs::metadata(&path)
            .and_then(|m| m.modified())
            .ok()
            .and_then(|t| SystemTime::now().duration_since(t).ok())
            .unwrap_or(Duration::ZERO);
        GameText::parse(locale, &data).ok().map(|g| (g, age))
    });
    if let Some((g, age)) = &cached {
        if *age < GAME_TEXT_MAX_AGE {
            return Some(g.clone());
        }
    }
    let url = format!("https://cdn.brico.app/I18N/{}.csv", url_path_encode(locale));
    let fetched = async {
        let resp = client
            .get(&url)
            .header("User-Agent", user_agent)
            .timeout(Duration::from_secs(90))
            .send()
            .await
            .ok()?;
        if !resp.status().is_success() {
            return None;
        }
        let bytes = resp.bytes().await.ok()?;
        if bytes.is_empty() || bytes.len() as u64 > GAME_TEXT_MAX_SIZE {
            return None;
        }
        Some(bytes.to_vec())
    }
    .await;
    match fetched {
        Some(data) => match GameText::parse(locale, &data) {
            Ok(g) => {
                let _ = std::fs::write(&path, &data);
                Some(g)
            }
            Err(_) => cached.map(|(g, _)| g),
        },
        None => cached.map(|(g, _)| g),
    }
}

fn url_path_encode(s: &str) -> String {
    // Locale codes only contain ASCII letters, digits and '-'.
    s.chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '-' || c == '_' {
                c.to_string()
            } else {
                format!("%{:02X}", c as u32)
            }
        })
        .collect()
}

pub fn merge_text(
    base: &GameText,
    locale: &str,
    corrections: &HashMap<u64, TranslationCorrection>,
) -> HashMap<String, String> {
    let mut m = base.by_source.clone();
    for c in corrections.values() {
        if c.lang != locale || c.translation.trim().is_empty() {
            continue;
        }
        if let Some(source) = base.source_at.get(&c.string_index) {
            m.insert(source.clone(), c.translation.clone());
        }
    }
    m
}
