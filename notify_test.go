package main

import (
	"strconv"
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

func TestAllowNotifyCooldown(t *testing.T) {
	a := &App{}
	t0 := time.Unix(1000, 0)
	cooldown := 15 * time.Second
	if !a.allowNotify("id", t0, cooldown) {
		t.Fatal("first notification suppressed")
	}
	if a.allowNotify("id", t0.Add(14*time.Second), cooldown) {
		t.Fatal("repeat inside cooldown allowed")
	}
	if !a.allowNotify("other", t0.Add(14*time.Second), cooldown) {
		t.Fatal("different id suppressed")
	}
	if !a.allowNotify("id", t0.Add(15*time.Second), cooldown) {
		t.Fatal("repeat at cooldown boundary suppressed")
	}
	if !a.allowNotify("id", t0.Add(20*time.Second), 0) {
		t.Fatal("zero cooldown suppressed")
	}
	// Zero cooldown still records the time, so re-enabling the cooldown
	// suppresses a repeat right after the last shown notification.
	if !a.allowNotify("id", t0.Add(25*time.Second), 0) {
		t.Fatal("second zero cooldown suppressed")
	}
	if a.allowNotify("id", t0.Add(26*time.Second), cooldown) {
		t.Fatal("repeat after re-enabling cooldown allowed")
	}
	if !a.allowNotify("id", t0.Add(40*time.Second), cooldown) {
		t.Fatal("repeat after re-enabled cooldown boundary suppressed")
	}
}

func TestAllowNotifyPrunesOldIDs(t *testing.T) {
	a := &App{}
	now := time.Unix(2000, 0)
	a.notifyLast = map[string]time.Time{}
	for i := 0; i < notifyLastPruneAt+1; i++ {
		a.notifyLast["old-"+strconv.Itoa(i)] = now.Add(-notifyLastTTL - time.Second)
	}
	if !a.allowNotify("new", now, 15*time.Second) {
		t.Fatal("new id suppressed")
	}
	if len(a.notifyLast) != 1 {
		t.Fatalf("notifyLast = %d entries, want 1", len(a.notifyLast))
	}
}

func TestBuffNotifyIDDistinguishesBuffSets(t *testing.T) {
	a := buffNotifyID(7, []int{3, 1})
	b := buffNotifyID(7, []int{1, 3})
	if a != b {
		t.Fatalf("same buff set got different ids: %q %q", a, b)
	}
	if a == buffNotifyID(7, []int{1, 2}) {
		t.Fatal("different buff sets share an id")
	}
}

func TestDeferredPlaceableWaitsForStaticData(t *testing.T) {
	a := newSettingsTestApp(t)
	a.cfg.Update(func(c *Config) { c.Notifications.Placeable = true })
	a.dispatchEvents([]bitcraft.Event{{
		Kind:        bitcraft.EventPlaceableGrown,
		AccountID:   7,
		PlaceableID: 10,
	}}, nil, time.Now())
	a.deferredMu.Lock()
	n := len(a.deferredPlaceables)
	a.deferredMu.Unlock()
	if n != 1 {
		t.Fatalf("deferred placeables = %d, want 1", n)
	}
}

func TestIdleSnoozeRepeatSkipsBadges(t *testing.T) {
	a := newSettingsTestApp(t)
	a.cfg.Update(func(c *Config) {
		c.Notifications.Idle = true
		c.Notifications.IdleSeconds = 30
		c.Notifications.IdleSnooze = true
		c.Notifications.NotifyCooldownSeconds = 0
	})
	a.badgeOn = map[uint64]bool{7: true}
	old := toastSink
	var shown []string
	toastSink = func(_ *App, id, title, body string, accountID uint64) {
		shown = append(shown, id)
	}
	t.Cleanup(func() { toastSink = old })

	now := time.Now()
	view := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", Connected: true, HasData: true, Online: true,
		IdleSince: now.Add(-31 * time.Second),
	}
	a.notifyIdleAccounts([]bitcraft.AccountView{view}, now)
	a.notifyIdleAccounts([]bitcraft.AccountView{view}, now.Add(idleSnoozeInterval))
	if len(shown) != 2 {
		t.Fatalf("shown notifications = %v, want initial and snooze repeat", shown)
	}
	a.notifyMu.Lock()
	seq := a.notifySeq
	a.notifyMu.Unlock()
	if seq != 1 {
		t.Fatalf("badge records = %d, want only the initial notification", seq)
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
