//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
	"golang.org/x/sys/windows"
)

var (
	procCoCreateInstance = syscall.NewLazyDLL("ole32.dll").NewProc("CoCreateInstance")

	clsidShellLink    = mustGUID("{00021401-0000-0000-C000-000000000046}")
	iidShellLinkW     = mustGUID("{000214F9-0000-0000-C000-000000000046}")
	iidPersistFile    = mustGUID("{0000010B-0000-0000-C000-000000000046}")
	iidPropertyStore  = mustGUID("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
	fmtidAppUserModel = mustGUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}")
)

const (
	pkeyAppUserModelID       = 5
	pkeyToastActivatorCLSID  = 26
	vtLpwstr                 = 31
	vtClsid                  = 72
	shellLinkGetPath         = 3
	shellLinkSetPath         = 20
	persistFileLoad          = 5
	persistFileSave          = 6
	propertyStoreGetValue    = 5
	propertyStoreSetValue    = 6
	propertyStoreCommit      = 7
	clsidContextInprocServer = 1
)

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

// propVariant is PROPVARIANT on 64-bit Windows.
type propVariant struct {
	vt       uint16
	reserved [3]uint16
	val      uintptr
	pad      uintptr
}

// updateStartMenuShortcut sets the app identity on the installed Start menu
// shortcut. A missing shortcut or one pointing at another exe (such as a dev
// build) is left alone.
func updateStartMenuShortcut(aumid string, clsid windows.GUID) error {
	appdata := os.Getenv("APPDATA")
	if appdata == "" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path := filepath.Join(appdata, "Microsoft", "Windows", "Start Menu", "Programs", locales.AppTitle()+".lnk")
	return setShortcutAUMID(path, exe, aumid, clsid)
}

func sameFilePath(a, b string) bool {
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ai, bi)
	}
	return strings.EqualFold(a, b)
}

func setShortcutAUMID(path, exe, aumid string, clsid windows.GUID) error {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var link uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsidContextInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)),
	)
	if uint32(hr) != 0 || link == 0 {
		return fmt.Errorf("CoCreateInstance ShellLink: %#x", uint32(hr))
	}
	defer comCall(link, 2) // Release
	pf, hr := comQueryInterface(link, &iidPersistFile)
	if hr != 0 || pf == 0 {
		return fmt.Errorf("QueryInterface IPersistFile: %#x", hr)
	}
	defer comCall(pf, 2)

	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	fn := comMethod(pf, persistFileLoad)
	hr, _, _ = syscall.SyscallN(fn, pf, uintptr(unsafe.Pointer(pathPtr)), 2) // STGM_READWRITE
	if uint32(hr) != 0 {
		return fmt.Errorf("IPersistFile.Load: %#x", uint32(hr))
	}
	buf := make([]uint16, 1024)
	fn = comMethod(link, shellLinkGetPath)
	hr, _, _ = syscall.SyscallN(fn, link, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if uint32(hr) != 0 {
		return fmt.Errorf("IShellLink.GetPath: %#x", uint32(hr))
	}
	if !sameFilePath(windows.UTF16ToString(buf), exe) {
		return nil
	}

	ps, hr := comQueryInterface(link, &iidPropertyStore)
	if hr != 0 || ps == 0 {
		return fmt.Errorf("QueryInterface IPropertyStore: %#x", hr)
	}
	defer comCall(ps, 2)

	idKey := &propertyKey{fmtid: fmtidAppUserModel, pid: pkeyAppUserModelID}
	idPtr, err := syscall.UTF16PtrFromString(aumid)
	if err != nil {
		return err
	}
	idVal := &propVariant{vt: vtLpwstr, val: uintptr(unsafe.Pointer(idPtr))}
	fn = comMethod(ps, propertyStoreSetValue)
	hr, _, _ = syscall.SyscallN(fn, ps, uintptr(unsafe.Pointer(idKey)), uintptr(unsafe.Pointer(idVal)))
	if uint32(hr) != 0 {
		return fmt.Errorf("IPropertyStore.SetValue(AppUserModel.ID): %#x", uint32(hr))
	}

	clsKey := &propertyKey{fmtid: fmtidAppUserModel, pid: pkeyToastActivatorCLSID}
	cls := clsid
	clsVal := &propVariant{vt: vtClsid, val: uintptr(unsafe.Pointer(&cls))}
	fn = comMethod(ps, propertyStoreSetValue)
	hr, _, _ = syscall.SyscallN(fn, ps, uintptr(unsafe.Pointer(clsKey)), uintptr(unsafe.Pointer(clsVal)))
	if uint32(hr) != 0 {
		return fmt.Errorf("IPropertyStore.SetValue(ToastActivatorCLSID): %#x", uint32(hr))
	}
	if hr := comCall(ps, propertyStoreCommit); uint32(hr) != 0 {
		return fmt.Errorf("IPropertyStore.Commit: %#x", uint32(hr))
	}
	runtime.KeepAlive(idPtr)
	runtime.KeepAlive(idKey)
	runtime.KeepAlive(idVal)
	runtime.KeepAlive(clsKey)
	runtime.KeepAlive(clsVal)
	runtime.KeepAlive(&cls)

	fn = comMethod(pf, persistFileSave)
	hr, _, _ = syscall.SyscallN(fn, pf, uintptr(unsafe.Pointer(pathPtr)), 1) // fRemember
	if uint32(hr) != 0 {
		return fmt.Errorf("IPersistFile.Save: %#x", uint32(hr))
	}
	runtime.KeepAlive(pathPtr)
	runtime.KeepAlive(buf)
	return nil
}

func comMethod(obj uintptr, slot uintptr) uintptr {
	vtbl := *(*uintptr)(uintPtr(obj))
	return *(*uintptr)(uintPtr(vtbl + slot*unsafe.Sizeof(uintptr(0))))
}

func comCall(obj, slot uintptr) uintptr {
	r, _, _ := syscall.SyscallN(comMethod(obj, slot), obj)
	return r
}

func comQueryInterface(obj uintptr, iid *windows.GUID) (uintptr, uintptr) {
	var out uintptr
	fn := comMethod(obj, 0)
	hr, _, _ := syscall.SyscallN(fn, obj, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}
