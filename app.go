package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const (
	overlayWidth  = 400
	overlayHeight = 260
)

// App is the process-wide state.
type App struct {
	log    *slog.Logger
	cfg    *settingsStore
	api    *bitcraft.API
	hub    *bitcraft.Hub
	ctx    context.Context
	cancel context.CancelFunc

	snap     *ui.Signal[bitcraft.Snapshot]
	accounts *ui.Signal[[]bitcraft.AccountView]

	locked      *ui.Signal[bool]
	opacity     *ui.Signal[float64]
	alwaysOnTop *ui.Signal[bool]
	showHealth  *ui.Signal[bool]
	locale      *ui.Signal[string]

	notifyStamina *ui.Signal[bool]
	notifyPassive *ui.Signal[bool]
	notifyActive  *ui.Signal[bool]
	notifyTravel  *ui.Signal[bool]

	searchQuery   *ui.Signal[string]
	searchResults *ui.Signal[[]bitcraft.Player]
	searchError   *ui.Signal[string]
	searching     *ui.Signal[bool]
	searched      *ui.Signal[bool]
	searchSeq     atomic.Int64

	overlay     *mygo.Window
	settingsWin *mygo.Window
	licensesWin *mygo.Window
	tray        *mygo.Tray

	overlayCtx       *ui.Context
	menuWin          *mygo.Window
	menuTray         bool
	rootEl           ui.Element
	headerEl         ui.Element
	unlockEl         ui.Element
	cardEls          map[uint64]ui.Element
	emptyEl          ui.Element
	footerEl         ui.Element
	windowHeight     int
	regionScheduled  bool
	persistScheduled bool

	searchRunning bool
	searchLast    time.Time
	searchPending string

	travelPending map[uint64]time.Time
}

func newApp(cfgPath, cacheDir string, log *slog.Logger) *App {
	cfg := loadSettings(cfgPath, log)
	c := cfg.Get()
	log.Info("config loaded", "path", cfgPath, "accounts", c.Accounts)
	ctx, cancel := context.WithCancel(context.Background())

	initial := bitcraft.Snapshot{Now: time.Now()}
	for _, acc := range c.Accounts {
		initial.Accounts = append(initial.Accounts, bitcraft.AccountView{
			EntityID: acc.EntityID,
			Username: acc.Username,
			Region:   acc.Region,
		})
	}

	a := &App{
		log:         log,
		cfg:         cfg,
		ctx:         ctx,
		cancel:      cancel,
		snap:        ui.NewSignalFunc(initial, nil),
		accounts:    ui.NewSignalFunc(initial.Accounts, nil),
		locked:      ui.NewSignal(c.Panel.Locked),
		opacity:     ui.NewSignal(c.Panel.Opacity),
		alwaysOnTop: ui.NewSignal(c.Panel.AlwaysOnTop),
		showHealth:  ui.NewSignal(c.Panel.Health),
		locale:      ui.NewSignal(c.Locale),

		notifyStamina: ui.NewSignal(c.Notifications.Stamina),
		notifyPassive: ui.NewSignal(c.Notifications.Passive),
		notifyActive:  ui.NewSignal(c.Notifications.Active),
		notifyTravel:  ui.NewSignal(c.Notifications.Travel),

		searchQuery:   ui.NewSignal(""),
		searchResults: ui.NewSignalFunc([]bitcraft.Player(nil), nil),
		searchError:   ui.NewSignal(""),
		searching:     ui.NewSignal(false),
		searched:      ui.NewSignal(false),
		cardEls:       map[uint64]ui.Element{},
		windowHeight:  overlayHeight,
		travelPending: map[uint64]time.Time{},
	}
	a.api = bitcraft.NewAPI(log)
	a.hub = bitcraft.NewHub(a.api, log, cacheDir)
	a.hub.SetPersist(func(accounts []bitcraft.Account) {
		a.cfg.SetAccounts(accounts)
	})
	a.hub.SetNotify(a.onEvents)
	return a
}

func (a *App) start() {
	mygo.App.SetLocale(a.locale.Peek())
	a.log.Info("notifications supported", "supported", mygo.NotificationsSupported())
	opts := mygo.WindowOptions{
		Title:           locales.AppTitle(),
		Width:           overlayWidth,
		Height:          overlayHeight,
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
	cfg := a.cfg.Get()
	p := mygo.Point{}
	if !cfg.Panel.Positioned {
		p = defaultOverlayPosition()
		opts.Position = &p
	}
	a.overlay = mygo.NewWindow(opts)
	a.overlay.SetSize(overlayWidth, overlayHeight)
	// The menu takes no focus, so the panel keeps it until the user goes
	// elsewhere: a click there closes the menu, as it closes the system's.
	a.overlay.OnBlur(a.hideMenu)
	a.windowHeight = overlayHeight
	if !cfg.Panel.Positioned {
		a.overlay.SetPosition(p.X, p.Y)
		a.cfg.Update(func(c *Config) { c.Panel.Positioned = true })
	}
	a.applyLock(a.locked.Peek())
	a.createTray()

	mygo.App.OnLocaleChanged(func(string) {
		a.updateTitles()
	})
	mygo.App.OnQuit(func() {
		a.cancel()
		a.hub.Stop()
	})

	a.hub.Start(a.ctx, a.cfg.Get().Accounts)
	go a.loop()

	if len(a.cfg.Get().Accounts) == 0 {
		a.openSettings()
	}
}

func (a *App) stop() {
	a.persistPrefs()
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

func (a *App) loop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
			snap := a.hub.Snapshot()
			mygo.RunOnMain(func() {
				a.notifyTravelDone(a.snap.Peek().Accounts, snap.Accounts, snap.Now)
				a.snap.Set(snap)
				a.accounts.Set(snap.Accounts)
				a.applyHeight(snap.Accounts)
				a.scheduleRegion()
			})
		}
	}
}

func (a *App) openSettings() {
	if a.settingsWin != nil {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		return
	}
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.SettingsWindowTitle(),
		Width:           640,
		Height:          740,
		MinWidth:        520,
		MinHeight:       560,
		StateKey:        "settings",
		BackgroundColor: "#0B0F14",
		Content:         ui.View(a.settingsView),
	})
	a.settingsWin.OnClosed(func() {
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
	if a.tray != nil {
		a.tray.SetToolTip(locales.AppTitle())
	}
}

func (a *App) toggleOverlay() {
	if a.overlay == nil {
		return
	}
	a.hideMenu()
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

func (a *App) applyLock(locked bool) {
	if a.overlay == nil {
		return
	}
	if locked {
		a.overlay.SetInputRegion([]mygo.Rectangle{{
			X:      overlayWidth - 38,
			Y:      4,
			Width:  32,
			Height: 28,
		}})
		return
	}
	a.scheduleRegion()
}

func (a *App) applyHeight(accs []bitcraft.AccountView) {
	if a.overlay == nil {
		return
	}
	h := desiredOverlayHeight(accs, a.showHealth.Peek())
	if h == a.windowHeight {
		return
	}
	a.overlay.SetSize(overlayWidth, h)
	a.windowHeight = h
	a.scheduleRegion()
}

func desiredOverlayHeight(accs []bitcraft.AccountView, health bool) int {
	h := 34 + 16
	if len(accs) == 0 {
		h += 100
	}
	for _, v := range accs {
		h += 70 + 54
		if !health {
			h -= 11
		}
		if n := len(v.Passive); n > 0 {
			h += 20 + 34*min(n, 2)
			if n > 2 {
				h += 14
			}
		}
		if v.Travel != nil && v.Travel.Walking {
			h += 20
		}
		h += 8
	}
	h += 30
	if h < 240 {
		h = 240
	}
	if h > 720 {
		h = 720
	}
	return h
}

func (a *App) scheduleRegion() {
	if a.overlayCtx == nil || a.regionScheduled {
		return
	}
	a.regionScheduled = true
	a.overlayCtx.After(80*time.Millisecond, func() {
		a.regionScheduled = false
		a.updateRegion()
	})
}

// updateRegion makes only the visible parts of the overlay take clicks. The
// transparent gaps and the empty space under the cards pass through to the
// game.
func (a *App) updateRegion() {
	if a.overlay == nil {
		return
	}
	if a.locked.Peek() {
		if a.unlockEl.Valid() {
			r := a.unlockEl.Bounds()
			if r.W > 0 && r.H > 0 {
				a.overlay.SetInputRegion([]mygo.Rectangle{{
					X:      int(r.X) - 2,
					Y:      int(r.Y) - 2,
					Width:  int(r.W) + 4,
					Height: int(r.H) + 4,
				}})
				return
			}
		}
		a.overlay.SetInputRegion([]mygo.Rectangle{{
			X:      overlayWidth - 38,
			Y:      4,
			Width:  32,
			Height: 28,
		}})
		return
	}
	rects := make([]mygo.Rectangle, 0, len(a.cardEls)+4)
	add := func(el ui.Element) {
		if !el.Valid() {
			return
		}
		r := el.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return
		}
		rects = append(rects, mygo.Rectangle{
			X:      int(r.X),
			Y:      int(r.Y),
			Width:  int(r.W),
			Height: int(r.H),
		})
	}
	add(a.headerEl)
	for id, el := range a.cardEls {
		if !a.accountExistsPeek(id) {
			delete(a.cardEls, id)
			continue
		}
		add(el)
	}
	add(a.emptyEl)
	add(a.footerEl)
	if len(rects) == 0 {
		a.overlay.SetInputRegion([]mygo.Rectangle{})
		return
	}
	a.overlay.SetInputRegion(rects)
}

func (a *App) accountExistsPeek(id uint64) bool {
	for _, acc := range a.snap.Peek().Accounts {
		if acc.EntityID == id {
			return true
		}
	}
	return false
}

func defaultOverlayPosition() mygo.Point {
	wa := mygo.Screen.PrimaryDisplay().WorkArea
	return mygo.Point{
		X: wa.X + wa.Width - overlayWidth - 24,
		Y: wa.Y + 24,
	}
}

// persistPrefsSoon coalesces the writes of a slider drag; stop flushes the
// last value on quit.
func (a *App) persistPrefsSoon() {
	if a.persistScheduled {
		return
	}
	a.persistScheduled = true
	if a.overlayCtx == nil {
		a.persistScheduled = false
		a.persistPrefs()
		return
	}
	a.overlayCtx.After(300*time.Millisecond, func() {
		a.persistScheduled = false
		a.persistPrefs()
	})
}

func (a *App) persistPrefs() {
	a.cfg.Update(func(c *Config) {
		c.Panel.Opacity = a.opacity.Peek()
		c.Panel.AlwaysOnTop = a.alwaysOnTop.Peek()
		c.Panel.Locked = a.locked.Peek()
		c.Panel.Health = a.showHealth.Peek()
		c.Notifications = NotificationPrefs{
			Stamina: a.notifyStamina.Peek(),
			Passive: a.notifyPassive.Peek(),
			Active:  a.notifyActive.Peek(),
			Travel:  a.notifyTravel.Peek(),
		}
		c.Locale = a.locale.Peek()
	})
}

func (a *App) applyPrefs(p, prev prefs) {
	if a.overlay != nil {
		a.overlay.SetAlwaysOnTop(p.alwaysOnTop)
	}
	a.applyLock(p.locked)
	if a.locale.Peek() != p.locale {
		a.locale.Set(p.locale)
	}
	// SetLocale redraws every window and writes its own locale file, so call
	// it only when the language actually changed.
	if p.locale != prev.locale {
		mygo.App.SetLocale(p.locale)
	}
	a.persistPrefsSoon()
	a.applyHeight(a.snap.Peek().Accounts)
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

func (a *App) onEvents(events []bitcraft.Event) {
	cfg := a.cfg.Get()
	names := map[uint64]string{}
	for _, acc := range a.hub.Accounts() {
		names[acc.EntityID] = acc.Username
	}
	st := a.hub.Static()
	for _, e := range events {
		name := names[e.AccountID]
		if name == "" {
			name = strconv.FormatUint(e.AccountID, 10)
		}
		switch e.Kind {
		case bitcraft.EventStaminaFull:
			if !cfg.Notifications.Stamina {
				continue
			}
			a.notify("bc/stamina/"+strconv.FormatUint(e.AccountID, 10),
				locales.NotifyStaminaTitle(),
				locales.NotifyStaminaBody(name, fmtNum(e.Value), fmtNum(e.Max)))
		case bitcraft.EventPassiveDone:
			if !cfg.Notifications.Passive {
				continue
			}
			building := e.BuildingName
			if building == "" {
				building = locales.StationFallback()
			}
			recipe := recipeName(st, e.RecipeID)
			id := "bc/passive/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.RecipeID)
			if e.Count > 1 {
				a.notify(id,
					locales.NotifyPassiveTitle(),
					locales.NotifyPassiveBodyMany(name, building, recipe, e.Count))
			} else {
				a.notify(id,
					locales.NotifyPassiveTitle(),
					locales.NotifyPassiveBodyOne(name, building, recipe))
			}
		case bitcraft.EventCraftDone:
			if !cfg.Notifications.Active {
				continue
			}
			action := actionLabel(20)
			if rn := recipeName(st, e.RecipeID); rn != "" {
				action += " · " + rn
			}
			if e.BuildingName != "" {
				action += " · " + e.BuildingName
			}
			a.notify("bc/craft/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.Itoa(e.RecipeID),
				locales.NotifyActiveTitle(),
				locales.NotifyActiveBody(name, action))
		case bitcraft.EventGatherDone:
			if !cfg.Notifications.Active {
				continue
			}
			action := actionLabel(4)
			if e.TargetName != "" {
				action += " · " + e.TargetName
			}
			a.notify("bc/gather/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10),
				locales.NotifyActiveTitle(),
				locales.NotifyActiveBody(name, action))
		case bitcraft.EventTravelDone:
			if !cfg.Notifications.Travel {
				continue
			}
			a.notify("bc/travel/"+strconv.FormatUint(e.AccountID, 10),
				locales.NotifyTravelTitle(),
				locales.NotifyTravelBody(name))
		}
	}
}

func (a *App) notify(id, title, body string) {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
	n.OnClick(func() {
		if a.overlay != nil {
			a.overlay.Show()
		}
	})
	if err := n.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
		a.log.Warn("notification failed", "err", err)
	} else if err == nil {
		a.log.Info("notification shown", "id", id)
	}
}

// travelNotifyGrace waits after the walk ends before notifying. A new leg can
// start just after the previous one; the wait turns that pause into the same
// trip instead of a false arrival.
const travelNotifyGrace = 2 * time.Second

// notifyTravelDone reports a finished walk when a snapshot goes from moving
// to stopped. The server has no arrival row, so the overlay loop is the only
// place that sees the end of the last leg.
func (a *App) notifyTravelDone(prev, next []bitcraft.AccountView, now time.Time) {
	for _, id := range travelDue(prev, next, now, a.travelPending) {
		a.onEvents([]bitcraft.Event{{Kind: bitcraft.EventTravelDone, AccountID: id}})
	}
}

// travelDue updates the pending arrivals and returns the accounts whose grace
// has passed. An account that walks again or goes offline before then cancels
// its pending notification.
func travelDue(prev, next []bitcraft.AccountView, now time.Time, pending map[uint64]time.Time) []uint64 {
	seen := map[uint64]bool{}
	for _, v := range next {
		seen[v.EntityID] = true
		if v.Travel != nil && v.Travel.Walking || !v.Connected || !v.HasData || !v.Online {
			delete(pending, v.EntityID)
			continue
		}
		for _, p := range prev {
			if p.EntityID != v.EntityID || !travelEnded(p.Travel, now) {
				continue
			}
			if _, ok := pending[v.EntityID]; !ok {
				pending[v.EntityID] = now.Add(travelNotifyGrace)
			}
			break
		}
	}
	var due []uint64
	for id, at := range pending {
		if !seen[id] || now.Before(at) {
			continue
		}
		delete(pending, id)
		due = append(due, id)
	}
	return due
}

// travelEnded reports a real arrival: the last leg's end has passed. Mounting,
// dismounting or cancelling clears the action early and must not notify.
func travelEnded(t *bitcraft.Travel, now time.Time) bool {
	return t != nil && t.Walking && !now.Before(t.EndsAt)
}

func (a *App) testNotification() {
	a.notify("bc/test", locales.AppTitle(), locales.TestNotificationBody())
}

// onSearchChange drops results that no longer match the field. The sequence
// bump also discards a lookup that was already running.
func (a *App) onSearchChange() {
	a.clearSearch()
}

// clearSearch forgets the current search and any lookup still running.
func (a *App) clearSearch() {
	a.searchSeq.Add(1)
	a.searchPending = ""
	a.searchResults.Set(nil)
	a.searchError.Set("")
	a.searching.Set(false)
	a.searched.Set(false)
}

// resetSearch empties the field and its results.
func (a *App) resetSearch() {
	a.searchQuery.Set("")
	a.clearSearch()
}

func (a *App) searchPlayers() {
	q := strings.TrimSpace(a.searchQuery.Peek())
	if len(q) < 2 {
		a.searchError.Set(locales.SearchHint())
		a.searchResults.Set(nil)
		return
	}
	// One lookup at a time plus one queued, and no more than one per second:
	// a held Enter key must not hammer the community relay.
	if a.searchRunning {
		a.searchPending = q
		return
	}
	if time.Since(a.searchLast) < time.Second {
		return
	}
	a.startSearch(q)
}

func (a *App) startSearch(q string) {
	a.searchRunning = true
	a.searchLast = time.Now()
	seq := a.searchSeq.Add(1)
	a.searching.Set(true)
	a.searched.Set(false)
	a.searchError.Set("")
	a.searchResults.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
		defer cancel()
		players, err := a.api.Search(ctx, q)
		current := a.searchSeq.Load() == seq
		mygo.RunOnMain(func() {
			a.searchRunning = false
			if current {
				a.searching.Set(false)
				a.searched.Set(true)
				if err != nil {
					a.searchError.Set(locales.SearchFailed(err.Error()))
				} else {
					a.searchResults.Set(players)
				}
			}
			if a.searchPending != "" {
				next := a.searchPending
				a.searchPending = ""
				a.startSearch(next)
			}
		})
	}()
}

func (a *App) addPlayer(p bitcraft.Player) {
	a.hub.AddAccount(p)
}

func (a *App) removePlayer(id uint64) {
	a.hub.RemoveAccount(id)
}

func (a *App) isTracked(id uint64) bool {
	for _, acc := range a.snap.Get().Accounts {
		if acc.EntityID == id {
			return true
		}
	}
	return false
}

func regionText(v bitcraft.AccountView) string {
	if v.RegionName != "" {
		return locales.RegionNameLabel(v.RegionName, strconv.Itoa(v.Region))
	}
	if v.Region > 0 {
		return locales.RegionLabel(strconv.Itoa(v.Region))
	}
	return locales.RegionUnknown()
}

func recipeName(st *bitcraft.Static, id int) string {
	if st != nil {
		if n := st.RecipeName(id); n != "" {
			return n
		}
	}
	return locales.RecipeFallback(strconv.Itoa(id))
}

func fmtNum(v float64) string {
	if v <= 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

func shortDuration(d time.Duration) string {
	if d <= 0 {
		return "00:00"
	}
	sec := int(d.Round(time.Second).Seconds())
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}
