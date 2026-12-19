//go:build windows

package main

import (
	"path"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                   = syscall.NewLazyDLL("user32.dll")
	procGetWindowTextW       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procIsWindow             = user32.NewProc("IsWindow")
	procIsIconic             = user32.NewProc("IsIconic")
	procShowWindowAsync      = user32.NewProc("ShowWindowAsync")
	procBringWindowToTop     = user32.NewProc("BringWindowToTop")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procSetFocus             = user32.NewProc("SetFocus")
	procAttachThreadInput    = user32.NewProc("AttachThreadInput")
	procSetWindowPos         = user32.NewProc("SetWindowPos")
	procKeybdEvent           = user32.NewProc("keybd_event")
)

// enumerateGameWindows lists visible BitCraft.exe windows with the process
// owner and Sandboxie name needed to tell instances apart. bitcraft-preview
// finds the same windows the same way for its DWM thumbnails.
func enumerateGameWindows() []gameWindowCandidate {
	var out []gameWindowCandidate
	procInfo := map[uint32]bool{} // pid -> is BitCraft.exe
	owners := map[uint32]string{}

	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		defer func() { _ = recover() }()
		h := windows.HWND(hwnd)
		if !windows.IsWindowVisible(h) {
			return 1
		}
		var pid uint32
		windows.GetWindowThreadProcessId(h, &pid)
		if pid == 0 {
			return 1
		}
		isGame, known := procInfo[pid]
		if !known {
			isGame = processIsBitCraft(pid)
			procInfo[pid] = isGame
			if isGame {
				owners[pid] = processOwner(pid)
			}
		}
		if !isGame {
			return 1
		}
		title := windowTitle(h)
		if strings.Contains(strings.ToLower(title), "melonloader") {
			return 1 // Mod loader console, not the game window.
		}
		out = append(out, gameWindowCandidate{
			HWND:    hwnd,
			PID:     pid,
			Owner:   owners[pid],
			Sandbox: parseSandboxName(title),
		})
		return 1
	})
	_ = windows.EnumWindows(cb, nil)
	return out
}

func processIsBitCraft(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	name, err := processImagePath(h)
	if err != nil {
		return false
	}
	return strings.EqualFold(path.Base(strings.ReplaceAll(name, `\`, "/")), "BitCraft.exe")
}

func processOwner(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		return ""
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || user == nil || user.User.Sid == nil {
		return ""
	}
	name, _, err := lookupAccountName(user.User.Sid)
	if err != nil {
		return ""
	}
	return strings.ToLower(name)
}

func lookupAccountName(sid *windows.SID) (string, string, error) {
	var nameLen, domainLen, use uint32
	err := windows.LookupAccountSid(nil, sid, nil, &nameLen, nil, &domainLen, &use)
	if err != nil && err != windows.ERROR_INSUFFICIENT_BUFFER {
		return "", "", err
	}
	if nameLen == 0 || domainLen == 0 {
		return "", "", nil
	}
	nameBuf := make([]uint16, nameLen)
	domainBuf := make([]uint16, domainLen)
	if err := windows.LookupAccountSid(nil, sid, &nameBuf[0], &nameLen, &domainBuf[0], &domainLen, &use); err != nil {
		return "", "", err
	}
	return windows.UTF16ToString(nameBuf[:nameLen]), windows.UTF16ToString(domainBuf[:domainLen]), nil
}

func processImagePath(h windows.Handle) (string, error) {
	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:size]), nil
}

func windowTitle(h windows.HWND) string {
	n, _, _ := procGetWindowTextLengthW.Call(uintptr(h))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

// activateGameWindow brings the candidate's window to the foreground.
// This ports bitcraft-preview's activation: attach to the foreground and
// target threads so SetForegroundWindow is allowed, with a
// topmost-toggle plus Alt-key nudge as fallback when Windows still
// refuses. The window is re-checked against the candidate's PID first,
// so a handle recycled since enumeration is never activated.
func activateGameWindow(target gameWindowCandidate) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hwnd := target.HWND
	if hwnd == 0 {
		return false
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	if pid != target.PID || !processIsBitCraft(pid) {
		return false
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return false
	}
	const (
		swShow    = 5
		swRestore = 9
	)
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		procShowWindowAsync.Call(hwnd, swRestore)
	} else {
		procShowWindowAsync.Call(hwnd, swShow)
	}
	if attachAndFocus(hwnd) {
		return true
	}
	forceForeground(hwnd)
	return windows.GetForegroundWindow() == windows.HWND(hwnd)
}

func attachAndFocus(target uintptr) bool {
	foreground := windows.GetForegroundWindow()
	if uintptr(foreground) == target {
		return true
	}
	targetThread, _ := windows.GetWindowThreadProcessId(windows.HWND(target), nil)
	foregroundThread, _ := windows.GetWindowThreadProcessId(foreground, nil)
	current := windows.GetCurrentThreadId()

	detach := func(thread uint32) {
		procAttachThreadInput.Call(uintptr(current), uintptr(thread), 0)
	}
	if foregroundThread != 0 && foregroundThread != current {
		if r, _, _ := procAttachThreadInput.Call(uintptr(current), uintptr(foregroundThread), 1); r != 0 {
			defer detach(foregroundThread)
		}
	}
	if targetThread != 0 && targetThread != current {
		if r, _, _ := procAttachThreadInput.Call(uintptr(current), uintptr(targetThread), 1); r != 0 {
			defer detach(targetThread)
		}
	}
	// SetForegroundWindow raises the window; BringWindowToTop would also wait
	// on the unfocused game's message loop, adding hundreds of milliseconds.
	procSetForegroundWindow.Call(target)
	procSetFocus.Call(target)
	return windows.GetForegroundWindow() == windows.HWND(target)
}

func forceForeground(target uintptr) {
	const (
		hwndTopMost    = ^uintptr(0) // -1
		hwndNotTopMost = ^uintptr(1) // -2
		swpNoSize      = 0x0001
		swpNoMove      = 0x0002
		swpNoActivate  = 0x0010
		vkMenu         = 0x12
		keyEventFKeyUp = 0x0002
	)
	procSetWindowPos.Call(target, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	procSetWindowPos.Call(target, hwndNotTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	procKeybdEvent.Call(vkMenu, 0, 0, 0)
	procKeybdEvent.Call(vkMenu, 0, keyEventFKeyUp, 0)
	procBringWindowToTop.Call(target)
	procSetForegroundWindow.Call(target)
}
