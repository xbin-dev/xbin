package runner

// engine.go — the runner's seam. A generation transition has five effects:
// build the code, start a process, wait for it to answer, stop a process, and
// read the clock; a failed start's retry waits on a timer (retry.go). buildAndStart, Ensure, Track, the crash watch, the reaper,
// Stop and StopAll reach them only through the methods below. Every shipped
// runner has a nil engine, which means today's methods, so the seam adds no
// behaviour; the state-machine tests inject a fake engine and a fake clock
// (fake_engine_test.go).

import (
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// engine replaces the runner's effects. A nil engine, or a nil function in
// one, means today's method (named beside each field); linger alone is what it says.
type engine struct {
	build   func(c *registry.Component) (bin string, err error)                 // r.build
	start   func(c *registry.Component, bin string, gen int) (*instance, error) // r.startDeployment
	healthy func(c *registry.Component, inst *instance) error                   // waitHealthy(sockOfInst(inst), inst.waitCh, r.healthFor(c), r.waitingOnXbind(inst))
	setup   func(c *registry.Component, upper string) error                     // r.runSetup
	stop    func(inst *instance, deadline time.Duration)                        // r.stop
	now     func() time.Time                                                    // time.Now
	after   func(d time.Duration, f func()) (stop func() bool)                  // time.AfterFunc(d, f).Stop
	linger  time.Duration                                                       // lingerFor; 0: a replaced version is stopped at once
}

// buildGen produces the runnable entry for c's next generation.
func (r *Runner) buildGen(c *registry.Component) (string, error) {
	if e := r.engine; e != nil && e.build != nil {
		return e.build(c)
	}
	return r.build(c)
}

// awaitHealthy waits until a started generation answers on its socket. One
// that couldn't live without the room it has beside old, the one it is to
// replace (nil: none), is refused (leafroom.go), and so is one whose volumes
// went while it started (stillHas).
func (r *Runner) awaitHealthy(c *registry.Component, inst, old *instance) error {
	var err error
	if e := r.engine; e != nil && e.healthy != nil {
		err = e.healthy(c, inst)
	} else {
		err = waitHealthy(sockOfInst(inst), inst.waitCh, r.healthFor(c), r.waitingOnXbind(inst))
	}
	if gone := stillHas(c, inst); gone != nil {
		return gone // whatever it answered, or died of
	}
	if err == nil {
		err = r.tooBig(c, inst, old)
	}
	return err
}

// stopGen terminates a generation: SIGTERM, then SIGKILL after deadline. It
// marks the generation retired before the signal, so a request that fails
// because of the stop already finds it retired (Gen.Retired). One that
// somebody else stops already (a swap drains it) isn't told a second time:
// many programs take that for "at once". It is waited for the same, and killed
// at this deadline, however long the other would have given it.
func (r *Runner) stopGen(inst *instance, deadline time.Duration) {
	told := inst.retired.Swap(true)
	defer inst.letNext() // together_room.go: it replaced nobody
	switch e := r.engine; {
	case told:
		r.awaitEnd(inst, deadline)
	case e != nil && e.stop != nil:
		if e.stop(inst, deadline); inst.waitCh == nil || !alive(inst) {
			r.live.forget(inst) // an engine's generation has no process whose end says so (live.go)
		}
	default:
		r.stop(inst, deadline)
	}
}

// afterFunc runs f once d has passed (a failed start's retry, retry.go);
// stop cancels it.
func (r *Runner) afterFunc(d time.Duration, f func()) (stop func() bool) {
	if e := r.engine; e != nil && e.after != nil {
		return e.after(d, f)
	}
	return time.AfterFunc(d, f).Stop
}

// now is the runner's clock: request stamps, idle reaping, crash windows.
func (r *Runner) now() time.Time {
	if e := r.engine; e != nil && e.now != nil {
		return e.now()
	}
	return time.Now()
}
