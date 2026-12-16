package bitcraft

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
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

// Buff is a trimmed buff description.
type Buff struct {
	Name       string     `json:"name"`
	Beneficial bool       `json:"beneficial"`
	Icon       rune       `json:"icon,omitempty"`
	Stats      []BuffStat `json:"stats,omitempty"`
}

// Static is the game data downloaded from the relay's desc tables.
type Static struct {
	FetchedAt     time.Time            `json:"fetched_at"`
	Recipes       map[int]Recipe       `json:"recipes"`
	Items         map[int]string       `json:"items"`
	Cargo         map[int]string       `json:"cargo"`
	Buildings     map[int]string       `json:"buildings"`
	Placeables    map[int]string       `json:"placeables"`
	Resources     map[int]Resource     `json:"resources"`
	Buffs         map[int]Buff         `json:"buffs"`
	Enemies       map[int]string       `json:"enemies"`
	StatNames     map[int]string       `json:"stat_names"`
	Constructions map[int]Construction `json:"constructions"`
	Terraforms    map[int]int          `json:"terraforms"`
}

// LoadStatic reads a cached static snapshot.
func LoadStatic(path string) (*Static, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Static
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Recipes == nil {
		s.Recipes = map[int]Recipe{}
	}
	if s.Items == nil {
		s.Items = map[int]string{}
	}
	if s.Cargo == nil {
		s.Cargo = map[int]string{}
	}
	if s.Buildings == nil {
		s.Buildings = map[int]string{}
	}
	if s.Placeables == nil {
		s.Placeables = map[int]string{}
	}
	if s.Resources == nil {
		s.Resources = map[int]Resource{}
	}
	if s.Buffs == nil {
		s.Buffs = map[int]Buff{}
	}
	if s.Enemies == nil {
		s.Enemies = map[int]string{}
	}
	if s.StatNames == nil {
		s.StatNames = map[int]string{}
	}
	if s.Constructions == nil {
		s.Constructions = map[int]Construction{}
	}
	if s.Terraforms == nil {
		s.Terraforms = map[int]int{}
	}
	return &s, nil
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

// EnemyName returns a creature description's name.
func (s *Static) EnemyName(id int) string {
	if s == nil {
		return ""
	}
	return s.Enemies[id]
}

// StatName returns a character stat's display name.
func (s *Static) StatName(id int) string {
	if s == nil {
		return ""
	}
	return s.StatNames[id]
}

// Localized returns a copy whose player-facing names are translated. Recipe
// templates and their item names are translated separately, so RecipeName
// still fills the translated template.
func (s *Static) Localized(tr func(string) string) *Static {
	if s == nil || tr == nil {
		return s
	}
	out := *s
	if s.Recipes != nil {
		out.Recipes = make(map[int]Recipe, len(s.Recipes))
		for id, r := range s.Recipes {
			r.Name = tr(r.Name)
			out.Recipes[id] = r
		}
	}
	if s.Items != nil {
		out.Items = make(map[int]string, len(s.Items))
		for id, name := range s.Items {
			out.Items[id] = tr(name)
		}
	}
	if s.Cargo != nil {
		out.Cargo = make(map[int]string, len(s.Cargo))
		for id, name := range s.Cargo {
			out.Cargo[id] = tr(name)
		}
	}
	if s.Buildings != nil {
		out.Buildings = make(map[int]string, len(s.Buildings))
		for id, name := range s.Buildings {
			out.Buildings[id] = tr(name)
		}
	}
	if s.Placeables != nil {
		out.Placeables = make(map[int]string, len(s.Placeables))
		for id, name := range s.Placeables {
			out.Placeables[id] = tr(name)
		}
	}
	if s.Resources != nil {
		out.Resources = make(map[int]Resource, len(s.Resources))
		for id, r := range s.Resources {
			r.Name = tr(r.Name)
			out.Resources[id] = r
		}
	}
	if s.Buffs != nil {
		out.Buffs = make(map[int]Buff, len(s.Buffs))
		for id, b := range s.Buffs {
			b.Name = tr(b.Name)
			out.Buffs[id] = b
		}
	}
	if s.Enemies != nil {
		out.Enemies = make(map[int]string, len(s.Enemies))
		for id, name := range s.Enemies {
			out.Enemies[id] = tr(name)
		}
	}
	if s.StatNames != nil {
		out.StatNames = make(map[int]string, len(s.StatNames))
		for id, name := range s.StatNames {
			out.StatNames[id] = tr(name)
		}
	}
	if s.Constructions != nil {
		out.Constructions = make(map[int]Construction, len(s.Constructions))
		for id, c := range s.Constructions {
			c.Name = tr(c.Name)
			out.Constructions[id] = c
		}
	}
	return &out
}

// ParseStatic trims a static desc snapshot.
func ParseStatic(b relay.Batch) *Static {
	s := &Static{
		FetchedAt:     time.Now().UTC(),
		Recipes:       map[int]Recipe{},
		Items:         map[int]string{},
		Cargo:         map[int]string{},
		Buildings:     map[int]string{},
		Placeables:    map[int]string{},
		Resources:     map[int]Resource{},
		Buffs:         map[int]Buff{},
		Enemies:       map[int]string{},
		StatNames:     map[int]string{},
		Constructions: map[int]Construction{},
		Terraforms:    map[int]int{},
	}
	for _, t := range b.Tables {
		for _, row := range t.Inserts {
			switch t.Table {
			case "crafting_recipe_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				secs, _ := relay.ToFloat64(row["time_requirement"])
				name, _ := row["name"].(string)
				actions, _ := relay.ToInt(row["actions_required"])
				s.Recipes[id] = Recipe{
					ID:      id,
					Name:    name,
					Time:    secs,
					Actions: actions,
					Outputs: parseStacks(row["crafted_item_stacks"]),
					Inputs:  parseStacks(row["consumed_item_stacks"]),
				}
			case "item_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				if name, ok := row["name"].(string); ok {
					s.Items[id] = name
				}
			case "cargo_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				if name, ok := row["name"].(string); ok {
					s.Cargo[id] = name
				}
			case "building_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				if name, ok := row["name"].(string); ok {
					s.Buildings[id] = name
				}
			case "placeable_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				if name, ok := row["name"].(string); ok {
					s.Placeables[id] = name
				}
			case "resource_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				name, _ := row["name"].(string)
				maxHealth, _ := relay.ToFloat64(row["max_health"])
				s.Resources[id] = Resource{Name: name, MaxHealth: maxHealth}
			case "buff_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				name, _ := row["description"].(string)
				beneficial, _ := relay.ToBool(row["beneficial"])
				icon, _ := row["icon_asset_name"].(string)
				s.Buffs[id] = Buff{
					Name:       name,
					Beneficial: beneficial,
					Icon:       parseIcon(icon),
					Stats:      parseBuffStats(row["stats"]),
				}
			case "construction_recipe_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				name, _ := row["name"].(string)
				actions, _ := relay.ToInt(row["actions_required"])
				building, _ := relay.ToInt(row["building_description_id"])
				s.Constructions[id] = Construction{Name: name, Actions: actions, BuildingID: building}
			case "terraform_recipe_desc":
				difference, ok := relay.ToInt(row["difference"])
				if !ok {
					continue
				}
				actions, _ := relay.ToInt(row["actions_count"])
				s.Terraforms[difference] = actions
			case "character_stat_desc":
				id, ok := relay.ToInt(row["stat_type"])
				if !ok {
					continue
				}
				if name, ok := row["name"].(string); ok {
					s.StatNames[id] = name
				}
			case "enemy_desc":
				id, ok := relay.ToInt(row["enemy_type"])
				if !ok {
					continue
				}
				if name, ok := row["name"].(string); ok {
					s.Enemies[id] = name
				}
			}
		}
	}
	return s
}

// parseBuffStats reads the CsvStatEntry list: [[stat type, payload], value,
// is percent].
func parseBuffStats(v any) []BuffStat {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]BuffStat, 0, len(list))
	for _, raw := range list {
		fields, ok := raw.([]any)
		if !ok || len(fields) < 3 {
			continue
		}
		typ, ok := relay.EnumIndex(fields[0])
		if !ok {
			typ, _ = relay.ToInt(fields[0])
		}
		value, ok := relay.ToFloat64(fields[1])
		if !ok {
			continue
		}
		pct, _ := relay.ToBool(fields[2])
		out = append(out, BuffStat{Type: typ, Value: value, Percent: pct})
	}
	return out
}

func parseStacks(v any) []Stack {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]Stack, 0, len(arr))
	for _, raw := range arr {
		fields, ok := raw.([]any)
		if !ok || len(fields) < 3 {
			continue
		}
		itemID, ok := relay.ToInt(fields[0])
		if !ok {
			continue
		}
		qty, _ := relay.ToInt(fields[1])
		typ, _ := relay.EnumIndex(fields[2])
		out = append(out, Stack{ItemType: typ, ItemID: itemID, Quantity: qty})
	}
	return out
}

// parseIcon reads the game's "\uXXXX" icon field. Some rows carry the bare
// character instead.
func parseIcon(s string) rune {
	if s == "" {
		return 0
	}
	if strings.HasPrefix(s, `\u`) && len(s) >= 6 {
		n, err := strconv.ParseInt(s[2:], 16, 32)
		if err == nil {
			return rune(n)
		}
	}
	r := []rune(s)
	if len(r) == 1 {
		return r[0]
	}
	return 0
}

// FetchStatic downloads the desc tables over a short-lived WebSocket and
// returns the trimmed snapshot.
func FetchStatic(ctx context.Context, wsURL string, log *slog.Logger) (*Static, error) {
	queries := []string{
		"SELECT * FROM crafting_recipe_desc",
		"SELECT * FROM item_desc",
		"SELECT * FROM cargo_desc",
		"SELECT * FROM building_desc",
		"SELECT * FROM placeable_desc",
		"SELECT * FROM resource_desc",
		"SELECT * FROM buff_desc",
		"SELECT * FROM enemy_desc",
		"SELECT * FROM character_stat_desc",
		"SELECT * FROM construction_recipe_desc",
		"SELECT * FROM terraform_recipe_desc",
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	b, err := relay.FetchSnapshot(ctx, wsURL, queries)
	if err != nil {
		return nil, err
	}
	s := ParseStatic(b)
	if len(s.Recipes) == 0 {
		return nil, fmt.Errorf("static data: no recipes received")
	}
	log.Info("static data fetched", "recipes", len(s.Recipes), "items", len(s.Items), "buildings", len(s.Buildings), "placeables", len(s.Placeables), "resources", len(s.Resources), "buffs", len(s.Buffs), "enemies", len(s.Enemies), "stats", len(s.StatNames), "constructions", len(s.Constructions), "terraforms", len(s.Terraforms))
	return s, nil
}
