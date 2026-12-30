package homestore

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// ErrHomeExists: the account already has a home — a volume, a plaintext
// home, or something under homes/.enc that cannot be read. A home is
// created once, for an account that has none.
var ErrHomeExists = errors.New("this account already has a home")

// A volume being created, under homes/.enc: its directory's name starts
// with newPrefix — no account id starts with a dot, so it is never taken
// for a home — and holds newMarker from its first moment until just
// before it gets its name. A directory with that name AND that file is a
// creation that did not finish, and nothing else is (sweep).
const (
	newPrefix = ".new-"
	newMarker = ".xbin-homestore-new"
)

// Create makes a's home, encrypted from its first byte: an empty volume,
// keyed from the vault for this account — its id and its instance — whose
// state says the volume is the home. It is for an account that has NO
// home yet — or whose homes/<id> is the previous home of an EARLIER
// account of the id (keptBy), which stays where it is, nobody's — and
// refuses every other case: a plaintext home of the account's own is
// replaced by Replace only, and an existing volume never. A volume of
// ANOTHER instance of the same id — a deleted account's, kept — is not
// this account's home and does not stand in the way: the new one is made
// beside it, under its own name.
//
// The volume is built beside its place, under homes/.enc/.new-…, and gets
// its name by one rename that replaces nothing: a crash before it leaves
// a directory that is no home; after it, a whole one. A creation that
// fails removes what it made — files of its own that no session ever saw
// — and nothing else. Then the home is written into xbind's record.
func (s *Store) Create(a Account) error { return s.create(a, false) }

// Replace makes a's home a new, empty encrypted one in place of its
// plaintext homes/<id> (D262): the volume's state names that directory,
// by its identity, as the person's previous home (Previous), which stays
// exactly where and as it is — nothing of it is read, carried over,
// written or removed. Refused (errPlainInUse) while a session holds the
// plaintext home (usePlain, under the same id lock): one person never has
// two homes in use.
func (s *Store) Replace(a Account) error { return s.create(a, true) }

// errPlainInUse: a session of the person's is open on their plaintext
// home, so it is not replaced now (Replace).
var errPlainInUse = errors.New("a session of this person is open on their unencrypted home")

// errNotPlainDir: homes/<id> is a link (an operator's home on another
// disk) or anything else but a plain directory — the person's home as it
// was: neither replaced nor shadowed by a volume (Policy answers it, WhyLink).
var errNotPlainDir = errors.New("the home is not a plain directory")

func (s *Store) create(a Account, replace bool) error {
	if err := s.checkAccount(a); err != nil {
		return err
	}
	// the account's id first — a plaintext home's birth for the same id
	// takes it too (BirthPlain): one or the other, never both (the review's
	// F4) — then its volume
	unlockID := s.lock(idLock(a.ID))
	defer unlockID()
	unlock := s.lock(a.volume())
	defer unlock()
	if err := s.checkStuck(a); err != nil {
		return err
	}
	st, err := s.stateOf(a)
	switch {
	case err != nil:
		return fmt.Errorf("%w: %v", ErrHomeExists, err)
	case st.State != StatePlain:
		return fmt.Errorf("%w (its state is %s)", ErrHomeExists, st.State)
	}
	nst := stateFile{State: StateEncrypted, Account: a.ID, Instance: a.Instance, Born: true}
	// Lstat: a link there counts as a home too, whatever it points at — and
	// is never replaced: an operator's home on another disk stays the home
	fi, err := os.Lstat(s.plainHome(a))
	switch {
	case err == nil && !fi.IsDir():
		return fmt.Errorf("%w: %s is a link or another kind of file — it is not replaced", errNotPlainDir, s.plainHome(a))
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %v", ErrHomeExists, err)
	case err != nil && replace:
		return fmt.Errorf("%w: %s is not there any more — it is not replaced", ErrHomeExists, s.plainHome(a))
	case err == nil && s.keptBy(a.ID, a.Instance) != "":
		// an earlier account's previous home: nobody's — not this account's
		// to replace, and no bar to a new home beside it
	case err == nil && !replace:
		return fmt.Errorf("%w: %s is there — a plaintext home is replaced only by Replace", ErrHomeExists, s.plainHome(a))
	case err == nil:
		id, err := dirIDOf(s.plainHome(a))
		if err != nil {
			return fmt.Errorf("%w: %s: %v — it is not replaced", ErrHomeExists, s.plainHome(a), err)
		}
		s.mu.Lock()
		inUse := s.plain[a.ID] > 0
		s.mu.Unlock()
		if inUse {
			return errPlainInUse
		}
		nst.Previous = &Previous{Path: filepath.ToSlash(filepath.Join("homes", a.ID)), ID: &id, Since: s.clock().UnixMilli()}
	}
	if err := s.availableNow(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := s.makeVolume(a, nst); err != nil {
		return err
	}
	// xbind's record, outside homes/ (record.go). The home is there and
	// whole without it; StateOf writes it at the next look if this fails.
	if st, err := readState(s.dir(a), a); err == nil {
		_ = s.record(a, st)
	}
	slog.Info("audit", "event", "home.create", "account", a.ID, "encrypted", true, "replaces", nst.Previous != nil)
	return nil
}

// makeVolume makes a's volume directory, homes/.enc/<id>.<instance>, with
// an empty gocryptfs volume keyed for a and the state st — under a's
// volume lock, which the caller holds, for an account that has no such
// directory (the caller has judged that). It is built beside its place,
// under homes/.enc/.new-…, and gets its name by one rename that replaces
// nothing: a crash before it leaves a directory that is no home (the
// sweep clears it at the next boot); after it, a whole one. A creation
// that fails removes what it made — files of its own that no session ever
// saw — and nothing else.
func (s *Store) makeVolume(a Account, st stateFile) error {
	// From here a key is derived and gocryptfs -init runs with it: a seal
	// waits for this as it waits for an open that starts a hold (join), so
	// that no gocryptfs of a creation outlives a seal that said "done".
	s.mu.Lock()
	epoch := s.epoch
	s.mu.Unlock()
	if err := s.join(epoch); err != nil {
		return err
	}
	defer s.starting.Done()
	pw, err := s.password(a)
	if err != nil {
		return err
	}
	key, err := keyPipe(pw)
	if err != nil {
		return err
	}
	defer key.Close()

	enc := s.encRoot()
	if err := s.makeEnc(); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(enc, newPrefix+a.volume()+"-")
	if err != nil {
		return fmt.Errorf("make the new home's directory: %w", err)
	}
	named := false
	defer func() {
		if !named {
			discardNew(enc, tmp)
		}
	}()
	// what this directory is, before anything else is in it
	if err := os.WriteFile(filepath.Join(tmp, newMarker), []byte("a home's volume being created by xbind; without a name yet\n"), 0o600); err != nil {
		return fmt.Errorf("mark the new home's directory: %w", err)
	}
	vol := filepath.Join(tmp, volumeDir)
	if err := os.Mkdir(vol, 0o700); err != nil {
		return fmt.Errorf("make the new home's volume: %w", err)
	}
	initVolume := s.initVolume
	if initVolume == nil {
		initVolume = sandbox.InitVolume
	}
	if err := initVolume(sandbox.HoldVolume{Cipher: vol, Bin: s.o.Gocryptfs, Key: key},
		sandbox.HoldOptions{HostUID: os.Getuid(), HostGID: os.Getgid()}); err != nil {
		err = fmt.Errorf("the new home's volume could not be created: %w", err)
		var running *sandbox.HoldStillRunning
		if errors.As(err, &running) {
			// the run that was given the key could not be ended: noted, so
			// that a seal says so and nothing more is made for this account
			s.noteStuck(a, running.Done, fmt.Errorf("%s's home: %w — its key may still be in memory", a.ID, err))
		}
		return err
	}
	if fi, err := os.Lstat(filepath.Join(vol, volumeConf)); err != nil || !fi.Mode().IsRegular() {
		return errors.New("the new home's volume was not created (no gocryptfs.conf)")
	}
	lock, err := os.OpenFile(filepath.Join(tmp, lockName), os.O_RDONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("make the new home's lock: %w", err)
	}
	lock.Close()
	if err := writeState(tmp, st); err != nil {
		return fmt.Errorf("write the new home's state: %w", err)
	}
	// Whole: it stops being "a creation that did not finish" — a named
	// volume never holds the marker — and gets its name, with nothing
	// replaced: a directory that appeared meanwhile (another xbind on this
	// workspace) wins, and this one is discarded.
	// removes-ok: the creation's own marker file, in the directory this call made
	if err := os.Remove(filepath.Join(tmp, newMarker)); err != nil {
		return fmt.Errorf("finish the new home's directory: %w", err)
	}
	if err := renameNoReplace(tmp, s.dir(a)); err != nil {
		// (a failed creation again, for the sweep and for discardNew)
		_ = os.WriteFile(filepath.Join(tmp, newMarker), nil, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: %s appeared while it was being created", ErrHomeExists, s.dir(a))
		}
		return fmt.Errorf("name the new home: %w", err)
	}
	named = true
	if d, err := os.Open(enc); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// idLock names the lock of an account id as a whole (Store.lock): a
// volume's name is "<id>.<instance>", and no id holds a ":".
func idLock(id string) string { return "id:" + id }

// BirthPlain makes id's PLAINTEXT home, homes/<id>, for an account whose
// home is not born encrypted (Policy: Home.New and not Encrypted) — under
// the account id's lock, which a Create for the id takes too, and only
// when no volume of the id has appeared meanwhile: a session whose look
// said "plaintext" never makes a plaintext home beside a volume another
// session made in between (the review's F4; Create refuses an existing
// homes/<id> the same way). An existing homes/<id> is the home: nothing is
// done. A new one is written into xbind's record with why it is not
// encrypted (the review's note (b)). why and says are the policy's.
func (s *Store) BirthPlain(id, why, says string) error {
	if !accountRe.MatchString(id) || id == "owner" {
		return fmt.Errorf("%w: %q", ErrNotAnAccount, id)
	}
	unlock := s.lock(idLock(id))
	defer unlock()
	if err := s.checkWorld(); err != nil {
		return err
	}
	if det := s.Detached(id, ""); len(det) > 0 {
		return fmt.Errorf("%w: %s holds %s for this account now — a plaintext home is not made beside it; start the session again", ErrHomeExists, s.encRoot(), strings.Join(det, ", "))
	}
	if s.birthPlain != nil {
		s.birthPlain(id)
	}
	err := os.Mkdir(s.plainHome(Account{ID: id}), 0o700)
	switch {
	case errors.Is(err, fs.ErrExist):
		return nil // made already: the home
	case err != nil:
		return fmt.Errorf("make the home %s: %w", s.plainHome(Account{ID: id}), err)
	}
	if err := s.notePlain(id, plainEntry{Why: why, Says: says, Since: s.clock().UnixMilli()}); err != nil {
		slog.Warn("homestore: why a plaintext home was born so could not be written into xbind's record", "account", id, "err", err)
	}
	return nil
}

// isUnfinished reports a directory that is a creation which did not
// finish: directly under homes/.enc, with a creation's name, a real
// directory of its own (no link), holding the creation's marker as a
// regular file. A home's volume is none of this: its name starts with an
// account id, which never starts with a dot, and it never holds the
// marker (Create removes it before the volume gets its name).
func isUnfinished(enc, dir string) bool {
	if filepath.Dir(dir) != enc || filepath.Base(enc) != encDir || !strings.HasPrefix(filepath.Base(dir), newPrefix) {
		return false
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return false
	}
	fi, err := os.Lstat(filepath.Join(dir, newMarker))
	return err == nil && fi.Mode().IsRegular()
}

// discardNew removes the directory of a volume whose creation did not
// finish: exactly the files Create makes, each by name, never a tree —
// anything else found in it stops the removal and stays, with the
// directory. It was made by a Create under a name no account has, was
// never named as a home, and was never mounted: it holds nothing of a
// person's. A directory that is not one of those (isUnfinished) is not
// touched.
//
// Every removal is made THROUGH the directory itself (os.Root): a name is
// looked up beneath it and nowhere else, so nothing put in its place
// meanwhile — a link, another directory under the same path — can send a
// removal anywhere but into the directory that was checked.
func discardNew(enc, tmp string) {
	if !isUnfinished(enc, tmp) {
		if _, err := os.Lstat(tmp); err == nil {
			slog.Error("homestore: not removing a directory that is not an unfinished creation's", "dir", tmp)
		}
		return
	}
	left := func(err error) {
		slog.Warn("homestore: an unfinished creation's directory was left behind", "dir", tmp, "err", err)
	}
	parent, err := os.OpenRoot(enc)
	if err != nil {
		left(err)
		return
	}
	defer parent.Close()
	base := filepath.Base(tmp)
	root, err := parent.OpenRoot(base)
	if err != nil {
		left(err)
		return
	}
	defer root.Close()
	// (what is open now is the directory that carries the marker: checked
	// again through it, not through its path)
	if fi, err := root.Lstat(newMarker); err != nil || !fi.Mode().IsRegular() {
		slog.Error("homestore: not removing a directory that is not an unfinished creation's", "dir", tmp)
		return
	}
	for _, f := range []string{
		filepath.Join(volumeDir, volumeConf),
		filepath.Join(volumeDir, volumeConf+".tmp"), // (while gocryptfs writes it)
		filepath.Join(volumeDir, volumeIV),
		volumeDir,
		lockName,
		stateName,
		newMarker, // last of the files: until then the directory says what it is
	} {
		// removes-ok: an unfinished Create's own work file, by its exact name, beneath the directory that carries the creation's marker and never had a home's name
		if err := root.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			left(err)
			return
		}
	}
	// removes-ok: that directory itself, now empty (rmdir), beneath homes/.enc
	if err := parent.Remove(base); err != nil && !errors.Is(err, fs.ErrNotExist) {
		left(err)
	}
}
