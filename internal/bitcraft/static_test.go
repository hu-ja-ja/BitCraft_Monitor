package bitcraft

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func TestBuildAccountViewStats(t *testing.T) {
	s := NewStore()
	stats := make([]any, 52)
	stats[0], stats[1], stats[51] = json.Number("150"), json.Number("350"), json.Number("370")
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "stamina_state", Inserts: []relay.Row{row("entity_id", 7, "stamina", json.Number("54.2"))}},
		{Table: "satiation_state", Inserts: []relay.Row{row("entity_id", 7, "satiation", json.Number("36.5"))}},
		{Table: "health_state", Inserts: []relay.Row{row("entity_id", 7, "health", json.Number("150"))}},
		{Table: "character_stats_state", Inserts: []relay.Row{row("entity_id", 7, "values", stats)}},
	}})
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, &Static{}, "", time.Now())
	if v.MaxHealth != 150 || v.MaxStamina != 350 || v.MaxSatiation != 370 {
		t.Fatalf("max health/stamina/satiation = %v/%v/%v", v.MaxHealth, v.MaxStamina, v.MaxSatiation)
	}
	if v.Health != 150 || v.Stamina != 54.2 || v.Satiation != 36.5 {
		t.Fatalf("health/stamina/satiation = %v/%v/%v", v.Health, v.Stamina, v.Satiation)
	}
	if !v.HasData || !v.Online {
		t.Fatalf("hasData/online = %v/%v", v.HasData, v.Online)
	}
}

func TestCurrentAction(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", json.Number("1"),
			"entity_id", json.Number("7"),
			"start_time", json.Number("0"),
			"duration", json.Number("2000"),
			"target", []any{json.Number("0"), json.Number("99")},
			"recipe_id", []any{json.Number("0"), json.Number("5")},
			"action_type", []any{json.Number("20"), map[string]any{}},
			"layer", []any{json.Number("0"), map[string]any{}},
		)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", json.Number("200"),
			"owner_entity_id", json.Number("7"),
			"building_entity_id", json.Number("99"),
			"recipe_id", json.Number("5"),
			"craft_count", json.Number("2"),
			"progress", json.Number("30"),
		)}},
	}})
	static := &Static{
		Recipes: map[int]Recipe{5: {ID: 5, Name: "Make {0}", Actions: 50, Outputs: []Stack{{ItemID: 1}}}},
		Items:   map[int]string{1: "Plank"},
	}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now())
	if v.Current == nil {
		t.Fatal("no current action")
	}
	if v.Current.ActionType != 20 || v.Current.Name != "Make Plank" || !v.Current.HasTarget {
		t.Fatalf("current action = %+v", v.Current)
	}
	if v.Current.Value != 30 || v.Current.Max != 100 {
		t.Fatalf("project progress = %v/%v", v.Current.Value, v.Current.Max)
	}
}

func TestCurrentActionHelpedProject(t *testing.T) {
	s := NewStore()
	action := func(consumed bool) relay.Row {
		return row(
			"auto_id", json.Number("1"),
			"entity_id", json.Number("7"),
			"target", []any{json.Number("0"), json.Number("99")},
			"recipe_id", []any{json.Number("0"), json.Number("5")},
			"action_type", []any{json.Number("20"), map[string]any{}},
			"layer", []any{json.Number("0"), map[string]any{}},
			"was_consumed", consumed,
		)
	}
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{action(false)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", json.Number("200"), "owner_entity_id", json.Number("8"),
				"building_entity_id", json.Number("99"), "recipe_id", json.Number("5"),
				"craft_count", json.Number("2"), "progress", json.Number("30")),
			row("entity_id", json.Number("201"), "owner_entity_id", json.Number("7"),
				"building_entity_id", json.Number("99"), "recipe_id", json.Number("5"),
				"craft_count", json.Number("2"), "progress", json.Number("10")),
		}},
	}})
	static := &Static{
		Recipes: map[int]Recipe{5: {ID: 5, Name: "Make {0}", Actions: 50, Outputs: []Stack{{ItemID: 1}}}},
		Items:   map[int]string{1: "Plank"},
	}
	view := func() AccountView {
		return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now())
	}
	if v := view(); v.Current == nil || v.Current.Value != 10 {
		t.Fatalf("cold view = %+v", v.Current)
	}

	// The project the account helps, not the one it owns, moves with the
	// account's craft action in the same transaction.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", json.Number("200"), "owner_entity_id", json.Number("8"),
			"building_entity_id", json.Number("99"), "recipe_id", json.Number("5"),
			"craft_count", json.Number("2"), "progress", json.Number("80"),
		)}},
		{Table: "player_action_state", Inserts: []relay.Row{action(true)}},
	}})
	if v := view(); v.Current == nil || v.Current.Value != 80 || v.Current.Max != 100 {
		t.Fatalf("helped view = %+v", v.Current)
	}

	// Another helper's progress on the other project must not steal it.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", json.Number("201"), "owner_entity_id", json.Number("7"),
			"building_entity_id", json.Number("99"), "recipe_id", json.Number("5"),
			"craft_count", json.Number("2"), "progress", json.Number("20"),
		)}},
	}})
	if v := view(); v.Current == nil || v.Current.Value != 80 {
		t.Fatalf("stolen view = %+v", v.Current)
	}
}

func TestTravelState(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name   string
		action int
		slot   int // -1 means no mounting row
		at     time.Time
		want   bool
	}{
		{"walking", 22, -1, now, true},
		{"walking finished", 22, -1, now.Add(10 * time.Second), false},
		{"driving boat or mount", 23, 0, now, true},
		{"riding as passenger", 23, 1, now, false},
		{"deployable move without mount", 23, -1, now, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tables := []relay.TableUpdate{
				{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
				{Table: "player_action_state", Inserts: []relay.Row{row(
					"auto_id", 1, "entity_id", 7, "action_type", enum(tc.action), "layer", enum(0),
					"start_time", now.UnixMilli(), "duration", 3000,
				)}},
			}
			if tc.slot >= 0 {
				tables = append(tables, relay.TableUpdate{Table: "mounting_state", Inserts: []relay.Row{row(
					"entity_id", 7, "deployable_entity_id", 900, "deployable_slot", tc.slot,
				)}})
			}
			s := NewStore()
			s.Replace(relay.Batch{Tables: tables})
			v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, &Static{}, "", tc.at)
			if got := v.Travel != nil && v.Travel.Walking; got != tc.want {
				t.Fatalf("travel = %+v", v.Travel)
			}
		})
	}
}

func TestCurrentGather(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", json.Number("2"),
			"entity_id", json.Number("7"),
			"target", []any{json.Number("0"), json.Number("901")},
			"action_type", []any{json.Number("4"), map[string]any{}},
			"layer", []any{json.Number("0"), map[string]any{}},
		)}},
		{Table: "resource_state", Inserts: []relay.Row{row(
			"entity_id", json.Number("901"), "resource_id", json.Number("42"),
		)}},
		{Table: "resource_health_state", Inserts: []relay.Row{row(
			"entity_id", json.Number("901"), "health", json.Number("40"),
		)}},
	}})
	static := &Static{Resources: map[int]Resource{42: {Name: "Ore", MaxHealth: 100}}}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now())
	if v.Current == nil {
		t.Fatal("no current action")
	}
	if v.Current.ActionType != 4 || v.Current.Name != "Ore" || v.Current.Value != 40 || v.Current.Max != 100 {
		t.Fatalf("gather action = %+v", v.Current)
	}
}

func TestBuildAccountViewPassiveMerge(t *testing.T) {
	now := time.Unix(1000, 0)
	craft := func(id uint64, recipe, status int, startedAgo time.Duration) relay.Row {
		micros := now.Add(-startedAgo).UnixMicro()
		return row("entity_id", id, "owner_entity_id", json.Number("7"),
			"recipe_id", json.Number(strconv.Itoa(recipe)),
			"status", enum(status),
			"timestamp", json.Number(strconv.FormatInt(micros, 10)))
	}
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "passive_craft_state", Inserts: []relay.Row{
			craft(1, 5, PassiveProcessing, 10*time.Second), // 50s left
			craft(2, 5, PassiveProcessing, 20*time.Second), // 40s left
			craft(3, 5, PassiveComplete, 90*time.Second),
			craft(4, 6, PassiveProcessing, 5*time.Second), // 55s left
		}},
	}})
	static := &Static{Recipes: map[int]Recipe{
		5: {Name: "Plank", Time: 60},
		6: {Name: "Fiber", Time: 60},
	}}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", now)
	if len(v.Passive) != 2 {
		t.Fatalf("passive = %+v", v.Passive)
	}
	if c := v.Passive[0]; c.RecipeID != 5 || c.Count != 3 || c.Remaining != 50*time.Second {
		t.Fatalf("merged craft = %+v", c)
	}
	if c := v.Passive[1]; c.RecipeID != 6 || c.Count != 1 || c.Remaining != 55*time.Second {
		t.Fatalf("other craft = %+v", c)
	}
}

func scheduleAt(t time.Time) []any {
	return []any{json.Number("1"), map[string]any{
		"__timestamp_micros_since_unix_epoch__": json.Number(strconv.FormatInt(t.UnixMicro(), 10)),
	}}
}

func TestBuildAccountViewPlaceables(t *testing.T) {
	now := time.Unix(1000, 0)
	placeable := func(entity, owner uint64, id int) relay.Row {
		return row("entity_id", json.Number(strconv.FormatUint(entity, 10)),
			"owner_entity_id", json.Number(strconv.FormatUint(owner, 10)),
			"placeable_id", json.Number(strconv.Itoa(id)))
	}
	timer := func(scheduledID, entity uint64, eta time.Time) relay.Row {
		return row("scheduled_id", json.Number(strconv.FormatUint(scheduledID, 10)),
			"entity_id", json.Number(strconv.FormatUint(entity, 10)),
			"scheduled_at", scheduleAt(eta))
	}
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "placeable_state", Inserts: []relay.Row{
			placeable(1, 7, 10),
			placeable(2, 7, 10),
			placeable(3, 7, 10),
			placeable(4, 7, 20),
			placeable(5, 8, 10),
			placeable(6, 7, 30), // no growth timer
		}},
		{Table: "placeable_growth_timer", Inserts: []relay.Row{
			timer(100, 1, now.Add(30*time.Second)),
			timer(101, 2, now.Add(10*time.Second)),
			timer(102, 3, now.Add(50*time.Second)),
			timer(103, 4, now.Add(20*time.Second)),
			timer(104, 5, now.Add(5*time.Second)),
		}},
	}})
	static := &Static{Placeables: map[int]string{10: "Tomato", 20: "Pumpkin", 30: "Rock"}}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", now)
	if len(v.Placeables) != 2 {
		t.Fatalf("placeables = %+v", v.Placeables)
	}
	if p := v.Placeables[0]; p.PlaceableID != 20 || p.Name != "Pumpkin" || p.Count != 1 || p.Remaining != 20*time.Second {
		t.Fatalf("first placeable = %+v", p)
	}
	if p := v.Placeables[1]; p.PlaceableID != 10 || p.Name != "Tomato" || p.Count != 3 || p.Remaining != 50*time.Second {
		t.Fatalf("merged placeable = %+v", p)
	}
}

func TestPlaceableIDs(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "placeable_state", Inserts: []relay.Row{
			row("entity_id", 11, "owner_entity_id", 7, "placeable_id", 10),
			row("entity_id", 12, "owner_entity_id", 7, "placeable_id", 10),
			row("entity_id", 9, "owner_entity_id", 8, "placeable_id", 10),
		}},
	}})
	r := &Region{accounts: []Account{{EntityID: 7}}, store: s}
	if got := r.placeableIDs(); len(got) != 2 || got[0] != 11 || got[1] != 12 {
		t.Fatalf("placeable ids = %v", got)
	}
	q := strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "SELECT * FROM placeable_state WHERE owner_entity_id = 7") {
		t.Fatalf("queries missing placeable_state: %s", q)
	}
	if !strings.Contains(q, "SELECT * FROM placeable_growth_timer WHERE entity_id = 11 OR entity_id = 12") {
		t.Fatalf("queries missing placeable_growth_timer: %s", q)
	}
}

func TestRecipeName(t *testing.T) {
	s := &Static{
		Recipes: map[int]Recipe{
			1: {ID: 1, Name: "Extract {0}", Outputs: []Stack{{ItemID: 10}}},
			2: {ID: 2, Name: "Treat {1} Into {0}", Outputs: []Stack{{ItemID: 20}}, Inputs: []Stack{{ItemID: 30}}},
			3: {ID: 3, Name: "Craft {0}", Outputs: []Stack{{ItemID: 10}}},
			4: {ID: 4, Name: "Unknown Item", Outputs: []Stack{{ItemID: 999}}},
		},
		Items: map[int]string{10: "Fiber", 20: "Plank", 30: "Log"},
	}
	if got := s.RecipeName(1); got != "Extract Fiber" {
		t.Errorf("recipe 1 = %q", got)
	}
	if got := s.RecipeName(2); got != "Treat Log Into Plank" {
		t.Errorf("recipe 2 = %q", got)
	}
	if got := s.RecipeName(3); got != "Craft Fiber" {
		t.Errorf("recipe 3 = %q", got)
	}
	if got := s.RecipeName(4); got != "Unknown Item" {
		t.Errorf("recipe 4 = %q", got)
	}
	if got := s.RecipeName(99); got != "" {
		t.Errorf("missing recipe = %q", got)
	}
}

func TestStaticLocalized(t *testing.T) {
	s := &Static{
		Recipes:         map[int]Recipe{1: {ID: 1, Name: "Craft {0}", Outputs: []Stack{{ItemID: 10}}}},
		Items:           map[int]string{10: "Fiber"},
		Buildings:       map[int]string{2: "Loom"},
		Placeables:      map[int]string{6: "Tomato"},
		PlaceableGrowth: map[int]bool{6: false},
		Resources:       map[int]Resource{3: {Name: "Oak"}},
		Buffs:           map[int]Buff{4: {Name: "Haste", Beneficial: true, Icon: 0x35, Stats: []BuffStat{{Type: 15, Value: 0.084, Percent: true}}}},
		StatNames:       map[int]string{15: "Crafting Speed"},
	}
	tr := func(v string) string {
		switch v {
		case "Craft {0}":
			return "{0}を作る"
		case "Fiber":
			return "繊維"
		case "Loom":
			return "織機"
		case "Tomato":
			return "トマト"
		case "Oak":
			return "オーク"
		case "Haste":
			return "迅速"
		case "Crafting Speed":
			return "クラフト速度"
		}
		return v
	}
	l := s.Localized(tr)
	if got := l.RecipeName(1); got != "繊維を作る" {
		t.Fatalf("recipe = %q", got)
	}
	if got := l.BuildingName(2); got != "織機" {
		t.Fatalf("building = %q", got)
	}
	if got := l.PlaceableName(6); got != "トマト" {
		t.Fatalf("placeable = %q", got)
	}
	if !l.PlaceableExpires(6) {
		t.Fatal("localized copy lost growth data")
	}
	if got := s.PlaceableName(6); got != "Tomato" {
		t.Fatalf("source placeable = %q", got)
	}
	if got, _ := l.Resource(3); got.Name != "オーク" {
		t.Fatalf("resource = %+v", got)
	}
	if got, _ := l.Buff(4); got.Name != "迅速" || !got.Beneficial || got.Icon != 0x35 || len(got.Stats) != 1 {
		t.Fatalf("buff = %+v", got)
	}
	if got := l.StatName(15); got != "クラフト速度" {
		t.Fatalf("stat = %q", got)
	}
	if got := s.RecipeName(1); got != "Craft Fiber" {
		t.Fatalf("source changed = %q", got)
	}
}

func TestParseStaticBuffs(t *testing.T) {
	b := relay.Batch{Tables: []relay.TableUpdate{
		{Table: "buff_desc", Inserts: []relay.Row{
			row("id", 7, "description", "Inner Light", "beneficial", true, "icon_asset_name", `\u0016`,
				"buff_type_id", 99,
				"stats", []any{
					[]any{enum(15), json.Number("0.084"), true},
					[]any{enum(16), json.Number("0.084"), true},
				}),
		}},
		{Table: "buff_type_desc", Inserts: []relay.Row{
			row("id", 99, "name", "Food Buffs", "category", 1),
		}},
		{Table: "character_stat_desc", Inserts: []relay.Row{
			row("stat_type", 15, "name", "Crafting Speed"),
			row("stat_type", 16, "name", "Gathering Speed"),
		}},
	}}
	s := ParseStatic(b)
	got, ok := s.Buff(7)
	if !ok || got.Name != "Inner Light" || got.RawName != "Inner Light" || !got.Beneficial || got.Icon != 0x16 {
		t.Fatalf("buff = %+v, %v", got, ok)
	}
	if len(got.Stats) != 2 || got.Stats[0].Type != 15 || got.Stats[0].Value != 0.084 || !got.Stats[0].Percent {
		t.Fatalf("buff stats = %+v", got.Stats)
	}
	if got.Category != BuffCategoryFood || got.BuffType != "Food Buffs" {
		t.Fatalf("buff category = %q, type = %q", got.Category, got.BuffType)
	}
	if got := s.StatName(15); got != "Crafting Speed" {
		t.Fatalf("stat = %q", got)
	}
}

func TestClassifyBuff(t *testing.T) {
	cases := []struct {
		name, typ string
		benef     bool
		want      BuffCategory
	}{
		{"High Quality Scholar Pie", "Food Buffs", true, BuffCategoryFood},
		{"Hot Tea", "Teas", true, BuffCategoryFood},
		{"Basic Healing Potion", "Healing Potion", true, BuffCategoryPotion},
		{"Basic Fishing Elixir", "Elixir", true, BuffCategoryElixir},
		{"Level 1 Action Speed", "Action Speed", true, BuffCategoryWork},
		{"Sword Flurry", "Combat Attack Speed", true, BuffCategoryCombat},
		{"Poisoned", "Debuff", false, BuffCategoryDebuff},
		{"Anchor Fruit", "Food Buffs", true, BuffCategoryFood},
		{"Ancient Hunting Inspiration", "Ancient Knowledge", true, BuffCategoryWork},
		{"Unknown Thing", "", true, BuffCategoryOther},
	}
	for _, tc := range cases {
		if got := ClassifyBuff(tc.name, tc.typ, tc.benef); got != tc.want {
			t.Errorf("ClassifyBuff(%q, %q, %v) = %q, want %q", tc.name, tc.typ, tc.benef, got, tc.want)
		}
	}
}

func TestBuffItems(t *testing.T) {
	st := &Static{Buffs: map[int]Buff{
		3: {Name: "Sword Flurry", Category: BuffCategoryCombat, Icon: 0x6D, Beneficial: true},
		1: {Name: "Hot Tea", Category: BuffCategoryFood, Icon: 0x16, Beneficial: true},
		2: {Name: "Mystery", Beneficial: true},
		4: {Name: ""},
	}}
	items := st.BuffItems()
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Key() != "buff:food:hot-tea" || items[1].Key() != "buff:combat:sword-flurry" || items[2].Key() != "buff:other:mystery" {
		t.Fatalf("order = %+v", items)
	}
	if items[0].Group() != "food" || items[0].GroupKey() != "category:food" || items[0].Icon != 0x16 {
		t.Fatalf("food item = %+v", items[0])
	}
	if items[2].Group() != "other" || items[2].GroupKey() != "category:other" {
		t.Fatalf("unclassified item = %+v", items[2])
	}
	if got := (*Static)(nil).BuffItems(); got != nil {
		t.Fatalf("nil static items = %+v", got)
	}
}

func TestBuffItemsFoldsVariantsAndOrders(t *testing.T) {
	st := &Static{Buffs: map[int]Buff{
		1:  {Name: "レベル1 行動速度", RawName: "Level 1 Action Speed", Category: BuffCategoryFood, Beneficial: true, Icon: 0x16},
		2:  {Name: "レベル10 行動速度", RawName: "Level 10 Action Speed", Category: BuffCategoryFood, Beneficial: true},
		15: {Name: "レベル1 デラックス行動速度", RawName: "Level 1 Deluxe Action Speed", Category: BuffCategoryFood, Beneficial: true},
		3:  {Name: "初級の治癒ポーション", RawName: "Basic Healing Potion", Category: BuffCategoryPotion, Beneficial: true, Icon: 0x8C},
		4:  {Name: "逸品の治癒ポーション", RawName: "Exquisite Healing Potion", Category: BuffCategoryPotion, Beneficial: true},
		5:  {Name: "初級の釣りエリクサー II", RawName: "Basic Fishing Elixir II", Category: BuffCategoryElixir, Beneficial: true},
		6:  {Name: "初級の釣りエリクサー X", RawName: "Basic Fishing Elixir X", Category: BuffCategoryElixir, Beneficial: true},
		7:  {Name: "粗製の採石場の岩の採掘", RawName: "Rough Quarrystone Mining", Category: BuffCategoryWork, Beneficial: true},
		8:  {Name: "逸品の採石場の岩の採掘", RawName: "Exquisite Quarrystone Mining", Category: BuffCategoryWork, Beneficial: true},
		9:  {Name: "冬の灯り (I)", RawName: "Winter's Light (I)", Category: BuffCategoryOther, Beneficial: true},
		10: {Name: "冬の灯り (V)", RawName: "Winter's Light (V)", Category: BuffCategoryOther, Beneficial: true},
		11: {Name: "絡みつく根 T1", RawName: "Grasping Roots T1", Category: BuffCategoryDebuff, Beneficial: false},
		12: {Name: "絡みつく根 T10", RawName: "Grasping Roots T10", Category: BuffCategoryDebuff, Beneficial: false},
		13: {Name: "高品質学者パイ", RawName: "High Quality Scholar Pie", Category: BuffCategoryFood, Beneficial: true},
		14: {Name: "学者パイ", RawName: "Scholar Pie", Category: BuffCategoryFood, Beneficial: true},
	}}
	items := st.BuffItems()
	want := []struct{ key, name string }{
		{"buff:food:pie", "Pie"},
		{"buff:food:action-speed", "行動速度"},
		{"buff:elixir:fishing-elixir", "釣りエリクサー"},
		{"buff:potion:healing-potion", "治癒ポーション"},
		{"buff:work:quarrystone-mining", "採石場の岩の採掘"},
		{"buff:debuff:grasping-roots", "絡みつく根"},
		{"buff:other:winter-s-light", "冬の灯り"},
	}
	if len(items) != len(want) {
		t.Fatalf("items = %+v", items)
	}
	for i, w := range want {
		if items[i].Key() != w.key || items[i].Name != w.name {
			t.Fatalf("item %d = %q %q, want %q %q", i, items[i].Key(), items[i].Name, w.key, w.name)
		}
	}
}

func TestBuffItemsGroupsByFamilies(t *testing.T) {
	st := &Static{Buffs: map[int]Buff{
		1:  {Name: "Hot Tea", RawName: "Hot Tea", BuffType: "Teas", Category: BuffCategoryFood, Beneficial: true},
		2:  {Name: "Soda Strength", RawName: "Soda Strength", BuffType: "Teas", Category: BuffCategoryFood, Beneficial: true},
		3:  {Name: "Ancient Carpentry Inspiration", RawName: "Ancient Carpentry Inspiration", BuffType: "Ancient Knowledge", Category: BuffCategoryWork, Beneficial: true},
		4:  {Name: "Ancient Hunting Inspiration", RawName: "Ancient Hunting Inspiration", BuffType: "Ancient Knowledge", Category: BuffCategoryWork, Beneficial: true},
		5:  {Name: "Deep Roots", RawName: "Deep Roots", BuffType: "Foraging Charm Buff", Category: BuffCategoryWork, Beneficial: true},
		6:  {Name: "Everburning", RawName: "Everburning", BuffType: "Smithing Charm Buff", Category: BuffCategoryWork, Beneficial: true},
		7:  {Name: "Commonly Uggo", RawName: "Commonly Uggo", BuffType: "Settlement Buff", Category: BuffCategoryOther, Beneficial: true},
		8:  {Name: "Mythicly Uggo", RawName: "Mythicly Uggo", BuffType: "Settlement Buff", Category: BuffCategoryOther, Beneficial: true},
		9:  {Name: "Rumbagh's Autumn Forest Contract", RawName: "Rumbagh's Autumn Forest Contract", Category: BuffCategoryOther, Beneficial: true},
		10: {Name: "Rumbagh's Swamp Contract", RawName: "Rumbagh's Swamp Contract", Category: BuffCategoryOther, Beneficial: true},
	}}
	items := st.BuffItems()
	want := []struct{ key, name string }{
		{"buff:food:teas", "Teas"},
		{"buff:work:ancient-knowledge", "Ancient Knowledge"},
		{"buff:work:charms", "Charms"},
		{"buff:other:uggo", "Uggo"},
		{"buff:other:rumbagh-s-contracts", "Rumbagh's Contracts"},
	}
	if len(items) != len(want) {
		t.Fatalf("items = %+v", items)
	}
	for i, w := range want {
		if items[i].Key() != w.key || items[i].Name != w.name {
			t.Fatalf("item %d = %q %q, want %q %q", i, items[i].Key(), items[i].Name, w.key, w.name)
		}
	}
	if len(items[0].Aliases) != 2 {
		t.Fatalf("tea aliases = %v", items[0].Aliases)
	}
}

func TestBuffItemsRepresentativeLowestTier(t *testing.T) {
	st := &Static{Buffs: map[int]Buff{
		1:  {Name: "レベル10 行動速度", RawName: "Level 10 Action Speed", Category: BuffCategoryFood},
		2:  {Name: "レベル1 デラックス行動速度", RawName: "Level 1 Deluxe Action Speed", Category: BuffCategoryFood},
		3:  {Name: "レベル1 行動速度", RawName: "Level 1 Action Speed", Category: BuffCategoryFood},
		4:  {Name: "逸品の治癒ポーション", RawName: "Exquisite Healing Potion", Category: BuffCategoryPotion},
		5:  {Name: "初級の治癒ポーション", RawName: "Basic Healing Potion", Category: BuffCategoryPotion},
		6:  {Name: "冬の灯り (V)", RawName: "Winter's Light (V)", Category: BuffCategoryOther},
		7:  {Name: "冬の灯り (I)", RawName: "Winter's Light (I)", Category: BuffCategoryOther},
		8:  {Name: "絡みつく根 T5", RawName: "Grasping Roots T5", Category: BuffCategoryDebuff},
		9:  {Name: "絡みつく根 T1", RawName: "Grasping Roots T1", Category: BuffCategoryDebuff},
		10: {Name: "Mythicly Uggo", RawName: "Mythicly Uggo", Category: BuffCategoryOther},
		11: {Name: "Commonly Uggo", RawName: "Commonly Uggo", Category: BuffCategoryOther},
		12: {Name: "Gem Tipped Arrows", RawName: "Gem Tipped Arrows", BuffType: "Arrows", Category: BuffCategoryCombat, Beneficial: true},
		13: {Name: "Bone Tipped Arrows", RawName: "Bone Tipped Arrows", BuffType: "Arrows", Category: BuffCategoryCombat, Beneficial: true},
	}}
	reps := map[string]string{}
	for _, item := range st.BuffItems() {
		reps[item.Key()] = item.RepName
	}
	want := map[string]string{
		"buff:food:action-speed":     "レベル1 行動速度",
		"buff:potion:healing-potion": "初級の治癒ポーション",
		"buff:other:winter-s-light":  "冬の灯り (I)",
		"buff:debuff:grasping-roots": "絡みつく根 T1",
		"buff:other:uggo":            "Commonly Uggo",
		"buff:combat:arrows":         "Bone Tipped Arrows",
	}
	for key, name := range want {
		if reps[key] != name {
			t.Fatalf("representative for %s = %q, want %q", key, reps[key], name)
		}
	}
}

func TestBuffItemsHoverDataAndSources(t *testing.T) {
	st := &Static{
		StatNames: map[int]string{15: "Crafting Speed"},
		Buffs: map[int]Buff{
			1: {
				Name: "Hot Tea", RawName: "Hot Tea", BuffType: "Teas",
				Category: BuffCategoryFood, Beneficial: true,
				Stats: []BuffStat{{Type: 15, Value: 0.1, Percent: true}},
			},
			2: {Name: "Deep Roots", RawName: "Deep Roots", BuffType: "Foraging Charm Buff", Category: BuffCategoryWork, Beneficial: true},
			3: {Name: "Starving", RawName: "Starving", BuffType: "Starving", Category: BuffCategoryDebuff},
			4: {Name: "Commonly Uggo", RawName: "Commonly Uggo", BuffType: "Settlement Buff", Category: BuffCategoryOther, Beneficial: true},
		},
	}
	items := st.BuffItems()
	if len(items) != 4 {
		t.Fatalf("items = %+v", items)
	}
	wantSources := map[string]BuffSource{
		"buff:food:teas":       BuffSourceFood,
		"buff:work:charms":     BuffSourceCharm,
		"buff:debuff:starving": BuffSourceEnvironment,
		"buff:other:uggo":      BuffSourceSettlement,
	}
	for _, item := range items {
		if item.Source != wantSources[item.Key()] {
			t.Fatalf("%s source = %q, want %q", item.Key(), item.Source, wantSources[item.Key()])
		}
		if item.Key() == "buff:food:teas" {
			if item.RepName != "Hot Tea" || len(item.Stats) != 1 ||
				item.Stats[0].Name != "Crafting Speed" || item.Stats[0].Value != 0.1 || !item.Stats[0].Percent {
				t.Fatalf("hover data = %+v", item)
			}
		}
	}
}

func TestParseStaticBuffOrigins(t *testing.T) {
	pair := func(id string, payload any) []any { return []any{json.Number(id), payload} }
	batch := relay.Batch{Tables: []relay.TableUpdate{
		{Table: "food_desc", Inserts: []relay.Row{
			row("item_id", 100, "buffs", []any{pair("1", []any{}), pair("2", []any{})}),
		}},
		{Table: "equipment_desc", Inserts: []relay.Row{
			row("item_id", 200, "equipment_buff_id", 3, "equipment_buff_chance_per_hit", json.Number("0.05")),
			row("item_id", 201, "equipment_buff_id", 0, "equipment_buff_chance_per_hit", json.Number("0")),
		}},
		{Table: "building_buff_desc", Inserts: []relay.Row{
			row("building_id", 300, "buffs", []any{pair("4", []any{})}),
		}},
		{Table: "environment_debuff_desc", Inserts: []relay.Row{
			row("buff_id", 5, "resistance_unmet_text", "Overheating"),
		}},
		{Table: "teleport_item_desc", Inserts: []relay.Row{
			row("buff_id", 6, "name", "Teleport Crystal"),
		}},
		{Table: "combat_action_desc", Inserts: []relay.Row{
			row("name", "Sword Flurry", "self_buffs", pair("7", []any{}), "target_buffs", []any{}),
			row("name", "Web Throw", "self_buffs", []any{}, "target_buffs", pair("8", []any{})),
		}},
		{Table: "ability_custom_desc", Inserts: []relay.Row{
			row("ability_name", "Sprint", "buffs", []any{pair("9", []any{})}),
		}},
	}}
	s := ParseStatic(batch)
	check := func(buffID int, want BuffOrigin) {
		t.Helper()
		got := s.BuffOrigins[buffID]
		if len(got) != 1 || got[0] != want {
			t.Fatalf("buff %d origins = %+v, want %+v", buffID, got, want)
		}
	}
	check(1, BuffOrigin{Kind: BuffOriginFood, ID: 100})
	check(2, BuffOrigin{Kind: BuffOriginFood, ID: 100})
	check(3, BuffOrigin{Kind: BuffOriginEquipment, ID: 200, Chance: 0.05})
	check(4, BuffOrigin{Kind: BuffOriginBuilding, ID: 300})
	check(5, BuffOrigin{Kind: BuffOriginEnvironment, Name: "Overheating"})
	check(6, BuffOrigin{Kind: BuffOriginItem, Name: "Teleport Crystal"})
	check(7, BuffOrigin{Kind: BuffOriginAction, Name: "Sword Flurry"})
	check(8, BuffOrigin{Kind: BuffOriginAction, Name: "Web Throw"})
	check(9, BuffOrigin{Kind: BuffOriginAbility, Name: "Sprint"})
	if _, ok := s.BuffOrigins[201]; ok {
		t.Fatal("zero equipment buff was recorded")
	}
}

func TestBuffItemsOriginsResolvedAndLocalized(t *testing.T) {
	base := &Static{
		Items:     map[int]string{100: "Plain Bread", 200: "Ancient Root"},
		Buildings: map[int]string{300: "Statue of Life"},
		Buffs: map[int]Buff{
			1: {Name: "Deep Roots", RawName: "Deep Roots", BuffType: "Foraging Charm Buff", Category: BuffCategoryWork, Beneficial: true},
		},
		BuffOrigins: map[int][]BuffOrigin{
			1: {
				{Kind: BuffOriginEnvironment, Name: "Overheating"},
				{Kind: BuffOriginEquipment, ID: 200, Chance: 0.05},
				{Kind: BuffOriginFood, ID: 100},
				{Kind: BuffOriginFood, ID: 100},
				{Kind: BuffOriginBuilding, ID: 300},
				{Kind: BuffOriginAction, Name: "Sword Flurry"},
			},
		},
	}
	loc := base.Localized(func(s string) string {
		switch s {
		case "Plain Bread":
			return "プレーンパン"
		case "Ancient Root":
			return "古代の根"
		case "Statue of Life":
			return "生命の像"
		case "Sword Flurry":
			return "剣の乱舞"
		case "Overheating":
			return "オーバーヒート"
		}
		return s
	})
	items := loc.BuffItems()
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	origins := items[0].Origins
	want := []BuffOrigin{
		{Kind: BuffOriginFood, ID: 100, Name: "プレーンパン"},
		{Kind: BuffOriginEquipment, ID: 200, Name: "古代の根", Chance: 0.05},
		{Kind: BuffOriginBuilding, ID: 300, Name: "生命の像"},
		{Kind: BuffOriginAction, Name: "剣の乱舞"},
		{Kind: BuffOriginEnvironment, Name: "オーバーヒート"},
	}
	if len(origins) != len(want) {
		t.Fatalf("origins = %+v", origins)
	}
	for i := range want {
		if origins[i] != want[i] {
			t.Fatalf("origin %d = %+v, want %+v", i, origins[i], want[i])
		}
	}
}

func TestBuffItemsHidesRetiredEventRegionSources(t *testing.T) {
	st := &Static{
		Items:     map[int]string{100: "Plain Bread"},
		Buildings: map[int]string{300: "Statue of Life"},
		Buffs: map[int]Buff{
			1: {Name: "Level 2 Cart Speed", RawName: "Level 2 Cart Speed", Category: BuffCategoryFood, Beneficial: true},
			2: {Name: "Hot Tea", RawName: "Hot Tea", BuffType: "Teas", Category: BuffCategoryFood, Beneficial: true},
			3: {Name: "Pina Colada", RawName: "Pina Colada", BuffType: "Teas", Category: BuffCategoryFood, Beneficial: true},
			4: {Name: "Mythic Fish Motivation", RawName: "Mythic Fish Motivation", Category: BuffCategoryOther, Beneficial: true},
			5: {Name: "Terror of the Seas", RawName: "Terror of the Seas", Category: BuffCategoryOther, Beneficial: true},
			6: {Name: "Futuremaker's Haste", RawName: "Futuremaker's Haste", Category: BuffCategoryOther, Beneficial: true},
			7: {Name: "Level 1 Food Regen", RawName: "Level 1 Food Regen", Category: BuffCategoryFood, Beneficial: true},
			8: {Name: "Plain Mystery", RawName: "Plain Mystery", Category: BuffCategoryOther, Beneficial: true},
		},
		BuffOrigins: map[int][]BuffOrigin{
			1: {{Kind: BuffOriginFood, ID: 1111346048}},
			2: {{Kind: BuffOriginFood, ID: 100}},
			3: {{Kind: BuffOriginFood, ID: 350279654}},
			4: {{Kind: BuffOriginBuilding, ID: 1878791333}, {Kind: BuffOriginBuilding, ID: 327695539}},
			5: {{Kind: BuffOriginBuilding, ID: 1117272179}},
			6: {{Kind: BuffOriginBuilding, ID: 322382044}},
			7: {{Kind: BuffOriginFood, ID: 100}, {Kind: BuffOriginFood, ID: 496454053}},
		},
	}
	items := st.BuffItems()
	byKey := map[string]BuffItem{}
	for _, item := range items {
		byKey[item.Key()] = item
	}
	for _, key := range []string{
		"buff:food:cart-speed",
		"buff:other:mythic-fish-motivation",
		"buff:other:terror-of-the-seas",
		"buff:other:futuremaker-s-haste",
	} {
		if _, ok := byKey[key]; ok {
			t.Fatalf("retired event-region row %s is still listed", key)
		}
	}
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	teas, ok := byKey["buff:food:teas"]
	if !ok {
		t.Fatal("teas row is missing")
	}
	if teas.RepName != "Hot Tea" || len(teas.Aliases) != 1 || teas.Aliases[0] != "Hot Tea" {
		t.Fatalf("teas = %+v", teas)
	}
	if len(teas.Origins) != 1 || teas.Origins[0].Name != "Plain Bread" {
		t.Fatalf("teas origins = %+v", teas.Origins)
	}
	regen, ok := byKey["buff:food:food-regen"]
	if !ok {
		t.Fatal("food regen row is missing")
	}
	if len(regen.Origins) != 1 || regen.Origins[0].Name != "Plain Bread" {
		t.Fatalf("food regen origins = %+v", regen.Origins)
	}
	if _, ok := byKey["buff:other:plain-mystery"]; !ok {
		t.Fatal("buff without known origins was dropped")
	}

	loc := st.Localized(func(s string) string { return "訳" + s })
	if got := len(loc.BuffItems()); got != 3 {
		t.Fatalf("localized item count = %d", got)
	}
}

func TestBuffItemsLocalizedFamilyNames(t *testing.T) {
	st := &Static{Buffs: map[int]Buff{
		1: {Name: "Basic Healing Potion", RawName: "Basic Healing Potion", Category: BuffCategoryPotion, Beneficial: true},
		2: {Name: "Exquisite Healing Potion", RawName: "Exquisite Healing Potion", Category: BuffCategoryPotion, Beneficial: true},
	}}
	loc := st.Localized(func(s string) string {
		switch s {
		case "Basic Healing Potion":
			return "初級の治癒ポーション"
		case "Exquisite Healing Potion":
			return "逸品の治癒ポーション"
		case "Healing Potion":
			return "回復ポーション"
		}
		return s
	})
	items := loc.BuffItems()
	if len(items) != 1 || items[0].Key() != "buff:potion:healing-potion" || items[0].Name != "回復ポーション" {
		t.Fatalf("localized items = %+v", items)
	}
}

func TestParseStaticPlaceables(t *testing.T) {
	b := relay.Batch{Tables: []relay.TableUpdate{{
		Table: "placeable_desc",
		Inserts: []relay.Row{
			row("id", 473470491, "name", "Growing Tropical Coconut Tree"),
		},
	}}}
	s := ParseStatic(b)
	if got := s.PlaceableName(473470491); got != "Growing Tropical Coconut Tree" {
		t.Fatalf("placeable = %q", got)
	}
}

func TestParseStaticSpawnData(t *testing.T) {
	some := func(placeableID string) []any {
		return []any{json.Number("0"), []any{[]any{
			json.Number(placeableID), json.Number("0.005"), json.Number("1"), json.Number("3"),
		}}}
	}
	b := relay.Batch{Tables: []relay.TableUpdate{
		{Table: "placeable_desc", Inserts: []relay.Row{
			row("id", 543204533, "name", "Rough Gem Geode", "tag", "Geode", "tier", 1),
			row("id", 1977288076, "name", "Briny Fleeing Fish", "tag", "Ocean Fishing Fish", "tier", 1),
		}},
		{Table: "extraction_recipe_desc", Inserts: []relay.Row{
			row("id", 11, "spawned_placeables", some("543204533")),
			row("id", 12, "spawned_placeables", []any{json.Number("1"), []any{}}),
			row("id", 13, "spawned_placeables", some("1977288076")),
			row("id", 14, "spawned_placeables", []any{json.Number("0"), []any{[]any{
				json.Number("12345"), json.Number("0"), json.Number("1"), json.Number("3"),
			}}}),
		}},
	}}
	s := ParseStatic(b)
	if s.PlaceableName(543204533) != "Rough Gem Geode" || s.PlaceableTags[543204533] != "Geode" || s.PlaceableTiers[543204533] != 1 {
		t.Fatalf("placeable spawn metadata = %q/%q/%d", s.PlaceableName(543204533), s.PlaceableTags[543204533], s.PlaceableTiers[543204533])
	}
	if !s.SpawnPlaceables[543204533] || !s.SpawnPlaceables[1977288076] || len(s.SpawnPlaceables) != 2 {
		t.Fatalf("spawn placeables = %v", s.SpawnPlaceables)
	}
}

func TestParseStaticPlaceableGrowth(t *testing.T) {
	outcome := func(probability, placeableID string) []any {
		return []any{json.Number(probability), json.Number(placeableID), json.Number("0"), json.Number("0")}
	}
	some := func(outcomes ...[]any) []any {
		list := make([]any, 0, len(outcomes))
		for _, o := range outcomes {
			list = append(list, o)
		}
		return []any{json.Number("0"), list}
	}
	b := relay.Batch{Tables: []relay.TableUpdate{{
		Table: "placeable_growth_desc",
		Inserts: []relay.Row{
			row("placeable_id", 10, "outcomes_v_2", some(outcome("1.0", "0"))),
			row("placeable_id", 20, "outcomes_v_2", some(outcome("20.0", "0"), outcome("80.0", "99"))),
			row("placeable_id", 30, "outcomes_v_2", some()),
			row("placeable_id", 40),
		},
	}}}
	s := ParseStatic(b)
	if !s.PlaceableExpires(10) {
		t.Fatal("only-zero outcomes did not expire")
	}
	if s.PlaceableExpires(20) {
		t.Fatal("replacement outcome treated as expiring")
	}
	if !s.PlaceableExpires(30) || !s.PlaceableExpires(40) {
		t.Fatalf("empty growth = %+v", s.PlaceableGrowth)
	}
	if s.PlaceableExpires(99) {
		t.Fatal("unknown placeable treated as expiring")
	}
}

func TestActiveBuffs(t *testing.T) {
	now := time.Unix(1000, 0)
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "active_buff_state", Inserts: []relay.Row{row(
			"entity_id", 7,
			"active_buffs", []any{
				[]any{json.Number("5"), []any{json.Number("970")}, json.Number("60"), []any{json.Number("0.1"), json.Number("0.2")}}, // 30s left
				[]any{json.Number("6"), []any{json.Number("0")}, json.Number("0"), []any{}},                                          // never started
				[]any{json.Number("7"), []any{json.Number("500")}, json.Number("-1"), []any{}},                                       // persistent
				[]any{json.Number("8"), []any{json.Number("900")}, json.Number("10"), []any{}},                                       // expired
				[]any{json.Number("11"), []any{json.Number("500")}, json.Number("-1"), []any{}},                                      // carrying cargo
			},
		)}},
	}})
	static := &Static{Buffs: map[int]Buff{
		5:  {Name: "Haste", Category: BuffCategoryWork, Beneficial: true, Icon: 0x35, Stats: []BuffStat{{Type: 15, Value: 0.084, Percent: true}, {Type: 16, Value: 0.084, Percent: true}}},
		6:  {Name: "Stale", Beneficial: true},
		7:  {Name: "Cargo", Beneficial: false},
		8:  {Name: "Old", Beneficial: true},
		11: {Name: "Carrying Cargo", Beneficial: false, Stats: []BuffStat{{Type: 4, Value: 0, Percent: true}}},
	}, StatNames: map[int]string{15: "Crafting Speed", 16: "Gathering Speed", 4: "Movement Multiplier"}}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", now)
	if len(v.Buffs) != 2 {
		t.Fatalf("buffs = %+v", v.Buffs)
	}
	if b := v.Buffs[0]; b.ID != 5 || b.Name != "Haste" || b.Category != BuffCategoryWork || b.Family != "buff:work:haste" || b.Remaining != 30*time.Second || !b.Beneficial {
		t.Fatalf("first buff = %+v", b)
	}
	if b := v.Buffs[0]; len(b.Stats) != 2 || b.Stats[0].Name != "Crafting Speed" || b.Stats[0].Value != 0.1 || !b.Stats[0].Percent {
		t.Fatalf("first buff stats = %+v", b.Stats)
	}
	if b := v.Buffs[1]; b.ID != 7 || !b.Persistent || b.Beneficial || b.Category != BuffCategoryDebuff {
		t.Fatalf("second buff = %+v", b)
	}
}

func TestActiveBuffShortRow(t *testing.T) {
	now := time.Unix(1000, 0)
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "active_buff_state", Inserts: []relay.Row{row(
			"entity_id", 7,
			// A row without the per-instance values uses the desc defaults.
			"active_buffs", []any{[]any{json.Number("5"), []any{json.Number("970")}, json.Number("60")}},
		)}},
	}})
	static := &Static{
		Buffs:     map[int]Buff{5: {Name: "Haste", Beneficial: true, Stats: []BuffStat{{Type: 15, Value: 0.05, Percent: true}}}},
		StatNames: map[int]string{15: "Crafting Speed"},
	}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", now)
	if len(v.Buffs) != 1 || v.Buffs[0].Name != "Haste" {
		t.Fatalf("buffs = %+v", v.Buffs)
	}
	if b := v.Buffs[0]; len(b.Stats) != 1 || b.Stats[0].Value != 0.05 || !b.Stats[0].Percent {
		t.Fatalf("stats = %+v", b.Stats)
	}
}

func TestCurrentAttack(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		// The game runs an attack on the upper body alongside a move.
		{Table: "player_action_state", Inserts: []relay.Row{
			row("auto_id", 1, "entity_id", 7, "action_type", enum(22), "layer", enum(0)),
			row("auto_id", 2, "entity_id", 7, "action_type", enum(1), "layer", enum(1),
				"target", []any{json.Number("0"), json.Number("99")}),
		}},
	}})
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, &Static{}, "", time.Now())
	if !v.Attacking {
		t.Fatal("attack not detected")
	}
	if v.Current != nil {
		t.Fatalf("attack shown as current action: %+v", v.Current)
	}
}

func TestStaticBaseUnlocalized(t *testing.T) {
	h := &Hub{}
	h.static = &Static{
		Recipes: map[int]Recipe{1: {ID: 1, Name: "Craft {0}", Outputs: []Stack{{ItemID: 10}}}},
		Items:   map[int]string{10: "Fiber"},
	}
	h.text = map[string]string{"Fiber": "繊維", "Craft {0}": "{0}を作る"}
	h.rebuildStatic()
	if got := h.Static().RecipeName(1); got != "繊維を作る" {
		t.Fatalf("view = %q", got)
	}
	// A failed refresh keeps this copy, so English comes back on a switch.
	if got := h.staticBase().RecipeName(1); got != "Craft Fiber" {
		t.Fatalf("base = %q", got)
	}
}
