//go:build unix

package sandbox

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// useBaseDir sets the base directory for one test and puts back what was
// set before.
func useBaseDir(t *testing.T, dir string) {
	t.Helper()
	baseDir.RLock()
	old := baseDir.dir
	baseDir.RUnlock()
	t.Cleanup(func() {
		baseDir.Lock()
		baseDir.dir = old
		baseDir.Unlock()
	})
	if err := SetBaseDir(dir); err != nil {
		t.Fatalf("SetBaseDir(%s): %v", dir, err)
	}
}

func names(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// The base directory is one only this user can write: made 0700, never a
// link, never somebody else's, never in a directory others can write.
func TestSetBaseDir(t *testing.T) {
	baseDir.RLock()
	old := baseDir.dir
	baseDir.RUnlock()
	defer func() {
		baseDir.Lock()
		baseDir.dir = old
		baseDir.Unlock()
	}()
	top := t.TempDir()
	dir := filepath.Join(top, "xbin-ab12cd34", "sbx")
	if err := SetBaseDir(dir); err != nil {
		t.Fatalf("a new directory: %v", err)
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the base directory: %v %v", fi, err)
	}
	if launchBaseDir() != dir {
		t.Fatalf("launches use %q", launchBaseDir())
	}
	// one that is there with a wider mode is narrowed
	wide := filepath.Join(top, "xbin-ab12cd34", "wide")
	if err := os.Mkdir(wide, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(wide, 0o777)
	if err := SetBaseDir(wide); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(wide); fi.Mode().Perm() != 0o700 {
		t.Fatalf("a wide directory stayed mode %o", fi.Mode().Perm())
	}

	refused := func(what, dir, says string) {
		t.Helper()
		before := launchBaseDir()
		err := SetBaseDir(dir)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", what, err, says)
		}
		if launchBaseDir() != before {
			t.Errorf("%s: the refused directory was taken", what)
		}
	}
	// a link where the directory should be — to a directory of ours, even
	real := filepath.Join(top, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(top, "xbin-ab12cd34", "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	refused("a link", link, "is not a directory")
	file := filepath.Join(top, "xbin-ab12cd34", "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	refused("a file", file, "")
	// a parent other users write: they could move the directory away
	shared := filepath.Join(top, "shared")
	if err := os.Mkdir(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(shared, 0o1777)
	refused("a parent others can write", filepath.Join(shared, "sbx"), "can be written by other users")
	if os.Getuid() != 0 {
		// somebody else's: the system's temp directory is root's (and the
		// name under it is one anybody could have taken first)
		refused("another user's parent", filepath.Join("/tmp", "xbin-test-never-made-"+filepath.Base(top)), "belongs to another user")
		_ = os.Remove(filepath.Join("/tmp", "xbin-test-never-made-"+filepath.Base(top))) // (the test's own, empty)
	}
}

// The sweep takes what a launch leaves — a spec file, an empty mount
// point — by its exact name and kind, and nothing else.
func TestSweepBaseDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sbx")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(dir, 0o700))
	file := func(name string) { must(os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)) }
	mkd := func(name string) { must(os.MkdirAll(filepath.Join(dir, name), 0o700)) }
	// a launch's leftovers
	file("bx-spec-123456789.json")
	file("bx-spec-7.json")
	mkd("bxroot.4242")
	mkd("bxhold.99")
	// not a launch's: other names, the right name on the wrong kind of
	// thing, and a mount point that is not empty
	file("bx-spec-.json")
	file("bx-spec-12.json.bak")
	file("xbx-spec-12.json")
	file("notes.txt")
	file("bxroot.77")      // a file under a mount point's name
	mkd("bx-spec-55.json") // a directory under a spec's name
	mkd("bxroot.abc")
	mkd("bxroot.5/kept") // not empty: rmdir leaves it
	mkd("bxhold.")
	mkd("other")
	outside := filepath.Join(filepath.Dir(dir), "outside")
	must(os.Mkdir(outside, 0o700))
	must(os.WriteFile(filepath.Join(outside, "precious"), []byte("x"), 0o600))
	must(os.Symlink(outside, filepath.Join(dir, "bxroot.31337")))                                  // a link under a mount point's name
	must(os.Symlink(filepath.Join(outside, "precious"), filepath.Join(dir, "bx-spec-31337.json"))) // … and a spec's

	sweepBaseDir(dir)
	want := "bx-spec-.json bx-spec-12.json.bak bx-spec-31337.json bx-spec-55.json bxhold. bxroot.31337 bxroot.5 bxroot.77 bxroot.abc notes.txt other xbx-spec-12.json"
	if got := names(t, dir); got != want {
		t.Fatalf("after the sweep:\n got %s\nwant %s", got, want)
	}
	if got := names(t, outside); got != "precious" {
		t.Fatalf("the sweep reached outside: %s", got)
	}
	if got := names(t, filepath.Join(dir, "bxroot.5")); got != "kept" {
		t.Fatalf("a mount point that is not empty was emptied: %s", got)
	}
	// SetBaseDir sweeps
	file("bx-spec-1.json")
	mkd("bxhold.1")
	useBaseDir(t, dir)
	if got := names(t, dir); got != want {
		t.Fatalf("after SetBaseDir:\n got %s\nwant %s", got, want)
	}
}
