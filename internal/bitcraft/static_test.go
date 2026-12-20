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
				"stats", []any{
					[]any{enum(15), json.Number("0.084"), true},
					[]any{enum(16), json.Number("0.084"), true},
				}),
		}},
		{Table: "character_stat_desc", Inserts: []relay.Row{
			row("stat_type", 15, "name", "Crafting Speed"),
			row("stat_type", 16, "name", "Gathering Speed"),
		}},
	}}
	s := ParseStatic(b)
	got, ok := s.Buff(7)
	if !ok || got.Name != "Inner Light" || !got.Beneficial || got.Icon != 0x16 {
		t.Fatalf("buff = %+v, %v", got, ok)
	}
	if len(got.Stats) != 2 || got.Stats[0].Type != 15 || got.Stats[0].Value != 0.084 || !got.Stats[0].Percent {
		t.Fatalf("buff stats = %+v", got.Stats)
	}
	if got := s.StatName(15); got != "Crafting Speed" {
		t.Fatalf("stat = %q", got)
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
		5:  {Name: "Haste", Beneficial: true, Icon: 0x35, Stats: []BuffStat{{Type: 15, Value: 0.084, Percent: true}, {Type: 16, Value: 0.084, Percent: true}}},
		6:  {Name: "Stale", Beneficial: true},
		7:  {Name: "Cargo", Beneficial: false},
		8:  {Name: "Old", Beneficial: true},
		11: {Name: "Carrying Cargo", Beneficial: false, Stats: []BuffStat{{Type: 4, Value: 0, Percent: true}}},
	}, StatNames: map[int]string{15: "Crafting Speed", 16: "Gathering Speed", 4: "Movement Multiplier"}}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", now)
	if len(v.Buffs) != 2 {
		t.Fatalf("buffs = %+v", v.Buffs)
	}
	if b := v.Buffs[0]; b.ID != 5 || b.Name != "Haste" || b.Remaining != 30*time.Second || !b.Beneficial {
		t.Fatalf("first buff = %+v", b)
	}
	if b := v.Buffs[0]; len(b.Stats) != 2 || b.Stats[0].Name != "Crafting Speed" || b.Stats[0].Value != 0.1 || !b.Stats[0].Percent {
		t.Fatalf("first buff stats = %+v", b.Stats)
	}
	if b := v.Buffs[1]; b.ID != 7 || !b.Persistent || b.Beneficial {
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
