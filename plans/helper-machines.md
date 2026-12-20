# Helper machines: seats on other machines for a project's tasks

> Status: **live** — a proposal (2026-12-20): nothing here is built. It
> answers the owner's question of that day and ends with the decisions it
> needs.

## Why

A project's task agents work in one Linux coding sandbox. Some of xbin's own
work cannot be finished there: an iOS change compiles only against stubs on
Linux (`make swift-stubcheck`), and nothing but a Mac runs the app, its UI
tests or a simulator. The two pull requests that prompted this (2026-12-20,
both written by task agents) say it themselves: "Not built on macOS here:
SwiftUI changes are unverified". CI was green on both — `ios.yml` builds the
app and compiles the UI tests on a Mac runner — and neither had been *looked
at* by its author.

The owner's frame: one to three Mac minis at hand, each able to run two to
six things at once; perhaps overflow instances in a cloud that run only when
work is very parallel; xbin development is mostly Linux and sometimes iOS or
macOS. "Propose an approach that will add a helper-machine concept to AgTT
projects/agents."

## What exists (2026-12-20)

- **A project has one sandbox** (`Project.SandboxRef`; a big task gets a fork
  of it). A task's coding agent is an ACP exec in that sandbox. The policy
  has no key that picks a sandbox, a manager or a machine for a task.
- **Sandboxes come from manager tiles** through the `sandbox-manager`
  contract (docs/sandbox-manager.md): create, exec, stdio and tty sockets,
  files, tar, ports, snapshots. Agent classes (D116) say which managers a
  class may use. The contract already describes a manager whose sandboxes are
  machines reached over ssh (§Building a manager, "On a cloud"), and the
  `coding-sandbox` template has the seam for it (`Backend`, `registerBackend`)
  — with one backend registered, xbind's own runtime.
- **Only the built-in engine can use a second sandbox** (attached sandboxes,
  `subagent_spawn {sandbox}`, `sandbox_copy`). A coding-agent CLI — which is
  what a project task runs — sees its own sandbox and nothing else: its ACP
  session is given no MCP servers and no tool that reaches another one.
- **The Mac loop is a script**: `native/ios/scripts/mac-remote.sh` mirrors
  the tree to a Mac over ssh and runs the build, the package tests, the UI
  tests (with a reverse tunnel so the simulator reaches an xbind on the Linux
  side) and pulls the results. It is a developer's tool, not xbind's; it has
  no lock, so two users of one Mac collide.
- **Scarce things are counted in two places only**: a project's task slots
  (`maxTasks`, the pump) and the LLM connector's flock semaphore. There is no
  lease, no queue for a machine, no pool, no remote executor.

## The concept

Four words, each with one meaning:

- **Helper machine** — a machine xbind does not run on, which lends
  **seats**. It has labels that say what it is (`macos`, `xcode-27`,
  `arm64`) and a count of seats (two to six on a Mac mini).
- **Seat** — one isolated place on a helper machine where one task's commands
  run: on macOS an operating-system user of its own (own home, own simulator
  set, own build caches, a port range), on Linux a user or a container.
- **Pool** — the helper machines of one kind, in the order they are used:
  the local ones first; then *overflow* members, which exist only while the
  queue is long (a cloud driver starts and stops them).
- **Lease** — a seat held by a task for a while. Taking one may wait in the
  pool's queue; it ends when the task lets go, goes idle, or ends.

**A seat is a sandbox.** That is the whole architectural choice: helper
machines are a new *backend of a sandbox manager* ("seats over ssh"), not a
new subsystem beside sandboxes. Creating the sandbox takes a lease; deleting
it gives the seat back and scrubs it. Everything that already knows
sandboxes then knows seats with no change: the contract's conformance suite,
quotas per consumer and per person, the owner's grant for creating one,
classes that say which agents may use which manager, the registry's listing,
and the `sandbox-terminal` tile — a person can open a terminal on the seat a
task is using, in the browser or over ssh, and watch.

```
 task's coding agent (Linux sandbox)
   │  hm mac run -- xcodebuild test …        one CLI in the sandbox
   ▼
 agent backend ── the task's attached helper sandbox ──► helper manager (tile)
                                                          ├─ pool "mac": mini-1 (4 seats), mini-2 (4 seats)
                                                          │     seat = macOS user xbs1…xbs4, reached by ssh
                                                          └─ overflow: a cloud driver, started when the queue is long
```

## How a task uses one

**The project says what its tasks may borrow.** A new policy key:

```jsonc
"helpers": [
  { "name": "mac", "pool": "helpers#mac",            // a manager and its pool
    "paths": ["native/ios/**", "native/spec/**"],    // offered to a task that touches these
    "maxMinutes": 30 }
]
```

The project's owner approves the policy once, as today; the task class must
allow that manager. A task that touches none of the paths is not told about
the helper at all.

**The task agent is told, and given one tool.** Its brief gains a short
`# Helpers` part ("a Mac is available for this task: `hm mac …`; taking it
may wait; give it back when you are done"), and its sandbox has one small
CLI, `hm` (a static binary; the name is a placeholder):

| | |
|---|---|
| `hm mac run -- <command>` | run it in the seat, in the task's checkout there; output streams back; the exit status is the command's |
| `hm mac sync` | make the seat's checkout equal to this one (changed files only); `--pull <path>` brings results back (screenshots, logs, an `.xcresult`) |
| `hm mac forward <port>` | the seat's `localhost:<port>` reaches this sandbox's port — how a simulator reaches the xbind the task is running |
| `hm mac status` / `release` | whether it holds the seat, for how long, who is ahead; give it back |

The first `run` or `sync` takes the lease and says so ("waiting for a Mac
seat, 2 ahead"). `run` syncs first unless told not to. The task's row in the
project shows it: "on a Mac seat (mini-1, 4 min)" or "waiting for a Mac seat".

`hm` talks to the agent backend over a socket the runtime puts in the task's
sandbox — the way the LLM connector is forwarded in (D226) — so there is no
network path from the sandbox to a helper machine and no credential in the
sandbox. The backend holds the helper as one of the task's attached
sandboxes and drives it through the contract: `run` is a stdio exec, `sync`
is tar both ways, `forward` is a new optional capability of the contract
(`listen`: the sandbox listens on a loopback port and the consumer is handed
the connections; over ssh that is `-R`). A built-in agent gets the same
things as tools instead of a CLI; a later step can offer them to coding
agents as an MCP server.

**xbin's own repository** needs a few lines: `mac-remote.sh` learns a second
transport (`XBIN_MAC_VIA=hm`: its `rsync -e` and its tunnel become `hm mac
run` and `hm mac forward`), and the project's policy names the helper for
`native/ios/**`. Then a task that changes the app's Swift can run
`native/ios/scripts/mac-remote.sh uitests XbinWorkspaceAgentDockTests`, pull
the screenshots, look at them, and say in its pull request what it saw —
which is what the two pull requests could not.

## Isolation and what a seat may touch

- **One operating-system user a seat** (`xbs1`…`xbsN`), no sudo, homes
  closed to each other. Simulators, DerivedData, package caches and the
  keychain are per user on macOS, so parallel seats do not collide. Each seat
  has a port range, as tasks have today (`TASK_PORT_*`).
- **The signing identity is out of reach.** It stays where it is (the
  `release` user, by hand, for TestFlight); no seat can read that home, and
  the helper manager never runs anything as that user. A seat can build for
  the simulator and run tests; it cannot sign or upload.
- **No credential leaves xbin.** The manager tile holds one ssh key per
  machine, which an admin installs on the machine themselves; on the machine
  that key can only become a seat user. The task's checkout arrives by sync,
  so no git token and no sign-in goes to the helper.
- **Scrub at the lease's end**: the seat user's processes are ended, its
  work directory and simulators removed. Build caches are kept per project
  *and* seat, never shared across projects (a cache one task writes and
  another trusts is how a build is poisoned), and wiped on request.
- **Network**: at first whatever the machine has — the minis already sit on
  an isolated network reached only through the manager's host. Per-seat
  egress rules (macOS `pf` can filter by user) come later, with the same
  words as a sandbox's egress.
- **Who may use it**: the manager's grant (an admin's), the class (which
  agents may use this manager), the project's policy (which tasks), and the
  manager's own quotas (how many seats a person or a project may hold at
  once).

## Capacity, queueing, overflow

- An admin sets each machine's seats. A lease takes one seat; a pool may
  mark a kind of work as taking the whole machine (a release build) — not in
  the first version.
- **The queue** is per pool: first come, first served, one seat a task,
  round-robin between projects so one busy project cannot starve another. A
  lease has a maximum (the policy's `maxMinutes`), renewed while commands
  run, and an idle limit (ten minutes with nothing running) after which the
  seat goes back by itself. A task waiting for a seat holds no project slot
  hostage beyond what it holds today, and says where it stands.
- **Overflow**: a pool may have a driver that starts a machine when the
  queue has waited longer than a threshold and stops it when it has been
  idle — the contract's cloud table is the model. Cloud Macs are billed in
  long minimums (a day on some providers), so the driver's rule is about
  money as much as about the queue: a daily ceiling, start only when the
  wait would exceed N minutes for M tasks, stop at the billing boundary.
  Linux overflow (for very parallel Linux work) is the same driver with
  hourly machines and is the easier first target.

## What gets built, in order

1. **Seats over ssh** (M) — a backend of the `coding-sandbox` template, or a
   sibling manager template if its settings grow: machines, seats, seat
   users, exec / stdio / tty / files / tar over ssh, ports as `-L`, the new
   `listen` as `-R`; an admin page (machines, seats, who holds what, health);
   the conformance suite against a Linux ssh target in CI and against a Mac
   by hand. Useful alone: a person gets terminals on seats through
   `sandbox-terminal`.
2. **Leases and the queue** (M) — create waits instead of answering "limit",
   with a position; idle and maximum times; scrub; the per-project
   round-robin.
3. **Projects and the `hm` bridge** (L) — the policy's `helpers`, the
   `# Helpers` part of the brief, the socket into the task's sandbox, `hm`,
   the task row's words. The first thing a task agent can use.
4. **xbin's repository adopts it** (S) — `mac-remote.sh`'s second transport,
   the policy, a paragraph in native/AGENTS.md; a real task proves it.
5. **Later** — a task that runs *on* a seat (a coding agent on macOS, for
   work that is all iOS); the overflow driver; per-seat egress; a seat kind
   with a GPU.

Steps 1–4 are the proposal; 5 is a list of what it leaves room for.

## What was weighed and not chosen

- **Leases only, the sandbox reaches the Mac itself** (a short-lived ssh key
  and a network class to the machine's port 22). Least code, and
  `mac-remote.sh` runs unchanged. But a task's sandbox then holds a
  credential and a path onto the machine's network, nothing is mediated or
  recorded by xbin, and none of what sandboxes already have (quotas, the
  terminal, the listing, classes) applies. A fair stopgap; a poor foundation.
- **The CI runner as the helper** (push a branch, `ios.yml` runs on the
  mini, the result comes back through the CI watch). It exists and needs
  nothing. It is how the two pull requests were green and unverified: the
  loop is minutes long, runs everything or nothing, shows no screen, and
  cannot run the UI tests against the task's own xbind. It stays as the
  gate; a helper is for working.
- **A tools tile for the Mac** (an MCP server with `build`, `test`,
  `screenshot`). Narrow verbs are pleasant, and a coding agent gets no MCP
  servers today, so this needs the same bridge. It can sit on top of seats
  later; it is not a way to run a repository's own scripts.
- **A new subsystem beside sandboxes** (machines, seats and leases as
  xbind's own). Twice the surface for what the contract already carries.

## Decisions this needs

1. **A seat is an operating-system user** on the Mac (the proposal), which
   means an admin creates N users a machine once — or one user and a
   directory a lease, which is less to set up and lets simulators collide.
2. **Tasks borrow a helper** (steps 1–4) before **tasks run on one** (later).
3. **Approval**: the project's policy names the helper once (the proposal) —
   or every first use by a task asks its person.
4. **Where it lives**: a backend inside `coding-sandbox`, or a template of
   its own ("helper machines") with its own admin page.
5. **Defaults**: lease 30 minutes, idle 10, at most one seat a task, and how
   many seats a project may hold at once.
6. **Overflow**: wanted for Macs at all, given a day's minimum billing — or
   only for Linux work — and the daily ceiling.
7. **The network of a seat** in the first version: what the machine has, or
   closed but for the forward to the task's sandbox.
