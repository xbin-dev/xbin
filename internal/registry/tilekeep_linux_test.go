package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// keepWS is a workspace with two tiles and a scope, scanned once.
func keepWS(t *testing.T) (root string, reg *Registry) {
	t.Helper()
	root = t.TempDir()
	for f, body := range map[string]string{
		"xbin.json":                 "{}",
		"apps/one/xbin.json":        `{"runtime":"node"}`,
		"apps/one/scope.json":       `{"resources":{"db":{"type":"sqlite"}}}`,
		"apps/one/sub/dir/note":     "x",
		"apps/two/index.html":       "<p>",
		"apps/two/inner/xbin.json":  `{"runtime":"go"}`,
		"apps/plain/just/a/file.md": "x",
	} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"apps/one", "apps/two", "apps/two/inner"} {
		if _, ok := reg.Component(p); !ok {
			t.Fatalf("the first scan has no %s", p)
		}
	}
	return root, reg
}

// covers the confirm review's C1 — a tile whose directory xbind may enter
// but not list is a tile, as it was when its manifests were read by their
// names (v0.3.79): mode 0311 or 0111, or a directory of another uid without
// the read bit (a sub-uid's, in range mode). The scan opened a tile's
// directory for reading before it looked a manifest up in it, so such a
// tile was gone from the registry — its backend stopped, its partitions
// orphaned.
func TestRescanTileDirectoryNeedsOnlySearch(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every directory")
	}
	root, reg := keepWS(t)
	for _, mode := range []os.FileMode{0o311, 0o111} {
		for _, p := range []string{"apps/one", "apps/two"} {
			dir := filepath.Join(root, filepath.FromSlash(p))
			if err := os.Chmod(dir, mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		}
		if err := reg.Rescan(); err != nil {
			t.Fatal(err)
		}
		one, ok := reg.Component("apps/one")
		if !ok || one.Manifest.Runtime != "node" || one.Scope != "apps/one" {
			t.Errorf("mode %o: apps/one is %+v (registered %v), want the tile with its manifest and its scope", mode, one, ok)
		}
		if two, ok := reg.Component("apps/two"); !ok || !two.HasIndex {
			t.Errorf("mode %o: apps/two (an index.html, no manifest) is registered %v", mode, ok)
		}
		if sm := reg.Scopes()["apps/one"]; sm == nil || sm.Resources["db"].Type != "sqlite" {
			t.Errorf("mode %o: apps/one's scope is %+v", mode, sm)
		}
	}
}

// covers the confirm review's C5 — a scan that runs out of descriptors
// takes no tile away. With two descriptors to spare the workspace is
// scanned again: every tile the scan before had is still there, with its
// manifest, and says what this scan could not do. (Any failure to open a
// tile's directory read as "no tile here": the tiles were gone, their
// backends stopped.) The next scan, with descriptors, is clean again.
func TestRescanOutOfDescriptorsKeepsTheTiles(t *testing.T) {
	_, reg := keepWS(t)
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("no /proc/self/fd")
	}
	var was unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &was); err != nil {
		t.Fatal(err)
	}
	// the highest descriptor in use bounds the limit, not their number
	top := 0
	for _, e := range ents {
		var n int
		for _, c := range e.Name() {
			n = n*10 + int(c-'0')
		}
		top = max(top, n)
	}
	for spare := 1; spare <= 2; spare++ {
		low := was
		low.Cur = uint64(top + 1 + spare)
		if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &low); err != nil {
			t.Fatal(err)
		}
		err := reg.Rescan()
		if rerr := unix.Setrlimit(unix.RLIMIT_NOFILE, &was); rerr != nil {
			t.Fatal(rerr)
		}
		if err != nil {
			t.Fatalf("%d spare: the scan failed: %v", spare, err)
		}
		for p, runtime := range map[string]string{"apps/one": "node", "apps/two": "", "apps/two/inner": "go"} {
			c, ok := reg.Component(p)
			if !ok {
				t.Errorf("%d spare: %s is gone from the registry", spare, p)
				continue
			}
			if c.Manifest.Runtime != runtime {
				t.Errorf("%d spare: %s's manifest is %+v, want it as the scan before read it", spare, p, c.Manifest)
			}
		}
		if sm := reg.Scopes()["apps/one"]; sm == nil || sm.Resources["db"].Type != "sqlite" {
			t.Errorf("%d spare: apps/one's scope is %+v", spare, sm)
		}
	}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"apps/one", "apps/two", "apps/two/inner"} {
		if c, ok := reg.Component(p); !ok || strings.Contains(c.ManifestErr, "could not") {
			t.Errorf("with descriptors again %s is %v, manifest error %q", p, ok, c.ManifestErr)
		}
	}
}

// covers the confirm review's C5 — only "nothing is there" removes a tile.
// A tile's directory that cannot be opened for any other reason (here: an
// I/O error put in the open's place) stays the tile the scan before read,
// says on the tile what this scan could not do, and is read again by the
// next scan; a directory that was never a tile is not made one by such an
// error; and one that is gone, or a link, is no tile.
func TestRescanKeepsATileItCannotOpen(t *testing.T) {
	root, reg := keepWS(t)
	fail := map[string]error{}
	was := openDir
	openDir = func(r *fsutil.Dir, rel string) (*fsutil.Dir, error) {
		if err := fail[rel]; err != nil {
			return nil, &os.PathError{Op: "open", Path: filepath.Join(root, rel), Err: err}
		}
		return was(r, rel)
	}
	t.Cleanup(func() { openDir = was })

	// a new directory with a manifest, in the same scan as the failures
	if err := os.MkdirAll(filepath.Join(root, "apps/new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "apps/new/xbin.json"), []byte(`{"runtime":"node"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fail["apps/one"], fail["apps/new"] = unix.EIO, unix.EMFILE
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	one, ok := reg.Component("apps/one")
	if !ok || one.Manifest.Runtime != "node" || one.Scope != "apps/one" || !strings.Contains(one.ManifestErr, "keeps what the scan before read") ||
		!strings.Contains(one.ManifestErr, "input/output error") || strings.Contains(one.ManifestErr, root) {
		t.Errorf("apps/one after a scan that could not open it: registered %v, %+v", ok, one)
	}
	if sm := reg.Scopes()["apps/one"]; sm == nil || sm.Resources["db"].Type != "sqlite" {
		t.Errorf("apps/one's scope after a scan that could not open it: %+v", sm)
	}
	if _, ok := reg.Component("apps/new"); ok {
		t.Error("a directory that was never read became a tile by an error")
	}
	if two, ok := reg.Component("apps/two"); !ok || two.ManifestErr != "" {
		t.Errorf("a tile the scan read is %v, %q", ok, two.ManifestErr)
	}

	// the next scan decides
	clear(fail)
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if one, ok := reg.Component("apps/one"); !ok || one.ManifestErr != "" {
		t.Errorf("apps/one after the next scan: %v, %q", ok, one.ManifestErr)
	}
	if c, ok := reg.Component("apps/new"); !ok || c.Manifest.Runtime != "node" {
		t.Errorf("apps/new after the next scan: %v", ok)
	}

	// gone, not a directory, a link in the way: no tile, at once
	for name, err := range map[string]error{"gone": unix.ENOENT, "not a directory": unix.ENOTDIR, "a link": fsutil.ErrEscapes, "a loop": unix.ELOOP} {
		fail["apps/one"] = err
		if rerr := reg.Rescan(); rerr != nil {
			t.Fatal(rerr)
		}
		if _, ok := reg.Component("apps/one"); ok {
			t.Errorf("%s: apps/one is still a tile", name)
		}
		clear(fail)
		if rerr := reg.Rescan(); rerr != nil {
			t.Fatal(rerr)
		}
	}
}
