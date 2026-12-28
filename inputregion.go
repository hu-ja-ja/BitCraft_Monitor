package main

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func (a *App) applyLock(locked bool) {
	locked = locked && !a.ctrlHeldPeek()
	if a.overlay != nil {
		if locked {
			a.hideBuffTipNow()
			a.setOverlayInputRegion(lockedOverlayRegion(ui.Rect{}))
		} else {
			// Apply at once for a held unlock modifier, then again once the
			// newly unlocked controls have laid out.
			if a.overlayCtx != nil {
				a.updateRegion()
			}
			a.scheduleRegion()
		}
	}
	a.applyHistoryLock(locked)
	a.applyPassiveWindowsLock(locked)
	a.applyDetachedWindowsLock(locked)
}

// applyHistoryLock makes the history window click-through too, leaving only
// its rightmost header button (unlock when locked) interactive. Unlocked, the
// whole window takes input so its resize knob and controls work.
func (a *App) applyHistoryLock(locked bool) {
	if a.notifyHistoryWin == nil {
		return
	}
	applyWindowLock(a.notifyHistoryWin.SetInputRegion, historyWidth, locked)
}

// applyWindowLock leaves only the rightmost header button interactive while
// locked, and takes the whole window unlocked.
func applyWindowLock(set func([]mygo.Rectangle), width int, locked bool) {
	if !locked {
		set(nil)
		return
	}
	set([]mygo.Rectangle{{
		X:      width - 46,
		Y:      2,
		Width:  34,
		Height: 28,
	}})
}

// fitOverlayHeight sizes the panel to the height its content laid out at.
func (a *App) fitOverlayHeight(h float32) {
	if a.overlay == nil || h <= 0 {
		return
	}
	height := int(math.Ceil(float64(h)))
	if height == a.windowHeight {
		return
	}
	a.overlay.SetSize(overlayWidth, height)
	a.windowHeight = height
	a.scheduleRegion()
}

// setOverlayInputRegion forwards the click-through region only when it changed.
func (a *App) setOverlayInputRegion(rects []mygo.Rectangle) {
	if a.regionSet && slices.Equal(a.lastRegion, rects) {
		return
	}
	a.regionSet = true
	a.lastRegion = rects
	a.overlay.SetInputRegion(rects)
}

func (a *App) scheduleRegion() {
	if a.overlayCtx == nil || a.regionScheduled {
		return
	}
	a.regionScheduled = true
	a.overlayCtx.After(80*time.Millisecond, func() {
		a.regionScheduled = false
		a.updateRegion()
	})
}

// updateRegion makes only the visible parts of the overlay take clicks. The
// transparent gaps and the empty space under the cards pass through to the
// game.
func (a *App) updateRegion() {
	if a.overlay == nil {
		return
	}
	if a.effectiveLockedPeek() {
		var unlock ui.Rect
		if a.unlockEl.Valid() {
			unlock = a.unlockEl.Bounds()
		}
		a.setOverlayInputRegion(lockedOverlayRegion(unlock))
		return
	}
	rects := make([]mygo.Rectangle, 0, len(a.cardEls)+4)
	add := func(el ui.Element) {
		if !el.Valid() {
			return
		}
		r := el.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return
		}
		rects = append(rects, mygo.Rectangle{
			X:      int(r.X),
			Y:      int(r.Y),
			Width:  int(r.W),
			Height: int(r.H),
		})
	}
	add(a.headerEl)
	for id, el := range a.cardEls {
		if !a.accountExistsPeek(id) {
			delete(a.cardEls, id)
			delete(a.cardPassiveButtons, id)
			continue
		}
		add(el)
	}
	add(a.emptyEl)
	add(a.footerEl)
	if len(rects) == 0 {
		a.setOverlayInputRegion([]mygo.Rectangle{})
		return
	}
	// cardEls is a map, so sort the rectangles to keep the change check stable.
	slices.SortFunc(rects, func(a, b mygo.Rectangle) int {
		if c := cmp.Compare(a.Y, b.Y); c != 0 {
			return c
		}
		if c := cmp.Compare(a.X, b.X); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Width, b.Width); c != 0 {
			return c
		}
		return cmp.Compare(a.Height, b.Height)
	})
	a.setOverlayInputRegion(rects)
}

// lockedOverlayRegion is the overlay part that takes clicks while locked:
// the unlock button, or its fixed corner until it has laid out.
func lockedOverlayRegion(unlock ui.Rect) []mygo.Rectangle {
	if unlock.W > 0 && unlock.H > 0 {
		return []mygo.Rectangle{{
			X:      int(unlock.X) - 2,
			Y:      int(unlock.Y) - 2,
			Width:  int(unlock.W) + 4,
			Height: int(unlock.H) + 4,
		}}
	}
	return []mygo.Rectangle{{
		X:      overlayWidth - 38,
		Y:      4,
		Width:  32,
		Height: 28,
	}}
}

func (a *App) accountExistsPeek(id uint64) bool {
	for _, acc := range a.visible.Peek() {
		if acc.EntityID == id {
			return true
		}
	}
	return false
}

// visibleAccounts drops players known to be offline and players whose card is
// shown in its own window. Accounts that have no data yet stay visible as
// "connecting", so an empty start does not flicker.
func visibleAccounts(accs []bitcraft.AccountView, hideOffline bool, detached []uint64) []bitcraft.AccountView {
	var detachedSet map[uint64]bool
	if len(detached) > 0 {
		detachedSet = make(map[uint64]bool, len(detached))
		for _, id := range detached {
			detachedSet[id] = true
		}
	}
	var out []bitcraft.AccountView
	for i, v := range accs {
		if detachedSet[v.EntityID] || (hideOffline && v.HasData && !v.Online) {
			if out == nil {
				out = make([]bitcraft.AccountView, 0, len(accs))
				out = append(out, accs[:i]...)
			}
			continue
		}
		if out != nil {
			out = append(out, v)
		}
	}
	if out == nil {
		return accs
	}
	return out
}

func defaultOverlayPosition() mygo.Point {
	wa := mygo.Screen.PrimaryDisplay().WorkArea
	return mygo.Point{
		X: wa.X + wa.Width - overlayWidth - 24,
		Y: wa.Y + 24,
	}
}
