package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// covers 08-data §8.3 — the walk of a view visits regular files and folders
// only, a folder before what is in it, each opened where it was listed: a
// symlink (to a file, to a folder, out of the tree) and a FIFO are passed
// over, never opened.
func TestWalkFollowsNothing(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	for p, body := range map[string]string{"a": "1", "d/b": "22", "d/e/c": "333", "d.x": "4444", "skip/s": "5"} {
		p = filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "out")),
		os.Symlink("d", filepath.Join(root, "dlink")), os.Symlink("a", filepath.Join(root, "alink")),
		syscall.Mkfifo(filepath.Join(root, "d", "pipe"), 0o600)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	top, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer top.Close()
	var got []string
	err = Walk(top, func(rel string) bool { return rel == "skip" }, func(rel string, f *os.File, isDir bool) error {
		if isDir {
			got = append(got, rel+"/")
			return nil
		}
		fi, err := f.Stat()
		got = append(got, fmt.Sprintf("%s=%d", rel, fi.Size()))
		return err
	})
	if want := []string{"a=1", "d/", "d/b=2", "d/e/", "d/e/c=3", "d.x=4"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("walked %s, want %s (%v)", strings.Join(got, " "), strings.Join(want, " "), err)
	}
}
