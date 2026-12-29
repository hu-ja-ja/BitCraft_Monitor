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

// placeableFilterSilenced reports whether id is silenced by an item key or
// its tag group key.
func placeableFilterSilenced(list []string, st *bitcraft.Static, id int) bool {
	return filterSilenced(list, st.PlaceableItemFor(id))
}

// placeableEventRoute decides whether an EventPlaceableGrown is a normal
// placeable notification, a tameable-animal care notification, or ignored.
type placeableEventRoute uint8

const (
	placeableRouteNone placeableEventRoute = iota
	placeableRouteCare
	placeableRouteNormal
)

func placeableEventRouteFor(np AccountNotificationPrefs, silenced []string, st *bitcraft.Static, id int) placeableEventRoute {
	if st == nil || !np.Placeable {
		return placeableRouteNone
	}
	if st.PlaceableCareState(id) {
		if placeableFilterSilenced(silenced, st, id) {
			return placeableRouteNone
		}
		return placeableRouteCare
	}
	if !placeableAlertEnabled(np, silenced, st, id) || !st.PlaceableAlertable(id) {
		return placeableRouteNone
	}
	return placeableRouteNormal
}

// placeableAlertEnabled reports whether an account with np and the shared
// filter should notify for id.
func placeableAlertEnabled(np AccountNotificationPrefs, silenced []string, st *bitcraft.Static, id int) bool {
	return np.Placeable && !placeableFilterSilenced(silenced, st, id)
}

// placeableFilterCounts returns how many placeables are alerting and the total.
func placeableFilterCounts(list []string, items []bitcraft.PlaceableItem) (alerting, total int) {
	return filterCounts(list, items)
}

func setPlaceableItemSilenced(list []string, items []bitcraft.PlaceableItem, target bitcraft.PlaceableItem, silenced bool) []string {
	return setFilterItemSilenced(list, items, target, silenced)
}

func setPlaceableGroupSilenced(list []string, items []bitcraft.PlaceableItem, group string, silenced bool) []string {
	return setFilterGroupSilenced(list, items, group, silenced)
}

// setAllPlaceablesSilenced changes only the groups present in items, so
// filter keys for groups not loaded yet stay intact.
func setAllPlaceablesSilenced(list []string, items []bitcraft.PlaceableItem, silenced bool) []string {
	return setAllFilterSilenced(list, items, silenced)
}

// placeableFilterItems returns the current filter items in the game language.
// Reading historyStatic makes reactive views refresh when game data loads or
// the game language changes.
func (a *App) placeableFilterItems() []bitcraft.PlaceableItem {
	var st *bitcraft.Static
	if a.historyStatic != nil {
		st = a.historyStatic.Get()
	}
	if st == nil {
		st = a.staticData()
	}
	items := st.PlaceableItems()
	return items
}

func (a *App) placeableSilencedPeek() []string {
	if a.placeableSilenced == nil {
		return nil
	}
	return a.placeableSilenced.Peek()
}

// placeableSilencedList reads the filter reactively so the rows redraw when it
// changes.
func (a *App) placeableSilencedList() []string {
	if a.placeableSilenced == nil {
		return nil
	}
	return a.placeableSilenced.Get()
}

func (a *App) setPlaceableSilenced(next []string) {
	next = append([]string(nil), next...)
	if a.placeableSilenced != nil && slices.Equal(a.placeableSilenced.Peek(), next) {
		return
	}
	if a.placeableSilenced != nil {
		a.placeableSilenced.Set(next)
	}
	if a.cfg != nil {
		a.cfg.Update(func(c *Config) {
			c.Notifications.SilencedPlaceables = append([]string(nil), next...)
		})
	}
}

func (a *App) placeableFilterSummaryText() string {
	alerting, total := placeableFilterCounts(a.placeableSilenced.Get(), a.placeableFilterItems())
	return locales.PlaceableFilterSummary(strconv.Itoa(alerting), strconv.Itoa(total))
}

func (a *App) placeableFilterSettingRow() {
	ui.Row().Style(settingRowStyle).Children(func() {
		ui.Text(locales.PlaceableFilter).Style(s.Grow(1))
		ui.Text(func() string { return a.placeableFilterSummaryText() }).Style(mutedStyle, s.NoWrap(true))
		ui.Button(locales.PlaceableFilterOpen).Style(textButtonStyle).OnClick(a.openPlaceableFilter)
	})
}

func (a *App) placeableFilterModel() filterWindowModel[bitcraft.PlaceableItem] {
	return filterWindowModel[bitcraft.PlaceableItem]{
		window:            func() *mygo.Window { return a.placeableFilterWin },
		setWindow:         func(w *mygo.Window) { a.placeableFilterWin = w },
		stateKey:          "placeable-filter",
		windowTitle:       locales.PlaceableFilterWindowTitle,
		title:             locales.PlaceableFilter,
		summary:           a.placeableFilterSummaryText,
		searchPlaceholder: locales.PlaceableFilterSearchPlaceholder,
		hint:              locales.PlaceableFilterHint,
		empty:             locales.PlaceableFilterEmpty,
		alertAll:          locales.PlaceableFilterAlertAll,
		silenceAll:        locales.PlaceableFilterSilenceAll,
		alerting:          locales.PlaceableFilterAlerting,
		silenced:          locales.PlaceableFilterSilenced,
		groupCount:        locales.PlaceableFilterGroupCount,
		query:             a.placeableFilterQuery,
		items:             a.placeableFilterItems,
		silencedList:      a.placeableSilencedList,
		setSilenced:       a.setPlaceableSilenced,
		itemName:          func(it bitcraft.PlaceableItem) string { return it.Name },
		itemGroupName:     func(it bitcraft.PlaceableItem) string { return it.GroupName },
		itemTier:          func(it bitcraft.PlaceableItem) int { return it.Tier },
		itemGroup:         func(it bitcraft.PlaceableItem) string { return it.Group() },
	}
}

func (a *App) openPlaceableFilter() { openFilterWindow(a.placeableFilterModel()) }

type placeableFilterRow = filterWindowRow[bitcraft.PlaceableItem]

func placeableFilterMatch(item bitcraft.PlaceableItem, query string) bool {
	return filterItemMatch(item.Name, item.GroupName, item.Tier, query)
}

func (a *App) placeableFilterRows() []placeableFilterRow {
	return buildFilterWindowRows(a.placeableFilterModel())
}

func (a *App) placeableFilterView() {
	filterWindowView(a.placeableFilterModel())
}

func (a *App) placeableFilterRow(r placeableFilterRow) {
	filterWindowRowUI(a.placeableFilterModel(), r)
}
