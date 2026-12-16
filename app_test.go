package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func TestRefreshFetchClearsHealthAlertsOnlyWithoutHealth(t *testing.T) {
	newApp := func(showHealth, notifyHealth bool) *App {
		a := &App{
			showHealth:      ui.NewSignal(showHealth),
			notifyHealth:    ui.NewSignal(notifyHealth),
			showCurrent:     ui.NewSignal(true),
			notifyActive:    ui.NewSignal(true),
			showPassive:     ui.NewSignal(true),
			notifyPassive:   ui.NewSignal(true),
			showPlaceables:  ui.NewSignal(true),
			notifyPlaceable: ui.NewSignal(true),
			healthAlerted:   map[uint64]bool{7: true},
		}
		return a
	}
	a := newApp(false, true)
	a.refreshFetch()
	if !a.healthAlerted[7] {
		t.Fatal("health alert cleared while health notifications still need health_state")
	}
	a = newApp(false, false)
	a.refreshFetch()
	if len(a.healthAlerted) != 0 {
		t.Fatalf("health alerts = %v, want cleared when health fetch stops", a.healthAlerted)
	}
}

func TestTravelDue(t *testing.T) {
	now := time.Now()
	account := func(travel *bitcraft.Travel) bitcraft.AccountView {
		return bitcraft.AccountView{EntityID: 7, Connected: true, HasData: true, Online: true, Travel: travel}
	}
	ended := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)})
	stopped := account(nil)

	pending := map[uint64]time.Time{}
	if due := travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending); len(due) != 0 {
		t.Fatalf("due at once = %v", due)
	}
	if _, ok := pending[7]; !ok {
		t.Fatal("pending not queued")
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(time.Second), pending); len(due) != 0 {
		t.Fatalf("due inside grace = %v", due)
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(3*time.Second), pending); len(due) != 1 || due[0] != 7 {
		t.Fatalf("due after grace = %v", due)
	}

	// A new leg inside the grace cancels the pending notification.
	pending = map[uint64]time.Time{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending)
	walking := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)})
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{walking}, now.Add(time.Second), pending)
	if len(pending) != 0 {
		t.Fatalf("pending after resume = %v", pending)
	}

	// A walk that ends early (mount, dismount, cancel) is not an arrival.
	pending = map[uint64]time.Time{}
	early := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)})
	if due := travelDue([]bitcraft.AccountView{early}, []bitcraft.AccountView{stopped}, now, pending); len(due) != 0 || len(pending) != 0 {
		t.Fatalf("early stop = %v, pending = %v", due, pending)
	}

	// Going offline cancels the pending notification.
	pending = map[uint64]time.Time{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending)
	offline := stopped
	offline.Online = false
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{offline}, now.Add(time.Second), pending)
	if len(pending) != 0 {
		t.Fatalf("pending after offline = %v", pending)
	}
}

func TestStaminaNotifyDue(t *testing.T) {
	cases := []struct {
		used, max, minUse float64
		want              bool
	}{
		{1, 350, 0, true},
		{69.9, 350, 20, false},
		{70, 350, 20, true},
		{71, 350, 20, true},
		{349, 350, 100, false},
		{350, 350, 100, true},
	}
	for _, tc := range cases {
		if got := staminaNotifyDue(tc.used, tc.max, tc.minUse); got != tc.want {
			t.Errorf("staminaNotifyDue(%v, %v, %v) = %v, want %v", tc.used, tc.max, tc.minUse, got, tc.want)
		}
	}
}

func TestHealthAlertDue(t *testing.T) {
	fresh := func() *App { return &App{healthAlerted: map[uint64]bool{}} }
	change := func(before, after, max float64) bitcraft.Event {
		return bitcraft.Event{Kind: bitcraft.EventHealthChanged, AccountID: 7, Value: after, Max: max, Loss: before - after}
	}
	a := fresh()
	if a.healthAlertDue(change(150, 149, 150), true, 1) {
		t.Fatal("0.67% drop notified at 1%")
	}
	if !a.healthAlertDue(change(149, 148, 150), true, 1) {
		t.Fatal("drop past 1% line not notified")
	}
	if a.healthAlertDue(change(148, 100, 150), true, 1) {
		t.Fatal("drop after alert notified before full heal")
	}
	if a.healthAlertDue(change(100, 140, 150), true, 1) {
		t.Fatal("partial heal notified")
	}
	if a.healthAlertDue(change(140, 120, 150), true, 1) {
		t.Fatal("drop after partial heal notified")
	}
	if a.healthAlertDue(change(120, 150, 150), true, 1) {
		t.Fatal("full heal notified")
	}
	if !a.healthAlertDue(change(150, 135, 150), true, 1) {
		t.Fatal("drop after full heal not notified")
	}
	// A drop from full re-arms even when the full state came from a snapshot.
	if !a.healthAlertDue(change(150, 135, 150), true, 1) {
		t.Fatal("drop from full after reconnect not notified")
	}

	b := fresh()
	if b.healthAlertDue(change(150, 100, 150), false, 1) {
		t.Fatal("disabled notified")
	}
	if !b.healthAlertDue(change(100, 99, 150), true, 1) {
		t.Fatal("drop after enabling not notified")
	}

	c := fresh()
	if c.healthAlertDue(change(100, 95, 100), true, 10) {
		t.Fatal("5% drop notified at 10%")
	}
	if !c.healthAlertDue(change(95, 90, 100), true, 10) {
		t.Fatal("10% drop not notified")
	}
	if c.healthAlertDue(change(90, 80, 100), true, 10) {
		t.Fatal("drop after alert notified")
	}

	if fresh().healthAlertDue(change(100, 90, 0), true, 1) {
		t.Fatal("unknown max notified")
	}
}

func TestTravelEnded(t *testing.T) {
	now := time.Now()
	if travelEnded(nil, now) {
		t.Error("nil travel ended")
	}
	if travelEnded(&bitcraft.Travel{Walking: true, EndsAt: now.Add(time.Second)}, now) {
		t.Error("walking leg ended early")
	}
	if !travelEnded(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)}, now) {
		t.Error("finished leg not detected")
	}
	if travelEnded(&bitcraft.Travel{Walking: false, EndsAt: now.Add(-time.Second)}, now) {
		t.Error("stopped travel ended")
	}
}

func TestDesiredOverlayHeight(t *testing.T) {
	loaded := bitcraft.AccountView{HasData: true}
	connecting := bitcraft.AccountView{}
	cases := []struct {
		name   string
		accs   []bitcraft.AccountView
		health bool
		footer bool
		want   int
	}{
		{"empty", nil, true, true, 200},
		{"connecting card", []bitcraft.AccountView{connecting}, true, true, 142},
		{"connecting card without health", []bitcraft.AccountView{connecting}, false, true, 142},
		{"loaded card", []bitcraft.AccountView{loaded}, true, true, 212},
		{"loaded card without health", []bitcraft.AccountView{loaded}, false, true, 201},
		{"connecting and loaded", []bitcraft.AccountView{connecting, loaded}, true, true, 274},
		{"empty without footer", nil, true, false, 162},
		{"connecting card without footer", []bitcraft.AccountView{connecting}, true, false, 104},
		{"loaded card without footer", []bitcraft.AccountView{loaded}, true, false, 174},
	}
	for _, tc := range cases {
		if got := desiredOverlayHeight(tc.accs, tc.health, true, true, tc.footer); got != tc.want {
			t.Errorf("%s: desiredOverlayHeight = %d, want %d", tc.name, got, tc.want)
		}
	}
	many := make([]bitcraft.AccountView, 20)
	for i := range many {
		many[i] = connecting
	}
	if got := desiredOverlayHeight(many, true, true, true, true); got != 80+62*len(many) {
		t.Errorf("many cards: desiredOverlayHeight = %d, want %d", got, 80+62*len(many))
	}

	full := bitcraft.AccountView{
		HasData:    true,
		Passive:    make([]bitcraft.PassiveCraft, 3),
		Placeables: make([]bitcraft.Placeable, 1),
	}
	accs := []bitcraft.AccountView{full}
	both := desiredOverlayHeight(accs, true, true, true, true)
	if got, want := desiredOverlayHeight(accs, true, false, true, true), both-(20+34*2+14); got != want {
		t.Errorf("passive hidden: height = %d, want %d", got, want)
	}
	if got, want := desiredOverlayHeight(accs, true, true, false, true), both-(20+22); got != want {
		t.Errorf("placeables hidden: height = %d, want %d", got, want)
	}
	if got, want := desiredOverlayHeight(accs, true, false, false, true), both-(20+34*2+14)-(20+22); got != want {
		t.Errorf("both hidden: height = %d, want %d", got, want)
	}
}

func TestVisibleAccounts(t *testing.T) {
	accs := []bitcraft.AccountView{
		{EntityID: 1, HasData: true, Online: true},
		{EntityID: 2, HasData: true, Online: false},
		{EntityID: 3, HasData: false},
	}
	if got := len(visibleAccounts(accs, false)); got != 3 {
		t.Fatalf("all = %d", got)
	}
	got := visibleAccounts(accs, true)
	if len(got) != 2 || got[0].EntityID != 1 || got[1].EntityID != 3 {
		t.Fatalf("hidden = %+v", got)
	}
}

func TestStatValue(t *testing.T) {
	cases := []struct {
		stat bitcraft.ActiveBuffStat
		want string
	}{
		{bitcraft.ActiveBuffStat{Value: 0.084, Percent: true}, "+8.4%"},
		{bitcraft.ActiveBuffStat{Value: -0.1, Percent: true}, "-10%"},
		{bitcraft.ActiveBuffStat{Value: 10}, "+10"},
		{bitcraft.ActiveBuffStat{Value: 0}, "0"},
	}
	for _, tc := range cases {
		if got := statValue(tc.stat); got != tc.want {
			t.Errorf("statValue(%+v) = %q, want %q", tc.stat, got, tc.want)
		}
	}
}

func TestBuffTime(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0:00"},
		{59 * time.Second, "0:59"},
		{60 * time.Second, "1:00"},
		{59*time.Minute + 59*time.Second, "59:59"},
		{time.Hour, "1h"},
		{90 * time.Minute, "1h30m"},
		{24 * time.Hour, "1d"},
		{26 * time.Hour, "1d2h"},
		{23*time.Hour + 59*time.Minute + 59*time.Second, "23h59m"},
	}
	for _, tc := range cases {
		if got := buffTime(tc.d); got != tc.want {
			t.Errorf("buffTime(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestKeepBuffTip(t *testing.T) {
	a := &App{buffTip: ui.NewSignalFunc(buffTip{Name: "Haste", Owner: 7, Buffs: []int{5}}, nil)}
	a.keepBuffTip([]bitcraft.AccountView{{EntityID: 7, Buffs: []bitcraft.ActiveBuff{{ID: 5}, {ID: 6}}}})
	if a.buffTip.Peek().Name != "Haste" {
		t.Fatal("tip hidden while its buff is active")
	}
	a.keepBuffTip([]bitcraft.AccountView{{EntityID: 7, Buffs: []bitcraft.ActiveBuff{{ID: 6}}}})
	if a.buffTip.Peek().Name != "" {
		t.Fatal("tip kept after its buff ended")
	}
}
