package bitcraft

import (
	"context"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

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

	staticMu    sync.Mutex
	static      *Static
	staticView  *Static
	staticState StaticState
	staticErr   error

	staticRebuild sync.Mutex
	staticFetches atomic.Int64

	pingEvery atomic.Int64
	// serverOffset is the server clock minus the local clock, learned from
	// transaction timestamps so countdowns do not depend on the PC clock.
	serverOffset atomic.Int64

	textMu     sync.Mutex
	text       map[string]string
	textLocale string
	textSeq    atomic.Int64

	persist func([]Account)
	notify  func([]Event)
}

// NewHub makes a hub.
func NewHub(api *API, log *slog.Logger, cacheDir string) *Hub {
	return &Hub{
		api:         api,
		log:         log,
		cacheDir:    cacheDir,
		regions:     map[int]*Region{},
		names:       map[int]string{},
		ports:       map[int]int{},
		staticState: StaticLoading,
	}
}

// SetPersist installs the config writer.
func (h *Hub) SetPersist(fn func([]Account)) { h.persist = fn }

// SetNotify installs the notification sink.
func (h *Hub) SetNotify(fn func([]Event)) { h.notify = fn }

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

// SetGameLocale switches the language of displayed game names. English is
// the source text; other languages load their CSV in the background.
func (h *Hub) SetGameLocale(locale string) {
	if locale == "" {
		locale = "en"
	}
	seq := h.textSeq.Add(1)
	if locale == "en" || !ValidGameLocale(locale) {
		h.textMu.Lock()
		h.text = nil
		h.textLocale = locale
		h.textMu.Unlock()
		h.rebuildStatic()
		return
	}
	h.textMu.Lock()
	h.textLocale = locale
	h.textMu.Unlock()
	ctx := h.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		m := LoadGameText(ctx, h.api.HTTP, h.cacheDir, locale, h.log)
		if h.textSeq.Load() != seq {
			return
		}
		h.textMu.Lock()
		if h.textLocale == locale {
			h.text = m
		}
		h.textMu.Unlock()
		h.rebuildStatic()
	}()
}

func (h *Hub) translate(s string) string {
	if s == "" {
		return s
	}
	h.textMu.Lock()
	defer h.textMu.Unlock()
	if h.text == nil {
		return s
	}
	if t, ok := h.text[s]; ok {
		return t
	}
	return s
}

// rebuildStatic derives the displayed static data with the current language.
// The English copy stays untouched so it can be cached and refreshed.
func (h *Hub) rebuildStatic() {
	h.staticRebuild.Lock()
	defer h.staticRebuild.Unlock()
	h.staticMu.Lock()
	base := h.static
	h.staticMu.Unlock()
	var view *Static
	if base != nil {
		h.textMu.Lock()
		hasText := len(h.text) > 0
		h.textMu.Unlock()
		if hasText {
			view = base.Localized(h.translate)
		}
	}
	h.staticMu.Lock()
	h.staticView = view
	h.staticMu.Unlock()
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
	metaOK := h.fetchMeta()
	h.refreshProfiles()
	go h.metaLoop(metaOK)
	go h.profileLoop()
	go h.usageLoop()
}

// Guard runs fn and reports a panic instead of letting it end the process: a
// bad relay row then costs one frame, not the overlay. It is not for views or
// other main-thread code, where a half-drawn frame is worse than a restart.
func Guard(log *slog.Logger, what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("panic recovered", "in", what, "panic", r)
		}
	}()
	fn()
}

// fetchMeta asks the relay for ports and region names without delaying the
// first connection, which starts on the documented fallback ports. It reports
// whether region names arrived, so the caller can retry a failed lookup.
func (h *Hub) fetchMeta() bool {
	var (
		wg    sync.WaitGroup
		ports map[int]int
		names map[int]string
	)
	wg.Add(2)
	go func() { defer wg.Done(); ports = h.api.Ports(h.ctx) }()
	go func() { defer wg.Done(); names = h.api.RegionNames(h.ctx) }()
	wg.Wait()

	h.mu.Lock()
	var restart []*Region
	for region, reg := range h.regions {
		if port := ports[region]; port > 0 && port != reg.port {
			restart = append(restart, reg)
			delete(h.regions, region)
		}
	}
	for region, port := range ports {
		h.ports[region] = port
	}
	if len(names) > 0 {
		h.names = names
	}
	h.mu.Unlock()

	for _, reg := range restart {
		reg.Stop()
	}
	if len(restart) > 0 {
		h.syncRegions()
	}
	return len(names) > 0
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
	for _, acc := range accounts {
		reg := regions[acc.Region]
		var store *Store
		connected := false
		if reg != nil {
			anyRegion = true
			connected = reg.Connected()
			if connected {
				anyLive = true
			}
			store = reg.Store()
		}
		view := BuildAccountView(acc, store, static, names[acc.Region], snap.Now)
		view.Connected = connected
		snap.Accounts = append(snap.Accounts, view)
	}
	switch {
	case anyLive:
		snap.Relay = relay.StateLive
	case anyRegion:
		snap.Relay = relay.StateReconnecting
	default:
		snap.Relay = relay.StateConnecting
	}
	return snap
}

// noteServerTime records the server clock from a transaction timestamp.
func (h *Hub) noteServerTime(at time.Time) {
	if at.IsZero() {
		return
	}
	h.serverOffset.Store(int64(at.Sub(time.Now())))
}

// serverNow is the current time on the game server, or the local clock until
// the first transaction timestamp arrives.
func (h *Hub) serverNow() time.Time {
	return time.Now().Add(time.Duration(h.serverOffset.Load()))
}

// Static returns the current game data, which may be nil while loading.
func (h *Hub) Static() *Static {
	h.staticMu.Lock()
	defer h.staticMu.Unlock()
	if h.staticView != nil {
		return h.staticView
	}
	return h.static
}

// staticBase returns the untranslated game data, the source the view is built
// from.
func (h *Hub) staticBase() *Static {
	h.staticMu.Lock()
	defer h.staticMu.Unlock()
	return h.static
}

// StaticStatus returns the loading state and last error.
func (h *Hub) StaticStatus() (StaticState, error) {
	h.staticMu.Lock()
	defer h.staticMu.Unlock()
	return h.staticState, h.staticErr
}

func (h *Hub) setStatic(s *Static, state StaticState, err error) {
	h.staticMu.Lock()
	if s != nil {
		h.static = s
	}
	h.staticState = state
	h.staticErr = err
	h.staticMu.Unlock()
	h.rebuildStatic()
}

func (h *Hub) loadStaticCache() {
	path := h.cacheDir + "/static.json"
	s, err := LoadStatic(path)
	if err != nil {
		h.log.Info("static cache not loaded", "err", err)
		return
	}
	h.setStatic(s, StaticReady, nil)
}

// staticAttemptGap keeps a broken cache from refetching the whole game data,
// about 11 MB, on every launch or crash loop.
const staticAttemptGap = 10 * time.Minute

// staticAttempt returns when the static data was last fetched, or the zero
// time when nothing trustworthy says: missing, corrupt, or dated in the
// future (the clock moved back after the note was written).
func staticAttempt(cacheDir string) time.Time {
	b, err := os.ReadFile(cacheDir + "/static-attempt")
	if err != nil {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	at := time.Unix(sec, 0)
	if at.After(time.Now()) {
		return time.Time{}
	}
	return at
}

func markStaticAttempt(cacheDir string, at time.Time) {
	_ = os.MkdirAll(cacheDir, 0o755)
	_ = os.WriteFile(cacheDir+"/static-attempt", []byte(strconv.FormatInt(at.Unix(), 10)), 0o644)
}

// refreshStaticIfNeeded reports whether the data is usable for now. When a
// fetch is held off by the attempt gap it returns the remaining wait
// instead, so the loop sleeps until the gap expires without counting the
// hold-off as a failure; a failed attempt returns no wait, so the loop
// retries sooner than its 6-hour check.
func (h *Hub) refreshStaticIfNeeded() (usable bool, wait time.Duration) {
	s := h.staticBase()
	if s != nil && len(s.Resources) > 0 && len(s.Buffs) > 0 && len(s.Enemies) > 0 && len(s.StatNames) > 0 && len(s.Placeables) > 0 && time.Since(s.FetchedAt) < 24*time.Hour {
		return true, 0
	}
	if since := time.Since(staticAttempt(h.cacheDir)); since < staticAttemptGap {
		h.log.Info("static fetch held off", "since", since.Round(time.Second))
		return false, staticAttemptGap - since
	}
	h.staticFetches.Add(1)
	markStaticAttempt(h.cacheDir, time.Now())
	urls := h.staticWSURLs()
	h.setStatic(nil, StaticLoading, nil)
	ctx, cancel := context.WithTimeout(h.ctx, 8*time.Minute)
	defer cancel()
	var lastErr error
	for _, url := range urls {
		next, err := FetchStatic(ctx, url, h.log)
		if err != nil {
			lastErr = err
			h.log.Warn("static fetch failed", "url", url, "err", err)
			continue
		}
		if err := next.Save(h.cacheDir + "/static.json"); err != nil {
			h.log.Warn("static cache save failed", "err", err)
		}
		h.setStatic(next, StaticReady, nil)
		return true, 0
	}
	if s == nil {
		h.setStatic(nil, StaticFailed, lastErr)
	} else {
		// Keep the untranslated copy: the view is rebuilt from it.
		h.setStatic(s, StaticReady, nil)
	}
	return false, 0
}

// staticWSURLs lists the fetch targets: the tracked accounts' regions first,
// then the first known relay region and region 14 as fallbacks.
func (h *Hub) staticWSURLs() []string {
	h.mu.Lock()
	regions := make([]int, 0, 3)
	for _, a := range h.accounts {
		if a.Region > 0 {
			regions = append(regions, a.Region)
		}
	}
	ports := make(map[int]int, len(h.ports))
	for k, v := range h.ports {
		ports[k] = v
	}
	h.mu.Unlock()

	if len(regions) == 0 {
		regions = append(regions, 14)
	}
	seen := map[int]bool{}
	var want []int
	add := func(region int) {
		if region <= 0 || seen[region] || len(want) >= 3 {
			return
		}
		seen[region] = true
		want = append(want, region)
	}
	for _, r := range regions {
		add(r)
	}
	var known []int
	for r := range ports {
		known = append(known, r)
	}
	sort.Ints(known)
	for _, r := range known {
		add(r)
	}
	add(14)

	urls := make([]string, 0, len(want))
	for _, r := range want {
		port := ports[r]
		if port == 0 {
			port = 3000 + r
		}
		urls = append(urls, websocketURL(r, port, false))
	}
	return urls
}

// retryDelay backs a failed metadata fetch off: 1m, 5m, 15m, 6h.
func retryDelay(d time.Duration) time.Duration {
	switch d {
	case time.Minute:
		return 5 * time.Minute
	case 5 * time.Minute:
		return 15 * time.Minute
	case 15 * time.Minute:
		return 6 * time.Hour
	default:
		return time.Minute
	}
}

func (h *Hub) staticLoop() {
	failDelay := time.Duration(0)
	wake := time.Duration(0)
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(wake):
			usable, wait := h.refreshStaticIfNeeded()
			switch {
			case usable:
				failDelay = 0
				wake = 6 * time.Hour
			case wait > 0:
				// Held off by the attempt gap: sleep out the rest of
				// the gap without advancing the failure backoff.
				wake = wait
			default:
				failDelay = retryDelay(failDelay)
				wake = failDelay
			}
		}
	}
}

func (h *Hub) metaLoop(ok bool) {
	delay := 6 * time.Hour
	if !ok {
		delay = time.Minute
	}
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(delay):
			if h.fetchMeta() {
				delay = 6 * time.Hour
			} else {
				delay = retryDelay(delay)
			}
		}
	}
}

func (h *Hub) refreshProfiles() {
	if h.ctx == nil {
		return
	}
	accounts := h.Accounts()
	changed := false
	for _, a := range accounts {
		ctx, cancel := context.WithTimeout(h.ctx, 20*time.Second)
		p, err := h.api.Profile(ctx, ID(a.EntityID))
		cancel()
		if err != nil || p.EntityID == 0 {
			continue
		}
		h.mu.Lock()
		for i := range h.accounts {
			if h.accounts[i].EntityID != a.EntityID {
				continue
			}
			if h.accounts[i].Region != p.Region || h.accounts[i].Username != p.Username {
				h.accounts[i].Region = p.Region
				h.accounts[i].Username = p.Username
				changed = true
			}
		}
		h.mu.Unlock()
	}
	if changed {
		h.syncRegions()
		h.persistAccounts(h.Accounts())
	}
}

// profileLoop refreshes names and regions rarely: they change now and then,
// and every check is an HTTP request to the community relay.
func (h *Hub) profileLoop() {
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			h.refreshProfiles()
		}
	}
}

func (h *Hub) syncRegions() {
	type update struct {
		reg      *Region
		accounts []Account
	}
	h.mu.Lock()
	desired := map[int][]Account{}
	for _, a := range h.accounts {
		desired[a.Region] = append(desired[a.Region], a)
	}
	var stop []*Region
	var updates []update
	var start []*Region
	for region, reg := range h.regions {
		if _, ok := desired[region]; !ok {
			stop = append(stop, reg)
			delete(h.regions, region)
		}
	}
	for region, accounts := range desired {
		if reg := h.regions[region]; reg != nil {
			updates = append(updates, update{reg: reg, accounts: accounts})
			continue
		}
		port := h.ports[region]
		if port == 0 {
			port = 3000 + region
		}
		reg := newRegion(h, region, port, accounts)
		h.regions[region] = reg
		start = append(start, reg)
	}
	h.mu.Unlock()

	for _, reg := range stop {
		reg.Stop()
	}
	for _, u := range updates {
		u.reg.SetAccounts(u.accounts)
	}
	for _, reg := range start {
		go reg.Run()
	}
}

func (h *Hub) notifyEvents(events []Event) {
	if h.notify != nil && len(events) > 0 {
		h.notify(events)
	}
}

// usageLoop writes what the app asked of the relay once a minute, so a change
// that makes it chattier shows up in the log and not at the relay.
func (h *Hub) usageLoop() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			h.logUsage()
		}
	}
}

// logUsage sums the counters of the regions connected now. A recreated
// region (new port) starts from zero, so the totals can drop at a restart;
// staticFetches below is a hub-lifetime count and does not.
func (h *Hub) logUsage() {
	h.mu.Lock()
	regions := make([]*Region, 0, len(h.regions))
	for _, reg := range h.regions {
		regions = append(regions, reg)
	}
	h.mu.Unlock()
	var dials, subscribes, bytesRead int64
	for _, reg := range regions {
		if s := reg.relayStats(); s != nil {
			d, sub, b := s.Counts()
			dials += d
			subscribes += sub
			bytesRead += b
		}
	}
	h.log.Info("relay usage", "dials", dials, "subscribes", subscribes,
		"kib", bytesRead/1024, "staticFetches", h.staticFetches.Load())
}

func websocketURL(region, port int, compression bool) string {
	url := "wss://relay.bitcraftsync.app:" + strconv.Itoa(port) + "/v1/database/" + relay.DatabaseName(region) + "/subscribe"
	if !compression {
		url += "?compression=None"
	}
	return url
}
