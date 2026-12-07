// Package gitsrc reads tiles out of git repositories (D288): the source a
// person names, what a remote publishes, and one version of it fetched into
// a stage — a bare repository xbind owns — from which the checkpoint store
// takes the tile's tree. It knows nothing of tiles' records or deployments.
//
// Every git run is confined (internal/confine, D78) and reaches the network
// as POST /git/import's clone does: the host's network, the daemon's own
// ~/.ssh read-only, nothing else of the host.
package gitsrc

import "errors"

// What an import follows.
const (
	FollowBranch = "branch" // Name is the branch
	FollowTags   = "tags"   // the highest version tag; Name is the tags' prefix ("calendar-", "tiles/calendar/"; "" = the repository's own v1.2.3)
	FollowPin    = "pin"    // Name is a tag or a full commit id: it never updates
)

// Follow is what an import follows at its source.
type Follow struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// Source is a tile's place in a git repository.
type Source struct {
	Spec   string `json:"spec"`   // the canonical form people read and type: github.com/acme/tiles/calendar
	URL    string `json:"url"`    // the address git is given
	Folder string `json:"folder"` // the tile's folder in the repository, slash-separated and clean; "" is its root
	Follow Follow `json:"follow"`
}

// Version is one commit of a source.
type Version struct {
	Commit    string `json:"commit"`              // the full commit id
	Tag       string `json:"tag,omitempty"`       // the version tag that names it, when one does
	Subject   string `json:"subject,omitempty"`   // the first line of its message, at most 200 bytes
	Committed string `json:"committed,omitempty"` // RFC 3339: the commit's own committer date — its author's word, never a clock to trust
}

// Stage is a bare repository xbind owns, under the workspace root, that
// fetches land in: one per imported tile (kept, so the next fetch is
// incremental) or a temporary one for a look at a source.
type Stage struct {
	Dir string
}

// RefNext is the ref a fetch leaves in the stage: a commit whose tree is the
// tile's folder at the fetched version.
const RefNext = "refs/xbin/import/next"

// Fetched is one version brought into a stage.
type Fetched struct {
	Version
	Tree  string   // the folder's tree id: what the checkpoint will be
	Ref   string   // the stage ref whose commit holds Tree (RefNext)
	Notes []string // what was left out, in sentences: submodules, LFS objects
	// Carrier is the commit Ref points at (§2.2): parentless, its tree Tree,
	// the same id for the same version fetched again (added by track A).
	Carrier string
}

// Heads is what a source publishes now.
type Heads struct {
	// Versions: for a branch, its head alone; for version tags, every version
	// tag, newest first; for a pin, the pinned version alone.
	Versions []Version
	// NewerTags: for a pin on a version tag, the version tags of the same
	// prefix above it, newest first (for information; a pin never moves).
	NewerTags []string
}

// Resolved is a source as typed, made exact.
type Resolved struct {
	Source        Source
	DefaultBranch string
	Tags          []string // version tags of TagPrefix (full names), newest first, at most 50
	Version       Version  // what Source.Follow names now
	// TagPrefix is the prefix of the source's version tags: the follow's
	// when it follows tags, else the one detected; "" = none, or the
	// repository's own (added by track A).
	TagPrefix string
	// MovedFrom is the source as typed (its canonical spec), when its
	// address redirects (moved.go): Source is then where the chain ends,
	// in its own canonical form, and that is what an import records — a
	// record never keeps an address that redirects. "" when it didn't move.
	MovedFrom string
}

// The errors callers tell apart. Each is wrapped with a sentence for people.
var (
	ErrAddress     = errors.New("not a repository address")
	ErrUnreachable = errors.New("the repository can't be reached")
	ErrNoRef       = errors.New("no such branch, tag or commit")
	ErrNoFolder    = errors.New("no such folder at that version")
	// ErrUnpublished comes with ErrNoRef for a commit named by its id that
	// the repository doesn't publish: no branch or tag names it and it isn't
	// in the default branch's recent history (pinned.go). The host may well
	// hand it out; it is still nobody's version.
	ErrUnpublished = errors.New("the repository doesn't publish that commit")
	// ErrTooLarge comes with ErrUnreachable for a fetch that was ended
	// because it brought more than a tile may be (budget.go).
	ErrTooLarge = errors.New("the repository sends more than a tile may be")
	// ErrPrivateHost comes with ErrUnreachable for a source whose host is
	// this server or inside its network, while the workspace allows imports
	// from public hosts only (net.go).
	ErrPrivateHost = errors.New("the repository's host isn't a public one")
	// ErrMoved is an import's own address that redirects now (moved.go): xbind
	// looked where it leads (Error.MovedTo, MovedTo) and ran nothing there.
	ErrMoved = errors.New("the repository answers at another address now")
	// ErrNoAddress comes with ErrUnreachable for a run on the host's
	// network to a host xbind's resolver finds no address for, which no
	// workspace admin named (net.go place): never dialed.
	ErrNoAddress = errors.New("xbind finds no address for the repository's host")
)
