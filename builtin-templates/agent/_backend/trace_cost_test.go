package main

// trace_cost_test.go — what capture costs (D354): the time it adds to a
// model call on the call's own path (well under a millisecond for a large
// request whose prefix is unchanged), and what a long run's trace takes in
// its database (5,000 calls: rows in the low MB, chunks about the
// transcript once).

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// bigReq is a large request as a long conversation sends it: a system
// prompt in sections, many tools, a long transcript of tool calls and
// results, the reminder on the last message.
func bigReq(rng *rand.Rand, msgs, resultBytes int) LLMRequest {
	var sys sysSecs
	for i := 0; i < 10; i++ {
		sys.add([]string{"sys.base", "sys.task", "sys.rule", "sys.notes"}[i%4], goProv("reminderRule"), words(rng, 3000))
	}
	out := []wireMsg{{Role: "system", Content: sys.b.String(), trace: &msgTrace{kind: "sys.base", src: &traceProv{Kind: "config", Name: "system"}, secs: sys.secs}}}
	for i := 0; len(out) < msgs; i++ {
		c := toolCall{ID: fmt.Sprintf("call_%d", i), Type: "function"}
		c.Function.Name, c.Function.Arguments = "bash", fmt.Sprintf(`{"command":"grep -rn thing%d ."}`, i)
		m := &Message{ID: int64(2 * i), Role: "assistant"}
		out = append(out, wireMsg{Role: "assistant", Content: words(rng, 200), ToolCalls: []toolCall{c}, trace: msgTraceOf(m, false)})
		m = &Message{ID: int64(2*i + 1), Role: "tool"}
		out = append(out, wireMsg{Role: "tool", ToolCallID: c.ID, Content: words(rng, resultBytes), trace: msgTraceOf(m, false)})
	}
	out = withReminder(out, reminderText("A long task", &Ask{Seq: 1, Text: "do it"}, true, false))
	var tools []toolSpec
	for i := 0; i < 60; i++ {
		tools = append(tools, toolSpec{Type: "function", Function: funcDef{Name: fmt.Sprintf("tool_%d", i), Description: words(rng, 400),
			Parameters: map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}}})
	}
	return LLMRequest{Run: 1, Purpose: "turn", Model: "m", Stream: true, Msgs: out, Tools: tools, ToolSrc: toolSources(tools)}
}

var wordList = strings.Fields("the agent reads a file then runs the tests and fixes what failed in upload resume handler chunk offset retry write error é ü 漢字 <tag> & \"quoted\"")

func words(rng *rand.Rand, n int) string {
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(wordList[rng.Intn(len(wordList))])
		b.WriteByte(' ')
	}
	return b.String()
}

// The time capture adds on a call's path: building the body as its recipe
// (instead of json.Marshal) and handing it to the store, against encoding
// it as before — for a request of ~400 KB whose prefix the previous call
// had (the store's writer works meanwhile, off the path).
func TestTraceHotPathCost(t *testing.T) {
	db, run := traceRig(t)
	rng := rand.New(rand.NewSource(1))
	req := bigReq(rng, 200, 1500)
	req.Run = run
	before, _ := legacyChat(req)
	store := traceStoreOf(db)
	// paired runs, the median of each: the writer's work (flushed between
	// runs, untimed) is not the call's
	const runs = 61
	var legacy, captured []time.Duration
	for i := 0; i < runs; i++ {
		t0 := time.Now()
		_, _ = legacyChat(req)
		legacy = append(legacy, time.Since(t0))
		r := req
		t0 = time.Now()
		r.Trace = &traceReq{store: store, run: run, purpose: "turn"}
		tb, _ := chatCodec{}.build(r)
		c := r.Trace.begin(tb, "chat", "/v1/chat/completions", r)
		a := c.attemptStart()
		c.attemptEnd(a, 200, nil, "")
		c.end(LLMReply{Msg: wireMsg{Role: "assistant", Content: "ok"}}, nil)
		captured = append(captured, time.Since(t0))
		store.flush(10 * time.Second)
	}
	// the best of each side's interleaved runs: the least another process's
	// load could slow (a shard beside eleven on four cores took both medians
	// up and their difference past any absolute bound), and capture's cost
	// as a multiple of the json.Marshal it replaces on the same machine at
	// the same moment. As built, building the recipe costs about what the
	// marshal did (×0.9 here); one marshal more on the path (×1.9) fails.
	l, c := slices.Min(legacy), slices.Min(captured)
	ratio := float64(c) / float64(l)
	t.Logf("a %d KB request, best of %d interleaved pairs: json.Marshal %v, built as a recipe and captured %v: ×%.2f", len(before)>>10, runs, l, c, ratio)
	if ratio > 1.5 {
		t.Fatalf("capture costs ×%.2f the json.Marshal it replaces on a call's path (%v against %v); the bound is ×1.5", ratio, c, l)
	}
}

// A long run: 5,000 calls of a conversation that grows by a tool call and
// its result each call (its requests carrying the newest 40 messages, as
// compaction keeps them). The rows stay in the low MB and the chunks hold
// about the transcript once; the last call's body reads back whole.
func TestTrace5000Calls(t *testing.T) {
	if testing.Short() {
		t.Skip("5,000 calls")
	}
	t.Parallel()
	path := filepath.Join(t.TempDir(), "agent.db")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.sql.Close() })
	run, _ := db.createRun("long", "{}", 0)
	rng := rand.New(rand.NewSource(2))
	base := bigReq(rng, 1, 0) // the system prompt and the tools
	sysMsg, tools := base.Msgs[0], base.Tools
	var transcript []wireMsg
	unique := 0
	store := traceStoreOf(db)
	const calls, window = 5000, 40
	var last []byte
	start := time.Now()
	for n := 1; n <= calls; n++ {
		c := toolCall{ID: fmt.Sprintf("call_%d", n), Type: "function"}
		c.Function.Name, c.Function.Arguments = "bash", fmt.Sprintf(`{"command":"make test %d"}`, n)
		a := wireMsg{Role: "assistant", Content: words(rng, 150), ToolCalls: []toolCall{c}, trace: msgTraceOf(&Message{ID: int64(2 * n), Role: "assistant"}, false)}
		res := wireMsg{Role: "tool", ToolCallID: c.ID, Content: words(rng, 1200), trace: msgTraceOf(&Message{ID: int64(2*n + 1), Role: "tool"}, false)}
		transcript = append(transcript, a, res)
		unique += len(jsonInner(asString(a.Content))) + len(jsonInner(asString(res.Content))) + 120
		from := max(0, len(transcript)-window)
		msgs := append([]wireMsg{sysMsg}, transcript[from:]...)
		msgs = withReminder(msgs, reminderText("A long task", &Ask{Seq: n / 50, Text: "keep going"}, true, false))
		req := LLMRequest{Run: run, Purpose: "turn", Model: "m", Stream: true, Msgs: msgs, Tools: tools, ToolSrc: base.ToolSrc,
			Trace: &traceReq{store: store, run: run, purpose: "turn"}}
		tb, err := chatCodec{}.build(req)
		if err != nil {
			t.Fatal(err)
		}
		call := req.Trace.begin(tb, "chat", "/v1/chat/completions", req)
		i := call.attemptStart()
		call.attemptEnd(i, 200, nil, "")
		call.end(LLMReply{Msg: wireMsg{Role: "assistant", Content: "next"}, Usage: usageBlock{PromptTokens: len(tb.b) / 4, CompletionTokens: 40}}, nil)
		last = tb.b
		if n%100 == 0 {
			store.flush(time.Minute)
		}
	}
	store.flush(time.Minute)
	elapsed := time.Since(start)
	var rowBytes, chunkBytes, chunks, reqs int64
	_ = db.q.QueryRow(`SELECT count(*), SUM(length(recipe)+length(params)+length(groups)+length(usage)+length(resp)+length(attempts)+
		length(key)+length(body_sha256)+length(model)+length(wire)+length(path)+length(purpose)+length(status)+12*8) FROM trace_req`).Scan(&reqs, &rowBytes)
	_ = db.q.QueryRow(`SELECT count(*), SUM(length(bytes)) FROM trace_chunk`).Scan(&chunks, &chunkBytes)
	var rRecipe, rParams, rGroups, rUsage, rResp, rAtt int64
	_ = db.q.QueryRow(`SELECT SUM(length(recipe)), SUM(length(params)), SUM(length(groups)), SUM(length(usage)), SUM(length(resp)), SUM(length(attempts)) FROM trace_req`).
		Scan(&rRecipe, &rParams, &rGroups, &rUsage, &rResp, &rAtt)
	t.Logf("per call: recipe %d B, params %d, groups %d, usage %d, resp %d, attempts %d", rRecipe/calls, rParams/calls, rGroups/calls, rUsage/calls, rResp/calls, rAtt/calls)
	fi, _ := os.Stat(path)
	sysTools := int64(len(jsonInner(asString(sysMsg.Content))))
	for _, tl := range tools {
		sysTools += 400
		_ = tl
	}
	t.Logf("%d calls in %v: %d request rows, %.2f MB; %d chunks, %.2f MB (the transcript: %.2f MB as sent); the file %.2f MB",
		reqs, elapsed, reqs, float64(rowBytes)/1e6, chunks, float64(chunkBytes)/1e6, float64(unique)/1e6, float64(fi.Size())/1e6)
	if reqs != calls {
		t.Fatalf("%d calls recorded", reqs)
	}
	if rowBytes > 3<<20 {
		t.Fatalf("the request rows take %d bytes for %d calls: past the low MB", rowBytes, calls)
	}
	if chunkBytes > int64(unique)+4*sysTools+int64(calls)*64 {
		t.Fatalf("the chunks take %d bytes; the transcript is %d once", chunkBytes, unique)
	}
	// the opener's first read, and the index of every call: cheap (no
	// recipe, no message text read for head)
	src := &traceSource{db: db, root: run, engine: "agtt"}
	for _, read := range []string{"head", "calls"} {
		t0 := time.Now()
		out, terr := src.Read(context.Background(), read, nil)
		took := time.Since(t0)
		if terr != nil {
			t.Fatalf("%s: %v", read, terr)
		}
		t.Logf("%s of 5,000 calls: %v, %d bytes", read, took, len(out))
		if raceOn { // -race runs the reads several times slower: the bytes still hold, the time asserts nothing
			took = 0
		}
		if took > 500*time.Millisecond || read == "calls" && len(out) > 300_000 {
			t.Fatalf("%s of 5,000 calls took %v and %d bytes (the index budget: 300,000 bytes, served in 200 ms)", read, took, len(out))
		}
	}
	r, err := db.traceCallRow(run, calls)
	if err != nil {
		t.Fatal(err)
	}
	got, err := db.traceBodyOf(r)
	if err != nil || !bytes.Equal(got, last) {
		t.Fatalf("the last call's body reads back differently (%v)", err)
	}
}

// Past its cap a trajectory's oldest calls lose their unique chunks and say
// so (evicted: reconstructed); the newest calls stay exact.
func TestTraceCap(t *testing.T) {
	db, run := traceRig(t)
	old := traceCapBytes
	traceCapBytes = 64 << 10
	t.Cleanup(func() { traceCapBytes = old })
	rng := rand.New(rand.NewSource(3))
	store := traceStoreOf(db)
	var bodies [][]byte
	for n := 1; n <= 30; n++ {
		req := LLMRequest{Run: run, Purpose: "turn", Model: "m", Msgs: []wireMsg{{Role: "system", Content: "s"},
			{Role: "user", Content: words(rng, 8000)}}, Trace: &traceReq{store: store, run: run, purpose: "turn"}}
		tb, _ := chatCodec{}.build(req)
		c := req.Trace.begin(tb, "chat", "/x", req)
		c.end(LLMReply{}, nil)
		bodies = append(bodies, tb.b)
		store.flush(time.Minute)
	}
	rows := allTraceRows(t, db)
	if !rows[0].evicted || rows[len(rows)-1].evicted {
		t.Fatalf("the oldest call evicted %v, the newest %v", rows[0].evicted, rows[len(rows)-1].evicted)
	}
	if _, err := db.traceBodyOf(rows[0]); err != errTraceGone {
		t.Fatalf("an evicted call's body: %v", err)
	}
	if got, err := db.traceBodyOf(rows[len(rows)-1]); err != nil || !bytes.Equal(got, bodies[len(bodies)-1]) {
		t.Fatalf("the newest call's body: %v", err)
	}
	var stored int64
	_ = db.q.QueryRow(`SELECT SUM(length(bytes)) FROM trace_chunk`).Scan(&stored)
	if stored > traceCapBytes {
		t.Fatalf("%d bytes stored past the cap %d", stored, traceCapBytes)
	}
}
