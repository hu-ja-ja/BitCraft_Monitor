//! SATS-JSON schema loading, caching and type resolution.

use crate::value::{Row, Val};
use serde_json::Value as Json;
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::time::{Duration, SystemTime};

#[derive(Clone, Debug)]
pub enum AlgType {
    Bool,
    String,
    U8,
    U16,
    U32,
    U64,
    U128,
    U256,
    I8,
    I16,
    I32,
    I64,
    I128,
    I256,
    F32,
    F64,
    Product(Vec<(String, AlgType)>),
    Sum(Vec<(String, AlgType)>),
    Array(Box<AlgType>),
    Map(Box<AlgType>, Box<AlgType>),
    Ref(usize),
}

#[derive(Clone, Debug)]
pub struct TableSchema {
    pub name: String,
    pub product_type_ref: usize,
    pub columns: Vec<String>,
    pub pk: Option<usize>,
}

#[derive(Clone, Debug, Default)]
pub struct Schema {
    pub types: Vec<AlgType>,
    pub tables: HashMap<String, TableSchema>,
}

impl Schema {
    pub fn table(&self, name: &str) -> Option<&TableSchema> {
        self.tables.get(name)
    }

    pub fn table_type(&self, name: &str) -> Option<&AlgType> {
        let table = self.tables.get(name)?;
        self.types.get(table.product_type_ref)
    }

    pub fn parse(text: &str) -> Result<Schema, String> {
        let root: Json = serde_json::from_str(text).map_err(|e| format!("schema json: {e}"))?;
        let types_json = root
            .get("typespace")
            .and_then(|v| v.get("types"))
            .and_then(|v| v.as_array())
            .ok_or_else(|| "schema has no typespace.types".to_string())?;
        let mut types = Vec::with_capacity(types_json.len());
        for t in types_json {
            types.push(parse_alg_type(t)?);
        }
        let tables_json = root
            .get("tables")
            .and_then(|v| v.as_array())
            .ok_or_else(|| "schema has no tables".to_string())?;
        let mut tables = HashMap::with_capacity(tables_json.len());
        for t in tables_json {
            let name = t
                .get("name")
                .and_then(|v| v.as_str())
                .ok_or_else(|| "table without name".to_string())?
                .to_string();
            let product_type_ref = t
                .get("product_type_ref")
                .and_then(|v| v.as_u64())
                .ok_or_else(|| format!("table {name} without product_type_ref"))?
                as usize;
            let mut columns = Vec::new();
            if let Some(AlgType::Product(elements)) = types.get(product_type_ref) {
                columns = elements.iter().map(|(n, _)| n.clone()).collect();
            }
            let pk = t
                .get("primary_key")
                .and_then(|v| v.as_array())
                .and_then(|a| a.first())
                .and_then(|v| v.as_u64())
                .map(|v| v as usize);
            tables.insert(
                name.clone(),
                TableSchema {
                    name,
                    product_type_ref,
                    columns,
                    pk,
                },
            );
        }
        Ok(Schema { types, tables })
    }

    pub fn resolve<'a>(&'a self, ty: &'a AlgType) -> &'a AlgType {
        let mut cur = ty;
        let mut depth = 0;
        while let AlgType::Ref(idx) = cur {
            match self.types.get(*idx) {
                Some(next) => cur = next,
                None => break,
            }
            depth += 1;
            if depth > 64 {
                break;
            }
        }
        cur
    }

    /// Stable structural signature independent of region-specific type refs.
    pub fn signature(&self) -> String {
        let mut sig = SchemaSig(0xcbf29ce484222325);
        let mut tables: Vec<&TableSchema> = self.tables.values().collect();
        tables.sort_by(|a, b| a.name.cmp(&b.name));
        for table in tables {
            sig.str(&table.name);
            sig.u64(table.pk.map(|v| v as u64).unwrap_or(u64::MAX));
            sig.u64(table.columns.len() as u64);
            for column in &table.columns {
                sig.str(column);
            }
            if let Some(ty) = self.table_type(&table.name) {
                sig.ty(self, ty, 0);
            }
        }
        format!("{:016x}", sig.0)
    }
}

struct SchemaSig(u64);

impl SchemaSig {
    fn byte(&mut self, b: u8) {
        self.0 ^= b as u64;
        self.0 = self.0.wrapping_mul(0x100000001b3);
    }

    fn u64(&mut self, value: u64) {
        for b in value.to_le_bytes() {
            self.byte(b);
        }
    }

    fn str(&mut self, value: &str) {
        self.u64(value.len() as u64);
        for b in value.as_bytes() {
            self.byte(*b);
        }
    }

    fn ty(&mut self, schema: &Schema, ty: &AlgType, depth: u8) {
        if depth > 16 {
            self.byte(0xff);
            return;
        }
        match schema.resolve(ty) {
            AlgType::Bool => self.byte(1),
            AlgType::String => self.byte(2),
            AlgType::U8 => self.byte(3),
            AlgType::U16 => self.byte(4),
            AlgType::U32 => self.byte(5),
            AlgType::U64 => self.byte(6),
            AlgType::U128 => self.byte(7),
            AlgType::U256 => self.byte(8),
            AlgType::I8 => self.byte(9),
            AlgType::I16 => self.byte(10),
            AlgType::I32 => self.byte(11),
            AlgType::I64 => self.byte(12),
            AlgType::I128 => self.byte(13),
            AlgType::I256 => self.byte(14),
            AlgType::F32 => self.byte(15),
            AlgType::F64 => self.byte(16),
            AlgType::Array(inner) => {
                self.byte(20);
                self.ty(schema, inner, depth + 1);
            }
            AlgType::Map(key, value) => {
                self.byte(21);
                self.ty(schema, key, depth + 1);
                self.ty(schema, value, depth + 1);
            }
            AlgType::Product(elements) => {
                self.byte(22);
                self.u64(elements.len() as u64);
                for (name, inner) in elements {
                    self.str(name);
                    self.ty(schema, inner, depth + 1);
                }
            }
            AlgType::Sum(variants) => {
                self.byte(23);
                self.u64(variants.len() as u64);
                for (name, inner) in variants {
                    self.str(name);
                    self.ty(schema, inner, depth + 1);
                }
            }
            AlgType::Ref(_) => self.byte(24),
        }
    }
}

fn parse_alg_type(v: &Json) -> Result<AlgType, String> {
    let obj = v
        .as_object()
        .ok_or_else(|| format!("algebraic type is not an object: {v}"))?;
    if obj.len() != 1 {
        return Err(format!("algebraic type has {} keys", obj.len()));
    }
    let (key, val) = obj.iter().next().unwrap();
    let t = match key.as_str() {
        "Bool" => AlgType::Bool,
        "String" => AlgType::String,
        "U8" => AlgType::U8,
        "U16" => AlgType::U16,
        "U32" => AlgType::U32,
        "U64" => AlgType::U64,
        "U128" => AlgType::U128,
        "U256" => AlgType::U256,
        "I8" => AlgType::I8,
        "I16" => AlgType::I16,
        "I32" => AlgType::I32,
        "I64" => AlgType::I64,
        "I128" => AlgType::I128,
        "I256" => AlgType::I256,
        "F32" => AlgType::F32,
        "F64" => AlgType::F64,
        "Ref" => AlgType::Ref(val.as_u64().ok_or_else(|| format!("bad Ref: {val}"))? as usize),
        "Array" => AlgType::Array(Box::new(parse_alg_type(val)?)),
        "Map" => {
            let key_t = val
                .get("key")
                .ok_or_else(|| format!("Map without key: {val}"))?;
            let value_t = val
                .get("value")
                .ok_or_else(|| format!("Map without value: {val}"))?;
            AlgType::Map(
                Box::new(parse_alg_type(key_t)?),
                Box::new(parse_alg_type(value_t)?),
            )
        }
        "Product" => {
            let elements = val
                .get("elements")
                .and_then(|v| v.as_array())
                .ok_or_else(|| format!("Product without elements: {val}"))?;
            let mut out = Vec::with_capacity(elements.len());
            for (i, e) in elements.iter().enumerate() {
                let name = e
                    .get("name")
                    .and_then(|n| n.get("some"))
                    .and_then(|s| s.as_str())
                    .map(|s| s.to_string())
                    .unwrap_or_else(|| i.to_string());
                let at = e
                    .get("algebraic_type")
                    .ok_or_else(|| format!("product element without type: {e}"))?;
                out.push((name, parse_alg_type(at)?));
            }
            AlgType::Product(out)
        }
        "Sum" => {
            let variants = val
                .get("variants")
                .and_then(|v| v.as_array())
                .ok_or_else(|| format!("Sum without variants: {val}"))?;
            let mut out = Vec::with_capacity(variants.len());
            for (i, e) in variants.iter().enumerate() {
                let name = e
                    .get("name")
                    .and_then(|n| n.get("some"))
                    .and_then(|s| s.as_str())
                    .map(|s| s.to_string())
                    .unwrap_or_else(|| i.to_string());
                let at = e
                    .get("algebraic_type")
                    .ok_or_else(|| format!("variant without type: {e}"))?;
                out.push((name, parse_alg_type(at)?));
            }
            AlgType::Sum(out)
        }
        other => return Err(format!("unknown algebraic type {other}")),
    };
    Ok(t)
}

const SCHEMA_MAX_AGE: Duration = Duration::from_secs(6 * 3600);

pub async fn load_schema(
    client: &reqwest::Client,
    cache_dir: &Path,
    port: u16,
    db: &str,
) -> Result<Schema, String> {
    std::fs::create_dir_all(cache_dir).ok();
    let path = cache_dir.join(format!("schema_{db}.json"));
    let cached = std::fs::read_to_string(&path).ok().and_then(|text| {
        let fresh = std::fs::metadata(&path)
            .and_then(|m| m.modified())
            .ok()
            .and_then(|t| SystemTime::now().duration_since(t).ok())
            .map(|age| age < SCHEMA_MAX_AGE)
            .unwrap_or(false);
        Schema::parse(&text).ok().map(|s| (s, fresh))
    });
    if let Some((schema, true)) = cached {
        return Ok(schema);
    }
    let url = format!("https://relay.bitcraftsync.app:{port}/v1/database/{db}/schema?version=9");
    let fetched = async {
        let resp = client
            .get(&url)
            .timeout(Duration::from_secs(120))
            .send()
            .await
            .map_err(|e| format!("schema fetch: {e}"))?;
        if !resp.status().is_success() {
            return Err(format!("schema fetch: {}", resp.status()));
        }
        let text = resp.text().await.map_err(|e| format!("schema read: {e}"))?;
        let schema = Schema::parse(&text)?;
        Ok::<(Schema, String), String>((schema, text))
    }
    .await;
    match fetched {
        Ok((schema, text)) => {
            let _ = std::fs::write(&path, text);
            Ok(schema)
        }
        Err(err) => {
            if let Some((schema, _)) = cached {
                Ok(schema)
            } else {
                Err(err)
            }
        }
    }
}

pub fn invalidate_schema_cache(cache_dir: &Path, db: &str) {
    let _ = std::fs::remove_file(cache_dir.join(format!("schema_{db}.json")));
}

pub async fn load_schema_url(
    client: &reqwest::Client,
    cache_dir: &Path,
    url: &str,
    cache_key: &str,
) -> Result<Schema, String> {
    std::fs::create_dir_all(cache_dir).ok();
    let path: PathBuf = cache_dir.join(format!("schema_{cache_key}.json"));
    let cached = std::fs::read_to_string(&path).ok().and_then(|text| {
        let fresh = std::fs::metadata(&path)
            .and_then(|m| m.modified())
            .ok()
            .and_then(|t| SystemTime::now().duration_since(t).ok())
            .map(|age| age < SCHEMA_MAX_AGE)
            .unwrap_or(false);
        Schema::parse(&text).ok().map(|s| (s, fresh))
    });
    if let Some((schema, true)) = cached {
        return Ok(schema);
    }
    let fetched = async {
        let resp = client
            .get(url)
            .send()
            .await
            .map_err(|e| format!("schema fetch: {e}"))?;
        if !resp.status().is_success() {
            return Err(format!("schema fetch: {}", resp.status()));
        }
        let text = resp.text().await.map_err(|e| format!("schema read: {e}"))?;
        let schema = Schema::parse(&text)?;
        Ok::<(Schema, String), String>((schema, text))
    }
    .await;
    match fetched {
        Ok((schema, text)) => {
            let _ = std::fs::write(&path, text);
            Ok(schema)
        }
        Err(err) => match cached {
            Some((schema, _)) => Ok(schema),
            None => Err(err),
        },
    }
}

// Keep Row/Val referenced so the decoder module can share these types.
pub type DecodedRow = Row;
#[allow(dead_code)]
fn _unused(_v: Val) {}

#[cfg(test)]
mod tests {
    use super::*;

    fn schema_with_column(extra: &str) -> Schema {
        let mut columns = vec![("entity_id".to_string(), AlgType::U64)];
        if !extra.is_empty() {
            columns.push((extra.to_string(), AlgType::String));
        }
        Schema {
            types: vec![AlgType::U64, AlgType::Product(columns.clone())],
            tables: HashMap::from([(
                "demo".to_string(),
                TableSchema {
                    name: "demo".to_string(),
                    product_type_ref: 1,
                    columns: columns.into_iter().map(|(name, _)| name).collect(),
                    pk: Some(0),
                },
            )]),
        }
    }

    #[test]
    fn schema_signature_changes_with_columns() {
        let a = schema_with_column("");
        let b = schema_with_column("extra");
        assert_eq!(a.signature(), a.signature());
        assert_ne!(a.signature(), b.signature());
    }
}
