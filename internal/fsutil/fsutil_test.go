package fsutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")

	// A fresh file lands with the requested mode, not CreateTemp's 0600.
	if err := WriteFileAtomic(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 644", st.Mode().Perm())
	}
	// A rewrite replaces the content and keeps the directory clean.
	if err := WriteFileAtomic(p, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "two" {
		t.Errorf("content = %q", b)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("mode after rewrite = %o, want 600", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want 1", len(entries))
	}

	// A failed write leaves the old file untouched and no temp behind.
	if err := WriteFileAtomic(filepath.Join(dir, "nope", "x"), []byte("x"), 0o644); err == nil {
		t.Error("write into a missing directory succeeded")
	}
	b, _ = os.ReadFile(p)
	if string(b) != "two" {
		t.Errorf("old content changed after a failed write: %q", b)
	}

	// WriteFileAtomicIn creates the parent.
	q := filepath.Join(dir, "deep", "er", "s.json")
	if err := WriteFileAtomicIn(q, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(q); string(b) != "{}" {
		t.Errorf("nested write = %q", b)
	}
}

// WriteFileInPlace keeps a regular file's inode (the terminal read guard
// grants a workspace-root file by inode), shorter or longer content alike,
// and leaves everything else to WriteFileAtomic: a missing file is
// created, a link at the name is replaced and what it names left alone, a
// FIFO is replaced without the write waiting for a reader.
func TestWriteFileInPlace(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "go.work")
	if err := WriteFileInPlace(p, []byte("first, long content"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode().Perm() != 0o644 {
		t.Errorf("a new file's mode = %o, want 644", before.Mode().Perm())
	}
	for _, content := range []string{"short", "a longer one than before"} {
		if err := WriteFileInPlace(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(p); string(b) != content {
			t.Errorf("content = %q, want %q", b, content)
		}
		after, _ := os.Stat(p)
		if !os.SameFile(before, after) {
			t.Errorf("rewriting %q replaced the file: the inode must be kept", content)
		}
		if after.Mode().Perm() != 0o644 {
			t.Errorf("an existing file's mode = %o, want its own 644", after.Mode().Perm())
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("directory holds %d entries, want 1", len(entries))
	}

	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("not xbind's"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileInPlace(link, []byte("generated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "not xbind's" {
		t.Errorf("written through a link: its target now holds %q", b)
	}
	if fi, err := os.Lstat(link); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("a link at the name is replaced by a regular file: %v %v", fi, err)
	}

	fifo := filepath.Join(dir, "fifo")
	if err := mkfifo(fifo); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	if err := WriteFileInPlace(fifo, []byte("generated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(fifo); err != nil || string(b) != "generated" {
		t.Errorf("a FIFO at the name is replaced by the file: %q %v", b, err)
	}
}
