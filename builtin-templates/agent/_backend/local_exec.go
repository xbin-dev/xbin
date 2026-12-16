// local_exec.go — commands on this machine, for the tools (tile mode, D342):
// what a sandbox manager's run and exec routes give them
// (docs/sandbox-manager.md §Running commands), as local processes.
//
// A command is cmd, run by the person's login shell (`$SHELL -lc`), or argv;
// it has no terminal and no stdin, starts in a process group of its own (a
// signal reaches the whole tree), and gets the session's environment with
// the request's over it (localCommandEnv) and AGENT=1. A background exec's
// stdout and stderr go down one pipe into its spool (local_spool.go); it has
// ended once its leader has been reaped and its output is over — something
// it left running that still holds the output keeps it running, as at a
// manager. Exec ids carry the process's nonce: one an earlier process of the
// session started is "lost", its output still readable from the spool.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// localExec is one background command.
type localExec struct {
	e        *localEnv
	id       string
	sess     string // the state directory of the session that started it (its listing is that session's)
	label    string
	cmdText  string
	argv     []string
	cwd      string
	clientID string
	started  int64
	pid      int // its process group's id too
	spool    *localSpool
	pipe     *os.File      // the output's read end (cutOutput closes it)
	reaped   chan struct{} // closed once its leader has been waited for
	done     chan struct{} // closed once it has ended
	timer    *time.Timer   // its timeoutMs (nil: none)

	mu        sync.Mutex
	groupGone bool   // its leader was reaped and nothing was left in its group: never signalled again
	state     string // running | exited | killed
	exit      *int
	sig       string
	ended     int64
	timedOut  bool
}

func (x *localExec) running() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.state == "running"
}

// view is the exec as the contract describes it: where it stands first,
// its output's length after — an exec that has ended has its whole length.
func (x *localExec) view() *sbxExec {
	x.mu.Lock()
	v := &sbxExec{ID: x.id, Label: x.label, Cmd: x.cmdText, Argv: append([]string{}, x.argv...), Cwd: x.cwd,
		State: x.state, ExitCode: x.exit, Signal: x.sig, Started: x.started, Ended: x.ended, ClientID: x.clientID}
	x.mu.Unlock()
	v.Total, _, _ = x.spool.totals()
	return v
}

// localSignals are the signals the tools send.
var localSignals = map[string]syscall.Signal{"INT": syscall.SIGINT, "TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL, "HUP": syscall.SIGHUP}

// sigName names the signal that ended a process, as the contract does.
func sigName(s syscall.Signal) string {
	for n, v := range localSignals {
		if v == s {
			return n
		}
	}
	switch s {
	case syscall.SIGQUIT:
		return "QUIT"
	case syscall.SIGSEGV:
		return "SEGV"
	case syscall.SIGABRT:
		return "ABRT"
	case syscall.SIGPIPE:
		return "PIPE"
	case syscall.SIGBUS:
		return "BUS"
	case syscall.SIGFPE:
		return "FPE"
	case syscall.SIGILL:
		return "ILL"
	case syscall.SIGALRM:
		return "ALRM"
	case syscall.SIGUSR1:
		return "USR1"
	case syscall.SIGUSR2:
		return "USR2"
	}
	return fmt.Sprintf("SIG%d", int(s))
}

// exitOf is how a waited-for process ended: its code, or the signal.
func exitOf(ps *os.ProcessState) (*int, string) {
	if ps == nil {
		return nil, ""
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return nil, sigName(ws.Signal())
	}
	c := ps.ExitCode()
	return &c, ""
}

// signal sends sig to the command's group (or its leader alone) while it
// runs — never to a group whose id another running command of ours has now
// (a reaped leader's number can come round again).
func (x *localExec) signal(sig string, group bool) {
	s, ok := localSignals[sig]
	if !ok || !x.running() || x.pid <= 0 {
		return
	}
	select {
	case <-x.reaped:
		if !group {
			return // the process alone is gone
		}
		x.mu.Lock()
		gone := x.groupGone || errors.Is(syscall.Kill(-x.pid, 0), syscall.ESRCH)
		x.groupGone = gone
		x.mu.Unlock()
		if gone {
			// what still holds its output left its group: it is no longer
			// this command, which ends here
			x.cutOutput()
			return
		}
		if x.e.pidTaken(x) {
			return
		}
	default:
	}
	if group {
		_ = syscall.Kill(-x.pid, s)
	} else {
		_ = syscall.Kill(x.pid, s)
	}
	if s == syscall.SIGKILL {
		// what escaped the group may still hold the output open: once the
		// group is gone, it stops counting (the command has ended)
		time.AfterFunc(200*time.Millisecond, func() {
			select {
			case <-x.reaped:
				if syscall.Kill(-x.pid, 0) != nil {
					x.cutOutput()
				}
			default:
			}
		})
	}
}

// awaitGroup waits until the command has ended or deadline.
func (x *localExec) awaitGroup(deadline time.Time) {
	d := time.Until(deadline)
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-x.done:
	case <-t.C:
	}
}

// cutOutput closes the output's read end: the copier ends, and the command
// with it once its leader has been reaped.
func (x *localExec) cutOutput() { _ = x.pipe.Close() }

func (e *localEnv) pidTaken(x *localExec) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, o := range e.execs {
		if o != x && o.pid == x.pid && o.running() {
			return true
		}
	}
	return false
}

// localRefused is a start the environment refused — nothing started (the
// tools drop the job: managerRefused).
func localRefused(refusal, format string, a ...any) error {
	return &sbxError{Status: 400, Refusal: refusal, Msg: fmt.Sprintf(format, a...)}
}

// command builds a command line: cmd through the login shell, or argv; in
// cwd ("": wd).
func localCommand(cmd string, argv []string, cwd, wd string) (*exec.Cmd, string, error) {
	switch {
	case cmd != "" && len(argv) > 0:
		return nil, "", localRefused("invalid", "give cmd or argv, not both")
	case cmd == "" && len(argv) == 0:
		return nil, "", localRefused("invalid", "cmd or argv is required")
	case cmd != "":
		argv = []string{jobShell(), "-lc", cmd}
	}
	if cwd == "" {
		cwd = wd
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return nil, "", localRefused("invalid", "cwd %s isn't a directory", cwd)
	}
	c := exec.Command(argv[0], argv[1:]...)
	c.Dir = cwd
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a group of its own: signals reach its whole tree
	return c, cwd, nil
}

// --- run and wait ---------------------------------------------------------------------

// localRunKillAfter is how long TERM gets at a run's timeout before KILL.
var localRunKillAfter = 5 * time.Second

func (e *localEnv) Run(ctx context.Context, _ string, req sbxRunReq) (*sbxRunResult, error) {
	wd, _, _ := e.dirsFor(ctx)
	c, _, err := localCommand(req.Cmd, req.Argv, req.Cwd, wd)
	if err != nil {
		return nil, err
	}
	c.Env = localCommandEnv(req.Env)
	if req.Stdin != "" {
		c.Stdin = strings.NewReader(req.Stdin)
	}
	maxOut := req.MaxOutput
	if maxOut <= 0 {
		maxOut = 64 << 10
	}
	stdout, stderr := &headTail{max: maxOut}, &headTail{max: maxOut}
	c.Stdout, c.Stderr = stdout, stderr
	if req.Merge {
		c.Stderr = stdout
	}
	c.WaitDelay = 2 * time.Second // something it left holding its output can't hold the call
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	t0 := time.Now()
	if err := c.Start(); err != nil {
		return nil, localRefused("invalid", "%s can't start: %v", c.Path, err)
	}
	pid := c.Process.Pid
	var timedOut bool
	var tmu sync.Mutex
	term := time.AfterFunc(timeout, func() {
		tmu.Lock()
		timedOut = true
		tmu.Unlock()
		_ = syscall.Kill(-pid, syscall.SIGTERM)
	})
	kill := time.AfterFunc(timeout+localRunKillAfter, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	waited := make(chan struct{})
	go func() { // the run belongs to its caller: a caller gone kills the group
		select {
		case <-ctx.Done():
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		case <-waited:
		}
	}()
	_ = c.Wait()
	close(waited)
	term.Stop()
	kill.Stop()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	code, sig := exitOf(c.ProcessState)
	tmu.Lock()
	res := &sbxRunResult{ExitCode: code, Signal: sig, TimedOut: timedOut, Ms: time.Since(t0).Milliseconds()}
	tmu.Unlock()
	if req.Merge {
		res.Output = stdout.out()
	} else {
		res.Stdout, res.Stderr = stdout.out(), stderr.out()
	}
	return res, nil
}

// headTail keeps a stream's first quarter of max and its last three
// quarters, as a run's output (sbxOutput).
type headTail struct {
	mu         sync.Mutex
	max        int
	head, tail []byte
	bytes      int64
}

func (h *headTail) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.bytes += int64(len(p))
	rest := p
	if room := h.max/4 - len(h.head); room > 0 {
		n := min(room, len(rest))
		h.head = append(h.head, rest[:n]...)
		rest = rest[n:]
	}
	h.tail = append(h.tail, rest...)
	if keep := h.max - h.max/4; len(h.tail) > 2*keep+4096 { // compacted now and then, not on every write
		h.tail = append(h.tail[:0:0], h.tail[len(h.tail)-keep:]...)
	}
	return len(p), nil
}

func (h *headTail) out() *sbxOutput {
	h.mu.Lock()
	defer h.mu.Unlock()
	tail := h.tail
	if keep := h.max - h.max/4; len(tail) > keep {
		tail = tail[len(tail)-keep:]
	}
	text := func(b []byte) string { return strings.ToValidUTF8(string(b), "�") }
	if kept := int64(len(h.head) + len(tail)); kept >= h.bytes { // it all fit: one piece
		return &sbxOutput{Head: text(append(append([]byte{}, h.head...), tail...)), Bytes: h.bytes}
	}
	return &sbxOutput{Head: text(h.head), Tail: text(tail), Elided: h.bytes - int64(len(h.head)+len(tail)), Bytes: h.bytes}
}

// --- background execs ------------------------------------------------------------------

func (e *localEnv) ExecStart(ctx context.Context, _ string, req sbxExecReq) (*sbxExec, error) {
	if req.TTY || req.Stdin {
		return nil, localRefused("unsupported", "a tile's agent runs commands with no terminal and no stdin")
	}
	wd, _, state := e.dirsFor(ctx)       // the session's own (its hook runs with none of our locks held)
	key := state + "\x00" + req.ClientID // client ids are numbered per session's database
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, &sbxError{Status: 409, Refusal: "state", Msg: "the agent is ending: no new commands"}
	}
	if x := e.byClient[key]; req.ClientID != "" && x != nil {
		return x.view(), nil // the same request: the same command
	}
	c, cwd, err := localCommand(req.Cmd, req.Argv, req.Cwd, wd)
	if err != nil {
		return nil, err
	}
	env := map[string]string{"AGENT": "1"} // a program can tell a coding agent runs it (D342)
	for k, v := range req.Env {
		env[k] = v
	}
	c.Env = localCommandEnv(env)
	jobs := filepath.Join(state, "jobs")
	if err := os.MkdirAll(jobs, 0o700); err != nil {
		return nil, &sbxError{Status: 503, Refusal: "unavailable", Msg: "the jobs folder: " + err.Error()}
	}
	e.seq++
	id := fmt.Sprintf("l%s-%d", e.nonce, e.seq)
	spool, err := newLocalSpool(filepath.Join(jobs, id+".out"))
	if err != nil {
		return nil, &sbxError{Status: 503, Refusal: "unavailable", Msg: "a file for its output: " + err.Error()}
	}
	unspool := func() { // nothing started: no output file either
		spool.close()
		_ = os.Remove(spool.base)
	}
	r, w, err := os.Pipe()
	if err != nil {
		unspool()
		return nil, &sbxError{Status: 503, Refusal: "unavailable", Msg: err.Error()}
	}
	c.Stdout, c.Stderr = w, w // one stream, as a manager's exec; stdin is /dev/null
	err = c.Start()
	_ = w.Close() // the command's now
	if err != nil {
		_ = r.Close()
		unspool()
		return nil, localRefused("invalid", "%s can't start: %v", c.Path, err)
	}
	x := &localExec{e: e, id: id, sess: state, label: req.Label, cmdText: req.Cmd, argv: req.Argv, cwd: cwd, clientID: req.ClientID,
		started: nowMs(), pid: c.Process.Pid, spool: spool, pipe: r, reaped: make(chan struct{}), done: make(chan struct{}), state: "running"}
	e.execs[id] = x
	if req.ClientID != "" {
		e.byClient[key] = x
	}
	copied := make(chan struct{})
	e.wg.Add(2)
	go func() { // the copier: the pipe into the spool, until the last writer lets go
		defer e.wg.Done()
		defer close(copied)
		buf := make([]byte, 32<<10)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				spool.write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		_ = r.Close()
		spool.close()
	}()
	go func() { // the waiter: its leader, then its output's end
		defer e.wg.Done()
		_ = c.Wait()
		if errors.Is(syscall.Kill(-x.pid, 0), syscall.ESRCH) { // (at once: its number is not yet anyone else's)
			x.mu.Lock()
			x.groupGone = true
			x.mu.Unlock()
		}
		close(x.reaped)
		<-copied
		code, sig := exitOf(c.ProcessState)
		x.mu.Lock()
		x.state, x.exit, x.sig, x.ended = "exited", code, sig, nowMs()
		if sig != "" || x.timedOut {
			x.state = "killed"
		}
		if x.timer != nil {
			x.timer.Stop()
		}
		x.mu.Unlock()
		close(x.done)
	}()
	if req.TimeoutMs > 0 {
		x.mu.Lock()
		x.timer = time.AfterFunc(time.Duration(req.TimeoutMs)*time.Millisecond, func() {
			x.mu.Lock()
			x.timedOut = true
			x.mu.Unlock()
			x.signal("TERM", true)
			time.AfterFunc(killGrace, func() { x.signal("KILL", true) })
		})
		x.mu.Unlock()
	}
	return x.view(), nil
}

// lookup is exec eid of this process; old is the output an earlier process
// of the session left under that id (both nil: no such exec).
func (e *localEnv) lookup(eid string) (x *localExec, old *oldSpool) {
	return e.lookupIn(context.Background(), eid)
}

// lookupIn is lookup for a call of the session ctx belongs to (whose state
// directory an earlier process's output is in).
func (e *localEnv) lookupIn(ctx context.Context, eid string) (x *localExec, old *oldSpool) {
	_, _, state := e.dirsFor(ctx)
	e.mu.Lock()
	x = e.execs[eid]
	ours := strings.HasPrefix(eid, "l"+e.nonce+"-")
	e.mu.Unlock()
	if x != nil || ours || strings.ContainsAny(eid, "/\\") || eid == "" || eid[0] == '.' {
		return x, nil
	}
	return nil, openOldSpool(filepath.Join(state, "jobs", eid+".out"))
}

// errEndedWithSession: the exec is an earlier process's — the session it
// ran in ended, and it with it.
func errEndedWithSession(eid string) error {
	return &sbxError{Refusal: "lost", Msg: "command " + eid + " ended with an earlier session of this agent"}
}

func noExec(eid string) error {
	return &sbxError{Refusal: "not-found", Msg: "no command " + eid}
}

func (e *localEnv) ExecList(ctx context.Context, _ string) ([]*sbxExec, error) {
	_, _, sess := e.dirsFor(ctx)
	e.mu.Lock()
	execs := make([]*localExec, 0, len(e.execs))
	for _, x := range e.execs {
		if x.sess == sess {
			execs = append(execs, x)
		}
	}
	e.mu.Unlock()
	sort.Slice(execs, func(i, j int) bool {
		return execs[i].started < execs[j].started || execs[i].started == execs[j].started && execs[i].id < execs[j].id
	})
	out := make([]*sbxExec, len(execs))
	for i, x := range execs {
		out[i] = x.view()
	}
	return out, nil
}

func (e *localEnv) ExecGet(ctx context.Context, _, eid string) (*sbxExec, error) {
	x, old := e.lookupIn(ctx, eid)
	switch {
	case x != nil:
		return x.view(), nil
	case old != nil:
		return &sbxExec{ID: eid, State: "lost", Total: old.total}, nil
	}
	return nil, noExec(eid)
}

func (e *localEnv) ExecOutput(ctx context.Context, _, eid string, since int64, maxBytes, waitMs int, b64 bool) (*sbxChunk, error) {
	since = max(since, 0)
	if maxBytes <= 0 {
		maxBytes = 64 << 10
	}
	maxBytes = min(maxBytes, 1<<20)
	encode := func(data []byte) (string, string) {
		if b64 {
			return base64.StdEncoding.EncodeToString(data), "base64"
		}
		return strings.ToValidUTF8(string(data), "�"), "text"
	}
	x, old := e.lookupIn(ctx, eid)
	if x == nil {
		if old == nil {
			return nil, noExec(eid)
		}
		start, end, data, err := old.read(since, maxBytes)
		if err != nil {
			return nil, &sbxError{Refusal: "unavailable", Msg: err.Error()}
		}
		d, enc := encode(data)
		return &sbxChunk{Start: start, End: end, Total: old.total, RingStart: old.first * spoolSeg, Data: d, Encoding: enc, State: "lost"}, nil
	}
	waitMs = max(0, min(waitMs, 30000))
	if err := x.spool.wait(ctx, since, time.Now().Add(time.Duration(waitMs)*time.Millisecond), x.done); err != nil {
		return nil, err
	}
	// where it stands first, its bytes after: an answer that says it ended
	// carries all of its stream (it ends only once its output is over)
	v := x.view()
	start, end, total, ringStart, data, err := x.spool.read(since, maxBytes)
	if err != nil {
		return nil, &sbxError{Refusal: "unavailable", Msg: "reading its output: " + err.Error()}
	}
	d, enc := encode(data)
	return &sbxChunk{Start: start, End: end, Total: total, RingStart: ringStart, Data: d, Encoding: enc,
		State: v.State, ExitCode: v.ExitCode, Signal: v.Signal}, nil
}

func (e *localEnv) ExecSignal(ctx context.Context, _, eid, signal string, group bool) error {
	sig := strings.TrimPrefix(strings.ToUpper(signal), "SIG")
	if _, ok := localSignals[sig]; !ok {
		return &sbxError{Refusal: "invalid", Msg: "signal is INT, TERM, KILL or HUP"}
	}
	x, old := e.lookupIn(ctx, eid)
	switch {
	case x != nil:
		x.signal(sig, group) // an ended one is left alone: its group is gone
		return nil
	case old != nil:
		return errEndedWithSession(eid)
	}
	return noExec(eid)
}

// spoolOf names the files exec eid's whole output is in now ("" when the
// exec isn't this process's): for a cut result's marker (sandbox_output.go).
func (e *localEnv) spoolOf(eid string) string {
	x, _ := e.lookup(eid)
	if x == nil {
		return ""
	}
	return strings.Join(x.spool.files(), " and ")
}

// --- a resumed session's jobs -------------------------------------------------------------

// localJobsResumed records the jobs an earlier process of this session left
// "running" as ended with it: they died with that process's session (its
// sandbox ends with it; localToolsShutdown stopped them on the way out).
// tileMain calls it when it opens a session's database again (session/load)
// — before the first turn; without it each is found ended when first asked
// about. Returns how many.
func localJobsResumed(d *DB) int {
	rows, err := d.q.Query(`SELECT root_id, job, exec_id FROM sandbox_jobs WHERE ref=? AND state IN ('starting','running')`, localRef)
	if err != nil {
		return 0
	}
	type row struct {
		root int64
		job  int
		exec string
	}
	var left []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.root, &r.job, &r.exec) == nil {
			left = append(left, r)
		}
	}
	rows.Close()
	e, _ := localEnvNow()
	n := 0
	for _, r := range left {
		if e != nil && r.exec != "" {
			if x, _ := e.lookup(r.exec); x != nil && x.running() {
				continue // this process runs it: the session was opened again here
			}
		}
		res, err := d.q.Exec(`UPDATE sandbox_jobs SET state='lost', ended_ms=? WHERE root_id=? AND job=? AND state IN ('starting','running')`, nowMs(), r.root, r.job)
		if err == nil {
			n += int(rowsAffected(res))
		}
	}
	return n
}
