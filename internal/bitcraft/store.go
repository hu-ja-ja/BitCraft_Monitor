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
	// lastCraft remembers each account's latest craft action. A project can
	// complete in the same transaction that removes the action row, so the
	// row alone cannot say who was helping.
	lastCraft map[uint64]craftRef
	// craftProject remembers the project an account's craft action was last
	// seen stepping. The action row names only the building and recipe, so
	// projects of the same recipe are told apart by the transaction that
	// carries both rows.
	craftProject map[uint64]uint64
	// completed remembers projects whose completion was already reported, so
	// that collecting the finished project does not notify twice.
	completed map[uint64]time.Time
}

// NewStore makes an empty cache.
func NewStore() *Store {
	return &Store{
		tables:       map[string]map[uint64]relay.Row{},
		lastCraft:    map[uint64]craftRef{},
		craftProject: map[uint64]uint64{},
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
// primary key is auto_id.
func rowKey(table string, row relay.Row) (uint64, bool) {
	if table == "player_action_state" {
		return relay.ToUint64(row["auto_id"])
	}
	return relay.RowID(row)
}

// Apply merges a transaction and returns the rows that changed.
func (s *Store) Apply(b relay.Batch) []Change {
	s.mu.Lock()
	defer s.mu.Unlock()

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
				s.noteCraft(st.before, st.after)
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
		if ch.Table == "progressive_action_state" && ch.After != nil {
			projects = append(projects, ch.After)
		}
	}
	if len(projects) == 0 {
		return
	}
	for _, ch := range changes {
		if ch.Table != "player_action_state" || ch.After == nil {
			continue
		}
		row := ch.After
		if action, _ := relay.EnumIndex(row["action_type"]); action != 20 {
			continue
		}
		target, ok := optionValue(row["target"])
		if !ok {
			continue
		}
		building, ok := relay.ToUint64(target)
		if !ok {
			continue
		}
		recipe, ok := optionValue(row["recipe_id"])
		if !ok {
			continue
		}
		recipeID, ok := relay.ToInt(recipe)
		if !ok {
			continue
		}
		account, ok := relay.ToUint64(row["entity_id"])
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

// noteCraft records the craft action a player_action_state row shows, on a
// delete reading the row as it was.
func (s *Store) noteCraft(before, after relay.Row) {
	row := after
	if row == nil {
		row = before
	}
	if row == nil {
		return
	}
	account, ok := relay.ToUint64(row["entity_id"])
	if !ok {
		return
	}
	action, _ := relay.EnumIndex(row["action_type"])
	if action != 20 {
		return
	}
	target, ok := optionValue(row["target"])
	if !ok {
		return
	}
	building, ok := relay.ToUint64(target)
	if !ok {
		return
	}
	recipe, ok := optionValue(row["recipe_id"])
	if !ok {
		return
	}
	recipeID, ok := relay.ToInt(recipe)
	if !ok {
		return
	}
	s.lastCraft[account] = craftRef{building: building, recipe: recipeID, at: time.Now()}
}

// LastCraft returns the account's latest craft action.
func (s *Store) LastCraft(account uint64) (building uint64, recipe int, at time.Time, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.lastCraft[account]
	return c.building, c.recipe, c.at, ok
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
