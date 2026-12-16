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
	// AssetRegions are regions the player left but where owned assets
	// (passive crafts, growing placeables) still need watching. Empty when
	// the player is only in Region.
	AssetRegions []int `json:"asset_regions,omitempty"`
	// WindowKey optionally names the game window for this account: a local
	// Windows username (native multibox) or a Sandboxie sandbox name.
	// Empty means resolve it from bitcraft-preview's config.
	WindowKey string `json:"window_key,omitempty"`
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
	// EndsAt is the end of the last move leg. The server never sends an
	// arrival row, so this is what tells a finished walk from a stopped one.
	EndsAt time.Time
}

// Placeable is one growing placeable owned by an account.
type Placeable struct {
	PlaceableID int
	Name        string
	Remaining   time.Duration
	Count       int // placeables of this kind merged into one entry
}

// CurrentAction is the job the player is working on right now. Value/Max
// are the project's action count, the resource's health or the terraform
// progress and required actions.
type CurrentAction struct {
	ActionType int
	RecipeID   int
	Name       string
	Target     uint64
	HasTarget  bool
	Value      float64
	Max        float64
}

// ActiveBuff is one buff currently on an account.
type ActiveBuff struct {
	ID         int
	Name       string
	Icon       rune
	Beneficial bool
	Remaining  time.Duration
	Persistent bool
	Stats      []ActiveBuffStat
}

// ActiveBuffStat is one effect of an active buff, with its displayed name.
type ActiveBuffStat struct {
	Name    string
	Value   float64
	Percent bool
}

// AccountView is one account's display state.
type AccountView struct {
	EntityID   uint64
	Username   string
	Region     int
	WindowKey  string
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
	Placeables []Placeable
	Buffs      []ActiveBuff
	Travel     *Travel
}

// Snapshot is everything the overlay needs for one frame.
type Snapshot struct {
	Now         time.Time
	Relay       relay.State
	RelayPingMs int64 // the slowest live region's ping, 0 when unknown
	Static      int   // 0 loading, 1 ready, 2 failed
	Accounts    []AccountView
}

const (
	PassiveQueued     = 0
	PassiveProcessing = 1
	PassiveComplete   = 2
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
	}
	if st != nil {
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
		v.Buffs = activeBuffs(st, static, acc.EntityID, now)
	}

	for _, store := range stores {
		for _, row := range store.RowsWhere("passive_craft_state", "owner_entity_id", acc.EntityID) {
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
			v.Passive = append(v.Passive, craft)
		}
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

	for _, store := range stores {
		timers := map[uint64]relay.Row{}
		for _, row := range store.Rows("placeable_growth_timer") {
			if id, ok := relay.ToUint64(row["entity_id"]); ok {
				timers[id] = row
			}
		}
		for _, row := range store.RowsWhere("placeable_state", "owner_entity_id", acc.EntityID) {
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
			v.Placeables = append(v.Placeables, Placeable{
				PlaceableID: placeableID,
				Name:        static.PlaceableName(placeableID),
				Remaining:   time.UnixMicro(micros).Sub(now),
				Count:       1,
			})
		}
	}
	// The same placeable planted several times shows once, with the longest
	// remaining time as its face, like passive crafts.
	mergedPlaceables := map[int]int{}
	outPlaceables := v.Placeables[:0]
	for _, p := range v.Placeables {
		if i, ok := mergedPlaceables[p.PlaceableID]; ok {
			outPlaceables[i].Count += p.Count
			if p.Remaining > outPlaceables[i].Remaining {
				p.Count = outPlaceables[i].Count
				outPlaceables[i] = p
			}
			continue
		}
		mergedPlaceables[p.PlaceableID] = len(outPlaceables)
		outPlaceables = append(outPlaceables, p)
	}
	v.Placeables = outPlaceables
	sort.SliceStable(v.Placeables, func(i, j int) bool {
		a, b := v.Placeables[i], v.Placeables[j]
		if a.Remaining != b.Remaining {
			return a.Remaining < b.Remaining
		}
		return a.Name < b.Name
	})

	return v
}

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

// cargoBuffID is Carrying Cargo, BitCraft's badge while a heavy load slows
// the player: its only effect reads as Movement Multiplier 0%.
const cargoBuffID = 11

// activeBuffs reads the account's active buffs and drops expired rows. The
// server keeps every buff ever seen, with a zero start timestamp once it ends.
func activeBuffs(st *Store, static *Static, id uint64, now time.Time) []ActiveBuff {
	row, ok := st.Row("active_buff_state", id)
	if !ok {
		return nil
	}
	list, ok := row["active_buffs"].([]any)
	if !ok {
		return nil
	}
	buffs := make([]ActiveBuff, 0, len(list))
	for _, raw := range list {
		fields, ok := raw.([]any)
		if !ok || len(fields) < 3 {
			continue
		}
		buffID, ok := relay.ToInt(fields[0])
		if !ok {
			continue
		}
		// Carrying Cargo only says Movement Multiplier 0%: a badge with
		// nothing under it, so it stays out of the list.
		if buffID == cargoBuffID {
			continue
		}
		start, ok := buffTimestamp(fields[1])
		if !ok || start <= 0 {
			continue
		}
		duration, ok := relay.ToInt(fields[2])
		if !ok {
			continue
		}
		desc, ok := static.Buff(buffID)
		if !ok || desc.Name == "" {
			continue
		}
		var values []float64
		if len(fields) > 3 {
			if arr, ok := fields[3].([]any); ok {
				values = make([]float64, 0, len(arr))
				for _, raw := range arr {
					if v, ok := relay.ToFloat64(raw); ok {
						values = append(values, v)
					}
				}
			}
		}
		b := ActiveBuff{ID: buffID, Name: desc.Name, Icon: desc.Icon, Beneficial: desc.Beneficial}
		for i, stat := range desc.Stats {
			value := stat.Value
			if i < len(values) {
				value = values[i]
			}
			name := static.StatName(stat.Type)
			if name == "" {
				continue
			}
			b.Stats = append(b.Stats, ActiveBuffStat{Name: name, Value: value, Percent: stat.Percent})
		}
		if duration < 0 {
			b.Persistent = true
		} else {
			end := time.Unix(start, 0).Add(time.Duration(duration) * time.Second)
			if !now.Before(end) {
				continue
			}
			b.Remaining = end.Sub(now)
		}
		buffs = append(buffs, b)
	}
	sort.SliceStable(buffs, func(i, j int) bool {
		a, b := buffs[i], buffs[j]
		if a.Beneficial != b.Beneficial {
			return a.Beneficial
		}
		if a.Persistent != b.Persistent {
			return !a.Persistent
		}
		if a.Remaining != b.Remaining {
			return a.Remaining < b.Remaining
		}
		return a.Name < b.Name
	})
	return buffs
}

// buffTimestamp reads OnlineTimestamp's integer seconds.
func buffTimestamp(v any) (int64, bool) {
	switch x := v.(type) {
	case []any:
		if len(x) > 0 {
			n, ok := relay.ToInt(x[0])
			return int64(n), ok
		}
	case map[string]any:
		n, ok := relay.ToInt(x["value"])
		return int64(n), ok
	}
	n, ok := relay.ToInt(v)
	return int64(n), ok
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
// base is idle. An attack on the upper body wins over a move, since the game
// runs the two together. Crafting, gathering, attacks, building and
// terraforming are shown.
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
	if action, _ := relay.EnumIndex(upper["action_type"]); action == 1 {
		row = upper
	}
	if row == nil {
		row = upper
	}
	if row == nil {
		return nil
	}
	actionType, _ := relay.EnumIndex(row["action_type"])
	switch actionType {
	case 1: // attack
		return attackAction(st, static, row)
	case 4: // extract
		return gatherAction(st, static, row)
	case 7: // build
		return buildAction(st, static, row)
	case 12: // terraform
		return terraformAction(st, static, row)
	case 20: // craft
		return craftAction(st, static, id, row)
	default:
		return nil
	}
}

func buildAction(st *Store, static *Static, row relay.Row) *CurrentAction {
	action := &CurrentAction{ActionType: 7, RecipeID: -1}
	target, ok := optionValue(row["target"])
	if !ok {
		return action
	}
	site, ok := relay.ToUint64(target)
	if !ok {
		return action
	}
	action.Target = site
	action.HasTarget = true
	recipe := 0
	if v, ok := optionValue(row["recipe_id"]); ok {
		recipe, _ = relay.ToInt(v)
	}
	progress := 0
	if siteRow, ok := st.Row("project_site_state", site); ok {
		if recipe == 0 {
			recipe, _ = relay.ToInt(siteRow["construction_recipe_id"])
		}
		if p, ok := relay.ToInt(siteRow["progress"]); ok {
			progress = p
		}
	}
	if recipe == 0 {
		return action
	}
	action.RecipeID = recipe
	if c, ok := static.Construction(recipe); ok {
		action.Name = static.ConstructionName(recipe)
		action.Value = float64(progress)
		action.Max = float64(c.Actions)
	}
	return action
}

func terraformAction(st *Store, static *Static, row relay.Row) *CurrentAction {
	action := &CurrentAction{ActionType: 12, RecipeID: -1}
	target, ok := optionValue(row["target"])
	if !ok {
		return action
	}
	site, ok := relay.ToUint64(target)
	if !ok {
		return action
	}
	v, ok := optionValue(row["recipe_id"])
	if !ok {
		return action
	}
	difference, ok := relay.ToInt(v)
	if !ok {
		return action
	}
	action.RecipeID = difference
	action.Max = float64(static.TerraformActions(difference))
	if siteRow, ok := st.Row("terraform_progress_state", site); ok {
		if p, ok := relay.ToInt(siteRow["progress"]); ok {
			action.Value = float64(max(p, 0))
		}
	}
	return action
}

func attackAction(st *Store, static *Static, row relay.Row) *CurrentAction {
	target, ok := optionValue(row["target"])
	if !ok {
		return &CurrentAction{ActionType: 1, RecipeID: -1}
	}
	id, ok := relay.ToUint64(target)
	if !ok {
		return nil
	}
	action := &CurrentAction{ActionType: 1, RecipeID: -1, Target: id, HasTarget: true}
	if state, ok := st.Row("enemy_state", id); ok {
		typ, ok := relay.EnumIndex(state["enemy_type"])
		if !ok {
			typ, _ = relay.ToInt(state["enemy_type"])
		}
		action.Name = static.EnemyName(typ)
	}
	return action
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
	project, ok := resolveCraftProject(st, owner, action.Target, action.RecipeID, 0, nil)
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

// resolveCraftProject returns the project an account's craft action at the
// building and recipe is working on. It prefers the project the last craft
// transaction stepped, then falls back to findProject. extraID/extraRow name a
// project that is no longer in the store, such as one removed on completion.
func resolveCraftProject(st *Store, owner uint64, building uint64, recipeID int, extraID uint64, extraRow relay.Row) (relay.Row, bool) {
	if id, found := st.CraftProject(owner); found {
		if row, exists := st.Row("progressive_action_state", id); exists &&
			projectMatches(row, building, recipeID) {
			return row, true
		}
		if id == extraID && extraRow != nil && projectMatches(extraRow, building, recipeID) {
			return extraRow, true
		}
	}
	return findProject(st, owner, recipeID, building, extraRow)
}

func findProject(st *Store, owner uint64, recipeID int, building uint64, extraRow relay.Row) (relay.Row, bool) {
	var best relay.Row
	var bestLock int64 = -1
	consider := func(row relay.Row) bool {
		if !projectMatches(row, building, recipeID) {
			return false
		}
		if owner != 0 {
			if id, _ := relay.ToUint64(row["owner_entity_id"]); id == owner {
				best = row
				return true
			}
		}
		lock, _ := relay.TimestampMicros(row["lock_expiration"])
		if best == nil || lock > bestLock {
			best = row
			bestLock = lock
		}
		return false
	}
	for _, row := range st.Rows("progressive_action_state") {
		if consider(row) {
			return best, true
		}
	}
	if extraRow != nil {
		if consider(extraRow) {
			return best, true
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
