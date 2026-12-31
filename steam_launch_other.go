//go:build !windows

package main

func startSteamUIProcess(exe string, args []string, dir string) (func() error, error) {
	return startSteamProcess(exe, args, dir)
}

func steamIsRunning() bool { return false }

func bitcraftIsRunning() bool { return false }

func steamInstallRoot() (string, error) { return "", errSteamNotFound }

func systemUILocale() string { return "" }

func steamMessageBox(title, text string) {}

func steamConfirmBox(title, text string) bool { return false }
