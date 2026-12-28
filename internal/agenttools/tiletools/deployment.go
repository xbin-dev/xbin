package tiletools

// deployment.go — tile_deployment: what `bx deployment …` offers a
// terminal session — add, remove, branch, reset, run-now, log and diff —
// through the same routes. The acts that are a tile manager's in their own
// session (seed, copying secrets, the primary, protection, limits, edges,
// deliveries, alwaysOn) are refused to every terminal and agent session by
// the plane, so they are not offered here; the description says where they
// are done.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

const deploymentSchema = `{"type":"object","properties":{` +
	`"action":{"type":"string","enum":["add","remove","branch","reset","run_now","log","diff"],"description":"add: a new deployment (its own URL, empty data); ` +
	`remove: delete one with its data; branch: the git branch it requires (or clear); reset: empty its data; run_now: run one of its cron jobs once; ` +
	`log: its deploy log (or one attempt: id); diff: the code between two deployments, checkpoints or the work tree."},` +
	`"name":{"type":"string","description":"The deployment acted on (add, remove, branch, reset, run_now; log: one deployment's entries, default all)."},` +
	`"from":{"type":"string","description":"add: its code — work-tree (default), primary, or a checkpoint c:<id>. diff: one side — a deployment's name, c:<id>, or work-tree (default: the primary)."},` +
	`"to":{"type":"string","description":"diff: the other side (default: work-tree)."},` +
	`"attach":{"type":"boolean","description":"add: live reload follows the new deployment, so later saves reach it and nothing else."},` +
	`"branch":{"type":"string","description":"add, branch: the existing git branch it requires (the work tree feeds it only while on that branch)."},` +
	`"new_branch":{"type":"string","description":"add: create this branch at HEAD, check it out (no file changes) and require it."},` +
	`"clear":{"type":"boolean","description":"branch: take the required branch off."},` +
	`"other_branch":{"type":"boolean","description":"add from the work tree onto a branch it does not require: take the work tree's branch this time. Only when the person asked."},` +
	`"vault":{"type":"boolean","description":"reset: also empty its secrets (each a name only again)."},` +
	`"job":{"type":"string","description":"run_now: the cron job's name."},` +
	`"id":{"type":"integer","minimum":1,"description":"log: one deploy attempt, with its error."},` +
	`"limit":{"type":"integer","minimum":1,"maximum":200,"description":"log: how many entries, newest first (default 20)."},` +
	`"path":{"type":"string","description":"diff: one file of the tile."},` +
	`"patch":{"type":"boolean","description":"diff: the patch itself (default: the files changed, with line counts)."},` +
	personAskedSchema + `,` +
	`"dry_run":{"type":"boolean","description":"add, remove, branch, reset, run_now: say what would change, and change nothing."},` +
	waitSchema + `},"required":["action"],"additionalProperties":false}`

func (t *tools) deploymentTool() agenttools.Tool {
	return agenttools.Tool{
		Name:  "tile_deployment",
		Title: "Tile deployments",
		Description: "Manage this tile's deployments — named runtimes of one tile, each with its own URL (/c/<tile>+<name>/), data, secrets, " +
			"backend and log. add one (dev: try changes without touching what people use), remove one, set the branch it requires, reset its " +
			"data, run one of its cron jobs now, read its deploy log, or diff the code two deployments run. Removing or resetting deletes data: " +
			"only when the person asked (person_asked). Moving code onto a deployment is tile_deploy. Seeding data, copying secrets, protecting " +
			"or reassigning the primary are a tile manager's acts in their own session, not available here.",
		Schema:  json.RawMessage(deploymentSchema),
		Several: &agenttools.Words{Schema: withTile(deploymentSchema, tileOrFirst)},
		Offered: withAPI,
		Handle:  t.several("tile_deployment", t.deployment, nil),
	}
}

type deploymentArgs struct {
	Action      string `json:"action"`
	Name        string `json:"name,omitempty"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
	Attach      bool   `json:"attach,omitempty"`
	Branch      string `json:"branch,omitempty"`
	NewBranch   string `json:"new_branch,omitempty"`
	Clear       bool   `json:"clear,omitempty"`
	OtherBranch bool   `json:"other_branch,omitempty"`
	Vault       bool   `json:"vault,omitempty"`
	Job         string `json:"job,omitempty"`
	ID          int64  `json:"id,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Path        string `json:"path,omitempty"`
	Patch       bool   `json:"patch,omitempty"`
	PersonAsked bool   `json:"person_asked,omitempty"`
	DryRun      bool   `json:"dry_run,omitempty"`
	WaitSeconds *int   `json:"wait_seconds,omitempty"`
}

// deploymentFacts is tile_deployment's structured content.
type deploymentFacts struct {
	Tile    string     `json:"tile"`
	Action  string     `json:"action"`
	Name    string     `json:"name,omitempty"`
	Result  string     `json:"result"` // ok | failed | refused | not-confirmed | dry-run | running
	URL     string     `json:"url,omitempty"`
	Deploy  *depEntry  `json:"deploy,omitempty"`
	Entries []depEntry `json:"entries,omitempty"`
	More    bool       `json:"more,omitempty"`
	Impact  *impact    `json:"impact,omitempty"`
	Diff    *diffFacts `json:"diff,omitempty"`
	Status  int        `json:"jobStatus,omitempty"`
}

type diffFacts struct {
	From      string     `json:"from"`
	To        string     `json:"to"`
	Files     []diffFile `json:"files,omitempty"`
	Truncated bool       `json:"truncated,omitempty"`
}

type diffFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
}

// deploymentTakes is the arguments each action takes beyond action (and
// wait_seconds, which every action takes).
var deploymentTakes = map[string]map[string]bool{
	"add":     {"name": true, "from": true, "attach": true, "branch": true, "new_branch": true, "other_branch": true, "person_asked": true, "dry_run": true},
	"remove":  {"name": true, "person_asked": true, "dry_run": true},
	"branch":  {"name": true, "branch": true, "clear": true, "person_asked": true, "dry_run": true},
	"reset":   {"name": true, "vault": true, "person_asked": true, "dry_run": true},
	"run_now": {"name": true, "job": true, "person_asked": true, "dry_run": true},
	"log":     {"name": true, "id": true, "limit": true},
	"diff":    {"from": true, "to": true, "path": true, "patch": true},
}

func (a deploymentArgs) check() error {
	takes, ok := deploymentTakes[a.Action]
	if !ok {
		return argErr("action is add, remove, branch, reset, run_now, log or diff")
	}
	var m map[string]any
	raw, _ := json.Marshal(a)
	_ = json.Unmarshal(raw, &m)
	for k := range m {
		if k != "action" && k != "wait_seconds" && !takes[k] {
			return argErr("%s doesn't take %s", a.Action, k)
		}
	}
	needName := a.Action != "log" && a.Action != "diff"
	switch {
	case needName && a.Name == "":
		return argErr("%s names the deployment: name", a.Action)
	case a.Name != "" && !nameRE.MatchString(a.Name):
		return argErr("name %q: deployment names are lowercase letters, digits and -, start with a letter, at most 24 characters", a.Name)
	case a.Action == "add" && a.Name == "main":
		return argErr("main is every tile's first deployment: pick another name (dev, staging, …)")
	case a.Action == "add" && a.From != "" && a.From != "work-tree" && a.From != "primary" && !checkpointRE.MatchString(a.From):
		return argErr("from is work-tree, primary or a checkpoint c:<id>")
	case a.Action == "add" && a.Branch != "" && a.NewBranch != "":
		return argErr("branch assigns an existing branch and new_branch creates one: give one")
	case a.Action == "branch" && (a.Branch == "") == !a.Clear:
		return argErr("branch takes branch (the branch it requires) or clear=true")
	case a.Action == "run_now" && strings.TrimSpace(a.Job) == "":
		return argErr("run_now names the job")
	case a.Action == "log" && a.Limit > 200:
		return argErr("limit is 1 to 200")
	}
	if a.Action == "diff" {
		for _, side := range []string{a.From, a.To} {
			if side != "" && side != "work-tree" && !checkpointRE.MatchString(side) && !nameRE.MatchString(side) {
				return argErr("%q: a diff side is a deployment's name, c:<id> or work-tree", side)
			}
		}
	}
	return nil
}

func (t *tools) deployment(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
	var a deploymentArgs
	if err := agenttools.DecodeArgs(args, &a); err != nil {
		return agenttools.Result{}, err
	}
	if err := a.check(); err != nil {
		return agenttools.Errorf("bad arguments for tile_deployment: %v", err), nil
	}
	budget, err := waitArg(a.WaitSeconds)
	if err != nil {
		return agenttools.Errorf("bad arguments for tile_deployment: %v", err), nil
	}
	p, refused := who(s)
	if refused != nil {
		return *refused, nil
	}
	switch a.Action {
	case "log":
		return t.depLog(ctx, p, s, a), nil
	case "diff":
		return t.depDiff(ctx, p, s, a), nil
	}
	if a.DryRun {
		return *t.depRun(ctx, p, s, a).res, nil
	}
	op := a
	op.WaitSeconds = nil
	what := map[string]string{"add": "adding the deployment " + a.Name, "remove": "removing " + a.Name, "branch": "setting " + a.Name + "'s branch",
		"reset": "resetting " + a.Name + "'s data", "run_now": "running " + a.Job + " on " + a.Name}[a.Action]
	return t.fly(ctx, p, "deployment|"+a.Action+"|"+flightOf(s)+"|"+a.Name, what+ofTile(s), canon(op), "tile_deployment "+tileArg(s, "")+a.line(), "is still running", budget,
		func(ctx context.Context) prep { return t.depRun(ctx, p, s, a) }), nil
}

// line is the call's arguments as a model writes them again.
func (a deploymentArgs) line() string {
	var m map[string]any
	raw, _ := json.Marshal(a)
	_ = json.Unmarshal(raw, &m)
	s := "action=" + a.Action
	for _, k := range []string{"name", "from", "attach", "branch", "new_branch", "clear", "other_branch", "vault", "job", "person_asked"} {
		if v, ok := m[k]; ok {
			s += fmt.Sprintf(" %s=%v", k, v)
		}
	}
	return s
}

// depRun is a changing action: the request (a dry run first, as bx sends
// it), the person's word where bx asks for it, and the deploy it queued.
func (t *tools) depRun(ctx context.Context, p auth.Principal, s agenttools.Session, a deploymentArgs) prep {
	f := deploymentFacts{Tile: s.Tile, Action: a.Action, Name: a.Name, Result: "refused"}
	route := map[string]string{"add": "add", "remove": "remove", "branch": "branch", "reset": "reset", "run_now": "run-now"}[a.Action]
	body := map[string]any{"tile": s.Tile, "deployment": a.Name}
	var confirm []string
	guard, why := false, ""
	switch a.Action {
	case "add":
		if a.From != "" {
			body["from"] = a.From
		}
		if a.Attach {
			body["attach"] = true
		}
		if a.Branch != "" {
			body["branch"] = a.Branch
		}
		if a.NewBranch != "" {
			body["newBranch"] = a.NewBranch
		}
	case "remove":
		confirm = append(confirm, "erase")
		guard, why = true, "removing "+a.Name+" deletes its data, secrets and logs, and can't be undone"
	case "branch":
		if a.Clear {
			body["branch"] = nil
		} else {
			body["branch"] = a.Branch
		}
	case "reset":
		confirm = append(confirm, "erase-data")
		guard, why = true, "resetting "+a.Name+" deletes everything in its data (kv, sqlite, files, blobs)"
		if a.Vault {
			body["vault"] = true
			why += " and its secrets"
		}
	case "run_now":
		body["job"] = a.Job
	}
	if a.OtherBranch {
		confirm = append(confirm, "other-branch")
	}
	if len(confirm) > 0 {
		body["confirm"] = strings.Join(confirm, ",") // judged as for real; a dry run changes nothing
	}
	dry := map[string]any{"dryRun": true}
	for k, v := range body {
		dry[k] = v
	}
	da, _, aerr := t.post(ctx, p, route, dry)
	if aerr != nil {
		return done(failed(t.depRefusal(ctx, p, s, a, aerr), f))
	}
	imp := da.Impact
	if imp == nil {
		imp = &impact{}
	}
	f.Impact = imp
	report := depReport(a, da.State, imp)
	if a.DryRun {
		f.Result = "dry-run"
		text := "Dry run, nothing changed. " + report
		if guard {
			text += "\nDoing it needs person_asked=true, the person's word in this conversation: " + why + "."
		}
		return done(result(text, f))
	}
	if guard && !a.PersonAsked {
		f.Result = "not-confirmed"
		return done(failed(fmt.Sprintf("Not done: %s. %s\nDo it only when the person asked for it in this conversation; then call again with person_asked=true.", why, report), f))
	}
	if st := da.State; st != nil && st.Record && guard {
		body["seq"] = st.Seq
	}
	before := da.State
	r := t.call(ctx, p, http.MethodPost, "/api/xbin/deployments/"+route, body, maxBody)
	if !r.ok() {
		return done(failed(t.depRefusal(ctx, p, s, a, r.err()), f))
	}
	var ans struct {
		opAnswer
		Delivery *struct {
			Status int   `json:"status"`
			MS     int64 `json:"ms"`
		} `json:"delivery"`
	}
	_ = json.Unmarshal(r.body, &ans)
	after := ans.State
	f.Result = "ok"
	var b strings.Builder
	switch a.Action {
	case "add":
		u := "/c/" + s.Tile + "+" + a.Name + "/"
		if after != nil {
			if row := after.row(a.Name); row != nil && row.URL != "" {
				u = row.URL
			}
		}
		f.URL = u
		if ans.Deploy != nil && ans.Deploy.running() {
			return prep{tile: s.Tile, entry: ans.Deploy, finish: func(ctx context.Context, p auth.Principal, e depEntry) agenttools.Result {
				return t.addFinish(ctx, p, s, a, before, u, e)
			}}
		}
		if ans.Deploy != nil {
			return done(t.addFinish(ctx, p, s, a, before, u, *ans.Deploy))
		}
		fmt.Fprintf(&b, "Added %s at %s.", a.Name, u)
	case "remove":
		fmt.Fprintf(&b, "Removed %s: its data, secrets and logs are gone; its checkpoints stay until cleanup.", a.Name)
	case "branch":
		if a.Clear {
			fmt.Fprintf(&b, "%s requires no branch now: the work tree feeds it on any branch.", a.Name)
		} else {
			fmt.Fprintf(&b, "%s requires branch %s now: the work tree feeds it only while %s is checked out.", a.Name, a.Branch, a.Branch)
		}
	case "reset":
		if after != nil {
			if row := after.row(a.Name); row != nil && row.Data != nil && row.Data.Busy != "" {
				fmt.Fprintf(&b, "%s's data is being reset; tile_status shows when it is done.", a.Name)
				break
			}
		}
		fmt.Fprintf(&b, "%s's data was reset: it starts empty.", a.Name)
	case "run_now":
		if ans.Delivery != nil {
			f.Status = ans.Delivery.Status
			fmt.Fprintf(&b, "Ran %s on %s once: its handler answered %d in %d ms.", a.Job, a.Name, ans.Delivery.Status, ans.Delivery.MS)
			if ans.Delivery.Status >= 400 {
				f.Result = "failed"
				fmt.Fprintf(&b, " Why: tile_logs deployment=%s.", a.Name)
				return done(failed(b.String(), f))
			}
		} else {
			fmt.Fprintf(&b, "Ran %s on %s once.", a.Job, a.Name)
		}
	}
	if m := savesMoved(before, after); m != "" {
		b.WriteString(" " + m)
	}
	return done(result(b.String(), f))
}

// addFinish words a new deployment once its first build has finished.
func (t *tools) addFinish(ctx context.Context, p auth.Principal, s agenttools.Session, a deploymentArgs, before *depState, u string, e depEntry) agenttools.Result {
	f := deploymentFacts{Tile: s.Tile, Action: "add", Name: a.Name, Result: e.Result, URL: u, Deploy: &e}
	after, _ := t.state(ctx, p, s.Tile)
	var b strings.Builder
	fmt.Fprintf(&b, "Added %s at %s, running %s with empty data (its secrets are names only).", a.Name, u, firstNonEmpty(e.Checkpoint, "a checkpoint of the work tree"))
	switch e.Result {
	case "ok":
		fmt.Fprintf(&b, " Its build (deploy %d) is done.", e.ID)
	case "failed":
		fmt.Fprintf(&b, "\nIts first build (deploy %d) failed", e.ID)
		if e.Phase != "" {
			fmt.Fprintf(&b, " (phase %s)", e.Phase)
		}
		b.WriteString(".")
		if e.Error != "" {
			fmt.Fprintf(&b, "\nError: %s", clip(strings.TrimSpace(e.Error), 1500))
		}
		if out := t.deployLogTail(ctx, p, s.Tile, e); out != "" {
			fmt.Fprintf(&b, "\n\nThe build's output, from %s's log:\n%s", a.Name, out)
		}
		fmt.Fprintf(&b, "\nNext: fix it, then deploy again: tile_deploy to=%s.", a.Name)
	}
	if m := savesMoved(before, after); m != "" {
		b.WriteString("\n" + m)
	} else if !a.Attach {
		fmt.Fprintf(&b, "\nSaves still reach what they reached before; %s gets new code from tile_deploy to=%s (or add it with attach=true to have saves follow it).", a.Name, a.Name)
	}
	if e.Result == "failed" {
		return failed(b.String(), f)
	}
	return result(b.String(), f)
}

// depRefusal words a refused changing action, naming the deployment the
// tile lacks where that is why.
func (t *tools) depRefusal(ctx context.Context, p auth.Principal, s agenttools.Session, a deploymentArgs, e *apiError) string {
	if e.Status == http.StatusNotFound && strings.Contains(e.Msg, "no deployment") {
		if st, err := t.state(ctx, p, s.Tile); err == nil {
			if a.Action == "run_now" && st.row(a.Name) != nil {
				return e.Msg
			}
			return noDeployment(st, a.Name)
		}
	}
	return refusalText(e)
}

// depReport words a changing action's dry run: the question, then the
// labelled lines bx prints.
func depReport(a deploymentArgs, st *depState, imp *impact) string {
	tile := ""
	if st != nil {
		tile = st.Tile
	}
	var lines []string
	add := func(label, text string) {
		if text != "" {
			lines = append(lines, fmt.Sprintf("  %-8s %s", label, text))
		}
	}
	var q string
	switch a.Action {
	case "add":
		q = "Add deployment " + a.Name + " to " + tile
		code := a.Name + " runs a fresh checkpoint of the work tree"
		switch {
		case a.From == "primary":
			code = a.Name + " runs the primary's code"
		case strings.HasPrefix(a.From, "c:"):
			code = a.Name + " runs " + a.From
		}
		if c := imp.Code; c != nil && c.To != "" && !strings.HasPrefix(a.From, "c:") {
			code += ", " + c.To
		}
		if a.Attach {
			code += "; live reload moves to " + a.Name
		}
		if imp.Fills != "" {
			add("Files:", "the tile's folder is filled from "+imp.Fills+" first: a git repository of what the primary runs")
		}
		add("Code:", code)
		if br := imp.Branch; br != nil && br.Assigned != "" {
			add("Branch:", fmt.Sprintf("%s requires branch %s; the work tree is on %s", br.Deployment, br.Assigned, firstNonEmpty(br.WorkTree, "no branch")))
		} else if a.NewBranch != "" {
			add("Branch:", "branch "+a.NewBranch+" is created at the work tree's HEAD and checked out, and "+a.Name+" requires it")
		}
		data := a.Name + " starts empty"
		if j := imp.Joins; j != nil {
			data = fmt.Sprintf("joins %s+%s's data (%s)", j.Scope, a.Name, j.State)
		}
		add("Data:", data+"; secrets start as names only")
		add("Affects:", fmt.Sprintf("nobody now; it is reachable at /c/%s+%s/ by people who write %s and by its sessions", tile, a.Name, tile))
	case "remove":
		q = "Remove deployment " + a.Name
		add("Data:", a.Name+" stops; its data, secrets, logs, cron jobs and subscriptions are deleted, and this can't be undone")
		if st != nil && st.LiveReload == a.Name {
			add("Pauses:", "live reload was on "+a.Name+": it pauses")
		}
	case "branch":
		if a.Clear {
			q = "Clear " + a.Name + "'s branch"
		} else {
			q = a.Name + " requires branch " + a.Branch
		}
	case "reset":
		q = "Reset " + a.Name + "'s data"
		data := "deletes everything in " + a.Name + "'s data; it restarts empty; the primary's data is not touched"
		if a.Vault {
			data += "; its secrets are cleared too"
		}
		add("Data:", data)
	case "run_now":
		q = "Run " + a.Job + " on " + a.Name + " once"
		add("Data:", "runs with "+a.Name+"'s data and the tile's network: anything it sends (email, webhooks) is real")
	}
	if len(imp.Stops) > 0 {
		add("Pauses:", strings.Join(imp.Stops, ", ")+" stop during it and restart")
	}
	if len(lines) == 0 {
		return q + "."
	}
	return q + ":\n" + strings.Join(lines, "\n")
}

// depLog is `bx deployment log`: the deploy log, newest first, or one
// attempt with its error.
func (t *tools) depLog(ctx context.Context, p auth.Principal, s agenttools.Session, a deploymentArgs) agenttools.Result {
	f := deploymentFacts{Tile: s.Tile, Action: "log", Name: a.Name, Result: "ok"}
	if a.ID > 0 {
		e, err := t.entryNow(ctx, p, s.Tile, a.ID, 0)
		if err != nil {
			return failed(refusalText(asAPI(err)), f)
		}
		f.Deploy = &e
		var b strings.Builder
		fmt.Fprintf(&b, "Deploy %d onto %s: %s", e.ID, e.Deployment, entryLine(&e))
		if a := t.ago(e.RequestedAt); a != "" {
			fmt.Fprintf(&b, ", asked %s", a)
		}
		b.WriteString(".")
		if e.Previous != "" {
			fmt.Fprintf(&b, "\nBefore it, %s ran %s.", e.Deployment, e.Previous)
		}
		if e.Branch != "" {
			fmt.Fprintf(&b, "\nCaptured on branch %s.", e.Branch)
		}
		if e.Error != "" {
			fmt.Fprintf(&b, "\nError: %s", clip(strings.TrimSpace(e.Error), 4000))
		}
		if e.Result == "failed" {
			if out := t.deployLogTail(ctx, p, s.Tile, e); out != "" {
				fmt.Fprintf(&b, "\n\nIts output, from %s's log:\n%s", e.Deployment, out)
			}
		}
		if e.running() {
			b.WriteString("\nStill running: tile_deploy with the same arguments waits for it.")
		}
		return result(b.String(), f)
	}
	limit := a.Limit
	if limit == 0 {
		limit = 20
	}
	q := url.Values{"tile": {s.Tile}, "limit": {strconv.Itoa(limit)}}
	if a.Name != "" {
		q.Set("deployment", a.Name)
	}
	r := t.get(ctx, p, "/api/xbin/deployments/log", q, maxBody)
	if !r.ok() {
		e := r.err()
		if strings.Contains(e.Msg, "has no deployments yet") {
			return result(fmt.Sprintf("%s has no deploy log: it has no deployments (every save reaches everyone). tile_deployment action=add creates one.", s.Tile), f)
		}
		return failed(refusalText(e), f)
	}
	var ans struct {
		Entries []depEntry `json:"entries"`
		More    bool       `json:"more"`
	}
	_ = json.Unmarshal(r.body, &ans)
	f.Entries, f.More = ans.Entries, ans.More
	head := s.Tile
	if a.Name != "" {
		head += "+" + a.Name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s deploy log, newest first:\n", head)
	if len(ans.Entries) == 0 {
		b.WriteString("  no deploys yet\n")
	}
	rows := [][]string{{"ID", "HOW", "WHERE", "CODE", "RESULT", "BY", "WHEN"}}
	var errs []string
	for _, e := range ans.Entries {
		where := e.Deployment
		if e.From != "" {
			where = e.From + " -> " + e.Deployment
		}
		res := e.Result
		if e.Phase != "" && e.running() {
			res += " (" + e.Phase + ")"
		}
		by := short(e.By)
		if e.Agent {
			by += " (agent)"
		}
		rows = append(rows, []string{strconv.FormatInt(e.ID, 10), howWord(e.How), where, firstNonEmpty(e.Checkpoint, "-"), res, by, t.ago(e.RequestedAt)})
		if e.Error != "" {
			errs = append(errs, fmt.Sprintf("  %d: %s", e.ID, clip(oneLine(e.Error), 300)))
		}
	}
	if len(ans.Entries) > 0 {
		b.WriteString(table(rows))
	}
	if len(errs) > 0 {
		b.WriteString("Errors (one attempt's whole error and output: id=<ID>):\n" + strings.Join(errs, "\n") + "\n")
	}
	if ans.More {
		b.WriteString("Older entries: limit= (at most 200).\n")
	}
	return result(b.String(), f)
}

// depDiff is `bx deployment diff`: the files that differ between two codes,
// or the patch.
func (t *tools) depDiff(ctx context.Context, p auth.Principal, s agenttools.Session, a deploymentArgs) agenttools.Result {
	f := deploymentFacts{Tile: s.Tile, Action: "diff", Result: "ok"}
	spec := func(v string) string {
		if v == "" || v == "work-tree" || strings.HasPrefix(v, "c:") {
			return v
		}
		return "deployment:" + v
	}
	q := url.Values{"tile": {s.Tile}}
	if a.From != "" {
		q.Set("from", spec(a.From))
	}
	if a.To != "" {
		q.Set("to", spec(a.To))
	}
	if a.Path != "" {
		q.Set("path", a.Path)
	}
	const patchMax = 48 << 10
	max := maxBody
	if a.Patch {
		max = patchMax + 1
	} else {
		q.Set("stat", "1")
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second) // the route's own bound is 30 s
	defer cancel()
	r := t.get(cctx, p, "/api/xbin/deployments/diff", q, max)
	if !r.ok() {
		e := r.err()
		if strings.Contains(e.Msg, "nothing to diff") {
			return result(e.Msg+" (tile_deployment action=add gives it a deployment to compare).", f)
		}
		return failed(refusalText(e), f)
	}
	from, to := r.header.Get("X-XBin-Checkpoint-From"), r.header.Get("X-XBin-Checkpoint-To")
	sides := fmt.Sprintf("%s (%s) -> %s (%s)", firstNonEmpty(a.From, "the primary"), from, firstNonEmpty(a.To, "work-tree"), to)
	f.Diff = &diffFacts{From: from, To: to}
	if a.Patch {
		text := fmt.Sprintf("Diff %s:\n%s", sides, strings.ToValidUTF8(string(r.body), "�"))
		if r.cut || r.header.Get("X-Truncated") == "true" {
			f.Diff.Truncated = true
			text = strings.TrimRight(text, "\n") + fmt.Sprintf("\n[the patch is cut at %d KiB: narrow it with path=, or see the files with patch=false]", patchMax>>10)
		}
		if len(r.body) == 0 {
			text = fmt.Sprintf("No difference: %s.", sides)
		}
		return result(text, f)
	}
	var st struct {
		Files     []diffFile `json:"files"`
		Truncated bool       `json:"truncated"`
	}
	_ = json.Unmarshal(r.body, &st)
	f.Diff.Files, f.Diff.Truncated = st.Files, st.Truncated
	if len(st.Files) == 0 {
		return result(fmt.Sprintf("No difference: %s.", sides), f)
	}
	var b strings.Builder
	added, removed := 0, 0
	rows := [][]string{}
	for i, fl := range st.Files {
		n := fmt.Sprintf("+%d -%d", fl.Added, fl.Removed)
		if fl.Binary {
			n = "binary"
		}
		if i < 300 {
			rows = append(rows, []string{fl.Status, fl.Path, n})
		}
		added, removed = added+fl.Added, removed+fl.Removed
	}
	fmt.Fprintf(&b, "Diff %s: %d file(s), +%d -%d\n", sides, len(st.Files), added, removed)
	b.WriteString(table(rows))
	if len(st.Files) > 300 {
		fmt.Fprintf(&b, "  … %d more files: narrow it with path=\n", len(st.Files)-300)
	}
	if st.Truncated {
		b.WriteString("  … more files than the list holds: narrow it with path=\n")
	}
	b.WriteString("The patch of one file: patch=true path=<file>.")
	return result(b.String(), f)
}
