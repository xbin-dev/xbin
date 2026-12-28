// tile_rpc.go — the ACP agent side of a tile's coding agent (D342):
// JSON-RPC 2.0 over the process's stdio, one frame per line (sdk/acp's
// codec), with xbind's own ACP client (sdk/acp) on the other end. Every
// frame this process writes — answers, notifications, its own requests —
// goes through one ordered queue (tileOut), so a turn's updates are on the
// wire before its prompt's answer, and nothing the engine does ever waits
// on stdout.
//
// Methods served: initialize, session/new, session/load, session/prompt,
// session/set_mode, session/set_config_option (model, effort),
// session/set_model, and the steering extension _session/steering; the
// notification session/cancel. Asked of the client:
// session/request_permission, elicitation/create (tile_perm.go); told:
// session/update (tile_updates.go).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// The steering extension's method (sdk/acp MSessionSteering).
const tileSteerMethod = acp.MSessionSteering

// tileServer is one process's ACP agent: its connection and its sessions.
type tileServer struct {
	env  tileEnv
	conn *acp.Conn
	out  *tileOut
	ctx  context.Context
	stop context.CancelFunc

	mu       sync.Mutex
	sessions map[string]*tileSession
	closing  bool
	forms    atomic.Bool    // the client takes form questions (initialize's clientCapabilities.elicitation.form)
	wg       sync.WaitGroup // request handlers in flight
	reqID    atomic.Int64   // this agent's own request ids (tileCall)
	analyst  bool           // the analyst mode: its methods alone (tile_analyst.go, D356)
}

func newTileServer(ctx context.Context, in io.Reader, out io.Writer, env tileEnv) *tileServer {
	ctx, stop := context.WithCancel(ctx)
	s := &tileServer{env: env, ctx: ctx, stop: stop, sessions: map[string]*tileSession{}}
	s.out = newTileOut(out)
	s.conn = acp.NewConn(in, s.out)
	s.conn.OnRequest = s.onRequest
	s.conn.OnNotify = s.onNotify
	s.conn.OnBad = func(err error) { log.Printf("xbin agent: %v", err) }
	return s
}

// serve runs until stdin ends or the process is told to stop, then closes
// every session (each engine stops and lets go of its database) and
// flushes what is still to be written.
func (s *tileServer) serve() int {
	done := make(chan struct{})
	go func() {
		if err := s.conn.Serve(); err != nil {
			log.Printf("xbin agent: reading stdin: %v", err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-s.ctx.Done():
	}
	s.mu.Lock()
	s.closing = true
	sessions := make([]*tileSession, 0, len(s.sessions))
	for _, ss := range s.sessions {
		sessions = append(sessions, ss)
	}
	s.mu.Unlock()
	s.stop() // handlers waiting on a turn or an answer give up
	for _, ss := range sessions {
		ss.close()
	}
	tileLocalStop()   // no command outlives its agent (tile_local.go)
	stopAllMCPStdio() // nor an MCP server it started (mcp_session.go)
	waitGroupFor(&s.wg, 5*time.Second)
	s.out.close(2 * time.Second)
	return 0
}

// waitGroupFor waits for wg, at most d.
func waitGroupFor(wg *sync.WaitGroup, d time.Duration) {
	ch := make(chan struct{})
	go func() { wg.Wait(); close(ch) }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	}
}

func (s *tileServer) session(id string) *tileSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

// --- incoming -----------------------------------------------------------------------

type tileHandler func(ctx context.Context, params json.RawMessage) (any, *acp.Error)

// onRequest runs on the read loop: initialize answers at once; the rest
// run on their own goroutine and answer when done (a prompt, when its
// turn ends), so the loop keeps reading — a cancel, a steer, the answer
// to a permission request.
func (s *tileServer) onRequest(m *acp.Message) (any, *acp.Error) {
	var h tileHandler
	switch {
	case s.analyst: // an analysis's session: its own methods alone (tile_analyst.go, D356)
		var res any
		var rerr *acp.Error
		if h, res, rerr = s.analystHandler(m); h == nil {
			return res, rerr
		}
	default:
		h = s.tileMethod(m)
		if h == nil {
			return s.tileAnswer(m)
		}
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "the agent is shutting down"}
	}
	s.wg.Add(1)
	s.mu.Unlock()
	id, params := m.ID, m.Params
	go func() {
		defer s.wg.Done()
		res, rerr := h(s.ctx, params)
		if rerr == nil && res == nil {
			res = map[string]any{}
		}
		_ = s.conn.Reply(id, res, rerr)
	}()
	return nil, nil
}

// tileAnswer is a tile-mode method answered at once on the read loop.
func (s *tileServer) tileAnswer(m *acp.Message) (any, *acp.Error) {
	switch m.Method {
	case acp.MInitialize:
		return s.initialize(m.Params)
	case acp.MAuthenticate:
		return map[string]any{}, nil // nothing to sign in to: the connector's key is the session's
	}
	return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method}
}

// tileMethod is a tile-mode method's handler, run off the read loop (nil:
// tileAnswer answers it).
func (s *tileServer) tileMethod(m *acp.Message) tileHandler {
	var h tileHandler
	switch m.Method {
	case acp.MInitialize, acp.MAuthenticate:
		return nil
	case acp.MSessionNew:
		h = s.sessionNew
	case acp.MSessionLoad:
		h = s.sessionLoad
	case acp.MSessionPrompt:
		h = s.withSession(func(ctx context.Context, ss *tileSession, p json.RawMessage) (any, *acp.Error) {
			return ss.prompt(ctx, p)
		})
	case acp.MSessionSetMode:
		h = s.withSession(func(ctx context.Context, ss *tileSession, p json.RawMessage) (any, *acp.Error) { return ss.setMode(p) })
	case acp.MSessionSetConfig:
		h = s.withSession(func(ctx context.Context, ss *tileSession, p json.RawMessage) (any, *acp.Error) {
			return ss.setConfig(p)
		})
	case "session/set_model": // ACP's unstable model method: the model option by another name
		h = s.withSession(func(ctx context.Context, ss *tileSession, p json.RawMessage) (any, *acp.Error) { return ss.setModel(p) })
	case tileSteerMethod:
		h = s.withSession(func(ctx context.Context, ss *tileSession, p json.RawMessage) (any, *acp.Error) { return ss.steer(p) })
	default:
		read := traceMethod(m.Method) // the trace extension, _xbin/trace/<read> (tile_trace.go, D354)
		if read == "" {
			return nil
		}
		h = s.traceHandler(read)
	}
	return h
}

func (s *tileServer) onNotify(m *acp.Message) {
	switch m.Method {
	case acp.MSessionCancel:
		var p acp.SessionIDParams
		if json.Unmarshal(m.Params, &p) == nil {
			if ss := s.session(p.SessionID); ss != nil {
				ss.cancel()
			}
		}
	}
}

// withSession resolves the request's sessionId.
func (s *tileServer) withSession(f func(context.Context, *tileSession, json.RawMessage) (any, *acp.Error)) tileHandler {
	return func(ctx context.Context, params json.RawMessage) (any, *acp.Error) {
		var p acp.SessionIDParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
		}
		ss := s.session(p.SessionID)
		if ss == nil {
			return nil, &acp.Error{Code: acp.CodeResourceNotFound, Message: fmt.Sprintf("no session %q in this agent process", p.SessionID)}
		}
		return f(ctx, ss, params)
	}
}

// tileVersion is this build's version for initialize's agentInfo: the
// module's, else its VCS revision.
func tileVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	for _, st := range bi.Settings {
		if st.Key == "vcs.revision" && len(st.Value) >= 12 {
			return st.Value[:12]
		}
	}
	return "dev"
}

// initialize answers with what this agent does: sessions that reopen
// (loadSession) and work in further directories (a session on several
// tiles), prompts with images and embedded files, MCP servers over
// stdio (every ACP agent's) and HTTP, no sign-in, and the steering
// extension (a message for the running turn: _session/steering), and the
// trace extension (_xbin/trace/<read>: tile_trace.go).
func (s *tileServer) initialize(params json.RawMessage) (any, *acp.Error) {
	var p acp.InitializeParams
	_ = json.Unmarshal(params, &p)
	s.forms.Store(p.ClientCapabilities.Elicitation != nil && p.ClientCapabilities.Elicitation.Form != nil)
	return map[string]any{
		"protocolVersion": acp.ProtocolVersion,
		"agentCapabilities": map[string]any{
			"loadSession":         true,
			"sessionCapabilities": map[string]any{"additionalDirectories": map[string]any{}},
			"promptCapabilities":  map[string]any{"image": true, "audio": false, "embeddedContext": true},
			"mcpCapabilities":     map[string]any{"http": true, "sse": false},
		},
		"authMethods": []any{},
		"agentInfo":   map[string]any{"name": "xbin-agent", "title": "xbin Agent", "version": tileVersion()},
		"_meta":       map[string]any{"steering": map[string]any{"supported": true}, "trace": traceMeta},
	}, nil
}

// --- outgoing requests ---------------------------------------------------------------

// errTileWithdrawn: a request this agent withdrew ($/cancel_request) —
// what it asked no longer applies.
var errTileWithdrawn = fmt.Errorf("withdrawn")

// tileCall is one request this agent sends its client and waits for: a
// permission or a question. Its id is the agent's own ("xa-req-N"), so
// it can be withdrawn by id ($/cancel_request) — when its turn is
// cancelled, or a steer answers it instead — and the client settles it as
// withdrawn.
type tileCall struct {
	srv *tileServer
	id  json.RawMessage
	ch  <-chan *acp.Message
}

func (s *tileServer) call(method string, params any) (*tileCall, error) {
	id, _ := json.Marshal("xa-req-" + strconv.FormatInt(s.reqID.Add(1), 10))
	c := &tileCall{srv: s, id: id, ch: s.conn.Expect(id)}
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	if err := s.conn.Send(&acp.Message{ID: id, Method: method, Params: raw}); err != nil {
		return nil, err
	}
	return c, nil
}

// wait is the client's answer: its result, errTileWithdrawn when it
// answered the withdrawal, or the error it answered; ctx ending withdraws
// the request and waits a moment for the client to settle it.
func (c *tileCall) wait(ctx context.Context, out any) error {
	select {
	case m, ok := <-c.ch:
		return c.result(m, ok, out)
	case <-ctx.Done():
	}
	c.withdraw()
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	select {
	case m, ok := <-c.ch:
		if err := c.result(m, ok, out); err != nil {
			return err
		}
	case <-t.C:
	}
	return errTileWithdrawn
}

func (c *tileCall) withdraw() {
	_ = c.srv.conn.Notify(acp.MCancelRequest, acp.CancelRequestParams{RequestID: c.id})
}

func (c *tileCall) result(m *acp.Message, ok bool, out any) error {
	switch {
	case !ok || m == nil:
		return io.ErrClosedPipe
	case m.Error != nil && m.Error.Code == acp.CodeRequestCancelled:
		return errTileWithdrawn
	case m.Error != nil:
		return m.Error
	case out != nil && len(m.Result) > 0:
		return json.Unmarshal(m.Result, out)
	}
	return nil
}

// --- the output queue ------------------------------------------------------------------

// tileOut is the process's stdout as the connection writes it: Write
// queues the frame and returns at once; one goroutine writes them out in
// order. A client that stops reading costs memory, never a stalled engine.
type tileOut struct {
	w      io.Writer
	mu     sync.Mutex
	cond   *sync.Cond
	q      [][]byte
	closed bool
	broken bool
	done   chan struct{}
}

func newTileOut(w io.Writer) *tileOut {
	o := &tileOut{w: w, done: make(chan struct{})}
	o.cond = sync.NewCond(&o.mu)
	go o.run()
	return o
}

func (o *tileOut) Write(p []byte) (int, error) {
	b := append([]byte(nil), p...)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return 0, io.ErrClosedPipe
	}
	if !o.broken {
		o.q = append(o.q, b)
		o.cond.Signal()
	}
	return len(p), nil
}

func (o *tileOut) run() {
	defer close(o.done)
	for {
		o.mu.Lock()
		for len(o.q) == 0 && !o.closed {
			o.cond.Wait()
		}
		q := o.q
		o.q = nil
		closed := o.closed
		o.mu.Unlock()
		for _, b := range q {
			if _, err := o.w.Write(b); err != nil {
				log.Printf("xbin agent: writing stdout: %v — frames are dropped from here on", err)
				o.mu.Lock()
				o.broken, o.q = true, nil
				o.mu.Unlock()
				break
			}
		}
		if closed {
			o.mu.Lock()
			rest := len(o.q)
			o.mu.Unlock()
			if rest == 0 {
				return
			}
		}
	}
}

// close writes out what is queued (at most d) and stops.
func (o *tileOut) close(d time.Duration) {
	o.mu.Lock()
	o.closed = true
	o.cond.Signal()
	o.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-o.done:
	case <-t.C:
	}
}
