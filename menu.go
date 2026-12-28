package main

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// overlayMenu opens the menu where the overlay is right-clicked, and closes
// it as the menu of a window closes: a left press, Escape, or the app losing
// the keyboard.
func (a *App) overlayMenu(root ui.Element) {
	root.ObserveInput(func(ev ui.InputEvent) {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 1:
			at := ui.Point{X: ev.X, Y: ev.Y}
			if id := a.cardAtPoint(at); id != 0 {
				a.showCardMenu(id, at, a.overlay)
			} else {
				a.showMenu(false, at)
			}
		case ev.Kind == ui.InputPointerDown && a.cardFocusMatches(ev.Button, ev.Mods):
			a.hidePopups()
			a.ctrlClickCardAtPoint(ui.Point{X: ev.X, Y: ev.Y})
		case ev.Kind == ui.InputPointerDown && a.cardDetachMatches(ev.Button, ev.Mods):
			a.hidePopups()
			a.ctrlMiddleClickCardAtPoint(ui.Point{X: ev.X, Y: ev.Y})
		case ev.Kind == ui.InputPointerDown:
			a.hideMenu()
			a.hideBuffTipNow()
		case ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape:
			a.hidePopups()
		case ev.Kind == ui.InputKeyDown && (ev.Key == ui.KeyContextMenu || ev.Key == ui.KeyF10 && ev.Mods == ui.Shift):
			if r := a.headerEl.Bounds(); r.W > 0 {
				a.showMenu(false, ui.Point{X: r.X + r.W, Y: r.Y + r.H})
			}
		}
	})
}

// cardAtPoint returns the visible overlay card under p, or 0.
func (a *App) cardAtPoint(p ui.Point) uint64 {
	if a.visible == nil {
		return 0
	}
	for _, v := range a.visible.Peek() {
		el, ok := a.cardEls[v.EntityID]
		if !ok || !el.Valid() {
			continue
		}
		r := el.Bounds()
		if p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H {
			return v.EntityID
		}
	}
	return 0
}

// ctrlClickCardAtPoint focuses the game window of the card under p unless p
// is on a control inside the card, whose own click takes precedence.
func (a *App) ctrlClickCardAtPoint(p ui.Point) bool {
	id := a.cardAtPoint(p)
	if id == 0 || a.cardControlAt(id, p) {
		return false
	}
	a.focusGame(id)
	return true
}

// ctrlClickDetachedCardAt handles a card shown in its own window, where
// every point belongs to accountID.
func (a *App) ctrlClickDetachedCardAt(accountID uint64, p ui.Point) bool {
	if a.cardControlAt(accountID, p) {
		return false
	}
	a.focusGame(accountID)
	return true
}

// ctrlMiddleClickCardAtPoint toggles the card under p between the overlay and
// its own window, unless p is on a control inside the card.
func (a *App) ctrlMiddleClickCardAtPoint(p ui.Point) bool {
	id := a.cardAtPoint(p)
	if id == 0 || a.cardControlAt(id, p) {
		return false
	}
	a.setDetached(id, !a.detachedPeek(id))
	return true
}

// ctrlMiddleClickDetachedCardAt toggles a card shown in its own window back
// to the overlay, unless p is on a control inside the card.
func (a *App) ctrlMiddleClickDetachedCardAt(accountID uint64, p ui.Point) bool {
	if a.cardControlAt(accountID, p) {
		return false
	}
	a.setDetached(accountID, !a.detachedPeek(accountID))
	return true
}

// showMenu shows the menu next to a point of the overlay, or to the tray
// icon.
func (a *App) showMenu(tray bool, at ui.Point) {
	a.showMenuFor(a.overlay, 0, tray, at)
}

// showCardMenu shows the detach or reattach action next to a card.
func (a *App) showCardMenu(accountID uint64, at ui.Point, parent *mygo.Window) {
	if a.cardMenuOpenFn != nil {
		a.cardMenuOpenFn(accountID, at, parent)
		return
	}
	if parent == nil {
		return
	}
	a.showMenuFor(parent, accountID, false, at)
}

func (a *App) showMenuFor(parent *mygo.Window, accountID uint64, tray bool, at ui.Point) {
	a.hideBuffTipNow()
	opts := mygo.FlyoutOptions{
		FitContent: true,
		Hidden:     true,
		Content:    ui.View(a.menuView),
		Parent:     parent,
		Placement:  mygo.PlacementBottomStart,
	}
	if tray {
		opts.Parent, opts.Tray = nil, a.tray
		opts.Placement, opts.Focusable = mygo.PlacementBottom, true
	}
	// The menu is made afresh for each open: one kept from before shows the
	// row the pointer last chose as highlighted. The last closes after it.
	old := a.menuWin
	w := mygo.NewFlyout(opts)
	a.menuWin, a.menuTray, a.menuAccount = w, tray, accountID
	w.OnClosed(func() {
		if a.menuWin == w {
			a.menuWin = nil
		}
	})
	if !tray {
		w.SetAnchor(mygo.Rectangle{X: int(at.X), Y: int(at.Y)})
	}
	w.Show()
	if old != nil {
		old.Close()
	}
	// The menu of the panel takes no focus, so the panel keeps the keys.
	if !tray && parent == a.overlay && a.rootEl.Valid() {
		a.rootEl.Focus()
	}
}

// hideMenu closes the menu, if it shows.
func (a *App) hideMenu() {
	if a.menuWin != nil {
		a.menuWin.Close()
	}
}

// hidePopups closes both transient flyouts of the panel.
func (a *App) hidePopups() {
	a.hideMenu()
	a.hideBuffTipNow()
}

// menuView fills the menu of the overlay, the tray icon, or one player card.
func (a *App) menuView() {
	ui.Current().Root().Style(s.Background(s.Transparent))
	a.locale.Get()
	if a.menuAccount != 0 {
		a.cardMenuView(a.menuAccount)
		return
	}
	lock := locales.TrayLock()
	if a.locked.Get() {
		lock = locales.TrayUnlock()
	}
	ui.Column().Style(menuPanelStyle).Children(func() {
		if a.overlay.IsVisible() {
			a.menuItem(locales.TrayHide(), func() { a.overlay.Hide() })
		} else {
			a.menuItem(locales.TrayShow(), func() { a.overlay.Show() })
		}
		ui.Box().Style(separatorStyle)
		a.menuItem(lock, a.toggleLock)
		a.menuItem(locales.TrayNotifyHistory(), a.openNotifyHistory)
		a.menuItem(locales.TraySettings(), a.openSettings)
		ui.Box().Style(separatorStyle)
		a.menuItem(locales.TrayQuit(), a.quit)
	})
}

// cardMenuView fills the menu of one player card with the actions that focus
// the player's game window, open its passive crafts, or move the card between
// the overlay and its own window.
func (a *App) cardMenuView(accountID uint64) {
	label := locales.DetachCard()
	if a.detachedPeek(accountID) {
		label = locales.ReattachCard()
	}
	ui.Column().Style(menuPanelStyle).Children(func() {
		a.menuItem(locales.CardMenuFocusGame(), func() {
			a.focusGame(accountID)
		})
		if v, ok := a.passiveWindowAccount(accountID); ok && a.accountDisplayPeek(accountID).Passive && len(v.Passive) > 0 {
			a.menuItem(locales.CardMenuPassiveList(), func() {
				a.openPassiveWindow(accountID)
			})
		}
		ui.Box().Style(separatorStyle)
		a.menuItem(label, func() {
			a.setDetached(accountID, !a.detachedPeek(accountID))
		})
	})
}

// menuItem adds a row that closes the menu and runs click.
func (a *App) menuItem(label string, click func()) {
	ui.ButtonBase().Style(menuItemStyle).FocusRing(false).OnClick(func() {
		// Close goes from the panel's input: here the menu hides, and the
		// next open closes it as it makes a fresh one.
		a.hideBuffTipNow()
		if a.menuWin != nil {
			a.menuWin.Hide()
		}
		click()
	}).Children(func() { ui.Text(label) })
}
