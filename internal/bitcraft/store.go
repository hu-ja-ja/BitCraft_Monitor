package bitcraft

import (
	"sync"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// Change is one row's transition in a transaction. Before or After is nil
// when the row did not exist on that side.
type Change struct {
	Table  string
	Key    uint64
	Before relay.Row
	After  relay.Row
}

type craftRef struct {
	building uint64
	recipe   int
	at       time.Time
}

// Store is the local cache of the rows this app subscribes to.
type Store struct {
	mu     sync.RWMutex
	tables map[string]map[uint64]relay.Row
	// craftProject remembers the project an account's craft action was last
	// seen stepping. The action row names only the building and recipe, so
	// projects of the same recipe are told apart by the transaction that
	// carries both rows.
	craftProject map[uint64]uint64
	// lastCraft remembers each account's latest craft action. A project can
	// complete after the action row is gone, so the row alone cannot say who
	// was helping.
	lastCraft map[uint64]craftRef
	// completed remembers projects whose completion was already reported, so
	// that collecting the finished project does not notify twice.
	completed map[uint64]time.Time
}

// NewStore makes an empty cache.
func NewStore() *Store {
	return &Store{
		tables:       map[string]map[uint64]relay.Row{},
		craftProject: map[uint64]uint64{},
		lastCraft:    map[uint64]craftRef{},
		completed:    map[uint64]time.Time{},
	}
}

// Replace installs a subscription snapshot.
func (s *Store) Replace(b relay.Batch) {
	next := make(map[string]map[uint64]relay.Row, len(b.Tables))
	for _, t := range b.Tables {
		rows := make(map[uint64]relay.Row, len(t.Inserts))
		for _, row := range t.Inserts {
			if id, ok := rowKey(t.Table, row); ok {
				rows[id] = row
			}
		}
		next[t.Table] = rows
	}
	s.mu.Lock()
	s.tables = next
	s.craftProject = map[uint64]uint64{}
	// completed survives: a reload after completion must not let the later
	// collection report the same project again.
	s.mu.Unlock()
}

// rowKey is the primary key the cache uses. Most tables use entity_id;
// player_action_state has two rows per player (base and upper body) and its
// primary key is auto_id. placeable_growth_timer is keyed by scheduled_id so
// the relay's primary-key deletes find the row; callers look it up by
// entity_id instead.
func rowKey(table string, row relay.Row) (uint64, bool) {
	switch table {
	case "player_action_state":
		return relay.ToUint64(row["auto_id"])
	case "placeable_growth_timer":
		return relay.ToUint64(row["scheduled_id"])
	}
	return relay.RowID(row)
}

// Apply merges a transaction and returns the rows that changed.
func (s *Store) Apply(b relay.Batch) []Change {
	s.mu.Lock()
	defer s.mu.Unlock()

	at := b.At
	if at.IsZero() {
		at = time.Now()
	}
	var changes []Change
	for _, t := range b.Tables {
		rows := s.tables[t.Table]
		if rows == nil {
			rows = map[uint64]relay.Row{}
			s.tables[t.Table] = rows
		}
		type state struct {
			before relay.Row
			after  relay.Row
		}
		touched := map[uint64]state{}
		for _, id := range t.Deletes {
			st := touched[id]
			st.before = rows[id]
			touched[id] = st
		}
		for _, row := range t.Inserts {
			id, ok := rowKey(t.Table, row)
			if !ok {
				continue
			}
			st := touched[id]
			if st.before == nil {
				st.before = rows[id]
			}
			st.after = row
			touched[id] = st
		}
		for id, st := range touched {
			if st.after == nil {
				delete(rows, id)
			} else {
				rows[id] = st.after
			}
			if t.Table == "player_action_state" {
				s.noteCraft(st.before, st.after, at)
			}
			changes = append(changes, Change{Table: t.Table, Key: id, Before: st.before, After: st.after})
		}
	}
	s.noteCraftProject(changes)
	return changes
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

func isCraftAction(row relay.Row) bool {
	if row == nil {
		return false
	}
	action, _ := relay.EnumIndex(row["action_type"])
	return action == 20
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

// MarkCompleted records that a project's completion was reported.
func (s *Store) MarkCompleted(project uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.completed[project] = now
	for id, at := range s.completed {
		if now.Sub(at) > time.Hour {
			delete(s.completed, id)
		}
	}
}

// Completed reports whether a project's completion was reported recently.
func (s *Store) Completed(project uint64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	at, ok := s.completed[project]
	return ok && time.Since(at) <= time.Hour
}

// Row returns one row by its entity id.
func (s *Store) Row(table string, id uint64) (relay.Row, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row, ok := s.tables[table][id]
	return row, ok
}

// Rows returns all rows of a table.
func (s *Store) Rows(table string) []relay.Row {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows := s.tables[table]
	out := make([]relay.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, row)
	}
	return out
}

// RowsWhere returns the rows of a table whose field equals id.
func (s *Store) RowsWhere(table, field string, id uint64) []relay.Row {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []relay.Row
	for _, row := range s.tables[table] {
		if v, ok := relay.ToUint64(row[field]); ok && v == id {
			out = append(out, row)
		}
	}
	return out
}
