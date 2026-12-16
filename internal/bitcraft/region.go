package bitcraft

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// Region owns one relay connection and the rows of the accounts in it.
type Region struct {
	hub    *Hub
	region int
	port   int

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	accounts []Account
	// liveIDs marks the accounts currently in this region. Accounts absent
	// from it own assets here but live elsewhere, so only their passive
	// crafts and placeables are subscribed. Nil means every account is live.
	liveIDs    map[uint64]bool
	store      *Store
	client     *relay.Client
	stats      *relay.Stats
	live       bool
	synced     bool
	buildings  []uint64
	placeables []uint64
	resources  []uint64
	enemies    []uint64
	sites      []uint64
	terraforms []uint64

	reloadMu   sync.Mutex
	reloading  bool
	lastReload time.Time
}

func newRegion(h *Hub, region, port int, accounts []Account, live map[uint64]bool) *Region {
	ctx, cancel := context.WithCancel(h.ctx)
	r := &Region{
		hub:      h,
		region:   region,
		port:     port,
		ctx:      ctx,
		cancel:   cancel,
		accounts: append([]Account(nil), accounts...),
		store:    NewStore(),
	}
	if live != nil {
		r.liveIDs = make(map[uint64]bool, len(live))
		for id, v := range live {
			r.liveIDs[id] = v
		}
	}
	return r
}

// Run loads the schema and keeps the subscription alive.
func (r *Region) Run() {
	schema := relay.LoadSchema(r.ctx, r.hub.api.HTTP,
		"https://relay.bitcraftsync.app:"+strconv.Itoa(r.port),
		r.hub.cacheDir, relay.DatabaseName(r.region), r.hub.log)

	queries := r.queries()
	r.hub.log.Debug("region subscribe", "region", r.region, "port", r.port, "accounts", r.accountIDs(), "queries", queries)
	client := relay.NewClient(r.region, websocketURL(r.region, r.port, false), schema, r.queries,
		r.hub.log.With("region", r.region))
	client.OnSnapshot = func(b relay.Batch) { Guard(r.hub.log, "relay snapshot", func() { r.onSnapshot(b) }) }
	client.OnUpdate = func(b relay.Batch) { Guard(r.hub.log, "relay update", func() { r.onUpdate(b) }) }
	client.OnStatus = func(s relay.Status) { Guard(r.hub.log, "relay status", func() { r.onStatus(s) }) }
	r.mu.Lock()
	r.client = client
	r.stats = &client.Stats
	r.mu.Unlock()
	if every := time.Duration(r.hub.pingEvery.Load()); every > 0 {
		client.SetPingInterval(every)
	}
	client.Run(r.ctx)
}

// relayStats returns the connection counters, or nil before Run.
func (r *Region) relayStats() *relay.Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

func (r *Region) Stop() {
	r.cancel()
	r.mu.Lock()
	r.live = false
	r.mu.Unlock()
}

// SetAccounts updates the tracked players and resubscribes. Live marks the
// accounts currently in this region; the rest own assets here, and a nil
// map treats every account as live.
func (r *Region) SetAccounts(accounts []Account, live map[uint64]bool) {
	r.mu.Lock()
	old := make([]uint64, 0, len(r.accounts))
	for _, a := range r.accounts {
		old = append(old, a.EntityID)
	}
	next := make([]uint64, 0, len(accounts))
	for _, a := range accounts {
		next = append(next, a.EntityID)
	}
	changed := !sameIDs(old, next) || !sameLive(r.liveIDs, live, next)
	r.accounts = append([]Account(nil), accounts...)
	if live == nil {
		r.liveIDs = nil
	} else {
		r.liveIDs = make(map[uint64]bool, len(live))
		for id, v := range live {
			r.liveIDs[id] = v
		}
	}
	if changed {
		r.synced = false
	}
	client := r.client
	r.mu.Unlock()
	if changed && client != nil {
		// Count this subscription in the pacing gap, so the snapshot it
		// brings does not trigger a second one a second later.
		r.reloadMu.Lock()
		r.lastReload = time.Now()
		r.reloadMu.Unlock()
		client.Reload()
	}
}

// Connected reports whether the relay subscription is live.
func (r *Region) Connected() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live
}

// Synced reports whether a snapshot for the current subscription arrived.
func (r *Region) Synced() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.synced
}

// PingMillis reports the live connection's last ping round trip, or 0.
func (r *Region) PingMillis() int64 {
	r.mu.Lock()
	live, client := r.live, r.client
	r.mu.Unlock()
	if !live || client == nil {
		return 0
	}
	return client.PingMillis()
}

// setPingInterval applies the hub's ping interval to the live connection.
func (r *Region) setPingInterval(d time.Duration) {
	r.mu.Lock()
	client := r.client
	r.mu.Unlock()
	if client != nil {
		client.SetPingInterval(d)
	}
}

// Store returns the region's row cache.
func (r *Region) Store() *Store {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.store
}

func sameIDs(a, b []uint64) bool {
	aa := append([]uint64(nil), a...)
	bb := append([]uint64(nil), b...)
	sort.Slice(aa, func(i, j int) bool { return aa[i] < aa[j] })
	sort.Slice(bb, func(i, j int) bool { return bb[i] < bb[j] })
	return slices.Equal(aa, bb)
}

// sameLive reports whether a and b mark the same accounts live. A nil map
// marks every account live.
func sameLive(a, b map[uint64]bool, ids []uint64) bool {
	isLive := func(m map[uint64]bool, id uint64) bool {
		return m == nil || m[id]
	}
	for _, id := range ids {
		if isLive(a, id) != isLive(b, id) {
			return false
		}
	}
	return true
}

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

func (r *Region) onSnapshot(b relay.Batch) {
	changed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.store.Replace(b)
		r.synced = true
		r.live = true
		nextB := r.buildingIDsLocked()
		nextP := r.placeableIDsLocked()
		nextR := r.resourceIDsLocked()
		nextE := r.enemyIDsLocked()
		nextS := r.projectSiteIDsLocked()
		nextT := r.terraformIDsLocked()
		changed := !slices.Equal(nextB, r.buildings) || !slices.Equal(nextP, r.placeables) || !slices.Equal(nextR, r.resources) || !slices.Equal(nextE, r.enemies) ||
			!slices.Equal(nextS, r.sites) || !slices.Equal(nextT, r.terraforms)
		r.buildings = nextB
		r.placeables = nextP
		r.resources = nextR
		r.enemies = nextE
		r.sites = nextS
		r.terraforms = nextT
		return changed
	}()
	counts := map[string]int{}
	for _, t := range b.Tables {
		counts[t.Table] = len(t.Inserts)
	}
	r.hub.log.Debug("region snapshot", "region", r.region, "tables", len(b.Tables), "rows", counts)
	// A snapshot that changed the derived ids is followed by a resubscribe
	// for the rows behind them (notably placeable timers), so pruning must
	// wait for that snapshot: this one may claim there are no assets simply
	// because the timer rows were never asked for.
	if !changed && !r.reloadPending() {
		r.hub.pruneAssetRegions(r.region, r.store)
	}
	if changed {
		r.scheduleReload()
	}
}

func (r *Region) onUpdate(b relay.Batch) {
	r.hub.noteServerTime(b.At)
	changes := r.store.Apply(b)
	r.mu.Lock()
	synced := r.synced
	r.mu.Unlock()
	tracked := r.accountSet()

	for _, ch := range changes {
		switch ch.Table {
		case "player_state", "character_stats_state", "stamina_state", "progressive_action_state":
			r.hub.log.Debug("row change", "table", ch.Table, "key", ch.Key,
				"before", ch.Before != nil, "after", ch.After != nil)
		}
	}

	if synced && len(changes) > 0 {
		at := time.Now()
		if !b.At.IsZero() {
			at = b.At
		}
		if ev := DetectEvents(changes, r.store, r.hub.Static(), tracked, at); len(ev) > 0 {
			r.hub.notifyEvents(ev)
		}
	}
	prune := synced && hasAssetTable(b) && !r.reloadPending()
	if hasDynamicTable(b) && r.checkDynamic() {
		// The resubscribe this triggers brings the rows the asset check
		// needs; pruning against this batch could drop a live asset.
		prune = false
	}
	if prune {
		r.hub.pruneAssetRegions(r.region, r.store)
	}
}

func hasDynamicTable(b relay.Batch) bool {
	for _, t := range b.Tables {
		switch t.Table {
		case "passive_craft_state", "placeable_state", "player_action_state":
			return true
		}
	}
	return false
}

func hasAssetTable(b relay.Batch) bool {
	for _, t := range b.Tables {
		switch t.Table {
		case "passive_craft_state", "placeable_state", "placeable_growth_timer":
			return true
		}
	}
	return false
}

// checkDynamic resubscribes when the buildings or gathering targets the app
// needs to name or measure change. It reports whether such a resubscribe was
// triggered.
func (r *Region) checkDynamic() bool {
	changed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		nextB := r.buildingIDsLocked()
		nextP := r.placeableIDsLocked()
		nextR := r.resourceIDsLocked()
		nextE := r.enemyIDsLocked()
		nextS := r.projectSiteIDsLocked()
		nextT := r.terraformIDsLocked()
		changed := !slices.Equal(nextB, r.buildings) || !slices.Equal(nextP, r.placeables) || !slices.Equal(nextR, r.resources) || !slices.Equal(nextE, r.enemies) ||
			!slices.Equal(nextS, r.sites) || !slices.Equal(nextT, r.terraforms)
		r.buildings = nextB
		r.placeables = nextP
		r.resources = nextR
		r.enemies = nextE
		r.sites = nextS
		r.terraforms = nextT
		return changed
	}()
	if changed {
		r.scheduleReload()
	}
	return changed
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

const (
	// reloadDebounce lets a burst of row changes settle before subscribing:
	// one transaction can touch the rows a reload is waiting for.
	reloadDebounce = time.Second
	// reloadGap is the shortest time between two subscriptions to one region.
	// The relay is a community service, and every resubscribe sends every row
	// again, so a player who crafts or gathers constantly must not turn into a
	// stream of subscriptions.
	reloadGap = 30 * time.Second
)

// reloadWait reports how long a resubscribe waits: the debounce, or the rest
// of the gap since the last one, whichever is longer. A zero last reload
// waits only the debounce.
func reloadWait(last, now time.Time) time.Duration {
	if last.IsZero() || last.After(now) {
		return reloadDebounce
	}
	if rest := last.Add(reloadGap).Sub(now); rest > reloadDebounce {
		return rest
	}
	return reloadDebounce
}

// reloadPending reports whether a resubscribe is scheduled but not sent yet.
func (r *Region) reloadPending() bool {
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	return r.reloading
}

func (r *Region) scheduleReload() {
	r.reloadMu.Lock()
	if r.reloading {
		r.reloadMu.Unlock()
		return
	}
	r.reloading = true
	wait := reloadWait(r.lastReload, time.Now())
	r.reloadMu.Unlock()

	time.AfterFunc(wait, func() {
		if r.ctx.Err() != nil {
			r.reloadMu.Lock()
			r.reloading = false
			r.reloadMu.Unlock()
			return
		}
		r.mu.Lock()
		client := r.client
		r.synced = false
		r.mu.Unlock()
		r.reloadMu.Lock()
		r.reloading = false
		if client != nil {
			r.lastReload = time.Now()
		}
		r.reloadMu.Unlock()
		if client != nil {
			client.Reload()
		}
	})
}

func (r *Region) onStatus(s relay.Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live = s.State == relay.StateLive
	if s.Err != nil {
		r.hub.log.Debug("relay status", "region", r.region, "state", s.State, "err", s.Err)
	}
}
