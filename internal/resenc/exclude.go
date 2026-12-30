package resenc

// exclude.go: an act has volumes for itself.

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// covers reports whether the volume, or the folder, at key lies in folder:
// by whole names, so apps~x covers apps~x/db, and neither apps~x~y nor
// apps~xy.
func covers(folder, key string) bool {
	return key == folder || strings.HasPrefix(key, folder+"/")
}

// Exclude has everything in folders for an act until done is called: a reset,
// a restore, a delete, a switch, a move or a copy of the ciphertext. A folder
// is what lies under both data/resources-enc and .xbin/resenc: a scope key, a
// namespace (".deployments/<scope>/<deployment>"), or one volume
// (<scopeKey>/<name>).
//
// From here on nobody new gets a volume in them (ErrAct with the act's name),
// and whoever waits for one gives up. Those who have one are waited for, for
// wait at most, and named in an InUseError then. When it answers nil, no view
// of them is mounted and no gocryptfs serves their ciphertext, which the act
// may then touch. An error leaves everybody as before, except that views
// nobody had may be down; done is nil then.
//
// The one who calls it holds none of these volumes himself. He has stopped
// their users already, those that belong to him to stop: a volume isn't let
// go because somebody waits for it.
func (m *Manager) Exclude(folders []string, act string, wait time.Duration) (done func(), err error) {
	for _, f := range folders {
		if !filepath.IsLocal(filepath.FromSlash(f)) || f == "." || filepath.ToSlash(filepath.Clean(filepath.FromSlash(f))) != f {
			return nil, fmt.Errorf("%q names no folder of volumes", f)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range folders {
		for other, what := range m.acts {
			if covers(f, other) || covers(other, f) {
				return nil, fmt.Errorf("%w: %s", ErrAct, what)
			}
		}
	}
	for _, f := range folders {
		m.acts[f] = act
	}
	release := func() { // mu held
		for _, f := range folders {
			delete(m.acts, f)
		}
		for _, vol := range m.in(folders) {
			vol.failed = nil // what couldn't be mounted before may be another volume now
		}
		m.turn.Broadcast()
	}
	m.turn.Broadcast() // whoever waits for one of them gives up

	has := func() (keys []string, all map[*Held]bool) {
		all = map[*Held]bool{}
		for _, vol := range m.in(folders) {
			if len(vol.holds) > 0 {
				keys = append(keys, vol.key)
			}
			for h := range vol.holds {
				all[h] = true
			}
		}
		return keys, all
	}
	m.await(wait, func() bool { keys, _ := has(); return len(keys) == 0 })
	if keys, all := has(); len(keys) > 0 {
		release()
		return nil, &InUseError{Volumes: keys, By: names(all)}
	}
	m.out(m.swept.Wait)
	vols := slices.DeleteFunc(m.in(folders), func(vol *volume) bool { return vol.view == nil && len(vol.left) == 0 })
	m.out(func() {
		m.step("act: nobody has it")
		err = errors.Join(each(vols, m.empty), m.nothingMounted(folders))
	})
	if err != nil {
		release()
		return nil, err
	}
	return sync.OnceFunc(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		release()
	}), nil
}

// in are the volumes in folders, by their keys' order (mu held).
func (m *Manager) in(folders []string) []*volume {
	var out []*volume
	for key, vol := range m.volumes {
		if slices.ContainsFunc(folders, func(f string) bool { return covers(f, key) }) {
			out = append(out, vol)
		}
	}
	slices.SortFunc(out, func(a, b *volume) int { return strings.Compare(a.key, b.key) })
	return out
}

// empty takes vol, which nobody has and an act keeps from everybody, down for
// that act: unmounted, its gocryptfs gone.
func (m *Manager) empty(vol *volume) error {
	if err := vol.take(workWait); err != nil { // the idle pass is at it
		return err
	}
	defer vol.let()
	if err := m.unmount(vol, busyGrace, false); err != nil {
		return fmt.Errorf("%s can't be unmounted, a program on the host has it open, so nothing was touched: %w", vol.key, err)
	}
	still := m.settle(vol, exitGrace)
	if len(still) == 0 {
		return nil
	}
	m.uncounted(vol, still)
	by := "a program that xbind doesn't know of"
	for _, l := range still {
		if users := l.server.Users(); len(users) > 0 {
			by = strings.Join(users, ", ")
		}
	}
	return fmt.Errorf("%s is still in use by %s, so nothing was touched", vol.key, by)
}

// nothingMounted is an error if something is mounted in folders all the same:
// what an earlier xbind left and the boot couldn't unmount. An act removes
// these folders, and would remove the files of a view along with them.
func (m *Manager) nothingMounted(folders []string) error {
	for _, f := range folders {
		dir := absPath(filepath.Join(m.root, ".xbin", "resenc", filepath.FromSlash(f)))
		if up := m.kernel.MountedUnder(dir); len(up) > 0 {
			return fmt.Errorf("%s is still mounted, so nothing was touched", up[0])
		}
	}
	return nil
}

// each runs f for all of vols at once and joins their errors, in vols' order.
func each(vols []*volume, f func(*volume) error) error {
	errs := make([]error, len(vols))
	var wg sync.WaitGroup
	for i, vol := range vols {
		wg.Go(func() { errs[i] = f(vol) })
	}
	wg.Wait()
	return errors.Join(errs...)
}
