//go:build !windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func rootWindowAtScreenPoint(mygo.Point) (uintptr, bool) { return 0, false }
func modifierComboHeld(ui.Modifiers) bool                { return false }

func modifierComboMatches(ui.Modifiers) bool { return false }

func switchWindowKeyState(uint32) (bool, bool) { return false, false }

func releaseMiddleMouseButton() bool { return false }
