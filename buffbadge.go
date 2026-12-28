package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

const (
	maxBuffBadges  = 4
	buffBadgeWidth = 32
)

func (a *App) buffBadges(owner uint64, buffs []bitcraft.ActiveBuff, live func() bitcraft.AccountView, parent *mygo.Window) {
	if len(buffs) == 0 {
		return
	}
	row := ui.Row().Style(s.Gap(0), s.Align(s.Center), s.NoShrink(true)).DragWindow()
	row.OnHover(func(in bool) {
		if in {
			a.buffHideSeq++
		} else {
			a.hideBuffTipSoon()
		}
	})
	row.OnPointerMove(func(x, _ float32) {
		a.hoverBuffTip(owner, live().Buffs, x, row.Bounds(), parent)
	})
	row.Children(func() {
		for i, b := range buffs {
			if i >= maxBuffBadges {
				break
			}
			idx := i
			a.buffBadge(b, func() time.Duration {
				current := live().Buffs
				if idx < len(current) && current[idx].ID == b.ID {
					return current[idx].Remaining
				}
				return b.Remaining
			})
		}
		if len(buffs) > maxBuffBadges {
			rest := make([]string, 0, len(buffs)-maxBuffBadges)
			for _, b := range buffs[maxBuffBadges:] {
				rest = append(rest, b.Name)
			}
			more := ui.Text(fmt.Sprintf("+%d", len(buffs)-maxBuffBadges)).Style(
				s.FontSize(8), s.TextColor(cFaint), s.NoWrap(true), s.Padding(0, 3),
			)
			more.Label(strings.Join(rest, "\n"))
		}
		// While the card gesture's modifiers are held, the press feeds the
		// gesture instead of dragging; hover still reaches the row around
		// this catcher.
		ui.Show(func() bool {
			return a.cardLayerHeldGet()
		}, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Insets(0)).
				Role(ui.RoleNone).OnClick(func() {})
		})
	})
}

func (a *App) hoverBuffTip(owner uint64, buffs []bitcraft.ActiveBuff, x float32, row ui.Rect, parent *mygo.Window) {
	shown := len(buffs)
	if shown > maxBuffBadges {
		shown = maxBuffBadges
	}
	if x < 0 {
		x = 0
	}
	if x >= float32(shown*buffBadgeWidth) {
		if len(buffs) <= maxBuffBadges {
			return
		}
		rest := buffs[maxBuffBadges:]
		names := make([]string, 0, len(rest))
		ids := make([]int, 0, len(rest))
		for _, b := range rest {
			names = append(names, b.Name)
			ids = append(ids, b.ID)
		}
		r := ui.Rect{X: row.X + float32(shown*buffBadgeWidth), Y: row.Y, W: buffBadgeWidth, H: row.H}
		a.armBuffTip(&buffTarget{owner: owner, ids: ids, name: strings.Join(names, "\n"), rect: r, parent: parent})
		return
	}
	idx := int(x / buffBadgeWidth)
	if idx >= shown {
		idx = shown - 1
	}
	b := buffs[idx]
	r := ui.Rect{X: row.X + float32(idx*buffBadgeWidth), Y: row.Y, W: buffBadgeWidth, H: row.H}
	a.armBuffTip(&buffTarget{
		owner: owner, ids: []int{b.ID}, name: b.Name, stats: b.Stats, rect: r, parent: parent,
	})
}

func (a *App) buffBadge(b bitcraft.ActiveBuff, remaining func() time.Duration) {
	col := ui.Column().Style(s.Width(buffBadgeWidth), s.Padding(0, 2), s.Align(s.Center), s.NoShrink(true))
	col.Label(b.Name)
	col.Children(func() {
		if b.Persistent {
			ui.Box().Style(s.Height(10))
		} else {
			ui.Text(func() string { return buffTime(remaining()) }).Style(
				s.Font(fontMono), s.FontSize(8), s.TextColor(cMuted), s.NoWrap(true),
			)
		}
		color := cText
		if !b.Beneficial {
			color = cDanger
		}
		ui.Icon(buffIcon(b.Icon)).Style(s.Width(14), s.Height(14), s.TextColor(color))
	})
}

func statValue(s bitcraft.ActiveBuffStat) string {
	v := s.Value
	if s.Percent {
		v *= 100
	}
	sign := ""
	if v > 0 {
		sign = "+"
	}
	text := strconv.FormatFloat(v, 'f', 2, 64)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(text, "0")
		text = strings.TrimRight(text, ".")
	}
	if text == "-0" {
		text = "0"
	}
	if s.Percent {
		text += "%"
	}
	return sign + text
}

const (
	tipPadY   = 4
	tipPadX   = 8
	tipGap    = 4
	tipRowGap = 12
	tipIndent = 8
	tipBorder = 2
)

// tooltipSize measures the same text the tooltip draws, so the flyout can be
// sized before it shows. An unmeasured first frame would draw the padding as
// a small empty box.
func tooltipSize(name string, stats []bitcraft.ActiveBuffStat) (int, int) {
	nameFont := ui.Font{Family: fontUI, Size: 10, Weight: 700}
	statFont := ui.Font{Family: fontUI, Size: 10, Weight: 400}
	nameLine := lineHeight(nameFont)
	statLine := lineHeight(statFont)
	if nameLine <= 0 {
		nameLine = statLine
	}
	if statLine <= 0 {
		statLine = 14
		nameLine = 14
	}

	nameLines := strings.Split(name, "\n")
	nameWidth := float32(0)
	for _, line := range nameLines {
		if w := textWidth(line, nameFont); w > nameWidth {
			nameWidth = w
		}
	}
	rowWidth := float32(0)
	for _, stat := range stats {
		w := textWidth(stat.Name, statFont) + tipRowGap + textWidth(statValue(stat), statFont)
		if w > rowWidth {
			rowWidth = w
		}
	}

	width := max(nameWidth, tipIndent+rowWidth) + 2*tipPadX + tipBorder + 2
	height := 2*tipPadY + tipBorder + float32(len(nameLines))*nameLine + 1
	if len(stats) > 0 {
		height += float32(len(stats)) * (tipGap + statLine)
	}
	width = min(max(width, 80), 360)
	height = max(height, 24)
	return int(math.Ceil(float64(width))), int(math.Ceil(float64(height)))
}

func lineHeight(f ui.Font) float32 {
	m := f.Metrics()
	return m.Ascent + m.Descent + m.LineGap
}

func textWidth(s string, f ui.Font) float32 {
	var width float32
	for _, g := range ui.Shape(s, f) {
		if x := g.X + g.Advance; x > width {
			width = x
		}
	}
	return width
}

func (a *App) buffTipView() {
	ui.Current().Root().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent))
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(tipPadY, tipPadX), s.Gap(tipGap),
		s.Font(fontUI), s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder), s.Radius(0),
	).Children(func() {
		ui.Text(func() string { return a.buffTip.Get().Name }).Style(
			s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(cText),
		)
		buffTipStatRows(func() []bitcraft.ActiveBuffStat { return a.buffTip.Get().Stats })
	})
}

// buffTipStatRows draws the effect lines shared by the overlay buff tooltip
// and the buff filter tooltip.
func buffTipStatRows(stats func() []bitcraft.ActiveBuffStat) {
	ui.For(stats,
		func(stat bitcraft.ActiveBuffStat) string { return stat.Name },
		func(stat bitcraft.ActiveBuffStat) {
			ui.Row().Style(s.Gap(tipRowGap), s.Align(s.Center), s.Padding(0, 0, 0, tipIndent)).Children(func() {
				ui.Text(stat.Name).Style(
					s.Grow(1), s.FontSize(10), s.TextColor(cMuted), s.SingleLine(true),
				)
				ui.Text(statValue(stat)).Style(
					s.NoWrap(true), s.FontSize(10), s.TextColor(cMuted),
				)
			})
		})
}

func buffTime(d time.Duration) string {
	if d <= 0 {
		return "0:00"
	}
	sec := int(d.Round(time.Second).Seconds())
	if sec >= 86400 {
		days := sec / 86400
		if hours := (sec % 86400) / 3600; hours > 0 {
			return fmt.Sprintf("%dd%dh", days, hours)
		}
		return fmt.Sprintf("%dd", days)
	}
	if sec >= 3600 {
		hours := sec / 3600
		if mins := (sec % 3600) / 60; mins > 0 {
			return fmt.Sprintf("%dh%dm", hours, mins)
		}
		return fmt.Sprintf("%dh", hours)
	}
	if sec >= 60 {
		return fmt.Sprintf("%d:%02d", sec/60, sec%60)
	}
	return fmt.Sprintf("0:%02d", sec)
}
