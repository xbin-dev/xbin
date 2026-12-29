package assetscan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// covers L2 (sweep 2026-11-27) — `bx fix assets --write` writes inside the
// tile whatever its writers swap meanwhile: a directory on a planned file's
// path replaced by a link to one outside the tile holding the same file
// gets nothing written through it (the outside file stays, no temp file is
// left there), and a planned file replaced by a link is refused. Unswapped,
// the plan is written with the file's mode kept.
func TestApplyWritesOnlyInsideTheTile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "apps", "t")
	outside := filepath.Join(root, "outside")
	page := `<!doctype html><html><head></head><body><img src="/c/apps/t/img/a.png"></body></html>`
	for _, d := range []string{filepath.Join(dir, "sub"), filepath.Join(dir, "img"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(dir, "sub", "p.html"), filepath.Join(outside, "p.html"), filepath.Join(dir, "q.html")} {
		if err := os.WriteFile(p, []byte(page), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	changes, _, err := Plan(dir, "apps/t", Options{Root: root})
	if err != nil || len(changes) != 2 {
		t.Fatalf("plan: %d changes, %v", len(changes), err)
	}
	// the writer swaps sub/ for a link to outside/
	if err := os.Rename(filepath.Join(dir, "sub"), filepath.Join(dir, "sub.real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		err := Apply(dir, []Change{c})
		switch c.File {
		case "sub/p.html":
			if err == nil {
				t.Error("a write through a swapped directory succeeded")
			}
		case "q.html":
			if err != nil {
				t.Errorf("q.html: %v", err)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "p.html")); string(b) != page {
		t.Fatalf("the file outside the tile was written: %q", b)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 1 {
		t.Fatalf("something was made outside the tile: %v", ents)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "q.html"))
	fi, _ := os.Stat(filepath.Join(dir, "q.html"))
	if !strings.Contains(string(b), `src="img/a.png"`) || fi.Mode().Perm() != 0o640 {
		t.Fatalf("q.html: %q %v", b, fi.Mode())
	}
	// a planned file that became a link: refused
	if err := os.Remove(filepath.Join(dir, "q.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "p.html"), filepath.Join(dir, "q.html")); err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if c.File == "q.html" {
			if err := Apply(dir, []Change{c}); err == nil {
				t.Error("a write through a link at the file's name succeeded")
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "p.html")); string(b) != page {
		t.Fatalf("the file outside the tile was written through the link: %q", b)
	}
}

// A file its writers save in the moment the fixed one takes its place keeps
// what they saved, and the fix says that it changed.
func TestApplyKeepsASaveInTheLastMoment(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "apps", "t")
	p := filepath.Join(dir, "p.html")
	page := `<!doctype html><html><head></head><body><img src="/c/apps/t/img/a.png"></body></html>`
	if err := os.MkdirAll(filepath.Join(dir, "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(page), 0o640); err != nil {
		t.Fatal(err)
	}
	changes, _, err := Plan(dir, "apps/t", Options{Root: root})
	if err != nil || len(changes) != 1 {
		t.Fatalf("plan: %d changes, %v", len(changes), err)
	}
	defer fsutil.SetSwapHookForTests(func(step string) {
		if step == fsutil.StepChecked {
			if err := os.WriteFile(p+".new", []byte("saved"), 0o640); err != nil {
				t.Error(err)
			}
			if err := os.Rename(p+".new", p); err != nil {
				t.Error(err)
			}
		}
	})()
	if err := Apply(dir, changes); err == nil || !strings.Contains(err.Error(), "p.html changed since it was scanned; run again") {
		t.Errorf("the fix answered %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "saved" {
		t.Errorf("the save was lost: %q", b)
	}
}
