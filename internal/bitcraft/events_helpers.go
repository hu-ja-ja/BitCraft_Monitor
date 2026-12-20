package bitcraft

import (
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// actionTargetAccounts returns the tracked accounts whose action of the given
// type targets the entity, including actions that end in this transaction.
func actionTargetAccounts(st *Store, changes []Change, actionType int, target uint64, tracked map[uint64]bool) map[uint64]bool {
	accounts := map[uint64]bool{}
	include := func(row relay.Row) {
		if row == nil {
			return
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != actionType {
			return
		}
		v, ok := optionValue(row["target"])
		if !ok {
			return
		}
		id, ok := relay.ToUint64(v)
		if !ok || id != target {
			return
		}
		owner, ok := relay.ToUint64(row["entity_id"])
		if ok && tracked[owner] {
			accounts[owner] = true
		}
	}
	for _, row := range st.Rows("player_action_state") {
		include(row)
	}
	for _, ch := range changes {
		if ch.Table == "player_action_state" {
			include(ch.Before)
			include(ch.After)
		}
	}
	return accounts
}

func ownerOf(ch Change) uint64 {
	if ch.After != nil {
		if id, ok := relay.ToUint64(ch.After["owner_entity_id"]); ok {
			return id
		}
	}
	if ch.Before != nil {
		id, _ := relay.ToUint64(ch.Before["owner_entity_id"])
		return id
	}
	return 0
}

// maxSatiationStat is the character_stats_state.values slot for max satiation.
const maxSatiationStat = 51

func maxHealth(st *Store, account uint64) float64 {
	return statMax(st, account, 0)
}

func maxStamina(st *Store, account uint64) float64 {
	return statMax(st, account, 1)
}

func maxSatiation(st *Store, account uint64) float64 {
	return statMax(st, account, maxSatiationStat)
}

func statMax(st *Store, account uint64, index int) float64 {
	row, ok := st.Row("character_stats_state", account)
	if !ok {
		return 0
	}
	values, ok := row["values"].([]any)
	if !ok || len(values) <= index {
		return 0
	}
	max, _ := relay.ToFloat64(values[index])
	return max
}

func resourceHealthOf(row relay.Row) (float64, bool) {
	if row == nil {
		return 0, false
	}
	return relay.ToFloat64(row["health"])
}

// extractActionOwner reports the tracked owner of an extract action row that
// targets the given entity.
func extractActionOwner(row relay.Row, target uint64, tracked map[uint64]bool) (uint64, bool) {
	if row == nil {
		return 0, false
	}
	owner, _ := relay.ToUint64(row["entity_id"])
	if !tracked[owner] {
		return 0, false
	}
	action, _ := relay.EnumIndex(row["action_type"])
	if action != ActionExtract {
		return 0, false
	}
	t, ok := optionValue(row["target"])
	if !ok {
		return 0, false
	}
	if id, ok := relay.ToUint64(t); ok && id == target {
		return owner, true
	}
	return 0, false
}

func extractOwner(st *Store, target uint64, tracked map[uint64]bool) uint64 {
	for _, row := range st.Rows("player_action_state") {
		if owner, ok := extractActionOwner(row, target, tracked); ok {
			return owner
		}
	}
	return 0
}

// extractOwnerFromChanges reads the extract action as it was before the
// transaction. The server ends the action in the same transaction that
// removes the depleted node, so the store no longer has it.
func extractOwnerFromChanges(changes []Change, target uint64, tracked map[uint64]bool) uint64 {
	for _, ch := range changes {
		if ch.Table != "player_action_state" {
			continue
		}
		for _, row := range []relay.Row{ch.Before, ch.After} {
			if owner, ok := extractActionOwner(row, target, tracked); ok {
				return owner
			}
		}
	}
	return 0
}

// buildingDescriptionID resolves the building description behind a row with
// a building_entity_id. It returns 0 when the building is not in the store.
func buildingDescriptionID(st *Store, row relay.Row) int {
	buildingID, ok := relay.ToUint64(row["building_entity_id"])
	if !ok {
		return 0
	}
	building, ok := st.Row("building_state", buildingID)
	if !ok {
		return 0
	}
	descID, _ := relay.ToInt(building["building_description_id"])
	return descID
}

// resourceNameOfRow resolves a resource_state row to its display name.
func resourceNameOfRow(row relay.Row, static *Static) (string, bool) {
	if row == nil {
		return "", false
	}
	resourceID, ok := relay.ToInt(row["resource_id"])
	if !ok {
		return "", false
	}
	res, ok := static.Resource(resourceID)
	if !ok {
		return "", false
	}
	return res.Name, true
}

func resourceName(st *Store, static *Static, target uint64) string {
	state, ok := st.Row("resource_state", target)
	if !ok {
		return ""
	}
	name, _ := resourceNameOfRow(state, static)
	return name
}

// resourceIDFromChanges reads a resource_state row's description id from the
// transaction, when the depletion removes the row.
func resourceIDFromChanges(changes []Change, target uint64) int {
	for _, ch := range changes {
		if ch.Table != "resource_state" {
			continue
		}
		for _, row := range []relay.Row{ch.Before, ch.After} {
			if row == nil {
				continue
			}
			if id, ok := relay.ToInt(row["resource_id"]); ok {
				return id
			}
		}
	}
	return 0
}

// resourceIDOf returns the description id of a stored resource_state row.
func resourceIDOf(st *Store, target uint64) int {
	row, ok := st.Row("resource_state", target)
	if !ok {
		return 0
	}
	id, _ := relay.ToInt(row["resource_id"])
	return id
}

// resourceNameFromChanges reads the node's description from the row as it
// was before the transaction, when the depletion removes it.
func resourceNameFromChanges(changes []Change, static *Static, target uint64) string {
	for _, ch := range changes {
		if ch.Table != "resource_state" {
			continue
		}
		for _, row := range []relay.Row{ch.Before, ch.After} {
			if name, ok := resourceNameOfRow(row, static); ok {
				return name
			}
		}
	}
	return ""
}

// projectWorkers are the tracked accounts whose craft action is tied to the
// given project, including public projects owned by someone else. They are
// resolved the same way as the current action display.
func projectWorkers(st *Store, changes []Change, project uint64, projectRow relay.Row, building uint64, recipe int, tracked map[uint64]bool, now time.Time) []uint64 {
	candidates := map[uint64]bool{}
	includeRow := func(row relay.Row) {
		if !craftRowMatches(row, building, recipe) {
			return
		}
		if owner, ok := relay.ToUint64(row["entity_id"]); ok && tracked[owner] {
			candidates[owner] = true
		}
	}
	for _, row := range st.Rows("player_action_state") {
		includeRow(row)
	}
	// A completion can end the helper's action in the same transaction, after
	// which the action row is no longer in the store.
	for _, ch := range changes {
		if ch.Table == "player_action_state" {
			includeRow(ch.Before)
			includeRow(ch.After)
		}
	}
	// The action row can also end shortly before the project completion.
	for id := range tracked {
		if b, r, at, ok := st.LastCraft(id); ok && b == building && r == recipe && now.Sub(at) < 2*time.Minute {
			candidates[id] = true
		}
	}
	var out []uint64
	for id := range candidates {
		row, ok := resolveCraftProject(st, id, building, recipe, project, projectRow)
		if !ok {
			continue
		}
		if resolved, _ := relay.ToUint64(row["entity_id"]); resolved == project {
			out = append(out, id)
		}
	}
	return out
}

func craftRowMatches(row relay.Row, building uint64, recipe int) bool {
	_, b, r, ok := craftRowTarget(row)
	return ok && b == building && r == recipe
}

// hasOpenPassive reports whether the account still has queued or processing
// crafts of the recipe. One notification per item follows its slowest entry.
func hasOpenPassive(st *Store, account uint64, recipe int) bool {
	for _, row := range st.RowsWhere("passive_craft_state", "owner_entity_id", account) {
		if r, _ := relay.ToInt(row["recipe_id"]); r != recipe {
			continue
		}
		status, _ := relay.EnumIndex(row["status"])
		if status == PassiveQueued || status == PassiveProcessing {
			return true
		}
	}
	return false
}

// completedPassives counts the account's finished, uncollected crafts of the
// recipe. Earlier ones of the queue finished in transactions that stayed
// silent, so their rows carry the batch size.
func completedPassives(st *Store, account uint64, recipe int) int {
	n := 0
	for _, row := range st.RowsWhere("passive_craft_state", "owner_entity_id", account) {
		if r, _ := relay.ToInt(row["recipe_id"]); r != recipe {
			continue
		}
		if status, _ := relay.EnumIndex(row["status"]); status == PassiveComplete {
			n++
		}
	}
	return max(n, 1)
}
