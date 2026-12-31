//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStartSteamUIProcessThroughWMI(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "started.txt")
	scriptPath := filepath.Join(dir, "parent.vbs")
	wscript := filepath.Join(os.Getenv("SystemRoot"), "System32", "wscript.exe")
	if _, err := os.Stat(wscript); err != nil {
		t.Skip("wscript not found")
	}
	script := `token = WScript.Arguments(0)
marker = WScript.Arguments(1)
Set fso = CreateObject("Scripting.FileSystemObject")
Set svc = GetObject("winmgmts:root\cimv2")
Set procs = svc.ExecQuery("SELECT ParentProcessId FROM Win32_Process WHERE Name='wscript.exe' AND CommandLine LIKE '%" & token & "%'")
For Each p In procs
  Set parents = svc.ExecQuery("SELECT Name FROM Win32_Process WHERE ProcessId=" & p.ParentProcessId)
  For Each q In parents
    Set out = fso.CreateTextFile(marker, True)
    out.Write q.Name
    out.Close
  Next
Next
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	token := strconv.FormatInt(time.Now().UnixNano(), 10)
	wait, err := startSteamUIProcess(wscript, []string{"//B", "//Nologo", scriptPath, token, marker}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		data, err := os.ReadFile(marker)
		if err == nil {
			if parent := strings.TrimSpace(string(data)); !strings.EqualFold(parent, "WmiPrvSE.exe") {
				t.Fatalf("WMI-launched process parent = %q, want WmiPrvSE.exe", parent)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("WMI-launched process did not write the marker")
		}
		time.Sleep(100 * time.Millisecond)
	}

	if _, err := startSteamUIProcess(filepath.Join(dir, "missing.exe"), nil, dir); err == nil {
		t.Fatal("missing executable did not return an error")
	}
}
