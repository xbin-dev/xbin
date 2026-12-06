package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// WriteIn writes the file at its path and nothing else: a link at the
// target is replaced, never followed; a link or a file on the way, or a
// directory at the target, is refused; a missing directory is made only
// when asked; the mode of an existing file is kept, a new one gets Perm;
// Check sees the target as it is and stops the write.
func TestWriteIn(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("VICTIM"), 0o644); err != nil {
		t.Fatal(err)
	}
	mk := func(rel, data string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(root, rel))
		return string(b)
	}
	mk("t/run.sh", "old", 0o750)
	if err := WriteIn(root, "t/run.sh", []byte("new"), WriteInOpts{Perm: 0o644}); err != nil || read("t/run.sh") != "new" {
		t.Fatalf("over a file: %v %q", err, read("t/run.sh"))
	}
	if fi, _ := os.Stat(filepath.Join(root, "t", "run.sh")); fi.Mode().Perm() != 0o750 {
		t.Errorf("mode %v, want the file's 0750", fi.Mode().Perm())
	}
	if err := WriteIn(root, "t/a/b/new.txt", []byte("x"), WriteInOpts{Perm: 0o640}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing directory without Mkdir: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "t", "a")); err == nil {
		t.Error("a directory was made without Mkdir")
	}
	if err := WriteIn(root, "t/a/b/new.txt", []byte("x"), WriteInOpts{Perm: 0o640, Mkdir: true}); err != nil || read("t/a/b/new.txt") != "x" {
		t.Fatalf("with Mkdir: %v", err)
	}
	if fi, _ := os.Stat(filepath.Join(root, "t", "a", "b", "new.txt")); fi.Mode().Perm() != 0o640 {
		t.Errorf("a new file's mode %v, want Perm", fi.Mode().Perm())
	}
	// a link at the target is replaced by the file; what it named is untouched
	if err := os.Symlink(victim, filepath.Join(root, "t", "link")); err != nil {
		t.Fatal(err)
	}
	if err := WriteIn(root, "t/link", []byte("mine"), WriteInOpts{Perm: 0o644}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "VICTIM" {
		t.Errorf("the link was followed: %q", b)
	}
	if fi, _ := os.Lstat(filepath.Join(root, "t", "link")); !fi.Mode().IsRegular() || read("t/link") != "mine" {
		t.Error("the link wasn't replaced by the file")
	}
	// a link on the way: refused, with Mkdir too
	if err := os.Symlink(outside, filepath.Join(root, "t", "out")); err != nil {
		t.Fatal(err)
	}
	for _, mkdir := range []bool{false, true} {
		if err := WriteIn(root, "t/out/victim", []byte("x"), WriteInOpts{Mkdir: mkdir}); !errors.Is(err, ErrEscapes) {
			t.Errorf("through a directory link (Mkdir %v): %v", mkdir, err)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "VICTIM" {
		t.Errorf("written through a directory link: %q", b)
	}
	// a file where a directory belongs; a directory at the target
	if err := WriteIn(root, "t/run.sh/x", []byte("x"), WriteInOpts{Mkdir: true}); !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("beneath a file: %v", err)
	}
	if err := WriteIn(root, "t/a", []byte("x"), WriteInOpts{}); !errors.Is(err, syscall.EISDIR) {
		t.Errorf("a directory at the target: %v", err)
	}
	// Check sees the target as it is (a link itself) and stops the write
	if err := os.Symlink(victim, filepath.Join(root, "t", "link2")); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	var seen os.FileMode
	err := WriteIn(root, "t/link2", []byte("x"), WriteInOpts{Check: func(dir *os.Root, name string, fi os.FileInfo) error {
		seen = fi.Mode()
		return stop
	}})
	if !errors.Is(err, stop) || seen&os.ModeSymlink == 0 {
		t.Errorf("Check: %v, saw %v", err, seen)
	}
	if fi, _ := os.Lstat(filepath.Join(root, "t", "link2")); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("a write Check stopped was made")
	}
	var absent bool
	_ = WriteIn(root, "t/none", []byte("x"), WriteInOpts{Check: func(_ *os.Root, _ string, fi os.FileInfo) error { absent = fi == nil; return stop }})
	if !absent {
		t.Error("Check of a missing file got a FileInfo")
	}
	// no path out of root, and no temporary file left behind
	for _, rel := range []string{"../x", "/", "", "t/.."} {
		if err := WriteIn(root, rel, []byte("x"), WriteInOpts{Mkdir: true}); !errors.Is(err, ErrEscapes) {
			t.Errorf("%q: %v", rel, err)
		}
	}
	left, _ := filepath.Glob(filepath.Join(root, "t", ".*.tmp"))
	if len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
