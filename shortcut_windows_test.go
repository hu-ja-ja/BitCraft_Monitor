//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procPropVariantClear = syscall.NewLazyDLL("ole32.dll").NewProc("PropVariantClear")

func TestSetShortcutAUMID(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole32 := syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx := ole32.NewProc("CoInitializeEx")
	procCoUninitialize := ole32.NewProc("CoUninitialize")
	hr, _, _ := procCoInitializeEx.Call(0, 2)
	if uint32(hr) != 0 && uint32(hr) != 1 {
		t.Fatalf("CoInitializeEx: %#x", uint32(hr))
	}
	defer procCoUninitialize.Call()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	aumid := notifyAUMID
	clsid := mustGUID("{B6F6C8A7-4E70-4B8B-BB0A-4F3A0F6B2D12}")

	path := filepath.Join(dir, "BitCraft Monitor.lnk")
	createTestShortcut(t, path, exe)
	if err := setShortcutAUMID(path, exe, aumid, clsid); err != nil {
		t.Fatalf("setShortcutAUMID: %v", err)
	}
	gotAUMID, gotCLSID, ok := readTestShortcut(t, path, exe)
	if !ok || gotAUMID != aumid || gotCLSID != clsid {
		t.Fatalf("read back = %q, %+v, %v; want %q, %+v", gotAUMID, gotCLSID, ok, aumid, clsid)
	}

	other := filepath.Join(dir, "other.lnk")
	createTestShortcut(t, other, `C:\other\other.exe`)
	if err := setShortcutAUMID(other, exe, aumid, clsid); err != nil {
		t.Fatalf("setShortcutAUMID(other): %v", err)
	}
	if _, _, ok := readTestShortcut(t, other, `C:\other\other.exe`); ok {
		t.Fatal("shortcut for another exe was changed")
	}

	missing := filepath.Join(dir, "missing.lnk")
	if err := setShortcutAUMID(missing, exe, aumid, clsid); err != nil {
		t.Fatalf("setShortcutAUMID(missing): %v", err)
	}
}

func createTestShortcut(t *testing.T, path, target string) {
	t.Helper()
	var link uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsidContextInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)),
	)
	if uint32(hr) != 0 || link == 0 {
		t.Fatalf("CoCreateInstance ShellLink: %#x", uint32(hr))
	}
	defer comCall(link, 2)
	if targetPtr, err := syscall.UTF16PtrFromString(target); err != nil {
		t.Fatal(err)
	} else {
		fn := comMethod(link, shellLinkSetPath)
		hr, _, _ = syscall.SyscallN(fn, link, uintptr(unsafe.Pointer(targetPtr)))
		if uint32(hr) != 0 {
			t.Fatalf("SetPath: %#x", uint32(hr))
		}
		runtime.KeepAlive(targetPtr)
	}
	pf, hr := comQueryInterface(link, &iidPersistFile)
	if hr != 0 || pf == 0 {
		t.Fatalf("QueryInterface IPersistFile: %#x", hr)
	}
	defer comCall(pf, 2)
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	fn := comMethod(pf, persistFileSave)
	hr, _, _ = syscall.SyscallN(fn, pf, uintptr(unsafe.Pointer(pathPtr)), 0)
	if uint32(hr) != 0 {
		t.Fatalf("IPersistFile.Save: %#x", uint32(hr))
	}
	runtime.KeepAlive(pathPtr)
}

func readTestShortcut(t *testing.T, path, exe string) (string, windows.GUID, bool) {
	t.Helper()
	var link uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsidContextInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)),
	)
	if uint32(hr) != 0 || link == 0 {
		t.Fatalf("CoCreateInstance ShellLink: %#x", uint32(hr))
	}
	defer comCall(link, 2)
	pf, hr := comQueryInterface(link, &iidPersistFile)
	if hr != 0 || pf == 0 {
		t.Fatalf("QueryInterface IPersistFile: %#x", hr)
	}
	defer comCall(pf, 2)
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	fn := comMethod(pf, persistFileLoad)
	hr, _, _ = syscall.SyscallN(fn, pf, uintptr(unsafe.Pointer(pathPtr)), 0)
	if uint32(hr) != 0 {
		t.Fatalf("IPersistFile.Load: %#x", uint32(hr))
	}
	buf := make([]uint16, 1024)
	fn = comMethod(link, shellLinkGetPath)
	hr, _, _ = syscall.SyscallN(fn, link, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if uint32(hr) != 0 {
		t.Fatalf("IShellLink.GetPath: %#x", uint32(hr))
	}
	if !strings.EqualFold(windows.UTF16ToString(buf), exe) {
		t.Fatalf("shortcut target = %q, want %q", windows.UTF16ToString(buf), exe)
	}
	ps, hr := comQueryInterface(link, &iidPropertyStore)
	if hr != 0 || ps == 0 {
		t.Fatalf("QueryInterface IPropertyStore: %#x", hr)
	}
	defer comCall(ps, 2)

	idKey := &propertyKey{fmtid: fmtidAppUserModel, pid: pkeyAppUserModelID}
	idVal := new(propVariant)
	fn = comMethod(ps, propertyStoreGetValue)
	hr, _, _ = syscall.SyscallN(fn, ps, uintptr(unsafe.Pointer(idKey)), uintptr(unsafe.Pointer(idVal)))
	if uint32(hr) != 0 {
		t.Fatalf("GetValue(AppUserModel.ID): %#x", uint32(hr))
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(idVal)))
	if idVal.vt != vtLpwstr || idVal.val == 0 {
		return "", windows.GUID{}, false
	}
	clsKey := &propertyKey{fmtid: fmtidAppUserModel, pid: pkeyToastActivatorCLSID}
	clsVal := new(propVariant)
	hr, _, _ = syscall.SyscallN(fn, ps, uintptr(unsafe.Pointer(clsKey)), uintptr(unsafe.Pointer(clsVal)))
	if uint32(hr) != 0 {
		t.Fatalf("GetValue(ToastActivatorCLSID): %#x", uint32(hr))
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(clsVal)))
	if clsVal.vt != vtClsid || clsVal.val == 0 {
		return "", windows.GUID{}, false
	}
	return windows.UTF16PtrToString((*uint16)(uintPtr(idVal.val))), *(*windows.GUID)(uintPtr(clsVal.val)), true
}
