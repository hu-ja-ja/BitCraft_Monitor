package bitcraft

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func idleTables(x string, signed bool) []relay.TableUpdate {
	return []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", signed)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number(x), "location_z", json.Number("200000"), "dimension", 0,
		)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0),
		)}},
	}
}

func idleStoreAt(at time.Time) *Store {
	s := NewStore()
	s.Replace(relay.Batch{At: at, Tables: idleTables("100000", true)})
	return s
}

func idleViewAt(s *Store, now time.Time) *AccountView {
	v := BuildAccountView(Account{EntityID: 7, Username: "X", Region: 12}, s, testStatic(), "", now)
	return &v
}

func TestIdleSinceTracksActivity(t *testing.T) {
	t0 := time.Unix(1000, 0)
	s := idleStoreAt(t0)
	if v := idleViewAt(s, t0.Add(20*time.Second)); !v.IdleSince.Equal(t0) {
		t.Fatalf("initial idle since = %v, want %v", v.IdleSince, t0)
	}
	// A move resets the idle clock.
	t1 := t0.Add(25 * time.Second)
	s.Apply(relay.Batch{At: t1, Tables: []relay.TableUpdate{{Table: "mobile_entity_state", Inserts: []relay.Row{row(
		"entity_id", 7, "location_x", json.Number("101000"), "location_z", json.Number("200000"), "dimension", 0,
	)}}}})
	if v := idleViewAt(s, t1.Add(5*time.Second)); !v.IdleSince.Equal(t1) {
		t.Fatalf("idle since after move = %v, want %v", v.IdleSince, t1)
	}
	// An active action prevents idling and resets the clock when it ends.
	t2 := t1.Add(10 * time.Second)
	s.Apply(relay.Batch{At: t2, Tables: []relay.TableUpdate{{Table: "player_action_state", Inserts: []relay.Row{row(
		"auto_id", 1, "entity_id", 7, "action_type", enum(ActionAttack), "layer", enum(0),
	)}}}})
	if v := idleViewAt(s, t2.Add(10*time.Second)); !v.IdleSince.IsZero() {
		t.Fatalf("idle since during action = %v, want zero", v.IdleSince)
	}
	t3 := t2.Add(15 * time.Second)
	s.Apply(relay.Batch{At: t3, Tables: []relay.TableUpdate{{Table: "player_action_state", Inserts: []relay.Row{row(
		"auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0),
	)}}}})
	if v := idleViewAt(s, t3.Add(5*time.Second)); !v.IdleSince.Equal(t3) {
		t.Fatalf("idle since after action = %v, want %v", v.IdleSince, t3)
	}
	// Stamina and health recovery changes count as activity.
	t4 := t3.Add(20 * time.Second)
	s.Apply(relay.Batch{At: t4, Tables: []relay.TableUpdate{{Table: "stamina_state", Inserts: []relay.Row{row(
		"entity_id", 7, "stamina", json.Number("200"),
	)}}}})
	if v := idleViewAt(s, t4.Add(5*time.Second)); !v.IdleSince.Equal(t4) {
		t.Fatalf("idle since after stamina change = %v, want %v", v.IdleSince, t4)
	}
	t5 := t4.Add(10 * time.Second)
	s.Apply(relay.Batch{At: t5, Tables: []relay.TableUpdate{{Table: "health_state", Inserts: []relay.Row{row(
		"entity_id", 7, "health", json.Number("100"),
	)}}}})
	if v := idleViewAt(s, t5.Add(5*time.Second)); !v.IdleSince.Equal(t5) {
		t.Fatalf("idle since after health change = %v, want %v", v.IdleSince, t5)
	}
	// Going offline clears idling; signing in starts a fresh clock.
	t6 := t5.Add(10 * time.Second)
	s.Apply(relay.Batch{At: t6, Tables: []relay.TableUpdate{{Table: "player_state", Inserts: []relay.Row{row(
		"entity_id", 7, "signed_in", false,
	)}}}})
	if v := idleViewAt(s, t6.Add(40*time.Second)); !v.IdleSince.IsZero() {
		t.Fatalf("idle since while offline = %v, want zero", v.IdleSince)
	}
	t7 := t6.Add(20 * time.Second)
	s.Apply(relay.Batch{At: t7, Tables: []relay.TableUpdate{{Table: "player_state", Inserts: []relay.Row{row(
		"entity_id", 7, "signed_in", true,
	)}}}})
	if v := idleViewAt(s, t7.Add(5*time.Second)); !v.IdleSince.Equal(t7) {
		t.Fatalf("idle since after sign-in = %v, want %v", v.IdleSince, t7)
	}
	// Progress made by another account does not reset this account's clock.
	t8 := t7.Add(10 * time.Second)
	s.Apply(relay.Batch{At: t8, Tables: []relay.TableUpdate{{Table: "progressive_action_state", Inserts: []relay.Row{row(
		"entity_id", 200, "owner_entity_id", 8, "building_entity_id", 900, "recipe_id", 5, "craft_count", 1, "progress", 10,
	)}}}})
	if v := idleViewAt(s, t8.Add(5*time.Second)); !v.IdleSince.Equal(t7) {
		t.Fatalf("idle since after other account's progress = %v, want %v", v.IdleSince, t7)
	}
}

func TestIdleMoveRowExpiry(t *testing.T) {
	t0 := time.Unix(1000, 0)
	moveRow := func(start time.Time, durationMs int) relay.TableUpdate {
		return relay.TableUpdate{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionPlayerMove), "layer", enum(0),
			"start_time", start.UnixMilli(), "duration", durationMs,
		)}}
	}
	newStore := func(action relay.TableUpdate) *Store {
		s := NewStore()
		s.Replace(relay.Batch{At: t0, Tables: []relay.TableUpdate{
			{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
			{Table: "mobile_entity_state", Inserts: []relay.Row{row(
				"entity_id", 7, "location_x", json.Number("100000"), "location_z", json.Number("200000"), "dimension", 0,
			)}},
			action,
		}})
		return s
	}
	// A move row whose leg and grace are over does not block idling.
	s := newStore(moveRow(t0.Add(-10*time.Second), 5000))
	if v := idleViewAt(s, t0.Add(20*time.Second)); v.Travel != nil || !v.IdleSince.Equal(t0) {
		t.Fatalf("expired move = travel %+v, idle since %v; want nil and %v", v.Travel, v.IdleSince, t0)
	}
	// A move leg blocks idling while it runs, and the idle clock starts at
	// its end rather than at its start.
	s = newStore(moveRow(t0, 60000))
	if v := idleViewAt(s, t0.Add(10*time.Second)); v.Travel == nil || !v.IdleSince.IsZero() {
		t.Fatalf("moving = travel %+v, idle since %v; want walking and zero", v.Travel, v.IdleSince)
	}
	end := t0.Add(60 * time.Second)
	if v := idleViewAt(s, end.Add(4*time.Second)); v.Travel != nil || !v.IdleSince.Equal(end) {
		t.Fatalf("after move = travel %+v, idle since %v; want nil and %v", v.Travel, v.IdleSince, end)
	}
}

func TestClockCorrectionRebasesIdleClock(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	reg := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	at := time.Now()
	reg.store = idleStoreAt(at)
	h.regions[12] = reg
	h.setServerOffset(time.Minute)
	got, ok := reg.store.LastActive(7)
	if !ok || got.Sub(h.serverNow()).Abs() > time.Second {
		t.Fatalf("rebased last active = %v, %v; want near %v", got, ok, h.serverNow())
	}
	if v := idleViewAt(reg.store, h.serverNow()); !v.IdleSince.Equal(got) {
		t.Fatalf("idle since after clock correction = %v, want %v", v.IdleSince, got)
	}
}

func pausedIdleStore(t *testing.T, at time.Time) *Store {
	t.Helper()
	s := NewStore()
	s.Replace(relay.Batch{At: at, Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("100000"), "location_z", json.Number("200000"), "dimension", 0,
		)}},
		{Table: "building_state", Inserts: []relay.Row{row("entity_id", 900, "building_description_id", 123)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
			"recipe_id", 5, "craft_count", 1, "progress", 10,
		)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")},
		)}},
	}})
	return s
}

func TestIdlePausedWorkCountsAsIdle(t *testing.T) {
	t0 := time.Unix(1000, 0)
	s := pausedIdleStore(t, t0)
	// Work pauses without moving: the sticky bar stays displayed as paused,
	// but the player is idling from the pause.
	t1 := t0.Add(10 * time.Second)
	s.Apply(relay.Batch{At: t1, Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row("auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0))},
	}}})
	if v := idleViewAt(s, t1.Add(60*time.Second)); v.Current == nil || !v.Current.Paused || !v.IdleSince.Equal(t1) {
		t.Fatalf("paused work = %+v, idle since = %v, want %v", v.Current, v.IdleSince, t1)
	}
	// A helper finishing the project removes the paused bar without
	// restarting the idle clock.
	t2 := t1.Add(70 * time.Second)
	s.Apply(relay.Batch{At: t2, Tables: []relay.TableUpdate{{Table: "progressive_action_state", Inserts: []relay.Row{row(
		"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
		"recipe_id", 5, "craft_count", 1, "progress", 50,
	)}}}})
	now := t2.Add(5 * time.Second)
	v := idleViewAt(s, now)
	if v.Current != nil {
		t.Fatalf("completed paused work still shown: %+v", v.Current)
	}
	if !v.IdleSince.Equal(t1) {
		t.Fatalf("idle since after clear = %v, want %v", v.IdleSince, t1)
	}
	// Later ticks keep counting from the pause.
	if v := idleViewAt(s, now.Add(10*time.Second)); !v.IdleSince.Equal(t1) {
		t.Fatalf("idle since after later tick = %v, want %v", v.IdleSince, t1)
	}
}

func TestIdleEscPausedWorkCountsAsIdle(t *testing.T) {
	s := pausedIdleStore(t, time.Unix(1000, 0))
	t1 := time.Unix(1000, 5)
	s.Apply(relay.Batch{At: t1, Tables: []relay.TableUpdate{{Table: "player_action_state", Inserts: []relay.Row{row(
		"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
		"target", []any{json.Number("0"), json.Number("900")},
		"recipe_id", []any{json.Number("0"), json.Number("5")},
		"client_cancel", true, "last_action_result", enum(3),
	)}}}})
	v := idleViewAt(s, t1.Add(60*time.Second))
	if v.Current == nil || !v.Current.Paused || !v.IdleSince.Equal(t1) {
		t.Fatalf("cancelled work = %+v, idle since = %v, want paused at %v", v.Current, v.IdleSince, t1)
	}
}

func TestIdlePausedWorkResetsOnMovement(t *testing.T) {
	t0 := time.Unix(1000, 0)
	s := pausedIdleStore(t, t0)
	t1 := t0.Add(10 * time.Second)
	s.Apply(relay.Batch{At: t1, Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row("auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0))},
	}}})
	if v := idleViewAt(s, t1.Add(60*time.Second)); !v.IdleSince.Equal(t1) {
		t.Fatalf("idle since with paused work = %v, want %v", v.IdleSince, t1)
	}
	t2 := t1.Add(70 * time.Second)
	s.Apply(relay.Batch{At: t2, Tables: []relay.TableUpdate{{Table: "mobile_entity_state", Inserts: []relay.Row{row(
		"entity_id", 7, "location_x", json.Number("101000"), "location_z", json.Number("200000"), "dimension", 0,
	)}}}})
	v := idleViewAt(s, t2.Add(10*time.Second))
	if v.Current != nil {
		t.Fatalf("paused work after move = %+v", v.Current)
	}
	if !v.IdleSince.Equal(t2) {
		t.Fatalf("idle since after move = %v, want %v", v.IdleSince, t2)
	}
}

func TestIdleSurvivesSnapshotUnlessActivityChanged(t *testing.T) {
	t0 := time.Unix(1000, 0)
	s := idleStoreAt(t0)
	if v := idleViewAt(s, t0.Add(20*time.Second)); !v.IdleSince.Equal(t0) {
		t.Fatalf("initial idle since = %v, want %v", v.IdleSince, t0)
	}
	// Resubscribing the same rows keeps the idle clock.
	s.Replace(relay.Batch{At: t0.Add(25 * time.Second), Tables: idleTables("100000", true)})
	if v := idleViewAt(s, t0.Add(40*time.Second)); !v.IdleSince.Equal(t0) {
		t.Fatalf("idle since after unchanged snapshot = %v, want %v", v.IdleSince, t0)
	}
	// A move seen only in the snapshot restarts the clock at snapshot time.
	t1 := t0.Add(50 * time.Second)
	s.Replace(relay.Batch{At: t1, Tables: idleTables("101000", true)})
	if v := idleViewAt(s, t1.Add(5*time.Second)); !v.IdleSince.Equal(t1) {
		t.Fatalf("idle since after moved snapshot = %v, want %v", v.IdleSince, t1)
	}
	// Going offline in a snapshot clears idling.
	s.Replace(relay.Batch{At: t1.Add(20 * time.Second), Tables: idleTables("101000", false)})
	if v := idleViewAt(s, t1.Add(30*time.Second)); !v.IdleSince.IsZero() {
		t.Fatalf("idle since after offline snapshot = %v, want zero", v.IdleSince)
	}
}
