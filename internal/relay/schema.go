package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// UserAgent identifies the app to the community relay.
const UserAgent = "BitCraft_Monitor/0.1 (+https://github.com/hu-ja-ja/BitCraft_Monitor)"

// DatabaseName returns the SpacetimeDB database of a region.
func DatabaseName(region int) string { return fmt.Sprintf("idc-%d", region) }

// Schema stores each table's primary key column and its column order. The
// JSON protocol sends deletes as positional arrays and transaction inserts
// as positional arrays too, so both are needed to keep the cache correct.
type Schema struct {
	PK      map[string]int
	Columns map[string][]string
}

// PKIndex returns the first primary key column of a table.
func (s *Schema) PKIndex(table string) int {
	if s != nil {
		if i, ok := s.PK[table]; ok {
			return i
		}
	}
	return 0
}

// ColumnNames returns a table's columns in wire order.
func (s *Schema) ColumnNames(table string) []string {
	if s == nil {
		return nil
	}
	return s.Columns[table]
}

// fallbackColumns covers the tables this app subscribes to if the schema
// endpoint is unavailable. The order is the game's table column order.
var fallbackColumns = map[string][]string{
	"player_state":             {"teleport_location", "entity_id", "time_played", "session_start_timestamp", "time_signed_in", "sign_in_timestamp", "signed_in", "traveler_tasks_expiration"},
	"stamina_state":            {"entity_id", "last_stamina_decrease_timestamp", "stamina"},
	"satiation_state":          {"entity_id", "satiation"},
	"health_state":             {"entity_id", "last_health_decrease_timestamp", "health", "died_timestamp"},
	"mobile_entity_state":      {"entity_id", "chunk_index", "timestamp", "location_x", "location_z", "destination_x", "destination_z", "dimension", "is_walking", "pad_1", "pad_2", "pad_3"},
	"character_stats_state":    {"entity_id", "values"},
	"passive_craft_state":      {"entity_id", "owner_entity_id", "recipe_id", "building_entity_id", "timestamp", "status", "slot"},
	"progressive_action_state": {"entity_id", "building_entity_id", "function_type", "progress", "recipe_id", "craft_count", "last_crit_outcome", "owner_entity_id", "lock_expiration", "preparation"},
	"player_action_state":      {"auto_id", "chunk_index", "entity_id", "start_time", "duration", "target", "recipe_id", "action_type", "layer", "last_action_result", "client_cancel", "was_consumed", "pad_1", "pad_2", "pad_3"},
	"mounting_state":           {"entity_id", "deployable_entity_id", "deployable_slot"},
	"active_buff_state":        {"entity_id", "active_buffs"},
	"enemy_state":              {"entity_id", "herd_entity_id", "direction", "status", "last_ranged_attack_timestamp", "enemy_type"},
	"resource_health_state":    {"entity_id", "health"},
	"resource_state":           {"entity_id", "resource_id", "direction_index"},
	"building_state":           {"entity_id", "claim_entity_id", "direction_index", "building_description_id", "constructed_by_player_entity_id"},
	"placeable_state":          {"entity_id", "owner_entity_id", "placeable_id", "direction_index"},
	"placeable_growth_timer":   {"scheduled_id", "scheduled_at", "entity_id", "growth_recipe_id"},
	"user_state":               {"identity", "entity_id", "can_sign_in"},
	"user_region_state":        {"identity", "region_id"},
	"translation_corrections":  {"id", "string_index", "player_entity_id", "lang", "translation"},
	"craft_event":              {"actor_entity_id", "target_entity_id", "progress", "is_crit"},
}

var fallbackPK = map[string]int{
	"player_state":             1,
	"stamina_state":            0,
	"satiation_state":          0,
	"health_state":             0,
	"mobile_entity_state":      0,
	"character_stats_state":    0,
	"passive_craft_state":      0,
	"progressive_action_state": 0,
	"player_action_state":      0,
	"mounting_state":           0,
	"active_buff_state":        0,
	"enemy_state":              0,
	"resource_health_state":    0,
	"resource_state":           0,
	"building_state":           0,
	"placeable_state":          0,
	"placeable_growth_timer":   0,
	"user_state":               1,
	"user_region_state":        0,
	"translation_corrections":  0,
}

func fallbackSchema() *Schema {
	pk := make(map[string]int, len(fallbackPK))
	for k, v := range fallbackPK {
		pk[k] = v
	}
	cols := make(map[string][]string, len(fallbackColumns))
	for k, v := range fallbackColumns {
		cols[k] = append([]string(nil), v...)
	}
	return &Schema{PK: pk, Columns: cols}
}

type schemaCache struct {
	FetchedAt time.Time           `json:"fetched_at"`
	PK        map[string]int      `json:"pk"`
	Columns   map[string][]string `json:"columns"`
}

// LoadSchema reads a cached schema or fetches the region schema. Failure is
// not fatal: the fallback keeps the subscribed tables decodable.
func LoadSchema(ctx context.Context, hc *http.Client, baseURL, cacheDir, db string, log *slog.Logger) *Schema {
	path := filepath.Join(cacheDir, "schema_"+db+".json")
	var cached schemaCache
	haveCache := false
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &cached) == nil && cached.PK != nil && len(cached.Columns) > 0 {
			haveCache = true
			if time.Since(cached.FetchedAt) < 6*time.Hour {
				return &Schema{PK: cached.PK, Columns: cached.Columns}
			}
		}
	}

	fetched, err := fetchSchema(ctx, hc, baseURL, db)
	if err != nil {
		if haveCache {
			log.Warn("schema refresh failed, using cached schema", "db", db, "err", err)
			return &Schema{PK: cached.PK, Columns: cached.Columns}
		}
		log.Warn("schema unavailable, using fallback columns", "db", db, "err", err)
		return fallbackSchema()
	}

	cached = schemaCache{FetchedAt: time.Now(), PK: fetched.PK, Columns: fetched.Columns}
	if err := os.MkdirAll(cacheDir, 0o755); err == nil {
		if b, err := json.Marshal(cached); err == nil {
			_ = os.WriteFile(path, b, 0o644)
		}
	}
	return fetched
}

func fetchSchema(ctx context.Context, hc *http.Client, baseURL, db string) (*Schema, error) {
	url := baseURL + "/v1/database/" + db + "/schema?version=9"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("schema: %s", resp.Status)
	}
	var doc struct {
		Tables []struct {
			Name           string `json:"name"`
			ProductTypeRef int    `json:"product_type_ref"`
			PrimaryKey     []int  `json:"primary_key"`
		} `json:"tables"`
		Typespace struct {
			Types []struct {
				Product *struct {
					Elements []struct {
						Name struct {
							Some *string `json:"some"`
						} `json:"name"`
					} `json:"elements"`
				} `json:"Product"`
			} `json:"types"`
		} `json:"typespace"`
	}
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	s := &Schema{PK: map[string]int{}, Columns: map[string][]string{}}
	for _, t := range doc.Tables {
		if len(t.PrimaryKey) > 0 {
			s.PK[t.Name] = t.PrimaryKey[0]
		}
		if t.ProductTypeRef >= 0 && t.ProductTypeRef < len(doc.Typespace.Types) {
			if p := doc.Typespace.Types[t.ProductTypeRef].Product; p != nil {
				cols := make([]string, 0, len(p.Elements))
				for _, e := range p.Elements {
					if e.Name.Some != nil {
						cols = append(cols, *e.Name.Some)
					} else {
						cols = append(cols, "")
					}
				}
				s.Columns[t.Name] = cols
			}
		}
	}
	if len(s.Columns) == 0 {
		return nil, fmt.Errorf("schema has no table columns")
	}
	return s, nil
}
