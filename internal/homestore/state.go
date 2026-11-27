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

// Account is whose home it is: an account's id AND which account of that
// id it is — its instance, the nonce the users store gives an account's
// record and never gives again (users.User.UID, "the incarnation",
// minted by Store.EnsureUID).
//
// An id alone does not name a person for good: an account can be deleted
// and another made under the same id (the users store keeps a tombstone
// of every deleted id and refuses to allot it again, but an id deleted
// before tombstones existed, or one that comes back by a road that is
// deliberately left open, can recur). The deleted person's volume stays
// on disk — xbind never deletes a home — and must never be the new
// person's. So everything a volume is, is the id AND the instance: its
// directory's name, the label its key is derived under, and what its
// state.json says it belongs to. Another instance of the same id does not
// find the volume, could not decrypt it, and is refused if a directory
// was renamed to pass for it.
type Account struct {
	ID       string
	Instance string
}

// volume names the account's directory under homes/.enc — and its hold,
// its lock, its cgroup leaf: "<id>.<instance>". An id is at most 64
// characters of [A-Za-z0-9._-] and an instance exactly 32 hex digits, so
// the name is one path segment that says both, and two accounts never
// share one.
func (a Account) volume() string { return a.ID + "." + a.Instance }

// State is where a person's home is kept (the design's §5.1).
type State string

const (
	// StatePlain: homes/<user> is the home, as it always was. There is no
	// volume for the account under homes/.enc, and xbind's record does
	// not say there should be.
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

// stateFile is homes/.enc/<id>.<instance>/state.json.
type stateFile struct {
	V     int   `json:"v"`
	State State `json:"state"`
	// Account and Instance are whose volume it is — the directory's own
	// name, written down so that a directory renamed by hand is noticed:
	// its key would not open it either.
	Account  string `json:"account"`
	Instance string `json:"instance"`
	// Since is when the home entered this state (Unix milliseconds).
	Since int64 `json:"since"`
	// Born: the home was created encrypted; there is no plaintext original.
	Born bool `json:"born,omitempty"`
}

// The files of a volume's directory under homes/.enc.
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

// ErrNotAnAccount: there is no account here that can have a volume — the
// root token's "owner", which has no account and so no key (its home,
// homes/owner, is left exactly as it is), an id that is not a plain id,
// or an account without an instance.
var ErrNotAnAccount = errors.New("not an account that can have an encrypted home")

// ErrStateUnreadable: what xbind can see of this home cannot be relied on
// — its directory under homes/.enc, xbind's own record of it, or homes/
// itself. The person's sessions are refused with the reason; nothing is
// created, replaced or repaired, and their plaintext home is not opened.
var ErrStateUnreadable = errors.New("this home's state cannot be read")

// accountRe is an id that is safe as a directory and in a key's label:
// the ids xbind gives accounts (internal/users), and the older ones its
// home keys already allowed. A home key outside it stays plaintext.
var accountRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// instanceRe is an account's instance: 128 random bits as 32 lower hex
// digits (users.UIDOK).
var instanceRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// checkAccount reports why a cannot have a volume.
func checkAccount(a Account) error {
	switch {
	case a.ID == "owner":
		return fmt.Errorf("%w: the owner key has no account", ErrNotAnAccount)
	case !accountRe.MatchString(a.ID):
		return fmt.Errorf("%w: %q is not a plain account id", ErrNotAnAccount, a.ID)
	case !instanceRe.MatchString(a.Instance):
		return fmt.Errorf("%w: account %s was given no instance (xbind's own fault: a home is keyed by the account's id and its instance)", ErrNotAnAccount, a.ID)
	}
	return nil
}

// homesRoot is the workspace's homes/.
func (s *Store) homesRoot() string { return filepath.Join(s.o.Root, "homes") }

// encRoot is homes/.enc.
func (s *Store) encRoot() string { return filepath.Join(s.homesRoot(), encDir) }

// dir is the account's directory, homes/.enc/<id>.<instance>.
func (s *Store) dir(a Account) string { return filepath.Join(s.encRoot(), a.volume()) }

// plainHome is homes/<account id>: the plaintext home, or the kept original.
func (s *Store) plainHome(a Account) string { return filepath.Join(s.homesRoot(), a.ID) }

// homesID is what homes/ resolved to: where its links lead, and the
// directory found there.
type homesID struct {
	path string
	info os.FileInfo
}

func (h homesID) present() bool { return h.info != nil }

func (h homesID) same(o homesID) bool {
	return h.present() && o.present() && h.path == o.path && os.SameFile(h.info, o.info)
}

func (h homesID) String() string {
	if !h.present() {
		return "nothing"
	}
	return h.path
}

// homesNow resolves homes/ as it is now.
func (s *Store) homesNow() homesID {
	p, err := filepath.EvalSymlinks(s.homesRoot())
	if err != nil {
		return homesID{}
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return homesID{}
	}
	return homesID{path: p, info: fi}
}

// checkHomes refuses when homes/ is no longer the directory it was when
// xbind started: an operator's link to another disk that now dangles or
// leads elsewhere, a mount that went or came underneath it. Every volume
// xbind knows is in THAT directory; another one in its place has none of
// them, and a home must not be judged "not there yet" for it. A homes/
// that was not there at the start is taken as it first appears.
func (s *Store) checkHomes() error {
	now := s.homesNow()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.homes.present():
		s.homes = now // (first sight — or still nothing)
		return nil
	case !now.same(s.homes):
		return fmt.Errorf("%w: homes/ is not the directory it was when xbind started (it was %s, it is %s now) — a disk that is not mounted, or a link that was changed. Nothing is opened or made there; restart xbind once homes/ is back",
			ErrStateUnreadable, s.homes, now)
	}
	return nil
}

// StateOf is where a's home is kept.
//
// StatePlain is answered ONLY when nothing says otherwise: there is no
// directory for the account under homes/.enc, AND xbind's own record
// (record.go, kept outside homes/) does not list it. A record without its
// volume — homes/ on a disk that is not mounted — is refused, never
// answered "plain": the caller would make an empty plaintext home for a
// person whose home is encrypted.
//
// An error wrapping ErrStateUnreadable means the home cannot be judged:
// the caller refuses that person's sessions with it — it never falls back
// to the plaintext home. Nothing here creates anything; the one thing it
// writes is xbind's record, when a volume is there and the record had
// lost it.
func (s *Store) StateOf(a Account) (State, error) {
	st, err := s.stateOf(a)
	return st.State, err
}

func (s *Store) stateOf(a Account) (stateFile, error) {
	if err := checkAccount(a); err != nil {
		return stateFile{}, err
	}
	if err := s.checkHomes(); err != nil {
		return stateFile{}, err
	}
	rec, recorded, recErr := s.recorded(a)
	st, err := readState(s.dir(a), a)
	switch {
	case err != nil:
		return stateFile{}, err
	case st.State == StatePlain && recErr != nil:
		return stateFile{}, fmt.Errorf("%w: xbind's record of the homes it keeps encrypted cannot be read (%v), so it cannot tell whether %s's is one of them", ErrStateUnreadable, recErr, a.ID)
	case st.State == StatePlain && recorded:
		return stateFile{}, fmt.Errorf("%w: xbind's record says %s's home is encrypted (since %s), and its volume is not at %s — is homes/ on a disk that is not mounted? It is not replaced by an empty home",
			ErrStateUnreadable, a.ID, time.UnixMilli(rec.Since).UTC().Format("2006-01-02"), s.dir(a))
	case st.State == StateEncrypted && !recorded && recErr == nil:
		// the volume is there and the record is not (a data/ restored from
		// before it, a crash between the two writes): the record follows
		s.record(a, st)
	}
	return st, nil
}

// readState reads the state of the home kept at dir for a.
func readState(dir string, a Account) (stateFile, error) {
	refuse := func(format string, args ...any) (stateFile, error) {
		return stateFile{}, fmt.Errorf("%w: %s", ErrStateUnreadable, fmt.Sprintf(format, args...))
	}
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return stateFile{State: StatePlain, Account: a.ID, Instance: a.Instance}, nil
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
	case st.Account != a.ID:
		return refuse("%s says it is %q's home, and it is in %q's directory", filepath.Join(dir, stateName), st.Account, a.ID)
	case st.Instance != a.Instance:
		// (the directory was renamed to pass for this account's: the name
		// says this instance, the volume another)
		return refuse("%s is a kept home of a deleted account: it belongs to an earlier account with the id %q, not to this one — it is not opened, moved or removed", dir, a.ID)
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

// Kept lists the volumes under homes/.enc that belong to OTHER instances
// of a's id: homes of accounts that were deleted and whose id is in use
// again. They are a's in nothing — not found by it, not decryptable with
// its key — and stay where they are until an admin decides (xbind never
// deletes a home). The names are the directories' own.
func (s *Store) Kept(a Account) []string {
	if checkAccount(a) != nil {
		return nil
	}
	ents, err := os.ReadDir(s.encRoot())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		name := e.Name()
		if len(name) != len(a.ID)+33 || name[:len(a.ID)+1] != a.ID+"." || name == a.volume() {
			continue
		}
		if instanceRe.MatchString(name[len(a.ID)+1:]) {
			out = append(out, name)
		}
	}
	return out
}
