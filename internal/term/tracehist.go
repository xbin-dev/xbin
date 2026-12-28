package term

// tracehist.go — the trace of an ENDED tile agent session (D354). xbin
// Agent keeps its model requests in the session's own database, in the
// person's home (~/.local/state/xbin-agent/<id>.db) — which may be an
// encrypted volume, and is in any case the person's: xbind never opens it
// itself (D78). To read it, xbind starts the sealed program again in that
// session's sandbox — the path a resume takes: the same tile, the same
// home (the tile's fresh home when it ran there), the same partition — in
// its read-only trace mode (XBIN_AGENT_MODE=trace): no model, no key, no
// network, no tile API, the database opened read-only, the trace methods
// on stdio and nothing else. Where the home it ran on can't be had now
// (resumehome.go's rule) the read is gone.
//
// A trace reader is no session: it is never listed, holds no persistent
// layer (an ephemeral upper: no session of the person's is kept off its
// own), and is outside the session limits — bounded on its own instead:
// one per past session, traceReadersPerPerson per person, traceReadersAll
// in all. It is kept while it is read and traceIdle after, then its stdin
// is closed (the program ends on its own after as long without a request).

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agent/acp"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sandbox/relay"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/util"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// traceModeValue is XBIN_AGENT_MODE's value for the trace reader.
const traceModeValue = "trace"

// The trace readers' bounds (vars: tests shorten them).
var (
	traceIdle             = 60 * time.Second // kept this long after its last read
	traceReadersPerPerson = 2
	traceReadersAll       = 8
)

// traceReaders are the readers alive or starting, by key (traceKey).
type traceReaders struct {
	mu sync.Mutex
	m  map[string]*traceReader
}

func traceKey(homeKey, historyID string) string { return homeKey + "\x00" + historyID }

// traceReader is one running trace-mode program.
type traceReader struct {
	key, homeKey string
	ready        chan struct{} // closed once started (err says how)
	err          *tracewire.Error
	conn         *sdkacp.Conn
	end          func() // ends it and releases its sandbox, once
	users        int    // reads in flight (under traceReaders.mu)
	idle         *time.Timer
	dead         bool // it ended: the next read starts another (under traceReaders.mu)
}

// HistoryTrace is the source of past session id's trace for p, in the
// history scope h (the routes decided p may read it): xbin Agent's own,
// read by its program in trace mode; a coding agent's the connector
// captured (ConnectorTrace, by the history id); else unsupported.
func (m *Manager) HistoryTrace(p auth.Principal, h HistoryScope, id string) (tracewire.Source, *tracewire.Error) {
	if p.ViewAs() {
		return nil, tracewire.Errorf(tracewire.Forbidden, "viewing as someone reads none of their sessions' model requests")
	}
	meta, fromPart, err := m.historyMetaFrom(h, id)
	if ViewAsBarsHistory(err) {
		return nil, tracewire.Errorf(tracewire.Forbidden, err.Error())
	}
	if f := m.HistoryHomeFilter(p); err == nil && f != nil && !f(meta) {
		err = ErrNoSession
	}
	if err != nil {
		return nil, tracewire.Errorf(tracewire.NotFound, "no such past session")
	}
	prov, _ := agent.Lookup(meta.Provider)
	if !prov.HostProgram {
		// the connector's capture: its own gate first (the source is no gate)
		if m.ConnectorTrace != nil && m.ConnectorTraceAdmit(p, meta.ID) == nil {
			if src, ok := m.ConnectorTrace(meta.ID); ok && src != nil {
				return src, nil
			}
		}
		return nil, unsupportedTrace(prov.Name)
	}
	// xbin Agent's own trace: its person's, reading as themselves — the rule
	// of the live session's (ownsTrace), and of the connector's capture
	if !asThemselves(p) || h.Home != HomeKey(p) {
		return nil, notTheirsTrace()
	}
	if meta.ACPSessionID == "" {
		return nil, tracewire.Errorf(tracewire.Gone, "this session never opened a conversation of its own: nothing was sent to a model")
	}
	if why := m.TraceHeld(p, meta); why != "" { // the home rule a resume meets (resumehome.go), said as a read's (tracehold.go)
		return nil, tracewire.Errorf(tracewire.Gone, why)
	}
	return histTrace{m: m, p: p, meta: meta, fromPart: fromPart}, nil
}

// histTrace reads a past xbin Agent session through a trace reader.
type histTrace struct {
	m        *Manager
	p        auth.Principal
	meta     HistoryMeta
	fromPart bool
}

func (h histTrace) Read(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
	if !TraceOverACP(read) {
		if tracewire.Known(read) {
			return nil, noAnalyses()
		}
		return nil, tracewire.Errorf(tracewire.NotFound, "no such read: "+read)
	}
	r, terr := h.m.traceReaderFor(ctx, h.p, h.meta, h.fromPart)
	if terr != nil {
		return nil, terr
	}
	defer h.m.traceRelease(r)
	raw, err := sdkacp.CallTrace(ctx, r.conn, h.meta.ACPSessionID, read, req)
	return traceAnswer(raw, err)
}

// traceReaderFor is the reader of meta for p: the one alive, or a new one
// (one start at a time per past session; the others wait for it).
func (m *Manager) traceReaderFor(ctx context.Context, p auth.Principal, meta HistoryMeta, fromPart bool) (*traceReader, *tracewire.Error) {
	key, hk := traceKey(HomeKey(p), meta.ID), HomeKey(p)
	t := &m.traces
	t.mu.Lock()
	if t.m == nil {
		t.m = map[string]*traceReader{}
	}
	r := t.m[key]
	if r == nil || r.dead {
		mine, all := 0, 0
		for _, o := range t.m {
			if !o.dead {
				all++
				if o.homeKey == hk {
					mine++
				}
			}
		}
		if mine >= traceReadersPerPerson || all >= traceReadersAll {
			t.mu.Unlock()
			return nil, tracewire.Errorf(tracewire.Unsupported, "too many past sessions are being read right now: try again in a minute")
		}
		r = &traceReader{key: key, homeKey: hk, ready: make(chan struct{})}
		t.m[key] = r
		go m.startTraceReader(r, p, meta, fromPart)
	}
	r.users++
	if r.idle != nil {
		r.idle.Stop()
		r.idle = nil
	}
	t.mu.Unlock()
	select {
	case <-r.ready:
	case <-ctx.Done():
		m.traceRelease(r)
		return nil, tracewire.Errorf(tracewire.Unsupported, "the past session's reader is still starting: ask again in a moment")
	}
	if r.err != nil {
		m.traceRelease(r)
		return nil, r.err
	}
	return r, nil
}

// traceRelease ends a read of r: the last one arms its idle end.
func (m *Manager) traceRelease(r *traceReader) {
	t := &m.traces
	t.mu.Lock()
	defer t.mu.Unlock()
	if r.users--; r.users > 0 || r.dead {
		return
	}
	started := false // (a read that gave up while it started: the start is still on its way)
	select {
	case <-r.ready:
		started = true
	default:
	}
	if started && r.err != nil { // a start that failed is forgotten at once: the next read tries again
		r.dead = true
		if t.m[r.key] == r {
			delete(t.m, r.key)
		}
		return
	}
	r.idle = time.AfterFunc(traceIdle, func() {
		t.mu.Lock()
		if r.users > 0 || r.dead {
			t.mu.Unlock()
			return
		}
		r.dead = true
		if t.m[r.key] == r {
			delete(t.m, r.key)
		}
		t.mu.Unlock()
		<-r.ready // its start set end (a no-op when it failed)
		r.end()
	})
}

// traceGone forgets r: its program ended on its own.
func (m *Manager) traceGone(r *traceReader) {
	t := &m.traces
	t.mu.Lock()
	r.dead = true
	if t.m[r.key] == r {
		delete(t.m, r.key)
	}
	t.mu.Unlock()
}

// startTraceReader starts r's program in meta's sandbox, as a resume of
// it would be opened, and closes r.ready.
func (m *Manager) startTraceReader(r *traceReader, p auth.Principal, meta HistoryMeta, fromPart bool) {
	defer close(r.ready)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r.conn, r.end, r.err = m.launchTraceReader(ctx, p, meta, fromPart, func() { m.traceGone(r) })
	if r.end == nil {
		r.end = func() {}
	}
}

// gone is a refusal of a reader whose sandbox can't be had now.
func traceGoneErr(why string) *tracewire.Error {
	return tracewire.Errorf(tracewire.Gone, "the session's home can't be opened to read it now: "+why)
}

// launchTraceReader is the start itself: the sandbox as a resume's
// (agentOpts, the target, the partition, the home), the agent host as its
// entry, the program in trace mode, initialize. ended is told when the
// program ends on its own.
func (m *Manager) launchTraceReader(ctx context.Context, p auth.Principal, meta HistoryMeta, fromPart bool, ended func()) (*sdkacp.Conn, func(), *tracewire.Error) {
	prov, _ := agent.Lookup(meta.Provider)
	tile, why := m.sessionTile(meta.Cwd)
	switch {
	case why != "":
		return nil, nil, traceGoneErr(why)
	case tile == "" || !p.CanTerminalTileVia(tile):
		return nil, nil, tracewire.Errorf(tracewire.Forbidden, noTerminalLevel)
	case m.BxPath == "":
		return nil, nil, tracewire.Errorf(tracewire.Unsupported, "xbind found no bx binary at startup: no sandbox can be started")
	}
	there, _ := m.tilesThere(meta.Tiles) // a session on several: its person on each, and each has to let the home in (several.go)
	set, err := m.openSet(p, tile, there, nil)
	if err != nil {
		return nil, nil, tracewire.Errorf(tracewire.Forbidden, err.Error())
	}
	o := m.agentOpts(p, tile, AgentOpen{Cwd: meta.Cwd, Net: NetNone, Provider: prov.ID, NoAPI: true}, keepsHome(meta.Home), nil, set.others...)
	o.traceRead, o.api, o.net, o.netHost, o.netRules = true, false, NetNone, false, nil
	if o.home.ask {
		return nil, nil, traceGoneErr("which home a session on " + tile + " gets is still to be asked: open a session there once")
	}
	if _, err := m.pickTarget(p, &o, tile, ""); err != nil {
		return nil, nil, traceGoneErr(err.Error())
	}
	if _, err := m.pickPartition(p, &o, tile); err != nil {
		return nil, nil, traceGoneErr(err.Error())
	}
	defer m.partOpened(&o) // (never registered: a partition's stop doesn't wait for it; it lives traceIdle at most)
	if _, err := m.resumeHere(meta.ID, fromPart, o); err != nil {
		return nil, nil, traceGoneErr(err.Error())
	}
	o.others = nil                   // the reader needs none of their source
	o.program = m.agentProgram(prov) // the sealed program, bound beside bx (agentprog.go)
	if o.program.why != "" {
		return nil, nil, tracewire.Errorf(tracewire.Unsupported, prov.Name+" isn't available: "+o.program.why)
	}
	if o.program.pending {
		if _, err := m.XbinProgram.Wait(ctx); err != nil {
			return nil, nil, tracewire.Errorf(tracewire.Unsupported, prov.Name+" can't start: "+err.Error())
		}
	}
	dir, rel, homeDir, token, revokeTok, err := m.prepare(&o)
	if err != nil {
		return nil, nil, traceGoneErr(err.Error())
	}
	start := o.startDir(dir, homeDir)
	cmd, cleanup, postStart, envKey, env, err := m.shellCmd(start, rel, homeDir, token, o)
	if err != nil {
		revokeTok()
		return nil, nil, &tracewire.Error{Message: "the session's sandbox could not be started to read it: " + err.Error()}
	}
	release := func() {
		cleanup()
		revokeTok()
		if envKey != "" {
			m.releaseEnv(envKey)
		}
	}
	stdin, err1 := cmd.StdinPipe()
	stdout, err2 := cmd.StdoutPipe()
	if err := errors.Join(err1, err2); err != nil {
		release()
		return nil, nil, &tracewire.Error{Message: err.Error()}
	}
	cmd.Stderr = io.Discard // the program's own lines: its person's session's, never xbind's log (diedAtStart)
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		release()
		return nil, nil, &tracewire.Error{Message: "the session's sandbox could not be started to read it: " + err.Error()}
	}
	leaf := m.startLeaf(o, "trace-"+util.RandomToken(6), cmd.Process)
	var rl *relay.Relay
	if postStart != nil {
		rl = postStart() // the uid map (range mode); no relay: network none
	}
	conn := sdkacp.NewConn(stdout, stdin)
	conn.OnRequest = func(msg *sdkacp.Message) (any, *sdkacp.Error) { // a trace reader asks nothing of xbind
		return nil, &sdkacp.Error{Code: sdkacp.CodeMethodNotFound, Message: "method not found: " + msg.Method}
	}
	conn.OnNotify = func(*sdkacp.Message) {} // the host's hello and log lines
	served := make(chan struct{})
	var endOnce sync.Once
	end := func() {
		endOnce.Do(func() {
			_ = stdin.Close() // the host ends with its daemon's stdin; the program with the host
			select {
			case <-served:
			case <-time.After(3 * time.Second):
			}
			if !m.Isolate && cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // isolation off: the host leads its group
			}
			_ = cmd.Process.Kill()
			select { // (Wait's WaitDelay closes what a straggler still holds)
			case <-served:
			case <-time.After(5 * time.Second):
			}
			_ = cmd.Wait()
			if rl != nil {
				rl.Close()
			}
			release()
			m.dropLeaf(leaf)
		})
	}
	go func() {
		_ = conn.Serve()
		close(served)
		ended()
		go end()
	}()
	argv := o.program.argvFor(prov, nil)
	params, _ := json.Marshal(acp.SpawnParams{Argv: argv, Env: traceEnv(env), Cwd: start})
	if err := acp.Encode(stdin, &acp.Message{Method: acp.MXbinSpawn, Params: params}); err != nil {
		end()
		return nil, nil, &tracewire.Error{Message: "the trace reader did not start: " + err.Error()}
	}
	var init sdkacp.InitializeResult
	if err := conn.CallCtx(ctx, sdkacp.MInitialize, sdkacp.InitializeParams{ProtocolVersion: sdkacp.ProtocolVersion,
		ClientInfo: &sdkacp.Info{Name: "xbin", Version: Version}}, &init); err != nil {
		end()
		return nil, nil, &tracewire.Error{Message: "the trace reader did not start: " + err.Error()}
	}
	if sdkacp.TraceVersion(init.Meta) < 1 {
		end()
		return nil, nil, tracewire.Errorf(tracewire.Unsupported, prov.Name+" of this xbind keeps no trace of its model requests")
	}
	return conn, end, nil
}

// traceEnv is the trace reader's environment: the sandbox's (its HOME, the
// tile, the workspace), with no model, no key and no tile API in it, and
// its mode.
func traceEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "XBIN_LLM_") || k == "XBIN_TOKEN" || k == "XBIN_AGENT_MODE" || k == sdkacp.ConnectorKeyEnv || k == sdkacp.ConnectorURLEnv {
			continue
		}
		out = append(out, e)
	}
	return append(out, "XBIN_AGENT_MODE="+traceModeValue)
}

// CloseTraceReaders ends every trace reader now (xbind's shutdown, with
// FlushAgents; tests) and waits for each to be gone.
func (m *Manager) CloseTraceReaders() {
	t := &m.traces
	t.mu.Lock()
	var ends []func()
	for k, r := range t.m {
		select {
		case <-r.ready:
		default:
			continue // still starting: it ends idle, its first read done
		}
		r.dead = true
		if r.idle != nil {
			r.idle.Stop()
		}
		ends = append(ends, r.end)
		delete(t.m, k)
	}
	t.mu.Unlock()
	for _, end := range ends {
		end()
	}
}
