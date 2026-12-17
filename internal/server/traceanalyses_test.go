package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// covers D356 (stage B) — the analyses' routes over HTTP, live and ended:
// head's caps.analyse true for the session's person where xbind runs
// analyses, the list's offer, a start, its progress to the end, a stop
// (POST …/analyses/<aid>/stop), another person's 404 and an admin's 501 —
// the reads' own refusals —, and an ended session's analyses read through
// its history's routes (its program in trace mode reading what the live
// one kept).
func TestTraceAnalysesRoutes(t *testing.T) {
	bx, fake := realAgentBins(t)
	h, s := impServer(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := term.NewManager(root, nil)
	m.BxPath = bx
	closed := make(chan string, 8)
	m.OnChange = func(op, _, id, _ string) {
		if op == "close" {
			closed <- id
		}
	}
	turnEnd := make(chan string, 8)
	m.OnEvent = func(_ string, ev term.SessionEvent) {
		if ev.Type == agent.EvTurnEnd {
			turnEnd <- ev.ID
		}
	}
	s.Term, s.Hub = m, events.NewHub()
	xbinTerm(s)
	reg := agenttools.New("test")
	m.RegisterAnalystTools(reg)
	m.AgentTools = reg
	t.Cleanup(m.CloseTraceReaders)
	t.Cleanup(m.CloseAnalyses)
	golden, _ := filepath.Abs("../../sdk/acp/testdata/trace/golden.json")
	m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fake, "--trace=" + golden}})
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	alice, bob, dave := s.Auth.NewSession("alice", ""), s.Auth.NewSession("bob", ""), s.Auth.NewSession("dave", "")
	call := func(method, path, body, sid string) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie(method, "/api/xbin"+path, body, sid))
		var v map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	c, info := call("POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"xbin"}`, alice)
	if c != 200 {
		t.Fatalf("open: %d %v", c, info)
	}
	id := info["id"].(string)
	base := "/term/sessions/" + id + "/trace"
	var head map[string]any
	deadline := time.Now().Add(10 * time.Second)
	for c, head = call("GET", base+"/head", "", alice); c != 200 && time.Now().Before(deadline); c, head = call("GET", base+"/head", "", alice) {
		time.Sleep(50 * time.Millisecond)
	}
	if caps, _ := head["caps"].(map[string]any); c != 200 || caps["analyse"] != true {
		t.Fatalf("head: %d %v", c, head)
	}
	if c, page := call("GET", base+"/analyses", "", alice); c != 200 || page["offer"] == nil {
		t.Fatalf("analyses: %d %v", c, page)
	}
	const why = `{"kind":"why","target":{"call":12},"question":"Why did it read that?"}`
	if c, v := call("POST", base+"/analyses", why, bob); c != 404 || v["code"] != tracewire.NotFound {
		t.Errorf("another person's start: %d %v", c, v)
	}
	if c, v := call("POST", base+"/analyses", why, dave); c != 501 || v["code"] != tracewire.Unsupported {
		t.Errorf("an admin's start: %d %v", c, v)
	}
	if c, v := call("GET", base+"/analyses", "", dave); c != 501 {
		t.Errorf("an admin's list: %d %v", c, v)
	}
	wait := func(base, aid string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			c, a := call("GET", base+"/analyses/"+aid, "", alice)
			if c != 200 {
				t.Fatalf("analysis: %d %v", c, a)
			}
			if a["status"] != "running" {
				return a
			}
			if time.Now().After(deadline) {
				t.Fatalf("still running: %v", a)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	c, started := call("POST", base+"/analyses", why, alice)
	if c != 200 || started["status"] != "running" || started["budget"] == nil {
		t.Fatalf("start: %d %v", c, started)
	}
	done := started["id"].(string)
	if a := wait(base, done); a["status"] != "done" || a["rounds"] != float64(2) {
		t.Fatalf("the analysis: %v", a)
	}
	c, started = call("POST", base+"/analyses", `{"kind":"why","target":{"call":12},"question":"Why, slowly?"}`, alice)
	if c != 200 {
		t.Fatalf("start: %d %v", c, started)
	}
	slow := started["id"].(string)
	time.Sleep(200 * time.Millisecond)
	if c, v := call("POST", base+"/analyses/"+slow+"/stop", "", bob); c != 404 {
		t.Errorf("another person's stop: %d %v", c, v)
	}
	if c, v := call("POST", base+"/analyses/"+slow+"/stop", "", alice); c != 200 || v["status"] != "stopped" {
		t.Fatalf("stop: %d %v", c, v)
	}

	// ended: its history's routes read what its program kept
	if c, v := call("POST", "/term/sessions/"+id+"/prompt", `{"text":"hello"}`, alice); c != 200 {
		t.Fatalf("prompt: %d %v", c, v)
	}
	select {
	case <-turnEnd:
	case <-time.After(10 * time.Second):
		t.Fatal("the turn didn't end")
	}
	m.Kill(id)
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("the session didn't close")
	}
	hist := m.ListHistory(term.OwnHistory("alice"), "apps/x", nil)
	if len(hist) != 1 {
		t.Fatalf("history: %+v", hist)
	}
	state := filepath.Join(term.HomeDir(root, "alice"), ".local", "state", "xbin-agent")
	if err := os.WriteFile(filepath.Join(state, hist[0].ACPSessionID+".db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(state, hist[0].ACPSessionID+".analyses.json")); err != nil || !strings.Contains(string(b), done) {
		t.Fatalf("not kept by the session's program: %v %s", err, b) // (the scripted agent keeps them beside its database)
	}
	hbase := "/agent/history/" + hist[0].ID + "/trace"
	m.CloseAnalyses() // (forgets nothing: an ended one stays in memory a while)
	c, page := call("GET", hbase+"/analyses", "", alice)
	items, _ := page["items"].([]any)
	found := false
	for _, it := range items {
		found = found || it.(map[string]any)["id"] == done
	}
	if c != 200 || !found {
		t.Fatalf("the ended session's analyses: %d %v", c, page)
	}
	if c, a := call("GET", hbase+"/analyses/"+done, "", alice); c != 200 || !strings.Contains(mustMarshal(a), "claims") {
		t.Fatalf("the ended session's analysis: %d %v", c, a)
	}
	if c, v := call("GET", hbase+"/analyses", "", bob); c != 403 && c != 404 {
		t.Errorf("another person's history: %d %v", c, v)
	}
}

func mustMarshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
