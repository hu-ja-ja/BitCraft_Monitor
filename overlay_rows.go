package main

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func currentActionView(c *bitcraft.CurrentAction) {
	ui.Text(locales.CurrentActionLabel).Style(labelStyle)
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(actionLabel(c.ActionType)).Style(s.FontWeight(s.Bold), s.NoWrap(true))
		if c.Name != "" {
			ui.Text(c.Name).Style(s.Grow(1), s.SingleLine(true))
		} else if c.HasTarget {
			ui.Text(locales.TargetLabel()+" #"+strconv.FormatUint(c.Target, 10)).
				Style(s.Grow(1), s.SingleLine(true), s.TextColor(cMuted))
		} else {
			ui.Spacer()
		}
		if text := progressValue(c); text != "" {
			ui.Text(text).Style(monoStyle)
		}
	})
	color := cInfo
	if c.Paused {
		color = cPaused
	}
	progressBar(c.Value, c.Max, color)
}

func progressValue(c *bitcraft.CurrentAction) string {
	if c.Max <= 0 {
		return ""
	}
	return fmtNum(c.Value) + " / " + fmtNum(c.Max)
}

func actionLabel(t int) string {
	switch t {
	case bitcraft.ActionExtract:
		return locales.ActionExtract()
	case 5:
		return locales.ActionPave()
	case bitcraft.ActionBuild:
		return locales.ActionBuild()
	case 8:
		return locales.ActionDeconstruct()
	case 9:
		return locales.ActionRepair()
	case 10:
		return locales.ActionResupply()
	case bitcraft.ActionTerraform:
		return locales.ActionTerraform()
	case 19:
		return locales.ActionUseItem()
	case bitcraft.ActionCraft:
		return locales.ActionCraft()
	case 21:
		return locales.ActionConvert()
	case 31:
		return locales.ActionProspect()
	}
	if n := bitcraft.ActionTypeName(t); n != "" {
		return n
	}
	return locales.ActionOther()
}

func passiveCraft(c bitcraft.PassiveCraft, showCity bool) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(recipeNameOr(c.Name, c.RecipeID)).Style(s.Grow(1), s.SingleLine(true))
			if c.Count > 1 {
				ui.Text("×"+strconv.Itoa(c.Count)).Style(faintStyle, s.NoWrap(true))
			}
			ui.Text(passiveStatus(c)).Style(s.Dynamic(func() s.Attr {
				switch c.Status {
				case bitcraft.PassiveComplete:
					return s.Of(monoStyle, s.TextColor(cSuccess))
				case bitcraft.PassiveProcessing:
					return s.Of(monoStyle, s.TextColor(cAccent))
				}
				return s.Of(monoStyle, s.TextColor(cMuted))
			}))
		})
		city := ""
		if showCity {
			city = passiveCityText(c.CityID, c.City, c.Region)
		}
		if city == "" && c.Building == "" {
			return
		}
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			if city != "" {
				label := city
				if c.Building != "" {
					label += " ·"
				}
				ui.Text(label).Style(s.FontSize(9), s.TextColor(cFaint), s.NoWrap(true))
			}
			if c.Building != "" {
				ui.Text(c.Building).Style(faintStyle, s.SingleLine(true), s.Grow(1))
			}
		})
	})
}

func placeableRow(p bitcraft.Placeable) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(placeableNameOr(p.Name, p.PlaceableID)).Style(s.Grow(1), s.SingleLine(true))
		if p.Count > 1 {
			ui.Text("×"+strconv.Itoa(p.Count)).Style(faintStyle, s.NoWrap(true))
		}
		ui.Text(placeableStatus(p)).Style(s.Dynamic(func() s.Attr {
			if p.Remaining > 0 {
				return s.Of(monoStyle, s.TextColor(cAccent))
			}
			return s.Of(monoStyle, s.TextColor(cSuccess))
		}))
	})
}

func placeableStatus(p bitcraft.Placeable) string {
	if p.Remaining > 0 {
		return shortDuration(p.Remaining)
	}
	return locales.Ready()
}

func placeableNameOr(name string, id int) string {
	if name != "" {
		return name
	}
	return locales.PlaceableFallback(strconv.Itoa(id))
}

func (a *App) overlayFooter() {
	ui.Show(func() bool {
		return a.snap.Get().Static != int(bitcraft.StaticReady)
	}, func() {
		footer := ui.Row().Style(s.Dynamic(func() s.Attr {
			return s.Of(footerPanelStyle, s.Background(cardBG(a.opacity.Get())))
		}))
		a.footerEl = footer
		footer.Children(func() {
			ui.Text(func() string {
				if a.snap.Get().Static == int(bitcraft.StaticFailed) {
					return locales.GameDataUnavailable()
				}
				return locales.GameDataLoading()
			}).Style(faintStyle)
			ui.Button(locales.TraySettings).Style(s.Of(
				s.Height(18), s.Padding(0, 6), s.FontSize(9),
				s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(cBorder),
			)).OnClick(a.openSettings)
		})
	})
}

func iconButton(icon *ui.SVG, label string, click func()) ui.Element {
	btn := ui.Button("").Label(label).Style(iconButtonStyle).OnClick(click)
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(cMuted))
	})
	return btn
}

func progressBar(value, max float64, color s.Color) {
	progressBarHeight(value, max, color, 5)
}

func progressBarHeight(value, max float64, color s.Color, height float32) {
	pct := 0.0
	if max > 0 {
		pct = value / max * 100
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if pct > 0 && pct < 1.5 {
		pct = 1.5
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Background(cTrack), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Width(s.Percent(float32(pct))), s.Height(height), s.Background(color))
	})
}

func healthColor(v bitcraft.AccountView) s.Color {
	if v.MaxHealth > 0 && v.Health/v.MaxHealth < 0.3 {
		return cDanger
	}
	return cSuccess
}

func cardStripe(v bitcraft.AccountView) s.Color {
	switch {
	case v.Connected && v.Online:
		return cSuccess
	case v.Connected:
		return cFaint
	case v.HasData:
		return cAccent
	default:
		return cBorder
	}
}

func passiveStatus(c bitcraft.PassiveCraft) string {
	switch c.Status {
	case bitcraft.PassiveComplete:
		return locales.Ready()
	case bitcraft.PassiveProcessing:
		if c.Remaining > 0 {
			return shortDuration(c.Remaining)
		}
		return locales.Processing()
	default:
		return locales.Queued()
	}
}

func recipeNameOr(name string, id int) string {
	if name != "" {
		return name
	}
	return locales.RecipeFallback(strconv.Itoa(id))
}
