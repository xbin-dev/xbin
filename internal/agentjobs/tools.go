package agentjobs

// tools.go — the door's tools for scheduled jobs (D343, D346;
// docs/agent-tools.md): an agent PROPOSES a job on its session's tile for
// its session's person, lists that person's jobs there, and removes one.
// It never enables one: a proposal runs nothing until its person enables
// it, in their own session (api.go). Offered to sessions of xbin Agent
// that are neither a scheduled run themselves nor a sub-agent, while the
// workspace's switch is on — judged exactly as `bx agent jobs` from that
// session's terminal would be (a terminal's token: list, propose, remove on
// its own tile), nothing wider.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

// toolRules joins the door's instructions while the tools are offered: two
// sentences (the instructions are shared by every tool).
const toolRules = `Scheduled jobs: with schedule_propose you can only propose one — a prompt a fresh xbin Agent session runs on this tile on a cadence (5-field cron or @every, at least 15 minutes apart, the prompt standing alone; name a deployment such as dev for work that must not touch what people use). The person enables it themselves in their own session; you cannot enable, edit or run a job.`

// Serve serves one request of xbind's own API as p, exactly as the API
// serves a credential that authenticated as p (server.ServeAPIAs).
type Serve func(w http.ResponseWriter, r *http.Request, p auth.Principal)

// doorKey marks a request a door's tool makes: the session it comes from
// (a context value, which no HTTP client can set).
type doorKey struct{}

// doorSession is the agent session a door's tool made r for ("" none).
func doorSession(r *http.Request) string { s, _ := r.Context().Value(doorKey{}).(string); return s }

// Register adds the tools to r. get is the service once it exists (boot
// registers the door's tools before the service is made); serve is the
// server's ServeAPIAs: each tool is one of the job routes, served as the
// session's terminal principal — judged exactly as `bx agent jobs` from
// that session's terminal (a terminal's token lists, proposes and removes
// on its own tile, and nothing else), with no second copy of the rules.
func Register(r *agenttools.Registry, get func() *Service, serve Serve) {
	offered := func(ses agenttools.Session) bool {
		s := get()
		return s != nil && serve != nil && ses.Provider == Provider && ses.Job == "" && ses.Parent == "" && ses.Tile != "" && ses.API &&
			s.switchOn() && s.ownerOf(ses) != ""
	}
	// call serves method path as the session's principal; ok false: the
	// route's refusal, as the tool's error
	call := func(ctx context.Context, ses agenttools.Session, method, path string, body any, out any) error {
		p, ok := ses.Who()
		if !ok {
			return fmt.Errorf("this session's token no longer authenticates: nothing was done")
		}
		var rd io.Reader = http.NoBody
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(context.WithValue(ctx, doorKey{}, ses.ID), method, "http://xbin/api/xbin"+path, rd)
		if err != nil {
			return err
		}
		req.RemoteAddr = "192.0.2.0:0" // nobody's address: nothing keyed on a client's applies
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		w := &answer{header: http.Header{}}
		serve(w, req, p)
		if w.status == 0 {
			w.status = http.StatusOK
		}
		if w.status >= 300 {
			var e struct{ Error string }
			if json.Unmarshal(w.buf.Bytes(), &e) != nil || e.Error == "" {
				e.Error = http.StatusText(w.status)
			}
			return fmt.Errorf("%s", e.Error)
		}
		if out != nil {
			return json.Unmarshal(w.buf.Bytes(), out)
		}
		return nil
	}
	r.MustRegister(agenttools.Tool{
		Name: "schedule_propose", Title: "Propose a scheduled job",
		Description: "Propose a scheduled job on this tile for this session's person: a prompt xbind runs as a new xbin Agent session on a cadence, with nobody watching. " +
			"It is stored as a proposal and runs nothing: the person must enable it themselves (they see it here with Enable); you cannot. " +
			"Arguments: name (short), cadence (5-field cron \"0 9 * * *\" or \"@every 6h\"; at least 15 minutes apart), prompt (everything a fresh session needs to do the work alone), deployment (optional: the tile's deployment a run works on, e.g. dev, so it never touches what people use).",
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name","cadence","prompt"],"properties":{` +
			`"name":{"type":"string","maxLength":80,"description":"a short name the person recognises"},` +
			`"cadence":{"type":"string","description":"5-field cron (minute hour day-of-month month day-of-week), e.g. \"0 9 * * 1-5\"; or @every <duration>, e.g. \"@every 6h\"; or @daily, @weekly…"},` +
			`"prompt":{"type":"string","description":"what each run is asked: complete on its own, the run remembers nothing of this conversation"},` +
			`"deployment":{"type":"string","description":"optional: the deployment of this tile each run's session is bound to (bx deployment ls lists them)"}}}`),
		Rules:   toolRules,
		Offered: offered,
		Handle: func(ctx context.Context, ses agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
			var a struct {
				Name, Cadence, Prompt, Deployment string
			}
			if err := agenttools.DecodeArgs(args, &a); err != nil {
				return agenttools.Result{}, err
			}
			body := map[string]any{"tile": ses.Tile, "name": a.Name, "cadence": a.Cadence, "prompt": a.Prompt}
			if a.Deployment != "" {
				body["deployment"] = a.Deployment
			}
			var v View
			if err := call(ctx, ses, http.MethodPost, "/agent/jobs", body, &v); err != nil {
				return agenttools.Errorf("the job wasn't proposed: %s", err.Error()), nil
			}
			text := fmt.Sprintf("Proposed the scheduled job %q (xbin-job:%s) on %s: %s, its prompt starting %q.\n"+
				"It runs NOTHING yet. %s must enable it themselves: they see it in this conversation with an Enable button, and in the tile's Scheduled list. "+
				"You cannot enable, edit or run it — tell them it waits for them.",
				v.Name, v.ID, v.Tile, v.Every, firstLine(v.Prompt), v.Owner)
			return agenttools.Result{Text: text, Structured: map[string]any{"job": toolView(v)}}, nil
		},
	})
	r.MustRegister(agenttools.Tool{
		Name: "schedule_list", Title: "List scheduled jobs",
		Description: "This session's person's scheduled jobs on this tile: each with its id, state (proposed, on, off), cadence, next run and last outcome.",
		Schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
		Offered:     offered,
		Handle: func(ctx context.Context, ses agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
			var a struct{}
			if err := agenttools.DecodeArgs(args, &a); err != nil {
				return agenttools.Result{}, err
			}
			var out struct{ Jobs []View }
			if err := call(ctx, ses, http.MethodGet, "/agent/jobs?tile="+url.QueryEscape(ses.Tile), nil, &out); err != nil {
				return agenttools.Errorf("%s", err.Error()), nil
			}
			if len(out.Jobs) == 0 {
				return agenttools.Result{Text: "No scheduled jobs of this person's on " + ses.Tile + ".", Structured: map[string]any{"jobs": []any{}}}, nil
			}
			var b strings.Builder
			views := make([]map[string]any, 0, len(out.Jobs))
			for _, v := range out.Jobs {
				fmt.Fprintf(&b, "%s  %-8s  %s — %s", v.ID, v.State, v.Name, v.Every)
				if v.Next != "" {
					fmt.Fprintf(&b, ", next %s", v.Next)
				}
				if v.Running != nil {
					fmt.Fprintf(&b, ", a run is %s", v.Running.Outcome)
				} else if len(v.Runs) > 0 {
					fmt.Fprintf(&b, ", last %s at %s", v.Runs[0].Outcome, v.Runs[0].Start.Format("2006-01-02 15:04 UTC"))
				}
				b.WriteString("\n")
				views = append(views, toolView(v))
			}
			return agenttools.Result{Text: b.String(), Structured: map[string]any{"jobs": views}}, nil
		},
	})
	r.MustRegister(agenttools.Tool{
		Name: "schedule_remove", Title: "Remove a scheduled job",
		Description: "Remove one of this session's person's scheduled jobs on this tile — a proposal, or a job that is on or off — by its id (schedule_list names them).",
		Schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["id"],"properties":{"id":{"type":"string","description":"the job's id"}}}`),
		Offered:     offered,
		Handle: func(ctx context.Context, ses agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
			var a struct{ ID string }
			if err := agenttools.DecodeArgs(args, &a); err != nil {
				return agenttools.Result{}, err
			}
			id := strings.TrimPrefix(strings.TrimSpace(a.ID), "xbin-job:")
			if !idRE.MatchString(id) {
				return agenttools.Errorf("%q is no job's id (schedule_list names them)", clip(a.ID, 40)), nil
			}
			var v View
			if err := call(ctx, ses, http.MethodGet, "/agent/jobs/"+id, nil, &v); err != nil {
				return agenttools.Errorf("%s", err.Error()), nil
			}
			if err := call(ctx, ses, http.MethodDelete, "/agent/jobs/"+id, nil, nil); err != nil {
				return agenttools.Errorf("%s", err.Error()), nil
			}
			return agenttools.Result{Text: fmt.Sprintf("Removed the scheduled job %q (%s).", v.Name, v.ID)}, nil
		},
	})
}

// answer is a ResponseWriter that keeps a route's answer (a job's view, a
// short list: small).
type answer struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func (w *answer) Header() http.Header { return w.header }
func (w *answer) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}
func (w *answer) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.buf.Len()+len(b) > maxFile {
		return 0, fmt.Errorf("the answer is too large")
	}
	return w.buf.Write(b)
}

// ownerOf is the person a session's jobs are: the person its terminal
// token — what its `bx` authenticates as — is attributed to, resolved now;
// "" for a session without one (no tile API: the door gives it no tools
// that act on the tile), the root token's (it has no person to enable a
// job), and an account that is gone or disabled.
func (s *Service) ownerOf(ses agenttools.Session) string {
	p, ok := ses.Who()
	if !ok || p.UserID == "" || p.Via != "terminal" || p.Component != ses.Tile {
		return ""
	}
	if _, ok := s.env.Principal(p.UserID); !ok {
		return ""
	}
	return p.UserID
}

// toolView is a job as a tool's structured answer: what an agent needs.
func toolView(v View) map[string]any {
	m := map[string]any{"id": v.ID, "tile": v.Tile, "name": v.Name, "cadence": v.Cadence, "every": v.Every, "state": v.State,
		"prompt": firstLines(v.Prompt, 3)}
	if v.Next != "" {
		m["next"] = v.Next
	}
	if v.Deployment != "" {
		m["deployment"] = v.Deployment
	}
	if len(v.Runs) > 0 {
		m["last"] = map[string]any{"outcome": v.Runs[0].Outcome, "at": v.Runs[0].Start, "reason": v.Runs[0].Reason}
	}
	return m
}
