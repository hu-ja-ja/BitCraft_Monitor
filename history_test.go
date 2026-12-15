package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func TestAppendNotifyRecord(t *testing.T) {
	got := appendNotifyRecord(nil, notifyRecord{id: 1}, 2)
	got = appendNotifyRecord(got, notifyRecord{id: 2}, 2)
	got = appendNotifyRecord(got, notifyRecord{id: 3}, 2)
	if len(got) != 2 || got[0].id != 3 || got[1].id != 2 {
		t.Fatalf("append = %+v, want newest two", got)
	}
	if got := appendNotifyRecord(got, notifyRecord{id: 4}, 0); got != nil {
		t.Fatalf("limit 0 = %+v, want nil", got)
	}
}

func TestAppendHistoryRecord(t *testing.T) {
	a := newHistoryTestApp(t)
	at := time.Date(2026, 12, 20, 12, 34, 56, 0, time.Local)
	n := notice{account: "Alice", value: 50, max: 100}
	a.appendHistoryRecord(notifyTest, n, 7, at)
	if len(a.notifyHistory.Peek()) != 0 {
		t.Fatal("test notification entered the history")
	}
	a.appendHistoryRecord(notifyHealth, n, 7, at)
	a.appendHistoryRecord(notifyStamina, notice{account: "Bob", value: 100, max: 100}, 8, at.Add(time.Second))
	records := a.notifyHistory.Peek()
	if len(records) != 2 {
		t.Fatalf("records = %+v, want two", records)
	}
	if records[0].id != 2 || records[0].kind != notifyStamina || records[0].accountID != 8 || !records[0].at.Equal(at.Add(time.Second)) {
		t.Fatalf("newest record = %+v", records[0])
	}
	if records[1].id != 1 || records[1].kind != notifyHealth || records[1].accountID != 7 || !records[1].at.Equal(at) || !reflect.DeepEqual(records[1].notice, n) {
		t.Fatalf("first record = %+v", records[1])
	}
}

func TestDeleteAccountDropsHistory(t *testing.T) {
	a := newHistoryTestApp(t)
	st := a.accountSignalsFor(7)
	st.custom.Set(true)
	st.showHistory.Set(false)
	a.applyAccountSettings(7, st)
	a.notifyHistory.Set([]notifyRecord{
		{id: 1, accountID: 7},
		{id: 2, accountID: 8},
		{id: 3, accountID: 7},
	})
	a.deleteAccountSettings(7)
	records := a.notifyHistory.Peek()
	if len(records) != 1 || records[0].id != 2 {
		t.Fatalf("history after deleting account 7 = %+v, want only account 8's record", records)
	}
}

func TestNotifyHistoryStaticDataRefresh(t *testing.T) {
	a := newHistoryTestApp(t)
	now := time.Date(2026, 12, 20, 12, 34, 56, 0, time.Local)
	a.notifyHistory.Set([]notifyRecord{{
		id: 1, at: now, accountID: 7, kind: notifyPlaceable,
		notice: notice{account: "Alice", placeableID: 10, count: 1},
	}})
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.notifyHistoryView()
	}, historyWidth, historyDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText("設置物 10 の成長が完了しました") {
		t.Fatalf("fallback placeable name missing: %q", tt.Texts())
	}
	a.historyStatic.Set(&bitcraft.Static{Placeables: map[int]string{10: "トマト"}})
	tt.Frame()
	if !tt.HasText("トマト の成長が完了しました") || tt.HasText("設置物 10") {
		t.Fatalf("history names did not refresh with new game data: %q", tt.Texts())
	}
}

func TestNoticeBodiesFollowLocale(t *testing.T) {
	st := &bitcraft.Static{
		Placeables:      map[int]string{10: "基本のルアー"},
		PlaceableGrowth: map[int]bool{10: false},
		Buffs:           map[int]bitcraft.Buff{1: {Name: "パイ"}},
	}
	cases := []struct {
		name   string
		kind   notifyKind
		notice notice
		ja, en string
	}{
		{
			name:   "stamina",
			kind:   notifyStamina,
			notice: notice{account: "Alice", value: 100, max: 100},
			ja:     "Alice: スタミナが最大になりました (100/100)",
			en:     "Alice: stamina is full (100/100)",
		},
		{
			name:   "health",
			kind:   notifyHealth,
			notice: notice{account: "Alice", value: 50, max: 100},
			ja:     "Alice: HPが 50 減りました (50/100)",
			en:     "Alice: HP dropped by 50 (50/100)",
		},
		{
			name:   "satiation",
			kind:   notifySatiation,
			notice: notice{account: "Alice", threshold: 25, value: 20, max: 100},
			ja:     "Alice: 満腹度が 25% を下回りました (20/100)",
			en:     "Alice: satiation dropped below 25% (20/100)",
		},
		{
			name:   "passive many",
			kind:   notifyPassive,
			notice: notice{account: "Alice", recipeID: 99, count: 2},
			ja:     "Alice: 不明な設備 で レシピ 99 が 2 件完成しました",
			en:     "Alice: Unknown station finished Recipe 99, 2 crafts",
		},
		{
			name:   "placeable",
			kind:   notifyPlaceable,
			notice: notice{account: "Alice", placeableID: 10, count: 1},
			ja:     "Alice: 基本のルアー の成長が完了しました",
			en:     "Alice: 基本のルアー finished growing",
		},
		{
			name:   "placeable gone many",
			kind:   notifyPlaceableGone,
			notice: notice{account: "Alice", placeableID: 10, count: 2},
			ja:     "Alice: 基本のルアー が 2 件消滅しました",
			en:     "Alice: 基本のルアー disappeared, 2 placeables",
		},
		{
			name:   "active craft",
			kind:   notifyActive,
			notice: notice{account: "Alice", action: bitcraft.ActionCraft, recipeID: 99, building: "工房"},
			ja:     "Alice: クラフト · レシピ 99 · 工房 が終了しました",
			en:     "Alice: Crafting · Recipe 99 · 工房 finished",
		},
		{
			name:   "travel",
			kind:   notifyTravel,
			notice: notice{account: "Alice"},
			ja:     "Alice: 移動が完了しました",
			en:     "Alice: travel finished",
		},
		{
			name:   "idle",
			kind:   notifyIdle,
			notice: notice{account: "Alice", seconds: 45},
			ja:     "Alice: 45秒間、操作や動作がありません",
			en:     "Alice: no activity for 45 seconds",
		},
		{
			name:   "buff",
			kind:   notifyBuff,
			notice: notice{account: "Alice", buffIDs: []int{1, 99}, buffNames: []string{"Old Pie", "Mystery"}},
			ja:     "Alice: パイ, Mystery の効果が終了しました",
			en:     "Alice: パイ, Mystery ended",
		},
	}
	tt := ui.NewTester(func() {}, 1, 1)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	for _, tc := range cases {
		if got := tc.notice.body(tc.kind, st); got != tc.ja {
			t.Errorf("%s ja = %q, want %q", tc.name, got, tc.ja)
		}
		account, message := tc.notice.logParts(tc.kind, st)
		if account != "Alice" || account+": "+message != tc.ja {
			t.Errorf("%s log parts = %q, %q; want name split from %q", tc.name, account, message, tc.ja)
		}
		tt.SetLocale("en")
		if got := tc.notice.body(tc.kind, st); got != tc.en {
			t.Errorf("%s en = %q, want %q", tc.name, got, tc.en)
		}
		tt.SetLocale("ja")
	}
	if got := notifyTitle(notifyHealth); got != "HP減少" {
		t.Fatalf("ja title = %q", got)
	}
	tt.SetLocale("en")
	if got := notifyTitle(notifyHealth); got != "HP decreased" {
		t.Fatalf("en title = %q", got)
	}
}

func textContaining(list []string, want string) (string, bool) {
	if i := indexContaining(list, want); i >= 0 {
		return list[i], true
	}
	return "", false
}

func indexContaining(list []string, want string) int {
	for i, s := range list {
		if strings.Contains(s, want) {
			return i
		}
	}
	return -1
}

func newHistoryTestApp(t *testing.T) *App {
	t.Helper()
	a := newSettingsTestApp(t)
	a.historyOpacity = ui.NewSignal(0.8)
	a.historyBottomUp = ui.NewSignal(a.cfg.Get().Panel.HistoryBottomUp)
	a.historyOpenOnStart = ui.NewSignal(a.cfg.Get().Panel.HistoryOpenOnStart)
	a.historyToday = ui.NewSignal("2026-12-20")
	a.notifyHistory = ui.NewSignalFunc([]notifyRecord(nil), nil)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	a.locale = ui.NewSignal("ja")
	a.gameLocale = ui.NewSignal("en")
	a.alwaysOnTop = ui.NewSignal(false)
	a.locked = ui.NewSignal(false)
	a.historyHeight = historyDefaultHeight
	return a
}

func TestNoticeGameNamesFollowStatic(t *testing.T) {
	tt := ui.NewTester(func() {}, 1, 1)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	st := &bitcraft.Static{
		Buildings:     map[int]string{10: "織機"},
		Recipes:       map[int]bitcraft.Recipe{5: {ID: 5, Name: "板を作る", Actions: 10}},
		Constructions: map[int]bitcraft.Construction{500: {Name: "Wall", BuildingID: 10}},
		Resources:     map[int]bitcraft.Resource{42: {Name: "鉱石"}},
	}
	cases := []struct {
		name string
		n    notice
		want string
	}{
		{
			"craft building",
			notice{account: "Alice", action: bitcraft.ActionCraft, recipeID: 5, buildingDesc: 10, building: "Loom"},
			"Alice: クラフト · 板を作る · 織機 が終了しました",
		},
		{
			"build construction",
			notice{account: "Alice", action: bitcraft.ActionBuild, recipeID: 500, building: "Old Wall"},
			"Alice: 建築 · 織機 が終了しました",
		},
		{
			"gather resource",
			notice{account: "Alice", action: bitcraft.ActionExtract, resourceID: 42, target: "Old Ore"},
			"Alice: 採集 · 鉱石 が終了しました",
		},
	}
	for _, tc := range cases {
		if got := tc.n.body(notifyActive, st); got != tc.want {
			t.Errorf("%s body = %q, want %q", tc.name, got, tc.want)
		}
	}
	st.Buildings[10] = "Loom"
	st.Recipes[5] = bitcraft.Recipe{ID: 5, Name: "Make Plank", Actions: 10}
	st.Resources[42] = bitcraft.Resource{Name: "Ore"}
	tt.SetLocale("en")
	if got := cases[0].n.body(notifyActive, st); got != "Alice: Crafting · Make Plank · Loom finished" {
		t.Fatalf("switched craft = %q", got)
	}
	if got := cases[1].n.body(notifyActive, st); got != "Alice: Building · Loom finished" {
		t.Fatalf("switched build = %q", got)
	}
	if got := cases[2].n.body(notifyActive, st); got != "Alice: Extracting · Ore finished" {
		t.Fatalf("switched gather = %q", got)
	}
}

func TestPlaceableUnknownKindRechecksStatic(t *testing.T) {
	tt := ui.NewTester(func() {}, 1, 1)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	kind, n := placeableNotice(nil, bitcraft.Event{PlaceableID: 10, Count: 1}, "Alice")
	if kind != notifyPlaceable || !n.placeableUnknown {
		t.Fatalf("unloaded placeable notice = %d %+v", kind, n)
	}
	gone := &bitcraft.Static{Placeables: map[int]string{10: "Tomato"}, PlaceableGrowth: map[int]bool{10: false}}
	if body := n.body(kind, gone); body != "Alice: Tomato disappeared" {
		t.Fatalf("rechecked gone body = %q", body)
	}
	grown := &bitcraft.Static{Placeables: map[int]string{10: "Tomato"}, PlaceableGrowth: map[int]bool{10: true}}
	if body := n.body(kind, grown); body != "Alice: Tomato finished growing" {
		t.Fatalf("rechecked grown body = %q", body)
	}
}

func TestNotifyHistoryViewFiltersLocales(t *testing.T) {
	a := newHistoryTestApp(t)
	a.historyBottomUp.Set(false)
	st := a.accountSignalsFor(7)
	st.custom.Set(true)
	st.showHistory.Set(true)
	now := time.Date(2026, 12, 20, 12, 34, 56, 0, time.Local)
	older := notifyRecord{
		id: 1, at: now.Add(-time.Minute), accountID: 8, kind: notifyStamina,
		notice: notice{account: "Bob", value: 100, max: 100},
	}
	newer := notifyRecord{
		id: 2, at: now, accountID: 7, kind: notifyHealth,
		notice: notice{account: "Alice", value: 50, max: 100},
	}
	a.notifyHistory.Set(appendNotifyRecord(a.notifyHistory.Peek(), older, notifyHistoryLimit))
	a.notifyHistory.Set(appendNotifyRecord(a.notifyHistory.Peek(), newer, notifyHistoryLimit))

	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.notifyHistoryView()
	}, historyWidth, historyDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	const (
		healthJa  = "HPが 50 減りました (50/100)"
		staminaJa = "スタミナが最大になりました (100/100)"
		healthEn  = "HP dropped by 50 (50/100)"
		staminaEn = "stamina is full (100/100)"
	)
	texts := tt.Texts()
	healthIdx, staminaIdx := indexContaining(texts, healthJa), indexContaining(texts, staminaJa)
	if healthIdx < 0 || staminaIdx < 0 || healthIdx > staminaIdx {
		t.Fatalf("history rows not newest first: %q", texts)
	}
	if !tt.HasText("Alice") || !tt.HasText(healthJa) || !tt.HasText("2 件") {
		t.Fatalf("ja history content missing: %q", texts)
	}
	if row, ok := textContaining(texts, healthJa); !ok || !strings.HasPrefix(row, "12:34") {
		t.Fatalf("today's entry should start with its time only: %q, %v", row, ok)
	}
	if tt.HasText("12/20 12:34") || tt.HasText("2026-12-20 12:34:56") || tt.HasText("Alice: HPが 50 減りました (50/100)") {
		t.Fatalf("history kept today's date, the year, seconds or name prefix: %q", texts)
	}

	lang = "en"
	a.locale.Set("en")
	tt.SetLocale("en")
	tt.Frame()
	texts = tt.Texts()
	if tt.HasText("HPが 50 減りました (50/100)") || tt.HasText("スタミナが最大になりました (100/100)") {
		t.Fatalf("ja text stayed after locale change: %q", texts)
	}
	if !tt.HasText(healthEn) || !tt.HasText(staminaEn) || !tt.HasText("Notification history") || !tt.HasText("2 items") {
		t.Fatalf("en history content missing: %q", texts)
	}

	st.showHistory.Set(false)
	tt.Frame()
	texts = tt.Texts()
	if tt.HasText(healthEn) || tt.HasText("Alice") || !tt.HasText(staminaEn) || !tt.HasText("1 item") {
		t.Fatalf("hidden account still shown or wrong count: %q", texts)
	}
	st.showHistory.Set(true)
	tt.Frame()
	if !tt.HasText(healthEn) || !tt.HasText("Alice") {
		t.Fatalf("history did not return when shown again: %q", tt.Texts())
	}

	// Crossing midnight adds the date to entries from the day before.
	a.historyToday.Set("2026-12-21")
	tt.Frame()
	row, ok := textContaining(tt.Texts(), healthEn)
	if !ok || !strings.HasPrefix(row, "12/20 12:34 ") {
		t.Fatalf("previous day's entry did not gain its date: %q, %v", row, ok)
	}
}

func TestHistoryTimestamp(t *testing.T) {
	cases := []struct {
		at    time.Time
		today string
		want  string
	}{
		{time.Date(2026, 12, 20, 16, 28, 0, 0, time.Local), "2026-12-20", "16:28"},
		{time.Date(2026, 12, 19, 23, 59, 59, 0, time.Local), "2026-12-20", "12/19 23:59"},
		{time.Date(2026, 12, 18, 0, 5, 0, 0, time.Local), "2026-12-20", "12/18 00:05"},
	}
	for _, tc := range cases {
		if got := historyTimestamp(tc.at, tc.today); got != tc.want {
			t.Errorf("historyTimestamp(%v, %q) = %q, want %q", tc.at, tc.today, got, tc.want)
		}
	}
}

func TestNotifyHistoryWindowDragsFromBody(t *testing.T) {
	a := newHistoryTestApp(t)
	now := time.Date(2026, 12, 20, 12, 34, 56, 0, time.Local)
	a.notifyHistory.Set([]notifyRecord{{
		id: 1, at: now, accountID: 7, kind: notifyStamina,
		notice: notice{account: "Alice", value: 100, max: 100},
	}})
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.notifyHistoryView()
	}, historyWidth, historyDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	rowText, ok := textContaining(tt.Texts(), "スタミナが最大になりました (100/100)")
	row, found := tt.Find(rowText)
	if !ok || !found {
		t.Fatalf("history row missing: %v, %v", ok, found)
	}
	tt.ClickAt(row.Center())
	if tt.WindowDrags() != 1 {
		t.Fatalf("dragging the log row moved the window %d times, want 1", tt.WindowDrags())
	}
	tt.ClickAt(ui.Point{X: 2, Y: 150})
	if tt.WindowDrags() != 2 {
		t.Fatalf("dragging the window margin moved the window %d times, want 2", tt.WindowDrags())
	}
}

func TestNotifyHistoryResizeKnobAndLock(t *testing.T) {
	a := newHistoryTestApp(t)
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.notifyHistoryView()
	}, historyWidth, historyDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	knob, ok := tt.Find("ドラッグで高さを変更")
	if !ok {
		t.Fatalf("resize knob missing: %q", tt.Texts())
	}
	start := knob.Center()
	tt.Drag(start, ui.Point{X: start.X, Y: start.Y - 60})
	if a.historyHeight != historyDefaultHeight-60 {
		t.Fatalf("height after upward drag = %d, want %d", a.historyHeight, historyDefaultHeight-60)
	}
	a.resizeNotifyHistory(10)
	if a.historyHeight != historyMinHeight {
		t.Fatalf("height after shrinking past limit = %d, want %d", a.historyHeight, historyMinHeight)
	}
	a.resizeNotifyHistory(2000)
	if a.historyHeight != historyMaxHeight {
		t.Fatalf("height after growing past limit = %d, want %d", a.historyHeight, historyMaxHeight)
	}
	// Growing downward can follow a pointer past the old bottom edge.
	a.historyHeight = historyDefaultHeight - 60
	tt.Frame()
	if knob, ok = tt.Find("ドラッグで高さを変更"); !ok {
		t.Fatalf("resize knob missing: %q", tt.Texts())
	}
	start = knob.Center()
	tt.Drag(start, ui.Point{X: start.X, Y: start.Y + 60})
	if a.historyHeight != historyDefaultHeight {
		t.Fatalf("height after downward drag = %d, want %d", a.historyHeight, historyDefaultHeight)
	}

	a.locked.Set(true)
	tt.Frame()
	if _, ok := tt.Find("ドラッグで高さを変更"); ok {
		t.Fatal("resize knob stayed visible while locked")
	}
	if _, ok := tt.Find("閉じる"); ok {
		t.Fatal("close button stayed visible while locked")
	}
	if _, ok := tt.Find("ロック解除"); !ok {
		t.Fatalf("unlock button missing while locked: %q", tt.Texts())
	}
	a.locked.Set(false)
	tt.Frame()
	if _, ok := tt.Find("ドラッグで高さを変更"); !ok {
		t.Fatal("resize knob did not return after unlocking")
	}
	if _, ok := tt.Find("閉じる"); !ok {
		t.Fatal("close button did not return after unlocking")
	}
}

func TestNotifyHistoryOrderSwitch(t *testing.T) {
	a := newHistoryTestApp(t)
	a.historyBottomUp.Set(false)
	st := a.accountSignalsFor(7)
	st.custom.Set(true)
	st.showHistory.Set(true)
	now := time.Date(2026, 12, 20, 12, 34, 56, 0, time.Local)
	older := notifyRecord{
		id: 1, at: now.Add(-time.Minute), accountID: 7, kind: notifyStamina,
		notice: notice{account: "Alice", value: 100, max: 100},
	}
	newer := notifyRecord{
		id: 2, at: now, accountID: 7, kind: notifyHealth,
		notice: notice{account: "Alice", value: 50, max: 100},
	}
	a.notifyHistory.Set(appendNotifyRecord(a.notifyHistory.Peek(), older, notifyHistoryLimit))
	a.notifyHistory.Set(appendNotifyRecord(a.notifyHistory.Peek(), newer, notifyHistoryLimit))

	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.notifyHistoryView()
	}, historyWidth, historyDefaultHeight)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	const (
		health  = "HPが 50 減りました (50/100)"
		stamina = "スタミナが最大になりました (100/100)"
	)
	texts := tt.Texts()
	healthIdx, staminaIdx := indexContaining(texts, health), indexContaining(texts, stamina)
	if healthIdx < 0 || staminaIdx < 0 || healthIdx > staminaIdx {
		t.Fatalf("default top-up order wrong: %q", texts)
	}

	a.historyBottomUp.Set(true)
	tt.Frame()
	texts = tt.Texts()
	healthIdx, staminaIdx = indexContaining(texts, health), indexContaining(texts, stamina)
	if healthIdx < 0 || staminaIdx < 0 || staminaIdx > healthIdx {
		t.Fatalf("bottom-up order wrong: %q", texts)
	}
	staminaRow, _ := textContaining(texts, stamina)
	top, ok := tt.Find(staminaRow)
	if !ok || top.Y < 180 {
		t.Fatalf("few bottom-up rows did not settle at the bottom: %v, %v", top, ok)
	}

	a.historyBottomUp.Set(false)
	tt.Frame()
	texts = tt.Texts()
	healthIdx, staminaIdx = indexContaining(texts, health), indexContaining(texts, stamina)
	if healthIdx < 0 || staminaIdx < 0 || healthIdx > staminaIdx {
		t.Fatalf("restored top-up order wrong: %q", texts)
	}
}

func TestNotifyHistorySettingsPersist(t *testing.T) {
	a := newHistoryTestApp(t)
	a.opacity = ui.NewSignal(0.8)
	a.hideOffline = ui.NewSignal(false)
	a.showPing = ui.NewSignal(false)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{}, nil)
	a.settingsTab = ui.NewSignal(2)
	a.settingsAccounts = ui.NewSignalFunc([]settingsAccount(nil), nil)
	a.notifyFocus = ui.NewSignal(true)
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.settingsView()
	}, 640, 760)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	if !tt.HasText("通知履歴") || !tt.HasText("下から積み上げる") ||
		!tt.HasText("オンは新しい通知を下に、オフは上に並べます。") ||
		!tt.HasText("起動時に開く") {
		t.Fatalf("history settings missing: %q", tt.Texts())
	}
	if !a.historyBottomUp.Peek() || !a.cfg.Get().Panel.HistoryBottomUp {
		t.Fatal("bottom-up history order is not on by default")
	}
	a.historyBottomUp.Set(false)
	tt.Frame()
	if a.cfg.Get().Panel.HistoryBottomUp {
		t.Fatal("turning the setting off did not persist")
	}
	a.historyBottomUp.Set(true)
	tt.Frame()
	if !a.cfg.Get().Panel.HistoryBottomUp {
		t.Fatal("turning the setting back on did not persist")
	}
	if a.historyOpenOnStart.Peek() || a.cfg.Get().Panel.HistoryOpenOnStart {
		t.Fatal("open on startup is not off by default")
	}
	a.historyOpenOnStart.Set(true)
	tt.Frame()
	if !a.cfg.Get().Panel.HistoryOpenOnStart {
		t.Fatal("turning open on startup on did not persist")
	}
	a.historyOpenOnStart.Set(false)
	tt.Frame()
	if a.cfg.Get().Panel.HistoryOpenOnStart {
		t.Fatal("turning open on startup off did not persist")
	}
}

func TestNotifyHistoryBottomUpFollowsNewest(t *testing.T) {
	a := newHistoryTestApp(t)
	a.historyBottomUp.Set(true)
	st := a.accountSignalsFor(7)
	st.custom.Set(true)
	st.showHistory.Set(true)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	add := func(id uint64, value int) {
		rec := notifyRecord{
			id: id, at: now.Add(time.Duration(value) * time.Minute), accountID: 7, kind: notifyStamina,
			notice: notice{account: "Alice", value: float64(value), max: 100},
		}
		a.notifyHistory.Set(appendNotifyRecord(a.notifyHistory.Peek(), rec, notifyHistoryLimit))
	}
	for i := 1; i <= 10; i++ {
		add(uint64(i), i)
	}

	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.notifyHistoryView()
	}, historyWidth, 260)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	newestText, textOK := textContaining(tt.Texts(), "スタミナが最大になりました (10/100)")
	newest, ok := tt.Find(newestText)
	if !textOK || !ok || newest.Y < 100 || newest.Y > 240 {
		t.Fatalf("newest row is not at the bottom of the viewport: %v, %v, %v", newest, ok, textOK)
	}
	add(11, 11)
	tt.Frame()
	newestText, textOK = textContaining(tt.Texts(), "スタミナが最大になりました (11/100)")
	newest, ok = tt.Find(newestText)
	if !textOK || !ok || newest.Y > 240 {
		t.Fatalf("bottom-up list did not follow the new row: %v, %v, %v", newest, ok, textOK)
	}
}

func TestAccountShowHistoryDefaultsAndPersists(t *testing.T) {
	a := newSettingsTestApp(t)
	if !a.accountShowsHistory(7) {
		t.Fatal("account without custom settings is hidden from history")
	}
	st := a.accountSignalsFor(7)
	st.custom.Set(true)
	st.showHistory.Set(false)
	a.applyAccountSettings(7, st)
	if a.accountShowsHistory(7) {
		t.Fatal("history switch off did not hide the account")
	}
	saved, ok := a.cfg.Get().AccountPrefs[7]
	if !ok || saved.ShowHistory {
		t.Fatalf("saved custom settings = %+v, ok = %v", saved, ok)
	}
	st.custom.Set(false)
	if !a.accountShowsHistory(7) {
		t.Fatal("account fell back to hidden after disabling custom settings")
	}
}
