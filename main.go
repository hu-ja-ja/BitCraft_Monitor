package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

func main() {
	// A second launch would add a second overlay, tray and notification
	// stream, and both would write the same config.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	userData := appDataDir()
	cacheDir := appCacheDir()
	logDir := filepath.Join(userData, "logs")
	log, closeLog := newLogger(logDir)
	a := newApp(filepath.Join(userData, "config.json"), cacheDir, log)
	mygo.App.OnSecondInstance(func([]string, string) { a.focusOverlay() })

	mygo.Use(updater.Plugin)
	mygo.Theme.SetSource(mygo.ThemeDark)
	mygo.App.WhenReady(a.start)
	mygo.App.OnQuit(func() {
		a.stop()
		closeLog()
	})
	if err := mygo.App.Run(); err != nil {
		log.Error("app stopped", "err", err)
	}
}

func appDataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "BitCraft Monitor")
}

func appCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = appDataDir()
	}
	return filepath.Join(base, "BitCraft Monitor")
}

func newLogger(dir string) (*slog.Logger, func()) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return slog.New(slog.NewTextHandler(os.Stderr, nil)), func() {}
	}
	path := filepath.Join(dir, "monitor.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		alt := filepath.Join(os.TempDir(), "bitcraft-monitor.log")
		f, err = os.OpenFile(alt, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	}
	if err != nil {
		return slog.New(slog.NewTextHandler(os.Stderr, nil)), func() {}
	}
	level := slog.LevelInfo
	if os.Getenv("BITCRAFT_DEBUG") != "" {
		level = slog.LevelDebug
	}
	h := slog.NewTextHandler(io.MultiWriter(f, os.Stderr), &slog.HandlerOptions{Level: level})
	return slog.New(h), func() { _ = f.Close() }
}
