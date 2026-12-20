package bitcraft

import (
	"sort"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// BuildAccountView derives one account's display state from its region store.
// Extra stores are regions the player left behind; only owned assets
// (passive crafts, growing placeables) are read from them.
func BuildAccountView(acc Account, st *Store, static *Static, regionName string, now time.Time, extra ...*Store) AccountView {
	v := AccountView{
		EntityID:   acc.EntityID,
		Username:   acc.Username,
		Region:     acc.Region,
		WindowKey:  acc.WindowKey,
		RegionName: regionName,
	}
	stores := make([]*Store, 0, len(extra)+1)
	if st != nil {
		stores = append(stores, st)
	}
	for _, s := range extra {
		if s != nil {
			stores = append(stores, s)
		}
	}
	if len(stores) == 0 {
		return v
	}
	if st != nil {
		fillVitals(&v, st, static, now)
	}
	v.Passive = passiveCrafts(stores, acc.EntityID, static, now)
	v.Placeables = placeables(stores, acc.EntityID, static, now)
	return v
}

// fillVitals sets the fields that come from the account's current region
// store: presence, stamina, satiation, health, travel, current action and buffs.
func fillVitals(v *AccountView, st *Store, static *Static, now time.Time) {
	if row, ok := st.Row("player_state", v.EntityID); ok {
		v.HasData = true
		v.Online, _ = relay.ToBool(row["signed_in"])
	} else {
		for _, table := range []string{"stamina_state", "satiation_state", "health_state", "character_stats_state", "mobile_entity_state"} {
			if _, ok := st.Row(table, v.EntityID); ok {
				v.HasData = true
				break
			}
		}
	}
	if row, ok := st.Row("stamina_state", v.EntityID); ok {
		v.Stamina, _ = relay.ToFloat64(row["stamina"])
	}
	if row, ok := st.Row("satiation_state", v.EntityID); ok {
		v.Satiation, _ = relay.ToFloat64(row["satiation"])
	}
	if row, ok := st.Row("health_state", v.EntityID); ok {
		v.Health, _ = relay.ToFloat64(row["health"])
	}
	if row, ok := st.Row("character_stats_state", v.EntityID); ok {
		if values, ok := row["values"].([]any); ok {
			if len(values) > 0 {
				v.MaxHealth, _ = relay.ToFloat64(values[0])
			}
			if len(values) > 1 {
				v.MaxStamina, _ = relay.ToFloat64(values[1])
			}
			if len(values) > maxSatiationStat {
				v.MaxSatiation, _ = relay.ToFloat64(values[maxSatiationStat])
			}
		}
	}
	v.Travel = travelState(st, v.EntityID, now)
	v.Attacking = attacking(st, v.EntityID)
	v.Current = currentAction(st, static, v.EntityID)
	v.Buffs = activeBuffs(st, static, v.EntityID, now)
	v.IdleSince = idleSince(st, v, now)
}

// idleSince returns when the account began standing still without work, or
// zero while it is moving, working or acting. Paused work kept in the sticky
// memory does not prevent idling: the work has stopped even though its bar
// stays displayed as paused.
func idleSince(st *Store, v *AccountView, now time.Time) time.Time {
	if !v.Online || (v.Current != nil && !v.Current.Paused) || v.Attacking || (v.Travel != nil && v.Travel.Walking) {
		return time.Time{}
	}
	if hasActiveAction(st, v.EntityID, now) {
		return time.Time{}
	}
	at, ok := st.LastActive(v.EntityID)
	if !ok || at.IsZero() {
		return time.Time{}
	}
	// A walk whose action row outlives its leg must not count the walk
	// itself as idle time.
	if end, ok := lastMoveEnd(st, v.EntityID); ok && end.After(at) {
		at = end
	}
	if at.After(now) {
		return now
	}
	return at
}

// hasActiveAction reports whether the account has an action row running other
// than idle or paused work. Move rows only count while their leg and grace
// are still running; travelState owns the display and timing of walks.
func hasActiveAction(st *Store, id uint64, now time.Time) bool {
	for _, row := range st.RowsWhere("player_action_state", "entity_id", id) {
		actionType, _ := relay.EnumIndex(row["action_type"])
		if actionType == 0 {
			continue
		}
		if actionType == ActionPlayerMove || actionType == ActionDeployableMove {
			if end, ok := moveEnd(row); ok && !now.After(end.Add(travelGrace)) {
				return true
			}
			continue
		}
		if isWorkAction(actionType) && workRowPaused(row) {
			continue
		}
		return true
	}
	return false
}

// lastMoveEnd returns the latest end of a stored move leg.
func lastMoveEnd(st *Store, id uint64) (time.Time, bool) {
	var latest time.Time
	for _, row := range st.RowsWhere("player_action_state", "entity_id", id) {
		actionType, _ := relay.EnumIndex(row["action_type"])
		if actionType != ActionPlayerMove && actionType != ActionDeployableMove {
			continue
		}
		end, ok := moveEnd(row)
		if ok && (latest.IsZero() || end.After(latest)) {
			latest = end
		}
	}
	return latest, !latest.IsZero()
}

// passiveCrafts reads the account's passive crafts across stores and merges
// queue slots of the same recipe into one entry.
func passiveCrafts(stores []*Store, owner uint64, static *Static, now time.Time) []PassiveCraft {
	var crafts []PassiveCraft
	for _, store := range stores {
		for _, row := range store.RowsWhere("passive_craft_state", "owner_entity_id", owner) {
			recipeID, _ := relay.ToInt(row["recipe_id"])
			status, _ := relay.EnumIndex(row["status"])
			craft := PassiveCraft{
				RecipeID: recipeID,
				Name:     static.RecipeName(recipeID),
				Building: buildingName(store, static, row),
				Status:   status,
				Count:    1,
			}
			if recipe, ok := static.Recipe(recipeID); ok && status == PassiveProcessing {
				if micros, ok := relay.TimestampMicros(row["timestamp"]); ok {
					craft.ETA = time.UnixMicro(micros).Add(time.Duration(recipe.Time * float64(time.Second)))
					craft.Remaining = craft.ETA.Sub(now)
				}
			}
			crafts = append(crafts, craft)
		}
	}
	// The same recipe occupies one row per queue slot. Show it once, with the
	// longest remaining time as its face.
	merged := map[int]int{}
	out := crafts[:0]
	for _, c := range crafts {
		if i, ok := merged[c.RecipeID]; ok {
			out[i].Count += c.Count
			if c.Remaining > out[i].Remaining {
				c.Count = out[i].Count
				out[i] = c
			}
			continue
		}
		merged[c.RecipeID] = len(out)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Status != b.Status {
			return a.Status < b.Status
		}
		if a.Status == PassiveProcessing {
			return a.ETA.Before(b.ETA)
		}
		return a.Name < b.Name
	})
	return out
}

// placeables reads the account's growing placeables across stores and merges
// plantings of the same placeable into one entry.
func placeables(stores []*Store, owner uint64, static *Static, now time.Time) []Placeable {
	var items []Placeable
	for _, store := range stores {
		timers := map[uint64]relay.Row{}
		for _, row := range store.Rows("placeable_growth_timer") {
			if id, ok := relay.ToUint64(row["entity_id"]); ok {
				timers[id] = row
			}
		}
		for _, row := range store.RowsWhere("placeable_state", "owner_entity_id", owner) {
			entityID, ok := relay.ToUint64(row["entity_id"])
			if !ok {
				continue
			}
			timer, ok := timers[entityID]
			if !ok {
				continue
			}
			micros, ok := scheduleAtMicros(timer["scheduled_at"])
			if !ok {
				continue
			}
			placeableID, _ := relay.ToInt(row["placeable_id"])
			items = append(items, Placeable{
				PlaceableID: placeableID,
				Name:        static.PlaceableName(placeableID),
				Remaining:   time.UnixMicro(micros).Sub(now),
				Count:       1,
			})
		}
	}
	// The same placeable planted several times shows once, with the longest
	// remaining time as its face, like passive crafts.
	merged := map[int]int{}
	out := items[:0]
	for _, p := range items {
		if i, ok := merged[p.PlaceableID]; ok {
			out[i].Count += p.Count
			if p.Remaining > out[i].Remaining {
				p.Count = out[i].Count
				out[i] = p
			}
			continue
		}
		merged[p.PlaceableID] = len(out)
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Remaining != b.Remaining {
			return a.Remaining < b.Remaining
		}
		return a.Name < b.Name
	})
	return out
}

func buildingName(st *Store, static *Static, row relay.Row) string {
	buildingID, ok := relay.ToUint64(row["building_entity_id"])
	if !ok {
		return ""
	}
	b, ok := st.Row("building_state", buildingID)
	if !ok {
		return ""
	}
	descID, ok := relay.ToInt(b["building_description_id"])
	if !ok {
		return ""
	}
	return static.BuildingName(descID)
}
