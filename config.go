package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

// configVersion is bumped when a saved config needs a one-time field fill.
const configVersion = 9

const defaultSatiationThreshold = 10
const defaultIdleSeconds = 30
const defaultNotifyCooldownSeconds = 10
const defaultTravelMinDistance = 32
const defaultHistoryOpacity = 0.8

// Config is the persisted user configuration.
type Config struct {
	Version       int                        `json:"version,omitempty"`
	Accounts      []bitcraft.Account         `json:"accounts"`
	Notifications NotificationPrefs          `json:"notifications"`
	Panel         PanelPrefs                 `json:"panel"`
	AccountPrefs  map[uint64]AccountSettings `json:"account_prefs,omitempty"`
	// DisabledAccountPrefs keeps custom values while an account follows globals.
	DisabledAccountPrefs map[uint64]AccountSettings `json:"disabled_account_prefs,omitempty"`
	// DetachedAccounts are the accounts whose player cards open as separate
	// windows instead of staying in the overlay.
	DetachedAccounts []uint64       `json:"detached_accounts,omitempty"`
	Shortcuts        ShortcutsPrefs `json:"shortcuts"`
	Locale           string         `json:"locale"`
	GameLocale       string         `json:"game_locale"`
}

// ShortcutsPrefs stores global shortcut accelerators and the foreground-gated
// window-switch input, a key accelerator or Mouse1..5 chord. An empty value
// disables that shortcut.
type ShortcutsPrefs struct {
	Overlay         string            `json:"overlay"`
	Settings        string            `json:"settings"`
	History         string            `json:"history"`
	Lock            string            `json:"lock"`
	UnlockMods      string            `json:"unlock_mods"`
	CardFocusClick  string            `json:"card_focus_click"`
	CardDetachClick string            `json:"card_detach_click"`
	SwitchWindow    string            `json:"switch_window"`
	Players         map[uint64]string `json:"players,omitempty"`
}

// AccountDisplayPrefs is one account's player card display settings.
type AccountDisplayPrefs struct {
	Health           bool `json:"health"`
	Satiation        bool `json:"satiation"`
	Current          bool `json:"show_current"`
	Passive          bool `json:"show_passive"`
	Placeables       bool `json:"show_placeables"`
	NotifyBadges     bool `json:"show_notify_badges"`
	DetachedBottomUp bool `json:"detached_bottom_up"`
}

// AccountNotificationPrefs is one account's notification event settings. The
// notification click action stays global in NotificationPrefs.FocusGame.
type AccountNotificationPrefs struct {
	Stamina            bool    `json:"stamina"`
	StaminaMinUse      float64 `json:"stamina_min_use"`
	Health             bool    `json:"health"`
	HealthMinLoss      float64 `json:"health_min_loss"`
	Satiation          bool    `json:"satiation"`
	SatiationThreshold float64 `json:"satiation_threshold"`
	Passive            bool    `json:"passive"`
	Placeable          bool    `json:"placeable"`
	Active             bool    `json:"active"`
	Travel             bool    `json:"travel"`
	TravelMinDistance  int     `json:"travel_min_distance"`
	Buffs              bool    `json:"buffs"`
	Idle               bool    `json:"idle"`
	IdleSeconds        int     `json:"idle_seconds"`
	IdleSnooze         bool    `json:"idle_snooze"`
	Spawns             bool    `json:"spawns"`
}

// AccountSettings are the notification and display settings one account uses
// instead of the global ones. Its presence in AccountPrefs turns them on.
type AccountSettings struct {
	Notifications AccountNotificationPrefs `json:"notifications"`
	Display       AccountDisplayPrefs      `json:"display"`
	ShowHistory   bool                     `json:"show_history"`
}

// NotificationPrefs lets each notification kind be turned off.
type NotificationPrefs struct {
	Stamina            bool    `json:"stamina"`
	StaminaMinUse      float64 `json:"stamina_min_use"`
	Health             bool    `json:"health"`
	HealthMinLoss      float64 `json:"health_min_loss"`
	Satiation          bool    `json:"satiation"`
	SatiationThreshold float64 `json:"satiation_threshold"`
	Passive            bool    `json:"passive"`
	Placeable          bool    `json:"placeable"`
	Active             bool    `json:"active"`
	Travel             bool    `json:"travel"`
	TravelMinDistance  int     `json:"travel_min_distance"`
	Buffs              bool    `json:"buffs"`
	Idle               bool    `json:"idle"`
	IdleSeconds        int     `json:"idle_seconds"`
	IdleSnooze         bool    `json:"idle_snooze"`
	Spawns             bool    `json:"spawns"`
	// NotifyCooldownSeconds suppresses a repeat of the same notification
	// within this many seconds. Zero disables suppression.
	NotifyCooldownSeconds int `json:"notify_cooldown_seconds"`
	// SilencedSpawns holds the global spawn filter as item and group keys
	// (placeable:<id>, resource:<id>, building:<id>, group:<group>).
	SilencedSpawns []string `json:"silenced_spawns"`
	// SilencedBuffs holds the global buff filter as family and category keys
	// (buff:<category>:<slug>, category:<category>).
	SilencedBuffs []string `json:"silenced_buffs"`
	// SilencedPlaceables holds the global placeable filter as item and group
	// keys (placeable:<id>, group:<tag>).
	SilencedPlaceables []string `json:"silenced_placeables"`
	FocusGame          bool     `json:"focus_game"`
}

// PanelPrefs is the overlay's and the notification history's appearance and
// behavior.
type PanelPrefs struct {
	Opacity            float64 `json:"opacity"`
	AlwaysOnTop        bool    `json:"always_on_top"`
	Locked             bool    `json:"locked"`
	Positioned         bool    `json:"positioned"`
	Health             bool    `json:"health"`
	Satiation          bool    `json:"satiation"`
	HideOffline        bool    `json:"hide_offline"`
	Ping               bool    `json:"ping"`
	ShowCurrent        bool    `json:"show_current"`
	ShowPassive        bool    `json:"show_passive"`
	ShowPlaceables     bool    `json:"show_placeables"`
	ShowNotifyBadges   bool    `json:"show_notify_badges"`
	ShowGameFocus      bool    `json:"show_game_focus"`
	HistoryOpacity     float64 `json:"history_opacity"`
	HistoryBottomUp    bool    `json:"history_bottom_up"`
	HistoryOpenOnStart bool    `json:"history_open_on_start"`
	DetachedBottomUp   bool    `json:"detached_bottom_up"`
}

// accountNotificationPrefs returns id's custom notification settings, or the
// global ones when the account does not use custom settings.
func (c Config) accountNotificationPrefs(id uint64) AccountNotificationPrefs {
	if s, ok := c.AccountPrefs[id]; ok {
		return s.Notifications
	}
	g := c.Notifications
	return AccountNotificationPrefs{
		Stamina:            g.Stamina,
		StaminaMinUse:      g.StaminaMinUse,
		Health:             g.Health,
		HealthMinLoss:      g.HealthMinLoss,
		Satiation:          g.Satiation,
		SatiationThreshold: g.SatiationThreshold,
		Passive:            g.Passive,
		Placeable:          g.Placeable,
		Active:             g.Active,
		Travel:             g.Travel,
		TravelMinDistance:  g.TravelMinDistance,
		Buffs:              g.Buffs,
		Idle:               g.Idle,
		IdleSeconds:        g.IdleSeconds,
		IdleSnooze:         g.IdleSnooze,
		Spawns:             g.Spawns,
	}
}

// setAccountPrefs replaces id's custom settings, or removes them when v is
// nil. The map is copied so readers holding a Config keep a stable snapshot.
func (c *Config) setAccountPrefs(id uint64, v *AccountSettings) {
	if v != nil {
		c.setDisabledAccountPrefs(id, nil)
	}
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

func (c *Config) setDisabledAccountPrefs(id uint64, v *AccountSettings) {
	if v == nil {
		if _, ok := c.DisabledAccountPrefs[id]; !ok {
			return
		}
		next := make(map[uint64]AccountSettings, len(c.DisabledAccountPrefs)-1)
		for k, s := range c.DisabledAccountPrefs {
			if k != id {
				next[k] = s
			}
		}
		c.DisabledAccountPrefs = next
		return
	}
	if old, ok := c.DisabledAccountPrefs[id]; ok && old == *v {
		return
	}
	next := make(map[uint64]AccountSettings, len(c.DisabledAccountPrefs)+1)
	for k, s := range c.DisabledAccountPrefs {
		next[k] = s
	}
	next[id] = *v
	c.DisabledAccountPrefs = next
}

func (c *Config) disableAccountPrefs(id uint64, v AccountSettings) {
	c.setAccountPrefs(id, nil)
	c.setDisabledAccountPrefs(id, &v)
}

func (c *Config) resetAccountPrefs(id uint64) {
	c.setAccountPrefs(id, nil)
	c.setDisabledAccountPrefs(id, nil)
}

// setDetached adds or removes id from the detached player cards, copying the
// slice so readers holding a Config keep a stable snapshot.
func (c *Config) setDetached(id uint64, on bool) {
	next := make([]uint64, 0, len(c.DetachedAccounts)+1)
	for _, v := range c.DetachedAccounts {
		if v != id {
			next = append(next, v)
		}
	}
	if on {
		next = append(next, id)
	}
	c.DetachedAccounts = next
}

func clampAccountSettings(v AccountSettings) AccountSettings {
	v.Notifications.StaminaMinUse = clampPercent(v.Notifications.StaminaMinUse)
	v.Notifications.HealthMinLoss = clampPercent(v.Notifications.HealthMinLoss)
	v.Notifications.SatiationThreshold = clampPercent(v.Notifications.SatiationThreshold)
	v.Notifications.TravelMinDistance = clampTravelMinDistance(v.Notifications.TravelMinDistance)
	v.Notifications.IdleSeconds = clampIdleSeconds(v.Notifications.IdleSeconds)
	return v
}

// defaultSilencedBuffs starts the buff filter with only consumable buffs
// enabled; the rest stay off until the user enables them.
func defaultSilencedBuffs() []string {
	return []string{"category:work", "category:combat", "category:debuff", "category:other"}
}

// defaultSilencedSpawns starts the spawn filter with tree stashes and seeds
// silenced; the rest alert once spawn notifications are enabled.
func defaultSilencedSpawns() []string {
	return []string{"group:Tree Stash", "group:Tree Seed"}
}

// defaultSilencedPlaceables starts the placeable filter with the groups below
// Tameable Animal silenced.
func defaultSilencedPlaceables() []string {
	i := slices.Index(bitcraft.PlaceableGroupOrder, "Tameable Animal")
	if i < 0 {
		return nil
	}
	groups := bitcraft.PlaceableGroupOrder[i+1:]
	out := make([]string, 0, len(groups))
	for _, group := range groups {
		out = append(out, "group:"+group)
	}
	return out
}

func defaultConfig() Config {
	return Config{
		Version: configVersion,
		Notifications: NotificationPrefs{
			Stamina: true, Health: true, Satiation: true, SatiationThreshold: defaultSatiationThreshold,
			Passive: true, Placeable: false, Active: true, Travel: true, TravelMinDistance: defaultTravelMinDistance, Buffs: false,
			SilencedBuffs:      defaultSilencedBuffs(),
			SilencedPlaceables: defaultSilencedPlaceables(),
			IdleSeconds:        defaultIdleSeconds, FocusGame: true,
			Spawns:                false,
			SilencedSpawns:        defaultSilencedSpawns(),
			NotifyCooldownSeconds: defaultNotifyCooldownSeconds,
		},
		Panel: PanelPrefs{
			Opacity: 0.8, AlwaysOnTop: true, Satiation: true,
			ShowCurrent: true, ShowPassive: true, ShowPlaceables: true,
			ShowNotifyBadges: true, ShowGameFocus: true, HistoryOpacity: defaultHistoryOpacity,
			HistoryBottomUp: true,
		},
		Shortcuts:  defaultShortcuts(),
		GameLocale: "en",
	}
}

// settingsStore serializes config reads and writes.
type settingsStore struct {
	mu   sync.Mutex
	path string
	cfg  Config
	log  *slog.Logger
	snap atomic.Pointer[Config]
}

func loadSettings(path string, log *slog.Logger) *settingsStore {
	s := &settingsStore{path: path, cfg: defaultConfig(), log: log}
	loadedVersion := configVersion
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		var meta struct {
			Version int `json:"version"`
		}
		if json.Unmarshal(b, &meta) == nil {
			loadedVersion = meta.Version
		} else {
			loadedVersion = 0
		}
		if err := json.Unmarshal(b, &s.cfg); err != nil {
			s.warn("config unreadable; keeping a backup", err)
			if err := os.Rename(path, path+".bak"); err != nil {
				s.warn("config backup failed", err)
			}
			s.cfg = defaultConfig()
			loadedVersion = configVersion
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
	if loadedVersion < configVersion {
		if loadedVersion < 3 {
			s.cfg.Panel.HistoryOpacity = defaultHistoryOpacity
		}
		if loadedVersion < 4 {
			s.cfg.Panel.HistoryBottomUp = true
		}
		if loadedVersion < 6 {
			s.cfg.Notifications.NotifyCooldownSeconds = defaultNotifyCooldownSeconds
		}
		if loadedVersion < 7 {
			// The placeable master used to default on; keep the old default
			// from persisting as an explicit choice.
			s.cfg.Notifications.Placeable = false
		}
		if loadedVersion < 8 {
			s.cfg.Notifications.TravelMinDistance = defaultTravelMinDistance
		}
		if loadedVersion < 9 {
			s.cfg.Shortcuts.SwitchWindow = defaultSwitchWindowShortcut
		}
		for id, v := range s.cfg.AccountPrefs {
			if loadedVersion < 1 {
				v.Display.Satiation = true
				v.Notifications.Satiation = true
				v.Notifications.SatiationThreshold = defaultSatiationThreshold
			}
			if loadedVersion < 2 {
				// Idle notifications stay off by default; only seed the
				// duration that did not exist yet.
				v.Notifications.IdleSeconds = defaultIdleSeconds
			}
			if loadedVersion < 3 {
				// History preferences did not exist yet; accounts opt out.
				v.ShowHistory = true
			}
			if loadedVersion < 8 {
				v.Notifications.TravelMinDistance = defaultTravelMinDistance
			}
			s.cfg.AccountPrefs[id] = v
		}
		s.cfg.Version = configVersion
	}
	if s.cfg.Panel.HistoryOpacity < 0.35 {
		s.cfg.Panel.HistoryOpacity = 0.35
	}
	if s.cfg.Panel.HistoryOpacity > 1 {
		s.cfg.Panel.HistoryOpacity = 1
	}
	s.cfg.Notifications.StaminaMinUse = clampPercent(s.cfg.Notifications.StaminaMinUse)
	s.cfg.Notifications.HealthMinLoss = clampPercent(s.cfg.Notifications.HealthMinLoss)
	s.cfg.Notifications.SatiationThreshold = clampPercent(s.cfg.Notifications.SatiationThreshold)
	s.cfg.Notifications.TravelMinDistance = clampTravelMinDistance(s.cfg.Notifications.TravelMinDistance)
	s.cfg.Notifications.IdleSeconds = clampIdleSeconds(s.cfg.Notifications.IdleSeconds)
	s.cfg.Notifications.NotifyCooldownSeconds = clampNotifyCooldownSeconds(s.cfg.Notifications.NotifyCooldownSeconds)
	for id, v := range s.cfg.AccountPrefs {
		s.cfg.AccountPrefs[id] = clampAccountSettings(v)
	}
	for id, v := range s.cfg.DisabledAccountPrefs {
		s.cfg.DisabledAccountPrefs[id] = clampAccountSettings(v)
	}
	s.cfg.DetachedAccounts = normalizeDetachedAccounts(s.cfg.DetachedAccounts, s.cfg.Accounts)
	normalizeShortcuts(&s.cfg.Shortcuts, path, s.log)
	s.cfg.Shortcuts.Players = normalizePlayerShortcuts(s.cfg.Shortcuts.Players, s.cfg.Accounts)
	s.publishLocked()
	return s
}

// normalizeDetachedAccounts drops duplicates and accounts that are no longer
// tracked.
func normalizeDetachedAccounts(ids []uint64, accounts []bitcraft.Account) []uint64 {
	if len(ids) == 0 {
		return nil
	}
	tracked := make(map[uint64]bool, len(accounts))
	for _, acc := range accounts {
		tracked[acc.EntityID] = true
	}
	seen := make(map[uint64]bool, len(ids))
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if !tracked[id] || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// clampPercent keeps a notification percentage a whole number from 0 to 100.
func clampPercent(v float64) float64 {
	return min(max(math.Round(v), 0), 100)
}

// clampIdleSeconds keeps the idle threshold between one second and a day.
func clampIdleSeconds(v int) int {
	return min(max(v, 1), 86400)
}

// clampTravelMinDistance keeps the minimum travel distance between off (0)
// and 10000 small hex tiles.
func clampTravelMinDistance(v int) int {
	return min(max(v, 0), 10000)
}

// parseTravelMinDistance reads a typed whole number of small hex tiles.
// Non-numbers report false.
func parseTravelMinDistance(s string) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return clampTravelMinDistance(v), true
}

// clampNotifyCooldownSeconds keeps the repeat suppression between off (0)
// and one day.
func clampNotifyCooldownSeconds(v int) int {
	return min(max(v, 0), 86400)
}

// parseIdleSeconds reads a typed whole number of seconds. Non-numbers report false.
func parseIdleSeconds(s string) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return clampIdleSeconds(v), true
}

// parseNotifyCooldownSeconds reads a typed whole number of seconds. Non-numbers report false.
func parseNotifyCooldownSeconds(s string) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return clampNotifyCooldownSeconds(v), true
}

// parsePercent reads a typed percentage. Non-numbers report false.
func parsePercent(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return clampPercent(v), true
}

func (s *settingsStore) warn(msg string, err error) {
	if s.log != nil {
		s.log.Warn(msg, "path", s.path, "err", err)
	}
}

func (s *settingsStore) Get() Config {
	return *s.snap.Load()
}

func (s *settingsStore) publishLocked() {
	next := s.cfg
	s.snap.Store(&next)
}

func (s *settingsStore) Update(fn func(*Config)) {
	s.mu.Lock()
	fn(&s.cfg)
	s.saveLocked()
	s.publishLocked()
	s.mu.Unlock()
}

func (s *settingsStore) SetAccounts(accounts []bitcraft.Account) {
	s.mu.Lock()
	s.cfg.Accounts = append([]bitcraft.Account(nil), accounts...)
	s.saveLocked()
	s.publishLocked()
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
