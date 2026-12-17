package acptest

// trace.go — the agent trace extension as xbin Agent serves it (D354,
// docs/protocol/trace.md §Transports), canned: --trace=<golden.json>
// advertises _meta.trace {v: 1} at initialize and answers
// _xbin/trace/<read> from the engine variant of
// sdk/acp/testdata/trace/golden.json — for the session it has open
// (another sessionId is not_found). body with a limit answers that many
// bytes of text, so a test can ask for a frame of the size it wants.
//
// With XBIN_AGENT_MODE=trace in its environment it plays the read-only
// trace mode of an ended session instead: initialize and the trace methods
// only (anything else "method not found"); a sessionId is answered when
// its database is in the state folder ($XDG_STATE_HOME, else
// $HOME/.local/state, /xbin-agent/<id>.db), else gone; and head's title
// says the mode it runs in and whether it was handed a model ("trace mode:
// <XBIN_AGENT_MODE>, llm: <XBIN_LLM_URL set>").

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// traceGolden is the canned trajectory, read once.
type traceGolden struct {
	once sync.Once
	err  error
	eng  map[string]json.RawMessage
	call map[string]json.RawMessage
}

func (g *traceGolden) load(path string) error {
	g.once.Do(func() {
		var doc struct {
			Engine map[string]json.RawMessage `json:"engine"`
		}
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &doc)
		}
		if err == nil && doc.Engine == nil {
			err = fmt.Errorf("%s: no engine trajectory", path)
		}
		if err == nil {
			err = json.Unmarshal(doc.Engine["call"], &g.call)
		}
		g.eng, g.err = doc.Engine, err
	})
	return g.err
}

// traceMode: this run plays the read-only trace mode.
func (f *fake) traceMode() bool { return f.getenv("XBIN_AGENT_MODE") == "trace" }

// traceRefusal is a refused read as the extension answers it.
func traceRefusal(code, msg string) *acp.Error {
	data, _ := json.Marshal(map[string]string{"error": msg, "code": code})
	rpc := -32000
	if code == "bad_request" {
		rpc = acp.CodeInvalidParams
	}
	return &acp.Error{Code: rpc, Message: msg, Data: data}
}

// traceRead answers one _xbin/trace/<read>.
func (f *fake) traceRead(m *acp.Message) (any, *acp.Error) {
	read := strings.TrimPrefix(m.Method, acp.MTracePrefix)
	if f.o.Trace == "" {
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method}
	}
	if err := f.golden.load(f.o.Trace); err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(m.Params, &p) != nil {
		return nil, traceRefusal("bad_request", "the params are no JSON object")
	}
	var sid string
	if json.Unmarshal(p["sessionId"], &sid) != nil || sid == "" {
		return nil, traceRefusal("bad_request", "no sessionId")
	}
	if f.analystMode() {
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method + " (an analysis session runs its one analysis)"}
	}
	if f.traceMode() {
		state := f.getenv("XDG_STATE_HOME")
		if state == "" {
			state = filepath.Join(f.getenv("HOME"), ".local", "state")
		}
		if _, err := os.Stat(filepath.Join(state, "xbin-agent", sid+".db")); err != nil {
			return nil, traceRefusal("gone", "no conversation "+sid+" is kept in this home")
		}
	} else {
		f.mu.Lock()
		open := f.sid
		f.mu.Unlock()
		if sid != open {
			return nil, traceRefusal("not_found", "no session "+sid+" in this agent process")
		}
	}
	num := func(k string) (int, bool) {
		var n int
		if raw, ok := p[k]; ok && json.Unmarshal(raw, &n) == nil {
			return n, true
		}
		return 0, false
	}
	switch read {
	case "keep", "analyses", "analysis": // the analyses xbind ran, kept beside the session (analyst.go)
		return f.analysesRead(read, sid, p)
	case "head":
		if !f.traceMode() {
			return f.golden.eng["head"], nil
		}
		var h map[string]any
		_ = json.Unmarshal(f.golden.eng["head"], &h)
		h["title"] = fmt.Sprintf("trace mode: %s, llm: %t", f.getenv("XBIN_AGENT_MODE"), f.getenv("XBIN_LLM_URL") != "")
		return h, nil
	case "call":
		n, ok := num("n")
		if !ok {
			return nil, traceRefusal("bad_request", "no n")
		}
		c, ok := f.golden.call[strconv.Itoa(n)]
		if !ok {
			return nil, traceRefusal("not_found", "no call "+strconv.Itoa(n))
		}
		return c, nil
	case "body":
		limit, ok := num("limit")
		if !ok {
			return f.golden.eng["body"], nil
		}
		n, _ := num("n")
		return map[string]any{"n": n, "wire": "client", "offset": 0, "end": limit, "total": limit,
			"sha256": strings.Repeat("0", 64), "text": strings.Repeat("x", limit), "truth": "exact"}, nil
	case "calls", "parts", "steps", "search", "findings":
		return f.golden.eng[read], nil
	}
	return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method}
}
