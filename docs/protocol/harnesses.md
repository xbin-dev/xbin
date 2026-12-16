# Protocol: coding agents' versions

The coding agents xbind runs — `claude` (Claude Code), `codex`, `gemini`
(Gemini CLI) and `opencode`, the ids of
[`GET /api/xbin/agent/providers`](agents.md) — come with the base image.
A workspace admin can install newer versions at runtime, and switch back
(D339; what an admin does and what leaves the host:
[harnesses.md](../harnesses.md)). A *release* is one install of a coding
agent's packages, made by a sandbox, checked by another and never changed
afterwards. "Built in" — the image's own — is always there to go back to.

**Each sandbox runs, per coding agent, the newer of its own image's
version and the active release.** A tile sandbox stays on the base image
it was built on, and a terminal does while base auto-update is off, so
after an xbin upgrade the images in use differ: the release goes on a
sandbox's `PATH` unless that sandbox's image carries every package of it
at least as new (an image from before the version manifest carries
nothing). New sessions take the release active when they start; sessions
already running keep what they started with.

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
  harnesses: [{        // what a NEW session on the CURRENT image runs, and what an install would change
    id, name,           // claude, "Claude Code"
    partOf?,            // "xbin": a coding agent whose version is xbind's own (xbin Agent,
                        //  D342) — first in the list; its one package is xbind at the
                        //  running version (builtin and active alike, active.source
                        //  "xbind"), latest and releases are empty, update false, state
                        //  idle, and update and use answer 409. Shown works as for any
    shown,              // the workspace's bound allows it (GET/PUT /agents/policy, harnesses):
                        //  a harness left out is not offered and its sessions are refused
    builtin: { packages: [{ name, version }] },
                        // the base image's versions ("" where the base doesn't say:
                        //  an image from before the manifest — every newer version is an update)
    active:  { source,  // builtin | managed (| xbind: partOf) — what a new session on the current image runs:
                        //  builtin also while a release is kept active for older images
                        //  this image carries it for (releases[].active says which)
               release, installedAt,          // a managed release's id and time ("" built in)
               packages: [{ name, version }] },
    latest:  { packages: [{ name, version }], checkedAt,
               error }, // why the last check couldn't read it (packages: the last known)
    update,             // updateScope != "": an install would bring an image in use up to date
    state,              // idle | checking | installing | verifying | failed
    error,              // state failed: the install's reason, in words
    releases: [{ id, packages, installedAt,
                 retiredAt,                   // when it stopped being active ("" while active)
                 active?,                     // the active release (sessions on images that
                                              //  don't carry it run it)
                 previous? }],                // the one "use previous" means (newest first)
    olderImages,        // kept older images (sandboxes still on an earlier xbin's image)
                        //  that don't carry what the current image's sessions run; 0 none
    updateScope }] }    // "" | "all": latest is newer than what the current image runs |
                        //  "olderImages": the current image runs it already, kept older
                        //  images get it neither built in nor from the active release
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
  is then installed, one at a time, wherever `update` is true (the
  older-images case included) — for the coding agents the workspace shows
  (`shown`), and except versions that failed before. → the view; 503
  unavailable.
- **`POST …/<id>/update`** — 202 and the view; the rest happens in the
  background, announced by the `harnesses` event at each step: the
  packages looked up again, installed (state `installing`) by a sandbox
  over the base image with internet egress through the relay — npm
  packages by the base's `bun` with dependency install scripts off
  (`npm install --prefix --ignore-scripts` without a working bun),
  OpenCode's tarball checked against GitHub's sha256 digest when it gives
  one; the package managers' caches on disk inside the release, removed
  before it ends; 15 minutes and 2 GiB at most, and 1 GiB of memory where
  xbind's cgroup is delegated — then checked (state `verifying`) by a
  sandbox with **no network**: one of the first lines every program
  answers to `--version` holds the version asked for as a word, and the
  adapter answers ACP `initialize` with protocol version 1. Only then is
  it the active release. A release that
  fails is removed: state `failed`, its reason in `error`; its versions
  are not tried again by auto-update, while an admin's update tries them
  again. Updating to what every image in use already runs installs
  nothing. 404 no such coding agent; 409 an install runs, or a coding
  agent that is part of xbin (`partOf`: it updates with xbin); 503
  unavailable.
- **`POST …/<id>/use`** `{"release": "builtin" | "<id>"}` — "use built-in"
  or "use previous" (or any kept release): no download, new sessions from
  now. → the view; 400 no release named; 404 no such coding agent or
  release; 409 that coding agent is being installed, or is part of xbin;
  503 unavailable.
- **After an xbin upgrade** the active release stays active while a kept
  older image (one a tile sandbox or a terminal layer still pins) doesn't
  carry it; the view then says built in for the current image. Once the
  current image and every kept one carry it at least as new — the boot
  after the last sandbox on an older image moved or went releases that
  image — it goes back to built in by itself (kept as the previous one).
- **Kept**: each coding agent's active release and the one before it;
  another is removed once it has been retired for 72 hours and no live
  sandbox this xbind started holds it. Holds live in memory: after a
  restart the 72 hours alone protect a release a long-lived sandbox still
  runs.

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
`PATH` with the `bin/` of each active release its own image doesn't carry
before the base's (`/opt/xbin/harness/<id>/<release>/bin`); a tile sandbox
definition's or command's own `PATH` still wins. A tile sandbox's commands
take that `PATH` as each starts; a guided sign-in runs on the current
image. Nothing in a sandbox can write the store,
and it is not among the directories a coding agent is told it may reach.
Without isolation there is no store: sessions are exactly as before.
