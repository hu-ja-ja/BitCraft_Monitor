package main

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func TestCardRowEqualIgnoresLiveValues(t *testing.T) {
	now := time.Now()
	base := bitcraft.AccountView{
		EntityID: 1, Username: "Alice", Region: 12, RegionName: "Dalen",
		HasData: true, Connected: true, Online: true,
		Stamina: 100, MaxStamina: 120, Satiation: 80, MaxSatiation: 100,
		Health: 90, MaxHealth: 100,
		Current: &bitcraft.CurrentAction{
			ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 1, Max: 10,
		},
		Passive: []bitcraft.PassiveCraft{{
			RecipeID: 1, Name: "Cloth", CityID: 7, City: "Akira",
			Status: bitcraft.PassiveProcessing, ETA: now.Add(time.Minute), Remaining: 59 * time.Second,
		}},
		Placeables: []bitcraft.Placeable{{PlaceableID: 2, Name: "Tomato", Remaining: 30 * time.Second}},
		Buffs: []bitcraft.ActiveBuff{{
			ID: 3, Name: "Tea", Category: bitcraft.BuffCategoryFood, Remaining: time.Minute,
		}},
		Travel:    &bitcraft.Travel{Walking: true, EndsAt: now.Add(time.Minute)},
		Position:  &bitcraft.Position{X: 1, Z: 2, Dimension: 1},
		IdleSince: now.Add(-time.Minute),
	}
	equal := func(a, b bitcraft.AccountView) bool {
		return cardRows([]bitcraft.AccountView{a})[0].Equal(cardRows([]bitcraft.AccountView{b})[0])
	}

	live := []struct {
		name   string
		change func(*bitcraft.AccountView)
	}{
		{"health", func(v *bitcraft.AccountView) { v.Health = 50 }},
		{"max health", func(v *bitcraft.AccountView) { v.MaxHealth = 120 }},
		{"stamina", func(v *bitcraft.AccountView) { v.Stamina = 50 }},
		{"max stamina", func(v *bitcraft.AccountView) { v.MaxStamina = 150 }},
		{"satiation", func(v *bitcraft.AccountView) { v.Satiation = 10 }},
		{"max satiation", func(v *bitcraft.AccountView) { v.MaxSatiation = 150 }},
		{"current value", func(v *bitcraft.AccountView) {
			v.Current = &bitcraft.CurrentAction{ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 2, Max: 10}
		}},
		{"current max", func(v *bitcraft.AccountView) {
			v.Current = &bitcraft.CurrentAction{ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 1, Max: 20}
		}},
		{"passive remaining", func(v *bitcraft.AccountView) {
			v.Passive = slices.Clone(v.Passive)
			v.Passive[0].Remaining = 10 * time.Second
		}},
		{"passive eta", func(v *bitcraft.AccountView) {
			v.Passive = slices.Clone(v.Passive)
			v.Passive[0].ETA = now
		}},
		{"placeable remaining", func(v *bitcraft.AccountView) {
			v.Placeables = slices.Clone(v.Placeables)
			v.Placeables[0].Remaining = 5 * time.Second
		}},
		{"buff remaining", func(v *bitcraft.AccountView) {
			v.Buffs = slices.Clone(v.Buffs)
			v.Buffs[0].Remaining = 5 * time.Second
		}},
		{"travel ends", func(v *bitcraft.AccountView) { v.Travel = &bitcraft.Travel{Walking: true} }},
		{"position", func(v *bitcraft.AccountView) { v.Position = nil }},
	}
	for _, tc := range live {
		t.Run(tc.name, func(t *testing.T) {
			next := base
			tc.change(&next)
			if !equal(base, next) {
				t.Fatalf("%s changed card structure", tc.name)
			}
		})
	}

	structure := []struct {
		name   string
		change func(*bitcraft.AccountView)
	}{
		{"username", func(v *bitcraft.AccountView) { v.Username = "Bob" }},
		{"online", func(v *bitcraft.AccountView) { v.Online = false }},
		{"connected", func(v *bitcraft.AccountView) { v.Connected = false }},
		{"has data", func(v *bitcraft.AccountView) { v.HasData = false }},
		{"travel walking", func(v *bitcraft.AccountView) { v.Travel = &bitcraft.Travel{Walking: false} }},
		{"idle since", func(v *bitcraft.AccountView) { v.IdleSince = now }},
		{"current action", func(v *bitcraft.AccountView) {
			v.Current = &bitcraft.CurrentAction{ActionType: bitcraft.ActionBuild, Name: "Wall", Value: 1, Max: 10}
		}},
		{"current paused", func(v *bitcraft.AccountView) {
			v.Current = &bitcraft.CurrentAction{ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 1, Max: 10, Paused: true}
		}},
		{"current absent", func(v *bitcraft.AccountView) { v.Current = nil }},
		{"passive status", func(v *bitcraft.AccountView) {
			v.Passive = slices.Clone(v.Passive)
			v.Passive[0].Status = bitcraft.PassiveComplete
		}},
		{"passive added", func(v *bitcraft.AccountView) {
			v.Passive = append(slices.Clone(v.Passive), bitcraft.PassiveCraft{RecipeID: 2, Name: "Rope", CityID: 7})
		}},
		{"placeable added", func(v *bitcraft.AccountView) {
			v.Placeables = append(slices.Clone(v.Placeables), bitcraft.Placeable{PlaceableID: 3, Name: "Berry"})
		}},
		{"buff order", func(v *bitcraft.AccountView) {
			v.Buffs = []bitcraft.ActiveBuff{
				{ID: 4, Name: "Soup", Category: bitcraft.BuffCategoryFood, Remaining: time.Minute},
				{ID: 3, Name: "Tea", Category: bitcraft.BuffCategoryFood, Remaining: time.Minute},
			}
		}},
	}
	for _, tc := range structure {
		t.Run(tc.name, func(t *testing.T) {
			next := base
			tc.change(&next)
			if equal(base, next) {
				t.Fatalf("%s did not change card structure", tc.name)
			}
		})
	}
}

func TestOverlayTimerTickKeepsCardRow(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	now := time.Now()
	base := bitcraft.AccountView{
		EntityID: 1, Username: "Alice", Region: 12, RegionName: "Dalen",
		HasData: true, Connected: true, Online: true,
		Stamina: 80, MaxStamina: 100, Health: 90, MaxHealth: 100,
		Satiation: 80, MaxSatiation: 100,
		Current: &bitcraft.CurrentAction{
			ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 1, Max: 10,
		},
		Passive: []bitcraft.PassiveCraft{{
			RecipeID: 1, Name: "Cloth", CityID: 7, City: "Akira",
			Status: bitcraft.PassiveProcessing, ETA: now.Add(15 * time.Second), Remaining: 15 * time.Second,
		}},
		Placeables: []bitcraft.Placeable{{PlaceableID: 2, Name: "Tomato", Remaining: 30 * time.Second}},
		Buffs: []bitcraft.ActiveBuff{{
			ID: 3, Name: "Tea", Category: bitcraft.BuffCategoryFood, Beneficial: true, Remaining: time.Minute,
		}},
	}
	snap := bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: now, Accounts: []bitcraft.AccountView{base}}
	a.snap = ui.NewSignalFunc(snap, nil)
	a.visible = ui.NewSignalFunc(snap.Accounts, nil)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"00:15", "00:30", "1:00", "1 / 10"} {
		if !tt.HasText(want) {
			t.Fatalf("initial card missing %q: %q", want, tt.Texts())
		}
	}
	img := tt.Image()
	satBefore := maxHorizontalColorRun(img, 255, 255, 255)
	staminaBefore := maxHorizontalColorRun(img, 242, 178, 51)
	healthBefore := maxHorizontalColorRun(img, 74, 214, 155)
	if satBefore == 0 || staminaBefore == 0 || healthBefore == 0 {
		t.Fatalf("bars not found: satiation=%d stamina=%d health=%d", satBefore, staminaBefore, healthBefore)
	}

	next := base
	next.Health = 70
	next.Stamina = 60
	next.Satiation = 30
	next.Current = &bitcraft.CurrentAction{
		ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 2, Max: 10,
	}
	next.Passive = slices.Clone(base.Passive)
	next.Passive[0].Remaining = 14 * time.Second
	next.Placeables = slices.Clone(base.Placeables)
	next.Placeables[0].Remaining = 29 * time.Second
	next.Buffs = slices.Clone(base.Buffs)
	next.Buffs[0].Remaining = 59 * time.Second
	snap.Now = now.Add(time.Second)
	snap.Accounts = []bitcraft.AccountView{next}
	made := tt.Stats().Made
	a.snap.Set(snap)
	a.visible.Set(snap.Accounts)
	tt.Frame()
	if got := tt.Stats().Made; got != made {
		t.Fatalf("timer tick rebuilt %d card nodes", got-made)
	}
	for _, want := range []string{"70 / 100", "60 / 100", "00:14", "00:29", "0:59", "2 / 10"} {
		if !tt.HasText(want) {
			t.Fatalf("updated card missing %q: %q", want, tt.Texts())
		}
	}
	img = tt.Image()
	satAfter := maxHorizontalColorRun(img, 255, 255, 255)
	staminaAfter := maxHorizontalColorRun(img, 242, 178, 51)
	healthAfter := maxHorizontalColorRun(img, 74, 214, 155)
	if satAfter == 0 || satAfter >= satBefore ||
		staminaAfter == 0 || staminaAfter >= staminaBefore ||
		healthAfter == 0 || healthAfter >= healthBefore {
		t.Fatalf("bars did not shrink: satiation %d->%d stamina %d->%d health %d->%d",
			satBefore, satAfter, staminaBefore, staminaAfter, healthBefore, healthAfter)
	}

	low := next
	low.Health = 20
	snap.Accounts = []bitcraft.AccountView{low}
	a.snap.Set(snap)
	a.visible.Set(snap.Accounts)
	tt.Frame()
	if got := maxHorizontalColorRun(tt.Image(), 255, 96, 96); got == 0 {
		t.Fatal("low health bar did not turn red")
	}

	noMax := low
	noMax.Current = &bitcraft.CurrentAction{
		ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 2, Max: 0,
	}
	snap.Accounts = []bitcraft.AccountView{noMax}
	a.snap.Set(snap)
	a.visible.Set(snap.Accounts)
	tt.Frame()
	if tt.HasText("2 / 10") {
		t.Fatalf("progress text stayed with zero max: %q", tt.Texts())
	}
	noMax.Current = &bitcraft.CurrentAction{
		ActionType: bitcraft.ActionCraft, Name: "Cloth", Value: 2, Max: 10,
	}
	snap.Accounts = []bitcraft.AccountView{noMax}
	a.snap.Set(snap)
	a.visible.Set(snap.Accounts)
	tt.Frame()
	if !tt.HasText("2 / 10") {
		t.Fatalf("progress text missing after max returned: %q", tt.Texts())
	}

	done := low
	done.Passive = slices.Clone(next.Passive)
	done.Passive[0].Status = bitcraft.PassiveComplete
	done.Passive[0].Remaining = 0
	snap.Accounts = []bitcraft.AccountView{done}
	a.snap.Set(snap)
	a.visible.Set(snap.Accounts)
	tt.Frame()
	if !tt.HasText(locales.Ready()) || tt.HasText("00:14") {
		t.Fatalf("completed passive did not update: %q", tt.Texts())
	}
}

func TestPassiveWinnerMatchesMerge(t *testing.T) {
	queued := bitcraft.PassiveCraft{
		RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 7, City: "Akira",
		Status: bitcraft.PassiveQueued,
	}
	processing := queued
	processing.Status = bitcraft.PassiveProcessing
	processing.Remaining = 15 * time.Second
	expired := processing
	expired.Remaining = 0
	for _, tc := range []struct {
		name     string
		crafts   []bitcraft.PassiveCraft
		fallback bitcraft.PassiveCraft
	}{
		{"processing wins", []bitcraft.PassiveCraft{queued, processing}, queued},
		{"expired falls to queued", []bitcraft.PassiveCraft{queued, expired}, processing},
		{"reverse order", []bitcraft.PassiveCraft{processing, queued}, queued},
		{"missing keeps fallback", nil, processing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := passiveWinner(tc.crafts, 7, 1, tc.fallback)
			want := tc.fallback
			if merged := mergePassiveCrafts(tc.crafts); len(merged) > 0 {
				want = merged[0]
			}
			if got.Status != want.Status || got.Remaining != want.Remaining {
				t.Fatalf("winner = status %d remaining %v, want status %d remaining %v",
					got.Status, got.Remaining, want.Status, want.Remaining)
			}
		})
	}
}

func TestOverlayPassiveWinnerSwitchKeepsCardRow(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newOverlayTestApp(t)
	now := time.Now()
	queued := bitcraft.PassiveCraft{
		RecipeID: 1, Name: "Cloth", Building: "Loom", CityID: 7, City: "Akira",
		Status: bitcraft.PassiveQueued,
	}
	processing := queued
	processing.Status = bitcraft.PassiveProcessing
	processing.ETA = now.Add(15 * time.Second)
	processing.Remaining = 15 * time.Second
	base := bitcraft.AccountView{
		EntityID: 1, Username: "Alice", HasData: true, Online: true, Connected: true,
		Passive: []bitcraft.PassiveCraft{queued, processing},
	}
	snap := bitcraft.Snapshot{Static: int(bitcraft.StaticReady), Now: now, Accounts: []bitcraft.AccountView{base}}
	a.snap = ui.NewSignalFunc(snap, nil)
	a.visible = ui.NewSignalFunc(snap.Accounts, nil)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 500)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("00:15") {
		t.Fatalf("processing craft missing timer: %q", tt.Texts())
	}

	next := base
	next.Passive = slices.Clone(base.Passive)
	next.Passive[1].Remaining = 0
	snap.Accounts = []bitcraft.AccountView{next}
	made := tt.Stats().Made
	a.snap.Set(snap)
	a.visible.Set(snap.Accounts)
	tt.Frame()
	if got := tt.Stats().Made; got != made {
		t.Fatalf("winner switch rebuilt %d card nodes", got-made)
	}
	if !tt.HasText(locales.Queued()) || tt.HasText("00:15") {
		t.Fatalf("expired craft did not fall back to queued: %q", tt.Texts())
	}
}

func maxHorizontalColorRun(img *image.RGBA, r, g, b uint8) int {
	maxRun := 0
	for y := 0; y < img.Rect.Dy(); y++ {
		run := 0
		for x := 0; x < img.Rect.Dx(); x++ {
			c := img.RGBAAt(x, y)
			if c.R == r && c.G == g && c.B == b && c.A == 255 {
				run++
				if run > maxRun {
					maxRun = run
				}
			} else {
				run = 0
			}
		}
	}
	return maxRun
}
