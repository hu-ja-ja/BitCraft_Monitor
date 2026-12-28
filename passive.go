package main

import (
	"sort"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const (
	passivePreviewCount        = 2
	passiveWindowWidth         = 420
	passiveWindowDefaultHeight = 300
	passiveWindowMinHeight     = 180
	passiveWindowMaxHeight     = 600
)

type passiveCityGroup struct {
	id    uint64
	name  string
	items []bitcraft.PassiveCraft
}

// mergePassiveCrafts keeps the card's one-row-per-item view while the list
// window shows backend rows split by status.
func mergePassiveCrafts(crafts []bitcraft.PassiveCraft) []bitcraft.PassiveCraft {
	type mergeKey struct {
		cityID   uint64
		recipeID int
	}
	var out []bitcraft.PassiveCraft
	index := map[mergeKey]int{}
	for _, c := range crafts {
		key := mergeKey{c.CityID, c.RecipeID}
		if i, ok := index[key]; ok {
			out[i].Count += c.Count
			if c.Remaining > out[i].Remaining {
				count := out[i].Count
				c.Count = count
				out[i] = c
			}
			continue
		}
		index[key] = len(out)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := passiveCityRank(a), passiveCityRank(b); ra != rb {
			return ra < rb
		}
		if a.City != b.City {
			return a.City < b.City
		}
		if a.CityID != b.CityID {
			return a.CityID < b.CityID
		}
		if a.Status != b.Status {
			return a.Status < b.Status
		}
		if a.Status == bitcraft.PassiveProcessing && !a.ETA.Equal(b.ETA) {
			return a.ETA.Before(b.ETA)
		}
		return a.Name < b.Name
	})
	return out
}

func passiveCityRank(c bitcraft.PassiveCraft) int {
	if c.CityID == 0 {
		return 2
	}
	if c.City == "" {
		return 1
	}
	return 0
}

func groupPassiveCrafts(crafts []bitcraft.PassiveCraft) []passiveCityGroup {
	var out []passiveCityGroup
	index := map[uint64]int{}
	for _, c := range crafts {
		if i, ok := index[c.CityID]; ok {
			out[i].items = append(out[i].items, c)
			continue
		}
		index[c.CityID] = len(out)
		out = append(out, passiveCityGroup{id: c.CityID, name: c.City, items: []bitcraft.PassiveCraft{c}})
	}
	return out
}

func passiveCityText(id uint64, name string, region int) string {
	if name == "" {
		if id != 0 {
			name = locales.CityFallback(strconv.FormatUint(id, 10))
		} else {
			name = locales.CityOutside()
		}
	}
	if region > 0 {
		return locales.CityRegionLabel(name, strconv.Itoa(region))
	}
	return name
}

func passiveCityName(g passiveCityGroup) string {
	if len(g.items) == 0 {
		return passiveCityText(g.id, g.name, 0)
	}
	return passiveCityText(g.id, g.name, g.items[0].Region)
}

func passiveCityHeading(name string) {
	ui.Text(name).Style(
		s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(cAccent), s.SingleLine(true),
	)
}

func (a *App) passiveSection(v bitcraft.AccountView) {
	a.passiveSectionLive(v, func() bitcraft.AccountView { return v })
}

func (a *App) passiveSectionLive(v bitcraft.AccountView, live func() bitcraft.AccountView) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(locales.PassiveLabel).Style(labelStyle)
		ui.Spacer()
		btn := ui.Button(locales.PassiveListOpen()).Style(passiveListButtonStyle).OnClick(func() {
			a.openPassiveWindow(v.EntityID)
		})
		a.rememberCardPassiveButton(v.EntityID, btn)
	})
	// Preview order and count stay tied to the built structure; values in each
	// row follow the live merged winner.
	preview := mergePassiveCrafts(v.Passive)
	for i, c := range preview {
		if i >= passivePreviewCount {
			break
		}
		c := c
		passiveCraftLive(c, true, func() bitcraft.PassiveCraft {
			return passiveWinner(live().Passive, c.CityID, c.RecipeID, c)
		})
	}
	if len(preview) > passivePreviewCount {
		ui.Text(locales.MoreItems(len(preview) - passivePreviewCount)).Style(faintStyle)
	}
}

// passiveWinner picks the craft mergePassiveCrafts keeps for a recipe in a
// city: the first of the longest running ones.
func passiveWinner(crafts []bitcraft.PassiveCraft, cityID uint64, recipeID int, fallback bitcraft.PassiveCraft) bitcraft.PassiveCraft {
	best := fallback
	found := false
	for _, c := range crafts {
		if c.CityID != cityID || c.RecipeID != recipeID {
			continue
		}
		if !found || c.Remaining > best.Remaining {
			best = c
			found = true
		}
	}
	return best
}

type passiveWindowHandle interface {
	Show()
	Focus()
	Close()
	Bounds() mygo.Rectangle
	SetSize(width, height int)
	SetTitle(title string)
	SetInputRegion(regions []mygo.Rectangle)
	SetAlwaysOnTop(v bool)
	OnClosed(fn func()) func()
}

type passiveWindowState struct {
	win    passiveWindowHandle
	height int
	slot   int
}

func (a *App) makePassiveWindow(opts mygo.WindowOptions) passiveWindowHandle {
	if a.passiveWindowFactory != nil {
		return a.passiveWindowFactory(opts)
	}
	return mygo.NewWindow(opts)
}

func clampPassiveWindowHeight(h int) int {
	return min(max(h, passiveWindowMinHeight), passiveWindowMaxHeight)
}

func passiveWindowStateKey(id uint64) string {
	return "passive-crafts-" + strconv.FormatUint(id, 10)
}

func (a *App) passiveScreenWorkArea() mygo.Rectangle {
	return workArea(a.passiveWorkAreaFn)
}

func (a *App) nextPassiveSlot() int {
	return nextWindowSlot(a.passiveWins, func(st *passiveWindowState) int { return st.slot })
}

func (a *App) passiveWindowAccount(id uint64) (bitcraft.AccountView, bool) {
	return windowAccount(a.accounts, id)
}

func (a *App) passiveWindowCrafts(id uint64) []bitcraft.PassiveCraft {
	v, ok := a.passiveWindowAccount(id)
	if !ok {
		return nil
	}
	return v.Passive
}

// openPassiveWindow shows the account's list, making an already open window
// for that account first instead of creating a second one.
func (a *App) openPassiveWindow(accountID uint64) {
	v, ok := a.passiveWindowAccount(accountID)
	if !ok {
		return
	}
	if a.passiveWins == nil {
		a.passiveWins = map[uint64]*passiveWindowState{}
	}
	if st := a.passiveWins[accountID]; st != nil {
		st.win.Show()
		st.win.Focus()
		return
	}
	slot := a.nextPassiveSlot()
	opts := mygo.WindowOptions{
		Title:           locales.PassiveWindowTitle(v.Username),
		Width:           passiveWindowWidth,
		Height:          passiveWindowDefaultHeight,
		Frameless:       true,
		Transparent:     true,
		AlwaysOnTop:     a.alwaysOnTop.Peek(),
		SkipTaskbar:     true,
		DisableResize:   true,
		DisableShadow:   true,
		StateKey:        passiveWindowStateKey(accountID),
		BackgroundColor: "#00000000",
		Content:         ui.View(func() { a.passiveWindowView(accountID) }),
	}
	if slot > 0 {
		p := cascadePosition(slot, a.passiveScreenWorkArea(), passiveWindowWidth, passiveWindowDefaultHeight)
		opts.Position = &p
	}
	win := a.makePassiveWindow(opts)
	st := &passiveWindowState{win: win, slot: slot}
	a.passiveWins[accountID] = st
	st.height = clampPassiveWindowHeight(win.Bounds().Height)
	win.SetSize(passiveWindowWidth, st.height)
	win.OnClosed(func() {
		if a.passiveWins[accountID] == st {
			delete(a.passiveWins, accountID)
		}
	})
	win.Show()
	win.Focus()
	a.applyPassiveWindowLock(st, a.effectiveLockedPeek())
}

func (a *App) closePassiveWindow(accountID uint64) {
	if st := a.passiveWins[accountID]; st != nil {
		delete(a.passiveWins, accountID)
		st.win.Close()
	}
}

func (a *App) closeHiddenPassiveWindows() {
	var closeIDs []uint64
	for id := range a.passiveWins {
		if !a.accountDisplayPeek(id).Passive {
			closeIDs = append(closeIDs, id)
		}
	}
	for _, id := range closeIDs {
		a.closePassiveWindow(id)
	}
}

func (a *App) resizePassiveWindow(accountID uint64, height int) {
	st := a.passiveWins[accountID]
	if st == nil {
		return
	}
	height = clampPassiveWindowHeight(height)
	if height == st.height {
		return
	}
	st.height = height
	st.win.SetSize(passiveWindowWidth, height)
}

func (a *App) applyPassiveWindowLock(st *passiveWindowState, locked bool) {
	if st == nil {
		return
	}
	applyWindowLock(st.win.SetInputRegion, passiveWindowWidth, locked)
}

func (a *App) applyPassiveWindowsLock(locked bool) {
	for _, st := range a.passiveWins {
		a.applyPassiveWindowLock(st, locked)
	}
}

func (a *App) setPassiveWindowsAlwaysOnTop(onTop bool) {
	for _, st := range a.passiveWins {
		st.win.SetAlwaysOnTop(onTop)
	}
}

func (a *App) updatePassiveWindowTitles() {
	for id, st := range a.passiveWins {
		if v, ok := a.passiveWindowAccount(id); ok {
			st.win.SetTitle(locales.PassiveWindowTitle(v.Username))
		}
	}
}

func (a *App) passiveWindowView(accountID uint64) {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(s.Transparent))
	root := ui.Column().Style(rootStyle)
	root.Focusable().FocusRing(false)
	root.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && !a.effectiveLockedPeek() {
			a.closePassiveWindow(accountID)
		}
	})
	root.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).DragWindow().Children(func() {
			a.passiveWindowHeader(accountID)
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(8)).Children(func() {
				card := ui.Column().Style(s.Dynamic(func() s.Attr {
					return s.Of(cardStyle, s.Background(cardBG(a.historyOpacity.Get())))
				}), s.Grow(1))
				card.Children(func() {
					ui.Show(func() bool { return len(a.passiveWindowCrafts(accountID)) == 0 }, func() {
						ui.Column().Style(
							s.Grow(1), s.Padding(18), s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Text(locales.PassiveEmpty()).Style(s.FontSize(13), s.FontWeight(s.Bold))
						})
					})
					ui.Show(func() bool { return len(a.passiveWindowCrafts(accountID)) > 0 }, func() {
						a.passiveWindowList(accountID)
					})
					ui.Show(func() bool { return !a.uiLocked() }, func() {
						windowResizeKnob(
							func() (int, bool) {
								st := a.passiveWins[accountID]
								if st == nil {
									return 0, false
								}
								return st.height, true
							},
							func(height int) { a.resizePassiveWindow(accountID, height) },
						)
					})
				})
			})
		})
	})
}

func (a *App) passiveWindowHeader(accountID uint64) {
	a.locale.Get()
	header := ui.Row().Style(s.Dynamic(func() s.Attr {
		return s.Of(headerStyle, s.Background(headerBG(a.historyOpacity.Get())))
	}))
	header.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(9), s.Height(18), s.Background(cAccent))
			ui.Text(locales.PassiveTitle()).Style(
				s.FontSize(11), s.FontWeight(s.Bold), s.LetterSpacing(1.0),
				s.TextColor(cText), s.SingleLine(true),
			)
			ui.Text(func() string {
				v, _ := a.passiveWindowAccount(accountID)
				return v.Username
			}).Style(
				s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(cAccent), s.SingleLine(true),
			)
			ui.Text(func() string {
				v, _ := a.passiveWindowAccount(accountID)
				return locales.PassiveCount(len(v.Passive))
			}).Style(
				s.Font(fontMono), s.FontSize(9), s.TextColor(cMuted), s.NoWrap(true),
			)
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return a.uiLocked() }, func() {
				iconButton(iconLock, locales.TooltipUnlock(), a.toggleLock)
			})
			ui.Show(func() bool { return !a.uiLocked() }, func() {
				a.lockToggleButton()
				iconButton(iconClose, locales.NotifyHistoryClose(), func() {
					a.closePassiveWindow(accountID)
				})
			})
		})
	})
}

func (a *App) passiveWindowList(accountID uint64) {
	scroll := ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill))
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4), s.Gap(4)).Children(func() {
			ui.For(
				func() []passiveCityGroup {
					return groupPassiveCrafts(a.passiveWindowCrafts(accountID))
				},
				func(g passiveCityGroup) uint64 { return g.id },
				func(g passiveCityGroup) {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(4, 8, 6, 8)).Children(func() {
						ui.Row().Style(
							s.Width(s.Fill), s.Padding(0, 0, 4, 0),
							s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
						).Children(func() {
							passiveCityHeading(passiveCityName(g))
						})
						for _, c := range g.items {
							passiveCraft(c, false)
						}
					})
				},
			)
		})
	})
}
