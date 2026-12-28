# Coding agents' versions

The coding agents xbind runs in terminals and agent sessions — Claude
Code, Codex, Gemini CLI and OpenCode — come with the base image, at the
versions of the xbin release that installed it. A workspace admin can
bring each one up to its latest version without waiting for an xbin
release, and go back with one click (D339). The routes are in
[protocol/harnesses.md](protocol/harnesses.md).

**xbin Agent** (D342) is the fifth, and the one a session starts by
default wherever it can run: xbin's own agent, the workspace agent's build
started as a tile's coding agent. It is part of xbin — xbind binds its own
build into the session's sandbox, so its version is xbind's and it updates
when xbin does — and it runs on the workspace's language models (the LLM
connector) only, with no sign-in of any kind. Its row here says **Part of
xbin** and has nothing to install or go back to; its **Shown** switch
works like every row's.

## What an admin does

Everything here is a workspace admin's, in their own session: the
settings window (Workspace, Coding agents), the admin console, or `bx`
signed in as them (`bx harness` on the host, with the owner token or a
device login — not in a tile terminal, whose token is the tile's).

- **See what runs.** Per coding agent: the version built into the base
  image, what new sessions run (built in, or a release installed here),
  the latest version and whether an update would bring anything up to
  date — new sessions, or only sandboxes still on an older image
  (`olderImages`, below). `bx harness list`.
- **Check now.** Looks every coding agent's latest version up. Opening the
  section also checks, when the last check is over 6 hours old.
  `bx harness check`.
- **Update.** Installs the latest version of one coding agent and, once
  it passed its check, switches new sessions to it. Sessions already
  running keep what they started with. One install runs at a time; an
  install takes up to 15 minutes. `bx harness update claude`.
- **Use built-in, use previous.** Switches back without downloading
  anything: to the image's own version, or to a release kept here (the
  one before the current one stays, so going back is always one click).
  `bx harness use claude builtin`, `bx harness use claude r1765800000`.
- **Auto-update.** Off by default. On, xbind checks once a day and installs
  and switches to each new version by itself, after its check — only for
  the coding agents the workspace shows (one switched off is still
  checked, never installed by itself; Update still installs it). A version
  that failed is not tried again by itself (Update tries it again), and a
  failure raises one alert for the admins until one of them dismisses it.
  `bx harness auto on`, or `bx settings set harness-auto-update on`.
- **Shown workspace-wide.** Which coding agents people are offered is the
  workspace's bound on harnesses (`GET/PUT /api/xbin/agents/policy`,
  `harnesses`): one left out is not offered, and its sessions are refused.
  The admin section edits it with one switch per coding agent. A list an
  admin (or an org's) wrote before a coding agent existed made no choice
  about it, so it shows the new one — xbin Agent is shown in a workspace
  whose list predates it — until someone switches it off; a list that
  shows nothing stays so.

Each person can also hide a coding agent from what they are offered
(their own settings, `agent/prefs`): that changes what their launchers
show, nothing else ([below](#your-coding-agents)).

## The section, as an admin uses it

Settings → Workspace → **Coding agents** (the navigation counts the coding
agents with an update, and marks it when one failed), or the admin
console's workspace → **coding agents** tab — the same element:

- **The first row**: the **Auto-update** switch, what it does (and that,
  off, xbin asks the registries only when an admin opens this section or
  presses Check now), **Check now**, and when everything was last checked.
- **Model requests of agent sessions** (D354), where the LLM connector
  says it: **Keep for Diagnose context**, on by default — each coding
  agent's model requests through the connector kept with its session, for
  that session's person alone (no admin reads them), deleted with it.
  Off: nobody's is kept from then on. The connector's `sessions.keep`
  ([llm.md](llm.md#what-is-kept-of-an-agent-sessions-calls)); where the
  host's file sets it, shown with **Set by your host** and not changeable.
- **One table, a coding agent a line**:

  | Column | |
  |---|---|
  | Shown | the workspace's bound: off, nobody is offered it and its sessions are refused. The row dims and says "Not shown", and stays updatable. Switching the last one off is allowed, and the section says what it means |
  | Coding agent | its name |
  | In use | what a new session on the current image runs: the CLI's version, and **Built in** or **Updated** with the day — for xbin Agent, xbind's version and **Part of xbin** |
  | Latest | the last check's version, or "unknown" (the state says why: **Not checked yet**, **Couldn't check**) |
  | State | one of: **Update**; **Up to date**; **Updates with xbin** (xbin Agent: its Latest says "with xbin"); the working mark with **Installing 2.1.350**, **Checking 2.1.350** (its check in a sandbox with no network) or **Checking for updates**; **Failed** and **Try again**; **Up to date here** and **Update N older images**, when this image already runs the latest and only sandboxes still on older images would get it |

  Under a row, a line where a sentence is needed for that row alone: why
  an install failed, why the last check couldn't read the registry,
  xbind's refusal (one install at a time: the other Update buttons say who
  is being installed). What **Up to date here** means — the current image
  runs the latest, and Update installs it for the sandboxes still on older
  images — is said once, over the table, however many rows it is true of
  (with the number of older images when they share one).
- **A row opens** (its chevron, Enter) to its versions in one table: the
  image's own, each kept release and the latest, a column per package (the
  CLI, then its ACP adapter), when each was installed and stopped being
  used, with **Use built-in**, **Use previous** and **Use** — no download.
  A release still in force for sandboxes on older images while the
  current image runs its own version is marked **Older images**, and the
  line under the table says so. It also says what a release takes on disk
  (the table below).
- **Unavailable** (no isolation, no `bx`, an unreadable `state.json`, a
  mirror variable that isn't a URL): the reason, and the Shown switches
  alone — they are the workspace's bound, which holds either way.

## Your coding agents

Settings → You → **Coding agents**, for every person: one table, a coding
agent the workspace shows a line —

| Column | |
|---|---|
| Coding agent | its name; **Hidden from you** when you switched it off |
| Version | what a new session of it runs (shown where xbind knows it) |
| Sign-in | how it signs in for you: **ChatGPT, signed in in your home** / **Signed in in your home** (the coding agent's own login in your home, as a session last found it — Codex's comes before a saved key; its row has **Sign out**, which runs `codex logout` in a session of yours), **Saved:** your default saved sign-in, **Sign in again** (refused or expired), **LLM connector** (the workspace's serves it), **Needs a sign-in**, **No saved sign-in**, or **Signs in on each tile** (xbind keeps none for it); for xbin Agent, **Workspace models** — or **Not available** with why (no model connected, or none you may use) |
| Default | the one a new agent session starts with (one radio group; the launcher's last pick also sets it). While you have picked none, it shows the one xbind starts: xbin Agent where it can run for you, else the first the workspace offers you |
| Shown to me | off: your launchers leave it out — the tile window's start screen and **+** menu fold it under **Hidden by you**, the Agent tab names it on a line under its picker, the workspace agent's Preferences and approvals list it under **Hidden by you** — and it can't be your default (hiding the default clears it). Starting it still works; a session running on it goes on |

A row opens to what a new session of it starts with — **Mode** (its
modes; a mode that skips every check is never a default, you pick it in a
session), **Model**, **Runs on** (where both your sign-in and the
workspace's LLM connector can serve it), and the settings kept from your
sessions (effort, reasoning…), each back to the agent's own default in one
step — and its **saved sign-ins**: Make default, Rename, Remove, Add a
sign-in ([agent-signins.md](agent-signins.md)). The coding agents the
workspace switched off are listed last, dimmed, with why.

## Workflows

Under the table, **Let xbin Agent run workflows** (D411) is xbin Agent's
own switch, on by default. A workflow is a script xbin Agent writes for a
large task: it starts many agents of xbin Agent's own, in phases, and
combines their answers — at most 200 a workflow, 8 of them at once. Its card
in the conversation shows every agent, what it does and what it costs, and
Stop ends all of them.

What the agents of one workflow spend together (tokens of output and
uncached input) has no limit unless you set one (D418). **Warn past**, 3
million until you change it, marks the workflow on its card as a **large
workflow**; it goes on. **Stop past** is a limit: past it the workflow starts
no more agents, those at work finish, and what was answered is kept. The
agent can go on from there with `resume`. Both hold for workflows started
from then on, in a tile for sessions started from then on.

Off, the `workflow` tool isn't offered; its sub-agents
and forks are. The same switch is for your workspace agent. It is
`workflows` in your agent preferences, the figures `workflowTokens` (`GET/PUT /agent/prefs`:
[protocol/agents.md](/docs/protocol/agents.md#agent-preferences)).

## Sub-agents

Below it, **Let xbin Agent start other coding agents** (D345) —
off by default, one click to switch on — lets xbin Agent, in the sessions
you open, start the other coding agents as sub-agents: sessions of their
own on the same tile, for you ([agent-tools.md](agent-tools.md#sub-agents-agent_spawn-agent_message-agent_status-agent_cancel)).
Beside it, a line per coding agent you are shown says what its
sub-agents run on, chosen there and then:

| | |
|---|---|
| **Workspace models** | the workspace's LLM connector (the default) — where it can serve that coding agent for you; else the sub-agent doesn't start, and xbin Agent is told why |
| **My sign-in** | your saved sign-in for it — only where xbin Agent was opened by you yourself (not by your workspace agent or a schedule) and a session of yours of that coding agent there would get it ([agent-signins.md](agent-signins.md#sub-agents-of-xbin-agent)); otherwise the workspace's models, where they serve |

xbin Agent's own line says **Workspace models**: it has no sign-in. A line
says when the choice can't hold (no saved sign-in, models that can't
serve it). **Default** is the coding agent a sub-agent starts on when
xbin Agent names none; **The first that can run** (the default) takes the
catalog's order, xbin Agent last, never one you hid. Switching sub-agents
off, or choosing Workspace models for a coding agent, ends the sub-agents
running on your sign-in. The workspace's admins can switch sub-agents off
for everyone (the workspace's agent rules, `sub-agents`); your switch then
shows off, with why.

The same is `subagents` in your agent preferences (`GET/PUT
/agent/prefs`: [protocol/agents.md](/docs/protocol/agents.md#agent-preferences)).

xbin Agent's **own** sub-agents and forks (D409, D410) are another thing and
need no switch: helpers inside its session, on its model, shown under the
call that started them ([agent-tools.md](agent-tools.md#xbin-agents-own-sub-agents-forks-and-workflows)).

## Keeping your sessions' model requests

Below it, **Keep my agent sessions' model requests for Diagnose context**
(D354) — on by default: what Codex, OpenCode and the other coding agents
on the workspace's models send their model is kept with each session,
exactly as sent, sealed, for you alone — no admin reads it — and deleted
with the session ([llm.md](llm.md#what-is-kept-of-an-agent-sessions-calls)).
xbin Agent keeps its own. Switched off, a session you start keeps nothing,
your running ones stop keeping, and the settings offer, in one click, to
delete what was kept (**Delete them**; **Keep them** leaves it). Where the
workspace keeps none (Settings → Workspace → **Coding agents**: **Model
requests of agent sessions**, or `bx llm sessions keep=off`), your switch
shows off, with why. The same is `keepRequests` in your agent preferences.

## Older images after an xbin upgrade

Each sandbox runs, per coding agent, the newer of its own image's version
and the release installed here. After an xbin upgrade not every sandbox
moves to the new image: a tile sandbox (the agent template's coding
sandboxes among them) stays on the image it was built on until it is
reset or rebased, and a terminal does while the workspace setting base
auto-update is off. Such a sandbox keeps getting the release when its own
image is older; one on the new image runs that image's version when it is
the newer one.

- A release stays in force while any kept older image needs it, even when
  the new image already carries its version: the section then says "built
  in" for new sessions, and the release is still listed as the active one.
  It goes back to built in by itself once no image in use needs it — the
  boot after the last sandbox on an older image moved or went releases
  that image.
- When the new image already runs the latest but an older one a sandbox
  still uses doesn't, the section offers the update for those sandboxes
  (`updateScope: "olderImages"`, with how many images are behind in
  `olderImages`); auto-update installs it too.

## What happens to a new version

1. **It is installed in a sandbox**: over the current base image, with
   internet egress through xbind's relay (public addresses only),
   15 minutes and 2 GiB at most. npm packages are installed by the base's
   `bun` (or `npm install --prefix` where the base has no working bun)
   with every dependency's install scripts off; OpenCode's release
   tarball is checked against the sha256 digest GitHub's API gives for it.
   The package managers' caches are on disk next to the release and are
   removed before the install ends (a cache in memory would cost a small
   host a gigabyte); where xbind's cgroup is delegated (the installer's
   systemd unit, `Delegate=yes`) the install is capped at 1 GiB of memory.
2. **It is checked in a sandbox with no network**: one of the first lines
   every program it holds answers to `--version` must hold the version
   asked for, and the coding agent's ACP adapter must answer `initialize`.
   A release that fails is removed, and the reason is shown.
3. **Only then** is it the one new sessions run. Nothing in any sandbox can
   write it: every terminal, agent session, guided sign-in and tile
   sandbox sees the store read-only at `/opt/xbin/harness`, with the
   active releases first on its `PATH`.

A release that is neither active nor the one before it is removed 72
hours after it stopped being used, once no running sandbox still holds
it. Which sandboxes hold one is known while xbind runs: after a restart
the 72 hours alone protect a release that a long-lived sandbox (a tile
sandbox running for days) still runs — keep that in mind before two
updates in a row followed by a restart.

What to expect, measured on 2026-12-15 (each harness's latest from the
registries, a fast machine and link; a small host takes longer, mostly
downloading):

| Coding agent | Release on disk | Install, check and switch | Install's processes, peak memory |
|---|---|---|---|
| Claude Code (claude-agent-acp 0.117.1, Claude Code 2.1.347) | 1.3 GiB | 3 s | 270 MiB |
| Codex (codex-acp 2.15.0, codex 0.177.4) | 418 MiB | 2 s | 250 MiB |
| Gemini CLI 0.73.0 | 100 MiB | 3 s | 75 MiB |
| OpenCode 2.5.1 | 262 MiB | 3 s | 26 MiB |

Disk: a release, the one before it and, for 72 hours, any retired one —
Claude Code's two releases alone take about 2.6 GiB. While an install
runs, its package manager's cache sits beside the release (Claude Code's:
1.2 GiB), so allow up to twice the release's size until it ends.

## What leaves the host, and when

xbind contacts, over HTTPS:

| When | Who asks | Host |
|---|---|---|
| a check (an admin opened the section after 6 hours, "Check now", daily with auto-update on) | xbind itself: one GET per package, at most 1 MiB and 20 s each, a redirect to another host refused | `registry.npmjs.org` (`/<package>/latest`), `api.github.com` (`/repos/anomalyco/opencode/releases/latest`) |
| an install (an admin's Update, or auto-update) | the install sandbox, through the relay | `registry.npmjs.org` and the registry's package downloads; `github.com` and the host its release downloads redirect to (OpenCode) |

What is sent is the package names and versions, and a generic client name
(`xbind`); nothing of the workspace. **With auto-update off, nothing is
sent on xbind's own schedule**: only an admin's action, or an admin
opening the section, looks anything up. Without isolation nothing is sent
at all.

For a mirror, `XBIN_HARNESS_NPM_REGISTRY` replaces the npm registry (both
for the check and the install) and `XBIN_HARNESS_GITHUB_API` GitHub's API
(OpenCode's tarball still comes from `github.com`). Either must be an
http(s) URL, or the section reads unavailable and names the variable
([config.md](config.md)).

## Where it is kept

`XBIN_HARNESS_DIR` (`--harness-dir`); `deploy/install.sh` sets it to
`$PREFIX/harnesses`, beside the base image and off the workspace's
filesystem. Unset, it is `<workspace>/.xbin/harness`. Inside: `state.json`
(xbind's record: what is active, what was found, what failed),
`store/<coding agent>/<release>/` (the releases) and `staging/` (an
install under way; whatever a stop left there is removed at the next
start). Removing the directory while xbind is stopped puts every coding
agent back to built in.

## Without isolation

A workspace that runs without `--isolate` runs its coding agents on the
host, with the host's own programs: the section says it is unavailable
and why, and nothing else changes.

## When something is wrong

- *Unavailable* — the reason is in the section (`bx harness list`): no
  isolation, xbind found no `bx` at start, a mirror variable that isn't a
  URL, or a `state.json` that can't be read (fix or remove it; every
  coding agent runs built in meanwhile).
- *Failed* — the reason says which step: the install (what the package
  manager printed last), the size, a program's `--version` answer, or the
  adapter's `initialize`. "Update" tries again; "use built-in" is always
  there.
- The base image says no versions (an image from before its version
  manifest): every newer version reads as an update, and nothing goes
  back to built in after an upgrade by itself.
