package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// "Diagnose context" of a conversation with a fork (D354, D410): every
// message is once in the timeline, under the run that wrote it; the fork's
// requests name the parent's messages as their source; the fork says whose
// it is — with capture, and reconstructed.
func TestTraceOfAFork(t *testing.T) {
	ag, mux := accessFixture(t)
	u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &req)
		last := req.Messages[len(req.Messages)-1]
		text := stripReminder(fmt.Sprint(last.Content))
		switch {
		case !req.Stream: // the titler
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Titled"},"finish_reason":"stop"}]}`)
		case last.Role == "user" && text == "split it":
			sse(w, `{"id":"c","choices":[{"delta":{"content":"I split it.","tool_calls":[{"index":0,"id":"m1","type":"function","function":{"name":"memory_get","arguments":"{\"key\":\"k\"}"}},{"index":1,"id":"f1","type":"function","function":{"name":"subagent_spawn","arguments":"{\"task\":\"JOB\",\"fork\":true}"}}]},"finish_reason":"tool_calls"}]}`,
				`{"id":"c","choices":[],"usage":{"prompt_tokens":300,"completion_tokens":12,"total_tokens":312}}`, `[DONE]`)
		case strings.Contains(text, "Your job: JOB"):
			chatOK(w, "FORK'S ANSWER")
		default:
			chatOK(w, fmt.Sprintf("ok %d", n))
		}
	})
	ag.eng.llm = testGW(u.srv)
	run := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat", TitleSrc: "user"}, false)
	for _, m := range []string{"hello there", "split it"} {
		send(t, ag, run, m)
		waitQuiet(t, ag)
	}
	traceStoreOf(ag.db).flush(5e9)
	forks := forksOf(t, ag.db, run)
	if len(forks) != 1 {
		t.Fatalf("%d forks:\n%s", len(forks), transcript(ag.db, run))
	}
	id := forks[0]
	fork := ag.db.forkOf(id)

	// on the wire: the fork's body begins with the parent's next, through the message that made it
	var forkBody, nextBody []byte
	for _, b := range u.bodies {
		switch {
		case bytes.Contains(b, []byte("Your job: JOB\\n")): // (its own words, JSON-escaped)
			forkBody = b
		case bytes.Contains(b, []byte("FORK'S ANSWER")):
			nextBody = b
		}
	}
	if forkBody == nil || nextBody == nil {
		t.Fatal("no body of the fork's, or none of its parent's after it")
	}
	n := 0
	for n < len(forkBody) && forkBody[n] == nextBody[n] {
		n++
	}
	if made := bytes.Index(nextBody, []byte(`"id":"f1"`)); made < 0 || n < made+len(`"id":"f1"`) || !bytes.Contains(nextBody[:n], []byte("I split it.")) {
		t.Errorf("the two bodies part at byte %d: …%s", n, around(nextBody, n))
	}

	check := func(t *testing.T, truth, answers string) {
		base := fmt.Sprintf("/runs/%d/trace/", id)
		head := mustShape(t, "head", traceGet(t, mux, asAlice, base+"head", 200))
		runs := head["runs"].([]any)
		if len(runs) != 2 {
			t.Fatalf("%d runs", len(runs))
		}
		if r := runs[0].(map[string]any); r["fork"] != nil {
			t.Errorf("the conversation says it is a fork of %v", r["fork"])
		}
		r := runs[1].(map[string]any)
		if r["fork"] != itoa(run) || r["parent"] != itoa(run) || r["calls"].(float64) != 1 || r["link"].(map[string]any)["state"] != "delivered" {
			t.Errorf("the fork: %v", r)
		}
		steps := mustShape(t, "steps", traceGet(t, mux, asAlice, base+"steps", 200))
		seen, of := map[string]int{}, map[string][]string{}
		for _, it := range steps["items"].([]any) {
			s := it.(map[string]any)
			switch s["kind"] {
			case "msg":
				seen["msg:"+s["msg"].(string)]++
				of[s["run"].(string)] = append(of[s["run"].(string)], s["role"].(string))
			case "tool":
				seen["tool:"+s["id"].(string)]++
				of[s["run"].(string)] = append(of[s["run"].(string)], s["name"].(string))
			}
		}
		for k, n := range seen {
			if n != 1 {
				t.Errorf("%s is %d times in the timeline", k, n)
			}
		}
		if got := strings.Join(of[itoa(id)], " "); got != "user assistant" { // its directive, its answer
			t.Errorf("the fork's own steps: %q", got)
		}
		src := &traceSource{db: ag.db, root: run, engine: "agtt"}
		tr, _ := src.load(true)
		if a, b := src.stepCounts(tr), src.stepSummary(tr); a.steps != b.steps || a.tools != b.tools {
			t.Errorf("counted %+v, built %+v", a, b)
		}

		// its request: the parent's messages are named as the parent's
		var call map[string]any
		for n := 1; n <= int(head["totals"].(map[string]any)["calls"].(float64)); n++ {
			if c := mustShape(t, "call", traceGet(t, mux, asAlice, fmt.Sprintf("%scall/%d", base, n), 200)); c["run"] == itoa(id) {
				call = c
			}
		}
		if call == nil {
			t.Fatal("no call of the fork's")
		}
		req := call["request"].(map[string]any)
		if req["truth"] != truth {
			t.Errorf("its request is %v, want %s", req["truth"], truth)
		}
		parents := map[string]bool{}
		mine, _ := ag.db.messages(run, false)
		for _, m := range mine {
			if m.Seq <= fork.Seq {
				parents[itoa(m.ID)] = true
			}
		}
		own, _ := ag.db.ownMessages(id)
		got := []string{}
		for _, e := range req["recipe"].([]any) {
			ent := e.(map[string]any)
			kind, _ := ent["kind"].(string)
			if !strings.HasPrefix(kind, "msg.") {
				continue
			}
			p := mustShape(t, "parts", traceGet(t, mux, asAlice, base+"parts?h="+ent["h"].(string), 200))
			part := p["parts"].([]any)[0].(map[string]any)
			s := part["source"].(map[string]any)
			who := "?"
			switch {
			case s["kind"] == "go":
				who = s["name"].(string)
			case s["kind"] == "unknown": // an answer's text, held since it came back, before it was a message
				who = "unknown"
			case s["kind"] == "msg" && parents[s["id"].(string)]:
				who = "parent"
			case s["kind"] == "msg" && s["id"] == itoa(own[0].ID):
				who = "directive"
			}
			got = append(got, kind+":"+who)
		}
		// hello, its answer, split it, the answer with the calls, memory_get's result, the fork's own call, the directive
		want := strings.ReplaceAll("msg.user:parent msg.assistant:A msg.user:parent msg.assistant:A msg.calls:parent msg.tool:parent msg.tool:forkHere msg.user:directive", ":A ", ":"+answers+" ")
		if s := strings.Join(dropDup(got, "msg.calls:parent"), " "); s != want {
			t.Errorf("the request's messages come from\n %s\nwant\n %s", s, want)
		}
	}
	t.Run("captured", func(t *testing.T) { check(t, "exact", "unknown") })
	for _, tab := range []string{"trace_req", "trace_chunk"} {
		if _, err := ag.db.q.Exec(`DELETE FROM ` + tab); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ag.db.q.Exec(`UPDATE steps SET detail=json_remove(detail, '$.trace') WHERE kind='llm_call'`); err != nil {
		t.Fatal(err)
	}
	t.Run("from before capture", func(t *testing.T) { check(t, "reconstructed", "parent") })
}

// dropDup is xs with a run of x's made one (a message's calls are a part
// each).
func dropDup(xs []string, x string) []string {
	out := xs[:0:0]
	for i, s := range xs {
		if s == x && i > 0 && xs[i-1] == x {
			continue
		}
		out = append(out, s)
	}
	return out
}

// A fork whose parent was compacted: the summary in force is named, and
// the parent's rows are, where no capture says so itself.
func TestForkRequestNamesItsSources(t *testing.T) {
	s := newForkScene(t, Config{Class: classInternal, Toolset: "private", Subagents: true})
	_, one, _ := s.forkStep(t)
	db := s.ag.db
	var sum int64
	_ = db.q.QueryRow(`SELECT id FROM summaries WHERE run_id=?`, s.run).Scan(&sum)
	mine, _ := db.messages(s.run, false)
	ids := map[string]bool{}
	for _, m := range mine {
		ids[itoa(m.ID)] = true
	}
	tb, err := chatCodec{}.build(one)
	if err != nil {
		t.Fatal(err)
	}
	var first string
	_ = db.q.QueryRow(`SELECT id FROM messages WHERE run_id=? AND seq=1`, s.run).Scan(&first)
	n := 0
	for _, e := range tb.ents {
		if !e.isPart || e.info.src == nil {
			continue
		}
		switch p := e.info; {
		case p.kind == "sys.summary" && (p.src.Kind != "summary" || p.src.ID != itoa(sum)):
			t.Errorf("the summary comes from %+v, want summary %d", *p.src, sum)
		case p.kind == "sys.task" && (p.src.Kind != "ask" || p.src.ID != first):
			t.Errorf("the task comes from %+v, want message %s", *p.src, first)
		case strings.HasPrefix(p.kind, "msg.") && p.src.Kind == "msg" && !bytes.Contains(tb.b[e.off:e.off+e.n], []byte("JOB-ONE: argue for plan A\\n")):
			n++
			if !ids[p.src.ID] {
				t.Errorf("a %s comes from message %s, which is none of the parent's: %s", p.kind, p.src.ID, clip(string(tb.b[e.off:e.off+e.n]), 80))
			}
		}
	}
	if n < 10 {
		t.Errorf("only %d parts of the parent's", n)
	}
}
