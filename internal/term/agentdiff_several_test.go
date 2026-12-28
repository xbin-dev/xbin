package term

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/watch"
)

// snapsRig is a session's snapshots on three tiles that are repositories and one
// that isn't.
func snapsRig(t *testing.T, written func(root string) WatchTiles) (root string, s *snapper, got chan agent.Event, set tileSet) {
	t.Helper()
	root = t.TempDir()
	for _, d := range []string{"apps/x", "apps/a", "apps/b", "apps/plain"} {
		dir := filepath.Join(root, d)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if d != "apps/plain" {
			gitRepo(t, dir)
		}
	}
	m := NewManager(root, nil)
	if written != nil {
		m.Written = written(root)
	}
	ses := &Session{Cwd: "apps/x", tile: "apps/x", others: []otherTile{{tile: "apps/a"}, {tile: "apps/b"}, {tile: "apps/plain"}}}
	got = make(chan agent.Event, 16)
	s = m.newSnaps(ses, filepath.Join(root, "apps/x"), func(e agent.Event) { got <- e })
	if s == nil {
		t.Fatal("no snapshots of a session with tiles in git")
	}
	t.Cleanup(func() { endSnapper(s) })
	return root, s, got, ses.set()
}

func filesOf(t *testing.T, e agent.Event) (changes []FileChange, patch string, d map[string]any) {
	t.Helper()
	var v struct {
		Changes []FileChange
		Patch   struct{ Text string }
	}
	if err := json.Unmarshal(e.Data, &v); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(e.Data, &d)
	return v.Changes, v.Patch.Text, d
}

// One files.changed for a call and one for a turn, whatever tiles they
// changed: each change says its tile and is relative to it, the patch names
// each file under its tile's path, and a tile's own patch is that tile's.
func TestSeveralSnapshots(t *testing.T) {
	root, s, got, set := snapsRig(t, nil)
	write := func(p, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.turnStart(20 * time.Second)
	write("apps/x/main.go", "package main // x\n")
	write("apps/a/main.go", "package main // a\n")
	write("apps/plain/main.go", "package main // not in git\n")
	s.observe(ev(agent.EvToolCall, map[string]any{"id": "t1", "kind": "execute", "status": "running"}))
	s.observe(ev(agent.EvToolUpdate, map[string]any{"id": "t1", "status": "completed"}))
	s.syncFor(20 * time.Second)
	changes, patch, d := filesOf(t, <-got)
	want := []FileChange{{Tile: "apps/x", Path: "main.go", Status: "modified", Add: 1, Del: 1}, {Tile: "apps/a", Path: "main.go", Status: "modified", Add: 1, Del: 1}}
	if d["toolCallId"] != "t1" || !reflect.DeepEqual(changes, want) {
		t.Errorf("the call: %v %+v", d["toolCallId"], changes)
	}
	for _, p := range []string{"--- a/apps/x/main.go", "+++ b/apps/a/main.go", "+package main // a"} {
		if !strings.Contains(patch, p) {
			t.Errorf("the patch lacks %q:\n%s", p, patch)
		}
	}
	write("apps/b/new.txt", "new\n")
	s.observe(ev(agent.EvTurnEnd, map[string]any{"turn": 1}))
	s.syncFor(20 * time.Second)
	changes, _, d = filesOf(t, <-got)
	var tiles []string
	for _, c := range changes {
		tiles = append(tiles, c.Tile+"/"+c.Path)
	}
	if d["turn"] != float64(1) || !reflect.DeepEqual(tiles, []string{"apps/x/main.go", "apps/a/main.go", "apps/b/new.txt"}) {
		t.Errorf("the turn: %v %v", d["turn"], tiles)
	}

	ctx := context.Background()
	one, _, err := s.fullDiffOn(ctx, set, "apps/a", "turn:1", "")
	if err != nil || !strings.Contains(string(one), "+++ b/main.go") || strings.Contains(string(one), "// x") {
		t.Errorf("apps/a's patch: %v\n%s", err, one)
	}
	if b, _, err := s.fullDiffOn(ctx, set, "apps/a", "turn:1", "main.go"); err != nil || len(b) == 0 {
		t.Errorf("one file of apps/a's: %v", err)
	}
	all, _, err := s.fullDiffOn(ctx, set, "", "turn:1", "")
	if err != nil || !strings.Contains(string(all), "+++ b/apps/x/main.go") || !strings.Contains(string(all), "+++ b/apps/b/new.txt") {
		t.Errorf("all of it: %v\n%s", err, all)
	}
	if _, _, err := s.fullDiffOn(ctx, set, "", "turn:1", "main.go"); err == nil || errors.Is(err, ErrNoDiff) {
		t.Errorf("a path with no tile: %v", err)
	}
	for _, tile := range []string{"apps/plain", "apps/none"} {
		if _, _, err := s.fullDiffOn(ctx, set, tile, "turn:1", ""); !errors.Is(err, ErrNoDiff) {
			t.Errorf("%s: %v", tile, err)
		}
	}
	if _, _, err := s.fullDiffOn(ctx, set, "apps/b", "tool:t1", ""); !errors.Is(err, ErrNoDiff) {
		t.Errorf("a tile that call didn't change: %v", err)
	}
	dirs := []string{}
	for _, sn := range s.each() {
		dirs = append(dirs, sn.gitDir)
	}
	endSnapper(s)
	for _, d := range dirs {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("%s outlives the session", d)
		}
	}
}

// After a tool call only the tiles that were written are looked at — as the
// workspace's watcher tells them, up to that call's end —, and at the turn's
// end every one is, so a write the watcher doesn't report is there too.
func TestSeveralSnapshotsLookAtWhatWasWritten(t *testing.T) {
	asked := make(chan []string, 16)
	root, s, got, _ := snapsRig(t, func(root string) WatchTiles {
		w, err := watch.New(root, time.Hour) // (its batches are nobody's here)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return func(tiles []string) (func(context.Context) []string, func()) {
			tr := w.Track(tiles)
			return func(ctx context.Context) []string {
				out := tr.Written(ctx)
				asked <- out
				return out
			}, tr.Stop
		}
	})
	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, p), []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	call := func(id string) {
		s.observe(ev(agent.EvToolCall, map[string]any{"id": id, "kind": "execute", "status": "completed"}))
		s.syncFor(20 * time.Second)
	}
	if err := os.Mkdir(filepath.Join(root, "apps/b/.dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.turnStart(20 * time.Second)
	for len(asked) > 0 {
		<-asked
	}
	write("apps/a/main.go")
	call("t1")
	if tiles := <-asked; !reflect.DeepEqual(tiles, []string{"apps/a"}) {
		t.Errorf("after a write in apps/a: written %v", tiles)
	}
	if changes, _, _ := filesOf(t, <-got); len(changes) != 1 || changes[0].Tile != "apps/a" {
		t.Errorf("the call changed %+v", changes)
	}
	write("apps/b/.dir/file") // (in a dot directory: the watcher tells of it no more than live reload hears of it)
	call("t2")
	<-asked
	s.observe(ev(agent.EvTurnEnd, map[string]any{"turn": 1}))
	s.syncFor(20 * time.Second)
	var files []string
	for len(got) > 0 {
		changes, _, d := filesOf(t, <-got)
		if d["turn"] == nil { // the call wrote in none the watcher told of, so none was looked at
			t.Errorf("the second call: %v %+v", d["toolCallId"], changes)
			continue
		}
		for _, c := range changes {
			files = append(files, c.Tile+"/"+c.Path)
		}
	}
	if !slices.Contains(files, "apps/b/.dir/file") || !slices.Contains(files, "apps/a/main.go") {
		t.Errorf("the turn changed %v", files)
	}
}
