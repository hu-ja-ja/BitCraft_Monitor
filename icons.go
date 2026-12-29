package main

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var iconFS embed.FS

func mustIcon(name string) *ui.SVG {
	b, err := iconFS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

var (
	iconSettings = mustIcon("settings")
	iconLock     = mustIcon("lock")
	iconUnlock   = mustIcon("unlock")
	iconTrash    = mustIcon("trash")
	iconPower    = mustIcon("power")
	iconHistory  = mustIcon("history")
	iconClose    = mustIcon("x")

	iconChevronDown  = mustIcon("chevron-down")
	iconChevronUp    = mustIcon("chevron-up")
	iconGripVertical = mustIcon("grip-vertical")
	iconInfo         = mustIcon("info")
	iconExperiment   = mustIcon("flask")
)
