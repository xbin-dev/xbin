package main

// tile_load_test.go — xbin Agent across a restart (session/load), two
// sessions in one process, compaction, a context overflow, malformed tool
// calls and a prompt's attachments (D342).

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

func TestTileACPLoad(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		switch {
		case r.lastUser() == "plan this" && r.lastTool() == "":
			return tileReply{Think: "Planning first.", Text: "Here is the plan.", Calls: []tileFakeCall{fcall("c_todo", "todo", map[string]any{
				"summary": "Plan", "items": []map[string]any{{"content": "Do one", "status": "in_progress"}, {"content": "Do two", "status": "pending"}}})}}
		case r.lastTool() != "":
			return tileReply{Text: "Planned."}
		case r.lastUser() == "continue":
			return tileReply{Text: "Continuing from where we were."}
		}
		return tileReply{Text: "ok"}
	})
	env := tileTestEnv(t, f)
	cwd := t.TempDir()
	h, err := startTile(t, env, cwd, tileStart{mode: tileModeAsk, options: map[string]string{"model": "m2", "effort": "low"}})
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := h.c.Session()
	_, from, end := h.prompt("plan this")
	live := h.events()[from:end]
	h.close()

	// a new process reopens it
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	evs := h2.events()
	var replay []acp.Event
	for _, e := range evs {
		if e.Wire != nil && e.Wire.Replay {
			replay = append(replay, e)
		}
	}
	text := func(evs []acp.Event, typ, role string) string {
		var b strings.Builder
		for _, e := range evs {
			var d struct{ Role, Text string }
			_ = json.Unmarshal(e.Data, &d)
			if e.Type == typ && (role == "" || d.Role == role) {
				b.WriteString(d.Text)
			}
		}
		return b.String()
	}
	if got := text(replay, acp.EvMessageDelta, "user"); got != "plan this" {
		t.Fatalf("replayed user text %q", got)
	}
	if got, want := text(replay, acp.EvMessageDelta, "agent"), text(live, acp.EvMessageDelta, "agent"); got != want {
		t.Fatalf("replayed agent text %q, live %q", got, want)
	}
	if got := text(replay, acp.EvThoughtDelta, ""); got != "Planning first." {
		t.Fatalf("replayed thought %q", got)
	}
	count := func(evs []acp.Event, typ string) int {
		n := 0
		for _, e := range evs {
			if e.Type == typ {
				n++
			}
		}
		return n
	}
	if count(replay, acp.EvToolCall) != 1 || count(replay, acp.EvPlan) != 1 || count(replay, acp.EvTurnEnd) != 0 {
		t.Fatalf("replay:\n%s", dumpEvents(replay))
	}
	if h2.c.Mode() != tileModeAsk {
		t.Fatalf("mode after load %q", h2.c.Mode())
	}
	stop, from, end := h2.prompt("continue")
	if stop != "end_turn" || h2.text(from, end, false) != "Continuing from where we were." {
		t.Fatalf("after load: %q %q", stop, h2.text(from, end, false))
	}
	calls := f.calls("turn")
	last := calls[len(calls)-1]
	if !last.has("plan this") || last.Model != "m2" || last.Effort != "low" {
		t.Fatalf("the reopened conversation's request: model %q effort %q, has the earlier turn: %v", last.Model, last.Effort, last.has("plan this"))
	}
	h2.close()

	// one this home doesn't keep
	if _, err := startTile(t, env, cwd, tileStart{resume: "xa-0123456789abcdef01234567"}); err == nil || !strings.Contains(err.Error(), "doesn't keep") {
		t.Fatalf("load of an unknown session: %v", err)
	}
	if _, err := startTile(t, env, cwd, tileStart{resume: "../../etc/passwd"}); err == nil {
		t.Fatal("a path was taken for a session id")
	}
}

// TestTileACPLoadMidTurn: a process that ended in the middle of a turn
// leaves the conversation to be cancelled when it is reopened — nothing
// runs on with no prompt open.
func TestTileACPLoadMidTurn(t *testing.T) { loadMidTurn(t, midTurn{}) }

// TestTileACPLoadMidTurnLatePump: the reopened session's log is read
// before the harness's pump has copied any of the replay into it (the
// order TestTileACPLoadMidTurn once failed in, "0 notes", under load):
// the replay arrives before session/load's answer, so a read after
// startTile has all of it.
func TestTileACPLoadMidTurnLatePump(t *testing.T) {
	loadMidTurn(t, midTurn{reopen: tileStart{holdPump: true}})
}

// TestTileACPLoadMidTurnTeardownFirst: the process's end closes the
// session's database while the turn's actor is still out in the model
// call that end cancelled — held there until the database has closed.
// What it does then lands nowhere: the conversation is left running, and
// the reopen cancels it.
func TestTileACPLoadMidTurnTeardownFirst(t *testing.T) {
	loadMidTurn(t, midTurn{teardownFirst: true})
}

// TestTileACPLoadMidTurnActorFirst: the engine is stopped as the
// process's end stops it, and the turn's actor unwinds the cancelled
// model call to its end while the database is still open; only then does
// the process end. The unwinding writes nothing: the conversation is
// left running, and the reopen cancels it.
func TestTileACPLoadMidTurnActorFirst(t *testing.T) {
	loadMidTurn(t, midTurn{actorFirst: true})
}

// midTurn is one way TestTileACPLoadMidTurn's first process ends, and
// what the second one's harness does.
type midTurn struct {
	teardownFirst bool      // the database closes before the turn's actor has unwound
	actorFirst    bool      // the turn's actor has unwound before the database closes
	reopen        tileStart // the second process's start (its resume is set)
}

// loadMidTurn: a process ends while its turn's model call hangs; the
// session reopened in a new process says once, in its replay, that the
// turn was cancelled because the process ended, and goes on.
func loadMidTurn(t *testing.T, how midTurn) {
	tileTest(t)
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastUser() == "hang" {
			return tileReply{Gate: never}
		}
		return tileReply{Text: "back"}
	})
	env := tileTestEnv(t, f)
	cwd := t.TempDir()
	var first *tileSession
	tileOpened = func(ss *tileSession) {
		if first == nil {
			first = ss
		}
	}
	t.Cleanup(func() { tileOpened = nil })
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := h.c.Session()
	eng := first.eng
	held := &heldCall{let: make(chan struct{})}
	if how.teardownFirst {
		conn := tileLLMConn.Load() // this process's connector
		held.base, conn.http.Transport = conn.http.Transport, held
	}
	if err := h.c.Send(context.Background(), "hang"); err != nil {
		t.Fatal(err)
	}
	tileWait(t, "the model call", func() bool { return len(f.calls("turn")) == 1 })
	switch {
	case how.actorFirst:
		eng.BeginShutdown() // what the end's Shutdown does first: the call is cancelled
		if idle := engineIdle(eng); idle != nil {
			<-idle // every actor has unwound
		}
		if st := storedRun(t, env, sid, "status"); !active(st) {
			t.Fatalf("the actor left the conversation %q before the process ended", st)
		}
		h.close()
	case how.teardownFirst:
		h.close() // Shutdown gives up on the held actor after its wait; the database closes
		idle := engineIdle(eng)
		if idle == nil {
			t.Fatal("the turn's actor unwound before the database closed")
		}
		close(held.let)
		<-idle
	default:
		h.close()
	}
	if st := storedRun(t, env, sid, "status"); !active(st) {
		t.Fatalf("the ended process left the conversation %q, not mid-turn", st)
	}
	st := how.reopen
	st.resume = sid
	h2, err := startTile(t, env, cwd, st)
	if err != nil {
		t.Fatal(err)
	}
	notes := 0
	for _, e := range h2.events() {
		var d map[string]any
		_ = json.Unmarshal(e.Data, &d)
		if e.Type == acp.EvToolCall && strings.Contains(firstTextOf(d), "process ended before this turn finished") {
			notes++
			if e.Wire == nil || !e.Wire.Replay {
				t.Fatal("the cancel's note came outside the replay")
			}
		}
	}
	if notes != 1 {
		t.Fatalf("%d notes of the cancelled turn:\n%s", notes, dumpEvents(h2.events()))
	}
	if stop, _, _ := h2.prompt("hello"); stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	if n := len(f.calls("turn")); n != 2 {
		t.Fatalf("%d model calls: the old turn ran on", n)
	}
}

// TestTileACPEndMidTitle: the agent's end comes after the titler has its
// title and before it writes it. The end waits for it: the title is kept,
// and nothing of the titler runs once the agent has ended — it once wrote
// into a closed session's files after the end (TestTileACPLoadMidTurn's
// "TempDir RemoveAll cleanup: … directory not empty" under load).
func TestTileACPEndMidTitle(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply { return tileReply{Text: "back"} })
	env := tileTestEnv(t, f)
	var eng *Engine
	titled := make(chan struct{})
	tileOpened = func(ss *tileSession) {
		eng = ss.eng
		ss.eng.llm = &endMidTitle{LLM: ss.eng.llm, e: ss.eng, titled: titled}
	}
	t.Cleanup(func() { tileOpened = nil })
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := h.c.Session()
	if stop, _, _ := h.prompt("hello"); stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	select {
	case <-titled:
	case <-time.After(15 * time.Second):
		t.Fatal("no title call within 15s")
	}
	h.close()
	eng.titleMu.Lock()
	naming := len(eng.titling)
	eng.titleMu.Unlock()
	if naming != 0 {
		t.Fatal("the titler runs on after the agent ended")
	}
	if got := storedRun(t, env, sid, "title_src"); got != "auto" {
		t.Fatalf("the title the titler had is lost (title_src %q)", got)
	}
}

// endMidTitle holds the titler's answered call until its engine begins
// to stop.
type endMidTitle struct {
	LLM
	e      *Engine
	titled chan struct{}
}

func (l *endMidTitle) Chat(ctx context.Context, req LLMRequest, on func(LLMEvent)) (LLMReply, error) {
	r, err := l.LLM.Chat(ctx, req, on)
	if req.Purpose == "title" && err == nil {
		close(l.titled)
		<-l.e.closingCh
	}
	return r, err
}

// heldCall is a connector transport that keeps a model call whose
// context has ended (and the actor making it) from returning until let is
// closed.
type heldCall struct {
	base http.RoundTripper
	let  chan struct{}
}

func (c *heldCall) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(r)
	if err != nil && r.Context().Err() != nil {
		<-c.let
	}
	return resp, err
}

// engineIdle is what a stopping engine closes once its last actor has
// ended (nil: none was left when it began stopping, or it has closed).
func engineIdle(e *Engine) chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.idleCh
}

// storedRun is a column of the session's conversation as its database
// file holds it (read without the engine, nothing migrated).
func storedRun(t *testing.T, env tileEnv, sid, col string) string {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(filepath.Join(env.StateDir, sid+".db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(`SELECT `+col+` FROM runs WHERE id=(SELECT CAST(v AS INTEGER) FROM settings WHERE k=?)`, setTileRoot).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestTileACPTwoSessions: one process, two sessions at once — two
// databases, two engines (sdk/acp's client opens one per process: this
// speaks the frames itself).
func TestTileACPTwoSessions(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply { return tileReply{Text: "answer to " + r.lastUser()} })
	env := tileTestEnv(t, f)
	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- tileServe(context.Background(), ar, aw, env); _ = aw.Close() }()
	conn := acp.NewConn(cr, cw)
	updates := make(chan map[string]any, 256)
	conn.OnNotify = func(m *acp.Message) {
		var p struct {
			SessionID string         `json:"sessionId"`
			Update    map[string]any `json:"update"`
		}
		_ = json.Unmarshal(m.Params, &p)
		p.Update["_sid"] = p.SessionID
		updates <- p.Update
	}
	go func() { _ = conn.Serve() }()
	var init map[string]any
	if err := conn.Call(acp.MInitialize, acp.InitializeParams{ProtocolVersion: 1}, &init); err != nil {
		t.Fatal(err)
	}
	caps := init["agentCapabilities"].(map[string]any)
	if caps["loadSession"] != true || caps["mcpCapabilities"].(map[string]any)["http"] != true || init["_meta"].(map[string]any)["steering"].(map[string]any)["supported"] != true {
		t.Fatalf("initialize: %v", init)
	}
	var ids []string
	for range 2 {
		var res acp.SessionNewResult
		if err := conn.Call(acp.MSessionNew, map[string]any{"cwd": t.TempDir(), "mcpServers": []any{}}, &res); err != nil {
			t.Fatal(err)
		}
		if res.Modes == nil || len(res.ConfigOptions) != 2 {
			t.Fatalf("session/new: %+v", res)
		}
		ids = append(ids, res.SessionID)
	}
	results := make(chan string, 2)
	for i, id := range ids {
		go func() {
			var r acp.PromptResult
			err := conn.Call(acp.MSessionPrompt, acp.PromptParams{SessionID: id, Prompt: []acp.ContentBlock{{Type: "text", Text: "q" + string(rune('1'+i))}}}, &r)
			if err != nil {
				results <- err.Error()
				return
			}
			results <- r.StopReason
		}()
	}
	for range 2 {
		if r := <-results; r != "end_turn" {
			t.Fatalf("prompt: %s", r)
		}
	}
	said := map[string]string{}
	for len(updates) > 0 {
		u := <-updates
		if u["sessionUpdate"] == acp.UpAgentChunk {
			said[u["_sid"].(string)] += u["content"].(map[string]any)["text"].(string)
		}
	}
	if said[ids[0]] != "answer to q1" || said[ids[1]] != "answer to q2" {
		t.Fatalf("answers %v", said)
	}
	for _, id := range ids {
		if _, err := os.Stat(filepath.Join(env.StateDir, id+".db")); err != nil {
			t.Fatal(err)
		}
	}
	_ = cw.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the agent didn't end with its stdin")
	}
}

// TestTileACPCompaction: a model with a small window — old tool results
// are shortened and the oldest turns summarized, said as a card.
func TestTileACPCompaction(t *testing.T) {
	tileTest(t)
	tileExtraTools = append(tileExtraTools, tileExtraTool{
		spec: toolSpec{Type: "function", Function: funcDef{Name: "dump", Description: "test", Parameters: obj(nil, map[string]any{})}},
		run: func(context.Context, map[string]any) (string, error) {
			return strings.Repeat("log line of a build\n", 400), nil
		}})
	n := 0
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if n < 8 {
			n++
			return tileReply{Calls: []tileFakeCall{fcall("c"+itoa(int64(n)), "dump", map[string]any{"summary": "Dump"})}}
		}
		return tileReply{Text: "done dumping"}
	})
	env := tileTestEnv(t, f)
	env.LLMModels = []acp.ConnectorModel{{ID: "small", Context: 16000}}
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	stop, from, end := h.prompt("dump a lot")
	if stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	cards := 0
	for _, c := range h.ofType(from, end, acp.EvToolCall) {
		if c["title"] == "Compacted the conversation" {
			cards++
			if txt := firstTextOf(c); !strings.Contains(txt, "past its budget") {
				t.Fatalf("compaction card %q", txt)
			}
		}
	}
	if cards == 0 {
		t.Fatalf("no compaction with a 16000-token window:\n%s", dumpEvents(h.events()[from:end]))
	}
	if len(f.calls("turn")) < 9 {
		t.Fatalf("%d calls", len(f.calls("turn")))
	}
}

func firstTextOf(c map[string]any) string {
	list, _ := c["content"].([]any)
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			if inner, ok := m["content"].(map[string]any); ok {
				s, _ := inner["text"].(string)
				return s
			}
		}
	}
	return ""
}

// TestTileACPOverflow: the provider answers a context overflow — the
// conversation is compacted once and the call made again.
func TestTileACPOverflow(t *testing.T) {
	tileTest(t)
	overflowed := 0
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastUser() == "big" && overflowed == 0 {
			overflowed++
			return tileReply{Status: 400, Body: `{"error":{"message":"This model's maximum context length is 8192 tokens. However, your messages resulted in 9000 tokens.","code":"context_length_exceeded"}}`}
		}
		return tileReply{Text: "fits now"}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("hello")
	stop, from, end := h.prompt("big")
	if stop != "end_turn" || h.text(from, end, false) != "fits now" {
		t.Fatalf("stop %q text %q:\n%s", stop, h.text(from, end, false), dumpEvents(h.events()[from:end]))
	}
	noted := false
	for _, c := range h.ofType(from, end, acp.EvToolCall) {
		noted = noted || strings.Contains(c["title"].(string), "context window was full")
	}
	if !noted || len(f.calls("turn")) != 3 {
		t.Fatalf("noted %v, %d turn calls", noted, len(f.calls("turn")))
	}
	// an overflow again on the retried call: the turn stops, in words
	f.mu.Lock()
	f.script = func(r *tileReq) tileReply {
		return tileReply{Status: 400, Body: `{"error":{"message":"prompt is too long: 300000 tokens > 200000 maximum"}}`}
	}
	f.mu.Unlock()
	stop, from, end = h.prompt("bigger")
	if stop != "end_turn" || !strings.Contains(h.text(from, end, false), "prompt is too long") {
		t.Fatalf("second overflow: %q %q", stop, h.text(from, end, false))
	}
}

// TestTileACPMalformedCalls: arguments that aren't JSON, a number as a
// string, an unknown tool — each a tool error the model sees, never a
// failed turn; the obvious ones repaired.
func TestTileACPMalformedCalls(t *testing.T) {
	tileTest(t)
	var got []map[string]any
	tileExtraTools = append(tileExtraTools, tileExtraTool{
		spec: toolSpec{Type: "function", Function: funcDef{Name: "count", Description: "test", Parameters: obj([]string{"n"}, map[string]any{
			"n": intProp("n"), "loud": boolProp("loud"), "tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}})}},
		run: func(_ context.Context, args map[string]any) (string, error) {
			got = append(got, args)
			return "counted", nil
		}})
	step := 0
	var results []string
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if res := r.lastTool(); res != "" {
			results = append(results, res)
		}
		step++
		switch step {
		case 1:
			return tileReply{Calls: []tileFakeCall{{ID: "c1", Name: "count", Args: `{"n": 3, "summary": "Count"`}}} // cut off
		case 2:
			return tileReply{Calls: []tileFakeCall{{ID: "c2", Name: "count", Args: `{"n": "7", "loud": "true", "tags": "red", "summary": "Count"}`}}}
		case 3:
			return tileReply{Calls: []tileFakeCall{{ID: "c3", Name: "frobnicate", Args: `{}`}}}
		case 4:
			return tileReply{Calls: []tileFakeCall{{ID: "c4", Name: "count", Args: `{"loud": 1}`}}}
		case 5:
			return tileReply{Calls: []tileFakeCall{{ID: "c5", Name: "count", Args: `"{\"n\": 2}"`}}}
		}
		return tileReply{Text: "done"}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	if stop, _, _ := h.prompt("count"); stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	if len(results) != 5 {
		t.Fatalf("results %q", results)
	}
	for i, want := range []string{"aren't a JSON object", "counted", `there is no tool "frobnicate"`, "count needs n", "counted"} {
		if !strings.Contains(results[i], want) {
			t.Errorf("call %d answered %q, want %q", i+1, results[i], want)
		}
	}
	if len(got) != 2 || got[0]["n"] != 7.0 || got[0]["loud"] != true || len(got[0]["tags"].([]any)) != 1 || got[1]["n"] != 2.0 {
		t.Fatalf("the tool got %v", got)
	}
}

// TestTileACPAttachments: a prompt's image, small text file and other
// file, as xbind's client sends them.
func TestTileACPAttachments(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply { return tileReply{Text: "seen"} })
	env := tileTestEnv(t, f)
	drop := t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	c := acp.NewWith(acp.ClientOptions{Drop: func(_ context.Context, _ *acp.Conn, a acp.Attachment) (string, error) {
		p := filepath.Join(drop, a.Name)
		return p, os.WriteFile(p, a.Data, 0o600)
	}})
	go func() {
		for range c.Events() {
		}
	}()
	done := make(chan int, 1)
	spawn := func(_ context.Context, cfg acp.Config) (*acp.Process, error) {
		cr, aw := io.Pipe()
		ar, cw := io.Pipe()
		go func() { done <- tileServe(ctx, ar, aw, env); _ = aw.Close() }()
		return &acp.Process{Stdin: cw, Stdout: cr, Kill: func() { _ = cw.Close() }}, nil
	}
	if err := c.Start(ctx, acp.Config{Provider: acp.Provider{ID: "xbin"}, Cwd: t.TempDir(), Spawn: spawn, Perms: acp.NewPermissions()}); err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 64))
	err := c.Prompt(ctx, acp.Prompt{Text: "look at these", Attachments: []acp.Attachment{
		{Name: "shot.png", Mime: "image/png", Data: png},
		{Name: "notes.txt", Mime: "text/plain", Data: []byte("remember the milk")},
		{Name: "data.bin", Mime: "application/octet-stream", Data: []byte{0, 1, 2, 3}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tileWait(t, "the turn", func() bool { return len(f.calls("turn")) == 1 && c.Status() == acp.StatusIdle })
	r := f.calls("turn")[0]
	u := r.lastUser()
	for _, want := range []string{"look at these", "remember the milk", "data.bin", filepath.Join(drop, "data.bin"), "shot.png"} {
		if !strings.Contains(u, want) && !r.has(want) {
			t.Errorf("the model's request lacks %q: %q", want, u)
		}
	}
	img := false
	for _, m := range r.Msgs {
		if parts, ok := m["content"].([]any); ok {
			for _, p := range parts {
				img = img || p.(map[string]any)["type"] == "image_url"
			}
		}
	}
	if !img {
		t.Fatal("the image didn't reach the model")
	}
	_ = c.Close()
	<-done
}

// TestTileACPStepCap: a turn that never stops calling tools ends at the
// engine's step cap — ACP's max_turn_requests — and the session goes on.
func TestTileACPStepCap(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastUser() == "stop" {
			return tileReply{Text: "stopped"}
		}
		return tileReply{Calls: []tileFakeCall{fcall("", "memory_get", map[string]any{"key": "x", "summary": "Look"})}}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	stop, from, end := h.prompt("loop")
	if stop != "max_turn_requests" {
		t.Fatalf("stop %q", stop)
	}
	capped := false
	for _, c := range h.ofType(from, end, acp.EvToolCall) {
		capped = capped || strings.Contains(c["title"].(string), "maxTurnSteps")
	}
	if !capped || len(f.calls("turn")) != 96 {
		t.Fatalf("capped card %v, %d calls", capped, len(f.calls("turn")))
	}
	if stop, _, _ := h.prompt("stop"); stop != "end_turn" {
		t.Fatalf("after the cap: %q", stop)
	}
}

// TestTileWindowWhenXbindGaveNone: xbind's list names the model without a
// window (its connector hadn't read the upstream's list yet) — the
// session's window comes from the connector's own list, as its usage
// update says, instead of an assumed budget for the session's life.
func TestTileWindowWhenXbindGaveNone(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply { return tileReply{Text: "hi"} })
	env := tileTestEnv(t, f)
	env.LLMModel = "m1"
	env.LLMModels = []acp.ConnectorModel{{ID: "m1"}, {ID: "m2", Context: 64000}}
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h.prompt("hello")
	var usage map[string]any
	for _, st := range h.ofType(from, end+1, acp.EvStatus) {
		if u, ok := st["usage"].(map[string]any); ok {
			usage = u
		}
	}
	if usage == nil || usage["size"] != float64(128000) {
		t.Fatalf("usage %v: the window isn't the connector's", usage)
	}
}
