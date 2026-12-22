package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func TestGroupPassiveCraftsByCity(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	crafts := []bitcraft.PassiveCraft{
		{RecipeID: 1, Name: "A", CityID: 20, City: "Alpha", Region: 12},
		{RecipeID: 2, Name: "B", CityID: 20, City: "Alpha", Region: 12},
		{RecipeID: 3, Name: "C", CityID: 10, City: "Beta", Region: 12},
		{RecipeID: 4, Name: "D", CityID: 0, Region: 18},
		{RecipeID: 5, Name: "E", CityID: 99, Region: 12},
	}
	groups := groupPassiveCrafts(crafts)
	if len(groups) != 4 {
		t.Fatalf("groups = %d, want 4", len(groups))
	}
	wantIDs := []uint64{20, 10, 0, 99}
	wantNames := []string{"Alpha (R12)", "Beta (R12)", "都市外 (R18)", "都市 99 (R12)"}
	for i, g := range groups {
		if g.id != wantIDs[i] || passiveCityName(g) != wantNames[i] {
			t.Fatalf("group %d = %+v (%q), want id %d name %q", i, g, passiveCityName(g), wantIDs[i], wantNames[i])
		}
	}
	if len(groups[0].items) != 2 {
		t.Fatalf("Alpha items = %d, want 2", len(groups[0].items))
	}
}

func TestPassiveSectionShowsCityGroupsAndPreviewLimit(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	v := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true,
		Passive: []bitcraft.PassiveCraft{
			{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 20, City: "Alpha", Region: 12},
			{RecipeID: 2, Name: "Bread", Building: "Oven", CityID: 20, City: "Alpha", Region: 12},
			{RecipeID: 3, Name: "Plank", Building: "Mill", CityID: 10, City: "Beta", Region: 12},
		},
	}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			a.passiveSection(v)
		})
	}, 360, 300)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	if !tt.HasText(locales.PassiveLabel()) || !tt.HasText(locales.PassiveListOpen()) {
		t.Fatalf("passive header or list button missing: %q", texts)
	}
	if !tt.HasText("Alpha (R12) ·") || !tt.HasText("Cloth") || !tt.HasText("Bread") || !tt.HasText("Loom") {
		t.Fatalf("first city group missing: %q", texts)
	}
	if tt.HasText("Beta (R12) ·") || tt.HasText("Plank") {
		t.Fatalf("preview showed more than two crafts: %q", texts)
	}
	if !tt.HasText(locales.MoreItems(1)) {
		t.Fatalf("more-items hint missing: %q", texts)
	}
	if indexOf(texts, "Bread") > indexOf(texts, "Oven") ||
		indexOf(texts, "Oven") > indexOf(texts, "Cloth") ||
		indexOf(texts, "Cloth") > indexOf(texts, "Loom") {
		t.Fatalf("card rows are not in merged status/name order: %q", texts)
	}
}

func TestPassiveCardMergesStatuses(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	v := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true,
		Passive: []bitcraft.PassiveCraft{
			{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Status: bitcraft.PassiveProcessing, Remaining: 90_000_000_000, Count: 1},
			{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Status: bitcraft.PassiveComplete, Count: 1},
			{RecipeID: 2, Name: "Bread", Building: "Oven", CityID: 10, City: "Beta", Region: 12},
			{RecipeID: 3, Name: "Plank", Building: "Mill", CityID: 30, City: "Gamma", Region: 12},
		},
	}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			a.passiveSection(v)
		})
	}, 360, 300)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	cloth := 0
	alpha := 0
	for _, text := range texts {
		if text == "Cloth" {
			cloth++
		}
		if text == "Alpha (R12) ·" {
			alpha++
		}
	}
	if cloth != 1 || alpha != 1 || !tt.HasText("×2") || !tt.HasText(shortDuration(90*time.Second)) {
		t.Fatalf("card merged Cloth row wrong: cloth=%d alpha=%d texts=%q", cloth, alpha, texts)
	}
	if !tt.HasText("Bread") || tt.HasText("Plank") || !tt.HasText(locales.MoreItems(1)) {
		t.Fatalf("card preview limit changed: %q", texts)
	}
}

func TestPassiveCardPreviewOrderAfterMerge(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	v := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true,
		Passive: []bitcraft.PassiveCraft{
			{RecipeID: 1, Name: "Mixed", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Count: 1},
			{RecipeID: 2, Name: "Second", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Count: 1},
			{RecipeID: 3, Name: "Third", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Count: 1},
			{RecipeID: 1, Name: "Mixed", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Status: bitcraft.PassiveProcessing, Remaining: 90_000_000_000, Count: 1},
		},
	}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			a.passiveSection(v)
		})
	}, 360, 300)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	if !tt.HasText("Second") || !tt.HasText("Third") || tt.HasText("Mixed") {
		t.Fatalf("card preview order changed after status merge: %q", texts)
	}
	if !tt.HasText(locales.MoreItems(1)) {
		t.Fatalf("card preview count changed: %q", texts)
	}
}

func TestPassiveWindowSplitsStatuses(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newPassiveTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice",
		Passive: []bitcraft.PassiveCraft{
			{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Status: bitcraft.PassiveProcessing, Remaining: 90_000_000_000},
			{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Status: bitcraft.PassiveComplete, Count: 1},
		},
	})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.passiveWindowView(7)
	}, passiveWindowWidth, passiveWindowDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	cloth := 0
	for _, text := range texts {
		if text == "Cloth" {
			cloth++
		}
	}
	if cloth != 2 || !tt.HasText(shortDuration(90*time.Second)) || !tt.HasText(locales.Ready()) {
		t.Fatalf("list did not split Cloth statuses: cloth=%d texts=%q", cloth, texts)
	}
	if !tt.HasText(locales.PassiveCount(2)) {
		t.Fatalf("list count did not include both status rows: %q", texts)
	}
}

func newPassiveTestApp(t *testing.T, views ...bitcraft.AccountView) *App {
	t.Helper()
	a := newSettingsTestApp(t)
	a.historyOpacity = ui.NewSignal(0.8)
	a.locale = ui.NewSignal("ja")
	a.alwaysOnTop = ui.NewSignal(false)
	a.locked = ui.NewSignal(false)
	a.accounts = ui.NewSignalFunc(views, nil)
	a.passiveWins = map[uint64]*passiveWindowState{}
	return a
}

func TestPassiveWindowShowsAllCraftsByCityAndEmptyState(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newPassiveTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice",
		Passive: []bitcraft.PassiveCraft{
			{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 20, City: "Alpha", Region: 12, Status: bitcraft.PassiveProcessing, Remaining: 90_000_000_000},
			{RecipeID: 2, Name: "Bread", Building: "Oven", CityID: 20, City: "Alpha", Region: 12, Count: 2},
			{RecipeID: 3, Name: "Plank", Building: "Mill", CityID: 10, City: "Beta", Region: 12, Status: bitcraft.PassiveComplete},
			{RecipeID: 4, Name: "Rope", Building: "Loom", CityID: 0, Region: 18},
		},
	})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.passiveWindowView(7)
	}, passiveWindowWidth, passiveWindowDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	for _, want := range []string{locales.PassiveTitle(), "Alice", locales.PassiveCount(4), "Alpha (R12)", "Beta (R12)", "都市外 (R18)", "Cloth", "Bread", "Plank", "Rope"} {
		if !tt.HasText(want) {
			t.Fatalf("passive window missing %q: %q", want, texts)
		}
	}
	if indexOf(texts, "Alpha (R12)") > indexOf(texts, "Cloth") ||
		indexOf(texts, "Cloth") > indexOf(texts, "Bread") ||
		indexOf(texts, "Bread") > indexOf(texts, "Beta (R12)") ||
		indexOf(texts, "Beta (R12)") > indexOf(texts, "Plank") ||
		indexOf(texts, "Plank") > indexOf(texts, "都市外 (R18)") ||
		indexOf(texts, "都市外 (R18)") > indexOf(texts, "Rope") {
		t.Fatalf("cities or crafts out of order: %q", texts)
	}
	if _, ok := tt.Find(locales.NotifyHistoryResize()); !ok {
		t.Fatalf("resize knob missing: %q", texts)
	}
	if _, ok := tt.Find(locales.NotifyHistoryClose()); !ok {
		t.Fatalf("close button missing: %q", texts)
	}

	lang = "en"
	a.locale.Set("en")
	tt.SetLocale("en")
	tt.Frame()
	texts = tt.Texts()
	if !tt.HasText("Passive crafts") || !tt.HasText("4 crafts") || !tt.HasText("Outside city (R18)") {
		t.Fatalf("English passive window missing text: %q", texts)
	}

	a.locked.Set(true)
	tt.Frame()
	if _, ok := tt.Find(locales.NotifyHistoryResize()); ok {
		t.Fatal("resize knob stayed visible while locked")
	}
	if _, ok := tt.Find(locales.NotifyHistoryClose()); ok {
		t.Fatal("close button stayed visible while locked")
	}
	if _, ok := tt.Find(locales.TooltipUnlock()); !ok {
		t.Fatalf("unlock button missing while locked: %q", tt.Texts())
	}

	a.locked.Set(false)
	a.accounts.Set([]bitcraft.AccountView{{EntityID: 7, Username: "Alice"}})
	tt.Frame()
	if !tt.HasText(locales.PassiveEmpty()) || !tt.HasText("0 crafts") {
		t.Fatalf("empty passive window = %q", tt.Texts())
	}
}

type fakePassiveWindow struct {
	opts     mygo.WindowOptions
	height   int
	width    int
	shown    int
	focused  int
	closed   bool
	onClosed func()
	title    string
	regions  []mygo.Rectangle
	alwaysOn bool
}

func (f *fakePassiveWindow) Show()  { f.shown++ }
func (f *fakePassiveWindow) Focus() { f.focused++ }
func (f *fakePassiveWindow) Close() {
	if f.closed {
		return
	}
	f.closed = true
	if f.onClosed != nil {
		f.onClosed()
	}
}
func (f *fakePassiveWindow) Bounds() mygo.Rectangle {
	return mygo.Rectangle{Width: f.width, Height: f.height}
}
func (f *fakePassiveWindow) SetSize(width, height int) {
	f.width, f.height = width, height
}
func (f *fakePassiveWindow) SetTitle(title string) { f.title = title }
func (f *fakePassiveWindow) SetInputRegion(regions []mygo.Rectangle) {
	f.regions = regions
}
func (f *fakePassiveWindow) SetAlwaysOnTop(v bool) { f.alwaysOn = v }
func (f *fakePassiveWindow) OnClosed(fn func()) func() {
	f.onClosed = fn
	return func() { f.onClosed = nil }
}

func newFakePassiveWindows(a *App) *[]*fakePassiveWindow {
	a.passiveWorkAreaFn = func() mygo.Rectangle {
		return mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 720}
	}
	var made []*fakePassiveWindow
	a.passiveWindowFactory = func(opts mygo.WindowOptions) passiveWindowHandle {
		w := &fakePassiveWindow{opts: opts, width: opts.Width, height: opts.Height}
		made = append(made, w)
		return w
	}
	return &made
}

func TestPassiveWindowsTrackOnePerAccount(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newPassiveTestApp(t,
		bitcraft.AccountView{EntityID: 7, Username: "Alice"},
		bitcraft.AccountView{EntityID: 8, Username: "Bob"},
	)
	made := newFakePassiveWindows(a)

	a.openPassiveWindow(7)
	a.openPassiveWindow(8)
	if len(*made) != 2 || len(a.passiveWins) != 2 {
		t.Fatalf("after two accounts: made=%d open=%d, want 2 and 2", len(*made), len(a.passiveWins))
	}
	alice, bob := (*made)[0], (*made)[1]
	if alice.opts.StateKey == bob.opts.StateKey || alice.opts.Title == bob.opts.Title {
		t.Fatalf("account windows share identity: alice=%+v bob=%+v", alice.opts, bob.opts)
	}
	if alice.opts.Position != nil || bob.opts.Position == nil {
		t.Fatalf("cascade positions = alice %v, bob %v", alice.opts.Position, bob.opts.Position)
	}
	if alice.shown != 1 || alice.focused != 1 || bob.shown != 1 || bob.focused != 1 {
		t.Fatalf("first open show/focus = alice %d/%d bob %d/%d", alice.shown, alice.focused, bob.shown, bob.focused)
	}

	a.openPassiveWindow(7)
	if len(*made) != 2 || alice.shown != 2 || alice.focused != 2 {
		t.Fatalf("reopening an account made a new window: made=%d shown=%d focused=%d", len(*made), alice.shown, alice.focused)
	}

	a.resizePassiveWindow(7, 10)
	if alice.height != passiveWindowMinHeight || alice.width != passiveWindowWidth {
		t.Fatalf("clamped resize = %dx%d", alice.width, alice.height)
	}
	a.setPassiveWindowsAlwaysOnTop(true)
	if !alice.alwaysOn || !bob.alwaysOn {
		t.Fatal("always-on-top did not reach every passive window")
	}
	a.applyLock(true)
	for i, w := range []*fakePassiveWindow{alice, bob} {
		if len(w.regions) != 1 || w.regions[0].X != passiveWindowWidth-46 {
			t.Fatalf("window %d locked input region = %+v", i, w.regions)
		}
	}
	lang = "en"
	a.updatePassiveWindowTitles()
	if alice.title == "" || bob.title == "" || alice.title == bob.title {
		t.Fatalf("updated titles = %q, %q", alice.title, bob.title)
	}

	a.closePassiveWindow(7)
	if len(a.passiveWins) != 1 || !alice.closed || bob.closed {
		t.Fatalf("closing Alice: open=%d alice=%v bob=%v", len(a.passiveWins), alice.closed, bob.closed)
	}
	a.openPassiveWindow(7)
	if len(*made) != 3 || len(a.passiveWins) != 2 || (*made)[2].closed || (*made)[2].opts.Position != nil {
		t.Fatalf("reopened Alice window = made=%d open=%d", len(*made), len(a.passiveWins))
	}

	a.deleteAccountSettings(8)
	if len(a.passiveWins) != 1 || !bob.closed || (*made)[2].closed {
		t.Fatalf("deleting Bob: open=%d bob=%v alice=%v", len(a.passiveWins), bob.closed, (*made)[2].closed)
	}
}

func TestPassiveWindowClosesWhenPassiveHidden(t *testing.T) {
	a := newPassiveTestApp(t,
		bitcraft.AccountView{EntityID: 7, Username: "Alice"},
		bitcraft.AccountView{EntityID: 8, Username: "Bob"},
	)
	made := newFakePassiveWindows(a)
	a.openPassiveWindow(7)
	a.openPassiveWindow(8)

	st := a.accountSignalsFor(8)
	st.custom.Set(true)
	st.showPassive.Set(false)
	a.applyAccountSettings(8, st)
	if len(a.passiveWins) != 1 || (*made)[0].closed || !(*made)[1].closed {
		t.Fatalf("hiding Bob's passive crafts: open=%d alice=%v bob=%v", len(a.passiveWins), (*made)[0].closed, (*made)[1].closed)
	}
}

func TestPassiveWindowsCloseWhenGlobalPassiveOff(t *testing.T) {
	a := newPassiveTestApp(t,
		bitcraft.AccountView{EntityID: 7, Username: "Alice"},
		bitcraft.AccountView{EntityID: 8, Username: "Bob"},
	)
	a.opacity = ui.NewSignal(1.0)
	a.historyBottomUp = ui.NewSignal(false)
	a.historyOpenOnStart = ui.NewSignal(false)
	a.hideOffline = ui.NewSignal(false)
	a.showPing = ui.NewSignal(false)
	a.gameLocale = ui.NewSignal("en")
	a.notifyFocus = ui.NewSignal(false)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{}, nil)
	made := newFakePassiveWindows(a)
	st := a.accountSignalsFor(8)
	st.custom.Set(true)
	st.showPassive.Set(true)
	a.openPassiveWindow(7)
	a.openPassiveWindow(8)

	a.applyPrefs(prefs{showPassive: false}, prefs{showPassive: true})
	if len(a.passiveWins) != 1 || !(*made)[0].closed || (*made)[1].closed {
		t.Fatalf("global passive off: open=%d alice=%v bob=%v", len(a.passiveWins), (*made)[0].closed, (*made)[1].closed)
	}
}

func TestPassiveWindowHelpers(t *testing.T) {
	if got := clampPassiveWindowHeight(10); got != passiveWindowMinHeight {
		t.Fatalf("clamped low height = %d", got)
	}
	if got := clampPassiveWindowHeight(10_000); got != passiveWindowMaxHeight {
		t.Fatalf("clamped high height = %d", got)
	}
	if passiveWindowStateKey(1) == passiveWindowStateKey(2) {
		t.Fatal("two accounts share a window state key")
	}
	a := newPassiveTestApp(t, bitcraft.AccountView{EntityID: 7, Username: "Alice"})
	a.passiveWins = map[uint64]*passiveWindowState{
		1: {slot: 0},
		2: {slot: 2},
	}
	if got := a.nextPassiveSlot(); got != 1 {
		t.Fatalf("next passive slot = %d, want 1", got)
	}
	if v, ok := a.passiveWindowAccount(7); !ok || v.Username != "Alice" {
		t.Fatalf("passive window account = %+v, %v", v, ok)
	}
	// Hiding offline cards from the overlay does not hide them from an open
	// passive window, since it reads the full account list.
	a.visible.Set(nil)
	if _, ok := a.passiveWindowAccount(7); !ok {
		t.Fatal("passive window lost an account hidden from the overlay")
	}
}
