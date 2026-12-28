package main

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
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

// squareFieldStyle is the shared box of the square fields: selects and
// shortcut recorders.
var squareFieldStyle = s.Of(
	s.Grow(1), s.Height(s.Fill), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
	s.Padding(6, 28), s.Radius(0), s.Cursor(s.CursorPointer),
	s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
	s.Hover(s.BorderColor(cFaint)),
)

// squareField makes the shared box of the square shortcut recorders: the
// centered mono text, the recording/error colors and the square clear/cancel
// button. The caller wires its recording input and focus.
func squareField(label string, recording *ui.Signal[bool], refused *ui.Signal[string], empty func() bool, shown func() string, onCancel, onClear func()) ui.Element {
	field := ui.Box().Style(s.Dynamic(func() s.Attr {
		switch {
		case refused.Get() != "":
			return s.Of(squareFieldStyle, s.Background(s.RGBA(255, 96, 96, 0.10)), s.BorderColor(cDanger))
		case recording.Get():
			return s.Of(squareFieldStyle, s.Background(cAccentDim), s.BorderColor(cAccent))
		default:
			return squareFieldStyle
		}
	})).Focusable().Role(ui.RoleButton).Label(label)
	field.Children(func() {
		ui.Text(shown).Style(
			s.Font(fontMono), s.FontSize(11), s.SingleLine(true),
			s.TextColor(func() s.Color {
				switch {
				case refused.Get() != "":
					return cDanger
				case recording.Get():
					return cAccent
				case empty():
					return cMuted
				default:
					return cText
				}
			}),
		)
		ui.Show(func() bool { return recording.Get() || !empty() }, func() {
			btnLabel := func() string {
				if recording.Get() {
					return locales.CancelAction()
				}
				return locales.ShortcutClear()
			}
			btn := ui.Box().Style(
				s.Position(s.Absolute), s.Top(4), s.Right(4), s.Width(20), s.Height(20),
				s.Padding(0), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(cBorder),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(cHover), s.BorderColor(cFaint)),
				s.Pressed(s.Background(cTrack)),
			).Role(ui.RoleButton).Label(btnLabel).Tooltip(btnLabel).OnClick(func() {
				if recording.Peek() {
					onCancel()
					return
				}
				onClear()
			})
			btn.Children(func() {
				ui.Icon(iconClose).Style(s.Width(12), s.Height(12), s.TextColor(cMuted))
			})
		})
	})
	return field
}

// squareSelect is a drop-down in the panel's square style, matching the
// shortcut recorders: the same box and centered mono value, opening the
// panel's menu.
func squareSelect(value *ui.Signal[string], options []string, name func(string) string, label string) ui.Element {
	shown := func(v string) string {
		if name != nil {
			return name(v)
		}
		return v
	}
	sel := ui.SelectBase(value)
	sel.Trigger.Label(label).
		Value(func() string { return shown(value.Get()) }).
		Style(squareFieldStyle).
		Children(func() {
			ui.Text(func() string { return shown(value.Get()) }).Style(
				s.Font(fontMono), s.FontSize(11), s.SingleLine(true),
				s.TextColor(func() s.Color {
					if value.Peek() == "" {
						return cMuted
					}
					return cText
				}),
			)
		})
	sel.Popup(func(panel ui.Element) {
		panel.Style(s.Of(menuPanelStyle, s.Width(settingsControlWidth))).Children(func() {
			for _, o := range options {
				opt := o
				sel.Item(opt).Label(func() string { return shown(opt) }).Style(menuItemStyle).Children(func() {
					ui.Text(func() string {
						if value.Get() == opt {
							return "✓"
						}
						return ""
					}).Style(s.Width(12), s.NoShrink(true))
					ui.Text(func() string { return shown(opt) })
				})
			}
		})
	})
	return sel.Trigger
}

// squareShortcutRecorder records a shortcut in the panel's square style.
// Its clear/cancel button is a square close button of ours, not the built-in
// shortcut recorder's round one, which has no styling hook. onStart receives
// the stop function so the owner can end recording when its window loses the
// keyboard; onStop runs whenever recording ends.
func squareShortcutRecorder(value *ui.Signal[ui.KeyShortcut], label, placeholder string, validate func(ui.KeyShortcut) error, onStart func(stop func()), onStop func(), onChange func()) ui.Element {
	ctx := ui.Current()
	recording := ui.NewSignal(false)
	refused := ui.NewSignal("")
	var field ui.Element
	setValue := func(v ui.KeyShortcut) {
		if v == value.Peek() {
			return
		}
		value.Set(v)
		if onChange != nil {
			onChange()
		}
	}
	stop := func() {
		if !recording.Peek() {
			return
		}
		recording.Set(false)
		refused.Set("")
		if onStop != nil {
			onStop()
		}
	}
	start := func() {
		if recording.Peek() {
			return
		}
		recording.Set(true)
		refused.Set("")
		if onStart != nil {
			onStart(stop)
		}
		if field.Valid() {
			field.Focus()
		}
		ctx.Announce(locales.ShortcutRecordPrompt())
	}
	shown := func() string {
		if recording.Get() {
			if msg := refused.Get(); msg != "" {
				return msg
			}
			if mods := ctx.Modifiers(); mods != 0 {
				return strings.TrimSuffix(ui.ShortcutText(mods, ui.KeyA), "A")
			}
			return locales.ShortcutRecordPrompt()
		}
		if v := value.Get(); !v.IsZero() {
			return v.String()
		}
		return placeholder
	}
	key := func(k ui.KeyEvent) bool {
		if !recording.Peek() {
			return false
		}
		switch {
		case k.Key == ui.KeyUnknown:
			return true
		case k.Key == ui.KeyTab && k.Mods&^ui.Shift == 0:
			return false
		case k.Key == ui.KeyEscape && k.Mods == 0:
			stop()
			return true
		case (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) && k.Mods == 0:
			setValue(ui.KeyShortcut{})
			stop()
			return true
		}
		s := ui.KeyShortcut{Mods: k.Mods & (ui.Super | ui.Ctrl | ui.Alt | ui.Shift), Key: k.Key}
		if !recordableShortcut(s) {
			return true
		}
		if s != value.Peek() {
			if validate != nil {
				if err := validate(s); err != nil {
					refused.Set(err.Error())
					ctx.Announce(err.Error())
					return true
				}
			}
			setValue(s)
		}
		stop()
		ctx.Announce(s.String())
		return true
	}

	field = squareField(label, recording, refused,
		func() bool { return value.Get().IsZero() },
		shown,
		stop,
		func() { setValue(ui.KeyShortcut{}) },
	).
		Value(func() string {
			if recording.Get() {
				return shown()
			}
			return value.Get().String()
		}).
		OnClick(start).
		OnFocus(func(in bool) {
			if !in {
				stop()
			}
		}).
		OnKey(key)
	ui.OnCleanup(stop)
	return field
}

// squareSwitchWindowShortcutRecorder records the window-switch input: a
// keyboard shortcut or a mouse button, with or without modifiers. Bare left,
// right, and middle buttons are refused; the side buttons need none.
func squareSwitchWindowShortcutRecorder(value *ui.Signal[string], label, placeholder string, validate func(string) error, onStart func(stop func()), onStop func(), onChange func()) ui.Element {
	ctx := ui.Current()
	recording := ui.NewSignal(false)
	refused := ui.NewSignal("")
	var field ui.Element
	ignoreNextClick := false
	setValue := func(v string) {
		if v == value.Peek() {
			return
		}
		value.Set(v)
		if onChange != nil {
			onChange()
		}
	}
	stop := func() {
		if !recording.Peek() {
			return
		}
		recording.Set(false)
		refused.Set("")
		if onStop != nil {
			onStop()
		}
	}
	start := func() {
		if recording.Peek() {
			return
		}
		recording.Set(true)
		refused.Set("")
		if onStart != nil {
			onStart(stop)
		}
		if field.Valid() {
			field.Focus()
		}
		ctx.Announce(locales.ShortcutWindowSwitchPrompt())
	}
	shown := func() string {
		if recording.Get() {
			if msg := refused.Get(); msg != "" {
				return msg
			}
			return locales.ShortcutWindowSwitchPrompt()
		}
		if value.Get() != "" {
			return displaySwitchWindowShortcut(value.Get())
		}
		return placeholder
	}
	record := func(raw string) {
		if validate != nil {
			if err := validate(raw); err != nil {
				refused.Set(err.Error())
				ctx.Announce(err.Error())
				return
			}
		}
		setValue(raw)
		stop()
		ctx.Announce(displaySwitchWindowShortcut(raw))
	}
	field = squareField(label, recording, refused,
		func() bool { return value.Get() == "" },
		shown,
		stop,
		func() { setValue("") },
	).
		Value(func() string {
			if recording.Get() {
				return shown()
			}
			return displaySwitchWindowShortcut(value.Get())
		}).
		OnClick(func() {
			if ignoreNextClick {
				ignoreNextClick = false
				return
			}
			start()
		}).
		OnFocus(func(in bool) {
			if !in {
				stop()
			}
		}).
		OnKey(func(k ui.KeyEvent) bool {
			if !recording.Peek() {
				if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
					start()
					return true
				}
				return false
			}
			switch {
			case k.Key == ui.KeyUnknown:
				return true
			case k.Key == ui.KeyTab && k.Mods&^ui.Shift == 0:
				return false
			case k.Key == ui.KeyEscape && k.Mods == 0:
				stop()
				return true
			case (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) && k.Mods == 0:
				setValue("")
				stop()
				return true
			}
			key := ui.KeyShortcut{Mods: k.Mods & (ui.Super | ui.Ctrl | ui.Alt | ui.Shift), Key: k.Key}
			if key.Key == ui.KeyBack || key.Key == ui.KeyForward {
				record(switchWindowShortcutFromKey(key))
				return true
			}
			if !recordableShortcut(key) {
				return true
			}
			record(switchWindowShortcutFromKey(key))
			return true
		}).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerPress {
				return
			}
			if !recording.Peek() {
				if ev.Button == 0 {
					ignoreNextClick = true
					start()
				}
				return
			}
			if ev.Button < 0 || ev.Button > 2 {
				return
			}
			mods := ev.Mods & (ui.Super | ui.Ctrl | ui.Alt | ui.Shift)
			button := ev.Button + 1
			if !recordableSwitchWindowMouse(button, mods) {
				refused.Set(locales.MouseShortcutNeedsModifier())
				ctx.Announce(refused.Peek())
				return
			}
			record(formatSwitchWindowMouse(button, mods))
			if ev.Button == 0 {
				ignoreNextClick = true
			}
		})
	ui.OnCleanup(stop)
	return field
}

// squareMouseShortcutRecorder records a modifier plus left/middle mouse button
// gesture in the panel's square style. Click it to start, then hold the
// modifiers and click with the button to use.
func squareMouseShortcutRecorder(value *ui.Signal[string], label, placeholder string, validate func(mouseGesture) error, onStart func(stop func()), onStop func(), onChange func()) ui.Element {
	ctx := ui.Current()
	recording := ui.NewSignal(false)
	refused := ui.NewSignal("")
	var field ui.Element
	ignoreNextClick := false
	setValue := func(v string) {
		if v == value.Peek() {
			return
		}
		value.Set(v)
		if onChange != nil {
			onChange()
		}
	}
	stop := func() {
		if !recording.Peek() {
			return
		}
		recording.Set(false)
		refused.Set("")
		if onStop != nil {
			onStop()
		}
	}
	start := func() {
		if recording.Peek() {
			return
		}
		recording.Set(true)
		refused.Set("")
		if onStart != nil {
			onStart(stop)
		}
		if field.Valid() {
			field.Focus()
		}
		ctx.Announce(locales.ShortcutGesturePrompt())
	}
	shown := func() string {
		if recording.Get() {
			if msg := refused.Get(); msg != "" {
				return msg
			}
			return locales.ShortcutGesturePrompt()
		}
		if v := value.Get(); v != "" {
			return displayMouseGesture(v)
		}
		return placeholder
	}
	field = squareField(label, recording, refused,
		func() bool { return value.Get() == "" },
		shown,
		stop,
		func() { setValue("") },
	).
		Value(func() string {
			if recording.Get() {
				return shown()
			}
			return displayMouseGesture(value.Get())
		}).
		OnClick(func() {
			if ignoreNextClick {
				ignoreNextClick = false
				return
			}
			start()
		}).
		OnFocus(func(in bool) {
			if !in {
				stop()
			}
		}).
		OnKey(func(k ui.KeyEvent) bool {
			if !recording.Peek() {
				if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
					start()
					return true
				}
				return false
			}
			switch {
			case k.Key == ui.KeyTab && k.Mods&^ui.Shift == 0:
				return false
			case k.Key == ui.KeyEscape && k.Mods == 0:
				stop()
			case (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) && k.Mods == 0:
				setValue("")
				stop()
			}
			return true
		}).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerPress {
				return
			}
			if !recording.Peek() {
				if ev.Button == 0 {
					ignoreNextClick = true
					start()
				}
				return
			}
			if ev.Button != 0 && ev.Button != 2 {
				refused.Set(locales.MouseShortcutUnsupportedButton())
				ctx.Announce(refused.Peek())
				return
			}
			mods := ev.Mods & (ui.Ctrl | ui.Alt | ui.Shift)
			if mods == 0 {
				refused.Set(locales.MouseShortcutNeedsModifier())
				ctx.Announce(refused.Peek())
				return
			}
			g := mouseGesture{mods: mods, button: ev.Button}
			if validate != nil {
				if err := validate(g); err != nil {
					refused.Set(err.Error())
					ctx.Announce(err.Error())
					return
				}
			}
			raw := formatMouseGesture(g)
			setValue(raw)
			if ev.Button == 0 {
				ignoreNextClick = true
			}
			stop()
			ctx.Announce(displayMouseGesture(raw))
		})
	ui.OnCleanup(stop)
	return field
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
