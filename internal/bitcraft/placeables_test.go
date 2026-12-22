package bitcraft

import "testing"

func TestPlaceableItemsOrderAndLabels(t *testing.T) {
	st := &Static{
		Placeables: map[int]string{
			1:         "Growing Tomato",
			2:         "Grown Tomato",
			3:         "Mature Maple Tree",
			4:         "",
			5:         "Full Lobster Trap",
			6:         "Rough Gem Geode",
			7:         "Basic Tropical Rice Plant",
			8:         "Finished Brick",
			9:         "Dried Boots",
			10:        "Sparkstone Ore Chunk",
			634771701: "Trapped Hermit Crab",
		},
		PlaceableTags: map[int]string{
			1: "Farmed Crop", 2: "Farmed Crop", 3: "Plantable Tree",
			5: "Fishing Trap", 6: "Geode", 7: "Rice Farming", 8: "Bricks",
			9: "Leather", 10: "Ore", 634771701: "Traps",
		},
		PlaceableTiers: map[int]int{1: 2, 2: 1, 3: 1, 5: 1, 6: 1, 7: 1, 8: 1, 9: 1, 10: 1, 634771701: 1},
		PlaceableFinal: map[int]bool{2: true, 3: true, 5: true, 6: true, 7: true, 8: true, 9: true, 10: true, 634771701: true},
		PlaceableGroupLabels: map[string]string{
			"Farmed Crop": "栽培作物", "Plantable Tree": "植えられる木", "Fishing Trap": "釣り罠", "Geode": "晶洞",
		},
	}
	items := st.PlaceableItems()
	// Intermediate, retired event-region, spawn-only and Hermit Crab entries are left out.
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].ID != 2 || items[0].Tag != "Farmed Crop" || items[0].GroupName != "栽培作物" {
		t.Fatalf("first item = %+v", items[0])
	}
	if items[1].ID != 3 || items[1].Tag != "Plantable Tree" || items[2].ID != 5 || items[2].Tag != "Fishing Trap" {
		t.Fatalf("group order = %+v", items)
	}
	if items[0].Key() != "placeable:2" || items[0].Group() != "Farmed Crop" || items[0].GroupKey() != "group:Farmed Crop" {
		t.Fatalf("keys = %q %q %q", items[0].Key(), items[0].Group(), items[0].GroupKey())
	}
	if got := st.PlaceableGroupName("Farmed Crop"); got != "栽培作物" {
		t.Fatalf("group name = %q", got)
	}
	if got := st.PlaceableGroupName("Unknown"); got != "Unknown" {
		t.Fatalf("fallback group name = %q", got)
	}
	missing := st.PlaceableItemFor(99)
	if missing.Tag != "Other" || missing.GroupKey() != "group:Other" {
		t.Fatalf("missing item = %+v", missing)
	}
	if got := (*Static)(nil).PlaceableItems(); got != nil {
		t.Fatalf("nil static items = %+v", got)
	}
}

func TestPlaceableCareAndAlertable(t *testing.T) {
	st := &Static{
		Placeables:     map[int]string{1: "Grown Tomato", 2: "Hungry Sagi Bird", 3: "Geode"},
		PlaceableTags:  map[int]string{1: "Farmed Crop", 2: "Tameable Animal", 3: "Geode"},
		PlaceableFinal: map[int]bool{1: true, 2: false, 3: true},
		PlaceableCare:  map[int]int{2: 1},
	}
	if !st.PlaceableAlertable(1) {
		t.Fatal("final placeable not alertable")
	}
	if st.PlaceableAlertable(2) || st.PlaceableAlertable(3) {
		t.Fatal("care or spawn-only placeable alertable")
	}
	if !st.PlaceableCareState(2) || st.PlaceableCareState(1) {
		t.Fatal("care state mismatch")
	}
	if got := st.PlaceableItemFor(2); got.Tag != "Tameable Animal" || got.GroupKey() != "group:Tameable Animal" {
		t.Fatalf("care item = %+v", got)
	}
	items := st.PlaceableItems()
	if len(items) != 2 || items[0].ID != 2 || items[0].Tag != "Tameable Animal" || items[1].ID != 1 {
		t.Fatalf("items = %+v", items)
	}
}

func TestPlaceableTameableOrderFollowsTierAndFlow(t *testing.T) {
	st := &Static{
		Placeables: map[int]string{
			1: "Hungry Sagi Bird",
			2: "Thirsty Sagi Bird",
			3: "Sick Sagi Bird",
			4: "Domesticated Sagi Bird",
			5: "Hungry Nubi Goat",
			6: "Domesticated Nubi Goat",
		},
		PlaceableTags: map[int]string{
			1: "Tameable Animal", 2: "Tameable Animal", 3: "Tameable Animal",
			4: "Tameable Animal", 5: "Tameable Animal", 6: "Tameable Animal",
		},
		PlaceableTiers: map[int]int{1: 1, 2: 1, 3: 1, 4: 1, 5: 2, 6: 2},
		PlaceableFinal: map[int]bool{4: true, 6: true},
		PlaceableCare:  map[int]int{1: 1, 2: 2, 3: 3, 5: 1},
	}
	items := st.PlaceableItems()
	want := []int{1, 2, 3, 4, 5, 6}
	if len(items) != len(want) {
		t.Fatalf("items = %+v", items)
	}
	for i, id := range want {
		if items[i].ID != id {
			t.Fatalf("order = %+v, want ids %v", items, want)
		}
	}
}
