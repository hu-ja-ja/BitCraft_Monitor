package bitcraft

import (
	"strconv"
	"strings"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// ParseStatic trims a static desc snapshot.
func ParseStatic(b relay.Batch) *Static {
	s := newStatic()
	s.FetchedAt = time.Now().UTC()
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
				if id, name, ok := parseNameRow(row, "id"); ok {
					s.Items[id] = name
				}
			case "cargo_desc":
				if id, name, ok := parseNameRow(row, "id"); ok {
					s.Cargo[id] = name
				}
			case "building_desc":
				if id, name, ok := parseNameRow(row, "id"); ok {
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
				if tag, ok := row["tag"].(string); ok {
					s.PlaceableTags[id] = tag
				}
				if tier, ok := relay.ToInt(row["tier"]); ok {
					s.PlaceableTiers[id] = tier
				}
			case "extraction_recipe_desc":
				parseSpawnedPlaceables(row["spawned_placeables"], s.SpawnPlaceables)
			case "placeable_growth_desc":
				placeableID, ok := relay.ToInt(row["placeable_id"])
				if !ok {
					continue
				}
				s.PlaceableGrowth[placeableID] = growthReplaces(row["outcomes_v_2"])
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
				if id, name, ok := parseNameRow(row, "stat_type"); ok {
					s.StatNames[id] = name
				}
			}
		}
	}
	return s
}

// parseNameRow reads an id-and-name description row.
func parseNameRow(row relay.Row, idField string) (int, string, bool) {
	id, ok := relay.ToInt(row[idField])
	if !ok {
		return 0, "", false
	}
	name, ok := row["name"].(string)
	return id, name, ok
}

// parseSpawnedPlaceables reads extraction_recipe_desc.spawned_placeables,
// encoded as Option<Vec<SpawnedPlaceable>>: [0, [[placeable_id, chance,
// radius_min, radius_max], ...]].
func parseSpawnedPlaceables(v any, dst map[int]bool) {
	payload, ok := optionValue(v)
	if !ok {
		return
	}
	list, ok := payload.([]any)
	if !ok {
		return
	}
	for _, raw := range list {
		fields, ok := raw.([]any)
		if !ok || len(fields) == 0 {
			continue
		}
		if len(fields) > 1 {
			if chance, ok := relay.ToFloat64(fields[1]); !ok || chance <= 0 {
				continue
			}
		}
		if id, ok := relay.ToInt(fields[0]); ok && id != 0 {
			dst[id] = true
		}
	}
}

// growthReplaces reports whether outcomes_v_2 contains a nonzero placeable
// id. None or only zero ids means the placeable disappears at the timer end.
func growthReplaces(v any) bool {
	payload, ok := optionValue(v)
	if !ok {
		return false
	}
	outcomes, ok := payload.([]any)
	if !ok {
		return false
	}
	for _, raw := range outcomes {
		fields, ok := raw.([]any)
		if !ok || len(fields) < 2 {
			continue
		}
		if id, ok := relay.ToInt(fields[1]); ok && id != 0 {
			return true
		}
	}
	return false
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
