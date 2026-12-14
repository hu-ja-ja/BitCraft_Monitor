package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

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
