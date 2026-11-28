package scaffold

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// covers H2 (sweep 2026-11-27) — Create (bx new's local write, and the
// /create API's) follows no link: a link on the way to the component's
// directory refuses it and makes nothing where it points; a link at a
// file's name — to a file outside, to nothing, a directory link — is left
// as it is, never written through; and with a session flipping a name
// between nothing and a link while tiles are made, the file outside is
// never written.
func TestCreateFollowsNoLink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("VICTIM"), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		if b, _ := os.ReadFile(victim); string(b) != "VICTIM" {
			t.Fatalf("the file outside was written: %q", b)
		}
		if ents, _ := os.ReadDir(outside); len(ents) != 1 {
			t.Fatalf("something was made outside: %v", ents)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "apps", "gone")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"apps/gone", "apps/gone/sub"} {
		if _, err := Create(root, Options{Path: p, Runtime: "go", Expose: true}); err == nil {
			t.Errorf("Create(%s) through a link succeeded", p)
		}
	}
	check()

	dir := filepath.Join(root, "apps", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"index.html": victim, "go.mod": filepath.Join(outside, "created"), "backend": outside} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	files, err := Create(root, Options{Path: "apps/x", Runtime: "go", Expose: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 { // xbin.json, API.md
		t.Errorf("wrote %v, want xbin.json and API.md alone", files)
	}
	for _, name := range []string{"index.html", "go.mod", "backend"} {
		if fi, err := os.Lstat(filepath.Join(dir, name)); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s is no longer the link: %v %v", name, fi, err)
		}
	}
	check()

	for i := 0; i < 50; i++ {
		d := filepath.Join(root, "apps", "r", string(rune('a'+i%26))+string(rune('a'+i/26)))
		var stop atomic.Bool
		done := make(chan struct{})
		go func() {
			defer close(done)
			for !stop.Load() {
				for _, n := range []string{"xbin.json", "index.html", "go.mod"} {
					_ = os.Symlink(victim, filepath.Join(d, n))
					_ = os.Remove(filepath.Join(d, n))
				}
			}
		}()
		rel, _ := filepath.Rel(root, d)
		_, _ = Create(root, Options{Path: filepath.ToSlash(rel), Runtime: "go"})
		stop.Store(true)
		<-done
		check()
	}
}
