package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func benchmarkViews(n int) []bitcraft.AccountView {
	now := time.Now()
	views := make([]bitcraft.AccountView, n)
	for i := range views {
		views[i] = bitcraft.AccountView{
			EntityID: uint64(100 + i), Username: "Player", Region: 12, RegionName: "Dalen",
			HasData: true, Connected: true, Online: i%2 == 0,
			Stamina: 100, MaxStamina: 120, Satiation: 80, MaxSatiation: 100, Health: 90, MaxHealth: 100,
			Current:   &bitcraft.CurrentAction{ActionType: 20, RecipeID: 1, Name: "Weave", Value: 3, Max: 10},
			Passive:   []bitcraft.PassiveCraft{{RecipeID: 1, Name: "Cloth", CityID: 7, City: "Akira", Remaining: 15 * time.Second}},
			Buffs:     []bitcraft.ActiveBuff{{ID: 3, Name: "Tea", Category: bitcraft.BuffCategoryFood, Remaining: time.Minute}},
			Travel:    &bitcraft.Travel{Walking: i == 0, EndsAt: now.Add(time.Second)},
			Position:  &bitcraft.Position{X: 10, Z: 20, Dimension: 1},
			IdleSince: now.Add(-time.Minute),
		}
	}
	return views
}

func BenchmarkVisibleAccounts(b *testing.B) {
	views := benchmarkViews(8)
	detached := []uint64{102}
	b.Run("all", func(b *testing.B) {
		for b.Loop() {
			_ = visibleAccounts(views, false, nil)
		}
	})
	b.Run("filtered", func(b *testing.B) {
		for b.Loop() {
			_ = visibleAccounts(views, true, detached)
		}
	})
}

func BenchmarkCardRows(b *testing.B) {
	views := benchmarkViews(8)
	prev := cardRows(views)
	for b.Loop() {
		rows := cardRows(views)
		for i := range prev {
			if !prev[i].Equal(rows[i]) {
				b.Fatal("unchanged card row compared different")
			}
		}
	}
}

func BenchmarkEqualAccountViews(b *testing.B) {
	views := benchmarkViews(8)
	b.Run("same", func(b *testing.B) {
		for b.Loop() {
			if !equalAccountViews(views, views) {
				b.Fatal("not equal")
			}
		}
	})
	b.Run("changed", func(b *testing.B) {
		other := benchmarkViews(8)
		other[7].Stamina = 99
		for b.Loop() {
			if equalAccountViews(views, other) {
				b.Fatal("equal")
			}
		}
	})
}

func BenchmarkTravelDue(b *testing.B) {
	now := time.Now()
	prev := benchmarkViews(8)
	next := benchmarkViews(8)
	for i := range next {
		next[i].Travel = nil
	}
	b.Run("idle", func(b *testing.B) {
		for b.Loop() {
			pending := map[uint64]travelTrack{}
			_ = travelDue(nil, nil, now, pending, func(uint64) int { return 32 })
		}
	})
	b.Run("ended", func(b *testing.B) {
		for b.Loop() {
			pending := map[uint64]travelTrack{}
			_ = travelDue(prev, next, now, pending, func(uint64) int { return 0 })
		}
	})
}

func BenchmarkBuffsEnded(b *testing.B) {
	prev := benchmarkViews(8)
	next := benchmarkViews(8)
	next[0].Buffs = nil
	b.Run("none", func(b *testing.B) {
		noBuffs := benchmarkViews(8)
		for i := range noBuffs {
			noBuffs[i].Buffs = nil
		}
		for b.Loop() {
			_ = buffsEnded(noBuffs, noBuffs)
		}
	})
	b.Run("ended", func(b *testing.B) {
		for b.Loop() {
			_ = buffsEnded(prev, next)
		}
	})
}

func BenchmarkSettingsGet(b *testing.B) {
	s := loadSettings(filepath.Join(b.TempDir(), "config.json"), testLogger())
	b.Run("get", func(b *testing.B) {
		for b.Loop() {
			_ = s.Get()
		}
	})
}
