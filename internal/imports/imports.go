// Package imports keeps imported tiles up to date (D289): a tile whose code
// is a git repository's, or a folder of one, runs one version of it on its
// main deployment, and this package decides when that version moves.
//
// What it does, in order: a check asks the repository what it publishes
// now (one ls-remote, Remote.Heads) at a time of the day that is the
// import's own; what is newer than the version the tile runs goes into the
// import's state file, data/imports/<TileKey>.json, with the moment this
// workspace first saw it; a version whose wait has passed since then, and
// that the repository still publishes, is installed (fetched into the
// stage, recorded as a checkpoint, deployed to main by the plane) or, in
// mode notify, the tile's managers are told. The state file is what the
// checker observed: rewritten freely, never under the record's CAS, and
// losing it only delays updates. What the tile *is* — the source, the
// policy, the version it runs, a hold — is the import field of its
// deployment record (internal/deployments, D288), changed only through the
// Plane.
//
// One loop serves every import: a one-shot timer to the earliest deadline
// (a check, or the end of a version's wait), a kick, and a pass at start
// for the deadlines that passed while xbind was down. It iterates the
// plane's import records, never the workspace. Remote calls run at most
// four at a time, never under a lock; an install's build is awaited by a
// goroutine of its own, so the loop keeps serving the other tiles.
//
// The acts people take (check, update, roll back, hold, resume, settings,
// fetch for a diff, detach) are the Service's methods; who may take them
// is the caller's to decide.
package imports

import (
	"context"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// Plane is what the checker needs of the deployment plane
// (*deployments.Plane implements it; spec §9).
type Plane interface {
	// Imports is every active record that has an import.
	Imports() []deployments.ImportedTile
	ImportOf(tile string) (deployments.ImportedTile, bool)
	// InstallImport records the checkpoint from the stage, judges it (an
	// *deployments.ImportReview unless o.Reviewed) and queues the deploy
	// to main; on the swap the record's current moves and o's hold applies.
	InstallImport(ctx context.Context, tile string, f gitsrc.Fetched, st gitsrc.Stage, o deployments.ImportInstall) (deploy int64, err error)
	// WaitImport waits for a deploy InstallImport queued: ok, or the
	// sentence that says why not.
	WaitImport(ctx context.Context, tile string, deploy int64) (ok bool, errText string, err error)
	// RecordImportVersion records a version's checkpoint without a deploy
	// (for the diff).
	RecordImportVersion(ctx context.Context, tile string, f gitsrc.Fetched, st gitsrc.Stage) (checkpoint string, err error)
	// SetImport changes the import field under the record's CAS.
	SetImport(ctx context.Context, tile, by string, change func(*deployments.ImportRecord) error) (deployments.ImportedTile, error)
	DetachImport(ctx context.Context, tile, by string) error
	// PublishImport is the `imports` event, filtered per reader.
	PublishImport(tile, op string, data map[string]any)
	// ImportRan is the versions main ran by an install of the import,
	// newest first (the deploy log's): what a roll back may name.
	ImportRan(ctx context.Context, tile string) []gitsrc.Version
	// MoveImport points the import at the address its repository moved to
	// — spec and URL, nothing else of the record — when it is still at
	// from, and keeps from's spec in the record's movedFrom (the review of
	// 2026-12-07).
	MoveImport(ctx context.Context, tile, by, from string, to gitsrc.Source) (deployments.ImportedTile, error)
}

// Remote is the repository side (*gitsrc.Remote plus the stages; spec §2.2).
type Remote interface {
	Heads(ctx context.Context, src gitsrc.Source) (gitsrc.Heads, error)
	Fetch(ctx context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (gitsrc.Fetched, error)
	Publishes(ctx context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (bool, error)
	// NewStage is the tile's stage, <workspace>/.xbin/imports/<tileKey>.git,
	// made when missing; RemoveStage removes it.
	NewStage(tileKey string) (gitsrc.Stage, error)
	RemoveStage(tileKey string) error
}

// Notifier tells a tile's managers. The adapter knows who they are, keeps
// the alert where GET /alerts finds it, and rate-limits pushes as the
// partition-switch notices are (15 min per tile); this package calls Push
// once per state and version (State.Told).
type Notifier interface {
	// Alert sets the tile's imports alert; nil clears it.
	Alert(tile string, a *Alert)
	// Push sends kind with title and body to the tile's managers' devices.
	Push(tile, kind, title, body string)
}

// Alert is a tile's imports alert for its managers.
type Alert struct {
	Level   string `json:"level"` // "warn"
	Kind    string `json:"kind"`  // AlertUpdate, AlertReview, AlertFailed, AlertUnreachable, AlertMoved
	Message string `json:"message"`
}

// The alert kinds (and push kinds, prefixed "tile.").
const (
	AlertUpdate      = "import-update"      // mode notify: a version waits for a person
	AlertReview      = "import-review"      // a version only a person may install
	AlertFailed      = "import-failed"      // an update didn't go through
	AlertUnreachable = "import-unreachable" // the last three checks failed
	AlertMoved       = "import-moved"       // the import's address redirects: nothing installs until a manager follows it there (or stays)
)

// Settings reads the workspace's defaults (*wssettings.Store implements it).
type Settings interface {
	ImportDefaults() wssettings.ImportDefaults
}

// Clock is the time and the one-shot timers the service uses (tests stand
// in; RealClock otherwise). There is no ticker: a timer is set for a known
// instant.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// Timer is a one-shot timer.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// The ops of the `imports` event this package publishes (POST /imports
// publishes "imported").
const (
	OpChecked    = "checked"    // {error?, next}
	OpAvailable  = "available"  // {commit, tag?}: a version newer than the tile runs was seen
	OpInstalling = "installing" // {commit, tag?, by, deploy}
	OpUpdated    = "updated"    // {commit, tag?, by, deploy}
	OpFailed     = "failed"     // {commit, tag?, error, deploy?}
	OpReview     = "review"     // {commit, tag?, why}
	OpHeld       = "held"       // {commit, by, why}
	OpResumed    = "resumed"    // {by}
	OpSettings   = "settings"   // {policy, follow, by}
	OpDetached   = "detached"   // {by}
	OpMoved      = "moved"      // {to, url, again?}: a check found the address redirects (State.Moved); {from, to, by} once a manager followed it; {stay, by} once they stayed
)

// By is who an act is xbind's own.
const By = "xbind"
