package bitcraft

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func testHub(accounts []Account) *Hub {
	ctx, cancel := context.WithCancel(context.Background())
	h := &Hub{
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		ctx:            ctx,
		cancel:         cancel,
		accounts:       accounts,
		regions:        map[int]*Region{},
		names:          map[int]string{},
		ports:          map[int]int{},
		globalRegionAt: map[uint64]time.Time{},
	}
	h.global = &globalTracker{hub: h, identities: map[uint64]string{}}
	return h
}

func TestIdentityString(t *testing.T) {
	raw := strings.Repeat("Ab", 32)
	got, ok := identityString(map[string]any{"__identity__": "0x" + raw})
	if !ok {
		t.Fatal("object identity rejected")
	}
	if got != "0x"+strings.ToLower(raw) {
		t.Fatalf("identity = %q", got)
	}
	got, ok = identityString([]any{"0x" + raw})
	if !ok || got != "0x"+strings.ToLower(raw) {
		t.Fatalf("array identity = %q, ok=%v", got, ok)
	}
	if _, ok := identityString([]any{}); ok {
		t.Fatal("empty array identity accepted")
	}
	if _, ok := identityString("0x1234"); ok {
		t.Fatal("short identity accepted")
	}
	if _, ok := identityString(42); ok {
		t.Fatal("numeric identity accepted")
	}
}

func TestGlobalQueries(t *testing.T) {
	ident := "0x" + strings.Repeat("c2", 32)
	g := &globalTracker{ids: []uint64{42}, identities: map[uint64]string{42: ident}}
	q := g.queries()
	if len(q) != 3 {
		t.Fatalf("queries = %v", q)
	}
	if q[0] != "SELECT * FROM translation_corrections" {
		t.Fatalf("corrections query = %q", q[0])
	}
	if !strings.Contains(q[1], "FROM user_state WHERE entity_id = 42") {
		t.Fatalf("user_state query = %q", q[1])
	}
	if !strings.Contains(q[2], "FROM user_region_state WHERE identity = "+ident) {
		t.Fatalf("user_region_state query = %q", q[2])
	}

	empty := &globalTracker{identities: map[uint64]string{}}
	if q := empty.queries(); len(q) != 1 || q[0] != "SELECT * FROM translation_corrections" {
		t.Fatalf("empty queries = %v", q)
	}
}

func TestGlobalTranslationCorrectionsSnapshotAndUpdates(t *testing.T) {
	h := testHub(nil)
	h.textLocale = "jp"
	h.textBase = &gameText{
		locale:   "jp",
		bySource: map[string]string{"Lost Construction Power": "建築パワー喪失"},
		sourceAt: map[int]string{23633: "Lost Construction Power"},
	}
	row := func(id, translation string) relay.Row {
		return relay.Row{
			"id":           json.Number(id),
			"string_index": json.Number("23633"),
			"lang":         "jp",
			"translation":  translation,
		}
	}

	h.global.handleSnapshot(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "translation_corrections",
		Inserts: []relay.Row{row("1", "失われし建築パワー")},
	}}})
	if got := h.text["Lost Construction Power"]; got != "失われし建築パワー" {
		t.Fatalf("snapshot translation = %q", got)
	}

	// A live update arrives as a delete and insert of the same row id.
	h.global.handle(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "translation_corrections",
		Deletes: []uint64{1},
		Inserts: []relay.Row{row("1", "新しい建築パワー")},
	}}})
	if got := h.text["Lost Construction Power"]; got != "新しい建築パワー" {
		t.Fatalf("updated translation = %q", got)
	}

	// A delete removes the override and returns to the CSV translation.
	h.global.handle(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "translation_corrections",
		Deletes: []uint64{1},
	}}})
	if got := h.text["Lost Construction Power"]; got != "建築パワー喪失" {
		t.Fatalf("deleted translation = %q", got)
	}

	// A new snapshot replaces rows that vanished while disconnected.
	h.global.handle(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "translation_corrections",
		Inserts: []relay.Row{row("2", "一時的")},
	}}})
	h.global.handleSnapshot(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "translation_corrections",
		Inserts: []relay.Row{row("3", "置き換え")},
	}}})
	if got := h.text["Lost Construction Power"]; got != "置き換え" {
		t.Fatalf("replaced translation = %q", got)
	}
}

func TestGlobalHandleMovesAccountAndKeepsAssetRegion(t *testing.T) {
	ident := "0x" + strings.Repeat("c2", 32)
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	h.global.setAccounts([]uint64{7})
	acc12 := Account{EntityID: 7, Username: "X", Region: 12}
	acc14 := Account{EntityID: 7, Username: "X", Region: 14}
	h.regions[12] = newRegion(h, 12, 3012, []Account{acc12}, map[uint64]bool{7: true})
	h.regions[14] = newRegion(h, 14, 3014, []Account{acc14}, map[uint64]bool{7: true})

	h.global.handle(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "user_state", Inserts: []relay.Row{{
			"identity":  map[string]any{"__identity__": ident},
			"entity_id": json.Number("7"),
		}}},
		{Table: "user_region_state", Inserts: []relay.Row{{
			"identity":  map[string]any{"__identity__": ident},
			"region_id": json.Number("14"),
		}}},
	}})

	acc := h.accounts[0]
	if acc.Region != 14 {
		t.Fatalf("region = %d, want 14", acc.Region)
	}
	// The old region had no snapshot yet, so it stays as an asset region
	// until its store can prove there is nothing to watch.
	found := false
	for _, r := range acc.AssetRegions {
		if r == 12 {
			found = true
		}
	}
	if !found {
		t.Fatalf("asset regions = %v, want 12 kept", acc.AssetRegions)
	}
	if h.regions[12] == nil || h.regions[14] == nil {
		t.Fatalf("regions = %v", h.regions)
	}
	if h.regions[12].liveIDs == nil || h.regions[12].liveIDs[7] {
		t.Fatalf("old region live = %v, want asset-only", h.regions[12].liveIDs)
	}
	if !h.regions[14].liveIDs[7] {
		t.Fatal("new region account not live")
	}
}

// A live transfer arrives as a transaction insert, where Identity is a
// one-element hex array rather than the snapshot's __identity__ object.
func TestGlobalHandleTransactionIdentityMovesAccount(t *testing.T) {
	ident := "0x" + strings.Repeat("c2", 32)
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	h.global.setAccounts([]uint64{7})
	h.global.identities[7] = ident
	h.regions[12] = newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	h.regions[7] = newRegion(h, 7, 3007, []Account{{EntityID: 7, Region: 7}}, map[uint64]bool{7: true})

	h.global.handle(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "user_region_state",
		Inserts: []relay.Row{{
			"identity":  []any{ident},
			"region_id": json.Number("7"),
		}},
	}}})

	if h.accounts[0].Region != 7 {
		t.Fatalf("region = %d, want 7", h.accounts[0].Region)
	}
	if h.regions[12] == nil || h.regions[7] == nil {
		t.Fatalf("regions = %v", h.regions)
	}
}

func TestProfileRegionDoesNotOverrideRecentGlobal(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14}})
	h.globalLive.Store(true)
	h.globalRegionAt[7] = time.Now()
	if h.applyAccountRegion(7, 12, false) {
		t.Fatal("stale profile region applied")
	}
	if h.accounts[0].Region != 14 {
		t.Fatalf("region = %d, want 14", h.accounts[0].Region)
	}
	if !h.applyAccountRegion(7, 12, true) {
		t.Fatal("global region not applied")
	}
	if h.accounts[0].Region != 12 {
		t.Fatalf("region = %d, want 12", h.accounts[0].Region)
	}
}

func TestPruneAssetRegions(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	acc14 := Account{EntityID: 7, Username: "X", Region: 14}
	reg12 := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	reg12.synced = true
	h.regions[12] = reg12
	h.regions[14] = newRegion(h, 14, 3014, []Account{acc14}, map[uint64]bool{7: true})

	h.pruneAssetRegions(12, reg12.store)

	if len(h.accounts[0].AssetRegions) != 0 {
		t.Fatalf("asset regions = %v, want empty", h.accounts[0].AssetRegions)
	}
	if _, ok := h.regions[12]; ok {
		t.Fatal("empty asset region still connected")
	}
}

func TestHasActiveAssets(t *testing.T) {
	assetStore := func(tables []relay.TableUpdate) *Store {
		t.Helper()
		s := NewStore()
		s.Replace(relay.Batch{Tables: tables})
		return s
	}
	passive := assetStore([]relay.TableUpdate{{Table: "passive_craft_state", Inserts: []relay.Row{{
		"entity_id": uint64(55), "owner_entity_id": uint64(7),
	}}}})
	if !hasActiveAssets(passive, 7) {
		t.Fatal("passive craft row not seen as asset")
	}
	if hasActiveAssets(passive, 8) {
		t.Fatal("other player's passive craft seen as asset")
	}

	placeable := func(withTimer bool) *Store {
		tables := []relay.TableUpdate{{Table: "placeable_state", Inserts: []relay.Row{{
			"entity_id": uint64(99), "owner_entity_id": uint64(7),
		}}}}
		if withTimer {
			tables = append(tables, relay.TableUpdate{Table: "placeable_growth_timer", Inserts: []relay.Row{{
				"scheduled_id": uint64(1), "entity_id": uint64(99),
			}}})
		}
		return assetStore(tables)
	}
	if !hasActiveAssets(placeable(true), 7) {
		t.Fatal("growing placeable not seen as asset")
	}
	if hasActiveAssets(placeable(false), 7) {
		t.Fatal("placeable without timer seen as asset")
	}
}

func TestRegionQueriesSplitLiveAndAssets(t *testing.T) {
	r := &Region{
		accounts: []Account{{EntityID: 1, Region: 14}, {EntityID: 2, Region: 12}},
		liveIDs:  map[uint64]bool{1: true},
		store:    NewStore(),
	}
	lines := map[string]string{}
	for _, q := range r.queries() {
		for _, table := range []string{"player_state", "passive_craft_state", "placeable_state", "stamina_state"} {
			if strings.Contains(q, "FROM "+table+" ") {
				lines[table] = q
			}
		}
	}
	if lines["player_state"] != "SELECT * FROM player_state WHERE entity_id = 1" {
		t.Fatalf("player_state query = %q", lines["player_state"])
	}
	if lines["stamina_state"] != "SELECT * FROM stamina_state WHERE entity_id = 1" {
		t.Fatalf("stamina_state query = %q", lines["stamina_state"])
	}
	if !strings.Contains(lines["passive_craft_state"], "owner_entity_id = 1 OR owner_entity_id = 2") {
		t.Fatalf("passive query = %q", lines["passive_craft_state"])
	}
	if !strings.Contains(lines["placeable_state"], "owner_entity_id = 1 OR owner_entity_id = 2") {
		t.Fatalf("placeable query = %q", lines["placeable_state"])
	}
}

func TestBuildAccountViewMergesAssetStore(t *testing.T) {
	primary := NewStore()
	primary.Replace(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_state", Inserts: []relay.Row{{
		"entity_id": uint64(7), "signed_in": true,
	}}}}})
	assets := NewStore()
	micros := uint64(time.Now().Add(time.Hour).UnixMicro())
	assets.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "passive_craft_state", Inserts: []relay.Row{{
			"entity_id": uint64(55), "owner_entity_id": uint64(7), "recipe_id": 1, "status": 0,
		}}},
		{Table: "placeable_state", Inserts: []relay.Row{{
			"entity_id": uint64(99), "owner_entity_id": uint64(7), "placeable_id": 5,
		}}},
		{Table: "placeable_growth_timer", Inserts: []relay.Row{{
			"scheduled_id": uint64(1), "entity_id": uint64(99),
			"scheduled_at": []any{1, map[string]any{"__timestamp_micros_since_unix_epoch__": micros}},
		}}},
	}})

	v := BuildAccountView(Account{EntityID: 7, Region: 14, AssetRegions: []int{12}}, primary, &Static{}, "", time.Now(), assets)
	if !v.Online {
		t.Fatal("primary store not used for online state")
	}
	if len(v.Passive) != 1 {
		t.Fatalf("passive = %v, want 1 from asset store", v.Passive)
	}
	if len(v.Placeables) != 1 || v.Placeables[0].Remaining <= 0 {
		t.Fatalf("placeables = %v, want 1 growing from asset store", v.Placeables)
	}
}

// A restart subscribes to the asset region before its placeable timers are
// known, so the first snapshot has placeables but no timers. Pruning then
// would drop the region before the timer snapshot arrives.
func TestAssetRegionSurvivesSnapshotBeforeTimers(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	defer h.cancel()
	reg12 := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	h.regions[12] = reg12
	h.regions[14] = newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})

	placeable := relay.TableUpdate{Table: "placeable_state", Inserts: []relay.Row{{
		"entity_id": uint64(99), "owner_entity_id": uint64(7), "placeable_id": 5,
	}}}
	reg12.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{placeable}})
	if len(h.accounts[0].AssetRegions) != 1 {
		t.Fatalf("asset regions = %v, want 12 kept until timers arrive", h.accounts[0].AssetRegions)
	}

	micros := uint64(time.Now().Add(time.Hour).UnixMicro())
	timer := relay.TableUpdate{Table: "placeable_growth_timer", Inserts: []relay.Row{{
		"scheduled_id": uint64(1), "entity_id": uint64(99),
		"scheduled_at": []any{1, map[string]any{"__timestamp_micros_since_unix_epoch__": micros}},
	}}}
	// The reload that asks for the timers has now been sent.
	reg12.reloadMu.Lock()
	reg12.reloading = false
	reg12.reloadMu.Unlock()
	reg12.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{placeable, timer}})
	if len(h.accounts[0].AssetRegions) != 1 {
		t.Fatalf("asset regions = %v, want 12 kept with timer", h.accounts[0].AssetRegions)
	}

	// Once the timer row goes, the region has nothing left to watch.
	reg12.onUpdate(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "placeable_growth_timer", Deletes: []uint64{1}},
	}})
	if len(h.accounts[0].AssetRegions) != 0 {
		t.Fatalf("asset regions = %v, want empty after timer gone", h.accounts[0].AssetRegions)
	}
}

// A transfer deletes user_state on the way out; the identity must survive
// that delete so the following region update still matches the player.
func TestGlobalDeleteKeepsIdentity(t *testing.T) {
	ident := "0x" + strings.Repeat("c2", 32)
	g := &globalTracker{ids: []uint64{7}, identities: map[uint64]string{7: ident}}
	g.handle(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "user_state", Deletes: []uint64{7}},
	}})
	if g.identities[7] != ident {
		t.Fatalf("identities = %v, want %s kept", g.identities, ident)
	}
}

// A disconnected asset region must show in the overall relay state even
// when the current region is live.
func TestSnapshotRelayReconnectingWhenAssetRegionDown(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	reg14 := newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})
	reg14.live = true
	h.regions[14] = reg14
	h.regions[12] = newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})

	snap := h.Snapshot()
	if snap.Relay != relay.StateReconnecting {
		t.Fatalf("relay state = %d, want reconnecting", snap.Relay)
	}
	if !snap.Accounts[0].Connected {
		t.Fatal("current region is live, account should stay connected")
	}
}

// A live asset region must not make a disconnected current region look live.
func TestSnapshotRelayReconnectingWhenCurrentRegionDown(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	h.regions[14] = newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})
	reg12 := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	reg12.live = true
	h.regions[12] = reg12

	snap := h.Snapshot()
	if snap.Relay != relay.StateReconnecting {
		t.Fatalf("relay state = %d, want reconnecting", snap.Relay)
	}
	if snap.Accounts[0].Connected {
		t.Fatal("current region is down, account must not be connected")
	}
}

// While the resubscribe for placeable timers is still pending, an update
// that leaves the placeable ids unchanged must not prune the asset region.
func TestAssetRegionNotPrunedWhileReloadPending(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 14, AssetRegions: []int{12}}})
	defer h.cancel()
	reg12 := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	h.regions[12] = reg12
	h.regions[14] = newRegion(h, 14, 3014, []Account{{EntityID: 7, Region: 14}}, map[uint64]bool{7: true})

	placeable := func(direction string) relay.TableUpdate {
		return relay.TableUpdate{Table: "placeable_state", Inserts: []relay.Row{{
			"entity_id": uint64(99), "owner_entity_id": uint64(7),
			"placeable_id": 5, "direction_index": direction,
		}}}
	}
	reg12.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{placeable("0")}})
	if !reg12.reloadPending() {
		t.Fatal("expected a reload to be pending after the first snapshot")
	}
	reg12.onUpdate(relay.Batch{Tables: []relay.TableUpdate{placeable("1")}})
	if len(h.accounts[0].AssetRegions) != 1 {
		t.Fatalf("asset regions = %v, want 12 kept while reload is pending", h.accounts[0].AssetRegions)
	}
}
