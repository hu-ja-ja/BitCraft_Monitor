//go:build windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	procMouseEvent       = user32.NewProc("mouse_event")
	procWindowFromPoint  = user32.NewProc("WindowFromPoint")
	procGetAncestor      = user32.NewProc("GetAncestor")
)

// rootWindowAtScreenPoint reports the top-level window under a screen point.
func rootWindowAtScreenPoint(p mygo.Point) (uintptr, bool) {
	// WindowFromPoint takes POINT by value, packed as X and Y on Win64.
	point := uintptr(uint64(uint32(int32(p.X))) | uint64(uint32(int32(p.Y)))<<32)
	hwnd, _, _ := procWindowFromPoint.Call(point)
	if hwnd == 0 {
		return 0, true
	}
	root, _, _ := procGetAncestor.Call(hwnd, 2) // GA_ROOT
	if root != 0 {
		return root, true
	}
	return hwnd, true
}

// modifierComboHeld reports whether every modifier in mods is down, whichever
// window has the keyboard.
func modifierComboHeld(mods ui.Modifiers) bool {
	if mods == 0 {
		return false
	}
	if mods&ui.Super != 0 {
		left, _, _ := procGetAsyncKeyState.Call(0x5B)
		right, _, _ := procGetAsyncKeyState.Call(0x5C)
		if left&0x8000 == 0 && right&0x8000 == 0 {
			return false
		}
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

func modifierComboMatches(mods ui.Modifiers) bool {
	if mods == 0 {
		return false
	}
	var held ui.Modifiers
	for _, key := range [...]struct {
		mod ui.Modifiers
		vk  uintptr
	}{
		{ui.Ctrl, 0x11},
		{ui.Alt, 0x12},
		{ui.Shift, 0x10},
	} {
		if r, _, _ := procGetAsyncKeyState.Call(key.vk); r&0x8000 != 0 {
			held |= key.mod
		}
	}
	left, _, _ := procGetAsyncKeyState.Call(0x5B)
	right, _, _ := procGetAsyncKeyState.Call(0x5C)
	if left&0x8000 != 0 || right&0x8000 != 0 {
		held |= ui.Super
	}
	return held == mods
}

func asyncKeyState(vk uint32) (down, pressed bool) {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return r&0x8000 != 0, r&0x0001 != 0
}

// switchWindowKeyState reports whether the configured switch-window input is
// down or was pressed since the last poll. Mouse4/5 also match the keyboard's
// browser back/forward keys, which MyGo reports as the same KeyBack/KeyForward.
func switchWindowKeyState(vk uint32) (down, pressed bool) {
	down, pressed = asyncKeyState(vk)
	if alt := switchWindowFallbackVK(vk); alt != 0 {
		altDown, altPressed := asyncKeyState(alt)
		down = down || altDown
		pressed = pressed || altPressed
	}
	return down, pressed
}

// releaseMiddleMouseButton ends a camera-drag middle click before switching,
// so the next window does not inherit a pressed middle button from focus sync.
func releaseMiddleMouseButton() bool {
	const (
		vkMButton          = 0x04
		mouseEventMiddleUp = 0x0040
	)
	down, _ := asyncKeyState(vkMButton)
	if !down {
		return false
	}
	procMouseEvent.Call(mouseEventMiddleUp, 0, 0, 0, 0)
	return true
}
