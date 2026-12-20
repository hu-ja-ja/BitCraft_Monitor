package bitcraft

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// Fetch selects the optional table groups every region subscribes to.
// Health, Satiation, Current, Passive, Placeables and Spawns cover both
// their display switches and the notifications that read the same rows.
type Fetch struct {
	Health     bool
	Satiation  bool
	Current    bool
	Passive    bool
	Placeables bool
	// Spawns adds the region-wide filters for shared spawn rows (Gypsite Pits
	// and Mud Holes); personal spawns arrive with Placeables.
	Spawns bool
}

func allFetch() Fetch {
	return Fetch{Health: true, Satiation: true, Current: true, Passive: true, Placeables: true, Spawns: true}
}

// StaticState reports whether game data is available.
type StaticState int

const (
	StaticLoading StaticState = iota
	StaticReady
	StaticFailed
)

// Hub owns the account list, region connections and the shared game data.
type Hub struct {
	api      *API
	log      *slog.Logger
	cacheDir string

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	accounts []Account
	regions  map[int]*Region
	names    map[int]string
	ports    map[int]int

	global         *globalTracker
	globalLive     atomic.Bool
	globalRegionAt map[uint64]time.Time

	staticMu    sync.Mutex
	static      *Static
	staticView  *Static
	staticState StaticState
	staticErr   error

	staticRebuild sync.Mutex
	staticFetches atomic.Int64
	// fetchPart is replaceable in tests; nil uses fetchStaticPart.
	fetchPart func(context.Context, string, staticPart) (*Static, error)

	pingEvery atomic.Int64
	// serverOffset is the server clock minus the local clock, learned from
	// the relay timestamp endpoint (or transaction timestamps until the first
	// sample) so countdowns do not depend on the PC clock.
	serverOffset atomic.Int64
	clockSynced  atomic.Bool
	clockMu      sync.Mutex
	clockRunning bool
	clockAt      time.Time

	textMu          sync.Mutex
	text            map[string]string
	textBase        *gameText
	textLocale      string
	textSeq         atomic.Int64
	textCorrections map[uint64]translationCorrection

	persist func([]Account)
	notify  func([]Event)

	fetch atomic.Pointer[Fetch]
}

// NewHub makes a hub.
func NewHub(api *API, log *slog.Logger, cacheDir string) *Hub {
	h := &Hub{
		api:            api,
		log:            log,
		cacheDir:       cacheDir,
		regions:        map[int]*Region{},
		names:          map[int]string{},
		ports:          map[int]int{},
		globalRegionAt: map[uint64]time.Time{},
		staticState:    StaticLoading,
	}
	h.global = &globalTracker{hub: h, identities: map[uint64]string{}}
	return h
}

// SetPersist installs the config writer.
func (h *Hub) SetPersist(fn func([]Account)) { h.persist = fn }

// SetNotify installs the notification sink.
func (h *Hub) SetNotify(fn func([]Event)) { h.notify = fn }

// fetchOptions returns the active fetch selection, or every group before
// SetFetch is called.
func (h *Hub) fetchOptions() Fetch {
	if h == nil {
		return allFetch()
	}
	if f := h.fetch.Load(); f != nil {
		return *f
	}
	return allFetch()
}

// SetFetch changes which optional tables regions subscribe to. Running
// regions resubscribe with the new queries; asset regions are dropped or
// resumed with Passive and Placeables, while Account.AssetRegions is kept.
func (h *Hub) SetFetch(f Fetch) {
	if h.fetchOptions() == f {
		return
	}
	h.fetch.Store(&f)
	if h.ctx == nil || h.ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	existing := make(map[*Region]bool, len(h.regions))
	for _, reg := range h.regions {
		existing[reg] = true
	}
	h.mu.Unlock()
	h.syncRegions()
	h.mu.Lock()
	var reload []*Region
	for _, reg := range h.regions {
		if existing[reg] {
			reload = append(reload, reg)
		}
	}
	h.mu.Unlock()
	for _, reg := range reload {
		reg.scheduleReloadSoon()
	}
}

// SetPingInterval sets how often live connections ping the relay.
func (h *Hub) SetPingInterval(d time.Duration) {
	if d <= 0 {
		d = 30 * time.Second
	}
	h.pingEvery.Store(int64(d))
	h.mu.Lock()
	regions := make([]*Region, 0, len(h.regions))
	for _, reg := range h.regions {
		regions = append(regions, reg)
	}
	h.mu.Unlock()
	for _, reg := range regions {
		reg.setPingInterval(d)
	}
}

// Start loads region metadata, static data and the initial connections.
func (h *Hub) Start(parent context.Context, accounts []Account) {
	h.ctx, h.cancel = context.WithCancel(parent)
	h.mu.Lock()
	h.accounts = append([]Account(nil), accounts...)
	h.mu.Unlock()
	h.log.Info("hub start", "accounts", accounts)
	go h.bootstrap()
}

func (h *Hub) bootstrap() {
	h.loadStaticCache()
	go h.staticLoop()
	h.syncRegions()
	go h.globalRun()
	metaOK := h.fetchMeta()
	h.refreshProfiles()
	go h.metaLoop(metaOK)
	go h.profileLoop()
	go h.usageLoop()
}

// Stop closes all region connections.
func (h *Hub) Stop() {
	if h.cancel != nil {
		h.cancel()
	}
}

// Accounts returns a copy of the tracked accounts.
func (h *Hub) Accounts() []Account {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Account(nil), h.accounts...)
}

// AddAccount tracks a player, once.
func (h *Hub) AddAccount(p Player) bool {
	h.mu.Lock()
	for _, a := range h.accounts {
		if a.EntityID == p.EntityID.Uint64() {
			h.mu.Unlock()
			return false
		}
	}
	h.accounts = append(h.accounts, Account{
		EntityID: p.EntityID.Uint64(),
		Username: p.Username,
		Region:   p.Region,
	})
	accounts := append([]Account(nil), h.accounts...)
	h.mu.Unlock()
	h.syncRegions()
	h.persistAccounts(accounts)
	return true
}

// RemoveAccount stops tracking a player.
func (h *Hub) RemoveAccount(id uint64) {
	h.mu.Lock()
	out := h.accounts[:0]
	for _, a := range h.accounts {
		if a.EntityID != id {
			out = append(out, a)
		}
	}
	h.accounts = out
	accounts := append([]Account(nil), h.accounts...)
	h.mu.Unlock()
	h.syncRegions()
	h.persistAccounts(accounts)
}

// SetAccountWindowKey sets the manual game-window match for one account.
func (h *Hub) SetAccountWindowKey(id uint64, key string) {
	h.mu.Lock()
	changed := false
	for i := range h.accounts {
		if h.accounts[i].EntityID == id && h.accounts[i].WindowKey != key {
			h.accounts[i].WindowKey = key
			changed = true
		}
	}
	accounts := append([]Account(nil), h.accounts...)
	h.mu.Unlock()
	if changed {
		h.persistAccounts(accounts)
	}
}

// MoveAccount moves the tracked account to index to in the list, clamped to
// its bounds, and persists the new order. It reports whether the order changed.
func (h *Hub) MoveAccount(id uint64, to int) bool {
	h.mu.Lock()
	from := -1
	for i, a := range h.accounts {
		if a.EntityID == id {
			from = i
			break
		}
	}
	if from < 0 {
		h.mu.Unlock()
		return false
	}
	acc := h.accounts[from]
	rest := slices.Delete(slices.Clone(h.accounts), from, from+1)
	to = max(0, min(to, len(rest)))
	if to == from {
		h.mu.Unlock()
		return false
	}
	h.accounts = slices.Insert(rest, to, acc)
	accounts := slices.Clone(h.accounts)
	h.mu.Unlock()
	h.persistAccounts(accounts)
	return true
}

func (h *Hub) persistAccounts(accounts []Account) {
	if h.persist != nil {
		h.persist(append([]Account(nil), accounts...))
	}
}

// Snapshot builds the overlay frame.
func (h *Hub) Snapshot() Snapshot {
	h.mu.Lock()
	accounts := append([]Account(nil), h.accounts...)
	regions := make(map[int]*Region, len(h.regions))
	for k, v := range h.regions {
		regions[k] = v
	}
	names := make(map[int]string, len(h.names))
	for k, v := range h.names {
		names[k] = v
	}
	h.mu.Unlock()

	var ping int64
	for _, reg := range regions {
		if p := reg.PingMillis(); p > ping {
			ping = p
		}
	}

	h.staticMu.Lock()
	static := h.static
	if h.staticView != nil {
		static = h.staticView
	}
	staticState := h.staticState
	h.staticMu.Unlock()

	snap := Snapshot{
		Now:         h.serverNow(),
		Static:      int(staticState),
		RelayPingMs: ping,
		Accounts:    make([]AccountView, 0, len(accounts)),
	}
	anyLive := false
	anyRegion := false
	anyDown := false
	for _, acc := range accounts {
		reg := regions[acc.Region]
		var store *Store
		connected := false
		if reg != nil {
			anyRegion = true
			connected = reg.Connected()
			if connected {
				anyLive = true
			} else {
				anyDown = true
			}
			store = reg.Store()
		}
		var extras []*Store
		for _, ar := range acc.AssetRegions {
			if ar == acc.Region {
				continue
			}
			if r := regions[ar]; r != nil {
				anyRegion = true
				if r.Connected() {
					anyLive = true
				} else {
					anyDown = true
				}
				extras = append(extras, r.Store())
			}
		}
		view := BuildAccountView(acc, store, static, names[acc.Region], snap.Now, extras...)
		view.Connected = connected
		snap.Accounts = append(snap.Accounts, view)
	}
	switch {
	case anyLive && !anyDown:
		snap.Relay = relay.StateLive
	case anyRegion:
		snap.Relay = relay.StateReconnecting
	default:
		snap.Relay = relay.StateConnecting
	}
	return snap
}

func (h *Hub) notifyEvents(events []Event) {
	if h.notify != nil && len(events) > 0 {
		h.notify(events)
	}
}

func websocketURL(region, port int, compression bool) string {
	url := "wss://relay.bitcraftsync.app:" + strconv.Itoa(port) + "/v1/database/" + relay.DatabaseName(region) + "/subscribe"
	if !compression {
		url += "?compression=None"
	}
	return url
}
