package main

import (
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func (a *App) overlayView() {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(s.Transparent))
	a.overlayCtx = ui.Current()
	accounts := a.visible
	root := ui.Column().Style(overlayRootStyle)
	a.rootEl = root.Focusable().FocusRing(false)
	a.overlayMenu(root)
	root.Children(func() {
		a.overlayHeader()
		ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return len(accounts.Get()) == 0 }, func() {
				ui.Show(func() bool { return len(a.accounts.Get()) == 0 }, func() {
					a.emptyOverlay()
				}, func() {
					ui.Show(a.allAccountsDetached, func() {
						a.allDetachedOverlay()
					}, func() {
						ui.Show(a.anyAccountsDetached, func() {
							a.someDetachedOverlay()
						}, func() {
							a.allOfflineOverlay()
						})
					})
				})
			})
			ui.For(
				func() []cardRow { return cardRows(accounts.Get()) },
				func(r cardRow) uint64 { return r.view.EntityID },
				func(r cardRow) { a.accountCard(r.view) },
			)
			a.overlayFooter()
		})
	})
	size := root.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
		a.fitOverlayHeight(h)
	})
	a.scheduleRegion()
}

func idleStatusLabel(v bitcraft.AccountView, seconds int, now time.Time) string {
	if !v.IdleSince.IsZero() && now.Sub(v.IdleSince) >= time.Duration(seconds)*time.Second {
		return locales.Idle()
	}
	return "-"
}

func (a *App) overlayHeader() {
	header := ui.Row().Style(s.Dynamic(func() s.Attr {
		return s.Of(headerStyle, s.Background(headerBG(a.opacity.Get())))
	}))
	a.headerEl = header
	header.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(6), s.Align(s.Center), s.Overflow(s.ClipX)).DragWindow().Children(func() {
			ui.Box().Style(s.Width(9), s.Height(18), s.Background(cAccent))
			ui.Text(locales.AppTitle).Style(
				s.FontSize(11), s.FontWeight(s.Bold), s.LetterSpacing(1.1),
				s.TextColor(cText), s.SingleLine(true),
			)
			ui.Text(func() string {
				switch a.relayStateGet() {
				case bitcraft.StateLive:
					return locales.StatusLive()
				case bitcraft.StateReconnecting:
					return locales.StatusReconnecting()
				default:
					return locales.StatusOffline()
				}
			}).Style(s.Dynamic(func() s.Attr {
				c := cMuted
				switch a.relayStateGet() {
				case bitcraft.StateLive:
					c = cSuccess
				case bitcraft.StateReconnecting:
					c = cAccent
				}
				return s.Of(s.FontSize(9), s.FontWeight(s.Bold), s.LetterSpacing(0.8), s.TextColor(c))
			}))
			ui.Show(func() bool {
				return a.showPing.Get() && a.relayPingGet() > 0
			}, func() {
				ui.Text(func() string {
					return strconv.FormatInt(a.relayPingGet(), 10) + " ms"
				}).Style(s.Font(fontMono), s.FontSize(9), s.TextColor(cMuted))
			})
		})

		ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return a.uiLocked() }, func() {
				a.unlockEl = iconButton(iconLock, locales.TooltipUnlock(), a.toggleLock)
			})
			ui.Show(func() bool { return !a.uiLocked() }, func() {
				iconButton(iconHistory, locales.NotifyHistoryTitle(), a.openNotifyHistory)
				iconButton(iconSettings, locales.TooltipSettings(), a.openSettings)
				a.lockToggleButton()
				iconButton(iconPower, locales.TrayQuit(), a.quit)
			})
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

// noticeOverlay fills the panel with a single line when no card is shown.
func (a *App) noticeOverlay(text func() string) {
	row := ui.Row().Style(s.Dynamic(func() s.Attr {
		return s.Of(noticePanelStyle, s.Background(cardBG(a.opacity.Get())))
	}))
	a.emptyEl = row
	row.DragWindow().Children(func() {
		ui.Text(text).Style(mutedStyle)
	})
}

// allOfflineOverlay fills the panel when every tracked player is offline and
// the user chose to hide offline players.
func (a *App) allOfflineOverlay() {
	a.noticeOverlay(locales.AllOffline)
}

// allDetachedOverlay tells the overlay where its cards went when every tracked
// account is shown in its own window.
func (a *App) allDetachedOverlay() {
	a.noticeOverlay(locales.AllDetached)
}

// someDetachedOverlay replaces the all-offline message when hidden offline
// accounts and players in their own windows leave no overlay card.
func (a *App) someDetachedOverlay() {
	a.noticeOverlay(locales.SomeDetached)
}

// notifyBadges shows the account's active notifications newest first,
// clipped at the right edge before the buffs and region.
func (a *App) notifyBadges(accountID uint64) {
	ui.Show(func() bool {
		if !a.accountDisplayFor(accountID).NotifyBadges {
			return false
		}
		a.notifyTick.Get()
		return a.hasNotifyBadges(accountID, time.Now())
	}, func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.For(
				func() []recentNotify {
					a.notifyTick.Get()
					return a.notifyBadgesFor(accountID, time.Now())
				},
				func(n recentNotify) uint64 { return n.id },
				func(n recentNotify) {
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Text(func() string { return notifyTitle(n.kind) }).Style(
							s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(cAccent), s.NoWrap(true),
						)
						ring := ui.Box().Style(s.Width(10), s.Height(10), s.NoShrink(true))
						until := n.until
						ring.Draw(func(p *ui.Painter, r ui.Rect) {
							frac := notifyRemaining(until, time.Now())
							cx, cy := r.X+r.W/2, r.Y+r.H/2
							radius := r.W/2 - 1
							var track, arc ui.Path
							track.Circle(0, 0, radius).Cap(ui.RoundCap)
							p.Transform(ui.Matrix{B: -1, C: 1, X: cx, Y: cy}, func() {
								p.StrokePath(&track, 1.5, cTrack)
								if frac > 0 {
									arc.Circle(0, 0, radius).Trim(0, frac).Cap(ui.RoundCap)
									p.StrokePath(&arc, 1.5, cAccent)
								}
							})
						})
						ui.Watch(func() int { return a.notifyTick.Get() }, func(_, _ int) {
							ring.Repaint()
						})
					})
				})
		})
	})
}

// cardRow keeps the full view for a new row while comparing only the fields
// that decide the card's structure. Timer and progress changes leave the row
// standing so its bindings update the shown values in place.
type cardRow struct {
	view      bitcraft.AccountView
	structure bitcraft.AccountView
}

func (r cardRow) Equal(o cardRow) bool { return r.structure.Equal(o.structure) }

func cardRows(accs []bitcraft.AccountView) []cardRow {
	rows := make([]cardRow, len(accs))
	for i, v := range accs {
		rows[i] = cardRow{view: v, structure: cardStructure(v)}
	}
	return rows
}

// cardStructure blanks the values that change on a tick or progress step and
// are read live inside a card, leaving what decides which elements the card
// holds.
func cardStructure(v bitcraft.AccountView) bitcraft.AccountView {
	v.Stamina, v.MaxStamina = 0, 0
	v.Satiation, v.MaxSatiation = 0, 0
	v.Health, v.MaxHealth = 0, 0
	if v.Current != nil {
		c := *v.Current
		c.Value, c.Max = 0, 0
		v.Current = &c
	}
	if v.Travel != nil {
		t := *v.Travel
		t.EndsAt = time.Time{}
		v.Travel = &t
	}
	v.Position = nil
	if len(v.Passive) > 0 {
		list := make([]bitcraft.PassiveCraft, len(v.Passive))
		for i, c := range v.Passive {
			c.ETA = time.Time{}
			c.Remaining = 0
			list[i] = c
		}
		v.Passive = list
	}
	if len(v.Placeables) > 0 {
		list := make([]bitcraft.Placeable, len(v.Placeables))
		for i, p := range v.Placeables {
			p.Remaining = 0
			list[i] = p
		}
		v.Placeables = list
	}
	if len(v.Buffs) > 0 {
		list := make([]bitcraft.ActiveBuff, len(v.Buffs))
		for i, b := range v.Buffs {
			b.Remaining = 0
			list[i] = b
		}
		v.Buffs = list
	}
	return v
}

// cardAccount reads id's newest view from the snapshot so bindings in an
// already built card follow timers and progress in place. The built view is
// the fallback while the snapshot does not carry the account.
func (a *App) cardAccount(id uint64, built bitcraft.AccountView) bitcraft.AccountView {
	if a.snap == nil {
		return built
	}
	for _, v := range a.snap.Get().Accounts {
		if v.EntityID == id {
			return v
		}
	}
	return built
}

func (a *App) accountCard(v bitcraft.AccountView) {
	card := a.playerCard(v, a.overlay)
	a.cardEls[v.EntityID] = card
}

// playerCard builds one account card shared by the overlay and its detached
// window. The window drag and buff tooltip follow the window showing it.
func (a *App) playerCard(v bitcraft.AccountView, parent *mygo.Window) ui.Element {
	live := func() bitcraft.AccountView { return a.cardAccount(v.EntityID, v) }
	card := ui.Row().Style(s.Dynamic(func() s.Attr {
		st := s.Of(cardStyle, s.Background(cardBG(a.opacity.Get())))
		if a.showGameFocus != nil && a.showGameFocus.Get() && a.focusedAccount != nil && a.focusedAccount.Get() == v.EntityID {
			st = s.Of(st, s.BorderColor(cAccent))
		}
		if !v.Online && v.HasData {
			st = s.Of(st, s.Opacity(0.72))
		}
		return st
	}), s.Align(s.Stretch))
	card.DragWindow()
	card.Children(func() {
		ui.Box().Style(s.Width(3), s.Height(s.Fill), s.Background(cardStripe(v)))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(8), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Background(cardStripe(v)))
				ui.Row().Style(s.Grow(1), s.Gap(6), s.Align(s.Center), s.Overflow(s.ClipX)).Children(func() {
					ui.Text(v.Username).Style(
						s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true),
					)
					a.notifyBadges(v.EntityID)
					ui.Spacer()
				})
				a.buffBadges(v.EntityID, v.Buffs, live, parent)
				ui.Text(regionText(v.Region, v.RegionName)).Style(mutedStyle, s.NoWrap(true))
			})

			if !v.HasData {
				ui.Text(locales.Connecting).Style(mutedStyle)
				return
			}

			display := func() AccountDisplayPrefs { return a.accountDisplayFor(v.EntityID) }
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return display().Health }, func() {
					ui.Text(locales.HealthLabel).Style(labelStyle)
					ui.Text(func() string {
						x := live()
						return fmtNum(x.Health) + " / " + fmtNum(x.MaxHealth)
					}).Style(monoStyle)
				})
				ui.Spacer()
				ui.Text(locales.StaminaLabel).Style(labelStyle)
				ui.Text(func() string {
					x := live()
					return fmtNum(x.Stamina) + " / " + fmtNum(x.MaxStamina)
				}).Style(monoStyle)
			})
			ui.Show(func() bool { return display().Satiation }, func() {
				progressBarLive(func() (float64, float64) {
					x := live()
					return x.Satiation, x.MaxSatiation
				}, func() s.Color { return cSatiation }, 2)
			})
			progressBarLive(func() (float64, float64) {
				x := live()
				return x.Stamina, x.MaxStamina
			}, func() s.Color { return cAccent }, 5)
			ui.Show(func() bool { return display().Health }, func() {
				progressBarLive(func() (float64, float64) {
					x := live()
					return x.Health, x.MaxHealth
				}, func() s.Color { return healthColor(live()) }, 5)
			})

			ui.Show(func() bool { return display().Current && v.Current != nil }, func() {
				currentActionLiveView(v.Current, func() *bitcraft.CurrentAction {
					if c := live().Current; c != nil {
						return c
					}
					return v.Current
				})
			})

			ui.Show(func() bool { return display().Passive && len(v.Passive) > 0 }, func() {
				a.passiveSectionLive(v, live)
			})

			ui.Show(func() bool { return display().Placeables && len(v.Placeables) > 0 }, func() {
				ui.Text(locales.PlaceablesLabel()).Style(labelStyle)
				for i, p := range v.Placeables {
					if i >= 2 {
						break
					}
					placeableRow(p, func() time.Duration {
						return placeableRemaining(live().Placeables, p.PlaceableID, p.Remaining)
					})
				}
				if len(v.Placeables) > 2 {
					ui.Text(locales.MoreItems(len(v.Placeables) - 2)).Style(faintStyle)
				}
			})

			// Fixed height keeps the card steady while attack/walk status blinks.
			ui.Show(func() bool { return v.Current == nil || !display().Current || !v.Online }, func() {
				ui.Row().Style(s.Height(14), s.Align(s.Center)).Children(func() {
					switch {
					case !v.Online:
						ui.Text(locales.Offline).Style(faintStyle)
					case v.Attacking:
						ui.Text(locales.AttackingLabel).Style(labelStyle)
					case v.Stunned:
						ui.Text(locales.StunnedLabel).Style(labelStyle)
					case v.KnockedOut:
						ui.Text(locales.KnockedOutLabel).Style(labelStyle)
					case v.Travel != nil && v.Travel.Walking:
						ui.Text(locales.WalkingLabel).Style(labelStyle)
					default:
						ui.Text(func() string {
							seconds := a.cfg.Get().accountNotificationPrefs(v.EntityID).IdleSeconds
							return idleStatusLabel(live(), seconds, a.nowGet())
						}).Style(faintStyle)
					}
				})
			})
		})
		// While a left-button card gesture's modifiers are held, this sheet
		// takes the press instead of the drag handle so the gesture can run.
		// Controls inside the card keep their own clicks.
		ui.Show(func() bool { return a.cardLayerHeldGet() }, func() {
			ui.Box().Style(
				s.Position(s.Absolute), s.Insets(0),
			).HitTest(func(x, y float32, r ui.Rect) bool {
				return !a.cardControlAt(v.EntityID, ui.Point{X: x, Y: y})
			}).Role(ui.RoleNone).OnClick(func() {})
		})
	})
	return card
}

// lockToggleButton shows the saved lock state's action, even while Ctrl is
// holding the windows temporarily unlocked.
func (a *App) lockToggleButton() {
	locked := func() bool { return a.locked != nil && a.locked.Get() }
	ui.Show(locked, func() {
		iconButton(iconLock, locales.TooltipUnlock(), a.toggleLock)
	})
	ui.Show(func() bool { return !locked() }, func() {
		iconButton(iconUnlock, locales.TooltipLock(), a.toggleLock)
	})
}

func (a *App) rememberCardPassiveButton(id uint64, el ui.Element) {
	if a.cardPassiveButtons == nil {
		a.cardPassiveButtons = map[uint64]ui.Element{}
	}
	a.cardPassiveButtons[id] = el
}

func (a *App) cardControlAt(id uint64, p ui.Point) bool {
	btn, ok := a.cardPassiveButtons[id]
	if !ok || !btn.Valid() {
		return false
	}
	b := btn.Bounds()
	return p.X >= b.X && p.X < b.X+b.W && p.Y >= b.Y && p.Y < b.Y+b.H
}
