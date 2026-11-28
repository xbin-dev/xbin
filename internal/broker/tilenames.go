package broker

// tilenames.go — the broker's side of the tile-names table (registry
// tilenames.go): a creation route claims a new tile's storage name right
// before it writes the tree (moving a removed tile's runtime state aside
// first), a directory the registry did not register for its name is an
// alert for admins and for the people who can read it, and a workspace
// admin lists, assigns and releases names (GET /tile-names, POST
// /tile-names/assign, POST /tile-names/release; bx tile-names).

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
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

// The rule every creation route keeps (TestARefusedCreationChangesNothing,
// all five routes): after any refusal — before the names are claimed or
// after — the tile-names table, .xbin/aside and the workspace tree are as
// they were before the request. So a route checks all it can before it
// claims (claimTileNames); what it can only find out once it writes (a copy
// whose uses don't resolve, a repository that isn't a tile) it refuses
// through its tileClaim, which removes what it made, brings back what it
// moved aside and drops a claim it made (refuse). A failure past that
// point (an I/O error) is answered the same way; what could not be put
// back is said.

// tileClaim is a creation route's hold on a new tile's names from the claim
// on: fresh when the claim is this request's, aside what it moved, tree the
// new tile's directory as it was before the writer (createundo.go), dep the
// undo of a removed tile's deployment state it reset. done: answered, either
// way; a route defers finish, so a panic in its handler undoes it all too.
type tileClaim struct {
	b       *Broker
	path    string
	fresh   bool
	aside   *registry.Aside
	tree    *treeWrite
	depUndo func() error
	depKeep func()
	done    bool
}

// testLateRefusal, in tests, refuses each route right after its writer went
// through, as a write failing midway would (TestALateRefusalChangesNothing).
var testLateRefusal func(path string) error

// wrote is the late refusal of a route whose writer returned err: err, or
// the test's.
func (tc *tileClaim) wrote(err error) error {
	if err == nil && testLateRefusal != nil {
		err = testLateRefusal(tc.path)
	}
	return err
}

// resetDeployments resets the deployment state a removed tile left at the
// path (D119i) so that a refusal puts it back (SetAsideDeploymentState).
func (tc *tileClaim) resetDeployments() {
	undo, keep, err := tc.b.setAsideDeploymentState(tc.path)
	if err != nil {
		slog.Error("a removed tile's deployment record couldn't be reset for the new tile", "tile", tc.path, "err", err)
		return
	}
	tc.depUndo, tc.depKeep = undo, keep
}

// finish, deferred by every route after its claim: a route that returns
// without answering through tc — a panic — is undone.
func (tc *tileClaim) finish() {
	if !tc.done {
		slog.Error("tile names: a create ended without an answer: undoing it", "tile", tc.path)
		tc.undo()
	}
}

// claimTileNames takes the storage name of a new tile at path just before a
// creation route writes it (registry.ClaimFresh), so of two creates racing
// for one name one wins and the other is told, then moves aside what a
// removed tile left under the names; false: answered, nothing changed.
//
// Unless they are the creator's own (a person re-creating their removed
// tile, or a nested tile of theirs: their owner entry), the runtime state
// removed tiles left under the names of the path and of the claimed paths
// beneath it — terminal layers whatever they hold, directories' layers, env
// layers, builds, Go caches, logs, people's prefs, tile sandboxes — is not
// the new tile's (review F7, S1; third review B2): it is moved aside
// (registry.MoveAsideFor), every layer that moves held meanwhile (its
// sessions ended). An org's or the workspace's path has no such person. The
// vault and data stay: a member is refused a path that still has them
// (canCreateAt, pathLeftovers); an admin creates there as before.
func (b *Broker) claimTileNames(w http.ResponseWriter, r *http.Request, path string) (*tileClaim, bool) {
	p := auth.PrincipalOf(r)
	path = strings.Trim(path, "/")
	if !util.ComponentPathOK(path) || util.SealedPath(path) {
		// a path no tile can have (xbind's own, a reserved top): nothing of
		// what is named after it is touched
		server.WriteError(w, http.StatusBadRequest, "can't create "+path+": it is no tile path", tileNamesDocs)
		return nil, false
	}
	if err := b.Reg.CheckNew(path); err != nil {
		b.nameClaimRefusal(w, p, path, err)
		return nil, false
	}
	fresh, err := b.Reg.ClaimFresh(path)
	if err != nil {
		b.nameClaimRefusal(w, p, path, err)
		return nil, false
	}
	tc := &tileClaim{b: b, path: path, fresh: fresh}
	keep := func(t string) bool { return b.previousOwner(p, t) }
	var releases []func()
	releaseAll := func() {
		for _, rel := range releases {
			rel()
		}
	}
	if b.HoldTermLayer != nil {
		for _, k := range b.Reg.LayersToMove(path, keep) {
			rel, err := b.HoldTermLayer(k) // its sessions ended: nothing mounts the layer while it moves
			if err != nil {
				releaseAll()
				tc.refuse(w, http.StatusConflict, "can't create "+path+": xbind ended the terminal sessions on the layer .xbin/term/"+k+
					" that a removed tile left under its names, but one hasn't let go of it yet — try again in a moment ("+err.Error()+")", tileNamesDocs)
				return nil, false
			}
			releases = append(releases, rel)
		}
	}
	a, err := b.Reg.MoveAsideFor(path, keep, b.sandboxPark(path, keep))
	releaseAll()
	tc.aside = a
	if a != nil && len(a.Moved) > 0 {
		b.Reg.RefreshUnexplained() // what moved is no state under the names any more
	}
	if err != nil {
		tc.refuse(w, http.StatusInternalServerError, "can't create "+path+": the runtime state a removed tile left under its name can't be moved aside — "+err.Error(), tileNamesDocs)
		return nil, false
	}
	return tc, true
}

// undo takes back what the route did since its claim, newest first: what
// its writer added to the tree, the deployment state it reset, what it moved
// aside; then it drops the claim it made. What stays aside is left in
// tc.aside (nil: nothing).
func (tc *tileClaim) undo() {
	tc.done = true
	if tc.tree != nil {
		if err := tc.tree.undo(); err != nil {
			slog.Error("tile names: a refused create couldn't remove all it wrote", "tile", tc.path, "err", err)
		}
		tc.tree = nil
		_ = tc.b.Reg.Rescan() // what it wrote may have been registered meanwhile
	}
	if tc.depUndo != nil {
		if err := tc.depUndo(); err != nil {
			slog.Error("tile names: a refused create couldn't put back the deployment state it reset", "tile", tc.path, "err", err)
		}
		tc.depUndo, tc.depKeep = nil, nil
	}
	defer tc.b.Reg.RefreshUnexplained()
	if a := tc.aside; a != nil && a.Dir != "" {
		ok := true
		if len(a.Parked) > 0 {
			if u, has := tc.b.tileSandboxes().(interface{ UnparkTile(dir string) error }); has {
				if err := u.UnparkTile(filepath.Join(tc.b.Reg.Root, filepath.FromSlash(a.Dir))); err != nil {
					ok = false
					slog.Error("tile names: a refused create's tile sandboxes stay aside", "tile", tc.path, "err", err)
				}
			}
		}
		if ok {
			if err := tc.b.Reg.PutBack(a); err != nil {
				slog.Error("tile names: a refused create couldn't put back all it moved aside", "tile", tc.path, "err", err)
			} else {
				tc.aside = nil
			}
		}
	} else {
		tc.aside = nil // nothing moved; what was only kept needs no word
	}
	if tc.fresh {
		if err := tc.b.Reg.Unclaim(tc.path); err != nil {
			slog.Error("tile names: a refused create's claim couldn't be dropped", "tile", tc.path, "err", err)
		}
		tc.fresh = false
	}
}

// refuse answers the create's refusal after its claim: undo, then the
// error, with movedAside only for what could not be put back.
func (tc *tileClaim) refuse(w http.ResponseWriter, code int, msg string, docs ...string) {
	tc.undo()
	failAfterClaim(w, tc.aside, code, msg, docs...)
}

// undoInto is refuse for a route that writes its own error payload.
func (tc *tileClaim) undoInto(payload map[string]any) {
	tc.undo()
	withMovedAside(payload, tc.aside)
}

// answer adds what the create moved aside (and kept) to its answer: it went
// through, and what it reset is dropped for good.
func (tc *tileClaim) answer(out map[string]any) {
	tc.done = true
	if tc.depKeep != nil {
		tc.depKeep()
	}
	tc.tree.close()
	withMovedAside(out, tc.aside)
}

// sandboxPark is MoveAsideFor's park for path: the tile sandboxes the
// removed tile at path (and those under it) defined, stopped and put aside
// with their state (tilesbx ParkTile), but those keep says are the
// creator's own; nil when there are none.
func (b *Broker) sandboxPark(path string, keep func(string) bool) func(dir string) ([]string, error) {
	h := b.tileSandboxes()
	pk, ok := h.(interface {
		ParkTile(path, dir string, keep func(string) bool) ([]string, error)
	})
	if !ok {
		return nil
	}
	if n, _ := h.Leftovers(path); n == 0 {
		return nil
	}
	return func(dir string) ([]string, error) { return pk.ParkTile(path, dir, keep) }
}

// failAfterClaim answers a create that failed once something was moved
// aside for it: the error, and movedAside — what moved stays aside, and is
// said even so.
func failAfterClaim(w http.ResponseWriter, a *registry.Aside, code int, msg string, docs ...string) {
	if a == nil {
		server.WriteError(w, code, msg, docs...)
		return
	}
	out := map[string]any{"error": msg, "movedAside": a}
	if len(docs) > 0 && docs[0] != "" {
		out["docs"] = docs[0]
	}
	server.WriteJSON(w, code, out)
}

// previousOwner: p is the person path's owner entry names — a person
// re-creating their own removed tile.
func (b *Broker) previousOwner(p auth.Principal, path string) bool {
	if b.Users == nil || p.UserID == "" {
		return false
	}
	kind, id, err := users.ParseOwner(b.Users.Owner(path))
	return err == nil && kind == users.OwnerKindUser && id == p.UserID
}

// nameClaimRefusal answers a create CheckNew or ClaimFresh refused.
func (b *Broker) nameClaimRefusal(w http.ResponseWriter, p auth.Principal, path string, err error) {
	var nt *registry.NameTaken
	var ny *registry.NotYet
	switch {
	case errors.As(err, &nt):
		server.WriteError(w, http.StatusConflict, "can't create "+nt.Message(b.mayKnowOf(p, nt.Holder)), tileNamesDocs)
	case errors.As(err, &ny): // a directory not read yet may hold the name: the admins' alert names it
		server.WriteError(w, http.StatusConflict, "can't create "+ny.Message(b.IsAdmin(p)), tileNamesDocs)
	case util.TildeNameRefusal(path) != "":
		server.WriteError(w, http.StatusForbidden, err.Error(), tileNamesDocs)
	default:
		server.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

// withMovedAside adds what a create moved aside to its answer: one field,
// movedAside {dir, path, time, moved, kept}, when something was moved or
// left.
func withMovedAside(out map[string]any, a *registry.Aside) {
	if a != nil {
		out["movedAside"] = a
	}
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
	if admin {
		layers, nLayers := b.Reg.UnexplainedLayers()
		var stores []string
		for _, u := range b.Reg.UnexplainedState() {
			if !slices.Contains(layers, u) {
				stores = append(stores, u)
			}
		}
		var what []string
		if len(stores) > 0 {
			what = append(what, strings.Join(stores, ", "))
		}
		if nLayers > 0 { // a workspace may hold dozens, each a sub-directory's from before: counted, never listed here
			what = append(what, fmt.Sprintf("%d terminal layer(s) under .xbin/term (most likely sub-directories' from before this version, which now start on a layer of their own; GET /tile-names, bx tile-names, lists them)", nLayers))
		}
		if a, ok := pendingAlert(b.Reg.PendingDirs()); ok {
			out = append(out, a)
		}
		if len(what) > 0 {
			out = append(out, Alert{Level: "warn", Kind: "tile-name", Message: "xbind keeps state named after no tile it knows: " + strings.Join(what, "; ") +
				" — left by tiles removed before this version kept names, by sub-directories' terminals before it, or by an older xbind." +
				" xbind gives none of it to another path on its own: a directory that would take one of these names stays unregistered until an admin assigns it (bx tile-names assign <path>), and a tile created there through xbind starts with the runtime state moved aside (docs/elements.md)"})
		}
	}
	return out
}

// pendingAlert is the admins' alert while a directory is pending
// (registry tilenamespending.go): which, why, since when, and what it means.
func pendingAlert(pend []registry.Pending) (Alert, bool) {
	if len(pend) == 0 {
		return Alert{}, false
	}
	var dirs []string
	unread := false
	for i, d := range pend {
		unread = unread || d.Unread // over all of them; five are listed
		switch {
		case i < 5:
			dirs = append(dirs, d.Path+" since "+d.Since.Format(time.RFC3339)+": "+d.Why)
		case i == 5:
			dirs = append(dirs, fmt.Sprintf("and %d more (GET /tile-names, bx tile-names)", len(pend)-i))
		}
	}
	msg := "xbind could not read " + strings.Join(dirs, "; ") +
		" — a failure that says nothing of what is there (an I/O error, out of descriptors, a FUSE server gone). Tiles beneath are kept as the last scan read them, or not yet read: nothing new beneath is registered until a scan reads the directory"
	if unread {
		msg += "; one not read since this version began keeping tile names has what is beneath it registered then as tiles that were there before"
	}
	return Alert{Level: "warn", Kind: "tile-name", Message: msg + " (docs/elements.md)"}, true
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
// their names, the table's size, the state no claim explains, what creates
// moved aside (.xbin/aside: path, time, size), the directories no scan could
// read (pending), and with path what the table says of p's names.
func (b *Broker) apiTileNames(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	comp, scope, contested := b.Reg.NameClaimCount()
	out := map[string]any{"refused": b.refusalRows(), "claims": map[string]int{"comp": comp, "scope": scope, "contested": contested},
		"unexplained": emptyIfNil(b.Reg.UnexplainedState()), "unexplainedLayers": layerCount(b.Reg), "aside": b.Reg.AsideDirs(),
		"pending": b.Reg.PendingDirs()}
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

// layerCount is GET /tile-names' unexplainedLayers: how many terminal
// layers no claim explains (the first of them are in unexplained).
func layerCount(reg *registry.Registry) int {
	_, n := reg.UnexplainedLayers()
	return n
}
