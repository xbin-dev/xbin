package util

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// covers D423 — TileAPIPath answers as web/xb/tile-resource.js's apiPath and
// XbinCore's TileResource do: their vectors (hack/xb-tile-resource.test.mjs,
// TileResourceTests), and every `call` of native/spec/action-vectors.json.
func TestTileAPIPath(t *testing.T) {
	for _, c := range []struct{ ref, tile, want string }{
		{"/api/agent/ask/upload?draft=k-1_x&name=a", "agent", "/api/agent/ask/upload?draft=k-1_x&name=a"},
		{"upload", "apps/x", "/api/apps/x/upload"},
		{"/upload", "apps/x", "/api/apps/x/upload"},
		{"/c/x", "apps/x", "/api/apps/x/c/x"},
		{"/api/apps/x", "apps/x", "/api/apps/x"},
		{"/api/apps/x/", "apps/x", "/api/apps/x/"},
		{"?q=1", "apps/x", "/api/apps/x/?q=1"},
		{".", "apps/x", "/api/apps/x/"},
		{"up", "apps/my tile", "/api/apps/my%20tile/up"},
		{"/api/apps/my%20tile/up", "apps/my tile", "/api/apps/my%20tile/up"},
		{"dir/é x?n=a b&m=%41", "t", "/api/t/dir/%C3%A9%20x?n=a%20b&m=%41"},
		{"up#frag", "t", "/api/t/up"},
		{"items?id=3&frame=abc", "apps/x", "/api/apps/x/items?id=3"},
		{"items?fr%61me=abc&%66rame=1", "apps/x", "/api/apps/x/items"},
		{" \tup ", "t", "/api/t/up"},
	} {
		if got, ok := TileAPIPath(c.ref, c.tile, nil); !ok || got != c.want {
			t.Errorf("TileAPIPath(%q, %q) = %q, %v; want %q", c.ref, c.tile, got, ok, c.want)
		}
	}
	for _, ref := range []string{
		"/api/other/x", "/api/agent2/x", "/api/xbin/frame-token", "/api/xbin/delegate/requests/r1/approve",
		"/api/agent/../other/x", "/api/agent/%2e%2e/other", "/api/agent/%2E./other", "/api/agent/a%2fb", "/api/agent/a%5cb",
		"../other/x", "./../x", "a/../../b", "a/./b", "a/%2e/b", "%2e%2e/%2e%2e/xbin/whoami",
		"https://evil.example/x", "http:x", "javascript:alert(1)", "data:text/plain,x", "a:b",
		"//evil.example/x", `\\evil\x`, `/api/agent\..\x`, "/api//agent/x", "up//x", "/api/agent/%zz", "/api/agent/%ff",
		"up\nx", "up\x7f", "up%0ax", "", "/api", "/api/", "/%61pi/other/x",
		"/api/agent+dev/x", "/api/agent%2Bdev/x", // a deployment of the tile's
	} {
		if got, ok := TileAPIPath(ref, "agent", nil); ok {
			t.Errorf("TileAPIPath(%q) = %q, want refused", ref, got)
		}
	}
	for _, tile := range []string{"xbin", "xbin/x", "xbin/wsagent", "", "a/../b", "/a", "a/"} {
		if got, ok := TileAPIPath("up", tile, []string{tile}); ok {
			t.Errorf("tile %q: %q, want refused", tile, got)
		}
	}
	// a nested tile's API is that tile's, however the path is written
	known := []string{"apps/x", "apps/x/admin", "apps/x/a/b", "apps/xy"}
	for ref, ok := range map[string]bool{"admin": false, "admin/x": false, "/api/apps/x/%61dmin/x": false, "admin?x=1": false, "a/b/c": false,
		"a/c": true, "a": true, "administer": true} {
		if got, is := TileAPIPath(ref, "apps/x", known); is != ok {
			t.Errorf("nested: %q → %q, %v", ref, got, is)
		}
	}
}

func TestTileAPIPathActionVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "native", "spec", "action-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Self    string
		Actions []struct {
			About  string
			Action json.RawMessage
			Known  []string
			OK     struct{ Path string }
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range v.Actions {
		var act struct {
			Call *struct{ Method, Path string }
		}
		if json.Unmarshal(a.Action, &act) != nil || act.Call == nil || act.Call.Path == "" || act.Call.Method == "GET" || a.About == "an unknown then" {
			continue // refused for something else than its path
		}
		n++
		if got, ok := TileAPIPath(act.Call.Path, v.Self, a.Known); got != a.OK.Path || ok != (a.OK.Path != "") {
			t.Errorf("%s: %q → %q, %v; want %q", a.About, act.Call.Path, got, ok, a.OK.Path)
		}
	}
	if n < 12 {
		t.Fatalf("only %d calls among the vectors", n)
	}
}
