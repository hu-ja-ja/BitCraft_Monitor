package main

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// buffFilterSilenced reports whether ref is silenced by a buff key or its
// category key.
func buffFilterSilenced(list []string, ref bitcraft.BuffRef) bool {
	return filterSilenced(list, bitcraft.BuffItem{Ref: ref})
}

// buffAlertEnabled reports whether an account with np and the shared filter
// should notify for ref.
func buffAlertEnabled(np AccountNotificationPrefs, silenced []string, ref bitcraft.BuffRef) bool {
	return np.Buffs && !buffFilterSilenced(silenced, ref)
}

// buffFilterCounts returns how many buffs are alerting and the total.
func buffFilterCounts(list []string, items []bitcraft.BuffItem) (alerting, total int) {
	return filterCounts(list, items)
}

func setBuffItemSilenced(list []string, items []bitcraft.BuffItem, target bitcraft.BuffItem, silenced bool) []string {
	return setFilterItemSilenced(list, items, target, silenced)
}

func setBuffGroupSilenced(list []string, items []bitcraft.BuffItem, group string, silenced bool) []string {
	return setFilterGroupSilenced(list, items, group, silenced)
}

// setAllBuffsSilenced changes only the categories present in items, so filter
// keys for categories not loaded yet stay intact.
func setAllBuffsSilenced(list []string, items []bitcraft.BuffItem, silenced bool) []string {
	return setAllFilterSilenced(list, items, silenced)
}

var buffFamilyLabelOverrides = map[string]func() string{
	"buff:other:enormous-inspiration": locales.BuffFamilyEnormous,
	"buff:other:rumbagh-s-contracts":  locales.BuffFamilyRumbagh,
	"buff:other:emperor-s-gift":       locales.BuffFamilyEmperor,
	"buff:work:charms":                locales.BuffFamilyCharms,
	"buff:work:instruments":           locales.BuffFamilyInstruments,
	"buff:debuff:rez-sickness":        locales.BuffFamilyRezSickness,
	"buff:combat:defense-buffs":       locales.BuffFamilyDefense,
	"buff:combat:smithing-damage":     locales.BuffFamilySmithingDamage,
	"buff:debuff:armor-reduction":     locales.BuffFamilyArmorReduction,
	"buff:debuff:wounds":              locales.BuffFamilyWounds,
	"buff:debuff:impairments":         locales.BuffFamilyImpairments,
}

// buffSourceLabel returns the current-language label for a buff effect source.
func buffSourceLabel(source bitcraft.BuffSource) string {
	switch source {
	case bitcraft.BuffSourceFood:
		return locales.BuffSourceFood()
	case bitcraft.BuffSourcePotion:
		return locales.BuffSourcePotion()
	case bitcraft.BuffSourceElixir:
		return locales.BuffSourceElixir()
	case bitcraft.BuffSourceCharm:
		return locales.BuffSourceCharm()
	case bitcraft.BuffSourceEquipment:
		return locales.BuffSourceEquipment()
	case bitcraft.BuffSourceInstrument:
		return locales.BuffSourceInstrument()
	case bitcraft.BuffSourceWork:
		return locales.BuffSourceWork()
	case bitcraft.BuffSourceCombat:
		return locales.BuffSourceCombat()
	case bitcraft.BuffSourceDebuff:
		return locales.BuffSourceDebuff()
	case bitcraft.BuffSourceEnvironment:
		return locales.BuffSourceEnvironment()
	case bitcraft.BuffSourceSettlement:
		return locales.BuffSourceSettlement()
	case bitcraft.BuffSourceEmpire:
		return locales.BuffSourceEmpire()
	case bitcraft.BuffSourceContract:
		return locales.BuffSourceContract()
	case bitcraft.BuffSourceEvent:
		return locales.BuffSourceEvent()
	case bitcraft.BuffSourceAction:
		return locales.BuffSourceAction()
	case bitcraft.BuffSourceItem:
		return locales.BuffSourceItem()
	default:
		return locales.BuffSourceOther()
	}
}

// formatBuffOriginChance renders 0.05 as "5" and 0.125 as "12.5".
func formatBuffOriginChance(chance float64) string {
	return strconv.FormatFloat(math.Round(chance*10000)/100, 'f', -1, 64)
}

// formatBuffOrigins lists up to three concrete sources and counts the rest.
func formatBuffOrigins(origins []bitcraft.BuffOrigin) string {
	if len(origins) == 0 {
		return ""
	}
	const maxOrigins = 3
	names := make([]string, 0, min(len(origins), maxOrigins)+1)
	for i, origin := range origins {
		if i >= maxOrigins {
			break
		}
		name := origin.Name
		if origin.Chance > 0 {
			name += " (" + formatBuffOriginChance(origin.Chance) + "%)"
		}
		names = append(names, name)
	}
	if len(origins) > maxOrigins {
		names = append(names, locales.BuffTipMoreOrigins(strconv.Itoa(len(origins)-maxOrigins)))
	}
	return strings.Join(names, locales.BuffOriginSeparator())
}

// buffFilterTooltip shows the representative buff's effect and broad source.
func buffFilterTooltip(tip ui.Element, item bitcraft.BuffItem) {
	tip.Style(
		s.Width(300), s.Padding(tipPadY, tipPadX), s.Gap(tipGap), s.Radius(0),
		s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder),
		s.Font(fontUI), s.FontSize(10), s.TextColor(cText),
	).Children(func() {
		ui.Text(item.Name).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(cText))
		ui.Text(locales.BuffTipSource(buffSourceLabel(item.Source))).Style(
			s.FontSize(10), s.TextColor(cMuted), s.SingleLine(true),
		)
		if item.RepName != "" && item.RepName != item.Name {
			ui.Text(locales.BuffTipRepresentative(item.RepName)).Style(
				s.FontSize(10), s.TextColor(cMuted), s.SingleLine(true),
			)
		}
		if origins := formatBuffOrigins(item.Origins); origins != "" {
			ui.Text(locales.BuffTipOrigins(origins)).Style(
				s.FontSize(10), s.TextColor(cMuted),
			)
		}
		if item.Key() == "buff:potion:antidote" {
			ui.Text(locales.BuffTipAntidoteEffect()).Style(
				s.FontSize(10), s.TextColor(cMuted),
			)
		}
		buffTipStatRows(func() []bitcraft.ActiveBuffStat { return item.Stats })
	})
}

// buffFilterItems returns the current filter items in the game language.
// Reading historyStatic makes reactive views refresh when game data loads or
// the game language changes.
func (a *App) buffFilterItems() []bitcraft.BuffItem {
	var st *bitcraft.Static
	if a.historyStatic != nil {
		st = a.historyStatic.Get()
	}
	if st == nil {
		st = a.staticData()
	}
	base := st.BuffItems()
	var items []bitcraft.BuffItem
	for i := range base {
		label := buffFamilyLabelOverrides[base[i].Key()]
		if label == nil {
			continue
		}
		if items == nil {
			items = slices.Clone(base)
		}
		items[i].Name = label()
	}
	if items != nil {
		return items
	}
	return base
}

func (a *App) buffSilencedPeek() []string {
	if a.buffSilenced == nil {
		return nil
	}
	return a.buffSilenced.Peek()
}

func (a *App) setBuffSilenced(next []string) {
	next = append([]string(nil), next...)
	if a.buffSilenced != nil && slices.Equal(a.buffSilenced.Peek(), next) {
		return
	}
	if a.buffSilenced != nil {
		a.buffSilenced.Set(next)
	}
	if a.cfg != nil {
		a.cfg.Update(func(c *Config) {
			c.Notifications.SilencedBuffs = append([]string(nil), next...)
		})
	}
}

func (a *App) buffFilterSummaryText() string {
	alerting, total := buffFilterCounts(a.buffSilenced.Get(), a.buffFilterItems())
	return locales.BuffFilterSummary(strconv.Itoa(alerting), strconv.Itoa(total))
}

func (a *App) buffFilterSettingRow() {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(locales.BuffFilter).Style(s.Grow(1))
		ui.Text(func() string { return a.buffFilterSummaryText() }).Style(mutedStyle, s.NoWrap(true))
		ui.Button(locales.BuffFilterOpen).Style(textButtonStyle).OnClick(a.openBuffFilter)
	})
}

func (a *App) openBuffFilter() {
	if a.buffFilterWin != nil {
		a.buffFilterWin.Show()
		a.buffFilterWin.Focus()
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.BuffFilterWindowTitle(),
		Width:           520,
		Height:          680,
		MinWidth:        420,
		MinHeight:       420,
		StateKey:        "buff-filter",
		BackgroundColor: "#0B0F14",
		Content:         ui.View(a.buffFilterView),
	})
	a.buffFilterWin = win
	win.OnClosed(func() {
		if a.buffFilterWin == win {
			a.buffFilterWin = nil
		}
		a.buffFilterQuery.Set("")
	})
	win.Show()
	win.Focus()
}

type buffFilterRow struct {
	key       string
	header    bool
	group     string
	groupName string
	alerting  int
	total     int
	item      bitcraft.BuffItem
	silenced  bool
}

func buffFilterMatch(item bitcraft.BuffItem, groupName, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(item.Name), query) ||
		strings.Contains(strings.ToLower(groupName), query) {
		return true
	}
	for _, alias := range item.Aliases {
		if strings.Contains(strings.ToLower(alias), query) {
			return true
		}
	}
	return false
}

type buffFilterEntry struct {
	item      bitcraft.BuffItem
	group     string
	groupName string
	name      string
	aliases   []string
}

func buffFilterEntries(items []bitcraft.BuffItem) []buffFilterEntry {
	entries := make([]buffFilterEntry, len(items))
	for i, item := range items {
		group := item.Group()
		groupName := buffCategoryLabel(bitcraft.BuffCategory(group))()
		aliases := make([]string, len(item.Aliases))
		for j, alias := range item.Aliases {
			aliases[j] = strings.ToLower(alias)
		}
		entries[i] = buffFilterEntry{
			item:      item,
			group:     group,
			groupName: strings.ToLower(groupName),
			name:      strings.ToLower(item.Name),
			aliases:   aliases,
		}
	}
	return entries
}

func buffFilterMatchLower(entry buffFilterEntry, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(entry.name, query) || strings.Contains(entry.groupName, query) {
		return true
	}
	for _, alias := range entry.aliases {
		if strings.Contains(alias, query) {
			return true
		}
	}
	return false
}

func (a *App) buffFilterRows() []buffFilterRow {
	if a.locale != nil {
		a.locale.Get()
	}
	return a.buffFilterRowsFrom(buffFilterEntries(a.buffFilterItems()))
}

func (a *App) buffFilterRowsFrom(entries []buffFilterEntry) []buffFilterRow {
	if len(entries) == 0 {
		return nil
	}
	list := a.buffSilenced.Get()
	query := strings.ToLower(strings.TrimSpace(a.buffFilterQuery.Get()))
	var rows []buffFilterRow
	for i := 0; i < len(entries); {
		group := entries[i].group
		j := i
		for j < len(entries) && entries[j].group == group {
			j++
		}
		groupEntries := entries[i:j]
		groupName := buffCategoryLabel(bitcraft.BuffCategory(group))()
		alerting, total := 0, len(groupEntries)
		for _, entry := range groupEntries {
			if !buffFilterSilenced(list, entry.item.Ref) {
				alerting++
			}
		}
		var matched []buffFilterRow
		for _, entry := range groupEntries {
			if !buffFilterMatchLower(entry, query) {
				continue
			}
			matched = append(matched, buffFilterRow{
				key:      entry.item.Key(),
				group:    group,
				item:     entry.item,
				silenced: buffFilterSilenced(list, entry.item.Ref),
			})
		}
		if len(matched) > 0 {
			rows = append(rows, buffFilterRow{
				key:       "category:" + group,
				header:    true,
				group:     group,
				groupName: groupName,
				alerting:  alerting,
				total:     total,
			})
			rows = append(rows, matched...)
		}
		i = j
	}
	return rows
}

func (a *App) buffFilterView() {
	ui.Current().SetTheme(appTheme())
	ui.Current().SetTooltipStyle(tooltipStyle)
	ui.Current().Root().Style(s.Background(cDark))
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(cDark), s.Font(fontUI), s.FontSize(12), s.TextColor(cText),
	).Children(func() {
		ui.Column().Style(
			s.Gap(10), s.Padding(14),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(locales.BuffFilter).Style(s.FontSize(14), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Text(func() string { return a.buffFilterSummaryText() }).Style(monoStyle, s.NoWrap(true))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.SearchField(a.buffFilterQuery).
					Placeholder(locales.BuffFilterSearchPlaceholder()).
					Label(locales.BuffFilter()).
					Style(s.Grow(1), s.Radius(0))
				ui.Button(locales.BuffFilterAlertAll()).Style(textButtonStyle).OnClick(func() {
					a.setBuffSilenced(setAllBuffsSilenced(a.buffSilencedPeek(), a.buffFilterItems(), false))
				})
				ui.Button(locales.BuffFilterSilenceAll()).Style(textButtonStyle).OnClick(func() {
					a.setBuffSilenced(setAllBuffsSilenced(a.buffSilencedPeek(), a.buffFilterItems(), true))
				})
			})
			ui.Text(locales.BuffFilterHint()).Style(mutedStyle)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(12)).Children(func() {
			entries := ui.NewMemoFunc(func() []buffFilterEntry {
				if a.locale != nil {
					a.locale.Get()
				}
				return buffFilterEntries(a.buffFilterItems())
			}, nil)
			rows := ui.NewMemoFunc(func() []buffFilterRow {
				return a.buffFilterRowsFrom(entries.Get())
			}, nil)
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Text(locales.BuffFilterEmpty()).Style(faintStyle)
			})
			ui.For(rows,
				func(r buffFilterRow) string { return r.key },
				func(r buffFilterRow) { a.buffFilterRow(r) })
		})
	})
}

func (a *App) buffFilterRow(r buffFilterRow) {
	if r.header {
		group := r.group
		ui.Row().Style(
			s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
			s.PaddingTop(12), s.PaddingBottom(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
		).Children(func() {
			ui.Text(r.groupName).Style(s.FontWeight(s.Bold), s.TextColor(cAccent), s.Grow(1))
			ui.Text(locales.BuffFilterGroupCount(strconv.Itoa(r.alerting), strconv.Itoa(r.total))).Style(mutedStyle, s.NoWrap(true))
			ui.Button(locales.BuffFilterAlertAll()).Style(textButtonStyle).OnClick(func() {
				a.setBuffSilenced(setBuffGroupSilenced(a.buffSilencedPeek(), a.buffFilterItems(), group, false))
			})
			ui.Button(locales.BuffFilterSilenceAll()).Style(textButtonStyle).OnClick(func() {
				a.setBuffSilenced(setBuffGroupSilenced(a.buffSilencedPeek(), a.buffFilterItems(), group, true))
			})
		})
		return
	}
	item := r.item
	silenced := r.silenced
	row := ui.Row().Style(
		s.Width(s.Fill), s.MinHeight(30), s.Gap(8), s.Align(s.Center),
		s.Padding(2, 6), s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
	).OnClick(func() {
		a.setBuffSilenced(setBuffItemSilenced(a.buffSilencedPeek(), a.buffFilterItems(), item, !silenced))
	})
	ui.TooltipBase(row, item.Name, func(tip ui.Element) {
		buffFilterTooltip(tip, item)
	})
	row.Children(func() {
		color := cText
		if !item.Beneficial {
			color = cDanger
		}
		ui.Box().Style(s.Width(30), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Icon(buffIcon(item.Icon)).Style(s.Width(14), s.Height(14), s.TextColor(color))
		})
		ui.Text(item.Name).Style(s.Grow(1), s.SingleLine(true))
		ui.Text(func() string {
			if silenced {
				return locales.BuffFilterSilenced()
			}
			return locales.BuffFilterAlerting()
		}).Style(mutedStyle, s.NoWrap(true))
		filterSwitch(!silenced)
	})
}
