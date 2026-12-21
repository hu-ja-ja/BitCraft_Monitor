package bitcraft

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"
)

// TestLiveBackend is an opt-in integration check against the public relay.
func TestLiveBackend(t *testing.T) {
	if os.Getenv("BITCRAFT_LIVE") == "" {
		t.Skip("set BITCRAFT_LIVE=1 to run against the public relay")
	}
	cacheDir := os.Getenv("BITCRAFT_LIVE_CACHE")
	if cacheDir == "" {
		cacheDir = t.TempDir()
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if os.Getenv("BITCRAFT_LIVE_LOG") != "" {
		log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	hub, err := NewHub(log, cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	var events int
	hub.SetNotify(func(evs []Event) {
		events += len(evs)
		// The real app reads static data and accounts from inside onEvents;
		// keep that path in the live check to catch reentrancy deadlocks.
		_ = hub.Static()
		_ = hub.Accounts()
		_ = hub.Snapshot()
	})
	hub.SetPersist(func(accounts []Account) {
		if len(accounts) > 0 {
			t.Logf("persist region=%d", accounts[0].Region)
		}
	})
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub.Start(parent, nil)
	defer hub.Stop()
	username := os.Getenv("BITCRAFT_LIVE_USER")
	if username == "" {
		username = "Maplesugar"
	}
	searchCtx, searchCancel := context.WithTimeout(parent, 25*time.Second)
	players, err := hub.Search(searchCtx, username)
	searchCancel()
	if err != nil || len(players) == 0 {
		t.Fatalf("search: %v %v", players, err)
	}
	if forced := os.Getenv("BITCRAFT_LIVE_FORCE_REGION"); forced != "" {
		var r int
		if _, err := fmt.Sscanf(forced, "%d", &r); err == nil && r > 0 {
			t.Logf("forcing initial region %d (profile says %d)", r, players[0].Region)
			players[0].Region = r
		}
	}
	if !hub.AddAccount(players[0]) {
		t.Fatalf("account already tracked")
	}
	deadline := time.Now().Add(300 * time.Second)
	var last Snapshot
	for time.Now().Before(deadline) {
		last = hub.Snapshot()
		st := hub.Static()
		ready := false
		if acc := last.Accounts; len(acc) > 0 && acc[0].HasData && acc[0].Connected {
			ready = true
		}
		if ready && last.Static == int(StaticReady) && st != nil && len(st.Recipes) > 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(last.Accounts) == 0 {
		t.Fatalf("no account view")
	}
	acc := last.Accounts[0]
	st := hub.Static()
	if !acc.Connected || !acc.HasData {
		t.Fatalf("account not connected: %+v", acc)
	}
	if last.Static != int(StaticReady) || st == nil {
		t.Fatalf("static not ready: state=%d", last.Static)
	}
	if len(st.Recipes) == 0 || len(st.Items) == 0 || len(st.Buffs) == 0 || len(st.Buildings) == 0 {
		t.Fatalf("catalog incomplete: recipes=%d items=%d buffs=%d buildings=%d", len(st.Recipes), len(st.Items), len(st.Buffs), len(st.Buildings))
	}
	if n := len(st.BuffItems()); n == 0 {
		t.Fatalf("buff items empty")
	}
	if n := len(st.SpawnItems()); n == 0 {
		t.Fatalf("spawn items empty; spawn placeables=%d", len(st.SpawnPlaceables))
	}
	if loc := os.Getenv("BITCRAFT_LIVE_LOCALE"); loc != "" {
		before := st.RecipeName(309001)
		hub.SetGameLocale(loc)
		locDeadline := time.Now().Add(60 * time.Second)
		after := before
		for time.Now().Before(locDeadline) {
			time.Sleep(500 * time.Millisecond)
			ns := hub.Static()
			if ns == nil {
				continue
			}
			after = ns.RecipeName(309001)
			if ns.RecipeName(309001) != before || loc == "en" {
				if loc == "en" || after != before {
					break
				}
			}
		}
		if loc != "en" && after == before {
			t.Fatalf("locale %s did not localize recipe (still %q)", loc, after)
		}
		t.Logf("locale %s: recipe %q -> %q", loc, before, after)
	}
	burn := 15 * time.Second
	if d := os.Getenv("BITCRAFT_LIVE_OBSERVE"); d != "" {
		if parsed, err := time.ParseDuration(d); err == nil {
			burn = parsed
		}
	}
	observeEnd := time.Now().Add(burn)
	updates := 0
	var prev AccountView
	var lastAction *CurrentAction
	for time.Now().Before(observeEnd) {
		time.Sleep(500 * time.Millisecond)
		snap := hub.Snapshot()
		if len(snap.Accounts) == 0 {
			continue
		}
		cur := snap.Accounts[0]
		if cur.Current != nil {
			lastAction = cur.Current
		}
		if !reflect.DeepEqual(cur, prev) {
			updates++
			prev = cur
		}
	}
	t.Logf("observed %s updates=%d events=%d online=%v current=%+v passive=%d placeables=%d buffs=%d",
		burn, updates, events, prev.Online, lastAction, len(prev.Passive), len(prev.Placeables), len(prev.Buffs))
	t.Logf("account=%s region=%d relay=%d ping=%d static=%d recipes=%d items=%d buffs=%d buffItems=%d spawnItems=%d events=%d buffsOn=%d passive=%d placeables=%d",
		acc.Username, acc.Region, last.Relay, last.RelayPingMs, last.Static,
		len(st.Recipes), len(st.Items), len(st.Buffs), len(st.BuffItems()), len(st.SpawnItems()), events,
		len(acc.Buffs), len(acc.Passive), len(acc.Placeables))
}
