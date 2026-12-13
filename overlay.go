package main

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func (a *App) overlayView() {
	ui.Current().Root().Style(s.Background(s.Transparent))
	a.overlayCtx = ui.Current()
	accounts := a.accounts
	root := ui.Column().Style(rootStyle)
	a.rootEl = root.Focusable().FocusRing(false)
	a.overlayMenu(root)
	root.Children(func() {
		a.overlayHeader()
		ui.Column().Style(s.Grow(1), s.Padding(8), s.Gap(8)).Children(func() {
			ui.ScrollView().Style(s.Grow(1), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return len(accounts.Get()) == 0 }, func() {
					a.emptyOverlay()
				})
				ui.For(accounts, func(v bitcraft.AccountView) uint64 { return v.EntityID }, func(v bitcraft.AccountView) {
					a.accountCard(v)
				})
			})
			a.overlayFooter()
		})
	})
	a.scheduleRegion()
}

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
		case ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape:
			a.hideMenu()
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
		if a.menuWin != nil {
			a.menuWin.Hide()
		}
		click()
	}).Children(func() { ui.Text(label) })
}

func (a *App) overlayHeader() {
	header := ui.Row().Style(s.Dynamic(func() s.Attr {
		return s.Of(headerStyle, s.Background(headerBG(a.opacity.Get())))
	}))
	a.headerEl = header
	header.Children(func() {
		ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Gap(7), s.Align(s.Center)).DragWindow().Children(func() {
			ui.Box().Style(s.Width(9), s.Height(18), s.Background(cAccent))
			ui.Text(locales.AppTitle).Style(
				s.FontSize(11), s.FontWeight(s.Bold), s.LetterSpacing(1.1),
				s.TextColor(cText), s.SingleLine(true),
			)
			ui.Text(func() string {
				switch a.snap.Get().Relay {
				case relay.StateLive:
					return locales.StatusLive()
				case relay.StateReconnecting:
					return locales.StatusReconnecting()
				default:
					return locales.StatusOffline()
				}
			}).Style(s.Dynamic(func() s.Attr {
				c := cMuted
				switch a.snap.Get().Relay {
				case relay.StateLive:
					c = cSuccess
				case relay.StateReconnecting:
					c = cAccent
				}
				return s.Of(s.FontSize(9), s.FontWeight(s.Bold), s.LetterSpacing(0.8), s.TextColor(c))
			}))
		})

		ui.Show(func() bool { return a.locked.Get() }, func() {
			a.unlockEl = iconButton(iconUnlock, locales.TooltipUnlock(), a.toggleLock)
		})
		ui.Show(func() bool { return !a.locked.Get() }, func() {
			iconButton(iconSettings, locales.TooltipSettings(), a.openSettings)
			iconButton(iconLock, locales.TooltipLock(), a.toggleLock)
			iconButton(iconPower, locales.TrayQuit(), a.quit)
		})
	})
}

func (a *App) emptyOverlay() {
	col := ui.Column().Style(s.Width(s.Fill), s.Padding(18), s.Gap(8), s.Align(s.Center))
	a.emptyEl = col
	col.Children(func() {
		texts := ui.Column().Style(s.Gap(8), s.Align(s.Center)).DragWindow()
		texts.Children(func() {
			ui.Text(locales.NoAccounts).Style(s.FontSize(13), s.FontWeight(s.Bold))
			ui.Text(locales.NoAccountsHint).Style(mutedStyle)
		})
		ui.Button(locales.OpenSettings).Style(textButtonStyle).OnClick(a.openSettings)
	})
}

func (a *App) accountCard(v bitcraft.AccountView) {
	card := ui.Row().Style(s.Dynamic(func() s.Attr {
		st := s.Of(cardStyle, s.Background(cardBG(a.opacity.Get())))
		if !v.Online && v.HasData {
			st = s.Of(st, s.Opacity(0.72))
		}
		return st
	}), s.Align(s.Stretch))
	a.cardEls[v.EntityID] = card
	card.DragWindow()
	card.Children(func() {
		ui.Box().Style(s.Width(3), s.Height(s.Fill), s.Background(cardStripe(v)))
		ui.Column().Style(s.Grow(1), s.Padding(8), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Background(cardStripe(v)))
				ui.Text(v.Username).Style(
					s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true),
				)
				ui.Text(regionText(v)).Style(mutedStyle, s.NoWrap(true))
			})

			if !v.HasData {
				ui.Text(locales.Connecting).Style(mutedStyle)
				return
			}

			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return a.showHealth.Get() }, func() {
					ui.Text(locales.HealthLabel).Style(labelStyle)
					ui.Text(fmtNum(v.Health) + " / " + fmtNum(v.MaxHealth)).Style(monoStyle)
				})
				ui.Spacer()
				ui.Text(locales.StaminaLabel).Style(labelStyle)
				ui.Text(fmtNum(v.Stamina) + " / " + fmtNum(v.MaxStamina)).Style(monoStyle)
			})
			progressBar(v.Stamina, v.MaxStamina, cAccent)
			ui.Show(func() bool { return a.showHealth.Get() }, func() {
				progressBar(v.Health, v.MaxHealth, healthColor(v))
			})

			if v.Current != nil {
				currentActionView(v.Current)
			}

			if len(v.Passive) > 0 {
				ui.Text(locales.PassiveLabel).Style(labelStyle)
				for i, c := range v.Passive {
					if i >= 2 {
						break
					}
					passiveCraft(c)
				}
				if len(v.Passive) > 2 {
					ui.Text(locales.MoreItems(len(v.Passive) - 2)).Style(faintStyle)
				}
			}

			if v.Travel != nil && v.Travel.Walking {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(locales.WalkingLabel).Style(labelStyle)
					ui.Text(fmt.Sprintf("%d, %d", v.Travel.DestX, v.Travel.DestZ)).Style(monoStyle)
				})
			} else if v.Current == nil && len(v.Passive) == 0 {
				ui.Text(locales.Idle).Style(faintStyle)
			}

			if !v.Online {
				ui.Text(locales.Offline).Style(s.FontSize(9), s.TextColor(cFaint))
			}
		})
	})
}

func currentActionView(c *bitcraft.CurrentAction) {
	ui.Text(locales.CurrentActionLabel).Style(labelStyle)
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(actionLabel(c.ActionType)).Style(s.FontWeight(s.Bold), s.NoWrap(true))
		if c.Name != "" {
			ui.Text(c.Name).Style(s.Grow(1), s.SingleLine(true))
		} else if c.HasTarget {
			ui.Text(locales.TargetLabel()+" #"+strconv.FormatUint(c.Target, 10)).
				Style(s.Grow(1), s.SingleLine(true), s.TextColor(cMuted))
		} else {
			ui.Spacer()
		}
		if text := progressValue(c); text != "" {
			ui.Text(text).Style(monoStyle)
		}
	})
	progressBar(c.Value, c.Max, cInfo)
}

func progressValue(c *bitcraft.CurrentAction) string {
	if c.Max <= 0 {
		return ""
	}
	return fmtNum(c.Value) + " / " + fmtNum(c.Max)
}

func actionLabel(t int) string {
	switch t {
	case 1:
		return locales.ActionAttack()
	case 4:
		return locales.ActionExtract()
	case 5:
		return locales.ActionPave()
	case 7:
		return locales.ActionBuild()
	case 8:
		return locales.ActionDeconstruct()
	case 9:
		return locales.ActionRepair()
	case 10:
		return locales.ActionResupply()
	case 12:
		return locales.ActionTerraform()
	case 19:
		return locales.ActionUseItem()
	case 20:
		return locales.ActionCraft()
	case 21:
		return locales.ActionConvert()
	case 31:
		return locales.ActionProspect()
	}
	if n := bitcraft.ActionTypeName(t); n != "" {
		return n
	}
	return locales.ActionOther()
}

func passiveCraft(c bitcraft.PassiveCraft) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(recipeNameOr(c.Name, c.RecipeID)).Style(s.Grow(1), s.SingleLine(true))
			if c.Count > 1 {
				ui.Text("×"+strconv.Itoa(c.Count)).Style(faintStyle, s.NoWrap(true))
			}
			ui.Text(passiveStatus(c)).Style(s.Dynamic(func() s.Attr {
				switch c.Status {
				case bitcraft.PassiveComplete:
					return s.Of(monoStyle, s.TextColor(cSuccess))
				case bitcraft.PassiveProcessing:
					return s.Of(monoStyle, s.TextColor(cAccent))
				}
				return s.Of(monoStyle, s.TextColor(cMuted))
			}))
		})
		if c.Building != "" {
			ui.Text(c.Building).Style(faintStyle, s.SingleLine(true))
		}
	})
}

func (a *App) overlayFooter() {
	ui.Show(func() bool {
		return a.snap.Get().Static != int(bitcraft.StaticReady)
	}, func() {
		footer := ui.Row().Style(s.Gap(6), s.Align(s.Center))
		a.footerEl = footer
		footer.Children(func() {
			ui.Text(func() string {
				if a.snap.Get().Static == int(bitcraft.StaticFailed) {
					return locales.GameDataUnavailable()
				}
				return locales.GameDataLoading()
			}).Style(faintStyle)
			ui.Button(locales.TraySettings).Style(s.Of(
				s.Height(18), s.Padding(0, 6), s.FontSize(9),
				s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(cBorder),
			)).OnClick(a.openSettings)
		})
	})
}

func iconButton(icon *ui.SVG, label string, click func()) ui.Element {
	btn := ui.Button("").Label(label).Style(iconButtonStyle).OnClick(click)
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(cMuted))
	})
	return btn
}

func progressBar(value, max float64, color s.Color) {
	pct := 0.0
	if max > 0 {
		pct = value / max * 100
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if pct > 0 && pct < 1.5 {
		pct = 1.5
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(5), s.Background(cTrack), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Width(s.Percent(float32(pct))), s.Height(5), s.Background(color))
	})
}

func healthColor(v bitcraft.AccountView) s.Color {
	if v.MaxHealth > 0 && v.Health/v.MaxHealth < 0.3 {
		return cDanger
	}
	return cSuccess
}

func cardStripe(v bitcraft.AccountView) s.Color {
	switch {
	case v.Connected && v.Online:
		return cSuccess
	case v.Connected:
		return cFaint
	case v.HasData:
		return cAccent
	default:
		return cBorder
	}
}

func passiveStatus(c bitcraft.PassiveCraft) string {
	switch c.Status {
	case bitcraft.PassiveComplete:
		return locales.Ready()
	case bitcraft.PassiveProcessing:
		if c.Remaining > 0 {
			return shortDuration(c.Remaining)
		}
		return locales.Processing()
	default:
		return locales.Queued()
	}
}

func recipeNameOr(name string, id int) string {
	if name != "" {
		return name
	}
	return locales.RecipeFallback(strconv.Itoa(id))
}
