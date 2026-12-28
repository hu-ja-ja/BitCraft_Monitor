//go:build windows

package main

import "github.com/egoist/mygo/ui"

var procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")

// modifierComboHeld reports whether every modifier in mods is down, whichever
// window has the keyboard.
func modifierComboHeld(mods ui.Modifiers) bool {
	if mods == 0 {
		return false
	}
	for _, key := range [...]struct {
		mod ui.Modifiers
		vk  uintptr
	}{
		{ui.Ctrl, 0x11},
		{ui.Alt, 0x12},
		{ui.Shift, 0x10},
	} {
		if mods&key.mod == 0 {
			continue
		}
		if r, _, _ := procGetAsyncKeyState.Call(key.vk); r&0x8000 == 0 {
			return false
		}
	}
	return true
}
