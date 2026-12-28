package main

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// filterWindowModel describes one shared filter window (spawn or placeable).
type filterWindowModel[T alertFilterItem] struct {
	window            func() *mygo.Window
	setWindow         func(*mygo.Window)
	stateKey          string
	windowTitle       func() string
	title             func() string
	summary           func() string
	searchPlaceholder func() string
	hint              func() string
	empty             func() string
	alertAll          func() string
	silenceAll        func() string
	alerting          func() string
	silenced          func() string
	groupCount        func(alerting, total string) string
	query             *ui.Signal[string]
	items             func() []T
	silencedList      func() []string
	setSilenced       func([]string)
	itemName          func(T) string
	itemGroupName     func(T) string
	itemTier          func(T) int
	itemGroup         func(T) string
}

type filterWindowRow[T alertFilterItem] struct {
	key       string
	header    bool
	group     string
	groupName string
	alerting  int
	total     int
	item      T
	silenced  bool
}

func filterItemMatch(name, groupName string, tier int, query string) bool {
	if query == "" {
		return true
	}
	return filterItemMatchLower(strings.ToLower(name), strings.ToLower(groupName), tier, query)
}

func filterItemMatchLower(name, groupName string, tier int, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(name, query) || strings.Contains(groupName, query) {
		return true
	}
	return tier > 0 && "t"+strconv.Itoa(tier) == query
}

// filterWindowEntry keeps the lowercase search fields of one item, so a
// query change does not lowercase every item again.
type filterWindowEntry[T alertFilterItem] struct {
	item      T
	name      string
	groupName string
	group     string
}

func filterWindowEntries[T alertFilterItem](m filterWindowModel[T]) []filterWindowEntry[T] {
	items := m.items()
	if len(items) == 0 {
		return nil
	}
	entries := make([]filterWindowEntry[T], len(items))
	for i, item := range items {
		entries[i] = filterWindowEntry[T]{
			item:      item,
			name:      strings.ToLower(m.itemName(item)),
			groupName: strings.ToLower(m.itemGroupName(item)),
			group:     m.itemGroup(item),
		}
	}
	return entries
}

func buildFilterWindowRows[T alertFilterItem](m filterWindowModel[T]) []filterWindowRow[T] {
	return buildFilterWindowRowsFrom(filterWindowEntries(m), m)
}

func buildFilterWindowRowsFrom[T alertFilterItem](entries []filterWindowEntry[T], m filterWindowModel[T]) []filterWindowRow[T] {
	if len(entries) == 0 {
		return nil
	}
	list := m.silencedList()
	query := strings.ToLower(strings.TrimSpace(m.query.Get()))
	var rows []filterWindowRow[T]
	for i := 0; i < len(entries); {
		group := entries[i].group
		j := i
		for j < len(entries) && entries[j].group == group {
			j++
		}
		groupEntries := entries[i:j]
		total := len(groupEntries)
		alerting := 0
		for _, entry := range groupEntries {
			if !filterSilenced(list, entry.item) {
				alerting++
			}
		}
		var matched []filterWindowRow[T]
		for _, entry := range groupEntries {
			if !filterItemMatchLower(entry.name, entry.groupName, m.itemTier(entry.item), query) {
				continue
			}
			matched = append(matched, filterWindowRow[T]{
				key:      entry.item.Key(),
				group:    group,
				item:     entry.item,
				silenced: filterSilenced(list, entry.item),
			})
		}
		if len(matched) > 0 {
			rows = append(rows, filterWindowRow[T]{
				key:       "group:" + group,
				header:    true,
				group:     group,
				groupName: m.itemGroupName(groupEntries[0].item),
				alerting:  alerting,
				total:     total,
			})
			rows = append(rows, matched...)
		}
		i = j
	}
	return rows
}

func openFilterWindow[T alertFilterItem](m filterWindowModel[T]) {
	if win := m.window(); win != nil {
		win.Show()
		win.Focus()
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           m.windowTitle(),
		Width:           520,
		Height:          680,
		MinWidth:        420,
		MinHeight:       420,
		StateKey:        m.stateKey,
		BackgroundColor: "#0B0F14",
		Content:         ui.View(func() { filterWindowView(m) }),
	})
	m.setWindow(win)
	win.OnClosed(func() {
		if m.window() == win {
			m.setWindow(nil)
		}
		m.query.Set("")
	})
	win.Show()
	win.Focus()
}

func filterWindowView[T alertFilterItem](m filterWindowModel[T]) {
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
				ui.Text(m.title()).Style(s.FontSize(14), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Text(func() string { return m.summary() }).Style(monoStyle, s.NoWrap(true))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.SearchField(m.query).
					Placeholder(m.searchPlaceholder()).
					Label(m.title()).
					Style(s.Grow(1), s.Radius(0))
				ui.Button(m.alertAll()).Style(textButtonStyle).OnClick(func() {
					m.setSilenced(setAllFilterSilenced(m.silencedList(), m.items(), false))
				})
				ui.Button(m.silenceAll()).Style(textButtonStyle).OnClick(func() {
					m.setSilenced(setAllFilterSilenced(m.silencedList(), m.items(), true))
				})
			})
			ui.Text(m.hint()).Style(mutedStyle)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(12)).Children(func() {
			entries := ui.NewMemoFunc(func() []filterWindowEntry[T] { return filterWindowEntries(m) }, nil)
			rows := ui.NewMemoFunc(func() []filterWindowRow[T] {
				return buildFilterWindowRowsFrom(entries.Get(), m)
			}, nil)
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Text(m.empty()).Style(faintStyle)
			})
			ui.For(rows,
				func(r filterWindowRow[T]) string { return r.key },
				func(r filterWindowRow[T]) { filterWindowRowUI(m, r) })
		})
	})
}

func filterWindowRowUI[T alertFilterItem](m filterWindowModel[T], r filterWindowRow[T]) {
	if r.header {
		group := r.group
		ui.Row().Style(
			s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
			s.PaddingTop(12), s.PaddingBottom(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
		).Children(func() {
			ui.Text(r.groupName).Style(s.FontWeight(s.Bold), s.TextColor(cAccent), s.Grow(1))
			ui.Text(m.groupCount(strconv.Itoa(r.alerting), strconv.Itoa(r.total))).Style(mutedStyle, s.NoWrap(true))
			ui.Button(m.alertAll()).Style(textButtonStyle).OnClick(func() {
				m.setSilenced(setFilterGroupSilenced(m.silencedList(), m.items(), group, false))
			})
			ui.Button(m.silenceAll()).Style(textButtonStyle).OnClick(func() {
				m.setSilenced(setFilterGroupSilenced(m.silencedList(), m.items(), group, true))
			})
		})
		return
	}
	item := r.item
	silenced := r.silenced
	ui.Row().Style(
		s.Width(s.Fill), s.MinHeight(30), s.Gap(8), s.Align(s.Center),
		s.Padding(2, 6), s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
	).OnClick(func() {
		m.setSilenced(setFilterItemSilenced(m.silencedList(), m.items(), item, !silenced))
	}).Children(func() {
		spawnTierBadge(m.itemTier(item))
		ui.Text(m.itemName(item)).Style(s.Grow(1), s.SingleLine(true))
		ui.Text(func() string {
			if silenced {
				return m.silenced()
			}
			return m.alerting()
		}).Style(mutedStyle, s.NoWrap(true))
		filterSwitch(!silenced)
	})
}
