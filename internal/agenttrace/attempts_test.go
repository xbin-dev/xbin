package agenttrace

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// covers D354 — each held try is an attempt of the same call: an upstream
// that answers 429 (stating a wait, and echoing the workspace's key in its
// body) and then the answer gives one call with two attempts — the first
// with its status, the wait asked and the refusal's words with the key cut
// out — held, and flagged so in the index.
func TestCaptureHeldAttempts(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	var n atomic.Int32
	r.up.fail = func(w http.ResponseWriter, path string, body []byte) bool {
		if n.Add(1) > 1 {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down, key ` + upstreamSecret + `"}}`))
		return true
	}
	if code, ans := r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "H")); code != 200 {
		t.Fatalf("%d %s", code, ans)
	}
	r.store.Flush(5e9)
	c := r.read(sessA, "call", map[string]any{"n": 1})
	at := c["attempts"].([]any)
	if len(at) != 2 || c["held"].(float64) < 900 {
		t.Fatalf("attempts %v, held %v", at, c["held"])
	}
	a0, a1 := at[0].(map[string]any), at[1].(map[string]any)
	if a0["status"].(float64) != 429 || a0["retryAfter"].(float64) != 1000 || a1["status"].(float64) != 200 || a1["heldMs"].(float64) < 900 {
		t.Errorf("attempts: %v / %v", a0, a1)
	}
	if e := a0["error"].(string); strings.Contains(e, upstreamSecret) || !strings.Contains(e, "[key]") {
		t.Errorf("the refusal kept the upstream's key: %q", e)
	}
	page := r.read(sessA, "calls", map[string]any{"fields": []string{"flags", "attempts", "held"}})
	cols := page["cols"].(map[string]any)
	if fl := int(cols["flags"].([]any)[0].(float64)); fl&flagHeld == 0 || fl&flagAttempts == 0 || cols["attempts"].([]any)[0].(float64) != 2 {
		t.Errorf("the index: %v", cols)
	}
}

// covers D354 — a sub-agent session's capture is its own, and its parent's
// trajectory lists it (Head.sessions) with a spawn step.
func TestCaptureSubAgentListed(t *testing.T) {
	r := newRig(t)
	pk := r.session(sessA, "kim", true)
	r.call(pk, "/v1/chat/completions", chatReq("main/gpt-5", "PARENT"))
	if err := r.store.Open(Session{ID: sessB, Path: filepath.Join(r.root, "kim", "apps_code", sessB+Ext), User: "kim", Provider: "codex", Name: "Codex",
		Tile: "apps/code", Parent: sessA, ToolCall: "call_1", Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ck, _, _, _ := r.svc.MintKey(llmKeyFor(sessB), time.Hour)
	r.call(ck, "/v1/chat/completions", chatReq("main/gpt-5", "CHILD"))
	r.store.Flush(5e9)
	h := r.read(sessA, "head", nil)
	ss := h["sessions"].([]any)
	if len(ss) != 1 || ss[0].(map[string]any)["id"] != sessB || ss[0].(map[string]any)["status"] != "running" || ss[0].(map[string]any)["toolCallId"] != "call_1" {
		t.Fatalf("sessions: %v", ss)
	}
	spawned := false
	for _, s := range r.read(sessA, "steps", nil)["items"].([]any) {
		m := s.(map[string]any)
		spawned = spawned || (m["kind"] == "spawn" && m["ref"] == "session:"+sessB)
		if m["kind"] == "tool" && m["id"] == "call_1" && m["spawned"] != "session:"+sessB {
			t.Errorf("the tool call that started it: %v", m)
		}
	}
	if !spawned {
		t.Error("no spawn step")
	}
	for id, w := range map[string]string{sessA: "CHILD", sessB: "PARENT"} {
		if r.read(id, "search", map[string]any{"q": w})["total"].(float64) != 0 {
			t.Errorf("%s holds the other's %s", id, w)
		}
	}
}

// covers D354 — the connector flavour of the contract: the same fields as
// golden.json's connector variant, read for read, and the values it fixes
// for every connector trajectory.
func TestConnectorFlavourMatchesGolden(t *testing.T) {
	g := golden(t)
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "G"))
	r.store.Flush(5e9)
	keys := func(raw json.RawMessage) []string {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		out := []string{}
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	mine := func(v any) []string { b, _ := json.Marshal(v); return keys(b) }
	head := r.read(sessA, "head", nil)
	if !slices.Equal(mine(head), keys(g.Connector["head"])) {
		t.Errorf("head fields: %v, golden %v", mine(head), keys(g.Connector["head"]))
	}
	var gcall map[string]json.RawMessage
	_ = json.Unmarshal(g.Connector["call"], &gcall)
	for _, gc := range gcall {
		call := r.read(sessA, "call", map[string]any{"n": 1})
		if !slices.Equal(mine(call), keys(gc)) {
			t.Errorf("call fields: %v, golden %v", mine(call), keys(gc))
		}
		var gm map[string]json.RawMessage
		_ = json.Unmarshal(gc, &gm)
		for _, k := range []string{"request", "upstream", "response"} {
			if !slices.Equal(mine(call[k]), keys(gm[k])) {
				t.Errorf("call.%s fields: %v, golden %v", k, mine(call[k]), keys(gm[k]))
			}
		}
	}
	for k, want := range map[string]any{"source": "connector", "kind": "session"} {
		if head[k] != want {
			t.Errorf("head.%s %v", k, head[k])
		}
	}
	if len(head["runs"].([]any)) != 0 {
		t.Error("a connector trajectory lists runs")
	}
}
