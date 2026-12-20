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
	// staminaLow is the lowest stamina seen since the account last stood at
	// max, so a full notification can require a minimum amount of use.
	staminaLow map[uint64]float64
}

// NewStore makes an empty cache.
func NewStore() *Store {
	return &Store{
		tables:       map[string]map[uint64]relay.Row{},
		craftProject: map[uint64]uint64{},
		lastCraft:    map[uint64]craftRef{},
		completed:    map[uint64]time.Time{},
		staminaLow:   map[uint64]float64{},
	}
}

// Replace installs a subscription snapshot.
func (s *Store) Replace(b relay.Batch) {
	next := make(map[string]map[uint64]relay.Row, len(b.Tables))
	for _, t := range b.Tables {
		if t.Table == "craft_event" {
			continue
		}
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
	// completed and staminaLow survive: a reload after completion must not
	// let the later collection report the same project again, and a refill
	// cycle can span resubscribes.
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
		if t.Table == "craft_event" {
			s.noteCraftEvent(t.Inserts)
			continue
		}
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

// staminaRefill records the low-water mark of the account's current refill
// cycle. When stamina reaches max it returns how much was used in that cycle
// and starts a fresh one; the mark also resets whenever stamina is at max.
func (s *Store) staminaRefill(account uint64, before, after, max float64) (used float64, full bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staminaLow == nil {
		s.staminaLow = map[uint64]float64{}
	}
	low, tracked := s.staminaLow[account]
	if before < max && after >= max {
		if !tracked || before < low {
			low = before
		}
		delete(s.staminaLow, account)
		return max - low, true
	}
	switch {
	case after >= max:
		delete(s.staminaLow, account)
	case before >= max:
		s.staminaLow[account] = after
	default:
		if !tracked || before < low {
			low = before
		}
		if after < low {
			low = after
		}
		s.staminaLow[account] = low
	}
	return 0, false
}

// ResetStaminaCycles drops unfinished refill cycles. A reconnect may have
// missed a complete refill, so the next snapshot starts fresh.
func (s *Store) ResetStaminaCycles() {
	s.mu.Lock()
	clear(s.staminaLow)
	s.mu.Unlock()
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
