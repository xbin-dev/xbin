package homestore

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// ErrHomeExists: the account already has a home — a volume, a plaintext
// home, or a directory under homes/.enc that cannot be read. A home is
// created once, for an account that has none.
var ErrHomeExists = errors.New("this account already has a home")

// newPrefix starts the name of a volume being created, under homes/.enc.
// No account id starts with a dot, so it is never taken for a home.
const newPrefix = ".new-"

// Create makes account's home, encrypted from its first byte: an empty
// volume, keyed from the vault, whose state says the volume is the home.
// It is for an account that has NO home yet, and refuses every other
// case — an existing plaintext home is migrated (release B), never
// shadowed by an empty volume; an existing homes/.enc/<id> is never
// replaced.
//
// The volume is built beside its place, under homes/.enc/.new-<id>-<random>,
// and gets its name by one rename that replaces nothing: a crash before
// it leaves a directory that is no home; after it, a whole one. A creation
// that fails removes what it made — files of its own that no session ever
// saw — and nothing else.
func (s *Store) Create(account string) error {
	if err := checkAccount(account); err != nil {
		return err
	}
	unlock := s.lock(account)
	defer unlock()
	st, err := readState(s.dir(account), account)
	switch {
	case err != nil:
		return fmt.Errorf("%w: %v", ErrHomeExists, err)
	case st.State != StatePlain:
		return fmt.Errorf("%w (its state is %s)", ErrHomeExists, st.State)
	}
	// Lstat: a link there counts as a home too, whatever it points at
	if _, err := os.Lstat(s.plainHome(account)); err == nil {
		return fmt.Errorf("%w: %s is there — it is migrated, not replaced", ErrHomeExists, s.plainHome(account))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrHomeExists, err)
	}
	if err := s.Available(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	pw, err := s.password(account)
	if err != nil {
		return err
	}
	key, err := keyPipe(pw)
	if err != nil {
		return err
	}
	defer key.Close()

	enc := s.encRoot()
	if err := os.MkdirAll(enc, 0o700); err != nil {
		return fmt.Errorf("make %s: %w", enc, err)
	}
	tmp, err := os.MkdirTemp(enc, newPrefix+account+"-")
	if err != nil {
		return fmt.Errorf("make the new home's directory: %w", err)
	}
	named := false
	defer func() {
		if !named {
			discardNew(tmp)
		}
	}()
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
		return fmt.Errorf("the new home's volume could not be created: %w", err)
	}
	if fi, err := os.Lstat(filepath.Join(vol, volumeConf)); err != nil || !fi.Mode().IsRegular() {
		return errors.New("the new home's volume was not created (no gocryptfs.conf)")
	}
	lock, err := os.OpenFile(filepath.Join(tmp, lockName), os.O_RDONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("make the new home's lock: %w", err)
	}
	lock.Close()
	if err := writeState(tmp, stateFile{State: StateEncrypted, Account: account, Born: true}); err != nil {
		return fmt.Errorf("write the new home's state: %w", err)
	}
	// its name, and nothing replaced: a directory that appeared meanwhile
	// (another xbind on this workspace) wins, and this one is discarded
	if err := renameNoReplace(tmp, s.dir(account)); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: %s appeared while it was being created", ErrHomeExists, s.dir(account))
		}
		return fmt.Errorf("name the new home: %w", err)
	}
	named = true
	if d, err := os.Open(enc); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	slog.Info("audit", "event", "home.create", "account", account, "encrypted", true)
	return nil
}

// discardNew removes the directory of a volume whose creation failed:
// exactly the files Create makes, each by name, never a tree — anything
// else found in it stops the removal and stays, with the directory. It was
// made by this call under a name no account has, was never named as a
// home, and was never mounted: it holds nothing of a person's.
func discardNew(tmp string) {
	if filepath.Base(filepath.Dir(tmp)) != encDir || len(filepath.Base(tmp)) <= len(newPrefix) || filepath.Base(tmp)[:len(newPrefix)] != newPrefix {
		slog.Error("homestore: not removing a directory that is not a failed creation's", "dir", tmp)
		return
	}
	for _, f := range []string{
		filepath.Join(volumeDir, volumeConf),
		filepath.Join(volumeDir, volumeIV),
		volumeDir,
		lockName,
		stateName,
		"",
	} {
		// removes-ok: a failed Create's own work file, by its exact name, in the directory that call made and never named as a home
		if err := os.Remove(filepath.Join(tmp, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("homestore: a failed creation's directory was left behind", "dir", tmp, "err", err)
			return
		}
	}
}
