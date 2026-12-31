package resenc_test

// use_test.go: how a volume is had and let go, each rule by itself, over the
// stand-in. All of them at once: TestRealStorm. The real gocryptfs:
// real_linux_test.go.

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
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

func derive(label string) ([]byte, error) { return []byte(label + strings.Repeat(" ", 32))[:32], nil }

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
			for !r.Closing("apps~x/db") { // until it waits for the mode: nobody is told the view any more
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
	if err := r.Failures()["apps~x/db"]; err == nil || err.Error() != said[0] || r.Failures()["apps~x/files"] != nil {
		t.Errorf("the last failure: %v", err)
	}
	broken = false
	r.later(resenc.FailureStands - time.Millisecond)
	if _, err := r.Use(db, "a request", 0, nil); err == nil {
		t.Error("tried again before the five seconds were over")
	}
	r.later(time.Millisecond)
	r.use(db, "a request").Drop()
	if err := r.Failures()["apps~x/db"]; err != nil {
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
	if r.Failures()["apps~x/files"] != nil || tries.Load() != n {
		t.Error("admit's no is remembered as a failure of the volume, or something was tried")
	}
	r.use(files, "a request").Release()
}

// A page can ask for a tile whose volume can't be mounted every second, for
// days, and each five seconds that is another try. The log is told once, and
// again after ten minutes, when it fails in another way, or once it had worked.
func TestAFailureIsSaidOnce(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)
	r := newRig(t)
	why := "no room"
	r.k.Fail = func(resenc.View) error {
		if why == "" {
			return nil
		}
		return errors.New(why)
	}
	said := func(when string, want int) {
		t.Helper()
		if _, err := r.Use(db, "a request", 0, nil); err == nil {
			t.Errorf("%s: it was mounted", when)
		}
		if n := strings.Count(log.String(), "mount failed"); n != want {
			t.Errorf("%s: the log was told %d times, want %d", when, n, want)
		}
	}
	said("the first time", 1)
	for range 5 {
		r.later(resenc.FailureStands)
		said("tried again", 1)
	}
	r.later(10 * time.Minute)
	said("ten minutes later", 2)
	why = "no key"
	r.later(resenc.FailureStands)
	said("for another reason", 3)
	why = ""
	r.later(resenc.FailureStands)
	r.use(db, "a request").Drop()
	why = "no key"
	said("after it worked", 4)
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
	if _, err := m.Use(db, "apps/x", 0, nil); !errors.Is(err, sealed) || m.Failures()["apps~x/db"] != nil {
		t.Fatalf("%v, remembered %v", err, m.Failures()["apps~x/db"])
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

// Who waits for a place is told of one that is free again: nothing else may
// happen that wakes him.
func TestAPlaceIsHandedOn(t *testing.T) {
	r := newRig(t)
	r.SetPlaces(1, 1)
	entered, goOn, ends := make(chan bool), make(chan bool), make(chan error)
	r.k.Fail = func(resenc.View) error { entered <- true; <-goOn; return nil }
	for _, v := range []resenc.Volume{db, files} {
		go func() { _, err := r.Use(v, "a start", 0, nil); ends <- err }()
	}
	for range 2 {
		<-entered
		goOn <- true
		if err := <-ends; err != nil {
			t.Error(err)
		}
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
			for _, want := range []string{"too many FUSE filesystems mounted", "the server's limit of FUSE mounts is reached: mount_max in /etc/fuse.conf (", "`mount_max = "} {
				if !strings.Contains(err.Error(), want) { // what fusermount3 said, what it means, what to do
					t.Errorf("the error lacks %q: %v", want, err)
				}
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

// Two meet the limit at once, and the first one closes all that nobody has: the
// second one finds none to close, and takes the room that the first one left.
func TestRoomThatSomebodyElseMade(t *testing.T) {
	r := newRig(t)
	const limit = 2
	quiet := []resenc.Volume{{Label: "q", ScopeKey: "apps~x", Name: "q1"}, {Label: "q", ScopeKey: "apps~x", Name: "q2"}}
	for _, v := range quiet {
		r.use(v, "apps/x").Release()
	}
	first := func() *resenc.Held { return nil }
	r.k.Fail = func(v resenc.View) error {
		if len(r.k.MountedUnder(r.MountDir("apps~x", ""))) < limit {
			return nil
		}
		if v.Name == "files" { // it is refused now, and before it can do anything about it the other one has made room
			once := first
			first = func() *resenc.Held { return nil }
			if h := once(); h != nil {
				t.Cleanup(h.Release)
			}
		}
		return errors.New("fusermount3: too many FUSE filesystems mounted; mount_max=N can be set in /etc/fuse.conf")
	}
	first = func() *resenc.Held { return r.use(db, "apps/x") }
	r.use(files, "apps/x").Release()
	if n := r.Count(); n != limit {
		t.Errorf("%d mounted, want the two that were asked for", n)
	}
}

// The views are counted as they are made and end, without a look at the
// system: how many are mounted now.
func TestMountsCounted(t *testing.T) {
	r := newRig(t)
	if n := r.Count(); n != 0 {
		t.Fatalf("before any: %d", n)
	}
	tables := resenc.TableReads()
	var held []*resenc.Held
	for _, name := range []string{"a", "b", "c", "c"} { // c twice: one view
		held = append(held, r.use(resenc.Volume{Label: name, ScopeKey: "apps~x", Name: name}, "apps/x"))
	}
	if n := r.Count(); n != 3 {
		t.Errorf("three made, one asked for twice: %d", n)
	}
	held[0].Drop()
	if n := r.Count(); n != 2 {
		t.Errorf("one ended: %d", n)
	}
	if n := resenc.TableReads() - tables; n != 0 {
		t.Errorf("the table of mounts was read %d times", n)
	}
	for _, h := range held[1:] {
		h.Release()
	}
}

// Drop closes at once what nobody else has; what somebody has stays as if he
// had only let go.
func TestDrop(t *testing.T) {
	r := newRig(t)
	r.use(db, "a backup").Drop()
	if r.Mounted("apps~x", "db") {
		t.Error("a backup's own mount stays")
	}
	b, h := r.use(db, "a backup"), r.use(db, "apps/x")
	if b.Drop(); !r.Mounted("apps~x", "db") {
		t.Error("it is closed under somebody who has it")
	}
	if h.Release(); !r.Mounted("apps~x", "db") {
		t.Error("it is closed as he lets go")
	}
	if r.CloseIdle(r.later(time.Hour)); r.Mounted("apps~x", "db") {
		t.Error("it never closes")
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

// A gocryptfs that takes its time to end, once nobody has its view, is nobody's
// use: no error in the log, no count. An act touches nothing before it is gone
// and says why, and the next mount comes after it.
func TestASlowEnd(t *testing.T) {
	t.Cleanup(resenc.SetGraces(0, 0)) // (put back after the Manager's end, which would wait, too)
	r := newRig(t)
	r.k.Lingers = time.Hour // longer than anybody waits
	r.use(db, "apps/x").Release()
	if got := r.CloseIdle(r.later(time.Hour)); len(got) != 1 || r.Lost() != 0 {
		t.Errorf("closed %v, Lost() = %d", got, r.Lost())
	}
	if _, err := r.Exclude([]string{"apps~x"}, "a reset", 0); err == nil || !strings.Contains(err.Error(), "hasn't ended yet, so nothing was touched") {
		t.Errorf("an act beside it: %v", err)
	}
	r.use(db, "apps/x").Release()
	if r.Lost() != 0 || r.k.Mounts() != 2 {
		t.Errorf("the next mount: Lost() = %d after %d mounts", r.Lost(), r.k.Mounts())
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
	// one that somebody makes between the two looks is a yes
	r.OnStep(func(at string) {
		if at == "made: no settings yet" {
			r.use(resenc.Volume{Label: "apps~x/new", ScopeKey: "apps~x", Name: "new"}, "apps/x").Release()
		}
	})
	if made, err := r.Made("apps~x", "new"); !made || err != nil {
		t.Errorf("made while it is asked: made %v, %v", made, err)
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
