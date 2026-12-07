package server

// delegateimports.go — imported tiles in a person's agent's reads (D291;
// docs/protocol/delegation.md §Updates, §Agent sessions): GET
// /delegate/updates' imports rows and GET /delegate/tile's import.
//
// Nothing here is new reach either. A row is the person's own GET /imports
// item of a tile they may write (its write audience: a reader learns the
// source and the version alone, and gets no row), held to the agent's gates
// as every row of the read is; GET /delegate/tile's import is that item as
// the person reads it, reader or writer. What a row adds is xbind's next
// step: the line to propose — an update, or resuming held updates — or a
// check, which only looks.

import (
	"encoding/json"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
)

// ImportUpdatesSource is the broker's part of the imports rows: the
// imported tiles person may write whose updates need someone — a newer
// version waits, they are held, an install failed or waits for a person,
// the repository can't be reached — of those keep lets through (asked only
// of rows that are shown).
type ImportUpdatesSource interface {
	ImportUpdateRows(person auth.Principal, keep func(tile string) bool) []ImportUpdateRow
}

// ImportFollowView is what an import follows: {kind: branch | tags | pin,
// name?} (a branch, the tags' prefix, the pinned tag or commit).
type ImportFollowView struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// ImportPolicyView is an import's own update policy ("" fields: the
// workspace's), or the one in effect (with every).
type ImportPolicyView struct {
	Mode  string `json:"mode"`
	Wait  string `json:"wait"`
	Every string `json:"every,omitempty"`
}

// ImportNewer is the newest version seen, and when it installs by itself
// ("" not by itself: mode notify, held, failed, waiting for a person).
type ImportNewer struct {
	Version    string `json:"version"`
	InstallsAt string `json:"installsAt,omitempty"`
}

// ImportSignInView is a sign-in for a private repository by its metadata
// alone (D296): what kind, whose, for which host, and the token's user name
// or the key's type. No secret is in metadata, and nothing here could carry
// one; no id either — a workspace agent can't act on a sign-in.
type ImportSignInView struct {
	Kind     string `json:"kind"`  // token | ssh
	Scope    string `json:"scope"` // tile | workspace | draft
	Host     string `json:"host"`
	Username string `json:"username,omitempty"` // a token's user name
	KeyType  string `json:"keyType,omitempty"`  // an ssh key's type
}

// ImportNeedsSignIn is the place a sign-in would open: the host, the
// repository's path there, and the kinds its address takes.
type ImportNeedsSignIn struct {
	Host   string   `json:"host"`
	Prefix string   `json:"prefix"`
	Kinds  []string `json:"kinds"` // ["token"] over https, ["ssh"] over ssh
}

// ImportCheckSignIn is what the last check that didn't go through says of
// sign-ins (GET /imports' state.check.signin): one could open the
// repository (Needs), the host refused the one sent (Refused), the ssh
// host's key isn't the one trusted (HostKey), the vault is sealed
// (Unavailable). Each is a person's to mend, never an agent's.
type ImportCheckSignIn struct {
	Needs       *ImportNeedsSignIn `json:"needs,omitempty"`
	Refused     *ImportSignInView  `json:"refused,omitempty"`
	HostKey     bool               `json:"hostKey,omitempty"`
	Unavailable bool               `json:"unavailable,omitempty"`
}

// ImportUpdateRow is one imported tile whose updates need someone, as the
// broker reads it for the person. Versions are a tag or a 7-digit commit;
// Review completes "<version> …" in the update checker's words.
type ImportUpdateRow struct {
	Tile, Spec, Version string
	Follow              ImportFollowView
	Newer               *ImportNewer
	Held, Failed        string
	Review              string
	Unreachable         bool               // the last three checks couldn't reach the repository
	Manages             bool               // the person manages it: its lines are theirs to apply
	SignIn              *ImportSignInView  // the sign-in its runs use (D296)
	CheckSignIn         *ImportCheckSignIn // what the last check says of sign-ins (D296)
}

// StandingImport is GET /delegate/tile's import: where an imported tile's
// code comes from, and — for the tile's write audience — how its updates
// stand (the person's GET /imports item, in short).
type StandingImport struct {
	Spec       string            `json:"spec"`
	Version    string            `json:"version"`
	Follow     ImportFollowView  `json:"follow"`
	Policy     *ImportPolicyView `json:"policy,omitempty"`
	Effective  *ImportPolicyView `json:"effective,omitempty"`
	Held       string            `json:"held,omitempty"`
	Newer      *ImportNewer      `json:"newer,omitempty"`
	Failed     string            `json:"failed,omitempty"`
	Review     string            `json:"review,omitempty"`
	Checked    string            `json:"checked,omitempty"`
	CheckError string            `json:"checkError,omitempty"`
	// D296: the sign-in its runs use, and what the last check says of
	// sign-ins — the write audience's, as GET /imports gives them
	SignIn      *ImportSignInView  `json:"signin,omitempty"`
	CheckSignIn *ImportCheckSignIn `json:"checkSignIn,omitempty"`
}

// importUpdateView is one imports row of GET /delegate/updates.
type importUpdateView struct {
	Tile        string               `json:"tile"`
	Title       string               `json:"title,omitempty"`
	Spec        string               `json:"spec"`
	Version     string               `json:"version"`
	Follow      ImportFollowView     `json:"follow"`
	Newer       *ImportNewer         `json:"newer,omitempty"`
	Held        string               `json:"held,omitempty"`
	Failed      string               `json:"failed,omitempty"`
	Review      string               `json:"review,omitempty"`
	Unreachable bool                 `json:"unreachable,omitempty"`
	SignIn      *ImportSignInView    `json:"signin,omitempty"`
	CheckSignIn *ImportCheckSignIn   `json:"checkSignIn,omitempty"`
	Level       string               `json:"level"`
	Agent       string               `json:"agent,omitempty"`
	Next        string               `json:"next"`           // propose | check | by-hand
	Line        *delegation.ChangeOp `json:"line,omitempty"` // with next propose: the line, as xbind takes it
	Why         string               `json:"why,omitempty"`
}

// updateNextCheck: nothing to propose — import_check says why (it only looks).
const updateNextCheck = "check"

// importRows are the imports rows of p's agent's read, held by keep.
func (s *Server) importRows(person auth.Principal, keep func(tile string) bool) []importUpdateView {
	out := []importUpdateView{}
	src, ok := s.ChangeSets.(ImportUpdatesSource)
	if !ok {
		return out
	}
	for _, row := range src.ImportUpdateRows(person, keep) {
		v := importUpdateView{Tile: row.Tile, Spec: row.Spec, Version: row.Version, Follow: row.Follow, Newer: row.Newer, Held: row.Held,
			Failed: row.Failed, Review: row.Review, Unreachable: row.Unreachable, SignIn: row.SignIn, CheckSignIn: row.CheckSignIn,
			Level: levelOf(person, row.Tile)}
		if c, ok := s.Reg.Component(row.Tile); ok {
			v.Title = c.Manifest.DisplayTitle()
			v.Agent, _ = s.agentLevelOf(c)
		}
		line := func(kind string, args any) *delegation.ChangeOp {
			raw, _ := json.Marshal(args)
			return &delegation.ChangeOp{Kind: kind, Args: raw}
		}
		switch {
		case v.Agent == registry.AgentOff:
			v.Next, v.Why = updateNextByHand, row.Tile+"'s agent level is off: a workspace agent takes no line about it — one of its managers updates it in the tile's window"
		case row.CheckSignIn != nil: // nothing reaches the repository until a person mends its sign-in (D296)
			v.Next, v.Why = updateNextByHand, importSignInWhy(row.Tile, row.Manages, row.CheckSignIn)
		case row.Newer != nil:
			v.Next, v.Line = updateNextPropose, line(delegation.KindImportUpdate, map[string]string{"tile": row.Tile})
		case row.Held != "":
			v.Next, v.Line = updateNextPropose, line(delegation.KindImportSettings, map[string]any{"tile": row.Tile, "hold": false})
		default: // a failure, a version that waits for a person or a repository that can't be reached, with nothing newer to install
			v.Next, v.Why = updateNextCheck, "import_check asks the repository now and says why"
		}
		if v.Next == updateNextPropose && !row.Manages {
			v.Why = "your person doesn't manage " + row.Tile + ": the line is a tile manager's — it needs an admin, which your person asks for from the review (Ask an admin)"
		}
		out = append(out, v)
	}
	return out
}

// The places a person mends an import's sign-in (docs/imported-tiles.md
// "Private repositories"): the tile's own, and the workspace's for every
// import from a host or an owner.
const (
	importSignInPanel   = "the tile's Deploy panel (Source section, Sign-in row)"
	importSignInConsole = "the admin console (workspace, settings, Imported tiles, Sign-ins for private repositories)"
)

// importSignInWhy is a by-hand row's why when the last check says a
// sign-in would mend it (D296): what happened, and who mends it where. A
// workspace agent makes no sign-in and takes no token — a token in the
// chat would be kept there.
func importSignInWhy(tile string, manages bool, said *ImportCheckSignIn) string {
	who := "your person"
	if !manages {
		who = "one of its managers (your person doesn't manage it)"
	}
	var s string
	switch r := said.Refused; {
	case said.Unavailable:
		s = "the vault is sealed: " + tile + "'s updates can't sign in until a workspace admin unseals it"
	case said.HostKey:
		s = "the SSH host key of " + tile + "'s repository isn't the one xbin trusts: " + who + " looks at the new key in " + importSignInPanel + " and trusts it there if it is right"
	case r != nil && r.Scope == "workspace":
		s = r.Host + " refused the workspace's sign-in: a workspace admin replaces it in " + importSignInConsole
	case r != nil:
		s = r.Host + " refused " + tile + "'s sign-in: " + who + " replaces it in " + importSignInPanel
	default:
		where, owner := "the repository", "its host"
		if n := said.Needs; n != nil {
			where, owner = n.Host+"/"+n.Prefix, n.Host
			if first, _, _ := strings.Cut(n.Prefix, "/"); first != "" {
				owner = n.Host + "/" + first
			}
		}
		s = where + " wants a sign-in: " + who + " makes one in " + importSignInPanel + ", or a workspace admin makes one for every import from " + owner + " in " + importSignInConsole
	}
	return s + " — a workspace agent makes none and takes no token"
}
