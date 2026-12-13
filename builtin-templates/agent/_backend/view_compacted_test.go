package main

// covers D322 — GET /runs/{id}/view?compacted=1: the pages of a run that was
// compacted twice hold every message the run has but its system prompt,
// compacted ones flagged, by the paging rules the pages have without the
// option; a masked tool result keeps what it returned; each compaction step
// comes with what it folded its messages into, to whoever may read the
// conversation; and the model is sent the same whether a page asked so.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

var clockInPrompt = regexp.MustCompile(`\d{4}-\d{2}-\d{2}( \d{2}:\d{2}Z)?`)

// compactedFixture is a run compacted twice, at known times:
//
//	t=100 system prompt; u1, a1 calls c1 (its result masked, 1.5 KB), a2   — compacted by the first
//	t=110 compaction {messages: 4, reason: idle} + its summary S1
//	t=120 u2, a3 calls c2 (its result masked), a4                           — compacted by the second
//	t=125 compaction {masked: 1} (masking only: no summary)
//	t=130 compaction {messages: 4} + its summary S1+S2 (written at t=129)
//	t=140 u3, a5 calls c3 (its result masked, still live), a6; a note at t=141
type compactedFixture struct {
	id       int64
	ids      map[string]int64
	all      []int64 // every message but the system prompt, oldest first
	live     []int64 // those not compacted
	compSt   []int64 // the compaction steps with a summary, in order
	maskOnly int64   // the masking-only compaction step
	steps    int
}

const maskedOutput = "ORIGINAL OUTPUT: every line the tool printed, kept in the row although the model sees a stub. "

func buildCompacted(t *testing.T, ag *Agent) *compactedFixture {
	t.Helper()
	db := ag.db
	id, err := db.createRun("compacted twice", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	fx := &compactedFixture{id: id, ids: map[string]int64{}}
	at := func(name string, m *Message, ts int64, compacted, masked bool) {
		t.Helper()
		m.RunID = id
		mid, err := db.addMessage(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.q.Exec(`UPDATE messages SET created=?, compacted=?, masked=? WHERE id=?`, ts, b2i(compacted), b2i(masked), mid); err != nil {
			t.Fatal(err)
		}
		fx.ids[name] = mid
		if m.Role != "system" {
			fx.all = append(fx.all, mid)
			if !compacted {
				fx.live = append(fx.live, mid)
			}
		}
	}
	step := func(kind string, detail any, ts int64) int64 {
		t.Helper()
		s := db.journal(id, kind, detail)
		if _, err := db.q.Exec(`UPDATE steps SET created=? WHERE id=?`, ts, s.ID); err != nil {
			t.Fatal(err)
		}
		fx.steps++
		return s.ID
	}
	summary := func(text string, upto string, n int, ts int64) {
		t.Helper()
		var seq int
		_ = db.q.QueryRow(`SELECT seq FROM messages WHERE id=?`, fx.ids[upto]).Scan(&seq)
		if err := db.addSummary(id, text, seq, n); err != nil {
			t.Fatal(err)
		}
		if _, err := db.q.Exec(`UPDATE summaries SET at=? WHERE run_id=? AND text=?`, ts, id, text); err != nil {
			t.Fatal(err)
		}
	}
	calls := func(cs ...toolCall) string { b, _ := json.Marshal(cs); return string(b) }
	out := strings.Repeat(maskedOutput, 16)
	at("sys", &Message{Role: "system", Content: "you are a test"}, 100, false, false)
	at("u1", &Message{Role: "user", Content: "first question"}, 100, true, false)
	at("a1", &Message{Role: "assistant", ToolCalls: calls(tc("c1", "bash", `{"cmd":"ls"}`))}, 101, true, false)
	at("c1", &Message{Role: "tool", ToolCallID: "c1", Name: "bash", Content: out}, 101, true, true)
	at("a2", &Message{Role: "assistant", Content: "first answer"}, 102, true, false)
	fx.compSt = append(fx.compSt, step("compaction", map[string]any{"messages": 4, "reason": "idle", "idleMs": 9 * 3600e3, "seq": 4}, 110))
	summary("S1: the first question was answered.", "a2", 4, 110)
	at("u2", &Message{Role: "user", Content: "second question"}, 120, true, false)
	at("a3", &Message{Role: "assistant", ToolCalls: calls(tc("c2", "bash", `{"cmd":"cat x"}`))}, 121, true, false)
	at("c2", &Message{Role: "tool", ToolCallID: "c2", Name: "bash", Content: out}, 121, true, true)
	at("a4", &Message{Role: "assistant", Content: "second answer"}, 122, true, false)
	fx.maskOnly = step("compaction", map[string]any{"masked": 1, "savedTokens": 300}, 125)
	fx.compSt = append(fx.compSt, step("compaction", map[string]any{"messages": 4, "seq": 8}, 130))
	summary("S1+S2: both questions were answered.", "a4", 4, 129)
	at("u3", &Message{Role: "user", Content: "third question"}, 140, false, false)
	at("a5", &Message{Role: "assistant", ToolCalls: calls(tc("c3", "bash", `{"cmd":"pwd"}`))}, 141, false, false)
	at("c3", &Message{Role: "tool", ToolCallID: "c3", Name: "bash", Content: out}, 141, false, true)
	step("note", map[string]string{"text": "hm"}, 141)
	at("a6", &Message{Role: "assistant", Content: "third answer"}, 142, false, false)
	return fx
}

type compactedPage struct {
	Messages []struct {
		ID        int64  `json:"id"`
		Seq       int    `json:"seq"`
		Role      string `json:"role"`
		Content   string `json:"content"`
		Compacted bool   `json:"compacted"`
		Masked    bool   `json:"masked"`
	} `json:"messages"`
	Steps []struct {
		ID      int64  `json:"id"`
		Kind    string `json:"kind"`
		Created int64  `json:"created"`
	} `json:"steps"`
	Summaries  *[]summaryView `json:"summaries"`
	HasOlder   bool           `json:"hasOlder"`
	NextBefore *int           `json:"nextBefore"`
	Compacted  int            `json:"compacted"`
}

func getCompacted(t *testing.T, id int64, q string) (int, compactedPage) {
	t.Helper()
	w := serve(handleView, "GET", fmt.Sprintf("/runs/%d/view%s", id, q), id, nil, "")
	var v compactedPage
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, v
}

// With compacted=1, walking the pages newest first covers every message but
// the system prompt once each, in seq order, compacted ones flagged; pages
// never start with a tool result; steps are partitioned; each page carries
// the summaries of its compaction steps, and only those.
func TestViewCompactedPagesHoldEveryTurn(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	fx := buildCompacted(t, ag)
	compacted := map[int64]bool{}
	for _, id := range fx.all {
		compacted[id] = true
	}
	for _, id := range fx.live {
		compacted[id] = false
	}
	for limit := 1; limit <= len(fx.all)+1; limit++ {
		var order []int64
		seenStep := map[int64]int{}
		sums := map[int64]summaryView{}
		q := fmt.Sprintf("?limit=%d&compacted=1", limit)
		for guard := 0; ; guard++ {
			if guard > 30 {
				t.Fatalf("limit %d: paging does not end", limit)
			}
			code, v := getCompacted(t, fx.id, q)
			if code != 200 || len(v.Messages) == 0 {
				t.Fatalf("limit %d: %d, %d messages", limit, code, len(v.Messages))
			}
			if v.Compacted != 8 {
				t.Fatalf("limit %d: compacted counts %d, want 8", limit, v.Compacted)
			}
			if v.Messages[0].Role == "tool" {
				t.Fatalf("limit %d: a page starts with a tool result", limit)
			}
			if len(v.Messages) < limit && v.HasOlder {
				t.Fatalf("limit %d: a short page with more before it", limit)
			}
			if v.Summaries == nil {
				t.Fatalf("limit %d: a page without summaries", limit)
			}
			var ids []int64
			for _, m := range v.Messages {
				if m.Role == "system" {
					t.Fatalf("limit %d: the system prompt is in a page", limit)
				}
				if m.Compacted != compacted[m.ID] {
					t.Fatalf("limit %d: message %d compacted=%v", limit, m.ID, m.Compacted)
				}
				if m.Role == "tool" && (!m.Masked || !strings.HasPrefix(m.Content, maskedOutput) || strings.Contains(m.Content, "hidden to save context")) {
					t.Fatalf("limit %d: a masked result must show what it returned, flagged: masked=%v %.60q", limit, m.Masked, m.Content)
				}
				ids = append(ids, m.ID)
			}
			order = append(ids, order...)
			inPage := map[int64]bool{}
			for _, s := range v.Steps {
				seenStep[s.ID]++
				inPage[s.ID] = true
			}
			for _, s := range *v.Summaries {
				if !inPage[s.Step] {
					t.Fatalf("limit %d: the summary of step %d in a page without it", limit, s.Step)
				}
				sums[s.Step] = s
			}
			if !v.HasOlder {
				break
			}
			if v.NextBefore == nil || *v.NextBefore != v.Messages[0].Seq {
				t.Fatalf("limit %d: nextBefore %v, first seq %d", limit, v.NextBefore, v.Messages[0].Seq)
			}
			q = fmt.Sprintf("?limit=%d&before=%d&compacted=1", limit, *v.NextBefore)
		}
		if fmt.Sprint(order) != fmt.Sprint(fx.all) {
			t.Fatalf("limit %d: pages hold %v, the run's messages are %v", limit, order, fx.all)
		}
		if len(seenStep) != fx.steps {
			t.Fatalf("limit %d: pages hold %d of %d steps", limit, len(seenStep), fx.steps)
		}
		for id, n := range seenStep {
			if n != 1 {
				t.Fatalf("limit %d: step %d in %d pages", limit, id, n)
			}
		}
		if len(sums) != 2 || sums[fx.compSt[0]].Text != "S1: the first question was answered." || sums[fx.compSt[1]].Text != "S1+S2: both questions were answered." {
			t.Fatalf("limit %d: summaries %+v", limit, sums)
		}
		if _, ok := sums[fx.maskOnly]; ok {
			t.Fatalf("limit %d: a masking-only compaction has a summary", limit)
		}
		var upto int
		_ = db.q.QueryRow(`SELECT seq FROM messages WHERE id=?`, fx.ids["a4"]).Scan(&upto)
		if s := sums[fx.compSt[1]]; s.UptoSeq != upto || s.Messages != 4 {
			t.Fatalf("limit %d: the second summary %+v (upto %d)", limit, s, upto)
		}
	}
}

// The same run without the option: the pages leave the compacted turns out
// and carry no summaries; a bad value is refused; the whole view (which
// holds every message already) gains the summaries with it.
func TestViewCompactedOptionShapes(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	fx := buildCompacted(t, ag)
	_, v := getCompacted(t, fx.id, "?limit=50")
	var ids []int64
	for _, m := range v.Messages {
		ids = append(ids, m.ID)
	}
	if fmt.Sprint(ids) != fmt.Sprint(fx.live) || v.HasOlder || v.Summaries != nil || v.Compacted != 8 {
		t.Fatalf("without the option: %v (want %v) older=%v summaries=%v compacted=%d", ids, fx.live, v.HasOlder, v.Summaries != nil, v.Compacted)
	}
	for _, q := range []string{"?limit=5&compacted=yes", "?limit=5&compacted=true", "?compacted=2"} {
		if code, _ := getCompacted(t, fx.id, q); code != 400 {
			t.Fatalf("%s: %d, want 400", q, code)
		}
	}
	_, whole := getCompacted(t, fx.id, "")
	if len(whole.Messages) != len(fx.all)+1 || whole.Summaries != nil {
		t.Fatalf("the whole view: %d messages, summaries %v", len(whole.Messages), whole.Summaries != nil)
	}
	_, whole = getCompacted(t, fx.id, "?compacted=1")
	if len(whole.Messages) != len(fx.all)+1 || whole.Summaries == nil || len(*whole.Summaries) != 2 {
		t.Fatalf("the whole view with compacted=1: %d messages, summaries %+v", len(whole.Messages), whole.Summaries)
	}
	// the newest page with the option opens on the live turn and offers the summarised ones as older
	_, newest := getCompacted(t, fx.id, "?limit=4&compacted=1")
	if !newest.HasOlder || newest.Messages[0].ID != fx.ids["u3"] {
		t.Fatalf("the newest page of 4: first %d, older=%v", newest.Messages[0].ID, newest.HasOlder)
	}
}

// Who may not read the conversation reads nothing of it, the summaries
// included: the paged view's guard is the view's.
func TestViewCompactedAccess(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	if err := ag.db.addSummary(id, "alice's summary", 1, 1); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"?limit=5&compacted=1", "?compacted=1"} {
		w := callAs(t, mux, asBob, "GET", fmt.Sprintf("/runs/%d/view%s", id, q), nil)
		if w.Code != 404 || strings.Contains(w.Body.String(), "alice's summary") {
			t.Fatalf("bob reads alice's private run %s: %d", q, w.Code)
		}
		if got := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/view%s", id, q), nil).Code; got != 200 {
			t.Fatalf("alice reads her run %s: %d", q, got)
		}
	}
}

// The model works from the summary whatever a page reads: two runs of the
// same conversation, compacted alike, one read by a page with compacted=1
// between the compaction and the next turn, are sent the same next prompt.
func TestViewCompactedLeavesThePromptAlone(t *testing.T) {
	prompt := func(read bool) string {
		db := newTestDB(t)
		ag := newTestAgent(t, db)
		useGlobalAgent(t, ag)
		f := fakeOf(ag)
		f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY: the questions so far were answered."))
		f.on(func(r LLMRequest) bool { return r.Purpose == "turn" && lastUser("question ")(r) }, say(idleAnswer(400)))
		id := newRun(t, ag, Config{TokenBudget: 400000}, "question 0")
		waitStatus(t, db, id, statusIdle)
		for i := 1; i < 10; i++ {
			send(t, ag, id, fmt.Sprintf("question %d", i))
			want := i + 1
			waitFor(t, "an answer", func() bool { return purposeCalls(f, id, "turn") >= want && statusOf(db, id) == statusIdle })
			waitQuiet(t, ag)
		}
		if w := serve(handleCompact, "POST", fmt.Sprintf("/runs/%d/compact", id), id, nil, ""); w.Code != 200 {
			t.Fatalf("compact: %d %s", w.Code, w.Body.String())
		}
		waitQuiet(t, ag)
		if len(stepsOf(t, db, id, "compaction")) != 1 {
			t.Fatal("no compaction")
		}
		if read {
			code, v := getCompacted(t, id, "?limit=50&compacted=1")
			n := 0
			for _, m := range v.Messages {
				if m.Compacted {
					n++
				}
			}
			if code != 200 || n == 0 || v.Summaries == nil || len(*v.Summaries) != 1 {
				t.Fatalf("the page with compacted=1: %d, %d compacted, summaries %v", code, n, v.Summaries)
			}
		}
		f.on(lastUser("after the break"), say("welcome back")).once()
		send(t, ag, id, "after the break")
		waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "welcome back") })
		waitQuiet(t, ag)
		turn := callIndex(f, func(r LLMRequest) bool { return r.Run == id && r.Purpose == "turn" && lastUser("after the break")(r) })
		if turn < 0 {
			t.Fatal("no turn after the compaction")
		}
		f.mu.Lock()
		call := f.calls[turn]
		f.mu.Unlock()
		b, _ := json.Marshal(call.Msgs)
		// the clock's readings in it (today's date; a pinned request's minute) are the run's, not the page's
		return clockInPrompt.ReplaceAllString(string(b), "<time>")
	}
	with, without := prompt(true), prompt(false)
	if !strings.Contains(with, "SUMMARY: the questions so far") {
		t.Fatalf("the prompt after the compaction carries no summary: %.300s", with)
	}
	if with != without {
		t.Fatalf("the prompt depends on what a page read:\nwith:    %.600s\nwithout: %.600s", with, without)
	}
}
