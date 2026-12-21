package acptest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// turnState is one running turn: a prompt's, or one a steer started.
type turnState struct {
	cancel  chan struct{}
	pending []string // steered in, not yet said
	steered []string // every steer the turn took
	// detach: the detach… script — a steer ends this turn and starts one
	// of the agent's own (moves.go); gone is closed when it has.
	detach bool
	gone   chan struct{}
}

type fake struct {
	o      Options
	conn   *acp.Conn
	getenv func(string) string
	done   chan struct{} // closed when Serve returns: sleeping scripts wake
	crash  chan int      // a script's exit code

	fileMu  sync.Mutex // the files under $HOME/.fakeacp
	stopped bool       // Serve returned: no more writes to them (under fileMu)

	mu        sync.Mutex
	mode      string
	model     string
	titled    bool
	cwd       string
	sid       string          // "fake-1"; --persist gives each session its own
	prompt    json.RawMessage // in-flight prompt id
	cur       *turnState      // the running turn
	signedIn  bool            // --require-login
	codexKey  string          // --codex-auth: the key signing it in (in memory)
	elicitURL bool            // the client takes URL elicitation (device code)
	devCancel chan struct{}   // the device sign-in under way: closed by the client's $/cancel_request for it
	devID     string          // its authenticate's request id (idKey form)
	termAuth  bool            // the client takes _meta terminal-auth
	asks      int             // perm2's requests so far (their ids: "perm2-<n>")
	// mcpServers: the session's, from session/new or session/load (mcp.go)
	mcpServers []acp.MCPServer

	golden traceGolden // --trace's answers (trace.go)

	// --account (account.go), under mu: turns that moved the usage, and the
	// 5-hour window a `quota N` set (quotaSet)
	quotaTurns int
	quotaFive  float64
	quotaSet   bool
	acct       string // accountMode's answer, once acctRead
	acctRead   bool
	// acctWire: held from reading the account or its usage to writing the
	// frame that says it (an answer or a push), so the order on the wire is
	// the order of the state (account.go); taken before mu
	acctWire sync.Mutex
}

func newFake(o Options) *fake {
	f := &fake{o: o, getenv: o.Getenv, mode: "ask", model: "fake-default", sid: "fake-1",
		done: make(chan struct{}), crash: make(chan int, 1)}
	if f.getenv == nil {
		f.getenv = os.Getenv
	}
	if o.StartMode != "" {
		f.mode = o.StartMode
	}
	if o.RequireLogin {
		f.signedIn = f.credentials()
		if o.CodexAuth {
			f.codexKey = f.codexStartKey()
		}
	}
	return f
}

func (f *fake) onRequest(m *acp.Message) (any, *acp.Error) {
	if strings.HasPrefix(m.Method, acp.MTracePrefix) { // trace.go
		return f.traceRead(m)
	}
	if f.traceMode() && m.Method != acp.MInitialize { // the read-only trace mode serves nothing else
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method}
	}
	if f.analystMode() && m.Method != acp.MInitialize && m.Method != acp.MSessionNew && m.Method != acp.MSessionPrompt { // analyst.go
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method + " (an analysis session runs its one analysis)"}
	}
	switch m.Method {
	case acp.MInitialize:
		f.clientCaps(m.Params)
		return f.withAccountCaps(f.initialize()), nil // auth.status, quota with --account (account.go)
	case acp.MAuthenticate:
		return f.authenticate(m)
	case acp.MSessionNew:
		if f.o.RequireLogin && f.o.CodexAuth { // codex refuses a session signed out
			if rerr := f.codexSignedOut(); rerr != nil {
				return nil, rerr
			}
		}
		var p acp.SessionNewParams
		_ = json.Unmarshal(m.Params, &p)
		if f.analystMode() { // the analysis it runs (analyst.go)
			f.analystNew(m.Params)
		}
		f.mu.Lock()
		f.cwd = p.Cwd
		f.mcpServers = mcpServersOf(p.MCPServers)
		if f.o.Persist {
			f.sid = f.newSession()
		}
		sid := f.sid
		f.mu.Unlock()
		go func() { // the adapters advertise their slash commands just after session/new
			f.sleep(50 * time.Millisecond)
			f.update(map[string]any{"sessionUpdate": acp.UpAvailableCmds, "availableCommands": fakeCommands})
			f.probeStatus()
			f.pushAccount() // --account: the account it runs on (account.go)
		}()
		return acp.SessionNewResult{SessionID: sid, Modes: f.modes(), ConfigOptions: f.configOptions()}, nil
	case acp.MSessionLoad:
		// resume: the prior turns stream back as session/update BEFORE the
		// answer — a user line and the agent's echo of it, tagged with the id
		if f.o.RequireLogin && f.o.CodexAuth {
			if rerr := f.codexSignedOut(); rerr != nil {
				return nil, rerr
			}
		}
		var p acp.SessionLoadParams
		_ = json.Unmarshal(m.Params, &p)
		f.mu.Lock()
		f.cwd = p.Cwd
		f.mcpServers = mcpServersOf(p.MCPServers)
		f.mu.Unlock()
		if f.o.Persist {
			if err := f.replay(p.SessionID); err != nil {
				return nil, &acp.Error{Code: acp.CodeResourceNotFound, Message: err.Error()}
			}
		} else {
			f.update(map[string]any{"sessionUpdate": acp.UpUserChunk, "content": acp.ContentBlock{Type: "text", Text: "resumed " + p.SessionID}})
			f.update(map[string]any{"sessionUpdate": acp.UpAgentChunk, "content": acp.ContentBlock{Type: "text", Text: "echo: resumed " + p.SessionID}, "messageId": "m0"})
		}
		go func() { f.sleep(50 * time.Millisecond); f.probeStatus() }()
		return acp.SessionLoadResult{Modes: f.modes(), ConfigOptions: f.configOptions()}, nil
	case acp.MSessionSetConfig:
		var p acp.SetConfigParams
		_ = json.Unmarshal(m.Params, &p)
		if p.ConfigID != "model" || (p.Value != "fake-default" && p.Value != "fake-fast") {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "unknown option or value"}
		}
		f.mu.Lock()
		f.model = p.Value
		f.mu.Unlock()
		opts := f.configOptions()
		f.update(map[string]any{"sessionUpdate": acp.UpConfigOption, "configOptions": opts})
		return acp.SetConfigResult{ConfigOptions: opts}, nil
	case acp.MSessionSetMode:
		var p acp.SetModeParams
		_ = json.Unmarshal(m.Params, &p)
		if f.o.RefuseMode { // --refuse-mode: it won't be put in another mode
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "this agent keeps its own mode"}
		}
		f.mu.Lock()
		f.mode = p.ModeID
		f.mu.Unlock()
		f.update(map[string]any{"sessionUpdate": acp.UpCurrentMode, "currentModeId": p.ModeID})
		return map[string]any{}, nil
	case acp.MSessionPrompt:
		var p acp.PromptParams
		_ = json.Unmarshal(m.Params, &p)
		if rerr := f.requireLogin(); rerr != nil {
			return nil, rerr
		}
		text, files := readPrompt(p.Prompt)
		f.record(map[string]any{"sessionUpdate": acp.UpUserChunk, "content": acp.ContentBlock{Type: "text", Text: text}})
		f.mu.Lock()
		f.prompt = m.ID
		t := &turnState{cancel: make(chan struct{}), gone: make(chan struct{}), detach: f.o.Steer && strings.HasPrefix(text, "detach")}
		f.cur = t
		f.mu.Unlock()
		go f.turn(t, text, files)
		return nil, nil
	case mSteering:
		if f.o.Steer {
			return f.steer(m)
		}
	case acp.MAuthState, acp.MQuota:
		if f.accountRequest(m) { // --account: answered there (account.go)
			return nil, nil
		}
	}
	return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method}
}

// modes is the session's modes: ask, (auto,) yolo.
func (f *fake) modes() *acp.SessionModes {
	modes := []acp.ModeEntry{{ID: "ask", Name: "Ask"}, {ID: "yolo", Name: "Yolo"}}
	if f.o.AutoMode {
		modes = []acp.ModeEntry{modes[0], {ID: "auto", Name: "Auto", Description: "Edits without asking; asks for the rest"}, modes[1]}
	}
	cur := "ask"
	if f.o.StartMode != "" { // --start-mode: the mode it opens in
		cur = f.o.StartMode
	}
	return &acp.SessionModes{CurrentModeID: cur, AvailableModes: modes}
}

// configOptions is the one advertised setting, with its current value.
func (f *fake) configOptions() []acp.ConfigOption {
	f.mu.Lock()
	cur := f.model
	f.mu.Unlock()
	return []acp.ConfigOption{{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cur,
		Options: []acp.ConfigValue{{Value: "fake-default", Name: "Fake (default)"}, {Value: "fake-fast", Name: "Fake fast"}}}}
}

func (f *fake) onNotify(m *acp.Message) {
	if m.Method == acp.MCancelRequest { // the client withdraws the device sign-in (auth.go)
		f.deviceCancelled(m.Params)
		return
	}
	if m.Method == acp.MSessionCancel {
		f.mu.Lock()
		var c chan struct{}
		if f.cur != nil {
			c = f.cur.cancel
		}
		f.mu.Unlock()
		if c != nil {
			select {
			case <-c:
			default:
				close(c)
			}
		}
		f.end("cancelled")
	}
}

// update sends a session/update (and, with --persist, records it).
func (f *fake) update(v any) {
	f.mu.Lock()
	sid := f.sid
	f.mu.Unlock()
	if !f.o.Persist {
		_ = f.conn.Notify(acp.MSessionUpdate, map[string]any{"sessionId": sid, "update": v})
		return
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	f.append(sid, raw)
	_ = f.conn.Notify(acp.MSessionUpdate, map[string]any{"sessionId": sid, "update": json.RawMessage(raw)})
}

// say is one agent message chunk; steers the running turn took come first.
func (f *fake) say(text string) {
	f.flushSteers()
	f.chunk(text)
}

func (f *fake) chunk(text string) {
	f.update(map[string]any{"sessionUpdate": acp.UpAgentChunk, "content": acp.ContentBlock{Type: "text", Text: text}, "messageId": "m"})
}

func (f *fake) end(reason string) {
	f.mu.Lock()
	id := f.prompt
	f.prompt = nil
	f.cur = nil
	f.mu.Unlock()
	if id != nil {
		_ = f.conn.Reply(id, acp.PromptResult{StopReason: reason}, nil)
	}
}

// sleep is a script's pause; it ends early when Serve returns.
func (f *fake) sleep(d time.Duration) {
	if f.o.wait != nil {
		f.o.wait(d)
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-f.done:
	}
}

// exit ends the agent with code, as a process exiting mid-turn would.
func (f *fake) exit(code int) {
	select {
	case f.crash <- code:
	default:
	}
}

// cancelled reports whether THIS turn was cancelled (c is the turn's own
// channel: a cancelled turn still sleeping must not see the next turn's).
func cancelled(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// readPrompt is a prompt's text (its text blocks) and a description of
// every other block — what the default script echoes: [image <type>
// <bytes>B], [resource <name> <bytes>B] for embedded text, [file <name>
// <bytes>B] for a resource_link, read from the path it names (the file the
// host dropped in the sandbox: the size proves it arrived).
func readPrompt(blocks []acp.ContentBlock) (string, []string) {
	var text []string
	var files []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			text = append(text, b.Text)
		case "image":
			raw, err := base64.StdEncoding.DecodeString(b.Data)
			if err != nil {
				files = append(files, "[image "+b.MimeType+" undecodable]")
				continue
			}
			files = append(files, fmt.Sprintf("[image %s %dB]", b.MimeType, len(raw)))
		case "resource":
			if b.Resource != nil {
				files = append(files, fmt.Sprintf("[resource %s %dB]", path.Base(b.Resource.URI), len(b.Resource.Text)))
			}
		case "resource_link":
			u, err := url.Parse(b.URI)
			if err != nil || u.Scheme != "file" {
				files = append(files, "[link "+b.URI+"]")
				continue
			}
			data, err := os.ReadFile(u.Path)
			if err != nil {
				files = append(files, "[file "+b.Name+" unreadable]")
				continue
			}
			files = append(files, fmt.Sprintf("[file %s %dB]", b.Name, len(data)))
		default:
			files = append(files, "["+b.Type+"]")
		}
	}
	return strings.Join(text, "\n"), files
}

func strp(s string) *string { return &s }
