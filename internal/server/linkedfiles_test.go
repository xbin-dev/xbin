package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// allocated is how many bytes f allocates (the test's own goroutines are
// quiet meanwhile; the bound it's held to is far above the noise).
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// covers M2 (sweep 2026-11-27) — on the legacy /c/ plane a link may still
// lead to another tile, but the file it reaches is served only to who may
// read the tile that file belongs to, by that tile's gate: a link in a tile
// ana reads, to the source or a page of one she doesn't, answers 403 — as
// the file's own URL does — through a link to the file or to its
// directory. A deps-style link to a tile she reads, and an in-tree link,
// are served as before.
func TestLegacyServesALinkedFileUnderItsOwnTilesGate(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(w.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(text, rel string) {
		t.Helper()
		p := filepath.Join(w.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(text, p); err != nil {
			t.Fatal(err)
		}
	}
	write("apps/secret/page.html", assetPage)
	link("../secret/s.js", "apps/a/peek.js")
	link("../secret", "apps/a/sec")
	link("../secret/page.html", "apps/a/peek.html")
	link("../../../apps/b", "apps/a/deps/b")
	link("dep.js", "apps/a/alias.js")
	ana := w.session("ana")
	for _, url := range []string{"/c/apps/secret/s.js", "/c/apps/a/peek.js", "/c/apps/a/sec/s.js", "/c/apps/a/peek.html"} {
		rec := w.do(url, ana)
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "hunter2") {
			t.Errorf("ana %s: %d %q, want 403 (she may not read apps/secret)", url, rec.Code, rec.Body.String())
		}
	}
	for url, want := range map[string]string{
		"/c/apps/a/deps/b/lib.js": "export const lib",
		"/c/apps/a/alias.js":      "export const x",
	} {
		if rec := w.do(url, ana); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("ana %s: %d %q, want it served", url, rec.Code, rec.Body.String())
		}
	}
	// bob reads apps/b alone: apps/a's URL is refused before any link
	if rec := w.do("/c/apps/a/deps/b/lib.js", w.session("bob")); rec.Code != http.StatusForbidden {
		t.Errorf("bob through apps/a: %d, want 403", rec.Code)
	}
}

// covers M1's siblings (sweep 2026-11-27) — a tile's writer decides how
// large its pages and its API.md are; serving them never holds the whole
// file in memory: a 64 MiB page is served in full, injected after its
// <head>, in a few MiB; the components API answers with the first MiB of
// a 16 MiB API.md.
func TestLargeTileFilesAreServedInBoundedMemory(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	const size = 64 << 20
	page := filepath.Join(w.root, "apps", "a", "big.html")
	f, err := os.Create(page)
	if err != nil {
		t.Fatal(err)
	}
	head := "<!doctype html><html><head><title>big</title></head><body>"
	f.WriteString(head)
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()
	ana := w.session("ana")
	w.do("/c/apps/a/", ana) // the handler and its caches, outside the measure
	r := httptest.NewRequest("GET", "/c/apps/a/big.html", nil)
	r.Host = "xbin.localhost:9260"
	ana(r)
	cw := &sizeWriter{h: http.Header{}}
	used := allocated(func() { w.h.ServeHTTP(cw, r) })
	if cw.code != http.StatusOK || cw.n <= size || !strings.HasPrefix(string(cw.first), "<!doctype html><html><head>\n") || !strings.Contains(string(cw.first), "xbin-component") {
		t.Fatalf("the page: %d, %d bytes, starting %q", cw.code, cw.n, cw.first)
	}
	if used > 16<<20 {
		t.Errorf("serving a %d MiB page allocated %d MiB: it is read whole", size>>20, used>>20)
	}

	api := filepath.Join(w.root, "apps", "a", "API.md")
	af, err := os.Create(api)
	if err != nil {
		t.Fatal(err)
	}
	af.WriteString("# API\n")
	if err := af.Truncate(16 << 20); err != nil {
		t.Fatal(err)
	}
	af.Close()
	var doc string
	used = allocated(func() { doc = w.s.apiDocOf("apps/a") })
	if !strings.HasPrefix(doc, "# API\n") || len(doc) > 1<<20+200 || !strings.Contains(doc, "larger than 1 MiB") {
		t.Errorf("API.md: %d bytes, want the first MiB and a note", len(doc))
	}
	if used > 8<<20 {
		t.Errorf("reading a 16 MiB API.md allocated %d MiB", used>>20)
	}
}

// sizeWriter is a ResponseWriter that keeps only the answer's size and
// its first bytes.
type sizeWriter struct {
	h     http.Header
	code  int
	n     int
	first []byte
}

func (c *sizeWriter) Header() http.Header { return c.h }
func (c *sizeWriter) WriteHeader(code int) {
	if c.code == 0 {
		c.code = code
	}
}
func (c *sizeWriter) Write(b []byte) (int, error) {
	if c.code == 0 {
		c.code = http.StatusOK
	}
	if len(c.first) < 300 {
		c.first = append(c.first, b[:min(len(b), 300-len(c.first))]...)
	}
	c.n += len(b)
	return len(b), nil
}

// covers M2 (sweep 2026-11-27) on a deployment URL — a deployment that
// follows the work tree serves it through the legacy opener too: a link
// there into a tile the person may not read answers 404, never the file.
func TestDeploymentURLServesALinkedFileUnderItsOwnTilesGate(t *testing.T) {
	w := newDepWS(t, TileAssetsLegacy)
	if err := os.Symlink("../secret/s.js", filepath.Join(w.root, "apps", "a", "peek.js")); err != nil {
		t.Fatal(err)
	}
	wes := w.session("wes")
	if rec := w.do("/c/apps/a+main/peek.js", wes); rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("wes /c/apps/a+main/peek.js: %d %q, want refused", rec.Code, rec.Body.String())
	}
	if rec := w.do("/c/apps/a+main/app.js", wes); rec.Code != http.StatusOK {
		t.Errorf("wes /c/apps/a+main/app.js: %d, want served", rec.Code)
	}
}

// covers F2 (review of the sweep fixes) — a link to a workspace path no tile
// owns (a top-level file, an operator's shared directory) is answered as a
// direct request for that path is, by the same gate: the pseudo-tile
// owningComponent names (its first segment). A member who reads the
// linking tile gets what /c/<that path> gives her — 403 for a credentialed
// load, the file for a sandboxed frame's credential-less one — never more,
// never less.
func TestLinkToAPathOfNoTileAnswersAsItsOwnURL(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	writeWS(t, w.root, map[string]string{
		"toplevel.txt":  "top",
		"lib/shared.js": "export const shared = 1;",
		"lib/page.html": assetPage,
	})
	for text, rel := range map[string]string{
		"../../toplevel.txt":  "apps/a/top.txt",
		"../../lib/shared.js": "apps/a/shared.js",
		"../../lib/page.html": "apps/a/lpage.html",
	} {
		if err := os.Symlink(text, filepath.Join(w.root, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	ana := w.session("ana")
	w.do("/c/apps/a/", ana) // her address has signed in (the credential-less rule)
	for direct, viaLink := range map[string]string{
		"/c/toplevel.txt":  "/c/apps/a/top.txt",
		"/c/lib/shared.js": "/c/apps/a/shared.js",
		"/c/lib/page.html": "/c/apps/a/lpage.html",
	} {
		for _, how := range []struct {
			name string
			opts []reqOpt
		}{
			{"with her session", []reqOpt{ana}},
			{"as a frame's credential-less subresource", subresource},
		} {
			d, l := w.do(direct, how.opts...), w.do(viaLink, how.opts...)
			if d.Code != l.Code || d.Code == http.StatusOK && d.Body.String() != l.Body.String() {
				t.Errorf("%s: %s answers %d, %s answers %d", how.name, direct, d.Code, viaLink, l.Code)
			}
			t.Logf("%s: %s → %d, %s → %d", how.name, direct, d.Code, viaLink, l.Code)
		}
	}
}
