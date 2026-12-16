package agenttrace

// rig_test.go — a real connector (internal/llm, behind its LLM-only
// handler, configured by a host file) in front of a fake upstream that
// records every body it receives, with a Store as its capture sink.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/hkdf"

	"github.com/xbin-dev/xbin/internal/llm"
)

// upstreamSecret is the upstream's key: it must appear in no capture.
const upstreamSecret = "sk-UPSTREAM-KEY-must-never-be-kept-0123456789"

// testVault derives keys as the barrier does (HKDF over a data key), and
// can be sealed.
type testVault struct {
	mu     sync.Mutex
	dek    []byte
	sealed bool
	none   bool
}

func newTestVault() *testVault {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return &testVault{dek: k}
}

func (v *testVault) Initialized() bool { v.mu.Lock(); defer v.mu.Unlock(); return !v.none }
func (v *testVault) Sealed() bool      { v.mu.Lock(); defer v.mu.Unlock(); return v.sealed || v.none }
func (v *testVault) seal(on bool)      { v.mu.Lock(); v.sealed = on; v.mu.Unlock() }
func (v *testVault) DeriveKey(label string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.sealed || v.none {
		return nil, errSealed
	}
	r := hkdf.New(sha256.New, v.dek, nil, []byte("xbin/"+label))
	k := make([]byte, 32)
	_, err := io.ReadFull(r, k)
	return k, err
}

// recv is one body the fake upstream received.
type recv struct {
	path string
	body []byte
}

type fakeUp struct {
	*httptest.Server
	mu    sync.Mutex
	got   []recv
	fail  func(w http.ResponseWriter, path string, body []byte) bool
	count int
}

func newFakeUp(t *testing.T) *fakeUp {
	f := &fakeUp{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.got = append(f.got, recv{r.URL.Path, body})
		f.count++
		fail := f.fail
		f.mu.Unlock()
		if fail != nil && fail(w, r.URL.Path, body) {
			return
		}
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &req)
		if strings.HasSuffix(r.URL.Path, "/responses") {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			for _, ev := range []string{
				`{"type":"response.created","response":{"id":"resp_up1","model":"gpt-5","status":"in_progress","output":[]}}`,
				`{"type":"response.output_text.delta","delta":"Done <ok>"}`,
				`{"type":"response.completed","response":{"id":"resp_up1","model":"gpt-5","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Done <ok>"}]},{"type":"function_call","call_id":"fc_9","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"}],"usage":{"input_tokens":300,"output_tokens":12,"input_tokens_details":{"cached_tokens":256},"output_tokens_details":{"reasoning_tokens":3}}}}`,
			} {
				fmt.Fprintf(w, "event: x\ndata: %s\n\n", ev)
			}
			return
		}
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"id":"chatcmpl-p","created":1700000000,"model":"gpt-5","choices":[{"index":0,"message":{"role":"assistant","content":"plain & simple"},"finish_reason":"stop"}],"usage":{"prompt_tokens":40,"completion_tokens":4}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fl, _ := w.(http.Flusher)
		for _, ev := range []string{
			`{"id":"chatcmpl-s","created":1700000000,"model":"gpt-5","choices":[{"index":0,"delta":{"reasoning_content":"thinking about <it>"}}]}`,
			`{"id":"chatcmpl-s","created":1700000000,"model":"gpt-5","choices":[{"index":0,"delta":{"content":"Hello "}}]}`,
			`{"id":"chatcmpl-s","created":1700000000,"model":"gpt-5","choices":[{"index":0,"delta":{"content":"there"}}]}`,
			`{"id":"chatcmpl-s","created":1700000000,"model":"gpt-5","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"shell","arguments":"{\"cmd\":"}}]}}]}`,
			`{"id":"chatcmpl-s","created":1700000000,"model":"gpt-5","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"ls -la\"}"}}]},"finish_reason":"tool_calls"}]}`,
			`{"id":"chatcmpl-s","created":1700000000,"model":"gpt-5","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":64},"completion_tokens_details":{"reasoning_tokens":5}}}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", ev)
			if fl != nil {
				fl.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeUp) received() []recv {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recv(nil), f.got...)
}

// take is what the upstream received since the last take.
func (f *fakeUp) take() []recv {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.got
	f.got = nil
	return out
}

// firstDiff says where a and b first differ, briefly.
func firstDiff(a, b []byte) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	lo := max(i-40, 0)
	return fmt.Sprintf("at byte %d (lengths %d, %d): %q … vs %q …", i, len(a), len(b), a[lo:min(len(a), i+40)], b[lo:min(len(b), i+40)])
}

// rig is the connector, its upstream and the store.
type rig struct {
	t     *testing.T
	svc   *llm.Service
	h     http.Handler
	up    *fakeUp
	store *Store
	vault *testVault
	root  string
	logs  *bytes.Buffer
}

func newRig(t *testing.T) *rig { return newRigOn(t, newFakeUp(t)) }

// newRigOn is a rig in front of up (rigs that must send the same bytes
// share one: a translated answer's ids name the upstream's address).
func newRigOn(t *testing.T, up *fakeUp) *rig {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "up.key"), []byte(upstreamSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := fmt.Sprintf(`{"people": "everyone", "upstreams": {
		"main": {"baseURL": %q, "keyFile": "up.key", "models": ["gpt-5"]},
		"chatonly": {"baseURL": %q, "keyFile": "up.key", "models": ["gpt-5"], "responsesVia": "chat"}
	}, "defaults": {"model": "main/gpt-5"}}`, up.URL+"/v1", up.URL+"/v1")
	hostFile := filepath.Join(dir, "llm.jsonc")
	if err := os.WriteFile(hostFile, []byte(host), 0o600); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(&lockedWriter{w: logs}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	svc, err := llm.New(llm.Options{Dir: filepath.Join(dir, "llm"), HostFile: hostFile, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	v := newTestVault()
	root := filepath.Join(dir, "data", "agent-trace")
	st := New(Options{Root: root, Vault: v, Log: log})
	svc.SetCapture(st)
	return &rig{t: t, svc: svc, h: svc.KeyOnlyHandler(), up: up, store: st, vault: v, root: root, logs: logs}
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// session opens a captured session of user's on tile and mints its key.
func (r *rig) session(id, user string, capture bool) string {
	r.t.Helper()
	if capture {
		if err := r.store.Open(Session{ID: id, Path: filepath.Join(r.root, user, "apps_code", id+Ext), User: user, Provider: "codex", Name: "Codex", Tile: "apps/code", Created: time.Now()}); err != nil {
			r.t.Fatal(err)
		}
	}
	tok, _, _, err := r.svc.MintKey(llm.KeyGrant{User: user, Component: "apps/code", Label: "agent:codex", Session: id}, time.Hour)
	if err != nil {
		r.t.Fatal(err)
	}
	return tok
}

// call makes one request with key on path and answers what the client got.
func (r *rig) call(key, path string, body []byte) (int, []byte) {
	r.t.Helper()
	req := httptest.NewRequest("POST", path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// read is one read of id's source, its answer decoded and checked against
// the contract.
func (r *rig) read(id, read string, req any) map[string]any {
	r.t.Helper()
	src, ok := r.store.Source(id)
	if !ok {
		r.t.Fatalf("no source for %s", id)
	}
	raw, _ := json.Marshal(req)
	if req == nil {
		raw = nil
	}
	ans, terr := src.Read(r.t.Context(), read, raw)
	if terr != nil {
		r.t.Fatalf("%s %s: %v (%s)", id, read, terr.Message, terr.Code)
	}
	return mustShape(r.t, read, ans)
}

// bodyOf reads call n's whole body of wire through the body read, range by
// range.
func (r *rig) bodyOf(id string, n int, wire string, limit int) ([]byte, string) {
	r.t.Helper()
	var out []byte
	sha := ""
	for off := 0; ; {
		a := r.read(id, "body", map[string]any{"n": n, "wire": wire, "offset": off, "limit": limit})
		out = append(out, []byte(a["text"].(string))...)
		sha = a["sha256"].(string)
		end, total := int(a["end"].(float64)), int(a["total"].(float64))
		if end >= total {
			return out, sha
		}
		if end <= off {
			r.t.Fatalf("body read made no progress at %d", off)
		}
		off = end
	}
}

// Request bodies as coding agents send them: spaces, HTML characters,
// keys in their own order — what the connector re-encodes on the way.
func chatReq(model string, marker string) []byte {
	return []byte(`{"model": "` + model + `", "stream": true,
  "messages": [
    {"role": "system", "content": "You are Codex <cli> & friends. ` + marker + `"},
    {"role": "user", "content": "Fix the <upload> test é & ` + marker + `"},
    {"role": "assistant", "content": null, "tool_calls": [{"id": "call_0", "type": "function", "function": {"name": "read_file", "arguments": "{\"path\":\"a.go\"}"}}]},
    {"role": "tool", "tool_call_id": "call_0", "content": "package a // ` + marker + `"}
  ],
  "tools": [{"type": "function", "function": {"name": "shell", "description": "Run <cmd>", "parameters": {"type": "object"}}},
            {"type": "function", "function": {"name": "read_file", "parameters": {"type": "object"}}}],
  "temperature": 0.2}`)
}

func respReq(model, marker string) []byte {
	return []byte(`{"model":"` + model + `","stream":true,"instructions":"You are Codex. Line one.\nLine <two> ` + marker + `",` +
		`"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Do it ` + marker + `"}]},` +
		`{"type":"function_call","call_id":"fc_1","name":"exec_command","arguments":"{\"cmd\":\"pwd\"}"},` +
		`{"type":"function_call_output","call_id":"fc_1","output":"/work ` + marker + `"}],` +
		`"tools":[{"type":"function","name":"exec_command","parameters":{"type":"object","properties":{"cmd":{"type":"string"}}}},` +
		`{"type":"namespace","name":"mcp__xbin","description":"xbind's own.","tools":[{"type":"function","name":"xbin_docs","parameters":{"type":"object"}}]}],` +
		`"reasoning":{"effort":"medium"},"store":false}`)
}

// llmKeyNoSession is a component's key: it names no session.
func llmKeyNoSession() llm.KeyGrant {
	return llm.KeyGrant{User: "kim", Component: "apps/code", Label: "harness run"}
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// llmKeyFor is a session's key grant.
func llmKeyFor(session string) llm.KeyGrant {
	return llm.KeyGrant{User: "kim", Component: "apps/code", Label: "agent:codex", Session: session}
}
