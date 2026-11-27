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
	c, _, ok := b.Reg.Resolve(path)
	return ok && c != nil && c.Path != path && b.attributedCanRead(p, c.Path)
}

// readsDir: p may read path, or the tile its directory sits in (a refused
// directory is that tile's).
func (b *Broker) readsDir(p auth.Principal, path string) bool {
	if p.CanReadTile(path) {
		return true
	}
	c, _, ok := b.Reg.Resolve(path)
	return ok && c != nil && c.Path != path && p.CanReadTile(c.Path)
}

// claimTileNames takes the storage name of a new tile at path just before a
// creation route writes it (registry.ClaimNew), so of two creates racing
// for one name one wins and the other is told. false: answered.
func (b *Broker) claimTileNames(w http.ResponseWriter, p auth.Principal, path string) bool {
	path = strings.Trim(path, "/")
	err := b.Reg.ClaimNew(path)
	if err == nil {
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
	comp, scope := b.Reg.NameClaimCount()
	out := map[string]any{"refused": b.refusalRows(), "claims": map[string]int{"comp": comp, "scope": scope}}
	if p := strings.Trim(r.URL.Query().Get("path"), "/"); p != "" {
		ck, ch, sk, sh, err := b.Reg.NamesOf(p)
		if err != nil {
			server.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out["path"] = map[string]any{"path": p, "compKey": ck, "compHolder": ch, "scopeKey": sk, "scopeHolder": sh}
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// tileNamesBody is the body of POST /tile-names/assign and /release.
func tileNamesPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		Path string `json:"path"`
	}
	if err := server.DecodeJSON(r, &body); err != nil || strings.Trim(body.Path, "/") == "" {
		server.WriteError(w, http.StatusBadRequest, "need {path}", tileNamesDocs)
		return "", false
	}
	p := strings.Trim(body.Path, "/")
	if !util.ComponentPathOK(p) || util.SealedPath(p) {
		server.WriteError(w, http.StatusBadRequest, p+" is not a tile path", tileNamesDocs)
		return "", false
	}
	return p, true
}

// namesChanged applies a change of the table: the scan registers or refuses
// what it decides, and the runtime follows.
func (b *Broker) namesChanged() {
	_ = b.Reg.Rescan()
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
	p, ok := tileNamesPath(w, r)
	if !ok {
		return
	}
	prev, err := b.Reg.AssignNames(p)
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Info("tile names: assigned", "path", p, "from", prev, "by", who.From())
	b.namesChanged()
	server.WriteJSON(w, http.StatusOK, map[string]any{"path": p, "from": prev, "refused": b.refusalRows()})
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
	p, ok := tileNamesPath(w, r)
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
