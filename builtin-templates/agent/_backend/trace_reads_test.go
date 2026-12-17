package main

// trace_reads_test.go — the trace's reads over a real conversation (D354):
// turns, a tool call, a forced compaction and the titler, every call made
// through the real gateway to a scripted upstream; each read through the
// route table answers its shape (shapes.json, strict) with golden.json's
// structure, every call's body read back is the body the upstream got
// (its SHA-256 too), and who may read is the conversation's own rule.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// scriptedUpstream answers as a model would: the summariser a summary, the
// titler a title, "remember" a memory_set call, anything else "ok".
func scriptedUpstream(t *testing.T) *upstream {
	return newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		sys, last := "", ""
		if len(req.Messages) > 0 {
			sys, _ = req.Messages[0].Content.(string)
			last, _ = req.Messages[len(req.Messages)-1].Content.(string)
		}
		plain := func(text string) { // a call that does not stream gets a body
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"chatcmpl-B","choices":[{"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":90,"completion_tokens":9,"total_tokens":99}}`, jsonQ(text))
		}
		stream := bytes.Contains(body, []byte(`"stream":true`))
		switch {
		case strings.HasPrefix(sys, summarizerSystem[:40]):
			if stream {
				chatOK(w, "SUMMARY: the person asked for colors.")
			} else {
				plain("SUMMARY: the person asked for colors.")
			}
		case strings.HasPrefix(sys, titlePrompt[:30]):
			if stream {
				chatOK(w, "Colors")
			} else {
				plain("Colors")
			}
		case !stream:
			plain(fmt.Sprintf("ok %d", n))
		case strings.Contains(last, "remember blue") && req.Messages[len(req.Messages)-1].Role == "user":
			sse(w, `{"id":"chatcmpl-M","choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_mem","type":"function","function":{"name":"memory_set","arguments":"{\"key\":\"color\",\"value\":\"blue <b>\"}"}}]},"finish_reason":"tool_calls"}]}`,
				`{"id":"chatcmpl-M","choices":[],"usage":{"prompt_tokens":300,"completion_tokens":12,"total_tokens":312,"prompt_tokens_details":{"cached_tokens":0}}}`, `[DONE]`)
		default:
			chatOK(w, fmt.Sprintf("ok %d", n))
		}
	})
}

// traceFixture is a conversation of alice's (carol a participant, dave a
// viewer) with three turns, a tool call, a compaction and a title, every
// model call through the gateway.
func traceFixture(t *testing.T) (*Agent, *http.ServeMux, *upstream, int64) {
	t.Helper()
	ag, mux := accessFixture(t)
	u := scriptedUpstream(t)
	ag.eng.llm = testGW(u.srv)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat", TitleSrc: "clip"}, true)
	for i, m := range []string{"hello there", "please remember blue", "and now <something> \"else\""} {
		send(t, ag, id, m)
		want := i + 1
		waitFor(t, "an answer to "+m, func() bool { return strings.Count(transcript(ag.db, id), "A:ok") >= want })
		waitQuiet(t, ag)
	}
	if w := serve(handleCompact, "POST", "/runs/x/compact", id, nil, ""); w.Code != 200 {
		t.Fatalf("compact = %d %s", w.Code, w.Body)
	}
	send(t, ag, id, "after the compaction")
	waitFor(t, "the answer after the compaction", func() bool { return strings.Contains(transcript(ag.db, id), "U:after the compaction | A:ok") })
	waitQuiet(t, ag)
	traceStoreOf(ag.db).flush(5e9)
	return ag, mux, u, id
}

// traceGet reads one route as alice: its body, failing on another status.
func traceGet(t *testing.T, mux *http.ServeMux, c caller, path string, want int) []byte {
	t.Helper()
	w := callAs(t, mux, c, "GET", path, nil)
	if w.Code != want {
		t.Fatalf("GET %s: %d, want %d: %s", path, w.Code, want, w.Body)
	}
	return w.Body.Bytes()
}

func TestTraceReads(t *testing.T) {
	_, mux, u, id := traceFixture(t)
	base := fmt.Sprintf("/runs/%d/trace/", id)

	head := mustShape(t, "head", traceGet(t, mux, asAlice, base+"head", 200))
	sameKeys(t, "head", head)
	distinct := map[string][]byte{}
	for _, b := range u.bodies {
		s := sha256.Sum256(b)
		distinct[hex.EncodeToString(s[:])] = b
	}
	tot := head["totals"].(map[string]any)
	if head["truth"] != "exact" || int(tot["calls"].(float64)) != len(distinct) || tot["compactions"].(float64) != 1 || tot["tools"].(float64) != 1 {
		t.Fatalf("head: truth %v, totals %v; %d bodies sent", head["truth"], tot, len(distinct))
	}

	calls := mustShape(t, "calls", traceGet(t, mux, asAlice, base+"calls", 200))
	sameKeys(t, "calls", calls)
	purposes := calls["dict"].(map[string]any)["purpose"].([]any)
	for _, p := range []string{"turn", "compact", "title"} {
		if !strings.Contains(fmt.Sprint(purposes), p) {
			t.Fatalf("no %s call among %v", p, purposes)
		}
	}
	more := mustShape(t, "calls", traceGet(t, mux, asAlice, base+"calls?from=2&limit=2&fields=ttft,bytes,parts,g.sys,g.user,wire,finish", 200))
	if more["count"].(float64) != 2 || more["next"].(float64) != 4 {
		t.Fatalf("a page of 2 from 2: %v", more)
	}

	// every call: its shape, its body read back (in ranges) is what was sent
	for n := 1; n <= len(distinct); n++ {
		c := mustShape(t, "call", traceGet(t, mux, asAlice, fmt.Sprintf("%scall/%d", base, n), 200))
		if n == 1 {
			sameKeys(t, "call", c)
		}
		req := c["request"].(map[string]any)
		sent, ok := distinct[req["bodySha256"].(string)]
		if !ok || req["truth"] != "exact" || int(req["bodyLen"].(float64)) != len(sent) {
			t.Fatalf("call %d: its body's hash is no body sent (truth %v)", n, req["truth"])
		}
		var got []byte
		for off := 0; ; {
			b := mustShape(t, "body", traceGet(t, mux, asAlice, fmt.Sprintf("%sbody/%d?offset=%d&limit=700", base, n, off), 200))
			got = append(got, b["text"].(string)...)
			off = int(b["end"].(float64))
			if off >= int(b["total"].(float64)) {
				break
			}
		}
		if !bytes.Equal(got, sent) {
			t.Fatalf("call %d: the body read back differs from the body sent", n)
		}
		// the recipe's parts and literals, at their offsets, are the body
		for _, e := range req["recipe"].([]any) {
			ent := e.(map[string]any)
			at := int(ent["at"].(float64))
			if lit, ok := ent["lit"].(string); ok && !bytes.HasPrefix(sent[at:], []byte(lit)) {
				t.Fatalf("call %d: a literal at %d is not the body's", n, at)
			}
		}
	}

	// a user message's part reads back as its text; a system section names
	// its source
	c1 := mustShape(t, "call", traceGet(t, mux, asAlice, base+"call/1", 200))
	var userH, ruleH string
	for _, e := range c1["request"].(map[string]any)["recipe"].([]any) {
		ent := e.(map[string]any)
		switch ent["kind"] {
		case "msg.user":
			userH = ent["h"].(string)
		case "sys.rule":
			ruleH = ent["h"].(string)
		}
	}
	parts := mustShape(t, "parts", traceGet(t, mux, asAlice, base+"parts?h="+userH+","+ruleH+","+strings.Repeat("0", 64), 200))
	sameKeys(t, "parts", parts)
	ps := parts["parts"].([]any)
	if len(ps) != 2 || !strings.Contains(ps[0].(map[string]any)["text"].(string), "hello there") || len(parts["missing"].([]any)) != 1 {
		t.Fatalf("parts: %v", parts)
	}
	if src := ps[1].(map[string]any)["source"].(map[string]any); src["kind"] != "go" || src["name"] != "reminderRule" {
		t.Fatalf("the rule's source: %v", src)
	}

	steps := mustShape(t, "steps", traceGet(t, mux, asAlice, base+"steps", 200))
	sameKeys(t, "steps", steps)
	var cmp, tool map[string]any
	for _, it := range steps["items"].([]any) {
		switch m := it.(map[string]any); m["kind"] {
		case "compaction":
			cmp = m
		case "tool":
			tool = m
		}
	}
	if cmp == nil || len(cmp["folded"].([]any)) == 0 || cmp["summaryCall"].(float64) == 0 || cmp["summary"] == nil {
		t.Fatalf("the compaction step: %v", cmp)
	}
	if tool == nil || tool["name"] != "memory_set" || tool["status"] != "completed" || tool["call"].(float64) == 0 {
		t.Fatalf("the tool step: %v", tool)
	}
	if steps["total"] != tot["steps"] || float64(len(steps["items"].([]any))) != tot["steps"] {
		t.Fatalf("head counts %v steps, the timeline has %v", tot["steps"], steps["total"])
	}
	only := mustShape(t, "steps", traceGet(t, mux, asAlice, base+"steps?kinds=compaction", 200))
	if len(only["items"].([]any)) != 1 {
		t.Fatalf("steps of one kind: %v", only)
	}

	hits := mustShape(t, "search", traceGet(t, mux, asAlice, base+"search?q=HELLO%20THERE", 200))
	sameKeys(t, "search", hits)
	sameKeys(t, "body", mustShape(t, "body", traceGet(t, mux, asAlice, base+"body/1", 200)))
	if len(hits["hits"].([]any)) == 0 || hits["total"].(float64) < 1 {
		t.Fatalf("search: %v", hits)
	}
	if h := hits["hits"].([]any)[0].(map[string]any); h["offset"].(float64) < 0 || !strings.Contains(strings.ToLower(h["snippet"].(string)), "hello there") {
		t.Fatalf("a hit: %v", h)
	}

	// analyses are served (trace_analyses_test.go has them whole): none yet, and the offer
	if page := mustShape(t, "analyses", traceGet(t, mux, asAlice, base+"analyses", 200)); len(page["items"].([]any)) != 0 || page["offer"] == nil {
		t.Errorf("analyses: %v", page)
	}
	// not served: findings; bad requests, unknown calls and analyses
	for path, want := range map[string]int{"findings": 501, "analyses/a1": 404, "call/999": 404, "call/x": 400,
		"parts": 400, "parts?h=zz": 400, "calls?fields=nope": 400, "body/1?wire=upstream": 501, "search": 400, "nope": 404} {
		w := callAs(t, mux, asAlice, "GET", base+path, nil)
		if w.Code != want {
			t.Errorf("%s: %d, want %d (%s)", path, w.Code, want, w.Body)
			continue
		}
		var e map[string]any
		if json.Unmarshal(w.Body.Bytes(), &e) != nil || e["code"] == nil || e["error"] == nil {
			t.Errorf("%s: no TraceError: %s", path, w.Body)
		}
	}
	if w := callAs(t, mux, asAlice, "POST", base+"analyses", map[string]any{"kind": "sideways", "target": map[string]any{}}); w.Code != 400 {
		t.Errorf("analyse of no kind: %d", w.Code)
	}
}

// Who may read a conversation's trace is who may read the conversation:
// another person gets 404, a manager without a pass into another person's
// private conversation 404, view-as 404 (a team-visible one 200), its
// members 200; the trace of a sub-run is its root's.
func TestTraceAccess(t *testing.T) {
	ag, mux, _, id := traceFixture(t)
	team := runAs(t, ag, runStamp{Owner: "alice", Visibility: visTeam, TeamRole: roleViewer, Origin: "chat"}, false)
	kid, _ := ag.db.createRun("kid", "{}", id)
	for _, c := range []struct {
		who  string
		c    caller
		run  int64
		want int
	}{
		{"the owner", asAlice, id, 200}, {"another person", asBob, id, 404}, {"a manager", asMgr, id, 404},
		{"view-as", asViewAs, id, 404}, {"a participant", asCarol, id, 200}, {"a viewer", asDave, id, 200},
		{"an element", asElement, id, 404}, {"the tile itself", asSystem, id, 200}, {"no one", asNobody, id, 403},
		{"view-as, team-visible", asViewAs, team, 200}, {"another person, team-visible", asBob, team, 200},
		{"another person, a sub-run", asBob, kid, 404}, {"a member, a sub-run", asCarol, kid, 200},
	} {
		for _, read := range []string{"head", "calls", "call/1", "body/1", "parts?h=" + strings.Repeat("a", 64), "steps", "search?q=x"} {
			want := c.want
			if want == 200 && c.run == team && strings.HasPrefix(read, "call/") || want == 200 && c.run == team && strings.HasPrefix(read, "body/") {
				want = 404 // the team conversation has no calls
			}
			if w := callAs(t, mux, c.c, "GET", fmt.Sprintf("/runs/%d/trace/%s", c.run, read), nil); w.Code != want {
				t.Errorf("%s reads %s of #%d: %d, want %d (%s)", c.who, read, c.run, w.Code, want, strings.TrimSpace(w.Body.String()))
			}
		}
	}
	// the sub-run's trace is its root's trajectory
	h := mustShape(t, "head", traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/head", kid), 200))
	if h["id"] != fmt.Sprint(id) || len(h["runs"].([]any)) != 2 {
		t.Fatalf("a sub-run's head: id %v, %d runs", h["id"], len(h["runs"].([]any)))
	}
}

// A conversation from before capture is served best effort: its calls
// reconstructed from the journal and the transcript, each request saying
// how it may differ, its parts and body readable; the calls captured
// after it are numbered on from them.
func TestTraceBeforeCapture(t *testing.T) {
	ag, mux := accessFixture(t) // the scripted fake model: the gateway, and so capture, is not on its path
	f := fakeOf(ag)
	f.on(func(r LLMRequest) bool { return true }, say("old answer"))
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	send(t, ag, id, "an old question")
	waitFor(t, "the old answer", func() bool { return strings.Contains(transcript(ag.db, id), "A:old answer") })
	waitQuiet(t, ag)
	base := fmt.Sprintf("/runs/%d/trace/", id)
	head := mustShape(t, "head", traceGet(t, mux, asAlice, base+"head", 200))
	if head["truth"] != "reconstructed" || len(head["notes"].([]any)) == 0 {
		t.Fatalf("head: truth %v notes %v", head["truth"], head["notes"])
	}
	calls := mustShape(t, "calls", traceGet(t, mux, asAlice, base+"calls", 200))
	if flags := calls["cols"].(map[string]any)["flags"].([]any); len(flags) != 1 || int(flags[0].(float64))&flagReconstructed == 0 {
		t.Fatalf("calls: %v", calls)
	}
	c := mustShape(t, "call", traceGet(t, mux, asAlice, base+"call/1", 200))
	req := c["request"].(map[string]any)
	if req["truth"] != "reconstructed" || len(req["drift"].([]any)) == 0 {
		t.Fatalf("a call from before capture: %v", req)
	}
	var userH string
	for _, e := range req["recipe"].([]any) {
		if ent := e.(map[string]any); ent["kind"] == "msg.user" {
			userH = ent["h"].(string)
		}
	}
	p := mustShape(t, "parts", traceGet(t, mux, asAlice, base+"parts?h="+userH, 200))
	if ps := p["parts"].([]any); len(ps) != 1 || ps[0].(map[string]any)["text"] != "an old question" || ps[0].(map[string]any)["truth"] != "reconstructed" {
		t.Fatalf("a reconstructed part: %v", p)
	}
	b := mustShape(t, "body", traceGet(t, mux, asAlice, base+"body/1", 200))
	if b["truth"] != "reconstructed" || b["sha256"] != req["bodySha256"] {
		t.Fatalf("a reconstructed body: %v", b)
	}
	// capture begins: its first call is numbered after the one before it
	u := scriptedUpstream(t)
	ag.eng.llm = testGW(u.srv)
	send(t, ag, id, "a new question")
	waitFor(t, "the new answer", func() bool { return strings.Contains(transcript(ag.db, id), "U:a new question | A:ok") })
	waitQuiet(t, ag)
	traceStoreOf(ag.db).flush(5e9)
	c2 := mustShape(t, "call", traceGet(t, mux, asAlice, base+"call/2", 200))
	if c2["request"].(map[string]any)["truth"] != "exact" {
		t.Fatalf("the first captured call is not call 2: %v", c2["request"].(map[string]any)["truth"])
	}
	if h := mustShape(t, "head", traceGet(t, mux, asAlice, base+"head", 200)); h["truth"] != "exact" || h["totals"].(map[string]any)["calls"].(float64) != 2 {
		t.Fatalf("head after capture began: %v %v", h["truth"], h["totals"])
	}
}

// A person's partition: their conversation's trace is theirs — read there
// as every run route is; another person, a manager without a pass and
// view-as are refused as anywhere.
func TestTracePartitioned(t *testing.T) {
	setMode(t, modeUser, "alice")
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	for _, c := range []struct {
		who  string
		c    caller
		want int
	}{{"the person", asAlice, 200}, {"another person", asBob, 404}, {"a manager", asMgr, 404}, {"view-as", asViewAs, 404}} {
		if w := callAs(t, mux, c.c, "GET", fmt.Sprintf("/runs/%d/trace/head", id), nil); w.Code != c.want {
			t.Errorf("%s in alice's partition: %d, want %d (%s)", c.who, w.Code, c.want, w.Body)
		} else if c.want == 200 {
			mustShape(t, "head", w.Body.Bytes())
		}
	}
}

// A conversation's trace lives and dies with it.
func TestTraceDeletedWithItsRun(t *testing.T) {
	ag, mux, _, id := traceFixture(t)
	count := func() (reqs, chunks int) {
		_ = ag.db.q.QueryRow(`SELECT count(*) FROM trace_req`).Scan(&reqs)
		_ = ag.db.q.QueryRow(`SELECT count(*) FROM trace_chunk`).Scan(&chunks)
		return
	}
	if r, c := count(); r == 0 || c == 0 {
		t.Fatalf("nothing captured: %d calls, %d chunks", r, c)
	}
	if w := callAs(t, mux, asAlice, "DELETE", fmt.Sprintf("/runs/%d", id), nil); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if r, c := count(); r != 0 || c != 0 {
		t.Fatalf("after the delete: %d calls, %d chunks", r, c)
	}
}

// The sealed workspace agent serves its sessions' traces on the same
// routes, to its person alone (wsMay admits them; the guard does the rest).
func TestTraceWorkspaceAgent(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	w := fx.call(t, wsAlice, "GET", fmt.Sprintf("/runs/%d/trace/head", s.Run), nil)
	if w.Code != 200 {
		t.Fatalf("the person's own session: %d %s", w.Code, w.Body)
	}
	if h := mustShape(t, "head", w.Body.Bytes()); h["agent"].(map[string]any)["engine"] != "ws" {
		t.Fatalf("head: %v", h["agent"])
	}
	bob := caller{from: "user:bob", user: "bob", level: "read"}
	if w := fx.call(t, bob, "GET", fmt.Sprintf("/runs/%d/trace/head", s.Run), nil); w.Code != 404 && w.Code != 403 {
		t.Fatalf("another person: %d %s", w.Code, w.Body)
	}
}
