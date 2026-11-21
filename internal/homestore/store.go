package homestore

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// Options are what a Store is made with.
type Options struct {
	// Root is the workspace root.
	Root string
	// Gocryptfs is the gocryptfs binary (resenc.Resolve; "" = none).
	Gocryptfs string
	// Derive is the vault's key derivation (Barrier.DeriveKey): it answers
	// vault.ErrSealed while the vault is sealed.
	Derive func(label string) ([]byte, error)
	// Isolated: sandboxes are on (--isolate). Without them a session is a
	// process of xbind's own on the host and there is no namespace to keep
	// a mount in.
	Isolated bool
	// NoVault, when not empty, is why this workspace has no vault to key
	// homes from (--insecure-vault, --no-auth: secrets are plaintext at
	// rest by the operator's choice).
	NoVault string
	// Leaf, when set, makes the cgroup leaf a person's hold is started in
	// and answers its directory, open, and what to call once that hold is
	// gone (CgroupLeaf). nil, or a nil directory: the hold runs in xbind's
	// own cgroup.
	Leaf func(account string) (dir *os.File, gone func(), err error)
	// Ended is called, once, when a person's hold ended BY ITSELF —
	// gocryptfs or the hold died — with the reason: that person's sessions
	// hold a home that answers nothing but errors and must be ended. The
	// sessions to end are the ones whose Lease is Done — an open made after
	// the death already has a new hold, and its session is not one of
	// them. The volume and its state are untouched. It is not called for
	// a hold this Store ended (the last lease, a seal).
	Ended func(account, why string)
	// EndSessions is called by Seal for each person whose home is open,
	// before their hold is closed: it ends that person's sessions, saying
	// why in each, and returns once they are gone (and how many it ended).
	EndSessions func(account, why string) int
}

// hold is a running stack (*sandbox.Hold).
type hold interface {
	MountOf(name string) (*os.File, error)
	Raw() (*os.File, error)
	Done() <-chan struct{}
	Close()
}

// Store is one workspace's encrypted homes. Safe for concurrent use.
type Store struct {
	o Options

	mu    sync.Mutex
	holds map[string]*held // account → its hold
	locks map[string]*accountLock
	// epoch counts seals (Seal, Close): an open that began before one does
	// not keep the hold it started meanwhile (resenc.Manager.epoch).
	epoch uint64
	// the availability probe's answer, once it has run (probing: one
	// probe at a time)
	probing     sync.Mutex
	probed      bool
	unavailable error

	// tests: stand in for sandbox.StartHoldWith and sandbox.InitVolume
	start      func(sandbox.HoldSpec, sandbox.HoldOptions) (hold, error)
	initVolume func(sandbox.HoldVolume, sandbox.HoldOptions) error
}

// held is one person's hold and who has it.
type held struct {
	account string
	h       hold
	gone    func() // its cgroup leaf's (Options.Leaf)
	refs    int
	// ours: this Store ended it (the last lease, a seal) — its end is no
	// death to report
	ours bool
	// dropped: it is no longer the account's hold (ended, or dead and
	// noticed): a lease still out releases nothing
	dropped bool
}

// accountLock is one account's lock and how many wait on or hold it.
type accountLock struct {
	mu    sync.Mutex
	users int
}

// New makes a Store. Nothing is read, made or mounted until it is used.
func New(o Options) *Store {
	return &Store{o: o, holds: map[string]*held{}, locks: map[string]*accountLock{}}
}

// lock takes account's lock: its opens, closes and creation, one at a
// time. The answer releases it.
func (s *Store) lock(account string) (unlock func()) {
	s.mu.Lock()
	l := s.locks[account]
	if l == nil {
		l = &accountLock{}
		s.locks[account] = l
	}
	l.users++
	s.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		s.mu.Lock()
		if l.users--; l.users == 0 {
			delete(s.locks, account)
		}
		s.mu.Unlock()
	}
}

// ErrNotEncrypted: the account's home is not kept in a volume (its state
// is plain, or migrating — the plaintext home is the one in use): there is
// nothing here to open, and the caller mounts the home as it always did.
var ErrNotEncrypted = errors.New("this home is not encrypted")

// ErrUnavailable: this xbind cannot mount an encrypted home here (Available
// says why). For a home that IS encrypted that is a refusal, never a way
// to its plaintext.
var ErrUnavailable = errors.New("encrypted homes cannot be used here")

// errSealedMeanwhile: the vault was sealed (or xbind is stopping) while an
// open was starting its hold; the hold was ended again.
var errSealedMeanwhile = errors.New("the vault was sealed while this home was being opened — it was closed again")

// lockWait is how long an open waits for a volume's lock: a hold that
// just ended — this xbind's, or the one of an xbind that was killed — is
// gone within moments, another xbind's that is serving the volume is not.
var lockWait = 3 * time.Second

// Lease is one use of an open home: a session's, or one of xbind's own
// confined runs. The home's hold lives until the last lease is released.
type Lease struct {
	s    *Store
	hd   *held
	once sync.Once
}

// Acquire opens account's encrypted home for one more user: it starts the
// home's hold when nothing has it open, and answers a lease on it. Every
// refusal says why, and none of them leads to the plaintext home:
//
//   - ErrNotEncrypted: the home is not kept in a volume — the caller's
//     old path applies;
//   - ErrStateUnreadable: homes/.enc/<id> cannot be relied on;
//   - ErrUnavailable: this xbind cannot mount it here;
//   - IsSealed(err): the vault is sealed;
//   - anything else: the hold did not start (a wrong key, a damaged
//     volume, another xbind serving it), as gocryptfs or the kernel said.
func (s *Store) Acquire(account string) (*Lease, error) {
	if err := checkAccount(account); err != nil {
		return nil, err
	}
	unlock := s.lock(account)
	defer unlock()

	s.mu.Lock()
	epoch, hd := s.epoch, s.holds[account]
	s.mu.Unlock()
	if hd != nil {
		select {
		case <-hd.h.Done(): // it died: its death is being reported; this open starts a new hold
			s.drop(hd, false)
			hd = nil
		default:
		}
	}
	if hd == nil {
		st, err := readState(s.dir(account), account)
		switch {
		case err != nil:
			return nil, err
		case st.State != StateEncrypted:
			return nil, fmt.Errorf("%w (its state is %s)", ErrNotEncrypted, st.State)
		}
		if err := s.Available(); err != nil {
			return nil, fmt.Errorf("%w: %v — this home is encrypted, and is not opened any other way", ErrUnavailable, err)
		}
		h, gone, err := s.startHold(account)
		if err != nil {
			return nil, err
		}
		hd = &held{account: account, h: h, gone: gone}
		s.mu.Lock()
		sealed := s.epoch != epoch
		if !sealed {
			s.holds[account] = hd
		}
		s.mu.Unlock()
		if sealed {
			s.end(hd) // (never registered, never watched)
			return nil, errSealedMeanwhile
		}
		go s.watch(hd)
	}
	s.mu.Lock()
	hd.refs++
	s.mu.Unlock()
	return &Lease{s: s, hd: hd}, nil
}

// startHold starts account's hold: the volume, and the overlay of the
// person's own home over it.
func (s *Store) startHold(account string) (h hold, gone func(), err error) {
	dir := s.dir(account)
	lock, err := lockVolume(filepath.Join(dir, lockName))
	if err != nil {
		return nil, nil, err
	}
	defer lock.Close() // the hold has its own once it runs
	pw, err := s.password(account)
	if err != nil {
		return nil, nil, err
	}
	key, err := keyPipe(pw)
	if err != nil {
		return nil, nil, err
	}
	defer key.Close()
	opts := sandbox.HoldOptions{HostUID: os.Getuid(), HostGID: os.Getgid(), Lock: lock}
	gone = func() {}
	if s.o.Leaf != nil {
		leaf, done, err := s.o.Leaf(account)
		if err != nil {
			return nil, nil, fmt.Errorf("the home's cgroup: %w", err)
		}
		if done != nil {
			gone = done
		}
		if leaf != nil {
			opts.Cgroup = leaf
			defer leaf.Close()
		}
	}
	spec := sandbox.HoldSpec{
		Volume:   &sandbox.HoldVolume{Cipher: filepath.Join(dir, volumeDir), Bin: s.o.Gocryptfs, Key: key},
		Overlays: []sandbox.HoldOverlay{{Name: OwnOverlay, Upper: volHome, Work: volWork, Mode: 0o700}},
	}
	start := s.start
	if start == nil {
		start = func(hs sandbox.HoldSpec, o sandbox.HoldOptions) (hold, error) {
			h, err := sandbox.StartHoldWith(hs, o)
			if err != nil {
				return nil, err // (a typed nil must not become a non-nil interface)
			}
			return h, nil
		}
	}
	h, err = start(spec, opts)
	if err != nil {
		gone()
		return nil, nil, fmt.Errorf("the encrypted home could not be mounted: %w", err)
	}
	return h, gone, nil
}

// lockVolume takes a volume's lock for a hold about to start: an fd of
// the lock file, flocked. The hold keeps it for as long as it lives
// (sandbox.HoldOptions.Lock), so two holds — two gocryptfs — never serve
// one cipher directory, whoever started them.
func lockVolume(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the home's lock: %w", err)
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("the home's lock: %w", err)
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errors.New("this home is already being served — by another xbind on this workspace, or by one that has not finished stopping")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// drop makes hd no longer its account's hold and ends it (the account's
// lock held). ours: this Store is ending a hold that runs — the last
// lease went, a seal; otherwise it is dead already and only forgotten.
// A second drop does nothing.
func (s *Store) drop(hd *held, ours bool) {
	s.mu.Lock()
	if hd.dropped {
		s.mu.Unlock()
		return
	}
	hd.dropped = true
	if ours {
		hd.ours = true // before it is ended: its watcher then reports no death
	}
	if s.holds[hd.account] == hd {
		delete(s.holds, hd.account)
	}
	s.mu.Unlock()
	s.end(hd)
}

// end ends hd's hold — pid 1 of its namespaces, gocryptfs with it — and
// waits until it is reaped: the key is out of memory when this returns.
// Then its cgroup leaf goes.
func (s *Store) end(hd *held) {
	hd.h.Close()
	if hd.gone != nil {
		hd.gone()
	}
}

// watch reports a hold that ended by itself.
func (s *Store) watch(hd *held) {
	<-hd.h.Done()
	s.mu.Lock()
	ours := hd.ours
	s.mu.Unlock()
	if ours {
		return
	}
	const why = "Your home stopped being served (its encrypted volume's server ended), so this session was ended. Nothing was lost that had been written; start it again."
	slog.Error("an encrypted home's hold ended by itself: its sessions are ended", "account", hd.account)
	if s.o.Ended != nil {
		s.o.Ended(hd.account, why)
	}
	// forget it, so the next open starts a new one (reaped under the lock)
	unlock := s.lock(hd.account)
	s.drop(hd, false)
	unlock()
}

// Mount is one detached clone of the person's own home — the overlay over
// the volume — for one sandbox (sandbox.Bind.Mount). The caller closes it
// once that sandbox has started.
func (l *Lease) Mount() (*os.File, error) { return l.hd.h.MountOf(OwnOverlay) }

// Raw is one detached clone of the volume itself, for one of xbind's own
// confined runs (confine.Mounted) — never for a session: root of a sandbox
// can use it, no other uid there can.
func (l *Lease) Raw() (*os.File, error) { return l.hd.h.Raw() }

// Done is closed once the home's hold is gone: every clone of it answers
// errors from then on.
func (l *Lease) Done() <-chan struct{} { return l.hd.h.Done() }

// Release gives the lease back, once the sandbox that used it is gone.
// The last one ends the hold — reaped before this returns, so the key is
// out of memory. Safe to call again.
func (l *Lease) Release() {
	l.once.Do(func() {
		s, hd := l.s, l.hd
		unlock := s.lock(hd.account)
		defer unlock()
		s.mu.Lock()
		hd.refs--
		last := hd.refs <= 0 && !hd.dropped
		s.mu.Unlock()
		if last {
			s.drop(hd, true)
		}
	})
}

// Open reports how many leases are out on account's home (0: not open).
func (s *Store) Open(account string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hd := s.holds[account]; hd != nil {
		return hd.refs
	}
	return 0
}

// Holding lists the accounts whose homes are open.
func (s *Store) Holding() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.holds))
	for a := range s.holds {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// Seal closes every open home — the vault was sealed, or xbind is
// stopping: each person's sessions are ended first, with why in each
// (Options.EndSessions), then their hold, whether or not a session is
// still there, so that no key outlives the seal. An open that is starting
// a hold meanwhile closes it again and fails. It answers the accounts it
// closed and how many sessions were ended.
func (s *Store) Seal(why string) (accounts []string, ended int) {
	s.mu.Lock()
	s.epoch++
	var open []*held
	for _, hd := range s.holds {
		open = append(open, hd)
	}
	s.mu.Unlock()
	sort.Slice(open, func(i, j int) bool { return open[i].account < open[j].account })
	for _, hd := range open {
		if s.o.EndSessions != nil {
			ended += s.o.EndSessions(hd.account, why)
		}
		unlock := s.lock(hd.account)
		s.drop(hd, true)
		unlock()
		accounts = append(accounts, hd.account)
	}
	return accounts, ended
}

// Close ends every hold (xbind is stopping). Sessions are not ended here:
// they end with xbind.
func (s *Store) Close() {
	s.mu.Lock()
	s.epoch++
	var open []*held
	for _, hd := range s.holds {
		open = append(open, hd)
	}
	s.mu.Unlock()
	for _, hd := range open {
		unlock := s.lock(hd.account)
		s.drop(hd, true)
		unlock()
	}
}
