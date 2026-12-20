package main

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const (
	historyWidth         = 420
	historyDefaultHeight = 380
	historyMinHeight     = 200
	historyMaxHeight     = 800
)

// historyRow is one rendered history entry. Texts are resolved when the
// row is built, so they follow the current language on every redraw.
type historyRow struct {
	id      uint64
	at      string
	account string
	message string
}

func clampHistoryHeight(h int) int {
	return min(max(h, historyMinHeight), historyMaxHeight)
}

// historyTimestamp shows only the time for today's entries and adds the
// date to anything from an earlier day. today is a local YYYY-MM-DD date.
func historyTimestamp(at time.Time, today string) string {
	if at.Format("2006-01-02") == today {
		return at.Format("15:04")
	}
	return at.Format("01/02 15:04")
}

// syncHistoryDay updates the day the history rows label themselves by, so
// midnight turns today's times into dated entries while the window is open.
func (a *App) syncHistoryDay() {
	if a.historyToday == nil {
		return
	}
	if day := time.Now().Format("2006-01-02"); day != a.historyToday.Peek() {
		a.historyToday.Set(day)
	}
}

// syncHistoryStatic publishes a changed game-data view, including the
// localized copy rebuilt asynchronously after a game data language switch.
func (a *App) syncHistoryStatic() {
	if a.historyStatic == nil {
		return
	}
	if st := a.staticData(); st != a.historyStatic.Peek() {
		a.historyStatic.Set(st)
	}
}

func (a *App) currentHistoryStatic() *bitcraft.Static {
	if a.historyStatic == nil {
		return a.staticData()
	}
	return a.historyStatic.Get()
}

// openNotifyHistory shows the dedicated history window, making it first if
// it is already open.
func (a *App) openNotifyHistory() {
	a.syncHistoryDay()
	a.syncHistoryStatic()
	if a.notifyHistoryWin != nil {
		a.notifyHistoryWin.Show()
		a.notifyHistoryWin.Focus()
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.NotifyHistoryWindowTitle(),
		Width:           historyWidth,
		Height:          historyDefaultHeight,
		Frameless:       true,
		Transparent:     true,
		AlwaysOnTop:     a.alwaysOnTop.Peek(),
		SkipTaskbar:     true,
		DisableResize:   true,
		DisableShadow:   true,
		StateKey:        "notify-history",
		BackgroundColor: "#00000000",
		Content:         ui.View(a.notifyHistoryView),
	})
	a.notifyHistoryWin = win
	// StateKey restores the last dragged height; keep the knob's limits.
	h := clampHistoryHeight(win.Bounds().Height)
	a.historyHeight = h
	win.SetSize(historyWidth, h)
	win.OnClosed(func() {
		if a.notifyHistoryWin == win {
			a.notifyHistoryWin = nil
		}
	})
	win.Show()
	win.Focus()
	a.applyHistoryLock(a.locked.Peek())
}

func (a *App) closeNotifyHistory() {
	if a.notifyHistoryWin != nil {
		a.notifyHistoryWin.Close()
	}
}

// resizeNotifyHistory sets the window's vertical size within the knob's
// bounds. Width stays fixed, and the window's top-left does not move.
func (a *App) resizeNotifyHistory(height int) {
	height = clampHistoryHeight(height)
	if height == a.historyHeight {
		return
	}
	a.historyHeight = height
	if a.notifyHistoryWin != nil {
		a.notifyHistoryWin.SetSize(historyWidth, height)
	}
}

// dropAccountHistory returns records without accountID's entries.
func dropAccountHistory(records []notifyRecord, accountID uint64) []notifyRecord {
	out := make([]notifyRecord, 0, len(records))
	for _, r := range records {
		if r.accountID != accountID {
			out = append(out, r)
		}
	}
	return out
}

// removeHistoryForAccount drops one account's records so deleting it cannot
// reveal entries that its settings hid.
func (a *App) removeHistoryForAccount(accountID uint64) {
	if a.notifyHistory == nil {
		return
	}
	records := a.notifyHistory.Peek()
	if kept := dropAccountHistory(records, accountID); len(kept) != len(records) {
		a.notifyHistory.Set(kept)
	}
}

// historyVisibleCount is the number of records the current account filters
// let through.
func (a *App) historyVisibleCount() int {
	records := a.notifyHistory.Get()
	n := 0
	for _, r := range records {
		if a.accountShowsHistory(r.accountID) {
			n++
		}
	}
	return n
}

// historyRows renders the visible records newest first in the current
// language.
func (a *App) historyRows() []historyRow {
	records := a.notifyHistory.Get()
	a.locale.Get()
	if len(records) == 0 {
		return nil
	}
	st := a.currentHistoryStatic()
	rows := make([]historyRow, 0, len(records))
	for _, r := range records {
		if !a.accountShowsHistory(r.accountID) {
			continue
		}
		account, message := r.notice.logParts(r.kind, st)
		rows = append(rows, historyRow{
			id:      r.id,
			at:      historyTimestamp(r.at, a.historyToday.Get()),
			account: account,
			message: message,
		})
	}
	if a.historyBottomUp.Get() {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	return rows
}

func (a *App) notifyHistoryView() {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(s.Transparent))
	root := ui.Column().Style(rootStyle)
	root.Focusable().FocusRing(false)
	root.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && !a.locked.Peek() {
			a.closeNotifyHistory()
		}
	})
	root.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).DragWindow().Children(func() {
			a.notifyHistoryHeader()
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(8)).Children(func() {
				log := ui.Column().Style(s.Dynamic(func() s.Attr {
					return s.Of(cardStyle, s.Background(cardBG(a.historyOpacity.Get())))
				}), s.Grow(1))
				log.Children(func() {
					ui.Show(func() bool { return a.historyVisibleCount() == 0 }, func() {
						ui.Column().Style(
							s.Grow(1), s.Padding(18), s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Text(locales.NotifyHistoryEmpty()).Style(s.FontSize(13), s.FontWeight(s.Bold))
							ui.Text(locales.NotifyHistoryEmptyHint()).Style(mutedStyle)
						})
					})
					ui.Show(func() bool { return a.historyVisibleCount() > 0 }, func() {
						ui.Show(func() bool { return a.historyBottomUp.Get() }, func() {
							a.notifyHistoryList(true)
						}, func() {
							a.notifyHistoryList(false)
						})
					})
					ui.Show(func() bool { return !a.locked.Get() }, a.notifyHistoryResizeKnob)
				})
			})
		})
	})
}

// notifyHistoryList shows the rows, either from the top or stacked up from
// the bottom and following the newest entry.
func (a *App) notifyHistoryList(bottomUp bool) {
	scroll := ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill))
	if bottomUp {
		scroll.FollowEnd().Style(s.Justify(s.End))
	}
	scroll.Children(func() {
		ui.For(
			func() []historyRow { return a.historyRows() },
			func(r historyRow) uint64 { return r.id },
			a.historyLogRow,
		)
	})
}

func (a *App) notifyHistoryHeader() {
	header := ui.Row().Style(s.Dynamic(func() s.Attr {
		return s.Of(headerStyle, s.Background(headerBG(a.historyOpacity.Get())))
	}))
	header.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(9), s.Height(18), s.Background(cAccent))
			ui.Text(locales.NotifyHistoryTitle()).Style(
				s.FontSize(11), s.FontWeight(s.Bold), s.LetterSpacing(1.0),
				s.TextColor(cText), s.SingleLine(true),
			)
			ui.Text(func() string {
				return locales.NotifyHistoryCount(a.historyVisibleCount())
			}).Style(s.Font(fontMono), s.FontSize(9), s.TextColor(cMuted), s.NoWrap(true))
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return a.locked.Get() }, func() {
				iconButton(iconLock, locales.TooltipUnlock(), a.toggleLock)
			})
			ui.Show(func() bool { return !a.locked.Get() }, func() {
				iconButton(iconUnlock, locales.TooltipLock(), a.toggleLock)
				iconButton(iconClose, locales.NotifyHistoryClose(), a.closeNotifyHistory)
			})
		})
	})
}

func (a *App) historyLogRow(row historyRow) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10)).Children(func() {
		ui.RichText(func() {
			ui.Text(row.at).Style(s.Font(fontMono), s.FontSize(9), s.TextColor(cMuted))
			ui.Text("  ")
			if row.account != "" {
				ui.Text(row.account).Style(
					s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(cAccent),
				)
				ui.Text(" · ").Style(s.TextColor(cFaint))
			}
			ui.Text(row.message).Style(s.FontSize(11), s.TextColor(cText))
		}).Style(s.Width(s.Fill))
	})
}

// notifyHistoryResizeKnob changes the card's height while dragged. It is
// shown only when unlocked, so the locked panel stays click-through.
func (a *App) notifyHistoryResizeKnob() {
	var dragging bool
	var grabY float32
	var grabHeight int
	knob := ui.Box().Style(
		s.Width(s.Fill), s.Height(18), s.Cursor(s.CursorResizeNS),
		s.Hover(s.Background(cHover)),
	).Label(locales.NotifyHistoryResize())
	knob.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		p.Fill(ui.Rect{X: cx - 9, Y: cy - 2.5, W: 18, H: 1.5}, cMuted, 0)
		p.Fill(ui.Rect{X: cx - 5, Y: cy + 1, W: 10, H: 1.5}, cFaint, 0)
	})
	knob.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			dragging = true
			grabY = ev.Window.Y
			grabHeight = a.historyHeight
		case ui.PointerMove:
			if dragging {
				delta := int(math.Round(float64(ev.Window.Y - grabY)))
				a.resizeNotifyHistory(grabHeight + delta)
			}
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})
}
