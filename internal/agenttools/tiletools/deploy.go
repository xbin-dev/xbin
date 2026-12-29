package tiletools

// deploy.go — tile_deploy: `bx deploy`, `bx promote` and `bx rollback` (and
// the restart POST /deployments/deploy takes), as runDeployOp runs them in
// cmd/bx/deployclient.go: the state and the act's permission, the dry run,
// the person's word before code moves onto the primary (bx's --yes), the
// request naming the code the dry run reported, and the wait — within the
// call's wait, joining the operation already in flight (flight.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

var (
	nameRE       = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	checkpointRE = regexp.MustCompile(`^c:[0-9a-f]{7,64}$`)
)

// personAskedSchema is the argument that stands for bx's --yes: the
// person's word, in this conversation, for exactly this change.
const personAskedSchema = `"person_asked":{"type":"boolean","description":"Set true ONLY when the person explicitly asked, in this conversation, for this exact change: ` +
	`shipping onto the primary that everyone uses, or deleting a deployment or its data. Never set it on your own initiative, to get past a refusal, or because a step seems to need it."}`

const deploySchema = `{"type":"object","properties":{` +
	`"to":{"type":"string","description":"The deployment that gets the code: dev, main, … (required; a code move never guesses its target)."},` +
	`"action":{"type":"string","enum":["deploy","promote","rollback","restart"],"description":"deploy (default): a fresh checkpoint of the work tree, or checkpoint; ` +
	`promote: give to exactly from's code; rollback: back to the previous checkpoint in its deploy log, or checkpoint; restart: a new generation of the code it runs, moving none."},` +
	`"from":{"type":"string","description":"promote: the deployment whose code to give."},` +
	`"checkpoint":{"type":"string","description":"deploy, rollback: a checkpoint id from the deploy log (c:3f2a1c9) instead of the work tree / the previous one."},` +
	`"other_branch":{"type":"boolean","description":"deploy of the work tree onto a deployment assigned another branch: take the work tree's branch this time. Only when the person asked."},` +
	personAskedSchema + `,` +
	`"dry_run":{"type":"boolean","description":"Say what would change (code, data, who is affected) and change nothing."},` +
	waitSchema + `},"required":["to"],"additionalProperties":false}`

func (t *tools) deployTool() agenttools.Tool {
	return agenttools.Tool{
		Name:  "tile_deploy",
		Title: "Deploy, promote, roll back",
		Description: "Move code onto one of this tile's deployments and wait for the result: deploy the work tree (or a checkpoint), promote one " +
			"deployment's code onto another, roll back to the previous checkpoint, or restart. A failed deploy changes nothing anyone uses and " +
			"answers with the build's output. Not for the deployment saves already reach (saves rebuild it; a deploy there pauses live reload). " +
			"Onto the primary only when the person asked (person_asked). A call still running when it answers says so: the same call again " +
			"joins it.",
		Schema: json.RawMessage(deploySchema),
		Rules: "To try a change without touching what people use, give the tile a deployment (tile_deployment action=add name=dev attach=true): " +
			"saves then reach dev only, at its own URL. Shipping onto the primary (tile_deploy to it, a promote, a roll back), and removing or " +
			"resetting a deployment's data, are the person's decision: set person_asked only when they asked for it in this conversation. A " +
			"refusal (a protected primary, an imported tile) is not yours to work around: tell the person who can. A long call answers before " +
			"it ends; the same call again joins it.",
		Several: &agenttools.Words{Schema: withTile(deploySchema, tileOrFirst)},
		Offered: withAPI,
		Handle:  t.several("tile_deploy", t.deploy, nil),
	}
}

type deployArgs struct {
	To          string `json:"to"`
	Action      string `json:"action,omitempty"`
	From        string `json:"from,omitempty"`
	Checkpoint  string `json:"checkpoint,omitempty"`
	OtherBranch bool   `json:"other_branch,omitempty"`
	PersonAsked bool   `json:"person_asked,omitempty"`
	DryRun      bool   `json:"dry_run,omitempty"`
	WaitSeconds *int   `json:"wait_seconds,omitempty"`
}

func (a deployArgs) check() error {
	switch {
	case a.To == "":
		return argErr("to names the deployment that gets the code (a code move never guesses its target)")
	case !nameRE.MatchString(a.To):
		return argErr("to %q: deployment names are lowercase letters, digits and -, start with a letter, at most 24 characters", a.To)
	case a.Checkpoint != "" && !checkpointRE.MatchString(a.Checkpoint):
		return argErr("checkpoint %q: c: and at least 7 lowercase hex digits", a.Checkpoint)
	}
	switch a.Action {
	case "promote":
		switch {
		case a.From == "":
			return argErr("promote names from: the deployment whose code to give")
		case !nameRE.MatchString(a.From):
			return argErr("from %q is no deployment name", a.From)
		case a.From == a.To:
			return argErr("promote moves code between two deployments: from and to are both %s", a.To)
		case a.Checkpoint != "" || a.OtherBranch:
			return argErr("promote takes from and to only")
		}
	case "deploy":
		if a.From != "" {
			return argErr("from is promote's; deploy takes checkpoint, or the work tree by default")
		}
		if a.OtherBranch && a.Checkpoint != "" {
			return argErr("other_branch is for a deploy of the work tree: send no checkpoint with it")
		}
	case "rollback", "restart":
		if a.From != "" || a.OtherBranch || (a.Action == "restart" && a.Checkpoint != "") {
			return argErr("%s takes to%s only", a.Action, map[bool]string{true: " and checkpoint", false: ""}[a.Action == "rollback"])
		}
	default:
		return argErr("action is deploy, promote, rollback or restart")
	}
	return nil
}

// argErr is a refusal of the call's arguments.
func argErr(format string, v ...any) error { return &argsError{fmt.Sprintf(format, v...)} }

type argsError struct{ msg string }

func (e *argsError) Error() string { return e.msg }

func (t *tools) deploy(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
	var a deployArgs
	if err := agenttools.DecodeArgs(args, &a); err != nil {
		return agenttools.Result{}, err
	}
	if a.Action == "" {
		a.Action = "deploy"
	}
	if err := a.check(); err != nil {
		return agenttools.Errorf("bad arguments for tile_deploy: %v", err), nil
	}
	budget, err := waitArg(a.WaitSeconds)
	if err != nil {
		return agenttools.Errorf("bad arguments for tile_deploy: %v", err), nil
	}
	p, refused := who(s)
	if refused != nil {
		return *refused, nil
	}
	if a.DryRun {
		pr := t.deployRun(ctx, p, s, a)
		return *pr.res, nil
	}
	key := "deploy|" + flightOf(s) + "|" + a.To
	op := a
	op.WaitSeconds = nil
	return t.fly(ctx, p, key, a.what()+ofTile(s), canon(op), "tile_deploy "+tileArg(s, "")+a.line(), "", budget, func(ctx context.Context) prep {
		return t.deployRun(ctx, p, s, a)
	}), nil
}

// what words the operation: "a deploy of the work tree onto dev".
func (a deployArgs) what() string {
	switch a.Action {
	case "promote":
		return fmt.Sprintf("a promote of %s onto %s", a.From, a.To)
	case "rollback":
		if a.Checkpoint != "" {
			return fmt.Sprintf("a roll back of %s to %s", a.To, a.Checkpoint)
		}
		return "a roll back of " + a.To
	case "restart":
		return "a restart of " + a.To
	}
	if a.Checkpoint != "" {
		return fmt.Sprintf("a deploy of %s onto %s", a.Checkpoint, a.To)
	}
	return "a deploy of the work tree onto " + a.To
}

// line is the call's arguments as a model writes them again.
func (a deployArgs) line() string {
	s := "to=" + a.To
	if a.Action != "deploy" {
		s += " action=" + a.Action
	}
	if a.From != "" {
		s += " from=" + a.From
	}
	if a.Checkpoint != "" {
		s += " checkpoint=" + a.Checkpoint
	}
	if a.OtherBranch {
		s += " other_branch=true"
	}
	if a.PersonAsked {
		s += " person_asked=true"
	}
	return s
}

// impact is a dry run's report (Impact, docs/protocol/deployments.md).
type impact struct {
	Code *struct {
		Deployment string `json:"deployment"`
		From       string `json:"from"`
		To         string `json:"to"`
		Files      int    `json:"files"`
		Added      int    `json:"added"`
		Removed    int    `json:"removed"`
	} `json:"code"`
	Data   string `json:"data"`
	Branch *struct {
		Deployment string `json:"deployment"`
		Assigned   string `json:"assigned"`
		WorkTree   string `json:"workTree"`
		Other      bool   `json:"other"`
	} `json:"branch"`
	Partition        string   `json:"partition"`
	Fills            string   `json:"fills"`
	PausesLiveReload bool     `json:"pausesLiveReload"`
	Stops            []string `json:"stops"`
	Affects          string   `json:"affects"`
	Reloads          []string `json:"reloads"`
	Joins            *struct {
		Scope, State string
	} `json:"joins"`
}

// opAnswer is what every POST of the family answers.
type opAnswer struct {
	State     *depState `json:"state"`
	Deploy    *depEntry `json:"deploy"`
	Unchanged bool      `json:"unchanged"`
	Impact    *impact   `json:"impact"`
}

// post sends one POST of the family as p: the answer, or the API's refusal.
func (t *tools) post(ctx context.Context, p auth.Principal, route string, body map[string]any) (*opAnswer, []byte, *apiError) {
	r := t.call(ctx, p, http.MethodPost, "/api/xbin/deployments/"+route, body, maxBody)
	if !r.ok() {
		return nil, nil, r.err()
	}
	var ans opAnswer
	if err := json.Unmarshal(r.body, &ans); err != nil {
		return nil, nil, &apiError{Status: http.StatusInternalServerError, Msg: "xbind's answer did not parse: " + err.Error()}
	}
	return &ans, r.body, nil
}

// deployFacts is tile_deploy's structured content.
type deployFacts struct {
	Tile       string    `json:"tile"`
	Action     string    `json:"action"`
	To         string    `json:"to"`
	From       string    `json:"from,omitempty"`
	Result     string    `json:"result"` // ok | failed | cancelled | unchanged | refused | not-confirmed | dry-run | running
	Checkpoint string    `json:"checkpoint,omitempty"`
	Deploy     *depEntry `json:"deploy,omitempty"`
	Impact     *impact   `json:"impact,omitempty"`
	SavesReach string    `json:"savesReach,omitempty"`
}

// deployRun is tile_deploy's request phase: what runDeployOp does up to
// the wait.
func (t *tools) deployRun(ctx context.Context, p auth.Principal, s agenttools.Session, a deployArgs) prep {
	f := deployFacts{Tile: s.Tile, Action: a.Action, To: a.To, From: a.From, Result: "refused"}
	st, err := t.state(ctx, p, s.Tile)
	if err != nil {
		return done(failed(refusalText(asAPI(err)), f))
	}
	for _, name := range []string{a.To, a.From} {
		if name != "" && st.View != "reader" && st.row(name) == nil {
			return done(failed(noDeployment(st, name), f))
		}
	}
	can := map[string]string{"deploy": "deploy", "promote": "promoteTo", "rollback": "rollback", "restart": "restart"}[a.Action]
	if row := st.row(a.To); row != nil {
		if c, ok := row.Can[can]; ok && !c.OK {
			return done(failed(refusalText(canError(c)), f))
		}
	}
	route := a.Action
	body := map[string]any{"tile": s.Tile, "deployment": a.To}
	switch a.Action {
	case "promote":
		body = map[string]any{"tile": s.Tile, "from": a.From, "to": a.To}
	case "restart":
		route, body["restart"] = "deploy", true
	}
	if a.Checkpoint != "" {
		body["checkpoint"] = a.Checkpoint
	}
	if a.OtherBranch {
		body["confirm"] = "other-branch"
	}
	dry := map[string]any{"dryRun": true}
	for k, v := range body {
		dry[k] = v
	}
	da, _, aerr := t.post(ctx, p, route, dry)
	if aerr != nil {
		return done(failed(refusalText(aerr), f))
	}
	if da.State != nil {
		st = da.State
	}
	imp := da.Impact
	if imp == nil {
		imp = &impact{}
	}
	f.Impact = imp
	onPrimary := a.To == st.primary()
	guarded := onPrimary && a.Action != "restart"
	report := impactReport(a, st, imp)
	if a.DryRun {
		f.Result = "dry-run"
		text := "Dry run, nothing changed. " + report
		if guarded {
			text += fmt.Sprintf("\n%s is the primary: doing it needs person_asked=true, the person's word in this conversation.", a.To)
		}
		return done(result(text, f))
	}
	if guarded && !a.PersonAsked {
		f.Result = "not-confirmed"
		return done(failed(fmt.Sprintf("Not done: this moves code onto %s, the primary of %s, which everyone using it runs. %s\n"+
			"Ship onto the primary only when the person asked for it in this conversation; then call again with person_asked=true. "+
			"To try it without touching what people use, deploy it onto another deployment (tile_deployment action=add creates one).",
			a.To, st.Tile, report), f))
	}
	// name the code the dry run reported, so it is what ships
	if c := imp.Code; c != nil && c.To != "" {
		switch {
		case a.Action == "promote":
			body["expect"] = c.To
		case a.Action == "deploy" && a.Checkpoint == "":
			body["expect"] = c.To
		case a.Action == "rollback" && a.Checkpoint == "":
			body["checkpoint"] = c.To
		}
	}
	if st.Record && guarded {
		body["seq"] = st.Seq
	}
	before := st
	ans, _, aerr := t.post(ctx, p, route, body)
	if aerr != nil {
		text := refusalText(aerr)
		if strings.Contains(aerr.Msg, "the code changed since you reviewed") {
			text += "\nThe work tree changed while this was prepared: nothing shipped. Call again to deploy the code as it is now."
		}
		return done(failed(text, f))
	}
	after := ans.State
	if ans.Deploy == nil || ans.Unchanged {
		f.Result = "unchanged"
		text := fmt.Sprintf("%s already runs %s: nothing moved.", a.To, firstNonEmpty(codeTo(imp), "that code"))
		if a.Action == "restart" {
			text = fmt.Sprintf("%s was not restarted: xbind found nothing to do.", a.To)
		}
		if m := savesMoved(before, after); m != "" {
			text += " " + m
		}
		return done(result(text, f))
	}
	return prep{tile: s.Tile, entry: ans.Deploy, finish: func(ctx context.Context, p auth.Principal, e depEntry) agenttools.Result {
		return t.deployFinish(ctx, p, s, a, before, e)
	}}
}

// deployFinish words a finished deploy attempt: what runs now and where
// saves go; for a failure, why, with the build's output.
func (t *tools) deployFinish(ctx context.Context, p auth.Principal, s agenttools.Session, a deployArgs, before *depState, e depEntry) agenttools.Result {
	f := deployFacts{Tile: s.Tile, Action: a.Action, To: a.To, From: a.From, Result: e.Result, Checkpoint: e.Checkpoint, Deploy: &e}
	after, _ := t.state(ctx, p, s.Tile)
	took := ""
	if s1, err1 := time.Parse(time.RFC3339, e.RequestedAt); err1 == nil {
		if s2, err2 := time.Parse(time.RFC3339, e.FinishedAt); err2 == nil {
			took = " in " + words(s2.Sub(s1))
		}
	}
	var b strings.Builder
	switch e.Result {
	case "ok":
		switch a.Action {
		case "rollback":
			fmt.Fprintf(&b, "%s now runs %s again (rolled back", e.Deployment, e.Checkpoint)
			if e.Previous != "" {
				fmt.Fprintf(&b, " from %s", e.Previous)
			}
			fmt.Fprintf(&b, "; deploy %d, ok%s).", e.ID, took)
		case "promote":
			fmt.Fprintf(&b, "%s now runs %s (promoted from %s; deploy %d, ok%s).", e.Deployment, e.Checkpoint, a.From, e.ID, took)
		case "restart":
			fmt.Fprintf(&b, "%s restarted: a new generation of its code (deploy %d, ok%s).", e.Deployment, e.ID, took)
		default:
			fmt.Fprintf(&b, "%s now runs %s (deploy %d, ok%s).", e.Deployment, e.Checkpoint, e.ID, took)
		}
		if after != nil {
			if row := after.row(e.Deployment); row != nil && row.URL != "" {
				fmt.Fprintf(&b, " Open it at %s.", row.URL)
			}
		}
	case "failed":
		keeps := e.Previous
		if keeps == "" {
			keeps = "its previous code"
		}
		fmt.Fprintf(&b, "Deploy %d onto %s failed", e.ID, e.Deployment)
		if e.Phase != "" {
			fmt.Fprintf(&b, " (phase %s)", e.Phase)
		}
		fmt.Fprintf(&b, ": %s keeps running %s, and nothing anyone uses changed.", e.Deployment, keeps)
		if e.Error != "" {
			fmt.Fprintf(&b, "\nError: %s", clip(strings.TrimSpace(e.Error), 1500))
		}
		if out := t.deployLogTail(ctx, p, s.Tile, e); out != "" {
			fmt.Fprintf(&b, "\n\nThe deploy's output, from %s's log:\n%s", e.Deployment, out)
		}
		fmt.Fprintf(&b, "\nNext: fix it and call tile_deploy %s again; more of the log: tile_logs deployment=%s.", a.line(), e.Deployment)
	case "cancelled":
		fmt.Fprintf(&b, "Deploy %d onto %s was cancelled: the deployment was removed or the tile was disabled meanwhile.", e.ID, e.Deployment)
	default:
		fmt.Fprintf(&b, "Deploy %d onto %s ended %s.", e.ID, e.Deployment, e.Result)
	}
	if m := savesMoved(before, after); m != "" {
		b.WriteString("\n" + m)
	} else if after != nil && a.To == after.LiveReload && e.Result == "ok" {
		b.WriteString("\nLive reload still follows " + a.To + ": later saves reach it.")
	}
	if after != nil {
		f.SavesReach = after.LiveReload
	}
	if e.Result != "ok" {
		return failed(b.String(), f)
	}
	return result(b.String(), f)
}

// deployLogTail is what a failed deploy wrote into its deployment's log:
// the lines from its "--- deploy of c:… failed" marker on (the compiler's
// output), bounded.
func (t *tools) deployLogTail(ctx context.Context, p auth.Principal, tile string, e depEntry) string {
	q := url.Values{"component": {tile}, "deployment": {e.Deployment}, "tail": {strconv.Itoa(256 << 10)}}
	r := t.get(ctx, p, "/api/xbin/logs", q, 256<<10+1)
	if !r.ok() {
		return ""
	}
	lines := parseLog(r.body, len(r.body) < 256<<10)
	from := -1
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		fs := strings.Fields(l.text)
		if l.marker && len(fs) > 4 && fs[1] == "deploy" && fs[2] == "of" && fs[4] == "failed" &&
			(e.Checkpoint == "" || strings.HasPrefix(fs[3], e.Checkpoint) || strings.HasPrefix(e.Checkpoint, fs[3])) {
			from = i
			break
		}
	}
	if from < 0 {
		return ""
	}
	var out []string
	size := 0
	for _, l := range lines[from:] {
		if len(out) > 0 && l.gen > 0 {
			break // the next generation's start: past the deploy's output
		}
		line := clip(l.text, 400)
		if len(out) >= 60 || size+len(line) > 8<<10 {
			out = append(out, "[… cut: tile_logs deployment="+e.Deployment+" has the rest]")
			break
		}
		out = append(out, line)
		size += len(line) + 1
	}
	return strings.Join(out, "\n")
}

// impactReport words a dry run's report: the question, then labelled lines
// (bx's report, deploy.go's buildReport).
func impactReport(a deployArgs, st *depState, imp *impact) string {
	x := a.To
	var q string
	switch a.Action {
	case "promote":
		q = fmt.Sprintf("Promote %s → %s", a.From, x)
	case "rollback":
		q = "Roll back " + x + " to " + firstNonEmpty(a.Checkpoint, codeTo(imp), "its previous checkpoint")
	case "restart":
		q = "Restart " + x + " (a new generation of the code it runs)"
	default:
		q = "Deploy " + firstNonEmpty(a.Checkpoint, "the work tree") + " to " + x
	}
	if x == st.primary() {
		q += " (the primary of " + st.Tile + ")"
	}
	var lines []string
	add := func(label, text string) {
		if text != "" {
			lines = append(lines, fmt.Sprintf("  %-8s %s", label, text))
		}
	}
	if c := imp.Code; c != nil && a.Action != "restart" {
		if c.To == c.From && c.To != "" {
			add("Code:", x+" already runs "+c.To)
		} else {
			against := ""
			if c.From != "" {
				against = " against " + c.From
			}
			add("Code:", fmt.Sprintf("%s runs %s, %d file(s) +%d -%d%s", x, c.To, c.Files, c.Added, c.Removed, against))
		}
	}
	switch a.Action {
	case "deploy":
		add("Data:", x+" keeps its data")
	case "rollback":
		add("Data:", "stays as it is: a roll back moves code, not state")
	case "promote":
		add("Data:", "only code moves: "+x+" keeps its data, secrets, cron jobs and routing")
	}
	if br := imp.Branch; br != nil && br.Assigned != "" {
		wt := firstNonEmpty(br.WorkTree, "no branch")
		add("Branch:", fmt.Sprintf("%s requires branch %s; the work tree is on %s", br.Deployment, br.Assigned, wt))
	}
	add("Partition:", imp.Partition)
	var pauses []string
	if imp.PausesLiveReload {
		pauses = append(pauses, "live reload: later saves won't reach "+x+" until it is resumed")
	}
	if len(imp.Stops) > 0 {
		pauses = append(pauses, strings.Join(imp.Stops, ", ")+" stop during it and restart")
	}
	add("Pauses:", strings.Join(pauses, "; "))
	switch imp.Affects {
	case "nobody":
		add("Affects:", "nobody now")
	case "deployment":
		add("Affects:", "only people using "+st.Tile+"+"+x)
	case "everyone":
		add("Affects:", "everyone using "+st.Tile)
	}
	if len(lines) == 0 {
		return q + "."
	}
	return q + ":\n" + strings.Join(lines, "\n")
}

func codeTo(imp *impact) string {
	if imp != nil && imp.Code != nil {
		return imp.Code.To
	}
	return ""
}

// canError is a permission of the state as the refusal the request would
// get.
func canError(c canAnswer) *apiError {
	status := http.StatusConflict
	if c.Kind == "authority" {
		status = http.StatusForbidden
	}
	return &apiError{Status: status, Msg: firstNonEmpty(c.Why, "not allowed"), Refusal: c.Refusal}
}
