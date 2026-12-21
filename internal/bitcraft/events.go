package bitcraft

// EventKind is a user-facing notification.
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

// Event is a notification candidate.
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
