# Changelog

Builder-visible changes to xbind, `bx`, the SDK, core elements, and builtin
tiles — newest first. Entries marked **BREAKING** link a migration note under
`/docs/changes/` with exactly what to change; **read those after every xbind
upgrade** (`curl -s -H "Authorization: Bearer $XBIN_TOKEN"
"$XBIN_URL/docs/changelog.md?raw=1"` from any terminal).

Maintainers: every builder-visible change lands an entry here in the same
commit; breaking ones add `changes/YYYY-MM-DD-<slug>.md` (rules: repo
`AGENTS.md`).

## 2026-12-14

- iOS app: **`clear` in a terminal leaves its prompt in view** (D331). In
  a terminal with output above the screen, `clear` (or anything that
  erases the scrollback, `ESC [ 3 J`) left the app's terminal scrolled
  below the new screen: a blank terminal, or the last lines of what came
  next at its top, until output filled the screen. The terminal now
  follows the erase as it follows a scroll — in the shell's terminals and
  in a native tile's `terminal` element.
- agent template: **a new assistant no longer says HALTED when nobody
  halted it** (D330). In a person's own space of a partitioned agent the
  halt switch reads as on until that space has read the shared settings —
  a few seconds on a first start — and the page, which asked once as it
  loaded, kept a red HALTED beside Home for good, on an assistant that
  then answered. `GET /halt` says `pending: true` for that; the page
  doesn't show it as halted and asks again until the settings are read,
  and while the switch does read HALTED, a run that moves makes it ask
  again (a message of yours takes a halt off at the backend).
- workspace agent: **when it summarises a conversation that has rested is
  a choice in Preferences** (D327). *Summarise a conversation after it has
  rested* — 1 hour, 6 hours (the default), 1 day, 1 week or Never — in the
  dock's Preferences and the app's, with what it does said under it. It is
  kept by xbind with the person's agent preferences, `idleCompact` of
  `GET`/`PUT /api/xbin/agent/prefs` (those choices as `"1h"`, `"6h"`,
  `"1d"`, `"7d"`, `"off"`, or any duration from a minute to a year, such
  as `"90m"`, which Preferences show as it is; anything else is 400 naming
  the choices; absent: six hours, as before), and only the person sets it.
  `GET /api/xbin/delegate/state` carries it as `idleCompact`, where their
  agent reads it: a change holds from the next conversation it judges,
  with nothing restarted. The agent's own `PUT /ws/prefs {idleCompact}`
  (v0.3.95) still holds where the preference was never set; once it is,
  that field follows it (`idleCompactFrom: "xbin"`) and a `PUT` of another
  value is 409. The agent's `GET /ws/state` says what it follows,
  `idleCompact: {after, afterMs, from}`. The agent template's ⚙ Config
  field is now labelled *Summarise after it has rested* (the same
  `idleCompactAfter`, off unless set).
- welcome tile: **one thing at a time, and the showcase at your pace**
  (D328). A first visit shows the showcase alone, centred, stopped under
  one button, **Start the N-second showcase** — N is the length of its
  motion, read from its scenes (150 s on a desk, 152 s in the phone's
  drawing). Each step plays once and stops on its last frame; **Next**,
  under the stage in the same place every time, waits for you (its edge
  breathes slowly while it waits; not under reduced motion), → and Space
  go on too, the step numbers and ← play a step again. After the last step
  **See the working parts** puts the notes in the showcase's place, and
  that is what the tile opens on from then on, with **Watch the showcase
  again** in its bar; **Skip to the working parts** does the same at any
  step. It is remembered per person in the tile's own preferences
  (`/api/xbin/prefs/tour`), on every device; a link to a note (`#rbac`)
  opens the notes whatever it says. The showcase no longer plays by itself
  and has no Pause (a step is at most about 20 s, and each waits for you).
  The pointer's "Click" and "Tap" labels now keep clear of the text being
  typed, its caret, the control pressed and, where there is room, what the
  click opens. In the working parts, **the mental model** is a note in
  "start here" beside the workspace agent, drawn as one diagram with a line
  of words per part, instead of a section under every note (`#model-h`
  lands on it); an opened note has a real way back, **Back to the working
  parts**, at the top left (and Escape). A new workspace has all of it; an
  existing one keeps its own welcome tile until `bx builtin update
  scaffold:apps/welcome`.
- iOS app: **an end of your sessions is approved in the app, and a failed
  plan's card has Dismiss** (D325). A request of your workspace agent to end
  terminals or coding-agent sessions you opened (D321) was one to "decide on
  the web"; now its sheet draws each session as xbind lists it — what it
  is, its name, the tile, when it started and was last active, whether it
  works or waits for you — every one ticked, and **End 2 sessions** follows
  your ticks, never with none; it sends exactly the ones still ticked
  (`end`, `knows: ["end"]`). Its row in Needs you denies it and opens the
  sheet; its notification says how many and offers no Allow. A decided
  plan's card in the conversation lists each line's outcome, and where one
  failed, went stale or was skipped, the failure mark's paragraph and
  **Dismiss** — kept by your agent, so the card is quiet on every device
  (D318). An end's card says what came of it ("1 ended, 1 not") and a tile
  agent your agent ended says "ended by your agent". An older app shows an
  end as one to decide on the web, as before.
- native: **the workspace agent's native view is level with its page**
  (D324; the iOS app). The turns a compaction summarised stay in the
  conversation, quieter, with the line's second sentence and **Show the
  summary**; the live marks (D313) on what works and what waits, the app's
  own cards included; the bar's control for the session's tile agents with
  its sheet and **Show in conversation**; xbin's slash commands in the
  composer (`/compact`, `/clear`, `/stop`, `/model`, `/help`); the "opened"
  signal, so an idle session is summarised before you type; and, while the
  agent starts, its own screen with a message box — never the template's
  view because the backend is slow. Vocabulary: `muted` on `message`,
  `thinking`, `toolcard` and `card`, `live` (`work`, `agent`, `needs`) on
  `card` and `toolcard`, each a rev 2 ([native.md](/docs/native.md) §The
  workspace agent's nodes). Additive: a tile sends either only when it is
  set, and an app before them gets the tile's web page as with any newer
  prop — the workspace agent's view asks `supports()` first and draws as
  before there. A tile agent the workspace agent ended now says so on its
  card in the app too. The app's own cards are quiet there as well: `muted`
  on `request` (rev 3) and `session` (rev 2) draws a decided request or a
  tile agent's card of a summarised turn like the rows around it (one that
  still waits stays in full); the workspace agent's view sets it where the
  app supports it.

- agent sessions, plans, the workspace agent: **what a real model showed
  of v0.3.95's mechanics, fixed** (D329).
  - A coding agent that ends before it answers says why to whoever
    opened it: the quote of what it wrote keeps its first line (where a
    CLI names the error and the file — OpenCode's broken-config line fell
    off a 400-byte tail) and then its last lines, within 600 bytes; the
    session's last status carries it as `why` (`docs/protocol/agents.md`),
    and a tile's Agent tab draws it in the ended state, whole and
    selectable — it said "the agent process ended" and nothing more. The
    tab's status line has no middots now (separate elements).
  - A workspace agent's failed start is said once ("approved by your
    person, but the tile agent didn't start: <why>.") — the update
    doubled xbind's words — and the agent is told to read what the coding
    agent wrote, tell its person exactly that without guessing whose fault
    it is, and that it can be tried again from the card once fixed.
  - A plan's start lines are judged against the session limit before the
    plan is proposed, as a single start's are, each with the starts
    before it: the dry run says `refusalCode: "limit"`, a proposal is
    refused 409 `{refusal: "limit", lines}` and nothing is put in front of
    the person; a start line that still meets the limit at Apply carries
    `cause: "limit"` (`docs/protocol/delegation.md`) and the agent is told
    the way forward.
  - The limit's way forward for the person's own sessions: one
    `session_end` naming the ones it would end — they untick the ones they
    keep — and no question first; the person's own sessions are theirs to
    keep unless they asked or a start needs the slot; a terminal is
    described only by its name, tile and last I/O; the summarizer keeps
    what the person decided on each request and doesn't call something
    open only because its answer is in the turns kept verbatim.
  - The workspace agent's page: a request that waits, filed in a turn a
    compaction summarised, keeps the bottom as the page opens (a step of
    that turn — the hidden "asked: …" line — took its card up among the
    dimmed turns, out of view).
  - A model's window not read yet is never taken for one its provider
    doesn't say. A conversation on a 1 M-token model was compacted at a
    32 000-token budget while the agent's backend didn't have the window
    for a moment: a model list a page was still reading when it closed
    was cached a minute as the provider's failure (and the LLM connector
    kept its upstream's list, cut off the same way, ten seconds, listing
    the models by name alone). Now neither is kept, a list that fails is
    asked again at once, a window once read stays known to the backend,
    and while a window still isn't known there is no budget and nothing is
    folded for size; the compaction step's `budgetFrom` says so, and the
    workspace agent's scope panel says "this model's window isn't known
    yet" (`budget.known: false` of `GET /ws/sessions/{id}/connection`)
    rather than "its provider doesn't say". Ordinary instances of the
    agent template alike (`tokenBudget` 0, as by default).
  - A summary is told where the requests it folds stand now, and xbin
    writes that under it: the summarizer sees only the oldest turns, so a
    real model still called a question "in progress" whose answer was the
    first message kept verbatim after the summary, whatever its
    instruction said. It is now shown, from the backend's own records, a
    line per request whose turns it folds — the reply that ended the
    agent's turn on it, or the question it asked back (and that the
    message stays after the summary), or that the next request came first,
    or no reply yet — and, in workspace
    mode, each request to the person with what came of it; the same lines
    follow the summary as stored (`runs.summary`, `summaries`), under
    "Where things stood at this summary, from xbin's records (they outrank
    the summary above where they differ):". The summarizer's first
    sentence is unchanged.
- workspace agent: **an approved tile-agent start that fails is told as
  one you can try again, and the session limit's way forward reaches
  it.** The agent's client of xbind kept only the words of xbind's
  refusal, not its `retry` and `cause`, so an approved start that didn't
  open (its coding agent exited before it answered, or a limit on open
  sessions, D320) was told to the model as one that can't be tried again,
  and the limit's "end your own finished tile agents first" (D321) never
  reached it. It reads the whole refusal now, as the SDK does. Found by
  running the agent against a real model.
- agent template: **what you type while a message is on its way stays in
  the box.** The page emptied the message box when the backend had taken
  a message — a moment after Send — of whatever it held by then, so a next
  message or a command typed in that moment was gone (on a slow link: a
  sentence). Only what was sent leaves the box now; text typed on behind
  it stays, and a box that was changed meanwhile is left as it is. The
  workspace agent's page and a tile's Agent tab already kept it. An
  instance gets the fix by merging the template (`model/sent.js`,
  `agent.js`, `harness-controls.js`).
- iOS app: **the Agent tab has xbin's own slash commands** (D326), as the
  web's has since D316: typing `/` lists `/compact`, `/clear` (`/new`),
  `/stop`, `/model`, `/mode`, `/effort` and `/help` with the coding agent's
  own (xbin's with an "xbin" tag, one that can't run now with why); the
  agent's `/compact` and `/clear` win and go to it as text; `/clear` starts
  a new session of the same agent in this one's place and ends this one
  (refused while a turn runs) — its "Starting a new … session" line goes
  when that new session ends before it answered (its coding agent died
  starting: the ended line with xbind's why is the news), while a start
  xbind refused stays said, in the warning tone, over the old session's
  ended line; `/model`, `/mode` and `/effort` open a
  picker or pick the choice you name; `/help` is a sheet. Only an exact
  command runs — `/etc/hosts is broken`, a second line, `//…` or a leading
  space are messages. Stop now takes the messages held for the turn's end
  back into the box first, as the web's does. A session refused at a limit
  on open sessions (D320) says which limit in the terminal ("Not started:
  …", from `GET /api/xbin/limits/sessions/mine?tile=`, where it said
  "Refused (400)") and in the Agent tab; a failed start's words (D315) are
  shown whole and selectable, once — also with nobody sending a message:
  the ended line says xbind's sentence from the session's last status
  (`why`, D329) where it said only "initialize: io: read/write on closed
  pipe"; a session that ended under the screen
  (a 404) leaves it in its ended state. The fake ACP agent
  (`sdk/acp/acptest`) fails its next start once when
  `$HOME/.fakeacp/start-dies` exists (a test's failed start).

## 2026-12-13

- terminals, agent sessions, tile sandboxes: **BREAKING, a security fix: a
  terminal can no longer change its mounts** (D307). An admin's tile
  terminal — which is what a coding agent runs in on a single-owner
  workspace — could get out of its tile's scope: `mount_setattr` made the
  read-only workspace writable (another tile's source, `xbin.json`, and
  through a detached clone of the mount the files under the `.xbin/` and
  `data/` masks), and on a kernel without Landlock a plain bind or overlay
  mount showed what the masks cover, the owner token included. A
  non-admin's terminal, a tile sandbox and a backend were not affected.
  Now, in every tile terminal, agent session and tile sandbox:
  - **the mount table is frozen**: `mount`, `umount`, `pivot_root`,
    `mount_setattr`, `open_tree`, `open_tree_attr`, `move_mount` and
    `open_by_handle_at` answer `EPERM`, the new mount API (`fsopen`,
    `fsconfig`, `fsmount`, `fspick`) answers `ENOSYS`, and `/dev/fuse` is
    gone. Only a propagation change (`unshare -m`) is left of the family.
    Nothing in a terminal mounts a tmpfs, a bind, an overlay or a FUSE
    filesystem any more; `/tmp` and `/dev/shm` are its scratch space, and
    containers belong in a container-host tile's backend or a VM terminal;
  - **an admin's session gives up `CAP_SYS_PTRACE`**, so it cannot reach
    the root filesystem's helper process, which holds open host
    directories. `gdb` and `strace` on a program started under them work;
    attaching to another process may be refused;
  - **io_uring, and sockets other than unix, inet, inet6 and netlink
    (netlink without netfilter and xfrm), are refused.** The operator can
    give this part back with `XBIN_TERMINAL_SURFACE=wide`;
  - **a system call newer than this xbind has looked at answers `ENOSYS`**;
  - **the read guard is never silently missing**: on a kernel with
    Landlock a session that cannot install it does not start. On a kernel
    without Landlock xbind warns at boot, and `XBIN_REQUIRE_READ_GUARD=on`
    refuses such sessions.

  What to change if something in a terminal mounted, used io_uring or a
  packet socket, or attached a debugger:
  [changes/2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md).
  Reference: [isolation.md](/docs/isolation.md) §Terminal isolation.
  Backends: their block-list gained `mount_setattr`, `open_tree_attr` and
  `open_by_handle_at`, which they could not use; every filter now answers
  a call made through amd64's x32 numbering with `ENOSYS`.
- **Security: an SSO admin could make xbind fetch from inside its network
  and read the answer back** (D309) (every release since the SSO connection
  test, D53). The console's *Test connection* (`POST
  /auth-settings/sso/test`) fetched the issuer's discovery document and
  its `jwks_uri` with Go's default client, from any address, through any
  redirect, and reported a failed answer's body — so
  whoever may edit SSO settings (`xbin:users`) could point it at the
  cloud's metadata service or a service on xbind's own network and read
  what it said; a sign-in's log lines and a user's group-sync error quoted
  the provider's answers the same way. Every request xbind makes for SSO —
  discovery, the JWKS, the token exchange, UserInfo, GitHub's and Google's
  group APIs, and the connection test's — now goes through one client:
  - **A provider on loopback or a private network is reached as before.**
    Refused: link-local addresses (`169.254.0.0/16`, `fe80::/10`, where the
    clouds' metadata service sits), the clouds' metadata addresses off
    link-local (`fd00:ec2::254` and others), unspecified, multicast and
    broadcast — judged on the address actually connected to, for the issuer
    and for every URL its discovery document names.
  - **Redirects:** at most 3, on the request's own scheme and host.
    **Bounds:** http and https only, 20 s and 1 MiB an answer; a discovery
    document without an http(s) `authorization_endpoint`, `token_endpoint`
    and `jwks_uri` is refused by the test as by a sign-in.
  - **Failures in xbind's words:** a status (`answered 404 Not Found`; from
    a token endpoint, with its standard error code: `answered 401
    Unauthorized (invalid_client)`), a refusal, or a fixed sentence (`the
    answer isn't JSON`) — never the answer's body, in the test's report,
    the server's log or a group-sync error. Google's own explanation of a
    Cloud Identity failure is no longer shown; its status and the hint to
    enable the API stay.
  `HTTPS_PROXY` is honoured as before. A provider that worked only through
  a redirect to another host, or that answered a status other than 200
  with what sign-in needed, now fails, and the connection test or the
  server's log says why.
  [auth.md](/docs/auth.md) §Where SSO requests go,
  [protocol/users.md](/docs/protocol/users.md).
- agent sessions: **a session a terminal's own token opens (`bx agent
  run` in a shell, `POST /api/xbin/term/sessions` with its `XBIN_TOKEN`)
  never has more than that terminal.** (D311) Until now it got its *person's*
  pickers: with no `net` named, the person's default scope — the org
  network, internet — even from a terminal they had narrowed to one
  network set or to offline, and any `net` or `gpu` their account allowed.
  Code in a narrowed terminal could so start a wider sibling on the same
  tile and drive it. Now: no `net` named takes the terminal's scope; a
  scope the terminal doesn't reach runs on the terminal's own instead
  (offline, one of the tile owner's sets under the owner's network, and
  anything under host networking count as within); a GPU the terminal
  hasn't is dropped. The session's row says what it got. A terminal on
  its tile's default scope — the usual case — sees no change. Who may
  open sessions is unchanged; the person's own sessions (web, app) are
  unchanged. (The home was already capped so, D255.) Restarting such a
  session with the terminal's token applies the same rule.
- agent sessions: **a limit on how fast one terminal's token opens
  sessions** (D311): 32 a minute (restarts with the token count), and at most 31
  of the agent sessions it opened open at a time — every session a person
  may have besides the terminal itself, so nothing that worked is refused
  sooner; what is new is that sessions can't be opened and ended in a loop.
  One more is `429` with the API's
  error shape saying which limit — with `Retry-After` for the per-minute
  one; `bx agent run` prints it. `bx agent ls` / `bx agent stop <id>`
  free a slot. Sessions started from xbin on the web or the app have
  neither limit (a person's 32 sessions still apply, as before).
  ([protocol/agents.md](/docs/protocol/agents.md) `POST /term/sessions`)
- agent sessions: **OpenCode and Claude Code in a tile's sandbox no
  longer stop to ask before they read anything outside the tile.** (D312)
  OpenCode asked you to approve each directory it read or listed outside
  its tile — the workspace root (for its `AGENTS.md`), the SDK, `/tmp`,
  the Go toolchain's sources — and Claude Code asked before each such
  read too. Everything outside the tile is the sandbox's own (the
  workspace read-only but for the tile and your `$HOME`, secrets masked;
  the SDK bound read-only; `/tmp` and the root layer the session's own),
  so xbind now tells the coding agent, in its own setting, as a session
  starts: OpenCode gets `OPENCODE_PERMISSION` allowing its
  `external_directory` permission everywhere (beside the LLM connector's
  `OPENCODE_CONFIG_CONTENT`) — which covers writes too, so `build`
  writes outside the tile unasked where the sandbox lets it; Claude Code
  gets the read rule `Read(//**)` (its Read tool and a read-only
  command's paths) and the workspace, SDK, `/tmp` and `$HOME` as working
  directories (ACP `additionalDirectories`); Codex your `$HOME` as a
  writable root; Gemini CLI the SDK and `/tmp` as include directories.
  No mode becomes a bypass: a mode that asks before edits and commands
  still does (Claude Code asks for a write as its mode says), OpenCode
  still asks before it reads a `.env` file and its `plan` still edits
  nothing, and your own Claude Code deny and ask rules still win. Only in
  a sandbox: with isolation off nothing changes. A tile's
  `opencode.json` still loads, but its top-level `permission` no longer
  keeps a directory asking (a narrower rule after its `"*"` key, or an
  `agent.<name>.permission`, still applies). Details per coding agent:
  [agent sessions](/docs/overview/09-terminals.md). Go SDK, `sdk/acp`:
  `Provider.Reach` and `p.ReachSetup(acp.SandboxDirs{…, Confined})`
  render it (`Env`, `Args`, `Dirs`, `SessionMeta`); `Config.Dirs` go as
  `additionalDirectories` on `session/new` and `session/load` to an
  agent that advertises them.
  - **Codex starts in its full access in xbind's sandbox.** Codex's own
    sandbox can't start inside xbind's, so in `read-only` every command
    and edit asked you and in `agent` each went to its guardian model.
    With isolation on, `agent-full-access` — which lifts only Codex's own
    sandbox and asks — is where a Codex session starts when nobody picks
    a mode, a tile agent's default, and an ordinary mode (no longer kept
    as a bypass). Without isolation nothing changes. **And no mode of
    Codex counts as asking any more:** codex-acp 1.13's `read-only`
    ("Ask for approval") edits and runs in its directory unasked wherever
    its own sandbox works, so xbin no longer says it "asks before
    acting", and **your workspace agent no longer starts Codex unasked**
    under "Start without asking" — such a start comes to you on the
    sheet. Go SDK, `sdk/acp`: Codex's `ApproveMode`, `PlanMode` and
    `AskingMode()` are `""`; `p.Confined()` (`Provider.InSandbox`) is a
    provider's mode table in a confined sandbox.
  - **The agent template's coding agents run hands-off and know their
    sandbox.** A coding agent an agent or an automation starts, with no
    mode named, now takes your Auto setting's mode instead of the
    ask-first one, so a run no one watches doesn't stop for a click;
    `approve` stays yours to choose (Codex, which has no ask-first mode,
    then starts in `read-only`). In a sandbox the manager isolates, the
    coding agent is told `/tmp` and the sandbox's home are the
    sandbox's; where the manager says the sandbox is **confined** —
    the sandbox-manager contract's new optional `confined`, which the
    builtin coding-sandbox sets for a box on xbind's runtime with no
    writable mount — OpenCode asks about no directory, Claude Code reads
    anywhere, and Codex runs in its full access. A manager that doesn't
    say gets none of that. Update xbind before you merge this template
    into an instance: it builds against the SDK of the xbind that ships
    it (docs/compat.md).
- terminals, agent sessions: **the workspace's `go.work` stays readable in
  a terminal opened before it changed.** (D308) xbind regenerates it when a Go
  tile is added or a module's `go` line moves, and it used to do so by
  renaming a new file over the old one. A terminal's read guard allows
  reading each workspace-root file it found when the session started —
  that file, not its name — so the new one read as *permission denied*:
  every `go` command in that terminal failed (`go: open …/go.work:
  permission denied`) until it was reopened, and a coding agent fell back
  to a `GOWORK` of its own. xbind now rewrites `go.work` in place (a
  restricted terminal's filtered copy too), and only when its content
  changed. The workspace `xbin.json` likewise stays readable when xbind
  changes it (a grant, a network binding, a tile's lifecycle state): it
  is rewritten in place, and only when its content changed, through a
  journal under `.xbin/` — the whole new manifest is written there
  first, and a write a crash interrupts is finished from it at the next
  start, before anything reads the manifest, so a crash leaves the old
  manifest or the new one, never a torn one. Neither file is ever
  truncated first: a `cat` in a terminal finds the old content or the
  new, perhaps followed by blank lines. Still unreadable until the
  terminal is reopened: a root file a person replaces by renaming a new
  one over it (an editor that saves so, on the host), and a tile made
  directly at the workspace root rather than in an existing directory
  such as `apps/` ([isolation.md](/docs/isolation.md) §Terminal
  isolation, read guard).
- tile files: **`/c/xbin.json` no longer serves the workspace manifest**
  (security, D308). The root's `xbin.json` is no tile's file, but the
  `/c/` plane served it — to an admin, and under the default
  `--tile-assets=legacy` to a request without a credential that carried
  a sandboxed frame's Fetch-Metadata headers from an address someone had
  recently signed in from: the whole grant and binding topology,
  hostnames included, which a member's terminal shows only redacted. It
  is now refused like the reserved trees (`400 bad path`; through a link
  in a tile, `404`), in every asset mode. Admins read it on the host or
  in a terminal, and through the grants, bindings and lifecycle APIs. The
  root's `go.work` and `go.work.sum`, which name every Go tile, are
  refused the same way.
- runtime: **the admin console says when the host should reboot into a
  kernel it installed.** (D310) Sandboxes rest on kernel interfaces (user
  namespaces, FUSE, OverlayFS, io_uring) where many kernel CVEs land, and a
  fix does nothing until the host boots into it. Beside the terminal guards,
  runtime → resources and runtime → sandboxes now show the running kernel,
  the distribution and a reboot cell (*pending*, *none pending*, *unknown*),
  and under the card a warning for each thing that says a reboot is due: a
  newer kernel of the running one's kind installed (*kernel
  6.8.0-90-generic is installed, 6.8.0-45-generic is running*),
  `/run/reboot-required` (Debian, Ubuntu; with the packages it names), the
  running kernel's modules gone after an in-place upgrade (Arch), NixOS's
  current system on another kernel than it booted. xbind reads those files
  only: it never runs the package manager, so updates available but not yet
  installed don't show, and *none pending* is not "patched". In a container
  it says *unknown*. `GET /api/xbin/runtime` carries it as
  `host.hostKernel`, `GET /api/xbin/sandboxes` as
  `health.isolation.hostKernel` ([protocol](/docs/protocol/runtime.md));
  the existing keys are unchanged. `bx doctor` prints it in one line, a
  pending reboot as a warning that doesn't count as a problem
  ([isolation.md](/docs/isolation.md), "Host kernel").
- workspace brief (`AGENTS.md` of a new workspace; `bx builtin update`
  offers it to an existing one): **says the docs pages are fetched, not
  files.** It named pages as `docs/auth.md` and `/docs/changelog.md` beside
  one `curl` example, and a coding agent that looked for a `docs/`
  directory and found none went and downloaded xbin's source to read them.
- theme, frontend kit: **live marks** (D313) — one way, everywhere, to
  say "something related to this is running in the background" and "this
  waits for you". `theme.css` has two classes a tile can put on a card, a
  row or a chip, beside the words that name the state: `bx-working` (a 2px
  line that keeps moving along the element's top edge; `agent` beside it
  puts the line in the agent field: a coding agent is at work) and
  `bx-needs-you` (a warning rule on the left edge over the warning's
  tint). `/vendor/bx-live.js` exports the same rules as `liveCssText` for
  a shadow root. The moving line is the design rules' one sanctioned loop
  ([design.md](/docs/design.md) rule 10 and §Components, "Live marks");
  it is still under reduced motion. Nothing changes for a tile that uses
  neither class.
- llm connector: **a gateway that answers an unknown route with the list
  of its routes is found to be chat-only** (D314). With `responsesVia:
  "auto"` a Responses call is translated to a chat completion when the
  upstream says it has no such route — a `404`, `405` or `501` that
  doesn't speak of a model. A relay answering `/responses` with "this
  relay serves /v1/chat/completions, /v1/completions and /v1/models"
  named `/v1/models`, which read as a refusal of the model: its `404` went
  to the caller as it was, and Codex (which speaks Responses alone) failed
  on its first call with "unexpected status 404 Not Found". A path or a
  URL in the upstream's words is no longer taken for a word about a model.
  Nothing to set; an upstream with `responsesVia: "chat"` or `"upstream"`
  is served as before ([llm.md](/docs/llm.md) §Found by itself).
- chat kit, workspace agent, tile strip: **the live marks at work**
  (D313). The chat kit's stylesheet (`chatCssText`) ends with
  `liveCssText`, so a shadow root that holds the kit draws the marks; a
  `host` block may say its live state, `live: 'work' | 'agent' | 'needs'`,
  and the kit's frame then carries `bx-working`, `bx-working agent` or
  `bx-needs-you` and `data-live` ([frontend-kit.md](/docs/frontend-kit.md),
  "A card of the host's own"; an older xbind draws the card without the
  mark); a subagent's card has the agent field's live line while it works.
  The workspace agent's page puts them on its cards — a tile agent at work,
  and everything that waits for you, in one look — and its strip gains a
  control, there however far the conversation scrolls, for this session's
  tile agents that wait for you or work ("1 needs you", "2 working"), with
  their list, **Open** and **Show in conversation**
  ([workspace-agent.md](/docs/workspace-agent.md) §The agent's page). A
  tile's agent strip and the dock's **Waiting for you** wear the same
  marks.
- workspace agent's page: **a decided card stays in its turn after a
  reload**, and **Dismiss** quiets a plan's failure mark. The page opens on
  the newest 50 messages; a request, plan, brief or tile agent whose turn
  was further up had no line to sit after and was drawn at the bottom —
  plans applied in full or in part, and finished tile agents, reappeared
  under the agent's latest answer. Such a card is now drawn only once the
  earlier messages are loaded, at its turn's end (or above the first
  message, when a compaction took its turn); only what still waits for
  the person — a request or plan to review, a start to try again, a brief
  to start, a tile agent waiting for them — stays at the bottom. A plan's
  card that kept a failure mark (a line not applied) has **Dismiss** beside
  Open: one click turns it into its quiet record — the head, the agent's
  words, every line's outcome and Open stay, with a quiet *Dismissed* and
  the time — across reloads and devices; the model is told nothing and
  xbind's record is unchanged. The agent template's backend gains `POST
  /ws/sessions/{id}/requests/{rid}/dismiss` (owner only, idempotent, `409`
  for a request that still waits) and `dismissedMs` on `GET
  /ws/sessions/{id}/cards` requests (its API.md §Workspace mode;
  [workspace-agent.md](/docs/workspace-agent.md) §The agent's page). A
  workspace made by an earlier release gains the column when it opens.
- workspace agent, agent template: **the workspace agent's page while it
  starts**. On its first open (a person's backend is built or started, and
  xbind holds the page's `GET /ws/state` meanwhile) the page showed the
  agent template's normal page for seconds — a message box whose text was
  then thrown away — and, when the start failed four times in a row,
  loaded the normal page for good. Now, on a system component's path
  (`xbin/<name>`), `index.html` never shows its normal shell (it keys on
  the `<meta name="xbin-component">` xbind's injection puts in `<head>`),
  and `boot.js` draws the workspace agent's page in grey at once
  (`ws/loading.js`): inert placeholders, a status line with the live line
  ("Starting your workspace agent…"; after 20 s, that it takes longer and
  why; no connection or xbind's refusal in words with Try again) and a
  message box to type into. `pageMode()` keeps asking, at most 4 s apart,
  until an answer decides (a 404 or a 200); the native view keeps its
  four tries. The page takes over in one swap once it has the state, the
  sessions and the session in view: what was typed is the session's draft,
  with its caret and the focus, after an IME composition has ended. A
  normal instance of the template is unchanged (nothing hidden, nothing
  more loaded), and an instance's older `index.html` with this `boot.js`,
  or the reverse, works as before ([workspace-agent.md](/docs/workspace-agent.md)
  §The agent's page; the template's `API.md` §Workspace mode → The page).
- agent sessions: a session whose coding agent's process ends before it
  answers xbin's first message no longer fails with only "initialize: io:
  read/write on closed pipe". The error (a prompt's, a workspace agent's
  start, a plan's "start a tile agent" line) now says how the process
  ended (its exit status or signal), the last lines of the session's log
  (about 400 bytes, masked as that log is), and when the kernel stopped a
  process of it at the session's memory limit; the driver's words stay at
  the end in parentheses. The session's log goes with the session, so
  this is where the reason can still be read. Still a string where it was.
- homes, agent sessions: OpenCode's first start on a brand-new encrypted
  home no longer fails about one time in four with "ECHILD: unknown
  error, mkdir '…/.local/share/opencode/…'" (D315). A kernel without the
  overlayfs fix "ovl: set the revalidate flags after d_instantiate()"
  (Linux 7.3; the 6.18/6.12/6.6 stable trees since November 2026) answers
  a walk through a name another thread is creating with `ECHILD` on an
  overlay over FUSE — what an encrypted home is. A new home (encrypted, a
  tile's fresh home, a new plain one) is now born with `.cache`,
  `.config`, `.local/share` and `.local/state`, and OpenCode's own
  directories are made, one at a time, before it starts. Other tools that
  create a tree from several threads in a brand-new part of an encrypted
  home can still meet it once; running them again works
  ([isolation.md](/docs/isolation.md), "Your home and what the host
  sees").
- terminals, agent sessions, limits: **how many sessions a person may
  have open is set by the people who govern each scope**, no longer fixed
  at 32 per person and 64 in all (D320). Terminals and agent sessions stay
  one pool. A workspace admin sets the limit for each person (32 by
  default), a named person's own limit, and the total for everyone
  together (64); an admin of an org sets a limit for each person on the
  org's tiles and a named person's own there (none by default: an org only
  narrows). Every limit that applies holds; lowering one ends no session.
  A workspace with nothing set behaves exactly as before. The refusal now
  says which limit, whose and what to do ("you have 32 terminals and agent
  sessions open, the limit for each person in this workspace (xbin's
  default): close some, or ask a workspace admin to raise it") in place of
  "per-user terminal limit (32) reached — close some terminals" and
  "session limit (64) reached" — still 409 on `POST /term/sessions` and
  400 on a terminal's socket, whose start now says the words in the
  terminal. The limits a terminal's token has on the agent sessions it
  opens (D311) follow its person's limit: L − 1 open, L a minute. New:
  a Sessions section on `/xbin/limits` and the admin console's runtime →
  limits tab (each person's open sessions now, the limit that applies and
  where it comes from, an inline edit), `bx limits sessions`, and `GET
  /api/xbin/limits/sessions[/mine]`, `PUT /api/xbin/limits/sessions[/people/<user>]`
  ([isolation.md](/docs/isolation.md) §Sessions per person,
  [protocol/orgs.md](/docs/protocol/orgs.md)).

- agent template, Agent tab, workspace agent, chat kit: **slash commands
  of xbin's own** (D316). Typing `/` lists `/compact`, `/clear` (also
  `/new`), `/stop`, `/model`, `/help` and, where the surface has them,
  `/mode`, `/effort`, `/retry` (also `/resume`) and `/learn` — with an
  "xbin" chip, beside the commands a coding agent advertises. Each is a
  shortcut to an action the surface already has (Compact, Stop, a new
  conversation or session like this one — the old one kept —, the
  pickers, Retry, Learn skill), run by the page and never sent to a model;
  one that can't run now says why. A coding agent's own `/compact`
  or `/clear` wins and goes to it as text, as before (where it advertises
  no `/compact`, `/compact` says so and sends nothing); `/stop`, `/help`
  and a picker the surface has are always the page's own. Only an exact
  command runs: `/etc/hosts is broken`, a second line, or a line that
  starts with `//` or a space is a message. The chat kit is at revision 6:
  `/vendor/chat/commands.js` (the table and its rules) and
  `<bx-chat-composer xbinCommands noun agentName>` with
  `bx-chat-command` and `say()` ([frontend-kit.md](/docs/frontend-kit.md));
  a page that doesn't set `xbinCommands` is as before, and the template's
  page on an older xbind has no commands rather than failing
  ([elements.md](/docs/elements.md) §Agent tab,
  [workspace-agent.md](/docs/workspace-agent.md) §The agent's page).
- agent template, workspace agent: **a conversation idle for a while is
  compacted before it goes on** (D317). A provider caches a conversation
  for minutes, so the first answer after a long pause sends all of it
  again; now a top-level conversation idle for the config's new
  `idleCompactAfter` ("6h", "90m", "2d", "off"; the ⚙ Config tab's
  "Compact after idle"; off unless set) has its older turns summarised —
  before the next turn that starts from rest or a wait, or, in a workspace
  agent's session, as soon as its person opens it (the page's `PUT
  /ws/prefs {lastSession}`), or at the mark while the process happens to
  be up. **A workspace agent does it after six hours by default**, each
  person's own `idleCompact` of `/ws/prefs` over it. It keeps the newest
  ~8 000 tokens verbatim and runs only when at least 12 000 would be
  folded, and never while the agent is paused or a quota stops it; a skip
  is a journal step of kind `idle` the chat doesn't draw. The compaction
  step carries `seq`, and for this one `reason: "idle"` and `idleMs`: the
  chat says "Earlier turns were summarised after 9 hours without
  activity" — an older page shows today's line. Starting the backend
  compacts nothing ([workspace-agent.md](/docs/workspace-agent.md)
  §Running it; the template's `API.md` §The task and compaction).
- agent template, workspace agent: **summarised turns stay readable on the
  workspace agent's page** (D322). A compaction takes older turns out of
  what the model is sent, and no longer off the page: the person scrolls
  and loads earlier messages through the whole conversation; what the
  agent no longer has word for word is drawn dimmed (tokens only, 4.5:1 or
  more in both themes), its cards at their turns, dimmed with them, except
  what still waits for the person, which keeps the bottom in full; a
  question there nobody answered takes no answer. The compaction's line
  adds "Your agent now works from a summary of the dimmed turns above."
  and **Show the summary** unfolds that summary. For readers of the run
  view, additively: `GET /runs/{id}/view?limit=&before=&compacted=1` puts
  the compacted messages in the pages too, flagged `compacted: true`, by
  the same paging rules, with `summaries` — `[{step, id, uptoSeq,
  messages, at, text}]`, what each compaction step of the page folded its
  messages into; on the whole view `compacted=1` adds `summaries`; any
  other value is 400. Without it every page is as it was, and the model is
  sent the same either way. `model/session.js` takes the option
  `compacted` (off by default); the template's own page and the app's
  views leave it off and show what they did
  ([workspace-agent.md](/docs/workspace-agent.md) §The agent's page; the
  template's `API.md` §Paging the view).

- workspace agent: it sees the person's open sessions and ends the tile
  agents it started (D321). `GET /api/xbin/delegate/term-sessions` lists, to
  a person's workspace agent only, their open terminals and coding-agent
  sessions on the tiles the conversation is connected to as metadata — who
  opened each by xbind's own record, a name a person or a start gave it,
  when it started, when bytes last went through it (`lastIO`, to the second,
  never the bytes), and for a coding agent whether it works or waits for its
  person — with how many they hold against the per-person limit and how many
  it can't see. `POST /api/xbin/delegate/term-sessions/end {ids,
  evenIfWorking?}` ends the ones xbind says that agent opened at once; any
  other ends only under the person's approval of one request of the new kind
  `end` (its preview `end.sessions`; the approve's `end: [ticked ids]` and
  `knows: ["end"]`), and a session that works or waits for its person only
  with `evenIfWorking`. A delegate's `DELETE /api/xbin/term/sessions/{id}`
  of a session that works is now `409 {refusal: "working"}`, and a start's
  dry run at the limit says `refusalCode: "limit"`. The agent's tools
  `sessions` and `session_end`; xbin's sheet draws an end as a line per
  session, every one ticked; a tile agent the agent ended says "ended by
  your agent" on its card
  ([workspace-agent.md](/docs/workspace-agent.md#sessions-and-the-limit),
  [protocol/delegation.md](/docs/protocol/delegation.md#the-persons-open-sessions)).
- admin console, `/runtime`, `/sandboxes`, `/auth-overview`: **the
  runtime tabs for a big workspace** (D323). Resources and Sandboxes show
  the **active sandboxes**: how many run now and over the last minutes, in
  three classes — apps (tile backends, every deployment's and partition's
  generations), terminals (terminals and agent sessions) and sub-sandboxes
  (tile sandboxes a manager tile runs) — as figures beside a stacked chart;
  xbind keeps the history (`stats.active` on `GET /runtime`, `active` on
  `GET /sandboxes`, sampled every 2 s for 3 minutes from the sandbox
  registry's own table) and names each row's `class`. Sandboxes puts
  aggregate figures above its listing — by state, isolation and org, the
  memory in use, the oldest — each a filter; the listing sorts by tile,
  count, cpu, memory, pids or uptime and, past 100 rows, opens folded by
  tile or org. Components drops its uses column: a row opens to **uses**
  and **used by**, each a link to that row; every state badge has one
  width (a pending retry is said in its title and the open row); a control
  row filters by owner, state, runtime and sandbox and orders by name,
  state, runtime, owner, **created** and **last change** — `GET
  /auth-overview` now sends each component's `owner`, `createdAt` (its
  directory's birth time) and `changedAt` (the newest of a save xbind saw
  and its manifest's and index.html's modification times), both from the
  lookups the scan makes anyway. Resources is two tabs (live usage,
  brokered resources), the second sortable by every column. The vault page
  has a search. Filters, orders and tabs live in the console's hash, so a
  link keeps them. **An existing workspace gets the new console with `bx
  builtin update scaffold:tiles/admin`** (its copy is the workspace's; the
  older console keeps working against this xbind, which only adds fields)
  ([protocol/runtime.md](/docs/protocol/runtime.md),
  [protocol/grants.md](/docs/protocol/grants.md)). The chart also reads
  **the day**: xbind counts the three classes once a minute from the
  moment it starts serving and keeps 24 hours in memory (`active.long`:
  `intervalSec`, `since`, `points`, and with `?long=1` on `GET /runtime`
  or `GET /sandboxes` the `series`; the history starts at this xbind's
  start). A range control beside the chart picks 3 min, 1 h (the default)
  or 24 h, kept in the hash (`range=24h`); the chart says the range in
  words ("last hour, a point a minute", or "since 22:14, when this xbind
  started") and shows the range's **peak** ("peak 14 at 21:07"), the
  number to size limits by. Against an older xbind it shows 3 minutes, no
  control.

## 2026-12-12

- welcome tile: **the tour gives you time to follow it.** The pointer
  travels at half its speed and the pauses between a scene's steps are
  twice as long, so each step can be taken in before the next; typing,
  what builds itself on the drawn screen and its transitions keep their
  speed. The first scene, all pauses and pointer travel, takes about 7 s
  where it took under 4. The steps, Pause, Next step and the stills are as
  they were. A new workspace has it; an existing one keeps its own welcome
  tile until `bx builtin update scaffold:apps/welcome`.
- agent sessions: **an OpenCode session with internet no longer stalls or
  dies a few seconds in** (D306). In v0.3.92, where OpenCode became the
  default coding agent, a session whose network reaches the npm registry
  (`internet`, or a set that allows it) stopped answering after its first
  tool calls and never came back: OpenCode starts a package install of its
  own in `~/.config/opencode` as a session loads, and with the registry in
  reach OpenCode 1.18.32 never finishes it — it held 1 to 9 GB within a
  minute, against a sandbox capped at 2 GiB. A session with *its model
  only* was not affected. Two changes:
  - **OpenCode's own install no longer starts.** Before it starts
    OpenCode, the agent host marks its config directories
    (`~/.config/opencode`, `~/.opencode`, a tile's `.opencode/`) as having
    their packages: a `node_modules` directory and a `package-lock.json`
    (and a `package.json` where there is none) that name
    `@opencode-ai/plugin`. Nothing you put there is rewritten or removed.
    If a tool or plugin of your own imports that package, run `npm
    install` once in the directory.
  - **A sandbox that outgrows its memory cap is ended, never stalled.**
    Tile backends, restricted terminals and agent sessions had a soft
    memory ceiling (`memory.high`) an eighth under their cap. On a host
    without swap a process that held more than the soft ceiling was
    neither killed nor able to go on: it stalled for good, at full CPU,
    and nothing said why. The soft ceiling is gone: at the cap
    (`XBIN_LIMIT_MEM`, 2 GiB by default, or what a tile was raised to) the
    kernel ends the process, a tile's backend restarts with *OOM-killed*
    in its log and the alert that offers to raise its cap, and an agent
    session says "This session ran out of memory…" in its own log as it
    ends.
  A session that is stuck from before the upgrade ends with it; start it
  again. [isolation.md](/docs/isolation.md) §Resource limits,
  [overview/09-terminals.md](/docs/overview/09-terminals.md) §Agent
  sessions.
- theme: **new type: Atkinson Hyperlegible Next and Atkinson Hyperlegible
  Mono, a size up** (D305). The workspace's text is set in Atkinson
  Hyperlegible Next and its code and terminals in Atkinson Hyperlegible
  Mono, in place of Instrument Sans, Bricolage Grotesque and JetBrains
  Mono, and the type is larger: UI text 14.5px (was 13), timestamps and
  meta 14px (12), the caps label 13px (11), running text 15.5px (14), mono
  13px (12), headings 21px and 33px. Lines and rows are what they were. A
  tile that styles with the tokens changes with the workspace and has
  nothing to do. Worth knowing:
  - **Text is wider.** The same words take about 15 % more width as UI
    text, 25 % as meta, as a caps label or in bold, 11 % as running text
    and 10 % in mono; a terminal's cell is 8px wide at the default size
    (was 7), so it shows about an eighth fewer columns in the same width —
    a new tile window opens 784px wide (was 680), which keeps its
    terminal at 83 columns beside its tool strip. A layout that fit a
    label exactly may now truncate or wrap it: look at your tile once
    after the upgrade.
  - **The workspace agent's dock is wider**: `<bx-agent-dock>` opens
    480px wide (was 400) and resizes from 432px (was 360) to 720px, so
    its header keeps its title whole; a width a person kept below 432px
    opens at 432px. A shell that makes room on `bx-agent-dock {open,
    width}` has nothing to do.
  - **A tile window's status bar never cuts a short word**: a session's
    short name, the tile API and GPU pickers stay whole; the network and
    target pickers, the live reload chip and a long name give way first,
    and where the bar still doesn't fit it folds its pickers into one
    chip, as a window under 640px does ([elements.md](/docs/elements.md)).
  - **Weights are written as before.** `font-weight: 400` draws the text
    weight and `600`, `700` or `<b>` the strong one: the families are
    served as the cuts the design draws in (Atkinson's 450 and 780; mono
    500 and 800), so no rule has to name those numbers. `--bx-display`
    keeps true 600 and 800 for headings.
  - **Each role has a tracking**: `--bx-tracking-ui`, `-meta`, `-body` and
    `-code` are new, beside `-micro`, `-heading` and `-hero` (whose values
    changed: 0.09em, 0 and -0.01em). `body.bx` sets the UI one and `pre`,
    `code`, `kbd`, `samp` in a `.bx` document the code one. Where your own
    rule sets a role's font, set its tracking beside it — `font:
    var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta)`,
    `font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code)`
    — and give a control that takes `font: inherit` a `letter-spacing:
    inherit` too (the browser resets it on buttons and inputs). Without
    it the text still reads; it is spaced as its parent is. The one
    exception: an xterm.js terminal of your own takes the mono face with
    `letter-spacing: 0` — with a tracking on it, xterm draws every glyph a
    little further from its cell than the one before.
  - **`/vendor/fonts/`** serves the two Atkinson families (variable woff2,
    upright and italic) and JetBrains Mono 400 and 700, which the mono
    stack continues in for what Atkinson Mono, Latin only, has no glyph
    for (box drawing, arrows, Greek, Cyrillic), scaled to its cell.
    Instrument Sans, Bricolage Grotesque and JetBrains Mono 500 stay
    served and declared, though nothing of the workspace's draws in them:
    a document that named one of those families itself, instead of
    `--bx-sans`, `--bx-display` or `--bx-mono`, looks as it did.
  - A person's own terminal font size (the terminal's settings menu) is
    kept as they set it.
  - **The iOS app follows**: its large titles are Atkinson Hyperlegible
    Next 800, and its terminals, code and a native tile's `mono` text
    Atkinson Hyperlegible Mono 500 with 800 for bold (a terminal draws
    what it lacks in JetBrains Mono, as before); the native preview (`bx
    preview --native`) draws the same ([native.md](/docs/native.md) §Tokens).
  [frontend-kit.md](/docs/frontend-kit.md) §Theme,
  [theme-tokens.md](/docs/theme-tokens.md), [design.md](/docs/design.md)
  rule 5.
- hosting: **`XBIN_TEMP_DEMO=on` — a temporary demo workspace whose first
  visit asks nothing** (D304; [auth.md §Temporary demo
  workspaces](/docs/auth.md#temporary-demo-workspaces)). For a workspace
  made to be tried and thrown away, started with a model from the host's
  file (`XBIN_LLM_CONFIG`): xbind makes the vault's passphrase itself and
  opens the vault with it at every start (kept in `.xbin/demo.json`), the
  first-run sheet shows "Setting up your demo workspace" and makes one
  call (`POST /api/xbin/first-run/demo`) that creates the admin account
  `admin` with a random password nobody is told, and from then on the
  sign-in link signs any browser in as that account, in sessions that
  end when the owner token is rotated or token sign-in is turned off
  (both answer 409 to a caller signed in through the link itself). `GET
  /api/xbin/first-run` gains `demo`. **Whoever has the link is the demo's
  admin, and the vault's key lies beside its data: never for a workspace
  that holds anything worth keeping.** Off by default; nothing changes for
  a workspace without the variable, or for one whose accounts were made by
  people. Nothing to do in a workspace or a tile.

## 2026-12-11

- serving: **answers are gzip-compressed for a client that asks** (D303).
  A request that names `gzip` in `Accept-Encoding` — every browser, the
  app, `bx`, most HTTP libraries by default — gets what xbind itself
  serves as `Content-Encoding: gzip` when it is text or JSON of 1 KiB to
  8 MiB: a tile's files and documents, `/vendor/`, `/docs/`, xbind's pages
  and the API, on the console and the app's tunnel. A cold load of the
  workspace moves 1.6 MiB instead of 4.2, and at 1 Mbps the shell starts
  8.5 s after the navigation instead of 21.6. Nothing to do in a workspace
  or a tile: a client that doesn't ask gets what it got, and the decoded
  bytes and the `ETag` are the plain answer's. Only whole answers are
  compressed, and a flush is never held back, so WebSockets, ranges, event
  streams and anything sent as it is produced go out as before. **What a
  tile's backend answers is passed on as it comes, uncompressed** (xbind
  can't tell its answer from a stream); a backend that compresses its own
  answers is passed through. Calls over the gateway socket and published
  (ingress) routes are not compressed. Worth knowing if you read headers:
  a compressed answer's `Content-Length` is the compressed length — don't
  size a progress bar by it.
  [protocol/core.md](/docs/protocol/core.md) §Compression.
- dependencies: **security updates**. xbind is built with `go-jose` 4.1.6
  (SSO sign-in reads an identity provider's keys and tokens with it; 4.1.4
  could be made to panic or to exhaust memory by a crafted key set or
  token: GO-2026-6810, -6812, -6813), with `golang.org/x/net` 0.64.0
  (GO-2026-7051: a crafted host name could cost the workspace agent's web
  fetch excessive CPU; `x/crypto`, `x/sys` and `x/term` move with it) and
  with Go 1.27.5 (its standard-library fixes of December, among them
  GO-2026-7052 in the reverse proxy). The app tunnel's sidecar is built
  with `serde` 1.0.230; 1.0.229 was withdrawn by its authors.

## 2026-12-09

- tile sandboxes: **an output read that says the exec ended has all of its
  output**. `GET /api/xbin/sandboxes/<name>/execs/<id>/output` read the
  bytes, then the exec's state: an exec that wrote its last bytes and
  ended in between was answered `exited` with a `total` short of them, and
  a reader that stops at an ended exec once `end` reaches `total` lost
  them. Such an answer now reads the bytes again
  ([protocol/sandboxes.md](/docs/protocol/sandboxes.md) §Output); the
  sandbox-manager contract says the same of a manager's `…/output`
  ([sandbox-manager.md](/docs/sandbox-manager.md)), and the reference
  manager (`hack/fakesandbox`) keeps it.
- frontend: **an early loading indicator** (D298). While the workspace's
  `<bx-shell>` (or one of xbind's own pages' root elements) is not yet
  defined, `/vendor/theme.css` draws a short accent bar over "Loading the
  workspace…" from the first paint, and the undefined shell takes the box
  and canvas colour it will have; on a slow link a line under it says how
  much has arrived (`/vendor/bx-boot.js`, which `xbin-client.js` loads in a
  top-level document), and a page whose element never gets defined says
  it didn't start. Existing workspaces get it with no scaffold update; a
  tile document using none of these elements is untouched
  ([frontend-kit.md](/docs/frontend-kit.md) §The boot indicator).
- serving: **a tile's files revalidate instead of downloading every time**
  (D299). Under `/c/` on the workspace's origin, a file that is not an HTML
  document (up to 1 MiB) is
  `Cache-Control: private, no-cache` with a strong `ETag` of its bytes and
  `Vary: Origin`; `If-None-Match` is a `304` — so a reload fetches only
  what changed, and an edit is still seen on the next load. Documents,
  redirects, refusals and larger files stay `no-store`; a refused request
  never gets a `304` or an `ETag`. `/xbin/*` pages and `/docs/` carry a
  content `ETag` too ([protocol/core.md](/docs/protocol/core.md)), and so
  does `GET /api/xbin/openapi.json` (over half a megabyte, the same for
  every caller of one xbind: `private, no-cache`, was `no-store`). A
  sign-out (`POST /logout` with the session cookie) answers
  `Clear-Site-Data: "cache"`, and so does the sign-in page when a browser
  reaches it signed out, so what the browser kept to revalidate does
  not stay behind on a shared machine (browsers honour it over https).
  Where a sign-out could not take a file back it is not kept at all: the
  asset-token plane (`/c/~<token>/…`) and a tile's own origin
  (`--tile-assets=origins`) stay `no-store`.
  Nothing to change in a tile: code that fetches its own files gets the
  current bytes as before.
- `<bx-frame>`: **a tile says that a coding agent is working on it** (D301).
  While one of the viewer's own coding-agent sessions on the tile works,
  waits for them or has just finished, a 28 px strip of xbin's chrome along
  the bottom of the frame names the coding agent and its state — *is
  working on this tile*, *needs your answer*, *needs you to sign in*,
  *failed*, *finished* — that the person's workspace agent started it, its
  last line, and **Open** / **Answer** / **Sign in**, which open the tile
  window on that session; × hides it until the state changes. It sits under
  the page, never over it: while it shows, a fixed-height frame's iframe is
  28 px shorter (an auto-height frame grows by the strip instead), so a page
  that fills its viewport sees a smaller one then. Nothing for a tile to
  change. It reads the `?compact=1` session listing and `term` op `status`
  events the frame already hears ([elements.md](/docs/elements.md)
  §`<bx-frame>`).
- iOS app: **a tile's screen says it too** (D301) — the same strip, by the
  same rules, under the tile's page or native view, its button opening the
  session on the app's agent screen; Home's rows and a screen's cards show a
  working agent on the tile's sessions badge.
- `<bx-frame>`: **a loading bar** — a thin indeterminate bar along the
  frame's top edge while the tile's document hasn't fired `load` (the first
  load, a reload, a grant's re-navigation), shown only once the load has
  taken 300 ms.
- workspace agent: **a tile agent whose start names no coding agent runs
  on one the person is signed in to, else on OpenCode on the workspace's
  model** (D300; [workspace-agent.md](/docs/workspace-agent.md#which-coding-agent-a-tile-agent-runs-on)).
  After the person's own choices (the tile's remembered one, their
  preference), xbind picks the first coding agent, in the catalog's order,
  that runs on their own sign-in — a login a session saw, or a saved
  sign-in the approval offers — else the first the workspace's LLM
  connector serves with OpenCode ahead of the rest (was: Codex), else the
  first allowed. `GET /delegate/start-defaults` takes no `?tile=` too: the
  same answer for the workspace's rules alone, with no `chosen`
  ([protocol/delegation.md](/docs/protocol/delegation.md)). The workspace
  agent reads it each turn as a "Coding agents" line in its context, names
  a coding agent only when its person asked for one, and says so first
  when the one asked for needs a sign-in while another is ready.
- workspace agent: **an approval the agent's turn filed sits at the end of
  that turn, and — once the turn ended — xbin shows it where the message
  box is** (D302). The agent template's page (`ws/place.js` `compose()`,
  the native view too) places a request, a plan of admin changes and a
  brief after the last line of the turn whose tool call filed them (a turn
  ends at the person's next message or xbin's `[workspace updates — …]`),
  at the tail while that turn runs, and leaves a decided one where it
  waited; the filing call's row draws nothing. The marker is a quiet line
  and **Show it**. The page tells its dock what waits —
  `xbin:agent-waits {ids, busy, draft}`: xbind's request and change-set
  ids, oldest first, at most 16, and two booleans — and the dock
  (`<bx-agent-dock>`, `/xbin/agent`) shows the first one, as xbind lists
  and reads it, in its new foot (`<bx-agent-foot>`) below the page's
  frame: the approval sheet's own component (`<bx-agent-approve docked>`)
  or the plan's review (`<bx-agent-changes docked>`, with Open full
  review), armed afresh each time it appears, focus moved only to its
  heading, and "Or tell your agent what to do instead…" under it, which
  decides nothing. It tells the page `xbin:agent-docked {expanded,
  focus?}`, and the page hides its composer meanwhile. A page that never
  says what waits — an older one — has no foot; the sheet, the dialog,
  Review all and the tray are as before. Protocol:
  [delegation.md](/docs/protocol/delegation.md) §The chrome; builder page:
  [workspace-agent.md](/docs/workspace-agent.md).
- iOS app and native vocabulary: **the approval that waits docks above the
  composer in the app too** (D302) — `request` rev 2 adds `dock`, `more`,
  `busy` and `docked` ([native.md](/docs/native.md) §The workspace agent's
  nodes); the agent's native view places the first that waits before its
  composer, and the app draws it with Review… (its own sheet) and Not now,
  its card in the transcript a quiet line meanwhile.

## 2026-12-08

- **BREAKING, narrowly — "Allow every private host"
  (`imports.privateHosts`) is changed from an admin's own session alone**
  (D295; [migration note](/docs/changes/2026-12-08-private-hosts-write.md)).
  `PUT /workspace-settings` with `imports.privateHosts` now follows the
  rule `imports.allowHosts` has had since it shipped: a workspace admin in
  their own session (a cookie, a device, the root token — not viewing as
  someone), or the admin console's frame for its person. A terminal's or a
  coding agent's credential, a frame or backend of a tile that holds the
  xbin admin grant, and a view-as session get `403` with a sentence. In
  v0.3.91 they could turn the switch on: code in an admin's tile could not
  add one host to the list, and could allow every private host at once.
  The admin console's checkbox works as before.

## 2026-12-07

- app tunnel: the iroh sidecar is built with `serde_json` 1.0.157
  (RUSTSEC-2026-0649, a `RawValue` read from a map skipped JSON
  validation, and RUSTSEC-2026-0650, a deeply nested value could overflow
  the stack while it was parsed). Nothing else in its lock moved.

- **BREAKING — the Tile Manager's "from git" reaches this server's own
  network only when an admin allows the host** (D295;
  [migration note](/docs/changes/2026-12-07-git-private-hosts.md)). `GET
  /git/remote-info` and `POST /git/import` now follow the imports' host
  rule before anything is dialed or made: a repository on the server
  itself or inside its network answers `502 {refusal: "unreachable",
  marker: "private-host", host}` with the sentence that names the setting,
  until a workspace admin allows the host; under `--isolate` a host that
  isn't allowed is reached through the relay (public addresses alone).
  They still take `http://` and `git://`, ports and a credential in an
  https address; an address whose host xbind can't read (a stray `%`, more
  than one `@`, a host that ends in a number but isn't an IPv4 address
  written in full) is `400` with a sentence.
- **Imports from hosts a workspace admin allows, one by one; encrypted
  transports otherwise** (D295; [imported-tiles.md §Which
  hosts](/docs/imported-tiles.md#which-hosts)).
  - The workspace setting **`imports.allowHosts`**: host names
    (`git.corp.example`, that name alone), wildcards (`*.corp.example`),
    addresses and ranges (`10.0.0.0/8`: an address typed inside it, never a
    name by what it resolves to), at most 64. An allowed host is fetched on
    the server's own network whatever its addresses, over http and git://
    too. A write replaces the list, and is an admin's in their own session
    or the admin tile's (never a terminal's, a coding agent's or a tile's
    code: 403); `GET /workspace-settings` shows it to admins alone.
    `imports.privateHosts` stays: every private host.
  - **One strict reader of every address**: a `%` not followed by two
    hexadecimal digits, more than one `@` before the host, a host that ends
    in a number but isn't an IPv4 address written in full (`127.1`,
    `2130706433`, `0x7f000001`), a non-ASCII host — refused with a
    sentence, never dialed. A host xbind's resolver finds no address for is
    refused where git would run on the server's own network (every ssh
    source; https without `--isolate`) unless an admin allowed it by name.
    ssh never reaches the server itself: loopback and the unspecified
    addresses (`0.0.0.0`, `::`). A run on the server's network for a host
    no admin named dials the addresses xbind checked (https and http
    pinned for the run; an ssh run with a key xbind made connects to the
    checked address).
  - **`http://` and `git://` sources are refused** unless the host is
    allowed (or private while every private host is): `502 unreachable`,
    `marker: "insecure"`, with the https address to use — anyone on the way
    could swap the code xbind runs.
  - A refusal of a host carries **`marker`** (`private-host`, `insecure`)
    and **`host`** beside the sentence, on the look-ups and the acts, and a
    check's or a fetch's recorded refusal keeps them as fields
    (`state.check.marker`/`host`, `state.fetch.marker`/`host`), which the
    one click reads — never a host read out of a sentence. The
    private-host sentence now ends `a workspace admin can allow imports
    from <host> (the workspace setting imports.allowHosts).` Over ssh a
    failure shows only what git and the ssh client say themselves, never a
    server's banner or the far end's words.
  - Where a dialog refuses a repository on the server's own network, a
    workspace admin gets one button, **Allow imports from &lt;host&gt;**: the
    host goes on the list and the dialog looks again. The admin console's
    Imported tiles section has the list (**Private hosts imports may
    reach**, with Add and Remove) and **Allow every private host** under
    it.
  - **`bx import hosts`**, `bx import hosts add <host>`, `bx import hosts
    remove <host>` (admins).

- **Imports from private repositories: sign-ins the workspace keeps**
  (D296; [imported-tiles.md §Private repositories](/docs/imported-tiles.md#private-repositories),
  [protocol](/docs/protocol/imports.md#sign-ins-for-private-repositories)).
  A sign-in is a user name and a token or password, sent over https to the
  host it was made for alone, or an ssh key xbind makes — post-quantum
  (`ssh-mldsa44-ed25519`) when this server's ssh and the host both take it,
  else RSA 4096 with the reason. Its scope is the workspace (an admin's, for
  a host and path prefix), one imported tile, or a draft of yours before
  the tile exists. Secrets are sealed in the workspace vault and never
  answered, published or logged; every making, removal and use is audited.
  - New routes: `GET /imports/signins` (`?all=1`: every sign-in, for
    admins), `POST /imports/signins`, `DELETE /imports/signins/{id}` (an
    admin removes any), `POST /imports/signins/{id}/hostkey`. A sign-in
    whose secret was lost when the vault was set up again, or whose kept
    record isn't one xbind wrote, is listed `lost` or `broken` with the
    sentence in `error`, and never used; making a new one after the vault
    was set up again works. At most 500 sign-ins in all.
  - `GET /imports/resolve`, `POST /imports`, `POST /imports/attach` and
    `POST /imports/settings` take `signin` (a draft of yours; it becomes
    the tile's) — from your own session or the admin tile's, never a tile's
    credential; two requests can't make tiles with one draft (`409
    signin`). `GET /imports/resolve?tile=<path>` is a tile's own look-up
    (its Source section's Change… form), with its own sign-in. A tile's
    sign-in goes when the tile is deleted. A refusal of a host carries `needsSignIn: {host, prefix,
    kinds}` when a sign-in could open the repository, and `signin` when one
    was sent and refused; a changed host key answers `refusal: "host-key"`,
    a sealed vault `503 signin-unavailable`. `GET /imports` items carry
    `signin` (metadata; `{kind, scope}` alone for who can't change the
    tile's import settings). The `imports` event has the op `signin`
    (`{kind, scope}`).
  - A tile whose sign-in the sealed vault holds back isn't failing: no
    alert, nothing backs off; `state.fetch.error` says why.
  - `bx import signin`, `key`, `signins`, `signout`, `hostkey` ([bx.md](/docs/bx.md));
    `bx` never takes a token on its command line.
  - The sentences that said to edit `~/.ssh` of the account xbind runs as
    now offer both ways: a sign-in made here, or that account's own key.
  - **In the browser**: a look-up a host refused opens the sign-in form
    under the sentence in Create a new tile → Import from git and in Follow
    a git repository… — a user name and a token for https (the look-up
    runs again with it by itself), or **Make a key for this tile** for ssh
    (the key box: the public key with Copy, its type and why, the host's
    keys; **Look again**). A workspace admin can make it for every import
    from the repository's owner instead. The tile's Source section has a
    **Sign-in** row (Replace…, Remove, Show key, Sign in…, Look at the new
    key and Trust the new key, Make a new key); the admin console's
    Imported tiles section lists the workspace's sign-ins, adds and removes
    them, and shows the tiles' own
    ([imported-tiles.md §Private repositories](/docs/imported-tiles.md#private-repositories)).
  - An imported tile's failed check carries `state.check.signin: {needs?,
    refused?, hostKey?, unavailable?}` beside its sentence; a sign-in made,
    replaced or removed ends the 30 s sharing of the last check's answer.
  - **The workspace agent and private repositories.** What your agent reads
    of an imported tile now names the sign-in its updates use (whose it is,
    its kind and host, a token's user name, a key's type; never the secret)
    and what the last check said of sign-ins: one is needed, the host
    refused the one sent, the host's SSH key changed, or the vault is
    sealed. **What needs updating?** lists such a tile from its first such
    check, saying who makes or mends the sign-in and where: Create a new
    tile, then Import from git, for a new import; the tile's Deploy panel
    (Source section, Sign-in row) for one already imported; a workspace
    admin's console for every import from a host or an owner. The agent
    never asks for a token in the chat; if you paste one it won't use it
    and tells you to make the sign-in there instead. `GET /delegate/updates`'
    imports rows and `GET /delegate/tile`'s import gain `signin` and
    `checkSignIn` ([delegation](/docs/protocol/delegation.md)).


- **Imported tiles' sources follow Go's module semantics** (D297;
  [imported-tiles.md §Importing one](/docs/imported-tiles.md#importing-one),
  [protocol/imports.md](/docs/protocol/imports.md)).
  - **One form, `host/path[/folder][@ref]`.** Create a new tile → Import
    from git and Follow a git repository… show a pasted `https://` or
    `git://` address the short way at once (and a typed one once typing
    pauses): `https://github.com/acme/tiles.git` reads
    `github.com/acme/tiles`, with `Shown the short way: …` under the field
    — the text xbind records for it. A `git://` address becomes the https
    one, with **Keep git://** to put back what was typed. ssh, `http://`
    and browser addresses stay as typed. A spec whose folder would read as
    a page of its host (`github.com/acme/tiles//tree/x`) keeps its `//`.
  - **Where a repository ends is asked as `go get` asks**: on a host that
    isn't github.com, codeberg.org or bitbucket.org, a path without `.git`
    or `//` is first looked up on the host's `?go-get=1` page (its
    `go-import` tag) — GitLab subgroups, Gitea, Forgejo, sourcehut and
    vanity domains answer it — then probed as before. The source reads as
    typed; its `url` is the repository the page names. A page that names a
    repository on a host imports may not reach is `502 unreachable`.
  - **A repository that moved is followed to look, never to install
    unseen** ([imported-tiles.md §A repository that
    moved](/docs/imported-tiles.md#importing-one)): xbind follows the
    redirect git meets itself, hop by hop (at most 5, https only, each host
    under the rule of every source). A look-up answers where the
    repository is — `source` that address, **`movedFrom`** what was typed;
    the dialogs say `<typed> answers at <new> now.` — and the import
    records that address. An imported tile whose address starts to
    redirect installs nothing: its item's **`state.moved`** `{to, url,
    since, again?}` says where it answers, its managers are told once
    (alert `import-moved`), and the Source section's **Follow it there**
    (`POST /imports/moved {tile, to}`, `bx import moved <tile>`) makes the
    tile follow the new address — a roll back still reaches what it ran
    at the old one (`import.movedFrom`). When the old address answers by
    itself again (someone else may hold that name), it stays held:
    Follow the new address, or **Stay** with the old (`{tile, stay:
    true}`, `--stay`). One look-up makes at most 12 requests of xbind's own
    and takes at most 90 s. One that can't be followed says why:
    `<address> answers with a redirect xbind doesn't follow: <why>. …`.
  - **A host a page or a redirect named** — not the one you typed — is
    refused with `marker: "named-host"` and a sentence that says who named
    it; no dialog offers "Allow imports from …" for it.
  - **`POST /imports` takes `commit`** — the version the look-up showed —
    and answers `409 moved` when the repository names another by then: the
    create dialog and `bx import` look again and say the repository
    changed since. **`exact`** (POST /imports and /imports/attach) holds
    the look-up to the repository the source names — `409 elsewhere` when
    it followed a move or a page named another host: how a person's
    agent's import and follow lines are applied.
  - "Public" (xbind's own requests and every source's host) also leaves
    out NAT64, 6to4, Teredo, IPv4-compatible, site-local, reserved,
    benchmarking and documentation addresses. An `https://` address of a
    host without a dot (`https://gitserver/team/tiles.git`) keeps that
    address as its spec; an `@` that names nothing is refused.
  - A host that serves its repository as plain files stays refused; its
    sentence now says to import from an address a git server answers for,
    or to ask whoever runs the host.
- **Imported tiles in the shell, the tile window and the admin console,
  after the security reviews** (D293; [imported-tiles.md](/docs/imported-tiles.md)).
  - **Allow imports from private hosts** is a switch in the admin console,
    workspace → settings → Imported tiles (the workspace setting
    `imports.privateHosts`; off by default). Where a dialog refuses a
    repository on the server's own network, a workspace admin also reads
    where the switch is, with a button that opens the console there
    (`#settings/imports`); anyone else reads xbind's sentence alone. (Since
    D295, above: the switch is **Allow every private host**, under the list
    of hosts, and the dialogs' button allows the one host.)
  - **The import dialogs ask xbind sparingly.** Create a new tile → Import
    from git and Follow a git repository… look a source up at once on a
    paste or Enter and after 700 ms of quiet while you type (it was 400
    ms), spending at most half of the look-ups xbind lets a person make in
    a row; after a `429` or a `503` they say xbind's sentence and look
    again by themselves once its time has passed. A look-up superseded by
    a newer one is cancelled, its dry run too.
  - **Follow a git repository… after the repository moved on**: the act is
    refused (`409 moved`) and the dialog looks again by itself, showing
    What changes for the version the repository names now with a line
    saying so; you follow again. Nothing you didn't see is followed.
  - **A Fetching row** in an imported tile's Source section while fetching
    its versions fails (`state.fetch`): why, and when xbind tries again;
    a version waiting says it installs no sooner.
  - **Resume updates** now says xbind is checking the repository: it does
    so at once (D289), and installs what it finds as the tile's policy says.
  - **Resume live reload on an imported tile**: the live reload chip's
    menu and the Deployments panel offered no deployment while live reload
    had never been on one but `main`; each deployment now answers for
    itself (`main` stays locked), as the daemon and `bx` judge it (D292).
- **Imported tiles, and every tile with deployments: what two security
  reviews changed** (D293; [imported-tiles.md](/docs/imported-tiles.md),
  [protocol/imports.md](/docs/protocol/imports.md)).
  - **Deleting an account keeps its tiles' deployments.** `DELETE
    /users/<id>` now carries each orphaned tile's deployment record with
    it, as a transfer does. Before, the record kept naming the deleted
    owner and was ignored from then on: a pinned or protected primary went
    back to following its work tree, and an imported tile lost its lock.
    An imported tile whose record names another owner than the tile has
    (an owner store changed outside this xbind) is now **held** — `503`
    with a sentence, never run from its folder — until a workspace admin
    sets its owner again (`bx owner <tile> --transfer <owner>`).
  - **A pinned commit must be one the repository publishes.** A commit
    named by its id (`…@3f2a1c9`, `follow: {"kind": "pin", "name":
    "<commit>"}`) is accepted only when a branch or a tag names it or it is
    among the default branch's last 1000 commits; any other is refused
    (`404 ref` from resolve, `POST /imports` and attach; `400
    unknown-version` from `POST /imports/settings`) with `<source> doesn't
    publish commit <7 digits>: … Pin a tag or a commit of <branch>, or
    follow the branch it is on.` Hosts hand out commits by id that the
    repository never published (a fork's, a pull request's head): those
    could be installed and shown as the repository's. A pinned commit that
    is force-pushed away keeps running, and a person's check says so in
    `state.check.error`.
  - **Following a repository installs exactly what its dry run showed.**
    `POST /imports/attach`'s dry run answers `commit` (the version's whole
    commit id), and the act takes it back as `commit`: it installs that
    commit or answers `409` `moved` when the repository names another
    version by then. **On a protected primary `commit` and `seq` are now
    what the act requires** (`expect`, the short checkpoint id, is still
    compared when sent, and no longer enough: `400 … name the commit you
    reviewed (send commit and seq)`). `bx import attach` sends it.
    `POST /imports/update` and `/imports/fetch` refuse hex digits that
    name two versions (`400 unknown-version`): send the whole commit id.
  - **The routes that make xbind dial a git host answer only their own
    callers, and are bounded** ([protocol/imports.md §Routes that
    dial](/docs/protocol/imports.md#routes-that-dial)). `GET
    /imports/resolve` and **the existing `GET /git/remote-info`** refuse a
    navigation, and a cookie session whose request isn't this workspace's
    own page's fetch (`Sec-Fetch-Site: same-origin`): `403`, `refusal:
    "not-a-page-request"`. A link on any web page could otherwise make a
    signed-in person's xbind dial a host of its choosing. **A browser
    that sends no Fetch Metadata (before 2023) can no longer use these two
    look-ups with its cookie**; `bx`, the app, terminals and tile frames
    (a credential of their own) are unaffected. Those two, `POST /imports`
    and `POST /imports/attach` are counted per person (12 at once, one more
    every 5 s, 2 at a time: `429` + `Retry-After`, `refusal:
    "rate-limited"`, `retryAfter`) and share the update service's four git
    conversations (`503`, `refusal: "busy"`, when none is free in 20 s).
  - **A roll back names a version the tile ran from the repository it
    follows now.** A tile that stopped following one repository and follows
    another could be rolled back to the first one's commits (`400
    unknown-version` now).
  - **Filling an imported tile's folder is all or nothing.** When someone
    writes a name into the folder while it is being filled, the fill takes
    back what it had written and answers `409` `not-empty` naming what is
    there; before, it left half the files and a `.xbin-seed-…` directory
    behind, and every later fill and stop-following was refused.
  - **A check from a tile's own session only looks.** `POST
    /imports/check` applied the update policy for the tile's own terminal
    and coding-agent tokens too, so a session inside the tile's sandbox
    could make `main` install an update at a moment of its choosing. It now
    looks only, as a person's workspace agent's does, and its answer
    carries `note` saying so; `bx import check` in a tile's terminal prints
    it. A person's own session, and the admin tile under their login, apply
    the policy as before. `POST /imports/attach` answers `403` before `404`:
    someone who couldn't manage a tile at a path no longer learns from it
    whether one exists.
  - **A repository can't fill the disk.** One fetch brings at most 4 GiB
    (twice what a tile may hold) and is cut off there (`… is larger than a
    tile may be (4 GiB)`); a fetch that fails, is killed at its time
    limit, or whose version the checkpoint store refuses leaves nothing in
    `.xbin/imports` (it left the half-received pack, for ever); and a tile
    whose versions can't be fetched backs off — an hour, four more, then
    once a day (`state.fetch: {failures, next, error}` in `GET /imports`)
    — instead of fetching every hour. Where cgroups are on, the git that
    talks to a repository runs under a 2 GiB memory and a 256-process cap.
  - **The tile you are shown is the tile that runs.** An imported version
    is refused (checkpoint refusal `tree-hygiene`, `400 not-a-tile` from
    resolve's `notATile`, `POST /imports` and attach) when its folder is
    one git's own tools never write — a name twice, entries out of order,
    a name holding `/`, names that differ only in case, a name a file
    system reads as `.git` — or when its `xbin.json`, `scope.json` or
    `native.js` is a symbolic link: the manifest read to show a tile and
    the one read to run it could be different files. **A repository
    served as plain files ("dumb" HTTP) is no longer imported**: `502
    unreachable`, `<address> serves its repository as plain files, not
    through a git server: …`.
  - **BEHAVIOUR CHANGE (imported tiles, unreleased until today): imports
    are fetched from public hosts only, unless an admin allows private
    ones** ([imported-tiles.md §Which
    hosts](/docs/imported-tiles.md#which-hosts)). A source whose host is
    the server itself or inside its network (loopback, private and
    link-local ranges) is refused with `502 unreachable` and `<host> is
    inside this server's own network. Imports are fetched from public
    hosts: a workspace admin can allow private hosts for imports (the
    workspace setting imports.privateHosts).` — by `GET /imports/resolve`,
    `POST /imports`, attach, and at an import's daily check. **New
    workspace setting** `imports.privateHosts` (`PUT /workspace-settings
    {"imports": {"privateHosts": true}}`, admin; shown in `GET` only when
    true). With `--isolate` the default is enforced by the network (the
    sandbox's relay reaches public addresses alone); without it, by
    resolving the host first, which is weaker. An ssh source is refused
    only when it names the server itself. git follows no redirect any
    more (xbind follows a moved repository's itself, hop by hop, each
    hop judged: D297 above), and a server's own error text (git's `remote:`
    lines) is never shown or recorded. `POST /git/import` and `GET
    /git/remote-info` reach what they reached.
  - **`bx import upstream` checks where it pushes** ([bx.md](/docs/bx.md#notes-per-command)).
    It asks xbind what the tile follows (`GET /imports?tile=`; skipped
    when xbind isn't in reach) and, **when the work tree's import commit
    names another repository — or the tile follows none any more —
    refuses with exit 3 until the destination is named with `--to`, even
    with `--yes`**. The destination is printed before every push
    (`Destination: <address>, branch <name>`). A commit that only carries
    the import trailers is no longer taken for an import commit (it must
    have at most one parent and lead back through import commits alone),
    and nothing a shared work tree's `.git/config` names — a file-system
    monitor, hooks, content filters — runs as the person sending.
  - Smaller: an import's stage is removed under its lock; a direct tool
    run ended at its output bound ends what it started; every temporary
    stage is swept when xbind starts.
- **Imported tiles: a tile whose code comes from a git repository**
  (D288, [imported-tiles.md](/docs/imported-tiles.md)). `POST
  /api/xbin/imports {source, path?, owner?, follow?, policy?, dryRun?}`
  imports a repository, or one folder of it (`github.com/acme/tiles/calendar`,
  `…@v1.2.0`, a git address, a browser address), as a tile whose `main` is
  pinned to a checkpoint xbind made from one commit; the tile's directory
  stays empty, and the repository stays the source of truth. `GET
  /api/xbin/imports/resolve?source=` says what a source is before anything
  is made; `GET /api/xbin/imports[?tile=]` lists the imported tiles a
  caller may read ([protocol/imports.md](/docs/protocol/imports.md)). An
  `xbin.json` or `index.html` must be at the folder, not at the
  repository's root; a tile with a backend needs `--isolate`; a refused
  import leaves nothing behind. The existing one-time clone (`POST
  /git/import`, the Tile Manager's "from git") is unchanged.
  **The lock:** on an imported tile nobody — tile managers and workspace
  admins included — deploys other code onto `main` or moves the primary:
  `deploy`, `promote`, `rollback`, reload now, live reload onto `main`,
  `primary` and `protect` answer 409 with the new `refusal: "imported"`
  (also on their `can` entries in `GET /deployments`). Restart, the tile's
  other deployments, its data and settings are as before.
  **Additive, for every tile:** the deployment record takes an `import`
  field (no schema change: an xbind that predates it keeps the field and
  treats the tile as one with a pinned `main`); the deploy log a `how` and
  a `feed` of `import`; `GET /components` entries an `import` object;
  `GET /deployments` an `import` field and `refusal` beside a `can`'s
  `why`; `/ws/events` an `imports` event type. **Code API:** `GET
  /code/tree` and `GET /code/file` gain `readonly` beside `writable:
  false` — the word for why (`access`, `path`, `sealed`, `binary`,
  `notfile`, `imported`); on an imported tile whose directory was never
  filled they read the commit `main` runs, and `PUT /code/file` there is
  409 `imported`. A clone of such a tile is refused (there is nothing in
  the workspace to copy).
- **Imported tiles stay up to date** (D289, [imported-tiles.md
  §Updates](/docs/imported-tiles.md#updates)). xbind asks each imported
  tile's repository once a day — at a time of the tile's own — what it
  publishes, and installs a newer version once this workspace has seen it
  for the tile's **wait** (one day by default, D294 — a tile or the
  workspace sets `0s` for at once; counted from the first sight, never from
  the commit's own date; the version an import or a follow brings in never
  waits), and only while the repository still publishes it. A version that fails, or would switch the partition mode,
  or uses what doesn't exist here, waits for a tile manager; mode
  **notify** tells the managers and installs nothing. An import with no
  `@ref` now follows the repository's **release tags** when it has any for
  that folder (`calendar-v1.2.0`, `tiles/calendar/v1.2.0`, `calendar@1.2.0`
  or the repository's own `v1.2.0`), else its default branch; `@calendar-v*`
  names a prefix. **New routes** ([protocol/imports.md](/docs/protocol/imports.md)):
  `POST /api/xbin/imports/check {tile, install?}` (write access; a person's
  workspace agent may call it, and it only looks), `/imports/update {tile,
  to?, expect?}` (Update now, or roll back to a version the tile ran, which
  holds updates there; any other commit is refused), `/imports/fetch {tile,
  commit}` (a version's checkpoint, for the diff), `/imports/settings
  {tile, policy?, follow?, hold?}` and `/imports/detach {tile}` (stop
  following) — the last four a tile manager's, in their own session. The
  workspace's defaults are `imports: {mode, wait, every}` of `GET/PUT
  /workspace-settings`. **Additive:** `GET /imports` items gain `next` and
  `installing`; the deploy log's import entries `import: {commit, tag?,
  subject?}`, the version each install installed — every install has one,
  also of a version whose files main already ran (it builds and restarts
  nothing), and two versions with the same files are each named by their
  own; `GET /alerts` the kinds `import-update`, `import-review`,
  `import-failed`, `import-unreachable` for the tile's managers (and one
  push notice each, kinds `tile.import-…`); the `imports` event the ops
  `checked`, `available`, `installing`, `updated`, `failed`, `review`,
  `held`, `resumed`, `settings`, `detached`; `GET /tile-status` an `import`
  object. `GET /components/<path>` and `GET /components` now give an
  imported tile's `import` only to whoever may read the tile, and its
  `update`/`held` only to its writers. **`bx import`** imports a source
  (`bx import github.com/acme/tiles/calendar`, asking first), and `ls`,
  `status`, `check`, `update [--to]`, `hold`, `resume`, `set`, `detach` and
  `attach` act on an imported tile; `bx ls` and `bx status` say what an
  imported tile runs ([bx.md](/docs/bx.md)). Without isolation, a tool xbind
  runs on a cancel or deadline is now ended with everything it started.
- **Workspace agent: imported tiles as plan lines** (D291). Three new line
  kinds — `tile.import {source, name?, owner?, follow?}` (a plan's line),
  `import.update {tile, to?}` and `import.settings {tile, mode?, wait?,
  follow?, hold?}` — applied as the approving person through `POST
  /imports`, `/imports/update` and `/imports/settings`. xbind writes each
  line from its arguments and its own records, **without contacting the
  repository**; an import line always says it runs outside code (`CODE:
  …`) in the item's new `notes` and **starts ticked** like any line (D294:
  a change set item's `notes` are xbind's words in a warning's form that
  leave the line ticked; `warnings` still untick; the Go SDK's
  `ChangeSetItem` gains `Notes`; a chosen line that carries notes is
  applied only when the approve's `knows` names `"notes"` — the web's
  review and the app send it — so a client that doesn't show them never
  applies it); applied, an import or follow line must end on the
  repository it showed (`exact`: a repository that moved since, or a host
  that names one on another host, fails the line and nothing is made); a later line of the same plan may not name the imported tile
  ("import it first; plan the rest once it is there"); updates and
  settings are a tile manager's. They are newer kinds: an approve applies
  them only when its `knows` names them (`tile.import`, `import.update`,
  `import.settings`). The agent looks at a repository only through the web
  read (`repo_look`, offered where the web is on) and asks what it
  publishes with `import_check`, which never installs
  ([protocol/delegation.md §An imported tile's lines](/docs/protocol/delegation.md),
  [workspace-agent.md](/docs/workspace-agent.md#imported-tiles)).
- **Workspace agent: following a repository, stopping, and what needs
  updating** (D291). Two more line kinds: `import.attach {tile, source,
  follow?}` makes a tile that exists follow a repository (noted `CODE:`,
  starts ticked; applied as `POST /imports/attach`'s dry run and then
  the act naming the `checkpoint` and `seq` it answered, both as the
  approver, so a protected `main` takes it and a repository that moved in
  between changes nothing) and `import.detach {tile}` makes an imported
  tile stop following (`POST /imports/detach`); both are a tile manager's
  and newer kinds an approve names in `knows`. `GET /delegate/updates`
  gains `imports` rows — the person's imported tiles they may write whose
  updates need someone, each with the line xbind names (`line`: an
  `import.update`, or an `import.settings` that resumes held updates) or a
  `check` — and `GET /delegate/tile` gains `import`. A line's source is
  now read as xbind reads it everywhere (canonical spec, its refusals),
  and the line and the call come from that one reading: the host first and
  in full (`evil.example:acme/x (over ssh, as user github.com)`), a source
  still holding an `@` blocked; with no `@ref` it says "it follows the
  repository's version tags, or its default branch when it has none". A
  settings line that may install a version at once (resuming, `notify` to
  `auto`, a shorter wait) is noted `CODE:` with that version, and starts
  ticked (D294). Additive: an older client reads
  the rows as unknown fields and the kinds as lines it can't tick
  ([protocol/delegation.md §Updates](/docs/protocol/delegation.md)).
- **`bx import upstream`** (D292). In an imported tile's work tree, it
  sends the commits made since the imported version to the tile's
  repository as a branch (`xbin/<tile>`, or `--branch`; to `--to` another
  address, such as your ssh address or a fork), with your own git and
  credentials, and prints where to open the pull request on github.com,
  GitLab and Gitea/Forgejo hosts. The commits are replayed onto the
  repository's commit the import names, under its folder, with authors,
  dates and messages kept; a history with merges goes as one commit.
  `--patch` writes the series instead, `--dry-run` changes nothing; it
  never forces a push, and asks before pushing (or needs `--yes`); `--squash`
  sends one commit. With `--new-folder <folder> --to <address> [--onto
  <branch>]`, a tile that isn't imported sends its whole history as a new
  folder of that repository (a monorepo's `tiles/calendar`), and is told the
  next steps: merge, tag a release, `bx import attach`. xbind is not involved
  ([bx.md](/docs/bx.md#notes-per-command)).
- **Changing an imported tile, and making an existing tile one** (D292,
  [imported-tiles.md](/docs/imported-tiles.md#changing-an-imported-tile)).
  **The editable deployment:** `POST /deployments/add` that reads the work
  tree (`bx deployment add dev --attach`) on an imported tile whose folder
  was never filled now fills it first — the files of the version `main`
  runs, as a git repository whose newest commit is that version's import
  commit — records `import.seeded`, and then adds the deployment; before,
  it answered 409. A dry run carries the new `impact.fills` and writes
  nothing; a folder that holds somebody's files answers 409 with the new
  `refusal: "not-empty"`, naming them. **`import/main`:** an imported
  tile's checkpoint remote also serves the version `main` runs as
  `refs/heads/import/main`, with the import's earlier versions behind it,
  so `git fetch xbin-deploy && git merge import/main` brings a newer
  version into the work tree. Sessions of a tile with a deployment record
  now get a second fetch refspec for it
  (`+refs/heads/import/*:refs/import/*`, `GIT_CONFIG_COUNT` 5 instead of
  4); on a tile that isn't imported it matches nothing. **`POST
  /api/xbin/imports/attach {tile, source, follow?, policy?, dryRun?,
  expect?, seq?}`** makes an existing tile follow a repository in place
  (tile managers, in their own session): the dry run says whether the
  repository's version is identical to what `main` runs (`same`, `changed`);
  the act deploys it, and the tile becomes an imported one only when that
  deploy goes through — a deploy that fails leaves it exactly as it was.
  The tile's own files are kept (`import.seeded` with an empty `commit`).
  **`GET /api/xbin/imports`** items gain `workTree` for a caller who may
  write the tile (`{seeded, adopted?}`; with `?tile=` also `linked`,
  `base`, `ahead`, `behind`, `dirty`, computed on request). **Stop
  following** fills a never-filled folder first, so the tile it leaves has
  files. `GET /deployments/log?id=` answers for the deploy of an attach on
  a tile without deployments. Additive, except the 409 that became a fill
  ([protocol/imports.md](/docs/protocol/imports.md),
  [protocol/deployments.md](/docs/protocol/deployments.md)).
- **Base image: OpenSSH 10.6p2, for post-quantum ssh keys** (D296). `ssh`,
  `scp`, `sftp`, `ssh-add`, `ssh-agent`, `ssh-keygen` and `ssh-keyscan` in
  terminals, agent sessions, backends and the sandboxes xbind runs git in
  are OpenSSH 10.6p2 (Ubuntu 26.04's own is 10.2p1, and no Ubuntu package
  has 10.6 yet). It knows the hybrid post-quantum key type
  `ssh-mldsa44-ed25519` (`ssh-keygen -t mldsa44-ed25519`), which a host
  accepts only once its own ssh server knows it (none of the big git hosts
  does yet). It reads the same
  `/etc/ssh/ssh_config`, and `/usr/bin/ssh` and its siblings lead to the
  new programs, so git and every `PATH` find 10.6; Ubuntu's copies are
  kept in `/usr/lib/openssh/distrib/`. Two things Ubuntu's patched build
  allowed are refused, as upstream OpenSSH refuses them: Debian's own
  options (`GSSAPIKeyExchange` and its kin: "Bad configuration option"),
  and a `~/.ssh/config` its group may write ("Bad owner or permissions":
  `chmod 600 ~/.ssh/config`). Host-based login (`ssh-keysign`) is not
  included. Terminals and agent sessions pick it up on their next base
  update.

## 2026-12-06

- **Imported tiles in the shell and the tile window** (D290, D292,
  [imported-tiles.md](/docs/imported-tiles.md)). Create a new tile →
  Import from git imports a repository or a folder of one in one act; the
  Deploy panel's Source section, its acts and the status bar's chip follow
  the tile's `imports` events; **Follow a git repository…** (Deploy →
  tile-wide, tile managers) makes an existing tile follow one; an editable
  deployment's row says how its files stand to the import, with the git
  commands to copy. `GET /api/xbin/imports/resolve` now also answers
  `tagPrefix`, the release tags' prefix (`calendar-` of `calendar-v1.2.0`;
  `""` for the repository's own or none), whatever the source follows, and
  `POST /api/xbin/imports/attach` takes `commit` (the dry run's
  `version.commit`): an act whose source names another version now is
  refused with 409 `moved`. Additive
  ([protocol/imports.md](/docs/protocol/imports.md)).
- **The tile window has an Assistant** (D287). A coding assistant beside
  the editor: **Assist** in the window's tool strip, **Assistant** in a
  file's head, or Ctrl/Cmd+L in the editor (which also adds the selection
  to the next message) opens it as a tab, split to the right of the pane
  in focus. It runs in the person's browser on the workspace's LLM
  connector — no key reaches the page — reads the tile's files (unsaved
  edits included) and **proposes** changes: each shows in the file's
  editor as chunks to accept or reject one by one or all at once, and its
  list in the panel says what the person decided. **Nothing is written
  before the person accepts**; accepted text is an ordinary, undoable edit
  that autosave saves. It runs no commands (the Agent tab's coding agents
  do). Ctrl/Cmd+K in the editor rewrites the selection (or writes at the
  cursor) from one instruction, streamed in as a pending change.
  **Who:** a person with terminal level on the tile, when agent sessions
  are offered the connector (`bx llm sessions agents=on`, the default) —
  whatever the people switch says; their calls are metered to them and
  the tile and held to the tile's orgs' model rules. A person who may only
  read the tile is served only when the people switch admits them
  directly, and the assistant then explains changes and proposes none.
  **What an admin sets:** an upstream and the default model on the LLM
  page (the assistant's model picker preselects the default), the agents
  switch, quotas. When the connector says no, the panel says why in plain
  words and what an admin changes. The conversation stays for the tab's
  life (sessionStorage), with the tab moved, closed and opened again, and
  with New chat the proposals still waiting keep their rows
  ([llm.md](/docs/llm.md) §The tile window's assistant,
  [frontend-kit.md](/docs/frontend-kit.md)). A deployment's frame
  (`<bx-frame src="apps/x+dev">`) now reads and edits its tile's files in
  its window, as a window showing a deployment does; before, its code
  tools found nothing. **Code API:** `GET /code/tree` gains `writable`
  (this caller could write files there now); additive
  ([code.md](/docs/protocol/code.md)).

- **The tile window edits files** (D286). A file's tab
  (`<bx-code-view>`, the same element and attributes) is now an editor,
  CodeMirror 6 on the workspace's theme, for a person with terminal level on
  the tile (the server's `writable`); anyone else sees it read-only, as
  before. It saves itself about a second after the last keystroke and at
  once on Ctrl/Cmd+S, blur, a tab switch and closing (the person's
  **Autosave** switch, the `editor` pref, turns that off); a file changed
  on disk meanwhile is never overwritten — both texts show as a diff with
  Keep mine and Take theirs; a file with nothing unsaved follows the disk.
  The gutter marks lines changed since the last commit, with a look back
  and **Revert this change**; autocomplete takes the language's
  completions and the words of the tile's open files; Files has **New
  file**. For shell code (the tile window's assistant): the window's open
  files are `/vendor/code-buffers.js` — `buffersFor(tile)` with
  `active()`, `open()`, `read(path, {proposed})`, `propose(path, text,
  {label})` (shown as chunks the person accepts or rejects; nothing is
  written before) and `on('change')`, and `setInlineProvider(fn)` behind
  Ctrl/Cmd+K; Ctrl/Cmd+L dispatches `bx-assist-open`
  ([frontend-kit.md](/docs/frontend-kit.md),
  [elements.md](/docs/elements.md)). CodeMirror is vendored under
  `/vendor/cm/` — each package's own ESM file, its imports rewritten to
  `/vendor/cm/` URLs: no build step, no import map. Saves are ordinary
  saves: live reload is unchanged. The app's Code tool stays read-only.

- **Code API: a tile's files are written from the tile window's editor**
  (D285). New: `PUT /api/xbin/code/file?component=<path>&file=<rel>`
  `{content, base}` → `{path, rev, size}`, for a person (their own
  session, app or device, or the owner token) with **terminal** level on
  the tile the file lies in — whoever can change the tile's code in its
  terminal, and nobody else: never a tile's credential, a terminal's or
  agent session's token, view-as or a workspace agent. `base` is the rev
  last read: a file that changed since is `409 {refusal: "changed", rev}`;
  `base: ""` creates the file and its directories (`409 {refusal:
  "exists", rev}` over one). Written as sent (line endings kept), through
  a temporary file renamed over it, following no link; mode bits kept, a
  new file 0644. Refused: over 512 KiB (413), a NUL byte, a path under
  `.git`, `.xbin`, `node_modules` or `data`, a link, FIFO or directory at
  or on the way to the target, a tile deployment's checkpoint. A write is
  a save like any other: the tile reloads and its backend rebuilds (a
  failed build leaves the running backend serving), or, live reload
  paused, it counts as drift. `GET /code/file` gains, beside `content`,
  `rev` (the bytes' SHA-256; also the answer's strong ETag, and
  `If-None-Match` answers 304) and `writable` (this caller could write it
  now), and `&at=head` answers the file as committed at HEAD (`{path, at,
  content, rev}`, or `absent` / `norepo`), read by confined git. Existing
  members and answers are unchanged
  ([code.md](/docs/protocol/code.md)).

- **LLM connector: a person's call for a tile** (D287). A person's call
  with `X-XBin-LLM-Tile: <tile>` — the tile window's assistant sends it —
  is admitted when they have terminal level on that tile and agent
  sessions are offered the connector (`sessions.agents`), whatever the
  people switch says, and is then the tile's call for them: metered to
  the person and the tile, held to the tile's orgs' model rules (`GET
  /llm/v1/models` lists only what they allow; `GET /llm` answers
  `component`). Otherwise the header changes nothing — the people switch
  decides, the call is never metered to that tile — and the refusal says
  why the tile didn't admit it ([llm.md](/docs/llm.md) §Who may call,
  [protocol/llm.md](/docs/protocol/llm.md)).
- **Agent template: Settings › Recreate sandbox lets the project's owner
  pick the new sandbox's manager, image, size and network** — say, a bigger
  instance size. The form starts from the settings the sandbox has now and
  offers what the new-project wizard offers (each size said with its CPUs,
  memory and disk); change what you want and press Recreate sandbox once.
  It says first what happens to the old one: still there, it is left as it
  is (not deleted) and what was never pushed stays only there; gone, what
  was never pushed went with it. Settings › Status now shows the sandbox's
  settings, and a project keeps them: a later recreate without new settings
  (the API without `new`) makes the same again instead of the manager's
  defaults (a project from before this whose sandbox is already gone knows
  only its manager: pick the rest in the form). `GET /projects/{pid}/status`'s `sandbox`
  gains `provider`, `image`, `size`, `egress`; `POST
  /projects/{pid}/sandbox/recreate` refuses (400) a `new` image, size or
  egress its manager doesn't offer and answers `new`. A workspace that
  could not be made now shows on the web's Settings too, with Retry,
  Change settings… (the same form) and the provider's words behind
  Details (on the Activity tab too, those words now wrap instead of running
  off the side); the new-project wizard's sandbox step on the app gains the
  image and size pickers. Additive.
- **Agent template: pull requests from a project's tasks no longer name the
  task by its number.** A task's number is the project's own, and `#3` on
  GitHub (and the other providers) links to that repo's issue or pull request
  3 — an unrelated one. The pull request the platform opens is now titled with
  the task's title without a leading label (`#3 `, `3. `, `Task 3: `…), and a
  task title longer than 80 characters is shortened at a word with "…", no
  longer cut inside one. Its description, unless a person gives one, is what
  the branch's commits say — the only commit's message, or the subjects of
  several — then `Closes #12` for the issue the task was made from, as before;
  no more "Opened for task 3 of the project …". Task agents (the built-in
  agent and coding agents) are told that task numbers stay out of commit
  messages, pull requests and comments, and that their commit messages become
  the pull request's description; the coordinator, that a task's title becomes
  its pull request's title, so it is a plain summary of the change. A done
  task's follow-up form is titled `Follow-up: ‹title›` (was `Follow-up to #N:
  …`). Branch names are unchanged (`‹prefix›/‹n›-‹slug›`). An agent made from
  the template gets this when it takes the template's update; pull requests
  already open keep their title and description.
- **Agent template: a project whose sandbox could not be created says so in
  plain words, with Retry.** The project's note reads "couldn't create the
  project's workspace — the sandbox service is still starting up…" instead of
  the manager's raw error and a millisecond retry hint; the provider's own
  words ride in the event body's `detail` (shown behind a Details toggle on
  the Activity tab), in the job's `error` and in the server log.
  `GET /projects/{pid}/status` gains `workspace {failed, text, detail}` while
  the project has no sandbox and its sandbox job failed; Settings › Status
  shows it with Retry (on the app; on the web too, see above). Retry is `POST /projects/{pid}/sandbox/recreate`
  without `new`: for such a project it now queues the sandbox job again with
  the same settings and the same `clientId` (a create whose answer was lost is
  taken up, never made twice; `POST /projects/{pid}/warm` does the same) —
  before, it answered 409 "the project's sandbox is being made" because the
  settings it asked for were still waiting. That 409 now means only that the
  sandbox job is queued or at work. Additive.

- **Agent template: a task whose workspace has just become ready is no longer
  in Needs you.** Between its workspace turning ready and its first turn
  starting, a task's run is at rest with nothing to show, and the board put it
  in Needs you. It now stays in Working (state `working`) until its first turn
  ends; `preparing` (the workspace being made) is in Working too, not Queued.
  Real waits (a question, an approval, a sign-in, a failure, a block on a
  person) still derive `needs-you`.

- **Agent template: a project page says what its workspace is doing.**
  After a project was created the page showed nothing while its sandbox was
  made — often minutes — and then a task or a failure. `GET /projects/{pid}`
  now carries `workspace` (`state` pending / queued / creating / ready /
  failed, `since`, `step`, `waiting`), derived from the project's sandbox
  and repo jobs, and the page shows "creating the project workspace…
  3m 10s", then "workspace ready", with a placeholder card for the starter
  task in Queued until it is made. A new field: nothing to do.

- **Agent template: a task is woken by its CI result, and waits for it in
  the open.** A task whose turn ended while its pull request's checks run
  reads "awaiting CI" in the Pull request column, not Needs you (one its
  coordinator handed to you stays in Needs you), and the "stopped before
  finishing" check no longer flags an agent whose only open item is those
  checks. When they pass, a task at rest gets one input saying so, as it
  already gets the failing jobs and their logs when they fail; its brief
  tells it to end its turn once its work is pushed, not to wait for or
  poll the checks. Both inputs follow the project's `policy.ci.autoFix`
  ("Tell a task when its CI fails", on by default): off, the task gets
  neither and the events alone are written, as before.

- **Agent template: a finished task that delivers an answer settles itself
  to done.** The starter's first task (and any answer task, whoever
  created it) no longer waits in Needs you for a settle nobody could
  give: once its turn ends with an answer and its dream round is over it is
  `done`, with a line of what it delivered. Tasks with a pull request, a
  question or a block are untouched; `POST /runs/{id}/task/settle` still
  moves it anywhere. Nothing to do.
- **install.sh: an upgrade no longer walks the workspace.** In system mode
  the installer ran `chown -R xbin:xbin /opt/xbin` on every run, and the
  workspace is inside `/opt/xbin` by default: one metadata write per file,
  so an upgrade of a workspace with millions of files on a network
  filesystem took as long as the walk. The same walk gave every file a
  sandbox's own user held (a sub-uid's, in a terminal's layer) to the
  `xbin` user and dropped its setuid and setgid bits. The installer now
  hands over only what it wrote: `bin`, `rootfs` and `sdk`, and the prefix
  and workspace directories themselves. Under SELinux it relabels the same
  trees instead of the whole prefix. To do: nothing, unless you relied on
  an upgrade to take back files you had put in the workspace as root; hand
  those over yourself ([install.md](/docs/install.md)). Owners the old walk
  already changed are not restored.

## 2026-12-05

- app tunnel: the iroh sidecar is built with `pin-project-lite` 0.2.19 (its
  author withdrew 0.2.17 from crates.io; no advisory names it). Nothing to
  do: the sidecar is embedded in xbind.

- **Agent template: the page follows an un-shared conversation home even
  when it missed the event that said so.** A hosted conversation its host
  un-shares is back at the shared instance and moves on into its owner's
  own space at once. A page that read its view just before that move and
  connected its stream just after got 404 for a conversation that would
  never come back, retried for ever, and stayed where it was. The stream
  (`model/stream.js`) now says so once (`on.lost(run)`) when the run it
  follows answers 404, and the page reads the conversation again, which
  follows the move (`GET /moves/{id}`) or goes home. Instances made from
  the template get it when they take the template's update.

- **Plans: the person can change a binding's provider on the review**
  (D280). On the review of their own plan, a `binding.set` line that binds
  one provider tile to an http slot (declared, or still to be declared) —
  xbind marks it `pickable` — carries `Change…`: the tiles the slot could
  take instead, each as xbind would describe the line. The pick goes with
  Apply and the line is applied (or waits) as picked, under every rule a
  line of its kind has. New, all the person's own session's (403 to the
  agent, its conversation and its page): `GET
  /delegate/changesets/<id>/choices?n=<n>` → `{n, proposed, choices:
  [{provider, line, admin?, needsAdmin?, waits?, blocked?}], more?}` — the
  proposed tile first, then tiles the proposing conversation could name on
  a line that provide what the slot takes, at most 50; `POST
  …/describe {n, provider}` → `{n, provider, item, pin}`; and `…/approve`
  takes `picks: {"<n>": {provider, pin}}` — `409 {error, changed: [n]}`,
  nothing applied, where the picked line isn't as its pin, is blocked, or
  its tile is no longer a choice; `400` on a request from another person.
  A picked line's item carries `picked: true` and `proposed` (the agent's
  own arguments), its `args`, line, before/after, effects, warnings,
  `admin` and `wait` those of the binding as applied; the agent reads
  both, never the choices; the log row says `picked` and `proposed`
  ([protocol/delegation.md §The person's pick of a provider](/docs/protocol/delegation.md)).
  SDK: `ChangeSetItem` gains `Args`, `Picked`, `Proposed`. The workspace
  agent's update for the decided plan says, of a picked line, "Line 3 was
  applied with your person's change: … — you proposed apps/crm", and its
  card marks the line "changed by your person"; What my agent did says
  "you changed it". The iOS app has no picker: it shows and applies a plan
  as proposed, a picked line reads "changed on the web", and its sheet
  says "A binding can be changed on the web before you apply." where one
  could be. The welcome tile's "tile agents build" note says so (new
  workspaces; `bx builtin update scaffold:apps/welcome`). Not breaking:
  new routes and fields; a review from before it offers no `Change…`.
- **Shell: a tile the person's own Apply created opens on the screen**
  (D281; [workspace-agent.md §How approvals work](/docs/workspace-agent.md)).
  When the review of a plan applied in the shell closes, each tile its
  `tile.create` lines made opens on the screen in view, as a click on its
  sidebar row would — placed by a Tiled screen's layout, the tile in
  front on a phone — and the dock stays as it was; a "Create the tile" the
  person allowed on that page opens once the agent's call made it. Never
  for a line xbind applies later by itself, a set applied elsewhere, a
  tile already on the screen, or on `/xbin/agent`. xbin's dock says which
  with one composed event, `bx-agent-created {tiles: [path…]}`, which the
  shell (scaffold `shell/`: new workspaces, and shells that take the
  update — `bx builtin update scaffold:shell`) listens for; a shell from
  before it doesn't listen, and nothing opens.
- **Plans: a tile that uses other tiles is one review** (D279). A plan's
  `binding.set` of a slot its tile has not declared yet — a tile the plan
  creates, or one it starts a tile agent in, after that `agent.start`
  line — to a tile that provides exactly one http service now **waits**
  instead of being blocked: approved on the plan's review, xbind applies
  it by itself, as the person, once the tile's manifest declares that slot
  as an http slot (of no service, or of the provider's), and never
  otherwise. It is the mirror of D243's provide wait: the item's `wait`
  carries `on: "slot"` and is pinned to the provider's one http provide —
  its service and role — as it stood (`wait: {on, component, slot, tile,
  kind, service, role}`); the role stays the binding's limit
  (`bindingCaps`). xbind's words: "applies once apps/bot declares the slot
  crm; nothing is bound until then", `afterText` "apps/crm, once apps/bot
  declares crm"; a held line says why ("apps/bot declares crm as a net
  slot: …"); a lapsed one "apps/bot did not declare the slot crm within 24
  hours …". What can't wait for its slot (a provider with no or several
  http provides, both ends unbuilt, by instance, the LLM connector) is
  blocked with words that say to propose it again
  ([protocol/delegation.md §Lines that wait](/docs/protocol/delegation.md)).
  **For tile authors:** a slot a plan binds ahead is named in your brief —
  declare it exactly as an http slot under `interfaces`
  ([workspace-agent.md §For tile authors](/docs/workspace-agent.md)). Not
  breaking: `on` is a new field, absent on a provide wait (on disk and on
  the wire as before); a page or app from before it words a slot wait with
  the old sentence ("once apps/crm provides crm").
- **Plans: an admin's own binding may wait too** (D279). A waiting line —
  either kind — is no longer only a binding between the person's own
  tiles: one that takes an admin's rights waits for a person who can apply
  it themselves (a workspace admin, an org admin within their allowance),
  so an admin's agent-made tile can be wired ahead to a tile the admin made
  by hand (which is the workspace's). It is `admin`, approved with the
  plan's recent sign-in, and its `effects` add "it is applied as you, with
  an admin's rights, only if you still have them then": when it binds, the
  handler's check runs with the person's rights then, and someone who is
  no longer an admin gets nothing bound. Anyone else's such line stays
  blocked — "…only a binding you can apply yourself may wait for a tile to
  be built. Propose it again, in a plan of its own, once …" (the words were
  "…only a binding between your own tiles may wait…") — and no line of a
  request to the admins ever waits.
- **A plan's review: an admin's binding starts ticked** (D279). On a
  person's own plan an admin's `binding.set` or `binding.remove` line
  without a warning now starts ticked, like any line, keeping its `admin`
  tag and "An admin change — applied as you." — Apply's recent sign-in is
  the consent, so a plan that wires its tiles is one click. Warned lines,
  and an admin's grant, org share, limit, access and builtin update, still
  start unticked (`/vendor/agent-plan-words.js`: `planTicks`,
  `ADMIN_TICKED`; the iOS app the same). A waiting line's words say
  "declares" for both kinds ("xbin applies it by itself once the tile
  declares what you approved"), and a slot wait's "Waiting: …" row and card
  "xbin applies it once apps/bot declares the slot crm" (`waitWhat`).
- **The workspace agent proposes a tile that uses other tiles as one plan**
  (D279; the agent template). Its tool and prompt say to bind the slots a
  tile's coding agent is still to add in the same plan, after its start — an
  http interface slot for each tile it must call, the binding being the call
  grant (`grant.add` only for a target that provides no interface, in a
  later plan). Filing a plan, it first asks xbind's dry run which lines are
  slot waits, and the brief of the start in that tile gains, before xbin's
  standing lines, "Add to "interfaces" in this tile's xbin.json, exactly so
  and keeping what is there: "crm": {"kind": "http"} — these are the slots
  your person's plan binds.
  xbin binds each one they approved by itself once the manifest declares it
  exactly so; until a slot is bound, calls through it fail: show that on the
  page instead of crashing." A plan whose dry run has a line xbind can't
  apply is no longer filed: the agent reads xbind's description and mends
  it. The SDK's `ChangeSetWait` gains `On`, `Component` and `Slot`.

## 2026-12-01

- **The iOS app: on a phone, a native tile's screen with a ⋯ of its own
  keeps its title** (D275). Beside the way back, the workspace switcher,
  the screen's own button and the workspace agent's, the tile's ⋯ (Reload,
  Open as web page, Sessions & tools, New session…) next to the screen's
  own ⋯ left a phone's bar no room, and the bar dropped the title — the
  agent template's conversation list showed no "Agent" since the workspace
  agent's button came (D233). On a phone (a compact width) those four items
  now go at the end of the tile's first screen's ⋯, as a section of their
  own, and the bar has one ⋯; a screen without a ⋯ of its own (the native
  counter), an iPad and the web view keep the tile's ⋯ as before. Nothing
  changes for tiles.
- **The iOS app: at the accessibility text sizes the workspace agent's
  approval sheets are a page on an iPad** (D275). The default card left a
  band of two or three lines between the sheet's trusted bar and its
  buttons, both grown with the text, to read a request through. Below those
  sizes, and on a phone, the sheets are as before.
- **The iOS app: on a phone, a coding-agent session keeps the workspace
  agent's button in its bar** (D275, D233). The bar of a tile's sessions
  screen on an agent tab — the switcher, the way back, the session's model
  and mode button and its ⋯ — had no room left for the workspace agent's
  button, and the system tucked it into its own overflow ⋯. The agent's
  button now stays longest (then the way back): the session's model and
  mode button and its ⋯ (Full screen, Terminal on this tile, End session)
  go into the overflow ⋯ instead, one tap further. Where the bar has room
  (an iPad, a terminal tab) nothing changes.
- **The iOS app: after a device is removed from a workspace, signing in
  again works at once** (D275). Back in front, the app's requests each
  asked to sign in with the removed device — four or five refused attempts
  together, which xbind's sign-in throttle counts against the address: at
  five, the person's own password, typed into "Sign in again" within 30 s,
  was refused as "too many attempts". The app now asks once and takes the
  answer for the rest; enrolling again signs in as before.
- **The iOS app: on a closed iPhone Duo a swipe from the screen's right
  edge goes forward again** (D275), to the tile a swipe back left aside.
  The system's vertical bar sits between the panels and that edge, and a
  swipe that began over it was refused. Elsewhere nothing changes.
- **First run: a username, Generate for the vault's passphrase, and a
  language model on a page of its own; nothing opens by itself** (D276;
  [auth.md §Owner login mechanics](/docs/auth.md#owner-login-mechanics),
  [llm.md](/docs/llm.md#setting-it-up-admins),
  [protocol/users.md](/docs/protocol/users.md#first-run)). The sheet the
  login URL opens on a new workspace asks for a **username** (it starts
  as `admin`, selected) and a password — no "Your name" and no sign-in
  name made from it any more; the account is called by its id — and,
  where the vault is unconfigured, its passphrase, which **Generate** now
  makes (five groups of four letters and digits that read one way, about
  99 bits), shown in clear text with **Copy** beside it. When no model is
  in force — no admin's provider and none from the host's file
  (`XBIN_LLM_CONFIG`: a hosted workspace starts with one, and never sees
  this page) — a second page, **Connect a language model**, connects one:
  OpenAI, OpenRouter or any OpenAI-compatible base URL, its API key (kept
  in the vault), then the default model, one preselected; a refused key,
  an address that answers nothing or an empty model list is said in place.
  It has no skip, and that browser owes it until it is done: a reload
  brings it back for that account (xbind gates nothing: a workspace
  without a model works as before). Then, with a model in force, the
  person's workspace agent is turned on (the host's `workspaceAgent`
  still decides where it says so) and the workspace opens — with the dock
  closed. "Not now — set up by hand" and the shell's *Secure this
  workspace* card are gone; the sheet's directions name the admin
  console's real places (user management → sign-in; vault). No route
  changed. A shell from before this mounts the new sheet; only a reload
  during its second page doesn't bring that page back. On a phone's
  browser the sheet fills the screen above the keyboard (16 px fields,
  44 px targets), and **add a device** then offers **Open the xbin app on
  this phone** — the enroll link, one tap ([auth.md](/docs/auth.md)).
- **A new workspace's first screen: Tiled, the welcome tile alone** (D277;
  [overview/04-frontend.md](/docs/overview/04-frontend.md#the-shell-chrome-is-just-components)).
  `xbind init`'s root page seeds `apps/welcome` alone, and
  `<bx-shell seed-mode="tiled">` makes the seeded screen Tiled; the Tile
  Manager, API docs and admin console are in the sidebar and in **Open
  tile**. `seed-mode` takes any layout mode (`canvas`, `fixed`, `doc`,
  `tiled`); a root page without it seeds as before (Canvas, two per row),
  and a workspace default screen still wins. Only a person with no saved
  layout is seeded, so no existing screen changes (`bx builtin update
  scaffold:root` brings the new seed to people who haven't opened the
  workspace yet). On a phone, a Tiled screen now keeps the tile shown while
  that tile's own window — its terminal, a link to one of its sessions —
  is in front; it switched to the screen's first tile, hiding the window
  just opened.
- **Tile → shell: `xbin:open-agent` opens the person's workspace agent**
  (D278; [protocol.md](/docs/protocol.md) §Tile ↔ shell messaging). A
  tile's page can offer "Open my workspace agent": the message (no
  payload) asks the shell to do what the top bar's workspace agent chip
  does — the dock, its set-up steps for an admin before workspace agents
  are set up, nothing where the person has no chip — about nothing (the
  asking tile isn't offered as the message's subject). It carries no text,
  grants nothing and only opens; `<bx-frame>` passes it on (as
  `bx-open-agent {from}`) only on the person's own click or key in that
  tile and at most once a second. No answer; a shell from before today and
  the xbin app ignore it, so say the other ways in beside the control (the
  chip, Ctrl+J / ⌘J).
- **The welcome tile is rewritten** (D278; new workspaces — an existing
  one keeps its own until `bx builtin update scaffold:apps/welcome`): a
  short tour of the controls in twelve scenes, played once on an
  abstract workspace drawn in the theme's tokens. It starts on an empty
  screen: the workspace agent's chip, asking for an outcome, and the one
  plan that makes the tile, reviewed in xbin's own dialog (every line in
  xbind's words, ticked, Apply) that closes itself; the new tile opens on
  the screen and builds itself part by part as a tile agent would write
  it, and half-way through the person adds the CRM's address and API key
  in the tile's own Configure tab and the numbers come in; only then does
  Open show the tile agent's session, as it finishes the page. A second
  tile uses the first: wbr-bot, a weekly business review PDF sent to
  Slack every Monday — its plan binds its crm slot to new-users and its
  slack slot to the person's own slack-bridge ahead, xbin applies those
  bindings once the tile declares the slots, and Send now shows the data
  pulled from new-users and pushed through slack-bridge, on the tile's own
  schedule. Then right-click menus and the layout. Step markers (on a
  phone two rows of six), pause and replay, stills under reduced motion
  and a phone's own drawing; nothing around the stage moves while it
  plays; its end frame offers "Open my workspace agent". Then the working parts, now led by a **Workspace
  agent** note, each with a small picture that moves only under the
  pointer or focus, and the mental model below. Every note id and deep
  link (`#storage/kv`) is unchanged; the heading "the mental model" stays.
  [design.md](/docs/design.md) says why this tile alone animates, and that
  no other tile takes it as licence.
  On a phone's browser the page also says how to go on to the xbin app:
  settings, add a device, "Open the xbin app on this phone" (the app itself
  never shows that line).
- **Shell, on a phone: the workspace agent's dock no longer covers the
  top bar.** It filled the whole page with no × and hid the chip that
  closes it; it now fills the space under the top bar and the screen
  tabs, and the agent's button closes it again (scaffold `shell/`).

## 2026-11-30

- **The iOS app: the iPhone Duo's vertical bar is in every build made with
  an Xcode that has the iOS 27.1 SDK or later** (D275). The Duo code (D200:
  the bar's controls down the screen's side, the two panes either side of
  the hinge, a `split` and the workspace agent's pane there, the terminal on
  a folded Duo) was compiled only when a build asked for it, and every
  TestFlight build so far was made with Xcode 27.0 — so on a Duo those
  builds left the bar to the system. Now the code follows the SDK the app
  is built against, with no setting, and the build scripts use the newest
  release Xcode installed, so the first TestFlight build made with Xcode
  27.2 has it. Checked screen by screen on the Duo simulator: with the
  keyboard up the vertical bar keeps the workspace agent's button (and then
  Back) while the rest folds into its ⋯, and a screen's Edit and Done are
  glyphs there. On every device, a screen a native tile pushes (a `split`'s
  detail, a `nav`'s next screen) or a tile's `xbin.window` now keeps the
  workspace agent's button beside its Back, and the workspace switcher where
  the bar has room for it (a Duo's vertical bar, an iPad): a phone's top bar
  keeps the screen's title instead. Nothing changes for tiles; an older
  build on a Duo behaves as before.
- **Stopping xbind: a backend's files stay up while it saves; the unit
  stops xbind first** (D274;
  [isolation.md](/docs/isolation.md#the-backend-sandbox-runtime-plane),
  [resources.md](/docs/resources.md#encryption-at-rest)). A stop
  (`systemctl stop`/`restart`, an upgrade) sent SIGTERM to every process
  of xbind's unit at the same instant, the FUSE servers under each
  sandbox included: a backend's `/` (fuse-overlayfs) was gone a few
  milliseconds into its own SIGTERM — a file it had not read yet, a
  write outside its resource dirs failed with "transport endpoint is not
  connected" — and an encrypted resource ended with it when xbind had a
  file of it open at that moment (a backup reading it), so a save into
  it failed the same way. Both servers now ignore the stop signal; xbind
  ends them after the sandboxes that use them, and a volume's server ends
  with xbind if xbind dies. The unit the installer writes adds
  `KillMode=mixed` and `TimeoutStopSec=90`: SIGTERM to xbind alone, which
  stops backends (5 s each), tile sandboxes and VMs, terminals (now every
  terminal is hung up and waited for, 5 s, not only those on encrypted
  homes), homes and volumes in order, then SIGKILL to what is left. An
  upgrade's stop sends SIGTERM to xbind first, also under the old unit. A
  unit of your own: add those two lines ([install.md](/docs/install.md)).
  A backend that saves on SIGTERM keeps what it saves within its 5 s,
  encrypted or not; on an xbind crash under `mixed`, what is left is
  killed at once.
- **Encrypted homes: stopping xbind no longer loses what a terminal
  writes on its way out** (D273;
  [isolation.md](/docs/isolation.md#your-home-and-what-the-host-sees)).
  systemd's stop sends SIGTERM to every process of xbind's unit, and an
  encrypted home's server (its hold and gocryptfs) ended at that signal —
  before xbind had ended anything — so in every terminal open at a
  restart or an upgrade a shell's history, and whatever a program saved
  on its way out, failed with "Transport endpoint is not connected". The
  server now ignores SIGTERM, SIGINT and SIGHUP (xbind ends it), and
  xbind's stop hangs up the terminals on encrypted homes — up to 5 s —
  before it ends the homes; agent sessions go with xbind as before.
  Written down now: what a home keeps when its server ends, by a stop or
  a crash — every `write` that returned; not a write still under way, nor
  a change to a shared mapping (`mmap`) that was not `msync`'d, which an
  unencrypted home's page cache kept.
- **Workspace agent: xbin's standing lines no longer push a brief past
  what fits** (D270; [protocol/delegation.md](/docs/protocol/delegation.md)).
  Every brief ends with the same four lines of xbin's, and drawn as part
  of the text they took a short brief past a row's 12 lines: Waiting for
  you asked for Show all again. Where xbind recognised the lines at a
  brief's end it now says where they are — `briefStanding: {at, len}`
  (UTF-8 bytes of `prompt`: the blank line and the lines from `at` on, the
  text above them before it) beside `briefBy` on a start's
  `preview.session`, a plan line's `start` and a start's dry run, for a
  brief labelled `agent+xbin` and xbind's own update brief. xbin's chrome
  draws the text above them in the brief's box — measured against the
  row, clipped and shown whole as before — and the lines as one closed
  element under it, **+ xbin's standing lines**, which opens to show them:
  on a row of Waiting for you, the approval sheet and a plan's start line.
  The approval says the brief's whole length once the text above was all
  on screen with the element drawn. Only by xbind's mark: a text that
  merely looks like the lines stays in the box. A client that doesn't
  know the field draws the whole brief as before. The xbin app draws the
  same element on its sheet, a Needs you row and a plan's start line, and
  its row's fit (6 lines, 400 characters) counts only the text above it.
- workspace agent: **What my agent did** says what each decision of yours
  was. It said "You allowed a request" for every decision it had no words
  for: a plan's lines you asked an admin to apply ("You asked an admin to
  apply lines of your plan"), took back from them ("You took back what you
  asked of the admins"), a standing approval you gave ("You gave your agent
  a standing approval") and a start you tried again ("You tried a start
  again"); an admin's Decline of another person's admin changes now names
  whose they were, and a decision of a newer xbin is "You made a decision"
  with its name — never an Allow. The xbin app's log says the same.
- bx-frame: a tile's window opens again on the tab you left in view, also
  when that tab's session took longer than a moment to start (an isolated
  sandbox, a busy machine). The window's saved state named the tab only
  once its session existed, and was saved before that: the next visit
  opened on the tab before it. It is saved again when a tab gets its
  session.
- bx-frame: a terminal window open on its launcher is no longer closed by a
  listing of the tile's sessions that arrives while a start there asks for
  its home (the start then went into a closed window: no terminal, no
  session) — or by any listing of a tile with no sessions; only the last
  tab's session ending closes it (a file tab still keeps it open).
- agent sessions: **A resume says when it can't work** (D271;
  [protocol/agents.md](/docs/protocol/agents.md)). A coding agent reopens a
  session from its own copy of the conversation in the home it ran on
  (Claude Code `~/.claude/projects`, Codex `~/.codex/sessions`), never from
  xbin's transcript — and v0.3.86 gave every person a new, empty, encrypted
  home. `GET /api/xbin/agent/history` rows and `…/events`' `meta` gain
  `resumeGone`: why a resume would find nothing now (the unencrypted home a
  new, encrypted one replaced, or this start would replace; the encrypted
  one while encrypting homes is switched off; your own home on a tile you
  don't trust now). `POST /term/sessions {resume}` of such an entry is
  `409` with those words — a workspace agent's start of one too, before
  anything is put in front of you — and a restart starts fresh instead.
  Where xbind can't tell, a failed `session/load` ends the session in
  `error` saying the agent couldn't reopen the conversation (sdk/acp
  `ErrNotReopened`). The compact read's ended ids (`GET
  /term/sessions?compact=1&ids=`): a session that ended since xbind started
  without leaving a transcript (a failed start or resume) is `endedBy:
  "exit"` with `ended` and `last` (the line it ended on), no longer
  `restart`. Open agent conversations are saved first at shutdown. The
  xbin app's agent screen no longer offers such a session to resume: its
  row says xbind's words, and a refused resume shows them.
- workspace agent: `tile_agent_result` reads a tile agent's report past the
  screenshots in its log (a page holding pictures no longer fails with
  "unexpected EOF"); a report that can't be read says why, with xbin's
  status, code and words; and an ended tile agent is offered to be
  continued only where xbin's record says a resume can find it — one an
  xbin restart stopped with no transcript, or whose home was replaced, is
  said not to be continuable: brief a new one.
- sdk/acp/acptest: `shots N` — a scripted agent that takes N screenshots
  and looks at each (an image content block, as claude-agent-acp answers a
  Read of a PNG).
- **Previews wait their turn** (D270; [protocol/preview.md](/docs/protocol/preview.md#a-busy-workspace-the-line)).
  A render past the running limits (one per person, two per workspace) is
  no longer refused: `POST /api/xbin/preview` answers once its page is
  drawn, and when a slot frees the next render goes round-robin across the
  people who wait. 429 now means the line was full — 8 of a person's and 16
  in all (`XBIN_PREVIEW_QUEUE_PER_USER`, `XBIN_PREVIEW_QUEUE_TOTAL`), one
  answer for both, `Retry-After: 10` — or the render waited its whole
  bound, a minute (`queueWaitMs`), and the error says how many were still
  ahead (`Retry-After: 30`). A caller that goes away leaves the line. `GET
  /api/xbin/preview` adds `queuePerUser`, `queueTotal`, `queueWaitMs`, and
  for an admin `waiting`. `bx preview` waits with it, and the workspace
  agent's `preview` tool answers with the page; several at once are fine.
- docs: [theme-tokens.md](/docs/theme-tokens.md) lists every `--bx-*`
  custom property `/vendor/theme.css` defines — its value in Night, in Day
  and in the sheet's other blocks (not opted in, comfortable density, more
  contrast, reduced motion) and the sheet's comment beside it — generated
  from the sheet, so a name that isn't there is not a token. `GET
  /api/xbin/docs/search` matches a custom property's name (`--bx-info`,
  `var(--bx-info)`, a bare `bx-info`) as one token: the table row that
  defines it first, its snippet that row, then sections that name it
  exactly, then longer names it begins (`--bx-info-bg`) and, for a defined
  name, prose that shortens it; a name nothing defines finds nothing.
  Ordinary words rank as before.
- **Workspace agent: research in groups, eight at once** (D270). The new
  tool `research_tiles` asks one research question of a list of tiles
  (16 at most): each tile gets its own read-only research sub-agent, as
  `research` would start it, side by side, and the answers come back per
  tile in one result — each cut to its share, `subagent_result` reading the
  rest; a tile that can't be researched is named with why. Eight research
  sub-agents of a session run at once (three before, and in fact one model
  call at a time: a person's partition left its sub-agents one call), up to
  16 more wait their turn instead of being refused. Their model calls go
  through the LLM connector as before, within its per-person concurrency
  (16 by default) and quotas.
- **Workspace agent: xbin's standing lines end every brief** (D270): no
  test or fixture data in the tile's live data (a copy, or a [deployment of
  the tile](/docs/tile-deployments.md)), no restart of the live backend
  unless the task needs it (said in the report), and a last line that sums
  up what was done and what is left. The SDK's `xbin.BriefStanding` holds
  them word for word; a brief sent as text that ends with them is labelled
  `briefBy: "agent+xbin"` on the start's request, its dry run and a plan's
  line, xbind's own update brief ends with them, and a brief that carries
  their first line anywhere else is refused (400). `tile_agent_brief`'s
  answer now opens with a start that would begin signed out, and
  `tile_agent_start`'s says to make starts filed in one turn one plan.

- **Workspace agent: tell your agent what to change, and decide several at
  once** (D269). Beside Deny — on the approval sheet, a row of Waiting for
  you and a plan's or admin changes' review — **Ask for changes…** opens
  "What should change?" and **Deny and tell my agent** (**Reject and tell
  my agent**): the denial carries your words to your agent. In Waiting for
  you, every row that decides has a select box (once its text was shown
  whole); with two or more selected a bar offers **Deny selected (n)** and,
  where every one offers its own Allow, **Allow selected (n)** — each sent
  as its row's own decision, a refusal named — with **Select all that can
  be allowed (n)**, and a conversation's consecutive requests share a
  header ("4 from one conversation", **Select these**). A start on your
  saved sign-in is selected like any other row; the bar then carries the
  sign-in's red warning before its Allow — **YOUR SIGN-IN** "6 of these
  run on your sign-in", each sign-in's name, the risk — and **Allow
  selected** accepts it for each: six starts on your sign-in are one
  click ([workspace-agent.md](/docs/workspace-agent.md)). The xbin app has
  them too, where its workspace's xbin takes the words (`deny-note`):
  Ask for changes… beside Deny on its sheet, under a row's buttons in
  Needs you and on a plan's review; the select boxes, Select all, the runs
  of one conversation and the bar at the foot of Needs you, its warning and
  buttons armed like Allow.
- **Delegation: deny with words** (D269). `POST /delegate/requests/{id}/deny`
  and `/delegate/changesets/{id}/reject` take `{note}` — the person's words
  about what should change (plain text, at most 2000 bytes; a control
  character but a line break or a tab, blanks only, or a note on an approve
  are a 400; another person's request to an admin takes none). Kept as the
  request's (the set's) `note`, read by the person and the agent that filed
  it; the person's log row says `note: true`, never the words. The
  workspace agent hears them inside that request's update, as its person's
  own words about it, approving nothing. `takes` says `deny-note`
  ([protocol/delegation.md §Deny with words](/docs/protocol/delegation.md)).
- **Workspace agent: approving a start is accepting its sign-in** (D268,
  amends D230 and D267). Where a session you opened yourself on that tile
  would run on your saved sign-in for the coding agent you picked, a
  start's sheet no longer has a "Use my … sign-in" tick: it says so as a
  red warning (**YOUR SIGN-IN** "This session runs on your Claude Code
  sign-in", the sign-in's name a chip of its own, and the risk), and the
  ordinary **Start** uses it — on the sheet, on its row of Waiting for you,
  on a Try again, and **Allow selected** for several (the warning on the
  bar); a plan's start line that names it carries the same warning, starts
  ticked, and **Apply** accepts it for every such line — the review's
  footer counts them ("3 of the ticked lines run on your sign-in").
  **Start without my sign-in**, one quiet control on the sheet and on each
  such plan line, starts it without. Trusting a tile's source stays its own
  line: Start alone never trusts. Where the connector serves the coding
  agent by the workspace's rule or your choice, no sign-in is named, as for
  your own session; under own-first your sign-in is named now even where
  the tile's home was seen signed out. A start your "start without asking"
  preference lets through still carries none. The xbin app decides the
  same way — the sheet's warning and opt-out (and on Try again), a row's
  warning and Start, the bar of several, a plan's warned lines and footer;
  a tile that asks for its trust is the web's review there, so from the app
  such a start runs without your sign-in, and says so. Wire, additive:
  `preview.session.signInWithStart: true` (and on a plan line's `start`);
  `knows: ["signin-with-start"]` on `POST /delegate/requests/{id}/approve`
  and `…/retry` — the sign-in offered goes in unless `signin: false`,
  `seen.signInId` required, 409 `{changed: signin}` where another is
  offered now; `takes` names it. `POST /delegate/changesets/{id}/approve`
  takes `seen: {"<n>": {signInId}}` — the sign-in each line in `signin`
  showed on the review — and is 409 `{changed: signin, reload}`, nothing
  applied, where a line names another, or where the sign-in a line in
  `signin` names is gone, expired or refused since (also without `seen`:
  before anything is applied, no longer at that line's open); `takes`
  names `plan-seen`. An approval without the word (v0.3.87's pages, the
  app before this version) means what it meant: only `signin: true` puts a sign-in
  in, and a plan's apply only on the lines it lists in `signin`
  ([protocol/delegation.md](/docs/protocol/delegation.md),
  [agent-signins.md](/docs/agent-signins.md)).
- delegation: every **Reject** of a plan or admin changes is in the
  person's log (`GET /delegate/audit`: `decision:rejected`, the set as
  `ticket`, the proposing agent, `from` for an admin's Decline of another
  person's request) — a plain one from xbin's chrome too, not only one
  from a notification or with words; never the words.

- agent template, projects: a credential being minted for a project when
  it is archived or deleted — a team membership whose person was removed,
  say — is no longer written into its sandbox afterwards: the write
  re-reads the project's state under the sandbox's lock, so it is refused
  or lands before the archive's scrub empties it. Before, a task's
  workspace step that started while the membership was active could leave
  a live credential behind the scrub.
- agent template, Projects: **what follows a task's turn** (D272). A task
  says what it delivers — `deliver: "pr"` (the default) or `"answer"` (its
  answer, no pull request: an investigation, a build-and-test run; the
  starter's task #1 is one) — in `POST /projects/{pid}/tasks`, the
  coordinator's `task_create` and New task. When a turn ends and nothing
  decides what follows (no pull request, no question, no CI), the task is
  `to-settle` under Working — not Needs you — and its coordinator is
  woken to settle it with the new `task_settle` (done with a line of what
  it delivered, back to work, blocked on a task, a pull request or a
  person, or handed to its person); undecided, it goes to its person's
  Needs you, said so. `TaskView` gains `deliver`, `settle` and `blocked`;
  states `to-settle` and `blocked-on`; event kind `task.settle`; `POST
  /runs/{id}/task/settle {state: done | open}` is a person's own Done or
  Back to work (also on the board and in the app). A dream round's end is
  no longer an "answered" update: its one note says what it wrote. A task
  from before resting with its answer and no pull request is offered to
  its coordinator once after the upgrade. A coding agent told about an
  empty wiki now hears that its folder appears with the first page.
  A task handed to you or blocked on you asks you everywhere a question
  does: `GET /needs` items `handed` | `blocked` (`by`: `coordinator`, or
  `platform` when the coordinator didn't decide — whose words `text` is),
  so the page's and the app's Needs you and their counts, and a push (kind
  `handed` | `blocked`, titled `‹project› · ‹task›`, the coordinator's
  words quoted in its body); a task that is yours unasked (no coordinator)
  is none, and its card says "yours". A task's conversation shows its
  settling in its top bar — to settle, blocked on, done and its line,
  handed to you, yours — with Done and Back to work. Done ends a task as a
  close does: its workspace is cleaned up 30 minutes later where
  `policy.cleanup.onClose` cleans a closed one's (refused while work isn't
  pushed); Back to work meanwhile keeps it, and once it is gone `POST
  /runs/{id}/task/settle {state: "open"}` is `409` `cleaned` with
  `followUp`, a new task's form with its answer attached (**New task from
  it**).
- agent template: **its Projects reference is `API-projects.md`**, beside
  its `API.md` (which keeps a short §Projects that names it and says how
  to read it): `API.md` had reached 4 KB under the 512 KiB an embedded
  file may have, past which `/code/file` answers none of a file. `bx api
  <component> API-<part>.md` reads a part an `API.md` names, and the
  workspace agent's `tile_api_doc` takes `file` (`API.md` or
  `API-<part>.md`) and says when an `API.md` is too large to read whole
  instead of calling it empty ([elements.md §API
  contract](/docs/elements.md)).
- **docs: the changelog's entries before 2026-11-15** moved, unchanged, to
  archive pages — `/docs/changelog/2026-11a.md` (1st to 14th November) and
  `/docs/changelog/2026-10.md` (October) — listed under
  [Older entries](#older-entries) at the end of this page.
- **A session xbin can't reopen isn't offered a Resume**: the Agent tab's
  past session and the launcher's Recent sessions say "can't be resumed"
  with xbind's reason (`resumeGone`, D271) instead of a Resume that could
  only be refused, and a tile agent "stopped for the update" — one xbin has
  no transcript of — no longer says it can continue where it stopped.

## 2026-11-29

- app tunnel: the iroh sidecar is built with `curve25519-dalek` 5.1.0 (the
  advisory announced in curve25519-dalek issue 934: its opt-in AVX-512
  backend could compute wrong results for attacker-chosen points; xbin's
  build never enabled that backend, so no shipped sidecar was affected).
  Nothing to do: the sidecar is embedded in xbind.
- **Workspace agent: decide from Waiting for you** (D266). Every row that
  is a decision has **Deny** (a plan's or admin changes' **Reject**) on its
  left and **Review…**; a row whose request it shows whole — a tile call's
  method, path and body, a tile agent's start as its sheet preselects it
  (coding agent, model and mode as chips, the network, the brief), a new
  tile, a web page's address, an MCP tool of the workspace's tiles and its
  arguments — offers its **Allow** on its right (Allow once, Start, Create
  the tile, Read this page), armed like the sheet's, after **Show all** for
  a text longer than the row. A start whose one sign-in decision is your
  saved sign-in's line has that line on its row, unticked, as on the sheet
  (*Use my … sign-in for this session*, the sign-in's name, its warning):
  Start sends what the sheet's would with it ticked or not, and where the
  coding agent would start signed out without it the row says so and
  Start waits for the tick. Anything else the sheet would have you choose
  — a sign-in first (the row says so), a trust line, a Home question, a
  wider "always" — stays on the sheet
  ([workspace-agent.md](/docs/workspace-agent.md#using-it)).
  **In the xbin app** Needs you does the same — Deny (Reject), Review…,
  and the Allow where its row shows the text whole (at most 6 lines and
  400 characters: a phone's row has no Show all), never while your agent
  is paused or stopped, and never at the largest text sizes; a start with a sign-in to tick is
  decided on its sheet there; a row whose
  text changed meanwhile says so in xbind's words. Its sheets send every
  kind's text length, as the web's do.
- **Workspace agent: the approval sheet and the review of admin changes or
  a plan have a ×** (*Close — decide later*): what Esc does — nothing is
  decided, it waits in the list, and a Review all goes on to the next.
- **Delegation API: `seen.textLen` is held for every kind with a text**
  (D266). An approve that says `knows: ["seen-text"]` now says how much of
  a tile call's or a new tile's body, a web page's address or an MCP tool's
  arguments was on screen, and xbind allows only all of it (`409 {changed:
  "text", reload: true}` otherwise, `400` without the length); without the
  word nothing changes. `GET /delegate/state` lists it in `takes` as
  `seen-text-kinds` ([protocol/delegation.md](/docs/protocol/delegation.md)).

- **Coding-agent sign-in: a tile agent your workspace agent started no
  longer loops back to the sign-in card** (D267;
  [agent-signins.md](/docs/agent-signins.md)). Signing in on such a
  session's card restarted it with exactly the sign-in it was started with
  — none — so it came back signed out, and each round minted another
  one-year token. Your own act on that card ("Use my … sign-in in this
  session", or "Sign in and use it in this session") is now the tick for
  that session. `POST /term/sessions/{id}/restart` takes `{signin: <id>}`:
  the person themselves only (403 for their agent, a session's or a tile's
  token, view-as, the root token), judged by the sign-in rule (409 with
  why, the session keeps running); a later restart keeps it. The card
  offers a usable saved sign-in before a new one on every session, and a
  restart after a sign-in made there names that sign-in (an older default
  that was refused or expired is no longer used in its place — it is
  replaced as the default). The row a workspace agent reads names no
  sign-in, also after its person restarted it (it did before).
- **A tile agent that comes up signed out waits for its person**
  (`needsSignin` on its row, in `GET /term/sessions?compact=1` and in the
  `term` status event): the brief you approved is held and sent once you
  signed in, the dock's Waiting for you lists it with **Sign in…**, and
  your workspace agent is told it waits for you (not that it failed); its
  card in the agent's conversation says *waiting for your sign-in*, with
  **Sign in…** (`waiting: "xbin:sign-in"` in the template's fields).
  Where a start would begin signed out, `tile_agent_start` says your
  person must sign in first, and the approval sheet says so above its
  buttons, offers the sign-in in place, and makes "Start signed out — it
  will wait for you to sign in" the secondary choice. **In the xbin app**
  too: Needs you lists such a session ("Claude Code on apps/crm needs you
  to sign in"), its screen offers "Use my … sign-in in this session" where
  a saved sign-in of yours would serve (where none does, you sign in on
  the web), the start sheet says it would begin signed out, and the app
  now ticks your saved sign-in onto a start itself — "Use my … sign-in for
  this session", unticked — wherever xbind offers it without a trust line.
  A refused saved sign-in reads as refused there too.
- **On `/xbin/agent`, Open and Sign in… on a tile agent that waits for
  you opened the workspace without its tile**: they go to
  `/?tile=…&session=…`, and `/` dropped a link's query on its way to the
  shell (so did the agent page's hand-off link, `/?tile=…`). `/` keeps the
  query now: the shell lands on the tile, and its window on the session.
- **A saved token the vendor refuses is marked refused**: claude-agent-acp
  answers the API's 401 as `-32603` with `data.errorKind:
  "authentication_failed"`, which xbind (and `sdk/acp`: `IsAuthRefused`)
  read as a plain turn error; the session now says it is signed out and
  the sign-in list says "refused". A start's approval no longer offers a
  refused sign-in — nor an expired one, which a tile that asks your trust
  still offered — as the line to tick (`preview.session.signInId`): the
  sheet says the coding agent would start signed out and offers a sign-in
  in place.
- `/ws/term?purpose=signin&for=<agent session>`: "Sign in on this tile
  only" runs in the home of the session it signs in for — an agent
  session on a tile's fresh home keeps it across a restart, and the login
  used to land in your real home where that session never looked. So does
  the shell tab "Use a terminal instead" opens to run the CLI's login
  (`/ws/term?…&for=<agent session>`, no purpose; `<bx-terminal for>`). The
  "tile's own login" hint (`start-defaults` `signIn: "own"`, the card's
  `without`) is kept per home a session mounts, not per person.

- **Delegation: an agent takes back and changes what waits for its person**
  (D265). `POST /delegate/requests`, `POST /delegate/changesets` and `POST
  /delegate/plans` take `replaces: "<id>"` — a request or proposal of the
  same agent's that still waits — and xbind withdraws that one in the same
  step: no read of the person's list shows both, the new one carries
  `replaces: {id, created, line}` (`line` xbind's sentence, for the sheet
  and the review), the old one `replacedBy`, and an approved, unused
  ticket of the old content ends with it. A plan is replaced whole. A
  withdrawal or a replacement reaches only the agent's own: another
  agent's request or proposal is a 404 now, as another person's was; one
  that no longer waits is a 409 that says its `state`, nothing changed.
  `DELETE /delegate/requests/<id>` also withdraws a start that failed and
  may be tried again; `DELETE /delegate/changesets/<id>?open=1` withdraws
  only a proposal still waiting (without it, a decided plan's waiting
  line is cancelled, as before). An xbind before this answers `replaces`
  with its 400 (docs/protocol/delegation.md §Withdrawing and replacing).

- **Workspace agent: it changes and takes back what waits for you** (D265).
  When you ask for a waiting request, brief or plan otherwise, the agent
  files the new one as its replacement — your list never holds both, and
  the sheet, the review and the row say it replaces an earlier request; on
  "never mind" it withdraws it (`request_withdraw`), and it can list what
  it has waiting (`pending_requests`). Its every filing tool takes
  `replaces`. A brief you edit on its card replaces its waiting start the
  same way. The agent's page marks a replaced request and the one that
  replaced it (the template's `API.md` §Workspace mode: `replaces`,
  `replacedBy` on the cards); **What my agent did** says "Replaced a
  request with a new one". The xbin app shows the "replaces" line on its
  sheet and review and among the row's facts, and its log says the same.

- **A message sent to a coding agent while its session was still being
  created did nothing.** Picking an agent in a tile window's launcher
  starts its session at once; a message sent (Enter, or Start) before that
  start had answered — a second or more on a busy host, or at a person's
  first session on a new encrypted home — was dropped without a word: the
  text stayed in the box and the agent sat idle. `<bx-agent>` now sends it
  as soon as the session exists, once however often it was pressed, and
  says meanwhile that it will.

- **A terminal or agent session started at the same moment as another on
  the same tile could fail to start** ("sandbox-init: make mount point
  /.oldroot: no such file or directory" — one start in a hundred with four
  at once on a small machine; seen where a window restores several tabs).
  Every start made and removed a directory of that name in the tile's root
  layer, which the tile's sessions share. A start now changes nothing in
  the layer.

- **Security (low): descriptors xbind was started with reached every
  sandbox.** Whatever started xbind may leave descriptors open in it — a
  supervisor's pipe, an IDE's socket, a CI runner's — and they are
  inherited by every process xbind starts, so the code in a terminal, an
  agent session, a backend or a tool run held them too (every release with
  sandboxes). xbind now marks everything it was started with beyond
  stdin, stdout and stderr close-on-exec, first thing: it goes no further.
  A unit started by systemd passes none, so most installs were not
  affected; `make dev` from an editor's terminal could be.

- **A tool call could vanish from the agent's conversation after its
  backend restarted.** When the agent template's backend is swapped (a
  save, a rebuild) the page reads its conversations again; a call the
  agent made while that read was on its way was drawn, then dropped when
  the older read came back — its card gone, the answer after it shown. What
  arrives while a conversation is read again now stays.
- **The Tile Manager's URL-safe name stayed empty for a name typed while
  the page loaded.** A pretty name typed before the manager's script ran
  got no URL-safe name, and Create was refused ("Please fill out this
  field"). The script now derives it from what is already typed.
- **A tile window's tab could look live after its session ended.** When a
  session ended (an agent tab closed elsewhere, a session ended right after
  it started) while the window was still reading the session list, an
  older reading that came back last made the ended agent tab live again —
  no "this session has ended", a composer that wrote into nothing — and
  could bring back a closed shell's tab. The window now goes by the newest
  reading only.
- **An un-shared hosted conversation could drop its owner on the agent's
  home page.** Taking everyone out of a hosted conversation moves it back
  to the shared instance and on into its owner's own space at once; the
  owner's page follows it both steps. When the second step came while the
  page was still opening the first, the page went home instead and the
  conversation had to be found in the list. It now ends up open where the
  conversation went.
- **The words a person handed a tile's coding agent could be lost.** The
  workspace agent's "Hand this to <tile>'s own agent" opens the tile's
  window on a new session's launcher with the words; picking a coding
  agent puts them in its composer, unsent. When the new agent tab drew late
  (it waits on more since this release's home changes), the window had
  already taken the words back — the session was there, so its tab "held
  them" — and the composer stayed empty. The tab takes them the moment
  they are given.
- **BREAKING — homes are encrypted: every person starts a new, empty
  home** (D254, D258, D262;
  [migration note](/docs/changes/2026-11-29-encrypted-homes.md)). Where the
  workspace runs with `--isolate`, has a vault passphrase and the host can
  mount one, a person's home is a gocryptfs volume keyed from the vault
  (`homes/.enc/<user>.<instance>/`), mounted only inside their sessions:
  `$HOME` is the same path, read-write and persistent, the host sees
  ciphertext. A person who has an unencrypted home gets a **new, empty**
  encrypted one at their first session after the upgrade — nothing of the
  old one is carried over (coding-agent logins kept in the home, SSH keys,
  git config, shell history; saved sign-ins are in the vault and stay) —
  and that session says so. The old home stays at `homes/<user>`, never
  used, written or removed by xbind; admins are shown each one (`bx homes
  status`: person, path, size, since when, how to hand a file over, the
  command that removes it; `GET /homes` `kept`; `GET /alerts` kind
  `homes-kept`) — it is readable on the host until an admin removes it.
  To stay unencrypted, set `XBIN_HOMES_ENCRYPT=off` in
  `/etc/xbin/xbin.env` **before** upgrading; set after it, everyone whose
  old home is still there uses it again (the encrypted one is kept) until
  it is switched back on. A sealed vault stops every session but the root
  token's until an admin unseals it ("ask an admin to unseal it"), and
  sealing ends the open ones; `POST /vault-seal` answers `endedSessions`
  and, when a home's server could not be ended,
  `homesError`/`homesStuck`. A fresh home on a tile a person has not
  trusted (D255) is kept inside their volume (`tiles/<id>/home`), seeded,
  measured and forgotten by confined runs; their unencrypted ones from
  before stay under `data/home-copies/`, listed as kept (`.kept` rows)
  until they forget them. An admin can no longer attach to, drive or view
  as another person's session whose home is encrypted (403). New: the
  session row's `home.encryption` and `home.encryptionWhy`, the status
  bar's encryption chip, `GET /api/xbin/homes` and `bx homes status`
  (admins), `GET /alerts` kinds `homes`, `homes-kept` and
  `homes-not-encrypted`, the operator's switch `--homes-encrypt auto|off`
  (`XBIN_HOMES_ENCRYPT`); `GET /agent/signins` home rows gain
  `encrypted`, `bytesAt` and `kept`.
  [protocol/homes.md](/docs/protocol/homes.md),
  [protocol/signins.md](/docs/protocol/signins.md),
  [protocol/terminals.md](/docs/protocol/terminals.md),
  [isolation.md](/docs/isolation.md#your-home-and-what-the-host-sees),
  [compat.md](/docs/compat.md).

- **xbind's own tool runs start faster.** Each git, go, du or script run
  on a tile's data happens in a throwaway sandbox
  ([isolation.md](/docs/isolation.md) §Confined tool runs). Its `/` — the
  base image with a scratch layer — is now mounted by the kernel's overlay
  instead of a fuse-overlayfs server started for that one run: about 40 ms
  to start instead of about 110, so the Code panel, checkpoints, builds
  and a workspace's first start are quicker. Nothing a tile can see
  changes: its files were never part of that layer, the tool has the same
  (no) privileges, and terminals, agent sessions, backends and tile
  sandboxes keep fuse-overlayfs, which `apt install` needs. Where the
  kernel refuses the mount (Linux before 5.11) a tool run uses
  fuse-overlayfs as before; `XBIN_CONFINE_ROOT=fuse` asks for that
  everywhere ([config.md](/docs/config.md)).

- **Agent sessions: a changed-files card is never empty because git was
  slow.** A card's file list, line counts and patch are separate confined
  git runs; they shared one 8-second budget, so on a loaded machine the
  last ones ran out of it and the card came with no line counts and an
  empty patch, as if nothing had been written. Each now has the budget to
  itself; a patch or counts that still could not be made mark the patch
  `truncated` (the full diff is fetched from `GET …/diff`), and a list that
  could not be made arrives as a card with an `error`
  ([protocol/agents.md](/docs/protocol/agents.md)) instead of no card.

- **A terminal window could miss the line that says live reload was paused
  or resumed.** The window prints a grey line in its open terminals when a
  tile's live reload is paused, resumed or moved ("live reload paused by
  dev1 — main is pinned to c:…"). It compares the deployments state before
  the change with the state after — and when two reads of that state were
  out at once (the operation's own and the change's, both a second or more
  on an isolated xbind), the older one answered with the state from before
  both, saw no change, and printed nothing. An overtaken read now answers
  with the newest one's state, and the line is printed. Likewise when an
  operation's events came in two bursts (a pause's record and then its
  deploy, or a node tile's resume the other way round, on a slow xbind):
  both bursts read the same new state, and the one that finished second
  compared it with itself. The bursts now run one after another, each
  against the state the one before it left.
- **The agent page lost an un-shared hosted conversation on its way home.**
  When a hosted conversation's owner takes everyone else out, it goes back
  to the shared instance and on into the owner's own space, and the
  owner's page follows it both steps. When the second step came before the
  page had read the conversation's summary at the shared instance — it
  usually comes at once — the page went to its home screen instead. A page
  that followed a conversation once follows it again.
- **A sandbox made from the agent's Sandboxes dialog could vanish from
  it.** The dialog shows a new sandbox at once; a read of the list that was
  already out — or answered from the agent's 15-second cache — then
  replaced the list with one from before it, and the sandbox was gone from
  the dialog until the next read. A read now keeps the sandboxes made
  after it started.

## 2026-11-28

- **Security: a tile's writer decided how much memory xbind spent on a
  tool's output** (every release up to v0.3.85). xbind runs git, go, du,
  find, rsync and its own scripts on your tile's data in a throwaway
  sandbox ([isolation.md](/docs/isolation.md) §Confined tool runs) and
  keeps what the tool prints in memory. The bound on that — 64 MiB a
  stream unless a run sets less — was never applied: whatever made a tool
  print — a huge diff, a listing of millions of files, a commit subject of
  a gigabyte — was held whole, so a member with a tile, or a backend or an
  agent writing it, could exhaust the daemon's memory for the whole
  workspace. The bounds hold now, and nothing is decided on output cut
  short. A tool whose answer xbind reads and acts on has 1 GiB of it — far
  past what a real tile makes a tool say, so the bound is not what stops
  honest work; past it the tool is ended and the operation fails in words
  ("git said more than 1 GiB: stopped"). Output that is only shown is cut
  at the size its view documents and says so; a tool's stderr past 64 MiB
  is dropped. And what all tool runs in flight keep together is bounded,
  at 4 GiB: a run that no longer fits fails the same way ("git stopped:
  the tools xbind is running have together said more than 4 GiB"). What
  you can see:
  - `GET /git/diff` past 64 MiB answers its first 64 MiB, cut at a line,
    with `truncated: true` and a `note`; `GET /git/log` past 64 MiB of
    git's answer (the commits' file lists) lists the commits that fit,
    leaving out the one it cut into, with `truncated` and a `note`. The
    Code panel now shows either answer's `note` — git's failure too —
    instead of an empty pane.
  - `GET /git/remote-info` asks the remote for `HEAD` and its tags only,
    no longer every ref (a review host's millions); tags past 1 GiB:
    502 "the repo lists more tags than can be shown: …".
  - The partition overview's `?untracked=1` (`bx doctor`): a listing past
    1 GiB is `untrackedError` "listing <tile>'s untracked files: git said
    more than 1 GiB: stopped", never a count of a cut list.
  - A deployment's estimate (pausing live reload, adding a deployment):
    a work-tree listing past 256 MiB is refused as before — the walk is
    now ended there.
  - A Go build's output (the failed build's text) is its first 1 MiB,
    without isolation too; the upgrade check's `go list` past 1 GiB is
    that tile's error "go said more than 1 GiB: stopped".
  - Seeding a deployment's data: the sqlite step's report, a line per
    database, fails the seed past 1 GiB, in words; rsync's notices of
    skipped sockets and FIFOs are cut and never fail a copy.
  - The Agent tab's change cards and full diffs, the checkpoint diff and
    the deploy log keep the caps they document — now in memory too.

- **resources: no decrypted view is mounted again once xbind is stopping.**
  A delivery still in flight at shutdown (a notice to a delegation holder,
  partition mail) reaches its tile through the proxy, which mounts the
  tile's volumes; it was waited for only after the views were taken down,
  so it mounted them again and their gocryptfs — with the key — outlived
  xbind. Deliveries are now closed and waited for first, and a mount
  asked for after the views are down is refused.

## 2026-11-27

- **xbind's log and the sandbox failure record hold none of a session's
  output** (every release with sandboxes, up to v0.3.85). A terminal or
  coding-agent session that ended within ten seconds of its start had its
  last 2 KiB of output logged ("terminal died at start; last output"),
  and one whose sandbox exited 127 had its last 400 bytes copied into the
  admins' failure list: `cat ~/secret; exit` put a home's content into the
  host's journal. Both now say when, how and how fast — never what the
  session printed (docs/isolation.md, What xbind logs about a session).
- **Security, BREAKING for tiles that share a storage name: a tile could
  read another tile's secrets, replace its backend and its terminal
  environment** (every release up to v0.3.85). xbind keeps a tile's vault,
  build, Go caches, env and terminal layers, logs, run directory, cgroup,
  archives, PRs and prefs buckets under its storage name: the first 24
  bytes of its path and a 32-bit hash. A path sharing another tile's first
  24 bytes can be ground to the same name in seconds — then made as a
  nested tile (a directory with an `xbin.json` or `index.html`) inside a
  tile one writes, created beside it with `POST /create` by any member who
  may make a tile of their own, or simply used as a terminal's directory,
  since a session's layer was named after the directory it opens in. Its
  backend read the other tile's vault, its build landed in the other tile's
  backend binary, and its terminal mounted the other tile's layer, so
  whoever opened a terminal on that tile — admins too — ran what was left
  there; a page of the tile's could read and rewrite its viewers' prefs of
  the other tile. Now each name has one owner path, kept by path in
  `data/tile-names.json` (tiles and scopes), until its path has been gone
  30 days across a restart with nothing left under it: a directory whose
  name another path holds or several contest,
  or whose name is new to it while state nothing explains is kept under it,
  is inert — not a tile, nothing in it served, never folded into the tile
  it sits in or its checkpoints; an alert of kind `tile-name` and `bx
  doctor` say why — and creating one is refused for everyone (every
  creation route and `bx new`). A directory inside a tile keeps its
  terminal layer and its frames' prefs under a name of its own
  (`util.DirKey`: the tile's name and a 128-bit hash of the full path), so
  no directory reaches a tile's or another directory's. The archive,
  restore and lifecycle routes answer 409 for a path whose name is
  another's. New: `GET /api/xbin/tile-names`, `POST
  /api/xbin/tile-names/assign` (refused for a live tile's name unless
  `force`) and `/release` (a workspace admin), `bx tile-names`. On upgrade:
  nothing is renamed, moved or deleted; the first boot — one scan, which
  writes the table — gives every tile and every path xbind holds records
  for its names; a directory a scan can't read for a reason that says
  nothing (EIO, out of descriptors) is pending, with an admins' alert, and
  what is beneath it is decided when a scan reads it (`pending` in `GET
  /tile-names`); tiles that already shared one (an accident or an attack)
  are both inert until an admin assigns the name; nothing is created at or
  beneath an inert directory, a deployment URL into one is a 404, and a
  restore claims its path's names (a `~` tile is restored as before; a
  refused restore stops and writes nothing); admins are told of state no
  claim explains. A terminal in a sub-directory of a tile starts on a fresh
  root layer once (the old one stays on disk), and a sub-path frame's prefs
  start fresh once ([migration note](/docs/changes/2026-11-27-tile-names.md);
  elements.md §Tile paths and the names xbind keeps).
- **Security: a tile created at a removed tile's path inherited its
  terminal layer and build** (every release up to v0.3.85). The next tile a
  creation route made at a path mounted the removed one's terminal layer in
  every terminal and built with its Go caches — a member could leave a
  trojan in her tile's layer, remove the tile, and wait for an admin to
  make one there. Now, unless the creator is the person the path's owner
  entry names (re-creating their own tile keeps everything, as before), the
  route moves that runtime state — of the path and of every nested tile
  under it that still holds a name: terminal layers, env layers, builds, Go
  caches, logs, people's prefs, the tile sandboxes it defined — to
  `.xbin/aside/<time>-<key>/` before it writes the tile, and says so in its
  answer (`movedAside`, with what it kept); a create refused after that
  puts it back, the deployment record it reset too, and removes what it
  wrote; `bx tile-names` lists what is there. Resource data left at the path now refuses a member, like the
  vault secrets and entries before; admins create there as before.
- **Security (low): new account ids.** `root` names the owner token's
  preferences (`data/prefs/`), so a new account may no longer be named
  `root` (SSO's `root@…` becomes `root-2`; an existing one keeps working,
  with an admin alert), nor take an existing account's storage name (an id
  ground to share its first 24 characters and hash).
- Tile sandboxes' cgroup leaves are `sbx-<key>.<name>` (were
  `sbx-<key>-<name>`, which two (tile, sandbox) pairs could share).
- **Security, BREAKING for new tile names with '~': a scope could take over
  a removed scope's data** (every release up to v0.3.85). A scope's
  resource data is kept under its path with "/" written as "~", so
  `apps/a~b` and `apps/a/b` share it. D118 gave a contested key to the
  scope that held it, but only while that scope's directory existed: once
  it was removed, any member who may create a tile could make the other
  spelling and mount its encrypted volumes with their passwords. A scope's
  key now stays with it after its directory is gone, while its data is
  left (the same path re-created gets it back; `bx tile-names release`
  hands it on), and '~'
  is refused in new tile names on every creation route and `bx new`,
  admins included (`can't create <path>: '~' isn't allowed in tile names
  ("/" and "~" map to one data key) — pick another path`); a directory
  with '~' that appears after the upgrade is not a tile. Existing '~'
  tiles keep working. The disk-limit views now name the scope that holds
  a data key instead of reading the key back with "~" as "/"
  ([migration note](/docs/changes/2026-11-27-tile-names.md)).
- **Security (low): two reads of a nested tile followed a link its
  parent's writer swapped onto its path** (every release up to v0.3.85).
  The tile asset report (`GET /api/xbin/tile-assets`, `bx doctor`) scanned
  a tile's directory by path, and the tile-deployments plane read a work
  tree's branch (`.git/HEAD`, its refs) by path: a writer of a parent tile
  who replaced a directory on a nested tile's path with a link to another
  tile had that tile's file names, `/c/` references or branch names shown
  to the nested tile's readers. Both now reach the tile's directory from
  the workspace without following a link and read only regular files
  inside it. Nothing to change on upgrade.
- PRs: a PR is listed and read only under its own target (`GET
  /code/prs?target=`, `GET /code/pr`): its store is keyed by the storage
  name, which two paths could share before the fix above.
- **Security: a creation request checked one path and wrote another**
  (every release up to v0.3.85). `POST /create`, `/builtins/import` and
  `/templates/new` ran every check — reserved names, who owns the place,
  what a removed tile left there — on the request's path with only its
  slashes trimmed, and the writers then trimmed white space too. A member
  allowed to create tiles (the default) who sent `{"path": " root"}` passed
  every check as `" root"` and was given, and made the owner of, `root` —
  the workspace's own page, which runs unsandboxed for everyone — or of
  any reserved place, or of a removed tile's path with the vault and
  terminal layer it left. Every creation route (those three, `/clone` and
  `/git/import`) now takes the path in one form — outer white space and
  slashes off, once — uses that for every check, the write and the owner
  entry, and answers 400 for a path a further trim would still change; the
  check they share refuses a path that is not in that form, for everyone.
  Upgrading: nothing to change; a path with outer white space or slashes
  around it still names the same place. Look at who owns `root` and the
  tiles under `tiles/` in the admin console if people you do not fully
  trust could create tiles.
- **Security: a terminal or agent session could get the workspace's
  `data/`, everyone's homes or the resources' plaintext mounted
  read-write** (every release with `--isolate`, up to v0.3.85). A session
  opens in a directory of a tile, which xbind checked and then mounted by
  its path; the mount follows a symlink in any part of a path. A second
  session of the same person that exchanged a directory on that path with
  a link to the workspace root, in a loop, had the first start's mount land
  on the link's target within a few tries: `apps/mine/a/data` became
  xbind's `data/` — the accounts file with its password hashes, the vault —
  read and written from the session, beside the masks that hide it; the
  same for `homes/` and the decrypted resources under `.xbin/`. Where a
  tile is nested in a tile the person cannot read, no race was needed: a
  link above the nested tile showed `data/` read-only to everyone who may
  read that tile and read-write to a session opened on it. A session's
  directory, and every tile a member's view shows, is now mounted from the
  workspace root one path component at a time, following no link: what is
  authorised (the tile the path names) is what is mounted, or the start
  fails naming the link (`bind sub <path>: a symlink is in the way`). Who
  could do it: any member with a terminal or a coding-agent session on a
  tile of their own. Nothing in a workspace's files changes on upgrade.
  Where members you would not hand the whole workspace to had terminals,
  treat the accounts file, the vault and the root token as read: change
  the passwords and rotate the token ([isolation.md](/docs/isolation.md) →
  Terminal isolation).
- **Security: a backend with a `sqlite` resource could have any file xbind
  can open bound read-write at its database's path** (every release with
  `--isolate`, up to v0.3.85). A sqlite resource hands its backend
  `<resource>/<name>.sqlite`, a path inside the resource, where the
  backend writes. xbind asked whether that path is a directory (a
  `filesystem` resource's is) and mounted it by its path when it was. A
  backend that made the name a directory and, as its next generation
  started, a link to a file — the root token, the accounts file — had that
  file mounted at its database's path: the look saw the directory, the
  mount followed the link. xbind no longer asks the disk what a resource's
  path is: it knows — the resource's decrypted view, or the `.sqlite` file
  in it — and mounts the view, whatever a backend made of the file's name
  (a link there leads nowhere inside the sandbox). Who could do it: anyone
  who writes a tile with a
  backend and a sqlite resource, their own personal tile included. Nothing
  in a workspace's files changes on upgrade; what the entry above says of
  the root token and the accounts holds here too.
- **Security: an agent session's "changed files" could carry files from
  outside its directory** (every release with coding-agent sessions under
  `--isolate`, up to v0.3.85). The snapshot behind a turn's diff ran git
  with the session's directory mounted by its path. A terminal on the same
  tile that renamed a directory above it and put a link to the workspace
  root in its place — no race, any time in the session's life — made the
  next turn's patch, and the full-diff route, show `data/`'s text files
  (the accounts file, the sign-in and LLM stores) or another person's home
  as added files. The directory is now mounted from the workspace root
  without following a link; with one in the way the snapshot fails and the
  session's diffs go off. Who could do it: any member with agent sessions
  on a tile of their own. Nothing to change on upgrade.
- **Security: a tile nested in another could be made to run on, capture
  and write to what a link on its path led to** (every release up to
  v0.3.85; checkpoints since tile deployments). Every directory on a
  nested tile's path belongs to the outer tile's writers. With one
  replaced by a link to the workspace root after the tile was registered,
  the nested tile's backend and its `setup` script started with xbind's
  `data/` as their code directory; a checkpoint of it captured `data/`'s
  files as the tile's code, which its pinned backend, its diff and its
  fetch remote then showed; a tile sandbox's `{source:true}` mount showed
  it to every session its manager ran; and a deployment's new branch was
  created and checked out in another tile's repository. Each of those —
  the backend's code, the setup run, the Go build's working directory, the
  built binary, the capture, the estimate and the drift count, the tile
  sandbox's source mount, the branch — now names the tile's directory from
  the workspace root and follows no link: a start, a build or a capture
  whose path holds one fails, and its log or its error names the path. Who
  could do it: a writer of a tile that has another tile nested in it.
  Nothing to change on upgrade.
- **Security: the Code panel's git could be pointed at another tile's
  repository** (every release with `--isolate`, up to v0.3.85). `GET
  /api/xbin/git/log`, `/git/diff` and `/git/activity` checked that
  `?component=` is reached without a link, then ran git there by its
  path. With a directory on that path exchanged for a link in a loop, a
  request answered with the history, authors and uncommitted changes of a
  repository the caller may not read — in the test, on the first request.
  The same held for the git xbind runs when it makes, forks, imports or
  instantiates a tile, and for the template merge driver it names in an
  instance's repository, which wrote that configuration into whatever
  repository the link led to. Each now runs in the directory named from
  the workspace root, following no link; an endpoint answers a path that
  holds one with an empty result and the refusal. Who could do it: a
  writer of the tile the path lies in (a tile's backend included), or a
  reader of it working with one. Nothing to change on upgrade.
- **Security: a VM sandbox's file server serves the mounts it was given,
  never their paths again** (every release with VM sandboxes, up to
  v0.3.85). The files a VM guest sees are served from its jail, and the
  server opened each one by its path in the jail whenever the guest asked
  for a mount. That path holds the session's tile: another session there
  that replaced a directory on it with a link could lead a guest's mount
  to another place *inside the jail* — its own `/proc`, read-write, and
  with it the memory of the VM's monitor. It could not lead outside: the
  jail holds only that sandbox's mounts. So a guest's root could step
  from the VM into the VM's own jail, the layer that is there for a VM
  escape; no other tile's or person's data was in reach. The jail now
  opens each export once, as it mounts it, and the server serves that
  very mount — and refuses to start with one that was not handed to it
  open. Who could do it: someone with a VM terminal (or a VM
  backend) and a second session on the same tile. Nothing to change on
  upgrade.
- **Security: where xbind's run directory is under the workspace, every
  backend had all of it, read-write** (every release with `--isolate`, up
  to v0.3.85). xbind keeps its sockets in a tmpfs runtime directory:
  systemd's `RuntimeDirectory`, `$XDG_RUNTIME_DIR`, or a tmpfs `/tmp`. With
  none of them — a container, a host whose `/tmp` is on disk, a
  hand-written unit — it falls back to `<workspace>/.xbin/run` and logs a
  warning. A backend's sandbox gets a read-write mount for each file
  resource, which xbind found by looking through the backend's environment
  for paths under the workspace — and `XBIN_GATEWAY` is one there: its
  directory, the run directory itself, was mounted in every backend. From
  inside one: call any other backend's socket directly, with the
  `X-XBin-User` / `X-XBin-Role` headers xbind sets for a caller and a
  backend believes — owner on every other tile; remove the LLM listener's
  socket and listen in its place, for the model traffic and keys of tile
  sandboxes and terminals; move another backend's socket directory away.
  A backend now gets, of the run directory, its own instance directory and
  the gateway socket and nothing else, wherever the run directory is; and
  only `XBIN_RES_*` paths that are a resource of its own scope are mounted.
  **Who is affected:** installs whose log has `run dir: no tmpfs runtime
  dir found` — check with `ls -ld <workspace>/.xbin/run`: a directory
  there (not a symlink) is the fallback. Others were never exposed. Who
  could do it: anyone who writes a tile with a backend. Nothing to change
  on upgrade; on an affected install with tile authors you would not hand
  the workspace to, treat every tile's data and the LLM keys as read, and
  give xbind a runtime directory (`RuntimeDirectory=xbin` in the unit).
- **Security: a `filesystem` resource taken down as its backend started
  gave the backend every resource of its scope** (every release with
  `--isolate`, up to v0.3.85). The same search decided what a path was by
  looking at the disk: a filesystem resource whose view had just been
  unmounted (a seal, a data operation) was "not a directory", so it was
  read as a sqlite file and its parent — the scope's directory, with every
  mounted view of the scope in it — was mounted read-write. A resource's
  view is now mounted only when it is mounted, and never its parent: a
  backend whose resource is not there fails that start with the reason
  (`its data namespace … isn't mounted`), as a deployment's backend
  already did. Who could do it: a writer of a
  tile, by luck of timing. Nothing to change on upgrade.
- **A confined run that cannot start says why at once.** A Go backend's
  build whose sandbox could not be built — a tile path that holds a link,
  now — waited fifteen seconds and failed with `egress: i/o timeout`; the
  build log now carries the sandbox's own reason, at once.
- **A tile whose directory is a symlink is left out of a member's
  terminal view** instead of failing the terminal's start (or, before the
  fix above, being shown through the link) — also when it becomes one
  while the terminal starts: the session opens without that tile and says
  so in its first lines (`xbin: <path> is not shown here: …`). A tile you
  may read is somebody else's to change, and its writers could otherwise
  keep you out of your own terminal by swapping its path in a loop. Your
  session's own directory stays strict: a symlink on its path fails the
  start. xbind has never registered a tile reached through a symlinked
  directory, and a terminal on a path that holds a symlink was already
  refused; nothing that worked changes. A workspace root reached through
  symlinks, an operator's `homes/` or `data/` symlinked to another disk,
  and one person's home linked elsewhere (`homes/<user>` → a directory on
  another disk) work as before.
- **Without `--isolate`, a tool xbind runs in a tile's directory works in
  that directory or not at all.** There is no sandbox without isolation,
  but git or a Go build that xbind starts in a tile's directory is now
  started in the directory at that path — opened from the
  workspace root without following a symlink — and fails, naming the
  path, when one is on the way. Before, it ran wherever the link led.
  Nothing registered as a tile has a symlink on its path, so nothing that
  worked changes.
- **A directory swapped for a symlink while xbind rescans is never listed
  as a tile.** A sub-directory of a tile that its writers exchanged with a
  link during a rescan could be registered as a tile "whose `xbin.json`
  can't be read", or as one for the `index.html` the link led to; xbind
  then made it a repository and listed it until the next rescan. The scan
  now opens each directory once and reads its manifests there.
- **A rescan that cannot read a tile keeps it.** Running out of file
  descriptors or an I/O error while xbind rescanned used to read as "no
  manifest": the tile left the registry, its backend stopped and its
  partitions were marked orphaned, until the next rescan. A failure that
  says nothing about what is there now keeps what the last rescan read,
  shows on the tile what could not be read (`manifestError`: "this scan
  read the tile only in part — …") and in xbind's log, for as long as the
  failure lasts. What does answer is unchanged from v0.3.79, with one
  difference: a directory that is gone, or that xbind may not enter (a
  `lost+found`, a database's own 0700 directory), holds no tile; a tile
  whose `xbin.json` is there and may not be read by xbind is now shown as
  a tile with that error (`manifestError`: "xbin.json can't be read:
  permission denied") where it used to read as a tile without a manifest.
  Rescans are also cheaper: a workspace with large source trees
  rescans in about half the time of v0.3.79 (only directories that hold an
  `xbin.json`, `scope.json` or `index.html` are opened).
- **A terminal is no longer disconnected by a burst of small output.** A
  shell echoes pasted text a character at a time, and a script can print
  hundreds of short lines at once; each piece was queued to the browser on
  its own, and a client 64 pieces behind was dropped and had to reconnect
  and replay — in the middle of a paste, or just as a session that could
  not start said why. Output waiting for a client is sent as one piece
  now; a client that really cannot keep up is still dropped and
  reconnects, as before.
- **Security: a terminal could be started on another session's
  pseudo-terminal** (every release up to v0.3.85; rare). The library xbind
  opened pseudo-terminals with asks the kernel for a new terminal's number
  in a way Go's runtime does not allow for: when the runtime moved the
  opening goroutine's stack at that instant (it does while it collects
  garbage) the number read was 0, and the terminal opened for the new
  program was `/dev/pts/0` — whichever terminal has that number: on a
  server usually the oldest terminal session xbind runs, in a tile's
  sandbox the first terminal an agent or an exec opened there. Most of the
  time the kernel refuses to hand a session's terminal to a second
  session, and the terminal, the agent's terminal or the tool did not
  start (`spawn shell: fork/exec /proc/self/exe: operation not
  permitted`); where terminal 0 had no session of its own at that moment —
  or the opener is root in a VM, which may take one over — the new program
  ran on it: its output shown to, and its input typed by, whoever has that
  terminal. Who could do it: nobody on purpose — it is a race inside
  xbind, seen in about one start in several thousand under load — but
  anyone who may open terminals can repeat starts. xbind opens
  pseudo-terminals itself now: the slave is handed out by its own master
  and is never looked up by a name. Nothing to change on upgrade.
- **Security: with per-scope uids, a backend could have xbind chown any
  file to it** (`--scope-uids`, xbind as root; every release up to
  v0.3.85). At each provision xbind handed a scope's data directory
  (`data/resources/<scope key>`) to the scope's uid with a walk by path
  and a chown that follows links: a link the scope's uid put there — or a
  directory swapped for one mid-walk, or a hard link to a file from
  outside — made xbind give that file (the vault, the accounts, a system
  file) to the backend's uid. Who could do it: a writer of a tile whose
  backend runs under a per-scope uid. Now the walk goes by descriptor and
  follows nothing: each entry is chowned through a descriptor of the entry
  itself; links, devices, a regular file with more than one link, and
  anything on another filesystem are left as they are. Nothing to change
  on upgrade.
- **Security: clone copied files from outside the source tile** (every
  release up to v0.3.85). `POST /api/xbin/clone` walked the source on the
  host by path; a writer of the source swapping one of its directories for
  a link to `<ws>/.xbin`, `<ws>/data` or someone's home while it was copied
  got any file xbind can read written into their new tile — the owner
  token, the accounts, the vault. Its path rewrite read and wrote the new
  tile's files by path too: with the new tile in a tree a session still
  writes, a link swapped in made xbind rewrite any file it can write that
  names the source (the workspace's grants). Who could do it: a writer of
  a tile who may create one. The source is now read by descriptor,
  following no link, and the copy written through the new tile's
  directory alone; the rewrite reads and writes each file through opens
  of that very file. A link in the source is still copied as a link, its
  target as it reads; an entry that changes under the copy fails it
  (`copy failed: … changed while it was read`). Nothing to change on
  upgrade.
- **Security: creating a tile wrote through links on the way, and a
  member could make a tile of someone's directory** (every release up to
  v0.3.85). `/create` (and `bx new`'s local write) looked whether a file
  was there and then wrote it by path, and made the tile's directory with a
  plain `mkdir -p`; clone and git import made their target directory the
  same way. A member who turned their tile into a plain directory
  (dropping its `xbin.json`), linked a directory inside it elsewhere, and
  created a tile there made xbind create directories and files anywhere it
  can write; a link put at a file's name between the look and the write
  made it truncate and overwrite that file with the scaffold. Now the new
  tile's directory is made beneath the workspace following no link (a link
  on the way refuses the creation, 400 for `/create`, 409 for clone and git
  import), `/create` writes each file by one exclusive create that follows
  none (a name that is there, a link included, is left as it is), a failed
  creation removes only what it made, and one creation at a path runs at a
  time (409 for a second). The git runs that fill an imported tile, and
  those after a clone or a create, run in the new directory named from the
  workspace root, following no link either (the entry on the Code panel's
  git, above): a link put on its path after it was made fails them. And who
  may make a tile of a directory already there with files in it, or take a
  removed tile's leftovers at its path: an admin, unattributed automation,
  the path's owner when that is the person, or an admin of the org that
  owns it — no longer any member, nor an org member with Create who isn't
  its admin (409 for the files, 403 for the leftovers;
  [changes/2026-11-27-existing-directories.md](/docs/changes/2026-11-27-existing-directories.md),
  [auth.md](/docs/auth.md) §Creating tiles).
- **Security: the blob API read and wrote through links a backend left in
  the volume** (every release with blob resources, up to v0.3.85). A
  resource's volume is its scope and name, not its type, and a
  `filesystem` or `sqlite` resource's volume is bound into the scope's
  backends, which write it directly. A tile writer could have the backend
  put a link to the owner token (or to any file xbind can read or write)
  in its filesystem volume, re-declare the resource a `blob` in
  `scope.json`, and read the file through `GET /api/xbin/blob/…` — the
  owner token, so the workspace — or overwrite or delete it with
  `PUT`/`DELETE`; a FIFO there hung the request. Who could do it: anyone
  who writes a tile that roots a scope and runs a backend, a member's
  personal tile included. Now no blob operation leaves the volume or
  follows a link: a read opens only a regular file or a directory, with
  no link on the way, and serves the file it opened; a `PUT` writes beside
  the name and renames over it (a link there is replaced, never written
  through); a `DELETE` removes a link itself. And a volume that was ever
  mounted as a filesystem or sqlite resource is refused on the blob plane
  (409; xbind records each volume's type in `data/resource-types/`).
  Nothing to change on upgrade: a volume with no record takes the type it
  is declared with when it next mounts. From now on re-declaring a
  filesystem or sqlite resource as a blob is refused, and a link or FIFO
  in a blob volume answers 404
  ([changes/2026-11-27-blob-volume-types.md](/docs/changes/2026-11-27-blob-volume-types.md);
  [resources.md](/docs/resources.md), "Changing a resource's type"). A
  blob named `index.html` is now served, where its URL answered a
  redirect to its directory's listing.
- **Security: a backend could have xbind send its tile's requests to
  another tile's backend** (every release up to v0.3.85). A backend's listen
  socket lives in a directory its own sandbox writes, and xbind — for every
  proxied request and for the health check — connected to it by name. A
  backend that put a link under its socket's name (to another tile's
  socket, or any unix socket xbind's user can reach) had xbind deliver the
  requests for its tile there, with the `X-XBin-Role`, `X-XBin-User` and
  `X-XBin-User-Level` xbind sets for each caller — which a backend trusts:
  admin-role calls on any tile without a grant, acting as anyone who used
  the first tile. xbind now opens the socket without following any link,
  connects only to a socket, through the very file it opened, and under
  `--isolate` only to a listener made by a process of that generation's
  own sandbox (its pid namespace) that still runs. Who could do it: anyone
  who writes a tile with a backend, a member's own tile included. Nothing to
  change on upgrade: backends listen on `$XBIN_SOCKET` in their own process,
  as every SDK does; one that hands its listening socket to a child and
  exits is now refused ([elements.md](/docs/elements.md) §Runtimes;
  [migration note](/docs/changes/2026-11-27-links-in-tiles-xbind-reads.md)).
- **Security: a tile's `deps` link made xbind delete and make links in
  another directory** (every release up to v0.3.85). On every rescan xbind
  reconciles each tile's `deps/` links — on the host, as itself, by path.
  A tile's writer who made `deps` itself a link (to another person's
  `~/.config`, another tile, xbind's own state) had xbind remove every
  symbolic link in the directory it named and make links there, with names
  and relative targets the manifest chose. xbind now works only inside the
  tile: its directory and `deps/` are reached without following any link,
  and `deps/` must be a real directory — a `deps` that is a link or a file
  is left as it is and the tile's manifest error says why (`bx doctor`). A
  stale link is removed only when it is one xbind made; a link of your own
  in `deps/` now stays. Who could do it: anyone who writes a tile, a
  member's own tile included. On upgrade: a tile whose `deps` was a link
  gets its `deps/` links again once `deps` is a real directory
  ([migration note](/docs/changes/2026-11-27-links-in-tiles-xbind-reads.md)).
- **Security: a tile's manifest could hang xbind, exhaust its memory, or be
  another tile's** (every release up to v0.3.85). xbind reads each tile's
  `xbin.json` and `scope.json` at boot and on every rescan, by name: a
  FIFO there (`mkfifo xbin.json`) held every rescan — and the next boot —
  forever; a link to `/dev/zero` grew xbind until it was killed, again at
  each start; a link to another tile's manifest was parsed as this tile's.
  The manifests are now read as the files at their names: no link leaving
  the tile's directory (a link inside it still works), a regular file only,
  at most 1 MiB (as a checkpoint's) — anything else is the tile's manifest
  error (`bx doctor`) and an empty manifest. A tile's pages and its
  `API.md` are no longer read whole for each request: a page's injection is
  placed from its first MiB and the rest streamed, and the components API
  shows the first MiB of an `API.md`. The same holds for the work tree's
  `scope.json` a deployment provisions from, and a template instance's
  `.git/config`, read beneath the tile's own directory. Who could do it:
  anyone who writes a tile. On upgrade: a manifest that was a link out of
  its tile, or over 1 MiB, must become a file of the tile
  ([migration note](/docs/changes/2026-11-27-links-in-tiles-xbind-reads.md)).
- **Security: a link on `/c/` showed another tile's files to people who may
  not read it** (every release up to v0.3.85, `--tile-assets=legacy`, the
  default). The legacy plane follows links between tiles, but decided who
  may read on the tile the URL names, not the one the file belongs to: a
  link `apps/a/x → ../b/secret` (or a `deps` entry naming b) served tile
  b's source and pages to everyone who reads tile a, through `/c/apps/a/…`
  and through a deployment URL of a that follows its work tree. The file a
  link reaches is now served under its own tile's gate — read on it, a
  `code:` grant, or legacy's credential-less subresource rule — as a pinned
  deployment's `deps/` links already were. A link to a workspace path no
  tile owns (a top-level file, a shared directory such as `<ws>/lib/` with
  no `xbin.json`) answers what that path's own `/c/` URL answers: for
  someone who isn't an admin, 403 with their session where the file was
  served before (a sandboxed frame's credential-less script, style or image
  loads still pass). Who could do it: anyone who writes a tile another
  person reads. On upgrade: a `deps/` import keeps working for everyone who
  may read the imported tile; a file shared outside every tile must move
  into a tile its readers may read, or they need read on it
  ([migration note](/docs/changes/2026-11-27-links-in-tiles-xbind-reads.md)).
- **Security: `bx fix assets --write` could be made to write outside the
  tile** (every release with `bx fix assets`, up to v0.3.85). It checked
  each file and then wrote it by path, on the host, as whoever ran it: a
  tile writer who swapped a directory on a planned file's path for a link
  between the check and the write had the rewritten file — and its temp
  file — land in the directory the link named, and a nested tile's
  directory swapped for a link between the scan and the write sent it to
  same-named files elsewhere. The scan and every write now go through one
  handle on the tile's directory, reached from the workspace root without a
  link, that no link leads out of; a planned file that became a link is
  refused. Who could do it: a tile's writer,
  racing an admin's run. Nothing to change on upgrade.
- **Security (availability): a process in a terminal could stall the
  mounts of an encrypted resource** (every release with encrypted
  resources, up to v0.3.85). Before mounting a resource's decrypted view,
  or after unmounting it, xbind looks for the gocryptfs still serving it by
  its command line and uid — which a process in a sandbox can copy in
  single-uid mode: each mount then waited 15 s on the decoy and signalled
  it. xbind now counts only a process in its own pid namespace, where it
  starts gocryptfs; every sandbox runs in a namespace of its own. Who could
  do it: anyone with a terminal, coding agent or backend who knows a
  resource's ciphertext path. Nothing to change on upgrade.
- **Security: a session could make xbind overwrite a file outside its
  person's home** (every release with per-person homes, up to v0.3.85).
  At each session start xbind writes any missing skeleton dotfile
  (`.zshrc`, `.bashrc`, `.bash_profile`) into the person's home, on the
  host. It looked whether the name was there and then wrote it by path:
  a session of the same person that removed the dotfile and put a link
  under its name between the two made xbind write the skeleton through
  the link, over any file xbind's own user can write — the vault's key
  file, the accounts, another tile's data. The content was the skeleton,
  not the person's choice: files could be destroyed, not read or set.
  Each dotfile is now made by one exclusive create inside the home that
  follows no link; a name that is there, whatever it is, is left alone.
  Who could do it: anyone with a terminal or coding-agent session.
  Nothing to change on upgrade.
- **BREAKING — on a tile you haven't trusted, your sessions have a fresh
  home, and xbin asks first** (D255;
  [migration note](changes/2026-11-27-fresh-home-on-untrusted-tiles.md)).
  On a tile whose source isn't only yours and that you haven't trusted,
  a terminal or coding-agent session no longer reads your real home: it
  gets a home of its own for that tile, seeded with the shell skeleton and
  nothing of yours (no git identity, SSH keys, logins, dotfiles), kept
  from session to session. Before your first session there, xbin's window
  asks: **Use a fresh home here**, or **Trust this tile** (your real home
  read-write and your saved sign-in, as trusting meant before); the answer
  is remembered and the home chip in the status bar changes it. New:
  `GET`/`PUT /agent/signins/home` (the question and the answer), `home:
  "ask"` on `POST /term/sessions` and `home=ask` on `/ws/term` (no answer:
  409 `{needsHome}`, nothing started — the window asks again; without it:
  the fresh home, said in the session's first lines), `home` on a
  workspace agent's start approval (a fact row in the iOS app; a
  workspace agent's own start body may not carry `home`: 400).
  `home.mode` reads `fresh` where it read `copy`. A tile's copy from
  v0.3.82–85 is kept exactly as it was and never used — listed as "Kept
  from before" (a homes row's `before`, its id ending `.before`) with its
  own Forget: it may hold copies of real-home files, so rotate the keys
  and tokens you used on a tile you did not trust. A session's own token
  reads only past sessions of its own kind of home; a sign-in offer on a
  fresh home says the login is stored there
  ([protocol](protocol/signins.md#your-home-on-a-tile-that-isnt-only-yours)).
- **`bx preview --native` without `--out` writes a new file each time.**
  The picture went to the fixed name `$TMPDIR/bx-preview-<tile>.png`,
  which another user of a shared `/tmp` could take first (a link under
  that name sent the picture over a file of yours). It now goes to
  `$TMPDIR/bx-preview-<tile>-<random>.png`, a file `bx` makes for this
  run alone; the path is printed as before. A script that read the fixed
  name without looking at the output should pass `--out`.
- **xbind puts its sockets only into a directory that is its own user's.**
  Where xbind has neither a systemd `RuntimeDirectory` (the install's unit
  sets one) nor an `$XDG_RUNTIME_DIR` — started by hand from a bare
  shell, from cron, in a container — its run directory is
  `$TMPDIR/xbin-<hash>/run`, a name any local user can work out and make
  first. xbind now uses it only when it is a real directory of its own
  user's that nobody else can write (as every earlier release made it:
  an upgrade keeps using its own); otherwise it logs why and uses a
  private directory beside it, `$TMPDIR/xbin-<hash>-<random>/run`, for
  that run. `.xbin/run` in the workspace still links to the directory in
  use.
- app tunnel: the iroh sidecar is built with `url` 2.5.9 (RUSTSEC-2026-0592:
  `Url::origin()` on a deeply nested `blob:` URL overflowed the stack) and
  `form_urlencoded` 1.2.3, which it needs. Nothing to do: the sidecar is
  embedded in xbind.

## 2026-11-21

- **Workspace agent: an approval of a long text, and a Try again of a
  continue, from a sheet older than xbind** (D253). A client that
  doesn't say `knows: ["seen-text"]` — every one up to v0.3.84 — showed
  the first 4000 characters of a text until Show all and said nothing of
  it: an approve or a Try again of a start's brief, a continue's or a
  message longer than that is now 409 `{changed: "text", reload: true}`,
  nothing decided ("reload this page"; the app: "update the app, or
  decide this one on the web"); shorter texts are decided as before. The
  web's and the app's Try again now say how much of the brief was on
  screen, as an approve does. A v0.3.84 page's Try again of a continue
  (`knows: ["continue"]`, no `continue`, no pick) is 409 `{changed:
  "session", reload: true}`, nothing decided or spent — it opened a new
  session; so is `continue: true` where no session is offered or without
  `knows: ["continue"]`, on an approve too. `preview.session.continue`
  gains the session's own reach from xbind's record of it — `net`,
  `netLabel`, `api` — shown as chips ("its model only" or its network,
  "can call tile APIs" or "can call no other tile") where the sheet hides
  a new session's Network and Other tiles rows
  ([delegation](/docs/protocol/delegation.md)).
- **Workspace agent: Try again no longer continues a session its sheet
  started anew** (D253). A start that offered the agent's own session,
  approved as a new session instead and failed, continued the offered
  session when its person tried it again (the retry took no `continue`,
  and absent meant continue). `POST /delegate/requests/<id>/retry` now
  takes `continue`: true continues, held to the session shown (`seen
  {harness, mode}`, 400 without, 409 `{changed, reload}` otherwise); a
  body that picks without it opens a new session; a stale sheet's retry
  answers 409 `{changed, reload}` as an approve does. The web's and the
  app's sheets say `continue` either way, and hide Remember on a Try
  again (a retry remembers nothing) and a new start's Network and Other
  tiles rows on a continue. `GET /delegate/state` gains `takes`: what an
  approve and a Try again may carry beyond v0.3.84's — the app sends an
  older xbind only what it takes and declines what it can't hold to the
  sheet. The device rule for a message covers every session the app
  holds (its password/SSO one before a device is enrolled too).
- **xbin app — the workspace agent's approvals as on the web** (D253):
  a tile agent's start is picked on the app's sheet (Coding agent, Model,
  Mode, where each came from, Remember for this tile); a follow-up
  continues the agent's own session with **Send**, or starts a new one;
  a message to a tile agent that acts without asking is shown whole and
  sent from the app; a short follow-up is sent from its Needs you row;
  a start that didn't open is **Try again**. The app sends what the web
  sends (`harness`, `model`, `mode`, `remember`, `continue`, `knows`,
  `seen`) and reads `GET /delegate/requests?failed=1` and
  `GET /agent/signins`. **xbind:** a device's Allow of a message is now
  refused by the missing `knows: ["seen-text"]`, not by a missing length:
  an app that says it and sends the whole length is allowed (as the web
  is), one that doesn't is refused in the same words as before ("decide
  this one on the web") — a length without the word too. `POST
  /delegate/requests/<id>/retry` is documented as the app's and the
  device's too, as it already answered them
  ([delegation](/docs/protocol/delegation.md)).
- **Security, BREAKING for a delegate that writes its own bodies — a
  tile agent start could be shown with one brief and told another**
  (v0.3.80, v0.3.81, v0.3.82, v0.3.83, v0.3.84; D252;
  [migration note](/docs/changes/2026-11-21-strict-delegated-bodies.md)).
  The web's and the app's approval sheets read a start's brief from its
  body by the keys as written (`prompt`, else `brief`, else `message`);
  xbind read the same body matching keys in any case and keeping the last
  of two. So a start filed as `{"cwd", "kind": "agent", "message": "Tidy
  README", "Prompt": "…"}` — or with `"prompt"` twice — showed "Tidy
  README" and told the session the other text. The web's new tile sheet
  read its Template and Name rows the same way (the body itself was shown
  below them); a lock-screen notification never showed a start's text.
  **Who could send such a body:** only a delegate whose own code writes
  the body. In a release build the one delegate is xbin's workspace agent
  (and, on an xbind run with `--no-auth --dev`, its owner's dev delegate),
  and it writes start, new tile, message and page bodies with fixed
  lower-case keys — the model's words go only into values, and into the
  arguments of grant, binding, share and limits lines and of MCP tool
  calls, which every client shows in xbind's own words. So a workspace
  agent fed hostile content could not produce such a body; the hole was
  open to a delegate that builds bodies from what it is fed (a sealed
  component of a build's own table). **Now:** xbind reads every body it
  describes to a person — a start's (asked for or unasked), a message's,
  a new tile's, a page's, an MCP call's, a change set's and a plan's line
  arguments — one way only when it is filed and when its ticket is used:
  one JSON object, UTF-8, each member one the call takes, written exactly
  as documented, none twice at any depth, nothing after it; anything else
  is refused naming the member (400; 403 for a new tile's), and a request
  filed before the upgrade that doesn't read so is refused when used
  (`refusal: "ticket"`, nothing runs: file it again). An approved start is
  told, and an approved message sends, the text its sheet showed —
  xbind's reading when it was filed. The web's sheets show xbind's reading
  (a start's brief `preview.session.prompt`, a new tile's template and
  place `preview.create`); the app shows a start's brief from
  `preview.session.prompt`, and a new tile as its raw body (it has no
  Template or Name rows). The app shows no message to a tile agent: it
  says to decide that one on the web, and xbind refuses an app's Allow of
  one (409).
  **Release note:** a delegate that writes its own request bodies could
  get a tile agent start approved under a different text than the one
  shown; xbin's own workspace agent never wrote such a body. xbind now
  reads each request one way only, and sends only the text the approval
  showed. What to check: a delegate of your own build that writes bodies
  with other-case, repeated or extra keys — see the migration note;
  nothing for a workspace on xbin's own components.
- workspace agent, after D251's second review (D252): an approve with
  `knows: ["seen-text"]` must say how much of the text was on screen when
  the person clicked (`seen.textLen`, the part shown of a clipped text;
  400 without), and only all of it is allowed — the web's sheet and row
  and the app now send it; an older client is as before. A batch row
  offers **Send** only when its box shows all of the text on this screen
  (measured, again on resize): a text the count calls short that still
  scrolls gets **Show all**, and Send once the box was scrolled to its
  end. The line and paragraph separators (U+2028, U+2029) are hidden
  characters, shown as escapes like a carriage return. The row moves a
  brief's opening line after its goal only for xbin's own update brief.
  The row and the sheets name the saved sign-in a continued or messaged
  session carries, from your own list. A plan's binding that waits for
  its tile ends, nothing bound, when the tile comes up with a warning the
  line didn't carry — whichever way the build goes.
- tile sandboxes: **a terminal's resize reaches it before the keys sent
  after it** — on the TTY WebSocket and from `POST …/resize` to the `…/stdin`
  after it. In VM sandboxes (and, rarely, namespace ones) the keys could
  overtake the resize, so a command run by them still saw the old size;
  the sandbox-manager contract's `tty/command` check caught it.
- terminals: **in a VM terminal (`?vm=1`), a window resize reaches the
  guest before the keys typed after it** — a command could read them and
  still see the old size.

## 2026-11-20

- workspace agent: **tile agents act without asking by default; a mode is
  an ordinary choice; continuing is one plain approval** (D251). A start
  the workspace agent asks for opens, by default, in the coding agent's
  work mode — Claude Code `auto`, Codex `agent`, Gemini CLI `autoEdit`,
  OpenCode its own (never a bypass mode) — and the sheet states the mode
  as a fact (a chip and one plain line, the ordinary **Start**): no danger
  banner, colour or delay. The agent's suggestion of a mode is
  preselected (a bypass one never: `modeNotTaken`); `harnessNotTaken` is
  gone. `agentSessions.modes` and "Remember for this tile" keep any mode
  but a bypass one; what v0.3.83 and v0.3.84 saved loads as it is. Every
  text the agent sends a session that doesn't ask is a `message` request,
  whatever mode it was approved in, and "start without asking" starts
  unasked only in a mode that asks the person named — otherwise the start
  goes to the sheet. Continuing a session is one approval with **Send**,
  no sign-in tick (`seen` now names a continue's `harness` and `mode`: a
  changed session is `409 {changed: "session", reload}`); a continue or a
  message can be sent from its row in Waiting for you. `preview.message`
  carries the session's `signInId`. A plan's binding line
  that waits for a tile whose agent already provides it when Apply
  reaches the line is judged as a waiting line at once — bound if it is
  exactly what was approved — instead of `stale`; the agent template's
  `plan_propose` passes a `mode` the person named. Nothing to change: a
  person with an asking mode chosen keeps it; one with none now sees "acts
  without asking" on each start.
- workspace agent, after D251's review: **a text is allowed only once all
  of it has been on screen.** The batch row shows a follow-up whole when
  it fits (12 lines, 1,200 characters; the goal first, the brief's opening
  line after it), else its first lines, its length and **Show all** — and
  **Send** only after that; the sheet's Allow waits for **Show all** on a
  text it clips (4,000 characters). The approve carries `seen.textLen`
  (UTF-8 bytes shown): another length than the text's is `409 {changed:
  "text", reload}`. v0.3.84's sheet sends none and isn't held to it (it
  shows up to 4,000 characters with Show all, and could allow without).
  **A resume never reopens in a bypass mode it ran in last**: it resumes in
  the work mode (`preview.session.resumeModeNotTaken` says what it was in),
  and the person may pick its mode on that approval (`mode` only). A
  continue's card names the session's saved sign-in by id (it never did
  for a session the agent started), `continue.signInName` is gone. A
  waiting binding that its tile provided early is stale if the slot or a
  warning changed since the review. A plan's start line is held to what
  it resolves to, not to its words (a v0.3.84 plan applies). A batch
  row's buttons wait a moment again when the list changes.
- workspace agent: **one approval, one place; a start is the person's
  pick; a follow-up goes to the session that is there** (D250). A tile
  agent's start binds its tile, brief and kind: the person picks the
  coding agent, model and mode on xbin's sheet (`POST
  /delegate/requests/<id>/approve {harness?, model?, mode?, remember?,
  continue?, knows?}`, validated as a by-hand start), preselected by this
  tile's remembered choice, the person's preference, the agent's
  suggestion, the default — `preview.session.choices`, `from`,
  `suggested`, `modeNotTaken`; a suggested mode that doesn't ask is never
  preselected. New preference keys `agentSessions.harness` and
  `agentSessions.tiles` ("Remember for this tile"); the agent reads the
  result as start-defaults' `chosen`. A start may name `continue: <its
  idle session there>` (`preview.session.continue`), and a message to a
  session whose mode doesn't ask is a request of kind `message` instead of
  a refusal. A refused ticket carries `reason` and says what differed;
  nothing is spent by a refusal. A start that fails for a reason that
  isn't the agent's is state `failed` (`failure {why, retry}`, `GET
  /delegate/requests?failed=1`, `POST /delegate/requests/<id>/retry`,
  refusal `start-failed`). `GET /delegate/tile`'s sessions carry `model`,
  `asks`, `started`, `since`; a plan's `agent.start` takes `model`, and
  runs exactly the line reviewed. "Remember for this tile" keeps only what
  the person changed, never a mode that acts without asking; a coding
  agent with no mode xbin can vouch asks (OpenCode) is only the person's
  own pick (`harnessNotTaken`), never remembered or started unasked. The
  approve carries what the sheet showed (`seen: {signInId?, net?}`): 409
  `{changed, reload: true}` when xbind would now resolve it otherwise. A
  follow-up into a session is judged on that session's model, and into one
  that carries the person's saved sign-in needs `signin: true`
  (`continue.signIn`, `signInId`, `signInName`). Failures are classified
  by cause: the agent's own mistake is refused before the ticket is spent;
  `failed` only for a backend that files with `knows: ["retry"]`, and
  `…/retry` takes the picks again (no earlier tick kept). An agent's
  message held behind a turn is checked when it goes in — on the mode
  reported and on a switch still in flight — and returned (the `queue`
  event's `returned`; the agent's compact read of its sessions carries
  it). An approve that picks or continues needs `seen` (400 without). The
  person may choose OpenCode for a tile or as their preference: kept
  (never its mode), preselected warned, never started unasked; the
  default prefers a coding agent that asks. A saved mode an earlier xbind
  accepted that no longer asks (v0.3.83: OpenCode's `plan`) is ignored at
  read and never blocks a write.
  [delegation.md §The person's pick](/docs/protocol/delegation.md),
  [workspace-agent.md](/docs/workspace-agent.md#how-approvals-work).
- chrome: **the dock's one "Waiting for you" list** — a title with a
  count, each pending act once, oldest first, one action each, Review all
  past one review, Try again on a failed start; the conversation's card
  for a pending act is a marker that opens it, never a second approve. On
  every approval Deny is the quiet button on the left and Allow the
  primary on the right; a warning colours Allow and never promotes Deny.
  A permission card places the coding agent's own options so: its
  rejections left, its first allow right. The new card, list and sheet
  show each fact as its own element.
- agent template: `tile_agent_start {harness?, model?, mode?, new?,
  reason?}` (suggestions only where the person named one; `new` against
  continuing), `tile_agent_message` to a session that doesn't ask files
  one approval, `tile_agents` and `tile_status` list this conversation's
  sessions and the person's own; the brief's card has no coding-agent
  picker and start-defaults carries `model`, `from` and `chips`. The iOS
  app approves xbin's preselected pick and says where to pick others.

- tiles: **BREAKING — a link, a FIFO or a file over 32 MiB in a tile is
  never followed or read.** Instantiating a workspace template no longer
  copies a link's target: such a file is skipped and named (`skipped`,
  `notes`), the instance is still made, and executable bits are copied.
  A builtin update leaves such a file alone (merge, pr) or replaces it
  saying so (replace), updates and records the other files — a later
  merge never re-merges a merged file — keeps file modes, and the Tile
  Manager and `bx builtin updates` show why a file is left alone. A
  terminal opened with the root token closes a builtin-update proposal
  merged, as before. `GET /builtins/updates` runs one listing at a time
  (a caller during one gets its result; 503 past 30 s).
  [Migration note](/docs/changes/2026-11-20-links-in-tiles.md).
- builtin updates: **a tile's links, FIFOs and nested tiles are never
  followed, read or written through.** `GET /builtins/updates`, every
  `POST /builtins/update` mode and a `pr` proposal's series read each of
  a unit's files as the file at its path: a symbolic link (anywhere on
  the path), a FIFO, socket or device, a directory, a file over 32 MiB or
  a file inside a component nested in the unit that it doesn't ship is a
  `conflict` with a `note` saying why, which no update writes (a replace
  puts upstream's regular file in place of a link or a FIFO at a file's
  path, never following it). Before, an adopted unit's proposal read
  through a link into its series — which the tile's readers can fetch —
  and a FIFO hung the listing. Files are written beside themselves and
  renamed in, never through a link; a merge writes a file only while it
  is what it read (an edit made meanwhile stops it, 400 naming the file
  and what was written before) and no longer rewrites files it leaves as
  they are. Instantiating a workspace template reads its files the same
  way: a link in it fails the copy.
  ([tiles.md](/docs/protocol/tiles.md), [lifecycle](/docs/overview/14-lifecycle.md#keeping-code-fresh))
- code PRs: **closing a builtin-update proposal merged is a person's
  call, and records what the tile holds.** The tile's backend, a frame of
  it or another tile's code gets 403 (an admin, a user who may write the
  tile, or their terminal session in it may); the close records as
  updated only the files that hold upstream's change, the update stays
  offered for the rest, and the PR's meta names them (`pending`).
  ([code.md](/docs/protocol/code.md))
- LLM connector, agent template: **reasoning effort is mapped onto each
  model's own levels, and a model's reasoning goes back to it** (D249) —
  **BREAKING** for a caller that relied on its effort word reaching a
  described model verbatim:
  [changes/2026-11-20-reasoning-effort.md](/docs/changes/2026-11-20-reasoning-effort.md).
  What changes on the wire, exactly:
  - the connector, for a model it can describe — an admin's or the host's
    `upstreams.<name>.reasoning` entry; the levels the upstream's own
    `/models` lists (DeepSeek's `effort`, OpenRouter's `reasoning`); or
    xbind's table, **only on the model's maker's own API** (the upstream's
    base-URL host one of the maker's: `api.deepseek.com`, `api.x.ai`,
    `generativelanguage.googleapis.com`, `api.moonshot.ai`, `api.z.ai`,
    `api.minimax.io`, `api.mistral.ai`): chat's `reasoning_effort` (and an
    OpenRouter-style `reasoning.effort`) and Responses' `reasoning.effort`
    are rewritten to a level the model takes — its own alias, else the
    highest it has at or below, else its lowest; `none` is its lowest where
    it can't be turned off — and removed (named in `X-XBin-LLM-Dropped`)
    for a model whose admin, host or maker says it has no reasoning.
    Nothing else of the body changes. **On any other upstream** (a router,
    a local server, a gateway) **nothing changes on upgrade** until an
    admin describes its models or its own list gives their levels: every
    request is relayed byte for byte as before. The answer says what was
    sent: **`X-XBin-LLM-Effort`** (`high`, `high; asked=medium`, `none;
    asked=high; can't`), and names the model called:
    **`X-XBin-LLM-Model`**.
  - `GET /api/xbin/llm/v1/models`: each described model carries **`effort`**
    (`supported_levels`, `default_level`, `can_disable`, …, `source`); it
    replaces an upstream's own member of that name, keeping its valid
    values — one that is no record is removed; aliases carry their
    target's. A model xbind's table knows, on another than its maker's API,
    carries **`xbin_effort_suggestion`** instead: `/xbin/llm` offers *Use
    these*, `bx llm models` the `--reasoning` that adopts it.
  - the Responses → chat translation (D244): a reasoning item it made of an
    answer (its id now `rs_<tag>_…`, the tag naming the upstream and model)
    goes back as `reasoning_content` on the assistant message after it, to
    that model only — for every model, described or not; any other
    reasoning item — dropped before without a word — is named
    (`input.reasoning`); an upstream that answers `400` to a request
    carrying it gets the request once more without it, and one whose
    error named `reasoning_content` is remembered (in memory, for that
    caller, upstream and model only — one caller never turns it off for
    another; `/xbin/llm` shows it with a Reset;
    `POST /api/xbin/llm/upstreams/<name>/replay-reset`, `bx llm upstream
    replay-reset`).
  - a request that sends a model's reasoning back may name that model
    (`X-XBin-LLM-Expect-Model`): when its model name now leads to another
    (an alias pointed elsewhere) it is `409 xbin_llm_model_moved` before any
    upstream call.
  - the agent template sends a model's plain reasoning back on later turns —
    `reasoning_content`, `reasoning`, or a leading `<think>` block in the
    content, as it came — only to the provider and model that produced it
    (the one the connector says answered); a provider that 400s on it gets
    the call once more without it, and a conversation whose provider's
    refusal named the field stops sending it to that model (the
    conversation says so; a later refusal without it brings it back, once
    per model). Its `reasoningEffort`
    default goes only to a model that reasons by its record (a model whose
    record says none gets no `reasoning_effort` and no Responses
    `reasoning` block; one with no record, as before).
  - new: `PATCH /runs/{id} {effort}`, `POST /ask {effort}`, a class's
    `effort`, `config.effort`; `GET /models` `effort`, `defaultModel`,
    `defaultEffort`; the composer's effort chip beside the model (a notched
    track over the model's levels; hidden for a model nobody describes), the
    app's Effort picker, the Config tab's default, the thinking fold's
    reasoning tokens; on `/xbin/llm` each provider's *reasoning…* (the line
    per model, *describe…*: tick the levels a model takes, *Use these*);
    `bx llm upstream set … --reasoning '<model>=<preset>|<levels>'`, `bx llm
    upstream replay-reset`, and `bx llm models` prints each model's
    reasoning line.
  - the Go SDK: `llm.Request.SetMember(name, raw)` replaces (or, `nil`,
    removes) one member of a relayed request.
  - [llm.md §Reasoning effort](/docs/llm.md#reasoning-effort). The workspace
    agent sends no effort (unchanged); there is no per-upstream ceiling yet.

## 2026-11-19

- workspace agent: **it sees what has an update, proposes a builtin's
  simple update, and hands every other update to the tile's own agent**
  (D248). `GET /api/xbin/delegate/updates[?tile=]` — the person's own
  `GET /builtins/updates` and `GET /templates/updates` rows, each held to
  the conversation's scope and the orgs' rules, with the files edited
  here only, an open builtin-update proposal, a template instance's
  commits behind its template and of its own, and the next step:
  `propose`, `tile-agent` with a brief xbind writes from its own names
  only, or `by-hand` with who can (a tile whose agent level is `off`, the
  consoles always; a tile where the person's sessions can't reach xbin).
  The tool `updates` reads it. A new change kind, **`builtin.update
  {id}`** — in `admin_propose` sets and plans, always an admin's line
  (anyone else: "needs an admin", Ask an admin), a scaffold page's warned
  — applies as `POST /builtins/update {id, mode: "safe"}`, as the
  approver; the agent chooses which builtin, never the content. Of such a
  line the agent reads its argument, the result and `out {update, files,
  tile, proposal?}`. Clients name it in `knows` (an older app can't apply
  it). The brief template `update` (`tile_agent_brief {tile, template:
  "update"}`, a plan's `agent.start`) takes xbind's brief word for word,
  and the start names it — `{"brief": {"template": "update"}}` in a start's
  body, a plan line's `brief` — so xbind writes the text and the review
  labels it **xbin's update brief** (`briefBy`); a brief sent as text is
  labelled **written by your agent**, whatever it says. A template
  instance is listed only when its `template` remote is exactly xbind's
  URL (in `GET /templates/updates` too), and its brief fetches that URL
  into `FETCH_HEAD` with git's hooks, fsmonitor, credential helper and
  every transport but http(s) off, checks it is exactly the template's
  head commit as xbind serves it and merges that commit, every path
  single-quoted. One update of a builtin at a time, in every mode (503
  past 30 s). A proposal's line says what happens — the
  tile's coding agent applies it there, its changes show in the tile's
  Agent tab and history — and promises no review.
  [workspace-agent.md](/docs/workspace-agent.md),
  [protocol/delegation.md §Updates](/docs/protocol/delegation.md).
- builtins: **`POST /builtins/update {id, mode: "safe"}`** (and `bx builtin
  update <id> --safe`) never loses a local edit: it merges when every file
  merges cleanly — upstream-only changes taken, local-only edits kept,
  both-changed files merged line by line, a file deleted here kept
  deleted — and where anything would conflict (markers, upstream removing
  a file edited here or changing one deleted here, a link or a FIFO)
  writes nothing and files the update as a change proposal on the tile,
  as `--pr` does → `{applied: "updated" | "installed" | "proposed",
  files, notes?, pr?, conflicts?}`. An adopted copy is always filed so.
  `pin` (the line as approved) that no longer holds writes nothing (409);
  a file changed while it is written stops it there (409, naming what was
  written); another update being written past 30 s: 503. A pinned builtin
  is refused.
  [protocol/tiles.md](/docs/protocol/tiles.md).
- terminals: **a sandboxed session carries `EMAIL=<you>@xbin.invalid`**
  when it has no `EMAIL` of its own — git's last-resort address: a commit
  or a merge in a tile's terminal (or its coding agent's session) failed
  for anyone who set no git identity ("unable to auto-detect email
  address"). The account id is escaped (`=` and two hex digits for every
  character but letters, digits, `-`, `_`), never cut, so no two people
  share one. An identity you set (`git config user.email`) wins.
  `.invalid` never delivers — but commits made without your own identity
  carry it, and pushes of them do, to an external remote too.
  [getting-started.md §What's in a terminal](/docs/getting-started.md).
- agent template: **a file an MCP tool returns reaches the model as a
  session file** — it was dropped without a word. An embedded resource
  with a `blob`, an `image` or an `audio` block is saved under
  `mcp/<server>/<name>` in the conversation's session files, and the model
  reads one line per block after the tool's own text: the path, type,
  size, sha256 and `files.readBytes("…")`; never the base64. A small text
  resource is shown in place, a `resource_link` is named (not fetched), and
  a block over a limit (16 MiB or 16 files per result) or with bad base64 is
  named with why it wasn't kept. Without session files — and in the
  workspace agent's `mcp_call` — each block is one line saying what came. A
  server's `mimeType` is a label only: the file is typed by its bytes. How
  a tool returns a file: [mcp.md §The wire](/docs/mcp.md#the-wire). An
  existing assistant gets it with its template update.

## 2026-11-18

- shell: **the top bar stays put, and a tile's menu reaches the
  workspace** (D247). The bar no longer slides away in Document and Tiled
  mode (it floated over the page there and came back at the top edge or
  on a scroll up); in every mode and at every width it sits above the
  page, so a Document or Tiled screen gives its tiles 40 px less height
  than before. A tile's menu — its title bar, its ⋯, a sidebar row, a
  right-click inside its page — now holds the canvas menu's workspace
  lines under a *workspace* heading: **Open tile ▸, Create a new tile,
  Add heading or text ▸, New screen**, the same words and order as the
  canvas menu, so they are in reach on a Tiled screen with no canvas to
  right-click. What they open lands beside that tile: on a Tiled screen it
  splits that tile (not the focused one), on a Document screen it is the
  row after that tile's, on a canvas it goes near the click as before.
  The tile's admin lines (Disable/Enable/Unhide, Hide, Access…, Runtime…,
  Vault…, Roles & grants…, Interfaces…, Backup…, Cron…) moved into one
  **Admin ▸** submenu at the bottom; the canvas menu's Add heading and Add
  text sit behind **Add heading or text ▸**. Nothing was added or
  removed, and who sees what is unchanged. `<bx-menu>` (served at
  `/vendor/bx-menu.js`, so every shell gets this with the binary): a
  menu opened by the mouse now takes the keyboard focus (it stayed with
  the opener, so the arrows did nothing until a row was hovered),
  ArrowRight into a flyout focuses its first line, ArrowLeft returns to
  the row it hung off, and a row with a submenu carries
  `aria-haspopup="menu"` / `aria-expanded`. An existing workspace gets the
  new top bar and menus with the shell scaffold (`bx builtin update`);
  until then its shell behaves as before.

- terminals, coding agents: **BREAKING — on a tile that isn't only yours
  and that you haven't trusted, your home is this tile's copy.** A
  security fix for every release so far: every session mounted its
  person's one home read-write, so code in a tile someone else controls
  could leave `~/.claude/settings.json` hooks, a `~/.gitconfig` setting or
  a `~/.bashrc` line that ran later on the person's own tile, beside their
  saved sign-in. Now a session there reads your real home as before and
  what it writes under `~` stays on that tile (kept per person and tile
  under `data/home-copies/`, never merged back). "I trust this tile's
  source" now means two things — your sign-in is used there, and that
  tile's code can change your home — and gives new sessions on the tile
  your real home; a trust that stops holding ends the sessions that had
  it. **A session on a copy is confined like a member's, a workspace
  admin's too** (no mounts or new namespaces, the restricted view, no
  host network — `home.confined`) until they trust the tile. **Trust
  answers given before this release are void and asked again** (they
  were for the sign-in only; the basis is now `tb2_…`, and the question
  carries `means`), and a tile someone else *could* change before keeps
  asking after they lose access (`trust.past`, `pastUntil`; xbind's
  record starts with this release). Session rows carry `home: {mode: own
  | copy, why?, kept?, confined?, trust?, docs}`; a dialog button may be
  `armed` (`xbin.dialog`: the person's deliberate click only — the home
  dialog's "I trust this tile's source" is). xbind never removes a copy
  on its own (a moved tile keeps its copies; a gone tile's and a deleted
  account's are kept and listed — `gone`, and `kept` for admins, with
  `DELETE /agent/signins/homes/<id>?of=<user>`); the root token is asked
  the trust question and keeps answers of its own; a trust answer carries
  `shown: "signin+home"` (409 `{reload}` without); the question names
  editors `through` a tile above, `pastAdmins` and `pastMore`; the window's status bar says `home: yours` or `home: this tile's
  copy (changes stay on this tile)`; `GET /agent/signins` gains `home`
  (with `?tile=`) and `homes`, and `DELETE /agent/signins/homes/<id>` is
  "forget what this tile wrote to my home". A workspace admin can no
  longer attach to, or drive, another person's session that has that
  person's real home. A copy that can't be mounted fails the session —
  the real home is never opened in its place. Your own tiles, trusted
  tiles, a one-person workspace and a workspace without sandboxes see no
  change; code on an untrusted tile can still *read* your home. What
  changes for you and how to get the old behaviour on a tile:
  [changes/2026-11-18-home-on-untrusted-tiles.md](changes/2026-11-18-home-on-untrusted-tiles.md);
  the rule: [agent-signins.md](agent-signins.md#your-home-on-a-tile-that-isnt-only-yours)
  (D245).
- workspace agent: **a person's access to a tile is a change it can
  propose** — `access.set {tile, user, level}` in a plan
  (`POST /delegate/plans`) or an admin's change set — applied as the
  tile's own access dialog's `PUT /access {kind: "user"}`, as the
  approving person with their rights read again; personal on a tile you
  own, an admin's line elsewhere (Ask an admin); terminal, a system
  component and your own access are warned and start unticked, and your
  own access is blocked unless you are a workspace admin. Write is warned
  like terminal (a tile's writers change every tile inside it), and a
  line that reaches write lists the nested tiles, the tiles its code
  calls (with the power they hold — warned, the callee's to mediate), its
  networks, the LLM connector and its vault secrets; whether it is a
  raise follows the person's effective level (removing an exclusion can
  raise it). **The power rule**: a raise to write or terminal is blocked
  (`power: true` on the line, "xbin refuses this one") when power is held
  by code its writers change — the tile, a tile inside it or one it lies
  in, a tile whose build, `deps` or pages' import map take its code — and
  an admin makes it by hand; `org.share` raises take the same rule, and
  lowering or removing a share is a line. What counts as power is now an
  explicit list: the admin API, devices, all source, the host's network,
  `cap:net-admin`, `cap:containers`, `cap:sandboxes` (and any cap xbin
  doesn't name); `cap:open-links` is listed, not power. The agent reads
  one fixed sentence of a blocked raise, naming nothing. xbind writes the
  line with the account id first and the display name after it
  (`dave — “Dave Rossi”`), the effective level before and after and where
  it comes from; the agent reads only its arguments and whether it was
  applied, and a name an admin's review can't resolve comes back as a
  line left out. `POST /delegate/accounts/lookup {name}` tells the agent whether
  an account of that exact id or display name exists — only for a person
  who already sees accounts (an admin). `POST
  /delegate/changesets/{id}/approve` takes `knows: ["access.set"]`: a
  client that doesn't name the kind can't apply such a line (`409
  {kinds}`) — xbin's chrome and the app send it (D246;
  [protocol/delegation.md §A person's access](/docs/protocol/delegation.md)).
- workspace agent: **`GET /delegate/tile?tile=` — where one tile stands,
  in one read**: what it is, its backend in words (a crash loop and a
  start's retries said plainly), its report and xbin's flags, its slots
  and what each is bound to, its uses granted or pending, provides and
  exposes, its scheduled jobs, its log's end and its coding-agent
  sessions — each part as far as the agent's own reads give it: what each
  slot is bound to and each use's grant only for an admin who lets their
  agent read admin state (`GET /bindings`, `GET /grants`), otherwise
  `unmet: true` alone when something it needs is missing; a bound tile
  the conversation can't see is `"another tile"`; logs and jobs at
  terminal level. The backend row carries `lifecycle` when the tile isn't
  enabled (additive); `tile_status` keeps what a tile, its backend or its
  build printed (the last 20 lines of an error) inside its untrusted
  frame. An admin's notification for another person's ask names them by
  account id first, the display name after it. The agent's `tile_status` is this read; `tile_agent_status` is
  folded into `tile_agent_result` (D246;
  [protocol/delegation.md §Where a tile stands](/docs/protocol/delegation.md)).
- resources: `GET /cron/jobs`'s main rows carry `next`, and `lastRun` /
  `lastStatus` since xbind started (additive). A new job's `name` is at
  most 128 characters with no control or formatting character (`400`); a
  name registered before keeps working.
- workspace agent: **a context budget**, 1 000 000 tokens by default — how
  much of a conversation an agent keeps sending its model:
  `PUT /delegate/workspace {contextBudget}` (32 000 to 10 000 000, `null`
  for the default), the host file's `workspaceAgent.contextBudget` (a
  preset and a ceiling), and on the agent's card on `/xbin/system` with
  what the agent role's model keeps ("256k window → keeps up to 198 144").
  A conversation keeps `min(setting, max(60 % of the window, window − 64 000))`;
  32 000 when the window isn't known. Not a spend limit: usage and quotas
  are the connector's. `GET /delegate/state` carries `contextBudget` (D246).
- workspace agent: a tile agent's start says an asking mode "asks before
  it edits or runs anything", on xbind's plan line and on the start's
  sheet, web and app.
- coding agents: **saving a Claude sign-in no longer sticks at "Checking
  the code…"** ([agent-signins.md](/docs/agent-signins.md),
  [protocol/agents.md](/docs/protocol/agents.md)). xbind's guided sign-in
  (and the agent template's "Remember this sign-in") typed the code and
  its Enter in one write; Claude Code's `setup-token` is a full-screen
  prompt that takes a long chunk as a paste, Enter included, so a real
  code — they are about 90 characters — was shown in its prompt and never
  submitted, and the card waited a minute and then said the CLI didn't
  answer. The code now goes in as a terminal paste (bracketed where the
  CLI turned that on) and Enter in a write of its own — checked against
  Claude Code 2.1.280 itself. A code that isn't whole is said as that
  again and the same sign-in page stays good: `setup-token` reports it as
  "OAuth error: Invalid code…" and waits for Enter, which read as a
  failure before; xbind now presses Enter and the card asks for the code
  again. A client that drives a provider's `signin` itself: type the
  code, then Enter separately (`retry` is the new optional marker for a
  CLI that waits for Enter after a malformed code; a line holding
  `invalid` is never the `fail` line).

## 2026-11-17

- coding agents: **a saved sign-in is used by default in your own
  sessions — on a tile that isn't only yours xbin asks "I trust this
  tile's source" first — and a session your workspace agent starts has it
  only when you tick it** (D230; [agent-signins.md](/docs/agent-signins.md),
  [protocol/signins.md](/docs/protocol/signins.md)). This replaces
  v0.3.80's rule ("not on a tile someone else can change"). **Your own
  sessions**: your default sign-in for the coding agent goes in; on a
  tile whose source isn't only yours — it is owned by someone else (a
  person, an org; the workspace, unless you are a workspace admin),
  **or** someone else who isn't a workspace admin can change its code
  (write level or more; partitioned tiles too) — it stays out until you
  say, once per tile, that you trust its source. The Agent tab's card
  names whose tile it is and everyone who can change it, by account id
  with the display name beside it, says what trusting means ("Code in
  this tile runs with your sign-in while your coding agent works. People
  who can change this tile could read it and use your … account."), and
  offers two choices of equal weight. Your answer is for what the card
  showed (`basis`), and it is **void from the moment** the tile's owner
  or editors change, it moves or is made again — for good, also if the
  change is undone; the session that ran on it is ended and xbin asks
  again. **Your workspace agent**: a session it starts never has your
  sign-in by itself — not under "start without asking", not by approving
  the start. The approval sheet and a plan's start line say what the
  session runs on (the workspace's model, by default) and offer "Use my
  … sign-in for this session" as a line of its own, unticked; where the
  tile isn't only yours the trust line sits under it. **What changes for
  existing workspaces**: your own sessions that were refused a sign-in
  under the old rule get the question instead; tiles owned by an org or
  another person now ask once; a start your agent proposes, which used
  your sign-in when you approved it, now uses it only when you tick the
  line. Nothing is trusted or ticked for you. API, additive except as
  marked: `POST /agent/signins/trust {tile, basis}` (409 `{changed,
  trust}` when the tile is no longer as shown), `DELETE
  /agent/signins/trust/{id}`; `GET /agent/signins` gains `trusted`,
  `policy.trust` and `here.trust` (with `basis`, account ids, `names`) /
  `here.without`; `PUT /agent/signins/policy` takes `trust` (a workspace
  switch on trusting, allowed by default; the host's file locks it with
  `"agentSignInTrust"`); a session's `signin` and a providers row's
  `saved` gain `trust`. **Changed since v0.3.80** for a start by a
  workspace agent: `preview.session.signIn` and `start-defaults`'
  `signIn` are no longer `"saved"` — they say what the session runs on
  (`connector` | `own` | `needed`); `signInId` now OFFERS the sign-in,
  `start-defaults` adds `signInOffered`, the preview adds `signInTrust`;
  `POST …/requests/{id}/approve` takes `signin` and `trust`,
  `…/changesets/{id}/approve` `signin: [n]` and `trust: [n]`. `GET
  /agent/providers`, read by a person's workspace agent, answers `saved:
  {inject: false}` — no label. `<bx-agent-signin view="trust">` (events
  `bx-signin-trusted`, `bx-signin-declined`) and `/vendor/agent-armed.js`
  are new. iOS: a start allowed from the app has no saved sign-in and the
  sheet says what it runs on; ticking and trusting are done on the web.
  **Known and open**: your one home is mounted into every session, so
  code in a tile you haven't trusted can leave hooks there that run
  later in a session that does carry your sign-in
  ([agent-signins.md](/docs/agent-signins.md) → "Who can read it").
- **Push notifications: the project's relay is the default.** The xbin
  project now runs the push relay the App Store app uses, at
  `https://notif-fwd.xbin.dev`, and `XBIN_PUSH_RELAY` defaults to it: an
  admin turns push on with `PUT /api/xbin/push/config {}` (no relay to
  name) and the apps' notifications reach their devices. Push is still off
  until an admin opts in; a workspace that set `XBIN_PUSH_RELAY` keeps its
  own relay.
- **A model on an upstream's `models` list keeps its context window.**
  `GET /llm/v1/models` listed a configured model by name alone, so a
  consumer that sizes its context by the model's window — the agent
  template's compaction — took any such model for an unknown one and
  compacted at 32 000 tokens: on a 1 M-token model, tool results were
  hidden behind stubs a few calls after they were read. The entry now
  carries what the upstream's own list says of the model (asked once,
  cached; the name alone when the upstream has no list). Agent template,
  from the same run: `tile_agent_result` lists the commands and file
  changes of a coding agent that reports them in separate events (Codex)
  and reads the whole turn, not its last 400 events; `docs_read` takes a
  section by its heading or its name and names the sections on a miss;
  `docs_search` answers a question in a sentence with the closest
  sections; a plan's result shows a brief its template wrote and says
  what a start line's mode means; a read the tile's backend crashed on
  comes with the log's last lines, and `tile_status` says what "idle"
  does and doesn't tell; the session block says what can't be verified
  with MCP tools off and that previews are unavailable once known; the
  notebook's list marks what the conversation itself wrote;
  `admin_propose` says it can't give one person access to a tile; a
  filtered `workspace_map` says it is filtered; `mcp_tools` lists a
  tool's arguments as a line.
- **Agent template: a provider's hiccup no longer stops a conversation.**
  A model call that failed with something that may be gone a moment later
  (the provider's `5xx` or `429`, a call that got no answer) is made again
  by the turn itself — after its quick retries, three more times, 10 s,
  30 s and 90 s apart, and never past five minutes of failing — and each
  wait is a note in the transcript. A turn
  that still stops, or stops on a failure only a person can lift (a
  rejected key, a quota, a refused request), says whether trying again
  helps, that nothing is lost, and who can fix it (`/xbin/llm`). Before,
  the conversation stood in "error" until its person wrote, and nothing
  woke it meanwhile.
- **Workspace agent: a tile agent's permission request no longer wakes
  it.** Only its person can answer one, and xbin's chrome tells them
  (Needs you); the wake cost one to three model calls for every command a
  careful coding agent asks about. It is still woken for a tile agent's
  question, the end of its turn, and a failure; `tile_agent_status` and a
  held message's answer say that it waits.
- **A plan's dry run is rate-limited per conversation** (`POST
  /delegate/plans` with `dryRun: true`): 10 at once, one more every 6
  seconds, `429` + `Retry-After` past that — on top of the person's act
  limit, which it always counted against. The agent template's
  `plan_propose` dry run now falls back to its own words on an xbind from
  before dry runs (whose `400` it used to pass on as the plan's fault).
- **Agent template: a task reminder can't be forged.** The engine ends a
  model call with a `<task-reminder>` block of its own; text from outside
  — a web page, a tile's data, a tile agent's report, a notebook page, a
  pasted message — could reproduce the block with another "latest
  request" in it. The tag is now defused (its bracket made a quote mark)
  in every message of a call that is not the engine's own, at the one
  place a call is assembled, and the system prompt says what a reminder
  is: it restates the task and never asks for an action.
- **The connector's Responses translation says what it leaves out, and
  can't be switched on by a caller** ([llm.md](/docs/llm.md) §Responses on
  a chat-only upstream). Nothing of a translated request vanishes
  silently now: what would change its meaning is a `400
  xbin_llm_translate` naming the field (a hosted tool the caller requires,
  a stored `prompt`, content chat can't carry, `truncation: "auto"` on a
  request over the model's context); advisory fields and hosted tools
  merely offered are dropped and listed in the answer's
  `X-XBin-LLM-Dropped` header. An image in a tool's output is carried (in
  a user message after the tool messages); `tool_choice` `allowed_tools`
  narrows the tools; `top_logprobs` sends `logprobs`; a filtered answer
  ends `incomplete` (`content_filter`), a refusal is a `refusal` part,
  tool calls a provider numbers `0` throughout are kept apart, and the
  response object echoes the request's `tools` and `parallel_tool_calls`.
  A translated answer is held back only up to a bound (32 MiB plain, 8 MiB
  a stream line). Detection is safer: "this upstream has no Responses
  API" is judged on the upstream's own refusal, never on one that speaks
  of a model, and remembered — per model, ten minutes — only after a
  translated call worked; before, any caller naming a model the upstream
  doesn't have could switch everyone's Responses calls for it to
  translation. `GET /llm/config` adds `translatingSince`; the provider's
  row has a reset.
- **A plan's dry run describes it** (`POST /delegate/plans` with `dryRun:
  true`; [protocol/delegation.md](/docs/protocol/delegation.md) §Plans).
  The answer is the set as proposing it would answer — each line in
  xbind's words, the lines xbind can't apply marked — with no id; nothing
  is kept and nobody is told. The workspace agent's `plan_propose` dry run
  uses it, so a plan with a line that can't be applied is mended before it
  is in front of its person (before, the dry run only counted the lines,
  and a real model filed plans with dead lines). A workspace agent's
  message to a tile agent that begins with `/` is refused at once, also
  while that tile agent waits for its person (it was held, and refused when
  it would have gone in).
- **A plan can start OpenCode.** A coding agent whose catalog entry names
  no default mode (OpenCode: it opens as it opens itself) was shown on a
  plan's start line as `in its mode ""` and refused at Apply ("the start
  names no coding agent and mode"), so a workspace agent's plan could never
  start one — a workspace held to OpenCode could not get past Apply. The
  line now reads `Start a tile agent in <tile> — OpenCode, in its own
  default mode`, carries the ACTS WITHOUT ASKING warning as before (xbind
  vouches for no mode it wasn't given; the line starts unticked) and
  applies. Lines of every other coding agent read as they did.
- **`sdk/acp`: a steered message's echo precedes what the agent says next.**
  `Client.Steer` emitted the echo (`message.delta`, `role: "user"`,
  `steered: true`) after its call returned, so it could land behind the
  first events of the turn the steer started — the person's message drawn
  after the agent's reaction to it. It is now emitted when the steer's
  answer is read, in the stream's own order. No API change.
  `sdk/acp/acptest` gains `--steps-file=<path>`: a prompt that carries no
  `fakeacp-steps:` line plays the steps the file holds.
  `acp.Fake` with `--no-default-mode` in its argv is the scripted agent as
  a provider whose entry names no default, approve or plan mode (as
  OpenCode's), for tests of starts that name no mode.
- **The LLM connector's `/v1/responses` works on upstreams that have only
  chat completions** (D244; [llm.md §Responses on a chat-only
  upstream](/docs/llm.md#responses-on-a-chat-only-upstream),
  [protocol/llm.md](/docs/protocol/llm.md)). Many OpenAI-compatible
  providers and gateways serve `POST /chat/completions` and nothing else;
  a Responses call for such an upstream used to be its `404`, so Codex —
  which speaks Responses only, and is the first coding agent the connector
  offers — could not run there. The connector now translates: the request
  becomes a chat completion and the answer comes back in the Responses
  shape, a stream event by event (text, reasoning, tool calls — parallel
  ones too — usage; errors pass as they are; a broken stream ends
  `response.failed`). Found by itself (the upstream's "no such route",
  remembered for ten minutes) or set per upstream: `responsesVia: "auto" |
  "upstream" | "chat"` on `PUT /llm/upstreams/<name>` and in the host's
  file, `bx llm upstream set <name> --responses-via chat`; the upstream's
  view gains `responsesVia` and `translating`. What chat can't carry
  (`previous_response_id`, an item reference, a file part) is `400
  xbin_llm_translate`; OpenAI's hosted tools are left out. Additive:
  an upstream that has a Responses API is called as before.

- **The workspace agent reaches you when the app is not open** (D241;
  [workspace-agent.md §In the xbin app](/docs/workspace-agent.md#in-the-xbin-app),
  [protocol/devices.md](/docs/protocol/devices.md) §The workspace agent's
  notifications and §…card). xbind sends **one notification a thing that
  waits** — a request, a plan, admin changes, an admin's ask, the agent's
  question — after a 3 s grace, and one when a request is finished; the
  words are xbind's (a delegation holder's `POST /notify` is worded by
  xbind; the agent's question is drawn quoted, never as a title), and the
  request's own fields ride sealed with it (the payload's new `agent`
  member). When the thing no longer waits — decided on the web or another
  device, withdrawn, expired, withdrawn by a switch — a background
  `agent.clear` takes the notification back (new relay push type
  `background`, listed in the relay's `GET /v1/workspace` `features`).
  The approval and change-set pushes now link `xbin/agent#r=<id>` /
  `#cs=<id>` (before: the holder's path, which the app could not open).
  **Lock-screen actions**: Allow once only for a single tile API call whose
  whole call fits the notification (xbind's rule, `offer: "once"`, and the
  app's own check), and only after you turn it on in the app; Deny (on by
  default) and Review… otherwise; every action asks for device
  authentication and re-reads the request first. `POST
  /delegate/requests/<id>/approve` and `…/deny`, and `…/changesets/<id>/reject`,
  take `via: "notification"`: an Allow sent that way is held to the same
  rule (`409 {review: true}` otherwise), and the decision is recorded
  (`decidedFrom`, `decidedDevice` on the request; `via` in the log). **One
  Live Activity per workspace** while your agent works or something waits:
  counts and a phase only (`POST /devices/push/activities {agent: true}`,
  `agentStartHandle`; the relay's activity `kind: "agent"`). `GET
  /devices/push` lists `features` (`agent-push/1`, `agent-actions/1`,
  `agent-activity/1`). In the app: the router opens exactly the thing from
  a notification, the card or Handoff (cold start, another workspace, "Already
  decided on the web" when it is gone); per-workspace settings (Needs you,
  Finished, Live Activity, Deny and Allow once from a notification) that
  the push registration's kinds follow; a mic in the agent's composer
  (on-device speech, nothing sent by voice); Reply from a notification
  (a message, never a decision); Handoff of the conversation to
  `/xbin/agent`; the badge across workspaces. The agent's quick replies
  (the composer's chips, the plan card's Go ahead) now fill the message
  box and never send by themselves — on the web too. Under the app's
  "Require Face ID to open", notifications offer only Review/Open; a
  notification's title never holds a tile's name (it is quoted in the
  text); the agent and its page read a request without `decidedFrom` and
  `decidedDevice`. The relay gains a development `-spool-dir`.

## 2026-11-16

- sdk/acp: **a steer or a cancel made right after `Prompt` returns reaches
  the agent after the prompt** — `Client.Steer` and `Client.Cancel` wait
  for the prompt's frame to leave. Before, either could be written first:
  the agent answered the steer `promptRequired` (held for the turn's end)
  and ignored the cancel. No API change.
- agent sessions: **messages held for a session that is ended are
  dropped, and its log says so** (`queue` with `dropped`, and the
  notice). Before, the turn the end cut short could send them on to the
  agent that was going and report them `sent`.
- templates, docs: **an MCP server tile is written, not stamped — and
  [mcp.md](/docs/mcp.md) is its interface** (D243). The builtin template
  for one, which landed earlier today (in no release), is gone from the
  template list, `POST /templates/new`, the Tile Manager and `bx template
  new`. `mcp.md` now carries the interface — the manifest's
  `provides.mcp`, the JSON-RPC wire (`initialize` with version
  negotiation, `ping`, `tools/list`, `tools/call`, errors,
  `readOnlyHint`) — and a complete Go server inline, the same file as the
  one in the repository's examples (a test holds them to the same bytes).
- delegation: **a plan's line can wait** (D243). A person's own
  `binding.set` (between their own tiles; never a line that takes an
  admin's rights, which is `blocked` with `later` — propose it again once
  the tile provides the interface) to a tile that provides nothing of what
  the slot wants yet, after an `agent.start` line in that tile, is approved on the plan's review and applied by xbind
  itself once the tile's manifest declares exactly what was approved (kind
  `http`, the slot's service, role `reader`): new item field `wait`, new
  results `waiting`, `lapsed`, `cancelled`. It waits at most 24 hours, is
  not bound to anything else the tile declares (`wait.held` says why), is
  cancelled by `POST …/reject` or `…/undo` on the decided set, by the
  agent's end and by changes to its tiles, and every Apply-time check runs
  again when it would apply. The approved role is recorded with the
  binding (`bindingCaps` in the workspace's `xbin.json`) and stays the
  most it grants, whatever the tile declares later. Audit rows
  `under: "waits"` and `"waited"`
  ([protocol/delegation.md](/docs/protocol/delegation.md) §Lines that
  wait). Additive.
- the workspace agent: **a tool for an assistant is built, in one plan.**
  "Make a tool that rolls dice and give it to a new assistant" is now: an
  empty tile, that tile's coding agent started with the `mcp-tool` brief
  (which says to declare `provides.mcp`, points at `/docs/mcp.md` and
  names the files a Go backend tile needs), the assistant, its `llm`
  binding, and its `mcp` binding as a line that waits. The agent is told
  when the waiting line is applied or ends, checks the hook-up (the
  assistant's `GET /tools`) and says what it checked. The plan's card
  lists a waiting line as "waits for apps/dice to provide mcp" (`GET
  /ws/sessions/<id>/cards` → `requests[].state: "waiting"`, `lines[].waits`,
  `untilMs`).
- workspace agent's chrome (web): **a tile agent's permission requests
  are answered in the dock.** Needs you draws each request of a session
  the person's sessions wait on with the chat kit's permission card (new
  `/vendor/bx-agent-permits.js`, `<bx-agent-permits>`): Allow once, Allow
  always where xbind scopes it to a session rule, Reject — the person's
  own `POST /term/sessions/<id>/permissions/<pid>`. The agent's page
  draws none; its "Answer" opens the tray. In the app such a session
  still opens its tile.
- workspace agent's chrome (web, app): a line that waits reads `waiting`
  with what it waits for (or why it is held), a decided plan with one
  shows in **Needs you** as "Waiting: …" with **Open**, and its results
  offer **Cancel what waits**. `agent-chrome-words.js` gains `waitText`,
  `agent-plan-words.js` `waitingWords`; XbinCore's `DelegationWords` and
  `PlanWords` likewise.

- terminals, agent sessions: **BREAKING (security) — a session inside a
  tile is decided on that tile** ([changes/2026-11-16-sessions-inside-tiles.md](/docs/changes/2026-11-16-sessions-inside-tiles.md)).
  A terminal or agent session may open in a directory inside a tile
  (`cwd=apps/crm/src`), but up to v0.3.79 the access check asked the
  person's level on that literal path, where only *patterns* match: the
  tile's exact entries, its owner and its org were never consulted. So a
  person holding a terminal **pattern** (`apps/*: terminal`) beside an
  **exact** `apps/crm: none` or `read` could open a read-write shell or a
  coding agent in any directory of apps/crm — and keep reattaching to it
  after the exact entry was set — and a personal pattern reached inside an
  **org's tile** past D31 (its network sets and harness rules didn't apply
  there either). The same held for reading that tile's source through
  `GET /api/xbin/code/tree` and `/code/file` with `component=<a directory
  of it>` and a read pattern. Now every gate asks the tile the directory lies in, and
  the session's token, `XBIN_COMPONENT`, network, target, partition,
  events and listing are the tile's; a directory reached through a link is
  refused. **No configuration change is needed.** To see whether anyone
  used it, look for people who hold a terminal or read **pattern**
  together with an exact `none`/lower entry on a tile under it, or whose
  pattern covers an org's tile they are no member of, and check the
  terminal-session lines in xbind's log (`terminal session created` /
  `agent session created`) for a `cwd` deeper than a tile's path. Someone
  whose level on the tile itself is `terminal` (an exact entry, its owner,
  its org's members) can now open a session in its directories too.

- orgs: an explicit `mcp: "any"` is now kept (it read as unset): a bound or
  a pin can hold an org at it; `null` is back to unset. With no `mcp` rule,
  an org whose `web` is `never` keeps its data from outside MCP servers
  (D240) unless it says `mcp: "listed"`.
- SDK: `DelegateError.Said` — what an outside MCP server itself wrote
  behind xbind's refusal (`said`, D240), apart from xbind's `Message`: an
  outsider's words, to show as data. A refusal of an outside server's list
  or call (`mcp-error`, `mcp-redirect`, `mcp-protocol`…) never carries the
  server's text in `error`; the admin's `POST /delegate/mcp/test` adds
  `said` and `page` (its error page, scrubbed).
- workspace agent: **outside MCP servers** (D240). `mcp.mode: "listed"` of
  `PUT /delegate/workspace` is built: the MCP tiles, and the servers an
  admin lists in `mcp.servers` — `{id, name, url, auth: none | bearer |
  header, header?, secret (write-only), note?, orgs?, plainHttp?,
  privateNetwork?, trustReadOnly?}`; reads say `hasSecret`, never the
  secret, which xbind keeps sealed under the vault (`409 {refusal:
  "vault"}` while it can't). The host's file may name the list in its
  `workspaceAgent.mcp.servers` (secrets by `secretFile` or `secretEnv`),
  and then the list is the host's (`locks["mcp.servers"]`, a `PUT` of it
  `409`). New routes: `GET /delegate/mcp/servers` and `POST
  /delegate/mcp/tools {server}` for the person's agent, `POST
  /delegate/mcp/test {id}` for an admin; `POST /delegate/mcp/call` takes
  `server: "ext:<id>"` (its answer adds `name`, `host`, `outside`). xbind is
  the client — to the listed address alone, through the web's guarded
  dialer (a private address only with `privateNetwork`), TLS verified,
  1 MiB and 20/60 s, a server's own requests refused. A tool asks the first
  time; from a conversation that holds an org's data each call asks
  (`preview.each`, once only). An org's `mcp` rule takes `listed` (trusts
  the list) and `never` beside `any` and `org` (`bx org agents --mcp`).
  `GET /delegate/state`'s `net.mcp.servers` lists the servers a person's
  agent may use; a session's `reach.mcp.listed` counts them; audit rows
  gain `server` and `tool`. The agent's `mcp_tools` and `mcp_call` take
  `server`; the chrome's sheets and the app's say "Outside this workspace:"
  and the host; Preferences (web and app) list the servers; the card on
  `/xbin/system` edits the list and tests a server. The sheets' "has read
  the web" line now reads "the web or an outside server". See
  [protocol/delegation.md §Outside MCP servers](/docs/protocol/delegation.md)
  and [mcp.md §Use an outside MCP server](/docs/mcp.md).
- runner: **a failed start retries by itself** (D242). A start that failed
  for a reason that can clear by itself — the backend was running but never
  listened by its deadline (also while still waiting on xbind), it listened
  but never accepted, the launch met a transient error (`EAGAIN`, `ENOMEM`,
  `EMFILE`, `ENFILE`, `ETXTBSY`), or it exited before it listened (once) —
  is started again after 10 s, 1 min and 5 min, each a new generation of
  the same code, then stays `failed` with its last reason as before. A
  build or manifest error, a refusal, a hold or a limit never retries.
  While one is pending the state is still `failed`: `bx status` reads
  *failed · retrying in 48s (2 of 3)*, the window's title bar *failed ·
  retrying*, the admin console's Runtime tab the same; the log gets one
  line per retry. A save, deploy, restart or healthy start resets the
  count; a stop, a hold or xbind's shutdown cancels the pending retry.
  Additive wire: `retry {attempt, of, at, inSec}` on the rows of
  `/backends`, `/runtime` and `/tile-status`, a `backend-retry` event after
  the primary's `build-error`, `<bx-frame>.buildRetry` and `bx-build`'s
  `detail.retry` ([elements.md](/docs/elements.md) §Runtimes & backend
  lifecycle has the table; [sdk.md](/docs/sdk.md#startup)). The shell's
  cards draw it from this version's workspace template; an older shell
  keeps drawing plain `failed`.
- coding agents: **xbind keeps your coding-agent sign-ins** (D230;
  [agent-signins.md](/docs/agent-signins.md),
  [protocol/signins.md](/docs/protocol/signins.md)). A person saves a
  sign-in once — the guided sign-in, which xbind now runs itself in a
  throwaway sandbox (`claude setup-token`: a link to open, a code to
  paste; the token never reaches the browser), or a pasted API key — and it
  is kept per person, sealed under the workspace vault: named, several per
  coding agent, one the default. New routes, all a person's own
  (`/api/xbin/agent/signins`, `…/{id}`, `…/guided`, `…/guided/{flow}`,
  `…/uses`, `…/notice`) and three for workspace admins (`…/people`,
  `…/people/{user}/{id}`, `…/policy`): admins see that people have
  sign-ins — never a name or a secret — revoke one, and set the workspace's
  switch. No route answers a secret or a part of one. The host's file
  (`XBIN_LLM_CONFIG`) gains `"agentSignIns": true | false`, which sets and
  locks the switch. The store needs sandboxes (`--isolate`; a development
  workspace is excepted and says so). `sdk/acp` gains `Guided` (the guided
  sign-in's driver over any `GuidedExec`), `CleanCode`, `MaskCredentials`
  and `MintCommand`.
- coding agents: **a saved sign-in is used by your sessions on every
  tile where nobody else can change what the session runs** (D230). At an
  agent session's start xbind puts your default sign-in for the coding
  agent into the agent's environment — through the spawn frame, to the
  agent's process alone — on ordinary tiles, partitioned tiles and VM
  sandboxes: Claude Code's token or key, OpenCode's provider key, and for
  Codex and Gemini the key handed over through the adapter's own
  `authenticate` (Codex's `auth.json` then lands in a `CODEX_HOME` of the
  session's own, never in your home). Not on a tile someone else who isn't an
  admin can change (write level or more, by any source; judged on the
  registered tile the session's directory lies in; partitioned tiles
  included — a partition keeps data apart, not code), not where the
  connector alone may serve, never into a session opened by view-as, a
  tile's credentials or the root token; the session then says why and
  runs on the tile's own login or the connector. A session your workspace
  agent starts gets one only when you approve a start whose sheet names
  it ("Uses your saved … sign-in — the tile's coding agent will hold
  that sign-in"): `preview.session.signInId`, bound by the ticket. What
  xbind keeps or sends of a session that holds one is masked
  (`[saved sign-in]`; the value on the joined stream, with separators,
  base64, hex, `%XX`; credential shapes) — that lowers accidental
  exposure and **is not a guarantee**: the coding agent, its model and
  what it runs can read the credential, and the coding agent's own
  transcripts in your home are not masked. A login in
  `$HOME` keeps working as before and is what a session uses when no saved
  sign-in goes in. Additive: `POST /term/sessions` takes `signin` (an id,
  `"none"`); a session's row and one of its first `notice` events carry
  `signin: {source: saved | home | connector | none, id?, name?, why?}`;
  `GET /agent/providers` rows carry `saved: {id, name, kind, expiresAt?,
  inject, why?}`; `GET /delegate/start-defaults` harnesses carry `signIn`
  (`saved` | `connector` | `own` | `needed`), and the default harness
  prefers one that runs on a saved sign-in. **Changed for
  admins**: a session that carries its person's saved sign-in is that
  person's alone — an admin's read or prompt of it is 403 (ending it is
  allowed) and its `session` events reach its person's sockets only, as
  on a partitioned tile — in history too (`signin: true` on the entry; an
  admin viewing as the person reads no such transcript, 403). A sign-in
  removed, replaced or revoked ends the sessions running on it; so does
  someone else becoming able to change the tile, and the switch going off
  (`PUT /agent/signins/policy` → `{policy, ended}`). A restart keeps the
  sign-in a session was started with and never adds one. An admin-made credential for an account (a password set, a
  sign-in link, an SSO email) removes that person's saved sign-ins.
  `sdk/acp`: `Config.Credential`, `Credential`, `KeyHome`,
  `Provider.KeyHome`, `APIKeyMeta`.
- core elements: **`<bx-agent-signin>` is xbin's one sign-in for coding
  agents** (`/vendor/agent-signin.js`, the same URL as before; its `spec`,
  `provider` and `component` properties and its events keep working). With
  `harness` it offers the sign-in xbind saves (the guided flow, or a pasted
  key) and, beside it, the tile's own sign-in; `view="manage"` is the list
  of your saved sign-ins (rename, default, remove, add, where they were
  used; for admins the workspace's switch and who has sign-ins),
  `view="button"` a button that opens it. `bx-signin-done` now carries
  `{saved?}`; new: `bx-signins-changed`. New modules
  `/vendor/agent-signins.js` (the calls and words, no DOM) and
  `/vendor/agent-signin-list.js`. The Agent tab shows what a session signs
  in with in its status line and restarts the agent after a sign-in is
  saved (`bx-agent-restart` to the tile window). `GET /agent/providers`
  rows gain `savable`; `GET /agent/signins?tile=` adds `here: {inject,
  why?}` per harness; a page's state header gains `signin`.
- workspace agent: **a brief and a start say what the tile agent signs in
  with — and offer the sign-in.** The agent's page may ask the chrome for
  `xbin:agent-open-signin {harness}` (the chrome draws the card; the page
  hears `xbin:agent-signins` when the person's sign-ins changed); a start's
  preview (`preview.session`, a plan's `start`) carries `signIn` and
  `signInId`: a session the agent starts gets a saved sign-in only where
  the person approved a start whose sheet named it ("Uses your saved … —
  the tile's coding agent will hold that sign-in"), and then exactly that
  one; the approval sheet and the plan review show the sign-in card where
  one is needed. The iOS app's approval sheet and plan review say the same
  ("Uses your saved … sign-in", who will hold it; "Needs your … sign-in"),
  without the sign-in's label. Agent template: `GET
  …/briefs/{bid}/start-defaults` adds `needsSignIn` and each harness's
  `signIn`.
- iOS app: **a plan is reviewed in the app's change-set sheet**, by the
  web's rules (XbinCore `PlanWords`, held to `agent-plan-words.js` by the
  generated vectors): lines that create a tile or start a tile agent, what
  a line needs and what needs it, an admin's line ("applied as you": it
  starts unticked, and the admin's own tick is the consent for it), "needs
  an admin" with Ask an admin, and a request from another person. After an
  Apply in which nothing failed the sheet closes itself; a failure stays
  until it is closed. A line of a kind the app doesn't know is shown and can't
  be ticked. A change's before and after are xbind's words.
- workspace agent's chrome (web): **a plan is reviewed once.** The
  change-set dialog draws a plan's lines — a tile's creation, a tile
  agent's start with its coding agent, mode and the brief "sent exactly
  like this", bindings — with what each line needs and what needs it
  (unticking a line unticks those). An admin's line is marked, starts
  unticked and reads "An admin change — applied as you": ticking it and
  pressing Apply (with a recent sign-in) is the consent for that line —
  "Let my agent propose admin changes" is not asked for and stays what it
  was, in Preferences. Anyone else sees "needs an admin" with **Ask an
  admin**. After Apply the results show in place and, when every chosen
  line was applied, the review closes itself (`bx-agent-done` with `self:
  true`); a failure keeps it open with **Close**. An admin sees such a request in Needs you
  as "<person> asks for N admin changes". A line of a kind the page
  doesn't know is shown and can't be ticked. New module
  `/vendor/agent-plan-words.js` ([frontend-kit.md](/docs/frontend-kit.md));
  an admin change set proposed the old way looks as it did, except that
  its effects are separated by " · ".
- workspace agent (the agent template's workspace mode), SDK: **`plan_propose`
  — one proposal for several steps.** The agent proposes "create these
  tiles, bind these slots, start this tile agent" as one plan
  (`xbin.ProposePlan`, additive, with `ChangeSet.Plan` and
  `ChangeSetItem.Admin`, `NeedsAdmin`, `Needs`, `Out`) instead of a request
  a step; its prompt says when, and that an applied plan is followed
  through — the tile agent's report, then its own check — before it says
  done. The tile agents a plan starts become the conversation's to follow.
  While a plan waits, `tile_create` and `tile_agent_start` for one of its
  steps file nothing. `tile_create`, `tile_agent_start` and `admin_propose`
  work as before (the template's `API.md` §Workspace mode → Plans). A
  decided plan's card in the conversation keeps each line's outcome (`GET
  /ws/sessions/<id>/cards` → `requests[].plan`, `lines: [{n, kind, line,
  result?, error?, needsAdmin?, blocked?}]`), stays marked when a line
  failed, and opens xbin's results.
- delegation: **plans — multi-step work is one change set.** `POST
  /delegate/plans` (a person's agent, no opt-in to propose) takes the
  admin kinds and two new ones, `tile.create {template, path, owner?}` and
  `agent.start {tile, brief, harness?, mode?}`; a later line may name a
  tile an earlier line creates (described from the template's manifest,
  checked against the tile when applied; lines apply in order, a line with
  the lines it `needs`). Each line is the person's own to do or an
  `admin`'s: an approval of personal lines needs no recent sign-in, one
  with an admin's line needs one and nothing else — the admin's tick and
  Apply are the consent for that line, and of a line that takes an admin
  the agent reads only xbind's sentence and its result unless the person
  turned `adminChanges` on. For a person who is no admin such a line is
  `needsAdmin` — xbind's sentence and nothing of the state behind it — and
  `POST /delegate/changesets/<id>/ask` sends it to the admins as a change
  set `from` that person. Additive: the two routes; on a change set `plan`,
  `session`, `from`, `askOf`, `askId`, `decidedBy`, `byHand`; on an item
  `admin`, `needsAdmin`, `needs`, `deferred`, `start`, `out`, `undoByHand`,
  `of`, `pin` and the result `asked`. A `tile.create` line says what the
  template gives the new tile — `ACCESS:` and `EXPOSES:` warnings where it
  gains access by being created or declares endpoints for the outside —
  and is stale when the template changed since; a start is pinned to its
  network and API access too. `…/ask {retract: true}` takes a request
  back. Audit rows gain `from` and `by` for a line an admin applied at
  another person's request. A tile's `"agent"` level is about calls to
  its API and reads of its data: a plan's line about a `read` tile is
  proposed and says so; `off` refuses a line on either side. `POST
  /delegate/changesets` and the sets it makes are as they were
  ([protocol/delegation.md](/docs/protocol/delegation.md) §Plans, §A
  tile's agent level, §The audit log).
- delegation: **an admin's workspace agent can create a tile, and a dry
  run says what the real call does.** Under delegation a creation that
  names no owner is the person's (`user:<id>`) for an admin too — it was
  the workspace's, which a delegate call may never make, so the approved
  `POST /templates/new` was refused after the sheet had said "Owner: you".
  A dry run of an act now runs the handler's own check (additive:
  `refusalCode`, and `create: {template, path, owner}` for a creation); a
  request for a creation that would be refused is a 403 instead of a sheet,
  and its `preview.create` says whose the tile would be. A dry run of a
  session start is also refused where the open would be (no terminal
  level, an unknown coding agent or mode). An admin's own creations are
  workspace-owned by default as before
  ([protocol/delegation.md](/docs/protocol/delegation.md) §Dry run).
- workspace agent: **a tile agent's turn that begins and ends between two
  reads is reported** (the agent template's workspace mode noted a tile
  agent's state, not its turn — a quick turn left the conversation
  waiting). The review of a change set draws a binding's before and after
  in words (`beforeText`, `afterText` on each item, written by xbind;
  additive) — it showed `[object Object]`.
- delegation, the workspace agent: **it can read the web and use MCP
  tiles — off until turned on.** Three layers, each only narrowing: the
  workspace's policy (`web: {mode: off|read, allow, deny}`, `mcp: {mode:
  off|tiles}` on `PUT /delegate/workspace`, additive; the agent's card on
  `/xbin/system`), preset and capped by the host's file
  (`XBIN_LLM_CONFIG`'s `workspaceAgent` key: `web`, `mcp`); an org's agent rules (`web: ask|allow|never`,
  `mcp: org`; `bx org agents --web --mcp`); and the person's own
  Preferences (`web`, `mcp`, `mcpReadOnly` on `PUT /delegate/state`, armed
  like Allow, web and app). New routes for the agent: `POST
  /delegate/web/fetch` (one `GET` made by xbind to public addresses only,
  checked as it connects; a conversation holding an org's data asks its
  person for each URL — request kind `web`, once only) and `POST
  /delegate/mcp/call` (request kind `mcp`, approved once or always for
  that tool — a standing approval of `scope: "tool"`); the agent may also
  send `initialize`, `ping` and `tools/list` to a tile's declared MCP
  endpoint without asking. A session's handle carries `web` and `reach`;
  requests carry `preview.readWeb` after a page was read; the log has
  `class: "web" | "mcp" | "mcp-read"` rows. The agent template's
  workspace mode gains the tools `web_read`, `mcp_tools` and `mcp_call`, and
  its empty state lists what it can't do with who can turn it on. Not yet:
  search, sending to the web, MCP servers listed by URL — each refused as
  "not available yet" ([workspace-agent.md](/docs/workspace-agent.md) §The
  web and MCP tools, [protocol/delegation.md](/docs/protocol/delegation.md)
  §Web and MCP, [protocol/orgs.md](/docs/protocol/orgs.md)).
- sign-in: **the first-run sheet** (D237). While a workspace has no
  accounts, the owner token's first visit opens one sheet of xbin's
  chrome over the shell — a name, a password, the vault's passphrase
  twice (none when `XBIN_VAULT_PASSPHRASE` unseals it) and **Create my
  account and turn on my workspace agent** — that makes an ordinary admin
  account (`POST /users`), signs the browser in as it, sets up the vault
  and turns workspace agents on for that person alone, then opens the
  agent's dock. New routes: `GET /api/xbin/first-run {bootstrap}` and
  `POST /api/xbin/first-run/session {id, password}`, the swap — the
  token's browser session only, the workspace's only account (an admin,
  never signed in, made in the last 15 minutes), its own password, same
  origin, throttled with `/login` (docs/protocol/users.md §First run).
  "Not now" keeps today's path, remembered per browser; a workspace with
  any account never sees it. The shell's hook is new in the scaffold
  (`shell/shell-first-run.js`); an older shell keeps the old path.
- workspace agent: **the host's preset.** `"workspaceAgent"` in the
  connector's host file (`XBIN_LLM_CONFIG`): `false` locks agents off,
  `true` locks them on, `{"enabled": true, "who": "admins" | "everyone"}`
  locks who too (`"admins"`, new: every admin account has its own agent).
  What it wrote is taken back exactly when the key changes or goes, and
  an entry a person or an admin made is never touched.
  Read and locked like the connector's settings; `GET /delegate/state`
  and `GET/PUT /delegate/workspace` carry `locks: {enabled?, who?}`, and a
  PUT of a locked key is 409 (docs/workspace-agent.md §Set by your host).
  The dock's setup steps and `/xbin/system` say "Set by your host",
  read-only; `bx-agent-dock` gains `focusComposer()`.
- agent template: **`GET /tools` — what a conversation would be offered
  now.** Per class the caller may start in, every tool with its source (a
  built-in, or which MCP server), and per MCP server where it comes from
  (the `mcp` slot's binding — personal or global —, `config.mcp`, a server
  connected by URL), whether it answers (`initialize` + `tools/list` asked
  now, reused for 10 s) and its error. A read that stores nothing and
  carries no header, token or address credential; open to anyone who can
  use the instance and — the one route so — to their workspace agent at
  its call's role, so it can tell a binding reached the backend without an
  approval (the template's `API.md`, [mcp.md](/docs/mcp.md)). Merge the
  template's update into an instance to get it.
- interfaces, the shell, `<bx-bindings>`: **required slots; the rest fold
  into one line.** A request slot may say `"required": true` — the
  component can't work without it; the agent template's `llm` does. `GET
  /bindings` marks pending rows `required`, and `optional` once every
  required slot of the tile is bound (additive; a tile marking none has no
  optional rows). The shell then shows such a tile's optional slots (and
  its grant requests) as one line above the tile — "1 grant request · 3
  optional interfaces · show" — instead of a popover over it, so a freshly
  made assistant opens on its chat; `<bx-bindings>` (also in an older
  shell's popover) marks a required row "required" and folds optional rows
  into one line until clicked.
  Nothing is bound or dismissed for the person
  ([overview/11-interfaces.md](/docs/overview/11-interfaces.md)).
- delegation: **an agent-started tile agent defaults to a coding agent
  that can run.** `GET /delegate/start-defaults` (and a start that names
  no harness) no longer default to the catalog's first when the person has
  no saved choice and that one can't run as things are — the workspace's
  LLM connector can't serve it and no session saw a sign-in of theirs (Claude
  Code on a workspace whose host provides the model): the first allowed
  one the connector serves is the default instead. A saved choice (a
  harness the person lets start unasked) always wins; org rules as before.
  Each harness gains `noSignIn` (additive; also the sdk's `StartHarness`):
  it runs on the connector with no sign-in — the brief's card names those
  "— no sign-in", and its line says it ([protocol/delegation.md](/docs/protocol/delegation.md)).
- the workspace agent: **a brief template for a tool.** `tile_agent_brief`
  takes `template: "mcp-tool"` with `tool: {name, arguments, result}`; the
  fields it leaves out come from the template — done when `tools/list`
  names the tool and a call returns that shape, check by those two calls
  from the tile's own sandbox, known: `/docs/mcp.md` has the interface and
  a server to start from — so a hand-off of MCP-tool work to a tile's
  coding agent says what to build and how to tell it is done (the
  template's `API.md` §Workspace mode).
- docs: **[mcp.md](/docs/mcp.md), "Give an agent a tool"**: an MCP
  server tile's interface — the manifest's `provides.mcp`, the JSON-RPC
  wire — with a complete Go server inline, the `mcp` slot and the binding
  as the grant, adding and checking a tool, how an assistant picks it up,
  personal and global binds; and two lines of the workspace agent's
  map of xbin from it (tools come from MCP tiles bound to an instance's
  `mcp` slot; an instance needs its `llm` slot bound, `xbin:llm` the
  workspace's connector).
- access: **`GET /access?tile=` says what reaches everyone.** A new
  `defaults: [{level, source}]` lists the workspace defaults that reach the
  tile (additive; none on an org-owned tile), and a system component no
  longer lists a pattern entry, which gives nothing there. `/xbin/system`
  shows "Everyone in this workspace" when the defaults give a component —
  the workspace agent after `who: everyone` — where it said "Nobody but
  workspace admins" ([protocol/orgs.md](/docs/protocol/orgs.md),
  [sealed.md](/docs/sealed.md)).
- delegation, the workspace agent's chrome (web and app): **nothing can
  be allowed while the agent is stopped.** Approving a request (once,
  hour, always), `POST /delegate/approvals` and applying a change set
  answer `409 {error, refusal}` — `workspace-off`, `paused`, `held`,
  `no-agent` — unless workspace agents are on, the person has an agent and
  it is neither paused nor held; before, a ticket or an "always" given then
  was live the moment the agent ran again. Deny and Reject always work.
  Switching workspace agents off, taking a person's agent away, or
  disabling them withdraws their pending requests and proposed change sets
  (`withdrawnBy: "xbin"`, additive); a pause or a hold keeps them to decide
  afterwards. The sheets say why in the place of Allow or Apply
  ([protocol/delegation.md](/docs/protocol/delegation.md) §The switches).
  The chrome takes a request's or change set's id from the agent's page
  (`xbin:agent-open-request`, `…-changeset`) and from the app's agent view
  only in the shape xbind issues — 24 lowercase hex digits — and ignores
  any other (§The chrome).
  Characters that reorder or hide text (bidi controls, zero-width ones,
  other control and format characters) in anything the agent wrote are
  shown on the sheets as escapes, `⟨U+202E⟩`, under "contains hidden
  characters — shown as ⟨U+…⟩" — `reveal()` in
  `/vendor/agent-chrome-words.js`.
  A body or a brief longer than 4000 characters (code points, the same in
  the app) says "first 4000 of N characters" with Show all; "shown in full"
  only when it is (`sends(req, all)`, `clipText()`).
  A state the chrome doesn't know reads as not decidable (it read as
  pending in the app) — `knownState()`, `UNKNOWN_STATE`.
  A new session's draft cut at its 8000-character cap no longer keeps half
  of an emoji (`plainDraft()`).
- delegation: the workspace's switch (`PUT /delegate/workspace
  {enabled}`) now also sends a `delegate` event with `op: "state"` to the
  own sockets of every person who has an agent, and of the admin who turned
  it ([protocol/delegation.md](/docs/protocol/delegation.md) §Events and
  pushes). Before, only the agents' backends were told, so xbin's chrome
  and the app showed the switch at their next read. Additive: clients
  already refetch on that event.
- The workspace agent's chrome, web and app: a tile agent's start is "asks
  before acting" only where xbind's preview says `asks: true`
  (`/vendor/agent-chrome-words.js` read anything but `false` as asking); a
  preview without the word now leads with the danger wording and Deny. In
  the app, what widens the agent's reach is armed like Allow, the agent's
  view can't open Preferences, and a draft it hands a tile agent is
  labelled as its suggestion — as on the web
  ([workspace-agent.md](/docs/workspace-agent.md#in-the-xbin-app)).
- **The workspace agent in the xbin app** (D233;
  [workspace-agent.md](/docs/workspace-agent.md#in-the-xbin-app)): the iOS
  app has a person's workspace agent as its own chrome — a button at the
  end of every panel's bar (a vertical-bar item on an open iPhone Duo) and a
  row on Home, the agent as a sheet (a trailing column on an iPad), native
  approval sheets drawn from xbind's reading of a request (Allow armed
  after 600 ms; Face ID for the wider grant and for admin changes), the
  agent's requests in Needs you. Nothing changes for a workspace without
  the agent or an app from before it.
- native: the workspace agent's nodes (D233;
  [native.md](/docs/native.md) §The workspace agent's nodes) — `card`,
  `connection`, and `request` and `session`, which a tile places by id and
  **the app draws** from xbind's own reading (anywhere but the person's
  agent they are an inert line); `transcript` rev 3 (an `empty` slot with
  suggestions), `question` rev 2 (choices as rows, "Something else",
  pages), `plan` rev 2 (numbers, a tag a step, a note), `composer` rev 2
  (context chips, quick replies, a hint); five icons (`square`,
  `check-square`, `minus-square`, `plug`, `hand`); `xbin.native.agent(msg)`
  and `xbin.native.on('agent', fn)` for the tile the app shows as the
  person's agent. Additive: an older app gets the tile's web page unless
  the tile branches with `xbin.native.supports()`.
- agent template: a workspace agent has a native view in the xbin app
  (`native/ws.js`, loaded by `native.js` in workspace mode) over the same
  model as its page (`ws/store.js`); requests and tile agents are
  `request`/`session` nodes the app draws by xbind's id, and the view asks
  the app's chrome with `xbin.native.agent`. An instance's own native view
  is unchanged (`native/main.js`, what `native.js` was).
- **An unused workspace agent leaves no state and costs nothing at boot.**
  xbind recorded the agent's partition mode and created and mounted its
  three encrypted volumes at every boot of every workspace — even where
  nobody has an agent — and the volumes' gocryptfs processes, started before
  xbind set up its cgroup, kept it from enabling tile limits on a delegated
  cgroup (so previews said "xbind's cgroup is not delegated"). Now both
  wait for the first person's agent
  ([workspace-agent.md](/docs/workspace-agent.md)).
- **Workspace agent: its backend follows xbind's switches and refusals**
  ([workspace-agent.md](/docs/workspace-agent.md), the agent template's
  `API.md` §Workspace mode). While the agent is paused, turned off, held
  or not given to its person, a message to it is answered without the
  model: `POST /runs/{id}/message` answers `409 {code: "agent-off",
  refusal, error, kept: true}`, the transcript gets a line (a step of kind
  `off`) naming the switch, who can change it and where, nothing is queued,
  and the page keeps the words in the message box to send again. xbind's
  refusals of what the agent tells a tile agent — `taint`, `mode`,
  `command`, and `no-agent` / `held` — reach the model once, with what to
  do instead, and the person's card says the same (`cards.refusals[].kind`
  `brief-taint`, `mode`, `command`, `no-agent`, `held`). "Asks before
  acting" is said only where xbind names the mode as asking (a harness's
  ask or plan mode); a tile agent in a mode nobody named isn't. `GET
  /ws/empty` adds `off` and says the switch first where the agent can't
  act — an admin who wasn't given an agent included.

- **Workspace agent: fixes from a security review**
  ([workspace-agent.md](/docs/workspace-agent.md),
  [protocol/delegation.md](/docs/protocol/delegation.md#the-chrome)).
  What a conversation has read is kept with the conversation: a session
  whose record xbind renewed (a day unused) gives the new record
  everything it holds before it reads or calls a model again, and stops,
  saying so, where an org's rules no longer allow its model (`held` on
  `GET /ws/sessions`; the agent template's `API.md` §Workspace mode). A
  notebook page's org marks can't be cleared in place any more (the
  `clearStamps` field of `PUT /ws/notebook/{slug}` is gone and ignored):
  delete the page and have a clean session write it again. `research`'s
  `save_as` writes over an existing page only where the session may read
  it, and adds to its stamps instead of replacing them. `admin_changes`
  lists the change sets its own conversation proposed, no other
  session's. A tile agent's start follows xbind's dry run at the brief's
  Start: no request where the person lets starts through, one filed
  wherever xbind says it is needed. `notebook_search` counts the pages a
  session can't read whatever the words searched for (the count of the
  matching ones said what they held). The chrome: the agent's page may
  open only views that change nothing (`xbin:agent-open {view}`: `needs`,
  `approvals`, `activity` — no longer `prefs`), and every control that
  widens what the agent may do is armed like Allow. A new session's draft
  from the page (`xbin:open-session {session: "new", draft}`) is labelled
  as text the agent's page suggests, never as the person's own words.

- **Agent sessions: "offered" versus "on" the LLM connector**
  ([llm.md](/docs/llm.md#agent-sessions),
  [protocol/agents.md](/docs/protocol/agents.md)). A session's row and its
  tail page's state add `llmOffered: true` beside `llm: "connector"` when
  nothing holds the CLI to the connector: no rule gives it the connector
  alone, and the harness keeps the person's and the project's own
  providers (OpenCode), whose config can leave it out. Its first notice
  carries `offered: true` and says the connector is offered as the default
  model. The Agent tab's header says "on the workspace connector" only when
  the rule holds the session there or the harness's settings replace the
  person's (Codex), else "offered: workspace connector"; its launcher says
  "on" only when the provider's row is `forced`. Before, both said "LLM by
  xbin" whenever the connector was the default. Additive: a client that
  ignores the new field reads what it did.
- **docs: the changelog's older entries** moved, unchanged, to archive
  pages: everything before 2026-10-01 is in `/docs/changelog/<YYYY-MM>.md`
  (September in two, `2026-09a.md` and `2026-09b.md`), listed under
  [Older entries](#older-entries) at the end of this page.
  `/docs/changelog.md` still works and keeps the recent weeks, so its
  `?raw=1` fetch returns only those; read an archive page for anything
  older.

## 2026-11-15

- **Workspace agents: the final security review** (D228;
  [protocol/delegation.md](/docs/protocol/delegation.md),
  [auth.md §Delegation](/docs/auth.md#delegation-a-persons-workspace-agent)).
  Nothing of this is in a release yet; each line changes what a delegate
  call answers.
  - **"Asks before acting" is the harness's ask or plan mode**, nothing
    else (`sdk/acp` `Provider.Asks`, additive): a start in any other mode
    needs a ticket whose card says what the mode does; `asks` and
    `needsTicket` in request previews and `GET /delegate/start-defaults`
    follow; the preference for agent-started sessions saves only such
    modes (`400` otherwise).
  - **Taint binds what the agent tells tile agents**: a start, `…/prompt`
    or `…/queue` is `403 {refusal: "taint"}` unless the session's model
    source satisfies the model rule of every org the conversation holds
    data of. A message that begins with `/` is `403 {refusal:
    "command"}`; one to a session its person switched to a mode that
    doesn't ask is `403 {refusal: "mode"}`. SDK: `ErrTaintedBrief`,
    `ErrHarnessCommand`, `ErrSessionMode`.
  - **The off switches** also stop the agent's model turns (the LLM
    connector asks them), void approved-but-unused tickets and take back
    messages queued for tile agents; standing approvals survive a pause
    only (the table in §The switches).
  - **A dry run of a start tells the truth**: `needsApproval: false,
    under: "preference"` when the person's preference starts it unasked;
    `allowed: false` with the reason when nothing would.
  - **The admin role is no agent**: `access` in `GET /delegate/state` is
    false for an admin who wasn't given one, and a delegate call in their
    name is `403 {refusal: "no-agent"}`; `who: "me"` gives them theirs.
  - **A deleted account's delegation records go with it**
    (`data/delegation/deleted/`, kept for the log's 13 months): an account
    made later under the same id inherits no approval, ticket, session,
    change set or log.
  - **Only xbin's chrome frames the agent's page**, in every asset mode:
    in `legacy` and `tokens` a framed load of `/c/xbin/wsagent/…` that
    isn't same-origin is `403`, and the page carries `frame-ancestors
    'self'`.
  - A preview of a tile whose manifest says `"agent": "off"` is refused
    to the agent, as a read of it is.
- **Security — reading a tile's code could return any file the server can
  read.** `GET /api/xbin/code/file` (the tile window's Files tab) and the
  `apiDoc` of `GET /api/xbin/components/<tile>` (the tile's `API.md`)
  followed symbolic links out of the tile. Anyone who can write a tile's
  directory — a person with terminal access to that one tile, or a coding
  agent working in it — could plant a link there (`API.md ->
  ../../.xbin/token`) and then fetch its target: the owner token, the
  frame-token secret, `data/users.json` (every account's password hash),
  files in other people's homes, other tiles' source, and files of the
  host outside the workspace. Under `--isolate` their own shell cannot
  read those files; the server read them for them. Whoever may read the
  tile's code got the same from a planted link, and `apiDoc` goes to every
  signed-in caller. Affected: every workspace where someone other than
  the owner has terminal access to a tile or runs a coding agent in one;
  a tile imported from a repository you don't trust may carry such a link
  too. Now both reads stay inside the tile: a link that leaves it
  is `404` (`apiDoc`: empty), `?component=` takes no path through a link,
  and a FIFO in a tile no longer hangs the request. A link that stays
  inside the tile (`CLAUDE.md -> AGENTS.md`) still reads; `GET /code/tree`
  never listed links. **Rotate the owner token after upgrading** if anyone
  but you had such access (admin console → Users, or `POST
  /api/xbin/auth-rotate-token`), and consider resetting passwords: the
  hashes are Argon2id, but they could be copied. xbind keeps no record of
  what was read this way.
- **The workspace agent's page, its backend and xbin's chrome meet** (D235;
  [workspace-agent.md](/docs/workspace-agent.md), [protocol/delegation.md
  §The chrome](/docs/protocol/delegation.md#the-chrome)): the run view
  answers a sent message's `context` (its "About …" chip);
  `cards.requests[]` and `cards.briefs[]` carry `callId`, the tool call
  that made them, for the item's life, and the page places its cards by it
  instead of the tool's words; `xbin:open-session {session: "new", tile,
  draft}` opens the tile's window on a new session's launcher with the
  person's words waiting, unsent, in the composer of the coding agent they
  pick (`<bx-frame>` `open({session: "new", draft})`, the dock's
  `bx-agent-new-session`; a shell from before it gets a plain link). A
  tile's ⋯ menu has **Ask my agent about this tile** (the scaffold's
  `shell/shell-agent.js`), which opens the dock about that tile.
  Preferences pick the mode a tile agent your agent starts gets among the
  modes that ask before acting, naming the ones that don't.
- **The workspace agent's page draws from fields** (D235): the context
  chip is sent as the message's `context`; request cards, refusals
  (`cards.refusals`), the agent's question kinds (a redirect, can't), the
  quota banner and the pause time come from the backend's fields, never
  its sentences. A redirect's "Hand this to <tile>'s own agent" posts
  `xbin:open-session {session: "new", tile, draft}`.
- **The workspace agent's page** (D235; [workspace-agent.md](/docs/workspace-agent.md#the-agents-page),
- **The workspace agent is in xbind: `xbin/wsagent`** (D231 on D227;
  [workspace-agent.md](/docs/workspace-agent.md#setting-it-up),
  [sealed.md](/docs/sealed.md)). The first system component: the agent
  template's backend in workspace mode, one backend per person, its model
  slot on the LLM connector alone. It is **inert until an admin** connects
  a model, turns workspace agents on and chooses who gets one — and a
  workspace that does nothing sees nothing new: no chip, no notice, no
  backend, no row in `GET /components`.
  - **Nobody has a system component until it is given to them.** Only an
    access entry that names it gives read (a person's, an org's share, the
    workspace defaults): `*` and other patterns give nothing there. Admins
    read it as they manage it.
  - `PUT /api/xbin/delegate/workspace` takes `who: "everyone" | "me" |
    "chosen"` beside `enabled`, and answers `who: {everyone, entries,
    chosen}`; xbin's chrome has the two buttons on its third setup step.
    `GET /delegate/state` adds `access`, `held` / `heldWhy` (why the agent
    can't run: `older`, `locked`, `unavailable`) and, for an admin, `who`;
    `agent` is there only for a person who has one, and so is the notice
    that names `/xbin/agent`.
  - A system component's release may start it **below a tile's limits**
    and its partition mode is fixed for good (a release that says
    otherwise holds it: `partition-mode`). The agent: 512 MiB a backend,
    stopped after three idle minutes, answering again in under a second.
  - A tile agent's ended turn, question or failure reaches its person's
    workspace agent **at once** (it could wait out a minute); bursts are
    still folded into one wake.
  - `GET /term/sessions?compact=1` rows of agent sessions add `pending`,
    `questions`, `turn` and — in a person's own listing — `last`, the last
    line the session wrote; a tile-agent card in the agent's page reads
    them, takes the coding agent's name from `GET
    /delegate/start-defaults`, and is placed by the request that started
    it (`request`, `callId` in `GET /ws/sessions/{id}/cards`).
  - Releases carry its prebuilt backend (`bin/sealed/wsagent-<digest>`,
    about 45 MB, 16 MB in the bundle); `make build` needs the agent
    template's Go modules. A development xbind compiles it on first use.

- **Shell: a tile's admin panel no longer puts an old binding back.** Two
  quick re-binds in the interfaces section (org, then back to internet)
  could leave the picker showing the first choice while the second was
  bound: the first change's reload answered last and overwrote the newer
  one. Only the newest reload's answers land now. Workspaces get it with
  the scaffold's shell update.
- **A screen preview leaves the workspace agent out.** The shell's agent
  chip reads `/delegate/state` and `/llm`; a preview render refuses both
  and names them in `leftOut`, beside the admin-only status reads, and the
  picture has no agent chip ([preview.md](/docs/protocol/preview.md)).
- **A backend started on demand right after a save is not restarted for
  that same save.** A request (or a bus push, a cron tick) that reached a
  just-saved tile before xbind had finished handling the save started the
  backend, and the save then rebuilt and replaced it a moment later — the
  first generation's in-memory state and any request it was still serving
  went with it. A save the running or building generation already read
  now moves nothing; a later save rebuilds as before.
- **The workspace agent's page** (D232; [workspace-agent.md](/docs/workspace-agent.md#the-agents-page),
  the agent template's `API.md` §Workspace mode → The page). On the sealed
  component's path the agent template's `boot.js` asks `GET /ws/state` and
  loads its workspace page (`ws/`) in place of `agent.js`; an instance of
  the template asks nothing more than before. The page talks to xbin's
  chrome by `postMessage` with ids only — `xbin:agent-open-request {id}`,
  `xbin:agent-open-changeset {id}`, `xbin:open-session {session, tile}` out,
  `xbin:agent-context {tile | screen}` in — and draws no grant.
- **Chat kit revision 5** ([frontend-kit.md](/docs/frontend-kit.md)): a
  plan block's `title`, `meta`, `note`, `numbered` and an entry's `tag`
  (`{text, icon, tone}`); an ask block's `submit` and `skip` words (`skip:
  ''` draws no Skip); `<bx-chat-composer label>`, the text box's accessible
  name.
- **Workspace agents: a start carries its first prompt; xbind resolves a
  start's defaults; taint from the agent's own store** (D228 C0;
  [protocol/delegation.md](/docs/protocol/delegation.md)). A delegate's
  `POST /term/sessions` takes `prompt` (bound by the ticket, shown on the
  card, sent by xbind as the session's first prompt) and may name only its
  tile — the card shows the effective harness, mode and network. New:
  `GET /delegate/start-defaults?tile=`, `POST
  /delegate/sessions/<id>/allows` and `…/taint`, `&ids=` on the compact
  session read (`endedBy: exit | restart`). SDK: `StartDefaultsOf`,
  `SessionAllows`, `TaintSession`.
- **The workspace agent's chrome: the dock, approvals, admin change sets,
  `/xbin/agent`** (D232; [workspace-agent.md](/docs/workspace-agent.md)
  §Using it, [protocol/delegation.md](/docs/protocol/delegation.md) §The
  chrome, [frontend-kit.md](/docs/frontend-kit.md) §Shell-only modules,
  [compat.md](/docs/compat.md)). Everything a person decides about their
  agent is drawn and sent by xbin's own chrome, in a document that holds
  their session: a dock beside the canvas (`/vendor/bx-agent-dock.js`; a
  **workspace agent** chip in the scaffold shell's top bar with what waits,
  Ctrl+J / ⌘J) whose header — Needs you, Pause / Resume, Approvals, What my
  agent did, Preferences — is xbin's, with the agent's own page in a
  sandboxed frame below. An approval is a sheet drawn from xbind's reading
  of the request, the agent's sentence quoted as the agent's; a change set
  is a dialog with warnings unticked and blocked items shown.
  **`/xbin/agent`** is the same dock as a page of xbind's own, for a shell
  without the chip and for direct links (`?request=`, `?changes=`,
  `?view=`). New wire, all additive: `GET /delegate/state` answers
  `agent`, `pausedAt` and `workspaceAt`; alert kind `agent-page` (one a
  person, naming `/xbin/agent`, for shells without the chip) and its
  `POST /api/xbin/delegate/page/dismiss`. **For whoever builds an agent's
  page:** ask the chrome with `postMessage` —
  `xbin:agent-open-request {id}`, `xbin:agent-open-changeset {id}`,
  `xbin:open-session {session, tile}` — and listen for
  `xbin:agent-context {tile | screen}`; ids only, the chrome reads
  everything else from xbind. **For a shell of your own:**
  `shell/shell-agent.js` in the scaffold is the pattern. No agent ships
  with this xbind yet: with workspace agents on, the dock shows approvals,
  the log and preferences, and says the conversation arrives with an
  update.
- **`XBIN_CONFINE_TRACE`**: a file every confined tool run (git, go, … on
  workspace data) appends a line to — its start and end, whether it ran in
  a sandbox, the tool ([config.md](/docs/config.md)). A measurement aid: the
  latency tests use it to tell an operation's sandbox runs from the rest.
- **agent template: cancelling a project task that waits for its
  workspace sticks.** `POST /runs/{id}/cancel` (or a cancel from its parent)
  on a task the workspace gate held parked stopped it only until the gate's
  next look: the start it was parked with stayed in its inbox, so the gate
  parked it again and the turn ran once the workspace was ready. The cancel
  now drops the input queued before it, as cancelling the task does; a
  message sent afterwards starts it as usual (the template's `API.md`
  §The workspace). An instance gets it with `git merge template/main`.
- **coding-sandbox: an image's `sudo` gives `/dev/fuse` and `/dev/net/tun`
  from the sandbox's first boot** (D182). The template wrote the guest's
  device list (`/etc/xbin-vm-devices`) after a new sandbox had booted, and
  the guest reads it only as it boots: a sandbox of a `sudo` image with no
  setup script had both nodes 0600 until its first restart, where
  the template's API.md (§Testing on xbind, 8) promises 0666 at the first boot.
  The first start now sets the two modes itself as well. An instance gets
  it with `git merge template/main`; a sandbox made before needs nothing
  but a restart, as before.
- **The workspace agent's backend: the agent template in workspace mode**
  (D231; [workspace-agent.md](/docs/workspace-agent.md), the template's
  `API.md` §Workspace mode). Started with `XBIN_AGENT_MODE=workspace` — by
  xbind, for the sealed component `xbin/wsagent`; never by an instance of
  the template — the agent template's backend is a person's workspace
  agent: one fixed class with no sandbox, web, `xbin_call` or coding agent,
  only the `workspace` profile's conversations (a long-lived **Main** and
  further sessions, each with its own scope and model), a closed route
  list (every other route of the template is 404), and tools that look
  (`workspace_map`, `tile_status`, `tile_logs`, `docs_search`, `docs_read`,
  `tile_api_doc`), act as the person through xbind's delegation
  (`tile_call`, `tile_create`, `admin_propose`), hand building to tile
  agents (`tile_agent_brief`, `tile_agent_start`, …) and ask a read-only
  sub-agent about a tile's code (`research`). Every side effect is filed
  for the person's approval — pending, never holding the conversation up — and xbind keeps and checks the
  approval. **For tile authors:** the agent reads your tile's `API.md`
  before it calls your API, calls arrive with `X-XBin-Agent`
  (`xbin.Caller(r).Agent`), and `"agent"` in the manifest says what agents
  may use. A normal instance of the template is unchanged: without the
  variable none of this exists, and an unknown value refuses to serve. The
  template's coordinator kit gained the profile hooks `System` and `Specs`.
  What its page draws is answered in fields beside the model's sentences
  (`API.md` §Workspace mode, "In fields"): a message's `context`, a
  request's outcome, refusals and questions with a `kind`, the stopping
  quota and the pause's time.
- **Agent sessions: a workspace agent's conversation is a handle xbind
  issues** (D228 part C0;
  [protocol/delegation.md](/docs/protocol/delegation.md) §Agent sessions).
  `POST /api/xbin/delegate/sessions {scope, model}` → a session; every
  delegate call carries `X-XBin-Agent-Session` (403 `no-session`
  without). The orgs' rules are asked with the **session's** model —
  `X-XBin-Agent-Model` is ignored now — the scope confines the call
  (`hidden`), the orgs whose tiles a call touched taint the session, and
  the model changes only to one every tainted org allows (409
  `model_taint`). The LLM connector serves a workspace agent's calls on
  its session's model only ([llm.md](/docs/llm.md)). New reads:
  `…/sessions/<id>/connection` (blocked tiles as counts), `GET
  /delegate/map`, `GET /docs/search`, `GET /docs/page` (for every
  signed-in caller), `GET /term/sessions?origin=agent&compact=1`, and
  `GET /agents/connection?session=` for the agent's own page. xbind sends
  the agent's backend notices (kinds and ids only) when a request, an
  approval, a change set, the person's pause or a session it started
  changes. SDK: `InAgentSession`, `OpenAgentSession`, `SetSessionModel`,
  `SetSessionScope`, `ConnectionOf`, `MapOf`, `DocsSearch`, `DocsPage`,
  `ReadHolderNotice`, `ErrNoSession`, `ErrHiddenByScope`, `ErrModelTaint`.
  Nothing delegates until a holder ships; tiles need no change.
- **Previews: xbind renders a tile or a screen as the person who asks**
  (D234; [protocol/preview.md](/docs/protocol/preview.md),
  [auth.md](/docs/auth.md) §Previews, [isolation.md](/docs/isolation.md)
  §Previews). `POST /api/xbin/preview {tile | screen, viewport?}` opens the
  page in a headless Chromium of xbind's own — a throwaway sandbox with no
  network but one socket to xbind — as a one-shot **read-only** session of
  the caller that nobody is handed, and answers with a PNG, a text
  rendering (an accessibility tree per frame), console errors, failed
  requests and a `notice` that the content is data, not instructions.
  `GET /api/xbin/preview` says whether this xbind can render (it needs
  `--isolate` and a rootfs with Chromium) and the limits in force:
  `XBIN_PREVIEWS`, `XBIN_PREVIEW_PER_USER`, `XBIN_PREVIEW_TOTAL`,
  `XBIN_PREVIEW_TIMEOUT`, `XBIN_PREVIEW_MEM` ([config.md](/docs/config.md)).
  `bx preview <tile>` and `bx preview --screen <name>` save the picture.
  **For tile builders:** every call a render makes to your backend carries
  `X-XBin-Preview: 1` (`xbin.Caller(r).Preview`) — a GET or a socket
  message of yours that has an effect (mark-as-read, presence) must skip
  it then ([sdk.md](/docs/sdk.md)); xbind refuses the render's non-GET
  requests itself, and on every call it lets through — GETs and WebSocket
  upgrades — sends role `reader` and user level `read` (`UserCanWrite()` is
  false in a preview). Don't draw differently for it: `/whoami` in a render
  says `readOnly: true`, as in view-as, and nothing more. Without a
  delegated cgroup (no enforceable memory cap) previews answer 503 unless
  `XBIN_PREVIEWS=uncapped`.
- **Builtin tiles and templates honour `X-XBin-Preview`** (D234): in a
  preview their GETs and sockets change nothing. The agent template: a
  project's status and overview reads start no repo fetches, the CI read
  makes no watch and re-reads none, the team board and membership reads
  apply no definition, a harness probe runs nothing in a sandbox, the
  sandbox terminals answer 403, an SCM sign-in poll reads the state without
  trading the code. scm-github: the device-flow poll and the App manifest
  callback do nothing. coding-sandbox (and `examples/sandbox-go`): a file
  read starts no stopped sandbox, and no terminal opens. sandbox-terminal
  v12: the page is not a visit and re-checks nobody's access. A workspace's
  instances get the template changes as template updates (`bx template
  updates`).
- **Client: `xbin.ready()`** (D234; [elements.md](/docs/elements.md)) — a
  tile says "I have drawn"; with `<meta name="xbin-ready"
  content="manual">` it is waited for. Additive: a tile that never calls it
  behaves as before.
- **Read-only sessions (view-as) no longer do three things a GET let them
  do:** `GET /api/xbin/deployments/diff` with a work-tree side — the
  default `to` — captured a checkpoint of the tile; it answers 403 now
  (diff two checkpoints or deployments instead). `GET
  /api/xbin/git/remote-info` dials out and is refused. And a partitioned
  tile's frame calling another partitioned tile no longer starts the
  person's first partition there or prompts them for consent (previews;
  view-as was already refused).
- **Shell: nothing is saved under `readOnly`** — the layout and settings
  saves and the "couldn't save your dismissal" toast are skipped in a
  view-as session and a preview (the server refused them before; now the
  shell doesn't ask). Scaffolded shells get it with the next scaffold
  update; a preview hides an older shell's toasts by itself.
- **LLM connector for coding agents and terminals: a security pass**
  (D226; [llm.md](/docs/llm.md) §Coding agents and terminals). None of it
  changes a workspace with no connector configured.
  - **`connector-only` fails closed.** Where the workspace's credential
    mode or an org's model rule gives the connector alone, a session that
    can't be put on it is refused (`403`) instead of opening without it, a
    session whose agent host doesn't confirm it is ended with the reason,
    OpenCode is configured with the connector as its only provider, and a
    model that isn't the connector's can't be set — at `POST
    /term/sessions` (`model`, `options`) or `POST …/options` (`403`).
  - **`POST /api/xbin/llm/keys` is for a tile's backend only.** A frame,
    terminal or agent-session credential is now `403` (before, a tile's
    page could mint a key for its person). A key lives **24 h at most**
    (was 30 days); `POST /api/xbin/llm/keys/<id>/renew` keeps a longer
    run's alive (`xbin.RenewLLMKey`, `ErrLLMKeyGone`). A tile holds at most
    64 live keys for one person and 512 in all (`429 xbin_llm_keys`,
    `xbin.ErrLLMKeyLimit`). A key names its backend's deployment: it is
    held to the tile's edge policy for that deployment on every call, and
    `DELETE /llm/keys?label=` ends that deployment's keys only.
    **If your tile's page asked for keys, move the call to its backend.**
  - **A session with no network reaches the connector** — and nothing
    else: `net: none` sessions and terminals get `XBIN_LLM_URL` =
    `http://10.0.2.2:4180/v1`, one gateway port forwarded to xbind's
    LLM-only listener (before: no key, "can't be reached"). **A session
    on a non-primary tile deployment gets a key** that names the
    deployment (before: none).
  - Only models whose ids are plain model names are written into a CLI's
    configuration (`acp.ValidConnectorModel`); an upstream's list can't
    put `{env:…}` or `{file:…}` into OpenCode's.
  - An agent can no longer forge the agent host's own frames (who serves
    its model calls); LLM keys are masked in a dead terminal's logged tail
    before the cut.
  - `sdk/acp`: `ConnectorParams.Only`, `Connector.AllowsOption`,
    `ValidConnectorModel` ([sdk.md](/docs/sdk.md)).
  - **Agent template**: a coding agent runs on the connector only when the
    workspace set a model for coding agents (else it says why and uses its
    own sign-in); it starts in a sandbox with **no egress** when the
    connector is reachable there (`GET /harnesses` images gain `llm`); its
    key is renewed while the run lives and its end is retried until xbind
    acknowledged it. Template instances pick it up with a template update.
  - The Agent tab's launcher gains **"runs on"**: a person's saved choice
    between their own sign-in and the workspace's connector for a harness
    (`harnesses.<id>.credentials` in their agent preferences), shown only
    where both can serve and no rule forces one.
- **Agent template: a Settings tab that loads late no longer draws over
  the tab opened after it.** Opening Settings starts Config, which reads
  the models; a click on another tab meanwhile was drawn — and then
  overwritten when Config's reads landed. Each opening of a tab now draws
  into a box of its own (`#sbd > .tabbox`, `display: contents`); a tab
  function still receives the element it draws into. The gear is hidden
  until the page can open Settings. Likewise the Automations page: a
  form opened while its list was still being read (New schedule, right
  after opening the page) is no longer closed when the read lands.
- **BREAKING for patched instances of the agent template: its chat is
  drawn with the chat kit; a tool call's card says what it came to**
  (D224; [frontend-kit.md](/docs/frontend-kit.md) §The chat kit;
  migration:
  [changes/2026-11-15-agent-chat-on-the-kit.md](/docs/changes/2026-11-15-agent-chat-on-the-kit.md)
  — every old class inside a card with its new name; nothing breaks until
  an instance merges the template). The kit (`/vendor/chat/…`, revision 4 in
  `/vendor/chat/rev.js`) has a second host: the agent template hands its
  blocks to the kit's views (`model/fold.js` `blockOf`, `chat-kit.js`), so
  a coding agent's calls and the template's own tools are one card, in the
  Agent tab and in the template alike.
  - **The tool card** (`/vendor/chat/cards.js` `toolView`) is one line —
    glyph, headline with the command under a description, what the call
    came to (`exit 1`, `+3 −1`, `12 matches`), a still mark while it runs,
    and its state only while that needs a look (needs approval, failed,
    cancelled) — in place of a boxed status badge on every card. Open, it
    adds the tool's name, an `exit N` line under a command's output, the
    places a read or a search touched, a fetch's address as a link, and a
    file a patch could not be drawn for by name. The Agent tab's cards
    change with it.
  - **The request card** (`/vendor/chat/asks.js`) is one card for a
    coding agent's permission request, the agent template's own approval
    of its tools and a capability's grant: it leads with who asks what
    ("Claude Code asks to run a command"), shows the command or the calls,
    the diff the call would make (the request's own, else the call's:
    `ChatCtx.callOf`), an optional word with a rejection where the host
    can send one (`ChatCtx.rejectWord`), and the options. A question leads
    with "<agent> asks". A `perm` block may carry its own `lead`; its
    `calls` are listed; `cards.js` exports `diffsView`.
  - **Messages** (`/vendor/chat/views.js`): a person's own words sit on
    their side of the chat without a "YOU" label (another person's, in a
    shared conversation, on the other side under their name), the agent's
    without an "AGENT" label and with a Copy that shows with the pointer
    where the host copies (`ChatCtx.copyMessage`); a message's files are
    chips with a picture or a glyph, the path and a size. A thought says
    "Thought for 1m 5s". Markdown (`mdCssText`) gains heading sizes, list
    and paragraph spacing, a scrolling table and the reading colours
    (headings, list markers, inline code, the quote's rule). A `notice`
    block may carry `icon`, `tone`, `md`, `fold` / `title` and `action`
    (`ChatCtx.act`) — the agent template's journal lines are these. A
    sub-conversation's card (`agentView`) reads like a call's, with what
    it waits on a person for under it. `ChatCtx.agentLabel` is no longer
    drawn.
  - **For a tile that draws with the kit**: a `tool` block may carry its
    own `icon`, `sub`, `outcome`, `args` and `result` (a tool of the
    host's own); `ChatCtx.rowAttrs(block, depth)` puts the host's hook
    classes and `data-*` attributes on a block's element; a block inside a
    card sits in `<div class="bxc-in" data-k>` (`innerView`); `cards.js`
    exports `argsView` and `clipView`; `tools.js` `stateChip` says
    `waiting`. A fold is now drawn as `ChatCtx.isOpen` says and `setOpen`
    hears a fold closing as well as opening — a host whose `isOpen`
    returned `true` for a fold the reader had closed will see it stay
    open; return what the reader last did.
  - **An instance of the agent template** merges this by git. Its page
    needs kit revision 4 (`boot.js` `NEEDS`: it says "This agent needs
    xbind ≥ v0.3.80" on an older xbind). A tool call's row keeps its
    hooks — `.tcard` (`.hcard` for a coding agent's), its state class,
    `.on` while open, `data-k`, `data-fam`, `data-tool`, `data-status` —
    on the kit's row; inside it the markup is the kit's (`.bxc-title` for
    `.hl`, `.bxc-sub` for `.sub`, `.bxc-oc` for `.oc`, `.bxc-st` for
    `.st`, `summary` for `.tch`, `.bxc-body` for `.tcb`; a coding agent's
    `data-kind` is read from `data-tool`), so a stylesheet of your own
    that reached inside a card needs those names. `harness-cards.js`
    keeps the top bar's usage badge, counts and plan pin. What a run
    waits on a person for keeps `.ask` (`.hask`, `.hplan`, `.hq` for a
    coding agent's; `.approve`, `.grant` for the engine's own) and
    `data-park` on its element; inside, the buttons are the kit's
    (`button[data-option]` for `.hopts [data-opt]`, `.bxc-word` and
    `.bxc-reject textarea` for `.hfb`, `.bxc-field[data-field]` for
    `.hfield`). `harness-ask.js` still exports `permissionTpl` and
    `questionTpl` (they draw the run's park; the card model argument is
    ignored), and `chat-cards.js` still exports `approvalTpl` (drawn by
    the kit). A
    message, a thought, a notice, a journal line and a subagent's card
    keep `.msg.user` / `.msg.assistant` (`.live`, `.other`), `.think`,
    `.notice`, `.step.<kind>` and `.acard` with their state classes on the
    kit's row; inside, `.bxc-text` is `.txt`, `.bxc-who` `.who`,
    `.bxc-md` `.md`, `.bxc-att-file[data-path]` `.afile[data-afile]`,
    `.bxc-acts .bxc-act` `.acts .act`, `summary` the `.th` / `.nh` /
    `.ach` line, `.bxc-nbody` `.nb`, `.bxc-children` `.acb`. A card a
    feature module draws itself (`ext.block`: a coding agent's
    `.acard.hkid`, a document's `.step.doc`) is unchanged. The window of
    rows is the kit's `ChatWindow` (`chat-window.js` keeps its class and
    methods); its every-block fallback for an xbind without
    `/vendor/scroll-window.js` is gone — the page needs a newer xbind
    than that anyway. The composer is unchanged.

- **SDK: `sdk/llm` reads a stream a data line at a time, and its types
  write the wire too** (D226; [sdk.md](/docs/sdk.md) §Calling a model).
  `llm.ReadData(r, fn)` hands each `data:` line's payload to `fn` by itself
  — how Chat Completions and the Responses API write a stream, and it reads
  a server that leaves out the blank line between events (`ReadSSE` still
  reads events as the SSE format defines them). `llm.ChatChunkChoice`,
  `llm.InputDetails` and `llm.OutputDetails` name what were unnamed struct
  types inside `ChatChunk`, `ChatUsage` and `ResponsesUsage`, so a fake
  upstream or a translating proxy can build its answers from them; code
  that reads their fields is unchanged.
- **llm-gw v11: usage, prices and upstream URLs through `sdk/llm`** (D226).
  The gateway's backend reads token usage, prices a call and joins a
  backend's base URL with the SDK's shared wire code in place of its own
  copies. What it counts is unchanged — the usage block of either wire from
  an answer's last 8 KiB, a price by the upstream's exact model id — except
  that a cost may differ in its last binary digit; a stored price may now
  carry `cachedIn` (USD per million input tokens read from a prompt cache).
  Like every builtin tile it builds against the SDK of the xbind it ships
  with: v11 needs this release's xbind ([compat.md](/docs/compat.md) "What
  this does not promise"); an llm-gw you already run keeps building against
  the newer SDK, which only grew.
- **Agent template: its model wires read through `sdk/llm`** (D226). The
  template's backend takes the wire types of Chat Completions and of the
  Responses API, the stream reader and the model list's context sizes from
  the SDK in place of its own copies. Nothing it sends or reads changes:
  requests are encoded byte for byte as before, and answers — reasoning
  under each provider's name, tool-call fragments, usage as the provider
  counted it, errors in whatever shape a server sends them, streams with or
  without blank lines — are read the same (58 recorded answers and six
  requests are pinned in its tests). A template with this change needs
  this release's xbind, as template code written against a later SDK always
  does ([compat.md](/docs/compat.md) "What this does not promise"): update
  xbind before you merge it into an instance. An instance you already have
  keeps building against the newer SDK, which only grew.
- **Frontend kit: the chat kit's views — `/vendor/chat/views.js`, `cards.js`,
  `asks.js`, `composer.js`, `window.js`, `css.js`; `KIT` is 3** (D224;
  [frontend-kit.md](/docs/frontend-kit.md) → The chat kit). What draws a
  conversation with a coding agent in xbind's Agent tab is now a set of
  modules a tile may import: lit template functions of `(block, ctx)` for a
  transcript's rows, messages, tool cards (terminal output, diffs, a
  subagent's nested calls), change sets, permission requests, plan
  approvals and questions; `<bx-chat-composer>` (the message box: text,
  files, slash commands, pickers, held messages, Send / Stop) and
  `<bx-chat-form>` (a question's form); `ChatWindow` (a long transcript as
  a window of rows); and one stylesheet as text, `chatCssText`, whose
  classes all start with `bxc-`. A view reaches its host only through the
  `ChatCtx` the host hands it. `/vendor/chat/blocks.js` gains the `host`
  block kind (a card the host draws itself), `usageBadge`, `cached` and
  `ChatCtx`'s `readonly`, `role`, `rev`, `state`, `copy`, `openDiff`,
  `signin`, `host`, `sessionRules`; `/vendor/chat/tools.js` `DIFF_LINES`,
  `lineCount`, `headLines`, `diffBody`; `/vendor/chat/ask.js` `stageFiles`,
  `fmtSize`, `ATTACH_LIMITS`. The view modules import lit by URL, so they
  load on a page with no import map. `/vendor/agent-cards.js` and
  `/vendor/agent-css.js` keep their exports (the cards are the kit's; the
  transcript's class names changed to `bxc-…` — they were never a contract).
- **Agent tab: drawn with the chat kit, and what it gains.** The tab looks
  as it did; these are new:
  - **files in the message box** — a paperclip button, a paste or a drop
    stages files as chips; they go with the message (`POST …/queue`
    `attachments`, which the session API took all along: at most 10 files,
    10 MiB each, 20 MiB together — a file past a limit is left out and
    said);
  - **an option that stops the agent asking is confirmed** — a permission
    option xbind marks `explicit` (it raises the session's mode, D225) is
    drawn as a caution and asks "Let the agent stop asking?" in the
    window's dialog before it is sent; Cancel sends nothing;
  - **a call that waits for your answer says so** — its card's badge reads
    "needs approval" while a permission request about it is open;
  - **how full the context is** — the status line says `ctx 26%` (with the
    cost when the agent reports one; amber from 75 %, red from 90 %; the
    tokens in its tooltip) where it said `52 000/200 000 tokens`;
  - **harnesses that are not offered here** — the tab's own chooser lists
    each harness the tile's rules keep out with the reason (`GET
    /agent/providers?cwd=…&all=1` `unavailable`), as the `+` menu does;
  - a question's form says "Answer … first." under itself for a required
    answer that is missing (it was in the status line), and a tool call
    without a title is read from its arguments ("Read a.go:10–49") where it
    showed the tool's name or id;
  - a session that is still starting is polled like a running turn: a tab
    that missed the one live event saying it became idle no longer stays on
    "starting".
- **A tool call's output: a whole output, then a delta.** An update that
  carries both the whole output so far and a further delta (`output` and
  `outputDelta` in one `tool.update`) is read the same way everywhere now —
  the whole output replaces what was gathered, then the delta is appended:
  `sdk/acp`'s `ToolRecord`, the chat kit's (`mergeTool`), `/vendor/agent-tools.js`
  `foldTool` (it took the whole output alone) and the iOS app's port. The
  shared transcript `output` pins it; the scripted test agent's `recap`
  prompt plays it (`sdk/acp/acptest`).

## Older entries

Entries before 2026-11-15 live in archive pages, unchanged, newest first:

- [changelog/2026-11a.md](/docs/changelog/2026-11a.md) — November 2026, 1st to 14th (2026-11-01 to 2026-11-14)
- [changelog/2026-10.md](/docs/changelog/2026-10.md) — October 2026 (2026-10-01 to 2026-10-31)
- [changelog/2026-09b.md](/docs/changelog/2026-09b.md) — September 2026, 28th to 30th (2026-09-28 to 2026-09-30)
- [changelog/2026-09a.md](/docs/changelog/2026-09a.md) — September 2026, 4th to 27th (2026-09-04 to 2026-09-27)
- [changelog/2026-08.md](/docs/changelog/2026-08.md) — August 2026 (2026-08-01 to 2026-08-25)
- [changelog/2026-07.md](/docs/changelog/2026-07.md) — July 2026 (2026-07-05 to 2026-07-30)
