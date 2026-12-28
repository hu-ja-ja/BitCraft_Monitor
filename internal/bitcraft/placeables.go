package bitcraft

import (
	"slices"
	"strconv"
	"strings"
)

// PlaceableItem is one row of the placeable notification filter. Tag is the
// stable raw game tag used for group keys; GroupName is its localized label.
type PlaceableItem struct {
	ID        int
	Tag       string
	Name      string
	GroupName string
	Tier      int
}

// Key is the item's stable filter key.
func (it PlaceableItem) Key() string { return "placeable:" + strconv.Itoa(it.ID) }

// Group is the raw tag the item belongs to in the filter list.
func (it PlaceableItem) Group() string { return it.Tag }

// GroupKey is the group's filter key.
func (it PlaceableItem) GroupKey() string { return "group:" + it.Tag }

// retiredPlaceableTags are event-region (summer 2026 Uncharted Islands) and
// removed-region placeable groups still present in static data. They never
// appear in the live world and are kept out of the filter.
var retiredPlaceableTags = map[string]bool{
	"Summer Shell":        true,
	"Forageable":          true,
	"Treasure":            true,
	"Resource":            true,
	"Wild Equous":         true,
	"Rare Tree Drop":      true,
	"Uncharted Carpentry": true,
	"Uncharted Tailoring": true,
	"Rice Farming":        true,
	"Planted Tree":        true,
	"Bricks":              true,
	"Leather":             true,
	"Ore":                 true,
}

// eventRegionPlaceableIDs are the Hermit Crab traps from the same summer 2026
// region; the rest of the Traps group is permanent content.
var eventRegionPlaceableIDs = map[int]bool{
	1905291369: true, // Unset Hermit Crab Trap
	2070011221: true, // Baited Hermit Crab Trap
	634771701:  true, // Trapped Hermit Crab
}

// ignoredPlaceableTags are placeables whose appearance is already covered
// by spawn notifications, plus short-lived Firework; their placeable
// lifecycle notifications are redundant noise.
var ignoredPlaceableTags = map[string]bool{
	"Geode":              true,
	"Magnetic Rock":      true,
	"Tree Seed":          true,
	"Tree Stash":         true,
	"Trophy Fish":        true,
	"Ocean Fishing Fish": true,
	"Firework":           true,
}

// PlaceableGroupOrder lays out the filter by gameplay use: lure, traps and
// animals, farming and forestry, fishing, gathering, then other.
var PlaceableGroupOrder = []string{
	"Animal Lure", "Snap Trap", "Traps", "Tameable Animal",
	"Farmed Crop", "Plantable Tree",
	"Fishing Net", "Fishing Trap",
	"Sift", "Scholar's Surveyor",
	"Starlight Tailoring",
}

func placeableGroupRank(tag string) int {
	if i := slices.Index(PlaceableGroupOrder, tag); i >= 0 {
		return i
	}
	return len(PlaceableGroupOrder)
}

// PlaceableGroupName returns the tag's label in the current game language.
func (s *Static) PlaceableGroupName(tag string) string {
	if s != nil && s.PlaceableGroupLabels != nil {
		if label := s.PlaceableGroupLabels[tag]; label != "" {
			return label
		}
	}
	return tag
}

func (s *Static) placeableTag(id int) string {
	if s != nil {
		if tag := s.PlaceableTags[id]; tag != "" {
			return tag
		}
	}
	return "Other"
}

// PlaceableItemFor returns the filter row for one placeable id.
func (s *Static) PlaceableItemFor(id int) PlaceableItem {
	tag := s.placeableTag(id)
	it := PlaceableItem{ID: id, Tag: tag, GroupName: s.PlaceableGroupName(tag)}
	if s != nil {
		it.Name = s.Placeables[id]
		it.Tier = s.PlaceableTiers[id]
	}
	return it
}

// placeableFiltered reports whether id is a final-form placeable from a live
// region: descriptors that change into another placeable are intermediate
// forms, and retired event-region content is left out.
func (s *Static) placeableFiltered(id int) bool {
	if !s.PlaceableFinal[id] || eventRegionPlaceableIDs[id] {
		return false
	}
	tag := s.placeableTag(id)
	return !retiredPlaceableTags[tag] && !ignoredPlaceableTags[tag]
}

// PlaceableAlertable reports whether a finished placeable should produce a
// normal completion or expiry notification.
func (s *Static) PlaceableAlertable(id int) bool {
	return s != nil && s.placeableFiltered(id)
}

// PlaceableCareState reports whether id is a tameable-animal state that needs
// care rather than a normal growth notification.
func (s *Static) PlaceableCareState(id int) bool {
	if s == nil {
		return false
	}
	_, ok := s.PlaceableCare[id]
	return ok
}

// placeableCareRank orders tameable-animal rows by lifecycle: hungry,
// thirsty, sick, then completed animals.
func (s *Static) placeableCareRank(id int) int {
	if s != nil {
		if rank, ok := s.PlaceableCare[id]; ok {
			return rank
		}
	}
	return 4
}

// PlaceableItems returns the filter's final-form placeables, ordered by the
// deliberate group order, then tier and name. The names come from the current
// game-language view.
func (s *Static) PlaceableItems() []PlaceableItem {
	if s == nil {
		return nil
	}
	if s.cache != nil {
		s.cache.placeablesOnce.Do(func() { s.cache.placeables = s.placeableItems() })
		return s.cache.placeables
	}
	return s.placeableItems()
}

func (s *Static) placeableItems() []PlaceableItem {
	items := make([]PlaceableItem, 0, len(s.Placeables))
	for id, name := range s.Placeables {
		if name == "" || (!s.placeableFiltered(id) && !s.PlaceableCareState(id)) {
			continue
		}
		items = append(items, s.PlaceableItemFor(id))
	}
	slices.SortFunc(items, func(a, b PlaceableItem) int {
		ra, rb := placeableGroupRank(a.Tag), placeableGroupRank(b.Tag)
		if ra != rb {
			return ra - rb
		}
		if ra == len(PlaceableGroupOrder) {
			if c := strings.Compare(strings.ToLower(a.GroupName), strings.ToLower(b.GroupName)); c != 0 {
				return c
			}
			if c := strings.Compare(strings.ToLower(a.Tag), strings.ToLower(b.Tag)); c != 0 {
				return c
			}
		}
		if a.Tier != b.Tier {
			return a.Tier - b.Tier
		}
		if a.Tag == "Tameable Animal" && b.Tag == "Tameable Animal" {
			if ra, rb := s.placeableCareRank(a.ID), s.placeableCareRank(b.ID); ra != rb {
				return ra - rb
			}
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return a.ID - b.ID
	})
	return items
}
