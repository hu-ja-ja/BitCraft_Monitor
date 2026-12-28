package bitcraft

import (
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/backend"
)

func TestBuildStaticFromCatalog(t *testing.T) {
	cat := backend.Catalog{
		Recipes: []backend.Recipe{{
			ID:      309001,
			Name:    "Weave {0}",
			Actions: 10,
			Outputs: []backend.Stack{{ItemID: 5, Quantity: 1}},
		}},
		Items:            []backend.IDName{{ID: 5, Name: "Rough Cloth"}},
		BuffGroupNames:   []backend.StringName{{Key: "buff:food:tea", Name: "お茶"}},
		SpawnGroupLabels: []backend.StringName{{Key: "Geode", Name: "宝石の洞窟"}},
		PlaceableFinal:   []int{10},
		PlaceableCare:    []backend.IDInt{{ID: 11, Value: 1}},
	}
	st := buildStatic(&cat)
	if got := st.RecipeName(309001); got != "Weave Rough Cloth" {
		t.Fatalf("recipe name = %q", got)
	}
	if st.BuffGroupNames["buff:food:tea"] != "お茶" {
		t.Fatalf("buff group names = %v", st.BuffGroupNames)
	}
	if st.SpawnGroupLabels["Geode"] != "宝石の洞窟" {
		t.Fatalf("spawn group labels = %v", st.SpawnGroupLabels)
	}
	if st.SpawnGroupName("Geode") != "宝石の洞窟" {
		t.Fatalf("spawn group name = %q", st.SpawnGroupName("Geode"))
	}
	if !st.PlaceableFinal[10] || st.PlaceableCare[11] != 1 {
		t.Fatalf("placeable final = %v, care = %v", st.PlaceableFinal, st.PlaceableCare)
	}
}

func TestAccountViewEqual(t *testing.T) {
	now := time.UnixMicro(5_000_000)
	base := AccountView{
		EntityID: 7, Username: "Alice", Region: 12, WindowKey: "w", RegionName: "Dalen",
		HasData: true, Connected: true, Online: true,
		Stamina: 1, MaxStamina: 2, Satiation: 3, MaxSatiation: 4, Health: 5, MaxHealth: 6,
		Current:    &CurrentAction{ActionType: 20, RecipeID: 3, Name: "Weave", Value: 2, Max: 4},
		Passive:    []PassiveCraft{{RecipeID: 1, Name: "Cloth", CityID: 7, Status: 1, ETA: now, Remaining: 2}},
		Placeables: []Placeable{{PlaceableID: 2, Name: "Tomato", Remaining: 3}},
		Buffs:      []ActiveBuff{{ID: 4, Name: "Tea", Category: BuffCategoryFood, Icon: '☕', Remaining: 5, Stats: []ActiveBuffStat{{Name: "Speed", Value: 0.1, Percent: true}}}},
		Travel:     &Travel{Walking: true, EndsAt: now},
		Position:   &Position{X: 1, Z: 2, Dimension: 3},
		IdleSince:  now,
	}
	same := base
	if !base.Equal(same) {
		t.Fatal("same view not equal")
	}
	changed := base
	changed.Buffs = []ActiveBuff{base.Buffs[0]}
	changed.Buffs[0].Stats = []ActiveBuffStat{{Name: "Speed", Value: 0.2, Percent: true}}
	if base.Equal(changed) {
		t.Fatal("changed buff stat reported equal")
	}
	changed = base
	changed.Position = &Position{X: 1, Z: 9, Dimension: 3}
	if base.Equal(changed) {
		t.Fatal("changed position reported equal")
	}
	changed = base
	changed.IdleSince = now.Add(time.Second)
	if base.Equal(changed) {
		t.Fatal("changed idle time reported equal")
	}
}

func TestStaticFilterListsCached(t *testing.T) {
	st := &Static{
		cache:           &staticCache{},
		Placeables:      map[int]string{1: "Tomato"},
		PlaceableTags:   map[int]string{1: "Farmed Crop"},
		PlaceableTiers:  map[int]int{1: 1},
		PlaceableFinal:  map[int]bool{1: true},
		SpawnPlaceables: map[int]bool{1: true},
		Buffs:           map[int]Buff{1: {Name: "Hot Tea", Category: BuffCategoryFood, Beneficial: true}},
	}
	for name, get := range map[string]func() int{
		"placeables": func() int { return len(st.PlaceableItems()) },
		"spawns":     func() int { return len(st.SpawnItems()) },
		"buffs":      func() int { return len(st.BuffItems()) },
	} {
		if get() == 0 {
			t.Fatalf("%s: empty fixture", name)
		}
	}
	if len(st.PlaceableItems()) == 0 || &st.PlaceableItems()[0] != &st.PlaceableItems()[0] {
		t.Fatal("placeable items not cached")
	}
	if len(st.SpawnItems()) == 0 || &st.SpawnItems()[0] != &st.SpawnItems()[0] {
		t.Fatal("spawn items not cached")
	}
	if len(st.BuffItems()) == 0 || &st.BuffItems()[0] != &st.BuffItems()[0] {
		t.Fatal("buff items not cached")
	}
}

func TestFromBackendViewTimesAndBuffs(t *testing.T) {
	raw := backend.AccountView{
		EntityID:        7,
		Username:        "Alice",
		Region:          18,
		Connected:       true,
		HasData:         true,
		Online:          true,
		Current:         &backend.CurrentAction{ActionType: 20, RecipeID: 3, Name: "Weave", Value: 2, Max: 4},
		Passive:         []backend.PassiveCraft{{RecipeID: 9, CityID: 77, City: "Akira", Region: 12, EtaMicros: 5_000_000, RemainingMs: 1500}},
		Placeables:      []backend.Placeable{{PlaceableID: 4, RemainingMs: 2000}},
		Buffs:           []backend.ActiveBuff{{ID: 42, Name: "Tea", Category: "food", Icon: 0x16, Beneficial: true, RemainingMs: 3000, Stats: []backend.ActiveBuffStat{{Name: "Speed", Value: 0.2, Percent: true}}}},
		Travel:          &backend.Travel{Walking: true, EndsAtMicros: 7_000_000},
		Position:        &backend.Position{X: 12.5, Z: 34.5, Dimension: 2},
		IdleSinceMicros: 6_000_000,
	}
	v := fromBackendView(raw)
	if v.Region != 18 || v.Current == nil || v.Current.RecipeID != 3 {
		t.Fatalf("view = %+v", v)
	}
	if !v.Passive[0].ETA.Equal(time.UnixMicro(5_000_000)) || v.Passive[0].Remaining != 1500*time.Millisecond ||
		v.Passive[0].CityID != 77 || v.Passive[0].City != "Akira" || v.Passive[0].Region != 12 {
		t.Fatalf("passive = %+v", v.Passive[0])
	}
	if v.Travel == nil || !v.Travel.Walking || !v.Travel.EndsAt.Equal(time.UnixMicro(7_000_000)) {
		t.Fatalf("travel = %+v", v.Travel)
	}
	if v.Position == nil || v.Position.X != 12.5 || v.Position.Z != 34.5 || v.Position.Dimension != 2 {
		t.Fatalf("position = %+v", v.Position)
	}
	if !v.IdleSince.Equal(time.UnixMicro(6_000_000)) {
		t.Fatalf("idle = %v", v.IdleSince)
	}
	if len(v.Buffs) != 1 || v.Buffs[0].Category != BuffCategoryFood || v.Buffs[0].Icon != 0x16 {
		t.Fatalf("buffs = %+v", v.Buffs)
	}
	if v.Buffs[0].Remaining != 3*time.Second || len(v.Buffs[0].Stats) != 1 || !v.Buffs[0].Stats[0].Percent {
		t.Fatalf("buff details = %+v", v.Buffs[0])
	}
}
