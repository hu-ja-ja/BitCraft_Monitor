//! Static game-data snapshots: fetch, parse, cache and UI catalog generation.

use crate::game::*;
use crate::model::*;
use crate::mygo::{
    self, Buff, BuffOrigin as OutOrigin, BuffStat as OutStat, IDBool, IDInt, IDName, Resource,
    Stack as OutStack, StringName,
};
use crate::protocol::{subscribe_url, Connection, ServerMessage, TableRows};
use crate::schema::Schema;
use crate::store::now_micros;
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet};
use std::path::Path;
use std::time::Duration;

pub struct StaticPart {
    pub name: &'static str,
    // version changes when the parsed shape of this part changes, so cached
    // snapshots written by older shapes are refetched.
    pub version: u32,
    pub queries: &'static [&'static str],
}

pub const STATIC_PARTS: &[StaticPart] = &[
    StaticPart {
        name: "items",
        version: 1,
        queries: &["SELECT * FROM item_desc", "SELECT * FROM cargo_desc"],
    },
    StaticPart {
        name: "places",
        version: 3,
        queries: &[
            "SELECT * FROM building_desc",
            "SELECT * FROM placeable_desc",
            "SELECT * FROM placeable_growth_desc",
            "SELECT * FROM placeable_interaction_desc",
            "SELECT * FROM placeable_placement_desc",
        ],
    },
    StaticPart {
        name: "world",
        version: 1,
        queries: &[
            "SELECT * FROM resource_desc",
            "SELECT * FROM buff_desc",
            "SELECT * FROM buff_type_desc",
            "SELECT * FROM character_stat_desc",
        ],
    },
    StaticPart {
        name: "construction",
        version: 1,
        queries: &[
            "SELECT * FROM construction_recipe_desc",
            "SELECT * FROM terraform_recipe_desc",
        ],
    },
    StaticPart {
        name: "recipes",
        version: 1,
        queries: &["SELECT * FROM crafting_recipe_desc"],
    },
    StaticPart {
        name: "spawns",
        version: 1,
        queries: &["SELECT * FROM extraction_recipe_desc"],
    },
    StaticPart {
        name: "buff_origins",
        version: 1,
        queries: &[
            "SELECT * FROM food_desc",
            "SELECT * FROM equipment_desc",
            "SELECT * FROM building_buff_desc",
            "SELECT * FROM environment_debuff_desc",
            "SELECT * FROM teleport_item_desc",
            "SELECT * FROM combat_action_desc",
            "SELECT * FROM ability_custom_desc",
        ],
    },
];

impl StaticPart {
    pub fn has(&self, s: &StaticData) -> bool {
        match self.name {
            "items" => !s.items.is_empty() && !s.cargo.is_empty(),
            "places" => {
                !s.buildings.is_empty()
                    && !s.placeables.is_empty()
                    && !s.placeable_growth.is_empty()
                    && !s.placeable_tags.is_empty()
                    && !s.placeable_tiers.is_empty()
                    && !s.placeable_placed.is_empty()
            }
            "world" => {
                !s.resources.is_empty()
                    && !s.buffs.is_empty()
                    && !s.stat_names.is_empty()
                    && has_buff_categories(s)
                    && has_buff_families(s)
            }
            "construction" => !s.constructions.is_empty() && !s.terraforms.is_empty(),
            "recipes" => !s.recipes.is_empty(),
            "spawns" => !s.spawn_placeables.is_empty(),
            "buff_origins" => !s.buff_origins.is_empty(),
            _ => false,
        }
    }

    pub fn merge(&self, dst: &mut StaticData, src: StaticData) {
        match self.name {
            "items" => {
                dst.items = src.items;
                dst.cargo = src.cargo;
            }
            "places" => {
                dst.buildings = src.buildings;
                dst.placeables = src.placeables;
                dst.placeable_tags = src.placeable_tags;
                dst.placeable_tiers = src.placeable_tiers;
                dst.placeable_growth = src.placeable_growth;
                dst.placeable_growth_transforms = src.placeable_growth_transforms;
                dst.placeable_interaction_transforms = src.placeable_interaction_transforms;
                dst.placeable_interaction_verbs = src.placeable_interaction_verbs;
                dst.placeable_placed = src.placeable_placed;
            }
            "world" => {
                dst.resources = src.resources;
                dst.buffs = src.buffs;
                dst.stat_names = src.stat_names;
            }
            "construction" => {
                dst.constructions = src.constructions;
                dst.terraforms = src.terraforms;
            }
            "recipes" => {
                dst.recipes = src.recipes;
            }
            "spawns" => {
                dst.spawn_placeables = src.spawn_placeables;
            }
            "buff_origins" => {
                dst.buff_origins = src.buff_origins;
            }
            _ => {}
        }
    }
}

fn has_buff_categories(s: &StaticData) -> bool {
    s.buffs.values().any(|b| !b.category.is_empty())
}

fn has_buff_families(s: &StaticData) -> bool {
    if s.buffs.is_empty() {
        return false;
    }
    s.buffs
        .values()
        .all(|b| b.name.is_empty() || !b.raw_name.is_empty())
}

const STATIC_PARTS_MAX_AGE_MICROS: i64 = 7 * 24 * 3600 * 1_000_000;

pub fn static_complete(s: &StaticData) -> bool {
    STATIC_PARTS.iter().all(|part| part.has(s))
}

pub fn static_stale_parts(
    s: Option<&StaticData>,
    now: i64,
    schema_sig: Option<&str>,
) -> Vec<&'static StaticPart> {
    let mut out = Vec::new();
    for part in STATIC_PARTS {
        let Some(s) = s else {
            out.push(part);
            continue;
        };
        if !part.has(s) {
            out.push(part);
            continue;
        }
        if s.part_versions.get(part.name).copied().unwrap_or(0) != part.version {
            out.push(part);
            continue;
        }
        if let Some(sig) = schema_sig {
            if !sig.is_empty() {
                let part_sig = s
                    .part_sigs
                    .get(part.name)
                    .map(String::as_str)
                    .unwrap_or(s.schema_sig.as_str());
                if !part_sig.is_empty() && part_sig != sig {
                    out.push(part);
                    continue;
                }
            }
        }
        let at = s
            .parts
            .get(part.name)
            .copied()
            .or(if s.fetched_at > 0 {
                Some(s.fetched_at)
            } else {
                None
            })
            .unwrap_or(0);
        if at == 0 || now - at >= STATIC_PARTS_MAX_AGE_MICROS {
            out.push(part);
        }
    }
    out
}

pub fn parse_static(tables: &[TableRows]) -> StaticData {
    let mut s = StaticData::new();
    s.fetched_at = now_micros();
    let mut buff_types: HashMap<i64, String> = HashMap::new();
    for t in tables {
        if t.table != "buff_type_desc" {
            continue;
        }
        for row in &t.rows {
            if let (Some(id), Some(name)) = (row_i64(row, "id"), row_str(row, "name")) {
                buff_types.insert(id, name.to_string());
            }
        }
    }
    for t in tables {
        for row in &t.rows {
            match t.table.as_str() {
                "crafting_recipe_desc" => {
                    let Some(id) = row_i64(row, "id") else {
                        continue;
                    };
                    s.recipes.insert(
                        id,
                        Recipe {
                            id,
                            name: row_str(row, "name").unwrap_or("").to_string(),
                            time: row_f64(row, "time_requirement").unwrap_or(0.0),
                            actions: row_i64(row, "actions_required").unwrap_or(0),
                            outputs: parse_stacks(row.get("crafted_item_stacks")),
                            inputs: parse_stacks(row.get("consumed_item_stacks")),
                        },
                    );
                }
                "item_desc" => {
                    if let (Some(id), Some(name)) = (row_i64(row, "id"), row_str(row, "name")) {
                        s.items.insert(id, name.to_string());
                    }
                }
                "cargo_desc" => {
                    if let (Some(id), Some(name)) = (row_i64(row, "id"), row_str(row, "name")) {
                        s.cargo.insert(id, name.to_string());
                    }
                }
                "building_desc" => {
                    if let (Some(id), Some(name)) = (row_i64(row, "id"), row_str(row, "name")) {
                        s.buildings.insert(id, name.to_string());
                    }
                }
                "placeable_desc" => {
                    let Some(id) = row_i64(row, "id") else {
                        continue;
                    };
                    if let Some(name) = row_str(row, "name") {
                        s.placeables.insert(id, name.to_string());
                    }
                    if let Some(tag) = row_str(row, "tag") {
                        s.placeable_tags.insert(id, tag.to_string());
                    }
                    if let Some(tier) = row_i64(row, "tier") {
                        s.placeable_tiers.insert(id, tier);
                    }
                }
                "extraction_recipe_desc" => {
                    for id in parse_spawned_placeables(row.get("spawned_placeables")) {
                        s.spawn_placeables.insert(id);
                    }
                }
                "placeable_growth_desc" => {
                    let Some(placeable_id) = row_i64(row, "placeable_id") else {
                        continue;
                    };
                    let mut targets = outcome_placeable_ids(row.get("outcomes_v_2"));
                    if targets.is_empty() {
                        targets = outcome_placeable_ids(row.get("outcomes"));
                    }
                    s.placeable_growth.insert(placeable_id, !targets.is_empty());
                    StaticData::record_placeable_transition(
                        &mut s.placeable_growth_transforms,
                        placeable_id,
                        &targets,
                    );
                }
                "placeable_placement_desc" => {
                    if let Some(id) = row_i64(row, "placed_placeable_id") {
                        if id != 0 {
                            s.placeable_placed.insert(id);
                        }
                    }
                }
                "placeable_interaction_desc" => {
                    let Some(placeable_id) = row_i64(row, "placeable_id") else {
                        continue;
                    };
                    if let Some(verb) = row_str(row, "verb_phrase") {
                        if !verb.is_empty() {
                            s.placeable_interaction_verbs
                                .insert(placeable_id, verb.to_string());
                        }
                    }
                    let mut targets = Vec::new();
                    if let Some(id) = row_i64(row, "on_destroy_spawned_placeable_id") {
                        if id != 0 {
                            targets.push(id);
                        }
                    }
                    targets.extend(outcome_placeable_ids(row.get("on_destroy_outcomes")));
                    StaticData::record_placeable_transition(
                        &mut s.placeable_interaction_transforms,
                        placeable_id,
                        &targets,
                    );
                }
                "resource_desc" => {
                    let Some(id) = row_i64(row, "id") else {
                        continue;
                    };
                    s.resources.insert(
                        id,
                        ResourceInfo {
                            name: row_str(row, "name").unwrap_or("").to_string(),
                            max_health: row_f64(row, "max_health").unwrap_or(0.0),
                        },
                    );
                }
                "buff_desc" => {
                    let Some(id) = row_i64(row, "id") else {
                        continue;
                    };
                    let name = row_str(row, "description").unwrap_or("").to_string();
                    let beneficial = row_bool(row, "beneficial").unwrap_or(false);
                    let icon = parse_icon(row_str(row, "icon_asset_name").unwrap_or(""));
                    let type_id = row_i64(row, "buff_type_id").unwrap_or(0);
                    let type_name = buff_types.get(&type_id).cloned().unwrap_or_default();
                    let category = classify_buff(&name, &type_name, beneficial);
                    s.buffs.insert(
                        id,
                        BuffInfo {
                            raw_name: name.clone(),
                            name,
                            buff_type: type_name,
                            category,
                            beneficial,
                            icon,
                            stats: parse_buff_stats(row.get("stats")),
                        },
                    );
                }
                "construction_recipe_desc" => {
                    let Some(id) = row_i64(row, "id") else {
                        continue;
                    };
                    s.constructions.insert(
                        id,
                        Construction {
                            name: row_str(row, "name").unwrap_or("").to_string(),
                            actions: row_i64(row, "actions_required").unwrap_or(0),
                            building_id: row_i64(row, "building_description_id").unwrap_or(0),
                        },
                    );
                }
                "terraform_recipe_desc" => {
                    let Some(diff) = row_i64(row, "difference") else {
                        continue;
                    };
                    s.terraforms
                        .insert(diff, row_i64(row, "actions_count").unwrap_or(0));
                }
                "character_stat_desc" => {
                    if let (Some(id), Some(name)) =
                        (row_i64(row, "stat_type"), row_str(row, "name"))
                    {
                        s.stat_names.insert(id, name.to_string());
                    }
                }
                "food_desc" => {
                    let Some(item_id) = row_i64(row, "item_id") else {
                        continue;
                    };
                    for buff_id in parse_buff_ids(row.get("buffs")) {
                        s.add_buff_origin(
                            buff_id,
                            BuffOrigin {
                                kind: "food".into(),
                                id: item_id,
                                ..Default::default()
                            },
                        );
                    }
                }
                "equipment_desc" => {
                    let Some(buff_id) = row_i64(row, "equipment_buff_id") else {
                        continue;
                    };
                    if buff_id == 0 {
                        continue;
                    }
                    let item_id = row_i64(row, "item_id").unwrap_or(0);
                    let chance = row_f64(row, "equipment_buff_chance_per_hit").unwrap_or(0.0);
                    s.add_buff_origin(
                        buff_id,
                        BuffOrigin {
                            kind: "equipment".into(),
                            id: item_id,
                            chance,
                            ..Default::default()
                        },
                    );
                }
                "building_buff_desc" => {
                    let Some(building_id) = row_i64(row, "building_id") else {
                        continue;
                    };
                    for buff_id in parse_buff_ids(row.get("buffs")) {
                        s.add_buff_origin(
                            buff_id,
                            BuffOrigin {
                                kind: "building".into(),
                                id: building_id,
                                ..Default::default()
                            },
                        );
                    }
                }
                "environment_debuff_desc" => {
                    let Some(buff_id) = row_i64(row, "buff_id") else {
                        continue;
                    };
                    let name = row_str(row, "resistance_unmet_text")
                        .unwrap_or("")
                        .to_string();
                    s.add_buff_origin(
                        buff_id,
                        BuffOrigin {
                            kind: "environment".into(),
                            name,
                            ..Default::default()
                        },
                    );
                }
                "teleport_item_desc" => {
                    let Some(buff_id) = row_i64(row, "buff_id") else {
                        continue;
                    };
                    let name = row_str(row, "name").unwrap_or("").to_string();
                    s.add_buff_origin(
                        buff_id,
                        BuffOrigin {
                            kind: "teleport".into(),
                            name,
                            ..Default::default()
                        },
                    );
                }
                "combat_action_desc" => {
                    let name = row_str(row, "name").unwrap_or("").to_string();
                    for field in ["self_buffs", "target_buffs"] {
                        for buff_id in parse_buff_ids(row.get(field)) {
                            s.add_buff_origin(
                                buff_id,
                                BuffOrigin {
                                    kind: "action".into(),
                                    name: name.clone(),
                                    ..Default::default()
                                },
                            );
                        }
                    }
                }
                "ability_custom_desc" => {
                    let name = row_str(row, "ability_name").unwrap_or("").to_string();
                    for buff_id in parse_buff_ids(row.get("buffs")) {
                        s.add_buff_origin(
                            buff_id,
                            BuffOrigin {
                                kind: "ability".into(),
                                name: name.clone(),
                                ..Default::default()
                            },
                        );
                    }
                }
                _ => {}
            }
        }
    }
    s
}

impl StaticData {
    fn add_buff_origin(&mut self, buff_id: i64, origin: BuffOrigin) {
        if buff_id == 0 {
            return;
        }
        self.buff_origins.entry(buff_id).or_default().push(origin);
    }
}

/// Fetch several static parts over one connection using additive query sets.
/// Each finished part is delivered to `on_part` as soon as its
/// `SubscribeApplied` arrives, so a later failure keeps earlier results.
pub async fn fetch_static_parts<F>(
    port: u16,
    db: &str,
    schema: &Schema,
    parts: &[&'static StaticPart],
    user_agent: &str,
    timeout: Duration,
    mut on_part: F,
) -> Result<(), String>
where
    F: FnMut(&'static StaticPart, Result<StaticData, String>),
{
    if parts.is_empty() {
        return Ok(());
    }
    let url = subscribe_url(port, db);
    let mut conn = Connection::connect(&url, user_agent).await?;
    let _ = conn.handshake().await?;
    let mut pending: HashMap<u32, &'static StaticPart> = HashMap::new();
    for (i, part) in parts.iter().enumerate() {
        let set_id = (i + 1) as u32;
        let queries: Vec<String> = part.queries.iter().map(|q| (*q).to_string()).collect();
        conn.subscribe(set_id, set_id, &queries).await?;
        pending.insert(set_id, *part);
    }
    while !pending.is_empty() {
        let msg = tokio::time::timeout(timeout, conn.next_message(schema))
            .await
            .map_err(|_| "static snapshot timed out".to_string())??;
        match msg {
            ServerMessage::SubscribeApplied {
                query_set_id, rows, ..
            } => {
                let Some(part) = pending.remove(&query_set_id) else {
                    continue;
                };
                let data = parse_static(&rows);
                if part.has(&data) {
                    on_part(part, Ok(data));
                } else {
                    on_part(part, Err(format!("static part {}: no rows", part.name)));
                }
            }
            ServerMessage::SubscriptionError {
                query_set_id,
                error,
                ..
            } => {
                if let Some(part) = pending.remove(&query_set_id) {
                    on_part(part, Err(format!("subscription rejected: {error}")));
                }
            }
            _ => continue,
        }
    }
    conn.close().await;
    Ok(())
}

// ---- cache ----

#[derive(Serialize, Deserialize, Default)]
#[serde(default)]
struct StaticCacheFile {
    #[serde(deserialize_with = "de_time_field")]
    fetched_at: i64,
    schema_sig: String,
    #[serde(deserialize_with = "de_time_map")]
    parts: HashMap<String, i64>,
    part_sigs: HashMap<String, String>,
    part_versions: HashMap<String, u32>,
    items: HashMap<i64, String>,
    cargo: HashMap<i64, String>,
    buildings: HashMap<i64, String>,
    placeables: HashMap<i64, String>,
    placeable_tags: HashMap<i64, String>,
    placeable_tiers: HashMap<i64, i64>,
    placeable_growth: HashMap<i64, bool>,
    spawn_placeables: HashMap<i64, bool>,
    placeable_growth_transforms: HashMap<i64, Vec<i64>>,
    placeable_interaction_transforms: HashMap<i64, Vec<i64>>,
    placeable_interaction_verbs: HashMap<i64, String>,
    placeable_placed: HashSet<i64>,
    resources: HashMap<i64, ResourceInfo>,
    buffs: HashMap<i64, BuffInfo>,
    buff_origins: HashMap<i64, Vec<BuffOrigin>>,
    stat_names: HashMap<i64, String>,
    constructions: HashMap<i64, Construction>,
    terraforms: HashMap<i64, i64>,
    recipes: HashMap<i64, Recipe>,
}

fn de_time_field<'de, D>(deserializer: D) -> Result<i64, D::Error>
where
    D: serde::Deserializer<'de>,
{
    let v = serde_json::Value::deserialize(deserializer)?;
    Ok(parse_time_field(Some(&v)))
}

fn de_time_map<'de, D>(deserializer: D) -> Result<HashMap<String, i64>, D::Error>
where
    D: serde::Deserializer<'de>,
{
    let m: HashMap<String, serde_json::Value> = HashMap::deserialize(deserializer)?;
    Ok(m.into_iter()
        .map(|(k, v)| (k, parse_time_field(Some(&v))))
        .collect())
}

struct SpawnPlaceablesOut<'a>(&'a HashSet<i64>);

impl Serialize for SpawnPlaceablesOut<'_> {
    fn serialize<S>(&self, serializer: S) -> Result<S::Ok, S::Error>
    where
        S: serde::Serializer,
    {
        use serde::ser::SerializeMap;
        let mut map = serializer.serialize_map(Some(self.0.len()))?;
        for id in self.0 {
            map.serialize_entry(id, &true)?;
        }
        map.end()
    }
}

#[derive(Serialize)]
struct StaticCacheOut<'a> {
    fetched_at: i64,
    schema_sig: &'a str,
    parts: &'a HashMap<String, i64>,
    part_sigs: &'a HashMap<String, String>,
    part_versions: &'a HashMap<String, u32>,
    items: &'a HashMap<i64, String>,
    cargo: &'a HashMap<i64, String>,
    buildings: &'a HashMap<i64, String>,
    placeables: &'a HashMap<i64, String>,
    placeable_tags: &'a HashMap<i64, String>,
    placeable_tiers: &'a HashMap<i64, i64>,
    placeable_growth: &'a HashMap<i64, bool>,
    spawn_placeables: SpawnPlaceablesOut<'a>,
    placeable_growth_transforms: &'a HashMap<i64, Vec<i64>>,
    placeable_interaction_transforms: &'a HashMap<i64, Vec<i64>>,
    placeable_interaction_verbs: &'a HashMap<i64, String>,
    placeable_placed: &'a HashSet<i64>,
    resources: &'a HashMap<i64, ResourceInfo>,
    buffs: &'a HashMap<i64, BuffInfo>,
    buff_origins: &'a HashMap<i64, Vec<BuffOrigin>>,
    stat_names: &'a HashMap<i64, String>,
    constructions: &'a HashMap<i64, Construction>,
    terraforms: &'a HashMap<i64, i64>,
    recipes: &'a HashMap<i64, Recipe>,
}

pub fn save_static_cache(path: &Path, s: &StaticData) -> Result<(), String> {
    let out = StaticCacheOut {
        fetched_at: s.fetched_at,
        schema_sig: &s.schema_sig,
        parts: &s.parts,
        part_sigs: &s.part_sigs,
        part_versions: &s.part_versions,
        items: &s.items,
        cargo: &s.cargo,
        buildings: &s.buildings,
        placeables: &s.placeables,
        placeable_tags: &s.placeable_tags,
        placeable_tiers: &s.placeable_tiers,
        placeable_growth: &s.placeable_growth,
        spawn_placeables: SpawnPlaceablesOut(&s.spawn_placeables),
        placeable_growth_transforms: &s.placeable_growth_transforms,
        placeable_interaction_transforms: &s.placeable_interaction_transforms,
        placeable_interaction_verbs: &s.placeable_interaction_verbs,
        placeable_placed: &s.placeable_placed,
        resources: &s.resources,
        buffs: &s.buffs,
        buff_origins: &s.buff_origins,
        stat_names: &s.stat_names,
        constructions: &s.constructions,
        terraforms: &s.terraforms,
        recipes: &s.recipes,
    };
    std::fs::create_dir_all(path.parent().unwrap_or(Path::new("."))).ok();
    let tmp = path.with_extension("json.tmp");
    let file = std::fs::File::create(&tmp).map_err(|e| format!("static write: {e}"))?;
    let mut writer = std::io::BufWriter::new(file);
    serde_json::to_writer(&mut writer, &out).map_err(|e| format!("static json: {e}"))?;
    std::io::Write::flush(&mut writer).map_err(|e| format!("static write: {e}"))?;
    drop(writer);
    std::fs::rename(&tmp, path).map_err(|e| format!("static rename: {e}"))
}

pub fn load_static_cache(path: &Path) -> Option<StaticData> {
    let file = std::fs::File::open(path).ok()?;
    let parsed: StaticCacheFile = serde_json::from_reader(std::io::BufReader::new(file)).ok()?;
    let mut s = StaticData::new();
    s.fetched_at = parsed.fetched_at;
    s.schema_sig = parsed.schema_sig;
    s.parts = parsed.parts;
    s.part_sigs = parsed.part_sigs;
    s.part_versions = parsed.part_versions;
    s.items = parsed.items;
    s.cargo = parsed.cargo;
    s.buildings = parsed.buildings;
    s.placeables = parsed.placeables;
    s.placeable_tags = parsed.placeable_tags;
    s.placeable_tiers = parsed.placeable_tiers;
    s.placeable_growth = parsed.placeable_growth;
    s.placeable_growth_transforms = parsed.placeable_growth_transforms;
    s.placeable_interaction_transforms = parsed.placeable_interaction_transforms;
    s.placeable_interaction_verbs = parsed.placeable_interaction_verbs;
    s.placeable_placed = parsed.placeable_placed;
    for (id, present) in parsed.spawn_placeables {
        if present {
            s.spawn_placeables.insert(id);
        }
    }
    s.resources = parsed.resources;
    s.buffs = parsed.buffs;
    s.buff_origins = parsed.buff_origins;
    s.stat_names = parsed.stat_names;
    s.constructions = parsed.constructions;
    s.terraforms = parsed.terraforms;
    for (id, mut recipe) in parsed.recipes {
        recipe.id = id;
        s.recipes.insert(id, recipe);
    }
    if s.parts.is_empty() && s.fetched_at > 0 {
        for part in STATIC_PARTS {
            if static_part_present(&s, part.name) {
                s.parts.insert(part.name.into(), s.fetched_at);
            }
        }
    }
    Some(s)
}

fn static_part_present(s: &StaticData, name: &str) -> bool {
    STATIC_PARTS
        .iter()
        .find(|p| p.name == name)
        .map(|p| p.has(s))
        .unwrap_or(false)
}

fn parse_time_field(v: Option<&serde_json::Value>) -> i64 {
    match v {
        Some(serde_json::Value::String(s)) => parse_rfc3339_micros(s).unwrap_or(0),
        Some(serde_json::Value::Number(n)) => n
            .as_i64()
            .map(|v| if v < 10_000_000_000 { v * 1_000_000 } else { v })
            .unwrap_or(0),
        _ => 0,
    }
}

fn parse_rfc3339_micros(s: &str) -> Option<i64> {
    // Example: 2026-12-21T04:00:00.123456789Z or +00:00 offsets.
    let bytes = s.as_bytes();
    if bytes.len() < 19 {
        return None;
    }
    let num = |a: usize, b: usize| -> Option<i64> { s.get(a..b)?.parse().ok() };
    let mut year = num(0, 4)?;
    let month = num(5, 7)?;
    let day = num(8, 10)?;
    let hour = num(11, 13)?;
    let min = num(14, 16)?;
    let sec = num(17, 19)?;
    // Days from civil (Howard Hinnant).
    if month <= 2 {
        year -= 1;
    }
    let era = if year >= 0 { year } else { year - 399 } / 400;
    let yoe = year - era * 400;
    let mp = month + if month > 2 { -3 } else { 9 };
    let doy = (153 * mp + 2) / 5 + day - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    let days = era * 146097 + doe - 719468;
    let mut micros = (days * 86400 + hour * 3600 + min * 60 + sec) * 1_000_000;
    if let Some(rest) = s.get(19..) {
        let rest = rest.strip_prefix('.').unwrap_or(rest);
        let frac_digits: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
        if !frac_digits.is_empty() {
            let mut frac = frac_digits.clone();
            while frac.len() < 6 {
                frac.push('0');
            }
            frac.truncate(6);
            micros += frac.parse::<i64>().unwrap_or(0);
        }
    }
    Some(micros)
}

// ---- catalog ----

#[allow(clippy::field_reassign_with_default)]
pub fn build_catalog(s: &StaticData) -> mygo::Catalog {
    let mut c = mygo::Catalog::default();
    c.recipes = s
        .recipes
        .values()
        .map(|r| mygo::Recipe {
            id: r.id,
            name: s.recipe_name(r.id),
            time: r.time,
            actions: r.actions,
            outputs: r
                .outputs
                .iter()
                .map(|st| OutStack {
                    item_type: st.item_type,
                    item_id: st.item_id,
                    quantity: st.quantity,
                })
                .collect(),
            inputs: r
                .inputs
                .iter()
                .map(|st| OutStack {
                    item_type: st.item_type,
                    item_id: st.item_id,
                    quantity: st.quantity,
                })
                .collect(),
        })
        .collect();
    // Normalize the recipe template to the display name the UI expects.
    for r in c.recipes.iter_mut() {
        // recipe_name already filled template; Go's Static.RecipeName fills
        // from item names, so keep both the template inputs and resolved name.
        let _ = r;
    }
    c.items = id_names(&s.items);
    c.cargo = id_names(&s.cargo);
    c.buildings = id_names(&s.buildings);
    c.placeables = id_names(&s.placeables);
    c.placeable_tags = id_names(&s.placeable_tags);
    c.placeable_tiers = s
        .placeable_tiers
        .iter()
        .map(|(&id, &value)| IDInt { id, value })
        .collect();
    c.spawn_placeables = s.spawn_placeables.iter().copied().collect();
    c.placeable_growth = s
        .placeable_growth
        .iter()
        .map(|(&id, &value)| IDBool { id, value })
        .collect();
    let mut finals: Vec<i64> = s.final_placeable_ids().into_iter().collect();
    finals.sort_unstable();
    c.placeable_final = finals;
    c.placeable_care = s
        .care_placeable_ranks()
        .into_iter()
        .map(|(id, value)| IDInt { id, value })
        .collect();
    c.resources = s
        .resources
        .iter()
        .map(|(&id, r)| Resource {
            id,
            name: r.name.clone(),
            max_health: r.max_health,
        })
        .collect();
    c.buffs = s
        .buffs
        .iter()
        .map(|(&id, b)| {
            let origins = s
                .buff_origins
                .get(&id)
                .map(|list| {
                    list.iter()
                        .map(|o| OutOrigin {
                            kind: o.kind.clone(),
                            id: o.id,
                            name: o.name.clone(),
                            chance: o.chance,
                        })
                        .collect()
                })
                .unwrap_or_default();
            Buff {
                id,
                name: b.name.clone(),
                raw_name: b.raw_name.clone(),
                buff_type: b.buff_type.clone(),
                category: b.category.clone(),
                beneficial: b.beneficial,
                icon: b.icon,
                stats: b
                    .stats
                    .iter()
                    .map(|st| OutStat {
                        r#type: st.r#type,
                        value: st.value,
                        percent: st.percent,
                    })
                    .collect(),
                origins,
            }
        })
        .collect();
    c.stat_names = id_names(&s.stat_names);
    c.constructions = s
        .constructions
        .iter()
        .map(|(&id, con)| mygo::Construction {
            id,
            name: s.construction_name(id),
            actions: con.actions,
            building_id: con.building_id,
        })
        .collect();
    c.terraforms = s
        .terraforms
        .iter()
        .map(|(&id, &value)| IDInt { id, value })
        .collect();
    c.buff_group_names = s
        .buff_group_names
        .iter()
        .map(|(key, name)| StringName {
            key: key.clone(),
            name: name.clone(),
        })
        .collect();
    c.spawn_group_labels = s
        .spawn_group_labels
        .iter()
        .map(|(key, name)| StringName {
            key: key.clone(),
            name: name.clone(),
        })
        .collect();
    c.placeable_group_labels = s
        .placeable_group_labels
        .iter()
        .map(|(key, name)| StringName {
            key: key.clone(),
            name: name.clone(),
        })
        .collect();
    c
}

fn id_names(map: &HashMap<i64, String>) -> Vec<IDName> {
    map.iter()
        .map(|(&id, name)| IDName {
            id,
            name: name.clone(),
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::value::Val;

    fn complete_static() -> StaticData {
        let mut s = StaticData::new();
        s.fetched_at = 1_000_000;
        s.items.insert(1, "A".into());
        s.cargo.insert(1, "C".into());
        s.buildings.insert(1, "B".into());
        s.placeables.insert(1, "P".into());
        s.placeable_tags.insert(1, "T".into());
        s.placeable_tiers.insert(1, 1);
        s.placeable_growth.insert(1, true);
        s.placeable_growth_transforms.insert(1, vec![2]);
        s.placeable_placed.insert(1);
        for part in STATIC_PARTS {
            s.part_versions.insert(part.name.into(), part.version);
        }
        s.resources.insert(
            1,
            ResourceInfo {
                name: "R".into(),
                max_health: 1.0,
            },
        );
        s.buffs.insert(
            1,
            BuffInfo {
                name: "Buff".into(),
                raw_name: "Buff".into(),
                category: "food".into(),
                ..Default::default()
            },
        );
        s.stat_names.insert(1, "S".into());
        s.constructions.insert(
            1,
            Construction {
                name: "C".into(),
                actions: 1,
                building_id: 1,
            },
        );
        s.terraforms.insert(1, 1);
        s.recipes.insert(
            1,
            Recipe {
                id: 1,
                name: "R".into(),
                ..Default::default()
            },
        );
        s.spawn_placeables.insert(1);
        s.buff_origins.insert(
            1,
            vec![BuffOrigin {
                kind: "food".into(),
                id: 1,
                ..Default::default()
            }],
        );
        s
    }

    #[test]
    fn stale_parts_use_per_part_schema_signatures() {
        let now = 1_000_001;
        let mut s = complete_static();
        // A part whose cache format version is missing or old is refetched.
        s.part_versions.remove("places");
        let stale = static_stale_parts(Some(&s), now, None);
        assert_eq!(
            stale.iter().map(|p| p.name).collect::<Vec<_>>(),
            vec!["places"]
        );
        let places = STATIC_PARTS.iter().find(|p| p.name == "places").unwrap();
        s.part_versions.insert("places".into(), places.version - 1);
        let stale = static_stale_parts(Some(&s), now, None);
        assert_eq!(
            stale.iter().map(|p| p.name).collect::<Vec<_>>(),
            vec!["places"]
        );
        s.part_versions.insert("places".into(), places.version);

        s.schema_sig = "new".into();
        for part in STATIC_PARTS {
            s.part_sigs.insert(part.name.into(), "new".into());
        }
        assert!(static_stale_parts(Some(&s), now, Some("new")).is_empty());

        s.part_sigs.insert("recipes".into(), "old".into());
        let stale = static_stale_parts(Some(&s), now, Some("new"));
        assert_eq!(
            stale.iter().map(|p| p.name).collect::<Vec<_>>(),
            vec!["recipes"]
        );

        // Caches written before per-part signatures fall back to schema_sig.
        s.part_sigs.clear();
        s.schema_sig = "old".into();
        assert_eq!(
            static_stale_parts(Some(&s), now, Some("new")).len(),
            STATIC_PARTS.len()
        );
    }

    fn obj(pairs: &[(&str, Val)]) -> Val {
        let mut m = HashMap::new();
        for (k, v) in pairs {
            m.insert(std::sync::Arc::from(*k), v.clone());
        }
        Val::Object(m)
    }
    fn s(v: &str) -> Val {
        Val::Str(v.to_string())
    }
    fn i(n: i64) -> Val {
        Val::Int(n)
    }
    fn f(n: f64) -> Val {
        Val::Float(n)
    }
    fn b(v: bool) -> Val {
        Val::Bool(v)
    }
    fn enum_v(tag: i64) -> Val {
        Val::Array(vec![i(tag), obj(&[])])
    }
    fn some(v: Val) -> Val {
        Val::Array(vec![i(0), v])
    }
    fn rows(table: &str, rows: Vec<Val>) -> TableRows {
        TableRows {
            table: table.into(),
            rows: rows.into_iter().map(std::sync::Arc::new).collect(),
            wire_bytes: 0,
        }
    }

    #[test]
    fn parses_nested_product_rows_and_builds_catalog() {
        let tables = vec![
            rows(
                "item_desc",
                vec![obj(&[("id", i(5)), ("name", s("Plank"))])],
            ),
            rows(
                "cargo_desc",
                vec![obj(&[("id", i(6)), ("name", s("Crate"))])],
            ),
            rows(
                "crafting_recipe_desc",
                vec![obj(&[
                    ("id", i(100)),
                    ("name", s("Make {0}")),
                    ("time_requirement", f(2.5)),
                    ("actions_required", i(4)),
                    (
                        "crafted_item_stacks",
                        Val::Array(vec![obj(&[
                            ("item_id", i(5)),
                            ("quantity", i(2)),
                            ("item_type", enum_v(0)),
                            ("durability", some(i(1))),
                        ])]),
                    ),
                    (
                        "consumed_item_stacks",
                        Val::Array(vec![obj(&[
                            ("item_id", i(6)),
                            ("quantity", i(1)),
                            ("item_type", enum_v(1)),
                            ("durability", Val::Array(vec![i(1), obj(&[])])),
                        ])]),
                    ),
                ])],
            ),
            rows(
                "buff_type_desc",
                vec![obj(&[("id", i(9)), ("name", s("Teas"))])],
            ),
            rows(
                "buff_desc",
                vec![obj(&[
                    ("id", i(42)),
                    ("description", s("Hot Tea")),
                    ("beneficial", b(true)),
                    ("icon_asset_name", s("\\u0016")),
                    ("buff_type_id", i(9)),
                    (
                        "stats",
                        Val::Array(vec![obj(&[
                            ("id", enum_v(15)),
                            ("value", f(0.1)),
                            ("is_pct", b(true)),
                        ])]),
                    ),
                ])],
            ),
            rows(
                "character_stat_desc",
                vec![obj(&[("stat_type", i(15)), ("name", s("Movement Speed"))])],
            ),
            rows(
                "food_desc",
                vec![obj(&[
                    ("item_id", i(5)),
                    (
                        "buffs",
                        Val::Array(vec![obj(&[("buff_id", i(42)), ("duration", some(i(60)))])]),
                    ),
                ])],
            ),
            rows(
                "building_desc",
                vec![obj(&[("id", i(1)), ("name", s("Forge"))])],
            ),
            rows(
                "placeable_desc",
                vec![
                    obj(&[
                        ("id", i(600)),
                        ("name", s("Rough Gem Geode")),
                        ("tag", s("Geode")),
                        ("tier", i(1)),
                    ]),
                    obj(&[
                        ("id", i(601)),
                        ("name", s("Grown Gem Geode")),
                        ("tag", s("Geode")),
                        ("tier", i(1)),
                    ]),
                ],
            ),
            rows(
                "placeable_growth_desc",
                vec![obj(&[
                    ("placeable_id", i(600)),
                    (
                        "outcomes_v_2",
                        some(Val::Array(vec![obj(&[
                            ("probability", f(1.0)),
                            ("placeable_id", i(601)),
                            ("radius_min", i(0)),
                            ("radius_max", i(0)),
                        ])])),
                    ),
                ])],
            ),
            rows(
                "placeable_interaction_desc",
                vec![obj(&[
                    ("placeable_id", i(602)),
                    ("on_destroy_spawned_placeable_id", i(0)),
                    (
                        "on_destroy_outcomes",
                        some(Val::Array(vec![obj(&[
                            ("probability", f(1.0)),
                            ("placeable_id", i(603)),
                            ("radius_min", i(0)),
                            ("radius_max", i(0)),
                        ])])),
                    ),
                ])],
            ),
            rows(
                "placeable_placement_desc",
                vec![obj(&[("id", i(1)), ("placed_placeable_id", i(601))])],
            ),
            rows(
                "extraction_recipe_desc",
                vec![obj(&[
                    ("id", i(7)),
                    (
                        "spawned_placeables",
                        some(Val::Array(vec![obj(&[
                            ("placeable_id", i(600)),
                            ("chance", f(0.5)),
                            ("radius_min", i(0)),
                            ("radius_max", i(0)),
                        ])])),
                    ),
                ])],
            ),
        ];
        let s = parse_static(&tables);
        let recipe = s.recipe(100).unwrap();
        assert_eq!(recipe.outputs.len(), 1);
        assert_eq!(recipe.outputs[0].item_id, 5);
        assert_eq!(recipe.outputs[0].quantity, 2);
        assert_eq!(recipe.outputs[0].item_type, 0);
        assert_eq!(recipe.inputs.len(), 1);
        assert_eq!(recipe.inputs[0].item_type, 1);
        assert_eq!(s.recipe_name(100), "Make Plank");
        let buff = s.buff(42).unwrap();
        assert_eq!(buff.buff_type, "Teas");
        assert_eq!(buff.icon, 0x16);
        assert_eq!(buff.stats.len(), 1);
        assert_eq!(buff.stats[0].r#type, 15);
        assert!(buff.stats[0].percent);
        assert_eq!(s.buff_origins.get(&42).unwrap().len(), 1);
        assert_eq!(s.buff_origins[&42][0].kind, "food");
        assert!(s.spawn_placeables.contains(&600));
        assert!(s.placeable_growth.get(&600) == Some(&true));
        assert_eq!(s.placeable_growth_transforms.get(&600), Some(&vec![601]));
        assert_eq!(
            s.placeable_interaction_transforms.get(&602),
            Some(&vec![603])
        );
        assert!(s.placeable_placed.contains(&601));
        assert_eq!(s.personal_spawn_ref(600).unwrap().2, "Geode");
        let cat = build_catalog(&s);
        assert!(cat.placeable_final.contains(&601));
        assert!(cat
            .recipes
            .iter()
            .any(|r| r.id == 100 && r.name == "Make Plank"));
        let cb = cat.buffs.iter().find(|b| b.id == 42).unwrap();
        assert_eq!(cb.origins.len(), 1);
        assert_eq!(cb.stats.len(), 1);
        assert_eq!(
            cat.stat_names.iter().find(|n| n.id == 15).unwrap().name,
            "Movement Speed"
        );
        assert_eq!(
            cat.placeables.iter().find(|p| p.id == 600).unwrap().name,
            "Rough Gem Geode"
        );
    }

    #[test]
    fn static_cache_roundtrip_keeps_all_fields() {
        let dir =
            std::env::temp_dir().join(format!("bitcraft-static-cache-test-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("roundtrip.json");
        let mut s = complete_static();
        s.fetched_at = 1_700_000_000_000_000;
        s.schema_sig = "sig".into();
        s.parts.insert("items".into(), s.fetched_at);
        s.part_sigs.insert("items".into(), "sig".into());
        if let Some(r) = s.recipes.get_mut(&1) {
            r.time = 2.5;
            r.actions = 4;
            r.outputs.push(Stack {
                item_type: 1,
                item_id: 1,
                quantity: 2,
            });
            r.inputs.push(Stack {
                item_type: 0,
                item_id: 2,
                quantity: 3,
            });
        }
        if let Some(b) = s.buffs.get_mut(&1) {
            b.beneficial = true;
            b.icon = 0x16;
            b.stats.push(BuffStat {
                r#type: 7,
                value: 0.25,
                percent: true,
            });
        }
        save_static_cache(&path, &s).unwrap();
        let loaded = load_static_cache(&path).unwrap();
        assert_eq!(loaded, s);
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn static_cache_reads_legacy_timestamp_and_spawn_shape() {
        let dir = std::env::temp_dir().join(format!(
            "bitcraft-static-legacy-test-{}",
            std::process::id()
        ));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("legacy.json");
        let text = r#"{
            "fetched_at":"2026-12-21T04:00:00.000000Z",
            "schema_sig":"old",
            "parts":{"items":"2026-12-21T04:00:00.000000Z"},
            "items":{"5":"Plank"},
            "spawn_placeables":{"600":true,"601":false},
            "buffs":{"1":{"name":"B","icon":"a"}},
            "recipes":{"100":{"name":"Make {0}","time":2.5,"actions":4,"outputs":[{"item_type":1,"item_id":5,"quantity":2}],"inputs":[]}}
        }"#;
        std::fs::write(&path, text).unwrap();
        let loaded = load_static_cache(&path).unwrap();
        let expected = parse_rfc3339_micros("2026-12-21T04:00:00.000000Z").unwrap();
        assert_eq!(loaded.fetched_at, expected);
        assert_eq!(loaded.parts.get("items"), Some(&expected));
        assert_eq!(loaded.schema_sig, "old");
        assert!(loaded.part_versions.is_empty());
        assert_eq!(loaded.items.get(&5).map(String::as_str), Some("Plank"));
        assert!(loaded.spawn_placeables.contains(&600));
        assert!(!loaded.spawn_placeables.contains(&601));
        assert_eq!(loaded.buffs.get(&1).unwrap().icon, 'a' as i32);
        let recipe = loaded.recipes.get(&100).unwrap();
        assert_eq!(recipe.id, 100);
        assert_eq!(recipe.name, "Make {0}");
        assert_eq!(recipe.outputs.len(), 1);
        assert_eq!(recipe.outputs[0].quantity, 2);
        assert!(loaded.inputs_empty_for_test());
        let _ = std::fs::remove_dir_all(&dir);
    }

    impl StaticData {
        fn inputs_empty_for_test(&self) -> bool {
            self.recipes.values().all(|r| r.inputs.is_empty())
        }
    }
}
