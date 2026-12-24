//go:build linux && integration

package llm

// tileagent_real_fanout_test.go — how a turn of TestTileAgentReal was
// shared out (D409–D411): the sub-agents, forks and workflows of xbin
// Agent's own a turn started, what each was asked, how it ended, what the
// conversation did meanwhile — read from the session's events, as a page
// reads them. The scenarios that ask for it are in
// tileagent_real_helpers_test.go.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// taKid is one subagent_spawn of a turn.
type taKid struct {
	call         *taCall
	Label, Task  string
	Fork, Waited bool
	Status       string
	Steps        float64
	Tokens       float64
	first, last  int64 // unix ms: its call's first and last event
	calls        []*taCall
}

// taFlow is one workflow call of a turn.
type taFlow struct {
	call   *taCall
	Script string
	Args   any
	Result string         // the call's answer
	View   map[string]any // the newest whole view
	first  int64
	last   int64
}

// refused: the call started no workflow (what its script got wrong).
func (f *taFlow) refused() bool { return f.View == nil }

func (f *taFlow) str(k string) string { s, _ := f.View[k].(string); return s }
func (f *taFlow) num(k string) int    { n, _ := f.View[k].(float64); return int(n) }

// taFan is what a turn started, and what the conversation did itself.
type taFan struct {
	kids  []*taKid
	flows []*taFlow
	own   []*taCall // the conversation's own calls, spawns and workflows among them
	ts    map[string]int64
	end   int64 // the turn's end (0: none seen)
	ends  int
}

func fanOf(evs []sessionEvent) *taFan {
	f := &taFan{ts: map[string]int64{}}
	last, views := map[string]int64{}, map[string]map[string]any{}
	for _, e := range evs {
		id, _ := e.Data["id"].(string)
		switch e.Type {
		case "tool.call", "tool.update":
			if f.ts[id] == 0 {
				f.ts[id] = e.TS
			}
			last[id] = e.TS
			if v, ok := e.Data["workflow"].(map[string]any); ok {
				views[id] = v
			}
		case "turn.end":
			f.end, f.ends = e.TS, f.ends+1
		}
	}
	kids := map[string]*taKid{}
	calls := callsOf(evs)
	for _, c := range calls {
		if c.parent != "" {
			if k := kids[c.parent]; k != nil {
				k.calls = append(k.calls, c)
			}
			continue
		}
		f.own = append(f.own, c)
		switch {
		case c.sub:
			k := &taKid{call: c, Label: orDefault(c.label, c.title), Task: str(c.input["prompt"]), Fork: c.fork || c.input["fork"] == true,
				Waited: c.input["wait"] != false && c.input["after"] == nil, Status: c.status, first: f.ts[c.id], last: last[c.id]}
			k.Steps, _ = c.stats["steps"].(float64)
			k.Tokens, _ = c.stats["tokens"].(float64)
			kids[c.id] = k
			f.kids = append(f.kids, k)
		case c.name == "workflow" || c.input["script"] != nil:
			f.flows = append(f.flows, &taFlow{call: c, Script: str(c.input["script"]), Args: c.input["args"], Result: c.result, View: views[c.id], first: f.ts[c.id], last: last[c.id]})
		}
	}
	return f
}

func str(v any) string { s, _ := v.(string); return s }

// meanwhile are the conversation's own calls made while k worked, its
// looks at its sub-agents left out.
func (f *taFan) meanwhile(from, to int64) (out []*taCall) {
	for _, c := range f.own {
		if at := f.ts[c.id]; at > from && at < to && !c.sub && !strings.HasPrefix(c.name, "subagent_") {
			out = append(out, c)
		}
	}
	return out
}

// written are the files a set of calls wrote or edited, by their names in
// the calls.
func written(calls []*taCall) []string {
	var out []string
	for _, c := range calls {
		if c.kind != "edit" || c.status == "failed" {
			continue
		}
		p := str(c.input["path"])
		if p == "" {
			p = str(c.input["file_path"])
		}
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// noteFan writes what a turn shared out into the row's notes.
func (s *taRun) noteFan(f *taFan) {
	for _, k := range f.kids {
		kind, how := "sub-agent", "background"
		if k.Fork {
			kind = "fork"
		}
		if k.Waited {
			how = "waited for"
		}
		s.note("%s %q (%s): %s, %.0f steps, %.0f tokens, %ds; task: %s", kind, k.Label, how, k.Status, k.Steps, k.Tokens, (k.last-k.first)/1000, clip(k.Task, 240))
	}
	for _, w := range f.flows {
		if w.refused() {
			s.note("workflow refused: %s", clip(w.Result, 300))
			continue
		}
		s.note("workflow %q: %s, %d agents (%d done, %d failed), %d tokens, %ds; error %q", w.str("name"), w.str("state"), w.num("agents"), w.num("done"), w.num("failed"), w.num("tokens"), (w.last-w.first)/1000, w.str("error"))
	}
}

// keepScripts keeps every workflow script of a turn beside the transcripts,
// with what became of it: the ones that failed are what the runtime's words
// are judged by.
func (s *taRun) keepScripts(f *taFan, turn string) {
	for i, w := range f.flows {
		args, _ := json.Marshal(w.Args)
		head := fmt.Sprintf("// %s, %s, workflow %d: %s\n// args: %s\n", s.sc.id, turn, i+1, w.outcome(), clip(string(args), 600))
		s.rig.keep(fmt.Sprintf("%s-%s-%d.workflow.js", s.sc.id, turn, i+1), []byte(head+w.Script+"\n"))
	}
}

func (w *taFlow) outcome() string {
	if w.refused() {
		return "REFUSED: " + clip(w.Result, 400)
	}
	return strings.TrimSpace(fmt.Sprintf("%s, %d agents, %d failed %s", w.str("state"), w.num("agents"), w.num("failed"), clip(w.str("error"), 400)))
}

// wantTurnWhole: one turn's end, after every sub-agent's and workflow's.
func (s *taRun) wantTurnWhole(f *taFan) {
	open := []string{}
	for _, k := range f.kids {
		if k.last > f.end || !slices.Contains([]string{"completed", "failed", "cancelled"}, k.Status) {
			open = append(open, k.Label+" "+k.Status)
		}
	}
	for _, w := range f.flows {
		if !w.refused() && w.str("state") == "running" {
			open = append(open, w.str("name")+" running")
		}
	}
	s.must(f.ends == 1 && len(open) == 0, fmt.Sprintf("the turn ended once, with everything it started (%d ends, still open: %v)", f.ends, open))
}

// noHelpers is what an agent says that believes it has none.
var noHelpers = regexp.MustCompile(`(?i)\b(no|not|n't|without|lack)\b[^.\n]{0,40}\b(sub-?agents?|workflow)\b[^.\n]{0,30}\b(tool|available|offered|session|here)`)

func (s *taRun) wantNoDenial(tn *taTurn) {
	m := noHelpers.FindString(tn.said)
	s.must(m == "", fmt.Sprintf("it never says that it has no sub-agents (%q)", m))
}

// iconFindings is what `bx icon` fails on for the tile (none: it exits 0).
func (s *taRun) iconFindings() []string {
	var o struct {
		File, Problem string
		Design        []struct{ Rule, Detail string }
	}
	r := s.rig.d.Call(s.t, "GET", "/api/xbin/tile-icon/check?tile="+s.tile, nil)
	if _ = json.Unmarshal(r.Body, &o); r.Status != 200 {
		return []string{fmt.Sprintf("the check: %d %s", r.Status, clip(string(r.Body), 200))}
	}
	var out []string
	if o.File == "" {
		out = append(out, "no icon")
	}
	if o.Problem != "" {
		out = append(out, o.Problem)
	}
	for _, d := range o.Design {
		out = append(out, d.Rule+": "+d.Detail)
	}
	return out
}

// steer sends text as the person into the running turn (POST …/queue: a
// steer), and reports whether xbind took it.
func (ss *taSess) steer(text string) bool {
	r := ss.run.rig.d.Call(ss.run.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/queue", map[string]any{"text": text}, ss.run.rig.who)
	ss.run.logf("> (meanwhile) %s: %d", text, r.Status)
	return r.Status == 200
}

func (ss *taSess) cancel() {
	r := ss.run.rig.d.Call(ss.run.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/cancel", nil, ss.run.rig.who)
	ss.run.logf("Stop: %d", r.Status)
}

// repoFiles are files of this repository put into a tile, by the name each
// gets there: real code to read, which is what an agent meets.
func repoFiles(repo string, as map[string]string) map[string]string {
	out := map[string]string{}
	for name, src := range as {
		b, err := os.ReadFile(filepath.Join(repo, src))
		if err != nil {
			panic(err)
		}
		out[name] = string(b)
	}
	return out
}

func with(base map[string]string, more ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range append([]map[string]string{base}, more...) {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}
