package bitcraft

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestLiveHub is an opt-in integration check against the public relay.
// Run with BITCRAFT_LIVE=1 go test ./internal/bitcraft -run TestLiveHub -v.
func TestLiveHub(t *testing.T) {
	if os.Getenv("BITCRAFT_LIVE") == "" {
		t.Skip("set BITCRAFT_LIVE=1 to use the public relay")
	}
	id := uint64(1008806316829595884)
	if v := os.Getenv("BITCRAFT_LIVE_ID"); v != "" {
		u, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		id = u
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	api := NewAPI(log)
	h := NewHub(api, log, t.TempDir())
	h.SetNotify(func(events []Event) {
		for _, e := range events {
			t.Logf("event kind=%d account=%d recipe=%d building=%d count=%d value=%.0f/%.0f",
				e.Kind, e.AccountID, e.RecipeID, e.Building, e.Count, e.Value, e.Max)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h.Start(ctx, []Account{{EntityID: id, Username: "HUJAJA", Region: 12}})
	defer h.Stop()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		s := h.Snapshot()
		if len(s.Accounts) == 1 && s.Accounts[0].HasData {
			a := s.Accounts[0]
			t.Logf("relay=%v static=%d account=%s region=%d online=%v hp=%.0f/%.0f stamina=%.0f/%.0f passive=%d placeables=%d",
				s.Relay, s.Static, a.Username, a.Region, a.Online, a.Health, a.MaxHealth, a.Stamina, a.MaxStamina, len(a.Passive), len(a.Placeables))
			if a.Current != nil {
				t.Logf("current: type=%d name=%s progress=%.0f/%.0f", a.Current.ActionType, a.Current.Name, a.Current.Value, a.Current.Max)
			}
			for _, c := range a.Passive {
				t.Logf("passive: %s at %s status=%d eta=%s", c.Name, c.Building, c.Status, c.ETA.Format(time.RFC3339))
			}
			for _, p := range a.Placeables {
				t.Logf("placeable: %s id=%d count=%d remaining=%s", p.Name, p.PlaceableID, p.Count, p.Remaining)
			}
			if st, err := h.StaticStatus(); st == StaticReady || st == StaticFailed {
				t.Logf("static state=%d err=%v", st, err)
			}
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("no account data received")
}

// TestLiveStatic checks the static desc download and recipe name rendering.
func TestLiveStatic(t *testing.T) {
	if os.Getenv("BITCRAFT_LIVE") == "" {
		t.Skip("set BITCRAFT_LIVE=1 to use the public relay")
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	st, err := FetchStatic(ctx, "wss://relay.bitcraftsync.app:3012/v1/database/idc-12/subscribe?compression=None", log)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recipes=%d items=%d cargo=%d buildings=%d", len(st.Recipes), len(st.Items), len(st.Cargo), len(st.Buildings))
	for _, id := range []int{1517386067, 215158732, 601004, 820089288, 302009} {
		t.Logf("recipe %d: %q building=%q", id, st.RecipeName(id), st.BuildingName(1561502167))
	}
}
