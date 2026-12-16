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
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xbin-dev/xbin/internal/agenttools"
)

// toolRules joins the door's instructions while the tools are offered.
const toolRules = `Scheduled jobs (schedule_propose, schedule_list, schedule_remove): a job is a prompt xbind runs as a fresh session of xbin Agent on this tile on a schedule, for this session's person, with nobody watching. You can only PROPOSE one: it runs nothing until the person enables it themselves — they see your proposal in this conversation with an Enable button, and in the tile's Scheduled list. You cannot enable, edit or run a job, and must not look for a way to. Write the prompt so that a session with no memory of this conversation can do the work alone; each run's changes build and go live at the end of its turn like any turn's, so propose a deployment (for example dev) for work that must not touch what people use. Cadences: a 5-field cron expression read in the person's time zone ("0 9 * * 1-5"), or @every <duration>; runs are at least 15 minutes apart.`

// Register adds the tools to r. get is the service once it exists (boot
// registers the door's tools before the service is made).
func Register(r *agenttools.Registry, get func() *Service) {
	offered := func(ses agenttools.Session) bool {
		s := get()
		return s != nil && ses.Provider == Provider && ses.Job == "" && ses.Parent == "" && ses.Tile != "" && ses.API &&
			s.switchOn() && s.ownerOf(ses) != ""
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
			s := get()
			owner := s.ownerOf(ses)
			v, err := s.Create(owner, ses.Tile, Spec{Name: a.Name, Cadence: a.Cadence, Prompt: a.Prompt, Deployment: a.Deployment}, StateProposed, ByAgent, ses.ID)
			if err != nil {
				return agenttools.Errorf("the job wasn't proposed: %s", err.Error()), nil
			}
			text := fmt.Sprintf("Proposed the scheduled job %q (xbin-job:%s) on %s: %s, its prompt starting %q.\n"+
				"It runs NOTHING yet. %s must enable it themselves: they see it in this conversation with an Enable button, and in the tile's Scheduled list. "+
				"You cannot enable, edit or run it — tell them it waits for them.",
				v.Name, v.ID, v.Tile, v.Every, firstLine(v.Prompt), owner)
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
			s := get()
			list := s.List(s.ownerOf(ses), ses.Tile)
			if len(list) == 0 {
				return agenttools.Result{Text: "No scheduled jobs of this person's on " + ses.Tile + ".", Structured: map[string]any{"jobs": []any{}}}, nil
			}
			var b strings.Builder
			views := make([]map[string]any, 0, len(list))
			for _, v := range list {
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
			s := get()
			owner := s.ownerOf(ses)
			id := strings.TrimPrefix(strings.TrimSpace(a.ID), "xbin-job:")
			v, err := s.Get(owner, id)
			if err == nil && v.Tile != ses.Tile {
				err = ErrNotFound
			}
			if err == nil {
				err = s.Remove(owner, id)
			}
			if err != nil {
				return agenttools.Errorf("%s", err.Error()), nil
			}
			return agenttools.Result{Text: fmt.Sprintf("Removed the scheduled job %q (%s).", v.Name, v.ID)}, nil
		},
	})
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
