package bitcraft

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func TestBuildAccountViewStats(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "stamina_state", Inserts: []relay.Row{row("entity_id", 7, "stamina", json.Number("54.2"))}},
		{Table: "health_state", Inserts: []relay.Row{row("entity_id", 7, "health", json.Number("150"))}},
		{Table: "character_stats_state", Inserts: []relay.Row{row("entity_id", 7, "values", []any{json.Number("150"), json.Number("350")})}},
	}})
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, &Static{}, "", time.Now())
	if v.MaxHealth != 150 || v.MaxStamina != 350 {
		t.Fatalf("max health/stamina = %v/%v", v.MaxHealth, v.MaxStamina)
	}
	if v.Health != 150 || v.Stamina != 54.2 {
		t.Fatalf("health/stamina = %v/%v", v.Health, v.Stamina)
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
				{Table: "mobile_entity_state", Inserts: []relay.Row{row(
					"entity_id", 7, "destination_x", 10, "destination_z", 20,
				)}},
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
			if !tc.want {
				return
			}
			if v.Travel.DestX != 10 || v.Travel.DestZ != 20 {
				t.Fatalf("destination = %d,%d", v.Travel.DestX, v.Travel.DestZ)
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
