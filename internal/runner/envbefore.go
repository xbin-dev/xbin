package runner

// envbefore.go — "setupFallback": true in xbin.json: a backend that is better up
// with the environment it had than down. A setup script reaches the network and
// can fail for reasons that aren't the tile's; and it runs again when it was
// changed, or the base rootfs was. The tile couldn't start then, although the
// layer it had served with was still there, and nothing tried again by itself:
// a failed update of the public HTTPS tile took every site down at the next
// restart of xbind. With the key:
//
//   - while nothing of a deployment serves, its next version starts at once on
//     the newest layer that a setup of the tile completed (envBefore), and the
//     script runs beside it;
//   - while something serves, the script runs first, as for every tile. If it
//     fails, what serves goes on;
//   - either way the script is tried again until it ends well (setupLater), and
//     then the next version starts, on its layer, as after a save.
//
// What a failed run left is never used: its layer is removed (buildEnvLayer).
// People's partitions don't have it; the global instance does.

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// setupWaits is the wait before each run of a setup script that failed or was
// put off; the last one repeats, since what it downloads can be large.
var setupWaits = [...]time.Duration{10 * time.Second, time.Minute, 10 * time.Minute, time.Hour}

// envBefore is the hash of the layer that view v may start on in place of its
// own: the newest that is complete. "" where its own is there or it has no
// setup, where there is no other, and for a tile that doesn't ask for it.
func (r *Runner) envBefore(v *registry.Component) (hash string) {
	own := r.envLayerDir(v)
	if own == "" || !v.Manifest.SetupFallback || v.Partition != "" || layerDone(own) {
		return ""
	}
	layers := r.envLayers(v.Path)
	ents, _ := os.ReadDir(layers)
	var newest time.Time
	for _, e := range ents {
		if fi, err := os.Stat(filepath.Join(layers, e.Name(), ".ok")); err == nil && fi.ModTime().After(newest) {
			hash, newest = e.Name(), fi.ModTime()
		}
	}
	return hash
}

// layerDone: the setup that makes the env layer at dir ended well.
func layerDone(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".ok"))
	return err == nil
}

// startLayer is the env layer that a version of view v starts on now, and its
// hash; "" both for a tile without one.
func (r *Runner) startLayer(v *registry.Component) (upper, hash string, err error) {
	if hash = r.envBefore(v); hash != "" {
		return filepath.Join(r.envLayers(v.Path), hash, "upper"), hash, nil
	}
	if upper, err = r.ensureEnvLayer(v); upper != "" {
		hash = r.envHash(v)
	}
	return upper, hash, err
}

// setupFirst returns once the setup script of s's view v has run, if it has one,
// which can take minutes: before v's version has a turn, a place or a volume
// that others may wait for. Its start finds the layer made, or starts on the one
// from before while nothing serves (setupFallback).
func (r *Runner) setupFirst(s *state, v *registry.Component) error {
	if !r.Isolate || !sandboxable(v.Manifest.Runtime) {
		return nil
	}
	before := r.envBefore(v)
	if before != "" {
		s.mu.Lock()
		serves := s.cur != nil
		s.mu.Unlock()
		if !serves {
			r.setupLater(s, "its setup has not run yet: it starts with the environment from before")
			return nil
		}
	}
	_, err := r.ensureEnvLayer(v)
	if err != nil && before != "" {
		r.setupLater(s, "the setup failed")
	}
	return err
}

// setupLater has the setup script of s's code run again by itself, unless that is
// set already. why goes into the log.
func (r *Runner) setupLater(s *state, why string) {
	s.mu.Lock()
	due := s.setupDue
	s.setupDue = true
	s.mu.Unlock()
	if !due {
		r.setupIn(s, why, 0)
	}
}

// setupIn sets try n of s's setup script.
func (r *Runner) setupIn(s *state, why string, n int) {
	d := setupWaits[min(n, len(setupWaits)-1)]
	r.retryLog(s, fmt.Sprintf("%s; the setup runs in %s", why, d))
	r.afterFunc(d, func() {
		c, hash, err := r.setupNow(s)
		if err != nil {
			r.setupIn(s, "the setup failed again", n+1)
			return
		}
		s.mu.Lock()
		s.setupDue = false
		start := c != nil && !s.gone && (s.building || s.cur != nil && s.cur.envHash != hash)
		s.dirty = s.dirty || start
		s.mu.Unlock()
		if start {
			r.startNext(c, s) // what serves goes on until that is up
		}
	})
}

// setupNow runs the setup script of the code that s's record names now, unless it
// has. A nil component: s has nothing to run, or may not; its next start asks again.
func (r *Runner) setupNow(s *state) (c *registry.Component, hash string, err error) {
	c, ok := r.Reg.Component(s.comp)
	if !ok || !c.HasBackend() || !r.shouldRun(s.comp, s.dep) || r.live.isStopping() {
		return nil, "", nil
	}
	code, err := r.recordCode(c.Path, s.dep)
	if err != nil {
		return nil, "", err
	}
	v, err := r.viewOf(c, s.dep, code, "")
	if err != nil {
		return nil, "", err
	}
	// no window is told: what serves isn't being built, and a failure is no news
	_, err = r.buildEnvLayer(v, r.envLayers(v.Path), func(*registry.Component) {}, func(built string) { r.collectEnvLayers(v, built) })
	return c, r.envHash(v), err
}
