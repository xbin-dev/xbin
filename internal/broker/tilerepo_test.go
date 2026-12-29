package broker

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A tile written into the workspace by hand while xbind runs becomes a
// repository of its own when a session on it asks: that tile alone, once,
// with what lies in it as its first commit, as a tile xbind makes. Whoever
// asks meanwhile finds it done.
func TestEnsureTileRepo(t *testing.T) {
	b := testBroker(t)
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(b.Reg.Root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tile := range []string{"apps/hand", "apps/other", "apps/making", "apps/making/part"} {
		write(tile+"/xbin.json", "{}")
		write(tile+"/index.html", "<!doctype html>")
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	dir := func(tile string) string { return filepath.Join(b.Reg.Root, filepath.FromSlash(tile)) }
	git := func(tile string, args ...string) string {
		t.Helper()
		out, err := tileGit(b.Reg.Root, dir(tile), nil, args...)
		if err != nil {
			t.Fatalf("git %q in %s: %v", args, tile, err)
		}
		return strings.TrimSpace(out)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			b.EnsureTileRepo("apps/hand")
			if out, err := tileGit(b.Reg.Root, dir("apps/hand"), nil, "log", "--format=%s"); err != nil || strings.TrimSpace(out) != "initial commit" {
				t.Errorf("asked, and its history is %q (%v)", out, err)
			}
		})
	}
	wg.Wait()
	if left := git("apps/hand", "status", "--short"); left != "" {
		t.Errorf("left out of its first commit: %q", left)
	}
	if isRepo(dir("apps/other")) {
		t.Error("another tile was made a repository")
	}

	// what is there is kept: a change that isn't committed, the history
	write("apps/hand/index.html", "changed")
	head := git("apps/hand", "rev-parse", "HEAD")
	b.EnsureTileRepo("apps/hand")
	if git("apps/hand", "rev-parse", "HEAD") != head || git("apps/hand", "status", "--short") != "M index.html" {
		t.Error("a repository was touched")
	}

	// one that is being made is its maker's
	release, ok := b.claimCreation("apps/making")
	if !ok {
		t.Fatal("no claim")
	}
	b.EnsureTileRepo("apps/making")
	b.EnsureTileRepo("apps/making/part")
	if isRepo(dir("apps/making")) || isRepo(dir("apps/making/part")) {
		t.Error("a tile that is being made was given a history")
	}
	release()
	b.EnsureTileRepo("apps/making")
	if !isRepo(dir("apps/making")) {
		t.Error("it isn't one once it is made")
	}

	b.EnsureTileRepo("apps/none")
	b.EnsureTileRepo("")
	if isRepo(b.Reg.Root) || isRepo(dir("apps/none")) {
		t.Error("something that is no tile was made a repository")
	}
}
