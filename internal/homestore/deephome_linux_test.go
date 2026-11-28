//go:build linux && integration

package homestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// deepHomeScript makes a chain of 20 directories of 250-character names
// (over 5 KiB of path) in /home/h, a file at its end with an attribute and
// the tree's latest time, and a hard link to it from the top.
const deepHomeScript = `
import os
fd = os.open("/home/h", os.O_RDONLY)
for i in range(20):
    os.mkdir("d" * 250, dir_fd=fd)
    n = os.open("d" * 250, os.O_RDONLY, dir_fd=fd)
    os.close(fd)
    fd = n
f = os.open("deep", os.O_WRONLY | os.O_CREAT, 0o644, dir_fd=fd)
os.write(f, b"deep file\n")
os.setxattr(f, "user.deep", b"an attribute deep down")
os.close(f)
os.link("deep", "/home/h/zz-link", src_dir_fd=fd)
os.utime("deep", (4102444800, 4102444800), dir_fd=fd)
print("deep ok")
`

// A HOME DEEPER THAN PATH_MAX — the copier walks one component at a time —
// is moved byte for byte, with a hard link from its top into the deep
// file, an attribute and the tree's latest time on it; and a copy killed
// part way resumes to the same digest. (The person's own home has no
// "left out": the copier itself must not fail on a long path.)
func TestMigrateDeepHome(t *testing.T) {
	w, o := migWorld(t, nil)
	for _, kill := range []bool{false, true} {
		id := "deep" + map[bool]string{false: "a", true: "b"}[kill]
		a := acct(id)
		home := filepath.Join(w.root, "homes", id)
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		out := w.runSpec(nil, func(s *sandbox.Spec) {
			s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h"})
			s.Entry, s.Argv = "/usr/bin/python3", []string{"python3", "-I", "-c", deepHomeScript}
		}, "")
		if !strings.Contains(out, "deep ok") {
			t.Fatalf("the fixture: %s", out)
		}
		sum := w.sumOf(o, home)
		if kill {
			w.s.toolEnv = []string{hometree.StopAfterEnv + "=5"}
			if out := w.migrate(a, o); out.Result != ResultMigrating {
				t.Fatalf("killed: %+v", out)
			}
			w.s.toolEnv = nil
		}
		out2 := w.migrate(a, o)
		if out2.Result != ResultEncrypted || out2.Digest != sum.Digest {
			t.Fatalf("a home deeper than PATH_MAX (killed %v): %+v", kill, out2)
		}
		if got := w.volumeSum(o, a); got.Digest != sum.Digest {
			t.Fatal("the volume's home is not the deep home")
		}
	}
}

// A migrating volume holds the home's copy alone (a migration moves the
// home alone): a drop that finds anything under vol/tiles refuses — that
// volume was a person's home.
func TestDropRefusesTileTrees(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.s.migrateHook = func(p string) error {
		if p == "copied" {
			return errors.New("stopped here (a test's hook)")
		}
		return nil
	}
	_, _ = w.s.Migrate(context.Background(), a, o)
	w.s.migrateHook = nil
	l, err := w.s.openMigration(a)
	if err != nil {
		t.Fatal(err)
	}
	vb, done, err := confine.MountedVolume(l, volMount, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"mkdir", "-p", volMount + "/tiles/hc_dddddddddddddddddddddddd/home"}, Binds: []sandbox.Bind{vb}, FSCaps: true}); err != nil {
		t.Fatal(err)
	}
	done()
	_ = l.Release()
	if _, err := w.s.DropMigration(context.Background(), a, o); !errors.Is(err, ErrNotMigrating) || !strings.Contains(err.Error(), "homes on tiles") {
		t.Fatalf("a drop of a volume with a tile tree: %v", err)
	}
	if st, _ := w.s.StateOf(a); st != StateMigrating {
		t.Fatalf("after the refused drop: %s", st)
	}
}
