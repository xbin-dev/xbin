package main

// tile_trace_test.go — xbin Agent's trace end to end (D354): the real
// tileServe over pipes, xbind's own ACP client (sdk/acp, its Trace), the
// scripted model recording every body it receives. A multi-turn session
// with tool calls and a compaction: every call's recipe read back over
// ACP is, byte for byte and by SHA-256, the body the model received; every
// answer has its shape and stays under the 1 MiB frame bound. Then the
// session ends and trace mode — the program started read-only on the
// same home — answers the same reads.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// traceOver reads one trace read over ACP (fails on a refusal) and holds
// it to its shape and the frame bound.
func traceOver(t *testing.T, read func(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, error), name string, req any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(req)
	out, err := read(context.Background(), name, b)
	if err != nil {
		t.Fatalf("%s %s: %v", name, b, err)
	}
	if len(out) > traceLimits.Answer {
		t.Fatalf("%s: %d bytes, past the 1 MiB frame bound", name, len(out))
	}
	return mustShape(t, name, out)
}

func TestTileTraceEndToEnd(t *testing.T) {
	tileTest(t)
	tileExtraTools = append(tileExtraTools, tileExtraTool{
		spec: toolSpec{Type: "function", Function: funcDef{Name: "dump", Description: "test", Parameters: obj(nil, map[string]any{})}},
		run: func(context.Context, map[string]any) (string, error) {
			return strings.Repeat("log line of a build é <x>\n", 400), nil
		}})
	n := 0
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if strings.Contains(r.lastUser(), "dump") && n < 8 {
			n++
			return tileReply{Think: "Dumping.", Calls: []tileFakeCall{fcall("c"+itoa(int64(n)), "dump", map[string]any{"summary": "Dump"})}}
		}
		return tileReply{Text: "done " + itoa(int64(n))}
	})
	env := tileTestEnv(t, f)
	env.LLMModels = []acp.ConnectorModel{{ID: "small", Context: 16000}}
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	if v := h.c.TraceV(); v != 1 {
		t.Fatalf("initialize's _meta.trace.v: %d", v)
	}
	for _, p := range []string{"hello", "now dump a lot", "and summarise"} {
		if stop, _, _ := h.prompt(p); stop != "end_turn" {
			t.Fatalf("%s: stop %q", p, stop)
		}
	}
	sid, _ := h.c.Session()
	// every body the model received, by its hash
	received := map[string][]byte{}
	for _, r := range f.calls("") {
		s := sha256.Sum256(r.raw)
		received[hex.EncodeToString(s[:])] = r.raw
	}
	if len(f.calls("compact")) == 0 {
		t.Fatal("no compaction: the session should have compacted with a 16000-token window")
	}
	live := func(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, error) {
		return h.c.Trace(ctx, read, req)
	}
	checkTrace(t, live, received, true)
	// a message of the Agent tab is msg:<the messageId its chunks carried>: the
	// trace names each answer by the same id, so "Inspect request" finds its call
	said := map[string]bool{}
	for _, e := range h.events() {
		var d struct {
			Role, MessageID string
		}
		if e.Type == acp.EvMessageDelta && json.Unmarshal(e.Data, &d) == nil && d.MessageID != "" {
			said[d.MessageID] = true
		}
	}
	answered := 0
	for n := 1; n <= len(received); n++ {
		c := traceOver(t, live, "call", map[string]any{"n": n})
		resp := c["response"].(map[string]any)
		if msg, _ := resp["msg"].(string); msg != "" && resp["part"] != nil { // an answer with text (one of calls alone is its tool cards)
			answered++
			if !said[msg] {
				t.Fatalf("call %d's answer %q is no messageId the session's chunks carried (%v)", n, msg, said)
			}
		}
	}
	if answered == 0 || len(said) == 0 {
		t.Fatalf("%d answers named, %d messageIds sent", answered, len(said))
	}

	// the session ends; trace mode reads it from its home, read-only
	h.close()
	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	old := traceIdle
	traceIdle = 2 * time.Second
	t.Cleanup(func() { traceIdle = old; traceModeOn.Store(false) })
	done := make(chan int, 1)
	go func() {
		done <- traceServe(context.Background(), ar, aw, tileEnv{Home: env.Home, StateDir: env.StateDir})
		_ = aw.Close()
	}()
	conn := acp.NewConn(cr, cw)
	go func() { _ = conn.Serve() }()
	var init map[string]any
	if err := conn.CallCtx(context.Background(), acp.MInitialize, map[string]any{"protocolVersion": acp.ProtocolVersion}, &init); err != nil {
		t.Fatal(err)
	}
	if acp.TraceVersion(init["_meta"].(map[string]any)) != 1 {
		t.Fatalf("trace mode's initialize: %v", init)
	}
	ended := func(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, error) {
		return acp.CallTrace(ctx, conn, sid, read, req)
	}
	checkTrace(t, ended, received, false)
	// another session: gone; not a session id: bad request; any other method: not found
	_, err = acp.CallTrace(context.Background(), conn, "xa-"+strings.Repeat("0", 24), "head", nil)
	var ae *acp.Error
	if !errors.As(err, &ae) || ae.Code != -32000 || !strings.Contains(string(ae.Data), `"code":"gone"`) {
		t.Fatalf("a session no longer kept: %v", err)
	}
	_, err = acp.CallTrace(context.Background(), conn, "../etc", "head", nil)
	if !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams || !strings.Contains(string(ae.Data), `"code":"bad_request"`) {
		t.Fatalf("not a session id: %v", err)
	}
	if err := conn.CallCtx(context.Background(), acp.MSessionNew, map[string]any{"cwd": "/"}, nil); !errors.As(err, &ae) || ae.Code != acp.CodeMethodNotFound {
		t.Fatalf("trace mode answered session/new: %v", err)
	}
	// it ends on its own when nothing is asked
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("trace mode's exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("trace mode did not end when idle")
	}
	_ = cw.Close()
}

// checkTrace reads a session's whole trace and holds it to what the model
// received.
func checkTrace(t *testing.T, read func(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, error), received map[string][]byte, live bool) {
	t.Helper()
	head := traceOver(t, read, "head", nil)
	tot := head["totals"].(map[string]any)
	if head["truth"] != "exact" || int(tot["calls"].(float64)) != len(received) || tot["compactions"].(float64) < 1 {
		t.Fatalf("head (live %v): truth %v totals %v; the model received %d bodies", live, head["truth"], tot, len(received))
	}
	if head["agent"].(map[string]any)["engine"] != "xbin" || head["caps"].(map[string]any)["watch"] != live {
		t.Fatalf("head (live %v): agent %v caps %v", live, head["agent"], head["caps"])
	}
	traceOver(t, read, "calls", map[string]any{"fields": []string{"run", "purpose", "at", "ms", "in", "flags", "bytes", "g.result", "g.stub"}})
	for n := 1; n <= len(received); n++ {
		c := traceOver(t, read, "call", map[string]any{"n": n})
		req := c["request"].(map[string]any)
		sent, ok := received[req["bodySha256"].(string)]
		if !ok {
			t.Fatalf("call %d (%v): its body's SHA-256 is no body the model received", n, c["purpose"])
		}
		var got []byte
		for off := 0; ; {
			b := traceOver(t, read, "body", map[string]any{"n": n, "offset": off})
			got = append(got, b["text"].(string)...)
			if off = int(b["end"].(float64)); off >= int(b["total"].(float64)) {
				break
			}
		}
		if sum := sha256.Sum256(got); hex.EncodeToString(sum[:]) != req["bodySha256"] || string(got) != string(sent) {
			t.Fatalf("call %d: the recipe's bytes are not the body the model received", n)
		}
	}
	steps := traceOver(t, read, "steps", map[string]any{"kinds": []string{"compaction"}})
	if len(steps["items"].([]any)) == 0 {
		t.Fatal("no compaction step")
	}
	cmp := steps["items"].([]any)[0].(map[string]any)
	if len(cmp["masked"].([]any))+len(cmp["folded"].([]any)) == 0 {
		t.Fatalf("a compaction that masked and folded nothing: %v", cmp)
	}
	hits := traceOver(t, read, "search", map[string]any{"q": "LOG LINE OF A BUILD É"})
	if len(hits["hits"].([]any)) == 0 {
		t.Fatalf("search found nothing: %v", hits)
	}
	if _, err := read(context.Background(), "findings", nil); err == nil || !strings.Contains(fmt.Sprint(err), "unsupported") && !strings.Contains(errData(err), "unsupported") {
		t.Fatalf("findings: %v", err)
	}
}

func errData(err error) string {
	var ae *acp.Error
	if errors.As(err, &ae) {
		return string(ae.Data)
	}
	return ""
}
