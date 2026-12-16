package nativepack

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

// covers D349 — the cache computes a pack once per key and generation
// (callers meanwhile wait for that one build), Peek computes nothing, and
// Invalidate drops a tile's packs without opening a file: the next Get
// reads the new bytes. Run with -race -count=20.
func TestCacheInvalidate(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"native.js": "import './a.js';", "a.js": "1"})
	src := &DirSource{Dir: dir, Web: os.DirFS(filepath.Join(repoRoot(t), "web"))}
	in := Input{Base: "/c/apps/t/", Entry: "native.js", Imports: wsImports, DocModules: docModules}
	k := Key{Tile: "apps/t", Deployment: "main", Inputs: Fingerprint(in)}
	c := NewCache()
	var builds atomic.Int64
	build := func() (*Manifest, error) { builds.Add(1); return Build(src, in) }

	if _, ok := c.Peek(k); ok {
		t.Fatal("Peek found a pack nobody asked for")
	}
	var wg sync.WaitGroup
	hashes := make([]string, 16)
	for i := range hashes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := c.Get(k, build)
			if err != nil {
				t.Error(err)
				return
			}
			hashes[i] = m.Pack
		}()
	}
	wg.Wait()
	if n := builds.Load(); n != 1 {
		t.Errorf("16 concurrent Gets built %d times, want 1", n)
	}
	for _, h := range hashes {
		if h != hashes[0] {
			t.Fatal("concurrent Gets answered different packs")
		}
	}
	if h, ok := c.Peek(k); !ok || h != hashes[0] {
		t.Errorf("Peek = %q %v", h, ok)
	}

	// a save: the file changes, the watcher invalidates — no file is opened
	writeFiles(t, dir, map[string]string{"a.js": "2"})
	opens := src.Opens.Load()
	c.Invalidate("apps/t")
	if src.Opens.Load() != opens {
		t.Error("Invalidate opened files")
	}
	if _, ok := c.Peek(k); ok {
		t.Error("Peek still answers after Invalidate")
	}
	m2, _ := c.Get(k, build)
	if m2.Pack == hashes[0] || m2.Files["a.js"].H == "" {
		t.Error("after Invalidate the pack is still the old one")
	}
	// another tile's invalidation keeps this one
	c.Invalidate("apps/other")
	if h, ok := c.Peek(k); !ok || h != m2.Pack {
		t.Error("another tile's Invalidate dropped this pack")
	}
	c.InvalidateAll()
	if _, ok := c.Peek(k); ok {
		t.Error("InvalidateAll kept a pack")
	}
}

// covers D349 — a build that was running when its tile was invalidated is
// answered to the callers waiting for it but never kept: it may have read
// the bytes from before the save.
func TestCacheInvalidateDuringBuild(t *testing.T) {
	c := NewCache()
	k := Key{Tile: "apps/t"}
	started, release := make(chan struct{}), make(chan struct{})
	go func() {
		<-started
		c.Invalidate("apps/t")
		close(release)
	}()
	m, err := c.Get(k, func() (*Manifest, error) {
		close(started)
		<-release
		return &Manifest{Pack: "old"}, nil
	})
	if err != nil || m.Pack != "old" {
		t.Fatalf("Get = %v %v", m, err)
	}
	if _, ok := c.Peek(k); ok {
		t.Error("a build overtaken by an invalidation was kept")
	}
	m, _ = c.Get(k, func() (*Manifest, error) { return &Manifest{Pack: "new"}, nil })
	if m.Pack != "new" {
		t.Errorf("Get after = %q", m.Pack)
	}
}

// covers D349 — under concurrent Gets, saves and invalidations no answer
// is ever a pack of bytes older than the last invalidation that finished
// before the Get started (saves are atomic renames, as editors and bx do).
func TestCacheConcurrentSaves(t *testing.T) {
	dir := t.TempDir()
	body := func(i int) string { return fmt.Sprintf("%04d", i) }
	hashOfVersion := map[string]int{}
	for i := 0; i <= 50; i++ {
		sum := sha256.Sum256([]byte(body(i)))
		hashOfVersion[hex.EncodeToString(sum[:])] = i
	}
	save := func(i int) {
		tmp := filepath.Join(dir, ".tmp")
		if err := os.WriteFile(tmp, []byte(body(i)), 0o644); err != nil {
			t.Error(err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, "native.js")); err != nil {
			t.Error(err)
		}
	}
	save(0)
	src := &DirSource{Dir: dir}
	in := Input{Base: "/c/apps/t/", Entry: "native.js"}
	k := Key{Tile: "apps/t", Inputs: Fingerprint(in)}
	c := NewCache()
	var mu sync.Mutex
	version := 0
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() { // the saver: write, then invalidate (the watcher's order)
		defer wg.Done()
		for i := 1; i <= 50; i++ {
			save(i)
			c.Invalidate("apps/t")
			mu.Lock()
			version = i
			mu.Unlock()
		}
		close(stop)
	}()
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				mu.Lock()
				want := version
				mu.Unlock()
				m, err := c.Get(k, func() (*Manifest, error) { return Build(src, in) })
				if err != nil {
					t.Error(err)
					return
				}
				if got, ok := hashOfVersion[m.Files["native.js"].H]; !ok || got < want {
					t.Errorf("answered version %d (known %v) after version %d was saved and invalidated", got, ok, want)
					return
				}
			}
		}()
	}
	wg.Wait()
	m, _ := c.Get(k, func() (*Manifest, error) { return Build(src, in) })
	if hashOfVersion[m.Files["native.js"].H] != 50 {
		t.Errorf("final pack is version %d, want 50", hashOfVersion[m.Files["native.js"].H])
	}
}
