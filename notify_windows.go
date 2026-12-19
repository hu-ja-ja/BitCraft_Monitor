//go:build windows

package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// notifyAUMID identifies the app to Windows notifications; it matches the
// identifier in mygo.json.
const notifyAUMID = "app.hu-ja-ja.bitcraft-monitor"

// notifyActivatorCLSID is the in-process COM class Windows calls when one of
// the app's toasts is clicked while it runs.
const notifyActivatorCLSID = "{39ADF096-C3BF-4877-A07B-FB7B478598E9}"

const notifyIconName = "notification-icon.png"

var (
	procSetAppUserModelID     = syscall.NewLazyDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")
	procCoRegisterClassObject = syscall.NewLazyDLL("ole32.dll").NewProc("CoRegisterClassObject")

	iidIUnknown                        = mustGUID("{00000000-0000-0000-C000-000000000046}")
	iidIClassFactory                   = mustGUID("{00000001-0000-0000-C000-000000000046}")
	iidINotificationActivationCallback = mustGUID("{53E31837-6600-4A81-9395-75CFFE746F94}")
	iidIAgileObject                    = mustGUID("{94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90}")
	clsidNotifyActivator               = mustGUID(notifyActivatorCLSID)

	toastActivatorOnce   sync.Once
	toastActivatorCookie uint32
	toastActivatorClick  func(uint64)
	toastFactoryVtbl     [5]uintptr
	toastCallbackVtbl    [4]uintptr
	toastFactoryObj      = &struct{ vtbl *[5]uintptr }{&toastFactoryVtbl}
	toastCallbackObj     = &struct{ vtbl *[4]uintptr }{&toastCallbackVtbl}
)

func mustGUID(s string) windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return g
}

type toastJob struct {
	id, title, body, launch string
}

var (
	toastOnce  sync.Once
	toastQueue chan toastJob
	toastIcon  string
)

// setupNotifications registers the app as a toast sender so Windows lists
// it under Notifications, writes the icon Windows shows there, registers
// the click activator and starts the worker that sends toasts. Call it on
// the main thread at startup.
func (a *App) setupNotifications() {
	icon := filepath.Join(a.cacheDir, notifyIconName)
	if err := writeNotifyIcon(icon); err != nil {
		a.log.Warn("notification icon", "err", err)
	} else if abs, err := filepath.Abs(icon); err == nil {
		toastIcon = abs
	}
	if err := registerNotifyApp(); err != nil {
		a.log.Warn("notification registration failed", "err", err)
	}
	if err := updateStartMenuShortcut(notifyAUMID, clsidNotifyActivator); err != nil {
		a.log.Warn("start menu shortcut AUMID", "err", err)
	}
	if err := a.startToastActivator(); err != nil {
		a.log.Warn("toast activator registration failed", "err", err)
	}
	a.startToastWorker()
}

func writeNotifyIcon(path string) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, notifyIcon) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, notifyIcon, 0o644)
}

func registerNotifyApp() error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+notifyAUMID, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("DisplayName", locales.AppTitle()); err != nil {
		return err
	}
	if toastIcon != "" {
		if err := key.SetStringValue("IconUri", toastIcon); err != nil {
			return err
		}
	}
	if err := key.SetStringValue("CustomActivator", notifyActivatorCLSID); err != nil {
		return err
	}
	return setProcessAUMID(notifyAUMID)
}

// startToastActivator registers the in-process COM class Windows activates on
// a toast click. No LocalServer32 is registered: clicks do nothing once the
// app has exited, and no process is started for them.
func (a *App) startToastActivator() error {
	return registerToastActivator(clsidNotifyActivator, a.notificationClicked)
}

func registerToastActivator(clsid windows.GUID, click func(uint64)) error {
	toastActivatorClick = click
	toastActivatorOnce.Do(setupToastActivator)
	if toastActivatorCookie != 0 {
		return nil
	}
	var cookie uint32
	hr, _, _ := procCoRegisterClassObject.Call(
		uintptr(unsafe.Pointer(&clsid)),
		uintptr(unsafe.Pointer(toastFactoryObj)),
		4, // CLSCTX_LOCAL_SERVER
		1, // REGCLS_MULTIPLEUSE
		uintptr(unsafe.Pointer(&cookie)),
	)
	if uint32(hr) != 0 {
		return fmt.Errorf("CoRegisterClassObject: %#x", uint32(hr))
	}
	toastActivatorCookie = cookie
	return nil
}

func setupToastActivator() {
	queryInterface := func(iid windows.GUID) uintptr {
		return syscall.NewCallback(func(this, riid, out uintptr) uintptr {
			g := *(*windows.GUID)(uintPtr(riid))
			if g != iidIUnknown && g != iid && g != iidIAgileObject {
				*(*uintptr)(uintPtr(out)) = 0
				return 0x80004002 // E_NOINTERFACE
			}
			*(*uintptr)(uintPtr(out)) = this
			return 0
		})
	}
	addRef := syscall.NewCallback(func(uintptr) uintptr { return 2 })
	release := syscall.NewCallback(func(uintptr) uintptr { return 1 })
	toastFactoryVtbl = [5]uintptr{
		queryInterface(iidIClassFactory),
		addRef,
		release,
		syscall.NewCallback(func(this, outer, riid, out uintptr) uintptr { // CreateInstance
			*(*uintptr)(uintPtr(out)) = 0
			if outer != 0 {
				return 0x80040110 // CLASS_E_NOAGGREGATION
			}
			g := *(*windows.GUID)(uintPtr(riid))
			if g != iidIUnknown && g != iidINotificationActivationCallback && g != iidIAgileObject {
				return 0x80004002
			}
			*(*uintptr)(uintPtr(out)) = uintptr(unsafe.Pointer(toastCallbackObj))
			return 0
		}),
		syscall.NewCallback(func(uintptr, uintptr) uintptr { return 0 }), // LockServer
	}
	toastCallbackVtbl = [4]uintptr{
		queryInterface(iidINotificationActivationCallback),
		addRef,
		release,
		syscall.NewCallback(func(this, aumid, args, data, count uintptr) uintptr { // Activate
			if args != 0 {
				if id, ok := parseToastLaunch(windows.UTF16PtrToString((*uint16)(uintPtr(args)))); ok {
					if f := toastActivatorClick; f != nil {
						f(id)
					}
				}
			}
			return 0
		}),
	}
}

// uintPtr turns a callback's integer pointer argument into an unsafe.Pointer
// without a uintptr-to-unsafe.Pointer conversion that vet rejects.
func uintPtr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func setProcessAUMID(id string) error {
	u, err := syscall.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	if r, _, _ := procSetAppUserModelID.Call(uintptr(unsafe.Pointer(u))); r != 0 {
		return fmt.Errorf("SetCurrentProcessExplicitAppUserModelID: %#x", uint32(r))
	}
	return nil
}

func (a *App) startToastWorker() {
	toastOnce.Do(func() {
		toastQueue = make(chan toastJob, 32)
		go func() {
			// WinRT COM is apartment-scoped: one OS thread sends every toast.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			for job := range toastQueue {
				xml := buildToastXML(job.title, job.body, job.launch, toastIcon)
				if err := wintoast.Push(notifyAUMID, xml); err != nil {
					a.log.Warn("notification failed", "id", job.id, "err", err)
				} else {
					a.log.Info("notification shown", "id", job.id)
				}
			}
		}()
	})
}

func (a *App) showSystemNotification(id, title, body string, accountID uint64) {
	a.startToastWorker()
	job := toastJob{id: id, title: title, body: body, launch: toastLaunch(accountID)}
	select {
	case toastQueue <- job:
	default:
		a.log.Warn("notification queue full", "id", id)
	}
}

// buildToastXML is a generic toast whose body click activates the app's
// notification COM class; XML escaping keeps names and formulas from breaking it.
func buildToastXML(title, body, launch, icon string) string {
	var b strings.Builder
	b.WriteString(`<toast activationType="foreground" launch="`)
	writeXML(&b, launch)
	b.WriteString(`"><visual><binding template="ToastGeneric">`)
	if icon != "" {
		b.WriteString(`<image placement="appLogoOverride" src="`)
		writeXML(&b, icon)
		b.WriteString(`"/>`)
	}
	b.WriteString(`<text>`)
	writeXML(&b, title)
	b.WriteString(`</text><text>`)
	writeXML(&b, body)
	b.WriteString(`</text></binding></visual></toast>`)
	return b.String()
}

func writeXML(b *strings.Builder, s string) {
	_ = xml.EscapeText(b, []byte(s))
}
