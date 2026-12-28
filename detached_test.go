package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

type fakeDetachedWindow struct {
	opts     mygo.WindowOptions
	handle   uintptr
	x        int
	y        int
	width    int
	height   int
	shown    int
	closed   bool
	onClosed func()
	onBlur   func()
	onReady  func()
	title    string
	regions  []mygo.Rectangle
	alwaysOn bool
}

func (f *fakeDetachedWindow) Show()                 { f.shown++ }
func (f *fakeDetachedWindow) NativeHandle() uintptr { return f.handle }
func (f *fakeDetachedWindow) Close() {
	if f.closed {
		return
	}
	f.closed = true
	if f.onClosed != nil {
		f.onClosed()
	}
}
func (f *fakeDetachedWindow) Bounds() mygo.Rectangle {
	return mygo.Rectangle{X: f.x, Y: f.y, Width: f.width, Height: f.height}
}
func (f *fakeDetachedWindow) SetBounds(r mygo.Rectangle) {
	f.x, f.y, f.width, f.height = r.X, r.Y, r.Width, r.Height
}
func (f *fakeDetachedWindow) SetSize(width, height int) {
	f.width, f.height = width, height
}
func (f *fakeDetachedWindow) SetTitle(title string) { f.title = title }
func (f *fakeDetachedWindow) SetInputRegion(regions []mygo.Rectangle) {
	f.regions = regions
}
func (f *fakeDetachedWindow) SetAlwaysOnTop(v bool) { f.alwaysOn = v }
func (f *fakeDetachedWindow) OnClosed(fn func()) func() {
	f.onClosed = fn
	return func() { f.onClosed = nil }
}
func (f *fakeDetachedWindow) OnBlur(fn func()) func() {
	f.onBlur = fn
	return func() { f.onBlur = nil }
}
func (f *fakeDetachedWindow) OnReadyToShow(fn func()) func() {
	f.onReady = fn
	return func() { f.onReady = nil }
}

func newDetachedTestApp(t *testing.T, views ...bitcraft.AccountView) *App {
	t.Helper()
	a := newOverlayTestApp(t)
	a.historyOpacity = ui.NewSignal(0.8)
	a.locale = ui.NewSignal("ja")
	a.alwaysOnTop = ui.NewSignal(false)
	a.hideOffline = ui.NewSignal(false)
	a.accounts = ui.NewSignalFunc(views, nil)
	a.visible = ui.NewSignalFunc(views, nil)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{
		Static:   int(bitcraft.StaticReady),
		Accounts: views,
	}, nil)
	a.buffTip = ui.NewSignalFunc(buffTip{}, nil)
	a.detached = map[uint64]*ui.Signal[bool]{}
	a.detachedWins = map[uint64]*detachedWindowState{}
	a.detachedWorkAreaFn = func() mygo.Rectangle {
		return mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 720}
	}
	return a
}

func newFakeDetachedWindows(a *App) *[]*fakeDetachedWindow {
	var made []*fakeDetachedWindow
	a.detachedWindowFactory = func(opts mygo.WindowOptions) detachedWindowHandle {
		w := &fakeDetachedWindow{opts: opts, handle: uintptr(len(made) + 1), width: opts.Width, height: opts.Height}
		made = append(made, w)
		return w
	}
	return &made
}

func TestCardAtScreenCursorFindsDetachedCard(t *testing.T) {
	a := newDetachedTestApp(t,
		bitcraft.AccountView{EntityID: 7, Username: "Alice", Online: true},
		bitcraft.AccountView{EntityID: 8, Username: "Bob", Online: true},
	)
	made := newFakeDetachedWindows(a)
	a.openDetachedWindow(7)
	a.openDetachedWindow(8)
	win := (*made)[0]
	win.SetBounds(mygo.Rectangle{X: 400, Y: 200, Width: detachedCardWidth, Height: detachedCardDefaultHeight})
	(*made)[1].SetBounds(win.Bounds())
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.detachedWindowView(7)
	}, detachedCardWidth, detachedCardDefaultHeight)
	t.Cleanup(tt.Close)
	tt.Frame()
	el := a.cardEls[7]
	if !el.Valid() {
		t.Fatal("detached card element was not laid out")
	}
	a.cardEls[8] = el
	r := el.Bounds()
	want := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	screenLocal := ui.Point{X: float32(int(want.X)), Y: float32(int(want.Y))}
	a.cursorScreenPointFn = func() mygo.Point {
		return mygo.Point{X: 400 + int(want.X), Y: 200 + int(want.Y)}
	}
	a.windowAtScreenPointFn = func(mygo.Point) (uintptr, bool) { return (*made)[1].NativeHandle(), true }
	id, got := a.cardAtScreenCursor()
	if id != 8 || got != screenLocal {
		t.Fatalf("topmost card under screen cursor = %d at %+v, want 8 at %+v", id, got, screenLocal)
	}
	a.windowAtScreenPointFn = func(mygo.Point) (uintptr, bool) { return 99, true }
	if id, _ := a.cardAtScreenCursor(); id != 0 {
		t.Fatalf("card under another window = %d, want none", id)
	}
}

func TestDetachedWindowsTrackOnePerAccount(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t,
		bitcraft.AccountView{EntityID: 7, Username: "Alice"},
		bitcraft.AccountView{EntityID: 8, Username: "Bob"},
	)
	made := newFakeDetachedWindows(a)

	a.setDetached(7, true)
	if len(*made) != 1 || len(a.detachedWins) != 1 {
		t.Fatalf("after Alice: made=%d open=%d, want 1 and 1", len(*made), len(a.detachedWins))
	}
	alice := (*made)[0]
	if alice.opts.Width != detachedCardWidth || alice.opts.Height <= 0 {
		t.Fatalf("window size = %dx%d", alice.opts.Width, alice.opts.Height)
	}
	if !alice.opts.Hidden || !alice.opts.Frameless || !alice.opts.Transparent || !alice.opts.SkipTaskbar ||
		!alice.opts.DisableResize || !alice.opts.DisableShadow || !alice.opts.DisableClose {
		t.Fatalf("window options = %+v", alice.opts)
	}
	if alice.opts.Position != nil {
		t.Fatalf("first detached window position = %+v, want centered", alice.opts.Position)
	}
	if alice.opts.Title != locales.DetachedWindowTitle("Alice") || alice.opts.StateKey != detachedWindowStateKey(7) {
		t.Fatalf("window identity = %q / %q", alice.opts.Title, alice.opts.StateKey)
	}
	if alice.onReady == nil || alice.shown != 0 {
		t.Fatalf("hidden window ready/show = %v / shown %d", alice.onReady != nil, alice.shown)
	}
	alice.onReady()
	if alice.shown != 1 {
		t.Fatalf("first open shown after ready = %d, want 1", alice.shown)
	}
	if got := a.cfg.Get().DetachedAccounts; len(got) != 1 || got[0] != 7 {
		t.Fatalf("saved detached = %v", got)
	}
	if !a.detachedSignal(7).Peek() {
		t.Fatal("detached switch not on for Alice")
	}
	if vis := a.visible.Peek(); len(vis) != 1 || vis[0].EntityID != 8 {
		t.Fatalf("overlay cards after detaching Alice = %+v", vis)
	}

	a.setDetached(7, true)
	if len(*made) != 1 || alice.shown != 2 {
		t.Fatalf("re-setting Alice made a new window: made=%d shown=%d", len(*made), alice.shown)
	}

	a.setDetached(8, true)
	if len(*made) != 2 || len(a.detachedWins) != 2 {
		t.Fatalf("after Bob: made=%d open=%d", len(*made), len(a.detachedWins))
	}
	bob := (*made)[1]
	if bob.opts.StateKey == alice.opts.StateKey || bob.opts.Title == alice.opts.Title {
		t.Fatalf("account windows share identity: alice=%+v bob=%+v", alice.opts, bob.opts)
	}
	if bob.opts.Position == nil {
		t.Fatal("second detached window did not cascade")
	}
	if vis := a.visible.Peek(); len(vis) != 0 {
		t.Fatalf("overlay cards with all detached = %+v", vis)
	}

	a.setDetachedWindowsAlwaysOnTop(true)
	if !alice.alwaysOn || !bob.alwaysOn {
		t.Fatal("always-on-top did not reach every detached window")
	}
	a.applyLock(true)
	for i, w := range []*fakeDetachedWindow{alice, bob} {
		if w.regions == nil || len(w.regions) != 0 {
			t.Fatalf("window %d locked input region = %#v, want empty region", i, w.regions)
		}
	}
	a.applyLock(false)
	if alice.regions != nil || bob.regions != nil {
		t.Fatal("unlocking did not restore each detached window's full input region")
	}

	a.fitDetachedWindowHeight(7, 220.2)
	if alice.height != 221 || alice.width != detachedCardWidth {
		t.Fatalf("fitted size = %dx%d", alice.width, alice.height)
	}

	lang = "en"
	a.locale.Set("en")
	a.updateDetachedWindowTitles()
	if alice.title == "" || bob.title == "" || alice.title == bob.title {
		t.Fatalf("updated titles = %q, %q", alice.title, bob.title)
	}

	a.setDetached(7, false)
	if len(a.detachedWins) != 1 || !alice.closed || bob.closed {
		t.Fatalf("returning Alice: open=%d alice=%v bob=%v", len(a.detachedWins), alice.closed, bob.closed)
	}
	if a.detachedSignal(7).Peek() {
		t.Fatal("detached switch stayed on for Alice")
	}
	if got := a.cfg.Get().DetachedAccounts; len(got) != 1 || got[0] != 8 {
		t.Fatalf("saved detached after returning Alice = %v", got)
	}
	if vis := a.visible.Peek(); len(vis) != 1 || vis[0].EntityID != 7 {
		t.Fatalf("overlay cards after returning Alice = %+v", vis)
	}

	a.removeDetachedAccount(8)
	if len(a.detachedWins) != 0 || !bob.closed {
		t.Fatalf("removing Bob: open=%d bob=%v", len(a.detachedWins), bob.closed)
	}
	if got := a.cfg.Get().DetachedAccounts; len(got) != 0 {
		t.Fatalf("saved detached after removing Bob = %v", got)
	}
	if _, ok := a.detached[8]; ok {
		t.Fatal("removed account kept a detached signal")
	}
}

func TestDetachedWindowGrowsUpAndPerAccountOverride(t *testing.T) {
	a := newDetachedTestApp(t,
		bitcraft.AccountView{EntityID: 7, Username: "Alice"},
		bitcraft.AccountView{EntityID: 8, Username: "Bob"},
	)
	made := newFakeDetachedWindows(a)
	a.setDetached(7, true)
	a.setDetached(8, true)
	alice, bob := (*made)[0], (*made)[1]
	alice.x, alice.y, alice.height = 10, 100, 180
	bob.x, bob.y, bob.height = 20, 200, 180

	a.fitDetachedWindowHeight(7, 220)
	if alice.x != 10 || alice.y != 100 || alice.height != 220 {
		t.Fatalf("top-anchored grow = x%d y%d h%d, want x10 y100 h220", alice.x, alice.y, alice.height)
	}

	a.detachedBottomUp.Set(true)
	a.syncInheritedAccountSettings()
	a.fitDetachedWindowHeight(7, 260)
	if alice.y != 60 || alice.height != 260 {
		t.Fatalf("bottom-anchored grow = y%d h%d, want y60 h260", alice.y, alice.height)
	}
	a.fitDetachedWindowHeight(7, 200)
	if alice.y != 120 || alice.height != 200 {
		t.Fatalf("bottom-anchored shrink = y%d h%d, want y120 h200", alice.y, alice.height)
	}

	st := a.accountSignalsFor(8)
	st.custom.Set(true)
	st.detachedBottomUp.Set(true)
	a.applyAccountSettings(8, st)
	a.detachedBottomUp.Set(false)
	a.syncInheritedAccountSettings()
	a.fitDetachedWindowHeight(8, 240)
	if bob.y != 140 || bob.height != 240 {
		t.Fatalf("custom account bottom-anchored grow = y%d h%d, want y140 h240", bob.y, bob.height)
	}
	a.fitDetachedWindowHeight(7, 240)
	if alice.y != 120 || alice.height != 240 {
		t.Fatalf("global account after custom override = y%d h%d, want y120 h240", alice.y, alice.height)
	}

	st.custom.Set(false)
	st.load(a.globalAccountSettingsPeek())
	a.applyAccountSettings(8, st)
	a.fitDetachedWindowHeight(8, 260)
	if bob.y != 140 || bob.height != 260 {
		t.Fatalf("custom off did not return to global = y%d h%d, want y140 h260", bob.y, bob.height)
	}
}

func TestDetachedBottomUpSettingsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	if s.Get().Panel.DetachedBottomUp {
		t.Fatal("new config grows detached cards upward")
	}
	s.SetAccounts([]bitcraft.Account{{EntityID: 7, Username: "Alice"}})
	s.Update(func(c *Config) {
		c.Panel.DetachedBottomUp = true
		c.AccountPrefs = map[uint64]AccountSettings{7: {Display: AccountDisplayPrefs{DetachedBottomUp: true}}}
	})
	c := loadSettings(path, testLogger()).Get()
	if !c.Panel.DetachedBottomUp || !c.AccountPrefs[7].Display.DetachedBottomUp {
		t.Fatalf("detached growth settings after reload = panel %v account %+v", c.Panel.DetachedBottomUp, c.AccountPrefs[7])
	}
	s.Update(func(c *Config) { c.Panel.DetachedBottomUp = false })
	if loadSettings(path, testLogger()).Get().Panel.DetachedBottomUp {
		t.Fatal("downward detached growth did not persist")
	}
}

func TestDetachedConfigPersistsAndPrunes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	s.SetAccounts([]bitcraft.Account{{EntityID: 7, Username: "Alice"}, {EntityID: 8, Username: "Bob"}})
	s.Update(func(c *Config) {
		c.setDetached(7, true)
		c.setDetached(8, true)
		c.setDetached(7, false)
	})
	reloaded := loadSettings(path, testLogger()).Get()
	if len(reloaded.DetachedAccounts) != 1 || reloaded.DetachedAccounts[0] != 8 {
		t.Fatalf("reloaded detached = %v", reloaded.DetachedAccounts)
	}
	reloadedAccounts := []bitcraft.Account{{EntityID: 7}, {EntityID: 8}}
	if got := normalizeDetachedAccounts([]uint64{8, 8, 99, 7}, reloadedAccounts); len(got) != 2 || got[0] != 8 || got[1] != 7 {
		t.Fatalf("normalized detached = %v", got)
	}
}

func TestDetachedWindowShowsSameCardWithoutHeader(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
		Health: 100, MaxHealth: 100, Stamina: 50, MaxStamina: 100, Region: 12, RegionName: "Dalen",
	})
	made := newFakeDetachedWindows(a)
	a.setDetached(7, true)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.detachedWindowView(7)
	}, detachedCardWidth, 400)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	tt.Frame()
	texts := tt.Texts()
	if !tt.HasText("Alice") || !tt.HasText(locales.StaminaLabel()) || !tt.HasText("50 / 100") {
		t.Fatalf("detached card missing content: %q", texts)
	}
	if tt.HasText(locales.PassiveTitle()) || tt.HasText(locales.TraySettings()) || tt.HasText(locales.TooltipLock()) {
		t.Fatalf("detached card shows a window header: %q", texts)
	}
	if (*made)[0].height <= 0 || (*made)[0].width != detachedCardWidth {
		t.Fatalf("detached height did not follow content: %dx%d", (*made)[0].width, (*made)[0].height)
	}
}

func TestDetachedWindowTimerTickKeepsCardRow(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	now := time.Now()
	base := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
		Stamina: 80, MaxStamina: 100, Health: 90, MaxHealth: 100,
		Passive: []bitcraft.PassiveCraft{{
			RecipeID: 1, Name: "Cloth", CityID: 7, City: "Akira",
			Status: bitcraft.PassiveProcessing, ETA: now.Add(15 * time.Second), Remaining: 15 * time.Second,
		}},
	}
	a := newDetachedTestApp(t, base)
	made := newFakeDetachedWindows(a)
	a.setDetached(7, true)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.detachedWindowView(7)
	}, detachedCardWidth, 500)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("00:15") {
		t.Fatalf("detached card missing timer: %q", tt.Texts())
	}

	next := base
	next.Health = 70
	next.Stamina = 60
	next.Passive = slices.Clone(base.Passive)
	next.Passive[0].Remaining = 14 * time.Second
	snap := a.snap.Peek()
	snap.Now = now.Add(time.Second)
	snap.Accounts = []bitcraft.AccountView{next}
	nodes := tt.Stats().Made
	a.snap.Set(snap)
	a.accounts.Set(snap.Accounts)
	tt.Frame()
	if got := tt.Stats().Made; got != nodes {
		t.Fatalf("timer tick rebuilt %d detached card nodes", got-nodes)
	}
	for _, want := range []string{"70 / 100", "60 / 100", "00:14"} {
		if !tt.HasText(want) {
			t.Fatalf("updated detached card missing %q: %q", want, tt.Texts())
		}
	}
	if len(*made) != 1 {
		t.Fatalf("detached windows = %d, want 1", len(*made))
	}
}

func TestDetachedCardMenuSwitchesMode(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{EntityID: 7, Username: "Alice"})
	made := newFakeDetachedWindows(a)
	a.menuAccount = 7
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.menuView()
	}, 184, 180)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText(locales.DetachCard()) {
		t.Fatalf("overlay card menu = %q", tt.Texts())
	}
	if err := tt.Click(locales.DetachCard()); err != nil {
		t.Fatal(err)
	}
	if len(*made) != 1 || !a.detachedPeek(7) {
		t.Fatalf("menu did not detach Alice: made=%d detached=%v", len(*made), a.detachedPeek(7))
	}
	tt.Close()
	tt = ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.menuView()
	}, 184, 180)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText(locales.ReattachCard()) {
		t.Fatalf("detached card menu = %q", tt.Texts())
	}
	if err := tt.Click(locales.ReattachCard()); err != nil {
		t.Fatal(err)
	}
	if len(a.detachedWins) != 0 || a.detachedPeek(7) {
		t.Fatalf("menu did not return Alice: open=%d detached=%v", len(a.detachedWins), a.detachedPeek(7))
	}
}

func TestDetachedWindowInputOpensMenuAndEscReturns(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
		Stamina: 10, MaxStamina: 10,
	})
	made := newFakeDetachedWindows(a)
	a.setDetached(7, true)
	(*made)[0].onReady()
	var opens int
	var gotID uint64
	var gotAt ui.Point
	a.cardMenuOpenFn = func(id uint64, at ui.Point, parent *mygo.Window) {
		opens++
		gotID, gotAt = id, at
	}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.detachedWindowView(7)
	}, detachedCardWidth, 360)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	at := ui.Point{X: 40, Y: 20}
	tt.PressButton(at, 1, 1)
	tt.ReleaseButton(at, 1)
	if opens != 1 || gotID != 7 || gotAt != at {
		t.Fatalf("right-click menu = opens %d id %d at %+v", opens, gotID, gotAt)
	}
	tt.Key(0, ui.KeyEscape)
	if len(a.detachedWins) != 0 || a.detachedPeek(7) || !(*made)[0].closed {
		t.Fatalf("Escape did not return Alice: open=%d detached=%v closed=%v", len(a.detachedWins), a.detachedPeek(7), (*made)[0].closed)
	}
}

func TestDetachedOverlayMixedOfflineNotice(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	alice := bitcraft.AccountView{EntityID: 7, Username: "Alice", HasData: true, Online: false}
	bob := bitcraft.AccountView{EntityID: 8, Username: "Bob", HasData: true, Online: true}
	a := newDetachedTestApp(t, alice, bob)
	a.hideOffline.Set(true)
	made := newFakeDetachedWindows(a)
	a.setDetached(8, true)
	tt := ui.NewTester(func() {
		a.overlayView()
	}, overlayWidth, 600)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.SomeDetached()) {
		t.Fatalf("mixed detached overlay = %q", tt.Texts())
	}
	if tt.HasText(locales.AllOffline()) || tt.HasText(locales.AllDetached()) {
		t.Fatalf("mixed detached overlay used wrong notice: %q", tt.Texts())
	}

	bob.Online = false
	a.accounts.Set([]bitcraft.AccountView{alice, bob})
	snap := a.snap.Peek()
	snap.Accounts = []bitcraft.AccountView{alice, bob}
	a.snap.Set(snap)
	a.setDetached(8, false)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.AllOffline()) || tt.HasText(locales.SomeDetached()) {
		t.Fatalf("all-offline overlay = %q", tt.Texts())
	}
	if len(*made) != 1 || !(*made)[0].closed {
		t.Fatalf("reattach did not close window: made=%d", len(*made))
	}
}

func TestDetachedOverlayEmptyStateAndCardHit(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
		Stamina: 10, MaxStamina: 10,
	})
	made := newFakeDetachedWindows(a)
	tt := ui.NewTester(func() {
		a.overlayView()
	}, overlayWidth, 600)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	card, ok := a.cardEls[7]
	if !ok {
		t.Fatal("overlay card was not registered")
	}
	r := card.Bounds()
	if got := a.cardAtPoint(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}); got != 7 {
		t.Fatalf("cardAtPoint on card = %d, want 7", got)
	}
	if got := a.cardAtPoint(ui.Point{X: 1, Y: 1}); got != 0 {
		t.Fatalf("cardAtPoint on header = %d, want 0", got)
	}

	a.setDetached(7, true)
	if len(*made) != 1 {
		t.Fatal("detaching did not open a window")
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.AllDetached()) {
		t.Fatalf("all-detached overlay = %q", tt.Texts())
	}
	if tt.HasText(locales.AllOffline()) {
		t.Fatalf("all-detached overlay still says all offline: %q", tt.Texts())
	}

	a.setDetached(7, false)
	tt.Frame()
	tt.Frame()
	if tt.HasText(locales.AllDetached()) || !tt.HasText("Alice") {
		t.Fatalf("restored overlay = %q", tt.Texts())
	}
}

type fakeBuffTipWindow struct {
	opts     mygo.FlyoutOptions
	visible  bool
	closed   bool
	opacity  float64
	onClosed func()
}

func (f *fakeBuffTipWindow) IsVisible() bool                 { return f.visible }
func (f *fakeBuffTipWindow) Hide()                           { f.visible = false }
func (f *fakeBuffTipWindow) SetSize(width, height int)       {}
func (f *fakeBuffTipWindow) SetAnchor(anchor mygo.Rectangle) {}
func (f *fakeBuffTipWindow) SetOpacity(opacity float64)      { f.opacity = opacity }
func (f *fakeBuffTipWindow) ShowInactive()                   { f.visible = true }
func (f *fakeBuffTipWindow) Close() {
	if f.closed {
		return
	}
	f.closed = true
	f.visible = false
	if f.onClosed != nil {
		f.onClosed()
	}
}
func (f *fakeBuffTipWindow) OnClosed(fn func()) func() {
	f.onClosed = fn
	return func() { f.onClosed = nil }
}

func TestBuffTipRecreatesWhenParentWindowChanges(t *testing.T) {
	a := &App{buffTip: ui.NewSignalFunc(buffTip{}, nil)}
	var made []*fakeBuffTipWindow
	a.buffTipWindowFactory = func(opts mygo.FlyoutOptions) buffTipWindow {
		w := &fakeBuffTipWindow{opts: opts}
		made = append(made, w)
		return w
	}
	parentA := &mygo.Window{}
	parentB := &mygo.Window{}
	r := ui.Rect{X: 10, Y: 20, W: 32, H: 16}
	a.showBuffTip(7, parentA, []int{1}, "Haste", nil, r)
	if len(made) != 1 || made[0].opts.Parent != parentA || !made[0].visible {
		t.Fatalf("first tooltip = made %d visible %v parent %p", len(made), made[0].visible, made[0].opts.Parent)
	}
	a.showBuffTip(7, parentA, []int{1}, "Haste", nil, r)
	if len(made) != 1 || made[0].closed {
		t.Fatalf("same parent recreated the tooltip: made=%d closed=%v", len(made), made[0].closed)
	}
	a.showBuffTip(7, parentB, []int{1}, "Haste", nil, r)
	if len(made) != 2 || !made[0].closed || made[1].opts.Parent != parentB || !made[1].visible {
		t.Fatalf("new parent tooltip = made %d old closed %v new parent %p", len(made), made[0].closed, made[1].opts.Parent)
	}
}

func TestDetachedSettingsSwitch(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{EntityID: 7, Username: "Alice"})
	made := newFakeDetachedWindows(a)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.settingsAccountRow(settingsAccount{EntityID: 7, Username: "Alice"})
	}, 600, 500)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText(locales.DetachedWindow()) {
		t.Fatalf("account row missing detached switch: %q", tt.Texts())
	}
	var fr, sw [4]float64
	ok := false
	for _, n := range tt.AccessAll() {
		if n.Name == locales.WindowKeyLabel() && n.Bounds.W > 50 {
			fr, ok = [4]float64{float64(n.Bounds.X), float64(n.Bounds.Y), float64(n.Bounds.W), float64(n.Bounds.H)}, true
		}
		if n.Name == locales.DetachedWindow() && n.Bounds.W <= 40 {
			sw = [4]float64{float64(n.Bounds.X), float64(n.Bounds.Y), float64(n.Bounds.W), float64(n.Bounds.H)}
		}
	}
	if !ok || sw[2] == 0 {
		t.Fatalf("window key field %v or switch %v missing", ok, sw)
	}
	if sw[0] < fr[0]+fr[2] || sw[1]+sw[3]/2 < fr[1] || sw[1]+sw[3]/2 > fr[1]+fr[3] {
		t.Fatalf("switch %v is not to the right of the window key field %v", sw, fr)
	}
	if err := tt.Click(locales.DetachedWindow()); err != nil {
		t.Fatal(err)
	}
	if len(*made) != 1 || !a.detachedPeek(7) {
		t.Fatalf("switch did not detach Alice: made=%d detached=%v", len(*made), a.detachedPeek(7))
	}
	if tt.Focused(locales.WindowKeyLabel()) {
		t.Fatal("clicking the switch focused the window key field")
	}
	if err := tt.Click(locales.DetachedWindow()); err != nil {
		t.Fatal(err)
	}
	if len(a.detachedWins) != 0 || a.detachedPeek(7) {
		t.Fatalf("switch did not return Alice: open=%d detached=%v", len(a.detachedWins), a.detachedPeek(7))
	}
}
