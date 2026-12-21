//! Dynamic row values shared by the schema-driven BSATN decoder, the row
//! store and the derived-state code.

use std::collections::HashMap;

pub type Row = Val;

#[derive(Clone, Debug, PartialEq)]
pub enum Val {
    Null,
    Bool(bool),
    Int(i64),
    UInt(u64),
    Float(f64),
    Str(String),
    Array(Vec<Val>),
    Object(HashMap<String, Val>),
}

impl Val {
    pub fn get(&self, key: &str) -> Option<&Val> {
        match self {
            Val::Object(m) => m.get(key),
            _ => None,
        }
    }

    pub fn as_array(&self) -> Option<&Vec<Val>> {
        match self {
            Val::Array(v) => Some(v),
            _ => None,
        }
    }

    pub fn as_object(&self) -> Option<&HashMap<String, Val>> {
        match self {
            Val::Object(m) => Some(m),
            _ => None,
        }
    }

    pub fn as_str(&self) -> Option<&str> {
        match self {
            Val::Str(s) => Some(s),
            _ => None,
        }
    }

    pub fn as_bool(&self) -> Option<bool> {
        match self {
            Val::Bool(b) => Some(*b),
            _ => None,
        }
    }
}

pub fn to_u64(v: Option<&Val>) -> Option<u64> {
    match v? {
        Val::UInt(u) => Some(*u),
        Val::Int(i) => u64::try_from(*i).ok(),
        Val::Float(f) if *f >= 0.0 => Some(*f as u64),
        Val::Str(s) => s.trim().parse::<u64>().ok(),
        _ => None,
    }
}

pub fn to_i64(v: Option<&Val>) -> Option<i64> {
    match v? {
        Val::UInt(u) => i64::try_from(*u).ok(),
        Val::Int(i) => Some(*i),
        Val::Float(f) => Some(*f as i64),
        Val::Str(s) => s.trim().parse::<i64>().ok(),
        _ => None,
    }
}

pub fn to_f64(v: Option<&Val>) -> Option<f64> {
    match v? {
        Val::UInt(u) => Some(*u as f64),
        Val::Int(i) => Some(*i as f64),
        Val::Float(f) => Some(*f),
        Val::Str(s) => s.trim().parse::<f64>().ok(),
        _ => None,
    }
}

pub fn to_bool(v: Option<&Val>) -> Option<bool> {
    match v? {
        Val::Bool(b) => Some(*b),
        Val::Str(s) if s == "true" => Some(true),
        Val::Str(s) if s == "false" => Some(false),
        _ => None,
    }
}

/// EnumIndex reads a SpacetimeDB enum encoded as [variant, payload].
pub fn enum_index(v: Option<&Val>) -> Option<i64> {
    let arr = v?.as_array()?;
    let tag = arr.first()?;
    to_i64(Some(tag))
}

pub fn enum_payload(v: Option<&Val>) -> Option<&Val> {
    let arr = v?.as_array()?;
    arr.get(1)
}

/// option_value reads SpacetimeDB's Option encoding, [variant, payload],
/// where variant 0 is some.
pub fn option_value(v: Option<&Val>) -> Option<&Val> {
    let arr = v?.as_array()?;
    if arr.len() != 2 {
        return None;
    }
    if to_i64(arr.first()) != Some(0) {
        return None;
    }
    arr.get(1)
}

pub fn timestamp_micros(v: Option<&Val>) -> Option<i64> {
    match v? {
        Val::Object(m) => {
            let n = m.get("__timestamp_micros_since_unix_epoch__")?;
            let u = to_u64(Some(n))?;
            Some(u as i64)
        }
        Val::Int(i) => Some(*i),
        Val::UInt(u) => Some(*u as i64),
        Val::Array(a) if a.len() == 1 => to_u64(a.first()).map(|u| u as i64),
        _ => None,
    }
}

pub fn duration_micros(v: Option<&Val>) -> Option<i64> {
    match v? {
        Val::Object(m) => {
            let n = m.get("__time_duration_micros__")?;
            to_i64(Some(n))
        }
        Val::Int(i) => Some(*i),
        Val::UInt(u) => i64::try_from(*u).ok(),
        _ => None,
    }
}

pub fn row_id(row: &Val) -> Option<u64> {
    to_u64(row.get("entity_id"))
}

pub fn row_key(table: &str, row: &Val) -> Option<u64> {
    match table {
        "player_action_state" => to_u64(row.get("auto_id")),
        "placeable_growth_timer" => to_u64(row.get("scheduled_id")),
        _ => row_id(row),
    }
}

pub fn identity_string(v: Option<&Val>) -> Option<String> {
    let s = match v? {
        Val::Object(m) => m.get("__identity__")?.as_str()?.to_string(),
        Val::Str(s) => s.clone(),
        Val::Array(a) if a.len() == 1 => a.first()?.as_str()?.to_string(),
        _ => return None,
    };
    let s = s
        .trim()
        .trim_start_matches("0x")
        .trim_start_matches("0X")
        .to_ascii_lowercase();
    if s.len() != 64 || !s.bytes().all(|b| b.is_ascii_hexdigit()) {
        return None;
    }
    Some(format!("0x{s}"))
}

pub fn micros_to_time_string(micros: i64) -> String {
    format!("{micros}")
}
