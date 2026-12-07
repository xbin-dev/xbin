// ws_xbin_imports.go — imported tiles on the wire (D291; xbin's
// /docs/protocol/imports.md and delegation.md §Updates): the one import
// route a person's agent may call — a check, which only looks — and the
// shapes xbind adds to the delegate reads it already makes (GET
// /delegate/updates' imports rows, GET /delegate/tile's import). Beside
// ws_xbin_http.go, in its style: an xbind without the route answers
// errWsUnavailable or 404 (wsMissing), and an xbind without the fields
// sends none — every reader here then says what it said before.
//
// Creating or changing an import is never a call of this backend's: it is
// a plan line its person approves, which xbind applies as them.
package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// wsImportCheckPath is the check route; xbind forces install:false for a
// delegate, and this backend sends it anyway.
const wsImportCheckPath = "/api/xbin/imports/check"

// wsImportFollow is what an import follows: a branch (Name "" the
// repository's default), the repository's version tags, or one pin.
type wsImportFollow struct {
	Kind string `json:"kind"` // branch | tags | pin
	Name string `json:"name,omitempty"`
}

// wsImportVersion is one commit of the source as xbind keeps it. Subject
// and Committed are the commit's author's words: data, never xbind's.
type wsImportVersion struct {
	Commit    string `json:"commit"`
	Tag       string `json:"tag,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Committed string `json:"committed,omitempty"`
	At        string `json:"at,omitempty"`
	By        string `json:"by,omitempty"`
}

// wsImportPolicy is an import's own policy ("" fields: the workspace's
// default), or the policy in effect.
type wsImportPolicy struct {
	Mode  string `json:"mode"` // auto | notify | ""
	Wait  string `json:"wait"` // a Go duration | ""
	Every string `json:"every,omitempty"`
}

// wsImportNewer is a newer version that waits, and when it installs by
// itself ("" never: notify, held, review).
type wsImportNewer struct {
	Version    string `json:"version"`
	InstallsAt string `json:"installsAt,omitempty"`
}

// wsImportItem is POST /imports/check's answer: the item of GET /imports
// after the check — what the tile is, what the checker observed, the
// policy in effect, what installs next, and what the person may do.
type wsImportItem struct {
	Tile   string `json:"tile"`
	Import struct {
		Spec    string          `json:"spec"`
		URL     string          `json:"url"`
		Folder  string          `json:"folder"`
		Follow  wsImportFollow  `json:"follow"`
		Policy  wsImportPolicy  `json:"policy"`
		Current wsImportVersion `json:"current"`
		Hold    *struct {
			Commit string `json:"commit"`
			By     string `json:"by"`
			At     string `json:"at"`
			Why    string `json:"why"`
		} `json:"hold,omitempty"`
	} `json:"import"`
	State struct {
		Seen   []wsImportSeen `json:"seen"` // newer than current, oldest first
		Failed *struct {
			Commit string `json:"commit"`
			Error  string `json:"error"`
			At     string `json:"at"`
			Deploy int64  `json:"deploy"`
		} `json:"failed,omitempty"`
		Review *struct {
			Commit string `json:"commit"`
			Why    string `json:"why"`
		} `json:"review,omitempty"`
		Check struct {
			Last     string `json:"last"`
			Next     string `json:"next"`
			Error    string `json:"error"`
			Failures int    `json:"failures"`
			// SignIn: what a check that didn't go through says of sign-ins
			// (D296); absent from an xbind before it.
			SignIn *wsImportSignInSaid `json:"signin,omitempty"`
		} `json:"check"`
	} `json:"state"`
	Effective wsImportPolicy `json:"effective"`
	Next      *struct {
		Commit     string `json:"commit"`
		Tag        string `json:"tag,omitempty"`
		InstallsAt string `json:"installsAt,omitempty"`
	} `json:"next,omitempty"`
	Can struct {
		Check    bool `json:"check"`
		Update   bool `json:"update"`
		Settings bool `json:"settings"`
	} `json:"can"`
}

// wsImportSeen is a newer version the checker saw, and when first.
type wsImportSeen struct {
	Commit  string `json:"commit"`
	Tag     string `json:"tag,omitempty"`
	Seen    string `json:"seen"`
	Subject string `json:"subject,omitempty"`
}

// wsImportUpdate is one imports row of GET /delegate/updates (xbind adds
// them with imported tiles): what waits, and xbind's next step — propose
// (Line: an import.update, or an import.settings that resumes held
// updates; Why when the line needs an admin), check (import_check says why)
// or by-hand (Why says who can).
type wsImportUpdate struct {
	Tile        string         `json:"tile"`
	Title       string         `json:"title,omitempty"`
	Spec        string         `json:"spec"`
	Version     string         `json:"version"`
	Follow      wsImportFollow `json:"follow"`
	Newer       *wsImportNewer `json:"newer,omitempty"`
	Held        string         `json:"held,omitempty"`
	Failed      string         `json:"failed,omitempty"`
	Review      string         `json:"review,omitempty"`
	Unreachable bool           `json:"unreachable,omitempty"`
	// D296: the sign-in its runs use, and what its last check says of
	// sign-ins (with it, next is by-hand: a person mends it)
	SignIn      *wsImportSignIn     `json:"signin,omitempty"`
	CheckSignIn *wsImportSignInSaid `json:"checkSignIn,omitempty"`
	Level       string              `json:"level,omitempty"`
	Next        string              `json:"next"` // propose | check | by-hand
	// Line is xbind's next line, with next propose: {kind, args} — an
	// import.update, or an import.settings that resumes held updates.
	// Absent from an xbind before it: an update.
	Line *struct {
		Kind string          `json:"kind"`
		Args json.RawMessage `json:"args"`
	} `json:"line,omitempty"`
	Why string `json:"why,omitempty"`
}

// wsTileImport is GET /delegate/tile's import: where an imported tile's
// code comes from and how it is updated.
type wsTileImport struct {
	Spec       string          `json:"spec"`
	Version    string          `json:"version"`
	Follow     wsImportFollow  `json:"follow"`
	Policy     wsImportPolicy  `json:"policy"`
	Effective  *wsImportPolicy `json:"effective,omitempty"`
	Held       string          `json:"held,omitempty"`
	Newer      *wsImportNewer  `json:"newer,omitempty"`
	Failed     string          `json:"failed,omitempty"`
	Review     string          `json:"review,omitempty"`
	Checked    string          `json:"checked,omitempty"`
	CheckError string          `json:"checkError,omitempty"`
	// D296, for the tile's write audience: as wsImportUpdate's
	SignIn      *wsImportSignIn     `json:"signin,omitempty"`
	CheckSignIn *wsImportSignInSaid `json:"checkSignIn,omitempty"`
}

// wsImportSignIn is a sign-in for a private repository as xbind names it to
// an agent (D296): metadata alone. xbind sends no secret, and this type
// keeps no id even where an answer has one: the agent acts on no sign-in.
type wsImportSignIn struct {
	Kind     string `json:"kind"`  // token | ssh
	Scope    string `json:"scope"` // tile | workspace | draft
	Host     string `json:"host"`
	Username string `json:"username,omitempty"` // a token's user name
	KeyType  string `json:"keyType,omitempty"`  // an ssh key's type
}

// wsImportSignInSaid is what a check that didn't go through says of
// sign-ins: one would open the repository (Needs: where, and the kinds its
// address takes), the host refused the one sent (Refused), the ssh host's
// key isn't the one trusted (HostKey), the vault is sealed (Unavailable).
type wsImportSignInSaid struct {
	Needs *struct {
		Host   string   `json:"host"`
		Prefix string   `json:"prefix"`
		Kinds  []string `json:"kinds"`
	} `json:"needs,omitempty"`
	Refused     *wsImportSignIn `json:"refused,omitempty"`
	HostKey     bool            `json:"hostKey,omitempty"`
	Unavailable bool            `json:"unavailable,omitempty"`
}

// wsImportCheckBody is the check as it is sent: it only looks.
func wsImportCheckBody(tile string) []byte {
	b, _ := json.Marshal(map[string]any{"tile": tile, "install": false})
	return b
}

// ImportCheck is POST /imports/check {tile, install:false} for the
// conversation; with dry, xbind's description of it instead.
func (h wsHTTP) ImportCheck(ctx context.Context, sid, tile string, dry bool) (wsImportItem, *wsDry, error) {
	var hdr map[string]string
	if dry {
		hdr = map[string]string{"X-XBin-Dry-Run": "1"}
	}
	resp, err := h.do(ctx, sid, http.MethodPost, wsImportCheckPath, wsImportCheckBody(tile), "application/json", hdr)
	if err != nil {
		return wsImportItem{}, nil, err
	}
	if err := h.refused(resp); err != nil {
		return wsImportItem{}, nil, err
	}
	defer resp.Body.Close()
	if dry {
		var d wsDry
		err := json.NewDecoder(io.LimitReader(resp.Body, wsReadMax)).Decode(&d)
		if !d.Allowed && d.Error == "" && d.Refusal != "" { // the sentence of a rule, as Call reads it
			d.Error, d.Refusal = d.Refusal, orStr(d.RefusalCode, "tile")
		}
		return wsImportItem{}, &d, err
	}
	var out wsImportItem
	err = json.NewDecoder(io.LimitReader(resp.Body, wsReadMax)).Decode(&out)
	return out, nil, err
}
