package resenc

// view.go — a deleted tile's held volumes (D352; broker tiledelete_archive.go):
// a read-only view of one, for its recovery archive, mounted where no
// sandbox looks (under the record's holding root in data/deleted/), and
// every view under a holding root taken down before its wipe.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MountView mounts a read-only decrypted view of the ciphertext directory
// cipher — a held volume, xbind's own — at mount (made here; xbind's own,
// in the holding area), with resID's key: the volume's ScopeKey and its
// directory's name. done unmounts it, removes the mountpoint and waits for its
// gocryptfs to exit. The vault must be unsealed.
//
// Where gocryptfs left its undo log the volume wasn't unmounted properly, and
// only a mount that may write puts right what was being written then: it is
// mounted that way first, for a moment.
func (m *Manager) MountView(resID, cipher, mount string) (done func() error, err error) {
	if m.bin == "" {
		return nil, errors.New("gocryptfs not available")
	}
	acipher, amount := absPath(cipher), absPath(mount)
	if _, err := os.Lstat(filepath.Join(acipher, "gocryptfs.conf")); err != nil {
		return nil, fmt.Errorf("%s holds no volume key: %w", cipher, err)
	}
	if err := endStale(acipher, amount); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(amount, 0o700); err != nil {
		return nil, err
	}
	pw, err := m.password(resID)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(acipher)
	v := served{scopeKey: strings.TrimSuffix(resID, "/"+name), name: name, cipher: acipher, mount: amount}
	done = func() error { return m.takeDown(acipher, amount, busyGrace) }
	start := func() error {
		if err := m.start(v, pw); err != nil {
			_ = os.Remove(amount)
			return fmt.Errorf("gocryptfs view of %s: %w", resID, mountLimitErr(err))
		}
		return nil
	}
	if _, err := os.Lstat(filepath.Join(acipher, undoFile)); err == nil {
		if err := start(); err != nil {
			return nil, err
		}
		if err := done(); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(amount, 0o700); err != nil { // done removed it
			return nil, err
		}
	}
	v.readOnly = true
	if err := start(); err != nil {
		return nil, err
	}
	return done, nil
}

// UnmountUnder takes down every mount at dir or under it (absolute): a
// view a crash left over a holding root. One mountinfo read, never a walk;
// a mount that stays is an error.
func UnmountUnder(dir string) error {
	abs := absPath(dir)
	for _, mp := range mountsUnder(abs) {
		if mp != abs && !strings.HasPrefix(mp, abs+string(os.PathSeparator)) {
			continue
		}
		if err := fusermountU(mp, true); err != nil { // lazy: it may be a dead FUSE endpoint
			return err
		}
		_, _ = removeMountpoint(mp)
	}
	for _, mp := range mountsUnder(abs) {
		if mp == abs || strings.HasPrefix(mp, abs+string(os.PathSeparator)) {
			return fmt.Errorf("%s is still mounted", mp)
		}
	}
	return nil
}
