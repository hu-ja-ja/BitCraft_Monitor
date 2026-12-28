package bitcraft

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
	"strings"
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
		_ = hub.Snapshot() // also refreshes the cached catalog view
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
	usernames := liveUsers()
	var players []Player
	for i, username := range usernames {
		searchCtx, searchCancel := context.WithTimeout(parent, 25*time.Second)
		found, err := hub.Search(searchCtx, username)
		searchCancel()
		if err != nil || len(found) == 0 {
			t.Fatalf("search %s: %v %v", username, found, err)
		}
		player := found[0]
		for _, p := range found {
			if p.Username == username {
				player = p
				break
			}
		}
		if i == 0 {
			if forced := os.Getenv("BITCRAFT_LIVE_FORCE_REGION"); forced != "" {
				var r int
				if _, err := fmt.Sscanf(forced, "%d", &r); err == nil && r > 0 {
					t.Logf("forcing initial region %d (profile says %d)", r, player.Region)
					player.Region = r
				}
			}
		}
		if !hub.AddAccount(player) {
			t.Fatalf("account already tracked: %s", player.Username)
		}
		players = append(players, player)
	}
	t.Logf("tracking %d accounts in regions %v", len(players), regionList(players))
	deadline := time.Now().Add(300 * time.Second)
	var last Snapshot
	for time.Now().Before(deadline) {
		last = hub.Snapshot()
		st := hub.Static()
		ready := len(last.Accounts) == len(players)
		for _, a := range last.Accounts {
			if !a.HasData || !a.Connected {
				ready = false
			}
		}
		if ready && last.Static == int(StaticReady) && st != nil && len(st.Recipes) > 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(last.Accounts) != len(players) {
		t.Fatalf("expected %d account views, got %d", len(players), len(last.Accounts))
	}
	for _, a := range last.Accounts {
		if !a.Connected || !a.HasData {
			t.Fatalf("account not connected: %+v", a)
		}
	}
	acc := last.Accounts[0]
	st := hub.Static()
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
			_ = hub.Snapshot()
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
		last = snap
	}
	cities := make([]string, 0, len(prev.Passive))
	for _, p := range prev.Passive {
		cities = append(cities, fmt.Sprintf("%s@%s", p.Name, p.City))
	}
	t.Logf("observed %s updates=%d events=%d online=%v current=%+v passive=%d%v placeables=%d buffs=%d",
		burn, updates, events, prev.Online, lastAction, len(prev.Passive), cities, len(prev.Placeables), len(prev.Buffs))
	t.Logf("accounts=%d region=%d relay=%d ping=%d static=%d recipes=%d items=%d buffs=%d buffItems=%d spawnItems=%d events=%d buffsOn=%d passive=%d placeables=%d",
		len(last.Accounts), acc.Region, last.Relay, last.RelayPingMs, last.Static,
		len(st.Recipes), len(st.Items), len(st.Buffs), len(st.BuffItems()), len(st.SpawnItems()), events,
		len(acc.Buffs), len(acc.Passive), len(acc.Placeables))
	for _, a := range last.Accounts {
		t.Logf("account=%s region=%d online=%v current=%v passive=%d placeables=%d buffs=%d",
			a.Username, a.Region, a.Online, a.Current != nil, len(a.Passive), len(a.Placeables), len(a.Buffs))
	}
}

func liveUsers() []string {
	raw := os.Getenv("BITCRAFT_LIVE_USERS")
	if raw == "" {
		raw = os.Getenv("BITCRAFT_LIVE_USER")
	}
	if raw == "" {
		raw = "Maplesugar"
	}
	var out []string
	for _, name := range strings.Split(raw, ",") {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return []string{"Maplesugar"}
	}
	return out
}

func regionList(players []Player) []int {
	seen := map[int]bool{}
	var out []int
	for _, p := range players {
		if !seen[p.Region] {
			seen[p.Region] = true
			out = append(out, p.Region)
		}
	}
	return out
}
