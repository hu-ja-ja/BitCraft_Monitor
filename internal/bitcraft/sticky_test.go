package bitcraft

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func stickyCraftStore(t *testing.T) *Store {
	t.Helper()
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("100000"), "location_z", json.Number("200000"), "is_walking", false,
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

func pauseStickyAction(s *Store, id uint64, autoID uint64) {
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{autoID},
		Inserts: []relay.Row{row("auto_id", autoID, "entity_id", id, "action_type", enum(0), "layer", enum(0))},
	}}})
}

func stickyCraftView(s *Store) *CurrentAction {
	static := testStatic()
	static.Recipes[5] = Recipe{ID: 5, Name: "Make Plank", Actions: 50}
	return BuildAccountView(Account{EntityID: 7, Username: "X", Region: 12}, s, static, "", time.Now()).Current
}

func TestStickyAttackTakesPriorityOverPausedWork(t *testing.T) {
	s := stickyCraftStore(t)
	pauseStickyAction(s, 7, 1)
	if c := stickyCraftView(s); c == nil || !c.Paused {
		t.Fatalf("paused craft = %+v, want paused", c)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state", Inserts: []relay.Row{row(
		"auto_id", 2, "entity_id", 7, "action_type", enum(ActionAttack), "layer", enum(1),
	)}}}})
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("paused craft shown while attacking: %+v", c)
	}
	if v := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, testStatic(), "", time.Now()); !v.Attacking || v.Current != nil {
		t.Fatalf("attacking view = %+v, current %+v", v, v.Current)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state", Deletes: []uint64{2}}}})
	if c := stickyCraftView(s); c == nil || !c.Paused {
		t.Fatalf("paused craft after attack = %+v, want restored", c)
	}
}

func TestStickyCraftStaysPinnedToItsProject(t *testing.T) {
	project := func(id, owner uint64, progress, lock int) relay.Row {
		return row("entity_id", id, "building_entity_id", 900, "recipe_id", 5,
			"owner_entity_id", owner, "craft_count", 1, "progress", progress,
			"lock_expiration", map[string]any{"__timestamp_micros_since_unix_epoch__": json.Number(strconv.Itoa(lock))})
	}
	static := testStatic()
	static.Recipes[5] = Recipe{ID: 5, Name: "Make Plank", Actions: 50}
	view := func(s *Store) *CurrentAction {
		return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current
	}
	reload := func(s *Store, active bool) {
		action := row("auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0))
		if active {
			action = row("auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("900")},
				"recipe_id", []any{json.Number("0"), json.Number("5")})
		}
		s.Replace(relay.Batch{Tables: []relay.TableUpdate{
			{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
			{Table: "mobile_entity_state", Inserts: []relay.Row{row(
				"entity_id", 7, "location_x", json.Number("100000"), "location_z", json.Number("200000"), "dimension", 0,
			)}},
			{Table: "player_action_state", Inserts: []relay.Row{action}},
			{Table: "progressive_action_state", Inserts: []relay.Row{
				project(200, 7, 10, 100),
				project(201, 8, 30, 200),
			}},
		}})
	}
	s := NewStore()
	reload(s, true)
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "craft_event", Inserts: []relay.Row{row(
		"actor_entity_id", 7, "target_entity_id", 200, "progress", 3, "is_crit", false,
	)}}}})
	pauseStickyAction(s, 7, 1)
	if c := view(s); c == nil || !c.Paused || c.Value != 10 {
		t.Fatalf("pinned paused craft = %+v, want project 200 at 10", c)
	}
	// Resubscribing keeps the pinned project even though project 201 has the
	// higher lock value.
	reload(s, false)
	if c := view(s); c == nil || !c.Paused || c.Value != 10 {
		t.Fatalf("paused craft after reload = %+v, want project 200 at 10", c)
	}
	// Deleting the pinned project clears the paused work even while another
	// matching project still exists.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "progressive_action_state", Deletes: []uint64{200}}}})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("deleted pinned project left sticky")
	}
	if c := view(s); c != nil {
		t.Fatalf("deleted pinned project showed %+v", c)
	}
}

func TestStickyClearedWhenAccountLeavesRegion(t *testing.T) {
	s := stickyCraftStore(t)
	pauseStickyAction(s, 7, 1)
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	defer h.cancel()
	r := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	r.store = s
	r.SetAccounts([]Account{{EntityID: 7, Region: 12}}, nil)
	if _, ok := s.StickyAction(7); !ok {
		t.Fatal("sticky cleared while the account is still live")
	}
	r.SetAccounts([]Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("sticky survived leaving the region as an asset owner")
	}
}

func TestStickyCraftReflectsHelperProgressAndCompletion(t *testing.T) {
	s := stickyCraftStore(t)
	if c := stickyCraftView(s); c == nil || c.Value != 10 || c.Max != 50 || c.Paused {
		t.Fatalf("active craft = %+v", c)
	}
	pauseStickyAction(s, 7, 1)
	if c := stickyCraftView(s); c == nil || c.Value != 10 || c.Max != 50 || !c.Paused {
		t.Fatalf("paused craft = %+v", c)
	}
	// Another player helping the same project moves the paused bar.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "progressive_action_state", Inserts: []relay.Row{row(
		"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
		"recipe_id", 5, "craft_count", 1, "progress", 30,
	)}}}})
	if c := stickyCraftView(s); c == nil || c.Value != 30 || c.Max != 50 || !c.Paused {
		t.Fatalf("helped craft = %+v", c)
	}
	// The helper finishes it; no completion event is needed for this account.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "progressive_action_state", Inserts: []relay.Row{row(
		"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
		"recipe_id", 5, "craft_count", 1, "progress", 50,
	)}}}})
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("completed craft still shown: %+v", c)
	}
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("completed craft left sticky")
	}
}

func TestStickyBuildProgressAndSubscription(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row("entity_id", 7, "location_x", 1, "location_z", 2, "is_walking", false)}},
		{Table: "project_site_state", Inserts: []relay.Row{row("entity_id", 700, "construction_recipe_id", 500, "progress", 10)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("700")},
		)}},
	}})
	static := &Static{Constructions: map[int]Construction{500: {Name: "Wall", Actions: 50}}}
	view := func() *CurrentAction {
		return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current
	}
	if c := view(); c == nil || c.Value != 10 || c.Max != 50 {
		t.Fatalf("active build = %+v", c)
	}
	pauseStickyAction(s, 7, 1)

	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	defer h.cancel()
	r := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	r.store = s
	if got := r.projectSiteIDs(); len(got) != 1 || got[0] != 700 {
		t.Fatalf("paused project site ids = %v, want [700]", got)
	}
	q := strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "SELECT * FROM project_site_state WHERE entity_id = 700") {
		t.Fatalf("paused project site not subscribed: %s", q)
	}
	if c := view(); c == nil || c.Value != 10 {
		t.Fatalf("paused build = %+v", c)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "project_site_state", Inserts: []relay.Row{row(
		"entity_id", 700, "construction_recipe_id", 500, "progress", 30,
	)}}}})
	if c := view(); c == nil || c.Value != 30 {
		t.Fatalf("helped build = %+v", c)
	}
}

func TestStickyGatherHelperProgress(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row("entity_id", 7, "location_x", 1, "location_z", 2, "is_walking", false)}},
		{Table: "resource_state", Inserts: []relay.Row{row("entity_id", 901, "resource_id", 42)}},
		{Table: "resource_health_state", Inserts: []relay.Row{row("entity_id", 901, "health", json.Number("100"))}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionExtract), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("901")},
		)}},
	}})
	static := testStatic()
	view := func() *CurrentAction {
		return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current
	}
	if c := view(); c == nil || c.Name != "Ore" || c.Value != 100 {
		t.Fatalf("active gather = %+v", c)
	}
	pauseStickyAction(s, 7, 1)
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "resource_health_state", Inserts: []relay.Row{row(
		"entity_id", 901, "health", json.Number("40"),
	)}}}})
	if c := view(); c == nil || c.Name != "Ore" || c.Value != 40 {
		t.Fatalf("paused gather after help = %+v", c)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "resource_health_state", Inserts: []relay.Row{row(
		"entity_id", 901, "health", json.Number("0"),
	)}}}})
	if c := view(); c != nil {
		t.Fatalf("depleted gather still shown: %+v", c)
	}
}

func TestStickyClearedByMovementAndOffline(t *testing.T) {
	cases := []struct {
		name  string
		table relay.TableUpdate
	}{
		{"coordinates", relay.TableUpdate{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("101000"), "location_z", json.Number("200000"), "is_walking", false,
		)}}},
		{"offline", relay.TableUpdate{Table: "player_state", Inserts: []relay.Row{row(
			"entity_id", 7, "signed_in", false,
		)}}},
		{"mobile removed", relay.TableUpdate{Table: "mobile_entity_state", Deletes: []uint64{7}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := stickyCraftStore(t)
			pauseStickyAction(s, 7, 1)
			if c := stickyCraftView(s); c == nil {
				t.Fatal("paused work not shown")
			}
			s.Apply(relay.Batch{Tables: []relay.TableUpdate{tc.table}})
			if _, ok := s.StickyAction(7); ok {
				t.Fatal("sticky survived clear")
			}
			if c := stickyCraftView(s); c != nil {
				t.Fatalf("paused work shown after clear: %+v", c)
			}
		})
	}
}

func TestStickyIgnoresSmallMovement(t *testing.T) {
	s := stickyCraftStore(t)
	pauseStickyAction(s, 7, 1)
	// A small coordinate change, walking flag and move action without half a
	// tile of displacement do not end the paused work.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("100293"), "location_z", json.Number("200000"), "is_walking", true,
		)}},
		{Table: "player_action_state", Deletes: []uint64{1}, Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionPlayerMove), "layer", enum(0),
		)}},
	}})
	if _, ok := s.StickyAction(7); !ok {
		t.Fatal("small movement cleared sticky")
	}
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("paused work shown during move action: %+v", c)
	}
	// Returning to idle shows the remembered work again.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row("auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0))},
	}}})
	if c := stickyCraftView(s); c == nil || !c.Paused {
		t.Fatalf("paused work after small movement = %+v", c)
	}
	// Another small step accumulates from the remembered spot past half a tile.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "mobile_entity_state", Inserts: []relay.Row{row(
		"entity_id", 7, "location_x", json.Number("100550"), "location_z", json.Number("200000"), "is_walking", false,
	)}}}})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("accumulated movement kept sticky")
	}
}

func TestStickySurvivesSnapshot(t *testing.T) {
	newStore := func() *Store {
		s := stickyCraftStore(t)
		pauseStickyAction(s, 7, 1)
		return s
	}
	s := newStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("100293"), "location_z", json.Number("200000"), "is_walking", false,
		)}},
		{Table: "building_state", Inserts: []relay.Row{row("entity_id", 900, "building_description_id", 123)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
			"recipe_id", 5, "craft_count", 1, "progress", 10,
		)}},
	}})
	if c := stickyCraftView(s); c == nil || c.Value != 10 {
		t.Fatalf("work lost on resubscribe snapshot: %+v", c)
	}
	s = newStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("101000"), "location_z", json.Number("200000"), "is_walking", false,
		)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
			"recipe_id", 5, "craft_count", 1, "progress", 10,
		)}},
	}})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("movement seen in snapshot left sticky")
	}
}

func TestStickyEscCancelShowsPaused(t *testing.T) {
	s := stickyCraftStore(t)
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")},
			"client_cancel", true, "last_action_result", enum(3),
		)},
	}}})
	if c := stickyCraftView(s); c == nil || !c.Paused || c.Value != 10 || c.Max != 50 {
		t.Fatalf("cancelled craft = %+v", c)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "progressive_action_state", Inserts: []relay.Row{row(
		"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
		"recipe_id", 5, "craft_count", 1, "progress", 30,
	)}}}})
	if c := stickyCraftView(s); c == nil || !c.Paused || c.Value != 30 {
		t.Fatalf("helped cancelled craft = %+v", c)
	}
	// The cancelled row itself is not a display source after the memory clears.
	s.ClearSticky(7)
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("cancelled craft shown after clear: %+v", c)
	}
}

func TestStickyEscCancelCompletes(t *testing.T) {
	s := stickyCraftStore(t)
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")},
			"client_cancel", true, "last_action_result", enum(3),
		)},
	}}})
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "progressive_action_state", Inserts: []relay.Row{row(
		"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
		"recipe_id", 5, "craft_count", 1, "progress", 50,
	)}}}})
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("completed cancelled craft still shown: %+v", c)
	}
}

func TestStickyClearedByTargetDeletion(t *testing.T) {
	s := stickyCraftStore(t)
	pauseStickyAction(s, 7, 1)
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "progressive_action_state", Deletes: []uint64{200}}}})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("deleted craft project left sticky")
	}
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("deleted craft project still shown: %+v", c)
	}

	s = NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row("entity_id", 7, "location_x", 1, "location_z", 2, "is_walking", false)}},
		{Table: "project_site_state", Inserts: []relay.Row{row("entity_id", 700, "construction_recipe_id", 500, "progress", 10)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("700")},
		)}},
	}})
	static := &Static{Constructions: map[int]Construction{500: {Name: "Wall", Actions: 50}}}
	pauseStickyAction(s, 7, 1)
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "project_site_state", Deletes: []uint64{700}}}})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("deleted build site left sticky")
	}
	if c := BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current; c != nil {
		t.Fatalf("deleted build site still shown: %+v", c)
	}
}

func TestStickyKeptByOtherAction(t *testing.T) {
	s := stickyCraftStore(t)
	pauseStickyAction(s, 7, 1)
	// Interacting with the building again must not forget the paused work.
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row("auto_id", 1, "entity_id", 7, "action_type", enum(33), "layer", enum(0))},
	}}})
	if _, ok := s.StickyAction(7); !ok {
		t.Fatal("other action cleared sticky")
	}
	if c := stickyCraftView(s); c != nil {
		t.Fatalf("paused work shown during other action: %+v", c)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row("auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0))},
	}}})
	if c := stickyCraftView(s); c == nil || c.Value != 10 || c.Max != 50 {
		t.Fatalf("paused work after other action = %+v", c)
	}
}

func TestStickyClearedByCompletionEvent(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "building_state", Inserts: []relay.Row{row("entity_id", 900, "building_description_id", 123)}},
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
			"recipe_id", 5, "craft_count", 1, "progress", 49,
		)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")},
		)}},
	}})
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	defer h.cancel()
	h.staticMu.Lock()
	h.static = testStatic()
	h.staticState = StaticReady
	h.staticMu.Unlock()
	r := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	r.store = s
	r.synced = true
	r.onUpdate(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "progressive_action_state", Inserts: []relay.Row{row(
			"entity_id", 200, "owner_entity_id", 7, "building_entity_id", 900,
			"recipe_id", 5, "craft_count", 1, "progress", 50,
		)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(0), "layer", enum(0),
		)}},
	}})
	if _, ok := s.StickyAction(7); ok {
		t.Fatal("completion event left sticky")
	}
}
