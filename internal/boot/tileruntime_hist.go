package boot

// tileruntime_hist.go — a tile's history and its peers (D384, D385, D386;
// docs/protocol/runtime.md §A tile's runtime): the tile history store,
// wired to the runner (marks and the slow tick) and the proxy (requests),
// and its two reads:
//
//	GET /tiles/runtime?tile=<path>&range=1h|24h|30d
//	GET /tiles/runtime/peers?tile=<path>&range=1h|24h|30d
//
// Who may read them (plans/tile-runtime.md): a workspace admin — a person
// — or a person whose level on the tile is terminal; never a tile's
// credential (its backend, page or terminal), never a delegate (the
// delegation table refuses it before the handler). A peer tile the caller
// can't read is named "" and marked hidden, with its numbers.

import (
	"net/http"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/proxy"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
)

const tileRuntimeDocs = "/docs/protocol/runtime.md"

// tileHistories is each State's tile history, *State → *tilehist.Store (the
// State struct stays as it is: boot.go's size).
var tileHistories sync.Map

// registerTileRuntimeHist makes the tile history, hands it to the runner
// and the proxy, and mounts its reads. Before any backend starts: the route
// table is mounted before the always-on step and before serving.
func (st *State) registerTileRuntimeHist(srv *server.Server) {
	h := tilehist.New(st.WS, nil)
	tileHistories.Store(st, h)
	st.Run.SetHistory(h)
	st.Run.SetStartCauseOf(proxy.StartCause)
	if st.Proxy != nil {
		st.Proxy.Hist = h
	}
	rd := tileRuntimeReads{hist: h, reg: st.Reg, running: st.Run.HistRunning, limits: st.Run.HistLimits}
	srv.RegisterAPI("GET /tiles/runtime", rd.history)
	srv.RegisterAPI("GET /tiles/runtime/peers", rd.peers)
	st.registerCapacity(srv, h) // the server's own figures, off the same slow tick (capacity.go)
}

// tileHistory is st's tile history (nil before the route table).
func (st *State) tileHistory() *tilehist.Store {
	h, _ := tileHistories.Load(st)
	s, _ := h.(*tilehist.Store)
	return s
}

// closeTileHistory writes what changed, at shutdown, after the backends
// stopped (their stop marks are in it).
func (st *State) closeTileHistory() {
	if h := st.tileHistory(); h != nil {
		h.Close()
		tileHistories.Delete(st)
	}
}

type tileRuntimeReads struct {
	hist    *tilehist.Store
	reg     *registry.Registry
	running func(tile string) bool
	limits  func(tile string) (memBytes int64, cpu float64, pids int64)
}

// target is the request's tile and range index, or the refusal written.
func (rd tileRuntimeReads) target(w http.ResponseWriter, r *http.Request) (p auth.Principal, tile string, ri int, ok bool) {
	p = auth.PrincipalOf(r)
	q := r.URL.Query()
	tile = strings.Trim(q.Get("tile"), "/")
	switch {
	case p.Component != "":
		server.WriteError(w, http.StatusForbidden, "a tile's runtime is read by people: a workspace admin, or someone with terminal access to the tile — not by a tile's credentials", tileRuntimeDocs)
		return
	case p.Agent != "" || p.Via == "delegate":
		server.WriteError(w, http.StatusForbidden, "a tile's runtime is not read by a person's agent", tileRuntimeDocs)
		return
	case tile == "":
		server.WriteError(w, http.StatusBadRequest, "tile is required: ?tile=<path>", tileRuntimeDocs)
		return
	case util.SealedPath(tile): // the gate says so first; this is the boundary (D227)
		server.WriteError(w, http.StatusBadRequest, util.SealedRefusal(tile, "it has no tile window: its runtime is the admin console's (GET /runtime?sealed=1)"), server.SealedDocs)
		return
	case !p.IsAdmin() && !p.CanTerminalTile(tile):
		server.WriteError(w, http.StatusForbidden, "a tile's runtime is read by a workspace admin, or someone with terminal access to "+tile, tileRuntimeDocs)
		return
	}
	if _, found := rd.reg.Component(tile); !found {
		server.WriteError(w, http.StatusNotFound, "no such tile: "+tile, tileRuntimeDocs)
		return
	}
	name := q.Get("range")
	if name == "" {
		name = "1h"
	}
	ri, found := tilehist.RangeIndex(name)
	if !found {
		server.WriteError(w, http.StatusBadRequest, `range is one of 1h, 24h, 30d`, tileRuntimeDocs)
		return
	}
	return p, tile, ri, true
}

// histLimits are today's caps, for the charts' ceilings (absent: none).
type histLimits struct {
	MemBytes int64   `json:"memBytes,omitempty"`
	CPU      float64 `json:"cpu,omitempty"`
	Pids     int64   `json:"pids,omitempty"`
}

// histState is the tile now.
type histState struct {
	Running     bool  `json:"running"`
	Since       int64 `json:"since,omitempty"`
	Restarts    int   `json:"restarts,omitempty"`
	LastRequest int64 `json:"lastRequest,omitempty"`
}

type histAnswer struct {
	tilehist.View
	Limits histLimits `json:"limits"`
	State  histState  `json:"state"`
}

func (rd tileRuntimeReads) history(w http.ResponseWriter, r *http.Request) {
	_, tile, ri, ok := rd.target(w, r)
	if !ok {
		return
	}
	v := rd.hist.View(tile, ri)
	a := histAnswer{View: v, State: histState{Running: rd.running(tile), Restarts: v.Restarts, LastRequest: v.LastRequest}}
	if a.State.Since = v.StopSince; a.State.Running { // since when it runs — or, stopped, since its last stop
		a.State.Since = v.RunSince
	}
	a.Limits.MemBytes, a.Limits.CPU, a.Limits.Pids = rd.limits(tile)
	server.WriteJSON(w, http.StatusOK, a)
}

// nonTilePeers are the peer keys that name no tile.
var nonTilePeers = map[string]bool{tilehist.PeerPeople: true, tilehist.PeerAgents: true, tilehist.PeerCron: true,
	tilehist.PeerBus: true, tilehist.PeerXbind: true, tilehist.PeerInternet: true, tilehist.PeerOther: true}

func (rd tileRuntimeReads) peers(w http.ResponseWriter, r *http.Request) {
	p, tile, ri, ok := rd.target(w, r)
	if !ok {
		return
	}
	in, out := rd.hist.Peers(tile, ri)
	show := func(rows []tilehist.PeerRow) []tilehist.PeerRow {
		for i := range rows {
			peer := rows[i].Peer
			if nonTilePeers[peer] {
				continue
			}
			if !p.IsAdmin() && !p.CanReadTile(peer) {
				rows[i].Peer, rows[i].Hidden = "", true
				continue
			}
			if c, found := rd.reg.Component(peer); found {
				rows[i].Name = c.Manifest.Title
			}
		}
		return rows
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"tile": tile, "range": tilehist.Ranges[ri].Name, "in": show(in), "out": show(out)})
}
