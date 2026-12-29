package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func spawnFilterTestItems() []bitcraft.SpawnItem {
	return []bitcraft.SpawnItem{
		{Ref: bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 1, Group: "Geode"}, Name: "Rough Gem Geode", GroupName: "Gem Geodes", Tier: 1},
		{Ref: bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 2, Group: "Geode"}, Name: "Simple Gem Geode", GroupName: "Gem Geodes", Tier: 2},
		{Ref: bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 3, Group: "Magnetic Rock"}, Name: "Rough Magnetic Rock Chunk", GroupName: "Magnetic Rocks", Tier: 1},
	}
}

func TestSpawnFilterToggle(t *testing.T) {
	items := spawnFilterTestItems()
	var list []string
	// Silence one item of a group.
	list = setSpawnItemSilenced(list, items, items[0], true)
	if !slices.Equal(list, []string{"placeable:1"}) {
		t.Fatalf("one silenced = %v", list)
	}
	// Silencing every item in the group compacts to the group key.
	list = setSpawnItemSilenced(list, items, items[1], true)
	if !slices.Equal(list, []string{"group:Geode"}) {
		t.Fatalf("all group silenced = %v", list)
	}
	// Re-enabling one item expands the group key to the remaining items.
	list = setSpawnItemSilenced(list, items, items[0], false)
	if !slices.Equal(list, []string{"placeable:2"}) {
		t.Fatalf("expanded group = %v", list)
	}
	// Group bulk operations.
	list = setSpawnGroupSilenced(list, items, "Geode", false)
	if len(list) != 0 {
		t.Fatalf("group alert = %v", list)
	}
	list = setSpawnGroupSilenced(list, items, "Geode", true)
	if !slices.Equal(list, []string{"group:Geode"}) {
		t.Fatalf("group silence = %v", list)
	}
	// Global operations.
	list = setAllSpawnsSilenced(list, items, true)
	if !slices.Equal(list, []string{"group:Geode", "group:Magnetic Rock"}) {
		t.Fatalf("all silence = %v", list)
	}
	list = setAllSpawnsSilenced(list, items, false)
	if len(list) != 0 {
		t.Fatalf("all alert = %v", list)
	}
	// Keys for groups missing from a partial item list stay untouched.
	list = setAllSpawnsSilenced([]string{"group:Other", "placeable:999"}, items[:2], true)
	if !slices.Equal(list, []string{"group:Geode", "group:Other", "placeable:999"}) {
		t.Fatalf("partial silence = %v", list)
	}
	list = setAllSpawnsSilenced(list, items[:2], false)
	if !slices.Equal(list, []string{"group:Other", "placeable:999"}) {
		t.Fatalf("partial alert = %v", list)
	}
}

func TestSpawnFilterMatchTier(t *testing.T) {
	t1 := bitcraft.SpawnItem{Name: "Rough Gem Geode", GroupName: "Gem Geodes", Tier: 1}
	t10 := bitcraft.SpawnItem{Name: "Flawless Gem Geode", GroupName: "Gem Geodes", Tier: 10}
	if !spawnFilterMatch(t1, "t1") || spawnFilterMatch(t10, "t1") {
		t.Fatal("t1 search matched the wrong tiers")
	}
	if !spawnFilterMatch(t10, "t10") || !spawnFilterMatch(t1, "rough") {
		t.Fatal("tier or name search missed")
	}
}

func TestSpawnAlertEnabled(t *testing.T) {
	ref := bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 1, Group: "Geode"}
	on := AccountNotificationPrefs{Spawns: true}
	off := AccountNotificationPrefs{}
	if spawnAlertEnabled(off, nil, ref) {
		t.Fatal("spawn alerted with master switch off")
	}
	if !spawnAlertEnabled(on, nil, ref) {
		t.Fatal("spawn silenced without filter entry")
	}
	if spawnAlertEnabled(on, []string{"group:Geode"}, ref) {
		t.Fatal("spawn alerted with group silenced")
	}
	if spawnAlertEnabled(on, []string{"placeable:1"}, ref) {
		t.Fatal("spawn alerted with item silenced")
	}
	if !spawnAlertEnabled(on, []string{"placeable:2", "group:Magnetic Rock"}, ref) {
		t.Fatal("unrelated filter entries silenced the spawn")
	}
}

func TestFetchOptionsSpawns(t *testing.T) {
	a := newSettingsTestApp(t)
	a.showPlaceables.Set(false)
	a.notifyPlaceable.Set(false)
	a.notifySpawns.Set(false)
	if f := a.fetchOptions(); f.Spawns || f.Placeables {
		t.Fatalf("spawn fetch enabled while every switch is off: %+v", f)
	}
	st := a.accountSignalsFor(42)
	st.custom.Set(true)
	st.showPlaceables.Set(false)
	st.notifyPlaceable.Set(false)
	st.notifySpawns.Set(true)
	if f := a.fetchOptions(); !f.Spawns || !f.Placeables {
		t.Fatalf("custom account spawns did not enable fetch: %+v", f)
	}
	st.notifySpawns.Set(false)
	a.notifySpawns.Set(true)
	if f := a.fetchOptions(); !f.Spawns || !f.Placeables {
		t.Fatalf("global spawns did not enable fetch: %+v", f)
	}
}

func TestSpawnFilterSilencedAndCounts(t *testing.T) {
	items := spawnFilterTestItems()
	if !spawnFilterSilenced([]string{"group:Geode"}, items[0].Ref) {
		t.Fatal("group key did not silence geode")
	}
	if spawnFilterSilenced([]string{"group:Geode"}, items[2].Ref) {
		t.Fatal("group key silenced another group")
	}
	if !spawnFilterSilenced([]string{"placeable:3"}, items[2].Ref) {
		t.Fatal("item key did not silence item")
	}
	alerting, total := spawnFilterCounts([]string{"placeable:1", "group:Magnetic Rock"}, items)
	if alerting != 1 || total != 3 {
		t.Fatalf("counts = %d/%d, want 1/3", alerting, total)
	}
}

func TestSpawnFilterRowsAndSearch(t *testing.T) {
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	items := spawnFilterTestItems()
	st := &bitcraft.Static{}
	st.SpawnPlaceables = map[int]bool{1: true, 2: true, 3: true}
	st.Placeables = map[int]string{1: items[0].Name, 2: items[1].Name, 3: items[2].Name}
	st.PlaceableTags = map[int]string{1: "Geode", 2: "Geode", 3: "Magnetic Rock"}
	st.PlaceableTiers = map[int]int{1: 1, 2: 2, 3: 1}
	st.SpawnGroupLabels = map[string]string{"Geode": "Gem Geodes", "Magnetic Rock": "Magnetic Rocks"}
	a.historyStatic.Set(st)
	a.spawnSilenced.Set([]string{"placeable:1"})

	rows := a.spawnFilterRows()
	// Two group headers plus three items.
	if len(rows) != 5 || !rows[0].header || rows[0].group != "Geode" || rows[0].alerting != 1 || rows[0].total != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1].key != "placeable:1" || !rows[1].silenced || rows[2].key != "placeable:2" || rows[2].silenced {
		t.Fatalf("geode rows = %+v", rows[1:3])
	}

	a.spawnFilterQuery.Set("simple")
	rows = a.spawnFilterRows()
	if len(rows) != 2 || !rows[0].header || rows[1].key != "placeable:2" {
		t.Fatalf("filtered rows = %+v", rows)
	}
	a.spawnFilterQuery.Set("")
}

func TestSetSpawnSilencedPersists(t *testing.T) {
	a := newSettingsTestApp(t)
	a.spawnSilenced.Set([]string{"group:Geode"})
	a.cfg.Update(func(c *Config) {})
	// setSpawnSilenced updates both the reactive state and the saved config.
	a.setSpawnSilenced([]string{"placeable:3"})
	if got := a.spawnSilenced.Peek(); !slices.Equal(got, []string{"placeable:3"}) {
		t.Fatalf("signal = %v", got)
	}
	if got := a.cfg.Get().Notifications.SilencedSpawns; !slices.Equal(got, []string{"placeable:3"}) {
		t.Fatalf("saved filter = %v", got)
	}
}

func TestSpawnFilterViewRenders(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	items := spawnFilterTestItems()
	st := &bitcraft.Static{}
	st.SpawnPlaceables = map[int]bool{1: true, 2: true, 3: true}
	st.Placeables = map[int]string{1: items[0].Name, 2: items[1].Name, 3: items[2].Name}
	st.PlaceableTags = map[int]string{1: "Geode", 2: "Geode", 3: "Magnetic Rock"}
	st.PlaceableTiers = map[int]int{1: 1, 2: 2, 3: 1}
	st.SpawnGroupLabels = map[string]string{"Geode": "宝石の晶洞", "Magnetic Rock": "磁石岩"}
	a.historyStatic.Set(st)
	tt := ui.NewTester(func() { a.spawnFilterView() }, 520, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	for _, want := range []string{"スポーンフィルタ", "宝石の晶洞", "Rough Gem Geode", "T1"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("view missing %q: %q", want, texts)
		}
	}
	if err := tt.Click("Rough Gem Geode"); err != nil {
		t.Fatalf("click item: %v", err)
	}
	tt.Frame()
	if got := a.spawnSilenced.Peek(); !slices.Equal(got, []string{"placeable:1"}) {
		t.Fatalf("clicked item filter = %v", got)
	}
	if texts = tt.Texts(); !slices.Contains(texts, "停止") {
		t.Fatalf("clicked row did not redraw: %q", texts)
	}
	if err := tt.Click("すべて通知"); err != nil {
		t.Fatalf("click alert all: %v", err)
	}
	tt.Frame()
	if got := a.spawnSilenced.Peek(); len(got) != 0 {
		t.Fatalf("alert all filter = %v", got)
	}
	if texts = tt.Texts(); slices.Contains(texts, "停止") {
		t.Fatalf("alert all did not redraw: %q", texts)
	}
}
