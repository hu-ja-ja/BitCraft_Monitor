package main

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func currentActionView(c *bitcraft.CurrentAction) {
	currentActionLiveView(c, func() *bitcraft.CurrentAction { return c })
}

func currentActionLiveView(c *bitcraft.CurrentAction, live func() *bitcraft.CurrentAction) {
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
		ui.Show(func() bool { return progressValue(live()) != "" }, func() {
			ui.Text(func() string { return progressValue(live()) }).Style(monoStyle)
		})
	})
	color := cInfo
	if c.Paused {
		color = cPaused
	}
	progressBarLive(func() (float64, float64) {
		x := live()
		return x.Value, x.Max
	}, func() s.Color { return color }, 5)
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
	passiveCraftLive(c, showCity, func() bitcraft.PassiveCraft { return c })
}

func passiveCraftLive(c bitcraft.PassiveCraft, showCity bool, live func() bitcraft.PassiveCraft) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				x := live()
				return recipeNameOr(x.Name, x.RecipeID)
			}).Style(s.Grow(1), s.SingleLine(true))
			if c.Count > 1 {
				ui.Text("×"+strconv.Itoa(c.Count)).Style(faintStyle, s.NoWrap(true))
			}
			ui.Text(func() string {
				x := live()
				return passiveStatus(x, x.Remaining)
			}).Style(
				monoStyle,
				s.TextColor(func() s.Color {
					switch live().Status {
					case bitcraft.PassiveComplete:
						return cSuccess
					case bitcraft.PassiveProcessing:
						return cAccent
					}
					return cMuted
				}),
			)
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
				ui.Text(func() string {
					x := live()
					label := passiveCityText(x.CityID, x.City, x.Region)
					if x.Building != "" {
						label += " ·"
					}
					return label
				}).Style(s.FontSize(9), s.TextColor(cFaint), s.NoWrap(true))
			}
			if c.Building != "" {
				ui.Text(func() string { return live().Building }).
					Style(faintStyle, s.SingleLine(true), s.Grow(1))
			}
		})
	})
}

func placeableRow(p bitcraft.Placeable, remaining func() time.Duration) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(placeableNameOr(p.Name, p.PlaceableID)).Style(s.Grow(1), s.SingleLine(true))
		if p.Count > 1 {
			ui.Text("×"+strconv.Itoa(p.Count)).Style(faintStyle, s.NoWrap(true))
		}
		ui.Text(func() string { return placeableStatus(p, remaining()) }).Style(
			monoStyle,
			s.TextColor(func() s.Color {
				if remaining() > 0 {
					return cAccent
				}
				return cSuccess
			}),
		)
	})
}

func placeableRemaining(items []bitcraft.Placeable, id int, fallback time.Duration) time.Duration {
	var max time.Duration
	found := false
	for _, p := range items {
		if p.PlaceableID != id {
			continue
		}
		if !found || p.Remaining > max {
			max = p.Remaining
			found = true
		}
	}
	if found {
		return max
	}
	return fallback
}

func placeableStatus(p bitcraft.Placeable, remaining time.Duration) string {
	if remaining > 0 {
		return shortDuration(remaining)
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
		return a.staticStateGet() != int(bitcraft.StaticReady)
	}, func() {
		footer := ui.Row().Style(s.Dynamic(func() s.Attr {
			return s.Of(footerPanelStyle, s.Background(cardBG(a.opacity.Get())))
		}))
		a.footerEl = footer
		footer.Children(func() {
			ui.Text(func() string {
				if a.staticStateGet() == int(bitcraft.StaticFailed) {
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

func progressBarLive(valueMax func() (float64, float64), color func() s.Color, height float32) {
	ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Background(cTrack), s.Align(s.Start)).Children(func() {
		ui.Box().Style(
			s.Height(height),
			s.Width(func() s.Length {
				value, max := valueMax()
				return s.Percent(barPercent(value, max))
			}),
			s.Background(func() s.Color { return color() }),
		)
	})
}

func barPercent(value, max float64) float32 {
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
	return float32(pct)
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

func passiveStatus(c bitcraft.PassiveCraft, remaining time.Duration) string {
	switch c.Status {
	case bitcraft.PassiveComplete:
		return locales.Ready()
	case bitcraft.PassiveProcessing:
		if remaining > 0 {
			return shortDuration(remaining)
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
