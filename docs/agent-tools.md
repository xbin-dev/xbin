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

## How an agent sees it

Nothing is configured: xbind names the server in the session's start
(ACP's `session/new` and `session/load`), so it is there in every new,
resumed and restarted session, beside whatever MCP servers the agent's own
settings in your `$HOME` add. Each agent presents the tools to its model
its own way, with the server's instructions (what this server is, and the
rules of each tool offered — they reach agents in workspaces whose
`AGENTS.md` predates the tools):

| Agent | The tools, to its model |
|---|---|
| Claude Code | `mcp__xbin__tile_status`, `mcp__xbin__tile_deploy`, … |
| Codex | a tool namespace `mcp__xbin` holding `tile_status`, `tile_deploy`, …, described by the instructions — on an upstream with chat completions only, through the connector's translation, the functions `mcp__xbin__tile_status`, …, and the instructions in a system message ([llm.md](/docs/llm.md) §Responses on a chat-only upstream) |
| Gemini CLI | its MCP tools, by name (`tile_status`, …) |
| OpenCode | behind its Code Mode tool `execute`, as `tools["xbin"].tile_status({})`, `tools["xbin"].tile_deploy({to: "dev"})`, …; the instructions in its system prompt |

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

- **Its own tile only.** No tool takes a tile: they act on the session's.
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

An answer is at most 50 KiB. A longer page comes in parts: each part ends
with the call that reads the next (`{"page": "changelog.md", "line": 412}`)
and with where the whole page is on xbind (`/docs/<page>`, for a session
that can reach it). A search with more matches than fit names the pages it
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
code, branch, backend and URL; deploys in progress; and what to do next.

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
deploying, lastDeploy}], tileAPI, hold:{enabled, held, changed, paths,
sessions, since, building}}`. A code-only session's has `tileAPI: false`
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
