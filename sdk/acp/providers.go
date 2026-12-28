package acp

import (
	"slices"
	"strings"
)

// Provider.Docs.
const (
	DocsUp   = "up"   // up to the filesystem's root
	DocsRepo = "repo" // up to its git repository's (codex; opencode, which goes on to $HOME for one that lies in it)
)

// Provider is one coding-agent CLI a client can drive through its ACP
// adapter. Auth is the CLI's own: the adapter signs in from the $HOME it
// runs with, so a login done once there (LoginCmd in a terminal, or Signin
// driven for a person) serves every session with that $HOME. The JSON form
// is what xbind's GET /agent/providers serves (id, name, login, modes,
// defaultMode, signin); the rest is the runner's.
type Provider struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Driver string   `json:"-"`     // the protocol: "acp"
	Argv   []string `json:"-"`     // the adapter's command where the agent runs
	Login  string   `json:"login"` // how to sign the CLI in, for a person to read
	// Modes the provider advertises, in display order; Explicit ones
	// (bypass/full access) are never defaults and must be asked for by name.
	Modes       []Mode            `json:"modes"`
	DefaultMode string            `json:"defaultMode"` // "" = whatever the agent reports current
	Env         map[string]string `json:"-"`           // extra env the adapter wants (mode hints)
	// MCPEnv is what the CLI needs in its environment to start the MCP
	// servers a session names (Config.MCPServers): an embedder that passes
	// some adds it. Gemini CLI starts none in a folder it doesn't trust
	// (0.73.0: its MCP client manager returns before connecting, and says
	// nothing), and xbind's sandbox already bounds the folder (D343).
	MCPEnv map[string]string `json:"-"`
	// SessionMeta rides session/new and session/load as _meta: per-adapter
	// knobs the protocol has no field for (claude: the thinking display).
	SessionMeta map[string]any `json:"-"`
	// Docs is which AGENTS.md (or CLAUDE.md) the CLI reads by itself, from the
	// directory it starts in up: DocsUp every one, DocsRepo those of its git
	// repository, "" none (Gemini CLI's own GEMINI.md is another file). A
	// host whose rules lie further up has to say where they are.
	Docs string `json:"-"`
	// LoginCmd is a shell command line that signs the CLI in, run in a
	// terminal where the agent runs (its $HOME keeps the login); it prints a
	// URL or a code rather than opening a browser.
	LoginCmd string `json:"-"`
	// Logout is the shell line that signs the CLI's own login out of the
	// $HOME it runs with ("" none known): what a client runs, in a session
	// of the person's, to end a home login — the CLI's own act, never a
	// file a host deletes.
	Logout string `json:"-"`
	// Signin is the sign-in a client can drive for a person without showing
	// them a terminal (signin.go): the command and how to read its output.
	// nil: none — the person signs in at a terminal (Login). Shared:
	// read-only.
	Signin *Signin `json:"signin,omitempty"`
	// Device is the device-code sign-in the adapter runs itself, its page
	// and code reaching the client as a url elicitation (device.go) — for
	// a client that advertises url elicitations and keeps them private.
	// The login lands where the CLI keeps it ($HOME, LoginFiles). nil: none.
	// Shared: read-only.
	Device *DeviceSignin `json:"device,omitempty"`
	// Mint is a sign-in driven the same way that prints a long-lived
	// credential instead of keeping a login in $HOME (Signin.Token says what
	// it looks like): claude's `claude setup-token`. A client keeps it as
	// the person's own secret and hands it to the CLI in its environment
	// (Keys). nil: none. Shared: read-only.
	Mint *Signin `json:"-"`
	// Keys are the environment variables the CLI reads a credential from —
	// a token Mint printed, or a key the person pastes — in the order a
	// client offers them (KeyFor). Shared: read-only.
	Keys []Key `json:"-"`
	// AuthFile is where the CLI writes an API key handed to its adapter
	// through ACP authenticate, as a shell word ($HOME, $CODEX_HOME):
	// codex's auth.json. "" for a CLI that keeps such a key in memory only.
	// A client that hands over a key it keeps elsewhere removes the file
	// once the adapter took it (codex keeps it in memory then — 0.177.4
	// checked: with the file gone, the session's next turn still went out
	// on the key); the file would otherwise outlive the client's own
	// forgetting of the key.
	AuthFile string `json:"-"`
	// LoginFiles are where the CLI keeps the login it signs in from (the
	// one LoginCmd or Signin leaves in $HOME), as shell words ($HOME,
	// $CODEX_HOME, …). A client that copies a $HOME — a sandbox cloned
	// from another — removes them in the copy: two copies of one login
	// share a refresh token, and the one that refreshes first signs the
	// other out.
	LoginFiles []string `json:"-"`
	// KeyHome is where the CLI writes a key handed to it through ACP
	// authenticate (AuthFile, taken apart): a host that keeps the key
	// itself points the variable at a directory private to the session
	// (credential.go). nil for a CLI that keeps such a key in memory.
	KeyHome *KeyHome `json:"-"`
	// Bins are the executables the provider needs on PATH: the adapter
	// first, then the CLI LoginCmd runs when that is another one.
	Bins []string `json:"-"`
	// AutoMode is the provider's auto-edit mode — edits go ahead, anything
	// else still asks — one of Modes and never an Explicit one; "" when it
	// has none.
	AutoMode string `json:"-"`
	// ApproveMode is the mode that asks before every edit and command (a
	// person's "Always approve"); PlanMode the one that plans without
	// changing anything (a plan-only delegation). Both are among Modes and
	// never Explicit; "" when the provider has none — it asks as its own
	// settings say.
	ApproveMode string `json:"-"`
	// AskModes are more modes in which the harness asks before every edit
	// and command (Asks), for a harness whose modes aren't in Modes.
	AskModes []string `json:"-"`
	PlanMode string   `json:"-"`
	// SafeModes are modes outside Modes this catalog knows never take the
	// agent past its own asks (Safe): the ones an adapter speaks only as a
	// config option of category mode (opencode's build and plan agents).
	SafeModes []string `json:"-"`
	// OptionModes maps a permission option that switches the session's mode
	// without naming it to the mode it switches to: a plan approval's
	// options (claude-agent-acp's "Yes, and bypass permissions" is
	// exit-plan-bypass). A consumer that keeps some modes to some people
	// judges such an option by its mode (Safe).
	OptionModes map[string]string `json:"-"`
	// Connector is how the CLI is pointed at an LLM connector — an
	// OpenAI-compatible endpoint a host serves in place of the vendor's —
	// from its environment alone (connector.go: ConnectorEnv renders it).
	// nil: it can't be (gemini speaks Google's wire only). Shared:
	// read-only.
	Connector *Connector `json:"-"`
	// Reach is how the CLI is told the directories a sandbox bounds outside
	// its working directory, so that it doesn't stop to ask about them
	// (reach.go: ReachSetup renders it for one session in a sandbox). nil:
	// nothing to tell it. Shared: read-only.
	Reach *Reach `json:"-"`
	// InSandbox is how its modes differ in a confined sandbox (reach.go:
	// Confined renders the provider as it is there); nil: they don't.
	// Shared: read-only.
	InSandbox *InSandbox `json:"-"`
	// HostProgram: its program is the host's own build, not a CLI on an
	// image's PATH. Argv[0] only names it: the host puts its own program
	// in its place (xbind binds the release's build into the session's
	// sandbox, D342), and its version is the host's. Providers leaves such
	// an entry out — a tile that runs coding agents in sandboxes of its own
	// has no such program to run — and Catalog has it.
	HostProgram bool `json:"hostProgram,omitempty"`
	// ConnectorOnly: it runs on a host's LLM connector and on nothing else.
	// It has no sign-in of any kind (no Login, Signin, Mint, Keys or
	// LoginFiles) and its Connector is not Additive: a host serves every
	// session of it by the connector, or doesn't start it — it is
	// unavailable wherever the connector can't serve the person.
	ConnectorOnly bool `json:"connectorOnly,omitempty"`
}

// Key is one environment variable a CLI takes a credential from.
type Key struct {
	Env   string `json:"env"`   // CLAUDE_CODE_OAUTH_TOKEN, ANTHROPIC_API_KEY, …
	Label string `json:"label"` // for people: "Anthropic API key"
	// Kind is "setup-token" (a token Mint prints, or one pasted that Prefix
	// says is such), "api-key", or "access-token" (a ChatGPT workspace's
	// at-… token for Codex).
	Kind string `json:"kind"`
	// Prefix: a pasted value that starts with it goes here (the first such
	// in Keys wins); "" takes a value no prefix claims.
	Prefix string `json:"prefix,omitempty"`
	// Login is the CLI's own login that takes this credential on its stdin
	// (codex login --with-access-token): a host that keeps the credential
	// runs it once before the adapter starts, its home the session's private
	// KeyHome directory, and gives the agent neither the variable nor the
	// key through authenticate — the CLI reads the file its login wrote.
	// The credential is in no process argument. nil: the variable (or
	// authenticate, under KeyHome) carries it.
	Login []string `json:"-"`
}

// KeyFor is the key of p's Keys a pasted value goes to: the first whose
// Prefix it starts with, else the first with none (false: p takes no
// pasted credential, or none fits).
func (p Provider) KeyFor(value string) (Key, bool) {
	for _, k := range p.Keys {
		if k.Prefix != "" && strings.HasPrefix(value, k.Prefix) {
			return k, true
		}
	}
	for _, k := range p.Keys {
		if k.Prefix == "" {
			return k, true
		}
	}
	return Key{}, false
}

// claudeKeys: a setup-token (any sk-ant-oat token) as
// CLAUDE_CODE_OAUTH_TOKEN — it outranks a $HOME login — and any other value
// as ANTHROPIC_API_KEY.
var claudeKeys = []Key{{Env: "CLAUDE_CODE_OAUTH_TOKEN", Label: "Claude subscription token (claude setup-token)", Kind: "setup-token", Prefix: "sk-ant-oat"},
	{Env: "ANTHROPIC_API_KEY", Label: "Anthropic API key", Kind: "api-key"}}

// codexDevice is codex-acp 2.15.0's chat-gpt-device-code, offered to a
// client that advertises url elicitations: the app-server's device login
// (codex 0.177.4), whose page is {issuer}/codex/device on the default
// issuer https://auth.openai.com and whose code lives 15 minutes; its
// warning is the CLI's own (`codex login --device-auth` prints it), and a
// provider that hasn't switched device codes on for the account answers
// "device code login is not enabled for this Codex server" (all read from
// the pinned binary). The page and the code reach only the person who
// asked (device.go).
var codexDevice = &DeviceSignin{Method: "chat-gpt-device-code", Label: "Sign in with ChatGPT",
	Page: "https://auth.openai.com/codex/device", TTL: 15 * 60,
	Warn:    "Continue only if you started this login in Codex. If a website or another person gave you this code, cancel.",
	Enable:  "Device-code sign-in is switched off for this ChatGPT account: switch it on in ChatGPT's security settings (a workspace's admin switches it on for a ChatGPT workspace), then try again.",
	Refused: "device code login is not enabled"}

// Mode is one of a provider's session modes.
type Mode struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Explicit bool   `json:"explicit,omitempty"`
}

// XbinAgentID is xbin Agent's provider id (D342): the catalog's first
// entry, whose program is the host's own (HostProgram) and which runs on a
// host's LLM connector alone (ConnectorOnly). Code that treats xbin Agent
// apart from the other coding agents names it by this constant.
const XbinAgentID = "xbin"

var catalog = []Provider{
	// xbin Agent (D342): the agent template's engine — the workspace
	// agent's own build — started in tile mode (XBIN_AGENT_MODE=tile): one
	// ACP agent on its stdio, inside the tile's sandbox like the others. Its
	// program is the host's (HostProgram): xbind binds the release's build
	// into the session's sandbox and starts it alone, with no arguments. It
	// runs on the workspace's models only (ConnectorOnly): the connector's
	// address, the session's key, the default model and the models with
	// their context windows reach it in its environment (xbinConnector). Its
	// two modes: auto works through a task without asking — what a session
	// in a confined sandbox opens in (InSandbox, D312: the sandbox bounds
	// what it reaches) — and ask, a permission request before each change:
	// what it opens in outside one, and a person's "Always approve"
	// (ApproveMode). It keeps its sessions in the person's home
	// (~/.local/state/xbin-agent/) and reopens them (session/load).
	{ID: XbinAgentID, Name: "xbin Agent", Driver: "acp", Argv: []string{"xbin-agent"},
		Modes:       []Mode{{ID: "auto", Name: "Work without asking"}, {ID: "ask", Name: "Ask before changes"}},
		DefaultMode: "ask", AutoMode: "auto", ApproveMode: "ask",
		Env:         map[string]string{"XBIN_AGENT_MODE": "tile"},
		HostProgram: true, ConnectorOnly: true, Connector: xbinConnector, Reach: xbinReach, Docs: DocsUp,
		InSandbox: &InSandbox{DefaultMode: "auto"}},
	// No CLAUDE_CODE_REMOTE in Env (D178): it made the adapter offer its
	// full-screen `--cli` sign-in, and it puts Claude Code itself — which
	// inherits the adapter's env — in Anthropic's own remote-session mode
	// (auto memory off, a 2-minute API timeout, a settings defaultMode of
	// bypassPermissions refused). Without it the adapter offers `auth login`.
	{ID: "claude", Name: "Claude Code", Driver: "acp", Argv: []string{"claude-agent-acp"}, Login: "claude auth login",
		Modes: []Mode{{ID: "default", Name: "Ask before acting"}, {ID: "acceptEdits", Name: "Accept edits"}, {ID: "plan", Name: "Plan"},
			{ID: "auto", Name: "Auto"}, {ID: "bypassPermissions", Name: "Bypass permissions", Explicit: true}},
		DefaultMode: "default", Signin: claudeSignin, Docs: DocsUp,
		// recent models default thinking.display to "omitted" (signature-only
		// blocks, no text → no thought chunks); summarized makes it stream.
		// Claude Code reads an AGENTS.md only where no CLAUDE.md is in or above
		// its directory — and every workspace root has one, so a tile's own went
		// unread; with instructionFiles it reads both, each file once also where
		// one links to or imports the other (seen offline with 0.117.1 and a
		// scripted model). 0.81.1, for a base image a tile still pins, takes the
		// setting and does nothing with it; as a JSON string either refuses the
		// session
		SessionMeta: map[string]any{"claudeCode": map[string]any{"options": map[string]any{
			"thinking": map[string]any{"type": "adaptive", "display": "summarized"},
			"settings": map[string]any{"pluginConfigs": map[string]any{"cc-plugin-agents-md@builtin": map[string]any{
				"options": map[string]any{"instructionFiles": "claude-md-and-agents-md"}}}}}}},
		// a terminal's sign-in (D178; Signin is the one a client drives), Mint
		// the long-lived token and Keys where a saved credential goes (D179)
		LoginCmd: "claude auth login", Bins: []string{"claude-agent-acp", "claude"}, AutoMode: "acceptEdits",
		Mint: claudeSetupToken, Keys: claudeKeys, LoginFiles: []string{`${CLAUDE_CONFIG_DIR:-$HOME/.claude}/.credentials.json`},
		ApproveMode: "default", PlanMode: "plan", Connector: claudeConnector, Reach: claudeReach,
		// its ExitPlanMode approval's options: claude-agent-acp 0.117.1 offers
		// exit-plan-default, exit-plan-auto and exit-plan-bypass (where the
		// session offers those modes; exit-plan-accept-edits where it offers
		// neither) beside reject — read from it and seen live in plan mode
		// with a scripted model; the exit-plan-clear-* ones are 0.81's, kept
		// for a base image a tile still pins
		OptionModes: map[string]string{"exit-plan-default": "default", "exit-plan-accept-edits": "acceptEdits",
			"exit-plan-clear-accept-edits": "acceptEdits", "exit-plan-auto": "auto", "exit-plan-clear-auto": "auto",
			"exit-plan-bypass": "bypassPermissions", "exit-plan-clear-bypass": "bypassPermissions"}},
	// codex-acp 2.15.0's four modes, with codex 0.177.4 — what each does
	// where its own sandbox works read from the adapter's mode table (no
	// box at hand lets that sandbox start: not docker's, not xbind's), and
	// each run through a whole turn (an edit, a command) in xbind's tile
	// sandbox on a real model (test/llm TestHarnessReal):
	//   - read-only (the adapter's "Read-only"): Codex's read-only sandbox,
	//     approval on request — an edit asks, a command that only reads
	//     runs unasked;
	//   - workspace-write ("Workspace access", new in 2.x — what 1.13.1's
	//     read-only was): its workspace-write sandbox — an edit or a command
	//     in its directory and /tmp goes ahead, a write elsewhere or the
	//     network asks;
	//   - agent ("Auto review"): that sandbox, and what would ask goes to
	//     its guardian, a model;
	//   - agent-full-access: no sandbox of its own, never asks.
	// The adapter opens a session in agent by itself; the catalog's default
	// is read-only, set as asked (Config.Mode). Where its own sandbox works
	// none asks before every edit and command: no ApproveMode, PlanMode or
	// AskModes (its Plan is a separate option, collaboration_mode). Inside
	// xbind's sandbox its own can't start and every edit and command
	// escalates: read-only and workspace-write asked the person for each
	// (seen live), agent handed each to the guardian (none reached the
	// person). In a confined sandbox (InSandbox) its full access lifts only
	// its own sandbox and asks nothing more, so that is where it starts and
	// works there. Its Login is the device-code line, as LoginCmd: a client
	// runs Login in a terminal on the tile (the Agent tab's "Use a terminal
	// instead"), and a bare `codex login` waits for a browser to come back to
	// the sandbox's own localhost, which the person's browser can't reach.
	{ID: "codex", Name: "Codex", Driver: "acp", Argv: []string{"codex-acp"}, Login: "codex login --device-auth",
		Modes: []Mode{{ID: "read-only", Name: "Ask for approval"}, {ID: "workspace-write", Name: "Workspace access"},
			{ID: "agent", Name: "Approve for me"}, {ID: "agent-full-access", Name: "Full access", Explicit: true}},
		DefaultMode: "read-only", Docs: DocsRepo, Env: map[string]string{"NO_BROWSER": "1"},
		LoginCmd: "codex login --device-auth", Logout: "codex logout", Bins: []string{"codex-acp", "codex"}, AutoMode: "agent",
		Device: codexDevice,
		// codex's app-server reads no CODEX_API_KEY at start: a key goes
		// through authenticate, which writes it to auth.json (its file store)
		// and a ChatGPT workspace's access token (Business and Enterprise: an
		// at-… token a workspace member makes on the admin console's Access
		// tokens page, once its owner allows them) is read by no variable of
		// the app-server's either (CODEX_ACCESS_TOKEN set, account/read
		// still answers no account — 0.177.4, tried offline): the CLI's own
		// `codex login --with-access-token` takes it on stdin, into the
		// session's private CODEX_HOME
		Keys: []Key{{Env: "CODEX_API_KEY", Label: "OpenAI API key", Kind: "api-key"},
			{Env: "CODEX_ACCESS_TOKEN", Label: "ChatGPT workspace access token", Kind: "access-token", Prefix: "at-",
				Login: []string{"codex", "login", "--with-access-token"}}},
		AuthFile:   `${CODEX_HOME:-$HOME/.codex}/auth.json`,
		KeyHome:    &KeyHome{Env: "CODEX_HOME", Dir: `$HOME/.codex`, File: "auth.json"},
		LoginFiles: []string{`${CODEX_HOME:-$HOME/.codex}/auth.json`},
		Connector:  codexConnector, Reach: codexReach,
		InSandbox: &InSandbox{DefaultMode: "agent-full-access", AutoMode: "agent-full-access", Ordinary: []string{"agent-full-access"}}},
	{ID: "gemini", Name: "Gemini CLI", Driver: "acp", Argv: []string{"gemini", "--acp"}, Login: "gemini (then choose Login with Google)",
		Modes: []Mode{{ID: "default", Name: "Ask before acting"}, {ID: "autoEdit", Name: "Auto edit"}, {ID: "plan", Name: "Plan"},
			{ID: "yolo", Name: "Auto-approve everything", Explicit: true}},
		LoginCmd: "NO_BROWSER=true gemini", Bins: []string{"gemini"}, AutoMode: "autoEdit",
		Keys:        []Key{{Env: "GEMINI_API_KEY", Label: "Gemini API key", Kind: "api-key"}},
		LoginFiles:  []string{`$HOME/.gemini/oauth_creds.json`},
		ApproveMode: "default", PlanMode: "plan", Reach: geminiReach,
		MCPEnv: map[string]string{"GEMINI_CLI_TRUST_WORKSPACE": "true"}},
	{ID: "opencode", Name: "OpenCode", Driver: "acp", Argv: []string{"opencode", "acp"}, Login: "opencode auth login",
		LoginCmd: "opencode auth login", Bins: []string{"opencode"}, Docs: DocsRepo,
		// opencode 1.x's login file; 2.5.1 imports it once and keeps a
		// sign-in as a row of opencode.db beside its sessions, with no file
		// of its own — so a 2.5.1 login is neither seen (HasOwnLogin) nor
		// removed from a copied home (read from 2.5.1, its auth login run)
		LoginFiles: []string{`${XDG_DATA_HOME:-$HOME/.local/share}/opencode/auth.json`}, Connector: opencodeConnector, Reach: opencodeReach,
		// the provider keys opencode reads from its environment (2.5.1:
		// each, set alone, adds its provider to the model option)
		Keys: []Key{{Env: "ANTHROPIC_API_KEY", Label: "Anthropic API key", Kind: "api-key", Prefix: "sk-ant-"},
			{Env: "OPENROUTER_API_KEY", Label: "OpenRouter API key", Kind: "api-key", Prefix: "sk-or-"},
			{Env: "OPENAI_API_KEY", Label: "OpenAI API key", Kind: "api-key", Prefix: "sk-"},
			{Env: "GOOGLE_GENERATIVE_AI_API_KEY", Label: "Google AI API key", Kind: "api-key", Prefix: "AIza"},
			{Env: "GROQ_API_KEY", Label: "Groq API key", Kind: "api-key", Prefix: "gsk_"},
			{Env: "XAI_API_KEY", Label: "xAI API key", Kind: "api-key", Prefix: "xai-"}},
		// its build and plan agents, as its config option of category mode:
		// neither asks before every edit and command. As read from opencode
		// 2.5.1's own agent table (and seen with a scripted model): every
		// agent starts from {"*": "allow"}, asking only before a .env file is
		// read (1.18.32 also asked for paths outside the project); build adds
		// nothing that asks (its write went ahead); plan denies edits but its
		// own plan files, now in $HOME/.opencode/plan (a write in the project
		// was refused), and still runs every command and fetches every page
		// unasked. And a tile's own opencode.json, .opencode/ config, agents
		// and plugins load into the session (a project permission and
		// enabled_providers took effect) — a writer to the tile can loosen any
		// agent — so no mode of it is one xbin can vouch for: no AskModes
		// (D250 review M2). Both are Safe: neither is a bypass the catalog
		// keeps from people. 2.5.1 takes session/set_mode for them (answers
		// {} with no current_mode_update: the client marks its option).
		SafeModes: []string{"build", "plan"}},
}

// Catalog is every provider this package knows, in display order: xbin
// (xbin Agent, whose program is the host's own: HostProgram), claude,
// codex, gemini, opencode. A host that runs its own build of xbin Agent —
// xbind — offers from it. A fresh slice each call; the entries' slices and
// maps are shared — treat them as read-only.
func Catalog() []Provider { return append([]Provider(nil), catalog...) }

// Providers is the catalog's coding-agent CLIs that run from an image's
// PATH, in display order: claude, codex, gemini, opencode — what a tile
// that runs coding agents in sandboxes of its own (a sandbox manager, the
// agent template's coding agents) offers. An entry whose program is the
// host's (HostProgram: xbin Agent) is left out: no image carries it, so a
// tile built against this SDK offers nothing it can't run, as before D342.
// A fresh slice each call; the entries' slices and maps are shared — treat
// them as read-only.
func Providers() []Provider {
	out := make([]Provider, 0, len(catalog))
	for _, p := range catalog {
		if !p.HostProgram {
			out = append(out, p)
		}
	}
	return out
}

// Fake is the scripted test agent (hack/fakeacp, sdk/acp/acptest) as a
// provider, run as argv: id "fake", modes ask, auto and yolo (explicit),
// signed in by "<argv[0]> login" (its login: $HOME/.fakeacp/credentials,
// --require-login's). A consumer offers it only where a test
// fixture advertises it (a sandbox manager's hello); it is never in the
// catalog. It takes an LLM connector the way codex does — its variables
// replace the sign-in, set only when the connector serves the session
// (FAKEACP_LLM_MODEL names the default model, FAKEACP_LLM_ONLY=1 says the
// connector alone may serve; its `llm-call` script calls the endpoint) — or, with --llm-additive in argv, the way opencode does:
// always declared, the model only when the connector serves. With
// --no-default-mode in argv its entry names no default, approve or plan
// mode (a start that names no mode opens as the agent opens itself), its
// one asking mode in AskModes; with --no-asking-mode, none that asks
// either — as OpenCode's entry is. With --reach in argv it has a Reach: a
// sandboxed session's directories as additionalDirectories, and in
// FAKEACP_REACH (joined by ':'), for a test to read; confined, a session
// _meta of {"fakeacp":{"confined":true}} too.
func Fake(argv []string) Provider {
	p := Provider{ID: "fake", Name: "Fake agent (tests)", Driver: "acp", Argv: append([]string(nil), argv...),
		Modes:       []Mode{{ID: "ask", Name: "Ask before acting"}, {ID: "auto", Name: "Auto"}, {ID: "yolo", Name: "Yolo", Explicit: true}},
		DefaultMode: "ask", AutoMode: "auto", ApproveMode: "ask", PlanMode: "ask",
		LoginFiles: []string{`$HOME/.fakeacp/credentials`},
		Connector: &Connector{Wire: WireChat, Additive: slices.Contains(argv, "--llm-additive"), Never: []string{"FAKE_API_KEY"}, ModelOption: "model",
			env: func(c ConnectorParams, def bool) map[string]string {
				out := map[string]string{}
				if def && c.Model != "" {
					out["FAKEACP_LLM_MODEL"] = c.Model
				}
				if def && c.Only {
					out["FAKEACP_LLM_ONLY"] = "1" // the connector alone may serve: said, for a test to read
				}
				return out
			}}}
	if len(argv) > 0 {
		p.Login = argv[0] + " login"
		p.LoginCmd, p.Bins = p.Login, []string{argv[0]}
	}
	if slices.Contains(argv, "--no-default-mode") {
		// no default mode — it opens as it opens itself — and no mode a consumer may pick for it as "the
		// one that asks" by its approve or plan name: its one asking mode is in AskModes
		p.DefaultMode, p.ApproveMode, p.PlanMode, p.AskModes = "", "", "", []string{"ask"}
	}
	if slices.Contains(argv, "--no-asking-mode") {
		// …or as OpenCode's entry is: no default mode, and none xbin can vouch asks (D250 review M2)
		p.DefaultMode, p.ApproveMode, p.PlanMode, p.AskModes = "", "", "", nil
	}
	if slices.Contains(argv, "--reach") {
		p.Reach = &Reach{setup: func(d SandboxDirs) ReachSetup {
			all := d.all()
			s := ReachSetup{Dirs: all, Env: map[string]string{"FAKEACP_REACH": strings.Join(all, ":")}}
			if d.Confined {
				s.SessionMeta = map[string]any{"fakeacp": map[string]any{"confined": true}}
			}
			return s
		}}
	}
	return p
}

// Lookup finds a provider of the catalog by id — any of Catalog's, xbin
// included (a consumer that runs CLIs from an image's PATH checks
// HostProgram before it starts one).
func Lookup(id string) (Provider, bool) {
	for _, p := range catalog {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// WorkMode is the mode in which p works through a task in its sandbox
// without stopping to ask — a person's "auto": its own non-explicit "auto"
// mode (Claude Code's), else its auto-edit mode (AutoMode), else its own
// default ("" for one that opens as it opens itself: OpenCode). Never an
// Explicit (bypass) mode. The default of a session a person's workspace
// agent starts (D251).
func (p Provider) WorkMode() string {
	for _, m := range p.Modes {
		if m.ID == "auto" && !m.Explicit {
			return m.ID
		}
	}
	if p.AutoMode != "" {
		return p.AutoMode
	}
	return p.DefaultMode
}

// AskingMode is the mode in which p asks its person before every edit and
// command — its ask mode, else its plan mode, else the first of AskModes —
// and "" for a harness with none (OpenCode, as xbin knows it): the one a
// session must be in to take its person's agent's messages unapproved, or
// to start with no sheet at all.
func (p Provider) AskingMode() string {
	for _, m := range append([]string{p.ApproveMode, p.PlanMode}, p.AskModes...) {
		if p.Asks(m) {
			return m
		}
	}
	return ""
}

// Asks reports whether mode is one in which the harness asks its person
// before EVERY edit and command: its ask mode (ApproveMode) or its plan
// mode (PlanMode), and no other. It is narrower than Safe, which only
// excludes the bypass modes: Claude's acceptEdits and auto, Codex's agent
// and Gemini's autoEdit are Safe — they keep some asks — and edit files or
// run commands without asking each time. A consumer that starts a session
// for someone who isn't there to watch it (xbind's workspace agent,
// without a ticket) or tells a person "it asks before it acts" uses Asks.
// A mode the catalog doesn't know, and any mode of a provider with no ask
// mode, doesn't ask.
func (p Provider) Asks(mode string) bool {
	if mode == "" {
		return false
	}
	for _, m := range p.AskModes {
		if m == mode {
			return true
		}
	}
	return mode == p.ApproveMode || mode == p.PlanMode
}

// Safe reports whether mode is one this catalog knows never takes the agent
// past its own asks: a non-Explicit entry of Modes, or one of SafeModes.
// Anything else is not — an Explicit mode, a mode a newer adapter reports
// that the catalog doesn't list, any mode of a provider the catalog lacks
// (a zero Provider): a consumer that keeps bypass modes to some people
// treats every such mode as one (default-deny).
func (p Provider) Safe(mode string) bool {
	if mode == "" {
		return false
	}
	for _, m := range p.Modes {
		if m.ID == mode {
			return !m.Explicit
		}
	}
	for _, m := range p.SafeModes {
		if m == mode {
			return true
		}
	}
	return false
}

// ResolveMode validates a requested mode against the table: "" → the
// default; an unknown id is refused when the provider lists modes (a
// provider with no table accepts anything and lets the agent judge).
func (p Provider) ResolveMode(mode string) (string, error) {
	if mode == "" {
		return p.DefaultMode, nil
	}
	if len(p.Modes) == 0 {
		return mode, nil
	}
	for _, m := range p.Modes {
		if m.ID == mode {
			return mode, nil
		}
	}
	return "", errModeUnknown(p, mode)
}

type modeErr struct{ msg string }

func (e modeErr) Error() string { return e.msg }

func errModeUnknown(p Provider, mode string) error {
	ids := make([]string, 0, len(p.Modes))
	for _, m := range p.Modes {
		ids = append(ids, m.ID)
	}
	return modeErr{"unknown mode " + mode + " for " + p.ID + " (one of " + strings.Join(ids, ", ") + ")"}
}
