package confine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D257 (fix round, found with the siblings merged) — without
// isolation a run has no sandbox, but a working directory named with the
// root it lies in is still the directory at that path and never what a
// link on the path leads to: it is opened from the root without following
// one, and the tool works in what was opened. (A direct run changed into
// its directory by the path: git init for a tile whose directory had just
// become a link made a repository where the link led — the clone race of
// the broker's own tests, in data/.)
func TestDirectRunNeverFollowsALinkFromItsRoot(t *testing.T) {
	Configure("")
	ws := t.TempDir()
	for _, d := range []string{"apps/p/real/data", "data"} {
		if err := os.MkdirAll(filepath.Join(ws, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run := func(root, dir string) (string, error) {
		res, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c", "pwd -P && : > made-here"}, Root: root, Dir: dir})
		return strings.TrimSpace(string(res.Stdout)), err
	}
	real := filepath.Join(ws, "apps", "p", "real", "data")
	if out, err := run(ws, real); err != nil || out != real {
		t.Fatalf("a directory of the tile's own: %q %v, want the run in %s", out, err, real)
	}
	if _, err := os.Lstat(filepath.Join(real, "made-here")); err != nil {
		t.Errorf("the run did not work in its directory: %v", err)
	}
	// the workspace root itself, and a root reached through a link
	if out, err := run(ws, ws); err != nil || out != ws {
		t.Errorf("the root itself: %q %v", out, err)
	}
	via := filepath.Join(t.TempDir(), "ws")
	if err := os.Symlink(ws, via); err != nil {
		t.Fatal(err)
	}
	if out, err := run(via, filepath.Join(via, "apps", "p", "real")); err != nil || out != filepath.Join(ws, "apps", "p", "real") {
		t.Errorf("a root reached through a link: %q %v", out, err)
	}

	// apps/p/x → the workspace root: apps/p/x/data is xbind's data/
	if err := os.Symlink(ws, filepath.Join(ws, "apps", "p", "x")); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"a link above the directory": filepath.Join(ws, "apps", "p", "x", "data"), "the directory itself a link": filepath.Join(ws, "apps", "p", "x")} {
		out, err := run(ws, dir)
		if err == nil || !strings.Contains(err.Error(), filepath.Join(ws, "apps", "p", "x")) {
			t.Errorf("%s: the run was not refused naming the link (%q %v)", name, out, err)
		}
	}
	for _, p := range []string{"data/made-here", "made-here"} {
		if _, err := os.Lstat(filepath.Join(ws, p)); err == nil && p != "made-here" {
			t.Errorf("the run worked where the link led: %s was made", p)
		}
	}
	if out, err := run(ws, filepath.Join(filepath.Dir(ws), "elsewhere")); err == nil {
		t.Errorf("a directory outside its root ran: %q", out)
	}
	// without a root the directory is as it is named (a path of xbind's own)
	if res, err := Run(context.Background(), Cmd{Argv: []string{"pwd", "-P"}, Dir: filepath.Join(ws, "apps", "p", "x", "data")}); err != nil || strings.TrimSpace(string(res.Stdout)) != filepath.Join(ws, "data") { // bind-ok: a test's own tree
		t.Errorf("a plain Dir: %q %v", res.Stdout, err)
	}
}
