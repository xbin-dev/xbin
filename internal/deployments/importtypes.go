package deployments

// importtypes.go — an imported tile's entry in its deployment record (D288):
// the tile's code is a git repository's, its primary is pinned to a
// checkpoint made from one commit of it, and nobody moves other code onto
// that primary. The record's `import` field is that lock and what it locks
// to; what the update checker last saw lives beside the record, not in it
// (internal/imports).

import (
	"encoding/json"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// Update modes of an import's policy. "" is the workspace's default.
const (
	ImportAuto   = "auto"   // a version is installed by xbind once its wait is over
	ImportNotify = "notify" // tile managers are told; a person installs it
)

// ImportRecord is the `import` field of a Record.
type ImportRecord struct {
	gitsrc.Source                // spec, url, folder, follow
	Policy        ImportPolicy   `json:"policy"`
	Current       ImportVersion  `json:"current"`
	Hold          *ImportHold    `json:"hold,omitempty"`   // updates are held at a version
	Seeded        *ImportSeeding `json:"seeded,omitempty"` // the work tree holds files: filled from the import, or adopted; absent: never
	// MovedFrom are the specs the import was at before its repository
	// moved and a tile manager followed it (the review of 2026-12-07;
	// MoveImport), oldest first, at most maxMovedFrom: the versions the
	// tile ran there are still its versions (ImportRan).
	MovedFrom []string `json:"movedFrom,omitempty"`

	extra map[string]json.RawMessage // fields of `import` this xbind doesn't know, kept verbatim (importrecord.go)
}

// ImportPolicy is a tile's own update policy; an empty field takes the
// workspace's default.
type ImportPolicy struct {
	Mode string `json:"mode,omitempty"` // "", ImportAuto, ImportNotify
	Wait string `json:"wait,omitempty"` // "" or a Go duration: how long a version must have been seen before xbind installs it
}

// ImportVersion is the version an import runs: which, since when, by whom.
type ImportVersion struct {
	gitsrc.Version
	At string `json:"at,omitempty"` // RFC 3339: when it was installed here
	By string `json:"by,omitempty"` // "xbind", or the person's ref ("user:ana")
}

// ImportHold stops updates at a version until someone resumes them.
type ImportHold struct {
	Commit string `json:"commit"`
	At     string `json:"at,omitempty"`
	By     string `json:"by,omitempty"`
	Why    string `json:"why,omitempty"` // "rolled back", or the person's own words
}

// ImportSeeding says the tile's directory holds files: it was filled from
// the import for an editable deployment (import_seed.go), or it is the
// directory of a tile that existed before it followed a repository, adopted
// as it stood (import_attach.go).
type ImportSeeding struct {
	Commit string `json:"commit"` // the version whose files were written; "" for an adopted directory
	At     string `json:"at,omitempty"`
	By     string `json:"by,omitempty"`
}

// ImportedTile is one active record that has an import.
type ImportedTile struct {
	Tile   string
	Seq    int64
	Import ImportRecord
}

// ImportInstall says how one version is installed.
type ImportInstall struct {
	By        string      // "xbind", or the person's ref
	Reviewed  bool        // a person decided: install even where a person must decide
	Hold      *ImportHold // set with the install (a roll back holds where it lands)
	ClearHold bool        // a person's Update now resumes updates
	// Principal is the person who decided, when one did: their authority to
	// manage the import is judged at the request and again where the swap
	// commits, as every operation's is. nil: xbind's own install.
	Principal *auth.Principal
}

// ImportReview is the error for a version only a person may install: it
// would switch the tile's partition mode, it isn't a tile any more, or it
// uses something that doesn't exist.
type ImportReview struct {
	Why string // a sentence fragment that completes "<version> …": "asks for another partition mode"
}

func (e *ImportReview) Error() string { return "this version needs a person: it " + e.Why }
