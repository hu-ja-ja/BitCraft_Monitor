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
