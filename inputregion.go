package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func (a *App) applyLock(locked bool) {
	if a.overlay != nil {
		if locked {
			a.hideBuffTipNow()
			a.overlay.SetInputRegion([]mygo.Rectangle{{
				X:      overlayWidth - 38,
				Y:      4,
				Width:  32,
				Height: 28,
			}})
		} else {
			a.scheduleRegion()
		}
	}
	a.applyHistoryLock(locked)
}

// applyHistoryLock makes the history window click-through too, leaving only
// its rightmost header button (unlock when locked) interactive. Unlocked, the
// whole window takes input so its resize knob and controls work.
func (a *App) applyHistoryLock(locked bool) {
	if a.notifyHistoryWin == nil {
		return
	}
	if !locked {
		a.notifyHistoryWin.SetInputRegion(nil)
		return
	}
	a.notifyHistoryWin.SetInputRegion([]mygo.Rectangle{{
		X:      historyWidth - 46,
		Y:      2,
		Width:  34,
		Height: 28,
	}})
}

func (a *App) applyHeight(accs []bitcraft.AccountView) {
	if a.overlay == nil {
		return
	}
	h := a.overlayHeight(accs, a.snap.Peek().Static != int(bitcraft.StaticReady))
	if h == a.windowHeight {
		return
	}
	a.overlay.SetSize(overlayWidth, h)
	a.windowHeight = h
	a.scheduleRegion()
}

func (a *App) overlayHeight(accs []bitcraft.AccountView, footer bool) int {
	return desiredOverlayHeight(accs, func(v bitcraft.AccountView) AccountDisplayPrefs {
		return a.accountDisplayPeek(v.EntityID)
	}, footer)
}

func desiredOverlayHeight(accs []bitcraft.AccountView, display func(bitcraft.AccountView) AccountDisplayPrefs, footer bool) int {
	h := 34 + 16
	if len(accs) == 0 {
		h += noticePanelHeight + 8
	}
	for _, v := range accs {
		// A connecting card shows only its name row until data arrives.
		if !v.HasData {
			h += 54 + 8
			continue
		}
		d := display(v)
		h += 70 + 54
		if !d.Health {
			h -= 11
		}
		if d.Satiation {
			h += 8
		}
		if len(v.Buffs) > 0 {
			h += 10
		}
		if d.Passive {
			if n := len(v.Passive); n > 0 {
				h += 20 + 34*min(n, 2)
				if n > 2 {
					h += 14
				}
			}
		}
		if d.Placeables {
			if n := len(v.Placeables); n > 0 {
				h += 20 + 22*min(n, 2)
				if n > 2 {
					h += 14
				}
			}
		}
		if v.Travel != nil && v.Travel.Walking {
			h += 20
		}
		h += 8
	}
	if footer {
		h += footerHeight
	} else {
		h -= 8
	}
	return h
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
	if a.locked.Peek() {
		if a.unlockEl.Valid() {
			r := a.unlockEl.Bounds()
			if r.W > 0 && r.H > 0 {
				a.overlay.SetInputRegion([]mygo.Rectangle{{
					X:      int(r.X) - 2,
					Y:      int(r.Y) - 2,
					Width:  int(r.W) + 4,
					Height: int(r.H) + 4,
				}})
				return
			}
		}
		a.overlay.SetInputRegion([]mygo.Rectangle{{
			X:      overlayWidth - 38,
			Y:      4,
			Width:  32,
			Height: 28,
		}})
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
			continue
		}
		add(el)
	}
	add(a.emptyEl)
	add(a.footerEl)
	if len(rects) == 0 {
		a.overlay.SetInputRegion([]mygo.Rectangle{})
		return
	}
	a.overlay.SetInputRegion(rects)
}

func (a *App) accountExistsPeek(id uint64) bool {
	for _, acc := range a.visible.Peek() {
		if acc.EntityID == id {
			return true
		}
	}
	return false
}

// visibleAccounts drops players known to be offline. Accounts that have no
// data yet stay visible as "connecting", so an empty start does not flicker.
func visibleAccounts(accs []bitcraft.AccountView, hideOffline bool) []bitcraft.AccountView {
	if !hideOffline {
		return accs
	}
	out := make([]bitcraft.AccountView, 0, len(accs))
	for _, v := range accs {
		if v.HasData && !v.Online {
			continue
		}
		out = append(out, v)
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
