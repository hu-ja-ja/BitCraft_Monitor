package bitcraft

import (
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

type craftRef struct {
	building uint64
	recipe   int
	at       time.Time
}

// noteCraftProject records which project an account's craft action stepped.
// A transaction holds one reducer call, so a craft action row and the project
// row it stepped arrive together. It must be called with s.mu held.
func (s *Store) noteCraftProject(changes []Change) {
	var projects []relay.Row
	for _, ch := range changes {
		if ch.Table != "progressive_action_state" {
			continue
		}
		// A project can be deleted (collected) in the transaction that also
		// ends the helper's action, so the row may exist only before it.
		row := ch.After
		if row == nil {
			row = ch.Before
		}
		if row != nil {
			projects = append(projects, row)
		}
	}
	if len(projects) == 0 {
		return
	}
	for _, ch := range changes {
		if ch.Table != "player_action_state" {
			continue
		}
		// The action row is gone or switched away when the project completes,
		// so read the row as it was before the transaction in that case.
		row := ch.After
		if !isCraftAction(row) {
			row = ch.Before
		}
		account, building, recipeID, ok := craftRowTarget(row)
		if !ok {
			continue
		}
		var match uint64
		matches := 0
		for _, project := range projects {
			if !projectMatches(project, building, recipeID) {
				continue
			}
			match, _ = relay.ToUint64(project["entity_id"])
			matches++
		}
		if matches == 1 && match != 0 {
			s.craftProject[account] = match
		}
	}
}

// noteCraftEvent records the project each craft swing hit. craft_event names
// the progressive action directly, so a public project owned by someone else
// stays exact even when several projects share a building and recipe. It must
// be called with s.mu held.
func (s *Store) noteCraftEvent(rows []relay.Row) {
	for _, row := range rows {
		actor, ok := relay.ToUint64(row["actor_entity_id"])
		if !ok {
			continue
		}
		target, ok := relay.ToUint64(row["target_entity_id"])
		if !ok || target == 0 {
			continue
		}
		s.craftProject[actor] = target
	}
}

func isCraftAction(row relay.Row) bool {
	if row == nil {
		return false
	}
	action, _ := relay.EnumIndex(row["action_type"])
	return action == ActionCraft
}

func craftRowTarget(row relay.Row) (account, building uint64, recipe int, ok bool) {
	if !isCraftAction(row) {
		return 0, 0, 0, false
	}
	target, ok := optionValue(row["target"])
	if !ok {
		return 0, 0, 0, false
	}
	building, ok = relay.ToUint64(target)
	if !ok {
		return 0, 0, 0, false
	}
	r, ok := optionValue(row["recipe_id"])
	if !ok {
		return 0, 0, 0, false
	}
	recipe, ok = relay.ToInt(r)
	if !ok {
		return 0, 0, 0, false
	}
	account, ok = relay.ToUint64(row["entity_id"])
	return account, building, recipe, ok
}

// noteCraft records the craft action a player_action_state row shows, using
// the Before row when the action ends or switches away. at is the transaction
// time, the same basis DetectEvents compares against.
func (s *Store) noteCraft(before, after relay.Row, at time.Time) {
	row := after
	if !isCraftAction(row) {
		row = before
	}
	account, building, recipe, ok := craftRowTarget(row)
	if !ok {
		return
	}
	s.lastCraft[account] = craftRef{building: building, recipe: recipe, at: at}
}

// LastCraft returns the account's latest craft action.
func (s *Store) LastCraft(account uint64) (building uint64, recipe int, at time.Time, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.lastCraft[account]
	return c.building, c.recipe, c.at, ok
}

// CraftProject returns the project an account's craft action last stepped.
func (s *Store) CraftProject(account uint64) (uint64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.craftProject[account]
	return id, ok
}
