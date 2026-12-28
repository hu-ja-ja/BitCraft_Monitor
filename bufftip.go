package main

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

// buffTip is the buff name shown while its badge is under the pointer, with
// the buffs it stands for so it can go when they do.
type buffTip struct {
	Name  string
	Stats []bitcraft.ActiveBuffStat
	Owner uint64
	Buffs []int
}

// buffTipWindow is the flyout the buff tooltip uses; tests substitute a fake.
type buffTipWindow interface {
	IsVisible() bool
	Hide()
	Close()
	SetSize(width, height int)
	SetAnchor(anchor mygo.Rectangle)
	SetOpacity(opacity float64)
	ShowInactive()
	OnClosed(fn func()) func()
}

// buffTarget is a buff the pointer rests on, waiting out the grace before its
// tip shows.
type buffTarget struct {
	owner  uint64
	ids    []int
	name   string
	stats  []bitcraft.ActiveBuffStat
	rect   ui.Rect
	parent *mygo.Window
}

func (a *App) showBuffTip(owner uint64, parent *mygo.Window, ids []int, name string, stats []bitcraft.ActiveBuffStat, r ui.Rect) {
	a.buffHideSeq++
	if a.menuWin != nil && a.menuWin.IsVisible() {
		return
	}
	if parent == nil {
		parent = a.overlay
	}
	if parent == nil {
		return
	}
	if a.buffTipWin != nil && a.buffTipParent != parent {
		a.buffTipWin.Close()
		a.buffTipWin = nil
		a.buffTipParent = nil
	}
	fw, fh := tooltipSize(name, stats)
	w := a.buffTipWin
	resize := false
	if w == nil {
		opts := mygo.FlyoutOptions{
			Hidden:    true,
			Parent:    parent,
			Placement: mygo.PlacementTop,
			Gap:       4,
			Width:     fw,
			Height:    fh,
			Content:   ui.View(a.buffTipView),
		}
		if a.buffTipWindowFactory != nil {
			w = a.buffTipWindowFactory(opts)
		} else {
			w = mygo.NewFlyout(opts)
		}
		a.buffTipWin = w
		a.buffTipParent = parent
		w.OnClosed(func() {
			if a.buffTipWin == w {
				a.buffTipWin = nil
				a.buffTipParent = nil
			}
		})
	} else if fw != a.buffTipW || fh != a.buffTipH {
		resize = true
	}
	a.buffTipW, a.buffTipH = fw, fh
	// The tip shows only after the hover grace, so it is hidden here: the
	// size lands before the first frame, not a frame after it.
	if resize && w.IsVisible() {
		w.Hide()
	}
	if resize {
		w.SetSize(fw, fh)
	}
	a.buffTip.Set(buffTip{Name: name, Stats: stats, Owner: owner, Buffs: ids})
	a.buffTipRect = r
	w.SetAnchor(mygo.Rectangle{
		X:      int(r.X),
		Y:      int(r.Y),
		Width:  int(r.W),
		Height: int(r.H),
	})
	if !w.IsVisible() {
		a.buffTipAlpha = 0
		a.buffFadeTo = 0
		w.SetOpacity(0)
		w.ShowInactive()
	}
	a.fadeBuffTip(w, 1)
}

const (
	buffTipGrace = 300 * time.Millisecond
	buffTipFade  = 120 * time.Millisecond
)

// fadeBuffTip ramps the tip to alpha: shown, it rises to 1, hidden, it falls
// to 0 before the window goes. The newest fade outranks the rest.
func (a *App) fadeBuffTip(w buffTipWindow, to float64) {
	from := a.buffTipAlpha
	// Pointer moves over the same badge repeat this fade; keep the one running.
	if from != to && a.buffFadeTo == to {
		return
	}
	a.buffFadeSeq++
	seq := a.buffFadeSeq
	if a.overlayCtx == nil || from == to {
		a.buffFadeTo = to
		a.buffTipAlpha = to
		w.SetOpacity(to)
		a.finishBuffFade(w, to, seq)
		return
	}
	a.buffFadeTo = to
	start := time.Now()
	dur := time.Duration(float64(buffTipFade) * math.Abs(to-from))
	var step func()
	step = func() {
		if a.buffFadeSeq != seq {
			return
		}
		p := min(float64(time.Since(start))/float64(dur), 1)
		a.buffTipAlpha = from + (to-from)*p
		w.SetOpacity(a.buffTipAlpha)
		if p >= 1 {
			a.finishBuffFade(w, to, seq)
			return
		}
		a.overlayCtx.After(16*time.Millisecond, step)
	}
	step()
}

// finishBuffFade hides the tip and forgets what it said once it has faded
// out; a fade in leaves it shown.
func (a *App) finishBuffFade(w buffTipWindow, to float64, seq int) {
	if to > 0 || a.buffTipWin != w || a.buffFadeSeq != seq {
		return
	}
	w.Hide()
	a.buffTip.Set(buffTip{})
}

// armBuffTip shows the tip once the pointer rests on a buff, as the taskbar
// waits before its thumbnail: crossing badges shows nothing.
func (a *App) armBuffTip(t *buffTarget) {
	a.buffHideSeq++
	cur := a.buffTip.Peek()
	if cur.Name != "" && cur.Owner == t.owner && slices.Equal(cur.Buffs, t.ids) {
		// Back on the buff that shows: no other buff's tip may still be due.
		a.buffPending = nil
		a.buffSeq++
		if a.buffTipWin != nil {
			// The pointer came back before the tip faded out.
			a.fadeBuffTip(a.buffTipWin, 1)
			if a.buffTipRect != t.rect && a.buffTipWin.IsVisible() {
				a.buffTipRect = t.rect
				a.buffTipWin.SetAnchor(mygo.Rectangle{
					X:      int(t.rect.X),
					Y:      int(t.rect.Y),
					Width:  int(t.rect.W),
					Height: int(t.rect.H),
				})
			}
		}
		return
	}
	// A pointer that keeps moving inside one badge keeps the wait it started.
	if a.buffPending != nil && a.buffPending.owner == t.owner && slices.Equal(a.buffPending.ids, t.ids) {
		a.buffPending.rect = t.rect
		return
	}
	a.hideBuffTipNow()
	a.buffPending = t
	seq := a.buffSeq
	show := func() {
		if a.buffSeq != seq || !a.buffLive(t.owner, t.ids) {
			return
		}
		a.buffPending = nil
		a.showBuffTip(t.owner, t.parent, t.ids, t.name, t.stats, t.rect)
	}
	if a.overlayCtx == nil {
		show()
		return
	}
	a.overlayCtx.After(buffTipGrace, show)
}

// hasBuffs reports whether the account still has every buff in ids.
func hasBuffs(accs []bitcraft.AccountView, owner uint64, ids []int) bool {
	live := map[int]bool{}
	found := false
	for _, v := range accs {
		if v.EntityID != owner {
			continue
		}
		found = true
		for _, b := range v.Buffs {
			live[b.ID] = true
		}
		break
	}
	if !found {
		return false
	}
	for _, id := range ids {
		if !live[id] {
			return false
		}
	}
	return true
}

// buffShownAccounts returns the cards currently on screen: overlay cards plus
// detached player cards.
func (a *App) buffShownAccounts(visible, all []bitcraft.AccountView) []bitcraft.AccountView {
	if a.cfg == nil {
		return visible
	}
	detached := a.cfg.Get().DetachedAccounts
	if len(detached) == 0 {
		return visible
	}
	want := make(map[uint64]bool, len(detached))
	for _, id := range detached {
		want[id] = true
	}
	out := append([]bitcraft.AccountView(nil), visible...)
	for _, v := range all {
		if want[v.EntityID] {
			out = append(out, v)
		}
	}
	return out
}

// buffLive reports whether an account on screen still has these buffs on it.
func (a *App) buffLive(owner uint64, ids []int) bool {
	if a.visible == nil {
		return false
	}
	var all []bitcraft.AccountView
	if a.accounts != nil {
		all = a.accounts.Peek()
	} else if a.snap != nil {
		all = a.snap.Peek().Accounts
	}
	return hasBuffs(a.buffShownAccounts(a.visible.Peek(), all), owner, ids)
}

// keepBuffTip hides the tooltip once the buffs it names are gone: a removed
// badge sends no hover-out.
func (a *App) keepBuffTip(accs []bitcraft.AccountView) {
	if t := a.buffTip.Peek(); t.Name != "" && !hasBuffs(accs, t.Owner, t.Buffs) {
		a.hideBuffTipNow()
	}
}

// hideBuffTipSoon waits out a row rebuild: the old row's hover-out and the
// new row's hover-in come together, and the second cancels this.
func (a *App) hideBuffTipSoon() {
	a.buffHideSeq++
	seq := a.buffHideSeq
	if a.overlayCtx == nil {
		a.hideBuffTipNow()
		return
	}
	a.overlayCtx.After(80*time.Millisecond, func() {
		if a.buffHideSeq == seq {
			a.hideBuffTipNow()
		}
	})
}

func (a *App) hideBuffTipNow() {
	a.buffHideSeq++
	a.buffSeq++
	a.buffPending = nil
	a.buffTipRect = ui.Rect{}
	if a.buffTipWin != nil && a.buffTipWin.IsVisible() {
		a.fadeBuffTip(a.buffTipWin, 0)
		return
	}
	a.buffTipAlpha = 0
	a.buffTip.Set(buffTip{})
}
