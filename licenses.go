package main

import (
	"embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

//go:embed licenses/*.txt
var licenseFS embed.FS

func licenseText(name string) string {
	b, err := licenseFS.ReadFile("licenses/" + name + ".txt")
	if err != nil {
		return ""
	}
	return string(b)
}

func (a *App) licensesView() {
	ui.Current().Root().Style(s.Background(cDark))
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(cDark), s.Font(fontUI), s.FontSize(12), s.TextColor(cText),
	).Children(func() {
		ui.Row().Style(
			s.Height(46), s.Padding(0, 16), s.Gap(10), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
		).Children(func() {
			ui.Box().Style(s.Width(10), s.Height(20), s.Background(cAccent))
			ui.Text(locales.LicensesAction).Style(
				s.FontSize(14), s.FontWeight(s.Bold), s.LetterSpacing(1),
			)
			ui.Text("v" + appVersion).Style(faintStyle)
		})
		ui.ScrollView().Style(s.Grow(1), s.Padding(16), s.Gap(12)).Children(func() {
			ui.Text(locales.LicensesHint).Style(mutedStyle)
			licenseEntry("BitCraft Monitor", "MPL-2.0", licenseText("app"))
			licenseEntry("MyGo", "MIT", licenseText("mygo"))
			licenseEntry("go-toast", "Unlicense OR MIT", licenseText("go-toast"))
			licenseEntry("go-ole", "MIT", licenseText("go-ole"))
			licenseEntry("coder/websocket", "ISC", licenseText("websocket"))
			licenseEntry("Lucide", "ISC", licenseText("lucide"))
			licenseEntry("purego", "Apache-2.0", licenseText("purego"))
			licenseEntry("golang.org/x/sys", "BSD-3-Clause", licenseText("xsys"))
			licenseEntry("go-text/typesetting", "BSD-3-Clause", licenseText("gotext"))
			licenseEntry("golang.org/x/net", "BSD-3-Clause", licenseText("xnet"))
			licenseEntry("golang.org/x/text", "BSD-3-Clause", licenseText("xtext"))
			licenseEntry("Go", "BSD-3-Clause", licenseText("go"))
		})
	})
}

func licenseEntry(name, license, body string) {
	open := ui.NewSignal(false)
	ui.Column().Style(sectionStyle).Children(func() {
		co := ui.CollapsibleBase(open)
		co.Trigger.Label(name).Style(s.Gap(10), s.Align(s.Center), s.Cursor(s.CursorPointer)).Children(func() {
			ui.Text(name).Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Text(license).Style(s.Font(fontMono), s.FontSize(10), s.TextColor(cAccent))
			ui.Show(open, func() {
				ui.Icon(iconChevronUp).Style(s.Width(12), s.Height(12), s.TextColor(cMuted))
			}, func() {
				ui.Icon(iconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(cFaint))
			})
		})
		co.Panel(func(ui.Element) {
			ui.Text(body).Style(s.Font(fontMono), s.FontSize(9), s.TextColor(cMuted))
		})
	})
}
