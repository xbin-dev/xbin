//go:build linux && integration

package isolated

// xbinagent_spot_test.go — three cases of xbin Agent (D342) that only a
// real xbind proves, on the release-style xbind of TestXbinAgentRealBinary
// (this tree's binary with the release's sealed builds beside it,
// --isolate, auth, no --dev) with hack/fakeopenai as the LLM connector's
// one upstream: a session resumed after xbind itself restarted; the door's
// tile_build (D343) on a Go tile that does not compile, the fix, and the
// build again; and a session started by `bx agent run` with no --provider
// in a terminal of the tile.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// xaRig is one release-style xbind with the fake model connected and alice,
// who may open terminals (with network and the tile API) on tile.
type xaRig struct {
	d        *xbindtest.Daemon
	alice    xbindtest.Header
	tile, pw string
}

func newXARig(t *testing.T, tile, pw string, files map[string]string) *xaRig {
	t.Helper()
	if !xbinTileModeBuilt {
		t.Skip("xbin Agent's tile mode is still the stub")
	}
	a := xbindtest.Require(t).WithSealedBuilds(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault"}})
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-XBINAGENT-0002"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)
	d.WriteTile(t, tile, files)
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	r := &xaRig{d: d, tile: tile, pw: pw}
	r.login(t)
	return r
}

// login signs alice in (again: a sign-in doesn't outlive xbind).
func (r *xaRig) login(t *testing.T) {
	t.Helper()
	r.alice = xbindtest.Header{K: "Authorization", V: "Bearer " + r.d.Login(t, "alice", r.pw)}
}

// open starts an agent session on the tile naming no coding agent: xbin
// Agent, working without asking (a confined sandbox), once idle.
func (r *xaRig) open(t *testing.T, body map[string]any) string {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	body["cwd"], body["kind"] = r.tile, "agent"
	var info struct{ ID, Provider, Mode string }
	r.d.Must(t, "POST", "/api/xbin/term/sessions", body, 200, r.alice).Decode(t, &info)
	if info.Provider != "xbin" {
		t.Fatalf("the session: %+v", info)
	}
	r.idle(t, info.ID)
	return info.ID
}

func (r *xaRig) status(t *testing.T, id string) string {
	var o struct{ Session struct{ Status string } }
	r.d.Must(t, "GET", "/api/xbin/term/sessions/"+id, nil, 200, r.alice).Decode(t, &o)
	return o.Session.Status
}

func (r *xaRig) idle(t *testing.T, id string) {
	t.Helper()
	xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) { s := r.status(t, id); return s == "idle", s })
}

func (r *xaRig) events(t *testing.T, id string) []xaEvent {
	var o struct{ Events []xaEvent }
	r.d.Must(t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=0&limit=5000", id), nil, 200, r.alice).Decode(t, &o)
	return o.Events
}

// turn sends text and waits for the end of its turn: what the agent said.
func (r *xaRig) turn(t *testing.T, id, text string, within time.Duration) (string, []xaEvent) {
	t.Helper()
	from := len(r.events(t, id))
	r.d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": text}, 200, r.alice)
	var got []xaEvent
	xbindtest.Eventually(t, within, "the end of the turn of "+text, func() (bool, string) {
		evs := r.events(t, id)
		got = evs[min(from, len(evs)):]
		for _, e := range got {
			if e.Type == "turn.end" {
				return true, ""
			}
		}
		return false, r.status(t, id)
	})
	var b strings.Builder
	for _, e := range got {
		if e.Type == "message.delta" && e.Data["role"] == "agent" {
			s, _ := e.Data["text"].(string)
			b.WriteString(s)
		}
	}
	return b.String(), got
}

// covers D342 — a session resumes after xbind itself restarted: its turn is
// in the agent's own store in the person's home, the session went to
// history when xbind stopped, and after the boot it lists as resumable, its
// resume replays the earlier turn and it takes a new one.
func TestXbinAgentResumeAfterRestart(t *testing.T) {
	r := newXARig(t, "apps/xr", "pw-alice-x3c1", map[string]string{"xbin.json": `{"title": "xbin Agent resume"}`, "index.html": `<!doctype html><title>xr</title>`})
	id := r.open(t, nil)
	if said, evs := r.turn(t, id, "hello", 2*time.Minute); !strings.Contains(said, "Hello from the fake model") {
		t.Fatalf("the first turn: %q %s", said, dump(evs))
	}

	r.d.Restart(t)
	r.login(t)

	var hist []struct {
		ID, Provider string
		Loadable     bool
	}
	xbindtest.Eventually(t, time.Minute, "its history after the restart", func() (bool, string) {
		r.d.Must(t, "GET", "/api/xbin/agent/history?cwd="+r.tile, nil, 200, r.alice).Decode(t, &hist)
		return len(hist) == 1, fmt.Sprint(hist)
	})
	if hist[0].Provider != "xbin" || !hist[0].Loadable {
		t.Fatalf("history after the restart: %+v", hist)
	}
	again := r.open(t, map[string]any{"resume": hist[0].ID})
	var replayed strings.Builder
	for _, e := range r.events(t, again) {
		if e.Type == "message.delta" {
			s, _ := e.Data["text"].(string)
			fmt.Fprintf(&replayed, "[%v] %s\n", e.Data["role"], s)
		}
	}
	if rp := replayed.String(); !strings.Contains(rp, "[user] hello") || !strings.Contains(rp, "Hello from the fake model") {
		t.Fatalf("the resumed session's replay after the restart: %q", rp)
	}
	if said, evs := r.turn(t, again, "quick", 2*time.Minute); !strings.Contains(said, "Quick answer.") {
		t.Fatalf("a turn of the resumed session: %q %s", said, dump(evs))
	}
}

// xbBroken is a Go backend that does not compile until its constant is an
// int: the fake model's "tile build fix" turn edits it to 42.
const xbBroken = `package main

import (
	"net"
	"net/http"
	"os"
	"strconv"
)

var answer int = "not an int"

func main() {
	ln, err := net.Listen("unix", os.Getenv("XBIN_SOCKET"))
	if err != nil {
		panic(err)
	}
	panic(http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("answer " + strconv.Itoa(answer)))
	})))
}
`

// covers D342, D343, D344 — xbin Agent calls the door's tile_build on a Go
// tile whose backend does not compile: the build fails with the compiler's
// words in the tool's answer, the agent fixes the file (a save held while it
// works) and builds again, and the new backend serves.
func TestXbinAgentBuildFixThroughTheDoor(t *testing.T) {
	r := newXARig(t, "apps/xb", "pw-alice-x4d2", map[string]string{
		"xbin.json": `{"title": "xbin Agent builds", "runtime": "go"}`, "go.mod": "module xb\n\ngo 1.24\n",
		"backend/main.go": xbBroken, "index.html": `<!doctype html><title>xb</title>`,
	})
	id := r.open(t, nil)
	said, evs := r.turn(t, id, "tile build fix", 5*time.Minute)
	t.Logf("the turn said: %q", said)
	first, second, _ := strings.Cut(said, "\nSecond build: ")
	_, compiler, _ := strings.Cut(first, "\nCompiler: ")
	if !strings.Contains(first, "The build of apps/xb failed (phase build)") || !strings.Contains(compiler, "main.go") ||
		!strings.Contains(second, "Built and reloaded apps/xb: generation ") {
		t.Fatalf("the turn: %q %s", said, dump(evs))
	}
	if b, _ := os.ReadFile(filepath.Join(r.d.Workspace(), r.tile, "backend", "main.go")); !strings.Contains(string(b), "var answer int = 42") {
		t.Fatalf("the fixed file: %s", b)
	}
	xbindtest.Eventually(t, time.Minute, "the fixed backend serves", func() (bool, string) {
		resp := r.d.Call(t, "GET", "/api/"+r.tile+"/", nil)
		return resp.Status == 200 && string(resp.Body) == "answer 42", resp.String()
	})
}

// covers D342 — `bx agent run` without --provider in a terminal of the tile
// opens xbin Agent (bx names no coding agent; xbind's default is xbin Agent
// where it can run) and follows its turn to the end. It runs this tree's bx
// (copied into the tile): the terminal's own bx is the base image's, which
// a release builds from the same tree.
func TestXbinAgentFromBxAgentRun(t *testing.T) {
	r := newXARig(t, "apps/xc", "pw-alice-x5e3", map[string]string{"xbin.json": `{"title": "xbin Agent from bx"}`, "index.html": `<!doctype html><title>xc</title>`})
	bx, err := os.ReadFile(filepath.Join(r.d.A.Bin, "bx"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.d.Workspace(), r.tile, ".bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.d.Workspace(), r.tile, ".bin", "bx"), bx, 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := r.d.RunInSession(t, r.tile, "env -u XBIN_AGENT_PROVIDER ./.bin/bx agent run hello 2>&1", r.alice)
	t.Logf("bx agent run (exit %d):\n%s", code, out)
	if code != 0 || !strings.Contains(out, ": xbin on "+r.tile+" (mode auto)") || !strings.Contains(out, "Hello from the fake model") {
		t.Fatalf("bx agent run in a terminal: exit %d\n%s", code, out)
	}
}

// covers D409 — xbin Agent's own sub-agents in a real session, with no
// switch: three started in the background work under their calls' cards in
// the session's log, each card the first and the last of what is under it
// and saying what it used; the turn ends once, after all of them, and the
// conversation has gone on with their answers inside it.
func TestXbinAgentOwnSubAgents(t *testing.T) {
	r := newXARig(t, "apps/xo", "pw-alice-x5e4", map[string]string{"xbin.json": `{"title": "xbin Agent helpers"}`, "index.html": `<!doctype html><title>xo</title>`})
	id := r.open(t, nil)
	said, evs := r.turn(t, id, "fan out", 3*time.Minute)
	type card struct {
		first, last  int // in evs
		under        string
		nested       [2]int // the first and last event under it
		status, text string
		stats        map[string]any
	}
	cards, end := map[string]*card{}, 0
	for i, e := range evs {
		cid, _ := e.Data["id"].(string)
		if c := cards[cid]; c != nil || e.Data["subagent"] == true && e.Data["parent"] == nil {
			if c == nil {
				c = &card{first: i}
				cards[cid] = c
			}
			c.last = i
			if s, _ := e.Data["status"].(string); s != "" {
				c.status = s
			}
			if s, ok := e.Data["stats"].(map[string]any); ok {
				c.stats = s
			}
		}
		if p, _ := e.Data["parent"].(string); p != "" {
			c := cards[p]
			if c == nil {
				t.Fatalf("an event under %q, which no card is: %v", p, e.Data)
			}
			if c.under == "" {
				c.nested[0] = i
			}
			c.nested[1] = i
			s, _ := e.Data["text"].(string)
			c.under += s
		}
		if e.Type == "turn.end" {
			end++
		}
	}
	if len(cards) != 3 || end != 1 || !strings.Contains(said, "Started three helpers.") {
		t.Fatalf("%d cards, %d turn ends, said %q %s", len(cards), end, said, dump(evs))
	}
	for cid, c := range cards {
		if c.status != "completed" || c.under != "slow job done" || c.nested[0] < c.first || c.nested[1] > c.last || c.stats["steps"] != 1.0 {
			t.Errorf("card %s: %+v", cid, c)
		}
	}
	if last := evs[len(evs)-1]; r.status(t, id) != "idle" {
		t.Errorf("after the turn: %s, the last event %v", r.status(t, id), last)
	}
}
