//go:build windows

package main

import (
	"path"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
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
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procAttachThreadInput    = user32.NewProc("AttachThreadInput")
	procSetWindowPos         = user32.NewProc("SetWindowPos")
	procKeybdEvent           = user32.NewProc("keybd_event")
)

// enumWindowsState is the per-call state of enumWindowsCallback. The callback
// slot is allocated once per process: syscall.NewCallback has a fixed budget
// and calling it on every poll crashes with "too many callback functions".
type enumWindowsCall struct {
	out      []gameWindowCandidate
	procInfo map[uint32]bool // pid -> is BitCraft.exe
	owners   map[uint32]string
}

var (
	enumWindowsMu  sync.Mutex
	enumWindowsCur *enumWindowsCall

	enumWindowsCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		defer func() { _ = recover() }()
		st := enumWindowsCur
		if st == nil {
			return 1
		}
		h := windows.HWND(hwnd)
		if !windows.IsWindowVisible(h) {
			return 1
		}
		var pid uint32
		windows.GetWindowThreadProcessId(h, &pid)
		if pid == 0 {
			return 1
		}
		isGame, known := st.procInfo[pid]
		if !known {
			isGame = processIsBitCraft(pid)
			st.procInfo[pid] = isGame
			if isGame {
				st.owners[pid] = processOwner(pid)
			}
		}
		if !isGame {
			return 1
		}
		title := windowTitle(h)
		if strings.Contains(strings.ToLower(title), "melonloader") {
			return 1 // Mod loader console, not the game window.
		}
		st.out = append(st.out, gameWindowCandidate{
			HWND:    hwnd,
			PID:     pid,
			Owner:   st.owners[pid],
			Sandbox: parseSandboxName(title),
		})
		return 1
	})
)

// enumerateGameWindows lists visible BitCraft.exe windows with the process
// owner and Sandboxie name needed to tell instances apart. bitcraft-preview
// finds the same windows the same way for its DWM thumbnails.
func enumerateGameWindows() []gameWindowCandidate {
	enumWindowsMu.Lock()
	defer enumWindowsMu.Unlock()

	st := &enumWindowsCall{
		procInfo: map[uint32]bool{},
		owners:   map[uint32]string{},
	}
	enumWindowsCur = st
	defer func() { enumWindowsCur = nil }()
	_ = windows.EnumWindows(enumWindowsCallback, nil)
	return st.out
}

// foregroundGameWindow returns the active BitCraft window, or zero when
// another application is in the foreground.
func foregroundGameWindow() uintptr {
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	windows.GetWindowThreadProcessId(hwnd, &pid)
	if pid == 0 || !processIsBitCraft(pid) {
		return 0
	}
	return uintptr(hwnd)
}

// foregroundWindowPID returns the process of the foreground window, or zero
// when there is none. It does not check what the process is, so polling it is
// cheap from the focus watcher.
func foregroundWindowPID() uint32 {
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	windows.GetWindowThreadProcessId(hwnd, &pid)
	return pid
}

func isGamePID(pid uint32) bool {
	return pid != 0 && processIsBitCraft(pid)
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
// It raises the window asynchronously and nudges the foreground lock with an
// Alt key press, so it does not block on the target game's message loop or
// cover the always-on-top overlay. If that fails it retries while attached
// only to the old foreground thread, never to the target. The window is
// re-checked against the candidate's PID first, so a handle recycled since
// enumeration is never activated.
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
	return activateWithHooks(hwnd, activationHooks{
		foreground:     func() uintptr { return uintptr(windows.GetForegroundWindow()) },
		threadOf:       func(h uintptr) uint32 { t, _ := windows.GetWindowThreadProcessId(windows.HWND(h), nil); return t },
		currentThread:  windows.GetCurrentThreadId,
		raise:          raiseWindowAsync,
		setForeground:  func(h uintptr) { procSetForegroundWindow.Call(h) },
		nudge:          nudgeForeground,
		waitForeground: waitForeground,
		attach: func(current, thread uint32) bool {
			r, _, _ := procAttachThreadInput.Call(uintptr(current), uintptr(thread), 1)
			return r != 0
		},
		detach: func(current, thread uint32) {
			procAttachThreadInput.Call(uintptr(current), uintptr(thread), 0)
		},
	})
}

func raiseWindowAsync(target uintptr) {
	const (
		swpNoSize         = 0x0001
		swpNoMove         = 0x0002
		swpShowWindow     = 0x0040
		swpAsyncWindowPos = 0x4000
	)
	procSetWindowPos.Call(target, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow|swpAsyncWindowPos)
}

func nudgeForeground() {
	const (
		vkMenu         = 0x12
		keyEventFKeyUp = 0x0002
	)
	procKeybdEvent.Call(vkMenu, 0, 0, 0)
	procKeybdEvent.Call(vkMenu, 0, keyEventFKeyUp, 0)
}

func waitForeground(target uintptr) bool {
	for i := 0; i < 20; i++ {
		if windows.GetForegroundWindow() == windows.HWND(target) {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return windows.GetForegroundWindow() == windows.HWND(target)
}
