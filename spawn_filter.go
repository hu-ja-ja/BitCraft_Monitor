package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// spawnFilterSilenced reports whether ref is silenced by an item key or its
// group key.
func spawnFilterSilenced(list []string, ref bitcraft.SpawnRef) bool {
	for _, key := range list {
		if key == ref.Key() || key == ref.GroupKey() {
			return true
		}
	}
	return false
}

// spawnAlertEnabled reports whether an account with np and the shared filter
// should notify for ref.
func spawnAlertEnabled(np AccountNotificationPrefs, silenced []string, ref bitcraft.SpawnRef) bool {
	return np.Spawns && !spawnFilterSilenced(silenced, ref)
}

// spawnFilterCounts returns how many items are alerting and the total.
func spawnFilterCounts(list []string, items []bitcraft.SpawnItem) (alerting, total int) {
	total = len(items)
	for _, item := range items {
		if !spawnFilterSilenced(list, item.Ref) {
			alerting++
		}
	}
	return alerting, total
}

// updateSpawnGroup rewrites the filter entries for one group from the desired
// silenced state of each item. A fully silenced group becomes one group key.
func updateSpawnGroup(list []string, items []bitcraft.SpawnItem, group string, silencedFor func(bitcraft.SpawnItem) bool) []string {
	groupKey := "group:" + group
	itemKeys := map[string]bool{}
	var groupItems []bitcraft.SpawnItem
	for _, item := range items {
		if item.Ref.Group == group {
			groupItems = append(groupItems, item)
			itemKeys[item.Key()] = true
		}
	}
	out := make([]string, 0, len(list))
	for _, key := range list {
		if key == groupKey || itemKeys[key] {
			continue
		}
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	if len(groupItems) == 0 {
		slices.Sort(out)
		return out
	}
	allSilenced := true
	var silenced []string
	for _, item := range groupItems {
		if silencedFor(item) {
			silenced = append(silenced, item.Key())
		} else {
			allSilenced = false
		}
	}
	switch {
	case allSilenced:
		out = append(out, groupKey)
	case len(silenced) > 0:
		out = append(out, silenced...)
	}
	slices.Sort(out)
	return out
}

func setSpawnItemSilenced(list []string, items []bitcraft.SpawnItem, target bitcraft.SpawnItem, silenced bool) []string {
	group := target.Ref.Group
	return updateSpawnGroup(list, items, group, func(item bitcraft.SpawnItem) bool {
		if item.Key() == target.Key() {
			return silenced
		}
		return spawnFilterSilenced(list, item.Ref)
	})
}

func setSpawnGroupSilenced(list []string, items []bitcraft.SpawnItem, group string, silenced bool) []string {
	return updateSpawnGroup(list, items, group, func(bitcraft.SpawnItem) bool { return silenced })
}

// setAllSpawnsSilenced changes only the groups present in items, so filter
// keys for groups not loaded yet stay intact.
func setAllSpawnsSilenced(list []string, items []bitcraft.SpawnItem, silenced bool) []string {
	var groups []string
	for _, item := range items {
		if !slices.Contains(groups, item.Ref.Group) {
			groups = append(groups, item.Ref.Group)
		}
	}
	for _, group := range groups {
		list = setSpawnGroupSilenced(list, items, group, silenced)
	}
	return list
}

// spawnFilterItems returns the current filter items in the game language.
// Reading historyStatic makes reactive views refresh when game data loads or
// the game language changes.
func (a *App) spawnFilterItems() []bitcraft.SpawnItem {
	var st *bitcraft.Static
	if a.historyStatic != nil {
		st = a.historyStatic.Get()
	}
	if st == nil {
		st = a.staticData()
	}
	return st.SpawnItems()
}

func (a *App) spawnSilencedPeek() []string {
	if a.spawnSilenced == nil {
		return nil
	}
	return a.spawnSilenced.Peek()
}

func (a *App) setSpawnSilenced(next []string) {
	next = append([]string(nil), next...)
	if a.spawnSilenced != nil && slices.Equal(a.spawnSilenced.Peek(), next) {
		return
	}
	if a.spawnSilenced != nil {
		a.spawnSilenced.Set(next)
	}
	if a.cfg != nil {
		a.cfg.Update(func(c *Config) {
			c.Notifications.SilencedSpawns = append([]string(nil), next...)
		})
	}
}

func (a *App) spawnFilterSummaryText() string {
	alerting, total := spawnFilterCounts(a.spawnSilenced.Get(), a.spawnFilterItems())
	return locales.SpawnFilterSummary(strconv.Itoa(alerting), strconv.Itoa(total))
}

func (a *App) spawnFilterSettingRow() {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(locales.SpawnFilter).Style(s.Grow(1))
		ui.Text(func() string { return a.spawnFilterSummaryText() }).Style(mutedStyle, s.NoWrap(true))
		ui.Button(locales.SpawnFilterOpen).Style(textButtonStyle).OnClick(a.openSpawnFilter)
	})
	ui.Text(locales.SpawnFilterSharedHint).Style(mutedStyle)
}

func (a *App) openSpawnFilter() {
	if a.spawnFilterWin != nil {
		a.spawnFilterWin.Show()
		a.spawnFilterWin.Focus()
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.SpawnFilterWindowTitle(),
		Width:           520,
		Height:          680,
		MinWidth:        420,
		MinHeight:       420,
		StateKey:        "spawn-filter",
		BackgroundColor: "#0B0F14",
		Content:         ui.View(a.spawnFilterView),
	})
	a.spawnFilterWin = win
	win.OnClosed(func() {
		if a.spawnFilterWin == win {
			a.spawnFilterWin = nil
		}
		a.spawnFilterQuery.Set("")
	})
	win.Show()
	win.Focus()
}

type spawnFilterRow struct {
	key       string
	header    bool
	group     string
	groupName string
	alerting  int
	total     int
	item      bitcraft.SpawnItem
	silenced  bool
}

func spawnFilterMatch(item bitcraft.SpawnItem, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(item.Name), query) ||
		strings.Contains(strings.ToLower(item.GroupName), query) {
		return true
	}
	return item.Tier > 0 && strings.EqualFold("t"+strconv.Itoa(item.Tier), query)
}

func (a *App) spawnFilterRows() []spawnFilterRow {
	items := a.spawnFilterItems()
	if len(items) == 0 {
		return nil
	}
	list := a.spawnSilenced.Get()
	query := strings.ToLower(strings.TrimSpace(a.spawnFilterQuery.Get()))
	var rows []spawnFilterRow
	for i := 0; i < len(items); {
		group := items[i].Ref.Group
		j := i
		for j < len(items) && items[j].Ref.Group == group {
			j++
		}
		groupItems := items[i:j]
		alerting, total := spawnFilterCounts(list, groupItems)
		var matched []spawnFilterRow
		for _, item := range groupItems {
			if !spawnFilterMatch(item, query) {
				continue
			}
			matched = append(matched, spawnFilterRow{
				key:      item.Key(),
				group:    group,
				item:     item,
				silenced: spawnFilterSilenced(list, item.Ref),
			})
		}
		if len(matched) > 0 {
			rows = append(rows, spawnFilterRow{
				key:       "group:" + group,
				header:    true,
				group:     group,
				groupName: groupItems[0].GroupName,
				alerting:  alerting,
				total:     total,
			})
			rows = append(rows, matched...)
		}
		i = j
	}
	return rows
}

func (a *App) spawnFilterView() {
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
				ui.Text(locales.SpawnFilter).Style(s.FontSize(14), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Text(func() string { return a.spawnFilterSummaryText() }).Style(monoStyle, s.NoWrap(true))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.SearchField(a.spawnFilterQuery).
					Placeholder(locales.SpawnFilterSearchPlaceholder()).
					Label(locales.SpawnFilter()).
					Style(s.Grow(1), s.Radius(0))
				ui.Button(locales.SpawnFilterAlertAll).Style(textButtonStyle).OnClick(func() {
					a.setSpawnSilenced(setAllSpawnsSilenced(a.spawnSilencedPeek(), a.spawnFilterItems(), false))
				})
				ui.Button(locales.SpawnFilterSilenceAll).Style(textButtonStyle).OnClick(func() {
					a.setSpawnSilenced(setAllSpawnsSilenced(a.spawnSilencedPeek(), a.spawnFilterItems(), true))
				})
			})
			ui.Text(locales.SpawnFilterHint).Style(mutedStyle)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(12)).Children(func() {
			ui.Show(func() bool { return len(a.spawnFilterRows()) == 0 }, func() {
				ui.Text(locales.SpawnFilterEmpty).Style(faintStyle)
			})
			ui.For(func() []spawnFilterRow { return a.spawnFilterRows() },
				func(r spawnFilterRow) string { return r.key },
				func(r spawnFilterRow) { a.spawnFilterRow(r) })
		})
	})
}

func (a *App) spawnFilterRow(r spawnFilterRow) {
	if r.header {
		group := r.group
		ui.Row().Style(
			s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
			s.PaddingTop(12), s.PaddingBottom(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cBorder),
		).Children(func() {
			ui.Text(r.groupName).Style(s.FontWeight(s.Bold), s.TextColor(cAccent), s.Grow(1))
			ui.Text(locales.SpawnFilterGroupCount(strconv.Itoa(r.alerting), strconv.Itoa(r.total))).Style(mutedStyle, s.NoWrap(true))
			ui.Button(locales.SpawnFilterAlertAll).Style(textButtonStyle).OnClick(func() {
				a.setSpawnSilenced(setSpawnGroupSilenced(a.spawnSilencedPeek(), a.spawnFilterItems(), group, false))
			})
			ui.Button(locales.SpawnFilterSilenceAll).Style(textButtonStyle).OnClick(func() {
				a.setSpawnSilenced(setSpawnGroupSilenced(a.spawnSilencedPeek(), a.spawnFilterItems(), group, true))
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
		a.setSpawnSilenced(setSpawnItemSilenced(a.spawnSilencedPeek(), a.spawnFilterItems(), item, !silenced))
	}).Children(func() {
		spawnTierBadge(item.Tier)
		ui.Text(item.Name).Style(s.Grow(1), s.SingleLine(true))
		ui.Text(func() string {
			if silenced {
				return locales.SpawnFilterSilenced()
			}
			return locales.SpawnFilterAlerting()
		}).Style(mutedStyle, s.NoWrap(true))
		spawnFilterSwitch(!silenced)
	})
}

// spawnTierColors are Brico's dark-mode tier background colors (tier 0 is
// used when clamping an unknown tier).
var spawnTierColors = [...]s.Color{
	s.Hex("#413A64"), // 0
	s.Hex("#636A74"), // 1
	s.Hex("#875F45"), // 2
	s.Hex("#5C6F4D"), // 3
	s.Hex("#49619C"), // 4
	s.Hex("#814F87"), // 5
	s.Hex("#983A44"), // 6
	s.Hex("#947014"), // 7
	s.Hex("#538484"), // 8
	s.Hex("#464953"), // 9
	s.Hex("#97AFBE"), // 10
}

func spawnTierColor(tier int) s.Color {
	if tier < 0 {
		tier = 0
	}
	if tier >= len(spawnTierColors) {
		tier = len(spawnTierColors) - 1
	}
	return spawnTierColors[tier]
}

func spawnTierBadge(tier int) ui.Element {
	if tier <= 0 {
		return ui.Box().Style(s.Width(30), s.NoShrink(true))
	}
	fg := s.Hex("#FFFFFF")
	if tier == 10 {
		fg = s.Hex("#000000")
	}
	return ui.Text(locales.SpawnFilterTier(strconv.Itoa(tier))).Style(
		s.Font(fontMono), s.FontSize(10), s.FontWeight(s.Bold),
		s.Width(30), s.NoShrink(true), s.NoWrap(true), s.TextAlign(s.Center),
		s.Background(spawnTierColor(tier)), s.TextColor(fg), s.Padding(2, 0),
	)
}

// spawnFilterSwitch draws a compact switch reflecting the row's state; the
// enclosing row handles clicks.
func spawnFilterSwitch(on bool) ui.Element {
	el := ui.Box().Style(s.Width(36), s.Height(20), s.NoShrink(true), s.Radius(0))
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, cBorder, 0)
		track, knob := cTrack, cMuted
		if on {
			track, knob = cAccentDim, cAccent
		}
		p.Fill(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, track, 0)
		k := r.H - 6
		x := r.X + 3
		if on {
			x = r.X + r.W - k - 3
		}
		p.Fill(ui.Rect{X: x, Y: r.Y + 3, W: k, H: k}, knob, 0)
	})
	return el
}
