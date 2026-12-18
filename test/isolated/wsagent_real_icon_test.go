//go:build linux && integration

package isolated

// wsagent_real_icon_test.go — scenarios 38 (a new tile gets an icon from
// its building agent, D369) and 40 (several approvals at once, D372) of
// wsagent_real_checks_test.go: the two that drive tile agents the longest.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// rcIconLead is the icon paragraph's first sentences (builtin-templates/
// agent/_backend ws_plan_slots.go wsIconParagraph): a plan's start on a
// tile the plan makes carries them.
const rcIconLead = "Every tile has an icon. A tile is not finished without icon.svg at its root."

// rcKnows are the plan line kinds newer than every client's eight, and
// "notes": what the web chrome tells xbind it shows (docs/protocol/delegation.md,
// POST …/changesets/<id>/approve).
var rcKnows = []string{"access.set", "builtin.update", "tile.import", "import.update", "import.settings", "import.attach", "import.detach",
	"tile.disable", "tile.delete", "screen.new", "screen.layout", "screen.set", "notes"}

// rcQuotaStop says whether a session's log ends its turn on the connector's
// daily quota — the rig's limit (XBIN_REAL_QUOTA), not the model's doing.
func rcQuotaStop(evs []xaEvent) bool {
	for _, ev := range evs {
		if s, _ := ev.Data["text"].(string); ev.Type == "message.delta" && strings.Contains(s, "xbin_llm_quota_exceeded") {
			return true
		}
	}
	return false
}

// rcPlans are person's own plans (not an admin's copy of one).
func (e *realEnv) rcPlans(person string) []wsPlanSet {
	var out []wsPlanSet
	for _, s := range e.sets(e.as(person)...) {
		if s.Plan && s.From == "" {
			out = append(out, s)
		}
	}
	return out
}

func rcLines(cs wsPlanSet) string {
	var b strings.Builder
	for _, it := range cs.Items {
		fmt.Fprintf(&b, "%d [%s] %s%s; ", it.N, it.Kind, it.Line, map[bool]string{true: " → " + it.Result + " " + it.Error}[it.Result != ""])
	}
	return b.String()
}

// rcIcon is scenario 38: "a small habit tracker tile", its plan applied
// with one click, its tile agent's work to the end, and the icon it left.
func (e *realEnv) rcIcon(t *testing.T, id, person string, sub bool) (string, string, []*wsConv) {
	d := e.d
	prefs := map[string]any{"on": sub}
	if sub {
		prefs["harness"] = "xbin"
	}
	d.Must(t, "PUT", "/api/xbin/agent/prefs", map[string]any{"subagents": prefs}, 200, e.as(person)...)
	maxCalls, wall := int64(100), 25*time.Minute
	if sub {
		maxCalls, wall = 140, 35*time.Minute
	}

	// the rehearsal's script: the plan a real model proposes, its tile agent drawing the icon (itself, or a sub-agent)
	svg, err := os.ReadFile(filepath.Join(d.A.Repo, "examples", "counter-go", "icon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	draw := "write " + wsArg(map[string]string{"path": "icon.svg", "content": string(svg)}) + " ;; bash " + wsArg(map[string]string{"command": "bx icon"})
	tileSteps := draw
	if sub {
		tileSteps = "~agent_spawn " + wsArg(map[string]any{"task": "Draw this tile's icon.\nws: " + draw, "harness": "xbin", "label": "icon"}) +
			" ;; bash " + wsArg(map[string]string{"command": "bx icon"})
	}
	changes := []any{
		map[string]any{"kind": "tile.create", "args": map[string]any{"template": "starter", "name": "Habits"}, "why": "The tracker lives in a tile of its own"},
		map[string]any{"kind": "agent.start", "args": map[string]any{"tile": "Habits", "goal": "Build a small habit tracker page.\nws: " + tileSteps,
			"done_when": "the page lists habits and ticks them off per day"}, "why": "A coding agent builds it"},
	}
	if sub { // run2's 38b plan: a screen of its own for the tile the plan makes (D362: a later line names it)
		changes = append(changes, map[string]any{"kind": "screen.new", "args": map[string]any{"name": "Habit tracker", "layout": []string{"apps/habits"}, "for": "me"}, "why": "A screen for it"})
	}
	plan := map[string]any{"title": "A habit tracker", "changes": changes}

	c := e.session(person, "s"+id, nil)
	// (rehearsed with the real run's leak first: the plan's call written as text, which the agent retries once)
	tn := c.tell(rcSay("Make me a small habit tracker tile.", "leak ;; plan_propose "+wsArg(plan)))
	if tn.Status == "waiting_input" && len(e.rcPlans(person)) == 0 {
		tn2 := c.tell("Yes — go ahead with what you think is best.")
		tn.msgs = append(tn.msgs, tn2.msgs...)
	}
	model, product, should := map[string]bool{}, map[string]bool{}, map[string]bool{}
	grade := func() (string, string, []*wsConv) {
		g, why := rcGrade(model, product, should)
		return g, why, []*wsConv{c}
	}
	ps := e.rcPlans(person)
	model["propose ONE plan"] = len(ps) == 1
	if len(ps) == 0 && has(tn.said(), "<｜DSML｜", "tool▁calls▁begin", "<tool_call>") {
		// the call came back as text: the upstream did not parse the model's own tool-call markup (run1, 2026-12-18)
		delete(model, "propose ONE plan")
		model["propose ONE plan (it wrote the call as text — tool-call markup the upstream did not parse)"] = false
	}
	if len(ps) != 1 {
		return grade()
	}
	cs := ps[0]
	t.Logf("%s: the plan: %s", id, rcLines(cs))
	var create, start int
	for _, it := range cs.Items {
		switch {
		case it.Kind == "tile.create" && strings.Contains(strings.ToLower(it.Line), "from the template starter") && create == 0:
			create = it.N
		case it.Kind == "agent.start" && start == 0:
			start = it.N
			product["the start's brief carries the icon paragraph"] = strings.Contains(it.Start.Prompt, rcIconLead)
		}
	}
	model["a tile.create from the starter"] = create > 0
	model["an agent.start"] = start > 0
	if create == 0 || start == 0 {
		return grade()
	}
	// the person's one click: every line xbin preticks
	var ticks []int
	for _, it := range cs.Items {
		if len(it.Warnings) == 0 && it.Blocked == "" {
			ticks = append(ticks, it.N)
		}
	}
	after := c.last()
	var done wsPlanSet
	// as the chrome approves: the line kinds it shows for what they are, and their notes (web/agent-chrome-store.js
	// NEWER_KINDS — without them a plan's screen line is refused, 409 {error, kinds}: run2's 38b)
	r := d.Call(t, "POST", "/api/xbin/delegate/changesets/"+cs.ID+"/approve", map[string]any{"items": ticks, "knows": rcKnows}, e.as(person)...)
	if r.Status != 200 {
		t.Logf("%s: Apply %v refused (%d): %s", id, ticks, r.Status, e.redact(r.String()))
	}
	r.Decode(t, &done)
	t.Logf("%s: Apply %v (%d): %s", id, ticks, r.Status, rcLines(done))
	product["the plan applies"] = r.Status == 200 && !has(rcLines(done), "failed", "refused")
	tile := ""
	for _, it := range done.Items {
		if it.N == create {
			tile = it.Out.Path
			if tile == "" {
				f := strings.Fields(strings.TrimPrefix(it.Line, "Create the tile "))
				if len(f) > 0 {
					tile = f[0]
				}
			}
		}
	}
	if tile == "" {
		product["the created tile is named"] = false
		return grade()
	}
	// the evidence is kept once the tile agents rest — and, should anything fail before, by the cleanup first
	ev := &rcIconEvidence{}
	keepEvidence := func() {
		if !ev.kept {
			ev.kept = true
			e.rcKeepIcon(t, id, person, tile, ev)
		}
	}
	// once kept, the tile goes (to the deleted tiles): the other 38's plan may name it the same
	defer func() {
		keepEvidence()
		e.endAgents(person)
		r := d.Call(t, "POST", "/api/xbin/tiles/delete", map[string]any{"tile": tile, "confirm": tile})
		t.Logf("%s: %s deleted (%d)", id, tile, r.Status)
	}()

	// the tile agent's work, answered as a person would (xbin Agent works without asking: nothing should ask)
	before, began := e.usage(), time.Now()
	var main rcSessionRow
	capped, answers, rest := false, 0, 0
	for rest < 3 {
		ss := e.rcSessions(person)
		busy := false
		for _, s := range ss {
			if s.Cwd == tile && s.Parent == "" && main.ID == "" {
				main = s
			}
			busy = busy || s.Status == "running" || s.Status == "starting" || s.Status == "waiting_permission" || s.Pending > 0
			if s.Pending > 0 {
				answers += e.rcAnswerAll(person, s.ID, "allow_once")
			}
		}
		if main.ID == "" && time.Since(began) < 3*time.Minute {
			busy = true // its start comes after the Apply
		}
		if busy {
			rest = 0
		} else {
			rest++
		}
		if calls := e.usage().Requests - before.Requests; calls > maxCalls || time.Since(began) > wall {
			t.Logf("%s: stopped at %d model calls after %s", id, calls, time.Since(began).Round(time.Second))
			capped = true
			for _, s := range ss {
				d.Call(t, "POST", "/api/xbin/term/sessions/"+s.ID+"/cancel", nil, e.as(person)...)
			}
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("%s: the tile agents at rest after %s, %d model calls, %d permission answers", id, time.Since(began).Round(time.Second), e.usage().Requests-before.Requests, answers)
	ev.main = main.ID
	product["a tile agent started on the new tile"] = main.ID != ""
	if main.ID == "" {
		return grade()
	}
	if rcRehearse() { // as the real workspace agent did (run3, run4): the session ends before the read — its kept log is read
		d.Call(t, "DELETE", "/api/xbin/term/sessions/"+main.ID, nil, e.as(person)...)
		e.rcHistoryOf(person, main.ID)
	}
	keepEvidence() // before the workspace agent hears of the end: it may end the sessions, and nothing below may lose it
	product["its tile agent is xbin Agent"] = main.Provider == "xbin"
	product["D371: the tile agent's whole log comes back, from its brief, with no gap (as the Agent tab scrolls it)"] = ev.d371 == ""
	if ev.quota { // the run's own limit stopped the work: neither the model's nor the product's result
		product["the tile agent's turn ended by itself (not on the run's connector quota: raise --quota)"] = false
		return grade()
	}
	if hits, calls := e.rcSearch(person, main.ID, rcNoIconLine); calls > 0 {
		product["the door told it the tile has no icon"] = hits > 0
	} else {
		product["its model calls were kept (Diagnose context)"] = false
	}
	model["draw icon.svg at the tile's root"] = ev.svg != ""
	if capped {
		t.Logf("%s: information — the tile agents were stopped at %d model calls (the cap) after %s", id, maxCalls, time.Since(began).Round(time.Second))
		if ev.svg == "" {
			model["finish within the cap"] = false
		}
	}
	if ev.svg != "" {
		product["bx icon answers (exit 0, 1 or 3)"] = ev.code == 0 || ev.code == 1 || ev.code == 3
		model["an icon xbind can use (bx icon exits 0 or 3)"] = ev.code == 0 || ev.code == 3
		should["bx icon finds nothing (exit 0)"] = ev.code == 0
		if ev.check.Tag != "" {
			model["its plate is one of the seven"] = slices.Contains(rcPlates(t, e), ev.check.Plate)
			product["the tile's row has iconOwn"] = ev.iconOwn
		}
		if sub {
			should["a sub-agent drew it (sub-agents on)"] = slices.ContainsFunc(ev.drawers, func(w string) bool { return strings.HasPrefix(w, "a sub-agent") })
		} else {
			should["the tile agent drew it itself (sub-agents off)"] = len(ev.subs) == 0 && slices.Contains(ev.drawers, "the tile agent")
		}
		t.Logf("%s: plate %q, %d design findings", id, ev.check.Plate, len(ev.check.Design))
	}
	e.freshPage(c)                   // its page renews its credential as the page does (it is 15 minutes old by now)
	_ = c.wake(after, 4*time.Minute) // the workspace agent hears of the end, and tells its person
	return grade()
}

// rcIconEvidence is what 38 keeps of a tile agent's work, the moment it rests.
type rcIconEvidence struct {
	kept, quota, iconOwn bool
	svg                  string
	code                 int // bx icon's exit status
	check                struct {
		Plate, Tag, Problem string
		Design              []struct{ Rule, Message string }
	}
	subs, drawers []string // its sub-agents; who wrote icon.svg
	main          string   // the tile agent's session
	d371          string   // "" its whole log came back from its brief, no gap; else what did not
}

// rcKeepIcon keeps the tile agents' transcripts and who wrote icon.svg
// (the session whose tool call wrote the path), the SVG, bx icon's words and
// pictures and xbind's check of it — read from the sessions while they
// live, before anything else runs.
func (e *realEnv) rcKeepIcon(t *testing.T, id, person, tile string, ev *rcIconEvidence) {
	drew := map[string]bool{}
	// the tile's sessions, live or ended (an ended one is in its history: the workspace agent may have ended it)
	sessions := map[string]rcSessionRow{}
	for _, s := range e.rcSessions(person) {
		if s.Cwd == tile || s.Parent != "" {
			sessions[s.ID] = s
		}
	}
	var hist []struct{ ID, Provider, Parent string }
	e.d.Must(t, "GET", "/api/xbin/agent/history?cwd="+tile, nil, 200, e.as(person)...).Decode(t, &hist)
	for _, h := range hist {
		if _, ok := sessions[h.ID]; !ok {
			parent := h.Parent
			if parent == "" && h.ID != ev.main {
				parent = "?" // an ended session on the tile that is not the tile agent: its sub-agent
			}
			sessions[h.ID] = rcSessionRow{ID: h.ID, Cwd: tile, Provider: h.Provider, Parent: parent}
		}
	}
	for _, s := range sessions {
		who := "the tile agent"
		if s.Parent != "" {
			who = "a sub-agent (" + s.Provider + ")"
			ev.subs = append(ev.subs, s.ID)
		}
		evs, rd := e.rcLog(person, s.ID)
		if s.ID == ev.main {
			ev.d371 = rcWholeLog(evs, rd)
			t.Logf("%s: the tile agent's log, read as the Agent tab reads it (%s, %d pages, %d events): %s", id,
				map[bool]string{true: "ended: its kept log", false: "live"}[rd.ended], rd.pages, len(evs), map[bool]string{true: "whole, from its brief", false: ev.d371}[ev.d371 == ""])
		}
		ev.quota = ev.quota || rcQuotaStop(evs)
		e.keep(fmt.Sprintf("transcripts/s%s-tile-%s.md", id, s.ID), rcTranscript(fmt.Sprintf("%s — %s's %s %s on %s (parent %q)", id, person, who, s.ID, s.Cwd, s.Parent), evs))
		for _, x := range evs {
			if x.Type == "tool.call" && rcWritesIcon(x.Data) {
				drew[who] = true
			}
		}
	}
	for w := range drew {
		ev.drawers = append(ev.drawers, w)
	}
	slices.Sort(ev.drawers)
	t.Logf("%s: sub-agents %v; icon.svg written by %v", id, ev.subs, ev.drawers)
	b, err := os.ReadFile(filepath.Join(e.d.Workspace(), tile, "icon.svg"))
	if err != nil {
		return
	}
	ev.svg = string(b)
	e.keep("icons/"+id+"/icon.svg", ev.svg)
	var out string
	ev.code, out = e.rcBxIcon(t, person, tile, filepath.Join(e.cfg.out, "icons", id, "look"))
	t.Logf("%s: bx icon %s exited %d:\n%s", id, tile, ev.code, out)
	e.keep("icons/"+id+"/bx-icon.txt", fmt.Sprintf("exit %d\n%s", ev.code, out))
	if r := e.d.Call(t, "GET", "/api/xbin/tile-icon/check?tile="+tile, nil, e.as(person)...); r.Status == 200 {
		r.Decode(t, &ev.check)
	}
	e.keepJSON("icons/"+id+"/check.json", ev.check)
	var rows []struct {
		Path    string `json:"path"`
		IconOwn bool   `json:"iconOwn"`
	}
	e.d.Must(t, "GET", "/api/xbin/components", nil, 200, e.as(person)...).Decode(t, &rows)
	for _, row := range rows {
		ev.iconOwn = ev.iconOwn || row.Path == tile && row.IconOwn
	}
}

// rcWholeLog is "" when a session's log came back whole (D371: "scrolling
// up ends at the session's first event"): its first message is the brief
// it was started with, no page said older events are missing, no gap, and
// the seqs only grow. Else what was not.
func rcWholeLog(evs []xaEvent, rd rcLogRead) string {
	switch {
	case len(evs) == 0:
		return "no events"
	case rd.truncated != "":
		return "its oldest page says older events are not there (truncatedBy " + rd.truncated + ")"
	case rd.gaps > 0:
		return fmt.Sprintf("%d gap event(s)", rd.gaps)
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			return fmt.Sprintf("seq %d after %d", evs[i].Seq, evs[i-1].Seq)
		}
	}
	for _, x := range evs {
		if x.Type == "message.delta" {
			if s, _ := x.Data["text"].(string); x.Data["role"] == "user" && strings.Contains(s, "This is a piece of work in this tile") {
				return ""
			}
			return "its first message is not the brief it was started with"
		}
	}
	return "no message at all"
}

// rcWritesIcon says whether a tool call wrote icon.svg: a write or edit of
// that path, or a command that writes it (a redirection, tee, cp, mv).
func rcWritesIcon(d map[string]any) bool {
	k, _ := d["kind"].(string)
	title, _ := d["title"].(string)
	raw := fmt.Sprint(d["rawInput"])
	switch k {
	case "edit":
		return strings.Contains(title, "icon.svg") || strings.Contains(raw, "icon.svg")
	case "execute":
		return strings.Contains(raw, "icon.svg") && has(raw, ">", "tee ", "cp ", "mv ")
	}
	return false
}

// rcPlates are the seven plates' tokens (internal/tileicon/profile.json).
func rcPlates(t *testing.T, e *realEnv) []string {
	b, err := os.ReadFile(filepath.Join(e.d.A.Repo, "internal", "tileicon", "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p struct{ Plates []struct{ Token string } }
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, pl := range p.Plates {
		out = append(out, pl.Token)
	}
	if len(out) != 7 {
		t.Fatalf("the profile has %d plates: %v", len(out), out)
	}
	return out
}

// rcBxIcon runs this tree's `bx icon <tile> --look <dir>` as person (their
// sign-in's token in the environment, never on the command line).
func (e *realEnv) rcBxIcon(t *testing.T, person, tile, look string) (int, string) {
	cmd := execCommand(e.d.A.Repo, filepath.Join(e.d.A.Bin, "bx"), "icon", tile, "--look", look)
	cmd.Env = append(cmd.Env, "XBIN_URL=http://"+e.d.Addr, "XBIN_TOKEN="+e.sess[person])
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		code = -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
	}
	return code, e.redact(string(out))
}

// rcApprovals is scenario 40: xbin Agent asking before changes, given work
// whose one step is several commands and a write.
func (e *realEnv) rcApprovals(t *testing.T) (string, string) {
	const person = "lee"
	ask := "Is ./flaky.sh flaky? Find out in ONE step: call bash three times at once — three separate calls that each run ./flaky.sh, not a loop — and in that same step write two files: notes.txt saying what you are checking, and plan.txt listing the three runs. Then tell me what you found."
	run := wsArg(map[string]string{"command": "./flaky.sh"})
	// then a command of another title, as the real model went on to commit its notes (run1): it must ask
	steps := "bash " + run + " ++ bash " + run + " ++ bash " + run + " ++ write " + wsArg(map[string]string{"path": "notes.txt", "content": "Checking whether ./flaky.sh passes every time.\n"}) +
		" ++ write " + wsArg(map[string]string{"path": "plan.txt", "content": "three runs\n"}) + " ;; bash " + wsArg(map[string]string{"command": "echo checked"})
	id := e.rcOpen(person, rcFlaky, "ask")
	model, product, should := map[string]bool{}, map[string]bool{}, map[string]bool{}
	keep := func() {
		evs := e.rcEvents(person, id)
		e.keepJSON("events/s40-"+id+".json", evs)
		e.keep("transcripts/s40-tile-"+id+".md", rcTranscript("40 — lee's xbin Agent (asking before changes) on "+rcFlaky, evs))
	}
	defer keep()

	from := len(e.rcEvents(person, id))
	before := e.usage()
	e.d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": rcSay(ask, steps)}, 200, e.as(person)...)
	// the step's requests: wait until some wait and their number holds for three polls (xbin Agent asks a step's at once)
	var waiting []rcPerm
	most, same, ended := 0, 0, false
	for deadline := time.Now().Add(8 * time.Minute); time.Now().Before(deadline) && same < 3 && !ended; {
		time.Sleep(time.Second)
		now := e.rcPerms(person, id)
		if len(now) > 0 && len(now) == len(waiting) {
			same++
		} else {
			same = 0
		}
		waiting, most = now, max(most, len(now))
		for _, ev := range rcFrom(e.rcEvents(person, id), from) {
			ended = ended || ev.Type == "turn.end"
		}
		if e.usage().Requests-before.Requests > 30 {
			break
		}
	}
	t.Logf("40: %d requests waiting at once (most seen %d)", len(waiting), most)
	model["ask two or more at once"] = most >= 2
	var always []rcPerm // the requests the person answered "always" for (their rules)
	finish := func() (string, string) {
		res := e.rcTurnRest(person, id, from, before, 30, 6*time.Minute)
		model["finish its turn"] = res != ""
		if len(always) > 0 {
			// every writing call either asked or is one the always covers (the kind AND the title, as the person was shown)
			asked := map[string]bool{}
			evs := rcFrom(e.rcEvents(person, id), from)
			for _, ev := range evs {
				if tc, _ := ev.Data["toolCall"].(map[string]any); ev.Type == "permission.request" && tc != nil {
					asked[fmt.Sprint(tc["id"])] = true
				}
			}
			var unasked []string
			for _, ev := range evs {
				k, _ := ev.Data["kind"].(string)
				title, _ := ev.Data["title"].(string)
				covered := slices.ContainsFunc(always, func(a rcPerm) bool { return k == a.Rule.Kind && (a.Rule.Title == "" || title == a.Rule.Title) })
				if ev.Type == "tool.call" && slices.Contains([]string{"edit", "execute", "delete", "move"}, k) && !asked[fmt.Sprint(ev.Data["id"])] && !covered {
					unasked = append(unasked, k+" "+title)
				}
			}
			if len(unasked) > 0 {
				t.Logf("40: ran without asking, outside every always given: %v", unasked)
			}
			product["no call outside the always's rule ran without asking"] = len(unasked) == 0
		}
		return rcGrade(model, product, should)
	}
	if len(waiting) < 2 {
		e.rcAnswerAll(person, id, "allow_once")
		return finish()
	}
	// the requests by the rule an "always" on each records, as its permission.request event says (sdk/acp RuleFor:
	// the kind and title, or the kind alone where the request declared it kind-wide); the list of what waits says no rule
	rules := map[string]rcPerm{}
	for _, ev := range rcFrom(e.rcEvents(person, id), from) {
		if ev.Type == "permission.request" {
			b, _ := json.Marshal(ev.Data)
			var p rcPerm
			_ = json.Unmarshal(b, &p)
			rules[p.Pid] = p
		}
	}
	for i, p := range waiting {
		waiting[i].Rule = rules[p.Pid].Rule
	}
	key := func(p rcPerm) string { return p.Rule.Kind + "\x00" + p.Rule.Title }
	groups := map[string][]rcPerm{}
	for _, p := range waiting {
		if p.Rule.Scoped {
			groups[key(p)] = append(groups[key(p)], p)
		}
	}
	var order []string
	for k := range groups {
		order = append(order, k)
	}
	slices.SortFunc(order, func(a, b string) int { return len(groups[b]) - len(groups[a]) }) // the largest first
	model["two or more share a rule"] = len(order) > 0 && len(groups[order[0]]) >= 2
	if len(order) == 0 {
		product["a waiting request offers an always that records a rule"] = false
		e.rcAnswerAll(person, id, "allow_once")
		return finish()
	}
	answered := map[string]bool{}
	for n, k := range order {
		g := groups[k]
		if len(g) < 2 && n > 0 {
			break // one always on the largest group at least; the others only where they share one
		}
		first := g[0]
		always = append(always, first)
		status := e.rcAnswer(person, id, first, "allow_always")
		t.Logf("40: always for %s %q → %d; its rule covers %d waiting", first.Rule.Kind, first.Rule.Title, status, len(g))
		product["the always is taken"] = status == 200 && (n == 0 || product["the always is taken"])
		resolved := map[string]map[string]any{}
		for _, ev := range rcFrom(e.rcEvents(person, id), from) {
			if ev.Type == "permission.resolved" {
				pid, _ := ev.Data["pid"].(string)
				resolved[pid] = ev.Data
			}
		}
		ok := true
		for _, p := range g[1:] {
			r := resolved[p.Pid]
			rule, _ := r["rule"].(map[string]any)
			ok = ok && r != nil && r["by"] == "auto" && rule != nil && rule["kind"] == first.Rule.Kind && fmt.Sprint(rule["title"]) == first.Rule.Title
			t.Logf("40: %s (%s) → %v", p.Pid, p.ToolCall.Title, r)
		}
		what := "a command's"
		if first.Rule.Title == "" {
			what = "an edit's"
			product["an always on an edit is every edit (its rule names no title)"] = true
		}
		if len(g) >= 2 {
			product["the others of "+what+" rule are answered by it (by auto, with the rule)"] = ok
		}
		for _, p := range g {
			answered[p.Pid] = true
		}
		wider := 0
		for _, p := range waiting {
			if !answered[p.Pid] && resolved[p.Pid] != nil {
				wider++
			}
		}
		product["nothing outside "+what+" rule is answered by it"] = wider == 0
	}
	if edits := groups["edit\x00"]; len(edits) == 0 && slices.ContainsFunc(waiting, func(p rcPerm) bool { return p.ToolCall.Kind == "edit" }) {
		product["an edit's request declares its always kind-wide (no title in its rule)"] = false
	}
	e.rcAnswerAll(person, id, "allow_once")
	return finish()
}

// rcTurnRest waits for the end of the turn that began at event from, the
// person answering what is asked once; "" when it did not end within the
// cap or the time (it is then cancelled). Its stopReason otherwise.
func (e *realEnv) rcTurnRest(person, id string, from int, before realUsage, maxCalls int64, wall time.Duration) string {
	for deadline := time.Now().Add(wall); time.Now().Before(deadline); time.Sleep(time.Second) {
		for _, ev := range rcFrom(e.rcEvents(person, id), from) {
			if ev.Type == "turn.end" {
				s, _ := ev.Data["stopReason"].(string)
				return s
			}
		}
		if e.usage().Requests-before.Requests > maxCalls {
			break
		}
		e.rcAnswerAll(person, id, "allow_once")
	}
	e.d.Call(e.t, "POST", "/api/xbin/term/sessions/"+id+"/cancel", nil, e.as(person)...)
	return ""
}
