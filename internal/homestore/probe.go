package homestore

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The names of a probe's throwaway volume, under homes/.enc. No account
// id starts with a dot.
const (
	probePrefix = ".probe-"
	probeMarker = ".xbin-homestore-probe"
)

// probeWait bounds the probe's work on its mounted volume.
var probeWait = 20 * time.Second

// Available reports why this xbind cannot keep a home encrypted here, or
// nil. It is the answer of the availability probe, which runs once — at
// boot (Probe), or at the first question.
//
// What follows from an answer is the caller's, and differs by the home:
// a NEW home is then made plaintext, as homes always were, and labelled
// with this reason; a home that IS encrypted is refused (Acquire) — it is
// never opened another way.
func (s *Store) Available() error {
	if probed, why := s.answer(); probed {
		return why
	}
	s.probing.Lock()
	defer s.probing.Unlock()
	if probed, why := s.answer(); probed { // another asker probed meanwhile
		return why
	}
	return s.probeAndRemember()
}

// answer is the probe's answer, when it has run.
func (s *Store) answer() (probed bool, why error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probed, s.unavailable
}

// Probe finds out, by doing it, whether an encrypted home can be mounted
// here, and remembers the answer (Available):
//
//   - sandboxes are on, the workspace has a vault, user namespaces work,
//     and the gocryptfs binary has the mode a home needs (CheckGocryptfs);
//   - a throwaway volume — its own random password, nothing of the
//     vault's, so this works while the vault is sealed — is created under
//     homes/.enc on the filesystem homes live on, mounted in a hold with
//     the overlay of a home over it, and written, read, renamed and
//     removed through a clone. That is FUSE in a user namespace, gocryptfs
//     on an inherited fd, and a userxattr overlay over it (Linux 5.11),
//     tested rather than assumed from a version.
//
// The throwaway volume is removed again (removeProbe); nothing else under
// homes/ is touched.
func (s *Store) Probe() error {
	s.probing.Lock()
	defer s.probing.Unlock()
	return s.probeAndRemember()
}

func (s *Store) probeAndRemember() error {
	err := s.probe()
	s.mu.Lock()
	s.probed, s.unavailable = true, err
	s.mu.Unlock()
	if err != nil {
		slog.Warn("encrypted homes are unavailable: new homes are created plaintext", "why", err)
	}
	return err
}

func (s *Store) probe() error {
	switch {
	case !s.o.Isolated:
		return errors.New("this workspace runs without sandboxes (--isolate): a home's volume can only be mounted inside one")
	case s.o.NoVault != "":
		return errors.New(s.o.NoVault)
	case s.o.Derive == nil:
		return errors.New("this workspace has no vault to key a home from")
	case !sandbox.Available() && s.start == nil:
		return errors.New("user namespaces are unavailable on this host")
	}
	if err := CheckGocryptfs(s.o.Gocryptfs); err != nil {
		return err
	}
	enc := s.encRoot()
	if err := os.MkdirAll(enc, 0o700); err != nil {
		return fmt.Errorf("make %s: %w", enc, err)
	}
	dir, err := os.MkdirTemp(enc, probePrefix)
	if err != nil {
		return fmt.Errorf("make the probe's directory: %w", err)
	}
	defer func() {
		if err := removeProbe(enc, dir); err != nil {
			slog.Warn("homestore: the probe's throwaway volume was left behind", "dir", dir, "err", err)
		}
	}()
	if err := os.WriteFile(filepath.Join(dir, probeMarker), []byte("a throwaway volume of xbind's availability probe; safe to remove\n"), 0o600); err != nil {
		return fmt.Errorf("mark the probe's directory: %w", err)
	}
	vol := filepath.Join(dir, volumeDir)
	if err := os.Mkdir(vol, 0o700); err != nil {
		return fmt.Errorf("make the probe's volume: %w", err)
	}
	// a password of its own: it protects nothing
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	pw := base64.RawStdEncoding.EncodeToString(raw)
	key := func() (*os.File, error) { return keyPipe([]byte(pw)) }
	opts := sandbox.HoldOptions{HostUID: os.Getuid(), HostGID: os.Getgid()}

	k, err := key()
	if err != nil {
		return err
	}
	initVolume := s.initVolume
	if initVolume == nil {
		initVolume = sandbox.InitVolume
	}
	err = initVolume(sandbox.HoldVolume{Cipher: vol, Bin: s.o.Gocryptfs, Key: k}, opts)
	k.Close()
	if err != nil {
		return fmt.Errorf("a volume cannot be created here: %w", err)
	}
	if k, err = key(); err != nil {
		return err
	}
	start := s.start
	if start == nil {
		start = func(hs sandbox.HoldSpec, o sandbox.HoldOptions) (hold, error) {
			h, err := sandbox.StartHoldWith(hs, o)
			if err != nil {
				return nil, err
			}
			return h, nil
		}
	}
	h, err := start(sandbox.HoldSpec{
		Volume:   &sandbox.HoldVolume{Cipher: vol, Bin: s.o.Gocryptfs, Key: k},
		Overlays: []sandbox.HoldOverlay{{Name: OwnOverlay, Upper: volHome, Work: volWork, Mode: 0o700}},
	}, opts)
	k.Close()
	if err != nil {
		return fmt.Errorf("an encrypted home cannot be mounted here: %w", err)
	}
	defer h.Close()
	clone, err := h.MountOf(OwnOverlay)
	if err != nil {
		return fmt.Errorf("an encrypted home cannot be handed to a session here: %w", err)
	}
	defer clone.Close()
	// the work on the mount is bounded: a server that stops answering is
	// ended (which fails what waits on it)
	done := make(chan error, 1)
	go func() { done <- exerciseClone(clone) }()
	select {
	case err = <-done:
	case <-time.After(probeWait):
		h.Close()
		err = fmt.Errorf("no answer within %s", probeWait)
	}
	if err != nil {
		return fmt.Errorf("an encrypted home does not work here: %w", err)
	}
	return nil
}

// removeProbe removes a probe's throwaway volume: a directory this
// package made for a probe and nothing else — it must be directly under
// homes/.enc, carry the probe's name and hold the probe's marker; every
// step stays inside it (os.Root: no link leads out). It holds a volume
// with a random password that nothing but the probe ever wrote.
func removeProbe(enc, dir string) error {
	if filepath.Dir(dir) != enc || filepath.Base(enc) != encDir || !strings.HasPrefix(filepath.Base(dir), probePrefix) {
		return fmt.Errorf("%s is not a probe's directory: not removed", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if fi, err := root.Lstat(probeMarker); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("%s does not carry the probe's marker: not removed", dir)
	}
	top, err := root.Open(".")
	if err != nil {
		return err
	}
	ents, err := top.ReadDir(-1)
	top.Close()
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.Name() == probeMarker {
			continue // last: until then the directory says what it is
		}
		if err := removeInProbe(root, e.Name()); err != nil {
			return err
		}
	}
	// removes-ok: the probe's own marker, in the probe's own directory
	if err := root.Remove(probeMarker); err != nil {
		return err
	}
	// removes-ok: the probe's own directory, now empty (a plain rmdir: it fails on anything left)
	return os.Remove(dir)
}

// removeInProbe removes rel and what is beneath it, inside the probe's
// directory (root).
func removeInProbe(root *os.Root, rel string) error {
	fi, err := root.Lstat(rel)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		// (the overlay's own work directory is mode 000)
		_ = root.Chmod(rel, 0o700)
		d, err := root.Open(rel)
		if err != nil {
			return err
		}
		ents, err := d.ReadDir(-1)
		d.Close()
		if err != nil {
			return err
		}
		for _, e := range ents {
			if err := removeInProbe(root, path.Join(rel, e.Name())); err != nil {
				return err
			}
		}
	}
	// removes-ok: a file of the probe's throwaway volume, inside the probe's marked directory (os.Root: nothing outside it)
	return root.Remove(rel)
}
