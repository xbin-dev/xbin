// tile_trace.go — xbin Agent's trace over ACP (D354, docs/protocol/trace.md
// §Transports): the methods _xbin/trace/<read>, client → agent, params the
// read's request object plus sessionId, result its answer; a refusal is a
// JSON-RPC error whose data is the TraceError (-32602 for bad_request,
// -32000 otherwise). Said in initialize's _meta.trace ({v: 1}).
//
// A live session's trace is read from its open database. A session this
// process does not hold — an ended one — is read from its file, opened
// read-only (no engine lock, no migration): what trace mode does.
//
// Trace mode (XBIN_AGENT_MODE=trace): xbind starts this program in an
// ended session's sandbox, as a resume would, with no model and no
// network, to read that session's trace (D78: nothing runs as xbind on the
// person's home). It answers initialize and the trace methods on stdio,
// nothing else, and exits when its stdin closes or after traceIdle with
// no request. Its one write: an analysis xbind hands it to keep in the
// session's database (_xbin/trace/keep, tile_analyses.go, D356) — the
// analyses' table alone, opened for that write.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// traceModeValue is XBIN_AGENT_MODE's value for trace mode (detectWsMode).
const traceModeValue = "trace"

// traceIdle: trace mode exits after this long without a request.
var traceIdle = 60 * time.Second

// traceMeta is what initialize's _meta says of the trace extension: its
// version, and that this program keeps the analyses xbind hands it
// (tile_analyses.go, D356).
var traceMeta = map[string]any{"v": traceProtocol, "analyses": tileAnalysesV}

// traceACPError is a refusal as a JSON-RPC error.
func traceACPError(e *traceErr) *acp.Error {
	code := -32000
	if e.Code == "bad_request" {
		code = acp.CodeInvalidParams
	}
	data, _ := json.Marshal(e)
	return &acp.Error{Code: code, Message: e.Message, Data: data}
}

// traceMethod: the read an ACP method names ("" when it is none).
func traceMethod(method string) string {
	read, ok := strings.CutPrefix(method, acp.MTracePrefix)
	if !ok {
		return ""
	}
	return read
}

// traceParams is a trace method's session.
type traceParams struct {
	SessionID string `json:"sessionId"`
}

// traceHandler answers one trace method: from the session's open database
// when this process holds it, else from its file, read-only.
func (s *tileServer) traceHandler(read string) tileHandler {
	return func(ctx context.Context, params json.RawMessage) (any, *acp.Error) {
		if tileAnalysesMethod(read) { // the analyses xbind ran of a session, kept here (tile_analyses.go, D356)
			out, terr := s.tileAnalyses(ctx, read, params)
			if terr != nil {
				return nil, traceACPError(terr)
			}
			return out, nil
		}
		var p traceParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, traceACPError(traceRefuse("bad_request", "bad params: %v", err))
		}
		var out json.RawMessage
		var terr *traceErr
		if ss := s.session(p.SessionID); ss != nil {
			out, terr = traceRead(ctx, ss.db, ss.root, true, read, params)
		} else {
			out, terr = traceFromFile(ctx, s.env.StateDir, p.SessionID, read, params)
		}
		if terr != nil {
			return nil, traceACPError(terr)
		}
		return out, nil
	}
}

// traceDBs are the sessions' databases opened read-only by this process.
var traceDBs struct {
	mu sync.Mutex
	m  map[string]*DB
}

// openTraceDB opens a session's database read-only: no lock, no
// migration, nothing written.
func openTraceDB(path string) (*DB, error) {
	traceDBs.mu.Lock()
	defer traceDBs.mu.Unlock()
	if d := traceDBs.m[path]; d != nil {
		return d, nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	d, err := openDBReadOnly(path)
	if err != nil {
		return nil, err
	}
	if traceDBs.m == nil {
		traceDBs.m = map[string]*DB{}
	}
	traceDBs.m[path] = d
	return d, nil
}

// closeTraceDBs closes them all.
func closeTraceDBs() {
	traceDBs.mu.Lock()
	defer traceDBs.mu.Unlock()
	for p, d := range traceDBs.m {
		_ = d.sql.Close()
		delete(traceDBs.m, p)
	}
}

// traceFromFile reads a session's trace from its file in the state folder.
func traceFromFile(ctx context.Context, dir, id, read string, params json.RawMessage) (json.RawMessage, *traceErr) {
	if !validTileSessionID(id) {
		return nil, traceRefuse("bad_request", "no session %q", id)
	}
	if dir == "" {
		return nil, traceRefuse("gone", "this agent has no home to read sessions from")
	}
	d, err := openTraceDB(filepath.Join(dir, id+".db"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, traceRefuse("gone", "the session %s is no longer kept", id)
	}
	if err != nil {
		return nil, traceRefuse("gone", "the session %s can't be read: %v", id, err)
	}
	root, _ := strconv.ParseInt(d.getSetting(setTileRoot), 10, 64)
	if root == 0 {
		return nil, traceRefuse("not_found", "the session %s holds no conversation", id)
	}
	return traceRead(ctx, d, root, false, read, params)
}

// openDBReadOnly opens a database to read only: no migration, no write,
// no lock of the engine's (a trace read of an ended session, tile_trace.go).
func openDBReadOnly(path string) (*DB, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)"}
	sq, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	sq.SetMaxOpenConns(1)
	if err := sq.Ping(); err != nil {
		sq.Close()
		return nil, err
	}
	return &DB{sql: sq, q: sq}, nil
}

// --- trace mode ---------------------------------------------------------------

// traceMain runs the process in trace mode; its exit code.
func traceMain() int {
	log.SetOutput(os.Stderr) // stdout carries ACP frames and nothing else
	_ = os.Unsetenv(wsModeEnv)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return traceServe(ctx, os.Stdin, os.Stdout, readTileEnv(os.Getenv))
}

// traceServe is trace mode over any pair of streams (tests run it over
// pipes): until in ends, ctx does, or traceIdle passes with no request.
func traceServe(ctx context.Context, in io.Reader, out io.Writer, env tileEnv) int {
	traceModeOn.Store(true)
	tileModeOn.Store(true) // its reads are xbin Agent's: the tile class, the tile's engine name
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(traceIdle, cancel)
	defer idle.Stop()
	o := newTileOut(out)
	conn := acp.NewConn(in, o)
	conn.OnBad = func(err error) { log.Printf("xbin agent (trace): %v", err) }
	var wg sync.WaitGroup
	conn.OnRequest = func(m *acp.Message) (any, *acp.Error) {
		idle.Reset(traceIdle)
		if m.Method == acp.MInitialize {
			return map[string]any{"protocolVersion": acp.ProtocolVersion, "agentCapabilities": map[string]any{},
				"authMethods": []any{}, "agentInfo": map[string]any{"name": "xbin-agent", "title": "xbin Agent (trace)", "version": tileVersion()},
				"_meta": map[string]any{"trace": traceMeta}}, nil
		}
		read := traceMethod(m.Method)
		if read == "" {
			return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method + " (this agent reads traces only)"}
		}
		wg.Add(1)
		id, params := m.ID, m.Params
		go func() {
			defer wg.Done()
			var p traceParams
			var res json.RawMessage
			var terr *traceErr
			switch err := json.Unmarshal(params, &p); {
			case err != nil:
				terr = traceRefuse("bad_request", "bad params: %v", err)
			case tileAnalysesMethod(read): // an analysis xbind ran, kept in the session's database (tile_analyses.go, D356)
				res, terr = tileAnalysesFile(env.StateDir, p.SessionID, read, params)
			default:
				res, terr = traceFromFile(ctx, env.StateDir, p.SessionID, read, params)
			}
			if terr != nil {
				_ = conn.Reply(id, nil, traceACPError(terr))
			} else {
				_ = conn.Reply(id, res, nil)
			}
			idle.Reset(traceIdle)
		}()
		return nil, nil
	}
	done := make(chan struct{})
	go func() {
		if err := conn.Serve(); err != nil {
			log.Printf("xbin agent (trace): reading stdin: %v", err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	waitGroupFor(&wg, 5*time.Second)
	closeTraceDBs()
	o.close(2 * time.Second)
	return 0
}
