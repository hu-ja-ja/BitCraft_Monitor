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
