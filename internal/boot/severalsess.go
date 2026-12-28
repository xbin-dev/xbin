package boot

// severalsess.go — what sessions on several tiles (D441, internal/term
// several.go) ask of the rest of xbind.

import (
	"cmp"
	"context"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/watch"
)

// writtenTiles answers which of a session's tiles were written, from the
// workspace's watcher (term.Manager.Written).
func writtenTiles(w *watch.Watcher) term.WatchTiles {
	return func(tiles []string) (func(context.Context) []string, func()) {
		t := w.Track(tiles)
		return t.Written, t.Stop
	}
}

// setupSeveral registers the picker's route.
func (st *State) setupSeveral(srv *server.Server) {
	srv.RegisterAPI("GET /term/sessions/tiles", st.apiSessionTiles)
}

const severalDocs = "/docs/protocol/agents.md"

// pickTile is one tile as the picker of a session on several shows it.
type pickTile struct {
	Tile string `json:"tile"`
	Name string `json:"name"`
	// Can: a session of the caller's may have it. Why says why not.
	Can bool   `json:"can"`
	Why string `json:"why,omitempty"`
	// Calls: it may call the tile the session starts from; CalledBy: that
	// one may call it. Near: they lie in the same folder.
	Calls    bool `json:"calls,omitempty"`
	CalledBy bool `json:"calledBy,omitempty"`
	Near     bool `json:"near,omitempty"`
	// Others: who else can change its code (account ids; its owner first).
	// Trusted: the caller trusts it all the same.
	Others  []string `json:"others,omitempty"`
	Trusted bool     `json:"trusted,omitempty"`
}

// rank orders the picker: what calls it or is called by it first, then its
// folder, then the rest.
func (t pickTile) rank() int {
	switch {
	case t.Calls || t.CalledBy:
		return 0
	case t.Near:
		return 1
	}
	return 2
}

// apiSessionTiles — GET /term/sessions/tiles?cwd=<tile>: the tiles a session
// the caller starts from cwd's may have beside it, as far as they may know
// of them, and those of the last such session. Everything it says is in
// memory: the registry, the levels, the grants and bindings; the last set
// is read from the person's past sessions once.
func (st *State) apiSessionTiles(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if st.Term == nil || p.Component != "" || p.Agent != "" {
		server.WriteError(w, http.StatusForbidden, "a session on several tiles is a person's own to start", severalDocs)
		return
	}
	first, ok := st.Term.TileOf(r.URL.Query().Get("cwd"))
	if !ok || !p.CanTerminalTile(first) {
		server.WriteError(w, http.StatusForbidden, "your account doesn't have terminal access to this tile", severalDocs)
		return
	}
	rows := []pickTile{}
	for _, c := range st.Reg.Components() {
		if c.Sealed || c.IsTemplate() || c.Path == first || !p.CanReadTile(c.Path) {
			continue
		}
		rows = append(rows, st.pickTile(p, first, c.Path, c.Manifest.DisplayTitle()))
	}
	slices.SortFunc(rows, func(a, b pickTile) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Tile, b.Tile))
	})
	last := slices.DeleteFunc(slices.Clone(st.Term.LastTiles(p, first)), func(t string) bool {
		_, there := st.Reg.Component(t)
		return !there || !p.CanReadTile(t)
	})
	if last == nil {
		last = []string{}
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"tiles": rows, "last": last})
}

func (st *State) pickTile(p auth.Principal, first, tile, title string) pickTile {
	t := pickTile{Tile: tile, Name: cmp.Or(title, path.Base(tile)), Can: p.CanTerminalTile(tile), Near: path.Dir(tile) == path.Dir(first)}
	if !t.Can {
		t.Why = "your account doesn't have terminal access to this tile"
	}
	if st.Broker == nil {
		return t
	}
	t.Calls, t.CalledBy = st.Broker.Calls(tile, first), st.Broker.Calls(first, tile)
	src, trusted, ok := st.Term.TileSource(p, tile)
	if !ok {
		return t
	}
	if src.OwnerKind == "person" {
		t.Others = append(t.Others, src.OwnerID)
	}
	for _, id := range src.Editors {
		if id != src.OwnerID || src.OwnerKind != "person" {
			t.Others = append(t.Others, id)
		}
	}
	t.Trusted = trusted
	return t
}
