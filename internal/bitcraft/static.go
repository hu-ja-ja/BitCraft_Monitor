package bitcraft

import (
	"fmt"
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

// Static is the localized game-data view the UI uses for names, filters and
// history rendering.
type Static struct {
	FetchedAt            time.Time            `json:"fetched_at"`
	Recipes              map[int]Recipe       `json:"recipes"`
	Items                map[int]string       `json:"items"`
	Cargo                map[int]string       `json:"cargo"`
	Buildings            map[int]string       `json:"buildings"`
	Placeables           map[int]string       `json:"placeables"`
	PlaceableTags        map[int]string       `json:"placeable_tags,omitempty"`
	PlaceableTiers       map[int]int          `json:"placeable_tiers,omitempty"`
	SpawnPlaceables      map[int]bool         `json:"spawn_placeables,omitempty"`
	SpawnGroupLabels     map[string]string    `json:"-"`
	PlaceableGrowth      map[int]bool         `json:"placeable_growth"`
	PlaceableFinal       map[int]bool         `json:"-"`
	PlaceableCare        map[int]int          `json:"-"`
	PlaceableGroupLabels map[string]string    `json:"-"`
	Resources            map[int]Resource     `json:"resources"`
	Buffs                map[int]Buff         `json:"buffs"`
	BuffOrigins          map[int][]BuffOrigin `json:"buff_origins,omitempty"`
	BuffGroupNames       map[string]string    `json:"-"`
	StatNames            map[int]string       `json:"stat_names"`
	Constructions        map[int]Construction `json:"constructions"`
	Terraforms           map[int]int          `json:"terraforms"`
	Parts                map[string]time.Time `json:"parts,omitempty"`
}

// newStatic returns a static cache with every map initialized.
func newStatic() *Static {
	return &Static{
		Recipes:              map[int]Recipe{},
		Items:                map[int]string{},
		Cargo:                map[int]string{},
		Buildings:            map[int]string{},
		Placeables:           map[int]string{},
		PlaceableTags:        map[int]string{},
		PlaceableTiers:       map[int]int{},
		SpawnPlaceables:      map[int]bool{},
		PlaceableGrowth:      map[int]bool{},
		PlaceableFinal:       map[int]bool{},
		PlaceableCare:        map[int]int{},
		PlaceableGroupLabels: map[string]string{},
		Resources:            map[int]Resource{},
		Buffs:                map[int]Buff{},
		BuffOrigins:          map[int][]BuffOrigin{},
		BuffGroupNames:       map[string]string{},
		StatNames:            map[int]string{},
		Constructions:        map[int]Construction{},
		Terraforms:           map[int]int{},
		SpawnGroupLabels:     map[string]string{},
		Parts:                map[string]time.Time{},
	}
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

// ActiveBuffStat is one effect of an active buff, with its displayed name.
type ActiveBuffStat struct {
	Name    string
	Value   float64
	Percent bool
}
