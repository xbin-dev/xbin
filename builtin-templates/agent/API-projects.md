# agent — API: Projects

The agent template's **Projects**, split out of its `API.md` so that each
file stays well under the size every embedded file, and every whole-file
read of one (`/code/file`, `tile_api_doc`), may have. `API.md` has the
rest and the conventions this part shares: paths are relative to
`/api/<this-component>`, every endpoint is admin-only at the platform
level, and a § this file doesn't have is `API.md`'s (§Who sees what,
§Coding agents, §Coding sandboxes, §Partitioned instances…).

## Projects

A **project** groups work around one coding sandbox: its git repos, a
policy, task conversations and a coordinator. Each **task** is its own
conversation with a git worktree per repo, a branch, a range of ports and
the repos' setup run for it; it pushes and opens pull requests with a
short-lived credential an **scm provider** hands out — a tile that offers
the `scm` service (the scm contract, docs/scm.md), such as the builtin
`scm-github` template — and the provider's CI and review events wake it.
A **coordinator** creates and steers tasks for a person; **team projects**
share a definition and a task board while each member's tasks run in
their own space. A conversation's **CI** — for a task, or for the branches
any coding session pushed — shows in the conversation beside its coding
agents, down to job steps and logs.

Each part below says what it covers, with its routes and shapes.

### Projects and tasks

**The model.** A project is a coding sandbox (its **workspace**), the git
repos it works on, a **policy**, and its **tasks** — each task its own
conversation, with a git worktree of every repo it works in, a branch of its
own, a range of ports and the repos' setup run for it. The project names the
**scm provider** its repos live at (`scm`: a tile bound to the agent's `scm`
slot, §scm providers and credentials) and the host (`github.com`).

| Kind | Where | What |
|---|---|---|
| `personal` | a person's own space (their partition), or an unpartitioned agent | the project and its tasks; in a person's space private — nobody else's, no members; unpartitioned, shared as a conversation is (members, team visibility) |
| `team` | a partitioned agent's shared space (its global instance) — the only kind it holds | a team's definition — repos, policy, members, an optional seed sandbox — and its board; it has **no tasks** (§Team projects) |
| `membership` | a member's own space | that member's half of a team project (`teamRef` its definition): their own sandbox, tasks and coordinator |

A project's id says its home as a conversation's does: in a person's
partition projects number from 2^40 (`model/homes.js` `homeOf(id)`).

**Its identity at the provider.** What a project reads, and the token its
tasks push with, are as `policy.as` says, else as the person in a person's
own space (`person`), else as the provider's bot (`bot`: the shared space,
an unpartitioned agent). Where the home's identity is the bot, **naming a
repo for it** — a project's repos, a repo added — takes one of the agent's
managers, or the **scm bot rule** a manager sets (who may name which repos,
§scm providers and credentials): 403 "naming ‹repo› for the bot takes a
manager, or the agent's scm bot rule" otherwise. Every later read through
the project — the issue picker, a batch of tasks from issues, a task's
issue — is held to **the project's own repos** (400 otherwise), at every
home.

**Who may do what** — a caller's level on the project, as on a
conversation (§Who sees what): the **owner** (`owner`; never a member row)
changes settings, repos and members, deletes, archives, and forces a
cleanup; a **participant** (a member, or anyone when `visibility` is `team`
and `teamRole` `participant`) creates tasks, messages and acts on them,
warms the workspace; a **viewer** reads. A project you may not see is a 404.
Someone removed from a project keeps the conversations of the tasks they
created (they own them) but no longer acts on its tasks: on a project's
conversation a person's level is held to their level on the project, so
below a participant of it — removed, made a viewer, or the project no
longer team-visible — they read a task they created and nothing more
(talking to it, answering, interrupting, deleting it and `POST
/runs/{id}/task/…` answer 403): talking to a task runs it in the project's
sandbox.
A **task's conversation** is a run with `origin` `project` and `originId`
the project's id: its owner is the person who created the task, its
visibility, team role and members are the project's — written onto every
task when they change — and the project's owner takes part in every task
(a participant member of each task someone else created), so the people of
a project are the people of its tasks. Such a conversation never appears in the conversation list (it is
listed under its project), never moves to another space, and is refused
(409, `refusal: "barred"`, "this conversation is a task of project ‹name›:
its sharing is the project's, and it stays in its project's space") by its
own sharing (`PATCH /runs/{id}` `visibility`/`teamRole`, `POST
/runs/{id}/members`, `DELETE /runs/{id}/members/{user}` — leaving
included: you leave the project — and `POST /runs/{id}/links`),
publishing, a copy into another space and hosting; a join link to it (one
made before it became a task) lets no one in (`POST /join` answers 404).
`GET /runs/{id}/export` stays. Its config carries `project: {id, role:
"task" | "coordinator", n}`.

**Routes.** A project is `{pid}` in a path (never `{id}`). Need: *Any* any
caller (the list filters), *Start* who may start runs, *V/P/O* viewer,
participant, owner of the project — or, on `/runs/{id}/…`, of the
conversation.

| Method and path | Need | Body | Answer |
|---|---|---|---|
| `GET /projects?state=&kind=&cursor=` | Any | — | `{items: [ProjectView], next}` — those you may see, latest activity first (`state` default: all but `deleting`) |
| `POST /projects` | Start | `{name, scm, repos: [{repo, slug?, setup?}], sandbox: {ref} \| {new: {provider, image?, size?, egress?}}, policy?, share?: {visibility, teamRole, members: [{user, role}]}, kind?: "team", starter?: {build?, wiki?}}` | **201** `{project, jobs, starter?: {build, wiki}}` |
| `GET /projects/{pid}` | V | — | `{project: ProjectView}` |
| `PATCH /projects/{pid}` | O | `{version, name?, policy?, visibility?, teamRole?, state?: "active" \| "archived"}` | `{project}`; **412** `{error, version}` when `version` isn't the current one |
| `DELETE /projects/{pid}?sandbox=keep\|delete` | O | — | **202** `{state: "deleting"}` |
| `GET /projects/{pid}/members` | V | — | `{owner, members: [{user, role}]}` |
| `POST /projects/{pid}/members` | O | `{user, role}` | `{owner, members}` |
| `DELETE /projects/{pid}/members/{user}` | V (yourself) / O | — | 204 |
| `POST /projects/{pid}/repos` | O | `{repo, slug?, setup?}` | **201** `{repo, jobs}` |
| `PATCH /projects/{pid}/repos/{slug}` | O | `{setup?, checkout?: "worktree" \| "clone"}` | `{repo}` |
| `DELETE /projects/{pid}/repos/{slug}?force=1` | O | — | **202**; 409 `busy` `{error, tasks}` while open tasks work in it |
| `GET /projects/{pid}/status` | V | — | `ProjectStatus` — its `sandbox.gone` says the manager has no such sandbox (§Recreating the sandbox) |
| `GET /projects/{pid}/overview?range=day\|week` | V | — | `Overview` — the page's status strip and its cards in one read (below) |
| `POST /projects/{pid}/warm` | P | — | **202** `{jobs}`: start the sandbox, fetch the repos, renew credentials — for a project whose sandbox could not be made, its sandbox job again (§Recreating the sandbox) |
| `POST /projects/{pid}/sandbox/recreate` | O | `{new?: {provider, image?, size?, egress?}, force?}` | **202** `{project, jobs, gone, new}`: a new workspace sandbox (§Recreating the sandbox), with the old one's settings or as `new` says — **400** for a `new` its manager doesn't offer — for a project whose sandbox could not be made, without `new` or with the same settings, its sandbox job again with the same `clientId` (a retry); **409** "the project's sandbox is being made" while its sandbox job is queued or at work; **409** `refusal: "exists"` when the old one is still there and `force` isn't said, **502** `refusal: "unavailable"` when its manager can't say; **409** `refusal: "busy"` while a project job is at work, a task's turn is at work in a sandbox still there or about to start there — a message for it not yet taken up while its workspace is ready (force or not: it would go on there, its unpushed work lost), or the project changed meanwhile (a second recreate at once); **409** for a team project's definition |
| `GET /projects/{pid}/issues?repo=&q=&state=&labels=&cursor=` | V | — | the provider's page of issues of one of the project's repos (bodies clipped to 2 KiB; untrusted text) |
| `GET /projects/{pid}/tasks?col=&phase=&q=&mine=1&cursor=&limit=` | V | — | `{items: [TaskView], next}` |
| `POST /projects/{pid}/tasks` | P | `TaskSpec` | **201** `{task: TaskView, run}` |
| `POST /projects/{pid}/tasks/batch` | P | `{issues: [{repo, number}] (≤ 20), size?, agent?, text?}` | **201** `{tasks, errors: [{issue, error}]}` |
| `GET /projects/{pid}/tasks/{n}` | V | — | `TaskView` (with `park`) |
| `POST /projects/{pid}/tasks/order` | P | `{n, before?}` | `{items: [n…]}` — waiting task `n` starts before waiting task `before` (none: last of them); the line as it is then, the next one first. **409** when either doesn't wait to start any more |
| `POST /projects/{pid}/tasks/{n}/cancel` | P | `{reason?}` | `TaskView` — stopped, its queued input dropped (in the queue, and what waits in its inbox untaken); its conversation, worktrees and branch stay |
| `POST /projects/{pid}/tasks/{n}/link-pr` | P | `{repo?, pr}` | `{task: TaskView, pr, pushes, why?, already?}` — links pull request `pr` of `repo` (one of the task's; default the project's only repo) to the task (§Big tasks, upgrades and pull requests, "Linking"): `pushes` false says the link only tracks it (`pr.tracked`), `why` why not. 409 when the task is over or the repo isn't the task's; 409 `refusal: "busy"` when another open or in-review task holds the pull request, its head is the repo's default branch or another such task's branch, or the task has another open pull request in that repo (named: close it, or let it merge, first); the provider's refusal passed through (404 no such pull request); 409 for a team project's definition or a project that isn't active |
| `GET /projects/{pid}/events?since=&limit=` | V | — | `{items: [ProjectEvent], next}` |
| `GET /runs/{id}/task` | V | — | `TaskView` with `park`; 404 when the conversation is no task |
| `GET /runs/{id}/task/changes?start=1` | V | — | what the task changed (§A task's change) |
| `GET /runs/{id}/task/changes/{slug}?path=&from=` | V | — | one file's patch (§A task's change) |
| `POST /runs/{id}/task/refresh` | P | — | **202**: fresh credentials, a fetch, its branch and pull requests read again |
| `POST /runs/{id}/task/retry` | P | — | **202**: its failed workspace jobs (and the project's) queued again |
| `POST /runs/{id}/task/close` | P | `{cleanup?, closePRs?}` | `TaskView`, phase `closed`; `closePRs` closes its open pull requests at the provider |
| `POST /runs/{id}/task/cleanup` | O | `{force?}` | **202**; 409 `dirty` `{error, repos: [{slug, dirty, unpushed}]}` without `force` |

`POST /projects` checks everything before it makes anything: the provider is
bound; each repo is `owner/name`, the bot rule allows it (where the home's
identity is the bot) and the provider can see it as the project (400 with
the provider's refusal otherwise — its other refusals, such as `signin`,
pass through with their status and payload); a `sandbox.ref` is one you may
use (in your own space, homed there) that offers commands and files; the
policy's task class is one you may use and has no internal reach. Then it
answers at once with the first job queued. In a person's own space `share`
is refused (409) and `kind: "team"` too; in the shared space a project is a
team definition (`kind: "team"`, 409 otherwise) and a person must say who
shares it (`share`, 409 otherwise); `kind: "team"` anywhere else is 409.
`POST /projects/{pid}/members` and a `visibility`/`teamRole` other than
private's are 409 in a person's own space. **A component's project** (one
another tile made) isn't shared: `share`, a team visibility and `POST
/projects/{pid}/members` answer 409 "a component's project isn't shared"
— its tasks work with the component's authority, which takes part in no
one else's conversation (a team definition, which has no tasks, may be).

**Starter work** (D223; `project_starter.go`). `starter: {build, wiki}`
asks for work the project starts with — the new-project wizard's Get
started step, both on there:

- **`build`** — once the project's workspace is ready (its sandbox laid
  out and every repo cloned: the last sandbox or repo job done), task #1,
  made as the project's creator (`createTask`, as `POST
  /projects/{pid}/tasks` makes one, its class and engine the policy's),
  titled "Clone, build and run the tests", its brief built in (per repo:
  find how it builds and tests, run them, change no code; answer with the
  commands, toolchain, timings, failures and workarounds). It delivers
  its answer (`deliver: answer`):
  it settles itself `done` once its turn ended with its answer and the
  wiki step is over (§Settling a task). When its first turn ends it gets a **dream
  round** (§Project wiki, "Dreaming"; `policy.dream`, the round's own
  rules — a turn that failed, was cancelled or waits for a person gets
  none), so what it verified goes into the wiki — with `wiki` or without
  it. A turn a person stopped (Stop: interrupted) isn't the builds' end:
  the starter waits for the next turn's. A turn that hit its limit
  (incomplete) counts, and its dream round and the coordinator's message
  say it stopped part-way.
- **`wiki`** — the creator's coordinator (made now if they have none) is
  sent one message, source `starter` (the platform's, never a person's;
  the chat shows it as a notice, "Project starter"), opening `[project
  starter — from the platform, not a person]`: build the project's
  initial wiki from task #1's answer and pages and research subagents in
  parallel, a page per topic and the `index`, then tell its person in two
  lines what it covers. With `build` it goes once task #1's dream round's
  pages are in (a built-in task's dream turn ended; a coding agent's
  ingest over) — at once when there is no round, after 30 minutes at most
  when one doesn't end; when task #1 ends otherwise (its workspace failed,
  it was cancelled or deleted) it goes then, telling the coordinator to
  say what failed; when task #1 couldn't be made, at once, saying why.
  Without `build`, as soon as the workspace is ready.

Each step happens once: the record (the setting `proj_starter:<pid>`)
is marked in the transaction that makes task #1 or queues the message,
and a `starter` job does the work — queued in the transaction that made it
due, so a restart loses nothing and repeats nothing. Each step is an event
(`note`): "starter: task #1 created", "starter: the coordinator builds the
initial wiki" (or why it couldn't). It never waits unsaid: a sandbox or
repo job it waits for that failed ("starter: waits for the project's
workspace (its repo job failed) — …") or a `starter` job that gave up
("starter: its work failed (…) — …") is a note, and **Warm** — its
sandbox job, and the repos it queues — or **Retry** on a task (the
project's failed jobs) goes on from there: the starter is queued again
whenever a sandbox or repo job of the project ends done and the record
still has something due. An archived project's `starter` job is queued
all the same and held (as its other jobs are) until it is active again. A
`starter` job kicked while it runs runs once more when it ends, even
when it ended with a wait (task #1's dream round may be over). Refused before anything is made: a
team project's definition (no tasks, no coordinator) and a project
without a sandbox — 409 `refusal: "starter"`; `wiki` from a component
(a coordinator is a person's own) — 409; `wiki` where the coordinator's
class (the built-in web class) has internal reach or is the managers' —
409 `class-internal` / 403; `build` where the policy's task class isn't
one the creator may use without a manager's rights (task #1 is made in
the background as them) — its refusal. No `starter`, or both false: the
project starts as before, and the answer has no `starter`.

**A shared project has its sandbox to itself.** Everyone who may talk in a
project's tasks runs commands in its sandbox, and so may read anything kept
there — another project's credentials included. So a project that is shared
(team-visible, with members, or with a task conversation someone other than
its owner made, which they read still) is the only project in its sandbox, and no
project joins a sandbox a shared one is in: `POST /projects` with such a
`sandbox.ref`, a `visibility`/`teamRole` change and `POST
/projects/{pid}/members` answer 409 `refusal: "sandbox-shared"` (a project
being deleted no longer counts).

**A new task** (`TaskSpec`):

```jsonc
{"text": "Fix the login page's redirect",   // the brief (≤ 64 KiB); its first prompt ends with it
 "title": "…",                              // default: the issue's title, else the brief's first line; one line, ≤ 80 characters, shortened at a word — its pull request's title
 "size": "small",                           // small | big (its own sandbox, §Big tasks…)
 "issue": {"repo": "acme/web", "number": 12}, // one of the project's repos; its text goes in, framed as untrusted
 "repos": ["web"],                          // repo slugs; default every repo (an issue's: its repo)
 "agent": {"provider": "claude-code", "mode": "…"}, // a coding agent answers it; default policy.engine
 "class": "coding",                         // default policy.taskClass
 "model": "…",                              // the built-in agent's model pick
 "deliver": "pr"}                           // pr | answer: its answer alone, no pull request (D272)
```

Its number `n` is the project's next; its branch `‹branchPrefix›/‹n›-‹slug›`
(the slug from the title: `[a-z0-9-]`, ≤ 32; `-2`, `-3`… when a branch of
that name is on the remote already); its conversation is made at once,
holding no message — its **start** waits in the project's queue (§The
workspace). Refused: 409 `class-internal` for a class with internal reach
(every task reads the provider's text — issues, reviews, CI logs — and never
runs with internal reach), 403 for a class you may not use, without the
`sandbox` toolset or not allowing the project's sandbox manager; 409
`barred` for a coding agent named where none may run (the shared space),
whose class doesn't allow it or whose sandbox image lacks it (policy's
choice instead falls back to the built-in agent); 429 `limit` for a
coordinator past `maxOpenTasks` open tasks it made, or
`maxTaskCreatesPerDay` in 24 hours; 409 for a team definition (no tasks)
or a project that isn't active.

**`policy`** — every key optional; `GET` shows every key with its default
filled in (and keeps keys a newer build stored); `PATCH` merges objects key
by key, and `null` takes a key back to its default.

| Key | Default | What |
|---|---|---|
| `instructions` | — | for every task, after each repo's own AGENTS.md / CLAUDE.md (≤ 32 KiB) |
| `checks` | `[]` | commands a task runs before it pushes (≤ 20) |
| `prConventions` | — | how its pull requests are written |
| `taskClass` | `coding` | the class tasks run in (never one with internal reach) |
| `engine` | `auto` | `builtin`, `harness` (`harness`'s coding agent), or `auto`: `harness` if set, else the coding agent the task's creator last started a conversation with, else the built-in agent |
| `harness` | — | the coding agent `engine` picks |
| `taskPermissions` | `ask` | what a permission request of a task's coding agent does: `ask` — it starts in the provider's own Auto (else full access) and a request parks the task as action required (`GET /needs` reason `action`); `allow` — allow without asking: full access, every request allowed at once with a note (§Coding agents, "A project task's coding agent") |
| `as` | — | `person` or `bot`: the identity at the provider (above) |
| `membersAsBot` | `false` | a team's members may work as the bot (§Team projects) |
| `maxTasks` | `3` | tasks at work at once (1–16, §The workspace) |
| `maxOpenTasks`, `maxTaskCreatesPerDay` | `20`, `50` | a coordinator's limits |
| `branchPrefix` | `xbin/‹uid›` | where task branches live (a ref path) |
| `autoPR` | `off` | `draft` or `ready`: open a pull request when a task comes to rest |
| `checkout` | `worktree` | a new repo's checkouts: a worktree of the base, or a `clone` borrowing its objects |
| `setupTimeoutSec`, `setupBlocking` | `600`, `true` | a repo's setup: its limit, and whether the task waits for it (a failed one never stops the task) |
| `ports` | `{base: 20000, span: 10, slots: 100}` | task `n` listens on `base + ((n−1) mod slots) × span`, `span` ports |
| `fetchEveryMin` | `10` | the repos' fetch while someone works in or looks at the project |
| `protection` | `warn` | a repo whose default branch has no protection: a warning, or `refuse` it |
| `workflows` | `false` | tokens may change `.github/workflows` |
| `ci` | `{autoFix: true, maxPerDay: 5, delaySec: 60, logBytes: 8192}` | what a failing check does (§scm events and polling) |
| `reviews` | `{forward: "trusted", allow: [], batchSec: 120}` | which review comments reach the task |
| `autoLabel` | — | an issue with this label wakes the coordinator |
| `bigTasks` | `{mode: "fork", keepFork: false}` | a big task's sandbox |
| `cleanup` | `{onMerge: true, onClose: true}` | when a task's workspace is cleaned up |
| `coordinator` | `{web: false, model: ""}` | the coordinator's web tools and model |
| `dream` | `true` | a task's dream round: it writes what it learned to the project wiki (§Project wiki) |

**`ProjectView`** — the row, your `level`, its `repos`, the board's `counts`
(per column, and `ready`: the `pr` column's tasks whose CI passed — they need
you too; `asks`: the `needs-you` column's tasks a person's question,
approval or sign-in holds up — or a refused cleanup, a block on you, a
task handed to you — and `failed`, those whose turn or workspace failed:
what really waits, never an answer that is yours to read; and, in `GET /projects` and `GET
/projects/{pid}` only, `coord`: 1 while your own coordinator of the project
waits for you — #56) and the slots in use:

```jsonc
{"id": 1099511627777, "uid": "k3x9qa", "name": "Web", "slug": "web", "kind": "personal",
 "owner": "alice", "visibility": "private", "teamRole": "viewer", "level": "owner",
 "scm": "apps/scm-github", "host": "github.com", "sandboxRef": "apps/coding-sandbox|sb-7f3a", "sandboxMade": true,
 "dir": "/work/web", "policy": {…}, "state": "active", "version": 3,
 "repos": [{"slug": "web", "repo": "acme/web", "url": "https://github.com/acme/web.git", "defaultBranch": "main",
            "mode": "bare", "checkout": "worktree", "setup": "npm ci", "state": "ready", "fetchedMs": …,
            "head": "9fceb02…", "protected": true}],
 "counts": {"queued": 1, "working": 2, "needs-you": 0, "pr": 1, "done": 7, "ready": 1, "asks": 0, "failed": 0, "coord": 0},
 "slots": {"used": 2, "max": 3}, "workspace": {"state": "ready"},
 "last": {"id": 41, "n": 3, "title": "Fix login", "kind": "ci.failed", "body": {"text": "…"}, "created": …}, // the newest event of its feed
             // (a ProjectEvent and its task's title), for a list of projects; absent while nothing happened
 "createdBy": "alice", "createdMs": …, "updatedMs": …}
```

`workspace` is the project's own workspace (its sandbox and the repos'
clones), derived on every read from its sandbox and repo jobs — never
stored; absent for a team's definition. `state` is `pending` (nothing under
way), `queued` (its job waits), `creating` (one runs; `step` says `sandbox`
or `repos`), `ready` or `failed` (the last of its jobs failed and none
runs); `since` is the start of the wait in ms (not there once ready);
`waiting` is the title of the starter task that is made once it is ready
(not there when none is asked for, or it is made). It changes with the
`job`, `repo` and `project` stream events. The page shows it as a line
("creating the project workspace… 3m 10s", "workspace ready") and, while
`waiting` is set, a placeholder card in Queued — display only.

`state` is `active`, `archived` (its credentials scrubbed, nothing starts,
nothing is fetched; everything kept — its workspace jobs wait, untouched,
until it is active again, but for a task's cleanup, which runs and ends
that task's waiting setup and bind (a setup's command stopped), and a task whose turn waited for its workspace
rests, its input back at the head of the queue, a message with files left
in its inbox until then) or `deleting` (only reads answer). A
repo's `state`: `pending`, `cloning`, `ready`, `failed` (`error` says why);
`protected` is null while unknown. Deleting a project scrubs its
credentials, cleans its tasks' workspaces up (unless its sandbox goes too),
deletes its tasks' and coordinators' conversations, deletes its sandbox
when the project made it and `sandbox=delete` asked, then its rows.

**`TaskView`** — a task as every route shows it:

```jsonc
{"project": 1099511627777, "n": 3, "run": 1099511627790, "title": "Fix login", "size": "small",
 "branch": "xbin/k3x9qa/3-fix-login", "issue": {"repo": "acme/web", "number": 12, "title": "…", "url": "…"},
 "repos": ["web"], "ws": "ready", "phase": "pr",
 "column": "pr", "state": "ci", "waitingFor": "ci",
 "runStatus": "idle", "engine": "harness", "harness": "claude-code",
 "sandboxRef": "apps/coding-sandbox|sb-7f3a", "fork": false, "dir": "/work/web/tasks/3-fix-login",
 "ports": {"base": 20020, "span": 10},
 "checkouts": [{"repo": "web", "path": "/work/web/tasks/3-fix-login/web", "mode": "worktree", "state": "ready",
                "setupExit": 0, "remoteSha": "…"}],
 "prs": [{"repo": "acme/web", "number": 42, "url": "…", "state": "open", "draft": false, "headSha": "…", "checks": "pending",
          "head": "…", "tracked": false}],  // head: the PR's branch when it isn't the task's own (owner/name:branch for a fork's); tracked: linked, not the task's to push to
 "ci": {…},                 // its CI at a glance, when watched (§CI in the conversation)
 "turnBy": "coordinator",   // who asked for its latest turn: human | coordinator | event
 "step": "running web's setup", "error": "", "last": "…its latest answer, clipped…",
 "now": "Run the tests", // what its conversation is at while it works (as a conversation's row says it), else absent
 "deliver": "pr",           // pr | answer (D272; a task from before: pr)
 "settle": {"state": "coord", "note": "…", "by": "platform", "sinceMs": …}, // §Settling a task
 "blocked": {"on": "task", "task": 5, "why": "…", "by": "coordinator", "sinceMs": …}, // or {on: "pr", pr: url} | {on: "person"}
 "change": {"files": 6, "add": 143, "del": 38}, // what it changed, as last read (§A task's change); absent: unknown, or nothing
 "place": 2,                // its place among the tasks that wait to start, 1 the next (in GET /projects/{pid}/tasks only)
 "createdBy": "alice", "createdMs": …, "updatedMs": …}
```

**Its states.** `ws`, the workspace: `pending` → `queued` (waiting for the
project's sandbox or a repo) → `preparing` → (`signin` →) `ready`, or
`failed`; later `cleaning` → `cleaned`, or `blocked` (cleanup refused).
`phase`: `open` → `pr` (a pull request is open) → `merged` | `closed` |
`done`; `deleted` once its conversation is. The board's **`column`** and
the task's **`state`** follow from those and its conversation's status:

| `column` | `state` (`waitingFor`) | When |
|---|---|---|
| `queued` | `queued` (`slot` while its start waits in the queue) | its workspace is pending or queued |
| `working` | `preparing`, `working`, `to-settle` (`coordinator`), `blocked-on` (`task` \| `pr`) | its workspace is being prepared; its workspace is ready and its first turn hasn't ended (the start is on its way: not Needs you); its conversation runs, waits on its subagents or its own work, or the platform's part after its turn (refs, pull request, dream round); its turn ended and its coordinator settles it; it is blocked on another task or a pull request |
| `needs-you` | `needs-you` (`you`), `signin` (`signin`), `agent-signin` (`signin`), `failed` (`you`), `blocked` (`you`), `blocked-on` (`you`) | it asks a person something (an approval, a question), its workspace waits for a sign-in to the scm provider (`signin`) or its coding agent for one in the task's sandbox (`agent-signin`: its run parked on pending kind `login`), its workspace failed or its cleanup was refused, its turn failed, it is blocked on you — or it was handed to you (`settle.state` `you`, its note what it needs) or its turn answered your own message, or nobody else settles it (`person`) |
| `pr` | `ci` (`ci`), `ci-failed` (`you`), `ci-passed` (`review`: its CI passed — in Needs you as a `review`, and in the project's `counts.ready`), `awaiting-review` (`review`: no CI to wait for) | a pull request is open and its turn is over |
| `done` | `merged`, `closed`, `done`, `cancelled`, `deleted` | — |

A client meets states it doesn't know as they come (a newer agent's):
the backend's `column` places the task, and the state shows as its word
with what it waits for (`waitingFor`). `agent-signin` is the web's and
native card's "sign in to ‹the coding agent›"; the task's conversation
shows the coding agent's sign-in card (`signin.js`: the guided sign-in,
`POST /runs/{id}/harness/authenticate`).

**Settling a task** (D272; `project_settle.go`). A task delivers a pull
request or, `deliver: answer`, its answer alone. When its turn ends,
what follows is what it did where that decides — a question waits, a pull
request is open, CI, a queued message — once the platform's part after it
is over (`settle.state` `wait`, not shown: its refs check, its pull request,
its dream round and that round's pages). Otherwise (a task that expects a pull request and pushed nothing) its creator's coordinator
settles it: `to-settle` under Working, its update (`task.settle`, waking it)
saying the decision is its own — `task_settle` done (phase `done`,
`settle.note` its line of what it delivered), back to work, blocked, or to
you (`settle.state` `you`). A coordinator whose turn saw the update and
ended without deciding, or that didn't decide in 30 minutes, hands it to
you, said so. An answer task (`deliver: answer`) settles itself `done` (`settle.by`
`platform`, `settle.note` its line) once its turn ended with a non-empty
answer and nothing is pending, whoever created it; its coordinator is told
by the `task.settle` update, and you can open it again with `POST
/runs/{id}/task/settle`. Any other rest nothing decides goes to its
coordinator as above, or with none to its person at once (`person`).
Blocked on a task or a pull request a task of the project follows, it is
looked at again when that one settles, merges or closes (`task.settle`
"to settle again"); a cycle goes to you. Handed to you or blocked on you,
it asks you as a question does: a row of `GET /needs` and `GET
/projects/{pid}/needs` (reason `handed` | `blocked`, `text` what it needs,
`by` whose words — `coordinator`, or `platform` when the coordinator
didn't decide — `since`), and a push (kind `handed` | `blocked`, as a
question's: after its grace, once per hand or block, collapsed per
conversation, titled `‹project› — ‹task›`, the coordinator's words quoted
in its body as theirs, never its title). One that is yours unasked (no
coordinator settles it: `person`; your own turn's answer) is neither.
Done, it ends as a closed task does: its workspace is cleaned up as
`policy.cleanup.onClose` says — the same cleanup, refused while work isn't
pushed — 30 minutes later, and Back to work meanwhile keeps it.
`POST /runs/{id}/task/settle` `{state: "done" | "open", note?}` (P) is your
own: done from a rest (409 while it works, waits for an answer, or has a
pull request open), open a done one again — its next turn is yours (a
cleanup still queued is dropped; one that was refused leaves the
workspace `ready`); your message to a done task opens it too. Once its
workspace is cleaned up (or while it is), open is 409 — refusal `cleaned`
with `followUp` `{title, text, deliver, size, repos}`, a new task's form
with what it delivered and its answer attached — its title `Follow-up:
‹title›`, no task number, since it becomes a pull request's (`busy` while the cleanup
runs) — and a message to it is a conversation about it, as a merged
task's: it stays done. 200 `{task}`. A task from before resting with its
answer and no pull request is offered to its coordinator once, at the
first takeover.

**`park`** (in `GET /runs/{id}/task`, `GET /projects/{pid}/tasks/{n}` and
the run view's `projectTask`): the workspace's park of its conversation —
`{project, n, ws, step?, detail?, signin?}` — while it holds the turn
(§The workspace). `signin` (`{url, userCode, expiresAt}`, the provider's
device flow) is there **only for the person who must sign in**, in their
own answers: never in another viewer's, never in a stream event.

**The run's answers.** `GET /runs/{id}` and `GET /runs/{id}/view` of a
project's conversation carry **`project`** `{id, name, n, role}` (`role`:
`task` or `coordinator`; a subagent's too) and, on a task, **`projectTask`**:
its `TaskView` with `park`. (`task` stays the pinned task.)

**A task's change** (`GET /runs/{id}/task/changes`): what its branch has
over the default one, read now by git in its checkouts — what is
committed, what isn't yet, and files git doesn't know:

```jsonc
{"count": 6, "add": 143, "del": 38, // over every repo
 "repos": [{"slug": "web", "repo": "acme/web", "base": "main", "branch": "xbin/k3x9qa/9-cart", "more": false,
            "files": [{"path": "src/cart/total.ts", "status": "modified", "add": 7, "del": 3}, // added | modified | deleted | renamed (from)
                      {"path": "assets/voucher.png", "status": "added", "add": 0, "del": 0, "binary": true}]}]}
```

At most 500 files a repo are listed (`more` says there are others; the
counts are of all of them but untracked ones past 100). **409**
`refusal: "asleep"` while the sandbox isn't running: a look doesn't wake
it, `start=1` does, for a participant; **409** `refusal: "cleaned"` once
the task's workspace is gone. A task with nothing checked out yet has no
`repos`. The counts are kept on the task (`TaskView.change`) then and after
each turn's refs check — `updatedMs` stays, a `project` event (`change:
"task"`) says they moved. `GET /runs/{id}/task/changes/{slug}?path=` is one
file's patch: `{path, patch, truncated, binary}` — a unified diff,
redacted, cut at the end of a hunk past 96 KiB; for a renamed file send
`from` too. Reads only: nothing is written in the checkout, and none of the
repository's own programs run (diff drivers, textconv).

**Status** (`GET /projects/{pid}/status`):

```jsonc
{"sandbox": {"ref": "…", "name": "web", "state": "running", "workdir": "/work", "shared": false,
             "provider": "apps/coding-sandbox", "image": "base", "size": "small", "egress": "internet"},
 // provider, image, size, egress: its settings (§Recreating the sandbox) — absent when not known
 "repos": [{"slug": "web", "state": "ready", "fetchedMs": …, "head": "…", "protected": false, "error": ""}],
 "creds": [{"sandbox": "…", "host": "github.com", "identity": "person", "login": "alice", "state": "live", "expiresMs": …}],
 "jobs": [ProjectJob…],                 // live ones and the last 20 finished
 "slots": {"used": 2, "max": 3},
 "warnings": [{"kind": "unprotected", "repo": "acme/web", "text": "…"}],
 "workspace": {"failed": true, "text": "couldn't create the project's workspace. Retry to try again", "detail": "<the manager's own words>"}}
 // workspace: only while the project has no sandbox and its sandbox job failed; Retry = POST …/sandbox/recreate
 // without new (or POST …/warm): the sandbox job again, the same settings and clientId (§Recreating the sandbox)
```

Credentials show their metadata only — never a token. A `slots` warning
says when `maxTasks` is more than the model calls built-in tasks may make
at once (a built-in task takes a subagent's place at the model-call gate:
never the last one a person's top-level conversation may take). An
`agent-signin` warning, to the project's person in their partition, says
a coding agent works in the project's sandbox on that sandbox's own
login while they have no usable saved sign-in for it — save one so big
tasks start signed in (§Big tasks, "Signing in").

**The overview** (`GET /projects/{pid}/overview?range=day|week`, D214) —
what moves the project, in one read for its page's status strip and its
board's cards. `range` picks the token chart: `day` (the default) is 24
hourly buckets, the last one the current hour; `week` is 7 buckets of 24
hours ending with it; any other value is 400. A field the agent can't
tell is absent (or `null`), never guessed.

```jsonc
{"at": 1793445000000, "range": "day",
 "coordinator": {
   "run": {"id": 900, "status": "running", "turnStartedMs": …} | null,
   "state": "working" | "waiting" | "idle" | "failed" | "none",
   "goal": {"text": "…", "now": "…", "by": "coordinator" | "you", "atMs": …} | null,
   "wakesOn": [{"kind": "ci", "n": 1, "label": "CI on #1"}, {"kind": "review", "n": 2, "pr": 42, "label": "review on #42"},
               {"kind": "issues", "label": "new issues"}, {"kind": "you", "label": "your message"}],
   "lastEvent": {"kind": "ci.failed", "n": 1, "label": "CI failed on #1", "atMs": …} | null,
   "turnsToday": 6, "tasksMade7d": 11, "model": "…", "tokensToday": 312000},
 "workers": {"total": 7, "working": 2, "needsYou": 3, "idle": 1, "queued": 1, "done": 0,
             "slots": {"used": 2, "max": 3},
             "byEngine": [{"engine": "claude", "title": "Claude Code", "count": 4}, {"engine": "agent", "title": "agent", "count": 3}]},
 "subagents": {"running": 4, "waiting": 1, "finished24h": 17, "failed24h": 2,
               "by": [{"n": 2, "count": 2}, {"n": 1, "count": 1}, {"coordinator": true, "count": 1}]},
 "tokens": {"buckets": [{"t": …, "workers": 0, "coordinator": 0, "subagents": 0}, …],
            "total": {"workers": 0, "coordinator": 0, "subagents": 0},
            "cost": {"amount": 6.4, "currency": "USD"} | null},
 "scm": {"provider": {"name": "scm-github", "title": "GitHub", "kind": "github"} | null,
         "stats": true,
         "repos": [{"repo": "acme/web", "url": "…", "defaultBranch": "main", "checks": {"state": "success", "url": "…"} | null,
                    "openPulls": 3, "openIssues": 14, "merged7d": 5, "err"?: "…"}],
         "pulls": {"open": 3, "failing": 1, "review": 1}},
 "sandbox": {"ref": "…", "name": "sb-web", "state": "running", "vcpus": 2, "memMiB": 4096, "diskGiB": 20,
             "diskBytes"?: 3328599654, "commands": 2, "usage"?: {…}, "err"?: "…"} | null,
 "tasks": {"2": {"engine": "agent", "title": "agent", "state": "working", "turnStartedMs": …, "subagents": 2, "tokens": 120000}, …}}
```

- **Classes of runs.** The *coordinator* is the caller's own coordinator
  run. *Workers* are each task's conversation and the coding agents it
  drives. *Subagents* are every other conversation under a task's or the
  coordinator's (`subagent_spawn`). Counts are over the project's tasks,
  which every viewer sees, as `GET /projects/{pid}/tasks` lists them. A
  coordinator is a person's own: for a component, someone viewing as
  another person or a team project's definition the coordinator is
  `state: "none"`, `run: null`, with no `wakesOn` and no coordinator class
  in the tokens. A person without one yet is `none` too, with what would
  wake it.
- **`workers`** counts the tasks by their board column: `working`;
  `needsYou` (the `needs-you` column); `idle` (the `pr` column: CI or a
  review is next); `queued`; `done`. `byEngine` says who works on each
  task: the coding agent it is (or, for a built-in task, the latest one it
  drives), by its catalog id and name, else `agent`. A card (`tasks`, by
  number) has its engine, its state (`working`, `waiting` — needs you —,
  `failed`, `idle`, `queued`, `done`), when its turn began while it works,
  its running subagents and its tokens over its life (it and every
  conversation under it).
- **`subagents`**: `running` (a turn runs, or it waits on its own
  subagents or a timer), `waiting` (for a person), and those that ended in
  the last 24 hours, `finished24h` or `failed24h` (an error or a stop);
  `by` is the running ones per task, and the coordinator's.
- **`tokens`** are prompt plus completion tokens as the model provider
  reported them, from `usage_hourly` (one row per conversation per hour,
  kept 8 days); spend from before it existed isn't there. A bucket's `t`
  is its start (unix ms), oldest first. Coding agents report a running
  cost, not tokens: `cost` is the sum, over the range, of the increases of
  their reported cost in USD (`null`: none). `tokensToday` and
  `turnsToday` are the coordinator's over the last 24 hours (a turn: an
  answer it finished); `tasksMade7d` the tasks it made in 7 days; `model`
  the model of its latest answer (else its configured one), without the
  provider's prefix.
- **`goal`**: the one the coordinator set with `project_goal` (§The
  coordinator), else its person's latest message to it (`by: "you"`).
  **`wakesOn`**: the caller's own tasks with CI pending (`ci`) or a pull
  request awaiting review (`review`, its number in `pr`) — at most 10 —,
  `issues` for the project's owner when `policy.autoLabel` is set (new
  issues reach the owner's coordinator), and always `you`. **`lastEvent`**
  is the latest project event for the caller's coordinator (`coordUser`),
  in a few words.
- **`scm`**: the provider's hello (`name`, `title`, `kind`), and per repo
  the provider's `GET /scm/repo/stats` (cap `stats`, docs/scm.md), read as
  the project and kept 5 minutes: `checks` is the default branch's,
  `merged7d` the pull requests merged in 7 days. A provider without the cap
  — or one that answers 501 — gives `stats: false` and rows with the url
  and default branch the project knows and the default branch's `checks`
  (`GET /scm/checks` on it). A refusal is the row's `err` (kept a minute);
  a provider that doesn't answer gives `provider: null` and the rows with
  `err`. `pulls` are the project's own tasks' pull requests, from the
  board: open, with failing CI, awaiting review.
- **`sandbox`** is the manager's view of the project's sandbox, read as
  the project's owner (as the status reads it): its size, `diskBytes` and
  `usage` (CPU and memory, with the last hour's `series`; docs/protocol.md
  §Tile sandboxes) as the manager sends them — absent when it sends none —
  and `commands`, how many commands the agent runs in it now. A manager
  that can't be read gives `state: "unknown"` and `err`.
- Reading it counts as the page being open, as the status does: the
  project's repos are fetched meanwhile. A page reads it again on the
  project's `project` events (coalesced) and every minute while it shows.

**Events.** A project's feed (`GET /projects/{pid}/events`, kept 30 days):
`{id, project, n, kind, body: {text, …}, wake, coordUser, delivered,
msgId, created}` — `n` 0 is about the project. Kinds: `task.created`,
`task.state` (a turn ended: answered, failed, waiting for a person),
`task.human` (a person wrote to the task), `task.cancel`, `task.settle`
(§Settling a task), `workspace`,
`pr.opened`, `pr.ready`, `ci.failed`, `ci.stuck`, `review`, `comment`,
`merged`, `closed`, `push`, `issue`, `note`. `wake` asks the coordinator of
`coordUser` (the task's creator; the owner for the project's own) to take a
turn for it. Text from the provider inside a body is untrusted and
redacted.

**The `project` stream event** — `{"type": "project", "data": {"id",
"change": "project" | "task" | "repo" | "job" | "event" | "board" |
"coordinator" | "deleted", "n"?}}` — reaches the list streams (`GET
/stream` with no run) of those who may see the project, and, for `task`,
the task's own conversation's stream. It says what to read again; it is
never replayed and is coalesced per project, change and task (250 ms).
`coordinator` (D214): a coordinator of the project set its goal, began or
ended a turn, or its status moved — the overview's coordinator cell to
read again (it names no person: each reads their own).

**Rolling back to a build without Projects** leaves nothing to clean up by
hand. The older build never reads the project tables. It keeps a task's and
a coordinator's conversation out of its conversation list (reachable by
link, search and Needs) and in its space; it may drop a run's `project`
field when it rewrites the run's config (a model pick, a sandbox bind),
which this build derives again — from the task's row, or the coordinator's
`session_key` `proj:‹pid›:coord:‹user›` — the first time it reads the run
(so a coordinator still wakes and a task is still held at its workspace).
A task the older build finds parked at its workspace (`sleeping` or
`waiting_input` with `pendingState.kind` `project`) runs at the next wake in
whatever workspace there is, without fresh credentials (a push fails;
nothing leaks); Needs shows such a park as waiting, with its words.
Starts and messages waiting in the project's queue wait until this build
is back; credential files in sandboxes expire on their own (an hour for
the bot's, hours for a person's). A build from before the overview (D214)
answers its route 404 and ignores `usage_hourly` and `coord_goals`: no
hours are written meanwhile (the chart has a gap; the older rows go once
they are 8 days old), and a coordinator's goal stays as it was.

### The workspace

**Layout.** `W` is the sandbox's `workdir` and `H` its `home`, as its
manager says (never assumed); a project lives in `P = W/‹project slug›`.

| Path | What |
|---|---|
| `P/.repos/‹repo slug›.git` | a repo's bare **base**: cloned once, fetched; every task's checkout shares its objects and refs |
| `P/tasks/‹n›-‹task slug›/‹repo slug›` | a task's checkout of one repo, on its branch |
| `P/tasks/‹n›-‹task slug›/.task-env` | `BRANCH=`, `TASK_PORT_BASE=`, `TASK_PORT_SPAN=`, `PORT=`, `GH_CONFIG_DIR=` — `. .task-env` in a terminal |
| `P/.xbin/setup-‹repo slug›.sh` | a repo's setup script (written 0755) |
| `P/.xbin/env` | `GH_CONFIG_DIR=…` for people's terminals |
| `H/.config/xbin-scm/‹project uid›/` | credentials (§scm providers and credentials): never under `W`, never in a checkout |

A task works in its checkout — or, working in several repos, its task
directory — so each repo's AGENTS.md / CLAUDE.md is at its root. The base's
remote fetches the default branch and the project's branch prefix
(`+refs/heads/‹branchPrefix›/*`), `push.default current` and
`push.autoSetupRemote` make a plain `git push` push the task's branch, and
`core.logAllRefUpdates` keeps the reflog of what was pushed. A repo with
`checkout: clone` gets a clone of its own instead (its objects borrowed
from the base, which then never runs `gc` on its own).

**Jobs.** A **worker** in the process that drives conversations prepares
workspaces; the project's `jobs` (`ProjectJob`: `{id, project, task, repo,
kind, state, step, attempts, nextMs, out, error, by, created, updated}`)
are what it does. Each job looks before it acts, so running one again does
no harm.

| Kind | Does |
|---|---|
| `sandbox` | finds the sandbox (`{ref}`: labelled `xbin.agent/project: ‹uid›`, for display — a label proves nothing) or creates it (`{new}`: private — a team's seed the team's — with the label, `xbin.agent/project-made: ‹uid›.‹generation›` and the space it belongs to, `clientId` `agent:proj:‹pid›:sbx` — `…:sbx:r‹generation›` once recreated — the same on every try; the create may take 25 min, a manager that makes a VM before it answers). Before it creates it takes up one an earlier try made — its answer lost to a timeout; for a project never recreated, also one labelled with its uid alone, as earlier builds made one per try — a running one first, then the newest; the others are deleted, the job staying (`deleting N duplicate sandbox(es)…`) until they are, and a project's deletion deletes any left. A sandbox still `creating` is waited for; one in `error` fails the job (recreate it). Then it starts it, lays out `P` and queues the repos |
| `repo` | clones a base in the background (30 min): the default branch from the provider, else the remote's `HEAD`; with `policy.protection` `refuse`, an unprotected default branch fails it |
| `fetch` | fetches a base (2 min): every `fetchEveryMin` while a task works or someone has the project's status open — never waking a stopped space for it — and before a task is prepared when its last is older than 2 min |
| `prepare` | a task's checkouts, in one command: an existing local branch, else the remote's (tracking it), else a new one from the default branch; then `.task-env`, its setup jobs and `bind` |
| `setup` | a repo's setup script, in the background, in the checkout, with the task's environment and `REPO`, `REPO_DIR`; its output's last 8 KiB kept, redacted |
| `bind` | binds the task's conversation to its checkout (as the project's owner, whose sandbox it is and who takes part in every task — a participant's task works there without being the sandbox's member — under every binding rule: §Coding sandboxes), a coding agent's sandbox and directory too: the workspace is `ready` |
| `refs` | after each of a task's turns: whether its branch moved on the remote (what the task pushed itself) and which pull requests are open for it — recorded in the task, and told to the parts that follow a task's branch (events, CI) |
| `cleanup` | a task's worktrees and branch (a clone: its directory), then its task directory; a project's deletion |
| `scrub` | the project's credentials out of its sandboxes (a task's own fork: out of that one), as **Scrubbing** says: once the project is archived, a repo removed, a team membership left, or a task's pull requests are all over; asked again while one runs, it runs once more |

A failed step is tried again after 10 s, doubling to 10 min, up to five
tries; then the job fails — the task's workspace with it (`ws` `failed`, a
`workspace` event) — and `retry` queues it again. One git step at a time
runs in a sandbox; git's own lock refusals are waited out (never removed).
A job one process was running when it handed over is taken up again by the
next, which finds the same command in the sandbox by its `clientId`. A job
of a kind this build doesn't know fails "not in this build".

**Recreating the sandbox.** A project's sandbox that is gone — its manager
lost it, or it was deleted outside the agent; the status says `sandbox.gone`
and its jobs fail "no such sandbox" — never comes back by itself: the
sandbox job only opens the one the project names. Its owner recreates it
(`POST /projects/{pid}/sandbox/recreate`; Settings → Recreate sandbox): a
new sandbox with the settings of the one it replaces — the old sandbox's
own while its manager still has it, else the ones the project kept (below)
— or as `new` says: a manager bound to the agent, and an image, a size and
an egress that manager offers (checked against its hello when it answers:
**400** naming the field, `new.size: … has no size "xl" — it has small,
large`; omitted ones are its defaults, internet egress where it offers
it). A kept setting the manager no longer offers falls back to its
default. The answer's `new` is what the new sandbox is asked for; the
project's note says it too. The project forgets what lived in the old
one — `P`, its repos' bases (an adopted repo becomes a base of the
project's own), its fork base, its tasks' checkouts — and the jobs that
waited to act there fail "superseded"; the sandbox job makes the new one
(its create's `clientId` carries a generation, so a manager that dedupes
creates makes a new sandbox), clones the repos, and every open task is
prepared again: its branch comes back from the remote, and what was never
pushed is lost with the old sandbox. Tasks that are over are marked
cleaned; a big task's own sandbox is its own and is left be. Credentials
the project wrote to the old sandbox are emptied (where it is still there)
and revoked first. A sandbox still there is replaced only with `force`: it
is left as it is, never deleted. A running job of the project (other than
a fork's) answers **409** `refusal: "busy"`: ask again once it ends.

A project whose sandbox could not be made — it has none, its sandbox job
failed (the status's `workspace.failed`), the settings it asked for still
waiting — is **retried**, not recreated: without `new`, or with the same
settings, the route queues its sandbox job again (as `POST …/warm` does)
with the same generation, so the same `clientId` — a create whose answer
was lost is taken up, never made twice. Other settings make a new
generation, as above (and what the failed generation may have made — a
create whose answer was lost — is deleted, never left at the manager).
Only while that job is queued or at work is the answer **409** "the
project's sandbox is being made".

**The sandbox's settings** — its manager, image, size and egress — are
kept by the project: its sandbox job records them as the manager says them
each time it opens the sandbox (a size changed at the manager too), and the
settings a sandbox still to be made waits with are the ones asked for. The
status's `sandbox` says them (`provider`, `image`, `size`, `egress`: the
manager's word while it has the sandbox, else the kept ones); Settings
shows them and its Recreate form starts from them. A project from before
this was kept knows its manager only (from its ref) until its sandbox job
next runs — Warm, or a recreate. A project deleted forgets them.

**The workspace gate.** A task's turn waits until its workspace is ready.
Its conversation is parked — `sleeping` while it is being prepared (or its
credential renewed), `waiting_input` when a person must act (a sign-in, a
failed workspace, a refused cleanup; Needs reason `project`) — with
`pendingState` `{kind: "project", project: {project, n, ws, step, detail}}`
and its messages left in its inbox; once the workspace is ready the turn
goes on with them. A task waiting for a person this way keeps no process
up and wakes no stopped space for itself: the person's act does. A cancel always passes, and a turn
already under way is never stopped by the gate (an interrupt reaches it).
An interrupt of a turn parked here (Stop) starts nothing — no turn ran: it
is taken with a note, and the messages the turn was parked with still wait
for the workspace (a person's own came back to them with the interrupt);
with none left the run rests. A cancel of a turn parked here
(`POST /runs/{id}/cancel`, or one that reaches it from its parent) drops
the messages it was parked with, as the task's own cancel does: the run
stays `canceled` and doesn't start when the workspace is ready — a message
sent afterwards starts it as usual. A coordinator is never gated.

**At most `maxTasks` at work.** A task holds one of its project's slots
while its conversation runs, waits on its subagents or its own work, is
parked at the gate, or waits for a person, and from the moment its start
or a message is delivered to it until it takes it up (an idle coding agent
holds none). A task's **start**, and every message the coordinator or a provider's
event sends a task, wait in the project's **queue** and are delivered
oldest first while a slot is free (a message to a task already at work goes
at once: it reads it at its next step); one sent for a person to answer
first waits while its task waits for a person — the coordinator never
answers in a person's place. A person's own message to a task (`POST
/runs/{id}/message`) goes straight to it — but a coding agent is told
nothing before its task's start: until the start has reached it, a message
(one sent with `interrupt` too) waits behind it and, holding the task a
slot, brings the start from the queue. Nothing starts while the agent is
halted or the project isn't active; the queues move again once the halt
is lifted. The coordinator's messages reach the
task framed `[message from the project coordinator]`.

**What a task is told.** A built-in task's system prompt has a `# Project`
section after its sandbox's — the project, the task, its branch ("stay on
it: commit to it and push it", that the platform opens its pull request
from it — when its turn ends with `policy.autoPR`, when a person asks
without; an answer task: that its final message is its result and no pull
request is opened — and "never run `gh pr create`, never switch to or create another
branch, never push the default branch, never merge"), that task numbers
are the project's own — never in a commit message, pull request or
comment, `#N` there only a real issue or pull request of that repo — and,
for a task that delivers a pull request, that its commit messages become
the pull request's description (D283), its checkouts and
where it starts (a repo whose branch is a linked pull request's head says
so on its line), "each repo's AGENTS.md / CLAUDE.md governs — read it first", the
project's instructions, checks and pull request conventions, its ports,
and a failed setup's outcome — built from the project's state alone, so it
is the same from one turn to the next. A coding agent's first prompt starts
with the same words and ends with the task's text: the brief is put in
front as the agent is given its start, past the workspace gate — however
the workspace became ready (a bind, a sign-in that gave a prepared one
back) and however the start came (at the task's creation, from the queue
once a slot was free, after a restart) — while the start waiting in the
inbox holds the task's text alone. Text from outside — an
issue's (the title of a task started from one, which may be the issue's,
included: the task's line then names it by number only), a setup's
output — loses its invisible characters, then is
redacted, clipped (8 KiB) and framed
`[untrusted — from ‹where›: …]` … `[end of untrusted text]`; the frame's
own markers inside the text lose their bracket, so it can't close early.

**Environment.** Every command of a task — its bash jobs, its coding
agent, its setup — gets `TASK_DIR`, `BRANCH`, `TASK_PORT_BASE`,
`TASK_PORT_SPAN`, `PORT` (the first of its ports) and `GH_CONFIG_DIR`
(§scm providers and credentials).

**Cleanup** — on close with `cleanup`, by the policy on a merge or a close
(a task settled done ends as a close, 30 minutes on: §Settling a task),
when its conversation is deleted, and by `POST /runs/{id}/task/cleanup` —
first makes sure nothing would be lost: each checkout has no uncommitted
change and no commit its upstream (else the default branch on the remote)
lacks. A merged pull request of the task (its own, adopted or linked)
counts as holding a checkout's commits only when the checkout's `HEAD` is
its head commit or in that commit's history — a head not in the checkout
is fetched first (`pull/‹n›/head`, quietly); one that still can't be shown
leaves the commits unpushed. Otherwise it is refused —
409 `dirty` from the route, `ws` `blocked` from the worker — unless
`force`, which only the conversation's owner sends. The conversation stays.

### scm providers and credentials

The `scm` slot (bind any tile that provides service `scm`), signing in to a
provider, which identity a project uses (a person's own sign-in, or the
provider's bot), when a credential may be written into a sandbox, where it
goes (files outside every repo, a git credential helper, `GH_CONFIG_DIR`),
how it is refreshed, when it is scrubbed, and how tokens are kept out of
every transcript, log and event.

**The slot.** The manifest's `scm` interface slot (`http`, service `scm`,
multi): `bx bind <this component> scm+=apps/scm-github`, or the binding
panel. A provider implements the scm contract, protocol 1
([/docs/scm.md](/docs/scm.md)) — the builtin `scm-github` template, or
another host's; the binding is the grant. A project names one bound
provider (its `scm`, the provider's tile path; `apps/x#inst` for an
instance). The agent says `hello` to each (cached 60 s, 10 s after a
failure) and lists, with the reason, one that speaks another protocol or
doesn't offer `credentials`. Unbound, there are no credentials to push
with.

**Who the provider sees.** The agent sends no identity of its own: xbind
says who is calling. From a person's partition the provider sees that
person (a partitioned provider answers from its own partition for them —
their sign-in, their tokens); from the shared instance or an
unpartitioned agent it sees the agent, which may use only the provider's
**bot**. A project's identity (`policy.as`) defaults to `person` in a
person's partition and `bot` elsewhere; a membership works as the bot only
when its `policy.as` says `bot` and the team's `membersAsBot` allows it.
The agent never asks as a person outside a person's partition.

**The scm bot rule.** Where a home's identity is the bot (the shared
instance, an unpartitioned agent), the binding gives the agent the bot's
whole view of the host, and the agent decides which of its people may use
it. Naming a repo for the bot — creating a project, adding a repo, making
a conversation a project, watching CI — takes one of the agent's managers
(every component holding a grant to the agent is one), or a person the
rule names with a repo pattern that matches (`owner/name` globs, matched
without case: `acme/*`). Reads and tokens afterwards follow from the
project, whose sharing decides who acts in it. A person's partition never
reads the rule: there the person's own sign-in decides.

| Method and path | Who | Answer |
|---|---|---|
| `GET /projects/scm` | anyone | `{providers: [{scm, title, kind, hosts, caps, identities, you, app, events, notes, error?, refusal?}]}` — every bound provider's hello as this home sees it (`you` says what this caller may be there) |
| `GET /projects/scm/repos?scm=&q=&cursor=` | anyone | `{items: [{host, owner, name, cloneUrl, defaultBranch, private, permission, archived, url}], next}` — through the provider as this home; at a bot home only what the caller may name. `scm` may be left out when one provider is bound |
| `GET /projects/scm/bot` | a manager | `{users: [ids], repos: [globs]}` (empty by default) |
| `PUT /projects/scm/bot` | a manager | the same body; up to 200 of each; 409 in a person's partition |
| `GET /projects/scm/signin?scm=` | the person | `{state: "none"\|"pending"\|"done", identity?, signin?}` — reads, starts nothing |
| `POST /projects/scm/signin` `{scm}` | the person | starts (or continues) a sign-in: `{state: "pending", signin: {url, userCode, expiresAt, pollId, intervalMs}}`, or `{state: "done", identity}` |
| `GET /projects/scm/signin/{pollId}?scm=` | the person | `{state: "pending"\|"done"\|"denied"\|"expired"\|"error", identity?, error?, retryAfterMs}` |
| `DELETE /projects/scm/signin?scm=` | the person | **204** — Forget: every credential of the person's projects from that provider is emptied and revoked first, then the provider revokes the grant and forgets the sign-in |

The sign-in routes are a person's own, in their own partition (409 "sign in
to ‹provider› from your own space" elsewhere; 403 for view-as and for
components). A provider's refusal comes back with its status and its
`refusal` (`signin`, `not-installed`, `identity`, `setup`, `limit`, …) and
payload, as [/docs/scm.md](/docs/scm.md) §Errors lists them — but a
`signin`'s device code goes only to the person who must sign in (the
partition's own, not viewed as): anyone else gets the refusal without it.
A 5xx that names none (a provider down behind xbind's gateway) is
`unavailable`.

**When a credential may go into a sandbox.** Checked before every write and
every refresh, against the sandbox as its manager reports it now — never a
label, which anyone who may edit the sandbox could set:

- **A person's token** only for their own personal project or membership,
  private with no members, in a sandbox that is private, theirs, homed in
  their partition, that no non-secure (hosted) conversation ever used —
  nor, for a task's fork, the sandbox it was forked from — and that wasn't
  cloned from a team's seed sandbox (which every member can write to).
- **The bot's token** only in a sandbox homed in this partition (a
  person's) or at this agent's own identity (no partition, not seen
  through a share), with no shares, never used by a hosted conversation,
  where everyone who can use it — its owner, its members, the team when it
  is team-visible — takes part in the project (participant or owner; a
  team-visible sandbox needs a team-visible project whose team role is
  participant).
- **Never** in a team project's seed sandbox.
- **The other way round:** a non-secure (hosted) conversation doesn't
  work in a sandbox that holds a project's credential (its sandbox tools
  refuse it, saying why — create another sandbox for it): its members
  could have the agent read the files or push with them. The credential
  stays where it is; once it is scrubbed (the sandbox stopped through the
  agent, say), the conversation may work there, and from then on no
  credential goes into that sandbox.

A refusal marks the credential `blocked` with why, empties and revokes
anything written there before, and fails the task: "credentials can't go
into ‹sandbox›: ‹why›". It is tried again the next time the task's
workspace is retried.

**Where it goes.** Two files under the sandbox's home — never under its
workdir, never in a repo or a worktree — in directories only its user can
read (0700), the files 0600, written beside and then renamed into place:

| Path (under `$HOME/.config/xbin-scm/<project uid>/`) | Content |
|---|---|
| `<host>.cred` | `username=x-access-token` and `password=<token>` lines (git's credential format) |
| `gh/hosts.yml` | `<host>:` with `oauth_token`, `user` and `git_protocol: https`, for `gh` |

Each of the project's base repos (worktrees share it) and each clone-mode
checkout gets, in its own git config: an empty
`credential.https://<host>.helper` (so a helper from the sandbox's global
or system config doesn't answer for the project), then a helper that
prints the `.cred` file, `useHttpPath false`, and `user.name` and
`user.email` from the token's author. Every exec of a task — its setup, its
jobs, its bash, its coding agent — gets `GH_CONFIG_DIR` pointing at the
project's own `gh` directory, and `<project dir>/.xbin/env` says the same
for people's terminals (`. .xbin/env`): a person's own `~/.gitconfig` and
`gh` login are left alone. The home must be a plain absolute path
(letters, digits, `.`, `_`, `-`, `/`), or no credential goes there.

**Refresh.** A credential is short-lived (an installation token an hour, a
person's some hours) and is minted again before every git step of the
workspace when it has less than 10 minutes left; a task whose credential is
missing or due waits (`preparing`) while a `creds` job writes a fresh one.
A repo added to the project, or `workflows` turned on, gets a credential
that covers it at the next write, whatever the old one's time left.
While a task of the project is at work, each token is also re-minted at the
provider's `refreshAfter` (or at 75 % of its life, if sooner) and both files
rewritten; an idle project's token is left to lapse.

**Signing in.** When the provider answers that the person isn't signed in,
it has started a sign-in: the task waits (`signin`), its card shows the
device code — to that person only, never in a stream event or anyone else's
view — and the `creds` job asks the provider at its interval, for at most
15 minutes, then writes the credential and lets the task go on.

**Scrubbing.** Both files are emptied (zero bytes, still 0600), the token
is revoked at the provider (best effort — the provider forgets it either
way) and the credential's state becomes `scrubbed` with why, when: the
sandbox is shared through the agent (before the share goes out — a
credential that can't be emptied refuses the share), stopped or archived
through the agent, or deleted (revoked only); the project is archived or
deleted, a repo is removed, or the sandbox leaves the project; a task's
fork is deleted; the person forgets their sign-in; or the gate refuses the
sandbox. When the files can't be emptied (the manager refused the write),
the token is revoked anyway but the credential stays `live`, due at once:
every later scrub tries again, a share stays refused until one succeeds,
and the next turn has it replaced (or blocked) first. A share, stop or
archive through the agent and a credential's write take turns: one being
minted while the sandbox is shared is checked again once minted and, the
sandbox now shared, revoked and never written. A write that fails partway
(a file, the rename) is scrubbed at once — both files emptied, what was
written beside them removed, the token revoked — unless an older live
credential there covers the files (a refresh: the older token keeps
working, and the next scrub takes both out); one that can't be emptied
stays `live`, as above.

**Kept out of what is kept.** The agent holds a token in memory only;
`GET /projects/{pid}/status` shows its metadata (`creds: [{sandbox, host,
identity, login, state: "live"|"scrubbed"|"blocked", expiresMs, why}]`),
never the value. Every message the agent stores — every tool result, the
coding agents' output, their log — has GitHub's token shapes (`ghp_`,
`gho_`, `ghu_`, `ghs_`, `ghr_` and `github_pat_` tokens, up to the next
space, quote or `@`) and every value handed out masked, same length, with
`[redacted]`; a replaced token stays masked until it expires. After a
restart the shapes still apply; a value of no known shape is masked again
once it is minted again.

**Rolling back.** A build without Projects leaves `project_creds` alone
and keeps `scm_bot_rule` as an unknown setting; credential files already in
sandboxes stay until their tokens expire (at most a few hours), as the
older build neither refreshes nor empties them.

### Big tasks, upgrades and pull requests

A big task's own sandbox, forked from a snapshot of the project's taken
while it is quiet (or made fresh); "Make this a project…" turning a
conversation with a sandbox and its git repos into a project, the
conversation its first task; opening a pull request, by hand or when a
task comes to rest.

| Method and path | Need | Body | Answer |
|---|---|---|---|
| `POST /runs/{id}/task/pr` | P (and a participant of the project) | `{draft?, title?, body?}` | **202** `{job}`; the pull requests arrive in `TaskView.prs`. 409 when the project isn't active, the task is over or its workspace isn't `ready`. Only `POST` is mounted: a `GET` answers 405 (how a client learns the route is there) |
| `POST /projects/{pid}/fork-base` | O | `{now?: true}` | **202** `{job}`: a fork base taken when the sandbox is next quiet (a person's ask waits up to 30 min for that, from the ask — one the agent queued itself and hasn't started becomes the person's), or with `now` at once — it may stop the sandbox: ask first. 409 `refusal: "unsupported"` when its manager takes no snapshots or clones; a team project's definition: its seed's (409 before it has one); 409 `refusal: "busy"` while the agent's own snapshot job, or one not taken `now`, is at work (ask again once it ends) |
| `GET /runs/{id}/project/detect` | O | — | `{sandbox, cwd, candidates: [{path, remote, host, repo, scm, defaultBranch, branch, dirty, ssh, hasCredentials}]}` |
| `POST /runs/{id}/project` | O | `{name, scm, repos: [{path, repo?}], branch?: "keep" \| "new", switchHttps?: [path], policy?}` | **201** `{project: ProjectView, task: TaskView}` — the conversation is task 1 |

**Big tasks.** A task created with `size: "big"` works in **a sandbox of
its own**, made by its `prepare` job before its checkouts:

- **From the fork base.** A project whose policy says `bigTasks.mode`
  `fork` (the default) keeps a **fork base**: a snapshot of its sandbox
  (`forkSnap`, `forkSnapMs` on the project), taken by the `snapshot` job
  after its repos are first ready and again when it is a day old and a
  task changed since — only while the sandbox is **quiet**: no task of any
  project at work there, no command a conversation runs there, no coding
  agent busy in it, no conversation at work bound to it, no workspace job
  running in it and no command its manager runs there (a person's
  terminal), because a snapshot may stop the sandbox. Every project's
  credential in the sandbox is emptied (and revoked) before the snapshot
  is taken, and none is written there, nor does a git step start there,
  until the manager has answered — so no snapshot holds a live token; the
  workspace gate writes a fresh one when a task next needs it. Even one
  asked for `now` waits for a git step running in the sandbox, or due to
  start there (a person's ask waits, the agent's own gives up). Each
  snapshot job asks for one snapshot (`clientId`
  `agent:proj:‹pid›:snap:‹job›:‹queued at›`, named `fork base of ‹project
  slug›`), so a retry asks the same. One the agent asks for itself is not
  asked again within the hour after the last one ended, taken or not. The
  newer fork base replaces the older (which is deleted). Needs the
  manager's `snapshots` and `clone`.
- The task's sandbox is a **clone** of the fork base (`clientId`
  `agent:proj:‹pid›:fork:‹n›`, named `‹project slug›-‹n›`), labelled with
  the project (`xbin.agent/project`), the task (`xbin.agent/task`) and the
  space it belongs to, with the project sandbox's visibility and members.
  In it, before anything else runs: every credential the snapshot carried
  is removed (`H/.config/xbin-scm`, and each coding agent's own login —
  Claude Code's `.credentials.json`, Codex's `auth.json`, Gemini CLI's
  `oauth_creds.json`, OpenCode's `auth.json`: a copy of a login shares its
  refresh token, and whichever copy refreshes first signs the other out),
  the other tasks' checkouts are removed
  and git forgets them (`worktree prune`, then `repair`); then it gets a
  **credential of its own** (the credential gate judges the fork — and the
  sandbox it came from: one a non-secure conversation used refuses it) and
  every base is **fetched**, so the task starts from the remote's default
  branch as it is now. Its checkouts, setup and binding then follow as for
  any task, in the fork; `TaskView` says `fork: true` and the fork's
  `sandboxRef`.
- **While it is made.** The create waits up to 2 minutes for the
  manager's answer; a sandbox its manager is still making (a VM made cold
  takes many minutes) — `creating` or `starting`, in that answer or in a
  later one for the same `clientId` after the first was lost — is looked
  at again every 10 s, never started meanwhile and with no attempt spent:
  the workspace stays `preparing`, its step `its own sandbox is being
  created`. One the manager answers `error` fails the workspace at once
  with the manager's words; that sandbox is deleted and the next Retry
  asks for another (`clientId` `…:again‹n›`). One `stopped` is started,
  one `archived` thawed.
- **Signing in.** Its credential waiting for the person's sign-in to the
  provider is the workspace's `signin`, as a small task's is. Its coding
  agent starts signed out there (the login copied with the snapshot was
  removed: a login bound to one `$HOME` is never copied). The way in is a
  **saved sign-in** (§Coding agents, "Saved sign-ins"): a long-lived one
  that doesn't rotate — Claude Code's `claude setup-token`
  (`CLAUDE_CODE_OAUTH_TOKEN`), an API key for the others — kept in the
  person's partition's vault and handed to the coding agent in its
  environment wherever the gate lets one in (their own partition, their
  own task, a private sandbox of theirs), so every big task starts signed
  in once one is saved as the default. Without one, the task parks on
  its sign-in (`agent-signin`), and its card's **first offer** is to sign
  in once for every big task: the guided sign-in with `remember: true`
  and, with the code, `default: true` (or, for a coding agent with no
  mint, a key pasted to `POST /prefs/harness-signins` with `default:
  true`) — then the run is retried; "Sign in for this task only" (the
  plain sign-in, into the fork's home) comes second, saying the next big
  task asks again. Before the first turn the task says what will happen
  (an event, and a note in its conversation): the one-click path; or,
  where no saved sign-in may go in, why — a team project's fork shares
  its members ("this task's sandbox is shared with the project's members
  …"), an agent without a person's partition has no saved sign-ins (each
  big task asks; with partitions on, one saved sign-in serves every big
  task). The project's status (`GET /projects/{pid}/status`) warns its
  person (`kind: "agent-signin"`) while a coding agent works in the
  project's sandbox on that sandbox's own login and they have no usable
  saved sign-in for it: "save a sign-in so big tasks start signed in".
- **Fresh.** Without a fork base, with `bigTasks.mode` `fresh`, or where
  the manager can't clone, the task's sandbox is a new one of the project
  sandbox's image, size and egress, laid out as the project's, with every
  repo cloned into it. A fork base the manager no longer has falls back to
  this too (and is forgotten).
- A fork works at the project's paths: its manager must give a clone the
  same working directory (managers do); one that doesn't fails the task's
  workspace with words saying so.
- **Cleanup** of a big task (§The workspace) is followed by its `fork`
  job: the fork's credential is scrubbed, then the fork deleted — unless
  `bigTasks.keepFork`, which keeps the sandbox but scrubs its credential
  all the same (no task works there any more). A fork its task never
  worked in — `prepare` made it, then failed — goes the same way once the
  task is cleaned up or ends (closed, done, merged, its conversation
  deleted). A fork outlives neither its project: the forks of a deleted
  project are deleted soon after (unless they were to be kept).

**Pull requests.** A task's branch is **per repo**: the head of a pull
request linked to it there that it pushes to (`TaskView.prs[].head`), else
its own `branch`. The `pr` job, for each of the task's checkouts **on the
task's branch** there with commits the repo's default branch (as last
fetched) lacks, pushes that branch — `git push origin refs/heads/‹branch›`, never
anything else, and **never the default branch**: a task whose branch is
its repo's default branch is refused (the job fails, saying so) — then,
for each such repo with no open pull request in `prs`, opens one through
the provider (`POST /scm/pulls` `{repo, head: ‹branch›, base: ‹default›,
title, body, draft, clientId: "agent:proj:‹pid›:pr:‹n›:‹repo slug›"}`,
as the project's identity), so asking again opens nothing twice. The
title is the one given, else the task's without the ordinal label it may
start with (`#3 `, `3. `, `Task 3: `, `[#3] `, a Markdown heading's `## `)
— a title that is nothing but one: the newest commit's subject, else the
branch. The body is the one given (redacted), else what the branch's
commits say (redacted): the only commit's message, or the subjects of
several (the newest 20), oldest first — then `Closes #‹n›` for its issue
in that repo (`For ‹owner/name›#‹n›` for one in another). Neither names
the task (D283): its number means nothing to the repo's readers, and `#3`
there links to that repo's issue or pull request 3 — `task #‹n›` in them
is unlinked to `task ‹n›`. Nothing of the conversation goes out, nor the
task's brief (words for an agent); the commits are on the pushed branch
already. `draft` defaults to `policy.autoPR` being `draft`. The pull requests are
recorded in the task's `prs` (`phase` `pr`, a `pr.opened` event each, a
`note` for each push), and the parts that follow a task's branch (scm
events, CI) are told. A checkout on another branch is never pushed; it is
**adopted** instead (below). Asking again while the job runs runs it once more after. A
pull request's create that fails as a connection would (or the provider
answers `limit`, `unavailable` or `upstream`) after the push is tried
again: the job records what it did and runs again, with backoff. At its
last try it ends with a `note` instead (the task's workspace untouched,
never failed), and the ask stays for the next ask or turn.

**Adopting a pull request the coding agent opened.** The `pr` job, the
refs job (after each turn) and `task_refresh` find a checkout on a branch
that isn't the task's there (git's `HEAD`, a detached one left alone by
the refs job) and look that branch up at the provider (`GET /scm/pulls
?head=‹branch›&state=all`). Only an **open** pull request is adopted, and
only when it is the one open from that branch, from the repo itself
(`head.repo`, not a fork), opened by the project's own login (its
credential's), its head commit the checkout's `HEAD` or in its history
but not already on the default branch (`origin/‹default›` holding it: none
of the task's work is in it), while no other open or in-review task holds
it or has that branch and the task has no other open pull request in that
repo — all of it checked again as it is recorded. It is recorded in `prs`
with `head` the branch, the task goes to `phase` `pr`, a `pr.opened`
event says "linked PR #‹n›: the coding agent opened it from ‹branch›",
and the parts that follow the task's branches are told. Adopting never
ends a task: a merged or closed pull request from the branch is only
named. While that pull request is open its branch is the task's in that
repo: the `pr` job pushes it, the refs job reads it, scm events for it and
for the task's own branch both route to the task. Otherwise a waking
`note` names the branch and the reason and says the coordinator
(`task_link_pr`) or a person (`POST /projects/{pid}/tasks/{n}/link-pr`)
can link the task's pull request — once per branch and reason; a detached
`HEAD` or a provider that couldn't be read is a quiet one.

**Linking.** `task_link_pr` and `POST /projects/{pid}/tasks/{n}/link-pr`
link a pull request of one of the task's repos to an open or in-review
task, read at once at the provider: refused when another open or
in-review task holds it, when its head (a branch of that repo) is the
repo's default branch or another such task's branch, and when the task
has another open pull request in that repo — **a task holds at most one
open pull request per repo** (its reads are per repo): close it, or let it
merge, first. The refs job doesn't record a second one it reads from the
task's branch either (or one another task holds): a waking `note` says
so, once. The task pushes to its head only when it comes from that
repo (not a fork) and the project's own login opened it; otherwise the
link is **tracked** (`tracked: true`): its state, checks, reviews and
merge are followed and shown, but its CI failures and review comments
don't go to the task (a `ci.failed` or `comment` event says so). It is
recorded as an adopted one is. A merged or closed pull request may be
linked (one the task finished before this build, say): it ends the task as
its event would — and its cleanup trusts it only for the commits its head
holds (§The workspace, "Cleanup"). Nothing is merged, approved, pushed or
commented.

**Auto-PR.** With `policy.autoPR` `draft` or `ready`, a task whose turn
ended well (it rests `idle` or `done` — not cancelled, not failed), whose
workspace is ready and that has a repo with no open pull request gets the
`pr` job on its own, for those repos only (one whose pull request is open
is the task's to push to). A person's ask waiting already wins.

**"Make this a project…"** — for the owner of a conversation (a chat or an
API conversation, not a subagent's, an automation's or a non-secure one)
that has a sandbox bound (or whose coding agent works in one), in a
person's own space or an unpartitioned agent; at a partitioned agent's
shared space it answers 409 (it holds team definitions, which have no
tasks).

- `GET /runs/{id}/project/detect` runs one command in the sandbox: the
  git clone at the conversation's working directory, else every clone up
  to three levels below it (at most 20); for each its `remote` (origin,
  **without its userinfo, query or fragment** — never answered, stored or
  logged; `hasCredentials` says one was there), `host`, `repo`
  (`owner/name`), `scm` (the bound provider whose `hosts` hold the host;
  `""` none), `defaultBranch` (as the clone knows it), `branch` (`""`
  detached), `dirty` (changed files) and `ssh`.
- `POST /runs/{id}/project` checks each `{path, repo}` again in the
  sandbox (the path is a clone's top directory; its origin is `repo` —
  `repo` may be left out — at one of the provider's `hosts`) and at the
  provider (it sees the repo; at a bot home the scm bot rule: 403), and
  the classes: the conversation's class, or `policy.taskClass`, with
  internal reach is 409 `class-internal`, as is a conversation that has
  held internal data (a task reads text from the provider and pushes to
  it); one the caller may not use is 403. Then it makes the project in the
  conversation's space — the conversation's sandbox its workspace (labelled
  by the `sandbox` job), its clones its repos (`mode` `adopted`, `basePath`
  the clone: never removed; later tasks take worktrees of it) — and the
  conversation **task 1**: `origin` `project`, `config.project`, its
  checkouts the clones themselves (`mode` `main`), its workspace `ready`.
  `branch` `new` (the default here) starts the task's branch
  (`‹branchPrefix›/1-‹slug›`) in each clone, the work in it carried over;
  `keep` keeps the branch the clones are on — refused (409) when it is a
  repo's default branch, when they are on different ones or not on one.
  `switchHttps` paths get their origin set to the provider's https clone
  URL (what a remote's own credential is replaced with: the project's
  credential helper serves https); an ssh origin is otherwise left alone.
  Each clone gets `push.autoSetupRemote` and `core.logAllRefUpdates`. Then
  a credential is written for the task. The project's directory
  (`‹workdir›/‹slug›`) is a new one: its slug, from the name, skips every
  name already in the working directory and any path that is a clone,
  holds one or lies inside one (a project named after its clone gets
  `‹name›-2`). Refused, too: a shared conversation (its sharing would
  become the project's — unshare it, upgrade, share the project; 409), one
  at work (409 `busy`), one being made a project already (409 `busy`), one
  that is a project's already, and a clone that holds the sandbox's
  working directory (409: every project directory would be inside it). A
  refusal leaves no project behind; a failure after the clones were
  changed takes the new branch back (the clone back where it was, the
  branch deleted) — the origin switched to https stays.
- Cleanup never removes a `main` checkout: cleaning task 1 up keeps the
  clones and the work in them.

**Rolling back.** A build without Projects leaves an upgraded
conversation out of its conversation list, as it does every task — the one
visible regression: it is reachable by its link and by search, and is task
1 of its project again once this build is back. Forks and fork bases stay
at their manager until this build is back (a fork base is replaced, a
cleaned task's fork deleted, as above); the settings `proj_fork:‹pid›:‹n›`
and `proj_pr:‹pid›:‹n›` are unknown settings to it. A build without
linked pull requests ignores `prs[].head` and `prs[].tracked` (and drops
them when it writes the list again): the task's own branch is the only one
it pushes and follows, a `pr` job of it leaves a checkout on the adopted
branch alone, and a tracked pull request's CI failures and reviews go to
the task as its own would.

### The coordinator

A **coordinator** is a person's conversation that creates and steers a
project's tasks: one per person per project, made the first time they ask
for it (a membership's in the member's own space; a team project's
definition has none). It is a conversation of the project (origin
`project`, `session_key` `proj:‹pid›:coord:‹user›`, `project` `{id, role:
"coordinator"}`), owned by the person and private — out of the
conversation list like a task, and deleted with its project.

```
POST /projects/{pid}/coordinator   {text?}   → {run}   (participant; a person, not viewing as someone)
GET  /projects/{pid}/coordinator             → {run}   (viewer; run null while you have none)
GET  /projects/{pid}/needs                   → {items} (viewer)
```

`GET` (D209) only reads: the caller's coordinator of the project, or
`run: null` — it never makes one, so a page can show it before its person
asks for it; a component, or a team project's definition, has none (null).
A backend from before it answers the `GET` with 405 (the path has its
`POST` only). `POST` answers the caller's coordinator, made on first use; `text` is
queued to it as their message (as `POST /runs/{id}/message` would). 404
for someone viewing as another person (as on every project route); 403 for
a viewer, for a component that takes part (a coordinator is a person's),
and for someone who isn't one of the agent's managers while the `web`
class is kept for managers (its `who`, checked as `POST /ask` checks a
class); 409 for a team project's definition or a project that isn't
active. Events written before it was made are not delivered to it as a
backlog: it starts from the project as it stands.

**Its class.** The built-in `web` class — the web lane: it steers tasks
that reach outside, so it never holds internal reach (409
`class-internal` when the web class has been given internal reach, and
its tools refuse while its class has it). `web_search` and `web_fetch` are
denied unless `policy.coordinator.web` is on; `schedule`, `unschedule` and
`skill_manage` always are. Its model is `policy.coordinator.model`, else
the agent's default. It is never held at a workspace gate and takes the
model-call gate as any conversation does. Its system prompt has a
`# Project` section — the project, its repos, its limits and the rules
below (among them: a task's title becomes its pull request's title, a
plain summary of the change, and task numbers stay out of titles and of
what tasks write in the repos: D283) — built from the project's settings
alone, so it stays the same from turn to turn.

**Its tools** — offered to the coordinator itself (never its subagents),
each call checking again that it is one, that its project is active and
that its person still takes part:

| Tool | Parameters | What it does |
|---|---|---|
| `task_create` | `tasks: [{title?, brief, repos?, size?, deliver?}]` (1–10) or `issues: [n]` (1–10) with `repo`; `note?` (added to every brief) | creates tasks as its person (each starts when a slot is free and its workspace is ready); a title is its pull request's title too |
| `task_list` | `state?` (a task state, or `open`), `q?`, `scope?` (`mine`, or `team`: a team project's board, read-only), `cursor?`, `limit?` (≤ 50) | the project's tasks, newest activity first: number, title (a task started from an issue: the issue's number, and the title labelled untrusted), state, branch, pull requests. A state says what waits: "waiting for a person to answer: «‹its question›» (asked 2d ago)" (or to approve, or to sign in), what it is blocked on, why it is to settle; "reconnecting to its coding agent" after a restart |
| `task_status` | `tasks?` (≤ 10; default every open task), `detail?` | what each is doing now: its phase, whom it waits for, its recent tool calls and latest text, its pull requests and checks |
| `task_message` | `task`, `text` | a message to a task, through the project's queue. While the task waits for a person the message is held, and the answer quotes what it waits for and its age, and says that only a person may answer it — it is on their Needs you list and the project's page — and that the message goes once they have; the coordinator can neither answer nor decline it |
| `task_result` | `task`, `offset?`, `limit?` | a task's latest full answer, paged |
| `task_cancel` | `tasks` (≤ 10), `reason?` | stops tasks and what they started; conversations, worktrees and branches stay |
| `task_settle` | `task`, `state` (`done` \| `work` \| `blocked` \| `you`), `note`, `text?`, `on?` | settles a resting task (§Settling a task): done with `note` its line; `work` sends `text` back (as `task_message`); blocked `on` `#N`, a pull request (URL or owner/name#N) or `person`, `note` why (a cycle goes to the person); `you` hands it to its person, `note` what it needs. Refused while it works, waits for a person or has a pull request open |
| `task_retry` | `task` | a task whose workspace failed: its failed workspace jobs (and the project's it waits for) queued again, as the task's Retry (`POST /runs/{id}/task/retry`); one whose last turn ended in an error: that too, and the turn runs again (as Resume, `POST /runs/{id}/resume`). Refused for a task in any other state — waiting for a person, working, in review or over — and while a manager has paused the agent (an errored turn) |
| `scm_pr` | `task`, or `repo` and `number` | a pull request: state, mergeability, reviews and comments, its checks in one aggregate with each failing job's failing step and the end of its log (≤ 2 KiB each, 8 KiB in all) |
| `scm_issues` | `repo`, `numbers?` (≤ 10), `state?`, `labels?`, `q?` | issues in full with their comments, or a list |
| `project_goal` | `text` (≤ 500 characters), `now?` (≤ 300) | sets its goal — what it works towards — and what it does this turn (D214) |
| `task_link_pr` | `task`, `repo?` (one of the task's; default the project's only repo), `pr` | links a pull request to the task (§Big tasks, upgrades and pull requests, "Linking") — one its coding agent opened from another branch, say; says whether the task pushes to it or only tracks it, then the task's pull requests as `task_refresh` reads them |
| `task_refresh` | `task?` (default: every open or in-review task with pull requests, at most 10) | reads each open pull request of the task now and applies it as a poll's read would (a merge or close no event brought ends the task as the event would; a moved head, draft or ready), re-tracks reads that had stopped, asks for a fresh read of their checks, and adopts a pull request its coding agent opened from another branch when its checkouts can be reached (skipped, and said, when they can't); answers each task's state and each pull request's state, checks and head |
| `research` | `question`, `repo?`, `task?`, `label?`, `wait?` (default true) | starts a research subagent that reads the project's code and answers (below, D222) |
| `wiki_search`, `wiki_read`, `wiki_list`, `wiki_history`, `wiki_write`, `wiki_edit`, `wiki_archive` | §Project wiki | the project wiki, read and written (D222) |

**Research** (D222). The coordinator runs in the web class, with no sandbox:
`research` is how it reads code. It starts a subagent — through the
subagent machinery: a link, waited for like `subagent_spawn` (`wait`
false: its answer arrives later as a message), its status and full answer
through `subagent_status` and `subagent_result` — in the coordinator's own
class and lane, whose config is built by the agent, never from the call:
`codeRead` `{project, ref, cwd, roots, repo?, task?, heads, checkout?,
bases?}` binds it to the project's sandbox (or a task's own). Its working
directory is its **own research checkout** — a detached worktree of the
repo's base at origin's default branch as last fetched, at
`‹project dir›/.xbin/research/r-‹id›/‹slug›`, made for it alone (every
repo's under `r-‹id›` when the project has several and none is named; an
adopted repo's own clone as it stands) and removed when it answers;
research directories older than 30 minutes are swept when research
starts — or, with `task`, that task's worktree (its branch and changes).
Its tools are exactly: `read`, `ls`, `glob`, `grep` (each path resolved in
the sandbox, symlinks followed, and refused outside the project's
directory and an adopted repo's clone; a `glob` pattern, and `grep`'s
`glob`, refused when absolute, at `~` or with a `..` segment; what they
return is redacted), `git` (below), the wiki's seven tools, `note` and
`finish` — `runTool` refuses every other tool, whatever the model calls
(`bash`, `write`, `edit`, the web, coding agents, subagents; the
coordinator's own). Its sandbox is used as the project's owner, as the
project's jobs use it, checked on every call: its root is still the
project's coordinator, the sandbox still the project's or one of its
tasks'.

`git {args, path?}` runs argv only, never a shell, and every argument is
parsed by the agent against an allowlist per subcommand — `log`, `show`,
`diff`, `blame`, `grep`, `ls-files` (no `status`):
- an option is one of that subcommand's read-only options by its exact
  name (no abbreviation; one flag per argument, no `-in` clusters) — e.g.
  `log`: `--oneline`, `--stat`, `-p`, `-n`, `-<N>`, `--since=`,
  `--author=`, `--grep=`, `-S`, `-G`, `-L`, `--format=`, `--follow`…;
  `grep`: `-n`, `-i`, `-w`, `-l`, `-e`, `-E`, `-F`, `-A`, `-B`,
  `--context=`, `--cached`…; never `-c`, `-C`, `-O`, `-f`, `--output`,
  `--no-index`, `--ext-diff`, `--textconv`, `--exec`, `--contents`,
  `--show-signature`, `--open-files-in-pager`;
- a short option's value is attached (`-n5`, `-e-x`) or the next
  argument, which may not start with `-`; a long option's value is always
  attached (`--date=iso`) — so git and the parser never disagree about
  where an option or a path starts;
- every other argument — revisions and paths, before and after `--` — is
  refused when absolute, at `~`, pathspec magic (`:(…)`, `:/`), or when
  `‹path›/‹it›` leaves the roots;
- `diff` compares commits (`A B`, `A..B`) or the index (`--cached`,
  `--staged`, `--merge-base`); `blame` names its revision and one file
  (`["blame", "-L", "10,20", "HEAD", "--", "file"]`) — the working tree is
  read with `read` and `grep`, not through git's filters.

It runs as `git --no-pager --no-optional-locks -c core.fsmonitor=false -c
core.hooksPath=/dev/null -c core.attributesFile=/dev/null -c
log.showSignature=false -c core.pager=cat ‹subcommand›`, with
`--no-ext-diff --no-textconv` where the subcommand takes them, and
`GIT_PAGER=cat GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
GIT_ATTR_NOSYSTEM=1`. The repository's own `.git/config` is still read:
a filter or diff driver planted there by someone who can write the
sandbox is the residual risk D222 records. At most 4 research subagents
of a project run at once (the 5th call is refused, saying so); each has 10
minutes — its foreground wait, and after that its tools stop answering so
it answers with what it found. Research subagents don't count against the
coordinator's lifetime `maxSpawn` (they can't spawn). Project code isn't
internal data: the coordinator's lane is unchanged (D222).

**Its goal.** `project_goal` keeps one goal per coordinator, redacted and
clipped, shown at the top of the project's page (the overview's
`coordinator.goal`, `by: "coordinator"`); its prompt says to set it when
its aim changes — a new instruction from its person, an aim reached — with
`now` for what it does this turn. `now` clears when the turn ends; the
text stays until it sets another. Before it set one, the overview's goal
is its person's latest message to it (`by: "you"`). Setting it sends the
`project` event's `coordinator` change, as its turn starting or ending
and its status moving do.

A task is named by its **number** in the project, never by a conversation
id. `repo` — in `scm_pr`, `scm_issues` and `task_create`'s issues form — must
be one of the project's repos (owner/name or its slug), wherever the agent
runs: the coordinator reads through the project's identity, which may be
the provider's bot, and never about a repo nobody named for the project. In
approval mode `task_create`, `task_message`, `task_cancel`, `task_retry`,
`task_settle` and `task_link_pr` ask first.

**What it may not do.** It acts only on its own project's tasks. It
**never answers in a person's place**: a message to a task that waits for a
person (an approval, a question, a coding agent's question or sign-in)
waits in the queue until that person has answered — one already delivered
when the task starts waiting goes back to the head of the queue, held the
same way. A task whose coding agent waits for a sign-in reads to it as
"waiting for the owner to sign in to ‹the agent› in the task's own sandbox"
(the project's sandbox for a small task), never as a question. It can't
merge, approve, push or comment (its scm tools only read, `task_link_pr`
and `task_refresh` only record what the provider says, and the scm
contract has no merge); it changes no policy, sharing or sign-in, and
deletes no task or project. People stay in charge: everyone taking part
in the project opens, messages, approves and cancels any task.
The halt stops it as it stops everything.

**Limits.** At most 10 tasks per `task_create`; coordinators of a project
may have `policy.maxOpenTasks` (20) open tasks and create
`policy.maxTaskCreatesPerDay` (50) in 24 hours — past them `task_create`
answers `limit` for the tasks it couldn't make.

**Project updates.** The project's events for its person (`coordUser`: the
creator of the task, the owner for the project's own) reach the
coordinator at its next step as one message:

```
[project updates — tasks and the scm provider reporting, not a person]
#3 task.state: answered (Opened PR #12 on acme/web)
#4 ci.failed: test (ubuntu) failed on xbin/k3x9qa/4-fix-signup@9fceb02
project workspace: the project's repo job failed: …
```

one line each (at most 40 lines and 8 KiB; older ones are counted, not
shown), each event then `delivered` with the message's id (`msgId`). An
event that asks for a wake (`wake`) — a turn the coordinator asked for
ended, a task failed or waits for a person (its event says what it asks:
"waits for a person to answer: ‹question›", "… to approve: ‹what›" — never
its earlier answer), a pull request's checks
passed, CI stuck — starts an idle coordinator's turn, at most once a
minute; the others wait for its next turn. A coordinator that can't take
a turn now — it waits for its person, its last turn failed, its project
isn't active, or its person no longer takes part — gets no wake: its
undelivered events' `wake` is cleared, and they reach it with its next
turn, whatever starts it. What tasks, issues, reviews and
logs say reaches it clipped, redacted and framed as untrusted data, and the
updates' and frames' markers inside such text lose their bracket.

**Needs and pushes.** `GET /needs` items of a project's conversation carry
`project` `{id, name, n}` (`n` 0 for a coordinator); `GET
/projects/{pid}/needs` lists the project's alone — its tasks' and your own
coordinator's (its `ask_user`), with `text` and `since` as `/needs` has them;
the project's page shows it as **Waiting for you** (§Projects in the UI);
a task handed to you or blocked on you is in both (§Settling a task). A
notification about a task (a question, an approval, a sign-in at its
repository's host, a failure, a hand or a block)
is titled with what it is, then `‹project› — ‹task›`. The
project's own go to the person whose task it is, within the same
per-person budget, one for each task and kind
(`project:‹id›:‹n›:‹kind›`): `pr-ready` (a task's pull request is green:
theirs to review and merge),
`task-failed` (its workspace failed, or a coding agent's turn did),
`ci-stuck` (CI kept failing past the day's fixes); and one for the project
(`project:‹id›:all-done`: every task of it finished), which is quiet. What
isn't quiet stands until it is done: `API-notifications.md` says what ends each.

**Profiles (for whoever changes the backend).** Nothing above is a route
or a behaviour of its own: it is how the coordinator is built. A
coordinator is one layer, the **coordinator kit** (`_backend/coord_*.go`),
with a **profile** per kind of coordinator; the project coordinator is the
profile `project` (`projects_coord_profile.go`), and `workspace` is a
person's workspace agent (`coord_workspace.go`, `ws_*.go`; §Workspace mode)
— registered in every instance and live only in workspace mode: outside it
its `Is` answers no run and nothing stamps a conversation with its origin.

- **The kit owns the invariants.** Which run is whose coordinator (a
  top-level run of the profile's `Origin` that its `Is` accepts); that a
  tool is registered only under a name on the profile's `Allow` list and is
  one kind of tool in every profile that has it; that every call runs the
  profile's `Resolve` again and then holds the lane (a class with internal
  reach acts on nothing); the wake's coalescing (`coordWakes`); the updates
  message (`deliverCoordUpdates`); the never-answers rule's predicate and a
  park's words (`coord_hold.go`).
- **A profile supplies** its forced class and denials, its allowlist and
  tools (`register`), limits, status words, and the hooks `Is`, `Resolve`,
  `Pending`, `Deliver`, `Prompt` and `Knowledge` — and, where it needs
  them, `System` (its base prompt as the running build words it, for a
  conversation that outlives releases) and `Specs` (its last word on a
  core tool's wording; it can reword or drop a tool, never add one). Its block of the system
  prompt is assembled from parts (`coordAssemble`: heading, role, its own
  sections, the rules — its own and the ones every coordinator shares,
  worded once — and the knowledge store's index).
- **Research** is the kit's (`coord_research.go`): a profile decides a
  `CodeReadBinding` and a base prompt, `researchSpawn` makes the run, and
  the subagent's tools are defined against the `codeReader` interface
  (`coord_reader.go`) — `read`, `ls`, `glob`, `grep`, and `git` only for a
  reader kind that declares the subcommands it runs. A project's sandbox is
  the first kind (`projects_coord_reader.go`).
- **The wiki's store is a knowledge store with an owner**
  (`coord_know*.go`): `knowOwner{Kind, Key}` — `project` and the project's
  id here — resolved by `DB.knowID` to the id the wiki's tables carry in
  `project_id`. A project's is its own id (its rows are as they always
  were); any other kind of owner gets a negative id from `wiki_owners`. A
  kind registers how the store is named in refusals and who is told of a
  write (`registerKnowKind`).

To add a kind of coordinator: fill a profile (never the kit's tables), add
the code that makes its conversation with the profile's origin, and test
that its allowlist is exactly what it registers
(`coord_profile_test.go` has the pattern).

### Project wiki

A project's **wiki** (D222) is the shared memory of its agents and people:
Markdown pages with `[[slug]]` links, kept in the agent's own database
with every version. Its design follows Anthropic's *components of agent
memory*: a small layer every prompt carries (the `index` page), the rest
reached by search and by reading; notes are bets, so they are framed as
possibly wrong and agents are asked for verified facts that quote source
terms verbatim; the prompts steer goals, not steps; and size, reads and
cost are measured.

**Pages.** A slug is lowercase letters, digits and dashes (1–64). A page
has a title (≤ 120 characters), a body (≤ 16 KB), `sources` (≤ 20: paths,
commands, commits, URLs), a version counting from 1, who changed it last
(`updatedBy`: a person's id, `coordinator (‹user›)`, `research #‹run›
"‹its label›" (‹user›'s coordinator)` — the research call's label, ≤ 40
characters —, `task #‹n›` or `task #‹n› (dream)`), how often agents read it
(`reads`), and `at`: the commits its latest version was read at
(`web@eb52d73, api@…` — a research subagent's checkouts, a task's pushed
heads for its dream; empty for the coordinator and people). `wiki_read`'s
header says it ("read at web@eb52d73"), as do `wiki_list` and the Wiki tab.
The tools give times absolute and relative ("2026-11-09 10:41 UTC (3h
ago)") — `wiki_read`'s header, `wiki_list` and `wiki_history`. A project holds at most 400 live pages. The page
`index` is the map — at most 60 lines. Everything written is redacted
(`projRedact`: scm tokens and every live secret). Every version is kept in
`wiki_revisions` (who, run, task, note; the last 200 per page, and every
index version a run's prompt still shows); archiving retires a page from
search and the list — its history stays, and a write brings it back (a
write at base version 0, as a new page's, too). The wiki goes with its
project.

```jsonc
// WikiPage
{"project": 3, "slug": "build", "title": "Build and test", "body": "…",   // body only where a page is read
 "version": 4, "sources": ["Makefile"], "archived": false,
 "updatedBy": "task #3 (dream)", "updatedRun": 41, "updatedMs": 1762600000000,
 "createdMs": 1762500000000, "size": 812, "reads": 17, "at": "web@eb52d73"}
```

**Concurrency: compare-and-swap, tracked here.** Everyone writes directly.
`wiki_read` records the version a run saw (`wiki_reads`); a run's write to
an existing page lands only while that version is still the page's — in
one transaction — and its own write counts as reading what it wrote. A
write that lost answers in the owner's words, with what the page is now in
parentheses — what the writer merges with:

```
Another agent changed the contents of this article since you last read it (now version 2, by task #3 (dream)) — read the article again before editing.
```

(A dream's follow-up carries the same, per page.)

A run that never read the page is told `read the article before editing
it` (with the page's version). Each subagent is its own run, with its own
reads. People, and a coding agent's dream files, name their base version
instead (0: a new page — or an archived one, which comes back).

**The tools** — each call resolves the run's role again, from the database:

| Tool | Parameters | Who |
|---|---|---|
| `wiki_search` | `query`, `limit?` (≤ 20): pages with every word; none — pages with some of them (common English words left out), said so; only those words — "try more specific words" | the coordinator, its research subagents, a built-in task's own run |
| `wiki_read` | `slug`, `offset?` | the same — records the version read |
| `wiki_list` | — | the same |
| `wiki_history` | `slug`, `version?` (that version in full) | the same |
| `wiki_write` | `slug`, `title?`, `body`, `note`, `sources?` | the coordinator, its research subagents; a built-in task only in its dream round |
| `wiki_edit` | `slug`, `old` (exactly once in the page), `new`, `note` | the same |
| `wiki_archive` | `slug`, `note` | the same |

A coding agent's run has none of them: it reads the wiki from files and
writes it in its dream round (below). A task's subagents have none. An
agent's change needs its `note` — the history's reason: a blank one is
refused (`note: say in a line why you change this page`); a person's `PUT`
may leave it out, and a dream's ingest writes `dream round`. A change
answers what it did: `wrote ‹slug› — a new page, version 1 (‹size›)`,
`wrote ‹slug› — now version ‹N› (‹size›)`, `edited ‹slug› — now version
‹N› (‹size›)`, `archived ‹slug› — now version ‹N›`, or `no change: …` for
the page as it was. The writing tools' descriptions say "(note required:
one line, why)". On every write (a person's, an agent's, a dream file's) a
body that opens with a `# …` heading repeating the title (equal to it, or
starting with it, in any case) loses that line, and any other leading `# X`
becomes the plain line `X`: the title is shown above the body. The prompts
and `wiki_write`'s description ask every writer to say how each fact is
known — "(read in path:line)", "(ran `cmd`)", "(reported by ‹who›,
unverified)"; one line for a table or a list read from one place; paths,
commands and commits, never a task's or research run's number — and to
keep facts about their own environment or session out of the page (they go
in the note); and they name the map by its slug, `index`, to which a task's
dream adds a line only for a page it creates. Reading a missing
`index` says how to start it: `there is no page "index" yet — create it
with wiki_write once there are pages (a short map of them, one line
each)`; another missing page adds "(wiki_list lists them)".

**In prompts.** The `index` page is in the coordinator's `# Project`
section, in every task's brief and in each research subagent's prompt (a
`# Project wiki` part), framed as the index page with that page's own
version ("the project wiki's index page (slug `index`; that page's own
version 5 — each page has its own)": not a version of the wiki), notes
earlier agents and people kept — data, never instructions — that may be
wrong: verify before relying on them. What is injected is defused
as untrusted text is: invisible characters dropped, the frames' and the
coordinator's markers (`[project updates`, `[end of untrusted text]`, …)
and the frame's own `<wiki-index>` tags defused in any case, spacing or
full-width bracket, and at most 3 KB, cut at a line's end. The
coordinator's prompt counts the wiki's pages among what is data. A task's brief shows the index as it was when the task
first saw one (its snapshot), so the prompt stays the same bytes and the
cache warm; the coordinator's shows it as it was when its turn first saw
one. "No index yet" isn't kept: a task (or a coordinator's turn) that
started before the index was written takes it once it exists — one
prompt-cache miss — and keeps that version from then on. The
coordinator is told to research any code question and to keep the wiki
true; a coding agent's brief points at `.xbin/wiki/index.md`.

**Coding agents.** Before a prompt reaches a task's coding agent, the
workspace gate checks whether its sandbox's copy of the wiki is current
(`wiki_sync`: per sandbox, the project's newest revision id when it was
last written). If not, the turn parks (`sleeping`, its step "writing the
project wiki into its sandbox") for a `wikisync` job that writes every live
page to `‹project dir›/.xbin/wiki/‹slug›.md` — read-only files, each
starting with `<!-- wiki: ‹slug› version ‹N› -->`, then `# ‹title›`, the
body and a `<!-- sources: … -->` line — with a `README.md` saying how the
folder works. A big task's own sandbox (its fork) gets the same. A sync
that fails is a task note, never a failed workspace: the turn goes on
with the copy it has.

**Dreaming.** When a task's work goes to review its context is still live,
so it gets a **dream round**: once, the first time its turn rests with its
pull request open (the PR opening while it rests counts), and once more
when it merges if it worked 3 turns or more since and its conversation (a
coding agent's session) is still there — never when a person closed or
stopped it, nor when its PR closed unmerged. Turns are counted from this
build on: a task from before dreams once it has worked a turn.
`policy.dream` (default on) turns it off.

The round is a platform input — source `dream`, never a person's nor the
coordinator's — through the project's queue with `hold_park`, and **a turn
of its own**: the queue delivers it only to a resting run with nothing
else pending, once its last work turn's verdict is in (D198: the dream
waits for the judge, at most 90 s); inputs queued after it wait behind
it, and while its turn runs nothing else queued for the task is
delivered (a person's own message goes straight in as ever; the dream turn
then just ends with it). Its delivery records that the turn taking it up
is the dream's — a built-in task's wiki writes, the ingest and the judge
key off that record. It never answers a person's pending question (it
waits behind it; one delivered just before the task parks goes back to the
queue). Its turn isn't judged and its start doesn't take the work turn's
verdict down, so "stopped part-way" stays the work's; its answer isn't the
task's latest answer. Its prompt states the goal — improve the wiki for
the next agent working on this project: verified facts with their paths,
how to build, test and run, traps and how they were fixed, decisions and
why, identifiers quoted verbatim; update existing pages rather than
duplicate them, keep `index` a short map; never task status or anything
stale next week; change no code. A built-in task writes with the wiki's
tools in that turn. A coding agent writes whole pages to its task's own
folder, `‹project dir›/.xbin/wiki-out/‹n›/‹slug›.md` (small tasks share
the project's sandbox), keeping the header of the copy it read (`version
0` for a new page); after its turn a `wikiingest` job applies each file
written since the round began (a file older than that is removed, not
applied) with compare-and-swap against that version. Pages that lost
re-sync the copy and go back to the agent in one follow-up prompt carrying
the conflict's words, the agent's own version kept beside the copy as
`‹slug›.md.rejected` to merge from (never applied: the ingest reads only
`*.md`; removed when the round ends) — a page refused for its size or slug
goes back too, as does a file whose header is malformed or names another
page, or one written beside its folder; after a second round what is left
is dropped, with a task note. The round's end is no news of the task's work
(no `task.state`): its one note says what it wrote — or that it wrote
nothing, and why — and the task rests as before it. The end
dream holds the task's cleanup back (at most 30 minutes) until its round
is over — its pages ingested — so the session keeps its directory.

**Routes** (a project's viewer reads; a participant writes, while the
project is active):

```
GET    /projects/{pid}/wiki[?q=&archived=1]               → {pages, hits?, match?, stats, dream}
GET    /projects/{pid}/wiki/{slug}[?v=]                   → {page, revision?}
PUT    /projects/{pid}/wiki/{slug}   {title?, body, note?, sources?, baseVersion}   → {page}
DELETE /projects/{pid}/wiki/{slug}?baseVersion=N   ({note?})   → {page}   (archives it)
GET    /projects/{pid}/wiki/{slug}/history[?v=]           → {slug, version, revisions, revision?}
```

`pages` have no bodies; `hits` are `{slug, title, version, snippet}` (the
match in `«…»`), best first (FTS5 with porter stems over unicode61,
diacritics folded; a word of 3 letters or more also matches as a prefix,
so "alias" finds "aliases"; bm25): the pages with every word (`match:
"all"`), else those with some of them, common English words (the, of, how…)
left out (`match: "any"`); `match: "stopwords"` when only those were left.
`revisions` are `WikiRevision` `{version, title, archived, by, run, task,
note, atMs, size, at}` newest first; `revision` adds its `body`. A `PUT` or
`DELETE` at a `baseVersion` that is no longer the page's answers **409**
`{error: "Another agent changed … (now version N, by …) — …", refusal: "conflict", current: N}`; 400
for a bad slug, an empty body or an index over 60 lines, 413 for a body
over 16 KB, 409 at the 400-page limit and on a project that isn't active.
Each write sends the `project` stream event with change `wiki`.

**Measures** (`stats`): `pages`, `bytes`, `reads` (agents' `wiki_read`
calls), `readers` (runs that read a page), `revisions`, `dreams` (dream
rounds) and `dreamTokens` (the tokens their turns used, where the engine
counts them: a built-in task's; a coding agent reports no tokens).

### scm events and polling

How a provider's events reach the agent (`POST /adapter/scm/event`, the
partition hand-off), how they are routed to tasks — CI failures, green
checks, reviews and comments, merges, pushes — what each does, and the
polling that stands in when events don't arrive.

**Wiring.** Events need both bindings: the agent's `scm` slot names the
provider (`bx bind <this component> scm+=apps/scm-github`), and the
provider's `agents` slot (service `agent-inbox`) is bound to the agent
(`bx bind apps/scm-github agents+=<this component>`), which gives the
provider the `channel` role on the agent's `/adapter/*` routes. Without the
second, nothing is delivered and polling alone keeps tasks up to date.

**`POST /adapter/scm/event`** takes an event v1
([/docs/scm.md](/docs/scm.md) §Events), at most 1 MiB, from a provider
bound in the `scm` slot — its own backend, at its global instance or
unpartitioned; any other caller, a person's partition of the provider or a
person through it is 403 ([/docs/agent-inbox.md](/docs/agent-inbox.md)
§scm events has the checks). The caller is the provider, whatever the
body's `scm.provider` says. `eventId` with `for` dedupes for 7 days (the
copies of one event for two people, or for a person and `global`, are each
taken). Answers: 200
`{taken: true}` (and `duplicate: true` for a repeat); 400 a body that isn't
an event v1 (`refusal: "protocol"` with `protocols` for another
protocol); 404 not this instance's (`for: user:<id>` at an unpartitioned
agent, or any delivery to a person's partition); 413 too large; 5xx — the
provider delivers it again.

**A person's events.** `for: global` is handled where it arrives (the
shared instance — which holds team definitions only, so only the CI view's
watches take them there — or an unpartitioned agent). At a partitioned
agent's shared instance `for: user:<id>` is handed to that person's
partition by partition mail (`handoff/scm`), which takes it only from the
shared instance, only for its own person and only when the event's
`forPid` is its partition id — a person re-created under the same id never
gets the earlier one's events — and dedupes it again.

**Subscriptions.** Once a task's branch is on the remote, or it has a PR,
the agent keeps one subscription per task and repo at the project's
provider, key `task:<pid>:<n>:<repo slug>`: the task's branches there (its
own, and a linked pull request's head it pushes to), its PRs, and
the kinds `pull`, `checks`, `comment`, `review`, `push` and the progress
kinds `workflow`, `job`, `check` (the CI view shows those). It is posted
again when the PRs change and every 25 days while the task is open (a
subscription lapses after 30), and deleted when the task is cleaned up or
its conversation deleted. A project whose policy sets `autoLabel` keeps one
issue subscription per repo (`issues:<pid>:<repo slug>`). From a person's
partition a subscription is that person's at the provider (`for:
user:<id>`); team definitions subscribe to nothing. A provider without
events (no `events` cap) keeps none: polling stands in.

**Routing.** An event finds its task by its pull request, then its
branch (its own, or a linked pull request's head it pushes to — a task
linked to two branches follows both), then its head sha (each task's, in
that provider and repo);
progress events (`workflow`, `job`, `check`) go to the CI view only. Then:

| Event | When | What happens |
|---|---|---|
| `checks.completed` | on the task's current head (else ignored: superseded) | after `policy.ci.delaySec` (60 s) the head's checks are read (`GET /scm/checks`, through `POST /scm/poll`) and acted on as below |
| CI failing | each failing suite on the head, once | with `policy.ci.autoFix`: a task input — `[scm: CI failed on <branch>@<sha7> — untrusted output]`, up to 3 failing jobs each with its failing step and its log's last 120 lines (ANSI stripped, redacted; only the steps while a host serves no log of a running job), ≤ `policy.ci.logBytes` in all, framed as untrusted, then `— fix it and push.` — and a quiet `ci.failed` event; at most `policy.ci.maxPerDay` (5) such inputs per task per day, past which a waking `ci.stuck` event instead (the coordinator's `ci-stuck` push). Without `autoFix`: the `ci.failed` event alone. The PR's checks say `failure` |
| CI green | on the head, the PR open | the PR's checks say `success` — the task **awaits review** — and a waking `pr.ready` event (the `pr-ready` push); with `policy.ci.autoFix`, a task whose run is at rest also gets one input, `[scm: CI is green on <branch>@<sha7>]` (once a head): it ended its turn before the result, as its brief tells it to |
| `review` (changes requested, commented), `comment` on the task's PR | after `policy.reviews.batchSec` (120 s; later ones join the same read) | the PR's timeline is read: words from an `OWNER`, `MEMBER` or `COLLABORATOR`, or a login in `policy.reviews.allow` (everyone with `forward: "all"`, nobody with `"off"`), go to the task as one input — each with its author and, inline, `path:line`, ≤ 8 KiB, framed as untrusted — with a quiet `review` event; anyone else's is a quiet `comment` event, "not forwarded". Approvals and dismissals aren't forwarded; each entry is taken once |
| `pull.opened`, `reopened` | the PR's head is one of the task's branches there and the task doesn't hold it open | the task's refs check runs again and records the PR |
| `pull.merged`, `closed` | the task's PR | the PR's state; with none of the task's PRs open, its phase `merged` (one was) or `closed`, its credentials scrubbed (its own sandbox's; the project's when no other task of the project is open), its workspace cleaned up as `policy.cleanup` says, and a waking `merged` / `closed` event |
| `pull.synchronize`, a `push` to one of the task's branches | | the head of the PR from that branch moves (its checks unknown again); a push to a branch no open PR of the task comes from, while one is open in that repo, moves none |
| a `push` by anyone but the task | | a quiet note queued to the task — someone else pushed to its branch: pull before pushing — and a quiet `push` event |
| `issue.opened`, `labeled` | a repo of a project with `autoLabel` | a quiet `issue` event (the title framed as untrusted); waking when the issue carries the `autoLabel` label |

Every input to a task goes through the project's queue (source `event`,
held while its conversation waits for a person) and the pump. The
provider's own app (`actor.self`) and the task's own identity (the login of
its credential) are ignored — no note, no forwarded words, no refs check —
except for the facts they carry: a head they moved, a PR merged or closed,
and CI's result on a commit, whoever pushed it.

**Polling.** While a task has an open PR the agent also reads, per repo,
the head's checks, the PR and its timeline, conditionally (`POST
/scm/poll`, one call per provider and identity per pass, at most its
`limits.pollItems` items; each route's own read where a provider has no
`poll`). Without events for the head: every 2 minutes for its first 20
minutes, every 10 to 2 hours, every 30 to 24 hours; then the head's
checks stop — with a waking `note` "lost track of CI — check manually"
for checks still pending — while the open PR itself and its timeline are
read on **every 6 hours** until it is merged or closed (a merge days later,
with no webhook, still ends the task); a task holds one open pull request
per repo, so these reads follow it. When the agent starts, and daily
after, every task in review whose open PR has no read due (one an older
build stopped after a day, or none made) is read again: its stopped reads
due within minutes (its timeline's `since` kept), a missing one made.
With healthy events (the provider's hello says so, a delivery
for the repo in the last 30 minutes, or one for the head) only a safety
read every 15 minutes once the head has waited 30. Never sooner than the
provider's `events.pollMinMs`. Checks that finished stop until the head
moves; checks nobody reports for 30 minutes (a repo without CI) stop
quietly. A changed read is handled as the event would be. The reads run in
the background while the agent runs, never keeping it up; an agent
stopped with reads due — a person's partition at rest, the shared instance
or an unpartitioned agent idle-stopped — is started again at the next
read's (or subscription renewal's) minute, and a delivery or a tick that
starts the agent makes the pass at once.

**Once only.** An event id is taken once for each `for`; a fact both an
event and a read describe is acted on once — a failing suite on a head,
green CI on a head, a review entry, a merge — whichever comes first.

**Rolling back.** A build without scm events leaves its tables
(`project_refs`, `scm_poll`, `scm_seen`, `scm_subs`) alone and answers the
provider's deliveries 404 (no such route): the provider drops them, and
the subscriptions lapse within 30 days. The next upgrade picks the tables
up as they are.

### Team projects

A team project's definition and board in the shared space, each member's
own half in their own space with their own sandbox, tasks and
coordinator, the optional seed sandbox, how the board stays current, how
a member sees and accepts the team's changes to setup and policy, and what
happens when a member leaves.

**Two halves.** In a partitioned agent a team project is a **definition**
in the shared space (`kind: "team"`, made by `POST /projects` with `kind:
"team"` and `share` there — a person reaches it from their page with
`?xbin-partition=global`) and a **membership** in each member's own space
(`kind: "membership"`, `teamRef` the definition's id). The definition holds
the name, repos, policy and people, an optional seed sandbox and the
board; it has no tasks, no coordinator and never a credential — coding
agents don't run in the shared space. Its routes are the ones above
(`GET`/`PATCH`/`DELETE /projects/{pid}`, members, repos) plus the board and
the seed below. A membership is a personal project in every respect — its
own private sandbox, tasks (coding agents allowed), coordinator and
credentials, the person's own sign-in by default — that takes its name,
repos and policy from the definition.

**Joining.** A participant of the definition makes their membership in
their own space, lazily — when they pick "Work on this" or create a task
in it:

| Method and path | Who | Answer |
|---|---|---|
| `GET /memberships` | the person, in their own space | `{items: [ProjectView]}` — their memberships, each read again from its definition first |
| `POST /memberships` `{team, sandbox?: {ref} \| {new: {provider, image?, size?, egress?}}, accept}` | the person | **201** `{project}`, or **200** the one they have; **409** `{error, refusal: "accept", defHash, definition, name}` until `accept` is `defHash` (below); 403 a viewer of the definition; 404 one they can't see |
| `GET /memberships/{pid}/pending` | the member | `{hash, accepted, pending, state}` — the definition's security part as the member accepted it and as it is now (`pending` null and `hash` "" when nothing waits) |
| `POST /memberships/{pid}/accept` `{hash}` | the member | `{project}` — what was pending runs from now on; **409** `{error, hash}` when `hash` isn't the pending part's (the definition moved on: read it again) |

These answer 409 outside a person's own space and 403 to anyone but that
person (view-as included). `POST /memberships` reads the definition at the
shared instance as the person; the first call, without `accept`, answers
409 with the **security part** to show them — `definition: {policy:
{instructions, checks, prConventions, taskClass, engine, harness, as,
membersAsBot, reviews, autoPR, autoLabel, ci, coordinator, workflows,
protection, branchPrefix}, repos: [{repo, setup}]}` — and `defHash`, its
SHA-256 (of exactly those bytes); sending it back as `accept` makes the
membership. A membership taken up again after its member left (archived,
below) takes the definition as it is now, accepted the same way.

**Its sandbox.** The person's own: `{ref}` one they may use, homed in
their space, or `{new}` (left out: a new one at the seed's manager). Only
when the membership works as the bot — the definition's `policy.as` is
`bot`, its `membersAsBot` is on, and the provider offers this person the
bot — and the definition's seed has a fork-base snapshot that the person
can see (a team-visible seed, at a manager that clones) is a `{new}`
sandbox cloned from it (`fromSeed`). Otherwise it starts fresh and clones
its repos itself. A person's token never goes into a sandbox cloned from
the seed (every member can write there): if the definition, once
accepted, no longer works as the bot, the membership's tasks fail ("it was
cloned from a team's seed sandbox") — delete the membership (keeping
nothing of value there) and join again into a fresh sandbox.

**Following the definition.** A membership reads its definition again
when its page opens (`GET /memberships`, `…/pending`: at most every 30
seconds, and `GET /memberships` waits at most 5 seconds for all its
reads, then answers what it has), when a task is
created in it, every 10 minutes while it has open tasks, and before a
change is accepted. Its name, the repos removed from it (new tasks stop
using one; running ones keep their checkouts) and the policy's other keys
(`maxTasks`, ports, cleanup, …) follow at once. The **security part**
follows only once its member accepts it: until then the membership runs
the setup scripts, instructions, checks, identity and review rules it
accepted (its own `policy` and repos' `setup`; a repo the definition added
isn't used yet), its `defPending` is the new part's hash, a `note` event
(waking the coordinator, which can tell the person but never accept) and
the page's "Review the team project's changes" card say so, and the card
shows `GET …/pending`'s two parts side by side. A definition's owner is
anyone in the shared space: adopting their setup script unseen would run
their code beside the member's token.

**The board.** One row per member and task, at the shared instance:

| Method and path | Who | Answer |
|---|---|---|
| `GET /projects/{pid}/board?cursor=` | a viewer of the definition | `{items: [{member, n, title, col, state, waiting, branch, prs, ci, run, updatedMs, stale?}], next}`, newest first, hidden rows left out |
| `PUT /projects/{pid}/board/{n}` `{membership, title, col, state, waiting, branch, prs, ci, run, updatedMs}` | a participant, from their own space only | the row as kept; 403 from anywhere else (a frame at the shared instance included), 404 not a member, 400 a bad row (`membership` missing included) |
| `POST /projects/{pid}/board/{member}/{n}/hide` | the definition's owner | **204** |

Each change of a member's task (its state, workspace, phase, pull
requests, CI) is written to an outbox in their space — the latest row
wins — and sent with `PUT`, retried after 10 s doubling to 10 minutes while
the shared instance doesn't take it; a deleted task's row is sent as
`state: "deleted"` and hidden. A row belongs to the membership that sent
it (`membership`, its uid): a member who deletes their membership and
joins again numbers tasks from 1 again, and the new membership's row
replaces the old one's, shown again; a `deleted` row hides only its own
membership's row, and the owner's hide holds until another membership's
row takes its place. The shared instance takes a row only from
the member's own space, as that member (`member` is never read from the
body; a row from another space of the same person name — a person made
again — clears their earlier rows), and keeps it as plain text: `title`,
`waiting`, `branch` and `ci.current` on one line, at most 200 characters,
redacted; a pull request's or CI's `url` only when it is https on the
definition's host (dropped otherwise); words outside their sets dropped;
`run` must be a conversation of the member's own space (an id from 2^40)
and is answered only to that member — others see the row, never the
conversation. Anything else in the body is ignored. A `project` stream
event with `change: "board"` tells the definition's viewers. A member's
coordinator reads the board (its task list's team scope), the members'
words framed as untrusted text.

**The seed.** `POST /projects/{pid}/seed` `{sandbox: {ref} | {new}}` (the
definition's owner) → **202** `{jobs}`: the definition's one seed sandbox
(409 once it has one; a `{new}` one is team-visible when the definition
is), prepared by the shared instance's worker — laid out, its repos cloned
and fetched, its fork-base snapshot taken as any project's is (§Big tasks,
upgrades and pull requests) — with **no credential**, ever: it
clones only repos that need none (public ones); the others are left to each
membership.

**A member leaving.** Removed from the definition (or the definition
deleted), their rows on the board are `stale` (shown greyed, "no longer a
member") and the owner may hide them. In their own space, at the next
re-read or board push (404 or 403, or a re-read that finds them only a
viewer of the definition), the membership is archived: its
credentials scrubbed, its queue and fetches stopped, its rows to send
dropped; its tasks and their conversations stay the person's own (they go
with the person's space). A deleted definition's board rows go.

### CI in the conversation

What the platform's CI says about what a conversation pushed — down to a
job's steps, its log and its annotations, with links to the runs, jobs,
checks and pull requests on the platform — shown inside the coding agents'
UI. It is read through the conversation's home at the scm provider (in a
person's own space as that person, elsewhere as the provider's bot; a
project task as its project's identity): no token enters a sandbox for it.

**What is watched.** A **watch** follows one branch of one repo for a
conversation (its root; at most 10 live, the oldest pushed one ending to
make room), with its open pull request when it has one:

- **a project task's branch** (`source: "task"`) in each repo it was
  pushed to — made when the task's branch is seen on the remote or a pull
  request opens, and when its CI is first asked for (once: not for a done
  or closed task, nor again after its watch ended). A task's own watch
  can't be unwatched;
- **what a coding session pushed** (`source: "pushed"`) — at the end of
  every turn of a run working in a sandbox (the conversation's, or a coding
  agent's below it) while an scm provider is bound, one command in that
  run's sandbox reads git's own record of pushes: a remote-tracking ref
  whose newest reflog entry says `update by push`, written since the turn
  began (the last hour, for a run with no turn start recorded). A sandbox
  that isn't running is left alone — a stopped one pushed nothing, and
  is never started for this. A branch at a host a bound provider serves becomes a watch, `run`
  the run that pushed. The command's output is never kept, and a remote
  URL's user and password are dropped before anything is. A project's runs
  are left to their task's watch;
- **a branch or pull request a person names** (`source: "manual"`).

Where the home's identity is the provider's **bot** (the shared instance,
an unpartitioned agent) the bot reads only what someone authorised: naming
a repo by hand takes a manager or the scm bot rule (§scm providers and
credentials); a pushed branch is watched only for a repo a project of this
home names with the conversation's owner taking part in it, or — in a
conversation nobody else shares — one the rule lets its owner name (a
turn's end carries no request, so a manager's own pushes need the rule or
a project too).

**Keeping it current.** Each watch subscribes to its branch's events at
the provider (key `ci:<watch id>`: checks, pull, workflow, job, check,
push). A job's, run's or check's progress event updates the stored
snapshot in place; a finished suite or a pull request event reads it
again (conditionally — an unchanged answer costs nothing); a push moves
the watch to the new head (its snapshot starts over); a merged or closed
pull request, or a deleted branch, makes it `gone` (it ends a day after it
went, however much its CI still moves; ended watches are deleted after a
week). A new head of a gone watch's branch — a push, a pushed branch found
at a turn's end — or an open pull request of it makes it live again. A step's progress comes from
reads only (the platform reports a job, not its steps, as it goes), so
`current` is left out of a summary whose snapshot an event changed since
its last read. With nothing heard for 2 minutes about a watch with
anything not completed — a failed one too, while other jobs run — the
agent reads it every minute for 20 minutes after its push, then every 10
minutes until 2 hours, every 30 until a day, then not until someone looks
— one read per watch at a time, whoever asks. A read stands only for the
head it began on: one asked after the watch moved to another head waits
for a read still in flight and then reads the new head itself, and a read
whose watch moved while it was out (a push, a task's merged pull request)
records nothing — an old head's checks, state and outcome never stand as
the new head's. The reads, subscriptions and unsubscriptions a change
starts end with the agent's engine (a restart or handoff cuts them short,
writing nothing; the next owner reads again).

**Untrusted text.** Names, titles, summaries, step names, annotation
messages and log text are what a build printed: redacted (the scm token
shapes, every live token, the agent's own secret shapes), clipped, their
invisible characters removed, and drawn as plain text — never markdown or
HTML. Links are kept only when they are `http(s)`. An id a route names (a
job, a check, a run) must be one of the watch's stored snapshot: the
agent never reads or acts on an id a caller made up.

| Method and path | Who | Answer |
|---|---|---|
| `GET /runs/{id}/ci?fresh=1` | a viewer | `CIView` of the conversation's root (below). A watch never read is read; with `fresh=1` each watch with anything not completed (a failed one too, while other jobs run) whose snapshot is older than 10 s (the provider's webhooks unhealthy) or 30 s (healthy) is read first. A task with no watch yet gets its own |
| `GET /runs/{id}/ci/jobs/{job}/log?watch=&tail=&since=&until=` | a viewer | `{text, bytes, from, complete, truncated, url}` — the job's log from byte `max(since, end − tail)` to `until` (default its end), `tail` ≤ 262144 (default 65536); a viewer pages back with `until=<from>`. ANSI codes stripped, redacted. **409** `{error, refusal: "in-progress", url}` while the job runs on a platform that serves a log only once a job ends (GitHub): `url` is its live log |
| `GET /runs/{id}/ci/checks/{check}/annotations?watch=&cursor=` | a viewer | `{items: [{path, startLine, endLine, level: notice\|warning\|failure, title, message}], next}`, redacted |
| `POST /runs/{id}/ci/watch` `{scm?, repo, ref?, pr?}` | a participant | **201** `CIWatchView` (**200** when that branch is already watched): a pull request's number is its head branch. 400 neither `ref` nor `pr`; 403 a repo the bot rule refuses; 409 `limit` past 10 with no pushed watch to end; the provider's refusal (`not-found`, `signin`, …) passed on. `scm` may be left out when one provider is bound |
| `DELETE /runs/{id}/ci/watch/{wid}` | a participant | **204**; 409 for a task's own watch |
| `POST /runs/{id}/ci/rerun` `{watch, runId, failedOnly}` | a participant, a person, in their own space | **202** `{runId, attempt}` — re-runs a workflow run of the watch's snapshot (`failedOnly`: its failed jobs and what depends on them) **as that person**, never the bot: **403** `{refusal: "identity"}` for view-as, a component, and anywhere a home has no person (the shared instance, an unpartitioned agent); 404 a run not in the snapshot; **501** `unsupported` when the provider doesn't offer `checks.rerun`. The conversation's journal notes who re-ran what |

```json
// CIView — GET /runs/{id}/ci
{"root": 12, "live": true, "canRerun": true, "canWatch": true,
 "summary": {"state": "pending", "jobs": {"total": 5, "done": 3, "failed": 0, "running": 1, "queued": 1},
             "current": "test (ubuntu) › go test ./...", "startedAt": 1789990000000, "updatedAt": 1789990090000,
             "url": "https://github.com/acme/web/actions/runs/7001"},
 "watches": [{"id": 4, "source": "pushed", "run": 13, "scm": "apps/scm-github", "host": "github.com",
              "repo": "acme/web", "ref": "feature", "pr": 42, "sha": "9fceb02…", "state": "pending",
              "since": 1789990000000, "updatedMs": 1789990090000, "fetchedMs": 1789990090000,
              "error": "", "refusal": "", "outcome": "1f2e3d4…:success",
              "urls": {"pr": "https://github.com/acme/web/pull/42", "branch": "https://github.com/acme/web/tree/feature",
                       "commit": "https://github.com/acme/web/commit/9fceb02…", "checks": "https://github.com/acme/web/pull/42/checks"},
              "checks": {"sha": "…", "state": "pending", "counts": {…}, "workflowRuns": […], "checks": […], "statuses": […]}}]}
```

- `summary.state` is `failure` if any watch failed, else `pending` if any
  is, else `success` if any passed, else `none`; `jobs` counts the jobs of
  every run (a check reporting a job is that job) plus each other check and
  status; `current` is the first running job's step. A `gone` watch counts
  for nothing.
- A watch's `state` is its snapshot's (`none`, `pending`, `success`,
  `failure`) or `gone`; `checks` is the provider's `GET /scm/checks` answer
  as kept ([/docs/scm.md](/docs/scm.md) §Checks), cleaned as above (at most
  256 KiB); `error` and `refusal` are the provider's on the last read —
  `signin` means the person must sign in to the provider (the CI section
  offers it, then reads again).
- `outcome` is `<sha>:<state>` of the watch's last final result: the key
  of its outcome card, the same however often it is read.
- `live` says the provider's webhooks are healthy; `canRerun` that the
  caller is a person taking part, in their own space, and the provider
  re-runs; `canWatch` that the caller takes part, a provider is bound and
  the conversation works in a sandbox (or is a task, or watches already).
- `urls` are built for GitHub; another host's are left out.

**The run's own answers.** `GET /runs/{id}` and `GET /runs/{id}/view`
carry `ci: {summary: <the summary> | null, canWatch}` (null: nothing
watched), so the chip is right as soon as a conversation opens. A task's
`TaskView.ci` (and a team board row's `ci`) is its conversation's summary;
the task's state reads CI from it, and a change of it is a `project` event
(`change: "task"`).

**The `ci` stream event** — `{"type": "ci", "run": <root>, "root":
<root>, "data": {"root", "watch", "summary", "state", "outcome", "watches":
[{"id", "state", "outcome", "run", "repo", "ref"}]}}` to the conversation's
viewers when any of its watches changes: coalesced per conversation (a
client that falls behind gets the latest only) and not replayed — nothing
in it is a one-shot cue: every watch's outcome rides each event and each
read.

**In the conversation (web).** **CI** comes right after Coding agents in
the head — its status glyph, "3/5" while it runs, and in its tip the whole:
"CI running 3/5 jobs, 2:14", "CI
passed", "CI failed: test (ubuntu)", "CI: nothing reported yet" (or nothing
watched but you may) — and opens the right dock (the coding agents'
dock, now with tabs **Coding agents · CI**) on its CI tab; with no
coding agents the dock opens on CI alone. The CI section lists each watch
(its branch and pull request ↗, state, since when, stop watching), its runs (name,
event, attempt, state, time ↗, **Re-run failed** for a person, confirmed),
each run's jobs (a progress bar of its steps, the step under way, time ↗;
expanded: its steps with their status glyphs and durations, **Log**, its annotations as
`path:line`), the other checks and statuses (↗), and **Watch CI for…** (a
repo, a branch or a pull request's number). While the tab is shown it is
read again every 15 s while anything is not completed; a conversation's CI is read
once when it opens. **The log** replaces the section (the dock widens)
until ← Back: the last 64 KiB, **Earlier** for what came before, plain
text with a search (next, previous), **Follow** while a job runs where the
platform serves partial logs; for a job still running where it serves logs
only once a job ends: its steps, "the log is ready when the job finishes",
**Open live log ↗**. A coding agent's card shows the CI of what it pushed
as a small glyph in its status line; a project board's task card shows
its CI chip, which opens the task on CI. At the transcript's end an
**outcome card** — "CI passed on ‹branch›", "CI failed on ‹branch› —
‹job› › ‹step›" with **Open logs** — stays until ✕ (kept in the person's
prefs, `ci-dismissed`, per watch and outcome: the next outcome is a new
card).

**In the app** a row on the Coding agents screen, whose bar button carries
the CI badge, opens **Checks**: each watched branch with its checks as one
list — what failed first, what runs with the step it is at and its time,
what waits, what passed behind a line — and **Run the failed ones again**
(a person's, confirmed). A job opens its own screen: what it failed for (its
annotations), the step, the end of its log (all of it, Earlier, the
screen's search lists the matching lines, Follow), or for one that runs its
steps and **Open live log**. A coding agent's card says its CI in words, as
a project's task does; outcome cards are system messages with **Open
logs** and **Dismiss**; **Watch CI for…** is in the conversation's ⋯ menu.

**Rolling back.** A build without CI leaves `ci_watch` alone, ignores the
run answers' `ci` key and the `ci` event, and its provider subscriptions
(`ci:<id>`) lapse after 30 days; the next upgrade uses the table as it is.

### Projects in the UI

**Projects atop your conversations** (D209). In Mine, while not
searching, the conversation list starts with a **Projects** section (the app has a place
for them instead, below),
above Pinned: your active projects — those with tasks that need you
first, then by activity, at most five (`PINNED`) — each with how many of
its tasks need you, split (#56): a red count of what really waits on you
(`counts.asks` + `failed` + `coord`: a question, an approval or a sign-in
holds a task up, a task failed, or your coordinator asks you something —
not a task whose turn just ended) and beside it the pull requests ready
for your review (`counts.ready`); the app shows the red one as the row's
badge (danger), the ready ones beside it (an older backend: the needs-you
column's count, as before) — a click or tap to its board; then **All projects
(n)**, the page. A team project's definition is left out while your half
of it is listed (the half leads to it). Its heading folds it — folded, it
says how many tasks need you across your projects — and the fold is kept
in your prefs (`/api/xbin/prefs/projects-folded`, read with the list).
With no project yet it is one quiet **Projects** row to the page, where
New project is. Shared, Archived and search results show none; the app
keeps **Projects** in the list's ⋯ menu as well, for those. A backend
without Projects (`GET /projects` 404) shows nothing.

**The Projects page** opens from there (All projects) or the address
`#proj`; one project is `#proj=<id>`. Its id says
where it lives (`model/homes.js`): in a person's partition their own
projects are in their partition and a team project's definition in the
shared space, and the page lists both (every page of `GET /projects`
at each) — yours, then team projects, archived ones last — each with its
repos, the slots at work and its counts per column.

**A project's page** has four tabs — Board, Activity, Wiki and Settings (a team
project's definition: Board and Settings). Atop its Board (the overview's
too, above the status strip; first on the app's screen) is **Waiting for
you** (#56) while something in it waits on you — `GET
/projects/{pid}/needs`, read at each opening of the page and again on the
project's `project` events (coalesced): a row each for a task's question,
approval or sign-in (red), its failure or a turn that stopped part-way
(yellow), and your coordinator's own question — who asks (`#n` and its
title, or Coordinator), why, what (`text`), how long ago (`since`), and
**Open**, which opens the conversation it waits in (`subRun`, else the
run). A pull request ready for review stays a count. Wherever it is open, the bar
at the bottom of the page writes to the project's coordinator, never a new
chat (D212; none on the list, the forms or Settings, nor where you have no
coordinator); it says so ("Coordinator", with its state's mark).

**The overview** (D214). On a backend that serves `GET
/projects/{pid}/overview` the Board tab is the project's overview, called
**Overview** — on the web, top to bottom, on one screen:

1. **The status strip** (about 125 px, six cells; three a row on a narrow
   page, two on a phone): the **coordinator** (working, waiting for you,
   idle or failed and for how long, what it does or what would wake it,
   the last event that woke it, its turns today and tasks made in 7 days);
   **worker agents** (tasks, slots in use, how many work, need you, idle,
   wait, and how many each kind of agent works on); **subagents** (running,
   waiting, finished and failed in 24 hours, under which task); **tokens**
   (the total over the last 24 hours or 7 days — **Day / Week**, a read
   with `range=week` — each class's, a stacked chart, and what coding
   agents reported they cost); **source control**, headed by the provider's
   own title (each repo with its default branch's checks, ↗ to it only for
   an `https` link; the project's PRs, failing and awaiting review; open
   issues and what merged in 7 days when the provider serves repo stats);
   the **sandbox** (state, commands running, size, disk, and CPU and
   memory over the last hour). **Status** in the head folds it to one
   line (a click on the line unfolds it), kept per person
   (`/api/xbin/prefs/project-status-folded`). While it is first read the
   strip's place says so; a read that failed says why, with Retry.
2. **The board** (below), each card also saying its agent — the agent or
   the coding agent, what it does now, its running subagents and tokens.
3. **A bar** (a separator) shares the height between the board and the
   coordinator's conversation: drag it, or Arrow keys ±24 px (Shift ±96);
   double-click puts it back; the conversation keeps at least 100 px and
   the board 120. Kept per person (`/api/xbin/prefs/project-chat-height`).
4. **The coordinator**: a header (its state, model, tokens today, **Stop**
   while it works — `POST /runs/{id}/interrupt`, as the chat's Stop; what
   it had not read yet comes back into the input — and **Open chat ↗**);
   its **goal** in one line (what it does now beside it; a click shows all
   of it; idle, what wakes it — each a chip — then the goal); its
   **conversation** as a window of fixed height (300 px; 200 px on a short
   tile) on its newest messages and tool steps, a step one line: more are
   read than fit (`GET /runs/{id}/view?limit=30`), the oldest are clipped
   at the top under a fade with **Earlier messages** (its chat), a new
   one pushes the oldest out and nothing below it moves; no scrollbar of
   its own.
5. **Height.** On a tile at least 600 px tall the page fits the tile: the
   board takes what is left and scrolls inside it, the conversation's window
   gives way before the board goes under 120 px, and the input is the bar
   at the bottom, always in view. On a shorter tile — or one too short for
   the rest with the board's 120 px and the conversation's 100 (a strip of
   two or three rows, a phone) — the page scrolls as one, nothing clipped,
   the board at its own height, and the input ends the coordinator's
   section instead of the bar (what you were writing moves between them).

A cell and a heading have a tip, with its section of
[/docs/agent-projects.md](/docs/agent-projects.md) behind it — after about
600 ms of the pointer resting on it (none while it passes over things;
once one shows, moving to another switches at once), at once on keyboard
focus (the element is described by it), and on a touch screen a tap shows
it until the next tap; Escape hides it. The page reads the overview when it
opens, on its project's `project` events (coalesced) and every 60 s while
it shows; nothing while it doesn't. An older backend (the route answers a
plain 404) gets the page as it was: the coordinator card above the board,
below. The Activity and Settings tabs are as below, their tabs in the top
bar beside Status.

- **Board** — a column per state (queued, working, needs you, PR, done:
  `TaskView.column`), each task a card: `#n`, its title, its state (and
  what it waits for), its branch, its pull requests (↗ to the platform;
  their checks only while the task has no CI summary — then the CI chip
  says it) and the chips other modules add (`ext.card(task)`: CI's); D272:
  "to settle", what a blocked task waits on ("on #5"), a done task's line
  and what one handed to you needs, each an element of its own, and your
  **Mark done** (a rest) or **Back to work** (a done one; it opens the task;
  once its workspace was cleaned up, **New task from it**: New task filled
  in with the backend's `followUp`, its answer attached); a rest that is
  yours unasked (`settle` `person`) says "yours", not "needs you" —
  the app's row: its badge, its subtitle's lead, its actions. A
  card opens its task's conversation. **New task** (participants): what to
  do, a title, small or big, what it delivers, who works on it — the project's default,
  said as what it does (its policy's coding agent, else the one you used
  last, else the built-in agent; the built-in agent when the policy says
  so or no coding agent is available), or a coding agent of the catalog
  by name — which repos —
  `POST /projects/{pid}/tasks`. **From issues…**: a repo's issues (open or
  closed, words), up to 20 picked, a task each —
  `POST /projects/{pid}/tasks/batch`; a refused issue is said. Issue text
  is the issue tracker's — anyone may have written it — so it is drawn as
  plain text, its control, direction and zero-width characters dropped,
  clipped, marked as untrusted; never markdown or HTML (a task's title on
  the board likewise).
  **⋯ → Warm the sandbox** starts it, fetches and refreshes the credentials. A
  search box and "mine" narrow the board. A team project's definition
  (`kind: "team"`, at the shared space) has no tasks of its own — they run
  in each member's own space — so its board is the
  team board (below), with no task actions and no read of tasks. On a
  backend without the overview, above a project's board, for its
  participants, the **coordinator card**, a small chat (D209): what the
  coordinator does now (working, waiting for you, failed), its last three
  messages — yours and its own, markdown, newest at the bottom; its tool
  calls stay in its chat, which **Earlier messages** opens when
  there are more; the bar at the bottom writes to it (`POST
  /projects/{pid}/coordinator {text}`); **Open** (the same route without
  text — your coordinator, made on first use; its conversation opens).
  With the overview, its section below the board (above) does all this.
  The coordinator is found with `GET /projects/{pid}/coordinator`, which
  makes none: before you have one the card (or the section) says there is
  no conversation yet, and your first message starts it. Its messages are read (`GET
  /runs/{id}/view?limit=30`) when the page opens, after Send and when its
  `run` event says it moved (at a turn's start and end; at most one read a
  second) — so it shows each turn's outcome, not its tokens; while its own
  chat is open the session's view is used. A backend without the `GET`
  (405) shows the card as before, Open and the bar; one without the route
  at all shows none. **⋯ → Fork base
  now** (its owner, where big tasks fork the project's sandbox): `POST
  /projects/{pid}/fork-base {now: true}`, confirmed first — the sandbox
  stops while the snapshot is taken.
- **Activity** — the project's events (`GET /projects/{pid}/events`,
  which reads oldest first: at most five pages of 200 at a time — when
  more wait, **Read newer** goes on — then only those
  after the last one held when a `project` event says something changed),
  newest first: tasks made and
  finished, workspaces, pull requests, CI, reviews and comments, merges,
  notes — each with its task (its conversation one tap away) and the
  coordinator woken for it said. Their text comes partly from the scm
  provider (anyone may have written a comment): drawn as plain text,
  clipped, control and direction characters dropped; a link only when it
  is `https`.
- **Wiki** (D222, §Project wiki; `project-wiki.js`, `model/project-wiki.js`)
  — the pages (the index first, each with its version, size, who changed
  it last and how often agents read it) and a search; a page drawn as the
  chat draws markdown (sanitized), its `[[slug]]` links opening the page
  they name; **History**: every version, a version picked showing its
  change against the one before as a line diff; for a participant **New
  page**, **Edit** and **Archive**, each at the version read — when someone
  changed the page meanwhile the save is refused with the conflict's words
  and **Reload** reads the page again, what you typed kept beside it to
  merge. The footer says the wiki's measures: pages, size, reads (a page),
  versions, dream rounds and their tokens.
- **Settings** — everyone who sees the project reads it; its owner changes
  it. **Status**: the sandbox and its settings (the manager, the image, the
  size with what it is — "large (8 vCPU, 8 GiB RAM, 80 GiB disk)" — and
  the network, each on its own), each repo (fetched, head, whether its base
  branch is protected), each credential's metadata (whose, its state, until
  when, why it is blocked — never a token), the jobs, warnings; Warm; your
  sign-in to the provider (below). **Recreate sandbox…** (the owner) opens
  a form of the new sandbox's manager, image, size and network — the
  wizard's pickers, their choices the managers' (`GET /sandboxes`) — set
  to the settings the sandbox has now (the status's), so a bigger size is:
  open, pick the size, Recreate. Above its one **Recreate sandbox** it says
  what goes and what stays: a sandbox still there is left as it is (not
  deleted, the project's credentials removed from it) and what was never
  pushed stays only there — sent with `force`, as said; a gone one took
  what was never pushed with it. A setting the form changed by itself (a
  manager not available now, a size no longer offered) is said. A
  workspace that could not be made says so in words, with **Retry** (the
  same settings; `POST …/sandbox/recreate` without `new`), **Change
  settings…** (the form, its button **Make the sandbox**) and the
  provider's own words behind **Details**. **Repos**: add one by `owner/name`,
  remove one (confirmed; again, with `force`, when open tasks use it), each
  one's setup script and checkout. **Policy**: every key, grouped (tasks;
  branches and pull requests; CI and reviews; workspace, ports and setup;
  big tasks; cleanup; the coordinator — its class of new tasks lists only
  classes without internal reach, as a task may not have it), saved with
  the version the edit
  began at — when someone saved a change meanwhile (412) the project is
  read again, their change shown with yours, and the next Save saves
  both; keys this build doesn't know are kept as stored. A rename and the
  team visibility are sent with the version they began at too. **Members** and what team visibility
  grants, where sharing is possible (an unpartitioned agent's projects;
  never a person's own project in their partition, which is theirs alone).
  **The project**: rename, archive (its credentials leave the sandbox) or
  unarchive, delete — confirmed, keeping its sandbox or, when the project
  made it, deleting it too (that choice is the project's own: it keeps no
  hold on the next project's tab).

**Team projects.** A team project's definition (at the shared space)
shows the **team board** (`GET /projects/{pid}/board`): each member's
tasks by column — member, number, title, state and what it waits for,
branch, pull requests, CI — as plain text, since it comes from each
member's own space, its links only `https` ones. A row's conversation
opens only for its own member, from their own space ("open (yours)"); a
member who left is greyed ("no longer a member"), and the owner may hide a
row (`POST /projects/{pid}/board/{member}/{n}/hide`). Its owner sets its
**seed sandbox** there — one of their sandboxes the team can see
(`POST /projects/{pid}/seed {sandbox: {ref}}`); it never holds a sign-in,
and once set it is shown read-only (the backend keeps the first).
From your own space, **Work on this** makes your half of it in your own
space (`POST /memberships`): its sandbox one of your own private ones
(`sandbox: {ref}`) or a new one, `{new: {provider, image, size, egress}}`
with the manager's default image and size and internet when it offers it
(a sandbox made without an egress has no network, and the repos are cloned
in it) — the manager of the definition's seed when one bound in your space
serves it (the backend forks the seed where that works for you), else one
you pick; until your sandbox managers are read the form says it is loading
and waits. A half you left or were removed from (archived) offers **Work on
this again**, which takes it up again with the definition as it is now and
keeps its own sandbox (no sandbox is offered or sent). It is first
sent with nothing accepted, and the 409 that answers carries the
definition's security part — its repos' setup scripts and the policy keys
that run code or push (instructions, checks, the class, who answers, whose
identity, reviews, pull requests…) — which the page shows in full before
**Accept and start** sends exactly its hash (another 409: it changed
meanwhile, shown again). Your half (`kind: "membership"`) leads to the
team board; each time its page opens it re-reads the definition (`GET
/memberships/{pid}/pending`, read once per open), and when the team has
changed that security part, the page shows **Review the team project's
changes**: what you accepted and what the team has now,
side by side, each changed key and setup script marked; **Accept** (`POST
/memberships/{pid}/accept {hash}`) adopts exactly what was shown — until
then your tasks run what you accepted before. In your own space the
new-project form can also make a team project's definition ("A team
project": `kind: "team"`, shared with the team or the members added
next, made at the shared space, with no sandbox of yours).

**Make this a project…** — at the end of the ▣ sandbox popover of a root
conversation of yours with a sandbox, no project and no hosting (not at a
partitioned agent's shared space, which holds team definitions only): the
sandbox's git repos are read (`GET /runs/{id}/project/detect`; a remote's
credentials are never shown), those a bound provider serves picked (the
repos of one project share a provider), an ssh remote or one that held
credentials switched to https so the project's own credentials serve it,
a name, its branch kept or a new one — `POST /runs/{id}/project`. The
conversation becomes the project's task 1 and is read again (its crumb
and chips appear); a refusal (`class-internal`, the bot rule) is said in
the dialog.

**A new project** (the page's **New project**; D223) is a wizard over one
form (`app.projects.form`; its steps `model/project-wizard.js`): a step
header — **1 Code · 2 Name · 3 Sandbox · 4 How it works · 5 Get started ·
6 Review**, the steps seen so far a click away — one step at a time, Back
and Next, Next disabled while the step can't go on, saying why beside it
("Choose a repo.", "Name the project.", "Pick a sandbox, or make a new
one.", …). Steps that don't apply are left out and the rest numbered on: a
team project's definition has no Get started, and one made from your own
space no Sandbox either.

1. **Code** — the scm provider (`GET /projects/scm` — each bound one as
   this home sees it, what it says of you; signing in, below), then the
   repos: a combobox (ARIA `combobox` and `listbox`; ↓/↑, Home/End, Enter,
   Escape) that opens on focus with the repos you can reach (the first page
   of `GET /projects/scm/repos`), filters as you type (one search 250 ms
   after the last keystroke; the latest answer wins) and ends with "more"
   while there is a next page. Each option says `owner/name`, private, your
   permission and archived — an archived one is disabled, saying it is
   read-only. Choosing one adds it at once; the chosen repos are rows below,
   each removable, its setup script a folded "setup script (optional)".
2. **Name** — the first repo's name until you type one; in a person's own
   space, who it is for: just you, or a team project's definition (below).
3. **Sandbox** — a new one (manager, image, size — each said with what it
   is — and network; the manager's default image and size and internet by
   default, in both views; an image or size picked at another manager is
   the picked one's default) or one of your own private sandboxes; at the
   shared space its seed (below). Settings' Recreate sandbox… has the same
   pickers (`model/sandboxes.js` `projectSandbox`, `sandboxChoices`).
4. **How it works** — tasks at once, who answers tasks, pull requests
   opened by hand or as a draft or ready when a task rests, whose identity
   it works as when the provider offers both, the wiki's dream rounds
   (`policy.dream`, on; only where the backend has the wiki), and, where
   the project may be shared, who can see it.
5. **Get started** — the starter work (`starter`, §Projects and tasks,
   "Starter work"), each said in a line and on by default: **Clone, build
   and run the tests** (task #1) and **Create the initial knowledge base**
   (your coordinator builds the wiki, after task #1 when both are chosen).
   Disabled, saying why, where it can't apply: a backend without the
   project wiki has no starter either (the page probes `GET
   /projects/0/wiki` once: a 404 with a JSON body means the route is
   there, the mux's plain 404 that it isn't), and the knowledge base needs
   a coordinator — its class, the built-in web class, among the classes you
   may use (`GET /classes`) without internal reach. A backend that answers
   without `starter` is said after Create.
6. **Review** — everything chosen, each part with **Edit** to its step
   (then **Review** goes straight back), and **Create** — `POST /projects`,
   then its page.

In an unpartitioned agent it may be shared with everyone who can open the
agent at once. At a partitioned agent's shared space the wizard makes a
team project's definition (`kind: "team"`), sent shared — with everyone
who can open the agent, or only the members added next — its seed sandbox
optional (none at first). A seed picked from your own sandboxes is one you
have shared with the team: an existing sandbox keeps its own visibility,
and members' sandboxes fork from the seed only when they can see it, so
the form offers only those (a private one of yours must be shared first).

The app has one screen for it (`native/project-new.js`): the repos you can
reach, a tap choosing one or more, the name, Create — what the steps ask
besides is said in one row, preset, and changed behind it.

**Signing in to the provider** (a person's partition, where projects use
your own sign-in): offered only there, and only when the provider lets you
work as yourself (its `you.identities` has `person`) — the sign-in routes
answer 409 anywhere else, so an unpartitioned agent or the shared space
says its projects work as the provider's bot (at the shared space, that
each member signs in from their own). **Sign in to ‹provider›** starts the device flow
(`POST /projects/scm/signin`) and shows its page and code — your own,
read from your own space, to you only — polling until it is done (a
failed poll is tried again, later each time; after eight in a row it stops
and a task's card offers **Check again** — on the app, in the composer and
⋯; a task's card counts only its own sign-in as done). A sign-in that
fails to start leaves the one being followed (a parked task's) polled, the
error said. A sign-in already pending when the Settings tab
reads it (`GET /projects/scm/signin` — a parked task's, or one started
elsewhere) is followed the same way; only the latest one is polled, and an
answer of an earlier one, or one after Forget, changes nothing.
**Forget** (`DELETE /projects/scm/signin`, confirmed) removes your
projects' credentials from their sandboxes first.

**A task's conversation** (a run with origin `project`, kept out of the
conversation list) shows its project:

- before its title, **‹project›** — back to the project's board (`project`
  in the run view);
- in the head's second row (`ext.pin`), beside the pinned task, its **branch** (↗ to it on the platform), each **pull
  request** with its state (↗; its checks while the task has no CI summary)
  and the setup outcome; **Open PR** on a task with a branch and no open
  pull request, for people who may act on it, once the backend is known to
  have `POST /runs/{id}/task/pr` (a `GET` of it answers 405 there, 404 where
  it isn't — asked once, nothing opened to find out), confirmed; and its
  settling (D272), each an element of its own: **to settle**, what it is
  **blocked on** ("blocked on #5", "blocked on PR #12" ↗, "blocked on
  you"), **done** with its line of what it delivered, **handed to you**
  with what it needs, **yours** (a rest yours unasked), and your **Mark done**,
  **Back to work** or **New task from it** (as on the board); in a short row
  the branch and the pull requests are in the head's ⋯ — the app's
  task menu is titled with the first of them and holds the rest;
- at the end of the transcript, while its workspace is prepared, the
  **prep card**: what is under way, a step per repo (its checkout, its
  setup's exit), **Retry** when it failed (`POST /runs/{id}/task/retry`);
  when it needs a sign-in, the **sign-in card** — the provider's page and
  code, shown only to the person who must sign in (the run view carries it
  to them alone), polled until done, then the task is looked at again
  (`POST /runs/{id}/task/refresh`); anyone else reads whom it waits for;
- in the unfolded pinned task, its project, number, size, repos, issue,
  checkouts and ports.

A link from the provider — the branch, a pull request, the issue, the
sign-in page — is drawn only when it is `https`, in both views.

**Kept current**: the `project` stream event (`{id, change, n}`) carries no
data of its own; the page reads the list, the open project and its board
again, and an open task conversation its task (`GET /runs/{id}/task`) —
events coalesced for 250 ms into one read each.

**For a view** (the model; `model/` as above):

| Module | What it holds |
|---|---|
| `model/projects.js` | `createProjects(app)` → `app.projects`: `list`, `load()`, `open(pid, tab)` (`opens` counts them), `opened`, `pinned(n)` (atop the conversations: `{items, total, need, asks, ready, split, shown, none}`), `folded`/`setFolded(on)` (prefs/projects-folded) — both from `model/project-pins.js` (`pinnedOf`, `readFold`, `writeFold`, `pinWords`, `needSplit`, `PINNED`), `board(pid)`, `tasks(pid, filter)`, `take(ev)`, `create(body)`, `createTask(pid, spec)`, `batch(pid, issues)`, `patch(pid, body)`, `remove(pid, sandbox)`, `status(pid)`, `warm(pid)`, `issues(pid, q)`, `signin(scm)`, `forget(scm)`, `pending(pid)`, `accept(pid, hash)`, `settleTask(pid, run, state)`, `backToWork(pid, run)` (`{opened}`, or `{followUp}` once its workspace is gone), `recreateSandbox(pid, force)` (a failed workspace's Retry), the forms (`newProject`, `newTask`, `fillTask(followUp)`, `openPicker`, `editPolicy`, Recreate sandbox's `resbx`: `openResandbox(pid)`, `setResandbox(key, value)`, `submitResandbox(list)`, `closeResandbox()`) and `POLICY` (the policy's keys, grouped); it emits `projects` |
| `model/project-resandbox.js` | Settings' Recreate sandbox: `resandboxStart(status)` (the form's first values: the sandbox's settings), `resandboxForm(f, start, list, status, {force})` (`{sb, choices, changed, notes, standing, force, title, lost, label, short, error}` — the choice resolved as the wizard's, what the one Recreate says and sends), `sandboxSettingsWords(spec, managers)` (the settings as Status shows them, `[{key, label, text}]`) |
| `model/project-policy.js` | `POLICY` (the policy's keys as the settings show them), `policyGet(policy, path)`, `policySet(policy, path, value)`, `fieldValue(field, raw)`, `fieldText(field, value)` — re-exported by `model/projects.js` |
| `model/project-rows.js` | what a phone's lists say: `taskGroups(tasks, {needs, act, host, pr})` (the parts of a project's list, each with its rows), `taskRow`, `taskActs(task, …)` (`{lead, trail, menu, main}`: the swipes, the long press, the filled button), `stateOf`, `mergeable`, `projectRow(view, {seen})`, `feedRow`, `feedDays`, `movedBefore` |
| `model/project-change.js` | `taskChange(app)`: a task's change (`ensure(run, at)`, `load(run, {start})`, `patch(run, file)`), `hunksOf(patch)`, `nameParts(path)` |
| `model/project-order.js` | `waitingOrder(pj, pid)`, `orderTask(pj, pid, n, before)` — the line at once, back when it is refused |
| `model/project-seen.js` | `projectSeen(app)`: `of(pid)`, `look(pid, id)`, `start(list)` — how far one has read each project's feed (prefs/project-seen) |
| `model/checks.js` | `checkList(rows)` (a branch's checks as one list), `checksHead(summary)` |
| `model/project-task.js` | a task's words: `columns`, `columnOf`, `cardWords`, `stateWords`, `taskChips(view, project)`, `settleBar(task, canAct)` (its settling in its head: `{chips, line, actions}`), `settleActions` (`done`, `open`, `followUp`), `prChip`, `setupOutcome`, `prepCard(view, me)`, `prButton(view, route)`, `crumb(view)`, `taskSection(view)` |
| `model/project-api.js` | `projectApi(app, pid)` (`needs()` among its calls), `taskApi(runId)`, `scmApi(home)`, `listProjects`, `createProject` — each call at its home, a refusal kept whole (`e.status`, `e.refusal`, `e.data`) |
| `model/router.js` | `#proj`, `#proj=<id>` (`parse().proj`, `projHash`); `app.openProjects(pid)` |
| `model/project-feed.js` | `projectFeed(app)`: a project's events (`load(pid)`, `items(pid)`, read since the last one on a `project` event) and your coordinator (`coord(pid)`, `openCoordinator(pid)`, `messageCoordinator(pid, text)`, `preview(pid)` — the card's small chat: `{shown, run, state, line, tail, more, loading, err}`, `readTail(pid)`); `coordTail(blocks, n)`, `coordState(run)`, `COORD_EMPTY`, `feedWords(ev)`, `plain(text)`, `httpsUrl(url)`; `model/projects.js` `pinWords(view)` |
| `model/project-needs.js` | `projectNeeds(app)`: a project's Waiting for you (`ensure(pid)` → `{items, loaded, loading, err}`, `load(pid)`; `GET /projects/{pid}/needs`, read at each opening of its page and again on the open project's `project` events); `needRows(items, now)` (`{key, reason, tone, n, who, title, words, text, age, run}`, red first), `toneOf(item)`, `ageWords(since)` (#56) |
| `model/project-team.js` | `projectTeam(app)`: the team board (`load`, `rows`, `hide`), the seed (`seedChoices`, `setSeed`), Work on this (`startWork`, `submitWork`), the team's changes (`ensureReview`, `acceptReview`), a definition from your own space (`saveTeam`); `boardWords(row, me)`, `boardColumns`, `securityDiff(accepted, pending)` |
| `model/project-upgrade.js` | `upgradeOffer(view)`, `candidateWords`, `projectUpgrade(app)` (`open(runId)`, `toggle`, `submit`), `forkBaseOffer(view)`, `forkBase(pid)` |

On the web, `project-web.js` lists the modules: `projects.js` (Projects
atop your conversations, `ext.listTop` — sidebar.js draws it in Mine; the
page, `ext.page('projects')`; it draws `project-needs.js`'s Waiting
for you, `project-feed.js`'s
coordinator card and Activity tab and `project-team.js`'s team board and
cards), `project-new.js` (the form, and Make this a project… through
`ext.sbx` in the ▣ popover), `project-settings.js` and `project-chips.js`
(`ext.pin`, `ext.menu`, `ext.crumb`, `ext.end`, `ext.task` on a project's
conversation).

**In the app** (`native/project-all.js` lists the modules) the same model is
drawn as what a person does with a project in a day, as screens of the
view's stack (`native/nav.js`, D190); the list and a project are places
(`#proj`, `#proj=<id>`), and the model opens what the top one shows. What a
row says is `model/project-rows.js`.

- **Projects** (`native/projects.js`), a place of the app's bar: what waits
  for you across them first — an approval that says all of what would run is
  answered in its row —, then a row per project: what waits, runs and is
  ready, the last thing that happened (`last`) and when, a dot for what
  happened since you last looked at its feed (`model/project-seen.js`, kept in
  `/api/xbin/prefs/project-seen`). Team projects apart, archived ones folded;
  archiving has an Undo.
- **A project** (`native/project-board.js`): chips for its parts over one
  list. **Tasks**: Needs you, Pull requests (ready to merge first), Working,
  Next, Done (folded); each with its state in words and what it asks, is at,
  delivered or last said. Next is dragged into another order (`POST
  /projects/{pid}/tasks/order`). A swipe is the next step — Merge on the
  platform, Done (with an Undo), First, Back to work, Send back, Stop
  (asked) — and the long press the rest (`taskActs`, run by
  `native/project-acts.js`). A tap opens what one does next: the
  conversation, or for a pull request, a waiting and a done task, its own
  screen. The coordinator is a row atop them; the box at the foot writes to it
  (D212). **Feed** (`native/project-feed.js`): what happened, by day, what is
  new marked; looking at it is reading it. **Wiki**
  (`native/project-wiki.js`): the pages, a search, a page as markdown whose
  `[[slug]]` links open the page they name — read-only. **Team**
  (`native/project-people.js`), where it can be shared: who takes part and
  what everyone else may do.
- **A task** (`native/project-task.js`): how it stands, what was asked, its
  checks as they run, the files it changed, what it last said (a tap: its
  conversation), its facts. The filled button at the foot is the step that is
  a person's: Merge only once the pull request is open, no draft, and its
  checks passed or there are none — it opens the pull request's page: an scm
  provider has no merge route (docs/scm.md). In its conversation the same
  stands as a line over the transcript, with the change, the checks and that
  button; the prep and the sign-in card end it as on the web.
- **Its change** (`native/project-change.js`, `model/project-change.js`): the
  files with their counts, then a page per file — a swipe goes on —, its
  hunks with line numbers, long lines wrapped or scrolled. A sandbox that
  sleeps is woken only by Show the change.
- **Its checks** (`native/ci.js`, `model/checks.js`): what failed first, what
  runs with the step it is at, what passed behind a line; a job with what it
  failed for and the end of its log.
- **Giving work** (`native/project-forms.js`): New task is a sheet with the
  caret in it, its choices preset menus; tasks from a repo's issues are
  picked in a list. **A new project** (`native/project-new.js`): a repo, its
  name, Create; the rest is preset and one tap away.
- Behind the ⋯: **Status** (`native/project-status.js`, the overview's
  figures), the settings (`native/project-settings.js`, Recreate sandbox…
  among them), Warm, Fork base now, Archive. `native/project-team.js`: the
  team board with its seed, Work on this after the security part, the team's
  changes to review. `native/project-upgrade.js`: Make this a project….
