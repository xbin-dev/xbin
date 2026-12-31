package runner

// volumes.go: a version of a backend has its volumes for as long as it runs.
// Each file resource (filesystem, sqlite) is an encrypted volume, mounted
// while somebody has it (internal/resenc). Nobody can see from outside whether
// a sandbox uses one, so each version says so itself:
//
//   - It takes its volumes once it is built, before the version it replaces is
//     touched (makeWay). If it can't have them, that one goes on.
//   - Its sandbox shows what it has and nothing else (dataBinds, binds.go).
//   - It lets go when its last process is gone, and only then does whoever
//     waits for its end go on (instance.over): mostly he waits because he
//     wants the volumes.
//
// Two versions of a tile have a volume side by side, as every swap needs. Two
// things keep them apart, and then the old one ends first: guests don't agree
// on what is in a file, and a view has one mode at a time (takeVolumes).
//
// That a version can't have its volumes now says nothing about its code, and
// tends to pass (notHad).

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// VolumeHold is what one version of a backend has of its tile's file
// resources. nil is a version without any.
type VolumeHold struct {
	// Binds says what is behind each folder that the version's env names, by
	// that folder: a filesystem's own value, or the folder of a sqlite file.
	// Every deployment and every person is told the same folder, and has a
	// volume of their own behind it. A resource that is left out has an entry
	// as well (ResBind.Omit).
	Binds map[string]ResBind
	// Held are the volumes behind them, mounted. A bind of anything else is
	// refused.
	Held []*resenc.Held
}

// Release lets the volumes go. Once is enough, more do no harm.
func (h *VolumeHold) Release() {
	if h != nil {
		for _, v := range h.Held {
			v.Release()
		}
	}
}

// Err says why a volume isn't there any more; nil while all are.
func (h *VolumeHold) Err() error {
	if h != nil {
		for _, v := range h.Held {
			if err := v.Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

// at is the volume of h whose view is at dir; nil: none is.
func (h *VolumeHold) at(dir string) *resenc.Held {
	if h != nil {
		for _, v := range h.Held {
			if v.Dir == dir {
				return v
			}
		}
	}
	return nil
}

// VolumeHooks are installed by the data plane.
type VolumeHooks struct {
	// HoldVolumes has the volumes of the file resources that a version of view
	// v gets, deployment dep's or those of partition part, mounted for who
	// until the answer is released. It is called with none of the runner's
	// locks held, and may take a while: each mount takes its time and its turn.
	//
	// Where a view is up in the mode that v doesn't want and somebody has it,
	// that is waited for, for wait at most. If nothing else is in the way
	// then, the error wraps one resenc.InUseError that names everybody.
	//
	// The error is for people and complete: "component apps/x is held: it uses
	// the encrypted resource …, and …". It leaves nothing held. nil: no version
	// has a file resource, and one whose env names one doesn't start.
	HoldVolumes func(v *registry.Component, dep, part, who string, wait time.Duration) (*VolumeHold, error)
}

// ErrHeld marks why a version doesn't start: it can't have its volumes now.
//
//   - Something serves: it goes on, the reason is shown beside it, and the
//     start is tried again by itself for as long as it takes (retry.go).
//   - Nothing serves: the tile isn't failed, there is no build-error, and
//     nobody has to save it to have it back. Its next request tries again, and
//     so does xbind for one that is to stay up.
var ErrHeld = errors.New("it can't have its volumes now")

// notHad is such a reason, in its own words alone.
type notHad struct{ error }

func (e notHad) Unwrap() error        { return e.error }
func (e notHad) Is(target error) bool { return target == ErrHeld }

func isNotHad(err error) bool { return errors.Is(err, ErrHeld) }

// modeWait is how long a start waits for others to let go of a view that is
// up in the other mode: whoever changed the mode stops them.
const modeWait = 10 * time.Second

// holder names a version among those who have a volume, for whoever waits for
// it or is refused: apps/x, apps/x (dev), apps/x of ada.
func holder(c *registry.Component, dep string) string {
	who := c.Path
	if dep != util.MainDeployment {
		who += " (" + dep + ")"
	}
	if person, ok := strings.CutPrefix(c.Partition, "user:"); ok {
		who += " of " + person
	}
	return who
}

// takeVolumes is HoldVolumes for a version of view v of deployment dep. before
// are the earlier ones of its own that still run (live.of). first says that
// those have to let go before it starts; with an error that is all there is in
// the way.
func (r *Runner) takeVolumes(v *registry.Component, dep string, before []*instance, wait time.Duration) (hold *VolumeHold, first bool, err error) {
	if r.HoldVolumes == nil {
		return nil, false, nil
	}
	who := holder(v, dep)
	if hold, err = r.HoldVolumes(v, dep, v.Partition, who, wait); err != nil {
		in := (*resenc.InUseError)(nil)
		onlyOwn := errors.As(err, &in) && in.OtherMode && !slices.ContainsFunc(in.By, func(by string) bool { return by != who })
		return nil, onlyOwn, notHad{err}
	}
	return hold, r.apart(v, before, hold), nil
}

// apart says whether a version of view v that has hold can't run beside those
// before it. Each guest sees the files through a cache of its own, a
// database's shared memory above all, and that agrees with nobody else's: not
// with another guest's, nor with an ordinary process on the host. (Asked of
// what it has, never of its binds: a volume a save has just added used to say
// "no files", and two guests ran on the first.)
func (r *Runner) apart(v *registry.Component, before []*instance, hold *VolumeHold) bool {
	return len(before) > 0 && hold != nil && len(hold.Held) > 0 && (r.wantsVM(v) || slices.ContainsFunc(before, r.isVM))
}

// way is what the next version of a state starts with (makeWay).
type way struct {
	hold  *VolumeHold
	gen   int
	old   *instance // serves until the next one takes over; nil: nothing does
	ended *instance // served, and had to end first; nil: nothing
}

// makeWay makes ready what the next version of s, of view v, starts with,
// before the one that serves is touched. Where the two can't run side by side
// that one ends here, for cause; waits is called before that is waited for. An
// error leaves nothing held, and way.ended says whether something was ended
// all the same.
func (r *Runner) makeWay(s *state, v *registry.Component, cause string, waits func()) (w way, err error) {
	// its setup script can take minutes, and whoever wants a volume meanwhile
	// would wait for it
	if err := r.setupFirst(v); err != nil {
		return w, err
	}
	before, wait := r.live.of(s.key()), modeWait
	if len(before) > 0 {
		wait = 0 // it is one of these who has it, or that is found out at once
	}
	var first bool
	if w.hold, first, err = r.takeVolumes(v, s.dep, before, wait); first {
		waits()
		s.mu.Lock()
		w.ended = s.setCurLocked(nil)
		s.mu.Unlock()
		if w.ended != nil {
			r.histStopped(s, cause) // hist.go (D386)
		}
		if err == nil {
			if r.endAll(before, drainDeadline); slices.ContainsFunc(before, alive) {
				w.hold.Release()
				w.hold, err = nil, notHad{fmt.Errorf("component %s is held: its version before can't be ended (xbind's log says why)", v.Path)}
			}
		} else { // nothing serves meanwhile, and nothing starts before they are gone
			r.endAll(before, stopWait)
			r.live.letLooseGo(s.comp)
			w.hold, _, err = r.takeVolumes(v, s.dep, nil, modeWait)
		}
	}
	if err != nil {
		return w, err
	}
	s.mu.Lock()
	w.gen, w.old = r.nextGen(s), s.cur
	s.mu.Unlock()
	return w, nil
}

// couldHave asks, before anything is built or said, whether the version of s
// that code would be could have its volumes now. A tile whose volume can't be
// mounted is asked for again and again: its window mustn't say each time that
// it is being built, nor anything be compiled for it.
func (r *Runner) couldHave(c *registry.Component, s *state, code Code) error {
	s.mu.Lock()
	gone := s.gone
	s.mu.Unlock()
	if gone || r.HoldVolumes == nil {
		return nil // (gone: its data may be, too, and a mount would make it anew)
	}
	v, err := r.viewOf(c, s.dep, code, "")
	if err != nil {
		return nil // whoever builds it says so
	}
	if s.pt != nil {
		v = partitionView(v, s.pt.part, s.pt.pkey)
	}
	before, wait := r.live.of(s.key()), modeWait
	if len(before) > 0 {
		wait = 0
	}
	hold, first, err := r.takeVolumes(v, s.dep, before, wait)
	hold.Release()
	if first {
		return nil
	}
	return err
}

// stillWaits is why s, whose newest version couldn't have its volumes, can't
// start it yet; nil: it is worth a try. The reason may be another by now, and
// a tile that may not run for the moment goes on waiting for its volumes.
func (r *Runner) stillWaits(c *registry.Component, s *state) error {
	may := s.pt == nil && r.shouldRun(s.comp, s.dep) || s.pt != nil && r.partitionCurrent(s) == nil
	code, err := r.recordCode(s.comp, s.dep)
	if may && err == nil {
		err = r.couldHave(c, s, code)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.notHad == nil: // somebody started it meanwhile
		return nil
	case !may:
		return s.notHad
	case isNotHad(err):
		s.notHad = err
		return err
	}
	return nil
}

// over is the last of inst's end. Its volumes go first: whoever goes on once
// waitCh is closed takes them for himself, or in the other mode, and would be
// refused because of somebody who is gone.
func (inst *instance) over() {
	inst.hold.Release()
	close(inst.waitCh)
}

// stillHas is an error if a volume of inst, a version of view c that has come
// up or died, went while it started: a seal takes every view. By now its
// sandbox has made its binds, and could have bound the view that somebody else
// had mounted since, in the other mode; it doesn't serve. (Where there was no
// view it hasn't started: dataBinds.)
func stillHas(c *registry.Component, inst *instance) error {
	if err := inst.hold.Err(); err != nil {
		return notHad{fmt.Errorf("component %s is held: %w", c.Path, err)}
	}
	return nil
}

// replaceBlind replaces each version whose volumes went from under it. A
// gocryptfs can die (the kernel ends one for want of memory), and whatever the
// version then reads or writes in its files is an error, though it runs and
// answers. The next one has them mounted anew and takes over as after a save.
// Where that doesn't start either, it is told of and tried again as ever; from
// here it is asked for once. The reaper looks, each minute.
func (r *Runner) replaceBlind() {
	for _, s := range append(r.allStates(""), r.partStates("")...) {
		s.mu.Lock()
		cur := s.cur
		if s.building || s.dirty || !s.retry.due.IsZero() || cur != nil && cur.blind {
			cur = nil
		}
		s.mu.Unlock()
		if cur == nil || cur.hold.Err() == nil {
			continue
		}
		c, ok := r.Reg.Component(s.comp)
		if !ok || !c.HasBackend() || !r.shouldRun(s.comp, s.dep) || s.pt != nil && r.partitionCurrent(s) != nil {
			continue // (a seal took them: who seals stops it)
		}
		s.mu.Lock()
		same := s.cur == cur && !s.building
		s.dirty, cur.blind = s.dirty || same, same
		s.mu.Unlock()
		if same {
			slog.Error("a backend's files went from under it: it is replaced by a version that has them mounted anew", "component", s.comp, "deployment", s.dep, "gen", cur.gen, "err", cur.hold.Err())
			r.background(func() { r.startNext(c, s) })
		}
	}
}

// looseHold is what a version had that ran without a sandbox (--isolate is
// off). Its end isn't that of everything it started: a worker it left behind
// would open its files by their path, find the bare folder and write there, in
// plain. So such volumes stay mounted when it ends or is replaced, and go once
// the tile's backend is stopped: who stops it wants them.
type looseHold struct {
	tile string
	inst *instance
	hold *VolumeHold
}

// keepLoose takes inst's volumes from it, for as long as that.
func (l *liveSet) keepLoose(tile string, inst *instance) {
	if inst.hold == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loose = append(l.loose, looseHold{tile, inst, inst.hold})
	inst.hold = nil
}

// letLooseGo lets go what tile's versions had that have ended.
func (l *liveSet) letLooseGo(tile string) {
	var gone []*VolumeHold
	l.mu.Lock()
	l.loose = slices.DeleteFunc(l.loose, func(h looseHold) bool {
		if h.tile != tile || alive(h.inst) {
			return false
		}
		gone = append(gone, h.hold)
		return true
	})
	l.mu.Unlock()
	for _, h := range gone {
		h.Release()
	}
}

// waitsLocked: err is all that is wrong, and nothing serves s: the tile hasn't
// failed, it waits for its volumes. The caller holds s.mu.
func (s *state) waitsLocked(err error) bool { return s.cur == nil && isNotHad(err) }

// wasWantedLocked: s has a version, or one is being built, or one was wanted
// and couldn't be built, or couldn't have its volumes. A change builds the next
// one then and not only at the next request, which a backend that is to stay up
// never gets. The caller holds s.mu.
func (s *state) wasWantedLocked() bool {
	return s.cur != nil || s.building || s.lastErr != nil || s.notHad != nil
}

// failedLocked keeps why the last build or start of s failed (nil: it didn't),
// for its status and for requests. That a version can't have its volumes is
// kept apart: no request is refused for it without a try. The caller holds
// s.mu.
func (s *state) failedLocked(err error) {
	if s.lastErr, s.notHad = err, nil; isNotHad(err) {
		s.lastErr, s.notHad = nil, err
	}
	if s.waitsLocked(err) {
		s.dirty = true
	}
}

// shownLocked is what the status of s says went wrong: its last failure, or
// why its newest version can't have its volumes, where that is somebody's
// concern: while an older one serves, or while xbind tries to start one that is
// to stay up. A tile that nobody asks for is idle and no more. The caller holds
// s.mu.
func (s *state) shownLocked() error {
	if s.lastErr == nil && (s.cur != nil || !s.retry.due.IsZero()) {
		return s.notHad
	}
	return s.lastErr
}
