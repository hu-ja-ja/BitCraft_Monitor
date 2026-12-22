package main

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// windowResizeKnob changes a window's height while dragged. height reports
// the current height and whether the window still exists; resize applies a
// requested height, which the caller clamps.
func windowResizeKnob(height func() (int, bool), resize func(int)) ui.Element {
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
			h, ok := height()
			if !ok {
				return
			}
			dragging = true
			grabY = ev.Window.Y
			grabHeight = h
		case ui.PointerMove:
			if dragging {
				delta := int(math.Round(float64(ev.Window.Y - grabY)))
				resize(grabHeight + delta)
			}
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})
	return knob
}
