package main

import (
	"errors"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const (
	shortcutOverlayID  = "overlay"
	shortcutSettingsID = "settings"
	shortcutHistoryID  = "history"
	shortcutLockID     = "lock"
	switchWindowID     = "switch_window"

	defaultShortcutOverlay      = "Ctrl+Alt+O"
	defaultShortcutSettings     = "Ctrl+Alt+S"
	defaultShortcutHistory      = "Ctrl+Alt+H"
	defaultShortcutLock         = "Ctrl+Alt+L"
	defaultSwitchWindowShortcut = "Mouse5"
	defaultUnlockMods           = "Ctrl"
	defaultCardFocusClick       = "Click"
	defaultCardDetachClick      = "Middle"

	modifierPollInterval = 25 * time.Millisecond
)

var shortcutIDs = [...]string{
	shortcutOverlayID, shortcutSettingsID, shortcutHistoryID, shortcutLockID,
}

// modifierComboOptions are the selectable modifier sets; "" disables a gesture.
var modifierComboOptions = []string{
	"Ctrl", "Alt", "Shift", "Ctrl+Alt", "Ctrl+Shift", "Alt+Shift", "Ctrl+Alt+Shift", "",
}

func defaultShortcuts() ShortcutsPrefs {
	return ShortcutsPrefs{
		Overlay:         defaultShortcutOverlay,
		Settings:        defaultShortcutSettings,
		History:         defaultShortcutHistory,
		Lock:            defaultShortcutLock,
		SwitchWindow:    defaultSwitchWindowShortcut,
		UnlockMods:      defaultUnlockMods,
		CardFocusClick:  defaultCardFocusClick,
		CardDetachClick: defaultCardDetachClick,
	}
}

type switchWindowHotkey struct {
	key       ui.KeyShortcut
	vk        uint32
	mods      ui.Modifiers
	button    int
	mouse     bool
	canonical string
}

func switchWindowMouseVK(button int) uint32 {
	switch button {
	case 1:
		return 0x01 // VK_LBUTTON
	case 2:
		return 0x02 // VK_RBUTTON
	case 3:
		return 0x04 // VK_MBUTTON
	case 4:
		return 0x05 // VK_XBUTTON1
	case 5:
		return 0x06 // VK_XBUTTON2
	default:
		return 0
	}
}

// switchWindowFallbackVK lets Mouse4/5 also match the keyboard's browser
// back/forward keys, which MyGo reports as KeyBack/KeyForward.
func switchWindowFallbackVK(vk uint32) uint32 {
	switch vk {
	case 0x05:
		return 0xA6 // VK_BROWSER_BACK
	case 0x06:
		return 0xA7 // VK_BROWSER_FORWARD
	default:
		return 0
	}
}

// switchWindowKeyVK maps the keyboard keys a shortcut can name to their
// Windows virtual-key codes for polling. Zero means polling cannot read it.
func switchWindowKeyVK(key ui.Key) uint32 {
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		return uint32(0x41 + int(key-ui.KeyA))
	case key >= ui.Key0 && key <= ui.Key9:
		return uint32(0x30 + int(key-ui.Key0))
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		return uint32(0x70 + int(key-ui.KeyF1))
	}
	switch key {
	case ui.KeyEnter:
		return 0x0D
	case ui.KeyEscape:
		return 0x1B
	case ui.KeyBackspace:
		return 0x08
	case ui.KeyTab:
		return 0x09
	case ui.KeySpace:
		return 0x20
	case ui.KeyDelete:
		return 0x2E
	case ui.KeyInsert:
		return 0x2D
	case ui.KeyHome:
		return 0x24
	case ui.KeyEnd:
		return 0x23
	case ui.KeyPageUp:
		return 0x21
	case ui.KeyPageDown:
		return 0x22
	case ui.KeyLeft:
		return 0x25
	case ui.KeyUp:
		return 0x26
	case ui.KeyRight:
		return 0x27
	case ui.KeyDown:
		return 0x28
	case ui.KeyMinus:
		return 0xBD
	case ui.KeyEqual:
		return 0xBB
	case ui.KeyComma:
		return 0xBC
	case ui.KeyPeriod:
		return 0xBE
	case ui.KeySlash:
		return 0xBF
	case ui.KeySemicolon:
		return 0xBA
	case ui.KeyQuote:
		return 0xDE
	case ui.KeyBracketLeft:
		return 0xDB
	case ui.KeyBracketRight:
		return 0xDD
	case ui.KeyBackslash:
		return 0xDC
	case ui.KeyBackquote:
		return 0xC0
	case ui.KeyContextMenu:
		return 0x5D
	default:
		return 0
	}
}

// recordableSwitchWindowMouse refuses a bare left, right, or middle button;
// the side buttons need no modifier.
func recordableSwitchWindowMouse(button int, mods ui.Modifiers) bool {
	if switchWindowMouseVK(button) == 0 {
		return false
	}
	return mods != 0 || button == 4 || button == 5
}

func formatSwitchWindowMouse(button int, mods ui.Modifiers) string {
	if switchWindowMouseVK(button) == 0 {
		return ""
	}
	var parts []string
	for _, m := range [...]struct {
		mod  ui.Modifiers
		name string
	}{{ui.Super, "Super"}, {ui.Ctrl, "Ctrl"}, {ui.Alt, "Alt"}, {ui.Shift, "Shift"}} {
		if mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, "Mouse"+strconv.Itoa(button)), "+")
}

func parseSwitchWindowShortcut(raw string) (switchWindowHotkey, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return switchWindowHotkey{}, true
	}
	parts := strings.Split(raw, "+")
	last := strings.TrimSpace(parts[len(parts)-1])
	if strings.HasPrefix(strings.ToLower(last), "mouse") {
		n, err := strconv.Atoi(last[len("mouse"):])
		if err != nil || switchWindowMouseVK(n) == 0 {
			return switchWindowHotkey{}, false
		}
		var mods ui.Modifiers
		for _, part := range parts[:len(parts)-1] {
			switch strings.ToLower(strings.TrimSpace(part)) {
			case "super", "win":
				mods |= ui.Super
			case "ctrl", "control":
				mods |= ui.Ctrl
			case "alt":
				mods |= ui.Alt
			case "shift":
				mods |= ui.Shift
			default:
				return switchWindowHotkey{}, false
			}
		}
		button := n
		return switchWindowHotkey{
			vk:        switchWindowMouseVK(button),
			mods:      mods,
			button:    button,
			mouse:     true,
			canonical: formatSwitchWindowMouse(button, mods),
		}, true
	}

	key, err := ui.ParseKeyShortcut(raw)
	if err != nil {
		return switchWindowHotkey{}, false
	}
	if key.Key == ui.KeyBack || key.Key == ui.KeyForward {
		button := 4
		if key.Key == ui.KeyForward {
			button = 5
		}
		return switchWindowHotkey{
			vk:        switchWindowMouseVK(button),
			mods:      key.Mods,
			button:    button,
			mouse:     true,
			canonical: formatSwitchWindowMouse(button, key.Mods),
		}, true
	}
	vk := switchWindowKeyVK(key.Key)
	if vk == 0 {
		return switchWindowHotkey{}, false
	}
	return switchWindowHotkey{key: key, vk: vk, mods: key.Mods, canonical: key.Accelerator()}, true
}

func normalizeSwitchWindowShortcut(raw, def string) string {
	if raw == "" {
		return ""
	}
	if hotkey, ok := parseSwitchWindowShortcut(raw); ok &&
		(!hotkey.mouse || recordableSwitchWindowMouse(hotkey.button, hotkey.mods)) {
		return hotkey.canonical
	}
	hotkey, _ := parseSwitchWindowShortcut(def)
	return hotkey.canonical
}

func switchWindowShortcutFromKey(key ui.KeyShortcut) string {
	if key.Key == ui.KeyBack || key.Key == ui.KeyForward {
		button := 4
		if key.Key == ui.KeyForward {
			button = 5
		}
		return formatSwitchWindowMouse(button, key.Mods)
	}
	return key.Accelerator()
}

func displaySwitchWindowShortcut(raw string) string {
	if hotkey, ok := parseSwitchWindowShortcut(raw); ok {
		if hotkey.mouse {
			return hotkey.canonical
		}
		return hotkey.key.String()
	}
	return raw
}

func defaultPlayerShortcut(index int) string {
	if index < 0 || index >= 9 {
		return ""
	}
	return "Ctrl+Alt+" + strconv.Itoa(index+1)
}

func normalizePlayerShortcuts(players map[uint64]string, accounts []bitcraft.Account) map[uint64]string {
	if len(accounts) == 0 {
		return nil
	}
	out := make(map[uint64]string, len(accounts))
	for i, acc := range accounts {
		def := defaultPlayerShortcut(i)
		raw, ok := players[acc.EntityID]
		if !ok {
			out[acc.EntityID] = def
			continue
		}
		if raw == "" {
			out[acc.EntityID] = ""
			continue
		}
		k, err := ui.ParseKeyShortcut(raw)
		if err != nil {
			out[acc.EntityID] = def
			continue
		}
		out[acc.EntityID] = k.Accelerator()
	}
	return out
}

type cardGesture struct {
	key       ui.KeyShortcut
	mods      ui.Modifiers
	vk        uint32
	button    int // Windows mouse button number, 1..5
	mouse     bool
	canonical string
}

// parseCardGesture accepts keyboard shortcuts, mouse buttons, and the old
// modifier-plus-click values saved by earlier versions.
func parseCardGesture(raw string) (cardGesture, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return cardGesture{}, true
	}
	var mouseRaw string
	last := raw
	if parts := strings.Split(raw, "+"); len(parts) > 1 {
		last = strings.TrimSpace(parts[len(parts)-1])
	}
	switch {
	case raw == "Click":
		mouseRaw = "Mouse1"
	case raw == "Middle":
		mouseRaw = "Mouse3"
	case strings.HasSuffix(raw, "+Click"):
		// Earlier versions treated any modifier-plus-click value as the
		// unlock gesture, not as a separate modifier on the button.
		mods, ok := parseModifierCombo(strings.TrimSuffix(raw, "+Click"))
		if !ok || mods == 0 {
			return cardGesture{}, false
		}
		mouseRaw = "Mouse1"
	case strings.HasSuffix(raw, "+Middle"):
		mods, ok := parseModifierCombo(strings.TrimSuffix(raw, "+Middle"))
		if !ok || mods == 0 {
			return cardGesture{}, false
		}
		mouseRaw = "Mouse3"
	case strings.HasPrefix(strings.ToLower(last), "mouse"):
		mouseRaw = raw
	}
	if mouseRaw != "" {
		hotkey, ok := parseSwitchWindowShortcut(mouseRaw)
		if !ok || !hotkey.mouse {
			return cardGesture{}, false
		}
		g := cardGesture{mods: hotkey.mods, vk: hotkey.vk, button: hotkey.button, mouse: true}
		g.canonical = formatCardGesture(g)
		return g, true
	}
	key, err := ui.ParseKeyShortcut(raw)
	if err != nil {
		return cardGesture{}, false
	}
	if key.Key == ui.KeyBack || key.Key == ui.KeyForward {
		hotkey, ok := parseSwitchWindowShortcut(switchWindowShortcutFromKey(key))
		if !ok {
			return cardGesture{}, false
		}
		g := cardGesture{mods: hotkey.mods, vk: hotkey.vk, button: hotkey.button, mouse: true}
		g.canonical = formatCardGesture(g)
		return g, true
	}
	vk := switchWindowKeyVK(key.Key)
	if vk == 0 {
		return cardGesture{}, false
	}
	g := cardGesture{key: key, mods: key.Mods, vk: vk}
	g.canonical = key.Accelerator()
	return g, true
}

func formatCardGesture(g cardGesture) string {
	if !g.mouse {
		g.key.Mods = g.mods
		return g.key.Accelerator()
	}
	if g.mods == 0 {
		switch g.button {
		case 1:
			return "Click"
		case 3:
			return "Middle"
		default:
			return formatSwitchWindowMouse(g.button, 0)
		}
	}
	return formatSwitchWindowMouse(g.button, g.mods)
}

// normalizeCardGesture canonicalizes the input stored separately from the
// temporary-unlock modifier.
func normalizeCardGesture(raw, def string) string {
	if raw == "" {
		return ""
	}
	g, ok := parseCardGesture(raw)
	if !ok {
		g, _ = parseCardGesture(def)
	}
	return formatCardGesture(g)
}

func displayCardGesture(raw string, unlockMods ui.Modifiers) string {
	g, ok := parseCardGesture(raw)
	if raw == "" || !ok {
		return raw
	}
	g.mods |= unlockMods
	if !g.mouse {
		g.key.Mods = g.mods
		return g.key.String()
	}
	button := "Mouse" + strconv.Itoa(g.button)
	switch g.button {
	case 1:
		button = locales.MouseClick()
	case 2:
		button = locales.MouseRightClick()
	case 3:
		button = locales.MouseMiddleClick()
	}
	prefix := formatSwitchWindowMouse(g.button, g.mods)
	if g.mods == 0 {
		return button
	}
	return strings.TrimSuffix(prefix, "+Mouse"+strconv.Itoa(g.button)) + "+" + button
}

func cardGestureModifiers(raw string, unlockMods ui.Modifiers) ui.Modifiers {
	g, ok := parseCardGesture(raw)
	if !ok || unlockMods == 0 {
		return 0
	}
	return g.mods | unlockMods
}

func cardGesturePollingInput(raw string, unlockMods ui.Modifiers) (uint32, ui.Modifiers) {
	g, ok := parseCardGesture(raw)
	if !ok || unlockMods == 0 {
		return 0, 0
	}
	// The three ordinary buttons are delivered to the owning window. The
	// global poll is only needed for keys and the side buttons.
	if g.mouse && g.button < 4 {
		return 0, 0
	}
	return g.vk, g.mods | unlockMods
}

func cardLayerGestureMods(raw string, unlockMods ui.Modifiers) ui.Modifiers {
	g, ok := parseCardGesture(raw)
	if !ok || !g.mouse || g.button != 1 || unlockMods == 0 {
		return 0
	}
	return g.mods | unlockMods
}

func (a *App) unlockModifiers() ui.Modifiers {
	return shortcutModifiers(shortcutStringPeek(a.unlockMods))
}

func (a *App) cardGestureMatches(raw string, button int, got ui.Modifiers) bool {
	g, ok := parseCardGesture(raw)
	if !ok || !g.mouse || g.button != button+1 {
		return false
	}
	mods := cardGestureModifiers(raw, a.unlockModifiers())
	return mods != 0 && got&(ui.Super|ui.Ctrl|ui.Alt|ui.Shift) == mods
}

func (a *App) cardFocusMatches(button int, got ui.Modifiers) bool {
	return a.cardGestureMatches(shortcutStringPeek(a.cardFocusClick), button, got)
}

func (a *App) cardDetachMatches(button int, got ui.Modifiers) bool {
	return a.cardGestureMatches(shortcutStringPeek(a.cardDetachClick), button, got)
}

func parseModifierCombo(raw string) (ui.Modifiers, bool) {
	if raw == "" {
		return 0, true
	}
	var mods ui.Modifiers
	for _, part := range strings.Split(raw, "+") {
		switch part {
		case "Ctrl":
			mods |= ui.Ctrl
		case "Alt":
			mods |= ui.Alt
		case "Shift":
			mods |= ui.Shift
		default:
			return 0, false
		}
	}
	return mods, true
}

func formatModifierCombo(mods ui.Modifiers) string {
	var parts []string
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	return strings.Join(parts, "+")
}

func normalizeModifierCombo(raw, def string) string {
	if raw == "" {
		return ""
	}
	if _, ok := parseModifierCombo(raw); !ok {
		return def
	}
	return formatModifierCombo(shortcutModifiers(raw))
}

func shortcutModifiers(raw string) ui.Modifiers {
	mods, _ := parseModifierCombo(raw)
	return mods
}

func shortcutStringGet(sig *ui.Signal[string]) string {
	if sig == nil {
		return ""
	}
	return sig.Get()
}

func shortcutStringPeek(sig *ui.Signal[string]) string {
	if sig == nil {
		return ""
	}
	return sig.Peek()
}

func shortcutFromConfig(raw string) ui.KeyShortcut {
	k, err := ui.ParseKeyShortcut(raw)
	if err != nil {
		return ui.KeyShortcut{}
	}
	return k
}

// normalizeShortcuts keeps cleared shortcuts empty, canonicalizes valid ones,
// and resets unreadable values to their default.
func normalizeShortcuts(sp *ShortcutsPrefs, path string, log *slog.Logger) {
	if sp == nil {
		return
	}
	fix := func(raw, def string) string {
		if raw == "" {
			return ""
		}
		k, err := ui.ParseKeyShortcut(raw)
		if err != nil {
			if log != nil {
				log.Warn("config shortcut is invalid", "path", path, "shortcut", raw, "err", err)
			}
			return def
		}
		return k.Accelerator()
	}
	sp.Overlay = fix(sp.Overlay, defaultShortcutOverlay)
	sp.Settings = fix(sp.Settings, defaultShortcutSettings)
	sp.History = fix(sp.History, defaultShortcutHistory)
	sp.Lock = fix(sp.Lock, defaultShortcutLock)
	sp.SwitchWindow = normalizeSwitchWindowShortcut(sp.SwitchWindow, defaultSwitchWindowShortcut)
	sp.UnlockMods = normalizeModifierCombo(sp.UnlockMods, defaultUnlockMods)
	sp.CardFocusClick = normalizeCardGesture(sp.CardFocusClick, defaultCardFocusClick)
	sp.CardDetachClick = normalizeCardGesture(sp.CardDetachClick, defaultCardDetachClick)
}

func shortcutSignalGet(sig *ui.Signal[ui.KeyShortcut]) ui.KeyShortcut {
	if sig == nil {
		return ui.KeyShortcut{}
	}
	return sig.Get()
}

func shortcutSignalPeek(sig *ui.Signal[ui.KeyShortcut]) ui.KeyShortcut {
	if sig == nil {
		return ui.KeyShortcut{}
	}
	return sig.Peek()
}

func (a *App) shortcutSignal(id string) *ui.Signal[ui.KeyShortcut] {
	switch id {
	case shortcutOverlayID:
		return a.shortcutOverlay
	case shortcutSettingsID:
		return a.shortcutSettings
	case shortcutHistoryID:
		return a.shortcutHistory
	case shortcutLockID:
		return a.shortcutLock
	}
	return nil
}

type shortcutBinding struct {
	id  string
	sig *ui.Signal[ui.KeyShortcut]
	run func()
}

func (a *App) shortcutActions() []shortcutBinding {
	return []shortcutBinding{
		{shortcutOverlayID, a.shortcutOverlay, a.toggleOverlay},
		{shortcutSettingsID, a.shortcutSettings, a.openSettings},
		{shortcutHistoryID, a.shortcutHistory, a.openNotifyHistory},
		{shortcutLockID, a.shortcutLock, a.toggleLock},
	}
}

func newHotkeyErrorSignals() map[string]*ui.Signal[string] {
	out := make(map[string]*ui.Signal[string], len(shortcutIDs))
	for _, id := range shortcutIDs {
		out[id] = ui.NewSignal("")
	}
	return out
}

func playerErrorID(accountID uint64) string {
	return "player:" + strconv.FormatUint(accountID, 10)
}

func (a *App) syncPlayerShortcuts(accounts []bitcraft.AccountView) {
	if a.playerShortcuts == nil {
		a.playerShortcuts = map[uint64]*ui.Signal[ui.KeyShortcut]{}
	}
	var cfgPlayers map[uint64]string
	cfgLoaded := false
	for i, v := range accounts {
		if a.playerShortcuts[v.EntityID] != nil {
			continue
		}
		if a.cfg != nil && !cfgLoaded {
			cfgPlayers = a.cfg.Get().Shortcuts.Players
			cfgLoaded = true
		}
		raw, ok := cfgPlayers[v.EntityID]
		if !ok {
			raw = defaultPlayerShortcut(i)
		}
		a.playerShortcuts[v.EntityID] = ui.NewSignal(shortcutFromConfig(raw))
	}
	if len(a.playerShortcuts) == len(accounts) {
		return
	}
	seen := make(map[uint64]bool, len(accounts))
	for _, v := range accounts {
		seen[v.EntityID] = true
	}
	for id := range a.playerShortcuts {
		if !seen[id] {
			delete(a.playerShortcuts, id)
		}
	}
}

func (a *App) playerShortcutSignal(id uint64) *ui.Signal[ui.KeyShortcut] {
	if a.playerShortcuts == nil {
		return nil
	}
	return a.playerShortcuts[id]
}

func playerAccountIDs(accounts []bitcraft.AccountView) []uint64 {
	out := make([]uint64, len(accounts))
	for i, v := range accounts {
		out[i] = v.EntityID
	}
	return out
}

func samePlayerAccountIDs(ids []uint64, accounts []bitcraft.AccountView) bool {
	if len(ids) != len(accounts) {
		return false
	}
	for i, v := range accounts {
		if ids[i] != v.EntityID {
			return false
		}
	}
	return true
}

func (a *App) playerShortcutValues() map[uint64]string {
	if a.cfg == nil || a.accounts == nil {
		return nil
	}
	accounts := a.accounts.Peek()
	if len(accounts) == 0 {
		return nil
	}
	cfgPlayers := a.cfg.Get().Shortcuts.Players
	out := make(map[uint64]string, len(accounts))
	for i, acc := range accounts {
		sig := a.playerShortcuts[acc.EntityID]
		if sig == nil {
			raw, ok := cfgPlayers[acc.EntityID]
			if !ok {
				raw = defaultPlayerShortcut(i)
			}
			out[acc.EntityID] = raw
			continue
		}
		out[acc.EntityID] = shortcutSignalPeek(sig).Accelerator()
	}
	return out
}

func (a *App) hotkeyErrorSignal(id string) *ui.Signal[string] {
	if a.hotkeyErrors == nil {
		a.hotkeyErrors = newHotkeyErrorSignals()
	}
	sig, ok := a.hotkeyErrors[id]
	if !ok {
		sig = ui.NewSignal("")
		a.hotkeyErrors[id] = sig
	}
	return sig
}

func (a *App) hotkeyErrorText(id string) string {
	raw := a.hotkeyErrorGet(id)
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "\n")
	for i, acc := range parts {
		parts[i] = locales.ShortcutUnavailable(acc)
	}
	return strings.Join(parts, "\n")
}

func (a *App) hotkeyErrorGet(id string) string {
	if a.hotkeyErrors == nil {
		return ""
	}
	if sig := a.hotkeyErrors[id]; sig != nil {
		return sig.Get()
	}
	return ""
}

func (a *App) shortcutsAreDefault() bool {
	def := defaultShortcuts()
	if shortcutSignalGet(a.shortcutOverlay).Accelerator() != def.Overlay ||
		shortcutSignalGet(a.shortcutSettings).Accelerator() != def.Settings ||
		shortcutSignalGet(a.shortcutHistory).Accelerator() != def.History ||
		shortcutSignalGet(a.shortcutLock).Accelerator() != def.Lock ||
		shortcutStringGet(a.switchWindowShortcut) != def.SwitchWindow ||
		shortcutStringGet(a.unlockMods) != def.UnlockMods ||
		shortcutStringGet(a.cardFocusClick) != def.CardFocusClick ||
		shortcutStringGet(a.cardDetachClick) != def.CardDetachClick {
		return false
	}
	if a.settingsAccounts != nil {
		for i, acc := range a.settingsAccounts.Get() {
			sig := a.playerShortcutSignal(acc.EntityID)
			if sig == nil || shortcutSignalGet(sig).Accelerator() != defaultPlayerShortcut(i) {
				return false
			}
		}
	}
	return true
}

func (a *App) resetShortcuts() {
	def := defaultShortcuts()
	if a.shortcutOverlay != nil {
		a.shortcutOverlay.Set(shortcutFromConfig(def.Overlay))
	}
	if a.shortcutSettings != nil {
		a.shortcutSettings.Set(shortcutFromConfig(def.Settings))
	}
	if a.shortcutHistory != nil {
		a.shortcutHistory.Set(shortcutFromConfig(def.History))
	}
	if a.shortcutLock != nil {
		a.shortcutLock.Set(shortcutFromConfig(def.Lock))
	}
	if a.switchWindowShortcut != nil {
		a.switchWindowShortcut.Set(def.SwitchWindow)
	}
	if a.unlockMods != nil {
		a.unlockMods.Set(def.UnlockMods)
	}
	if a.cardFocusClick != nil {
		a.cardFocusClick.Set(def.CardFocusClick)
	}
	if a.cardDetachClick != nil {
		a.cardDetachClick.Set(def.CardDetachClick)
	}
	if a.accounts != nil {
		accounts := a.accounts.Peek()
		a.syncPlayerShortcuts(accounts)
		for i, v := range accounts {
			if sig := a.playerShortcutSignal(v.EntityID); sig != nil {
				sig.Set(shortcutFromConfig(defaultPlayerShortcut(i)))
			}
		}
	}
	a.applyHotkeys()
	a.persistPrefsSoon()
}

func (a *App) cardLayerHeldGet() bool {
	return a.cardLayerHeld != nil && a.cardLayerHeld.Get()
}

func (a *App) setCardLayerHeld(held bool) {
	if a.cardLayerHeld != nil && a.cardLayerHeld.Peek() != held {
		a.cardLayerHeld.Set(held)
	}
}

func recordableShortcut(k ui.KeyShortcut) bool {
	if k.IsZero() || k.Accelerator() == "" {
		return false
	}
	if k.Key >= ui.KeyF1 && k.Key <= ui.KeyF12 {
		return true
	}
	return k.Mods&^ui.Shift != 0
}

// validateShortcut rejects a shortcut already used by another global action.
func (a *App) validateShortcut(id string, k ui.KeyShortcut) error {
	return a.validateShortcutAgainst(id, 0, k)
}

func (a *App) validatePlayerShortcut(accountID uint64, k ui.KeyShortcut) error {
	return a.validateShortcutAgainst("", accountID, k)
}

func (a *App) validateSwitchWindowShortcut(raw string) error {
	hotkey, ok := parseSwitchWindowShortcut(raw)
	if !ok || hotkey.canonical == "" {
		return nil
	}
	for _, action := range a.shortcutActions() {
		if switchWindowShortcutFromKey(shortcutSignalPeek(action.sig)) == hotkey.canonical {
			return errors.New(locales.ShortcutConflict())
		}
	}
	for _, sig := range a.playerShortcuts {
		if sig != nil && switchWindowShortcutFromKey(sig.Peek()) == hotkey.canonical {
			return errors.New(locales.ShortcutConflict())
		}
	}
	for _, rawGesture := range []string{shortcutStringPeek(a.cardFocusClick), shortcutStringPeek(a.cardDetachClick)} {
		if a.cardGestureAccelerator(rawGesture) == hotkey.canonical {
			return errors.New(locales.ShortcutConflict())
		}
	}
	return nil
}

func cardGestureAcceleratorWith(raw string, unlockMods ui.Modifiers) string {
	g, ok := parseCardGesture(raw)
	if !ok || unlockMods == 0 {
		return ""
	}
	g.mods |= unlockMods
	if g.mouse {
		return formatSwitchWindowMouse(g.button, g.mods)
	}
	return switchWindowShortcutFromKey(ui.KeyShortcut{Mods: g.mods, Key: g.key.Key})
}

func (a *App) cardGestureAccelerator(raw string) string {
	return cardGestureAcceleratorWith(raw, a.unlockModifiers())
}

func (a *App) cardGestureAcceleratorConflicts(acc string) bool {
	if acc == "" {
		return false
	}
	for _, action := range a.shortcutActions() {
		if switchWindowShortcutFromKey(shortcutSignalPeek(action.sig)) == acc {
			return true
		}
	}
	for _, sig := range a.playerShortcuts {
		if sig != nil && switchWindowShortcutFromKey(sig.Peek()) == acc {
			return true
		}
	}
	return normalizeSwitchWindowShortcut(shortcutStringPeek(a.switchWindowShortcut), defaultSwitchWindowShortcut) == acc
}

func (a *App) unlockModsAllowed(raw string) bool {
	mods, ok := parseModifierCombo(raw)
	if !ok {
		return false
	}
	if mods == 0 {
		return true
	}
	focus := cardGestureAcceleratorWith(shortcutStringPeek(a.cardFocusClick), mods)
	detach := cardGestureAcceleratorWith(shortcutStringPeek(a.cardDetachClick), mods)
	if focus != "" && focus == detach {
		return false
	}
	return !a.cardGestureAcceleratorConflicts(focus) && !a.cardGestureAcceleratorConflicts(detach)
}

func (a *App) validateCardGesture(id string, g cardGesture) error {
	unlockMods := a.unlockModifiers()
	acc := cardGestureAcceleratorWith(g.canonical, unlockMods)
	other := shortcutStringPeek(a.cardDetachClick)
	if id == shortcutOverlayID+"-detach" {
		other = shortcutStringPeek(a.cardFocusClick)
	}
	if acc == "" {
		if unlockMods == 0 && g.canonical != "" && g.canonical == normalizeCardGesture(other, "") {
			return errors.New(locales.ShortcutConflict())
		}
		return nil
	}
	if a.cardGestureAcceleratorConflicts(acc) || cardGestureAcceleratorWith(other, unlockMods) == acc {
		return errors.New(locales.ShortcutConflict())
	}
	return nil
}

func (a *App) validateShortcutAgainst(ignoreID string, ignoreAccount uint64, k ui.KeyShortcut) error {
	acc := switchWindowShortcutFromKey(k)
	if acc == "" {
		return nil
	}
	for _, other := range shortcutIDs {
		if other == ignoreID {
			continue
		}
		if switchWindowShortcutFromKey(shortcutSignalPeek(a.shortcutSignal(other))) == acc {
			return errors.New(locales.ShortcutConflict())
		}
	}
	if a.switchWindowShortcut != nil && ignoreID != switchWindowID &&
		normalizeSwitchWindowShortcut(a.switchWindowShortcut.Peek(), defaultSwitchWindowShortcut) == acc {
		return errors.New(locales.ShortcutConflict())
	}
	for id, sig := range a.playerShortcuts {
		if id == ignoreAccount || sig == nil {
			continue
		}
		if switchWindowShortcutFromKey(sig.Peek()) == acc {
			return errors.New(locales.ShortcutConflict())
		}
	}
	for _, rawGesture := range []string{shortcutStringPeek(a.cardFocusClick), shortcutStringPeek(a.cardDetachClick)} {
		if a.cardGestureAccelerator(rawGesture) == acc {
			return errors.New(locales.ShortcutConflict())
		}
	}
	return nil
}

func (a *App) registerGlobalHotkey(acc string, fn func()) error {
	if a.hotkeyRegister != nil {
		return a.hotkeyRegister(acc, fn)
	}
	return mygo.GlobalShortcut.Register(acc, fn)
}

func (a *App) unregisterGlobalHotkey(acc string) {
	if a.hotkeyUnregister != nil {
		a.hotkeyUnregister(acc)
		return
	}
	mygo.GlobalShortcut.Unregister(acc)
}

func (a *App) unregisterHotkeys() {
	for _, acc := range a.registeredHotkeys {
		a.unregisterGlobalHotkey(acc)
	}
	a.registeredHotkeys = nil
}

// applyHotkeys re-registers the global shortcuts from the current signals.
func (a *App) applyHotkeys() {
	var players []bitcraft.AccountView
	if a.accounts != nil {
		players = a.accounts.Peek()
	}
	a.syncPlayerShortcuts(players)
	a.hotkeyPlayerIDs = playerAccountIDs(players)
	a.unregisterHotkeys()
	if a.hotkeyErrors == nil {
		a.hotkeyErrors = newHotkeyErrorSignals()
	}
	for _, sig := range a.hotkeyErrors {
		sig.Set("")
	}
	failures := map[string][]string{}
	fail := func(id, acc string, err error) {
		if a.log != nil {
			a.log.Warn("global shortcut unavailable", "key", acc, "err", err)
		}
		if !strings.Contains(strings.Join(failures[id], "\n"), acc) {
			failures[id] = append(failures[id], acc)
		}
	}
	a.switchWindowVK.Store(0)
	a.switchWindowMods.Store(0)
	unlockMods := a.unlockModifiers()
	a.unlockMask.Store(uint32(unlockMods))
	a.cardLayerFocusMask.Store(uint32(cardLayerGestureMods(shortcutStringPeek(a.cardFocusClick), unlockMods)))
	a.cardLayerDetachMask.Store(uint32(cardLayerGestureMods(shortcutStringPeek(a.cardDetachClick), unlockMods)))
	focusVK, focusMods := cardGesturePollingInput(shortcutStringPeek(a.cardFocusClick), unlockMods)
	detachVK, detachMods := cardGesturePollingInput(shortcutStringPeek(a.cardDetachClick), unlockMods)
	if a.hotkeysRecording {
		focusVK, focusMods, detachVK, detachMods = 0, 0, 0, 0
	}
	a.cardFocusVK.Store(focusVK)
	a.cardFocusMods.Store(uint32(focusMods))
	a.cardDetachVK.Store(detachVK)
	a.cardDetachMods.Store(uint32(detachMods))
	if !a.hotkeysRecording {
		for _, v := range players {
			sig := a.playerShortcutSignal(v.EntityID)
			if sig == nil {
				continue
			}
			acc := shortcutSignalPeek(sig).Accelerator()
			if acc == "" {
				continue
			}
			accountID := v.EntityID
			if err := a.registerGlobalHotkey(acc, func() { a.focusGame(accountID) }); err != nil {
				fail(playerErrorID(accountID), acc, err)
			} else {
				a.registeredHotkeys = append(a.registeredHotkeys, acc)
			}
		}
		for _, b := range a.shortcutActions() {
			acc := shortcutSignalPeek(b.sig).Accelerator()
			if acc == "" {
				continue
			}
			run := b.run
			if err := a.registerGlobalHotkey(acc, run); err != nil {
				fail(b.id, acc, err)
			} else {
				a.registeredHotkeys = append(a.registeredHotkeys, acc)
			}
		}
		if a.switchWindowShortcut != nil {
			if hotkey, ok := parseSwitchWindowShortcut(a.switchWindowShortcut.Peek()); ok && hotkey.vk != 0 {
				a.switchWindowVK.Store(hotkey.vk)
				a.switchWindowMods.Store(uint32(hotkey.mods))
			}
		}
	}
	for id, accs := range failures {
		a.hotkeyErrorSignal(id).Set(strings.Join(accs, "\n"))
	}
}

func (a *App) beginShortcutRecording(id string, stop func()) {
	a.shortcutRecorderID = id
	a.stopShortcutRecorder = stop
	a.setHotkeysRecording(true)
}

func (a *App) endShortcutRecording(id string) {
	if a.shortcutRecorderID == id {
		a.shortcutRecorderID = ""
		a.stopShortcutRecorder = nil
	}
	a.setHotkeysRecording(false)
}

func (a *App) stopShortcutRecording() {
	stop := a.stopShortcutRecorder
	a.shortcutRecorderID = ""
	a.stopShortcutRecorder = nil
	if stop != nil {
		stop()
	}
	a.setHotkeysRecording(false)
}

// setHotkeysRecording pauses global shortcuts while a recorder captures keys,
// so a shortcut can be recorded even when another app action owns it.
func (a *App) setHotkeysRecording(recording bool) {
	if a.hotkeysRecording == recording {
		return
	}
	a.hotkeysRecording = recording
	if recording {
		a.unregisterHotkeys()
		a.switchWindowVK.Store(0)
		a.switchWindowMods.Store(0)
		a.cardFocusVK.Store(0)
		a.cardFocusMods.Store(0)
		a.cardDetachVK.Store(0)
		a.cardDetachMods.Store(0)
	} else {
		a.applyHotkeys()
	}
}

func switchWindowModifiersHeld(mods ui.Modifiers) bool {
	return mods == 0 || modifierComboHeld(mods)
}

// switchWindowTrigger fires on a press recorded since the previous poll or on
// a rising edge. A physical press that starts and ends, or repeats, between
// two polls still counts once; holding the input alone does not repeat it.
func switchWindowTrigger(down, pressed, lastDown bool) bool {
	return pressed || down && !lastDown
}

func (a *App) switchWindowInput() (down, pressed bool) {
	vk := a.switchWindowVK.Load()
	if vk == 0 {
		return false, false
	}
	down, pressed = switchWindowKeyState(vk)
	if (down || pressed) && !switchWindowModifiersHeld(ui.Modifiers(a.switchWindowMods.Load())) {
		return false, false
	}
	return down, pressed
}

func cardGestureInputStateFrom(readKey func(uint32) (bool, bool), modifiersHeld func(ui.Modifiers) bool, vk uint32, mods ui.Modifiers) (down, pressed bool) {
	if vk == 0 {
		return false, false
	}
	down, pressed = readKey(vk)
	if !modifiersHeld(mods) {
		return false, false
	}
	return down, pressed
}

func cardGestureInputState(vk uint32, mods ui.Modifiers) (down, pressed bool) {
	return cardGestureInputStateFrom(switchWindowKeyState, modifierComboMatches, vk, mods)
}

// pollHeldModifier watches unlock and left-drag modifiers, and polls keyboard
// card inputs and window-switch buttons system-wide.
func (a *App) pollHeldModifier() {
	// GetAsyncKeyState's pressed-since-last-call bit is per calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ticker := time.NewTicker(modifierPollInterval)
	defer ticker.Stop()
	inputTrigger := make(chan func(), 8)
	queue := func(fn func()) {
		select {
		case inputTrigger <- fn:
		default:
		}
	}
	go func() {
		for {
			select {
			case <-a.ctx.Done():
				return
			case fn := <-inputTrigger:
				mygo.RunOnMain(fn)
			}
		}
	}()
	lastUnlock, lastLayer := false, false
	lastSwitch := false
	lastFocus, lastDetach := false, false
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			switchDown, switchPressed := a.switchWindowInput()
			if switchWindowTrigger(switchDown, switchPressed, lastSwitch) {
				queue(a.switchGameWindows)
			}
			lastSwitch = switchDown

			focusDown, focusPressed := cardGestureInputState(
				a.cardFocusVK.Load(), ui.Modifiers(a.cardFocusMods.Load()))
			detachDown, detachPressed := cardGestureInputState(
				a.cardDetachVK.Load(), ui.Modifiers(a.cardDetachMods.Load()))
			focusTrigger := switchWindowTrigger(focusDown, focusPressed, lastFocus)
			detachTrigger := switchWindowTrigger(detachDown, detachPressed, lastDetach)
			if focusTrigger {
				queue(a.focusCardAtCursor)
			} else if detachTrigger {
				queue(a.toggleCardAtCursor)
			}
			lastFocus, lastDetach = focusDown, detachDown

			unlockHeld := modifierComboHeld(ui.Modifiers(a.unlockMask.Load()))
			layerHeld := modifierComboHeld(ui.Modifiers(a.cardLayerFocusMask.Load())) ||
				modifierComboHeld(ui.Modifiers(a.cardLayerDetachMask.Load()))
			if unlockHeld != lastUnlock {
				lastUnlock = unlockHeld
				u := unlockHeld
				mygo.RunOnMain(func() { a.setCtrlHeld(u) })
			}
			if layerHeld != lastLayer {
				lastLayer = layerHeld
				l := layerHeld
				mygo.RunOnMain(func() { a.setCardLayerHeld(l) })
			}
		}
	}
}

func (a *App) ctrlHeldPeek() bool {
	return a.ctrlHeld != nil && a.ctrlHeld.Peek()
}

func (a *App) ctrlHeldGet() bool {
	return a.ctrlHeld != nil && a.ctrlHeld.Get()
}

func (a *App) setCtrlHeld(held bool) {
	if a.ctrlHeld == nil || a.ctrlHeld.Peek() == held {
		return
	}
	a.ctrlHeld.Set(held)
	if a.locked != nil && a.locked.Peek() {
		a.applyLock(true)
	}
}

// effectiveLockedPeek reports whether the app is locked right now, treating
// the unlock modifier held as a temporary unlock.
func (a *App) effectiveLockedPeek() bool {
	return a.locked != nil && a.locked.Peek() && !a.ctrlHeldPeek()
}

// uiLocked is the reactive form of effectiveLockedPeek for views.
func (a *App) uiLocked() bool {
	return a.locked != nil && a.locked.Get() && !a.ctrlHeldGet()
}
