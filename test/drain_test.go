//go:build integration

package test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// People press Save in a Go tile while somebody saves the tile's code: the
// new version takes over, and the old one still answers what it was asked
// (xbin.Serve). Each of those POSTs was a 502.
func TestAGoTileAnswersWhatItHoldsWhenItIsReplaced(t *testing.T) {
	release := filepath.Join(t.TempDir(), "release") // (no sandbox in this suite: both versions see the test's files)
	source := func(version string) string {
		return fmt.Sprintf(`package main

import (
	"fmt"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const version, release = %q, %q

func main() {
	var held atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, version) })
	mux.HandleFunc("GET /held", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, held.Load()) })
	mux.HandleFunc("POST /save", func(w http.ResponseWriter, r *http.Request) {
		held.Add(1)
		for { // until the test says so
			if _, err := os.Stat(release); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		fmt.Fprint(w, "saved by ", version)
	})
	xbin.Serve(mux)
}
`, version, release)
	}
	write(t, "apps/drain/xbin.json", `{"runtime":"go"}`)
	write(t, "apps/drain/go.mod", "module drain\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n")
	write(t, "apps/drain/backend/main.go", source("one"))
	says := func(path, want string) func() bool {
		return func() bool { c, b := get(t, "/api/apps/drain/"+path); return c == 200 && b == want }
	}
	if !waitFor(says("version", "one"), 180*time.Second) {
		t.Fatal("the tile never served")
	}
	const n = 8
	answers := make(chan string, n)
	for range n {
		go func() {
			c, b := req(t, "POST", "/api/apps/drain/save", "{}")
			answers <- fmt.Sprint(c, " ", b)
		}()
	}
	if !waitFor(says("held", fmt.Sprint(n)), 30*time.Second) {
		t.Fatal("the POSTs never reached the tile")
	}
	write(t, "apps/drain/backend/main.go", source("two"))
	if !waitFor(says("version", "two"), 180*time.Second) {
		t.Fatal("the new version never served")
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for range n {
		select {
		case a := <-answers:
			if a != "200 saved by one" {
				t.Errorf("a POST on its way: %s", a)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("a POST was never answered")
		}
	}
}
