package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// covers D329 (round three) — a summary is told, and followed by, where the
// requests it folds stand now, from the backend's records. A real model's
// summary called the person's question "#42 — in progress … still underway"
// though the reply that ended that turn (#56) was the first message kept
// word for word after it: the summarizer is shown only the folded part, so
// no instruction could tell it what the kept tail resolved. Now it is shown
// a line per request — the reply that ended its turn, and that the reply
// stays after the summary; no reply yet — and each request to the person
// with what came of it, and those lines are written under its summary
// whatever it wrote.
func TestSummaryKnowsWhatTheKeptTailAnswered(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	db := fx.ag.db
	add := func(m *Message) *Message {
		t.Helper()
		m.RunID = s.Run
		if _, err := db.addMessage(m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	ask := func(text string) *Message {
		t.Helper()
		m := add(&Message{Role: "user", Content: text})
		if err := db.recordAsk(m, "human", "alice"); err != nil {
			t.Fatal(err)
		}
		return m
	}
	big := func(k int) string {
		return fmt.Sprintf("RESULT-%d ", k) + strings.Repeat("what the tile declares, line by line. ", 120)
	}

	// #a1: a job — a start filed (request), approved, and the turn ended with a reply
	a1 := ask("Please have a coding agent add EXAMPLES.md to the dice tile.")
	start := tc("c-start", "tile_agent_start", `{"brief":2}`)
	addAssistantCalls(t, db, s.Run, start)
	addToolResult(t, db, s.Run, start, "Pending — request 1 (start a tile agent in apps/dice) waits for your person's decision.")
	req := &wsReq{Run: s.Run, Kind: wsReqSession, Ref: "ref-start", CallID: start.ID, Tile: "apps/dice", Title: "start a tile agent in apps/dice"}
	if err := db.wsAddReq(req); err != nil {
		t.Fatal(err)
	}
	if _, err := db.q.Exec(`UPDATE ws_requests SET state='used', outcome=? WHERE id=?`, "approved by your person — tile agent #3 started in apps/dice: OpenCode, acts without asking.", req.ID); err != nil {
		t.Fatal(err)
	}
	fin := tc("c-fin", "finish", `{"result":"filed"}`)
	r1 := add(&Message{Role: "assistant", Content: "I've filed the start; it waits for you.", ToolCalls: mustJSON([]toolCall{fin})})
	addToolResult(t, db, s.Run, fin, "finished")
	// another request to the person, still waiting
	end := tc("c-end", "session_end", `{"sessions":["scratch"]}`)
	addAssistantCalls(t, db, s.Run, end)
	addToolResult(t, db, s.Run, end, "Pending — request 2 waits for your person's decision.")
	waiting := &wsReq{Run: s.Run, Kind: wsReqEnd, Ref: "ref-end", CallID: end.ID, Title: "end 1 session: terminal on apps/dice named «scratch»"}
	if err := db.wsAddReq(waiting); err != nil {
		t.Fatal(err)
	}
	// #q: a request the agent answered with a question back (ask_user), then the person's next message
	q := ask("Rename the dice tile.")
	askBack := tc("c-ask", "ask_user", `{"question":"Which name?","kind":"text"}`)
	qa := add(&Message{Role: "assistant", Content: "Sure — to what?", ToolCalls: mustJSON([]toolCall{askBack})})
	addToolResult(t, db, s.Run, askBack, "(asked the user; awaiting their reply)")
	// #a1b, and at once #a2: a question — a survey of big tool results, then the reply that ended its turn: kept
	// after the summary
	a1b := ask("Is the dice tile healthy?")
	a2 := ask("Which of my tiles could be connected to each other?")
	for k := 1; k <= 6; k++ {
		c := tc(fmt.Sprintf("c-look%d", k), "tile_status", fmt.Sprintf(`{"tile":"apps/t%d"}`, k))
		addAssistantCalls(t, db, s.Run, c)
		addToolResult(t, db, s.Run, c, big(k))
	}
	r2 := add(&Message{Role: "assistant", Content: "Only one pair of your tiles can be connected today, and it already is."})
	// #a3: a question kept word for word itself — no line of its own
	a3 := ask("Thanks. Anything else?")

	f := fakeOf(fx.ag)
	var asked []LLMRequest
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, func(r LLMRequest) (LLMReply, error) {
		asked = append(asked, r)
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: fmt.Sprintf("SUMMARY: #%d — in progress, the survey is still underway.", a2.Seq)}}, nil
	})
	run, _ := db.getRun(s.Run)
	cfg, _ := db.runConfig(s.Run)
	fx.ag.eng.maybeCompact(context.Background(), &turnState{run: run, cfg: cfg, root: run.ID}, true)
	if len(asked) != 1 {
		t.Fatalf("the summarizer was asked %d time(s)", len(asked))
	}
	in := asText(asked[0].Msgs[1].Content)
	_, after, ok := strings.Cut(in, "Where things stand now, from xbin's records")
	want := []string{
		fmt.Sprintf("- #%d (human alice): the agent's reply at #%d ended its turn on it.", a1.Seq, r1.Seq),
		fmt.Sprintf("- #%d (human alice): the agent's question to its person at #%d ended its turn on it; the next request is #%d.", q.Seq, qa.Seq, a1b.Seq),
		fmt.Sprintf("- #%d (human alice): the next request, #%d, came before a reply ended a turn on it.", a1b.Seq, a2.Seq),
		fmt.Sprintf("- #%d (human alice): the agent's reply at #%d ended its turn on it; that reply stays word for word after this summary.", a2.Seq, r2.Seq),
		fmt.Sprintf("- request %d (start a tile agent in apps/dice): approved by your person — tile agent #3 started in apps/dice: OpenCode, acts without asking.", req.ID),
		fmt.Sprintf("- request %d (end 1 session: terminal on apps/dice named «scratch»): still waits for your person's decision.", waiting.ID),
	}
	if !ok {
		t.Fatalf("the summarizer isn't told where things stand:\n%s", clip(in, 4000))
	}
	for _, w := range want {
		if !strings.Contains(after, w) {
			t.Errorf("the summarizer's input lacks %q:\n%s", w, after)
		}
	}
	if strings.Contains(after, fmt.Sprintf("#%d (", a3.Seq)) {
		t.Errorf("a request kept word for word got a line:\n%s", after)
	}
	if !strings.HasPrefix(summarizerSystem, "You compact an AI agent's working context.") || asText(asked[0].Msgs[0].Content) != summarizerSystem {
		t.Error("the summarizer's instruction changed")
	}
	// what was kept: the reply at r2 and after; the summary as stored is the model's, then xbin's own lines
	msgs, _ := db.messages(s.Run, false)
	for _, m := range msgs {
		if m.Seq >= r2.Seq && m.Compacted {
			t.Fatalf("message #%d was folded; the reply that ended #%d's turn should stay after the summary", m.Seq, a2.Seq)
		}
	}
	run, _ = db.getRun(s.Run)
	head, tail, ok := strings.Cut(run.Summary, "\n\n"+foldStatusHead+"\n")
	if !ok || !strings.HasPrefix(head, "SUMMARY: ") {
		t.Fatalf("the stored summary:\n%s", run.Summary)
	}
	for _, w := range want {
		if !strings.Contains(tail, w) {
			t.Errorf("the lines under the summary lack %q:\n%s", w, tail)
		}
	}
	var hist string
	_ = db.q.QueryRow(`SELECT text FROM summaries WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run).Scan(&hist)
	if hist != run.Summary {
		t.Errorf("the summaries' history keeps another text than the run's summary")
	}
}
