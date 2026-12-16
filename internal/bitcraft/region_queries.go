package bitcraft

import (
	"sort"
	"strconv"
	"strings"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func (r *Region) accountIDs() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]uint64, 0, len(r.accounts))
	for _, a := range r.accounts {
		ids = append(ids, a.EntityID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// liveAccountIDs is the accounts currently in this region.
func (r *Region) liveAccountIDs() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]uint64, 0, len(r.accounts))
	for _, a := range r.accounts {
		if r.liveIDs == nil || r.liveIDs[a.EntityID] {
			ids = append(ids, a.EntityID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (r *Region) accountSet() map[uint64]bool {
	ids := r.accountIDs()
	out := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func (r *Region) queries() []string {
	ids := r.accountIDs()
	if len(ids) == 0 {
		return nil
	}
	var q []string
	if live := r.liveAccountIDs(); len(live) > 0 {
		q = append(q,
			"SELECT * FROM player_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM stamina_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM health_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM mobile_entity_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM character_stats_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM player_action_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM mounting_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM active_buff_state WHERE "+idCondition("entity_id", live),
		)
	}
	q = append(q,
		"SELECT * FROM passive_craft_state WHERE "+idCondition("owner_entity_id", ids),
		"SELECT * FROM placeable_state WHERE "+idCondition("owner_entity_id", ids),
	)
	if b := r.buildingIDs(); len(b) > 0 {
		q = append(q,
			"SELECT * FROM building_state WHERE "+idCondition("entity_id", b),
			"SELECT * FROM progressive_action_state WHERE "+idCondition("building_entity_id", b),
		)
	}
	if s := r.projectSiteIDs(); len(s) > 0 {
		q = append(q, "SELECT * FROM project_site_state WHERE "+idCondition("entity_id", s))
	}
	if t := r.terraformIDs(); len(t) > 0 {
		q = append(q, "SELECT * FROM terraform_progress_state WHERE "+idCondition("entity_id", t))
	}
	if p := r.placeableIDs(); len(p) > 0 {
		q = append(q, "SELECT * FROM placeable_growth_timer WHERE "+idCondition("entity_id", p))
	}
	if res := r.resourceIDs(); len(res) > 0 {
		q = append(q,
			"SELECT * FROM resource_health_state WHERE "+idCondition("entity_id", res),
			"SELECT * FROM resource_state WHERE "+idCondition("entity_id", res),
		)
	}
	if e := r.enemyIDs(); len(e) > 0 {
		q = append(q, "SELECT * FROM enemy_state WHERE "+idCondition("entity_id", e))
	}
	return q
}

func idCondition(column string, ids []uint64) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteString(" OR ")
		}
		b.WriteString(column)
		b.WriteString(" = ")
		b.WriteString(strconv.FormatUint(id, 10))
	}
	return b.String()
}

func (r *Region) buildingIDs() []uint64 {
	tracked := r.accountSet()
	seen := map[uint64]bool{}
	for _, row := range r.store.Rows("passive_craft_state") {
		owner, ok := relay.ToUint64(row["owner_entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		if id, ok := relay.ToUint64(row["building_entity_id"]); ok {
			seen[id] = true
		}
	}
	for _, row := range r.store.Rows("player_action_state") {
		owner, ok := relay.ToUint64(row["entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != 20 { // craft
			continue
		}
		if target, ok := optionValue(row["target"]); ok {
			if id, ok := relay.ToUint64(target); ok {
				seen[id] = true
			}
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// projectSiteIDs is the construction site each tracked player is building.
func (r *Region) projectSiteIDs() []uint64 {
	return r.actionTargetIDs(7, r.accountSet())
}

// terraformIDs is the terrain column each tracked player is reshaping.
func (r *Region) terraformIDs() []uint64 {
	return r.actionTargetIDs(12, r.accountSet())
}

// actionTargetIDs returns the targets of one player action type.
func (r *Region) actionTargetIDs(actionType int, tracked map[uint64]bool) []uint64 {
	seen := map[uint64]bool{}
	for _, row := range r.store.Rows("player_action_state") {
		owner, ok := relay.ToUint64(row["entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != actionType {
			continue
		}
		if target, ok := optionValue(row["target"]); ok {
			if id, ok := relay.ToUint64(target); ok {
				seen[id] = true
			}
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// placeableIDs is the placed objects owned by the tracked accounts.
func (r *Region) placeableIDs() []uint64 {
	return r.placeableIDsFor(r.accountSet())
}

// placeableIDsLocked must be called with r.mu held.
func (r *Region) placeableIDsLocked() []uint64 {
	tracked := make(map[uint64]bool, len(r.accounts))
	for _, a := range r.accounts {
		tracked[a.EntityID] = true
	}
	return r.placeableIDsFor(tracked)
}

func (r *Region) placeableIDsFor(tracked map[uint64]bool) []uint64 {
	seen := map[uint64]bool{}
	for _, row := range r.store.Rows("placeable_state") {
		owner, ok := relay.ToUint64(row["owner_entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		if id, ok := relay.ToUint64(row["entity_id"]); ok {
			seen[id] = true
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// resourceIDs is the gathering object the tracked players are currently
// extracting, if any. It is the target of an extract player action.
func (r *Region) resourceIDs() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resourceIDsLocked()
}

// enemyIDs is the creature a tracked player is attacking, if any.
func (r *Region) enemyIDs() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.enemyIDsLocked()
}

func (r *Region) resourceIDsLocked() []uint64 {
	tracked := make(map[uint64]bool, len(r.accounts))
	for _, a := range r.accounts {
		tracked[a.EntityID] = true
	}
	seen := map[uint64]bool{}
	for _, row := range r.store.Rows("player_action_state") {
		owner, ok := relay.ToUint64(row["entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != 4 { // extract
			continue
		}
		if target, ok := optionValue(row["target"]); ok {
			if id, ok := relay.ToUint64(target); ok {
				seen[id] = true
			}
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (r *Region) projectSiteIDsLocked() []uint64 {
	return r.actionTargetIDs(7, r.trackedLocked())
}

func (r *Region) terraformIDsLocked() []uint64 {
	return r.actionTargetIDs(12, r.trackedLocked())
}

// trackedLocked must be called with r.mu held.
func (r *Region) trackedLocked() map[uint64]bool {
	tracked := make(map[uint64]bool, len(r.accounts))
	for _, a := range r.accounts {
		tracked[a.EntityID] = true
	}
	return tracked
}

func (r *Region) enemyIDsLocked() []uint64 {
	tracked := make(map[uint64]bool, len(r.accounts))
	for _, a := range r.accounts {
		tracked[a.EntityID] = true
	}
	seen := map[uint64]bool{}
	for _, row := range r.store.Rows("player_action_state") {
		owner, ok := relay.ToUint64(row["entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != 1 { // attack
			continue
		}
		if target, ok := optionValue(row["target"]); ok {
			if id, ok := relay.ToUint64(target); ok {
				seen[id] = true
			}
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// buildingIDsLocked must be called with r.mu held; it reads the store, which
// has its own lock, so this order is the only one used.
func (r *Region) buildingIDsLocked() []uint64 {
	tracked := make(map[uint64]bool, len(r.accounts))
	for _, a := range r.accounts {
		tracked[a.EntityID] = true
	}
	seen := map[uint64]bool{}
	for _, row := range r.store.Rows("passive_craft_state") {
		owner, ok := relay.ToUint64(row["owner_entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		if id, ok := relay.ToUint64(row["building_entity_id"]); ok {
			seen[id] = true
		}
	}
	for _, row := range r.store.Rows("player_action_state") {
		owner, ok := relay.ToUint64(row["entity_id"])
		if !ok || !tracked[owner] {
			continue
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != 20 { // craft
			continue
		}
		if target, ok := optionValue(row["target"]); ok {
			if id, ok := relay.ToUint64(target); ok {
				seen[id] = true
			}
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
