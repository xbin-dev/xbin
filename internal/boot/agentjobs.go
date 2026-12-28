package boot

// agentjobs.go — scheduled tile-agent jobs (D346, internal/agentjobs): the
// service built with the server (its routes, the agent-jobs event, the
// owner's pushes on the agent sessions' path), started last, stopped
// before the terminals at shutdown. Its door tools are registered with
// the door's (agenttools.go).

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agentjobs"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
)

// MinEveryEnv lowers the shortest gap between a job's runs (a Go duration),
// for tests and the UI harness: never set in a release.
const MinEveryEnv = "XBIN_AGENT_JOBS_MIN_EVERY"

// setupAgentJobs builds the service and mounts its routes. A store that
// can't be read leaves the workspace without scheduled jobs, said in
// xbind's log (their files are left alone).
func (st *State) setupAgentJobs(srv *server.Server) {
	if st.Term == nil || st.Auth == nil {
		return
	}
	min := time.Duration(0)
	if v := os.Getenv(MinEveryEnv); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			min = d
			slog.Warn("scheduled jobs: the shortest gap between runs is lowered for tests", "env", MinEveryEnv, "min", d)
		}
	}
	env := agentjobs.Env{
		Principal:  st.Auth.ScheduledPrincipal,
		Tile:       st.jobTileWhyNot,
		On:         st.settings.AgentJobs,
		XbinWhyNot: st.xbinWhyNot,
		Sessions:   st.Term,
		Notify: func(n agentjobs.Notice) { // the owner's inbox row (group agent-jobs/<job>) and push (D347)
			if st.Push != nil {
				st.Push.JobNotice(push.JobNote{User: n.User, Tile: n.Tile, Job: n.Job, JobName: n.JobName, Title: n.Title, Body: n.Body,
					Link: n.Link, Collapse: n.Collapse, Needs: n.Needs, Finished: n.Quiet})
			}
		},
		Done: func(user, tile, job, ref string, all bool) {
			if st.Push != nil {
				st.Push.JobDone(user, tile, job, ref, all)
			}
		},
		Told: func(user, tile, job string) (open, quiet []agentjobs.Told) {
			if st.Push == nil {
				return nil, nil
			}
			of := func(in []push.JobTold) (out []agentjobs.Told) {
				for _, x := range in {
					out = append(out, agentjobs.Told(x))
				}
				return out
			}
			o, q := st.Push.JobTold(user, tile, job)
			return of(o), of(q)
		},
		Changed: func(e agentjobs.Event) {
			if st.Hub != nil {
				st.Hub.Publish(events.Event{Type: "agent-jobs", Component: e.Tile, Data: e})
			}
		},
	}
	svc, err := agentjobs.New(agentjobs.Config{Root: st.WS, Env: env, MinEvery: min})
	if err != nil {
		slog.Error("scheduled jobs: unavailable", "err", err)
		return
	}
	st.jobs.Store(svc)
	srv.RegisterAPI("GET /agent/jobs", svc.APIList)
	srv.RegisterAPI("POST /agent/jobs", svc.APICreate)
	srv.RegisterAPI("GET /agent/jobs/{id}", svc.APIGet)
	srv.RegisterAPI("PATCH /agent/jobs/{id}", svc.APIUpdate)
	srv.RegisterAPI("DELETE /agent/jobs/{id}", svc.APIRemove)
	srv.RegisterAPI("POST /agent/jobs/{id}/on", svc.APIOn)
	srv.RegisterAPI("POST /agent/jobs/{id}/off", svc.APIOff)
	srv.RegisterAPI("POST /agent/jobs/{id}/run", svc.APIRun)
}

// jobTools adds the door's schedule tools to r: each one of the job routes
// served in-process as the session's principal (server.ServeAPIAs), so a
// tool is judged as the same `bx agent jobs` from that session. The
// service and the server are read at each call: boot makes them after the
// terminal manager that holds r.
func (st *State) jobTools(r *agenttools.Registry) {
	agentjobs.Register(r, st.jobs.Load, func(w http.ResponseWriter, req *http.Request, p auth.Principal) {
		if st.Server == nil {
			server.WriteError(w, http.StatusServiceUnavailable, "xbind is still starting")
			return
		}
		st.Server.ServeAPIAs(w, req, p)
	})
}

// stepAgentJobs starts the scheduler: its first pass runs, once each and
// spread a little, what fell due while xbind was down. It is the last step:
// that pass may open a tile agent session (the terminals, the server, the
// push plane and the LLM connector must be there).
func (st *State) stepAgentJobs() error {
	if svc := st.jobs.Load(); svc != nil {
		svc.Start()
	}
	return nil
}

// stopAgentJobs ends the scheduler at shutdown (runs under way end with
// their sessions; the next start says how each ended).
func (st *State) stopAgentJobs() {
	if svc := st.jobs.Load(); svc != nil {
		svc.Close()
	}
}

// jobTileWhyNot is why a run may not start on tile now ("" it may).
func (st *State) jobTileWhyNot(tile string) string {
	c, ok := st.Reg.Component(tile)
	switch {
	case !ok || c == nil:
		return "the tile " + tile + " no longer exists"
	case c.IsTemplate():
		return tile + " is a template: it runs no agent"
	case c.Sealed:
		return tile + " is a sealed component: it runs no tile agent"
	}
	if s := st.Reg.LifecycleState(tile); s != registry.StateEnabled {
		return "the tile " + tile + " is " + s
	}
	return ""
}

// xbinWhyNot is why xbin Agent can't serve p on tile now ("" it can): the
// tile's orgs' coding-agent rules, then whether it can run for the person
// there at all (term.Manager.ConnectorOnlyWhyNot: no model connected, the
// connector switched off for coding agents, no model the person may use,
// its program missing) — one sentence, the skip's reason.
func (st *State) xbinWhyNot(p auth.Principal, tile string) string {
	prov, ok := agent.Lookup(agentjobs.Provider)
	if !ok {
		return "xbin Agent isn't offered by this xbind"
	}
	if err := st.Term.HarnessAllowed(p, tile, prov.ID); err != nil {
		return err.Error()
	}
	return st.Term.ConnectorOnlyWhyNot(p.UserID, tile, prov)
}
