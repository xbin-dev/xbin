package resenc

// seal.go: every view ends, whoever has it.

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
)

// UnmountAll is a seal: it takes every view from whoever has it. When it
// answers nil, no view is mounted, none is served to a sandbox that has a
// bind of its own, and no gocryptfs, with a volume's key in its memory, runs.
// A mount that was under way has ended itself again. What wouldn't end is the
// error, and stays this Manager's to end at the next call.
//
// Who had a view still has his hold, and lets it go when he is done; that it
// is gone he hears from Held.Err.
//
// Volumes are mounted again afterwards, for who asks: what stops that is the
// vault, which gives out no key while it is sealed. So the vault is sealed
// before this is called.
func (m *Manager) UnmountAll() error { return m.endAll(false) }

// Close is UnmountAll for good, as xbind stops: nothing mounts any more
// (ErrClosed), and nothing decrypted outlives xbind. It waits for every
// gocryptfs to finish what it has to write.
func (m *Manager) Close() {
	if err := m.endAll(true); err != nil {
		slog.Error("resource encryption: a decrypted view stays as xbind stops", "err", err)
	}
}

func (m *Manager) endAll(closing bool) error {
	m.mu.Lock()
	m.epoch++ // from here on nobody is told a view that is up, and a mount under way ends what it makes
	if closing && !m.closed {
		m.closed = true
		close(m.over)
	}
	var vols []*volume
	for _, vol := range m.volumes {
		if vol.view != nil || len(vol.left) > 0 || len(vol.holds) > 0 { // (a hold: it may be mounting)
			vols = append(vols, vol)
		}
	}
	m.turn.Broadcast() // whoever waits gives up
	m.mu.Unlock()
	m.step("seal: nobody is told a view any more")
	return each(vols, func(vol *volume) error {
		if err := vol.take(sealWait); err != nil {
			return err
		}
		defer vol.let()
		return m.end(vol)
	})
}

// sealWait is how long a seal waits for a mount that was under way: longer
// than one takes on a busy machine, not as long as one on a disk that hangs
// may. That one ends what it made when it is through.
var sealWait = 10 * time.Second

// end takes vol's view from whoever has it (work held, mu free). After nil it
// isn't mounted, and nobody serves it.
func (m *Manager) end(vol *volume) error {
	var errs []error
	if err := m.unmount(vol, 0, true); err != nil {
		errs = append(errs, err)
		m.mu.Lock()
		w := vol.view
		m.mu.Unlock()
		if w != nil {
			errs = append(errs, w.server.End()) // it stays mounted, but nobody reads anything there
		}
	}
	for _, l := range m.settle(vol, exitGrace) {
		slog.Warn("resource encryption: ending a view that is still in use", "volume", vol.key, "by", l.server.Users())
		errs = append(errs, l.server.End())
	}
	m.settle(vol, 0)
	return errors.Join(errs...)
}

// bootGrace is how long the boot waits for what an earlier xbind left to end
// by itself.
var bootGrace = time.Second

// RecoverStale ends what an xbind left that was killed: its mounts, and every
// gocryptfs that still serves one of this workspace's volumes to somebody,
// with its key in memory, also while the vault is sealed. From then on this
// Manager knows every one there is. It is called once, before anything is
// mounted. It doesn't walk the workspace.
func (m *Manager) RecoverStale() {
	enc := absPath(filepath.Join(m.root, "data", "resources-enc"))
	held := absPath(filepath.Join(m.root, "data", "deleted")) // deleted tiles' volumes (MountView)
	end := time.Now().Add(bootGrace)
	for cipher, servers := range m.kernel.Stale(absPath(filepath.Join(m.root, ".xbin", "resenc")), enc, held) {
		for _, s := range servers {
			if s.Wait(max(0, time.Until(end))) {
				s.Forget()
				continue
			}
			slog.Warn("resource encryption: ending a gocryptfs that an earlier xbind left", "cipher", cipher)
			err := s.End()
			if err == nil {
				s.Forget()
				continue
			}
			slog.Error("resource encryption: a gocryptfs that an earlier xbind left doesn't end: its volume can't be mounted", "cipher", cipher, "err", err)
			scopeKey, name := filepath.Split(strings.TrimPrefix(cipher, enc+string(filepath.Separator)))
			if scopeKey = filepath.ToSlash(filepath.Clean(scopeKey)); dirKeyOK(scopeKey) && plainSegment(name) {
				m.mu.Lock()
				vol := m.volumeOf(scopeKey, name)
				vol.left = append(vol.left, &leftover{server: s, said: true})
				m.mu.Unlock()
			}
		}
	}
}
