package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/nativepack"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
)

func webDir() string {
	_, f, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(f), "..", "..", "web")
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// packTiles: a multi-file native view with a mobile card (apps/shop), a
// one-file native tile (apps/one), a web-only tile (apps/web).
var packTiles = map[string]string{
	"apps/shop/xbin.json": `{"mobile": {"screen": "./native/card.js", "card": {"span": 2, "rows": 3},
		"screens": [{"route": "orders", "title": "Orders"}], "files": ["data/"]}}`,
	"apps/shop/index.html":       `<!doctype html><html><head></head><body>shop</body></html>`,
	"apps/shop/native.js":        `import { model } from './model.js'; import { html, render } from '/vendor/xb-native.js'; render(html` + "`<screen/>`" + `);`,
	"apps/shop/model.js":         `import { fmt } from './lib/fmt.js'; export const model = fmt(1);`,
	"apps/shop/lib/fmt.js":       `export const fmt = (n) => String(n);`,
	"apps/shop/native/card.js":   `import { model } from '../model.js'; export const card = model;`,
	"apps/shop/data/prices.json": `{"a": 1}`,
	"apps/shop/unused.js":        `export const never = 1;`,
	"apps/one/xbin.json":         `{}`,
	"apps/one/native.js":         `export default 1;`,
	"apps/web/xbin.json":         `{}`,
	"apps/web/index.html":        `<!doctype html><html><head></head><body>web</body></html>`,
	// a tile whose UI is its web page, with a card of its own (D350's second round)
	"apps/page/xbin.json":  `{"mobile": {"screen": "./card.js", "screens": [{"route": "settings", "title": "Settings"}]}}`,
	"apps/page/index.html": `<!doctype html><html><head></head><body>page</body></html>`,
	"apps/page/card.js":    `import { words } from './words.js'; export const card = words;`,
	"apps/page/words.js":   `export const words = 'hi';`,
}

func packServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	writeWS(t, root, packTiles)
	writeWS(t, root, map[string]string{"xbin.json": `{"importMap":{"lit":"/vendor/lit-all.min.js"}}`})
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.Load(root, false)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Reg: reg, Auth: a, WebFS: os.DirFS(webDir())}
	s.Pol = testPolicy{}
	return s, root
}

func getPack(t *testing.T, s *Server, url string, p auth.Principal, hd map[string]string) (*httptest.ResponseRecorder, *nativepack.Manifest) {
	t.Helper()
	w := serveAs(s, "GET", url, p, hd)
	if w.Code != 200 {
		return w, nil
	}
	var m nativepack.Manifest
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("%s: %v\n%s", url, err, w.Body.String())
	}
	return w, &m
}

// covers D349 — GET /c/<tile>/?native=pack: the files the runtime document
// loads (entry, card entry, their imports, mobile.files, the document's
// /vendor/ modules), named by hash, under the pack's hash as ETag and
// header; the runtime document names the same pack in its header and boots
// the card entry as boot's second argument.
func TestNativePackRoute(t *testing.T) {
	s, _ := packServer(t)
	owner := auth.Principal{Owner: true}
	w, m := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil)
	if m == nil {
		t.Fatalf("pack: %d %s", w.Code, w.Body.String())
	}
	for _, f := range []string{"native.js", "model.js", "lib/fmt.js", "native/card.js", "data/prices.json"} {
		if got, want := m.Files[f].H, sha(packTiles["apps/shop/"+f]); got != want {
			t.Errorf("%s: h %q, want %q", f, got, want)
		}
	}
	if _, ok := m.Files["unused.js"]; ok {
		t.Error("a file nothing imports is in the pack")
	}
	if m.Files["data/prices.json"].Type != "application/json" || m.Files["native.js"].Type != "text/javascript; charset=utf-8" {
		t.Errorf("types: %+v", m.Files)
	}
	for _, v := range []string{"/vendor/xb-native.js", "/vendor/xbin-client.js", "/vendor/xb/rt-runtime.js"} {
		if m.Vendor[v].H == "" {
			t.Errorf("vendor %s missing", v)
		}
	}
	if m.Entry != "native.js" || m.Screen != "native/card.js" || string(m.Card) != `{"span":2,"rows":3}` || !strings.Contains(string(m.Screens), `"orders"`) {
		t.Errorf("manifest entries: %+v card %s screens %s", m, m.Card, m.Screens)
	}
	if w.Header().Get("ETag") != `"`+m.Pack+`"` || w.Header().Get(NativePackHeader) != m.Pack || w.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("headers: %v", w.Header())
	}
	if w2 := serveAs(s, "GET", "/c/apps/shop/?native=pack", owner, map[string]string{"If-None-Match": `"` + m.Pack + `"`}); w2.Code != 304 {
		t.Errorf("If-None-Match: %d", w2.Code)
	}
	doc := serveAs(s, "GET", "/c/apps/shop/?native=1", owner, nil)
	if doc.Code != 200 || doc.Header().Get(NativePackHeader) != m.Pack {
		t.Errorf("runtime document's pack header %q, want %q", doc.Header().Get(NativePackHeader), m.Pack)
	}
	if !strings.Contains(doc.Body.String(), `await boot("./native.js", {"screen":"./native/card.js"});`) {
		t.Errorf("runtime document doesn't boot the card entry:\n%s", doc.Body.String())
	}
	// a single native.js is a one-file pack, its document unchanged
	_, one := getPack(t, s, "/c/apps/one/?native=pack", owner, nil)
	if one == nil || len(one.Files) != 1 || one.Files["native.js"].H != sha(packTiles["apps/one/native.js"]) {
		t.Errorf("one-file pack: %+v", one)
	}
	if b := serveAs(s, "GET", "/c/apps/one/?native=1", owner, nil).Body.String(); !strings.Contains(b, `await boot("./native.js");`) {
		t.Errorf("a tile without a card: %s", b)
	}
	// no native entry: 404 saying why, as ?native=1
	if w := serveAs(s, "GET", "/c/apps/web/?native=pack", owner, nil); w.Code != 404 || !strings.Contains(w.Body.String(), "no native app UI") {
		t.Errorf("web tile's pack: %d %s", w.Code, w.Body.String())
	}
	// gated as the document: someone who can't read the tile
	if w := serveAs(s, "GET", "/c/apps/shop/?native=pack", auth.Principal{UserID: "eve", User: &users.User{ID: "eve", Role: users.RoleUser}}, nil); w.Code != 403 {
		t.Errorf("a stranger's pack request: %d", w.Code)
	}
}

// covers D349 — a file by hash: served immutable only when its bytes hash
// to h; otherwise 409 "pack changed" with none of the file, never another
// body under the hash; a malformed h is a 400; vendor files likewise.
func TestNativePackByHash(t *testing.T) {
	s, root := packServer(t)
	owner := auth.Principal{Owner: true}
	h := sha(packTiles["apps/shop/model.js"])
	w := serveAs(s, "GET", "/c/apps/shop/model.js?h="+h, owner, nil)
	if w.Code != 200 || w.Body.String() != packTiles["apps/shop/model.js"] || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" || w.Header().Get("ETag") != `"`+h+`"` {
		t.Fatalf("by hash: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	if w := serveAs(s, "GET", "/c/apps/shop/model.js?h="+sha("other"), owner, nil); w.Code != 409 || strings.Contains(w.Body.String(), "fmt") || !strings.Contains(w.Body.String(), `"pack":"changed"`) {
		t.Errorf("wrong hash: %d %s", w.Code, w.Body.String())
	}
	for _, bad := range []string{"xyz", strings.ToUpper(h), h + "0"} {
		if w := serveAs(s, "GET", "/c/apps/shop/model.js?h="+bad, owner, nil); w.Code != 400 {
			t.Errorf("h=%s: %d", bad, w.Code)
		}
	}
	// without h: today's answer (revalidated, D299)
	if w := serveAs(s, "GET", "/c/apps/shop/model.js", owner, nil); w.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("no h: %v", w.Header())
	}
	// /vendor/ by hash
	b, err := os.ReadFile(filepath.Join(webDir(), "xb-native.js"))
	if err != nil {
		t.Fatal(err)
	}
	vr := httptest.NewRecorder()
	s.handleVendor(vr, httptest.NewRequest("GET", "/vendor/xb-native.js?h="+sha(string(b)), nil))
	if vr.Code != 200 || vr.Header().Get("Cache-Control") != fontImmutable {
		t.Errorf("vendor by hash: %d %v", vr.Code, vr.Header())
	}
	vr = httptest.NewRecorder()
	s.handleVendor(vr, httptest.NewRequest("GET", "/vendor/xb-native.js?h="+sha("x"), nil))
	if vr.Code != 409 {
		t.Errorf("vendor wrong hash: %d", vr.Code)
	}

	// the file changes and the watcher never says so: the cached pack is
	// stale; a by-hash request for the OLD hash gets 409 and heals it, so
	// the next manifest names the new bytes
	_, m1 := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil)
	writeWS(t, root, map[string]string{"apps/shop/model.js": `export const model = 2;`})
	_, stale := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil)
	if stale.Pack != m1.Pack {
		t.Fatal("the pack changed without a save being noted (the test expects the cache)")
	}
	if w := serveAs(s, "GET", "/c/apps/shop/model.js?h="+h, owner, nil); w.Code != 409 || strings.Contains(w.Body.String(), "model = 2") {
		t.Errorf("an old hash after a change: %d %s", w.Code, w.Body.String())
	}
	_, healed := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil)
	if healed.Pack == m1.Pack || healed.Files["model.js"].H != sha(`export const model = 2;`) {
		t.Errorf("the 409 didn't heal the stale pack: %+v", healed.Files["model.js"])
	}
	// a client asking for an old hash while the pack is current rebuilds nothing
	before := s.peekPack(httptest.NewRequest("GET", "/", nil), mustComp(t, s, "apps/shop"))
	_ = serveAs(s, "GET", "/c/apps/shop/model.js?h="+h, owner, nil)
	if after := s.peekPack(httptest.NewRequest("GET", "/", nil), mustComp(t, s, "apps/shop")); after == "" || after != before {
		t.Errorf("a stale client's 409 dropped a current pack: %q → %q", before, after)
	}
}

func mustComp(t *testing.T, s *Server, p string) *registry.Component {
	t.Helper()
	c, ok := s.Reg.Component(p)
	if !ok {
		t.Fatalf("no component %s", p)
	}
	return c
}

// covers D349 — invalidation from the save path: a saved file is not seen
// until the watcher's save path notes the tile (Registry.NoteSaved, which
// opens nothing); then the next manifest is computed from the new bytes.
func TestNativePackSaveGeneration(t *testing.T) {
	s, root := packServer(t)
	owner := auth.Principal{Owner: true}
	_, m1 := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil)
	writeWS(t, root, map[string]string{"apps/shop/lib/fmt.js": `export const fmt = (n) => '#' + n;`})
	if _, m := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil); m.Pack != m1.Pack {
		t.Fatal("pack recomputed before the save was noted")
	}
	s.Reg.NoteSaved([]string{"apps/one"}, time.Now()) // another tile's save keeps this one
	if _, m := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil); m.Pack != m1.Pack {
		t.Error("another tile's save dropped this pack")
	}
	s.Reg.NoteSaved([]string{"apps/shop"}, time.Now())
	_, m2 := getPack(t, s, "/c/apps/shop/?native=pack", owner, nil)
	if m2.Pack == m1.Pack || m2.Files["lib/fmt.js"].H != sha(`export const fmt = (n) => '#' + n;`) {
		t.Errorf("after the save: %+v", m2.Files["lib/fmt.js"])
	}
	for f, file := range m1.Files {
		if f != "lib/fmt.js" && m2.Files[f] != file {
			t.Errorf("%s changed hash though its bytes didn't", f)
		}
	}
}

// covers D349 — /components says what the app needs: native.pack once
// computed (listing never computes one), and the mobile key's usable part.
func TestNativePackComponents(t *testing.T) {
	s, _ := packServer(t)
	list := func() map[string]componentInfo {
		r := httptest.NewRequest("GET", "/api/xbin/components", nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true}))
		w := httptest.NewRecorder()
		s.apiComponents(w, r)
		var out []componentInfo
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		m := map[string]componentInfo{}
		for _, c := range out {
			m[c.Path] = c
		}
		return m
	}
	c := list()["apps/shop"]
	if c.Native == nil || c.Native.Pack != "" {
		t.Fatalf("before any pack: %+v", c.Native)
	}
	if c.Mobile == nil || c.Mobile.Screen != "native/card.js" || c.Mobile.Card.Span != 2 || len(c.Mobile.Screens) != 1 {
		t.Errorf("mobile: %+v", c.Mobile)
	}
	_, m := getPack(t, s, "/c/apps/shop/?native=pack", auth.Principal{Owner: true}, nil)
	if got := list()["apps/shop"].Native.Pack; got != m.Pack {
		t.Errorf("native.pack after computing = %q, want %q", got, m.Pack)
	}
	if list()["apps/web"].Mobile != nil {
		t.Error("a tile without the key lists mobile")
	}
}

// covers D349 — GET /native/packs: several tiles in one request, each as
// its /c/ plane answers the caller.
func TestNativePacksAPI(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	writeWS(t, w.root, map[string]string{"apps/a/native.js": `import './app.js';`, "apps/b/native.js": `export default 1;`})
	if err := w.s.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	w.s.WebFS = os.DirFS(webDir())
	rec := w.do("/api/xbin/native/packs?tiles=apps/a,apps/b,apps/secret,apps/raw,apps/nope", w.session("ana"))
	var out struct {
		Packs  map[string]string
		Errors map[string]struct {
			Status int
			Error  string
		}
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("packs: %d %s", rec.Code, rec.Body.String())
	}
	if len(out.Packs["apps/a"]) != 64 || len(out.Packs["apps/b"]) != 64 {
		t.Errorf("packs: %v", out.Packs)
	}
	if e := out.Errors["apps/secret"]; e.Status != 403 {
		t.Errorf("an unreadable tile: %+v", e)
	}
	if e := out.Errors["apps/raw"]; e.Status != 404 {
		t.Errorf("a tile with no native entry: %+v", e)
	}
	if _, ok := out.Errors["apps/nope"]; !ok {
		t.Errorf("a missing tile: %v", out.Errors)
	}
	// the same as each tile's own route answers
	one := w.do("/c/apps/a/?native=pack", w.session("ana"))
	if one.Header().Get(NativePackHeader) != out.Packs["apps/a"] {
		t.Errorf("the multi-tile answer %q differs from the tile's own %q", out.Packs["apps/a"], one.Header().Get(NativePackHeader))
	}
	if rec := w.do("/api/xbin/native/packs", w.session("ana")); rec.Code != 400 {
		t.Errorf("no tiles: %d", rec.Code)
	}
	many := make([]string, 65)
	for i := range many {
		many[i] = fmt.Sprintf("apps/t%d", i)
	}
	if rec := w.do("/api/xbin/native/packs?tiles="+strings.Join(many, ","), w.session("ana")); rec.Code != 400 {
		t.Errorf("65 tiles: %d", rec.Code)
	}
}

// covers D349 — the strict asset modes: the pack route and by-hash files
// work on every plane; the asset-token plane (tokens) takes ?h= too, kept
// nowhere (no-store), and a tile's own origin likewise.
func TestNativePackAssetModes(t *testing.T) {
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens, TileAssetsOrigins} {
		t.Run(mode, func(t *testing.T) {
			w := newAssetWS(t, mode)
			writeWS(t, w.root, map[string]string{"apps/a/native.js": `import './app.js';`})
			if err := w.s.Reg.Rescan(); err != nil {
				t.Fatal(err)
			}
			w.s.WebFS = os.DirFS(webDir())
			rec := w.do("/c/apps/a/?native=pack", w.session("ana"))
			var m nativepack.Manifest
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &m) != nil {
				t.Fatalf("pack: %d %s", rec.Code, rec.Body.String())
			}
			if m.Files["app.js"].H != sha(`import './dep.js';`) || m.Files["dep.js"].H == "" {
				t.Errorf("files: %+v", m.Files)
			}
			if mode == TileAssetsTokens {
				doc := w.do("/c/apps/a/", w.session("ana")).Body.String()
				sm := baseHref.FindStringSubmatch(doc)
				if sm == nil {
					t.Fatalf("no asset base:\n%s", doc)
				}
				r := w.do("/c/~"+sm[1]+"/apps/a/app.js?h="+m.Files["app.js"].H, subresource...)
				if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("asset plane by hash: %d %v", r.Code, r.Header())
				}
				if r := w.do("/c/~"+sm[1]+"/apps/a/app.js?h="+sha("x"), subresource...); r.Code != 409 {
					t.Errorf("asset plane wrong hash: %d", r.Code)
				}
			}
		})
	}
}

// covers D349 — a deployment's pack is its own code's: /c/<tile>+<name>/
// ?native=pack, gated as that deployment's documents.
func TestNativePackDeployment(t *testing.T) {
	w := newDepWS(t, TileAssetsLegacy)
	w.s.WebFS = os.DirFS(webDir())
	wes := w.session("wes")
	rec := w.do("/c/apps/a+dev/?native=pack", wes)
	var m nativepack.Manifest
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &m) != nil {
		t.Fatalf("dev's pack: %d %s", rec.Code, rec.Body.String())
	}
	if m.Files["native.js"].H != sha(devFiles["native.js"]) {
		t.Errorf("dev's pack files: %+v", m.Files)
	}
	if doc := w.do("/c/apps/a+dev/?native=1", wes); doc.Header().Get(NativePackHeader) != m.Pack {
		t.Errorf("dev document's pack %q, want %q", doc.Header().Get(NativePackHeader), m.Pack)
	}
	if r := w.do("/c/apps/a+dev/native.js?h="+m.Files["native.js"].H, wes); r.Code != 200 || r.Body.String() != devFiles["native.js"] {
		t.Errorf("dev file by hash: %d %q", r.Code, r.Body.String())
	}
	if r := w.do("/c/apps/a/?native=pack", wes); r.Code != 404 {
		t.Errorf("main has no native entry: %d", r.Code)
	}
	// someone who may not open dev (read only on the tile) gets dev's refusal
	writeWS(t, w.root, map[string]string{})
	if _, err := w.st.Upsert(users.User{ID: "rae", Role: users.RoleUser, Tiles: map[string]string{"apps/a": users.LevelRead}}, "password1"); err != nil {
		t.Fatal(err)
	}
	if r := w.do("/c/apps/a+dev/?native=pack", w.session("rae")); r.Code == 200 {
		t.Errorf("a reader got dev's pack: %d", r.Code)
	}
	var ps struct{ Packs, Errors map[string]any }
	r := w.do("/api/xbin/native/packs?tiles=apps/a%2Bdev", wes)
	if json.Unmarshal(r.Body.Bytes(), &ps); ps.Packs["apps/a+dev"] != m.Pack {
		t.Errorf("packs for apps/a+dev: %s", r.Body.String())
	}
	_ = http.StatusOK
}

// oldNativeRuntimeDoc is nativeRuntimeDoc as it was before D348 (commit
// b7a1175e2), frozen: the golden a tile without a card entry is held to.
func oldNativeRuntimeDoc(compPath, inject, entry string, preview bool) string {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html><head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>%s (native)</title>", htmlEscape(compPath))
	b.WriteString(inject)
	b.WriteString("<meta name=\"xbin-native\" content=\"1\">\n")
	if preview {
		b.WriteString("<meta name=\"xbin-native-preview\" content=\"1\">\n")
	}
	spec, _ := json.Marshal("./" + entry)
	b.WriteString("<script type=\"module\">\nimport { boot } from '/vendor/xb-native.js';\n")
	if preview {
		b.WriteString("try { await import('/vendor/xb/preview-host.js'); } catch (e) { console.warn('[xbin] native preview host unavailable:', e); }\n")
	}
	fmt.Fprintf(&b, "await boot(%s);\n</script>\n</head><body></body></html>\n", spec)
	return b.String()
}

// covers D348 — the runtime document of a tile without a card entry is
// byte for byte what it was (the frozen golden above, for every shape),
// and through the route too: only the X-XBin-Native-Pack header is new.
func TestNativeRuntimeDocGolden(t *testing.T) {
	for _, tc := range []struct {
		path, entry string
		preview     bool
	}{{"apps/one", "native.js", false}, {"apps/one", "native.js", true}, {"apps/x<y", "mobile/main.mjs", false}} {
		inject := "\n<script type=\"importmap\">{}</script>\n"
		if got, want := nativeRuntimeDoc(tc.path, inject, tc.entry, "", tc.preview), oldNativeRuntimeDoc(tc.path, inject, tc.entry, tc.preview); got != want {
			t.Errorf("%+v:\n got %q\nwant %q", tc, got, want)
		}
	}
	s, _ := packServer(t)
	owner := auth.Principal{Owner: true}
	w := serveAs(s, "GET", "/c/apps/one/?native=1", owner, nil)
	comp := mustComp(t, s, "apps/one")
	body := w.Body.String()
	head := s.headInjection(httptest.NewRequest("GET", "/c/apps/one/?native=1", nil), comp, comp.Path, nil)
	// the frame token is minted per request: compare with it masked
	mask := func(s string) string {
		i := strings.Index(s, `name="xbin-frame-token" content="`)
		if i < 0 {
			return s
		}
		j := strings.Index(s[i+33:], `"`)
		return s[:i+33] + "TOKEN" + s[i+33+j:]
	}
	if want := oldNativeRuntimeDoc("apps/one", head, "native.js", false); mask(body) != mask(want) {
		t.Errorf("the document through the route changed:\n got %q\nwant %q", mask(body), mask(want))
	}
}

// covers D350's second round — a card entry without a native entry: the
// tile's UI is its web page; its runtime document boots the card entry
// alone (boot(null, {screen})), its pack is the card entry and its imports,
// and /components lists no native entry (an app opens its web page) but
// the card entry and its inner screens.
func TestNativeCardOnlyTile(t *testing.T) {
	s, _ := packServer(t)
	owner := auth.Principal{Owner: true}
	doc := serveAs(s, "GET", "/c/apps/page/?native=1", owner, nil)
	if doc.Code != 200 || !strings.Contains(doc.Body.String(), `await boot(null, {"screen":"./card.js"});`) {
		t.Fatalf("card-only runtime document: %d\n%s", doc.Code, doc.Body.String())
	}
	w, m := getPack(t, s, "/c/apps/page/?native=pack", owner, nil)
	if m == nil {
		t.Fatalf("card-only pack: %d %s", w.Code, w.Body.String())
	}
	if m.Entry != "" || m.Screen != "card.js" || len(m.Files) != 2 || m.Files["words.js"].H != sha(packTiles["apps/page/words.js"]) {
		t.Errorf("card-only pack: %+v", m)
	}
	if doc.Header().Get(NativePackHeader) != m.Pack {
		t.Errorf("document pack header %q, want %q", doc.Header().Get(NativePackHeader), m.Pack)
	}
	c, ok := s.Reg.Component("apps/page")
	if !ok {
		t.Fatal("no apps/page")
	}
	if s.nativeOf(c) != nil || c.Mobile == nil || c.Mobile.Screen != "card.js" || len(c.Mobile.Screens) != 1 || c.Mobile.Problem != "" {
		t.Errorf("listing: native %+v mobile %+v", s.nativeOf(c), c.Mobile)
	}
	// a web-only tile without a card entry still has no runtime document
	if w := serveAs(s, "GET", "/c/apps/web/?native=1", owner, nil); w.Code != 404 {
		t.Errorf("a web tile's runtime document: %d", w.Code)
	}
}
