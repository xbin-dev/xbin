# Protocol: coding agents' versions

The coding agents xbind runs — `claude` (Claude Code), `codex`, `gemini`
(Gemini CLI) and `opencode`, the ids of
[`GET /api/xbin/agent/providers`](agents.md) — come with the base image.
A workspace admin can install newer versions at runtime, and switch back
(D339; what an admin does and what leaves the host:
[harnesses.md](../harnesses.md)). A *release* is one install of a coding
agent's packages, made by a sandbox, checked by another and never changed
afterwards; new sessions run the active release, sessions already running
keep what they started with. "Built in" — the image's own — is always
there to go back to.

Every route here is a **workspace admin's, in their own session**: a
cookie, a device, the root token, or the admin console's frame driven by
an admin. A person who isn't a workspace admin (an org's admin included),
a tile's credentials, a terminal's or agent session's token (`bx` in a
tile terminal), view-as and a person's workspace agent get 403. Call them
with the session (the page's own `fetch`, not a frame token). The
alert's dismissal also takes the shell an admin drives.

```
GET    /agent/harnesses                 admin. every coding agent's built-in, active and latest versions, its state, its kept releases
POST   /agent/harnesses/check           admin. look every coding agent's latest version up now → the view
POST   /agent/harnesses/<id>/update     admin. install <id>'s latest and switch to it (202; 409 while an install runs)
POST   /agent/harnesses/<id>/use        admin. {"release": "builtin" | "<release id>"}: switch, no download
POST   /agent/harnesses/alert/dismiss   admin, or the shell an admin drives. end the alert of a failed auto-update
```

## `GET /api/xbin/agent/harnesses`

```
{ available,            // false: managed versions don't work here — every coding agent runs built in
  reason,               // why not: no isolation (xbind --isolate), no bx, an unreadable
                        //  state.json, a mirror variable that isn't a URL ("" when available)
  autoUpdate,           // the workspace setting harnessAutoUpdate
  checkedAt,            // the last check of every coding agent (RFC 3339; "" never)
  busy,                 // the coding agent being installed ("" none): one install at a time
  harnesses: [{
    id, name,           // claude, "Claude Code"
    shown,              // the workspace's bound allows it (GET/PUT /agents/policy, harnesses):
                        //  a harness left out is not offered and its sessions are refused
    builtin: { packages: [{ name, version }] },
                        // the base image's versions ("" where the base doesn't say:
                        //  an image from before the manifest — every newer version is an update)
    active:  { source,  // builtin | managed — what a new session runs
               release, installedAt,          // a managed release's id and time ("" built in)
               packages: [{ name, version }] },
    latest:  { packages: [{ name, version }], checkedAt,
               error }, // why the last check couldn't read it (packages: the last known)
    update,             // latest holds a newer version than what runs
    state,              // idle | checking | installing | verifying | failed
    error,              // state failed: the install's reason, in words
    releases: [{ id, packages, installedAt,
                 retiredAt,                   // when it stopped being active ("" while active)
                 active?,                     // what runs now
                 previous? }] }] }            // the one "use previous" means (newest first)
```

The packages of each coding agent, in order (an adapter, then its CLI —
`GET /agent/providers`' `version` is the CLI's):

| id | packages | programs |
|---|---|---|
| claude | npm `@agentclientprotocol/claude-agent-acp`, npm `@anthropic-ai/claude-code` | `claude-agent-acp`, `claude` |
| codex | npm `@agentclientprotocol/codex-acp`, npm `@openai/codex` | `codex-acp`, `codex` |
| gemini | npm `@google/gemini-cli` | `gemini` |
| opencode | GitHub release `anomalyco/opencode` (`opencode-linux-x64-baseline.tar.gz`, `opencode-linux-arm64.tar.gz`) | `opencode` |

Opening it — a GET — checks again in the background when the last check
is over 6 hours old; `?peek=1` reads the same answer without counting as
opening it, so it starts no check (the settings window's navigation badge
reads it so: showing the window is no visit to the section, D340). Release
ids are `r<unix seconds>`; times are RFC 3339.

## Checking, updating, switching

- **`POST …/check`** — xbind's own HTTPS GETs, at most 1 MiB and 20 s
  each: `https://registry.npmjs.org/<package>/latest` and
  `https://api.github.com/repos/anomalyco/opencode/releases/latest` (or
  the mirrors `XBIN_HARNESS_NPM_REGISTRY`, `XBIN_HARNESS_GITHUB_API`; a
  redirect to another host is refused). A version that isn't
  `x.y.z[-pre]` (`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`) is refused:
  that harness's `latest.error` says so. With auto-update on, what it finds
  is then installed, one at a time — except versions that failed before.
  → the view; 503 unavailable.
- **`POST …/<id>/update`** — 202 and the view; the rest happens in the
  background, announced by the `harnesses` event at each step: the
  packages looked up again, installed (state `installing`) by a sandbox
  over the base image with internet egress through the relay — npm
  packages by the base's `bun` with dependency install scripts off
  (`npm install --prefix --ignore-scripts` without a working bun),
  OpenCode's tarball checked against GitHub's sha256 digest when it gives
  one; 15 minutes and 2 GiB at most — then checked (state `verifying`) by
  a sandbox with **no network**: every program answers `--version` with
  the version asked for and the adapter answers ACP `initialize` with
  protocol version 1. Only then is it the active release. A release that
  fails is removed: state `failed`, its reason in `error`; its versions
  are not tried again by auto-update, while an admin's update tries them
  again. Updating to what already runs installs nothing. 404 no such coding
  agent; 409 an install runs; 503 unavailable.
- **`POST …/<id>/use`** `{"release": "builtin" | "<id>"}` — "use built-in"
  or "use previous" (or any kept release): no download, new sessions from
  now. → the view; 400 no release named; 404 no such coding agent or
  release; 409 that coding agent is being installed; 503 unavailable.
- **After an xbin upgrade** a release the new base image carries versions
  at least as new as (every package) goes back to built in by itself: an
  instance never stays on an older coding agent than its image has.
- **Kept**: each coding agent's active release and the one before it;
  another is removed once it has been retired for 72 hours and no live
  sandbox this xbind started holds it.

## The alert and the event

While an automatic update failed and no admin dismissed it, `GET
/api/xbin/alerts` carries one alert for admins and the shell an admin
drives: `{level: "warn", kind: "harness-update", message, dismiss:
"/agent/harnesses/alert/dismiss"}`, naming each coding agent and its
reason. `POST …/alert/dismiss` → `{dismissed}` (whether there was one);
a good install of a coding agent ends its part by itself.

The `harnesses` event (`/ws/events`, workspace admins' own sockets, data
`{}`) says only that the view changed: read `GET /agent/harnesses` again.

## In sessions

Every terminal, agent session, guided sign-in and tile sandbox gets the
store read-only at `/opt/xbin/harness` — always, even empty — and its
`PATH` with each active release's `bin/` before the base's
(`/opt/xbin/harness/<id>/<release>/bin`); a tile sandbox definition's or
command's own `PATH` still wins. Nothing in a sandbox can write the store,
and it is not among the directories a coding agent is told it may reach.
Without isolation there is no store: sessions are exactly as before.
