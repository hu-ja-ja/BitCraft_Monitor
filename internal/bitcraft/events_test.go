package bitcraft

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func enum(i int) []any {
	return []any{json.Number(strconv.Itoa(i)), map[string]any{}}
}

func testStatic() *Static {
	return &Static{
		Recipes:   map[int]Recipe{5: {ID: 5, Name: "Make {0}", Actions: 50, Outputs: []Stack{{ItemID: 1}}}},
		Items:     map[int]string{1: "Plank"},
		Buildings: map[int]string{123: "Forge"},
		Resources: map[int]Resource{42: {Name: "Ore", MaxHealth: 100}},
	}
}

func seed(t *testing.T) *Store {
	t.Helper()
	s := NewStore()
	stats := make([]any, 52)
	stats[0], stats[1], stats[51] = json.Number("150"), json.Number("350"), json.Number("370")
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "character_stats_state", Inserts: []relay.Row{
			row("entity_id", 7, "values", stats),
		}},
		{Table: "stamina_state", Inserts: []relay.Row{
			row("entity_id", 7, "stamina", json.Number("349")),
		}},
		{Table: "satiation_state", Inserts: []relay.Row{
			row("entity_id", 7, "satiation", json.Number("40")),
		}},
		{Table: "health_state", Inserts: []relay.Row{
			row("entity_id", 7, "health", json.Number("150")),
		}},
		{Table: "building_state", Inserts: []relay.Row{
			row("entity_id", 900, "building_description_id", 123),
		}},
		{Table: "passive_craft_state", Inserts: []relay.Row{
			row("entity_id", 100, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "status", enum(1)),
		}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 49),
		}},
		{Table: "resource_state", Inserts: []relay.Row{
			row("entity_id", 901, "resource_id", 42),
		}},
		{Table: "resource_health_state", Inserts: []relay.Row{
			row("entity_id", 901, "health", json.Number("10")),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{
			row("auto_id", 2, "entity_id", 7, "target", []any{json.Number("0"), json.Number("901")},
				"recipe_id", []any{json.Number("1"), map[string]any{}}, "action_type", enum(4), "layer", enum(0)),
		}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{
			row("entity_id", 7, "is_walking", true),
		}},
	}})
	return s
}

func TestStaminaFull(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	b := relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "stamina_state",
		Deletes: []uint64{7},
		Inserts: []relay.Row{row("entity_id", 7, "stamina", json.Number("350"))},
	}}}
	changes := s.Apply(b)
	ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventStaminaFull || ev[0].Max != 350 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestStaminaUsed(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	step := func(v string) *Event {
		changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
			Table:   "stamina_state",
			Deletes: []uint64{7},
			Inserts: []relay.Row{row("entity_id", 7, "stamina", json.Number(v))},
		}}})
		ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
		if len(ev) == 0 {
			return nil
		}
		if len(ev) != 1 {
			t.Fatalf("events = %+v", ev)
		}
		return &ev[0]
	}

	// The seed at 349 has no earlier history, so only the seen dip counts.
	if ev := step("350"); ev == nil || ev.Used != 1 {
		t.Fatalf("first refill = %+v", ev)
	}
	step("300")
	step("280")
	// A live resubscribe swaps the rows but keeps the cycle's low mark.
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "character_stats_state", Inserts: []relay.Row{
			row("entity_id", 7, "values", []any{json.Number("150"), json.Number("350")}),
		}},
		{Table: "stamina_state", Inserts: []relay.Row{
			row("entity_id", 7, "stamina", json.Number("280")),
		}},
	}})
	step("320")
	if ev := step("350"); ev == nil || ev.Used != 70 {
		t.Fatalf("refill after dip = %+v", ev)
	}
	// Every refill starts a new cycle, even when no notification is shown.
	step("330")
	if ev := step("350"); ev == nil || ev.Used != 20 {
		t.Fatalf("second refill = %+v", ev)
	}
	if ev := step("350"); ev != nil {
		t.Fatalf("staying full emitted %+v", ev)
	}
	step("345")
	if ev := step("350"); ev == nil || ev.Used != 5 {
		t.Fatalf("short use = %+v", ev)
	}
}

func TestReconnectResetsStaminaCycle(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	defer h.cancel()
	reg := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	h.regions[12] = reg
	var events []Event
	h.SetNotify(func(ev []Event) { events = append(events, ev...) })
	stats := relay.TableUpdate{Table: "character_stats_state", Inserts: []relay.Row{
		row("entity_id", 7, "values", []any{json.Number("150"), json.Number("350")}),
	}}
	stamina := func(v string) relay.TableUpdate {
		return relay.TableUpdate{Table: "stamina_state", Deletes: []uint64{7}, Inserts: []relay.Row{
			row("entity_id", 7, "stamina", json.Number(v)),
		}}
	}
	reg.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{stats, stamina("350")}})
	reg.onStatus(relay.Status{State: relay.StateLive})
	reg.onUpdate(relay.Batch{Tables: []relay.TableUpdate{stamina("200")}})
	// A live resubscribe keeps the cycle; a connection drop does not.
	reg.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{stats, stamina("220")}})
	reg.onStatus(relay.Status{State: relay.StateReconnecting})
	reg.onStatus(relay.Status{State: relay.StateConnecting})
	reg.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{stats, stamina("300")}})
	events = nil
	reg.onUpdate(relay.Batch{Tables: []relay.TableUpdate{stamina("350")}})
	if len(events) != 1 || events[0].Kind != EventStaminaFull || events[0].Used != 50 {
		t.Fatalf("events after reconnect = %+v, want Used 50", events)
	}
}

func TestSatiationChanged(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	step := func(raw string, who map[uint64]bool) *Event {
		t.Helper()
		changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
			Table:   "satiation_state",
			Deletes: []uint64{7},
			Inserts: []relay.Row{row("entity_id", 7, "satiation", json.Number(raw))},
		}}})
		ev := DetectEvents(changes, s, testStatic(), who, time.Now())
		if len(ev) == 0 {
			return nil
		}
		if len(ev) != 1 {
			t.Fatalf("events = %+v", ev)
		}
		return &ev[0]
	}
	if ev := step("36.5", tracked); ev == nil || ev.Kind != EventSatiationChanged || ev.AccountID != 7 || ev.Value != 36.5 || ev.Max != 370 {
		t.Fatalf("drop = %+v", ev)
	}
	if ev := step("36.5", tracked); ev != nil {
		t.Fatalf("unchanged = %+v", ev)
	}
	if ev := step("40", map[uint64]bool{}); ev != nil {
		t.Fatalf("untracked = %+v", ev)
	}
	del := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "satiation_state", Deletes: []uint64{7}}}})
	if ev := DetectEvents(del, s, testStatic(), tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("delete = %+v", ev)
	}
	empty := NewStore()
	insert := empty.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "satiation_state", Inserts: []relay.Row{
		row("entity_id", 7, "satiation", json.Number("10")),
	}}}})
	if ev := DetectEvents(insert, empty, testStatic(), tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("insert = %+v", ev)
	}
}

func TestHealthChanged(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	step := func(raw string, who map[uint64]bool) *Event {
		t.Helper()
		changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
			Table:   "health_state",
			Deletes: []uint64{7},
			Inserts: []relay.Row{row("entity_id", 7, "health", json.Number(raw))},
		}}})
		ev := DetectEvents(changes, s, testStatic(), who, time.Now())
		if len(ev) == 0 {
			return nil
		}
		if len(ev) != 1 {
			t.Fatalf("events = %+v", ev)
		}
		return &ev[0]
	}
	if ev := step("140", tracked); ev == nil || ev.Kind != EventHealthChanged || ev.AccountID != 7 || ev.Value != 140 || ev.Max != 150 || ev.Loss != 10 {
		t.Fatalf("drop = %+v", ev)
	}
	if ev := step("150", tracked); ev == nil || ev.Kind != EventHealthChanged || ev.Value != 150 || ev.Loss != -10 {
		t.Fatalf("heal = %+v", ev)
	}
	if ev := step("150", tracked); ev != nil {
		t.Fatalf("unchanged = %+v", ev)
	}
	if ev := step("140", map[uint64]bool{}); ev != nil {
		t.Fatalf("untracked = %+v", ev)
	}
	del := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "health_state", Deletes: []uint64{7}}}})
	if ev := DetectEvents(del, s, testStatic(), tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("delete = %+v", ev)
	}
	empty := NewStore()
	insert := empty.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "health_state", Inserts: []relay.Row{
		row("entity_id", 7, "health", json.Number("100")),
	}}}})
	if ev := DetectEvents(insert, empty, testStatic(), tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("insert = %+v", ev)
	}
}

func TestPassiveQueue(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	b := relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "passive_craft_state",
		Deletes: []uint64{100},
		Inserts: []relay.Row{row("entity_id", 100, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "status", enum(2))},
	}}}
	changes := s.Apply(b)
	ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventPassiveDone || ev[0].BuildingName != "Forge" || ev[0].BuildingDescriptionID != 123 {
		t.Fatalf("events = %+v", ev)
	}

	s2 := seed(t)
	s2.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "passive_craft_state", Inserts: []relay.Row{
		row("entity_id", 101, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "status", enum(0)),
	}}}})
	changes = s2.Apply(b)
	ev = DetectEvents(changes, s2, testStatic(), tracked, time.Now())
	if len(ev) != 0 {
		t.Fatalf("queue open, events = %+v", ev)
	}

	// A queue of another item does not hold the finished one back.
	s3 := seed(t)
	s3.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "passive_craft_state", Inserts: []relay.Row{
		row("entity_id", 101, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 6, "status", enum(0)),
	}}}})
	changes = s3.Apply(b)
	if ev = DetectEvents(changes, s3, testStatic(), tracked, time.Now()); len(ev) != 1 {
		t.Fatalf("other item queued, events = %+v", ev)
	}
}

func TestPassiveDoneCount(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	// Two of the batch already finished and wait for collection.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "passive_craft_state", Inserts: []relay.Row{
		row("entity_id", 101, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "status", enum(2)),
		row("entity_id", 102, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "status", enum(2)),
	}}}})
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "passive_craft_state",
		Deletes: []uint64{100},
		Inserts: []relay.Row{row("entity_id", 100, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "status", enum(2))},
	}}})
	ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventPassiveDone || ev[0].Count != 3 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestPlaceableGrown(t *testing.T) {
	now := time.Unix(1000, 0)
	tracked := map[uint64]bool{7: true}
	setup := func(eta time.Time, extra bool) (*Store, relay.Batch) {
		s := NewStore()
		placeables := []relay.Row{
			row("entity_id", 500, "owner_entity_id", 7, "placeable_id", 10),
		}
		timers := []relay.Row{
			row("scheduled_id", 900, "entity_id", 500, "scheduled_at", scheduleAt(eta)),
		}
		deletes := []relay.TableUpdate{
			{Table: "placeable_state", Deletes: []uint64{500}},
			{Table: "placeable_growth_timer", Deletes: []uint64{900}},
		}
		if extra {
			placeables = append(placeables, row("entity_id", 501, "owner_entity_id", 7, "placeable_id", 10))
			timers = append(timers, row("scheduled_id", 901, "entity_id", 501, "scheduled_at", scheduleAt(eta)))
			deletes[0].Deletes = append(deletes[0].Deletes, 501)
			deletes[1].Deletes = append(deletes[1].Deletes, 901)
		}
		s.Replace(relay.Batch{Tables: []relay.TableUpdate{
			{Table: "placeable_state", Inserts: placeables},
			{Table: "placeable_growth_timer", Inserts: timers},
		}})
		return s, relay.Batch{Tables: deletes}
	}

	s, b := setup(now.Add(-time.Second), false)
	ev := DetectEvents(s.Apply(b), s, &Static{}, tracked, now)
	if len(ev) != 1 || ev[0].Kind != EventPlaceableGrown || ev[0].AccountID != 7 || ev[0].PlaceableID != 10 || ev[0].Count != 1 {
		t.Fatalf("events = %+v", ev)
	}

	// Removed shortly before its growth time is not a growth notification.
	s, b = setup(now.Add(3*time.Second), false)
	if ev := DetectEvents(s.Apply(b), s, &Static{}, tracked, now); len(ev) != 0 {
		t.Fatalf("early removal events = %+v", ev)
	}

	// Same placeable finishing in one transaction is counted once.
	s, b = setup(now.Add(-time.Second), true)
	ev = DetectEvents(s.Apply(b), s, &Static{}, tracked, now)
	if len(ev) != 1 || ev[0].Kind != EventPlaceableGrown || ev[0].Count != 2 {
		t.Fatalf("batched events = %+v", ev)
	}

	// SpacetimeDB commits the scheduled reducer (placeable delete) before
	// the scheduler's timer row delete, as two transactions.
	s, b = setup(now.Add(-time.Second), false)
	ev = DetectEvents(s.Apply(relay.Batch{Tables: []relay.TableUpdate{b.Tables[0]}}), s, &Static{}, tracked, now)
	if len(ev) != 1 || ev[0].Kind != EventPlaceableGrown || ev[0].PlaceableID != 10 || ev[0].Count != 1 {
		t.Fatalf("placeable delete first events = %+v", ev)
	}
	if ev := DetectEvents(s.Apply(relay.Batch{Tables: []relay.TableUpdate{b.Tables[1]}}), s, &Static{}, tracked, now); len(ev) != 0 {
		t.Fatalf("timer delete after placeable events = %+v", ev)
	}

	// If the timer delete comes first, the store still has the placeable row.
	s, b = setup(now.Add(-time.Second), false)
	ev = DetectEvents(s.Apply(relay.Batch{Tables: []relay.TableUpdate{b.Tables[1]}}), s, &Static{}, tracked, now)
	if len(ev) != 1 || ev[0].Kind != EventPlaceableGrown || ev[0].PlaceableID != 10 {
		t.Fatalf("timer delete first events = %+v", ev)
	}
	if ev := DetectEvents(s.Apply(relay.Batch{Tables: []relay.TableUpdate{b.Tables[0]}}), s, &Static{}, tracked, now); len(ev) != 0 {
		t.Fatalf("placeable delete after timer events = %+v", ev)
	}
}

func TestCraftDone(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	b := relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "progressive_action_state",
		Deletes: []uint64{200},
		Inserts: []relay.Row{row("entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50)},
	}}}
	changes := s.Apply(b)
	ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventCraftDone || ev[0].RecipeID != 5 || ev[0].BuildingName != "Forge" || ev[0].BuildingDescriptionID != 123 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestCraftDoneHelper(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "building_state", Inserts: []relay.Row{
			row("entity_id", 900, "building_description_id", 123),
		}},
		{Table: "progressive_action_state", Inserts: []relay.Row{row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900,
			"recipe_id", 5, "craft_count", 1, "progress", 50)}},
	}})
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "player_action_state",
		Inserts: []relay.Row{row("auto_id", 3, "entity_id", 7, "target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")}, "action_type", enum(20), "layer", enum(0))},
	}}})
	// The project finishing and the helper's action row ending arrive together.
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "progressive_action_state", Deletes: []uint64{200}},
		{Table: "player_action_state", Deletes: []uint64{3}},
	}})
	ev := DetectEvents(changes, s, testStatic(), map[uint64]bool{7: true}, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventCraftDone || ev[0].AccountID != 7 || ev[0].BuildingName != "Forge" {
		t.Fatalf("events = %+v", ev)
	}
}

func TestCraftDoneHelperActionSwitchesOff(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "building_state", Inserts: []relay.Row{
			row("entity_id", 900, "building_description_id", 123),
		}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 40),
			row("entity_id", 201, "owner_entity_id", 9, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 40),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 3, "entity_id", 7, "target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")}, "action_type", enum(20), "layer", enum(0),
		)}},
	}})
	// The helper's action row switches off in the transaction that completes
	// the project it was helping.
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 3, "entity_id", 7, "action_type", enum(0), "layer", enum(0),
		)}},
	}})
	ev := DetectEvents(changes, s, testStatic(), map[uint64]bool{7: true}, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventCraftDone || ev[0].AccountID != 7 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestCraftDoneHelperAfterActionEnded(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "building_state", Inserts: []relay.Row{
			row("entity_id", 900, "building_description_id", 123),
		}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 49),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 3, "entity_id", 7, "target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")}, "action_type", enum(20), "layer", enum(0),
		)}},
	}})
	// The helper's action ends in an earlier transaction than the completion.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 3, "entity_id", 7, "action_type", enum(0), "layer", enum(0),
		)},
	}}})
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50),
		},
	}}})
	ev := DetectEvents(changes, s, testStatic(), map[uint64]bool{7: true}, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventCraftDone || ev[0].AccountID != 7 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestCraftDoneUsesDisplayProject(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "building_state", Inserts: []relay.Row{
			row("entity_id", 900, "building_description_id", 123),
		}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 49, "lock_expiration", json.Number("100")),
			row("entity_id", 201, "owner_entity_id", 9, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 49, "lock_expiration", json.Number("200")),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 3, "entity_id", 7, "target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")}, "action_type", enum(20), "layer", enum(0),
		)}},
	}})
	static := testStatic()
	view := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now())
	if view.Current == nil || view.Current.Value != 49 {
		t.Fatalf("current action = %+v", view.Current)
	}
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50, "lock_expiration", json.Number("100")),
		},
	}}})
	if ev := DetectEvents(changes, s, static, map[uint64]bool{7: true}, time.Now()); len(ev) != 0 {
		t.Fatalf("other project events = %+v", ev)
	}
	changes = s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 201, "owner_entity_id", 9, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50, "lock_expiration", json.Number("200")),
		},
	}}})
	if ev := DetectEvents(changes, s, static, map[uint64]bool{7: true}, time.Now()); len(ev) != 1 || ev[0].AccountID != 7 {
		t.Fatalf("helped project events = %+v", ev)
	}
}

func TestCraftDoneOnlyHelpedProject(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "building_state", Inserts: []relay.Row{
			row("entity_id", 900, "building_description_id", 123),
		}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 49),
			row("entity_id", 201, "owner_entity_id", 9, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 49),
		}},
	}})
	// Account 7 helps project 200; project 201 is another job of the same
	// recipe at the same building.
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 3, "entity_id", 7, "target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")}, "action_type", enum(20), "layer", enum(0),
		)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{
			row("entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50),
		}},
	}})
	tracked := map[uint64]bool{7: true, 8: true}
	ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
	if len(ev) != 2 || ev[0].Kind != EventCraftDone || ev[1].Kind != EventCraftDone ||
		!((ev[0].AccountID == 7 && ev[1].AccountID == 8) || (ev[0].AccountID == 8 && ev[1].AccountID == 7)) {
		t.Fatalf("helped project events = %+v", ev)
	}

	// The other project finishing must not notify the helper of project 200.
	changes = s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "progressive_action_state",
		Inserts: []relay.Row{
			row("entity_id", 201, "owner_entity_id", 9, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50),
		},
	}}})
	if ev = DetectEvents(changes, s, testStatic(), tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("other project events = %+v", ev)
	}
}

func TestGatherDone(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	// The server deletes the depleted node and ends the extract action in
	// the same transaction, so the post-apply store no longer names either.
	b := relay.Batch{Tables: []relay.TableUpdate{
		{Table: "resource_health_state", Deletes: []uint64{901}},
		{Table: "resource_state", Deletes: []uint64{901}},
		{Table: "player_action_state", Inserts: []relay.Row{
			row("auto_id", 2, "entity_id", 7, "action_type", enum(0), "layer", enum(0)),
		}},
	}}
	changes := s.Apply(b)
	ev := DetectEvents(changes, s, testStatic(), tracked, time.Now())
	if len(ev) != 1 || ev[0].Kind != EventGatherDone || ev[0].AccountID != 7 || ev[0].TargetName != "Ore" || ev[0].ResourceID != 42 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestCraftCollectDoesNotRepeat(t *testing.T) {
	s := seed(t)
	tracked := map[uint64]bool{7: true}
	complete := relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "progressive_action_state",
		Deletes: []uint64{200},
		Inserts: []relay.Row{row("entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 50)},
	}}}
	changes := s.Apply(complete)
	if ev := DetectEvents(changes, s, testStatic(), tracked, time.Now()); len(ev) != 1 {
		t.Fatalf("completion events = %+v", ev)
	}

	// Collecting the finished project removes its row later.
	changes = s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "progressive_action_state",
		Deletes: []uint64{200},
	}}})
	if ev := DetectEvents(changes, s, testStatic(), tracked, time.Now()); len(ev) != 0 {
		t.Fatalf("collect events = %+v", ev)
	}
}
