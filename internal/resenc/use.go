package resenc

// use.go: a volume is had, mounted, and let go (the package's comment says
// why). What must not be changed about it: the count comes before every look;
// nobody is told a view outside of mu; and whoever takes a view down looks at
// the count and shuts the way (closing) in one step under mu.

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"
)

// Volume names a volume and says how its view is to be mounted.
type Volume struct {
	Label    string // what its password is derived from (the broker's resKeys.FSLabel)
	ScopeKey string // its folder under data/resources-enc and .xbin/resenc (dirKeyOK)
	Name     string // the resource's name, one folder more
	// SingleTenant mounts it for a container store (-xbin-single-tenant,
	// hack/gocryptfs-patches/): owners, modes and special files are kept in
	// encrypted attributes and permissions aren't checked inside, which is
	// what podman's layers need (chowns to sub-uids, 0555 folders,
	// whiteouts), and safe because a view serves one scope's sandboxes. The
	// broker asks for it for the filesystem resources of scopes with
	// cap:containers. The disk is the same either way, but a view has one
	// mode at a time: see Use.
	SingleTenant bool
	// AsMounted takes a view that is up in whichever mode it is: for a
	// backup, a download, a copy through the view.
	AsMounted bool

	readOnly bool // view.go
}

// volume is what a Manager knows of one.
type volume struct {
	scopeKey, name string
	key            string        // <scopeKey>/<name>: its place in both trees
	cipher, dir    string        // absolute
	work           chan struct{} // full while somebody mounts or unmounts it (take, let)

	// under Manager.mu:
	holds    map[*Held]bool // everybody who asked for it and hasn't let go
	view     *view          // nil: it isn't mounted
	closing  bool           // its view is being taken down: nobody is told it any more
	left     []*leftover    // changed by who has work
	used     time.Time      // when it was mounted, or last let go
	failed   error          // why its last mount failed, until one works
	failedAt time.Time
	saidAt   time.Time // when the log was told of it last
}

// view is one mount of a volume.
type view struct {
	server Server
	single bool
	kind   int    // cheap or dear
	epoch  uint64 // Manager.epoch at its mount
	busy   bool   // it was said that it can't be unmounted (idle.go)
}

// leftover is a gocryptfs whose view was unmounted and that hasn't ended.
type leftover struct {
	server Server
	said   bool // that somebody uses it, or nobody is to be blamed
	slow   bool // it was said that it takes long to end
}

func (vol *volume) mount() Mount {
	return Mount{ScopeKey: vol.scopeKey, Name: vol.name, SingleTenant: vol.view.single}
}

// volumeOf is the record of a volume, made at its first mention (mu held).
func (m *Manager) volumeOf(scopeKey, name string) *volume {
	key := scopeKey + "/" + name
	vol := m.volumes[key]
	if vol == nil {
		vol = newVolume(scopeKey, name, key, absPath(m.CipherDir(scopeKey, name)), absPath(m.MountDir(scopeKey, name)))
		m.volumes[key] = vol
	}
	return vol
}

func newVolume(scopeKey, name, key, cipher, dir string) *volume {
	return &volume{scopeKey: scopeKey, name: name, key: key, cipher: cipher, dir: dir, work: make(chan struct{}, 1), holds: map[*Held]bool{}}
}

// take takes vol's work, waiting for d at most (0: not at all); let gives it
// back.
func (vol *volume) take(d time.Duration) error {
	select {
	case vol.work <- struct{}{}:
		return nil
	default:
	}
	late := time.NewTimer(d)
	defer late.Stop()
	select {
	case vol.work <- struct{}{}:
		return nil
	case <-late.C:
		return fmt.Errorf("%s: a mount or an unmount of it is under way and hasn't ended", vol.key)
	}
}

func (vol *volume) let() { <-vol.work }

// users are those of its holds that were told a view, not those who still
// wait for one. Whoever was told one that a seal took counts as well until he
// lets go: he goes by its path, where the next view is by now.
func (vol *volume) users() map[*Held]bool {
	out := map[*Held]bool{}
	for h := range vol.holds {
		if h.view != nil {
			out[h] = true
		}
	}
	return out
}

// names says who holds are, each once, sorted.
func names(holds map[*Held]bool) []string {
	var out []string
	for h := range holds {
		out = append(out, h.who)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Held is one user's hold of a mounted volume.
type Held struct {
	Dir string // the view's folder

	m     *Manager
	vol   *volume
	who   string
	epoch uint64 // Manager.epoch when it was asked for: a seal since then ends its wait
	view  *view  // the one it was told; nil while it waits
}

var (
	// ErrClosed: xbind is stopping (Close was called).
	ErrClosed = errors.New("xbind is stopping: no resource volume is mounted now")
	// ErrNoGocryptfs: there is no gocryptfs to mount volumes with.
	ErrNoGocryptfs = errors.New("gocryptfs not available")
	// ErrMeanwhile: a seal or the stop of xbind came while the volume was
	// being mounted, or took it since.
	ErrMeanwhile = errors.New("the resource views were unmounted meanwhile (the vault was sealed or xbind is stopping)")
	// ErrAct: an act has the volume for itself (Exclude).
	ErrAct = errors.New("a data operation is under way")
	// ErrInUse and ErrOtherMode are InUseError's two kinds, for errors.Is.
	ErrInUse     = errors.New("in use")
	ErrOtherMode = errors.New("in use, mounted in the other mode")
)

// InUseError is why somebody can't have volumes: others have them and didn't
// let go in time.
type InUseError struct {
	Volumes []string // their keys, <scopeKey>/<name>, sorted
	By      []string // who has them, as Use was told, each once, sorted
	// OtherMode: the view is up in the other mode (Volume.SingleTenant).
	// Otherwise it is an act that wanted them (Exclude).
	OtherMode bool
}

func (e *InUseError) Error() string {
	s := strings.Join(e.Volumes, ", ") + " in use by " + strings.Join(e.By, ", ")
	if e.OtherMode {
		s += ", mounted in the other mode (cap:containers was granted or revoked since)"
	}
	return s
}

func (e *InUseError) Is(target error) bool {
	return target == ErrOtherMode && e.OtherMode || target == ErrInUse && !e.OtherMode
}

// How long things may take. Variables, so that tests can shorten them.
var (
	// failureStands is how long a mount that failed answers for the next
	// ones: a page with twenty requests for a volume that can't be mounted
	// starts one gocryptfs, not twenty.
	failureStands = 5 * time.Second
	// failureSaid is how long the log isn't told again of one that fails in the
	// same way: a page can ask for its tile every second, for days.
	failureSaid = 10 * time.Minute
	// workWait is how long one waits for somebody else's mount or unmount of
	// the same volume: a mount is ended after mountLimit, and may have had to
	// end an earlier gocryptfs first. (One that puts right what a power cut left
	// may take longer, mendLimit: who waits for it is refused, and asks again.)
	workWait = mountLimit + 30*time.Second
	// exitGrace is how long a gocryptfs may take to end once its view is
	// unmounted. It takes a millisecond or two; longer where it has to
	// finish writing on a slow disk.
	exitGrace = 5 * time.Second
	// busyGrace is how long an unmount that somebody waits for is tried
	// again while the view is refused. Whoever only looks at it holds it
	// too: a free-space check of every mount on the machine (df, a monitor)
	// does, for a moment.
	busyGrace = 3 * time.Second
)

// forever, for await.
const forever = -1

// Use has v mounted for who, until the answer is let go (Held.Release). An
// error leaves nothing behind.
//
// who is a word for people, for whoever has to wait for him or is refused:
// "apps/x", "apps/x of ada", "sandbox s1", "a backup", "a download".
//
// A view has one mode at a time. Where it is up in the other one, the change
// waits until nobody has the view, for wait at most, and answers an
// InUseError with their names then (ErrOtherMode). Those who are only waiting
// for the volume don't count: two versions that start at once after a change
// would refuse each other.
//
// admit (nil: nothing) is asked once, after the volume was counted as who's
// and before it is mounted, with no lock held; its error is the answer. It is
// where the broker looks whether the vault is open, the tile still there, an
// act under way. What it looks at has to be set before its owner calls
// Exclude; then one of the two always sees the other.
//
// A mount that gocryptfs or fusermount refused stands for five seconds: who
// comes in that time gets the same error and nothing is tried.
func (m *Manager) Use(v Volume, who string, wait time.Duration, admit func() error) (*Held, error) {
	// The last line behind the registry's rule for resource names (D118):
	// the two become folders under data/resources-enc and .xbin/resenc.
	if !dirKeyOK(v.ScopeKey) || !plainSegment(v.Name) {
		return nil, fmt.Errorf("resource %q/%q: not a plain path segment — refused", v.ScopeKey, v.Name)
	}
	m.mu.Lock()
	h := m.count(m.volumeOf(v.ScopeKey, v.Name), who)
	m.mu.Unlock()
	h.Dir = m.MountDir(v.ScopeKey, v.Name)
	if err := m.enter(h, v, wait, admit); err != nil {
		return nil, err
	}
	return h, nil
}

// count counts vol as who's (mu held). It comes before every look at whether he
// may have it.
func (m *Manager) count(vol *volume, who string) *Held {
	h := &Held{Dir: vol.dir, m: m, vol: vol, who: who, epoch: m.epoch}
	vol.holds[h] = true
	return h
}

// enter has h's volume mounted as v wants it, or lets h go.
func (m *Manager) enter(h *Held, v Volume, wait time.Duration, admit func() error) error {
	m.mu.Lock()
	err := m.refusal(h)
	m.mu.Unlock()
	if err == nil && admit != nil {
		err = admit()
	}
	if err == nil {
		m.step("use: counted")
		err = m.open(h, v, wait)
	}
	if err != nil {
		h.Release()
	}
	return err
}

// refusal is why h doesn't get its volume now (mu held). It is asked again
// after every wait, and ends each.
func (m *Manager) refusal(h *Held) error {
	switch {
	case m.closed:
		return ErrClosed
	case !m.available:
		return ErrNoGocryptfs
	case h.epoch != m.epoch:
		return ErrMeanwhile
	case h.vol.failed != nil && m.now().Sub(h.vol.failedAt) < failureStands:
		return h.vol.failed
	}
	for folder, act := range m.acts {
		if covers(folder, h.vol.key) {
			return fmt.Errorf("%w: %s", ErrAct, act)
		}
	}
	return nil
}

// tell tells h the view that is up, if it suits v, and says whether it did
// (mu held). It costs one look at the gocryptfs: one that died leaves its
// mount behind, which looks like a view and answers nobody.
func (m *Manager) tell(h *Held, v Volume) bool {
	w := h.vol.view
	if w == nil || h.vol.closing || w.epoch != m.epoch || w.single != v.SingleTenant && !v.AsMounted || !w.server.Alive() {
		return false
	}
	h.view = w
	return true
}

// open has h's volume mounted as v wants it and tells h the view.
func (m *Manager) open(h *Held, v Volume, wait time.Duration) (err error) {
	vol := h.vol
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.refusal(h); err != nil {
		return err
	}
	if m.tell(h, v) {
		return nil // what nearly everybody finds
	}
	if m.out(func() { err = vol.take(workWait) }); err != nil {
		return err
	}
	defer vol.let()
	if err := m.refusal(h); err != nil {
		return err
	}
	if m.tell(h, v) {
		return nil // somebody else had it mounted meanwhile
	}
	if vol.view != nil {
		if err := m.vacate(h, wait); err != nil {
			return err
		}
	}
	if err := m.mount(h, v); err != nil {
		return err
	}
	if err := m.refusal(h); err != nil { // an act that came meanwhile goes first
		return err
	}
	if !m.tell(h, v) {
		return fmt.Errorf("%s: its gocryptfs ended right after the mount", vol.key)
	}
	return nil
}

// vacate takes down a view of h's volume that doesn't suit h (work and mu
// held): it is up in the other mode, and those who have it go first; or
// nobody can use it any more, because its gocryptfs died or a seal ended it
// and hasn't come by yet.
func (m *Manager) vacate(h *Held, wait time.Duration) error {
	vol := h.vol
	good := vol.view.epoch == m.epoch && vol.view.server.Alive()
	if good {
		vol.closing = true // nobody new comes to it
		m.await(max(0, wait), func() bool { return len(vol.users()) == 0 || m.refusal(h) != nil })
		err := m.refusal(h)
		if users := names(vol.users()); err == nil && len(users) > 0 {
			err = &InUseError{Volumes: []string{vol.key}, By: users, OtherMode: true}
		}
		if err != nil {
			vol.closing = false
			return err
		}
	}
	var err error
	m.out(func() {
		m.step("use: the other view goes")
		if good {
			err = m.unmount(vol, busyGrace, false)
		} else {
			err = m.unmount(vol, 0, true)
		}
	})
	return err
}

// mount mounts h's volume in its turn (work and mu held; mu is free while it
// waits and works).
func (m *Manager) mount(h *Held, v Volume) error {
	vol, kind := h.vol, cheap
	var pw string
	var err error
	if m.out(func() { pw, err = m.password(v.Label) }); err != nil {
		return err // a sealed vault says no before anybody waits
	}
	if m.out(func() { err, kind = m.alone(vol), kindOf(vol.cipher) }); err != nil {
		return m.cantMount(h, v, err)
	}
	m.await(forever, func() bool { return m.mounting[kind] < m.places[kind] || m.refusal(h) != nil })
	if err := m.refusal(h); err != nil {
		return err
	}
	m.mounting[kind]++
	defer func() { m.mounting[kind]--; m.turn.Broadcast() }()
	var server Server
	m.out(func() {
		m.step("use: before the mount")
		w := View{ScopeKey: vol.scopeKey, Name: vol.name, Alone: vol.key == vol.dir, Cipher: vol.cipher, Dir: vol.dir, Password: pw, SingleTenant: v.SingleTenant, ReadOnly: v.readOnly}
		if server, err = m.kernel.Mount(w); errors.Is(mountLimitErr(err), ErrMountLimit) {
			m.closeWhere(roomAtLimit, nil)
			server, err = m.kernel.Mount(w) // (also if it closed none: who mounts beside may have)
		}
		m.step("use: mounted, nobody told")
	})
	if err != nil {
		if server != nil {
			vol.left = append(vol.left, &leftover{server: server, said: true})
		}
		return m.cantMount(h, v, err)
	}
	vol.view, vol.used, vol.failed = &view{server: server, single: v.SingleTenant, kind: kind, epoch: h.epoch}, m.now(), nil
	m.up++
	if h.epoch != m.epoch { // a seal came: it waits for us, and nobody was told
		m.out(func() { err = m.end(vol) })
		return errors.Join(ErrMeanwhile, err)
	}
	return nil
}

// cantMount answers why h's volume couldn't be mounted, and has that stand for
// a while (mu held).
func (m *Manager) cantMount(h *Held, v Volume, err error) error {
	err = fmt.Errorf("gocryptfs mount %s: %w", v.Label, mountLimitErr(err))
	was, now := h.vol.failed, m.now()
	h.vol.failed, h.vol.failedAt = err, now
	if was == nil || was.Error() != err.Error() || now.Sub(h.vol.saidAt) >= failureSaid {
		h.vol.saidAt = now
		slog.Error("resource encryption: mount failed", "res", v.Label, "err", err)
	}
	return err
}

// unmount takes vol's view off its folder (work held, mu free). While
// something in xbind's own namespace has the view open it is refused: then it
// is tried again for grace, and by force it goes all the same. Its gocryptfs
// is left to end (settle).
func (m *Manager) unmount(vol *volume, grace time.Duration, force bool) error {
	m.mu.Lock()
	vol.closing = true
	m.mu.Unlock()
	err := m.unmountDir(vol.dir, grace)
	if err != nil && force {
		err = m.kernel.Unmount(vol.dir, true)
	}
	m.step("unmounted, its gocryptfs may still run")
	m.mu.Lock()
	defer m.mu.Unlock()
	vol.closing = false
	if err != nil {
		return err
	}
	if vol.view != nil {
		vol.left = append(vol.left, &leftover{server: vol.view.server, said: force}) // (by force: from people who had it)
		vol.view = nil
		m.up--
	}
	m.turn.Broadcast()
	return nil
}

// unmountDir unmounts the view at dir, trying again for grace while it is
// refused. Its error is the last refusal, and the view is still up then.
func (m *Manager) unmountDir(dir string, grace time.Duration) error {
	end := time.Now().Add(grace)
	for pause := 5 * time.Millisecond; ; pause = min(2*pause, 100*time.Millisecond) {
		err := m.kernel.Unmount(dir, false)
		if err == nil {
			return nil
		}
		m.step("the unmount was refused")
		if time.Now().Add(pause).After(end) {
			return err
		}
		time.Sleep(pause)
	}
}

// settle waits until every gocryptfs that is left of vol's earlier views has
// ended, within at most, and answers those that haven't (work held, mu free).
func (m *Manager) settle(vol *volume, within time.Duration) (still []*leftover) {
	m.mu.Lock()
	left := vol.left
	m.mu.Unlock()
	for end, i := time.Now().Add(within), 0; i < len(left); i++ {
		if l := left[i]; l.server.Wait(max(0, time.Until(end))) {
			l.server.Forget()
		} else {
			still = append(still, l)
		}
	}
	m.mu.Lock()
	vol.left = still
	m.mu.Unlock()
	return still
}

// alone makes sure that no gocryptfs serves vol's ciphertext (work held, mu
// free): the next mount would be the second one, and two destroy it. One that
// doesn't end by itself is ended, under whoever still uses it.
func (m *Manager) alone(vol *volume) error {
	if err := m.afterSweep(); err != nil { // an earlier xbind's is one, too, or takes this mount for one
		return err
	}
	still := m.settle(vol, exitGrace)
	if len(still) == 0 {
		return nil
	}
	m.uncounted(vol, still)
	for _, l := range still {
		if err := l.server.End(); err != nil {
			return fmt.Errorf("%w, and a second one is not started on the same ciphertext", err)
		}
	}
	m.settle(vol, 0)
	return nil
}

// uncounted says what the matter is with vol, whose view nobody has and which
// these gocryptfs serve still, and says it in the log, once for each. Either
// somebody uses it who didn't say so, and then he is named and counts (Lost);
// or it only takes its time to end.
func (m *Manager) uncounted(vol *volume, still []*leftover) (why string) {
	why = "the gocryptfs of " + vol.key + " hasn't ended yet"
	for _, l := range still {
		by := strings.Join(l.server.Users(), ", ")
		if by != "" {
			why = vol.key + " is still in use by " + by
		}
		switch {
		case l.said, l.slow && by == "":
		case by == "":
			l.slow = true
			slog.Warn("resource encryption: the gocryptfs of a volume that was unmounted takes long to end, as on a slow disk or a very busy machine", "volume", vol.key)
		default:
			l.said = true
			m.mu.Lock()
			m.lost++
			m.mu.Unlock()
			slog.Error("resource encryption: a volume that was unmounted is still in use by somebody xbind doesn't count; its next mount ends that", "volume", vol.key, "by", by)
		}
	}
	return why
}

// out runs f with mu free, for who holds it: f takes its time, or calls out.
func (m *Manager) out(f func()) {
	m.mu.Unlock()
	defer m.mu.Lock()
	f()
}

// await waits until ok says yes, d at most (mu held; ok is asked under it).
// It is woken by every change of a count or a flag.
func (m *Manager) await(d time.Duration, ok func() bool) bool {
	late := d == 0
	if d > 0 && !ok() {
		t := time.AfterFunc(d, func() { m.mu.Lock(); late = true; m.mu.Unlock(); m.turn.Broadcast() })
		defer t.Stop()
	}
	for !ok() {
		if late {
			return false
		}
		m.turn.Wait()
	}
	return true
}

// Release lets h go: its last process that could reach the view is gone, its
// last file of it is closed. Once is enough, more do no harm.
func (h *Held) Release() {
	m := h.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if h.vol.holds[h] {
		delete(h.vol.holds, h)
		if h.view != nil { // (who was refused has not used it)
			h.vol.used = m.now()
		}
		m.turn.Broadcast()
	}
}

// Holds are all the volumes that somebody has.
type Holds []*Held

// Release lets them all go.
func (hs Holds) Release() {
	for _, h := range hs {
		h.Release()
	}
}

// Err says why one of them isn't there any more (Held.Err); nil while all are.
func (hs Holds) Err() error {
	for _, h := range hs {
		if err := h.Err(); err != nil {
			return err
		}
	}
	return nil
}

// Over reports whether h was let go.
func (h *Held) Over() bool {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return !h.vol.holds[h]
}

// Drop is Release for who needed the volume once, a backup: if nobody else has
// it, it is unmounted at once and not only when its time is up. The backup of a
// thousand people has one of their volumes mounted at a time, not all.
func (h *Held) Drop() {
	h.Release()
	h.m.closeOne(h.vol, func() bool { return true })
}

// Err says why the view h was told isn't there any more: a seal and the stop
// of xbind take it, and its gocryptfs can die. nil while it is there.
//
// Two ask it. Who has read a whole view, afterwards: one that goes away in
// the middle ends a walk early, and without an error. And who gave the view
// to a sandbox, once that has made its binds: with an error it may have bound
// the view that somebody else had mounted since, in his mode and not in h's,
// and has to be ended. (Not the bare folder that is there meanwhile: Device.)
func (h *Held) Err() error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	switch w := h.view; {
	case w == nil || w.epoch != h.m.epoch:
		return ErrMeanwhile
	case w != h.vol.view || !w.server.Alive():
		return fmt.Errorf("%s: its gocryptfs ended", h.vol.key)
	}
	return nil
}

// Device is the device that h's view is on (stat's st_dev), for who gives the
// view to a sandbox: that binds what is there by then, and mustn't bind the bare
// folder under a view that is gone, where what it writes would lie on the disk in
// plain (sandbox.Bind.Dev). 0: it can't be told.
func (h *Held) Device() uint64 {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	if h.view == nil {
		return 0
	}
	return h.view.server.Device()
}

// Root opens the view, for who reads or writes it himself. Everything goes
// beneath the answer, never by a path through Dir: once a view is gone its
// path leads to the bare folder, and what is written there lies on the disk
// in plain. It is closed before h is let go.
func (h *Held) Root() (*os.Root, error) {
	root, err := h.m.kernel.Open(h.Dir)
	if err != nil {
		return nil, err
	}
	if err := h.Err(); err != nil { // it could be somebody's next view by now
		_ = root.Close()
		return nil, err
	}
	return root, nil
}
