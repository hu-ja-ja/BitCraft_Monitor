//! Game localization CSVs and remote translation corrections.

use std::collections::HashMap;
use std::io::Read;
use std::path::Path;
use std::sync::Arc;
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
    pub by_source: HashMap<Arc<str>, String>,
    pub source_at: HashMap<i64, Arc<str>>,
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
        Self::parse_reader(locale, data)
    }

    fn parse_reader<R: Read>(locale: &str, reader: R) -> Result<Self, String> {
        let mut rdr = csv::ReaderBuilder::new()
            .has_headers(false)
            .flexible(true)
            .from_reader(reader);
        let mut by_source: HashMap<Arc<str>, String> = HashMap::new();
        let mut source_at: HashMap<i64, Arc<str>> = HashMap::new();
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
            let key: Arc<str> = match by_source.get_key_value(source) {
                Some((key, _)) => key.clone(),
                None => {
                    let key: Arc<str> = Arc::from(source);
                    by_source.insert(key.clone(), translation.to_string());
                    key
                }
            };
            if let Ok(idx) = rec[0].trim().parse::<i64>() {
                if idx > 0 {
                    source_at.insert(idx, key);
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

/// Overrides for corrections of the active locale, keyed by source text.
pub fn corrected_overrides(
    base: &GameText,
    locale: &str,
    corrections: &HashMap<u64, TranslationCorrection>,
) -> HashMap<String, String> {
    let mut m = HashMap::new();
    for c in corrections.values() {
        if c.lang != locale || c.translation.trim().is_empty() {
            continue;
        }
        if let Some(source) = base.source_at.get(&c.string_index) {
            m.insert(source.to_string(), c.translation.clone());
        }
    }
    m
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
    let cached = std::fs::File::open(&path).ok().and_then(|f| {
        let age = std::fs::metadata(&path)
            .and_then(|m| m.modified())
            .ok()
            .and_then(|t| SystemTime::now().duration_since(t).ok())
            .unwrap_or(Duration::ZERO);
        GameText::parse_reader(locale, std::io::BufReader::new(f))
            .ok()
            .map(|g| (g, age))
    });
    let cached_text = match cached {
        Some((g, age)) if age < GAME_TEXT_MAX_AGE => return Some(g),
        Some((g, _)) => Some(g),
        None => None,
    };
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
            Err(_) => cached_text,
        },
        None => cached_text,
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_shares_source_strings_and_keeps_first_translation() {
        let csv = "id,source,translation\n1,Hello,こんにちは\n2,Hello,別訳\n3,World,世界\n";
        let g = GameText::parse("jp", csv.as_bytes()).unwrap();
        assert_eq!(
            g.by_source.get("Hello").map(String::as_str),
            Some("こんにちは")
        );
        assert_eq!(g.source_at.get(&2).map(|s| s.as_ref()), Some("Hello"));
        let (key, _) = g.by_source.get_key_value("Hello").unwrap();
        assert!(Arc::ptr_eq(key, g.source_at.get(&1).unwrap()));
        assert!(Arc::ptr_eq(key, g.source_at.get(&2).unwrap()));
        assert!(GameText::parse("jp", b"id,source,translation\n").is_err());
    }

    #[test]
    fn corrected_overrides_only_include_active_locale() {
        let csv = "id,source,translation\n1,Hello,こんにちは\n2,World,世界\n";
        let g = GameText::parse("jp", csv.as_bytes()).unwrap();
        let mut corrections = HashMap::new();
        corrections.insert(
            1,
            TranslationCorrection {
                lang: "jp".into(),
                string_index: 2,
                translation: "上書き".into(),
            },
        );
        corrections.insert(
            2,
            TranslationCorrection {
                lang: "de".into(),
                string_index: 1,
                translation: "Hallo".into(),
            },
        );
        corrections.insert(
            3,
            TranslationCorrection {
                lang: "jp".into(),
                string_index: 1,
                translation: "  ".into(),
            },
        );
        let overrides = corrected_overrides(&g, "jp", &corrections);
        assert_eq!(overrides.len(), 1);
        assert_eq!(overrides.get("World").map(String::as_str), Some("上書き"));
    }
}
