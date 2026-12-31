package tilesbx

import (
	"crypto/sha256"
	"fmt"
	"path"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
	"github.com/xbin-dev/xbin/internal/util"
)

// fakeVolumes are the volumes behind the resources that the fakes answer
// (ResourceMount): had for real (internal/resenc), over gocryptfs and FUSE
// made of a map, which fails the test when a view is taken from under a
// sandbox.
type fakeVolumes struct {
	t    testing.TB
	m    *resenc.Manager
	k    *resenctest.Kernel
	root string

	mu     sync.Mutex
	refuse error  // why none can be mounted
	held   func() // runs once a volume is had, before the start goes on
}

func newFakeVolumes(t testing.TB, root string) *fakeVolumes {
	m, k := resenctest.New(t, root, func(label string) ([]byte, error) {
		key := sha256.Sum256([]byte(label))
		return key[:], nil
	})
	t.Cleanup(func() {
		if has := m.Holders(); len(has) > 0 {
			t.Errorf("volumes are still had: %v", has)
		}
	})
	return &fakeVolumes{t: t, m: m, k: k, root: root}
}

func (v *fakeVolumes) HoldMount(tile, res, who string, wait time.Duration) (*resenc.Held, error) {
	v.mu.Lock()
	refuse, after := v.refuse, v.held
	v.mu.Unlock()
	if refuse != nil {
		return nil, fmt.Errorf("%s can't be mounted now: %w", res, refuse)
	}
	h, err := v.m.Use(resenc.Volume{Label: res, ScopeKey: util.ScopeKey(tile), Name: path.Base(res)}, who, wait, nil)
	if after != nil {
		after()
	}
	return h, err
}

// up has the volume behind res mounted for the rest of the test, and answers
// its view: a folder that the test can look into.
func (v *fakeVolumes) up(tile, res string) string {
	v.t.Helper()
	h, err := v.HoldMount(tile, res, "the test", 0)
	if err != nil {
		v.t.Fatal(err)
	}
	v.t.Cleanup(h.Release)
	return h.Dir
}

// bind binds what a sandbox binds of the views (their folders), until the
// answer is called.
func (v *fakeVolumes) bind(dirs ...string) (unbind func()) {
	var binds []*resenctest.Bind
	for _, dir := range dirs {
		if rel, err := filepath.Rel(filepath.Join(v.root, ".xbin", "resenc"), dir); err != nil || !filepath.IsLocal(rel) {
			continue
		}
		b, err := v.k.Bind(dir)
		if err != nil {
			v.t.Errorf("a sandbox: %v", err)
			continue
		}
		binds = append(binds, b)
	}
	return func() {
		for _, b := range binds {
			b.Close()
		}
	}
}

// withVolumes answers the question as the fake it wraps, and has the volumes.
type withVolumes struct {
	Mounts
	vols *fakeVolumes
}

func (w withVolumes) HoldMount(tile, res, who string, wait time.Duration) (*resenc.Held, error) {
	return w.vols.HoldMount(tile, res, who, wait)
}
