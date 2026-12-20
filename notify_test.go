package main

import (
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func TestDeferredPersonalSpawnWaitsForStaticData(t *testing.T) {
	a := newSettingsTestApp(t)
	a.dispatchEvents([]bitcraft.Event{{
		Kind:      bitcraft.EventSpawn,
		AccountID: 7,
		EntityID:  500,
		Spawn:     bitcraft.SpawnRef{Type: bitcraft.SpawnPlaceable, ID: 543204533},
	}}, &bitcraft.Static{}, time.Now())
	a.deferredMu.Lock()
	n := len(a.deferredSpawns)
	a.deferredMu.Unlock()
	if n != 1 {
		t.Fatalf("deferred spawns = %d, want 1", n)
	}
	// Without static data the queued spawn stays pending rather than being
	// dispatched with the wrong classification.
	a.flushDeferredSpawns()
	a.deferredMu.Lock()
	n = len(a.deferredSpawns)
	a.deferredMu.Unlock()
	if n != 1 {
		t.Fatalf("deferred spawns after flush = %d, want 1", n)
	}
}

func TestParseToastLaunch(t *testing.T) {
	cases := []struct {
		raw  string
		id   uint64
		want bool
	}{
		{toastLaunch(0), 0, true},
		{toastLaunch(42), 42, true},
		{" account=7 ", 7, true},
		{"", 0, false},
		{"account=", 0, false},
		{"account=-1", 0, false},
		{"account=x", 0, false},
		{"other=7", 0, false},
	}
	for _, tc := range cases {
		id, ok := parseToastLaunch(tc.raw)
		if id != tc.id || ok != tc.want {
			t.Errorf("parseToastLaunch(%q) = %d, %v; want %d, %v", tc.raw, id, ok, tc.id, tc.want)
		}
	}
}
