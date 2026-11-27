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

// probeState is what the availability probe found, and when it may look
// again.
type probeState struct {
	ran  bool
	why  error // nil: an encrypted home can be mounted here
	last time.Time
	// fixed: the reason cannot change while this xbind runs (how it was
	// started): never asked again
	fixed bool
	// failures in a row, for the wait before the next look
	failures int
	// swept: what an earlier run left under homes/.enc was looked at
	swept bool
}

// The wait before a probe that failed is run again: 5 s after the first
// failure, doubling to 5 minutes. A failure is remembered, never forever:
// a disk that was full, a slow start that timed out, a gocryptfs that was
// replaced since — each is looked at again. (Vars: tests shorten them.)
var (
	probeRetryMin = 5 * time.Second
	probeRetryMax = 5 * time.Minute
)

// errFixed marks a reason that holds for as long as this xbind runs.
type errFixed struct{ error }

func (e errFixed) Unwrap() error { return e.error }

// Available reports why this xbind cannot keep a home encrypted here, or
// nil — the availability probe's answer (Probe). A "yes" is kept. A "no"
// that follows from how xbind was started (no sandboxes, no vault) is
// kept too; any other "no" is looked at again after a wait that grows
// with each failure in a row, so that one bad moment is not the answer
// for the life of the process.
//
// WHAT FOLLOWS FROM AN ANSWER is the caller's, and differs by the home:
//
//   - a home that IS encrypted (StateOf: encrypted, or refused) is never
//     opened any other way — Acquire refuses, with this reason. An answer
//     here never turns such a home into a plaintext one: StateOf does not
//     ask it.
//   - a NEW home — StateOf says plain: no volume, and no entry in xbind's
//     record — is then made plaintext, as homes always were, and labelled
//     with this reason.
func (s *Store) Available() error {
	if why, ok := s.answer(); ok {
		return why
	}
	s.probing.Lock()
	defer s.probing.Unlock()
	if why, ok := s.answer(); ok { // another asker probed meanwhile
		return why
	}
	return s.probeAndRemember()
}

// availableNow is the probe's answer as it stands, for everybody who must
// not wait for a probe — a page's look, an open or a creation under a
// volume's lock (the review's note (c): Available re-ran the probe, up to
// its 20 s bound, from a status bar and under the lock). A "no" whose wait
// is over is answered as it stands, and looked at again in the
// background: one re-probe at a time, off every lock (reprobe). Only a
// store that was never probed (a test's, or a boot that left it for the
// first open: the operator's switch off) probes here, once.
func (s *Store) availableNow() error {
	if why, ok := s.answer(); ok {
		return why
	}
	s.mu.Lock()
	ran, last := s.probe.ran, s.probe.why
	s.mu.Unlock()
	if !ran {
		return s.Available()
	}
	s.reprobe()
	return last
}

// reprobe looks again, in the background, unless a look is under way.
func (s *Store) reprobe() {
	s.mu.Lock()
	if s.reprobing {
		s.mu.Unlock()
		return
	}
	s.reprobing = true
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			s.reprobing = false
			s.mu.Unlock()
		}()
		_ = s.Available()
		if s.reprobed != nil {
			s.reprobed()
		}
	}()
}

// Probed reports whether the probe has answered yet, and its answer (nil:
// an encrypted home can be mounted here). Never probes.
func (s *Store) Probed() (ran bool, why error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probe.ran, s.probe.why
}

// answer is the probe's answer, while it holds.
func (s *Store) answer() (why error, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.probe
	switch {
	case !p.ran:
		return nil, false
	case p.why == nil || p.fixed:
		return p.why, true
	}
	wait := probeRetryMin << min(p.failures-1, 16)
	if wait > probeRetryMax || wait <= 0 {
		wait = probeRetryMax
	}
	return p.why, s.clock().Sub(p.last) < wait
}

// Probe finds out, by doing it, whether an encrypted home can be mounted
// here, and remembers the answer (Available). Call it at boot; it also
// clears what an earlier run left unfinished under homes/.enc (sweep),
// once.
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
	s.mu.Lock()
	swept := s.probe.swept
	s.probe.swept = true
	s.mu.Unlock()
	if !swept {
		s.sweep()
	}
	err := s.runProbe()
	var fixed errFixed
	isFixed := errors.As(err, &fixed)
	if isFixed {
		err = fixed.error
	}
	s.mu.Lock()
	s.probe.ran, s.probe.why, s.probe.last, s.probe.fixed = true, err, s.clock(), isFixed
	if err != nil {
		s.probe.failures++
	} else {
		s.probe.failures = 0
	}
	n := s.probe.failures
	s.mu.Unlock()
	switch {
	case err != nil && isFixed:
		slog.Warn("encrypted homes are unavailable for this run of xbind: new homes are created plaintext; a home that is encrypted is refused", "why", err)
	case err != nil:
		slog.Warn("encrypted homes are unavailable for now: new homes are created plaintext; a home that is encrypted is refused; looked at again shortly", "why", err, "failures", n)
	}
	return err
}

func (s *Store) runProbe() error {
	switch {
	case !s.o.Isolated:
		return errFixed{errors.New("this workspace runs without sandboxes (--isolate): a home's volume can only be mounted inside one")}
	case s.o.NoVault != "":
		return errFixed{errors.New(s.o.NoVault)}
	case s.o.Derive == nil:
		return errFixed{errors.New("this workspace has no vault to key a home from")}
	case !sandbox.Available() && s.start == nil:
		return errors.New("user namespaces are unavailable on this host")
	}
	if err := CheckGocryptfs(s.o.Gocryptfs); err != nil {
		return err
	}
	// (homes/ is what it was, and — where the record says there are
	// encrypted homes — homes/.enc is there: the probe does not make a
	// .enc of its own in a homes/ whose disk is not mounted)
	if err := s.checkWorld(); err != nil {
		return err
	}
	enc := s.encRoot()
	if err := s.makeEnc(); err != nil {
		return err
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
	h, err := s.startStack(sandbox.HoldSpec{
		Volume:   &sandbox.HoldVolume{Cipher: vol, Bin: s.o.Gocryptfs, Key: k},
		Overlays: []sandbox.HoldOverlay{{Name: OwnOverlay, Upper: volHome, Work: volWork, Mode: 0o700}},
	}, opts)
	k.Close()
	if err != nil {
		return fmt.Errorf("an encrypted home cannot be mounted here: %w", err)
	}
	defer h.End()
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
		_ = h.End()
		err = fmt.Errorf("no answer within %s", probeWait)
	}
	if err != nil {
		return fmt.Errorf("an encrypted home does not work here: %w", err)
	}
	return nil
}

// throwawayVolume is a volume of no account's, mounted alone in a hold:
// under homes/.enc/.probe-… (the probe's name and marker — the sweep
// clears one a crash left), with a random password of its own, nothing of
// the vault's. A migration's preflight tries the home's extended
// attributes on it (migrate.go). done ends the hold and removes the
// directory (removeProbe).
func (s *Store) throwawayVolume() (h hold, done func(), err error) {
	if err := s.checkWorld(); err != nil {
		return nil, nil, err
	}
	enc := s.encRoot()
	if err := s.makeEnc(); err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(enc, probePrefix)
	if err != nil {
		return nil, nil, fmt.Errorf("make a throwaway volume's directory: %w", err)
	}
	remove := func() {
		if err := removeProbe(enc, dir); err != nil {
			slog.Warn("homestore: a throwaway volume was left behind", "dir", dir, "err", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, probeMarker), []byte("a throwaway volume of xbind's; safe to remove\n"), 0o600); err != nil {
		remove()
		return nil, nil, fmt.Errorf("mark a throwaway volume's directory: %w", err)
	}
	vol := filepath.Join(dir, volumeDir)
	if err := os.Mkdir(vol, 0o700); err != nil {
		remove()
		return nil, nil, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		remove()
		return nil, nil, err
	}
	pw := base64.RawStdEncoding.EncodeToString(raw)
	opts := sandbox.HoldOptions{HostUID: os.Getuid(), HostGID: os.Getgid()}
	k, err := keyPipe([]byte(pw))
	if err != nil {
		remove()
		return nil, nil, err
	}
	initVolume := s.initVolume
	if initVolume == nil {
		initVolume = sandbox.InitVolume
	}
	err = initVolume(sandbox.HoldVolume{Cipher: vol, Bin: s.o.Gocryptfs, Key: k}, opts)
	k.Close()
	if err != nil {
		remove()
		return nil, nil, fmt.Errorf("a throwaway volume: %w", err)
	}
	if k, err = keyPipe([]byte(pw)); err != nil {
		remove()
		return nil, nil, err
	}
	h, err = s.startStack(sandbox.HoldSpec{Volume: &sandbox.HoldVolume{Cipher: vol, Bin: s.o.Gocryptfs, Key: k}}, opts)
	k.Close()
	if err != nil {
		remove()
		return nil, nil, fmt.Errorf("a throwaway volume could not be mounted: %w", err)
	}
	return h, func() {
		if err := h.End(); err != nil {
			slog.Error("homestore: a throwaway volume's hold could not be ended", "err", err)
		}
		remove()
	}, nil
}

// sweep removes, from homes/.enc, what an earlier run of xbind left
// unfinished when it was killed: a probe's throwaway volume, and a home's
// volume whose creation never got to its name. It runs once, before this
// Store's first probe — and so before its first Create, which asks
// Available first.
//
// IT CANNOT TOUCH A HOME. It looks only at entries directly under
// homes/.enc whose name starts with ".probe-" or ".new-"; a home's volume
// is named "<account id>.<instance>", and no account id starts with a dot
// (accountRe). And the name is not enough: the directory must be a real
// one of its own (no link) and hold the marker file that only a probe, or
// only an unfinished creation, has — a marker Create takes OUT before a
// volume gets its name, so no named volume holds it. A probe's directory
// goes through removeProbe (every step inside it); a creation's through
// discardNew (exactly the files a creation makes, each by name — anything
// else in it stays, with the directory). Everything else under homes/ is
// not read, not listed and not removed.
func (s *Store) sweep() {
	enc := s.encRoot()
	ents, err := os.ReadDir(enc)
	if err != nil {
		return
	}
	for _, e := range ents {
		name, dir := e.Name(), filepath.Join(enc, e.Name())
		switch {
		case strings.HasPrefix(name, probePrefix):
			if err := removeProbe(enc, dir); err != nil {
				slog.Warn("homestore: an earlier probe's directory was left where it is", "dir", dir, "why", err)
			} else {
				slog.Info("homestore: removed an earlier probe's throwaway volume", "dir", dir)
			}
		case strings.HasPrefix(name, newPrefix):
			if !isUnfinished(enc, dir) {
				slog.Warn("homestore: a directory with an unfinished creation's name does not carry its marker: left where it is", "dir", dir)
				continue
			}
			discardNew(enc, dir)
			if _, err := os.Lstat(dir); err != nil {
				slog.Info("homestore: removed a home's volume whose creation never finished (it never had a name, or a session)", "dir", dir)
			}
		}
	}
}

// removeProbe removes a probe's throwaway volume: a directory this
// package made for a probe and nothing else — it must be directly under
// homes/.enc, carry the probe's name, be a real directory of its own and
// hold the probe's marker; every step stays inside it (os.Root: no link
// leads out). It holds a volume with a random password that nothing but
// the probe ever wrote.
func removeProbe(enc, dir string) error {
	if filepath.Dir(dir) != enc || filepath.Base(enc) != encDir || !strings.HasPrefix(filepath.Base(dir), probePrefix) {
		return fmt.Errorf("%s is not a probe's directory: not removed", dir)
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a directory of its own: not removed", dir)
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
