package main

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const overlayWidth = 400

// App is the process-wide state.
type App struct {
	log      *slog.Logger
	cfg      *settingsStore
	hub      *bitcraft.Hub
	cacheDir string
	ctx      context.Context
	cancel   context.CancelFunc

	snap     *ui.Signal[bitcraft.Snapshot]
	accounts *ui.Signal[[]bitcraft.AccountView]
	visible  *ui.Signal[[]bitcraft.AccountView]
	// Derived signals wake only the views that show the changed field, so the
	// 250ms snapshot time update does not re-evaluate relay and static widgets.
	now         *ui.Signal[time.Time]
	relayState  *ui.Signal[bitcraft.RelayState]
	relayPing   *ui.Signal[int64]
	staticState *ui.Signal[int]
	// settingsAccounts is the stable projection Settings rows bind to, so
	// the per-second snapshot does not rebuild them while typing.
	settingsAccounts *ui.Signal[[]settingsAccount]
	settingsTab      *ui.Signal[int]

	locked               *ui.Signal[bool]
	opacity              *ui.Signal[float64]
	historyOpacity       *ui.Signal[float64]
	historyBottomUp      *ui.Signal[bool]
	historyOpenOnStart   *ui.Signal[bool]
	detachedBottomUp     *ui.Signal[bool]
	historyToday         *ui.Signal[string]
	historyYear          int
	historyMonth         time.Month
	historyDay           int
	alwaysOnTop          *ui.Signal[bool]
	showHealth           *ui.Signal[bool]
	showSatiation        *ui.Signal[bool]
	hideOffline          *ui.Signal[bool]
	showPing             *ui.Signal[bool]
	showCurrent          *ui.Signal[bool]
	showPassive          *ui.Signal[bool]
	showPlaceables       *ui.Signal[bool]
	showNotifyBadges     *ui.Signal[bool]
	showGameFocus        *ui.Signal[bool]
	locale               *ui.Signal[string]
	gameLocale           *ui.Signal[string]
	shortcutOverlay      *ui.Signal[ui.KeyShortcut]
	shortcutSettings     *ui.Signal[ui.KeyShortcut]
	shortcutHistory      *ui.Signal[ui.KeyShortcut]
	shortcutLock         *ui.Signal[ui.KeyShortcut]
	switchWindowShortcut *ui.Signal[string]
	unlockMods           *ui.Signal[string]
	cardFocusClick       *ui.Signal[string]
	cardDetachClick      *ui.Signal[string]
	playerShortcuts      map[uint64]*ui.Signal[ui.KeyShortcut]
	hotkeyErrors         map[string]*ui.Signal[string]
	shortcutRecorderID   string
	stopShortcutRecorder func()
	ctrlHeld             *ui.Signal[bool]
	cardLayerHeld        *ui.Signal[bool]
	unlockMask           atomic.Uint32
	cardLayerFocusMask   atomic.Uint32
	cardLayerDetachMask  atomic.Uint32
	cardFocusVK          atomic.Uint32
	cardFocusMods        atomic.Uint32
	cardDetachVK         atomic.Uint32
	cardDetachMods       atomic.Uint32
	switchWindowVK       atomic.Uint32
	switchWindowMods     atomic.Uint32
	hotkeysRecording     bool
	hotkeyPlayerIDs      []uint64
	registeredHotkeys    []string
	hotkeyRegister       func(acc string, fn func()) error
	hotkeyUnregister     func(acc string)
	focusGameFn          func(accountID uint64) bool
	lastSwitchedGameHWND uintptr
	focusedAccount       *ui.Signal[uint64]
	cardPassiveButtons   map[uint64]ui.Element
	buffTip              *ui.Signal[buffTip]
	buffTipRect          ui.Rect
	buffTipW             int
	buffTipH             int
	buffHideSeq          int
	buffSeq              int
	buffPending          *buffTarget
	buffFadeSeq          int
	buffFadeTo           float64
	buffTipAlpha         float64

	notifyStamina        *ui.Signal[bool]
	notifyStaminaMinUse  *ui.Signal[float64]
	notifyHealth         *ui.Signal[bool]
	notifyHealthMinLoss  *ui.Signal[float64]
	notifySatiation      *ui.Signal[bool]
	notifySatiationMin   *ui.Signal[float64]
	notifyPassive        *ui.Signal[bool]
	notifyPlaceable      *ui.Signal[bool]
	placeableSilenced    *ui.Signal[[]string]
	placeableFilterQuery *ui.Signal[string]
	notifyActive         *ui.Signal[bool]
	notifyTravel         *ui.Signal[bool]
	notifyTravelMin      *ui.Signal[int]
	notifyBuffs          *ui.Signal[bool]
	buffSilenced         *ui.Signal[[]string]
	buffFilterQuery      *ui.Signal[string]
	notifyIdle           *ui.Signal[bool]
	notifyIdleSeconds    *ui.Signal[int]
	notifyIdleSnooze     *ui.Signal[bool]
	notifyCooldown       *ui.Signal[int]
	notifySpawns         *ui.Signal[bool]
	spawnSilenced        *ui.Signal[[]string]
	spawnFilterQuery     *ui.Signal[string]
	notifyFocus          *ui.Signal[bool]

	windowKeys    map[uint64]*ui.Signal[string]
	detached      map[uint64]*ui.Signal[bool]
	accountPrefs  map[uint64]*accountSignals
	accountDrag   *ui.Signal[accountDragState]
	accountGrab   uint64
	accountRowEls map[uint64]ui.Element

	searchQuery    *ui.Signal[string]
	searchResults  *ui.Signal[[]bitcraft.Player]
	searchError    *ui.Signal[string]
	searching      *ui.Signal[bool]
	searched       *ui.Signal[bool]
	searchSeq      atomic.Int64
	steamHookMsg   *ui.Signal[string]
	steamHookState *ui.Signal[string]

	overlay               *mygo.Window
	settingsWin           *mygo.Window
	licensesWin           *mygo.Window
	notifyHistoryWin      *mygo.Window
	spawnFilterWin        *mygo.Window
	buffFilterWin         *mygo.Window
	placeableFilterWin    *mygo.Window
	passiveWins           map[uint64]*passiveWindowState
	passiveWindowFactory  func(mygo.WindowOptions) passiveWindowHandle
	passiveWorkAreaFn     func() mygo.Rectangle
	detachedWins          map[uint64]*detachedWindowState
	detachedWindowFactory func(mygo.WindowOptions) detachedWindowHandle
	detachedWorkAreaFn    func() mygo.Rectangle
	cursorScreenPointFn   func() mygo.Point
	windowAtScreenPointFn func(mygo.Point) (uintptr, bool)
	tray                  *mygo.Tray

	overlayCtx           *ui.Context
	menuWin              *mygo.Window
	menuTray             bool
	menuAccount          uint64
	cardMenuOpenFn       func(accountID uint64, at ui.Point, parent *mygo.Window)
	buffTipWin           buffTipWindow
	buffTipParent        *mygo.Window
	buffTipWindowFactory func(mygo.FlyoutOptions) buffTipWindow
	rootEl               ui.Element
	headerEl             ui.Element
	unlockEl             ui.Element
	cardEls              map[uint64]ui.Element
	emptyEl              ui.Element
	footerEl             ui.Element
	windowHeight         int
	regionScheduled      bool
	regionSet            bool
	lastRegion           []mygo.Rectangle
	persistScheduled     bool

	searchRunning bool
	searchLast    time.Time
	searchPending string

	travelPending    map[uint64]travelTrack
	idleAlerted      map[uint64]idleAlert
	healthMu         sync.Mutex
	healthAlerted    map[uint64]bool
	satiationMu      sync.Mutex
	satiationAlerted map[uint64]bool
	notifyMu         sync.Mutex
	notifySeq        uint64
	notifyLast       map[string]time.Time
	recentNotify     map[uint64][]recentNotify
	badgeOn          map[uint64]bool
	notifyTick       *ui.Signal[int]
	notifyHistory    *ui.Signal[[]notifyRecord]
	notifyHistorySeq uint64
	historyHeight    int
	historyStatic    *ui.Signal[*bitcraft.Static]

	deferredMu         sync.Mutex
	deferredSpawns     []deferredSpawn
	deferredPlaceables []deferredSpawn
}

func newApp(cfgPath, cacheDir string, log *slog.Logger) *App {
	cfg := loadSettings(cfgPath, log)
	c := cfg.Get()
	log.Info("config loaded", "path", cfgPath, "accounts", c.Accounts)
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	historyYear, historyMonth, historyDay := now.Date()

	initial := bitcraft.Snapshot{Now: now}
	for _, acc := range c.Accounts {
		initial.Accounts = append(initial.Accounts, bitcraft.AccountView{
			EntityID:  acc.EntityID,
			Username:  acc.Username,
			Region:    acc.Region,
			WindowKey: acc.WindowKey,
		})
	}

	a := &App{
		log:                  log,
		cfg:                  cfg,
		cacheDir:             cacheDir,
		ctx:                  ctx,
		cancel:               cancel,
		snap:                 ui.NewSignalFunc(initial, nil),
		accounts:             ui.NewSignalFunc(initial.Accounts, equalAccountViews),
		visible:              ui.NewSignalFunc(visibleAccounts(initial.Accounts, c.Panel.HideOffline, c.DetachedAccounts), equalAccountViews),
		now:                  ui.NewSignal(initial.Now),
		relayState:           ui.NewSignal(initial.Relay),
		relayPing:            ui.NewSignal(initial.RelayPingMs),
		staticState:          ui.NewSignal(initial.Static),
		settingsAccounts:     ui.NewSignalFunc(settingsRows(initial.Accounts), nil),
		settingsTab:          ui.NewSignal(0),
		locked:               ui.NewSignal(c.Panel.Locked),
		opacity:              ui.NewSignal(c.Panel.Opacity),
		historyOpacity:       ui.NewSignal(c.Panel.HistoryOpacity),
		historyBottomUp:      ui.NewSignal(c.Panel.HistoryBottomUp),
		historyOpenOnStart:   ui.NewSignal(c.Panel.HistoryOpenOnStart),
		detachedBottomUp:     ui.NewSignal(c.Panel.DetachedBottomUp),
		historyToday:         ui.NewSignal(now.Format("2006-01-02")),
		historyYear:          historyYear,
		historyMonth:         historyMonth,
		historyDay:           historyDay,
		alwaysOnTop:          ui.NewSignal(c.Panel.AlwaysOnTop),
		showHealth:           ui.NewSignal(c.Panel.Health),
		showSatiation:        ui.NewSignal(c.Panel.Satiation),
		hideOffline:          ui.NewSignal(c.Panel.HideOffline),
		showPing:             ui.NewSignal(c.Panel.Ping),
		showCurrent:          ui.NewSignal(c.Panel.ShowCurrent),
		showPassive:          ui.NewSignal(c.Panel.ShowPassive),
		showPlaceables:       ui.NewSignal(c.Panel.ShowPlaceables),
		showNotifyBadges:     ui.NewSignal(c.Panel.ShowNotifyBadges),
		showGameFocus:        ui.NewSignal(c.Panel.ShowGameFocus),
		locale:               ui.NewSignal(c.Locale),
		gameLocale:           ui.NewSignal(c.GameLocale),
		shortcutOverlay:      ui.NewSignal(shortcutFromConfig(c.Shortcuts.Overlay)),
		shortcutSettings:     ui.NewSignal(shortcutFromConfig(c.Shortcuts.Settings)),
		shortcutHistory:      ui.NewSignal(shortcutFromConfig(c.Shortcuts.History)),
		shortcutLock:         ui.NewSignal(shortcutFromConfig(c.Shortcuts.Lock)),
		switchWindowShortcut: ui.NewSignal(normalizeSwitchWindowShortcut(c.Shortcuts.SwitchWindow, defaultSwitchWindowShortcut)),
		unlockMods:           ui.NewSignal(c.Shortcuts.UnlockMods),
		cardFocusClick:       ui.NewSignal(c.Shortcuts.CardFocusClick),
		cardDetachClick:      ui.NewSignal(c.Shortcuts.CardDetachClick),
		playerShortcuts:      map[uint64]*ui.Signal[ui.KeyShortcut]{},
		hotkeyErrors:         newHotkeyErrorSignals(),
		ctrlHeld:             ui.NewSignal(false),
		cardLayerHeld:        ui.NewSignal(false),
		cardPassiveButtons:   map[uint64]ui.Element{},
		buffTip:              ui.NewSignalFunc(buffTip{}, nil),

		notifyStamina:        ui.NewSignal(c.Notifications.Stamina),
		notifyStaminaMinUse:  ui.NewSignal(c.Notifications.StaminaMinUse),
		notifyHealth:         ui.NewSignal(c.Notifications.Health),
		notifyHealthMinLoss:  ui.NewSignal(c.Notifications.HealthMinLoss),
		notifySatiation:      ui.NewSignal(c.Notifications.Satiation),
		notifySatiationMin:   ui.NewSignal(c.Notifications.SatiationThreshold),
		notifyPassive:        ui.NewSignal(c.Notifications.Passive),
		notifyPlaceable:      ui.NewSignal(c.Notifications.Placeable),
		placeableSilenced:    ui.NewSignalFunc(append([]string(nil), c.Notifications.SilencedPlaceables...), nil),
		placeableFilterQuery: ui.NewSignal(""),
		notifyActive:         ui.NewSignal(c.Notifications.Active),
		notifyTravel:         ui.NewSignal(c.Notifications.Travel),
		notifyTravelMin:      ui.NewSignal(clampTravelMinDistance(c.Notifications.TravelMinDistance)),
		notifyBuffs:          ui.NewSignal(c.Notifications.Buffs),
		buffSilenced:         ui.NewSignalFunc(append([]string(nil), c.Notifications.SilencedBuffs...), nil),
		buffFilterQuery:      ui.NewSignal(""),
		notifyIdle:           ui.NewSignal(c.Notifications.Idle),
		notifyIdleSeconds:    ui.NewSignal(c.Notifications.IdleSeconds),
		notifyIdleSnooze:     ui.NewSignal(c.Notifications.IdleSnooze),
		notifyCooldown:       ui.NewSignal(c.Notifications.NotifyCooldownSeconds),
		notifySpawns:         ui.NewSignal(c.Notifications.Spawns),
		spawnSilenced:        ui.NewSignalFunc(append([]string(nil), c.Notifications.SilencedSpawns...), nil),
		spawnFilterQuery:     ui.NewSignal(""),
		notifyFocus:          ui.NewSignal(c.Notifications.FocusGame),
		windowKeys:           map[uint64]*ui.Signal[string]{},
		detached:             map[uint64]*ui.Signal[bool]{},
		accountPrefs:         map[uint64]*accountSignals{},
		accountDrag:          ui.NewSignal(accountDragState{}),
		accountRowEls:        map[uint64]ui.Element{},
		focusedAccount:       ui.NewSignal[uint64](0),

		searchQuery:      ui.NewSignal(""),
		searchResults:    ui.NewSignalFunc([]bitcraft.Player(nil), nil),
		searchError:      ui.NewSignal(""),
		searching:        ui.NewSignal(false),
		searched:         ui.NewSignal(false),
		steamHookMsg:     ui.NewSignal(""),
		steamHookState:   ui.NewSignal(""),
		cardEls:          map[uint64]ui.Element{},
		travelPending:    map[uint64]travelTrack{},
		idleAlerted:      map[uint64]idleAlert{},
		healthAlerted:    map[uint64]bool{},
		satiationAlerted: map[uint64]bool{},
		recentNotify:     map[uint64][]recentNotify{},
		notifyTick:       ui.NewSignal(0),
		notifyHistory:    ui.NewSignalFunc([]notifyRecord(nil), nil),
		historyStatic:    ui.NewSignal[*bitcraft.Static](nil),
	}
	a.syncPlayerShortcuts(initial.Accounts)
	for _, acc := range c.Accounts {
		a.accountSignalsFor(acc.EntityID)
	}
	a.refreshNotifyBadges()
	hub, err := bitcraft.NewHub(log, cacheDir)
	if err != nil {
		panic(err)
	}
	a.hub = hub
	a.hub.SetPersist(func(accounts []bitcraft.Account) {
		a.cfg.SetAccounts(accounts)
	})
	a.hub.SetNotify(a.onEvents)
	return a
}

func (a *App) start() {
	mygo.App.SetLocale(a.locale.Peek())
	a.setupNotifications()
	cfg := a.cfg.Get()
	opts := mygo.WindowOptions{
		Title:           locales.AppTitle(),
		Width:           overlayWidth,
		Height:          1, // placeholder: the first hidden frame sizes it to the content
		Hidden:          true,
		Frameless:       true,
		Transparent:     true,
		AlwaysOnTop:     a.alwaysOnTop.Peek(),
		SkipTaskbar:     true,
		DisableResize:   true,
		DisableShadow:   true,
		DisableClose:    true,
		StateKey:        "overlay",
		BackgroundColor: "#00000000",
		Content:         ui.View(a.overlayView),
	}
	p := mygo.Point{}
	if !cfg.Panel.Positioned {
		p = defaultOverlayPosition()
		opts.Position = &p
	}
	a.overlay = mygo.NewWindow(opts)
	a.overlay.OnReadyToShow(func() { a.overlay.Show() })
	// The menu takes no focus, so the panel keeps it until the user goes
	// elsewhere: a click there closes the menu, as it closes the system's.
	a.overlay.OnBlur(a.hidePopups)
	if !cfg.Panel.Positioned {
		a.overlay.SetPosition(p.X, p.Y)
		a.cfg.Update(func(c *Config) { c.Panel.Positioned = true })
	}
	a.applyLock(a.locked.Peek())
	for _, id := range a.cfg.Get().DetachedAccounts {
		a.openDetachedWindow(id)
	}
	a.createTray()

	mygo.App.OnLocaleChanged(func(string) {
		a.updateTitles()
	})
	mygo.App.OnQuit(func() {
		a.cancel()
		a.hub.Stop()
	})

	a.hub.Start(a.ctx, a.cfg.Get().Accounts)
	a.refreshFetch()
	a.hub.SetGameLocale(a.gameLocale.Peek())
	a.setPingInterval()
	go a.loop()
	go a.watchGameFocus()
	a.applyHotkeys()
	go a.pollHeldModifier()

	if a.cfg.Get().Panel.HistoryOpenOnStart {
		a.openNotifyHistory()
	}
	if len(a.cfg.Get().Accounts) == 0 {
		a.openSettings()
	}
}

func (a *App) stop() {
	a.hideBuffTipNow()
	a.persistPrefs()
	a.unregisterHotkeys()
	a.cancel()
	if a.hub != nil {
		a.hub.Stop()
	}
}

// focusOverlay brings the panel back when a second launch is refused.
func (a *App) focusOverlay() {
	if a.overlay == nil {
		return
	}
	a.overlay.Show()
	a.overlay.Focus()
}

const overlayFrameInterval = 250 * time.Millisecond

func equalAccountViews(a, b []bitcraft.AccountView) bool {
	return slices.EqualFunc(a, b, func(x, y bitcraft.AccountView) bool { return x.Equal(y) })
}

func (a *App) nowGet() time.Time {
	if a.now != nil {
		return a.now.Get()
	}
	return a.snap.Get().Now
}

func (a *App) relayStateGet() bitcraft.RelayState {
	if a.relayState != nil {
		return a.relayState.Get()
	}
	return a.snap.Get().Relay
}

func (a *App) relayPingGet() int64 {
	if a.relayPing != nil {
		return a.relayPing.Get()
	}
	return a.snap.Get().RelayPingMs
}

func (a *App) staticStateGet() int {
	if a.staticState != nil {
		return a.staticState.Get()
	}
	return a.snap.Get().Static
}

func (a *App) loop() {
	t := time.NewTicker(overlayFrameInterval)
	defer t.Stop()
	badge := time.NewTicker(notifyBadgeTick)
	defer badge.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-badge.C:
			if !a.badgeTickDue(time.Now()) {
				continue
			}
			mygo.RunOnMain(func() {
				a.notifyTick.Set(a.notifyTick.Peek() + 1)
			})
		case <-t.C:
			// Guard only the snapshot, taken on this goroutine. The UI
			// update below runs on the main thread, where Guard cannot
			// recover a panic; a panic there still ends the process, as
			// Guard's comment prescribes for main-thread code.
			var snap bitcraft.Snapshot
			ok := false
			bitcraft.Guard(a.log, "overlay snapshot", func() {
				snap = a.hub.Snapshot()
				ok = true
			})
			if !ok {
				continue
			}
			mygo.RunOnMain(func() {
				a.syncHistoryDay()
				a.syncHistoryStatic()
				a.flushDeferredSpawns()
				prev := a.snap.Peek()
				a.notifyTravelDone(prev.Accounts, snap.Accounts, snap.Now)
				a.notifyBuffsEnded(prev, snap)
				a.notifyIdleAccounts(snap.Accounts, snap.Now)
				accountsChanged := !equalAccountViews(a.accounts.Peek(), snap.Accounts)
				visible := a.visible.Peek()
				visibleChanged := false
				if accountsChanged {
					visible = visibleAccounts(snap.Accounts, a.hideOffline.Peek(), a.cfg.Get().DetachedAccounts)
					visibleChanged = !equalAccountViews(a.visible.Peek(), visible)
				}
				a.now.Set(snap.Now)
				a.relayState.Set(snap.Relay)
				a.relayPing.Set(snap.RelayPingMs)
				a.staticState.Set(snap.Static)
				a.snap.Set(snap)
				if accountsChanged {
					a.accounts.Set(snap.Accounts)
				}
				a.syncPlayerShortcuts(snap.Accounts)
				if !samePlayerAccountIDs(a.hotkeyPlayerIDs, snap.Accounts) {
					a.applyHotkeys()
				}
				a.syncSettingsAccounts(snap.Accounts)
				if visibleChanged {
					a.visible.Set(visible)
				}
				if t := a.buffTip.Peek(); t.Name != "" {
					a.keepBuffTip(a.buffShownAccounts(visible, snap.Accounts))
				}
				if accountsChanged || visibleChanged {
					a.scheduleRegion()
				}
			})
		}
	}
}

const (
	focusPollInterval    = 50 * time.Millisecond
	focusRefreshInterval = 5 * time.Second
)

// focusWatcher turns the foreground window into the marked account. It keeps
// the pid-to-account map and marks only on change, so it is testable without
// Win32 or a UI loop.
type focusWatcher struct {
	enabled    func() bool
	foreground func() uint32
	isGame     func(uint32) bool
	resolve    func() map[uint32]uint64
	apply      func(uint64)
	pids       map[uint32]uint64
	lastPID    uint32
	lastPicked uint64
}

func (w *focusWatcher) mark(focused uint64) {
	if focused == w.lastPicked {
		return
	}
	w.lastPicked = focused
	w.apply(focused)
}

func (w *focusWatcher) refresh(pid uint32) {
	if pid != 0 && w.isGame(pid) {
		w.pids = w.resolve()
	}
}

func (w *focusWatcher) tick() {
	if !w.enabled() {
		w.lastPID = 0
		w.mark(0)
		return
	}
	pid := w.foreground()
	if pid != w.lastPID {
		w.lastPID = pid
		// Resolve before marking so a newly focused game window is not
		// briefly cleared while its pid is unknown.
		w.refresh(pid)
	}
	w.mark(w.pids[pid])
}

// watchGameFocus marks the account whose game window is in the foreground.
// It polls the foreground PID cheaply and enumerates game windows on a slower
// ticker or when the foreground process changes, so the snapshot loop and
// main thread are not held up by process enumeration.
func (a *App) watchGameFocus() {
	w := &focusWatcher{
		enabled:    func() bool { return a.cfg.Get().Panel.ShowGameFocus },
		foreground: foregroundWindowPID,
		isGame:     isGamePID,
		resolve: func() map[uint32]uint64 {
			candidates := enumerateGameWindows()
			instances := loadPreviewInstances()
			var m map[uint32]uint64
			mygo.RunOnMain(func() {
				m = accountByPID(a.cfg.Get().Accounts, a.snap.Peek().Accounts, instances, candidates)
			})
			return m
		},
		apply: func(focused uint64) {
			mygo.RunOnMain(func() {
				a.focusedAccount.Set(focused)
			})
		},
	}
	poll := time.NewTicker(focusPollInterval)
	defer poll.Stop()
	refresh := time.NewTicker(focusRefreshInterval)
	defer refresh.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-refresh.C:
			w.refresh(w.lastPID)
		case <-poll.C:
			w.tick()
		}
	}
}

func (a *App) openSettings() {
	a.hideBuffTipNow()
	a.refreshSteamHookState()
	if a.settingsWin != nil {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		return
	}
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.SettingsWindowTitle(),
		Width:           640,
		Height:          670,
		MinWidth:        520,
		MinHeight:       560,
		StateKey:        "settings",
		BackgroundColor: "#0B0F14",
		Content:         ui.View(a.settingsView),
	})
	a.settingsWin.OnBlur(a.stopShortcutRecording)
	a.settingsWin.OnClosed(func() {
		a.stopShortcutRecording()
		a.settingsWin = nil
		a.resetSearch()
	})
}

func (a *App) openLicenses() {
	if a.licensesWin != nil {
		a.licensesWin.Show()
		a.licensesWin.Focus()
		return
	}
	a.licensesWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.LicensesTitle(),
		Width:           720,
		Height:          760,
		MinWidth:        520,
		MinHeight:       400,
		BackgroundColor: "#0B0F14",
		Content:         ui.View(a.licensesView),
	})
	a.licensesWin.OnClosed(func() { a.licensesWin = nil })
}

func (a *App) updateTitles() {
	if a.overlay != nil {
		a.overlay.SetTitle(locales.AppTitle())
	}
	if a.settingsWin != nil {
		a.settingsWin.SetTitle(locales.SettingsWindowTitle())
	}
	if a.licensesWin != nil {
		a.licensesWin.SetTitle(locales.LicensesTitle())
	}
	if a.notifyHistoryWin != nil {
		a.notifyHistoryWin.SetTitle(locales.NotifyHistoryWindowTitle())
	}
	if a.spawnFilterWin != nil {
		a.spawnFilterWin.SetTitle(locales.SpawnFilterWindowTitle())
	}
	if a.buffFilterWin != nil {
		a.buffFilterWin.SetTitle(locales.BuffFilterWindowTitle())
	}
	if a.placeableFilterWin != nil {
		a.placeableFilterWin.SetTitle(locales.PlaceableFilterWindowTitle())
	}
	a.updatePassiveWindowTitles()
	a.updateDetachedWindowTitles()
	if a.tray != nil {
		a.tray.SetToolTip(locales.AppTitle())
	}
}

func (a *App) toggleOverlay() {
	if a.overlay == nil {
		return
	}
	a.hidePopups()
	if a.overlay.IsVisible() {
		a.overlay.Hide()
	} else {
		a.overlay.Show()
	}
}

func (a *App) toggleLock() {
	a.locked.Set(!a.locked.Peek())
	a.applyLock(a.locked.Peek())
	a.persistPrefs()
}

func (a *App) quit() {
	mygo.App.Quit()
}

func (a *App) createTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:    trayIcon,
		ToolTip: locales.AppTitle(),
	})
	if err != nil {
		a.log.Warn("tray unavailable", "err", err)
		return
	}
	a.tray = tray
	tray.OnClick(func() { a.toggleOverlay() })
	tray.OnRightClick(a.toggleTrayMenu)
}

// toggleTrayMenu shows the menu next to the tray icon.
func (a *App) toggleTrayMenu() {
	if a.tray == nil || a.menuTray && a.menuWin != nil && a.menuWin.IsVisible() {
		return
	}
	a.showMenu(true, ui.Point{})
}
