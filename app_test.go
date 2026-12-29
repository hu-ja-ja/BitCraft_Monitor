package main

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func TestRefreshFetchClearsHealthAlertsOnlyWithoutHealth(t *testing.T) {
	newApp := func(showHealth, notifyHealth bool) *App {
		a := &App{
			showHealth:      ui.NewSignal(showHealth),
			showSatiation:   ui.NewSignal(true),
			notifyHealth:    ui.NewSignal(notifyHealth),
			notifySatiation: ui.NewSignal(true),
			showCurrent:     ui.NewSignal(true),
			notifyActive:    ui.NewSignal(true),
			showPassive:     ui.NewSignal(true),
			notifyPassive:   ui.NewSignal(true),
			showPlaceables:  ui.NewSignal(true),
			notifyPlaceable: ui.NewSignal(true),
			notifySpawns:    ui.NewSignal(false),
			spawnSilenced:   ui.NewSignalFunc([]string(nil), nil),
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

func TestRefreshFetchClearsSatiationAlertsOnlyWithoutSatiation(t *testing.T) {
	newApp := func(showSatiation, notifySatiation bool) *App {
		return &App{
			showHealth:       ui.NewSignal(true),
			notifyHealth:     ui.NewSignal(true),
			showSatiation:    ui.NewSignal(showSatiation),
			notifySatiation:  ui.NewSignal(notifySatiation),
			showCurrent:      ui.NewSignal(true),
			notifyActive:     ui.NewSignal(true),
			showPassive:      ui.NewSignal(false),
			notifyPassive:    ui.NewSignal(false),
			showPlaceables:   ui.NewSignal(false),
			notifyPlaceable:  ui.NewSignal(false),
			notifySpawns:     ui.NewSignal(false),
			spawnSilenced:    ui.NewSignalFunc([]string(nil), nil),
			satiationAlerted: map[uint64]bool{7: true},
		}
	}
	a := newApp(false, true)
	a.refreshFetch()
	if !a.satiationAlerted[7] {
		t.Fatal("satiation alert cleared while satiation notifications still need satiation_state")
	}
	a = newApp(true, false)
	a.refreshFetch()
	if !a.satiationAlerted[7] {
		t.Fatal("satiation alert cleared while satiation display still needs satiation_state")
	}
	a = newApp(false, false)
	a.refreshFetch()
	if len(a.satiationAlerted) != 0 {
		t.Fatalf("satiation alerts = %v, want cleared when satiation fetch stops", a.satiationAlerted)
	}
	for name, settings := range map[string]AccountSettings{
		"display":      {Display: AccountDisplayPrefs{Satiation: true}},
		"notification": {Notifications: AccountNotificationPrefs{Satiation: true}},
	} {
		a = newApp(false, false)
		a.accountPrefs = map[uint64]*accountSignals{7: newAccountSignals(true, settings)}
		a.refreshFetch()
		if !a.satiationAlerted[7] {
			t.Fatalf("satiation alert cleared while a custom account still needs it for %s", name)
		}
	}
}

func newSettingsTestApp(t *testing.T) *App {
	t.Helper()
	return &App{
		cfg:                  loadSettings(filepath.Join(t.TempDir(), "config.json"), testLogger()),
		accountPrefs:         map[uint64]*accountSignals{},
		windowKeys:           map[uint64]*ui.Signal[string]{},
		accountDrag:          ui.NewSignal(accountDragState{}),
		accountRowEls:        map[uint64]ui.Element{},
		visible:              ui.NewSignalFunc([]bitcraft.AccountView(nil), nil),
		showHealth:           ui.NewSignal(true),
		showSatiation:        ui.NewSignal(true),
		showCurrent:          ui.NewSignal(true),
		showPassive:          ui.NewSignal(true),
		showPlaceables:       ui.NewSignal(true),
		showNotifyBadges:     ui.NewSignal(true),
		showGameFocus:        ui.NewSignal(true),
		detachedBottomUp:     ui.NewSignal(false),
		notifyStamina:        ui.NewSignal(true),
		notifyStaminaMinUse:  ui.NewSignal(0.0),
		notifyHealth:         ui.NewSignal(true),
		notifyHealthMinLoss:  ui.NewSignal(1.0),
		notifySatiation:      ui.NewSignal(true),
		notifySatiationMin:   ui.NewSignal(10.0),
		notifyPassive:        ui.NewSignal(true),
		notifyPlaceable:      ui.NewSignal(true),
		placeableSilenced:    ui.NewSignalFunc([]string(nil), nil),
		placeableFilterQuery: ui.NewSignal(""),
		notifyActive:         ui.NewSignal(true),
		notifyTravel:         ui.NewSignal(true),
		notifyTravelMin:      ui.NewSignal(defaultTravelMinDistance),
		notifyBuffs:          ui.NewSignal(false),
		buffSilenced:         ui.NewSignalFunc([]string(nil), nil),
		buffFilterQuery:      ui.NewSignal(""),
		notifyIdle:           ui.NewSignal(false),
		notifyIdleSeconds:    ui.NewSignal(defaultIdleSeconds),
		notifyIdleSnooze:     ui.NewSignal(false),
		notifyCooldown:       ui.NewSignal(defaultNotifyCooldownSeconds),
		notifySpawns:         ui.NewSignal(true),
		spawnSilenced:        ui.NewSignalFunc([]string(nil), nil),
		spawnFilterQuery:     ui.NewSignal(""),
		shortcutOverlay:      ui.NewSignal(shortcutFromConfig(defaultShortcutOverlay)),
		shortcutSettings:     ui.NewSignal(shortcutFromConfig(defaultShortcutSettings)),
		shortcutHistory:      ui.NewSignal(shortcutFromConfig(defaultShortcutHistory)),
		shortcutLock:         ui.NewSignal(shortcutFromConfig(defaultShortcutLock)),
		switchWindowShortcut: ui.NewSignal(defaultSwitchWindowShortcut),
		unlockMods:           ui.NewSignal(defaultUnlockMods),
		cardFocusClick:       ui.NewSignal(defaultCardFocusClick),
		cardDetachClick:      ui.NewSignal(defaultCardDetachClick),
		playerShortcuts:      map[uint64]*ui.Signal[ui.KeyShortcut]{},
		hotkeyErrors:         newHotkeyErrorSignals(),
		ctrlHeld:             ui.NewSignal(false),
		cardLayerHeld:        ui.NewSignal(false),
		cardPassiveButtons:   map[uint64]ui.Element{},
		recentNotify:         map[uint64][]recentNotify{},
		steamHookMsg:         ui.NewSignal(""),
		steamHookState:       ui.NewSignal(""),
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
	if tt.HasText(locales.ResetAccountSettingsAction()) {
		t.Fatal("reset shown without custom settings")
	}
	st.custom.Set(true)
	tt.Frame()
	if _, ok := a.cfg.Get().AccountPrefs[42]; !ok {
		t.Fatal("enabling custom settings did not save")
	}
	reset, resetOK := tt.AccessNamed(locales.ResetAccountSettingsAction())
	toggle, toggleOK := tt.AccessByRole(ui.RoleSwitch, locales.AccountCustomSettings())
	if !resetOK || !toggleOK || reset.Bounds.X+reset.Bounds.W >= toggle.Bounds.X ||
		reset.Bounds.Y > toggle.Bounds.Y+toggle.Bounds.H || toggle.Bounds.Y > reset.Bounds.Y+reset.Bounds.H {
		t.Fatalf("reset action should sit beside the custom-settings switch: reset=%+v toggle=%+v", reset.Bounds, toggle.Bounds)
	}
	texts := tt.Texts()
	last := -1
	for _, label := range []string{locales.ResetAccountSettingsAction(), "通知するイベント", "満腹度低下", "スタミナ回復", "HP減少", "作業完了", "パッシブクラフト完了", "移動完了", "放置", "放置中はスヌーズ再通知", "バフ終了", "設置物の完了・消滅・状態変化", "満腹度を表示", "HPを表示", "現在の作業を表示", "パッシブクラフトを表示", "設置物を表示", "独立カードの下端を固定"} {
		i := indexOf(texts, label)
		if i < 0 || i < last {
			t.Fatalf("%q is missing or out of card order: %q", label, texts)
		}
		last = i
	}
	st.showHealth.Set(false)
	st.notifyHealthMin.Set(25)
	st.showSatiation.Set(false)
	st.notifySatiationMin.Set(15)
	st.notifyIdle.Set(true)
	st.notifyIdleSeconds.Set(45)
	st.notifyIdleSnooze.Set(true)
	st.notifyTravelMin.Set(40)
	st.detachedBottomUp.Set(true)
	tt.Frame()
	saved, ok := a.cfg.Get().AccountPrefs[42]
	if !ok || saved.Display.Health || saved.Notifications.HealthMinLoss != 25 || saved.Display.Satiation || saved.Notifications.SatiationThreshold != 15 ||
		!saved.Notifications.Idle || saved.Notifications.IdleSeconds != 45 || !saved.Notifications.IdleSnooze || saved.Notifications.TravelMinDistance != 40 || !saved.Display.DetachedBottomUp {
		t.Fatalf("saved account settings = %+v, ok = %v", saved, ok)
	}
	if err := tt.Click(locales.AccountCustomSettings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.custom.Get() {
		t.Fatal("turning custom settings off did not disable them")
	}
	if _, ok := a.cfg.Get().AccountPrefs[42]; ok {
		t.Fatal("disabled account settings remained active")
	}
	if got, ok := a.cfg.Get().DisabledAccountPrefs[42]; !ok || got != saved {
		t.Fatalf("disabled account settings = %+v, ok = %v; want %+v", got, ok, saved)
	}
	if got := a.accountDisplayPeek(42); got != a.globalAccountSettingsPeek().Display {
		t.Fatalf("disabled account display = %+v, want global %+v", got, a.globalAccountSettingsPeek().Display)
	}
	if !tt.HasText(locales.ResetAccountSettingsAction()) {
		t.Fatal("reset action missing while saved custom settings are disabled")
	}
	if err := tt.Click(locales.AccountCustomSettings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !st.custom.Get() || a.cfg.Get().AccountPrefs[42] != saved {
		t.Fatalf("re-enabled account settings = %+v, custom = %v", a.cfg.Get().AccountPrefs[42], st.custom.Get())
	}
	if err := tt.Click(locales.ResetAccountSettingsAction()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.ResetAccountSettingsTitle()) || !tt.HasText(locales.ResetAccountSettingsMessage("Alice")) {
		t.Fatalf("reset confirmation not shown: %q", tt.Texts())
	}
	if _, ok := a.cfg.Get().AccountPrefs[42]; !ok {
		t.Fatal("opening reset confirmation already deleted settings")
	}
	if err := tt.Click(locales.CancelAction()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(locales.ResetAccountSettingsTitle()) || !st.custom.Get() {
		t.Fatal("cancel did not keep custom settings")
	}
	if _, ok := a.cfg.Get().AccountPrefs[42]; !ok {
		t.Fatal("cancel deleted saved settings")
	}
	if err := tt.Click(locales.ResetAccountSettingsAction()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.ResetAction()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := a.cfg.Get().AccountPrefs[42]; ok || st.custom.Get() {
		t.Fatal("confirmed reset kept custom settings")
	}
	if _, ok := a.cfg.Get().DisabledAccountPrefs[42]; ok {
		t.Fatal("confirmed reset kept disabled custom settings")
	}
	if tt.HasText(locales.ResetAccountSettingsAction()) || tt.HasText(locales.ResetAccountSettingsTitle()) {
		t.Fatal("reset action or confirmation stayed visible after reset")
	}
}

func TestDisabledAccountSettingsRestoreAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	saved := AccountSettings{
		Notifications: AccountNotificationPrefs{
			Health: false, HealthMinLoss: 35, IdleSeconds: defaultIdleSeconds,
		},
		Display: AccountDisplayPrefs{
			Health: false, Satiation: true, Current: false, Passive: true,
			Placeables: false, NotifyBadges: false, DetachedBottomUp: true,
		},
		ShowHistory: false,
	}
	initial := loadSettings(path, testLogger())
	initial.Update(func(c *Config) { c.setDisabledAccountPrefs(42, &saved) })

	a := newSettingsTestApp(t)
	a.cfg = loadSettings(path, testLogger())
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
	if st.custom.Get() || !st.hasSaved.Get() {
		t.Fatalf("reloaded account state: custom=%v, hasSaved=%v; want false, true", st.custom.Get(), st.hasSaved.Get())
	}
	st.open.Set(true)
	tt.Frame()
	if !tt.HasText(locales.ResetAccountSettingsAction()) {
		t.Fatal("reset action missing for saved settings after restart")
	}

	if err := tt.Click(locales.AccountCustomSettings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !st.custom.Get() {
		t.Fatal("turning custom settings on after restart did not enable them")
	}
	if got, ok := a.cfg.Get().AccountPrefs[42]; !ok || got != saved {
		t.Fatalf("restored account settings = %+v, ok = %v; want %+v", got, ok, saved)
	}
	if _, ok := a.cfg.Get().DisabledAccountPrefs[42]; ok {
		t.Fatal("re-enabling after restart kept a duplicate disabled copy")
	}
}

func TestAccountSettingsApplyAndResolve(t *testing.T) {
	a := newSettingsTestApp(t)
	st := a.accountSignalsFor(42)
	if got := a.accountDisplayPeek(42); got != (AccountDisplayPrefs{Health: true, Satiation: true, Current: true, Passive: true, Placeables: true, NotifyBadges: true}) {
		t.Fatalf("global display = %+v", got)
	}
	a.showHealth.Set(false)
	a.showSatiation.Set(false)
	a.syncInheritedAccountSettings()
	if a.accountDisplayPeek(42).Health || a.accountDisplayPeek(42).Satiation {
		t.Fatal("inheriting account ignored global health or satiation off")
	}

	st.custom.Set(true)
	st.showHealth.Set(true)
	st.notifyHealth.Set(false)
	st.notifyHealthMin.Set(33)
	st.showSatiation.Set(true)
	st.notifySatiation.Set(false)
	st.notifySatiationMin.Set(12)
	a.applyAccountSettings(42, st)
	saved, ok := a.cfg.Get().AccountPrefs[42]
	if !ok || !saved.Display.Health || saved.Notifications.Health || saved.Notifications.HealthMinLoss != 33 ||
		!saved.Display.Satiation || saved.Notifications.Satiation || saved.Notifications.SatiationThreshold != 12 {
		t.Fatalf("saved account settings = %+v, ok = %v", saved, ok)
	}
	if !a.accountDisplayPeek(42).Health || !a.accountDisplayPeek(42).Satiation || a.accountDisplayPeek(7).Health || a.accountDisplayPeek(7).Satiation {
		t.Fatal("custom account did not keep its own health and satiation display")
	}
	cfg := a.cfg.Get()
	if !cfg.accountNotificationPrefs(7).Health || cfg.accountNotificationPrefs(42).Health {
		t.Fatal("notification preferences did not resolve per account")
	}
	if np := cfg.accountNotificationPrefs(7); !np.Satiation || np.SatiationThreshold != 10 {
		t.Fatalf("global satiation notification prefs = %+v", np)
	}
	if np := cfg.accountNotificationPrefs(42); np.Satiation || np.SatiationThreshold != 12 {
		t.Fatalf("custom satiation notification prefs = %+v", np)
	}

	prev := st.statePeek()
	st.custom.Set(false)
	a.accountSettingsChanged(42, st, st.statePeek(), prev)
	if _, ok := a.cfg.Get().AccountPrefs[42]; ok {
		t.Fatal("disabling custom settings kept the active override")
	}
	if got, ok := a.cfg.Get().DisabledAccountPrefs[42]; !ok || got != saved {
		t.Fatalf("disabling custom settings saved = %+v, ok = %v; want %+v", got, ok, saved)
	}
	if a.accountDisplayPeek(42).Health || a.accountDisplayPeek(42).Satiation {
		t.Fatal("account did not return to global settings")
	}
	prev = st.statePeek()
	st.custom.Set(true)
	a.accountSettingsChanged(42, st, st.statePeek(), prev)
	if got, ok := a.cfg.Get().AccountPrefs[42]; !ok || got != saved {
		t.Fatalf("re-enabled custom settings = %+v, ok = %v; want %+v", got, ok, saved)
	}
	if _, ok := a.cfg.Get().DisabledAccountPrefs[42]; ok {
		t.Fatal("re-enabling custom settings kept a duplicate disabled copy")
	}
	prev = st.statePeek()
	st.custom.Set(false)
	a.accountSettingsChanged(42, st, st.statePeek(), prev)
	a.resetAccountSettings(42, st)
	if _, ok := a.cfg.Get().DisabledAccountPrefs[42]; ok {
		t.Fatal("reset while disabled kept saved account settings")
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
		cfg:                  loadSettings(filepath.Join(t.TempDir(), "config.json"), testLogger()),
		snap:                 ui.NewSignalFunc(bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: time.Now()}, nil),
		accountPrefs:         map[uint64]*accountSignals{},
		opacity:              ui.NewSignal(1.0),
		notifyTick:           ui.NewSignal(0),
		showHealth:           ui.NewSignal(true),
		showSatiation:        ui.NewSignal(true),
		showCurrent:          ui.NewSignal(true),
		showPassive:          ui.NewSignal(true),
		showPlaceables:       ui.NewSignal(true),
		showNotifyBadges:     ui.NewSignal(true),
		notifyStamina:        ui.NewSignal(true),
		notifyStaminaMinUse:  ui.NewSignal(0.0),
		notifyHealth:         ui.NewSignal(true),
		notifyHealthMinLoss:  ui.NewSignal(1.0),
		notifySatiation:      ui.NewSignal(true),
		notifySatiationMin:   ui.NewSignal(10.0),
		notifyPassive:        ui.NewSignal(true),
		notifyPlaceable:      ui.NewSignal(true),
		placeableSilenced:    ui.NewSignalFunc([]string(nil), nil),
		placeableFilterQuery: ui.NewSignal(""),
		notifyActive:         ui.NewSignal(true),
		notifyTravel:         ui.NewSignal(true),
		notifyTravelMin:      ui.NewSignal(defaultTravelMinDistance),
		notifyBuffs:          ui.NewSignal(false),
		buffSilenced:         ui.NewSignalFunc([]string(nil), nil),
		buffFilterQuery:      ui.NewSignal(""),
		notifyIdle:           ui.NewSignal(false),
		notifyIdleSeconds:    ui.NewSignal(defaultIdleSeconds),
		notifyIdleSnooze:     ui.NewSignal(false),
		notifySpawns:         ui.NewSignal(true),
		spawnSilenced:        ui.NewSignalFunc([]string(nil), nil),
		spawnFilterQuery:     ui.NewSignal(""),
		cardEls:              map[uint64]ui.Element{},
		recentNotify:         map[uint64][]recentNotify{},
		badgeOn:              map[uint64]bool{7: true},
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

func TestAccountCardSatiationBar(t *testing.T) {
	a := newSettingsTestApp(t)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: time.Now()}, nil)
	a.opacity = ui.NewSignal(1.0)
	a.notifyTick = ui.NewSignal(0)
	a.cardEls = map[uint64]ui.Element{}
	v := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true,
		Stamina: 200, MaxStamina: 350, Health: 40, MaxHealth: 150,
		Satiation: 37, MaxSatiation: 370,
	}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.accountCard(v)
	}, 320, 180)
	t.Cleanup(tt.Close)
	tt.Frame()
	img := tt.Image()
	rows := 0
	firstSatiation, firstStamina, firstHealth := -1, -1, -1
	first := func(at *int, y int) {
		if *at < 0 {
			*at = y
		}
	}
	for y := 0; y < img.Rect.Dy(); y++ {
		var run [3]int
		var maxRun [3]int
		for x := 0; x < img.Rect.Dx(); x++ {
			c := img.RGBAAt(x, y)
			bar := -1
			switch {
			case c.R == 255 && c.G == 255 && c.B == 255 && c.A == 255:
				bar = 0
			case c.R == 242 && c.G == 178 && c.B == 51 && c.A == 255:
				bar = 1
			case c.R == 255 && c.G == 96 && c.B == 96 && c.A == 255:
				bar = 2
			}
			for i := range run {
				if i == bar {
					run[i]++
					maxRun[i] = max(maxRun[i], run[i])
				} else {
					run[i] = 0
				}
			}
		}
		if maxRun[0] >= 10 {
			rows++
			first(&firstSatiation, y)
		}
		if maxRun[1] >= 10 {
			first(&firstStamina, y)
		}
		if maxRun[2] >= 10 {
			first(&firstHealth, y)
		}
	}
	if rows != 2 {
		t.Fatalf("white satiation bar rows = %d, want 2", rows)
	}
	if firstSatiation < 0 || firstStamina < 0 || firstHealth < 0 || !(firstSatiation < firstStamina && firstStamina < firstHealth) {
		t.Fatalf("bar order top-to-bottom = satiation %d, stamina %d, health %d", firstSatiation, firstStamina, firstHealth)
	}
	a.showSatiation.Set(false)
	tt.Frame()
	img = tt.Image()
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			c := img.RGBAAt(x, y)
			if c.R == 255 && c.G == 255 && c.B == 255 && c.A == 255 {
				t.Fatalf("white satiation pixel remains at %d,%d while hidden", x, y)
			}
		}
	}
}

func TestCurrentActionPausedBarColor(t *testing.T) {
	render := func(paused bool) *image.RGBA {
		c := &bitcraft.CurrentAction{
			ActionType: bitcraft.ActionCraft, Name: "Plank",
			Value: 30, Max: 50, Paused: paused,
		}
		tt := ui.NewTester(func() {
			ui.Current().SetTheme(appTheme())
			ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
				currentActionView(c)
			})
		}, 320, 120)
		t.Cleanup(tt.Close)
		tt.Frame()
		return tt.Image()
	}
	hasColor := func(img *image.RGBA, r, g, b uint8) bool {
		for y := 0; y < img.Rect.Dy(); y++ {
			for x := 0; x < img.Rect.Dx(); x++ {
				c := img.RGBAAt(x, y)
				if c.R == r && c.G == g && c.B == b && c.A == 255 {
					return true
				}
			}
		}
		return false
	}
	if !hasColor(render(false), 106, 183, 242) {
		t.Fatal("active action bar is not cInfo")
	}
	paused := render(true)
	if !hasColor(paused, 138, 143, 149) {
		t.Fatal("paused action bar is not cPaused")
	}
	if hasColor(paused, 106, 183, 242) {
		t.Fatal("paused action bar still cInfo")
	}
}

func TestNotifyBadgesFastPathKeepsPublishedSlice(t *testing.T) {
	a := &App{recentNotify: map[uint64][]recentNotify{}, badgeOn: map[uint64]bool{7: true}}
	now := time.Now()
	a.rememberNotify(7, notifyStamina, now.Add(20*time.Second))
	a.rememberNotify(7, notifyPassive, now)
	got := a.notifyBadgesFor(7, now.Add(time.Second))
	if len(got) != 2 {
		t.Fatalf("published badges = %+v, want two", got)
	}
	if !a.badgeTickDue(now.Add(25 * time.Second)) {
		t.Fatal("badge tick not due while stamina remains")
	}
	if len(got) != 2 || got[0].kind != notifyPassive || got[1].kind != notifyStamina {
		t.Fatalf("badgeTickDue rewrote a published badge slice: %+v", got)
	}
	a.rememberNotify(7, notifyHealth, now.Add(26*time.Second))
	if len(got) != 2 || got[0].kind != notifyPassive || got[1].kind != notifyStamina {
		t.Fatalf("rememberNotify rewrote a published badge slice: %+v", got)
	}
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

func TestPlaceableNotice(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	st := &bitcraft.Static{
		Placeables:      map[int]string{10: "基本のルアー", 20: "トマト"},
		PlaceableGrowth: map[int]bool{10: false, 20: true},
	}
	kind, n := placeableNotice(st, bitcraft.Event{PlaceableID: 10, Count: 1}, "HUJAJA")
	if body := n.body(kind, st); kind != notifyPlaceableGone || body != "HUJAJA: 基本のルアー が消滅しました" {
		t.Fatalf("gone notice = %d %q", kind, body)
	}
	kind, n = placeableNotice(st, bitcraft.Event{PlaceableID: 10, Count: 2}, "HUJAJA")
	if body := n.body(kind, st); kind != notifyPlaceableGone || body != "HUJAJA: 基本のルアー が 2 件消滅しました" {
		t.Fatalf("gone many notice = %d %q", kind, body)
	}
	kind, n = placeableNotice(st, bitcraft.Event{PlaceableID: 20, Count: 1}, "HUJAJA")
	if body := n.body(kind, st); kind != notifyPlaceable || body != "HUJAJA: トマト の成長が完了しました" {
		t.Fatalf("growth notice = %d %q", kind, body)
	}
}

func TestSpawnNotice(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	stEN := &bitcraft.Static{
		Placeables: map[int]string{543204533: "Rough Gem Geode", 900127194: "Tiny Trask"},
		Resources:  map[int]bitcraft.Resource{974225980: {Name: "Rough Gypsite Pit"}},
		Buildings:  map[int]string{920357513: "Exquisite Mud Hole"},
	}
	stJA := &bitcraft.Static{
		Placeables: map[int]string{543204533: "粗い宝石の晶洞", 900127194: "小さなトラスク"},
		Resources:  map[int]bitcraft.Resource{974225980: {Name: "粗い石膏の穴"}},
		Buildings:  map[int]string{920357513: "並外れた泥の穴"},
	}
	cases := []struct {
		spawn bitcraft.SpawnRef
		ja    string
		en    string
	}{
		{bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 543204533, Group: "Geode"}, "HUJAJA: 粗い宝石の晶洞 がスポーンしました", "HUJAJA: Rough Gem Geode spawned"},
		{bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 900127194, Group: "Trophy Fish"}, "HUJAJA: 小さなトラスク がスポーンしました", "HUJAJA: Tiny Trask spawned"},
		{bitcraft.SpawnRef{Type: bitcraft.SpawnResource, ID: 974225980, Group: "gypsite_pit"}, "HUJAJA: 粗い石膏の穴 がスポーンしました", "HUJAJA: Rough Gypsite Pit spawned"},
		{bitcraft.SpawnRef{Type: bitcraft.SpawnBuilding, ID: 920357513, Group: "mud_hole"}, "HUJAJA: 並外れた泥の穴 がスポーンしました", "HUJAJA: Exquisite Mud Hole spawned"},
	}
	for _, tc := range cases {
		n := notice{account: "HUJAJA", spawn: tc.spawn}
		if body := n.body(notifySpawn, stJA); body != tc.ja {
			t.Fatalf("ja %v body = %q, want %q", tc.spawn, body, tc.ja)
		}
		lang = "en"
		if body := n.body(notifySpawn, stEN); body != tc.en {
			t.Fatalf("en %v body = %q, want %q", tc.spawn, body, tc.en)
		}
		lang = "ja"
	}
	// Before game data loads the generic category label stands in.
	n := notice{account: "HUJAJA", spawn: bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 543204533, Group: "Geode"}}
	if body := n.body(notifySpawn, nil); body != "HUJAJA: スポーン がスポーンしました" {
		t.Fatalf("fallback body = %q", body)
	}
}

func TestTravelDue(t *testing.T) {
	now := time.Now()
	account := func(travel *bitcraft.Travel, x, z float64) bitcraft.AccountView {
		return bitcraft.AccountView{
			EntityID: 7, Connected: true, HasData: true, Online: true, Travel: travel,
			Position: &bitcraft.Position{X: x, Z: z},
		}
	}
	anyDistance := func(uint64) int { return 0 }
	endedAt := func(x, z float64) bitcraft.AccountView {
		return account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)}, x, z)
	}
	walkingAt := func(x, z float64) bitcraft.AccountView {
		return account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)}, x, z)
	}
	stoppedAt := func(x, z float64) bitcraft.AccountView {
		return account(nil, x, z)
	}
	ended, stopped := endedAt(0, 0), stoppedAt(0, 0)

	pending := map[uint64]travelTrack{}
	if due := travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending, anyDistance); len(due) != 0 {
		t.Fatalf("due at once = %v", due)
	}
	if t0, ok := pending[7]; !ok || t0.at.IsZero() {
		t.Fatal("pending not queued")
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(time.Second), pending, anyDistance); len(due) != 0 {
		t.Fatalf("due inside grace = %v", due)
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(3*time.Second), pending, anyDistance); len(due) != 1 || due[0] != 7 {
		t.Fatalf("due after grace = %v", due)
	}

	// A new leg inside the grace cancels the pending notification.
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending, anyDistance)
	walking := walkingAt(0, 0)
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{walking}, now.Add(time.Second), pending, anyDistance)
	if tr, ok := pending[7]; !ok || !tr.at.IsZero() {
		t.Fatalf("pending after resume = %+v, ok = %v", tr, ok)
	}

	// A walk that ends early (mount, dismount, cancel) is not an arrival.
	pending = map[uint64]travelTrack{}
	early := walkingAt(0, 0)
	if due := travelDue([]bitcraft.AccountView{early}, []bitcraft.AccountView{stopped}, now, pending, anyDistance); len(due) != 0 || len(pending) != 0 {
		t.Fatalf("early stop = %v, pending = %v", due, pending)
	}

	// Continuous movement ends at the last walking snapshot's time.
	pending = map[uint64]travelTrack{}
	continuous := account(&bitcraft.Travel{Walking: true, EndsAt: now}, 0, 0)
	stopAt := now.Add(250 * time.Millisecond)
	travelDue([]bitcraft.AccountView{continuous}, []bitcraft.AccountView{stopped}, stopAt, pending, anyDistance)
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, stopAt.Add(travelNotifyGrace-time.Millisecond), pending, anyDistance); len(due) != 0 {
		t.Fatalf("continuous stop due early = %v", due)
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, stopAt.Add(travelNotifyGrace), pending, anyDistance); len(due) != 1 || due[0] != 7 {
		t.Fatalf("continuous stop due = %v", due)
	}

	// Going offline cancels the pending notification.
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending, anyDistance)
	offline := stopped
	offline.Online = false
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{offline}, now.Add(time.Second), pending, anyDistance)
	if len(pending) != 0 {
		t.Fatalf("pending after offline = %v", pending)
	}

	// Short trips are suppressed by the minimum hex distance; 32 offset tiles
	// south are exactly 32 small hex tile steps.
	min32 := func(uint64) int { return 32 }
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{stoppedAt(0, 0)}, []bitcraft.AccountView{walkingAt(0, 0)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{endedAt(0, 0)}, []bitcraft.AccountView{stoppedAt(0, 31)}, now, pending, min32)
	if due := travelDue([]bitcraft.AccountView{stoppedAt(0, 31)}, []bitcraft.AccountView{stoppedAt(0, 31)}, now.Add(travelNotifyGrace), pending, min32); len(due) != 0 {
		t.Fatalf("short trip due = %v", due)
	}
	if _, ok := pending[7]; ok {
		t.Fatal("short trip track left behind")
	}

	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{stoppedAt(0, 0)}, []bitcraft.AccountView{walkingAt(0, 0)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{endedAt(0, 0)}, []bitcraft.AccountView{stoppedAt(0, 32)}, now, pending, min32)
	if due := travelDue([]bitcraft.AccountView{stoppedAt(0, 32)}, []bitcraft.AccountView{stoppedAt(0, 32)}, now.Add(travelNotifyGrace), pending, min32); len(due) != 1 || due[0] != 7 {
		t.Fatalf("minimum trip due = %v", due)
	}

	// An unknown start keeps notifying; a dimension change cannot be measured.
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{endedAt(0, 0)}, []bitcraft.AccountView{stoppedAt(0, 0)}, now, pending, min32)
	if due := travelDue([]bitcraft.AccountView{stoppedAt(0, 0)}, []bitcraft.AccountView{stoppedAt(0, 0)}, now.Add(travelNotifyGrace), pending, min32); len(due) != 1 {
		t.Fatalf("unknown start due = %v", due)
	}
	dim := stoppedAt(0, 0)
	dim.Position.Dimension = 2
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{stoppedAt(0, 0)}, []bitcraft.AccountView{walkingAt(0, 0)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{endedAt(0, 0)}, []bitcraft.AccountView{dim}, now, pending, min32)
	if due := travelDue([]bitcraft.AccountView{dim}, []bitcraft.AccountView{dim}, now.Add(travelNotifyGrace), pending, min32); len(due) != 1 {
		t.Fatalf("dimension change due = %v", due)
	}

	// The arrival position is kept when the wait starts; a position change
	// while stopped does not turn a short trip into a long one.
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{stoppedAt(0, 0)}, []bitcraft.AccountView{walkingAt(0, 0)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{endedAt(0, 0)}, []bitcraft.AccountView{stoppedAt(0, 10)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{stoppedAt(0, 10)}, []bitcraft.AccountView{stoppedAt(0, 100)}, now.Add(time.Second), pending, min32)
	if due := travelDue([]bitcraft.AccountView{stoppedAt(0, 100)}, []bitcraft.AccountView{stoppedAt(0, 100)}, now.Add(travelNotifyGrace), pending, min32); len(due) != 0 {
		t.Fatalf("short trip after moving while stopped due = %v", due)
	}

	// A pause and restart inside the grace measures from the original start.
	pending = map[uint64]travelTrack{}
	travelDue([]bitcraft.AccountView{stoppedAt(0, 0)}, []bitcraft.AccountView{walkingAt(0, 0)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{endedAt(0, 0)}, []bitcraft.AccountView{stoppedAt(0, 15)}, now, pending, min32)
	travelDue([]bitcraft.AccountView{stoppedAt(0, 15)}, []bitcraft.AccountView{walkingAt(0, 15)}, now.Add(time.Second), pending, min32)
	travelDue([]bitcraft.AccountView{endedAt(0, 15)}, []bitcraft.AccountView{stoppedAt(0, 32)}, now.Add(2*time.Second), pending, min32)
	if due := travelDue([]bitcraft.AccountView{stoppedAt(0, 32)}, []bitcraft.AccountView{stoppedAt(0, 32)}, now.Add(2*time.Second+travelNotifyGrace), pending, min32); len(due) != 1 {
		t.Fatalf("resumed trip due = %v", due)
	}
}

func TestIdleDue(t *testing.T) {
	now := time.Now()
	prefs := func(enabled bool, seconds int) func(uint64) idlePrefs {
		return func(uint64) idlePrefs {
			return idlePrefs{Enabled: enabled, Seconds: seconds}
		}
	}
	idle := bitcraft.AccountView{
		EntityID: 7, Connected: true, HasData: true, Online: true,
		IdleSince: now.Add(-31 * time.Second),
	}
	start := idle.IdleSince
	alerts := map[uint64]idleAlert{}
	if due := idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(true, 31)); len(due) != 1 || due[0].AccountID != 7 || due[0].Repeat {
		t.Fatalf("due at threshold = %+v", due)
	}
	if got, ok := alerts[7]; !ok || !got.since.Equal(start) {
		t.Fatalf("alerted idle spell = %+v, %v; want %v", got, ok, start)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(true, 30)); len(due) != 0 {
		t.Fatalf("repeat notification = %+v", due)
	}
	// A new idle spell re-arms even though IdleSince never became zero.
	next := idle
	next.IdleSince = now.Add(-29 * time.Second)
	if due := idleDue([]bitcraft.AccountView{next}, now, alerts, prefs(true, 30)); len(due) != 0 || len(alerts) != 0 {
		t.Fatalf("new spell before threshold = %+v alerts=%v", due, alerts)
	}
	if due := idleDue([]bitcraft.AccountView{next}, now.Add(2*time.Second), alerts, prefs(true, 30)); len(due) != 1 || due[0].AccountID != 7 {
		t.Fatalf("new spell at threshold = %+v", due)
	}
	// Activity that ends idling clears the remembered spell.
	active := idle
	active.IdleSince = time.Time{}
	alerts = map[uint64]idleAlert{7: {since: start}}
	if due := idleDue([]bitcraft.AccountView{active}, now, alerts, prefs(true, 30)); len(due) != 0 || len(alerts) != 0 {
		t.Fatalf("activity = %+v alerts=%v", due, alerts)
	}
	// A temporary disconnect keeps the recorded spell so reconnect does not
	// repeat the same notification.
	alerts = map[uint64]idleAlert{}
	idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(true, 30))
	offline := idle
	offline.Connected = false
	if due := idleDue([]bitcraft.AccountView{offline}, now.Add(2*time.Second), alerts, prefs(true, 30)); len(due) != 0 || !alerts[7].since.Equal(start) {
		t.Fatalf("disconnect = %+v alerts=%v", due, alerts)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(3*time.Second), alerts, prefs(true, 30)); len(due) != 0 {
		t.Fatalf("reconnect repeat = %+v", due)
	}
	// A different spell that began while disconnected re-arms on reconnect.
	changed := idle
	changed.IdleSince = idle.IdleSince.Add(5 * time.Second)
	offlineChanged := offline
	offlineChanged.IdleSince = changed.IdleSince
	if due := idleDue([]bitcraft.AccountView{offlineChanged}, now.Add(4*time.Second), alerts, prefs(true, 30)); len(due) != 0 || len(alerts) != 0 {
		t.Fatalf("new spell while offline = %+v alerts=%v", due, alerts)
	}
	if due := idleDue([]bitcraft.AccountView{changed}, now.Add(35*time.Second), alerts, prefs(true, 30)); len(due) != 1 || due[0].AccountID != 7 {
		t.Fatalf("changed spell after reconnect = %+v", due)
	}
	// Missing connection, online state, data or idle start does not notify.
	for _, v := range []bitcraft.AccountView{
		{EntityID: 7, HasData: true, Online: true, Connected: false, IdleSince: idle.IdleSince},
		{EntityID: 7, HasData: true, Online: false, Connected: true, IdleSince: idle.IdleSince},
		{EntityID: 7, Online: true, Connected: true, IdleSince: time.Time{}},
	} {
		if due := idleDue([]bitcraft.AccountView{v}, now, map[uint64]idleAlert{}, prefs(true, 30)); len(due) != 0 {
			t.Fatalf("not idling %+v due = %+v", v, due)
		}
	}
	// Disabled and longer thresholds do not notify.
	alerts = map[uint64]idleAlert{}
	if due := idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(false, 30)); len(due) != 0 || len(alerts) != 0 {
		t.Fatalf("disabled = %+v alerts=%v", due, alerts)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now, map[uint64]idleAlert{}, prefs(true, 60)); len(due) != 0 {
		t.Fatalf("threshold 60 = %+v", due)
	}
	// Turning it off clears the alert, so turning it back on notifies once
	// again for the same idle spell.
	alerts = map[uint64]idleAlert{}
	idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(true, 30))
	if due := idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(false, 30)); len(due) != 0 || len(alerts) != 0 {
		t.Fatalf("disable re-arm = %+v alerts=%v", due, alerts)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now, alerts, prefs(true, 30)); len(due) != 1 || due[0].AccountID != 7 {
		t.Fatalf("re-enable = %+v", due)
	}
}

func TestIdleDueSnooze(t *testing.T) {
	now := time.Now()
	snooze := func(on bool) func(uint64) idlePrefs {
		return func(uint64) idlePrefs {
			return idlePrefs{Enabled: true, Seconds: 30, Snooze: on}
		}
	}
	idle := bitcraft.AccountView{
		EntityID: 7, Connected: true, HasData: true, Online: true,
		IdleSince: now.Add(-31 * time.Second),
	}
	alerts := map[uint64]idleAlert{}
	if due := idleDue([]bitcraft.AccountView{idle}, now, alerts, snooze(true)); len(due) != 1 || due[0].Repeat {
		t.Fatalf("first alert = %+v", due)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(idleSnoozeInterval-time.Second), alerts, snooze(true)); len(due) != 0 {
		t.Fatalf("repeat before snooze interval = %+v", due)
	}
	for i := 1; i <= idleSnoozeLimit; i++ {
		at := now.Add(time.Duration(i) * idleSnoozeInterval)
		if due := idleDue([]bitcraft.AccountView{idle}, at, alerts, snooze(true)); len(due) != 1 || due[0].AccountID != 7 || !due[0].Repeat {
			t.Fatalf("snooze %d at %v = %+v", i, at, due)
		}
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(time.Duration(idleSnoozeLimit+1)*idleSnoozeInterval), alerts, snooze(true)); len(due) != 0 {
		t.Fatalf("snooze past limit = %+v", due)
	}
	// The cap resets when activity ends the idle spell.
	active := idle
	active.IdleSince = time.Time{}
	if due := idleDue([]bitcraft.AccountView{active}, now.Add(time.Second), alerts, snooze(true)); len(due) != 0 || len(alerts) != 0 {
		t.Fatalf("activity after snooze = %+v alerts=%v", due, alerts)
	}
	// Turning snooze off stops reminders; turning it on again schedules a new one.
	alerts = map[uint64]idleAlert{}
	idleDue([]bitcraft.AccountView{idle}, now, alerts, snooze(true))
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(idleSnoozeInterval), alerts, snooze(false)); len(due) != 0 || len(alerts) != 1 {
		t.Fatalf("snooze off = %+v alerts=%v", due, alerts)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(2*idleSnoozeInterval), alerts, snooze(true)); len(due) != 0 {
		t.Fatalf("snooze re-enabled too early = %+v", due)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(3*idleSnoozeInterval), alerts, snooze(true)); len(due) != 1 || !due[0].Repeat {
		t.Fatalf("snooze re-enabled = %+v", due)
	}
	// Disconnects pause reminders and reconnect resumes the same idle spell.
	alerts = map[uint64]idleAlert{}
	idleDue([]bitcraft.AccountView{idle}, now, alerts, snooze(true))
	offline := idle
	offline.Connected = false
	if due := idleDue([]bitcraft.AccountView{offline}, now.Add(idleSnoozeInterval), alerts, snooze(true)); len(due) != 0 {
		t.Fatalf("snooze while offline = %+v", due)
	}
	if due := idleDue([]bitcraft.AccountView{idle}, now.Add(idleSnoozeInterval), alerts, snooze(true)); len(due) != 1 || !due[0].Repeat {
		t.Fatalf("snooze after reconnect = %+v", due)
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

func TestSatiationAlertDue(t *testing.T) {
	fresh := func() *App { return &App{satiationAlerted: map[uint64]bool{}} }
	change := func(value, max float64) bitcraft.Event {
		return bitcraft.Event{Kind: bitcraft.EventSatiationChanged, AccountID: 7, Value: value, Max: max}
	}
	a := fresh()
	if a.satiationAlertDue(change(37, 370), true, 10) {
		t.Fatal("exactly 10% notified at 10%")
	}
	if !a.satiationAlertDue(change(36.9, 370), true, 10) {
		t.Fatal("below 10% not notified")
	}
	if a.satiationAlertDue(change(30, 370), true, 10) {
		t.Fatal("further drop notified before recovery")
	}
	if a.satiationAlertDue(change(37, 370), true, 10) {
		t.Fatal("recovery to 10% notified")
	}
	if !a.satiationAlertDue(change(36, 370), true, 10) {
		t.Fatal("drop below 10% after recovery not notified")
	}
	if a.satiationAlertDue(change(0, 370), true, 10) {
		t.Fatal("second low episode drop notified")
	}
	if fresh().satiationAlertDue(change(0, 0), true, 10) {
		t.Fatal("unknown max notified")
	}

	b := fresh()
	if b.satiationAlertDue(change(5, 100), false, 10) {
		t.Fatal("disabled notified")
	}
	if !b.satiationAlertDue(change(4, 100), true, 10) {
		t.Fatal("still-low change after enabling not notified")
	}
	if b.satiationAlertDue(change(3, 100), false, 10) {
		t.Fatal("disabled repeat notified")
	}
	if b.satiationAlertDue(change(2, 100), true, 10) {
		t.Fatal("re-enabling during the same low episode notified again")
	}
	if b.satiationAlertDue(change(50, 100), false, 10) {
		t.Fatal("disabled recovery notified")
	}
	if !b.satiationAlertDue(change(9, 100), true, 10) {
		t.Fatal("new low episode after recovery while disabled not notified")
	}

	c := fresh()
	if c.satiationAlertDue(change(1, 100), true, 0) {
		t.Fatal("zero threshold notified")
	}
	if !c.satiationAlertDue(change(99.9, 100), true, 100) {
		t.Fatal("below 100% not notified at 100%")
	}
}

func TestBuffsEnded(t *testing.T) {
	online := func(buffs ...bitcraft.ActiveBuff) bitcraft.AccountView {
		return bitcraft.AccountView{EntityID: 7, Username: "A", Connected: true, HasData: true, Online: true, Buffs: buffs}
	}
	food := bitcraft.ActiveBuff{ID: 1, Name: "Pie", Category: bitcraft.BuffCategoryFood}
	elixir := bitcraft.ActiveBuff{ID: 2, Name: "Elixir", Category: bitcraft.BuffCategoryElixir}

	got := buffsEnded([]bitcraft.AccountView{online(food, elixir)}, []bitcraft.AccountView{online(elixir)})
	if len(got) != 1 || got[0].AccountID != 7 || len(got[0].Buffs) != 1 || got[0].Buffs[0].ID != 1 {
		t.Fatalf("ended = %+v", got)
	}
	if got := buffsEnded(nil, []bitcraft.AccountView{online(food)}); len(got) != 0 {
		t.Fatalf("first snapshot notified: %+v", got)
	}
	offline := online()
	offline.Online = false
	if got := buffsEnded([]bitcraft.AccountView{online(food)}, []bitcraft.AccountView{offline}); len(got) != 0 {
		t.Fatalf("offline notified: %+v", got)
	}
	disconnected := online()
	disconnected.Connected = false
	if got := buffsEnded([]bitcraft.AccountView{online(food)}, []bitcraft.AccountView{disconnected}); len(got) != 0 {
		t.Fatalf("disconnect notified: %+v", got)
	}
}

func TestBuffEndNoticesWiring(t *testing.T) {
	online := func(buffs ...bitcraft.ActiveBuff) bitcraft.AccountView {
		return bitcraft.AccountView{EntityID: 7, Username: "A", Connected: true, HasData: true, Online: true, Buffs: buffs}
	}
	pie := bitcraft.ActiveBuff{ID: 1, Name: "Pie", Family: "buff:food:pie", Category: bitcraft.BuffCategoryFood}
	work := bitcraft.ActiveBuff{ID: 2, Name: "Mining", Family: "buff:work:mining", Category: bitcraft.BuffCategoryWork}
	ready := func(buffs ...bitcraft.ActiveBuff) bitcraft.Snapshot {
		return bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Accounts: []bitcraft.AccountView{online(buffs...)}}
	}
	prev, next := ready(pie, work), ready()
	cfg := Config{Notifications: NotificationPrefs{Buffs: true, SilencedBuffs: []string{"category:work"}}}
	got := buffEndNotices(cfg, prev, next)
	if len(got) != 1 || got[0].AccountID != 7 || !slices.Equal(got[0].IDs, []int{1}) ||
		!slices.Equal(got[0].Names, []string{"Pie"}) {
		t.Fatalf("notices = %+v", got)
	}
	cfg.Notifications.Buffs = false
	if got := buffEndNotices(cfg, prev, next); len(got) != 0 {
		t.Fatalf("master off notices = %+v", got)
	}
	cfg.Notifications.Buffs = true
	prev.Static = 0
	if got := buffEndNotices(cfg, prev, next); len(got) != 0 {
		t.Fatalf("static not ready notices = %+v", got)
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

func newOverlayTestApp(t *testing.T) *App {
	t.Helper()
	a := newSettingsTestApp(t)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{Static: int(bitcraft.StaticReady)}, nil)
	a.accounts = ui.NewSignalFunc([]bitcraft.AccountView(nil), nil)
	a.locked = ui.NewSignal(false)
	a.opacity = ui.NewSignal(1.0)
	a.showPing = ui.NewSignal(false)
	a.notifyTick = ui.NewSignal(0)
	a.cardEls = map[uint64]ui.Element{}
	a.recentNotify = map[uint64][]recentNotify{}
	return a
}

func TestOverlayHeightTracksContent(t *testing.T) {
	a := newOverlayTestApp(t)
	card := bitcraft.AccountView{
		EntityID: 1, Username: "HUAJA", HasData: true, Online: true, Connected: true,
		Health: 150, MaxHealth: 150, Stamina: 350, MaxStamina: 350,
		Satiation: 300, MaxSatiation: 350, Region: 12, RegionName: "Dalen",
		Buffs: []bitcraft.ActiveBuff{{ID: 1, Name: "Haste"}, {ID: 2, Name: "Shield"}},
	}
	a.visible.Set([]bitcraft.AccountView{card})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 1)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	plain := a.rootEl.Size().Get().Height
	if plain <= 0 {
		t.Fatalf("overlay height = %v, want laid out content", plain)
	}
	withCurrent := card
	withCurrent.Current = &bitcraft.CurrentAction{ActionType: bitcraft.ActionCraft, Name: "Craft", Value: 34056, Max: 140000}
	a.visible.Set([]bitcraft.AccountView{withCurrent})
	tt.Frame()
	tt.Frame()
	current := a.rootEl.Size().Get().Height
	if current <= plain {
		t.Fatalf("height with current action = %v, want more than plain %v", current, plain)
	}
	offline := bitcraft.AccountView{EntityID: 2, Username: "HUAJAJA", HasData: true, RegionName: "Dalen"}
	a.visible.Set([]bitcraft.AccountView{withCurrent, offline})
	tt.Frame()
	tt.Frame()
	both := a.rootEl.Size().Get().Height
	if both <= current {
		t.Fatalf("height with second card = %v, want more than one card %v", both, current)
	}
	a.showCurrent.Set(false)
	tt.Frame()
	tt.Frame()
	if hidden := a.rootEl.Size().Get().Height; hidden >= both {
		t.Fatalf("height with current action hidden = %v, want less than %v", hidden, both)
	}
}

func TestIdleStatusLabel(t *testing.T) {
	now := time.Now()
	v := bitcraft.AccountView{IdleSince: now.Add(-30 * time.Second)}
	if got := idleStatusLabel(v, 31, now); got != "-" {
		t.Fatalf("before threshold = %q, want -", got)
	}
	if got := idleStatusLabel(v, 30, now); got == "-" {
		t.Fatal("at threshold = -, want idle")
	}
	if got := idleStatusLabel(bitcraft.AccountView{}, 0, now); got != "-" {
		t.Fatalf("no idle start = %q, want -", got)
	}
}

func TestOverlayIdleStatusUsesServerTime(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	snap := bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: time.Now().Add(10 * time.Minute)}
	a.snap = ui.NewSignalFunc(snap, nil)
	a.visible.Set([]bitcraft.AccountView{{
		EntityID: 1, Username: "HUAJA", HasData: true, Online: true, Connected: true,
		IdleSince: snap.Now.Add(-time.Duration(defaultIdleSeconds+1) * time.Second),
	}})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 800)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.Idle()) {
		t.Fatalf("server clock ahead: idle missing from %q", tt.Texts())
	}
	// Local clock ahead of the server: only 10 server seconds have passed,
	// so the idle label must stay hidden even though local time says otherwise.
	snap.Now = time.Now().Add(-10 * time.Minute)
	a.snap.Set(snap)
	a.visible.Set([]bitcraft.AccountView{{
		EntityID: 1, Username: "HUAJA", HasData: true, Online: true, Connected: true,
		IdleSince: snap.Now.Add(-10 * time.Second),
	}})
	tt.Frame()
	tt.Frame()
	if tt.HasText(locales.Idle()) {
		t.Fatalf("server clock behind: idle shown early in %q", tt.Texts())
	}
}

func TestOverlayShowsStunKnockoutAndWalkingStatus(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	now := time.Now()
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: now}, nil)
	a.visible.Set([]bitcraft.AccountView{
		{EntityID: 1, Username: "A", HasData: true, Online: true, Connected: true, Stunned: true},
		{EntityID: 2, Username: "B", HasData: true, Online: true, Connected: true, KnockedOut: true, IdleSince: now.Add(-time.Minute)},
		{EntityID: 3, Username: "C", HasData: true, Online: true, Connected: true, Travel: &bitcraft.Travel{Walking: true}},
	})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 900)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	for _, want := range []string{locales.StunnedLabel(), locales.KnockedOutLabel(), locales.WalkingLabel()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText(locales.Idle()) {
		t.Fatalf("knocked out should not show idle: %q", tt.Texts())
	}
}

func TestOverlayShowsOfflineWithCurrentAction(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: time.Now()}, nil)
	a.showCurrent.Set(true)
	a.visible.Set([]bitcraft.AccountView{{
		EntityID: 1, Username: "HUAJA", HasData: true, Online: false, Connected: false,
		Current: &bitcraft.CurrentAction{ActionType: bitcraft.ActionCraft, Name: "Craft", Value: 1, Max: 2},
	}})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 800)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.CurrentActionLabel()) || !tt.HasText(locales.Offline()) {
		t.Fatalf("offline card with current action = %q", tt.Texts())
	}
}

func TestVisibleAccounts(t *testing.T) {
	accs := []bitcraft.AccountView{
		{EntityID: 1, HasData: true, Online: true},
		{EntityID: 2, HasData: true, Online: false},
		{EntityID: 3, HasData: false},
	}
	if got := len(visibleAccounts(accs, false, nil)); got != 3 {
		t.Fatalf("all = %d", got)
	}
	got := visibleAccounts(accs, true, nil)
	if len(got) != 2 || got[0].EntityID != 1 || got[1].EntityID != 3 {
		t.Fatalf("hidden = %+v", got)
	}
	got = visibleAccounts(accs, false, []uint64{1, 3})
	if len(got) != 1 || got[0].EntityID != 2 {
		t.Fatalf("detached = %+v", got)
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

func TestBuffTipFadeDoesNotRestartForSameTarget(t *testing.T) {
	a := newOverlayTestApp(t)
	tt := ui.NewTester(func() { a.overlayCtx = ui.Current() }, 10, 10)
	t.Cleanup(tt.Close)
	tt.Frame()
	w := &fakeBuffTipWindow{visible: true}
	a.buffTipWin = w
	a.fadeBuffTip(w, 1)
	seq := a.buffFadeSeq
	a.fadeBuffTip(w, 1)
	if a.buffFadeSeq != seq {
		t.Fatalf("same-target fade restarted: seq %d -> %d", seq, a.buffFadeSeq)
	}
}

func TestBuffTipStatsFollowSignal(t *testing.T) {
	a := &App{buffTip: ui.NewSignalFunc(buffTip{
		Name: "A", Stats: []bitcraft.ActiveBuffStat{{Name: "Speed", Value: 0.1, Percent: true}},
	}, nil)}
	tt := ui.NewTester(func() { a.buffTipView() }, 200, 100)
	t.Cleanup(tt.Close)
	tt.Frame()
	if texts := tt.Texts(); !slices.Contains(texts, "Speed") {
		t.Fatalf("first tip texts = %q", texts)
	}
	a.buffTip.Set(buffTip{Name: "B", Stats: []bitcraft.ActiveBuffStat{{Name: "Stamina", Value: 1}}})
	tt.Frame()
	texts := tt.Texts()
	if !slices.Contains(texts, "Stamina") || slices.Contains(texts, "Speed") {
		t.Fatalf("updated tip texts = %q", texts)
	}
}

func newReorderTestApp(t *testing.T) *App {
	t.Helper()
	a := newSettingsTestApp(t)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{}, nil)
	a.accounts = ui.NewSignalFunc([]bitcraft.AccountView(nil), nil)
	a.settingsAccounts = ui.NewSignalFunc([]settingsAccount(nil), nil)
	a.hideOffline = ui.NewSignal(false)
	a.searchQuery = ui.NewSignal("")
	a.searchResults = ui.NewSignalFunc([]bitcraft.Player(nil), nil)
	a.searchError = ui.NewSignal("")
	a.searching = ui.NewSignal(false)
	a.searched = ui.NewSignal(false)
	views := []bitcraft.AccountView{
		{EntityID: 1, Username: "Alice", Region: 1},
		{EntityID: 2, Username: "Bob", Region: 1},
		{EntityID: 3, Username: "Carol", Region: 1},
	}
	a.snap.Set(bitcraft.Snapshot{Accounts: views})
	a.accounts.Set(views)
	a.syncSettingsAccounts(views)
	a.visible.Set(views)
	return a
}

func viewOrder(views []bitcraft.AccountView) []uint64 {
	ids := make([]uint64, len(views))
	for i, v := range views {
		ids[i] = v.EntityID
	}
	return ids
}

func settingsOrder(rows []settingsAccount) []uint64 {
	ids := make([]uint64, len(rows))
	for i, v := range rows {
		ids[i] = v.EntityID
	}
	return ids
}

func TestMoveAccountUpdatesOrdersRightAway(t *testing.T) {
	a := newReorderTestApp(t)
	a.moveAccount(1, 3, true) // Alice after Carol
	want := []uint64{2, 3, 1}
	if got := viewOrder(a.snap.Peek().Accounts); !slices.Equal(got, want) {
		t.Fatalf("snapshot order = %v, want %v", got, want)
	}
	if got := viewOrder(a.accounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("accounts order = %v, want %v", got, want)
	}
	if got := viewOrder(a.visible.Peek()); !slices.Equal(got, want) {
		t.Fatalf("overlay order = %v, want %v", got, want)
	}
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("settings order = %v, want %v", got, want)
	}

	a.moveAccount(2, 1, false) // Bob before Alice
	want = []uint64{3, 2, 1}
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("settings order = %v, want %v", got, want)
	}
	if got := viewOrder(a.visible.Peek()); !slices.Equal(got, want) {
		t.Fatalf("overlay order = %v, want %v", got, want)
	}
}

func TestSettingsAccountReorderDrag(t *testing.T) {
	a := newReorderTestApp(t)
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(cDark)).Children(func() {
			a.accountsTab(a.settingsAccounts)
		})
	}, 600, 700)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	carol, ok := tt.Find("Carol を並べ替え")
	if !ok {
		t.Fatal("Carol's reorder knob not found")
	}
	alice, ok := tt.Find("Alice")
	if !ok {
		t.Fatal("Alice's row not found")
	}
	from, to := carol.Center(), alice.Center()
	tt.Press(from, 0)
	tt.MoveTo(to)
	if got := a.accountDrag.Peek(); got != (accountDragState{id: 3, target: 1}) {
		t.Fatalf("drag state = %+v, want Carol before Alice", got)
	}
	// A snapshot arriving mid-drag must not rebuild rows under the drag.
	updated := slices.Clone(a.snap.Peek().Accounts)
	updated[2].Online = true
	a.syncSettingsAccounts(updated)
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, []uint64{1, 2, 3}) {
		t.Fatalf("settings rows rebuilt during drag: %v", got)
	}
	if got := a.accountDrag.Peek(); got != (accountDragState{id: 3, target: 1}) {
		t.Fatalf("drag state after snapshot = %+v", got)
	}
	tt.Release(to)
	if got := a.accountDrag.Peek(); got != (accountDragState{}) {
		t.Fatalf("drag state after drop = %+v, want cleared", got)
	}
	want := []uint64{3, 1, 2}
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("settings order after drop = %v, want %v", got, want)
	}
	if got := viewOrder(a.snap.Peek().Accounts); !slices.Equal(got, want) {
		t.Fatalf("snapshot order after drop = %v, want %v", got, want)
	}
	if got := viewOrder(a.visible.Peek()); !slices.Equal(got, want) {
		t.Fatalf("overlay order after drop = %v, want %v", got, want)
	}
	tt.Frame()

	// A press on the row outside the knob does not start a reorder.
	aliceName, ok := tt.Find("Alice")
	if !ok {
		t.Fatal("Alice's row not found")
	}
	bobName, ok := tt.Find("Bob")
	if !ok {
		t.Fatal("Bob's row not found")
	}
	tt.Drag(aliceName.Center(), bobName.Center())
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("order changed by pressing outside the knob: %v", got)
	}
	if got := a.accountDrag.Peek(); got != (accountDragState{}) {
		t.Fatalf("drag state after non-knob press = %+v", got)
	}

	// Dropping over the group's title, outside any row, puts the account
	// before the first row.
	bob, ok := tt.Find("Bob を並べ替え")
	if !ok {
		t.Fatal("Bob's reorder knob not found")
	}
	title, ok := tt.Find("登録済みアカウント")
	if !ok {
		t.Fatal("accounts title not found")
	}
	tt.Drag(bob.Center(), title.Center())
	want = []uint64{2, 3, 1}
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("settings order after title drop = %v, want %v", got, want)
	}

	// A point below the last row puts the dragged account at the end.
	last := a.accountRowEls[1].Bounds()
	a.dropAccountAt(a.settingsAccounts.Peek(), 2, ui.Point{X: last.X, Y: last.Y + last.H + 4})
	want = []uint64{3, 1, 2}
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("settings order after bottom drop = %v, want %v", got, want)
	}
	tt.Frame()

	// Escape cancels a drag without changing the order or leaving state.
	bob, ok = tt.Find("Bob を並べ替え")
	if !ok {
		t.Fatal("Bob's reorder knob not found")
	}
	aliceName, ok = tt.Find("Alice")
	if !ok {
		t.Fatal("Alice's row not found")
	}
	from, to = bob.Center(), aliceName.Center()
	tt.Press(from, 0)
	tt.MoveTo(to)
	if got := a.accountDrag.Peek(); got != (accountDragState{id: 2, target: 1}) {
		t.Fatalf("drag state = %+v, want Bob before Alice", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(to)
	if got := a.accountDrag.Peek(); got != (accountDragState{}) {
		t.Fatalf("drag state after Escape = %+v, want cleared", got)
	}
	if got := settingsOrder(a.settingsAccounts.Peek()); !slices.Equal(got, want) {
		t.Fatalf("settings order after Escape = %v, want %v", got, want)
	}
}

// The drop line sits in the middle of the gap between cards, not on a
// card's top or bottom edge.
func TestSettingsAccountDropLineInCardGap(t *testing.T) {
	a := newReorderTestApp(t)
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(cDark)).Children(func() {
			a.accountsTab(a.settingsAccounts)
		})
	}, 600, 700)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	alice, ok := tt.Find("Alice を並べ替え")
	if !ok {
		t.Fatal("Alice's reorder knob not found")
	}
	bobKnob, ok := tt.Find("Bob を並べ替え")
	if !ok {
		t.Fatal("Bob's reorder knob not found")
	}
	// Drag Alice to the lower half of Bob: the insertion point is between
	// Bob and Carol.
	tt.Press(alice.Center(), 0)
	to := bobKnob.Center()
	to.Y += 45
	tt.MoveTo(to)
	tt.Frame()
	defer tt.Release(to)

	bob := a.accountRowEls[2].Bounds()
	carol := a.accountRowEls[3].Bounds()
	img := tt.Image()
	if img == nil {
		t.Fatal("no frame image")
	}
	sx := float32(img.Bounds().Dx()) / 600
	sy := float32(img.Bounds().Dy()) / 700
	hasAccent := func(yDip float32) bool {
		y := int(yDip * sy)
		if y < 0 || y >= img.Bounds().Dy() {
			return false
		}
		x0, x1 := int(bob.X*sx), int((bob.X+bob.W)*sx)
		if x0 < 0 {
			x0 = 0
		}
		if x1 > img.Bounds().Dx() {
			x1 = img.Bounds().Dx()
		}
		for x := x0; x < x1; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			r8, g8, b8 := r>>8, g>>8, b>>8
			// The drag copy is translucent over the line, so accept the
			// accent colour blended with the card behind it.
			if r8 >= 60 && r8 > g8 && g8 > b8 && r8-b8 >= 25 {
				return true
			}
		}
		return false
	}
	lineY := (bob.Y+bob.H+carol.Y)/2 - 1
	if !hasAccent(lineY) && !hasAccent(lineY+1) {
		t.Fatalf("no drop line in the gap between Bob and Carol at y=%v (bob bottom %v, carol top %v)", lineY, bob.Y+bob.H, carol.Y)
	}
	if hasAccent(bob.Y + bob.H - 1) {
		t.Fatal("drop line is on Bob's bottom edge, want the gap center")
	}
	if hasAccent(carol.Y) {
		t.Fatal("drop line is on Carol's top edge, want the gap center")
	}
}
