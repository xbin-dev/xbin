package assetscan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// covers F3 (review of the sweep fixes) — `bx fix assets` plans and writes
// through one handle on the tile's directory, opened from the workspace
// root without a link: the parent tile's writers swapping the nested
// tile's directory for a link between the plan and the write (to a
// directory holding a same-named file with the same content) get nothing
// written there; the rewrite lands in the directory that was scanned.
func TestPlanAndApplyNameOneDirectory(t *testing.T) {
	ws := t.TempDir()
	tile := filepath.Join(ws, "apps", "p", "n")
	other := filepath.Join(ws, "other")
	page := `<!doctype html><html><head></head><body><img src="/c/apps/p/n/img/a.png"></body></html>`
	for _, d := range []string{filepath.Join(tile, "img"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(tile, "p.html"), filepath.Join(other, "p.html")} {
		if err := os.WriteFile(p, []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := fsutil.OpenRootIn(ws, filepath.Join("apps", "p", "n"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	changes, _, err := PlanRoot(root, "apps/p/n", Options{Root: ws})
	if err != nil || len(changes) != 1 {
		t.Fatalf("plan: %d changes, %v", len(changes), err)
	}
	// the parent's writer: the nested tile's directory becomes a link
	if err := os.Rename(tile, tile+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, tile); err != nil {
		t.Fatal(err)
	}
	if err := ApplyRoot(root, changes); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "p.html")); string(b) != page {
		t.Fatalf("the file the link names was rewritten: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(tile+".real", "p.html")); !strings.Contains(string(b), `src="img/a.png"`) {
		t.Fatalf("the scanned directory's file: %q", b)
	}
	// and opened from the workspace root, the swapped directory is refused
	if _, err := fsutil.OpenRootIn(ws, filepath.Join("apps", "p", "n")); err == nil {
		t.Fatal("a nested tile's directory that is a link was opened")
	}
}
