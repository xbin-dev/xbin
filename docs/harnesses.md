# Coding agents' versions

The coding agents xbind runs in terminals and agent sessions — Claude
Code, Codex, Gemini CLI and OpenCode — come with the base image, at the
versions of the xbin release that installed it. A workspace admin can
bring each one up to its latest version without waiting for an xbin
release, and go back with one click (D339). The routes are in
[protocol/harnesses.md](protocol/harnesses.md).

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
  The admin section edits it with one switch per coding agent.

Each person can also hide a coding agent from what they are offered
(their own settings, `agent/prefs`): that changes what their launchers
show, nothing else.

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
