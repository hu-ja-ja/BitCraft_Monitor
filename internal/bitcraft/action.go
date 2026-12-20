package bitcraft

import "github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"

// attacking reports whether the player currently has an attack action.
func attacking(st *Store, id uint64) bool {
	for _, row := range st.RowsWhere("player_action_state", "entity_id", id) {
		if action, _ := relay.EnumIndex(row["action_type"]); action == ActionAttack {
			return true
		}
	}
	return false
}

// selectActionRow picks the base layer's action row, or the upper body's when
// the base row is absent.
func selectActionRow(rows []relay.Row) relay.Row {
	var base, upper relay.Row
	for _, row := range rows {
		layer, _ := relay.EnumIndex(row["layer"])
		if layer == 0 {
			base = row
		} else {
			upper = row
		}
	}
	if base != nil {
		return base
	}
	return upper
}

func isWorkAction(actionType int) bool {
	switch actionType {
	case ActionExtract, ActionBuild, ActionTerraform, ActionCraft:
		return true
	}
	return false
}

func resolveAction(st *Store, static *Static, owner uint64, row relay.Row, project uint64) *CurrentAction {
	actionType, _ := relay.EnumIndex(row["action_type"])
	switch actionType {
	case ActionExtract:
		return gatherAction(st, static, row)
	case ActionBuild:
		return buildAction(st, static, row)
	case ActionTerraform:
		return terraformAction(st, static, row)
	case ActionCraft:
		return craftAction(st, static, owner, row, project)
	default:
		return nil
	}
}

// workRowPaused reports a work row the player stopped without moving away,
// such as Esc leaving client_cancel and a cancelled action result behind.
func workRowPaused(row relay.Row) bool {
	if cancel, ok := relay.ToBool(row["client_cancel"]); ok && cancel {
		return true
	}
	result, ok := relay.EnumIndex(row["last_action_result"])
	return ok && result == 3
}

// currentAction picks the base layer's action, or the upper body's when the
// base is idle. Crafting, gathering, building and terraforming are shown. When
// the work pauses without movement, the last work row stays displayed from
// the store's current target rows.
func currentAction(st *Store, static *Static, id uint64) *CurrentAction {
	// Attack has priority over paused work and any other action row so the
	// status line shows ATTACKING instead of a paused work bar.
	if attacking(st, id) {
		return nil
	}
	rows := st.RowsWhere("player_action_state", "entity_id", id)
	row := selectActionRow(rows)
	if row != nil {
		actionType, _ := relay.EnumIndex(row["action_type"])
		if isWorkAction(actionType) {
			if !workRowPaused(row) {
				return resolveAction(st, static, id, row, 0)
			}
		} else if actionType != 0 {
			return nil
		}
	}
	work, ok := st.stickyWorkFor(id)
	if !ok {
		return nil
	}
	action := resolveAction(st, static, id, work.row, work.project)
	if action == nil || stickyActionFinished(st, static, id, work.row, work.project) {
		st.ClearSticky(id)
		return nil
	}
	action.Paused = true
	return action
}

// stickyActionFinished reports whether the paused work's target is complete,
// so another player finishing a helped project clears it too.
func stickyActionFinished(st *Store, static *Static, owner uint64, row relay.Row, project uint64) bool {
	actionType, _ := relay.EnumIndex(row["action_type"])
	switch actionType {
	case ActionExtract:
		target, ok := actionTarget(row)
		if !ok {
			return true
		}
		health, ok := st.Row("resource_health_state", target)
		if !ok {
			// The target may simply not be subscribed yet; target fetch
			// decides whether a missing row is a completed node.
			return false
		}
		v, _ := relay.ToFloat64(health["health"])
		return v <= 0
	case ActionBuild:
		target, ok := actionTarget(row)
		if !ok {
			return true
		}
		site, ok := st.Row("project_site_state", target)
		if !ok {
			return false
		}
		recipe := 0
		if v, ok := optionValue(row["recipe_id"]); ok {
			recipe, _ = relay.ToInt(v)
		}
		if recipe == 0 {
			recipe, _ = relay.ToInt(site["construction_recipe_id"])
		}
		if recipe == 0 {
			return true
		}
		c, ok := static.Construction(recipe)
		if !ok || c.Actions <= 0 {
			return false
		}
		progress, _ := relay.ToInt(site["progress"])
		return progress >= c.Actions
	case ActionCraft:
		_, building, recipe, ok := craftRowTarget(row)
		if !ok {
			return true
		}
		projectRow, ok := resolveCraftProjectFor(st, owner, building, recipe, project)
		if !ok {
			return false
		}
		r, ok := static.Recipe(recipe)
		count, _ := relay.ToInt(projectRow["craft_count"])
		progress, _ := relay.ToInt(projectRow["progress"])
		if !ok || r.Actions <= 0 || count <= 0 {
			return false
		}
		return progress >= r.Actions*count
	case ActionTerraform:
		if _, ok := actionTarget(row); !ok {
			return true
		}
		return false
	}
	return true
}

func actionTarget(row relay.Row) (uint64, bool) {
	target, ok := optionValue(row["target"])
	if !ok {
		return 0, false
	}
	return relay.ToUint64(target)
}

// workTargetPresent reports whether the target row needed to show a work
// action exists in the store. A paused craft checks its pinned project only.
func workTargetPresent(st *Store, owner uint64, row relay.Row, project uint64) bool {
	actionType, _ := relay.EnumIndex(row["action_type"])
	switch actionType {
	case ActionExtract:
		target, ok := actionTarget(row)
		if !ok {
			return false
		}
		_, ok = st.Row("resource_health_state", target)
		return ok
	case ActionBuild:
		target, ok := actionTarget(row)
		if !ok {
			return false
		}
		_, ok = st.Row("project_site_state", target)
		return ok
	case ActionTerraform:
		target, ok := actionTarget(row)
		if !ok {
			return false
		}
		_, ok = st.Row("terraform_progress_state", target)
		return ok
	case ActionCraft:
		_, building, recipe, ok := craftRowTarget(row)
		if !ok {
			return false
		}
		if project != 0 {
			projectRow, ok := st.Row("progressive_action_state", project)
			return ok && projectMatches(projectRow, building, recipe)
		}
		_, ok = resolveCraftProject(st, owner, building, recipe, 0, nil)
		return ok
	}
	return false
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

func craftAction(st *Store, static *Static, owner uint64, row relay.Row, project uint64) *CurrentAction {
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
	projectRow, ok := resolveCraftProjectFor(st, owner, action.Target, action.RecipeID, project)
	if !ok {
		return action
	}
	count, _ := relay.ToInt(projectRow["craft_count"])
	progress, _ := relay.ToInt(projectRow["progress"])
	recipe, ok := static.Recipe(action.RecipeID)
	if ok && recipe.Actions > 0 && count > 0 {
		action.Value = float64(progress)
		action.Max = float64(recipe.Actions * count)
	}
	return action
}

// resolveCraftProjectFor resolves a craft action's project. A non-zero
// project pins paused work to the exact project it belonged to and never
// falls back to another project in the same building and recipe.
func resolveCraftProjectFor(st *Store, owner, building uint64, recipeID int, project uint64) (relay.Row, bool) {
	if project == 0 {
		return resolveCraftProject(st, owner, building, recipeID, 0, nil)
	}
	row, ok := st.Row("progressive_action_state", project)
	if !ok || !projectMatches(row, building, recipeID) {
		return nil, false
	}
	return row, true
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
