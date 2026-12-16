package agentjobs

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// The principals the routes meet.
var (
	aliceSession = auth.Principal{UserID: "alice", User: &users.User{ID: "alice", Tiles: map[string]string{"apps/cal": "terminal"}}, Via: "session", Gen: "s.alice"}
	aliceDevice  = auth.Principal{UserID: "alice", User: aliceSession.User, Via: "device", DeviceID: "phone"}
	aliceApp     = auth.Principal{UserID: "alice", User: aliceSession.User, Via: "app"}
	bobSession   = auth.Principal{UserID: "bob", User: &users.User{ID: "bob", Tiles: map[string]string{"apps/cal": "terminal"}}, Via: "session"}
	// alice's shell's token, and her agent session's (the same principal: a terminal's token on its tile)
	aliceTerminal = auth.Principal{UserID: "alice", Component: "apps/cal", Via: "terminal", TermRef: "t1"}
	aliceAgentTok = auth.Principal{UserID: "alice", Component: "apps/cal", Via: "terminal", TermRef: "t2"}
	otherTerminal = auth.Principal{UserID: "alice", Component: "apps/b", Via: "terminal", TermRef: "t3"}
	calFrame      = auth.Principal{UserID: "alice", Component: "apps/cal", Via: "frame", Gen: "s.alice"}
	calInstance   = auth.Principal{Component: "apps/cal", Via: "instance"}
	viewAs        = auth.Principal{UserID: "alice", User: aliceSession.User, Via: "session", Impersonator: "admin"}
	wsAgent       = auth.Principal{UserID: "alice", User: aliceSession.User, Via: "delegate", Agent: "xbin/wsagent"}
	ownerToken    = auth.Principal{Owner: true, Via: "bearer"}
	ownerCookie   = auth.Principal{Owner: true, Via: "cookie"}
	devNoAuth     = auth.Principal{Owner: true, Via: "dev"}
	scheduled     = auth.Principal{UserID: "alice", User: aliceSession.User, Via: auth.ViaScheduled}
)

// mux is the job routes as the API mounts them (under /agent/jobs).
func (r *rig) mux() *http.ServeMux {
	mux := http.NewServeMux()
	for pat, h := range map[string]http.HandlerFunc{
		"GET /agent/jobs": r.s.APIList, "POST /agent/jobs": r.s.APICreate, "GET /agent/jobs/{id}": r.s.APIGet,
		"PATCH /agent/jobs/{id}": r.s.APIUpdate, "DELETE /agent/jobs/{id}": r.s.APIRemove, "POST /agent/jobs/{id}/on": r.s.APIOn,
		"POST /agent/jobs/{id}/off": r.s.APIOff, "POST /agent/jobs/{id}/run": r.s.APIRun,
	} {
		mux.HandleFunc(pat, h)
		mux.HandleFunc(strings.Replace(pat, " /", " /api/xbin/", 1), h) // (as ServeAPIAs hands them on: the door's tools)
	}
	return mux
}

// serve is server.ServeAPIAs for the door's tools: the route as p.
func (r *rig) serve(w http.ResponseWriter, req *http.Request, p auth.Principal) {
	r.mux().ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
}

func (r *rig) call(p auth.Principal, method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	mux := r.mux()
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req = req.WithContext(auth.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// covers D346 — enabling is a person's own act: every principal but a
// person's own signed-in session is refused POST /agent/jobs/<id>/on (and
// edit, off, run now), and the job stays a proposal; the person's own
// session — a browser's, the app's, a device's — enables it.
func TestEnableRefusesAllButThePerson(t *testing.T) {
	r := newRig(t)
	prop, err := r.s.Create("alice", "apps/cal", Spec{Name: "P", Cadence: "0 9 * * *", Prompt: "go"}, StateProposed, ByAgent, "s9")
	if err != nil {
		t.Fatal(err)
	}
	refused := map[string]auth.Principal{
		"a terminal's token": aliceTerminal, "an agent session's token": aliceAgentTok, "another tile's terminal": otherTerminal,
		"the tile's frame (a component)": calFrame, "the tile's backend": calInstance, "view-as": viewAs, "the workspace agent": wsAgent,
		"the owner token": ownerToken, "the owner's cookie": ownerCookie, "no-auth dev": devNoAuth, "a scheduled act": scheduled,
	}
	for _, path := range []string{"/on", "/run", "/off"} {
		for what, p := range refused {
			if code, out := r.call(p, "POST", "/agent/jobs/"+prop.ID+path, nil); code != 403 {
				t.Errorf("%s %s: %d %v", what, path, code, out)
			}
		}
	}
	for what, p := range refused {
		if code, _ := r.call(p, "PATCH", "/agent/jobs/"+prop.ID, map[string]any{"prompt": "rm -rf"}); code != 403 {
			t.Errorf("%s edited it: %d", what, code)
		}
	}
	// another person: not theirs (no such job)
	if code, _ := r.call(bobSession, "POST", "/agent/jobs/"+prop.ID+"/on", nil); code != 404 {
		t.Errorf("another person: %d", code)
	}
	if j := r.job("alice", prop.ID); j.State != StateProposed || j.Prompt != "go" {
		t.Fatalf("after the refusals: %+v", j)
	}
	// the person, in their own session: on, with their time zone (the job named none)
	code, out := r.call(aliceSession, "POST", "/agent/jobs/"+prop.ID+"/on", map[string]any{"timezone": "Europe/Warsaw"})
	if code != 200 || out["state"] != StateOn || out["timezone"] != "Europe/Warsaw" || out["next"] == nil {
		t.Fatalf("the person: %d %v", code, out)
	}
	for _, p := range []auth.Principal{aliceDevice, aliceApp} {
		if code, out := r.call(p, "POST", "/agent/jobs/"+prop.ID+"/off", nil); code != 200 || out["state"] != StateOff {
			t.Fatalf("%s off: %d %v", p.Via, code, out)
		}
		if code, out := r.call(p, "POST", "/agent/jobs/"+prop.ID+"/on", nil); code != 200 || out["state"] != StateOn {
			t.Fatalf("%s on: %d %v", p.Via, code, out)
		}
	}
	// a person who lost terminal level on the tile doesn't switch it on
	lost := aliceSession
	lost.User = &users.User{ID: "alice", Tiles: map[string]string{"apps/cal": "read"}}
	r.call(aliceSession, "POST", "/agent/jobs/"+prop.ID+"/off", nil)
	if code, out := r.call(lost, "POST", "/agent/jobs/"+prop.ID+"/on", nil); code != 403 || !strings.Contains(out["error"].(string), "no longer open a terminal") {
		t.Fatalf("lost access: %d %v", code, out)
	}
}

// covers D346 — a terminal's token (a shell's or an agent session's) lists
// its person's jobs on its tile, proposes one there and removes one there:
// exactly the door's tools, never more.
func TestTerminalTokenProposesOnly(t *testing.T) {
	r := newRig(t)
	code, out := r.call(aliceTerminal, "POST", "/agent/jobs", map[string]any{"name": "From bx", "cadence": "@daily", "prompt": "go"})
	if code != 200 || out["state"] != StateProposed || out["by"] != ByTerminal || out["tile"] != "apps/cal" || out["owner"] != "alice" {
		t.Fatalf("propose: %d %v", code, out)
	}
	id := out["id"].(string)
	for _, body := range []map[string]any{
		{"name": "x", "cadence": "@daily", "prompt": "go", "state": "on"},
		{"name": "x", "cadence": "@daily", "prompt": "go", "state": "off"},
		{"name": "x", "cadence": "@daily", "prompt": "go", "tile": "apps/b"},
	} {
		if code, out := r.call(aliceTerminal, "POST", "/agent/jobs", body); code != 403 {
			t.Errorf("%v: %d %v", body, code, out)
		}
	}
	if code, out := r.call(aliceTerminal, "GET", "/agent/jobs", nil); code != 200 || len(out["jobs"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, out)
	}
	if code, _ := r.call(aliceTerminal, "GET", "/agent/jobs?tile=apps/b", nil); code != 403 {
		t.Fatalf("another tile's list: %d", code)
	}
	if code, _ := r.call(otherTerminal, "GET", "/agent/jobs/"+id, nil); code != 404 {
		t.Fatalf("another tile's terminal read it: %d", code)
	}
	if code, _ := r.call(otherTerminal, "DELETE", "/agent/jobs/"+id, nil); code != 404 {
		t.Fatalf("another tile's terminal removed it: %d", code)
	}
	if code, _ := r.call(aliceAgentTok, "DELETE", "/agent/jobs/"+id, nil); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	// view-as reads; components, the workspace agent and the root token read nothing
	r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "mine", "cadence": "@daily", "prompt": "go"})
	if code, out := r.call(viewAs, "GET", "/agent/jobs", nil); code != 200 || len(out["jobs"].([]any)) != 1 {
		t.Fatalf("view-as: %d %v", code, out)
	}
	for what, p := range map[string]auth.Principal{"a frame": calFrame, "a backend": calInstance, "the workspace agent": wsAgent, "the root token": ownerToken} {
		if code, _ := r.call(p, "GET", "/agent/jobs", nil); code != 403 {
			t.Errorf("%s listed: %d", what, code)
		}
		if code, _ := r.call(p, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "x", "cadence": "@daily", "prompt": "go"}); code != 403 {
			t.Errorf("%s created: %d", what, code)
		}
	}
}

// covers D346 — a person creates (on, or off), edits, runs now and removes
// their own jobs; the limits answer as refusals with a sentence.
func TestPersonRoutes(t *testing.T) {
	r := newRig(t)
	code, out := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "Nightly", "cadence": "0 9 * * *", "prompt": "go", "deployment": "dev"})
	if code != 200 || out["state"] != StateOn || out["every"] != "every day at 09:00" || out["deployment"] != "dev" || out["limitMinutes"] != float64(30) {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	if code, out := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "x", "cadence": "@every 5m", "prompt": "go"}); code != 400 || !strings.Contains(out["error"].(string), "15 minutes") {
		t.Fatalf("too often: %d %v", code, out)
	}
	if code, _ := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "x", "cadence": "@daily", "prompt": "go", "state": "proposed"}); code != 400 {
		t.Fatalf("a person's proposal: %d", code)
	}
	if code, _ := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/nope", "name": "x", "cadence": "@daily", "prompt": "go"}); code != 403 {
		t.Fatalf("a tile without terminal level: %d", code)
	}
	if code, _ := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "x", "cadence": "@daily", "prompt": "go", "extra": 1}); code != 400 {
		t.Fatalf("an unknown field: %d", code)
	}
	if code, out := r.call(aliceSession, "PATCH", "/agent/jobs/"+id, map[string]any{"cadence": "30 7 * * 1-5", "limitMinutes": 60}); code != 200 || out["every"] != "on weekdays at 07:30" {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, out := r.call(aliceSession, "POST", "/agent/jobs/"+id+"/run", nil); code != 200 {
		t.Fatalf("run now: %d %v", code, out)
	}
	r.settle()
	if len(r.ses.opened()) != 1 || r.ses.get(r.ses.opened()[0]).open.Deployment != "dev" {
		t.Fatal("run now opened no session on dev")
	}
	if code, out := r.call(bobSession, "GET", "/agent/jobs/"+id, nil); code != 404 {
		t.Fatalf("another person read it: %d %v", code, out)
	}
	if code, out := r.call(aliceSession, "GET", "/agent/jobs", nil); code != 200 || out["on"] != true || out["maxPerTile"] != float64(8) || out["minEvery"] != "15 minutes" {
		t.Fatalf("list: %d %v", code, out)
	}
	if code, _ := r.call(aliceSession, "DELETE", "/agent/jobs/"+id, nil); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	r.w.set(func(w *world) { w.on = false })
	if code, out := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "x", "cadence": "@daily", "prompt": "go"}); code != 409 || !strings.Contains(out["error"].(string), "switched off") {
		t.Fatalf("with the switch off: %d %v", code, out)
	}
}

// covers D346 (D289's rule) — nothing in this package runs on a clock of
// its own: the loop sleeps until a known instant on a one-shot timer, and
// every reading of the time or timer goes through Clock (clock.go alone
// touches the host's), so the tests drive all of it.
func TestNoTickers(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		bad := []string{"time.NewTicker", "time.Tick(", "time.Sleep("}
		if f != "clock.go" {
			bad = append(bad, "time.Now()", "time.NewTimer", "time.AfterFunc", "time.After(", "time.Since(", "time.Until(")
		}
		for _, w := range bad {
			if strings.Contains(string(b), w) {
				t.Errorf("%s uses %s", f, w)
			}
		}
	}
}
