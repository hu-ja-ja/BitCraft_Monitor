//! Static game data model, localization, catalog generation and fetch/parse.

use crate::value::{enum_index, option_value, to_bool, to_f64, to_i64, Val};
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet};

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Stack {
    pub item_type: i64,
    pub item_id: i64,
    pub quantity: i64,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Recipe {
    pub id: i64,
    pub name: String,
    pub time: f64,
    pub actions: i64,
    pub outputs: Vec<Stack>,
    pub inputs: Vec<Stack>,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct ResourceInfo {
    pub name: String,
    pub max_health: f64,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Construction {
    pub name: String,
    pub actions: i64,
    pub building_id: i64,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct BuffStat {
    pub r#type: i64,
    pub value: f64,
    pub percent: bool,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct BuffOrigin {
    pub kind: String,
    pub id: i64,
    pub name: String,
    pub chance: f64,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct BuffInfo {
    pub name: String,
    pub raw_name: String,
    pub buff_type: String,
    pub category: String,
    pub beneficial: bool,
    #[serde(deserialize_with = "de_icon")]
    pub icon: i32,
    pub stats: Vec<BuffStat>,
}

fn de_icon<'de, D>(deserializer: D) -> Result<i32, D::Error>
where
    D: serde::Deserializer<'de>,
{
    let value = serde_json::Value::deserialize(deserializer)?;
    Ok(match value {
        serde_json::Value::Number(n) => n.as_i64().unwrap_or(0) as i32,
        serde_json::Value::String(s) => s.chars().next().map(|c| c as i32).unwrap_or(0),
        _ => 0,
    })
}

#[derive(Clone, Debug, Default, PartialEq)]
pub struct StaticData {
    pub fetched_at: i64,
    pub schema_sig: String,
    pub parts: HashMap<String, i64>,
    pub part_sigs: HashMap<String, String>,
    pub part_versions: HashMap<String, u32>,
    pub recipes: HashMap<i64, Recipe>,
    pub items: HashMap<i64, String>,
    pub cargo: HashMap<i64, String>,
    pub buildings: HashMap<i64, String>,
    pub placeables: HashMap<i64, String>,
    pub placeable_tags: HashMap<i64, String>,
    pub placeable_tiers: HashMap<i64, i64>,
    pub placeable_placed: HashSet<i64>,
    pub spawn_placeables: HashSet<i64>,
    pub placeable_growth: HashMap<i64, bool>,
    pub resources: HashMap<i64, ResourceInfo>,
    pub buffs: HashMap<i64, BuffInfo>,
    pub buff_origins: HashMap<i64, Vec<BuffOrigin>>,
    pub stat_names: HashMap<i64, String>,
    pub constructions: HashMap<i64, Construction>,
    pub terraforms: HashMap<i64, i64>,
    pub buff_group_names: HashMap<String, String>,
    pub spawn_group_labels: HashMap<String, String>,
    pub placeable_group_labels: HashMap<String, String>,
    // placeable_growth_transforms and placeable_interaction_transforms map a
    // placeable descriptor to the other placeables it can become when it
    // finishes growing or is interacted with.
    pub placeable_growth_transforms: HashMap<i64, Vec<i64>>,
    pub placeable_interaction_transforms: HashMap<i64, Vec<i64>>,
    pub placeable_interaction_verbs: HashMap<i64, String>,
}

pub const BUFF_CATEGORIES: [&str; 7] = [
    "food", "elixir", "potion", "work", "combat", "debuff", "other",
];

pub fn classify_buff(name: &str, type_name: &str, beneficial: bool) -> String {
    if !beneficial {
        return "debuff".to_string();
    }
    let hay = format!("{} {}", type_name, name).to_lowercase();
    let has = |words: &[&str]| words.iter().any(|w| hay.contains(w));
    if has(&["food", "tea", "stash", "pie", "fruit", "soup"]) {
        return "food".into();
    }
    if has(&["potion", "antidote"]) {
        return "potion".into();
    }
    if has(&["elixir", "flask"]) {
        return "elixir".into();
    }
    if has(&[
        "combat",
        "armor",
        "arrow",
        "bleed",
        "crossbow",
        "dagger",
        "sword",
        "shield",
        "accuracy",
        "blind",
        "damage",
        "strike",
        "slam",
        "sentinel",
        "stump",
        "poison mushroom",
        "umbura",
        "smash",
        "debilitating",
        "grievous",
        "boss",
        "crab",
        "berserk",
        "enrage",
        "wound",
        "weakness",
    ]) {
        return "combat".into();
    }
    if has(&[
        "action speed",
        "mining",
        "digging",
        "fishing",
        "reel in",
        "charm",
        "instrument",
        "forestry",
        "smithing",
        "leatherworking",
        "tailoring",
        "carpentry",
        "masonry",
        "scholar",
        "farming",
        "foraging",
        "hunting",
        "let it run",
        "hewing",
        "heavy swing",
        "tree of wisdom",
        "wonder buffs",
        "quarry",
        "chopping",
    ]) {
        return "work".into();
    }
    "other".to_string()
}

const BUFF_TIER_PREFIXES: [&str; 13] = [
    "High Quality ",
    "Basic ",
    "Simple ",
    "Rough ",
    "Sturdy ",
    "Fine ",
    "Exquisite ",
    "Infused ",
    "Magnificent ",
    "Ornate ",
    "Peerless ",
    "Pristine ",
    "Flawless ",
];

fn is_buff_roman(tok: &str) -> bool {
    matches!(
        tok,
        "I" | "II" | "III" | "IV" | "V" | "VI" | "VII" | "VIII" | "IX" | "X"
    )
}

fn is_buff_t_suffix(tok: &str) -> bool {
    if tok.len() < 2 || !tok.starts_with('T') {
        return false;
    }
    tok[1..].bytes().all(|b| b.is_ascii_digit())
}

pub fn strip_buff_variant_suffix(name: &str) -> String {
    let name = name.trim();
    if let Some(stripped) = name.strip_suffix(')') {
        if let Some(i) = name.rfind(" (") {
            if is_buff_roman(&name[i + 2..name.len() - 1]) {
                return name[..i].trim().to_string();
            }
            let _ = stripped;
        }
    }
    if let Some(i) = name.rfind(' ') {
        let tok = &name[i + 1..];
        if is_buff_roman(tok) || is_buff_t_suffix(tok) {
            return name[..i].trim().to_string();
        }
    }
    name.to_string()
}

/// buffBaseName folds level, tier and trailing numeral variants into the
/// family's source name.
pub fn buff_base_name(raw: &str) -> (String, bool, bool) {
    let mut name = raw.trim().to_string();
    let mut has_level = false;
    let mut has_tier = false;
    if let Some(rest) = name.strip_prefix("Level ") {
        let bytes = rest.as_bytes();
        let mut i = 0;
        while i < bytes.len() && bytes[i].is_ascii_digit() {
            i += 1;
        }
        if i > 0 && i < bytes.len() && bytes[i] == b' ' {
            name = rest[i + 1..].trim().to_string();
            has_level = true;
        }
    }
    if let Some(rest) = name.strip_prefix("Deluxe ") {
        name = rest.to_string();
    }
    for prefix in BUFF_TIER_PREFIXES {
        if let Some(rest) = name.strip_prefix(prefix) {
            name = rest.to_string();
            has_tier = true;
            break;
        }
    }
    name = strip_buff_variant_suffix(&name);
    if name.ends_with(" Pie") {
        name = "Pie".into();
    } else if name.ends_with(" Popsicle") {
        name = "Popsicle".into();
    } else if name.ends_with(" Uggo") {
        name = "Uggo".into();
    } else if name.starts_with("Enormous ") && name.ends_with(" Inspiration") {
        name = "Enormous Inspiration".into();
    } else if name.starts_with("Rumbagh's ") && name.ends_with(" Contract") {
        name = "Rumbagh's Contracts".into();
    } else if name.starts_with("Emperor's Gift of ") {
        name = "Emperor's Gift".into();
    } else if name.starts_with("Ancient ") && name.ends_with(" Inspiration") {
        name = "Ancient Knowledge".into();
    } else if name.ends_with(" Energy") {
        name = "Energy".into();
    } else if matches!(
        name.as_str(),
        "Crushed Armor"
            | "Cracked Armor"
            | "Smash Armor"
            | "Exposed Weakness"
            | "Debilitating Strike"
    ) {
        name = "Armor Reduction".into();
    } else if matches!(
        name.as_str(),
        "Bleed" | "Poisoned" | "Grievous Wound" | "Deep Bite" | "Open Wound" | "Limb Slash"
    ) {
        name = "Wounds".into();
    } else if matches!(
        name.as_str(),
        "AccuracyDown" | "Leg Shot" | "Crab Blind" | "Webbed" | "MovementSpeedDown"
    ) {
        name = "Impairments".into();
    }
    (name, has_level, has_tier)
}

pub fn buff_family_base(b: &BuffInfo) -> (String, bool, bool) {
    let raw = raw_buff_name(b);
    let (mut base, has_level, has_tier) = buff_base_name(raw);
    let bt = b.buff_type.as_str();
    if bt == "Teas" {
        base = "Teas".into();
    } else if bt == "Wonder Buffs" {
        base = "Wonder Buffs".into();
    } else if bt == "Arrows" {
        base = "Arrows".into();
    } else if bt.contains("Charm") {
        base = "Charms".into();
    } else if bt.contains("Instrument") {
        base = "Instruments".into();
    } else if bt.contains("Rez Sickness") {
        base = "Rez Sickness".into();
    } else if matches!(
        bt,
        "Combat Armor Bonus" | "Combat Armor Bonus, Slow" | "Shield Block" | "Crab Armor Up"
    ) {
        base = "Defense Buffs".into();
    } else if bt == "Smithing Damage Buff" {
        base = "Smithing Damage".into();
    }
    (base, has_level, has_tier)
}

pub fn raw_buff_name(b: &BuffInfo) -> &str {
    if !b.raw_name.is_empty() {
        &b.raw_name
    } else {
        &b.name
    }
}

pub fn buff_slug(s: &str) -> String {
    let mut out = String::new();
    let mut dash = false;
    for r in s.chars() {
        if r.is_alphanumeric() {
            if dash && !out.is_empty() {
                out.push('-');
            }
            for c in r.to_lowercase() {
                out.push(c);
            }
            dash = false;
        } else {
            dash = true;
        }
    }
    out
}

pub fn normalize_buff_category(cat: &str) -> String {
    if BUFF_CATEGORIES.contains(&cat) {
        cat.to_string()
    } else {
        "other".to_string()
    }
}

pub fn buff_category_of(b: &BuffInfo) -> String {
    if !b.category.is_empty() {
        return normalize_buff_category(&b.category);
    }
    normalize_buff_category(&classify_buff(&b.name, &b.buff_type, b.beneficial))
}

pub fn buff_family_key(id: i64, b: &BuffInfo) -> String {
    let (base, _, _) = buff_family_base(b);
    let slug = buff_slug(&base);
    if slug.is_empty() {
        return format!("buff:{id}");
    }
    format!("buff:{}:{slug}", buff_category_of(b))
}

// Spawn constants ported from spawns.go.
pub fn gypsite_pits() -> &'static HashMap<i64, i64> {
    use std::sync::OnceLock;
    static MAP: OnceLock<HashMap<i64, i64>> = OnceLock::new();
    MAP.get_or_init(|| {
        HashMap::from([
            (938536485, 974225980),
            (1450830612, 889481955),
            (45429119, 640884139),
            (93502474, 1999373592),
            (1997096210, 1644972108),
            (214913961, 1324294934),
            (1047539391, 100197889),
            (100555377, 1536772145),
            (1333399073, 60513246),
            (209048760, 1636401484),
        ])
    })
}

// The active-inactive mapping above must match spawns.go exactly.
pub fn spawn_buildings() -> &'static HashMap<i64, i64> {
    use std::sync::OnceLock;
    static MAP: OnceLock<HashMap<i64, i64>> = OnceLock::new();
    MAP.get_or_init(|| {
        HashMap::from([
            (1829010548, 1),
            (831323007, 2),
            (2081797170, 3),
            (1016042945, 4),
            (922169463, 5),
            (920357513, 6),
            (1858602824, 7),
            (1385132431, 8),
            (567568259, 9),
            (1726224479, 10),
        ])
    })
}

pub const SPAWN_GROUP_GYPSITE: &str = "gypsite_pit";
pub const SPAWN_GROUP_MUD_HOLE: &str = "mud_hole";

pub fn spawn_label_sources(group: &str) -> Option<&'static str> {
    match group {
        "Geode" => Some("Rough Gem Geode"),
        "Magnetic Rock" => Some("Rough Magnetic Rock Chunk"),
        "Trophy Fish" => Some("Trophy Fish"),
        SPAWN_GROUP_GYPSITE => Some("Rough Gypsite Pit"),
        SPAWN_GROUP_MUD_HOLE => Some("Basic Mud Hole"),
        _ => None,
    }
}

pub fn retired_spawn_group(group: &str) -> bool {
    matches!(
        group,
        "Summer Shell" | "Forageable" | "Treasure" | "Wild Equous" | "Ore" | "Rare Tree Drop"
    )
}

impl StaticData {
    pub fn new() -> Self {
        Self::default()
    }

    // record_placeable_transition remembers that source turns into another
    // placeable descriptor; self and zero targets do not count.
    pub fn record_placeable_transition(
        map: &mut HashMap<i64, Vec<i64>>,
        source: i64,
        targets: &[i64],
    ) {
        let mut valid: Vec<i64> = targets
            .iter()
            .copied()
            .filter(|&target| target != 0 && target != source)
            .collect();
        if valid.is_empty() {
            return;
        }
        let list = map.entry(source).or_default();
        for target in valid.drain(..) {
            if !list.contains(&target) {
                list.push(target);
            }
        }
    }

    // final_placeable_ids returns the descriptors that are completed forms.
    // Sources of a transition are intermediate states, so only terminal
    // descriptors stay. Repeatable placeables cycle back on interaction and
    // never reach a terminal; their completed form is the growth outcome.
    pub fn final_placeable_ids(&self) -> HashSet<i64> {
        let mut outgoing: HashMap<i64, Vec<i64>> = HashMap::new();
        for (source, targets) in self
            .placeable_growth_transforms
            .iter()
            .chain(self.placeable_interaction_transforms.iter())
        {
            outgoing
                .entry(*source)
                .or_default()
                .extend(targets.iter().copied());
        }
        let mut reverse: HashMap<i64, Vec<i64>> = HashMap::new();
        let mut incoming: HashSet<i64> = HashSet::new();
        for (source, targets) in &outgoing {
            for target in targets {
                reverse.entry(*target).or_default().push(*source);
                incoming.insert(*target);
            }
        }
        let reachable = |id: &i64| {
            self.placeable_placed.contains(id)
                || self.spawn_placeables.contains(id)
                || self.placeable_growth_transforms.contains_key(id)
                || incoming.contains(id)
        };
        let mut reaches_terminal: HashSet<i64> = self
            .placeables
            .keys()
            .copied()
            .filter(|id| outgoing.get(id).is_none_or(|list| list.is_empty()))
            .collect();
        let mut queue: Vec<i64> = reaches_terminal.iter().copied().collect();
        while let Some(id) = queue.pop() {
            if let Some(prev) = reverse.get(&id) {
                for &source in prev {
                    if self.placeables.contains_key(&source) && reaches_terminal.insert(source) {
                        queue.push(source);
                    }
                }
            }
        }
        let growth_targets: HashSet<i64> = self
            .placeable_growth_transforms
            .values()
            .flatten()
            .copied()
            .collect();
        self.placeables
            .keys()
            .copied()
            .filter(|id| {
                if !reachable(id) {
                    return false;
                }
                let terminal = outgoing.get(id).is_none_or(|list| list.is_empty());
                if terminal {
                    return true;
                }
                if reaches_terminal.contains(id) {
                    return false;
                }
                growth_targets.contains(id)
            })
            .collect()
    }

    // care_placeable_ranks returns the tameable-animal states that need care
    // (hungry, thirsty or sick) in lifecycle order. Higher ranks mean later
    // states; normal completed animals sort after care states.
    pub fn care_placeable_ranks(&self) -> Vec<(i64, i64)> {
        let mut out: Vec<(i64, i64)> = self
            .placeables
            .keys()
            .copied()
            .filter(|id| {
                self.placeable_tags.get(id).map(String::as_str) == Some("Tameable Animal")
                    && self.placeable_interaction_transforms.contains_key(id)
            })
            .map(|id| {
                let rank = match self
                    .placeable_interaction_verbs
                    .get(&id)
                    .map(String::as_str)
                    .unwrap_or("")
                {
                    "Feed" => 1,
                    "Give Water" => 2,
                    "Give Medicine" => 3,
                    _ => 4,
                };
                (id, rank)
            })
            .collect();
        out.sort_unstable();
        out
    }

    pub fn recipe(&self, id: i64) -> Option<&Recipe> {
        self.recipes.get(&id)
    }

    pub fn recipe_name(&self, id: i64) -> String {
        let Some(r) = self.recipe(id) else {
            return String::new();
        };
        let mut name = r.name.clone();
        for i in 0..4 {
            let repl = match i {
                0 => self.first_stack_name(&r.outputs),
                1 => self.first_stack_name(&r.inputs),
                _ => {
                    if r.outputs.len() > i {
                        self.stack_name(&r.outputs[i])
                    } else if r.inputs.len() > i - 1 {
                        self.stack_name(&r.inputs[i - 1])
                    } else {
                        String::new()
                    }
                }
            };
            if !repl.is_empty() {
                name = name.replace(&format!("{{{i}}}"), &repl);
            }
        }
        if name.contains('{') {
            let out = self.first_stack_name(&r.outputs);
            if !out.is_empty() {
                name = out;
            }
        }
        name
    }

    fn first_stack_name(&self, stacks: &[Stack]) -> String {
        stacks
            .first()
            .map(|s| self.stack_name(s))
            .unwrap_or_default()
    }

    fn stack_name(&self, st: &Stack) -> String {
        if st.item_type == 1 {
            if let Some(n) = self.cargo.get(&st.item_id) {
                if !n.is_empty() {
                    return n.clone();
                }
            }
            return self.items.get(&st.item_id).cloned().unwrap_or_default();
        }
        if let Some(n) = self.items.get(&st.item_id) {
            if !n.is_empty() {
                return n.clone();
            }
        }
        self.cargo.get(&st.item_id).cloned().unwrap_or_default()
    }

    pub fn building_name(&self, id: i64) -> String {
        self.buildings.get(&id).cloned().unwrap_or_default()
    }

    pub fn placeable_name(&self, id: i64) -> String {
        self.placeables.get(&id).cloned().unwrap_or_default()
    }

    pub fn construction(&self, id: i64) -> Option<&Construction> {
        self.constructions.get(&id)
    }

    pub fn construction_name(&self, id: i64) -> String {
        let Some(c) = self.construction(id) else {
            return String::new();
        };
        let n = self.building_name(c.building_id);
        if !n.is_empty() {
            n
        } else {
            c.name.clone()
        }
    }

    pub fn terraform_actions(&self, difference: i64) -> i64 {
        self.terraforms.get(&difference).copied().unwrap_or(0)
    }

    pub fn resource(&self, id: i64) -> Option<&ResourceInfo> {
        self.resources.get(&id)
    }

    pub fn buff(&self, id: i64) -> Option<&BuffInfo> {
        self.buffs.get(&id)
    }

    pub fn stat_name(&self, id: i64) -> String {
        self.stat_names.get(&id).cloned().unwrap_or_default()
    }

    pub fn spawn_data_ready(&self) -> bool {
        !self.spawn_placeables.is_empty()
    }

    pub fn spawn_placeable(&self, id: i64) -> bool {
        if !self.spawn_placeables.contains(&id) {
            return false;
        }
        let tag = self
            .placeable_tags
            .get(&id)
            .map(String::as_str)
            .unwrap_or("");
        !retired_spawn_group(tag)
    }

    pub fn personal_spawn_ref(&self, id: i64) -> Option<(String, i64, String)> {
        if !self.spawn_placeable(id) {
            return None;
        }
        let group = self
            .placeable_tags
            .get(&id)
            .cloned()
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| "Other".to_string());
        Some(("placeable".into(), id, group))
    }

    pub fn localized(&self, tr: &dyn Fn(&str) -> String) -> StaticData {
        let mut out = self.clone();
        out.spawn_group_labels = self.localized_spawn_labels(tr);
        out.placeable_group_labels = self
            .placeable_tags
            .values()
            .map(|tag| (tag.clone(), tr(tag)))
            .collect();
        for r in out.recipes.values_mut() {
            r.name = tr(&r.name);
        }
        for v in out.items.values_mut() {
            *v = tr(v);
        }
        for v in out.cargo.values_mut() {
            *v = tr(v);
        }
        for v in out.buildings.values_mut() {
            *v = tr(v);
        }
        for v in out.placeables.values_mut() {
            *v = tr(v);
        }
        for r in out.resources.values_mut() {
            r.name = tr(&r.name);
        }
        for b in out.buffs.values_mut() {
            b.name = tr(&b.name);
        }
        out.buff_group_names = self.buff_group_names(tr);
        for origins in out.buff_origins.values_mut() {
            for o in origins {
                if !o.name.is_empty() {
                    o.name = tr(&o.name);
                }
            }
        }
        for v in out.stat_names.values_mut() {
            *v = tr(v);
        }
        for c in out.constructions.values_mut() {
            c.name = tr(&c.name);
        }
        out
    }

    fn buff_group_names(&self, tr: &dyn Fn(&str) -> String) -> HashMap<String, String> {
        let mut out = HashMap::new();
        for (id, b) in &self.buffs {
            if b.name.is_empty() {
                continue;
            }
            let key = buff_family_key(*id, b);
            if out.contains_key(&key) {
                continue;
            }
            let (base, _, _) = buff_family_base(b);
            let translated = tr(&base);
            let standalone = standalone_buff_family(&base);
            if !translated.is_empty() && (translated != base || standalone) {
                out.insert(key, translated);
            }
        }
        out
    }

    fn localized_spawn_labels(&self, tr: &dyn Fn(&str) -> String) -> HashMap<String, String> {
        let mut out: HashMap<String, String> = HashMap::new();
        let groups = [
            "Geode",
            "Magnetic Rock",
            "Trophy Fish",
            SPAWN_GROUP_GYPSITE,
            SPAWN_GROUP_MUD_HOLE,
        ];
        for group in groups {
            if group == "Trophy Fish" {
                out.insert(group.into(), tr(spawn_label_sources(group).unwrap_or("")));
                continue;
            }
            let mut names: Vec<String> = Vec::new();
            match group {
                "Geode" | "Magnetic Rock" => {
                    for id in &self.spawn_placeables {
                        if !self.spawn_placeable(*id) {
                            continue;
                        }
                        if self.placeable_tags.get(id).map(String::as_str) == Some(group) {
                            if let Some(name) = self.placeables.get(id) {
                                if !name.is_empty() {
                                    names.push(tr(name));
                                }
                            }
                        }
                    }
                }
                SPAWN_GROUP_GYPSITE => {
                    for active in gypsite_pits().values() {
                        if let Some(res) = self.resources.get(active) {
                            if !res.name.is_empty() {
                                names.push(tr(&res.name));
                            }
                        }
                    }
                }
                SPAWN_GROUP_MUD_HOLE => {
                    for id in spawn_buildings().keys() {
                        if let Some(name) = self.buildings.get(id) {
                            if !name.is_empty() {
                                names.push(tr(name));
                            }
                        }
                    }
                }
                _ => {}
            }
            names.sort();
            let mut label = common_name_base(&names);
            if label.is_empty() {
                label = tr(spawn_label_sources(group).unwrap_or(""));
            }
            out.insert(group.into(), label);
        }
        for id in &self.spawn_placeables {
            if !self.spawn_placeable(*id) {
                continue;
            }
            let group = self
                .placeable_tags
                .get(id)
                .map(String::as_str)
                .unwrap_or("");
            if group.is_empty() || groups.contains(&group) {
                continue;
            }
            out.entry(group.to_string()).or_insert_with(|| tr(group));
        }
        out
    }
}

fn standalone_buff_family(base: &str) -> bool {
    matches!(
        base,
        "Pie"
            | "Popsicle"
            | "Uggo"
            | "Enormous Inspiration"
            | "Rumbagh's Contracts"
            | "Emperor's Gift"
            | "Ancient Knowledge"
            | "Energy"
            | "Teas"
            | "Wonder Buffs"
            | "Arrows"
            | "Charms"
            | "Instruments"
            | "Rez Sickness"
            | "Defense Buffs"
            | "Smithing Damage"
            | "Armor Reduction"
            | "Wounds"
            | "Impairments"
    )
}

pub fn common_name_base(names: &[String]) -> String {
    if names.len() < 2 {
        return String::new();
    }
    let pre = trim_prefix_word(&common_prefix(names));
    let suf = trim_suffix_word(&common_suffix(names));
    let pre = if pre.chars().count() < 2 {
        String::new()
    } else {
        pre
    };
    let suf = if suf.chars().count() < 2 {
        String::new()
    } else {
        suf
    };
    let mut label = match (pre.is_empty(), suf.is_empty()) {
        (false, false) => {
            if pre.contains(&suf) {
                pre
            } else if suf.contains(&pre) {
                suf
            } else {
                format!("{pre} {suf}")
            }
        }
        (false, true) => pre,
        (true, false) => suf,
        (true, true) => return String::new(),
    };
    label = label.trim().to_string();
    if label.is_empty() {
        return String::new();
    }
    let mut chars: Vec<char> = label.chars().collect();
    chars[0] = chars[0].to_uppercase().next().unwrap_or(chars[0]);
    chars.into_iter().collect()
}

fn common_prefix(names: &[String]) -> String {
    let mut chars: Vec<char> = names[0].chars().collect();
    for name in &names[1..] {
        let other: Vec<char> = name.chars().collect();
        let n = chars.len().min(other.len());
        let mut i = 0;
        while i < n && chars[i] == other[i] {
            i += 1;
        }
        chars.truncate(i);
        if chars.is_empty() {
            return String::new();
        }
    }
    chars.into_iter().collect()
}

fn common_suffix(names: &[String]) -> String {
    let rev: Vec<String> = names.iter().map(|n| n.chars().rev().collect()).collect();
    let mut r: Vec<char> = common_prefix(&rev).chars().collect();
    r.reverse();
    r.into_iter().collect()
}

fn trim_prefix_word(s: &str) -> String {
    let s = match s.rfind([' ', '\t', '-', '_', ',', '.', ';', ':']) {
        Some(i) => &s[..i],
        None => s,
    };
    s.trim_matches([' ', '\t', '-', '_', ',', '.', ';', ':'])
        .to_string()
}

fn trim_suffix_word(s: &str) -> String {
    let s = match s.find([' ', '\t', '-', '_', ',', '.', ';', ':']) {
        Some(i) => &s[i + 1..],
        None => s,
    };
    s.trim_matches([' ', '\t', '-', '_', ',', '.', ';', ':'])
        .to_string()
}

// Helpers for parsing static rows.
pub fn parse_icon(s: &str) -> i32 {
    if s.is_empty() {
        return 0;
    }
    if let Some(hex) = s.strip_prefix("\\u") {
        if let Ok(n) = i64::from_str_radix(hex, 16) {
            return n as i32;
        }
    }
    let mut chars = s.chars();
    let first = chars.next();
    if chars.next().is_none() {
        if let Some(c) = first {
            return c as i32;
        }
    }
    0
}

pub fn parse_stacks(v: Option<&Val>) -> Vec<Stack> {
    let Some(arr) = v.and_then(|v| v.as_array()) else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for raw in arr {
        let (item_id, qty, typ) = if let Some(obj) = raw.as_object() {
            (
                to_i64(obj.get("item_id")),
                to_i64(obj.get("quantity")).unwrap_or(0),
                enum_index(obj.get("item_type")).unwrap_or(0),
            )
        } else if let Some(fields) = raw.as_array() {
            if fields.len() < 3 {
                continue;
            }
            (
                to_i64(fields.first()),
                to_i64(fields.get(1)).unwrap_or(0),
                enum_index(fields.get(2)).unwrap_or(0),
            )
        } else {
            continue;
        };
        let Some(item_id) = item_id else {
            continue;
        };
        out.push(Stack {
            item_type: typ,
            item_id,
            quantity: qty,
        });
    }
    out
}

pub fn parse_buff_stats(v: Option<&Val>) -> Vec<BuffStat> {
    let Some(list) = v.and_then(|v| v.as_array()) else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for raw in list {
        let (typ, value, pct) = if let Some(obj) = raw.as_object() {
            (
                enum_index(obj.get("id"))
                    .or_else(|| to_i64(obj.get("id")))
                    .unwrap_or(0),
                to_f64(obj.get("value")),
                to_bool(obj.get("is_pct"))
                    .or_else(|| to_bool(obj.get("percent")))
                    .unwrap_or(false),
            )
        } else if let Some(fields) = raw.as_array() {
            if fields.len() < 3 {
                continue;
            }
            (
                enum_index(fields.first())
                    .or_else(|| to_i64(fields.first()))
                    .unwrap_or(0),
                to_f64(fields.get(1)),
                to_bool(fields.get(2)).unwrap_or(false),
            )
        } else {
            continue;
        };
        let Some(value) = value else {
            continue;
        };
        out.push(BuffStat {
            r#type: typ,
            value,
            percent: pct,
        });
    }
    out
}

pub fn parse_buff_ids(v: Option<&Val>) -> Vec<i64> {
    let Some(arr) = v.and_then(|v| v.as_array()) else {
        return Vec::new();
    };
    if arr.is_empty() {
        return Vec::new();
    }
    if let Some(id) = to_i64(arr.first()) {
        return vec![id];
    }
    let mut out = Vec::new();
    for raw in arr {
        if let Some(obj) = raw.as_object() {
            if let Some(id) = to_i64(obj.get("buff_id")) {
                out.push(id);
            }
        } else if let Some(pair) = raw.as_array() {
            if let Some(id) = to_i64(pair.first()) {
                out.push(id);
            }
        }
    }
    out
}

pub fn parse_spawned_placeables(v: Option<&Val>) -> Vec<i64> {
    let Some(payload) = option_value(v) else {
        return Vec::new();
    };
    let Some(list) = payload.as_array() else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for raw in list {
        let (id, chance) = if let Some(obj) = raw.as_object() {
            (to_i64(obj.get("placeable_id")), to_f64(obj.get("chance")))
        } else if let Some(fields) = raw.as_array() {
            if fields.is_empty() {
                continue;
            }
            (to_i64(fields.first()), to_f64(fields.get(1)))
        } else {
            continue;
        };
        if let Some(chance) = chance {
            if chance <= 0.0 {
                continue;
            }
        }
        if let Some(id) = id {
            if id != 0 {
                out.push(id);
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn care_placeable_ranks_follow_lifecycle_order() {
        let mut s = StaticData::new();
        s.placeables.insert(1, "Hungry Sagi Bird".into());
        s.placeables.insert(2, "Thirsty Sagi Bird".into());
        s.placeables.insert(3, "Sick Sagi Bird".into());
        s.placeables.insert(4, "Growing Sagi Bird".into());
        s.placeables.insert(5, "Trapped Nubi Goat".into());
        for id in [1, 2, 3, 4] {
            s.placeable_tags.insert(id, "Tameable Animal".into());
        }
        s.placeable_tags.insert(5, "Traps".into());
        s.placeable_interaction_transforms.insert(1, vec![4]);
        s.placeable_interaction_transforms.insert(2, vec![4]);
        s.placeable_interaction_transforms.insert(3, vec![4]);
        s.placeable_interaction_transforms.insert(5, vec![4]);
        s.placeable_interaction_verbs.insert(1, "Feed".into());
        s.placeable_interaction_verbs.insert(2, "Give Water".into());
        s.placeable_interaction_verbs
            .insert(3, "Give Medicine".into());
        assert_eq!(s.care_placeable_ranks(), vec![(1, 1), (2, 2), (3, 3)]);
    }

    #[test]
    fn final_placeable_ids_require_a_reachable_final_form() {
        let mut s = StaticData::new();
        for id in [10, 11, 12, 13] {
            s.placeables.insert(id, format!("P{id}"));
        }
        s.placeable_growth_transforms.insert(10, vec![11]);
        s.placeable_placed.insert(10);
        // 11 is the terminal growth target; 12 is unreachable; 13 is a
        // non-terminal intermediate state.
        s.placeable_interaction_transforms.insert(13, vec![11]);
        let finals = s.final_placeable_ids();
        assert!(finals.contains(&11));
        assert!(!finals.contains(&10));
        assert!(!finals.contains(&12));
        assert!(!finals.contains(&13));
    }

    #[test]
    fn localized_placeable_group_labels_follow_translation() {
        let mut s = StaticData::new();
        s.placeable_tags.insert(1, "Farmed Crop".into());
        s.placeable_tags.insert(2, "Forageable".into());
        let tr = |text: &str| match text {
            "Farmed Crop" => "栽培作物".to_string(),
            "Forageable" => "採集物".to_string(),
            other => other.to_string(),
        };
        let out = s.localized(&tr);
        assert_eq!(
            out.placeable_group_labels
                .get("Farmed Crop")
                .map(String::as_str),
            Some("栽培作物")
        );
        assert_eq!(
            out.placeable_group_labels
                .get("Forageable")
                .map(String::as_str),
            Some("採集物")
        );
        assert_eq!(
            out.placeable_tags.get(&1).map(String::as_str),
            Some("Farmed Crop")
        );
    }
}

pub fn outcome_placeable_ids(v: Option<&Val>) -> Vec<i64> {
    let Some(payload) = option_value(v) else {
        return Vec::new();
    };
    let Some(outcomes) = payload.as_array() else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for raw in outcomes {
        let id = if let Some(obj) = raw.as_object() {
            to_i64(obj.get("placeable_id"))
        } else if let Some(fields) = raw.as_array() {
            if fields.len() < 2 {
                continue;
            }
            to_i64(fields.get(1))
        } else {
            continue;
        };
        if let Some(id) = id {
            if id != 0 {
                out.push(id);
            }
        }
    }
    out
}
