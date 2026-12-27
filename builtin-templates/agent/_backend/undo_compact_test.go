package main

// covers undo_compact.go — a compaction undone puts the conversation back
// exactly: the next request's bytes are those of the same conversation that
// was never compacted, with nothing after it, with turns after it, with a
// summary before it, with outputs it masked; then the one before it can be
// undone. And who may, when it is refused, and that it waits for a turn.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// request is the bytes of run's next model call.
func requestOf(t *testing.T, ag *Agent, id int64, cfg Config) string {
	t.Helper()
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := ag.assembleContext(context.Background(), run, cfg)
	if err != nil {
		t.Fatal(err)
	}
	assertWireValid(t, msgs)
	tb, err := chatCodec{}.build(LLMRequest{Model: "m", Msgs: msgs})
	if err != nil {
		t.Fatal(err)
	}
	return string(tb.b)
}

// foldsOf are the ids of run's compactions that folded turns, oldest first.
func foldsOf(t *testing.T, db *DB, run int64) []int64 {
	t.Helper()
	return scanIDs(db.q.Query(`SELECT id FROM steps WHERE run_id=? AND kind='compaction' AND json_extract(detail, '$.messages')>0 ORDER BY seq`, run))
}

// undoCall is POST /runs/{id}/compact {"undo": step}.
func undoCall(t *testing.T, run, step int64) (int, map[string]string) {
	t.Helper()
	return answerOf(t, serve(handleCompact, "POST", fmt.Sprintf("/runs/%d/compact", run), run, fmt.Appendf(nil, `{"undo": %d}`, step), "application/json"))
}

func answerOf(t *testing.T, w *httptest.ResponseRecorder) (int, map[string]string) {
	t.Helper()
	out := map[string]string{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return w.Code, out
}

// A script of what happens to a conversation, run twice: as it says, and
// with the compactions that are undone in it left out.
type undoTrack struct {
	t     *testing.T
	ag    *Agent
	id    int64
	cfg   Config
	never bool // the undone ones never ran
	tick  int
}

func (u *undoTrack) say(text string) {
	u.t.Helper()
	m := &Message{RunID: u.id, Role: "user", Content: text}
	if _, err := u.ag.db.addMessage(m); err != nil {
		u.t.Fatal(err)
	}
	if err := u.ag.db.recordAsk(m, "human", "alice"); err != nil {
		u.t.Fatal(err)
	}
}

// turn is a person's message, n calls with outputs of 4 KB, and an answer
// that carries its reasoning. counted: its provider's count of the prompt.
func (u *undoTrack) turn(n, counted int) {
	u.t.Helper()
	if u.tick++; u.tick > 1 { // (the run's own request is the first)
		u.say(fmt.Sprintf("question %d", u.tick))
	}
	for k := range n {
		c := tc(fmt.Sprintf("t%dc%d", u.tick, k), "bash", fmt.Sprintf(`{"command":"cat log%d.%d"}`, u.tick, k))
		addAssistantCalls(u.t, u.ag.db, u.id, c)
		addToolResult(u.t, u.ag.db, u.id, c, fmt.Sprintf("OUTPUT %d.%d ", u.tick, k)+strings.Repeat("a line of the log\n", 220))
	}
	meta := mustJSON(msgMeta{Reasoning: "thought it through", ReplayField: "reasoning_content", Model: "m", Wire: "chat"})
	if _, err := u.ag.db.addMessage(&Message{RunID: u.id, Role: "assistant", Content: fmt.Sprintf("answer %d: %s", u.tick, strings.Repeat("words of it ", 40)), Meta: json.RawMessage(meta)}); err != nil {
		u.t.Fatal(err)
	}
	u.ag.db.setPromptTokens(u.id, counted)
	if _, err := u.ag.db.q.Exec(`UPDATE runs SET compact_note=0 WHERE id=?`, u.id); err != nil { // its call carried the note
		u.t.Fatal(err)
	}
}

// fold compacts (as a person asks) and returns the step (0: left out).
func (u *undoTrack) fold(undone bool) int64 {
	u.t.Helper()
	if undone && u.never {
		return 0
	}
	run, _ := u.ag.db.getRun(u.id)
	before := len(foldsOf(u.t, u.ag.db, u.id))
	u.ag.eng.maybeCompact(context.Background(), &turnState{run: run, cfg: u.cfg, root: u.id}, true)
	ids := foldsOf(u.t, u.ag.db, u.id)
	if len(ids) != before+1 {
		u.t.Fatalf("%d compaction(s), want %d", len(ids), before+1)
	}
	return ids[before]
}

func (u *undoTrack) undo(step int64) {
	u.t.Helper()
	if step == 0 {
		return
	}
	if code, out := undoCall(u.t, u.id, step); code != 200 || out["undone"] != "true" {
		u.t.Fatalf("undo %d: %d %v", step, code, out)
	}
	waitQuiet(u.t, u.ag)
}

func TestUndoneCompactionLeavesTheNextRequestAsItWas(t *testing.T) {
	for _, c := range []struct {
		name   string
		script func(u *undoTrack)
	}{
		{"nothing since", func(u *undoTrack) { u.turn(7, 9000); u.turn(2, 11000); u.undo(u.fold(true)) }},
		{"turns since", func(u *undoTrack) {
			u.turn(7, 9000)
			f := u.fold(true)
			u.turn(3, 7000)
			u.turn(0, 7300)
			u.undo(f)
		}},
		{"a summary before it", func(u *undoTrack) {
			u.turn(7, 9000)
			u.fold(false)
			u.turn(7, 8000)
			f := u.fold(true)
			u.turn(1, 6000)
			u.undo(f)
		}},
		{"right after another, its note still waiting", func(u *undoTrack) {
			u.turn(7, 9000)
			u.turn(4, 12000)
			u.fold(false)
			u.say("and one more thing")
			u.undo(u.fold(true))
		}},
		{"two, the newest first", func(u *undoTrack) {
			u.turn(7, 9000)
			a := u.fold(true)
			u.turn(6, 7000)
			b := u.fold(true)
			u.turn(1, 5000)
			u.undo(b)
			u.undo(a)
		}},
		{"undone, compacted again, undone again", func(u *undoTrack) {
			u.turn(7, 9000)
			u.undo(u.fold(true))
			u.turn(1, 9900)
			u.undo(u.fold(true))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got [2]string
			var state [2]string
			for i, never := range []bool{false, true} {
				db := newTestDB(t)
				ag := newTestAgent(t, db)
				useGlobalAgent(t, ag)
				n := 0
				fakeOf(ag).on(func(r LLMRequest) bool { return r.Purpose == "compact" }, func(r LLMRequest) (LLMReply, error) {
					n++
					return say(fmt.Sprintf("SUMMARY-%d of what was read", n))(r)
				})
				run := askRun(t, ag, "look through the logs")
				u := &undoTrack{t: t, ag: ag, id: run.ID, cfg: Config{System: "test agent", TokenBudget: 400000}, never: never}
				db.putRunConfig(t, run.ID, u.cfg)
				c.script(u)
				if _, err := db.q.Exec(`UPDATE asks SET at=1000`); err != nil { // (the task block says when: not a minute's turn between the two)
					t.Fatal(err)
				}
				got[i] = requestOf(t, ag, run.ID, u.cfg)
				r, _ := db.getRun(run.ID)
				var flags string
				_ = db.q.QueryRow(`SELECT group_concat(seq||':'||compacted||masked, ' ') FROM (SELECT seq, compacted, masked FROM messages WHERE run_id=? ORDER BY seq)`, run.ID).Scan(&flags)
				state[i] = fmt.Sprintf("summary %q, note %v, %s", r.Summary, r.CompactNote, flags)
				if !never && !strings.Contains(state[i], ":") {
					t.Fatal("no messages")
				}
			}
			if state[0] != state[1] {
				t.Fatalf("the conversation after the undo:\n%s\nnever compacted:\n%s", state[0], state[1])
			}
			if got[0] != got[1] {
				at := 0
				for at < len(got[0]) && at < len(got[1]) && got[0][at] == got[1][at] {
					at++
				}
				t.Fatalf("the requests differ at byte %d of %d and %d:\n%s\n---\n%s", at, len(got[0]), len(got[1]), clip(got[0][max(at-80, 0):], 300), clip(got[1][max(at-80, 0):], 300))
			}
		})
	}
}

func (d *DB) putRunConfig(t *testing.T, id int64, cfg Config) {
	t.Helper()
	if _, err := d.q.Exec(`UPDATE runs SET config=? WHERE id=?`, mustJSON(cfg), id); err != nil {
		t.Fatal(err)
	}
}

// viewUndo is the view's `undo`.
func viewUndo(t *testing.T, id int64) *undoView {
	t.Helper()
	var v struct {
		Undo *undoView `json:"undo"`
	}
	w := serve(handleView, "GET", fmt.Sprintf("/runs/%d/view?limit=5", id), id, nil, "")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatalf("the view: %d %s", w.Code, clip(w.Body.String(), 200))
	}
	return v.Undo
}

// The figures: what the prompt came to after it is on the step, by the
// measure of what it was before; an undo has them the other way. The view
// says which can be undone, and a summary undone is nowhere again.
func TestUndoSaysWhatItDoes(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY: the zeppelin was found."))
	run := askRun(t, ag, "look through the logs")
	u := &undoTrack{t: t, ag: ag, id: run.ID, cfg: Config{System: "test agent", TokenBudget: 400000}}
	db.putRunConfig(t, run.ID, u.cfg)
	u.turn(7, 0)
	u.turn(0, 0)
	est := requestTokens(t, ag, run.ID, u.cfg)
	db.setPromptTokens(run.ID, est+30000) // (as counted: the instructions and tools the estimate has not)
	if v := viewUndo(t, run.ID); v != nil {
		t.Fatalf("nothing was compacted, yet undo is %+v", v)
	}
	step := u.fold(false)
	d := stepsOf(t, db, run.ID, "compaction")[0]
	after := int(d["afterTokens"].(float64))
	if want := requestTokens(t, ag, run.ID, u.cfg) + 30000; after < want-250 || after > want+250 || int(d["promptTokens"].(float64)) != est+30000 {
		t.Fatalf("%v tokens → %d, want about %d", d["promptTokens"], after, want)
	}
	if v := viewUndo(t, run.ID); v == nil || !v.OK || v.Step != step || v.Tokens != est+30000 || v.Limit != 400000 || v.Queued {
		t.Fatalf("the view's undo: %+v", v)
	}
	if h, _ := db.recallSearch(run.ID, recallOpts{Query: "zeppelin"}); len(h) != 1 {
		t.Fatalf("recall before: %d", len(h))
	}
	if code, out := undoCall(t, run.ID, step+100); code != 404 {
		t.Fatalf("no such step: %d %v", code, out)
	}
	u.undo(step)
	d = stepsOf(t, db, run.ID, "compaction")[0]
	un, _ := d["undone"].(map[string]any)
	if un == nil || int(un["promptTokens"].(float64)) != after || int(un["afterTokens"].(float64)) != est+30000 {
		t.Fatalf("the step says %v, want %d → %d", un, after, est+30000)
	}
	if st := stepsOf(t, db, run.ID, undoStepKind); len(st) != 1 || int64(st[0]["step"].(float64)) != step {
		t.Fatalf("the undo's own step: %v", st)
	}
	r, _ := db.getRun(run.ID)
	if r.LastPromptTokens != est+30000 || r.Summary != "" {
		t.Fatalf("after it: %d tokens, summary %q", r.LastPromptTokens, r.Summary)
	}
	if h, _ := db.recallSearch(run.ID, recallOpts{Query: "zeppelin"}); len(h) != 0 {
		t.Fatalf("recall found the undone summary: %+v", h)
	}
	steps, _ := db.steps(run.ID)
	if v := viewUndo(t, run.ID); v != nil || len(db.summariesOf(run.ID, steps)) != 0 {
		t.Fatalf("after it the view still offers %+v, or its summary", v)
	}
	if code, out := undoCall(t, run.ID, step); code != 409 || out["code"] != "undone" {
		t.Fatalf("undone twice: %d %v", code, out)
	}
	// the next one merges nothing of it
	u.fold(false)
	calls := f.callsFor(run.ID)
	if body := asText(calls[len(calls)-1].Msgs[1].Content); !strings.Contains(body, "Prior summary:\n(none)") {
		t.Fatalf("a later summary was given the undone one:\n%s", clip(body, 300))
	}
}

func requestTokens(t *testing.T, ag *Agent, id int64, cfg Config) int {
	t.Helper()
	run, _ := ag.db.getRun(id)
	live, _ := ag.db.messages(id, true)
	n := estimateTokens(cfg.System) + estimateTokens(run.Summary)
	for _, m := range live {
		n += sentTokens(m, nil)
	}
	return n
}

// Refused, with words: not the newest, one from before foldedIds, one that
// would not fit — the budget then, or a smaller model's now.
func TestUndoRefusals(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	fakeOf(ag).on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY"))
	run := askRun(t, ag, "look through the logs")
	u := &undoTrack{t: t, ag: ag, id: run.ID, cfg: Config{System: "test agent", TokenBudget: 400000}}
	db.putRunConfig(t, run.ID, u.cfg)
	u.turn(7, 41200)
	a := u.fold(false)
	u.turn(6, 30000)
	b := u.fold(false)
	if code, out := undoCall(t, run.ID, a); code != 409 || out["code"] != "newer" || out["error"] == "" {
		t.Fatalf("not the newest: %d %v", code, out)
	}
	db.putRunConfig(t, run.ID, Config{System: "test agent", TokenBudget: 20000})
	v := viewUndo(t, run.ID)
	if v == nil || v.OK || v.Step != b || v.Why != "The whole conversation would be 30k tokens, and its context budget is 20k." {
		t.Fatalf("too large: %+v", v)
	}
	if code, out := undoCall(t, run.ID, b); code != 409 || out["code"] != "size" || out["error"] != v.Why {
		t.Fatalf("too large: %d %v", code, out)
	}
	db.putRunConfig(t, run.ID, u.cfg)
	if v := viewUndo(t, run.ID); v == nil || !v.OK {
		t.Fatalf("it fits again: %+v", v)
	}
	// a step from before the ids: nothing to put back, and none before it either
	if _, err := db.q.Exec(`UPDATE steps SET detail=json_remove(detail, '$.foldedIds') WHERE id=?`, b); err != nil {
		t.Fatal(err)
	}
	if v := viewUndo(t, run.ID); v != nil {
		t.Fatalf("a step without ids: %+v", v)
	}
	if code, out := undoCall(t, run.ID, b); code != 409 || out["code"] != "old" {
		t.Fatalf("a step without ids: %d %v", code, out)
	}
	waitQuiet(t, ag)
}

// A database from before the summaries row kept what stood before it: the
// earlier summary's text; none where this one folded all that is folded;
// not known where the conversation came with one.
func TestUndoOfACompactionFromBefore(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	n := 0
	fakeOf(ag).on(func(r LLMRequest) bool { return r.Purpose == "compact" }, func(r LLMRequest) (LLMReply, error) {
		n++
		return say(fmt.Sprintf("SUMMARY-%d", n))(r)
	})
	run := askRun(t, ag, "look through the logs")
	u := &undoTrack{t: t, ag: ag, id: run.ID, cfg: Config{System: "test agent", TokenBudget: 400000}}
	db.putRunConfig(t, run.ID, u.cfg)
	u.turn(7, 41200)
	a := u.fold(false)
	u.turn(6, 30000)
	b := u.fold(false)
	first, _ := db.summaryNow(run.ID)
	if _, err := db.q.Exec(`UPDATE summaries SET prior=NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.q.Exec(`UPDATE steps SET detail=json_remove(detail, '$.summaryId', '$.afterTokens') WHERE kind='compaction'`); err != nil {
		t.Fatal(err)
	}
	u.undo(b)
	if s, _ := db.summaryNow(run.ID); !strings.HasPrefix(s, "SUMMARY-1") || s == first {
		t.Fatalf("the earlier summary: %q", s)
	}
	u.undo(a)
	if s, _ := db.summaryNow(run.ID); s != "" {
		t.Fatalf("no summary was before the first: %q", s)
	}
	// imported with turns folded elsewhere: what they were folded into is not known
	c := u.fold(false)
	if _, err := db.q.Exec(`UPDATE summaries SET prior=NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.addMessage(&Message{RunID: run.ID, Role: "user", Content: "from elsewhere", Compacted: true}); err != nil {
		t.Fatal(err)
	}
	if code, out := undoCall(t, run.ID, c); code != 409 || out["code"] != "old" {
		t.Fatalf("what stood before isn't known: %d %v", code, out)
	}
	waitQuiet(t, ag)
}

// It stays undone: the idle rule leaves it at the next message, at an open
// and after a restart, though it is as old as it was — and folds it again
// after something new and another rest.
func TestUndoStaysUndone(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	skew := idleClock(ag.eng)
	f := fakeOf(ag)
	if code := putConfig(t, `{"idleCompactAfter":"6h"}`); code != 200 {
		t.Fatal(code)
	}
	id := idleRun(t, ag, 12, 3000)
	open := func(want bool, when string) {
		t.Helper()
		if got := ag.idleOpened(id); got != want {
			t.Fatalf("%s: queued a compaction: %v", when, got)
		}
		waitQuiet(t, ag)
	}
	skew.Store(int64(7 * time.Hour))
	open(true, "opened after seven hours")
	waitFor(t, "the compaction", func() bool { return len(foldsOf(t, db, id)) == 1 })
	if code, out := undoCall(t, id, foldsOf(t, db, id)[0]); code != 200 {
		t.Fatalf("undo: %d %v", code, out)
	}
	waitQuiet(t, ag)
	if idleTimerOf(ag.eng, id) != nil {
		t.Fatal("an idle timer over an undone compaction")
	}
	open(false, "opened again")
	skew.Store(int64(30 * time.Hour))
	open(false, "a day later")
	run, _ := db.getRun(id)
	was := ag.eng
	next := newEngine(db, ag, f, "") // a restarted process: what it has is what is stored
	ag.eng = was
	next.now = was.now
	if m, idle, due := next.idleDue(run); due || idle < 6*time.Hour {
		t.Fatalf("after a restart: due %v, idle %v, %+v", due, idle, m)
	}
	f.on(lastUser("after the undo"), say("all of it is here")).once()
	send(t, ag, id, "after the undo")
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "all of it is here") })
	waitQuiet(t, ag)
	call := turnCall(t, f, id, "after the undo")
	if purposeCalls(f, id, "compact") != 1 || strings.Contains(sysOf(call), "SUMMARY") || len(call.Msgs) != 1+2*12+1 {
		t.Fatalf("the message after the undo: %d compaction(s), %d messages sent", purposeCalls(f, id, "compact"), len(call.Msgs))
	}
	skew.Store(int64(37 * time.Hour))
	open(true, "after new activity and another rest")
	waitFor(t, "the next compaction", func() bool { return len(foldsOf(t, db, id)) == 2 })
	assertTranscriptValid(t, db, id)
}

// While a turn runs the undo waits for its end (202, the view says queued),
// a second press waits for the same one, and a message sent right after an
// undo at rest is answered from the whole conversation.
func TestUndoWaitsForTheTurn(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	id := idleRun(t, ag, 8, 1000)
	if w := serve(handleCompact, "POST", fmt.Sprintf("/runs/%d/compact", id), id, []byte(`{}`), "application/json"); w.Code != 200 {
		t.Fatalf("compact: %d %s", w.Code, w.Body)
	}
	step := foldsOf(t, db, id)[0]
	sub, _, _ := ag.eng.hub.subscribe(id, ag.eng.hub.now(), who{kind: whoUser, user: "alice"})
	defer ag.eng.hub.unsubscribe(sub)

	gate := make(chan struct{})
	f.on(lastUser("slow one"), func(r LLMRequest) (LLMReply, error) { <-gate; return say("took a while")(r) }).once()
	send(t, ag, id, "slow one")
	waitFor(t, "the call", func() bool { return purposeCalls(f, id, "turn") == 9 })
	for range 2 {
		if code, out := undoCall(t, id, step); code != 202 || out["queued"] != "true" {
			t.Fatalf("mid-turn: %d %v", code, out)
		}
	}
	var rows int
	_ = db.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND kind='compact' AND delivered_at=0`, id).Scan(&rows)
	if v := viewUndo(t, id); rows != 1 || v == nil || !v.Queued || !v.OK {
		t.Fatalf("%d row(s) wait, the view says %+v", rows, v)
	}
	if s, _ := db.summaryNow(id); s == "" {
		t.Fatal("undone beside the turn")
	}
	close(gate)
	waitFor(t, "the undo at the turn's end", func() bool { s, _ := db.summaryNow(id); return s == "" })
	waitQuiet(t, ag)
	said := map[string]bool{}
	for _, ev := range sub.drain() {
		if ev.Type == evUndo {
			v, _ := ev.Data.(map[string]any)["undo"].(*undoView)
			said[map[bool]string{true: "none", false: "queued"}[v == nil]] = v == nil || v.Queued || said["queued"]
		}
		if ev.Type == evResync {
			said["resync"] = true
		}
	}
	if !said["queued"] || !said["none"] || !said["resync"] {
		t.Fatalf("the events: %v", said)
	}

	// at rest, then a message at once: the undo first, whatever order they are taken in
	if w := serve(handleCompact, "POST", fmt.Sprintf("/runs/%d/compact", id), id, nil, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	ids := foldsOf(t, db, id)
	f.on(lastUser("and now"), say("from all of it")).once()
	err := db.Tx(func(t *DB) error {
		if _, _, err := t.enqueue(id, inboxCompact, inboxBody{Reason: idleReason, Undo: ids[len(ids)-1]}, ""); err != nil {
			return err
		}
		_, _, err := t.enqueue(id, inboxUser, inboxBody{Text: "and now"}, "")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ag.eng.Poke(id)
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "from all of it") })
	waitQuiet(t, ag)
	if call := turnCall(t, f, id, "and now"); strings.Contains(sysOf(call), "SUMMARY") {
		t.Fatal("the message was answered from the summary")
	}
	assertTranscriptValid(t, db, id)
}

// An undo that waited and can't be done at the turn's end is said.
func TestUndoThatNoLongerFits(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	id := idleRun(t, ag, 8, 1000)
	if w := serve(handleCompact, "POST", fmt.Sprintf("/runs/%d/compact", id), id, nil, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	step := foldsOf(t, db, id)[0]
	gate := make(chan struct{})
	f.on(lastUser("slow one"), func(r LLMRequest) (LLMReply, error) { <-gate; return say(idleAnswer(3000))(r) }).once()
	send(t, ag, id, "slow one")
	waitFor(t, "the call", func() bool { return purposeCalls(f, id, "turn") == 9 })
	if code, _ := undoCall(t, id, step); code != 202 {
		t.Fatal(code)
	}
	if _, err := db.q.Exec(`UPDATE runs SET config=json_set(config, '$.tokenBudget', 9000) WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	close(gate)
	waitFor(t, "the note", func() bool {
		for _, s := range stepsOf(t, db, id, "note") {
			if w, _ := s["text"].(string); strings.HasPrefix(w, "The summary was not undone. The whole conversation would be ") {
				return true
			}
		}
		return false
	})
	waitQuiet(t, ag)
	if s, _ := db.summaryNow(id); s == "" || len(db.undelivered(id)) != 0 {
		t.Fatalf("summary %q, %d row(s) wait", s, len(db.undelivered(id)))
	}
}

// In workspace mode the person alone may: not the agent's own process, not
// xbind, not another person.
func TestWsUndoIsThePersons(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	wsSummarizer(fakeOf(fx.ag))
	fx.talk(t, s, 8, 2000)
	target := fmt.Sprintf("/runs/%d/compact", s.Run)
	fx.json(t, fx.call(t, wsAlice, "POST", target, map[string]any{}), 200, nil)
	fx.idle(t, s)
	step := foldsOf(t, fx.ag.db, s.Run)[0]
	for _, c := range []caller{{from: "xbin/wsagent"}, {from: "xbin/mail"}, {from: "owner"}, {}, {user: "bob", level: "admin"}} {
		if w := fx.call(t, c, "POST", target, map[string]any{"undo": step}); w.Code < 400 {
			t.Fatalf("%+v undid it: %d %s", c, w.Code, w.Body)
		}
	}
	if f := fx.ag.db.foldStep(s.Run, 0); f == nil || f.ID != step {
		t.Fatal("undone by someone else")
	}
	code, out := answerOf(t, fx.call(t, wsAlice, "POST", target, map[string]any{"undo": step}))
	if code != 200 || out["undone"] != "true" {
		t.Fatalf("alice: %d %v", code, out)
	}
	fx.idle(t, s)
}

func TestAmountWords(t *testing.T) {
	for n, want := range map[int]string{0: "0", 980: "980", 1000: "1k", 1249: "1.2k", 41249: "41.2k", 99949: "99.9k", 99950: "100k", 984900: "985k", 1048000: "1.05M", 12000000: "12M"} {
		if got := amountWords(n); got != want {
			t.Errorf("amountWords(%d) = %q, want %q", n, got, want)
		}
	}
}

// A process that hasn't read the model's window yet doesn't hold the view
// up for it: it says the undo is possible, reads the window, and an `undo`
// event says what came of it.
func TestUndoLearnsTheWindow(t *testing.T) {
	conn := newFakeConnector(t, wsFakeModel)
	conn.mode.Store(connListed32k)
	fx := newWsFixMade(t, withLists)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	wsSummarizer(f)
	fx.talk(t, s, 8, 2000)
	fx.json(t, fx.call(t, wsAlice, "POST", fmt.Sprintf("/runs/%d/compact", s.Run), map[string]any{}), 200, nil)
	fx.idle(t, s)
	waitQuiet(t, fx.ag)
	if _, err := fx.ag.db.q.Exec(`UPDATE runs SET config=json_remove(config, '$.tokenBudget') WHERE id=?`, s.Run); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.ag.db.q.Exec(`UPDATE steps SET detail=json_set(detail, '$.promptTokens', 90000) WHERE run_id=? AND kind='compaction'`, s.Run); err != nil {
		t.Fatal(err)
	}
	restart()
	sub, _, _ := fx.ag.eng.hub.subscribe(s.Run, fx.ag.eng.hub.now(), who{kind: whoUser, user: "alice"})
	defer fx.ag.eng.hub.unsubscribe(sub)
	view := func() *undoView {
		var v struct {
			Undo *undoView `json:"undo"`
		}
		fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/runs/%d/view?limit=5", s.Run), nil), 200, &v)
		return v.Undo
	}
	if v := view(); v == nil || !v.OK || v.Limit != 0 {
		t.Fatalf("before the window is known: %+v", v)
	}
	var said *undoView
	waitFor(t, "the event", func() bool {
		for _, ev := range sub.drain() {
			if ev.Type == evUndo {
				said, _ = ev.Data.(map[string]any)["undo"].(*undoView)
			}
		}
		return said != nil
	})
	if said.OK || said.Limit == 0 || !strings.HasPrefix(said.Why, "The whole conversation would be ") {
		t.Fatalf("the event: %+v", said)
	}
	if v := view(); v == nil || v.OK || v.Why != said.Why {
		t.Fatalf("the view after it: %+v", v)
	}
}
