package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

// Config is the persisted user configuration.
type Config struct {
	Accounts      []bitcraft.Account         `json:"accounts"`
	Notifications NotificationPrefs          `json:"notifications"`
	Panel         PanelPrefs                 `json:"panel"`
	AccountPrefs  map[uint64]AccountSettings `json:"account_prefs,omitempty"`
	Locale        string                     `json:"locale"`
	GameLocale    string                     `json:"game_locale"`
}

// AccountDisplayPrefs is one account's player card display settings.
type AccountDisplayPrefs struct {
	Health       bool `json:"health"`
	Current      bool `json:"show_current"`
	Passive      bool `json:"show_passive"`
	Placeables   bool `json:"show_placeables"`
	NotifyBadges bool `json:"show_notify_badges"`
}

// AccountNotificationPrefs is one account's notification event settings. The
// notification click action stays global in NotificationPrefs.FocusGame.
type AccountNotificationPrefs struct {
	Stamina       bool    `json:"stamina"`
	StaminaMinUse float64 `json:"stamina_min_use"`
	Health        bool    `json:"health"`
	HealthMinLoss float64 `json:"health_min_loss"`
	Passive       bool    `json:"passive"`
	Placeable     bool    `json:"placeable"`
	Active        bool    `json:"active"`
	Travel        bool    `json:"travel"`
}

// AccountSettings are the notification and display settings one account uses
// instead of the global ones. Its presence in AccountPrefs turns them on.
type AccountSettings struct {
	Notifications AccountNotificationPrefs `json:"notifications"`
	Display       AccountDisplayPrefs      `json:"display"`
}

// NotificationPrefs lets each notification kind be turned off.
type NotificationPrefs struct {
	Stamina       bool    `json:"stamina"`
	StaminaMinUse float64 `json:"stamina_min_use"`
	Health        bool    `json:"health"`
	HealthMinLoss float64 `json:"health_min_loss"`
	Passive       bool    `json:"passive"`
	Placeable     bool    `json:"placeable"`
	Active        bool    `json:"active"`
	Travel        bool    `json:"travel"`
	FocusGame     bool    `json:"focus_game"`
}

// PanelPrefs is the overlay's appearance and behavior.
type PanelPrefs struct {
	Opacity          float64 `json:"opacity"`
	AlwaysOnTop      bool    `json:"always_on_top"`
	Locked           bool    `json:"locked"`
	Positioned       bool    `json:"positioned"`
	Health           bool    `json:"health"`
	HideOffline      bool    `json:"hide_offline"`
	Ping             bool    `json:"ping"`
	ShowCurrent      bool    `json:"show_current"`
	ShowPassive      bool    `json:"show_passive"`
	ShowPlaceables   bool    `json:"show_placeables"`
	ShowNotifyBadges bool    `json:"show_notify_badges"`
}

// accountNotificationPrefs returns id's custom notification settings, or the
// global ones when the account does not use custom settings.
func (c Config) accountNotificationPrefs(id uint64) AccountNotificationPrefs {
	if s, ok := c.AccountPrefs[id]; ok {
		return s.Notifications
	}
	g := c.Notifications
	return AccountNotificationPrefs{
		Stamina:       g.Stamina,
		StaminaMinUse: g.StaminaMinUse,
		Health:        g.Health,
		HealthMinLoss: g.HealthMinLoss,
		Passive:       g.Passive,
		Placeable:     g.Placeable,
		Active:        g.Active,
		Travel:        g.Travel,
	}
}

// setAccountPrefs replaces id's custom settings, or removes them when v is
// nil. The map is copied so readers holding a Config keep a stable snapshot.
func (c *Config) setAccountPrefs(id uint64, v *AccountSettings) {
	if v == nil {
		if _, ok := c.AccountPrefs[id]; !ok {
			return
		}
		next := make(map[uint64]AccountSettings, len(c.AccountPrefs)-1)
		for k, s := range c.AccountPrefs {
			if k != id {
				next[k] = s
			}
		}
		c.AccountPrefs = next
		return
	}
	if old, ok := c.AccountPrefs[id]; ok && old == *v {
		return
	}
	next := make(map[uint64]AccountSettings, len(c.AccountPrefs)+1)
	for k, s := range c.AccountPrefs {
		next[k] = s
	}
	next[id] = *v
	c.AccountPrefs = next
}

func clampAccountSettings(v AccountSettings) AccountSettings {
	v.Notifications.StaminaMinUse = clampStaminaMinUse(v.Notifications.StaminaMinUse)
	v.Notifications.HealthMinLoss = clampHealthMinLoss(v.Notifications.HealthMinLoss)
	return v
}

func defaultConfig() Config {
	return Config{
		Notifications: NotificationPrefs{Stamina: true, Health: true, HealthMinLoss: 1, Passive: true, Placeable: true, Active: true, Travel: true, FocusGame: true},
		Panel: PanelPrefs{
			Opacity: 0.82, AlwaysOnTop: true, Health: true,
			ShowCurrent: true, ShowPassive: true, ShowPlaceables: true,
			ShowNotifyBadges: true,
		},
		GameLocale: "en",
	}
}

// settingsStore serializes config reads and writes.
type settingsStore struct {
	mu   sync.Mutex
	path string
	cfg  Config
	log  *slog.Logger
}

func loadSettings(path string, log *slog.Logger) *settingsStore {
	s := &settingsStore{path: path, cfg: defaultConfig(), log: log}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &s.cfg); err != nil {
			s.warn("config unreadable; keeping a backup", err)
			if err := os.Rename(path, path+".bak"); err != nil {
				s.warn("config backup failed", err)
			}
			s.cfg = defaultConfig()
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		s.warn("config read failed", err)
	}
	if s.cfg.Locale != "" && i18n.Normalize(s.cfg.Locale) == "" {
		if s.log != nil {
			s.log.Warn("config locale is not a language tag", "path", path, "locale", s.cfg.Locale)
		}
		s.cfg.Locale = ""
	}
	if s.cfg.GameLocale == "" {
		s.cfg.GameLocale = "en"
	}
	if !bitcraft.ValidGameLocale(s.cfg.GameLocale) {
		if s.log != nil {
			s.log.Warn("config game locale is not available", "path", path, "locale", s.cfg.GameLocale)
		}
		s.cfg.GameLocale = "en"
	}
	if s.cfg.Panel.Opacity < 0.35 {
		s.cfg.Panel.Opacity = 0.35
	}
	if s.cfg.Panel.Opacity > 1 {
		s.cfg.Panel.Opacity = 1
	}
	s.cfg.Notifications.StaminaMinUse = clampStaminaMinUse(s.cfg.Notifications.StaminaMinUse)
	s.cfg.Notifications.HealthMinLoss = clampHealthMinLoss(s.cfg.Notifications.HealthMinLoss)
	for id, v := range s.cfg.AccountPrefs {
		s.cfg.AccountPrefs[id] = clampAccountSettings(v)
	}
	return s
}

// clampHealthMinLoss keeps the HP notification line a whole percentage from
// 0 to 100.
func clampHealthMinLoss(v float64) float64 {
	return min(max(math.Round(v), 0), 100)
}

// parseHealthMinLoss reads a typed percentage. Non-numbers report false.
func parseHealthMinLoss(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return clampHealthMinLoss(v), true
}

// clampStaminaMinUse keeps the stamina notification threshold a whole
// percentage from 0 to 100.
func clampStaminaMinUse(v float64) float64 {
	return min(max(math.Round(v), 0), 100)
}

// parseStaminaMinUse reads a typed percentage. Non-numbers report false.
func parseStaminaMinUse(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return clampStaminaMinUse(v), true
}

func (s *settingsStore) warn(msg string, err error) {
	if s.log != nil {
		s.log.Warn(msg, "path", s.path, "err", err)
	}
}

func (s *settingsStore) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *settingsStore) Update(fn func(*Config)) {
	s.mu.Lock()
	fn(&s.cfg)
	s.saveLocked()
	s.mu.Unlock()
}

func (s *settingsStore) SetAccounts(accounts []bitcraft.Account) {
	s.mu.Lock()
	s.cfg.Accounts = append([]bitcraft.Account(nil), accounts...)
	s.saveLocked()
	s.mu.Unlock()
}

func (s *settingsStore) saveLocked() {
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		s.warn("config encode failed", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		s.warn("config directory failed", err)
		return
	}
	tmp := s.path + ".tmp"
	for attempt := 0; attempt < 3; attempt++ {
		if err := os.WriteFile(tmp, b, 0o644); err != nil {
			s.warn("config write failed", err)
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if err := os.Rename(tmp, s.path); err == nil {
			return
		} else {
			s.warn("config rename failed", err)
			time.Sleep(10 * time.Millisecond)
		}
	}
}
