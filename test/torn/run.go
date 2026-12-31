package main

// A run: record the workloads, make the states, have them judged, count.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// task is a workload with a setting.
type task struct {
	w   *workload
	set setting
}

func (t task) String() string { return t.w.name + ", " + t.set.String() }

// options of a run.
type options struct {
	prog, old *program
	kind      helperKind
	jobs      int    // so many states at once
	most      int    // states of one task, about
	mixes     int    // random mixtures at each moment
	seed      uint64 // for them
	again     int    // of each task so many states get a second cut, during the recovery
	oldEvery  int    // every so many-th state is given to the old program too
	compare   bool   // what is refused, the old program mustn't have right
	keep      string // a folder for the bad ones
	keepEach  int    // so many of each kind and task
	dir       string // for our files

	round int
	mu    sync.Mutex
	kept  map[string]int // kind and task -> how many were kept
}

// outcome is a judged state.
type outcome struct {
	v      verdict
	kind   string // of the cut
	broken string
	how    string
	kept   string   // the folder it was kept in
	held   []string // what its databases were found to hold
}

// result is what came of a task.
type result struct {
	task
	from  *start // where it begins: with a state of another task
	after string // that state, in words
	outs  []outcome
	steps []stepSyncs
	err   error

	useless   error // the old program was to go on from there, and couldn't
	encrypted bool

	// the state it begins with was right, and still its database can't be used
	unusable func(error) (outcome, error)

	states []*state
	cut    *cutter
}

// job is one state on its way to a worker.
type job struct {
	c   *cutter
	s   *state
	res *result
	n   int
	wg  *sync.WaitGroup
}

// run judges all tasks, then cuts again in the middle of the recovery from
// some of the states of those that allow it.
func run(o *options, tasks []task) ([]*result, error) {
	results := make([]*result, len(tasks))
	for i, t := range tasks {
		results[i] = &result{task: t}
	}
	if err := o.judgeAll(results, o.most); err != nil || o.again == 0 {
		return results, err
	}
	var again []*result
	for _, r := range results {
		if r.err == nil && !r.set.shaky() {
			more, err := o.again2(r)
			if err != nil {
				return results, err
			}
			again = append(again, more...)
		}
	}
	err := o.judgeAll(again, o.most/4)
	return append(results, again...), err
}

// allGone: nothing that a run started is running any more. We are the first
// process of the namespace, so every process in it would be ours.
func allGone() error {
	for i := 0; ; i++ {
		var ws syscall.WaitStatus
		switch pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil); {
		case err == syscall.ECHILD:
			return nil
		case pid > 0:
		case i == 200:
			return errors.New("something that was started is still running: a mistake in this test")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// again2 makes tasks of some states of r that were found right: preferably
// of those in which something can't be read, for there the program has most
// to do before it can serve them. Some of those in which the program has a
// file of its own go to the old one, which knows nothing of that.
func (o *options) again2(r *result) (out []*result, err error) {
	var torn, whole, own []int
	for i := range r.outs {
		switch v := &r.outs[i]; {
		case v.v.kind != right || r.states[i].half:
		case v.broken == "nothing" || v.broken == "":
			whole = append(whole, i)
		default:
			torn = append(torn, i)
		}
		if v := &r.outs[i]; v.v.kind == right && !r.states[i].half && slices.ContainsFunc(r.states[i].files, func(f stateFile) bool { return r.cut.roles[f.num].part == "program" && f.size > 0 }) {
			own = append(own, i)
		}
	}
	pick := func(from []int, n int) (some []int) {
		for i := range min(n, len(from)) {
			some = append(some, from[i*len(from)/min(n, len(from))])
		}
		return some
	}
	type choice struct {
		w     *workload
		state int
	}
	var chosen []choice
	choose := func(w *workload, states []int) {
		for _, i := range states {
			chosen = append(chosen, choice{w, i})
		}
	}
	second := pick(torn, o.again*3/4+1)
	second = append(second, pick(whole, o.again-len(second))...)
	for i, n := range second {
		choose([]*workload{reopen, reopenAtOnce}[i%2], []int{n})
	}
	if o.old != nil && o.prog != nil && o.old.bin != o.prog.bin {
		choose(goBack, pick(own, o.again))
		choose(goBackAtOnce, pick(own, (o.again+2)/3))
	}
	for _, c := range chosen {
		i := c.state
		st := &start{files: r.states[i].files}
		for n, d := range r.cut.r.dbs {
			at := -1
			for k, b := range d.bounds { // the last with this content: they are the same to everybody
				if b.Content == r.outs[i].held[n] && k <= r.states[i].allow[n].Hi {
					at = k
				}
			}
			if at < 0 {
				return nil, fmt.Errorf("%v: a right state holds what nobody knows", r.task)
			}
			may, seen := r.states[i].allow[n], true
			if c.w == goBack || c.w == goBackAtOnce {
				may, seen = span{min(at, r.states[i].safe[n]), at}, false // see goBack
			}
			db, err := d.at(at, may, seen)
			if err != nil {
				return nil, err
			}
			st.dbs = append(st.dbs, db)
		}
		unusable := func(err error) (outcome, error) {
			o1 := outcome{v: verdict{kind: refused, where: "used again", text: err.Error()}, kind: r.states[i].kind, broken: r.outs[i].broken, how: r.states[i].how}
			if o.keep == "" {
				return o1, nil
			}
			var err2 error
			o1.kept, err2 = o.keepOne(job{c: r.cut, s: r.states[i], res: r, n: i}, r.cut.expects(r.states[i]), &o1, nil)
			return o1, err2
		}
		out = append(out, &result{unusable: unusable, task: task{c.w, r.set}, from: st, after: fmt.Sprintf("%v, %s", r.task, r.states[i].how)})
	}
	return out, nil
}

// judgeAll records each of the tasks, makes about most states of it and has
// them judged, jobs at once.
func (o *options) judgeAll(results []*result, most int) error {
	o.round++
	jobs := make(chan job, 4*o.jobs)
	var workers sync.WaitGroup
	var bad atomic.Pointer[error]
	for i := range o.jobs {
		workers.Add(1)
		go func() {
			defer workers.Done()
			dir := filepath.Join(o.dir, fmt.Sprintf("w%d-%d", o.round, i))
			if err := os.Mkdir(dir, 0o700); err != nil {
				bad.CompareAndSwap(nil, &err)
			}
			w := &worker{dir: dir, prog: o.prog, old: o.old, compare: o.compare, kind: o.kind}
			for j := range jobs {
				if bad.Load() == nil {
					if err := o.judge(w, j); err != nil {
						bad.CompareAndSwap(nil, &err)
					}
				}
				j.wg.Done()
			}
			if w.h != nil {
				w.h.stop()
			}
		}()
	}
	var recorders sync.WaitGroup
	room := make(chan bool, max(1, min(o.jobs, 48)))
	for i, res := range results {
		recorders.Add(1)
		go func() {
			defer recorders.Done()
			room <- true
			js, err := o.prepare(res, most, filepath.Join(o.dir, fmt.Sprintf("r%d-%d", o.round, i)))
			<-room
			if err != nil {
				res.err = err
				return
			}
			var wg sync.WaitGroup
			wg.Add(len(js))
			for _, j := range js {
				j.wg = &wg
				jobs <- j
			}
			wg.Wait()
			if o.again == 0 || res.from != nil {
				res.states, res.cut = nil, nil // let it go
			}
		}()
	}
	recorders.Wait()
	close(jobs)
	workers.Wait()
	if err := bad.Load(); err != nil {
		return *err
	}
	return nil
}

// prepare records a task and makes its states.
func (o *options) prepare(res *result, most int, dir string) ([]job, error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	prog, back := o.prog, res.w == goBack || res.w == goBackAtOnce
	if back {
		prog = o.old
	}
	r, err := record(prog, o.kind, res.w, res.set, dir, res.from)
	os.RemoveAll(dir)
	if f := (failure{}); res.from != nil && errors.As(err, &f) && !errors.Is(err, errStuck) {
		if back {
			res.useless = err // the old one can't open this state, so it changes nothing either
			return nil, nil
		}
		o1, err := res.unusable(f)
		res.outs = []outcome{o1}
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	res.encrypted = o.prog != nil
	c := &cutter{r: r, roles: r.rolesOf(), mixes: o.mixes, seed: o.seed ^ seedOf(res.String()+res.after), later: res.w == goBack || res.w == reopen}
	res.states, res.cut = c.make(most), c
	res.outs = make([]outcome, len(res.states))
	res.steps = c.syncs()
	js := make([]job, len(res.states))
	for i, s := range res.states {
		if res.after != "" {
			s.how = res.after + "; THEN " + s.how
		}
		js[i] = job{c: c, s: s, res: res, n: i}
	}
	return js, nil
}

// expects is what the state must hold.
func (c *cutter) expects(s *state) *expect {
	e := &expect{First: s.first, Last: s.last}
	for i, d := range c.r.dbs {
		told := 0
		for n, b := range d.bounds {
			if b.end <= s.first {
				told = n
			}
		}
		e.Databases = append(e.Databases, expectDB{Path: d.path, Set: d.set, Contents: d.bounds, Allow: s.allow[i], Told: told})
	}
	if len(c.r.other.Names) > 0 {
		e.Others = c.r.other
	}
	return e
}

func (o *options) judge(w *worker, j job) error {
	w.after = o.oldEvery > 0 && j.n%o.oldEvery == 0
	w.back = o.old != nil && o.prog != nil && o.old.bin != o.prog.bin && j.n%4 == 3
	w.itsOwn = j.res.w == goBack
	e := j.c.expects(j.s)
	var twins []map[string][]byte
	if o.prog != nil && e.shaky() {
		twins = j.c.plainly(j.s.files)
	}
	v, err := w.judge(j.s.files, e, twins)
	if err != nil {
		return fmt.Errorf("%v: %w", j.res.task, err)
	}
	out := outcome{v: v, kind: j.s.kind, how: j.s.how, held: slices.Clone(w.held)}
	if o.prog != nil {
		out.broken = strings.Join(j.c.broken(j.s.files), " and ")
	}
	if v.kind != right && o.keep != "" {
		if out.kept, err = o.keepOne(j, e, &out, twins); err != nil {
			return err
		}
	}
	j.res.outs[j.n] = out
	return nil
}

// keepOne keeps a bad state, if it is among the first of its kind.
func (o *options) keepOne(j job, e *expect, out *outcome, twins []map[string][]byte) (string, error) {
	k := j.res.String() + out.v.kind + out.v.where
	o.mu.Lock()
	if o.kept == nil {
		o.kept = map[string]int{}
	}
	o.kept[k]++
	o.kept[""]++
	n, all := o.kept[k], o.kept[""]
	o.mu.Unlock()
	if n > o.keepEach {
		return "", nil
	}
	prog := "no encryption"
	if o.prog != nil {
		prog = o.prog.bin
	}
	return keepState(o.keep, all, j.s.files, &kept{Task: j.res.String(), How: j.s.how, Broken: out.broken, Verdict: out.v.String(), Said: out.v.said, Program: prog, Expect: *e, Plain: twins})
}

// oldSyncs records the tasks once more with the old program, for the number
// of its syncs.
func (o *options) oldSyncs(tasks []task) (map[string][]stepSyncs, error) {
	if o.prog == nil || o.old == nil || o.old.bin == o.prog.bin {
		return nil, nil
	}
	out := map[string][]stepSyncs{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var bad error
	for i, t := range tasks {
		if t.set.Page != plainBlock {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			dir := filepath.Join(o.dir, fmt.Sprintf("o%d", i))
			err := os.Mkdir(dir, 0o700)
			var r *recording
			if err == nil {
				r, err = record(o.old, o.kind, t.w, t.set, dir, nil)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				bad = fmt.Errorf("the old program: %w", err)
				return
			}
			c := &cutter{r: r, roles: r.rolesOf()}
			out[t.String()] = c.syncs()
		}()
	}
	wg.Wait()
	return out, bad
}

// stepSyncs is how many syncs one step of a workload made, by what they
// were for.
type stepSyncs struct {
	what  string
	count map[string]int
}

func (c *cutter) syncs() []stepSyncs {
	var out []stepSyncs
	for _, s := range c.r.stmts {
		n := map[string]int{}
		for i := s.begin; i < s.end; i++ {
			switch o := &c.r.ops[i]; o.kind {
			case opSync, opSyncDir:
				n[c.roles[o.file].part]++
			case opSyncAll:
				n["everything"]++
			}
		}
		out = append(out, stepSyncs{s.what, n})
	}
	return out
}
