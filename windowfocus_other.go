//go:build !windows

package main

// No window focusing off Windows: callers fall back to the overlay.
func enumerateGameWindows() []gameWindowCandidate { return nil }

func foregroundGameWindow() uintptr { return 0 }

func activateGameWindow(gameWindowCandidate) bool { return false }
