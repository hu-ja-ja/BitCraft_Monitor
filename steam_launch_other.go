//go:build !windows

package main

func steamIsRunning() bool { return false }

func bitcraftIsRunning() bool { return false }

func steamInstallRoot() (string, error) { return "", errSteamNotFound }

func systemUILocale() string { return "" }

func steamMessageBox(title, text string) {}

func steamConfirmBox(title, text string) bool { return false }
