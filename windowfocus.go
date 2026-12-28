package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

// gameWindowCandidate is one visible BitCraft window found on screen.
type gameWindowCandidate struct {
	HWND    uintptr
	PID     uint32
	Owner   string // local Windows username, lowercased, "" if unknown
	Sandbox string // Sandboxie sandbox name from the title, "" if none
}

// previewInstance is the part of a bitcraft-preview config this app reads.
// Only these fields are decoded; the file also holds encrypted passwords,
// which this struct simply does not carry.
type previewInstance struct {
	InstanceID      string `json:"instance_id"`
	LocalUsername   string `json:"local_username"`
	OverlayNickname string `json:"overlay_nickname"`
	EntityID        string `json:"entity_id"`
}

// UnmarshalJSON accepts entity_id as a string (what preview writes) or a
// bare number (hand-edited configs).
func (p *previewInstance) UnmarshalJSON(b []byte) error {
	var raw struct {
		InstanceID      string          `json:"instance_id"`
		LocalUsername   string          `json:"local_username"`
		OverlayNickname string          `json:"overlay_nickname"`
		EntityID        json.RawMessage `json:"entity_id"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	p.InstanceID = raw.InstanceID
	p.LocalUsername = raw.LocalUsername
	p.OverlayNickname = raw.OverlayNickname
	p.EntityID = ""
	if len(raw.EntityID) > 0 && string(raw.EntityID) != "null" {
		var s string
		if err := json.Unmarshal(raw.EntityID, &s); err == nil {
			p.EntityID = s
		} else {
			p.EntityID = strings.TrimSpace(string(raw.EntityID))
		}
	}
	return nil
}

type previewConfig struct {
	NativeMode struct {
		Instances []previewInstance `json:"instances"`
	} `json:"native_mode"`
}

// sandboxTitlePattern matches Sandboxie's `[#] [SandboxName] BitCraft [#]`
// title. Same pattern bitcraft-preview uses to label Sandboxie clients.
var sandboxTitlePattern = regexp.MustCompile(`\[[#\d]+\]\s+\[(.*?)\]\s+BitCraft\s+\[?[#\d]*\]?`)

func parseSandboxName(title string) string {
	m := sandboxTitlePattern.FindStringSubmatch(title)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// previewConfigPath is bitcraft-preview's packaged config location,
// %LOCALAPPDATA%\BitCraftPreview\config.json.
func previewConfigPath() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "BitCraftPreview", "config.json")
}

// loadPreviewInstances reads the preview config fresh each time so nickname
// or entity edits there apply without restarting either app.
func loadPreviewInstances() []previewInstance {
	return loadPreviewInstancesFrom(previewConfigPath())
}

func loadPreviewInstancesFrom(path string) []previewInstance {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg previewConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil
	}
	return cfg.NativeMode.Instances
}

// pickGameWindow resolves which candidate belongs to acc. Order: the
// account's manual window key, then preview's entity id, then preview's
// nickname against the player name, then a Sandboxie name equal to the
// player name, then elimination (the one window no other tracked account
// claims), then the only-window case when acc is the sole tracked account
// currently online. A step that matches windows of more than one process
// is ambiguous and counts as no match, so later steps (and ultimately the
// overlay fallback) still apply — except a manual window key, which is an
// explicit instruction: if it does not match uniquely, the result is no
// match. accounts is every tracked account, used only for elimination;
// soleOnline says acc is the only one currently online.
func pickGameWindow(acc bitcraft.Account, accounts []bitcraft.Account, instances []previewInstance, candidates []gameWindowCandidate, soleOnline bool) (gameWindowCandidate, bool) {
	byPID := make([]gameWindowCandidate, 0, len(candidates))
	seen := map[uint32]bool{}
	for _, c := range candidates {
		if c.PID == 0 || seen[c.PID] {
			continue
		}
		seen[c.PID] = true
		byPID = append(byPID, c)
	}

	match := func(pred func(gameWindowCandidate) bool) (gameWindowCandidate, bool) {
		var found gameWindowCandidate
		count := 0
		for _, c := range byPID {
			if !pred(c) {
				continue
			}
			count++
			found = c
		}
		if count == 1 {
			return found, true
		}
		return gameWindowCandidate{}, false
	}
	ownerIs := func(username string) func(gameWindowCandidate) bool {
		username = strings.TrimSpace(username)
		return func(c gameWindowCandidate) bool {
			return username != "" && strings.EqualFold(c.Owner, username)
		}
	}

	if key := strings.TrimSpace(acc.WindowKey); key != "" {
		return match(func(c gameWindowCandidate) bool {
			return strings.EqualFold(c.Owner, key) || strings.EqualFold(c.Sandbox, key)
		})
	}
	for _, inst := range instances {
		if entityMatches(inst.EntityID, acc.EntityID) {
			if c, ok := match(ownerIs(inst.LocalUsername)); ok {
				return c, true
			}
		}
	}
	for _, inst := range instances {
		if inst.OverlayNickname != "" && strings.EqualFold(strings.TrimSpace(inst.OverlayNickname), acc.Username) {
			if c, ok := match(ownerIs(inst.LocalUsername)); ok {
				return c, true
			}
		}
	}
	if c, ok := match(func(c gameWindowCandidate) bool {
		return c.Sandbox != "" && strings.EqualFold(c.Sandbox, acc.Username)
	}); ok {
		return c, true
	}
	// Elimination: windows another tracked account uniquely claims are
	// spoken for; if exactly one candidate remains, it is this account's.
	// This covers a client launched under a user no mapping names (for
	// example the main account run directly as Owner while an alt runs
	// in a preview native instance).
	claimed := map[uint32]bool{}
	for _, other := range accounts {
		if other.EntityID == acc.EntityID {
			continue
		}
		pred, ok := accountClaim(other, instances)
		if !ok {
			continue
		}
		if c, ok := match(pred); ok {
			claimed[c.PID] = true
		}
	}
	var rest []gameWindowCandidate
	for _, c := range byPID {
		if !claimed[c.PID] {
			rest = append(rest, c)
		}
	}
	if len(rest) == 1 && len(byPID) > 1 {
		return rest[0], true
	}
	if soleOnline && len(byPID) == 1 {
		return byPID[0], true
	}
	return gameWindowCandidate{}, false
}

// accountClaim returns the predicate naming other account's window by the
// same ladder's direct steps (manual key, preview entity, preview
// nickname, Sandboxie name), or false when nothing names it.
func accountClaim(other bitcraft.Account, instances []previewInstance) (func(gameWindowCandidate) bool, bool) {
	ownerIs := func(username string) func(gameWindowCandidate) bool {
		username = strings.TrimSpace(username)
		return func(c gameWindowCandidate) bool {
			return username != "" && strings.EqualFold(c.Owner, username)
		}
	}
	if key := strings.TrimSpace(other.WindowKey); key != "" {
		return func(c gameWindowCandidate) bool {
			return strings.EqualFold(c.Owner, key) || strings.EqualFold(c.Sandbox, key)
		}, true
	}
	for _, inst := range instances {
		if entityMatches(inst.EntityID, other.EntityID) {
			return ownerIs(inst.LocalUsername), true
		}
	}
	for _, inst := range instances {
		if inst.OverlayNickname != "" && strings.EqualFold(strings.TrimSpace(inst.OverlayNickname), other.Username) {
			return ownerIs(inst.LocalUsername), true
		}
	}
	if other.Username != "" {
		return func(c gameWindowCandidate) bool {
			return c.Sandbox != "" && strings.EqualFold(c.Sandbox, other.Username)
		}, true
	}
	return nil, false
}

func entityMatches(raw string, id uint64) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
		return n == id
	}
	return raw == strconv.FormatUint(id, 10)
}

// trackedWindow is one resolved game window and the account it belongs to.
type trackedWindow struct {
	accountID uint64
	window    gameWindowCandidate
}

// trackedAccountWindows resolves visible game windows in account-list order.
// Duplicate processes are omitted when more than one account maps to them.
func trackedAccountWindows(accounts []bitcraft.Account, views []bitcraft.AccountView, instances []previewInstance, candidates []gameWindowCandidate) []trackedWindow {
	onlineByID := make(map[uint64]bool, len(views))
	onlineCount := 0
	for _, v := range views {
		onlineByID[v.EntityID] = v.Online
		if v.Online {
			onlineCount++
		}
	}
	seenPID := make(map[uint32]bool, len(accounts))
	out := make([]trackedWindow, 0, len(accounts))
	for _, acc := range accounts {
		window, ok := pickGameWindow(acc, accounts, instances, candidates, onlineByID[acc.EntityID] && onlineCount == 1)
		if !ok || seenPID[window.PID] {
			continue
		}
		seenPID[window.PID] = true
		out = append(out, trackedWindow{accountID: acc.EntityID, window: window})
	}
	return out
}

// trackedGameWindows resolves visible game windows in account-list order.
// Duplicate processes are omitted when more than one account maps to them.
func trackedGameWindows(accounts []bitcraft.Account, views []bitcraft.AccountView, instances []previewInstance, candidates []gameWindowCandidate) []gameWindowCandidate {
	resolved := trackedAccountWindows(accounts, views, instances, candidates)
	out := make([]gameWindowCandidate, len(resolved))
	for i, w := range resolved {
		out[i] = w.window
	}
	return out
}

// accountByPID maps each tracked game window's process to its account.
func accountByPID(accounts []bitcraft.Account, views []bitcraft.AccountView, instances []previewInstance, candidates []gameWindowCandidate) map[uint32]uint64 {
	out := make(map[uint32]uint64, len(accounts))
	for _, w := range trackedAccountWindows(accounts, views, instances, candidates) {
		out[w.window.PID] = w.accountID
	}
	return out
}

func nextGameWindow(windows []gameWindowCandidate, activeHWND, lastHWND uintptr) (gameWindowCandidate, bool) {
	if len(windows) == 0 {
		return gameWindowCandidate{}, false
	}
	index := -1
	for i, window := range windows {
		if window.HWND == lastHWND && lastHWND != 0 {
			index = i
			break
		}
	}
	if index < 0 {
		for i, window := range windows {
			if window.HWND == activeHWND && activeHWND != 0 {
				index = i
				break
			}
		}
	}
	if index < 0 {
		return windows[0], true
	}
	return windows[(index+1)%len(windows)], true
}

func (a *App) switchGameWindows() {
	active := foregroundGameWindow()
	if active == 0 || a.hub == nil {
		return
	}
	a.switchGameWindowsFrom(active, a.hub.Accounts(), a.snap.Peek().Accounts, loadPreviewInstances(), enumerateGameWindows(), func(target gameWindowCandidate) bool {
		if shouldReleaseMiddleBeforeSwitch(target.HWND, active, a.switchWindowVK.Load()) &&
			releaseMiddleMouseButton() {
			time.Sleep(5 * time.Millisecond)
		}
		return activateGameWindow(target)
	})
}

func shouldReleaseMiddleBeforeSwitch(targetHWND, activeHWND uintptr, switchVK uint32) bool {
	return targetHWND != activeHWND && switchVK != 0 && switchVK != switchWindowMouseVK(3)
}

// activationHooks lets tests drive the foreground sequence without Win32.
type activationHooks struct {
	foreground     func() uintptr
	threadOf       func(uintptr) uint32
	currentThread  func() uint32
	raise          func(uintptr)
	setForeground  func(uintptr)
	nudge          func()
	waitForeground func(uintptr) bool
	attach         func(current, thread uint32) bool
	detach         func(current, thread uint32)
}

// activateWithHooks raises hwnd asynchronously, nudges the foreground lock
// with an Alt tap, and attaches only to the old foreground thread as a last
// resort. It never attaches to hwnd's own thread.
func activateWithHooks(hwnd uintptr, h activationHooks) bool {
	h.raise(hwnd)
	h.setForeground(hwnd)
	if h.foreground() == hwnd {
		return true
	}
	h.nudge()
	h.setForeground(hwnd)
	if h.waitForeground(hwnd) {
		return true
	}
	foreground := h.foreground()
	if foreground == hwnd {
		return true
	}
	current := h.currentThread()
	thread := h.threadOf(foreground)
	attached := thread != 0 && thread != current && h.attach(current, thread)
	h.raise(hwnd)
	h.setForeground(hwnd)
	ok := h.waitForeground(hwnd)
	if attached {
		h.detach(current, thread)
	}
	return ok
}

// switchGameWindowsFrom advances the switch cursor and activates the next
// tracked window. It does nothing unless a BitCraft window is in front.
func (a *App) switchGameWindowsFrom(active uintptr, accounts []bitcraft.Account, views []bitcraft.AccountView, instances []previewInstance, candidates []gameWindowCandidate, activate func(gameWindowCandidate) bool) {
	if active == 0 {
		return
	}
	ordered := trackedGameWindows(accounts, views, instances, candidates)
	target, ok := nextGameWindow(ordered, active, a.lastSwitchedGameHWND)
	if !ok {
		return
	}
	a.lastSwitchedGameHWND = target.HWND
	start := time.Now()
	if activate(target) {
		if a.log != nil {
			a.log.Info("switched game window", "pid", target.PID, "owner", target.Owner, "sandbox", target.Sandbox, "ms", time.Since(start).Milliseconds())
		}
		return
	}
	if a.log != nil {
		a.log.Warn("game window switch failed", "pid", target.PID, "owner", target.Owner, "sandbox", target.Sandbox, "ms", time.Since(start).Milliseconds())
	}
}
