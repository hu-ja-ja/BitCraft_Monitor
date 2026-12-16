package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// squareSwitch is a switch in the panel's square style, with the built-in
// switch's click, keyboard and accessibility behavior. The theme's focus
// ring draws around it.
func squareSwitch(on *ui.Signal[bool]) ui.Element {
	el := ui.SwitchBase(on).Style(
		s.Width(36), s.Height(20), s.NoShrink(true), s.Radius(0),
		s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.85)),
	)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, cBorder, 0)
		track, knob := cTrack, cMuted
		if on.Peek() {
			track, knob = cAccentDim, cAccent
		}
		p.Fill(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, track, 0)
		k := r.H - 6
		x := r.X + 3
		if on.Peek() {
			x = r.X + r.W - k - 3
		}
		p.Fill(ui.Rect{X: x, Y: r.Y + 3, W: k, H: k}, knob, 0)
	})
	ui.Effect(func() {
		on.Get()
		el.Repaint()
	})
	return el
}

// squareSlider is a slider in the panel's square style, with the built-in
// slider's drag, click, keyboard and accessibility behavior. Its padding
// leaves half the knob at each end, as SliderBase's pointer mapping
// expects, and the focus ring draws around the knob.
func squareSlider(value *ui.Signal[float64], lo, hi float64) ui.Element {
	const (
		knob float32 = 12
		pad  float32 = knob / 2
	)
	el := ui.SliderBase(value, lo, hi).
		Style(s.Height(18), s.Padding(0, pad), s.Cursor(s.CursorPointer)).
		FocusRing(false)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		t := float32((value.Peek() - lo) / (hi - lo))
		t = min(max(t, 0), 1)
		x := r.X + t*(r.W-knob)
		cy := r.Y + r.H/2
		p.Fill(ui.Rect{X: r.X + pad, Y: cy - 2, W: r.W - 2*pad, H: 4}, cTrack, 0)
		if w := x + knob/2 - r.X - pad; w > 0 {
			p.Fill(ui.Rect{X: r.X + pad, Y: cy - 2, W: w, H: 4}, cAccentDim, 0)
		}
		box := ui.Rect{X: x, Y: cy - knob/2, W: knob, H: knob}
		p.Fill(box, cText, 0)
		if el.FocusVisible() {
			p.FocusRing(box, 0)
		}
	})
	ui.Effect(func() {
		value.Get()
		el.FocusVisible()
		el.Repaint()
	})
	return el
}
