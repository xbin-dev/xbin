package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
)

// Errors the Client returns that an API maps to a status.
var (
	ErrBusy              = errors.New("a turn is running — cancel it or wait for turn.end")
	ErrEnded             = errors.New("the agent session has ended")
	ErrResumeUnsupported = errors.New("this agent cannot reopen an earlier session (no loadSession capability) — start a new one")
	ErrNoElicitation     = errors.New("no such pending question")
	ErrCancelled         = errors.New("the prompt was cancelled before its turn started")
	ErrNotReady          = errors.New("the agent has not answered initialize yet")
	// ErrNotReopened: the agent answered session/load with an error of its
	// own — it couldn't reopen the earlier session. An agent keeps its own
	// copy of a conversation where it runs (in its home: Claude Code under
	// ~/.claude/projects, Codex under ~/.codex/sessions) and reopens it from
	// there alone; a transcript a client kept is not what it reads.
	ErrNotReopened = errors.New("the agent couldn't reopen this conversation: it keeps its own copy of a conversation where it runs (in its home), and couldn't find or read it there — start a new session")
)

// Config is one session's setup: which agent, where, and how it is started.
type Config struct {
	Provider Provider
	Mode     string            // requested mode ("" = Provider.DefaultMode, set like any other; "" there too = the agent's own)
	Options  map[string]string // requested config options at start (model, effort, …), applied after session/new
	ResumeID string            // the agent's own earlier session id to reopen (session/load) instead of starting fresh
	Cwd      string            // the agent's working directory (as the agent sees it)
	Dirs     []string          // more directories it works in (as it sees them): additionalDirectories on session/new and session/load, sent only to an agent that advertises them (Provider.ReachSetup)
	Env      []string          // the agent process env
	Argv     []string          // the agent command (Provider.Argv unless overridden)
	Spawn    Spawner           // how the process is started
	Perms    *Permissions      // the session's pending requests (the client files into it; required)
	Version  string            // clientInfo.version
	Log      func(string)      // a line for the session's text log (stderr, notes)
	Meta     map[string]string // free-form, for the embedder's own knobs (xbind: "tile")
	// SkipModeOptions: Options never set the agent's config option of
	// category mode — the mode is Mode's alone (an embedder that keeps some
	// modes to some people); such an entry is skipped and logged.
	SkipModeOptions bool
	// Strict: the session is opened for someone who isn't there to watch
	// it start (xbind: a person's workspace agent, whose start the person
	// approved as "this harness, in this mode"). Then the start is what was
	// asked for or it fails:
	//   - Mode must be in force: a session/set_mode the agent refuses ends
	//     the start (otherwise it is logged and the session runs in the
	//     agent's own mode);
	//   - Options sets only what can't change what the session does
	//     unasked — an option the agent reports under category "model" or
	//     "thought_level". One of any other category (mode, model_config,
	//     an adapter's own, none) ends the start; one the agent doesn't
	//     offer is skipped, as ever.
	// The shipped harnesses' options by category: claude-agent-acp model;
	// codex-acp model and reasoning effort (thought_level); opencode model
	// and its agents (mode); gemini none.
	Strict bool
	// Credential: the agent was started on a credential of the host's own
	// (credential.go) — its status probe isn't believed, a key it wants
	// through authenticate is handed over, and a refusal is reported. nil:
	// it signs in from its $HOME, as ever.
	Credential *Credential
	// MCPServers go to the agent with session/new and session/load (xbind:
	// the one stdio server of its own tools, D343). nil: none — the empty
	// list every session has always sent.
	MCPServers []MCPServer
}

// Process is a spawned agent as the client sees it: its stdio and a way to
// end it.
type Process struct {
	Stdin  io.WriteCloser
	Stdout io.Reader
	Stderr io.Reader // may be nil (already routed by the spawner)
	Wait   func() error
	Kill   func()
	// Off is Stdout's position in the agent's whole output: 0 for a fresh
	// process, where a reattached pipe resumes reading (ClientOptions.Attach).
	// Event.Wire.Off counts from it.
	Off int64
}

// Spawner starts the agent process for a Config: locally, in a sandbox, on
// another machine — anything that yields its stdio.
type Spawner func(ctx context.Context, cfg Config) (*Process, error)

// Elicitation is a question the agent is waiting on: an
// elicitation.request's payload, until it is answered. A form (the
// default) asks for values matching Schema; a url one (Mode "url", only
// with ElicitationCaps.URL advertised) asks the person to open URL — a
// device-code sign-in — and ends with the agent's elicitation/complete.
type Elicitation struct {
	EID           string          `json:"eid"`
	ToolCallID    string          `json:"toolCallId,omitempty"`
	Message       string          `json:"message"`
	Schema        json.RawMessage `json:"schema"`
	Mode          string          `json:"mode,omitempty"`          // "" (form) | "url"
	URL           string          `json:"url,omitempty"`           // url mode: what to open
	ElicitationID string          `json:"elicitationId,omitempty"` // url mode: the agent's id, named by elicitation/complete
}

// ClientOptions are an embedder's seams (NewWith). The zero value of every
// field is the default, and New is NewWith(ClientOptions{}).
type ClientOptions struct {
	// Caps is the clientCapabilities initialize advertises; nil =
	// DefaultCaps(). The Client serves no fs/* or terminal/* request itself
	// (it answers method-not-found): without a proxy between it and the
	// agent that does (xbind's in-sandbox host), advertise them false.
	Caps *ClientCapabilities
	// Drop hands one of a prompt's files to where the agent runs and
	// returns the path the agent finds it at (the prompt links it as
	// file://<path>). It may call the agent side over conn. Bounded by 30 s
	// per file. nil = a prompt with attachments is refused
	// (ErrUnsupportedContent).
	Drop func(ctx context.Context, conn *Conn, a Attachment) (path string, err error)
	// AuthHint is the text of an error the agent answered "auth required"
	// (-32000) to: msg is the agent's own message. It tells the person how
	// to sign in. nil = msg, ": ", and the provider's SignInHint ("the agent
	// isn't signed in — run: " and its LoginCmd).
	AuthHint func(cfg Config, msg string) string
	// OnExt sees a notification the client does not handle itself — an
	// extension such as xbind's _xbin/log from its in-sandbox host — and
	// reports whether it handled it. Runs on the read loop.
	OnExt func(cfg Config, m *Message) bool
	// OnExtRequest sees a request the client does not handle itself — an
	// extension such as xbind's _xbin/mcp, a call its in-sandbox host
	// relays — and reports whether it takes it. It runs on the read loop
	// and must not block: it answers through reply, once, now or later
	// from any goroutine. Not taken (or nil): method not found, as ever.
	OnExtRequest func(cfg Config, m *Message, reply func(result any, rerr *Error)) bool
	// Account hears what the agent says of its account and plan usage
	// (accountclient.go) — never an Event: who may see it is the
	// embedder's to decide. Runs on the read loop or a background ask; it
	// must not block. nil: none is asked for, and pushes are dropped.
	Account func(cfg Config, r AccountReport)
	// InlineBudget is how many bytes of images one prompt sends inline (as
	// image blocks the model sees); an image past it is a file only. 0 =
	// MaxInlineImagesBytes; negative = none inline.
	InlineBudget int
	// IDPrefix makes the client's request ids strings, "<prefix>-N"
	// (ConnOptions.IDPrefix), so a later process taking over the same agent
	// with another prefix never reuses one the agent may still answer.
	// "" = numbers, 1, 2, … (xbind's).
	IDPrefix string
	// Attach takes over a live session another process started (its
	// State(), kept with the agent's output offset): Start connects to the
	// running agent through the Spawner — which reattaches rather than
	// starts, with Process.Off where its reader resumes — and rebuilds the
	// session from the state with no handshake; the in-flight prompt's
	// response still ends its turn (Conn.Expect). The permissions the state
	// was waiting on are the embedder's to restore (Permissions.Restore).
	Attach *SessionState
	// AwaitLogin keeps the agent running when it refuses to open a session
	// because it is not signed in (-32000 from session/new or
	// session/load): Start still returns that error, the status is error
	// with the login, and Authenticate then signs in and opens the session.
	// false = Start closes the agent (xbind's).
	AwaitLogin bool
	// AwaitDevice is AwaitLogin for a provider whose device-code sign-in
	// this client can drive (Provider.Device, its method offered, url
	// questions advertised and PrivateURL): a start refused signed out
	// keeps the agent running for AuthenticateDevice (device.go); any other
	// provider's closes as ever.
	AwaitDevice bool
	// PrivateURL keeps url elicitations out of the event stream (device.go):
	// during AuthenticateDevice its one url question goes to its show
	// callback alone, accepted; at any other time one is declined. For an
	// embedder whose events others read — xbind's sessions have viewers and
	// a history — where a device code must reach only the person who asked.
	PrivateURL bool
}

// DefaultCaps is what a client advertises by default — xbind's: text files
// and terminals for the agent (its in-sandbox host serves those, not the
// Client), the adapters' tool-call extensions it renders (terminal output
// on a call, subagent transcripts: toolmeta.go) and form questions
// (elicit.go). A fresh value each call.
func DefaultCaps() ClientCapabilities {
	return ClientCapabilities{FS: FSCapabilities{ReadTextFile: true, WriteTextFile: true}, Terminal: true, Meta: clientMeta(),
		Elicitation: &ElicitationCaps{Form: &struct{}{}}}
}
