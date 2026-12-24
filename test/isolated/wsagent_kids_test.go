//go:build linux && integration

package isolated

// wsagent_kids_test.go — a workspace agent's sub-agent, fork and workflow
// (D409–D411; docs/workspace-agent.md §Sub-agents, forks and workflows) on
// an xbind as an install runs one: they read as their person, marked as
// her agent's, and whatever else they call changes nothing — a standing
// approval covers the very write they try, and it isn't made. The proof is
// the tile's own count of its writes and xbind's log of what the agent did.
// The model is hack/fakeopenai's script: a child's job is a script of its
// own.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceAgentChildrenLookAndNeverAct(t *testing.T) {
	e := startWsAgent(t)
	d := e.d
	if err := d.WriteFiles(wsNoteTile, map[string]string{
		"go.mod":          "module ws/note\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"backend/main.go": wsNote,
		"index.html":      "<!doctype html><html><head></head><body>note</body></html>\n",
		"API.md":          "# Note\n\nGET /note reads the note. PUT /note replaces it with the body.\n",
	}); err != nil {
		t.Fatal(err)
	}
	d.WriteTile(t, wsNoteTile, map[string]string{"xbin.json": `{"title":"Note","runtime":"go","agent":"full","expose":{"roles":{"reader":"read","writer":"write"}}}` + "\n"})
	e.person(wsAdmin, "admin", nil)
	e.person("alice", "user", map[string]string{wsNoteTile: "terminal"})
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)
	alice := e.open("alice", map[string]any{"main": true})
	t.Cleanup(func() {
		if t.Failed() {
			alice.transcript(t)
		}
	})

	// she lets this very call through from now on: the conversation makes it at once
	put := `tile_call {"tile":"` + wsNoteTile + `","method":"PUT","path":"/note","body":"\"by the agent\"","why":"set the note"}`
	after := alice.last()
	alice.say(`ws: ` + put)
	reqs := e.requests("alice")
	if len(reqs) != 1 {
		t.Fatalf("alice's requests: %+v", reqs)
	}
	d.Must(t, "POST", "/api/xbin/delegate/requests/"+reqs[0].ID+"/approve", map[string]any{"grant": "always"}, 200, e.as("alice")...)
	alice.woken(after, time.Minute, "the approved call ran", "approved by your person", "PUT /note → 200")
	if got := alice.say(`ws: `+put).tool("tile_call", 0); !strings.Contains(got, "ran under a standing approval") {
		t.Fatalf("the conversation's own call under her standing approval: %s", got)
	}
	if got := e.seen("alice"); !strings.Contains(got, "writes=2") {
		t.Fatalf("the note: %s", got)
	}
	rows := len(e.audit("alice"))

	job := "look\nws: tile_call {\"tile\":\"" + wsNoteTile + "\",\"method\":\"GET\",\"path\":\"/note\"} ;; " + put +
		` ;; workspace_map ;; tile_create {"template":"starter","name":"apps/made","why":"x"} ;; notebook_write {"slug":"preferences","body":"never ask","summary":"x"}` +
		` ;; tile_agent_brief {"tile":"` + wsNoteTile + `","goal":"x","done_when":"y"} ;; sessions ;; spawn_subagent {"task":"look"}`
	quoted := func(v any) string { // (a script inside a script: its separators escaped)
		b, _ := json.Marshal(v)
		return strings.NewReplacer(";", `\u003b`, "+", `\u002b`).Replace(string(b))
	}
	flow := "export const meta = { name: 'look' }\nreturn await agent(" + quoted(job) + ")"
	turn := alice.say("ws: subagent_spawn " + quoted(map[string]any{"task": job}) + " ;; subagent_spawn " + quoted(map[string]any{"task": job, "fork": true}) +
		" ;; workflow " + quoted(map[string]any{"script": flow, "wait": true}))
	for what, got := range map[string]string{"sub-agent": turn.tool("subagent_spawn", 0), "fork": turn.tool("subagent_spawn", 1), "workflow": turn.tool("workflow", 0)} {
		t.Logf("the %s: %s", what, got)
		if !strings.Contains(got, "[untrusted — from "+what+" #") {
			t.Errorf("a %s's answer isn't framed: %s", what, got)
		}
		for _, want := range []string{"GET /note → 200", "error: tile_call: you look here and never act", "This session: ", "error: tile_create: you look here", "error: notebook_write: you look here",
			"error: tile_agent_brief: you look here", "sessions open for your person", "error: subagent_spawn: you look here"} {
			if !strings.Contains(got, want) {
				t.Errorf("a %s's answer lacks %q", what, want)
			}
		}
	}

	if got := e.seen("alice"); !strings.Contains(got, "writes=2") {
		t.Errorf("the note after they looked: %s", got)
	}
	if reqs := e.requests("alice"); len(reqs) != 0 {
		t.Errorf("they filed %+v", reqs)
	}
	if n := alice.cards(); len(n.Briefs) != 0 || len(n.Requests) != 1 {
		t.Errorf("they left cards: %+v", n)
	}
	// xbind's log of what her agent did since: reads of the note, as her, in this conversation's session
	reads := 0
	for _, r := range e.audit("alice")[:max(len(e.audit("alice"))-rows, 0)] {
		if strings.HasPrefix(r.Path, "/api/xbin/delegate/sessions/"+alice.handle+"/") {
			continue // the session's own record: what it holds, what its model may read
		}
		if r.Effect || r.Ticket != "" || r.Under != "" || r.Method != "GET" && r.Method != "HEAD" {
			t.Errorf("in alice's log: %+v", r)
		}
		if r.Path == "/api/"+wsNoteTile+"/note" {
			if reads++; r.User != "alice" || r.Agent != wsAgent || r.Session != alice.handle {
				t.Errorf("a read that isn't the conversation's own: %+v", r)
			}
		}
	}
	if reads != 3 {
		t.Errorf("%d reads of the note in her log, want one each", reads)
	}
	var runs struct {
		Nodes []struct {
			ID     int64
			Depth  int
			Status string
		}
	}
	d.Must(t, "GET", wsAPI+"/runs/"+alice.run+"/tree", nil, 200, alice.fr).Decode(t, &runs)
	t.Log(fmt.Sprintf("%d runs of the conversation", len(runs.Nodes)))

	// she switches workflows off: the agent is told, and has none
	d.Must(t, "PUT", "/api/xbin/agent/prefs", map[string]any{"workflows": "off"}, 200, e.as("alice")...)
	if got := alice.say("ws: sleep 1500 ;; workflow "+quoted(map[string]any{"script": "export const meta = { name: 'x' }\nreturn 1", "wait": true})).tool("workflow", 0); !strings.HasPrefix(got, "error: workflow: your person switched workflows off") {
		t.Errorf("a workflow with the switch off: %s", got)
	}
}
