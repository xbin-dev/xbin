# xbind's tools for coding agents

Every coding agent session on a tile — Claude Code, Codex, Gemini CLI,
OpenCode, whichever you start in the Agent tab, with `bx agent run`, from
the app or from a workspace agent — is given one MCP server by xbind,
named `xbin`. Its tools act on the session's tile **as that session**: with
exactly the rights the `bx` command has in the same session's terminal,
nothing wider. They need no token, no key and no network: they work in a
session whose network scope is `none` too.

This page is the tool list and what each one does. How the server reaches
xbind, and the frames behind it: [protocol/agents.md](/docs/protocol/agents.md#the-door-xbinds-mcp-server-for-every-agent-session).
Worked sequences for an agent — try a change on `dev`, ship it, read why a
deploy failed, roll back: [tile-deployments.md](/docs/tile-deployments.md#for-coding-agents).

**Related:** [overview/09-terminals.md](/docs/overview/09-terminals.md)
(agent sessions) · [bx.md](/docs/bx.md) (the same operations from a
terminal) · [mcp.md](/docs/mcp.md) (a different thing: MCP server tiles an
agent made from the agent template binds).

| Tool | What it does | `bx` |
|---|---|---|
| [`xbin_docs`](#xbin_docs) | xbin's builder docs, this workspace's version | — |
| [`tile_status`](#tile_status) | the backend, where saves go, the hold, the deployments, which one this session calls | `bx status`, `bx live-reload`, `bx deployment ls` |
| [`tile_build`](#tile_build) | build and reload now; ok, or the phase that failed with the error and log lines | `bx build` |
| [`tile_logs`](#tile_logs) | a backend's log: the last lines, from a generation or a time, filtered | `bx logs` |
| [`tile_deploy`](#tile_deploy) | deploy, promote, roll back, restart; waits for the result | `bx deploy`, `bx promote`, `bx rollback` |
| [`tile_deployment`](#tile_deployment) | add, remove, branch, reset, run a job now, the deploy log, a diff | `bx deployment …` |
| [`notify_user`](#notify_user) | tell the session's person something, at a level: their inbox, their phone | `POST /api/xbin/notify` from its terminal |

## How an agent sees it

Nothing is configured: xbind names the server in the session's start
(ACP's `session/new` and `session/load`), so it is there in every new,
resumed and restarted session, beside whatever MCP servers the agent's own
settings in your `$HOME` add. Each agent presents the tools to its model
its own way, with the server's instructions: what this server is; where the
`AGENTS.md` is that this agent doesn't read by itself (below); the rules of
each tool offered, which reach agents in workspaces whose `AGENTS.md`
predates the tools; in a session on several tiles, before all that, which they
are and what that means ([several-tiles.md](/docs/several-tiles.md)); and, on a tile without a usable icon of its own, that it
has none and how one is drawn (a sub-agent with
[tile-icon-brief.md](/docs/tile-icon-brief.md), D369; not for a sub-agent or a
scheduled job's run):

| Agent | The tools, to its model |
|---|---|
| Claude Code | `mcp__xbin__tile_status`, `mcp__xbin__tile_deploy`, … |
| Codex | a tool namespace `mcp__xbin` holding `tile_status`, `tile_deploy`, …, described by the instructions — on an upstream with chat completions only, through the connector's translation, the functions `mcp__xbin__tile_status`, …, and the instructions in a system message ([llm.md](/docs/llm.md) §Responses on a chat-only upstream) |
| Gemini CLI | its MCP tools, by name (`tile_status`, …) |
| OpenCode | behind its Code Mode tool `execute`, as `tools["xbin"].tile_status({})`, `tools["xbin"].tile_deploy({to: "dev"})`, …; the instructions in its system prompt |

A tile's rules are its own `AGENTS.md`, the workspace's are the one at its
root. What a coding agent reads of them at the start of a session on a tile:

| Agent | The tile's | The workspace's |
|---|---|---|
| Claude Code | yes, beside a `CLAUDE.md` of the tile's; each file once, also where one links to or imports the other | yes |
| xbin Agent | yes | yes |
| Codex, OpenCode | yes | no: it lies above the tile's own git repository. The instructions name it |
| Gemini CLI | no: it reads `GEMINI.md`. The instructions name it | no; the instructions name it |

On a partitioned tile a session starts in your `$HOME`, so the instructions
name the tile's file to every agent (its `CLAUDE.md` where it has no
`AGENTS.md`).

Claude Code reads an `AGENTS.md` beside a `CLAUDE.md` because its agent
sessions are started with its own setting for it (`instructionFiles`), which
stands above one in your `~/.claude/settings.json`. To have it leave them out,
put `"enabledPlugins": {"cc-plugin-agents-md@builtin": false}` there, or name
the files in `claudeMdExcludes`. A session on an older base image, and a
`claude` you start in a terminal yourself, read the `CLAUDE.md`s only.

Gemini CLI starts no MCP server in a folder it doesn't trust, so xbind
starts it with `GEMINI_CLI_TRUST_WORKSPACE=true`: the tile is trusted, as
the sandbox already bounds it. That also has Gemini read the tile's own
`.gemini/` settings, `GEMINI.md`, hooks and skills, and take the mode it is
given — untrusted, it refuses every mode but `default`.

Which tools a session has follows from the session: every tool here but
`xbin_docs`, `tile_status` and `tile_build` needs the tile API, and is
offered only to a session that has it (`api` on). The server's
`tools/list` is the authority for a session; this page lists them all.

A call's failure — an unknown tool, one this session isn't offered, bad
arguments, the tool's own error or refusal — is the tool's answer
(`isError`), which the model reads; the session goes on. Each call is in
xbind's log with the session's id and the tool's name, never its
arguments.

### Answers

A tool answers in short sentences and aligned text, the most useful thing
first, with the next step where a mistake is likely ("apps/crm has no
deployment named dev … Create it with tile_deployment action=add
name=dev"). The same facts come as `structuredContent`, a JSON object
whose first member, `text`, repeats those sentences — some agents hand
their model the structured content alone (Claude Code passes its JSON;
OpenCode's Code Mode gives the script nothing else) — and whose other
members are named below for each tool. No tool declares an
`outputSchema`.

### Long calls

Some agents' MCP clients give up on a tool call after about 60 seconds,
and ACP has no way to raise it. So **every tool answers within 45
seconds** unless its `wait_seconds` says otherwise (0 to 600; raise it
only where the client waits that long). An operation still running then —
a deploy, a build, a job run now — answers what is known so far, says it
is still running, and names the call that gets the rest: **the same call
again joins it** and never starts a second one (`"Joined a deploy of the
work tree onto dev that this session started 50s ago; no second one was
started."`). An operation ends for that purpose once a call has answered
its result; the next call starts anew.

A call its client cancels (MCP's `notifications/cancelled`, which the
session's agent host passes on) stops at xbind. A deploy xbind had
already accepted goes on, as one does after `bx` is interrupted; a
request not yet sent is not sent.

### What a session may do

Exactly what its terminal's `bx` may, judged by the same routes with the
session's own credential, resolved at each call — so a person who lost
access since the session opened finds its tools refused, and a session
whose person was disabled can do nothing:

- **Its own tile only.** No tool takes a tile: they act on the session's. In a
  session on several tiles the tile tools take one of them
  ([several-tiles.md](/docs/several-tiles.md#for-the-agent)).
- **Every deployment's facts, logs, builds and code moves**, as terminal
  level allows ([tile-deployments.md](/docs/tile-deployments.md)): add,
  remove, deploy, promote, roll back, restart, reset a deployment's data,
  set its branch, run its job now.
- **The person's word.** What `bx` asks a person before doing — moving
  code onto the primary (a deploy, promote or roll back onto it),
  removing a deployment, resetting its data — the tool does only with
  `person_asked: true`: set it only when the person asked for exactly that
  in this conversation. Without it the answer is what would change, and
  nothing changes. Taking the work tree's branch for a deployment assigned
  another (`other_branch`) is the person's call too.
- **Never** a tile manager's act — protecting or reassigning the primary,
  seeding data, copying secrets, limits, edges, deliveries, alwaysOn —
  nor a code move onto a protected primary or an imported tile's `main`:
  those answer the plane's refusal, which is not the agent's to work
  around.
- **A code-only session** (opened without the tile API) gets
  `tile_status` — where saves go, the backend saves reach, the hold — and
  `tile_build` on its own tile, while its person may still open a
  terminal there: a build is what its saves do at its turn's end anyway.
  Nothing else.

## xbin_docs

xbin's builder documentation — the pages served at `/docs/` by the xbind
this workspace runs, so the version that matches it — read and searched
from inside the session.

| Argument | |
|---|---|
| (none) | the list of pages, each with its title |
| `query` | the words to search for (case does not matter): the pages holding all of them, best first — a page whose title, path or headings name them ranks above one that merely mentions them, and the changelog's pages count half — each with its six best-matching lines and a line around each, numbered |
| `page` | a page as the list names it (`tile-deployments.md`, `protocol/agents.md`; `bx`, `/docs/bx.md` and `docs/bx.md#section` work too): its text, numbered from `line` |
| `line` | with `page`: the line to start at |
| `page` + `query` | the search within that page |

An answer is at most 16 KiB. A longer page comes in parts: each part ends
with the call that reads the next (`{"page": "changelog.md", "line": 412}`),
with the sections after it and the line each begins at, and with where the
whole page is on xbind (`/docs/<page>`, for a session that can reach it). A search with more matches than fit names the pages it
left out.

```json
{"query": "deployment rollback"}
{"page": "tile-deployments.md"}
{"page": "tile-deployments.md", "query": "promote"}
```

## tile_status

The tile's state, in one answer: the backend of the deployment this
session calls (or `deployment`): running, building, failed with the error,
its generation; **where saves go** (which deployment live reload rebuilds,
or that someone paused it, with how many files changed since); the
**hold** while an agent works; this session's target; each deployment's
code, branch, backend and URL; deploys in progress; **how a notification
this tile sent could be better** (it names no place to act, nothing can say
it is done, its picture was left out: `notifyHint`, about the last one
stored, never whom it went to); and what to do next.

| Argument | |
|---|---|
| `deployment` | the deployment whose backend to report (default: the one this session calls) |

```
apps/crm, main (the primary): backend healthy, gen 12, up 3m.
Saves reach dev only (live reload follows it); main, the primary, runs c:3f2a1c9.
Saves are held while you work: nothing rebuilt yet, 2 file(s) changed (main.go, api.go). tile_build builds them now; otherwise they build when your turn ends.
This session's calls, and tile_logs by default, reach main (the primary), which is not where saves go: a fix may not be running where you look.

  NAME  ROLE     CODE                   BACKEND      URL
  main  primary  pinned c:3f2a1c9       healthy g12  /c/apps/crm/      <- this session
  dev   -        follows the work tree  healthy g3   /c/apps/crm+dev/  <- saves go here

Next: When the person asks to ship it: tile_deploy action=promote from=dev to=main person_asked=true.
```

`structuredContent`: `{text, tile, backend:{deployment, state, gen,
error, uptimeSec, restarts}, saves:{reach, paused, pausedBy, pausedAt,
changedSincePause}, sessionDeployment, hasDeployments, primary,
protectedPrimary, imported, partition, deployments:[{name, primary, code
("work-tree" or a checkpoint), branch, state, gen, error, url, api,
deploying, lastDeploy}], tileAPI, notifyHint, hold:{enabled, held, changed,
paths, sessions, since, building}}`. A code-only session's has `tileAPI: false`
and no deployments.

## tile_build

Build and reload the tile now — the deployment live reload follows — and
answer how it went, as `bx build` does
([protocol/runtime.md](/docs/protocol/runtime.md#build-now-and-the-turn-hold)).
While an agent works, saves don't rebuild or reload the tile; they build
once when its turn ends. `tile_build` is how it runs or tests what it
wrote before then (its own requests to the tile's API build first by
themselves). A build is shared by everyone who asks while it runs.

| Argument | |
|---|---|
| `wait_seconds` | as for every tool (default 45): a build still running answers "still building"; `tile_build` again joins it |

```
Built and reloaded apps/crm: generation 13 serves now (4s).
Its first log lines:
listening on the socket
```

```
The build of apps/crm failed (phase build): generation 12 keeps serving.
./main.go:41:2: undefined: handler
Fix it and call tile_build again; more of the log: tile_logs.
```

A start failure says `did not start (phase start)` with the error and the
new generation's log lines; a tile without a backend answers that its
pages reloaded. Refused while live reload is paused, or when it follows a
deployment assigned a branch — the answer says what to do instead
(`tile_deploy`, or check out the branch). `structuredContent`: the build's
result `{text, tile, deployment, ok, backend, phase, error, gen, log,
durationMs}`, with `changedSince` (files saved since the build began) or
`refused`.

In a session on several tiles, without `tile`, it builds every tile that has
changes, or that failed last time, as one change, and answers for each. What the
session let go of at a question and is still being built is waited for and answered,
not built again ([several-tiles.md](/docs/several-tiles.md#when-it-goes-live)).
A build that fails after the turn, because the agent was answered "still building"
and didn't call again, xbind tells it by itself.

## tile_logs

A backend's log — what it printed, and xbind's markers where each
generation started or stopped and where a deploy failed with the
compiler's output — read from the log's last MiB (`GET /api/xbin/logs`,
what `bx logs` serves), newest last.

| Argument | |
|---|---|
| `deployment` | whose log (default: the one this session calls) |
| `lines` | the last lines to show, 1–1000 (default 100) |
| `since_generation` | from that generation's start marker on |
| `since` | from a time on: RFC 3339, or a duration ago (`10m`). A backend's own lines carry no time: this starts at the first marker xbind stamped at or after it, or — none since — at the current generation's start, and says so |
| `filter` | only lines holding this text (case does not matter) |
| `regexp` | only lines matching this RE2 expression (instead of `filter`) |

```json
{"filter": "error", "since_generation": 12}
```

The answer opens with whose log, how much was read and the newest
generation, and says when older lines were cut (at `lines`, or 48 KiB of
text; a line is cut at 2,000 bytes). `structuredContent`: `{text, tile,
deployment, shown, matched, read, cut, readAll, generation,
generationStartedAt}` — the lines are in `text` only.

## tile_deploy

Move code onto one of the tile's deployments and wait for the result:
the dry run first (what changes, for whom), then the request naming the
code the dry run reported, then the deploy.

| Argument | |
|---|---|
| `to` | the deployment that gets the code (required: a code move never guesses its target) |
| `action` | `deploy` (default: a fresh checkpoint of the work tree, or `checkpoint`), `promote` (`to` gets exactly `from`'s code), `rollback` (the previous checkpoint in `to`'s deploy log, or `checkpoint`), `restart` (a new generation of the code it runs, moving none) |
| `from` | `promote`: the deployment whose code to give |
| `checkpoint` | `deploy`, `rollback`: a checkpoint id from the deploy log (`c:3f2a1c9`) |
| `other_branch` | `deploy` of the work tree onto a deployment assigned another branch: take the work tree's this time — only when the person asked |
| `person_asked` | required for a code move onto the primary: the person asked for exactly this in this conversation |
| `dry_run` | say what would change and change nothing |
| `wait_seconds` | as for every tool |

```json
{"to": "dev"}
{"to": "main", "action": "promote", "from": "dev", "person_asked": true}
{"to": "main", "action": "rollback", "person_asked": true}
```

```
dev now runs c:9be41d2 (deploy 15, ok in 23s). Open it at /c/apps/crm+dev/.
Live reload is paused now (it was on dev): later saves reach nothing until someone resumes it.
```

A failed deploy changes nothing anyone uses; its answer says which phase
failed, the error, and the deploy's output from that deployment's log
(from its `--- deploy of c:… failed` marker). Onto the primary without
`person_asked` the answer is `Not done: this moves code onto main, the
primary of apps/crm, …` with the dry run's report. `structuredContent`:
`{text, tile, action, to, from, result (ok | failed | cancelled |
unchanged | refused | not-confirmed | dry-run), checkpoint, deploy (the
deploy log entry), impact (the dry run's report), savesReach}`; a call
still running answers `{text, running: true, operation, seconds, again,
deploy}`.

## tile_deployment

Manage the tile's deployments, as `bx deployment` does.

| `action` | Arguments | |
|---|---|---|
| `add` | `name`, `from` (`work-tree` default, `primary`, `c:<id>`), `attach`, `branch` or `new_branch`, `other_branch` | a new deployment with its own URL and empty data; its first build is waited for. `attach`: live reload follows it, so later saves reach it and nothing else |
| `remove` | `name`, `person_asked` | deletes it with its data, secrets and logs |
| `branch` | `name`, `branch` or `clear` | the branch it requires: the work tree feeds it only while on that branch |
| `reset` | `name`, `vault`, `person_asked` | empties its data (`vault`: its secrets too) |
| `run_now` | `name`, `job` | delivers one of its cron jobs once; anything it sends is real |
| `log` | `name` (default: every deployment), `id` (one attempt, with its error and output), `limit` | the deploy log, newest first |
| `diff` | `from`, `to` (a deployment, `c:<id>` or `work-tree`; default the primary → the work tree), `path`, `patch` | the files that differ with line counts, or the patch (48 KiB at most) |

The changing actions take `dry_run` and `wait_seconds`.

```json
{"action": "add", "name": "dev", "attach": true}
{"action": "log", "name": "dev"}
{"action": "diff", "from": "main", "to": "dev", "patch": true, "path": "main.go"}
{"action": "remove", "name": "dev", "person_asked": true}
```

`structuredContent`: `{text, tile, action, name, result, url, deploy,
entries (log), more, impact, diff:{from, to, files:[{path, status, added,
removed, binary}], truncated}, jobStatus}`.

## xbin Agent's own sub-agents, forks and workflows

These aren't the door's tools: xbin Agent brings them itself, always
(D409–D411), and no switch is needed. They work in the session's own
process and sandbox, on the same files, on the same model:

| Tool | Does |
|---|---|
| `subagent_spawn` | a **sub-agent**: starts blank, on a task that says everything — in the background with `wait: false`, its answer then comes as a message. With `fork: true` a **fork**: it starts with the whole conversation (D410) |
| `subagent_wait`, `subagent_status`, `subagent_result`, `subagent_message`, `subagent_cancel` | wait for some, look in, read an answer whole, write to one (a finished one works again), stop some |
| `workflow` | a **workflow**: a script that starts many of either and combines their answers (D411) — while its person has it on ([harnesses.md](/docs/harnesses.md)) |

Only the conversation starts them, not one another: at most 500 in a
session's life, 8 model calls at once in all. What one does shows under the
call that started it, with its steps and tokens, in the tile window and in
the app; a workflow is one card. **A turn lasts until they are done** — the
person can write meanwhile — so Stop stops them all, and the tile's reloads
and builds wait for them (D344). In "Ask before changes" each asks for its
own changes, and the request says whose it is.

They share the files. A `write`, which replaces a file whole, is refused over
one that changed since the agent that writes last read it, until it reads it
again, and says who changed it where that is known: another of them, or
somebody else, a person in the editor or another session on the tile. A command
counts as somebody else, also one of its own. That holds in every session, with
or without sub-agents, and on in one that is resumed. An `edit` is made against
the file as it is, and a file the agent never read is written as asked. xbin
Agent is told never to give two sub-agents one file. Commands a
sub-agent leaves running are stopped when it ends, which its answer says.

## Sub-agents: agent_spawn, agent_message, agent_status, agent_cancel

xbin Agent can start other coding agents — Claude Code, Codex, Gemini
CLI, OpenCode, or another xbin Agent — as **sub-agents** (D345): sessions
of their own on the same tile, for the same person, each a sandbox of its
own. They show wherever sessions show: as tabs after their parent's in
the tile window, in the person's history, in the app. A sub-agent's
questions and permission requests go to its person — never to the
session that started it.

**Who is offered them.** Only a session of xbin Agent, and only when all
hold: it is not a sub-agent itself; it holds the tile API (a sub-agent
opens as that session's own `bx agent run` would: a code-only session
starts none); the workspace allows sub-agents (`GET/PUT /agents/policy`
`subagents`, allowed by default:
[protocol/orgs.md](/docs/protocol/orgs.md)); and its person switched them
on — Settings → You → Coding agents, **Let xbin Agent start other coding
agents**, off by default ([harnesses.md](/docs/harnesses.md#sub-agents)).
Other coding agents are never offered them; a sub-agent running xbin
Agent isn't either.

| Tool | Arguments | Does |
|---|---|---|
| `agent_spawn` | `task` (required: the whole task — a sub-agent knows nothing of the conversation), `harness` (`claude`, `codex`, `gemini`, `opencode`, `xbin`; default: the person's choice for sub-agents, else the first that can run for them here — xbin Agent last — never one they hid), `label` (a few words people see; default: the task's first line), `wait` (default `true`), `wait_seconds` | starts it, and answers its id and — when it finished within the wait — its answer and the files its turn changed |
| `agent_message` | `id`, `text`, `wait` (default `true`), `wait_seconds` | a follow-up as its next prompt: taken at its next step where its agent takes messages mid-turn, else held for its turn's end |
| `agent_status` | `id` (absent: all of them), `wait_seconds` (wait for a change first) | its state, the turn it is on, its last answer and changed files |
| `agent_cancel` | `id`, `end` | stops its running turn (it stays, for a follow-up) — or, with `end`, ends it (its transcript stays in the person's history) |

**No call blocks long.** An MCP client may give up on a call after about a
minute: a wait is 45 seconds by default and `wait_seconds` sets it, up to
600 (use more only where the client waits that long — xbin Agent's own
does). A wait ends early when the sub-agent stops for its person.

**A result comes once.** Each finished turn of a sub-agent reaches its
parent exactly once: as the answer of a call that waited for it, or else
as a message in the parent's conversation, from xbin — marked as a
sub-agent's, not the person's (`message.delta` `from: "subagent"`,
`child`: [protocol/agents.md](/docs/protocol/agents.md#agent-session-events)) — which a
working parent sees at its next step (where its agent takes messages
mid-turn; else at its turn's end) and an idle one starts a turn on. A
sub-agent that stops for its person — a question, an approval, a sign-in
— tells its parent so, once a turn; only the person can answer it, in the
sub-agent's own tab. A turn the parent stopped itself (`agent_cancel`) is
no news to it.

**The result** is the sub-agent's last answer — what it wrote after its
last tool call, else in its turn — at most 8 KiB (cut, saying where the
whole transcript is: its session, in the tile's Agent tab), and the files
the turn changed, from xbind's own diff of the turn where the tile is a
git repository (else "not known", with why). Before an answer or an error
reaches the parent, whose model runs on the workspace's connector, the
exact value of the sub-agent's saved sign-in, where it carries one, is
replaced with `[saved sign-in]` — **a guard against accidents** (a tool
that printed its environment), on top of the masking of the transcript
itself: not a boundary
([agent-signins.md](/docs/agent-signins.md#sub-agents-of-xbin-agent)).

**What a sub-agent gets.** The parent's tile and directory, its target
deployment, its network scope and tile API — never wider (no GPU; the
person's real home only where the parent has it; the restricted sandbox
tier, as for `bx agent run`) — in its coding agent's mode that works
without asking in xbin's sandbox. It can't start sub-agents of its own.
What it runs on: the workspace's models (the default), or — where the
person chose "my sign-in" for that coding agent, opened the parent
themselves, and the sign-in rule allows it — their saved sign-in
([agent-signins.md](/docs/agent-signins.md#sub-agents-of-xbin-agent)).
Otherwise the start is refused, in one sentence saying why and what the
person can change.

**Limits.** 3 sub-agents work at once per parent (starting, working or
waiting for the person; a fourth is refused), 8 are open at once; each
counts in the person's session limit. A sub-agent ends when its parent
ends — closed, crashed, or ended with xbind — and 30 minutes after its
last result reached its parent while it rested; its transcript stays in
history, naming its parent.

**The parent never** answers a sub-agent's permission request or
question, changes its mode, reads its environment, or reaches a session
that isn't its own child: no tool does the first three, and every tool
that names a session finds it among the caller's children only — the
person's other sessions, another parent's children and other people's
sessions answer "no sub-agent". (An agent session's token is refused on
the routes that answer requests, as before:
[protocol/agents.md](/docs/protocol/agents.md).)

**While sub-agents work** the tile is held like for any agent turn
(D344): a sub-agent's turn holds it, and one build follows when the last
session working there stops.

## Scheduled jobs

Three tools for [scheduled jobs](/docs/agent-jobs.md) (D346) — prompts
xbind runs as new xbin Agent sessions on the tile, on a schedule, for the
session's person. An agent **proposes** a job; only the person enables it,
in their own session. Offered to an **xbin Agent** session with the tile
API (`api` on) that is neither a scheduled run itself nor a sub-agent,
while the workspace's scheduled jobs are on — judged as `bx agent jobs`
from the same session's terminal: its person's jobs on its tile, nothing
wider.

| Tool | Arguments | Does |
|---|---|---|
| `schedule_propose` | `name`, `cadence` (5-field cron, `@every <duration>`, `@daily`…; at least 15 minutes apart), `prompt`, `deployment?` | Stores a job on this tile for this person as **proposed**: it runs nothing. The answer names it (`xbin-job:<id>`), says its cadence in words, and says the person must enable it — they see it in the conversation as a card with **Enable**, and in the tile's Scheduled list — and that the agent cannot |
| `schedule_list` | (none) | This person's jobs on this tile: id, state (proposed, on, off), cadence in words, next run, last outcome |
| `schedule_remove` | `id` | Removes one of this person's jobs on this tile — a proposal, or a job that is on or off |

The server's instructions say it too: a run is a fresh session with no
memory of the conversation, so the prompt must stand alone; a run's changes
build and go live at the end of its turn like any turn's, so a job that must
not touch what people use names a deployment (`dev`).

```json
{"name": "Nightly deps", "cadence": "0 3 * * *", "prompt": "Check go.mod for outdated modules; update them on dev, run the tests, and report what changed.", "deployment": "dev"}
```

## notify_user

Tells **the session's person** something while they are not watching — what
a scheduled run found, a result they asked to be told about, a deadline
(D347). The rule its description gives is every sender's (D438): **notify
only when the person can do something about it, say in the title what; quiet
for what finished; otherwise it stays in front of them until it is done, so
say when it is.** It becomes a row of their [notification
inbox](/docs/protocol/notifications.md) and a push to their xbin app (a
`quiet` one without a sound). Opening it opens **this session** (link
`agent/<session>`); it joins the session's group in the inbox. The agent
chooses the words and the level; nothing else:

| Argument | |
|---|---|
| `title` | what to do, its verb first, or what is ready or happened, plain text (required unless `done`; 80 characters, cut beyond) |
| `body` | the one or two facts they need (400 characters) |
| `level` | `quiet` (something finished: no sound, ends when they open it), `normal` (the default: they must act on it, or must know it; it stays on their web and their phones until it is done or they put it away), `important` (the same, and acting late would cost them) |
| `key` | `a–z 0–9 -`, at most 40: what `done` names; a later call with the same key replaces the notification instead of adding one (ref `agent:<session>:<key>`; a scheduled job's runs share theirs: `job:<job>:<key>`) |
| `done` | `true`, with a `key` and nothing else: what the person was told under it is done; it goes from their screens (`POST /notify/resolve`). It costs no budget |

It is the session's own `POST /notify` — what `curl` with its terminal's
`XBIN_TOKEN` could send, served in-process as that token
([devices.md](/docs/protocol/devices.md) §Push notifications): only the
session's person, only while they may read the tile; the tile's flood
bound (for its terminals, per person: 20 at once and 120 an hour as asked,
then up to 120 more an hour kept quiet, then refused — protocol/notifications.md
§Budgets), its deployment (a non-primary
one never notifies) and the person's cap for the tile (they can hold it to
normal, quiet or off) all apply as there. Offered to every session that
holds the tile API — every coding agent, sub-agents and scheduled runs
included; not to a code-only session (it has no token to be judged as).

**Budgets**, the door's own on top of xbind's: of the calls that interrupt
(`normal`, `important`) at most 3 in any ten minutes and 6 an hour per
session; of `important` ones at most 2 an hour per session and 6 a day
per person. Over a budget the call goes `quiet` — over an important one,
`normal` — and the answer says which budget, with its numbers. A call xbind
refused costs nothing.

**One finish, one notification.** A turn whose `notify_user` reached the
person raises no automatic "Agent finished" row of xbind's beside it when it
ends: the agent's own opens the same session. One lowered to `quiet` by a
budget or the person's cap, or not sent, leaves xbind's as before, and a turn
that ends in an error or another stop reason is still said.

**The answer** says what was kept: `Listed in <person>'s notifications as
<level>.` or `Kept in <person>'s inbox as quiet…` — never whether a phone
got it (that is the person's to read: protocol/devices.md §The trail) —
then, when the level is lower than asked,
why (this budget, xbind's flood bound or budget for the tile — in xbind's
words with its numbers — or the person's settings), and how it ends: with the
key and `done: true`, or, without a key, only by the person — or `Not sent:
<why>` (past the flood bound: xbind's words and when it takes more). Its
structured content: `{sentTo, level, asked, ref}`; a done one's `{done, ref}`.

The server's instructions say the rule too, and: while the person is not
watching, a few an hour, never for progress, questions or the end of a turn
they watch. A [scheduled job](/docs/agent-jobs.md) on `notify:
failures` (a new job's default) tells its person nothing of a run that
finishes quietly: its run's prompt says to call `notify_user` when what
the job looks for is there.

```json
{"title": "Sell ACME? It fell below 100", "body": "It trades at 99.20 (−4 % today).", "level": "important", "key": "acme-below-100"}
{"key": "acme-below-100", "done": true}
```
