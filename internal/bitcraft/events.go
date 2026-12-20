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
	EventSatiationChanged
	EventHealthChanged
	EventSpawn
)

// Event is a notification candidate.
type Event struct {
	Kind                  EventKind
	AccountID             uint64
	RecipeID              int
	PlaceableID           int
	Building              uint64
	BuildingName          string
	BuildingDescriptionID int
	ResourceID            int
	TargetName            string
	Count                 int
	Value                 float64
	Max                   float64
	Used                  float64
	// Loss is the previous HP minus the current HP; negative on healing.
	Loss float64
	// Spawn identifies the spawned row, with EntityID naming the newly
	// inserted entity.
	Spawn    SpawnRef
	EntityID uint64
}

type passiveCandidate struct {
	account      uint64
	building     uint64
	buildingName string
	buildingDesc int
	recipe       int
}

type placeableKey struct {
	account     uint64
	placeableID int
}

// detector carries one transaction's detection state across the per-table
// handlers. passive candidates and grown placeables are collected during the
// pass and emitted at the end, once the whole transaction is known.
type detector struct {
	st            *Store
	static        *Static
	tracked       map[uint64]bool
	now           time.Time
	changes       []Change
	placeableRows map[uint64]relay.Row
	passive       map[[2]uint64]*passiveCandidate
	placeables    map[placeableKey]int
	grown         map[uint64]bool
	events        []Event
}

// DetectEvents turns one transaction's row changes into notifications. now
// is the transaction time when the relay provides it.
func DetectEvents(changes []Change, st *Store, static *Static, tracked map[uint64]bool, now time.Time) []Event {
	d := &detector{
		st:            st,
		static:        static,
		tracked:       tracked,
		now:           now,
		changes:       changes,
		placeableRows: placeableRowsOf(changes),
		passive:       map[[2]uint64]*passiveCandidate{},
		placeables:    map[placeableKey]int{},
		grown:         map[uint64]bool{},
	}
	for _, ch := range changes {
		switch ch.Table {
		case "stamina_state":
			d.stamina(ch)
		case "passive_craft_state":
			d.passiveCraft(ch)
		case "placeable_state":
			d.placeable(ch)
		case "placeable_growth_timer":
			d.placeableTimer(ch)
		case "progressive_action_state":
			d.progressive(ch)
		case "project_site_state":
			d.projectSite(ch)
		case "terraform_progress_state":
			d.terraform(ch)
		case "resource_health_state":
			d.resourceHealth(ch)
		case "satiation_state":
			d.satiation(ch)
		case "health_state":
			d.health(ch)
		}
	}
	for _, c := range d.passive {
		if hasOpenPassive(st, c.account, c.recipe) {
			continue
		}
		d.events = append(d.events, Event{
			Kind:                  EventPassiveDone,
			AccountID:             c.account,
			RecipeID:              c.recipe,
			Building:              c.building,
			BuildingName:          c.buildingName,
			BuildingDescriptionID: c.buildingDesc,
			Count:                 completedPassives(st, c.account, c.recipe),
		})
	}
	for p, count := range d.placeables {
		d.events = append(d.events, Event{
			Kind:        EventPlaceableGrown,
			AccountID:   p.account,
			PlaceableID: p.placeableID,
			Count:       count,
		})
	}
	return d.events
}

// placeableRowsOf indexes the transaction's placeable rows by entity, so a
// growth timer that ends in the same transaction can find its placeable.
func placeableRowsOf(changes []Change) map[uint64]relay.Row {
	rows := map[uint64]relay.Row{}
	for _, ch := range changes {
		if ch.Table != "placeable_state" {
			continue
		}
		row := ch.After
		if row == nil {
			row = ch.Before
		}
		if row != nil {
			rows[ch.Key] = row
		}
	}
	return rows
}

func (d *detector) stamina(ch Change) {
	if !d.tracked[ch.Key] || ch.Before == nil || ch.After == nil {
		return
	}
	before, ok1 := relay.ToFloat64(ch.Before["stamina"])
	after, ok2 := relay.ToFloat64(ch.After["stamina"])
	max := maxStamina(d.st, ch.Key)
	if !ok1 || !ok2 || max <= 0 {
		return
	}
	if used, full := d.st.staminaRefill(ch.Key, before, after, max); full {
		d.events = append(d.events, Event{Kind: EventStaminaFull, AccountID: ch.Key, Value: after, Max: max, Used: used})
	}
}

func (d *detector) satiation(ch Change) {
	if !d.tracked[ch.Key] || ch.Before == nil || ch.After == nil {
		return
	}
	before, ok1 := relay.ToFloat64(ch.Before["satiation"])
	after, ok2 := relay.ToFloat64(ch.After["satiation"])
	if !ok1 || !ok2 || before == after {
		return
	}
	max := maxSatiation(d.st, ch.Key)
	if max <= 0 {
		return
	}
	d.events = append(d.events, Event{
		Kind:      EventSatiationChanged,
		AccountID: ch.Key,
		Value:     after,
		Max:       max,
	})
}

func (d *detector) health(ch Change) {
	if !d.tracked[ch.Key] || ch.Before == nil || ch.After == nil {
		return
	}
	before, ok1 := relay.ToFloat64(ch.Before["health"])
	after, ok2 := relay.ToFloat64(ch.After["health"])
	if !ok1 || !ok2 || before == after {
		return
	}
	max := maxHealth(d.st, ch.Key)
	if max <= 0 {
		return
	}
	d.events = append(d.events, Event{
		Kind:      EventHealthChanged,
		AccountID: ch.Key,
		Value:     after,
		Max:       max,
		Loss:      before - after,
	})
}

func (d *detector) passiveCraft(ch Change) {
	after := ch.After
	owner := ownerOf(ch)
	if after == nil || !d.tracked[owner] {
		return
	}
	status, _ := relay.EnumIndex(after["status"])
	if status != PassiveComplete {
		return
	}
	if ch.Before != nil {
		old, _ := relay.EnumIndex(ch.Before["status"])
		if old == PassiveComplete {
			return
		}
	}
	building, _ := relay.ToUint64(after["building_entity_id"])
	recipe, _ := relay.ToInt(after["recipe_id"])
	key := [2]uint64{owner, uint64(recipe)}
	if d.passive[key] == nil {
		d.passive[key] = &passiveCandidate{
			account:      owner,
			building:     building,
			buildingName: buildingName(d.st, d.static, after),
			buildingDesc: buildingDescriptionID(d.st, after),
			recipe:       recipe,
		}
	}
}

// placeable reports a grown placeable when its row is deleted. SpacetimeDB
// deletes the scheduled timer row in a separate transaction after the
// reducer, so the placeable row is already gone by the time the timer delete
// arrives; this side is the one that sees the placeable and its timer.
func (d *detector) placeable(ch Change) {
	if ch.After != nil || ch.Before == nil {
		return
	}
	entityID, ok := relay.ToUint64(ch.Before["entity_id"])
	if !ok {
		entityID = ch.Key
	}
	d.reportGrown(entityID, ch.Before, d.timerFor(entityID))
}

// timerFor returns the growth timer for entityID: the Before row when the
// timer is deleted in this transaction, otherwise the row still in the store.
func (d *detector) timerFor(entityID uint64) relay.Row {
	for _, ch := range d.changes {
		if ch.Table != "placeable_growth_timer" || ch.Before == nil {
			continue
		}
		if id, ok := relay.ToUint64(ch.Before["entity_id"]); ok && id == entityID {
			return ch.Before
		}
	}
	for _, row := range d.st.Rows("placeable_growth_timer") {
		if id, ok := relay.ToUint64(row["entity_id"]); ok && id == entityID {
			return row
		}
	}
	return nil
}

func (d *detector) placeableTimer(ch Change) {
	if ch.After != nil || ch.Before == nil {
		return
	}
	entityID, ok := relay.ToUint64(ch.Before["entity_id"])
	if !ok {
		return
	}
	row := d.placeableRows[entityID]
	if row == nil {
		if r, ok := d.st.Row("placeable_state", entityID); ok {
			row = r
		}
	}
	d.reportGrown(entityID, row, ch.Before)
}

// reportGrown counts a placeable whose growth timer is due and whose row is
// visible from either side of the transaction, once per entity.
func (d *detector) reportGrown(entityID uint64, row, timer relay.Row) {
	if d.grown[entityID] || row == nil || timer == nil {
		return
	}
	micros, ok := scheduleAtMicros(timer["scheduled_at"])
	if !ok || d.now.Before(time.UnixMicro(micros)) {
		return
	}
	owner, _ := relay.ToUint64(row["owner_entity_id"])
	if !d.tracked[owner] {
		return
	}
	d.grown[entityID] = true
	placeableID, _ := relay.ToInt(row["placeable_id"])
	d.placeables[placeableKey{account: owner, placeableID: placeableID}]++
}

func (d *detector) progressive(ch Change) {
	row := ch.After
	if row == nil {
		// A finished project can be removed in the same transaction
		// that removes the action row; its last state is Before.
		row = ch.Before
	}
	if row == nil {
		return
	}
	owner := ownerOf(ch)
	recipeID, _ := relay.ToInt(row["recipe_id"])
	count, _ := relay.ToInt(row["craft_count"])
	progress, _ := relay.ToInt(row["progress"])
	recipe, ok := d.static.Recipe(recipeID)
	if !ok || recipe.Actions <= 0 || count <= 0 {
		return
	}
	total := recipe.Actions * count
	if progress < total {
		return
	}
	if ch.After == nil && d.st.Completed(ch.Key) {
		// The project was already reported complete; this is the
		// collection that removes its row.
		return
	}
	if ch.After != nil && ch.Before != nil {
		old, _ := relay.ToInt(ch.Before["progress"])
		if old >= total {
			return
		}
	}
	building, _ := relay.ToUint64(row["building_entity_id"])
	label := buildingName(d.st, d.static, row)
	buildingDesc := buildingDescriptionID(d.st, row)
	accounts := map[uint64]bool{}
	if d.tracked[owner] {
		accounts[owner] = true
	}
	for _, worker := range projectWorkers(d.st, d.changes, ch.Key, row, building, recipeID, d.tracked, d.now) {
		accounts[worker] = true
	}
	for account := range accounts {
		d.events = append(d.events, Event{
			Kind:                  EventCraftDone,
			AccountID:             account,
			RecipeID:              recipeID,
			Building:              building,
			BuildingName:          label,
			BuildingDescriptionID: buildingDesc,
		})
	}
	d.st.MarkCompleted(ch.Key)
}

func (d *detector) projectSite(ch Change) {
	row := ch.After
	if row == nil {
		row = ch.Before
	}
	if row == nil {
		return
	}
	recipeID, _ := relay.ToInt(row["construction_recipe_id"])
	recipe, ok := d.static.Construction(recipeID)
	if !ok || recipe.Actions <= 0 {
		return
	}
	progress, _ := relay.ToInt(row["progress"])
	if progress < recipe.Actions {
		return
	}
	if ch.After == nil && d.st.Completed(ch.Key) {
		return
	}
	if ch.Before != nil {
		old, _ := relay.ToInt(ch.Before["progress"])
		if old >= recipe.Actions {
			return
		}
	}
	name := d.static.ConstructionName(recipeID)
	for account := range actionTargetAccounts(d.st, d.changes, ActionBuild, ch.Key, d.tracked) {
		d.events = append(d.events, Event{
			Kind:         EventBuildDone,
			AccountID:    account,
			RecipeID:     recipeID,
			Building:     ch.Key,
			BuildingName: name,
		})
	}
	d.st.MarkCompleted(ch.Key)
}

func (d *detector) terraform(ch Change) {
	if ch.Before == nil || ch.After == nil {
		return
	}
	final, _ := relay.ToInt(ch.After["final_height_target"])
	next, _ := relay.ToInt(ch.After["next_height_target"])
	progress, _ := relay.ToInt(ch.After["progress"])
	oldFinal, _ := relay.ToInt(ch.Before["final_height_target"])
	oldNext, _ := relay.ToInt(ch.Before["next_height_target"])
	oldProgress, _ := relay.ToInt(ch.Before["progress"])
	if oldFinal == math.MaxInt16 || oldProgress < 0 {
		return
	}
	// The game ends its terraform loop when the step that just
	// finished was the final target.
	if !(final == oldFinal && oldNext == final && oldNext != next && progress == 0) {
		return
	}
	for account := range actionTargetAccounts(d.st, d.changes, ActionTerraform, ch.Key, d.tracked) {
		d.events = append(d.events, Event{
			Kind:      EventTerraformDone,
			AccountID: account,
			Building:  ch.Key,
		})
	}
}

func (d *detector) resourceHealth(ch Change) {
	before, ok1 := resourceHealthOf(ch.Before)
	after, ok2 := resourceHealthOf(ch.After)
	if !ok1 || before <= 0 || (ok2 && after > 0) {
		return
	}
	owner := extractOwnerFromChanges(d.changes, ch.Key, d.tracked)
	if owner == 0 {
		owner = extractOwner(d.st, ch.Key, d.tracked)
	}
	if owner == 0 {
		return
	}
	name := resourceNameFromChanges(d.changes, d.static, ch.Key)
	if name == "" {
		name = resourceName(d.st, d.static, ch.Key)
	}
	resourceID := resourceIDFromChanges(d.changes, ch.Key)
	if resourceID == 0 {
		resourceID = resourceIDOf(d.st, ch.Key)
	}
	d.events = append(d.events, Event{
		Kind:       EventGatherDone,
		AccountID:  owner,
		Building:   ch.Key,
		ResourceID: resourceID,
		TargetName: name,
	})
}
