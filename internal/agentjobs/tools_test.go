package agentjobs

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

func toolNames(t *testing.T, reg *agenttools.Registry, s agenttools.Session) []string {
	t.Helper()
	raw, rerr := reg.Serve(context.Background(), s, "tools/list", nil)
	if rerr != nil {
		t.Fatal(rerr)
	}
	var out struct{ Tools []struct{ Name string } }
	_ = json.Unmarshal(raw, &out)
	var names []string
	for _, x := range out.Tools {
		names = append(names, x.Name)
	}
	return names
}

func callTool(t *testing.T, reg *agenttools.Registry, s agenttools.Session, name string, args any) (string, bool, map[string]any) {
	t.Helper()
	a, _ := json.Marshal(args)
	p, _ := json.Marshal(map[string]any{"name": name, "arguments": json.RawMessage(a)})
	raw, rerr := reg.Serve(context.Background(), s, "tools/call", p)
	if rerr != nil {
		t.Fatal(rerr)
	}
	var out struct {
		Content           []struct{ Text string }
		IsError           bool
		StructuredContent map[string]any
	}
	_ = json.Unmarshal(raw, &out)
	return out.Content[0].Text, out.IsError, out.StructuredContent
}

// covers D346 — the door's schedule tools: offered to an xbin Agent session
// with the tile API that is neither a scheduled run nor a sub-agent, while
// the workspace's switch is on; schedule_propose stores a proposal that runs
// nothing and says the person must enable it; schedule_list and
// schedule_remove see this person's jobs on this tile only.
func TestDoorTools(t *testing.T) {
	r := newRig(t)
	reg := agenttools.New("test")
	Register(reg, func() *Service { return r.s }, r.serve) // the job routes, served as the session's principal (as server.ServeAPIAs)
	tok := func() (auth.Principal, bool) { return aliceTerminal, true }
	ses := agenttools.Session{ID: "s7", Tile: "apps/cal", Person: "alice", Provider: "xbin", API: true, Principal: tok}
	sched := []string{"schedule_propose", "schedule_list", "schedule_remove"}
	if got := toolNames(t, reg, ses); !slices.Equal(got, sched) {
		t.Fatalf("offered %v", got)
	}
	for what, s := range map[string]agenttools.Session{
		"another coding agent":  {ID: "s8", Tile: "apps/cal", Person: "alice", Provider: "claude", API: true, Principal: tok},
		"a scheduled run":       {ID: "s9", Tile: "apps/cal", Person: "alice", Provider: "xbin", API: true, Job: "abc", Principal: tok},
		"a sub-agent":           {ID: "s10", Tile: "apps/cal", Person: "alice", Provider: "xbin", API: true, Parent: "s7", Principal: tok},
		"a session without API": {ID: "s11", Tile: "apps/cal", Person: "alice", Provider: "xbin"},
		"the root token's":      {ID: "s12", Tile: "apps/cal", Person: "owner", Provider: "xbin", API: true, Principal: func() (auth.Principal, bool) { return auth.Principal{Component: "apps/cal", Via: "terminal"}, true }},
		"an ended token":        {ID: "s13", Tile: "apps/cal", Person: "alice", Provider: "xbin", API: true, Principal: func() (auth.Principal, bool) { return auth.Principal{}, false }},
		"another tile's token":  {ID: "s14", Tile: "apps/cal", Person: "alice", Provider: "xbin", API: true, Principal: func() (auth.Principal, bool) { return otherTerminal, true }},
	} {
		if got := toolNames(t, reg, s); len(got) != 0 {
			t.Errorf("%s is offered %v", what, got)
		}
		if _, isErr, _ := callTool(t, reg, s, "schedule_propose", map[string]any{"name": "x", "cadence": "@daily", "prompt": "p"}); !isErr {
			t.Errorf("%s proposed", what)
		}
	}
	raw, _ := reg.Serve(context.Background(), ses, "initialize", nil)
	if !strings.Contains(string(raw), "you can only propose one") || !strings.Contains(string(raw), "The person enables it themselves") {
		t.Fatalf("instructions: %s", raw)
	}

	text, isErr, st := callTool(t, reg, ses, "schedule_propose", map[string]any{"name": "Nightly deps", "cadence": "0 9 * * *", "prompt": "check the deps\nand report", "deployment": "dev"})
	if isErr || !strings.Contains(text, "runs NOTHING yet") || !strings.Contains(text, "alice must enable it themselves") || !strings.Contains(text, "every day at 09:00") || !strings.Contains(text, "xbin-job:") {
		t.Fatalf("propose: %v %s", isErr, text)
	}
	job := st["job"].(map[string]any)
	id := job["id"].(string)
	v := r.job("alice", id)
	if v.State != StateProposed || v.By != ByAgent || v.ProposedIn != "s7" || v.Deployment != "dev" || v.Next != "" || !v.NeedsYou {
		t.Fatalf("the proposal: %+v", v)
	}
	r.advance(25 * time.Hour)
	if len(r.ses.opened()) != 0 {
		t.Fatal("a proposal ran")
	}
	if text, isErr, _ := callTool(t, reg, ses, "schedule_propose", map[string]any{"name": "x", "cadence": "@every 1m", "prompt": "p"}); !isErr || !strings.Contains(text, "15 minutes") {
		t.Fatalf("too often: %s", text)
	}
	if _, isErr, _ := callTool(t, reg, ses, "schedule_propose", map[string]any{"name": "x", "cadence": "@daily", "prompt": "p", "state": "on"}); !isErr {
		t.Fatal("an unknown argument was taken")
	}
	// another person's job on the tile, and alice's on another tile: not listed, not removable
	bobs, _ := r.s.Create("bob", "apps/cal", Spec{Name: "bob's", Cadence: "@daily", Prompt: "p"}, StateOff, ByPerson, "")
	elsewhere, _ := r.s.Create("alice", "apps/b", Spec{Name: "elsewhere", Cadence: "@daily", Prompt: "p"}, StateOff, ByPerson, "")
	text, _, st = callTool(t, reg, ses, "schedule_list", map[string]any{})
	if n := len(st["jobs"].([]any)); n != 1 || !strings.Contains(text, id) || !strings.Contains(text, "proposed") {
		t.Fatalf("list: %d %s", n, text)
	}
	for _, other := range []string{bobs.ID, elsewhere.ID} {
		if _, isErr, _ := callTool(t, reg, ses, "schedule_remove", map[string]any{"id": other}); !isErr {
			t.Fatalf("removed %s", other)
		}
	}
	if text, isErr, _ := callTool(t, reg, ses, "schedule_remove", map[string]any{"id": "xbin-job:" + id}); isErr || !strings.Contains(text, "Removed") {
		t.Fatalf("remove: %s", text)
	}
	// the workspace's switch off: no tools
	r.w.set(func(w *world) { w.on = false })
	if got := toolNames(t, reg, ses); len(got) != 0 {
		t.Fatalf("switched off, offered %v", got)
	}
}
