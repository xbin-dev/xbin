package resenc

// view.go — a deleted tile's held volumes (D352; broker tiledelete_archive.go):
// a read-only view of one, for its recovery archive, mounted where no
// sandbox looks (under the record's holding root in data/deleted/), and
// every view under a holding root taken down before its wipe.

import (
	"fmt"
	"os"
	"path/filepath"
)

// MountView mounts a read-only decrypted view of the ciphertext directory
// cipher — a held volume, xbind's own — at mount (made here; xbind's own,
// in the holding area), with resID's key. done unmounts it, removes the
// mountpoint and waits for its gocryptfs to end. The vault must be unsealed.
// It is a view for its caller alone, outside of what Use counts.
func (m *Manager) MountView(resID, cipher, mount string) (done func() error, err error) {
	if !m.available {
		return nil, ErrNoGocryptfs
	}
	v := View{Cipher: absPath(cipher), Dir: absPath(mount), ReadOnly: true}
	if _, err := os.Lstat(filepath.Join(v.Cipher, confFile)); err != nil {
		return nil, fmt.Errorf("%s holds no volume key: %w", cipher, err)
	}
	if v.Password, err = m.password(resID); err != nil {
		return nil, err
	}
	m.swept.Wait() // or it could be taken for an earlier xbind's
	server, err := m.kernel.Mount(v)
	if err != nil {
		_ = os.Remove(v.Dir)
		return nil, fmt.Errorf("gocryptfs view of %s: %w", resID, mountLimitErr(err))
	}
	return func() error {
		if err := m.unmountDir(v.Dir, busyGrace); err != nil {
			return err
		}
		defer server.Forget()
		if !server.Wait(exitGrace) {
			return server.End() // who had it was to be done with it
		}
		return nil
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
