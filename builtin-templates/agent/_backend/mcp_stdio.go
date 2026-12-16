// mcp_stdio.go — the MCP client's stdio transport (D342): a server that is a
// program this process starts, speaking JSON-RPC 2.0 one message per line on
// its stdin and stdout. Only a tile's coding agent has such servers (tile
// mode, tile_mode.go): its ACP client (xbind) passes them in session/new and
// session/load (mcp_session.go), and xbind always passes one, `xbin`, its own
// tools (D343). Anywhere else the backend would be executing a program named
// by data, so nothing here starts a process outside tile mode, whoever asks.
//
// A server starts lazily, at its session's first tool discovery (when an HTTP
// server is first reached too), and lives until its session or this process
// ends. Its handshake (initialize, notifications/initialized, tools/list with
// its pages) runs once per process; the list is kept in memory and listed
// again after notifications/tools/list_changed. Calls are concurrent, each
// with its own id; a call whose context ends (the tool timeout, a cancelled
// turn) sends notifications/cancelled and returns at once.
//
// A server that dies, or can't be started, is started once more at its next
// use; failing again it is down for the rest of the session and every call
// says so. A call it died during is never retried (it may have done part of
// its work). One that ran for mcpStdioStable before dying earns its restart
// back, so a long session doesn't lose its tools to two crashes hours apart.
//
// The process runs in a process group of its own, gets SIGKILL if this
// process dies (Linux), and is stopped with its group: stdin closed, then
// SIGTERM, then SIGKILL, mcpStdioGrace apart. Its stderr goes to this
// process's log, mcpStdioLogMax per process, the rest read and dropped; its
// last lines name why it failed.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	mcpStdioStartTimeout = 30 * time.Second // start, initialize and tools/list; past a turn's discovery wait
	mcpStdioGrace        = 2 * time.Second  // each step of a stop: stdin closed → SIGTERM → SIGKILL
	mcpStdioStable       = 5 * time.Minute  // ran this long before dying: its restart is earned back
	mcpStdioLineMax      = mcpCallReadMax   // the longest message read (a tools/call answer may carry files)
	mcpStdioLogMax       = 64 << 10         // stderr (and stdout noise) logged per process
	mcpStdioDrain        = 2 * time.Second  // after it exits, how long its pipes are read to the end
)

// mcpStdioRestarts is how many times a server that failed is started again.
const mcpStdioRestarts = 1

const mcpStdioKeep = 4 << 10 // of a line over the limit: its head and tail, to find whose answer it was

var errStdioOutsideTile = errors.New("a stdio MCP server runs only in a tile's coding agent (tile mode): " +
	"anywhere else this backend would be running a program named by data")

// errStdioNotSent marks a request that never reached the process: it was
// gone, or had stopped reading.
var errStdioNotSent = errors.New("not sent")

type notSentError struct{ err error }

func (e notSentError) Error() string   { return e.err.Error() }
func (e notSentError) Is(t error) bool { return t == errStdioNotSent }

// mcpStdioLive counts this file's goroutines (tests: none outlives its server).
var mcpStdioLive atomic.Int64

func mcpStdioGo(f func()) {
	mcpStdioLive.Add(1)
	go func() {
		defer mcpStdioLive.Add(-1)
		f()
	}()
}

// stdioSpec is how to start a server, as its session's client gave it.
type stdioSpec struct {
	Command string
	Args    []string
	Env     []string // NAME=value, the client's (on top of mcpStdioInherit)
	Dir     string   // the session's directory ("": this process's)
}

func (a stdioSpec) same(b stdioSpec) bool {
	return a.Command == b.Command && a.Dir == b.Dir && slices.Equal(a.Args, b.Args) && slices.Equal(a.Env, b.Env)
}

// stdioServer is one session's stdio server: its spec, its process when one
// runs, and what its handshake learnt.
type stdioServer struct {
	name   string
	spec   stdioSpec
	info   *mcpInfo
	life   context.Context // ends at close: aborts a start in progress
	cancel context.CancelFunc

	mu       sync.Mutex
	proc     *stdioProc    // a started, handshaken process; nil when none
	starting chan struct{} // closed when the start in progress ends
	failures int           // since the last stable run
	broken   error         // failed past its restart: every use gets this
	closed   bool
	tools    []toolSpec
	listed   bool
	staleGen int // notifications/tools/list_changed received
	listGen  int // staleGen when the list was taken
	starts   int // processes started (tests)
}

func newStdioServer(name string, spec stdioSpec, info *mcpInfo) *stdioServer {
	life, cancel := context.WithCancel(context.Background())
	return &stdioServer{name: name, spec: spec, info: info, life: life, cancel: cancel}
}

// call sends one request (starting the server when it has to) and returns
// its result. A process found gone before the request reached it (it died
// while idle) is replaced, as its restart allows, and the request sent once
// more: it never ran.
func (s *stdioServer) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	for attempt := 0; ; attempt++ {
		p, err := s.ensure(ctx)
		if err != nil {
			return nil, err
		}
		res, err := p.request(ctx, method, params)
		if !errors.Is(err, errStdioNotSent) || attempt > 0 {
			return res, err
		}
		select {
		case <-p.done: // its end is counted: ensure restarts it, or says why not
		case <-ctx.Done():
			return nil, err
		}
	}
}

// ensure returns the running process, starting it (or once more) when there
// is none. A start goes on after ctx ends — the next use finds it ready.
func (s *stdioServer) ensure(ctx context.Context) (*stdioProc, error) {
	for {
		s.mu.Lock()
		switch {
		case s.closed:
			s.mu.Unlock()
			return nil, fmt.Errorf("MCP server %q: its session has ended", s.name)
		case s.proc != nil:
			p := s.proc
			s.mu.Unlock()
			return p, nil
		case s.broken != nil:
			err := s.broken
			s.mu.Unlock()
			return nil, err
		}
		ch := s.starting
		if ch == nil {
			ch = make(chan struct{})
			s.starting = ch
			mcpStdioGo(func() { s.start(ch) })
		}
		s.mu.Unlock()
		select {
		case <-ch: // started, or failed: look again
		case <-ctx.Done():
			return nil, fmt.Errorf("MCP server %q is still starting: %w", s.name, ctx.Err())
		}
	}
}

func (s *stdioServer) start(ch chan struct{}) {
	defer func() {
		s.mu.Lock()
		s.starting = nil
		s.mu.Unlock()
		close(ch)
	}()
	ctx, cancel := context.WithTimeout(s.life, mcpStdioStartTimeout)
	defer cancel()
	p, err := s.launch()
	var init mcpInit
	var tools []toolSpec
	if err == nil {
		init, tools, err = p.handshake(ctx)
		if errors.Is(err, errStdioNotSent) {
			<-p.done // it is gone or killed: its exit status and last stderr say why
		}
	}
	s.mu.Lock()
	if p != nil {
		s.starts++
	}
	switch {
	case s.closed:
		err = errors.New("closed")
	case p != nil && p.gone: // its handshake failed for its end, or it ended right after
		err = fmt.Errorf("it exited (%s)%s", p.exitErr, p.tailWords())
	case err != nil && p != nil:
		err = fmt.Errorf("%w%s", err, p.tailWords())
	}
	if err != nil {
		if !s.closed {
			s.fail(time.Time{}, "could not be started: "+err.Error())
			logf("mcp %s: could not be started: %v", s.name, err)
		}
		s.mu.Unlock()
		if p != nil {
			p.stop()
		}
		return
	}
	s.proc = p
	s.tools, s.listed, s.listGen = tools, true, s.staleGen
	s.mu.Unlock()
	if s.info != nil {
		s.info.set(init)
	}
}

// fail counts one failure (s.mu held): past the restart, the server is down.
func (s *stdioServer) fail(started time.Time, why string) {
	if !started.IsZero() && time.Since(started) >= mcpStdioStable {
		s.failures = 0
	}
	s.failures++
	if s.failures > mcpStdioRestarts {
		s.broken = fmt.Errorf("MCP server %q is down for the rest of this session: it %s, and failed again when started once more, "+
			"so it is not started again — its tools can't be called now; say so if the task needs them", s.name, why)
		logf("mcp %s: down for this session (%d failures)", s.name, s.failures)
	}
}

// exited is told by a process's waiter that it ended (before its done
// closes). A stop's, or one that never finished its handshake, isn't a
// failure here (start counts the latter).
func (s *stdioServer) exited(p *stdioProc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.gone = true
	if s.proc != p {
		return
	}
	s.proc = nil
	if s.closed || p.retired.Load() {
		return
	}
	s.fail(p.started, "exited ("+p.exitErr+")"+p.tailWords())
	logf("mcp %s: exited (%s)", s.name, p.exitErr)
}

// markStale: the server said its tools changed; the next discovery lists
// them again.
func (s *stdioServer) markStale() {
	s.mu.Lock()
	s.staleGen++
	s.mu.Unlock()
}

// toolList is the server's tools for a turn: the list its handshake took, or
// listed again after it said they changed (a failure keeps the old one); a
// server never started is started, within mcpDiscoverTimeout. A server that
// died since keeps its list — calling it restarts it, or says why not.
func (s *stdioServer) toolList(ctx context.Context) []toolSpec {
	ctx, cancel := context.WithTimeout(ctx, mcpDiscoverTimeout)
	defer cancel()
	s.mu.Lock()
	listed, gen, list, p, down := s.listed, s.staleGen, s.tools, s.proc, s.broken != nil
	stale := listed && s.listGen != gen
	s.mu.Unlock()
	if listed && (!stale || p == nil) {
		return list
	}
	if !listed && down { // never started: nothing to offer (said once, when it went down)
		return nil
	}
	if stale {
		tools, err := p.listTools(ctx, s.name)
		if err != nil {
			logf("mcp %s: tools/list after list_changed: %v", s.name, err)
			return list
		}
		s.mu.Lock()
		s.tools, s.listGen = tools, gen
		s.mu.Unlock()
		return tools
	}
	if _, err := s.ensure(ctx); err != nil {
		logf("mcp %s: %v", s.name, err)
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tools
}

// close stops the server for good (its session ended, or was given other
// servers) and waits for its process and goroutines.
func (s *stdioServer) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	p, ch := s.proc, s.starting
	s.proc = nil
	s.cancel()
	s.mu.Unlock()
	if p != nil {
		p.stop()
	}
	if ch != nil {
		<-ch // a start in progress stops its own process
	}
}

// --- the process ----------------------------------------------------------------------

type stdioProc struct {
	srv     *stdioServer
	cmd     *exec.Cmd
	pid     int
	stdin   *os.File
	started time.Time

	wmu     sync.Mutex // one message at a time on stdin
	pmu     sync.Mutex
	pending map[int64]chan stdioReply // nil once it is gone
	nextID  atomic.Int64

	kmu    sync.Mutex // signals vs reaping: its group is signalled only while it is unreaped
	reaped bool

	outDone, errDone chan struct{} // its stdout and stderr readers ended
	done             chan struct{} // closed once it has exited and been read to the end
	exitErr          string        // how it ended (set before done closes)
	gone             bool          // exited (srv.mu)
	retired          atomic.Bool   // stopped by us: not a failure
	logged           atomic.Int64
	tail             stdioTail
}

type stdioReply struct {
	result json.RawMessage
	err    string // the server's JSON-RPC error message
	over   bool   // its answer was over mcpStdioLineMax
}

// launch starts the process (no handshake yet).
func (s *stdioServer) launch() (*stdioProc, error) {
	if !tileMode() {
		return nil, errStdioOutsideTile
	}
	env := mcpStdioEnv(s.spec.Env)
	path, err := mcpLookPath(s.spec.Command, envValue(env, "PATH"))
	if err != nil {
		return nil, err
	}
	var pipes [6]*os.File // in r/w, out r/w, err r/w
	closeAll := func() {
		for _, f := range pipes {
			if f != nil {
				f.Close()
			}
		}
	}
	for i := 0; i < 6; i += 2 {
		if pipes[i], pipes[i+1], err = os.Pipe(); err != nil {
			closeAll()
			return nil, err
		}
	}
	// exec-ok: tile mode only (checked above) — the program the session's ACP client (xbind) named for it, started
	// in the tile's sandbox this process runs in, with no shell and a minimal environment (D342)
	cmd := &exec.Cmd{Path: path, Args: append([]string{s.spec.Command}, s.spec.Args...), Env: env, Dir: s.spec.Dir,
		Stdin: pipes[0], Stdout: pipes[3], Stderr: pipes[5], SysProcAttr: mcpStdioSysProcAttr()}
	if err := mcpStdioStart(cmd); err != nil {
		closeAll()
		return nil, err
	}
	pipes[0].Close()
	pipes[3].Close()
	pipes[5].Close()
	p := &stdioProc{srv: s, cmd: cmd, pid: cmd.Process.Pid, stdin: pipes[1], started: time.Now(),
		pending: map[int64]chan stdioReply{}, outDone: make(chan struct{}), errDone: make(chan struct{}), done: make(chan struct{})}
	outR, errR := pipes[2], pipes[4]
	mcpStdioGo(func() { defer close(p.outDone); p.readStdout(outR) })
	mcpStdioGo(func() { defer close(p.errDone); p.readStderr(errR) })
	mcpStdioGo(func() { p.wait(outR, errR) })
	return p, nil
}

// mcpStdioSpawn is the one goroutine that starts stdio servers, locked to
// its thread for the life of the process: Linux sends Pdeathsig when the
// thread that forked a child exits, not the process, and Go ends a thread
// whose locked goroutine exits — never this one.
var mcpStdioSpawn = sync.OnceValue(func() chan func() {
	ch := make(chan func())
	go func() {
		runtime.LockOSThread()
		for f := range ch {
			f()
		}
	}()
	return ch
})

func mcpStdioStart(cmd *exec.Cmd) error {
	errc := make(chan error, 1)
	mcpStdioSpawn() <- func() { errc <- cmd.Start() }
	return <-errc
}

// wait reaps the process, kills what it left in its group, reads its pipes to
// the end (bounded: something outside its group may hold them), then fails
// the calls still waiting.
func (p *stdioProc) wait(outR, errR *os.File) {
	err := p.cmd.Wait()
	p.kmu.Lock()
	_ = syscall.Kill(-p.pid, syscall.SIGKILL)
	p.reaped = true
	p.kmu.Unlock()
	t := time.NewTimer(mcpStdioDrain)
	for _, ch := range []chan struct{}{p.outDone, p.errDone} {
		select {
		case <-ch:
		case <-t.C:
			outR.Close() // interrupts the readers
			errR.Close()
			<-ch
		}
	}
	t.Stop()
	outR.Close()
	errR.Close()
	p.stdin.Close()
	p.exitErr = "exit status 0"
	if err != nil {
		p.exitErr = err.Error()
	}
	p.srv.exited(p)
	p.pmu.Lock()
	p.pending = nil
	p.pmu.Unlock()
	close(p.done)
}

// signal sends sig to the process's group while it is unreaped.
func (p *stdioProc) signal(sig syscall.Signal) {
	p.kmu.Lock()
	defer p.kmu.Unlock()
	if !p.reaped {
		_ = syscall.Kill(-p.pid, sig)
	}
}

// stop ends the process and its group: stdin closed, SIGTERM, SIGKILL.
func (p *stdioProc) stop() {
	p.retired.Store(true)
	p.stdin.Close()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		select {
		case <-p.done:
			return
		case <-time.After(mcpStdioGrace):
		}
		p.signal(sig)
	}
	<-p.done
}

// handshake: initialize, notifications/initialized, tools/list.
func (p *stdioProc) handshake(ctx context.Context) (mcpInit, []toolSpec, error) {
	var init mcpInit
	res, err := p.request(ctx, "initialize", mcpInitParams())
	if err != nil {
		return init, nil, err
	}
	if err := json.Unmarshal(res, &init); err != nil {
		return init, nil, fmt.Errorf("mcp initialize: bad response: %w", err)
	}
	if err := p.send(ctx, rpcNote{JSONRPC: "2.0", Method: "notifications/initialized"}); err != nil {
		return init, nil, err
	}
	tools, err := p.listTools(ctx, p.srv.name)
	return init, tools, err
}

func (p *stdioProc) listTools(ctx context.Context, server string) ([]toolSpec, error) {
	return mcpListTools(ctx, server, func(ctx context.Context, params map[string]any) (json.RawMessage, error) {
		return p.request(ctx, "tools/list", params)
	})
}

type rpcNote struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// request sends one request and waits for its answer, the process's end or
// ctx's; when ctx ends first the server is told (notifications/cancelled).
func (p *stdioProc) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := p.nextID.Add(1)
	ch := make(chan stdioReply, 1)
	p.pmu.Lock()
	if p.pending == nil {
		p.pmu.Unlock()
		return nil, notSentError{p.goneErr(method, false)}
	}
	p.pending[id] = ch
	p.pmu.Unlock()
	defer func() {
		p.pmu.Lock()
		if p.pending != nil {
			delete(p.pending, id)
		}
		p.pmu.Unlock()
	}()
	if err := p.send(ctx, rpcReq{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return r.unwrap(method)
	case <-p.done:
		select {
		case r := <-ch: // it answered, then went
			return r.unwrap(method)
		default:
		}
		return nil, p.goneErr(method, true)
	case <-ctx.Done():
		reason := "cancelled"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = "timed out"
		}
		// said before returning (a second at most), so it precedes any later request on the wire
		c, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = p.send(c, rpcNote{JSONRPC: "2.0", Method: "notifications/cancelled", Params: map[string]any{"requestId": id, "reason": reason}})
		return nil, fmt.Errorf("mcp %s: %w", method, ctx.Err())
	}
}

func (r stdioReply) unwrap(method string) (json.RawMessage, error) {
	switch {
	case r.over:
		return nil, fmt.Errorf("mcp %s: the server's answer is over %s, more than this agent reads — ask the tool for less at a time (a page, a range, a smaller file)",
			method, mcpSize(mcpStdioLineMax))
	case r.err != "":
		return nil, fmt.Errorf("mcp %s: %s", method, r.err)
	case r.result == nil:
		return json.RawMessage("null"), nil
	}
	return r.result, nil
}

// goneErr says the process ended (midCall: during this call) and what
// happens next.
func (p *stdioProc) goneErr(method string, midCall bool) error {
	p.srv.mu.Lock()
	broken, closed := p.srv.broken, p.srv.closed
	p.srv.mu.Unlock()
	what := fmt.Sprintf("MCP server %q has exited (%s)%s", p.srv.name, p.exitErr, p.tailWords())
	if midCall {
		what = fmt.Sprintf("MCP server %q exited during this call (%s)%s. The call was not retried: it may have done part of its work",
			p.srv.name, p.exitErr, p.tailWords())
	}
	switch {
	case closed || p.retired.Load():
		return fmt.Errorf("mcp %s: MCP server %q was stopped: its session ended", method, p.srv.name)
	case broken != nil:
		return fmt.Errorf("mcp %s: %s. It failed before, so it is not started again in this session", method, what)
	}
	return fmt.Errorf("mcp %s: %s. It is started again at its next use", method, what)
}

// send writes one message as one line. A write cut short (ctx ended while
// the server wasn't reading) leaves half a message on its stdin, and one
// that fails outright finds a process that reads no more: either way the
// process is killed, and started again at its next use.
func (p *stdioProc) send(ctx context.Context, msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	p.wmu.Lock()
	defer p.wmu.Unlock()
	select {
	case <-p.done:
		return notSentError{p.goneErr(methodOf(msg), false)}
	default:
	}
	var dmu sync.Mutex
	writing := true
	stop := context.AfterFunc(ctx, func() {
		dmu.Lock()
		defer dmu.Unlock()
		if writing {
			_ = p.stdin.SetWriteDeadline(time.Now())
		}
	})
	n, err := p.stdin.Write(b)
	dmu.Lock()
	writing = false
	dmu.Unlock()
	stop()
	_ = p.stdin.SetWriteDeadline(time.Time{})
	switch {
	case err == nil:
		return nil
	case n > 0:
		logf("mcp %s: a message was cut short (%d of %d bytes written: %v) — killing it", p.srv.name, n, len(b), err)
		p.signal(syscall.SIGKILL)
	case ctx.Err() != nil: // nothing written: the stream is whole
		return fmt.Errorf("mcp %s: %w", methodOf(msg), ctx.Err())
	default:
		if !p.retired.Load() {
			logf("mcp %s: its stdin takes nothing (%v) — killing it", p.srv.name, err)
		}
		p.signal(syscall.SIGKILL)
		return notSentError{fmt.Errorf("mcp %s: writing to MCP server %q: %v%s", methodOf(msg), p.srv.name, err, p.tailWords())}
	}
	if ctx.Err() != nil {
		return fmt.Errorf("mcp %s: %w", methodOf(msg), ctx.Err())
	}
	return fmt.Errorf("mcp %s: writing to MCP server %q: %v%s", methodOf(msg), p.srv.name, err, p.tailWords())
}

func methodOf(msg any) string {
	switch m := msg.(type) {
	case rpcReq:
		return m.Method
	case rpcNote:
		return m.Method
	}
	return "message"
}

// --- environment and command ----------------------------------------------------------------

// mcpStdioInherit are the variables of this process a stdio server gets
// besides its client's: what a program needs to run where this one runs —
// who and where it is, where programs are, its shell, locale, time zone and
// temp, the XDG directories under its home, the sandbox marks, and the
// sandbox's proxy and CA bundle should it reach a network. That is the MCP
// SDKs' default set (HOME, LOGNAME, PATH, SHELL, TERM, USER) and those.
// Nothing else: this process's credentials (XBIN_TOKEN, the LLM connector's
// key, git's bearer header) and its mode stay with it — a server that needs
// one is given it by name in its client's env list.
var mcpStdioInherit = []string{"HOME", "LOGNAME", "PATH", "SHELL", "TERM", "USER",
	"LANG", "LC_ALL", "LC_CTYPE", "TZ", "TMPDIR",
	"XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
	"IN_SANDBOX", "IS_SANDBOX",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "no_proxy", "all_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR"}

// mcpStdioEnv is a server's environment: mcpStdioInherit from this process,
// then its client's NAME=value list, which wins.
func mcpStdioEnv(given []string) []string {
	var env []string
	set := map[string]int{}
	put := func(kv string) {
		k, _, _ := strings.Cut(kv, "=")
		if i, ok := set[k]; ok {
			env[i] = kv
			return
		}
		set[k] = len(env)
		env = append(env, kv)
	}
	for _, k := range mcpStdioInherit {
		if v, ok := os.LookupEnv(k); ok {
			put(k + "=" + v)
		}
	}
	for _, kv := range given {
		put(kv)
	}
	return env
}

func envValue(env []string, k string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], k+"="); ok {
			return v
		}
	}
	return ""
}

// mcpLookPath finds command as exec would, in the server's own PATH (its
// client may give one): a name with a slash is used as is; otherwise the
// first executable file of that name in an absolute PATH directory.
func mcpLookPath(command, path string) (string, error) {
	if command == "" {
		return "", errors.New("no command")
	}
	if strings.Contains(command, "/") {
		return command, nil
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue // never the current directory, nor one relative to it
		}
		f := filepath.Join(dir, command)
		if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return f, nil
		}
	}
	return "", fmt.Errorf("%q: not found in its PATH (%s)", command, clip(path, 300))
}
