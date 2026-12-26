package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	fontUI   = "Segoe UI, Yu Gothic UI"
	fontMono = "Cascadia Mono, Consolas, monospace"

	// Overlay notice and footer sizes.
	noticePanelHeight = 112
	footerHeight      = 30

	// Gap between settings groups' children; the account drop line's
	// first/last fallback positions assume this gap above/below a card.
	accountsGroupGap = 10
)

var (
	cText      = s.Hex("#E8EEF5")
	cMuted     = s.Hex("#93A1B1")
	cFaint     = s.Hex("#5C6878")
	cAccent    = s.Hex("#F2B233")
	cSuccess   = s.Hex("#4AD69B")
	cDanger    = s.Hex("#FF6060")
	cInfo      = s.Hex("#6AB7F2")
	cPaused    = s.Hex("#8A8F95")
	cSatiation = s.Hex("#FFFFFF")
	cBorder    = s.Hex("#2C3744")
	cTrack     = s.Hex("#26313D")
	cDark      = s.Hex("#0B0F14")
	cPanel     = s.Hex("#111820")
	cHover     = s.Hex("#1B242F")
	cGroup     = s.Hex("#161B22")
	cCard      = s.Hex("#1C2129")
	cChip      = s.Hex("#252B34")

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
	overlayRootStyle = s.Of(
		s.Width(s.Fill),
		s.Font(fontUI), s.FontSize(12), s.TextColor(cText),
	)
	rootStyle = s.Of(
		overlayRootStyle, s.Height(s.Fill),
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
	passiveListButtonStyle = s.Of(
		s.Height(18), s.Padding(0, 6), s.Radius(0), s.FontSize(9),
		s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(cBorder),
		s.TextColor(cText),
		s.Hover(s.Background(cHover), s.BorderColor(cFaint)),
		s.Pressed(s.Background(cTrack)),
	)
	cardStyle = s.Of(
		s.Width(s.Fill), s.Padding(0),
		s.BorderWidth(1), s.BorderColor(cBorder),
	)
	// noticePanelStyle fills the overlay when no account card shows: the
	// empty state and the all-offline notice.
	noticePanelStyle = s.Of(
		cardStyle, s.MinHeight(noticePanelHeight), s.Padding(18), s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
	)
	footerPanelStyle = s.Of(
		cardStyle, s.Padding((footerHeight-18-2)/2, 8), s.Gap(6), s.Align(s.Center),
	)
	sectionStyle = s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(10),
		s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
	)
	groupStyle = s.Of(
		s.Width(s.Fill), s.Padding(16), s.Gap(accountsGroupGap),
		s.Background(cGroup), s.BorderWidth(1), s.BorderColor(cBorder),
	)
	groupTitleStyle = s.Of(
		s.FontSize(10), s.FontWeight(s.Bold), s.LetterSpacing(0.5),
		s.TextColor(cMuted), s.NoWrap(true),
	)
	settingsGroupTitleStyle = s.Of(
		s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(cText),
	)
	chipStyle = s.Of(
		s.Background(cChip), s.Padding(2, 4), s.NoWrap(true),
	)
	countBadgeStyle = s.Of(
		s.Background(cChip), s.Padding(2, 7), s.NoWrap(true),
	)
	searchButtonStyle = s.Of(
		s.Height(30), s.Padding(0, 18), s.Radius(0),
		s.Background(cAccent), s.BorderWidth(1), s.BorderColor(cAccent),
		s.TextColor(s.Hex("#14100A")), s.FontWeight(s.Bold),
		s.Hover(s.Background(s.Hex("#FFC74D")), s.BorderColor(s.Hex("#FFC74D"))),
		s.Pressed(s.Background(s.Hex("#DDA01F")), s.BorderColor(s.Hex("#DDA01F"))),
	)
	settingRowStyle  = s.Of(s.MinHeight(30), s.Gap(10), s.Align(s.Center))
	settingsTabStyle = s.Of(
		s.Height(s.Fill), s.Padding(0, 14), s.Radius(0),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(s.Transparent), s.TextColor(cMuted),
		s.Hover(s.TextColor(cText)),
		s.Checked(s.TextColor(cText), s.FontWeight(s.Bold)),
	)
	tooltipStyle = s.Of(
		s.Radius(0), s.Padding(6, 10), s.MaxWidth(320),
		s.Background(cPanel), s.TextColor(cText),
		s.BorderWidth(1), s.BorderColor(cBorder),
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
