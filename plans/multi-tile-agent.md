# Sessions on several tiles (the multi-tile agent)

> Status: live (third version, after the owner's answers of 2026-12-28; built on `mt/several` by 2026-12-29, D441, not released)

The owner, 2026-12-28: "Both workspace agent and from a tile terminal screen it should be
possible to spawn a new type of agent session, 'multi-tile agent', essentially a tile agent
with R/W access to a predefined set of tiles, optionally including api access to multiple
tiles. The usecase is having a single powerful tile agent manage changes to multiple tiles at
the same time, eg. when there is a whole tile family sharing some API that needs to change."

Two versions of this plan let the agent work on copies of the tiles. He decided otherwise the
same evening:

1. "Would go with simple/convenient here, which is direct mounts. This removes a mountain of
   complexity around merges etc."
2. "The agent, ideally with same semantics as normal, so at end of agent turn. Users should be
   able to spawn really complex multi-tile agent-driven mutations without having to interact at
   all."
3. "This should work on all tiles a given person can edit. 'multi-tile terminals/agents' are
   bound to a user who spawned them, and opening them requires that that user has edit access
   to the related tiles".

## 1. What it is

**A session, a coding agent's or a terminal, that has several tiles instead of one. Everything
else is what a session on one tile does today.** Whoever builds a part of this and finds a
question the rules below don't answer takes what one tile does.

The *first* tile is the one the session starts in (`cwd`), the tile it was started from. The
*others* are named beside it. There is no group of tiles that is kept, named or owned; the set
is a fact of the session, fixed while its process runs. To change it the session is opened
again with its conversation, which restarts already do.

## 2. One rule for each question

About 120 places ask for "the session's tile". Each gets one of five answers:

| Rule | Where |
|---|---|
| **each** tile has to pass | opening, resuming and restarting it; seeing, attaching to, prompting, answering and reading it; the coding agent, the model and the network allowed there; the person's own home and saved sign-in |
| **any** tile matches | what ends or restarts a session: a tile deleted, its partition switched or wiped, its primary protected or reassigned, trust in its source gone. Which sessions are on this tile: holds, sandbox lists and their filters, stop-and-wait |
| the **first** tile stands for it | start directory, dev layer, fresh home, `XBIN_COMPONENT`, `XBIN_TOKEN`, `?deployment=`, a VM's name, the model use it is counted under, a notification's tile and icon, sub-agents' directory, a proposed job's tile, the window that has its tab |
| **per tile** | the read-write bind, the terminal token with its deployment and partition, git's credential and the `xbin-deploy` remote, the hold, the snapshots its changes are read from, the tool server's tools (an argument `tile`), what `bx` means |
| **once**, and once for each organisation | the limits on open sessions: one for the person, one for the workspace, one for each organisation that owns one of the tiles |

One set type carries it (`internal/term/several.go`), with `first`, `all`, `has` and `several`.
`Session.tile` and `Session.Cwd` are read nowhere else to decide anything. A test lists the
readers and fails for a new one.

## 3. On the wire

- `POST /term/sessions` and `POST /term/sessions/{id}/restart`: `tiles: ["apps/orders", …]`, all
  tiles of the session. `cwd`'s belongs to it, named or not. `/ws/term?cwd=…&tiles=…&tiles=…` for
  a terminal. At most 50. One tile is an ordinary session and says nothing of `tiles` anywhere.
- A refusal names its tile: `403 {"error": "apps/shop: your account doesn't have terminal access
  to this tile", "tile": "apps/shop"}`. Nothing is dropped in silence and nothing opens in part.
- A session's row, a past session's and the `term` and `session` events' data carry `tiles`: the
  first, then the others sorted, only with more than one. `kind`, `cwd` and an event's
  `component` stay what they are, with the first tile.
- `GET /term/sessions?cwd=<tile>` and `GET /agent/history?cwd=<tile>` answer as today. With
  `&several=1` they add the sessions that have `<tile>` among their others.
- `files.changed`: each change carries `tile` when the session has several, and its path is that
  tile's. `GET …/diff?path=…&tile=…`.
- `GET /term/sessions/tiles?cwd=<tile>`: what a picker shows. `{tiles: [{tile, name, can, why?,
  calls?, calledBy?, near?, others?: ["bob"], trusted?}], last: […]}`: the tiles the person may
  know, neighbours first, `can` where a session may have it, `last` the set of the last such
  session that started here.
- In the sandbox: `XBIN_TILES`, a JSON object from each tile to its token (`""` without the tile
  API). Absent in an ordinary session. `XBIN_COMPONENT`, `XBIN_TOKEN` and `XBIN_DEPLOYMENT` are the
  first tile's, so everything written for one tile works.

## 4. Who may

- **Start**: who may open a session on each of the tiles today. No tile is left out for a reason of
  its own: several editors, an organisation's, protected, paused, imported, per person, chrome: what
  one session may do there, this one may do there.
- **It is its person's.** Only they see, attach to, prompt, answer, read or resume it, and only
  while they may open a session on each of its tiles that still exist. An admin sees that it runs,
  whose it is and on what, and can end it; no admin and nobody viewing as its person reads or drives
  it.
- **No tile's credential reaches it**, also not the first tile's: not another session's token, not a
  page, not a backend. Its own tokens do what an ordinary session's token does with itself. A session
  opened with a session's token (`bx agent run`, a sub-agent) has at most the tiles that one has.
- **Every token of the session is the session's**: `AgentToken`, `minterOf` and the limits on what a
  token opens know all of them. A token that wasn't known would let an agent approve its own requests.
- **Home and sign-in**: the person's own when each tile is theirs alone or trusted, else the first
  tile's fresh home. The question at the start (`needsHome`) names all tiles that others can edit;
  "my home" trusts each of them, as the answer for one tile does.
- **Network, coding agent, model**: a scope, an agent or a model is offered when each tile's owner and
  organisation allows it. What isn't names the tile that forbids it.
- **Partitioned tiles**: the session's transcript goes when the partition of any of its tiles is wiped.

## 5. When it goes live

As with one tile: when the agent's turn ends, by itself, with nothing to press.

- All tiles are held before the agent has the prompt, and let go in one step at the turn's end.
- Then all changed ones **build at once, and take over together**: none starts before every other is
  compiled, each then starts its new version beside the old one, and none takes its calls before every
  other is up or has failed (five minutes at most). The pages reload after that. So the time in which a
  new tile meets an old one is milliseconds, not the slowest build, and a new version that changes its
  stored data when it starts does so beside its old one for the slowest start, not the slowest compile.
  The barrier is two waits in the runner: before a compiled version starts, and right before it is
  installed. Where the tiles don't fit into memory twice they start one after the other, once compiled.
- Who doesn't wait: a tile whose old version isn't running (nobody is served by it, and another tile's
  start may be asking it), a person's partition, and at the second wait a VM backend with files (its
  old version has to stop before it starts). One that isn't running is built and started all the same:
  else its new code would first be tried by whoever opens it next. Nobody waits for it.
- A tile that the next turn takes and saves again before it was compiled goes live with that turn. A
  tile that is stopped, or disabled, leaves the others and doesn't start.
- A tile that fails to build or start keeps its old version, as today, and the others go live. One that
  doesn't start is started once more beside their new versions before it counts as failed.
  **xbin tells the agent in a message of its own** ("apps/stock doesn't build since your turn ended",
  with the compiler's words), and it goes on by itself, twice in a row at most. It is told once, by the
  let-go that is done last; a build that outlasts the `tile_build` that asked for it is told when it
  fails; and what a session wasn't told goes along to the one that takes its place.
- `tile_build` without `tile` builds every tile with changes, together, one answer for each. A request
  with the session's own token to one of its tiles builds all changed ones first: what it calls is what
  it wrote.
- Live reload paused, another deployment followed, a branch assigned, another agent at work in one of
  them: that tile does what it does today, and the answers say so per tile.

## 6. What the agent has

- The tiles writable at their usual paths, the rest of the workspace readable as today. Each coding
  agent is given the other tiles as further directories (`Reach`, ACP's `additionalDirectories`).
- One text from xbind's tool server, first of its notes: the tiles with their full paths and titles,
  who calls whom among them, that all are writable and go live together when the turn ends, that each
  tile's own `AGENTS.md` holds in it and is to be read before that tile is changed, that `bx` acts on
  the tile of the directory one stands in (or `-t <tile>`), and that `tile_build` tries all of them.
- `bx`: a tile named on the command line, else the one the directory lies in, else the first; with
  that tile's token. `bx token [tile]` prints one, for `curl`.
- Tools: `tile_status`, `tile_build`, `tile_logs`, `tile_deploy`, `tile_deployment` take `tile`, only
  offered with several; without it the first, but for `tile_build` (all) and `tile_status` (a line for
  each).
- Changes are read per tile. After a tool call only the tiles that were written are looked at, at the
  turn's end all.
- xbin Agent takes further directories and has a wording for several tiles. A sub-agent has its
  parent's tiles. A member's session on several tiles has the memory cap
  of up to four.

## 7. On the screen

**Start.** The start screen stays one screen. Beside "Start a session in orders" stands `Add tiles`. It
opens a list over the screen: search, ticks, neighbours first, one press each for `Last time`, `Calls
it`, `It calls`, `Same folder`. Then the head says the tiles as chips, and every start there is, Bash,
each coding agent, starts on all of them. A tile that can't be added stands grey with a word.

**Session.** Its head has one chip more, `6 tiles`: a list with each tile's changed lines, whether it
builds, failed or is live, a press opens its window or its differences, and `Add tiles`, which opens
the session again with its conversation. An ordinary session offers `Add tiles` too. Its name is the
agent's title, else "orders and 5 more".

**While its turn runs** `Add tiles` waits for the turn's end, at xbind and not in the page (`when: "idle"`),
as another sign-in does: every browser shows it and can take it back, what is written meanwhile goes to
the session that takes over, and that one keeps the tab, the place and the message line. Where the new
set takes the person's own home away, the agent starts without its memory and is told what was said, as
text, 40,000 characters of it at most.

**Elsewhere.** Its tab is in the first tile's window. In the others' windows it is a row under the
running sessions of the start screen and in the `+` menu, and the strip on the tile says "Claude Code
works here and on 5 more tiles"; a press opens it.

**The app**: the same with its own controls: `Add tiles` in the launcher, tiles in the session's head,
the row under each tile, the approval with all tiles.

**The admin**: a group `Multi-tile` in Sandboxes and in Resources with person, tiles, agent, CPU,
memory, since, and Stop. Stop stands on every session's row in Sandboxes: the right exists today, the
button doesn't. A session's use is counted once, in that
group, and in no tile's history; so is its VM in the VM budget.

## 8. The workspace agent

`tile_agent_brief` takes `tiles`; it says when to use it: one change that has to fit in several tiles
at once. One approval shows every tile, its level and who else can edit it, with a tick each, and the
one line of trust where others can. It is allowed only once every row was on screen, by a client that
says it can draw it (`knows: ["tiles"]`). A plan's start line takes `tiles` the same way. Every rule
it is held to for one tile is asked for each: hidden, scope, agents off, the organisations' models. It
follows, messages and ends it as any other. "Also invoices" is a continue with more tiles, one
approval. It hears of a turn once what that turn saved runs or doesn't (two minutes at most), so that it
never tells its person "done" of a tile that is still being built.

## 9. What follows from it

Said in the documents, not asked of anybody:

- The code of each tile runs in the session (tests, build scripts, hooks) with write access to the
  others and their tokens. Whoever can edit one of the tiles can reach the others through it.
- While the agent's turn runs, everybody's saves in all of its tiles wait, as they do in one tile today.
- An agent that stops in the middle to ask something lets go, and what is written so far goes live.
  The agents that act without asking don't.
- Taking back is git's, per tile, as today.

## 10. Left out

Copies of the tiles, trials beside the live ones, a list or a name for a family, one press that takes
back all tiles: the second version of this plan has them, in the repository's history on `mt/plan`.
Scheduled jobs on several tiles. Holding all back when one of them fails: the others go live.

## 11. What building it found

Faults that sessions on one tile had too, and that were mended with it. Each has its test, and its line
in the changelog of 2026-12-29:

- A replaced backend that was told to stop dropped what it was answering. It is told once it has answered.
- Two who save one file lost one of the saves (compare, then replace). `sdk/savefile` exchanges the two
  files and looks at what it got; the workspace's `xbin.json` is changed from the file as it is.
- A `reload` after a `build-error` wiped it. The reload comes first.
- A page whose event socket was closed missed the reloads. They are numbered, and asked for.
- A machine without free memory ended xbind first. It ends a sandbox first.
- A backend that was stopped, or disabled, while it compiled started all the same.
- A nested tile that was set apart was readable through the outer one. Viewing the workspace as a person
  showed the names and command lines of sessions it doesn't open.
- An approval said "No internet" of a start that had it.
- Who edited a file since the agent read it lost that to the agent's `write`.

**With real models** (2026-12-29; "order ids become text" in six tiles in Go, Node and Python, without a
word on how): xbin Agent twice, OpenCode and Codex, each with nothing pressed and 36 of 36 checks that it
didn't see; the backends changed within 51 to 76 ms of each other. From one sentence to the workspace
agent, twice: one agent on all six and one approval, all six live within 62 and 60 ms, in the second run
3 min 47 s after the sentence, and an answer that says of each tile what was checked and what is taken on
trust. People used the shop all the while: none of 32,415 requests failed in the first run and 4 of 28,017 in
the second, all in the tenth of a second after Orders' new version had replaced its table and before it
took over. The note of such a session says since that a column which changes its type is a new column: the
next model wrote that, with a trigger for what the old version still inserted, and none failed by it.

Known and left: pages are served as saved while the turn runs, as with one tile, here for as long as the
agent takes for the rest; a file system without exchange (NFS, CephFS) keeps a short moment in which a
save can be lost.

## 12. Parts

| | Part | Where |
|---|---|---|
| core | the set, gates, tokens, binds, env, git, home, sign-in, network, model, limits, sweeps, history, events, snapshots, hold; the picker's route | `internal/term`, `internal/auth`, `internal/server` (sessions), `internal/sbx`, `internal/broker` (what they ask) |
| live | taking over together, letting go together, build first, `tile_build`, the message after a failure, tools with `tile` | `internal/runner`, `internal/turnhold`, `internal/boot`, `internal/agenttools` |
| agent | further directories, the text, `bx`, xbin Agent, the workspace's `AGENTS.md`, the page in the documents | `sdk/acp`, `cmd/bx`, `builtin-templates/agent` (tile mode), `docs` |
| web | start screen, picker, head, rows, strip, history, differences | `web` |
| app | the same | `native/ios` |
| workspace agent | brief, approval, plan line, rules | `internal/server/delegate*`, `internal/delegation`, `builtin-templates/agent` (`ws_*`), `web` (approval) |
| admin | the group, Stop, the tile's Runtime | `workspace-template/tiles/admin`, `internal/boot` (lists) |

**Checks that decide.** Each refusal of section 4 sent for real, for the first tile and for another.
Every row of section 2 with a second tile: deleted, partition switched, protected, trust gone, level
gone, while the session runs. Six real backends that change one API while people save all the time: none
of their requests fails or meets a mixed answer for longer than the switch. A tile that never builds,
one whose start asks another of the set, one without a running version, a paused one. Then four coding
agents with real models on a family of six tiles in Go, Node and Python: does the family work
afterwards by checks the agent doesn't see, with nothing pressed.
