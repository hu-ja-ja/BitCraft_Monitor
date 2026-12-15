package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func buffFilterTestItems() []bitcraft.BuffItem {
	return []bitcraft.BuffItem{
		{Ref: bitcraft.BuffRef{ID: 1, Family: "buff:food:hot-tea", Category: bitcraft.BuffCategoryFood}, Name: "Hot Tea", Icon: 0x16, Beneficial: true},
		{Ref: bitcraft.BuffRef{ID: 2, Family: "buff:food:scholar-pie", Category: bitcraft.BuffCategoryFood}, Name: "Scholar Pie", Icon: 0x8C, Beneficial: true},
		{Ref: bitcraft.BuffRef{ID: 3, Family: "buff:combat:sword-flurry", Category: bitcraft.BuffCategoryCombat}, Name: "Sword Flurry", Icon: 0x6D, Beneficial: true},
	}
}

func TestBuffFilterToggle(t *testing.T) {
	items := buffFilterTestItems()
	var list []string
	// Silence one item of a category.
	list = setBuffItemSilenced(list, items, items[0], true)
	if !slices.Equal(list, []string{"buff:food:hot-tea"}) {
		t.Fatalf("one silenced = %v", list)
	}
	// Silencing every item in the category compacts to the category key.
	list = setBuffItemSilenced(list, items, items[1], true)
	if !slices.Equal(list, []string{"category:food"}) {
		t.Fatalf("all category silenced = %v", list)
	}
	// Re-enabling one item expands the category key to the remaining items.
	list = setBuffItemSilenced(list, items, items[0], false)
	if !slices.Equal(list, []string{"buff:food:scholar-pie"}) {
		t.Fatalf("expanded category = %v", list)
	}
	// Category bulk operations.
	list = setBuffGroupSilenced(list, items, "food", false)
	if len(list) != 0 {
		t.Fatalf("category alert = %v", list)
	}
	list = setBuffGroupSilenced(list, items, "food", true)
	if !slices.Equal(list, []string{"category:food"}) {
		t.Fatalf("category silence = %v", list)
	}
	// Global operations.
	list = setAllBuffsSilenced(list, items, true)
	if !slices.Equal(list, []string{"category:combat", "category:food"}) {
		t.Fatalf("all silence = %v", list)
	}
	list = setAllBuffsSilenced(list, items, false)
	if len(list) != 0 {
		t.Fatalf("all alert = %v", list)
	}
	// Keys for categories missing from a partial item list stay untouched.
	list = setAllBuffsSilenced([]string{"category:other", "buff:999"}, items[:2], true)
	if !slices.Equal(list, []string{"buff:999", "category:food", "category:other"}) {
		t.Fatalf("partial silence = %v", list)
	}
	list = setAllBuffsSilenced(list, items[:2], false)
	if !slices.Equal(list, []string{"buff:999", "category:other"}) {
		t.Fatalf("partial alert = %v", list)
	}
}

func TestBuffAlertEnabled(t *testing.T) {
	ref := bitcraft.BuffRef{ID: 1, Family: "buff:food:hot-tea", Category: bitcraft.BuffCategoryFood}
	on := AccountNotificationPrefs{Buffs: true}
	off := AccountNotificationPrefs{}
	if buffAlertEnabled(off, nil, ref) {
		t.Fatal("buff alerted with master switch off")
	}
	if !buffAlertEnabled(on, nil, ref) {
		t.Fatal("buff silenced without filter entry")
	}
	if buffAlertEnabled(on, []string{"category:food"}, ref) {
		t.Fatal("buff alerted with category silenced")
	}
	if buffAlertEnabled(on, []string{"buff:food:hot-tea"}, ref) {
		t.Fatal("buff alerted with item silenced")
	}
	if !buffAlertEnabled(on, []string{"buff:food:scholar-pie", "category:combat"}, ref) {
		t.Fatal("unrelated filter entries silenced the buff")
	}
}

func TestBuffFilterSilencedAndCounts(t *testing.T) {
	items := buffFilterTestItems()
	if !buffFilterSilenced([]string{"category:food"}, items[0].Ref) {
		t.Fatal("category key did not silence food buff")
	}
	if buffFilterSilenced([]string{"category:food"}, items[2].Ref) {
		t.Fatal("category key silenced another category")
	}
	if !buffFilterSilenced([]string{"buff:combat:sword-flurry"}, items[2].Ref) {
		t.Fatal("item key did not silence item")
	}
	alerting, total := buffFilterCounts([]string{"buff:food:hot-tea", "category:combat"}, items)
	if alerting != 1 || total != 3 {
		t.Fatalf("counts = %d/%d, want 1/3", alerting, total)
	}
}

func TestBuffFilterRowsAndSearch(t *testing.T) {
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := &bitcraft.Static{Buffs: map[int]bitcraft.Buff{
		1: {Name: "Hot Tea", RawName: "Hot Tea", Category: bitcraft.BuffCategoryFood, Beneficial: true},
		2: {Name: "Scholar Pie", RawName: "Scholar Pie", Category: bitcraft.BuffCategoryFood, Beneficial: true},
		3: {Name: "Sword Flurry", RawName: "Sword Flurry", Category: bitcraft.BuffCategoryCombat, Beneficial: true},
	}}
	a.historyStatic.Set(st)
	a.buffSilenced.Set([]string{"buff:food:hot-tea"})

	rows := a.buffFilterRows()
	// Two category headers plus three items; pies sort before teas in food.
	if len(rows) != 5 || !rows[0].header || rows[0].group != "food" || rows[0].alerting != 1 || rows[0].total != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1].key != "buff:food:pie" || rows[1].silenced || rows[2].key != "buff:food:hot-tea" || !rows[2].silenced {
		t.Fatalf("food rows = %+v", rows[1:3])
	}

	a.buffFilterQuery.Set("pie")
	rows = a.buffFilterRows()
	if len(rows) != 2 || !rows[0].header || rows[1].key != "buff:food:pie" {
		t.Fatalf("filtered rows = %+v", rows)
	}
	a.buffFilterQuery.Set("")
}

func TestBuffFilterSearchAlias(t *testing.T) {
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := &bitcraft.Static{Buffs: map[int]bitcraft.Buff{
		1: {Name: "ホットティー", RawName: "Hot Tea", Category: bitcraft.BuffCategoryFood, Beneficial: true},
		2: {Name: "ソーダの力", RawName: "Soda Strength", Category: bitcraft.BuffCategoryFood, Beneficial: true},
		3: {Name: "パイ", RawName: "EXP Pie", Category: bitcraft.BuffCategoryFood, Beneficial: true},
	}}
	a.historyStatic.Set(st)
	a.buffFilterQuery.Set("hot")
	rows := a.buffFilterRows()
	if len(rows) != 2 || rows[1].key != "buff:food:hot-tea" {
		t.Fatalf("alias search rows = %+v", rows)
	}
	a.buffFilterQuery.Set("")
}

func TestBuffFilterSpecialFamilyLabelAndAlias(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := &bitcraft.Static{Buffs: map[int]bitcraft.Buff{
		1: {Name: "深根", RawName: "Deep Roots", BuffType: "Foraging Charm Buff", Category: bitcraft.BuffCategoryWork, Beneficial: true},
		2: {Name: "永遠の炎", RawName: "Everburning", BuffType: "Smithing Charm Buff", Category: bitcraft.BuffCategoryWork, Beneficial: true},
	}}
	a.historyStatic.Set(st)
	items := a.buffFilterItems()
	if len(items) != 1 || items[0].Key() != "buff:work:charms" || items[0].Name != "お守り・道具（確率）" ||
		items[0].Source != bitcraft.BuffSourceCharm {
		t.Fatalf("items = %+v", items)
	}
	a.buffFilterQuery.Set("everburning")
	rows := a.buffFilterRows()
	if len(rows) != 2 || rows[1].key != "buff:work:charms" {
		t.Fatalf("alias rows = %+v", rows)
	}
	a.buffFilterQuery.Set("")
}

func TestBuffFilterTooltipShowsSourceAndStats(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := &bitcraft.Static{
		Items: map[int]string{42: "Ancient Root"},
		Buffs: map[int]bitcraft.Buff{
			1: {
				Name: "深根", RawName: "Deep Roots", BuffType: "Foraging Charm Buff",
				Category: bitcraft.BuffCategoryWork, Beneficial: true,
				Stats: []bitcraft.BuffStat{{Type: 15, Value: 0.1, Percent: true}},
			},
		},
		StatNames: map[int]string{15: "採取速度"},
		BuffOrigins: map[int][]bitcraft.BuffOrigin{
			1: {{Kind: bitcraft.BuffOriginEquipment, ID: 42, Chance: 0.05}},
		},
	}
	a.historyStatic.Set(st)
	tt := ui.NewTester(func() { a.buffFilterView() }, 520, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if err := tt.Hover("お守り・道具（確率）"); err != nil {
		t.Fatalf("hover item: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	texts := tt.Texts()
	for _, want := range []string{"取得元: お守り・道具（確率）", "代表: 深根", "入手元: Ancient Root (5%)", "採取速度", "+10%"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("tooltip missing %q: %q", want, texts)
		}
	}
}

func TestBuffFilterTooltipShowsAntidoteEffect(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := &bitcraft.Static{
		Items: map[int]string{42: "初級のキノコの解毒剤"},
		Buffs: map[int]bitcraft.Buff{
			1: {Name: "初級の解毒剤", RawName: "Basic Antidote", BuffType: "Poison Mushroom Debuff", Category: bitcraft.BuffCategoryPotion, Beneficial: true},
		},
		BuffGroupNames: map[string]string{"buff:potion:antidote": "解毒剤"},
		BuffOrigins: map[int][]bitcraft.BuffOrigin{
			1: {{Kind: bitcraft.BuffOriginFood, ID: 42}},
		},
	}
	a.historyStatic.Set(st)
	tt := ui.NewTester(func() { a.buffFilterView() }, 520, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if err := tt.Hover("解毒剤"); err != nil {
		t.Fatalf("hover item: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	texts := tt.Texts()
	want := "同ティア以下の無謀キノコによる悪影響を取り除き、良い効果は残す。"
	if !slices.Contains(texts, want) {
		t.Fatalf("tooltip missing antidote effect %q: %q", want, texts)
	}
}

func TestFormatBuffOriginsLimitsAndChance(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	origins := []bitcraft.BuffOrigin{
		{Kind: bitcraft.BuffOriginFood, Name: "A"},
		{Kind: bitcraft.BuffOriginFood, Name: "B"},
		{Kind: bitcraft.BuffOriginEquipment, Name: "Root", Chance: 0.05},
		{Kind: bitcraft.BuffOriginFood, Name: "D"},
	}
	if got, want := formatBuffOrigins(origins), "A、B、Root (5%)、ほか1件"; got != want {
		t.Fatalf("origins = %q, want %q", got, want)
	}
	if got := formatBuffOriginChance(0.125); got != "12.5" {
		t.Fatalf("chance = %q", got)
	}
	if got := formatBuffOrigins(nil); got != "" {
		t.Fatalf("empty origins = %q", got)
	}
}

func TestBuffFilterTooltipRepresentativeName(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	item := bitcraft.BuffItem{
		Name: "お守り・道具（確率）", RepName: "深根", Source: bitcraft.BuffSourceCharm,
		Stats: []bitcraft.ActiveBuffStat{{Name: "採取速度", Value: 0.1, Percent: true}},
	}
	if got := buffSourceLabel(item.Source); got != "お守り・道具（確率）" {
		t.Fatalf("source label = %q", got)
	}
	if got := locales.BuffTipRepresentative(item.RepName); got != "代表: 深根" {
		t.Fatalf("representative = %q", got)
	}
}

func TestSetBuffSilencedPersists(t *testing.T) {
	a := newSettingsTestApp(t)
	a.buffSilenced.Set([]string{"category:food"})
	a.cfg.Update(func(c *Config) {})
	// setBuffSilenced updates both the reactive state and the saved config.
	a.setBuffSilenced([]string{"buff:combat:sword-flurry"})
	if got := a.buffSilenced.Peek(); !slices.Equal(got, []string{"buff:combat:sword-flurry"}) {
		t.Fatalf("signal = %v", got)
	}
	if got := a.cfg.Get().Notifications.SilencedBuffs; !slices.Equal(got, []string{"buff:combat:sword-flurry"}) {
		t.Fatalf("saved filter = %v", got)
	}
}

func TestBuffFilterViewRenders(t *testing.T) {
	lang := "ja"
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newSettingsTestApp(t)
	a.historyStatic = ui.NewSignal[*bitcraft.Static](nil)
	st := &bitcraft.Static{Buffs: map[int]bitcraft.Buff{
		1: {Name: "ホットティー", RawName: "Hot Tea", Category: bitcraft.BuffCategoryFood, Icon: 0x16, Beneficial: true},
		2: {Name: "パイ", RawName: "Scholar Pie", Category: bitcraft.BuffCategoryFood, Icon: 0x8C, Beneficial: true},
	}}
	a.historyStatic.Set(st)
	tt := ui.NewTester(func() { a.buffFilterView() }, 520, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	texts := tt.Texts()
	for _, want := range []string{"バフフィルタ", "食事・飲料", "ホットティー"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("view missing %q: %q", want, texts)
		}
	}
	if err := tt.Click("ホットティー"); err != nil {
		t.Fatalf("click item: %v", err)
	}
	tt.Frame()
	if got := a.buffSilenced.Peek(); !slices.Equal(got, []string{"buff:food:hot-tea"}) {
		t.Fatalf("clicked item filter = %v", got)
	}
	if err := tt.Click("すべて通知"); err != nil {
		t.Fatalf("click alert all: %v", err)
	}
	tt.Frame()
	if got := a.buffSilenced.Peek(); len(got) != 0 {
		t.Fatalf("alert all filter = %v", got)
	}
}
