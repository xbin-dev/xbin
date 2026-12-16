package runner

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// BuildNow (D344): a build on demand that answers how it went, while the
// events and status rows say exactly what a save's rebuild makes them say.
func TestBuildNowResult(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, tp := newSeamRunner(t, c)
	ctx := context.Background()

	// nothing ran: it builds and starts all the same (a save wouldn't)
	res := r.BuildNow(ctx, c, "main")
	if !res.OK || res.Gen != 1 || res.Phase != "" || res.Error != "" || !res.Backend || res.Tile != "apps/x" || res.Deployment != "" {
		t.Fatalf("first build now: %+v", res)
	}
	if got := tp.take(); !reflect.DeepEqual(got, []string{"build-start apps/x", "build-ok apps/x"}) {
		t.Errorf("first build now's events: %q", got)
	}

	// running: a new generation replaces it
	res = r.BuildNow(ctx, c, "main")
	if !res.OK || res.Gen != 2 {
		t.Fatalf("second build now: %+v", res)
	}
	settle(t, r, f)
	if got := statusOf(r, "apps/x"); got != "healthy g2" {
		t.Errorf("status after a build now: %s", got)
	}
	tp.take()

	// a compile error: phase build, the compiler's words, the old generation keeps serving
	f.failNext("build", "apps/x", "main", 1)
	res = r.BuildNow(ctx, c, "main")
	if res.OK || res.Phase != PhaseBuild || res.Error != "fake compile error" || res.Gen != 2 {
		t.Fatalf("a failed build: %+v log %q", res, f.takeLog())
	}
	// …and what a save's failed rebuild says, unchanged: the events and the
	// row are a twin runner's that saw the same failure through Changed
	evs, row := tp.take(), statusOf(r, "apps/x")
	tc := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	twin, tf, ttp := newSeamRunner(t, tc)
	if _, err := twin.Ensure(ctx, tc); err != nil {
		t.Fatal(err)
	}
	if _, err := twin.Ensure(ctx, tc); err != nil {
		t.Fatal(err)
	}
	twin.Changed(tc)
	settle(t, twin, tf)
	ttp.take()
	tf.failNext("build", "apps/x", "main", 1)
	twin.Changed(tc)
	settle(t, twin, tf)
	if want := ttp.take(); !reflect.DeepEqual(evs, want) || len(want) != 2 {
		t.Errorf("a failed build now's events: %q, a save's: %q", evs, want)
	}
	if want := statusOf(twin, "apps/x"); row != want || row != "healthy g2 · build failed:\nfake compile error" {
		t.Errorf("the status row after a failed build now: %q, a save's: %q", row, want)
	}

	// built, but the backend never answered: phase start
	f.failNext("health", "apps/x", "main", 1)
	res = r.BuildNow(ctx, c, "main")
	if res.OK || res.Phase != PhaseStart || !strings.Contains(res.Error, "never answered") {
		t.Fatalf("a failed start: %+v", res)
	}
	tp.take()

	// and it recovers: the failure doesn't stick to the next build now
	res = r.BuildNow(ctx, c, "main")
	if !res.OK || res.Phase != "" || res.Error != "" {
		t.Fatalf("a build now after failures: %+v", res)
	}
	settle(t, r, f)
}

// A tile without a backend builds nothing: OK at once, Backend false.
func TestBuildNowNoBackend(t *testing.T) {
	c := &registry.Component{Path: "apps/page", Manifest: registry.Manifest{}}
	r, f, tp := newSeamRunner(t, c)
	res := r.BuildNow(context.Background(), c, "main")
	if !res.OK || res.Backend || res.Gen != 0 {
		t.Fatalf("a frontend-only tile: %+v", res)
	}
	if got := f.takeLog(); len(got) != 0 {
		t.Errorf("a frontend-only tile built: %q", got)
	}
	if got := tp.take(); len(got) != 0 {
		t.Errorf("a frontend-only tile's build now published %q", got)
	}
}

// A build now while a build runs waits for it, then for the build that
// follows it — whoever takes that one: Ensure answers the generation that
// serves while another caller's build runs, and build now's answer is the
// build that read its saves (a loaded machine once answered generation 1
// while the Ensure goroutine built generation 2).
func TestBuildNowAfterABuildUnderWay(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	parked := func(what string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for f.parkedTile() == "" && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if f.parkedTile() == "" {
			t.Fatalf("%s never parked", what)
		}
	}
	f.holdNextBuild()
	go func() { _, _ = r.Ensure(context.Background(), c) }()
	parked("the first build")
	done := make(chan BuildResult, 1)
	go func() { done <- r.BuildNow(context.Background(), c, "main") }()
	// build now marked the state dirty: whoever takes the next build reads its saves
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		s := r.state("apps/x")
		s.mu.Lock()
		dirty := s.dirty
		s.mu.Unlock()
		if dirty {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("build now never marked the state")
		}
	}
	// release the first build with the next one armed: it parks too, whoever takes it
	f.mu.Lock()
	first := f.release
	f.release, f.parked, f.hold = nil, "", make(chan struct{})
	f.mu.Unlock()
	close(first)
	parked("the second build")
	select {
	case res := <-done:
		t.Fatalf("build now answered while the build that reads its saves runs: %+v", res)
	case <-time.After(50 * time.Millisecond):
	}
	f.releaseBuild()
	res := <-done
	if !res.OK || res.Gen != 2 {
		t.Fatalf("build now after a build under way: %+v (log %q)", res, f.takeLog())
	}
	settle(t, r, f)
}

// The result's log lines: what the new generation printed after its start
// marker; on a failed start, the failed generation's lines.
func TestBuildNowLogLines(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	head := "--- gen 1 start 2026-12-16T10:00:00Z ---\nold line\n--- gen 2 start 2026-12-16T10:01:00Z ---\n"
	body := "listening\nready\n"
	if err := os.WriteFile(p, []byte(head+body+"--- gen 2 stopped: backend did not become healthy ---\n--- gen 3 start x ---\nthird\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := logLines(p, int64(len(head))); !reflect.DeepEqual(got[:2], []string{"listening", "ready"}) {
		t.Errorf("logLines: %q", got)
	}
	if got := genLogLines(p, 2); !reflect.DeepEqual(got, []string{"listening", "ready"}) {
		t.Errorf("genLogLines(2): %q", got)
	}
	if got := genLogLines(p, 3); !reflect.DeepEqual(got, []string{"third"}) {
		t.Errorf("genLogLines(3): %q", got)
	}
	if got := genLogLines(p, 9); got != nil {
		t.Errorf("genLogLines of a generation the log doesn't hold: %q", got)
	}
	// bounded: at most 30 lines
	var many strings.Builder
	many.WriteString("--- gen 1 start x ---\n")
	for i := 0; i < 100; i++ {
		many.WriteString("line\n")
	}
	if err := os.WriteFile(p, []byte(many.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := genLogLines(p, 1); len(got) != buildLogLines {
		t.Errorf("genLogLines kept %d lines, want %d", len(got), buildLogLines)
	}
}

// RecentLog: a deployment's log's last lines, oldest first; none before
// the backend ever started.
func TestRecentLog(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, _, _ := newSeamRunner(t, c)
	if got, err := r.RecentLog("apps/x", "main", 10); err != nil || got != nil {
		t.Fatalf("no log yet: %q %v", got, err)
	}
	p := filepath.Join(r.Root, filepath.FromSlash(deploymentLog("apps/x", "main")))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("a\nb\nc\nd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := r.RecentLog("apps/x", "main", 2); err != nil || !reflect.DeepEqual(got, []string{"c", "d"}) {
		t.Errorf("RecentLog 2: %q %v", got, err)
	}
	if got, _ := r.RecentLog("apps/x", "main", 0); !reflect.DeepEqual(got, []string{"d"}) {
		t.Errorf("RecentLog 0 (one line at least): %q", got)
	}
}
