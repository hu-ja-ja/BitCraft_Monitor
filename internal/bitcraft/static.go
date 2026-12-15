package bitcraft

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Stack is one item or cargo stack in a recipe.
type Stack struct {
	ItemType int `json:"item_type"`
	ItemID   int `json:"item_id"`
	Quantity int `json:"quantity"`
}

// Recipe is the trimmed recipe data the monitor needs.
type Recipe struct {
	ID      int     `json:"id"`
	Name    string  `json:"name"`
	Time    float64 `json:"time"`
	Actions int     `json:"actions"`
	Outputs []Stack `json:"outputs,omitempty"`
	Inputs  []Stack `json:"inputs,omitempty"`
}

// Resource is the trimmed resource node data.
type Resource struct {
	Name      string  `json:"name"`
	MaxHealth float64 `json:"max_health"`
}

// Construction is one building construction recipe.
type Construction struct {
	Name       string `json:"name"`
	Actions    int    `json:"actions"`
	BuildingID int    `json:"building_id,omitempty"`
}

// BuffStat is one effect of a buff.
type BuffStat struct {
	Type    int     `json:"type"`
	Value   float64 `json:"value"`
	Percent bool    `json:"percent"`
}

// Buff categories for notification settings. The game names its buff types
// ("Food Buffs", "Elixir", ...); these groups fold those types into a short,
// stable list.
type BuffCategory string

const (
	BuffCategoryFood   BuffCategory = "food"
	BuffCategoryPotion BuffCategory = "potion"
	BuffCategoryElixir BuffCategory = "elixir"
	BuffCategoryWork   BuffCategory = "work"
	BuffCategoryCombat BuffCategory = "combat"
	BuffCategoryDebuff BuffCategory = "debuff"
	BuffCategoryOther  BuffCategory = "other"

	BuffCategoryCount = 7
)

// BuffCategories is the display and settings order.
var BuffCategories = [BuffCategoryCount]BuffCategory{
	BuffCategoryFood, BuffCategoryElixir, BuffCategoryPotion,
	BuffCategoryWork, BuffCategoryCombat, BuffCategoryDebuff, BuffCategoryOther,
}

// ClassifyBuff assigns a buff to one notification category from its game
// buff type name, falling back to the buff's own name when type data is absent.
func ClassifyBuff(name, typeName string, beneficial bool) BuffCategory {
	if !beneficial {
		return BuffCategoryDebuff
	}
	hay := strings.ToLower(typeName + " " + name)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(hay, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("food", "tea", "stash", "pie", "fruit", "soup"):
		return BuffCategoryFood
	case has("potion", "antidote"):
		return BuffCategoryPotion
	case has("elixir", "flask"):
		return BuffCategoryElixir
	case has("combat", "armor", "arrow", "bleed", "crossbow", "dagger", "sword", "shield",
		"accuracy", "blind", "damage", "strike", "slam", "sentinel", "stump", "poison mushroom",
		"umbura", "smash", "debilitating", "grievous", "boss", "crab", "berserk", "enrage",
		"wound", "weakness"):
		return BuffCategoryCombat
	case has("action speed", "mining", "digging", "fishing", "reel in", "charm", "instrument",
		"forestry", "smithing", "leatherworking", "tailoring", "carpentry", "masonry", "scholar",
		"farming", "foraging", "hunting", "let it run", "hewing", "heavy swing", "tree of wisdom", "wonder buffs",
		"quarry", "chopping"):
		return BuffCategoryWork
	}
	return BuffCategoryOther
}

// hasBuffFamilies reports whether a cached static snapshot carries the
// source names needed to fold buff variants in the filter.
func hasBuffFamilies(s *Static) bool {
	if s == nil || len(s.Buffs) == 0 {
		return false
	}
	for _, b := range s.Buffs {
		if b.Name != "" && b.RawName == "" {
			return false
		}
	}
	return true
}

// hasBuffCategories reports whether a cached static snapshot carries the
// buff categories; caches written before categories existed do not.
func hasBuffCategories(s *Static) bool {
	for _, b := range s.Buffs {
		if b.Category != "" {
			return true
		}
	}
	return false
}

// BuffOriginKind is the kind of concrete thing that grants a buff.
type BuffOriginKind string

const (
	BuffOriginFood        BuffOriginKind = "food"
	BuffOriginEquipment   BuffOriginKind = "equipment"
	BuffOriginBuilding    BuffOriginKind = "building"
	BuffOriginAction      BuffOriginKind = "action"
	BuffOriginAbility     BuffOriginKind = "ability"
	BuffOriginEnvironment BuffOriginKind = "environment"
	BuffOriginItem        BuffOriginKind = "teleport"
)

// BuffOrigin is one concrete item, building, action or effect that grants a
// buff. ID names an item or building; Name is the source's own label.
type BuffOrigin struct {
	Kind   BuffOriginKind `json:"kind"`
	ID     int            `json:"id,omitempty"`
	Name   string         `json:"name,omitempty"`
	Chance float64        `json:"chance,omitempty"`
}

// Buff is a trimmed buff description.
type Buff struct {
	Name       string       `json:"name"`
	RawName    string       `json:"raw_name,omitempty"`
	BuffType   string       `json:"buff_type,omitempty"`
	Category   BuffCategory `json:"category,omitempty"`
	Beneficial bool         `json:"beneficial"`
	Icon       rune         `json:"icon,omitempty"`
	Stats      []BuffStat   `json:"stats,omitempty"`
}

// Static is the game data downloaded from the relay's desc tables.
type Static struct {
	FetchedAt  time.Time      `json:"fetched_at"`
	Recipes    map[int]Recipe `json:"recipes"`
	Items      map[int]string `json:"items"`
	Cargo      map[int]string `json:"cargo"`
	Buildings  map[int]string `json:"buildings"`
	Placeables map[int]string `json:"placeables"`
	// PlaceableTags and PlaceableTiers hold the tag and tier from
	// placeable_desc for the spawn filter.
	PlaceableTags  map[int]string `json:"placeable_tags,omitempty"`
	PlaceableTiers map[int]int    `json:"placeable_tiers,omitempty"`
	// SpawnPlaceables are the placeables extraction recipes can spawn as
	// fresh drops.
	SpawnPlaceables map[int]bool `json:"spawn_placeables,omitempty"`
	// SpawnGroupLabels holds the spawn filter group labels in the current
	// game language.
	SpawnGroupLabels map[string]string `json:"-"`
	// PlaceableGrowth maps a placeable id to whether its growth ends in
	// another placeable. False means it only disappears when the timer ends.
	PlaceableGrowth map[int]bool     `json:"placeable_growth"`
	Resources       map[int]Resource `json:"resources"`
	Buffs           map[int]Buff     `json:"buffs"`
	// BuffOrigins maps a buff id to the items, buildings, actions and effects
	// that can grant it.
	BuffOrigins map[int][]BuffOrigin `json:"buff_origins,omitempty"`
	// BuffGroupNames holds the buff filter's localized family labels.
	BuffGroupNames map[string]string    `json:"-"`
	StatNames      map[int]string       `json:"stat_names"`
	Constructions  map[int]Construction `json:"constructions"`
	Terraforms     map[int]int          `json:"terraforms"`
	// Parts records when each independently fetched group was refreshed.
	Parts map[string]time.Time `json:"parts,omitempty"`
}

// staticPart is one independently fetched group of description tables.
type staticPart struct {
	Name    string
	Queries []string
	Has     func(*Static) bool
	Merge   func(dst, src *Static)
}

// staticParts are fetched and refreshed separately so no single snapshot has
// to carry the whole game data.
var staticParts = []staticPart{
	{
		Name: "items",
		Queries: []string{
			"SELECT * FROM item_desc",
			"SELECT * FROM cargo_desc",
		},
		Has: func(s *Static) bool { return s != nil && len(s.Items) > 0 && len(s.Cargo) > 0 },
		Merge: func(dst, src *Static) {
			dst.Items = src.Items
			dst.Cargo = src.Cargo
		},
	},
	{
		Name: "places",
		Queries: []string{
			"SELECT * FROM building_desc",
			"SELECT * FROM placeable_desc",
			"SELECT * FROM placeable_growth_desc",
		},
		Has: func(s *Static) bool {
			return s != nil && len(s.Buildings) > 0 && len(s.Placeables) > 0 && len(s.PlaceableGrowth) > 0 &&
				len(s.PlaceableTags) > 0 && len(s.PlaceableTiers) > 0
		},
		Merge: func(dst, src *Static) {
			dst.Buildings = src.Buildings
			dst.Placeables = src.Placeables
			dst.PlaceableTags = src.PlaceableTags
			dst.PlaceableTiers = src.PlaceableTiers
			dst.PlaceableGrowth = src.PlaceableGrowth
		},
	},
	{
		Name: "world",
		Queries: []string{
			"SELECT * FROM resource_desc",
			"SELECT * FROM buff_desc",
			"SELECT * FROM buff_type_desc",
			"SELECT * FROM character_stat_desc",
		},
		Has: func(s *Static) bool {
			return s != nil && len(s.Resources) > 0 && len(s.Buffs) > 0 && len(s.StatNames) > 0 &&
				hasBuffCategories(s) && hasBuffFamilies(s)
		},
		Merge: func(dst, src *Static) {
			dst.Resources = src.Resources
			dst.Buffs = src.Buffs
			dst.StatNames = src.StatNames
		},
	},
	{
		Name: "construction",
		Queries: []string{
			"SELECT * FROM construction_recipe_desc",
			"SELECT * FROM terraform_recipe_desc",
		},
		Has: func(s *Static) bool { return s != nil && len(s.Constructions) > 0 && len(s.Terraforms) > 0 },
		Merge: func(dst, src *Static) {
			dst.Constructions = src.Constructions
			dst.Terraforms = src.Terraforms
		},
	},
	{
		Name:    "recipes",
		Queries: []string{"SELECT * FROM crafting_recipe_desc"},
		Has:     func(s *Static) bool { return s != nil && len(s.Recipes) > 0 },
		Merge: func(dst, src *Static) {
			dst.Recipes = src.Recipes
		},
	},
	{
		Name:    "spawns",
		Queries: []string{"SELECT * FROM extraction_recipe_desc"},
		Has:     func(s *Static) bool { return s != nil && len(s.SpawnPlaceables) > 0 },
		Merge: func(dst, src *Static) {
			dst.SpawnPlaceables = src.SpawnPlaceables
		},
	},
	{
		// buff_origins fetches the tables used to show what grants a buff.
		Name: "buff_origins",
		Queries: []string{
			"SELECT * FROM food_desc",
			"SELECT * FROM equipment_desc",
			"SELECT * FROM building_buff_desc",
			"SELECT * FROM environment_debuff_desc",
			"SELECT * FROM teleport_item_desc",
			"SELECT * FROM combat_action_desc",
			"SELECT * FROM ability_custom_desc",
		},
		Has: func(s *Static) bool { return s != nil && len(s.BuffOrigins) > 0 },
		Merge: func(dst, src *Static) {
			dst.BuffOrigins = src.BuffOrigins
		},
	},
}

const staticPartMaxAge = 24 * time.Hour

// newStatic returns a static cache with every map initialized.
func newStatic() *Static {
	return &Static{
		Recipes:         map[int]Recipe{},
		Items:           map[int]string{},
		Cargo:           map[int]string{},
		Buildings:       map[int]string{},
		Placeables:      map[int]string{},
		PlaceableTags:   map[int]string{},
		PlaceableTiers:  map[int]int{},
		SpawnPlaceables: map[int]bool{},
		PlaceableGrowth: map[int]bool{},
		Resources:       map[int]Resource{},
		Buffs:           map[int]Buff{},
		BuffOrigins:     map[int][]BuffOrigin{},
		StatNames:       map[int]string{},
		Constructions:   map[int]Construction{},
		Terraforms:      map[int]int{},
		Parts:           map[string]time.Time{},
	}
}

// cloneStatic copies the static pointer and its part timestamps. The data
// maps are shared; a merge replaces maps instead of editing them.
func cloneStatic(s *Static) *Static {
	if s == nil {
		return newStatic()
	}
	out := *s
	out.Parts = make(map[string]time.Time, len(s.Parts))
	for name, at := range s.Parts {
		out.Parts[name] = at
	}
	return &out
}

// staleStaticParts lists the parts that are missing or older than a day.
func staleStaticParts(s *Static, now time.Time) []staticPart {
	var out []staticPart
	for _, part := range staticParts {
		if !part.Has(s) {
			out = append(out, part)
			continue
		}
		at := s.Parts[part.Name]
		if at.IsZero() {
			at = s.FetchedAt
		}
		if at.IsZero() || now.Sub(at) >= staticPartMaxAge {
			out = append(out, part)
		}
	}
	return out
}

// LoadStatic reads a cached static snapshot.
func LoadStatic(path string) (*Static, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := newStatic()
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if len(s.Parts) == 0 {
		s.Parts = map[string]time.Time{}
		// Caches written before parts existed are treated as one refresh at
		// their saved time.
		if !s.FetchedAt.IsZero() {
			for _, part := range staticParts {
				if part.Has(s) {
					s.Parts[part.Name] = s.FetchedAt
				}
			}
		}
	}
	return s, nil
}

// Save writes the snapshot atomically.
func (s *Static) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Recipe returns a recipe by id.
func (s *Static) Recipe(id int) (Recipe, bool) {
	if s == nil {
		return Recipe{}, false
	}
	r, ok := s.Recipes[id]
	return r, ok
}

// RecipeName renders the game's template, filling in item names.
func (s *Static) RecipeName(id int) string {
	r, ok := s.Recipe(id)
	if !ok {
		return ""
	}
	name := r.Name
	for i := 0; i < 4; i++ {
		var repl string
		switch i {
		case 0:
			repl = s.firstName(r.Outputs)
		case 1:
			repl = s.firstName(r.Inputs)
		default:
			if len(r.Outputs) > i {
				repl = s.stackName(r.Outputs[i])
			} else if len(r.Inputs) > i-1 {
				repl = s.stackName(r.Inputs[i-1])
			}
		}
		if repl != "" {
			name = strings.ReplaceAll(name, fmt.Sprintf("{%d}", i), repl)
		}
	}
	if strings.Contains(name, "{") {
		if out := s.firstName(r.Outputs); out != "" {
			name = out
		}
	}
	return name
}

func (s *Static) firstName(stacks []Stack) string {
	if len(stacks) == 0 {
		return ""
	}
	return s.stackName(stacks[0])
}

func (s *Static) stackName(st Stack) string {
	if st.ItemType == 1 {
		if n := s.Cargo[st.ItemID]; n != "" {
			return n
		}
		return s.Items[st.ItemID]
	}
	if n := s.Items[st.ItemID]; n != "" {
		return n
	}
	return s.Cargo[st.ItemID]
}

// BuildingName returns a building description's name.
func (s *Static) BuildingName(descID int) string {
	if s == nil {
		return ""
	}
	return s.Buildings[descID]
}

// PlaceableName returns a placeable description's name.
func (s *Static) PlaceableName(id int) string {
	if s == nil {
		return ""
	}
	return s.Placeables[id]
}

// PlaceableExpires reports whether a placeable disappears when its growth
// timer ends instead of turning into another placeable. Unknown ids keep the
// growth wording.
func (s *Static) PlaceableExpires(id int) bool {
	if s == nil {
		return false
	}
	grows, ok := s.PlaceableGrowth[id]
	return ok && !grows
}

// Construction returns a building construction recipe.
func (s *Static) Construction(id int) (Construction, bool) {
	if s == nil {
		return Construction{}, false
	}
	c, ok := s.Constructions[id]
	return c, ok
}

// ConstructionName returns the built building's name, or the recipe name.
func (s *Static) ConstructionName(id int) string {
	c, ok := s.Construction(id)
	if !ok {
		return ""
	}
	if name := s.BuildingName(c.BuildingID); name != "" {
		return name
	}
	return c.Name
}

// TerraformActions returns the work a height difference needs. The action's
// recipe id is the difference, so changing the target height changes this.
func (s *Static) TerraformActions(difference int) int {
	if s == nil {
		return 0
	}
	return s.Terraforms[difference]
}

// Resource returns a resource description.
func (s *Static) Resource(id int) (Resource, bool) {
	if s == nil {
		return Resource{}, false
	}
	r, ok := s.Resources[id]
	return r, ok
}

// Buff returns a buff description.
func (s *Static) Buff(id int) (Buff, bool) {
	if s == nil {
		return Buff{}, false
	}
	b, ok := s.Buffs[id]
	return b, ok
}

// StatName returns a character stat's display name.
func (s *Static) StatName(id int) string {
	if s == nil {
		return ""
	}
	return s.StatNames[id]
}
