package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func TestShortcutConfigDefaultsAndNormalization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if got := loadSettings(path, testLogger()).Get().Shortcuts; !reflect.DeepEqual(got, defaultShortcuts()) {
		t.Fatalf("fresh shortcuts = %+v, want %+v", got, defaultShortcuts())
	}
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":8}`)
	if got := loadSettings(path, testLogger()).Get().Shortcuts; !reflect.DeepEqual(got, defaultShortcuts()) {
		t.Fatalf("old config shortcuts = %+v, want defaults %+v", got, defaultShortcuts())
	}
	write(`{"shortcuts":{"overlay":"","settings":"Ctrl+Alt+S","history":"bad+","lock":"Ctrl+Alt+L","unlock_mods":"Alt","card_focus_click":"Ctrl+Click","card_detach_click":"bad"}}`)
	want := ShortcutsPrefs{
		Overlay: "", Settings: "Ctrl+Alt+S", History: defaultShortcutHistory, Lock: "Ctrl+Alt+L",
		SwitchWindow: defaultSwitchWindowShortcut,
		UnlockMods:   "Alt", CardFocusClick: "Click", CardDetachClick: defaultCardDetachClick,
	}
	if got := loadSettings(path, testLogger()).Get().Shortcuts; !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized shortcuts = %+v, want %+v", got, want)
	}
	write(`{"shortcuts":{"unlock_mods":"Ctrl","card_focus_click":"Ctrl+Alt+F"}}`)
	if got := loadSettings(path, testLogger()).Get().Shortcuts.CardFocusClick; got != "Ctrl+Alt+F" {
		t.Fatalf("input modifier overlapping unlock key was lost: %q", got)
	}
	write(`{"version":9,"shortcuts":{"switch_window":""}}`)
	if got := loadSettings(path, testLogger()).Get().Shortcuts.SwitchWindow; got != "" {
		t.Fatalf("cleared switch-window shortcut reloaded as %q, want empty", got)
	}
	write(`{"version":9,"shortcuts":{"switch_window":"bad"}}`)
	if got := loadSettings(path, testLogger()).Get().Shortcuts.SwitchWindow; got != defaultSwitchWindowShortcut {
		t.Fatalf("invalid switch-window shortcut reloaded as %q, want %q", got, defaultSwitchWindowShortcut)
	}
	write(`{"version":9,"shortcuts":{"switch_window":"alt+mouse5"}}`)
	if got := loadSettings(path, testLogger()).Get().Shortcuts.SwitchWindow; got != "Alt+Mouse5" {
		t.Fatalf("normalized switch-window shortcut = %q, want Alt+Mouse5", got)
	}
	write(`{"shortcuts":{"unlock_mods":"","card_focus_click":"","card_detach_click":""}}`)
	if got := loadSettings(path, testLogger()).Get().Shortcuts; got.UnlockMods != "" || got.CardFocusClick != "" || got.CardDetachClick != "" {
		t.Fatalf("disabled gestures reloaded as %+v, want empty", got)
	}
	s := loadSettings(path, testLogger())
	s.Update(func(c *Config) { c.Shortcuts.Overlay = "" })
	if got := loadSettings(path, testLogger()).Get().Shortcuts.Overlay; got != "" {
		t.Fatalf("cleared overlay shortcut reloaded as %q, want empty", got)
	}

	accounts := []bitcraft.Account{{EntityID: 7}, {EntityID: 8}, {EntityID: 9}}
	gotPlayers := normalizePlayerShortcuts(map[uint64]string{
		7: "", 8: "bad", 9: "Ctrl+Alt+Q",
	}, accounts)
	if gotPlayers[7] != "" || gotPlayers[8] != defaultPlayerShortcut(1) || gotPlayers[9] != "Ctrl+Alt+Q" {
		t.Fatalf("normalized players = %+v", gotPlayers)
	}
	if got := normalizePlayerShortcuts(map[uint64]string{99: "Ctrl+Alt+Q"}, accounts); got[7] != "Ctrl+Alt+1" || got[8] != "Ctrl+Alt+2" || got[9] != "Ctrl+Alt+3" {
		t.Fatalf("default players = %+v", got)
	}
}

func TestSwitchWindowShortcutParseFormatAndDisplay(t *testing.T) {
	tests := []struct {
		raw       string
		ok        bool
		vk        uint32
		mods      ui.Modifiers
		mouse     bool
		canonical string
		display   string
	}{
		{"", true, 0, 0, false, "", ""},
		{"Mouse5", true, 0x06, 0, true, "Mouse5", "Mouse5"},
		{"Ctrl+Alt+Mouse4", true, 0x05, ui.Ctrl | ui.Alt, true, "Ctrl+Alt+Mouse4", "Ctrl+Alt+Mouse4"},
		{"alt+mouse2", true, 0x02, ui.Alt, true, "Alt+Mouse2", "Alt+Mouse2"},
		{"Super+Shift+Mouse1", true, 0x01, ui.Super | ui.Shift, true, "Super+Shift+Mouse1", "Super+Shift+Mouse1"},
		{"Ctrl+Alt+Q", true, 'Q', ui.Ctrl | ui.Alt, false, "Ctrl+Alt+Q", "Ctrl+Alt+Q"},
		{"F8", true, 0x77, 0, false, "F8", "F8"},
		{"Mouse9", false, 0, 0, false, "", ""},
		{"Ctrl+Mouse0", false, 0, 0, false, "", ""},
		{"Bad+Mouse5", false, 0, 0, false, "", ""},
		{"Q++", false, 0, 0, false, "", ""},
	}
	for _, tc := range tests {
		hotkey, ok := parseSwitchWindowShortcut(tc.raw)
		if ok != tc.ok || hotkey.vk != tc.vk || hotkey.mods != tc.mods || hotkey.mouse != tc.mouse || hotkey.canonical != tc.canonical {
			t.Errorf("parseSwitchWindowShortcut(%q) = (%+v, %v), want vk=%#x mods=%v mouse=%v canonical=%q ok=%v",
				tc.raw, hotkey, ok, tc.vk, tc.mods, tc.mouse, tc.canonical, tc.ok)
		}
		if tc.ok {
			if got := displaySwitchWindowShortcut(tc.raw); got != tc.display {
				t.Errorf("displaySwitchWindowShortcut(%q) = %q, want %q", tc.raw, got, tc.display)
			}
		}
	}
	if got := normalizeSwitchWindowShortcut("", defaultSwitchWindowShortcut); got != "" {
		t.Errorf("cleared switch-window shortcut = %q, want empty", got)
	}
	if got := normalizeSwitchWindowShortcut("bogus", defaultSwitchWindowShortcut); got != defaultSwitchWindowShortcut {
		t.Errorf("invalid switch-window shortcut = %q, want %q", got, defaultSwitchWindowShortcut)
	}
	for _, raw := range []string{"Mouse1", "Mouse2", "Mouse3"} {
		if got := normalizeSwitchWindowShortcut(raw, defaultSwitchWindowShortcut); got != defaultSwitchWindowShortcut {
			t.Errorf("bare %s normalized to %q, want default %q", raw, got, defaultSwitchWindowShortcut)
		}
	}
	if got := normalizeSwitchWindowShortcut("Ctrl+Mouse1", defaultSwitchWindowShortcut); got != "Ctrl+Mouse1" {
		t.Errorf("modified Mouse1 normalized to %q, want Ctrl+Mouse1", got)
	}
	if got := switchWindowShortcutFromKey(ui.KeyShortcut{Mods: ui.Ctrl, Key: ui.KeyBack}); got != "Ctrl+Mouse4" {
		t.Errorf("back side button shortcut = %q, want Ctrl+Mouse4", got)
	}
	if got := switchWindowShortcutFromKey(ui.KeyShortcut{Key: ui.KeyForward}); got != "Mouse5" {
		t.Errorf("forward side button shortcut = %q, want Mouse5", got)
	}
	if recordableSwitchWindowMouse(1, 0) || !recordableSwitchWindowMouse(2, ui.Alt) ||
		recordableSwitchWindowMouse(3, 0) || !recordableSwitchWindowMouse(4, 0) ||
		!recordableSwitchWindowMouse(5, 0) || recordableSwitchWindowMouse(9, 0) {
		t.Error("recordableSwitchWindowMouse allowed a bare normal button or rejected a side button")
	}
}

func TestSwitchWindowPollingHelpers(t *testing.T) {
	keys := map[ui.Key]uint32{
		ui.KeyA: 0x41, ui.KeyZ: 0x5A, ui.Key0: 0x30, ui.KeyF8: 0x77,
		ui.KeyF12: 0x7B, ui.KeyEnter: 0x0D, ui.KeySpace: 0x20,
		ui.KeyLeft: 0x25, ui.KeySlash: 0xBF, ui.KeyUnknown: 0,
	}
	for key, want := range keys {
		if got := switchWindowKeyVK(key); got != want {
			t.Errorf("switchWindowKeyVK(%v) = %#x, want %#x", key, got, want)
		}
	}
	if got := switchWindowFallbackVK(0x05); got != 0xA6 {
		t.Errorf("fallback for Mouse4 = %#x, want 0xA6", got)
	}
	if got := switchWindowFallbackVK(0x06); got != 0xA7 {
		t.Errorf("fallback for Mouse5 = %#x, want 0xA7", got)
	}
	if got := switchWindowFallbackVK(0x41); got != 0 {
		t.Errorf("fallback for a plain key = %#x, want 0", got)
	}
	if !switchWindowModifiersHeld(0) {
		t.Error("no modifiers must count as held")
	}
	cases := []struct {
		down, pressed, last, want bool
	}{
		{true, false, false, true},
		{true, true, false, true},
		{true, true, true, true},
		{true, false, true, false},
		{false, true, false, true},
		{false, true, true, true},
		{false, false, false, false},
	}
	for _, tc := range cases {
		if got := switchWindowTrigger(tc.down, tc.pressed, tc.last); got != tc.want {
			t.Errorf("switchWindowTrigger(%v, %v, %v) = %v, want %v", tc.down, tc.pressed, tc.last, got, tc.want)
		}
	}
}

func TestApplyHotkeysRegistersConflictsAndPauses(t *testing.T) {
	a := newSettingsTestApp(t)
	a.log = testLogger()
	a.accounts = ui.NewSignalFunc([]bitcraft.AccountView{{EntityID: 70}, {EntityID: 80}}, nil)
	var registered, unregistered []string
	callbacks := map[string]func(){}
	a.hotkeyRegister = func(acc string, fn func()) error {
		if acc == "Ctrl+Alt+S" {
			return errors.New("taken")
		}
		registered = append(registered, acc)
		callbacks[acc] = fn
		return nil
	}
	a.hotkeyUnregister = func(acc string) { unregistered = append(unregistered, acc) }
	a.applyHotkeys()
	wantCount := 2 + 3
	if len(registered) != wantCount {
		t.Fatalf("registered = %v, want %d entries", registered, wantCount)
	}
	if got := a.switchWindowVK.Load(); got != 0x06 {
		t.Fatalf("switch-window mouse vk = %#x, want 0x06", got)
	}
	a.cardFocusClick.Set("Shift+F")
	a.cardDetachClick.Set("Mouse4")
	a.applyHotkeys()
	if a.cardFocusVK.Load() != 'F' || ui.Modifiers(a.cardFocusMods.Load()) != ui.Ctrl|ui.Shift {
		t.Fatalf("card-focus polling = %#x/%v, want F/Ctrl+Shift", a.cardFocusVK.Load(), ui.Modifiers(a.cardFocusMods.Load()))
	}
	if a.cardDetachVK.Load() != 0x05 || ui.Modifiers(a.cardDetachMods.Load()) != ui.Ctrl {
		t.Fatalf("card-detach polling = %#x/%v, want Mouse4/Ctrl", a.cardDetachVK.Load(), ui.Modifiers(a.cardDetachMods.Load()))
	}
	joined := strings.Join(registered, ",")
	for _, acc := range []string{"Ctrl+Alt+1", "Ctrl+Alt+2", "Ctrl+Alt+O", "Ctrl+Alt+H", "Ctrl+Alt+L"} {
		if !strings.Contains(joined, acc) {
			t.Fatalf("registered %v missing %s", registered, acc)
		}
	}
	for _, acc := range []string{"Ctrl+Alt+3", "Ctrl+Alt+9", "Ctrl+Alt+S"} {
		if strings.Contains(joined, acc) {
			t.Fatalf("registered %v unexpectedly contains %s", registered, acc)
		}
	}
	if got := a.hotkeyErrorSignal(shortcutSettingsID).Peek(); got != "Ctrl+Alt+S" {
		t.Fatalf("settings hotkey error accelerator = %q, want Ctrl+Alt+S", got)
	}
	if got := a.hotkeyErrorText(shortcutSettingsID); !strings.Contains(got, locales.ShortcutUnavailable("Ctrl+Alt+S")) {
		t.Fatalf("settings hotkey error text = %q, want registration failure", got)
	}
	if got := a.hotkeyErrorSignal(playerErrorID(70)).Peek(); got != "" {
		t.Fatalf("player hotkey error = %q, want empty", got)
	}

	var focused uint64
	a.focusGameFn = func(id uint64) bool { focused = id; return true }
	callbacks["Ctrl+Alt+2"]()
	if focused != 80 {
		t.Fatalf("player shortcut callback focused %d, want 80", focused)
	}

	beforeUnreg := len(unregistered)
	a.setHotkeysRecording(true)
	if len(a.registeredHotkeys) != 0 || len(unregistered) != beforeUnreg+wantCount {
		t.Fatalf("recording did not unregister all: active=%d unregistered=%d", len(a.registeredHotkeys), len(unregistered)-beforeUnreg)
	}
	if got := a.switchWindowVK.Load(); got != 0 {
		t.Fatalf("switch-window mouse stayed armed while recording: vk=%#x", got)
	}
	if a.cardFocusVK.Load() != 0 || a.cardDetachVK.Load() != 0 {
		t.Fatal("card actions stayed armed while recording")
	}
	beforeReg := len(registered)
	a.shortcutSettings.Set(ui.KeyShortcut{})
	a.applyHotkeys()
	if len(registered) != beforeReg {
		t.Fatal("shortcuts registered while a recorder was active")
	}
	a.setHotkeysRecording(false)
	if len(a.registeredHotkeys) != 2+3 {
		t.Fatalf("after recording active = %v, want all shortcuts", a.registeredHotkeys)
	}
	if got := a.switchWindowVK.Load(); got != 0x06 {
		t.Fatalf("switch-window mouse after recording = %#x, want 0x06", got)
	}
	if a.cardFocusVK.Load() != 'F' || a.cardDetachVK.Load() != 0x05 {
		t.Fatalf("card actions did not resume after recording: focus=%#x detach=%#x", a.cardFocusVK.Load(), a.cardDetachVK.Load())
	}

	registered = nil
	a.accounts.Set([]bitcraft.AccountView{{EntityID: 70}, {EntityID: 80}, {EntityID: 90}})
	a.syncPlayerShortcuts(a.accounts.Peek())
	a.applyHotkeys()
	if !strings.Contains(strings.Join(registered, ","), "Ctrl+Alt+3") {
		t.Fatalf("adding an account did not register its shortcut: %v", registered)
	}

	registered = nil
	a.playerShortcutSignal(70).Set(ui.KeyShortcut{Mods: ui.Ctrl | ui.Shift, Key: ui.KeyQ})
	a.playerShortcutSignal(80).Set(ui.KeyShortcut{})
	a.applyHotkeys()
	got := strings.Join(registered, ",")
	if !strings.Contains(got, "Ctrl+Shift+Q") || strings.Contains(got, "Ctrl+Alt+1") || strings.Contains(got, "Ctrl+Alt+2") {
		t.Fatalf("changed player shortcuts registered %v", registered)
	}
}

func TestSwitchWindowShortcutHotkeyModes(t *testing.T) {
	a := newSettingsTestApp(t)
	a.log = testLogger()
	var registered []string
	a.hotkeyRegister = func(acc string, fn func()) error {
		registered = append(registered, acc)
		return nil
	}
	a.hotkeyUnregister = func(string) {}

	a.switchWindowShortcut.Set("Ctrl+Alt+W")
	a.applyHotkeys()
	if strings.Contains(strings.Join(registered, ","), "Ctrl+Alt+W") {
		t.Fatalf("keyboard switch-window shortcut was globally registered: %v", registered)
	}
	if got := a.switchWindowVK.Load(); got != uint32('W') {
		t.Fatalf("keyboard switch-window vk = %#x, want %#x", got, 'W')
	}
	if got := ui.Modifiers(a.switchWindowMods.Load()); got != ui.Ctrl|ui.Alt {
		t.Fatalf("keyboard switch-window mods = %v, want Ctrl+Alt", got)
	}

	a.switchWindowShortcut.Set("F8")
	a.applyHotkeys()
	if got := a.switchWindowVK.Load(); got != 0x77 {
		t.Fatalf("F8 switch-window vk = %#x, want 0x77", got)
	}
	if got := a.switchWindowMods.Load(); got != 0 {
		t.Fatalf("F8 switch-window mods = %#x, want 0", got)
	}

	registered = nil
	a.switchWindowShortcut.Set("Alt+Mouse4")
	a.applyHotkeys()
	if strings.Contains(strings.Join(registered, ","), "Ctrl+Alt+W") {
		t.Fatalf("previous switch-window shortcut still registered: %v", registered)
	}
	if got := a.switchWindowVK.Load(); got != 0x05 {
		t.Fatalf("mouse switch-window vk = %#x, want 0x05", got)
	}
	if got := ui.Modifiers(a.switchWindowMods.Load()); got != ui.Alt {
		t.Fatalf("mouse switch-window mods = %v, want Alt", got)
	}

	a.switchWindowShortcut.Set("")
	a.applyHotkeys()
	if a.switchWindowVK.Load() != 0 || a.switchWindowMods.Load() != 0 {
		t.Fatal("cleared switch-window shortcut left polling armed")
	}
}

func TestModifierCombosParseAndMatch(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	cases := map[string]struct {
		mods ui.Modifiers
		ok   bool
		norm string
	}{
		"":               {0, true, ""},
		"Ctrl":           {ui.Ctrl, true, "Ctrl"},
		"Alt+Ctrl":       {ui.Ctrl | ui.Alt, true, "Ctrl+Alt"},
		"Shift+Alt+Ctrl": {ui.Ctrl | ui.Alt | ui.Shift, true, "Ctrl+Alt+Shift"},
		"Ctrl+Super":     {0, false, defaultUnlockMods},
		"Ctrl+Ctrl":      {ui.Ctrl, true, "Ctrl"},
		"bad+":           {0, false, defaultUnlockMods},
	}
	for raw, want := range cases {
		got, ok := parseModifierCombo(raw)
		if ok != want.ok {
			t.Errorf("parseModifierCombo(%q) ok = %v, want %v", raw, ok, want.ok)
		}
		if ok && got != want.mods {
			t.Errorf("parseModifierCombo(%q) = %v, want %v", raw, got, want.mods)
		}
		if norm := normalizeModifierCombo(raw, defaultUnlockMods); norm != want.norm {
			t.Errorf("normalizeModifierCombo(%q) = %q, want %q", raw, norm, want.norm)
		}
	}

	gestureCases := []struct {
		raw       string
		ok        bool
		mouse     bool
		button    int
		mods      ui.Modifiers
		key       ui.Key
		canonical string
	}{
		{"", true, false, 0, 0, ui.KeyUnknown, ""},
		{"Click", true, true, 1, 0, ui.KeyUnknown, "Click"},
		{"Mouse2", true, true, 2, 0, ui.KeyUnknown, "Mouse2"},
		{"Middle", true, true, 3, 0, ui.KeyUnknown, "Middle"},
		{"Ctrl+Click", true, true, 1, 0, ui.KeyUnknown, "Click"},
		{"Alt+Ctrl+Middle", true, true, 3, 0, ui.KeyUnknown, "Middle"},
		{"Ctrl+Mouse4", true, true, 4, ui.Ctrl, ui.KeyUnknown, "Ctrl+Mouse4"},
		{"Ctrl+Alt+F", true, false, 0, ui.Ctrl | ui.Alt, ui.KeyF, "Ctrl+Alt+F"},
		{"F", true, false, 0, 0, ui.KeyF, "F"},
		{"Right", true, false, 0, 0, ui.KeyRight, "Right"},
		{"Ctrl+Right", true, false, 0, ui.Ctrl, ui.KeyRight, "Ctrl+Right"},
		{"Ctrl+", false, false, 0, 0, ui.KeyUnknown, ""},
		{"Ctrl+Super+Click", false, false, 0, 0, ui.KeyUnknown, ""},
	}
	for _, tc := range gestureCases {
		got, ok := parseCardGesture(tc.raw)
		if ok != tc.ok || ok && (got.mouse != tc.mouse || got.button != tc.button ||
			got.mods != tc.mods || got.key.Key != tc.key || got.canonical != tc.canonical) {
			t.Errorf("parseCardGesture(%q) = (%+v, %v), want mouse=%v button=%d mods=%v key=%v canonical=%q",
				tc.raw, got, ok, tc.mouse, tc.button, tc.mods, tc.key, tc.canonical)
		}
	}
	if got := normalizeCardGesture("Ctrl+Alt+F", defaultCardFocusClick); got != "Ctrl+Alt+F" {
		t.Errorf("normalizeCardGesture changed the independently stored input: %q", got)
	}
	if got := normalizeCardGesture("Ctrl+Click", defaultCardFocusClick); got != "Click" {
		t.Errorf("legacy mouse shortcut normalized to %q, want Click", got)
	}
	if got := normalizeCardGesture("bad", defaultCardFocusClick); got != "Click" {
		t.Errorf("invalid card gesture normalized to %q, want Click", got)
	}
	if got := displayCardGesture("Middle", ui.Ctrl); got != "Ctrl+中クリック" {
		t.Errorf("displayCardGesture with modifiers = %q", got)
	}
	if got := displayCardGesture("Mouse2", 0); got != "右クリック" {
		t.Errorf("displayCardGesture without modifiers = %q", got)
	}
	if got := displayCardGesture("Right", 0); got != "Right" {
		t.Errorf("displayCardGesture for the right arrow key = %q", got)
	}
	if got := displayCardGesture("Alt+F", ui.Ctrl); got != "Ctrl+Alt+F" {
		t.Errorf("displayCardGesture did not combine key inputs: %q", got)
	}
	if got := displayCardGesture("Alt+F", ui.Alt); got != "Alt+F" {
		t.Errorf("displayCardGesture duplicated a shared modifier: %q", got)
	}
	a := newSettingsTestApp(t)
	if !a.cardFocusMatches(0, ui.Ctrl) || a.cardFocusMatches(2, ui.Ctrl) || a.cardFocusMatches(0, ui.Alt) {
		t.Fatal("default card focus gesture matching is wrong")
	}
	a.cardFocusClick.Set("")
	if a.cardFocusMatches(0, ui.Ctrl) {
		t.Fatal("disabled card focus gesture matched Ctrl")
	}
	a.cardFocusClick.Set("Middle")
	if !a.cardFocusMatches(2, ui.Ctrl) || a.cardFocusMatches(2, ui.Ctrl|ui.Alt) || a.cardFocusMatches(0, ui.Ctrl) {
		t.Fatal("changed card focus gesture matching is wrong")
	}
	a.unlockMods.Set("Alt")
	if !a.cardFocusMatches(2, ui.Alt) || a.cardFocusMatches(2, ui.Ctrl) {
		t.Fatal("card focus gesture did not follow the unlock modifier")
	}
	a.unlockMods.Set("")
	if a.cardFocusMatches(2, 0) || a.cardFocusMatches(2, ui.Ctrl) {
		t.Fatal("card focus gesture matched without an unlock modifier")
	}
	a.unlockMods.Set("Ctrl")
	a.cardDetachClick.Set("Click")
	if !a.cardDetachMatches(0, ui.Ctrl) || a.cardDetachMatches(2, ui.Ctrl) {
		t.Fatal("changed card detach gesture matching is wrong")
	}
	a.cardFocusClick.Set("Middle")
	a.cardDetachClick.Set("Click")
	if !a.cardFocusMatches(2, ui.Ctrl) || a.cardFocusMatches(2, ui.Ctrl|ui.Alt) ||
		!a.cardDetachMatches(0, ui.Ctrl) || a.cardDetachMatches(0, 0) {
		t.Fatal("card gestures differ only by button")
	}
	if vk, mods := cardGesturePollingInput("Shift+F", ui.Ctrl); vk != 'F' || mods != ui.Ctrl|ui.Shift {
		t.Fatalf("keyboard gesture polling input = %#x/%v, want F/Ctrl+Shift", vk, mods)
	}
	if vk, mods := cardGesturePollingInput("Click", ui.Ctrl); vk != 0 || mods != 0 {
		t.Fatalf("ordinary mouse button should stay on the window input path: %#x/%v", vk, mods)
	}
	if vk, mods := cardGesturePollingInput("Mouse4", ui.Ctrl); vk != 0x05 || mods != ui.Ctrl {
		t.Fatalf("side mouse gesture polling input = %#x/%v, want Mouse4/Ctrl", vk, mods)
	}
	if vk, mods := cardGesturePollingInput("F", 0); vk != 0 || mods != 0 {
		t.Fatalf("gesture stayed armed with no unlock key: %#x/%v", vk, mods)
	}
}

func TestCardGestureInputConsumesKeyBeforeModifierCheck(t *testing.T) {
	stale := true
	read := func(uint32) (bool, bool) {
		if stale {
			stale = false
			return false, true
		}
		return false, false
	}
	notHeld := func(ui.Modifiers) bool { return false }
	if down, pressed := cardGestureInputStateFrom(read, notHeld, 'F', ui.Ctrl); down || pressed {
		t.Fatal("stale key press fired while modifiers were not held")
	}
	held := func(ui.Modifiers) bool { return true }
	if down, pressed := cardGestureInputStateFrom(read, held, 'F', ui.Ctrl); down || pressed {
		t.Fatal("stale key press fired after modifiers were held")
	}
}

func TestUnlockModifierRejectsConflicts(t *testing.T) {
	a := newSettingsTestApp(t)
	if !a.unlockModsAllowed("") {
		t.Fatal("disabling the unlock modifier was rejected")
	}
	a.cardFocusClick.Set("F")
	a.cardDetachClick.Set("Alt+F")
	if a.unlockModsAllowed("Alt") {
		t.Fatal("unlock modifier accepted when both card gestures collide")
	}
	if !a.unlockModsAllowed("Ctrl") {
		t.Fatal("distinct card gestures rejected for a valid unlock modifier")
	}

	a.cardDetachClick.Set("Middle")
	a.shortcutOverlay.Set(ui.KeyShortcut{Mods: ui.Alt, Key: ui.KeyO})
	a.cardFocusClick.Set("O")
	if a.unlockModsAllowed("Alt") {
		t.Fatal("unlock modifier accepted when a card gesture collides with a global shortcut")
	}
	if !a.unlockModsAllowed("Ctrl") {
		t.Fatal("valid unlock modifier rejected after global shortcut check")
	}

	a.switchWindowShortcut.Set("Alt+G")
	a.cardFocusClick.Set("G")
	if a.unlockModsAllowed("Alt") {
		t.Fatal("unlock modifier accepted when a card gesture collides with the window-switch shortcut")
	}
	if !a.unlockModsAllowed("Ctrl") {
		t.Fatal("valid unlock modifier rejected after window-switch check")
	}

	a.unlockMods.Set("")
	a.cardFocusClick.Set("F")
	f, _ := parseCardGesture("F")
	if err := a.validateCardGesture(shortcutOverlayID+"-detach", f); err == nil {
		t.Fatal("duplicate card inputs accepted with no unlock modifier")
	}
}

func TestCardLayerGestureModsUseLeftButtonOnly(t *testing.T) {
	cases := map[string]ui.Modifiers{
		"Click":       ui.Ctrl,
		"Middle":      0,
		"Alt+Mouse1":  ui.Ctrl | ui.Alt,
		"Ctrl+Click":  ui.Ctrl,
		"Ctrl+Mouse4": 0,
		"":            0,
	}
	for raw, want := range cases {
		if got := cardLayerGestureMods(raw, ui.Ctrl); got != want {
			t.Errorf("cardLayerGestureMods(%q) = %v, want %v", raw, got, want)
		}
	}
	if got := cardLayerGestureMods("Click", 0); got != 0 {
		t.Errorf("cardLayerGestureMods without unlock modifiers = %v, want 0", got)
	}
}

func TestCtrlHoldTemporarilyUnlocksWindowInputRegions(t *testing.T) {
	a := newPassiveTestApp(t, bitcraft.AccountView{EntityID: 7, Username: "Alice"})
	a.locked.Set(true)
	madePassive := newFakePassiveWindows(a)
	a.openPassiveWindow(7)
	pw := (*madePassive)[0]
	if len(pw.regions) != 1 {
		t.Fatalf("locked passive regions = %d, want 1", len(pw.regions))
	}
	a.setCtrlHeld(true)
	if len(pw.regions) != 0 {
		t.Fatalf("passive regions while Ctrl held = %+v, want unlocked", pw.regions)
	}
	a.setCtrlHeld(false)
	if len(pw.regions) != 1 {
		t.Fatalf("passive regions after releasing Ctrl = %d, want 1", len(pw.regions))
	}

	b := newDetachedTestApp(t, bitcraft.AccountView{EntityID: 8, Username: "Bob"})
	b.locked.Set(true)
	madeDetached := newFakeDetachedWindows(b)
	b.setDetached(8, true)
	dw := (*madeDetached)[0]
	if dw.regions == nil {
		t.Fatal("locked detached window should have an empty non-nil input region")
	}
	b.setCtrlHeld(true)
	if dw.regions != nil {
		t.Fatalf("detached regions while Ctrl held = %+v, want nil", dw.regions)
	}
	b.setCtrlHeld(false)
	if dw.regions == nil {
		t.Fatal("detached window did not restore the locked input region")
	}
}

func TestCtrlMiddleClickTogglesDetachedCard(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
		Stamina: 10, MaxStamina: 10,
	})
	made := newFakeDetachedWindows(a)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 400)
	tt.SetLocale("ja")
	tt.Frame()
	tt.Frame()
	card, ok := a.cardEls[7]
	if !ok {
		tt.Close()
		t.Fatal("overlay card missing")
	}
	r := card.Bounds()
	a.ctrlHeld.Set(true)
	tt.Frame()
	tt.HoldModifiers(ui.Ctrl)
	at := ui.Point{X: r.X + r.W - 10, Y: r.Y + 10}
	tt.PressButton(at, 2, 1)
	tt.ReleaseButton(at, 2)
	if !a.detachedPeek(7) || len(*made) != 1 {
		tt.Close()
		t.Fatalf("Ctrl+middle-click did not detach: detached=%v made=%d", a.detachedPeek(7), len(*made))
	}
	tt.Close()

	tt = ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.detachedWindowView(7)
	}, detachedCardWidth, 360)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	tt.HoldModifiers(ui.Ctrl)
	tt.PressButton(ui.Point{X: 40, Y: 20}, 2, 1)
	tt.ReleaseButton(ui.Point{X: 40, Y: 20}, 2)
	if a.detachedPeek(7) || len(a.detachedWins) != 0 || !(*made)[0].closed {
		t.Fatalf("Ctrl+middle-click did not reattach: detached=%v open=%d closed=%v", a.detachedPeek(7), len(a.detachedWins), (*made)[0].closed)
	}
}

func TestCardMenuHidesPassiveItemWhenDisplayOff(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := newDetachedTestApp(t, bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true,
		Passive: []bitcraft.PassiveCraft{{RecipeID: 1, Name: "Cloth"}},
	})
	a.menuAccount = 7
	render := func() *ui.Tester {
		tt := ui.NewTester(func() {
			ui.Current().SetTheme(appTheme())
			a.menuView()
		}, 184, 180)
		tt.SetLocale("ja")
		tt.Frame()
		return tt
	}
	tt := render()
	if !tt.HasText(locales.CardMenuPassiveList()) {
		t.Fatalf("passive menu item missing while display is on: %q", tt.Texts())
	}
	tt.Close()
	a.showPassive.Set(false)
	tt = render()
	t.Cleanup(tt.Close)
	if tt.HasText(locales.CardMenuPassiveList()) {
		t.Fatalf("passive menu item shown while display is off: %q", tt.Texts())
	}
}

func TestValidateShortcutConflicts(t *testing.T) {
	a := newSettingsTestApp(t)
	a.accounts = ui.NewSignalFunc([]bitcraft.AccountView{{EntityID: 70}}, nil)
	a.syncPlayerShortcuts(a.accounts.Peek())
	a.shortcutOverlay.Set(ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyY})
	k := ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyO}
	if err := a.validateShortcut(shortcutOverlayID, ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyY}); err != nil {
		t.Fatalf("own shortcut rejected: %v", err)
	}
	a.shortcutHistory.Set(k)
	if err := a.validateShortcut(shortcutOverlayID, k); err == nil {
		t.Fatal("duplicate shortcut accepted")
	}
	if err := a.validateShortcut(shortcutHistoryID, k); err != nil {
		t.Fatalf("own shortcut rejected after duplicate check: %v", err)
	}
	if err := a.validateShortcut(shortcutHistoryID, ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.Key1}); err == nil {
		t.Fatal("player shortcut accepted for a global action")
	}
	if err := a.validatePlayerShortcut(70, k); err == nil {
		t.Fatal("global shortcut accepted for a player")
	}
	if err := a.validatePlayerShortcut(70, ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.Key1}); err != nil {
		t.Fatalf("own player shortcut rejected: %v", err)
	}
	a.cardDetachClick.Set("Middle")
	middle, _ := parseCardGesture("Middle")
	if err := a.validateCardGesture(shortcutOverlayID+"-focus", middle); err == nil {
		t.Fatal("duplicate mouse gesture accepted")
	}
	click, _ := parseCardGesture("Click")
	if err := a.validateCardGesture(shortcutOverlayID+"-focus", click); err != nil {
		t.Fatalf("distinct mouse gesture rejected: %v", err)
	}
	a.switchWindowShortcut.Set("Ctrl+Alt+W")
	for _, raw := range []string{"Ctrl+Alt+O", "Ctrl+Alt+1", "Ctrl+Mouse1", "Ctrl+Mouse3"} {
		if err := a.validateSwitchWindowShortcut(raw); err == nil {
			t.Errorf("switch-window shortcut %q accepted over another action", raw)
		}
	}
	if err := a.validateSwitchWindowShortcut("Mouse5"); err != nil {
		t.Errorf("distinct switch-window shortcut rejected: %v", err)
	}
	if err := a.validateShortcut(shortcutOverlayID, ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyW}); err == nil {
		t.Fatal("global shortcut accepted over switch-window shortcut")
	}
	if err := a.validatePlayerShortcut(70, ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyW}); err == nil {
		t.Fatal("player shortcut accepted over switch-window shortcut")
	}
	a.switchWindowShortcut.Set("Ctrl+Mouse1")
	if err := a.validateCardGesture(shortcutOverlayID+"-focus", click); err == nil {
		t.Fatal("card focus gesture accepted over switch-window shortcut")
	}
	a.unlockMods.Set("Alt")
	a.switchWindowShortcut.Set("Alt+Mouse1")
	if err := a.validateCardGesture(shortcutOverlayID+"-focus", click); err == nil {
		t.Fatal("card focus gesture accepted over switch-window shortcut after unlock modifier changed")
	}
	a.switchWindowShortcut.Set(defaultSwitchWindowShortcut)
	a.unlockMods.Set("Ctrl")
	a.cardFocusClick.Set("F")
	shiftF, _ := parseCardGesture("Shift+F")
	a.shortcutOverlay.Set(ui.KeyShortcut{Mods: ui.Ctrl | ui.Shift, Key: ui.KeyF})
	if err := a.validateCardGesture(shortcutOverlayID+"-detach", shiftF); err == nil {
		t.Fatal("keyboard card gesture accepted over a global shortcut")
	}
	if err := a.validateShortcut(shortcutOverlayID, ui.KeyShortcut{Mods: ui.Ctrl, Key: ui.KeyF}); err == nil {
		t.Fatal("global shortcut accepted over a keyboard card gesture")
	}
}

func TestCtrlHoldTemporarilyUnlocksOverlayView(t *testing.T) {
	a := newOverlayTestApp(t)
	a.locked.Set(true)
	a.ctrlHeld.Set(false)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 400)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	exact := func(want string) bool {
		for _, got := range tt.Texts() {
			if got == want {
				return true
			}
		}
		return false
	}
	if !a.effectiveLockedPeek() || !exact("ロック解除") || exact("設定") {
		t.Fatalf("locked header wrong while Ctrl is up: %q", tt.Texts())
	}
	a.ctrlHeld.Set(true)
	tt.Frame()
	if a.effectiveLockedPeek() || !exact("設定") {
		t.Fatalf("Ctrl held did not unlock the view: %q", tt.Texts())
	}
	if !exact("ロック解除") || exact("ロック (クリック透過)") {
		t.Fatalf("temporarily unlocked lock button should still offer Unlock: %q", tt.Texts())
	}
	a.locked.Set(false)
	tt.Frame()
	if a.effectiveLockedPeek() || !exact("設定") || exact("ロック解除") || !exact("ロック (クリック透過)") {
		t.Fatalf("saved unlocked state should offer Lock: %q", tt.Texts())
	}
	a.locked.Set(true)
	a.ctrlHeld.Set(false)
	tt.Frame()
	if !a.effectiveLockedPeek() || !exact("ロック解除") {
		t.Fatalf("releasing Ctrl did not lock the view again: %q", tt.Texts())
	}
}

func TestShortcutsSettingsPersistAndReregister(t *testing.T) {
	a := newHistoryTestApp(t)
	a.opacity = ui.NewSignal(0.8)
	a.hideOffline = ui.NewSignal(false)
	a.showPing = ui.NewSignal(false)
	a.snap = ui.NewSignalFunc(bitcraft.Snapshot{}, nil)
	a.settingsTab = ui.NewSignal(3)
	rows := []settingsAccount{{EntityID: 70, Username: "Alice"}, {EntityID: 80, Username: "Bob"}}
	a.settingsAccounts = ui.NewSignalFunc(rows, nil)
	a.notifyFocus = ui.NewSignal(true)
	a.accounts = ui.NewSignalFunc([]bitcraft.AccountView{{EntityID: 70, Username: "Alice"}, {EntityID: 80, Username: "Bob"}}, nil)
	var registered, unregistered []string
	a.hotkeyRegister = func(acc string, fn func()) error {
		if acc == defaultShortcutSettings {
			return errors.New("taken")
		}
		registered = append(registered, acc)
		return nil
	}
	a.hotkeyUnregister = func(acc string) { unregistered = append(unregistered, acc) }
	a.applyHotkeys()
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.settingsView()
	}, 640, 900)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	for _, want := range []string{
		locales.GlobalShortcutsSection(),
		locales.ShortcutOverlay(),
		locales.ShortcutWindowSwitch(),
		locales.OverlayGestureSection(),
		locales.ShortcutUnlockAction(),
		locales.ShortcutCardFocusAction(),
		locales.ShortcutCardDetachAction(),
		locales.PlayerFocusSection(),
		locales.ShortcutPlayerFocusRow("Alice"),
		locales.ShortcutPlayerFocusRow("Bob"),
		locales.ShortcutUnavailable(defaultShortcutSettings),
	} {
		if !tt.HasText(want) {
			t.Fatalf("shortcut settings missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Hover(locales.ShortcutWindowSwitch()); err != nil {
		t.Fatalf("hover switch-window help: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	for _, want := range []string{
		locales.ShortcutWindowSwitchHelpIntro(),
		locales.ShortcutWindowSwitchHelpBehavior(),
		locales.ShortcutWindowSwitchHelpOrder(),
		locales.ShortcutWindowSwitchHelpAdvance(),
		locales.ShortcutWindowSwitchHelpHold(),
		locales.ShortcutWindowSwitchHelpFooter(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("switch-window help missing %q: %q", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessNamed("1 → 2 → 3 → 1"); !ok {
		t.Fatal("switch-window cycle diagram missing from help")
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if tt.HasText(locales.ResetShortcutsAction()) {
		t.Fatalf("reset shown while all shortcuts are default: %q", tt.Texts())
	}
	registered, unregistered = nil, nil
	a.shortcutLock.Set(ui.KeyShortcut{})
	tt.Frame()
	if got := a.cfg.Get().Shortcuts.Lock; got != "" {
		t.Fatalf("cleared lock shortcut saved as %q, want empty", got)
	}
	if strings.Contains(strings.Join(registered, ","), defaultShortcutLock) {
		t.Fatalf("cleared lock shortcut was registered: %v", registered)
	}
	if !strings.Contains(strings.Join(unregistered, ","), defaultShortcutLock) {
		t.Fatalf("previous lock shortcut was not unregistered: %v", unregistered)
	}
	if !tt.HasText(locales.ResetShortcutsAction()) {
		t.Fatalf("reset hidden after clearing a shortcut: %q", tt.Texts())
	}
	if err := tt.Click(locales.ResetShortcutsAction()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.cfg.Get().Shortcuts.Lock; got != defaultShortcutLock {
		t.Fatalf("reset lock shortcut saved as %q, want %q", got, defaultShortcutLock)
	}
	if !strings.Contains(strings.Join(registered, ","), defaultShortcutLock) {
		t.Fatalf("reset lock shortcut was not registered: %v", registered)
	}
	a.shortcutSettings.Set(ui.KeyShortcut{})
	tt.Frame()
	if tt.HasText(locales.ShortcutUnavailable(defaultShortcutSettings)) {
		t.Fatalf("cleared settings shortcut error stayed: %q", tt.Texts())
	}
	a.unlockMods.Set("Alt")
	a.cardFocusClick.Set("Middle")
	a.cardDetachClick.Set("Click")
	a.switchWindowShortcut.Set("Ctrl+Alt+W")
	tt.Frame()
	if got := a.cfg.Get().Shortcuts; got.UnlockMods != "Alt" || got.CardFocusClick != "Middle" || got.CardDetachClick != "Click" || got.SwitchWindow != "Ctrl+Alt+W" {
		t.Fatalf("changed shortcut settings saved as %+v", got)
	}
	if !tt.HasText("Alt+中クリック") || !tt.HasText("Alt+左クリック") {
		t.Fatalf("combined gesture inputs not shown: %q", tt.Texts())
	}
	if got := ui.Modifiers(a.cardLayerFocusMask.Load()); got != 0 {
		t.Fatalf("focus layer mask = %v, want 0", got)
	}
	if got := ui.Modifiers(a.cardLayerDetachMask.Load()); got != ui.Alt {
		t.Fatalf("detach layer mask = %v, want Alt", got)
	}
	if err := tt.Click(locales.ShortcutPlayerFocusRow("Alice")); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyQ)
	tt.Frame()
	if got := a.cfg.Get().Shortcuts.Players[70]; got != "Ctrl+Shift+Q" {
		t.Fatalf("player shortcut saved as %q, want Ctrl+Shift+Q", got)
	}
	if !tt.HasText(locales.ResetShortcutsAction()) {
		t.Fatalf("reset hidden after changing shortcut settings: %q", tt.Texts())
	}
	if err := tt.Click(locales.ResetShortcutsAction()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := a.cfg.Get().Shortcuts
	if got.UnlockMods != defaultUnlockMods || got.CardFocusClick != defaultCardFocusClick || got.CardDetachClick != defaultCardDetachClick || got.SwitchWindow != defaultSwitchWindowShortcut {
		t.Fatalf("reset shortcut settings saved as %+v, want defaults", got)
	}
	if got.Players[70] != defaultPlayerShortcut(0) || got.Players[80] != defaultPlayerShortcut(1) {
		t.Fatalf("reset player shortcuts saved as %+v, want defaults", got.Players)
	}
}

func TestSquareShortcutRecorderRecordsClearsAndCancels(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	value := ui.NewSignal(ui.KeyShortcut{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyL})
	starts, stops := 0, 0
	var stopFn func()
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			squareShortcutRecorder(value, "Lock", "placeholder", nil,
				func(stop func()) { starts++; stopFn = stop },
				func() { stops++ },
				nil,
			)
		})
	}, 300, 120)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()

	clear, ok := tt.Find(locales.ShortcutClear())
	if !ok {
		t.Fatalf("square clear button missing: access=%+v texts=%q", tt.AccessAll(), tt.Texts())
	}
	tt.ClickAt(clear.Center())
	if !value.Peek().IsZero() {
		t.Fatalf("clear did not empty the shortcut: %+v", value.Peek())
	}

	if err := tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ShortcutRecordPrompt()) || starts != 1 {
		t.Fatalf("recording did not start: starts=%d texts=%q", starts, tt.Texts())
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyY)
	if got := value.Peek().Accelerator(); got != "Ctrl+Alt+Y" || stops != 1 {
		t.Fatalf("recorded = %q stops=%d, want Ctrl+Alt+Y/1", got, stops)
	}

	if err := tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	cancel, ok := tt.Find(locales.CancelAction())
	if !ok {
		t.Fatal("square cancel button missing while recording")
	}
	tt.ClickAt(cancel.Center())
	if got := value.Peek().Accelerator(); got != "Ctrl+Alt+Y" || stops != 2 {
		t.Fatalf("cancel changed shortcut: %q stops=%d", got, stops)
	}

	if err := tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if got := value.Peek().Accelerator(); got != "Ctrl+Alt+Y" || stops != 3 {
		t.Fatalf("Escape changed shortcut: %q stops=%d", got, stops)
	}

	if err := tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	if !value.Peek().IsZero() || stops != 4 {
		t.Fatalf("Backspace did not clear: value=%+v stops=%d", value.Peek(), stops)
	}
	if stopFn == nil {
		t.Fatal("recorder never handed its stop function to the owner")
	}
}

func TestSquareSelectOpensAndPicksOption(t *testing.T) {
	value := ui.NewSignal("Ctrl")
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			squareSelect(value, func() []string { return []string{"Ctrl", "Alt", ""} }, func(v string) string {
				if v == "" {
					return "None"
				}
				return v
			}, "Unlock").Style(s.Width(settingsControlWidth), s.NoShrink(true))
		})
	}, 300, 200)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("Ctrl") {
		t.Fatalf("select value not shown: %q", tt.Texts())
	}
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Alt") || !tt.HasText("None") {
		t.Fatalf("select options not shown: %q", tt.Texts())
	}
	if err := tt.Click("Alt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if value.Peek() != "Alt" {
		t.Fatalf("picked value = %q, want Alt", value.Peek())
	}
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("None"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if value.Peek() != "" || !tt.HasText("None") {
		t.Fatalf("cleared value = %q texts=%q", value.Peek(), tt.Texts())
	}
}

func TestSquareCardGestureRecorderRecordsKeysAndMouse(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	value := ui.NewSignal("Click")
	mods := ui.NewSignal("Ctrl")
	changes := 0
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			squareCardGestureRecorder(value, func() ui.Modifiers { return shortcutModifiers(mods.Get()) }, "Gesture", "placeholder", nil, nil, nil, func() { changes++ })
			ui.Button("Other")
		})
	}, 300, 120)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText("Ctrl+左クリック") {
		t.Fatalf("mouse shortcut not shown: %q", tt.Texts())
	}
	if r, ok := tt.Find(locales.ShortcutClear()); ok {
		tt.ClickAt(r.Center())
	} else {
		t.Fatal("mouse clear button missing")
	}
	if value.Peek() != "" || changes != 1 {
		t.Fatalf("clear = %q changes=%d", value.Peek(), changes)
	}

	if err := tt.Click("Gesture"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ShortcutGesturePrompt()) {
		t.Fatalf("gesture recording did not start: %q", tt.Texts())
	}
	field, ok := tt.Find("Gesture")
	if !ok {
		t.Fatal("gesture recorder field missing")
	}
	tt.HoldModifiers(ui.Ctrl)
	tt.ClickAt(field.Center())
	tt.HoldModifiers(0)
	if got := value.Peek(); got != "Click" || changes != 2 {
		t.Fatalf("recorded mouse gesture = %q changes=%d, want Click/2", got, changes)
	}
	if tt.HasText(locales.ShortcutGesturePrompt()) {
		t.Fatalf("gesture recording restarted after click: %q", tt.Texts())
	}
	if !tt.HasText("Ctrl+左クリック") {
		t.Fatalf("left-click shortcut not shown: %q", tt.Texts())
	}

	if err := tt.Click("Gesture"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyF)
	if got := value.Peek(); got != "Alt+F" || changes != 3 {
		t.Fatalf("recorded keyboard gesture = %q changes=%d, want Alt+F/3", got, changes)
	}
	if !tt.HasText("Ctrl+Alt+F") {
		t.Fatalf("combined keyboard gesture not shown: %q", tt.Texts())
	}

	if err := tt.Click("Gesture"); err != nil {
		t.Fatal(err)
	}
	field, _ = tt.Find("Gesture")
	tt.PressButton(field.Center(), 1, 1)
	tt.ReleaseButton(field.Center(), 1)
	if got := value.Peek(); got != "Mouse2" || changes != 4 {
		t.Fatalf("recorded right-click gesture = %q changes=%d, want Mouse2/4", got, changes)
	}
	if !tt.HasText("Ctrl+右クリック") {
		t.Fatalf("right-click gesture not shown: %q", tt.Texts())
	}
	mods.Set("Alt")
	tt.Frame()
	if !tt.HasText("Alt+右クリック") {
		t.Fatalf("combined shortcut did not follow modifiers: %q", tt.Texts())
	}

	if err := tt.Click("Gesture"); err != nil {
		t.Fatal(err)
	}
	field, _ = tt.Find("Gesture")
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("Alt+右クリック") {
		t.Fatalf("Escape did not stop recording: %q", tt.Texts())
	}

	if err := tt.Click("Gesture"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ShortcutGesturePrompt()) {
		t.Fatalf("gesture recording did not restart: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText(locales.ShortcutGesturePrompt()) {
		t.Fatalf("Escape did not stop gesture recording: %q", tt.Texts())
	}
}

func TestSquareSwitchWindowShortcutRecorder(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ja" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	value := ui.NewSignal("Mouse5")
	changes := 0
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		ui.Column().Style(s.Width(s.Fill), s.Background(cDark)).Children(func() {
			squareSwitchWindowShortcutRecorder(value, "Switch", "placeholder", nil, nil, nil, func() { changes++ })
		})
	}, 300, 120)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	if !tt.HasText("Mouse5") {
		t.Fatalf("switch-window shortcut not shown: %q", tt.Texts())
	}

	clear, ok := tt.Find(locales.ShortcutClear())
	if !ok {
		t.Fatal("switch-window clear button missing")
	}
	tt.ClickAt(clear.Center())
	if value.Peek() != "" || changes != 1 {
		t.Fatalf("clear = %q changes=%d", value.Peek(), changes)
	}

	if err := tt.Click("Switch"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ShortcutWindowSwitchPrompt()) {
		t.Fatalf("switch-window recording did not start: %q", tt.Texts())
	}
	field, ok := tt.Find("Switch")
	if !ok {
		t.Fatal("switch-window recorder field missing")
	}
	tt.ClickAt(field.Center())
	tt.Frame()
	if !tt.HasText(locales.MouseShortcutNeedsModifier()) || value.Peek() != "" {
		t.Fatalf("bare left click was not refused: value=%q texts=%q", value.Peek(), tt.Texts())
	}
	tt.HoldModifiers(ui.Ctrl)
	tt.ClickAt(field.Center())
	tt.Frame()
	if got := value.Peek(); got != "Ctrl+Mouse1" || changes != 2 {
		t.Fatalf("recorded mouse shortcut = %q changes=%d, want Ctrl+Mouse1/2", got, changes)
	}
	if tt.HasText(locales.ShortcutWindowSwitchPrompt()) {
		t.Fatalf("switch-window recording restarted after click: %q", tt.Texts())
	}
	tt.HoldModifiers(0)

	if err := tt.Click("Switch"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if got := value.Peek(); got != "Mouse4" || changes != 3 {
		t.Fatalf("recorded side button = %q changes=%d, want Mouse4/3", got, changes)
	}
	if !tt.HasText("Mouse4") {
		t.Fatalf("side-button shortcut not shown: %q", tt.Texts())
	}

	if err := tt.Click("Switch"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyQ)
	tt.Frame()
	if got := value.Peek(); got != "Ctrl+Shift+Q" || changes != 4 {
		t.Fatalf("recorded keyboard shortcut = %q changes=%d, want Ctrl+Shift+Q/4", got, changes)
	}

	if err := tt.Click("Switch"); err != nil {
		t.Fatal(err)
	}
	field, _ = tt.Find("Switch")
	tt.HoldModifiers(ui.Alt)
	tt.PressButton(field.Center(), 2, 1)
	tt.ReleaseButton(field.Center(), 2)
	tt.Frame()
	if got := value.Peek(); got != "Alt+Mouse3" || changes != 5 {
		t.Fatalf("recorded middle shortcut = %q changes=%d, want Alt+Mouse3/5", got, changes)
	}
	tt.HoldModifiers(0)
}

func TestCtrlClickCardFocusesGameAndKeepsButtonAndDrag(t *testing.T) {
	a := newOverlayTestApp(t)
	card := bitcraft.AccountView{
		EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
		Stamina: 10, MaxStamina: 10,
		Passive: []bitcraft.PassiveCraft{{RecipeID: 1, Name: "Cloth", CityID: 20, City: "Alpha", Region: 12}},
	}
	a.visible.Set([]bitcraft.AccountView{card})
	a.accounts = ui.NewSignalFunc([]bitcraft.AccountView{card}, nil)
	madePassive := newFakePassiveWindows(a)
	a.alwaysOnTop = ui.NewSignal(false)
	a.buffTip = ui.NewSignalFunc(buffTip{}, nil)
	var focused uint64
	a.focusGameFn = func(id uint64) bool { focused = id; return true }
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(appTheme())
		a.overlayView()
	}, overlayWidth, 800)
	t.Cleanup(tt.Close)
	tt.SetLocale("ja")
	tt.Frame()
	tt.Frame()
	el, ok := a.cardEls[7]
	if !ok {
		t.Fatal("overlay card missing")
	}
	r := el.Bounds()
	btn, ok := a.cardPassiveButtons[7]
	if !ok {
		t.Fatal("passive list button not registered")
	}
	br := btn.Bounds()

	a.cardLayerHeld.Set(true)
	tt.Frame()
	tt.HoldModifiers(ui.Ctrl)
	tt.ClickAt(ui.Point{X: r.X + r.W - 10, Y: r.Y + 10})
	if focused != 7 {
		t.Fatalf("Ctrl+click card focused %d, want 7", focused)
	}
	if tt.WindowDrags() != 0 {
		t.Fatalf("Ctrl+click card started %d window drags", tt.WindowDrags())
	}
	focused = 0
	tt.ClickAt(ui.Point{X: br.X + br.W/2, Y: br.Y + br.H/2})
	if focused != 0 {
		t.Fatalf("Ctrl+click on passive button focused %d", focused)
	}
	if len(*madePassive) != 1 {
		t.Fatalf("Ctrl+click on passive button opened %d windows, want 1", len(*madePassive))
	}
	tt.HoldModifiers(0)
	a.cardLayerHeld.Set(false)
	tt.Frame()
	tt.ClickAt(ui.Point{X: r.X + r.W - 10, Y: r.Y + 10})
	if tt.WindowDrags() == 0 {
		t.Fatal("plain click on the card stopped dragging the window")
	}
}

func TestLockedOverlayRegionOnlyUnlockButton(t *testing.T) {
	if got, want := lockedOverlayRegion(ui.Rect{}), []mygo.Rectangle{{X: overlayWidth - 38, Y: 4, Width: 32, Height: 28}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fallback locked region = %+v, want %+v", got, want)
	}
	got := lockedOverlayRegion(ui.Rect{X: 260, Y: 4, W: 32, H: 28})
	want := []mygo.Rectangle{{X: 258, Y: 2, Width: 36, Height: 32}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("locked region = %+v, want unlock button %+v", got, want)
	}
}

func TestBuffHoverAndDragMatrix(t *testing.T) {
	cases := []struct {
		name      string
		locked    bool
		ctrl      bool
		wantDrag  bool
		wantFocus bool
	}{
		{"unlocked", false, false, true, false},
		{"unlocked with Ctrl", false, true, false, true},
		{"locked with Ctrl", true, true, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newOverlayTestApp(t)
			card := bitcraft.AccountView{
				EntityID: 7, Username: "Alice", HasData: true, Online: true, Connected: true,
				Stamina: 10, MaxStamina: 10,
				Buffs: []bitcraft.ActiveBuff{{
					ID: 5, Name: "Haste", Beneficial: true,
					Stats: []bitcraft.ActiveBuffStat{{Name: "Speed", Value: 0.1, Percent: true}},
				}},
			}
			a.visible.Set([]bitcraft.AccountView{card})
			a.accounts = ui.NewSignalFunc([]bitcraft.AccountView{card}, nil)
			a.buffTip = ui.NewSignalFunc(buffTip{}, nil)
			var made []*fakeBuffTipWindow
			a.buffTipWindowFactory = func(opts mygo.FlyoutOptions) buffTipWindow {
				w := &fakeBuffTipWindow{opts: opts}
				made = append(made, w)
				return w
			}
			a.locked.Set(tc.locked)
			a.ctrlHeld.Set(tc.ctrl)
			a.cardLayerHeld.Set(tc.ctrl)
			var focused uint64
			a.focusGameFn = func(id uint64) bool { focused = id; return true }
			parent := &mygo.Window{}
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(appTheme())
				root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
				a.overlayMenu(root)
				root.Children(func() {
					a.cardEls[7] = a.playerCard(card, parent)
				})
			}, overlayWidth, 400)
			t.Cleanup(tt.Close)
			tt.SetLocale("ja")
			tt.Frame()
			tt.Frame()
			buff, ok := tt.Find("Haste")
			if !ok {
				t.Fatal("buff badge missing")
			}
			if tc.ctrl {
				tt.HoldModifiers(ui.Ctrl)
			}
			tt.MoveTo(buff.Center())
			tt.Advance(400 * time.Millisecond)
			tt.Frame()
			got := a.buffTip.Peek()
			if got.Name != "Haste" || len(got.Stats) != 1 || got.Stats[0].Name != "Speed" {
				t.Fatalf("buff tip = %+v, want Haste with Speed effect", got)
			}
			if len(made) != 1 || !made[0].visible {
				t.Fatalf("buff tip window made=%d visible=%v, want one shown", len(made), len(made) == 1 && made[0].visible)
			}
			tt.PressButton(buff.Center(), 0, 1)
			dragged := tt.WindowDrags() > 0
			tt.ReleaseButton(buff.Center(), 0)
			if dragged != tc.wantDrag {
				t.Fatalf("dragged = %v, want %v", dragged, tc.wantDrag)
			}
			if tc.wantFocus != (focused == 7) {
				t.Fatalf("focused = %d, want focus %v", focused, tc.wantFocus)
			}
		})
	}
}
