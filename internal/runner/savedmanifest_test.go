package runner

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// A tile's code is saved, and its xbin.json while that is built. The rebuild of
// the first save goes on with the second one's, and came with the manifest from
// before: what serves in the end is what is saved. (It ran without the
// resource, the entry or the VM that the second save had given it, until the
// next one.)
func TestABuildTakesTheManifestAsSaved(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	var mu sync.Mutex
	var built []string // the entry of each build
	build := r.engine.build
	r.engine.build = func(c *registry.Component) (string, error) {
		mu.Lock()
		built = append(built, c.Manifest.Entry)
		mu.Unlock()
		return build(c)
	}
	if got := answer(r.Ensure(t.Context(), c)); got != "g1" {
		t.Fatal(got)
	}
	f.holdNextBuild()
	r.Changed(c)
	waitFor(t, "its build", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.parked != "" })
	next := *c
	next.Manifest.Entry = "./cmd/server"
	saved(t, r, &next)
	s := r.state("apps/x")
	s.mu.Lock()
	r.markLocked(s) // the second save, whose own rebuild comes too late to take the build
	s.mu.Unlock()
	f.releaseBuild()
	settle(t, r, f)
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"", "", "./cmd/server"}; !slices.Equal(built, want) {
		t.Errorf("built with the entries %q, want %q", built, want)
	}
}

// A restart waits for its turn while the code is built, and the xbin.json is
// saved meanwhile: it takes that one, too.
func TestARestartTakesTheManifestAsSaved(t *testing.T) {
	g := newDeployRig(t, registry.Manifest{Runtime: "go"})
	if got := g.ensure(); got != "g1" {
		t.Fatal(got)
	}
	var mu sync.Mutex
	var started []string // the entry of each version
	start := g.r.engine.start
	g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		mu.Lock()
		started = append(started, c.Manifest.Entry)
		mu.Unlock()
		return start(c, bin, gen)
	}
	g.f.holdNextBuild()
	g.r.Changed(g.c)
	g.waitParked()
	done := make(chan error, 1)
	go func() { done <- g.r.Restart(t.Context(), g.c, "main", nil) }()
	s := g.r.state("apps/x")
	waitFor(t, "the restart to wait for its turn", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.tog.turns == 1 })
	next := *g.c
	next.Manifest.Entry = "./cmd/server"
	saved(t, g.r, &next)
	s.mu.Lock()
	g.r.markLocked(s) // the save, whose own rebuild comes after the restart
	s.mu.Unlock()
	g.f.releaseBuild()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	g.settle()
	mu.Lock()
	defer mu.Unlock()
	if last := started[len(started)-1]; last != "./cmd/server" {
		t.Errorf("started with the entries %q", started)
	}
}

// A grant changes hands as a deploy begins, and the deploy fails: what serves on is
// from before the grant, so it is started again. The deploy had taken the mark for
// itself, and nobody did: a tile kept what had just been revoked.
func TestAGrantOutlivesADeployThatFails(t *testing.T) {
	for _, step := range []string{"build", "health"} {
		g := newDeployRig(t, registry.Manifest{Runtime: "go"})
		g.ensure()
		if err := g.pause("c1"); err != nil {
			t.Fatal(err)
		}
		g.settle()
		s := g.r.state("apps/x")
		if err := takeTurn(t.Context(), s); err != nil { // somebody builds
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- g.deployPinned("c2") }()
		waitFor(t, "the deploy to wait for its turn", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.tog.turns == 1 })
		s.mu.Lock()
		g.r.markLocked(s) // the grant, whose own rebuild comes after the deploy
		s.mu.Unlock()
		g.f.failNext(step, "apps/x", "main", 1)
		releaseTurn(s)
		if err := <-done; err == nil {
			t.Fatal("the deploy went through")
		}
		if got := g.served(); got != "healthy g2 c1" {
			t.Errorf("%s: %s serves on", step, got)
		}
		g.ensure() // the grant's rebuild
		g.settle()
		if got := g.served(); !strings.HasSuffix(got, " c1") || strings.HasPrefix(got, "healthy g2 ") {
			t.Errorf("%s: then %s serves, which hasn't heard of the grant", step, got)
		}
	}
}

// The save took the tile's backend away. That is no backend that doesn't build,
// and nobody is told of one.
func TestABackendTakenAwayWhileItIsBuilt(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, tp := newSeamRunner(t, c)
	build := r.engine.build
	r.engine.build = func(c *registry.Component) (string, error) {
		if !c.HasBackend() {
			return r.build(c) // the real one, which knows no such runtime
		}
		return build(c)
	}
	if got := answer(r.Ensure(t.Context(), c)); got != "g1" {
		t.Fatal(got)
	}
	f.holdNextBuild()
	r.Changed(c)
	waitFor(t, "its build", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.parked != "" })
	r.Changed(c) // saved again: built after this one
	next := *c
	next.Manifest = registry.Manifest{}
	saved(t, r, &next)
	r.Changed(&next)
	f.releaseBuild()
	settle(t, r, f)
	if got := statusOf(r, "apps/x"); strings.Contains(got, "unknown runtime") {
		t.Errorf("the status: %s", got)
	}
	for _, e := range tp.take() {
		if strings.HasPrefix(e, "build-error") {
			t.Errorf("told of %s", e)
		}
	}
}
