package bitcraft

import (
	"math"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// EventKind is a user-facing notification.
type EventKind int

const (
	EventStaminaFull EventKind = iota
	EventPassiveDone
	EventPlaceableGrown
	EventCraftDone
	EventGatherDone
	EventTravelDone
	EventBuildDone
	EventTerraformDone
)

// Event is a notification candidate.
type Event struct {
	Kind         EventKind
	AccountID    uint64
	RecipeID     int
	PlaceableID  int
	Building     uint64
	BuildingName string
	TargetName   string
	Count        int
	Value        float64
	Max          float64
}

type passiveCandidate struct {
	account      uint64
	building     uint64
	buildingName string
	recipe       int
}

type placeableKey struct {
	account     uint64
	placeableID int
}

// DetectEvents turns one transaction's row changes into notifications. now
// is the transaction time when the relay provides it.
func DetectEvents(changes []Change, st *Store, static *Static, tracked map[uint64]bool, now time.Time) []Event {
	var events []Event
	passive := map[[2]uint64]*passiveCandidate{}
	placeableRows := map[uint64]relay.Row{}
	for _, ch := range changes {
		if ch.Table != "placeable_state" {
			continue
		}
		row := ch.After
		if row == nil {
			row = ch.Before
		}
		if row != nil {
			placeableRows[ch.Key] = row
		}
	}
	placeables := map[placeableKey]int{}

	for _, ch := range changes {
		switch ch.Table {
		case "stamina_state":
			if !tracked[ch.Key] || ch.Before == nil || ch.After == nil {
				continue
			}
			before, ok1 := relay.ToFloat64(ch.Before["stamina"])
			after, ok2 := relay.ToFloat64(ch.After["stamina"])
			max := maxStamina(st, ch.Key)
			if ok1 && ok2 && max > 0 && before < max && after >= max {
				events = append(events, Event{Kind: EventStaminaFull, AccountID: ch.Key, Value: after, Max: max})
			}

		case "passive_craft_state":
			after := ch.After
			owner := ownerOf(ch)
			if after == nil || !tracked[owner] {
				continue
			}
			status, _ := relay.EnumIndex(after["status"])
			if status != PassiveComplete {
				continue
			}
			if ch.Before != nil {
				old, _ := relay.EnumIndex(ch.Before["status"])
				if old == PassiveComplete {
					continue
				}
			}
			building, _ := relay.ToUint64(after["building_entity_id"])
			recipe, _ := relay.ToInt(after["recipe_id"])
			key := [2]uint64{owner, uint64(recipe)}
			if passive[key] == nil {
				passive[key] = &passiveCandidate{
					account:      owner,
					building:     building,
					buildingName: buildingName(st, static, after),
					recipe:       recipe,
				}
			}

		case "placeable_growth_timer":
			if ch.After != nil || ch.Before == nil {
				continue
			}
			entityID, ok := relay.ToUint64(ch.Before["entity_id"])
			if !ok {
				continue
			}
			micros, ok := scheduleAtMicros(ch.Before["scheduled_at"])
			if !ok || now.Before(time.UnixMicro(micros)) {
				continue
			}
			row := placeableRows[entityID]
			if row == nil {
				if r, ok := st.Row("placeable_state", entityID); ok {
					row = r
				}
			}
			if row == nil {
				continue
			}
			owner, _ := relay.ToUint64(row["owner_entity_id"])
			if !tracked[owner] {
				continue
			}
			placeableID, _ := relay.ToInt(row["placeable_id"])
			placeables[placeableKey{account: owner, placeableID: placeableID}]++

		case "progressive_action_state":
			row := ch.After
			if row == nil {
				// A finished project can be removed in the same transaction
				// that removes the action row; its last state is Before.
				row = ch.Before
			}
			if row == nil {
				continue
			}
			owner := ownerOf(ch)
			recipeID, _ := relay.ToInt(row["recipe_id"])
			count, _ := relay.ToInt(row["craft_count"])
			progress, _ := relay.ToInt(row["progress"])
			recipe, ok := static.Recipe(recipeID)
			if !ok || recipe.Actions <= 0 || count <= 0 {
				continue
			}
			total := recipe.Actions * count
			if progress < total {
				continue
			}
			if ch.After == nil && st.Completed(ch.Key) {
				// The project was already reported complete; this is the
				// collection that removes its row.
				continue
			}
			if ch.After != nil && ch.Before != nil {
				old, _ := relay.ToInt(ch.Before["progress"])
				if old >= total {
					continue
				}
			}
			building, _ := relay.ToUint64(row["building_entity_id"])
			buildingName := buildingName(st, static, row)
			accounts := map[uint64]bool{}
			if tracked[owner] {
				accounts[owner] = true
			}
			for _, worker := range projectWorkers(st, changes, ch.Key, row, building, recipeID, tracked, now) {
				accounts[worker] = true
			}
			for account := range accounts {
				events = append(events, Event{
					Kind:         EventCraftDone,
					AccountID:    account,
					RecipeID:     recipeID,
					Building:     building,
					BuildingName: buildingName,
				})
			}
			st.MarkCompleted(ch.Key)

		case "project_site_state":
			row := ch.After
			if row == nil {
				row = ch.Before
			}
			if row == nil {
				continue
			}
			recipeID, _ := relay.ToInt(row["construction_recipe_id"])
			recipe, ok := static.Construction(recipeID)
			if !ok || recipe.Actions <= 0 {
				continue
			}
			progress, _ := relay.ToInt(row["progress"])
			if progress < recipe.Actions {
				continue
			}
			if ch.After == nil && st.Completed(ch.Key) {
				continue
			}
			if ch.Before != nil {
				old, _ := relay.ToInt(ch.Before["progress"])
				if old >= recipe.Actions {
					continue
				}
			}
			name := static.ConstructionName(recipeID)
			for account := range actionTargetAccounts(st, changes, ActionBuild, ch.Key, tracked) {
				events = append(events, Event{
					Kind:         EventBuildDone,
					AccountID:    account,
					RecipeID:     recipeID,
					Building:     ch.Key,
					BuildingName: name,
				})
			}
			st.MarkCompleted(ch.Key)

		case "terraform_progress_state":
			if ch.Before == nil || ch.After == nil {
				continue
			}
			final, _ := relay.ToInt(ch.After["final_height_target"])
			next, _ := relay.ToInt(ch.After["next_height_target"])
			progress, _ := relay.ToInt(ch.After["progress"])
			oldFinal, _ := relay.ToInt(ch.Before["final_height_target"])
			oldNext, _ := relay.ToInt(ch.Before["next_height_target"])
			oldProgress, _ := relay.ToInt(ch.Before["progress"])
			if oldFinal == math.MaxInt16 || oldProgress < 0 {
				continue
			}
			// The game ends its terraform loop when the step that just
			// finished was the final target.
			if !(final == oldFinal && oldNext == final && oldNext != next && progress == 0) {
				continue
			}
			for account := range actionTargetAccounts(st, changes, ActionTerraform, ch.Key, tracked) {
				events = append(events, Event{
					Kind:      EventTerraformDone,
					AccountID: account,
					Building:  ch.Key,
				})
			}

		case "resource_health_state":
			before, ok1 := resourceHealth(ch.Before)
			after, ok2 := resourceHealth(ch.After)
			if !ok1 || before <= 0 || (ok2 && after > 0) {
				continue
			}
			owner := extractOwnerFromChanges(changes, ch.Key, tracked)
			if owner == 0 {
				owner = extractOwner(st, ch.Key, tracked)
			}
			if owner == 0 {
				continue
			}
			name := resourceNameFromChanges(changes, static, ch.Key)
			if name == "" {
				name = resourceName(st, static, ch.Key)
			}
			events = append(events, Event{
				Kind:       EventGatherDone,
				AccountID:  owner,
				Building:   ch.Key,
				TargetName: name,
			})

		}
	}

	for _, c := range passive {
		if hasOpenPassive(st, c.account, c.recipe) {
			continue
		}
		events = append(events, Event{
			Kind:         EventPassiveDone,
			AccountID:    c.account,
			RecipeID:     c.recipe,
			Building:     c.building,
			BuildingName: c.buildingName,
			Count:        completedPassives(st, c.account, c.recipe),
		})
	}
	for p, count := range placeables {
		events = append(events, Event{
			Kind:        EventPlaceableGrown,
			AccountID:   p.account,
			PlaceableID: p.placeableID,
			Count:       count,
		})
	}
	return events
}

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

func maxStamina(st *Store, account uint64) float64 {
	row, ok := st.Row("character_stats_state", account)
	if !ok {
		return 0
	}
	values, ok := row["values"].([]any)
	if !ok || len(values) < 2 {
		return 0
	}
	max, _ := relay.ToFloat64(values[1])
	return max
}

func resourceHealth(row relay.Row) (float64, bool) {
	if row == nil {
		return 0, false
	}
	return relay.ToFloat64(row["health"])
}

func extractOwner(st *Store, target uint64, tracked map[uint64]bool) uint64 {
	for _, row := range st.Rows("player_action_state") {
		owner, _ := relay.ToUint64(row["entity_id"])
		if !tracked[owner] {
			continue
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != ActionExtract {
			continue
		}
		t, ok := optionValue(row["target"])
		if !ok {
			continue
		}
		if id, ok := relay.ToUint64(t); ok && id == target {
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
			if row == nil {
				continue
			}
			owner, _ := relay.ToUint64(row["entity_id"])
			if !tracked[owner] {
				continue
			}
			action, _ := relay.EnumIndex(row["action_type"])
			if action != ActionExtract {
				continue
			}
			t, ok := optionValue(row["target"])
			if !ok {
				continue
			}
			if id, ok := relay.ToUint64(t); ok && id == target {
				return owner
			}
		}
	}
	return 0
}

func resourceName(st *Store, static *Static, target uint64) string {
	state, ok := st.Row("resource_state", target)
	if !ok {
		return ""
	}
	resourceID, ok := relay.ToInt(state["resource_id"])
	if !ok {
		return ""
	}
	res, ok := static.Resource(resourceID)
	if !ok {
		return ""
	}
	return res.Name
}

// resourceNameFromChanges reads the node's description from the row as it
// was before the transaction, when the depletion removes it.
func resourceNameFromChanges(changes []Change, static *Static, target uint64) string {
	for _, ch := range changes {
		if ch.Table != "resource_state" {
			continue
		}
		for _, row := range []relay.Row{ch.Before, ch.After} {
			if row == nil {
				continue
			}
			resourceID, ok := relay.ToInt(row["resource_id"])
			if !ok {
				continue
			}
			if res, ok := static.Resource(resourceID); ok {
				return res.Name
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
