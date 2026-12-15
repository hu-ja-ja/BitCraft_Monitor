package main

import "slices"

// alertFilterItem is one row of a notification filter shared by accounts. Key
// identifies one item and GroupKey silences or alerts every item in its group.
type alertFilterItem interface {
	Key() string
	Group() string
	GroupKey() string
}

func filterSilenced[T alertFilterItem](list []string, item T) bool {
	for _, key := range list {
		if key == item.Key() || key == item.GroupKey() {
			return true
		}
	}
	return false
}

// filterCounts returns how many items are alerting and the total.
func filterCounts[T alertFilterItem](list []string, items []T) (alerting, total int) {
	total = len(items)
	for _, item := range items {
		if !filterSilenced(list, item) {
			alerting++
		}
	}
	return alerting, total
}

// updateFilterGroup rewrites the filter entries for one group from the desired
// silenced state of each item. A fully silenced group becomes one group key.
func updateFilterGroup[T alertFilterItem](list []string, items []T, group string, silencedFor func(T) bool) []string {
	var groupItems []T
	itemKeys := map[string]bool{}
	groupKey := ""
	for _, item := range items {
		if item.Group() == group {
			groupItems = append(groupItems, item)
			itemKeys[item.Key()] = true
			groupKey = item.GroupKey()
		}
	}
	out := make([]string, 0, len(list))
	for _, key := range list {
		if (groupKey != "" && key == groupKey) || itemKeys[key] {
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

func setFilterItemSilenced[T alertFilterItem](list []string, items []T, target T, silenced bool) []string {
	return updateFilterGroup(list, items, target.Group(), func(item T) bool {
		if item.Key() == target.Key() {
			return silenced
		}
		return filterSilenced(list, item)
	})
}

func setFilterGroupSilenced[T alertFilterItem](list []string, items []T, group string, silenced bool) []string {
	return updateFilterGroup(list, items, group, func(T) bool { return silenced })
}

// setAllFilterSilenced changes only the groups present in items, so filter
// keys for groups not loaded yet stay intact.
func setAllFilterSilenced[T alertFilterItem](list []string, items []T, silenced bool) []string {
	var groups []string
	for _, item := range items {
		if !slices.Contains(groups, item.Group()) {
			groups = append(groups, item.Group())
		}
	}
	for _, group := range groups {
		list = setFilterGroupSilenced(list, items, group, silenced)
	}
	return list
}
