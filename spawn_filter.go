package main

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// spawnFilterSilenced reports whether ref is silenced by an item key or its
// group key.
func spawnFilterSilenced(list []string, ref bitcraft.SpawnRef) bool {
	return filterSilenced(list, bitcraft.SpawnItem{Ref: ref})
}

// spawnAlertEnabled reports whether an account with np and the shared filter
// should notify for ref.
func spawnAlertEnabled(np AccountNotificationPrefs, silenced []string, ref bitcraft.SpawnRef) bool {
	return np.Spawns && !spawnFilterSilenced(silenced, ref)
}

// spawnFilterCounts returns how many items are alerting and the total.
func spawnFilterCounts(list []string, items []bitcraft.SpawnItem) (alerting, total int) {
	return filterCounts(list, items)
}

func setSpawnItemSilenced(list []string, items []bitcraft.SpawnItem, target bitcraft.SpawnItem, silenced bool) []string {
	return setFilterItemSilenced(list, items, target, silenced)
}

func setSpawnGroupSilenced(list []string, items []bitcraft.SpawnItem, group string, silenced bool) []string {
	return setFilterGroupSilenced(list, items, group, silenced)
}

// setAllSpawnsSilenced changes only the groups present in items, so filter
// keys for groups not loaded yet stay intact.
func setAllSpawnsSilenced(list []string, items []bitcraft.SpawnItem, silenced bool) []string {
	return setAllFilterSilenced(list, items, silenced)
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

// spawnSilencedList reads the filter reactively so the rows redraw when it
// changes.
func (a *App) spawnSilencedList() []string {
	if a.spawnSilenced == nil {
		return nil
	}
	return a.spawnSilenced.Get()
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
}

func (a *App) spawnFilterModel() filterWindowModel[bitcraft.SpawnItem] {
	return filterWindowModel[bitcraft.SpawnItem]{
		window:            func() *mygo.Window { return a.spawnFilterWin },
		setWindow:         func(w *mygo.Window) { a.spawnFilterWin = w },
		stateKey:          "spawn-filter",
		windowTitle:       locales.SpawnFilterWindowTitle,
		title:             locales.SpawnFilter,
		summary:           a.spawnFilterSummaryText,
		searchPlaceholder: locales.SpawnFilterSearchPlaceholder,
		hint:              locales.SpawnFilterHint,
		empty:             locales.SpawnFilterEmpty,
		alertAll:          locales.SpawnFilterAlertAll,
		silenceAll:        locales.SpawnFilterSilenceAll,
		alerting:          locales.SpawnFilterAlerting,
		silenced:          locales.SpawnFilterSilenced,
		groupCount:        locales.SpawnFilterGroupCount,
		query:             a.spawnFilterQuery,
		items:             a.spawnFilterItems,
		silencedList:      a.spawnSilencedList,
		setSilenced:       a.setSpawnSilenced,
		itemName:          func(it bitcraft.SpawnItem) string { return it.Name },
		itemGroupName:     func(it bitcraft.SpawnItem) string { return it.GroupName },
		itemTier:          func(it bitcraft.SpawnItem) int { return it.Tier },
		itemGroup:         func(it bitcraft.SpawnItem) string { return it.Ref.Group },
	}
}

func (a *App) openSpawnFilter() { openFilterWindow(a.spawnFilterModel()) }

type spawnFilterRow = filterWindowRow[bitcraft.SpawnItem]

func spawnFilterMatch(item bitcraft.SpawnItem, query string) bool {
	return filterItemMatch(item.Name, item.GroupName, item.Tier, query)
}

func (a *App) spawnFilterRows() []spawnFilterRow {
	return buildFilterWindowRows(a.spawnFilterModel())
}

func (a *App) spawnFilterView() {
	filterWindowView(a.spawnFilterModel())
}

func (a *App) spawnFilterRow(r spawnFilterRow) {
	filterWindowRowUI(a.spawnFilterModel(), r)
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

// filterSwitch draws a compact switch reflecting the row's state; the
// enclosing row handles clicks.
func filterSwitch(on bool) ui.Element {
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
