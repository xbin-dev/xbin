package resenc_test

// storm_test.go: everybody who uses volumes, all at once, over the stand-in.
// The Manager is the real one. What must never be is looked for at every step
// it takes (Manager.Check), at the moment it happens (resenctest.Kernel), and
// by those who use the volumes themselves.

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

// jitter lets somebody else go first, now and then.
func jitter() {
	switch rand.IntN(6) {
	case 0:
		time.Sleep(time.Duration(rand.IntN(100)) * time.Microsecond)
	case 1, 2:
		runtime.Gosched()
	}
}

type storm struct {
	t       *testing.T
	m       *resenc.Manager
	k       *resenctest.Kernel
	sealed  atomic.Bool
	seals   atomic.Int64 // seals begun and seals over: odd while one is under way
	deaths  bool
	clock   atomic.Int64
	uses    atomic.Int64
	refused atomic.Int64
	modes   atomic.Int64 // of those refused, the ones for the other mode
	acts    atomic.Int64
	idled   atomic.Int64
	died    atomic.Int64

	mu    sync.Mutex
	wrong map[string]int
}

func (s *storm) bad(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong[fmt.Sprintf(format, a...)]++
}

// calm says whether h's view must still be there: a seal may take it from who
// has it, and in a storm with deaths its gocryptfs may have died. since is
// what seals was before h was asked for.
func (s *storm) calm(since int64, h *resenc.Held) bool {
	return since%2 == 0 && s.seals.Load() == since && !(s.deaths && h.Err() != nil)
}

var errStormSealed = errors.New("sealed")

func (s *storm) admit() error {
	if s.sealed.Load() {
		return errStormSealed
	}
	return nil
}

// use is Use, with what it may answer.
func (s *storm) use(v resenc.Volume, who string, wait time.Duration) *resenc.Held {
	h, err := s.m.Use(v, who, wait, s.admit)
	if err == nil {
		s.uses.Add(1)
		return h
	}
	s.refused.Add(1)
	var in *resenc.InUseError
	switch {
	case errors.Is(err, resenc.ErrOtherMode):
		s.modes.Add(1)
		if !errors.As(err, &in) || len(in.By) == 0 {
			s.bad("refused for the other mode, and nobody has it: %v", err)
		}
	case errors.Is(err, errStormSealed), errors.Is(err, resenc.ErrAct), errors.Is(err, resenc.ErrMeanwhile), strings.Contains(err.Error(), "said no"):
	case s.deaths && strings.HasSuffix(err.Error(), "its gocryptfs ended right after the mount"):
	default:
		s.bad("a use answered %v", err)
	}
	return nil
}

var stormVolumes = []resenc.Volume{
	{Label: "a/db", ScopeKey: "apps~a", Name: "db"},
	{Label: "a/files", ScopeKey: "apps~a", Name: "files"},
	{Label: "ab/db", ScopeKey: "apps~ab", Name: "db"},
	{Label: "a/u/db", ScopeKey: ".partitions/apps~a/main/u-1/fs", Name: "db"},
}

// backend is a version of a tile: it holds its volumes, binds them, writes,
// ends, and lets go.
func (s *storm) backend(modes bool) {
	since := s.seals.Load()
	vs := []resenc.Volume{stormVolumes[rand.IntN(len(stormVolumes))]}
	if rand.IntN(3) == 0 {
		vs = append(vs, stormVolumes[rand.IntN(len(stormVolumes))])
	}
	single := modes && rand.IntN(4) == 0
	var held []*resenc.Held
	var binds []*resenctest.Bind
	for _, v := range vs {
		v.SingleTenant = single
		h := s.use(v, "a backend", time.Duration(rand.IntN(3))*10*time.Millisecond)
		if h == nil {
			break
		}
		held = append(held, h)
	}
	if len(held) == len(vs) {
		for _, h := range held {
			jitter()
			b, err := s.k.Bind(h.Dir)
			if err != nil {
				if s.calm(since, h) {
					s.bad("a backend's bind: %v", strings.TrimPrefix(err.Error(), h.Dir))
				}
				break
			}
			binds = append(binds, b)
			if h.Err() != nil { // it can be the view of somebody who came after a seal
				break
			}
			if b.SingleTenant() != single {
				s.bad("a backend has a view in the other mode")
			}
		}
		for range 3 {
			jitter()
			for i, b := range binds {
				if err := b.Write(); err != nil && s.calm(since, held[i]) {
					s.bad("a backend's write: %v", err)
				}
			}
		}
	}
	for _, b := range binds {
		b.Close()
	}
	for _, h := range held {
		h.Release()
		h.Release()
	}
}

// request writes and reads a file by itself, as a blob request does.
func (s *storm) request() {
	since := s.seals.Load()
	v := stormVolumes[rand.IntN(len(stormVolumes))]
	v.AsMounted = true
	h := s.use(v, "a download", 0)
	if h == nil {
		return
	}
	if rand.IntN(4) == 0 {
		defer h.Drop()
	} else {
		defer h.Release()
	}
	root, err := h.Root()
	if err != nil {
		if s.calm(since, h) {
			s.bad("a request can't open the view: %v", err)
		}
		return
	}
	defer root.Close()
	closed, err := s.k.OpenFile(h.Dir)
	if err != nil {
		if s.calm(since, h) {
			s.bad("a request's file: in the bare folder")
		}
		return
	}
	defer closed()
	f, err := root.OpenFile("f", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		if s.calm(since, h) {
			s.bad("a request's write: %v", err)
		}
		return
	}
	jitter()
	_ = f.Close()
}

// act takes a tile's volumes for itself and, now and then, removes them.
func (s *storm) act() {
	folder := []string{"apps~a", "apps~ab/db", ".partitions/apps~a"}[rand.IntN(3)]
	done, err := s.m.Exclude([]string{folder}, "a reset", time.Duration(rand.IntN(3))*10*time.Millisecond)
	s.acts.Add(1)
	if err != nil {
		if !errors.Is(err, resenc.ErrInUse) && !errors.Is(err, resenc.ErrAct) {
			s.bad("an act answered %v", err)
		}
		return
	}
	defer done()
	for _, v := range stormVolumes {
		if key := v.ScopeKey + "/" + v.Name; key == folder || strings.HasPrefix(key, folder+"/") {
			jitter()
			cipher := s.m.CipherDir(v.ScopeKey, v.Name)
			if s.k.Serves(cipher) || s.m.Mounted(v.ScopeKey, v.Name) {
				s.bad("an act has the ciphertext, and somebody serves it")
			}
			if rand.IntN(5) == 0 {
				_ = os.RemoveAll(cipher)
			}
		}
	}
	jitter()
}

func (s *storm) seal() {
	s.seals.Add(1)
	s.sealed.Store(true) // the vault first, then the views
	s.k.Sealing(true)
	if err := s.m.UnmountAll(); err != nil {
		s.bad("a seal: %v", err)
	}
	for _, v := range stormVolumes {
		if s.m.Mounted(v.ScopeKey, v.Name) || s.k.Serves(s.m.CipherDir(v.ScopeKey, v.Name)) {
			s.bad("mounted or served after a seal has answered")
		}
	}
	s.k.Sealing(false)
	s.sealed.Store(false)
	s.seals.Add(1)
}

func (s *storm) String() string {
	return fmt.Sprintf("%d uses in %d mounts, %d refused (%d for the mode), %d closed for idleness, %d acts, %d seals, %d deaths", s.uses.Load(), s.k.Mounts(), s.refused.Load(), s.modes.Load(), s.idled.Load(), s.acts.Load(), s.seals.Load()/2, s.died.Load())
}

// runStorm lets everybody loose until at least uses volumes were had, and
// enough of everything else happened beside them. It is not over sooner on a
// machine that is busy with something else.
func runStorm(t *testing.T, uses int64, modes, seals, deaths bool) *storm {
	k := resenctest.NewKernel(t)
	s := &storm{t: t, k: k, deaths: deaths, wrong: map[string]int{}}
	root := t.TempDir()
	s.m = resenc.NewOn(root, k, func(label string) ([]byte, error) {
		if s.sealed.Load() {
			return nil, errStormSealed
		}
		return derive(label)
	})
	k.Fail = func(resenc.View) error {
		jitter()
		if rand.IntN(12) == 0 {
			return errors.New("gocryptfs said no")
		}
		return nil
	}
	start := time.Now()
	s.m.SetClock(func() time.Time { return start.Add(time.Duration(s.clock.Add(1)) * time.Second) }) // a failure stands for five looks at it
	s.m.OnStep(func(string) {
		for _, w := range s.m.Check() {
			s.bad("%s", w)
		}
		jitter()
	})
	enough := func() bool {
		return s.uses.Load() >= uses && s.idled.Load() >= uses/100 && s.acts.Load() >= uses/20 &&
			(!modes || s.modes.Load() >= uses/100) && (!seals || s.seals.Load() >= uses/100) && (!deaths || s.died.Load() >= uses/100)
	}
	var wg sync.WaitGroup
	loop := func(f func()) {
		wg.Go(func() {
			for !enough() {
				f()
				jitter()
			}
		})
	}
	for range 6 {
		loop(func() { s.backend(modes) })
	}
	for range 3 {
		loop(s.request)
	}
	loop(s.act)
	loop(func() { s.idled.Add(int64(len(s.m.CloseIdle(start.Add(1e6 * time.Hour))))) })
	nowAndThen := func(f func()) { // once in so many uses, however long those take
		loop(func() {
			for since := s.uses.Load(); s.uses.Load() < since+20 && !enough(); {
				time.Sleep(100 * time.Microsecond)
			}
			f()
		})
	}
	if seals {
		nowAndThen(s.seal)
	}
	if deaths {
		nowAndThen(func() {
			v := stormVolumes[rand.IntN(len(stormVolumes))]
			if k.Die(s.m.MountDir(v.ScopeKey, v.Name)) {
				s.died.Add(1)
			}
		})
	}
	wg.Wait()
	k.Fail = nil
	s.m.CloseIdle(start.Add(1e6 * time.Hour))
	if left := s.m.Holders(); len(left) > 0 {
		s.bad("when all have gone, some still have a volume: %v", left)
	}
	for _, v := range stormVolumes {
		if s.m.Mounted(v.ScopeKey, v.Name) || k.Serves(s.m.CipherDir(v.ScopeKey, v.Name)) {
			s.bad("nobody has it, its time is over, and it is mounted or served")
		}
		if ents, _ := os.ReadDir(s.m.MountDir(v.ScopeKey, v.Name)); len(ents) > 0 {
			s.bad("plain files where a view was")
		}
	}
	if n := s.m.Lost(); n > 0 {
		s.bad("%d views were taken from somebody", n)
	}
	for _, w := range k.Wrong() {
		s.bad("%s", strings.ReplaceAll(w, root+string(filepath.Separator), ""))
	}
	t.Log(s)
	for w, n := range s.wrong {
		t.Errorf("%s (%d times)", w, n)
	}
	return s
}

// The protocol under everybody at once: without seals, a gocryptfs takes its
// time to end and is waited for; with them, whoever has a view may lose it.
// XBIN_STORM_USES sets how many uses each storm has.
func TestStorm(t *testing.T) {
	uses := int64(3000)
	if n := os.Getenv("XBIN_STORM_USES"); n != "" {
		if _, err := fmt.Sscan(n, &uses); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name                 string
		modes, seals, deaths bool
	}{{"uses, acts, idle passes", false, false, false}, {"and changes of mode", true, false, false}, {"and seals", true, true, false}, {"and deaths", true, true, true}} {
		t.Run(c.name, func(t *testing.T) {
			if c.seals {
				defer resenc.SetGraces(0, 0)() // who has a bind when a seal comes keeps it
			}
			runStorm(t, uses, c.modes, c.seals, c.deaths)
		})
	}
}
