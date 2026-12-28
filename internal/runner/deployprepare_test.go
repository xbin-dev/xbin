package runner

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// covers D440 — what a checkpoint declares is made ready (Prepare) once it is
// built and before anything of the running generation is touched, a VM's stop
// included; a refusal fails the deploy with its reason and stops, starts and
// commits nothing. Whoever prepared is told once how the start ended: the
// record names the new code, or a start or a commit failed. A deployment
// without a generation prepares nothing: its next request starts it, after
// the record moved.
func TestDeployPreparesBeforeTheStart(t *testing.T) {
	rig := func(t *testing.T, vm bool) *deployRig {
		g := newDeployRig(t, goMan)
		if vm {
			man := registry.Manifest{Runtime: "go", VM: &registry.VMOpt{On: true}}
			g.mans["c1"], g.mans["c2"] = man, man
			db := filepath.Join(g.f.root, ".xbin", "resenc", "workspace", "db", "db.sqlite")
			if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
				t.Fatal(err)
			}
			setMounted(t, filepath.Dir(db), true)
			g.r.EnvForComponent = func(*registry.Component) []string { return []string{"XBIN_RES_DB=" + db} }
		}
		return g
	}
	const ready = "prepare main@c2"
	var ended []bool
	prepare := func(g *deployRig, err error) {
		ended = nil
		g.r.Prepare = func(v *registry.Component, dep string) (func(bool), error) {
			g.f.mu.Lock()
			defer g.f.mu.Unlock()
			g.f.log = append(g.f.log, "prepare "+dep+"@"+ckName(filepath.Base(v.CodeRoot)))
			return func(runs bool) { ended = append(ended, runs) }, err
		}
	}
	for name, vm := range map[string]bool{"beside the old one": false, "the old one stops first": true} {
		t.Run(name, func(t *testing.T) {
			g := rig(t, vm)
			g.ensure()
			if err := g.pause("c1"); err != nil {
				t.Fatal(err)
			}
			g.settle()
			g.takeAll()
			prepare(g, nil)
			if err := g.deployPinned("c2"); err != nil {
				t.Fatal(err)
			}
			g.settle()
			want := []string{c2b, ready, st(3), sp(2)}
			if vm {
				want = []string{c2b, ready, sp(2), st(3)}
			}
			g.expectLog(want, false)
			if !slices.Equal(ended, []bool{true}) {
				t.Errorf("told of the end of a start that ran: %v", ended)
			}

			g = rig(t, vm)
			g.ensure()
			if err := g.pause("c1"); err != nil {
				t.Fatal(err)
			}
			g.settle()
			g.takeAll()
			sealed := errors.New("component apps/x is held: the vault is sealed")
			prepare(g, sealed)
			if err := g.deployPinned("c2"); !errors.Is(err, sealed) {
				t.Fatalf("the deploy answered %v, want the reason", err)
			}
			g.settle()
			g.expect([]string{c2b, ready}, nil, []string{"build running", "start running", "start failed: " + sealed.Error()})
			if got, rec := g.served(), g.record(); got != "healthy g2 c1" || rec != "c1" {
				t.Errorf("after the refusal: served %s, record %s; want c1's generation untouched", got, rec)
			}
		})
	}

	for name, fail := range map[string]func(*deployRig) error{
		"a start that fails": func(g *deployRig) error {
			g.f.failNext("health", g.c.Path, "main", 1)
			return g.deployPinned("c2")
		},
		"a commit that fails": func(g *deployRig) error {
			return g.deploy(Code{Tree: tree("c2")}, func() error { return errors.New("the record moved on") })
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := rig(t, false)
			g.ensure()
			if err := g.pause("c1"); err != nil {
				t.Fatal(err)
			}
			g.settle()
			prepare(g, nil)
			if fail(g) == nil {
				t.Fatal("the deploy answered no error")
			}
			g.settle()
			if !slices.Equal(ended, []bool{false}) || g.record() != "c1" {
				t.Errorf("told of the end: %v, the record names %s; want the failure alone, and c1", ended, g.record())
			}
		})
	}

	t.Run("nothing runs", func(t *testing.T) {
		g := rig(t, false)
		if err := g.pause("c1"); err != nil {
			t.Fatal(err)
		}
		g.settle()
		g.takeAll()
		prepare(g, nil)
		if err := g.deployPinned("c2"); err != nil {
			t.Fatal(err)
		}
		g.settle()
		g.expectLog([]string{c2b}, false)
	})
}
