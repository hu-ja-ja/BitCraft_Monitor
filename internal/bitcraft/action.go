package bitcraft

import "github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"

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
	if action, _ := relay.EnumIndex(upper["action_type"]); action == ActionAttack {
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
	case ActionAttack: // attack
		return attackAction(st, static, row)
	case ActionExtract: // extract
		return gatherAction(st, static, row)
	case ActionBuild: // build
		return buildAction(st, static, row)
	case ActionTerraform: // terraform
		return terraformAction(st, static, row)
	case ActionCraft: // craft
		return craftAction(st, static, id, row)
	default:
		return nil
	}
}

func buildAction(st *Store, static *Static, row relay.Row) *CurrentAction {
	action := &CurrentAction{ActionType: ActionBuild, RecipeID: -1}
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
	action := &CurrentAction{ActionType: ActionTerraform, RecipeID: -1}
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
		return &CurrentAction{ActionType: ActionAttack, RecipeID: -1}
	}
	id, ok := relay.ToUint64(target)
	if !ok {
		return nil
	}
	action := &CurrentAction{ActionType: ActionAttack, RecipeID: -1, Target: id, HasTarget: true}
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
	action := &CurrentAction{ActionType: ActionCraft, RecipeID: -1}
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
	action := &CurrentAction{ActionType: ActionExtract, RecipeID: -1, Target: id, HasTarget: true}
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
