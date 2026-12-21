//! BSATN primitives and schema-driven row decoding.

use crate::schema::{AlgType, Schema};
use crate::value::{Row, Val};
use std::collections::HashMap;

pub struct Reader<'a> {
    data: &'a [u8],
    pos: usize,
}

impl<'a> Reader<'a> {
    pub fn new(data: &'a [u8]) -> Self {
        Reader { data, pos: 0 }
    }

    pub fn remaining(&self) -> usize {
        self.data.len().saturating_sub(self.pos)
    }

    pub fn take(&mut self, n: usize) -> Result<&'a [u8], String> {
        let end = self
            .pos
            .checked_add(n)
            .ok_or_else(|| "bsatn offset overflow".to_string())?;
        if end > self.data.len() {
            return Err(format!(
                "bsatn truncated: need {n} at {} of {}",
                self.pos,
                self.data.len()
            ));
        }
        let s = &self.data[self.pos..end];
        self.pos = end;
        Ok(s)
    }

    pub fn u8(&mut self) -> Result<u8, String> {
        Ok(self.take(1)?[0])
    }

    pub fn u16(&mut self) -> Result<u16, String> {
        let b = self.take(2)?;
        Ok(u16::from_le_bytes([b[0], b[1]]))
    }

    pub fn u32(&mut self) -> Result<u32, String> {
        let b = self.take(4)?;
        Ok(u32::from_le_bytes([b[0], b[1], b[2], b[3]]))
    }

    pub fn u64(&mut self) -> Result<u64, String> {
        let b = self.take(8)?;
        Ok(u64::from_le_bytes(b.try_into().unwrap()))
    }

    pub fn i8(&mut self) -> Result<i8, String> {
        Ok(self.u8()? as i8)
    }

    pub fn i16(&mut self) -> Result<i16, String> {
        let b = self.take(2)?;
        Ok(i16::from_le_bytes([b[0], b[1]]))
    }

    pub fn i32(&mut self) -> Result<i32, String> {
        let b = self.take(4)?;
        Ok(i32::from_le_bytes(b.try_into().unwrap()))
    }

    pub fn i64(&mut self) -> Result<i64, String> {
        let b = self.take(8)?;
        Ok(i64::from_le_bytes(b.try_into().unwrap()))
    }

    pub fn f32(&mut self) -> Result<f32, String> {
        Ok(f32::from_bits(self.u32()?))
    }

    pub fn f64(&mut self) -> Result<f64, String> {
        Ok(f64::from_bits(self.u64()?))
    }

    pub fn bytes(&mut self) -> Result<&'a [u8], String> {
        let len = self.u32()? as usize;
        self.take(len)
    }

    pub fn string(&mut self) -> Result<String, String> {
        let b = self.bytes()?;
        String::from_utf8(b.to_vec()).map_err(|e| format!("bsatn utf8: {e}"))
    }

    pub fn skip(&mut self, n: usize) -> Result<(), String> {
        self.take(n)?;
        Ok(())
    }
}

pub fn hex_be_from_le(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(2 + bytes.len() * 2);
    s.push_str("0x");
    for b in bytes.iter().rev() {
        use std::fmt::Write;
        let _ = write!(&mut s, "{b:02x}");
    }
    s
}

pub fn decode_row(schema: &Schema, table: &str, data: &[u8]) -> Result<Row, String> {
    let ty = schema
        .table_type(table)
        .ok_or_else(|| format!("unknown table {table}"))?;
    let mut r = Reader::new(data);
    decode_alg(schema, ty, &mut r)
}

pub fn decode_alg(schema: &Schema, ty: &AlgType, r: &mut Reader) -> Result<Val, String> {
    decode_alg_depth(schema, ty, r, 0)
}

fn decode_alg_depth(
    schema: &Schema,
    ty: &AlgType,
    r: &mut Reader,
    depth: usize,
) -> Result<Val, String> {
    if depth > 128 {
        return Err("schema recursion too deep".to_string());
    }
    match ty {
        AlgType::Ref(idx) => {
            let target = schema
                .types
                .get(*idx)
                .ok_or_else(|| format!("schema ref {idx} out of range"))?;
            decode_alg_depth(schema, target, r, depth + 1)
        }
        AlgType::Bool => Ok(Val::Bool(match r.u8()? {
            0 => false,
            1 => true,
            b => return Err(format!("invalid bool {b}")),
        })),
        AlgType::String => Ok(Val::Str(r.string()?)),
        AlgType::U8 => Ok(Val::UInt(r.u8()? as u64)),
        AlgType::U16 => Ok(Val::UInt(r.u16()? as u64)),
        AlgType::U32 => Ok(Val::UInt(r.u32()? as u64)),
        AlgType::U64 => Ok(Val::UInt(r.u64()?)),
        AlgType::U128 => {
            let b = r.take(16)?;
            Ok(Val::Str(hex_be_from_le(b)))
        }
        AlgType::U256 => {
            let b = r.take(32)?;
            Ok(Val::Str(hex_be_from_le(b)))
        }
        AlgType::I8 => Ok(Val::Int(r.i8()? as i64)),
        AlgType::I16 => Ok(Val::Int(r.i16()? as i64)),
        AlgType::I32 => Ok(Val::Int(r.i32()? as i64)),
        AlgType::I64 => Ok(Val::Int(r.i64()?)),
        AlgType::I128 | AlgType::I256 => {
            let n = if matches!(ty, AlgType::I128) { 16 } else { 32 };
            let b = r.take(n)?;
            let neg = b.last().map(|x| x & 0x80 != 0).unwrap_or(false);
            if neg {
                // Rare in our tables; keep a deterministic hex token.
                Ok(Val::Str(format!(
                    "-0x{}",
                    hex_be_from_le(b).trim_start_matches("0x")
                )))
            } else {
                Ok(Val::Str(hex_be_from_le(b)))
            }
        }
        AlgType::F32 => Ok(Val::Float(r.f32()? as f64)),
        AlgType::F64 => Ok(Val::Float(r.f64()?)),
        AlgType::Product(elements) => {
            let mut map = HashMap::with_capacity(elements.len());
            for (name, et) in elements {
                let v = decode_alg_depth(schema, et, r, depth + 1)?;
                map.insert(name.clone(), v);
            }
            Ok(Val::Object(map))
        }
        AlgType::Sum(variants) => {
            let tag = r.u8()? as usize;
            let (_, vt) = variants
                .get(tag)
                .ok_or_else(|| format!("sum tag {tag} out of range ({})", variants.len()))?;
            let payload = decode_alg_depth(schema, vt, r, depth + 1)?;
            Ok(Val::Array(vec![Val::Int(tag as i64), payload]))
        }
        AlgType::Array(elem) => {
            let len = r.u32()? as usize;
            let mut out = Vec::with_capacity(len.min(1 << 20));
            for _ in 0..len {
                out.push(decode_alg_depth(schema, elem, r, depth + 1)?);
            }
            Ok(Val::Array(out))
        }
        AlgType::Map(k, v) => {
            let len = r.u32()? as usize;
            let mut out = Vec::with_capacity(len.min(1 << 20));
            for _ in 0..len {
                let kk = decode_alg_depth(schema, k, r, depth + 1)?;
                let vv = decode_alg_depth(schema, v, r, depth + 1)?;
                out.push(Val::Array(vec![kk, vv]));
            }
            Ok(Val::Array(out))
        }
    }
}
