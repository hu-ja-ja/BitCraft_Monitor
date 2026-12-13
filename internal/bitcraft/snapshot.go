package bitcraft

import (
	"sort"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// Account is a tracked player.
type Account struct {
	EntityID uint64 `json:"entity_id"`
	Username string `json:"username"`
	Region   int    `json:"region"`
}

// PassiveCraft is one passive craft owned by an account.
type PassiveCraft struct {
	RecipeID  int
	Name      string
	Building  string
	Status    int // 0 queued, 1 processing, 2 complete
	ETA       time.Time
	Remaining time.Duration
	Count     int // crafts merged into this entry
}

// Travel is the player's current movement.
type Travel struct {
	Walking bool
	DestX   int
	DestZ   int
	// EndsAt is the end of the last move leg. The server never sends an
	// arrival row, so this is what tells a finished walk from a stopped one.
	EndsAt time.Time
}

// CurrentAction is the crafting project or gathering node the player is
// working on right now. Value/Max are the project's action count or the
// resource's health.
type CurrentAction struct {
	ActionType int
	RecipeID   int
	Name       string
	Target     uint64
	HasTarget  bool
	Value      float64
	Max        float64
}

// AccountView is one account's display state.
type AccountView struct {
	EntityID   uint64
	Username   string
	Region     int
	RegionName string
	HasData    bool
	Connected  bool
	Online     bool
	Stamina    float64
	MaxStamina float64
	Health     float64
	MaxHealth  float64
	Current    *CurrentAction
	Passive    []PassiveCraft
	Travel     *Travel
}

// Snapshot is everything the overlay needs for one frame.
type Snapshot struct {
	Now      time.Time
	Relay    relay.State
	Static   int // 0 loading, 1 ready, 2 failed
	Accounts []AccountView
}

const (
	PassiveQueued     = 0
	PassiveProcessing = 1
	PassiveComplete   = 2
)

// BuildAccountView derives one account's display state from its region store.
func BuildAccountView(acc Account, st *Store, static *Static, regionName string, now time.Time) AccountView {
	v := AccountView{
		EntityID:   acc.EntityID,
		Username:   acc.Username,
		Region:     acc.Region,
		RegionName: regionName,
	}
	if st == nil {
		return v
	}
	if row, ok := st.Row("player_state", acc.EntityID); ok {
		v.HasData = true
		v.Online, _ = relay.ToBool(row["signed_in"])
	} else {
		for _, table := range []string{"stamina_state", "health_state", "character_stats_state", "mobile_entity_state"} {
			if _, ok := st.Row(table, acc.EntityID); ok {
				v.HasData = true
				break
			}
		}
	}
	if row, ok := st.Row("stamina_state", acc.EntityID); ok {
		v.Stamina, _ = relay.ToFloat64(row["stamina"])
	}
	if row, ok := st.Row("health_state", acc.EntityID); ok {
		v.Health, _ = relay.ToFloat64(row["health"])
	}
	if row, ok := st.Row("character_stats_state", acc.EntityID); ok {
		if values, ok := row["values"].([]any); ok {
			if len(values) > 0 {
				v.MaxHealth, _ = relay.ToFloat64(values[0])
			}
			if len(values) > 1 {
				v.MaxStamina, _ = relay.ToFloat64(values[1])
			}
		}
	}
	v.Travel = travelState(st, acc.EntityID, now)

	v.Current = currentAction(st, static, acc.EntityID)

	for _, row := range st.RowsWhere("passive_craft_state", "owner_entity_id", acc.EntityID) {
		recipeID, _ := relay.ToInt(row["recipe_id"])
		status, _ := relay.EnumIndex(row["status"])
		craft := PassiveCraft{
			RecipeID: recipeID,
			Name:     static.RecipeName(recipeID),
			Building: buildingName(st, static, row),
			Status:   status,
			Count:    1,
		}
		if recipe, ok := static.Recipe(recipeID); ok && status == PassiveProcessing {
			if micros, ok := relay.TimestampMicros(row["timestamp"]); ok {
				craft.ETA = time.UnixMicro(micros).Add(time.Duration(recipe.Time * float64(time.Second)))
				craft.Remaining = craft.ETA.Sub(now)
			}
		}
		v.Passive = append(v.Passive, craft)
	}
	// The same recipe occupies one row per queue slot. Show it once, with the
	// longest remaining time as its face.
	merged := map[int]int{}
	out := v.Passive[:0]
	for _, c := range v.Passive {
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
	v.Passive = out

	sort.SliceStable(v.Passive, func(i, j int) bool {
		a, b := v.Passive[i], v.Passive[j]
		if a.Status != b.Status {
			return a.Status < b.Status
		}
		if a.Status == PassiveProcessing {
			return a.ETA.Before(b.ETA)
		}
		return a.Name < b.Name
	})

	return v
}

// travelGrace bridges the gap between two move legs. The server stores the
// last leg's start and duration, so the end is known before the final row
// update arrives.
const travelGrace = 3 * time.Second

// travelState returns the current walk, if the base action is a move whose
// leg has not ended yet. Travel is client-driven: the server never reports
// arrival, only the end time of the last leg.
func travelState(st *Store, id uint64, now time.Time) *Travel {
	var row relay.Row
	for _, r := range st.RowsWhere("player_action_state", "entity_id", id) {
		action, _ := relay.EnumIndex(r["action_type"])
		if action != 22 && action != 23 { // playerMove, deployableMove
			continue
		}
		// move_deployable gives every rider the same DeployableMove row.
		// Only slot 0 controls the boat or mount.
		if action == 23 && !isDeployableDriver(st, id) {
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
	start, ok := relay.ToUint64(row["start_time"])
	if !ok {
		return nil
	}
	duration, ok := relay.ToInt(row["duration"])
	if !ok || duration < 0 {
		return nil
	}
	end := time.UnixMilli(int64(start)).Add(time.Duration(duration) * time.Millisecond)
	if now.After(end.Add(travelGrace)) {
		return nil
	}
	t := &Travel{Walking: true, EndsAt: end}
	if m, ok := st.Row("mobile_entity_state", id); ok {
		t.DestX, _ = relay.ToInt(m["destination_x"])
		t.DestZ, _ = relay.ToInt(m["destination_z"])
	}
	return t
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

// currentAction picks the base layer's action, or the upper body's when the
// base is idle. Only crafting projects and gathering are shown: attacks and
// the other player actions are ignored.
func currentAction(st *Store, static *Static, id uint64) *CurrentAction {
	rows := st.RowsWhere("player_action_state", "entity_id", id)
	if len(rows) == 0 {
		return nil
	}
	var base, upper relay.Row
	for _, row := range rows {
		layer, _ := relay.EnumIndex(row["layer"])
		if layer == 0 {
			base = row
		} else {
			upper = row
		}
	}
	row := base
	if row == nil {
		row = upper
	}
	if row == nil {
		return nil
	}
	actionType, _ := relay.EnumIndex(row["action_type"])
	switch actionType {
	case 20: // craft
		return craftAction(st, static, id, row)
	case 4: // extract
		return gatherAction(st, static, row)
	default:
		return nil
	}
}

func craftAction(st *Store, static *Static, owner uint64, row relay.Row) *CurrentAction {
	action := &CurrentAction{ActionType: 20, RecipeID: -1}
	if recipe, ok := optionValue(row["recipe_id"]); ok {
		if id, ok := relay.ToInt(recipe); ok {
			action.RecipeID = id
			action.Name = static.RecipeName(id)
		}
	}
	if target, ok := optionValue(row["target"]); ok {
		if id, ok := relay.ToUint64(target); ok {
			action.Target = id
			action.HasTarget = true
		}
	}
	project, ok := relay.Row(nil), false
	if id, found := st.CraftProject(owner); found {
		if row, exists := st.Row("progressive_action_state", id); exists &&
			projectMatches(row, action.Target, action.RecipeID) {
			project, ok = row, true
		}
	}
	if !ok {
		project, ok = findProject(st, owner, action.RecipeID, action.Target)
	}
	if !ok {
		return action
	}
	count, _ := relay.ToInt(project["craft_count"])
	progress, _ := relay.ToInt(project["progress"])
	recipe, ok := static.Recipe(action.RecipeID)
	if ok && recipe.Actions > 0 && count > 0 {
		action.Value = float64(progress)
		action.Max = float64(recipe.Actions * count)
	}
	return action
}

func gatherAction(st *Store, static *Static, row relay.Row) *CurrentAction {
	target, ok := optionValue(row["target"])
	if !ok {
		return nil
	}
	id, ok := relay.ToUint64(target)
	if !ok {
		return nil
	}
	action := &CurrentAction{ActionType: 4, RecipeID: -1, Target: id, HasTarget: true}
	if health, ok := st.Row("resource_health_state", id); ok {
		action.Value, _ = relay.ToFloat64(health["health"])
	}
	if state, ok := st.Row("resource_state", id); ok {
		if resourceID, ok := relay.ToInt(state["resource_id"]); ok {
			if res, ok := static.Resource(resourceID); ok {
				action.Name = res.Name
				action.Max = res.MaxHealth
			}
		}
	}
	return action
}

func findProject(st *Store, owner uint64, recipeID int, building uint64) (relay.Row, bool) {
	var best relay.Row
	var bestLock int64 = -1
	for _, row := range st.Rows("progressive_action_state") {
		if !projectMatches(row, building, recipeID) {
			continue
		}
		if owner != 0 {
			if id, _ := relay.ToUint64(row["owner_entity_id"]); id == owner {
				return row, true
			}
		}
		lock, _ := relay.TimestampMicros(row["lock_expiration"])
		if best == nil || lock > bestLock {
			best = row
			bestLock = lock
		}
	}
	return best, best != nil
}

// projectMatches applies the building and recipe filters of findProject, with
// zero meaning any building and a negative recipe meaning any recipe.
func projectMatches(row relay.Row, building uint64, recipeID int) bool {
	if building != 0 {
		if id, _ := relay.ToUint64(row["building_entity_id"]); id != building {
			return false
		}
	}
	if recipeID >= 0 {
		if id, _ := relay.ToInt(row["recipe_id"]); id != recipeID {
			return false
		}
	}
	return true
}

// optionValue reads SpacetimeDB's Option encoding, [variant, payload], where
// variant 0 is some.
func optionValue(v any) (any, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) != 2 {
		return nil, false
	}
	idx, ok := relay.ToInt(arr[0])
	if !ok || idx != 0 {
		return nil, false
	}
	return arr[1], true
}

// playerActionTypes is PlayerActionType's variant order in the game schema.
var playerActionTypes = []string{
	"none",
	"attack",
	"destroyPaving",
	"stationaryEmote",
	"extract",
	"paveTile",
	"spawnCargo",
	"build",
	"deconstruct",
	"repairBuilding",
	"resupplyClaim",
	"cargoPickUp",
	"terraform",
	"deployDeployable",
	"storeDeployable",
	"sleep",
	"teleport",
	"death",
	"climb",
	"useItem",
	"craft",
	"convertItems",
	"playerMove",
	"deployableMove",
	"resupplyEmpireNode",
	"setHome",
	"useElevator",
	"mobileEmote",
	"placePillarShaping",
	"destroyPillarShaping",
	"abilityCustom",
	"prospect",
	"placePlaceable",
	"interactPlaceable",
}

// ActionTypeName returns the game's name for an action type index.
func ActionTypeName(index int) string {
	if index >= 0 && index < len(playerActionTypes) {
		return playerActionTypes[index]
	}
	return ""
}
