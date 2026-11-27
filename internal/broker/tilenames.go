package broker

// tilenames.go — the broker's side of the tile-names table (registry
// tilenames.go): a creation route claims a new tile's storage name right
// before it writes the tree, a directory the registry did not register for
// its name is an alert for admins and for the people who can read it, and
// a workspace admin lists, assigns and releases names (GET /tile-names,
// POST /tile-names/assign, POST /tile-names/release; bx tile-names).

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

const tileNamesDocs = "/docs/elements.md"

func (b *Broker) registerTileNames(srv *server.Server) {
	srv.RegisterAPI("GET /tile-names", b.apiTileNames)
	srv.RegisterAPI("POST /tile-names/assign", b.apiTileNamesAssign)
	srv.RegisterAPI("POST /tile-names/release", b.apiTileNamesRelease)
}

// mayKnowOf: whether a refusal may name path to p — an admin, or someone
// who may read it or the tile its directory sits in (the person an element
// acts for).
func (b *Broker) mayKnowOf(p auth.Principal, path string) bool {
	if b.attributedCanRead(p, path) {
		return true
	}
	t := b.Reg.EnclosingTile(path)
	return t != "" && t != path && b.attributedCanRead(p, t)
}

// readsDir: p may read path, or the tile its directory sits in (a refused
// directory is that tile's).
func (b *Broker) readsDir(p auth.Principal, path string) bool {
	if p.CanReadTile(path) {
		return true
	}
	t := b.Reg.EnclosingTile(path)
	return t != "" && t != path && p.CanReadTile(t)
}

// claimTileNames takes the storage name of a new tile at path just before a
// creation route writes it (registry.ClaimNew), so of two creates racing
// for one name one wins and the other is told. false: answered.
//
// Unless the creator is the path's previous owner (a person re-creating
// their own tile, an admin a workspace-owned one), what a removed tile left
// under the name is not the new tile's (review F7): an admin is shown the
// leftovers non-admins are refused for (canCreateAt) and must take them
// over explicitly (?takeOver=1), and the runtime state — terminal layer,
// env layers, build, Go caches, log — is moved aside, never inherited
// (registry MoveAsideRuntime).
func (b *Broker) claimTileNames(w http.ResponseWriter, r *http.Request, path, owner string) bool {
	p := auth.PrincipalOf(r)
	path = strings.Trim(path, "/")
	same := b.Users == nil || b.Users.Owner(path) == owner
	if !same && b.IsAdmin(p) && r.URL.Query().Get("takeOver") != "1" {
		if left := b.pathLeftovers(path, owner); len(left) > 0 {
			server.WriteError(w, http.StatusForbidden, "can't create "+path+": the path still carries state from a removed tile ("+strings.Join(left, "; ")+
				") — pick another path, clear it first, or take it over for the new tile (?takeOver=1)", "/docs/auth.md")
			return false
		}
	}
	err := b.Reg.ClaimNew(path)
	if err == nil {
		if !same {
			if moved, merr := b.Reg.MoveAsideRuntime(path); merr != nil {
				slog.Error("a new tile's leftover runtime state couldn't be moved aside", "tile", path, "moved", moved, "err", merr)
			}
		}
		return true
	}
	var nt *registry.NameTaken
	switch {
	case errors.As(err, &nt):
		server.WriteError(w, http.StatusConflict, "can't create "+nt.Message(b.mayKnowOf(p, nt.Holder)), tileNamesDocs)
	case util.TildeNameRefusal(path) != "":
		server.WriteError(w, http.StatusForbidden, err.Error(), tileNamesDocs)
	default:
		server.WriteError(w, http.StatusInternalServerError, err.Error())
	}
	return false
}

// nameAlerts: one alert of kind "tile-name" per directory the last scan
// did not register for its name, for admins and for whoever may read the
// directory; the other path it collides with is named to whoever may
// know of it. It lasts while the cause does (a rename, an admin's assign).
func (b *Broker) nameAlerts(p auth.Principal, admin bool) []Alert {
	var out []Alert
	for _, nr := range b.Reg.NameRefusals() {
		if !admin && !b.readsDir(p, nr.Path) {
			continue
		}
		reveal := func(o string) bool { return admin || b.readsDir(p, o) }
		out = append(out, Alert{Level: "warn", Kind: "tile-name", Tile: nr.Path, Message: nr.Message(reveal)})
	}
	if admin && b.Users != nil {
		if _, ok := b.Users.Get("root"); ok {
			out = append(out, Alert{Level: "warn", Kind: "tile-name", Message: `the account "root" shares its preferences store with the owner token (data/prefs/<root's key>/: layouts, appearance, every tile's prefs) — a new account can't be named root any more; move this person to an account of another name`})
		}
	}
	if u := b.Reg.UnexplainedState(); admin && len(u) > 0 {
		out = append(out, Alert{Level: "warn", Kind: "tile-name", Message: "xbind keeps state named after no tile it knows: " + strings.Join(u, ", ") +
			" — a new tile whose name matches one would inherit it (a vault, a build, a terminal layer, resources); look at it, then remove it or keep it for the tile that comes back (docs/elements.md)"})
	}
	return out
}

type nameRefusalRow struct {
	registry.NameRefusal
	Message string `json:"message"`
}

func (b *Broker) refusalRows() []nameRefusalRow {
	out := []nameRefusalRow{}
	for _, nr := range b.Reg.NameRefusals() {
		out = append(out, nameRefusalRow{nr, nr.Message(func(string) bool { return true })})
	}
	return out
}

// GET /tile-names[?path=<p>] — admin: the directories not registered for
// their names, the table's size, and with path what it says of p's names.
func (b *Broker) apiTileNames(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	comp, scope, contested := b.Reg.NameClaimCount()
	out := map[string]any{"refused": b.refusalRows(), "claims": map[string]int{"comp": comp, "scope": scope, "contested": contested},
		"unexplained": emptyIfNil(b.Reg.UnexplainedState())}
	if p := strings.Trim(r.URL.Query().Get("path"), "/"); p != "" {
		ck, ch, sk, sh, contest, err := b.Reg.NamesOf(p)
		if err != nil {
			server.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out["path"] = map[string]any{"path": p, "compKey": ck, "compHolder": ch, "scopeKey": sk, "scopeHolder": sh, "contest": emptyIfNil(contest)}
	}
	server.WriteJSON(w, http.StatusOK, out)
}

func emptyIfNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// tileNamesPath reads the body of POST /tile-names/assign and /release:
// {path, force?}.
func tileNamesPath(w http.ResponseWriter, r *http.Request) (string, bool, bool) {
	var body struct {
		Path  string `json:"path"`
		Force bool   `json:"force"`
	}
	if err := server.DecodeJSON(r, &body); err != nil || strings.Trim(body.Path, "/") == "" {
		server.WriteError(w, http.StatusBadRequest, "need {path, force?}", tileNamesDocs)
		return "", false, false
	}
	p := strings.Trim(body.Path, "/")
	if !util.ComponentPathOK(p) || util.SealedPath(p) {
		server.WriteError(w, http.StatusBadRequest, p+" is not a tile path", tileNamesDocs)
		return "", false, false
	}
	return p, body.Force, true
}

// movesWords spells out what an assignment hands over (review F4).
func movesWords(m registry.AssignMoves) string {
	var parts []string
	if m.CompKey != "" {
		from := "no path (it was free)"
		switch {
		case m.FromLive:
			from = m.From + ", a registered tile, which stops being one"
		case m.From != "":
			from = m.From + " (no tile now)"
		case len(m.Contest) > 0:
			from = "no path: it was contested by " + strings.Join(m.Contest, ", ") + ", which stay refused"
		}
		parts = append(parts, "the storage name "+m.CompKey+", from "+from)
	}
	if m.ScopeKey != "" {
		from := "no scope"
		if m.ScopeFrom != "" {
			from = m.ScopeFrom
			if m.ScopeLive {
				from += ", a live scope, which loses its resources"
			}
		}
		parts = append(parts, "the scope data key "+m.ScopeKey+", from "+from)
	}
	if len(parts) == 0 {
		return m.Path + " already owns its names: nothing moves"
	}
	return m.Path + " takes " + strings.Join(parts, "; and ") + ". What is stored under them becomes " + m.Path + "'s: " + strings.Join(m.Stores, ", ")
}

// namesChanged applies a change of the table: the scan registers or refuses
// what it decides, and the runtime follows.
func (b *Broker) namesChanged() {
	_ = b.Reg.Rescan()
	b.Reg.RefreshUnexplained()
	b.Provision()
	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
}

// POST /tile-names/assign {path} — a workspace admin, as a person: path
// owns its storage name (and, when a scope roots there, its scope data
// key), whoever held it. A refused directory there is registered; the
// previous holder, if still there, is refused. What the name's stores hold
// — vault, build, terminal layer, data — is path's from now on.
func (b *Broker) apiTileNamesAssign(w http.ResponseWriter, r *http.Request) {
	who, ok := b.requireAdminPerson(w, r)
	if !ok {
		return
	}
	p, force, ok := tileNamesPath(w, r)
	if !ok {
		return
	}
	moves, err := b.Reg.AssignNames(p, force)
	switch {
	case errors.Is(err, registry.ErrAssignLive):
		server.WriteJSON(w, http.StatusConflict, map[string]any{
			"error": "not assigned: " + movesWords(moves) + " — send force: true (bx tile-names assign --force) to hand it over", "docs": tileNamesDocs, "moves": moves})
		return
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Warn("tile names: assigned", "path", p, "moves", movesWords(moves), "force", force, "by", who.From())
	b.namesChanged()
	server.WriteJSON(w, http.StatusOK, map[string]any{"path": p, "moved": movesWords(moves), "moves": moves, "refused": b.refusalRows()})
}

// POST /tile-names/release {path} — a workspace admin, as a person: drop
// every name path owns, once a removed tile's state is gone or is meant for
// whoever takes the name next (that path inherits its vault, build and
// data). A registered tile or a live scope keeps its names (409).
func (b *Broker) apiTileNamesRelease(w http.ResponseWriter, r *http.Request) {
	who, ok := b.requireAdminPerson(w, r)
	if !ok {
		return
	}
	p, _, ok := tileNamesPath(w, r)
	if !ok {
		return
	}
	keys, err := b.Reg.ReleaseNames(p)
	if err != nil {
		server.WriteError(w, http.StatusConflict, err.Error(), tileNamesDocs)
		return
	}
	slog.Info("tile names: released", "path", p, "names", keys, "by", who.From())
	b.namesChanged()
	server.WriteJSON(w, http.StatusOK, map[string]any{"path": p, "released": keys, "refused": b.refusalRows()})
}

// nameHeldRefusal answers 409 when comp's storage name is another path's
// (a refused directory, or a removed tile's): a route handed a raw path
// that reads or writes a CompKey-named store (backup archives, restores)
// must not reach that other path's. false: answered.
func (b *Broker) nameHeldRefusal(w http.ResponseWriter, p auth.Principal, comp string) bool {
	h, elsewhere := b.Reg.NameHolder(strings.Trim(comp, "/"))
	if !elsewhere {
		return true
	}
	other := "another tile"
	if b.mayKnowOf(p, h) {
		other = h
	}
	comp = strings.Trim(comp, "/")
	server.WriteError(w, http.StatusConflict, comp+"'s storage name "+util.CompKey(comp)+" belongs to "+other+": the archives, vault and build it names are that tile's (bx tile-names)", tileNamesDocs)
	return false
}
