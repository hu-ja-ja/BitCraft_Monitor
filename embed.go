package main

import (
	_ "embed"
	"encoding/json"
)

//go:embed resources/tray.png
var trayIcon []byte

//go:embed resources/icon.png
var notifyIcon []byte

// mygo.json is also what the packager reads, so it stays the only place the
// version is written.
//
//go:embed mygo.json
var mygoConfig []byte

var appVersion = mygoVersion()

func mygoVersion() string {
	var cfg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(mygoConfig, &cfg); err != nil {
		return ""
	}
	return cfg.Version
}
