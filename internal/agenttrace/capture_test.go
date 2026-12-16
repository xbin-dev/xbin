package agenttrace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sessIDs: session ids as xbind makes them (hex).
const (
	sessA = "0123456789abcdef"
	sessB = "fedcba9876543210"
)

// covers D354 — the connector keeps, for a captured session, the client's
// bytes and every body it sent on, each a recipe whose bytes ARE the body:
// both wires, a chat stream, a plain chat call, a Responses call
// translated with a namespace of tools, and a Responses call whose probe
// of the upstream's own API came back "no such route" and went again as
// chat (two calls, the second retrying the first).
func TestCaptureExactClientAndUpstream(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	r.up.fail = func(w http.ResponseWriter, path string, body []byte) bool {
		if strings.HasSuffix(path, "/responses") { // "main" has no Responses API: the probe meets its 404
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"message":"Not Found"}}`))
			return true
		}
		return false
	}
	sent := [][]byte{
		chatReq("main/gpt-5", "M1"),
		respReq("chatonly/gpt-5", "M2"),
		respReq("main/gpt-5", "M3"),
		[]byte(`{"messages":[{"role":"user","content":"plain <M4>"}],"model":"main/gpt-5"}`),
	}
	for i, b := range sent {
		path := "/v1/chat/completions"
		if bytes.Contains(b, []byte(`"input"`)) {
			path = "/v1/responses"
		}
		if code, ans := r.call(key, path, b); code != 200 {
			t.Fatalf("call %d: %d %s", i, code, ans)
		}
	}
	r.store.Flush(5e9)
	got := r.up.received()
	// the upstream got: chat (M1), chat translated (M2), the probe to /responses then chat (M3), chat (M4)
	if len(got) != 5 || !strings.HasSuffix(got[2].path, "/responses") {
		t.Fatalf("the upstream received %d bodies: %v", len(got), got)
	}
	head := r.read(sessA, "head", nil)
	if head["source"] != "connector" || head["kind"] != "session" || head["truth"] != "exact" || head["id"] != sessA {
		t.Fatalf("head: %v", head)
	}
	if tot := head["totals"].(map[string]any); tot["calls"].(float64) != 5 {
		t.Fatalf("totals: %v", tot)
	}
	// n: in the order calls began; the probe is call 3, its translation call 4 retrying it
	clientOf := map[int][]byte{1: sent[0], 2: sent[1], 3: sent[2], 4: sent[2], 5: sent[3]}
	for n := 1; n <= 5; n++ {
		call := r.read(sessA, "call", map[string]any{"n": n})
		for _, k := range []string{"purpose", "via", "step"} {
			if want := map[string]string{"purpose": "harness", "via": "connector", "step": ""}[k]; call[k] != want {
				t.Errorf("call %d: %s %v", n, k, call[k])
			}
		}
		if call["run"] != sessA || call["response"].(map[string]any)["msg"] != "" {
			t.Errorf("call %d: run %v, response %v", n, call["run"], call["response"])
		}
		body, sha := r.bodyOf(sessA, n, "client", 37) // small ranges: every boundary is crossed
		if !bytes.Equal(body, clientOf[n]) {
			t.Errorf("call %d: the client body read back differs:\n got %q\nwant %q", n, body, clientOf[n])
		}
		if sum := sha256.Sum256(clientOf[n]); sha != hex.EncodeToString(sum[:]) {
			t.Errorf("call %d: the client body's sha256 is not the bytes'", n)
		}
		req := call["request"].(map[string]any)
		if req["bodySha256"] != sha || int(req["bodyLen"].(float64)) != len(clientOf[n]) || req["truth"] != "exact" {
			t.Errorf("call %d: request %v", n, req)
		}
		up, _ := r.bodyOf(sessA, n, "upstream", 1<<20)
		if !bytes.Equal(up, got[n-1].body) {
			t.Errorf("call %d: the upstream body read back is not what the upstream received:\n got %q\nwant %q", n, up, got[n-1].body)
		}
		for side, want := range map[int][]byte{sideClient: clientOf[n], sideUp: got[n-1].body} {
			if b := r.recipeBytes(sessA, n, side); !bytes.Equal(b, want) {
				t.Errorf("call %d side %d: the recipe's bytes are not the body", n, side)
			}
		}
	}
	c3, c4 := r.read(sessA, "call", map[string]any{"n": 3}), r.read(sessA, "call", map[string]any{"n": 4})
	if c3["status"] != "error" || c4["retryOf"].(float64) != 3 || c4["status"] != "ok" {
		t.Errorf("the probe and its translation: %v / %v, retryOf %v", c3["status"], c4["status"], c4["retryOf"])
	}
	c1 := r.read(sessA, "call", map[string]any{"n": 1})
	u := c1["usage"].(map[string]any)
	if u["in"].(float64) != 100 || u["cached"].(float64) != 64 || u["reasoning"].(float64) != 5 || c1["served"] != "main/gpt-5" {
		t.Errorf("call 1: usage %v served %v", u, c1["served"])
	}
	resp := c1["response"].(map[string]any)
	if resp["finish"] != "tool_calls" || resp["responseId"] != "chatcmpl-s" || resp["reasoning"] == nil || resp["part"] == nil ||
		len(resp["toolCalls"].([]any)) != 1 || resp["toolCalls"].([]any)[0] != "call_1" {
		t.Errorf("call 1: response %v", resp)
	}
	// every part the calls hold reads, and kinds are inferred
	kinds := map[string]bool{}
	var hashes []string
	for n := 1; n <= 5; n++ {
		for _, e := range r.read(sessA, "call", map[string]any{"n": n})["request"].(map[string]any)["recipe"].([]any) {
			if h, ok := e.(map[string]any)["h"].(string); ok {
				hashes = append(hashes, h)
				kinds[e.(map[string]any)["kind"].(string)] = true
			}
		}
	}
	for _, k := range []string{"harness.system", "msg.user", "msg.calls", "msg.tool", "harness.tools"} {
		if !kinds[k] {
			t.Errorf("no part of kind %s among %v", k, kinds)
		}
	}
	for i := 0; i < len(hashes); i += 64 {
		ps := r.read(sessA, "parts", map[string]any{"hashes": hashes[i:min(i+64, len(hashes))]})
		if len(ps["missing"].([]any)) > 0 {
			t.Errorf("parts missing: %v", ps["missing"])
		}
	}
	// the instructions are a "str" part: its text is the string, unescaped
	hit := r.read(sessA, "search", map[string]any{"q": "line <TWO>"})
	if hit["total"].(float64) < 1 || hit["hits"].([]any)[0].(map[string]any)["kind"] != "harness.system" {
		t.Errorf("search: %v", hit)
	}
	r.read(sessA, "calls", nil)
	all := []string{}
	for _, c := range callCols {
		all = append(all, c.name)
	}
	r.read(sessA, "calls", map[string]any{"fields": all, "from": 2, "limit": 2})
	steps := r.read(sessA, "steps", nil)
	tools := 0
	for _, s := range steps["items"].([]any) {
		if s.(map[string]any)["kind"] == "tool" {
			tools++
		}
	}
	if tools < 2 {
		t.Errorf("steps: %d tool calls: %v", tools, steps["items"])
	}
	for _, read := range []string{"findings", "analyses"} {
		src, _ := r.store.Source(sessA)
		if _, e := src.Read(t.Context(), read, nil); e == nil || e.Code != "unsupported" {
			t.Errorf("%s: %v", read, e)
		}
	}
}

// recipeBytes is call n's recipe of side, its entries' bytes concatenated
// as the store holds them.
func (r *rig) recipeBytes(id string, n, side int) []byte {
	r.t.Helper()
	c := r.store.at(id)
	c.mu.RLock()
	defer c.mu.RUnlock()
	ents, err := c.recipe(n, side)
	if err != nil {
		r.t.Fatalf("recipe %d/%d: %v", n, side, err)
	}
	s, err := newSealer(r.vault, c.hdr.User, c.hdr.Stamp, c.hdr.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	defer s.close()
	var out []byte
	for _, e := range ents {
		if e.ord < 0 {
			out = append(out, e.lit...)
			continue
		}
		b, err := c.chunkBytes(s, c.chunks[e.ord])
		if err != nil {
			r.t.Fatal(err)
		}
		out = append(out, b...)
	}
	return out
}

// covers D354 — capture never alters a call: what the upstream receives
// and what the client receives are byte for byte the same with no sink,
// with a sink that keeps nothing of the session, and with the session
// captured.
func TestCaptureByteIdentity(t *testing.T) {
	up := newFakeUp(t)
	run := func(mode string) ([]recv, [][]byte) {
		r := newRigOn(t, up)
		switch mode {
		case "no sink":
			r.svc.SetCapture(nil)
		}
		key := r.session(sessA, "kim", mode == "captured")
		var answers [][]byte
		for _, b := range [][]byte{chatReq("main/gpt-5", "X"), respReq("chatonly/gpt-5", "X"), respReq("main/gpt-5", "X"),
			[]byte(`{"messages":[{"role":"user","content":"plain"}],"model":"main/gpt-5"}`)} {
			path := "/v1/chat/completions"
			if bytes.Contains(b, []byte(`"input"`)) {
				path = "/v1/responses"
			}
			code, ans := r.call(key, path, b)
			answers = append(answers, append([]byte{byte(code >> 8), byte(code)}, ans...))
		}
		r.store.Flush(5e9)
		if mode == "captured" {
			if h := r.read(sessA, "head", nil); h["totals"].(map[string]any)["calls"].(float64) != 4 {
				t.Fatalf("captured: %v", h["totals"])
			}
		} else if _, ok := r.store.Source(sessA); ok {
			t.Fatalf("%s: something was kept", mode)
		}
		return r.up.take(), answers
	}
	up0, ans0 := run("no sink")
	for _, mode := range []string{"not captured", "captured"} {
		up, ans := run(mode)
		if len(up) != len(up0) {
			t.Fatalf("%s: the upstream received %d bodies, %d without capture", mode, len(up), len(up0))
		}
		for i := range up {
			if up[i].path != up0[i].path || !bytes.Equal(up[i].body, up0[i].body) {
				t.Errorf("%s: body %d the upstream received differs %s", mode, i, firstDiff(up[i].body, up0[i].body))
			}
		}
		for i := range ans {
			if !bytes.Equal(ans[i], ans0[i]) {
				t.Errorf("%s: answer %d the client received differs %s", mode, i, firstDiff(ans[i], ans0[i]))
			}
		}
	}
}

// covers D354 — nothing of a request or an answer is on disk in the clear,
// at any moment: every file under the store's root is searched for the
// requests' words, the answers', the tool names, the upstream's key; the
// header (who, when) is the only clear text.
func TestCaptureNoPlaintextAtRest(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	marker := "SECRET-MARKER-7f3a"
	for _, b := range [][]byte{chatReq("main/gpt-5", marker), respReq("chatonly/gpt-5", marker)} {
		path := "/v1/chat/completions"
		if bytes.Contains(b, []byte(`"input"`)) {
			path = "/v1/responses"
		}
		r.call(key, path, b)
	}
	r.store.Flush(5e9)
	words := []string{marker, "Fix the", "upload", "exec_command", "read_file", "shell", "Hello there", "thinking about", "ls -la",
		"You are Codex", upstreamSecret, "gpt-5", "temperature", "messages"}
	files := 0
	_ = filepath.Walk(r.root, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			if fi != nil && fi.IsDir() && fi.Mode().Perm() != 0o700 {
				t.Errorf("%s: mode %v, not 0700", p, fi.Mode().Perm())
			}
			return nil
		}
		files++
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, not 0600", p, fi.Mode().Perm())
		}
		if !strings.HasSuffix(p, Ext) {
			t.Errorf("a file that is not a capture: %s", p)
		}
		b, _ := os.ReadFile(p)
		for _, w := range words {
			if bytes.Contains(b, []byte(w)) {
				t.Errorf("%s holds %q in the clear", p, w)
			}
		}
		h, err := readHeader(p)
		if err != nil || h.ID != sessA || h.User != "kim" {
			t.Errorf("header: %+v %v", h, err)
		}
		return nil
	})
	if files != 1 {
		t.Fatalf("%d files under the store's root", files)
	}
	if bytes.Contains(r.logs.Bytes(), []byte(marker)) || bytes.Contains(r.logs.Bytes(), []byte(upstreamSecret)) {
		t.Error("the log holds a request's words or the upstream's key")
	}
}

// covers D354 — attribution: two sessions of one harness on one tile, for
// one person, calling at once, never mix: each one's capture holds its own
// requests and nothing of the other's; a key minted for no session (a
// component's) and a session key whose session is not captured keep
// nothing.
func TestCaptureAttribution(t *testing.T) {
	r := newRig(t)
	ka, kb := r.session(sessA, "kim", true), r.session(sessB, "kim", true)
	kc := r.session("00000000aaaaaaaa", "kim", false)
	comp, _, _, err := r.svc.MintKey(llmKeyNoSession(), 3600e9)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	for i := range 6 {
		go func() {
			defer func() { done <- struct{}{} }()
			switch i % 4 {
			case 0:
				r.call(ka, "/v1/chat/completions", chatReq("main/gpt-5", "ALPHA"))
			case 1:
				r.call(kb, "/v1/chat/completions", chatReq("main/gpt-5", "BRAVO"))
			case 2:
				r.call(kc, "/v1/chat/completions", chatReq("main/gpt-5", "CHARLIE"))
			default:
				r.call(comp, "/v1/chat/completions", chatReq("main/gpt-5", "DELTA"))
			}
		}()
	}
	for range 6 {
		<-done
	}
	r.store.Flush(5e9)
	for id, mine := range map[string]string{sessA: "ALPHA", sessB: "BRAVO"} {
		h := r.read(id, "head", nil)
		if n := h["totals"].(map[string]any)["calls"].(float64); n != 2 {
			t.Errorf("%s: %v calls", id, n)
		}
		for _, w := range []string{"ALPHA", "BRAVO", "CHARLIE", "DELTA"} {
			got := r.read(id, "search", map[string]any{"q": w})["total"].(float64) > 0
			if got != (w == mine) {
				t.Errorf("session %s: %q found %v", id, w, got)
			}
		}
	}
	if _, ok := r.store.Source("00000000aaaaaaaa"); ok {
		t.Error("a session that is not captured has a capture")
	}
}
