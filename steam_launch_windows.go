//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const wmiStartTimeout = 5 * time.Second

func systemUILocale() string {
	langs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(langs) == 0 {
		return ""
	}
	return langs[0]
}

func steamMessageBox(title, text string) {
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(0, message, caption, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

func steamConfirmBox(title, text string) bool {
	const messageBoxYes = 6
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false
	}
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return false
	}
	ret, _ := windows.MessageBox(0, message, caption, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2|windows.MB_SETFOREGROUND)
	return ret == messageBoxYes
}

// startSteamUIProcess starts the Monitor UI through the local WMI service
// instead of as a child of the Steam-launched process. Steam tracks the game
// launcher's process tree, so a direct child UI would keep playtime counting
// and receive the game's overlay after BitCraft exits.
func startSteamUIProcess(exe string, args []string, dir string) (func() error, error) {
	commandLine := windows.EscapeArg(exe)
	for _, arg := range args {
		commandLine += " " + windows.EscapeArg(arg)
	}
	if dir == "" {
		dir = filepath.Dir(exe)
	}
	done := make(chan error, 1)
	go func() { done <- startProcessThroughWMI(commandLine, dir) }()
	select {
	case err := <-done:
		if err != nil {
			return nil, err
		}
		return func() error { return nil }, nil
	case <-time.After(wmiStartTimeout):
		return nil, fmt.Errorf("WMI process start timed out after %s", wmiStartTimeout)
	}
}

func startProcessThroughWMI(commandLine, dir string) error {
	initialized := true
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		oleErr, ok := err.(*ole.OleError)
		if !ok || oleErr.Code() != 1 { // S_FALSE means COM is already initialized on this thread.
			return err
		}
		initialized = false
	}
	if initialized {
		defer ole.CoUninitialize()
	}
	unknown, err := oleutil.CreateObject("WbemScripting.SWbemLocator")
	if err != nil {
		return fmt.Errorf("WMI locator: %w", err)
	}
	defer unknown.Release()
	locator, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer locator.Release()
	services, err := oleutil.CallMethod(locator, "ConnectServer", ".", `root\cimv2`)
	if err != nil {
		return fmt.Errorf("WMI connect: %w", err)
	}
	defer services.Clear()
	process, err := oleutil.CallMethod(services.ToIDispatch(), "Get", "Win32_Process")
	if err != nil {
		return fmt.Errorf("WMI process class: %w", err)
	}
	defer process.Clear()
	result, err := oleutil.CallMethod(process.ToIDispatch(), "Create", commandLine, dir)
	if err != nil {
		return fmt.Errorf("WMI process create: %w", err)
	}
	defer result.Clear()
	code, err := variantInt(result)
	if err != nil {
		return fmt.Errorf("WMI process result: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("WMI process create returned %d", code)
	}
	return nil
}

func variantInt(v *ole.VARIANT) (int64, error) {
	switch n := v.Value().(type) {
	case int32:
		return int64(n), nil
	case uint32:
		return int64(n), nil
	case int64:
		return n, nil
	default:
		return 0, fmt.Errorf("unexpected value %v", v.Value())
	}
}

func steamIsRunning() bool { return processRunning("steam.exe") }

func bitcraftIsRunning() bool { return processRunning("BitCraft.exe") }

func processRunning(name string) bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return false
	}
	for {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), name) {
			return true
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			return false
		}
	}
}

func steamInstallRoot() (string, error) {
	for _, key := range []struct {
		root        registry.Key
		path, value string
	}{
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"},
	} {
		value, ok := registryString(key.root, key.path, key.value)
		if !ok {
			continue
		}
		root := filepath.Clean(filepath.FromSlash(value))
		if info, err := os.Stat(filepath.Join(root, "userdata")); err == nil && info.IsDir() {
			return root, nil
		}
	}
	return "", errSteamNotFound
}

func registryString(root registry.Key, path, name string) (string, bool) {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if err != nil || strings.TrimSpace(value) == "" {
		return "", false
	}
	return value, true
}
