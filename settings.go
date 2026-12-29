package main

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const settingsControlWidth = 210

type prefs struct {
	opacity            float64
	historyOpacity     float64
	historyBottomUp    bool
	historyOpenOnStart bool
	detachedBottomUp   bool
	alwaysOnTop        bool
	locked             bool
	showHealth         bool
	showSatiation      bool
	hideOffline        bool
	showPing           bool
	showCurrent        bool
	showPassive        bool
	showPlaceables     bool
	showNotifyBadges   bool
	showGameFocus      bool
	locale             string
	gameLocale         string
	stamina            bool
	staminaMinUse      float64
	health             bool
	healthMinLoss      float64
	satiation          bool
	satiationMin       float64
	passive            bool
	placeable          bool
	active             bool
	travel             bool
	travelMin          int
	buffs              bool
	idle               bool
	idleSeconds        int
	idleSnooze         bool
	cooldownSeconds    int
	spawns             bool
	focusGame          bool
	shortcuts          shortcutsPrefs
}

type shortcutsPrefs struct {
	overlay         ui.KeyShortcut
	settings        ui.KeyShortcut
	history         ui.KeyShortcut
	lock            ui.KeyShortcut
	unlockMods      string
	cardFocusClick  string
	cardDetachClick string
	switchWindow    string
}

// settingsAccount is the subset of an account a Settings row displays.
// AccountView is rebuilt every second with fresh timers; binding rows to
// it would recreate them (and drop text focus) on every tick. This
// projection only changes when something the row shows actually changes.
type settingsAccount struct {
	EntityID   uint64
	Username   string
	Region     int
	RegionName string
	Online     bool
	WindowKey  string
}

// accountDragID is the value a Settings knob drags.
type accountDragID uint64

// accountDragState is the account a Settings drag moves and the row it would
// go before, or after when after is true.
type accountDragState struct {
	id, target uint64
	after      bool
}

func settingsRows(views []bitcraft.AccountView) []settingsAccount {
	rows := make([]settingsAccount, 0, len(views))
	for _, v := range views {
		rows = append(rows, settingsAccount{
			EntityID:   v.EntityID,
			Username:   v.Username,
			Region:     v.Region,
			RegionName: v.RegionName,
			Online:     v.Online,
			WindowKey:  v.WindowKey,
		})
	}
	return rows
}

func (a *App) syncSettingsAccounts(views []bitcraft.AccountView) {
	added := false
	for _, v := range views {
		if _, ok := a.accountPrefs[v.EntityID]; !ok {
			a.accountSignalsFor(v.EntityID)
			added = true
		}
	}
	if added {
		a.refreshNotifyBadges()
	}
	// Rebuilding rows mid-drag would drop the drag source, its copy and its
	// end callback; the next tick after the drag catches them up.
	if a.accountDrag != nil && a.accountDrag.Peek().id != 0 {
		return
	}
	rows := a.settingsAccounts.Peek()
	if len(rows) == len(views) {
		same := true
		for i, v := range views {
			r := rows[i]
			if r.EntityID != v.EntityID || r.Username != v.Username ||
				r.Region != v.Region || r.RegionName != v.RegionName ||
				r.Online != v.Online || r.WindowKey != v.WindowKey {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	a.settingsAccounts.Set(settingsRows(views))
}

func (a *App) settingsView() {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(cDark))
	accounts := a.settingsAccounts

	ui.Watch(func() prefs {
		return prefs{
			opacity:            a.opacity.Get(),
			historyOpacity:     a.historyOpacity.Get(),
			historyBottomUp:    a.historyBottomUp.Get(),
			historyOpenOnStart: a.historyOpenOnStart.Get(),
			detachedBottomUp:   a.detachedBottomUp.Get(),
			alwaysOnTop:        a.alwaysOnTop.Get(),
			locked:             a.locked.Get(),
			showHealth:         a.showHealth.Get(),
			showSatiation:      a.showSatiation.Get(),
			hideOffline:        a.hideOffline.Get(),
			showPing:           a.showPing.Get(),
			showCurrent:        a.showCurrent.Get(),
			showPassive:        a.showPassive.Get(),
			showPlaceables:     a.showPlaceables.Get(),
			showNotifyBadges:   a.showNotifyBadges.Get(),
			showGameFocus:      a.showGameFocus.Get(),
			locale:             a.locale.Get(),
			gameLocale:         a.gameLocale.Get(),
			stamina:            a.notifyStamina.Get(),
			staminaMinUse:      a.notifyStaminaMinUse.Get(),
			health:             a.notifyHealth.Get(),
			healthMinLoss:      a.notifyHealthMinLoss.Get(),
			satiation:          a.notifySatiation.Get(),
			satiationMin:       a.notifySatiationMin.Get(),
			passive:            a.notifyPassive.Get(),
			placeable:          a.notifyPlaceable.Get(),
			active:             a.notifyActive.Get(),
			travel:             a.notifyTravel.Get(),
			travelMin:          a.notifyTravelMin.Get(),
			buffs:              a.notifyBuffs.Get(),
			idle:               a.notifyIdle.Get(),
			idleSeconds:        a.notifyIdleSeconds.Get(),
			idleSnooze:         a.notifyIdleSnooze.Get(),
			cooldownSeconds:    a.notifyCooldown.Get(),
			spawns:             a.notifySpawns.Get(),
			focusGame:          a.notifyFocus.Get(),
			shortcuts: shortcutsPrefs{
				overlay:         shortcutSignalGet(a.shortcutOverlay),
				settings:        shortcutSignalGet(a.shortcutSettings),
				history:         shortcutSignalGet(a.shortcutHistory),
				lock:            shortcutSignalGet(a.shortcutLock),
				unlockMods:      shortcutStringGet(a.unlockMods),
				cardFocusClick:  shortcutStringGet(a.cardFocusClick),
				cardDetachClick: shortcutStringGet(a.cardDetachClick),
				switchWindow:    shortcutStringGet(a.switchWindowShortcut),
			},
		}
	}, func(p, prev prefs) {
		if prev == (prefs{}) {
			return
		}
		a.applyPrefs(p, prev)
	})

	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(cDark), s.Font(fontUI), s.FontSize(12), s.TextColor(cText),
	).Children(func() {
		ui.Row().Style(
			s.Height(46), s.Padding(0, 16), s.Gap(10), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
		).Children(func() {
			ui.Box().Style(s.Width(3), s.Height(18), s.Background(cAccent))
			ui.Text(locales.SettingsTitle).Style(
				s.FontSize(15), s.FontWeight(s.Bold), s.LetterSpacing(1),
			)
			ui.Spacer()
			a.relayStatusPill()
		})

		a.settingsTabs()
		ui.TabPanels(a.settingsTab,
			func() { a.accountsTab(accounts) },
			a.notificationsTab,
			a.appearanceTab,
			func() { a.shortcutsTab(accounts) },
			a.infoTab,
		)
	})
}

// relayStatusPill is the bordered connection badge shown in the header.
func (a *App) relayStatusPill() {
	colors := func() (bg, border, fg s.Color) {
		bg, border, fg = s.RGBA(255, 255, 255, 0.04), cBorder, cMuted
		switch a.relayStateGet() {
		case bitcraft.StateLive:
			bg, border, fg = s.RGBA(74, 214, 155, 0.12), s.RGBA(74, 214, 155, 0.45), cSuccess
		case bitcraft.StateReconnecting:
			bg, border, fg = cAccentDim, s.RGBA(242, 178, 51, 0.45), cAccent
		}
		return bg, border, fg
	}
	fgColor := func() s.Color {
		_, _, fg := colors()
		return fg
	}
	ui.Row().Style(
		s.Gap(6), s.Align(s.Center), s.Padding(4, 10),
		s.Background(func() s.Color { bg, _, _ := colors(); return bg }),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color { _, border, _ := colors(); return border }),
	).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Background(fgColor))
		ui.Text(func() string { return relayStatusText(a.relayStateGet()) }).Style(
			s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(fgColor), s.NoWrap(true),
		)
	})
}

func (a *App) settingsTabs() {
	tab := a.settingsTab
	labels := []string{
		locales.TabAccounts(),
		locales.TabNotifications(),
		locales.TabAppearance(),
		locales.TabShortcuts(),
		locales.TabInfo(),
	}
	tabs := ui.TabsBase(tab)
	tabs.List.Style(
		s.Width(s.Fill), s.Height(38), s.Padding(0, 8), s.Gap(2),
		s.Align(s.Stretch), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
	).Children(func() {
		for i, name := range labels {
			item := tabs.Tab()
			item.Label(name).Style(settingsTabStyle).Children(func() {
				ui.Text(name).Style(s.SingleLine(true))
			})
			item.Draw(func(p *ui.Painter, r ui.Rect) {
				if tab.Peek() == i {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, cAccent, 0)
				}
			})
			ui.Effect(func() {
				tab.Get()
				item.Repaint()
			})
		}
	})
}

func settingsScroll(children func()) {
	ui.ScrollView().Style(
		s.Grow(1), s.Width(s.Fill), s.Padding(16), s.Gap(16),
	).Children(children)
}

func settingsGroup(title string, children func()) {
	ui.Column().Style(groupStyle).Children(func() {
		ui.Text(title).Style(settingsGroupTitleStyle)
		children()
	})
}

func settingsCountBadge(count func() string) {
	ui.Row().Style(countBadgeStyle).Children(func() {
		ui.Text(count).Style(s.FontSize(10), s.TextColor(cMuted), s.NoWrap(true))
	})
}

func (a *App) accountsTab(accounts *ui.Signal[[]settingsAccount]) {
	settingsScroll(func() {
		group := ui.Column().Style(groupStyle)
		group.OnDragMove(func(id accountDragID, at ui.Point) {
			a.updateAccountDrop(accounts.Peek(), uint64(id), at)
		})
		group.OnDragOver(func(id accountDragID, over bool) {
			if !over && a.accountDrag.Peek().id == uint64(id) {
				a.accountDrag.Set(accountDragState{})
			}
		})
		group.OnDrop(func(id accountDragID, at ui.Point) {
			a.dropAccountAt(accounts.Peek(), uint64(id), at)
		})
		// Drawn on the group so the drop line can sit in the gap between
		// cards; a card's own DrawOver is clipped to its box.
		group.DrawOver(func(p *ui.Painter, r ui.Rect) {
			d := a.accountDrag.Peek()
			if d.id == 0 || d.id == d.target {
				return
			}
			target, ok := a.accountRowEls[d.target]
			if !ok || !target.Valid() {
				return
			}
			b := target.Bounds()
			y := b.Y - accountsGroupGap/2 - 1
			if d.after {
				y = b.Y + b.H + accountsGroupGap/2 - 1
			}
			views := accounts.Peek()
			for i, v := range views {
				if v.EntityID != d.target {
					continue
				}
				if !d.after && i > 0 {
					if prev, ok := a.accountRowEls[views[i-1].EntityID]; ok && prev.Valid() {
						pb := prev.Bounds()
						y = (pb.Y+pb.H+b.Y)/2 - 1
					}
				}
				if d.after && i+1 < len(views) {
					if next, ok := a.accountRowEls[views[i+1].EntityID]; ok && next.Valid() {
						nb := next.Bounds()
						y = (b.Y+b.H+nb.Y)/2 - 1
					}
				}
				break
			}
			p.Fill(ui.Rect{X: b.X, Y: y, W: b.W, H: 2}, cAccent, 0)
		})
		ui.Effect(func() {
			a.accountDrag.Get()
			group.Repaint()
		})
		group.Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(locales.AccountsSection).Style(settingsGroupTitleStyle)
				ui.Spacer()
				settingsCountBadge(func() string { return strconv.Itoa(len(accounts.Get())) })
			})

			ui.Show(func() bool { return len(accounts.Get()) == 0 }, func() {
				ui.Text(locales.NoAccountsSettings).Style(faintStyle)
			})

			ui.For(accounts, func(v settingsAccount) uint64 { return v.EntityID }, func(v settingsAccount) {
				a.settingsAccountRow(v)
			})
		})

		settingsGroup(locales.AddPlayerSection(), func() {
			ui.Text(locales.AccountsHint).Style(s.FontSize(11), s.TextColor(cMuted))
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SearchField(a.searchQuery).
					OnSubmit(a.searchPlayers).
					OnChange(a.onSearchChange).
					Placeholder(locales.SearchPlaceholder()).
					Label(locales.SearchAction()).
					Style(s.Grow(1), s.Height(30), s.Radius(0), s.Background(cDark),
						s.BorderWidth(1), s.BorderColor(cBorder))
				ui.Button(locales.SearchAction).Style(searchButtonStyle).OnClick(a.searchPlayers)
			})

			ui.Show(func() bool { return a.searching.Get() }, func() {
				ui.Text(locales.Loading).Style(faintStyle)
			})
			ui.Show(func() bool { return a.searchError.Get() != "" }, func() {
				ui.Text(func() string { return a.searchError.Get() }).Style(s.TextColor(cDanger))
			})
			ui.Show(func() bool {
				return a.searched.Get() && !a.searching.Get() && a.searchError.Get() == "" && len(a.searchResults.Get()) == 0
			}, func() {
				ui.Text(locales.SearchEmpty).Style(faintStyle)
			})
			ui.Show(func() bool {
				return len(a.searchResults.Get()) > 0 && !a.searching.Get()
			}, func() {
				ui.For(a.searchResults, func(p bitcraft.Player) uint64 { return p.EntityID.Uint64() }, func(p bitcraft.Player) {
					ui.Row().Style(
						s.Gap(8), s.Align(s.Center), s.PaddingTop(6),
						s.BorderWidth(1, 0, 0, 0), s.BorderColor(cTrack),
					).Children(func() {
						ui.Text(p.Username).Style(s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1))
						ui.Text(func() string {
							return locales.RegionLabel(strconv.Itoa(p.Region))
						}).Style(mutedStyle, s.NoWrap(true))
						ui.Text(func() string {
							if p.SignedIn {
								return locales.Online()
							}
							return locales.Offline()
						}).Style(faintStyle, s.NoWrap(true))
						ui.Button(func() string {
							if a.isTracked(p.EntityID.Uint64()) {
								return locales.AddedLabel()
							}
							return locales.AddAction()
						}).Disabled(func() bool {
							return a.isTracked(p.EntityID.Uint64())
						}).Style(textButtonStyle).OnClick(func() {
							a.addPlayer(p)
						})
					})
				})
			})
		})
	})
}

func (a *App) settingsAccountRow(v settingsAccount) {
	sig := a.windowKeySignal(v.EntityID, v.WindowKey)
	st := a.accountSignalsFor(v.EntityID)
	a.watchAccountSettings(v.EntityID, st)
	ui.Watch(st.open.Get, func(open, _ bool) {
		if !open {
			return
		}
		for id, other := range a.accountPrefs {
			if id != v.EntityID {
				other.open.Set(false)
			}
		}
	})
	row := ui.Column().Style(
		s.Width(s.Fill), s.Gap(8), s.Padding(10, 12), s.Background(cCard),
		s.BorderWidth(1), s.BorderColor(cBorder),
	)
	a.accountRowEls[v.EntityID] = row
	row.DragFrom(func() any {
		if a.accountGrab != v.EntityID {
			return nil
		}
		return accountDragID(v.EntityID)
	})
	row.OnDragging(func(on bool) {
		if on {
			a.accountDrag.Set(accountDragState{id: v.EntityID})
		} else {
			a.accountDrag.Set(accountDragState{})
		}
	})
	row.OnDragMove(func(id accountDragID, at ui.Point) {
		if uint64(id) == v.EntityID {
			if a.accountDrag.Peek().id == uint64(id) {
				a.accountDrag.Set(accountDragState{})
			}
			return
		}
		r := row.Bounds()
		next := accountDragState{id: uint64(id), target: v.EntityID, after: at.Y > r.Y+r.H/2}
		if a.accountDrag.Peek() != next {
			a.accountDrag.Set(next)
		}
	})
	row.OnDragOver(func(id accountDragID, over bool) {
		if over || uint64(id) == v.EntityID {
			return
		}
		if a.accountDrag.Peek().target == v.EntityID {
			a.accountDrag.Set(accountDragState{})
		}
	})
	row.OnDrop(func(id accountDragID, at ui.Point) {
		r := row.Bounds()
		a.moveAccount(uint64(id), v.EntityID, at.Y > r.Y+r.H/2)
	})
	row.Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			knob := ui.Row().Style(
				s.Width(18), s.Height(24), s.Align(s.Center), s.Justify(s.Center),
				s.NoShrink(true), s.Hover(s.Background(cHover)),
				s.Dynamic(func() s.Attr {
					if a.accountDrag.Get().id == v.EntityID {
						return s.Cursor(s.CursorGrabbing)
					}
					return s.Cursor(s.CursorGrab)
				}),
			)
			knob.OnPress(func(down bool) {
				if down {
					a.accountGrab = v.EntityID
				} else if a.accountGrab == v.EntityID {
					a.accountGrab = 0
				}
			})
			knob.Label(locales.ReorderAccount(v.Username)).Tooltip(locales.ReorderAccountHint())
			knob.Children(func() {
				ui.Icon(iconGripVertical).Style(
					s.Width(14), s.Height(14), s.TextColor(cMuted), s.Hover(s.TextColor(cText)),
				)
			})
			ui.Box().Style(s.Width(7), s.Height(7), s.Background(func() s.Color {
				if v.Online {
					return cSuccess
				}
				return cFaint
			}()))
			ui.Text(v.Username).Style(s.FontWeight(s.Bold), s.SingleLine(true))
			ui.Row().Style(chipStyle).Children(func() {
				ui.Text(regionCodeText(v.Region)).Style(
					s.Font(fontMono), s.FontSize(10), s.TextColor(cMuted), s.NoWrap(true),
				)
			})
			ui.Spacer()
			ui.Show(st.custom, func() {
				ui.Text(locales.AccountCustomBadge).Style(
					s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(cAccent),
					s.Background(cAccentDim), s.Padding(1, 6), s.NoWrap(true),
				)
			})
			iconButton(iconTrash, locales.RemoveAction(), func() { st.confirmRemove.Set(true) }).
				Style(s.Background(cChip),
					s.Hover(s.Background(cBorder)),
					s.Pressed(s.Background(cTrack)))
			ui.Dialog(st.confirmRemove, func(panel ui.Element) {
				panel.Label(locales.RemoveAccountTitle()).Style(
					s.Width(320), s.Padding(16), s.Gap(10), s.Radius(0),
					s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
				)
				ui.Text(locales.RemoveAccountTitle()).Style(s.FontSize(13), s.FontWeight(s.Bold))
				ui.Text(locales.RemoveAccountMessage(v.Username)).Style(mutedStyle)
				ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(locales.CancelAction()).Style(textButtonStyle).OnClick(func() {
						st.confirmRemove.Set(false)
					})
					ui.Button(locales.RemoveAction()).Style(
						textButtonStyle, s.TextColor(cDanger),
						s.BorderColor(s.RGBA(255, 96, 96, 0.45)),
						s.Hover(s.Background(s.RGBA(255, 96, 96, 0.12)), s.BorderColor(cDanger)),
					).OnClick(func() {
						st.confirmRemove.Set(false)
						a.removePlayer(v.EntityID)
					})
				})
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			help := ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true))
			help.Children(func() {
				ui.Text(locales.WindowKeyLabel).Style(mutedStyle, s.NoWrap(true))
				ui.Icon(iconInfo).Style(s.Width(11), s.Height(11), s.TextColor(cFaint))
			})
			windowKeyHelp(help)
			ui.TextInput(sig).
				OnSubmit(func() { a.setWindowKey(v.EntityID, sig.Peek()) }).
				Placeholder(locales.WindowKeyPlaceholder()).
				Label(locales.WindowKeyLabel()).
				Style(s.Grow(1), s.Radius(0), s.Background(cDark),
					s.BorderWidth(1), s.BorderColor(cBorder), s.Padding(1, 8), s.MaxWidth(
						ui.ShapeText(locales.WindowKeyPlaceholder(), s.Of(s.Font(fontUI), s.FontSize(12)), 0).Width+24,
					))
			ui.Spacer()
			ui.Text(locales.DetachedWindow()).Style(s.NoWrap(true))
			detached := a.detachedSignal(v.EntityID)
			squareSwitch(detached).Label(locales.DetachedWindow()).OnChange(func() {
				a.setDetached(v.EntityID, detached.Peek())
			})
		})
		ui.Box().Style(separatorStyle)
		co := ui.CollapsibleBase(st.open)
		co.Trigger.Label(locales.AccountSettingsTrigger()).Style(
			s.Gap(6), s.Align(s.Center), s.AlignSelf(s.Start), s.Cursor(s.CursorPointer),
		).Children(func() {
			ui.Show(st.open, func() {
				ui.Icon(iconChevronUp).Style(s.Width(12), s.Height(12), s.TextColor(cMuted))
			}, func() {
				ui.Icon(iconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(cFaint))
			})
			ui.Text(locales.AccountSettingsTrigger).Style(s.FontSize(11), s.TextColor(cMuted))
		})
		co.Panel(func(ui.Element) {
			a.accountSettingsPanel(st, v.EntityID, v.Username)
		})
	})
}

// accountDropTarget maps a pointer over the accounts group but outside its
// rows, such as a gap or the padding below the list, to the row that would go
// before or after it.
func (a *App) accountDropTarget(views []settingsAccount, id uint64, at ui.Point) (target uint64, after, ok bool) {
	var last uint64
	for _, v := range views {
		if v.EntityID == id {
			continue
		}
		row, found := a.accountRowEls[v.EntityID]
		if !found || !row.Valid() {
			continue
		}
		r := row.Bounds()
		if at.Y < r.Y+r.H/2 {
			return v.EntityID, false, true
		}
		last = v.EntityID
	}
	if last != 0 {
		return last, true, true
	}
	return 0, false, false
}

func (a *App) updateAccountDrop(views []settingsAccount, id uint64, at ui.Point) {
	target, after, ok := a.accountDropTarget(views, id, at)
	if !ok {
		a.accountDrag.Set(accountDragState{})
		return
	}
	next := accountDragState{id: id, target: target, after: after}
	if a.accountDrag.Peek() != next {
		a.accountDrag.Set(next)
	}
}

func (a *App) dropAccountAt(views []settingsAccount, id uint64, at ui.Point) {
	if target, after, ok := a.accountDropTarget(views, id, at); ok {
		a.moveAccount(id, target, after)
	}
}

// moveAccount moves the account id before target in the saved order, or after
// target when after is true, and updates Settings and the overlay right away.
func (a *App) moveAccount(id, target uint64, after bool) {
	if id == target {
		return
	}
	views := a.snap.Peek().Accounts
	from, targetIdx := -1, -1
	for i, v := range views {
		switch v.EntityID {
		case id:
			from = i
		case target:
			targetIdx = i
		}
	}
	if from < 0 || targetIdx < 0 {
		return
	}
	to := targetIdx
	if after {
		to++
	}
	if from < to {
		to--
	}
	if to == from {
		return
	}
	if a.hub != nil && !a.hub.MoveAccount(id, to) {
		return
	}
	next := moveItem(views, from, to)
	snap := a.snap.Peek()
	snap.Accounts = next
	a.snap.Set(snap)
	a.accounts.Set(next)
	a.syncSettingsAccounts(next)
	var detached []uint64
	if a.cfg != nil {
		detached = a.cfg.Get().DetachedAccounts
	}
	a.visible.Set(visibleAccounts(next, a.hideOffline.Peek(), detached))
	a.scheduleRegion()
}

func moveItem[T any](items []T, from, to int) []T {
	out := slices.Clone(items)
	item := out[from]
	out = slices.Delete(out, from, from+1)
	return slices.Insert(out, to, item)
}

func (a *App) watchAccountSettings(id uint64, st *accountSignals) {
	first := true
	ui.WatchFunc(func() accountSettingsState {
		return st.state()
	}, func(cur, prev accountSettingsState) {
		if first {
			first = false
			return
		}
		a.accountSettingsChanged(id, st, cur, prev)
	}, func(x, y accountSettingsState) bool { return x == y })
}

func (a *App) accountSettingsPanel(st *accountSignals, id uint64, username string) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Of(settingRowStyle, s.Background(cChip), s.Padding(8, 10))).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(locales.AccountCustomSettings).Style(s.FontWeight(s.Bold), s.TextColor(cText))
				ui.Text(locales.AccountCustomSettingsHint).Style(mutedStyle)
			})
			ui.Show(st.hasSaved, func() {
				ui.Button(locales.ResetAccountSettingsAction()).Style(textButtonStyle).OnClick(func() {
					st.confirmReset.Set(true)
				})
			})
			squareSwitch(st.custom).Label(locales.AccountCustomSettings())
		})
		ui.Show(st.custom, func() {
			ui.Text(locales.NotificationsSection).Style(groupTitleStyle)
			ui.Text(locales.NotifyFiltersSharedHint).Style(mutedStyle)
			percentNotifyRow(locales.NotifySatiation(), locales.NotifySatiationThreshold(), st.notifySatiation, st.notifySatiationMin)
			percentNotifyRow(locales.NotifyStamina(), locales.NotifyStaminaMinUse(), st.notifyStamina, st.notifyStaminaMin)
			percentNotifyRow(locales.NotifyHealth(), locales.NotifyHealthMinLoss(), st.notifyHealth, st.notifyHealthMin)
			switchRow(locales.NotifyActive, st.notifyActive)
			switchRow(locales.NotifyPassive, st.notifyPassive)
			tilesNotifyRow(locales.NotifyTravel(), locales.NotifyTravelMinDistance(), st.notifyTravel, st.notifyTravelMin)
			secondsNotifyRow(locales.NotifyIdle(), locales.NotifyIdleSeconds(), st.notifyIdle, st.notifyIdleSeconds)
			switchRow(locales.NotifyIdleSnooze, st.notifyIdleSnooze)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.NotifyBuffsSection()).Style(groupTitleStyle)
			switchRow(locales.NotifyBuffs, st.notifyBuffs)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.NotifySpawnsSection()).Style(groupTitleStyle)
			switchRow(locales.NotifySpawns, st.notifySpawns)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.NotifyPlaceablesSection()).Style(groupTitleStyle)
			switchRow(locales.NotifyPlaceable, st.notifyPlaceable)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.NotifyHistorySection).Style(groupTitleStyle)
			switchRow(locales.NotifyHistoryShow, st.showHistory)
			ui.Text(locales.NotifyHistoryShowHint).Style(mutedStyle)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.PlayerCardSection).Style(groupTitleStyle)
			switchRow(locales.ShowNotifyBadges, st.showNotifyBadges)
			switchRow(locales.ShowSatiation, st.showSatiation)
			switchRow(locales.ShowHealth, st.showHealth)
			switchRow(locales.ShowCurrentAction, st.showCurrent)
			switchRow(locales.ShowPassiveCrafts, st.showPassive)
			switchRow(locales.ShowPlaceables, st.showPlaceables)
			switchRow(locales.DetachedBottomUp, st.detachedBottomUp)
			ui.Text(locales.DetachedBottomUpHint()).Style(mutedStyle)
		})
		ui.Dialog(st.confirmReset, func(panel ui.Element) {
			panel.Label(locales.ResetAccountSettingsTitle()).Style(
				s.Width(320), s.Padding(16), s.Gap(10), s.Radius(0),
				s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
			)
			ui.Text(locales.ResetAccountSettingsTitle()).Style(s.FontSize(13), s.FontWeight(s.Bold))
			ui.Text(locales.ResetAccountSettingsMessage(username)).Style(mutedStyle)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CancelAction()).Style(textButtonStyle).OnClick(func() {
					st.confirmReset.Set(false)
				})
				ui.Button(locales.ResetAction()).Style(
					textButtonStyle, s.TextColor(cDanger),
					s.BorderColor(s.RGBA(255, 96, 96, 0.45)),
					s.Hover(s.Background(s.RGBA(255, 96, 96, 0.12)), s.BorderColor(cDanger)),
				).OnClick(func() {
					st.confirmReset.Set(false)
					a.resetAccountSettings(id, st)
				})
			})
		})
	})
}

func windowKeyHelp(anchor ui.Element) {
	ui.TooltipBase(anchor, locales.WindowKeyHint(), func(tip ui.Element) {
		tip.Style(
			s.Width(300), s.Padding(12), s.Gap(8), s.Radius(0),
			s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
			s.Font(fontUI), s.FontSize(11), s.TextColor(cText),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.45)}),
		).Children(func() {
			ui.Text(locales.WindowKeyLabel()).Style(s.FontSize(11), s.FontWeight(s.Bold))
			ui.Text(locales.WindowKeyHelpIntro()).Style(mutedStyle)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.WindowKeyHelpExamples()).Style(groupTitleStyle)
			settingHelpExample(locales.WindowKeyHelpDirect(), "Owner")
			settingHelpExample(locales.WindowKeyHelpPreview(), "bitcraft1")
			settingHelpExample(locales.WindowKeyHelpSandbox(), "MyBox")
			ui.Box().Style(separatorStyle)
			ui.Text(locales.WindowKeyHelpFooter()).Style(mutedStyle)
		})
	})
}

func switchWindowHelp(anchor ui.Element) {
	ui.TooltipBase(anchor, locales.ShortcutWindowSwitchHint(), func(tip ui.Element) {
		tip.Style(
			s.Width(300), s.Padding(12), s.Gap(8), s.Radius(0),
			s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
			s.Font(fontUI), s.FontSize(11), s.TextColor(cText),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.45)}),
		).Children(func() {
			ui.Text(locales.ShortcutWindowSwitch()).Style(s.FontSize(11), s.FontWeight(s.Bold))
			ui.Text(locales.ShortcutWindowSwitchHelpIntro()).Style(mutedStyle)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.ShortcutWindowSwitchHelpBehavior()).Style(groupTitleStyle)
			switchWindowCycleDiagram()
			ui.Text(locales.ShortcutWindowSwitchHelpOrder()).Style(mutedStyle)
			ui.Text(locales.ShortcutWindowSwitchHelpAdvance()).Style(mutedStyle)
			ui.Text(locales.ShortcutWindowSwitchHelpHold()).Style(mutedStyle)
			ui.Box().Style(separatorStyle)
			ui.Text(locales.ShortcutWindowSwitchHelpFooter()).Style(mutedStyle)
		})
	})
}

// switchWindowCycleDiagram draws three game windows in switch order, with
// the last one looping back to the first.
func switchWindowCycleDiagram() ui.Element {
	const (
		boxW   float32 = 56
		boxH   float32 = 28
		gap    float32 = 30
		height float32 = 54
	)
	el := ui.Box().Style(s.Width(s.Fill), s.Height(height)).Label("1 → 2 → 3 → 1")
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		x0 := r.X + (r.W-(boxW*3+gap*2))/2
		y0 := r.Y + 2
		labelStyle := s.Of(s.Font(fontMono), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(cText))
		for i := 0; i < 3; i++ {
			x := x0 + float32(i)*(boxW+gap)
			p.Fill(ui.Rect{X: x, Y: y0, W: boxW, H: boxH}, cBorder, 0)
			p.Fill(ui.Rect{X: x + 1, Y: y0 + 1, W: boxW - 2, H: boxH - 2}, cChip, 0)
			label := p.ShapeText(strconv.Itoa(i+1), labelStyle, 0)
			p.Text(label, x+(boxW-label.Width)/2, y0+(boxH-label.Height)/2, cText)
		}
		midY := y0 + boxH/2
		for i := 0; i < 2; i++ {
			from := x0 + float32(i)*(boxW+gap) + boxW + 5
			to := x0 + float32(i+1)*(boxW+gap) - 5
			p.StrokePolyline([][2]float32{{from, midY}, {to, midY}}, 1.2, cMuted)
			p.StrokePolyline([][2]float32{{to - 6, midY - 4}, {to, midY}, {to - 6, midY + 4}}, 1.2, cMuted)
		}
		cx1 := x0 + boxW/2
		cx3 := x0 + 2*(boxW+gap) + boxW/2
		bottom := y0 + boxH
		wrapY := bottom + 18
		endY := bottom + 3
		p.StrokePolyline([][2]float32{{cx3, bottom}, {cx3, wrapY}, {cx1, wrapY}, {cx1, endY}}, 1.2, cMuted)
		p.StrokePolyline([][2]float32{{cx1 - 4, endY + 6}, {cx1, endY}, {cx1 + 4, endY + 6}}, 1.2, cMuted)
	})
	return el
}

func settingHelpExample(label, value string) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(mutedStyle, s.Grow(1), s.NoWrap(true))
		ui.Text(value).Style(
			s.Font(fontMono), s.FontSize(10), s.TextColor(cText),
			s.Background(cTrack), s.Padding(1, 5), s.NoWrap(true),
		)
	})
}

func (a *App) notificationsTab() {
	settingsScroll(func() {
		settingsGroup(locales.NotificationsSection(), func() {
			ui.Text(locales.GlobalSettingsHint).Style(mutedStyle)
			percentNotifyRow(locales.NotifySatiation(), locales.NotifySatiationThreshold(), a.notifySatiation, a.notifySatiationMin)
			ui.Text(locales.NotifySatiationThresholdHint).Style(mutedStyle)
			percentNotifyRow(locales.NotifyStamina(), locales.NotifyStaminaMinUse(), a.notifyStamina, a.notifyStaminaMinUse)
			ui.Text(locales.NotifyStaminaMinUseHint).Style(mutedStyle)
			percentNotifyRow(locales.NotifyHealth(), locales.NotifyHealthMinLoss(), a.notifyHealth, a.notifyHealthMinLoss)
			ui.Text(locales.NotifyHealthMinLossHint).Style(mutedStyle)
			switchRow(locales.NotifyActive, a.notifyActive)
			switchRow(locales.NotifyPassive, a.notifyPassive)
			tilesNotifyRow(locales.NotifyTravel(), locales.NotifyTravelMinDistance(), a.notifyTravel, a.notifyTravelMin)
			ui.Text(locales.NotifyTravelMinDistanceHint()).Style(mutedStyle)
			secondsNotifyRow(locales.NotifyIdle(), locales.NotifyIdleSeconds(), a.notifyIdle, a.notifyIdleSeconds)
			ui.Text(locales.NotifyIdleSecondsHint()).Style(mutedStyle)
		})

		settingsGroup(locales.NotifyFiltersSection(), func() {
			ui.Text(locales.NotifyFiltersSharedHint).Style(mutedStyle)
			ui.Text(locales.NotifyBuffsSection()).Style(groupTitleStyle)
			switchRow(locales.NotifyBuffs, a.notifyBuffs)
			a.buffFilterSettingRow()
			ui.Box().Style(separatorStyle)
			ui.Text(locales.NotifySpawnsSection()).Style(groupTitleStyle)
			switchRow(locales.NotifySpawns, a.notifySpawns)
			a.spawnFilterSettingRow()
			ui.Box().Style(separatorStyle)
			ui.Text(locales.NotifyPlaceablesSection()).Style(groupTitleStyle)
			switchRow(locales.NotifyPlaceable, a.notifyPlaceable)
			a.placeableFilterSettingRow()
		})

		settingsGroup(locales.NotifyFrequencySection(), func() {
			switchRow(locales.NotifyIdleSnooze, a.notifyIdleSnooze)
			ui.Text(locales.NotifyIdleSnoozeHint()).Style(mutedStyle)
			ui.Box().Style(separatorStyle)
			cooldownNotifyRow(locales.NotifyCooldownSeconds(), a.notifyCooldown)
			ui.Text(locales.NotifyCooldownHint).Style(mutedStyle)
		})

		settingsGroup(locales.NotifyClickSection(), func() {
			switchRow(locales.NotifyFocusGame, a.notifyFocus)
			ui.Text(locales.NotifyFocusHint).Style(mutedStyle)
			ui.Row().Style(s.MinHeight(30), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Button(locales.TestNotification).Style(textButtonStyle).OnClick(a.testNotification)
			})
		})
	})
}

func unitNotifyRow[T ~int | ~float64](label, field string, on *ui.Signal[bool], value *ui.Signal[T], unit func() string, parse func(string) (T, bool), format func(T) string) {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		ui.Text(field).Style(mutedStyle, s.NoWrap(true))
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			stepperField(field, value, parse, format)
			ui.Text(unit()).Style(mutedStyle, s.NoWrap(true))
		})
		squareSwitch(on).Label(label)
	})
}

func percentNotifyRow(label, field string, on *ui.Signal[bool], value *ui.Signal[float64]) {
	unitNotifyRow(label, field, on, value, func() string { return "%" }, parsePercent, func(v float64) string { return strconv.Itoa(int(v)) })
}

func tilesNotifyRow(label, field string, on *ui.Signal[bool], value *ui.Signal[int]) {
	unitNotifyRow(label, field, on, value, locales.TilesUnit, parseTravelMinDistance, strconv.Itoa)
}

func secondsNotifyRow(label, field string, on *ui.Signal[bool], value *ui.Signal[int]) {
	unitNotifyRow(label, field, on, value, locales.SecondsUnit, parseIdleSeconds, strconv.Itoa)
}

// stepperField is a numeric input bound to value. parse validates and clamps
// typed text; format renders the value. Arrow keys step by one and invalid
// text reverts on commit.
func stepperField[T ~int | ~float64](label string, value *ui.Signal[T], parse func(string) (T, bool), format func(T) string) ui.Element {
	text := ui.NewSignal(format(value.Peek()))
	commit := func() {
		v, ok := parse(text.Peek())
		if !ok {
			v = value.Peek()
		}
		value.Set(v)
		text.Set(format(v))
	}
	step := func(delta int) {
		v, ok := parse(format(value.Peek() + T(delta)))
		if !ok {
			return
		}
		value.Set(v)
		text.Set(format(v))
	}
	return ui.TextInput(text).
		OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyUp:
				step(1)
			case ui.KeyDown:
				step(-1)
			default:
				return false
			}
			return true
		}).
		OnSubmit(commit).
		OnChange(func() {
			if v, ok := parse(text.Peek()); ok {
				value.Set(v)
			}
		}).
		Label(label).
		Style(s.Width(48), s.MinWidth(0), s.Padding(6, 8), s.Radius(0)).
		OnFocusLeave(commit)
}

func cooldownNotifyRow(label string, value *ui.Signal[int]) {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			stepperField(label, value, parseNotifyCooldownSeconds, strconv.Itoa)
			ui.Text(locales.SecondsUnit()).Style(mutedStyle, s.NoWrap(true))
		})
	})
}

func (a *App) appearanceTab() {
	languages := append([]string{""}, mygo.App.Languages()...)
	settingsScroll(func() {
		settingsGroup(locales.OverlaySection(), func() {
			ui.Row().Style(settingRowStyle).Children(func() {
				ui.Text(locales.OpacityLabel).Style(s.Grow(1))
				ui.Row().Style(s.Width(settingsControlWidth), s.Gap(8), s.Align(s.Center)).Children(func() {
					squareSlider(a.opacity, 0.35, 1).Label(locales.OpacityLabel()).Style(s.Grow(1))
					ui.Text(func() string {
						return fmt.Sprintf("%.0f%%", a.opacity.Get()*100)
					}).Style(monoStyle, s.Width(36), s.TextAlign(s.End), s.NoShrink(true))
				})
			})
			switchRow(locales.AlwaysOnTop, a.alwaysOnTop)
			switchRow(locales.ClickThrough, a.locked)
			switchRow(locales.ShowGameFocus, a.showGameFocus)
			ui.Row().Style(s.MinHeight(30), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Button(locales.ResetPositionAction).Style(textButtonStyle).OnClick(func() {
					if a.overlay != nil {
						p := defaultOverlayPosition()
						a.overlay.SetPosition(p.X, p.Y)
					}
				})
			})
		})

		settingsGroup(locales.NotifyHistorySection(), func() {
			ui.Row().Style(settingRowStyle).Children(func() {
				ui.Text(locales.NotifyHistoryOpacityLabel).Style(s.Grow(1))
				ui.Row().Style(s.Width(settingsControlWidth), s.Gap(8), s.Align(s.Center)).Children(func() {
					squareSlider(a.historyOpacity, 0.35, 1).Label(locales.NotifyHistoryOpacityLabel()).Style(s.Grow(1))
					ui.Text(func() string {
						return fmt.Sprintf("%.0f%%", a.historyOpacity.Get()*100)
					}).Style(monoStyle, s.Width(36), s.TextAlign(s.End), s.NoShrink(true))
				})
			})
			switchRow(locales.NotifyHistoryStackBottom, a.historyBottomUp)
			ui.Text(locales.NotifyHistoryStackHint()).Style(mutedStyle)
			switchRow(locales.NotifyHistoryOpenOnStart, a.historyOpenOnStart)
		})

		settingsGroup(locales.PlayerCardSection(), func() {
			ui.Text(locales.GlobalSettingsHint).Style(mutedStyle)
			switchRow(locales.ShowNotifyBadges, a.showNotifyBadges)
			switchRow(locales.ShowSatiation, a.showSatiation)
			switchRow(locales.ShowHealth, a.showHealth)
			switchRow(locales.ShowCurrentAction, a.showCurrent)
			switchRow(locales.ShowPassiveCrafts, a.showPassive)
			switchRow(locales.ShowPlaceables, a.showPlaceables)
			switchRow(locales.DetachedBottomUp, a.detachedBottomUp)
			ui.Text(locales.DetachedBottomUpHint()).Style(mutedStyle)
		})

		settingsGroup(locales.PanelSection(), func() {
			switchRow(locales.HideOffline, a.hideOffline)
			switchRow(locales.ShowRelayPing, a.showPing)
		})

		settingsGroup(locales.LanguageSection(), func() {
			ui.Row().Style(settingRowStyle).Children(func() {
				ui.Text(locales.LanguageLabel).Style(s.Grow(1))
				ui.SelectNamed(a.locale, languages, func(v string) string {
					if v == "" {
						return locales.SystemLanguage()
					}
					return i18n.Autonym(v)
				}).Label(locales.LanguageLabel()).Style(s.Width(settingsControlWidth), s.Radius(0))
			})
			ui.Row().Style(settingRowStyle).Children(func() {
				ui.Text(locales.GameDataLanguageLabel).Style(s.Grow(1))
				ui.SelectNamed(a.gameLocale, bitcraft.GameLocales, gameLocaleName).
					Label(locales.GameDataLanguageLabel()).
					Style(s.Width(settingsControlWidth), s.Radius(0))
			})
			ui.Text(locales.GameDataLanguageHint).Style(mutedStyle)
		})
	})
}

func (a *App) shortcutsTab(accounts *ui.Signal[[]settingsAccount]) {
	settingsScroll(func() {
		settingsGroup(locales.GlobalShortcutsSection(), func() {
			a.shortcutSettingRow(shortcutOverlayID, locales.ShortcutOverlay(), a.shortcutOverlay)
			a.shortcutSettingRow(shortcutSettingsID, locales.ShortcutSettings(), a.shortcutSettings)
			a.shortcutSettingRow(shortcutHistoryID, locales.ShortcutHistory(), a.shortcutHistory)
			a.shortcutSettingRow(shortcutLockID, locales.ShortcutLock(), a.shortcutLock)
			a.switchWindowShortcutSettingRow()
		})

		settingsGroup(locales.OverlayGestureSection(), func() {
			a.modifierSelectRow(locales.ShortcutUnlockAction(), a.unlockMods)
			a.cardGestureSettingRow(shortcutOverlayID+"-focus", locales.ShortcutCardFocusAction(), a.cardFocusClick)
			a.cardGestureSettingRow(shortcutOverlayID+"-detach", locales.ShortcutCardDetachAction(), a.cardDetachClick)
			ui.Text(func() string {
				if shortcutStringGet(a.unlockMods) == "" {
					return locales.OverlayGestureUnlockNoneHint()
				}
				return locales.OverlayGestureUnlockHint()
			}).Style(mutedStyle)
		})

		settingsGroup(locales.PlayerFocusSection(), func() {
			ui.Show(func() bool { return len(accounts.Get()) == 0 }, func() {
				ui.Text(locales.ShortcutPlayerFocusEmpty()).Style(mutedStyle)
			})
			ui.For(accounts, func(v settingsAccount) uint64 { return v.EntityID }, func(v settingsAccount) {
				a.playerShortcutSettingRow(v)
			})
		})

		ui.Show(func() bool { return !a.shortcutsAreDefault() }, func() {
			ui.Row().Style(s.MinHeight(30), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Button(locales.ResetShortcutsAction()).Style(textButtonStyle).OnClick(a.resetShortcuts)
			})
		})
	})
}

func (a *App) cardGestureSettingRow(id, label string, sig *ui.Signal[string]) {
	mods := func() ui.Modifiers { return shortcutModifiers(shortcutStringGet(a.unlockMods)) }
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		squareCardGestureRecorder(sig, mods, label, locales.ShortcutGesturePlaceholder(),
			func(g cardGesture) error { return a.validateCardGesture(id, g) },
			func(stop func()) { a.beginShortcutRecording(id, stop) },
			func() { a.endShortcutRecording(id) },
			func() {
				a.applyHotkeys()
				a.persistPrefsSoon()
			},
		).Style(s.Width(settingsControlWidth), s.NoShrink(true))
	})
}

func (a *App) switchWindowShortcutSettingRow() {
	label := locales.ShortcutWindowSwitch()
	ui.Row().Style(settingRowStyle).Children(func() {
		help := ui.Row().Style(s.Grow(1), s.Gap(4), s.Align(s.Center))
		help.Children(func() {
			ui.Text(label).Style(s.NoWrap(true))
			ui.Icon(iconInfo).Style(s.Width(11), s.Height(11), s.TextColor(cFaint))
		})
		switchWindowHelp(help)
		squareSwitchWindowShortcutRecorder(a.switchWindowShortcut, label, locales.ShortcutRecordPlaceholder(),
			a.validateSwitchWindowShortcut,
			func(stop func()) { a.beginShortcutRecording(switchWindowID, stop) },
			func() { a.endShortcutRecording(switchWindowID) },
			func() {
				a.applyHotkeys()
				a.persistPrefsSoon()
			},
		).Style(s.Width(settingsControlWidth), s.NoShrink(true))
	})
}

func (a *App) playerShortcutSettingRow(v settingsAccount) {
	sig := a.playerShortcutSignal(v.EntityID)
	if sig == nil {
		return
	}
	label := locales.ShortcutPlayerFocusRow(v.Username)
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		squareShortcutRecorder(sig, label, locales.ShortcutRecordPlaceholder(),
			func(k ui.KeyShortcut) error { return a.validatePlayerShortcut(v.EntityID, k) },
			func(stop func()) { a.beginShortcutRecording(playerErrorID(v.EntityID), stop) },
			func() { a.endShortcutRecording(playerErrorID(v.EntityID)) },
			func() {
				a.applyHotkeys()
				a.persistPrefsSoon()
			},
		).Style(s.Width(settingsControlWidth), s.NoShrink(true))
	})
	errID := playerErrorID(v.EntityID)
	a.hotkeyErrorSignal(errID)
	ui.Show(func() bool { return a.hotkeyErrorText(errID) != "" }, func() {
		ui.Row().Style(s.MinHeight(18), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			ui.Text(func() string { return a.hotkeyErrorText(errID) }).
				Style(s.Width(settingsControlWidth), s.FontSize(11), s.TextColor(cDanger))
		})
	})
}

func (a *App) modifierSelectRow(label string, sig *ui.Signal[string]) {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		if sig == nil {
			return
		}
		squareSelect(sig, func() []string {
			opts := make([]string, 0, len(modifierComboOptions))
			for _, v := range modifierComboOptions {
				if a.unlockModsAllowed(v) {
					opts = append(opts, v)
				}
			}
			return opts
		}, func(v string) string {
			if v == "" {
				return locales.ModifierNone()
			}
			return v
		}, label).Style(s.Width(settingsControlWidth), s.NoShrink(true))
	})
}

func (a *App) shortcutSettingRow(id, label string, sig *ui.Signal[ui.KeyShortcut]) {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		squareShortcutRecorder(sig, label, locales.ShortcutRecordPlaceholder(),
			func(k ui.KeyShortcut) error { return a.validateShortcut(id, k) },
			func(stop func()) { a.beginShortcutRecording(id, stop) },
			func() { a.endShortcutRecording(id) },
			nil,
		).Style(s.Width(settingsControlWidth), s.NoShrink(true))
	})
	if a.hotkeyErrors != nil {
		ui.Show(func() bool { return a.hotkeyErrorText(id) != "" }, func() {
			ui.Row().Style(s.MinHeight(18), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Text(func() string { return a.hotkeyErrorText(id) }).
					Style(s.Width(settingsControlWidth), s.FontSize(11), s.TextColor(cDanger))
			})
		})
	}
}

func (a *App) infoTab() {
	settingsScroll(func() {
		settingsGroup(locales.ConnectionSection(), func() {
			statusRow(locales.RelayLabel, func() string { return relayStatusText(a.relayStateGet()) })
			statusRow(locales.GameDataLabel, func() string {
				switch bitcraft.StaticState(a.staticStateGet()) {
				case bitcraft.StaticReady:
					return locales.GameDataReady()
				case bitcraft.StaticFailed:
					return locales.GameDataUnavailable()
				default:
					return locales.GameDataLoading()
				}
			})
		})

		ui.Column().Style(groupStyle, s.BorderColor(cAccent)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconExperiment).Style(s.Width(14), s.Height(14), s.TextColor(cAccent))
				ui.Text(locales.SteamLinkSection()).Style(settingsGroupTitleStyle)
			})
			statusRow(locales.SteamHookStateLabel, func() string { return steamHookStateText(a.steamHookState.Get()) })
			ui.Text(locales.SteamLinkHint()).Style(mutedStyle)
			ui.Row().Style(s.MinHeight(30), s.Gap(6), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Button(locales.SteamHookAddAction()).Style(textButtonStyle).OnClick(func() {
					a.setSteamAutoLaunch(true)
				})
				ui.Button(locales.SteamHookRemoveAction()).Style(textButtonStyle).OnClick(func() {
					a.setSteamAutoLaunch(false)
				})
			})
			msg := a.steamHookMsg
			ui.Show(func() bool { return msg.Get() != "" }, func() {
				ui.Text(func() string { return msg.Get() }).Style(mutedStyle)
			})
		})

		settingsGroup(locales.AboutSection(), func() {
			statusRow(locales.VersionLabel, func() string { return "v" + appVersion })
			ui.Row().Style(s.MinHeight(30), s.Gap(6), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CheckUpdatesAction).Style(textButtonStyle).OnClick(updater.CheckForUpdates)
				ui.Button(locales.LicensesAction).Style(textButtonStyle).OnClick(a.openLicenses)
			})
		})

		ui.Text(locales.Disclaimer).Style(faintStyle)
	})
}

func buffCategoryLabel(cat bitcraft.BuffCategory) func() string {
	switch cat {
	case bitcraft.BuffCategoryFood:
		return locales.NotifyBuffFood
	case bitcraft.BuffCategoryPotion:
		return locales.NotifyBuffPotion
	case bitcraft.BuffCategoryElixir:
		return locales.NotifyBuffElixir
	case bitcraft.BuffCategoryWork:
		return locales.NotifyBuffWork
	case bitcraft.BuffCategoryCombat:
		return locales.NotifyBuffCombat
	case bitcraft.BuffCategoryDebuff:
		return locales.NotifyBuffDebuff
	default:
		return locales.NotifyBuffOther
	}
}

func switchRow(label func() string, signal *ui.Signal[bool]) {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		squareSwitch(signal).Label(label())
	})
}

func statusRow(label, value func() string) {
	ui.Row().Style(s.MinHeight(30), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.TextColor(cMuted), s.Grow(1))
		ui.Text(value).Style(monoStyle)
	})
}

func relayStatusText(state bitcraft.RelayState) string {
	switch state {
	case bitcraft.StateLive:
		return locales.RelayConnected()
	case bitcraft.StateReconnecting:
		return locales.RelayConnecting()
	default:
		return locales.RelayDisconnected()
	}
}

func gameLocaleName(code string) string {
	if n := i18n.Autonym(bitcraft.GameLocaleTag(code)); n != "" {
		return n
	}
	return code
}
