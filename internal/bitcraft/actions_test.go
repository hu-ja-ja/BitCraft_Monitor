package bitcraft

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func TestParseStaticConstructionTerraform(t *testing.T) {
	b := relay.Batch{Tables: []relay.TableUpdate{
		{Table: "building_desc", Inserts: []relay.Row{
			row("id", 123, "name", "Forge"),
		}},
		{Table: "construction_recipe_desc", Inserts: []relay.Row{
			row("id", 500, "name", "Construction", "actions_required", 50, "building_description_id", 123),
		}},
		{Table: "terraform_recipe_desc", Inserts: []relay.Row{
			row("difference", 7, "actions_count", 165),
		}},
	}}
	s := ParseStatic(b)
	if c, ok := s.Construction(500); !ok || c.Actions != 50 || s.ConstructionName(500) != "Forge" {
		t.Fatalf("construction = %+v, %v", c, ok)
	}
	if got := s.TerraformActions(7); got != 165 {
		t.Fatalf("terraform actions = %d", got)
	}
}

func TestCurrentBuild(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(7), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("700")},
			"recipe_id", []any{json.Number("0"), json.Number("500")},
		)}},
		{Table: "project_site_state", Inserts: []relay.Row{row(
			"entity_id", 700, "construction_recipe_id", 500, "progress", 30,
		)}},
	}})
	static := &Static{
		Buildings:     map[int]string{123: "Forge"},
		Constructions: map[int]Construction{500: {Name: "Construction", Actions: 50, BuildingID: 123}},
	}
	v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now())
	if v.Current == nil {
		t.Fatal("no current action")
	}
	c := v.Current
	if c.ActionType != 7 || c.Name != "Forge" || !c.HasTarget || c.Value != 30 || c.Max != 50 {
		t.Fatalf("build action = %+v", c)
	}
}

func TestCurrentTerraformTotalChanges(t *testing.T) {
	s := NewStore()
	action := func(recipe int) relay.Row {
		return row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(12), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("800")},
			"recipe_id", []any{json.Number("0"), json.Number(strconv.Itoa(recipe))},
		)
	}
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{action(7)}},
		{Table: "terraform_progress_state", Inserts: []relay.Row{row(
			"entity_id", 800, "final_height_target", 127, "next_height_target", 130, "progress", 126,
		)}},
	}})
	static := &Static{Terraforms: map[int]int{7: 165, 3: 50}}
	view := func() *CurrentAction {
		return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current
	}
	if c := view(); c == nil || c.ActionType != 12 || c.Value != 126 || c.Max != 165 {
		t.Fatalf("terraform action = %+v", c)
	}
	// Changing the target height changes the recipe and so the bar's total.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_action_state", Inserts: []relay.Row{action(3)}},
		{Table: "terraform_progress_state", Inserts: []relay.Row{row(
			"entity_id", 800, "final_height_target", 127, "next_height_target", 130, "progress", 10,
		)}},
	}})
	if c := view(); c == nil || c.Value != 10 || c.Max != 50 {
		t.Fatalf("retargeted terraform action = %+v", c)
	}
}

func TestBuildDone(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(7), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("700")},
		)}},
		{Table: "project_site_state", Inserts: []relay.Row{row(
			"entity_id", 700, "construction_recipe_id", 500, "progress", 49,
		)}},
	}})
	static := &Static{
		Buildings:     map[int]string{123: "Forge"},
		Constructions: map[int]Construction{500: {Name: "Construction", Actions: 50, BuildingID: 123}},
	}
	tracked := map[uint64]bool{7: true}
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "project_site_state", Inserts: []relay.Row{row(
		"entity_id", 700, "construction_recipe_id", 500, "progress", 50,
	)}}}})
	ev := DetectEvents(changes, s, static, tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventBuildDone || ev[0].AccountID != 7 || ev[0].BuildingName != "Forge" {
		t.Fatalf("events = %+v", ev)
	}
	changes = s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "project_site_state", Deletes: []uint64{700},
	}}})
	if ev := DetectEvents(changes, s, static, tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("collect events = %+v", ev)
	}
}

func TestTerraformDone(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(12), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("800")},
		)}},
		{Table: "terraform_progress_state", Inserts: []relay.Row{row(
			"entity_id", 800, "final_height_target", 9, "next_height_target", 9, "progress", 160,
		)}},
	}})
	tracked := map[uint64]bool{7: true}
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "terraform_progress_state", Inserts: []relay.Row{row(
		"entity_id", 800, "final_height_target", 9, "next_height_target", 10, "progress", 0,
	)}}}})
	ev := DetectEvents(changes, s, &Static{}, tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventTerraformDone || ev[0].AccountID != 7 {
		t.Fatalf("events = %+v", ev)
	}
	changes = s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "terraform_progress_state", Inserts: []relay.Row{row(
		"entity_id", 800, "final_height_target", 9, "next_height_target", 10, "progress", 10,
	)}}}})
	if ev := DetectEvents(changes, s, &Static{}, tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("later progress events = %+v", ev)
	}
}

func TestTerraformSentinelDoesNotNotify(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(12), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("800")},
		)}},
		{Table: "terraform_progress_state", Inserts: []relay.Row{row(
			"entity_id", 800, "final_height_target", 9, "next_height_target", 9, "progress", 160,
		)}},
	}})
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "terraform_progress_state", Inserts: []relay.Row{row(
		"entity_id", 800, "final_height_target", -1, "next_height_target", -1, "progress", -1,
	)}}}})
	if ev := DetectEvents(changes, s, &Static{}, map[uint64]bool{7: true}, time.Now()); len(ev) != 0 {
		t.Fatalf("sentinel events = %+v", ev)
	}
}

func TestActionTargetIDs(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "player_action_state",
		Inserts: []relay.Row{
			row("auto_id", 1, "entity_id", 7, "action_type", enum(7), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("700")}),
			row("auto_id", 2, "entity_id", 7, "action_type", enum(12), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("800")}),
			row("auto_id", 3, "entity_id", 8, "action_type", enum(7), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("701")}),
		},
	}}})
	r := &Region{accounts: []Account{{EntityID: 7}}, store: s}
	if got := r.projectSiteIDs(); len(got) != 1 || got[0] != 700 {
		t.Fatalf("project sites = %v", got)
	}
	if got := r.terraformIDs(); len(got) != 1 || got[0] != 800 {
		t.Fatalf("terraform targets = %v", got)
	}
	q := strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "SELECT * FROM project_site_state WHERE entity_id = 700") {
		t.Fatalf("queries missing project site: %s", q)
	}
	if !strings.Contains(q, "SELECT * FROM terraform_progress_state WHERE entity_id = 800") {
		t.Fatalf("queries missing terraform progress: %s", q)
	}
}

func TestBuildingIDs(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "passive_craft_state", Inserts: []relay.Row{
			row("entity_id", 1, "owner_entity_id", 7, "building_entity_id", 700),
			row("entity_id", 2, "owner_entity_id", 8, "building_entity_id", 701),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{
			row("auto_id", 1, "entity_id", 7, "action_type", enum(20), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("702")}),
			row("auto_id", 2, "entity_id", 8, "action_type", enum(20), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("703")}),
		}},
	}})
	r := &Region{accounts: []Account{{EntityID: 7}}, store: s}
	if got := r.buildingIDs(); len(got) != 2 || got[0] != 700 || got[1] != 702 {
		t.Fatalf("building ids = %v", got)
	}
	q := strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "SELECT * FROM building_state WHERE entity_id = 700 OR entity_id = 702") {
		t.Fatalf("queries missing building_state: %s", q)
	}
	if !strings.Contains(q, "SELECT * FROM progressive_action_state WHERE building_entity_id = 700 OR building_entity_id = 702") {
		t.Fatalf("queries missing progressive_action_state: %s", q)
	}
}

func TestCraftEventSelectsProject(t *testing.T) {
	s := NewStore()
	project := func(id, owner uint64, progress, count int, lock string) relay.Row {
		return row("entity_id", id, "building_entity_id", 704, "recipe_id", 500,
			"owner_entity_id", owner, "progress", progress, "craft_count", count,
			"lock_expiration", map[string]any{"__timestamp_micros_since_unix_epoch__": json.Number(lock)})
	}
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("704")},
			"recipe_id", []any{json.Number("0"), json.Number("500")},
		)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			project(100, 8, 1, 1, "100"),
			project(101, 9, 7, 2, "200"),
		}},
	}})
	static := &Static{Recipes: map[int]Recipe{500: {Name: "R", Actions: 10}}}
	view := func() *CurrentAction {
		return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current
	}
	// Without an event the highest lock wins.
	if c := view(); c == nil || c.Value != 7 || c.Max != 20 {
		t.Fatalf("craft action before event = %+v", c)
	}
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "craft_event",
		Inserts: []relay.Row{row(
			"actor_entity_id", 7, "target_entity_id", 100, "progress", 3, "is_crit", false,
		)},
	}}})
	if len(changes) != 0 {
		t.Fatalf("event changes = %+v, want none", changes)
	}
	if c := view(); c == nil || c.Value != 1 || c.Max != 10 {
		t.Fatalf("craft action after event = %+v", c)
	}
	if rows := s.Rows("craft_event"); len(rows) != 0 {
		t.Fatalf("craft_event cached %d rows, want 0", len(rows))
	}
}

func TestResourceIDs(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "player_action_state",
		Inserts: []relay.Row{
			row("auto_id", 1, "entity_id", 7, "action_type", enum(4), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("900")}),
			row("auto_id", 2, "entity_id", 8, "action_type", enum(4), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("901")}),
		},
	}}})
	r := &Region{accounts: []Account{{EntityID: 7}}, store: s}
	if got := r.resourceIDs(); len(got) != 1 || got[0] != 900 {
		t.Fatalf("resource ids = %v", got)
	}
	q := strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "SELECT * FROM resource_health_state WHERE entity_id = 900") {
		t.Fatalf("queries missing resource_health_state: %s", q)
	}
	if !strings.Contains(q, "SELECT * FROM resource_state WHERE entity_id = 900") {
		t.Fatalf("queries missing resource_state: %s", q)
	}
	if !strings.Contains(q, "SELECT * FROM craft_event WHERE actor_entity_id = 7") {
		t.Fatalf("queries missing craft_event: %s", q)
	}
}
