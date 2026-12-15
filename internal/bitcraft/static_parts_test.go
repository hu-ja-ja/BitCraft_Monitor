package bitcraft

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func fillStaticParts(s *Static, at time.Time) *Static {
	s.FetchedAt = at
	s.Recipes = map[int]Recipe{1: {ID: 1, Name: "Craft"}}
	s.Items = map[int]string{1: "Item"}
	s.Cargo = map[int]string{1: "Cargo"}
	s.Buildings = map[int]string{1: "Building"}
	s.Placeables = map[int]string{1: "Placeable"}
	s.PlaceableTags = map[int]string{1: "Geode"}
	s.PlaceableTiers = map[int]int{1: 1}
	s.SpawnPlaceables = map[int]bool{1: true}
	s.PlaceableGrowth = map[int]bool{1: true}
	s.Resources = map[int]Resource{1: {Name: "Resource"}}
	s.Buffs = map[int]Buff{1: {Name: "Buff", RawName: "Buff", Category: BuffCategoryOther}}
	s.BuffOrigins = map[int][]BuffOrigin{1: {{Kind: BuffOriginFood, ID: 1}}}
	s.StatNames = map[int]string{1: "Stat"}
	for _, part := range staticParts {
		if part.Has(s) {
			s.Parts[part.Name] = at
		}
	}
	return s
}

func TestStaticPartsStaleness(t *testing.T) {
	now := time.Unix(1000, 0)
	s := fillStaticParts(newStatic(), now.Add(-time.Hour))
	if got := staleStaticParts(s, now); len(got) != 1 || got[0].Name != "construction" {
		t.Fatalf("missing parts = %+v", got)
	}

	s.Constructions = map[int]Construction{1: {Name: "Building", Actions: 1}}
	s.Terraforms = map[int]int{1: 1}
	s.Parts["construction"] = now.Add(-time.Hour)
	if got := staleStaticParts(s, now); len(got) != 0 {
		t.Fatalf("fresh parts = %+v", got)
	}

	s.Parts["recipes"] = now.Add(-staticPartMaxAge - time.Second)
	if got := staleStaticParts(s, now); len(got) != 1 || got[0].Name != "recipes" {
		t.Fatalf("stale parts = %+v", got)
	}
}

func TestStaticPartMergeKeepsOldMaps(t *testing.T) {
	base := newStatic()
	base.Items = map[int]string{1: "Old"}
	base.Cargo = map[int]string{1: "Old cargo"}
	next := cloneStatic(base)
	data := newStatic()
	data.Items = map[int]string{2: "New"}
	data.Cargo = map[int]string{2: "New cargo"}
	staticParts[0].Merge(next, data)

	if len(base.Items) != 1 || base.Items[1] != "Old" {
		t.Fatalf("base changed = %+v", base.Items)
	}
	if next.Items[2] != "New" || next.Cargo[2] != "New cargo" {
		t.Fatalf("merged = %+v / %+v", next.Items, next.Cargo)
	}
}

func TestOldCacheWithoutGrowthRefreshesPlaces(t *testing.T) {
	now := time.Unix(1000, 0)
	s := fillStaticParts(newStatic(), now)
	s.Constructions = map[int]Construction{1: {Name: "Building", Actions: 1}}
	s.Terraforms = map[int]int{1: 1}
	s.PlaceableGrowth = nil
	if got := staleStaticParts(s, now); len(got) != 1 || got[0].Name != "places" {
		t.Fatalf("stale parts = %+v", got)
	}
}

func TestOldCacheWithoutBuffCategoriesRefreshesWorld(t *testing.T) {
	now := time.Unix(1000, 0)
	s := fillStaticParts(newStatic(), now)
	s.Constructions = map[int]Construction{1: {Name: "Building", Actions: 1}}
	s.Terraforms = map[int]int{1: 1}
	s.Buffs = map[int]Buff{1: {Name: "Buff", RawName: "Buff"}}
	if got := staleStaticParts(s, now); len(got) != 1 || got[0].Name != "world" {
		t.Fatalf("stale parts = %+v", got)
	}
}

func TestOldCacheWithoutBuffRawNamesRefreshesWorld(t *testing.T) {
	now := time.Unix(1000, 0)
	s := fillStaticParts(newStatic(), now)
	s.Constructions = map[int]Construction{1: {Name: "Building", Actions: 1}}
	s.Terraforms = map[int]int{1: 1}
	s.Buffs = map[int]Buff{1: {Name: "Buff", Category: BuffCategoryOther}}
	if got := staleStaticParts(s, now); len(got) != 1 || got[0].Name != "world" {
		t.Fatalf("stale parts = %+v", got)
	}
}

func TestOldCacheWithoutBuffOriginsRefreshesOrigins(t *testing.T) {
	now := time.Unix(1000, 0)
	s := fillStaticParts(newStatic(), now)
	s.Constructions = map[int]Construction{1: {Name: "Building", Actions: 1}}
	s.Terraforms = map[int]int{1: 1}
	s.BuffOrigins = nil
	if got := staleStaticParts(s, now); len(got) != 1 || got[0].Name != "buff_origins" {
		t.Fatalf("stale parts = %+v", got)
	}
}

func TestRefreshStaticKeepsOldDataOnFailure(t *testing.T) {
	cacheDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &Hub{
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		ctx:      ctx,
		cacheDir: cacheDir,
		ports:    map[int]int{},
	}
	now := time.Now().UTC()
	base := fillStaticParts(newStatic(), now)
	base.Parts["recipes"] = now.Add(-staticPartMaxAge - time.Minute)
	if err := base.Save(filepath.Join(cacheDir, "static.json")); err != nil {
		t.Fatal(err)
	}
	h.loadStaticCache()

	var fetched []string
	h.fetchPart = func(_ context.Context, _ string, part staticPart) (*Static, error) {
		fetched = append(fetched, part.Name)
		if part.Name != "construction" {
			return nil, errors.New("relay failed")
		}
		data := newStatic()
		data.Constructions = map[int]Construction{7: {Name: "House", Actions: 5}}
		data.Terraforms = map[int]int{1: 10}
		return data, nil
	}

	usable, wait := h.refreshStaticIfNeeded()
	if usable || wait != 0 {
		t.Fatalf("usable/wait = %v/%v", usable, wait)
	}
	if len(fetched) != 2 || fetched[0] != "construction" || fetched[1] != "recipes" {
		t.Fatalf("fetched = %v", fetched)
	}
	view := h.Static()
	if len(view.Constructions) != 1 || len(view.Terraforms) != 1 {
		t.Fatalf("construction not merged: %+v", view)
	}
	if len(view.Recipes) != 1 || view.Recipes[1].Name != "Craft" {
		t.Fatalf("old recipes lost: %+v", view.Recipes)
	}

	saved, err := LoadStatic(filepath.Join(cacheDir, "static.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Constructions) != 1 || len(saved.Recipes) != 1 {
		t.Fatalf("saved static = %+v", saved)
	}
	if saved.Parts["construction"].IsZero() || !saved.Parts["recipes"].Equal(base.Parts["recipes"]) {
		t.Fatalf("saved parts = %+v", saved.Parts)
	}
	if staticAttempt(cacheDir).IsZero() {
		t.Fatal("failed attempt was not marked")
	}
}

// TestRefreshStaticAttemptMarker checks that the attempt note is written only
// after a failure completes, and cleared when every part is fetched.
func TestRefreshStaticAttemptMarker(t *testing.T) {
	cacheDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &Hub{
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		ctx:      ctx,
		cacheDir: cacheDir,
		ports:    map[int]int{},
	}
	now := time.Now().UTC()
	base := fillStaticParts(newStatic(), now)
	base.Parts["recipes"] = now.Add(-staticPartMaxAge - time.Minute)
	h.setStatic(base, StaticReady, nil)
	old := time.Now().Add(-staticAttemptGap - time.Minute)
	markStaticAttempt(cacheDir, old)

	h.fetchPart = func(_ context.Context, _ string, part staticPart) (*Static, error) {
		if got := staticAttempt(cacheDir); got.Unix() != old.Unix() {
			t.Fatalf("attempt note changed before fetch finished: %v", got)
		}
		data := newStatic()
		data.Recipes = map[int]Recipe{1: {ID: 1, Name: "Craft"}}
		return data, nil
	}
	usable, wait := h.refreshStaticIfNeeded()
	if !usable || wait != 0 {
		t.Fatalf("usable/wait = %v/%v", usable, wait)
	}
	if got := staticAttempt(cacheDir); !got.IsZero() {
		t.Fatalf("attempt note remains after success: %v", got)
	}
}

func TestLoadStaticInfersParts(t *testing.T) {
	at := time.Unix(1700, 0).UTC()
	s := newStatic()
	fillStaticParts(s, at)
	s.Parts = nil // legacy cache without part timestamps
	path := filepath.Join(t.TempDir(), "static.json")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadStatic(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Parts["items"].Equal(at) || !got.Parts["recipes"].Equal(at) {
		t.Fatalf("inferred parts = %+v", got.Parts)
	}
	if _, ok := got.Parts["construction"]; ok {
		t.Fatalf("missing construction was inferred: %+v", got.Parts)
	}
}
