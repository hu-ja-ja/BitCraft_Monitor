//! Shared row helpers and game constants.

use crate::value::{enum_index, option_value, to_bool, to_f64, to_i64, to_u64, Row, Val};

pub const ACTION_NONE: i64 = 0;
pub const ACTION_ATTACK: i64 = 1;
pub const ACTION_EXTRACT: i64 = 4;
pub const ACTION_BUILD: i64 = 7;
pub const ACTION_TERRAFORM: i64 = 12;
pub const ACTION_DEATH: i64 = 17;
pub const ACTION_CRAFT: i64 = 20;
pub const ACTION_PLAYER_MOVE: i64 = 22;
pub const ACTION_DEPLOYABLE_MOVE: i64 = 23;

// Buff stat ids that make stamina or health changes count as idle activity.
pub const STAMINA_BUFF_STATS: [i64; 3] = [1, 3, 48];
pub const HEALTH_BUFF_STATS: [i64; 3] = [0, 2, 47];

pub const PASSIVE_QUEUED: i64 = 0;
pub const PASSIVE_PROCESSING: i64 = 1;
pub const PASSIVE_COMPLETE: i64 = 2;

pub const MAX_SATIATION_STAT: usize = 51;

pub const RECENT_CRAFT_MICROS: i64 = 2 * 60 * 1_000_000;

pub fn is_work_action(action: i64) -> bool {
    matches!(
        action,
        ACTION_EXTRACT | ACTION_BUILD | ACTION_TERRAFORM | ACTION_CRAFT
    )
}

pub fn action_type(row: &Row) -> Option<i64> {
    enum_index(row.get("action_type"))
}

pub fn is_craft_action(row: Option<&Row>) -> bool {
    row.and_then(action_type) == Some(ACTION_CRAFT)
}

pub fn is_work_row(row: &Row) -> bool {
    action_type(row).map(is_work_action).unwrap_or(false)
}

/// selectActionRow picks the base layer's action row, or the upper body's
/// when the base row is absent.
pub fn select_action_row<'a>(rows: &[&'a Row]) -> Option<&'a Row> {
    let mut base: Option<&Row> = None;
    let mut upper: Option<&Row> = None;
    for row in rows {
        let layer = enum_index(row.get("layer")).unwrap_or(0);
        if layer == 0 {
            base = Some(row);
        } else {
            upper = Some(row);
        }
    }
    base.or(upper)
}

pub fn work_row_paused(row: &Row) -> bool {
    if to_bool(row.get("client_cancel")) == Some(true) {
        return true;
    }
    enum_index(row.get("last_action_result")) == Some(3)
}

pub fn action_target(row: Option<&Row>) -> Option<u64> {
    let row = row?;
    let target = option_value(row.get("target"))?;
    to_u64(Some(target))
}

/// craftRowTarget reads the building and recipe of a craft action row.
pub fn craft_row_target(row: Option<&Row>) -> Option<(u64, u64, i64)> {
    let row = row?;
    if !is_craft_action(Some(row)) {
        return None;
    }
    let building = to_u64(Some(option_value(row.get("target"))?))?;
    let recipe = to_i64(Some(option_value(row.get("recipe_id"))?))?;
    let account = to_u64(row.get("entity_id"))?;
    Some((account, building, recipe))
}

pub fn project_matches(row: &Row, building: u64, recipe: i64) -> bool {
    if building != 0 && to_u64(row.get("building_entity_id")) != Some(building) {
        return false;
    }
    if recipe >= 0 && to_i64(row.get("recipe_id")) != Some(recipe) {
        return false;
    }
    true
}

pub fn row_u64(row: &Row, key: &str) -> Option<u64> {
    to_u64(row.get(key))
}

pub fn row_i64(row: &Row, key: &str) -> Option<i64> {
    to_i64(row.get(key))
}

pub fn row_f64(row: &Row, key: &str) -> Option<f64> {
    to_f64(row.get(key))
}

pub fn row_bool(row: &Row, key: &str) -> Option<bool> {
    to_bool(row.get(key))
}

pub fn row_str<'a>(row: &'a Row, key: &str) -> Option<&'a str> {
    row.get(key).and_then(|v| v.as_str())
}

pub fn enum_tag(v: Option<&Val>) -> i64 {
    enum_index(v).unwrap_or(0)
}

/// scheduleAtMicros reads a SpacetimeDB ScheduleAt enum. Variant 1 is a
/// fixed time; variant 0 is a repeating interval.
pub fn schedule_at_micros(v: Option<&Val>) -> Option<i64> {
    let arr = v?.as_array()?;
    let tag = to_i64(arr.first())?;
    if tag != 1 {
        return None;
    }
    crate::value::timestamp_micros(arr.get(1))
}

/// actionEndMs returns when a timed action row ends, in Unix milliseconds.
pub fn action_end_ms(row: &Row) -> Option<i64> {
    let start = row_u64(row, "start_time")? as i64;
    let duration = row_i64(row, "duration")?;
    if duration < 0 {
        return None;
    }
    Some(start + duration)
}

/// moveEnd returns when a move action row's leg ends, in Unix milliseconds.
pub fn move_end_micros(row: &Row) -> Option<i64> {
    action_end_ms(row)
}

pub struct ActiveBuffRow<'a> {
    pub id: i64,
    pub start: i64,
    pub duration: i64,
    pub values: Option<&'a Val>,
}

/// activeBuffRows reads the active buff entries of an active_buff_state row.
/// Entries without a real start timestamp are inactive placeholders.
pub fn active_buff_rows(row: &Row) -> Vec<ActiveBuffRow<'_>> {
    let Some(list) = row.get("active_buffs").and_then(|v| v.as_array()) else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for raw in list {
        let (id, start, duration, values) = if let Some(obj) = raw.as_object() {
            (
                to_i64(obj.get("buff_id")),
                buff_timestamp(obj.get("buff_start_timestamp")),
                to_i64(obj.get("buff_duration")),
                obj.get("values"),
            )
        } else if let Some(fields) = raw.as_array() {
            if fields.len() < 3 {
                continue;
            }
            (
                to_i64(fields.first()),
                buff_timestamp(fields.get(1)),
                to_i64(fields.get(2)),
                fields.get(3),
            )
        } else {
            continue;
        };
        let (Some(id), Some(start), Some(duration)) = (id, start, duration) else {
            continue;
        };
        if start <= 0 {
            continue;
        }
        out.push(ActiveBuffRow {
            id,
            start,
            duration,
            values,
        });
    }
    out
}

/// buffEndMicros returns when a buff expires, or None for a persistent buff.
pub fn buff_end_micros(start: i64, duration: i64) -> Option<i64> {
    if duration < 0 {
        None
    } else {
        Some(start * 1_000_000 + duration * 1_000_000)
    }
}

fn buff_timestamp(v: Option<&Val>) -> Option<i64> {
    match v? {
        Val::Array(a) => a.first().and_then(|x| to_i64(Some(x))),
        Val::Object(m) => m.get("value").and_then(|x| to_i64(Some(x))),
        other => to_i64(Some(other)),
    }
}
