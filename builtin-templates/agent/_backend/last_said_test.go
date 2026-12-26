package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// lastOfRun is what the row of a run says of its end.
func lastOfRun(t *testing.T, db *DB, id int64) lastSaid {
	t.Helper()
	r, err := db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	return lastSaid{Role: r.LastRole, Who: r.LastWho, Text: r.LastText, Ms: r.LastMs}
}

// What is kept of a conversation as its messages are stored (D427): who said
// the last thing and how it starts, on one line, its marks out — never the
// engine's words to the model, a coding agent's sub-agent's, a tool's result
// or a turn's calls alone.
func TestLastSaid(t *testing.T) {
	ag, _ := accessFixture(t)
	id := chatAt(t, ag, "alice", "budget", 1000)
	add := func(role, content string, meta msgMeta) *Message {
		t.Helper()
		m := &Message{RunID: id, Role: role, Content: content}
		m.Meta, _ = json.Marshal(meta)
		if _, err := ag.db.addMessage(m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	want := func(what, role, who, text string) {
		t.Helper()
		if l := lastOfRun(t, ag.db, id); l.Role != role || l.Who != who || l.Text != text {
			t.Fatalf("%s: %+v, want %s %q %q", what, l, role, who, text)
		}
	}
	if l := lastOfRun(t, ag.db, id); l.Ms > 0 || l.Text != "" {
		t.Fatalf("nothing said yet: %+v", l)
	}
	before := time.Now().UnixMilli()
	add("user", "What is\nleft of **the** budget?", msgMeta{Sender: "alice"})
	want("a person", "user", "alice", "What is left of the budget?")
	if l := lastOfRun(t, ag.db, id); l.Ms < before {
		t.Fatalf("when: %d", l.Ms)
	}
	kept := add("assistant", "# Budget\n\n`412` euro", msgMeta{})
	want("the agent", "assistant", "", "Budget 412 euro")
	add("assistant", "", msgMeta{}) // a turn's calls alone
	add("tool", "HTTP 200", msgMeta{})
	add("user", "[subagent results]\n--- #4 ---", msgMeta{})
	add("assistant", "what my own helper found", msgMeta{Harness: &harnessMeta{Parent: "call_1"}})
	want("nobody's words", "assistant", "", "Budget 412 euro")
	if err := ag.db.rewriteMessage(id, kept.ID, "nothing is left"); err != nil {
		t.Fatal(err)
	}
	if l := lastOfRun(t, ag.db, id); l.Ms != 0 {
		t.Fatalf("a rewritten message is read again: %+v", l)
	}
	r, _ := ag.db.getRun(id)
	ag.db.fillLast([]*Run{r})
	want("rewritten", "assistant", "", "nothing is left")
	add("user", "look\n\n[attached: board.png (image/png, 212 KB)]", msgMeta{})
	want("with a file", "user", "", "look")
	add("user", "(see attached)\n\n[attached: board.png (image/png, 212 KB), q3.docx (text, 9 KB) — doc_read reads it]", msgMeta{})
	want("files alone", "user", "", "board.png, q3.docx")
	mark := ag.db.maxMessageSeq(id)
	add("user", "Import the orders", msgMeta{Origin: "schedule", Label: "nightly"})
	want("an automation, by its name", "user", "nightly", "Import the orders")
	ag.db.deleteMessagesAfter(id, mark) // a watcher's round with nothing new
	r, _ = ag.db.getRun(id)
	ag.db.fillLast([]*Run{r})
	want("taken back", "user", "", "board.png, q3.docx")
	add("assistant", strings.Repeat("żółw ", 100), msgMeta{})
	if l := lastOfRun(t, ag.db, id); len([]rune(l.Text)) > lastTextMax || !strings.HasSuffix(l.Text, "…") {
		t.Fatalf("a long answer's start: %q", l.Text)
	}
	add("assistant", "a\u202eb\u0007c", msgMeta{})
	want("hidden characters", "assistant", "", "a b c")
}

// A conversation from before the columns: a list reads what is on its page —
// not the rest — keeps it, and never reads it again; one with nothing in it
// says nothing.
func TestLastOfOldConversations(t *testing.T) {
	ag, mux := accessFixture(t)
	var ids []int64
	for i := 1; i <= 4; i++ {
		id := chatAt(t, ag, "alice", fmt.Sprintf("chat %d", i), int64(1000*i))
		ids = append(ids, id)
		if i != 4 {
			_, _ = ag.db.addMessage(&Message{RunID: id, Role: "assistant", Content: fmt.Sprintf("answer %d", i)})
		}
	}
	_, _ = ag.db.q.Exec(`UPDATE runs SET last_role='', last_text='', last_ms=0, last_msg=0`)
	var p convPage
	_ = json.Unmarshal(callAs(t, mux, asAlice, "GET", "/conversations?limit=2", nil).Body.Bytes(), &p)
	if len(p.Items) != 2 || p.Items[0]["last"] != nil {
		t.Fatalf("nothing was said in the newest: %v", p.Items)
	}
	l, _ := p.Items[1]["last"].(map[string]any)
	if l["text"] != "answer 3" || l["role"] != "assistant" || l["ms"].(float64) <= 0 {
		t.Fatalf("the page's: %v", l)
	}
	if n := lastOfRun(t, ag.db, ids[3]); n.Ms != lastNone {
		t.Fatalf("asked once: %+v", n)
	}
	if n := lastOfRun(t, ag.db, ids[0]); n.Ms != 0 {
		t.Fatalf("not on the page, not read: %+v", n)
	}
	if r, _ := ag.db.getRun(ids[2]); r.Updated > time.Now().Unix() || r.ActivityMs != 3000 {
		t.Fatalf("reading it is no activity: %+v", r)
	}
}

// What a conversation is at: the last call of its turn, by the line the model
// wrote for it, and a call of a run below it by that run's name — on the
// list's row while it works, gone when it ends.
func TestNowOnTheRow(t *testing.T) {
	prev := rowGap
	rowGap = 5 * time.Millisecond
	t.Cleanup(func() { rowGap = prev })
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(func(r LLMRequest) bool { return isSubagent(r) && lastIs("user", "")(r) }, callTools(tc("k", "memory_get", `{"key":"x","summary":"Look for the price"}`)))
	f.on(func(r LLMRequest) bool { return isSubagent(r) }, say("12 euro")).block("child")
	f.on(lastUser("compare"), callTools(tc("a", "subagent_spawn", `{"task":"Globex prices","label":"Globex","summary":"Ask for the prices"}`))).once()
	f.on(lastIs("tool", ""), say("Globex is cheaper"))
	id := newRun(t, ag, Config{Subagents: true}, "compare them")
	rows := watchRoot(t, ag, id)
	said := func(want string) func() bool {
		return func() bool {
			rows.mu.Lock()
			defer rows.mu.Unlock()
			for _, d := range rows.data {
				if d["now"] == want {
					return true
				}
			}
			return false
		}
	}
	waitFor(t, "its own call", said("Ask for the prices"))
	waitFor(t, "the call below it, by its name", said("Globex: Look for the price"))
	f.release("child")
	waitStatus(t, db, id, statusIdle)
	waitFor(t, "the end", func() bool {
		rows.mu.Lock()
		defer rows.mu.Unlock()
		d := rows.data[len(rows.data)-1]
		l, _ := d["last"].(lastSaid)
		return d["status"] == statusIdle && d["now"] == "" && l.Text == "Globex is cheaper"
	})
}

// A busy conversation's row goes out for what it is at no more than once a
// second (here: a gap), and ends with the newest.
func TestRowGoesOutOnceASecond(t *testing.T) {
	prev := rowGap
	rowGap = 150 * time.Millisecond
	t.Cleanup(func() { rowGap = prev })
	ag, _ := accessFixture(t)
	id := chatAt(t, ag, "alice", "busy", 1000)
	_, _ = ag.db.q.Exec(`UPDATE runs SET status='awaiting' WHERE id=?`, id)
	rows := watchRoot(t, ag, id)
	n := rows.count()
	start := time.Now()
	for i := range 40 {
		calls, _ := json.Marshal([]toolCall{tc("c", "bash", fmt.Sprintf(`{"command":"make step%d"}`, i))})
		_ = ag.db.Tx(func(d *DB) error {
			d.noteNow(id, string(calls))
			ag.eng.rowSoon(d, id)
			return nil
		})
	}
	waitFor(t, "the newest", func() bool {
		rows.mu.Lock()
		defer rows.mu.Unlock()
		return len(rows.data) > 0 && rows.data[len(rows.data)-1]["now"] == "Running make step39"
	})
	if got, most := rows.count()-n, 2+int(time.Since(start)/rowGap); got > most {
		t.Fatalf("%d events in %v, at most %d", got, time.Since(start), most)
	}
	// nothing new to say: nothing sent
	n = rows.count()
	_ = ag.db.Tx(func(d *DB) error { ag.eng.rowSoon(d, id); return nil })
	time.Sleep(rowGap + 20*time.Millisecond)
	if rows.count() != n {
		t.Fatal("a row that says the same went out again")
	}
}

func TestCallWords(t *testing.T) {
	for _, c := range [][3]string{
		{"bash", `{"command":"go test ./...","summary":"Run the tests"}`, "Run the tests"},
		{"bash", `{"command":"go test ./..."}`, "Running go test ./..."},
		{"xbin_call", `{"method":"post","path":"/api/apps/x"}`, "Calling POST /api/apps/x"},
		{"read", `{"path":"auth.go"}`, "Reading auth.go"},
		{"web_search", `{}`, "Searching the web for something"},
		{"mcp:mail:send", `{"to":"x"}`, "Using send (mail)"},
		{"acp:execute", `{"summary":"npm test"}`, "npm test"},
		{"some_tool", `not json`, "Using some tool"},
	} {
		if got := callWords(c[0], c[1]); got != c[2] {
			t.Errorf("%s %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// The filters of the list and what each holds, over all of a person's: read
// state is theirs, and what waits for them is not at work.
func TestConversationFilters(t *testing.T) {
	ag, mux := accessFixture(t)
	_ = ag.db.putSetting("conv_epoch_ms", "500")
	var ids []int64
	for i := 1; i <= 6; i++ {
		ids = append(ids, chatAt(t, ag, "alice", fmt.Sprintf("chat %d", i), int64(1000*i)))
	}
	theirs := chatAt(t, ag, "bob", "bob's own", 9000)
	get := func(c caller, q string) (p struct {
		convPage
		Counts map[string]int64 `json:"counts"`
	}) {
		t.Helper()
		w := callAs(t, mux, c, "GET", "/conversations?"+q, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		return p
	}
	callAs(t, mux, asAlice, "POST", fmt.Sprintf("/runs/%d/read", ids[0]), nil)
	callAs(t, mux, asAlice, "POST", fmt.Sprintf("/runs/%d/read", ids[1]), nil)
	callAs(t, mux, asAlice, "PATCH", fmt.Sprintf("/runs/%d", ids[2]), map[string]any{"archived": true})
	callAs(t, mux, asAlice, "PATCH", fmt.Sprintf("/runs/%d", ids[3]), map[string]any{"visibility": "team"})
	_, _ = ag.db.q.Exec(`UPDATE runs SET status='running' WHERE id=?`, ids[4])
	_, _ = ag.db.q.Exec(`UPDATE runs SET status='awaiting' WHERE id=?`, ids[5])
	kid, err := ag.db.createRunStatus("kid", "{}", ids[5], statusWaiting)
	if err != nil {
		t.Fatal(err)
	}
	p := get(asAlice, "scope=mine&counts=1")
	if fmt.Sprint(p.Counts) != "map[archived:1 shared:1 unread:3 working:1]" {
		t.Fatalf("counts: %v", p.Counts)
	}
	if got := convIDs(get(asAlice, "filter=unread").Items); fmt.Sprint(got) != fmt.Sprint([]int64{ids[5], ids[4], ids[3]}) {
		t.Fatalf("unread: %v", got)
	}
	if got := convIDs(get(asAlice, "filter=working").Items); fmt.Sprint(got) != fmt.Sprint([]int64{ids[4]}) {
		t.Fatalf("working (one below %d waits: %d): %v", ids[5], kid, got)
	}
	if p := get(asAlice, "scope=mine"); p.Counts != nil {
		t.Fatalf("counts nobody asked for: %v", p.Counts)
	}
	if b := get(asBob, "counts=1"); b.Counts["unread"] != 1 || b.Counts["archived"] != 0 || len(b.Items) != 1 || int64(b.Items[0]["id"].(float64)) != theirs {
		t.Fatalf("bob's are his own: %v %v", b.Counts, convIDs(b.Items))
	}
	if got := callAs(t, mux, asAlice, "GET", "/conversations?filter=odd", nil).Code; got != 400 {
		t.Fatalf("a filter there isn't: %d", got)
	}
	// unread again: the person's own, whoever's the conversation is
	callAs(t, mux, asAlice, "PATCH", fmt.Sprintf("/runs/%d", ids[1]), map[string]any{"unread": true})
	if got := convIDs(get(asAlice, "filter=unread").Items); len(got) != 4 {
		t.Fatalf("unread again: %v", got)
	}
	if got := callAs(t, mux, asBob, "PATCH", fmt.Sprintf("/runs/%d", ids[1]), map[string]any{"unread": true}).Code; got != http.StatusNotFound {
		t.Fatalf("another's: %d", got)
	}
}

// Tokens narrow a search, and list by themselves — among what one may open.
func TestNarrowedSearch(t *testing.T) {
	ag, mux := accessFixture(t)
	plan := chatAt(t, ag, "alice", "the plan", 1000)
	team := chatAt(t, ag, "bob", "the plan of the team", 2000)
	if _, err := ag.db.q.Exec(`UPDATE runs SET visibility='team' WHERE id=?`, team); err != nil {
		t.Fatal(err)
	}
	ag.acl.flush(team)
	secret := chatAt(t, ag, "bob", "the plan nobody sees", 3000)
	job := chatAt(t, ag, "alice", "nightly plan", 4000)
	_, _ = ag.db.q.Exec(`UPDATE runs SET origin='schedule' WHERE id=?`, job)
	m := &Message{RunID: plan, Role: "user", Content: "and the billing?"}
	_, _ = ag.db.addMessage(m)
	_ = ag.db.recordAsk(m, "human", "carol")
	_, _ = ag.db.q.Exec(`INSERT INTO repl_files (run_id, path, content, bytes, version, created, updated) VALUES (?, 'q3.html', 'x', 1, 1, 1, 1)`, plan)
	find := func(q string) []int64 {
		t.Helper()
		var p convPage
		w := callAs(t, mux, asAlice, "GET", "/conversations?"+q, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		return convIDs(p.Items)
	}
	for q, want := range map[string][]int64{
		"q=plan":                         {job, team, plan},
		"q=plan&from=bob":                {team},
		"q=&from=Carol":                  {plan},
		"q=&has=files":                   {plan},
		"q=plan&kind=automations":        {job},
		"kind=agents":                    {},
		"q=billing&from=bob":             {},
		"q=&from=bob&kind=projects":      {},
		"q=&from=bob":                    {team},
		"q=billing&from=carol&has=files": {plan},
	} {
		if got := find(q); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v (never %d)", q, got, want, secret)
		}
	}
	if got := callAs(t, mux, asAlice, "GET", "/conversations?q=x&kind=odd", nil).Code; got != 400 {
		t.Fatalf("a kind there isn't: %d", got)
	}
}

// What a person asked last, to be asked again: their own openers, each once,
// the short ones.
func TestRecentAsks(t *testing.T) {
	ag, mux := accessFixture(t)
	open := func(owner, text string) {
		id := chatAt(t, ag, owner, clip(text, 20), 1000)
		for i, s := range []string{text, "and then?"} {
			m := &Message{RunID: id, Role: "user", Content: s}
			_, _ = ag.db.addMessage(m)
			if err := ag.db.recordAsk(m, "human", owner); err != nil {
				t.Fatal(i, err)
			}
		}
	}
	open("alice", "What changed?")
	open("alice", "Read this:\n\nlorem ipsum")
	open("bob", "Bob's own")
	open("alice", strings.Repeat("long ", 60))
	open("alice", "Weekly report\n\n[attached: n.csv (text/csv, 2 KB)]")
	open("alice", "what changed?")
	var out struct{ Asks []recentAsk }
	_ = json.Unmarshal(callAs(t, mux, asAlice, "GET", "/asks/recent", nil).Body.Bytes(), &out)
	var got []string
	for _, a := range out.Asks {
		got = append(got, a.Text)
	}
	if fmt.Sprintf("%q", got) != `["what changed?" "Weekly report"]` || out.Asks[0].Ms == 0 || out.Asks[0].Run == 0 {
		t.Fatalf("asked: %q", got)
	}
}

// A conversation's row on the stream says to who archived it that they did:
// what it says next is no news for their list. To anybody else it doesn't.
func TestStreamRowSaysArchived(t *testing.T) {
	ag, mux := accessFixture(t)
	id := chatAt(t, ag, "alice", "the plan", 1000)
	_, _ = ag.db.q.Exec(`UPDATE runs SET visibility='team' WHERE id=?`, id)
	ag.acl.flush(id)
	h := http.Handler(mux)
	hdr := func(c caller) map[string]string {
		return map[string]string{"X-XBin-From": c.from, "X-XBin-Role": "admin", "X-XBin-User": c.user, "X-XBin-User-Level": c.level}
	}
	alice, bob := followAs(t, h, "/stream", hdr(asAlice)), followAs(t, h, "/stream", hdr(asBob))
	rows := func(s *sseReader) (out []any) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, ev := range s.evs {
			if d, ok := ev.Data.(map[string]any); ok && ev.Type == evRun && ev.Run == id {
				out = append(out, d["archivedAt"] != nil)
			}
		}
		return out
	}
	waitFor(t, "both listen", func() bool {
		ag.eng.hub.mu.Lock()
		defer ag.eng.hub.mu.Unlock()
		return len(ag.eng.hub.subs) == 2
	})
	for i, archived := range []bool{true, false} {
		serveJSON(t, h, as("PATCH", fmt.Sprintf("/runs/%d", id), fmt.Sprintf(`{"archived":%v}`, archived), hdr(asAlice)), 200, nil)
		waitFor(t, "a row each", func() bool { return len(rows(alice)) == i+1 && len(rows(bob)) == i+1 })
	}
	if a, b := fmt.Sprint(rows(alice)), fmt.Sprint(rows(bob)); a != "[true false]" || b != "[false false]" {
		t.Fatalf("archived, by their rows: alice %s, bob %s", a, b)
	}
}
