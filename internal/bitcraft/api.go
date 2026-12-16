package bitcraft

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// ID is a 64-bit entity id. The HTTP API sends ids as strings, so it is
// parsed without going through a float.
type ID uint64

func (id *ID) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*id = 0
		return nil
	}
	u, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return err
	}
	*id = ID(u)
	return nil
}

func (id ID) String() string { return strconv.FormatUint(uint64(id), 10) }

// Uint64 returns the id as uint64.
func (id ID) Uint64() uint64 { return uint64(id) }

// Player is a player search hit or profile.
type Player struct {
	EntityID   ID     `json:"entity_id"`
	Username   string `json:"username"`
	Region     int    `json:"region"`
	SignedIn   bool   `json:"signed_in"`
	LastActive int64  `json:"last_active_timestamp"`
	LastLogin  int64  `json:"last_login_timestamp"`
}

type cachedSearch struct {
	at      time.Time
	players []Player
}

type cachedProfile struct {
	at     time.Time
	player Player
	err    error
}

// API is the small HTTP side of the relay: player lookup, region discovery
// and region names. Its results are cached so the app stays within the
// community rate limit.
type API struct {
	Base string
	HTTP *http.Client
	Log  *slog.Logger

	mu       sync.Mutex
	health   map[int]int
	healthAt time.Time
	names    map[int]string
	namesAt  time.Time
	profiles map[ID]cachedProfile
	searches map[string]cachedSearch
}

// NewAPI builds the HTTP client.
func NewAPI(log *slog.Logger) *API {
	return &API{
		Base:     "https://relay.bitcraftsync.app",
		HTTP:     &http.Client{Timeout: 20 * time.Second},
		Log:      log,
		profiles: map[ID]cachedProfile{},
		searches: map[string]cachedSearch{},
	}
}

func (a *API) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", relay.UserAgent)
	req.Header.Set("x-app-identifier", "BitCraft_Monitor")
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("%s: %s %s", path, resp.Status, msg)
	}
	return json.Unmarshal(body, out)
}

// Ports returns relay ports by region and whether they came from the relay.
// It falls back to the documented 3000+region scheme when the health endpoint
// is unavailable, without caching that fallback so the next call retries.
func (a *API) Ports(ctx context.Context) (map[int]int, bool) {
	a.mu.Lock()
	if a.health != nil && time.Since(a.healthAt) < 6*time.Hour {
		out := maps.Clone(a.health)
		a.mu.Unlock()
		return out, true
	}
	a.mu.Unlock()

	var doc struct {
		Sources map[string]struct {
			Port int `json:"port"`
		} `json:"sources"`
	}
	ports := map[int]int{}
	if err := a.get(ctx, "/health", &doc); err == nil {
		for key, src := range doc.Sources {
			var region int
			if _, err := fmt.Sscanf(key, "idc-%d", &region); err == nil && src.Port > 0 {
				ports[region] = src.Port
			}
		}
	} else {
		a.Log.Warn("relay health unavailable, using fallback ports", "err", err)
	}
	if len(ports) == 0 {
		fallback := map[int]int{}
		for _, region := range []int{7, 8, 9, 12, 13, 14, 17, 18, 19} {
			fallback[region] = 3000 + region
		}
		return fallback, false
	}
	a.mu.Lock()
	a.health = ports
	a.healthAt = time.Now()
	out := maps.Clone(ports)
	a.mu.Unlock()
	return out, true
}

// RegionNames returns the player-facing region names.
func (a *API) RegionNames(ctx context.Context) map[int]string {
	a.mu.Lock()
	if a.names != nil && time.Since(a.namesAt) < 6*time.Hour {
		out := maps.Clone(a.names)
		a.mu.Unlock()
		return out
	}
	a.mu.Unlock()

	var doc struct {
		Regions []struct {
			Region int    `json:"region"`
			Name   string `json:"name"`
		} `json:"regions"`
	}
	names := map[int]string{}
	if err := a.get(ctx, "/leaderboard/options", &doc); err == nil {
		for _, r := range doc.Regions {
			if r.Name != "" {
				names[r.Region] = r.Name
			}
		}
	} else {
		a.Log.Warn("region names unavailable", "err", err)
	}
	if len(names) > 0 {
		a.mu.Lock()
		a.names = names
		a.namesAt = time.Now()
		a.mu.Unlock()
	}
	return names
}

const (
	// searchQueryMax and searchResultsMax bound what one lookup may carry.
	// The cache is capped too, so a user cannot grow it without limit.
	searchQueryMax   = 64
	searchResultsMax = 50
	searchCacheMax   = 64
)

// Search finds players by a case-insensitive name substring.
func (a *API) Search(ctx context.Context, query string) ([]Player, error) {
	query = strings.TrimSpace(query)
	if runes := []rune(query); len(runes) > searchQueryMax {
		query = string(runes[:searchQueryMax])
	}
	if len(query) < 2 {
		return nil, fmt.Errorf("name too short")
	}
	key := strings.ToLower(query)
	a.mu.Lock()
	if c, ok := a.searches[key]; ok && time.Since(c.at) < time.Minute {
		out := append([]Player(nil), c.players...)
		a.mu.Unlock()
		return out, nil
	}
	a.mu.Unlock()

	var players []Player
	if err := a.get(ctx, "/player?name="+url.QueryEscape(query), &players); err != nil {
		return nil, err
	}
	if len(players) > searchResultsMax {
		players = players[:searchResultsMax]
	}
	a.mu.Lock()
	if _, ok := a.searches[key]; !ok && len(a.searches) >= searchCacheMax {
		a.searches = map[string]cachedSearch{}
	}
	a.searches[key] = cachedSearch{at: time.Now(), players: append([]Player(nil), players...)}
	a.mu.Unlock()
	return players, nil
}

// Profile returns one player's current region and username.
func (a *API) Profile(ctx context.Context, id ID) (Player, error) {
	a.mu.Lock()
	if c, ok := a.profiles[id]; ok && time.Since(c.at) < time.Minute {
		a.mu.Unlock()
		return c.player, c.err
	}
	a.mu.Unlock()

	var p Player
	err := a.get(ctx, "/player/"+id.String(), &p)
	a.mu.Lock()
	a.profiles[id] = cachedProfile{at: time.Now(), player: p, err: err}
	a.mu.Unlock()
	return p, err
}
