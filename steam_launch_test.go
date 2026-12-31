package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestBitcraftLaunchOptions(t *testing.T) {
	exe := `C:\Apps\BitCraft Monitor\BitCraft Monitor.exe`
	otherExe := `D:\Tools\BitCraft Monitor\BitCraft Monitor.exe`
	hook := `"` + exe + `" --launch-game %command%`
	otherHook := `"` + otherExe + `" --launch-game %command%`
	foreign := `"C:\Tools\wrapper.exe" --launch-game %command% -high`
	cases := []struct {
		name    string
		current string
		exe     string
		enable  bool
		want    string
		wantErr bool
	}{
		{"enable empty", "", exe, true, hook, false},
		{"enable keeps flags", "-high", exe, true, hook + " -high", false},
		{"enable idempotent", hook, exe, true, hook, false},
		{"enable keeps flags idempotent", hook + " -high", exe, true, hook + " -high", false},
		{"enable updates path", otherHook + " -high", exe, true, hook + " -high", false},
		{"disable restores flags", hook + " -high", exe, false, "-high", false},
		{"disable leaves plain flags", "-high", exe, false, "-high", false},
		{"disable empty", "", exe, false, "", false},
		{"enable refuses custom command", "-foo %command%", exe, true, "", true},
		{"enable refuses uppercase command", "-foo %COMMAND%", exe, true, "", true},
		{"disable leaves custom command", "-foo %command%", exe, false, "-foo %command%", false},
		{"enable keeps leading options", "-foo " + otherHook + " -high", exe, true, "-foo " + hook + " -high", false},
		{"disable keeps leading options", "-foo " + hook + " -high", exe, false, "-foo -high", false},
		{"enable refuses foreign wrapper", foreign, exe, true, "", true},
		{"disable leaves foreign wrapper", foreign, exe, false, foreign, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bitcraftLaunchOptions(tc.current, tc.exe, tc.enable)
			if tc.wantErr {
				if !errors.Is(err, errSteamCustomOptions) {
					t.Fatalf("err = %v, want errSteamCustomOptions", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

const steamVDFFixture = `"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"apps"
				{
					"3454650"
					{
						"Playtime"		"10"
					}
					"42"
					{
						"LaunchOptions"		"-old"
					}
				}
			}
		}
	}
}`

const emptyAppsVDFFixture = `"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"apps"
				{
				}
			}
		}
	}
}`

func TestVDFSetLaunchOptions(t *testing.T) {
	hook := `"C:\Apps\BitCraft Monitor\BitCraft Monitor.exe" --launch-game %command% -high`
	got, err := vdfSetLaunchOptions(steamVDFFixture, "3454650", hook)
	if err != nil {
		t.Fatalf("set failed: %v", err)
	}
	value, ok, err := vdfGetLaunchOptions(got, "3454650")
	if err != nil || !ok || value != hook {
		t.Fatalf("get = %q, %v, %v; want %q, true, nil", value, ok, err, hook)
	}
	if !strings.Contains(got, "\"Playtime\"\t\t\"10\"") || !strings.Contains(got, "\"LaunchOptions\"\t\t\"-old\"") {
		t.Fatalf("other entries changed:\n%s", got)
	}

	replaced, err := vdfSetLaunchOptions(steamVDFFixture, "42", `-dx11`)
	if err != nil {
		t.Fatalf("replace failed: %v", err)
	}
	value, ok, err = vdfGetLaunchOptions(replaced, "42")
	if err != nil || !ok || value != `-dx11` {
		t.Fatalf("replaced get = %q, %v, %v", value, ok, err)
	}
	if !strings.Contains(replaced, "\"3454650\"") || !strings.Contains(replaced, "\"Playtime\"\t\t\"10\"") {
		t.Fatalf("other app changed:\n%s", replaced)
	}

	inserted, err := vdfSetLaunchOptions(emptyAppsVDFFixture, "3454650", hook)
	if err != nil {
		t.Fatalf("insert app failed: %v", err)
	}
	value, ok, err = vdfGetLaunchOptions(inserted, "3454650")
	if err != nil || !ok || value != hook {
		t.Fatalf("inserted app get = %q, %v, %v", value, ok, err)
	}
	if !strings.Contains(inserted, "\"3454650\"\n\t\t\t\t\t{\n\t\t\t\t\t\t\"LaunchOptions\"") {
		t.Fatalf("unexpected inserted formatting:\n%s", inserted)
	}

	if _, err := vdfSetLaunchOptions(`"broken"`, "3454650", hook); err == nil {
		t.Fatal("malformed VDF accepted")
	}
	if _, err := vdfSetLaunchOptions(steamVDFFixture, "3454650", "a\nb"); err == nil {
		t.Fatal("multiline value accepted")
	}

	withValue, err := vdfSetLaunchOptions(steamVDFFixture, "3454650", hook)
	if err != nil {
		t.Fatalf("insert into existing app failed: %v", err)
	}
	if value, ok, err := vdfGetLaunchOptions(withValue, "3454650"); err != nil || !ok || value != hook {
		t.Fatalf("inserted value = %q, %v, %v; want %q", value, ok, err, hook)
	}
	if !strings.Contains(withValue, "\"Playtime\"\t\t\"10\"") {
		t.Fatalf("existing app entry lost:\n%s", withValue)
	}
}

func TestVDFCRLF(t *testing.T) {
	hook := `"C:\Apps\BitCraft Monitor\BitCraft Monitor.exe" --launch-game %command%`
	crlf := strings.ReplaceAll(steamVDFFixture, "\n", "\r\n")
	edited, err := vdfSetLaunchOptions(crlf, "3454650", hook)
	if err != nil {
		t.Fatalf("set on CRLF failed: %v", err)
	}
	if value, ok, err := vdfGetLaunchOptions(edited, "3454650"); err != nil || !ok || value != hook {
		t.Fatalf("CRLF value = %q, %v, %v; want %q", value, ok, err, hook)
	}
	if !strings.Contains(edited, "\"Playtime\"\t\t\"10\"\r\n") {
		t.Fatalf("CRLF entry changed:\n%q", edited)
	}
	if strings.Contains(strings.ReplaceAll(edited, "\r\n", ""), "\n") {
		t.Fatalf("LF introduced into CRLF file:\n%q", edited)
	}

	removed, err := vdfRemoveLaunchOptions(crlf, "42")
	if err != nil {
		t.Fatalf("remove on CRLF failed: %v", err)
	}
	if strings.Contains(removed, `"42"`) || !strings.Contains(removed, `"3454650"`) {
		t.Fatalf("wrong app removed from CRLF file:\n%q", removed)
	}
	if strings.Contains(strings.ReplaceAll(removed, "\r\n", ""), "\n") {
		t.Fatalf("LF introduced into CRLF file:\n%q", removed)
	}
}

func TestVDFRemoveLaunchOptions(t *testing.T) {
	// App 42 has only LaunchOptions, so removing it removes the app block.
	removed, err := vdfRemoveLaunchOptions(steamVDFFixture, "42")
	if err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	if strings.Contains(removed, `"42"`) || strings.Contains(removed, `"-old"`) {
		t.Fatalf("app block 42 remained:\n%s", removed)
	}
	if value, ok, err := vdfGetLaunchOptions(removed, "42"); err != nil || ok || value != "" {
		t.Fatalf("app 42 after removal = %q, %v, %v", value, ok, err)
	}
	if !strings.Contains(removed, `"3454650"`) || !strings.Contains(removed, `"Playtime"`) {
		t.Fatalf("wrong app block removed:\n%s", removed)
	}

	// App 3454650 has another entry, so only the LaunchOptions line goes.
	withLaunch := strings.Replace(steamVDFFixture,
		"\"Playtime\"\t\t\"10\"",
		"\"Playtime\"\t\t\"10\"\n\t\t\t\t\t\t\"LaunchOptions\"\t\t\"-high\"", 1)
	removed, err = vdfRemoveLaunchOptions(withLaunch, "3454650")
	if err != nil {
		t.Fatalf("remove with other entry failed: %v", err)
	}
	if value, ok, err := vdfGetLaunchOptions(removed, "3454650"); err != nil || ok || value != "" {
		t.Fatalf("LaunchOptions after removal = %q, %v, %v", value, ok, err)
	}
	if !strings.Contains(removed, `"Playtime"`) {
		t.Fatalf("other entry removed:\n%s", removed)
	}

	// Removing from an app with no LaunchOptions is a no-op.
	unchanged, err := vdfRemoveLaunchOptions(steamVDFFixture, "3454650")
	if err != nil || unchanged != steamVDFFixture {
		t.Fatalf("no-op removal changed=%v err=%v", unchanged != steamVDFFixture, err)
	}
}

func TestVDFCaseInsensitiveAndEscapes(t *testing.T) {
	fixture := strings.ReplaceAll(steamVDFFixture, `"apps"`, `"Apps"`)
	fixture = strings.ReplaceAll(fixture, `"LaunchOptions"`, `"launchoptions"`)
	value, ok, err := vdfGetLaunchOptions(fixture, "42")
	if err != nil || !ok || value != "-old" {
		t.Fatalf("case-insensitive get = %q, %v, %v", value, ok, err)
	}
	hook := `"C:\A B\Monitor.exe" --launch-game %command% -high`
	edited, err := vdfSetLaunchOptions(fixture, "42", hook)
	if err != nil {
		t.Fatalf("set failed: %v", err)
	}
	value, ok, err = vdfGetLaunchOptions(edited, "42")
	if err != nil || !ok || value != hook {
		t.Fatalf("escaped get = %q, %v, %v", value, ok, err)
	}
}

func writeSteamVDF(t *testing.T, root, user, body string) string {
	t.Helper()
	path := filepath.Join(root, "userdata", user, "config", "localconfig.vdf")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUpdateSteamLaunchOptionsAccounts(t *testing.T) {
	root := t.TempDir()
	firstBody := strings.Replace(steamVDFFixture,
		"\"Playtime\"\t\t\"10\"",
		"\"Playtime\"\t\t\"10\"\n\t\t\t\t\t\t\"LaunchOptions\"\t\t\"-high\"", 1)
	first := writeSteamVDF(t, root, "111", firstBody)
	second := writeSteamVDF(t, root, "222", emptyAppsVDFFixture)

	exe := `C:\Apps\BitCraft Monitor\BitCraft Monitor.exe`
	hook := `"` + exe + `" --launch-game %command%`
	changed, err := updateSteamLaunchOptions(root, "3454650", exe, true, func() error { return errBitcraftRunning })
	if !errors.Is(err, errBitcraftRunning) || changed {
		t.Fatalf("running game enable changed=%v err=%v", changed, err)
	}
	changed, err = updateSteamLaunchOptions(root, "3454650", exe, true, func() error { return nil })
	if err != nil || !changed {
		t.Fatalf("enable changed=%v err=%v", changed, err)
	}
	want := map[string]string{first: hook + " -high", second: hook}
	for _, path := range []string{first, second} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		value, ok, err := vdfGetLaunchOptions(string(data), "3454650")
		if err != nil || !ok || value != want[path] {
			t.Fatalf("%s launch options = %q, %v, %v; want %q", path, value, ok, err, want[path])
		}
		backup, err := os.ReadFile(path + steamLaunchBackupSuffix)
		if err != nil {
			t.Fatalf("backup missing for %s: %v", path, err)
		}
		if len(backup) == 0 {
			t.Fatalf("empty backup for %s", path)
		}
	}

	changed, err = updateSteamLaunchOptions(root, "3454650", exe, true, func() error { return nil })
	if err != nil || changed {
		t.Fatalf("second enable changed=%v err=%v", changed, err)
	}

	changed, err = updateSteamLaunchOptions(root, "3454650", exe, false, func() error { return errSteamRunning })
	if !errors.Is(err, errSteamRunning) || changed {
		t.Fatalf("running disable changed=%v err=%v", changed, err)
	}

	changed, err = updateSteamLaunchOptions(root, "3454650", exe, false, func() error { return nil })
	if err != nil || !changed {
		t.Fatalf("disable changed=%v err=%v", changed, err)
	}
	firstData, _ := os.ReadFile(first)
	if value, ok, err := vdfGetLaunchOptions(string(firstData), "3454650"); err != nil || !ok || value != "-high" {
		t.Fatalf("first after disable = %q, %v, %v; want -high", value, ok, err)
	}
	secondData, _ := os.ReadFile(second)
	if value, ok, err := vdfGetLaunchOptions(string(secondData), "3454650"); err != nil || ok || value != "" {
		t.Fatalf("second after disable = %q, %v, %v; want no LaunchOptions", value, ok, err)
	}
	if string(secondData) != emptyAppsVDFFixture {
		t.Fatalf("second account was not restored exactly:\n%s", secondData)
	}
	changed, err = updateSteamLaunchOptions(root, "3454650", exe, false, func() error { return nil })
	if err != nil || changed {
		t.Fatalf("second disable changed=%v err=%v", changed, err)
	}
	changed, err = updateSteamLaunchOptions(root, "3454650", exe, false, func() error { return errSteamRunning })
	if err != nil || changed {
		t.Fatalf("no-op disable while running changed=%v err=%v", changed, err)
	}
}

func TestUpdateSteamLaunchOptionsRollsBackOnWriteError(t *testing.T) {
	root := t.TempDir()
	first := writeSteamVDF(t, root, "111", emptyAppsVDFFixture)
	second := writeSteamVDF(t, root, "222", emptyAppsVDFFixture)
	if err := os.Mkdir(second+".bitcraft-monitor.tmp", 0o755); err != nil {
		t.Fatal(err)
	}

	changed, err := updateSteamLaunchOptions(root, "3454650", `C:\Monitor.exe`, true, func() error { return nil })
	if err == nil || changed {
		t.Fatalf("changed=%v err=%v, want write error", changed, err)
	}
	after, readErr := os.ReadFile(first)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != emptyAppsVDFFixture {
		t.Fatalf("first account not restored:\n%s", after)
	}
}

func TestPlanSteamLaunchOptionsDoesNotWrite(t *testing.T) {
	root := t.TempDir()
	path := writeSteamVDF(t, root, "111", emptyAppsVDFFixture)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := planSteamLaunchOptions(root, "3454650", `C:\Monitor.exe`, true, func() error { return nil })
	if err != nil || len(changes) != 1 {
		t.Fatalf("changes=%d err=%v", len(changes), err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("plan wrote to the config")
	}
	if _, err := planSteamLaunchOptions(root, "3454650", `C:\Monitor.exe`, true, func() error { return errSteamRunning }); !errors.Is(err, errSteamRunning) {
		t.Fatalf("blocked plan err = %v", err)
	}
	changes, err = planSteamLaunchOptions(root, "3454650", `C:\Monitor.exe`, false, func() error { return errSteamRunning })
	if err != nil || len(changes) != 0 {
		t.Fatalf("no-op plan changes=%d err=%v", len(changes), err)
	}
}

func TestUpdateSteamLaunchOptionsRefusesCustomOptionsAtomically(t *testing.T) {
	root := t.TempDir()
	plain := writeSteamVDF(t, root, "111", emptyAppsVDFFixture)
	customBody := strings.Replace(steamVDFFixture,
		"\"Playtime\"\t\t\"10\"",
		"\"Playtime\"\t\t\"10\"\n\t\t\t\t\t\t\"LaunchOptions\"\t\t\"-foo %command%\"", 1)
	custom := writeSteamVDF(t, root, "222", customBody)
	beforePlain, _ := os.ReadFile(plain)
	beforeCustom, _ := os.ReadFile(custom)

	_, err := updateSteamLaunchOptions(root, "3454650", `C:\Monitor.exe`, true, func() error { return nil })
	if !errors.Is(err, errSteamCustomOptions) {
		t.Fatalf("err = %v, want errSteamCustomOptions", err)
	}
	afterPlain, _ := os.ReadFile(plain)
	afterCustom, _ := os.ReadFile(custom)
	if string(afterPlain) != string(beforePlain) || string(afterCustom) != string(beforeCustom) {
		t.Fatal("files changed despite refused custom launch options")
	}
}

func TestDevBuildCannotEnableSteamHook(t *testing.T) {
	if !mygo.IsDev() {
		t.Skip("production test build")
	}
	if _, err := checkSteamBitcraftLaunchHook(true); !errors.Is(err, errSteamDevBuild) {
		t.Fatalf("preflight err = %v, want errSteamDevBuild", err)
	}
	if _, err := setSteamBitcraftLaunchHook(true); !errors.Is(err, errSteamDevBuild) {
		t.Fatalf("set err = %v, want errSteamDevBuild", err)
	}
	if got := steamHookErrorMessage(errSteamDevBuild); got == "" {
		t.Fatal("dev build error message is empty")
	}
}

func TestSteamLaunchMode(t *testing.T) {
	if _, ok := steamLaunchMode([]string{"--other"}); ok {
		t.Fatal("unrelated flag treated as Steam launch")
	}
	args, ok := steamLaunchMode([]string{"--launch-game", `C:\Game\BitCraft.exe`, "-high"})
	if !ok || len(args) != 2 || args[0] != `C:\Game\BitCraft.exe` || args[1] != "-high" {
		t.Fatalf("args = %v, ok = %v", args, ok)
	}
}

func TestRunSteamGame(t *testing.T) {
	type started struct {
		exe  string
		args []string
		dir  string
	}
	var calls []started
	gameWaited := false
	start := func(exe string, args []string, dir string) (func() error, error) {
		calls = append(calls, started{exe: exe, args: args, dir: dir})
		return func() error {
			if exe == `P:\Game\BitCraft.exe` {
				gameWaited = true
			}
			return nil
		}, nil
	}
	err := runSteamGameWith(
		[]string{`P:\Game\BitCraft.exe`, "-high"},
		func() (string, error) { return `C:\Apps\BitCraft Monitor.exe`, nil },
		start, start, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("started %d processes, want 2: %+v", len(calls), calls)
	}
	if calls[0].exe != `P:\Game\BitCraft.exe` || len(calls[0].args) != 1 || calls[0].args[0] != "-high" || calls[0].dir != `P:\Game` {
		t.Fatalf("game start = %+v", calls[0])
	}
	if calls[1].exe != `C:\Apps\BitCraft Monitor.exe` || len(calls[1].args) != 0 || calls[1].dir != "" {
		t.Fatalf("monitor start = %+v", calls[1])
	}
	if !gameWaited {
		t.Fatal("game wait was not called")
	}

	failed := false
	err = runSteamGameWith(
		[]string{`P:\Game\BitCraft.exe`},
		func() (string, error) { failed = true; return "", nil },
		func(string, []string, string) (func() error, error) { return nil, errors.New("cannot start game") },
		start,
		nil,
	)
	if err == nil || failed {
		t.Fatalf("game start failure err=%v monitorExe called=%v", err, failed)
	}

	var monitorErr error
	gameWaited = false
	err = runSteamGameWith(
		[]string{`P:\Game\BitCraft.exe`},
		func() (string, error) { return `C:\Apps\BitCraft Monitor.exe`, nil },
		func(exe string, args []string, dir string) (func() error, error) {
			return func() error { gameWaited = true; return nil }, nil
		},
		func(exe string, args []string, dir string) (func() error, error) {
			return nil, errors.New("cannot start monitor")
		},
		func(err error) { monitorErr = err },
	)
	if err != nil || monitorErr == nil || !gameWaited {
		t.Fatalf("monitor failure err=%v reported=%v gameWaited=%v", err, monitorErr, gameWaited)
	}
}
