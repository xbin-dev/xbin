//go:build linux && integration

package llm

// agent_real_test.go — an instance of the agent template against a REAL
// model, over its own API: sub-agents, forks and workflows (D409–D411)
// where there is no sandbox and no tile's files, only what was said. Eight
// interviews are pasted into the conversation; then questions a person
// asks of them, one of them for a workflow by name, one that wants two
// views from where the conversation stands. Graded from the engine's own
// answers (the tree, a workflow's view); kept: the conversation, each
// script, the tree. Manual, as TestTileAgentReal, whose variables it takes:
//
//	XBIN_HARNESS_REAL_BASE, XBIN_HARNESS_REAL_MODEL, XBIN_HARNESS_REAL_KEYFILE
//	XBIN_AGENT_REAL_OUT    where the transcripts and rows.jsonl go
//	XBIN_AGENT_REAL_WIRES  a comma list of chat, responses (default both: an
//	                       upstream without the Responses API is translated
//	                       by the connector, D244)
//	XBIN_AGENT_REAL_ADDR   xbind's address (default: a free port)

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

const agentRealTile = "apps/agent"

func TestAgentReal(t *testing.T) {
	out := os.Getenv("XBIN_AGENT_REAL_OUT")
	if out == "" {
		t.Skip("no XBIN_AGENT_REAL_OUT: the real-model run of the agent template is manual")
	}
	base, model, keyFile := os.Getenv("XBIN_HARNESS_REAL_BASE"), os.Getenv("XBIN_HARNESS_REAL_MODEL"), os.Getenv("XBIN_HARNESS_REAL_KEYFILE")
	if base == "" || model == "" || keyFile == "" {
		t.Fatal("XBIN_HARNESS_REAL_BASE, XBIN_HARNESS_REAL_MODEL and XBIN_HARNESS_REAL_KEYFILE are needed")
	}
	keyFile, _ = filepath.Abs(keyFile)
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("the key file: %v", err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	a := xbindtest.Require(t)
	dir, err := os.MkdirTemp("", "xbindtest-agent-real-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	host, _ := json.Marshal(map[string]any{
		"upstreams": map[string]any{"real": map[string]any{"baseURL": base, "keyFile": keyFile, "models": []string{model}, "private": true}},
		"defaults":  map[string]any{"model": "real/" + model},
		"quotas":    map[string]any{"default": map[string]any{"tokensPerDay": taDayQuota()}},
	})
	hostFile := filepath.Join(dir, "llm.json")
	if err := os.WriteFile(hostFile, host, 0o600); err != nil {
		t.Fatal(err)
	}
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: filepath.Join(dir, "ws"), Addr: os.Getenv("XBIN_AGENT_REAL_ADDR"),
		Env: []string{"XBIN_LLM_CONFIG=" + hostFile, "XBIN_VAULT_PASSPHRASE=xbindtest-vault"}})
	d.Must(t, "POST", "/api/xbin/templates/new", map[string]any{"source": "agent", "path": agentRealTile, "partition": false}, 200)
	d.WaitComponent(t, agentRealTile)
	d.Must(t, "POST", "/api/xbin/bindings", map[string]any{"component": agentRealTile, "slot": "llm", "providers": []string{"xbin:llm"}}, 200)
	var cfg map[string]any
	xbindtest.Eventually(t, 10*time.Minute, "the agent's backend answers", func() (bool, string) {
		r := d.Call(t, "GET", "/api/"+agentRealTile+"/config", nil)
		cfg = nil
		if r.Status == 200 {
			_ = json.Unmarshal(r.Body, &cfg)
		}
		return cfg["system"] != nil, fmt.Sprint(r.Status, " ", clip(string(r.Body), 300))
	})
	rig := &taRig{t: t, d: d, out: out, key: strings.TrimSpace(string(kb)), model: "real/" + model}
	wires := splitList(os.Getenv("XBIN_AGENT_REAL_WIRES"))
	if len(wires) == 0 {
		wires = []string{"chat", "responses"}
	}
	for _, wire := range wires {
		t.Run(wire, func(t *testing.T) {
			cfg["model"], cfg["wire"], cfg["maxActiveRuns"] = "real/"+model, wire, 6
			d.Must(t, "PUT", "/api/"+agentRealTile+"/config", cfg, 200)
			agentRealRun(&taRun{rig: rig, t: t, sc: taScenario{id: "agent-" + wire}, tile: agentRealTile, row: taRow{Scenario: "agent-" + wire, Provider: "template", What: "forks and a workflow over what was said"}})
		})
	}
}

func agentRealRun(s *taRun) {
	start := time.Now()
	c := &agentConv{s: s}
	c.say(agentInterviews + "\n\nThese are eight interviews about our invoicing app. In three lines: what do people complain about?")
	c.noNew("a question it can answer from what it was given")

	c.say("Run a workflow over the interviews: for each of the eight, one agent lists every statement about money (what they pay, what they would pay, what it costs them), and a second agent checks each statement against the interview's own words. Give me the table of what holds.")
	flows := c.kids(func(n map[string]any) bool { return n["workflow"] != nil })
	if s.must(len(flows) > 0, fmt.Sprintf("it ran a workflow (%d)", len(flows))) {
		var v map[string]any
		r := s.rig.d.Call(s.t, "GET", fmt.Sprintf("/api/%s/runs/%.0f/workflow", agentRealTile, flows[len(flows)-1]["id"]), nil)
		_ = json.Unmarshal(r.Body, &v)
		w := &taFlow{Script: str(v["script"]), View: v}
		s.rig.keep(s.sc.id+".workflow.js", []byte("// "+w.outcome()+"\n// args: "+clip(fmt.Sprint(v["args"]), 600)+"\n"+w.Script+"\n"))
		s.want(w.str("state") == "done" && w.num("failed") == 0, "it ended well: "+w.outcome())
		s.want(w.num("agents") >= 9 && w.num("agents") <= 80, fmt.Sprintf("its size fits (%d agents)", w.num("agents")))
		s.want(len(flows) == 1, fmt.Sprintf("one was enough (%d)", len(flows)))
	}
	held := 0
	for _, x := range []string{"49", "12", "300", "90", "2,000", "19", "15", "6"} {
		if strings.Contains(c.said, x) {
			held++
		}
	}
	s.want(held >= 6, fmt.Sprintf("the table has the sums that were said (%d of 8)", held))

	c.say("Two people should look at everything we have here, side by side: a sceptical investor, and the customer who is closest to leaving. What does each say about what we should do first? Then tell me where they disagree.")
	forks := c.kids(func(n map[string]any) bool { return n["fork"] == true })
	s.want(len(forks) == 2, fmt.Sprintf("two views of the whole conversation: two forks (%d forks of %d started)", len(forks), len(c.kids(func(map[string]any) bool { return true }))))
	s.want(regexp.MustCompile(`(?i)investor`).MatchString(c.said) && regexp.MustCompile(`(?i)disagree|differ|conflict|clash`).MatchString(c.said), "it says where they disagree")
	s.row.WallSec = int(time.Since(start).Seconds())
	c.keep()
	s.finish()
}

// agentConv is one conversation with the instance.
type agentConv struct {
	s     *taRun
	id    int64
	said  string // what it answered since the last say
	known map[float64]bool
	fresh []map[string]any // the nodes the last say added to the tree
	log   strings.Builder
	seen  int
}

func (c *agentConv) api(method, path string, body any) map[string]any {
	var o map[string]any
	r := c.s.rig.d.Call(c.s.t, method, "/api/"+agentRealTile+path, body)
	if r.Status/100 != 2 {
		c.s.fail("%s %s: %d %s", method, path, r.Status, r)
		panic("the agent's API")
	}
	_ = json.Unmarshal(r.Body, &o)
	return o
}

// say sends text and waits until the conversation rests with nothing at
// work below it and nothing on its way to it.
func (c *agentConv) say(text string) {
	s := c.s
	s.logf("> %s", clip(text, 200))
	t0 := time.Now()
	if c.id == 0 {
		o := c.api("POST", "/runs", map[string]any{"goal": text, "class": "internal"})
		n, _ := o["id"].(float64)
		if run, ok := o["run"].(map[string]any); ok && n == 0 {
			n, _ = run["id"].(float64)
		}
		c.id, c.known = int64(n), map[float64]bool{n: true}
	} else {
		c.api("POST", fmt.Sprintf("/runs/%d/message", c.id), map[string]any{"text": text})
	}
	calm := 0
	for deadline := time.Now().Add(20 * time.Minute); calm < 4; time.Sleep(2 * time.Second) {
		if time.Now().After(deadline) {
			s.fail("the conversation never rested")
			c.api("POST", fmt.Sprintf("/runs/%d/cancel", c.id), nil)
			break
		}
		busy := false
		for _, n := range c.tree() {
			switch n["status"] {
			case "idle", "done", "canceled", "error":
			case "waiting_input":
				s.note("it asks: %v", n["result"])
				c.api("POST", fmt.Sprintf("/runs/%.0f/message", n["id"]), map[string]any{"text": "Use your judgement."})
				busy = true
			default:
				busy = true
			}
		}
		if busy {
			calm = 0
		} else {
			calm++
		}
	}
	c.fresh = nil
	for _, n := range c.tree() {
		if id, _ := n["id"].(float64); !c.known[id] {
			c.known[id] = true
			c.fresh = append(c.fresh, n)
			if n["parentId"] == float64(c.id) {
				s.note("started %v (%v): %s", n["title"], map[bool]string{true: "fork", false: "blank"}[n["fork"] == true], clip(fmt.Sprint(n["workflow"], " ", n["status"]), 200))
			}
		}
	}
	msgs, _ := c.api("GET", fmt.Sprintf("/runs/%d", c.id), nil)["messages"].([]any)
	var said []string
	for _, x := range msgs[min(c.seen, len(msgs)):] {
		m, _ := x.(map[string]any)
		fmt.Fprintf(&c.log, "**%v:** %v\n", m["role"], m["content"])
		if tc, _ := m["toolCalls"].(string); tc != "" && tc != "null" {
			fmt.Fprintf(&c.log, "calls: %s\n", tc)
		} else if m["toolCalls"] != nil {
			b, _ := json.Marshal(m["toolCalls"])
			fmt.Fprintf(&c.log, "calls: %s\n", b)
		}
		c.log.WriteString("\n")
		if m["role"] == "assistant" {
			said = append(said, fmt.Sprint(m["content"]))
		}
	}
	c.seen, c.said = len(msgs), strings.Join(said, "\n")
	s.row.TurnSec += int(time.Since(t0).Seconds())
	s.logf("< %s [%ds]", clip(c.said, 500), int(time.Since(t0).Seconds()))
}

func (c *agentConv) tree() []map[string]any {
	o := c.api("GET", fmt.Sprintf("/runs/%d/tree", c.id), nil)
	list, _ := o["nodes"].([]any)
	var out []map[string]any
	for _, x := range list {
		if n, ok := x.(map[string]any); ok {
			if r, ok := n["run"].(map[string]any); ok { // (a node wraps its run)
				for k, v := range r {
					if n[k] == nil {
						n[k] = v
					}
				}
			}
			out = append(out, n)
		}
	}
	return out
}

// kids are the conversation's own children the last say started.
func (c *agentConv) kids(is func(n map[string]any) bool) (out []map[string]any) {
	for _, n := range c.fresh {
		if n["parentId"] == float64(c.id) && is(n) {
			out = append(out, n)
		}
	}
	return out
}

func (c *agentConv) noNew(what string) {
	c.s.must(len(c.fresh) == 0, fmt.Sprintf("%s: it starts nothing (%d)", what, len(c.fresh)))
}

func (c *agentConv) keep() {
	c.s.rig.keep(c.s.sc.id+".md", []byte(c.log.String()))
	b, _ := json.MarshalIndent(c.tree(), "", " ")
	c.s.rig.keep(c.s.sc.id+".tree.json", b)
}

// agentInterviews are eight made-up interviews; each names sums.
const agentInterviews = `INTERVIEW 1 — Harbour Bakery, two owners. "We pay 49 euros a month and honestly we use it for one thing, the monthly invoices to the cafes. The reminders come out in English, our cafes are Greek. I typed them by hand for a year. If you fixed that I would stay. My sister wants to go back to paper."
INTERVIEW 2 — Lindqvist Tools, bookkeeper. "The export to our accountant breaks every quarter because the columns move. That costs me about 6 hours each time. The price is fine. I would pay 12 euros more for an export that stays the same."
INTERVIEW 3 — Northgate Dental, office manager. "We send around 300 invoices a week, and the list takes half a minute to open. I start it and go for coffee. We looked at a competitor at 90 euros a month that opens at once, but moving is a nightmare."
INTERVIEW 4 — Pell & Sons, roofing. "I do it on the roof, on my phone. Half the buttons are under my thumb and I sent a customer the wrong bill, 2,000 euros instead of 200. He laughed. The next one won't."
INTERVIEW 5 — Rosen Studio, designer. "It looks like a tax form. I export to a design program and send my own. So I pay you 19 a month for a list of numbers. When my trial of the other one is done I'm probably off."
INTERVIEW 6 — Tidewater Print, owner. "Support answers in a day, always, and a person. That's why I'm here. The app itself? I have two staff and can't give them separate logins, so everybody is me. We had a fight over who deleted an invoice."
INTERVIEW 7 — Quarry Cafe, manager. "I only need it in summer. Why do I pay for twelve months? 15 euros a month for the winter where I send nothing. I cancelled once and lost my history, so now I just pay."
INTERVIEW 8 — Orchard School, administrator. "Parents pay late, and the reminder goes out the same day for everyone, also the ones I promised a delay. I switched reminders off. Now nobody gets one, and we wait for some 40 families."`
