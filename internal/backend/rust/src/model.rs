//! Shared row helpers and game constants.

use crate::value::{enum_index, option_value, to_bool, to_f64, to_i64, to_u64, Row, Val};

pub const ACTION_NONE: i64 = 0;
pub const ACTION_ATTACK: i64 = 1;
pub const ACTION_EXTRACT: i64 = 4;
pub const ACTION_BUILD: i64 = 7;
pub const ACTION_TERRAFORM: i64 = 12;
pub const ACTION_CRAFT: i64 = 20;
pub const ACTION_PLAYER_MOVE: i64 = 22;
pub const ACTION_DEPLOYABLE_MOVE: i64 = 23;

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

/// moveEnd returns when a move action row's leg ends, in Unix milliseconds.
pub fn move_end_micros(row: &Row) -> Option<i64> {
    let start = row_u64(row, "start_time")? as i64;
    let duration = row_i64(row, "duration")?;
    if duration < 0 {
        return None;
    }
    Some(start + duration)
}
