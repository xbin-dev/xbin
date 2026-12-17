package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// covers D354 — a route's read and request object: the query as the
// read's fields (integers as numbers, lists comma-separated, a part's
// hashes as h), n from the path, anything else left out; a bad value, a
// call or body without its n, an unknown read refused as the protocol says.
func TestTraceRequestFromRoute(t *testing.T) {
	mux := http.NewServeMux()
	var read string
	var req json.RawMessage
	var terr *tracewire.Error
	h := func(w http.ResponseWriter, r *http.Request) { read, req, terr = traceRequest(r) }
	for _, p := range []string{"GET /s/{id}/trace/{read}", "GET /s/{id}/trace/call/{n}", "GET /s/{id}/trace/body/{n}",
		"GET /s/{id}/trace/analyses/{aid}", "POST /s/{id}/trace/analyses"} {
		mux.HandleFunc(p, h)
	}
	for _, c := range []struct {
		method, path, body string
		read, req, code    string
	}{
		{"GET", "/s/1/trace/head?from=3", "", "head", "", ""},
		{"GET", "/s/1/trace/calls?from=10&limit=50&fields=run,at,,cached&junk=1", "", "calls", `{"fields":["run","at","cached"],"from":10,"limit":50}`, ""},
		{"GET", "/s/1/trace/call/12?from=4", "", "call", `{"from":4,"n":12}`, ""},
		{"GET", "/s/1/trace/body/3?offset=100&limit=200&wire=upstream", "", "body", `{"limit":200,"n":3,"offset":100,"wire":"upstream"}`, ""},
		{"GET", "/s/1/trace/parts?h=aa,bb&offset=0&limit=10", "", "parts", `{"hashes":["aa","bb"],"limit":10,"offset":0}`, ""},
		{"GET", "/s/1/trace/steps?kinds=tool,compaction", "", "steps", `{"kinds":["tool","compaction"]}`, ""},
		{"GET", "/s/1/trace/search?q=a%2Cb&kinds=msg.user", "", "search", `{"kinds":["msg.user"],"q":"a,b"}`, ""},
		{"GET", "/s/1/trace/findings", "", "findings", `{}`, ""},
		{"GET", "/s/1/trace/analyses?limit=5", "", "analyses", `{"limit":5}`, ""},
		{"GET", "/s/1/trace/analyses/a7", "", "analysis", `{"id":"a7"}`, ""},
		{"POST", "/s/1/trace/analyses", `{"kind":"overview","target":{}}`, "analyse", `{"kind":"overview","target":{}}`, ""},
		{"GET", "/s/1/trace/calls?from=x", "", "", "", tracewire.BadRequest},
		{"GET", "/s/1/trace/call/0", "", "", "", tracewire.BadRequest},
		{"GET", "/s/1/trace/call/x", "", "", "", tracewire.BadRequest},
		{"GET", "/s/1/trace/call", "", "", "", tracewire.BadRequest},
		{"GET", "/s/1/trace/body", "", "", "", tracewire.BadRequest},
		{"GET", "/s/1/trace/analysis", "", "", "", tracewire.NotFound},
		{"GET", "/s/1/trace/nope", "", "", "", tracewire.NotFound},
		{"POST", "/s/1/trace/analyses", `[1]`, "", "", tracewire.BadRequest},
		{"POST", "/s/1/trace/analyses", strings.Repeat(" ", maxAnalyseBody) + `{}`, "", "", tracewire.BadRequest},
	} {
		read, req, terr = "", nil, nil
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		code := ""
		if terr != nil {
			code = terr.Code
		}
		if code != c.code || read != c.read || string(req) != c.req {
			t.Errorf("%s %s: %q %s %v, want %q %s %s", c.method, c.path, read, req, terr, c.read, c.req, c.code)
		}
	}
}

// goldenEngine is the engine trajectory's answers the scripted agent gives.
func goldenEngine(t *testing.T) map[string]json.RawMessage {
	b, err := os.ReadFile("../../sdk/acp/testdata/trace/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct{ Engine map[string]json.RawMessage }
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return g.Engine
}

// requiredFields are the fields shapes.json says every value of shape has.
func requiredFields(t *testing.T, shape string) []string {
	b, err := os.ReadFile("../../sdk/acp/testdata/trace/shapes.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Shapes map[string]struct {
			Fields []struct {
				Name     string
				Optional bool
			}
		}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range s.Shapes[shape].Fields {
		if !f.Optional {
			out = append(out, f.Name)
		}
	}
	if len(out) == 0 {
		t.Fatalf("shapes.json has no shape %s", shape)
	}
	return out
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// covers D354 — xbind's trace routes for a tile agent session, live and
// ended, over HTTP: the agent's answers relayed unchanged (each read's
// shape) but head's caps.analyse (xbind's own, D356), refusals as
// TraceErrors with their statuses, the analyses read under the same gate; another admin admitted as /events admits but given none of the capture (unsupported: the event log), a person
// without terminal level learning nothing, the history route in the
// history's own scope.
func TestTraceRoutes(t *testing.T) {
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
	t.Cleanup(m.CloseTraceReaders)
	golden, _ := filepath.Abs("../../sdk/acp/testdata/trace/golden.json")
	m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fake, "--trace=" + golden}})
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	alice, bob, dave := s.Auth.NewSession("alice", ""), s.Auth.NewSession("bob", ""), s.Auth.NewSession("dave", "")
	call := func(method, path, body, sid string) (int, []byte) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie(method, "/api/xbin"+path, body, sid))
		return w.Code, w.Body.Bytes()
	}
	c, b := call("POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"xbin"}`, alice)
	var info struct{ ID string }
	if c != 200 || json.Unmarshal(b, &info) != nil || info.ID == "" {
		t.Fatalf("open: %d %s", c, b)
	}
	id := info.ID
	base := "/term/sessions/" + id + "/trace"
	eng := goldenEngine(t)
	deadline := time.Now().Add(10 * time.Second)
	for c, b = call("GET", base+"/head", "", alice); c != 200 && time.Now().Before(deadline); c, b = call("GET", base+"/head", "", alice) {
		time.Sleep(50 * time.Millisecond) // the session is starting
	}
	// caps.analyse is xbind's own: no analyst is wired here, so none may start (D356)
	if c != 200 || !sameJSON(b, term.PatchCapsAnalyse(eng["head"], false)) {
		t.Fatalf("head: %d %.300s", c, b)
	}
	var head map[string]any
	_ = json.Unmarshal(b, &head)
	for _, f := range requiredFields(t, "Head") {
		if _, ok := head[f]; !ok {
			t.Errorf("head lacks %s", f)
		}
	}
	var calls map[string]json.RawMessage
	_ = json.Unmarshal(eng["call"], &calls)
	for path, want := range map[string]json.RawMessage{"/calls": eng["calls"], "/call/12": calls["12"], "/steps?from=1": eng["steps"],
		"/findings": eng["findings"], "/search?q=upload": eng["search"]} {
		if c, b := call("GET", base+path, "", alice); c != 200 || !sameJSON(b, want) {
			t.Errorf("%s: %d %.200s", path, c, b)
		}
	}
	refused := func(what string, c int, b []byte, status int, code string) {
		t.Helper()
		var e tracewire.Error
		if c != status || json.Unmarshal(b, &e) != nil || e.Code != code || e.Message == "" || e.Docs != traceDocs {
			t.Errorf("%s: %d %s, want %d %s", what, c, b, status, code)
		}
	}
	c, b = call("GET", base+"/call/99999", "", alice)
	refused("an unknown call", c, b, 404, tracewire.NotFound)
	c, b = call("GET", base+"/steps?from=x", "", alice)
	refused("a bad query", c, b, 400, tracewire.BadRequest)
	// the analyses (D356): read under the trace's gate — none kept by this agent, none offered (no analyst wired here)
	if c, b := call("GET", base+"/analyses", "", alice); c != 200 || string(b) != `{"from":0,"items":[],"next":null}` {
		t.Errorf("analyses: %d %s", c, b)
	}
	c, b = call("POST", base+"/analyses", `{"kind":"overview","target":{}}`, alice)
	refused("analyse", c, b, 501, tracewire.Unsupported)
	c, b = call("GET", base+"/analyses", "", dave)
	refused("analyses, another admin", c, b, 501, tracewire.Unsupported)
	c, b = call("GET", base+"/head", "", dave) // the route admits an admin's pass (as /events); the capture is alice's alone
	refused("another admin", c, b, 501, tracewire.Unsupported)
	c, b = call("GET", base+"/head", "", bob)
	refused("another person", c, b, 404, tracewire.NotFound)
	c, b = call("GET", "/term/sessions/nope/trace/head", "", alice)
	refused("an unknown session", c, b, 404, tracewire.NotFound)

	// ended: the same reads through its program in trace mode, in its history's scope
	if c, b := call("POST", "/term/sessions/"+id+"/prompt", `{"text":"hello"}`, alice); c != 200 {
		t.Fatalf("prompt: %d %s", c, b)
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
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, hist[0].ACPSessionID+".db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	hbase := "/agent/history/" + hist[0].ID + "/trace"
	c, b = call("GET", hbase+"/head", "", alice)
	var hh map[string]any
	if c != 200 || json.Unmarshal(b, &hh) != nil || hh["title"] != "trace mode: trace, llm: false" {
		t.Fatalf("an ended session's head: %d %.300s", c, b)
	}
	if c, b := call("GET", hbase+"/call/12", "", alice); c != 200 || !sameJSON(b, calls["12"]) {
		t.Errorf("an ended session's call: %d %.200s", c, b)
	}
	c, b = call("GET", hbase+"/head", "", bob)
	refused("history, no terminal level", c, b, 403, tracewire.Forbidden)
	c, b = call("GET", hbase+"/head", "", dave)
	refused("history, another admin (their own scope)", c, b, 404, tracewire.NotFound)
}
