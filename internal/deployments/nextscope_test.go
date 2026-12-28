package deployments

import (
	"errors"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// covers D440 — a version with the tile's first scope.json finds its
// directory a scope when it starts, and that is all there is to it: the scope
// is empty, the tile's component keeps the one it has, and after a start that
// fails the directory is no scope again. So for an imported tile's update;
// where the file was saved a moment before the deploy, one scan finds it.
func TestVersionWithTheFirstScope(t *testing.T) {
	type seen struct {
		scope     bool   // the directory is a scope
		declares  int    // … with so many resources
		component string // the component's scope
		view      string // the starting view's
	}
	run := func(f *opsFx, tile string, deploy func()) seen {
		f.t.Helper()
		started, hold := make(chan string, 1), make(chan struct{})
		f.run.set(func(r *fakeRunner) { r.started, r.before = started, hold })
		defer f.run.set(func(r *fakeRunner) { r.started, r.before = nil, nil })
		done := make(chan struct{})
		go func() { defer close(done); deploy() }()
		tree := <-started
		c := mustComp(f.t, f, tile)
		s := seen{component: c.Scope}
		sm, ok := f.reg.Scopes()[tile]
		if s.scope = ok; ok {
			s.declares = len(sm.Resources)
		}
		root, err := f.p.store().Materialize(tile, tree)
		if err == nil {
			var v *registry.Component
			if v, err = f.reg.View(c, registry.ViewCode{Tree: tree, Root: root}); err == nil {
				s.view = v.Scope
			}
		}
		if err != nil {
			f.t.Error(err)
		}
		close(hold)
		<-done
		return s
	}
	const scope = `{"resources":{"db":{"type":"sqlite"}}}`
	v2 := map[string]string{"scope.json": scope, "main.go": "package main // v2\n"}

	t.Run("an imported tile's update", func(t *testing.T) {
		f := newImportFx(t, true)
		f.create(calTile, map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n", "go.mod": "module cal\n"})
		f.run.set(func(r *fakeRunner) { r.fail = errors.New("the backend exited before it listened") })
		install := func() {
			if _, _, err := f.install(calTile, v2, ImportInstall{}); err != nil {
				t.Error(err)
			}
		}
		if got := run(f, calTile, install); got != (seen{scope: true, view: calTile}) {
			t.Errorf("while the version starts: %+v", got)
		}
		if f.reg.HasScope(calTile) || mustComp(t, f, calTile).Scope != "" {
			t.Error("after the failed start the directory is still a scope")
		}
		f.run.set(func(r *fakeRunner) { r.fail = nil })
		install2 := func() {
			if _, _, err := f.install(calTile, map[string]string{"main.go": "package main // v3\n"}, ImportInstall{}); err != nil {
				t.Error(err)
			}
		}
		if got := run(f, calTile, install2); got != (seen{scope: true, view: calTile}) {
			t.Errorf("while the next version starts: %+v", got)
		}
		if c := mustComp(t, f, calTile); c.Scope != calTile || len(f.reg.Scopes()[calTile].Resources) != 1 {
			t.Errorf("once it runs the tile's scope is %q, declaring %v", c.Scope, f.reg.Scopes()[calTile])
		}
		if n := f.p.NextScopes(); len(n) != 0 {
			t.Errorf("tiles still told ahead: %v", n)
		}
	})

	t.Run("saved a moment ago", func(t *testing.T) {
		f := newOpsFx(t, true)
		f.settle(opAPI, f.must(ownerP, OpPause, &PauseRequest{Tile: opAPI}))
		f.write(opAPI+"/scope.json", scope) // and no scan
		f.write(opAPI+"/main.go", "package main // v2\n")
		reload := func() { f.settle(opAPI, f.must(ownerP, OpReloadNow, &ReloadNowRequest{Tile: opAPI})) }
		if got := run(f, opAPI, reload); got != (seen{scope: true, component: opAPI, view: opAPI}) {
			t.Errorf("while the version starts: %+v", got)
		}
		if n := len(f.reg.Scopes()[opAPI].Resources); n != 1 {
			t.Errorf("once it runs the scope declares %d resources", n)
		}
	})
}
