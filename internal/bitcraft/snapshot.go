package bitcraft

import "time"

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
	CityID    uint64 // claim entity ID, 0 when unclaimed or unresolved
	City      string
	Region    int
	Status    int // 0 queued, 1 processing, 2 complete
	ETA       time.Time
	Remaining time.Duration
	Count     int // crafts merged into this entry
}

// Travel is the player's current movement.
type Travel struct {
	Walking bool
	// EndsAt is the end of a timed move leg, or the last observed location
	// update of continuous movement. Go uses it to tell a finished walk from
	// a stopped one.
	EndsAt time.Time
}

// Position is the account's location in small hex tile offset coordinates.
type Position struct {
	X         float64
	Z         float64
	Dimension int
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
	Position     *Position
	Attacking    bool
	Stunned      bool
	KnockedOut   bool
	// IdleSince is when the player started standing still without work or
	// other activity. Zero while moving, working, offline or unknown.
	IdleSince time.Time
}

// Equal reports whether v and o describe the same display state.
func (v AccountView) Equal(o AccountView) bool {
	if v.EntityID != o.EntityID || v.Username != o.Username ||
		v.Region != o.Region || v.WindowKey != o.WindowKey ||
		v.RegionName != o.RegionName || v.HasData != o.HasData ||
		v.Connected != o.Connected || v.Online != o.Online ||
		v.Stamina != o.Stamina || v.MaxStamina != o.MaxStamina ||
		v.Satiation != o.Satiation || v.MaxSatiation != o.MaxSatiation ||
		v.Health != o.Health || v.MaxHealth != o.MaxHealth ||
		v.Attacking != o.Attacking || v.Stunned != o.Stunned ||
		v.KnockedOut != o.KnockedOut || !v.IdleSince.Equal(o.IdleSince) {
		return false
	}
	if !v.Current.equal(o.Current) || !v.Travel.equal(o.Travel) ||
		!v.Position.equal(o.Position) {
		return false
	}
	if len(v.Passive) != len(o.Passive) || len(v.Placeables) != len(o.Placeables) ||
		len(v.Buffs) != len(o.Buffs) {
		return false
	}
	for i := range v.Passive {
		a, b := v.Passive[i], o.Passive[i]
		if a.RecipeID != b.RecipeID || a.Name != b.Name || a.Building != b.Building ||
			a.CityID != b.CityID || a.City != b.City || a.Region != b.Region ||
			a.Status != b.Status || !a.ETA.Equal(b.ETA) ||
			a.Remaining != b.Remaining || a.Count != b.Count {
			return false
		}
	}
	for i := range v.Placeables {
		a, b := v.Placeables[i], o.Placeables[i]
		if a.PlaceableID != b.PlaceableID || a.Name != b.Name ||
			a.Remaining != b.Remaining || a.Count != b.Count {
			return false
		}
	}
	for i := range v.Buffs {
		a, b := v.Buffs[i], o.Buffs[i]
		if a.ID != b.ID || a.Name != b.Name || a.Category != b.Category ||
			a.Family != b.Family || a.Icon != b.Icon || a.Beneficial != b.Beneficial ||
			a.Remaining != b.Remaining || a.Persistent != b.Persistent ||
			len(a.Stats) != len(b.Stats) {
			return false
		}
		for j := range a.Stats {
			if a.Stats[j] != b.Stats[j] {
				return false
			}
		}
	}
	return true
}

func (a *CurrentAction) equal(b *CurrentAction) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (a *Travel) equal(b *Travel) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Walking == b.Walking && a.EndsAt.Equal(b.EndsAt)
}

func (a *Position) equal(b *Position) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Snapshot is everything the overlay needs for one frame.
type Snapshot struct {
	Now         time.Time
	Relay       RelayState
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
