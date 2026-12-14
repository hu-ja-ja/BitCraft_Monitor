//go:build !windows

package main

// No window focusing off Windows: callers fall back to the overlay.
func enumerateGameWindows() []gameWindowCandidate { return nil }

func activateGameWindow(gameWindowCandidate) bool { return false }
