package bitcraft

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func fetchFixture(h *Hub, f Fetch) *Region {
	h.fetch.Store(&f)
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "passive_craft_state", Inserts: []relay.Row{
			row("entity_id", 1, "owner_entity_id", 7, "building_entity_id", 700),
		}},
		{Table: "placeable_state", Inserts: []relay.Row{
			row("entity_id", 11, "owner_entity_id", 7, "placeable_id", 10),
		}},
		{Table: "player_action_state", Inserts: []relay.Row{
			row("auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("701")}),
			row("auto_id", 2, "entity_id", 7, "action_type", enum(ActionExtract), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("702")}),
			row("auto_id", 3, "entity_id", 7, "action_type", enum(ActionAttack), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("703")}),
			row("auto_id", 4, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("704")}),
		}},
		{Table: "placeable_growth_timer", Inserts: []relay.Row{
			row("scheduled_id", 1, "entity_id", 11),
		}},
	}})
	acc := []Account{{EntityID: 7, Region: 14}}
	r := newRegion(h, 14, 3014, acc, map[uint64]bool{7: true})
	r.store = s
	return r
}

func TestRegionQueriesAllOffKeepOnlyAlwaysNeededTables(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Region: 14}})
	r := fetchFixture(h, Fetch{})
	q := strings.Join(r.queries(), "\n")

	for _, always := range []string{
		"player_state", "stamina_state", "mobile_entity_state", "character_stats_state",
		"player_action_state", "mounting_state", "active_buff_state", "craft_event",
	} {
		if !strings.Contains(q, "FROM "+always+" ") {
			t.Errorf("always-needed table %s missing: %s", always, q)
		}
	}
	for _, optional := range []string{
		"health_state", "satiation_state", "passive_craft_state", "placeable_state", "placeable_growth_timer",
		"building_state", "progressive_action_state", "project_site_state",
		"terraform_progress_state", "resource_health_state", "resource_state",
	} {
		if strings.Contains(q, "FROM "+optional+" ") {
			t.Errorf("disabled table %s still queried: %s", optional, q)
		}
	}
}

func TestRegionQueriesFollowEachFetchGroup(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Region: 14}})

	r := fetchFixture(h, Fetch{Health: true})
	q := strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "FROM health_state ") {
		t.Fatalf("health enabled but missing: %s", q)
	}
	if strings.Contains(q, "FROM passive_craft_state ") {
		t.Fatalf("other groups enabled: %s", q)
	}

	r = fetchFixture(h, Fetch{Satiation: true})
	q = strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "FROM satiation_state ") {
		t.Fatalf("satiation enabled but missing: %s", q)
	}
	if strings.Contains(q, "FROM health_state ") || strings.Contains(q, "FROM passive_craft_state ") {
		t.Fatalf("other groups enabled: %s", q)
	}

	r = fetchFixture(h, Fetch{Passive: true})
	q = strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "FROM passive_craft_state ") || !strings.Contains(q, "FROM building_state WHERE entity_id = 700") {
		t.Fatalf("passive query missing: %s", q)
	}
	if strings.Contains(q, "FROM progressive_action_state ") || strings.Contains(q, "FROM placeable_state ") {
		t.Fatalf("current or placeables enabled: %s", q)
	}
	if got := r.buildingIDs(); len(got) != 1 || got[0] != 700 {
		t.Fatalf("passive-only building ids = %v, want [700]", got)
	}

	r = fetchFixture(h, Fetch{Current: true})
	q = strings.Join(r.queries(), "\n")
	for _, want := range []string{
		"FROM building_state WHERE entity_id = 704",
		"FROM progressive_action_state WHERE building_entity_id = 704",
		"FROM project_site_state WHERE entity_id = 701",
		"FROM resource_health_state WHERE entity_id = 702",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("current query missing %q: %s", want, q)
		}
	}
	if strings.Contains(q, "FROM enemy_state ") {
		t.Errorf("attack target still queried: %s", q)
	}
	if strings.Contains(q, "FROM passive_craft_state ") || strings.Contains(q, "FROM placeable_state ") {
		t.Fatalf("passive or placeables enabled: %s", q)
	}
	if got := r.buildingIDs(); len(got) != 1 || got[0] != 704 {
		t.Fatalf("current-only building ids = %v, want [704]", got)
	}

	r = fetchFixture(h, Fetch{Placeables: true})
	q = strings.Join(r.queries(), "\n")
	if !strings.Contains(q, "FROM placeable_state ") || !strings.Contains(q, "FROM placeable_growth_timer WHERE entity_id = 11") {
		t.Fatalf("placeable query missing: %s", q)
	}
	if strings.Contains(q, "FROM passive_craft_state ") || strings.Contains(q, "FROM building_state ") {
		t.Fatalf("passive enabled: %s", q)
	}
}

func TestDerivedIDsFollowFetch(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Region: 14}})
	r := fetchFixture(h, Fetch{})
	r.mu.Lock()
	r.refreshDerivedLocked()
	r.mu.Unlock()
	if len(r.buildings)+len(r.placeables)+len(r.resources)+len(r.sites)+len(r.terraforms) != 0 {
		t.Fatalf("derived ids with fetch off = %+v", r)
	}

	r = fetchFixture(h, Fetch{Current: true})
	r.mu.Lock()
	r.refreshDerivedLocked()
	r.mu.Unlock()
	if len(r.buildings) != 1 || r.buildings[0] != 704 || len(r.placeables) != 0 || len(r.resources) != 1 {
		t.Fatalf("derived ids with current only = %+v", r)
	}
}

func TestSyncRegionsSkipsAssetsWhenBothHidden(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	defer h.cancel()
	f := Fetch{Health: true, Current: true}
	h.fetch.Store(&f)
	h.regions[14] = newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})
	h.regions[12] = newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})

	h.syncRegions()

	if _, ok := h.regions[12]; ok {
		t.Fatal("asset region kept connected with passive and placeables hidden")
	}
	if len(h.accounts[0].AssetRegions) != 1 || h.accounts[0].AssetRegions[0] != 12 {
		t.Fatalf("asset regions = %v, want 12 kept for resume", h.accounts[0].AssetRegions)
	}
}

func TestAccountMoveKeepsOldRegionWhileAssetsHidden(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14}})
	defer h.cancel()
	f := Fetch{Health: true, Current: true}
	h.fetch.Store(&f)
	reg14 := newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})
	reg14.synced = true
	h.regions[14] = reg14

	if !h.applyAccountRegion(7, 12, true) {
		t.Fatal("region change was not applied")
	}
	if len(h.accounts[0].AssetRegions) != 1 || h.accounts[0].AssetRegions[0] != 14 {
		t.Fatalf("asset regions = %v, want old region 14 kept", h.accounts[0].AssetRegions)
	}
}

func TestSetFetchSchedulesReloadForExistingRegion(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Region: 14}})
	defer h.cancel()
	reg := newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})
	defer reg.cancel()
	h.regions[14] = reg

	h.SetFetch(Fetch{Health: true, Current: true})
	if !reg.reloadPending() {
		t.Fatal("existing region did not schedule a reload after fetch changed")
	}
}

func TestPruneAssetRegionsHeldWhileOneGroupHidden(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	defer h.cancel()
	f := Fetch{Health: true, Current: true, Passive: true}
	h.fetch.Store(&f)
	reg12 := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	reg12.synced = true
	h.regions[12] = reg12
	h.regions[14] = newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})

	h.pruneAssetRegions(12, reg12.store)
	if len(h.accounts[0].AssetRegions) != 1 {
		t.Fatalf("asset regions = %v, want kept while placeables hidden", h.accounts[0].AssetRegions)
	}
}
