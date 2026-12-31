package runner

// volumes_storm_test.go: everything that starts or ends a version of a tile,
// all at once and in no order, over the stand-in volumes, which fail the test
// when a view goes from under a sandbox.

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
)

// volStorm is a tile with an instance of its own and one for each of three
// people. Everybody has a database of their own, and all share main's files.
type volStorm struct {
	*partWorld
	vs     *tileVolumes
	timers *fakeTimers

	now     sync.Mutex // guards the tile as it is saved
	c       *registry.Component
	files   []string
	sealed  bool
	seldom  int          // of a hundred volumes, how many can't be had
	pauses  atomic.Int32 // how often somebody stops them all for a change of mode…
	pausing sync.Mutex   // …one after the other
	served  atomic.Int32 // requests that got an instance
}

var stormPeople = []string{"user:ana", "user:bob", "user:eve"}

func newVolStorm(t *testing.T) *volStorm {
	w := newPartWorld(t, userGlobal, goMan)
	s := &volStorm{partWorld: w, c: w.c, files: []string{"db", "files"}, timers: &fakeTimers{}}
	s.vs = newTileVolumes(t, w.r.Root)
	s.vs.give(w.r)
	s.vs.sandboxes(w.r.engine, &w.f.ends)
	guests(w.r, w.f)
	w.r.engine.after = s.timers.after
	bound := w.r.engine.healthy
	w.r.engine.healthy = func(c *registry.Component, inst *instance) error {
		err := bound(c, inst)
		s.vs.mu.Lock()
		defer s.vs.mu.Unlock()
		if len(s.vs.binds[inst]) == 0 {
			return err // it has no files, or was stopped already
		}
		for other := range s.vs.binds {
			if other != inst && other.key == inst.key && (w.r.isVM(inst) || w.r.isVM(other)) {
				t.Errorf("g%d and g%d of %s run side by side on the same files, one of them a guest", inst.gen, other.gen, fakeKey(c))
			}
		}
		return err
	}
	env := func() (env []string) {
		s.now.Lock()
		defer s.now.Unlock()
		for _, name := range s.files {
			env = append(env, "XBIN_RES_"+strings.ToUpper(name)+"="+s.vs.view("workspace", name))
		}
		return env
	}
	w.r.EnvForComponent = func(*registry.Component) []string { return env() }
	w.r.PartitionEnv = func(*registry.Component, string, string) []string { return env() }
	s.vs.behind = func(v *registry.Component, _ string) map[string]ResBind {
		if v.Partition == "" {
			return nil
		}
		return map[string]ResBind{s.vs.view("workspace", "db"): {Src: s.vs.view(".partitions/workspace/main/"+fakePkey(v.Partition)+"/fs", "db")}}
	}
	s.vs.refuse = func(string) error {
		s.now.Lock()
		defer s.now.Unlock()
		if s.sealed || rand.IntN(100) < s.seldom {
			return errors.New("gocryptfs said no")
		}
		return nil
	}
	// As the broker does it: whoever has a view in the mode of before is
	// stopped once somebody wants it in the new one.
	hold := w.r.HoldVolumes
	w.r.HoldVolumes = func(v *registry.Component, dep, part, who string, wait time.Duration) (*VolumeHold, error) {
		for end := time.Now().Add(wait); ; {
			h, err := hold(v, dep, part, who, min(wait, 20*time.Millisecond))
			in := (*resenc.InUseError)(nil)
			if !errors.As(err, &in) || !slices.ContainsFunc(in.By, func(by string) bool { return by != who }) {
				return h, err
			}
			s.pauses.Add(1)
			go s.pause()
			if !time.Now().Before(end) {
				return h, err
			}
		}
	}
	return s
}

func (s *volStorm) pause() {
	defer s.pauses.Add(-1)
	s.pausing.Lock()
	defer s.pausing.Unlock()
	s.r.Stop("apps/x")
	s.r.StopPartitions("apps/x")
}

func (s *volStorm) tile() *registry.Component { s.now.Lock(); defer s.now.Unlock(); return s.c }

func (s *volStorm) save(man registry.Manifest, files []string) {
	s.now.Lock()
	c := *s.c
	c.Manifest = man
	s.c, s.files = &c, files
	saved(s.t, s.r, &c)
	s.now.Unlock()
	s.r.Changed(&c)
}

// request is one for part's instance ("": the tile's own).
func (s *volStorm) request(part string) {
	var err error
	if part == "" {
		_, err = s.r.Ensure(s.t.Context(), s.tile())
	} else {
		_, err = s.r.EnsurePartition(s.t.Context(), s.tile(), "main", part, StartInteractive)
	}
	if err == nil {
		s.served.Add(1)
	}
}

// die ends one that runs, as a crash does.
func (s *volStorm) die(rng *rand.Rand) {
	var runs []*instance
	for _, st := range append(s.r.allStates(""), s.r.partStates("")...) {
		st.mu.Lock()
		if st.cur != nil {
			runs = append(runs, st.cur)
		}
		st.mu.Unlock()
	}
	if len(runs) == 0 {
		return
	}
	inst := runs[rng.IntN(len(runs))]
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if g := s.f.gens[inst]; !g.closed {
		g.closed = true
		s.f.end(inst)
	}
}

// reset takes all of the tile's volumes for itself, once it is stopped.
func (s *volStorm) reset() {
	s.r.Stop("apps/x")
	s.r.StopPartitions("apps/x")
	done, err := s.vs.m.Exclude([]string{"workspace", ".partitions/workspace"}, "a reset", 0)
	if err != nil {
		if !errors.Is(err, resenc.ErrInUse) && !errors.Is(err, resenc.ErrAct) {
			s.t.Errorf("a reset: %v", err)
		}
		return // somebody asked for it again since
	}
	defer done()
	s.vs.mu.Lock()
	defer s.vs.mu.Unlock()
	for inst := range s.vs.binds {
		s.t.Errorf("a reset has the volumes, and g%d of %s runs on them", inst.gen, inst.key)
	}
}

// seal is the vault's: nothing may run, what runs is stopped, and then every
// view goes, whoever has it.
func (s *volStorm) seal(on bool) {
	s.now.Lock()
	s.sealed = on
	s.now.Unlock()
	s.f.seal("apps/x", on)
	s.partWorld.mu.Lock()
	for _, p := range stormPeople {
		s.denied[p] = on
	}
	s.partWorld.mu.Unlock()
	if on {
		s.vs.k.Sealing(true)
		s.r.Stop("apps/x")
		s.r.StopPartitions("apps/x")
		if err := s.vs.m.UnmountAll(); err != nil {
			s.t.Errorf("a seal: %v", err)
		}
		s.vs.k.Sealing(false)
	}
}

func TestVolumesInAStorm(t *testing.T) {
	for _, tc := range []struct {
		name  string
		harsh bool // the vault is sealed, and gocryptfs die
	}{{"starts and ends", false}, {"seals and deaths", true}} {
		t.Run(tc.name, func(t *testing.T) {
			s := newVolStorm(t)
			s.vs.mortal = tc.harsh
			seed := rand.Uint64()
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("the seed: %d", seed)
				}
			})
			var all sync.WaitGroup
			for w := range uint64(8) {
				all.Go(func() {
					rng := rand.New(rand.NewPCG(seed, w))
					for range 120 {
						s.step(rng, w == 0 && tc.harsh)
					}
				})
			}
			all.Wait()
			t.Logf("%d requests served, %d mounts", s.served.Load(), s.vs.k.Mounts())
			if s.served.Load() == 0 {
				t.Error("no request was served")
			}
			waitFor(t, "the rebuilds to end", func() bool {
				busy, _ := s.r.Activity()
				b := &s.r.parts.builds // people's
				b.mu.Lock()
				defer b.mu.Unlock()
				return !busy && b.waves["apps/x"] == 0
			})
			waitFor(t, "the pauses to end", func() bool { return s.pauses.Load() == 0 })
			s.r.Stop("apps/x")
			s.r.StopPartitions("apps/x")
			// a version that was being spawned as it was stopped ends a moment later
			if done, err := s.vs.m.Exclude([]string{"workspace", ".partitions/workspace"}, "a reset", 10*time.Second); err != nil {
				t.Errorf("a reset at the end: %v", err)
			} else {
				done()
			}
			s.settleParts()
			s.vs.nobody()
		})
	}
}

// step is one thing that somebody does. seals: this one may seal the vault.
func (s *volStorm) step(rng *rand.Rand, seals bool) {
	any := func(of ...string) string { return of[rng.IntN(len(of))] }
	switch n := rng.IntN(100); {
	case n < 40:
		s.request(any("", "user:ana", "user:bob", "user:eve"))
	case n < 52:
		man := goMan
		if rng.IntN(2) == 0 {
			man = vmMan
		}
		s.save(man, [][]string{{"db"}, {"db", "files"}, {"files"}, nil}[rng.IntN(4)])
	case n < 58:
		s.die(rng)
	case n < 63:
		s.f.advance(time.Hour)
		s.r.reapOnce()
	case n < 68:
		s.r.StopPartition("apps/x", "main", any(stormPeople...))
	case n < 72:
		s.r.StopAsked("apps/x", "main")
	case n < 76: // cap:containers is granted or taken
		s.vs.mu.Lock()
		s.vs.single = !s.vs.single
		s.vs.mu.Unlock()
		s.r.ChangedTile(s.tile())
	case n < 82:
		s.vs.m.CloseIdle(time.Now().Add(time.Hour))
	case n < 87:
		s.reset()
	case n < 90:
		s.now.Lock()
		s.seldom = rng.IntN(2) * 30
		s.now.Unlock()
	case n < 96 || !seals:
		if live := s.timers.live(); len(live) > 0 {
			s.timers.fire(s.f, live[rng.IntN(len(live))])
		}
	case n < 98:
		s.seal(true)
		s.seal(false)
	default:
		s.vs.k.Die(s.vs.view("workspace", any("db", "files")))
	}
}
