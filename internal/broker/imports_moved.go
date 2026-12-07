package broker

// imports_moved.go — a repository that moved, at the broker (the review of
// 2026-12-07; D297 point 3 as it is now: xbind follows a redirect to look,
// never to install unseen, and a record never keeps an address that
// redirects).
//
//	POST /imports/moved {tile, to}      Follow it there: the record's address becomes to
//	POST /imports/moved {tile, stay}    Stay with the old address, which answers by itself again
//
// Who may change the tile's import settings may (MayManageImport), under
// the dial gate (it asks the repository). The look-ups' side lives here
// too: what POST /imports and POST /imports/attach hold a look-up to — the
// commit it showed (create's commit, finding 9), and for a line a person's
// agent wrote, the repository the line showed (exact, finding 4).

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/server"
)

func (b *Broker) registerImportMoved(srv *server.Server) {
	srv.RegisterAPI("POST /imports/moved", b.apiImportsMoved)
}

// movedActs is the update service's side of the act (*imports.Service);
// an ImportActs without it answers 501.
type movedActs interface {
	FollowMoved(ctx context.Context, tile, by, to string) (imports.Item, error)
	StayMoved(ctx context.Context, tile, by string) (imports.Item, error)
}

// POST /imports/moved {tile, to | stay} — the tile's repository moved
// (its item's state.moved): with to, the record follows it there — xbind
// resolves the chain again and it must end at to (else 409 moved, naming
// where it ends now: look again), the new address must answer, the
// record's spec and URL become it (what it follows, its policy, a hold and
// its history stay; the old spec is kept so a roll back reaches what it ran
// there), and it is checked at once. With stay, the old address — which
// answers by itself again — is kept: the move is forgotten and updates
// resume (409 moved while it still redirects). → the item; with to, also
// note when the tile's own sign-in for the old host was dropped.
func (b *Broker) apiImportsMoved(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile string `json:"tile"`
		To   string `json:"to"`
		Stay bool   `json:"stay"`
	}
	if !b.decodeImportAct(w, r, &body, &body.Tile, "{tile, to} or {tile, stay: true}") {
		return
	}
	body.To = strings.TrimSpace(body.To)
	if (body.To == "") == !body.Stay {
		server.WriteError(w, http.StatusBadRequest, "need {tile, to} — the address the repository answers at now, as the tile's state.moved.to names it — or {tile, stay: true}", importsDocs)
		return
	}
	p := auth.PrincipalOf(r)
	if !importGate(w, b.ImportPlane.MayManageImport(p, body.Tile)) {
		return
	}
	acts, ok := b.ImportActs.(movedActs)
	if !ok {
		importRefusal(w, http.StatusNotImplemented, "", "following a repository that moved isn't available on this xbind")
		return
	}
	done, ok := b.dialFor(w, r) // it asks the repository: counted and bounded, as every dial a person makes
	if !ok {
		return
	}
	defer done()
	before, _ := b.ImportPlane.ImportOf(body.Tile)
	by := b.importActor(p)
	var item imports.Item
	var err error
	if body.Stay {
		item, err = acts.StayMoved(r.Context(), body.Tile, by)
	} else {
		item, err = acts.FollowMoved(r.Context(), body.Tile, by, body.To)
	}
	if err != nil {
		importActErr(w, err)
		return
	}
	out := b.importItem(p, item)
	// a sign-in is never sent to another host: the tile's own one, made for
	// the host it was at, goes when the repository moved to another (D296)
	if was, now := hostOfSource(before.Import.URL), hostOfSource(item.Import.URL); !body.Stay && b.ImportSignIns != nil && was != now && now != "" {
		if gone := b.ImportSignIns.TileHost(body.Tile, now); len(gone) > 0 {
			out["note"] = fmt.Sprintf("The tile's own sign-in for %s was removed: a sign-in is never sent to another host. If %s is private, make one for %s in the tile's Source section.", was, item.Import.Spec, now)
		}
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// hostOfSource is the host an address dials, "" when it names none.
func hostOfSource(url string) string {
	if d, ok := gitsrc.Dialed(url); ok {
		return d.Host
	}
	return ""
}

// commitAsLooked holds an act to the version its look-up showed (POST
// /imports' commit, as attach's): "" asks nothing; a commit that isn't one
// is 400; another one named now is 409 moved, look again. false: answered.
func commitAsLooked(w http.ResponseWriter, commit string, res gitsrc.Resolved, what string) bool {
	commit = strings.ToLower(strings.TrimSpace(commit))
	switch {
	case commit == "":
		return true
	case !fullCommitID(commit):
		server.WriteError(w, http.StatusBadRequest, "commit is the full commit id the look-up answered (its version.commit, 40 hex digits)", importsDocs)
		return false
	case commit != res.Version.Commit:
		importRefusal(w, http.StatusConflict, "moved", fmt.Sprintf("%s names %s now, not %s, which you looked at: the repository changed since. Look at it again before %s.",
			res.Source.Spec, shortVersion(res.Version), commit[:7], what), map[string]any{"commit": res.Version.Commit})
		return false
	}
	return true
}

func shortVersion(v gitsrc.Version) string {
	if v.Tag != "" {
		return v.Tag
	}
	if len(v.Commit) > 7 {
		return v.Commit[:7]
	}
	return v.Commit
}

// resolvedAsShown holds a line a person's agent wrote (exact: the change
// set's apply sends it) to the repository the line showed: a look-up that
// followed a move, or whose host's go-import page named a repository on
// another host, ends somewhere the line never said — refused, 409
// elsewhere, with where it ended, so a person looks at it in the create
// dialog. false: answered.
func resolvedAsShown(w http.ResponseWriter, typed string, res gitsrc.Resolved, exact bool, where string) bool {
	if !exact {
		return true
	}
	c, err := gitsrc.Parse(typed)
	if err != nil || len(c.Splits) == 0 {
		return true // (the look-up read it; nothing to compare)
	}
	shownHost, endHost := hostOfSource(c.Splits[0].URL), hostOfSource(res.Source.URL)
	why := ""
	switch {
	case res.MovedFrom != "":
		why = res.MovedFrom + " answers at " + res.Source.Spec + " now: the repository moved since the line was written."
	case shownHost != endHost:
		why = shownHost + " names its repository at " + endHost + " (" + res.Source.Spec + "), another host than the line showed."
	default:
		return true
	}
	importRefusal(w, http.StatusConflict, "elsewhere", why+" Nothing was applied: "+where+", where you see where it comes from.",
		map[string]any{"source": res.Source})
	return false
}

// importActMore is what an act's refusal answers beside its sentence: the
// host refused (actReachMore), and where a moved repository answers now.
func importActMore(e *imports.ActError) map[string]any {
	out := actReachMore(e)
	if e.To != "" {
		if out == nil {
			out = map[string]any{}
		}
		out["to"] = e.To
	}
	return out
}
