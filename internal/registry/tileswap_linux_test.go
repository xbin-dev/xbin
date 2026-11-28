package registry

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// covers D257 (fix round, found with the siblings merged) — a directory in
// a tile that its writers exchange with a link while the scan runs never
// becomes a tile. apps/t/zz has no manifest; it and apps/t/zz.l, a link to
// a directory outside the tile that holds an index.html, change places as
// fast as the kernel allows while the workspace is rescanned again and
// again. Neither name is ever registered — not as a tile "whose manifest
// can't be read" (the scan told a swapped directory from a manifest that is
// a link by opening the directory a second time, by its path: swapped back
// in between, the sub-directory was a tile), and not for the index.html the
// link leads to (asked by the path). With openat2 and with the walk a
// kernel without it gets.
func TestRescanUnderASwapRegistersNoPhantom(t *testing.T) {
	for name, fallback := range map[string]bool{"openat2": false, "without openat2": true} {
		t.Run(name, func(t *testing.T) {
			defer fsutil.SetFallbackForTests(fallback)()
			root := t.TempDir()
			for f, body := range map[string]string{
				"xbin.json": "{}", "apps/t/xbin.json": `{"runtime":"node"}`, "apps/t/zz/note": "IN",
				"data/outside/index.html": "<p>", "data/outside/victim": "OUT",
			} {
				p := filepath.Join(root, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			real, link := filepath.Join(root, "apps/t/zz"), filepath.Join(root, "apps/t/zz.l")
			if err := os.Symlink(filepath.Join(root, "data/outside"), link); err != nil {
				t.Fatal(err)
			}
			reg, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			var stop atomic.Bool
			done := make(chan struct{})
			go func() {
				defer close(done)
				for !stop.Load() {
					_ = unix.Renameat2(unix.AT_FDCWD, real, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE)
				}
			}()
			defer func() { stop.Store(true); <-done }()
			for i := 0; i < 400; i++ {
				if err := reg.Rescan(); err != nil {
					t.Fatal(err)
				}
				for _, p := range []string{"apps/t/zz", "apps/t/zz.l"} {
					if c, ok := reg.Component(p); ok {
						t.Fatalf("scan %d registered %s as a tile (manifest error %q, index %v)", i, p, c.ManifestErr, c.HasIndex)
					}
				}
				if _, ok := reg.Component("apps/t"); !ok {
					t.Fatalf("scan %d lost the tile itself", i)
				}
			}
		})
	}
}
