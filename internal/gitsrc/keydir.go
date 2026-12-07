package gitsrc

// keydir.go — where an ssh sign-in's key is while a run uses it (D296): a
// directory of its own under KeyDir, made for the run and removed when it
// ends. KeyDir is in xbind's private scratch — beside the sandboxes' launch
// directory, in the runtime directory (memory-backed: /run/xbin under
// systemd, $XDG_RUNTIME_DIR for a user's install) — never under the
// workspace, which sandboxes bind, and never in the run directory, which
// every tile's sandbox binds.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// SetKeyDir picks where runs keep an ssh sign-in's key: the first of
// candidates whose parent is a directory of this user's that nobody else
// can write, and whose path holds nothing but [A-Za-z0-9/._-] (it goes into
// the ssh command git runs through a shell). Whatever a crash left there is
// removed — one RemoveAll of that one directory, no walk of anything — and
// it is made again, 0700. With none, runs that need a key fail with a
// sentence (and every other run is as before).
func (r *Remote) SetKeyDir(candidates ...string) error {
	var errs []error
	for _, dir := range candidates {
		err := prepareKeyDir(dir)
		if err == nil {
			r.KeyDir = dir
			return nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", dir, err))
	}
	return errors.Join(errs...)
}

func prepareKeyDir(dir string) error {
	if !filepath.IsAbs(dir) || !plainPath(dir) {
		return errors.New("not an absolute path of plain characters")
	}
	parent := filepath.Dir(dir)
	if err := os.Mkdir(parent, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := ownPrivateDir(parent); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil { // a crash's keys: xbind's own directory, under one only this user writes
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	return ownPrivateDir(dir)
}

// ownPrivateDir: dir is a real directory (no link) of this user's that no
// other user can write.
func ownPrivateDir(dir string) error {
	fi, err := os.Lstat(dir)
	switch {
	case err != nil:
		return err
	case !fi.IsDir():
		return errors.New("not a directory")
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("other users can write it (mode %o)", fi.Mode().Perm())
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return errors.New("it belongs to another user")
	}
	return nil
}

func plainPath(p string) bool {
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return p != ""
}

// keyRun makes a run's key directory under KeyDir, 0700, holding a's
// private key and the known_hosts of the host keys it trusts, each 0600.
// The caller removes it once the run is over.
func (r *Remote) keyRun(a *Auth) (string, error) {
	if r.KeyDir == "" {
		return "", &Error{Kind: ErrUnreachable, err: ErrSignInUnavailable,
			Msg: "xbind has no private directory to put an ssh sign-in's key in while git uses it (its runtime directory), so " + a.words() + " can't be used: see the server's log."}
	}
	dir, err := newKeyDir(r.KeyDir)
	if err != nil {
		return "", err
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{"key", a.secret}, {"known_hosts", a.knownHosts}} {
		if err := writeSecretFile(filepath.Join(dir, f.name), f.data); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

// newKeyDir makes a directory of its own under parent, 0700.
func newKeyDir(parent string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	dir := filepath.Join(parent, "run-"+hex.EncodeToString(b[:]))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// writeSecretFile writes a new file, 0600, never through a link and never
// over something that is there.
func writeSecretFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
