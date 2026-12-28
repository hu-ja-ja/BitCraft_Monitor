package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func cand(hwnd uintptr, pid uint32, owner, sandbox string) gameWindowCandidate {
	return gameWindowCandidate{HWND: hwnd, PID: pid, Owner: owner, Sandbox: sandbox}
}

func TestPickGameWindow(t *testing.T) {
	acc := bitcraft.Account{EntityID: 111, Username: "HUJAJA"}
	alt := bitcraft.Account{EntityID: 222, Username: "HUJAJAJA"}
	instances := []previewInstance{
		{InstanceID: "steam1", LocalUsername: "bitcraft1", OverlayNickname: "HUJAJA", EntityID: "999"},
		{InstanceID: "steam2", LocalUsername: "bitcraft2", OverlayNickname: "ALT", EntityID: "111"},
	}
	windows := []gameWindowCandidate{
		cand(10, 1, "bitcraft1", ""),
		cand(20, 2, "bitcraft2", ""),
		cand(30, 3, "owner", ""),
	}

	tests := []struct {
		name      string
		acc       bitcraft.Account
		accounts  []bitcraft.Account // nil means just acc
		instances []previewInstance
		cands     []gameWindowCandidate
		soleOn    bool
		wantHWND  uintptr
		wantOK    bool
	}{
		{"entity id beats nickname", acc, nil, instances, windows, false, 20, true},
		{"nickname when entity unset", acc, nil, []previewInstance{
			{LocalUsername: "bitcraft1", OverlayNickname: "HUJAJA"},
		}, windows, false, 10, true},
		{"manual window key beats entity", bitcraft.Account{EntityID: 111, Username: "HUJAJA", WindowKey: "bitcraft1"}, nil, instances, windows, false, 10, true},
		{"manual key matches sandbox", bitcraft.Account{EntityID: 111, Username: "HUJAJA", WindowKey: "AltBox"}, nil, nil,
			[]gameWindowCandidate{cand(10, 1, "owner", "AltBox"), cand(20, 2, "bitcraft1", "")}, false, 10, true},
		{"manual key matches owner user", bitcraft.Account{EntityID: 111, Username: "HUJAJA", WindowKey: "Owner"}, nil, instances,
			[]gameWindowCandidate{cand(10, 1, "owner", ""), cand(20, 2, "bitcraft2", "")}, false, 10, true},
		{"sandbox named after player", acc, nil, nil,
			[]gameWindowCandidate{cand(10, 1, "owner", "HUJAJA"), cand(20, 2, "owner", "Other")}, false, 10, true},
		{"only window when sole online", acc, []bitcraft.Account{acc, alt}, nil,
			[]gameWindowCandidate{cand(10, 1, "owner", "")}, true, 10, true},
		{"only window blocked when not sole online", acc, []bitcraft.Account{acc, alt}, nil,
			[]gameWindowCandidate{cand(10, 1, "owner", "")}, false, 0, false},
		{"stale nickname owner absent but sole online uses only window", acc, nil, []previewInstance{
			{LocalUsername: "bitcraft9", OverlayNickname: "HUJAJA"},
		}, []gameWindowCandidate{cand(10, 1, "owner", "")}, true, 10, true},
		{"stale nickname owner absent and not sole online", acc, nil, []previewInstance{
			{LocalUsername: "bitcraft9", OverlayNickname: "HUJAJA"},
		}, []gameWindowCandidate{cand(10, 1, "owner", "")}, false, 0, false},
		{"elimination picks the unclaimed window", acc, []bitcraft.Account{acc, alt}, []previewInstance{
			{LocalUsername: "bitcraft2", OverlayNickname: "HUJAJAJA"},
		}, []gameWindowCandidate{cand(10, 1, "owner", ""), cand(20, 2, "bitcraft2", "")}, false, 10, true},
		{"elimination with two unclaimed fails", acc, []bitcraft.Account{acc, alt}, []previewInstance{
			{LocalUsername: "bitcraft2", OverlayNickname: "HUJAJAJA"},
		}, []gameWindowCandidate{cand(10, 1, "owner", ""), cand(20, 2, "bitcraft2", ""), cand(30, 3, "other", "")}, false, 0, false},
		{"ambiguous owners no match", acc, nil, nil, windows, false, 0, false},
		{"manual key matching two processes is ambiguous", bitcraft.Account{EntityID: 111, Username: "HUJAJA", WindowKey: "bitcraft1"}, nil, nil,
			[]gameWindowCandidate{cand(10, 1, "bitcraft1", ""), cand(20, 2, "bitcraft1", "")}, false, 0, false},
		{"same process two windows still single", acc, nil, nil,
			[]gameWindowCandidate{cand(10, 1, "someone", ""), cand(11, 1, "someone", "")}, true, 10, true},
		{"case and spaces ignored", bitcraft.Account{EntityID: 111, Username: "HUJAJA", WindowKey: " BitCraft1 "}, nil, nil,
			[]gameWindowCandidate{cand(10, 1, "BITCRAFT1", ""), cand(20, 2, "other", "")}, false, 10, true},
		{"manual key typo does not fall through to nickname", bitcraft.Account{EntityID: 111, Username: "HUJAJA", WindowKey: "bitcraft9"}, nil, instances, windows, true, 0, false},
		{"second duplicate instance tried", acc, nil, []previewInstance{
			{LocalUsername: "bitcraft9", OverlayNickname: "HUJAJA"},
			{LocalUsername: "bitcraft1", OverlayNickname: "HUJAJA"},
		}, windows, false, 10, true},
		{"local username with spaces", acc, nil, []previewInstance{
			{LocalUsername: " bitcraft1 ", OverlayNickname: "HUJAJA"},
		}, windows, false, 10, true},
		{"unknown owners and multiple windows", acc, nil, nil,
			[]gameWindowCandidate{cand(10, 1, "", ""), cand(20, 2, "", "")}, true, 0, false},
		{"no windows", acc, nil, instances, nil, true, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			accounts := tc.accounts
			if accounts == nil {
				accounts = []bitcraft.Account{tc.acc}
			}
			got, ok := pickGameWindow(tc.acc, accounts, tc.instances, tc.cands, tc.soleOn)
			if ok != tc.wantOK || (ok && got.HWND != tc.wantHWND) {
				t.Fatalf("pickGameWindow = (%+v, %v), want hwnd %d ok %v", got, ok, tc.wantHWND, tc.wantOK)
			}
		})
	}
}

func TestParseSandboxName(t *testing.T) {
	tests := map[string]string{
		"[#] [MyBox] BitCraft [#]":    "MyBox",
		"[12] [Box-1] BitCraft [3]":   "Box-1",
		"BitCraft":                    "",
		"Some other window":           "",
		"[#] [ spaced ] BitCraft [#]": "spaced",
	}
	for title, want := range tests {
		if got := parseSandboxName(title); got != want {
			t.Errorf("parseSandboxName(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestEntityMatches(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{"111", true},
		{" 111 ", true},
		{"", false},
		{"99999999999999999999999999", false}, // overflows uint64, must not wrap onto 111
		{"abc", false},
	}
	for _, tc := range tests {
		if got := entityMatches(tc.raw, 111); got != tc.want {
			t.Errorf("entityMatches(%q, 111) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestLoadPreviewInstancesFrom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"mode":"native","native_mode":{"instances":[
		{"instance_id":"steam1","local_username":"bitcraft1","overlay_nickname":"HUJAJA","entity_id":"","password_encrypted":"secret"},
		{"instance_id":"steam2","local_username":"bitcraft2","overlay_nickname":"ALT","entity_id":111}
	]}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := loadPreviewInstancesFrom(path)
	if len(got) != 2 || got[0].LocalUsername != "bitcraft1" || got[1].EntityID != "111" {
		t.Fatalf("loadPreviewInstancesFrom = %+v", got)
	}
	if got := loadPreviewInstancesFrom(filepath.Join(t.TempDir(), "missing.json")); got != nil {
		t.Fatalf("missing file = %v, want nil", got)
	}
}

func TestTrackedGameWindowsAccountOrderAndDedup(t *testing.T) {
	a := bitcraft.Account{EntityID: 1, Username: "Alice", WindowKey: "owner"}
	b := bitcraft.Account{EntityID: 2, Username: "Bob", WindowKey: "sandbox1"}
	c := bitcraft.Account{EntityID: 3, Username: "Cara", WindowKey: "missing"}
	d := bitcraft.Account{EntityID: 4, Username: "Dan", WindowKey: "owner"}
	views := []bitcraft.AccountView{
		{EntityID: 1, Online: true},
		{EntityID: 2, Online: true},
		{EntityID: 3, Online: false},
		{EntityID: 4, Online: false},
	}
	windows := []gameWindowCandidate{
		cand(20, 2, "sandbox1", ""),
		cand(10, 1, "owner", ""),
	}

	got := trackedGameWindows([]bitcraft.Account{b, c, a, d}, views, nil, windows)
	if len(got) != 2 || got[0].HWND != 20 || got[1].HWND != 10 {
		t.Fatalf("trackedGameWindows = %+v, want Bob's window then Alice's deduped", got)
	}
	if got := trackedGameWindows(nil, views, nil, windows); len(got) != 0 {
		t.Fatalf("trackedGameWindows without accounts = %+v, want empty", got)
	}
}

func TestAccountByPID(t *testing.T) {
	a := bitcraft.Account{EntityID: 1, Username: "Alice", WindowKey: "owner"}
	b := bitcraft.Account{EntityID: 2, Username: "Bob", WindowKey: "sandbox1"}
	accounts := []bitcraft.Account{a, b}
	views := []bitcraft.AccountView{{EntityID: 1, Online: true}, {EntityID: 2, Online: true}}
	candidates := []gameWindowCandidate{cand(10, 7, "owner", ""), cand(20, 8, "sandbox1", "")}

	if m := accountByPID(accounts, views, nil, candidates); m[7] != 1 || m[8] != 2 || len(m) != 2 {
		t.Fatalf("accountByPID = %v, want map[7:1 8:2]", m)
	}
	// An account whose window resolution is ambiguous is not mapped.
	unkeyed := bitcraft.Account{EntityID: 3, Username: "Cara"}
	ambiguous := []gameWindowCandidate{cand(10, 7, "owner", ""), cand(20, 8, "owner", "")}
	if m := accountByPID([]bitcraft.Account{unkeyed}, nil, nil, ambiguous); len(m) != 0 {
		t.Fatalf("accountByPID ambiguous = %v, want empty", m)
	}
}

func TestFocusWatcherToggleAndReresolve(t *testing.T) {
	pid := uint32(7)
	enabled := true
	resolves := 0
	var applied []uint64
	w := &focusWatcher{
		enabled:    func() bool { return enabled },
		foreground: func() uint32 { return pid },
		isGame:     func(p uint32) bool { return p == 7 },
		resolve: func() map[uint32]uint64 {
			resolves++
			return map[uint32]uint64{7: 1}
		},
		apply: func(id uint64) { applied = append(applied, id) },
	}

	w.tick()
	w.tick()
	if resolves != 1 || len(applied) != 1 || applied[0] != 1 {
		t.Fatalf("first focus: resolves=%d applied=%v, want 1 resolve and [1]", resolves, applied)
	}

	pid = 9
	w.tick()
	w.tick()
	if resolves != 1 || len(applied) != 2 || applied[1] != 0 {
		t.Fatalf("other app: resolves=%d applied=%v, want mark cleared without resolving", resolves, applied)
	}

	pid = 7
	w.tick()
	if len(applied) != 3 || applied[2] != 1 {
		t.Fatalf("game focus again: applied=%v, want 1", applied)
	}

	enabled = false
	before := resolves
	w.tick()
	w.tick()
	if resolves != before || len(applied) != 4 || applied[3] != 0 {
		t.Fatalf("disabled: resolves=%d before=%d applied=%v, want cleared without resolving", resolves, before, applied)
	}

	enabled = true
	w.tick()
	if resolves != before+1 || len(applied) != 5 || applied[4] != 1 {
		t.Fatalf("re-enabled: resolves=%d before=%d applied=%v, want 1 resolve and [.. 1]", resolves, before, applied)
	}

	w.refresh(7)
	if resolves != before+2 {
		t.Fatalf("periodic refresh resolves=%d, want %d", resolves, before+2)
	}
	w.refresh(9)
	if resolves != before+2 {
		t.Fatalf("refresh for non-game resolved, resolves=%d", resolves)
	}
}

func TestActivateWithHooks(t *testing.T) {
	const target uintptr = 20
	t.Run("nudge succeeds after refused foreground", func(t *testing.T) {
		foreground := uintptr(10)
		raises, nudges, sets := 0, 0, 0
		ok := activateWithHooks(target, activationHooks{
			foreground:    func() uintptr { return foreground },
			threadOf:      func(uintptr) uint32 { return 111 },
			currentThread: func() uint32 { return 9 },
			raise:         func(uintptr) { raises++ },
			setForeground: func(uintptr) {
				sets++
				if sets == 2 {
					foreground = target
				}
			},
			nudge:          func() { nudges++ },
			waitForeground: func(h uintptr) bool { return foreground == h },
			attach:         func(uint32, uint32) bool { t.Fatal("attach called on fast path"); return false },
			detach:         func(uint32, uint32) { t.Fatal("detach called on fast path") },
		})
		if !ok || raises != 1 || nudges != 1 || sets != 2 {
			t.Fatalf("activate = %v, raises=%d nudges=%d sets=%d", ok, raises, nudges, sets)
		}
	})

	t.Run("fallback attaches old foreground only", func(t *testing.T) {
		foreground := uintptr(10)
		sets := 0
		var attachedTo, detachedTo uint32
		ok := activateWithHooks(target, activationHooks{
			foreground:    func() uintptr { return foreground },
			threadOf:      func(h uintptr) uint32 { return map[uintptr]uint32{10: 111, target: 222}[h] },
			currentThread: func() uint32 { return 9 },
			raise:         func(uintptr) {},
			setForeground: func(uintptr) {
				sets++
				if sets == 3 {
					foreground = target
				}
			},
			nudge:          func() {},
			waitForeground: func(h uintptr) bool { return foreground == h },
			attach:         func(_, thread uint32) bool { attachedTo = thread; return true },
			detach:         func(_, thread uint32) { detachedTo = thread },
		})
		if !ok || sets != 3 || attachedTo != 111 || detachedTo != 111 {
			t.Fatalf("activate = %v sets=%d attach=%d detach=%d, want target through old thread 111", ok, sets, attachedTo, detachedTo)
		}
	})

	t.Run("target foreground during wait skips attach", func(t *testing.T) {
		reads, attached := 0, false
		ok := activateWithHooks(target, activationHooks{
			foreground: func() uintptr {
				reads++
				if reads >= 2 {
					return target
				}
				return 10
			},
			threadOf:       func(uintptr) uint32 { return 222 },
			currentThread:  func() uint32 { return 9 },
			raise:          func(uintptr) {},
			setForeground:  func(uintptr) {},
			nudge:          func() {},
			waitForeground: func(uintptr) bool { return false },
			attach:         func(uint32, uint32) bool { attached = true; return true },
			detach:         func(uint32, uint32) {},
		})
		if !ok || attached {
			t.Fatalf("activate = %v attached=%v, want true without attaching to target", ok, attached)
		}
	})
}

func TestShouldReleaseMiddleBeforeSwitch(t *testing.T) {
	if !shouldReleaseMiddleBeforeSwitch(20, 10, uint32('W')) ||
		!shouldReleaseMiddleBeforeSwitch(20, 10, switchWindowMouseVK(5)) {
		t.Fatal("keyboard/Mouse5 switch should release a held middle button")
	}
	if shouldReleaseMiddleBeforeSwitch(20, 10, switchWindowMouseVK(3)) {
		t.Fatal("middle-button switch should not release its own input")
	}
	if shouldReleaseMiddleBeforeSwitch(20, 10, 0) {
		t.Fatal("disabled switch should not release middle button")
	}
	if shouldReleaseMiddleBeforeSwitch(10, 10, uint32('W')) {
		t.Fatal("same-window switch should not release middle button")
	}
}

func TestSwitchGameWindowsFrom(t *testing.T) {
	a := &App{}
	alice := bitcraft.Account{EntityID: 1, Username: "Alice", WindowKey: "owner"}
	bob := bitcraft.Account{EntityID: 2, Username: "Bob", WindowKey: "sandbox1"}
	accounts := []bitcraft.Account{alice, bob}
	views := []bitcraft.AccountView{{EntityID: 1, Online: true}, {EntityID: 2, Online: true}}
	candidates := []gameWindowCandidate{cand(10, 1, "owner", ""), cand(20, 2, "sandbox1", "")}
	var activated []uintptr
	activate := func(c gameWindowCandidate) bool {
		activated = append(activated, c.HWND)
		return true
	}

	a.switchGameWindowsFrom(0, accounts, views, nil, candidates, activate)
	if len(activated) != 0 || a.lastSwitchedGameHWND != 0 {
		t.Fatalf("switch with no foreground activated %v, cursor %d", activated, a.lastSwitchedGameHWND)
	}
	a.switchGameWindowsFrom(10, accounts, views, nil, candidates, activate)
	if len(activated) != 1 || activated[0] != 20 || a.lastSwitchedGameHWND != 20 {
		t.Fatalf("first switch activated %v, cursor %d; want [20] and 20", activated, a.lastSwitchedGameHWND)
	}
	a.switchGameWindowsFrom(20, accounts, views, nil, candidates, activate)
	if len(activated) != 2 || activated[1] != 10 || a.lastSwitchedGameHWND != 10 {
		t.Fatalf("second switch activated %v, cursor %d; want [20 10] and 10", activated, a.lastSwitchedGameHWND)
	}
	a.switchGameWindowsFrom(10, accounts, views, nil, candidates, activate)
	if len(activated) != 3 || activated[2] != 20 || a.lastSwitchedGameHWND != 20 {
		t.Fatalf("third switch activated %v, cursor %d; want [20 10 20] and 20", activated, a.lastSwitchedGameHWND)
	}
}

func TestNextGameWindow(t *testing.T) {
	windows := []gameWindowCandidate{cand(10, 1, "", ""), cand(20, 2, "", ""), cand(30, 3, "", "")}
	tests := []struct {
		name   string
		active uintptr
		last   uintptr
		want   uintptr
	}{
		{"last cursor wins", 20, 10, 20},
		{"last wraps", 10, 30, 10},
		{"stale last falls back to active", 20, 99, 30},
		{"active at end wraps", 30, 0, 10},
		{"stale last and active go first", 99, 98, 10},
	}
	for _, tc := range tests {
		got, ok := nextGameWindow(windows, tc.active, tc.last)
		if !ok || got.HWND != tc.want {
			t.Errorf("%s: nextGameWindow = (%d, %v), want %d", tc.name, got.HWND, ok, tc.want)
		}
	}
	if _, ok := nextGameWindow(nil, 10, 10); ok {
		t.Fatal("nextGameWindow matched with no windows")
	}
}
