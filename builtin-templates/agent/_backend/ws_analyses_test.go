package main

// ws_analyses_test.go — an analysis of a workspace conversation (D365),
// its model calls through the real gateway to a connector that judges them
// as xbind's judges a delegation holder's: every call of a "why" and of an
// overview's root and windows under the conversation's session; the
// conversation's model alone; a held conversation or a switched-off agent
// starts none; a handle xbind forgot opened again, holding what the
// conversation holds, before the first call; the connector's refusals in an
// analysis's words; and an analysis in a normal instance under no session.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/llm"
)

// sessionUp is the LLM connector in front of the analyst, as xbind's is
// for a delegation holder (internal/boot/delegation.go holderCallPolicy): a
// call that names no handle x knows is refused (403 xbin_llm_policy, in
// xbind's words), and while off is set every call is refused as an agent's
// that is off. nil x: no rule (a normal instance's connector). It keeps,
// for each call, the handle it named and what that handle held at xbind.
type sessionUp struct {
	*upstream
	x      *fakeXbin
	mu     sync.Mutex
	script func(r aReq) aReply
	off    string
	calls  []sessionCall
}

type sessionCall struct {
	handle, sys string
	tainted     []string
}

const sessionHow = ": make one (POST /api/xbin/delegate/sessions) and send its id as X-XBin-Agent-Session"

func newSessionUp(t *testing.T, x *fakeXbin, script func(r aReq) aReply) *sessionUp {
	u := &sessionUp{x: x, script: script}
	u.upstream = newUpstream(t, func(n int, hr *http.Request, body []byte, w http.ResponseWriter) {
		var r aReq
		_ = json.Unmarshal(body, &r)
		c := sessionCall{handle: hr.Header.Get(xbin.AgentSessionHeader), sys: r.sys()}
		refuse := ""
		if x != nil {
			x.mu.Lock()
			h := x.handles[c.handle]
			if h != nil {
				c.tainted = append([]string(nil), h.Tainted...)
			}
			x.mu.Unlock()
			switch {
			case c.handle == "":
				refuse = "a workspace agent's model calls run under an agent session" + sessionHow
			case h == nil:
				refuse = "no such agent session (it expired, or is another person's)" + sessionHow
			}
		}
		u.mu.Lock()
		if u.off != "" {
			refuse = "this person's workspace agent is off: " + u.off
		}
		u.calls = append(u.calls, c)
		script := u.script
		u.mu.Unlock()
		if refuse != "" {
			llm.WriteError(w, http.StatusForbidden, llm.Error{Message: refuse, Code: "xbin_llm_policy"})
			return
		}
		rep := script(r)
		if rep.tool == "" {
			chatOK(w, rep.text)
			return
		}
		sse(w, `{"id":"chatcmpl-S","choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_`+fmt.Sprint(n)+`","type":"function","function":{"name":"`+rep.tool+`","arguments":`+string(jsonQ(rep.args))+`}}]},"finish_reason":"tool_calls"}]}`,
			`{"id":"chatcmpl-S","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":40,"total_tokens":1040}}`, `[DONE]`)
	})
	return u
}

func (u *sessionUp) seen() []sessionCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]sessionCall(nil), u.calls...)
}

func (u *sessionUp) set(script func(r aReq) aReply, off string) {
	u.mu.Lock()
	u.script, u.off = script, off
	u.mu.Unlock()
}

// wsAnalystScript answers a "why" at once, and an overview by its windows.
func wsAnalystScript(r aReq) aReply {
	switch {
	case hasStr(r.toolNames(), "answer_emit"):
		return quickWhy(r)
	case strings.HasPrefix(r.sys(), "You read one window"):
		var from, to int
		task := r.Messages[1].text()
		fmt.Sscanf(task[strings.Index(task, "Summarise calls"):], "Summarise calls %d to %d", &from, &to)
		return aReply{tool: "overview_emit", args: fmt.Sprintf(`{"phases":[{"id":"w","title":"work","summary":"it worked","calls":[%d,%d],"kind":"implement","outcome":"done","confidence":0.5}],"edges":[],"decisions":[],"problems":[]}`, from, to)}
	case len(r.toolResults()) == 0:
		return aReply{tool: "traj_windows", args: `{}`}
	}
	return aReply{tool: "overview_emit", args: `{"phases":[{"id":"p1","title":"all","summary":"it worked","calls":[1,70],"kind":"implement","outcome":"done","confidence":0.4}],"edges":[],"decisions":[],"problems":[]}`}
}

// wsAnalysed is a workspace fixture whose Main session made n model calls
// (their journal's steps), and the connector its analyses' calls reach.
func wsAnalysed(t *testing.T, n int, script func(r aReq) aReply) (*wsFix, *wsSession, *sessionUp) {
	t.Helper()
	fx := newWsFix(t)
	s := fx.main(t)
	if err := fx.ag.db.Tx(func(tx *DB) error {
		for i := 0; i < n; i++ {
			if _, err := tx.q.Exec(`INSERT INTO steps (run_id, seq, kind, detail, created) VALUES (?, ?, 'llm_call', '{"model":"big","promptTokens":100}', ?)`, s.Run, 100+i, 1700000000+i); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	u := newSessionUp(t, fx.x, script)
	fx.ag.eng.llm = testGW(u.srv)
	return fx, s, u
}

// analyse starts an analysis of s as its person: the answer's status, and
// once it started, the analysis as it ended.
func (fx *wsFix) analyse(t *testing.T, s *wsSession, req map[string]any) (int, string, map[string]any) {
	t.Helper()
	base := fmt.Sprintf("/runs/%d/trace/analyses", s.Run)
	w := fx.call(t, wsAlice, "POST", base, req)
	if w.Code != 200 {
		return w.Code, w.Body.String(), nil
	}
	id := mustShape(t, "analyse", w.Body.Bytes())["id"].(string)
	var a map[string]any
	waitFor(t, "the analysis "+id, func() bool {
		a = mustShape(t, "analysis", fx.call(t, wsAlice, "GET", base+"/"+id, nil).Body.Bytes())
		return a["status"] != "running"
	})
	waitQuiet(t, fx.ag)
	return 200, w.Body.String(), a
}

var wsWhy = map[string]any{"kind": "why", "target": map[string]any{"call": 2}, "question": "why?"}

// TestWsAnalysisUnderSession: a "why" and an overview read by windows —
// every model call of each, the analysis's own and its windows', carries
// the conversation's handle (without it the connector refuses them, as the
// owner saw); the offer is the conversation's model alone, and another is
// refused in words.
func TestWsAnalysisUnderSession(t *testing.T) {
	fx, s, u := wsAnalysed(t, 70, wsAnalystScript)
	page := mustShape(t, "analyses", fx.call(t, wsAlice, "GET", fmt.Sprintf("/runs/%d/trace/analyses", s.Run), nil).Body.Bytes())
	if offer := page["offer"].(map[string]any); fmt.Sprint(offer["models"]) != "[big]" || offer["model"] != "big" {
		t.Fatalf("the offer: %v %v, want the conversation's model alone", offer["models"], offer["model"])
	}
	other := map[string]any{"kind": "why", "target": map[string]any{"call": 2}, "question": "why?", "model": "local-llama"}
	if code, body, _ := fx.analyse(t, s, other); code != 400 || !strings.Contains(body, "an analysis of this conversation runs on its own model, big: where its text may go is decided by that conversation's connection") {
		t.Fatalf("an analysis on another model: %d %s", code, body)
	}
	for _, req := range []map[string]any{wsWhy, {"kind": "overview", "target": map[string]any{}}} {
		from := len(u.seen())
		code, body, a := fx.analyse(t, s, req)
		if code != 200 || a["status"] != "done" {
			t.Fatalf("%v: %d %s %v %v", req["kind"], code, body, a["status"], a["error"])
		}
		calls, windows := u.seen()[from:], 0
		for i, c := range calls {
			if c.handle != s.Handle {
				t.Errorf("%v: call %d (%.40q) carried the session %q, want the conversation's %q", req["kind"], i, c.sys, c.handle, s.Handle)
			}
			if strings.HasPrefix(c.sys, "You read one window") {
				windows++
			}
		}
		if len(calls) == 0 || req["kind"] == "overview" && (windows != 2 || len(calls) < 4) {
			t.Fatalf("%v: %d calls, %d of windows", req["kind"], len(calls), windows)
		}
	}
}

// TestWsAnalysisEveryTierOnItsModel: an analysis's run asks for the
// conversation's model on every tier — also where the instance's settings
// name another for summarising or code (the analyst compacting its own
// context would otherwise call a model its session does not serve).
func TestWsAnalysisEveryTierOnItsModel(t *testing.T) {
	wsAnalysed(t, 4, wsAnalystScript)
	inst := defaultConfig()
	inst.Model, inst.Models = "cheap", ModelTiers{General: "cheap", Code: "coder", Memory: "summer", VLM: "eyes"}
	if err := agent.db.putSetting("config", mustJSON(inst)); err != nil {
		t.Fatal(err)
	}
	cfg := analystConfig(&analysisRow{ID: "a1", Model: "big", Kind: "why"}, 4)
	for _, tier := range []string{"general", "code", "memory", "vlm"} {
		if m := modelFor(context.Background(), cfg, tier); m != "big" {
			t.Errorf("tier %s asks for %q, want the conversation's model", tier, m)
		}
	}
}

// TestWsAnalysisStart: a held conversation starts no analysis (its held
// words), nor does an agent whose switch is off (the switch's) — nothing
// made, no model called; a handle xbind forgot is opened once more, holding
// what the conversation holds before the first call, which carries it.
func TestWsAnalysisStart(t *testing.T) {
	fx, s, u := wsAnalysed(t, 3, quickWhy)
	runs := func() int {
		var n int
		_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM runs WHERE origin='analysis'`).Scan(&n)
		return n
	}
	if err := fx.ag.db.wsPutHeld(s.Run, &wsHeld{Code: "model_taint", Model: "big", Orgs: []string{"finance"}, Reason: "Finance allows private models only", At: nowMs()}); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := fx.analyse(t, s, wsWhy); code != 403 || !strings.Contains(body, "this conversation can't go on on big: it holds data from finance") {
		t.Fatalf("a held conversation's analysis: %d %s", code, body)
	}
	if err := fx.ag.db.wsPutHeld(s.Run, nil); err != nil {
		t.Fatal(err)
	}
	fx.x.mu.Lock()
	fx.x.paused = true
	fx.x.mu.Unlock()
	if code, body, _ := fx.analyse(t, s, wsWhy); code != 403 || !strings.Contains(body, "Your agent is paused. You paused it, and only you can resume it") {
		t.Fatalf("a paused agent's analysis: %d %s", code, body)
	}
	fx.x.mu.Lock()
	fx.x.paused = false
	fx.x.mu.Unlock()
	if runs() != 0 || len(u.seen()) != 0 {
		t.Fatalf("refused starts made %d analysis runs and %d model calls", runs(), len(u.seen()))
	}

	if err := fx.ag.wsHold(context.Background(), s, []string{"sales"}); err != nil {
		t.Fatal(err)
	}
	old := s.Handle
	fx.x.mu.Lock()
	delete(fx.x.handles, old) // unused for a day: xbind forgot it
	fx.x.mu.Unlock()
	opens := fx.x.count("OpenSession")
	if code, body, a := fx.analyse(t, s, wsWhy); code != 200 || a["status"] != "done" {
		t.Fatalf("an analysis once the handle was forgotten: %d %s %v", code, body, a)
	}
	now, err := fx.ag.db.wsSession(s.Run)
	if err != nil || now.Handle == old || now.Handle == "" || fx.x.count("OpenSession") != opens+1 {
		t.Fatalf("the session's handle: %q (was %q), %d opened", now.Handle, old, fx.x.count("OpenSession")-opens)
	}
	for i, c := range u.seen() {
		if c.handle != now.Handle || !hasStr(c.tainted, "sales") {
			t.Errorf("call %d carried %q holding %v, want the new %q holding sales", i, c.handle, c.tainted, now.Handle)
		}
	}
}

// TestWsAnalysisRefusedWords: the connector's refusals end an analysis in
// an analysis's words — its reason once, and to start it again — never a
// chat's ("write again", an admin on /xbin/llm); a handle that goes while
// it runs fails its next call, which is not made again.
func TestWsAnalysisRefusedWords(t *testing.T) {
	fx, s, u := wsAnalysed(t, 3, quickWhy)
	u.set(quickWhy, "you paused it — resume it in your agent's settings") // after the backend last asked: the connector says it first
	_, _, a := fx.analyse(t, s, wsWhy)
	const off = "the analyst failed: xbin's model connector refused the analysis's call: this person's workspace agent is off: you paused it — resume it in your agent's settings. Start the analysis again once your agent is on."
	if a["status"] != "error" || a["error"] != off {
		t.Fatalf("an analysis the connector refused: %v %q", a["status"], a["error"])
	}
	if n := len(u.seen()); n != 1 {
		t.Fatalf("%d calls, want the one refused", n)
	}

	gone := func(r aReq) aReply {
		if len(r.toolResults()) > 0 {
			return quickWhy(r)
		}
		fx.x.mu.Lock()
		delete(fx.x.handles, s.Handle) // xbind forgot it while the analysis ran
		fx.x.mu.Unlock()
		return aReply{tool: "traj_calls", args: `{}`}
	}
	u.set(gone, "")
	from := len(u.seen())
	_, _, a = fx.analyse(t, s, wsWhy)
	msg, _ := a["error"].(string)
	if a["status"] != "error" || !strings.Contains(msg, "refused the analysis's call: no such agent session") ||
		!strings.HasSuffix(msg, "The conversation's session at xbin ended while the analysis ran: start the analysis again, which opens a new one first.") {
		t.Fatalf("an analysis whose handle went: %v %q", a["status"], msg)
	}
	if n := len(u.seen()) - from; n != 2 {
		t.Fatalf("%d calls, want the one that went through and the one refused", n)
	}
	for _, chat := range []string{"Nothing is lost", "write again", "/xbin/llm", `"code"`} {
		if strings.Contains(msg, chat) {
			t.Errorf("an analysis's failure says %q: %s", chat, msg)
		}
	}
}

// TestAnalysisNormalNoSession: an analysis in a normal instance names no
// agent session.
func TestAnalysisNormalNoSession(t *testing.T) {
	ag, mux, _, root := analystFixture(t)
	u := newSessionUp(t, nil, quickWhy)
	waitIdle(t, ag) // the fixture's turns' titler reads the engine's llm: over before it is swapped
	ag.eng.llm = testGW(u.srv)
	st := startAnalysis(t, mux, asAlice, root, map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "why?"}, 200)
	if a := waitAnalysis(t, ag, mux, root, st["id"].(string)); a["status"] != "done" {
		t.Fatalf("%v %v", a["status"], a["error"])
	}
	if calls := u.seen(); len(calls) == 0 || calls[0].handle != "" {
		t.Fatalf("a normal instance's analysis: %+v", calls)
	}
}
