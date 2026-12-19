//go:build windows

package main

import (
	"encoding/xml"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestBuildToastXML(t *testing.T) {
	title := `HP <減少> & "警告" ]]>`
	body := `HUJAJA: A&B <test> 'quoted'`
	launch := toastLaunch(42) + `&extra=1`
	icon := `C:\Users\A&B\notification-icon.png`

	raw := buildToastXML(title, body, launch, icon)
	var doc struct {
		ActivationType string `xml:"activationType,attr"`
		Launch         string `xml:"launch,attr"`
		Visual         struct {
			Binding struct {
				Image struct {
					Src string `xml:"src,attr"`
				} `xml:"image"`
				Text []string `xml:"text"`
			} `xml:"binding"`
		} `xml:"visual"`
	}
	if err := xml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("invalid toast XML: %v\n%s", err, raw)
	}
	if doc.ActivationType != "foreground" || doc.Launch != launch {
		t.Errorf("activation = %q, launch = %q", doc.ActivationType, doc.Launch)
	}
	if doc.Visual.Binding.Image.Src != icon {
		t.Errorf("icon = %q, want %q", doc.Visual.Binding.Image.Src, icon)
	}
	if len(doc.Visual.Binding.Text) != 2 || doc.Visual.Binding.Text[0] != title || doc.Visual.Binding.Text[1] != body {
		t.Errorf("text = %q", doc.Visual.Binding.Text)
	}
	if strings.Contains(raw, "C:\\Users\\A&B") {
		t.Errorf("attribute was not escaped: %s", raw)
	}

	noIcon := buildToastXML("t", "b", toastLaunch(0), "")
	if strings.Contains(noIcon, "<image") {
		t.Errorf("empty icon added an image: %s", noIcon)
	}
}

func TestToastActivatorClick(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ole32 := syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx := ole32.NewProc("CoInitializeEx")
	procCoUninitialize := ole32.NewProc("CoUninitialize")
	procCoCreateInstance := ole32.NewProc("CoCreateInstance")
	procCoRevokeClassObject := ole32.NewProc("CoRevokeClassObject")
	hr, _, _ := procCoInitializeEx.Call(0, 2) // COINIT_MULTITHREADED
	if uint32(hr) != 0 && uint32(hr) != 1 {
		t.Fatalf("CoInitializeEx: %#x", uint32(hr))
	}
	defer procCoUninitialize.Call()

	got := make(chan uint64, 1)
	// A test-only CLSID keeps the test apart from a running app's activator.
	clsid := mustGUID("{B6F6C8A7-4E70-4B8B-BB0A-4F3A0F6B2D11}")
	if err := registerToastActivator(clsid, func(id uint64) { got <- id }); err != nil {
		t.Fatal(err)
	}
	defer func() {
		procCoRevokeClassObject.Call(uintptr(toastActivatorCookie))
		toastActivatorCookie = 0
	}()
	var cb uintptr
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsid)),
		0,
		4, // CLSCTX_LOCAL_SERVER
		uintptr(unsafe.Pointer(&iidINotificationActivationCallback)),
		uintptr(unsafe.Pointer(&cb)),
	)
	if uint32(hr) != 0 || cb == 0 {
		t.Fatalf("CoCreateInstance: %#x", uint32(hr))
	}
	vtbl := *(*unsafe.Pointer)(uintPtr(cb))
	release := *(*uintptr)(unsafe.Add(vtbl, 2*unsafe.Sizeof(uintptr(0))))
	defer syscall.SyscallN(release, cb)

	aumid, err := windows.UTF16PtrFromString(notifyAUMID)
	if err != nil {
		t.Fatal(err)
	}
	args, err := windows.UTF16PtrFromString(toastLaunch(42))
	if err != nil {
		t.Fatal(err)
	}
	activate := *(*uintptr)(unsafe.Add(vtbl, 3*unsafe.Sizeof(uintptr(0))))
	hr, _, _ = syscall.SyscallN(activate, cb, uintptr(unsafe.Pointer(aumid)), uintptr(unsafe.Pointer(args)), 0, 0)
	if uint32(hr) != 0 {
		t.Fatalf("Activate: %#x", uint32(hr))
	}
	select {
	case id := <-got:
		if id != 42 {
			t.Fatalf("activated account = %d, want 42", id)
		}
	case <-time.After(time.Second):
		t.Fatal("activation callback not called")
	}
}
