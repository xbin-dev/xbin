package term

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// traceGolden is the trajectory the scripted agent's trace answers from.
func traceGolden(t *testing.T) string {
	p, err := filepath.Abs("../../sdk/acp/testdata/trace/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func member(id string, tiles ...string) auth.Principal {
	lv := map[string]string{}
	for _, t := range tiles {
		lv[t] = users.LevelTerminal
	}
	return auth.Principal{UserID: id, Via: "session", User: &users.User{ID: id, Role: users.RoleUser, Tiles: lv}}
}

// traceRig is an agent rig whose xbin Agent is the scripted agent serving
// the trace extension; open opens carol's session and waits for it.
func xbinTraceRig(t *testing.T) (*agentRig, auth.Principal, string) {
	r := newAgentRig(t)
	r.m.LLM = newFakeLLM()
	r.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	r.m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin, "--trace=" + traceGolden(t)}})
	carol := member("carol", "apps/x")
	info, code, err := r.m.OpenAgent(carol, "apps/x", "", "xbin", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	return r, carol, info.ID
}

func readTrace(t *testing.T, src tracewire.Source, read, req string) (map[string]any, *tracewire.Error) {
	t.Helper()
	raw, terr := src.Read(context.Background(), read, json.RawMessage(req))
	if terr != nil {
		return nil, terr
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v %.200s", read, err, raw)
	}
	return out, nil
}

// covers D354 — a live xbin Agent session's trace is its agent's own,
// over its ACP connection through the real agent host: the reads relayed
// as the agent answered them, a frame of 1 MiB whole, a larger one
// refused too_large, the analyses unsupported (xbind's, none yet).
func TestXbinAgentTraceLive(t *testing.T) {
	r, carol, id := xbinTraceRig(t)
	ctx := context.Background()
	src, terr := r.m.SessionTrace(ctx, id, carol)
	if terr != nil {
		t.Fatalf("source: %v", terr)
	}
	if h, terr := readTrace(t, src, "head", ""); terr != nil || h["kind"] != "run" || h["v"] != float64(1) {
		t.Fatalf("head: %v %v", terr, h)
	}
	if c, terr := readTrace(t, src, "call", `{"n":12}`); terr != nil || c["n"] != float64(12) {
		t.Fatalf("call: %v %v", terr, c)
	}
	if _, terr := readTrace(t, src, "call", `{"n":99999}`); terr == nil || terr.Code != tracewire.NotFound {
		t.Fatalf("an unknown call: %v", terr)
	}
	// the frame path, agent → host → xbind: an answer of just under the bound comes whole
	n := tracewire.MaxAnswer - 512
	raw, terr := src.Read(ctx, "body", json.RawMessage(fmt.Sprintf(`{"n":1,"limit":%d}`, n)))
	var body struct{ Text string }
	if terr != nil || json.Unmarshal(raw, &body) != nil || len(body.Text) != n || strings.Trim(body.Text, "x") != "" || len(raw) > tracewire.MaxAnswer {
		t.Fatalf("a 1 MiB frame: %v, %d bytes of %d", terr, len(body.Text), n)
	}
	if _, terr := src.Read(ctx, "body", json.RawMessage(fmt.Sprintf(`{"n":1,"limit":%d}`, tracewire.MaxAnswer))); terr == nil || terr.Code != tracewire.TooLarge {
		t.Fatalf("past the bound: %v", terr)
	}
	for _, read := range []string{"analyses", "analyse", "analysis"} {
		if _, terr := src.Read(ctx, read, nil); terr == nil || terr.Code != tracewire.Unsupported {
			t.Errorf("%s: %v", read, terr)
		}
	}
	if _, terr := src.Read(ctx, "nope", nil); terr == nil || terr.Code != tracewire.NotFound {
		t.Errorf("an unknown read: %v", terr)
	}
}

// covers D354 — who reads a live session's trace: its own person; another
// person learns nothing (not_found); an admin has no pass into it
// (forbidden), nor does an admin viewing as its person; its person once
// their terminal level on the tile is gone, neither. A session whose
// agent keeps none, and a shell, answer unsupported; the connector's hook
// serves a session it captured.
func TestTraceAccess(t *testing.T) {
	r, carol, id := xbinTraceRig(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		p    auth.Principal
		code string
	}{
		// the route admits who may drive the session (an admin's pass, view-as as
		// /events does); what its model was sent is its person's alone: the others
		// it admits are answered unsupported (the event log is theirs to read)
		"another person":            {member("dave", "apps/x"), tracewire.NotFound},
		"an admin":                  {adminPerson("root"), tracewire.Unsupported},
		"the owner token":           {auth.Principal{Owner: true}, tracewire.Unsupported},
		"an admin viewing as carol": {auth.Principal{UserID: "carol", Via: "session", User: carol.User, Impersonator: "root"}, tracewire.Unsupported},
		"carol, her level revoked":  {member("carol"), tracewire.Forbidden},
		// a credential a sandbox holds is not carol reading as herself: her own
		// terminal's or agent session's token on the tile may drive the session
		// (bx agent), and reads none of what its model was sent
		"carol's terminal or agent-session token": {auth.Principal{UserID: "carol", Via: "terminal", Component: "apps/x", User: carol.User}, tracewire.Unsupported},
		"a channel nobody knows":                  {auth.Principal{UserID: "carol", Via: "carrier-pigeon", User: carol.User}, tracewire.Unsupported},
	} {
		if _, terr := r.m.SessionTrace(ctx, id, c.p); terr == nil || terr.Code != c.code {
			t.Errorf("%s: %v, want %s", name, terr, c.code)
		}
	}
	if _, terr := r.m.SessionTrace(ctx, "nope", carol); terr == nil || terr.Code != tracewire.NotFound {
		t.Errorf("an unknown session: %v", terr)
	}
	// a coding agent that keeps none: unsupported — unless the connector captured it
	info, code, err := r.m.OpenAgent(carol, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open fake: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if _, terr := r.m.SessionTrace(ctx, info.ID, carol); terr == nil || terr.Code != tracewire.Unsupported {
		t.Errorf("a coding agent with no capture: %v", terr)
	}
	captured := tracewire.SourceFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, *tracewire.Error) {
		return json.RawMessage(`{"v":1}`), nil
	})
	r.m.ConnectorTrace = func(sid string) (tracewire.Source, bool) { return captured, sid == info.ID }
	if _, terr := r.m.SessionTrace(ctx, info.ID, carol); terr == nil || terr.Code != tracewire.Unsupported {
		t.Errorf("a capture the connector's gate does not admit (no capture kept): %v", terr)
	}
	r.m.LLMCapture = readerCapture{newFakeCapture(), "carol"}
	if src, terr := r.m.SessionTrace(ctx, info.ID, carol); terr != nil {
		t.Errorf("the connector's capture: %v", terr)
	} else if raw, _ := src.Read(ctx, "head", nil); string(raw) != `{"v":1}` {
		t.Errorf("the connector's source: %s", raw)
	}
}

// covers D354 — an ended xbin Agent session's trace: read by the program
// started again in its sandbox (the agent host, as a resume's) in the
// read-only trace mode — its person's home, no model — answering for the
// conversation kept there, gone when it is not; kept while read, ended
// once idle; another person's past session is none of theirs.
func TestXbinAgentTraceHistory(t *testing.T) {
	r, carol, id := xbinTraceRig(t)
	m := r.m
	defer func(d time.Duration) { traceIdle = d }(traceIdle)
	traceIdle = 200 * time.Millisecond
	t.Cleanup(func() { waitFor(t, "every reader to end", func() bool { return liveReaders(m) == 0 }) })
	if _, err := m.AgentPrompt(context.Background(), id, "hello"); err != nil { // a session that never took a prompt is not kept
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
	m.Kill(id)
	for op := ""; op != "close:"+id; op = <-r.change {
	}
	hist := m.ListHistory(HistoryOf(carol), "apps/x", nil)
	if len(hist) != 1 || hist[0].ACPSessionID == "" {
		t.Fatalf("history: %+v", hist)
	}
	hid, acpID := hist[0].ID, hist[0].ACPSessionID
	state := filepath.Join(HomeDir(r.root, "carol"), ".local", "state", "xbin-agent")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(state, acpID+".db")
	if err := os.WriteFile(db, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, terr := m.HistoryTrace(member("dave", "apps/x"), HistoryOf(member("dave", "apps/x")), hid); terr == nil || terr.Code != tracewire.NotFound {
		t.Errorf("another person's past session: %v", terr)
	}
	if _, terr := m.HistoryTrace(auth.Principal{UserID: "carol", Via: "session", User: carol.User, Impersonator: "root"}, HistoryOf(carol), hid); terr == nil || terr.Code != tracewire.Forbidden {
		t.Errorf("view-as: %v", terr)
	}
	// her own terminal's or agent session's token reads her history's list, never what a past session's model was sent
	tok := auth.Principal{UserID: "carol", Via: "terminal", Component: "apps/x", User: carol.User}
	// (refused before the trace is looked at — the history's own home rule
	// hides the entry from it — or as not theirs: either way no source)
	if src, terr := m.HistoryTrace(tok, HistoryOf(tok), hid); src != nil || terr == nil || terr.Code != tracewire.NotFound && terr.Code != tracewire.Unsupported {
		t.Fatalf("a terminal token reading a past session's trace: %v (source %v), want a refusal", terr, src != nil)
	}
	if liveReaders(m) != 0 {
		t.Fatal("a refused reader started the trace reader")
	}
	src, terr := m.HistoryTrace(carol, HistoryOf(carol), hid)
	if terr != nil {
		t.Fatalf("source: %v", terr)
	}
	// a read that gives up while its reader starts: the reader still ends once idle
	gaveUp, cancel := context.WithCancel(context.Background())
	cancel()
	if _, terr := src.Read(gaveUp, "head", nil); terr == nil || terr.Code != tracewire.Unsupported {
		t.Fatalf("a read given up while starting: %v", terr)
	}
	waitFor(t, "the reader nobody waited for to end", func() bool { return liveReaders(m) == 0 })
	h, terr := readTrace(t, src, "head", "")
	if terr != nil || h["title"] != "trace mode: trace, llm: false" {
		t.Fatalf("head: %v %v", terr, h["title"])
	}
	if c, terr := readTrace(t, src, "call", `{"n":12}`); terr != nil || c["n"] != float64(12) {
		t.Fatalf("call: %v %v", terr, c)
	}
	if n := liveReaders(m); n != 1 {
		t.Fatalf("%d readers, want the one reused", n)
	}
	waitFor(t, "the idle reader to end", func() bool { return liveReaders(m) == 0 })
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	if _, terr := readTrace(t, src, "head", ""); terr == nil || terr.Code != tracewire.Gone {
		t.Fatalf("a conversation no longer kept: %v", terr)
	}
	if _, terr := src.Read(context.Background(), "analyses", nil); terr == nil || terr.Code != tracewire.Unsupported {
		t.Errorf("analyses: %v", terr)
	}
}

func liveReaders(m *Manager) int {
	m.traces.mu.Lock()
	defer m.traces.mu.Unlock()
	n := 0
	for _, r := range m.traces.m {
		if !r.dead {
			n++
		}
	}
	return n
}

// covers D354 — the trace reader's environment: the sandbox's, with no
// model, key or tile API in it, in trace mode.
func TestTraceEnv(t *testing.T) {
	got := traceEnv([]string{"HOME=/home/carol", "XBIN_LLM_URL=http://x/v1", "XBIN_LLM_KEY=k", "XBIN_LLM_MODEL=m",
		"XBIN_TOKEN=t", "XBIN_AGENT_MODE=tile", "XBIN_COMPONENT=apps/x"})
	if strings.Join(got, " ") != "HOME=/home/carol XBIN_COMPONENT=apps/x XBIN_AGENT_MODE=trace" {
		t.Fatalf("%v", got)
	}
}

// covers D354 — on a tile that keeps each person's data apart: its person
// reads their session's trace, live and once ended (their partition's
// history, read in their partition), and an admin has no way in.
func TestXbinAgentTracePartitioned(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	if err := os.MkdirAll(filepath.Join(r.root, "apps", "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	(&partHooks{}).install(m)
	m.LLM = newFakeLLM()
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin, "--trace=" + traceGolden(t)}})
	defer func(d time.Duration) { traceIdle = d }(traceIdle)
	traceIdle = 100 * time.Millisecond
	t.Cleanup(func() { waitFor(t, "every reader to end", func() bool { return liveReaders(m) == 0 }) })
	carol := termPerson("carol", "apps/p")
	info, code, err := m.OpenAgent(carol, "apps/p", "", "xbin", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	id := info.ID
	r.until(t, func(e SessionEvent) bool {
		return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	ctx := context.Background()
	src, terr := m.SessionTrace(ctx, id, carol)
	if terr != nil {
		t.Fatalf("her own: %v", terr)
	}
	if h, terr := readTrace(t, src, "head", ""); terr != nil || h["kind"] != "run" {
		t.Fatalf("head: %v %v", terr, h)
	}
	if _, terr := m.SessionTrace(ctx, id, termAdmin("root")); terr == nil || terr.Code != tracewire.Forbidden {
		t.Fatalf("an admin: %v", terr)
	}
	if _, err := m.AgentPrompt(ctx, id, "hello"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
	m.Kill(id)
	for op := ""; op != "close:"+id; op = <-r.change {
	}
	hist := m.ListHistory(HistoryOf(carol), "apps/p", nil)
	if len(hist) != 1 {
		t.Fatalf("her partition's history: %+v", hist)
	}
	state := filepath.Join(HomeDir(r.root, "carol"), ".local", "state", "xbin-agent")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, hist[0].ACPSessionID+".db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	hsrc, terr := m.HistoryTrace(carol, HistoryOf(carol), hist[0].ID)
	if terr != nil {
		t.Fatalf("her past session: %v", terr)
	}
	if h, terr := readTrace(t, hsrc, "head", ""); terr != nil || h["title"] != "trace mode: trace, llm: false" {
		t.Fatalf("its head: %v %v", terr, h)
	}
	if _, terr := m.HistoryTrace(termAdmin("root"), HistoryOf(termAdmin("root")), hist[0].ID); terr == nil || terr.Code != tracewire.NotFound {
		t.Fatalf("an admin's history scope: %v", terr)
	}
}

// Who reads as themselves: a person signed in, or the root token — and no
// credential a sandbox holds, no agent acting for a person, no view-as, no
// channel this code does not know.
func TestAsThemselves(t *testing.T) {
	u := &users.User{ID: "carol", Role: users.RoleUser}
	for name, c := range map[string]struct {
		p    auth.Principal
		want bool
	}{
		"a browser session":          {auth.Principal{UserID: "carol", Via: "session", User: u}, true},
		"a device":                   {auth.Principal{UserID: "carol", Via: "device", User: u}, true},
		"the app":                    {auth.Principal{UserID: "carol", Via: "app", User: u}, true},
		"the root token (cookie)":    {auth.Principal{Owner: true, Via: "cookie"}, true},
		"the root token (bearer)":    {auth.Principal{Owner: true, Via: "bearer"}, true},
		"the dev mode's owner":       {auth.Principal{Owner: true, Via: "dev"}, true},
		"a terminal token":           {auth.Principal{UserID: "carol", Via: "terminal", Component: "apps/x", User: u}, false},
		"a terminal token, no tile":  {auth.Principal{UserID: "carol", Via: "terminal", User: u}, false},
		"a tile's frame":             {auth.Principal{UserID: "carol", Via: "frame", Component: "apps/x", User: u}, false},
		"a tile's backend":           {auth.Principal{Via: "instance", Component: "apps/x"}, false},
		"an LLM key":                 {auth.Principal{UserID: "carol", Via: "llm", User: u}, false},
		"her workspace agent":        {auth.Principal{UserID: "carol", Via: "delegate", Agent: "xbin/agent", User: u}, false},
		"a scheduled delivery":       {auth.Principal{Via: "cron", Component: "xbin/cron"}, false},
		"view-as":                    {auth.Principal{UserID: "carol", Via: "session", User: u, Impersonator: "root"}, false},
		"a session naming nobody":    {auth.Principal{Via: "session"}, false},
		"a bearer that is no owner":  {auth.Principal{UserID: "carol", Via: "bearer", User: u}, false},
		"no channel at all":          {auth.Principal{UserID: "carol", User: u}, false},
		"the zero principal":         {auth.Principal{}, false},
		"an owner without a channel": {auth.Principal{Owner: true}, false},
	} {
		if got := asThemselves(c.p); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
