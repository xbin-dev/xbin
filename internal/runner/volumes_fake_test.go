package runner

// The data plane as the runner's tests have it: a version's volumes are had
// for real (internal/resenc), over gocryptfs and FUSE made of a map
// (resenctest), which fails the test when a view is taken from under a
// sandbox, or two gocryptfs run on one ciphertext.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

// tileVolumes are the volumes of a runner's workspace: one behind each folder
// that a version's env names.
type tileVolumes struct {
	t    testing.TB
	m    *resenc.Manager
	k    *resenctest.Kernel
	root string

	mu sync.Mutex
	// behind says what is behind the folders of a version of view v of
	// deployment dep, by the folder; one it doesn't name is itself.
	behind func(v *registry.Component, dep string) map[string]ResBind
	single bool                   // the mode that versions want
	refuse func(dir string) error // why the volume at dir can't be had
	told   func(what string)      // hears of each call, and of what came of it
	mortal bool                   // views go from under those who have them, by the test's own doing
	binds  map[*instance][]*resenctest.Bind
}

func newTileVolumes(t testing.TB, root string) *tileVolumes {
	m, k := resenctest.New(t, root, func(label string) ([]byte, error) {
		key := sha256.Sum256([]byte(label))
		return key[:], nil
	})
	return &tileVolumes{t: t, m: m, k: k, root: root, binds: map[*instance][]*resenctest.Bind{}}
}

// giveVolumes has r's versions have their volumes.
func giveVolumes(t testing.TB, r *Runner) *tileVolumes {
	vs := newTileVolumes(t, r.Root)
	vs.give(r)
	return vs
}

// volumesOf are the volumes that runners were given, for had.
var volumesOf sync.Map // *Runner → *tileVolumes

// had is what a generation of view c whose env is env has while the test runs:
// nothing, where r was given no volumes or it can't have them.
func had(r *Runner, c *registry.Component, env []string) *VolumeHold {
	vs, ok := volumesOf.Load(r)
	if !ok {
		return nil
	}
	h, err := vs.(*tileVolumes).hold(c, r.viewDeployment(c), "the test", 0, env)
	if err != nil {
		return nil
	}
	vs.(*tileVolumes).t.Cleanup(h.Release)
	return h
}

func (vs *tileVolumes) give(r *Runner) {
	volumesOf.Store(r, vs)
	vs.t.Cleanup(func() { volumesOf.Delete(r) })
	r.HoldVolumes = func(v *registry.Component, dep, part, who string, wait time.Duration) (*VolumeHold, error) {
		return vs.hold(v, dep, who, wait, r.genEnv(v, dep))
	}
}

// hold is what HoldVolumes answers a version whose env is env.
func (vs *tileVolumes) hold(v *registry.Component, dep, who string, wait time.Duration, env []string) (h *VolumeHold, err error) {
	vs.mu.Lock()
	behind, single, refuse, told := map[string]ResBind{}, vs.single, vs.refuse, vs.told
	if vs.behind != nil {
		behind = vs.behind(v, dep)
	}
	vs.mu.Unlock()
	if told != nil {
		defer func() {
			what := "held"
			if err != nil {
				what = "refused"
			}
			told(fmt.Sprintf("%s, waiting %s: %s", who, wait, what))
		}()
	}
	h = &VolumeHold{Binds: map[string]ResBind{}}
	var others *resenc.InUseError
	for _, e := range env {
		k, dir, ok := strings.Cut(e, "=")
		if !ok || !strings.HasPrefix(k, "XBIN_RES_") || !strings.HasPrefix(dir, vs.root+"/") {
			continue
		}
		if dir = filepath.Clean(dir); strings.HasSuffix(dir, ".sqlite") {
			dir = filepath.Dir(dir)
		}
		b, ok := behind[dir]
		if !ok {
			b = ResBind{Src: dir}
		}
		if _, done := h.Binds[dir]; done {
			continue
		}
		if h.Binds[dir] = b; b.Omit {
			continue
		}
		var held *resenc.Held
		err := error(nil)
		if refuse != nil {
			err = refuse(b.Src)
		}
		if err == nil {
			held, err = vs.use(b.Src, who, wait, single)
		}
		if in := (*resenc.InUseError)(nil); errors.As(err, &in) && in.OtherMode {
			if others == nil {
				others = &resenc.InUseError{OtherMode: true}
			}
			others.Volumes, others.By = append(others.Volumes, in.Volumes...), append(others.By, in.By...)
			continue
		}
		if err != nil {
			h.Release()
			return nil, heldWords(v, err)
		}
		h.Held = append(h.Held, held)
	}
	if others != nil {
		h.Release()
		return nil, heldWords(v, others)
	}
	return h, nil
}

// heldError is the broker's way to say it.
type heldError struct {
	tile string
	err  error
}

func (e *heldError) Error() string {
	return "component " + e.tile + " is held: it uses the encrypted resource res:" + e.tile + "/db, and " + e.err.Error()
}
func (e *heldError) Unwrap() error { return e.err }

func heldWords(v *registry.Component, err error) error { return &heldError{v.Path, err} }

// use has the volume mounted whose view is at dir, a folder under
// .xbin/resenc.
func (vs *tileVolumes) use(dir, who string, wait time.Duration, single bool) (*resenc.Held, error) {
	rel, err := filepath.Rel(filepath.Join(vs.root, ".xbin", "resenc"), dir)
	if err != nil {
		return nil, err
	}
	return vs.m.Use(resenc.Volume{Label: rel, ScopeKey: filepath.ToSlash(filepath.Dir(rel)), Name: filepath.Base(rel), SingleTenant: single}, who, wait, nil)
}

// up has somebody have the volume at dir for the rest of the test: its view
// is a folder that the test can write into.
func (vs *tileVolumes) up(dirs ...string) {
	vs.t.Helper()
	for _, dir := range dirs {
		held, err := vs.use(dir, "the test", 0, vs.single)
		if err != nil {
			vs.t.Fatal(err)
		}
		vs.t.Cleanup(held.Release)
	}
}

// view is the folder of main's resource name of scope.
func (vs *tileVolumes) view(scopeKey, name string) string {
	return filepath.Join(vs.root, ".xbin", "resenc", filepath.FromSlash(scopeKey), name)
}

// sandboxes has the generations of an engine bind their volumes once they are
// up, as a sandbox does, and lose them with their process (ends is the
// engine's).
func (vs *tileVolumes) sandboxes(e *engine, ends *func(*instance)) {
	healthy := e.healthy
	ended := map[*instance]bool{}
	e.healthy = func(c *registry.Component, inst *instance) error {
		vs.mu.Lock()
		if inst.hold != nil && !ended[inst] {
			for _, v := range inst.hold.Held {
				b, err := vs.k.Bind(v.Dir)
				if err == nil {
					vs.binds[inst] = append(vs.binds[inst], b)
				} else if !vs.mortal {
					vs.t.Errorf("g%d of %s: %v", inst.gen, c.Path, err)
				}
			}
		}
		vs.mu.Unlock()
		return healthy(c, inst)
	}
	*ends = func(inst *instance) {
		vs.mu.Lock()
		binds := vs.binds[inst]
		delete(vs.binds, inst)
		ended[inst] = true
		vs.mu.Unlock()
		for _, b := range binds {
			if err := b.Write(); err != nil && !vs.mortal {
				vs.t.Errorf("g%d lost its last write: %v", inst.gen, err)
			}
			b.Close()
		}
	}
}

// nobody wants every volume let go.
func (vs *tileVolumes) nobody() {
	vs.t.Helper()
	if has := vs.m.Holders(); len(has) > 0 {
		vs.t.Errorf("volumes are still had: %v", has)
	}
}
