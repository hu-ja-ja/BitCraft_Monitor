package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func placeableFilterTestStatic() *bitcraft.Static {
	st := &bitcraft.Static{}
	st.Placeables = map[int]string{1: "Growing Tomato", 2: "Grown Tomato", 3: "Mature Maple Tree", 4: "Grown Starbulb"}
	st.PlaceableTags = map[int]string{1: "Farmed Crop", 2: "Farmed Crop", 3: "Plantable Tree", 4: "Farmed Crop"}
	st.PlaceableTiers = map[int]int{1: 2, 2: 1, 3: 1, 4: 2}
	st.PlaceableFinal = map[int]bool{2: true, 3: true, 4: true}
	st.PlaceableGroupLabels = map[string]string{"Farmed Crop": "Farmed Crops", "Plantable Tree": "Trees"}
	return st
}

func TestPlaceableFilterToggle(t *testing.T) {
	items := placeableFilterTestStatic().PlaceableItems()
	var list []string
	list = setPlaceableItemSilenced(list, items, items[0], true)
	if !slices.Equal(list, []string{"placeable:2"}) {
		t.Fatalf("one silenced = %v", list)
	}
	list = setPlaceableItemSilenced(list, items, items[1], true)
	if !slices.Equal(list, []string{"group:Farmed Crop"}) {
		t.Fatalf("all group silenced = %v", list)
	}
	list = setPlaceableItemSilenced(list, items, items[0], false)
	if !slices.Equal(list, []string{"placeable:4"}) {
		t.Fatalf("expanded group = %v", list)
	}
	list = setPlaceableGroupSilenced(list, items, "Farmed Crop", false)
	if len(list) != 0 {
		t.Fatalf("group alert = %v", list)
	}
	list = setPlaceableGroupSilenced(list, items, "Farmed Crop", true)
	if !slices.Equal(list, []string{"group:Farmed Crop"}) {
		t.Fatalf("group silence = %v", list)
	}
	list = setAllPlaceablesSilenced(list, items, true)
	if !slices.Equal(list, []string{"group:Farmed Crop", "group:Plantable Tree"}) {
		t.Fatalf("all silence = %v", list)
	}
	list = setAllPlaceablesSilenced(list, items, false)
	if len(list) != 0 {
		t.Fatalf("all alert = %v", list)
	}
	list = setAllPlaceablesSilenced([]string{"group:Other", "placeable:999"}, items[:2], true)
	if !slices.Equal(list, []string{"group:Farmed Crop", "group:Other", "placeable:999"}) {
		t.Fatalf("partial silence = %v", list)
	}
}

func TestPlaceableAlertEnabled(t *testing.T) {
	st := placeableFilterTestStatic()
	on := AccountNotificationPrefs{Placeable: true}
	off := AccountNotificationPrefs{}
	if placeableAlertEnabled(off, nil, st, 3) {
		t.Fatal("placeable alerted with master switch off")
	}
	if !placeableAlertEnabled(on, nil, st, 3) {
		t.Fatal("placeable silenced without filter entry")
	}
	if placeableAlertEnabled(on, []string{"group:Plantable Tree"}, st, 3) {
		t.Fatal("placeable alerted with group silenced")
	}
	if placeableAlertEnabled(on, []string{"placeable:3"}, st, 3) {
		t.Fatal("placeable alerted with item silenced")
	}
	if !placeableAlertEnabled(on, []string{"placeable:2", "group:Farmed Crop"}, st, 3) {
		t.Fatal("unrelated filter entries silenced the placeable")
	}
	// While static data is loading the group is unknown, but item keys still match.
	if !placeableAlertEnabled(on, []string{"placeable:1"}, nil, 3) {
		t.Fatal("item key did not match without static data")
	}
	if placeableAlertEnabled(on, []string{"group:Other"}, nil, 3) {
		t.Fatal("unknown placeable did not fall back to the Other group")
	}
}

func TestPlaceableEventRoute(t *testing.T) {
	st := placeableFilterTestStatic()
	st.Placeables[5] = "Hungry Sagi Bird"
	st.PlaceableTags[5] = "Tameable Animal"
	st.PlaceableTiers[5] = 1
	st.PlaceableCare = map[int]int{5: 1}
	on := AccountNotificationPrefs{Placeable: true}
	off := AccountNotificationPrefs{}
	if got := placeableEventRouteFor(on, nil, st, 5); got != placeableRouteCare {
		t.Fatalf("care route = %v", got)
	}
	if got := placeableEventRouteFor(on, []string{"placeable:5"}, st, 5); got != placeableRouteNone {
		t.Fatalf("silenced care item route = %v", got)
	}
	if got := placeableEventRouteFor(on, []string{"group:Tameable Animal"}, st, 5); got != placeableRouteNone {
		t.Fatalf("group silenced care route = %v", got)
	}
	if got := placeableEventRouteFor(on, nil, st, 3); got != placeableRouteNormal {
		t.Fatalf("normal route = %v", got)
	}
	if got := placeableEventRouteFor(off, nil, st, 5); got != placeableRouteNone {
		t.Fatalf("master off route = %v", got)
	}
	if got := placeableEventRouteFor(on, nil, nil, 5); got != placeableRouteNone {
		t.Fatalf("nil static route = %v", got)
	}
}

func TestPlaceableFilterRowsAndSearch(t *testing.T) {
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	a.historyStatic.Set(placeableFilterTestStatic())
	a.placeableSilenced.Set([]string{"placeable:2"})

	rows := a.placeableFilterRows()
	if len(rows) != 5 || !rows[0].header || rows[0].group != "Farmed Crop" || rows[0].alerting != 1 || rows[0].total != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1].key != "placeable:2" || !rows[1].silenced || rows[2].key != "placeable:4" || rows[2].silenced {
		t.Fatalf("crop rows = %+v", rows[1:3])
	}
	if !rows[3].header || rows[3].group != "Plantable Tree" || rows[4].key != "placeable:3" {
		t.Fatalf("tree rows = %+v", rows[3:])
	}

	a.placeableFilterQuery.Set("tomato")
	rows = a.placeableFilterRows()
	if len(rows) != 2 || !rows[0].header || rows[0].group != "Farmed Crop" || rows[1].key != "placeable:2" {
		t.Fatalf("filtered rows = %+v", rows)
	}
	a.placeableFilterQuery.Set("")
}

func TestSetPlaceableSilencedPersists(t *testing.T) {
	a := newSettingsTestApp(t)
	a.placeableSilenced.Set([]string{"group:Plantable Tree"})
	a.setPlaceableSilenced([]string{"placeable:3"})
	if got := a.placeableSilenced.Peek(); !slices.Equal(got, []string{"placeable:3"}) {
		t.Fatalf("signal = %v", got)
	}
	if got := a.cfg.Get().Notifications.SilencedPlaceables; !slices.Equal(got, []string{"placeable:3"}) {
		t.Fatalf("saved filter = %v", got)
	}
}

func TestNotificationsTabPlaceableFilterAndCooldown(t *testing.T) {
	a := newHistoryTestApp(t)
	a.opacity = ui.NewSignal(0.8)
	a.hideOffline = ui.NewSignal(false)
	a.showPing = ui.NewSignal(false)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{}, nil)
	a.settingsTab = ui.NewSignal(1)
	a.settingsAccounts = ui.NewSignalFunc([]settingsAccount(nil), nil)
	a.notifyFocus = ui.NewSignal(true)
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.settingsView()
	}, 640, 900)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	for _, want := range []string{"設置物", "設置物の完了・消滅・状態変化", "設置物フィルタ", "通知の頻度", "放置中はスヌーズ再通知", "抑制時間"} {
		if !tt.HasText(want) {
			t.Fatalf("notifications tab missing %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("連続通知の抑制") {
		t.Fatalf("old suppression section remains: %q", tt.Texts())
	}
	shared := 0
	for _, text := range tt.Texts() {
		if text == "通知フィルタは全アカウント共通です。" {
			shared++
		}
	}
	if shared != 1 {
		t.Fatalf("shared filter hint count = %d, want 1: %q", shared, tt.Texts())
	}
	a.notifyCooldown.Set(30)
	tt.Frame()
	if got := a.cfg.Get().Notifications.NotifyCooldownSeconds; got != 30 {
		t.Fatalf("cooldown setting saved = %d, want 30", got)
	}
}

func TestTameableCareNoticeBody(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	st := &bitcraft.Static{Placeables: map[int]string{2: "空腹のサギ鳥"}}
	if got := notifyTitle(notifyTameableCare); got != "家畜の世話" {
		t.Fatalf("care title = %q", got)
	}
	n := notice{account: "Alice", placeableID: 2}
	if got := n.body(notifyTameableCare, st); got != "Alice: 空腹のサギ鳥 の世話が必要です" {
		t.Fatalf("care body = %q", got)
	}
	n.count = 2
	if got := n.body(notifyTameableCare, st); got != "Alice: 空腹のサギ鳥 が 2 件、世話が必要です" {
		t.Fatalf("care many body = %q", got)
	}
}

func TestPlaceableFilterViewRenders(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := placeableFilterTestStatic()
	st.PlaceableGroupLabels = map[string]string{"Farmed Crop": "栽培作物", "Plantable Tree": "植えられる木"}
	a.historyStatic.Set(st)
	tt := ui.NewTester(func() { a.placeableFilterView() }, 520, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	for _, want := range []string{"設置物フィルタ", "栽培作物", "Grown Tomato", "T1"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("view missing %q: %q", want, texts)
		}
	}
	if err := tt.Click("Grown Tomato"); err != nil {
		t.Fatalf("click item: %v", err)
	}
	tt.Frame()
	if got := a.placeableSilenced.Peek(); !slices.Equal(got, []string{"placeable:2"}) {
		t.Fatalf("clicked item filter = %v", got)
	}
	if texts = tt.Texts(); !slices.Contains(texts, "停止") {
		t.Fatalf("clicked row did not redraw: %q", texts)
	}
	if err := tt.Click("すべて通知"); err != nil {
		t.Fatalf("click alert all: %v", err)
	}
	tt.Frame()
	if got := a.placeableSilenced.Peek(); len(got) != 0 {
		t.Fatalf("alert all filter = %v", got)
	}
	if texts = tt.Texts(); slices.Contains(texts, "停止") {
		t.Fatalf("alert all did not redraw: %q", texts)
	}
}
