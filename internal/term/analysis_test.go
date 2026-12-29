package term

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/xbinagent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// analysisRig is xbinTraceRig with the door's registry — the analyst's
// tools beside an ordinary tool of the door's (plain_tool) — and the holds
// recorded.
func analysisRig(t *testing.T) (*agentRig, auth.Principal, string, *[]string) {
	t.Helper()
	r, carol, id := xbinTraceRig(t)
	reg := agenttools.New("test")
	reg.MustRegister(agenttools.Tool{Name: "plain_tool", Description: "an ordinary door tool", Schema: json.RawMessage(`{"type":"object"}`),
		Handle: func(context.Context, agenttools.Session, json.RawMessage) (agenttools.Result, error) {
			return agenttools.Result{Text: "plain"}, nil
		}})
	r.m.RegisterAnalystTools(reg)
	r.m.AgentTools = reg
	var mu sync.Mutex
	holds := []string{}
	r.m.TurnHold = func(sid string, _ []HeldTile, on bool) {
		mu.Lock()
		holds = append(holds, sid)
		mu.Unlock()
	}
	t.Cleanup(r.m.CloseAnalyses)
	return r, carol, id, &holds
}

// analyses is one of the analyses' reads of live session id for p.
func analyses(t *testing.T, r *agentRig, p auth.Principal, id, read string, req any) (map[string]any, *tracewire.Error) {
	t.Helper()
	raw, _ := json.Marshal(req)
	out, terr := r.m.TraceAnalyses(context.Background(), p, false, HistoryScope{}, id, read, raw)
	if terr != nil {
		return nil, terr
	}
	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%s: %v: %s", read, err, out)
	}
	return v, nil
}

// startAnalysis starts one and answers its id.
func startAnalysis(t *testing.T, r *agentRig, p auth.Principal, id string, req map[string]any) string {
	t.Helper()
	got, terr := analyses(t, r, p, id, tracewire.ReadAnalyse, req)
	if terr != nil {
		t.Fatalf("start %v: %s (%s)", req, terr.Message, terr.Code)
	}
	if got["status"] != "running" || got["budget"] == nil {
		t.Fatalf("started: %v", got)
	}
	return got["id"].(string)
}

// endedAnalysis waits for analysis aid to end and answers it, whole.
func endedAnalysis(t *testing.T, r *agentRig, p auth.Principal, id, aid string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		a, terr := analyses(t, r, p, id, tracewire.ReadAnalysis, map[string]any{"id": aid})
		if terr != nil {
			t.Fatalf("analysis %s: %s", aid, terr.Message)
		}
		if a["status"] != "running" {
			return a
		}
		if time.Now().After(deadline) {
			t.Fatalf("analysis %s still running: %v", aid, a)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func claimsOf(a map[string]any) []map[string]any {
	var out []map[string]any
	ans, _ := a["answer"].(map[string]any)
	cs, _ := ans["claims"].([]any)
	for _, c := range cs {
		out = append(out, c.(map[string]any))
	}
	return out
}

// covers D356 (stage B) — "Why?" on an xbin Agent session end to end in
// xbind, with the scripted agent as xbin Agent's program both as the
// session and as the hidden analysis session (isolation off): the offer
// (the connector's models, the budgets), the start, the door's tools read
// the bound session, the emit's check in xbind (a citation moved, one
// repaired in the one round; one wrong twice kept as rejected, its claim
// unsupported), the result kept by the session's own program (its file in
// the person's home, written by that program) and listed from it once xbind
// forgot it; stop, an analyst that writes nothing, the ceiling.
func TestAnalysisOfAnXbinAgentSession(t *testing.T) {
	r, carol, id, holds := analysisRig(t)
	head, terr := r.m.SessionTrace(context.Background(), id, carol)
	if terr != nil || !r.m.MayAnalyse(carol, head) {
		t.Fatalf("carol may not analyse her own session: %v", terr)
	}
	page, terr := analyses(t, r, carol, id, tracewire.ReadAnalyses, nil)
	if terr != nil {
		t.Fatal(terr.Message)
	}
	offer, _ := page["offer"].(map[string]any)
	if offer == nil || offer["model"] != "up/m1" || !slices.Equal(anyStrings(offer["models"]), []string{"up/m1", "up/m2"}) || offer["why"] == nil || offer["perPerson"] != float64(analysisPerPerson) {
		t.Fatalf("the offer: %v", page)
	}
	// where the session's program keeps its analyses: each "why" below waits for its
	// own there (kept as it ends, by a goroutine) before the listing reads them from it
	kept := filepath.Join(HomeDir(r.root, "carol"), ".local", "state", "xbin-agent", "fake-1.analyses.json")

	t.Run("why: a citation moved, one repaired, kept by the session's program", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why did it read that?"})
		a := endedAnalysis(t, r, carol, id, aid)
		cl := claimsOf(a)
		if a["status"] != "done" || a["rounds"] != float64(2) || len(cl) != 2 || cl[0]["supported"] != true || cl[1]["supported"] != true {
			t.Fatalf("the analysis: %v", a)
		}
		c0 := cl[0]["cites"].([]any)[0].(map[string]any)
		if c0["ok"] != true || c0["fixed"] != true {
			t.Errorf("the first citation was not moved and verified: %v", c0)
		}
		if used, _ := a["used"].(map[string]any); used == nil || used["calls"] != float64(4) || used["tokens"] != float64(4000) {
			t.Errorf("used: %v", a["used"])
		}
		if a["run"] != "" || a["by"] != "carol" || a["model"] != "up/m1" {
			t.Errorf("its fields: %v", a)
		}
		r.waitFile(t, kept, aid)
		// the order forced: a model call the hidden session reports after the analysis
		// ended (the scripted analyst's turn says one as it ends, after the emit's
		// answer, and a session's next call races its end) is not the analysis's —
		// what it used is final at its end, as its kept copy says
		late, _ := json.Marshal(map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": sdkacp.UpUsage, "used": 42, "size": 1000}})
		r.m.analysisNotify(r.m.analyses.get(aid), nil, &sdkacp.Message{Method: sdkacp.MSessionUpdate, Params: late})
		a = endedAnalysis(t, r, carol, id, aid)
		if used, _ := a["used"].(map[string]any); used == nil || used["calls"] != float64(4) || used["tokens"] != float64(4000) {
			t.Errorf("used, after a call its ended session reported: %v", a["used"])
		}
		b, err := os.ReadFile(kept)
		var keptAll []map[string]any
		if err != nil || json.Unmarshal(b, &keptAll) != nil {
			t.Fatalf("the kept analyses: %v %s", err, b)
		}
		for _, k := range keptAll {
			if used, _ := k["used"].(map[string]any); k["id"] == aid && (used == nil || used["calls"] != float64(4) || used["tokens"] != float64(4000)) {
				t.Errorf("the kept copy's used: %v", k["used"])
			}
		}
	})

	t.Run("why: a citation wrong twice is rejected, its claim unsupported", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why? cite wrong twice"})
		a := endedAnalysis(t, r, carol, id, aid)
		cl := claimsOf(a)
		rej, _ := a["rejected"].([]any)
		if a["status"] != "done" || len(cl) != 2 || cl[0]["supported"] != true || cl[1]["supported"] != false || len(rej) != 1 {
			t.Fatalf("the analysis: %v", a)
		}
		if why, _ := rej[0].(map[string]any)["why"].(string); why == "" {
			t.Errorf("the rejected citation says no why: %v", rej[0])
		}
		r.waitFile(t, kept, aid)
	})

	t.Run("listed from the session's program once xbind forgot it", func(t *testing.T) {
		defer swap(&analysisEndedFor, 0)()
		page, terr := analyses(t, r, carol, id, tracewire.ReadAnalyses, nil)
		items, _ := page["items"].([]any)
		if terr != nil || len(items) < 2 || items[0].(map[string]any)["status"] != "done" {
			t.Fatalf("analyses: %v %v", page, terr)
		}
		first := items[len(items)-1].(map[string]any)["id"].(string)
		a, terr := analyses(t, r, carol, id, tracewire.ReadAnalysis, map[string]any{"id": first})
		if terr != nil || len(claimsOf(a)) != 2 {
			t.Fatalf("the kept analysis: %v %v", a, terr)
		}
	})

	t.Run("stopped", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why, slowly?"})
		time.Sleep(300 * time.Millisecond)
		s, terr := analyses(t, r, carol, id, ReadStop, map[string]any{"id": aid})
		if terr != nil || s["status"] != "stopped" || !strings.Contains(s["error"].(string), "stopped by carol") {
			t.Fatalf("stop: %v %v", s, terr)
		}
		if a := endedAnalysis(t, r, carol, id, aid); a["status"] != "stopped" {
			t.Fatalf("after the stop: %v", a)
		}
	})

	t.Run("an analyst that writes nothing", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why? no emit"})
		a := endedAnalysis(t, r, carol, id, aid)
		if a["status"] != "error" || !strings.Contains(a["error"].(string), "without writing its result with answer_emit") {
			t.Fatalf("the analysis: %v", a)
		}
	})

	t.Run("the ceiling", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why? spend"})
		a := endedAnalysis(t, r, carol, id, aid)
		if a["status"] != "error" || !strings.Contains(a["error"].(string), "ceiling") {
			t.Fatalf("the analysis: %v", a)
		}
	})

	t.Run("an overview", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "overview", "target": map[string]any{}})
		a := endedAnalysis(t, r, carol, id, aid)
		ov, _ := a["overview"].(map[string]any)
		if a["status"] != "done" || ov == nil || len(ov["phases"].([]any)) != 2 {
			t.Fatalf("the overview: %v", a)
		}
	})

	for _, h := range *holds {
		if h != id {
			t.Errorf("a hidden session held the tile: %s", h)
		}
	}
}

func anyStrings(v any) []string {
	l, _ := v.([]any)
	out := []string{}
	for _, x := range l {
		out = append(out, x.(string))
	}
	return out
}

func swap[T any](p *T, v T) func() {
	old := *p
	*p = v
	return func() { *p = old }
}

// waitFile waits for path to exist and hold want.
func (r *agentRig) waitFile(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s holds no %s", path, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// covers D356 (stage B) — who may start an analysis of a session: its
// person, signed in as themselves; an admin's pass, view-as, her own
// terminal's or agent session's token, her workspace agent and the owner
// token get the trace's own refusal, and another person learns nothing.
func TestAnalysisWhoMayStart(t *testing.T) {
	r, carol, id, _ := analysisRig(t)
	state := filepath.Join(HomeDir(r.root, "carol"), ".local", "state", "xbin-agent") // where the session's program keeps its own
	why := map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why?"}
	token := auth.Principal{UserID: "carol", Via: "terminal", User: carol.User}
	viewAs := auth.Principal{UserID: "carol", Via: "session", User: carol.User, Impersonator: "root"}
	wsAgent := auth.Principal{UserID: "carol", Via: "delegate", User: carol.User, Agent: "agents/carol"}
	for _, c := range []struct {
		name string
		p    auth.Principal
		want []string // the codes the trace's gate answers
	}{
		{"an admin's pass", adminPerson("root"), []string{tracewire.Unsupported}},
		{"the owner token", auth.Principal{Owner: true}, []string{tracewire.Unsupported}},
		{"view-as", viewAs, []string{tracewire.Unsupported, tracewire.Forbidden}},
		{"her terminal's or agent session's token", token, []string{tracewire.Unsupported}},
		{"her workspace agent", wsAgent, []string{tracewire.Unsupported, tracewire.Forbidden}},
		{"another person", member("dave", "apps/x"), []string{tracewire.NotFound}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, reads := r.m.SessionTrace(context.Background(), id, c.p)
			_, terr := analyses(t, r, c.p, id, tracewire.ReadAnalyse, why)
			if terr == nil || !slices.Contains(c.want, terr.Code) || reads == nil || reads.Code != terr.Code {
				t.Fatalf("start: %v, the reads %v, want one of %v (the reads' own)", terr, reads, c.want)
			}
			if _, terr := analyses(t, r, c.p, id, tracewire.ReadAnalyses, nil); terr == nil || terr.Code != reads.Code {
				t.Fatalf("list: %v, the reads %v", terr, reads)
			}
		})
	}
	t.Run("its person", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, why)
		if a := endedAnalysis(t, r, carol, id, aid); a["status"] != "done" {
			t.Fatalf("%v", a)
		}
		r.waitFile(t, filepath.Join(state, "fake-1.analyses.json"), aid) // (kept as it ends, by a goroutine that makes the directory too)
	})

	// ended: its history's gate, the same rule
	if _, err := r.m.AgentPrompt(context.Background(), id, "hello"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == "turn.end" })
	r.endSession(t, id)
	hist := r.m.ListHistory(HistoryOf(carol), "apps/x", nil)
	if len(hist) != 1 {
		t.Fatalf("history: %+v", hist)
	}
	hid := hist[0].ID
	if err := os.WriteFile(filepath.Join(state, hist[0].ACPSessionID+".db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.m.CloseTraceReaders)
	for _, c := range []struct {
		name string
		p    auth.Principal
	}{
		{"ended: her terminal's or agent session's token", token},
		{"ended: view-as", viewAs},
		{"ended: an admin (not their history)", adminPerson("root")},
	} {
		t.Run(c.name, func(t *testing.T) {
			raw, _ := json.Marshal(why)
			_, reads := r.m.HistoryTrace(c.p, HistoryOf(c.p), hid)
			_, terr := r.m.TraceAnalyses(context.Background(), c.p, true, HistoryOf(c.p), hid, tracewire.ReadAnalyse, raw)
			if terr == nil || reads == nil || terr.Code != reads.Code {
				t.Fatalf("start: %v, the reads %v", terr, reads)
			}
		})
	}
	t.Run("ended: its person", func(t *testing.T) {
		raw, _ := json.Marshal(why)
		out, terr := r.m.TraceAnalyses(context.Background(), carol, true, HistoryOf(carol), hid, tracewire.ReadAnalyse, raw)
		if terr != nil {
			t.Fatalf("start: %v", terr)
		}
		var st struct{ ID string }
		_ = json.Unmarshal(out, &st)
		deadline := time.Now().Add(60 * time.Second)
		for {
			raw, _ := json.Marshal(map[string]string{"id": st.ID})
			got, terr := r.m.TraceAnalyses(context.Background(), carol, true, HistoryOf(carol), hid, tracewire.ReadAnalysis, raw)
			if terr != nil {
				t.Fatal(terr.Message)
			}
			var a struct{ Status, Error string }
			_ = json.Unmarshal(got, &a)
			if a.Status == "done" {
				break
			}
			if a.Status != "running" || time.Now().After(deadline) {
				t.Fatalf("the analysis of the ended session: %s", got)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// covers D356 (stage B) — the binding and the door: the analyst's tools
// are offered to the one hidden session xbind opened for a running
// analysis — not to another session of the same person on the same tile,
// not to a session that names the analysis without being its session —,
// no tool of the analyst names a target (their schemas), the hidden
// session is offered nothing else of the door and holds no credential,
// after the end its tools answer nothing, and it is in no listing, no
// history and holds no build.
func TestAnalysisSessionIsBoundAndHidden(t *testing.T) {
	r, carol, id, holds := analysisRig(t)
	ctx := context.Background()
	other := r.openLLM(t, carol, AgentOpen{})
	before := len(r.m.List())
	histBefore := len(r.m.ListHistory(HistoryOf(carol), "apps/x", nil))
	aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why, slowly?"})
	a := r.m.analyses.get(aid)
	deadline := time.Now().Add(20 * time.Second)
	for r.m.analysisOf(a.doorSession()) == nil || func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.stopSess == nil }() {
		if time.Now().After(deadline) {
			t.Fatal("the hidden session did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	list := func(s agenttools.Session) []string {
		raw, rerr := r.m.AgentTools.Serve(ctx, s, "tools/list", nil)
		if rerr != nil {
			t.Fatal(rerr)
		}
		var l struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(raw, &l)
		var out []string
		for _, tl := range l.Tools {
			out = append(out, tl.Name)
		}
		return out
	}
	call := func(s agenttools.Session, tool string, args string) (string, bool) {
		raw, rerr := r.m.AgentTools.Serve(ctx, s, "tools/call", json.RawMessage(`{"name":"`+tool+`","arguments":`+args+`}`))
		if rerr != nil {
			t.Fatal(rerr)
		}
		var res struct {
			Content []struct{ Text string }
			IsError bool
		}
		_ = json.Unmarshal(raw, &res)
		return res.Content[0].Text, res.IsError
	}
	analyst := []string{"traj_overview", "traj_calls", "traj_call", "traj_part", "traj_search", "traj_steps", "traj_diff", "traj_compaction", "traj_findings", "answer_emit"}

	t.Run("its hidden session is offered the analyst's tools and nothing else", func(t *testing.T) {
		if got := list(a.doorSession()); !slices.Equal(got, analyst) {
			t.Fatalf("offered %v", got)
		}
		if text, isErr := call(a.doorSession(), "plain_tool", "{}"); !isErr || !strings.Contains(text, "not offered") {
			t.Fatalf("an ordinary door tool from the hidden session: %s", text)
		}
		if text, isErr := call(a.doorSession(), "traj_call", `{"n":12}`); isErr || !strings.Contains(text, "Call 12") {
			t.Fatalf("traj_call: %s", text)
		}
		ds := a.doorSession()
		if ds.API || ds.Principal != nil {
			t.Fatalf("the hidden session holds a credential: %+v", ds)
		}
		if _, ok := ds.Who(); ok {
			t.Fatal("the hidden session acts as someone")
		}
	})

	t.Run("another session of the same person on the same tile can't see or call them", func(t *testing.T) {
		r.m.mu.Lock()
		s := r.m.sessions[other.ID]
		r.m.mu.Unlock()
		ts := s.toolSession(r.m, s.agent.provider)
		if got := list(ts); slices.ContainsFunc(got, func(n string) bool { return strings.HasPrefix(n, "traj_") || strings.HasSuffix(n, "_emit") }) {
			t.Fatalf("offered %v", got)
		}
		for _, tool := range []string{"traj_call", "answer_emit"} {
			if text, isErr := call(ts, tool, `{"n":12}`); !isErr || !strings.Contains(text, "not offered") {
				t.Fatalf("%s from another session: %s", tool, text)
			}
		}
		forged := ts
		forged.Analysis = aid // a session that names the analysis is not its session
		if got := list(forged); len(got) != 0 {
			t.Fatalf("a session naming the analysis was offered %v", got)
		}
	})

	t.Run("no argument names a target", func(t *testing.T) {
		allowed := map[string]bool{"from": true, "to": true, "fields": true, "n": true, "hash": true, "offset": true, "limit": true, "q": true, "kinds": true,
			"a": true, "b": true, "id": true, "claims": true, "phases": true, "edges": true, "decisions": true, "problems": true}
		raw, _ := r.m.AgentTools.Serve(ctx, a.doorSession(), "tools/list", nil)
		var l struct {
			Tools []struct {
				Name        string
				InputSchema struct{ Properties map[string]any }
			}
		}
		_ = json.Unmarshal(raw, &l)
		for _, tl := range l.Tools {
			for p := range tl.InputSchema.Properties {
				if !allowed[p] {
					t.Errorf("%s takes %q", tl.Name, p)
				}
			}
		}
		if _, err := os.Stat(filepath.Join(r.root, "x")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("(the rig's root is not as expected)")
		}
	})

	t.Run("in no listing, no history, no hold", func(t *testing.T) {
		if n := len(r.m.List()); n != before {
			t.Fatalf("the sessions' list grew from %d to %d", before, n)
		}
		for _, row := range r.m.List() {
			if row["id"] == a.sid {
				t.Fatal("the hidden session is listed")
			}
		}
		if _, ok := r.m.Info(a.sid); ok {
			t.Fatal("the hidden session has a directory row")
		}
		if err := r.m.MayDrive(a.sid, carol); !errors.Is(err, ErrNoSession) {
			t.Fatalf("the hidden session is a session to drive: %v", err)
		}
		if slices.Contains(*holds, a.sid) {
			t.Fatal("the hidden session held the tile")
		}
	})

	t.Run("after the end its tools answer nothing", func(t *testing.T) {
		if _, terr := analyses(t, r, carol, id, ReadStop, map[string]any{"id": aid}); terr != nil {
			t.Fatal(terr.Message)
		}
		if got := list(a.doorSession()); len(got) != 0 {
			t.Fatalf("offered after the end: %v", got)
		}
		if text, isErr := call(a.doorSession(), "traj_call", `{"n":12}`); !isErr || !strings.Contains(text, "not offered") {
			t.Fatalf("traj_call after the end: %s", text)
		}
		if a.source() != nil {
			t.Fatal("the binding outlived the analysis")
		}
		if n := len(r.m.ListHistory(HistoryOf(carol), "apps/x", nil)); n != histBefore {
			t.Fatalf("history grew from %d to %d", histBefore, n)
		}
	})

	t.Run("its person signed out: the analysis ends, saying why", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why, slowly?"})
		time.Sleep(200 * time.Millisecond)
		if n := r.m.EndPersonAnalyses("carol", "you were signed out of this workspace, so your analysis was ended"); n != 1 {
			t.Fatalf("ended %d", n)
		}
		got := endedAnalysis(t, r, carol, id, aid)
		if got["status"] != "error" || !strings.Contains(got["error"].(string), "signed out") || r.m.analyses.get(aid).source() != nil {
			t.Fatalf("%v", got)
		}
	})
	_ = sdkacp.TraceKeep
}

// capturedKeeper is the connector's capture as term sees it, keeping
// analyses (CaptureAnalyses) in memory, sealed or not; its golden source
// serves the trajectory (sealed: unavailable).
type capturedKeeper struct {
	readerCapture
	mu     sync.Mutex
	kept   map[string][]byte // aid → the analysis
	paths  []string
	sealed bool
}

func (c *capturedKeeper) PutAnalysis(id, path, aid string, created int64, plain []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return ErrTraceSealed
	}
	c.kept[aid], c.paths = append([]byte(nil), plain...), append(c.paths, path)
	return nil
}
func (c *capturedKeeper) Analyses(id, path string) ([][]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return nil, ErrTraceSealed
	}
	var out [][]byte
	for _, b := range c.kept {
		out = append(out, b)
	}
	return out, nil
}
func (c *capturedKeeper) Analysis(id, path, aid string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.kept[aid]; ok {
		return b, nil
	}
	return nil, ErrTraceNotKept
}

func (c *capturedKeeper) source(t *testing.T) tracewire.Source {
	b, err := os.ReadFile(traceGolden(t))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Engine map[string]json.RawMessage }
	_ = json.Unmarshal(b, &doc)
	var calls map[string]json.RawMessage
	_ = json.Unmarshal(doc.Engine["call"], &calls)
	return tracewire.SourceFunc(func(_ context.Context, read string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
		c.mu.Lock()
		sealed := c.sealed
		c.mu.Unlock()
		if sealed {
			return nil, tracewire.Errorf(tracewire.Unavailable, "the workspace's vault is sealed")
		}
		if read == tracewire.ReadCall {
			var q struct{ N int }
			_ = json.Unmarshal(req, &q)
			if ans, ok := calls[strings.TrimSpace(string(mustJSON(q.N)))]; ok {
				return ans, nil
			}
			return nil, tracewire.Errorf(tracewire.NotFound, "no such call")
		}
		if ans, ok := doc.Engine[read]; ok {
			return ans, nil
		}
		return nil, tracewire.Errorf(tracewire.Unsupported, "not served")
	})
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// covers D356 (stage B) — "Why?" on a coding agent's session the connector
// captured: read under the capture's own gate (its person; an admin's pass
// and her own token get the reads' refusal), run by the hidden session
// through the door on the capture's source, kept by the capture (sealed
// beside it: CaptureAnalyses); the vault sealed while it reads ends it,
// saying why, and keeps nothing; a session nothing captured answers
// unsupported for "why" and "summarise" alike, saying why.
func TestAnalysisOfACapturedSession(t *testing.T) {
	r, _, fc := traceRig(t)
	carol := member("carol", "apps/x")
	c := &capturedKeeper{readerCapture: readerCapture{fc, "carol"}, kept: map[string][]byte{}}
	r.m.LLMCapture = c
	src := c.source(t)
	r.m.ConnectorTrace = func(string) (tracewire.Source, bool) { return src, true }
	r.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	r.m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin}})
	reg := agenttools.New("test")
	r.m.RegisterAnalystTools(reg)
	r.m.AgentTools = reg
	t.Cleanup(r.m.CloseAnalyses)
	info := r.openLLM(t, carol, AgentOpen{LLM: sdkacp.UseConnector})
	id := info.ID
	why := map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why did it read that?"}

	t.Run("its person: the capture's source, kept sealed beside it", func(t *testing.T) {
		got, terr := r.m.SessionTrace(context.Background(), id, carol)
		if terr != nil || !r.m.MayAnalyse(carol, got) {
			t.Fatalf("carol may not analyse: %v", terr)
		}
		aid := startAnalysis(t, r, carol, id, why)
		a := endedAnalysis(t, r, carol, id, aid)
		if a["status"] != "done" || len(claimsOf(a)) != 2 || claimsOf(a)[0]["supported"] != true || a["error"] != "" {
			t.Fatalf("the analysis: %v", a)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			c.mu.Lock()
			_, kept := c.kept[aid]
			c.mu.Unlock()
			if kept {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("not kept by the capture")
			}
			time.Sleep(20 * time.Millisecond)
		}
		defer swap(&analysisEndedFor, 0)()
		page, terr := analyses(t, r, carol, id, tracewire.ReadAnalyses, nil)
		if items, _ := page["items"].([]any); terr != nil || len(items) != 1 || items[0].(map[string]any)["id"] != aid {
			t.Fatalf("the kept list: %v %v", page, terr)
		}
	})

	t.Run("others get the reads' own refusal", func(t *testing.T) {
		for _, p := range []auth.Principal{adminPerson("root"), {UserID: "carol", Via: "terminal", User: carol.User}, member("dave", "apps/x")} {
			_, reads := r.m.SessionTrace(context.Background(), id, p)
			if _, terr := analyses(t, r, p, id, tracewire.ReadAnalyse, why); terr == nil || reads == nil || terr.Code != reads.Code {
				t.Errorf("%+v: %v, the reads' %v", p, terr, reads)
			}
		}
	})

	t.Run("the vault sealed while it reads: ended, nothing kept", func(t *testing.T) {
		aid := startAnalysis(t, r, carol, id, map[string]any{"kind": "why", "target": map[string]any{"call": 12}, "question": "Why, slowly?"})
		time.Sleep(300 * time.Millisecond)
		c.mu.Lock()
		c.sealed = true
		c.mu.Unlock()
		defer func() { c.mu.Lock(); c.sealed = false; c.mu.Unlock() }()
		a := r.m.analyses.get(aid)
		deadline := time.Now().Add(20 * time.Second)
		for a.running() && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		d := a.doc()
		if d.Status != "error" || !strings.Contains(d.Error, "vault") || a.source() != nil {
			t.Fatalf("after the vault was sealed: %+v", d.analysisSum)
		}
		c.mu.Lock()
		_, kept := c.kept[aid]
		c.mu.Unlock()
		if kept {
			t.Fatal("kept while the vault was sealed")
		}
	})

	t.Run("a session nothing captured says why", func(t *testing.T) {
		r.m.ConnectorTrace = func(string) (tracewire.Source, bool) { return nil, false }
		defer func() { r.m.ConnectorTrace = func(string) (tracewire.Source, bool) { return src, true } }()
		for _, req := range []map[string]any{why, {"kind": "overview", "target": map[string]any{}}} {
			_, terr := analyses(t, r, carol, id, tracewire.ReadAnalyse, req)
			if terr == nil || terr.Code != tracewire.Unsupported || !strings.Contains(terr.Message, "were not kept for this session") {
				t.Errorf("%v: %v", req["kind"], terr)
			}
		}
	})
}
