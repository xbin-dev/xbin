package boot

// tileruntime_procs.go — a tile's processes (D387; docs/protocol/runtime.md
// §A tile's runtime): GET /tiles/runtime/procs lists the tile's sandboxes
// and their processes (internal/tileprocs), POST /tiles/runtime/kill ends
// one process (tileprocs.Kill, every guard in one file), POST
// /tiles/runtime/backend stops or restarts a backend through the runner's
// own stop and restart. Demand-driven: nothing samples while nobody asks
// (the usage is the 2 s sampler's, which runs only while asked).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/tileprocs"
	"github.com/xbin-dev/xbin/internal/tilesbx"
	"github.com/xbin-dev/xbin/internal/util"
)

const runtimeDocs = "/docs/protocol/runtime.md"

// tileProcs is the listing's state (each reader's last CPU reading of a
// tile) and the kernel's half of a kill: the host's, a test's fakes.
var tileProcs = struct {
	lister *tileprocs.Lister
	pidfds tileprocs.Pidfds
}{&tileprocs.Lister{Proc: tileprocs.HostProc()}, tileprocs.HostPidfds{}}

func (st *State) registerTileProcsAPI(srv *server.Server) {
	srv.RegisterAPI("GET /tiles/runtime/procs", st.serveTileProcs)
	srv.RegisterAPI("POST /tiles/runtime/kill", st.serveTileKill)
	srv.RegisterAPI("POST /tiles/runtime/backend", st.serveTileBackend)
}

// runtimeTile is the tile a Runtime route names, or why not: a person —
// never a component's credential (a tile, its terminal, its frame) or a
// delegate — who is a workspace admin or has terminal level on it.
func (st *State) runtimeTile(w http.ResponseWriter, p auth.Principal, tile string) bool {
	switch {
	case tile == "":
		server.WriteError(w, http.StatusBadRequest, "name the tile: tile=<path>", runtimeDocs)
	case util.SealedPath(tile):
		server.WriteError(w, http.StatusBadRequest, util.SealedRefusal(tile, "it has no Runtime view"), server.SealedDocs)
	case p.Component != "" || p.Agent != "" || !(tileprocs.AdminPerson(p) || p.CanTerminalTile(tile)):
		server.WriteError(w, http.StatusForbidden, "a tile's Runtime is a workspace admin's, or a person's with terminal access to it, in their own session", runtimeDocs)
	default:
		if _, ok := st.Reg.Component(tile); !ok {
			server.WriteError(w, http.StatusNotFound, "no such tile: "+tile, runtimeDocs)
			return false
		}
		return true
	}
	return false
}

// GET /tiles/runtime/procs?tile=
func (st *State) serveTileProcs(w http.ResponseWriter, r *http.Request) {
	p, tile := auth.PrincipalOf(r), strings.Trim(r.URL.Query().Get("tile"), "/")
	if !st.runtimeTile(w, p, tile) {
		return
	}
	c := tileprocs.Caller{Reader: cmp.Or(p.UserID, "owner"), Admin: tileprocs.AdminPerson(p), Home: term.HomeKey(p),
		Barred: func(id string) bool { return st.sessionBarred(p, id) }}
	if p.UserID != "" && !p.ViewAs() { // (viewing as someone opens no partition of theirs)
		c.Partition = "user:" + p.UserID
	}
	server.WriteJSON(w, http.StatusOK, tileProcs.lister.List(tile, c, st.procSources(tile)))
}

// sessionBarred reports whether p, whose session id is by its person, may
// not open it: what its own routes answer (term.Manager.MayDrive). One that
// is only starting is its person's, and not a viewer's.
func (st *State) sessionBarred(p auth.Principal, id string) bool {
	if st.Term == nil {
		return p.ViewAs()
	}
	err := st.Term.MayDrive(id, p)
	return err != nil && (p.ViewAs() || errors.Is(err, term.ErrForbidden))
}

// procSources are the listing's answers: the registry's rows of tile, the
// sampler's usage as GET /sandboxes reads it (statsOf), each leaf's caps
// and members.
func (st *State) procSources(tile string) tileprocs.Sources {
	bySandbox, byTile, _ := st.Run.SandboxStats()
	split, byGen := st.deploymentStats(tile)
	src := tileprocs.Sources{
		Entries:  st.Sbx.List(sbx.Filter{Tile: tile}),
		LeafPids: st.leafPids,
		Usage: func(e sbx.Entry) tileprocs.Usage {
			var u tileprocs.Usage
			if s := statsOf(e, bySandbox, byTile, split, byGen); s != nil {
				cpu, mem, pids := s.CPU/100, s.Mem, s.Pids // the sampler's percent of one core → cores, as the history has it
				u.CPU, u.Mem, u.Pids = &cpu, &mem, &pids
			}
			if pt, ok := ioPoint(e, bySandbox, byTile, split); ok && e.Mode == sbx.Host { // only there are every process's counters readable
				u.IORead, u.IOWrite = &pt.RBps, &pt.WBps
			}
			return u
		},
		Limit: func(e sbx.Entry) tileprocs.Limit {
			if e.Leaf == "" {
				return tileprocs.Limit{}
			}
			caps, _ := st.Run.LeafCaps(e)
			return tileprocs.LimitOf(caps)
		},
		Status: func(e sbx.Entry) string {
			if e.Kind != sbx.Backend || e.Partition != "" {
				return ""
			}
			if ds := st.Run.DeploymentStatus(e.Tile, cmp.Or(e.Deployment, util.MainDeployment)); ds.Gen != 0 && ds.Gen != e.Gen {
				return "draining" // an older generation, finishing its requests
			}
			return ""
		},
	}
	if st.Term != nil {
		src.Session = func(id string) (tileprocs.Session, bool) {
			info, ok := st.Term.Info(id)
			return tileprocs.Session{Name: info.Name, Status: info.Status, Personal: info.Personal()}, ok
		}
	}
	return src
}

// ioPoint is the sampler's point that carries e's I/O rates.
func ioPoint(e sbx.Entry, bySandbox, byTile map[string]runner.StatsPoint, split map[string]bool) (runner.StatsPoint, bool) {
	if e.Kind == sbx.Backend {
		if split[e.Tile] {
			return runner.StatsPoint{}, false
		}
		pt, ok := byTile[e.Tile]
		return pt, ok
	}
	pt, ok := bySandbox[e.ID]
	return pt, ok
}

// leafPids is e's cgroup leaf's members, every node beneath it included.
func (st *State) leafPids(e sbx.Entry) ([]int, bool) {
	if e.Leaf == "" {
		return nil, false
	}
	return st.Run.LeafCgroup(e).ProcsTree(e.Leaf)
}

// POST /tiles/runtime/kill {tile, sandbox, pid, start, signal}
func (st *State) serveTileKill(w http.ResponseWriter, r *http.Request) {
	var req tileprocs.KillRequest
	if err := server.DecodeJSON(r, &req); err != nil {
		server.WriteError(w, http.StatusBadRequest, "bad body: "+err.Error(), runtimeDocs)
		return
	}
	req.Tile = strings.Trim(req.Tile, "/")
	done, refused := tileprocs.Kill(auth.PrincipalOf(r), req, tileprocs.KillDeps{
		Entry:    st.Sbx.Get,
		Entries:  func(tile string) []sbx.Entry { return st.Sbx.List(sbx.Filter{Tile: tile}) },
		LeafPids: st.leafPids,
		Proc:     tileProcs.lister.Proc,
		Pidfds:   tileProcs.pidfds,
		Stop:     func(e sbx.Entry) error { return st.stopSandbox(e, auth.PrincipalOf(r)) },
		Record:   st.recordRuntimeAct,
	})
	if refused != nil {
		out := map[string]any{"error": refused.Message, "refusal": refused.Code, "docs": runtimeDocs}
		if refused.Stop != nil {
			out["stop"] = refused.Stop
		}
		server.WriteJSON(w, refused.Status, out)
		return
	}
	server.WriteJSON(w, http.StatusOK, done)
}

// stopSandbox is e's own stop, the one its owner's code makes: a session's
// end (term.Manager.Kill, the end the session's close takes, with its
// bookkeeping), a tile sandbox's stop (its state kept, as its manager's
// stop keeps it), a backend's asked-for stop (the runner's, never a crash).
// by is who asked: somebody else's session says so in its last words.
func (st *State) stopSandbox(e sbx.Entry, by auth.Principal) error {
	switch e.Kind {
	case sbx.Terminal, sbx.Agent:
		if st.Term == nil || !st.Term.KillBy(e.ID, by) {
			return errors.New("that session ended already")
		}
		return nil
	case sbx.Tile:
		if st.TileSbx == nil {
			return errors.New("tile sandboxes are off here")
		}
		return st.TileSbx.Stop(tilesbx.Key{Tile: e.Tile, Deployment: e.Deployment}, e.Name, "a workspace admin stopped it")
	case sbx.Backend:
		dep := cmp.Or(e.Deployment, util.MainDeployment)
		if e.Partition != "" {
			st.Run.StopPartition(e.Tile, dep, e.Partition)
			return nil
		}
		if !st.Run.StopAsked(e.Tile, dep) {
			return errors.New("that backend stopped already")
		}
		return nil
	}
	return fmt.Errorf("xbind has no stop for a sandbox of kind %q", e.Kind)
}

// recordRuntimeAct writes an admin's act to xbind's log and as one line of
// the tile's backend log: the deployment's, a partition's own, the
// primary's for a session or a tile sandbox. The backend log is read by
// the tile's terminal-level people, so a session there is named by its id
// alone, never its person.
func (st *State) recordRuntimeAct(e sbx.Entry, ev tileprocs.Event) {
	slog.Info("tile runtime: an admin's "+ev.Action, "admin", ev.Who, "tile", e.Tile, "sandbox", e.ID,
		"kind", e.Kind, "user", e.User, "partition", e.Partition, "pid", ev.PID, "name", ev.Name, "signal", ev.Signal)
	what := fmt.Sprintf("the %s sandbox %s", e.Kind, e.ID)
	line := fmt.Sprintf("a workspace admin (%s) stopped %s", ev.Who, what)
	if ev.Action == "signal" {
		line = fmt.Sprintf("a workspace admin (%s) sent %s to process %d (%s) of %s", ev.Who, ev.Signal, ev.PID, ev.Name, what)
	}
	if e.Kind == sbx.Backend {
		st.Run.NoteLog(e.Tile, cmp.Or(e.Deployment, util.MainDeployment), partitionKey(e), line)
		return
	}
	tiles := e.Tiles // a session on several is each of theirs; none of them is told of the others
	if len(tiles) == 0 {
		tiles = []string{e.Tile}
	}
	for _, t := range tiles {
		st.Run.NoteLog(t, st.primaryOf(t), "", line)
	}
}

// partitionKey is the partition key a person's partition's registry id
// names ("backend@<pkey>:…", "backend+<dep>@<pkey>:…"), "" for any other.
func partitionKey(e sbx.Entry) string {
	if e.Partition == "" {
		return ""
	}
	head, _, _ := strings.Cut(e.ID, ":")
	_, pkey, _ := strings.Cut(head, "@")
	return pkey
}

func (st *State) primaryOf(tile string) string {
	if st.Deployments == nil {
		return util.MainDeployment
	}
	return st.Deployments.Primary(tile)
}

// backendReq is POST /tiles/runtime/backend's body.
type backendReq struct {
	Tile       string `json:"tile"`
	Deployment string `json:"deployment"` // "": the primary
	Partition  string `json:"partition"`  // "user:<id>": that person's partition
	Action     string `json:"action"`     // "restart" | "stop"
}

// POST /tiles/runtime/backend {tile, deployment?, partition?, action}
func (st *State) serveTileBackend(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if !tileprocs.AdminPerson(p) {
		server.WriteError(w, http.StatusForbidden, "stopping or restarting a backend is a workspace admin's, in their own session", runtimeDocs)
		return
	}
	var req backendReq
	if err := server.DecodeJSON(r, &req); err != nil {
		server.WriteError(w, http.StatusBadRequest, "bad body: "+err.Error(), runtimeDocs)
		return
	}
	req.Tile = strings.Trim(req.Tile, "/")
	if req.Action != "restart" && req.Action != "stop" {
		server.WriteError(w, http.StatusBadRequest, `action is "restart" or "stop"`, runtimeDocs)
		return
	}
	if !st.runtimeTile(w, p, req.Tile) {
		return
	}
	c, _ := st.Reg.Component(req.Tile)
	dep := cmp.Or(req.Deployment, st.primaryOf(req.Tile))
	switch {
	case !util.DeploymentNameOK(dep):
		server.WriteError(w, http.StatusBadRequest, badDeploymentName, runtimeDocs)
		return
	case st.Deployments != nil && !st.Deployments.HasDeployment(req.Tile, dep), st.Deployments == nil && dep != util.MainDeployment:
		server.WriteError(w, http.StatusNotFound, util.NoDeployment(req.Tile, dep).Error(), runtimeDocs)
		return
	case !c.HasBackend():
		server.WriteError(w, http.StatusBadRequest, req.Tile+" has no backend: its files are served as they are", runtimeDocs)
		return
	case req.Partition != "" && !strings.HasPrefix(req.Partition, "user:"):
		server.WriteError(w, http.StatusBadRequest, `partition is a person's: "user:<id>"`, runtimeDocs)
		return
	case req.Partition != "" && req.Action == "restart":
		server.WriteError(w, http.StatusBadRequest, "a person's partition is restarted by its stop: it starts again on its next request", runtimeDocs)
		return
	}
	e := sbx.Entry{Kind: sbx.Backend, Tile: req.Tile, Partition: req.Partition}
	if dep != util.MainDeployment {
		e.Deployment = dep
	}
	who := cmp.Or(p.UserID, "owner")
	out := map[string]any{"tile": req.Tile, "deployment": dep, "action": req.Action}
	if req.Partition != "" {
		out["partition"] = req.Partition
	}
	line := fmt.Sprintf("a workspace admin (%s) asked for a %s of the backend", who, req.Action)
	switch {
	case req.Partition != "":
		for _, x := range st.Sbx.List(sbx.Filter{Tile: req.Tile, Kind: sbx.Backend}) {
			if x.Partition == req.Partition && cmp.Or(x.Deployment, util.MainDeployment) == dep {
				e.ID = x.ID // its log is the partition's own: its key is in the id
			}
		}
		st.Run.StopPartition(req.Tile, dep, req.Partition)
	case req.Action == "stop":
		out["stopped"] = st.Run.StopAsked(req.Tile, dep)
	default:
		// (its start is marked "manual" in the tile's history: D386)
		if err := st.Run.Restart(runner.WithStartCause(context.WithoutCancel(r.Context()), tilehist.CauseManual, ""), c, dep, nil); err != nil {
			slog.Warn("tile runtime: an admin's restart failed", "admin", who, "tile", req.Tile, "deployment", dep, "err", err)
			st.Run.NoteLog(req.Tile, dep, "", line+": it failed: "+err.Error())
			server.WriteError(w, http.StatusConflict, "the restart failed: "+err.Error(), runtimeDocs)
			return
		}
		out["gen"] = st.Run.DeploymentStatus(req.Tile, dep).Gen
	}
	slog.Info("tile runtime: an admin's backend "+req.Action, "admin", who, "tile", req.Tile, "deployment", dep, "partition", req.Partition)
	st.Run.NoteLog(req.Tile, dep, partitionKey(e), line)
	server.WriteJSON(w, http.StatusOK, out)
}
