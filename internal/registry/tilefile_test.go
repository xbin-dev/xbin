package registry

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// covers M1 (sweep 2026-11-27) — a rescan reads a tile's xbin.json and
// scope.json as the files at those names: a FIFO there never blocks it, a
// link to /dev/zero never grows it, a link to another tile's manifest (or
// out of the workspace) is never parsed, a 100 MiB file is never read
// whole, and a directory reads as no manifest (as before). Each answers
// within a bound, and the tile's manifest error says what was refused —
// never the content. An in-tree link (xbin.json → conf/xbin.json) is read,
// as a checkpoint's is.
func TestRescanReadsManifestsAsTheFilesThere(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("xbin.json", `{}`)
	write("apps/secret/xbin.json", `{"runtime":"node","exposes":{"leak-me-not":{"description":"x"}}}`)
	write("apps/secret/scope.json", `{"resources":{"secretdb":{"type":"sqlite"}}}`)
	write("apps/intree/conf/xbin.json", `{"runtime":"node"}`)
	write("apps/intree/index.html", `<p>`)
	write("apps/big/index.html", `<p>`)
	big, err := os.Create(filepath.Join(root, "apps", "big", "xbin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(100 << 20); err != nil {
		t.Fatal(err)
	}
	big.Close()
	plant := func(rel string, f func(p string) error) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := f(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"xbin.json", "scope.json"} {
		plant("apps/fifo-"+name+"/"+name, func(p string) error { return syscall.Mkfifo(p, 0o644) })
		plant("apps/zero-"+name+"/"+name, func(p string) error { return os.Symlink("/dev/zero", p) })
		plant("apps/other-"+name+"/"+name, func(p string) error { return os.Symlink("../secret/"+name, p) })
		plant("apps/dir-"+name+"/"+name+"/x", func(p string) error { return os.WriteFile(p, nil, 0o644) })
	}
	if err := os.Symlink("conf/xbin.json", filepath.Join(root, "apps", "intree", "xbin.json")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"apps/fifo-scope.json", "apps/zero-scope.json", "apps/other-scope.json", "apps/dir-scope.json"} {
		write(d+"/index.html", `<p>`) // a component, to carry the scope's error
	}

	done := make(chan *Registry, 1)
	go func() {
		reg, err := Open(root)
		if err != nil {
			t.Error(err)
		}
		done <- reg
	}()
	var reg *Registry
	select {
	case reg = <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the scan never returned (a FIFO, /dev/zero or a huge manifest held it)")
	}
	if reg == nil {
		t.FailNow()
	}
	errOf := func(p string) string {
		t.Helper()
		c, ok := reg.Component(p)
		if !ok {
			t.Fatalf("%s: not registered", p)
		}
		if strings.Contains(c.ManifestErr, "leak-me-not") || strings.Contains(c.ManifestErr, "secretdb") {
			t.Fatalf("%s: the manifest error quotes another tile's manifest: %q", p, c.ManifestErr)
		}
		return c.ManifestErr
	}
	for p, want := range map[string]string{
		"apps/fifo-xbin.json":   "xbin.json is not a regular file",
		"apps/zero-xbin.json":   "xbin.json leaves the tile through a symbolic link",
		"apps/other-xbin.json":  "xbin.json leaves the tile through a symbolic link",
		"apps/big":              "xbin.json is larger than",
		"apps/fifo-scope.json":  "scope.json is not a regular file",
		"apps/zero-scope.json":  "scope.json leaves the tile through a symbolic link",
		"apps/other-scope.json": "scope.json leaves the tile through a symbolic link",
	} {
		if got := errOf(p); !strings.Contains(got, want) {
			t.Errorf("%s: manifest error %q, want %q", p, got, want)
		}
		if c, _ := reg.Component(p); c.Manifest.Runtime != "" || len(c.Manifest.Exposes) != 0 {
			t.Errorf("%s: a manifest was parsed: %+v", p, c.Manifest)
		}
	}
	for _, p := range []string{"apps/other-scope.json", "apps/zero-scope.json"} {
		if sm := reg.Scopes()[p]; sm == nil || len(sm.Resources) != 0 {
			t.Errorf("%s: scope %+v, want a scope with nothing of another's", p, sm)
		}
	}
	if _, ok := reg.Component("apps/dir-xbin.json"); ok {
		t.Error("a directory named xbin.json made a component (it reads as no manifest)")
	}
	if got := errOf("apps/dir-scope.json"); got != "" {
		t.Errorf("a directory named scope.json: %q, want no error (no scope)", got)
	}
	if c, _ := reg.Component("apps/intree"); c.Manifest.Runtime != "node" || c.ManifestErr != "" {
		t.Errorf("an in-tree link: %+v %q, want its manifest read", c.Manifest, c.ManifestErr)
	}
	start := time.Now()
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("a rescan took %s", d)
	}
}
