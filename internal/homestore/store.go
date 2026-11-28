package homestore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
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
	Leaf func(a Account) (dir *os.File, gone func(), err error)
	// Ended is called, once, when a person's hold ended BY ITSELF —
	// gocryptfs or the hold died, or a request to it failed — with the
	// reason: that person's sessions hold a home that answers nothing but
	// errors and must be ended. The sessions to end are the ones whose
	// Lease is Done — an open made after the death already has a new
	// hold, and its session is not one of them. The volume and its state
	// are untouched. It is not called for a hold this Store ended (the
	// last lease, a seal).
	Ended func(a Account, why string)
	// EndSessions is called by Seal for each person whose home is open,
	// before their hold is ended: it ends that person's sessions, saying
	// why in each, and returns once they are gone (and how many it ended).
	EndSessions func(a Account, why string) int
	// ToolLeaf, when set, makes the cgroup leaf a migration's confined
	// runs are started in — a memory ceiling over tools that walk a tree
	// its person controls (ToolCgroupLeaf) — and answers its directory and
	// what to call once the run is over, which says whether the run met
	// its ceiling. nil, or a nil directory: the runs are in xbind's cgroup
	// (the walks keep to hometree's limits all the same).
	ToolLeaf func(name string) (dir *os.File, done func() (oom bool), err error)
	// Retired reports whether an account with this id AND this instance
	// was deleted (users.Store.WasRetired: the tombstones). It is what
	// tells a kept home of a deleted account — which does not stand in the
	// way of a later account under the same id — from the home of an
	// account whose record has LOST its instance, which is never passed
	// over for a new, empty one (ErrHomeDetached). Unset: no volume is
	// explained, and every volume of an id under another instance blocks.
	Retired func(id, instance string) bool
}

// hold is a running stack (*sandbox.Hold).
type hold interface {
	MountOf(name string) (*os.File, error)
	Raw() (*os.File, error)
	AddOverlay(o sandbox.HoldOverlay) error
	DropOverlay(name string) error
	Done() <-chan struct{}
	End() error
}

// Store is one workspace's encrypted homes. Safe for concurrent use.
type Store struct {
	o Options

	mu    sync.Mutex
	holds map[string]*held // volume name → its hold
	locks map[string]*volumeLock
	// epoch counts seals (Seal, Close). A hold belongs to the epoch it was
	// started in and is never leased in another: not one that was being
	// started when the seal came, and not one the seal has not got to yet.
	epoch uint64
	// sealing counts the seals under way (Seal, Close; they can overlap):
	// raised before the first session is ended, lowered when that seal's
	// last hold is. No home is opened or made while it is not zero — a
	// seal that finishes first does not open the door for one still at it.
	sealing int
	// closed: xbind is stopping (Close). Nothing is opened or made from
	// then on — a late request that reaches a store being closed does not
	// start a hold the shutdown would leave (the review's note (d))
	closed bool
	// starting counts everything that is deriving a key and starting a
	// process with it: an open that starts a hold, and a home's creation
	// (gocryptfs -init). A seal waits for them — each ends what it
	// started — so that none of them is running gocryptfs when the seal
	// says it is done.
	starting sync.WaitGroup
	// stuck: what could not be ended and may still hold a key, by volume
	// (stuck.go). Nothing is opened or made for such an account until it
	// is gone, and a seal that leaves any is not "sealed".
	stuck map[string]*stuckHold
	// clock is time.Now (a test's clock: the probe's wait)
	clock func() time.Time
	// homes is what homes/ resolved to when xbind started (checkHomes)
	homes homesID

	recMu sync.Mutex // xbind's record of encrypted homes (record.go), one writer

	// the availability probe (probe.go)
	probing   sync.Mutex // one probe at a time
	probe     probeState
	reprobing bool   // a look again is under way in the background (reprobe)
	reprobed  func() // tests: a background look again is done

	// tests: stand in for sandbox.StartHoldWith and sandbox.InitVolume
	start      func(sandbox.HoldSpec, sandbox.HoldOptions) (hold, error)
	initVolume func(sandbox.HoldVolume, sandbox.HoldOptions) error
	// tests: a seal is about to wait for the opens and creations under way
	// (sealWaits), and for a volume's lock (sealLocks)
	sealWaits func()
	sealLocks func(vol string)
	// tests: a plaintext home's birth is about to make the directory, its
	// checks done (BirthPlain)
	birthPlain func(id string)

	// the sessions on plaintext homes, by account id (plain.go): how many
	// hold one now, and how many ever took one (the flip's generation)
	plain    map[string]int
	plainGen map[string]uint64
	// migrations: the accounts whose migration runs now (migrate.go)
	migrations map[string]bool
	notesMu    sync.Mutex // the migrations' notes (notes.go), one writer

	// tests: a migration's named points (migrateHook), the flip's write
	// (writeStateHook), what its confined runs are given (toolEnv) and
	// what runs them (runTool: confine.Run)
	migrateHook    func(point string) error
	writeStateHook func(dir string, st stateFile) error
	syncHook       func(*os.File) error                  // the volume's syncfs (a fault's)
	statfsHook     func(string, *syscall.Statfs_t) error // the space rule's statfs (a full disk's)
	removeAll      func(context.Context, string) error   // a drop's removal (confine.RemoveAll)
	toolEnv        []string
	runTool        func(context.Context, confine.Cmd) (confine.Result, error)
}

// held is one person's hold and who has it.
type held struct {
	a     Account
	h     hold
	gone  func() // its cgroup leaf's (Options.Leaf)
	refs  int
	epoch uint64 // the epoch it was started in
	// ours: this Store ended it (the last lease, a seal) — its end is no
	// death to report
	ours bool
	// dropped: it is no longer the account's hold (ended, or dead and
	// noticed): a lease still out releases nothing
	dropped bool
	// migration: the hold of a volume being filled (migrate.go): the
	// volume and no overlay, leased by the migration alone — never by a
	// session's open, and its end is nobody's session's
	migration bool
	// endErr: why it could not be ended, when it could not
	endErr error
	// the person's homes on tiles in it (tiles.go), by id: the sessions'
	// leases on each, the overlays mounted in the hold now, and the ones
	// being forgotten (no mount of those until the removal is done)
	tiles      map[string]int
	tileUp     map[string]bool
	forgetting map[string]bool
}

// newHeld is a hold of a's, as the Store keeps it.
func newHeld(a Account, h hold, gone func(), epoch uint64) *held {
	return &held{a: a, h: h, gone: gone, epoch: epoch, tiles: map[string]int{}, tileUp: map[string]bool{}, forgetting: map[string]bool{}}
}

// volumeLock is one volume's lock and how many wait on or hold it.
type volumeLock struct {
	mu    sync.Mutex
	users int
}

// New makes a Store. Nothing is made or mounted until it is used; what
// homes/ resolves to is noted, as the directory every volume is in.
func New(o Options) *Store {
	s := &Store{o: o, holds: map[string]*held{}, locks: map[string]*volumeLock{}, stuck: map[string]*stuckHold{}, clock: time.Now,
		plain: map[string]int{}, plainGen: map[string]uint64{}, migrations: map[string]bool{}}
	s.homes = s.homesNow()
	return s
}

// lock takes a volume's lock: its opens, closes and creation, one at a
// time. The answer releases it.
func (s *Store) lock(vol string) (unlock func()) {
	s.mu.Lock()
	l := s.locks[vol]
	if l == nil {
		l = &volumeLock{}
		s.locks[vol] = l
	}
	l.users++
	s.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		s.mu.Lock()
		if l.users--; l.users == 0 {
			delete(s.locks, vol)
		}
		s.mu.Unlock()
	}
}

// ErrNotEncrypted: the account's home is not kept in a volume (its state
// is plain, or migrating — the plaintext home is the one in use): there is
// nothing here to open, and the caller mounts the home as it always did.
var ErrNotEncrypted = errors.New("this home is not encrypted")

// ErrStopping: xbind is stopping (Store.Close): no home is opened or made.
var ErrStopping = errors.New("xbind is stopping: no home is opened now — start the session again once it is back")

// refusalLocked is why nothing is opened or made now (s.mu held): xbind
// stopping, a seal under way, or one that came since epoch was read.
func (s *Store) refusalLocked(epoch uint64) error {
	switch {
	case s.closed:
		return ErrStopping
	case s.sealing > 0 || s.epoch != epoch:
		return errSealedMeanwhile
	}
	return nil
}

// ErrUnavailable: this xbind cannot mount an encrypted home here (Available
// says why). For a home that IS encrypted that is a refusal, never a way
// to its plaintext.
var ErrUnavailable = errors.New("encrypted homes cannot be used here")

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
	err  error
	// (s.mu) what the lease mounted — the person's own home, or one tile's
	// (tiles.go: one lease, one home) — and that it was given back
	own      bool
	tile     string
	released bool
}

// Acquire opens a's encrypted home for one more user: it starts the
// home's hold when nothing has it open, and answers a lease on it. Every
// refusal says why, and none of them leads to the plaintext home:
//
//   - ErrNotEncrypted: the home is not kept in a volume — the caller's
//     old path applies;
//   - ErrStateUnreadable: the home cannot be judged (its directory, xbind's
//     record of it, or homes/ itself);
//   - ErrUnavailable: this xbind cannot mount it here;
//   - IsSealed(err): the vault is sealed, or is being sealed;
//   - ErrHoldStuck: an earlier hold of this home could not be ended and
//     may still be running — nothing serves the volume again until it is
//     gone (looked at again at every open);
//   - anything else: the hold did not start (a wrong key, a damaged
//     volume, another xbind serving it), as gocryptfs or the kernel said.
func (s *Store) Acquire(a Account) (*Lease, error) {
	if err := s.checkAccount(a); err != nil {
		return nil, err
	}
	vol := a.volume()
	unlock := s.lock(vol)
	defer unlock()

	if err := s.checkStuck(a); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if err := s.refusalLocked(s.epoch); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	epoch, hd := s.epoch, s.holds[vol]
	s.mu.Unlock()
	if hd != nil && hd.migration {
		// a migration is filling the volume: the home is the plaintext one
		// until its flip, and this hold is the migration's alone
		return nil, fmt.Errorf("%w (its state is %s)", ErrNotEncrypted, StateMigrating)
	}
	if hd != nil && isDone(hd.h) {
		// it died: its death is being reported; this open starts a new hold
		s.drop(hd, false)
		hd = nil
	}
	if hd == nil {
		st, err := s.stateOf(a)
		switch {
		case err != nil:
			return nil, err
		case st.State != StateEncrypted:
			return nil, fmt.Errorf("%w (its state is %s)", ErrNotEncrypted, st.State)
		}
		if err := s.availableNow(); err != nil {
			return nil, fmt.Errorf("%w: %v — this home is encrypted, and is not opened any other way", ErrUnavailable, err)
		}
		// from here a hold — and a key — may come to be: a seal waits for it
		if err := s.join(epoch); err != nil {
			return nil, err
		}
		h, gone, err := s.startHold(a)
		if err != nil {
			s.starting.Done()
			return nil, err
		}
		hd = newHeld(a, h, gone, epoch)
		s.mu.Lock()
		refused := s.refusalLocked(epoch)
		if refused == nil {
			s.holds[vol] = hd
		}
		s.mu.Unlock()
		if refused != nil {
			// never registered, never watched: ended here, before the seal
			// is told it is done — and if it cannot be ended, the seal is
			// told THAT (end notes it; the seal reads the note after its wait)
			_ = s.end(hd)
			s.starting.Done()
			return nil, refused
		}
		s.starting.Done()
		go s.watch(hd)
	}
	// The lease, on a hold of THIS epoch only: one from before a seal —
	// which the seal has not got to yet, or is ending now — is never
	// handed out again.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.refusalLocked(hd.epoch); err != nil {
		return nil, err
	}
	if hd.dropped {
		return nil, errSealedMeanwhile
	}
	hd.refs++
	return &Lease{s: s, hd: hd}, nil
}

// join registers a start — something that is about to derive a key and
// run gocryptfs with it — unless xbind is stopping, a seal is under way or
// one has come since epoch was read (the refusal). The caller says
// starting.Done() once what it started is either registered as a hold or
// ended; a seal waits for that.
func (s *Store) join(epoch uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.refusalLocked(epoch); err != nil {
		return err
	}
	s.starting.Add(1)
	return nil
}

// startHold starts a's hold: the volume, and the overlay of the person's
// own home over it.
func (s *Store) startHold(a Account) (h hold, gone func(), err error) {
	return s.startVolumeHold(a, []sandbox.HoldOverlay{{Name: OwnOverlay, Upper: volHome, Work: volWork, Mode: 0o700}})
}

// startVolumeHold starts a hold of a's volume with these overlays (none:
// the volume alone, for a migration's copy).
func (s *Store) startVolumeHold(a Account, overlays []sandbox.HoldOverlay) (h hold, gone func(), err error) {
	dir := s.dir(a)
	lock, err := lockVolume(filepath.Join(dir, lockName))
	if err != nil {
		return nil, nil, err
	}
	defer lock.Close() // the hold has its own once it runs
	pw, err := s.password(a)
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
		leaf, done, err := s.o.Leaf(a)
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
		Overlays: overlays,
	}
	h, err = s.startStack(spec, opts)
	if err != nil {
		err = fmt.Errorf("the encrypted home could not be mounted: %w", err)
		var running *sandbox.HoldStillRunning
		if errors.As(err, &running) {
			// it did not start and could not be ended: it was given the key
			s.noteStuck(a, running.Done, fmt.Errorf("%s's home: %w — its key may still be in memory", a.ID, err))
		}
		gone()
		return nil, nil, err
	}
	return h, gone, nil
}

// startStack starts a stack's hold (sandbox.StartHoldWith).
func (s *Store) startStack(spec sandbox.HoldSpec, opts sandbox.HoldOptions) (hold, error) {
	if s.start != nil {
		return s.start(spec, opts)
	}
	h, err := sandbox.StartHoldWith(spec, opts)
	if err != nil {
		return nil, err // (a typed nil must not become a non-nil interface)
	}
	return h, nil
}

// lockVolume takes a volume's lock for a hold about to start: an fd of
// the lock file, flocked. The hold's init AND its gocryptfs each keep it
// for as long as they live (sandbox.HoldOptions.Lock), so two gocryptfs
// never serve one cipher directory, whoever started them — also not when
// a hold's init is gone and its gocryptfs, stuck, is not.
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
			return nil, errors.New("this home is still held — by another xbind on this workspace, or by what is left of a hold that has not gone (its gocryptfs keeps the volume's lock for as long as it lives)")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// drop makes hd no longer its account's hold and ends it. It runs under
// the volume's lock, always, and has noted a hold that would not end
// (end) before it returns: a seal that finds no hold to end waits for that
// lock instead (seal). ours: this Store is ending a hold that runs — the last
// lease went, a seal; otherwise it is dead already and only forgotten.
// It answers why the hold could not be ended, when it could not; a second
// drop does nothing more and answers the same.
func (s *Store) drop(hd *held, ours bool) error {
	s.mu.Lock()
	if hd.dropped {
		err := hd.endErr
		s.mu.Unlock()
		return err
	}
	hd.dropped = true
	if ours {
		hd.ours = true // before it is ended: its watcher then reports no death
	}
	if s.holds[hd.a.volume()] == hd {
		delete(s.holds, hd.a.volume())
	}
	s.mu.Unlock()
	err := s.end(hd)
	s.mu.Lock()
	hd.endErr = err
	s.mu.Unlock()
	return err
}

// end ends hd's hold — pid 1 of its namespaces, gocryptfs with it — and
// waits until it is reaped: the key is out of memory when this returns
// nil. An error says it may not be (sandbox.Hold.End). The hold is then no
// longer the account's, and is NOTED as stuck: no open and no creation
// for that account goes on until it is seen to be gone, and a seal is not
// done while it is there (stuck.go). Two things keep the volume from
// being served twice meanwhile: that note, and the volume's lock, which
// the hold's init and its gocryptfs each hold for as long as they live
// (sandbox: the stack's lock) — whichever of the two is left.
// Then its cgroup leaf goes (emptied with cgroup.kill first).
func (s *Store) end(hd *held) error {
	err := hd.h.End()
	if err != nil {
		err = fmt.Errorf("%s's home: %w — its key may still be in memory", hd.a.ID, err)
		slog.Error("homestore: a home's hold could not be ended", "account", hd.a.ID, "err", err)
		s.noteStuck(hd.a, hd.h.Done(), err)
	}
	if hd.gone != nil {
		hd.gone()
	}
	return err
}

func isDone(h hold) bool {
	select {
	case <-h.Done():
		return true
	default:
		return false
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
	if hd.migration {
		// a migration's hold: no session holds it, and the copy or digest
		// that used it fails by itself
		slog.Warn("homestore: a migration's volume hold ended by itself", "account", hd.a.ID)
		unlock := s.lock(hd.a.volume())
		_ = s.drop(hd, false)
		unlock()
		return
	}
	const why = "Your home stopped being served (its encrypted volume's server ended), so this session was ended. Nothing was lost that had been written; start it again."
	slog.Error("an encrypted home's hold ended by itself: its sessions are ended", "account", hd.a.ID)
	if s.o.Ended != nil {
		s.o.Ended(hd.a, why)
	}
	// forget it, so the next open starts a new one (reaped under the lock)
	unlock := s.lock(hd.a.volume())
	_ = s.drop(hd, false)
	unlock()
}

// Mount is one detached clone of the person's own home — the overlay over
// the volume — for one sandbox (sandbox.Bind.Mount). The caller closes it
// once that sandbox has started.
func (l *Lease) Mount() (*os.File, error) {
	l.s.mu.Lock()
	if l.tile != "" {
		l.s.mu.Unlock()
		return nil, errors.New("this lease is a tile's home's: the real home is another session's")
	}
	l.own = true
	l.s.mu.Unlock()
	return l.hd.h.MountOf(OwnOverlay)
}

// RawVolume is one detached clone of the volume ITSELF — everything the
// home's stack keeps, its copies of the home included. It is for xbind's
// own confined file tools and for nothing else: it takes a token that
// only internal/confine can make, so the one way to it is
// confine.MountedVolume, which attaches it in a confined run. A session
// is given Mount; there is no call that hands it this.
func (l *Lease) RawVolume(tok confine.RawToken) (*os.File, error) {
	if !tok.Valid() {
		return nil, errors.New("a home's raw volume is attached in a confined run (confine.MountedVolume) and nowhere else")
	}
	return l.hd.h.Raw()
}

// Done is closed once the home's hold is gone: every clone of it answers
// errors from then on. Whoever holds a lease for a session watches it —
// a seal or a death that no callback named this session for shows here.
func (l *Lease) Done() <-chan struct{} { return l.hd.h.Done() }

// Release gives the lease back, once the sandbox that used it is gone.
// The last one ends the hold — reaped before this returns nil, so the key
// is out of memory; an error says the hold could not be ended and the key
// may not be. Safe to call again (the same answer).
func (l *Lease) Release() error {
	l.once.Do(func() {
		s, hd := l.s, l.hd
		unlock := s.lock(hd.a.volume())
		defer unlock()
		s.mu.Lock()
		hd.refs--
		l.released = true
		last := hd.refs <= 0 && !hd.dropped
		tile := l.tile
		s.mu.Unlock()
		if tile != "" {
			s.releaseTile(l, last)
		}
		if last {
			l.err = s.drop(hd, true)
		}
	})
	return l.err
}

// Open reports how many leases are out on a's home (0: not open).
func (s *Store) Open(a Account) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hd := s.holds[a.volume()]; hd != nil {
		return hd.refs
	}
	return 0
}

// Holding lists the accounts whose homes are open.
func (s *Store) Holding() []Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Account, 0, len(s.holds))
	for _, hd := range s.holds {
		out = append(out, hd.a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].volume() < out[j].volume() })
	return out
}

// Seal closes every open home — the vault was sealed: call it once the
// vault's own key is gone, so that nothing can be derived again. From its
// first step no home is opened (an open is refused, IsSealed); then each
// person's sessions are ended, with why in each (Options.EndSessions),
// and their hold, whether or not a session is still there; an open that
// was starting a hold, or creating a home, ends what it started and is
// waited for. When it returns nil no gocryptfs of this Store is left and
// no home's key is in memory. It returns an ERROR whenever anything that
// could hold a key may still be alive — a hold this seal could not end,
// one an open racing it could not end, a creation's gocryptfs -init, and
// anything stuck from before (each looked at again: Stuck): "sealed" is
// then not yet true, and the caller says so. Those accounts' homes are
// not opened again until what is left of them is gone.
//
// It answers the accounts it closed and how many sessions were ended.
func (s *Store) Seal(why string) (accounts []Account, ended int, err error) {
	return s.seal(why, true)
}

// Close ends every hold (xbind is stopping) and refuses every open and
// creation from its first step on, for good — a late request does not
// start a hold the shutdown would leave. Sessions are not ended here: they
// end with xbind.
func (s *Store) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	_, _, err := s.seal("", false)
	return err
}

func (s *Store) seal(why string, sessions bool) (accounts []Account, ended int, err error) {
	s.mu.Lock()
	s.epoch++
	s.sealing++
	var open []*held
	for _, hd := range s.holds {
		open = append(open, hd)
	}
	// The volumes whose lock is held, or waited for, now. A LAST Release
	// takes its hold out of s.holds (drop) before it ends it — and ending
	// waits for the process, up to half a minute — so a seal that comes
	// meanwhile finds no hold to end, and nothing noted yet: the hold that
	// may still have the key is only behind that volume's lock. Every drop
	// runs under its volume's lock and notes a hold it could not end before
	// it lets go, so taking each of these locks once, after the wait below,
	// is waiting for every such end — and reading its note.
	busy := make([]string, 0, len(s.locks))
	for vol := range s.locks {
		busy = append(busy, vol)
	}
	s.mu.Unlock()
	sort.Strings(busy)
	defer func() {
		s.mu.Lock()
		s.sealing--
		s.mu.Unlock()
	}()
	sort.Slice(open, func(i, j int) bool { return open[i].a.volume() < open[j].a.volume() })
	// Every account at once (the review's F6: one after the other, each
	// waiting for its sessions and then up to twice 15 s for its hold, a
	// seal of a few people outlasted every client): each person's sessions
	// are ended, then their hold — the whole is bounded by the slowest one,
	// the sessions' wait plus one hold's end.
	var wg sync.WaitGroup
	var count sync.Mutex
	for _, hd := range open {
		accounts = append(accounts, hd.a)
		wg.Add(1)
		go func(hd *held) {
			defer wg.Done()
			if sessions && s.o.EndSessions != nil && !hd.migration {
				n := s.o.EndSessions(hd.a, why)
				count.Lock()
				ended += n
				count.Unlock()
			}
			unlock := s.lock(hd.a.volume())
			_ = s.drop(hd, true) // (a hold that will not end is noted: stuckErr below)
			unlock()
		}(hd)
	}
	wg.Wait()
	// an open that was starting a hold when the seal came ends it itself
	// (it sees the epoch), and a creation finishes its gocryptfs -init:
	// both are done before the seal says so
	if s.sealWaits != nil {
		s.sealWaits()
	}
	s.starting.Wait()
	// and a hold being ended under its volume's lock when the seal came —
	// a last Release's — is ended, or noted as one that would not end (all
	// at once, as above)
	for _, vol := range busy {
		wg.Add(1)
		go func(vol string) {
			defer wg.Done()
			if s.sealLocks != nil {
				s.sealLocks(vol)
			}
			s.lock(vol)()
		}(vol)
	}
	wg.Wait()
	return accounts, ended, s.stuckErr()
}
