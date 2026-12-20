package bitcraft

import (
	"slices"
	"strconv"
	"strings"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func (r *Region) fetch() Fetch {
	return r.hub.fetchOptions()
}

func (r *Region) accountIDs() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]uint64, 0, len(r.accounts))
	for _, a := range r.accounts {
		ids = append(ids, a.EntityID)
	}
	slices.Sort(ids)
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
	slices.Sort(ids)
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

// trackedLocked must be called with r.mu held.
func (r *Region) trackedLocked() map[uint64]bool {
	tracked := make(map[uint64]bool, len(r.accounts))
	for _, a := range r.accounts {
		tracked[a.EntityID] = true
	}
	return tracked
}

func (r *Region) queries() []string {
	f := r.fetch()
	ids := r.accountIDs()
	if len(ids) == 0 {
		return nil
	}
	var q []string
	if live := r.liveAccountIDs(); len(live) > 0 {
		q = append(q,
			"SELECT * FROM player_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM stamina_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM mobile_entity_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM character_stats_state WHERE "+idCondition("entity_id", live),
			// Travel reads move rows from player_action_state even when the
			// current action display is off.
			"SELECT * FROM player_action_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM mounting_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM active_buff_state WHERE "+idCondition("entity_id", live),
			"SELECT * FROM craft_event WHERE "+idCondition("actor_entity_id", live),
		)
		if f.Satiation {
			q = append(q, "SELECT * FROM satiation_state WHERE "+idCondition("entity_id", live))
		}
		if f.Health {
			q = append(q, "SELECT * FROM health_state WHERE "+idCondition("entity_id", live))
		}
		if f.Spawns {
			q = append(q,
				"SELECT * FROM resource_state WHERE "+idCondition("resource_id", spawnResourceIDs()),
				"SELECT * FROM building_state WHERE "+idCondition("building_description_id", spawnBuildingIDs()),
			)
		}
	}
	if f.Passive {
		q = append(q, "SELECT * FROM passive_craft_state WHERE "+idCondition("owner_entity_id", ids))
	}
	if f.Placeables {
		q = append(q, "SELECT * FROM placeable_state WHERE "+idCondition("owner_entity_id", ids))
		if p := r.placeableIDs(); len(p) > 0 {
			q = append(q, "SELECT * FROM placeable_growth_timer WHERE "+idCondition("entity_id", p))
		}
	}
	if f.Passive || f.Current {
		if b := r.buildingIDs(); len(b) > 0 {
			q = append(q, "SELECT * FROM building_state WHERE "+idCondition("entity_id", b))
			if f.Current {
				q = append(q, "SELECT * FROM progressive_action_state WHERE "+idCondition("building_entity_id", b))
			}
		}
	}
	if f.Current {
		if s := r.projectSiteIDs(); len(s) > 0 {
			q = append(q, "SELECT * FROM project_site_state WHERE "+idCondition("entity_id", s))
		}
		if t := r.terraformIDs(); len(t) > 0 {
			q = append(q, "SELECT * FROM terraform_progress_state WHERE "+idCondition("entity_id", t))
		}
		if res := r.resourceIDs(); len(res) > 0 {
			q = append(q,
				"SELECT * FROM resource_health_state WHERE "+idCondition("entity_id", res),
				"SELECT * FROM resource_state WHERE "+idCondition("entity_id", res),
			)
		}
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

// sortedIDs returns the collected ids in ascending order.
func sortedIDs(seen map[uint64]bool) []uint64 {
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (r *Region) buildingIDs() []uint64 {
	return r.buildingIDsFor(r.accountSet())
}

// buildingIDsLocked must be called with r.mu held; it reads the store, which
// has its own lock, so this order is the only one used.
func (r *Region) buildingIDsLocked() []uint64 {
	return r.buildingIDsFor(r.trackedLocked())
}

// buildingIDsFor is the buildings behind passive crafts and craft actions of
// the tracked accounts.
func (r *Region) buildingIDsFor(tracked map[uint64]bool) []uint64 {
	f := r.fetch()
	seen := map[uint64]bool{}
	if f.Passive {
		for _, row := range r.store.Rows("passive_craft_state") {
			owner, ok := relay.ToUint64(row["owner_entity_id"])
			if !ok || !tracked[owner] {
				continue
			}
			if id, ok := relay.ToUint64(row["building_entity_id"]); ok {
				seen[id] = true
			}
		}
	}
	if f.Current {
		for _, id := range r.actionTargetIDs(ActionCraft, tracked) {
			seen[id] = true
		}
	}
	return sortedIDs(seen)
}

// projectSiteIDs is the construction site each tracked player is building.
func (r *Region) projectSiteIDs() []uint64 {
	return r.actionTargetIDs(ActionBuild, r.accountSet())
}

// terraformIDs is the terrain column each tracked player is reshaping.
func (r *Region) terraformIDs() []uint64 {
	return r.actionTargetIDs(ActionTerraform, r.accountSet())
}

func (r *Region) projectSiteIDsLocked() []uint64 {
	return r.actionTargetIDs(ActionBuild, r.trackedLocked())
}

func (r *Region) terraformIDsLocked() []uint64 {
	return r.actionTargetIDs(ActionTerraform, r.trackedLocked())
}

// actionTargetIDs returns the targets of one player action type, including
// paused work whose target rows must stay subscribed for progress updates.
func (r *Region) actionTargetIDs(actionType int, tracked map[uint64]bool) []uint64 {
	seen := map[uint64]bool{}
	include := func(row relay.Row) {
		owner, ok := relay.ToUint64(row["entity_id"])
		if !ok || !tracked[owner] {
			return
		}
		action, _ := relay.EnumIndex(row["action_type"])
		if action != actionType {
			return
		}
		if target, ok := optionValue(row["target"]); ok {
			if id, ok := relay.ToUint64(target); ok {
				seen[id] = true
			}
		}
	}
	for _, row := range r.store.Rows("player_action_state") {
		include(row)
	}
	for _, row := range r.store.StickyActions() {
		include(row)
	}
	return sortedIDs(seen)
}

// placeableIDs is the placed objects owned by the tracked accounts.
func (r *Region) placeableIDs() []uint64 {
	return r.placeableIDsFor(r.accountSet())
}

// placeableIDsLocked must be called with r.mu held.
func (r *Region) placeableIDsLocked() []uint64 {
	return r.placeableIDsFor(r.trackedLocked())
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
	return sortedIDs(seen)
}

// resourceIDs is the gathering object the tracked players are currently
// extracting, if any. It is the target of an extract player action.
func (r *Region) resourceIDs() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resourceIDsLocked()
}

func (r *Region) resourceIDsLocked() []uint64 {
	return r.actionTargetIDs(ActionExtract, r.trackedLocked())
}
