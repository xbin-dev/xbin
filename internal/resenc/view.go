package resenc

// view.go: views that are one caller's alone, beside the tiles' volumes: a
// deleted tile's held volume (D352; broker tiledelete_archive.go), and the
// probe. And every view under a holding root taken down before its wipe.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MountView mounts a read-only decrypted view of the ciphertext directory
// cipher — a held volume, xbind's own — at mount (made here; xbind's own, in
// the holding area, where no sandbox looks), with resID's key, which is
// <scopeKey>/<name> of the volume it was. Held.Unmount takes it down again.
//
// Where gocryptfs left its undo log the volume wasn't unmounted properly, and
// only a mount that may write puts right what was being written then: it is
// mounted that way first, for a moment.
func (m *Manager) MountView(resID, cipher, mount string) (*Held, error) {
	if _, err := os.Lstat(filepath.Join(cipher, confFile)); err != nil && m.available {
		return nil, fmt.Errorf("%s holds no volume key: %w", cipher, err)
	}
	at := strings.LastIndexByte(resID, '/')
	v := Volume{Label: resID, ScopeKey: resID[:max(at, 0)], Name: resID[at+1:]}
	if _, err := os.Lstat(filepath.Join(cipher, undoFile)); err == nil && m.available {
		if err := m.mountOnce(v, absPath(cipher), absPath(mount)); err != nil {
			return nil, err
		}
	}
	v.readOnly = true
	return m.mountAlone(v, absPath(cipher), absPath(mount))
}

// Probe is why no volume can be mounted now, whichever: it mounts an empty one of
// xbind's own for a moment, beside the tiles' views. A mount that failed is the
// server's trouble then, or, where this works, that of its volume alone.
func (m *Manager) Probe() error {
	enc := absPath(filepath.Join(m.root, ".xbin", "resenc-probe"))
	defer os.RemoveAll(enc)
	return m.mountOnce(Volume{Label: ".probe"}, enc, absPath(filepath.Join(m.root, ".xbin", "resenc", ".probe")))
}

func (m *Manager) mountOnce(v Volume, cipher, dir string) error {
	h, err := m.mountAlone(v, cipher, dir)
	if err != nil {
		return err
	}
	return h.Unmount()
}

// mountAlone has the view of cipher mounted at dir for its caller, until
// Held.Unmount. It is a volume that nobody can ask for by a name: it takes its
// turn among the others' mounts and is ended by a seal as they are. Two who want
// the same view at once share it.
func (m *Manager) mountAlone(v Volume, cipher, dir string) (*Held, error) {
	m.mu.Lock()
	vol := m.volumes[dir] // under its folder's path, which is no volume's key
	if vol == nil || vol.cipher != cipher && vol.over() {
		vol = newVolume(v.ScopeKey, v.Name, dir, cipher, dir)
		m.volumes[dir] = vol
	}
	if vol.cipher != cipher {
		m.mu.Unlock()
		return nil, fmt.Errorf("%s: another volume's view is there", dir)
	}
	h := m.count(vol, "xbind")
	m.mu.Unlock()
	if err := m.enter(h, v, 0, nil); err != nil {
		m.forget(vol)
		return nil, err
	}
	return h, nil
}

// Unmount is Release for who has such a view (MountView): the last one takes it
// down. If that didn't work, because somebody had a file of it open, the next
// one finds it there.
func (h *Held) Unmount() error {
	m, vol := h.m, h.vol
	h.Release()
	if err := vol.take(workWait); err != nil {
		return err
	}
	defer vol.let()
	m.mu.Lock()
	last := len(vol.holds) == 0
	vol.closing = last // judged and shut in one step, as an idle one is
	m.mu.Unlock()
	if !last {
		return nil
	}
	if err := m.unmount(vol, busyGrace, false); err != nil {
		return err
	}
	var err error
	for _, l := range m.settle(vol, exitGrace) { // who had it is to be done with it
		err = errors.Join(err, l.server.End())
	}
	m.settle(vol, 0)
	m.forget(vol)
	return err
}

// forget drops the record of a view of mountAlone's once it is over.
func (m *Manager) forget(vol *volume) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if vol.over() {
		_ = os.Remove(vol.dir)
		delete(m.volumes, vol.key)
	}
}

// over: nobody has vol, and nothing of it is left that a seal would have to end
// (mu held).
func (vol *volume) over() bool {
	return len(vol.holds) == 0 && vol.view == nil && len(vol.left) == 0
}

// UnmountUnder takes down every mount at dir or under it (absolute): a
// view a crash left over a holding root. One mountinfo read, never a walk;
// a mount that stays is an error.
func UnmountUnder(dir string) error {
	for _, mp := range mountsUnder(dir) {
		if err := fusermountU(mp, true); err != nil { // lazy: it may be a dead FUSE endpoint
			return err
		}
		_ = os.Remove(mp)
	}
	if left := mountsUnder(dir); len(left) > 0 {
		return fmt.Errorf("%s is still mounted", left[0])
	}
	return nil
}
