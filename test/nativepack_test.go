//go:build integration

package test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/test/portlease"
)

// shopBackend answers its orders under an ETag (xbin.JSONETag) and says
// when they change (xbin.TileChanged): the SDK's two helpers, through the
// real proxy and route.
const shopBackend = `package main

import (
	"net/http"
	"sync"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	var mu sync.Mutex
	orders := []string{"first"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		xbin.JSONETag(w, r, map[string]any{"orders": orders})
	})
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		orders = append(orders, "another")
		mu.Unlock()
		if err := xbin.TileChanged(r.Context(), "orders"); err != nil {
			xbin.WriteError(w, 500, err.Error())
			return
		}
		xbin.WriteJSON(w, 200, map[string]bool{"ok": true})
	})
	xbin.Serve(mux)
}
`

type packManifest struct {
	V     int    `json:"v"`
	Pack  string `json:"pack"`
	Files map[string]struct {
		H    string `json:"h"`
		Size int64  `json:"size"`
	} `json:"files"`
	Vendor map[string]struct {
		H string `json:"h"`
	} `json:"vendor"`
	Screen string `json:"screen"`
}

func sha256hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// covers D348 D349 — through a real xbind: a tile with a multi-file native
// view and a "mobile" card is served as a pack; an app-like client keeps
// every file by hash; the tile is edited and served as a new pack, and the
// client fetches only the changed files (the old hash of a changed file is
// a 409); the runtime document of a tile without the key keeps its shape;
// the backend's JSONETag answers pass the proxy as 304s; tile-changed from
// the backend (xbin.TileChanged) reaches a subscriber who can read the tile
// and not one who cannot.
func TestNativePackAndChanged(t *testing.T) {
	dir := t.TempDir()
	nws := filepath.Join(dir, "ws")
	addr := portlease.Addr(t)
	base := "http://" + addr
	cmd := exec.Command(xbindBin, "--workspace", nws, "--listen", addr, "--insecure-vault")
	cmd.Env = append(os.Environ(), "XBIN_SDK_PATH="+filepath.Join(repo, "sdk"))
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	startDaemon(t, cmd, nws)
	if !waitFor(func() bool {
		r, err := http.Get(base + "/healthz")
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	}, 15*time.Second) {
		t.Fatalf("xbind never healthy: %s", logs.String())
	}
	tok := strings.TrimSpace(mustReadFile(t, filepath.Join(nws, ".xbin", "token")))

	write := func(rel, body string) {
		p := filepath.Join(nws, filepath.FromSlash(rel))
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte(body), 0o644))
	}
	write("apps/shop/xbin.json", `{"runtime": "go", "expose": {"roles": {"reader": "read orders"}},
		"mobile": {"screen": "./native/card.js", "card": {"span": 2, "rows": 3}, "screens": [{"route": "orders", "title": "Orders"}], "files": ["data/"]}}`)
	write("apps/shop/go.mod", "module shop\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n")
	write("apps/shop/backend/main.go", shopBackend)
	write("apps/shop/index.html", `<!doctype html><html><head></head><body>shop</body></html>`)
	write("apps/shop/native.js", "import { html, render } from '/vendor/xb-native.js';\nimport { title } from './model.js';\nrender(html`<screen title=${title}/>`);\n")
	write("apps/shop/model.js", "import { fmt } from './lib/fmt.js';\nexport const title = fmt('Shop');\n")
	write("apps/shop/lib/fmt.js", "export const fmt = (s) => s;\n")
	write("apps/shop/native/card.js", "import { title } from '../model.js';\nexport const card = title;\n")
	write("apps/shop/data/prices.json", `{"a": 1}`)
	write("apps/plain/xbin.json", `{}`)
	write("apps/plain/native.js", "export default 1;\n")

	call := func(method, path string, hdr map[string]string, cookie *http.Cookie, body string) (int, http.Header, []byte) {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		rq, _ := http.NewRequest(method, base+path, rd)
		if cookie != nil {
			rq.AddCookie(cookie)
		} else {
			rq.Header.Set("Authorization", "Bearer "+tok)
		}
		if body != "" {
			rq.Header.Set("Content-Type", "application/json")
		}
		for k, v := range hdr {
			rq.Header.Set(k, v)
		}
		r, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, r.Header, b
	}
	for _, u := range []string{`{"id":"rita","role":"user","tiles":{"apps/shop":"read","apps/plain":"read"},"password":"rita-pw-1"}`, `{"id":"sam","role":"user","password":"sam-pw-22"}`} {
		if c, _, b := call("POST", "/api/xbin/users", nil, nil, u); c != 200 {
			t.Fatalf("create user: %d %s", c, b)
		}
	}
	login := func(user, pass string) *http.Cookie {
		rq, _ := http.NewRequest("POST", base+"/login", strings.NewReader("username="+user+"&password="+pass))
		rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := cl.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		for _, c := range r.Cookies() {
			if c.Name == "xbin_session" && c.Value != "" {
				return c
			}
		}
		t.Fatalf("login %s: %d", user, r.StatusCode)
		return nil
	}
	rita, sam := login("rita", "rita-pw-1"), login("sam", "sam-pw-22")

	// the pack, as the app sees it (rita's session)
	pack := func() packManifest {
		t.Helper()
		var m packManifest
		if !waitFor(func() bool {
			c, _, b := call("GET", "/c/apps/shop/?native=pack", nil, rita, "")
			return c == 200 && json.Unmarshal(b, &m) == nil && m.Files["native/card.js"].H != ""
		}, 20*time.Second) {
			t.Fatalf("no pack for apps/shop: %s", logs.String())
		}
		return m
	}
	a := pack()
	for _, f := range []string{"native.js", "model.js", "lib/fmt.js", "native/card.js", "data/prices.json"} {
		if a.Files[f].H == "" {
			t.Errorf("pack lacks %s: %+v", f, a.Files)
		}
	}
	if a.Vendor["/vendor/xb-native.js"].H == "" || a.Screen != "native/card.js" {
		t.Errorf("pack: vendor %v screen %q", a.Vendor, a.Screen)
	}
	c, h, doc := call("GET", "/c/apps/shop/?native=1", nil, rita, "")
	if c != 200 || h.Get("X-XBin-Native-Pack") != a.Pack || !strings.Contains(string(doc), `await boot("./native.js", {"screen":"./native/card.js"});`) {
		t.Fatalf("runtime document: %d pack %q\n%s", c, h.Get("X-XBin-Native-Pack"), doc)
	}

	// an app-like client: every file by hash, each verified
	store := map[string][]byte{}
	fetchFile := func(rel, hash string) int {
		c, h, b := call("GET", "/c/apps/shop/"+rel+"?h="+hash, nil, rita, "")
		if c == 200 {
			if sha256hex(b) != hash || !strings.Contains(h.Get("Cache-Control"), "immutable") {
				t.Errorf("%s by hash: bytes %s, cache %q", rel, sha256hex(b), h.Get("Cache-Control"))
			}
			store[hash] = b
		}
		return c
	}
	for rel, f := range a.Files {
		if c := fetchFile(rel, f.H); c != 200 {
			t.Errorf("%s by hash: %d", rel, c)
		}
	}
	for v, f := range a.Vendor {
		c, _, b := call("GET", v+"?h="+f.H, nil, rita, "")
		if c != 200 || sha256hex(b) != f.H {
			t.Errorf("%s by hash: %d", v, c)
		}
	}
	// the multi-tile route agrees
	var ps struct{ Packs map[string]string }
	if c, _, b := call("GET", "/api/xbin/native/packs?tiles=apps/shop,apps/plain", nil, rita, ""); c != 200 || json.Unmarshal(b, &ps) != nil || ps.Packs["apps/shop"] != a.Pack || ps.Packs["apps/plain"] == "" {
		t.Errorf("native/packs: %d %s", c, b)
	}

	// edit one shared module: a new pack, which differs in that file alone
	write("apps/shop/lib/fmt.js", "export const fmt = (s) => s.toUpperCase();\n")
	var b2 packManifest
	if !waitFor(func() bool { b2 = pack(); return b2.Pack != a.Pack }, 20*time.Second) {
		t.Fatalf("the pack never changed after the edit: %s", logs.String())
	}
	var changed []string
	for rel, f := range b2.Files {
		if _, have := store[f.H]; !have {
			changed = append(changed, rel)
		}
	}
	if strings.Join(changed, ",") != "lib/fmt.js" {
		t.Errorf("files the client must fetch after the edit: %v, want only lib/fmt.js", changed)
	}
	for _, rel := range changed {
		if c := fetchFile(rel, b2.Files[rel].H); c != 200 {
			t.Errorf("the changed %s by its new hash: %d", rel, c)
		}
	}
	if c := fetchFile("lib/fmt.js", a.Files["lib/fmt.js"].H); c != http.StatusConflict {
		t.Errorf("the changed file by its old hash: %d, want 409", c)
	}

	// a tile without the key: the document it always had
	c, h, plain := call("GET", "/c/apps/plain/?native=1", nil, rita, "")
	if c != 200 || !strings.HasSuffix(string(plain), "<script type=\"module\">\nimport { boot } from '/vendor/xb-native.js';\nawait boot(\"./native.js\");\n</script>\n</head><body></body></html>\n") ||
		strings.Contains(string(plain), "screen") || h.Get("X-XBin-Native-Pack") == "" {
		t.Errorf("plain runtime document: %d %q\n%s", c, h.Get("X-XBin-Native-Pack"), plain)
	}

	// the backend: JSONETag through the proxy (as the owner: the tile's API
	// takes a role grant, which a person's read level is not)
	var etag, last string
	if !waitFor(func() bool {
		c, h, b := call("GET", "/api/apps/shop/orders", nil, nil, "")
		etag, last = h.Get("ETag"), fmt.Sprintf("%d %s", c, b)
		return c == 200 && etag != ""
	}, 180*time.Second) {
		_, _, lg := call("GET", "/api/xbin/logs?component=apps/shop", nil, nil, "")
		t.Fatalf("shop backend never answered with an ETag: last %s; its log %s\n%s", last, lg, logs.String())
	}
	if c, _, b := call("GET", "/api/apps/shop/orders", map[string]string{"If-None-Match": etag}, nil, ""); c != http.StatusNotModified || len(b) != 0 {
		t.Errorf("If-None-Match through the proxy: %d %q", c, b)
	}

	// tile-changed: rita (reads the tile) hears it, sam (doesn't) never does
	dial := func(cookie *http.Cookie) *websocket.Conn {
		hd := http.Header{}
		hd.Set("Cookie", cookie.String())
		hd.Set("Origin", base)
		conn, resp, err := websocket.DefaultDialer.Dial("ws://"+addr+"/ws/events", hd)
		if err != nil {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			t.Fatalf("/ws/events: %v (%d)", err, code)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	ritaWS, samWS := dial(rita), dial(sam)
	heard := func(conn *websocket.Conn, within time.Duration) (map[string]any, bool) {
		deadline := time.Now().Add(within)
		for {
			_ = conn.SetReadDeadline(deadline)
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return nil, false
			}
			var e map[string]any
			if json.Unmarshal(msg, &e) == nil && e["type"] == "tile-changed" {
				return e, true
			}
		}
	}
	time.Sleep(200 * time.Millisecond) // the sockets are subscribed
	if c, _, b := call("POST", "/api/apps/shop/orders", nil, nil, "{}"); c != 200 {
		t.Fatalf("POST orders: %d %s", c, b)
	}
	e, ok := heard(ritaWS, 10*time.Second)
	if !ok || e["component"] != "apps/shop" || !strings.Contains(mustJSONString(e["data"]), `"keys":["orders"]`) {
		t.Fatalf("rita's tile-changed: %v %v", ok, e)
	}
	if e, ok := heard(samWS, 2*time.Second); ok {
		t.Errorf("sam, who can't read the tile, heard %v", e)
	}
	// and the changed answer has a new ETag
	if c, h, _ := call("GET", "/api/apps/shop/orders", map[string]string{"If-None-Match": etag}, nil, ""); c != 200 || h.Get("ETag") == etag {
		t.Errorf("after the change: %d %q", c, h.Get("ETag"))
	}
}

func mustJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
