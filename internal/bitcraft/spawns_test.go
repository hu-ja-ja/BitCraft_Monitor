package bitcraft

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func spawnTestStatic() *Static {
	s := newStatic()
	s.SpawnPlaceables = map[int]bool{
		543204533:  true, // Rough Gem Geode
		745670695:  true, // Simple Gem Geode
		312052764:  true, // Rough Magnetic Rock Chunk
		135703562:  true, // Simple Magnetic Rock Chunk
		900127194:  true, // Tiny Trask
		1977288076: true, // Briny Fleeing Fish
	}
	s.Placeables = map[int]string{
		543204533:  "Rough Gem Geode",
		745670695:  "Simple Gem Geode",
		312052764:  "Rough Magnetic Rock Chunk",
		135703562:  "Simple Magnetic Rock Chunk",
		900127194:  "Tiny Trask",
		1977288076: "Briny Fleeing Fish",
		226430448:  "Average Corven",
	}
	s.PlaceableTags = map[int]string{
		543204533:  "Geode",
		745670695:  "Geode",
		312052764:  "Magnetic Rock",
		135703562:  "Magnetic Rock",
		900127194:  "Trophy Fish",
		1977288076: "Ocean Fishing Fish",
	}
	s.PlaceableTiers = map[int]int{
		543204533:  1,
		745670695:  2,
		312052764:  1,
		135703562:  2,
		900127194:  1,
		1977288076: 1,
	}
	s.Resources = map[int]Resource{
		974225980: {Name: "Rough Gypsite Pit"},
		889481955: {Name: "Simple Gypsite Pit"},
	}
	s.Buildings = map[int]string{
		1829010548: "Basic Mud Hole",
		831323007:  "Simple Mud Hole",
		920357513:  "Peerless Mud Hole",
	}
	return s
}

func TestDetectSpawnsPersonalPlaceables(t *testing.T) {
	s := NewStore()
	st := spawnTestStatic()
	tracked := map[uint64]bool{7: true}
	insert := func(table string, r relay.Row) []Change {
		return s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: table, Inserts: []relay.Row{r}}}})
	}

	ev := DetectSpawns(insert("placeable_state", row(
		"entity_id", 500, "owner_entity_id", 7, "placeable_id", 543204533,
	)), st, tracked)
	if len(ev) != 1 || ev[0].Kind != EventSpawn || ev[0].Spawn.Type != SpawnPlaceable ||
		ev[0].Spawn.ID != 543204533 || ev[0].Spawn.Group != "Geode" ||
		ev[0].EntityID != 500 || ev[0].AccountID != 7 {
		t.Fatalf("geode spawn = %+v", ev)
	}

	ev = DetectSpawns(insert("placeable_state", row(
		"entity_id", 501, "owner_entity_id", 7, "placeable_id", 312052764,
	)), st, tracked)
	if len(ev) != 1 || ev[0].Spawn.Group != "Magnetic Rock" {
		t.Fatalf("magnetic spawn = %+v", ev)
	}

	ev = DetectSpawns(insert("placeable_state", row(
		"entity_id", 502, "owner_entity_id", 7, "placeable_id", 900127194,
	)), st, tracked)
	if len(ev) != 1 || ev[0].Spawn.Group != "Trophy Fish" || ev[0].Spawn.ID != 900127194 {
		t.Fatalf("trophy spawn = %+v", ev)
	}

	ev = DetectSpawns(insert("placeable_state", row(
		"entity_id", 503, "owner_entity_id", 7, "placeable_id", 1977288076,
	)), st, tracked)
	if len(ev) != 1 || ev[0].Spawn.Group != "Ocean Fishing Fish" {
		t.Fatalf("ocean fish spawn = %+v", ev)
	}

	// Another player's personal spawn, non-spawn placeables, and row updates
	// are not new spawns for tracked accounts.
	otherOwner := row("entity_id", 504, "owner_entity_id", 9, "placeable_id", 543204533)
	laterTrophy := row("entity_id", 505, "owner_entity_id", 7, "placeable_id", 226430448)
	if ev := DetectSpawns(insert("placeable_state", otherOwner), st, tracked); len(ev) != 0 {
		t.Fatalf("untracked owner spawn = %+v", ev)
	}
	if ev := DetectSpawns(insert("placeable_state", laterTrophy), st, tracked); len(ev) != 0 {
		t.Fatalf("trophy growth spawn = %+v", ev)
	}
	updated := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "placeable_state",
		Inserts: []relay.Row{row("entity_id", 500, "owner_entity_id", 7, "placeable_id", 543204533, "direction_index", 1)},
	}}})
	if len(DetectSpawns(updated, st, tracked)) != 0 {
		t.Fatal("placeable update reported as spawn")
	}
}

func TestDetectSpawnsWaitsForSpawnData(t *testing.T) {
	s := NewStore()
	tracked := map[uint64]bool{7: true}
	rowInsert := row("entity_id", 500, "owner_entity_id", 7, "placeable_id", 543204533)
	// Before the spawn metadata loads, a tracked personal placeable insert is
	// queued as a candidate; shared spawns still work without the metadata.
	changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "placeable_state", Inserts: []relay.Row{rowInsert},
	}}})
	ev := DetectSpawns(changes, &Static{}, tracked)
	if len(ev) != 1 || ev[0].Kind != EventSpawn || ev[0].Spawn.Type != SpawnPlaceable || ev[0].Spawn.ID != 543204533 {
		t.Fatalf("unloaded spawn metadata events = %+v", ev)
	}
	// Once loaded, only real extraction spawns resolve; ordinary placeables
	// are dropped.
	st := spawnTestStatic()
	if ref, ok := st.PersonalSpawnRef(543204533); !ok || ref.Group != "Geode" {
		t.Fatalf("resolved spawn = %+v, %v", ref, ok)
	}
	if _, ok := st.PersonalSpawnRef(226430448); ok {
		t.Fatal("ordinary placeable resolved as a spawn")
	}
}

func TestDetectSpawnsGypsitePit(t *testing.T) {
	st := spawnTestStatic()
	tracked := map[uint64]bool{7: true}
	extract := Change{
		Table:  "player_action_state",
		Key:    1,
		Before: row("auto_id", 1, "entity_id", 7, "action_type", enum(ActionExtract), "target", []any{json.Number("0"), json.Number("900")}),
		After:  row("auto_id", 1, "entity_id", 7, "action_type", enum(0)),
	}
	inactivePit := Change{
		Table: "resource_state",
		Key:   5000,
		After: row("entity_id", 5000, "resource_id", 938536485),
	}
	ev := DetectSpawns([]Change{extract, inactivePit}, st, tracked)
	if len(ev) != 1 || ev[0].Kind != EventSpawn || ev[0].Spawn.Type != SpawnResource ||
		ev[0].Spawn.ID != 974225980 || ev[0].Spawn.Group != "gypsite_pit" ||
		ev[0].EntityID != 5000 || ev[0].AccountID != 7 {
		t.Fatalf("gypsite spawn = %+v", ev)
	}
	if ev := DetectSpawns([]Change{inactivePit}, st, tracked); len(ev) != 0 {
		t.Fatalf("gypsite without tracked extractor = %+v", ev)
	}
	activePit := Change{Table: "resource_state", Key: 5001, After: row("entity_id", 5001, "resource_id", 974225980)}
	if ev := DetectSpawns([]Change{extract, activePit}, st, tracked); len(ev) != 0 {
		t.Fatalf("active gypsite growth = %+v", ev)
	}
	otherAction := Change{
		Table:  "player_action_state",
		Key:    1,
		Before: row("auto_id", 1, "entity_id", 7, "action_type", enum(ActionAttack)),
		After:  row("auto_id", 1, "entity_id", 7, "action_type", enum(0)),
	}
	if ev := DetectSpawns([]Change{otherAction, inactivePit}, st, tracked); len(ev) != 0 {
		t.Fatalf("gypsite from non-extract action = %+v", ev)
	}
}

func TestDetectSpawnsMudHole(t *testing.T) {
	st := spawnTestStatic()
	tracked := map[uint64]bool{7: true}
	extract := Change{
		Table:  "player_action_state",
		Key:    1,
		Before: row("auto_id", 1, "entity_id", 7, "action_type", enum(ActionExtract)),
	}
	hole := Change{
		Table: "building_state",
		Key:   6000,
		After: row("entity_id", 6000, "building_description_id", 920357513),
	}
	ev := DetectSpawns([]Change{extract, hole}, st, tracked)
	if len(ev) != 1 || ev[0].Kind != EventSpawn || ev[0].Spawn.Type != SpawnBuilding ||
		ev[0].Spawn.ID != 920357513 || ev[0].Spawn.Group != "mud_hole" ||
		ev[0].EntityID != 6000 || ev[0].AccountID != 7 {
		t.Fatalf("mud hole spawn = %+v", ev)
	}
	if ev := DetectSpawns([]Change{hole}, st, tracked); len(ev) != 0 {
		t.Fatalf("mud hole without tracked extractor = %+v", ev)
	}
}

func TestLocalizedSpawnLabels(t *testing.T) {
	base := spawnTestStatic()
	if got := base.SpawnGroupName("Geode"); got != "Gem Geodes" {
		t.Fatalf("default geode label = %q", got)
	}
	tr := map[string]string{
		"Rough Gem Geode":            "粗製の宝石の晶洞",
		"Simple Gem Geode":           "簡素な宝石の晶洞",
		"Rough Magnetic Rock Chunk":  "粗製の磁石岩の塊",
		"Simple Magnetic Rock Chunk": "簡素な磁石岩の塊",
		"Trophy Fish":                "トロフィーフィッシュ",
		"Rough Gypsite Pit":          "粗製の石膏石の採掘坑",
		"Simple Gypsite Pit":         "簡素な石膏石の採掘坑",
		"Basic Mud Hole":             "初級の泥穴",
		"Simple Mud Hole":            "簡素な泥穴",
		"Peerless Mud Hole":          "無比の泥穴",
		"Ocean Fishing Fish":         "海釣りの魚",
	}
	loc := base.Localized(func(s string) string {
		if v, ok := tr[s]; ok {
			return v
		}
		return s
	})
	want := map[string]string{
		"Geode":              "宝石の晶洞",
		"Magnetic Rock":      "磁石岩の塊",
		"Trophy Fish":        "トロフィーフィッシュ",
		"gypsite_pit":        "石膏石の採掘坑",
		"mud_hole":           "泥穴",
		"Ocean Fishing Fish": "海釣りの魚",
	}
	for group, label := range want {
		if got := loc.SpawnGroupName(group); got != label {
			t.Fatalf("localized %s label = %q, want %q", group, got, label)
		}
	}
	if got := base.SpawnGroupName("Geode"); got != "Gem Geodes" {
		t.Fatalf("localizing changed the base labels: %q", got)
	}
	if got := loc.SpawnGroupName("Ocean Fishing Fish"); got != tr["Ocean Fishing Fish"] {
		t.Fatalf("extra group label = %q", got)
	}
}

func TestSpawnItems(t *testing.T) {
	st := spawnTestStatic()
	items := st.SpawnItems()
	if len(items) != 11 {
		t.Fatalf("items = %d: %+v", len(items), items)
	}
	// Core groups come first, then the extra tag group.
	if items[0].Ref.Group != "Geode" || items[0].Tier != 1 || items[1].Tier != 2 {
		t.Fatalf("geode order = %+v", items[:2])
	}
	var groups []string
	for _, item := range items {
		if len(groups) == 0 || groups[len(groups)-1] != item.Ref.Group {
			groups = append(groups, item.Ref.Group)
		}
	}
	wantGroups := []string{"Geode", "Magnetic Rock", "gypsite_pit", "mud_hole", "Trophy Fish", "Ocean Fishing Fish"}
	if strings.Join(groups, ",") != strings.Join(wantGroups, ",") {
		t.Fatalf("groups = %v, want %v", groups, wantGroups)
	}
	if got := items[2].Ref.Key(); got != "placeable:312052764" {
		t.Fatalf("magnetic key = %q", got)
	}
	if got := items[4].Ref.Key(); got != "resource:974225980" || items[4].Tier != 1 {
		t.Fatalf("gypsite item = %+v", items[4])
	}
	if got := items[9].Ref.Key(); got != "placeable:900127194" {
		t.Fatalf("trophy key = %q", got)
	}
	if got := items[10].Ref.Key(); got != "placeable:1977288076" {
		t.Fatalf("ocean fish item = %+v", items[10])
	}
	for _, item := range items {
		if item.Ref.Key() == "building:920357513" && item.Tier != 6 {
			t.Fatalf("mud hole item = %+v", item)
		}
	}
}

func TestRetiredSpawnGroupsExcluded(t *testing.T) {
	st := spawnTestStatic()
	retired := []struct {
		id   int
		name string
		tag  string
	}{
		{93587045, "Common Scallop", "Summer Shell"},
		{1637541577, "Sea Glass", "Forageable"},
		{1857786217, "Uncharted Treasure", "Treasure"},
		{33531245, "Calm Standard Equous", "Wild Equous"},
	}
	for _, r := range retired {
		st.SpawnPlaceables[r.id] = true
		st.Placeables[r.id] = r.name
		st.PlaceableTags[r.id] = r.tag
	}
	for _, item := range st.SpawnItems() {
		for _, r := range retired {
			if item.Ref.ID == r.id {
				t.Fatalf("retired spawn %s still listed", r.name)
			}
		}
	}
	s := NewStore()
	for _, r := range retired {
		changes := s.Apply(relay.Batch{Tables: []relay.TableUpdate{{
			Table:   "placeable_state",
			Inserts: []relay.Row{row("entity_id", 700+r.id, "owner_entity_id", 7, "placeable_id", r.id)},
		}}})
		if ev := DetectSpawns(changes, st, map[uint64]bool{7: true}); len(ev) != 0 {
			t.Fatalf("retired spawn %s detected: %+v", r.name, ev)
		}
	}
}

func TestCommonNameBase(t *testing.T) {
	cases := []struct {
		name  string
		names []string
		want  string
	}{
		{
			"jp geode",
			[]string{"粗製の宝石の晶洞", "簡素な宝石の晶洞", "頑丈な宝石の晶洞", "上質な宝石の晶洞"},
			"宝石の晶洞",
		},
		{
			"de geode",
			[]string{"Grobe Edelsteingeode", "Einfache Edelsteingeode", "Stabile Edelsteingeode", "Feine Edelsteingeode"},
			"Edelsteingeode",
		},
		{
			"es geode",
			[]string{"Geoda de gemas tosca", "Geoda de gemas simple", "Geoda de gemas robusta"},
			"Geoda de gemas",
		},
		{
			"fr geode",
			[]string{"Géode de gemmes brute", "Géode de gemmes simple", "Géode de gemmes robuste"},
			"Géode de gemmes",
		},
		{
			"pl gypsite",
			[]string{"Wyrobisko topornego gipsytu", "Wyrobisko prostego gipsytu", "Wyrobisko solidnego gipsytu"},
			"Wyrobisko gipsytu",
		},
		{
			"ru gypsite",
			[]string{"Карьер грубого гипсита", "Карьер простого гипсита", "Карьер прочного гипсита"},
			"Карьер гипсита",
		},
		{
			"zh-Hans mud hole",
			[]string{"基础泥坑", "简单泥坑", "结实泥坑"},
			"泥坑",
		},
	}
	for _, tc := range cases {
		if got := commonNameBase(tc.names); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSpawnQueriesFollowFetch(t *testing.T) {
	h := testHub([]Account{{EntityID: 7, Region: 14}})
	r := fetchFixture(h, Fetch{})
	q := strings.Join(r.queries(), "\n")
	if strings.Contains(q, "building_description_id = 567568259") || strings.Contains(q, "resource_id = 45429119") {
		t.Fatalf("spawn filters queried with spawns off: %s", q)
	}

	r = fetchFixture(h, Fetch{Spawns: true})
	q = strings.Join(r.queries(), "\n")
	for _, want := range []string{
		"SELECT * FROM resource_state WHERE resource_id = 45429119 OR",
		"SELECT * FROM building_state WHERE building_description_id = 567568259 OR",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("spawn query missing %q: %s", want, q)
		}
	}

	// Asset-only regions hold no live account, so they do not ask for shared
	// spawn rows.
	asset := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{})
	asset.store = NewStore()
	if q := strings.Join(asset.queries(), "\n"); strings.Contains(q, "building_description_id = 567568259") {
		t.Fatalf("asset region queried shared spawns: %s", q)
	}
}
