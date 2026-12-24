package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// D299: a tile's files that are not documents, xbind's /xbin/ pages and
// /docs/ answer with a strong ETag of the bytes they send and revalidate
// (no-cache): an If-None-Match naming them is a 304, written exactly where
// the 200 would have been — after every gate of the plane — so a request
// refused, redirected or not found gets that, never a 304 and never an
// ETag. Documents under /c/ stay no-store, as do files over
// revalidateMax.

// validated checks a 200 that carries a validator: the ETag, Cache-Control
// private, no-cache, Vary: Origin once, and the bytes want.
func validated(t *testing.T, label string, rec *httptest.ResponseRecorder, want string) string {
	t.Helper()
	h := rec.Header()
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("%s: %d %q, want 200 %q", label, rec.Code, rec.Body.String(), want)
	}
	et := h.Get("ETag")
	if et != contentETag([]byte(want)) {
		t.Errorf("%s: ETag %q, want the content's %q", label, et, contentETag([]byte(want)))
	}
	if cc := h.Get("Cache-Control"); cc != "private, no-cache" {
		t.Errorf("%s: Cache-Control %q, want private, no-cache", label, cc)
	}
	if v := h.Values("Vary"); len(v) != 1 || v[0] != "Origin" {
		t.Errorf("%s: Vary %q, want Origin once", label, v)
	}
	return et
}

// notModified checks a 304 that keeps the 200's headers (want: name → value).
func notModified(t *testing.T, label string, rec *httptest.ResponseRecorder, etag string, want map[string]string) {
	t.Helper()
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("%s: %d %q, want an empty 304", label, rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("ETag"); got != etag {
		t.Errorf("%s: 304's ETag %q, want %q", label, got, etag)
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s: 304's %s %q, want the 200's %q", label, k, got, v)
		}
	}
}

// refused checks an answer that must be exactly code, with no validator.
func refused(t *testing.T, label string, rec *httptest.ResponseRecorder, code int) {
	t.Helper()
	if rec.Code != code {
		t.Errorf("%s: %d %q, want %d", label, rec.Code, rec.Body.String(), code)
	}
	if et := rec.Header().Get("ETag"); et != "" {
		t.Errorf("%s: a %d carries ETag %q", label, rec.Code, et)
	}
}

// policyHeaders are the 200's headers a 304 must repeat.
func policyHeaders(rec *httptest.ResponseRecorder) map[string]string {
	out := map[string]string{}
	for _, k := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "Cache-Control", "Vary"} {
		out[k] = rec.Header().Get(k)
	}
	return out
}

// covers D299 — every /c/ plane (legacy, both strict modes, the asset-token
// plane, a tile origin, a pinned checkpoint): a non-document file carries
// its content's strong ETag, the same on every request; If-None-Match is a
// 304 with the 200's policy headers (the sandbox CSP, nosniff, the asset
// plane's referrer policy); a same-size rewrite is a new ETag and the new
// bytes at once; documents and files over the bound stay no-store; a Range
// still works; and a refused, redirected or missing request gets its own
// answer and no ETag, whatever If-None-Match says.
func TestTileFilesRevalidate(t *testing.T) {
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens, TileAssetsOrigins} {
		t.Run(mode, func(t *testing.T) {
			w := newAssetWS(t, mode)
			w.a.NewSession("ana", "192.0.2.1") // warms httptest's peer IP (legacy's subresource rule)
			big := strings.Repeat("x", revalidateMax+1)
			writeWS(t, w.root, map[string]string{
				"apps/a/same.js": "export const x = 1;", // dep.js's bytes at another path
				"apps/a/big.js":  big,
			})

			// as: ana's load of a file of apps/a on this mode's plane
			var as func(url string, opts ...reqOpt) *httptest.ResponseRecorder
			// other: bob (no read on apps/a) asking for the same URL
			var other func(url string, opts ...reqOpt) *httptest.ResponseRecorder
			switch mode {
			case TileAssetsLegacy:
				ana, bob := w.session("ana"), w.session("bob")
				as = func(url string, opts ...reqOpt) *httptest.ResponseRecorder {
					return w.do(url, append([]reqOpt{ana}, opts...)...)
				}
				other = func(url string, opts ...reqOpt) *httptest.ResponseRecorder {
					return w.do(url, append([]reqOpt{bob}, opts...)...)
				}
			case TileAssetsTokens:
				tok, _ := assetTokenFrom(t, w.do("/c/apps/a/", w.session("ana")).Body.String())
				btok, _ := assetTokenFrom(t, w.do("/c/apps/b/", w.session("bob")).Body.String())
				as = func(url string, opts ...reqOpt) *httptest.ResponseRecorder {
					return w.do("/c/~"+tok+strings.TrimPrefix(url, "/c"), append(append([]reqOpt{}, subresource...), opts...)...)
				}
				other = func(url string, opts ...reqOpt) *httptest.ResponseRecorder {
					return w.do("/c/~"+btok+strings.TrimPrefix(url, "/c"), append(append([]reqOpt{}, subresource...), opts...)...)
				}
			case TileAssetsOrigins:
				c, rec := w.exchange("apps/a", "ana", "/c/apps/a/")
				bc, brec := w.exchange("apps/b", "bob", "/c/apps/b/")
				if c == nil || bc == nil {
					t.Fatalf("exchange: %d %d", rec.Code, brec.Code)
				}
				on := []reqOpt{host(w.originHost("apps/a")), cookie(c.Name, c.Value), hdr("Sec-Fetch-Site", "same-origin"), hdr("Sec-Fetch-Dest", "script")}
				bon := []reqOpt{host(w.originHost("apps/b")), cookie(bc.Name, bc.Value), hdr("Sec-Fetch-Site", "same-origin"), hdr("Sec-Fetch-Dest", "script")}
				as = func(url string, opts ...reqOpt) *httptest.ResponseRecorder {
					return w.do(url, append(append([]reqOpt{}, on...), opts...)...)
				}
				other = func(url string, opts ...reqOpt) *httptest.ResponseRecorder {
					return w.do(url, append(append([]reqOpt{}, bon...), opts...)...)
				}
			}
			inm := func(et string) reqOpt { return hdr("If-None-Match", et) }

			// the ETag: the content's, the same on every request and at
			// every path holding those bytes
			first := as("/c/apps/a/dep.js")
			et := contentETag([]byte("export const x = 1;"))
			// Where the browser may keep a tile's file at all: on the
			// workspace's origin, which a sign-out clears. The asset-token
			// plane (the token is in the path: every document load has new
			// addresses) and a tile's own origin (a sign-out on the
			// workspace's origin does not reach it) keep nothing — no-store,
			// no validator, whatever the request names, as before D299.
			kept := mode == TileAssetsLegacy
			if !kept {
				for _, o := range [][]reqOpt{nil, {inm(et)}, {method("HEAD"), inm(et)}} {
					rec := as("/c/apps/a/dep.js", o...)
					head := len(o) == 2
					if rec.Code != http.StatusOK || (!head && rec.Body.String() != "export const x = 1;") || rec.Header().Get("ETag") != "" || rec.Header().Get("Cache-Control") != "no-store" {
						t.Errorf("dep.js on a plane that keeps nothing: %d %q, ETag %q, Cache-Control %q", rec.Code, rec.Body.String(), rec.Header().Get("ETag"), rec.Header().Get("Cache-Control"))
					}
				}
				if mode == TileAssetsTokens && first.Header().Get("Content-Security-Policy") != "sandbox" {
					t.Errorf("a sandboxed tile's file lost its CSP: %v", first.Header())
				}
			}
			if kept {
				if got := validated(t, "dep.js", first, "export const x = 1;"); got != et {
					t.Errorf("the ETag is not the content's: %q, want %q", got, et)
				}
				if again := validated(t, "dep.js again", as("/c/apps/a/dep.js"), "export const x = 1;"); again != et {
					t.Errorf("the ETag moved between two requests: %q, %q", et, again)
				}
				if same := validated(t, "same.js", as("/c/apps/a/same.js"), "export const x = 1;"); same != et {
					t.Errorf("the same bytes at another path: %q, want %q", same, et)
				}
				if mode != TileAssetsOrigins && first.Header().Get("Content-Security-Policy") != "sandbox" {
					t.Errorf("a sandboxed tile's file lost its CSP: %v", first.Header())
				}

				// If-None-Match: a 304 with the 200's policy headers (the
				// sandbox CSP, nosniff, the asset plane's referrer policy), for
				// HEAD too
				notModified(t, "dep.js If-None-Match", as("/c/apps/a/dep.js", inm(et)), et, policyHeaders(first))
				notModified(t, "dep.js If-None-Match list", as("/c/apps/a/dep.js", inm(`"0", `+et)), et, policyHeaders(first))
				notModified(t, "dep.js HEAD If-None-Match", as("/c/apps/a/dep.js", method("HEAD"), inm(et)), et, policyHeaders(first))

				// a same-size rewrite, at once: a new ETag and the new bytes; the
				// old ETag no longer matches
				writeWS(t, w.root, map[string]string{"apps/a/dep.js": "export const y = 2;"})
				et2 := validated(t, "dep.js rewritten", as("/c/apps/a/dep.js", inm(et)), "export const y = 2;")
				if et2 == et {
					t.Errorf("a changed file kept its ETag %q", et)
				}
				notModified(t, "dep.js rewritten If-None-Match", as("/c/apps/a/dep.js", inm(et2)), et2, policyHeaders(first))
				// …and back: the first ETag again, for the first bytes
				writeWS(t, w.root, map[string]string{"apps/a/dep.js": "export const x = 1;"})
				notModified(t, "dep.js restored", as("/c/apps/a/dep.js", inm(et)), et, policyHeaders(first))

				// a Range over the bytes read, and If-Range on the ETag
				if rec := as("/c/apps/a/dep.js", hdr("Range", "bytes=0-5")); rec.Code != http.StatusPartialContent || rec.Body.String() != "export" {
					t.Errorf("Range: %d %q", rec.Code, rec.Body.String())
				}
				if rec := as("/c/apps/a/dep.js", hdr("Range", "bytes=7-11"), hdr("If-Range", et)); rec.Code != http.StatusPartialContent || rec.Body.String() != "const" {
					t.Errorf("If-Range on the ETag: %d %q", rec.Code, rec.Body.String())
				}
				if rec := as("/c/apps/a/dep.js", hdr("Range", "bytes=0-5"), hdr("If-Range", et2)); rec.Code != http.StatusOK || rec.Body.String() != "export const x = 1;" {
					t.Errorf("If-Range on a stale ETag: %d %q, want the whole file", rec.Code, rec.Body.String())
				}
			}

			// over the bound: no-store, no ETag, streamed as before
			if rec := as("/c/apps/a/big.js", inm(contentETag([]byte(big)))); rec.Code != http.StatusOK || rec.Body.Len() != len(big) ||
				rec.Header().Get("ETag") != "" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("a file over revalidateMax: %d %d bytes, ETag %q, Cache-Control %q", rec.Code, rec.Body.Len(), rec.Header().Get("ETag"), rec.Header().Get("Cache-Control"))
			}

			// refusals, redirects and misses: exactly that, never a 304 or
			// an ETag, whatever the request names
			refused(t, "bob's dep.js with ana's ETag", other("/c/apps/a/dep.js", inm(et)), http.StatusForbidden)
			refused(t, "a missing file", as("/c/apps/a/none.js", inm(et)), http.StatusNotFound)
			refused(t, "a symlink out of the tile", as("/c/apps/a/leak.txt", inm(`*`)), http.StatusNotFound)
			switch mode {
			case TileAssetsLegacy:
				refused(t, "no credential", w.do("/c/apps/a/dep.js", inm(et)), http.StatusUnauthorized)
				refused(t, "a directory without its slash", as("/c/apps/a/sub", inm(et)), http.StatusMovedPermanently)
				refused(t, "apps/secret as ana", as("/c/apps/secret/s.js", inm(`*`)), http.StatusForbidden)
				// chrome: no CSP to keep, the same validator
				sh := as("/c/shell/shell.js")
				set := validated(t, "shell.js", sh, "1")
				notModified(t, "shell.js If-None-Match", as("/c/shell/shell.js", inm(set)), set, policyHeaders(sh))
				if sh.Header().Get("Content-Security-Policy") != "" {
					t.Errorf("chrome's file carries a CSP: %v", sh.Header())
				}
				// legacy's credential-less subresource load: the same answer
				sub := w.do("/c/apps/a/dep.js", append(append([]reqOpt{}, subresource...), inm(et))...)
				notModified(t, "credential-less dep.js", sub, et, policyHeaders(first))
				// a sandboxed frame's Origin: null gets its CORS answer, Vary once
				cors := as("/c/apps/a/dep.js", hdr("Origin", "null"))
				validated(t, "dep.js from Origin: null", cors, "export const x = 1;")
				if cors.Header().Get("Access-Control-Allow-Origin") != "null" {
					t.Errorf("Origin: null: %v", cors.Header())
				}
			case TileAssetsTokens:
				refused(t, "no credential", w.do("/c/apps/a/dep.js", append(append([]reqOpt{}, subresource...), inm(et))...), http.StatusUnauthorized)
				refused(t, "a forged asset token", w.do("/c/~forged/apps/a/dep.js", append(append([]reqOpt{}, subresource...), inm(et))...), http.StatusUnauthorized)
				refused(t, "a document through the token", as("/c/apps/a/index.html", inm(`*`)), http.StatusForbidden)
				refused(t, "a navigation through the token", as("/c/apps/a/img.svg", hdr("Sec-Fetch-Dest", "document"), inm(`*`)), http.StatusForbidden)
				// the strict workspace plane, by session
				ana := w.session("ana")
				ws := w.do("/c/apps/a/dep.js", ana)
				wet := validated(t, "dep.js by session", ws, "export const x = 1;")
				notModified(t, "dep.js by session If-None-Match", w.do("/c/apps/a/dep.js", ana, inm(wet)), wet, policyHeaders(ws))
				refused(t, "bob by session", w.do("/c/apps/a/dep.js", w.session("bob"), inm(wet)), http.StatusForbidden)
				refused(t, "a directory without its slash by session", w.do("/c/apps/a/sub", ana, inm(wet)), http.StatusMovedPermanently)
			case TileAssetsOrigins:
				refused(t, "no cookie on the tile origin", w.do("/c/apps/a/dep.js", host(w.originHost("apps/a")), hdr("Sec-Fetch-Site", "same-origin"), inm(et)), http.StatusUnauthorized)
				if first.Header().Get("Content-Security-Policy") == "" {
					t.Errorf("the tile origin's file lost its frame-ancestors CSP: %v", first.Header())
				}
			}

			// documents stay no-store and never carry a validator: injected,
			// and inject:false
			for _, c := range []struct {
				url  string
				opts []reqOpt
			}{
				{"/c/apps/a/", []reqOpt{w.session("ana")}},
				{"/c/apps/a/sub/page.html", []reqOpt{w.session("ana")}},
				{"/c/apps/raw/", []reqOpt{w.session("ana")}},
				{"/c/shell/", []reqOpt{w.session("ana")}},
			} {
				if mode == TileAssetsOrigins && !strings.HasPrefix(c.url, "/c/shell/") {
					continue // a tile's documents live on its origin, behind the exchange (tileorigin_test.go)
				}
				rec := w.do(c.url, append(c.opts, inm(et))...)
				if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("ETag") != "" {
					t.Errorf("document %s: %d, Cache-Control %q, ETag %q", c.url, rec.Code, rec.Header().Get("Cache-Control"), rec.Header().Get("ETag"))
				}
			}
		})
	}
}

// covers D299 — a pinned primary's files (serveCode, beneath the
// checkpoint) revalidate as the work tree's do, by the checkpoint's bytes:
// a work-tree edit changes nothing there; a deps/ re-dispatch answers the
// target tile's own validator, and its refusal stays a refusal.
func TestPinnedFilesRevalidate(t *testing.T) {
	w, _ := pinnedApps(t, TileAssetsLegacy)
	ana := w.session("ana")
	inm := func(et string) reqOpt { return hdr("If-None-Match", et) }
	rec := w.do("/c/apps/a/app.js", ana)
	et := validated(t, "pinned app.js", rec, "export const pinned = true;")
	notModified(t, "pinned app.js If-None-Match", w.do("/c/apps/a/app.js", ana, inm(et)), et, policyHeaders(rec))
	w.edit(map[string]string{"apps/a/app.js": `export const workTree = 2;`})
	notModified(t, "pinned app.js after a work-tree edit", w.do("/c/apps/a/app.js", ana, inm(et)), et, policyHeaders(rec))

	direct := w.do("/c/apps/b/lib.js", ana)
	bet := validated(t, "apps/b/lib.js", direct, "export const lib = 1;")
	notModified(t, "deps/b/lib.js", w.do("/c/apps/a/deps/b/lib.js", ana, inm(bet)), bet, policyHeaders(direct))
	refused(t, "deps/secret/s.js as ana", w.do("/c/apps/a/deps/secret/s.js", ana, inm(`*`)), http.StatusForbidden)
	if doc := w.do("/c/apps/a/", ana, inm(et)); doc.Code != 200 || doc.Header().Get("Cache-Control") != "no-store" || doc.Header().Get("ETag") != "" {
		t.Errorf("the pinned document: %d %v", doc.Code, doc.Header())
	}
}

// covers D299 — a file read whole is served as read: one that grows past
// the bound between its stat and its read falls back to today's stream,
// no-store; serveTileFile never sends an ETag for bytes it didn't send.
func TestServeTileFileBound(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.js")
	if err := os.WriteFile(p, []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	// the file grows past the bound after the stat the handler made
	grown := strings.Repeat("y", revalidateMax+10)
	if err := os.WriteFile(p, []byte(grown), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	serveTileFile(rec, httptest.NewRequest("GET", "/c/apps/a/f.js", nil), "f.js", fi, f, true)
	if rec.Code != 200 || rec.Body.String() != grown || rec.Header().Get("ETag") != "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a file grown past the bound: %d %d bytes, %v", rec.Code, rec.Body.Len(), rec.Header())
	}
	// a plane that keeps nothing: a small file is no-store too, and an
	// If-None-Match naming its bytes gets the bytes
	small := filepath.Join(dir, "s.js")
	if err := os.WriteFile(small, []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	sf, err := os.Open(small)
	if err != nil {
		t.Fatal(err)
	}
	defer sf.Close()
	sfi, _ := sf.Stat()
	req := httptest.NewRequest("GET", "/c/~tok/apps/a/s.js", nil)
	req.Header.Set("If-None-Match", contentETag([]byte("small")))
	rec = httptest.NewRecorder()
	serveTileFile(rec, req, "s.js", sfi, sf, false)
	if rec.Code != 200 || rec.Body.String() != "small" || rec.Header().Get("ETag") != "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("keep=false: %d %q, %v", rec.Code, rec.Body.String(), rec.Header())
	}
}

// covers D299 — xbind's /xbin/ pages and /docs/ (the viewer and ?raw=1)
// revalidate: no-cache, the ETag of the bytes written (the viewer's carry
// the person's appearance, so the ETag differs per person's choice), a 304
// on If-None-Match with the page's headers; signed out, the redirect or the
// 401 and no ETag.
func TestPagesRevalidate(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	page := []byte("<!doctype html><title>p</title>\n")
	w.s.WebFS = fstest.MapFS{
		llmPageFile: {Data: page}, limitsPageFile: {Data: page}, devicesPageFile: {Data: page},
		systemPageFile: {Data: page}, personPageFile: {Data: page}, agentPageFile: {Data: page}, settingsPageFile: {Data: page},
	}
	w.s.DocsFS = fstest.MapFS{"index.md": {Data: []byte("# docs\n")}, "a.md": {Data: []byte("# a\n")}}
	ana := w.session("ana")
	inm := func(et string) reqOpt { return hdr("If-None-Match", et) }
	nav := []reqOpt{hdr("Accept", "text/html"), hdr("Sec-Fetch-Dest", "document")}
	for _, u := range []string{LLMPagePath, LimitsPagePath, DevicesPagePath, SystemPagePath, PersonPagePath, AgentPagePath, SettingsPagePath} {
		rec := w.do(u, append([]reqOpt{ana}, nav...)...)
		et := rec.Header().Get("ETag")
		if rec.Code != 200 || rec.Body.String() != string(page) || et != contentETag(page) || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %q %v", u, rec.Code, rec.Body.String(), rec.Header())
			continue
		}
		want := map[string]string{}
		for _, k := range []string{"Content-Security-Policy", "X-Frame-Options", "Cross-Origin-Opener-Policy", "Referrer-Policy", "Cache-Control", "X-Content-Type-Options"} {
			want[k] = rec.Header().Get(k)
		}
		notModified(t, u+" If-None-Match", w.do(u, append([]reqOpt{ana, inm(et)}, nav...)...), et, want)
		refused(t, u+" signed out", w.do(u, append([]reqOpt{inm(et)}, nav...)...), http.StatusFound)
		refused(t, u+" signed out, no browser", w.do(u, inm(et)), http.StatusUnauthorized)
	}

	// /docs/: the viewer and the raw file, each its own validator
	view := w.do("/docs/a.md", append([]reqOpt{ana}, nav...)...)
	raw := w.do("/docs/a.md?raw=1", ana)
	md := w.do("/docs/a.md", ana) // a non-HTML Accept: the raw file at the viewer's URL
	vet, ret := view.Header().Get("ETag"), raw.Header().Get("ETag")
	if view.Code != 200 || !strings.Contains(view.Body.String(), "<!doctype html>") || vet != contentETag(view.Body.Bytes()) || view.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("the docs viewer: %d %v", view.Code, view.Header())
	}
	if raw.Code != 200 || raw.Body.String() != "# a\n" || ret != contentETag([]byte("# a\n")) || raw.Header().Get("Cache-Control") != "no-cache" || ret == vet {
		t.Fatalf("?raw=1: %d %q %v", raw.Code, raw.Body.String(), raw.Header())
	}
	if md.Header().Get("ETag") != ret || md.Header().Get("Vary") != "Accept" || view.Header().Get("Vary") != "Accept" {
		t.Errorf("the .md URL answers two representations by Accept: viewer %v, raw %v", view.Header(), md.Header())
	}
	notModified(t, "the viewer If-None-Match", w.do("/docs/a.md", append([]reqOpt{ana, inm(vet)}, nav...)...), vet,
		map[string]string{"Cross-Origin-Opener-Policy": "same-origin", "Cache-Control": "no-cache"})
	notModified(t, "?raw=1 If-None-Match", w.do("/docs/a.md?raw=1", ana, inm(ret)), ret, map[string]string{"Cache-Control": "no-cache"})
	if rec := w.do("/docs/a.md", append([]reqOpt{ana, inm(ret)}, nav...)...); rec.Code != 200 {
		t.Errorf("the raw file's ETag at the viewer: %d, want the viewer", rec.Code)
	}
	// the viewer carries the person's appearance: another choice, another ETag
	shellPrefs(t, w.root, "ana", map[string]any{"theme": "light"})
	if rec := w.do("/docs/a.md", append([]reqOpt{ana, inm(vet)}, nav...)...); rec.Code != 200 || rec.Header().Get("ETag") == vet {
		t.Errorf("the viewer after a theme change: %d %q", rec.Code, rec.Header().Get("ETag"))
	}
	refused(t, "/docs/ signed out", w.do("/docs/a.md?raw=1", inm(ret)), http.StatusUnauthorized)
	refused(t, "/docs/ missing", w.do("/docs/none.md?raw=1", ana, inm(`*`)), http.StatusNotFound)
}

// The API description is the same for every caller of one xbind and large:
// it revalidates under its bytes' ETag like the pages do; signed out it is
// refused, with no validator.
func TestOpenAPIRevalidates(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	ana := w.session("ana")
	rec := w.do("/api/xbin/openapi.json", ana)
	et := rec.Header().Get("ETag")
	if rec.Code != 200 || et == "" || et != contentETag(rec.Body.Bytes()) || rec.Header().Get("Cache-Control") != "private, no-cache" ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") || !strings.Contains(rec.Body.String(), `"openapi"`) {
		t.Fatalf("the description: %d %v", rec.Code, rec.Header())
	}
	notModified(t, "the description If-None-Match", w.do("/api/xbin/openapi.json", ana, hdr("If-None-Match", et)), et,
		map[string]string{"Cache-Control": "private, no-cache"})
	refused(t, "the description signed out", w.do("/api/xbin/openapi.json", hdr("If-None-Match", et)), http.StatusUnauthorized)
}

// A sign-out tells the browser to drop what it kept to revalidate (D299):
// the files a person could read don't stay behind on a shared machine.
// Ending a view-as returns the admin to their own session and clears nothing.
func TestSignOutClearsTheBrowserCache(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	rec := w.do("/logout", w.session("ana"), method("POST"))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login" || rec.Header().Get("Clear-Site-Data") != `"cache"` {
		t.Fatalf("sign-out: %d → %q, Clear-Site-Data %q", rec.Code, rec.Header().Get("Location"), rec.Header().Get("Clear-Site-Data"))
	}
	if rec := w.do("/api/xbin/openapi.json", w.session("ana")); rec.Header().Get("Clear-Site-Data") != "" {
		t.Errorf("an ordinary answer carries Clear-Site-Data: %q", rec.Header().Get("Clear-Site-Data"))
	}
	// the sign-in page, reached signed out (a session that expired, or was
	// ended elsewhere, never passed /logout): the same — but only for the
	// page's own navigation, and never while a session is live
	nav := hdr("Sec-Fetch-Dest", "document")
	if rec := w.do("/login", nav); rec.Code != http.StatusOK || rec.Header().Get("Clear-Site-Data") != `"cache"` {
		t.Errorf("the sign-in page, signed out: %d, Clear-Site-Data %q", rec.Code, rec.Header().Get("Clear-Site-Data"))
	}
	if rec := w.do("/login", hdr("Sec-Fetch-Dest", "image")); rec.Header().Get("Clear-Site-Data") != "" {
		t.Errorf("another site's embedded request for /login empties the cache: %q", rec.Header().Get("Clear-Site-Data"))
	}
	if rec := w.do("/login"); rec.Header().Get("Clear-Site-Data") != "" {
		t.Errorf("/login without Fetch Metadata: %q", rec.Header().Get("Clear-Site-Data"))
	}
	if rec := w.do("/login", nav, w.session("bob")); rec.Header().Get("Clear-Site-Data") != "" {
		t.Errorf("/login with a live session: %d, Clear-Site-Data %q", rec.Code, rec.Header().Get("Clear-Site-Data"))
	}
}

// covers D414 — a page's picture: an SVG as an image, which by itself runs
// and loads nothing; the viewer gives headings their anchors
func TestDocsPictures(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><script>x</script></svg>`
	w.s.DocsFS = fstest.MapFS{"a.md": {Data: []byte("# A\n\n![p](img/p.svg)\n")}, "img/p.svg": {Data: []byte(svg)}, "notes.txt": {Data: []byte("x")}}
	ana := w.session("ana")
	rec := w.do("/docs/img/p.svg", ana)
	h := rec.Header()
	if rec.Code != 200 || rec.Body.String() != svg || h.Get("Content-Type") != "image/svg+xml" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("a picture: %d %v", rec.Code, h)
	}
	if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") || strings.Contains(csp, "script-src") || strings.Contains(csp, "allow-scripts") {
		t.Fatalf("a picture opened by itself could run: %q", csp)
	}
	if ct := w.do("/docs/notes.txt", ana).Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("another file: %q", ct)
	}
	if rec := w.do("/docs/img/p.svg"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a picture, signed out: %d", rec.Code)
	}
	if page := w.do("/docs/a.md", ana, hdr("Accept", "text/html")).Body.String(); !strings.Contains(page, "h.id = ") || strings.Contains(page, "%!") {
		t.Fatalf("the viewer:\n%s", page)
	}
}
