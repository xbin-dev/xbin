package xbin

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TileChanged posts the tile's keys through the gateway with its token.
func TestTileChanged(t *testing.T) {
	sock := sockPath(t, "gw.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var bodies []map[string][]string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/xbin/tile-changed" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "bad route", 404)
			return
		}
		var b map[string][]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		if len(b["keys"]) > 32 {
			http.Error(w, `{"error":"keys: at most 32"}`, 400)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"queued":false}`))
	})}
	go srv.Serve(ln)
	defer srv.Close()
	t.Setenv("XBIN_GATEWAY", sock)
	t.Setenv("XBIN_TOKEN", "tok")
	clientOnce = sync.Once{}
	defer func() { clientOnce = sync.Once{} }()

	if err := TileChanged(context.Background(), "orders", "order/42"); err != nil {
		t.Fatal(err)
	}
	if err := TileChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := TileChanged(context.Background(), make([]string, 33)...); err == nil || !strings.Contains(err.Error(), "at most 32") {
		t.Fatalf("a refusal: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(bodies[0]["keys"], ",") != "orders,order/42" || bodies[1]["keys"] == nil || len(bodies[1]["keys"]) != 0 {
		t.Fatalf("bodies: %v", bodies)
	}
}

// JSONETag: a strong ETag of the bytes; If-None-Match naming it (strong,
// weak, in a list, or *) is a 304 with no body; a changed value a new tag;
// a POST never a 304.
func TestJSONETag(t *testing.T) {
	serve := func(method string, v any, inm string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/x", nil)
		if inm != "" {
			r.Header.Set("If-None-Match", inm)
		}
		w := httptest.NewRecorder()
		if _, err := JSONETag(w, r, v); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := serve("GET", map[string]int{"n": 1}, "")
	tag := w.Header().Get("ETag")
	if w.Code != 200 || w.Body.String() != "{\"n\":1}\n" || len(tag) != 34 || w.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("first: %d %q %q %v", w.Code, w.Body.String(), tag, w.Header())
	}
	for _, inm := range []string{tag, "W/" + tag, `"x", ` + tag, "*"} {
		if w := serve("GET", map[string]int{"n": 1}, inm); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
			t.Errorf("If-None-Match %s: %d %q", inm, w.Code, w.Body.String())
		}
	}
	if w := serve("GET", map[string]int{"n": 2}, tag); w.Code != 200 || w.Header().Get("ETag") == tag {
		t.Errorf("a changed value: %d %s", w.Code, w.Header().Get("ETag"))
	}
	if w := serve("POST", map[string]int{"n": 1}, tag); w.Code != 200 {
		t.Errorf("POST: %d", w.Code)
	}
	if w := serve("HEAD", map[string]int{"n": 1}, ""); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", w.Code, w.Body.String())
	}
}
