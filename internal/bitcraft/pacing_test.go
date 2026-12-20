package bitcraft

import (
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func TestServerClock(t *testing.T) {
	h := &Hub{}
	local := time.Now()
	if got := h.serverNow(); got.Sub(local).Abs() > time.Second {
		t.Fatalf("uncalibrated serverNow = %v, want near %v", got, local)
	}
	server := time.Now().Add(time.Hour)
	h.noteServerTime(server)
	if got := h.serverNow(); got.Sub(server).Abs() > time.Second {
		t.Fatalf("serverNow = %v, want near %v", got, server)
	}
	h.noteServerTime(time.Time{})
	if got := h.serverNow(); got.Sub(server).Abs() > time.Second {
		t.Fatalf("zero time reset offset: serverNow = %v", got)
	}
	h.clockSynced.Store(true)
	offset := h.serverOffset.Load()
	h.noteServerTime(server.Add(time.Second))
	if got := h.serverOffset.Load(); got != offset {
		t.Fatalf("small transaction difference overwrote synced clock: offset = %v, want %v", got, offset)
	}
	h.noteServerTime(server.Add(time.Hour))
	if got := h.serverNow(); got.Sub(server.Add(time.Hour)).Abs() > time.Second {
		t.Fatalf("stepped local clock not corrected: serverNow = %v", got)
	}
}

func TestReloadWait(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name string
		last time.Time
		want time.Duration
	}{
		{"never reloaded", time.Time{}, reloadDebounce},
		{"just reloaded", now.Add(-2 * time.Second), reloadGap - 2*time.Second},
		{"long ago", now.Add(-time.Minute), reloadDebounce},
		{"clock moved back", now.Add(time.Minute), reloadDebounce},
	}
	for _, c := range cases {
		if got := reloadWait(c.last, now); got != c.want {
			t.Errorf("%s: reloadWait = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStaticAttempt(t *testing.T) {
	dir := t.TempDir()
	if got := staticAttempt(dir); !got.IsZero() {
		t.Fatalf("attempt without a note = %v", got)
	}
	at := time.Unix(1_700_000_000, 0)
	markStaticAttempt(dir, at)
	if got := staticAttempt(dir); !got.Equal(at) {
		t.Fatalf("attempt = %v, want %v", got, at)
	}
	if err := os.WriteFile(dir+"/static-attempt", []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := staticAttempt(dir); !got.IsZero() {
		t.Fatalf("corrupt attempt = %v, want zero", got)
	}
	markStaticAttempt(dir, time.Now().Add(time.Hour))
	if got := staticAttempt(dir); !got.IsZero() {
		t.Fatalf("future attempt = %v, want zero", got)
	}
}

// TestRefreshStaticHeldOff checks that a recent attempt holds the fetch off
// with the remaining wait, for a missing cache and for a stale one alike:
// the loop must wake when the gap expires, not sleep six hours on stale
// data and not count the hold-off as a failure.
func TestRefreshStaticHeldOff(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := &Hub{log: log, cacheDir: t.TempDir()}
	markStaticAttempt(h.cacheDir, time.Now())
	cases := []struct {
		name  string
		setup func()
	}{
		{"no cache", func() {}},
		{"stale cache", func() { h.setStatic(&Static{}, StaticReady, nil) }},
	}
	for _, c := range cases {
		c.setup()
		usable, wait := h.refreshStaticIfNeeded()
		if usable {
			t.Errorf("%s: usable = true, want false", c.name)
		}
		if wait <= 0 || wait > staticAttemptGap {
			t.Errorf("%s: wait = %v, want within (0, %v]", c.name, wait, staticAttemptGap)
		}
	}
}

// TestOnSnapshotPanicUnlocks checks that a panic inside onSnapshot does not
// leave the region locked: Guard recovers at the caller, but only the defer
// in onSnapshot releases r.mu.
func TestOnSnapshotPanicUnlocks(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := &Region{hub: &Hub{log: log}} // store is nil, so Replace panics under r.mu.
	func() {
		defer func() { _ = recover() }()
		r.onSnapshot(relay.Batch{})
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Connected()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("region still locked after panic in onSnapshot")
	}
}

func TestGuard(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reached := false
	Guard(log, "test", func() {
		reached = true
		panic("boom")
	})
	if !reached {
		t.Fatal("guard did not run fn")
	}
}
