package sealed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestVerifyComparesATreeOncePerChange: the copy of a component's files its
// backend runs in is put right before a start whatever was done to it —
// written in place with its size and times put back, a file more, one less
// — and isn't read again while nothing was.
func TestVerifyComparesATreeOncePerChange(t *testing.T) {
	was := racyFor
	racyFor = 0
	t.Cleanup(func() { racyFor = was })
	ws := t.TempDir()
	open(t, ws, Options{Dev: true}, spec("one"))
	time.Sleep(10 * time.Millisecond)
	s := open(t, ws, Options{Dev: true}, spec("one")) // (a boot that finds the tree there)
	c := s.Components()[0]
	page := filepath.Join(c.Dir, "index.html")
	for what, harm := range map[string]func() error{
		"written in place": func() error {
			fi, err := os.Stat(page)
			if err != nil {
				return err
			}
			b, _ := os.ReadFile(page)
			_ = os.Chmod(page, 0o644)
			if err := os.WriteFile(page, []byte(strings.ToUpper(string(b))), 0o644); err != nil {
				return err
			}
			return os.Chtimes(page, fi.ModTime(), fi.ModTime())
		},
		"a file more": func() error { return os.WriteFile(filepath.Join(c.Dir, "more.js"), nil, 0o644) },
		"a file less": func() error { return os.Remove(page) },
	} {
		if err := harm(); err != nil {
			t.Fatal(err)
		}
		if err := s.Verify(c.Path); err != nil || !intact(c.Dir, c.Files) {
			t.Errorf("%s: %v, and the tree is not the release's", what, err)
		}
		time.Sleep(10 * time.Millisecond)
		if err := s.Verify(c.Path); err != nil { // (compared once more, and stamped)
			t.Fatal(err)
		}
	}
	if c.treeAt == "" || c.treeAt != treeStamp(c.Dir) {
		t.Fatal("a tree nobody touches is compared at every start")
	}
}

// TestVerifyReadsABuildOncePerChange: a start doesn't hash the release's
// build again while the file is the one boot hashed, and does after anything
// touched it: written in place with its size and times put back, another
// file renamed over it, or only its mode changed.
func TestVerifyReadsABuildOncePerChange(t *testing.T) {
	was := racyFor
	racyFor = 0
	t.Cleanup(func() { racyFor = was })
	const body = "#!/bin/sh\n"
	probe, err := Load([]Spec{spec("")})
	if err != nil {
		t.Fatal(err)
	}
	c := probe.Components()[0]
	boot := func(t *testing.T) (*Set, string) {
		t.Helper()
		bin := t.TempDir()
		p := filepath.Join(bin, BuildName(c))
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		sum, size, _ := FileSum(p)
		b, _ := json.Marshal(BuildManifest{Schema: 1, Builds: map[string]BuildEntry{BuildName(c): {Component: c.Path, Source: c.Digest, SHA256: sum, Size: size}}})
		if err := os.WriteFile(filepath.Join(bin, ManifestName), b, 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond) // past the grain of the file's times: a change after this is another ctime
		s := open(t, t.TempDir(), Options{Isolate: true, BinDir: bin}, spec(""))
		if err := s.Verify(c.Path); err != nil {
			t.Fatal(err)
		}
		return s, p
	}

	t.Run("untouched", func(t *testing.T) {
		s, p := boot(t)
		k, _ := s.Component(c.Path)
		k.prebuiltSum = "no file has this" // a hash of it would fail
		if err := s.Verify(c.Path); err != nil {
			t.Errorf("an untouched build was read again: %v", err)
		}
		if err := os.Chmod(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := s.Verify(c.Path); err == nil {
			t.Error("a build whose inode changed was not read again")
		}
	})
	t.Run("written in place, its size and times put back", func(t *testing.T) {
		s, p := boot(t)
		fi, _ := os.Stat(p)
		if err := os.WriteFile(p, []byte(strings.ToUpper(body)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := s.Verify(c.Path); err == nil || !strings.Contains(err.Error(), "SHA-256 differs") {
			t.Errorf("another program with the release's size and times: %v", err)
		}
	})
	t.Run("another file renamed over it", func(t *testing.T) {
		s, p := boot(t)
		if err := os.WriteFile(p+".new", []byte(strings.ToUpper(body)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(p+".new", p); err != nil {
			t.Fatal(err)
		}
		if err := s.Verify(c.Path); err == nil || !strings.Contains(err.Error(), "SHA-256 differs") {
			t.Errorf("another file in its place: %v", err)
		}
	})
	t.Run("changed a moment before it was read", func(t *testing.T) {
		racyFor = time.Hour
		defer func() { racyFor = 0 }()
		s, _ := boot(t)
		k, _ := s.Component(c.Path)
		k.prebuiltSum = "no file has this"
		if err := s.Verify(c.Path); err == nil {
			t.Error("a file written just before its hash was taken for unchanged: a write right after could have the same times")
		}
	})
}
