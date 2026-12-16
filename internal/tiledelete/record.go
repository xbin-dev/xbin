// Package tiledelete is the holding area of deleted tiles (D351): the
// record of each delete, its journal, the per-record lock and the one way
// anything is moved into or out of the area. It knows nothing of what a
// tile's stores are — the broker's store registry does (broker
// tiledelete_stores.go) — only how a workspace-relative path is moved
// safely, and how a delete is written down so a crash at any point is
// undone or kept, never left half-done.
//
// The area is data/deleted/ (and .xbin/deleted/ only where a store's
// filesystem forces it): xbind's own, under data/ — which no sandbox sees,
// no periodic walk reads, and an older xbind never lists — one directory
// per delete, data/deleted/<id>/, holding record.json and, under tree/, each
// moved store at its workspace-relative path.
//
// Nothing here removes anything from the area but a rolled-back record
// (RemoveRolledBack), and that only once it holds nothing but empty
// directories, the record and the copies the journal names.
package tiledelete

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// Dir is the holding area, workspace-relative; XbinDir is its twin for the
// stores under .xbin/ when .xbin is on another filesystem than data/.
const (
	Dir     = "data/deleted"
	XbinDir = ".xbin/deleted"
	// RecordFile is each delete's record, in its directory.
	RecordFile = "record.json"
	// TreeDir is where the moved stores are, under a delete's directory
	// (data/deleted/<id>/tree/<workspace-relative path>).
	TreeDir = "tree"
	// Schema is Record.Schema's value; a record of a later schema is read
	// for listing and refused for every act.
	Schema = 1
	// Hold is how long a deleted tile is held before its wipe is due (D352).
	Hold = 7 * 24 * time.Hour
)

// State is a record's state. Transitions (each under the record's lock,
// compare-and-set: Area.Transition):
//
//	deleting  → deleted    the delete's commit
//	deleting  → (removed)  rolled back: a refusal mid-way, or a boot that
//	                       found it open (RemoveRolledBack)
//	deleting  → failed     a rollback that couldn't put everything back
//	deleted   → restoring  a restore begins
//	restoring → (removed)  the restore's commit: the tile stands again
//	restoring → deleted    a restore that failed, or a boot that found it
//	                       open, moved everything back into the area
//	deleted   → wiping     the wipe begins (D352): from here nothing goes
//	                       back — no restore, no archive, no postpone
//	wiping    → (removed)  the wipe's end: its line in the area's log stays
type State string

const (
	Deleting  State = "deleting"
	Deleted   State = "deleted"
	Restoring State = "restoring"
	Failed    State = "failed"
	Wiping    State = "wiping"
)

// idRE is the shape NewID makes: never derived from the tile's path, so one
// path can be deleted twice and no record names collide with a path.
var idRE = regexp.MustCompile(`^d[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

// NewID is a fresh record id: d<UTC time>-<8 random hex digits>.
func NewID(now time.Time) (string, error) {
	var r [4]byte
	if _, err := rand.Read(r[:]); err != nil {
		return "", err
	}
	return "d" + now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(r[:]), nil
}

// ValidID reports whether id has NewID's shape (and so names nothing but a
// directory under the area).
func ValidID(id string) bool { return idRE.MatchString(id) }

// Who is a person who acted: a user id, or the root token (Owner).
type Who struct {
	User  string    `json:"user,omitempty"`
	Owner bool      `json:"owner,omitempty"`
	Via   string    `json:"via,omitempty"`
	At    time.Time `json:"at,omitzero"`
	// Plan: the act was a line of a plan the person's workspace agent
	// proposed, which they approved (D353) — the plan, the line and the
	// agent. The act is the person's all the same.
	Plan *PlanRef `json:"plan,omitempty"`
}

// PlanRef names a plan's line: its change set, its number, the agent that
// proposed it.
type PlanRef struct {
	Set   string `json:"set"`
	Line  int    `json:"line"`
	Agent string `json:"agent,omitempty"`
}

// Name is how Who is said: the user id, or "the root token".
func (w Who) Name() string {
	if w.User != "" {
		return w.User
	}
	if w.Owner {
		return "the root token"
	}
	return "xbind"
}

// Step is one act of a delete's journal, written before it is done (Done
// false) and again after (Done true): a rollback undoes every step that was
// begun, newest first, whether it finished or not — each undo is idempotent
// and tolerates a step cut short. A restore undoes the committed steps
// newest first, marking each Undone, and a restore cut short is redone
// (each step done again) oldest first.
type Step struct {
	N     int    `json:"n"`
	Op    string `json:"op"`    // what kind of act (the broker's step kinds)
	Store string `json:"store"` // the store it acts on
	// From and To are workspace-relative paths of a move: To is inside one
	// of the record's holding roots, From never.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Data is what the act needs to be undone: rows taken out of a shared
	// file, a value it replaced, the ids it forgot.
	Data   json.RawMessage `json:"data,omitempty"`
	Done   bool            `json:"done"`
	Undone bool            `json:"undone,omitempty"`
}

// Unbound is what the delete unbound and revoked, both directions: offered
// back on a restore, each re-applied only through the normal binding and
// grant routes as the restorer.
type Unbound struct {
	Bindings []Binding `json:"bindings,omitempty"`
	Grants   []Grant   `json:"grants,omitempty"`
	// Admin are entries only a workspace admin may set (a default
	// visibility, a chrome approval): put back on an admin's restore,
	// offered otherwise.
	Admin []string `json:"admin,omitempty"`
}

// Binding is one binding ref that was removed: consumer's slot bound to
// ref, with the ref's route config and the most the binding granted
// (BindingCaps) when one was recorded.
type Binding struct {
	Consumer string          `json:"consumer"`
	Slot     string          `json:"slot"`
	Ref      json.RawMessage `json:"ref"` // the BindRef as the manifest wrote it
	Provider string          `json:"provider"`
	Cap      string          `json:"cap,omitempty"`
	// Mine: a binding of the deleted tile's own (it was the consumer);
	// otherwise another tile's binding to it (it was the provider).
	Mine bool `json:"mine,omitempty"`
}

// Grant is one grant row that was revoked.
type Grant struct {
	From       string `json:"from"`
	Target     string `json:"target"`
	Role       string `json:"role"`
	ApprovedBy string `json:"approvedBy,omitempty"`
	ApprovedAt int64  `json:"approvedAt,omitempty"`
}

// RestoreRun is a restore of the record: who, when, and why it was rolled
// back when it was.
type RestoreRun struct {
	By    Who    `json:"by"`
	Error string `json:"error,omitempty"`
}

// Record is data/deleted/<id>/record.json: the whole of what a delete did
// and holds. Phase 2's wipe (D352) reads it: when the wipe is due, who asked
// it at once, the held volumes whose keys it destroys, the backup keys it
// erases and the archiver it asks, the people whose partitions are held.
type Record struct {
	Schema int       `json:"schema"`
	ID     string    `json:"id"`
	Tile   string    `json:"tile"`
	State  State     `json:"state"`
	At     time.Time `json:"at"`
	By     Who       `json:"by"`
	// Committed is the delete's commit; WipeAt when its wipe is due
	// (Committed + Hold, or Committed for a wipe asked at once: WipeNow).
	// OverdueSince is the wipe service's (D352: the 24-hour grace).
	Committed    time.Time `json:"committed,omitzero"`
	WipeAt       time.Time `json:"wipeAt,omitzero"`
	WipeNow      *Who      `json:"wipeNow,omitempty"`
	OverdueSince time.Time `json:"overdueSince,omitzero"`
	// Owner is the owner ref the tile had; Managers the people who were its
	// tile managers then (its user-owner, its owning org's admins): who may
	// restore it besides a workspace admin.
	Owner    string   `json:"owner,omitempty"`
	Managers []string `json:"managers,omitempty"`
	// Lifecycle is the state it had ("" enabled), given back by a restore.
	Lifecycle  string `json:"lifecycle,omitempty"`
	RootsScope bool   `json:"rootsScope,omitempty"`
	// Holds are the holding roots its stores went to (workspace-relative:
	// data/deleted/<id>, and .xbin/deleted/<id> when one was needed).
	Holds   []string `json:"holds"`
	Journal []Step   `json:"journal"`
	// What the later phases need: the people whose partitions are held
	// (each is told, each may download theirs), the backup keys held (the
	// wipe erases them by id), the archiver bound when it was deleted (asked
	// to erase), the held encrypted volumes (relative; the wipe deletes their
	// gocryptfs.conf first).
	Partitions []string `json:"partitions,omitempty"`
	BackupKeys []string `json:"backupKeys,omitempty"`
	Archiver   string   `json:"archiver,omitempty"`
	Volumes    []string `json:"volumes,omitempty"`
	// Unbound: offered back on a restore. Kept: what stays elsewhere, and why.
	Unbound     Unbound     `json:"unbound"`
	Kept        []string    `json:"kept,omitempty"`
	SizeAtLeast int64       `json:"sizeAtLeast,omitempty"`
	Restore     *RestoreRun `json:"restore,omitempty"`
	// Error is why a rollback left the record failed.
	Error string `json:"error,omitempty"`
	// Told: notices sent once across restarts (D352: tiledelete_notice.go).
	Told map[string]time.Time `json:"told,omitempty"`
	// Postponed: each admin's postponing of the wipe (D352).
	Postponed []Postpone `json:"postponed,omitempty"`
	// Wipe is the wipe's journal once it began (D352; wipe.go).
	Wipe *Wipe `json:"wipe,omitempty"`
}

// Postpone is one postponing of a record's wipe: by whom, how many days,
// from when the wipe was due to when it is now.
type Postpone struct {
	By   Who       `json:"by"`
	Days int       `json:"days"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Wipe is a wipe's journal (D352): who began it (a person who asked it at
// once, or the schedule: Who{Via: "schedule"}), when, each step written
// before it runs and again once it is done, what overwriting meant on each
// holding root, and a failure's reason and next try. KeysGone is set once
// every key step is done: from then on the tile's encrypted data and its
// sealed backups are unreadable, whatever a later step does.
type Wipe struct {
	By       Who        `json:"by"`
	Began    time.Time  `json:"began"`
	Steps    []WipeStep `json:"steps"`
	Shred    []Shred    `json:"shred,omitempty"`
	KeysGone bool       `json:"keysGone,omitempty"`
	Error    string     `json:"error,omitempty"`
	FailedAt time.Time  `json:"failedAt,omitzero"`
	Failures int        `json:"failures,omitempty"`
	NextTry  time.Time  `json:"nextTry,omitzero"`
}

// WipeStep is one step of a wipe: its kind, what it acts on (a holding
// root, "" for the record's), done, and what it did in words.
type WipeStep struct {
	N      int       `json:"n"`
	Op     string    `json:"op"`
	Target string    `json:"target,omitempty"`
	Done   bool      `json:"done"`
	Note   string    `json:"note,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

// Shred is what overwriting means on one holding root's filesystem
// (shred.go): Viable only where an overwrite reaches the blocks a file
// had, and Why says so in words either way.
type Shred struct {
	Hold   string `json:"hold"`
	Viable bool   `json:"viable"`
	Why    string `json:"why"`
}

// Check refuses a record this xbind must not act on.
func (r *Record) Check() error {
	switch {
	case r == nil:
		return fmt.Errorf("no record")
	case r.Schema > Schema:
		return fmt.Errorf("record %s is of a later xbind (schema %d)", r.ID, r.Schema)
	case !ValidID(r.ID):
		return fmt.Errorf("record %q has no valid id", r.ID)
	}
	return nil
}

// Step returns the journal's step n (nil if none).
func (r *Record) Step(n int) *Step {
	if n < 0 || n >= len(r.Journal) {
		return nil
	}
	return &r.Journal[n]
}
