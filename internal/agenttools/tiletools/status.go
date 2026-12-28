package tiletools

// status.go — tile_status: the tile's backend, where saves go, its
// deployments and which one this session calls — what `bx status`, `bx
// live-reload` and `bx deployment ls` tell a terminal, in one answer.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

const statusSchema = `{"type":"object","properties":{` +
	`"deployment":{"type":"string","description":"The deployment whose backend to report (default: the one this session calls)."}` +
	`},"additionalProperties":false}`

func (t *tools) statusTool() agenttools.Tool {
	return agenttools.Tool{
		Name:  "tile_status",
		Title: "Tile status",
		Description: "The state of this session's tile: its backend (running, building, failed with the error), where saves go right now " +
			"(which deployment live reload rebuilds, or that it is paused), each deployment's code, state and URL, and which deployment this " +
			"session's calls reach. Call it before testing or debugging, and when a change seems not to have taken effect. " +
			"For a backend's output use tile_logs.",
		Schema: json.RawMessage(statusSchema),
		Rules: "Where saves go: on a tile without deployments, saves reach what people use. tile_status says where saves go now and what " +
			"each deployment runs; check it before deciding a fix didn't work. A backend's output is tile_logs.",
		Several: &agenttools.Words{Description: severalStatusDescription, Schema: withTile(statusSchema, tileOrLines), Rules: severalStatusRules},
		Offered: func(s agenttools.Session) bool { return s.Tile != "" },
		Handle:  t.several("tile_status", t.status, t.statusSeveral),
	}
}

// tileStatus is the answer of GET /tile-status, what tile_status reads.
type tileStatus struct {
	Component  string `json:"component"`
	Partition  string `json:"partition"`
	Deployment string `json:"deployment"`
	Backend    *struct {
		State     string `json:"state"`
		Gen       int    `json:"gen"`
		Restarts  int    `json:"restarts"`
		UptimeSec int64  `json:"uptimeSec"`
		Error     string `json:"error"`
		Retry     *struct {
			Attempt int   `json:"attempt"`
			Of      int   `json:"of"`
			InSec   int64 `json:"inSec"`
		} `json:"retry"`
	} `json:"backend"`
	// NotifyHint is how the tile's last notification could be better.
	NotifyHint string `json:"notifyHint"`
}

// statusFacts is tile_status's structured content.
type statusFacts struct {
	Tile    string       `json:"tile"`
	Backend backendFacts `json:"backend"`
	Saves   savesFacts   `json:"saves"`
	// Session is the deployment this session's calls reach ("" with no
	// tile API).
	Session          string     `json:"sessionDeployment,omitempty"`
	Record           bool       `json:"hasDeployments"`
	Primary          string     `json:"primary"`
	ProtectedPrimary bool       `json:"protectedPrimary,omitempty"`
	Imported         string     `json:"imported,omitempty"`
	Partition        string     `json:"partition,omitempty"`
	Deployments      []depFacts `json:"deployments,omitempty"`
	TileAPI          bool       `json:"tileAPI"`
	// Hold is the tile's hold while an agent works (D344): held, the files
	// saved meanwhile, the sessions working, a build now running.
	Hold *turnhold.Status `json:"hold,omitempty"`
	// NotifyHint is how a notification the tile sent could be better (D438).
	NotifyHint string `json:"notifyHint,omitempty"`
}

type backendFacts struct {
	Deployment string `json:"deployment"`
	State      string `json:"state"` // static | idle | building | healthy | failed | crash-looping | stopped
	Gen        int    `json:"gen,omitempty"`
	Error      string `json:"error,omitempty"`
	UptimeSec  int64  `json:"uptimeSec,omitempty"`
	Restarts   int    `json:"restarts,omitempty"`
}

type savesFacts struct {
	// Reach is the deployment saves rebuild ("" while paused).
	Reach    string `json:"reach"`
	Paused   bool   `json:"paused"`
	PausedBy string `json:"pausedBy,omitempty"`
	PausedAt string `json:"pausedAt,omitempty"`
	Changed  int    `json:"changedSincePause,omitempty"`
}

type depFacts struct {
	Name       string    `json:"name"`
	Primary    bool      `json:"primary,omitempty"`
	Code       string    `json:"code"` // "work-tree" or a checkpoint id
	Branch     string    `json:"branch,omitempty"`
	State      string    `json:"state"`
	Gen        int       `json:"gen,omitempty"`
	Error      string    `json:"error,omitempty"`
	URL        string    `json:"url"`
	API        string    `json:"api,omitempty"`
	Deploying  *depEntry `json:"deploying,omitempty"`
	LastDeploy *depEntry `json:"lastDeploy,omitempty"`
}

func (t *tools) status(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
	var a struct {
		Deployment string `json:"deployment"`
	}
	if err := agenttools.DecodeArgs(args, &a); err != nil {
		return agenttools.Result{}, err
	}
	a.Deployment = strings.TrimSpace(a.Deployment)
	if !s.API {
		return t.bareStatus(s), nil
	}
	p, refused := who(s)
	if refused != nil {
		return *refused, nil
	}
	st, err := t.state(ctx, p, s.Tile)
	if err != nil {
		return agenttools.Errorf("%s", refusalText(asAPI(err))), nil
	}
	target := s.Deployment
	if target == "" {
		target = st.primary()
	}
	dep := a.Deployment
	if dep != "" && st.View != "reader" && st.row(dep) == nil {
		return agenttools.Errorf("%s", noDeployment(st, dep)), nil
	}
	q := url.Values{"component": {s.Tile}}
	if dep != "" {
		q.Set("deployment", dep)
	}
	r := t.get(ctx, p, "/api/xbin/tile-status", q, maxBody)
	if !r.ok() {
		return agenttools.Errorf("%s", refusalText(r.err())), nil
	}
	var ts tileStatus
	_ = json.Unmarshal(r.body, &ts)
	if dep == "" {
		dep = firstNonEmpty(ts.Deployment, target)
	}
	var hold *turnhold.Status
	if h, ok := t.hold(ctx, p, s); ok {
		hold = &h
	}
	return t.statusAnswer(s, st, &ts, dep, target, hold), nil
}

// statusAnswer words the state for a model: the reported backend first,
// then where saves go and where this session's calls go, the deployments,
// what is deploying, and what to do next.
func (t *tools) statusAnswer(s agenttools.Session, st *depState, ts *tileStatus, dep, target string, hold *turnhold.Status) agenttools.Result {
	p := st.primary()
	f := statusFacts{Tile: st.Tile, Record: st.Record, Primary: p, ProtectedPrimary: st.ProtectedPrimary, Session: target,
		TileAPI: true, Partition: ts.Partition, Hold: hold, NotifyHint: ts.NotifyHint}
	var b strings.Builder
	role := ""
	if dep == p {
		role = " (the primary)"
	}
	f.Backend = backendFacts{Deployment: dep, State: "stopped"}
	row := st.row(dep)
	switch be := ts.Backend; {
	case be != nil:
		f.Backend = backendFacts{Deployment: dep, State: be.State, Gen: be.Gen, Error: be.Error, UptimeSec: be.UptimeSec, Restarts: be.Restarts}
		fmt.Fprintf(&b, "%s, %s%s: backend %s", st.Tile, dep, role, be.State)
		if be.Gen > 0 {
			fmt.Fprintf(&b, ", gen %d", be.Gen)
		}
		if be.UptimeSec > 0 && be.State == "healthy" {
			fmt.Fprintf(&b, ", up %s", words(time.Duration(be.UptimeSec)*time.Second))
		}
		if be.Restarts > 0 {
			fmt.Fprintf(&b, ", %d restart(s)", be.Restarts)
		}
		if rt := be.Retry; rt != nil {
			fmt.Fprintf(&b, ", retrying in %s (attempt %d of %d)", words(time.Duration(rt.InSec)*time.Second), rt.Attempt, rt.Of)
		}
		b.WriteString(".\n")
		if be.Error != "" {
			fmt.Fprintf(&b, "Error: %s\n", clip(oneLine(be.Error), 800))
		}
	case row != nil && row.API == "":
		f.Backend.State = "static"
		fmt.Fprintf(&b, "%s, %s%s: a static tile (no backend); a save reloads its pages.\n", st.Tile, dep, role)
	default:
		fmt.Fprintf(&b, "%s, %s%s: no backend running (it starts on its first request, or after a save).\n", st.Tile, dep, role)
	}
	b.WriteString(t.savesLine(st) + "\n")
	if hold != nil {
		if l := holdLine(*hold); l != "" {
			b.WriteString(l + "\n")
		}
	}
	f.Saves = savesFacts{Reach: st.LiveReload, Paused: st.Record && st.LiveReload == ""}
	if !st.Record {
		f.Saves.Reach = p
	}
	if since := st.LiveReloadSince; since != nil && f.Saves.Paused {
		f.Saves.PausedBy, f.Saves.PausedAt = short(since.By), since.At
	}
	if wt := st.WorkTree; wt != nil && f.Saves.Paused {
		f.Saves.Changed = wt.Changed
	}
	calls := fmt.Sprintf("This session's calls, and tile_logs by default, reach %s", target)
	if target == p {
		calls += " (the primary)"
	}
	if st.Record && target != st.LiveReload {
		calls += ", which is not where saves go: a fix may not be running where you look"
	}
	b.WriteString(calls + ".\n")
	if ts.Partition != "" {
		fmt.Fprintf(&b, "This session acts in the partition %s: the backend and log above are that partition's.\n", ts.Partition)
	}
	if st.Import != nil {
		f.Imported = st.Import.Spec
		fmt.Fprintf(&b, "%s is imported: main runs %s, and nobody deploys other code onto it; change it on an editable deployment and ship through the repository.\n", st.Tile, st.Import.Spec)
	}
	if st.View == "reader" {
		b.WriteString("This session's person no longer writes this tile: only the primary's facts are shown.\n")
	}
	if st.Record && st.View != "reader" {
		b.WriteString("\n" + t.depTable(st, target, &f))
	}
	for _, d := range st.Deployments {
		if e := d.Status.Deploying; e != nil {
			fmt.Fprintf(&b, "Deploying onto %s: %s.\n", d.Name, entryLine(e))
		}
		if n := len(d.Status.Queued); n > 0 {
			fmt.Fprintf(&b, "Waiting behind it on %s: %d more.\n", d.Name, n)
		}
	}
	if ts.NotifyHint != "" {
		fmt.Fprintf(&b, "A notification this tile sent could be better: %s\n", clip(oneLine(ts.NotifyHint), 600))
	}
	if next := t.statusNext(st, &f, dep, target); next != "" {
		b.WriteString("\n" + next)
	}
	return result(b.String(), f)
}

// depTable is the deployments, one row each, with what failed beneath.
func (t *tools) depTable(st *depState, target string, f *statusFacts) string {
	rows := [][]string{{"NAME", "ROLE", "CODE", "BACKEND", "URL", ""}}
	var notes []string
	for _, d := range st.Deployments {
		role := ""
		if d.Primary {
			role = "primary"
			if st.ProtectedPrimary {
				role = "primary, protected"
			}
		}
		code := "pinned " + d.runs()
		if d.LiveReload {
			code = "follows the work tree"
		}
		if d.Branch != "" {
			code += ", branch " + d.Branch
		}
		state := d.Status.State
		if d.Status.Gen > 0 {
			state += fmt.Sprintf(" g%d", d.Status.Gen)
		}
		var marks []string
		if st.LiveReload == d.Name {
			marks = append(marks, "saves go here")
		}
		if target == d.Name {
			marks = append(marks, "this session")
		}
		mark := ""
		if len(marks) > 0 {
			mark = "<- " + strings.Join(marks, ", ")
		}
		rows = append(rows, []string{d.Name, firstNonEmpty(role, "-"), code, state, d.URL, mark})
		if d.Status.Error != "" {
			notes = append(notes, fmt.Sprintf("  %s: %s", d.Name, clip(oneLine(d.Status.Error), 300)))
		}
		if l := d.LastDeploy; l != nil && l.Result == "failed" {
			notes = append(notes, fmt.Sprintf("  %s: its last deploy (%d) failed%s", d.Name, l.ID, errTail(l.Error)))
		}
		df := depFacts{Name: d.Name, Primary: d.Primary, Code: "work-tree", Branch: d.Branch, State: d.Status.State, Gen: d.Status.Gen,
			Error: d.Status.Error, URL: d.URL, API: d.API, Deploying: d.Status.Deploying, LastDeploy: d.LastDeploy}
		if !d.LiveReload {
			df.Code = d.runs()
		}
		f.Deployments = append(f.Deployments, df)
	}
	out := table(rows)
	if len(notes) > 0 {
		out += strings.Join(notes, "\n") + "\n"
	}
	return out
}

// statusNext is the next steps where a mistake is likely.
func (t *tools) statusNext(st *depState, f *statusFacts, dep, target string) string {
	var next []string
	logs := "tile_logs"
	if dep != target {
		logs += " deployment=" + dep
	}
	switch f.Backend.State {
	case "failed", "crash-looping":
		next = append(next, "Why the backend failed: "+logs+" (its last lines).")
	}
	others := len(st.Deployments) > 1
	add := st.Allowed["deployments"]
	switch {
	case !others && add.OK:
		next = append(next, "To try a change without touching what people use: tile_deployment action=add name=dev attach=true (saves then reach dev only, at its own URL).")
	case !others && add.Why != "" && !st.Record:
		next = append(next, "This tile can't have other deployments here: "+add.Why+".")
	case st.Record && st.LiveReload != "" && st.LiveReload != st.primary():
		next = append(next, fmt.Sprintf("When the person asks to ship it: tile_deploy action=promote from=%s to=%s person_asked=true.", st.LiveReload, st.primary()))
	}
	if len(next) == 0 {
		return ""
	}
	return "Next: " + strings.Join(next, "\n      ") + "\n"
}

// bareStatus is a code-only session's tile_status: where saves go and how
// the backend they reach fares, nothing more.
func (t *tools) bareStatus(s agenttools.Session) agenttools.Result {
	f := statusFacts{Tile: s.Tile}
	if t.d.Bare == nil {
		return result(noAPIText, f)
	}
	bare, err := t.d.Bare(s.Person, s.Tile)
	if err != nil {
		return agenttools.Errorf("%s", err.Error())
	}
	f.Record, f.Primary = bare.Record, bare.Primary
	f.Saves = savesFacts{Reach: bare.LiveReload, Paused: bare.LiveReload == ""}
	f.Backend = backendFacts{Deployment: bare.Deployment, State: bare.State, Gen: bare.Gen, Error: bare.Error}
	f.Hold = bare.Hold
	var b strings.Builder
	switch {
	case !bare.Backend:
		fmt.Fprintf(&b, "%s: a static tile (no backend); a save reloads its pages.\n", s.Tile)
	default:
		fmt.Fprintf(&b, "%s, %s: backend %s", s.Tile, bare.Deployment, bare.State)
		if bare.Gen > 0 {
			fmt.Fprintf(&b, ", gen %d", bare.Gen)
		}
		b.WriteString(".\n")
		if bare.Error != "" {
			fmt.Fprintf(&b, "Error: %s\n", clip(oneLine(bare.Error), 800))
		}
	}
	switch {
	case !bare.Record:
		fmt.Fprintf(&b, "Saves reach everyone: %s has no deployments, so every save rebuilds and reloads what people use.\n", s.Tile)
	case bare.LiveReload == "":
		b.WriteString("Saves reach nothing: live reload is paused.\n")
	case bare.LiveReload == bare.Primary:
		fmt.Fprintf(&b, "Saves reach %s, the primary: every save reaches everyone using %s.\n", bare.Primary, s.Tile)
	default:
		fmt.Fprintf(&b, "Saves reach %s only (live reload follows it); %s is the primary.\n", bare.LiveReload, bare.Primary)
	}
	if bare.Hold != nil {
		if l := holdLine(*bare.Hold); l != "" {
			b.WriteString(l + "\n")
		}
	}
	b.WriteString("This session has no tile API: it can't read logs or manage deployments (a session opened with the tile API can); tile_build builds the tile now.")
	return result(b.String(), f)
}

// entryLine is a deploy attempt in a few words: "deploy 14 of c:3f2a1c9,
// running (build), by ana 20s ago".
func entryLine(e *depEntry) string {
	s := fmt.Sprintf("%s %d", howWord(e.How), e.ID)
	if e.From != "" {
		s += " from " + e.From
	}
	if e.Checkpoint != "" {
		s += " of " + e.Checkpoint
	}
	s += ", " + e.Result
	if e.Phase != "" && e.running() {
		s += " (" + e.Phase + ")"
	}
	if e.By != "" {
		s += ", by " + short(e.By)
		if e.Agent {
			s += " (agent)"
		}
	}
	return s
}

// howWord names a deploy log entry's kind in a sentence.
func howWord(how string) string {
	switch how {
	case "reload-now":
		return "reload now"
	case "":
		return "deploy"
	}
	return how
}

func errTail(e string) string {
	if e == "" {
		return ""
	}
	return ": " + clip(oneLine(e), 200)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// asAPI is err as an apiError.
func asAPI(err error) *apiError {
	if e, ok := err.(*apiError); ok {
		return e
	}
	return &apiError{Status: 500, Msg: err.Error()}
}
