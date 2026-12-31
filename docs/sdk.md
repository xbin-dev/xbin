# SDKs: Go backends, node/python patterns, and the in-frame JS API

## Go SDK — `github.com/xbin-dev/xbin/sdk`

Zero-dependency. In a xbin workspace the generated `go.work` resolves it
(the container ships the module at `/opt/xbin/sdk`); just require it:

```go
import xbin "github.com/xbin-dev/xbin/sdk"
```

### Serving

```go
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /events", list)
	mux.Handle("POST /events", xbin.RoleFunc("writer", create))
	xbin.Serve(mux) // listens on XBIN_SOCKET; on SIGTERM finishes what it is answering, then returns
}
```

Your handler sees paths with the `/api/<component>` prefix already stripped.
`xbin.Self()` returns your component path. `xbin.Deployment()` returns your
tile deployment's name when this backend runs a deployment that is not the
tile's primary, and `""` for the primary (and on an xbind without tile
deployments) — `$XBIN_DEPLOYMENT`. `Self()` stays the tile path in every
deployment, so vault URLs and `res:${self}` ids keep working; xbind picks the
deployment's data and vault from your token (§Tile deployments below).

```go
xbin.WriteJSON(w, http.StatusOK, out)         // Content-Type + status + body
xbin.WriteError(w, http.StatusForbidden, "…") // {"error": "…"} — the shape
                                              // xbin's own API uses
```

### Startup

`main()` may call xbind before `xbin.Serve`: register its cron jobs and bus
subscriptions, read and write its kv and vault, read its own row or
`whoami`. Nothing in xbind waits for your backend to be healthy before it
answers, on any start — the first, a live-reload rebuild, a crash or
idle-reap restart, a deploy, an xbind restart.

What has a deadline is the start itself. After the process starts, xbind
waits **5 s** for its socket to accept a connection (60 s for a `vm`
backend, 180 s under emulation), then stops it and marks it failed: `bx
status` says *the backend is running but never started listening … (it has
not called Serve)*, and the same line follows the start marker in `bx logs`.
Such a start is tried again by itself — after 10 s, 1 min and 5 min, each a
new generation of the same code; `bx status` shows *failed · retrying in 48s
(2 of 3)* meanwhile — and after the third it stays failed until the next
save, deploy or restart ([elements.md](/docs/elements.md) §Runtimes &
backend lifecycle has which failures retry). Time spent waiting on xbind's own answer (an
`/api/xbin/*` call in flight) doesn't count, up to 60 s more. The rest does:

- long work — opening or migrating a database, warming a cache, fetching
  from the internet — belongs after `Serve`, or in a goroutine whose result
  your handlers wait for (the agent template's `gateReady`);
- a call to another tile's API waits for that tile to start, and a cold
  build takes longer than your deadline: make it after `Serve`;
- a call to your own API before `Serve` can never be answered.

`xbin.Client()` has no overall timeout (streams run as long as both sides
want), so bound each call you make at startup:

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
req, _ := http.NewRequestWithContext(ctx, "PUT", "http://xbin/api/xbin/cron/jobs", body)
if resp, err := xbin.Client().Do(req); err != nil {
	log.Printf("cron: %v", err) // and carry on to Serve
} else {
	resp.Body.Close()
}
xbin.Serve(mux)
```

or keep a client of your own with a timeout, sharing the gateway transport:
`c := &http.Client{Transport: xbin.Client().Transport, Timeout: 5 * time.Second}`.

### Callers and roles

```go
c := xbin.Caller(r)          // CallerInfo{From, Role, Owner, User, UserLevel, ViewedBy, Preview,
                             //            Deployment, Partition, PartitionID, Agent}
c.UserCanWrite()             // gate mutating endpoints on the DRIVING user's
                             // level (D29) — frame calls from your own UI run
                             // at full role even for read-level viewers
c.ViewedBy                   // an admin viewing as User (D64): hide User's
                             // private data from them
c.Preview                    // xbind rendering User's own view (D234): show
                             // them everything, change nothing — below
xbin.AccessOf(ctx, user)     // that person's level on this tile NOW — for a
                             // credential kept past the call (below)
xbin.Role("writer", h)       // middleware: 403 below writer
xbin.RoleFunc("writer", hf)  // same, for HandlerFuncs
xbin.RoleSatisfies(have, want) // admin ⊃ writer ⊃ reader; custom = exact;
                               // bus aliases fold in (subscriber = reader,
                               // publisher = writer), as the broker grants them
c.Ingress()                  // anonymous PUBLIC traffic via a published
                             // endpoint (docs/ingress.md) — no role; the
                             // public hostname is in X-XBin-Ingress-Host
c.Deployment                 // the calling tile's deployment when the call
                             // comes from one of its non-primary deployments
                             // (X-XBin-Deployment); "" otherwise. c.From
                             // stays the bare tile path
c.Partition                  // X-XBin-Partition: the partition the call acts
                             // in, "user:<id>" | "global" — from a partitioned
                             // tile's principals, and on calls into a
                             // partitioned tile for a partition (a person, the
                             // root token at global, and at global a user
                             // partition's own call: From == Self(), still a
                             // person — partitions.md); "" otherwise. A
                             // display name
c.PartitionID                // X-XBin-Partition-Id: key per-caller state on
                             // (From, Deployment, PartitionID) — partitions.md
c.Agent, c.ByAgent()         // X-XBin-Agent: the call is User's workspace agent
                             // acting for them (auth.md §Delegation), not
                             // their own hand. From is then "user:<id>" and
                             // Role "reader" | "writer" — their level here,
                             // never admin: "user:" does NOT mean an admin
```

Headers are trustworthy: xbind strips inbound `X-XBin-*`, however they
are spelled (`X_XBin_User` is the same variable to WSGI, PHP and Rack), and
injects verified values ([auth.md](/docs/auth.md)).

**A GET or a socket under `Preview` (or `ViewedBy`) changes nothing.**
xbind can render a tile or a screen for the person who asks, in a browser
of its own ([protocol/preview.md](/docs/protocol/preview.md)). Nobody is
clicking then, and the render is read-only: xbind refuses every request of
it that is not a GET, and on the calls it lets through — GETs and
WebSocket upgrades — tells you so in every identity you could authorize
on: `Role` is `reader` (a custom role with no read form is kept on a GET,
and its sockets are refused), `UserLevel` is `read`, `UserCanWrite()` is
false.
What xbind cannot see is a handler of yours whose **GET or socket has an
effect** — "mark as read when the list is fetched", presence, a `last
opened` stamp, a cursor advanced by a `subscribe` message. Every call made
during a preview carries `X-XBin-Preview: 1`; check it and skip the effect:

```go
mux.HandleFunc("GET /inbox", func(w http.ResponseWriter, r *http.Request) {
    c := xbin.Caller(r)
    if !c.Preview && c.ViewedBy == "" {
        markSeen(c.User) // a person's own act: not a render's, not an admin's look
    }
    xbin.WriteJSON(w, 200, inbox(c.User)) // the data is theirs either way
})
```

Unlike `ViewedBy`, a preview **is** the user — it is their own view, so
show their private data; only side effects are off. Don't *draw* anything
differently for it either: the mark suppresses effects, it is not a mode,
and your page is not told (its `/whoami` says `readOnly`, nothing more). The header marks the
calls the render's browser makes: a call your backend makes to another tile
while answering one is your backend's own, and carries no mark — if that
call has an effect there, don't make it for a preview.

### Calling other elements & xbin APIs

```go
resp, err := xbin.Client().Get("http://xbin/api/apps/calendar/events?day=2026-07-02")
```

`xbin.Client()` routes through the gateway socket with this generation's
instance credential. The host is always the literal `xbin`. 403 means a
missing grant — declare it in `uses`, get it approved.

**Long-running calls stream.** The client has no overall timeout: SSE /
chunked responses from another element run until either side closes (bound
individual calls with a request context). For **WebSocket** to another
element, use `sdk/ws` (below) with `xbin.Client()`, or dial any WS library
through the gateway:

```go
d := websocket.Dialer{NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
	return xbin.GatewayDial(ctx)
}}
h := http.Header{"Authorization": {"Bearer " + os.Getenv("XBIN_TOKEN")}}
conn, _, err := d.DialContext(ctx, "ws://xbin/api/apps/other/stream", h)
```

Remember the lifecycle: streams to a backend die at its blue/green drain
(30 s after a save there; an event stream a Go backend serves, at once) —
reconnect loops are mandatory. Backends serving active streams are not
idle-reaped.

### WebSocket — `github.com/xbin-dev/xbin/sdk/ws`

A WebSocket (RFC 6455) client and server in the SDK, on the standard
library alone. Dial another tile (or xbind) through the gateway — the
handshake goes through `xbin.Client()`, with this instance's credential:

```go
import "github.com/xbin-dev/xbin/sdk/ws"

c, _, err := ws.Dial(ctx, "ws://xbin/api/apps/other/stream", nil, &ws.DialOptions{Client: xbin.Client()})
if err != nil { … }
defer c.Close()
go func() { // keep one goroutine reading: it answers the peer's pings
	for {
		typ, msg, err := c.ReadMessage() // ws.TextMessage or ws.BinaryMessage, whole
		if err != nil {
			return // a *ws.CloseError when the peer closed
		}
		…
	}
}()
err = c.WriteMessage(ws.TextMessage, []byte(`{"op":"hello"}`)) // from any goroutine
```

Serve one from a handler:

```go
mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
	c, err := ws.Upgrade(w, r, nil) // a request that isn't a handshake is answered for you
	if err != nil {
		return
	}
	defer c.Close()
	…
})
```

- `DialOptions{Client, Subprotocols, MaxMessageSize}`: `Client` sends the
  handshake (nil: `http.DefaultClient`, for any `ws://` or `wss://` URL); the
  context bounds the handshake only. A refused handshake is
  `ws.ErrBadHandshake`, with the response (its status and up to 4 KiB of its
  body) returned alongside.
- `UpgradeOptions{Subprotocols, CheckOrigin, MaxMessageSize, Header,
  Error}`: every Origin is accepted unless `CheckOrigin` says otherwise —
  xbind authenticated the call before it reached your backend (a sandboxed
  page's Origin is `null`); a server of its own that trusts cookies checks
  it. `Error` answers a refused upgrade in your API's error shape.
- A received message is at most `MaxMessageSize` (default 32 MiB; over it
  the connection closes with 1009 and the read returns
  `ws.ErrMessageTooBig`); fragmented messages arrive whole. `Ping` sends a
  ping; `SetPongHandler` / `SetPingHandler` observe them. `SetReadDeadline`
  / `SetWriteDeadline` bound reads and writes (past one, the connection is
  spent). `Close` / `CloseWith(code, reason)` do the close handshake,
  waiting up to 2 s for the peer's answer.

### Testing a sandbox manager — `sdk/sandboxcontract`

A tile that runs sandboxes for other tiles ([sandbox-manager.md](sandbox-manager.md))
checks itself with the contract's conformance suite:
`sandboxcontract.Run(t, sandboxcontract.Target{URL: srv.URL})` runs every
section of the contract against it as subtests. How to aim it, and its
knobs: [sandbox-manager.md](sandbox-manager.md) §Building a manager.

### Driving a coding agent — `github.com/xbin-dev/xbin/sdk/acp`

An **ACP client** (the [Agent Client Protocol](https://agentclientprotocol.com),
version 1) on the standard library alone — the one xbind's Agent tab runs.
It drives a coding agent's ACP adapter over the adapter's stdio and turns
what the agent does into one typed stream of events. Where the adapter runs
is yours: a `Spawner` starts it (locally, in a sandbox, through a manager's
exec) and hands back its stdin/stdout.

```go
import "github.com/xbin-dev/xbin/sdk/acp"

p, _ := acp.Lookup("claude")        // the catalog: claude, codex, gemini, opencode
perms := acp.NewPermissions()
c := acp.New()                        // or acp.NewWith(acp.ClientOptions{…})
err := c.Start(ctx, acp.Config{Provider: p, Argv: p.Argv, Cwd: "/work",
	Spawn: func(ctx context.Context, cfg acp.Config) (*acp.Process, error) {
		… // start cfg.Argv with cfg.Env; return its Stdin, Stdout (Stderr, Kill optional)
	},
	Perms: perms, Log: func(line string) { … }})
go func() {
	for e := range c.Events() { … } // closed when the agent is gone
}()
err = c.Prompt(ctx, acp.Prompt{Text: "fix the build"}) // acp.ErrBusy while a turn runs
```

- **Events** (`acp.Event{Type, Data}`, JSON payloads): `message.delta`,
  `thought.delta`, `plan`, `tool.call` / `tool.update` (with the adapters'
  extensions lifted into `name`, `label`, `parent`, `output`, `exitCode`,
  …), `permission.request` / `permission.resolved`, `elicitation.request` /
  `elicitation.resolved`, `turn.end`, and `status` (`starting`, `idle`,
  `running`, `waiting_permission`, `cancelling`, `error`, `exited`, with the
  modes, config options, slash commands, usage, the agent's title, and
  `login{needed, provider, command}` while it is signed out). The shapes are
  xbind's session events: [protocol/agents.md](/docs/protocol/agents.md) §Agent session events.
- **Answering.** A `permission.request` names a `pid`:
  `res, err := perms.Resolve(pid, optionID, decision, by)` then
  `c.RespondPermission(res)` (first answer wins; `allow_always` records a
  session rule; a plan approval — kind `switch_mode` — never does).
  `perms.Waiting(pid)` says whether a request still waits for an answer;
  a consumer that applies `permission.request` as it comes asks it, not
  `perms.List()`, which lists a request only once the client has shown
  it — just after its event, so a consumer can be ahead of it. An
  option with `Explicit` (`explicit: true` in the event) raises the
  session's mode — see "The session rules" below; the client refuses
  nothing. A question: `c.RespondElicitation(eid, "accept"|"decline"|"cancel",
  content, by)`; `c.PendingElicitations()` lists the open ones. `c.Cancel()`
  interrupts the turn and answers everything pending as cancelled. A request
  the agent withdraws (`$/cancel_request`) is settled for you: a permission's
  `permission.resolved` (by `cancel`), a question's `elicitation.resolved`
  (action `cancel`, by `agent`), each answered with the -32800 the protocol
  asks for.
- **Settings.** `c.SetOption(ctx, id, value)` (a config option the agent
  advertised — model, effort — or `"mode"`; `ctx` bounds the agent's
  answer); `Config.Mode` / `Options` request them at start (an empty
  `Mode` is the provider's `DefaultMode`, set like any other — an
  adapter's own pick need not be it: claude-agent-acp 0.117.1 opens a
  new session in `auto` — and only a provider with no `DefaultMode` opens
  as the adapter opens itself; a mode the agent reports in effect after
  `session/set_mode`, which need not be the one asked for — Claude Code's
  `auto` on a model without it runs as `acceptEdits` — is the session's
  mode, and a `Strict` start fails when that one isn't `p.Safe`; a mode
  an agent speaks only as its config option of category `mode` — opencode —
  goes as `session/set_mode`, and that option then says it;
  `Config.SkipModeOptions` keeps `Options` from ever setting that option:
  the mode is `Mode`'s alone); `Config.ResumeID` reopens an earlier
  session (`session/load`) when the agent advertised `loadSession`
  (`c.Session()` reports its id and whether it can).
- **Providers.** `acp.Providers()` / `acp.Lookup(id)`: the argv, modes
  (explicit ones — bypass, full access — are never a default), env and
  session `_meta` each adapter wants, `LoginCmd` (a shell command that
  signs the CLI in from a terminal where it runs; the adapter reads the
  login from its `$HOME`), `Bins` (the executables to look for),
  `AutoMode` (the auto-edit mode, `""` for none), `ApproveMode` (the one
  that asks before acting) and `PlanMode` (plans without changing
  anything) — `""` where the adapter has none. `p.Safe(mode)` is
  default-deny: true only for a mode the catalog knows never takes the
  agent past its own asks (a non-explicit one of `Modes`, or one of
  `SafeModes` — opencode's `build`, `plan`, which it speaks as a config
  option); an explicit mode, one a newer adapter adds, any mode of a
  provider the catalog lacks is not. `p.OptionModes` maps a permission
  option that switches the mode without naming it to that mode (claude's
  plan approval: `exit-plan-bypass` → `bypassPermissions`). `p.Signin`
  (claude's) is a sign-in a client drives for a person without a terminal
  — the command, and `Signin.Scan` reads its output: the page to open,
  the code prompt, signed in, refused (D178); `p.Mint` (claude's `claude
  setup-token`, on a terminal) is one that prints a long-lived credential
  instead, which `Scan` returns as `SigninState.Token` — a secret: keep it
  as the person's own, never show or log it; `p.Keys` are the environment
  variables the CLI reads a credential from (`CLAUDE_CODE_OAUTH_TOKEN` or
  `ANTHROPIC_API_KEY`, `CODEX_API_KEY`, `GEMINI_API_KEY`, opencode's
  provider keys) and `p.KeyFor(value)` the one a pasted value goes to, by
  its prefix (D179); `p.AuthFile` (codex's
  `${CODEX_HOME:-$HOME/.codex}/auth.json`, a shell word) is where the CLI
  writes a key handed to its `authenticate` — a consumer that hands one
  over removes it from there (the agent template: right after, before a
  start with another sign-in, before a share, at Forget). `acp.Fake(argv)`
  is the scripted test agent
  (`hack/fakeacp`) as a provider, id `fake`; it is never in the catalog.
  With `--require-login` it counts a credential in its environment as
  Claude Code does (`CLAUDE_CODE_OAUTH_TOKEN`, else `ANTHROPIC_API_KEY`:
  over `$HOME`'s; one holding `refused` fails every prompt, its error
  echoing it) and `whoami` says which sign-in a turn used; with
  `--codex-auth` it signs in as codex does (a key through `authenticate`,
  kept in `auth.json` and in memory); `printenv N` prints its own
  environment variable N as Claude Code's Bash tool would.
- **An LLM connector.** `p.Connector` says how the CLI is pointed at an
  OpenAI-compatible endpoint a host serves in place of the vendor's —
  xbind's built-in connector ([llm.md](/docs/llm.md)) — from its
  environment alone, and `p.ConnectorEnv(acp.ConnectorParams{URL, Key,
  Models, Model, Serves})` renders it for one session: `Set` (the
  variables, `Lines()` sorted, `Apply(env)` merged), `Unset` (variables to
  drop) and `UsesKey` (false: the session has no use for the key — revoke
  it). One table for every host that runs these CLIs:

  | Provider | Wire | Kind | What is set |
  |---|---|---|---|
  | `opencode` | `chat` | additive | `OPENCODE_CONFIG_CONTENT`: an inline config declaring the provider `xbin` ("LLM by xbin") with `Models`, its key read from `XBIN_LLM_KEY`; its `model` member (`xbin/<Model>`) only when the connector serves |
  | `codex` | `responses` | replacing | `DEFAULT_AUTH_REQUEST` (codex-acp's gateway auth: the base URL and the key as a header — what a signed-out Codex needs to open a session), and the connector as the session's model provider in its own config: `CODEX_CONFIG` `{"model": <Model>, "model_provider": "custom-gateway", "model_providers": {…, "env_key": "XBIN_LLM_KEY"}}` and `MODEL_PROVIDER=custom-gateway` — over whatever `~/.codex/config.toml` or a project's names; unset `CODEX_API_KEY`, `OPENAI_API_KEY` |
  | `claude` | `anthropic` | replacing | `ANTHROPIC_BASE_URL` (the URL without `/v1`), `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_MODEL` and the three `ANTHROPIC_DEFAULT_*_MODEL`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`; unset `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN` |
  | `gemini` | — | | no `Connector`: the CLI speaks Google's wire only |

  Whenever anything is set, so are `XBIN_LLM_URL` and `XBIN_LLM_KEY`
  (`acp.ConnectorURLEnv`, `ConnectorKeyEnv`). `Wire` is what the CLI
  speaks (`acp.WireChat`, `WireResponses`, `WireAnthropic`): offer the
  connector for a provider only where your connector serves it (xbind's
  serves `chat` and `responses` today). **Additive**: the CLI keeps the
  person's own providers beside the connector's, so it is always declared
  and `Serves` only decides the default model. **Replacing**: the
  variables take the place of the person's sign-in, so with `Serves:
  acp.ServeOwn` nothing is rendered. `Never` lists variables a host never
  puts the connector's key in (it would go to the vendor's own address, or
  replace the person's sign-in).
  Who serves is the host's to decide first:
  `acp.ConnectorServes(session, saved, workspace, own)` — the session's
  choice, else the person's saved default, else the workspace's
  (`acp.UseConnector`, `UseOwn`, `UseOwnFirst`; nothing said is
  own-first), where `own` is `p.HasOwnLogin(env, exists)`: a key of
  `p.Keys` in the environment, or one of `p.LoginFiles` — shell words,
  `acp.ExpandWord(word, getenv)` expands them — where the CLI runs. A
  sign-in the person already has keeps working. The key should be narrow
  and short-lived (xbind's LLM keys: `xbin.LLMKeyFor`, below): Codex
  writes its environment to `$CODEX_HOME/shell_snapshots`.
  **`ConnectorParams.Only`**: the connector alone may serve the session —
  a rule of yours nobody's choice overrides. With `Serves:
  acp.ServeConnector` opencode is then rendered with `enabled_providers:
  ["xbin"]` and its `small_model`, so no other provider of the person's,
  the project's or the vendor's exists in that session; check what your
  client asks the CLI to switch to with `p.Connector.AllowsOption(id,
  category, value, models)` (a model option must name one of your models
  as the CLI writes it, `ModelPrefix + id`), and fail closed where you
  can't hand the session the connector. **What you pass is rendered only
  when it is safe in a configuration**: a model whose id is not
  `acp.ValidConnectorModel` (letters, digits, `. _ : / @ + ~ = , -`; at
  most 200) is left out, a model name with braces becomes its id, and
  nothing at all is rendered for a URL, key or name that could read as
  opencode's `{env:…}`/`{file:…}`. `acp.Fake` takes a connector as codex
  does (or, with `--llm-additive` in its argv, as opencode does); its
  `llm-call <text>` script calls it, and `FAKEACP_LLM_ONLY=1` in its
  environment says `Only` was set.
- **Which instructions it reads.** `p.Docs`: which `AGENTS.md` (or
  `CLAUDE.md`) the CLI reads by itself, from the directory it starts in up —
  `acp.DocsUp` every one (Claude Code), `acp.DocsRepo` those of its git
  repository (Codex; OpenCode, which goes on up to `$HOME` for a repository
  that lies in it), `""` none (Gemini CLI reads its own `GEMINI.md`). Rules
  that lie further up have to be named to it, in a prompt or an MCP server's
  instructions. Claude's `p.SessionMeta` carries the setting that has it read
  an `AGENTS.md` beside a `CLAUDE.md`, which it doesn't by itself; a Claude
  Code before 2.1.328 (`CLAUDE_CODE_EXECUTABLE`) takes no settings, and the
  client opens the session without them.
- **What a sandbox already bounds.** A CLI asks (or refuses) before it
  reads outside its working directory; in a sandbox that bounds those
  reads itself, tell it so instead of making a person click through
  each. `p.Reach` says how the CLI takes it, and
  `p.ReachSetup(acp.SandboxDirs{Workspace, Binds, Tmp, Home, Confined})`
  renders it for one session: `Env` (variables to add), `Args` (after its
  argv), `Dirs` — set them as `Config.Dirs`, which go as ACP
  `additionalDirectories` on `session/new` and `session/load` to an agent
  that advertises `sessionCapabilities.additionalDirectories`, and to no
  other — and `SessionMeta`: when set, the session's `_meta` in place of
  `p.SessionMeta` (the provider's own with this setup's additions merged
  in; a fresh map). `SandboxDirs.Tiles` are directories the session may
  write beside its working directory (the other tiles of a session on
  several): every CLI is told them, before the rest. Set `Confined` only when the whole filesystem the CLI
  sees is your sandbox's own — read-only binds, masks and a root layer of
  the session's, nothing of the host's it could write to — as in xbind's
  sandboxes. opencode: every directory as `Dirs` (2.5.1 takes them as
  the session's own `external_directory` allows, above a config file's
  asks) and, for OpenCode 1.x, `OPENCODE_PERMISSION` (beside the
  connector's `OPENCODE_CONFIG_CONTENT`, never in it) allowing its
  `external_directory` under each directory, or everywhere when
  `Confined` (it covers writes too); claude: every directory as `Dirs`,
  and when `Confined` the read rule `Read(//**)` in
  `_meta.claudeCode.options.allowedTools` (Claude Code applies it to its
  Read tool and to a read-only command's paths, never to a write); codex:
  `Home` as `Dirs` (it reads everywhere already, and takes them as
  writable roots); gemini: `--include-directories` with `Binds` and `Tmp`
  (every include directory is one its search without a path walks; one
  that doesn't exist fails its start). Nothing in it is a bypass mode.
  Render it only for a CLI in a sandbox — never for one that runs on the
  host. `acp.Fake` with `--reach` in its argv has one: the directories as
  `Dirs` and in `FAKEACP_REACH`, and when `Confined` a `_meta` of
  `{"fakeacp":{"confined":true}}`. **Modes there:** `p.Confined()` is p's
  mode table in a confined sandbox (`p.InSandbox`: `DefaultMode`,
  `AutoMode`, and `Ordinary` — Explicit modes that are an ordinary choice
  there); a host whose every session of p runs in one serves it (xbind
  does with isolation on). Codex's: it starts and works in
  `agent-full-access`, which lifts only its own sandbox (one that can't
  start inside xbind's), and that mode is Safe there; every other
  provider's is its own. Codex (codex-acp 2.15.0) has no mode that asks
  before every edit and command where its own sandbox works — `read-only`
  runs a command that only reads unasked, `workspace-write` and `agent`
  edit and run in its directory — so its `ApproveMode`, `PlanMode` and
  `AskingMode()` are `""`.
- **Prompts with files.** `acp.PrepareAttachments` checks and normalises
  them (limits: `acp.Max*`). Each file is first dropped where the agent
  runs — `ClientOptions.Drop` returns the path — then an image goes inline
  (when the agent takes images), small text is embedded, the rest is a
  link. Without a `Drop`, a prompt with files is refused
  (`acp.ErrUnsupportedContent`).

`acp.NewWith(acp.ClientOptions{…})` sets the seams; each zero value is the
default:

| field | what it does (default) |
|---|---|
| `Caps` | the `clientCapabilities` advertised (`acp.DefaultCaps()`: xbind's — text files and terminals, which its in-sandbox host serves, the adapters' tool-call extensions, form questions). The `Client` itself serves no `fs/*` or `terminal/*` request (it answers method-not-found); without a proxy in between that does, advertise them `false`. |
| `Drop` | hands a prompt's file to where the agent runs, returns its path (none: files refused) |
| `AuthHint` | the text of an error the agent answered "auth required" (-32000) to (the agent's message, then `p.SignInHint("")`: `the agent isn't signed in — run: <LoginCmd>`); the error still unwraps to the agent's `*acp.Error` |
| `OnExt` | sees a notification the client does not handle itself — an extension — and says whether it handled it |
| `InlineBudget` | bytes of images one prompt sends inline (`acp.MaxInlineImagesBytes`; negative: none) |
| `IDPrefix` | request ids become strings `"<prefix>-N"` (numbers `1, 2, …`) — give each process that drives the same agent its own prefix |
| `Attach` | take over a session another process started, from its `SessionState` (below) — no handshake |
| `AwaitLogin` | an agent that refuses to open a session signed out (-32000) stays up: `Start` still returns the error (status `error` with `login`), and `Authenticate` signs in and opens the session (off: `Start` closes it) |

**Steering, signing in, device codes.**

- `c.Steer(ctx, acp.Prompt{…})` gives the running turn a message through
  the adapters' `_session/steering` (claude-agent-acp, codex-acp: they
  advertise it as `initialize`'s `_meta.steering.supported`), sent with
  `idleBehavior: "promptRequired"`. It returns the outcome:
  `acp.SteerInjected` (taken into the turn; a user `message.delta` with
  `steered: true` records it), `acp.SteerPromptRequired` (no turn runs —
  send it with `Prompt`; answered at once without asking the agent when the
  client has no turn running), or `acp.SteerStartedNewTurn` (the agent
  started a turn of its own with it — codex-acp does when the turn had just
  ended; no `turn.end` reports that turn). `acp.ErrSteeringUnsupported`
  when the agent did not advertise it.
- `c.AuthMethods()` is how the agent signs in (`AuthMethod` carries `Args`
  and the adapter's `Meta`: `"api-key"`, `"terminal-auth"`, …);
  `c.Authenticate(ctx, methodID, meta)` signs it in (`meta` is the method's
  input in the adapter's own shape: codex-acp's `{"api-key": {"apiKey":
  "…"}}`, Gemini CLI's `{"api-key": "…"}` — it reads an object there as no
  key) and clears the signed-out state.
- **URL questions.** Advertise `Caps.Elicitation.URL` (`&struct{}{}`) and
  an agent may ask the person to open a URL — codex's device-code sign-in
  during `Authenticate`: an `elicitation.request` with `mode: "url"`,
  `url`, `message` (the code) and `elicitationId`. Answer it with
  `RespondElicitation(eid, "accept", nil, by)` (no content) once the person
  has it; the agent's `elicitation/complete` then arrives as an
  `elicitation.resolved` with `action: "complete"`, `by: "agent"`. Without
  the capability such a request is declined.

**Surviving your own restart** (the agent keeps running — in a sandbox, a
long-lived exec — while the process driving it hands off to its
successor):

- Every event the agent's output caused carries `Event.Wire` (never
  serialized): `Off`, the output offset after the frame that caused it
  (where a reader resumes to get what follows; counted from `Process.Off`,
  where your spawner's reader starts), `RPCID` (the agent's request id for a
  permission or a question; the prompt's id on its echo and `turn.end`), and
  `Replay` (a `session/load` replaying earlier turns). An event the client
  caused itself has `Off` 0. The events come in the output's order — a
  prompt's `turn.end` before anything the agent sent after answering it —
  so the offsets you commit never go back.
- `c.State()` is a JSON-serializable `acp.SessionState` (session id,
  capabilities, modes, options, commands, auth methods, per-call tool
  status, the turn and the in-flight prompt's request id, the open
  questions). Store it with the offset of the event you handled, the
  pending permissions (`perms.List()`, each with its `RPCID()`) and
  `perms.Rules()`.
- The successor: `perms.Restore(p, rpcID)` and `perms.SetRules(rules)`,
  then `acp.NewWith(acp.ClientOptions{IDPrefix: <a new one>, Attach:
  &state})` and `Start` with a spawner that reattaches to the running agent
  and reads from the stored offset (`Process.Off`). No handshake is sent;
  the in-flight prompt's answer still ends its turn (`Conn.Expect`), and a
  permission or question read again is not filed twice (`Request` is
  idempotent by request id). The state may be newer than the offset —
  everything replays idempotently except a prompt that ended meanwhile: if
  your own record says a prompt is still in flight, set `PromptRPC` and
  `Turn` from it before attaching.
- `c.Abandon(id, why)` ends a call the client waits on (a request id, e.g.
  `State().PromptRPC`) as if the agent had answered it with an error —
  for a transport that dropped the request and can't tell whether the
  agent got it, so it isn't sent twice; a prompt's turn ends (`turn.end`,
  `stopReason: "error"`, `why` in its error). False when nothing waits on
  it (the agent answered).

**The session rules** (D225). What a host does with the event stream is
the same whoever hosts the session — xbind's tile agent sessions and the
agent template's coding agents call these, and so can your backend. Each is
pure: no I/O, no goroutine, no clock of its own.

- **The tool record** (`toolrec.go`). `acp.ToolRecord` is one tool call,
  its `tool.call` and `tool.update` events merged: `ID`, `Kind` (an ACP
  kind; `other` when unknown), `Title`, `Label`, `Name`, `Status`, `Parent`,
  `Subagent`, `PlanReview`, `RawInput`, `Locations`, `Files` (the
  locations' paths, then the diffs', each once), `Text` (the content's text
  items joined by a blank line), `Terminal`, `Output` + `OutputTruncated`,
  `ExitCode`, `Diffs` (`acp.ToolDiff`: the two texts with line counts, or a
  patch), `Changed` (an `acp.ChangeSet`, from an embedder's
  `files.changed` — `acp.EvFilesChanged`). Its JSON leaves zero values out,
  except `id`, `kind`, `title`, `status`.
  - `var recs acp.ToolRecords` folds a session: `recs.Apply(ev)` returns
    the `*acp.ToolEntry` (`Seq`, `Turn`, `N`: which call of its id, `Rec`)
    a tool event landed on and whether it began it; it also reads
    `files.changed` (a call's) and `turn.end`. `Entries()` lists them in
    the order they began, `Newest(id)` is an id's current one.
    `Observe(evType, id, status)` and `EndTurn(turn)` are the id rule
    alone, for a reader that needs no records (a pager).
  - `rec.Merge(acp.ToolEvent, acp.ToolPolicy)` is the merge itself
    (`acp.ParseToolEvent(ev.Data)` reads an event; `Fields()` are the keys
    it carried). A field an event carries replaces the record's;
    `outputDelta` appends and `output` replaces; `parent` is the first one
    said; a later `content` list without text keeps the text, one without
    diffs keeps the diffs.
  - **An id used again** — `acp.StartsToolRecord(evType, held, sameTurn)`:
    a `tool.call` for an id whose record is over (`rec.Done()`,
    `acp.ToolDone(status)`), or was made in an earlier turn, starts a new
    record; a `tool.update` never starts a second one.
  - `acp.ToolPolicy` is what your reducer keeps: `OutputMax` (the newest
    bytes of output, cut between characters, the rest counted in
    `OutputTruncated`; 0 keeps all), `TextMax`, and `Diff` to store an
    edit your way (a patch instead of two texts). `rec.OutputTail(n)` is
    the newest `n` bytes for a result line.
  - `ToolEvent.OutputChunk()` says whether a `tool.update` is a bare output
    chunk (`{id, outputDelta, parent?}`); `chunk.Add(next)` merges two of
    one call — what a log does to keep a chatty command a few events.
- **Mode escalation** (`escalation.go`): does a permission option take the
  session past the agent's own asks?
  `p.OptionRaises(option, callKind, sessionState, start)` — only an allow
  can raise; its mode is its id when that names one of the agent's modes
  (`p.ModeIDs(state)`: the catalog's and the session's), else the catalog's
  `OptionModes` (claude's `exit-plan-bypass` is `bypassPermissions`); it
  raises when `p.ModeOpen(mode, start)` is false — the mode is neither
  `Safe` nor `start`, the mode the session began in. An `allow_always` of a
  mode switch (`acp.KindSwitchMode`: a plan approval) that names no mode the
  catalog knows raises too (default-deny). A `Client` marks the options of
  every request it files (`PermissionOption.Explicit`, with `Config.Mode`
  as the start) and refuses nothing: show a second confirmation, or keep
  such an option to some people (the agent template: the conversation's
  owner, judged with the mode its adapter started in).
  `acp.ModeOption(options)` is an adapter's config option of category
  `mode`; `state.Mode()` the session's current mode either way.
- **Messages while a turn runs** (`queue.go`): what to do with a message
  a person sends when the agent is busy. You keep the held messages and do
  the sending; the decisions are `acp.QueueState{Status, Detached, Held,
  Steering, Sending}`'s:
  - `q.Message(interrupt)` → `acp.MessagePrompt` (nothing runs, nothing is
    held: `c.Prompt`), `acp.MessageSteer` (a turn runs and the agent
    steers: `c.Steer`) or `acp.MessageHold` (no steering, others already
    held — never past them —, an interrupt, or the agent's own turn).
  - `acp.SteerOutcome(outcome, err)` reads `c.Steer`'s answer →
    `MessageDelivered` (injected; with `detached` true for
    `SteerStartedNewTurn`), `MessagePrompt` (`SteerPromptRequired`: the
    turn had ended), `MessageHold` (`ErrSteeringUnsupported`) or
    `MessageRefused` (any other error: yours to judge).
  - `q.Flush()` — the held messages go as a prompt now: the turn is over
    (idle, or it failed), no detached turn runs, no prompt is on its way.
  - **A detached turn**: codex-acp answers a steer that lands just after
    its turn ended by starting a turn of its own, which no `turn.end`
    reports and during which every status the client restates says idle.
    `acp.DetachedTurn` follows it: `Begin(now)` at the steer's answer,
    `Event(now)` for each event the agent sends and for a person's answer
    to one of its requests (before you make it), `Waiting(at)` for a look
    that found a request still waiting on a person (`at`: your clock read
    before you looked — a look that saw the request before an answer and
    gets to note it after moves nothing), `Over(now)` / `Deadline()` to
    know when it has been quiet for `Quiet` (`acp.DetachedQuiet`, 5 s),
    `End()`. It keeps no timer — arm yours for `Deadline()`. Treat the session as running meanwhile, hold messages,
    and end the turn in your own view at an interrupt (the client has no
    prompt to cancel). A request the agent makes outside a prompt leaves
    the client `idle` again once answered (it stayed `waiting_permission`).
- **Signed out?** (`authstate.go`): `acp.IsAuthRequired(err)` — the agent
  answered a session or a prompt "auth required" (-32000; it sees through
  the client's hint wrapping); `acp.SaysSignedOut(text)` — a status detail
  or a turn's error reads as "sign in" (an adapter that fails in its own
  words); `acp.AuthState{Needed, Injected, Refused}.SignedOut()` — whether
  to treat the session as signed out when you may have put a credential of
  your own in the agent's environment (`Needed`: `SessionState.AuthNeeded`;
  with `Injected`, only the agent's own refusal counts — a status probe
  can call an environment token's sign-in "none"). `p.SignInHint(where)`
  is the one sentence for a person: "the agent isn't signed in — run:
  ‹LoginCmd›", or "… — in ‹where›, run: …" when the reader may be elsewhere
  (xbind: "a terminal on ‹tile›").
- **Status words** (`summary.go`): a session in a word and in a line.
  `acp.Busy(status)` — a turn runs (`running`, `waiting_permission`,
  `cancelling`); `acp.TurnOver(status)` — it takes a prompt (`idle`,
  `error`). `acp.StateOf(status, signedOut)` is the word a list shows:
  `acp.StateStarting`, `StateReady`, `StateWorking`, `StateLogin`,
  `StateFailed`, `StateStopped`. `acp.Summary{Status, Pending, Questions,
  Turn}` is what an inbox compares (`==`) to know something changed —
  xbind's `term` event with `op: "status"` carries exactly these — with
  `Busy()` and `Waiting()` (it waits on a person). `acp.Need{Kind, Agent,
  What}` is what it waits for (`acp.NeedApproval`, `NeedQuestion`,
  `NeedLogin`) in words: `Heading()` ("Permission needed", "Question",
  "Sign in to ‹agent›") and `Text()` ("‹agent› wants to run ‹what› —
  approve or deny.", the question's own words, "‹agent› needs you to sign
  in to it."; bounded). xbind's notifications and the agent template's
  "Needs you" use them, so a person reads one wording.

The codec is exported too — `acp.NewConn(r, w)` / `acp.NewConnWith(r, w,
acp.ConnOptions{IDPrefix, Offset})` (`Call`, `CallCtx`, `Notify`, `Reply`,
`Serve`, `Expect` to adopt a call an earlier process sent, `Offset`),
`acp.NewDecoder` / `NewDecoderAt` (`Offset()`: the bytes consumed through
the last line read, bad lines included; a reader that lost bytes returns
`*acp.Gap{Lost}` from `Read` and the decoder counts them, drops the broken
line and reports `acp.ErrGap`), `acp.Encode` and the protocol types — for a
proxy between a client and an agent, or a scripted agent in tests.

### Testing an ACP client — `github.com/xbin-dev/xbin/sdk/acp/acptest`

A **scripted ACP agent** to test your client against without a real
adapter, a model or a network — the one xbind's own tests and the `fake`
provider (`XBIN_AGENT_FAKE`) run. It answers the handshake the way
claude-agent-acp and codex-acp do and plays a script chosen by words in the
prompt: `echo` by default, `perm` and `perm-edit` (a permission request),
`perm2…` (two at once), `plan…` (a plan approval), `ask…` (a form
question), `subagent…`, `workflow…` (xbin Agent's, with its view), `think…`,
`todo` (plan updates), `cards` (one tool call of every kind), `run: <cmd>` (a `terminal/*` round trip), `slow`,
`stall` (nothing until `session/cancel`), `fail` (signed out), `crash`,
`llm-call <text>` (one call to the LLM connector its environment names),
and more — the package doc lists every script and what it sends.

```go
import "github.com/xbin-dev/xbin/sdk/acp/acptest"

// in-process: your client writes to inW and reads outR
inR, inW := io.Pipe()
outR, outW := io.Pipe()
go acptest.Serve(inR, outW, acptest.Options{Steer: true})

// or as a program: the test binary serves as the agent
func TestMain(m *testing.M) {
	acptest.MainIfAdapter() // when started as the agent, serves stdio and exits
	os.Exit(m.Run())
}
argv := acptest.Command("--require-login") // [the test binary, "acptest", flags…]
```

| flag (`Options`) | what it adds |
|---|---|
| `--steer` (`Steer`) | `_session/steering`: `injected` into a running turn (its next chunk says `steered: ‹text›`), `promptRequired` when idle and asked for, else `startedNewTurn` |
| `--auto-mode` (`AutoMode`) | a mode `auto` between `ask` and `yolo` that skips an edit's permission request |
| `--require-login` (`RequireLogin`) | signed in only while `$HOME/.fakeacp/credentials` exists; auth methods `fake-login` (terminal, `<agent> login` asks for the code `fake-code`), `fake-api-key` (`_meta["api-key"].apiKey`; `bad` is refused) and `fake-device` (a device code through URL elicitation, then `elicitation/complete`) |
| `--persist` (`Persist`) | sessions kept in `$HOME/.fakeacp/sessions`; `session/load` replays exactly what a session sent |

With `--steer`, a prompt starting `detach` plays codex-acp's detached turn:
the turn waits for a steer, then ends (`end_turn`) before answering the
steer `startedNewTurn`, and the steered text's script plays as a turn of the
agent's own, with no prompt to answer.
| `--device-ms=N` (`DeviceDelay`) | how long after the URL is accepted the device sign-in completes (1 s) |

`Serve` returns when its reader ends (or `*acptest.ExitError` for
`crash`); `Options.Getenv` gives it a `HOME` of your test's own.

### Calling a model — `github.com/xbin-dev/xbin/sdk/llm`

The OpenAI-compatible wire as xbin's own components speak it (D226;
standard library only): the request, response and stream types of Chat
Completions and of the Responses API, token usage, the model list, prices
and the error shape. Use it with whatever your `llm` slot is bound to — the
workspace's LLM connector (`xbin:llm`, [llm.md](/docs/llm.md)) or a
provider tile such as `llm-gw`.

```go
import "github.com/xbin-dev/xbin/sdk/llm"

body, _ := json.Marshal(llm.ChatRequest{
	Model:    "xbin/default", // the connector's default model; or "<upstream>/<model>"
	Messages: []llm.ChatMessage{{Role: "user", Content: "Say hi."}},
}.WithStreamUsage()) // stream, with the usage chunk at the end
req, _ := http.NewRequestWithContext(ctx, "POST", os.Getenv("XBIN_IFACE_LLM_URL")+llm.PathChat, bytes.NewReader(body))
req.Header.Set("Content-Type", "application/json")
resp, err := xbin.Client().Do(req)
// … resp.StatusCode != 200: llm.ParseError(body) is the provider's message
err = llm.ReadSSE(resp.Body, func(_ string, data []byte) error {
	var c llm.ChatChunk
	if json.Unmarshal(data, &c) != nil {
		return nil // a keep-alive, or a shape you don't know
	}
	for _, ch := range c.Choices {
		fmt.Print(ch.Delta.Text())
	}
	if c.Usage != nil {
		u := c.Usage.Usage() // llm.Usage: input, output, cached, reasoning tokens
		_ = u
	}
	return nil
})
```

- **Types**: `ChatRequest` / `ChatResponse` / `ChatChunk`, `ResponsesRequest`
  / `Response` / `ResponsesEvent` (and the `Event…` type names),
  `ModelList` / `Model` (a provider's own members are kept in `Extra`;
  `ContextWindow()` reads the context size wherever the provider puts it).
  They write as well as read: a chunk's choice is `ChatChunkChoice`, a usage
  block's details `InputDetails` / `OutputDetails`, so a fake upstream or a
  translating proxy builds its answers from them.
- **Reading a stream**: `ReadSSE(r, fn)` reads events as the SSE format
  defines them (an event ends at a blank line; its data lines are joined).
  `ReadData(r, fn)` hands `fn` each `data:` line's payload by itself, which
  is how both wires write a stream — a JSON value per line — and also reads
  a server that leaves the blank lines out. Both stop at `[DONE]`, and both
  refuse a line past `MaxSSELine` (8 MiB) with `ErrSSELineTooLong`.
- **Usage** is one shape for both wires: `llm.Usage{InputTokens,
  OutputTokens, CachedTokens, ReasoningTokens, TotalTokens}`.
  `UsageFromBody` reads it from a whole answer or from one stream event; a
  relay that must not hold an answer back feeds the bytes it passes on to
  `StreamUsage` (an SSE stream) or `BodyUsage` (a plain body) — both
  `io.Writer`s — and asks `Usage()` at the end.
- **A relay** rewrites a client's request without dropping members it
  doesn't know: `llm.OpenRequest(body)` gives the model and whether it
  streams (`ErrBadStream` when `stream` is no boolean: a relay must read
  what its upstream will), `.Member(name)` any other member,
  `.SetMember(name, raw)` to replace one (`nil` removes it — what the LLM
  connector does to a described model's reasoning effort), and
  `.Body(model, streamUsage)` the body to send — always written anew, each
  member once. `StreamUsage.Events()` and `BodyUsage.Bytes()` say how much
  passed, for an estimate when an answer ends without its usage. `JoinURL(base,
  path)` joins a provider's base URL with or without `/v1`.
- **Prices**: `llm.PriceTable{"gpt-5": {In: 1.25, Out: 10}}.Cost(model,
  usage)` in USD (per million tokens; `CachedIn` prices cached input).
- **Errors**: `llm.WriteError(w, status, llm.Error{…})` answers in OpenAI's
  shape, `llm.ParseError(body)` reads one.
- **Rate limits** (D333) — the rule xbind's LLM connector and the `llm-gw`
  tile hold a call by, for a client or proxy of your own:
  `llm.Throttled(status, header, body)` reports a short-term rate limit (a
  `429`, or a `503`/`529` with `Retry-After`, unless the body says a
  used-up quota or balance, or a request too large for the limit —
  `llm.HardLimit(body)`); `llm.RetryAfter(header, now)` is the wait it
  states (`Retry-After` in seconds or as a date, `retry-after-ms`,
  `x-ratelimit-reset-tokens`/`-requests`); `llm.Backoff(n, jitter)` the
  wait when it states none (1, 2, 4, 8, 15, then 30 s, less up to a fifth
  by `jitter`). `llm.HeldHeader` (`X-XBin-LLM-Held`) is the answer header
  that says a call was held — `llm.ParseHeld(v)` reads it, `llm.HeldValue`
  writes it.

### An LLM key for a coding tool — `xbin.LLMKeyFor`

A tile whose `llm` slot is bound to xbind's LLM connector (`xbin:llm`,
[llm.md](/docs/llm.md)) calls it with its own credential. A coding agent
the tile runs in a sandbox must not hold that credential, so the tile asks
for a **narrow key** instead — good for the connector's model routes only,
metered to the person and the tile:

```go
k, err := xbin.LLMKeyFor(ctx, xbin.LLMKeyOpts{User: person, TTL: 24 * time.Hour,
	Label: "codex run 12", Sandbox: box.ID})
switch {
case errors.Is(err, xbin.ErrLLMUnavailable): // no connector here (or an older xbind): run it on its own sign-in
case errors.Is(err, xbin.ErrLLMKeyForbidden): // the slot isn't bound to xbin:llm, User isn't who this backend acts for, or the caller isn't the backend
case errors.Is(err, xbin.ErrLLMKeyLimit): // too many of this tile's keys are alive: end the ones no longer in use
}
defer xbin.RevokeLLMKey(context.Background(), k.ID) // when the run ends — or
// xbin.RevokeLLMKeysLabeled(ctx, "codex run 12"): every key asked for with that
// label, with no id to keep (a successor after a restart can end the run's key)

env, _ := provider.ConnectorEnv(acp.ConnectorParams{URL: box.LLM.URL, Key: k.Token,
	Model: model, Serves: acp.ServeConnector}) // sdk/acp, above: the CLI's variables
```

- `User` is the person the run acts for and must be the one this backend's
  credential acts for — a partition's person
  ([partitions.md](/docs/partitions.md)); `""` takes them. A backend that
  serves everyone acts for nobody: its key is metered to the tile alone.
  xbind refuses any other name: a tile never mints a key for someone else.
- **Only a backend asks**: the call is made with the tile's own credential
  (its instance or partition token — what `xbin.Client()` carries in a
  backend). The tile's frame, a terminal and an agent session are refused.
- `TTL` is a day at most (and by default); a key also ends when xbind
  restarts. Revoke it when the run ends — and don't treat that as best
  effort: retry until xbind acknowledged it. A run that goes on past a day
  keeps its key alive with `xbin.RenewLLMKey(ctx, k.ID, 0)` well before it
  expires (`ErrLLMKeyGone`: it ended; ask for a new one) — so a key whose
  backend went away is dead within a day, whatever was forgotten.
- A tile holds at most 64 live keys for one person and 512 in all
  (`ErrLLMKeyLimit`). A key names the deployment its backend runs in:
  `RevokeLLMKeysLabeled` ends that deployment's only, and the tile's edge
  policy for the deployment holds on every call made with it.
- `Token` is a secret: pass it in the tool's environment, keep it out of
  stores and logs, and redact it from what the tool prints.
- **Where the tool reaches the connector** is the sandbox's to say. A
  sandbox created with the connector asked for — `llm: true` on a sandbox
  manager's create ([sandbox-manager.md](/docs/sandbox-manager.md)),
  `xbin.SandboxNet{LLM: true}` on xbind's own runtime — names the address
  in its row (`llm.url`; `SandboxNetInfo.LLM`): an OpenAI base URL at the
  sandbox's gateway, served by xbind's LLM-only listener whatever the
  sandbox's egress. No address there means no connector: fall back.

### Resources, vault, bus

```go
kv := xbin.KV(xbin.Resource("events"))      // resources.md for the full KV API
path := xbin.Resource("db")                  // sqlite file path (same-scope)
secret, err := xbin.Secret("imap-pass")      // own vault
err = xbin.SetSecret("imap-pass", v)          // write / rotate it (DeleteSecret removes)
err = xbin.Publish(xbin.Resource("bus"), "events/created", ev)
err = xbin.Subscribe("deploys", "res:apps/ci/bus", "deploy/", "/on-deploy") // push, below
```

`xbin.Resource(name)` reads `XBIN_RES_<NAME>`; empty string = not granted.
A tile's frontend can't reach the vault API (D30), so a settings page that
takes a token posts it to the tile's own backend, which stores it with
`SetSecret` — gate that route on `xbin.Caller(r).UserCanWrite()`, since
anyone who can open the page reaches the backend at full role.

A backend reacts to bus traffic with a **push subscription** (D85): xbind
POSTs each matching event to your endpoint as `From: xbin/bus`, starting an
idle backend. Subscribe at start (idempotent by name); the component needs
`reader` on the bus in `uses`:

```go
_ = xbin.Subscribe("deploys", "res:apps/ci/bus", "deploy/", "/on-deploy")
mux.HandleFunc("POST /on-deploy", func(w http.ResponseWriter, r *http.Request) {
	if xbin.Caller(r).From != "xbin/bus" { http.Error(w, "", 403); return }
	var ev xbin.BusEvent // {ID, Subscription, Resource, Topic, Data, TS}
	_ = json.NewDecoder(r.Body).Decode(&ev)
	// at-most-once; ev.ID dedupes a publish that reaches several subscriptions
})
```

`xbin.Unsubscribe(name)` removes it; `GET /api/xbin/bus/subscriptions`
lists yours with delivered/dropped/failed counters. One exception to
"starting an idle backend": a user partition of a partitioned tile
([partitions.md](/docs/partitions.md), in development) gets events of a
shared resource or another tile's bus only while it runs.

### Saving a file others save too — `github.com/xbin-dev/xbin/sdk/savefile`

A tile's files have more than one writer: its backend, a coding agent, a
shell, a person in the tile window's editor. A backend that reads such a file,
changes it and writes it back loses what somebody saved in between, also when
it compares the file with what it read and then renames the new one over it.
`savefile.Write` closes that gap:

```go
import "github.com/xbin-dev/xbin/sdk/savefile"

was, err := os.ReadFile(p)
// …
_, err = savefile.Write(p, bytes.NewReader(change(was)), savefile.Options{Check: savefile.Still(was)})
if errors.Is(err, savefile.ErrChanged) {
	// somebody saved it meanwhile, and theirs is there: read it again
}
```

- **What it does.** The new file is written beside the old one and synced; then
  the two change places in one step, and what came out is looked at. When
  somebody has saved the file since `Check` last accepted it, theirs goes back
  to its place and the write answers `Check`'s error. A reader finds the old
  file or the new one, never a part.
- **`Options.Check`** is asked whether what is there may be replaced: with its
  `Lstat` (nil: nothing is there), and a directory and a name to read it
  through. `Still(was)` accepts exactly those bytes, `Still(nil)` only a file
  that doesn't exist yet; for an etag of your own, write one. Without a `Check`
  whatever is there is replaced.
- **Modes.** A file that is replaced hands on its permission bits; a new one
  gets `Mode` (0644). `Dress` decides both, and the owner, yourself.
- **Links.** A link at the path is replaced and never followed. For a
  directory whose own path others may swap, hold it open: `WriteIn` and
  `RemoveIn` take an `*os.Root` (Go 1.25).
- **Temporary files** are named `.<name>.<16 hex digits>.tmp`, which xbind's
  watcher and code view pass over; `savefile.IsTemp` tells them, for a
  directory you list or watch yourself. One that a killed process left goes
  with a later write of the same file.
- **What is left open.** NFS, CephFS and 9p can't exchange two names, and nor
  can a system other than Linux: there the new file is renamed over the old one
  right after a last look, and a save in that instant is lost. Everywhere, a
  program that writes in the file in place may have found the old file just
  before and write only after it has gone.

### Your code in a tile deployment

A tile can run more than one deployment of its code
([tile-deployments.md](/docs/tile-deployments.md)): the primary, which
everyone and everything else reaches, and others (`dev`, …) its developers
open at `/c/<tile>+<name>/`. Your backend runs unchanged in each; the SDK
needs nothing new, and nothing in it changes for a tile that has only its
primary.

- **Same names, own state.** `Self()`, `Resource(name)` and the vault keys are
  the same in every deployment, and xbind resolves each call by your token: a
  non-primary deployment gets its own data, its own vault (where the
  primary's keys start as placeholders with no value — `Secret` answers an
  error until a tile manager copies them over) and its own log.
- **Calls stay in your deployment.** `xbin.Client()` calls to `/api/<self>/…`
  reach your own deployment, never another one of the tile. Calls to other
  tiles reach their primary under the tile's edge policy: by default read
  only, so a write to another tile is answered as a `reader` call (llm-gw's
  completions refuse it), some edges are blocked outright, and a write to
  another scope's resource is refused.
- **Side effects are held.** `NotifyUser` answers success but nothing is sent
  or kept in anyone's inbox (the developers see "would notify" in the
  Deployments panel); `Status` and `Notify` show only in that panel.
- **Registrations are the deployment's own.** `Subscribe` and a cron
  registration fire for the deployment that made them, never the primary,
  unless a tile manager switched its deliveries off (the answer then says
  `dormant`). An interface instance or ingress host registration succeeds
  (the answer says `dormant`), so start-up code doesn't crash, but nothing
  routes to it until the deployment becomes the primary.
- **Callers can tell.** A call from another tile's non-primary deployment
  carries `Caller(r).Deployment`; a provider that must refuse test traffic
  checks it.

### Partitioned tiles (in development)

A tile that declares `"partition"` runs one backend instance per person who
uses it, plus an optional global instance
([partitions.md](/docs/partitions.md) — in development; on an xbind that
doesn't partition, these read nothing and the tile runs as one instance):

```go
xbin.Partition()        // "user:<id>" | "global" | "" — $XBIN_PARTITION
xbin.PartitionUser()    // the person of a user partition, "" otherwise
xbin.RequirePartition() // first thing in main: exit 3 unless xbind runs this
                        // as a partition — an older xbind, which ignores
                        // "partition", then runs no backend instead of one
                        // shared by everybody
xbin.GlobalURL("runs/42") // http://xbin/api/<self>/runs/42?xbin-partition=global
                        // from a user partition (the call arrives at global
                        // as the partition's person); the plain URL elsewhere
```

Your code needs nothing else: `Resource(name)`, the vault and registrations
are the partition's own. `RequirePartition` returns in `global` too, and
`global` is one instance for everyone who reaches it — other tiles, the root
token, every person's `GlobalURL` calls, and every writer of a non-primary
deployment whose code asks for partitions: serve per-person data only where
`PartitionUser() != ""`.

**Partition mail** carries an item between the global instance and one
person's partition ([partitions.md](/docs/partitions.md) §Partition mail):

```go
id, err := xbin.Mail("user:alice", "handoff/dm", v) // global → a person; a partition mails "global" only
id, err = xbin.MailWith("user:alice", "handoff/event", v,
	xbin.MailOptions{TTL: 24 * time.Hour, Source: "apps/webhooks"}) // expiry; a private trigger's source
pg, err := xbin.InboxPage(after, 100) // this partition's own unacked items, oldest first
err = xbin.Ack(ids...)                 // done with them: they are gone
```

`MailItem.From` is stamped by xbind (`global` or `user:<id>`): trust it,
never a person named in `Data`. Delivery is at-least-once, so dedupe by
`ID`. A page stops at its limit or at about 8 MiB of data, so a short page
isn't the end: read on with the last item's `ID` while `MailPage.More`
(`Inbox` is `InboxPage` without it). With `"partitionMail": "/mailbox"` in
`xbin.json` (beside `"global"`), xbind POSTs a `MailBell` (`{partition,
pending}`, `From: xbin/mail`) to that path while the inbox holds items;
without it, poll `InboxPage`. On an xbind without partition mail they
return an error naming `partition-mail/1`.

Each call has a `…Context` variant that gives up when its context ends —
`MailContext`, `MailWithContext`, `InboxPageContext`, `InboxContext`,
`AckContext` — with an error wrapping the context's. The plain calls wait
for xbind however long it takes; a doorbell handler, which xbind rings again
later anyway, bounds its reads:

```go
ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
defer cancel()
pg, err := xbin.InboxPageContext(ctx, after, 100)
err = xbin.AckContext(ctx, ids...)
```

A read that gives up loses nothing: an item stays until it is
acknowledged. An ack that gives up may have taken effect; acknowledging
again is nothing to do. A **send** that gives up — or fails without
xbind's answer — may or may not have made its item, and the sender never
learns the id: sending again makes a second item with a new `ID`, which
dedupe by `ID` doesn't catch (that catches the same item delivered again).
A sender that retries puts its own key in `data` — the id of the event it
passes on, say — and the addressee dedupes by that key too; otherwise,
don't retry.

### Notifying a person — their inbox and their phone

The rule, before any call: **notify only when the person can do something
about it, say in the title what; quiet for what finished; otherwise it stays
in front of them until it is done, so say when it is.** "Deploy v2.3 needs
your approval" is a notification; "Sync ran" is not one.

**What waits for people: `Waits`.** An approval, a question, a decision with a
deadline: write one function that says *everything that waits right now*, and
name it once, before `Serve`. xbind tells each person what is new to them, once,
keeps it in front of them, and takes it off every screen when it isn't on the list
any more. There is nothing else to call: no account of who was told what, no end
to forget.

```go
func main() {
	a := load()
	xbin.Waits("approvals", a.waiting)
	xbin.Serve(a.routes())
}

// waiting is every request that waits for its approver now.
func (a *app) waiting(ctx context.Context) ([]xbin.Waiting, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []xbin.Waiting
	for _, q := range a.requests {
		if q.State != "open" {
			continue // approved, rejected, withdrawn, lapsed: not on the list is done
		}
		out = append(out, xbin.Waiting{User: q.Approver, Key: q.ID,
			Title: "Approve or reject: " + q.Title, Body: "It lapses on " + q.Due.Format("2 January") + ".",
			Link: "#requests/" + q.ID})
	}
	return out, nil
}

// daily is a cron job's: it changes the data, and notifies of nothing above.
func (a *app) daily(w http.ResponseWriter, r *http.Request) { a.lapse(time.Now()) }
```

Your handlers and your daily check only change the data, and the function only
reads it. Send no notification of your own for what is on the list: it would be a
second one, which nothing ends. `Serve` asks the function when the tile
starts, after every request that isn't a GET (a person's change, a webhook, a
cron job, a button of the notification), and every minute, for what time alone
changes; what it returns is sent where it differs from the last.

- **One function, the whole list, from your own data.** It leaves out nothing:
  what isn't on the list is done, for everyone. If it can't read your data it
  returns the error: that is "not known", nobody's notification ends, and it is
  asked again. It is asked often, so it reads nothing far away. One name
  (`"approvals"`) for each kind of thing that waits, each with one function.
- **On the list means told once.** A changed title, body or link is changed where
  it stands, silently, and what the person put away stays put away. A thing that
  left the list and is back is new again.
- **`Key` is the thing's id**, with no date or count in it: another key is
  another thing, and is told. One that waits for two people is on the list twice,
  once for each `User`.
- `Level` is important unless you say `NotificationNormal`; `Actions`, `Group`,
  `Picture` and `Person` are as below. Those stay as they were when the thing was
  told: where a button's meaning changes (another version to approve), that is
  another key.
- **What goes wrong is in your log** (`bx logs`), and costs the other things
  nothing: no such reader of this tile, no title. A list that xbind couldn't take
  whole, since it was too much at once or xbind was restarting, is said again by
  itself. An older xbind tells nobody, and the log says that once.
- **Sooner than a minute, for what no request changed** (a goroutine, a socket's
  message), and in a backend that doesn't use `Serve`:
  `err := xbin.NotifyWaiting(ctx, "approvals", a.waiting)`, with no lock held that
  the function takes (it answers an error after 5 seconds then, and the list is
  sent once the lock is free). It goes on when the page that `ctx` is of closes; a
  `*xbin.WaitingError` names what wasn't told.

**A single thing whose end is in one place: `NotifyNeeds`, and `NotifyDone`
there.** It is on you to end it: from everywhere it is settled, with the same
key. Where that is more than one place, or a check finds what waits, use
`Waits`.

```go
u := xbin.Caller(r).User // the person who started it

// something is stuck on them. It stays in front of them, on the web and on
// their phones, until you say it is done or they put it away. key names it.
err := xbin.NotifyNeeds(ctx, u, "import-17", "Choose what to do with 3 duplicates", "The import waits for it.", "#imports/17")

// it is done: off every screen of everyone who was told
err = xbin.NotifyDone(ctx, "import-17")
```

Nothing else takes it from in front of the person: not their opening it, not
their looking at your tile, not time. The key is the thing's id, and one send is
enough: the same key again shows it again.

**Nothing waits: two words more.** As all of these, they go on when the request
whose `ctx` they got is over.

```go
// something of theirs finished in the background: pick it up when you like.
// Quiet: in their list, on their phone without a sound; opening it ends it.
err = xbin.NotifyFinished(ctx, u, "Your export is ready", "orders-2026.csv, 4 MB", "#exports/9")

// something happened that they must know. It stays until they put it away.
err = xbin.NotifyKnow(ctx, u, "Your card was declined", "Orders are paused until it is replaced.", "#billing")
```

`NotifyNeeds` takes buttons after the link: `xbin.NotifyNeeds(ctx, u, key,
title, body, link, xbin.NotificationAction{…})`. They are shorthands over
`NotifyUserWith`, which has every field; `NotifyUserResult` also says what
xbind made of it:

| | level | needs | collapse id |
|---|---|---|---|
| `Waits` | `important` | yes | (its own: the list and the key) |
| `NotifyFinished` | `quiet` | | |
| `NotifyNeeds` | `important` | yes | the key |
| `NotifyKnow` | `normal` | | |
| `NotifyUser` | none named: `normal` | | |

```go
res, err := xbin.NotifyUserResult(ctx, xbin.UserNotification{User: u, Title: "Ann Smith: lunch on Friday?",
	Body: "The place by the canal, 12:30?", Link: "#m=42", Kind: "mail", CollapseID: "m-42",
	Group: "inbox", GroupTitle: "Inbox",
	Person: "Ann Smith", Picture: avatarJPEG}) // whose it is: an avatar on the phone and the web
if errors.Is(err, xbin.ErrNotifyRateLimited) { /* back off */ }
// res.ID: the row; res.Level: what it was stored as; res.Limited: your budget lowered it
// res.Hint: how it could be better, for you (no place to act, a picture that couldn't be used)
```

Each notification becomes a row in the person's **notification inbox** —
kept by xbind, with 30 days of history — and a push to their xbin app
devices. It is the platform's `POST /api/xbin/notify`
(docs/protocol/notifications.md; the push: docs/protocol/devices.md §Push
notifications), so node/python backends call that route with the same body,
`POST /api/xbin/notify/waiting` for a list of what waits, and `POST
/api/xbin/notify/resolve` for the end of one. Notify from the **backend**;
a tile's frontend notifies only the person using it, with the same words:
`xbin.notifyFinished`, `notifyNeeds`, `notifyKnow`, `notifyDone`
([elements.md](/docs/elements.md) §Status & notifications).

**A picture of your own.** Your tile's icon is on every notification it
sends. `Picture` (the bytes of a PNG or a JPEG, at most 256 KB) or
`PicturePath` (a path of your own API that answers one) adds the
notification's own: a sender's face, a camera's frame. `Person` names whom it
shows, and the phone draws it as a message from them: only where it is one.
xbind keeps its own small encoding (128 px), and a picture it can't use never
costs you the notification: `res.Hint` says why it was left out.

**Buttons** let the person answer it where it stands: on the lock screen, in
the app's inbox, in the web's. Each calls **your own API** — xbind makes the
call when they press it, as your page open in front of them would, so your
handler reads `xbin.Caller(r)` as ever — or opens the tile at a place:

```go
err = xbin.NotifyUserWith(ctx, xbin.UserNotification{User: u, Title: "Ann: lunch on Friday?",
	Body: msg.Preview, Link: "#m=42", CollapseID: "m-42", Actions: []xbin.NotificationAction{
		{ID: "archive", Label: "Archive", Icon: "archive", Path: "/messages/42/archive"},
		{ID: "reply", Label: "Reply…", Path: "/messages/42/reply", // your handler gets {"text": "…"}
			Input: &xbin.NotificationInput{Placeholder: "Your reply", Button: "Send"}},
		{ID: "delete", Label: "Delete", Destructive: true, Method: "DELETE", Path: "/messages/42"},
	}})
```

At most four, one of which takes words; a `Body` is JSON of at most 4 KiB. A
press runs once: answer 2xx and the notification is taken back everywhere,
anything else and it stays, with "mail answered 500." under it (your status,
never your words; 409 reads as "already decided, or has changed since", so
answer that to a press that comes too late). `Unlock` makes a phone ask to be
unlocked first, as `Destructive` and an `Input` do: for an approval, or an
answer in the person's name. Handle a press like any request — check the caller, make a
second one harmless — and don't count on it alone: an older xbind or app
shows no buttons, and a long text can leave a push no room for them. The
wire: [protocol/notifications.md](/docs/protocol/notifications.md) §Buttons.

- The person must be able to **read this tile** — anyone else (and an
  unknown or disabled account) is refused with 403. The notification names
  your tile; opening it (in the web shell or from the phone) opens the tile
  at `Link` (`#fragment`, `?query` or a path inside the tile — never another
  URL; `..` segments are refused, even percent-encoded).
- **Levels.** `NotificationQuiet`: something finished — in the inbox, not
  counted, on the phone without a sound or a banner; it ends when they open
  it, when you say `NotificationRead`, or after a week.
  `NotificationNormal`, the default: it stands until it is done or put away —
  a pop-up on the web, an alert and the badge on the phone.
  `NotificationImportant`: the same, first in the list and through a Focus.
  Use important sparingly: its budget is small.
- **Group** is the place inside your tile it belongs to (a conversation, a
  project): the web groups by it and the phone threads by it. **Needs**
  marks a notification that waits for the person: they are the ones it is stuck
  on. **Expires** is when it stops mattering: it then leaves by
  itself. `NotifyDone(ctx, key)` is `ResolveNotification(ctx, "", key,
  NotificationResolved)`: with no user it is done for everyone you
  sent it to; from a frontend, for its person only.
- **Budgets: nothing is lost.** Per person, your tile may store 30 normal
  notifications an hour (10 at once), 6 important an hour and 20 a day, and
  120 quiet an hour. Over a budget the notification is stored a level lower
  (important → normal → quiet), marked limited and saying why; past the
  quiet one an hour's notifications collapse into one "N more" row.
  `NotifyUserResult` says what your notification was stored as, and
  `Limited` when your budget lowered it — never what other tiles send. A
  tile that keeps going past its important budget is held to normal for a
  day. One that waits (`Needs`) is never stored quiet by a budget.
- **The person decides.** They can cap your tile at normal, quiet (a muted
  tile: kept in the inbox, never pushed) or off (nothing kept: `res.ID` is
  ""), and put away what you send: on the web and on their phones each for
  itself.
- **Seen isn't done.** When the person sees the thing in your tile,
  `ResolveNotification(…, NotificationRead)` ends a quiet one. One that isn't
  quiet it only marks opened: `NotifyDone` is what ends it.
- **Pushes are best-effort.** Nothing is pushed when the workspace has push
  off, the person registered no device for it, muted your tile, or has had
  too many notifications from tiles this hour (240 deliveries — one per
  device — in bursts of 40, across every tile — over it they are dropped,
  not refused, so no tile learns what the others send); the inbox row is
  kept either way.
- **Rate-limited**: 120 calls an hour per tile (bursts of 20) go as asked;
  past that up to 120 more an hour are kept in the inbox as quiet — never
  pushed — and `NotifyUserResult` says so (`Level` quiet, `Limited`, `Why`
  in xbind's words with the numbers); past both, `ErrNotifyRateLimited`
  (429, `Retry-After`; on an xbind without the inbox, past the first 120).
  Notify for things a person must act on or asked to know, not for every
  event — a summary with a `CollapseID` beats a stream.
- Plain text only, short: titles over 120 characters and bodies over 1000
  are cut. The content is sealed end to end to the device; the push relay
  never sees it.
- **On an older xbind** everything but `Waits` and `NotifyWaiting` still sends: one before `inbox/2` ignores
  the picture, `person` and answers no hint, shows a quiet one in the inbox
  alone, and has every notification end when it is opened; `NotifyDone`
  works there as `ResolveNotification` does. One before `inbox/1` ignores the
  levels too, `NotifyUserResult` answers an empty `ID`, and `NotifyDone` and
  `ResolveNotification` return an error wrapping
  `xbin.ErrNotificationsUnsupported`.
- `xbin.Notify(level, message)` is different: a toast in the web shell,
  gone in seconds, never stored.

### Is a person still one of this tile's users? — `xbin.AccessOf`

`xbin.Caller(r).UserLevel` says what the person **calling now** may do. A
credential your tile keeps past that call — an SSH key, an API token or a
webhook secret a person registered on your page — outlives it: they may be
removed from the workspace or from the tile later, and the credential would
still name them. Check it at each use:

```go
a, err := xbin.AccessOf(ctx, key.User) // GET /api/xbin/access/<user>
if err != nil || !a.CanRead() {        // fail closed: no answer is no
	// refuse, and mark the credential inactive rather than delete it —
	// access may come back
}
```

- `a.Level` is `none | read | write | terminal` on **this tile** — what
  `UserLevel` would say if they called now; `a.Active` is false for a
  disabled or deleted account (its level is then `none`). `CanRead()` /
  `CanWrite()` fold both.
- Only the backend asks (its instance token), and only about its own tile;
  an unknown id is level `none`, never an error. An error means xbind
  didn't answer — don't let the credential in. Cache answers briefly (the
  sandbox-terminal tile keeps them 30 s) rather than asking on every
  packet.

### Acting as a person — `xbin.AsPerson()` (xbind's own agent component)

For the backend of the **workspace agent**: a sealed component that ships
inside xbind, partitioned per person, which xbind lets act as its person
([auth.md §Delegation](/docs/auth.md#delegation-a-persons-workspace-agent),
[protocol/delegation.md](/docs/protocol/delegation.md)). A tile of your own
that calls these gets `401`: who may delegate is xbind's table, not a
grant.

```go
xbin.Client()                 // the component itself: its kv, vault, bus, notify
xbin.AsPerson()               // the person this partition belongs to: xbind's
                              // API under the delegation cap, and /api/<tile>/…
                              // where they can read the tile, at their level

req, _ := http.NewRequestWithContext(ctx, "GET", "http://xbin/api/apps/mail/inbox", nil)
ctx = xbin.InAgentSession(ctx, sess.ID) // the conversation's handle: every AsPerson() call made
req = req.WithContext(ctx)              // with this context carries it (X-XBin-Agent-Session)
resp, err := xbin.AsPerson().Do(req) // reads need nothing more
if err := xbin.DelegateRefusal(resp); err != nil { … }  // nil for 2xx; else *DelegateError
```

**Agent sessions.** A conversation runs under a handle xbind issues — its
scope (what the person let it see) and its model. Open one, put it in the
context once, and pass the context down:

```go
sess, err := xbin.OpenAgentSession(ctx, &xbin.SessionScope{Orgs: []string{"workspace"}}, "local/llama") // nil scope: all
ctx = xbin.InAgentSession(ctx, sess.ID)
conn, _ := xbin.ConnectionOf(ctx, sess.ID, "")       // connected tiles by name; blocked ones as counts and reasons
m, _ := xbin.MapOf(ctx)                               // tiles, screens, orgs — within the scope and the rules
hits, _ := xbin.DocsSearch(ctx, "standing approval", 5); page, _ := xbin.DocsPage(ctx, hits[0].Path, hits[0].Section)
sess, err = xbin.SetSessionModel(ctx, sess.ID, "hosted/big") // errors.Is(err, xbin.ErrModelTaint): the conversation has
                                                             // seen data of err.(*xbin.DelegateError).Orgs — open a new one
```

`xbin.StartDefaultsOf(ctx, tile)` says what a tile agent started there
would open with (xbind resolves harness, mode and network; a start may
name only its tile, and carry its first `prompt`). For what the backend
keeps itself, `xbin.SessionAllows(ctx, id, orgs)` asks whether the
session's model may see those orgs' data and `xbin.TaintSession(ctx, id,
orgs)` records that the conversation took it in (add-only).

The holder's own model calls (`xbin.Client()` to its `llm` binding) send
the same id as `xbin.AgentSessionHeader`: the connector serves them on the
session's model only ([llm.md](/docs/llm.md)). xbind tells the backend when
something it waits on changed — `xbin.ReadHolderNotice(r)` on the notice
path gives `{Partition, Events: [{Kind, ID}]}`: kinds and ids only; answer
2xx at once, then re-read what they name. A notice is a hint from outside
the conversation, never a fact.

Every **side effect** — a non-`GET` call to a tile's API, starting a tile
agent (`POST /api/xbin/term/sessions`), creating a tile — needs the
person's approval, and xbind checks it. Ask, wait, then send exactly what
was approved:

```go
info, _ := xbin.DryRun(ctx, "POST", "/api/apps/mail/send") // what it would be: tile, level, role,
                                                           // needsApproval — nothing runs
ask, err := xbin.RequestApproval(ctx, "POST", "/api/apps/mail/send", body, "send the summary to Ada")
// the person is told (an event, a push) and answers in their own session;
// summary is shown as the agent's words, beside xbind's own description
for {
	a, err := xbin.ApprovalOf(ctx, ask.ID)
	if err != nil || a.Decided() { return /* denied, expired, withdrawn */ }
	if a.Approved() { break }
	// wait: the person answers when they answer
}
req, _ = http.NewRequestWithContext(ctx, "POST", "http://xbin/api/apps/mail/send", bytes.NewReader(body))
req.Header.Set("Content-Type", "application/json") // part of what was approved
xbin.WithTicket(req, ask.ID)         // once, within 15 minutes; another method, path,
resp, err = xbin.AsPerson().Do(req)  // query, body or content type is ErrBadTicket
```

`AsPerson()` follows no redirect — a tile's 3xx is the response you get,
and `DelegateRefusal` reports it as an error: the call a person approved is
one call. A body is approved as JSON (send exactly `Content-Type:
application/json`, or the type you asked with: the whole header is bound); `xbin.RequestApprovalAs(ctx, method, path,
contentType, body, summary)` asks for another content type.
`xbin.StandingApprovals(ctx)` lists what the person lets their agent do
without a ticket — each one call (`Scope "call"`: `Method` on `Path`) or
every write to a tile (`Scope "tile"`); `a.Covers(method, path)` answers
for one. `xbin.WithdrawApproval(ctx, id)` takes a request back. What a
running turn of your agent files can wait to reach the person's phone until
the turn ends (D383): file it under `xbin.AtTurnEnd(ctx)` — it is listed at
once, `AnnounceBy` says xbind holds its notification — and when the turn
ends call `xbin.Announce(ctx, requestIDs, changeSetIDs)` under the same
agent session; xbind sends what nobody announced after 10 minutes, and an
xbind before this reads no mark (zero `AnnounceBy`: notified at filing).
`xbin.ProposeChanges` and `xbin.ProposePlan` take the same context.
Starting a tile agent without a ticket works only when the person
allowed it in their agent preferences, and then without `mode`, `net` or
`api` in the body — those are the preference's.

Admin changes are never calls: an admin's agent **proposes** them, the
person approves, xbind applies.

```go
cs, err := xbin.ProposeChanges(ctx, "let the report read the calendar", []xbin.Change{
	{Kind: "grant.add", Args: map[string]string{"from": "apps/report", "target": "apps/calendar", "role": "reader"},
		Why: "the weekly report lists meetings"},
})
// cs.Items[i].Line, .Effects, .Warnings, .Notes, .Blocked are xbind's description
// (a warning starts the line unticked on the review, a note doesn't: D294);
// later: xbin.ChangeSetOf(ctx, cs.ID) → State and each item's Result
```

Multi-step work is one proposal: `xbin.ProposePlan(ctx, title, lines)`
takes the same kinds and two more — `tile.create {template, path, owner?}`
and `agent.start {tile, brief, harness?, mode?}` — and a later line may
name a tile an earlier line creates. Any person's agent may propose one;
each item says whether it is the person's own to apply or an admin's
(`Admin`, `NeedsAdmin`), which lines it needs (`Needs`), and, once
applied, what it made (`Out`: `{"path"}` or `{"session"}`)
([protocol/delegation.md](/docs/protocol/delegation.md) §Plans).

The refusals to tell apart (`errors.Is` on what `DelegateRefusal` and the
helpers return; `*DelegateError` carries xbind's `Message`, fit to show):

| Error | Meaning | Do |
|---|---|---|
| `ErrNotDelegated` | the route isn't in the delegation cap (the admin API, answering a tile agent, …) | don't retry; no approval changes it |
| `ErrNeedsApproval` | a side effect without the person's approval | `RequestApproval`, then `WithTicket` |
| `ErrBadTicket` | the ticket is unknown, unapproved, expired, used, or for another call | ask again |
| `ErrNoSession` | the call carries no live agent session | `OpenAgentSession`, `InAgentSession` |
| `ErrHiddenByScope` | the tile is outside the session's scope — hidden by the person | tell the person; they widen the scope |
| `ErrModelTaint` | the session can't change to that model: orgs it has seen data of (`Orgs`) don't allow it | open a new session on that model |
| `ErrPolicyRefused` | the tile, or the org that owns it, keeps the agent out — or the person can't read it; `Message` says why | tell the person; don't retry |
| `ErrAgentPaused` | the person paused their agent | stop until they resume |
| `ErrAgentOff` | workspace agents are off here, this person wasn't given one (`Refusal: "no-agent"`), or the agent is held (`"held"`) | stop |
| `ErrTaintedBrief` | a start, prompt or queued message was refused: the conversation holds data of an org whose model rule the tile agent's model source doesn't satisfy (`Message` names the org and the rule) | tell the person; a new conversation that hasn't seen that data may brief it |
| `ErrSessionMode` | the tile agent session is now in a mode that doesn't ask before it acts, and its person didn't approve it in that mode | tell the person; they switch it back or send the message themselves |
| `ErrHarnessCommand` | the text begins with `/`, which the coding agent reads as one of its own commands | say it in words |
| `ErrAdminRead` | admin state without the person's opt-in | propose nothing; say how to opt in |
| `ErrRateLimited` | more than 30 acts a minute; `RetryAfter` says when | wait |

A `*DelegateError` with an empty `Refusal` is the called tile's own
refusal. `Said` is what an outside MCP server itself wrote behind xbind's
refusal (a JSON-RPC error's message, a request it sent): an outsider's
words, never part of `Message` — show it as data (D240). Data that reaches the component from other tiles — bus events,
partition mail, anything a tile's API returns — is untrusted input.

`xbin.BriefStanding` is xbin's standing lines (D270), word for word: end a
brief for a tile agent's start with it, after a blank line, and xbind's
review labels the block xbin's (`briefBy: "agent+xbin"`,
[delegation.md](/docs/protocol/delegation.md) §Updates); a brief that
carries its first line anywhere else is refused. `xbin.BriefStandingSeveral`
is the same block for a start on several tiles.

### Tile sandboxes, for manager tiles — `xbin.SandboxAPI()`

A **manager tile** serves the sandbox-manager contract
([sandbox-manager.md](sandbox-manager.md)) to other tiles and can have
xbind run its sandboxes (D120). Its backend needs **`cap:sandboxes`**, a
grant only a workspace admin approves, and an xbind running with
`--isolate`. The routes are in [protocol/sandboxes.md](/docs/protocol/sandboxes.md);
the SDK has one call per route. The xbin repository's
`examples/sandbox-go` is the smallest manager built on it — each of its
routes a few lines (its `API.md`):

```go
sbx := xbin.SandboxAPI()
rt, err := sbx.Runtime(ctx) // modes, egress classes, limits (rt.Limits.Flows too), and rt.Caps: what this xbind serves
info, err := sbx.Create(ctx, xbin.SandboxSpec{Name: "sb-7f3a", Mode: "vm",
	Net: &xbin.SandboxNet{Egress: "class:internet"}, ClientID: reqID}) // SandboxNet.LLM: the LLM connector inside it (info.Net.LLM names its address)
info, err = sbx.Start(ctx, "sb-7f3a", 30*time.Second) // Stop, Reset, Rebase alike; List, Get, Patch, Delete, Copy

sb := sbx.Sandbox("sb-7f3a")
res, err := sb.Run(ctx, xbin.RunRequest{Cmd: "go test ./...", Cwd: "/work"})
ex, err := sb.Exec(ctx, xbin.ExecRequest{Cmd: "make", Stdin: true}) // Execs, GetExec, Stdin, Signal, Resize, Kill
for c, err := range sb.Follow(ctx, ex.ID, 0) { // to the exec's end; c.Bytes() are exact
	…
}
st, err := sb.WriteFile(ctx, "/work/a.go", r, xbin.WriteOptions{Mkdirs: true}) // ReadFile, Stat, List, Mkdir, Remove, Move
tr, err := sb.GetTar(ctx, "/work", []string{"node_modules"})               // PutTar; both stream
snaps, err := sb.Snapshots(ctx)                                             // Snapshot, RestoreSnapshot, DeleteSnapshot
```

- **Errors.** Every refusal is a `*xbin.SandboxError`: `Status`, the
  contract's `Refusal`, `Message`, `State`, `ETag`, `RetryAfter`.
  `errors.Is` matches `xbin.ErrSandboxNotFound`, `ErrSandboxLost` and
  `ErrSandboxState`. `xbin.WriteSandboxError(w, err)` answers one to your
  consumer unchanged. A route this xbind doesn't serve yet answers
  `unsupported`. A name that would change the route (empty, `.`, `..`, one
  with a `/`, or a reserved name: `runtime`, `policy`, `copy`) is refused
  (`invalid`) before anything is sent, and so is an exec or snapshot id
  that fails the runtime's grammar: exec ids are `^[0-9a-f]{6}-[0-9]{1,12}$`
  (`ab12cd-7`), snapshot ids `^s-[0-9]{1,12}$` (`s-3`). If your contract
  ids are the runtime's, answer one that fails it `not-found` yourself
  (`xbin.IsExecID(eid)`, `xbin.IsSnapshotID(sid)`): it names nothing, and
  the contract says so.
- **Copies.** A snapshot, a restore and a clone (`SandboxSpec.From`) copy
  the sandbox's state off the request; the runtime waits up to
  `limits.waitMaxSec` for the copy, then answers as it stands: a
  `Snapshot` with `Pending` set, a restore's `SandboxInfo` with
  `StateDetail` `busy: …`, a clone's with `State` `creating`. Poll
  `Snapshots` or `Get` until it is done. Meanwhile the sandbox is busy:
  its calls answer `ErrSandboxState` with a `RetryAfter`.
- **CPU and memory.** `Get`'s `SandboxInfo.Usage` (`*xbin.SandboxLiveUsage`,
  D215) is a running sandbox's CPU (`CPUPct`, percent of one core over the
  last minute) and memory as xbind last read them, once a minute, with
  `Series` the last hour, oldest first; `List`'s carry the latest reading
  alone. It is nil before the first reading, once stopped, without cgroup
  delegation and from an older xbind. Pass it on as the contract's
  optional `usage` (sandbox-manager.md §The sandbox).
- **Forwarding.** The runtime's routes mirror the contract's, so most of a
  manager's routes pass its own request through to a typed route:
  `sb.Forward(w, r, xbin.ExecOutput(eid), q)`. The routes are
  `xbin.ExecRoute(eid)` (GET, DELETE), `ExecOutput`, `ExecStdin`,
  `ExecSignal`, `ExecResize`, `ExecTTY`, `ExecStdio`, `FilesRoute(xbin.FilesStat |
  FilesContent | FilesList | FilesMkdir | FilesRemove | FilesMove)` and
  `TarRoute()`; there is no free-form one. Each builder checks its id
  against the grammar and escapes it itself, so a consumer's id (one with a
  `/`, `..`, `%2F`, `?` or `#`) can only fail — Forward answers `400
  invalid` and sends nothing — and never reaches another route or
  sandbox. (A consumer's `%2F` never gets that far through xbind: its
  proxy hands your backend the path decoded, so your router sees the route
  a crafted path names and your own checks apply to that — the builders
  guard an id from a body, a query or a router that keeps encodings.)
  Forward streams both bodies and copies the status and headers
  (but not `Set-Cookie`). It sends only the query `q` you chose, never the
  consumer's raw query. It drops the inbound `Cookie`, `Authorization`,
  `Sbx-User`, `X-XBin-*` and `Sec-WebSocket-Extensions`: the call carries
  your tile's credential. Do your own checks first (the verified person,
  the consumer's sandboxes).
- **Ports** (the contract's `ports`, D135; `SandboxRuntime.Caps` carries
  `"ports"` on an xbind that has them). `xbin.PortRoute(port, path,
  rawQuery)` is the runtime's `ports/{port}/{path}`: any method, an HTTP
  proxy to a server on the sandbox's own loopback, WebSocket upgrades
  tunnelled. `path` is the consumer's path below the port, still escaped,
  and `rawQuery` its query — both go on unchanged (so pass `nil` as
  Forward's `q`; anything else is `400 invalid`), below that one port only:
  a segment that decodes to `.` or `..`, a bad escape or a raw `?` or `#`
  refuses the route. `sb.Forward(w, r, xbin.PortRoute(8000,
  r.PathValue("path"), r.URL.RawQuery), nil)` after your own checks — it
  drops the same credentials as any Forward, and xbind drops them again,
  with the server's `Set-Cookie`. Nothing listening is `502
  not-listening`; a stopped sandbox is `409 state` (the route never starts
  one).
- **Terminals.** `sb.RelayTTY(w, r, eid, xbin.TTYOptions{SessionID,
  SandboxID, ForUser})` relays a consumer's terminal WebSocket to a tty
  exec, and `sb.RelayNewTTY(w, r, xbin.TTYStart{Cwd, Cmd, …})` starts one
  (the login shell unless `Cmd`). The upgrade is tunnelled byte for byte,
  so your backend needs no WebSocket code and the consumer speaks the
  `/ws/term` wire end to end. `SessionID` and `SandboxID` put your own ids
  in the session frame; `ForUser` is the person — verified, or asserted by
  a consumer's backend (`Sbx-User`) — refused by xbind when they have no
  terminal access. A manager that drives a terminal
  itself (an SSH bridge) dials it with `sb.DialTTY(ctx, eid,
  xbin.TTYOptions{…})`, which returns an `sdk/ws` connection speaking the
  same wire.
- **Stdio sockets** (the contract's `stdio`; `SandboxRuntime.Caps` carries
  `"stdio"` on an xbind that has them). `xbin.ExecRequest{Split: true}`
  keeps a non-tty exec's stderr apart — `sb.Output(ctx, eid,
  xbin.OutputQuery{Stream: "stderr"})` reads it, `ExecInfo.ErrTotal`
  counts it — and `sb.RelayStdio(w, r, eid, since, errSince)` relays a
  consumer's stdio WebSocket to the exec's (a byte tunnel, like
  `RelayTTY`: the exec ids in its frames are the runtime's).
  `sb.DialStdio(ctx, eid, since, errSince)` is the socket itself: binary
  frames are stdout from `since` and your stdin, JSON frames decode as
  `xbin.StdioFrame` (`hello`, `gap`, `stderr`, `exit`, `pong`, `error`;
  you send `eof` and `ping`). The socket attached last holds stdin: the
  one before it is closed with `xbin.StdioReplaced` (4001). An older xbind
  ignores `Split` and `Stream`.
- **Compatibility.** Request structs omit empty fields and answers decode
  leniently, so a newer SDK works against an older xbind.
- **Never hand your token to a sandbox.** A sandbox has no xbin identity:
  `XBIN_*` variables are refused in its environment, and it has no route to
  xbind.

### A manager's terminals, for consumer tiles — `xbin.RelayManagerTTY`

A **consumer** of the sandbox-manager contract (a tile bound to managers,
[sandbox-manager.md](sandbox-manager.md) §Wiring) opens terminals in their
sandboxes from its backend — through xbind, with its instance credential,
naming the person it acts for (`Sbx-User`: asserted, not verified —
except in a person's partition of a partitioned tile, whose person a
manager with `partitions` knows, verified; below) — and either relays one
to its own page or app, or drives it itself:

```go
// your page's (or the app's) terminal WebSocket, relayed
mux.HandleFunc("GET /sandboxes/{ref}/terminal", func(w http.ResponseWriter, r *http.Request) {
	person := xbin.Caller(r).User
	sb, ok := mayUse(person, r.PathValue("ref")) // your checks, FIRST: the manager can't
	if !ok {
		http.Error(w, "not yours", http.StatusForbidden)
		return
	}
	xbin.RelayManagerTTY(w, r, sb.ManagerURL, sb.ID, xbin.ManagerTTYOptions{User: person, Cmd: "claude auth login"})
})

// or a terminal the backend drives: a *ws.Conn on /ws/term's wire
c, err := xbin.DialManagerTTY(ctx, sb.ManagerURL, sb.ID, xbin.ManagerTTYOptions{User: person, Rows: 24, Cols: 80})
```

- **The endpoint** is the manager's `url` from `XBIN_IFACE_<SLOT>` (or
  `_URL`), like `http://xbin/api/apps/coding-sandbox`.
  `ManagerTTYOptions{ExecID}` attaches to a tty exec (one you started with
  `POST …/execs {"tty": true}`, or a terminal's session id); without it
  `Cmd` (the login shell when empty), `Cwd`, `Rows` and `Cols` start one.
  `User` is the person (`""`: the consumer itself — in a person's
  partition, that person); `Client` is nil for `xbin.Client()`.
- **Typed routes only.** `xbin.ManagerTTYURL` builds the contract's route
  and nothing else: a sandbox id outside the contract's grammar, an exec id
  that isn't one path segment, an attach given `Cmd`/`Cwd`/`Rows`/`Cols`,
  or a `User` with a control character is refused (`*xbin.SandboxError`,
  `invalid`) before anything is dialled. The manager's refusals come back
  as `*xbin.SandboxError` too.
- **The relay** answers a request that isn't a WebSocket handshake `400
  invalid`, and the manager's refusal (or xbind's) as it came, both before
  anything is upgraded. Then every message passes unchanged both ways —
  keystrokes and output, resize, ping and pong, the session and exit
  frames — so `<bx-terminal src>` and the app's `terminal` work against
  your route. Nothing of the person's request reaches the manager (it
  dials anew: no header, cookie or query of theirs). When either end
  closes, the other is closed the same way — a lost manager with 1011,
  which a terminal takes as a drop and reconnects. A message over 4 MiB
  either way ends it (1009). Leaving doesn't end the command: the
  contract's terminals outlive their clients (its exit, or `DELETE
  …/execs/{id}`, ends it).
- **What happened.** `RelayManagerTTY` returns a `ManagerTTYRelay`:
  `Session` (the terminal's exec id, from the session frame; `""` when it
  never got that far) and `Exited` (the exit frame passed — the command has
  ended). `ManagerTTYOptions.OnSession`, when set, is called with the exec
  id as the session frame passes, before your client has it. A relay that
  started a terminal for a client that can't come back to it (the app's
  `terminal` closes its socket when its screen goes and knows no session
  id) can end it when the answer says it didn't exit — the agent template
  does, unless a client attached to it again meanwhile
  (`builtin-templates/agent/API.md` §Coding agents).
- **Your checks come first.** The manager treats the person as asserted:
  it keeps consumers apart (your sandboxes and those shared with you) but
  not who among your people may use one — apply its rules
  ([sandbox-manager.md](sandbox-manager.md) §Consumers, sharing and
  people: owner, members, `team`, a share's `users`) yourself, and whether
  they may have a terminal at all, before the relay. A manager on xbind's
  runtime still refuses a person with `noTerminal`. **In a person's
  partition** of a partitioned tile ([partitions.md](partitions.md)) the
  person is the partition's, and verified: a manager whose hello offers
  `partitions` applies those rules itself, and a `User` naming anyone
  else is `403 not-allowed` ([sandbox-manager.md](sandbox-manager.md)
  §Partitioned consumers) — whether they may have a terminal at all is
  still yours to check. That holds only for such a manager, and a
  partitioned tile uses no other from a person's partition
  ([sandbox-manager.md](sandbox-manager.md) §Partitioned consumers): one
  without `partitions` would take the partition's call as your tile's, its
  `User` asserted and unchecked. Check `hello.caps` first.

**A program's stdio** (where the manager's `hello.caps` has `stdio`,
[sandbox-manager.md](sandbox-manager.md) §stdio): start it as a non-tty
exec with `{"stdin": true, "split": true}` (`POST …/execs` through your
binding, `Sbx-User` your person), then drive it over one socket:

```go
c, err := xbin.DialManagerStdio(ctx, sb.ManagerURL, sb.ID, execID,
	xbin.ManagerStdioOptions{Since: readOff, ErrSince: errOff, User: person})
for {
	typ, msg, err := c.ReadMessage()
	if err != nil { break } // a close 4001 (xbin.StdioReplaced): another attach took over
	if typ == ws.BinaryMessage { stdout.Write(msg); readOff += int64(len(msg)); continue }
	var f xbin.StdioFrame
	_ = json.Unmarshal(msg, &f) // hello, gap (bytes the ring dropped), stderr (f.Data from f.Off), exit, pong, error
}
// elsewhere: c.WriteMessage(ws.BinaryMessage, line) is stdin; {"op":"eof"} closes it
```

The offsets are the exec's `…/output` offsets, so a consumer that
restarts resumes where it read to, and attaching again replaces the socket
before. `xbin.ManagerStdioURL` builds the route (typed parts only, as
`ManagerTTYURL`). Without `stdio` the exec's `…/output` and `…/stdin`
routes do the same by polling. Who may attach is as for a terminal
(above): the person rules are yours to apply before you dial, except in a
person's partition, where the manager applies them to that person — and
attaching takes the exec's stdin from whoever held it.


## Saying your data changed, and ETags (D349)

`xbin.TileChanged(ctx, keys...)` tells the people who show this tile that
its data changed (`POST /api/xbin/tile-changed`): the xbin app refreshes the
tile's cards and open views on it instead of polling. `keys` say what
changed in your own words (at most 32, each up to 128 characters); none means
anything may have. Call it after every write that changes what the tile
shows — xbind sends at most one event a second for the tile and merges the
rest. In a person's partition it reaches that person alone.

`xbin.JSONETag(w, r, v)` answers a GET with `v` as JSON under a strong ETag
of its bytes and `Cache-Control: private, no-cache`; a request whose
`If-None-Match` names it gets `304 Not Modified` and no body. xbind passes
both headers through, so a client that keeps the answer pays a round trip
but no bytes when nothing changed.

```go
mux.HandleFunc("GET /orders", func(w http.ResponseWriter, r *http.Request) {
	xbin.JSONETag(w, r, store.Orders())
})
mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
	// … save …
	_ = xbin.TileChanged(r.Context(), "orders")
})
```

[native.md §The changed signal](/docs/native.md) says what the app does with
both.
## node backend (no SDK needed)

The contract is just "HTTP on a unix socket + a couple of env vars", so a
library is optional. `bx new --runtime node` scaffolds:

```js
const http = require('http');
const srv = http.createServer((req, res) => {
  const caller = req.headers['x-xbin-from'];   // verified
  const role   = req.headers['x-xbin-role'];
  res.setHeader('content-type', 'application/json');
  res.end(JSON.stringify({ hello: caller }) + '\n');
});
srv.listen(process.env.XBIN_SOCKET);
process.on('SIGTERM', () => srv.close(() => process.exit(0)));
```

`process.env.XBIN_DEPLOYMENT` is the tile deployment's name in a non-primary
deployment (absent for the primary), and the `x-xbin-deployment` header names
a calling tile's non-primary deployment, as in Go. Likewise
`process.env.XBIN_PARTITION` and the `x-xbin-partition` /
`x-xbin-partition-id` headers on partitioned tiles
([partitions.md](/docs/partitions.md)).

Calling out through the gateway:

```js
const { request } = require('http');
const req = request({
  socketPath: process.env.XBIN_GATEWAY,
  path: '/api/apps/calendar/events',
  headers: { authorization: `Bearer ${process.env.XBIN_TOKEN}` },
}, handleResponse);
req.end();
```

**Partition mail** ([partitions.md](/docs/partitions.md) §Partition mail)
is three routes of xbind's own API, called the same way. A helper that
answers the JSON, and the two things a partitioned tile does with it —
hand an item to someone, and drain its own inbox when the doorbell
(`partitionMail`) rings:

```js
const http = require('http');

// one call of xbind's API through the gateway; it gives up after a silent minute
function xbind(method, path, body) {
  return new Promise((resolve, reject) => {
    const req = http.request({
      socketPath: process.env.XBIN_GATEWAY, method, path,
      headers: { authorization: `Bearer ${process.env.XBIN_TOKEN}`, 'content-type': 'application/json' },
    }, (res) => {
      let text = '';
      res.setEncoding('utf8');
      res.on('data', (chunk) => { text += chunk; });
      res.on('end', () => {
        if (res.statusCode !== 200) return reject(new Error(`${method} ${path}: ${res.statusCode} ${text}`));
        try { resolve(JSON.parse(text)); } catch (e) { reject(e); } // a cut-off answer: an error, never a crash
      });
    });
    req.setTimeout(60_000, () => req.destroy(new Error(`${method} ${path}: no answer`)));
    req.on('error', reject);
    req.end(body === undefined ? undefined : JSON.stringify(body));
  });
}

// the global instance hands alice an item (in an async function); a
// person's partition mails 'global' only
const { id } = await xbind('POST', '/api/xbin/partitions/mail', { to: 'user:alice', topic: 'handoff/dm', data: dm });

// POST /mailbox (x-xbin-from: xbin/mail): read page by page, handle, ack.
// it.from is xbind's ('global' | 'user:<id>'); dedupe by it.id
async function drain(handle) {
  let after = '';
  for (;;) {
    const q = after ? `?limit=100&after=${encodeURIComponent(after)}` : '?limit=100';
    const page = await xbind('GET', `/api/xbin/partitions/mail${q}`);
    for (const it of page.items) { await handle(it); after = it.id; }
    if (page.items.length) await xbind('POST', '/api/xbin/partitions/mail/ack', { ids: page.items.map((it) => it.id) });
    if (!page.more) return; // a short page isn't the end; more is
  }
}
```

A handler that throws leaves its page unacknowledged, so it comes again at
the next ring. The routes' bodies and refusals are in
[protocol/partitions.md](/docs/protocol/partitions.md) (`POST /partitions/mail`).

## python backend

`bx new --runtime python` scaffolds a `UnixStreamServer` +
`BaseHTTPRequestHandler` skeleton. On SIGTERM finish the request you are
answering, then exit: `os._exit` in the handler loses it at every save.
`shutdown` waits for `serve_forever`, so it runs in a thread of its own:

```python
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
```

Gateway calls: any HTTP client that supports unix sockets (`requests` +
`requests-unixsocket`, or raw `http.client.HTTPConnection` with a connected
`socket`), bearer token from `XBIN_TOKEN`. On partitioned tiles,
`os.environ.get("XBIN_PARTITION")` and the `X-XBin-Partition` /
`X-XBin-Partition-Id` request headers are as in node. Partition mail, with the
standard library alone:

```python
import http.client, json, os, socket, urllib.parse

class Gateway(http.client.HTTPConnection):
    """HTTP to xbind through the gateway socket."""
    def __init__(self, timeout=60):
        super().__init__("xbin", timeout=timeout)

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(self.timeout)
        self.sock.connect(os.environ["XBIN_GATEWAY"])

def xbind(method, path, body=None):
    """One call of xbind's API; its JSON answer."""
    conn = Gateway()
    try:
        conn.request(method, path, body=None if body is None else json.dumps(body),
                     headers={"Authorization": "Bearer " + os.environ["XBIN_TOKEN"],
                              "Content-Type": "application/json"})
        resp = conn.getresponse()
        text = resp.read().decode()
        if resp.status != 200:
            raise RuntimeError(f"{method} {path}: {resp.status} {text}")
        return json.loads(text)
    finally:
        conn.close()

# the global instance hands alice an item; a person's partition mails "global" only
item_id = xbind("POST", "/api/xbin/partitions/mail",
                {"to": "user:alice", "topic": "handoff/dm", "data": dm})["id"]

# POST /mailbox (X-XBin-From: xbin/mail): read page by page, handle, ack.
# it["from"] is xbind's ("global" | "user:<id>"); dedupe by it["id"]
def drain(handle):
    after = ""
    while True:
        q = {"limit": 100, **({"after": after} if after else {})}
        page = xbind("GET", "/api/xbin/partitions/mail?" + urllib.parse.urlencode(q))
        for it in page["items"]:
            handle(it)
            after = it["id"]
        if page["items"]:
            xbind("POST", "/api/xbin/partitions/mail/ack", {"ids": [it["id"] for it in page["items"]]})
        if not page["more"]:  # a short page isn't the end; more is
            return
```

A shell-script endpoint (what the removed `cgi` runtime was for) is a few
lines of any of these backends running the script per request — see
[changes/2026-09-27-cgi-removed.md](/docs/changes/2026-09-27-cgi-removed.md).

## In-frame JS API (`window.xbin`)

Injected into every component document via `xbin-client.js` (unless the
manifest sets `inject: false`). No imports needed.

```js
xbin.self                       // "apps/thing" — this component's path
xbin.deployment                 // "dev" — only in a document of a tile deployment
                                // other than the tile's primary
                                // (/c/<tile>+<name>/); absent means the primary.
                                // xbin.self stays the tile path, and
                                // xbin.fetch(`/api/${xbin.self}/…`) reaches this
                                // document's own deployment
xbin.partition                  // "user:alice" | "global" — only in a partitioned
                                // tile's document (partitions.md, in development):
                                // the partition the viewer reaches

// a bound http interface (docs/overview/11-interfaces.md): { url, service } or null. Call a
// typed, swappable dependency instead of hard-coding a path — the owner binds
// which provider satisfies it (bx bind / admin Interfaces tab), and the binding
// is also the call grant.
const llm = xbin.iface('llm');  // { url: '/api/apps/llm-gw', service: 'openai' }
if (llm) await xbin.fetch(`${llm.url}/v1/chat/completions`, { method: 'POST', … });

// fetch with identity attribution. REQUIRED for calling other elements'
// APIs from the browser: it attaches the frame token so the callee sees your
// tile as the caller. A plain fetch to a sibling is unattributed — 403 for a
// non-admin user; an admin's own cookie would call as admin and mask a missing
// grant, so always use xbin.fetch (auth.md). Streaming (SSE) works.
const r = await xbin.fetch(`/api/${xbin.self}/events`);
const r2 = await xbin.fetch('/api/apps/calendar/events'); // needs a grant
// from a user partition's document: the tile's global instance, as the viewer
// (partitions.md). The option is stripped, and changes nothing in any other
// document; it takes 'global' (falsy = own partition) on this tile's own
// /api/<self>/… only — anything else rejects with a TypeError, everywhere
const r3 = await xbin.fetch(`/api/${xbin.self}/shared/42`, { partition: 'global' });

// attributed WebSocket to an element API (browsers can't set WS headers,
// so the frame token rides a query param xbind consumes — the callee
// never sees it). In the xbin app it connects to the injected
// xbin-ws-origin (docs/elements.md §Views) — same code:
const sock = xbin.ws('/api/apps/other/stream');

// attributed URL string — same query-param trick for TAG-driven requests
// (<a href>, media src) that can't set headers. Build at click time: the
// embedded token is short-lived. The classic use is a backend-streamed
// download (endpoint answers Content-Disposition: attachment):
a.href = xbin.url(`/api/${xbin.self}/export.csv`);

// client-side file download (sandboxed tiles may download — allow-downloads,
// ND10). data: Blob | ArrayBuffer | TypedArray | string. Call from a user
// gesture; browsers throttle unprompted downloads.
xbin.download('report.csv', csvText, 'text/csv');

// links in NEW TABS (<a target="_blank">, window.open) need the tile to
// hold the cap:open-links grant (ND11: uses [{target:"cap:open-links",
// role:"writer"}], admin-approved) — otherwise the sandbox drops them.
// Use rel="noopener"; in a credentialless frame window.open() returns null.

// bus (needs a reader grant on the resource)
const off = xbin.bus.on('res:apps/thing/bus/events/', (topic, data) => {…});
await xbin.bus.publish('res:apps/thing/bus', 'events/created', ev); // writer

// raw event stream: reload / build-start / build-error / build-ok / bus / grants /
// deployments (docs/protocol.md §/ws/events). reload and build-* speak only of a
// tile's primary; a document of another deployment gets its reloads and builds as
// {type: "deployments", data: {op: "reload"|"build", deployment}}
const off2 = xbin.events.on((e) => {…});

// ---- dialogs & pop-out windows (a tile is an iframe → the SHELL spawns these
// over the whole workspace; see docs/elements.md §Dialogs & windows) ----

// A trusted modal rendered by the shell from plain data (no markup — safe).
// Resolves { button, values }: button = the clicked button's value (null if
// dismissed via Esc / backdrop / Cancel), values = the field inputs.
const res = await xbin.dialog({
  title: 'Delete account?',
  message: 'This removes apps/imap#aurora and its stored mail.',
  fields: [{ name: 'confirm', label: 'Type the name to confirm', placeholder: 'aurora' }],
  buttons: [{ label: 'Cancel', value: null }, { label: 'Delete', value: 'del', danger: true }],
});
if (res.button === 'del' && res.values.confirm === 'aurora') { … }
// spec.error (plain text) renders as an alert box — re-open with it set to
// say why the last submit failed: xbin.dialog({ ...spec, error: 'Name taken' })
// A button with `armed: '<key>'` answers only to the person's own click, a
// moment after the dialog appears — never Enter, never a scripted click (for
// a choice that widens what something may do).

// A floating window running YOUR OWN UI: it frames a sub-path of this component
// (a normal tile document), so it has its own xbin client and talks to your
// backend with the usual xbin.fetch. Escapes the tile's clipping.
const win = xbin.window({ path: 'compose', title: 'New message', width: 620, height: 440 });
win.closed.then(() => refresh());   // resolves when the window is closed
// win.close() to close it yourself. spec.src frames a full component path
// instead of a sub-path (subject to the same tile-access RBAC as <bx-frame>);
// spec.hash opens the page at that fragment (D355).
// xbin.window({ src: xbin.self, hash: 'debug&trace=12' })   // your own page, at #debug&trace=12
```

`xbin.dialog` falls back to an in-frame modal when the tile isn't embedded in
the shell; `xbin.window` needs the shell (no-op otherwise).

In the xbin app's native runtime document (a tile's `native.js`) `xbin` also
has `native` — `caps`, `supports()`, `meta()`, `copy()`, `share()`, `open()`,
`state`, `saveState()`: see [native.md](/docs/native.md). Web pages don't
get it.

Height reporting to the embedding `<bx-frame>` and frame-token refresh are
automatic.

## Core elements (import in main-document pages like `root/index.html`)

```html
<script type="module">
  import '/vendor/bx-frame.js';     // <bx-frame src="…">
  import '/vendor/bx-terminal.js';  // <bx-terminal src="…"> (a terminal-wire endpoint; bx-frame uses its cwd="…" mode)
  import '/vendor/bx-grants.js';    // <bx-grants> owner approval panel
  import '/vendor/bx-dialog.js';    // <bx-dialog> modal (xbin.dialog fallback)
  import { xbinApi, jbody } from '/vendor/bx-kit.js'; // the helper kit
</script>
```

Every module a tile may import — and the shell-only ones — is listed in
[frontend-kit.md](/docs/frontend-kit.md); always import by absolute
`/vendor/…` URL.

`lit` is importable everywhere via the injected import map
(`import { LitElement, html, css } from 'lit'`) — vendored, no CDN, works
offline.
