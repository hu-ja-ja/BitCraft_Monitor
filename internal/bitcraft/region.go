package bitcraft

import (
	"context"
	"slices"
	"strconv"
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
	sites      []uint64
	terraforms []uint64
	// staminaStale marks a connection drop, so the next snapshot starts
	// fresh refill cycles instead of keeping a low mark from before the gap.
	staminaStale bool

	reloadMu   sync.Mutex
	reloading  bool
	lastReload time.Time

	target      targetFetchState
	targetFetch func(context.Context, string, []string) (relay.Batch, error)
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
	var liveCopy map[uint64]bool
	if live == nil {
		r.liveIDs = nil
	} else {
		liveCopy = make(map[uint64]bool, len(live))
		r.liveIDs = make(map[uint64]bool, len(live))
		for id, v := range live {
			r.liveIDs[id] = v
			if v {
				liveCopy[id] = true
			}
		}
	}
	if changed {
		r.synced = false
	}
	client := r.client
	store := r.store
	r.mu.Unlock()
	// An account that left this region for another one must not keep its
	// paused work subscribed as an asset owner here.
	if store != nil && liveCopy != nil {
		for _, id := range store.StickyAccounts() {
			if !liveCopy[id] {
				store.DropSticky(id)
			}
		}
	}
	if changed && client != nil {
		r.scheduleReload()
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
	aa := slices.Clone(a)
	bb := slices.Clone(b)
	slices.Sort(aa)
	slices.Sort(bb)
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
