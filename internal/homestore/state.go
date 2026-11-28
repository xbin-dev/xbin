package homestore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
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
	// Migration: the home was moved here from its plaintext directory
	// (migrate.go) — under way while the state is migrating, done and
	// verified once it is encrypted. Absent for a home born encrypted.
	// (Fields added within format 1: an xbind that does not know them
	// reads the state as before.)
	Migration *Migration `json:"migration,omitempty"`
}

// TileMigration is one of a person's homes on tiles moved into the volume
// with their home (migrate.go): D255's id, the plaintext directory it was
// copied from (relative to the workspace, "data/home-copies/<id>/<tile
// id>/home") and the digest the two had when the home became encrypted.
type TileMigration struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Digest string `json:"digest,omitempty"`
	// From is its directory's identity when this copy of it was begun (a
	// run again resumes only into a copy of the same one).
	From *DirID `json:"from,omitempty"`
	// Left: the tree was LEFT OUT of the move, and why — refused for what
	// it holds (its own preflight, probe or copy) or the space; Path, the
	// entry. Its plaintext original stays where it is, kept, never used.
	Left string `json:"left,omitempty"`
	Path string `json:"path,omitempty"`
	// Forgotten: its person forgot it since the move (ForgetTile): the
	// volume holds it no more, whatever xbind's record says.
	Forgotten bool `json:"forgotten,omitempty"`
}

// Migration is what a migrated home's state says of its move.
type Migration struct {
	// Source is the plaintext home it was copied from, relative to the
	// workspace ("homes/<id>").
	Source string `json:"source"`
	// Started is when its volume was made (Unix milliseconds).
	Started int64 `json:"started"`
	// From is the source directory as it was when this unfinished copy was
	// begun: a run again resumes only into a copy of THAT directory (the
	// review's F5) — a homes/<id> made again since (deleted by hand, and
	// born anew by a session) is not the home this copy is of, and the
	// copy's removals would have taken what the old home had.
	From *DirID `json:"from,omitempty"`
	// Full: the next copy writes every file again — a verify did not
	// match, and a file changed in place with its mtime set back is not
	// seen by a copy that skips what has its size and mtime.
	Full bool `json:"full,omitempty"`
	// Digest is the digest (internal/hometree, "xbin-treesum/1") that the
	// source and the volume BOTH had when the home became encrypted, and
	// Verified when that was (Unix milliseconds). Set at the flip, never
	// before: an encrypted state without them is a born one.
	Digest   string `json:"digest,omitempty"`
	Verified int64  `json:"verified,omitempty"`
	// Kept is the plaintext original left where it was (the owner's rule:
	// xbind never removes it): never mounted, never written again.
	Kept *Kept `json:"kept,omitempty"`
	// Tiles are the person's homes on tiles (D255) moved in with the home
	// — each its own copy and digest pair, all made the volume's in this
	// same write (migrate.go), their plaintext originals kept untouched
	// under data/home-copies. Absent: none was moved.
	Tiles []TileMigration `json:"tiles,omitempty"`
}

// DirID is a directory's identity on its filesystem: device and inode,
// and its birth time where the filesystem keeps one (statx), so that an
// inode number given again to another directory is told apart.
type DirID struct {
	Dev       uint64 `json:"dev"`
	Ino       uint64 `json:"ino"`
	BirthSec  int64  `json:"birthSec,omitempty"`
	BirthNsec uint32 `json:"birthNsec,omitempty"`
}

// Kept is a migrated home's plaintext original, as it was at the flip.
type Kept struct {
	// ID is the original's identity: it is the kept original where (and
	// only while) a directory with THIS identity is at Path — moved away by
	// an admin, it is no longer in anyone's way (the review's F4)
	ID        *DirID `json:"id,omitempty"`
	Path      string `json:"path"`      // relative to the workspace: "homes/<id>"
	Bytes     int64  `json:"bytes"`     // its files' logical size, each inode once
	Allocated int64  `json:"allocated"` // what they take on disk
	Entries   int64  `json:"entries"`
	Since     int64  `json:"since"` // the flip (Unix milliseconds)
}

// encMarker is the file that says homes/.enc is xbind's own making: it is
// written when xbind makes the directory (makeEnc). Where xbind's record
// cannot be read, a homes/.enc that carries it is still believed — the
// disk then answers who has a volume — and one without it is not.
const encMarker = ".xbin-homestore"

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
// homes/owner, is left exactly as it is), or an id that is no account's
// at all (not a plain id). It is NOT a refusal: the caller gives such a
// principal the plaintext home it always had. An ACCOUNT without an
// instance is never this — it is ErrStateUnreadable (checkAccount).
var ErrNotAnAccount = errors.New("not an account that can have an encrypted home")

// ErrStateUnreadable: what xbind can see of this home cannot be relied on
// — its directory under homes/.enc, xbind's own record of it, or homes/
// itself. The person's sessions are refused with the reason; nothing is
// created, replaced or repaired, and their plaintext home is not opened.
var ErrStateUnreadable = errors.New("this home's state cannot be read")

// ErrHomeDetached: homes/.enc holds a volume for this account's id under
// ANOTHER instance, and no deleted account explains it (Options.Retired):
// it is this account's own home, from before its record lost the instance
// — users.json restored from an older copy, or rewritten by an older xbind
// after a downgrade. The account is not given an empty home beside its
// real one: its sessions are refused (the error wraps ErrStateUnreadable
// too) until an admin re-attaches the volume. Never guessed, never adopted.
var ErrHomeDetached = errors.New("this account's encrypted home belongs to an earlier record of the account")

// accountRe is an id that is safe as a directory and in a key's label:
// the ids xbind gives accounts (internal/users), and the older ones its
// home keys already allowed. A home key outside it stays plaintext.
var accountRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// instanceRe is an account's instance: 128 random bits as 32 lower hex
// digits (users.UIDOK).
var instanceRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// checkAccount reports why a cannot be judged or given a volume.
//
// Two kinds of answer, and the caller does opposite things with them:
//
//   - ErrNotAnAccount — the root token's "owner", or an id that is no
//     account's: no volume can be its, and its home is the plaintext one
//     it always had, untouched;
//   - ErrStateUnreadable — an ACCOUNT's id with no instance, or with one
//     that is not an instance: the account's record has lost what keys its
//     home (users.json restored from an older copy, rewritten by an older
//     xbind) or never got it. It is refused, NEVER answered as plaintext:
//     its home may be a volume under the instance it lost. Where homes/.enc
//     holds such a volume (Detached), the refusal says so and wraps
//     ErrHomeDetached too.
func (s *Store) checkAccount(a Account) error {
	switch {
	case a.ID == "owner":
		return fmt.Errorf("%w: the owner key has no account", ErrNotAnAccount)
	case !accountRe.MatchString(a.ID):
		return fmt.Errorf("%w: %q is not a plain account id", ErrNotAnAccount, a.ID)
	case !instanceRe.MatchString(a.Instance):
		if det := s.Detached(a.ID, ""); len(det) > 0 {
			return fmt.Errorf("%w: %w — account %s has no instance in its record, and %s holds %s for its id, which no deleted account explains: as after users.json was restored from an older copy, or rewritten by an older xbind. It is not given a home of any other kind; an admin re-attaches that one",
				ErrStateUnreadable, ErrHomeDetached, a.ID, s.encRoot(), strings.Join(det, ", "))
		}
		return fmt.Errorf("%w: account %s has no instance in its record (a home is keyed by the account's id and its instance) — its home is not judged, and not opened as plaintext, until it has one", ErrStateUnreadable, a.ID)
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

// checkHomes refuses when homes/ cannot be the directory the homes are in:
//
//   - it is a LINK THAT DANGLES — at boot or later: an operator's homes/ on
//     another disk that is not mounted. Everybody is refused, whatever
//     xbind's record says or has lost: nothing is "not there yet" behind a
//     link that leads nowhere;
//   - it is no longer the directory it was when xbind started: a link that
//     was changed, a mount that went or came underneath it. Every volume
//     xbind knows is in THAT directory; another one in its place has none
//     of them. This holds until xbind is restarted — it never takes another
//     homes/ for its own while it runs — and the refusal says so.
//
// A homes/ that was not there at the start is taken as it first appears.
func (s *Store) checkHomes() error {
	if fi, err := os.Lstat(s.homesRoot()); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if _, err := os.Stat(s.homesRoot()); err != nil {
			return fmt.Errorf("%w: homes/ is a link to a directory that is not there (%v) — is the disk it is on mounted? Nobody's home is opened or made until it is",
				ErrStateUnreadable, err)
		}
	}
	now := s.homesNow()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.homes.present():
		s.homes = now // (first sight — or still nothing)
		return nil
	case !now.same(s.homes):
		return fmt.Errorf("%w: homes/ is not the directory it was when xbind started (it was %s, it is %s now) — a disk that is not mounted, or a link or mount that was changed. Nothing is opened or made there. Put homes/ back, or, if it was moved on purpose, restart xbind",
			ErrStateUnreadable, s.homes, now)
	}
	return nil
}

// makeEnc makes homes/.enc, if it is not there, and marks it as xbind's.
func (s *Store) makeEnc() error {
	enc := s.encRoot()
	if err := os.MkdirAll(enc, 0o700); err != nil {
		return fmt.Errorf("make %s: %w", enc, err)
	}
	m := filepath.Join(enc, encMarker)
	if fi, err := os.Lstat(m); err == nil {
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a file", m)
		}
		return nil
	}
	f, err := os.OpenFile(m, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("mark %s: %w", enc, err)
	}
	_, err = f.WriteString("xbind keeps people's encrypted homes in this directory (one volume each); it made it, and this file says so\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// encState reports whether homes/.enc is there (a real directory), and
// whether it carries xbind's marker.
func (s *Store) encState() (there, marked bool) {
	fi, err := os.Lstat(s.encRoot())
	if err != nil || !fi.IsDir() {
		return false, false
	}
	m, err := os.Lstat(filepath.Join(s.encRoot(), encMarker))
	return true, err == nil && m.Mode().IsRegular()
}

// checkWorld is what has to hold before anybody's home is judged, made or
// probed for: homes/ is the directory it was (checkHomes), and — where
// xbind's record says this workspace keeps encrypted homes — homes/.enc is
// there. A record without any homes/.enc is a homes/ that is not the disk
// it was (a bare mount point, a restore without it): everybody is refused,
// also those the record does not list, because an empty plaintext home
// made there now would sit where the real homes come back. It asks only
// whether the record EXISTS: one that cannot be read says as much.
func (s *Store) checkWorld() error {
	if err := s.checkHomes(); err != nil {
		return err
	}
	if _, err := os.Lstat(s.recordPath()); err == nil || !errors.Is(err, fs.ErrNotExist) {
		if there, _ := s.encState(); !there {
			return fmt.Errorf("%w: xbind's record (%s) says this workspace keeps encrypted homes, and %s is not there — homes/ is not the disk it was: not mounted, or restored without it. Nobody's home is opened or made until it is back",
				ErrStateUnreadable, s.recordPath(), s.encRoot())
		}
	}
	return nil
}

// StateOf is where a's home is kept.
//
// StatePlain is answered ONLY when nothing says otherwise. For an account
// with no directory of its own under homes/.enc that takes all of:
//
//   - homes/ is the directory it was, and no dangling link (checkHomes);
//   - xbind's record (record.go, kept outside homes/) does not list the
//     account — a record without its volume is homes/ on a disk that is
//     not mounted, and is refused, never answered "plain";
//   - where the record exists at all, homes/.enc is there (checkWorld);
//   - where the record cannot be READ, homes/.enc is there with xbind's
//     marker: the disk then answers (no volume for the id: plain), and the
//     record's trouble is a standing problem an admin sees (Problems). A
//     plaintext home is not refused for a file that concerns other
//     people's homes — and without the marker nothing answers, so it is;
//   - homes/.enc holds no volume of the id under another instance that no
//     deleted account explains (ErrHomeDetached).
//
// What is left as a residual, and is said in the plan: a record that is
// LOST together with a homes/ that is present and has no .enc is not
// tellable from a workspace that never had an encrypted home, and answers
// "plain" — the record has to be in every backup of data/.
//
// StateMigrating is a state this xbind never writes: it is what a later
// release's migration leaves, and what a downgrade to this one then
// meets. It means what it says there — the plaintext home is the one in
// use, the volume beside it is partial — so it is accepted, resolves to
// the plaintext home (Acquire: ErrNotEncrypted), and the partial volume is
// never opened and never touched.
//
// An error wrapping ErrStateUnreadable means the home cannot be judged:
// the caller refuses that person's sessions with it — it never falls back
// to the plaintext home. Nothing here creates anything; the one thing it
// writes is xbind's record, when a volume is there and the record had
// lost it. (ErrNotAnAccount is no refusal: the root token's "owner" has no
// account and no volume — its home, homes/owner, is plain and is left
// exactly as it is.)
func (s *Store) StateOf(a Account) (State, error) {
	st, err := s.stateOf(a)
	return st.State, err
}

func (s *Store) stateOf(a Account) (stateFile, error) {
	if err := s.checkAccount(a); err != nil {
		return stateFile{}, err
	}
	if err := s.checkWorld(); err != nil {
		return stateFile{}, err
	}
	rec, recorded, recErr := s.recorded(a)
	st, err := readState(s.dir(a), a)
	if err != nil {
		return stateFile{}, err
	}
	if st.State != StatePlain {
		if st.State == StateMigrating && recorded {
			// xbind's record lists only homes that ARE encrypted: a state.json
			// that says "migrating" of one is a state rolled back (a file
			// restored by hand, an older copy) — never the plaintext kept
			// original handed out as the home, never a copy resumed over the
			// volume's later data (the review's F5)
			return stateFile{}, fmt.Errorf("%w: %s says the home is still being moved, and xbind's record says it has been encrypted since %s — the state was rolled back; nothing is opened, copied or removed until an admin restores it",
				ErrStateUnreadable, filepath.Join(s.dir(a), stateName), time.UnixMilli(rec.Since).UTC().Format("2006-01-02"))
		}
		if st.State == StateEncrypted && !recorded && recErr == nil {
			// the volume is there and the record is not (a data/ restored from
			// before it, a crash between the two writes): the record follows
			s.record(a, st)
		}
		return st, nil
	}
	// no directory of its own under homes/.enc
	switch {
	case recorded:
		return stateFile{}, fmt.Errorf("%w: xbind's record says %s's home is encrypted (since %s), and its volume is not at %s — is homes/ on a disk that is not mounted? It is not replaced by an empty home",
			ErrStateUnreadable, a.ID, time.UnixMilli(rec.Since).UTC().Format("2006-01-02"), s.dir(a))
	case recErr != nil:
		if _, marked := s.encState(); !marked {
			return stateFile{}, fmt.Errorf("%w: xbind's record of the homes it keeps encrypted cannot be read (%v), and %s is not there as xbind made it: nothing can tell whether %s's home is one of them",
				ErrStateUnreadable, recErr, s.encRoot(), a.ID)
		}
		// the disk answers: no volume for this account. The record is an
		// admin's to look at (Problems), never rewritten from nothing.
	}
	if det := s.detached(a.ID, a.Instance); len(det) > 0 {
		return stateFile{}, fmt.Errorf("%w: %w — %s holds %s for the id %q, which no deleted account explains, and the account's own instance is another now: as after users.json was restored from an older copy, or rewritten by an older xbind after a downgrade (which also drops the notes on deleted accounts). It is not given an empty home beside that one; an admin re-attaches it",
			ErrStateUnreadable, ErrHomeDetached, s.encRoot(), strings.Join(det, ", "), a.ID)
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
	if m := st.Migration; m != nil && m.Source != filepath.ToSlash(filepath.Join("homes", a.ID)) {
		return refuse("%s says its home was moved from %q, which is not %s's", filepath.Join(dir, stateName), m.Source, a.ID)
	}
	if st.State == StateEncrypted && st.Migration != nil && st.Migration.Digest == "" {
		// encrypted by a migration that has no verified digest: never
		// (the flip writes both at once)
		return refuse("%s says the home was moved into its volume, and names no verified digest of it", filepath.Join(dir, stateName))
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

// volumesOf lists the directories under homes/.enc that are named as a
// volume of id: "<id>.<32 hex>".
func (s *Store) volumesOf(id string) (instances []string) {
	ents, err := os.ReadDir(s.encRoot())
	if err != nil {
		return nil
	}
	for _, e := range ents {
		name := e.Name()
		if len(name) == len(id)+33 && name[:len(id)+1] == id+"." && instanceRe.MatchString(name[len(id)+1:]) {
			instances = append(instances, name[len(id)+1:])
		}
	}
	return instances
}

// Kept lists the volumes under homes/.enc that belong to OTHER instances
// of a's id: homes of accounts that were deleted and whose id is in use
// again, and — where no deleted account explains one — a home this
// account's record has lost (Detached). They are a's in nothing — not
// found by it, not decryptable with its key — and stay where they are
// until an admin decides (xbind never deletes a home). The names are the
// directories' own.
func (s *Store) Kept(a Account) []string {
	if s.checkAccount(a) != nil {
		return nil
	}
	var out []string
	for _, inst := range s.volumesOf(a.ID) {
		if inst != a.Instance {
			out = append(out, a.ID+"."+inst)
		}
	}
	return out
}

// detached lists the volumes of id that are not own's and that no deleted
// account explains (Options.Retired; unset: nothing is explained) — those
// under homes/.enc, and those xbind's record lists (record.go) whose
// directory is not there: a homes/ whose disk is not mounted hides the
// volume, never the record of it.
func (s *Store) detached(id, own string) []string {
	insts := s.volumesOf(id)
	s.recMu.Lock()
	rec, err := s.readRecord()
	s.recMu.Unlock()
	if err == nil {
		for _, e := range rec.Homes {
			if e.Account == id && instanceRe.MatchString(e.Instance) && !slices.Contains(insts, e.Instance) {
				insts = append(insts, e.Instance)
			}
		}
	}
	sort.Strings(insts)
	var out []string
	for _, inst := range insts {
		if inst == own {
			continue
		}
		if s.o.Retired != nil && s.o.Retired(id, inst) {
			continue // a deleted account's home, kept: not this account's, and no bar to it
		}
		out = append(out, id+"."+inst)
	}
	return out
}

// Detached lists the volumes under homes/.enc that are of this account id,
// are not the instance own's ("": the account has no instance yet), and
// that no deleted account explains: the homes of an account whose record
// has lost its instance. A caller that is about to give an account an
// instance asks this FIRST and gives none while it answers anything — a
// new instance would be a second, empty identity beside the real home.
func (s *Store) Detached(id, own string) []string {
	if !accountRe.MatchString(id) || id == "owner" {
		return nil
	}
	return s.detached(id, own)
}

// Volume is one directory under homes/.enc that is named as a home's.
type Volume struct {
	Name     string // the directory's own: "<id>.<instance>"
	ID       string
	Instance string
	State    State  // "" when its state cannot be read (Err says why)
	Since    int64  // Unix milliseconds
	Born     bool   // created encrypted: there is no plaintext original
	Retired  bool   // a deleted account's (Options.Retired): a kept home
	Err      string // why it cannot be judged, when it cannot
}

// Volumes lists every volume under homes/.enc, by name: what an admin is
// shown. One that is neither its account's own (the caller knows the
// accounts' instances) nor Retired is a detached home, for an admin to
// re-attach or to declare kept; nothing here decides that.
func (s *Store) Volumes() []Volume {
	ents, err := os.ReadDir(s.encRoot())
	if err != nil {
		return nil
	}
	var out []Volume
	for _, e := range ents {
		name := e.Name()
		dot := len(name) - 33
		if dot < 1 || name[dot] != '.' || !instanceRe.MatchString(name[dot+1:]) || !accountRe.MatchString(name[:dot]) {
			continue
		}
		v := Volume{Name: name, ID: name[:dot], Instance: name[dot+1:]}
		v.Retired = s.o.Retired != nil && s.o.Retired(v.ID, v.Instance)
		if st, err := readState(filepath.Join(s.encRoot(), name), Account{ID: v.ID, Instance: v.Instance}); err != nil {
			v.Err = err.Error()
		} else {
			v.State, v.Since, v.Born = st.State, st.Since, st.Born
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// same reports whether id names the directory now: device and inode, and
// the birth time where both have one.
func (id DirID) same(now DirID) bool {
	if id.Dev != now.Dev || id.Ino != now.Ino {
		return false
	}
	if (id.BirthSec != 0 || id.BirthNsec != 0) && (now.BirthSec != 0 || now.BirthNsec != 0) {
		return id.BirthSec == now.BirthSec && id.BirthNsec == now.BirthNsec
	}
	return true
}
