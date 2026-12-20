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
			a.showMenu(false, ui.Point{X: ev.X, Y: ev.Y})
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

// showMenu shows the menu next to a point of the overlay, or to the tray
// icon.
func (a *App) showMenu(tray bool, at ui.Point) {
	a.hideBuffTipNow()
	opts := mygo.FlyoutOptions{
		FitContent: true,
		Hidden:     true,
		Content:    ui.View(a.menuView),
		Parent:     a.overlay,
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
	a.menuWin, a.menuTray = w, tray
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
	if !tray && a.rootEl.Valid() {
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

// menuView fills the menu of the overlay and of the tray icon.
func (a *App) menuView() {
	ui.Current().Root().Style(s.Background(s.Transparent))
	a.locale.Get()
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
