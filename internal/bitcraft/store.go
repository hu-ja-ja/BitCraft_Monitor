package bitcraft

import (
	"math"
	"reflect"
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
	// sticky remembers each account's latest work action row while a pause
	// such as stamina recovery keeps the player standing in place.
	sticky map[uint64]stickyWork
	// lastActive remembers when each account last moved, acted or recovered.
	// The view compares it with now to tell how long the player has been
	// standing idle.
	lastActive map[uint64]time.Time
	// epoch advances on every snapshot replacement. seq and stamps track
	// row changes applied since then so a targeted fetch started before a
	// change cannot overwrite or resurrect the newer row.
	epoch  uint64
	seq    uint64
	stamps map[string]map[uint64]uint64
}

const (
	// Mobile positions are fixed point in thousandths of a tile, so half a
	// tile of movement is ignored while deciding whether paused work ended.
	moveTolerance = 500.0
)

type mobilePos struct {
	x, z      float64
	dimension int
	ok        bool
}

type stickyWork struct {
	row relay.Row
	pos mobilePos
	// project pins a craft to the project its action had reached so a
	// multi-project building does not switch to another project later.
	project uint64
}

// NewStore makes an empty cache.
func NewStore() *Store {
	return &Store{
		tables:       map[string]map[uint64]relay.Row{},
		craftProject: map[uint64]uint64{},
		lastCraft:    map[uint64]craftRef{},
		completed:    map[uint64]time.Time{},
		staminaLow:   map[uint64]float64{},
		sticky:       map[uint64]stickyWork{},
		lastActive:   map[uint64]time.Time{},
		stamps:       map[string]map[uint64]uint64{},
	}
}

// Replace installs a subscription snapshot.
func (s *Store) Replace(b relay.Batch) {
	at := b.At
	if at.IsZero() {
		at = time.Now()
	}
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
	s.applyIdleSnapshotLocked(s.tables, next, at)
	oldProjects := s.craftProject
	s.tables = next
	s.craftProject = map[uint64]uint64{}
	s.epoch++
	s.stamps = map[string]map[uint64]uint64{}
	s.applyStickySnapshotLocked(next, oldProjects)
	// completed, staminaLow, sticky and lastActive survive: a reload after
	// completion must not let the later collection report the same project
	// again, a refill cycle, paused work and an idle spell can span
	// resubscribes.
	s.mu.Unlock()
}

// applyIdleSnapshotLocked carries the idle clock across a resubscribe
// snapshot. Accounts whose activity rows did not change keep their last
// activity time; new accounts and accounts that changed while a snapshot was
// pending start counting from the snapshot time. Must be called with s.mu
// held, before the tables are replaced.
func (s *Store) applyIdleSnapshotLocked(old, next map[string]map[uint64]relay.Row, at time.Time) {
	if s.lastActive == nil {
		s.lastActive = map[uint64]time.Time{}
	}
	ids := map[uint64]bool{}
	for id := range s.lastActive {
		ids[id] = true
	}
	for id := range old["player_state"] {
		ids[id] = true
	}
	for id := range next["player_state"] {
		ids[id] = true
	}
	for id := range ids {
		if !signedIn(next["player_state"][id]) {
			delete(s.lastActive, id)
			continue
		}
		if _, ok := s.lastActive[id]; !ok || !signedIn(old["player_state"][id]) || idleActivityChanged(old, next, id) {
			s.lastActive[id] = at
		}
	}
}

func signedIn(row relay.Row) bool {
	if row == nil {
		return false
	}
	v, ok := relay.ToBool(row["signed_in"])
	return ok && v
}

// idleActivityChanged reports whether the rows that show movement, actions or
// recovery differ between two snapshots.
func idleActivityChanged(old, next map[string]map[uint64]relay.Row, id uint64) bool {
	if !reflect.DeepEqual(old["mobile_entity_state"][id], next["mobile_entity_state"][id]) {
		return true
	}
	if !reflect.DeepEqual(old["stamina_state"][id], next["stamina_state"][id]) {
		return true
	}
	if !reflect.DeepEqual(old["health_state"][id], next["health_state"][id]) {
		return true
	}
	return !reflect.DeepEqual(actionRowsByLayer(old["player_action_state"], id), actionRowsByLayer(next["player_action_state"], id))
}

func actionRowsByLayer(rows map[uint64]relay.Row, id uint64) map[int]relay.Row {
	out := map[int]relay.Row{}
	for _, row := range rows {
		if owner, ok := actionRowEntity(row); ok && owner == id {
			layer, _ := relay.EnumIndex(row["layer"])
			out[layer] = row
		}
	}
	return out
}

// targetFetchToken captures the store state before a targeted fetch starts.
func (s *Store) targetFetchToken() (epoch, seq uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.epoch, s.seq
}

// mergeTargetRows folds rows from a targeted snapshot into the cache without
// touching event detection, sticky state or movement checks. It reports
// false when a full snapshot replaced the cache since the fetch started.
// Rows changed after the token or already present are left alone.
func (s *Store) mergeTargetRows(b relay.Batch, epoch, seq uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch != epoch {
		return false
	}
	for _, t := range b.Tables {
		if t.Table == "craft_event" {
			continue
		}
		rows := s.tables[t.Table]
		if rows == nil {
			rows = map[uint64]relay.Row{}
			s.tables[t.Table] = rows
		}
		for _, row := range t.Inserts {
			id, ok := rowKey(t.Table, row)
			if !ok {
				continue
			}
			if _, exists := rows[id]; exists {
				continue
			}
			if s.stamps[t.Table][id] > seq {
				continue
			}
			rows[id] = row
		}
	}
	return true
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
	s.recordRowStampsLocked(changes)
	s.applyStickyChangesLocked(changes)
	s.noteIdleActivityLocked(changes, at)
	return changes
}

// recordRowStampsLocked remembers deletions of target rows so an in-flight
// targeted fetch cannot resurrect them. Existing rows are protected by the
// merge's insert-only rule. Must be called with s.mu held.
func (s *Store) recordRowStampsLocked(changes []Change) {
	if len(changes) == 0 {
		return
	}
	if s.stamps == nil {
		s.stamps = map[string]map[uint64]uint64{}
	}
	s.seq++
	for _, ch := range changes {
		if !targetFetchTable(ch.Table) {
			continue
		}
		if ch.After != nil {
			if m := s.stamps[ch.Table]; m != nil {
				delete(m, ch.Key)
			}
			continue
		}
		m := s.stamps[ch.Table]
		if m == nil {
			m = map[uint64]uint64{}
			s.stamps[ch.Table] = m
		}
		m[ch.Key] = s.seq
	}
}

func targetFetchTable(table string) bool {
	switch table {
	case "resource_state", "resource_health_state", "project_site_state",
		"terraform_progress_state", "progressive_action_state":
		return true
	}
	return false
}

// noteIdleActivityLocked resets the idle clock for each account in the
// transaction that moved, acted, signed in or recovered stamina or health.
// Must be called with s.mu held.
func (s *Store) noteIdleActivityLocked(changes []Change, at time.Time) {
	for _, ch := range changes {
		switch ch.Table {
		case "mobile_entity_state", "stamina_state", "health_state":
			s.noteActiveLocked(ch.Key, at)
		case "player_action_state":
			if id, ok := actionRowEntity(ch.After); ok {
				s.noteActiveLocked(id, at)
			} else if id, ok := actionRowEntity(ch.Before); ok {
				s.noteActiveLocked(id, at)
			}
		case "player_state":
			if (ch.Before == nil) != (ch.After == nil) || signedIn(ch.Before) != signedIn(ch.After) {
				s.noteActiveLocked(ch.Key, at)
			}
		}
	}
}

// noteActiveLocked advances the account's last activity time. Must be called
// with s.mu held.
func (s *Store) noteActiveLocked(account uint64, at time.Time) {
	if s.lastActive == nil {
		s.lastActive = map[uint64]time.Time{}
	}
	if at.IsZero() {
		at = time.Now()
	}
	if prev, ok := s.lastActive[account]; !ok || at.After(prev) {
		s.lastActive[account] = at
	}
}

// applyStickyChangesLocked updates the paused-work memory after one
// transaction. Movement or going offline clears it; a work action replaces
// it; other actions leave it alone. Must be called with s.mu held, after the
// tables hold the transaction's final rows.
func (s *Store) applyStickyChangesLocked(changes []Change) {
	if s.sticky == nil {
		s.sticky = map[uint64]stickyWork{}
	}
	moved := map[uint64]bool{}
	offline := map[uint64]bool{}
	actionAccounts := map[uint64]bool{}
	for _, ch := range changes {
		switch ch.Table {
		case "mobile_entity_state":
			if s.mobileMovedLocked(ch.Key, ch.After) {
				moved[ch.Key] = true
			}
		case "player_state":
			after := ch.After
			if after == nil {
				offline[ch.Key] = true
			} else if signed, ok := relay.ToBool(after["signed_in"]); ok && !signed {
				offline[ch.Key] = true
			}
		case "player_action_state":
			if id, ok := actionRowEntity(ch.After); ok {
				actionAccounts[id] = true
			} else if id, ok := actionRowEntity(ch.Before); ok {
				actionAccounts[id] = true
			}
		}
	}
	// A work action starting in the same transaction as the final move step
	// replaces the movement clear.
	for id := range moved {
		delete(s.sticky, id)
	}
	rows := s.tables["player_action_state"]
	mobile := s.tables["mobile_entity_state"]
	for id := range actionAccounts {
		s.applyStickyRowsLocked(id, rows, mobile, nil)
	}
	s.syncStickyProjectsLocked()
	for id, work := range s.sticky {
		if stickyTargetDeleted(changes, work) && !workTargetPresentLocked(s, work) {
			delete(s.sticky, id)
		}
	}
	for id := range offline {
		delete(s.sticky, id)
	}
}

// syncStickyProjectsLocked keeps a paused craft pinned to the project its
// last craft event named. Must be called with s.mu held.
func (s *Store) syncStickyProjectsLocked() {
	for id, work := range s.sticky {
		actionType, _ := relay.EnumIndex(work.row["action_type"])
		if actionType != ActionCraft {
			continue
		}
		project, ok := s.craftProject[id]
		if !ok || project == 0 {
			continue
		}
		row, ok := s.tables["progressive_action_state"][project]
		_, building, recipe, targetOK := craftRowTarget(work.row)
		if !ok || !targetOK || !projectMatches(row, building, recipe) {
			continue
		}
		work.project = project
		s.sticky[id] = work
	}
}

// resolveCraftProjectLocked picks the project a craft row refers to without
// taking the store lock. preferred keeps the project known before a
// resubscribe snapshot. Must be called with s.mu held.
func (s *Store) resolveCraftProjectLocked(owner, building uint64, recipeID int, preferred map[uint64]uint64) uint64 {
	for _, projects := range []map[uint64]uint64{s.craftProject, preferred} {
		id, ok := projects[owner]
		if !ok || id == 0 {
			continue
		}
		if row, exists := s.tables["progressive_action_state"][id]; exists && projectMatches(row, building, recipeID) {
			return id
		}
	}
	var bestID uint64
	var bestLock int64 = -1
	for id, row := range s.tables["progressive_action_state"] {
		if !projectMatches(row, building, recipeID) {
			continue
		}
		if owner != 0 {
			if ownerID, _ := relay.ToUint64(row["owner_entity_id"]); ownerID == owner {
				return id
			}
		}
		lock, _ := relay.TimestampMicros(row["lock_expiration"])
		if bestID == 0 || lock > bestLock {
			bestID, bestLock = id, lock
		}
	}
	return bestID
}

// workTargetPresentLocked is the store-locked form of workTargetPresent.
func workTargetPresentLocked(s *Store, work stickyWork) bool {
	row := work.row
	actionType, _ := relay.EnumIndex(row["action_type"])
	switch actionType {
	case ActionExtract:
		target, ok := actionTarget(row)
		if !ok {
			return false
		}
		_, ok = s.tables["resource_health_state"][target]
		return ok
	case ActionBuild:
		target, ok := actionTarget(row)
		if !ok {
			return false
		}
		_, ok = s.tables["project_site_state"][target]
		return ok
	case ActionTerraform:
		target, ok := actionTarget(row)
		if !ok {
			return false
		}
		_, ok = s.tables["terraform_progress_state"][target]
		return ok
	case ActionCraft:
		_, building, recipe, ok := craftRowTarget(row)
		if !ok {
			return false
		}
		if work.project != 0 {
			project, exists := s.tables["progressive_action_state"][work.project]
			return exists && projectMatches(project, building, recipe)
		}
		for _, project := range s.tables["progressive_action_state"] {
			if projectMatches(project, building, recipe) {
				return true
			}
		}
		return false
	}
	return false
}

// stickyTargetDeleted reports whether a target row behind the work was
// deleted in this transaction.
func stickyTargetDeleted(changes []Change, work stickyWork) bool {
	row := work.row
	actionType, _ := relay.EnumIndex(row["action_type"])
	target, hasTarget := actionTarget(row)
	for _, ch := range changes {
		if ch.After != nil || ch.Before == nil {
			continue
		}
		switch actionType {
		case ActionExtract:
			if hasTarget && (ch.Table == "resource_health_state" || ch.Table == "resource_state") && ch.Key == target {
				return true
			}
		case ActionBuild:
			if hasTarget && ch.Table == "project_site_state" && ch.Key == target {
				return true
			}
		case ActionTerraform:
			if hasTarget && ch.Table == "terraform_progress_state" && ch.Key == target {
				return true
			}
		case ActionCraft:
			if ch.Table != "progressive_action_state" {
				continue
			}
			if work.project != 0 {
				if ch.Key == work.project {
					return true
				}
				continue
			}
			_, building, recipe, ok := craftRowTarget(row)
			if !ok || !hasTarget || building != target {
				continue
			}
			if b, ok := relay.ToUint64(ch.Before["building_entity_id"]); !ok || b != building {
				continue
			}
			if r, ok := relay.ToInt(ch.Before["recipe_id"]); ok && r == recipe {
				return true
			}
		}
	}
	return false
}

// applyStickySnapshotLocked compares a new snapshot with the store it
// replaces. A move or offline row clears remembered work, and an active work
// action in the snapshot is remembered. oldProjects carries the exact craft
// projects known before the snapshot. Must be called with s.mu held and
// s.tables already replaced with next.
func (s *Store) applyStickySnapshotLocked(next map[string]map[uint64]relay.Row, oldProjects map[uint64]uint64) {
	if s.sticky == nil {
		s.sticky = map[uint64]stickyWork{}
	}
	newMobile := next["mobile_entity_state"]
	moved := map[uint64]bool{}
	offline := map[uint64]bool{}
	for id, work := range s.sticky {
		if after, ok := newMobile[id]; ok {
			pos := mobilePosition(after)
			if work.pos.ok && pos.ok && movedFrom(work.pos, pos) {
				moved[id] = true
			} else if !work.pos.ok && pos.ok {
				work.pos = pos
				s.sticky[id] = work
			}
		}
	}
	for id, after := range next["player_state"] {
		if signed, ok := relay.ToBool(after["signed_in"]); ok && !signed {
			offline[id] = true
		}
	}
	for id := range moved {
		delete(s.sticky, id)
	}
	if rows := next["player_action_state"]; len(rows) > 0 {
		for id := range actionEntities(rows) {
			s.applyStickyRowsLocked(id, rows, newMobile, oldProjects)
		}
	}
	if projects, ok := next["progressive_action_state"]; ok {
		for id, work := range s.sticky {
			actionType, _ := relay.EnumIndex(work.row["action_type"])
			if actionType != ActionCraft || work.project == 0 {
				continue
			}
			project, exists := projects[work.project]
			_, building, recipe, targetOK := craftRowTarget(work.row)
			if !exists || !targetOK || !projectMatches(project, building, recipe) {
				delete(s.sticky, id)
				continue
			}
			s.craftProject[id] = work.project
		}
	}
	for id := range offline {
		delete(s.sticky, id)
	}
}

func (s *Store) applyStickyRowsLocked(id uint64, rows map[uint64]relay.Row, mobile map[uint64]relay.Row, preferred map[uint64]uint64) {
	var own []relay.Row
	for _, row := range rows {
		if owner, ok := relay.ToUint64(row["entity_id"]); ok && owner == id {
			own = append(own, row)
		}
	}
	if len(own) == 0 {
		return
	}
	row := selectActionRow(own)
	if row == nil {
		return
	}
	actionType, _ := relay.EnumIndex(row["action_type"])
	if isWorkAction(actionType) && !workRowPaused(row) {
		work := stickyWork{row: row}
		if actionType == ActionCraft {
			if _, building, recipe, ok := craftRowTarget(row); ok {
				work.project = s.resolveCraftProjectLocked(id, building, recipe, preferred)
				if work.project != 0 {
					s.craftProject[id] = work.project
				}
			}
		}
		if mobileRow, ok := mobile[id]; ok {
			work.pos = mobilePosition(mobileRow)
		}
		s.sticky[id] = work
	}
}

func actionRowEntity(row relay.Row) (uint64, bool) {
	return relay.ToUint64(row["entity_id"])
}

func actionEntities(rows map[uint64]relay.Row) map[uint64]bool {
	out := map[uint64]bool{}
	for _, row := range rows {
		if id, ok := actionRowEntity(row); ok {
			out[id] = true
		}
	}
	return out
}

// mobileMovedLocked reports whether a mobile row moved away from the
// remembered work spot beyond the tolerance. Must be called with s.mu held.
func (s *Store) mobileMovedLocked(id uint64, after relay.Row) bool {
	if after == nil {
		return true
	}
	work, ok := s.sticky[id]
	if !ok || !work.pos.ok {
		return false
	}
	pos := mobilePosition(after)
	return pos.ok && movedFrom(work.pos, pos)
}

func mobilePosition(row relay.Row) mobilePos {
	x, okx := relay.ToFloat64(row["location_x"])
	z, okz := relay.ToFloat64(row["location_z"])
	if !okx || !okz {
		return mobilePos{}
	}
	dim, _ := relay.ToInt(row["dimension"])
	return mobilePos{x: x, z: z, dimension: dim, ok: true}
}

func movedFrom(from, to mobilePos) bool {
	if from.dimension != 0 && to.dimension != 0 && from.dimension != to.dimension {
		return true
	}
	return math.Abs(to.x-from.x) >= moveTolerance || math.Abs(to.z-from.z) >= moveTolerance
}

// stickyWorkFor returns the remembered work and its pinned craft project.
func (s *Store) stickyWorkFor(account uint64) (stickyWork, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	work, ok := s.sticky[account]
	return work, ok
}

// stickyEntry is one account's remembered work.
type stickyEntry struct {
	account uint64
	work    stickyWork
}

// stickyEntries returns a snapshot of all remembered work.
func (s *Store) stickyEntries() []stickyEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]stickyEntry, 0, len(s.sticky))
	for id, work := range s.sticky {
		out = append(out, stickyEntry{account: id, work: work})
	}
	return out
}

// StickyAction returns the paused work action row remembered for account.
func (s *Store) StickyAction(account uint64) (relay.Row, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	work, ok := s.sticky[account]
	return work.row, ok
}

// StickyActions returns all remembered paused work action rows.
func (s *Store) StickyActions() []relay.Row {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]relay.Row, 0, len(s.sticky))
	for _, work := range s.sticky {
		out = append(out, work.row)
	}
	return out
}

// StickyAccounts returns the accounts with remembered work.
func (s *Store) StickyAccounts() []uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]uint64, 0, len(s.sticky))
	for id := range s.sticky {
		out = append(out, id)
	}
	return out
}

// LastActive returns when the account last moved, acted or recovered.
func (s *Store) LastActive(account uint64) (time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	at, ok := s.lastActive[account]
	return at, ok
}

// RebaseIdle moves the remembered activity times to at after a server clock
// correction, so an offset jump neither adds nor hides idle time.
func (s *Store) RebaseIdle(at time.Time) {
	if at.IsZero() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.lastActive {
		s.lastActive[id] = at
	}
}

// DropSticky forgets the account's paused work unconditionally, such as
// when the account moves to another region or is no longer live here.
func (s *Store) DropSticky(account uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sticky, account)
}

// ClearSticky forgets the account's paused work. A new work action already
// running is kept, since a completion event can belong to the previous job.
func (s *Store) ClearSticky(account uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var own []relay.Row
	for _, row := range s.tables["player_action_state"] {
		if id, ok := actionRowEntity(row); ok && id == account {
			own = append(own, row)
		}
	}
	if row := selectActionRow(own); row != nil {
		if actionType, _ := relay.EnumIndex(row["action_type"]); isWorkAction(actionType) && !workRowPaused(row) {
			return
		}
	}
	delete(s.sticky, account)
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
