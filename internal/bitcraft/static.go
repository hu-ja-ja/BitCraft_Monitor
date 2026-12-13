package bitcraft

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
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

// Static is the game data downloaded from the relay's desc tables.
type Static struct {
	FetchedAt time.Time        `json:"fetched_at"`
	Recipes   map[int]Recipe   `json:"recipes"`
	Items     map[int]string   `json:"items"`
	Cargo     map[int]string   `json:"cargo"`
	Buildings map[int]string   `json:"buildings"`
	Resources map[int]Resource `json:"resources"`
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
	if s.Resources == nil {
		s.Resources = map[int]Resource{}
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

// Resource returns a resource description.
func (s *Static) Resource(id int) (Resource, bool) {
	if s == nil {
		return Resource{}, false
	}
	r, ok := s.Resources[id]
	return r, ok
}

// ParseStatic trims a static desc snapshot.
func ParseStatic(b relay.Batch) *Static {
	s := &Static{
		FetchedAt: time.Now().UTC(),
		Recipes:   map[int]Recipe{},
		Items:     map[int]string{},
		Cargo:     map[int]string{},
		Buildings: map[int]string{},
		Resources: map[int]Resource{},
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
			case "resource_desc":
				id, ok := relay.ToInt(row["id"])
				if !ok {
					continue
				}
				name, _ := row["name"].(string)
				maxHealth, _ := relay.ToFloat64(row["max_health"])
				s.Resources[id] = Resource{Name: name, MaxHealth: maxHealth}
			}
		}
	}
	return s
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

// FetchStatic downloads the desc tables over a short-lived WebSocket and
// returns the trimmed snapshot.
func FetchStatic(ctx context.Context, wsURL string, log *slog.Logger) (*Static, error) {
	queries := []string{
		"SELECT * FROM crafting_recipe_desc",
		"SELECT * FROM item_desc",
		"SELECT * FROM cargo_desc",
		"SELECT * FROM building_desc",
		"SELECT * FROM resource_desc",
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
	log.Info("static data fetched", "recipes", len(s.Recipes), "items", len(s.Items), "buildings", len(s.Buildings), "resources", len(s.Resources))
	return s, nil
}
