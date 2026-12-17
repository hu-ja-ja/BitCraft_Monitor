package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func TestRefreshFetchClearsHealthAlertsOnlyWithoutHealth(t *testing.T) {
	newApp := func(showHealth, notifyHealth bool) *App {
		a := &App{
			showHealth:      ui.NewSignal(showHealth),
			notifyHealth:    ui.NewSignal(notifyHealth),
			showCurrent:     ui.NewSignal(true),
			notifyActive:    ui.NewSignal(true),
			showPassive:     ui.NewSignal(true),
			notifyPassive:   ui.NewSignal(true),
			showPlaceables:  ui.NewSignal(true),
			notifyPlaceable: ui.NewSignal(true),
			healthAlerted:   map[uint64]bool{7: true},
		}
		return a
	}
	a := newApp(false, true)
	a.refreshFetch()
	if !a.healthAlerted[7] {
		t.Fatal("health alert cleared while health notifications still need health_state")
	}
	a = newApp(false, false)
	a.refreshFetch()
	if len(a.healthAlerted) != 0 {
		t.Fatalf("health alerts = %v, want cleared when health fetch stops", a.healthAlerted)
	}
	a = newApp(false, false)
	a.accountPrefs = map[uint64]*accountSignals{
		7: newAccountSignals(true, AccountSettings{Notifications: AccountNotificationPrefs{Health: true}}),
	}
	a.refreshFetch()
	if !a.healthAlerted[7] {
		t.Fatal("health alert cleared while a custom account still notifies health")
	}
}

func newSettingsTestApp(t *testing.T) *App {
	t.Helper()
	return &App{
		cfg:                 loadSettings(filepath.Join(t.TempDir(), "config.json"), testLogger()),
		accountPrefs:        map[uint64]*accountSignals{},
		visible:             ui.NewSignalFunc([]bitcraft.AccountView(nil), nil),
		showHealth:          ui.NewSignal(true),
		showCurrent:         ui.NewSignal(true),
		showPassive:         ui.NewSignal(true),
		showPlaceables:      ui.NewSignal(true),
		showNotifyBadges:    ui.NewSignal(true),
		notifyStamina:       ui.NewSignal(true),
		notifyStaminaMinUse: ui.NewSignal(0.0),
		notifyHealth:        ui.NewSignal(true),
		notifyHealthMinLoss: ui.NewSignal(1.0),
		notifyPassive:       ui.NewSignal(true),
		notifyPlaceable:     ui.NewSignal(true),
		notifyActive:        ui.NewSignal(true),
		notifyTravel:        ui.NewSignal(true),
		recentNotify:        map[uint64][]recentNotify{},
	}
}

func TestAccountSettingsPanelPersists(t *testing.T) {
	a := newSettingsTestApp(t)
	a.windowKeys = map[uint64]*ui.Signal[string]{}
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	v := settingsAccount{EntityID: 42, Username: "Alice", Region: 1}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.settingsAccountRow(v)
	}, 600, 900)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	st := a.accountSignalsFor(42)
	st.open.Set(true)
	tt.Frame()
	if !tt.HasText("通知と表示") || !tt.HasText("このアカウントの個別設定を使う") {
		t.Fatalf("panel not shown: %q", tt.Texts())
	}
	st.custom.Set(true)
	tt.Frame()
	if _, ok := a.cfg.Get().AccountPrefs[42]; !ok {
		t.Fatal("enabling custom settings did not save")
	}
	if !tt.HasText("HP減少") || !tt.HasText("HPを表示") {
		t.Fatalf("custom controls not shown: %q", tt.Texts())
	}
	st.showHealth.Set(false)
	st.notifyHealthMin.Set(25)
	tt.Frame()
	saved, ok := a.cfg.Get().AccountPrefs[42]
	if !ok || saved.Display.Health || saved.Notifications.HealthMinLoss != 25 {
		t.Fatalf("saved account settings = %+v, ok = %v", saved, ok)
	}
	st.custom.Set(false)
	tt.Frame()
	if _, ok := a.cfg.Get().AccountPrefs[42]; ok {
		t.Fatal("disabling custom settings kept the saved override")
	}
}

func TestAccountSettingsApplyAndResolve(t *testing.T) {
	a := newSettingsTestApp(t)
	st := a.accountSignalsFor(42)
	if got := a.accountDisplayPeek(42); got != (AccountDisplayPrefs{true, true, true, true, true}) {
		t.Fatalf("global display = %+v", got)
	}
	a.showHealth.Set(false)
	a.syncInheritedAccountSettings()
	if a.accountDisplayPeek(42).Health {
		t.Fatal("inheriting account ignored global health off")
	}

	st.custom.Set(true)
	st.showHealth.Set(true)
	st.notifyHealth.Set(false)
	st.notifyHealthMin.Set(33)
	a.applyAccountSettings(42, st)
	saved, ok := a.cfg.Get().AccountPrefs[42]
	if !ok || !saved.Display.Health || saved.Notifications.Health || saved.Notifications.HealthMinLoss != 33 {
		t.Fatalf("saved account settings = %+v, ok = %v", saved, ok)
	}
	if !a.accountDisplayPeek(42).Health || a.accountDisplayPeek(7).Health {
		t.Fatal("custom account did not keep its own health display")
	}
	cfg := a.cfg.Get()
	if !cfg.accountNotificationPrefs(7).Health || cfg.accountNotificationPrefs(42).Health {
		t.Fatal("notification preferences did not resolve per account")
	}

	st.custom.Set(false)
	st.load(a.globalAccountSettingsPeek())
	a.applyAccountSettings(42, st)
	if _, ok := a.cfg.Get().AccountPrefs[42]; ok {
		t.Fatal("disabling custom settings kept the saved override")
	}
	if a.accountDisplayPeek(42).Health {
		t.Fatal("account did not return to global settings")
	}
}

func TestNotifyBadgesOrder(t *testing.T) {
	a := &App{recentNotify: map[uint64][]recentNotify{}, badgeOn: map[uint64]bool{7: true}}
	now := time.Now()
	a.rememberNotify(7, notifyStamina, now)
	a.rememberNotify(7, notifyPassive, now.Add(time.Second))
	got := a.notifyBadgesFor(7, now.Add(2*time.Second))
	if len(got) != 2 || got[0].kind != notifyPassive || got[1].kind != notifyStamina {
		t.Fatalf("badges = %+v, want newest passive first", got)
	}
	// The same kind moves to the front and refreshes its deadline.
	a.rememberNotify(7, notifyStamina, now.Add(3*time.Second))
	got = a.notifyBadgesFor(7, now.Add(4*time.Second))
	if len(got) != 2 || got[0].kind != notifyStamina || got[1].kind != notifyPassive {
		t.Fatalf("refresh = %+v, want stamina first", got)
	}
	if got[0].until != now.Add(3*time.Second).Add(notifyBadgeDuration) {
		t.Fatalf("refreshed until = %v", got[0].until)
	}
	// The passive badge expired at now+21s; the refreshed stamina stays.
	got = a.notifyBadgesFor(7, now.Add(21*time.Second))
	if len(got) != 1 || got[0].kind != notifyStamina {
		t.Fatalf("after expiry = %+v, want only stamina", got)
	}
	a.rememberNotify(0, notifyTravel, now)
	if got := a.notifyBadgesFor(0, now); len(got) != 0 {
		t.Fatalf("account 0 badges = %+v, want none", got)
	}
}

func TestAccountCardNotifyBadge(t *testing.T) {
	a := &App{
		cfg:                 loadSettings(filepath.Join(t.TempDir(), "config.json"), testLogger()),
		accountPrefs:        map[uint64]*accountSignals{},
		opacity:             ui.NewSignal(1.0),
		notifyTick:          ui.NewSignal(0),
		showHealth:          ui.NewSignal(true),
		showCurrent:         ui.NewSignal(true),
		showPassive:         ui.NewSignal(true),
		showPlaceables:      ui.NewSignal(true),
		showNotifyBadges:    ui.NewSignal(true),
		notifyStamina:       ui.NewSignal(true),
		notifyStaminaMinUse: ui.NewSignal(0.0),
		notifyHealth:        ui.NewSignal(true),
		notifyHealthMinLoss: ui.NewSignal(1.0),
		notifyPassive:       ui.NewSignal(true),
		notifyPlaceable:     ui.NewSignal(true),
		notifyActive:        ui.NewSignal(true),
		notifyTravel:        ui.NewSignal(true),
		cardEls:             map[uint64]ui.Element{},
		recentNotify:        map[uint64][]recentNotify{},
		badgeOn:             map[uint64]bool{7: true},
	}
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	v := bitcraft.AccountView{EntityID: 7, Username: "Alice"}
	now := time.Now()
	a.rememberNotify(7, notifyStamina, now)

	tt := ui.NewTester(func() { a.accountCard(v) }, 400, 200)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText("スタミナ回復") {
		t.Fatalf("ja: %q", tt.Texts())
	}
	lang = "en"
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Stamina full") {
		t.Fatalf("en: %q", tt.Texts())
	}
	lang = "ja"
	tt.SetLocale("ja")

	a.rememberNotify(7, notifyHealth, now)
	a.notifyTick.Set(1)
	tt.Frame()
	texts := tt.Texts()
	healthIdx, staminaIdx := indexOf(texts, "HP減少"), indexOf(texts, "スタミナ回復")
	if healthIdx < 0 || staminaIdx < 0 || healthIdx > staminaIdx {
		t.Fatalf("newest first: %q", texts)
	}
	// Refreshing the older kind brings it back to the front.
	a.rememberNotify(7, notifyStamina, now.Add(time.Second))
	a.notifyTick.Set(2)
	tt.Frame()
	texts = tt.Texts()
	healthIdx, staminaIdx = indexOf(texts, "HP減少"), indexOf(texts, "スタミナ回復")
	if healthIdx < 0 || staminaIdx < 0 || staminaIdx > healthIdx {
		t.Fatalf("refreshed first: %q", texts)
	}
	a.rememberNotify(7, notifyHealth, now.Add(-notifyBadgeDuration))
	a.notifyTick.Set(3)
	tt.Frame()
	if tt.HasText("HP減少") {
		t.Fatalf("expired: %q", tt.Texts())
	}
	a.showNotifyBadges.Set(false)
	tt.Frame()
	if tt.HasText("スタミナ回復") {
		t.Fatalf("disabled: %q", tt.Texts())
	}
}

func indexOf(list []string, want string) int {
	for i, s := range list {
		if s == want {
			return i
		}
	}
	return -1
}

func TestNotifyRemaining(t *testing.T) {
	now := time.Now()
	until := now.Add(notifyBadgeDuration)
	for _, tc := range []struct {
		at   time.Duration
		want float32
	}{
		{0, 1},
		{notifyBadgeDuration / 2, 0.5},
		{notifyBadgeDuration, 0},
	} {
		if got := notifyRemaining(until, now.Add(tc.at)); got != tc.want {
			t.Errorf("remaining at %v = %v, want %v", tc.at, got, tc.want)
		}
	}
}

func TestBadgeTickDue(t *testing.T) {
	a := &App{recentNotify: map[uint64][]recentNotify{}, badgeOn: map[uint64]bool{7: true}}
	now := time.Now()
	if a.badgeTickDue(now) {
		t.Fatal("tick due with no badges")
	}
	a.rememberNotify(7, notifyStamina, now)
	a.rememberNotify(7, notifyPassive, now.Add(time.Second))
	if !a.badgeTickDue(now.Add(20 * time.Second)) {
		t.Fatal("tick not due while badge is active")
	}
	got := a.notifyBadgesFor(7, now.Add(20*time.Second))
	if len(got) != 1 || got[0].kind != notifyPassive {
		t.Fatalf("after dropping expired = %+v, want passive", got)
	}
	if !a.badgeTickDue(now.Add(21*time.Second)) || len(a.recentNotify) != 0 {
		t.Fatal("tick not due to hide expired badge")
	}
	if a.badgeTickDue(now.Add(22 * time.Second)) {
		t.Fatal("tick due after badges expired")
	}
}
func TestBadgeAccounts(t *testing.T) {
	a := &App{recentNotify: map[uint64][]recentNotify{}}
	now := time.Now()
	a.setBadgeAccounts(map[uint64]bool{7: true})
	a.rememberNotify(7, notifyStamina, now)
	if len(a.recentNotify) != 1 || !a.hasNotifyBadges(7, now) {
		t.Fatal("badge not recorded for an account with badges on")
	}
	a.rememberNotify(8, notifyStamina, now)
	if len(a.recentNotify[8]) != 0 {
		t.Fatal("badge recorded for an account with badges off")
	}
	a.setBadgeAccounts(map[uint64]bool{})
	if len(a.recentNotify) != 0 || a.hasNotifyBadges(7, now) {
		t.Fatal("turning badges off did not drop stored badges")
	}
	a.rememberNotify(7, notifyPassive, now)
	if len(a.recentNotify) != 0 {
		t.Fatal("badge recorded while badges were off")
	}
}

func TestNotifyBadgesFollowPerAccountSetting(t *testing.T) {
	a := newSettingsTestApp(t)
	a.accountSignalsFor(7)
	st := a.accountSignalsFor(42)
	st.custom.Set(true)
	a.applyAccountSettings(42, st)
	now := time.Now()
	a.rememberNotify(42, notifyStamina, now)
	if len(a.notifyBadgesFor(42, now)) != 1 {
		t.Fatal("badge not recorded while the account shows badges")
	}
	st.showNotifyBadges.Set(false)
	a.applyAccountSettings(42, st)
	if len(a.notifyBadgesFor(42, now)) != 0 {
		t.Fatal("turning account badges off did not drop stored badges")
	}
	a.rememberNotify(42, notifyHealth, now)
	if len(a.recentNotify[42]) != 0 {
		t.Fatal("badge recorded while the account hides badges")
	}
	a.rememberNotify(7, notifyStamina, now)
	if len(a.notifyBadgesFor(7, now)) != 1 {
		t.Fatal("other account stopped recording badges")
	}
	st.showNotifyBadges.Set(true)
	a.applyAccountSettings(42, st)
	if len(a.notifyBadgesFor(42, now)) != 0 {
		t.Fatal("old badge came back after turning account badges on")
	}
}

func TestTravelDue(t *testing.T) {
	now := time.Now()
	account := func(travel *bitcraft.Travel) bitcraft.AccountView {
		return bitcraft.AccountView{EntityID: 7, Connected: true, HasData: true, Online: true, Travel: travel}
	}
	ended := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)})
	stopped := account(nil)

	pending := map[uint64]time.Time{}
	if due := travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending); len(due) != 0 {
		t.Fatalf("due at once = %v", due)
	}
	if _, ok := pending[7]; !ok {
		t.Fatal("pending not queued")
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(time.Second), pending); len(due) != 0 {
		t.Fatalf("due inside grace = %v", due)
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(3*time.Second), pending); len(due) != 1 || due[0] != 7 {
		t.Fatalf("due after grace = %v", due)
	}

	// A new leg inside the grace cancels the pending notification.
	pending = map[uint64]time.Time{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending)
	walking := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)})
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{walking}, now.Add(time.Second), pending)
	if len(pending) != 0 {
		t.Fatalf("pending after resume = %v", pending)
	}

	// A walk that ends early (mount, dismount, cancel) is not an arrival.
	pending = map[uint64]time.Time{}
	early := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)})
	if due := travelDue([]bitcraft.AccountView{early}, []bitcraft.AccountView{stopped}, now, pending); len(due) != 0 || len(pending) != 0 {
		t.Fatalf("early stop = %v, pending = %v", due, pending)
	}

	// Going offline cancels the pending notification.
	pending = map[uint64]time.Time{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending)
	offline := stopped
	offline.Online = false
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{offline}, now.Add(time.Second), pending)
	if len(pending) != 0 {
		t.Fatalf("pending after offline = %v", pending)
	}
}

func TestStaminaNotifyDue(t *testing.T) {
	cases := []struct {
		used, max, minUse float64
		want              bool
	}{
		{1, 350, 0, true},
		{69.9, 350, 20, false},
		{70, 350, 20, true},
		{71, 350, 20, true},
		{349, 350, 100, false},
		{350, 350, 100, true},
	}
	for _, tc := range cases {
		if got := staminaNotifyDue(tc.used, tc.max, tc.minUse); got != tc.want {
			t.Errorf("staminaNotifyDue(%v, %v, %v) = %v, want %v", tc.used, tc.max, tc.minUse, got, tc.want)
		}
	}
}

func TestHealthAlertDue(t *testing.T) {
	fresh := func() *App { return &App{healthAlerted: map[uint64]bool{}} }
	change := func(before, after, max float64) bitcraft.Event {
		return bitcraft.Event{Kind: bitcraft.EventHealthChanged, AccountID: 7, Value: after, Max: max, Loss: before - after}
	}
	a := fresh()
	if a.healthAlertDue(change(150, 149, 150), true, 1) {
		t.Fatal("0.67% drop notified at 1%")
	}
	if !a.healthAlertDue(change(149, 148, 150), true, 1) {
		t.Fatal("drop past 1% line not notified")
	}
	if a.healthAlertDue(change(148, 100, 150), true, 1) {
		t.Fatal("drop after alert notified before full heal")
	}
	if a.healthAlertDue(change(100, 140, 150), true, 1) {
		t.Fatal("partial heal notified")
	}
	if a.healthAlertDue(change(140, 120, 150), true, 1) {
		t.Fatal("drop after partial heal notified")
	}
	if a.healthAlertDue(change(120, 150, 150), true, 1) {
		t.Fatal("full heal notified")
	}
	if !a.healthAlertDue(change(150, 135, 150), true, 1) {
		t.Fatal("drop after full heal not notified")
	}
	// A drop from full re-arms even when the full state came from a snapshot.
	if !a.healthAlertDue(change(150, 135, 150), true, 1) {
		t.Fatal("drop from full after reconnect not notified")
	}

	b := fresh()
	if b.healthAlertDue(change(150, 100, 150), false, 1) {
		t.Fatal("disabled notified")
	}
	if !b.healthAlertDue(change(100, 99, 150), true, 1) {
		t.Fatal("drop after enabling not notified")
	}

	c := fresh()
	if c.healthAlertDue(change(100, 95, 100), true, 10) {
		t.Fatal("5% drop notified at 10%")
	}
	if !c.healthAlertDue(change(95, 90, 100), true, 10) {
		t.Fatal("10% drop not notified")
	}
	if c.healthAlertDue(change(90, 80, 100), true, 10) {
		t.Fatal("drop after alert notified")
	}

	if fresh().healthAlertDue(change(100, 90, 0), true, 1) {
		t.Fatal("unknown max notified")
	}
}

func TestTravelEnded(t *testing.T) {
	now := time.Now()
	if travelEnded(nil, now) {
		t.Error("nil travel ended")
	}
	if travelEnded(&bitcraft.Travel{Walking: true, EndsAt: now.Add(time.Second)}, now) {
		t.Error("walking leg ended early")
	}
	if !travelEnded(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)}, now) {
		t.Error("finished leg not detected")
	}
	if travelEnded(&bitcraft.Travel{Walking: false, EndsAt: now.Add(-time.Second)}, now) {
		t.Error("stopped travel ended")
	}
}

func TestDesiredOverlayHeight(t *testing.T) {
	display := func(health, passive, placeables bool) func(bitcraft.AccountView) AccountDisplayPrefs {
		return func(bitcraft.AccountView) AccountDisplayPrefs {
			return AccountDisplayPrefs{Health: health, Current: true, Passive: passive, Placeables: placeables, NotifyBadges: true}
		}
	}
	loaded := bitcraft.AccountView{HasData: true}
	connecting := bitcraft.AccountView{}
	cases := []struct {
		name   string
		accs   []bitcraft.AccountView
		health bool
		footer bool
		want   int
	}{
		{"empty", nil, true, true, 200},
		{"connecting card", []bitcraft.AccountView{connecting}, true, true, 142},
		{"connecting card without health", []bitcraft.AccountView{connecting}, false, true, 142},
		{"loaded card", []bitcraft.AccountView{loaded}, true, true, 212},
		{"loaded card without health", []bitcraft.AccountView{loaded}, false, true, 201},
		{"connecting and loaded", []bitcraft.AccountView{connecting, loaded}, true, true, 274},
		{"empty without footer", nil, true, false, 162},
		{"connecting card without footer", []bitcraft.AccountView{connecting}, true, false, 104},
		{"loaded card without footer", []bitcraft.AccountView{loaded}, true, false, 174},
	}
	for _, tc := range cases {
		if got := desiredOverlayHeight(tc.accs, display(tc.health, true, true), tc.footer); got != tc.want {
			t.Errorf("%s: desiredOverlayHeight = %d, want %d", tc.name, got, tc.want)
		}
	}
	many := make([]bitcraft.AccountView, 20)
	for i := range many {
		many[i] = connecting
	}
	if got := desiredOverlayHeight(many, display(true, true, true), true); got != 80+62*len(many) {
		t.Errorf("many cards: desiredOverlayHeight = %d, want %d", got, 80+62*len(many))
	}

	full := bitcraft.AccountView{
		HasData:    true,
		Passive:    make([]bitcraft.PassiveCraft, 3),
		Placeables: make([]bitcraft.Placeable, 1),
	}
	accs := []bitcraft.AccountView{full}
	both := desiredOverlayHeight(accs, display(true, true, true), true)
	if got, want := desiredOverlayHeight(accs, display(true, false, true), true), both-(20+34*2+14); got != want {
		t.Errorf("passive hidden: height = %d, want %d", got, want)
	}
	if got, want := desiredOverlayHeight(accs, display(true, true, false), true), both-(20+22); got != want {
		t.Errorf("placeables hidden: height = %d, want %d", got, want)
	}
	if got, want := desiredOverlayHeight(accs, display(true, false, false), true), both-(20+34*2+14)-(20+22); got != want {
		t.Errorf("both hidden: height = %d, want %d", got, want)
	}
	// One account hiding HP only removes its own HP row.
	two := []bitcraft.AccountView{loaded, loaded}
	mixed := func(v bitcraft.AccountView) AccountDisplayPrefs {
		return AccountDisplayPrefs{Health: v.EntityID != 2, Current: true, Passive: true, Placeables: true}
	}
	two[0].EntityID, two[1].EntityID = 1, 2
	if got, want := desiredOverlayHeight(two, mixed, true), desiredOverlayHeight(two, display(true, true, true), true)-11; got != want {
		t.Errorf("per-account health hidden: height = %d, want %d", got, want)
	}
}

func TestVisibleAccounts(t *testing.T) {
	accs := []bitcraft.AccountView{
		{EntityID: 1, HasData: true, Online: true},
		{EntityID: 2, HasData: true, Online: false},
		{EntityID: 3, HasData: false},
	}
	if got := len(visibleAccounts(accs, false)); got != 3 {
		t.Fatalf("all = %d", got)
	}
	got := visibleAccounts(accs, true)
	if len(got) != 2 || got[0].EntityID != 1 || got[1].EntityID != 3 {
		t.Fatalf("hidden = %+v", got)
	}
}

func TestStatValue(t *testing.T) {
	cases := []struct {
		stat bitcraft.ActiveBuffStat
		want string
	}{
		{bitcraft.ActiveBuffStat{Value: 0.084, Percent: true}, "+8.4%"},
		{bitcraft.ActiveBuffStat{Value: -0.1, Percent: true}, "-10%"},
		{bitcraft.ActiveBuffStat{Value: 10}, "+10"},
		{bitcraft.ActiveBuffStat{Value: 0}, "0"},
	}
	for _, tc := range cases {
		if got := statValue(tc.stat); got != tc.want {
			t.Errorf("statValue(%+v) = %q, want %q", tc.stat, got, tc.want)
		}
	}
}

func TestBuffTime(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0:00"},
		{59 * time.Second, "0:59"},
		{60 * time.Second, "1:00"},
		{59*time.Minute + 59*time.Second, "59:59"},
		{time.Hour, "1h"},
		{90 * time.Minute, "1h30m"},
		{24 * time.Hour, "1d"},
		{26 * time.Hour, "1d2h"},
		{23*time.Hour + 59*time.Minute + 59*time.Second, "23h59m"},
	}
	for _, tc := range cases {
		if got := buffTime(tc.d); got != tc.want {
			t.Errorf("buffTime(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestKeepBuffTip(t *testing.T) {
	a := &App{buffTip: ui.NewSignalFunc(buffTip{Name: "Haste", Owner: 7, Buffs: []int{5}}, nil)}
	a.keepBuffTip([]bitcraft.AccountView{{EntityID: 7, Buffs: []bitcraft.ActiveBuff{{ID: 5}, {ID: 6}}}})
	if a.buffTip.Peek().Name != "Haste" {
		t.Fatal("tip hidden while its buff is active")
	}
	a.keepBuffTip([]bitcraft.AccountView{{EntityID: 7, Buffs: []bitcraft.ActiveBuff{{ID: 6}}}})
	if a.buffTip.Peek().Name != "" {
		t.Fatal("tip kept after its buff ended")
	}
}
