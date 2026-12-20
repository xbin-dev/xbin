package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// An asked-for stop (D387) is no crash: the generation ends, the crash
// watch counts nothing, and the next request starts the backend again, as
// after an idle stop. A crash, beside it, is counted.
func TestStopAskedIsNoCrash(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	ensure := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := r.EnsureGen(ctx, c); err != nil {
			t.Fatal(err)
		}
		settle(t, r, f)
	}
	crashes := func() int {
		s := r.existingStateOf("apps/x", util.MainDeployment)
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.crashes)
	}
	ensure()
	for i := 0; i < crashLimit+1; i++ { // more asked-for stops than the breaker's limit
		if !r.StopAsked("apps/x", util.MainDeployment) {
			t.Fatalf("stop %d: nothing was running", i)
		}
		settle(t, r, f)
		if n := crashes(); n != 0 {
			t.Fatalf("stop %d: %d crashes counted", i, n)
		}
		if st := statusOf(r, "apps/x"); st == "failed" {
			t.Fatalf("stop %d: the breaker tripped", i)
		}
		ensure() // the next request starts it again
	}
	if log := strings.Join(f.takeLog(), "\n"); strings.Count(log, "start apps/x main") != crashLimit+2 {
		t.Errorf("starts: %s", log)
	}
	if r.StopAsked("apps/none", util.MainDeployment) {
		t.Error("a tile that never ran: stopped")
	}
	f.crash("apps/x", "main")
	settle(t, r, f)
	if n := crashes(); n != 1 {
		t.Errorf("a crash beside: %d counted, want 1", n)
	}
}

// NoteLog writes main's log, made when missing, and a partition's or
// another deployment's only where it exists.
func TestNoteLog(t *testing.T) {
	root := t.TempDir()
	r := &Runner{Root: root}
	r.NoteLog("apps/x", "main", "", "a workspace admin (ada) sent TERM to process 7 (sleep)")
	b, err := os.ReadFile(filepath.Join(root, ".xbin", "log", util.CompKey("apps/x")+".log"))
	if err != nil || !strings.HasPrefix(string(b), "--- a workspace admin (ada) sent TERM to process 7 (sleep) ") {
		t.Fatalf("main's log: %q %v", b, err)
	}
	r.NoteLog("apps/x", "dev", "", "dev")
	r.NoteLog("apps/x", "main", "p-0123", "partition")
	var made []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			made = append(made, p)
		}
		return nil
	})
	if !slices.Equal(made, []string{filepath.Join(root, ".xbin", "log", util.CompKey("apps/x")+".log")}) {
		t.Errorf("files: %v", made)
	}
}
