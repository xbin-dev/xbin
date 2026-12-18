package main

// trace_capture_test.go — the capture through the real gateway (D354):
// every body an upstream received is a call of the trace whose recipe,
// read back from the store, is those bytes (TestTraceRecipeEqualsBytesSent)
// — on a plain call, transport retries (one call, its attempts), the
// Responses fallback, a refused reasoning replay and a moved model (each a
// new call naming the first) — and capture never costs a call: a store
// that fails, a full queue, a closed database leave the call as it was.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// upstream records every body it is sent and answers with answer.
type upstream struct {
	mu     sync.Mutex
	bodies [][]byte
	paths  []string
	srv    *httptest.Server
}

func newUpstream(t *testing.T, answer func(n int, r *http.Request, body []byte, w http.ResponseWriter)) *upstream {
	u := &upstream{}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		u.mu.Lock()
		u.bodies = append(u.bodies, b.Bytes())
		u.paths = append(u.paths, r.URL.Path)
		n := len(u.bodies)
		u.mu.Unlock()
		answer(n, r, b.Bytes(), w)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func chatOK(w http.ResponseWriter, text string) {
	sse(w, `{"id":"chatcmpl-T","choices":[{"delta":{"content":`+string(jsonQ(text))+`}}]}`,
		`{"id":"chatcmpl-T","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"chatcmpl-T","choices":[],"usage":{"prompt_tokens":120,"completion_tokens":7,"total_tokens":127,"prompt_tokens_details":{"cached_tokens":96}}}`,
		`[DONE]`)
}

// traceRig is a database with one run, and a gateway at an upstream.
func traceRig(t *testing.T) (*DB, int64) {
	t.Helper()
	fastWires(t)
	db := newTestDB(t)
	id, err := db.createRun("trace", "{}", 0)
	if err != nil {
		t.Fatal(err)
	}
	return db, id
}

// tracedReq is a request as the engine makes it: assembled messages with
// their traces, tools with their sources, the capture on.
func tracedReq(db *DB, run int64, model string) LLMRequest {
	return LLMRequest{Run: run, Purpose: "turn", Model: model, Stream: true, Msgs: traced(goldenMsgs(), 5, 12),
		Tools: goldenTools(), ToolSrc: toolSources(goldenTools()), Trace: &traceReq{store: traceStoreOf(db), run: run, purpose: "turn"}}
}

// assertBodies: every distinct body the upstream received is one call of
// the trace, its recipe read back from the store is those bytes, and the
// calls are as many as the distinct bodies; it answers the calls in order.
func assertBodies(t *testing.T, db *DB, u *upstream) []*traceRow {
	t.Helper()
	traceStoreOf(db).flush(5 * time.Second)
	rows := allTraceRows(t, db)
	seen := map[[32]byte]bool{}
	for _, b := range u.bodies {
		sum := sha256.Sum256(b)
		if seen[sum] {
			continue
		}
		seen[sum] = true
		var row *traceRow
		for _, r := range rows {
			if bytes.Equal(r.bodySha, sum[:]) {
				row = r
			}
		}
		if row == nil {
			t.Fatalf("a body the upstream received is no call of the trace: %.120s", b)
		}
		got, err := db.traceBodyOf(row)
		if err != nil {
			t.Fatalf("call %d: %v", row.n, err)
		}
		if !bytes.Equal(got, b) {
			t.Fatalf("call %d: the recipe's bytes differ from the body sent\n got %.200s\nsent %.200s", row.n, got, b)
		}
		if row.bodyLen != len(b) {
			t.Fatalf("call %d: body_len %d, sent %d", row.n, row.bodyLen, len(b))
		}
	}
	if len(rows) != len(seen) {
		t.Fatalf("%d calls in the trace, %d distinct bodies sent", len(rows), len(seen))
	}
	return rows
}

func allTraceRows(t *testing.T, db *DB) []*traceRow {
	t.Helper()
	q, err := db.q.Query(`SELECT ` + traceRowCols + ` FROM trace_req ORDER BY root_id, n`)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	var out []*traceRow
	for q.Next() {
		r, err := scanTraceRow(q)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func attemptsOf(t *testing.T, r *traceRow) []traceAttempt {
	t.Helper()
	return traceAttemptsOf(r)
}

func TestTraceRecipeEqualsBytesSent(t *testing.T) {
	t.Run("plain", func(t *testing.T) {
		db, run := traceRig(t)
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) { chatOK(w, "Hello <there>.") })
		rep, err := testGW(u.srv).Chat(context.Background(), tracedReq(db, run, "kimi-k3"), nil)
		if err != nil || asString(rep.Msg.Content) != "Hello <there>." {
			t.Fatalf("%v %+v", err, rep)
		}
		if rep.ResponseID != "chatcmpl-T" || !rep.CachedKnown || rep.CachedTokens != 96 {
			t.Fatalf("id %q cached %d/%v", rep.ResponseID, rep.CachedTokens, rep.CachedKnown)
		}
		rows := assertBodies(t, db, u)
		r := rows[0]
		if r.n != 1 || r.status != "ok" || r.wire != "chat" || r.respID != "chatcmpl-T" || r.purpose != "turn" || r.path != llm.PathChat {
			t.Fatalf("row %+v", r)
		}
		if !strings.Contains(r.usage, `"cached":96`) || !strings.Contains(r.params, `"stream":true`) || strings.Contains(r.params, "messages") {
			t.Fatalf("usage %s params %s", r.usage, r.params)
		}
		if a := attemptsOf(t, r); len(a) != 1 || a[0].Status != 200 || a[0].TtftMs == nil {
			t.Fatalf("attempts %+v", attemptsOf(t, r))
		}
		if r.key == "" || rep.trace.keyOf() != r.key {
			t.Fatalf("key %q, the reply's %q", r.key, rep.trace.keyOf())
		}
	})
	t.Run("transport retries are attempts of one call", func(t *testing.T) {
		db, run := traceRig(t)
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
			if n < 3 {
				w.Header().Set("Retry-After", "1")
				http.Error(w, `{"error":{"message":"overloaded"}}`, http.StatusServiceUnavailable)
				return
			}
			chatOK(w, "ok")
		})
		if _, err := testGW(u.srv).Chat(context.Background(), tracedReq(db, run, "kimi-k3"), nil); err != nil {
			t.Fatal(err)
		}
		rows := assertBodies(t, db, u)
		a := attemptsOf(t, rows[0])
		if len(u.bodies) != 3 || len(rows) != 1 || len(a) != 3 || a[0].Status != 503 || a[1].Status != 503 || a[2].Status != 200 {
			t.Fatalf("%d bodies, %d calls, attempts %+v", len(u.bodies), len(rows), a)
		}
		if a[0].RetryAfter == nil || *a[0].RetryAfter != 1000 || !strings.Contains(a[0].Error, "overloaded") {
			t.Fatalf("the first attempt: %+v", a[0])
		}
	})
	t.Run("the Responses fallback is a new call", func(t *testing.T) {
		db, run := traceRig(t)
		const model = "gpt-5-trace-fallback"
		t.Cleanup(func() { responsesFallbackMu.Lock(); delete(responsesFallback, model); responsesFallbackMu.Unlock() })
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
			if strings.HasSuffix(r.URL.Path, "/responses") {
				http.NotFound(w, r)
				return
			}
			chatOK(w, "via chat")
		})
		req := tracedReq(db, run, model)
		req.ReasoningEffort = "low"
		if _, err := testGW(u.srv).Chat(context.Background(), req, nil); err != nil {
			t.Fatal(err)
		}
		rows := assertBodies(t, db, u)
		if len(rows) != 2 || rows[0].wire != "responses" || rows[0].status != "error" || rows[1].wire != "chat" || rows[1].retryOf != 1 || rows[1].status != "ok" {
			t.Fatalf("%d calls: %+v", len(rows), rows)
		}
	})
	t.Run("a refused replay is a new call", func(t *testing.T) {
		db, run := traceRig(t)
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
			if bytes.Contains(body, []byte(`"reasoning_content"`)) {
				http.Error(w, `{"error":{"message":"unknown field: reasoning_content"}}`, http.StatusBadRequest)
				return
			}
			chatOK(w, "fine")
		})
		req := tracedReq(db, run, "deepseek-v4.1-flash")
		req.Msgs = traced(goldenReplayMsgs())
		for i := range req.Msgs {
			if r := req.Msgs[i].Replay; r != nil {
				c := *r
				c.Via = "|deepseek-v4.1-flash" // the pinned base's Via (gatewayLLM.Chat)
				req.Msgs[i].Replay = &c
			}
		}
		if _, err := testGW(u.srv).Chat(context.Background(), req, nil); err != nil {
			t.Fatal(err)
		}
		rows := assertBodies(t, db, u)
		if len(rows) != 2 || rows[0].status != "error" || rows[1].retryOf != 1 || rows[1].status != "ok" {
			t.Fatalf("%d calls: %+v", len(rows), rows)
		}
	})
	t.Run("a moved model is a new call", func(t *testing.T) {
		db, run := traceRig(t)
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
			if r.Header.Get("X-XBin-LLM-Expect-Model") != "" {
				http.Error(w, `{"error":{"code":"xbin_llm_model_moved","message":"the model moved"}}`, http.StatusConflict)
				return
			}
			chatOK(w, "fresh")
		})
		req := tracedReq(db, run, "kimi-k3")
		req.Msgs = traced(goldenMsgs())
		for i := range req.Msgs {
			if r := req.Msgs[i].Replay; r != nil && r.Wire == "chat" {
				c := *r
				c.Via = "|kimi-k3"
				req.Msgs[i].Replay = &c
			}
		}
		req.Expect = "kimi-k3"
		if _, err := testGW(u.srv).Chat(context.Background(), req, nil); err != nil {
			t.Fatal(err)
		}
		rows := assertBodies(t, db, u)
		if len(rows) != 2 || rows[1].retryOf != 1 {
			t.Fatalf("%d calls: %+v", len(rows), rows)
		}
	})
	t.Run("a turn retried names its first call", func(t *testing.T) {
		db, run := traceRig(t)
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
			if n == 1 {
				http.Error(w, `{"error":{"message":"bad"}}`, http.StatusBadRequest)
				return
			}
			chatOK(w, "again")
		})
		req := tracedReq(db, run, "kimi-k3")
		g := testGW(u.srv)
		if _, err := g.Chat(context.Background(), req, nil); err == nil {
			t.Fatal("the first try should fail")
		}
		req.Msgs = append(req.Msgs, wireMsg{Role: "user", Content: "once more"})
		if _, err := g.Chat(context.Background(), req, nil); err != nil {
			t.Fatal(err)
		}
		rows := assertBodies(t, db, u)
		if len(rows) != 2 || rows[1].retryOf != 1 {
			t.Fatalf("%d calls: %+v", len(rows), rows)
		}
	})
	t.Run("responses wire with images and the reminder", func(t *testing.T) {
		db, run := traceRig(t)
		u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) {
			sse(w, `{"type":"response.created","response":{"id":"resp_T"}}`, `{"type":"response.output_text.delta","delta":"seen"}`,
				`{"type":"response.completed","response":{"id":"resp_T","status":"completed","usage":{"input_tokens":50,"input_tokens_details":{"cached_tokens":0},"output_tokens":2}}}`)
		})
		img := imagePartFor("image/png", []byte("\x89PNG fake"))
		req := tracedReq(db, run, "gpt-5")
		req.Wire = "responses"
		req.Msgs = withReminder(traced([]wireMsg{{Role: "system", Content: "s <sys>"}, {Role: "user", Content: partsOf(nil, "look", []json.RawMessage{img})}}),
			reminderText("T", &Ask{Seq: 1, Text: "look"}, true, false))
		rep, err := testGW(u.srv).Chat(context.Background(), req, nil)
		if err != nil || rep.ResponseID != "resp_T" || !rep.CachedKnown || rep.CachedTokens != 0 {
			t.Fatalf("%v id %q cached %d/%v", err, rep.ResponseID, rep.CachedTokens, rep.CachedKnown)
		}
		rows := assertBodies(t, db, u)
		if rows[0].wire != "responses" || !strings.Contains(rows[0].usage, `"cached":0`) {
			t.Fatalf("%+v", rows[0])
		}
	})
}

// Capture never costs a call: a store whose writes fail, a full queue, a
// closed database — the call answers as it would without a trace.
func TestTraceNeverCostsACall(t *testing.T) {
	u := newUpstream(t, func(n int, r *http.Request, body []byte, w http.ResponseWriter) { chatOK(w, "answered") })
	t.Run("writes fail", func(t *testing.T) {
		db, run := traceRig(t)
		if _, err := db.q.Exec(`DROP TABLE trace_req`); err != nil {
			t.Fatal(err)
		}
		rep, err := testGW(u.srv).Chat(context.Background(), tracedReq(db, run, "m"), nil)
		if err != nil || asString(rep.Msg.Content) != "answered" {
			t.Fatalf("%v %+v", err, rep)
		}
		traceStoreOf(db).flush(5 * time.Second)
	})
	t.Run("queue full", func(t *testing.T) {
		db, run := traceRig(t)
		old := traceQueueBytes
		traceQueueBytes = 10
		t.Cleanup(func() { traceQueueBytes = old })
		rep, err := testGW(u.srv).Chat(context.Background(), tracedReq(db, run, "m"), nil)
		if err != nil || asString(rep.Msg.Content) != "answered" || rep.trace.keyOf() != "" {
			t.Fatalf("%v %+v", err, rep)
		}
		traceStoreOf(db).flush(5 * time.Second)
		if rows := allTraceRows(t, db); len(rows) != 0 {
			t.Fatalf("a dropped capture wrote %d rows", len(rows))
		}
	})
	t.Run("database closed", func(t *testing.T) {
		db, run := traceRig(t)
		req := tracedReq(db, run, "m")
		_ = db.sql.Close()
		rep, err := testGW(u.srv).Chat(context.Background(), req, nil)
		if err != nil || asString(rep.Msg.Content) != "answered" {
			t.Fatalf("%v %+v", err, rep)
		}
		traceStoreOf(db).flush(5 * time.Second)
	})
	t.Run("no capture", func(t *testing.T) {
		req := LLMRequest{Model: "m", Stream: true, Msgs: []wireMsg{{Role: "user", Content: "hi"}}}
		rep, err := testGW(u.srv).Chat(context.Background(), req, nil)
		if err != nil || asString(rep.Msg.Content) != "answered" || rep.trace != nil {
			t.Fatalf("%v %+v", err, rep)
		}
	})
}

// A live read holds every call whose body has gone to the model, even
// while the writer is behind it: a call's begin is queued before its body
// is sent, and the read waits for what was queued before it. Before, a
// read right after a turn (a loaded machine: the writer not yet run) found
// the turn's last call missing from a head that says "exact".
func TestTraceLiveReadHoldsQueuedCalls(t *testing.T) {
	db, run := traceRig(t)
	store := traceStoreOf(db)
	call := func(text string) {
		req := LLMRequest{Run: run, Purpose: "turn", Model: "m", Stream: true,
			Msgs:  []wireMsg{{Role: "system", Content: "be brief"}, {Role: "user", Content: text}},
			Trace: &traceReq{store: store, run: run, purpose: "turn"}}
		tb, err := chatCodec{}.build(req)
		if err != nil {
			t.Fatal(err)
		}
		c := req.Trace.begin(tb, "chat", "/v1/chat/completions", req)
		c.attemptEnd(c.attemptStart(), 200, nil, "")
		c.end(LLMReply{Msg: wireMsg{Role: "assistant", Content: "ok"}}, nil)
	}
	calls := func(out json.RawMessage) float64 {
		var h struct {
			Totals map[string]any `json:"totals"`
		}
		_ = json.Unmarshal(out, &h)
		n, _ := h.Totals["calls"].(float64)
		return n
	}
	call("one")
	store.flush(time.Minute)
	src := &traceSource{db: db, root: run, engine: "agtt", live: true}
	if out, terr := src.Read(context.Background(), "head", nil); terr != nil || calls(out) != 1 {
		t.Fatalf("the first call's head: %s %v", out, terr)
	}
	// the writer behind: the second call stays queued until it runs
	store.mu.Lock()
	store.writing = true
	store.mu.Unlock()
	call("two")
	type answer struct {
		out  json.RawMessage
		terr *traceErr
	}
	got := make(chan answer, 1)
	go func() {
		out, terr := src.Read(context.Background(), "head", nil)
		got <- answer{out, terr}
	}()
	var a answer
	answered := false
	waitFor(t, "the read to answer, or to wait for the writer", func() bool {
		select {
		case a = <-got:
			answered = true
			return true
		default:
		}
		store.mu.Lock()
		defer store.mu.Unlock()
		return store.waiting > 0
	})
	go store.run() // the writer catches up
	if !answered {
		a = <-got
	}
	if a.terr != nil || calls(a.out) != 2 {
		t.Fatalf("a live read with the second call queued: %s %v", a.out, a.terr)
	}
	// a read of a finished session (not live) reads what is there, at once
	if out, terr := (&traceSource{db: db, root: run, engine: "agtt"}).Read(context.Background(), "head", nil); terr != nil || calls(out) != 2 {
		t.Fatalf("not live: %s %v", out, terr)
	}
}
