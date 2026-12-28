package main

import (
	"errors"
	"log/slog"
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

	defaultShortcutOverlay  = "Ctrl+Alt+O"
	defaultShortcutSettings = "Ctrl+Alt+S"
	defaultShortcutHistory  = "Ctrl+Alt+H"
	defaultShortcutLock     = "Ctrl+Alt+L"
	defaultUnlockMods       = "Ctrl"
	defaultCardFocusClick   = "Ctrl+Click"
	defaultCardDetachClick  = "Ctrl+Middle"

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
		UnlockMods:      defaultUnlockMods,
		CardFocusClick:  defaultCardFocusClick,
		CardDetachClick: defaultCardDetachClick,
	}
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

type mouseGesture struct {
	mods   ui.Modifiers
	button int // 0 is the primary button, 2 the middle button
}

func parseMouseGesture(raw string) (mouseGesture, bool) {
	if raw == "" {
		return mouseGesture{}, true
	}
	var button int
	var modsRaw string
	switch {
	case strings.HasSuffix(raw, "+Click"):
		button, modsRaw = 0, strings.TrimSuffix(raw, "+Click")
	case strings.HasSuffix(raw, "+Middle"):
		button, modsRaw = 2, strings.TrimSuffix(raw, "+Middle")
	default:
		return mouseGesture{}, false
	}
	mods, ok := parseModifierCombo(modsRaw)
	if !ok || mods == 0 {
		return mouseGesture{}, false
	}
	return mouseGesture{mods: mods, button: button}, true
}

func formatMouseGesture(g mouseGesture) string {
	prefix := formatModifierCombo(g.mods)
	if prefix == "" {
		return ""
	}
	if g.button == 2 {
		return prefix + "+Middle"
	}
	return prefix + "+Click"
}

func normalizeMouseGesture(raw, def string) string {
	if raw == "" {
		return ""
	}
	g, ok := parseMouseGesture(raw)
	if !ok {
		return def
	}
	return formatMouseGesture(g)
}

func displayMouseGesture(raw string) string {
	g, ok := parseMouseGesture(raw)
	if raw == "" || !ok {
		return raw
	}
	button := locales.MouseClick()
	if g.button == 2 {
		button = locales.MouseMiddleClick()
	}
	return formatModifierCombo(g.mods) + "+" + button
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
	sp.UnlockMods = normalizeModifierCombo(sp.UnlockMods, defaultUnlockMods)
	sp.CardFocusClick = normalizeMouseGesture(sp.CardFocusClick, defaultCardFocusClick)
	sp.CardDetachClick = normalizeMouseGesture(sp.CardDetachClick, defaultCardDetachClick)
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
	if a.cfg != nil {
		cfgPlayers = a.cfg.Get().Shortcuts.Players
	}
	seen := make(map[uint64]bool, len(accounts))
	for i, v := range accounts {
		seen[v.EntityID] = true
		if a.playerShortcuts[v.EntityID] != nil {
			continue
		}
		raw, ok := cfgPlayers[v.EntityID]
		if !ok {
			raw = defaultPlayerShortcut(i)
		}
		a.playerShortcuts[v.EntityID] = ui.NewSignal(shortcutFromConfig(raw))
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

// cardLayerGestureMods returns the modifiers of a left-button card gesture.
// The transparent card layer exists only to keep those gestures from starting
// a window drag.
func cardLayerGestureMods(raw string) ui.Modifiers {
	g, ok := parseMouseGesture(raw)
	if !ok || g.button != 0 {
		return 0
	}
	return g.mods
}

func (a *App) mouseGestureMatches(raw string, button int, got ui.Modifiers) bool {
	g, ok := parseMouseGesture(raw)
	return ok && g.mods != 0 && g.button == button && got&(ui.Ctrl|ui.Alt|ui.Shift) == g.mods
}

func (a *App) cardFocusMatches(button int, got ui.Modifiers) bool {
	return a.mouseGestureMatches(shortcutStringPeek(a.cardFocusClick), button, got)
}

func (a *App) cardDetachMatches(button int, got ui.Modifiers) bool {
	return a.mouseGestureMatches(shortcutStringPeek(a.cardDetachClick), button, got)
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

func (a *App) validateCardFocusGesture(g mouseGesture) error {
	if formatMouseGesture(g) == shortcutStringPeek(a.cardDetachClick) {
		return errors.New(locales.ShortcutConflict())
	}
	return nil
}

func (a *App) validateCardDetachGesture(g mouseGesture) error {
	if formatMouseGesture(g) == shortcutStringPeek(a.cardFocusClick) {
		return errors.New(locales.ShortcutConflict())
	}
	return nil
}

func (a *App) validateShortcutAgainst(ignoreID string, ignoreAccount uint64, k ui.KeyShortcut) error {
	acc := k.Accelerator()
	if acc == "" {
		return nil
	}
	for _, other := range shortcutIDs {
		if other == ignoreID {
			continue
		}
		if shortcutSignalPeek(a.shortcutSignal(other)).Accelerator() == acc {
			return errors.New(locales.ShortcutConflict())
		}
	}
	for id, sig := range a.playerShortcuts {
		if id == ignoreAccount || sig == nil {
			continue
		}
		if sig.Peek().Accelerator() == acc {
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
	} else {
		a.applyHotkeys()
	}
}

// pollHeldModifier watches the configured unlock and card-gesture modifiers
// system-wide while the app runs. Locked windows are click-through and never
// see the keys themselves.
func (a *App) pollHeldModifier() {
	ticker := time.NewTicker(modifierPollInterval)
	defer ticker.Stop()
	lastUnlock, lastLayer := false, false
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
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
