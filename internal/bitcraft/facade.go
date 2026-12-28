package bitcraft

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/backend"
)

// RelayState is a relay connection state shown in the UI.
type RelayState int

const (
	RelayConnecting RelayState = iota
	RelayLive
	RelayReconnecting
)

// StaticState reports whether game data is available.
type StaticState int

const (
	StaticLoading StaticState = iota
	StaticReady
	StaticFailed
)

// Fetch selects the optional table groups every region subscribes to.
type Fetch = backend.Fetch

// Getter consts for old relay.State compatibility in the UI.
const (
	StateConnecting   = RelayState(RelayConnecting)
	StateLive         = RelayState(RelayLive)
	StateReconnecting = RelayState(RelayReconnecting)
)

// ID is a 64-bit entity id. The HTTP API sends ids as strings, so it is
// parsed without going through a float.
type ID uint64

func (id *ID) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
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

// GameLocales are the game-data languages BitCraft publishes.
var GameLocales = []string{
	"en", "de", "es", "fr", "jp", "pl", "pt-BR", "ru", "zh-Hans", "zh-Hant",
}

// GameLocaleTag returns the BCP-47 tag for a game-data language code.
func GameLocaleTag(code string) string {
	if code == "jp" {
		return "ja"
	}
	return code
}

// ValidGameLocale reports whether code is a language BitCraft publishes.
func ValidGameLocale(code string) bool {
	for _, l := range GameLocales {
		if l == code {
			return true
		}
	}
	return false
}

var playerActionTypes = []string{
	"none",
	"attack",
	"destroyPaving",
	"stationaryEmote",
	"extract",
	"paveTile",
	"spawnCargo",
	"build",
	"deconstruct",
	"repairBuilding",
	"resupplyClaim",
	"cargoPickUp",
	"terraform",
	"deployDeployable",
	"storeDeployable",
	"sleep",
	"teleport",
	"death",
	"climb",
	"useItem",
	"craft",
	"convertItems",
	"playerMove",
	"deployableMove",
	"resupplyEmpireNode",
	"setHome",
	"useElevator",
	"mobileEmote",
	"placePillarShaping",
	"destroyPillarShaping",
	"abilityCustom",
	"prospect",
	"placePlaceable",
	"interactPlaceable",
}

// ActionTypeName returns the game's name for an action type index.
func ActionTypeName(index int) string {
	if index >= 0 && index < len(playerActionTypes) {
		return playerActionTypes[index]
	}
	return ""
}

// Hub wraps the native backend and presents the UI-facing types.
type Hub struct {
	log      *slog.Logger
	cacheDir string

	native backend.Backend

	mu      sync.Mutex
	persist func([]Account)
	notify  func([]Event)
	closer  io.Closer

	static     atomic.Pointer[Static]
	catalogVer atomic.Int64
	catalogMu  sync.Mutex
}

// NewHub creates the backend wrapper.
func NewHub(log *slog.Logger, cacheDir string) (*Hub, error) {
	native, err := backend.NewBackend()
	if err != nil {
		return nil, err
	}
	return &Hub{log: log, cacheDir: cacheDir, native: native}, nil
}

func (h *Hub) SetPersist(fn func([]Account)) {
	h.mu.Lock()
	h.persist = fn
	h.mu.Unlock()
}

func (h *Hub) SetNotify(fn func([]Event)) {
	h.mu.Lock()
	h.notify = fn
	h.mu.Unlock()
}

// Start starts the backend with the saved accounts.
func (h *Hub) Start(parent context.Context, accounts []Account) {
	h.catalogMu.Lock()
	h.static.Store(nil)
	h.catalogVer.Store(0)
	h.catalogMu.Unlock()
	cfg := backend.Config{
		CacheDir:  h.cacheDir,
		UserAgent: "BitCraft_Monitor/0.1 (+https://github.com/hu-ja-ja/BitCraft_Monitor)",
	}
	rawAccounts := make([]backend.Account, 0, len(accounts))
	for _, a := range accounts {
		rawAccounts = append(rawAccounts, toBackendAccount(a))
	}
	closer := h.native.Start(
		cfg,
		rawAccounts,
		func(events []backend.Event) error {
			defer h.recoverCallback("backend events")
			converted := make([]Event, len(events))
			for i, e := range events {
				converted[i] = fromBackendEvent(e)
			}
			h.mu.Lock()
			notify := h.notify
			h.mu.Unlock()
			if notify != nil {
				notify(converted)
			}
			return nil
		},
		func(accounts []backend.Account) error {
			defer h.recoverCallback("backend accounts")
			converted := make([]Account, len(accounts))
			for i, a := range accounts {
				converted[i] = fromBackendAccount(a)
			}
			h.mu.Lock()
			persist := h.persist
			h.mu.Unlock()
			if persist != nil {
				persist(converted)
			}
			return nil
		},
		func(level int, msg string) error {
			if h.log == nil {
				return nil
			}
			switch level {
			case 0:
				h.log.Debug(msg)
			case 1:
				h.log.Info(msg)
			case 2:
				h.log.Warn(msg)
			default:
				h.log.Error(msg)
			}
			return nil
		},
	)
	h.mu.Lock()
	h.closer = closer
	h.mu.Unlock()
	if parent != nil {
		go func() {
			<-parent.Done()
			h.Stop()
		}()
	}
}

func (h *Hub) recoverCallback(where string) {
	if r := recover(); r != nil && h.log != nil {
		h.log.Error("panic recovered", "in", where, "panic", r)
	}
}

// Stop stops the backend.
func (h *Hub) Stop() {
	h.mu.Lock()
	closer := h.closer
	h.closer = nil
	h.mu.Unlock()
	if closer != nil {
		_ = closer.Close()
	}
}

// Accounts returns the tracked accounts.
func (h *Hub) Accounts() []Account {
	raw := h.native.Accounts()
	out := make([]Account, len(raw))
	for i, a := range raw {
		out[i] = fromBackendAccount(a)
	}
	return out
}

// AddAccount tracks a player once.
func (h *Hub) AddAccount(p Player) bool {
	return h.native.AddAccount(backend.Player{
		EntityID:   uint64(p.EntityID),
		Username:   p.Username,
		Region:     p.Region,
		SignedIn:   p.SignedIn,
		LastActive: p.LastActive,
		LastLogin:  p.LastLogin,
	})
}

// RemoveAccount stops tracking a player.
func (h *Hub) RemoveAccount(id uint64) { h.native.RemoveAccount(id) }

// SetAccountWindowKey sets the manual game-window match for one account.
func (h *Hub) SetAccountWindowKey(id uint64, key string) {
	h.native.SetAccountWindowKey(id, key)
}

// MoveAccount moves the tracked account to index to.
func (h *Hub) MoveAccount(id uint64, to int) bool {
	return h.native.MoveAccount(id, to)
}

// SetFetch changes which optional table groups regions subscribe to.
func (h *Hub) SetFetch(f Fetch) { h.native.SetFetch(f) }

// SetGameLocale switches the language of displayed game names.
func (h *Hub) SetGameLocale(locale string) { h.native.SetGameLocale(locale) }

// SetPingInterval sets how often live connections ping the relay.
func (h *Hub) SetPingInterval(d time.Duration) {
	h.native.SetPingIntervalMillis(d.Milliseconds())
}

// Search finds players by name.
func (h *Hub) Search(ctx context.Context, query string) ([]Player, error) {
	raw, err := h.native.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	out := make([]Player, len(raw))
	for i, p := range raw {
		out[i] = Player{
			EntityID:   ID(p.EntityID),
			Username:   p.Username,
			Region:     int(p.Region),
			SignedIn:   p.SignedIn,
			LastActive: p.LastActive,
			LastLogin:  p.LastLogin,
		}
	}
	return out, nil
}

// Snapshot builds the overlay frame.
func (h *Hub) Snapshot() Snapshot {
	raw := h.native.Snapshot()
	h.refreshCatalog(raw.CatalogVersion)
	accounts := make([]AccountView, len(raw.Accounts))
	for i, a := range raw.Accounts {
		accounts[i] = fromBackendView(a)
	}
	return Snapshot{
		Now:         time.UnixMicro(raw.NowMicros),
		Relay:       RelayState(raw.Relay),
		RelayPingMs: raw.RelayPingMs,
		Static:      int(raw.Static),
		Accounts:    accounts,
	}
}

func (h *Hub) refreshCatalog(version int64) {
	if version == 0 || version <= h.catalogVer.Load() {
		return
	}
	h.catalogMu.Lock()
	defer h.catalogMu.Unlock()
	if version <= h.catalogVer.Load() {
		return
	}
	cat := h.native.Catalog()
	st := buildStatic(&cat)
	h.static.Store(st)
	h.catalogVer.Store(version)
}

// Static returns the localized game-data view most recently built by Snapshot.
func (h *Hub) Static() *Static {
	return h.static.Load()
}

// StaticStatus returns the loading state.
func (h *Hub) StaticStatus() (StaticState, error) {
	snap := h.native.Snapshot()
	return StaticState(snap.Static), nil
}

// ---- conversions ----

func toBackendAccount(a Account) backend.Account {
	asset := make([]int, len(a.AssetRegions))
	copy(asset, a.AssetRegions)
	return backend.Account{
		EntityID:     a.EntityID,
		Username:     a.Username,
		Region:       a.Region,
		AssetRegions: asset,
		WindowKey:    a.WindowKey,
	}
}

func fromBackendAccount(a backend.Account) Account {
	asset := make([]int, len(a.AssetRegions))
	copy(asset, a.AssetRegions)
	return Account{
		EntityID:     a.EntityID,
		Username:     a.Username,
		Region:       a.Region,
		AssetRegions: asset,
		WindowKey:    a.WindowKey,
	}
}

func fromBackendView(v backend.AccountView) AccountView {
	out := AccountView{
		EntityID:     v.EntityID,
		Username:     v.Username,
		Region:       v.Region,
		WindowKey:    v.WindowKey,
		RegionName:   v.RegionName,
		HasData:      v.HasData,
		Connected:    v.Connected,
		Online:       v.Online,
		Stamina:      v.Stamina,
		MaxStamina:   v.MaxStamina,
		Satiation:    v.Satiation,
		MaxSatiation: v.MaxSatiation,
		Health:       v.Health,
		MaxHealth:    v.MaxHealth,
		Attacking:    v.Attacking,
		Stunned:      v.Stunned,
		KnockedOut:   v.KnockedOut,
	}
	if v.Current != nil {
		out.Current = &CurrentAction{
			ActionType: int(v.Current.ActionType),
			RecipeID:   int(v.Current.RecipeID),
			Name:       v.Current.Name,
			Target:     v.Current.Target,
			HasTarget:  v.Current.HasTarget,
			Value:      v.Current.Value,
			Max:        v.Current.Max,
			Paused:     v.Current.Paused,
		}
	}
	if n := len(v.Passive); n > 0 {
		out.Passive = make([]PassiveCraft, n)
		for i, pc := range v.Passive {
			out.Passive[i] = PassiveCraft{
				RecipeID:  int(pc.RecipeID),
				Name:      pc.Name,
				Building:  pc.Building,
				CityID:    pc.CityID,
				City:      pc.City,
				Region:    pc.Region,
				Status:    int(pc.Status),
				ETA:       unixMicros(pc.EtaMicros),
				Remaining: time.Duration(pc.RemainingMs) * time.Millisecond,
				Count:     int(pc.Count),
			}
		}
	}
	if n := len(v.Placeables); n > 0 {
		out.Placeables = make([]Placeable, n)
		for i, pl := range v.Placeables {
			out.Placeables[i] = Placeable{
				PlaceableID: int(pl.PlaceableID),
				Name:        pl.Name,
				Remaining:   time.Duration(pl.RemainingMs) * time.Millisecond,
				Count:       int(pl.Count),
			}
		}
	}
	if n := len(v.Buffs); n > 0 {
		out.Buffs = make([]ActiveBuff, n)
		for i, b := range v.Buffs {
			ab := ActiveBuff{
				ID:         int(b.ID),
				Name:       b.Name,
				Category:   BuffCategory(b.Category),
				Family:     b.Family,
				Icon:       rune(b.Icon),
				Beneficial: b.Beneficial,
				Remaining:  time.Duration(b.RemainingMs) * time.Millisecond,
				Persistent: b.Persistent,
			}
			if sn := len(b.Stats); sn > 0 {
				ab.Stats = make([]ActiveBuffStat, sn)
				for j, s := range b.Stats {
					ab.Stats[j] = ActiveBuffStat{Name: s.Name, Value: s.Value, Percent: s.Percent}
				}
			}
			out.Buffs[i] = ab
		}
	}
	if v.Travel != nil {
		out.Travel = &Travel{Walking: v.Travel.Walking, EndsAt: unixMicros(v.Travel.EndsAtMicros)}
	}
	if v.Position != nil {
		out.Position = &Position{X: v.Position.X, Z: v.Position.Z, Dimension: int(v.Position.Dimension)}
	}
	if v.IdleSinceMicros != 0 {
		out.IdleSince = unixMicros(v.IdleSinceMicros)
	}
	return out
}

func fromBackendEvent(e backend.Event) Event {
	return Event{
		Kind:                  EventKind(e.Kind),
		AccountID:             e.AccountID,
		RecipeID:              int(e.RecipeID),
		PlaceableID:           int(e.PlaceableID),
		Building:              e.Building,
		BuildingName:          e.BuildingName,
		BuildingDescriptionID: int(e.BuildingDescriptionID),
		ResourceID:            int(e.ResourceID),
		TargetName:            e.TargetName,
		Count:                 int(e.Count),
		Value:                 e.Value,
		Max:                   e.Max,
		Used:                  e.Used,
		Loss:                  e.Loss,
		Spawn: SpawnRef{
			Type:  SpawnType(e.Spawn.Type),
			ID:    int(e.Spawn.ID),
			Group: e.Spawn.Group,
		},
		EntityID: e.EntityID,
	}
}

func unixMicros(us int64) time.Time {
	if us == 0 {
		return time.Time{}
	}
	return time.UnixMicro(us)
}

func buildStatic(c *backend.Catalog) *Static {
	s := &Static{Parts: map[string]time.Time{}, cache: &staticCache{}}
	s.Recipes = make(map[int]Recipe, len(c.Recipes))
	s.Items = make(map[int]string, len(c.Items))
	s.Cargo = make(map[int]string, len(c.Cargo))
	s.Buildings = make(map[int]string, len(c.Buildings))
	s.Placeables = make(map[int]string, len(c.Placeables))
	s.PlaceableTags = make(map[int]string, len(c.PlaceableTags))
	s.PlaceableTiers = make(map[int]int, len(c.PlaceableTiers))
	s.SpawnPlaceables = make(map[int]bool, len(c.SpawnPlaceables))
	s.PlaceableGrowth = make(map[int]bool, len(c.PlaceableGrowth))
	s.PlaceableFinal = make(map[int]bool, len(c.PlaceableFinal))
	s.PlaceableCare = make(map[int]int, len(c.PlaceableCare))
	s.Resources = make(map[int]Resource, len(c.Resources))
	s.Buffs = make(map[int]Buff, len(c.Buffs))
	s.BuffOrigins = make(map[int][]BuffOrigin, len(c.Buffs))
	s.BuffGroupNames = make(map[string]string, len(c.BuffGroupNames))
	s.StatNames = make(map[int]string, len(c.StatNames))
	s.Constructions = make(map[int]Construction, len(c.Constructions))
	s.Terraforms = make(map[int]int, len(c.Terraforms))
	s.SpawnGroupLabels = make(map[string]string, len(c.SpawnGroupLabels))
	s.PlaceableGroupLabels = make(map[string]string, len(c.PlaceableGroupLabels))
	for _, r := range c.Recipes {
		rec := Recipe{
			ID:      int(r.ID),
			Name:    r.Name,
			Time:    r.Time,
			Actions: int(r.Actions),
			Outputs: convertStacks(r.Outputs),
			Inputs:  convertStacks(r.Inputs),
		}
		s.Recipes[rec.ID] = rec
	}
	for _, e := range c.Items {
		s.Items[int(e.ID)] = e.Name
	}
	for _, e := range c.Cargo {
		s.Cargo[int(e.ID)] = e.Name
	}
	for _, e := range c.Buildings {
		s.Buildings[int(e.ID)] = e.Name
	}
	for _, e := range c.Placeables {
		s.Placeables[int(e.ID)] = e.Name
	}
	for _, e := range c.PlaceableTags {
		s.PlaceableTags[int(e.ID)] = e.Name
	}
	for _, e := range c.PlaceableTiers {
		s.PlaceableTiers[int(e.ID)] = int(e.Value)
	}
	for _, id := range c.SpawnPlaceables {
		s.SpawnPlaceables[int(id)] = true
	}
	for _, e := range c.PlaceableGrowth {
		s.PlaceableGrowth[int(e.ID)] = e.Value
	}
	for _, r := range c.Resources {
		s.Resources[int(r.ID)] = Resource{Name: r.Name, MaxHealth: r.MaxHealth}
	}
	for _, b := range c.Buffs {
		id := int(b.ID)
		bf := Buff{
			Name:       b.Name,
			RawName:    b.RawName,
			BuffType:   b.BuffType,
			Category:   BuffCategory(b.Category),
			Beneficial: b.Beneficial,
			Icon:       rune(b.Icon),
		}
		if n := len(b.Stats); n > 0 {
			bf.Stats = make([]BuffStat, n)
			for i, st := range b.Stats {
				bf.Stats[i] = BuffStat{Type: int(st.Type), Value: st.Value, Percent: st.Percent}
			}
		}
		s.Buffs[id] = bf
		if n := len(b.Origins); n > 0 {
			origins := make([]BuffOrigin, n)
			for i, o := range b.Origins {
				origins[i] = BuffOrigin{
					Kind:   BuffOriginKind(o.Kind),
					ID:     int(o.ID),
					Name:   o.Name,
					Chance: o.Chance,
				}
			}
			s.BuffOrigins[id] = origins
		}
	}
	for _, e := range c.StatNames {
		s.StatNames[int(e.ID)] = e.Name
	}
	for _, con := range c.Constructions {
		s.Constructions[int(con.ID)] = Construction{
			Name:       con.Name,
			Actions:    int(con.Actions),
			BuildingID: int(con.BuildingID),
		}
	}
	for _, e := range c.Terraforms {
		s.Terraforms[int(e.ID)] = int(e.Value)
	}
	for _, e := range c.BuffGroupNames {
		s.BuffGroupNames[e.Key] = e.Name
	}
	for _, e := range c.SpawnGroupLabels {
		s.SpawnGroupLabels[e.Key] = e.Name
	}
	for _, e := range c.PlaceableGroupLabels {
		s.PlaceableGroupLabels[e.Key] = e.Name
	}
	for _, id := range c.PlaceableFinal {
		s.PlaceableFinal[id] = true
	}
	for _, e := range c.PlaceableCare {
		s.PlaceableCare[int(e.ID)] = int(e.Value)
	}
	return s
}

func convertStacks(in []backend.Stack) []Stack {
	out := make([]Stack, len(in))
	for i, s := range in {
		out[i] = Stack{ItemType: int(s.ItemType), ItemID: int(s.ItemID), Quantity: int(s.Quantity)}
	}
	return out
}
