package delegation

// importline.go — the line kinds of imported tiles (D291; spec of
// 2026-12-07 §7; docs/protocol/delegation.md §Change sets): a person's
// workspace agent proposes importing a tile from a git repository,
// installing one of its versions, changing how it is updated, making a
// tile that exists follow a repository or stop following one, as lines of
// a plan their person approves. xbind writes each line from the kind,
// its arguments and its own records, without dialing any host: it reaches
// a repository only when it applies a line its person approved, as them.
//
// What a person's agent reads of a line it could not apply is only what
// its arguments say (ImportArgsLine) and the import's own refusals below —
// never xbind's line, which names versions the repository published.

import (
	"encoding/json"
	"strings"
)

// The five kinds.
const (
	// KindTileImport is a new tile whose code is a repository's (or a
	// folder of one): {source, name?, owner?, follow?}. A plan's line only,
	// as tile.create is. It applies as POST /imports.
	KindTileImport = "tile.import"
	// KindImportUpdate installs one version of an imported tile — the
	// newest it has seen, or one it ran before (a roll back, which holds
	// updates there): {tile, to?}. It applies as POST /imports/update.
	KindImportUpdate = "import.update"
	// KindImportSettings changes how an imported tile is updated: {tile,
	// mode?, wait?, follow?, hold?}. It applies as POST /imports/settings.
	KindImportSettings = "import.settings"
	// KindImportAttach makes a tile that exists follow a repository, in
	// place (D292): {tile, source, follow?}. Its main runs that code from
	// then on and updates with it. It applies as POST /imports/attach.
	KindImportAttach = "import.attach"
	// KindImportDetach makes an imported tile stop following its
	// repository: {tile}. It keeps running the version it runs, as an
	// ordinary tile. It applies as POST /imports/detach.
	KindImportDetach = "import.detach"
)

// ImportKind reports one of the five kinds.
func ImportKind(kind string) bool {
	switch kind {
	case KindTileImport, KindImportUpdate, KindImportSettings, KindImportAttach, KindImportDetach:
		return true
	}
	return false
}

// ImportTileKind reports a kind that names an existing tile (its "tile"
// argument): every import kind but tile.import.
func ImportTileKind(kind string) bool { return ImportKind(kind) && kind != KindTileImport }

// ImportFollow is what an import follows: {"kind": "branch", "name":
// "main"}, {"kind": "tags"} or {"kind": "pin", "name": "v1.2.0"} — the
// record's own shape (gitsrc.Follow).
type ImportFollow struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// ImportArgs are a tile.import line's arguments. Source is what the person
// typed (a Go-style path, an address, a browser address); Name the new
// tile's path or a bare name for one under apps/; Owner as tile.create's.
type ImportArgs struct {
	Source string        `json:"source"`
	Name   string        `json:"name,omitempty"`
	Owner  string        `json:"owner,omitempty"`
	Follow *ImportFollow `json:"follow,omitempty"`
}

// ImportUpdateArgs are an import.update line's: the tile, and To — a tag
// or commit it has seen or ran before ("" the newest it has seen).
type ImportUpdateArgs struct {
	Tile string `json:"tile"`
	To   string `json:"to,omitempty"`
}

// ImportSettingsArgs are an import.settings line's. A field left out
// stays as it is; Mode or Wait "" is the workspace's default again.
type ImportSettingsArgs struct {
	Tile   string        `json:"tile"`
	Mode   *string       `json:"mode,omitempty"`
	Wait   *string       `json:"wait,omitempty"`
	Follow *ImportFollow `json:"follow,omitempty"`
	Hold   *bool         `json:"hold,omitempty"`
}

// ImportAttachArgs are an import.attach line's: the tile that follows, and
// the source as tile.import's (Source; Follow, or an @ref in it).
type ImportAttachArgs struct {
	Tile   string        `json:"tile"`
	Source string        `json:"source"`
	Follow *ImportFollow `json:"follow,omitempty"`
}

// ImportDetachArgs are an import.detach line's: the imported tile.
type ImportDetachArgs struct {
	Tile string `json:"tile"`
}

// ImportArgsLine is an import line from its arguments alone: what a
// person's agent reads of a line it could not apply.
func ImportArgsLine(kind string, raw json.RawMessage) string {
	switch kind {
	case KindTileImport:
		var a ImportArgs
		if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Source) == "" {
			return "Import a tile"
		}
		return "Import a tile from " + strings.TrimSpace(a.Source)
	case KindImportUpdate:
		var a ImportUpdateArgs
		if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Tile) == "" {
			return "Update an imported tile"
		}
		if to := strings.TrimSpace(a.To); to != "" {
			return "Update the imported tile " + strings.Trim(a.Tile, "/ ") + " to " + to
		}
		return "Update the imported tile " + strings.Trim(a.Tile, "/ ")
	case KindImportSettings:
		var a ImportSettingsArgs
		if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Tile) == "" {
			return "Change how an imported tile is updated"
		}
		return "Change how " + strings.Trim(a.Tile, "/ ") + " is updated"
	case KindImportAttach:
		var a ImportAttachArgs
		if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Tile) == "" || strings.TrimSpace(a.Source) == "" {
			return "Make a tile follow a repository"
		}
		return "Make " + strings.Trim(a.Tile, "/ ") + " follow " + strings.TrimSpace(a.Source)
	case KindImportDetach:
		var a ImportDetachArgs
		if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Tile) == "" {
			return "Make an imported tile stop following its repository"
		}
		return "Make " + strings.Trim(a.Tile, "/ ") + " stop following its repository"
	}
	return ""
}

// The import's own refusals: a line's Blocked (or a failed line's error)
// that its agent reads as they are — they say what the import's record
// says, which the agent may read of a tile it may touch, and nothing the
// repository wrote.
const (
	ImportNotImported    = "it is not an imported tile"
	ImportNothingNewer   = "there is nothing newer to update to: it runs the newest version xbin has seen — a check for updates may find one"
	ImportPinned         = "it is pinned: it never updates — change what it follows first"
	ImportUnknownVersion = "xbin knows no such version of it: name one that is waiting (as updates lists them) or one it ran before"
	ImportAlreadyThere   = "it already runs that version"
	ImportNoChange       = "nothing changes: it already does that"
	ImportNotHeld        = "its updates aren't held: there is nothing to resume"
	ImportAlreadyHeld    = "its updates are held already"
	ImportAlreadyFollows = "it follows a repository already: an import.settings line changes what it follows"
)

// ImportStandsAlone is why a later line of a plan may not name a tile an
// earlier tile.import line makes: what the tile is — its manifest, its
// slots — is known only once xbind has fetched it, and xbind writes no
// line by dialing.
const ImportStandsAlone = "import it first; plan the rest once it is there"

// ImportRefusal reports one of the import's own refusals.
func ImportRefusal(s string) bool {
	switch s {
	case ImportNotImported, ImportNothingNewer, ImportPinned, ImportUnknownVersion, ImportAlreadyThere, ImportNoChange, ImportNotHeld, ImportAlreadyHeld, ImportAlreadyFollows:
		return true
	}
	return false
}

// ImportGrant is one use of a new tile's code that waits for an approval
// of its own (POST /imports' pendingGrants).
type ImportGrant struct {
	From   string `json:"from"`
	Target string `json:"target"`
	Role   string `json:"role"`
}

// ImportOut is what applying an import line made (ChangeItem.Out):
// tile.import {path, pendingGrants?}; import.update {tile, deploy,
// version, held?} — Version as the line named it, Held for a roll back;
// import.settings and import.detach {tile}; import.attach {tile, deploy}
// — the deploy that puts the repository's version on main (0: main ran
// it already).
type ImportOut struct {
	Path          string        `json:"path,omitempty"`
	PendingGrants []ImportGrant `json:"pendingGrants,omitempty"`
	Tile          string        `json:"tile,omitempty"`
	Deploy        int64         `json:"deploy,omitempty"`
	Version       string        `json:"version,omitempty"`
	Held          bool          `json:"held,omitempty"`
}
