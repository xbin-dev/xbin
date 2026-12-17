package acptest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// traceConn plays a client against the scripted agent with o.
func traceConn(t *testing.T, o Options) *acp.Conn {
	t.Helper()
	cr, aw := io.Pipe() // agent → client
	ar, cw := io.Pipe() // client → agent
	done := make(chan struct{})
	go func() { _ = Serve(ar, aw, o); _ = aw.Close(); close(done) }()
	c := acp.NewConn(cr, cw)
	go func() { _ = c.Serve() }()
	t.Cleanup(func() {
		_ = cw.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the agent didn't end")
		}
	})
	return c
}

const goldenTrace = "../testdata/trace/golden.json"

// covers D354 — the scripted agent serves the trace extension: advertised
// at initialize, its session's reads answered from the golden trajectory,
// another session's not_found, a bad request -32602 with its TraceError.
func TestScriptedTrace(t *testing.T) {
	home := t.TempDir()
	c := traceConn(t, Options{Trace: goldenTrace, Getenv: func(k string) string { return map[string]string{"HOME": home}[k] }})
	ctx := context.Background()
	var init struct {
		Meta map[string]any `json:"_meta"`
	}
	if err := c.CallCtx(ctx, acp.MInitialize, map[string]any{"protocolVersion": 1}, &init); err != nil || acp.TraceVersion(init.Meta) != 1 {
		t.Fatalf("initialize: %v %+v", err, init.Meta)
	}
	head, err := acp.CallTrace(ctx, c, "fake-1", "head", nil)
	if err != nil || !strings.Contains(string(head), `"kind":"run"`) {
		t.Fatalf("head: %v %.200s", err, head)
	}
	call, err := acp.CallTrace(ctx, c, "fake-1", "call", json.RawMessage(`{"n":12}`))
	if err != nil || !strings.Contains(string(call), `"n":12`) {
		t.Fatalf("call 12: %v %.200s", err, call)
	}
	big, err := acp.CallTrace(ctx, c, "fake-1", "body", json.RawMessage(`{"n":1,"limit":1000}`))
	if err != nil || strings.Count(string(big), "x") < 1000 {
		t.Fatalf("body: %v %.100s", err, big)
	}
	for _, tc := range []struct{ sid, read, req, code string }{
		{"other", "head", "", "not_found"},
		{"", "head", "", "bad_request"},
		{"fake-1", "call", `{}`, "bad_request"},
		{"fake-1", "call", `{"n":99999}`, "not_found"},
	} {
		_, err := acp.CallTrace(ctx, c, tc.sid, tc.read, json.RawMessage(tc.req))
		var rpc *acp.Error
		var te struct{ Code string }
		if !errors.As(err, &rpc) || json.Unmarshal(rpc.Data, &te) != nil || te.Code != tc.code ||
			(tc.code == "bad_request") != (rpc.Code == acp.CodeInvalidParams) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	// the analyses xbind hands it (D356, stage B): kept beside the session, read back, an unended one refused
	if acp.TraceAnalysesV(init.Meta) != 1 {
		t.Errorf("initialize says no analyses: %+v", init.Meta)
	}
	if got, err := acp.CallTrace(ctx, c, "fake-1", "analyses", nil); err != nil || !strings.Contains(string(got), `"items":[]`) {
		t.Errorf("analyses, none: %s %v", got, err)
	}
	if _, err := acp.CallTrace(ctx, c, "fake-1", "keep", json.RawMessage(`{"analysis":{"id":"b1","kind":"why","status":"done","answer":{"claims":[]},"budget":{"calls":1}}}`)); err != nil {
		t.Fatalf("keep: %v", err)
	}
	if _, err := acp.CallTrace(ctx, c, "fake-1", "keep", json.RawMessage(`{"analysis":{"id":"b2","kind":"why","status":"running"}}`)); err == nil {
		t.Errorf("a running analysis was kept")
	}
	if got, err := acp.CallTrace(ctx, c, "fake-1", "analyses", nil); err != nil || !strings.Contains(string(got), `"id":"b1"`) || strings.Contains(string(got), "claims") {
		t.Errorf("analyses: %s %v", got, err)
	}
	if got, err := acp.CallTrace(ctx, c, "fake-1", "analysis", json.RawMessage(`{"id":"b1"}`)); err != nil || !strings.Contains(string(got), "claims") || strings.Contains(string(got), "budget") {
		t.Errorf("analysis: %s %v", got, err)
	}
}

// covers D354 — the trace mode of an ended session: no session/new, a
// conversation answered when its database is in the home's state folder,
// gone when not.
func TestScriptedTraceMode(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, ".local", "state", "xbin-agent")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "xa-01.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "XBIN_AGENT_MODE": "trace"}
	c := traceConn(t, Options{Trace: goldenTrace, Getenv: func(k string) string { return env[k] }})
	ctx := context.Background()
	var rpc *acp.Error
	if err := c.CallCtx(ctx, acp.MSessionNew, map[string]any{"cwd": "/"}, nil); !errors.As(err, &rpc) || rpc.Code != acp.CodeMethodNotFound {
		t.Fatalf("session/new in trace mode: %v", err)
	}
	head, err := acp.CallTrace(ctx, c, "xa-01", "head", nil)
	if err != nil || !strings.Contains(string(head), `"title":"trace mode: trace, llm: false"`) {
		t.Fatalf("head: %v %.300s", err, head)
	}
	_, err = acp.CallTrace(ctx, c, "xa-02", "head", nil)
	var te struct{ Code string }
	if !errors.As(err, &rpc) || json.Unmarshal(rpc.Data, &te) != nil || te.Code != "gone" {
		t.Fatalf("a conversation not kept: %v", err)
	}
}
