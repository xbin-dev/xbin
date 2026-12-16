package agenttrace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/llm"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// covers D354 — who may read a capture: its person, signed in as
// themselves, and nobody else — not another person, not an admin (with or
// without a pass anywhere else), not an admin viewing as the person, not a
// tile's frame or backend, not a terminal's or agent session's token, not
// an LLM key, not the person's workspace agent acting for them; the root
// token reads its own sessions' and no person's; a later account under
// the same id reads nothing of the earlier one's.
func TestAdmit(t *testing.T) {
	r := newRig(t)
	stamps := map[string]int64{"kim": 100, "ada": 7}
	r.store.o.Person = func(u string) (int64, bool) { s, ok := stamps[u]; return s, ok }
	key := r.session(sessA, "kim", true)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "A"))
	r.store.Flush(5e9)
	kim := auth.Principal{UserID: "kim", User: &users.User{ID: "kim", Role: "user"}, Via: "session"}
	admin := auth.Principal{UserID: "ada", User: &users.User{ID: "ada", Role: "admin"}, Via: "session"}
	root := auth.Principal{Owner: true, Via: "bearer"}
	path := r.store.at(sessA).path
	cases := []struct {
		name string
		p    auth.Principal
		ok   bool
	}{
		{"the person, in a browser session", kim, true},
		{"the person, on their device", auth.Principal{UserID: "kim", Via: "device"}, true},
		{"the person, in the app", auth.Principal{UserID: "kim", Via: "app"}, true},
		{"another person", auth.Principal{UserID: "bob", Via: "session"}, false},
		{"an admin", admin, false},
		{"the root token", root, false},
		{"an admin viewing as the person", auth.Principal{UserID: "kim", Via: "session", Impersonator: "ada"}, false},
		{"the root token viewing as the person", auth.Principal{UserID: "kim", Via: "session", Impersonator: "owner"}, false},
		{"a tile's frame driven by the person", auth.Principal{UserID: "kim", Component: "apps/code", Via: "frame"}, false},
		{"a tile's backend", auth.Principal{Component: "apps/code", Via: "instance"}, false},
		{"a tile's backend in the person's partition", auth.Principal{Component: "apps/code", Via: "instance", Partition: util.Partition("user:kim")}, false},
		{"a terminal's or agent session's token", auth.Principal{UserID: "kim", Via: "terminal", TermRef: "t1"}, false},
		{"an LLM key", auth.Principal{UserID: "kim", Via: "llm"}, false},
		{"the person's workspace agent", auth.Principal{UserID: "kim", Via: "delegate", Agent: "xbin/agent"}, false},
		{"a cron delivery", auth.Principal{Component: "xbin/cron", Via: "cron", Role: "admin"}, false},
		{"nobody", auth.Principal{}, false},
	}
	for _, c := range cases {
		err := r.store.Admit(c.p, sessA, "")
		if (err == nil) != c.ok {
			t.Errorf("%s: admitted %v (%v)", c.name, err == nil, err)
		}
		if err != nil && !errors.Is(err, ErrNotReader) {
			t.Errorf("%s: %v is not ErrNotReader", c.name, err)
		}
	}
	// ended, and xbind started anew: the same rule, read from the file's header
	r.store.Close(sessA, "t", true)
	r.store.Flush(5e9)
	st2 := New(Options{Root: r.root, Vault: r.vault, Person: r.store.o.Person})
	if _, ok := st2.Source(sessA); ok {
		t.Fatal("an ended session's capture answers before anyone was admitted to it")
	}
	for _, c := range cases {
		if err := st2.Admit(c.p, sessA, path); (err == nil) != c.ok {
			t.Errorf("ended: %s: admitted %v (%v)", c.name, err == nil, err)
		}
	}
	if _, ok := st2.Source(sessA); !ok {
		t.Fatal("no source after the person was admitted")
	}
	// a later account under the same id
	stamps["kim"] = 200
	if err := st2.Admit(kim, sessA, path); !errors.Is(err, ErrNotReader) {
		t.Errorf("a later account of the id: %v", err)
	}
	// a path that is not the store's, an id that is no id
	for _, p := range []string{"/etc/passwd", filepath.Join(r.root, "..", "x.trace"), ""} {
		if err := st2.Admit(kim, "1111222233334444", p); !errors.Is(err, ErrNotKept) {
			t.Errorf("path %q: %v", p, err)
		}
	}
	if err := st2.Admit(kim, "../../etc", path); !errors.Is(err, ErrNotKept) {
		t.Errorf("a bad id: %v", err)
	}
}

// covers D354 — the root token's own sessions are the root token's.
func TestAdmitRootToken(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, OwnerUser, true)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "A"))
	r.store.Flush(5e9)
	if err := r.store.Admit(auth.Principal{Owner: true, Via: "cookie"}, sessA, ""); err != nil {
		t.Errorf("the root token on its own session: %v", err)
	}
	if err := r.store.Admit(auth.Principal{UserID: "ada", User: &users.User{ID: "ada", Role: "admin"}, Via: "session"}, sessA, ""); err == nil {
		t.Error("an admin reads the root token's session")
	}
}

// covers D354 — a sealed vault: the calls made meanwhile are not kept
// (numbered, said as not kept, nothing of them written), every read is
// refused as unavailable (503), and capture goes on once it is unsealed.
func TestCaptureVaultSealed(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "BEFORE"))
	r.store.Flush(5e9)
	r.vault.seal(true)
	if code, _ := r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "WHILE-SEALED")); code != 200 {
		t.Fatalf("a call while the vault is sealed: %d", code)
	}
	r.store.Flush(5e9)
	src, _ := r.store.Source(sessA)
	for _, read := range []string{"head", "calls", "call", "parts", "body", "steps", "search"} {
		if _, e := src.Read(t.Context(), read, []byte(`{"n":1,"hashes":["`+strings.Repeat("a", 64)+`"],"q":"x"}`)); e == nil || e.Code != "unavailable" || e.HTTPStatus() != 503 {
			t.Errorf("%s while sealed: %v", read, e)
		}
	}
	b, _ := os.ReadFile(r.store.at(sessA).path)
	if bytes.Contains(b, []byte("WHILE-SEALED")) {
		t.Fatal("a call made while the vault was sealed is on disk in the clear")
	}
	r.vault.seal(false)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "AFTER"))
	r.store.Flush(5e9)
	h := r.read(sessA, "head", nil)
	if h["totals"].(map[string]any)["calls"].(float64) != 3 {
		t.Errorf("totals: %v", h["totals"])
	}
	notes := h["notes"].([]any)
	if len(notes) != 1 || !strings.Contains(notes[0].(map[string]any)["text"].(string), "sealed") {
		t.Errorf("notes: %v", notes)
	}
	c2 := r.read(sessA, "call", map[string]any{"n": 2})
	if c2["request"].(map[string]any)["truth"] != "unknown" || !strings.Contains(c2["error"].(string), "sealed") {
		t.Errorf("call 2: %v", c2)
	}
	for w, want := range map[string]bool{"BEFORE": true, "WHILE-SEALED": false, "AFTER": true} {
		if got := r.read(sessA, "search", map[string]any{"q": w})["total"].(float64) > 0; got != want {
			t.Errorf("%s kept: %v", w, got)
		}
	}
}

// covers D354 — no vault at all (the plaintext vault mode): nothing is
// captured, and the connector's calls go on.
func TestCaptureNoVault(t *testing.T) {
	r := newRig(t)
	r.vault.mu.Lock()
	r.vault.none = true
	r.vault.mu.Unlock()
	err := r.store.Open(Session{ID: sessA, Path: filepath.Join(r.root, "kim", "x", sessA+Ext), User: "kim", Created: time.Now()})
	if !errors.Is(err, ErrNoVault) {
		t.Fatalf("open without a vault: %v", err)
	}
	key := r.session(sessB, "kim", false)
	if code, _ := r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "X")); code != 200 {
		t.Fatal(code)
	}
	if ents, _ := os.ReadDir(r.root); len(ents) > 0 {
		t.Errorf("files without a vault: %v", ents)
	}
}

// covers D354 — capture never delays or fails a call: with every writer
// stuck behind a capture's lock and the queue full, calls still answer at
// once (the overflow is numbered and said as not kept); a sink that panics
// costs the call nothing.
func TestCaptureNeverBlocks(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	c := r.store.at(sessA)
	c.mu.Lock() // the writers stall on it
	start := time.Now()
	for range queueCalls + workers + 20 {
		if code, _ := r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "Q")); code != 200 {
			t.Fatalf("a call answered %d", code)
		}
	}
	took := time.Since(start)
	c.mu.Unlock()
	r.store.Flush(10e9)
	if took > 10*time.Second {
		t.Errorf("%d calls took %v with capture stuck", queueCalls+20, took)
	}
	h := r.read(sessA, "head", nil)
	if n := h["totals"].(map[string]any)["calls"].(float64); n != float64(queueCalls+workers+20) {
		t.Errorf("numbered %v calls", n)
	}
	if notes := h["notes"].([]any); len(notes) != 1 || !strings.Contains(notes[0].(map[string]any)["text"].(string), "fell behind") {
		t.Errorf("the overflow is not said: %v", notes)
	}
	// a sink that panics on every method
	r.svc.SetCapture(panicSink{})
	if code, ans := r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "P")); code != 200 || !bytes.Contains(ans, []byte("[DONE]")) {
		t.Fatalf("with a panicking sink: %d %s", code, ans)
	}
	r.svc.SetCapture(slowSink{})
	t0 := time.Now()
	if code, _ := r.call(key, "/v1/responses", respReq("chatonly/gpt-5", "S")); code != 200 {
		t.Fatal(code)
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("a call waited on a sink's Put: %v", d)
	}
}

type panicSink struct{}

func (panicSink) Keeps(string) bool     { return true }
func (panicSink) Next(string) int       { panic("next") }
func (panicSink) Put(*llm.CapturedCall) { panic("put") }

type slowSink struct{}

func (slowSink) Keeps(string) bool { return true }
func (slowSink) Next(string) int   { return 1 }
func (slowSink) Put(*llm.CapturedCall) {
	go func() {}() // (a sink must not block; this one hands off, as Store does)
}

// covers D354 — the cap: past it the oldest calls' own parts go; their
// requests say they can't be shown whole (body: gone), the newest calls'
// stay exact, and the file is back under the cap.
func TestCaptureCap(t *testing.T) {
	r := newRig(t)
	r.store.o.Max = 96 << 10
	key := r.session(sessA, "kim", true)
	for i := range 12 {
		r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", noise(i, 4<<10)))
	}
	r.store.Flush(10e9)
	c := r.store.at(sessA)
	if c.size > r.store.o.Max {
		t.Errorf("the capture is %d bytes, over its cap of %d", c.size, r.store.o.Max)
	}
	h := r.read(sessA, "head", nil)
	if h["truth"] != "exact" {
		t.Errorf("the newest call is not exact: %v", h["truth"])
	}
	found := false
	for _, n := range h["notes"].([]any) {
		found = found || n.(map[string]any)["code"] == "cap.evicted"
	}
	if !found {
		t.Errorf("the cap is not said: %v", h["notes"])
	}
	first := r.read(sessA, "call", map[string]any{"n": 1})
	if first["request"].(map[string]any)["truth"] != "unknown" || len(first["request"].(map[string]any)["drift"].([]any)) != 1 {
		t.Errorf("call 1: %v", first["request"])
	}
	src, _ := r.store.Source(sessA)
	if _, e := src.Read(t.Context(), "body", []byte(`{"n":1}`)); e == nil || e.Code != "gone" {
		t.Errorf("call 1's body: %v", e)
	}
	last, _ := r.bodyOf(sessA, 12, "client", 1<<20)
	if !bytes.Equal(last, chatReq("main/gpt-5", noise(11, 4<<10))) {
		t.Error("the newest call's body is not exact after the cap")
	}
	// and after a restart, read from the file
	r.store.Close(sessA, "", true)
	r.store.Flush(5e9)
	st2 := New(Options{Root: r.root, Vault: r.vault})
	if err := st2.Admit(auth.Principal{UserID: "kim", Via: "session"}, sessA, c.path); err != nil {
		t.Fatal(err)
	}
	src2, _ := st2.Source(sessA)
	if _, e := src2.Read(t.Context(), "body", []byte(`{"n":1}`)); e == nil || e.Code != "gone" {
		t.Errorf("call 1's body after a restart: %v", e)
	}
	if b, e := src2.Read(t.Context(), "body", []byte(`{"n":12,"limit":524288}`)); e != nil || !bytes.Contains(b, []byte(noise(11, 64))) {
		t.Errorf("call 12's body after a restart: %v", e)
	}
}

// covers D354 — an ended session's capture, read by a new xbind from its
// file, answers exactly what the live one did; a session ended without a
// history entry leaves nothing; Drop deletes the file.
func TestCaptureEndedAndDropped(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "E1"))
	r.call(key, "/v1/responses", respReq("chatonly/gpt-5", "E2"))
	r.store.Flush(5e9)
	live := map[string]map[string]any{}
	for _, q := range []struct {
		read string
		req  any
	}{{"calls", nil}, {"call", map[string]any{"n": 2}}, {"steps", nil}, {"search", map[string]any{"q": "e2"}}} {
		live[q.read] = r.read(sessA, q.read, q.req)
	}
	path := r.store.at(sessA).path
	r.store.Close(sessA, "Fix it", true)
	r.store.Flush(5e9)
	st2 := New(Options{Root: r.root, Vault: r.vault})
	if err := st2.Admit(auth.Principal{UserID: "kim", Via: "session"}, sessA, path); err != nil {
		t.Fatal(err)
	}
	r.store = st2
	h := r.read(sessA, "head", nil)
	if h["kind"] != "history" || h["status"] != "done" || h["title"] != "Fix it" || h["t1"] == nil || h["caps"].(map[string]any)["watch"] != false {
		t.Errorf("ended head: %v", h)
	}
	for read, want := range live {
		var req any
		switch read {
		case "call":
			req = map[string]any{"n": 2}
		case "search":
			req = map[string]any{"q": "e2"}
		}
		got := r.read(sessA, read, req)
		if !equalJSON(got, want) {
			t.Errorf("%s differs after a restart:\n%v\n%v", read, got, want)
		}
	}
	st2.Drop(sessA, path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("dropped, the file is still there: %v", err)
	}
	if _, ok := st2.Source(sessA); ok {
		t.Error("a dropped capture still answers")
	}
	// a session that ended with no history entry keeps nothing
	r2 := newRig(t)
	k2 := r2.session(sessB, "kim", true)
	r2.call(k2, "/v1/chat/completions", chatReq("main/gpt-5", "X"))
	r2.store.Flush(5e9)
	p2 := r2.store.at(sessB).path
	r2.store.Close(sessB, "", false)
	r2.store.Flush(5e9)
	if _, err := os.Stat(p2); !os.IsNotExist(err) {
		t.Errorf("a session with no history entry left its capture: %v", err)
	}
}

func equalJSON(a, b any) bool {
	return jsonString(a) == jsonString(b)
}

// covers D354 — a person who switches capture off keeps nothing more of
// their running sessions; another person's go on.
func TestCaptureSetPerson(t *testing.T) {
	r := newRig(t)
	ka, kb := r.session(sessA, "kim", true), r.session(sessB, "lee", true)
	r.store.SetPerson("kim", false)
	var wg sync.WaitGroup
	for _, k := range []string{ka, kb} {
		wg.Add(1)
		go func() { defer wg.Done(); r.call(k, "/v1/chat/completions", chatReq("main/gpt-5", "Z")) }()
	}
	wg.Wait()
	r.store.Flush(5e9)
	if _, ok := r.store.Source(sessA); ok {
		t.Error("kim switched capture off and a call was kept")
	}
	if h := r.read(sessB, "head", nil); h["totals"].(map[string]any)["calls"].(float64) != 1 {
		t.Errorf("lee's: %v", h["totals"])
	}
}

// noise is n bytes of text that does not compress, call i's own.
func noise(i, n int) string {
	var b strings.Builder
	sum := sha256.Sum256([]byte{byte(i), byte(i >> 8)})
	for b.Len() < n {
		b.WriteString(hex.EncodeToString(sum[:]))
		sum = sha256.Sum256(sum[:])
	}
	return b.String()[:n]
}

// covers D354 — nothing is written after a deletion: a call still being
// written and the session's end note, both after its capture was dropped,
// make no file again.
func TestCaptureNoWriteAfterDrop(t *testing.T) {
	r := newRig(t)
	key := r.session(sessA, "kim", true)
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "D1"))
	r.store.Flush(5e9)
	c := r.store.at(sessA)
	c.mu.Lock() // the writer and the end note stall behind it
	r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "D2"))
	r.store.Close(sessA, "late", true) // its end note waits for the lock…
	r.store.Drop(sessA, c.path)        // …while the history entry is deleted
	c.mu.Unlock()
	r.store.Flush(5e9)
	if _, err := os.Stat(c.path); !os.IsNotExist(err) {
		t.Fatalf("a write after the deletion made the file again: %v", err)
	}
}
