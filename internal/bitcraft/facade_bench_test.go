package bitcraft

import (
	"fmt"
	"testing"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/backend"
)

type snapshotBenchBackend struct {
	backend.Backend
	snap backend.Snapshot
}

func (b *snapshotBenchBackend) Snapshot() backend.Snapshot { return b.snap }

func benchmarkBackendSnapshot(accounts int) backend.Snapshot {
	snap := backend.Snapshot{NowMicros: 1_700_000_000_000_000, Relay: backend.RelayLive, RelayPingMs: 42, Static: backend.StaticReady}
	snap.Accounts = make([]backend.AccountView, accounts)
	for i := range snap.Accounts {
		snap.Accounts[i] = backend.AccountView{
			EntityID: uint64(100 + i), Username: "Player", Region: 12, RegionName: "Dalen",
			HasData: true, Connected: true, Online: true,
			Stamina: 100, MaxStamina: 120, Satiation: 80, MaxSatiation: 100,
			Health: 90, MaxHealth: 100,
			Current:         &backend.CurrentAction{ActionType: 20, RecipeID: 309001, Name: "Weave", Value: 3, Max: 10},
			Passive:         []backend.PassiveCraft{{RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 7, City: "Akira", Region: 12, Status: 1, RemainingMs: 15_000}},
			Placeables:      []backend.Placeable{{PlaceableID: 2, Name: "Tomato", RemainingMs: 30_000}},
			Buffs:           []backend.ActiveBuff{{ID: 3, Name: "Tea", Category: "food", Family: "Teas", Beneficial: true, RemainingMs: 60_000, Stats: []backend.ActiveBuffStat{{Name: "Speed", Value: 0.1, Percent: true}}}},
			Travel:          &backend.Travel{Walking: true, EndsAtMicros: 1_700_000_005_000_000},
			Position:        &backend.Position{X: 10, Z: 20, Dimension: 1},
			IdleSinceMicros: 1_700_000_000_000_000,
		}
	}
	return snap
}

func BenchmarkHubSnapshot(b *testing.B) {
	for _, accounts := range []int{1, 8} {
		snap := benchmarkBackendSnapshot(accounts)
		h := &Hub{native: &snapshotBenchBackend{snap: snap}}
		b.Run(fmt.Sprintf("%d accounts", accounts), func(b *testing.B) {
			for b.Loop() {
				_ = h.Snapshot()
			}
		})
	}
}

func BenchmarkBuildStatic(b *testing.B) {
	cat := backend.Catalog{
		Recipes:    make([]backend.Recipe, 200),
		Items:      make([]backend.IDName, 1000),
		Buildings:  make([]backend.IDName, 300),
		Placeables: make([]backend.IDName, 500),
		Resources:  make([]backend.Resource, 200),
		Buffs:      make([]backend.Buff, 300),
	}
	for i := range cat.Recipes {
		cat.Recipes[i] = backend.Recipe{ID: i, Name: "Recipe {0}", Outputs: []backend.Stack{{ItemID: i, Quantity: 1}}}
	}
	for i := range cat.Items {
		cat.Items[i] = backend.IDName{ID: i, Name: "Item"}
	}
	for i := range cat.Buildings {
		cat.Buildings[i] = backend.IDName{ID: i, Name: "Building"}
	}
	for i := range cat.Placeables {
		cat.Placeables[i] = backend.IDName{ID: i, Name: "Placeable"}
	}
	for i := range cat.Resources {
		cat.Resources[i] = backend.Resource{ID: i, Name: "Resource", MaxHealth: 100}
	}
	for i := range cat.Buffs {
		cat.Buffs[i] = backend.Buff{ID: i, Name: "Buff", Stats: []backend.BuffStat{{Type: 1, Value: 1}}}
	}
	b.Run("catalog", func(b *testing.B) {
		for b.Loop() {
			_ = buildStatic(&cat)
		}
	})
}
