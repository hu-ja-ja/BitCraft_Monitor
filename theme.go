package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	fontUI   = "Segoe UI, Yu Gothic UI"
	fontMono = "Cascadia Mono, Consolas, monospace"
)

var (
	cText    = s.Hex("#E8EEF5")
	cMuted   = s.Hex("#93A1B1")
	cFaint   = s.Hex("#5C6878")
	cAccent  = s.Hex("#F2B233")
	cSuccess = s.Hex("#4AD69B")
	cDanger  = s.Hex("#FF6060")
	cInfo    = s.Hex("#6AB7F2")
	cBorder  = s.Hex("#2C3744")
	cTrack   = s.Hex("#26313D")
	cDark    = s.Hex("#0B0F14")
	cPanel   = s.Hex("#111820")
	cHover   = s.Hex("#1B242F")

	cAccentDim = s.RGBA(242, 178, 51, 0.22)
)

func cardBG(alpha float64) s.Color {
	return s.RGBA(17, 23, 31, float32(alpha))
}

func headerBG(alpha float64) s.Color {
	return s.RGBA(22, 29, 38, float32(alpha))
}

// appTheme is mygo's dark theme with tooltips in panel colors: Inverse
// fills tooltips, which DarkTheme leaves light.
func appTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Inverse = cPanel
	t.InverseText = cText
	return t
}

var (
	rootStyle = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Font(fontUI), s.FontSize(12), s.TextColor(cText),
	)
	monoStyle  = s.Of(s.Font(fontMono), s.FontSize(11), s.TextColor(cText))
	labelStyle = s.Of(
		s.FontSize(9), s.FontWeight(s.Bold), s.LetterSpacing(0.9),
		s.TextColor(cMuted), s.NoWrap(true),
	)
	mutedStyle = s.Of(s.FontSize(10), s.TextColor(cMuted))
	faintStyle = s.Of(s.FontSize(10), s.TextColor(cFaint))

	headerStyle = s.Of(
		s.Height(34), s.Padding(0, 8, 0, 8), s.Margin(0, 8, 0, 8), s.Gap(8),
		s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
	)
	iconButtonStyle = s.Of(
		s.Width(26), s.Height(24), s.Padding(0), s.Radius(0),
		s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(cBorder),
		s.Hover(s.Background(cHover), s.BorderColor(cFaint)),
		s.Pressed(s.Background(cTrack)),
	)
	textButtonStyle = s.Of(
		s.Height(26), s.Padding(0, 10), s.Radius(0),
		s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(cBorder),
		s.Hover(s.Background(cHover), s.BorderColor(cFaint)),
		s.Pressed(s.Background(cTrack)),
	)
	cardStyle = s.Of(
		s.Width(s.Fill), s.Padding(0),
		s.BorderWidth(1), s.BorderColor(cBorder),
	)
	sectionStyle = s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(10),
		s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
	)
	separatorStyle = s.Of(s.Width(s.Fill), s.Height(1), s.Background(cBorder))
	menuPanelStyle = s.Of(
		s.Width(184), s.Padding(4), s.Gap(1),
		s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
	)
	menuItemStyle = s.Of(
		s.Width(s.Fill), s.Height(26), s.Padding(0, 8), s.Justify(s.Start),
		s.Hover(s.Background(cHover)),
		s.Focused(s.Background(cHover)),
	)
)
