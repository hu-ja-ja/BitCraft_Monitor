package bitcraft

import (
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// Account is a tracked player.
type Account struct {
	EntityID uint64 `json:"entity_id"`
	Username string `json:"username"`
	Region   int    `json:"region"`
	// AssetRegions are regions the player left but where owned assets
	// (passive crafts, growing placeables) still need watching. Empty when
	// the player is only in Region.
	AssetRegions []int `json:"asset_regions,omitempty"`
	// WindowKey optionally names the game window for this account: a local
	// Windows username (native multibox) or a Sandboxie sandbox name.
	// Empty means resolve it from bitcraft-preview's config.
	WindowKey string `json:"window_key,omitempty"`
}

// PassiveCraft is one passive craft owned by an account.
type PassiveCraft struct {
	RecipeID  int
	Name      string
	Building  string
	Status    int // 0 queued, 1 processing, 2 complete
	ETA       time.Time
	Remaining time.Duration
	Count     int // crafts merged into this entry
}

// Travel is the player's current movement.
type Travel struct {
	Walking bool
	// EndsAt is the end of the last move leg. The server never sends an
	// arrival row, so this is what tells a finished walk from a stopped one.
	EndsAt time.Time
}

// Placeable is one growing placeable owned by an account.
type Placeable struct {
	PlaceableID int
	Name        string
	Remaining   time.Duration
	Count       int // placeables of this kind merged into one entry
}

// CurrentAction is the job the player is working on right now. Value/Max
// are the project's action count, the resource's health or the terraform
// progress and required actions.
type CurrentAction struct {
	ActionType int
	RecipeID   int
	Name       string
	Target     uint64
	HasTarget  bool
	Value      float64
	Max        float64
	// Paused is set while the action is only remembered because the player
	// stopped working without moving, such as during stamina recovery.
	Paused bool
}

// ActiveBuff is one buff currently on an account.
type ActiveBuff struct {
	ID         int
	Name       string
	Category   BuffCategory
	Family     string
	Icon       rune
	Beneficial bool
	Remaining  time.Duration
	Persistent bool
	Stats      []ActiveBuffStat
}

// ActiveBuffStat is one effect of an active buff, with its displayed name.
type ActiveBuffStat struct {
	Name    string
	Value   float64
	Percent bool
}

// AccountView is one account's display state.
type AccountView struct {
	EntityID     uint64
	Username     string
	Region       int
	WindowKey    string
	RegionName   string
	HasData      bool
	Connected    bool
	Online       bool
	Stamina      float64
	MaxStamina   float64
	Satiation    float64
	MaxSatiation float64
	Health       float64
	MaxHealth    float64
	Current      *CurrentAction
	Passive      []PassiveCraft
	Placeables   []Placeable
	Buffs        []ActiveBuff
	Travel       *Travel
	Attacking    bool
	// IdleSince is when the player started standing still without work or
	// other activity. Zero while moving, working, offline or unknown.
	IdleSince time.Time
}

// Snapshot is everything the overlay needs for one frame.
type Snapshot struct {
	Now         time.Time
	Relay       relay.State
	RelayPingMs int64 // the slowest live region's ping, 0 when unknown
	Static      int   // 0 loading, 1 ready, 2 failed
	Accounts    []AccountView
}

const (
	PassiveQueued     = 0
	PassiveProcessing = 1
	PassiveComplete   = 2
)

// Player action types, in the order of playerActionTypes in action.go. Only
// the types the app generates or switches on are named.
const (
	ActionAttack         = 1
	ActionExtract        = 4
	ActionBuild          = 7
	ActionTerraform      = 12
	ActionCraft          = 20
	ActionPlayerMove     = 22
	ActionDeployableMove = 23
)
