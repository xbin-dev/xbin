package homestore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// State is where a person's home is kept (the design's §5.1).
type State string

const (
	// StatePlain: homes/<user> is the home, as it always was. There is no
	// homes/.enc/<account id>.
	StatePlain State = "plain"
	// StateMigrating: homes/<user> is still the home in use; a partial
	// volume is being filled beside it (release B).
	StateMigrating State = "migrating"
	// StateEncrypted: the volume is the home. A homes/<user> that still
	// exists is the kept original: never mounted, never written again.
	StateEncrypted State = "encrypted"
)

// stateVersion is the format of state.json this xbind writes and reads.
const stateVersion = 1

// stateFile is homes/.enc/<account id>/state.json.
type stateFile struct {
	V     int   `json:"v"`
	State State `json:"state"`
	// Account is the id the volume's key is derived from: the directory's
	// own name, written down so a directory renamed by hand is noticed —
	// its key would not open it.
	Account string `json:"account"`
	// Since is when the home entered this state (Unix milliseconds).
	Since int64 `json:"since"`
	// Born: the home was created encrypted; there is no plaintext original.
	Born bool `json:"born,omitempty"`
}

// The files of a person's directory under homes/.enc.
const (
	encDir     = ".enc"
	volumeDir  = "vol"
	stateName  = "state.json"
	lockName   = "lock"
	volumeConf = "gocryptfs.conf"
	volumeIV   = "gocryptfs.diriv"
)

// OwnOverlay is the overlay of a person's own home in their hold: an empty
// lower, the volume's home directory as the upper.
const OwnOverlay = "own"

// The directories of a volume, inside it.
const (
	volHome = "home" // the person's home
	volWork = "work" // the own overlay's work directory
)

// ErrNotAnAccount: the id names no account that can have a volume — the
// root token's "owner", which has no account and so no key (its home,
// homes/owner, is left exactly as it is), or a name that is not a plain id.
var ErrNotAnAccount = errors.New("not an account that can have an encrypted home")

// ErrStateUnreadable: homes/.enc/<id> is there and what it says cannot be
// relied on. The person's sessions are refused with the reason; nothing
// is created, replaced or repaired, and their plaintext home is not opened.
var ErrStateUnreadable = errors.New("this home's state cannot be read")

// accountRe is an id that is safe as a directory and in a key's label:
// the ids xbind gives accounts (internal/users), and the older ones its
// home keys already allowed. A home key outside it stays plaintext.
var accountRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// checkAccount reports why id cannot have a volume.
func checkAccount(id string) error {
	switch {
	case id == "owner":
		return fmt.Errorf("%w: the owner key has no account", ErrNotAnAccount)
	case !accountRe.MatchString(id):
		return fmt.Errorf("%w: %q is not a plain account id", ErrNotAnAccount, id)
	}
	return nil
}

// encRoot is homes/.enc.
func (s *Store) encRoot() string { return filepath.Join(s.o.Root, "homes", encDir) }

// dir is homes/.enc/<account id>.
func (s *Store) dir(account string) string { return filepath.Join(s.encRoot(), account) }

// plainHome is homes/<account id>: the plaintext home, or the kept original.
func (s *Store) plainHome(account string) string {
	return filepath.Join(s.o.Root, "homes", account)
}

// StateOf is where account's home is kept. StatePlain means there is no
// directory for it under homes/.enc at all. An error wrapping
// ErrStateUnreadable means there is one and it cannot be relied on: the
// caller refuses that person's sessions with it — it never falls back to
// the plaintext home, and nothing here creates or repairs anything.
func (s *Store) StateOf(account string) (State, error) {
	if err := checkAccount(account); err != nil {
		return "", err
	}
	st, err := readState(s.dir(account), account)
	return st.State, err
}

// readState reads the state of the home kept at dir.
func readState(dir, account string) (stateFile, error) {
	refuse := func(format string, a ...any) (stateFile, error) {
		return stateFile{}, fmt.Errorf("%w: %s", ErrStateUnreadable, fmt.Sprintf(format, a...))
	}
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Not there. (A homes/ that is a link to a disk that is not mounted
		// answers the same: a home is then made where homes/ points, as a
		// plaintext home always was.)
		return stateFile{State: StatePlain, Account: account}, nil
	case err != nil:
		return refuse("%v", err)
	case !fi.IsDir():
		return refuse("%s is not a directory", dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, stateName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return refuse("%s is there without its %s — xbind will not guess whether it holds a home", dir, stateName)
		}
		return refuse("%v", err)
	}
	var st stateFile
	if err := json.Unmarshal(b, &st); err != nil {
		return refuse("%s: %v", filepath.Join(dir, stateName), err)
	}
	switch {
	case st.V < 1 || st.V > stateVersion:
		return refuse("%s is format %d, and this xbind knows format %d", filepath.Join(dir, stateName), st.V, stateVersion)
	case st.Account != account:
		return refuse("%s says it is %q's home, and it is in %q's directory", filepath.Join(dir, stateName), st.Account, account)
	case st.State != StateMigrating && st.State != StateEncrypted:
		return refuse("%s says state %q", filepath.Join(dir, stateName), st.State)
	}
	if st.State == StateEncrypted {
		// the volume it says is the home must be one
		if fi, err := os.Lstat(filepath.Join(dir, volumeDir, volumeConf)); err != nil || !fi.Mode().IsRegular() {
			return refuse("%s says the home is encrypted, and %s holds no volume", filepath.Join(dir, stateName), filepath.Join(dir, volumeDir))
		}
	}
	return st, nil
}

// writeState writes dir's state.json: the whole new file or the old one,
// never a torn one, on disk before it has its name.
func writeState(dir string, st stateFile) error {
	st.V = stateVersion
	if st.Since == 0 {
		st.Since = time.Now().UnixMilli()
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(dir, stateName), append(b, '\n'), 0o600)
}
