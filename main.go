package main

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

func main() {
	// Steam starts the app with this flag as BitCraft's launch command. It is
	// a windowless launcher that starts the game and the normal app, not the
	// single-instance overlay process itself.
	if game, ok := steamLaunchMode(os.Args[1:]); ok {
		log, closeLog := newLogger(filepath.Join(appDataDir(), "logs"))
		if err := runSteamGame(game, log); err != nil {
			log.Error("Steam game launch failed", "err", err)
			showSteamLaunchError(err, true)
		}
		closeLog()
		return
	}
	// The uninstaller runs this before removing the app so BitCraft's launch
	// option never points at a missing executable.
	if len(os.Args) > 1 && os.Args[1] == steamLaunchRemoveFlag {
		if _, err := setSteamBitcraftLaunchHook(false); err != nil && !errors.Is(err, errSteamNotFound) {
			os.Exit(1)
		}
		return
	}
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
