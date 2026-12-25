package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

const windowCascadeGap = 28

// cascadePosition centers a new window on the work area and offsets it per
// slot so several account windows stay visible.
func cascadePosition(slot int, wa mygo.Rectangle, width, height int) mygo.Point {
	x := wa.X + (wa.Width-width)/2 + slot*windowCascadeGap
	y := wa.Y + (wa.Height-height)/2 + slot*windowCascadeGap
	maxX := wa.X + wa.Width - width
	maxY := wa.Y + wa.Height - height
	if x > maxX {
		x = maxX
	}
	if y > maxY {
		y = maxY
	}
	return mygo.Point{X: max(wa.X, x), Y: max(wa.Y, y)}
}

func workArea(fn func() mygo.Rectangle) mygo.Rectangle {
	if fn != nil {
		return fn()
	}
	return mygo.Screen.PrimaryDisplay().WorkArea
}

func nextWindowSlot[T any](wins map[uint64]*T, slot func(*T) int) int {
	used := map[int]bool{}
	for _, st := range wins {
		used[slot(st)] = true
	}
	for slot := 0; ; slot++ {
		if !used[slot] {
			return slot
		}
	}
}

func windowAccount(sig *ui.Signal[[]bitcraft.AccountView], id uint64) (bitcraft.AccountView, bool) {
	if sig == nil {
		return bitcraft.AccountView{}, false
	}
	for _, v := range sig.Get() {
		if v.EntityID == id {
			return v, true
		}
	}
	return bitcraft.AccountView{}, false
}
