package bitcraft

import (
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// scheduleAtMicros reads a SpacetimeDB ScheduleAt enum. Variant 1 is a fixed
// time; variant 0 is a repeating interval and has no end time.
func scheduleAtMicros(v any) (int64, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) < 2 {
		return 0, false
	}
	tag, ok := relay.ToInt(arr[0])
	if !ok || tag != 1 {
		return 0, false
	}
	return relay.TimestampMicros(arr[1])
}

// travelGrace bridges the gap between two move legs. The server stores the
// last leg's start and duration, so the end is known before the final row
// update arrives.
const travelGrace = 3 * time.Second

// moveEnd returns when a move action row's leg ends.
func moveEnd(row relay.Row) (time.Time, bool) {
	start, ok := relay.ToUint64(row["start_time"])
	if !ok {
		return time.Time{}, false
	}
	duration, ok := relay.ToInt(row["duration"])
	if !ok || duration < 0 {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(start)).Add(time.Duration(duration) * time.Millisecond), true
}

// travelState returns the current walk, if the base action is a move whose
// leg has not ended yet. Travel is client-driven: the server never reports
// arrival, only the end time of the last leg.
func travelState(st *Store, id uint64, now time.Time) *Travel {
	var row relay.Row
	for _, r := range st.RowsWhere("player_action_state", "entity_id", id) {
		action, _ := relay.EnumIndex(r["action_type"])
		if action != ActionPlayerMove && action != ActionDeployableMove { // playerMove, deployableMove
			continue
		}
		// move_deployable gives every rider the same DeployableMove row.
		// Only slot 0 controls the boat or mount.
		if action == ActionDeployableMove && !isDeployableDriver(st, id) {
			continue
		}
		layer, _ := relay.EnumIndex(r["layer"])
		if layer == 0 {
			row = r
			break
		}
		row = r
	}
	if row == nil {
		return nil
	}
	end, ok := moveEnd(row)
	if !ok {
		return nil
	}
	if now.After(end.Add(travelGrace)) {
		return nil
	}
	return &Travel{Walking: true, EndsAt: end}
}

// isDeployableDriver reports whether the player is in the controlling seat.
// The server's deployable_move rejects any other slot, so a rider who only
// watches must not count as travelling.
func isDeployableDriver(st *Store, id uint64) bool {
	mounted, ok := st.Row("mounting_state", id)
	if !ok {
		return false
	}
	slot, ok := relay.ToInt(mounted["deployable_slot"])
	return ok && slot == 0
}
