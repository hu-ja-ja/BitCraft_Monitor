//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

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
