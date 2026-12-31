package resenc

// seal.go: every view ends, whoever has it.

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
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

// Seals counts how often every view was taken at once, by a seal or as xbind
// stops. Who reads a view that he has no hold of (MountView) asks before he
// mounts it and again when a read fails, and when he is through: the same
// number, and it wasn't that.
func (m *Manager) Seals() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.epoch
}

func (m *Manager) endAll(closing bool) error {
	m.mu.Lock()
	m.epoch++ // from here on nobody is told a view that is up, and a mount under way ends what it makes
	if closing && !m.closed {
		m.closed = true
		close(m.over)
	}
	m.turn.Broadcast() // whoever waits gives up
	m.mu.Unlock()
	m.step("seal: nobody is told a view any more")
	var late error
	if !closing { // (what a stop doesn't wait for, the next boot finds)
		late = m.afterSweep()
	}
	m.mu.Lock()
	var vols []*volume
	for _, vol := range m.volumes {
		if vol.view != nil || len(vol.left) > 0 || len(vol.holds) > 0 { // (a hold: it may be mounting)
			vols = append(vols, vol)
		}
	}
	m.mu.Unlock()
	return errors.Join(late, each(vols, func(vol *volume) error {
		if err := vol.take(sealWait); err != nil {
			return err
		}
		defer vol.let()
		return m.end(vol)
	}))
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
		m.mu.Lock()
		by := names(vol.users())
		m.mu.Unlock()
		slog.Warn("resource encryption: ending a view that is still in use", "volume", vol.key, "by", by)
		errs = append(errs, l.server.End())
	}
	m.settle(vol, 0)
	return errors.Join(errs...)
}

var (
	// bootGrace is how long what an earlier xbind left may take to end by
	// itself.
	bootGrace = time.Second
	// sweepWait is how long somebody waits for the look for it.
	sweepWait = 30 * time.Second
)

// RecoverStale is for the boot, once, before anything is mounted: it ends what
// an xbind left that was killed. Its mounts go at once. Beside whatever comes
// next, every process of the machine is looked at, and each gocryptfs ended
// that still serves one of this workspace's volumes to somebody, with its key
// in memory, also while the vault is sealed. No volume is mounted, no act and
// no seal is through before that is done (afterSweep), and from then on this
// Manager knows every one there is: two xbinds never serve one workspace at a
// time, the second waits for the first one's kv.db (broker.New). The workspace
// isn't walked.
func (m *Manager) RecoverStale() {
	for _, dir := range m.kernel.MountedUnder(absPath(filepath.Join(m.root, ".xbin", "resenc"))) {
		if err := m.kernel.Unmount(dir, true); err != nil { // lazily: it may be a dead one
			slog.Error("resource encryption: a view that an earlier xbind left can't be unmounted", "mount", dir, "err", err)
		}
	}
	enc := absPath(filepath.Join(m.root, "data", "resources-enc"))
	held := absPath(filepath.Join(m.root, "data", "deleted")) // deleted tiles' volumes (MountView)
	if !holdsAny(enc) && !holdsAny(held) {
		return // nothing is encrypted here, so nobody serves it
	}
	swept := make(chan struct{})
	m.swept = swept
	go func() {
		defer close(swept)
		m.endLeft(m.kernel.Serving(enc, held), enc)
	}()
}

// afterSweep waits until it is known what an earlier xbind left (mu free). That
// takes a moment, or for ever: the look at a process that is stuck in the
// kernel hangs as long as that one does. Nobody goes on without it, because
// what it hasn't found yet could be the first gocryptfs on a ciphertext, and
// his the second.
func (m *Manager) afterSweep() error {
	select {
	case <-m.swept:
		return nil
	case <-time.After(sweepWait):
		return errors.New("a process of this machine hangs, so xbind can't tell yet whether an earlier xbind left a gocryptfs running")
	}
}

// endLeft ends the gocryptfs that an earlier xbind left, by their ciphertexts'
// folders. The volumes' lie in enc.
func (m *Manager) endLeft(left map[string][]Server, enc string) {
	end := time.Now().Add(bootGrace)
	for cipher, servers := range left {
		scopeKey, name := filepath.Split(strings.TrimPrefix(cipher, enc+string(filepath.Separator)))
		scopeKey = filepath.ToSlash(filepath.Clean(scopeKey))
		ours := dirKeyOK(scopeKey) && plainSegment(name)
		if ours { // it unmounted itself as xbind went; this ends the copies (Kernel.Unmount)
			_ = os.Remove(m.MountDir(scopeKey, name))
		}
		for _, s := range servers {
			if !s.Wait(max(0, time.Until(end))) {
				slog.Warn("resource encryption: ending a gocryptfs that an earlier xbind left", "cipher", cipher)
				if err := s.End(); err != nil {
					slog.Error("resource encryption: a gocryptfs that an earlier xbind left doesn't end, so its volume can't be mounted", "cipher", cipher, "err", err)
					if ours {
						m.mu.Lock()
						vol := m.volumeOf(scopeKey, name)
						vol.left = append(vol.left, &leftover{server: s, said: true})
						m.mu.Unlock()
					}
					continue
				}
			}
			s.Forget()
		}
	}
}

// holdsAny says whether there is anything in dir, or that can't be said.
func holdsAny(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return !errors.Is(err, io.EOF)
}
