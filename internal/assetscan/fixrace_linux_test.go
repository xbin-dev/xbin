//go:build linux

package assetscan

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"
)

// covers L2 (sweep 2026-11-27), the race — a writer flipping a directory on
// a planned file's path between the real one and a link to a directory
// outside the tile (RENAME_EXCHANGE, while Apply runs, again and again)
// never gets the write, or its temp file, outside the tile.
func TestApplyRaceNeverWritesOutside(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "apps", "t")
	outside := filepath.Join(root, "outside")
	page := []byte(`<!doctype html><html><head></head><body><img src="/c/apps/t/img/a.png"></body></html>`)
	for _, d := range []string{filepath.Join(dir, "sub"), filepath.Join(dir, "img"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(dir, "sub", "p.html"), filepath.Join(outside, "p.html")} {
		if err := os.WriteFile(p, page, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	changes, _, err := Plan(dir, "apps/t", Options{Root: root})
	if err != nil || len(changes) != 1 {
		t.Fatalf("plan: %d changes, %v", len(changes), err)
	}
	real, err := os.Open(filepath.Join(dir, "sub")) // the real directory, whatever its name
	if err != nil {
		t.Fatal(err)
	}
	defer real.Close()
	if err := os.Symlink(outside, filepath.Join(dir, "sub.link")); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, filepath.Join(dir, "sub"), unix.AT_FDCWD, filepath.Join(dir, "sub.link"), unix.RENAME_EXCHANGE)
		}
	}()
	for i := 0; i < 3000; i++ {
		// the planned content again, in the real directory (an applied run
		// changed it)
		fd, err := unix.Openat(int(real.Fd()), "p.html", unix.O_WRONLY|unix.O_TRUNC|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o644)
		if err == nil {
			unix.Write(fd, page)
			unix.Close(fd)
		}
		_ = Apply(dir, changes)
		if b, _ := os.ReadFile(filepath.Join(outside, "p.html")); string(b) != string(page) {
			stop.Store(true)
			wg.Wait()
			t.Fatalf("attempt %d: the file outside the tile was written: %q", i, b)
		}
		if ents, _ := os.ReadDir(outside); len(ents) != 1 {
			stop.Store(true)
			wg.Wait()
			t.Fatalf("attempt %d: something was made outside the tile: %v", i, ents)
		}
	}
	stop.Store(true)
	wg.Wait()
}
