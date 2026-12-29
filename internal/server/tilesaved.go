package server

// tilesaved.go — whether what is saved in a tile is what runs, for a
// person's agent that reports of a tile agent's work (docs/protocol/
// delegation.md §Where a tile stands, §Agent sessions). A turn's end is when
// the builds begin: at that moment the tile's backend still says what the
// version before it was, and a report written from it would be wrong some
// seconds later. So a session whose turn is over says `settling` until what
// it let go of runs or doesn't, two minutes at most, and its agent is told
// that the session changed once that is over; and GET /delegate/tile says of
// each tile how what is saved in it stands (`saved`). The daemon answers
// both (internal/boot/turnsettle.go).

// TileWorkHooks is what the daemon knows of the work in a tile; nil (tests):
// it isn't said.
type TileWorkHooks struct {
	// TileWorking is how many agent sessions, anybody's, work in tile now.
	TileWorking func(tile string) int
	// TileSaved is how what is saved in tile stands.
	TileSaved func(tile string) TileSaved
	// TurnSettling: the turn of session id is over, and what it saved is
	// still being built or started.
	TurnSettling func(id string) bool
}

// The states of what is saved in a tile (TileSaved.State).
const (
	SavedLive     = "live"     // it is what the tile serves, or will at its first call
	SavedBuilding = "building" // it is being built or started now
	SavedFailed   = "failed"   // it doesn't build or start
	SavedHeld     = "held"     // an agent session works on the tile: it goes live when that one stops
	SavedPaused   = "paused"   // the tile's live reload is paused: it reaches nothing
	SavedBranch   = "branch"   // it goes to a deployment that is assigned a branch, while the work tree is on that one
)

// TileSaved is how what is saved in a tile stands.
type TileSaved struct {
	State string `json:"state"`
	// Why: with "failed", what the build or the start said.
	Why string `json:"why,omitempty"`
	// Serves: with "failed", a version from before serves on.
	Serves bool `json:"serves,omitempty"`
	// Deployment is where saves go, where that isn't the one people use.
	Deployment string `json:"deployment,omitempty"`
}
