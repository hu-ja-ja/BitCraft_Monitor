package main

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func (a *App) overlayView() {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(s.Transparent))
	a.overlayCtx = ui.Current()
	accounts := a.visible
	root := ui.Column().Style(rootStyle)
	a.rootEl = root.Focusable().FocusRing(false)
	a.overlayMenu(root)
	root.Children(func() {
		a.overlayHeader()
		ui.Column().Style(s.Grow(1), s.Padding(8), s.Gap(8)).Children(func() {
			ui.ScrollView().Style(s.Grow(1), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return len(accounts.Get()) == 0 }, func() {
					ui.Show(func() bool { return len(a.accounts.Get()) == 0 }, func() {
						a.emptyOverlay()
					}, func() {
						a.allOfflineOverlay()
					})
				})
				ui.For(accounts, func(v bitcraft.AccountView) uint64 { return v.EntityID }, func(v bitcraft.AccountView) {
					a.accountCard(v)
				})
				// shortcut: the footer scrolls with the cards, so it is not pinned at the bottom when the panel overflows.
				a.overlayFooter()
			})
		})
	})
	a.scheduleRegion()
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
			ui.Show(func() bool {
				return a.showPing.Get() && a.snap.Get().RelayPingMs > 0
			}, func() {
				ui.Text(func() string {
					return strconv.FormatInt(a.snap.Get().RelayPingMs, 10) + " ms"
				}).Style(s.Font(fontMono), s.FontSize(9), s.TextColor(cMuted))
			})
		})

		ui.Show(func() bool { return a.locked.Get() }, func() {
			a.unlockEl = iconButton(iconLock, locales.TooltipUnlock(), a.toggleLock)
		})
		ui.Show(func() bool { return !a.locked.Get() }, func() {
			iconButton(iconSettings, locales.TooltipSettings(), a.openSettings)
			iconButton(iconUnlock, locales.TooltipLock(), a.toggleLock)
			iconButton(iconPower, locales.TrayQuit(), a.quit)
		})
	})
}

func (a *App) emptyOverlay() {
	col := ui.Column().Style(s.Dynamic(func() s.Attr {
		return s.Of(noticePanelStyle, s.Background(cardBG(a.opacity.Get())))
	}))
	a.emptyEl = col
	col.DragWindow().Children(func() {
		texts := ui.Column().Style(s.Gap(8), s.Align(s.Center))
		texts.Children(func() {
			ui.Text(locales.NoAccounts).Style(s.FontSize(13), s.FontWeight(s.Bold))
			ui.Text(locales.NoAccountsHint).Style(mutedStyle)
		})
		ui.Button(locales.OpenSettings).Style(textButtonStyle).OnClick(a.openSettings)
	})
}

// allOfflineOverlay fills the panel when every tracked player is offline and
// the user chose to hide offline players.
func (a *App) allOfflineOverlay() {
	row := ui.Row().Style(s.Dynamic(func() s.Attr {
		return s.Of(noticePanelStyle, s.Background(cardBG(a.opacity.Get())))
	}))
	a.emptyEl = row
	row.DragWindow().Children(func() {
		ui.Text(locales.AllOffline).Style(mutedStyle)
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
				a.buffBadges(v.EntityID, v.Buffs)
				ui.Text(regionText(v.Region, v.RegionName)).Style(mutedStyle, s.NoWrap(true))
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

			ui.Show(func() bool { return a.showCurrent.Get() && v.Current != nil }, func() {
				currentActionView(v.Current)
			})

			ui.Show(func() bool { return a.showPassive.Get() && len(v.Passive) > 0 }, func() {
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
			})

			ui.Show(func() bool { return a.showPlaceables.Get() && len(v.Placeables) > 0 }, func() {
				ui.Text(locales.PlaceablesLabel()).Style(labelStyle)
				for i, p := range v.Placeables {
					if i >= 2 {
						break
					}
					placeableRow(p)
				}
				if len(v.Placeables) > 2 {
					ui.Text(locales.MoreItems(len(v.Placeables) - 2)).Style(faintStyle)
				}
			})

			if v.Travel != nil && v.Travel.Walking {
				ui.Text(locales.WalkingLabel).Style(labelStyle)
			} else {
				ui.Show(func() bool {
					return (v.Current == nil || !a.showCurrent.Get()) &&
						(len(v.Passive) == 0 || !a.showPassive.Get()) &&
						(len(v.Placeables) == 0 || !a.showPlaceables.Get())
				}, func() {
					ui.Text(locales.Idle).Style(faintStyle)
				})
			}

			if !v.Online {
				ui.Text(locales.Offline).Style(s.FontSize(9), s.TextColor(cFaint))
			}
		})
	})
}
