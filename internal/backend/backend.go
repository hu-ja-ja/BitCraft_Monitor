// Package backend is the native backend module: relay connections, state,
// game data and notification detection implemented in Rust.
package backend

import (
	"context"
	"io"
)

// Config configures the backend.
type Config struct {
	CacheDir  string
	UserAgent string
}

// Account is one tracked player as the backend sees it.
type Account struct {
	EntityID     uint64
	Username     string
	Region       int
	AssetRegions []int
	WindowKey    string
}

// Player is a search hit or profile.
type Player struct {
	EntityID   uint64
	Username   string
	Region     int
	SignedIn   bool
	LastActive int64
	LastLogin  int64
}

// Fetch selects the optional table groups.
type Fetch struct {
	Health     bool
	Satiation  bool
	Current    bool
	Passive    bool
	Placeables bool
	Spawns     bool
}

// RelayState is a connection state shown in the UI.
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

// EventKind is a user-facing notification candidate.
type EventKind int

const (
	EventStaminaFull EventKind = iota
	EventPassiveDone
	EventPlaceableGrown
	EventCraftDone
	EventGatherDone
	EventTravelDone
	EventBuildDone
	EventTerraformDone
	EventSatiationChanged
	EventHealthChanged
	EventSpawn
)

// SpawnType is the kind of descriptor row a spawn refers to.
type SpawnType int

const (
	SpawnPlaceable SpawnType = iota
	SpawnResource
	SpawnBuilding
)

// SpawnRef identifies one alertable spawn and the group it belongs to.
type SpawnRef struct {
	Type  SpawnType
	ID    int
	Group string
}

// Event is a notification candidate. Times are not part of the contract.
type Event struct {
	Kind                  EventKind
	AccountID             uint64
	RecipeID              int
	PlaceableID           int
	Building              uint64
	BuildingName          string
	BuildingDescriptionID int
	ResourceID            int
	TargetName            string
	Count                 int
	Value                 float64
	Max                   float64
	Used                  float64
	Loss                  float64
	Spawn                 SpawnRef
	EntityID              uint64
}

// ActiveBuffStat is one displayed buff effect.
type ActiveBuffStat struct {
	Name    string
	Value   float64
	Percent bool
}

// CurrentAction is the job an account is working on.
type CurrentAction struct {
	ActionType int
	RecipeID   int
	Name       string
	Target     uint64
	HasTarget  bool
	Value      float64
	Max        float64
	Paused     bool
}

// PassiveCraft is one passive craft owned by an account.
type PassiveCraft struct {
	RecipeID    int
	Name        string
	Building    string
	CityID      uint64
	City        string
	Region      int
	Status      int
	EtaMicros   int64
	RemainingMs int64
	Count       int
}

// Placeable is one growing placeable owned by an account.
type Placeable struct {
	PlaceableID int
	Name        string
	RemainingMs int64
	Count       int
}

// Travel is the player's current movement.
type Travel struct {
	Walking      bool
	EndsAtMicros int64
}

// Position is the account's location in small hex tile offset coordinates.
type Position struct {
	X         float64
	Z         float64
	Dimension int
}

// ActiveBuff is one buff currently on an account.
type ActiveBuff struct {
	ID          int
	Name        string
	Category    string
	Family      string
	Icon        int32
	Beneficial  bool
	RemainingMs int64
	Persistent  bool
	Stats       []ActiveBuffStat
}

// AccountView is one account's display state.
type AccountView struct {
	EntityID        uint64
	Username        string
	Region          int
	WindowKey       string
	RegionName      string
	HasData         bool
	Connected       bool
	Online          bool
	Stamina         float64
	MaxStamina      float64
	Satiation       float64
	MaxSatiation    float64
	Health          float64
	MaxHealth       float64
	Current         *CurrentAction
	Passive         []PassiveCraft
	Placeables      []Placeable
	Buffs           []ActiveBuff
	Travel          *Travel
	Position        *Position
	Attacking       bool
	Stunned         bool
	KnockedOut      bool
	IdleSinceMicros int64
}

// Snapshot is everything the overlay needs for one frame.
type Snapshot struct {
	NowMicros      int64
	Relay          RelayState
	RelayPingMs    int64
	Static         StaticState
	CatalogVersion int64
	Accounts       []AccountView
}

// Stack is one item or cargo stack in a recipe.
type Stack struct {
	ItemType int
	ItemID   int
	Quantity int
}

// Recipe is the trimmed recipe data the monitor needs.
type Recipe struct {
	ID      int
	Name    string
	Time    float64
	Actions int
	Outputs []Stack
	Inputs  []Stack
}

// Resource is the trimmed resource node data.
type Resource struct {
	ID        int
	Name      string
	MaxHealth float64
}

// Construction is one building construction recipe.
type Construction struct {
	ID         int
	Name       string
	Actions    int
	BuildingID int
}

// BuffStat is one effect of a buff.
type BuffStat struct {
	Type    int
	Value   float64
	Percent bool
}

// BuffOrigin is one concrete thing that grants a buff.
type BuffOrigin struct {
	Kind   string
	ID     int
	Name   string
	Chance float64
}

// Buff is a trimmed buff description.
type Buff struct {
	ID         int
	Name       string
	RawName    string
	BuffType   string
	Category   string
	Beneficial bool
	Icon       int32
	Stats      []BuffStat
	Origins    []BuffOrigin
}

// IDName is an id-to-name catalog entry.
type IDName struct {
	ID   int
	Name string
}

// IDInt is an id-to-int catalog entry.
type IDInt struct {
	ID    int
	Value int
}

// IDBool is an id-to-bool catalog entry.
type IDBool struct {
	ID    int
	Value bool
}

// StringName is a string key to localized name catalog entry.
type StringName struct {
	Key  string
	Name string
}

// Catalog is the localized game-data view the UI uses for names, filters and
// history rendering.
type Catalog struct {
	Recipes         []Recipe
	Items           []IDName
	Cargo           []IDName
	Buildings       []IDName
	Placeables      []IDName
	PlaceableTags   []IDName
	PlaceableTiers  []IDInt
	SpawnPlaceables []int
	PlaceableGrowth []IDBool
	// PlaceableFinal lists the completed placeable descriptors; intermediate
	// forms that turn into another placeable when grown or interacted with
	// are left out.
	PlaceableFinal []int
	// PlaceableCare lists tameable-animal care states with their lifecycle
	// rank (1=hungry, 2=thirsty, 3=sick).
	PlaceableCare        []IDInt
	Resources            []Resource
	Buffs                []Buff
	StatNames            []IDName
	Constructions        []Construction
	Terraforms           []IDInt
	BuffGroupNames       []StringName
	SpawnGroupLabels     []StringName
	PlaceableGroupLabels []StringName
}

// Backend is the monitor backend.
//
//mygo:native
type Backend interface {
	// Start runs the backend until the returned closer is closed.
	Start(cfg Config, accounts []Account,
		onEvents func([]Event) error,
		onAccounts func([]Account) error,
		onLog func(level int, msg string) error) io.Closer
	// Snapshot returns the current UI state.
	Snapshot() Snapshot
	// Catalog returns the current localized game-data catalog.
	Catalog() Catalog
	// Accounts returns the tracked accounts.
	Accounts() []Account
	// AddAccount tracks a player once.
	AddAccount(p Player) bool
	// RemoveAccount stops tracking a player.
	RemoveAccount(id uint64)
	// SetAccountWindowKey sets an account's manual window key.
	SetAccountWindowKey(id uint64, key string)
	// MoveAccount moves an account to index to.
	MoveAccount(id uint64, to int) bool
	// SetFetch changes the optional table groups.
	SetFetch(f Fetch)
	// SetGameLocale switches the game-data language.
	SetGameLocale(locale string)
	// SetPingIntervalMillis sets how often live connections ping.
	SetPingIntervalMillis(ms int64)
	// Search finds players by name.
	Search(ctx context.Context, query string) ([]Player, error)
}
