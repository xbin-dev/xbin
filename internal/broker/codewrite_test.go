package broker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/users"
)

// codeCall runs one code API request as p against h, guarded: a handler
// that opens a FIFO would never answer.
func codeCall(t *testing.T, h http.HandlerFunc, p auth.Principal, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); h(w, r) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s %s never answered", method, target)
	}
	return w
}

// codeAnswer is what the write and the read answer, every member either has.
type codeAnswer struct {
	Path     string  `json:"path"`
	Content  *string `json:"content"`
	Rev      *string `json:"rev"`
	Writable *bool   `json:"writable"`
	Size     int64   `json:"size"`
	Error    string  `json:"error"`
	Refusal  string  `json:"refusal"`
	At       string  `json:"at"`
	Absent   bool    `json:"absent"`
	NoRepo   bool    `json:"norepo"`
	Binary   bool    `json:"binary"`
}

func decodeCode(t *testing.T, w *httptest.ResponseRecorder) codeAnswer {
	t.Helper()
	var a codeAnswer
	if w.Code != http.StatusNotModified {
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatalf("answer %d is not JSON: %s", w.Code, w.Body)
		}
	}
	return a
}

func person(id string, tiles map[string]string) auth.Principal {
	return auth.Principal{UserID: id, User: &users.User{ID: id, Role: users.RoleUser, Tiles: tiles}, Via: "session"}
}

// codeWriter is a broker with apps/calendar's files to edit, and the calls.
type codeWriter struct {
	t    *testing.T
	b    *Broker
	tile string // apps/calendar on disk
}

func newCodeWriter(t *testing.T) *codeWriter {
	b := testBroker(t)
	return &codeWriter{t: t, b: b, tile: filepath.Join(b.Reg.Root, "apps", "calendar")}
}

func (c *codeWriter) file(rel, content string, mode os.FileMode) {
	c.t.Helper()
	p := filepath.Join(c.tile, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		c.t.Fatal(err)
	}
}

func (c *codeWriter) read(rel string) string {
	c.t.Helper()
	b, err := os.ReadFile(filepath.Join(c.tile, filepath.FromSlash(rel)))
	if err != nil {
		c.t.Fatalf("reading %s: %v", rel, err)
	}
	return string(b)
}

func (c *codeWriter) get(p auth.Principal, rel string, hdr ...string) (*httptest.ResponseRecorder, codeAnswer) {
	c.t.Helper()
	w := codeCall(c.t, c.b.apiCodeFile, p, "GET", "/code/file?component=apps/calendar&file="+url.QueryEscape(rel), "", hdr...)
	return w, decodeCode(c.t, w)
}

func (c *codeWriter) put(p auth.Principal, comp, rel string, body any) (int, codeAnswer) {
	c.t.Helper()
	raw, ok := body.(string)
	if !ok {
		b, _ := json.Marshal(body)
		raw = string(b)
	}
	w := codeCall(c.t, c.b.apiCodeFileWrite, p, "PUT", "/code/file?component="+url.QueryEscape(comp)+"&file="+url.QueryEscape(rel), raw)
	return w.Code, decodeCode(c.t, w)
}

func edit(content, base string) map[string]string {
	return map[string]string{"content": content, "base": base}
}

var codeOwner = auth.Principal{Owner: true, Via: "bearer"}

// covers D285 — the write's precondition: a write is made only on the rev
// the editor read; base "" creates, never over a file; the answer's rev is
// GET's; a write of what is there writes nothing; mode bits and line
// endings are kept; the GET's ETag answers 304.
func TestCodeWritePrecondition(t *testing.T) {
	c := newCodeWriter(t)
	c.file("main.go", "package main\r\n\r\nfunc main() {}\r\n", 0o755)

	w, got := c.get(codeOwner, "main.go")
	if w.Code != 200 || got.Rev == nil || got.Writable == nil || !*got.Writable || w.Header().Get("ETag") != `"`+*got.Rev+`"` || *got.Rev != codeRev([]byte(c.read("main.go"))) {
		t.Fatalf("GET: %d %s (ETag %q)", w.Code, w.Body, w.Header().Get("ETag"))
	}
	rev := *got.Rev
	if w, _ := c.get(codeOwner, "main.go", "If-None-Match", `"`+rev+`"`); w.Code != http.StatusNotModified || w.Body.Len() != 0 || w.Header().Get("ETag") != `"`+rev+`"` {
		t.Errorf("If-None-Match of the rev: %d %q", w.Code, w.Body)
	}
	if w, _ := c.get(codeOwner, "main.go", "If-None-Match", `"x", W/"`+rev+`"`); w.Code != http.StatusNotModified {
		t.Errorf("If-None-Match listing it weakly: %d", w.Code)
	}
	if w, _ := c.get(codeOwner, "main.go", "If-None-Match", `"`+strings.Repeat("0", 64)+`"`); w.Code != 200 {
		t.Errorf("If-None-Match of another rev: %d", w.Code)
	}

	// the write: CRLF as sent, the mode kept, the rev GET's
	const next = "package main\r\n\r\nfunc main() { println(1) }\r\n"
	code, out := c.put(codeOwner, "apps/calendar", "main.go", edit(next, rev))
	if code != 200 || out.Rev == nil || *out.Rev != codeRev([]byte(next)) || out.Size != int64(len(next)) || out.Path != "main.go" {
		t.Fatalf("PUT on its rev: %d %+v", code, out)
	}
	if c.read("main.go") != next {
		t.Errorf("on disk: %q", c.read("main.go"))
	}
	if fi, _ := os.Stat(filepath.Join(c.tile, "main.go")); fi.Mode().Perm() != 0o755 {
		t.Errorf("mode %v, want the file's own 0755", fi.Mode().Perm())
	}
	if _, g := c.get(codeOwner, "main.go"); g.Rev == nil || *g.Rev != *out.Rev {
		t.Errorf("GET after the write: %+v, want rev %s", g, *out.Rev)
	}
	leftovers, _ := filepath.Glob(filepath.Join(c.tile, ".main.go.*.tmp"))
	if len(leftovers) > 0 {
		t.Errorf("temporary files left: %v", leftovers)
	}

	// a stale base: 409 changed, with the rev now; nothing written
	if code, out := c.put(codeOwner, "apps/calendar", "main.go", edit("x", rev)); code != 409 || out.Refusal != "changed" || out.Rev == nil || *out.Rev != codeRev([]byte(next)) {
		t.Errorf("PUT on a stale rev: %d %+v", code, out)
	}
	if c.read("main.go") != next {
		t.Error("a stale write was written")
	}
	// create over a file that exists: 409 exists, its rev
	if code, out := c.put(codeOwner, "apps/calendar", "main.go", edit("x", "")); code != 409 || out.Refusal != "exists" || out.Rev == nil || *out.Rev != codeRev([]byte(next)) {
		t.Errorf("create over a file: %d %+v", code, out)
	}
	// a write of what is there writes nothing (the same inode, untouched)
	before, _ := os.Stat(filepath.Join(c.tile, "main.go"))
	if code, out := c.put(codeOwner, "apps/calendar", "main.go", edit(next, codeRev([]byte(next)))); code != 200 || *out.Rev != codeRev([]byte(next)) {
		t.Errorf("PUT of the same bytes: %d %+v", code, out)
	}
	if after, _ := os.Stat(filepath.Join(c.tile, "main.go")); !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Error("a write of the same bytes replaced the file")
	}

	// create: the file and its directories, 0644
	if code, out := c.put(codeOwner, "apps/calendar", "web/parts/new.js", edit("export {}\n", "")); code != 200 || *out.Rev != codeRev([]byte("export {}\n")) {
		t.Fatalf("create: %d %+v", code, out)
	}
	if c.read("web/parts/new.js") != "export {}\n" {
		t.Error("the created file's bytes")
	}
	if fi, _ := os.Stat(filepath.Join(c.tile, "web", "parts", "new.js")); fi.Mode().Perm() != 0o644 {
		t.Errorf("a new file's mode %v, want 0644", fi.Mode().Perm())
	}
	// an empty file is a file
	if code, out := c.put(codeOwner, "apps/calendar", "empty.txt", edit("", "")); code != 200 || out.Size != 0 || c.read("empty.txt") != "" {
		t.Errorf("create an empty file: %d %+v", code, out)
	}

	// a file gone since it was read: changed, rev ""; its directory gone too:
	// the same, and nothing is made
	if err := os.Remove(filepath.Join(c.tile, "web", "parts", "new.js")); err != nil {
		t.Fatal(err)
	}
	if code, out := c.put(codeOwner, "apps/calendar", "web/parts/new.js", edit("y", codeRev([]byte("export {}\n")))); code != 409 || out.Refusal != "changed" || out.Rev == nil || *out.Rev != "" {
		t.Errorf("PUT of a file that is gone: %d %+v", code, out)
	}
	if code, out := c.put(codeOwner, "apps/calendar", "gone/dir/x.js", edit("y", rev)); code != 409 || out.Refusal != "changed" || out.Rev == nil || *out.Rev != "" {
		t.Errorf("PUT in a directory that is gone: %d %+v", code, out)
	}
	if _, err := os.Lstat(filepath.Join(c.tile, "gone")); err == nil {
		t.Error("a write on a rev made directories")
	}
}

// covers D285 — what a write refuses, each with its refusal word.
func TestCodeWriteRefusals(t *testing.T) {
	c := newCodeWriter(t)
	c.file("a.txt", "a\n", 0o644)
	aRev := codeRev([]byte("a\n"))
	for _, tc := range []struct {
		name, comp, file string
		body             any
		code             int
		refusal          string
	}{
		{"too large", "apps/calendar", "a.txt", edit(strings.Repeat("x", maxFileBytes+1), aRev), 413, "size"},
		{"a body past its bound", "apps/calendar", "a.txt", `{"content":"` + strings.Repeat(`\u0001`, 700<<10) + `","base":""}`, 413, "size"},
		{"a NUL byte", "apps/calendar", "a.txt", edit("a\x00b", aRev), 400, "binary"},
		{"under .git", "apps/calendar", ".git/config", edit("x", ""), 403, "path"},
		{"under a nested .git", "apps/calendar", "sub/.git/hooks/pre-commit", edit("x", ""), 403, "path"},
		{"under .xbin", "apps/calendar", ".xbin/x", edit("x", ""), 403, "path"},
		{"under node_modules", "apps/calendar", "web/node_modules/m/index.js", edit("x", ""), 403, "path"},
		{"under data", "apps/calendar", "data/db.json", edit("x", ""), 403, "path"},
		{"under a nested data", "apps/calendar", "backend/data/x", edit("x", ""), 403, "path"},
		{"..", "apps/calendar", "../email/xbin.json", edit("x", ""), 400, "path"},
		{"no file", "apps/calendar", "", edit("x", ""), 400, "path"},
		{"a deployment's checkpoint", "apps/calendar+dev", "a.txt", edit("x", aRev), 400, "checkpoint"},
		{"a bad base", "apps/calendar", "a.txt", edit("x", "HEAD"), 400, "body"},
		{"no base", "apps/calendar", "a.txt", map[string]string{"content": "x"}, 400, "body"},
		{"no content", "apps/calendar", "a.txt", map[string]string{"base": aRev}, 400, "body"},
		{"an unknown member", "apps/calendar", "a.txt", map[string]string{"content": "x", "base": aRev, "mode": "0777"}, 400, "body"},
		{"not JSON", "apps/calendar", "a.txt", "content=x", 400, "body"},
	} {
		code, out := c.put(codeOwner, tc.comp, tc.file, tc.body)
		if code != tc.code || out.Refusal != tc.refusal {
			t.Errorf("%s: %d %+v, want %d %q", tc.name, code, out, tc.code, tc.refusal)
		}
	}
	if c.read("a.txt") != "a\n" {
		t.Error("a refused write was written")
	}
	for _, p := range []string{".git", ".xbin", "web", "data", "backend", "sub"} { // (before the data case below makes two of them)
		if _, err := os.Lstat(filepath.Join(c.tile, p)); err == nil {
			t.Errorf("a refused write made %s", p)
		}
	}
	// the data directory named as the component: the file's path in its
	// tile decides, not the file= alone
	if err := os.MkdirAll(filepath.Join(c.tile, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.file("backend/data/x", "x", 0o644)
	for _, tc := range []struct{ comp, file string }{{"apps/calendar/data", "db.json"}, {"apps/calendar/backend", "data/x"}, {"apps/calendar/backend/data", "x"}} {
		if code, out := c.put(codeOwner, tc.comp, tc.file, edit("x", "")); code != 403 || out.Refusal != "path" {
			t.Errorf("component=%s file=%s: %d %+v, want 403 path", tc.comp, tc.file, code, out)
		}
	}
	if _, err := os.Lstat(filepath.Join(c.tile, "data", "db.json")); err == nil {
		t.Error("a file was written in the tile's data directory")
	}
	// a sealed component, and a component that isn't a directory here
	if code, out := c.put(codeOwner, "xbin/wsagent", "x.js", edit("x", "")); code != 400 || !strings.Contains(out.Error, "system component") {
		t.Errorf("a sealed component: %d %+v", code, out)
	}
	if code, _ := c.put(codeOwner, "apps/nope", "x.js", edit("x", "")); code != 404 {
		t.Errorf("no such component: %d", code)
	}
}

// covers D285 — a write is the file at its path and nothing else: a link
// at the target or on the way to it, a FIFO, a directory are refused and
// left as they are, nothing outside the tile is written — also when the
// tile's writer swaps a directory or the file for a link while the write
// runs — and the read says such a file isn't writable.
func TestCodeWriteHostile(t *testing.T) {
	c := newCodeWriter(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("VICTIM\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.file("AGENTS.md", "notes\n", 0o644)
	c.file("sub/own.txt", "own\n", 0o644)
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(c.tile, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	link(victim, "out.txt")        // a link out of the tile
	link("AGENTS.md", "CLAUDE.md") // one that stays in it
	link(outside, "outdir")        // a directory out of it
	link("sub", "insub")           // a directory in it
	if err := syscall.Mkfifo(filepath.Join(c.tile, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(c.tile, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	notesRev, ownRev := codeRev([]byte("notes\n")), codeRev([]byte("own\n"))
	for _, tc := range []struct{ name, file, base string }{
		{"a link out of the tile", "out.txt", codeRev([]byte("VICTIM\n"))},
		{"a link out, created", "out.txt", ""},
		{"a link in the tile", "CLAUDE.md", notesRev},
		{"through a directory link out", "outdir/victim.txt", codeRev([]byte("VICTIM\n"))},
		{"through a directory link out, created", "outdir/new.txt", ""},
		{"through a directory link in", "insub/own.txt", ownRev},
		{"a FIFO", "fifo", ""},
		{"a FIFO on a rev", "fifo", ownRev},
		{"a directory", "adir", ""},
		{"a file where a directory belongs", "AGENTS.md/x", ""},
	} {
		code, out := c.put(codeOwner, "apps/calendar", tc.file, edit("HOSTILE\n", tc.base))
		if code != 409 || out.Refusal != "notfile" {
			t.Errorf("%s: %d %+v, want 409 notfile", tc.name, code, out)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "VICTIM\n" {
		t.Errorf("the file outside the tile: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(outside, "new.txt")); err == nil {
		t.Error("a file was created outside the tile")
	}
	if c.read("AGENTS.md") != "notes\n" || c.read("sub/own.txt") != "own\n" {
		t.Error("a link's target in the tile was written")
	}
	if fi, err := os.Lstat(filepath.Join(c.tile, "CLAUDE.md")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if fi, err := os.Lstat(filepath.Join(c.tile, "fifo")); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Error("the FIFO was replaced")
	}
	// the read follows a link that stays in the tile; it isn't writable
	if _, got := c.get(codeOwner, "CLAUDE.md"); got.Content == nil || got.Writable == nil || *got.Writable {
		t.Errorf("GET of an in-tile link: %+v, want content and writable false", got)
	}
	if _, got := c.get(codeOwner, "insub/own.txt"); got.Writable == nil || *got.Writable {
		t.Errorf("GET through an in-tile directory link: %+v, want writable false", got)
	}
	// nor is a file that isn't UTF-8: the answer's content can't carry it
	c.file("latin1.txt", "caf\xe9\n", 0o644)
	if _, got := c.get(codeOwner, "latin1.txt"); got.Writable == nil || *got.Writable {
		t.Errorf("GET of a file that isn't UTF-8: %+v, want writable false", got)
	}

	// swapped while the write runs: the directory checked and held takes
	// the write — never what a link swapped in names
	t.Run("directory swapped for a link", func(t *testing.T) {
		c.file("deep/f.txt", "f\n", 0o644)
		beforeCodeWrite = func(string) {
			beforeCodeWrite = nil
			if err := os.Rename(filepath.Join(c.tile, "deep"), filepath.Join(c.tile, "deep.moved")); err != nil {
				t.Error(err)
			}
			if err := os.Symlink(outside, filepath.Join(c.tile, "deep")); err != nil {
				t.Error(err)
			}
		}
		defer func() { beforeCodeWrite = nil }()
		code, out := c.put(codeOwner, "apps/calendar", "deep/f.txt", edit("SWAPPED\n", codeRev([]byte("f\n"))))
		if _, err := os.Lstat(filepath.Join(outside, "f.txt")); err == nil {
			t.Fatalf("the write followed the link swapped in: %d %+v", code, out)
		}
		if code != 200 || c.read("deep.moved/f.txt") != "SWAPPED\n" {
			t.Errorf("the held directory: %d %+v, %q", code, out, c.read("deep.moved/f.txt"))
		}
	})
	t.Run("file swapped for a link", func(t *testing.T) {
		c.file("g.txt", "g\n", 0o644)
		beforeCodeWrite = func(string) {
			beforeCodeWrite = nil
			_ = os.Remove(filepath.Join(c.tile, "g.txt"))
			if err := os.Symlink(victim, filepath.Join(c.tile, "g.txt")); err != nil {
				t.Error(err)
			}
		}
		defer func() { beforeCodeWrite = nil }()
		code, out := c.put(codeOwner, "apps/calendar", "g.txt", edit("SWAPPED\n", codeRev([]byte("g\n"))))
		if b, _ := os.ReadFile(victim); string(b) != "VICTIM\n" {
			t.Fatalf("the write went through the link swapped in: %d %+v", code, out)
		}
		// the file read to decide was swapped: no rev matches what is there
		// now, so nothing is written
		if code != 409 || out.Refusal != "changed" {
			t.Errorf("a target swapped mid-write: %d %+v, want 409 changed", code, out)
		}
	})
	t.Run("file swapped for a FIFO", func(t *testing.T) {
		c.file("h.txt", "h\n", 0o644)
		beforeCodeWrite = func(string) {
			beforeCodeWrite = nil
			_ = os.Remove(filepath.Join(c.tile, "h.txt"))
			if err := syscall.Mkfifo(filepath.Join(c.tile, "h.txt"), 0o644); err != nil {
				t.Error(err)
			}
		}
		defer func() { beforeCodeWrite = nil }()
		if code, out := c.put(codeOwner, "apps/calendar", "h.txt", edit("x", codeRev([]byte("h\n")))); code != 409 {
			t.Errorf("a FIFO swapped in mid-write: %d %+v", code, out)
		}
	})
}

// covers D285 — who writes: a person with terminal level on the tile the
// file lies in, by their own credential; nobody else, and the GET's
// writable says the same.
func TestCodeWriteWho(t *testing.T) {
	c := newCodeWriter(t)
	c.file("w.txt", "0\n", 0o644)
	n := 0
	write := func(p auth.Principal) (int, codeAnswer) {
		t.Helper()
		_, g := c.get(codeOwner, "w.txt")
		n++
		return c.put(p, "apps/calendar", "w.txt", edit(strings.Repeat("x", n)+"\n", *g.Rev))
	}
	termUser := person("tess", map[string]string{"apps/calendar": users.LevelTerminal})
	noTerm := person("nora", map[string]string{"apps/calendar": users.LevelTerminal})
	noTerm.User.NoTerminal = true
	admin := auth.Principal{UserID: "ada", User: &users.User{ID: "ada", Role: users.RoleAdmin}, Via: "session"}
	device := termUser
	device.Via, device.DeviceID = "device", "d1"
	viewAs := termUser
	viewAs.Impersonator = "ada"
	frame := termUser
	frame.Component, frame.Via, frame.Gen = "apps/calendar", "frame", "s.x"
	terminal := termUser
	terminal.Component, terminal.Via = "apps/calendar", "terminal"
	ownerTerminal := auth.Principal{Component: "apps/calendar", Via: "terminal", Owner: false}
	adminTerminal := admin
	adminTerminal.Component, adminTerminal.Via = "apps/calendar", "terminal"
	delegate := termUser
	delegate.Via, delegate.Agent = "delegate", "xbin/wsagent"
	llmKey := auth.Principal{Via: "llm", UserID: "tess", User: termUser.User}
	for _, tc := range []struct {
		name string
		p    auth.Principal
		want int
	}{
		{"read level", person("rita", map[string]string{"apps/calendar": users.LevelRead}), 403},
		{"write level", person("will", map[string]string{"apps/calendar": users.LevelWrite}), 403},
		{"terminal on another tile", person("otto", map[string]string{"apps/email": users.LevelTerminal}), 403},
		{"a pattern beside an exact read", person("pat", map[string]string{"apps/*": users.LevelTerminal, "apps/calendar": users.LevelRead}), 403},
		{"a pattern", person("pia", map[string]string{"apps/*": users.LevelTerminal}), 200},
		{"a noTerminal account", noTerm, 403},
		{"view-as", viewAs, 403},
		{"the tile's frame", frame, 403},
		{"its backend", auth.Principal{Component: "apps/calendar", Via: "instance"}, 403},
		{"another tile's backend", auth.Principal{Component: "apps/email", Via: "instance"}, 403},
		{"a terminal token", terminal, 403},
		{"an owner-driven terminal", ownerTerminal, 403},
		{"an admin's terminal", adminTerminal, 403},
		{"a cron delivery", auth.Principal{Component: "xbin/cron", Via: "cron", Role: "admin"}, 403},
		{"a workspace agent", delegate, 403},
		{"an LLM key", llmKey, 403},
		{"nobody", auth.Principal{}, 403},
		{"terminal level", termUser, 200},
		{"the app's device", device, 200},
		{"an admin", admin, 200},
		{"the owner token", codeOwner, 200},
	} {
		code, out := write(tc.p)
		if code != tc.want {
			t.Errorf("%s: %d %+v, want %d", tc.name, code, out, tc.want)
			continue
		}
		if code == 403 && out.Refusal != "access" {
			t.Errorf("%s: refusal %q, want access", tc.name, out.Refusal)
		}
		_, g := c.get(tc.p, "w.txt")
		if tc.p.Component == "" && g.Writable != nil && *g.Writable != (tc.want == 200) {
			t.Errorf("%s: GET says writable %v", tc.name, *g.Writable)
		}
	}
	// a file of a nested tile is decided on that tile's own level, by
	// whichever component path it is named from
	nested := filepath.Join(c.tile, "plugin")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "xbin.json"), []byte(`{"runtime":"static"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "index.html"), []byte(`<html></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.b.Reg.Component("apps/calendar/plugin"); !ok {
		t.Skip("the registry did not take the nested tile")
	}
	page := codeRev([]byte(`<html></html>`))
	for _, tc := range []struct {
		name string
		p    auth.Principal
		comp string
		want int
	}{
		{"terminal on the parent, read on the nested tile", person("pam", map[string]string{"apps/calendar": users.LevelTerminal, "apps/calendar/plugin": users.LevelRead}), "apps/calendar", 403},
		{"terminal on the parent only", termUser, "apps/calendar", 403},
		{"terminal on the nested tile only, by the parent's path", person("nia", map[string]string{"apps/calendar/plugin": users.LevelTerminal}), "apps/calendar", 200},
		{"terminal on both", person("bo", map[string]string{"apps/calendar": users.LevelTerminal, "apps/calendar/plugin": users.LevelTerminal}), "apps/calendar/plugin", 200},
	} {
		file := "index.html"
		if tc.comp == "apps/calendar" {
			file = "plugin/index.html"
		}
		code, out := c.put(tc.p, tc.comp, file, edit(`<html></html>`, page)) // the same bytes: decided, nothing written
		if code != tc.want {
			t.Errorf("%s: %d %+v, want %d", tc.name, code, out, tc.want)
		}
	}
}

// covers D285 — GET /code/file?at=head is the file as committed at HEAD,
// read by git confined: tracked, changed since, untracked (absent), no
// commit yet (absent), no repository (norepo), and a path that looks like
// an option is a path.
func TestCodeFileAtHead(t *testing.T) {
	c := newCodeWriter(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", c.tile, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	head := func(rel string) (int, codeAnswer) {
		t.Helper()
		w := codeCall(t, c.b.apiCodeFile, codeOwner, "GET", "/code/file?component=apps/calendar&at=head&file="+url.QueryEscape(rel), "")
		return w.Code, decodeCode(t, w)
	}
	if code, a := head("index.html"); code != 200 || !a.NoRepo || a.At != "head" || a.Content != nil {
		t.Errorf("no repository: %d %+v", code, a)
	}
	git("init", "-q", "-b", "main")
	if code, a := head("index.html"); code != 200 || !a.Absent || a.NoRepo {
		t.Errorf("no commit yet: %d %+v", code, a)
	}
	c.file("main.go", "package main\r\n", 0o644)
	c.file("-p", "dash p\n", 0o644)
	c.file("bin.dat", "a\x00b", 0o644)
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	c.file("main.go", "package main // changed\r\n", 0o644)
	c.file("new.go", "package main\n", 0o644)

	if code, a := head("main.go"); code != 200 || a.Content == nil || *a.Content != "package main\r\n" || a.Rev == nil || *a.Rev != codeRev([]byte("package main\r\n")) {
		t.Errorf("a file changed since HEAD: %d %+v", code, a)
	}
	if code, a := head("new.go"); code != 200 || !a.Absent || a.Content != nil {
		t.Errorf("an untracked file: %d %+v", code, a)
	}
	if code, a := head("-p"); code != 200 || a.Content == nil || *a.Content != "dash p\n" {
		t.Errorf("a file named -p: %d %+v", code, a)
	}
	if code, a := head("bin.dat"); code != 200 || !a.Binary || a.Size != 3 {
		t.Errorf("a binary file: %d %+v", code, a)
	}
	// an option, a revision expression, a pathspec's magic: each a path
	// (none of them a file in HEAD), never git's to read otherwise
	for _, rel := range []string{"--batch", "-h", "--textconv", "HEAD", "@{-1}", "main.go^{tree}", ":/one", "a:b", ":(glob)*.go", "main.go~1"} {
		code, a := head(rel)
		if code != 200 || !a.Absent || a.Content != nil {
			t.Errorf("file=%s: %d %+v, want absent", rel, code, a)
		}
	}
	for _, rel := range []string{"../email/xbin.json", ""} {
		if code, _ := head(rel); code != 400 {
			t.Errorf("file=%q: %d, want 400", rel, code)
		}
	}
	if w := codeCall(t, c.b.apiCodeFile, codeOwner, "GET", "/code/file?component=apps/calendar&at=HEAD~1&file=main.go", ""); w.Code != 400 {
		t.Errorf("at=HEAD~1: %d, want 400", w.Code)
	}
	// read-gated like the file itself
	if w := codeCall(t, c.b.apiCodeFile, auth.Principal{Component: "apps/email", Via: "instance"}, "GET", "/code/file?component=apps/calendar&at=head&file=main.go", ""); w.Code != 403 {
		t.Errorf("an element without a code grant: %d", w.Code)
	}
}

// covers D287 — GET /code/tree's writable: whether the caller could write
// files in the component now, by the write's own rule (a person with
// terminal level on the tile; never a tile's credential, view-as or a
// noTerminal account), and never in a directory nothing is edited in. The
// tree's New file and the assistant's edits are offered by it.
func TestCodeTreeWritable(t *testing.T) {
	c := newCodeWriter(t)
	c.file("w.txt", "0\n", 0o644)
	c.file("data/db.json", "{}\n", 0o644)
	tree := func(p auth.Principal, comp string) (int, *bool) {
		t.Helper()
		w := codeCall(t, c.b.apiCodeTree, p, "GET", "/code/tree?component="+url.QueryEscape(comp), "")
		var out struct {
			Files    []struct{ Path string } `json:"files"`
			Writable *bool                   `json:"writable"`
		}
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatalf("tree answer is not JSON: %s", w.Body)
			}
		}
		return w.Code, out.Writable
	}
	termUser := person("tess", map[string]string{"apps/calendar": users.LevelTerminal})
	noTerm := person("nora", map[string]string{"apps/calendar": users.LevelTerminal})
	noTerm.User.NoTerminal = true
	viewAs := termUser
	viewAs.Impersonator = "ada"
	frame := termUser
	frame.Component, frame.Via, frame.Gen = "apps/calendar", "frame", "s.x"
	admin := auth.Principal{UserID: "ada", User: &users.User{ID: "ada", Role: users.RoleAdmin}, Via: "session"}
	for _, tc := range []struct {
		name string
		p    auth.Principal
		comp string
		want bool
	}{
		{"read level", person("rita", map[string]string{"apps/calendar": users.LevelRead}), "apps/calendar", false},
		{"write level", person("will", map[string]string{"apps/calendar": users.LevelWrite}), "apps/calendar", false},
		{"a noTerminal account", noTerm, "apps/calendar", false},
		{"view-as", viewAs, "apps/calendar", false},
		{"the tile's frame", frame, "apps/calendar", false},
		{"terminal level", termUser, "apps/calendar", true},
		{"terminal level, a directory of the tile", termUser, "apps/calendar/data", false},
		{"an admin", admin, "apps/calendar", true},
		{"the owner token", codeOwner, "apps/calendar", true},
	} {
		code, wr := tree(tc.p, tc.comp)
		if code != http.StatusOK || wr == nil || *wr != tc.want {
			got := "absent"
			if wr != nil {
				got = strconv.FormatBool(*wr)
			}
			t.Errorf("%s: %d writable %s, want %v", tc.name, code, got, tc.want)
		}
	}
}

// covers D285 — an agent or a shell saves the file after the editor's write
// has looked at it for the last time, in the moment the new file takes its
// place: that save stays, and the editor is told as of any other (409
// "changed" with the rev of what is there; "exists" for a file it was to
// make). Nothing is left beside it, and the tree lists no write under way.
func TestCodeWriteAgainstASaveInTheLastMoment(t *testing.T) {
	c := newCodeWriter(t)
	for _, tc := range []struct{ name, was, refusal string }{{"changed", "1\n", "changed"}, {"made", "", "exists"}} {
		t.Run(tc.name, func(t *testing.T) {
			base := ""
			if tc.was != "" {
				c.file(tc.name+".js", tc.was, 0o644)
				base = codeRev([]byte(tc.was))
			}
			saved := false
			restore := fsutil.SetSwapHookForTests(func(step string) {
				if step == fsutil.StepChecked && !saved {
					saved = true
					w := codeCall(t, c.b.apiCodeTree, codeOwner, "GET", "/code/tree?component=apps/calendar", "")
					if w.Code != 200 || strings.Contains(w.Body.String(), ".tmp") {
						t.Errorf("the tree while the write is under way: %d %s", w.Code, w.Body)
					}
					c.file("agent.new", "the agent's\n", 0o644)
					if err := os.Rename(filepath.Join(c.tile, "agent.new"), filepath.Join(c.tile, tc.name+".js")); err != nil {
						t.Error(err)
					}
				}
			})
			defer restore()
			code, out := c.put(codeOwner, "apps/calendar", tc.name+".js", edit("the editor's\n", base))
			if !saved || code != 409 || out.Refusal != tc.refusal || out.Rev == nil || *out.Rev != codeRev([]byte("the agent's\n")) {
				t.Errorf("%d %+v, want 409 %s with the agent's rev", code, out, tc.refusal)
			}
			if got := c.read(tc.name + ".js"); got != "the agent's\n" {
				t.Errorf("the agent's save was lost: %q", got)
			}
			if left, _ := filepath.Glob(filepath.Join(c.tile, ".*.tmp")); len(left) > 0 {
				t.Errorf("left: %v", left)
			}
		})
	}
}
