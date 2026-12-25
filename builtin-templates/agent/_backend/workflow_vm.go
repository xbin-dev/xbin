// workflow_vm.go — the VM a workflow's script lives in (D411).
//
// The REPL's hardening (repl.go: no source maps, a stack bound, no host
// surface, the watchdog and its rendezvous) around an engine of its own: a
// script isn't a statement that returns but a function that waits, for hours
// perhaps, on what its agents answer. It runs in STRETCHES: the first until
// it waits for something, then one for each answer it is given. A stretch
// runs on one goroutine at a time, handed the VM by the pass
// (workflow_pass.go) and gone when it ends, so between two answers there is
// nothing but memory; the pass is one an actor's, so no two ever meet.
//
// What the script asks for is collected, not done: agent() calls, log lines
// and phases are read by the pass after the stretch. Nothing here knows the
// database, and the VM holds no file, no network and no token.
//
// A VM that was interrupted, or never returned, is never used again: the
// workflow has failed.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dlclark/regexp2"
	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

//go:embed workflow_prelude.js
var workflowPreludeJS string

// workflowStretch is how long a script may run between two waits;
// workflowGrace how much longer until a VM that didn't heed the interrupt is
// given up (vars: tests).
var (
	workflowStretch = 5 * time.Second
	workflowGrace   = replGraceSlack
)

const (
	workflowHuge      = 1 << 24 // entries (or characters) a built-in may make in one step
	workflowLogLine   = 500     // characters of a log line kept
	workflowLogTail   = 50      // lines kept
	workflowFlood     = 20000   // lines in one stretch: a loop that logs
	maxWorkflowsStuck = 4       // VMs given up before no more workflow starts
)

// vmMatchTimeout bounds one match of a regular expression that needs
// backtracking (a lookahead, a back reference: goja runs those with
// regexp2, everything else in linear time) in every VM of this process, the
// REPL's too: such a match heeds no interrupt, and one like /^(?=a)(a+)+$/
// would otherwise never return. One that takes longer finds nothing.
const vmMatchTimeout = 2 * time.Second

func init() { regexp2.DefaultMatchTimeout = vmMatchTimeout }

// workflowsStuck counts the VMs that never came back (a built-in that heeds
// no interrupt): each keeps its goroutine until it returns, if it does.
var workflowsStuck atomic.Int32

// workflowOpts are agent()'s options.
type workflowOpts struct {
	Label  string          `json:"label"`
	Phase  *string         `json:"phase"`
	Schema json.RawMessage `json:"schema"`
	Fork   bool            `json:"fork"`
	Model  string          `json:"model"`
	Effort string          `json:"effort"`
}

// workflowCall is one agent() call the script made: N counts them from 1,
// and since a script's every run asks the same things in the same order, N
// and Hash together are the call in every run of it.
type workflowCall struct {
	N      int
	Prompt string
	Opts   workflowOpts
	Label  string
	Phase  string
	Hash   string
	Line   int // the script's

	resolve, reject func(any) error
}

// workflowLimits are what a script is held to.
type workflowLimits struct {
	Agents int
	Budget int64 // 0: no limit
	MemMB  int
	// Check refuses what this conversation's agents can't be given (a fork,
	// a model): the script's own line gets the error.
	Check func(o workflowOpts) error
}

// workflowError is a script's failure: what, and on which line of it.
type workflowError struct {
	Msg  string
	Line int
}

func (e *workflowError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s (line %d)", e.Msg, e.Line)
	}
	return e.Msg
}

type workflowVM struct {
	vm     *goja.Runtime
	lim    workflowLimits
	spent  int64 // tokens of the agents whose answers it was given: budget.spent()
	asked  []*workflowCall
	n      int      // agent() calls so far
	logs   int      // log() lines so far, dropped ones included
	lines  []string // … since the pass last took them, the last workflowLogTail
	phases []string // entered since the pass last took them
	lost   []string // rejections nobody handles (yet), by order
	lostAt map[*goja.Promise]string
	inRun  atomic.Int32 // lines in this stretch: read by the watchdog

	ended  bool
	result string
	failed *workflowError
}

// errWorkflowStuck: the VM never came back from a stretch. It is another
// goroutine's from then on: nothing of it may be read.
var errWorkflowStuck = errors.New("the script ran without waiting for anything, and a built-in it was in heeded no stop")

// newWorkflowVM makes a script's VM and runs nothing of the script yet
// (start does). args is JSON, "" for none.
func newWorkflowVM(sc *workflowScript, args string, lim workflowLimits) (v *workflowVM, start func() error, err error) {
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps) // mandatory: repl.go newVM says why
	vm.SetMaxCallStackSize(replMaxStack)
	// The prelude takes the clock and chance away; these stand behind it.
	vm.SetTimeSource(func() time.Time { return time.Unix(0, 0) })
	vm.SetRandSource(func() float64 { return 0.5 })
	v = &workflowVM{vm: vm, lim: lim, lostAt: map[*goja.Promise]string{}}
	vm.SetPromiseRejectionTracker(v.rejection)

	host := vm.NewObject()
	for name, x := range map[string]any{
		"agent": v.jsAgent, "log": v.jsLog, "phase": v.jsPhase, "dropped": v.jsDropped,
		"done": v.jsDone, "failed": v.jsFailed,
		"spent": func(goja.FunctionCall) goja.Value { return vm.ToValue(v.spent) },
		"more":  func(goja.FunctionCall) goja.Value { return vm.ToValue(v.n < v.lim.Agents) },
		"items": maxWorkflowItems, "size": workflowHuge, "budget": lim.Budget,
	} {
		if err := host.Set(name, x); err != nil {
			return nil, nil, err
		}
	}
	prelude, err := vm.RunScript("prelude.js", workflowPreludeJS)
	if err != nil {
		return nil, nil, fmt.Errorf("the workflow's prelude: %w", err)
	}
	open, ok := goja.AssertFunction(prelude)
	if !ok {
		return nil, nil, errors.New("the workflow's prelude is no function")
	}
	given := goja.Undefined()
	if args != "" {
		given = vm.ToValue(args)
	}
	runV, err := open(goja.Undefined(), host, given)
	if err != nil {
		return nil, nil, fmt.Errorf("the workflow's prelude: %w", err)
	}
	run, ok := goja.AssertFunction(runV)
	if !ok {
		return nil, nil, errors.New("the workflow's prelude gave no function")
	}
	return v, func() error {
		main, err := vm.RunScript(workflowSource, sc.Code)
		if err != nil {
			return err
		}
		_, err = run(goja.Undefined(), main)
		return err
	}, nil
}

// answer is a stretch's body that gives a call its answer: JSON ("" = null).
func (v *workflowVM) answer(c *workflowCall, answer string) func() error {
	return func() error {
		if answer == "" {
			return c.resolve(goja.Null())
		}
		return c.resolve(answer)
	}
}

// refuse is a stretch's body that fails a call: its await throws.
func (v *workflowVM) refuse(c *workflowCall, msg string) func() error {
	return func() error {
		if c.Line > 0 {
			msg = fmt.Sprintf("%s (the agent() on line %d)", msg, c.Line)
		}
		err := v.vm.NewGoError(errors.New(msg))
		_ = err.Set("name", "BudgetError")
		_ = err.Set("message", msg)
		return c.reject(err)
	}
}

// stretch runs fn on the VM until it, and every continuation it set off,
// has nothing left to do. An error is the workflow's failure (v.failed),
// ctx's end, after which the VM is of no more use either, or
// errWorkflowStuck.
func (v *workflowVM) stretch(ctx context.Context, fn func() error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	v.inRun.Store(0)
	done := make(chan error, 1)
	stop, wdDone := make(chan struct{}), make(chan struct{})
	mem := uint64(max(v.lim.MemMB, 1)) << 20
	go watchVM(ctx, v.vm, workflowStretch, mem, func() bool { return v.inRun.Load() > workflowFlood }, stop, wdDone)
	go func() {
		defer func() {
			if r := recover(); r != nil { // a native's own panic: this script's end, not the process's
				done <- fmt.Errorf("the script broke its VM: %v", r)
			}
		}()
		done <- fn()
	}()
	given := time.NewTimer(workflowStretch + workflowGrace)
	defer given.Stop()
	var err error
	select {
	case err = <-done:
		close(stop)
		<-wdDone
		v.vm.ClearInterrupt()
	case <-given.C:
		workflowsStuck.Add(1)
		go func() { <-done; workflowsStuck.Add(-1) }()
		return errWorkflowStuck
	}
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case err == nil && v.failed != nil:
		return v.failed
	case err == nil:
		return nil
	}
	v.failed = scriptFailure(err)
	return v.failed
}

// scriptFailure is a stretch's error in words for the script's author.
func scriptFailure(err error) *workflowError {
	var ie *goja.InterruptedError
	if errors.As(err, &ie) {
		out := &workflowError{Line: stackLine(ie.String())}
		switch cause, _ := ie.Value().(error); cause {
		case errReplMemory:
			out.Msg = "the script held more memory than a workflow may: keep lists and texts small, and let the agents hold the data"
		case errReplOutput:
			out.Msg = "the script logs without end"
		default:
			out.Msg = fmt.Sprintf("the script ran for %s without waiting for an agent: a loop that never ends?", workflowStretch)
		}
		return out
	}
	var so *goja.StackOverflowError
	if errors.As(err, &so) {
		return &workflowError{Msg: "the script calls itself without end", Line: stackLine(so.String())}
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return &workflowError{Msg: flatClip(ex.Error(), 600), Line: stackLine(ex.String())}
	}
	return &workflowError{Msg: flatClip(err.Error(), 600)}
}

var stackFrame = regexp.MustCompile(regexp.QuoteMeta(workflowSource) + `:(\d+):\d+`)

// stackLine is the first line of the script a stack names (0: none).
func stackLine(stack string) int {
	m := stackFrame.FindStringSubmatch(stack)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// --- the host's functions: each only writes down what the script said ---------

func (v *workflowVM) jsAgent(call goja.FunctionCall) goja.Value {
	c := &workflowCall{Prompt: call.Argument(0).String(), Phase: call.Argument(2).String()}
	for _, f := range v.vm.CaptureCallStack(0, nil) {
		if f.SrcName() == workflowSource {
			c.Line = f.Position().Line
			break
		}
	}
	bad := func(format string, a ...any) { panic(v.vm.NewTypeError("agent(): " + fmt.Sprintf(format, a...))) }
	if len(c.Prompt) > maxWorkflowPrompt {
		bad("the prompt is %d KiB, at most %d", len(c.Prompt)>>10, maxWorkflowPrompt>>10)
	}
	dec := json.NewDecoder(strings.NewReader(call.Argument(1).String()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c.Opts); err != nil {
		if _, key, ok := strings.Cut(err.Error(), "unknown field "); ok {
			bad("there is no option %s (label, phase, schema, fork, model, effort)", key)
		}
		bad("the options: %s", strings.TrimPrefix(err.Error(), "json: "))
	}
	if string(c.Opts.Schema) == "null" {
		c.Opts.Schema = nil
	}
	if len(c.Opts.Schema) > 0 {
		if _, err := compileAnswerSchema(c.Opts.Schema); err != nil {
			bad("schema: %v", err)
		}
	}
	if err := v.lim.Check(c.Opts); err != nil {
		bad("%v", err)
	}
	if v.n >= v.lim.Agents {
		bad("this workflow has had its %d agents, the most it may start", v.lim.Agents)
	}
	v.n++
	c.N, c.Hash = v.n, workflowHash(c.Prompt, c.Opts)
	if c.Opts.Phase != nil {
		c.Phase = *c.Opts.Phase
	}
	c.Phase = flatClip(c.Phase, 80)
	if c.Label = flatClip(c.Opts.Label, 80); c.Label == "" {
		c.Label = flatClip(c.Prompt, 60)
	}
	p, resolve, reject := v.vm.NewPromise()
	c.resolve, c.reject = resolve, reject
	v.asked = append(v.asked, c)
	return v.vm.ToValue(p)
}

func (v *workflowVM) note(line string) {
	v.inRun.Add(1)
	v.logs++
	v.lines = append(v.lines, clip(line, workflowLogLine))
	if len(v.lines) > 2*workflowLogTail {
		v.lines = append(v.lines[:0:0], v.lines[len(v.lines)-workflowLogTail:]...)
	}
}

func (v *workflowVM) jsLog(call goja.FunctionCall) goja.Value {
	v.note(call.Argument(0).String())
	return goja.Undefined()
}

func (v *workflowVM) jsDropped(call goja.FunctionCall) goja.Value {
	line := ""
	if n := stackLine(call.Argument(2).String()); n > 0 {
		line = fmt.Sprintf(" (line %d)", n)
	}
	v.note(fmt.Sprintf("%s failed and is null: %s%s", call.Argument(0), flatClip(call.Argument(1).String(), 300), line))
	return goja.Undefined()
}

func (v *workflowVM) jsPhase(call goja.FunctionCall) goja.Value {
	v.inRun.Add(1)
	if t := flatClip(call.Argument(0).String(), 80); t != "" && len(v.phases) < maxWorkflowPhases {
		v.phases = append(v.phases, t)
	}
	return goja.Undefined()
}

func (v *workflowVM) jsDone(call goja.FunctionCall) goja.Value {
	v.ended, v.result = true, call.Argument(0).String()
	if len(v.result) > maxWorkflowResult {
		v.failed = &workflowError{Msg: fmt.Sprintf("the script returned %d KiB, at most %d: return less, or have an agent sum it up", len(v.result)>>10, maxWorkflowResult>>10)}
	}
	return goja.Undefined()
}

func (v *workflowVM) jsFailed(call goja.FunctionCall) goja.Value {
	v.ended = true
	v.failed = &workflowError{Msg: flatClip(call.Argument(0).String(), 600), Line: stackLine(call.Argument(1).String())}
	return goja.Undefined()
}

// rejection keeps the failures nobody has caught (yet), to say at the end.
func (v *workflowVM) rejection(p *goja.Promise, op goja.PromiseRejectionOperation) {
	if op != goja.PromiseRejectionReject {
		delete(v.lostAt, p)
		return
	}
	if len(v.lostAt) >= 100 {
		return
	}
	text := "undefined"
	if r := p.Result(); r != nil {
		text = r.String()
		if o, ok := r.(*goja.Object); ok {
			if n := stackLine(fmt.Sprint(o.Get("stack"))); n > 0 {
				text += fmt.Sprintf(" (line %d)", n)
			}
		}
	}
	v.lostAt[p] = flatClip(text, 300)
	v.lost = append(v.lost, v.lostAt[p])
}

// uncaught are the failures no code of the script handled, oldest first.
func (v *workflowVM) uncaught() []string {
	left := map[string]int{}
	for _, t := range v.lostAt {
		left[t]++
	}
	var out []string
	for _, t := range v.lost {
		if left[t] > 0 {
			left[t]--
			out = append(out, t)
		}
	}
	return out
}
