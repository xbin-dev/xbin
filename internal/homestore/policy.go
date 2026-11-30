package homestore

// policy.go — where a person's home is, for a session (D254, release A:
// plans/homes/encrypted-homes.md §3.11 "What WP3 has to do with this").
//
// The terminal manager asks one question per session — Look before it
// makes anything, Open where the session's sandbox is built — and gets
// one of three answers:
//
//   - the PLAINTEXT home it always had, homes/<id> on the host, with why
//     it is not encrypted (Home.Why): the root token's (it has no account),
//     one a session of the person's is open on (it is replaced once none
//     is), or a home — new or not — that cannot be encrypted here: the
//     operator switched that off, the workspace has no vault passphrase,
//     it runs without sandboxes, or this host cannot mount one (the
//     availability probe). With the operator's switch off, a person whose
//     volume replaced a plaintext home that is still there, as it was,
//     gets that previous home again (reverted);
//   - the person's ENCRYPTED volume, with a lease on it (Open) — created
//     first when the account has no home yet and one can be born
//     encrypted, and in place of its plaintext home when it has one and no
//     session is open on it (Replace, D262: a NEW, empty home — nothing is
//     carried over; the plaintext one stays where it is, kept);
//   - a REFUSAL, with the reason: the vault is sealed for a home that is,
//     or is to be, encrypted; the home cannot be judged (ErrStateUnreadable,
//     ErrHomeDetached); an earlier hold that will not end (ErrHoldStuck);
//     an encrypted home on an xbind without sandboxes. Never the plaintext
//     home in its place, never a fresh volume beside one.
//
// Nothing here writes into a home, and the only thing it ever gives an
// account is the uid its record lacks, through the users store's one way
// to one (EnsureUID, which asks Detached first) — and only for the birth of
// an encrypted home.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/xbin-dev/xbin/internal/vault"
)

// Why a home is not encrypted (Home.Why).
const (
	// WhyNoAccount: the root token's home (homes/owner): it has no account,
	// so no key, and is left exactly as it is.
	WhyNoAccount = "no-account"
	// WhyInUse: a session of the person's is open on their plaintext home:
	// a session that starts now joins it, and the first one after they
	// have all ended starts the person's new, encrypted home (Replace).
	WhyInUse = "in-use"
	// WhyLink: homes/<id> is a link an operator made (a home on another
	// disk): it is the person's home as it always was, and never replaced
	// by an encrypted one, nor anyone's previous home. WhyNotDir: it is
	// neither a link nor a directory — the same, for what it is.
	WhyLink   = "link"
	WhyNotDir = "not-a-directory"
	// WhyOff: the operator switched encrypting homes off
	// (--homes-encrypt=off): no home is made encrypted, and a person whose
	// previous plaintext home is still there uses it again (Home.Reverted).
	WhyOff = "off"
	// WhyNoVault: the workspace has no vault passphrase (--insecure-vault,
	// --no-auth): there is nothing to key a home from.
	WhyNoVault = "no-vault"
	// WhyNoIsolation: the workspace runs without sandboxes: a session is a
	// process of xbind's own on the host, with no namespace to keep a
	// mount in.
	WhyNoIsolation = "no-isolation"
	// WhyUnavailable: this host cannot mount one (the availability probe:
	// gocryptfs, FUSE in a user namespace, the overlay).
	WhyUnavailable = "unavailable"
)

// SessionLease is a lease on an open encrypted home, as a session holds it
// (*Lease).
type SessionLease interface {
	// Mount is one clone of the home for one sandbox.
	Mount() (*os.File, error)
	// MountTile is one clone of the person's home on the tile id (D255's
	// id), kept in the volume (tiles.go) — for a session on a tile they
	// have not trusted. A lease mounts one home: its own, or one tile's.
	MountTile(id string) (*os.File, error)
	// Done is closed once the home's hold is gone.
	Done() <-chan struct{}
	// Release gives the lease back, once the sandbox is gone.
	Release() error
}

// Home is a person's home as a session gets it (Open) or would get it now
// (Look).
type Home struct {
	// Encrypted: the home is the person's volume — or, when New, is to be
	// born one.
	Encrypted bool
	// New: the account has no home yet. Open makes it: a volume when
	// Encrypted; otherwise the caller makes the plaintext directory, as it
	// always did.
	New bool
	// Why: for a plaintext home, why it is not encrypted (the Why…
	// constants); Says, the same in a sentence.
	Why, Says string
	// Account: whose volume (Encrypted).
	Account Account
	// Lease (Open, Encrypted): the session's lease. Created (Open): the
	// volume was made by this Open.
	Lease   SessionLease
	Created bool
	// Seeded (Encrypted): xbind's record says the home has its skeleton
	// dotfiles (Store.Seeded); an Open that holds the lease of one that has
	// not seeds it (the caller, by a confined run) and marks it.
	Seeded bool
	// DevKey (Encrypted, or to be born so): the vault is unlocked with the
	// built-in development passphrase (--dev): "encrypted" with a key
	// anybody can read in xbin's source — said so wherever it is shown.
	DevKey bool
	// Replaces (Encrypted and New): the new volume is made in place of the
	// person's plaintext homes/<id> (Replace), which stays, kept.
	// Previous (Encrypted): the volume replaced a plaintext home.
	// Reverted (plaintext): the operator's switch is off, and this is the
	// previous home the person's volume replaced — the volume is kept,
	// untouched, unmounted.
	Replaces, Previous, Reverted bool
	// PreviousSince (Previous, Reverted): when the volume replaced the
	// plaintext home (Unix milliseconds) — what a session from before
	// then ran on, and its coding agent's own records with it (a resume's
	// judge, internal/term's resumehome.go).
	PreviousSince int64
}

// revertedSays is what a reverted home says.
const revertedSays = "the operator switched off encrypting homes on this host (--homes-encrypt=off), so your earlier unencrypted home is in use again; your encrypted home is kept, untouched, until it is switched on again"

// off reports the operator's switch (--homes-encrypt=off).
func (p *Policy) off() bool { return p.Off != nil && p.Off() }

// reverted reports a home in a's volume that the operator's switch gives
// up for its previous plaintext home: off, and homes/<id> is still the
// very directory the volume replaced.
func (p *Policy) reverted(a Account, st stateFile) bool {
	return st.State == StateEncrypted && p.off() && p.Store.isPrevious(a, st)
}

// Pin is the account a session was authenticated as: its record's uid
// when it had one, and when the record was made. A pinned look or open
// (LookAs, OpenAs) refuses when the account under the id is no longer
// that one — deleted and made again between the authentication and the
// open (the review's F5): the old person's session never gives the new
// record a uid, never makes nor opens the new account's home. The zero
// Pin pins nothing.
type Pin struct {
	UID     string
	Created int64
}

// ErrAccountReplaced: the account a session was authenticated as is no
// longer the account with its id.
var ErrAccountReplaced = errors.New("the account this session was opened as is not the account with this id any more (it was deleted, and an account was made again under its id)")

// Policy answers where a person's home is (Look, Open).
type Policy struct {
	Store *Store
	// UID is the account's uid as the users store keeps it, never minted
	// ("" while it has none); exists: there is such an account.
	UID func(id string) (uid string, exists bool)
	// EnsureUID gives the account a uid (users.Store.EnsureUID — which asks
	// the guard boot wires to Detached first).
	EnsureUID func(id string) (string, error)
	// Sealed reports a vault that is sealed — or locked, not set up yet:
	// no key can be derived either way.
	Sealed func() bool
	// Off reports the operator's switch: new homes are not born encrypted
	// (--homes-encrypt=off). Homes that are encrypted stay so, and open.
	Off func() bool
	// Record, when set, answers the account's record as a Pin (its uid,
	// never minted; when it was made): what LookAs and OpenAs check their
	// pin against. Unset: a pin is not checked.
	Record func(id string) (Pin, bool)
	// DevKey: the vault is unlocked with the built-in development key
	// (--dev), which anybody can read in xbin's source (Home.DevKey).
	DevKey bool
}

// The sentences of the reasons.
func whySays(why string, avail error) string {
	switch why {
	case WhyNoAccount:
		return "the owner key has no account, so its home is never encrypted"
	case WhyInUse:
		return "a session of yours is open on it: your first session once they have all ended starts your new, encrypted home (nothing of this one is carried over; it is kept)"
	case WhyOff:
		return "the operator switched off encrypting homes on this host (--homes-encrypt=off)"
	case WhyLink:
		return "your home is a link an operator made (to another place, another disk): it is not replaced by an encrypted one — ask an admin"
	case WhyNotDir:
		return "your home (homes/<you>) is not a plain directory: it is not replaced by an encrypted one — ask an admin"
	case WhyNoVault:
		return "this workspace has no vault passphrase (--insecure-vault or --no-auth), so there is nothing to encrypt a home with"
	case WhyNoIsolation:
		return "this workspace runs without sandboxes (--isolate), and an encrypted home is only mounted inside one"
	case WhyUnavailable:
		if avail != nil {
			return "this host cannot mount an encrypted home: " + avail.Error()
		}
		return "this host cannot mount an encrypted home"
	}
	return ""
}

// plain is the plaintext home, with why.
func plain(why string, avail error, isNew bool) Home {
	return Home{Why: why, Says: whySays(why, avail), New: isNew}
}

// notBorn is why a NEW home would not be born encrypted now ("" — it
// would be), and the probe's answer when that is the reason.
func (p *Policy) notBorn() (string, error) {
	s := p.Store
	switch {
	case p.off():
		return WhyOff, nil
	case s.o.NoVault != "" || s.o.Derive == nil:
		return WhyNoVault, nil
	case !s.o.Isolated:
		return WhyNoIsolation, nil
	}
	if err := s.availableNow(); err != nil {
		return WhyUnavailable, err
	}
	return "", nil
}

// Look answers where id's home is now, for a launcher, a row, or a session
// about to be prepared — creating nothing, opening nothing, giving the
// account nothing. A refusal is the error.
func (p *Policy) Look(id string) (Home, error) { return p.decide(id, false, 0, Pin{}) }

// LookAs is Look for the account pin names (Pin): refused when the account
// with the id is no longer that one.
func (p *Policy) LookAs(id string, pin Pin) (Home, error) { return p.decide(id, false, 0, pin) }

// Open answers id's home for a session that starts now: for an encrypted
// one with a lease the session holds until its sandbox is gone (created
// first when the account has none yet), for a plaintext one the reason it
// is not encrypted — the caller makes and binds the directory as it always
// did. A refusal is the error, and nothing is then left open or made.
func (p *Policy) Open(id string) (Home, error) { return p.decide(id, true, 0, Pin{}) }

// OpenAs is Open for the account pin names (Pin): refused, with nothing
// given or made, when the account with the id is no longer that one —
// looked at before anything, and again after the uid is given.
func (p *Policy) OpenAs(id string, pin Pin) (Home, error) { return p.decide(id, true, 0, pin) }

// BirthPlain makes id's plaintext home under the account's lock
// (Store.BirthPlain).
func (p *Policy) BirthPlain(id, why, says string) error { return p.Store.BirthPlain(id, why, says) }

// MarkSeeded records that a's home has its skeleton (Store.MarkSeeded).
func (p *Policy) MarkSeeded(a Account) error { return p.Store.MarkSeeded(a) }

// pinned refuses when pin names another account than the id's now.
func (p *Policy) pinned(id string, pin Pin) error {
	if pin == (Pin{}) || p.Record == nil {
		return nil
	}
	cur, ok := p.Record(id)
	switch {
	case !ok:
		return fmt.Errorf("%w: account %s no longer exists", ErrAccountReplaced, id)
	case cur.Created != pin.Created, pin.UID != "" && cur.UID != pin.UID:
		return fmt.Errorf("%w: %s", ErrAccountReplaced, id)
	}
	return nil
}

func (p *Policy) decide(id string, open bool, again int, pin Pin) (Home, error) {
	s := p.Store
	if err := p.pinned(id, pin); err != nil {
		return Home{}, err
	}
	uid, exists := "", false
	if p.UID != nil {
		uid, exists = p.UID(id)
	}
	if !exists || id == "owner" || !accountRe.MatchString(id) {
		// the root token's "owner", or no account at all: its home is the
		// plaintext one it always had, untouched
		return plain(WhyNoAccount, nil, false), nil
	}
	a := Account{ID: id, Instance: uid}
	st := stateFile{State: StatePlain}
	if uid == "" {
		// An account with no uid: no volume can be keyed by one — unless
		// it is the account's own under the uid its record LOST, which is
		// refused with the reason (checkAccount's). Otherwise it is judged
		// as one with no volume, the world first (homes/ is the directory
		// it was; a record without its .enc)
		if len(s.Detached(id, "")) > 0 {
			// …unless the account was given its uid since this look began:
			// another session's start made its home just now (EnsureUID
			// comes before the volume, so a volume of an account the
			// record now has a uid for is never mistaken for a lost one).
			// As it is now, once
			if u, _ := p.UID(id); u != "" && again == 0 {
				return p.decide(id, open, again+1, pin)
			}
			_, err := s.StateOf(a)
			return Home{}, err
		}
		if err := s.checkWorld(); err != nil {
			return Home{}, err
		}
	} else {
		var err error
		if st, err = s.stateOf(a); err != nil {
			if errors.Is(err, ErrNotAnAccount) {
				return plain(WhyNoAccount, nil, false), nil
			}
			return Home{}, err
		}
	}
	if st.State == StateEncrypted {
		if p.reverted(a, st) {
			// the operator's switch is off: the previous home, as the person
			// left it; the volume is not opened
			return Home{Why: WhyOff, Says: revertedSays, Reverted: true, PreviousSince: st.Previous.Since}, nil
		}
		if !s.o.Isolated {
			return Home{}, fmt.Errorf("%w: this workspace runs without sandboxes (--isolate), and your home is encrypted: it is only mounted inside one, never on the host — restart xbind with --isolate", ErrUnavailable)
		}
		h := Home{Encrypted: true, Account: a, DevKey: p.DevKey, Seeded: s.Seeded(a), Previous: st.Previous != nil}
		if st.Previous != nil {
			h.PreviousSince = st.Previous.Since
		}
		if !open {
			// what an Open would meet, said before it (a launcher, a row):
			// a host that cannot mount it, a sealed vault
			if err := s.availableNow(); err != nil {
				return Home{}, fmt.Errorf("%w: %v — this home is encrypted, and is not opened any other way", ErrUnavailable, err)
			}
			if p.Sealed != nil && p.Sealed() {
				return Home{}, sealedError{err: vault.ErrSealed}
			}
			return h, nil
		}
		// (a first probe — none ran yet: the switch off at boot — runs here,
		// off the volume's lock, never under it in Acquire)
		if err := s.availableNow(); err != nil {
			return Home{}, fmt.Errorf("%w: %v — this home is encrypted, and is not opened any other way", ErrUnavailable, err)
		}
		l, err := s.Acquire(a)
		if err != nil {
			return Home{}, err
		}
		h.Lease = l
		return h, nil
	}
	// plain: the account's own directory on the host, or no home yet
	replace := false
	switch fi, err := os.Lstat(s.plainHome(a)); {
	case err == nil && !fi.IsDir():
		// a link an operator made — the person's home on another disk — or
		// anything else but a plain directory: the person's home as it
		// always was (the terminal layer does with it what it did), never
		// replaced, never anyone's previous home
		why := WhyNotDir
		if fi.Mode()&os.ModeSymlink != 0 {
			why = WhyLink
		}
		return plain(why, nil, false), nil
	case err == nil && s.keptBy(id, uid) != "":
		// the previous home of an EARLIER account of the id: nobody's now —
		// never given to this account, which gets a new encrypted home
		// beside it where one can be born, and is refused otherwise
		if why, _ := p.notBorn(); why != "" {
			return Home{}, s.keptRefusal(id, s.keptBy(id, uid))
		}
	case err == nil:
		why, avail := p.notBorn()
		if why == "" && s.PlainUses(id) > 0 {
			why = WhyInUse // (the session joins it: one home in use at a time)
		}
		if born, ok := s.bornPlain(id); ok && why != "" && why == born.Why {
			// born here, plaintext, for the reason that still holds, which
			// xbind wrote down then (BirthPlain): that reason, and when
			says := born.Says
			if says == "" {
				says = whySays(born.Why, nil)
			}
			return Home{Why: born.Why, Says: "it was created unencrypted on " + time.UnixMilli(born.Since).UTC().Format("2006-01-02") + ": " + says}, nil
		}
		if why != "" {
			return plain(why, avail, false), nil
		}
		replace = true // a new, encrypted home in its place (Replace); it is kept
	case !errors.Is(err, fs.ErrNotExist):
		return Home{}, fmt.Errorf("%w: %v", ErrStateUnreadable, err)
	default:
		// no home yet
		if why, avail := p.notBorn(); why != "" {
			return plain(why, avail, true), nil
		}
	}
	if p.Sealed != nil && p.Sealed() {
		return Home{}, sealedError{err: vault.ErrSealed, unborn: true, replacing: replace}
	}
	h := Home{Encrypted: true, New: true, Account: a, DevKey: p.DevKey, Replaces: replace, Previous: replace}
	if !open {
		return h, nil
	}
	if uid == "" {
		if p.EnsureUID == nil {
			return Home{}, fmt.Errorf("%w: account %s has no instance, and none can be given here", ErrStateUnreadable, id)
		}
		var err error
		if uid, err = p.EnsureUID(id); err != nil {
			return Home{}, fmt.Errorf("%w: your account's identity could not be recorded: %w", ErrStateUnreadable, err)
		}
		// the record the uid went to is still the session's account's —
		// replaced in between, the uid is the new record's and stays it,
		// and nothing is made for it here
		if err := p.pinned(id, pin); err != nil {
			return Home{}, err
		}
		a.Instance, h.Account = uid, Account{ID: id, Instance: uid}
	}
	create := s.Create
	if replace {
		create = s.Replace
	}
	if err := create(a); err != nil {
		if errors.Is(err, errPlainInUse) {
			// a session took the plaintext home since this look: it is the
			// home in use until they have all ended
			return plain(WhyInUse, nil, false), nil
		}
		if (errors.Is(err, ErrHomeExists) || errors.Is(err, errNotPlainDir)) && again == 0 {
			// made meanwhile — by another session's start, most likely: as
			// it is now, once
			return p.decide(id, open, again+1, pin)
		}
		return Home{}, err
	}
	l, err := s.Acquire(a)
	if err != nil {
		return Home{}, err
	}
	h.Lease, h.Created = l, true
	return h, nil
}

// TellReplaced reports, once per home, that id's person is to be told
// their home is new and replaced a plaintext one (Store.TellReplaced).
func (p *Policy) TellReplaced(id string) bool {
	a, ok, err := p.encryptedAccount(id, Pin{})
	return err == nil && ok && p.Store.TellReplaced(a)
}

// NewHome answers how a new account's home would be created now:
// encrypted, or plaintext with the reason (the switch, no vault
// passphrase, no sandboxes, this host). A sealed vault is no reason — it
// refuses the session instead — and is not asked.
func (p *Policy) NewHome() Home {
	if why, avail := p.notBorn(); why != "" {
		return plain(why, avail, true)
	}
	return Home{Encrypted: true, New: true, DevKey: p.DevKey}
}
