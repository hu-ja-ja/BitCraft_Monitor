//go:build e2e

package main

// Links MyGo's automation plugin for UI checks and screenshots.
// Build with -tags e2e; release builds do not include it.
import _ "github.com/egoist/mygo/plugins/automation"
