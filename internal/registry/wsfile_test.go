package registry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/jsonc"
	"github.com/xbin-dev/xbin/internal/watch"
)

// wsRoot is a workspace with a manifest and one tile, and its registry.
func wsRoot(t *testing.T, manifest string) (string, *Registry) {
	t.Helper()
	root := t.TempDir()
	for rel, c := range map[string]string{"xbin.json": manifest, "apps/a/xbin.json": `{}`} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".xbin"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, r
}

func stat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// setImports makes the manifest's import map n entries long: a longer or a
// shorter file.
func setImports(n int) func(*WorkspaceManifest) {
	return func(ws *WorkspaceManifest) {
		ws.ImportMap = map[string]string{}
		for i := range n {
			ws.ImportMap[fmt.Sprintf("lib%03d", i)] = fmt.Sprintf("/c/apps/a/lib%03d.js", i)
		}
	}
}

// The workspace manifest keeps its inode across xbind's changes, longer and
// shorter alike — an open terminal's read guard granted reading it by inode
// (D308) — holds exactly the new manifest after each (no padding left), and
// leaves no journal behind. An unchanged one isn't written.
func TestWorkspaceManifestInPlace(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	p := manifestPath(root)
	first := stat(t, p)
	for _, n := range []int{40, 3, 25, 0} {
		if err := r.MutateWorkspace(setImports(n)); err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(first, stat(t, p)) {
			t.Fatalf("a change to %d entries replaced xbin.json: open terminals can no longer read it", n)
		}
		want, _ := jsonMarshalIndent(r.workspace)
		if got := readFile(t, p); got != string(want) {
			t.Fatalf("after a change to %d entries the file holds:\n%q\nwant:\n%q", n, got, want)
		}
		if _, err := os.Lstat(ManifestJournal(root)); !os.IsNotExist(err) {
			t.Fatalf("a journal is left after a write: %v", err)
		}
		if err := r.Rescan(); err != nil {
			t.Fatal(err)
		}
		if got := len(r.Workspace().ImportMap); got != n {
			t.Fatalf("rescanned: %d entries, want %d", got, n)
		}
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if err := r.MutateWorkspace(setImports(0)); err != nil {
		t.Fatal(err)
	}
	if !stat(t, p).ModTime().Equal(old) {
		t.Error("an unchanged manifest was written")
	}
}

// A manifest padded with blank lines — what a reader can find between the
// write and the cut that ends it — parses as the manifest, in the
// registry's reader (jsonc).
func TestWorkspaceManifestPaddedParses(t *testing.T) {
	var ws WorkspaceManifest
	if err := jsonc.Unmarshal([]byte("{\"schema\":1,\"importMap\":{\"a\":\"/b\"}}\n\n\n\n\n\n"), &ws); err != nil || ws.ImportMap["a"] != "/b" {
		t.Fatalf("a manifest followed by blank lines: %v %v", ws, err)
	}
}

// Each point a stop can interrupt a write at, finished by the function boot
// calls (RecoverWorkspaceManifest) — and by the registry's own read
// (Open), which finishes it as well: the journal is the manifest, the file
// ends up holding exactly it, at the same inode, and the journal is gone.
// With no journal nothing is touched; a journal that holds no manifest is
// left alone and the file read as it is.
func TestWorkspaceManifestRecovery(t *testing.T) {
	oldM := `{"schema":1,"importMap":{"old":"/c/apps/a/old-and-rather-longer-than-the-new-one.js"}}` + "\n"
	newM := "{\n  \"schema\": 1,\n  \"importMap\": {\n    \"new\": \"/c/apps/a/n.js\"\n  }\n}\n"
	pad := func(s string, n int) string { return s + strings.Repeat("\n", n-len(s)) }
	cases := map[string]string{
		"journal, old file":                   oldM,
		"journal, half the new over the old":  newM[:len(newM)/2] + oldM[len(newM)/2:],
		"journal, new padded, not yet cut":    pad(newM, len(oldM)),
		"journal, new file":                   newM,
		"journal, new over old, zeros beyond": newM + "\x00\x00\x00",
	}
	for name, onDisk := range cases {
		for _, via := range []string{"boot", "open"} {
			t.Run(name+"/"+via, func(t *testing.T) {
				root := t.TempDir()
				p := manifestPath(root)
				if err := os.WriteFile(p, []byte(onDisk), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(root, ".xbin"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(ManifestJournal(root), []byte(newM), 0o600); err != nil {
					t.Fatal(err)
				}
				before := stat(t, p)
				if via == "boot" {
					if err := RecoverWorkspaceManifest(root); err != nil {
						t.Fatal(err)
					}
				}
				r, err := Open(root)
				if err != nil {
					t.Fatalf("the registry can't open the workspace: %v", err)
				}
				if got := r.Workspace().ImportMap["new"]; got != "/c/apps/a/n.js" {
					t.Errorf("the registry reads %v, want the journal's manifest", r.Workspace().ImportMap)
				}
				if got := readFile(t, p); got != newM {
					t.Errorf("xbin.json holds %q, want the journal's content", got)
				}
				if !os.SameFile(before, stat(t, p)) {
					t.Error("recovery replaced xbin.json")
				}
				if _, err := os.Lstat(ManifestJournal(root)); !os.IsNotExist(err) {
					t.Errorf("the journal is left: %v", err)
				}
			})
		}
	}

	t.Run("no journal", func(t *testing.T) {
		root := t.TempDir()
		p := manifestPath(root)
		if err := os.WriteFile(p, []byte(oldM), 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour).Truncate(time.Second)
		_ = os.Chtimes(p, old, old)
		if err := RecoverWorkspaceManifest(root); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, p); got != oldM || !stat(t, p).ModTime().Equal(old) {
			t.Errorf("with no journal the file was touched: %q", got)
		}
	})

	t.Run("journal, no file", func(t *testing.T) {
		root := t.TempDir()
		_ = os.MkdirAll(filepath.Join(root, ".xbin"), 0o755)
		if err := os.WriteFile(ManifestJournal(root), []byte(newM), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RecoverWorkspaceManifest(root); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, manifestPath(root)); got != newM {
			t.Errorf("xbin.json = %q, want the journal's", got)
		}
	})

	t.Run("journal, a link at xbin.json", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(t.TempDir(), "elsewhere.json")
		if err := os.WriteFile(target, []byte(oldM), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, manifestPath(root)); err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Join(root, ".xbin"), 0o755)
		if err := os.WriteFile(ManifestJournal(root), []byte(newM), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RecoverWorkspaceManifest(root); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, target); got != oldM {
			t.Errorf("written through the link: its target holds %q", got)
		}
		if fi := stat(t, manifestPath(root)); !fi.Mode().IsRegular() || readFile(t, manifestPath(root)) != newM {
			t.Errorf("the link is replaced by the manifest: %v", fi.Mode())
		}
	})

	t.Run("a journal that holds no manifest", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(manifestPath(root), []byte(oldM), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Join(root, ".xbin"), 0o755)
		if err := os.WriteFile(ManifestJournal(root), []byte(`{"schema":1,"imp`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RecoverWorkspaceManifest(root); err == nil {
			t.Error("a journal that holds no manifest was taken for one")
		}
		if got := readFile(t, manifestPath(root)); got != oldM {
			t.Errorf("xbin.json = %q, want it untouched", got)
		}
		if _, err := os.Lstat(ManifestJournal(root)); err != nil {
			t.Errorf("the journal is kept for a person to look at: %v", err)
		}
		if _, err := Open(root); err != nil {
			t.Errorf("the file is read as it is: %v", err)
		}
	})

	t.Run("journal, workspace not writable", func(t *testing.T) {
		root := t.TempDir()
		p := manifestPath(root)
		if err := os.WriteFile(p, []byte(oldM), 0o444); err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Join(root, ".xbin"), 0o755)
		if err := os.WriteFile(ManifestJournal(root), []byte(newM), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(root, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
		if f, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil {
			f.Close()
			t.Skip("this user writes read-only files (root)")
		}
		if err := RecoverWorkspaceManifest(root); err == nil {
			t.Error("finishing the write into a read-only file succeeded")
		}
		r, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Workspace().ImportMap["new"]; got != "/c/apps/a/n.js" {
			t.Errorf("not writable, the journal is read in the file's place: got %v", r.Workspace().ImportMap)
		}
		if got := readFile(t, p); got != oldM {
			t.Errorf("xbin.json = %q", got)
		}
	})
}

// A change xbind can't put in the journal (a read-only workspace) is
// refused whole: the error is returned and the manifest in effect stays as
// it was, on disk and in memory.
func TestWorkspaceManifestWriteRefused(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	if err := r.MutateWorkspace(setImports(2)); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, manifestPath(root))
	xbin := filepath.Join(root, ".xbin")
	if err := os.Chmod(xbin, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(xbin, 0o755) })
	if f, err := os.Create(filepath.Join(xbin, "probe")); err == nil {
		f.Close()
		t.Skip("this user writes into read-only directories (root)")
	}
	if err := r.MutateWorkspace(setImports(9)); err == nil {
		t.Fatal("a change with no journal to hold it succeeded")
	}
	if got := len(r.Workspace().ImportMap); got != 2 {
		t.Errorf("a refused change is in effect: %d entries, want 2", got)
	}
	if got := readFile(t, manifestPath(root)); got != before {
		t.Errorf("a refused change reached the file:\n%s", got)
	}
}

// xbind's own readers never see the middle of its writes: under a storm of
// changes, longer and shorter, rescans running alongside never fail to
// parse the manifest, and each reads one that was written whole (go test
// -race: the lock is the only order).
func TestWorkspaceManifestReadsDuringWrites(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := r.Rescan(); err != nil {
					errs <- err
					return
				}
				b, err := readWorkspaceManifest(root)
				var ws WorkspaceManifest
				if err == nil {
					err = json.Unmarshal(b, &ws)
				}
				if err != nil {
					errs <- fmt.Errorf("a read during the writes: %w (%q)", err, b)
					return
				}
				if n := len(ws.ImportMap); n != 0 && n != 3 && n != 60 {
					errs <- fmt.Errorf("a manifest no write made: %d entries", n)
					return
				}
			}
		}()
	}
	for i := range 150 {
		n := []int{60, 3, 0}[i%3]
		if err := r.MutateWorkspace(setImports(n)); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// The watcher and xbind's own write (pinned): the write wakes it once — one
// batch, naming xbin.json alone (the journal is under .xbin, which it
// ignores) — and the rescan that batch drives reads the whole new manifest.
// No rename at the root: the write is the file's modification. A person's
// edits are picked up as before: an editor that renames a new file over it
// (a new inode — not readable in terminals opened before it; docs/
// isolation.md), and one that writes in place.
func TestWorkspaceManifestWatched(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	const debounce = 100 * time.Millisecond
	w, err := watch.New(root, debounce)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	batches := func() [][]string {
		var out [][]string
		quiet := time.NewTimer(3 * debounce)
		defer quiet.Stop()
		for {
			select {
			case ev := <-w.C:
				out = append(out, ev.Paths)
				quiet.Reset(3 * debounce)
			case <-quiet.C:
				return out
			}
		}
	}
	reads := func(want int) {
		t.Helper()
		if err := r.Rescan(); err != nil {
			t.Fatalf("the rescan a batch drives: %v", err)
		}
		if got := len(r.Workspace().ImportMap); got != want {
			t.Fatalf("rescanned: %d entries, want %d", got, want)
		}
	}

	if err := r.MutateWorkspace(setImports(30)); err != nil {
		t.Fatal(err)
	}
	if got := batches(); len(got) != 1 || len(got[0]) != 1 || got[0][0] != "xbin.json" {
		t.Fatalf("xbind's own write woke the watcher with %v, want one batch naming xbin.json", got)
	}
	reads(30)
	if err := r.MutateWorkspace(setImports(2)); err != nil { // shorter: written, then cut
		t.Fatal(err)
	}
	if got := batches(); len(got) != 1 || len(got[0]) != 1 || got[0][0] != "xbin.json" {
		t.Fatalf("a shorter write woke the watcher with %v, want one batch naming xbin.json", got)
	}
	reads(2)

	// a person's editor: a new file renamed over it
	tmp := filepath.Join(root, ".xbin.json.swp-new")
	if err := os.WriteFile(tmp, []byte(`{"schema":1,"importMap":{"x":"/y"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, manifestPath(root)); err != nil {
		t.Fatal(err)
	}
	if got := batches(); len(got) == 0 || !bytes.Contains([]byte(strings.Join(got[len(got)-1], " ")), []byte("xbin.json")) {
		t.Fatalf("a hand edit by rename woke no batch naming xbin.json: %v", got)
	}
	reads(1)
	// …and one that writes in place
	if err := os.WriteFile(manifestPath(root), []byte(`{"schema":1,"importMap":{"x":"/y","z":"/w"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := batches(); len(got) == 0 {
		t.Fatal("a hand edit in place woke no batch")
	}
	reads(2)
	// and xbind's next change starts from the person's
	if err := r.MutateWorkspace(func(ws *WorkspaceManifest) { ws.ImportMap["q"] = "/r" }); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, manifestPath(root)); !strings.Contains(got, `"z": "/w"`) || !strings.Contains(got, `"q": "/r"`) {
		t.Errorf("xbind's change after a hand edit:\n%s", got)
	}
}

// A read that starts while a write is between its journal and its file
// waits for the whole write, then reads the new manifest. Unordered, it
// would find the journal and copy it to the file itself — and, slower than
// the write and the next one, put this manifest back over the next (a lost
// change).
func TestWorkspaceManifestReadWaitsForWrite(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	read := make(chan []byte, 1)
	afterManifestJournal = func() {
		afterManifestJournal = nil
		go func() {
			b, _ := readWorkspaceManifest(root)
			read <- b
		}()
		select {
		case b := <-read:
			t.Errorf("a read ran in the middle of a write: %q", b)
			read <- b
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Cleanup(func() { afterManifestJournal = nil })
	if err := r.MutateWorkspace(setImports(4)); err != nil {
		t.Fatal(err)
	}
	var ws WorkspaceManifest
	if err := json.Unmarshal(<-read, &ws); err != nil || len(ws.ImportMap) != 4 {
		t.Errorf("the read after the write: %v %v", ws.ImportMap, err)
	}
}

// A change made while a journal is there that holds no manifest (a disk
// that lost it) is written whole over it: the change is in effect and on
// disk, and no journal is left.
func TestWorkspaceManifestWriteOverBadJournal(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	if err := os.WriteFile(ManifestJournal(root), []byte(`{"sch`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.MutateWorkspace(setImports(5)); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if got := len(r.Workspace().ImportMap); got != 5 {
		t.Errorf("%d entries, want 5", got)
	}
	if _, err := os.Lstat(ManifestJournal(root)); !os.IsNotExist(err) {
		t.Errorf("a journal is left: %v", err)
	}
}
