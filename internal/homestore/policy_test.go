package homestore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/vault"
)

// policyFixture is a Policy over a test Store, with a users store of its
// own: uids by id ("" = an account without one), the vault's state and the
// operator's switch as the test sets them.
type policyFixture struct {
	mu      sync.Mutex
	uids    map[string]string
	minted  []string
	sealed  bool
	off     bool
	refuse  func(id, uid string) error // the users store's guard
	s       *Store
	f       *fakes
	p       *Policy
	homes   string
	counter int
}

func newPolicy(t *testing.T, mod func(*Options)) *policyFixture {
	t.Helper()
	x := &policyFixture{uids: map[string]string{}}
	x.s, x.f = newTestStore(t, mod)
	x.homes = filepath.Join(x.s.o.Root, "homes")
	mustMkdir(t, x.homes)
	x.s.homes = x.s.homesNow()
	x.p = &Policy{
		Store: x.s,
		UID: func(id string) (string, bool) {
			x.mu.Lock()
			defer x.mu.Unlock()
			uid, ok := x.uids[id]
			return uid, ok
		},
		EnsureUID: func(id string) (string, error) {
			x.mu.Lock()
			defer x.mu.Unlock()
			if uid := x.uids[id]; uid != "" {
				return uid, nil
			}
			x.counter++
			uid := instanceOf(id, 100+x.counter)
			if x.refuse != nil {
				if err := x.refuse(id, uid); err != nil {
					return "", err
				}
			}
			x.uids[id] = uid
			x.minted = append(x.minted, id)
			return uid, nil
		},
		Sealed: func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.sealed },
		Off:    func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.off },
	}
	return x
}

// A new account's home is born encrypted, and opens as such from then on;
// Look makes nothing and opens nothing; an account that has a plaintext
// home keeps it, untouched; the root token's home is the plaintext one it
// always had.
func TestPolicyNewHomesAreBornEncrypted(t *testing.T) {
	x := newPolicy(t, nil)
	x.uids["alice"] = acct("alice").Instance
	x.uids["bob"] = ""   // an account with no uid yet: given one at its birth
	x.uids["carol"] = "" // one whose plaintext home is older than this
	mustWrite(t, filepath.Join(x.homes, "carol", ".bashrc"), "carol's own")
	mustWrite(t, filepath.Join(x.homes, "owner", ".bashrc"), "the token's own")
	before := tree(t, x.homes)

	for _, id := range []string{"alice", "bob"} {
		h, err := x.p.Look(id)
		if err != nil || !h.Encrypted || !h.New || h.Lease != nil {
			t.Fatalf("Look(%s) of an account with no home yet: %+v %v", id, h, err)
		}
	}
	for id, want := range map[string]string{"carol": WhyExisting, "owner": WhyNoAccount, "nobody": WhyNoAccount} {
		h, err := x.p.Look(id)
		if err != nil || h.Encrypted || h.Why != want || h.Says == "" {
			t.Fatalf("Look(%s): %+v %v, want plaintext for %q", id, h, err, want)
		}
		if h2, err := x.p.Open(id); err != nil || h2.Encrypted || h2.Lease != nil || h2.Why != want {
			t.Fatalf("Open(%s): %+v %v", id, h2, err)
		}
	}
	if after := tree(t, x.homes); after != before || len(x.f.inits) != 0 || len(x.minted) != 0 {
		t.Fatalf("Look, or an Open of a plaintext home, made something:\n%s\nwas:\n%s\nminted %v", after, before, x.minted)
	}

	for _, id := range []string{"alice", "bob"} {
		h, err := x.p.Open(id)
		if err != nil || !h.Encrypted || !h.Created || h.Lease == nil || h.Account.ID != id || h.Account.Instance != x.uids[id] {
			t.Fatalf("Open(%s), the first: %+v %v", id, h, err)
		}
		if _, err := os.Lstat(filepath.Join(x.homes, id)); err == nil {
			t.Fatalf("a plaintext homes/%s was made beside the volume", id)
		}
		if st, err := x.s.StateOf(h.Account); err != nil || st != StateEncrypted {
			t.Fatalf("%s's state: %q %v", id, st, err)
		}
		again, err := x.p.Open(id)
		if err != nil || !again.Encrypted || again.Created || again.Lease == nil {
			t.Fatalf("Open(%s), the second: %+v %v", id, again, err)
		}
		if x.s.Open(h.Account) != 2 {
			t.Fatalf("%s's leases: %d", id, x.s.Open(h.Account))
		}
		h.Lease.Release()
		again.Lease.Release()
	}
	if strings.Join(x.minted, ",") != "bob" {
		t.Fatalf("uids given: %v — only bob's, at his home's birth", x.minted)
	}
	if after := tree(t, x.homes); !strings.Contains(after, "carol/.bashrc") || !strings.Contains(after, "owner/.bashrc") || strings.Contains(after, "\nalice ") || strings.Contains(after, "\nbob ") {
		t.Fatalf("homes/ after the births:\n%s", after)
	}
}

// Where a new home cannot be born encrypted it is the plaintext home, as
// ever, with the reason — the switch, no vault passphrase, no sandboxes,
// a host that cannot mount one — and a home that IS encrypted is opened
// all the same (the switch), or refused with the reason (no sandboxes, an
// unavailable host): never opened another way.
func TestPolicyWhereNewHomesStayPlaintext(t *testing.T) {
	type c struct {
		name    string
		mod     func(*Options)
		setup   func(x *policyFixture)
		why     string
		encOpen bool   // an encrypted home still opens
		encSays string // or the refusal says
	}
	for _, tc := range []c{
		{name: "switched off", setup: func(x *policyFixture) { x.off = true }, why: WhyOff, encOpen: true},
		{name: "no vault passphrase", mod: func(o *Options) { o.NoVault = "this workspace has no vault (--insecure-vault)" }, why: WhyNoVault, encSays: "no vault"},
		{name: "no sandboxes", mod: func(o *Options) { o.Isolated = false }, why: WhyNoIsolation, encSays: "--isolate"},
		{name: "unavailable here", setup: func(x *policyFixture) {
			x.s.probe = probeState{ran: true, swept: true, fixed: true, why: errors.New("FUSE is refused in a user namespace")}
		}, why: WhyUnavailable, encSays: "FUSE is refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newPolicy(t, nil)
			// an encrypted home made while it could be
			x.uids["alice"] = acct("alice").Instance
			if err := x.s.Create(acct("alice")); err != nil {
				t.Fatal(err)
			}
			if tc.mod != nil {
				// (as at boot: the probe answers from how xbind was started)
				tc.mod(&x.s.o)
				x.s.probe = probeState{swept: true}
				_ = x.s.Probe()
			}
			if tc.setup != nil {
				tc.setup(x)
			}
			x.uids["bob"] = ""
			h, err := x.p.Open("bob")
			if err != nil || h.Encrypted || !h.New || h.Why != tc.why || h.Says == "" {
				t.Fatalf("a new home: %+v %v, want plaintext for %q", h, err, tc.why)
			}
			if tc.why == WhyUnavailable && !strings.Contains(h.Says, "FUSE is refused") {
				t.Errorf("the reason does not carry the probe's: %q", h.Says)
			}
			if len(x.minted) != 0 || len(x.f.inits) != 1 {
				t.Fatalf("a plaintext home was given a uid or a volume: %v %v", x.minted, x.f.inits)
			}
			if lk, err := x.p.Look("alice"); tc.encSays != "" && (err == nil || !strings.Contains(err.Error(), tc.encSays) || lk.Encrypted) {
				t.Fatalf("Look of an encrypted home %s: %+v %v — refused, saying %q", tc.name, lk, err, tc.encSays)
			}
			l, err := x.p.Open("alice")
			switch {
			case tc.encOpen:
				if err != nil || !l.Encrypted || l.Lease == nil {
					t.Fatalf("an encrypted home with the switch off: %+v %v", l, err)
				}
				l.Lease.Release()
			case err == nil || !strings.Contains(err.Error(), tc.encSays) || l.Lease != nil:
				t.Fatalf("an encrypted home %s: %+v %v — refused, saying %q", tc.name, l, err, tc.encSays)
			}
		})
	}
}

// A sealed vault refuses a session of a person whose home is encrypted,
// and of one whose home is to be born encrypted — never a plaintext home
// for them; a person with a plaintext home is not affected.
func TestPolicySealedVault(t *testing.T) {
	x := newPolicy(t, nil)
	x.uids["alice"] = acct("alice").Instance
	x.uids["bob"] = ""
	x.uids["carol"] = ""
	if err := x.s.Create(acct("alice")); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(x.homes, "carol", ".bashrc"), "carol's own")
	x.sealed = true
	x.s.o.Derive = func(string) ([]byte, error) { return nil, vault.ErrSealed }
	before := tree(t, x.homes)
	if _, err := x.p.Open("alice"); !IsSealed(err) || !strings.Contains(err.Error(), "the vault is sealed") {
		t.Fatalf("an encrypted home, sealed: %v", err)
	}
	for _, f := range []func(string) (Home, error){x.p.Look, x.p.Open} {
		if h, err := f("bob"); !IsSealed(err) || !strings.Contains(err.Error(), "to be created encrypted") || h.Encrypted || h.Why != "" {
			t.Fatalf("a home to be born encrypted, sealed: %+v %v", h, err)
		}
	}
	if h, err := x.p.Open("carol"); err != nil || h.Encrypted || h.Why != WhyExisting {
		t.Fatalf("a plaintext home, sealed: %+v %v", h, err)
	}
	if after := tree(t, x.homes); after != before || len(x.minted) != 0 {
		t.Fatalf("a sealed vault's refusals made something:\n%s\nminted %v", after, x.minted)
	}
}

// What cannot be judged is refused, with the reason: an account whose
// record lost its uid beside its volume (no uid given past it), a home
// that is migrating resolves to the plaintext home, and two first sessions
// at once make ONE volume and share it.
func TestPolicyRefusalsAndRaces(t *testing.T) {
	x := newPolicy(t, nil)
	was := acct("alice")
	if err := x.s.Create(was); err != nil {
		t.Fatal(err)
	}
	x.uids["alice"] = "" // the record lost it
	asked := 0
	x.refuse = func(id, uid string) error { asked++; return nil }
	for _, f := range []func(string) (Home, error){x.p.Look, x.p.Open} {
		if h, err := f("alice"); !errors.Is(err, ErrHomeDetached) || h.Encrypted || h.Why != "" {
			t.Fatalf("an account that lost its uid, its volume on disk: %+v %v", h, err)
		}
	}
	if asked != 0 || len(x.minted) != 0 {
		t.Fatal("a uid was asked for past a detached home")
	}
	// the same account with a uid that is not the volume's
	x.uids["alice"] = acct2("alice").Instance
	if _, err := x.p.Open("alice"); !errors.Is(err, ErrHomeDetached) {
		t.Fatalf("an account with another uid beside its volume: %v", err)
	}

	// migrating: the plaintext home is the one in use
	dave := acct("dave")
	x.uids["dave"] = dave.Instance
	mustWrite(t, filepath.Join(x.homes, "dave", ".bashrc"), "in use")
	mustWrite(t, filepath.Join(x.s.dir(dave), stateName), stateJSON(dave, StateMigrating))
	mustWrite(t, filepath.Join(x.s.dir(dave), volumeDir, volumeConf), "partial")
	if h, err := x.p.Open("dave"); err != nil || h.Encrypted || h.Why != WhyMigrating {
		t.Fatalf("a migrating home: %+v %v", h, err)
	}

	// two first sessions of one new account, at once
	x.uids["erin"] = ""
	var wg sync.WaitGroup
	got := make([]Home, 4)
	errs := make([]error, 4)
	for i := range got {
		wg.Add(1)
		go func(i int) { defer wg.Done(); got[i], errs[i] = x.p.Open("erin") }(i)
	}
	wg.Wait()
	created := 0
	for i := range got {
		if errs[i] != nil || !got[i].Encrypted || got[i].Lease == nil {
			t.Fatalf("open %d: %+v %v", i, got[i], errs[i])
		}
		if got[i].Created {
			created++
		}
	}
	if created != 1 || len(x.s.volumesOf("erin")) != 1 {
		t.Fatalf("%d creations, volumes %v — one home", created, x.s.volumesOf("erin"))
	}
	if n := x.s.Open(got[0].Account); n != 4 {
		t.Fatalf("leases on erin's one hold: %d", n)
	}
	for _, h := range got {
		h.Lease.Release()
	}
}

// Two first sessions of a new account, the second having read "no uid yet"
// just before the first gave the account one and made its volume (the race
// soak found it: 1 in 40). The second then finds a volume of the id under
// an instance its stale look did not have — which is NOT a lost home: the
// account has that uid now. It opens that home; it is never refused as
// "detached", and never makes a second one. Deterministic: the second's
// look is held at that point while the first runs to its end.
func TestPolicyTwoFirstOpensAtOnce(t *testing.T) {
	x := newPolicy(t, nil)
	x.uids["erin"] = ""
	inner := x.p.UID
	var first atomic.Bool
	first.Store(true)
	stale, goOn := make(chan struct{}), make(chan struct{})
	x.p.UID = func(id string) (string, bool) {
		if first.CompareAndSwap(true, false) {
			close(stale)
			<-goOn
			return "", true // what it read before the other open gave the account its uid
		}
		return inner(id)
	}
	var second Home
	var secondErr error
	done := make(chan struct{})
	go func() { second, secondErr = x.p.Open("erin"); close(done) }()
	<-stale
	firstH, err := x.p.Open("erin")
	if err != nil || !firstH.Created || firstH.Lease == nil {
		t.Fatalf("the first open: %+v %v", firstH, err)
	}
	close(goOn)
	<-done
	if secondErr != nil || !second.Encrypted || second.Created || second.Lease == nil || second.Account != firstH.Account {
		t.Fatalf("the second open, its look older than the first's birth: %+v %v", second, secondErr)
	}
	if v := x.s.volumesOf("erin"); len(v) != 1 {
		t.Fatalf("volumes of erin: %v", v)
	}
	firstH.Lease.Release()
	second.Lease.Release()
}

// A NEW account's plaintext home is born under the account id's lock, which
// a Create for the id takes too (the review's F4): held at the point where
// it has looked and is about to make the directory, a Create of the same
// account waits for it — and then refuses, the plaintext home being there —
// instead of making a volume beside it. And a volume that appeared before
// the birth looked refuses the birth. Deterministic: the birth is held
// until the Create is seen waiting on the lock.
func TestPolicyPlainBirthAndCreateAreOneAtATime(t *testing.T) {
	x := newPolicy(t, nil)
	bob := acct("bob")
	x.uids["bob"] = bob.Instance
	created := make(chan error, 1)
	x.s.birthPlain = func(id string) {
		go func() { created <- x.s.Create(bob) }()
		for {
			x.s.mu.Lock()
			l := x.s.locks[idLock(id)]
			waiting := l != nil && l.users >= 2
			x.s.mu.Unlock()
			select {
			case err := <-created: // (it did not wait: put it back for the check below)
				created <- err
				return
			default:
			}
			if waiting {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	if err := x.s.BirthPlain("bob", WhyOff, "switched off"); err != nil {
		t.Fatal(err)
	}
	if err := <-created; !errors.Is(err, ErrHomeExists) {
		t.Fatalf("a Create racing a plaintext birth: %v", err)
	}
	if v := x.s.volumesOf("bob"); len(v) != 0 {
		t.Fatalf("a volume beside the plaintext home: %v", v)
	}
	// the other order: a volume is there when the birth looks
	x.s.birthPlain = nil
	carol := acct("carol")
	x.uids["carol"] = carol.Instance
	if err := x.s.Create(carol); err != nil {
		t.Fatal(err)
	}
	if err := x.s.BirthPlain("carol", WhyOff, "switched off"); !errors.Is(err, ErrHomeExists) {
		t.Fatalf("a plaintext birth beside a volume: %v", err)
	}
	if _, err := os.Lstat(x.s.plainHome(carol)); err == nil {
		t.Fatal("a plaintext homes/carol was made beside her volume")
	}
}

// A home born plaintext says, for good, why it was (the review's note
// (b)): a home born while the host could not mount an encrypted one is
// not later called "made before homes were created encrypted".
func TestPolicyAPlainBirthKeepsItsReason(t *testing.T) {
	x := newPolicy(t, nil)
	x.uids["dave"] = ""
	x.s.probe = probeState{ran: true, swept: true, fixed: true, why: errors.New("FUSE is refused")}
	h, err := x.p.Open("dave")
	if err != nil || h.Encrypted || h.Why != WhyUnavailable || !h.New {
		t.Fatalf("a new home while the host cannot: %+v %v", h, err)
	}
	if err := x.p.BirthPlain("dave", h.Why, h.Says); err != nil {
		t.Fatal(err)
	}
	// (the reason is not written into the encrypted homes' record: that
	// file existing says "this workspace keeps encrypted homes", and an
	// absent homes/.enc would then refuse everybody)
	if _, err := os.Lstat(x.s.recordPath()); err == nil {
		t.Fatal("a plaintext birth wrote the encrypted homes' record")
	}
	x.uids["fred"] = ""
	if h, err := x.p.Open("fred"); err != nil || h.Encrypted {
		t.Fatalf("the next plaintext birth after one: %+v %v", h, err)
	}
	x.s.probe = probeState{ran: true, swept: true} // the host can, now
	h, err = x.p.Look("dave")
	if err != nil || h.Why != WhyUnavailable || !strings.Contains(h.Says, "created unencrypted on") || !strings.Contains(h.Says, "FUSE is refused") {
		t.Fatalf("the same home later: %+v %v", h, err)
	}
	// a home no birth here recorded is what it was before
	mustWrite(t, filepath.Join(x.homes, "erin", ".bashrc"), "erin's")
	x.uids["erin"] = ""
	if h, err := x.p.Look("erin"); err != nil || h.Why != WhyExisting {
		t.Fatalf("an older home: %+v %v", h, err)
	}
}

// A look and an open pinned to the account the session was authenticated
// as refuse — with nothing given or made — when the id's account is
// another one now: deleted and made again in between (the review's F5),
// before the look, or between the look and the uid's giving.
func TestPolicyPinnedToTheAccount(t *testing.T) {
	x := newPolicy(t, nil)
	created := map[string]int64{"alice": 100}
	x.p.Record = func(id string) (Pin, bool) {
		x.mu.Lock()
		defer x.mu.Unlock()
		c, ok := created[id]
		return Pin{UID: x.uids[id], Created: c}, ok
	}
	x.uids["alice"] = ""
	old := Pin{Created: 100}
	if h, err := x.p.LookAs("alice", old); err != nil || !h.Encrypted || !h.New {
		t.Fatalf("the look as her own account: %+v %v", h, err)
	}
	// deleted and made again between the look and the open
	x.mu.Lock()
	created["alice"] = 200
	x.mu.Unlock()
	if _, err := x.p.OpenAs("alice", old); !errors.Is(err, ErrAccountReplaced) {
		t.Fatalf("the old account's session opening the new one's home: %v", err)
	}
	if len(x.minted) != 0 || len(x.f.inits) != 0 {
		t.Fatalf("given or made for the new account by the old one's session: %v %v", x.minted, x.f.inits)
	}
	// replaced while the uid is being given: the uid is the new record's,
	// and nothing is made for it
	x.mu.Lock()
	created["alice"] = 100
	x.mu.Unlock()
	inner := x.p.EnsureUID
	x.p.EnsureUID = func(id string) (string, error) {
		uid, err := inner(id)
		x.mu.Lock()
		created["alice"] = 300
		x.mu.Unlock()
		return uid, err
	}
	if _, err := x.p.OpenAs("alice", old); !errors.Is(err, ErrAccountReplaced) || len(x.f.inits) != 0 {
		t.Fatalf("replaced while its uid was given: %v, %d volumes", err, len(x.f.inits))
	}
	// her own account, as authenticated: opened
	x.p.EnsureUID = inner
	now := Pin{UID: x.uids["alice"], Created: 300}
	h, err := x.p.OpenAs("alice", now)
	if err != nil || !h.Encrypted || h.Lease == nil {
		t.Fatalf("the account's own open: %+v %v", h, err)
	}
	h.Lease.Release()
	if _, err := x.p.OpenAs("alice", Pin{UID: strings.Repeat("e", 32), Created: 300}); !errors.Is(err, ErrAccountReplaced) {
		t.Fatalf("a pin of another uid: %v", err)
	}
}

// The dev key (--dev) is said wherever a home is called encrypted (the
// review's note (a)); and xbind's record says which homes have their
// skeleton, so an open knows without reading the home (F9).
func TestPolicyDevKeyAndSeeded(t *testing.T) {
	x := newPolicy(t, nil)
	x.p.DevKey = true
	x.uids["alice"] = acct("alice").Instance
	if h := x.p.NewHome(); !h.Encrypted || !h.DevKey {
		t.Fatalf("a new home under the dev key: %+v", h)
	}
	h, err := x.p.Open("alice")
	if err != nil || !h.DevKey || h.Seeded {
		t.Fatalf("born under the dev key: %+v %v", h, err)
	}
	h.Lease.Release()
	if err := x.p.MarkSeeded(h.Account); err != nil {
		t.Fatal(err)
	}
	h, err = x.p.Open("alice")
	if err != nil || !h.Seeded || !h.DevKey {
		t.Fatalf("marked seeded: %+v %v", h, err)
	}
	h.Lease.Release()
}
