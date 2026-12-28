package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	s.SetAccounts([]bitcraft.Account{{EntityID: 42, Username: "A", Region: 12}})
	s.Update(func(c *Config) { c.Panel.Opacity = 0.5 })

	c := loadSettings(path, testLogger()).Get()
	if len(c.Accounts) != 1 || c.Accounts[0].EntityID != 42 {
		t.Fatalf("accounts = %+v", c.Accounts)
	}
	if c.Panel.Opacity != 0.5 {
		t.Fatalf("opacity = %v", c.Panel.Opacity)
	}
}

func TestSettingsCorruptKeepsBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"accounts": [`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := loadSettings(path, testLogger())
	if got := len(s.Get().Accounts); got != 0 {
		t.Fatalf("accounts = %d", got)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	s.SetAccounts([]bitcraft.Account{{EntityID: 42, Username: "A", Region: 12}})
	if c := loadSettings(path, testLogger()).Get(); len(c.Accounts) != 1 {
		t.Fatalf("accounts after rewrite = %+v", c.Accounts)
	}
}

func TestSettingsInvalidLocale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"locale":"!!!"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(path, testLogger()).Get().Locale; got != "" {
		t.Fatalf("locale = %q", got)
	}
}

func TestSettingsGameLocale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	if got := s.Get().GameLocale; got != "en" {
		t.Fatalf("default game locale = %q", got)
	}
	s.Update(func(c *Config) { c.GameLocale = "jp" })
	if got := loadSettings(path, testLogger()).Get().GameLocale; got != "jp" {
		t.Fatalf("game locale = %q", got)
	}
	if err := os.WriteFile(path, []byte(`{"game_locale":"xx"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(path, testLogger()).Get().GameLocale; got != "en" {
		t.Fatalf("invalid game locale = %q", got)
	}
}

func TestSettingsStaminaMinUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	if got := load(`{"notifications":{"stamina":true}}`).Notifications.StaminaMinUse; got != 0 {
		t.Fatalf("missing min use = %v, want 0", got)
	}
	if got := load(`{"notifications":{"stamina_min_use":150}}`).Notifications.StaminaMinUse; got != 100 {
		t.Fatalf("high min use = %v, want 100", got)
	}
	if got := load(`{"notifications":{"stamina_min_use":-5}}`).Notifications.StaminaMinUse; got != 0 {
		t.Fatalf("low min use = %v, want 0", got)
	}
	if got := load(`{"notifications":{"stamina_min_use":12.6}}`).Notifications.StaminaMinUse; got != 13 {
		t.Fatalf("fractional min use = %v, want 13", got)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Notifications.StaminaMinUse = 20 })
	if got := loadSettings(path, testLogger()).Get().Notifications.StaminaMinUse; got != 20 {
		t.Fatalf("round trip min use = %v, want 20", got)
	}
}

func TestSettingsHealth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	c := load(`{"notifications":{"stamina":true}}`)
	if !c.Notifications.Health || c.Notifications.HealthMinLoss != 0 {
		t.Fatalf("missing health = %+v, want enabled with min loss 0", c.Notifications)
	}
	if got := load(`{"notifications":{"health_min_loss":150}}`).Notifications.HealthMinLoss; got != 100 {
		t.Fatalf("high min loss = %v, want 100", got)
	}
	if got := load(`{"notifications":{"health_min_loss":-5}}`).Notifications.HealthMinLoss; got != 0 {
		t.Fatalf("low min loss = %v, want 0", got)
	}
	if got := load(`{"notifications":{"health_min_loss":12.6}}`).Notifications.HealthMinLoss; got != 13 {
		t.Fatalf("fractional min loss = %v, want 13", got)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Notifications.Health = false
		c.Notifications.HealthMinLoss = 25
	})
	c = loadSettings(path, testLogger()).Get()
	if c.Notifications.Health || c.Notifications.HealthMinLoss != 25 {
		t.Fatalf("round trip health = %+v", c.Notifications)
	}
}

// Configs saved before notification-click focusing existed have no
// focus_game or window_key fields: focus stays on, window key empty. An
// explicit false must survive a round trip.
func TestSettingsFocusGameDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"accounts":[{"entity_id":42,"username":"A","region":12}],"notifications":{"stamina":true,"passive":true,"active":true,"travel":true}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c := loadSettings(path, testLogger()).Get()
	if !c.Notifications.FocusGame {
		t.Fatalf("focus_game missing from old config = false, want default true")
	}
	if c.Notifications.Placeable {
		t.Fatalf("placeable missing from old config = true, want default false")
	}
	if c.Notifications.Buffs || c.Notifications.Spawns {
		t.Fatalf("buff or spawn master defaulted on: %+v", c.Notifications)
	}
	if len(c.Accounts) != 1 || c.Accounts[0].WindowKey != "" {
		t.Fatalf("accounts = %+v", c.Accounts)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Notifications.FocusGame = false
		c.Notifications.Placeable = false
	})
	c = loadSettings(path, testLogger()).Get()
	if c.Notifications.FocusGame || c.Notifications.Placeable {
		t.Fatalf("explicit false = %+v", c.Notifications)
	}
	s.SetAccounts([]bitcraft.Account{{EntityID: 42, Username: "A", Region: 12, WindowKey: "bitcraft1"}})
	if got := loadSettings(path, testLogger()).Get().Accounts[0].WindowKey; got != "bitcraft1" {
		t.Fatalf("window_key round trip = %q", got)
	}
}

func TestSettingsTravelMinDistance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	if defaultTravelMinDistance != 32 {
		t.Fatalf("default min distance = %d, want 32", defaultTravelMinDistance)
	}
	if got := load(`{"version":7,"notifications":{"travel":true}}`).Notifications.TravelMinDistance; got != defaultTravelMinDistance {
		t.Fatalf("old config min distance = %v, want 32", got)
	}
	if got := load(`{"version":8,"notifications":{"travel_min_distance":0}}`).Notifications.TravelMinDistance; got != 0 {
		t.Fatalf("explicit zero min distance = %v, want 0", got)
	}
	c := load(`{"version":7,"account_prefs":{"42":{"notifications":{"travel":true}}}}`)
	if got := c.AccountPrefs[42].Notifications.TravelMinDistance; got != defaultTravelMinDistance {
		t.Fatalf("old account min distance = %v, want %d", got, defaultTravelMinDistance)
	}
	if got := load(`{"version":8,"notifications":{"travel_min_distance":-3}}`).Notifications.TravelMinDistance; got != 0 {
		t.Fatalf("low min distance = %v, want 0", got)
	}
	if got := load(`{"version":8,"notifications":{"travel_min_distance":20000}}`).Notifications.TravelMinDistance; got != 10000 {
		t.Fatalf("high min distance = %v, want 10000", got)
	}
	s := loadSettings(filepath.Join(t.TempDir(), "fresh.json"), testLogger())
	if got := s.Get().Notifications.TravelMinDistance; got != defaultTravelMinDistance {
		t.Fatalf("fresh min distance = %v, want %d", got, defaultTravelMinDistance)
	}
	s.Update(func(c *Config) { c.Notifications.TravelMinDistance = 50 })
	if got := loadSettings(s.path, testLogger()).Get().Notifications.TravelMinDistance; got != 50 {
		t.Fatalf("round trip min distance = %v, want 50", got)
	}
}

func TestSettingsBuffDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	// Old and fresh configs default the master off and start with consumable
	// buffs enabled while the other categories are silenced.
	if slices.Contains(defaultSilencedBuffs(), "category:elixir") {
		t.Fatal("elixir must be enabled by default")
	}
	c := load(`{"version":5,"notifications":{"stamina":true}}`)
	if c.Notifications.Buffs || !slices.Equal(c.Notifications.SilencedBuffs, defaultSilencedBuffs()) {
		t.Fatalf("old config buff defaults = %+v, want off with consumables-only filter", c.Notifications)
	}
	if fresh := loadSettings(filepath.Join(t.TempDir(), "fresh.json"), testLogger()).Get(); fresh.Notifications.Buffs ||
		!slices.Equal(fresh.Notifications.SilencedBuffs, defaultSilencedBuffs()) {
		t.Fatalf("fresh buff defaults = %+v, want off with consumables-only filter", fresh.Notifications)
	}
	// Explicitly saving an empty silenced list keeps every buff enabled.
	c = load(`{"version":5,"notifications":{"buffs":true,"silenced_buffs":[]}}`)
	if len(c.Notifications.SilencedBuffs) != 0 {
		t.Fatalf("explicit empty filter = %+v", c.Notifications.SilencedBuffs)
	}
	c = load(`{"version":5,"notifications":{"buffs":true,"silenced_buffs":["category:food","buff:42"]}}`)
	if !c.Notifications.Buffs || !slices.Equal(c.Notifications.SilencedBuffs, []string{"category:food", "buff:42"}) {
		t.Fatalf("buff settings = %+v", c.Notifications)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Notifications.Buffs = true
		c.Notifications.SilencedBuffs = []string{"buff:7"}
	})
	reloaded := loadSettings(path, testLogger()).Get()
	if !reloaded.Notifications.Buffs || !slices.Equal(reloaded.Notifications.SilencedBuffs, []string{"buff:7"}) {
		t.Fatalf("buff round trip = %+v", reloaded.Notifications)
	}
	if np := reloaded.accountNotificationPrefs(7); !np.Buffs {
		t.Fatalf("global fallback buff prefs = %+v", np)
	}
	// Clearing the filter must survive a restart instead of restoring defaults.
	s.Update(func(c *Config) { c.Notifications.SilencedBuffs = nil })
	if got := loadSettings(path, testLogger()).Get().Notifications.SilencedBuffs; len(got) != 0 {
		t.Fatalf("empty filter after restart = %v", got)
	}
}

func TestSettingsPlaceableDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	wantDefault := defaultSilencedPlaceables()
	if !slices.Contains(wantDefault, "group:Farmed Crop") || !slices.Contains(wantDefault, "group:Starlight Tailoring") {
		t.Fatalf("default placeable filter = %v", wantDefault)
	}
	for _, keep := range []string{"group:Animal Lure", "group:Snap Trap", "group:Traps", "group:Tameable Animal"} {
		if slices.Contains(wantDefault, keep) {
			t.Fatalf("default placeable filter silenced top group %s: %v", keep, wantDefault)
		}
	}
	// Old and fresh configs start with the groups below Tameable Animal off.
	c := load(`{"version":6,"notifications":{"stamina":true}}`)
	if !slices.Equal(c.Notifications.SilencedPlaceables, wantDefault) {
		t.Fatalf("old config placeable defaults = %v, want %v", c.Notifications.SilencedPlaceables, wantDefault)
	}
	if fresh := loadSettings(filepath.Join(t.TempDir(), "fresh.json"), testLogger()).Get(); !slices.Equal(fresh.Notifications.SilencedPlaceables, wantDefault) {
		t.Fatalf("fresh placeable defaults = %v, want %v", fresh.Notifications.SilencedPlaceables, wantDefault)
	}
	// An explicit empty filter keeps every placeable enabled after a restart.
	if got := load(`{"version":6,"notifications":{"silenced_placeables":[]}}`).Notifications.SilencedPlaceables; len(got) != 0 {
		t.Fatalf("explicit empty filter = %v", got)
	}
	c = load(`{"version":6,"notifications":{"silenced_placeables":["group:Geode","placeable:3"]}}`)
	if !slices.Equal(c.Notifications.SilencedPlaceables, []string{"group:Geode", "placeable:3"}) {
		t.Fatalf("placeable settings = %v", c.Notifications.SilencedPlaceables)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Notifications.SilencedPlaceables = []string{"placeable:5"} })
	reloaded := loadSettings(path, testLogger()).Get()
	if !slices.Equal(reloaded.Notifications.SilencedPlaceables, []string{"placeable:5"}) {
		t.Fatalf("placeable round trip = %v", reloaded.Notifications.SilencedPlaceables)
	}
	s.Update(func(c *Config) { c.Notifications.SilencedPlaceables = nil })
	if got := loadSettings(path, testLogger()).Get().Notifications.SilencedPlaceables; len(got) != 0 {
		t.Fatalf("cleared filter after restart = %v", got)
	}
}

func TestSettingsAccountBuffDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"version":1,"account_prefs":{"42":{"notifications":{"satiation":false,"satiation_threshold":0},"display":{"show_current":true}}}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s := loadSettings(path, testLogger())
	v := s.Get().AccountPrefs[42]
	if v.Notifications.Buffs {
		t.Fatal("account buffs missing from version 1 account prefs = true, want default off")
	}
	if v.Notifications.Satiation || v.Notifications.SatiationThreshold != 0 {
		t.Fatalf("version 1 satiation settings changed: %+v", v.Notifications)
	}
	if s.Get().accountNotificationPrefs(42).Buffs {
		t.Fatal("custom account buff prefs should default off")
	}
	s.Update(func(c *Config) {
		v := c.AccountPrefs[42]
		v.Notifications.Buffs = true
		c.AccountPrefs[42] = v
	})
	reloaded := loadSettings(path, testLogger()).Get()
	if !reloaded.accountNotificationPrefs(42).Buffs {
		t.Fatalf("custom account buff prefs = %+v", reloaded.accountNotificationPrefs(42))
	}
	if reloaded.accountNotificationPrefs(7).Buffs {
		t.Fatal("global fallback buff prefs changed with account settings")
	}
}

func TestSettingsAccountPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		v := AccountSettings{
			Notifications: AccountNotificationPrefs{Health: true, HealthMinLoss: 150, Stamina: false, StaminaMinUse: -5, IdleSnooze: true},
			Display:       AccountDisplayPrefs{Health: false, Current: true, Passive: false, Placeables: true, NotifyBadges: false},
		}
		c.setAccountPrefs(42, &v)
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if i := strings.Index(string(raw), `"account_prefs"`); i < 0 || strings.Contains(string(raw)[i:], `"focus_game"`) {
		t.Fatalf("account prefs serialize the global click action: %s", raw)
	}
	c := loadSettings(path, testLogger()).Get()
	v, ok := c.AccountPrefs[42]
	if !ok || v.Notifications.HealthMinLoss != 100 || v.Notifications.StaminaMinUse != 0 {
		t.Fatalf("account thresholds = %+v, ok = %v", v, ok)
	}
	if v.Notifications.Health != true || v.Notifications.Stamina || !v.Notifications.IdleSnooze || v.Display.Health || !v.Display.Current || !v.Display.Placeables || v.Display.NotifyBadges {
		t.Fatalf("account settings round trip = %+v", v)
	}
	if c.accountNotificationPrefs(42).IdleSnooze != true || c.accountNotificationPrefs(7).IdleSnooze {
		t.Fatalf("idle snooze account fallback = %+v", c.accountNotificationPrefs(7))
	}
	if !c.Notifications.Health || c.Notifications.HealthMinLoss != 0 {
		t.Fatalf("global notifications changed by account settings: %+v", c.Notifications)
	}
	if got := c.accountNotificationPrefs(42).HealthMinLoss; got != 100 {
		t.Fatalf("custom health min loss = %v", got)
	}
	if got := c.accountNotificationPrefs(7).HealthMinLoss; got != 0 {
		t.Fatalf("global fallback health min loss = %v", got)
	}

	before := c.AccountPrefs
	s = loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.setAccountPrefs(42, nil) })
	c = loadSettings(path, testLogger()).Get()
	if _, ok := c.AccountPrefs[42]; ok {
		t.Fatalf("removed account settings still present: %+v", c.AccountPrefs)
	}
	if len(before) != 1 {
		t.Fatalf("previous snapshot map was mutated: %+v", before)
	}
}

func TestDisabledAccountPrefsPersistUntilReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	saved := AccountSettings{
		Notifications: AccountNotificationPrefs{Health: false, HealthMinLoss: 35, IdleSeconds: defaultIdleSeconds},
		Display:       AccountDisplayPrefs{Health: false, Current: true},
		ShowHistory:   false,
	}
	s.Update(func(c *Config) { c.setDisabledAccountPrefs(42, &saved) })

	c := loadSettings(path, testLogger()).Get()
	if got, ok := c.DisabledAccountPrefs[42]; !ok || got != saved {
		t.Fatalf("disabled settings round trip = %+v, ok = %v; want %+v", got, ok, saved)
	}
	if _, ok := c.AccountPrefs[42]; ok {
		t.Fatal("disabled settings are active")
	}

	s.Update(func(c *Config) { c.setAccountPrefs(42, &saved) })
	c = loadSettings(path, testLogger()).Get()
	if _, ok := c.DisabledAccountPrefs[42]; ok {
		t.Fatal("activating account settings kept a disabled copy")
	}

	s.Update(func(c *Config) { c.disableAccountPrefs(42, saved) })
	s.Update(func(c *Config) { c.resetAccountPrefs(42) })
	c = loadSettings(path, testLogger()).Get()
	if _, ok := c.AccountPrefs[42]; ok {
		t.Fatal("reset kept active account settings")
	}
	if _, ok := c.DisabledAccountPrefs[42]; ok {
		t.Fatal("reset kept disabled account settings")
	}
}

func TestParsePercent(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"0", 0, true},
		{"10", 10, true},
		{" 12.6 ", 13, true},
		{"150", 100, true},
		{"-5", 0, true},
		{"", 0, false},
		{"abc", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
	}
	for _, tc := range cases {
		if got, ok := parsePercent(tc.in); ok != tc.ok || got != tc.want {
			t.Errorf("parsePercent(%q) = %v, %v, want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseIdleSeconds(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"30", 30, true},
		{" 5 ", 5, true},
		{"0", 1, true},
		{"-5", 1, true},
		{"999999", 86400, true},
		{"12.6", 0, false},
		{"", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range cases {
		if got, ok := parseIdleSeconds(tc.in); ok != tc.ok || got != tc.want {
			t.Errorf("parseIdleSeconds(%q) = %v, %v, want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSettingsIdle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	c := load(`{"notifications":{"stamina":true}}`)
	if c.Notifications.Idle || c.Notifications.IdleSeconds != defaultIdleSeconds || c.Notifications.IdleSnooze {
		t.Fatalf("idle defaults = %+v, want off, %d seconds and snooze off", c.Notifications, defaultIdleSeconds)
	}
	if got := load(`{"notifications":{"idle_seconds":999999}}`).Notifications.IdleSeconds; got != 86400 {
		t.Fatalf("high idle seconds = %d, want 86400", got)
	}
	if got := load(`{"notifications":{"idle_seconds":0}}`).Notifications.IdleSeconds; got != 1 {
		t.Fatalf("low idle seconds = %d, want 1", got)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Notifications.Idle = true
		c.Notifications.IdleSeconds = 45
		c.Notifications.IdleSnooze = true
	})
	c = loadSettings(path, testLogger()).Get()
	if !c.Notifications.Idle || c.Notifications.IdleSeconds != 45 || !c.Notifications.IdleSnooze {
		t.Fatalf("round trip idle = %+v", c.Notifications)
	}
}

func TestSettingsSpawnAlertsDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	wantDefault := defaultSilencedSpawns()
	if !slices.Equal(wantDefault, []string{"group:Tree Stash", "group:Tree Seed"}) {
		t.Fatalf("default spawn filter = %v", wantDefault)
	}
	c := load(`{"version":4,"notifications":{"stamina":true}}`)
	if c.Notifications.Spawns || !slices.Equal(c.Notifications.SilencedSpawns, wantDefault) {
		t.Fatalf("old config spawn defaults = %+v, want off with tree stashes and seeds silenced", c.Notifications)
	}
	// A fresh config also defaults spawn alerts off with the same filter.
	fresh := loadSettings(filepath.Join(t.TempDir(), "fresh.json"), testLogger()).Get()
	if fresh.Notifications.Spawns || !slices.Equal(fresh.Notifications.SilencedSpawns, wantDefault) {
		t.Fatalf("fresh spawn defaults = %+v", fresh.Notifications)
	}
	// An explicit empty filter keeps every spawn enabled after a restart.
	if got := load(`{"version":6,"notifications":{"silenced_spawns":[]}}`).Notifications.SilencedSpawns; len(got) != 0 {
		t.Fatalf("explicit empty spawn filter = %v", got)
	}

	c = load(`{"version":4,"account_prefs":{"42":{"notifications":{"health":false},"display":{"health":false}}}}`)
	v := c.AccountPrefs[42].Notifications
	if v.Spawns {
		t.Fatalf("account spawn master = %+v, want off", v)
	}
	if v.Health {
		t.Fatalf("existing account notification changed: %+v", v)
	}

	c = load(`{"version":5,"notifications":{"spawns":false,"silenced_spawns":["group:Geode","placeable:900127194"]}}`)
	if c.Notifications.Spawns || len(c.Notifications.SilencedSpawns) != 2 ||
		c.Notifications.SilencedSpawns[0] != "group:Geode" || c.Notifications.SilencedSpawns[1] != "placeable:900127194" {
		t.Fatalf("spawn settings = %+v", c.Notifications)
	}
}

func TestSettingsNotifyCooldownDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	// Old configs without the field get the default seconds.
	if got := load(`{"version":5,"notifications":{"stamina":true}}`).Notifications.NotifyCooldownSeconds; got != defaultNotifyCooldownSeconds {
		t.Fatalf("old config cooldown = %d, want %d", got, defaultNotifyCooldownSeconds)
	}
	if fresh := loadSettings(filepath.Join(t.TempDir(), "fresh.json"), testLogger()).Get(); fresh.Notifications.NotifyCooldownSeconds != defaultNotifyCooldownSeconds {
		t.Fatalf("fresh cooldown = %d, want %d", fresh.Notifications.NotifyCooldownSeconds, defaultNotifyCooldownSeconds)
	}
	if got := load(`{"version":6,"notifications":{"notify_cooldown_seconds":0}}`).Notifications.NotifyCooldownSeconds; got != 0 {
		t.Fatalf("explicit zero cooldown = %d", got)
	}
	if got := load(`{"version":6,"notifications":{"notify_cooldown_seconds":30}}`).Notifications.NotifyCooldownSeconds; got != 30 {
		t.Fatalf("saved cooldown = %d", got)
	}
	if got := load(`{"version":6,"notifications":{"notify_cooldown_seconds":-5}}`).Notifications.NotifyCooldownSeconds; got != 0 {
		t.Fatalf("negative cooldown = %d, want 0", got)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Notifications.NotifyCooldownSeconds = 45 })
	if got := loadSettings(path, testLogger()).Get().Notifications.NotifyCooldownSeconds; got != 45 {
		t.Fatalf("cooldown round trip = %d", got)
	}
	if got, ok := parseNotifyCooldownSeconds(" 20 "); !ok || got != 20 {
		t.Fatalf("parse cooldown = %d, %v", got, ok)
	}
	if _, ok := parseNotifyCooldownSeconds("x"); ok {
		t.Fatal("parse cooldown accepted text")
	}
}

func TestSettingsIdleMigratesAccountPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"version":1,"account_prefs":{"42":{"notifications":{"health":false,"health_min_loss":25,"satiation":false,"satiation_threshold":0},"display":{"health":false,"show_current":true,"satiation":false}}}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c := loadSettings(path, testLogger()).Get()
	v := c.AccountPrefs[42]
	if v.Notifications.Idle || v.Notifications.IdleSeconds != defaultIdleSeconds || v.Notifications.IdleSnooze {
		t.Fatalf("migrated idle settings = %+v, want off, %d seconds and snooze off", v.Notifications, defaultIdleSeconds)
	}
	if v.Notifications.Satiation || v.Notifications.SatiationThreshold != 0 || v.Display.Satiation {
		t.Fatalf("migration overwrote satiation settings: %+v", v)
	}
	if c.Version != configVersion {
		t.Fatalf("migrated version = %d, want %d", c.Version, configVersion)
	}
}

func TestSettingsSatiation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	// Configs from before satiation keep the new defaults.
	c := load(`{"accounts":[],"notifications":{"stamina":true},"panel":{"opacity":0.5}}`)
	if !c.Notifications.Satiation || c.Notifications.SatiationThreshold != 10 || !c.Panel.Satiation {
		t.Fatalf("old config satiation = %+v, panel = %+v", c.Notifications, c.Panel)
	}
	if got := load(`{"notifications":{"satiation_threshold":150}}`).Notifications.SatiationThreshold; got != 100 {
		t.Fatalf("high threshold = %v, want 100", got)
	}
	if got := load(`{"notifications":{"satiation_threshold":-5}}`).Notifications.SatiationThreshold; got != 0 {
		t.Fatalf("low threshold = %v, want 0", got)
	}
	if got := load(`{"notifications":{"satiation_threshold":12.6}}`).Notifications.SatiationThreshold; got != 13 {
		t.Fatalf("fractional threshold = %v, want 13", got)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Panel.Satiation = false
		c.Notifications.Satiation = false
		c.Notifications.SatiationThreshold = 25
	})
	c = loadSettings(path, testLogger()).Get()
	if c.Panel.Satiation || c.Notifications.Satiation || c.Notifications.SatiationThreshold != 25 {
		t.Fatalf("round trip satiation = %+v, panel = %+v", c.Notifications, c.Panel)
	}
}

func TestSettingsSatiationMigratesAccountPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"account_prefs":{"42":{"notifications":{"health":false,"health_min_loss":25},"display":{"health":false,"show_current":true}}}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s := loadSettings(path, testLogger())
	v := s.Get().AccountPrefs[42]
	if !v.Display.Satiation || !v.Notifications.Satiation || v.Notifications.SatiationThreshold != 10 {
		t.Fatalf("migrated account prefs = %+v", v)
	}
	if v.Display.Health || v.Notifications.Health || !v.Display.Current {
		t.Fatalf("existing account prefs changed: %+v", v)
	}
	s.Update(func(c *Config) {
		v := c.AccountPrefs[42]
		v.Display.Satiation = false
		v.Notifications.Satiation = false
		v.Notifications.SatiationThreshold = 0
		c.AccountPrefs[42] = v
	})
	// Once saved at the current version, explicit off values survive a reload.
	reloaded := loadSettings(path, testLogger()).Get()
	if reloaded.Version != configVersion {
		t.Fatalf("saved version = %d, want %d", reloaded.Version, configVersion)
	}
	v = reloaded.AccountPrefs[42]
	if v.Display.Satiation || v.Notifications.Satiation || v.Notifications.SatiationThreshold != 0 || v.Notifications.Health || !v.Display.Current {
		t.Fatalf("explicit off account prefs after reload = %+v", v)
	}
}

func TestSettingsHealthDisplayDefaultsOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if got := loadSettings(path, testLogger()).Get().Panel.Health; got {
		t.Fatal("new config shows HP by default")
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Panel.Health = true })
	if got := loadSettings(path, testLogger()).Get().Panel.Health; !got {
		t.Fatal("explicit HP display on did not persist")
	}
}

func TestSettingsHistoryDefaultsAndMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(raw string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadSettings(path, testLogger()).Get()
	}
	old := `{"version":2,"accounts":[],"account_prefs":{"42":{"notifications":{"health":true},"display":{"show_health":true}}}}`
	c := load(old)
	if c.Version != configVersion {
		t.Fatalf("migrated version = %d, want %d", c.Version, configVersion)
	}
	if c.Panel.HistoryOpacity != defaultHistoryOpacity {
		t.Fatalf("migrated history opacity = %v, want %v", c.Panel.HistoryOpacity, defaultHistoryOpacity)
	}
	if !c.AccountPrefs[42].ShowHistory {
		t.Fatalf("migrated account history = %+v, want shown", c.AccountPrefs[42])
	}
	if got := load(`{"version":3,"panel":{"history_opacity":0.1}}`).Panel.HistoryOpacity; got != 0.35 {
		t.Fatalf("low history opacity = %v, want 0.35", got)
	}
	if got := load(`{"version":3,"panel":{"history_opacity":1.5}}`).Panel.HistoryOpacity; got != 1 {
		t.Fatalf("high history opacity = %v, want 1", got)
	}
	if got := loadSettings(filepath.Join(t.TempDir(), "fresh.json"), testLogger()).Get().Panel.HistoryOpacity; got != defaultHistoryOpacity {
		t.Fatalf("fresh history opacity = %v, want %v", got, defaultHistoryOpacity)
	}

	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Panel.HistoryOpacity = 0.55
		v := c.AccountPrefs[42]
		v.ShowHistory = false
		c.AccountPrefs[42] = v
	})
	c = loadSettings(path, testLogger()).Get()
	if c.Panel.HistoryOpacity != 0.55 || c.AccountPrefs[42].ShowHistory {
		t.Fatalf("history settings after reload = opacity %v, account %+v", c.Panel.HistoryOpacity, c.AccountPrefs[42])
	}
}

func TestSettingsHistoryOrderDefaultsBottomAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	if !s.Get().Panel.HistoryBottomUp {
		t.Fatal("new config does not stack history from the bottom")
	}
	if err := os.WriteFile(path, []byte(`{"version":3,"panel":{"history_opacity":0.5}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c := loadSettings(path, testLogger()).Get()
	if !c.Panel.HistoryBottomUp || c.Version != configVersion {
		t.Fatalf("old config order = %v, version %d; want bottom-up at version %d", c.Panel.HistoryBottomUp, c.Version, configVersion)
	}
	s.Update(func(c *Config) { c.Panel.HistoryBottomUp = false })
	if loadSettings(path, testLogger()).Get().Panel.HistoryBottomUp {
		t.Fatal("top-down history order did not persist")
	}
	s = loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Panel.HistoryBottomUp = true })
	if !loadSettings(path, testLogger()).Get().Panel.HistoryBottomUp {
		t.Fatal("bottom-up history order did not persist")
	}
}

func TestSettingsHistoryOpenOnStartDefaultsOffAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := loadSettings(path, testLogger())
	if s.Get().Panel.HistoryOpenOnStart {
		t.Fatal("new config opens history on startup")
	}
	s.Update(func(c *Config) { c.Panel.HistoryOpenOnStart = true })
	if !loadSettings(path, testLogger()).Get().Panel.HistoryOpenOnStart {
		t.Fatal("open on startup did not persist")
	}
	s = loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Panel.HistoryOpenOnStart = false })
	if loadSettings(path, testLogger()).Get().Panel.HistoryOpenOnStart {
		t.Fatal("open on startup off did not persist")
	}
}

func TestSettingsDisplaySections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"panel":{"opacity":0.5}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c := loadSettings(path, testLogger()).Get()
	if !c.Panel.ShowCurrent || !c.Panel.ShowPassive || !c.Panel.ShowPlaceables || !c.Panel.ShowNotifyBadges || !c.Panel.ShowGameFocus {
		t.Fatalf("missing display sections = %+v, want enabled", c.Panel)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Panel.ShowCurrent = false
		c.Panel.ShowPassive = false
		c.Panel.ShowPlaceables = false
		c.Panel.ShowNotifyBadges = false
		c.Panel.ShowGameFocus = false
	})
	c = loadSettings(path, testLogger()).Get()
	if c.Panel.ShowCurrent || c.Panel.ShowPassive || c.Panel.ShowPlaceables || c.Panel.ShowNotifyBadges || c.Panel.ShowGameFocus {
		t.Fatalf("display sections round trip = %+v, want disabled", c.Panel)
	}
}
