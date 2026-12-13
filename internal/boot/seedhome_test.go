package boot

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/term"
)

// A home's skeleton is written by xbind on the host while the home's person
// may be writing it from a session. Whatever is under a skeleton name — a
// link to a file outside the home, a link to nothing, a link to a file in
// the home, a file — is left as it is, and nothing is written through it.
func TestSeedHomeNeverWritesThroughALink(t *testing.T) {
	const body = "skeleton"
	for _, tc := range []struct {
		name  string
		plant func(t *testing.T, home, victim string)
	}{
		{"a link to a file outside the home", func(t *testing.T, home, victim string) {
			must(t, os.Symlink(victim, filepath.Join(home, ".zshrc")))
		}},
		{"a link to nothing outside the home", func(t *testing.T, home, victim string) {
			must(t, os.Symlink(victim+".absent", filepath.Join(home, ".zshrc")))
		}},
		{"a relative link out of the home", func(t *testing.T, home, victim string) {
			rel, err := filepath.Rel(home, victim)
			must(t, err)
			must(t, os.Symlink(rel, filepath.Join(home, ".zshrc")))
		}},
		{"a link to a file in the home", func(t *testing.T, home, victim string) {
			must(t, os.WriteFile(filepath.Join(home, "notes"), []byte("mine"), 0o600))
			must(t, os.Symlink("notes", filepath.Join(home, ".zshrc")))
		}},
		{"the person's own file", func(t *testing.T, home, victim string) {
			must(t, os.WriteFile(filepath.Join(home, ".zshrc"), []byte("mine"), 0o600))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			home, victim := filepath.Join(dir, "home"), filepath.Join(dir, "vault-key")
			must(t, os.Mkdir(home, 0o700))
			must(t, os.WriteFile(victim, []byte("the key"), 0o600))
			tc.plant(t, home, victim)
			before := lstatOf(t, filepath.Join(home, ".zshrc"))

			root, err := os.OpenRoot(home)
			must(t, err)
			defer root.Close()
			if _, err := seedHomeFile(root, ".zshrc", []byte(body)); err != nil {
				t.Fatalf("a name that is there is the person's, and no error: %v", err)
			}

			if b, _ := os.ReadFile(victim); string(b) != "the key" {
				t.Fatalf("the file outside the home was written through the link: %q", b)
			}
			if _, err := os.Lstat(victim + ".absent"); err == nil {
				t.Fatal("a file was made outside the home, through the link")
			}
			if b, err := os.ReadFile(filepath.Join(home, "notes")); err == nil && string(b) != "mine" {
				t.Fatalf("the person's file was written through the link: %q", b)
			}
			if after := lstatOf(t, filepath.Join(home, ".zshrc")); !os.SameFile(before, after) || after.Mode() != before.Mode() || after.Size() != before.Size() {
				t.Fatal("what was under the skeleton's name was replaced")
			}
		})
	}
}

// The race itself: a session flips a skeleton name between nothing and a
// link to a file xbind can write, while sessions start. With a look and
// then a write, the write followed the link within a few starts.
func TestSeedHomeWhileASessionPlantsLinks(t *testing.T) {
	dir := t.TempDir()
	home, victim := filepath.Join(dir, "home"), filepath.Join(dir, "vault-key")
	must(t, os.Mkdir(home, 0o700))
	must(t, os.WriteFile(victim, []byte("the key"), 0o600))
	names := make([]string, 0, len(homeSkel))
	for name := range homeSkel {
		names = append(names, name)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // the session
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			for _, name := range names {
				p := filepath.Join(home, name)
				os.Remove(p)
				os.Symlink(victim, p)
				os.Remove(p)
			}
		}
	}()
	for range 3000 { // session starts
		if err := seedHomeSkeleton(home); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(victim); string(b) != "the key" {
			close(stop)
			wg.Wait()
			t.Fatalf("a session's link made xbind overwrite a file outside the home: %q…", b[:min(len(b), 40)])
		}
	}
	close(stop)
	wg.Wait()
}

// A fresh home gets every skeleton file, 0644, and a second start changes
// none of them.
func TestSeedHomeSkeletonSeedsOnce(t *testing.T) {
	home := t.TempDir()
	must(t, seedHomeSkeleton(home))
	for name := range homeSkel {
		p := filepath.Join(home, name)
		fi := lstatOf(t, p)
		if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o644 || fi.Size() == 0 {
			t.Fatalf("%s: mode %v, %d bytes", name, fi.Mode(), fi.Size())
		}
		must(t, os.WriteFile(p, []byte("edited"), 0o644))
	}
	must(t, seedHomeSkeleton(home))
	for name := range homeSkel {
		if b, _ := os.ReadFile(filepath.Join(home, name)); string(b) != "edited" {
			t.Fatalf("%s was overwritten: %q", name, b)
		}
	}
}

func lstatOf(t *testing.T, p string) os.FileInfo {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// covers D315 — a home born now gets the XDG base directories with its
// dotfiles, 0755; a home that had sessions (some skeleton file there) is
// not given them, and nothing in the way is touched.
func TestSeedHomeSkeletonDirs(t *testing.T) {
	home := t.TempDir()
	must(t, seedHomeSkeleton(home))
	for _, d := range term.HomeDirs {
		fi := lstatOf(t, filepath.Join(home, d))
		if !fi.IsDir() || fi.Mode().Perm()&0o700 != 0o700 {
			t.Fatalf("%s: %v", d, fi.Mode())
		}
	}
	old := t.TempDir()
	must(t, os.WriteFile(filepath.Join(old, ".bashrc"), []byte("mine"), 0o644))
	must(t, seedHomeSkeleton(old))
	if _, err := os.Lstat(filepath.Join(old, ".cache")); err == nil {
		t.Fatal("a home that had sessions was given the directories")
	}
	inway := t.TempDir()
	must(t, os.WriteFile(filepath.Join(inway, ".cache"), []byte("a file"), 0o600))
	must(t, seedHomeSkeleton(inway))
	if b, _ := os.ReadFile(filepath.Join(inway, ".cache")); string(b) != "a file" {
		t.Fatalf("a file in the way: %q", b)
	}
}
