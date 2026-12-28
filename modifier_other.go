//go:build !windows

package main

import "github.com/egoist/mygo/ui"

func modifierComboHeld(ui.Modifiers) bool { return false }

func switchWindowKeyState(uint32) (bool, bool) { return false, false }

func releaseMiddleMouseButton() bool { return false }
