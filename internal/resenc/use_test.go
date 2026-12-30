package resenc_test

// use_test.go: how a volume is had and let go, each rule by itself, over the
// stand-in. All of them at once: storm_test.go. The real gocryptfs:
// real_linux_test.go.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

var (
	db    = resenc.Volume{Label: "x/db", ScopeKey: "apps~x", Name: "db"}
	files = resenc.Volume{Label: "x/files", ScopeKey: "apps~x", Name: "files"}
)

func single(v resenc.Volume) resenc.Volume { v.SingleTenant = true; return v }
func asIs(v resenc.Volume) resenc.Volume   { v.AsMounted = true; return v }
func key(v resenc.Volume) string           { return v.ScopeKey + "/" + v.Name }

// rig is a Manager over the stand-in. Its clock stands still until it is set
// on.
type rig struct {
	*resenc.Manager
	k   *resenctest.Kernel
	t   *testing.T
	mu  sync.Mutex
	now time.Time
	at  map[string]func() // what is done once at a step

	sealed  error // what the vault says while it is sealing
	sealing bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, now: time.Now(), at: map[string]func(){}}
	m, k := resenctest.New(t, t.TempDir(), func(label string) ([]byte, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.sealing {
			return nil, r.sealed
		}
		return derive(label)
	})
	r.Manager, r.k = m, k
	m.SetClock(func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now })
	m.OnStep(func(at string) {
		for _, w := range m.Check() {
			t.Error(w)
		}
		r.mu.Lock()
		f := r.at[at]
		delete(r.at, at)
		r.mu.Unlock()
		if f != nil {
			f()
		}
	})
	t.Cleanup(m.Close)
	return r
}

// later sets the clock on.
func (r *rig) later(d time.Duration) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(d)
	return r.now
}

// once has f done the next time somebody comes to the step at.
func (r *rig) once(at string, f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.at[at] = f
}

func (r *rig) use(v resenc.Volume, who string) *resenc.Held {
	r.t.Helper()
	h, err := r.Use(v, who, 0, nil)
	if err != nil {
		r.t.Fatalf("%s for %s: %v", key(v), who, err)
	}
	return h
}

// inUse is err's InUseError, or the test's end.
func (r *rig) inUse(err error) *resenc.InUseError {
	r.t.Helper()
	var in *resenc.InUseError
	if !errors.As(err, &in) {
		r.t.Fatalf("%v, want an InUseError", err)
	}
	return in
}

// refusedBy waits until a request for db is refused because of want.
func (r *rig) refusedBy(want error) {
	r.t.Helper()
	for {
		h, err := r.Use(db, "a request", 0, nil)
		if errors.Is(err, want) {
			return
		}
		if err != nil {
			r.t.Fatal(err)
		}
		h.Release()
		runtime.Gosched()
	}
}

// A volume is mounted at its first use, once for all who have it, stays while
// one of them does however long, and goes when nobody has had it for its time.
func TestMountedWhileSomebodyHasIt(t *testing.T) {
	r := newRig(t)
	a, b := r.use(db, "apps/x"), r.use(db, "a download")
	if r.k.Mounts() != 1 || a.Dir != r.MountDir("apps~x", "db") || !r.Mounted("apps~x", "db") {
		t.Fatalf("two users: %q in %s", r.k.Log(), a.Dir)
	}
	a.Release()
	if got := r.CloseIdle(r.later(48 * time.Hour)); len(got) != 0 {
		t.Fatalf("closed while a download has it: %v", got)
	}
	b.Release()
	b.Release()
	if got := r.CloseIdle(r.later(resenc.IdleCheap - time.Second)); len(got) != 0 {
		t.Fatalf("closed before its time: %v", got)
	}
	if got := r.CloseIdle(r.later(time.Second)); !slices.Equal(got, []resenc.Mount{{ScopeKey: "apps~x", Name: "db"}}) || r.Mounted("apps~x", "db") {
		t.Fatalf("closed at its time: %v, mounted %v", got, r.Mounted("apps~x", "db"))
	}
	c := r.use(db, "apps/x") // and again at its next use
	defer c.Release()
	if holds, users, up := r.Counts(key(db)); holds != 1 || users != 1 || !up {
		t.Errorf("the next use: %d holds, %d users, up %v", holds, users, up)
	}
}

// Who is refused has not used the volume: a tile that is disabled, and asked
// for all the time, doesn't keep its volumes mounted.
func TestARefusedUseIsNoUse(t *testing.T) {
	r := newRig(t)
	r.use(db, "apps/x").Release()
	for range 10 {
		r.later(resenc.IdleCheap / 10)
		if _, err := r.Use(db, "a request", 0, func() error { return errors.New("it is disabled") }); err == nil {
			t.Fatal("it was let in")
		}
	}
	if got := r.CloseIdle(r.later(0)); len(got) != 1 {
		t.Errorf("closed %v after its time, in which only refused requests came", got)
	}
}

// What a view holds is there again after it was closed.
func TestWhatIsInIt(t *testing.T) {
	r := newRig(t)
	h := r.use(db, "a request")
	root, err := h.Root()
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("notes", []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = root.Close()
	h.Drop()
	if _, err := os.Lstat(h.Dir); err == nil {
		t.Error("the folder of a closed view stays")
	}
	h = r.use(db, "a request")
	defer h.Release()
	if b, err := os.ReadFile(filepath.Join(h.Dir, "notes")); err != nil || string(b) != "kept" {
		t.Errorf("after the next mount: %q, %v", b, err)
	}
}

// An idle pass at any point of its way, and a use that comes there: it gets a
// view that is mounted and stays. Before the pass has judged, it finds the
// view and the pass leaves it; from then on it waits and mounts it again.
func TestUseWhileItIsClosed(t *testing.T) {
	for at, mounts := range map[string]int{"close: nobody has it": 2, "unmounted, its gocryptfs may still run": 2} {
		t.Run(at, func(t *testing.T) {
			r := newRig(t)
			r.use(db, "apps/x").Release()
			got := make(chan *resenc.Held, 1)
			r.once(at, func() {
				counted := make(chan bool)
				r.once("use: counted", func() { close(counted) })
				go func() { got <- r.use(db, "apps/x") }()
				<-counted // it has looked, and waits
			})
			if out := r.CloseIdle(r.later(time.Hour)); len(out) != 1 {
				t.Fatalf("closed %v", out)
			}
			h := <-got
			defer h.Release()
			b, err := r.k.Bind(h.Dir)
			if err != nil || r.k.Mounts() != mounts || h.Err() != nil {
				t.Fatalf("a use that came while the view was closed: %v, %v after %d mounts", err, h.Err(), r.k.Mounts())
			}
			b.Close()
		})
	}
	t.Run("between the pass's look and its judgement", func(t *testing.T) {
		r := newRig(t)
		r.use(db, "apps/x").Release()
		r.later(time.Second)
		r.use(files, "apps/x").Release()
		var h *resenc.Held
		r.once("close: nobody has it", func() { h = r.use(files, "a request") }) // it is at db, the longer unused one, and has listed files already
		r.later(time.Hour)
		if out := r.CloseIdle(r.later(0)); len(out) != 1 || out[0].Name != "db" || h.Err() != nil {
			t.Fatalf("closed %v; the request: %v", out, h.Err())
		}
		h.Release()
	})
}

// An act and a use at once: whichever counts or marks itself first, one of
// them sees the other. The act takes no view that somebody was told, and
// nobody is told one that an act has.
func TestActAndUseSeeEachOther(t *testing.T) {
	r := newRig(t)
	r.use(db, "somebody").Release() // it is up, so that the quick way is what is looked at
	// the use has counted itself and not looked yet: the act sees it
	h, err := r.Use(db, "apps/x", 0, func() error {
		_, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
		if in := r.inUse(err); !slices.Equal(in.By, []string{"apps/x"}) || !errors.Is(err, resenc.ErrInUse) || errors.Is(err, resenc.ErrOtherMode) {
			t.Errorf("the act: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("an act that gave up is still in the way: %v", err)
	}
	h.Release()
	// the act has marked itself and found nobody: the use sees it
	r.once("act: nobody has it", func() {
		if _, err := r.Use(db, "apps/x", 0, nil); !errors.Is(err, resenc.ErrAct) || !strings.Contains(err.Error(), "a reset") {
			t.Errorf("a use while an act is at it: %v", err)
		}
	})
	done, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Use(files, "apps/x", 0, nil); !errors.Is(err, resenc.ErrAct) {
		t.Errorf("a volume of the tile that was never made: %v", err)
	}
	if r.Mounted("apps~x", "db") || r.k.Serves(r.CipherDir("apps~x", "db")) {
		t.Error("the act has it, and it is mounted or served")
	}
	done()
	done()
	r.use(db, "apps/x").Release()
}

// The act waits for those who have the volume, and gets it as the last one
// lets go.
func TestActWaits(t *testing.T) {
	r := newRig(t)
	a, b := r.use(db, "apps/x"), r.use(files, "sandbox s1")
	got := make(chan error, 1)
	go func() {
		done, err := r.Exclude([]string{"apps~x"}, "a delete", time.Hour)
		if err == nil {
			defer done()
		}
		got <- err
	}()
	r.refusedBy(resenc.ErrAct) // it has marked itself: nobody new comes in
	a.Release()
	select {
	case err := <-got:
		t.Fatalf("the act didn't wait for the sandbox: %v", err)
	default:
	}
	b.Release()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

// An act that comes while a volume is being mounted goes first: who was to get
// it steps back, and the act needn't wait for him.
func TestActBeforeAMountUnderWay(t *testing.T) {
	r := newRig(t)
	act := make(chan error, 1)
	r.once("use: mounted, nobody told", func() {
		go func() {
			done, err := r.Exclude([]string{"apps~x"}, "a reset", time.Hour)
			if err == nil {
				done()
			}
			act <- err
		}()
		for { // until it has marked itself
			if _, err := r.Use(files, "a request", 0, func() error { return errors.New("not yet") }); errors.Is(err, resenc.ErrAct) {
				return
			}
			runtime.Gosched()
		}
	})
	if _, err := r.Use(db, "a start", 0, nil); !errors.Is(err, resenc.ErrAct) {
		t.Errorf("the start: %v", err)
	}
	if err := <-act; err != nil {
		t.Errorf("the act: %v", err)
	}
}

// Folders go by whole names, an act keeps another off what is its own, and
// everybody else's volumes stay as they are.
func TestActFolders(t *testing.T) {
	r := newRig(t)
	volumes := map[string]bool{"apps~x": true, "apps~xy": false, "apps~x~y": false, ".deployments/apps~x/dev/fs": false, ".partitions/apps~x/main/u-1/fs": false}
	for k := range volumes {
		r.use(resenc.Volume{Label: k, ScopeKey: k, Name: "db"}, "somebody").Release()
	}
	done, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
	if err != nil {
		t.Fatal(err)
	}
	for k, taken := range volumes {
		if r.Mounted(k, "db") == taken {
			t.Errorf("%s: mounted %v while an act has apps~x", k, !taken)
		}
	}
	for _, f := range []string{"apps~x", "apps~x/db"} {
		if _, err := r.Exclude([]string{f}, "a backup's restore", 0); !errors.Is(err, resenc.ErrAct) || !strings.Contains(err.Error(), "a reset") {
			t.Errorf("a second act on %s: %v", f, err)
		}
	}
	both, err := r.Exclude([]string{".deployments/apps~x/dev", ".partitions/apps~x"}, "a copy", 0)
	if err != nil {
		t.Fatalf("an act on another namespace: %v", err)
	}
	if r.Mounted(".deployments/apps~x/dev/fs", "db") || r.Mounted(".partitions/apps~x/main/u-1/fs", "db") {
		t.Error("a volume deeper in the folder stays")
	}
	both()
	done()
	for _, f := range []string{"", ".", "/", "..", "apps~x/", "a/../b", "/etc"} {
		if _, err := r.Exclude([]string{f}, "an act", 0); err == nil {
			t.Errorf("an act on %q was let in", f)
		}
	}
}

// One mode at a time: who asks for the other one waits until nobody has the
// view, is told who does, and never gets the view in the wrong mode.
func TestOtherMode(t *testing.T) {
	r := newRig(t)
	old := r.use(db, "apps/x")
	other := r.use(db, "apps/x/admin")
	if _, err := r.Use(single(db), "apps/x", -time.Second, nil); !errors.Is(err, resenc.ErrOtherMode) { // his time is up
		t.Errorf("%v", err)
	}
	if _, err := r.Exclude([]string{"apps~x"}, "a reset", -time.Second); !errors.Is(err, resenc.ErrInUse) {
		t.Errorf("%v", err)
	}
	_, err := r.Use(single(db), "apps/x", 0, nil)
	if in := r.inUse(err); !errors.Is(err, resenc.ErrOtherMode) || errors.Is(err, resenc.ErrInUse) || !slices.Equal(in.By, []string{"apps/x", "apps/x/admin"}) {
		t.Fatalf("the other mode while two have it: %v", err)
	}
	if asked := r.use(asIs(single(db)), "a backup"); old.Err() != nil { // a backup takes what is there
		t.Fatal(asked, old.Err())
	} else {
		asked.Release()
	}
	other.Release()
	got := make(chan error, 1)
	go func() {
		h, err := r.Use(single(db), "apps/x", time.Hour, nil)
		if err == nil {
			defer h.Release()
			if m := r.Mounts(); len(m) != 1 || !m[0].SingleTenant {
				err = fmt.Errorf("mounted %v", m)
			}
		}
		got <- err
	}()
	r.once("use: the other view goes", func() {
		if holds, users, _ := r.Counts(key(db)); users != 0 {
			t.Errorf("the view goes while %d of %d have it", users, holds)
		}
	})
	old.Release()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	if log := r.k.Log(); log[len(log)-1] != "mount -single-tenant "+r.CipherDir("apps~x", "db") {
		t.Errorf("%q", log)
	}
}

// Those who only wait for the volume don't count: two new versions that start
// at once after a change of mode both get it.
func TestTwoStartsInTheOtherMode(t *testing.T) {
	r := newRig(t)
	r.use(db, "the old one").Release()
	var both sync.WaitGroup
	both.Add(2)
	r.OnStep(func(at string) {
		if at == "use: counted" {
			both.Done()
			both.Wait()
		}
	})
	errs := make(chan error, 2)
	for i := range 2 {
		go func() {
			h, err := r.Use(single(db), fmt.Sprint("new ", i), 0, nil)
			if err == nil {
				defer h.Release()
			}
			errs <- err
		}()
	}
	if a, b := <-errs, <-errs; a != nil || b != nil {
		t.Errorf("%v; %v", a, b)
	}
}

// A wait for the other mode ends when an act or a seal comes: neither waits
// for somebody who only waits.
func TestWaitersGiveUp(t *testing.T) {
	for name, want := range map[string]error{"an act": resenc.ErrAct, "a seal": resenc.ErrMeanwhile} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			old := r.use(db, "apps/x")
			waiter := make(chan error, 1)
			go func() { _, err := r.Use(single(db), "apps/x's next", time.Hour, nil); waiter <- err }()
			for r.Touch("apps~x", "db") { // until it waits for the mode: nobody is told the view any more
				runtime.Gosched()
			}
			over := make(chan error, 1)
			if name == "an act" {
				go func() {
					done, err := r.Exclude([]string{"apps~x"}, "a reset", time.Hour)
					if err == nil {
						done()
					}
					over <- err
				}()
			} else {
				over <- r.UnmountAll()
			}
			if err := <-waiter; !errors.Is(err, want) {
				t.Errorf("who waited: %v, want %v", err, want)
			}
			old.Release()
			if err := <-over; err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
}

// A mount that gocryptfs refused stands for five seconds: twenty requests run
// it once. What says nothing about the volume stands for nothing.
func TestAFailureStands(t *testing.T) {
	r := newRig(t)
	var tries atomic.Int64
	broken := true
	r.k.Fail = func(resenc.View) error {
		if tries.Add(1); broken {
			return errors.New("exit status 12: Password incorrect.")
		}
		return nil
	}
	var said []string
	for range 20 {
		_, err := r.Use(db, "a request", 0, nil)
		if err == nil {
			t.Fatal("it was mounted")
		}
		said = append(said, err.Error())
	}
	if said = slices.Compact(said); tries.Load() != 1 || len(said) != 1 || !strings.Contains(said[0], "Password incorrect") || !strings.Contains(said[0], "x/db") {
		t.Fatalf("%d tries: %q", tries.Load(), said)
	}
	if err := r.LastFailure("apps~x", "db"); err == nil || err.Error() != said[0] || r.LastFailure("apps~x", "files") != nil {
		t.Errorf("the last failure: %v", err)
	}
	broken = false
	r.later(resenc.FailureStands - time.Millisecond)
	if _, err := r.Use(db, "a request", 0, nil); err == nil {
		t.Error("tried again before the five seconds were over")
	}
	r.later(time.Millisecond)
	r.use(db, "a request").Drop()
	if err := r.LastFailure("apps~x", "db"); err != nil {
		t.Errorf("after a mount that worked: %v", err)
	}
	// an act may have put another volume there
	broken = true
	if _, err := r.Use(db, "a request", 0, nil); err == nil {
		t.Fatal("it was mounted")
	}
	done, err := r.Exclude([]string{"apps~x"}, "a restore", 0)
	if err != nil {
		t.Fatal(err)
	}
	if broken = false; true {
		done()
	}
	r.use(db, "a request").Release()
	// these are no failures of the volume's
	n := tries.Load()
	for _, no := range []error{errors.New("the vault is sealed"), errors.New("the tile is gone")} {
		if _, err := r.Use(files, "a request", 0, func() error { return no }); !errors.Is(err, no) {
			t.Errorf("%v, want admit's answer", err)
		}
	}
	if r.LastFailure("apps~x", "files") != nil || tries.Load() != n {
		t.Error("admit's no is remembered as a failure of the volume, or something was tried")
	}
	r.use(files, "a request").Release()
}

// A vault that gives no key is no failure of the volume.
func TestSealedIsNoFailure(t *testing.T) {
	sealed := errors.New("the vault is sealed")
	give := false
	m, _ := resenctest.New(t, t.TempDir(), func(l string) ([]byte, error) {
		if !give {
			return nil, sealed
		}
		return derive(l)
	})
	defer m.Close()
	if _, err := m.Use(db, "apps/x", 0, nil); !errors.Is(err, sealed) || m.LastFailure("apps~x", "db") != nil {
		t.Fatalf("%v, remembered %v", err, m.LastFailure("apps~x", "db"))
	}
	give = true
	h, err := m.Use(db, "apps/x", 0, nil)
	if err != nil {
		t.Fatalf("right after the vault was opened: %v", err)
	}
	h.Release()
}

// Crowds: so many mounts at a time and no more, fewer of the dear ones; who
// waits for his turn holds up neither an act nor a seal; a second user of one
// volume takes no place of his own.
func TestPlaces(t *testing.T) {
	r := newRig(t)
	r.SetPlaces(3, 2)
	r.sealed = errors.New("the vault is sealed")
	var under, most, dearUnder, dearMost atomic.Int64
	up := func(n, top *atomic.Int64) {
		if v := n.Add(1); v > top.Load() {
			top.Store(v)
		}
	}
	entered, goOn := make(chan string, 100), make(chan bool)
	r.k.Fail = func(v resenc.View) error {
		dear := strings.Contains(v.Cipher, "old")
		if dear {
			up(&dearUnder, &dearMost)
			defer dearUnder.Add(-1)
		} else {
			up(&under, &most)
			defer under.Add(-1)
		}
		entered <- v.Cipher
		<-goOn
		return nil
	}
	volume := func(name string) resenc.Volume { return resenc.Volume{Label: name, ScopeKey: "apps~x", Name: name} }
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	start := func(name string, users int) {
		if strings.Contains(name, "old") {
			dir := r.CipherDir("apps~x", name)
			if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "gocryptfs.conf"), []byte(`{"ScryptObject":{"N":65536}}`), 0o400)); err != nil {
				t.Fatal(err)
			}
		}
		for range users {
			wg.Go(func() {
				h, err := r.Use(volume(name), "a start", 0, nil)
				if err == nil {
					h.Release()
				}
				errs <- err
			})
		}
	}
	for i := range 8 {
		start(fmt.Sprint("new", i), 3)
		start(fmt.Sprint("old", i), 2)
	}
	for range 5 { // three new ones and two old ones have come as far as they may
		<-entered
	}
	select {
	case v := <-entered:
		t.Errorf("a sixth mount is under way: %s", v)
	default:
	}
	// the others wait. A seal ends that; the five go on and end what they make
	sealed := make(chan error, 1)
	r.mu.Lock()
	r.sealing = true
	r.mu.Unlock()
	begun := make(chan bool)
	r.once("seal: nobody is told a view any more", func() { close(begun) })
	go func() { sealed <- r.UnmountAll() }()
	<-begun
	for range 5 {
		goOn <- true
	}
	if err := <-sealed; err != nil || len(r.Mounts()) != 0 {
		t.Errorf("the seal: %v, mounted %v", err, r.Mounts())
	}
	close(goOn)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, resenc.ErrMeanwhile) && !errors.Is(err, r.sealed) {
			t.Error(err)
		}
	}
	if most.Load() != 3 || dearMost.Load() != 2 {
		t.Errorf("%d new and %d old volumes at a time, want 3 and 2", most.Load(), dearMost.Load())
	}
}

// At the server's limit of FUSE mounts, a mount closes what nobody has, the
// longest unused first, and is tried once more. What somebody has stays.
func TestRoomAtTheLimit(t *testing.T) {
	r := newRig(t)
	full := errors.New("exit status 19: fusermount3: too many FUSE filesystems mounted; mount_max=N can be set in /etc/fuse.conf")
	const limit = 8
	r.k.Fail = func(resenc.View) error {
		if len(r.k.MountedUnder(r.MountDir("apps~x", ""))) >= limit {
			return full
		}
		return nil
	}
	volume := func(i int) resenc.Volume {
		return resenc.Volume{Label: "v", ScopeKey: "apps~x", Name: fmt.Sprint("v", i)}
	}
	var inUse []*resenc.Held
	for i := range limit {
		h := r.use(volume(i), "apps/x")
		if i < 2 {
			inUse = append(inUse, h)
		} else { // the others are let go, one after the other
			h.Release()
		}
		r.later(time.Second)
	}
	inUse = append(inUse, r.use(volume(limit), "apps/x"))
	var left []string
	for _, m := range r.Mounts() {
		left = append(left, m.Name)
	}
	if want := []string{"v0", "v1", "v6", "v7", "v8"}; resenc.RoomAtLimit != 4 || !slices.Equal(left, want) {
		t.Fatalf("mounted afterwards: %v, want %v", left, want)
	}
	for i := limit + 1; ; i++ { // until all that are mounted are in use
		h, err := r.Use(volume(i), "apps/x", 0, nil)
		if err != nil {
			if !errors.Is(err, resenc.ErrMountLimit) || len(r.Mounts()) != limit || len(inUse) != limit {
				t.Errorf("no room and nobody to close: %v, with %d mounted and %d in use", err, len(r.Mounts()), len(inUse))
			}
			break
		}
		inUse = append(inUse, h)
	}
	for _, h := range inUse {
		if err := h.Err(); err != nil {
			t.Errorf("somebody lost his: %v", err)
		}
		h.Release()
	}
}

// Drop closes at once what was mounted for him alone; what anybody else has,
// or has had since, stays as if he had only let go.
func TestDrop(t *testing.T) {
	r := newRig(t)
	r.use(db, "a backup").Drop()
	if r.Mounted("apps~x", "db") {
		t.Error("a backup's own mount stays")
	}
	for name, also := range map[string]func(backup *resenc.Held) (after func()){
		"somebody has it": func(*resenc.Held) func() { return r.use(db, "apps/x").Release },
		"somebody had it": func(*resenc.Held) func() { r.use(db, "apps/x").Release(); return func() {} },
		"it was mounted already": func(b *resenc.Held) func() {
			b.Drop()
			r.use(db, "apps/x").Release()
			return r.use(db, "a backup").Drop
		},
	} {
		b := r.use(db, "a backup")
		after := also(b)
		b.Drop()
		if !r.Mounted("apps~x", "db") {
			t.Errorf("%s: closed", name)
		}
		if after(); !r.Mounted("apps~x", "db") {
			t.Errorf("%s: closed later", name)
		}
		if r.CloseIdle(r.later(time.Hour)); r.Mounted("apps~x", "db") {
			t.Errorf("%s: it never closes", name)
		}
	}
}

// A view whose gocryptfs died looks like one and answers nobody. The next use
// finds that out, and mounts it anew; who had the old one hears of it.
func TestADeadView(t *testing.T) {
	r := newRig(t)
	old := r.use(db, "apps/x")
	for i, again := range []resenc.Volume{db, single(db)} { // in the other mode as well: nobody can have a dead one
		if !r.k.Die(old.Dir) || !r.Mounted("apps~x", "db") || old.Err() == nil {
			t.Fatalf("the dead view: mounted %v, its user hears %v", r.Mounted("apps~x", "db"), old.Err())
		}
		h := r.use(again, "apps/x again")
		if h.Err() != nil || r.k.Mounts() != 2+i {
			t.Fatalf("the next use: %v after %d mounts", h.Err(), r.k.Mounts())
		}
		if err := old.Err(); err == nil || errors.Is(err, resenc.ErrMeanwhile) || !strings.Contains(err.Error(), "ended") {
			t.Errorf("its user hears %v", err)
		}
		old.Release()
		if h.Err() != nil || len(r.CloseIdle(r.later(time.Hour))) != 0 {
			t.Error("an old user's end took the new view")
		}
		old = h
	}
	old.Release()
}

// A seal takes every view, from who has it and from who is just getting it,
// and nothing serves any of them when it answers. Afterwards volumes mount
// again; whoever lost his is told so, and lets go in his own time.
func TestSeal(t *testing.T) {
	defer resenc.SetGraces(0, 0)() // a sandbox keeps its bind
	r := newRig(t)
	h := r.use(db, "apps/x")
	b, err := r.k.Bind(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := r.k.OpenFile(h.Dir) // a download: the plain unmount is refused
	if err != nil {
		t.Fatal(err)
	}
	r.k.Sealing(true)
	sealed := make(chan error, 1)
	r.once("use: mounted, nobody told", func() {
		waits := make(chan bool)
		r.once("seal: nobody is told a view any more", func() { close(waits) })
		go func() { sealed <- r.UnmountAll() }()
		<-waits
	})
	if _, err := r.Use(files, "a start", 0, nil); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("a mount that a seal overtook: %v", err)
	}
	if err := <-sealed; err != nil {
		t.Fatal(err)
	}
	for _, v := range []resenc.Volume{db, files} {
		if r.Mounted(v.ScopeKey, v.Name) || r.k.Serves(r.CipherDir(v.ScopeKey, v.Name)) {
			t.Errorf("%s: mounted or served after the seal", key(v))
		}
	}
	if b.Write() == nil || !errors.Is(h.Err(), resenc.ErrMeanwhile) {
		t.Errorf("the sandbox writes on, or its hold doesn't say so: %v", h.Err())
	}
	if _, err := h.Root(); err == nil {
		t.Error("a view that is gone was opened")
	}
	r.k.Sealing(false)
	next := r.use(db, "apps/x")
	if _, err := h.Root(); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("who lost his view opens the next one: %v", err)
	}
	// he goes by its path, so nobody takes it from him: he still counts
	if _, err := r.Use(single(db), "apps/x", 0, nil); !slices.Equal(r.inUse(err).By, []string{"apps/x"}) {
		t.Errorf("%v", err)
	}
	next.Release()
	if _, err := r.Use(single(db), "apps/x", 0, nil); !errors.Is(err, resenc.ErrOtherMode) {
		t.Errorf("the other mode while somebody from before the seal has it: %v", err)
	}
	b.Close()
	closed()
	h.Release()
	r.use(single(db), "apps/x").Release()
}

// A mount that takes longer than a seal waits (a disk that hangs) is an error
// of the seal's, and ends what it made as soon as it is through.
func TestAMountThatOutlivesTheSeal(t *testing.T) {
	defer resenc.SetSealWait(0)()
	r := newRig(t)
	r.once("use: mounted, nobody told", func() {
		if err := r.UnmountAll(); err == nil || !strings.Contains(err.Error(), key(db)) {
			t.Errorf("the seal: %v, want that %s is being mounted", err, key(db))
		}
	})
	if _, err := r.Use(db, "a start", 0, nil); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("the start: %v", err)
	}
	if r.Mounted("apps~x", "db") || r.k.Serves(r.CipherDir("apps~x", "db")) {
		t.Error("what it mounted stays after the seal")
	}
}

// Close is a seal for good.
func TestCloseIsForGood(t *testing.T) {
	r := newRig(t)
	h := r.use(db, "apps/x")
	closed := make(chan bool)
	r.once("use: before the mount", func() {
		begun := make(chan bool)
		r.once("seal: nobody is told a view any more", func() { close(begun) })
		go func() { r.Close(); close(closed) }()
		<-begun
	})
	if _, err := r.Use(files, "a delivery in flight", 0, nil); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("a mount that the stop overtook: %v", err)
	}
	<-closed
	if _, err := r.Use(db, "apps/x", 0, nil); !errors.Is(err, resenc.ErrClosed) || len(r.Mounts()) != 0 || h.Err() == nil {
		t.Errorf("after Close: %v, mounted %v", err, r.Mounts())
	}
	h.Release()
	r.Close()
}

// What a killed xbind left is ended at the boot, beside whatever comes next:
// nobody gets a volume, and no act touches one, before that is through.
func TestTheBootComesFirst(t *testing.T) {
	defer resenc.SetBoot(0, time.Hour)()
	for name, next := range map[string]func(m *resenc.Manager) error{
		"a use": func(m *resenc.Manager) error {
			h, err := m.Use(db, "apps/x", 0, nil)
			if err == nil {
				h.Release()
			}
			return err
		},
		"an act": func(m *resenc.Manager) error {
			done, err := m.Exclude([]string{"apps~x"}, "a reset", 0)
			if err == nil {
				defer done()
				if m.Mounted("apps~x", "db") {
					err = errors.New("it is mounted")
				}
			}
			return err
		},
		"a seal": func(m *resenc.Manager) error { return m.UnmountAll() },
	} {
		t.Run(name, func(t *testing.T) {
			k := resenctest.NewKernel(t)
			root := t.TempDir()
			killed := resenc.NewOn(root, k, derive)
			h, err := killed.Use(db, "apps/x", 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			b, err := k.Bind(h.Dir) // an orphan of its
			if err != nil {
				t.Fatal(err)
			}
			looks, goOn := make(chan bool), make(chan bool)
			k.Search = func() { close(looks); <-goOn }
			k.Sealing(true) // the orphan loses it: that is meant
			m := resenc.NewOn(root, k, derive)
			defer m.Close()
			m.RecoverStale()
			<-looks
			if k.Mounted(h.Dir) {
				t.Error("the killed one's mount is still there after RecoverStale")
			}
			came, got := make(chan bool), make(chan error, 1)
			go func() { close(came); got <- next(m) }()
			<-came
			close(goOn)
			if err := <-got; err != nil || b.Write() == nil {
				t.Errorf("%v; the orphan writes on: %v", err, b.Write() == nil)
			}
			b.Close()
		})
	}
	t.Run("the look at the processes hangs", func(t *testing.T) {
		k := resenctest.NewKernel(t)
		root := t.TempDir()
		h, err := resenc.NewOn(root, k, derive).Use(db, "apps/x", 0, nil) // so that something is encrypted
		if err != nil {
			t.Fatal(err)
		}
		h.Drop()
		looks, goOn, mounts := make(chan bool), make(chan bool), k.Mounts()
		k.Search = func() { close(looks); <-goOn }
		m := resenc.NewOn(root, k, derive)
		defer m.Close()
		m.RecoverStale()
		<-looks
		// nobody goes on without it, and nobody waits for good
		restore := resenc.SetBoot(0, 0)
		if _, err := m.Use(db, "apps/x", 0, nil); err == nil || !strings.Contains(err.Error(), "hangs") || k.Mounts() != mounts || m.LastFailure("apps~x", "db") == nil {
			t.Errorf("a use: %v, remembered %v", err, m.LastFailure("apps~x", "db"))
		}
		if _, err := m.Exclude([]string{"apps~x"}, "a reset", 0); err == nil {
			t.Error("an act was let in")
		}
		if err := m.UnmountAll(); err == nil {
			t.Error("a seal says that nothing is served")
		}
		restore()
		close(goOn)
		done, err := m.Exclude([]string{"apps~x"}, "a reset", 0) // (it forgets that the mount failed)
		if err != nil {
			t.Fatal(err)
		}
		done()
		if h, err = m.Use(db, "apps/x", 0, nil); err != nil {
			t.Fatalf("once the look is through: %v", err)
		}
		h.Release()
	})
	t.Run("nothing is encrypted", func(t *testing.T) {
		m, k := resenctest.New(t, t.TempDir(), derive)
		k.Search = func() { t.Error("all processes are looked at in a workspace without a volume") }
		m.RecoverStale()
		if err := m.UnmountAll(); err != nil {
			t.Error(err)
		}
	})
}

// Somebody uses a view and didn't say so. That comes out when it is unmounted:
// its gocryptfs goes on. It is counted, once; an act touches nothing then; and
// the next mount ends it, because two on one ciphertext destroy it.
func TestUncounted(t *testing.T) {
	defer resenc.SetGraces(0, 0)()
	k := resenctest.NewKernel(t)
	m := resenc.NewOn(t.TempDir(), k, derive)
	h, err := m.Use(db, "apps/x", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := k.Bind(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Release() // and the sandbox runs on
	if m.CloseIdle(time.Now().Add(time.Hour)); m.Lost() != 1 {
		t.Errorf("Lost() = %d after the view was closed under a sandbox", m.Lost())
	}
	if _, err := m.Exclude([]string{"apps~x"}, "a reset", 0); err == nil || !strings.Contains(err.Error(), "nothing was touched") {
		t.Errorf("an act while a gocryptfs serves the ciphertext: %v", err)
	}
	if b.Write() != nil {
		t.Error("the act ended it")
	}
	next, err := m.Use(db, "apps/x", 0, nil)
	if err != nil || b.Write() == nil || m.Lost() != 1 {
		t.Errorf("the next mount: %v, the sandbox writes on: %v, Lost() = %d", err, b.Write() == nil, m.Lost())
	}
	next.Release()
	b.Close()
	m.Close()
	if w := strings.Join(k.Wrong(), "\n"); strings.Count(w, "unmounted under 1") != 1 || strings.Count(w, "ended under 1") != 1 || strings.Contains(w, "second") {
		t.Errorf("what the stand-in saw:\n%s", w)
	}
}

// A volume that nobody has and a program on the host has open stays, and the
// pass doesn't wait for it.
func TestBusyStays(t *testing.T) {
	r := newRig(t)
	h := r.use(db, "apps/x")
	closed, err := r.k.OpenFile(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Release()
	for range 3 {
		if got := r.CloseIdle(r.later(time.Hour)); len(got) != 0 || !r.Mounted("apps~x", "db") {
			t.Fatalf("closed %v", got)
		}
	}
	r.use(db, "apps/x").Release() // it is as good as before
	closed()
	if got := r.CloseIdle(r.later(time.Hour)); len(got) != 1 {
		t.Errorf("closed %v once it is free", got)
	}
}

// Probe mounts a volume of its own and leaves nothing of it; its error is what
// a tile's mount would say.
func TestProbe(t *testing.T) {
	r := newRig(t)
	root := filepath.Dir(filepath.Dir(r.MountDir("", "")))
	for _, single := range []bool{false, true} {
		var seen resenc.View
		r.k.Fail = func(v resenc.View) error { seen = v; return nil }
		if err := r.Probe(single); err != nil || seen.SingleTenant != single || filepath.Dir(seen.Dir) != filepath.Clean(r.MountDir("", "")) {
			t.Errorf("single-tenant %v: %v, mounted %+v", single, err, seen)
		}
		if err := r.Probe(single); err != nil { // and again
			t.Error(err)
		}
	}
	no := errors.New("fusermount3: mount failed: Permission denied")
	r.k.Fail = func(resenc.View) error { return no }
	if err := r.Probe(false); !errors.Is(err, no) {
		t.Errorf("a server that allows no mount: %v", err)
	}
	for _, left := range []string{"resenc-probe", "resenc/.probe"} {
		if _, err := os.Lstat(filepath.Join(root, left)); err == nil {
			t.Errorf("%s stays", left)
		}
	}
	if len(r.Mounts()) != 0 || len(r.k.MountedUnder(root)) != 0 {
		t.Errorf("mounted: %v", r.k.MountedUnder(root))
	}
}

// A deleted tile's view that couldn't be taken down, because a program on the
// host had it open, is taken down before the next one is mounted there: never
// two gocryptfs on one ciphertext, and a seal still finds the first.
func TestAViewForOneThatStayed(t *testing.T) {
	defer resenc.SetGraces(0, 0)()
	r := newRig(t)
	r.use(resenc.Volume{Label: key(db), ScopeKey: db.ScopeKey, Name: db.Name}, "apps/x").Drop()
	at := filepath.Join(t.TempDir(), "view")
	view := func() func() error {
		t.Helper()
		done, err := r.MountView(key(db), r.CipherDir("apps~x", "db"), at)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	done := view()
	closed, err := r.k.OpenFile(at)
	if err != nil {
		t.Fatal(err)
	}
	if done() == nil || !r.k.Mounted(at) {
		t.Fatal("it was taken down under who has it open")
	}
	r.k.Sealing(true) // who has it open loses it: that is meant
	if done = view(); done() != nil || r.k.Mounted(at) {
		t.Error("the next one stays")
	}
	closed()
}

// How long each kind stays, and what XBIN_VOLUME_IDLE makes of it.
func TestIdleTimes(t *testing.T) {
	for _, c := range []struct {
		set               string
		cheap, dear       time.Duration
		neverCheap, never bool
	}{
		{"", resenc.IdleCheap, resenc.IdleDear, false, false},
		{"90s", 90 * time.Second, 90 * time.Second, false, false},
		{"soon", resenc.IdleCheap, resenc.IdleDear, false, false},
		{"-5m", resenc.IdleCheap, resenc.IdleDear, false, false},
		{"off", 0, 0, true, true},
	} {
		r := newRig(t)
		r.SetIdle(c.set)
		old := resenc.Volume{Label: "old", ScopeKey: "apps~x", Name: "old"}
		dir := r.CipherDir(old.ScopeKey, old.Name)
		if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "gocryptfs.conf"), []byte(`{"ScryptObject":{"N":65536}}`), 0o400)); err != nil {
			t.Fatal(err)
		}
		for _, v := range []struct {
			resenc.Volume
			stays time.Duration
			never bool
		}{{db, c.cheap, c.neverCheap}, {old, c.dear, c.never}} {
			r.use(v.Volume, "apps/x").Release()
			if v.never {
				if got := r.CloseIdle(r.later(1000 * time.Hour)); len(got) != 0 {
					t.Errorf("%q: %s closed after 1000 h", c.set, v.Name)
				}
				continue
			}
			if got := r.CloseIdle(r.later(v.stays - time.Second)); len(got) != 0 {
				t.Errorf("%q: %s closed a second before %v", c.set, v.Name, v.stays)
			}
			if got := r.CloseIdle(r.later(time.Second)); len(got) != 1 {
				t.Errorf("%q: %s not closed after %v", c.set, v.Name, v.stays)
			}
		}
	}
}

// WatchIdle closes them without being asked.
func TestWatchIdle(t *testing.T) {
	m, k := resenctest.New(t, t.TempDir(), derive)
	m.SetIdle("1ms")
	closed := make(chan bool, 1)
	m.OnStep(func(at string) {
		if at == "unmounted, its gocryptfs may still run" {
			select {
			case closed <- true:
			default:
			}
		}
	})
	m.WatchIdle()
	h, err := m.Use(db, "apps/x", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.Release()
	<-closed
	m.Close()
	if log := k.Log(); !strings.HasPrefix(log[len(log)-1], "unmount ") {
		t.Errorf("%q", log)
	}
}

// Whether a volume was ever made: yes, no, or that can't be said, which is an
// error and never a no.
func TestMade(t *testing.T) {
	r := newRig(t)
	dir := func(name string) string { return r.CipherDir("apps~x", name) }
	r.use(db, "apps/x").Release()
	for name, files := range map[string][]string{"empty": {}, "cut": {"gocryptfs.conf.tmp"}, "cut2": {"gocryptfs.diriv"}, "lost": {"gocryptfs.diriv", "Xy3kq9"}} {
		if err := os.MkdirAll(dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(dir(name), f), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(r.CipherDir("apps~y", "")), nil, 0o600); err != nil { // not a folder at all
		t.Fatal(err)
	}
	for _, c := range []struct {
		scope, name string
		made, says  bool
	}{{"apps~x", "db", true, true}, {"apps~x", "never", false, true}, {"apps~x", "empty", false, true}, {"apps~x", "cut", false, true},
		{"apps~x", "cut2", false, true}, {"apps~x", "lost", false, false}, {"apps~y", "db", false, false}} {
		made, err := r.Made(c.scope, c.name)
		if made != c.made || (err == nil) != c.says {
			t.Errorf("%s/%s: made %v, %v; want %v, an answer %v", c.scope, c.name, made, err, c.made, c.says)
		}
	}
	if os.Getuid() == 0 {
		return // root reads what it may not
	}
	if err := os.Chmod(filepath.Dir(dir("db")), 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(dir("db")), 0o700)
	if made, err := r.Made("apps~x", "db"); made || err == nil {
		t.Errorf("a folder that can't be read: made %v, %v", made, err)
	}
}
