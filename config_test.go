package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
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

func TestParseStaminaMinUse(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"20", 20, true},
		{" 12.6 ", 13, true},
		{"150", 100, true},
		{"-5", 0, true},
		{"", 0, false},
		{"abc", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
	}
	for _, tc := range cases {
		if got, ok := parseStaminaMinUse(tc.in); ok != tc.ok || got != tc.want {
			t.Errorf("parseStaminaMinUse(%q) = %v, %v, want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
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

func TestParseHealthMinLoss(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"1", 1, true},
		{" 12.6 ", 13, true},
		{"150", 100, true},
		{"-5", 0, true},
		{"0", 0, true},
		{"", 0, false},
		{"abc", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
	}
	for _, tc := range cases {
		if got, ok := parseHealthMinLoss(tc.in); ok != tc.ok || got != tc.want {
			t.Errorf("parseHealthMinLoss(%q) = %v, %v, want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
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
	if !c.Notifications.Health || c.Notifications.HealthMinLoss != 1 {
		t.Fatalf("missing health = %+v, want enabled with min loss 1", c.Notifications)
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
	if !c.Notifications.Placeable {
		t.Fatalf("placeable missing from old config = false, want default true")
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

func TestSettingsDisplaySections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"panel":{"opacity":0.5}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c := loadSettings(path, testLogger()).Get()
	if !c.Panel.ShowCurrent || !c.Panel.ShowPassive || !c.Panel.ShowPlaceables || !c.Panel.ShowNotifyBadges {
		t.Fatalf("missing display sections = %+v, want enabled", c.Panel)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) {
		c.Panel.ShowCurrent = false
		c.Panel.ShowPassive = false
		c.Panel.ShowPlaceables = false
		c.Panel.ShowNotifyBadges = false
	})
	c = loadSettings(path, testLogger()).Get()
	if c.Panel.ShowCurrent || c.Panel.ShowPassive || c.Panel.ShowPlaceables || c.Panel.ShowNotifyBadges {
		t.Fatalf("display sections round trip = %+v, want disabled", c.Panel)
	}
}
