package main

import (
	"math"
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const (
	// detachedCardWidth is the width of one overlay card: the overlay's width
	// minus its 8-pixel side padding.
	detachedCardWidth         = overlayWidth - 16
	detachedCardDefaultHeight = 180
)

type detachedWindowHandle interface {
	Show()
	Close()
	NativeHandle() uintptr
	Bounds() mygo.Rectangle
	SetBounds(r mygo.Rectangle)
	SetSize(width, height int)
	SetTitle(title string)
	SetInputRegion(regions []mygo.Rectangle)
	SetAlwaysOnTop(v bool)
	OnClosed(fn func()) func()
	OnBlur(fn func()) func()
	OnReadyToShow(fn func()) func()
}

type detachedWindowState struct {
	win    detachedWindowHandle
	parent *mygo.Window
	height int
	slot   int
}

func detachedWindowStateKey(id uint64) string {
	return "player-card-" + strconv.FormatUint(id, 10)
}

func (a *App) makeDetachedWindow(opts mygo.WindowOptions) (detachedWindowHandle, *mygo.Window) {
	if a.detachedWindowFactory != nil {
		return a.detachedWindowFactory(opts), nil
	}
	win := mygo.NewWindow(opts)
	return win, win
}

func (a *App) detachedScreenWorkArea() mygo.Rectangle {
	return workArea(a.detachedWorkAreaFn)
}

func (a *App) nextDetachedSlot() int {
	return nextWindowSlot(a.detachedWins, func(st *detachedWindowState) int { return st.slot })
}

func (a *App) detachedWindowAccount(id uint64) (bitcraft.AccountView, bool) {
	return windowAccount(a.accounts, id)
}

// detachedSignal returns id's switch state, seeded from the saved detached
// list on first use.
func (a *App) detachedSignal(id uint64) *ui.Signal[bool] {
	if sig, ok := a.detached[id]; ok {
		return sig
	}
	if a.detached == nil {
		a.detached = map[uint64]*ui.Signal[bool]{}
	}
	on := a.cfg != nil && slices.Contains(a.cfg.Get().DetachedAccounts, id)
	sig := ui.NewSignal(on)
	a.detached[id] = sig
	return sig
}

func (a *App) detachedPeek(id uint64) bool {
	if sig := a.detached[id]; sig != nil {
		return sig.Peek()
	}
	return a.cfg != nil && slices.Contains(a.cfg.Get().DetachedAccounts, id)
}

// setDetached keeps the saved detached list, the account's Settings switch,
// the overlay's card list, and the account's own window in step.
func (a *App) setDetached(id uint64, on bool) {
	if a.cfg == nil {
		return
	}
	if on {
		if _, ok := a.detachedWindowAccount(id); !ok {
			return
		}
	}
	was := slices.Contains(a.cfg.Get().DetachedAccounts, id)
	if was != on {
		a.cfg.Update(func(c *Config) { c.setDetached(id, on) })
		if on {
			delete(a.cardEls, id)
			a.openDetachedWindow(id)
		} else {
			a.closeDetachedWindow(id)
		}
		a.refreshVisible()
	} else if on {
		a.openDetachedWindow(id)
	}
	if on {
		a.detachedSignal(id).Set(true)
	} else if sig := a.detached[id]; sig != nil {
		sig.Set(false)
	}
}

func (a *App) refreshVisible() {
	if a.visible == nil || a.cfg == nil {
		return
	}
	var accs []bitcraft.AccountView
	if a.snap != nil {
		accs = a.snap.Peek().Accounts
	} else if a.accounts != nil {
		accs = a.accounts.Peek()
	}
	hide := a.hideOffline != nil && a.hideOffline.Peek()
	a.visible.Set(visibleAccounts(accs, hide, a.cfg.Get().DetachedAccounts))
}

func (a *App) openDetachedWindow(accountID uint64) {
	v, ok := a.detachedWindowAccount(accountID)
	if !ok {
		return
	}
	if a.detachedWins == nil {
		a.detachedWins = map[uint64]*detachedWindowState{}
	}
	if st := a.detachedWins[accountID]; st != nil {
		st.win.Show()
		return
	}
	slot := a.nextDetachedSlot()
	onTop := a.alwaysOnTop != nil && a.alwaysOnTop.Peek()
	opts := mygo.WindowOptions{
		Title:           locales.DetachedWindowTitle(v.Username),
		Width:           detachedCardWidth,
		Height:          detachedCardDefaultHeight,
		Hidden:          true,
		Frameless:       true,
		Transparent:     true,
		AlwaysOnTop:     onTop,
		SkipTaskbar:     true,
		DisableResize:   true,
		DisableShadow:   true,
		DisableClose:    true,
		StateKey:        detachedWindowStateKey(accountID),
		BackgroundColor: "#00000000",
		Content:         ui.View(func() { a.detachedWindowView(accountID) }),
	}
	if slot > 0 {
		p := cascadePosition(slot, a.detachedScreenWorkArea(), detachedCardWidth, detachedCardDefaultHeight)
		opts.Position = &p
	}
	win, parent := a.makeDetachedWindow(opts)
	st := &detachedWindowState{win: win, parent: parent, slot: slot}
	a.detachedWins[accountID] = st
	h := win.Bounds().Height
	if h <= 1 {
		h = detachedCardDefaultHeight
	}
	st.height = h
	win.SetSize(detachedCardWidth, h)
	win.OnClosed(func() {
		if a.detachedWins[accountID] == st {
			delete(a.detachedWins, accountID)
		}
	})
	win.OnBlur(func() { a.hidePopups() })
	win.OnReadyToShow(func() { win.Show() })
	a.applyDetachedWindowLock(st, a.effectiveLockedPeek())
}

func (a *App) closeDetachedWindow(accountID uint64) {
	if st := a.detachedWins[accountID]; st != nil {
		delete(a.detachedWins, accountID)
		delete(a.cardEls, accountID)
		a.hideBuffTipNow()
		st.win.Close()
	}
}

// removeDetachedAccount drops the account's window and saved detached state
// when the account itself is removed. The overlay's card list catches up when
// the backend removes the account from the next snapshot.
func (a *App) removeDetachedAccount(accountID uint64) {
	a.closeDetachedWindow(accountID)
	if a.cfg != nil && slices.Contains(a.cfg.Get().DetachedAccounts, accountID) {
		a.cfg.Update(func(c *Config) { c.setDetached(accountID, false) })
	}
	delete(a.detached, accountID)
}

func (a *App) applyDetachedWindowLock(st *detachedWindowState, locked bool) {
	if st == nil {
		return
	}
	if locked {
		st.win.SetInputRegion([]mygo.Rectangle{})
		return
	}
	st.win.SetInputRegion(nil)
}

func (a *App) applyDetachedWindowsLock(locked bool) {
	for _, st := range a.detachedWins {
		a.applyDetachedWindowLock(st, locked)
	}
}

func (a *App) setDetachedWindowsAlwaysOnTop(onTop bool) {
	for _, st := range a.detachedWins {
		st.win.SetAlwaysOnTop(onTop)
	}
}

func (a *App) updateDetachedWindowTitles() {
	for id, st := range a.detachedWins {
		if v, ok := a.detachedWindowAccount(id); ok {
			st.win.SetTitle(locales.DetachedWindowTitle(v.Username))
		}
	}
}

func (a *App) fitDetachedWindowHeight(accountID uint64, h float32) {
	st := a.detachedWins[accountID]
	if st == nil || h <= 0 {
		return
	}
	height := int(math.Ceil(float64(h)))
	if height == st.height {
		return
	}
	st.height = height
	b := st.win.Bounds()
	if a.accountDisplayPeek(accountID).DetachedBottomUp {
		b.Y += b.Height - height
	}
	b.Width = detachedCardWidth
	b.Height = height
	st.win.SetBounds(b)
}

// allAccountsDetached reports whether every tracked account is shown in its
// own window. It reads the account signals so the overlay empty state follows
// right-click and Settings changes.
func (a *App) allAccountsDetached() bool {
	if a.accounts == nil {
		return false
	}
	accs := a.accounts.Get()
	if len(accs) == 0 {
		return false
	}
	for _, v := range accs {
		if !a.detachedSignal(v.EntityID).Get() {
			return false
		}
	}
	return true
}

// anyAccountsDetached reports whether at least one tracked account is shown
// in its own window.
func (a *App) anyAccountsDetached() bool {
	if a.accounts == nil {
		return false
	}
	for _, v := range a.accounts.Get() {
		if a.detachedSignal(v.EntityID).Get() {
			return true
		}
	}
	return false
}

func (a *App) detachedWindowParent(accountID uint64) *mygo.Window {
	if st := a.detachedWins[accountID]; st != nil {
		return st.parent
	}
	return nil
}

func (a *App) detachedWindowView(accountID uint64) {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(s.Transparent))
	root := ui.Column().Style(overlayRootStyle)
	root.Focusable().FocusRing(false)
	root.ObserveInput(func(ev ui.InputEvent) {
		switch {
		case ev.Kind == ui.InputPointerDown && a.cardFocusMatches(ev.Button, ev.Mods):
			a.hidePopups()
			if a.focusDetachedCardAt(accountID, ui.Point{X: ev.X, Y: ev.Y}) {
				return
			}
			root.Focus()
		case ev.Kind == ui.InputPointerDown && a.cardDetachMatches(ev.Button, ev.Mods):
			a.hidePopups()
			if a.toggleDetachedCardAt(accountID, ui.Point{X: ev.X, Y: ev.Y}) {
				return
			}
			root.Focus()
		case ev.Kind == ui.InputPointerDown && ev.Button == 1:
			root.Focus()
			a.showCardMenu(accountID, ui.Point{X: ev.X, Y: ev.Y}, a.detachedWindowParent(accountID))
		case ev.Kind == ui.InputPointerDown:
			root.Focus()
			a.hideMenu()
			a.hideBuffTipNow()
		case ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape:
			if a.menuWin != nil && a.menuWin.IsVisible() {
				a.hideMenu()
			} else if !a.effectiveLockedPeek() {
				a.setDetached(accountID, false)
			}
		}
	})
	root.Children(func() {
		ui.For(
			func() []cardRow {
				if v, ok := a.detachedWindowAccount(accountID); ok {
					return []cardRow{{view: v, structure: cardStructure(v)}}
				}
				return nil
			},
			func(r cardRow) uint64 { return r.view.EntityID },
			func(r cardRow) {
				card := a.playerCard(r.view, a.detachedWindowParent(accountID))
				a.cardEls[r.view.EntityID] = card
			},
		)
	})
	size := root.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
		a.fitDetachedWindowHeight(accountID, h)
	})
}
