package xbinagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func writeExe(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A test's stand-in wins over everything, with its arguments.
func TestProgramStandIn(t *testing.T) {
	p := New(Options{StandIn: []string{"/bin/fakeacp", "--steer"}, Release: "/nope/wsagent-x", Dev: true})
	w := p.Where()
	if w.Path != "/bin/fakeacp" || len(w.Args) != 1 || w.Args[0] != "--steer" || w.Pending || w.Why != "" {
		t.Fatalf("where %+v", w)
	}
	if got, err := p.Wait(context.Background()); err != nil || got != "/bin/fakeacp" {
		t.Fatalf("wait %q %v", got, err)
	}
}

// The release's build: there at once, checked before its first use and
// again only when the file changes; a file that fails the check fails the
// start, with why.
func TestProgramRelease(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "wsagent-0123")
	writeExe(t, bin)
	var checks atomic.Int32
	bad := false
	p := New(Options{Release: bin, Dev: true, Verify: func() error {
		checks.Add(1)
		if bad {
			return errors.New("its SHA-256 differs")
		}
		return nil
	}})
	if w := p.Where(); w.Path != bin || w.Pending || w.Why != "" {
		t.Fatalf("where %+v", w)
	}
	for range 3 {
		if got, err := p.Wait(context.Background()); err != nil || got != bin {
			t.Fatalf("wait %q %v", got, err)
		}
	}
	if n := checks.Load(); n != 1 {
		t.Fatalf("checked %d times, want once while the file is the same", n)
	}
	bad = true
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n# changed\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Wait(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a changed file passed: %v", err)
	}
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Wait(context.Background()); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Fatalf("a missing file: %v", err)
	}
}

// No build in the install and none compiled here: unavailable, with why.
func TestProgramMissing(t *testing.T) {
	for _, c := range []struct {
		o    Options
		want string
	}{
		{Options{Missing: "this xbin install has no build of xbin Agent (x is missing)"}, "x is missing"},
		{Options{}, "reinstall the release bundle"},
		{Options{Dev: true}, "reinstall the release bundle"}, // a development xbind with nothing to compile with
	} {
		p := New(c.o)
		if w := p.Where(); !strings.Contains(w.Why, c.want) || w.Path != "" {
			t.Errorf("%+v: where %+v", c.o, w)
		}
		if _, err := p.Wait(context.Background()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: wait %v", c.o, err)
		}
	}
	var nilP *Program
	if w := nilP.Where(); w.Why == "" {
		t.Error("a nil program has a path")
	}
	if _, err := nilP.Wait(context.Background()); err == nil {
		t.Error("a nil program waits for nothing")
	}
}

// A development build: pending until made; made once for every start that
// waits at the same time, into its directory whole; kept for the next boot
// of the same source; the builds of other sources removed.
func TestProgramDevBuild(t *testing.T) {
	root := DevRoot(t.TempDir())
	old := filepath.Join(root, "olderdigest")
	writeExe(t, filepath.Join(old, ProgramName))
	dir := filepath.Join(root, "thisdigest")
	release := make(chan struct{})
	var builds atomic.Int32
	compile := func(ctx context.Context, out string) error {
		builds.Add(1)
		if filepath.Dir(out) != dir || !strings.HasPrefix(filepath.Base(out), ProgramName+".tmp-") {
			return errors.New("built to " + out)
		}
		<-release
		return os.WriteFile(out, []byte("#!/bin/sh\n"), 0o755)
	}
	p := New(Options{Dev: true, DevDir: dir, Compile: compile})
	w := p.Where()
	if w.Path != filepath.Join(dir, ProgramName) || !w.Pending || w.Why != "" {
		t.Fatalf("where %+v", w)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("the directory a session binds isn't there: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Wait(context.Background())
			errs <- err
		}()
	}
	// a start that gives up doesn't end the build the others wait for
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled wait: %v", err)
	}
	for deadline := time.Now().Add(5 * time.Second); builds.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no build started")
		}
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := builds.Load(); n != 1 {
		t.Fatalf("%d builds, want one for every waiting start", n)
	}
	if w := p.Where(); w.Pending || w.Path != filepath.Join(dir, ProgramName) {
		t.Fatalf("after the build: %+v", w)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("another source's build is left: %v", err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != ProgramName {
		t.Fatalf("the build's directory holds %v", ents)
	}
	// the next boot of the same source builds nothing
	again := New(Options{Dev: true, DevDir: dir, Compile: func(context.Context, string) error { builds.Add(1); return nil }})
	if w := again.Where(); w.Pending {
		t.Fatal("a kept build is pending again")
	}
	if _, err := again.Wait(context.Background()); err != nil || builds.Load() != 1 {
		t.Fatalf("a kept build was made again: %v, %d builds", err, builds.Load())
	}
}

// A failed development build is the answer for a minute — listings say
// why, starts fail with the compiler's words — then a start tries again.
func TestProgramDevBuildFails(t *testing.T) {
	dir := filepath.Join(DevRoot(t.TempDir()), "d")
	var builds atomic.Int32
	fail := true
	p := New(Options{Dev: true, DevDir: dir, Compile: func(ctx context.Context, out string) error {
		builds.Add(1)
		if fail {
			_ = os.WriteFile(out, []byte("half"), 0o644)
			return errors.New("./tile_mode.go:12: undefined: x\nmore")
		}
		return os.WriteFile(out, []byte("#!/bin/sh\n"), 0o755)
	}})
	now := time.Unix(1000, 0)
	p.now = func() time.Time { return now }
	if _, err := p.Wait(context.Background()); err == nil || !strings.Contains(err.Error(), "undefined: x") {
		t.Fatalf("wait: %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("a failed build left %v", ents)
	}
	if w := p.Where(); w.Pending || !strings.Contains(w.Why, "development build failed: ./tile_mode.go:12: undefined: x") || strings.Contains(w.Why, "more") {
		t.Fatalf("where after a failure: %+v", w)
	}
	if _, err := p.Wait(context.Background()); err == nil || builds.Load() != 1 {
		t.Fatalf("a start within the minute built again: %v, %d", err, builds.Load())
	}
	now = now.Add(retryAfter + time.Second)
	fail = false
	if w := p.Where(); !w.Pending || w.Why != "" {
		t.Fatalf("where after the minute: %+v", w)
	}
	if _, err := p.Wait(context.Background()); err != nil || builds.Load() != 2 {
		t.Fatalf("the retry: %v, %d builds", err, builds.Load())
	}
}
