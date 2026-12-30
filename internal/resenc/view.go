package resenc

// view.go: views that are one caller's alone, beside the tiles' volumes: a
// deleted tile's held volume (D352; broker tiledelete_archive.go), and the
// probe at the unseal. And every view under a holding root taken down before
// its wipe.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// MountView mounts a read-only decrypted view of the ciphertext directory
// cipher — a held volume, xbind's own — at mount (made here; xbind's own, in
// the holding area, where no sandbox looks), with resID's key. done takes it
// down again.
//
// Where gocryptfs left its undo log the volume wasn't unmounted properly, and
// only a mount that may write puts right what was being written then: it is
// mounted that way first, for a moment.
func (m *Manager) MountView(resID, cipher, mount string) (done func() error, err error) {
	if _, err := os.Lstat(filepath.Join(cipher, confFile)); err != nil && m.available {
		return nil, fmt.Errorf("%s holds no volume key: %w", cipher, err)
	}
	if _, err := os.Lstat(filepath.Join(cipher, undoFile)); err == nil && m.available {
		done, err := m.mountAlone(Volume{Label: resID}, absPath(cipher), absPath(mount))
		if err == nil {
			err = done()
		}
		if err != nil {
			return nil, err
		}
	}
	return m.mountAlone(Volume{Label: resID, readOnly: true}, absPath(cipher), absPath(mount))
}

// Probe mounts an empty volume of xbind's own for a moment, beside the tiles'
// views, and says in the log why that didn't work. It is for the unseal,
// beside whatever else goes on: a server that allows no such mounts
// (AppArmor's profile of fusermount3; /etc/fuse.conf, for a single-tenant
// one) says so then, and not only once somebody opens a tile.
func (m *Manager) Probe(singleTenant bool) error {
	enc := absPath(filepath.Join(m.root, ".xbin", "resenc-probe"))
	defer os.RemoveAll(enc)
	done, err := m.mountAlone(Volume{Label: ".probe", SingleTenant: singleTenant}, enc, absPath(filepath.Join(m.root, ".xbin", "resenc", ".probe")))
	if err != nil {
		return err
	}
	return done()
}

// mountAlone mounts the view of cipher at dir for its caller, until done. It
// is a volume that nobody can ask for: it takes its turn among the others'
// mounts and is ended by a seal as they are.
func (m *Manager) mountAlone(v Volume, cipher, dir string) (done func() error, err error) {
	vol := &volume{key: dir, cipher: cipher, dir: dir, work: make(chan struct{}, 1), holds: map[*Held]bool{}}
	_ = vol.take(0) // it is ours
	m.mu.Lock()
	defer m.mu.Unlock()
	h := &Held{Dir: dir, m: m, vol: vol, who: "xbind", epoch: m.epoch}
	if err := m.refusal(h); err != nil {
		return nil, err
	}
	vol.holds[h] = true
	m.volumes[dir] = vol // under its folder's path, which is no volume's key
	err = m.mount(h, v)
	vol.let()
	if err != nil {
		if vol.view == nil && len(vol.left) == 0 { // or it is kept, for a seal to end
			_ = os.Remove(dir)
			delete(m.volumes, dir)
		}
		return nil, err
	}
	return func() error {
		if err := vol.take(workWait); err != nil {
			return err
		}
		defer vol.let()
		if err := m.unmount(vol, busyGrace, false); err != nil {
			return err
		}
		var err error
		for _, l := range m.settle(vol, exitGrace) { // who had it is to be done with it
			err = errors.Join(err, l.server.End())
		}
		if err == nil {
			m.settle(vol, 0)
			m.mu.Lock()
			delete(m.volumes, dir)
			m.mu.Unlock()
		}
		return err
	}, nil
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
