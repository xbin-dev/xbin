package runner

import (
	"slices"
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
