package bitcraft

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// SpawnType is the kind of descriptor row a spawn refers to.
type SpawnType int

const (
	SpawnPlaceable SpawnType = iota
	SpawnResource
	SpawnBuilding
)

var spawnTypePrefixes = [...]string{"placeable", "resource", "building"}

// SpawnRef identifies one alertable spawn and the group it belongs to.
type SpawnRef struct {
	Type  SpawnType
	ID    int
	Group string
}

// Key is the stable filter key stored in the configuration.
func (r SpawnRef) Key() string {
	if r.Type < 0 || int(r.Type) >= len(spawnTypePrefixes) {
		return "spawn:" + strconv.Itoa(r.ID)
	}
	return spawnTypePrefixes[r.Type] + ":" + strconv.Itoa(r.ID)
}

// GroupKey silences or alerts every item in the spawn's group.
func (r SpawnRef) GroupKey() string { return "group:" + r.Group }

// SpawnItem is one row of the spawn filter list.
type SpawnItem struct {
	Ref       SpawnRef
	Name      string
	GroupName string
	Tier      int
}

// Key is the item's stable filter key.
func (it SpawnItem) Key() string { return it.Ref.Key() }

// Group is the group the item belongs to in the filter list.
func (it SpawnItem) Group() string { return it.Ref.Group }

// GroupKey is the group's filter key.
func (it SpawnItem) GroupKey() string { return it.Ref.GroupKey() }

// The Gypsite Pit ids map each inactive pit (the spawn event) to its active
// counterpart (the harvestable pit shown in the filter list).
var gypsitePits = map[int]int{
	938536485:  974225980,  // Inactive Rough -> Rough
	1450830612: 889481955,  // Inactive Simple -> Simple
	45429119:   640884139,  // Inactive Infused -> Infused
	93502474:   1999373592, // Inactive Fine -> Fine
	1997096210: 1644972108, // Inactive Exquisite -> Exquisite
	214913961:  1324294934, // Inactive Peerless -> Peerless
	1047539391: 100197889,  // Inactive Ornate -> Ornate
	100555377:  1536772145, // Inactive Pristine -> Pristine
	1333399073: 60513246,   // Inactive Magnificent -> Magnificent
	209048760:  1636401484, // Inactive Flawless -> Flawless
}

var gypsiteTiers = map[int]int{
	974225980:  1,
	889481955:  2,
	640884139:  3,
	1999373592: 4,
	1644972108: 5,
	1324294934: 6,
	100197889:  7,
	1536772145: 8,
	60513246:   9,
	1636401484: 10,
}

var spawnBuildings = map[int]bool{
	1829010548: true, // Basic Mud Hole
	831323007:  true, // Simple Mud Hole
	2081797170: true, // Sturdy Mud Hole
	1016042945: true, // Fine Mud Hole
	922169463:  true, // Exquisite Mud Hole
	920357513:  true, // Peerless Mud Hole
	1858602824: true, // Ornate Mud Hole
	1385132431: true, // Pristine Mud Hole
	567568259:  true, // Magnificent Mud Hole
	1726224479: true, // Flawless Mud Hole
}

var mudHoleTiers = map[int]int{
	1829010548: 1,
	831323007:  2,
	2081797170: 3,
	1016042945: 4,
	922169463:  5,
	920357513:  6,
	1858602824: 7,
	1385132431: 8,
	567568259:  9,
	1726224479: 10,
}

const (
	spawnGroupGypsite = "gypsite_pit"
	spawnGroupMudHole = "mud_hole"
)

// spawnGroupDefaults are the English labels for the fixed groups used until
// the game language is loaded.
var spawnGroupDefaults = map[string]string{
	"Geode":           "Gem Geodes",
	"Magnetic Rock":   "Magnetic Rocks",
	"Trophy Fish":     "Trophy Fish",
	spawnGroupGypsite: "Gypsite Pits",
	spawnGroupMudHole: "Mud Holes",
}

// spawnLabelSources are the base-tier game names used when the tier names are
// not available to derive a common category name.
var spawnLabelSources = map[string]string{
	"Geode":           "Rough Gem Geode",
	"Magnetic Rock":   "Rough Magnetic Rock Chunk",
	"Trophy Fish":     "Trophy Fish",
	spawnGroupGypsite: "Rough Gypsite Pit",
	spawnGroupMudHole: "Basic Mud Hole",
}

func spawnResourceIDs() []uint64 {
	ids := make([]uint64, 0, len(gypsitePits))
	for id := range gypsitePits {
		ids = append(ids, uint64(id))
	}
	slices.Sort(ids)
	return ids
}

func spawnBuildingIDs() []uint64 {
	ids := make([]uint64, 0, len(spawnBuildings))
	for id := range spawnBuildings {
		ids = append(ids, uint64(id))
	}
	slices.Sort(ids)
	return ids
}

// SpawnDataReady reports whether the spawn metadata needed to classify
// personal placeable spawns has been loaded.
func (s *Static) SpawnDataReady() bool {
	return s != nil && len(s.SpawnPlaceables) > 0
}

// PersonalSpawnRef resolves a placeable to a personal spawn reference when it
// is a live extraction spawn.
func (s *Static) PersonalSpawnRef(id int) (SpawnRef, bool) {
	if !s.spawnPlaceable(id) {
		return SpawnRef{}, false
	}
	group := s.PlaceableTags[id]
	if group == "" {
		group = "Other"
	}
	return SpawnRef{Type: SpawnPlaceable, ID: id, Group: group}, true
}

// SpawnGroupName returns group's label in the current game language.
func (s *Static) SpawnGroupName(group string) string {
	if s != nil && s.SpawnGroupLabels != nil {
		if label := s.SpawnGroupLabels[group]; label != "" {
			return label
		}
	}
	if label := spawnGroupDefaults[group]; label != "" {
		return label
	}
	return group
}

// SpawnItems returns every spawn shown by the filter, ordered by group, tier
// and name. The names come from the current game-language view.
func (s *Static) SpawnItems() []SpawnItem {
	if s == nil {
		return nil
	}
	var items []SpawnItem
	for id := range s.SpawnPlaceables {
		if !s.spawnPlaceable(id) {
			continue
		}
		name := s.Placeables[id]
		if name == "" {
			continue
		}
		group := s.PlaceableTags[id]
		if group == "" {
			group = "Other"
		}
		items = append(items, SpawnItem{
			Ref:       SpawnRef{Type: SpawnPlaceable, ID: id, Group: group},
			Name:      name,
			GroupName: s.SpawnGroupName(group),
			Tier:      s.PlaceableTiers[id],
		})
	}
	for _, active := range gypsitePits {
		name := s.Resources[active].Name
		if name == "" {
			continue
		}
		items = append(items, SpawnItem{
			Ref:       SpawnRef{Type: SpawnResource, ID: active, Group: spawnGroupGypsite},
			Name:      name,
			GroupName: s.SpawnGroupName(spawnGroupGypsite),
			Tier:      gypsiteTiers[active],
		})
	}
	for id := range spawnBuildings {
		name := s.Buildings[id]
		if name == "" {
			continue
		}
		items = append(items, SpawnItem{
			Ref:       SpawnRef{Type: SpawnBuilding, ID: id, Group: spawnGroupMudHole},
			Name:      name,
			GroupName: s.SpawnGroupName(spawnGroupMudHole),
			Tier:      mudHoleTiers[id],
		})
	}
	slices.SortFunc(items, compareSpawnItems)
	return items
}

func compareSpawnItems(a, b SpawnItem) int {
	if a.Ref.Group != b.Ref.Group {
		ra, rb := spawnGroupRank(a.Ref.Group), spawnGroupRank(b.Ref.Group)
		if ra != rb {
			if ra < rb {
				return -1
			}
			return 1
		}
		if a.Ref.Group < b.Ref.Group {
			return -1
		}
		return 1
	}
	if a.Tier != b.Tier {
		if a.Tier < b.Tier {
			return -1
		}
		return 1
	}
	if a.Name != b.Name {
		if a.Name < b.Name {
			return -1
		}
		return 1
	}
	return 0
}

// spawnGroupOrder lays out the filter by related gathering sources:
// mining, forestry, foraging/world spawns, fishing and taming.
var spawnGroupOrder = []string{
	"Geode", "Magnetic Rock", "Ore",
	"Tree Stash", "Tree Seed", "Rare Tree Drop",
	spawnGroupGypsite, spawnGroupMudHole,
	"Trophy Fish", "Ocean Fishing Fish",
}

// retiredSpawnGroups are tags still present on extraction recipes in the
// static data, but tied to event regions (Summer Shell) or the removed
// Uncharted Islands (Beach Sand forageables and treasure) that no longer
// spawn in the live game.
var retiredSpawnGroups = map[string]bool{
	"Summer Shell": true,
	"Forageable":   true,
	"Treasure":     true,
	"Wild Equous":  true,
}

// spawnPlaceable reports whether id is a live, alertable extraction spawn.
func (s *Static) spawnPlaceable(id int) bool {
	if s == nil || !s.SpawnPlaceables[id] {
		return false
	}
	return !retiredSpawnGroups[s.PlaceableTags[id]]
}

// labelDerivedGroups are the groups whose labels come from their translated
// tier names instead of the game's tag text.
var labelDerivedGroups = []string{"Geode", "Magnetic Rock", "Trophy Fish", spawnGroupGypsite, spawnGroupMudHole}

func spawnGroupRank(group string) int {
	if i := slices.Index(spawnGroupOrder, group); i >= 0 {
		return i
	}
	return len(spawnGroupOrder)
}

// localizedSpawnLabels derives each filter group's label in the current game
// language from its translated resource names, leaving tier adjectives out.
func (s *Static) localizedSpawnLabels(tr func(string) string) map[string]string {
	out := make(map[string]string, len(spawnGroupDefaults)+8)
	for _, group := range labelDerivedGroups {
		if group == "Trophy Fish" {
			out[group] = tr(spawnLabelSources[group])
			continue
		}
		var names []string
		switch group {
		case "Geode", "Magnetic Rock":
			for id := range s.SpawnPlaceables {
				if !s.spawnPlaceable(id) {
					continue
				}
				if s.PlaceableTags[id] == group {
					if name := s.Placeables[id]; name != "" {
						names = append(names, tr(name))
					}
				}
			}
		case spawnGroupGypsite:
			for _, active := range gypsitePits {
				if name := s.Resources[active].Name; name != "" {
					names = append(names, tr(name))
				}
			}
		case spawnGroupMudHole:
			for id := range spawnBuildings {
				if name := s.Buildings[id]; name != "" {
					names = append(names, tr(name))
				}
			}
		}
		slices.Sort(names)
		label := commonNameBase(names)
		if label == "" {
			label = tr(spawnLabelSources[group])
		}
		out[group] = label
	}
	for id := range s.SpawnPlaceables {
		if !s.spawnPlaceable(id) {
			continue
		}
		group := s.PlaceableTags[id]
		if group == "" || slices.Contains(labelDerivedGroups, group) {
			continue
		}
		if _, ok := out[group]; !ok {
			out[group] = tr(group)
		}
	}
	return out
}

// DetectSpawns turns one transaction's row changes into spawn alerts for the
// tracked accounts. Only new rows count: updates, deletes and snapshots do not.
func DetectSpawns(changes []Change, st *Static, tracked map[uint64]bool) []Event {
	var events []Event
	var extractor uint64
	actor := func() uint64 {
		if extractor == 0 {
			extractor = trackedExtractActor(changes, tracked)
		}
		return extractor
	}
	for _, ch := range changes {
		if ch.Before != nil || ch.After == nil {
			continue
		}
		switch ch.Table {
		case "placeable_state":
			placeableID, ok := relay.ToInt(ch.After["placeable_id"])
			if !ok {
				continue
			}
			owner, ok := relay.ToUint64(ch.After["owner_entity_id"])
			if !ok || !tracked[owner] {
				continue
			}
			var ref SpawnRef
			if st.SpawnDataReady() {
				resolved, ok := st.PersonalSpawnRef(placeableID)
				if !ok {
					continue
				}
				ref = resolved
			} else {
				// Classify once the spawn metadata loads.
				ref = SpawnRef{Type: SpawnPlaceable, ID: placeableID}
			}
			events = append(events, Event{
				Kind:      EventSpawn,
				Spawn:     ref,
				EntityID:  ch.Key,
				AccountID: owner,
			})
		case "resource_state":
			resourceID, ok := relay.ToInt(ch.After["resource_id"])
			if !ok {
				continue
			}
			active, ok := gypsitePits[resourceID]
			if !ok {
				continue
			}
			owner := actor()
			if owner == 0 {
				continue
			}
			events = append(events, Event{
				Kind:      EventSpawn,
				Spawn:     SpawnRef{Type: SpawnResource, ID: active, Group: spawnGroupGypsite},
				EntityID:  ch.Key,
				AccountID: owner,
			})
		case "building_state":
			descID, ok := relay.ToInt(ch.After["building_description_id"])
			if !ok || !spawnBuildings[descID] {
				continue
			}
			owner := actor()
			if owner == 0 {
				continue
			}
			events = append(events, Event{
				Kind:      EventSpawn,
				Spawn:     SpawnRef{Type: SpawnBuilding, ID: descID, Group: spawnGroupMudHole},
				EntityID:  ch.Key,
				AccountID: owner,
			})
		}
	}
	return events
}

// trackedExtractActor returns the tracked account whose extract action is part
// of the transaction. A shared spawn is reported only when its trigger came
// from one of the tracked accounts.
func trackedExtractActor(changes []Change, tracked map[uint64]bool) uint64 {
	for _, ch := range changes {
		if ch.Table != "player_action_state" {
			continue
		}
		for _, row := range []relay.Row{ch.After, ch.Before} {
			if row == nil {
				continue
			}
			if action, _ := relay.EnumIndex(row["action_type"]); action != ActionExtract {
				continue
			}
			if owner, ok := relay.ToUint64(row["entity_id"]); ok && tracked[owner] {
				return owner
			}
		}
	}
	return 0
}

// commonNameBase returns the shared part of a set of tier names with their
// differing tier adjectives removed: the common prefix for languages that put
// the adjective last, the common suffix for languages that put it first, or
// the two fragments joined when inflection splits the base phrase.
func commonNameBase(names []string) string {
	if len(names) < 2 {
		return ""
	}
	pre := trimPrefixWord(commonPrefix(names))
	suf := trimSuffixWord(commonSuffix(names))
	if len([]rune(pre)) < 2 {
		pre = ""
	}
	if len([]rune(suf)) < 2 {
		suf = ""
	}
	var label string
	switch {
	case pre != "" && suf != "":
		if strings.Contains(pre, suf) {
			label = pre
		} else if strings.Contains(suf, pre) {
			label = suf
		} else {
			label = pre + " " + suf
		}
	case pre != "":
		label = pre
	case suf != "":
		label = suf
	default:
		return ""
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	r := []rune(label)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func commonPrefix(names []string) string {
	runes := []rune(names[0])
	for _, name := range names[1:] {
		other := []rune(name)
		n := min(len(runes), len(other))
		i := 0
		for i < n && runes[i] == other[i] {
			i++
		}
		runes = runes[:i]
		if len(runes) == 0 {
			return ""
		}
	}
	return string(runes)
}

func commonSuffix(names []string) string {
	reversed := make([]string, len(names))
	for i, name := range names {
		r := []rune(name)
		slices.Reverse(r)
		reversed[i] = string(r)
	}
	r := []rune(commonPrefix(reversed))
	slices.Reverse(r)
	return string(r)
}

func trimPrefixWord(s string) string {
	if i := strings.LastIndexAny(s, " \t-_,.;:"); i >= 0 {
		s = s[:i]
	}
	return strings.Trim(s, " \t-_,.;:")
}

func trimSuffixWord(s string) string {
	if i := strings.IndexAny(s, " \t-_,.;:"); i >= 0 {
		s = s[i+1:]
	}
	return strings.Trim(s, " \t-_,.;:")
}
