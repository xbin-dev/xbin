# Isolation: sandboxes, terminals, and the dev layer

xbin runs on two planes, and **both** are sandboxed with a default-deny
posture — you get your own code, your granted state, and nothing else until
something is explicitly wired:

- **The runtime plane** — a component's **backend**, a least-privileged tenant.
- **The owner/editing plane** — **terminals**, where you (or an agent) edit code.

The mechanism is Linux namespaces over an overlay rootfs (design records
`isolation` / `runtime` in the xbin repo); this page is the builder-facing
summary of what that means for you.

## The backend sandbox (runtime plane)

A running backend sees a minimal, purpose-built filesystem:

| Mount | Access | What it is |
|-------|--------|------------|
| base rootfs | read-only | Go / node / python toolchains + core tools |
| env layer | read-only | your `setup` deps, prebuilt into an overlay lower |
| your component dir | **read-only** | your source (editing is the editing plane's job: a terminal, or a person in the tile window's editor) — for a pinned tile deployment, its checkpoint instead, at the same path (§Pinned backends and tile deployments) |
| granted resource dirs | **read-write** | `filesystem`/`sqlite` resources you were granted — for a tile deployment other than `main`, its own data, at the same paths |

It does **not** see other components' source, other elements' vaults, the
workspace `home/`, `data/`, `.xbin/`, or the host — they simply aren't
mounted. Its own source is read-only at runtime, so **persist state only in a
resource dir**; anything you write elsewhere lands in a throwaway overlay and is
gone on the next restart ([resources.md](/docs/resources.md)).

**When xbind stops** — `systemctl stop` or `restart`, an upgrade, a
reboot — your backend gets SIGTERM from xbind and 5 s to finish what it
holds and save, and its whole filesystem stays as it was until it has
exited: its root and its resource dirs, encrypted or not. Then xbind ends
the rest in order (tile sandboxes and VMs synced, terminals hung up, homes,
volumes) and exits. The servers under a sandbox — the FUSE server of its
`/` (fuse-overlayfs) and of an encrypted resource (gocryptfs) — ignore the
service manager's stop signal: xbind ends them, after the sandboxes that
use them. (Through v0.3.88 a stop sent SIGTERM to every process of xbind's
at the same instant, those servers included: a backend's `/` was gone
within a few milliseconds of its stop signal — a file it had not read yet,
a write outside its resource dirs, failed with "transport endpoint is not
connected" — and an encrypted resource xbind itself had a file of open at
that moment, a backup reading it, went with its server. D274.)

**Every mount is of the directory xbind named, never of where a link
leads** (D257). A tile's directory — and anything in it: a directory a
session opens in, a tile nested in another tile, a file inside a resource —
is its writers' to rename and replace at any moment, so a look at such a
path says nothing about what is there when the sandbox is built. xbind
therefore mounts it from the workspace root (or the resource's own mount),
opening one path component at a time and following no symlink: what a
backend, a `setup` script, a build, a terminal, a coding-agent session or a
tile sandbox is shown at a tile's path is what that path reaches through
real directories. A symlink anywhere on the way — put there before the
start, or swapped in while it runs — fails the start with the path named
(`bind sub <path>: a symlink is in the way`); nothing of the link's target
is mounted. A symlink *inside* your tile that your own code follows is
untouched: it resolves inside the sandbox, where only your mounts exist.
What a tile cannot do is make xbind mount another tile, another person's
home, or xbind's own `data/` and `.xbin/` at its path.

**A resource is mounted as what xbind knows it to be, and only while it is
there.** A `filesystem` or `sqlite` resource reaches your backend as its
decrypted view, mounted read-write at the path in `XBIN_RES_<NAME>` (for
sqlite, the `.sqlite` file's path in that view). xbind does not look at
the disk to decide what such a path is, and mounts nothing else your
environment names: only resources of your tile's own scope. A view that is
not mounted when your backend starts — the vault was just sealed, a data
operation is under way — fails that start with the reason; its parent
directory, which holds the scope's other resources, is never mounted in
its place.

**Of xbind's run directory a backend has its own instance directory and
the gateway socket — nothing else**, wherever the run directory is (a
tmpfs runtime directory, or `<workspace>/.xbin/run` on a host that has
none). Your backend listens on `$XBIN_SOCKET` in that instance directory
and xbind reaches it there: it opens the socket beneath the run directory
without following a link and, under `--isolate`, connects only to a
listener made by a process of that generation's own sandbox. The two rules
are one: no backend can reach another backend's socket past xbind — where
the identity headers xbind sets for a caller would be believed from anyone
— because that socket is not in its sandbox; and none can put its own
socket, or a link, where xbind looks for another's, because it writes only
its own instance directory. xbind's other sockets there (the LLM-only
listener, ingress forward doors) are in no sandbox at all: a sandbox that
may use one reaches it at its gateway address, through a relay xbind runs.

Two things always work regardless of the network:

- **The gateway.** Reaching xbind and calling other components (subject to your
  grants) goes over the gateway unix socket in env as `XBIN_GATEWAY` — that is
  not IP egress and is never blocked.
- **Nothing else, by default.** A backend has **no IP egress** until the owner
  binds its `net` interface (see **Network egress** below).

### Kernel interfaces closed to a backend

Many of the kernel's holes of the last years were in three of its interfaces, or
were reached through them, and a server needs none of the three. **The kernel's
ciphers (`AF_ALG`) are refused from this release on, io_uring and user namespaces
from the next one.**

| What a program asks for | It is told | When |
|---|---|---|
| the kernel's ciphers: `socket(AF_ALG, …)` | `EAFNOSUPPORT`, as by a kernel without them | now |
| a key for such a socket: `setsockopt(…, SOL_ALG, …)` | `ENOPROTOOPT` | now |
| io_uring (`io_uring_setup`, `io_uring_enter`, `io_uring_register`) | `ENOSYS`, as by a kernel without it | from the next release |
| a user namespace of its own: `clone` or `unshare` with `CLONE_NEWUSER` | `EPERM`, as on a system that doesn't allow them | from the next release |
| `clone3`, whose flags can't be looked at | `ENOSYS`; the C library then uses `clone` | from the next release |

A tile with `cap:net-admin` or `cap:containers` keeps all of them, and so does a
backend in a VM ([VM sandboxes](#vm-sandboxes--a-kernel-of-your-own-d89)),
whose kernel is its own. Terminals, agent sessions and tile sandboxes have
their own rules ([Terminal isolation](#terminal-isolation-ownerediting-plane))
and keep those. The programs xbind runs on a tile's files (git, go, the browser of
a preview) lose the ciphers too; none of them uses any. A tile's `setup` script
keeps all three: this is about a backend, which serves people for months, and
`setup` is run by whoever writes the tile.

**Why the ciphers at once.** On a kernel without the fix for CVE-2026-31431
(April 2026) a program that has such a socket can become root of the server. What
closes that for good is an updated kernel. Until io_uring is refused as well, a
program can have io_uring make the socket (Linux 5.19 and later), where no filter
looks; on most of the kernels with the hole it can't give it the key that the
attack needs, on some of March and April 2026 it can.

**io_uring and user namespaces work in this release, and xbind says who uses
them.** The people who can change a tile are told once for each of the two: an
alert for the workspace's admins and the tile's managers (kind `kernel-use`), and
a line in xbind's log. The alert's Dismiss ends it for everybody. `bx doctor` goes
on listing the tiles, with the day a use was last seen, and so does
`GET /api/xbin/kernel-use` ([protocol](/docs/protocol/runtime.md)). Nobody is
told of a socket that was refused: the program is, "Address family not supported
by protocol".

**Most programs do without by themselves.** What runs in a Docker container
with Docker's default settings runs without all three: Docker refuses them too.
Tried here, with the calls refused:

- **Node** 22 and 26: its event loop, libuv, asks for io_uring at every start and
  goes on when it gets none. There is nothing to do, and no alert.
  `UV_USE_IO_URING=0` doesn't stop it from asking: that setting is about a second
  ring, for files.
- **What else is built on libuv**, as uvloop in Python and CMake are: the same, and
  no alert, unless libuv is part of the program itself. Then the alert names the
  program, and there is nothing to do either.
- **Bun** 1.3 and 1.5 ask for none of the three.
- **Chromium** (and Playwright and Puppeteer with it) starts in a backend only with
  `--no-sandbox`, today as well: a backend is root in its sandbox, and Chromium
  refuses to run as root with a sandbox of its own. With that option it asks for
  no namespace.
- **Firefox** 162 asks for user namespaces and goes on without them. It is named
  in an alert all the same.

**To see whether yours does**, start the program in a terminal on the tile: a
terminal refuses io_uring and `AF_ALG` already (unless the operator opened them,
`XBIN_TERMINAL_SURFACE=wide`), and one of a person who isn't an admin refuses
user namespaces too. Or run it in a Docker container with the default settings.

**If it doesn't:**

- *`AF_ALG`*: use the ciphers of the language's library or of OpenSSL. Whoever
  asked for the kernel's did so by name (`socket.AF_ALG` in Python, OpenSSL's
  `afalg` engine).
- *io_uring*: use epoll or threads. A library that can use io_uring usually has
  another way, by a setting or under another name (tokio, not tokio-uring).
- *user namespaces*: turn the program's own sandbox off. The backend is in one.
- A program that can't do without io_uring or user namespaces: run the backend
  in a VM (`"vm": true`), whose kernel has both. It has no `AF_ALG`.

**How xbind knows.** The backend's filter asks xbind about these calls, and xbind
lets each one go on, then looks which program it was. That takes some 10 to
20 microseconds for a call, more on a busy server (and a program can make some
25,000 in a second, not more), and nothing for any other. What it can't see is a
user namespace made with `clone3`. Where the kernel can't ask (before Linux 5.5) or
xbind itself runs under a supervisor that watches calls the same way, nothing is
noted, and `bx doctor` says so. A server that has io_uring switched off for everybody
(`kernel.io_uring_disabled=2`) names nobody for it. Rare things to know:

- While xbind doesn't run (it is frozen by a debugger, or the server has no memory
  left), such a call waits for it. Once xbind was killed, the call answers `ENOSYS`.
- A signal that arrives in that moment can end the call with `EINTR` if the
  program's handler was set without `SA_RESTART` (from Linux 7.4 never).
- A program that installs a seccomp listener of its own takes the place of
  xbind's: until the backend starts again these calls answer `ENOSYS`, and from
  then on xbind doesn't ask about that tile.

### Sealed components run here too

A sealed component ([sealed.md](/docs/sealed.md)) — a part of xbin that
runs like a tile, with the release's own code — gets this same sandbox,
with the same mounts, limits, gateway and default-deny network:

| Mount | Access | What it is |
|-------|--------|------------|
| its code | read-only | xbind's own copy of the release's files (`.xbin/sealed/<name>/<digest>`), compared with the release's before a start, and written again if anything in it changed; never a directory of the workspace, and never what its pages are served from (those are the release's bytes, from memory) |
| its backend | read-only | the release's prebuilt binary (`bin/sealed/<name>-<digest>` beside xbind), at `/run/backend` |
| its resource dirs | read-write | its own scope's; a person's partition of it has that person's |

Nothing compiles on the host for it: a production xbind without the
release's build of a sealed backend holds the component (and says so)
instead of building it. Only a development xbind (`--dev` or `--no-auth`)
compiles one, through the same confined build a tile's backend gets, with
no workspace module in reach.

A sealed component that keeps each person's data apart needs sandboxes as
any partitioned tile does: without `--isolate` it is unavailable, except
that a development xbind runs it as one global instance
([sealed.md](/docs/sealed.md) → Partitions need sandboxes). There is no
terminal plane for one: no terminal, no dev layer, no coding agent.

**A sandbox gets only the descriptors xbind hands it.** What xbind itself
was started with beyond stdin, stdout and stderr — a supervisor's pipe, an
IDE's socket — is closed to everything it starts.

## Confined tool runs (xbind's own work on your tile)

Some work on your tile is done by xbind itself rather than by your code:
the Code panel's history and diffs, giving a new tile its git repo, forking,
importing from a git URL, template instances, builtin updates, the Agent
tab's "changed files", and **compiling a Go backend**. Every one of those
tools reads your tile's content as configuration — a repo's `.git/config`
can name commands for git to run (`core.fsmonitor`, filters,
`diff.external`), `go build` runs git, `go.mod` steers downloads — and your
tile is written from inside sandboxes (terminals, coding agents). So none of
it runs with xbind's privileges: each tool runs in a **throwaway sandbox**
that sees only the paths it needs, has no capabilities, and no network
unless the job is a fetch. Whatever your repo makes git do stays inside that
box, with your own tile. And the box holds *your tile*: its directory is
mounted from the workspace root without following a symlink (§The backend
sandbox), so a directory swapped for a link — to another tile's
repository, to xbind's `data/` — fails the run with the path named instead
of pointing the tool there.

**The box's own `/`** is the base image with a scratch layer on top, thrown
away with the run; your tile's files are mounted into it and are no part of
that layer. It is the kernel's overlay — one mount — rather than the
fuse-overlayfs a terminal or a backend has: a FUSE server started for a
50 ms git run was most of what the run cost (a tool run starts in about
40 ms instead of about 110, and a busy machine starts four times as many a
second). fuse-overlayfs is there for what a tool run never does — renaming
a directory of the image, as `apt install` does — and stays for terminals,
agent sessions, backends and tile sandboxes; a tool run still falls back to
it where the kernel refuses the mount (Linux before 5.11). What the tool
may do is the same either way: no capabilities and none to gain, the
syscall filter, no mount. `XBIN_CONFINE_ROOT=fuse` in xbind's environment
gives tool runs fuse-overlayfs again ([config.md](/docs/config.md)).

**A tool that crashes dumps no core.** The kernel would hold it, and the run
waiting for it, until the host's core dump handler has done with it
(systemd-coredump, apport), and what the tool had in memory would be a file
of the host's. Terminals and backends keep the limit xbind was started with.

**A builtin tile nobody has changed is not compiled.** What would be built
from an imported LLM Gateway, or from an agent made of its template, is what
the release itself was made of, so an installed xbin carries that binary and
runs it (in the tile's own sandbox, as the tile, like any backend). It is
used only while every file the build reads is the release's, byte for byte
— `go.mod`, `go.sum` and everything in the backend's directory, with no
file more — at the path the builtin installs at by default (`apps/llm-gw`),
with the release's SDK, no other module of the workspace in the build, no
line of a hand-managed `go.work`, and no `GOFLAGS`, `GOAMD64`, `GOARM64`,
`GOEXPERIMENT` or pinned `GOTOOLCHAIN` in xbind's environment. Change one
byte and your next save compiles, as below; put it back and it runs the
release's again. Its page and its manifest are yours to edit either way. A
tile's directory is only compared: nothing read there is run, no link in it
is followed, and what runs is always the install's own file, checked
against its manifest's SHA-256. xbind built from source, `make dev`, a
deployment pinned to a checkpoint and a copy at another path compile.

What that means when you build a **Go backend** (`--isolate` workspaces):

| | |
|---|---|
| toolchain | the host's Go, the same version as before, read-only |
| sees | the workspace read-only (so every module the build uses resolves as always) with `.xbin/`, `data/` and `homes/` masked; the xbin SDK |
| workspace | a **`go.work` of the build's own**, made from your tile's `go.mod` at each build: your module, the SDK, and only the other tiles' modules your own `go.mod`, manifest and code choose — never the workspace's root `go.work`, so no other tile's `go.mod` (its requirements, its `replace` lines, a module path it declares) changes what your tile compiles (D166; [elements.md](elements.md) §Cross-component code access has the rules) |
| compiled once for all tiles | Go's own library, and SQLite's packages with their sources in the version [resources.md](resources.md) names: a build finds both in the server's shared caches under `.xbin/cache/go-shared/`, which xbind fills itself and every build sees **read-only**. So a first build compiles your own code and the SDK's, a second or so of processor time where it took twenty, or forty with SQLite. Where there are none (yet), each tile compiles them for itself ([maintenance.md](/docs/maintenance.md) §Go builds of tiles) |
| writes | only your tile's own: its build output and its **own** build and module caches under `.xbin/cache/tile/` (one that builds of several tiles write would let one tile's build plant code in another's). The checksums a build adds (what `go` writes to `go.work.sum`: a module your `go.mod` names without a `go.sum` entry) go to a `go.work.sum` beside the build's own `go.work` there, seeded from the workspace's |
| modules | whatever the host's module cache already holds is served from it read-only, offline; new modules are downloaded — **public addresses only** (the operator sets `XBIN_BUILD_NET=host` for a GOPROXY or private modules on the LAN). The build sees them under `/gomod`, which is the path a stack trace names (a tile from before 2026-12-30 sees them under the workspace's `.xbin/cache/tile/` until it is built with another Go) |
| beside it | `go list -deps` of your entry runs in the same box: what the build reads, so that your next start can tell whether any of it has changed ([elements.md](elements.md) §Runtimes & backend lifecycle) |
| not honoured | a `replace` to a path outside the workspace and the SDK (it isn't there); VCS stamping (`-buildvcs=false` — nothing your repo's config says runs, even inside the box) |
| version check | once after the upgrade to D166's per-tile `go.work` (again when an admin asks, and after a build of yours that changed your `go.mod` while the alert names your tile), xbind lists the modules your entry links (`go list -deps`; `go list -m` when the shared `go.work` fails to load) under the workspace's shared `go.work` and under your own, in the same box with the same caches and network, to tell admins which `require` lines keep the versions your tile linked before ([the migration note](/docs/changes/2026-09-30-go-build-workspace.md)); it writes only `.xbin/cache/tile/<key>/versions/` (its `go.work` and `go.work.sum`) |

An **import from a git URL** runs its `git ls-remote`/`git clone` on the
host's network (anything the host reaches, as before), with the daemon's
`~/.ssh` visible read-only for `git@…` URLs — but in a sandbox that sees only
the new tile's directory. The daemon's own global git config (credential
helpers included) no longer applies to it.

Workspaces without isolation have no sandbox to use: their backends and
terminals already run as the xbind user, and these tools run directly, with
system/global git config and repo hooks switched off. One thing holds
there too: a tool xbind starts in a tile's directory works in the directory
at that path — opened from the workspace root without following a symlink —
or fails naming the path; it is never started where a link on the path
leads (D257).

**Checkpoints** of a tile ([tile-deployments.md](/docs/tile-deployments.md))
are confined too: git runs over a private bare repository,
`data/checkpoints/<key>.git`, with the tile bound read-only. The tile's own
`.git` and git config are never read, and no in-tree `.gitattributes` driver
runs. A directory holding its own repository is captured as plain files only
under isolation; without it the checkpoint is refused, naming the directory.
The store is xbind's: masked from every terminal, and only confined tools
open it. Extracting a checkpoint, the deploy log, the diff and the fetch
remote's view repository run the same way.

**What a confined tool prints is bounded.** Your tile's content decides how
much a tool says about it — a diff is as big as the change, a listing as
long as the tree — and xbind holds it in memory, so every run keeps at most
its bound of each stream. Output xbind reads and acts on — a listing it
counts or refuses, ids it parses, a report it judges — has 1 GiB, far past
what a real tile makes a tool say; past it the tool is ended and the job
fails with the bound in words ("git said more than 1 GiB: stopped"), never
decided on a part. Output that is only shown to you (the Code panel's diff
and history, a build's errors, the Agent tab's cards) is cut at the size
that view documents and says so; stderr is cut at 64 MiB. All runs in
flight together keep at most 4 GiB: a run that no longer fits is ended and
fails the same way. The answers that carry it are in the
[changelog](/docs/changelog.md) (2026-11-28).

**A run that shows another path at its working directory** — a pinned
tile's build sees its checkpoint at the tile's own path — needs
`--isolate`: without it the run is refused (`this job shows another path at
its destination and needs --isolate`) and never falls back to the work
tree. In every sandbox, a bind that lands inside another bind's tree gets
its mount point without following symlinks: a symlink or a file in the way
fails the start and names the path.

## Previews: a browser xbind runs for you (D234)

A [preview](/docs/protocol/preview.md) renders tile code — which xbind
treats as untrusted, like everything a tile ships — in a headless Chromium
from the base rootfs. That browser is a confined tool run like the ones
above, and tighter:

- **A throwaway sandbox per render** over the base rootfs: its own user,
  mount, pid and ipc namespaces, no capabilities, the backend syscall
  block-list, a private `/tmp` and `/dev/shm` that hold the browser's
  profile and die with it. No browser, profile or cache is ever reused —
  not between people, not between two renders of one person.
- **No network.** The network namespace is empty: one loopback interface,
  nothing else. The only thing bound in from the host is a directory, read
  only, holding the driver script and **one unix socket** that xbind serves
  for that render alone. The driver listens on the sandbox's loopback and
  pipes connections to the socket; Chromium resolves the workspace's own
  names (and its tile origins') to that listener and no other name at all.
  An `https://` workspace is opened as `https://`: xbind ends TLS on the
  socket under a key made for the render, which the browser trusts by its
  pin. A plain-`http://` workspace on a real name is opened with its origin
  marked trustworthy, so in a preview its pages see `isSecureContext` true
  though your own browser says false.
- **Nothing comes back but one line.** The driver prints its answer —
  picture, text, console — on stdout; xbind opens no file the sandbox wrote.
  The picture is decoded and re-encoded by xbind before anyone gets it, and
  every credential-shaped string is cut from the text.
- **Bounded.** One render per person and two per workspace at a time (the
  next waits its turn in a bounded line, holding no browser while it waits:
  [preview.md](/docs/protocol/preview.md#a-busy-workspace-the-line)), a
  hard timeout that kills the sandbox's init (and so everything in it), and
  a cgroup leaf with a memory and a pids cap the sandbox is started in
  ([config.md](/docs/config.md): `XBIN_PREVIEW_*`). The cap needs xbind's
  cgroup delegated; where it is not, previews are unavailable unless the
  admin sets `XBIN_PREVIEWS=uncapped`. Either way the sandbox's scratch —
  `/tmp`, `/dev/shm`, its root layer: tmpfs, so memory — is sized to the
  cap, not left at the kernel's "half of RAM" each. The picture is decoded
  by xbind, outside that cap, so xbind checks its size from the PNG header
  first: about 8 megapixels at most.
- **No isolation, no preview.** Without `--isolate` there is no sandbox to
  put the browser in, and xbind never runs it on the host: the route
  answers 503. So does a rootfs without Chromium.

**What stands between a hostile page and your data.** Chromium's own
renderer sandbox is **off** in there (`sandbox: "none"` in every answer):
it refuses to start as uid 0, which a confined tool is inside its user
namespace, and an unprivileged process there cannot map itself to another
uid. So a page that exploits the browser owns the whole sandbox — and finds
no network, no capability, a read-only socket to xbind that answers only
reads **of the tile or screen being rendered**, and nothing else. What it
could still do: read what that render shows and pass it to a tile backend
it controls in a GET; if that backend has egress, the data can leave. A
single-tile render admits one tile, so that is the tile leaking its own
view; a screen render mixes tiles, and a tile on it that owns the browser
reads its neighbours on that screen — and, of the person's own reads, only
the fixed list the shell draws with (a member's view, for an admin too).
Two things keep the window small: the rootfs **pins** its Playwright
(`docker/rootfs.Dockerfile`, `PLAYWRIGHT_VERSION`; `make pins` fails if the
pin goes; the pin takes effect with the next rootfs build — a rootfs built
before it keeps the Chromium it was built with) so the browser's build is
known and bumped on purpose — `GET /api/xbin/preview` tells an
admin which Chromium is running — and a workspace that doesn't want the
feature turns it off (`XBIN_PREVIEWS=off`).

## Pinned backends and tile deployments

While a tile's live reload is paused, or when it has named deployments
([tile-deployments.md](/docs/tile-deployments.md)), a backend may run a
**checkpoint** instead of the work tree, and a tile may run one backend per
deployment:

- **They need `--isolate`.** Pinning a `go`, `node` or `python` backend, and
  running a non-primary deployment's backend, are refused without it
  (`pinning a backend to a checkpoint needs isolation (--isolate)`); static
  tiles pause everywhere. An xbind restarted without `--isolate` over a
  pinned backend holds it — its `/api/` answers that text, its pages keep
  serving the checkpoint — and never runs the work tree in its place. (A
  restart that goes through a build fails it with a longer text that also
  names `--isolate`.) Resume live reload onto the primary on such tiles, and
  remove the non-primary deployments of backend tiles, before restarting
  without isolation.
- **What the sandbox sees.** The checkpoint, extracted read-only under
  `.xbin/deploy/<key>/<tree>/`, is bound read-only at the tile's own path,
  so the backend, its `setup` and its build find their files where they
  always were. Components nested in the tile are bound back from their own
  code. A deployment other than `main` sees its **own data** at exactly the
  paths `main`'s code sees, so every `XBIN_RES_*` value is the same in every
  deployment; a start whose data isn't there fails with `no data namespace
  for <deployment>'s resource XBIN_RES_<NAME>`. Env layers are shared by
  `setup` hash and kept while any deployment references one. A non-`main`
  deployment's `setup` output and logs go to its own backend log,
  `.xbin/deploy/<key>/d/<name>/backend.log` (`bx logs <tile>+<name>`).
- **The Go build** runs confined like any other, with the checkpoint at the
  tile's path, its own `go.work` made from the checkpoint's `go.mod`, and
  every other tile's module it uses built against that tile's primary (its
  pinned checkpoint, or its work tree while it follows it). The artifact is
  kept per checkpoint under `.xbin/build/<key>/c/<tree>/` with a
  `build.json` recording its inputs (toolchain, Go settings, each module's
  code, `go.sum`'s pins), reused on every restart and rebuilt only after
  `.xbin/` is lost. A protected primary's artifact built before D166 (with
  the workspace's `go.work`) is not rebuilt on its own: its inputs moved,
  so a restart after `.xbin/` loss holds it until a tile manager
  redeploys. Rebuilding is
  reproducible up to what the artifact also embedded: other tiles' code as
  their primaries stood, `go.sum`'s modules and the host toolchain. At most
  max(1, CPUs/4) builds for non-primary deployments run at once across the
  workspace; a primary's build never waits for them.
- **A protected primary's builds are its own.** Its artifacts, Go caches and
  env layers live under `.xbin/deploy/<key>/protected/`, and only tile
  managers' operations build them. After `.xbin/` is lost, a restart
  rebuilds the Go artifact only when every recorded input matches; otherwise
  the primary is held with `the protected primary's build products were
  lost; a tile manager must redeploy c:<id>`.
- **The network is the primary's.** Host networking, net-provider splices,
  lan-ingress links, stream interface slots and a provider's client roster
  serve a tile's primary only: a non-primary deployment of a tile whose net
  shares the host's starts with no egress, each stream dial it makes is
  refused, and its backend log says why. Its relay egress and capability
  grants follow the tile's edge policy. It never receives ingress through a
  terminator.
- **The checkpoint store** is confine-only (above), and the sandbox never
  sees it.

## Terminal isolation (owner/editing plane)

Terminals are the editing plane — a real shell, scoped to its tile, in a
component's directory. (The **root terminal** — a shell on the workspace root —
is **disabled**; workspace-wide work happens in the browser UI or a host shell.)
A terminal (or agent session) whose sandbox cannot be set up does not open —
the error says why; it never falls back to a shell on the host (D78).
An isolated terminal's `PATH` is the rootfs's own, so the `bx` it runs is the
rootfs's build (`/usr/local/bin/bx`), not the one in xbind's `XBIN_BIN`
directory: keep the rootfs as new as the daemon for `bx` to know its routes.

How a component terminal sees the workspace depends on who opened it (D40):

An **admin's component terminal** mounts the workspace **read-only except
`$HOME` and that component's own directory** — read every tile's *source*
(needed to integrate against its API), edit only your own tile and `$HOME`.
The platform's secrets and other users' data are **masked out entirely** (an
empty overlay hides them, even though the root is bound read-only):

- **`.xbin/`** — the owner token and the frame-token secret. Without this mask
  a shell could `cat .xbin/token` and become owner, defeating the tile-scoped
  terminal token (below).
- **`data/`** — the vault, the encrypted resource state, and `users.json`
  (password hashes). Terminals reach resources through the API, never the raw
  at-rest files.
- **`homes/`** — every *other* user's `$HOME` (their agent credentials, shell
  history). Your own `$HOME` remains read-write.

A **non-admin's component terminal** gets an **allow-list view** instead of
masks (D40): the workspace root is a small staged directory containing only
redacted root files, and the ONLY things bound into it are the components the
user can `read` (read-only), their own component (read-write), and their own
`$HOME`. Consequences, each closing a leak the deny-list masking had:

- **Unreadable tiles don't exist** — not their contents, not their *names*
  (`ls apps/` lists only what you may read; the mount table carries no
  per-tile masks to enumerate).
- **A tile inside another tile's directory** is not hidden for lying in one you
  may open. If it was set apart from that tile, with an owner of its own or
  with `none` for you on it, and you may not `read` it, its directory is there,
  empty and read-only, and the outer tile's files as xbind reads them for you leave it
  out ([protocol/code.md](/docs/protocol/code.md)). If you may read it, it is read-only, unless it is one of
  the session's tiles. If nobody decided anything about it, it is part of the
  tile around it and as writable: every directory with an `index.html` is a tile,
  a tile's own pages and builds among them. All of this is settled when the
  session starts. A tile made in there while it runs is as writable as the
  directory it was made in until the session ends.
- **`xbin.json` is redacted**: schema + import map, plus only the grants and
  binding rows whose every referenced component you can read. The real file
  is the workspace's entire topology — grant edges, wiring, public
  hostnames — and never enters the sandbox.
- **`go.work` is filtered** to readable modules (so `go build` never chases
  directories that aren't there). It is kept current while the terminal is
  open: its `go` line follows the modules' as their `go.mod` files change,
  because the go command refuses a `go.work` whose `go` line is below a
  module it uses. `AGENTS.md`/`.gitignore` are copies.
- `.xbin/`, `data/`, other homes: simply **not mounted** (an empty `.xbin`
  marker exists so `bx` can locate the workspace root), and the resenc
  mount-table names the recursive bind used to carry are gone with it.

Either way it holds for **every** terminal, including one on a tile you own:
a rogue agent in a component terminal can touch **only its own component and
`$HOME`**, and can read code but not secrets. A session its person opened on
**several tiles** has each of them read-write, with a token for each; the code of
one can then change the others ([several-tiles.md](/docs/several-tiles.md)).

**The directory a session opens in is the one xbind decided on** (D257). A
session is authorised on the tile its path names; its directory, and each
tile a member's view shows, is then mounted from the workspace root without
following a symlink (§The backend sandbox, above). A path that holds a
symlink when the session is asked for is refused (`… is not a directory
reached without a link`); one whose directory another session replaces with
a symlink afterwards — however late — fails the start, naming the link.
That strictness is for your session's own directory. A tile your view only
*shows* (read-only, because you may read it) is other people's to change:
one whose directory is a symlink when the view is built, or becomes one
while your terminal starts, is left out — the session opens without it and
says so in its first lines (`xbin: <path> is not shown here: …`) — so
nobody who writes a tile you can read can keep you out of your own
terminal. It is never shown through the link. Two directories of a tile
exchanged by a rename are both the tile's own: the session opens on
whichever stands at its path.

For ADMIN terminals the masks hide the secrets' *contents*; the mount table
may still hint at their *existence*. The workspace's per-resource encrypted
stores are each a gocryptfs mount under `.xbin/resenc/…`, while in use, named
after the owning tile. The admin view's read-only workspace bind is
**recursive**, so those submounts are cloned into the terminal; the `.xbin` mask then shadows
them (their contents are unreadable), and on current kernels they drop out of
the terminal's `/proc/self/mountinfo` as well — but that shadow-hiding isn't
guaranteed across kernels, so treat the resource *names* as potentially
visible in an ADMIN terminal's mount table. This is a benign disclosure
there: an admin terminal can already `ls` every tile's source, so a resource
path in `mount` names nothing
`ls` doesn't. Truly removing the names would require moving resource storage
outside the workspace tree — the mount can't be pruned in place, because a
rootless user namespace **locks every inherited mount**: you can neither
unmount a resenc submount from inside (`umount2` → `EINVAL`) nor bind the
workspace *non*-recursively to exclude them (a non-recursive bind of a subtree
with locked children is also `EINVAL`). Both directions are the same lock.

**Live-API toggle.** A terminal's status bar has a **tile-API / no-API** switch
(alongside the network scope). With it off, the session is minted with **no
token** — the shell can read and edit source but every call to the tile's (or
xbin's) API is unauthorized. Use it to run untrusted code or an agent that
should see code but not act on the live workspace.

A sandbox shell is uid 0 in its own user namespace, and an admin's keeps
`CAP_SYS_ADMIN` there (so `apt`, nested namespaces and profiling still work).
That user namespace owns the sandbox's mount namespace, and the kernel
protects a mount only from a namespace with *less* privilege than the one
that made it. Left alone, the shell could unmount a mask, bind the workspace
again without its masks, or make the read-only workspace writable. Four
guards, in place before the shell starts and inherited across `execve` and
into every namespace it makes later, close that:

- **Terminal guard (seccomp): the mount table is frozen.** Nothing in the
  session mounts, unmounts, moves, clones or re-flags a mount, by any call
  that can: `mount`, `umount2`, `pivot_root`, `mount_setattr`, `open_tree`,
  `open_tree_attr`, `move_mount` and `open_by_handle_at` answer `EPERM`; the
  new mount API (`fsopen`, `fsconfig`, `fsmount`, `fspick`) answers `ENOSYS`.
  One call of the family is left: a `mount` that only changes propagation,
  which `unshare -m` makes first. A system call numbered above the newest one
  this xbind has looked at (472 today) answers `ENOSYS`, as a kernel without
  it would, so the next call that changes a mount is not an open door until
  someone has read what it does. `/dev/fuse` is taken out of the session's
  `/dev`. *Collateral:* nothing in a terminal can mount — no `mount -t
  tmpfs`, bind mount, `unshare --mount-proc`, FUSE tool (`sshfs`, `rclone
  mount`, an AppImage run without `--appimage-extract-and-run`), `bwrap`,
  or rootless container runtime. `/tmp` and `/dev/shm` are the session's own
  scratch filesystems; containers belong in a container-host tile's backend
  (`cap:containers`) or a VM terminal, whose kernel is the guest's
  (§VM sandboxes). `unshare -m`, `-U`, `-n` and `-p -f` work, and so does
  Chromium's own sandbox, which makes namespaces and mounts nothing. Up to
  v0.3.93 the guard refused only unmounting and moving a mount; what that
  left, and what to do about a tool that mounted, is in
  [changes/2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md).
- **A narrower kernel surface (the same filter).** Not about the masks:
  these are kernel interfaces a terminal has no use for, and where most
  kernel bugs reachable from a user namespace have been. `io_uring_setup`,
  `io_uring_enter` and `io_uring_register` answer `ENOSYS` (Node and Bun
  fall back by themselves). `socket()` of a family other than unix, inet,
  inet6 and netlink answers `EAFNOSUPPORT`, so there are no packet, vsock,
  `AF_ALG`, RDS, CAN, TIPC or Bluetooth sockets, and a netlink socket for
  netfilter or xfrm answers `EPROTONOSUPPORT`. *Collateral:* `tcpdump`,
  `nmap -sS`, `nft`, `iptables` and `ip xfrm` don't work in a terminal; `ip`,
  `ss` and `ping` do. The operator can give this part back for the whole
  workspace with `XBIN_TERMINAL_SURFACE=wide` ([config.md](/docs/config.md));
  it gives back nothing of the mount table.
- **No reach into what the sandbox started before the guards.** The root
  filesystem's helper (fuse-overlayfs) is started by the sandbox's init
  before any guard, in the shell's own pid and user namespace, holding open
  directories of the host next to the workspace's secrets. An admin's
  session therefore gives up `CAP_SYS_PTRACE`: with it gone the kernel lets
  the shell trace, and read `/proc/<pid>/fd` of, only processes that hold
  no more capabilities than it does — its own children, not the helper.
  *Collateral:* `gdb` and `strace` on a program started under them work;
  attaching to a process that is not the debugger's child (`gdb -p`,
  `strace -p`) is refused on a host with `kernel.yama.ptrace_scope` 1 or
  more.
- **Read guard (Landlock).** A second layer at the VFS level: even if a mask
  *were* peeled (a kernel bug, or a reveal path the terminal guard misses), the
  secret files still can't be opened. It denies reading file *contents* under
  `.xbin/`, `data/`, and other users' `homes/` — so the owner token, vault,
  password hashes, and other agents' credentials are unreadable regardless of
  the mount. (seccomp can't do this — it can't see an `open`'s path argument;
  Landlock enforces on the resolved path.) Directory listing, execution, and
  writes are untouched. *Collateral:* where the guard can't allow a whole
  directory — directly in `/`, in each directory above the workspace, and
  at the workspace root itself (a rule on the root would cover the secrets,
  so each root file and top-level directory is allowed on its own) — it
  allows reading what exists when the session starts. A file created or
  moved there during the session, one replaced there by renaming another
  over it, and anything in a new directory made there can't be read
  (`EACCES`) until the next session. The root files xbind changes while
  terminals are open it rewrites in place, so they stay readable:
  `go.work` (and a restricted terminal's filtered copy) when it is
  regenerated, and the workspace `xbin.json` when the workspace manifest
  changes (a grant, a network binding, a tile's lifecycle state) — the
  latter through a journal under `.xbin/`, so a crash leaves the old
  manifest or the new one. What still can't be read until the next
  session: a root file a person replaces by renaming a new one over it
  (an editor that saves that way, on the host), and a tile made directly
  at the root (a new top-level directory). `$HOME`, the tile's dir, `/tmp`
  and the other existing directories — an existing top-level one, such as
  `apps/`, with the tiles made in it later — are unaffected. The guard
  also
  explicitly grants *reparenting* (`LANDLOCK_ACCESS_FS_REFER`) on every path
  it allows reading: on an ABI-2+ kernel, enforcing any Landlock ruleset
  otherwise denies cross-directory `rename`/`link` with `EXDEV` — which would
  break `apt` (its `partial/ → parent` rename) and any tool that moves a file
  between directories. Enforcing a Landlock ruleset has a second effect the
  guard counts on: the session may not trace a process outside it, which is
  the helper above once more. **On a kernel with Landlock the guard is
  installed or the session does not start** — it is never silently absent.
  **On a kernel without Landlock** (before 5.13, or with `landlock` missing
  from its LSM list) there is no read guard: sessions start, guarded by the
  frozen mount table and the missing capability alone, xbind warns at boot,
  and the runtime tab shows it. An operator who would rather have no
  terminals than unguarded ones sets `XBIN_REQUIRE_READ_GUARD=on`
  ([config.md](/docs/config.md)).

The admin console's **runtime** tab shows each guard's kernel support
(*terminal guard: mount ✓ · read ✓ (ABI n)*). Because a session on a kernel
with Landlock cannot start without its read guard, *read ✓* there is every
running tile terminal's answer too. The runtime listings carry it as
`protections`, with the operator's two settings (`readGuardRequired`,
`wideSurface`; [protocol](/docs/protocol/runtime.md)).

**Host kernel.** Every guard here, and every sandbox, rests on the host's
kernel, and the interfaces sandboxes use (user namespaces, FUSE, OverlayFS,
io_uring) are where many kernel CVEs land. A fix the host installed does
nothing until the host boots into it, so beside the guards the runtime tab
(**resources**, and the **sandboxes** health card) shows the running
kernel (`uname -r`), the distribution, and a **reboot** cell: *pending*,
*none pending* or *unknown*. A pending reboot adds a warning line under
the card for each thing that says so:

- **a newer kernel of the running one's kind is installed** (*kernel
  6.8.0-90-generic is installed, 6.8.0-45-generic is running*): a release
  under `/lib/modules` or `/usr/lib/modules` with a `modules.dep`, or a
  `/boot/vmlinuz-<release>`. Only releases of the same form count, the same
  text with only the numbers differing, compared as numbers: `6.8.0-90-generic`
  against `6.8.0-45-generic`, `6.12.10-arch1-1` against `6.12.9-arch1-1`;
  never `-aws` against `-generic` or `-cloud-amd64` against `-amd64`. So
  an upgrade that changes the form (Debian 12's `6.1.0-28-amd64` to 13's
  `6.12.38+deb13-amd64`) shows only through `/run/reboot-required`, and a
  host whose boot loader is pinned to an older kernel keeps the warning:
  it says what is installed;
- **`/run/reboot-required` exists** (Debian, Ubuntu), with the packages
  `/run/reboot-required.pkgs` names as tags, kernel packages first;
- **the running kernel's modules are gone**: its directory under
  `/lib/modules` (with a `modules.dep`) is missing while other kernels'
  are there, which an in-place upgrade leaves (Arch). Loading a module
  fails until the reboot;
- **NixOS**: `/run/current-system/kernel` is not `/run/booted-system/kernel`.

xbind finds this by reading those files only. It runs no package manager
and asks no repository, so it never knows about **updates that are
available but not installed**: *none pending* means nothing installed says
a reboot is due, not that the host is patched. Keeping the host's packages
current is the host's job (unattended upgrades, or your distribution's
equivalent). *unknown* means nothing could be told, with why on hover:
xbind runs in a container (`/run/systemd/container`, `/.dockerenv`,
`/run/.containerenv`: the kernel files there are the image's, not the
host's), or no installed kernel was found to compare with. `GET
/api/xbin/runtime` carries it as `host.hostKernel`
([protocol](/docs/protocol/runtime.md)), and `bx doctor` prints it in one
line, a pending reboot as a warning, never a failure.

**Restricted terminals (non-admin users).** The guards above leave an admin's
shell `CAP_SYS_ADMIN`, with which it still makes namespaces of every kind. A
terminal opened by a **non-admin** user gives that up entirely — it's an
untrusted tier — while still running `apt`, and has the guards above as
well:

- **Caps dropped to a file-only set.** `CAP_SYS_ADMIN` (mount/namespaces) and
  `CAP_SYS_RESOURCE` are gone, along with every other privileged cap; only the
  file/ownership caps `dpkg` needs to unpack packages remain, so `apt install`
  works but the shell can't reach past its own files.
- **No new namespaces.** Dropping `CAP_SYS_ADMIN` isn't enough on its own —
  creating an *unprivileged* user namespace needs no capability, so a capless
  shell could `unshare -Ur` into a nested userns and get the full cap set back.
  So init pins the terminal's userns with `/proc/sys/user/max_user_namespaces=0`
  and `max_mnt_namespaces=0` (which block creation inside the kernel, regardless
  of `clone`/`clone3`/`unshare`) **and then drops `CAP_SYS_RESOURCE`**, so the
  shell can't raise those limits back — it can neither nest a userns nor reach
  `mount`. A seccomp filter denying the namespace-creating syscalls backs this up
  on kernels where the knob doesn't take (see decision D18).
- **Source visibility cut to the allow-list.** An admin's terminal sees every
  tile's source read-only; a non-admin's mounts ONLY the tiles at/above their
  `read` level (the D40 allow-list view — unreadable tiles are absent, names
  included, and the root files are redacted copies) — the same rule the tile
  list applies, enforced at the mount level.
- **Code-only and airgapped by default.** Without the user's `termApi` grant
  the session is minted with **no** tile-API token (the `?api=1` toggle is
  clamped); on a workspace tile, or a personal one whose owner has no
  personal network, without `termNet` there is no internet egress (`?net=`
  is clamped to `none`) — the exfiltration path that makes source masking
  matter. On an **org-owned tile** the org's network sets are the grant
  instead (the `org` scope, D54); on a **personal tile** whose owner has
  network sets, their personal network is added (the `personal` scope,
  D88). `host` networking needs the admin plane, or a set that says
  `host`. The session still opens either way — an ungranted user gets a
  working, airgapped, code-only shell, and the banner says why. An account
  with `noTerminal` gets no session at all (D88).
- **Resource limits.** Where xbind's cgroup is delegated (see *Resource
  limits* below), each restricted session lives in its own cgroup leaf with
  the same memory/pids/CPU caps as a tile backend — a runaway build or fork
  bomb degrades that one shell, not the workspace. A process that outgrows
  the memory cap is ended by the kernel; an agent session it happens in
  says so in its own log as it ends ("This session ran out of memory…").
  (Admin terminals stay unlimited; dev builds are hungry.)

The trade-off: a restricted terminal can't make a user namespace at all, so
Chromium's own sandbox doesn't start there (use `--no-sandbox`). The terminal
and read guards still apply underneath, so this is defense in depth, not a
replacement.

**Honest bound.** With the masks and the guards, a tile terminal reads no
secret and writes nothing outside its tile and `$HOME`, even against a
deliberately adversarial shell. On a kernel with Landlock two layers stand
between the shell and the secrets' contents — the mount table cannot be
changed (seccomp), and the files cannot be opened for reading if it somehow
were (Landlock) — so one layer failing doesn't expose them. Two things rest
on a single layer, the frozen mount table: *writes* (Landlock here restricts
reading only; the workspace is read-only because its mount is), and
everything on a kernel without Landlock. Until v0.3.93 that single layer had
holes, which is how this section came to say plainly which layer does what
([changes/2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md)).
The guards are a filter over a shell that holds real capabilities in its
namespace; a kernel bug reachable through what stays allowed is outside
them, which is what the host-kernel line above is for. This is an isolation
property of `--isolate` (tier 3); a non-isolated (tier-1) host-shell terminal
still sees the host workspace. The *complete* boundary against a hostile
co-tenant is still per-tenant uids (the multi-tenant work); the guards are
defense in depth on top of that. For today's single-owner workspace they make
the tile-scoped terminal token a real boundary against agent misbehavior and
escalation.

Commits still work from a component terminal because **each component is its own
git repo**: `cd` into the component and `git commit` writes to the component's
`.git`, which lives inside the writable component dir. (Cross-component or
workspace-wide git is a host-shell job — the root terminal is disabled.) This is also what makes components
**installable** — importing one from a git URL is just a clone.

## `$HOME` — per user, shared across that user's terminals

`$HOME` is `<workspace>/homes/<user>` — one home per signed-in user (the root
token gets `homes/owner`) — and it is **read-write in every terminal on a
tile that is yours or that you trust** (on any other tile it is a fresh
home of its own: below), including component terminals, where it's the one writable thing
outside the component itself. Within a user it is shared: your agent-CLI config, auth/login
state, and dotfiles live there once and follow you into every terminal you
open, and they **survive xbind upgrades** (workspace data, not part of any
rootfs). Other users get their own homes — configs don't mix. (Hygiene, not a
security boundary — the filesystem user is the same; the API credential,
though, is per-session and tile-scoped, see docs/overview/09-terminals.md.)

An operator may keep homes on another disk: `homes/` itself, or one
person's `homes/<user>`, can be a symlink to a directory elsewhere, and a
terminal's `$HOME` is that directory. Those are the only links xbind
follows when it builds a sandbox — `homes/` is masked in every sandbox, so
only xbind and the operator make entries there. A link *inside* a home, or
anywhere a sandbox can write, is never followed for a mount (§The backend
sandbox).

**On a tile that isn't only yours and that you haven't trusted, `$HOME` is
a fresh home** (D255): a directory kept for you on that tile alone
(`data/home-copies/<user>/<tile>/`, mounted in no sandbox but as your `~`
there), seeded with the shell skeleton by a confined run and holding
nothing of your real home — which is mounted nowhere in such a session,
so the tile's code can neither read its credentials nor leave a file in
it that runs later on your own tiles. It is a plain bind mount, named
from `data/home-copies` (xbind's own) and walked from there without
following a link, as every bind source is: nothing is mounted on the
host, every user in the session can use it, and a fresh home that can't
be prepared — or a tile that changed while the session was being opened
— fails the session rather than opening the real home. What is in it is
the sessions': xbind seeds, measures and removes it only by confined runs
that see that directory alone. A copy of your home an earlier xbin
(v0.3.82–85) kept for the tile is kept as it was and mounted nowhere. A session on a fresh home runs in the restricted tier whoever
opened it — an admin's too: with an admin sandbox's CAP_SYS_ADMIN the
tile's code could mount its way to the real home. xbin's window asks
before the first such session which home you want (a fresh one, or your
real home by trusting the tile); the session's row and status bar say
`home: yours` or `home: fresh here`. The rule, the question, trusting a
tile and forgetting a fresh home:
[agent-signins.md](agent-signins.md#your-home-on-a-tile-that-isnt-only-yours).

### Your home and what the host sees

**A new person's home is created encrypted** (D254) when the workspace
runs with `--isolate`, has a vault passphrase, and this host can mount an
encrypted home (xbind tries it once at boot: gocryptfs with xbin's
`-xbin-fuse-fd`, FUSE in a user namespace, a kernel overlay over it). It is
a gocryptfs volume keyed from the vault, as encrypted tile data is, kept
at `homes/.enc/<user>.<instance>/` — never at `homes/<user>`. Inside your
sessions nothing changes: `$HOME` is the same path, fully read-write and
persistent (a coding agent's session history and databases, saved
sign-ins, dotfiles), shared by all your sessions at once — terminals and
coding-agent sessions alike, on every tile that is yours or that you
trust.

- **What the host sees** of it is ciphertext: file contents, names, link
  targets and xattr values are encrypted (sizes, times, owners, modes and
  the shape of the tree are not). The decrypted home is mounted in **no**
  mount table of the host — only inside a namespace of xbind's own and
  your sessions — so host tools that walk the disk (backups, indexers, an
  admin's `grep -r`) find only the volume's files.
- **What it does not protect, while you have a session open:** root on the
  host, and **any process running as xbind's own user on the host**, can
  read an open home (through `/proc/<pid>/root` of a session or of the
  home's server) and the key in memory. The key is in memory at two more
  moments without a session of yours: while your list of homes on tiles
  is measured (at most hourly when no session is open, for up to 20
  seconds) and while you forget one of them. xbind's uid is inside the trust
  boundary; so is the host's root. A sealed vault, a stopped xbind, a
  stolen disk or a copy of the workspace give only ciphertext — on an
  install that unseals by itself (`XBIN_VAULT_PASSPHRASE` in
  `/etc/xbin/xbin.env`) only a copy of the workspace directory *alone* is
  useless; whoever has the whole disk has the passphrase file too.
  Where xbind's cgroup is not delegated, the home's server can be swapped
  out like any process.
- **A sealed vault** stops sessions of people whose home is encrypted:
  a new one is refused ("the vault is sealed — ask an admin to unseal it
  …"), and sealing ends the running ones, each saying why — every
  person's at once, then their homes' servers. That includes a person
  whose home does not exist yet and would be created encrypted, and one
  whose unencrypted home would be replaced by an encrypted one (below).
  An install that unseals by itself is not affected. One residual, measured: a
  program that still held a file of the home open when its server ended
  can go on reading what of that file was already in the kernel's page
  cache, through that descriptor, until it closes it or dies (a new open
  or a listing fails). The seal ends the sessions first for this reason;
  the pages stay in the kernel's memory until they are evicted.
- **After a power cut** what was `fsync`ed is there, as in a tile's volume;
  [resources.md](resources.md) §Encryption at rest says what is left of a
  file that was being written, and how SQLite databases are kept whole. When
  the last of your sessions has ended, xbind has your home's gocryptfs finish
  what it keeps for that (its undo log), and waits two seconds for it at most.
  If that log is still there and can't be used when you start the next session,
  the session doesn't start and says why; the next try may work.
  A file that can't be read is an I/O error to the program that reads it.
  Nothing else says so: the alert there is for tiles' volumes, not for homes.
- **`make dev` / `--dev`:** the vault is unlocked with xbin's built-in
  development key, which anybody can read in xbin's source. Homes there are
  encrypted with it — which protects nothing — and they say so (the
  session's row, `bx homes status`, `GET /alerts`).
- **A home from before this version is replaced, not moved** (D262): your
  first session where a home can be encrypted starts a **new, empty
  encrypted home**, and says so. Nothing of the old one is carried over —
  not coding-agent logins kept in it, SSH keys, git config or shell
  history; your saved sign-ins are in the vault and still work. The old
  home stays at `homes/<you>`, unencrypted and exactly as it was: never
  shown to a session or written again, never removed by xbind. Until an admin removes
  it, the host still holds that plaintext; admins are shown each one
  (`bx homes status`, `GET /alerts`) with how to hand you a file from it
  and how to remove it. While a session of yours is open on the old home,
  a new one joins it; the first after they have all ended starts the new
  one. Homes stay unencrypted on a workspace with no vault passphrase
  (`--insecure-vault`, `--no-auth`), without `--isolate`, on a host that
  cannot mount an encrypted home, or where the operator switched it off
  (`--homes-encrypt=off`, `XBIN_HOMES_ENCRYPT=off`): then a person whose
  old home is still there — the very directory, not one restored from a
  backup — uses it again, and their encrypted home is kept, unmounted,
  until it is switched on again; a person with only an encrypted home
  keeps it. The root token's own `homes/owner` has no account and is
  never encrypted. A session's row and status bar say `encrypted` or
  `not encrypted yet` (with why), as an element of their own;
  `bx homes status` and `GET /api/xbin/homes` list everyone, and
  `GET /alerts` says why new homes are not created encrypted while that
  holds ([protocol/homes.md](protocol/homes.md)). **Not only at an
  upgrade:** whenever a home can be encrypted where it could not be —
  the workspace is given a vault passphrase, `--isolate` is turned on,
  the host becomes able to mount one, the switch goes back to `auto` —
  every existing unencrypted home is replaced the same way at its
  person's next session, and the old one kept and listed the same way. A
  home that is a link an operator made (to another disk) is never
  replaced: it stays the home, unencrypted, and admins see it listed as
  "not encrypted: a link" with how to change that.
- **What changes for you:** a host-side `cp` into an encrypted home no
  longer reaches it (the home is not at `homes/<user>` on the host); copy
  files in through a session. The volume's own server ending (it crashed,
  or was killed) ends that person's sessions with the reason; the next
  session starts it again. A home that is encrypted is never opened any
  other way: without `--isolate`, or on a host that cannot mount it, its
  sessions are refused with the reason.
- **What your home keeps when its server ends** — xbind stopping, a crash,
  an out-of-memory kill: everything a program **wrote** (a `write` that
  returned, the file closed or not, synced or not) — the volume has no
  write cache, so a write is in the encrypted files on the host before it
  returns, and from there on disk as any file of the host's is (at once
  for a program that fsyncs). Not kept: a write still under way at that
  moment — `echo x > file` empties the file and then writes it, and only
  the first may have happened — and a change made through a shared memory
  mapping (`mmap`) that the program has not `msync`'d: the kernel writes
  those back on its own time, and in an encrypted home only while its
  server runs (a home that is not encrypted outlives xbind and gets them
  later). **When xbind stops** — `systemctl stop` or `restart`, an
  upgrade — your terminals are hung up first, while your home is still
  there, so a shell writes its history and a program that saves on a
  hangup or a stop signal saves into your home; then the home's server
  ends. (It ignores the stop signal the service manager sends every
  process of xbind's: xbind ends it, after your terminals. In v0.3.88
  and before it ended at that signal, and a shell's history from a
  terminal open at a restart was lost.) A terminal on a home that is
  not encrypted is hung up the same way and waited for (5 s), since
  xbind's unit ends whatever is left with SIGKILL the moment xbind has
  exited (D274).
- **A known kernel behaviour, `ECHILD` from `mkdir`** (D315): an encrypted
  home is a kernel overlay over a FUSE filesystem, and a kernel without
  the overlayfs fix "ovl: set the revalidate flags after d_instantiate()"
  (Linux 7.3; the 6.18, 6.12 and 6.6 stable trees since November 2026)
  can answer a `stat` or `mkdir` with `ECHILD` ("No child processes") when
  it walks through a name another thread is creating at that moment. You
  see it as a tool that builds a directory tree from several threads in a
  brand-new part of your home failing at once on `ECHILD … mkdir`; run it
  again — the directories it made are there now. It is the kernel's, not
  your home's: nothing is lost. xbind makes the common directories ahead
  so first starts don't meet it: a new home is born with `.cache`,
  `.config`, `.local/share` and `.local/state`, and OpenCode's own
  directories are made before it starts. A coding agent that still fails
  at its start so says so in the start's error (its exit and last lines).
- **Your home on a tile you have not trusted** (its fresh home, D255) is
  kept where your home is. When your home is encrypted it is a directory
  of **your volume** (`tiles/<id>/home` inside it), mounted for your
  sessions there the way your home is — encrypted on the host like the
  rest of the volume, mounted in no host mount table — and a session on
  that tile sees that directory only: not your home, not another tile's.
  It shares the volume's server with your home: that server ending ends
  all your sessions, and a sealed vault refuses a session there and
  "forget this tile's home" alike (the list then shows each size as last
  measured, with when). When your home is not encrypted yet it is under
  `data/home-copies/<you>/<id>/home`, unencrypted, as D255 keeps it — and
  your new encrypted home does not carry them over: they stay there,
  unencrypted, listed as "kept unencrypted" until you forget them, and
  your next session on such a tile gets a new fresh home inside the
  volume. What stays under
  `data/home-copies` for an encrypted home is xbind's record of the tile
  (which tile, your answer), never anything of the home.
- **VM sessions** get the home the same way: the namespace jail the VM
  runs in attaches the clone, and the guest sees it through the jail's
  export.
- **Backups:** the volume, xbind's record of the encrypted homes
  (`data/homestore/homes.json`) and the vault's key file
  (`data/vault/.barrier.json`) belong in every backup together — losing the
  vault's passphrase or its key file loses the homes
  ([install.md](install.md#backups)).
- **Sealed outside the home, like saved sign-ins:** what a coding agent
  of theirs sent its model through the workspace's LLM connector, kept
  with each agent session for their Diagnose context
  (`data/agent-trace/`, encrypted under a key the vault derives for them:
  [llm.md](/docs/llm.md#what-is-kept-of-an-agent-sessions-calls)).
- **What stays unencrypted outside the home**, about the same person, even
  when their home is encrypted:
  - a coding agent's **transcripts** — what you and the agent wrote, the
    tools' output — in `data/agent-history/<user>/` (a later release seals
    them);
  - the **tile's dev layer**, `.xbin/term/<tile>/upper`: everything a
    session writes OUTSIDE `$HOME` — an `apt install`, `/etc`, `/root`,
    `/usr/local`, a file left in `/var/tmp` — stays there in the clear
    (`/tmp` is the session's own memory). On a tile that does not keep
    each person's data apart that layer is the TILE's: the next session
    there of anybody mounts it, so the tile's owner and its other users
    read it — not only the host. (This is older than encrypted homes;
    keep secrets under `$HOME`.)
  - **xbind's log** says that a session started, on which tile, how it
    ended and when — and nothing it printed (below);
  - **which tiles you have a home on**, and your answer for each — the
    records under `data/home-copies/<user>/` — and, in
    `data/homestore/homes.json`, each such home's size as last measured.

**What xbind logs about a session.** Its start (tile, network, whether it
is a VM), its end (exit status, how long it ran) and, for one that ended
within ten seconds of its start, a line saying so — never a byte of what
the session printed: its output is its person's, and a session that ran
`cat ~/secret` and exited would otherwise have put that into the host's
journal. The sandbox init's own error, when a sandbox cannot start the
session (exit 127), and the `[sbx]` trace of `XBIN_SANDBOX_DEBUG` go to
the session's own terminal, where its person reads them — the same
terminal a program in the session writes to, so xbind cannot tell its own
lines from a program's there and keeps neither. The admins' list of
sandbox failures (`GET /sandboxes`) records the same: what failed and
how, never the output.

## The dev layer — persistent, per-component, resettable

A terminal is a full dev box, not just a shell. Filesystem changes you make to
the *system* — an `apt install`, a tweak under `/etc`, an extra toolchain —
don't touch the base rootfs (read-only) and aren't lost at exit. They're
captured in a **persistent per-component layer** at `.xbin/term/<component>/`
(the overlay's upper dir), which **survives across sessions and restarts**. Each
component effectively gets its own long-lived dev sandbox; the ⟲ button in the
terminal UI resets it back to a clean base (ending the session on it first).
xbind removes a layer — on a reset, an `offloaded-full`, or when a restore
replaces it — in a confined run (§Confined tool runs, above) with only the
file capabilities, so files an `apt install` left owned by other users
inside the sandbox go too.

**A newer base image.** A layer only makes sense on the base image it was
built on, so it stays pinned to that base when xbin ships a newer one (a
newer Go, say). With the workspace's **base auto-update** on — the default
(D175; the admin console → workspace → settings, `bx settings`) — the
next session that opens a layer built on an older base moves it to the
current base first: the layer is put aside and removed as a reset removes
it, and the shell's first line, in grey, says so (an agent session's
Agent tab, and the tile's next shell, say it too). A running session is
never moved; it keeps its base until it ends. With the setting off the
layer stays on its base and the terminal window offers **⬆ base update**,
which does the same reset on request. Either way your workspace files and
`$HOME` are kept, and what goes is everything the layer holds — all the
rest of the terminal's filesystem: installed packages, `/etc`, `/var` (a
database's files), `/opt`, `/usr/local`, and a VM terminal's whole disk
with its docker images and volumes. No backup holds those; keep what
matters under the tile or `$HOME`, and what a backend needs in its
`setup`. A layer pinned to a
base that isn't installed any more fails to open (reset it), or moves with
the setting on; it no longer keeps xbind from booting. This is the terminal dev layer only: the component
env layer below is rebuilt for a new base by itself, and a tile sandbox's
state is its manager's to reset or rebase (`base.outdated`;
[protocol/sandboxes.md](/docs/protocol/sandboxes.md) §Reset and rebase).

Keep two "layers" straight — they are deliberately separate:

- **The terminal dev layer** (`.xbin/term/…`, above) is for *interactive* work:
  whatever you install while poking around in the shell.
- **The component env layer** is built from the manifest's `setup` and is what
  the **running backend** gets (read-only). This is where **backend
  dependencies** belong, so they're declared, reproducible, and present at run
  time — not accidentally living only in some terminal's upper dir.

Rule of thumb: `apt install` in a terminal to try something; move anything the
backend needs into `setup`.

**Neither layer can move a mount.** xbind mounts things at fixed paths in a
sandbox — `/proc`, `/tmp`, `/dev`, the SDK under `/opt/xbin`, your source,
`$HOME`, the run dir, a backend's `/run/backend` — and finds each path from
the sandbox's root without following a symlink. A symlink a terminal's layer
or a `setup` script left where one goes (`/opt` or `/run` replaced by a link)
fails the start with the path named, and nothing is made where it points: a
terminal's reset clears it, and a backend's `setup` has to stop making it.
The base rootfs's own links (`/lib → usr/lib`, `/var/run → /run`) are
followed, inside the sandbox, and so are the workspace root's own (an
operator's `homes/` → `.homes`, or → another disk in a namespace terminal
only: no sandbox writes the workspace root; a link in a tile's directory is
refused). What is mounted *there* follows the same line: a path of xbind's
or the operator's own — the workspace root wherever its own path leads,
`homes/` on another disk, a host driver library — is opened with its links
followed, once, and that file is the one mounted; a path in a tile never is
(§The backend sandbox). A link the layer holds at a *file*
mount point — an apt-installed `/usr/bin/nvidia-smi` (a Debian alternatives
link) under a GPU terminal — is covered by the mount, not followed: the
sandbox sees the host's file there, and the layer keeps its link. A symlink
anywhere else — a tool under `/usr/local/bin`, a link in your source — is
untouched.

> Only one live session may hold a given component's persistent layer at a time
> (concurrent overlay mounts of one upper dir would corrupt it). A second
> concurrent terminal on the same component falls back to an ephemeral layer —
> functional, but its system changes don't persist.

## Network scopes for terminals

A terminal picks a network scope when it opens (the net selector in the UI —
it lists only the scopes the server will honour for you on that tile):

- **org** *(default on org-owned tiles with network sets, D54)* — its own
  network namespace with an egress relay enforcing the owning org's
  **network sets** (LAN ranges, named internet destinations, all internet —
  whatever a workspace admin attached); when a set says `host` this scope
  *is* host networking. Members need no `termNet` for it.
- **personal** *(default on personal tiles whose owner has network sets,
  D88)* — the same, under the tile owner's **personal network** (their
  network sets ∪ the workspace personal defaults). It is *added* to the
  other scopes, not a replacement: `internet` stays available with
  `termNet`, or when the personal network holds full internet.
- **set:\<name\>** — one named network set, the relay under exactly its
  rules (host networking when it says `host`): each set of the tile
  owner's network (the org's attached sets, or a personal tile owner's
  sets), or — for a workspace admin — any set on any tile (D65). Never
  the default.
- **internet** *(default elsewhere)* — its own network namespace with an egress
  relay that permits the **public internet only**; host interfaces and the LAN
  stay hidden. `XBIN_URL` is transparently routed so `bx`/`curl` still reach
  xbind.
- **host** — shares the host network (LAN + host-local services visible). An
  admin escape hatch — or an org's, when its network sets say `host`.
- **none** — an isolated namespace with **no egress at all** (airgapped —
  xbind itself is unreachable). One exception, where the workspace has an
  LLM connector and the session holds an LLM key for it (D226,
  [llm.md](/docs/llm.md) §The network path): the session's relay then
  exists for one thing only — port 4180 of its gateway, forwarded to
  xbind's **LLM-only listener** (the three model routes for an LLM key,
  outside xbind's own handler). No other address answers, xbind's own
  listener is not forwarded, and every DNS query is refused. A person
  whose terminals hold no tile-API token (`termApi`) gets no LLM key, so
  no door; switch `terminals` or `agents` off (`bx llm sessions`) to keep
  the connector out of sessions altogether.

A session a terminal's **own token** opens (`bx agent run` in it) never
gets a scope that terminal doesn't reach: with none named it gets the
terminal's own — not the person's default, which may be wider — and a
wider one asked for is the terminal's instead (offline, one of the tile
owner's sets under the owner's network, and anything under host
networking count as within; host networking itself is never a token's).
So a terminal you narrowed to run something untrusted can't widen its
own reach by starting an agent beside it. It gets no GPU the terminal
hasn't either, and one terminal opens at most 32 such sessions a minute,
with 31 open at a time ([overview](/docs/overview/09-terminals.md)
§Agent sessions).

Note the contrast: a **terminal** on a personal tile defaults to public-
internet egress (you usually want to `git clone`, `go get`, `npm i`) — or
to the owner's personal network where they have one — on an org tile to
the org network, whereas a **backend** defaults to *no* egress until its
`net` interface is bound — or, on an org-owned tile with network sets, to
that org network (`org`), and on a personal tile whose owner has network
sets, to that personal network (`personal`, D88).

## Network egress

Egress is an **interface**, not an ambient capability. A backend requests a
`net` interface; the **owner binds** it to a provider (binding *is* the
authorization — a component can never self-bind). Providers include:

- the **`internet`** builtin — public internet only, through a userspace gVisor
  relay that terminates and meters every flow (`internet:<host|cidr>[:port]`
  narrows it to named destinations, D35);
- **`host`** / **`lan:<cidr>`** — host or a specific LAN range;
- **`org`** — the owning org's **network sets** (a workspace-admin-managed
  union of the forms above), live; the default for org-owned tiles that
  declare `net`, and the ceiling for whatever else they bind (docs/auth.md
  §Network sets, D54); **`none`** — explicitly no egress;
- a **provider tile** — a VPN, firewall, or router (e.g. the egress-approver or
  s3-archiver's upstream). Provider tiles are themselves clients of *their* own
  egress, so binding one to another **chains** them
  (client → firewall → VPN → internet) purely from the binding graph, no code.

**Networks for a manager's sandboxes (`sandbox-net`).** A tile that runs
sandboxes for others (a sandbox manager, [sandbox-manager.md](/docs/sandbox-manager.md))
shouldn't need the internet on its own backend just because its sandboxes
do. So it declares one request-side slot per *class* of network its
sandboxes may use — `"interfaces": {"internet": {"kind": "sandbox-net"}}` —
and an approver binds each class like a `net` slot, with the same rights
(workspace admin; an org admin within the org's allowance, D26; a personal
tile's owner within theirs, D88), the same deny row (D20) and, on org-owned
tiles, the same ceiling: every ref inside the org's network sets (D54).

- A class takes `none`, `internet`, `internet:<host|ip|cidr>[:port][,…]`,
  `lan:<cidr>`, `org`, `personal` or `set:<name>` (a workspace-admin act,
  D65). Never `host`, a provider tile, or a set that says `host`: a sandbox
  gets no host networking and has no route to the host or to xbind at all
  (every address the host delivers locally is refused, whatever the
  class). An address that reaches the host only through a NAT outside it
  — a cloud VM's public IP, mapped onto its private one — isn't the
  host's: a flow there leaves the host and comes back as any internet
  client's would, so `internet` reaches what the host serves publicly
  there, and nothing more.
  When `org` or `personal` resolves to rules that include `host`, the class
  keeps the other rules and says so.
- **Unbound is `none`.** A class has no org or personal default: it never
  quietly gets the org's network. The shell's bind prompt starts a class on
  `none` too, so an approver who clicks through grants nothing.
- **A class's `internet` is strict.** The sandbox-manager contract promises
  that `internet` reaches no private or local network, so for a sandbox it
  also excludes CGNAT (`100.64.0.0/10`, which Tailscale uses), benchmarking
  (`198.18.0.0/15`), reserved (`240.0.0.0/4`) and NAT64 (`64:ff9b::/96`,
  `64:ff9b:1::/48`) addresses — as a rule, as a hostname's DNS answer, and in
  the class's reported `reach` (a class bound to `lan:100.64.0.0/10` reaches
  that range and says `open`). A tile backend's own `net:internet` doesn't
  change: it still reaches those ranges.
- A sandbox selects `none` or `class:<slot>`; the class is resolved again
  at each start, through the same relay as a backend's egress. A class
  whose binding resolves to nothing (a set deleted or narrowed, a
  transfer) is listed as inert in `GET /api/xbin/bindings`, like a `net`
  slot.
- A class is **not the tile's own egress**: its `net` slot stays separate,
  and binding, unbinding or re-binding a class restarts nothing. A running
  sandbox whose class narrows is stopped with its state kept; one whose
  class widens gets the wider network at its next start.

The full interface model (request / provide / bind, plus `http` service
contracts and the `@archive` slot used by backups) lives in
[protocol.md](/docs/protocol.md); the design rationale is in
`docs/overview/11-interfaces.md`.

---

**See also:** [resources.md](/docs/resources.md) (what persists and where),
[auth.md](/docs/auth.md) (grants, principals, the vault),
[protocol.md](/docs/protocol.md) (interfaces, bindings, the full API).

## VM sandboxes — a kernel of your own (D89)

A terminal, an agent session or a backend can run in a **Firecracker
microVM** instead of sharing the host kernel. Inside, the workload is `root`
in its own Linux: docker/podman, kernel knobs and `apt` all work as on any
VM. Everything around it stays the same:

- **The same files.** Every mount a namespace sandbox would get appears at
  the same path in the guest, served from outside the VM. Read-only mounts are
  read-only; masked paths (`.xbin/`, `data/`, other homes) are empty; tiles
  you may not read aren't there. The file server runs outside the VM, under
  the host's enforcement, and a guest can't walk out of what it was given:
  each mount is opened once, as the VM's jail is built, and that is what the
  guest is served whenever it mounts it — a symlink put on its path later
  changes nothing, and a VM whose jail did not hand its mounts over open
  does not start (D257).
- **The same network.** The guest sits behind the same egress relay, under
  the same scope and grants. Root in the guest can reconfigure its own
  interfaces but can't widen what leaves. `$XBIN_URL` works as usual.
- **The same identity and API.** The terminal token or the backend's
  instance token, the gateway, grants, logs.

The namespace sandbox is still there, as the VM's jail (Firecracker runs
inside it with a bare root and five file capabilities). A VM escape lands
in a rootless sandbox that holds only the binds. xbind keeps VMs **off**
until the workspace has a VM policy: an admin turns them on for terminals,
backends and/or tile sandboxes in the admin console's **runtime →
sandboxes** tab (or with `PUT /api/xbin/vm/policy`), which
also sets the size per VM (default 2 GiB, 2 vCPUs), the number of VMs and a
memory budget. **The installer** (`deploy/install.sh`, fresh installs and
upgrades) **writes an "on" policy for a workspace that has none** — terminals,
plus backends and tile sandboxes where KVM is usable; where VMs would run
emulated (below) only terminals, since a backend's `"vm"` shouldn't silently
get a several-times slower VM — and never changes a policy an admin set,
"off" included (D110).
`GET /api/xbin/vm` says whether this host can run them and why not.

**Terminals.** The **⧉ VM** toggle in the terminal window's status bar restarts the
session in a VM (`?vm=1` on `/ws/term`). The prompt is up in about 0.2 s;
the very first VM on a workspace also builds the guest's image from the
base rootfs, which takes seconds. Root filesystem changes (`apt install`,
`/etc`) are kept on the tile's **VM disk**, a sparse image in the tile's
dev layer. It is shared by that tile's VM terminals, is separate from the
namespace terminals' layer (packages installed in one mode aren't in the
other), is wiped by Reset, and is not in backups. Host networking and GPUs
aren't available in a VM.

**Backends.** `"vm": true` (or `{"memory": "1G", "vcpus": 2}`, capped by
the policy) in `xbin.json` runs the backend in a VM
([elements.md](/docs/elements.md)). Its sockets live inside the guest and
are bridged, so the proxy, `XBIN_GATEWAY` and the SDK behave as usual.
Differences to design around:
- A first start takes about 0.4 s more (boot).
- A tile with `sqlite`/`filesystem` resources stops its old generation
  before the new one starts, so there is a short gap on reload. So does the
  reload that puts its backend into a VM, and the one that takes it out.
- `setup` can't be combined with `vm` yet: install at start, you're root.
- Host networking, provider links and GPUs are refused.
- Without the admin's switch, or where VMs can't run at all, the backend
  fails with the reason — it never falls back to the namespace sandbox.
- **Tile deployments** each run their own guest, and every guest is charged
  to the tile, so VM usage stays per tile. The primary comes first: a
  non-primary deployment's VM start is refused while it would leave less
  than one VM and the primary's guest memory free in the workspace's VM
  limits (`the workspace's VM memory budget (N MiB) has no room left for a
  non-primary deployment: M MiB stays free for the tile's primary …`, or the
  same about the VM count), and when the limits can't admit the primary's
  own start, xbind first stops that tile's non-primary VM backends.
- A VM backend that never listens fails its health check after 60 s (180 s
  emulated) like any other, and its log (`bx logs <tile>`) then ends with a
  **VM dump**: what the guest was doing — file requests still
  waiting on the host, every guest process with its kernel stack, the guest
  agent's goroutines (or that it didn't answer) and the guest console.

**Files** reach the guest as FUSE filesystems over vsock, and the guest
caches them hard: repeated work (`git status`, `find`, a rebuild, re-reading
files) runs at nearly local speed. The *first* touch of each file or
directory costs a round trip to the host (~0.1 ms), so a cold `grep -r` over
a huge tree, `npm install` into the tile or unpacking thousands of files is
several times slower than in a namespace terminal. Keep bulk data on the VM's
own disk (anything outside the tile dir and `$HOME`: `/root`, `/tmp`,
`/var`), where it's local. Edits made outside the VM (the browser editor,
another terminal) show up at once, but a file watcher *inside* the guest
doesn't hear about them; use polling there.

**The base image's special modes** (D182). The rootfs reaches a host as a
directory an unprivileged unpack made, without the image's setuid, setgid
and sticky bits — on purpose: no setuid-root program sits in xbind's
install directory, and a namespace sandbox runs with no new privileges
(`NO_NEW_PRIVS`), where those bits mean nothing. A VM guest is a machine of
its own, so it gets them back at every boot: the image lists them in
`/etc/xbin-rootfs-modes` (`<mode> <uid> <gid> <f|d> <path>` a line, the
Dockerfile's last step), and the guest stacks a small in-memory layer with
those files, moded and owned as listed, over the image, and gives the
listed directories their modes while they still have the unpacked ones. So
`sudo`, `su`, `passwd` and `mount` are setuid and `/var/tmp` is sticky, as
the image built them. The VM disk isn't written for the files: one the
sandbox replaced itself (`apt`) stays its own, and a rebase finds the newer
base's. An image without the list boots as before. An image of your own
`FROM` the base that adds setuid programs runs the same step again, last.

**Devices for the guest's other users.** `/dev` is a fresh devtmpfs at
every boot and the guest runs no udev, so its nodes are root's (`/dev/fuse`
and `/dev/net/tun` are 0600). A root that wants some of them usable by
other users lists them in `/etc/xbin-vm-devices`, `<mode> /dev/<node>` a
line, and the guest sets those modes at every boot, before anything runs —
character devices in that devtmpfs only (no symbolic link, no other mount
on the way), permission bits only. `0666 /dev/fuse` and `0666
/dev/net/tun` are what a distribution's udev rules give and what rootless
podman needs; the coding-sandbox template writes them for an image whose
user may `sudo`. Being the sandbox's own file, it grants nothing its root
couldn't.

**Host requirements:** KVM (`/dev/kvm` usable by the xbind user — the
installer adds it to the `kvm` group; a cloud VM needs nested
virtualization) and the release bundle's `firecracker`, `vmlinux`,
`xbin-vmagent` and `mkfs.erofs`. Decision: D89.

**Without KVM — emulated VMs.** Most small cloud VMs offer no nested
virtualization. There, xbind runs the same guest under QEMU's software
emulation instead of Firecracker: the same kernel, image, files, network
policy, VM disk and isolation, and nothing to configure — `GET /vm` and the
terminal's VM toggle say `emulated` and why. It is much slower: roughly 5×
on process-heavy work and up to ~20× on pure CPU work, and a boot takes about
2 s. Good for a shell that needs root or its own kernel; a poor fit for heavy
builds. The QEMU is minimal and static (the microvm board, virtio-mmio block,
net, balloon and vsock only; no PCI, display or user networking), runs in the
same namespace jail as Firecracker would, and adds its own seccomp filter;
it is a larger program than Firecracker, which is the price of not needing
KVM. `XBIN_VM_ACCEL=kvm` never emulates. The bundle's
`qemu-system-x86_64` (with `qemu-bios-microvm.bin` and `qemu-pvh.bin` beside
it) and `vhost-device-vsock` are the extra pieces; x86_64 hosts only.
Decision: D90.

**Tile sandboxes.** A manager tile (one a workspace admin granted
`cap:sandboxes`, [auth.md](/docs/auth.md)) may run its sandboxes in VMs
when the policy's **`tiles`** switch is on. Their VMs count against the
workspace's VM count and budget like any other, and also against
**`tilesBudgetMiB`** (default: half the budget; at most the budget), so
tile sandboxes can't starve people's VM terminals. Where VMs would run
emulated, a tile's VM sandbox also needs **`tilesEmulated`**; without it VM
mode is reported unavailable with the reason, and never replaced by a
namespace sandbox. Turning `tiles` off, or `tilesEmulated` off while VMs
are emulated, stops the running ones (their disks are kept). The installer's
fresh policy turns `tiles` on where KVM is usable; a policy written before
tile sandboxes existed (no `tiles` field) has them follow `backends` — on
wherever VM backends are — until an admin sets `tiles` itself.
`PUT /api/xbin/vm/policy` merges its body onto the stored policy, so a
script or an older admin console that leaves a field out never resets it.
Decision: D120.

**Seeing them.** xbind keeps one list of every sandbox it runs — each
backend generation, terminal and agent session — with its tile, user, how
it is isolated (VM, namespace sandbox, or none without `--isolate`), the
VMM a VM got (KVM or emulated), its reserved memory and vCPUs, its cgroup
and its VM disk, and a short history of what the sandbox layer refused or
failed at (a policy switch, the VM budget, missing pieces, a VM that died at
boot). The admin console's **runtime → sandboxes** tab shows it with the
host's health (isolation tier, guards, whether VMs can run and what is
missing), the VM budget in use per tile (and the tile sandboxes' share of
it) and the VM policy editor, and every tile sandbox definition under its
manager tile — stopped ones and a removed tile's too — with stop, delete
and the sandboxes policy editor. A session on several tiles
([several-tiles.md](/docs/several-tiles.md)) is one sandbox, in the group
*Multi-tile* and not under any of its tiles, and *Stop* on a terminal's or
an agent session's row ends it;
`GET /api/xbin/sandboxes` is the same for scripts (admin). A tile's rows
are grouped by tile deployment: `main`'s backend rows keep their ids, and
another deployment's are `backend+<name>:<key>:g<gen>`, naming it, with the
refusals of its starts (the VM rule above, the non-primary caps) in the
failure list. A VM backend's
pid, namespaces and RSS in the runtime views are its host-side jail's: read
its cgroup line for what the VM uses. Decision: D112.

## Tile sandboxes — a manager tile's own sandboxes (D120)

A **manager tile** — one that serves coding sandboxes to other tiles
([sandbox-manager.md](sandbox-manager.md)) — can have xbind run them:
its backend holds **`cap:sandboxes`** (only a workspace admin approves it)
and defines and drives them through `/api/xbin/sandboxes/…`
([protocol/sandboxes.md](/docs/protocol/sandboxes.md)). They need `--isolate`.

- **Two modes, the manager's choice per sandbox.** `namespace` is the
  terminals' restricted sandbox: `apt` works, nested containers don't.
  `vm` is a microVM with its own kernel, where docker works, its state on
  its own sparse disk (`diskGiB`). It runs while the VM policy's `tiles`
  is on (and, where VMs are emulated, `tilesEmulated`; §VM sandboxes), and
  its VM counts against the VM budget and `tilesBudgetMiB`. A VM that
  can't start never falls back to a namespace; one whose VMM dies ends
  with the tail of its console in `stateDetail`.
- **No xbin identity inside.** A tile sandbox gets no token, no gateway
  socket and no route to xbind; `XBIN_*` variables are refused in its
  definition (and in a command's `env`, but for the LLM connector's
  address and key, `XBIN_LLM_URL` and `XBIN_LLM_KEY`). One door opens when
  its manager asks at create (`net.llm`,
  D226): a port of the sandbox's own gateway, forwarded to xbind's
  **LLM-only listener** — a unix socket in xbind's run directory that
  serves the LLM connector's three model routes to the holder of an LLM
  key and nothing else, outside xbind's own handler, so no other route
  and no other credential exists there ([llm.md](/docs/llm.md)). The
  relay's deny of the host and of the gateway's network stands for
  everything else. Its network is `none` unless the manager gives it one of its
  **sandbox-net** interface slots, which an approver binds — the manager's
  own backend needn't hold that network.
- **Mounts** are the manager's own `filesystem` resources, declared in its
  `uses` (a reader's read-only), and its code, read-only. Paths in file calls resolve inside
  the sandbox, never on the host.
- **Commands** run as sessions of xbind's agent in the sandbox, each in
  its own process group, with an environment xbind builds (`IN_SANDBOX`,
  `SANDBOX_ID`, `SANDBOX_NAME`, `HOME`, the definition's `defaults.env`) —
  never the agent's or xbind's own. A terminal on one reaches a person
  only through the manager, and D88's `noTerminal` holds for the person
  the manager names.
- **Definitions are xbind's** (`data/sandboxes.json`), validated again at
  every start; the policy (`.xbin/sandboxes/policy.json`, admins) caps what
  each tile holds. Every start is booked against those caps and the
  workspace's `total` (429 over one), none starts while the workspace disk
  is low, an idle sandbox is stopped after its `idleStopMin`, and a policy
  file that can't be read keeps every tile sandbox off until an admin
  saves the policy again. The admin console lists every tile sandbox, and
  an admin may stop or delete one — never exec into it.
- **Contained like the rest.** A running namespace sandbox has its own
  cgroup (its memory + 128 MiB, no swap; its pids; its vCPUs as a hard
  cap) inside one cgroup for every tile sandbox, capped by the policy's
  `total`; its relay caps its connections, and all the relays share one
  budget, so no sandbox spends xbind's descriptors. A VM sandbox's cgroup
  holds its guest memory plus the VMM's (192 MiB, 512 emulated), 512
  processes and one CPU more than its `vcpus`. Its state is written only by
  the sandbox and measured and removed only by a confined tool, never
  walked by xbind. xbind's death ends every tile sandbox; each ends
  `stopped`, with why in `stateDetail`.
- **They follow the workspace.** A running tile sandbox is stopped, state
  kept, when its manager tile is disabled, offloaded or removed, loses
  `cap:sandboxes`, or no longer holds a mount as it was bound, and before
  the vault's decrypted views go at a seal. Its disk is measured: a tile
  past `perTile.diskGiB` has its largest running sandbox stopped, and while
  the workspace disk is low starts are refused and the tiles holding most
  are stopped first. Those bytes count for the disk pressure below, never
  against a scope's quota. Backups carry the definitions only.

## Resource limits (blast-radius containment)

The workspace is shared, so one clumsy or runaway tile must not be able to take
it down. Under `--isolate` (and wherever xbind's cgroup is delegated) each tile
backend is capped so it degrades *itself*, not the box:

- **What they need** — a cgroup of xbind's own, delegated to it: the installer's
  unit has it (`Delegate=yes`), and nothing else may run in it. xbind leaves it for
  a leaf (`init`) before it starts anything, so that the tiles' leaves can have
  limits. Where they can't, its log says so at every start (`tiles run without
  memory and process limits`, with the reason), and so does the admin console's
  Sandboxes tab (*tile limits*).
- **Memory** — `memory.max` 2 GiB by default, and no soft ceiling under it
  (`memory.high` is left at `max`, D306: over a soft ceiling the kernel
  only throttles and reclaims, and on a host without swap a process that
  holds more than it never gets back under — it stalls for good, killed by
  nobody). Over-budget → the tile's own process is OOM-killed and
  crash-loop backoff kicks in; nothing else is touched. The kill is
  recorded: the backend log says `OOM-killed at memory.max …`, a crash
  loop's error says so, and an alert asks the approvers to raise the cap
  (*Asking for more*, below).
  **While two versions run** — a save, a deploy, a grant or a restart starts
  the new one beside the old, which stays until its answers are over (30 s at
  most) — each has the limit for itself: the leaf's `memory.max` is the sum,
  from before the new one joins until the old one is gone, then the tile's own
  again. It adds up three at most, however fast a tile is saved. What you see
  as the limit is the tile's own number all along; the memory in use counts
  every version. A new version that needs more than the limit before it
  answers, all its processes together, is stopped, and the old one goes on:
  the backend log says so, the approvers get the same alert as for a kill, and
  a raise starts it. Where the machine can swap it is let through, slow; and
  where no old one serves, it is started and the kernel judges it. `pids.max`
  and the CPU share stay one for all.
- **When the machine itself has no memory left** (or the cgroup that xbind and its
  sandboxes are in: a container's limit, a unit's `MemoryMax`), the kernel ends a
  process somewhere. Whatever runs in a sandbox has a higher score for that than
  xbind, by a quarter of the memory (`oom_score_adj` 250 above xbind's own), so it is
  a backend, a terminal or a build, not xbind with the whole workspace. A person's
  instance of a tile that keeps people apart has as much again (500), so where hundreds
  of them filled the memory it is one of them, not somebody else's tile. Inside a
  cgroup of its own that changes nothing: all in it have the same. The backend's log
  says `ended by the kernel: the machine had no memory left`, an alert names the tile
  for an hour, and nobody is asked to raise that tile's limit. It starts again when it
  is used. xbind's unit has `OOMPolicy=continue`, so systemd leaves xbind running when
  one of its processes is ended; keep that in a unit of your own.
- **Processes** — `pids.max` `max(512, ncpu×8)`: a fork bomb hits its own
  ceiling. This is also the practical cap on **namespace/mount exhaustion** —
  every user/mount/pid namespace needs a process, so `pids.max` bounds how many
  a tile can create. (Linux's own `user.max_*_namespaces` / `fs.mount-max`
  sysctls are the coarse, hierarchical backstop if you want a hard ceiling; we
  don't touch them by default.)
- **CPU** — `cpu.weight` (fair share): under contention every tile gets an equal
  slice, but an idle box lets any tile burst to all cores (no hard `cpu.max`). A
  Go backend starts with 16 of them on a server with more, unless its code
  asks for another number ([elements.md](/docs/elements.md) §Runtimes &
  backend lifecycle, *Small by default*).
- **Tile deployments** — a tile keeps one cgroup leaf, `comp-<key>`, while it
  runs only `main`. When it first runs another deployment, its generations
  move under a per-tile parent, `tile-<key>/d-<deployment>/backend`: the
  tile node has one flat leaf's CPU weight, so deployments never enlarge a
  tile's share of the machine; inside it the primary's node weighs 100 and
  every other deployment's 50; each deployment's backend leaf carries its own
  memory and pids caps (the tile's — raised, if a raise was approved —
  unless a tile manager lowered them) and
  no cap is shared above the leaves. `main` moves at its next generation; its
  old one drains in the flat leaf. Empty per-tile subtrees a crashed xbind
  left are removed at boot. The resources tab's tile totals include every
  deployment, and a limit alert names the deployment whose leaf hit its cap.
- **Disk** — each scope's resource storage is capped at **50 GiB** by
  default; over it, its API resource writes (kv/blob) get `507`, with an
  alert from 90 %. When the data partition drops below
  **10 % free**, the biggest users are write-blocked too, to hold the reserve.
  Directly-mounted resources (sqlite/filesystem) can't be write-blocked at the
  API — they count toward the quota and raise an alert, but stopping them is the
  admin's call. Tile sandboxes' state counts toward the pressure (who holds more
  than a fair share) but never toward a scope's quota; under low disk their
  starts are refused and the biggest tiles' running namespace sandboxes are
  stopped (see above). A tile deployment's data beyond `main` is its own quota
  bucket, at the scope quota or a lower per-deployment limit (the lowest among
  the tiles sharing it, set on the scope's root tile), and non-primary data is
  write-blocked first when the disk is low. A tile's checkpoints, fetch
  remote, extracted trees and build artifacts count against a **10 GiB**
  per-tile quota: an alert at 90 %; when it is full, new checkpoints and
  extractions are refused (`507`) and running deployments keep serving.
- **Sessions** — terminals and agent sessions together: 32 open per
  person and 64 in the workspace by default, so one person can't exhaust
  the pool; the people who govern the workspace and its orgs set others
  (*Sessions per person*, below).

`XBIN_LIMIT_MEM` / `XBIN_LIMIT_DISK` set the defaults.

### Sessions per person (D320)

Every terminal and every agent session is a sandbox — its processes, its
tile's overlay, an egress relay, its scrollback in xbind's memory, and for
an agent a coding agent's runtime — so how many are open at once is
limited, per person and in all. Terminals and agent sessions are **one
pool**, counted per person: a tile agent that a person's workspace agent
starts counts for that person; the root token is a person like any other
here (its sessions count together under the default for each person — a
limit set for an account never names it).

| Scope | Setting | Who sets it | Default |
|---|---|---|---|
| workspace | sessions per person — everyone's default | a workspace admin | 32 |
| workspace | a named person's own limit (replaces the default for them) | a workspace admin | none |
| workspace | all sessions of the workspace together | a workspace admin | 64 |
| org | sessions per person on the org's tiles | an admin of the org, or a workspace admin | none (no cap beyond the workspace's) |
| org | a named person's own limit on the org's tiles | an admin of the org, or a workspace admin | none |

- **Every limit that applies holds.** A new session for person U on a tile
  org O owns needs the workspace's total below its limit, U's sessions in
  the workspace below U's limit there (their own, else the default) and,
  when O sets one, U's sessions on O's tiles below U's limit in O (their
  own there, else O's for each person). An org only narrows what the
  workspace allows. A session on a tile no org owns counts for the
  workspace alone. A session counts on the org that owns its tile **now**:
  a tile moved to another org takes its open sessions with it.
- **A lower limit ends nothing.** It refuses new sessions until fewer are
  open.
- **The refusal says which limit, whose, and what to do**, e.g. "you have
  32 terminals and agent sessions open, the limit for each person in this
  workspace (xbin's default): close some, or ask a workspace admin to
  raise it", or "…open on Sales's tiles, Sales's limit for each person
  (set by an admin of Sales): close some there, or ask an admin of Sales
  to raise it". An agent session's start answers it as `409`; a terminal
  whose start is refused says it in the terminal (it asks `GET
  /api/xbin/limits/sessions/mine?tile=` for the words).
- **The limits a terminal's token opens follow the person's.** `bx agent
  run` in a terminal opens at most the person's workspace limit − 1
  sessions at a time and their limit a minute (D311): raising a person's
  limit raises what their scripts may open.
- **Bounds.** Whole numbers from 1 to 1024 — a typo guard: 1024 sessions
  is past what any one host holds. A default for each person above the
  total is allowed (the page says so): the total holds first.
- **Where.** `/xbin/limits` and the admin console's runtime → limits tab
  show a Sessions section per scope — the default and the total with the
  use beside them, and the people with sessions open now (or a limit of
  their own), the limit that applies and where it comes from (default,
  own, org), with an inline edit of a person's own limit and "Back to the
  default"; an org admin sees and sets their org's alone, and anyone reads
  their own. `bx limits sessions` does the same; the routes are in
  [protocol/orgs.md](/docs/protocol/orgs.md) §Open sessions per person.
  Every change is audited (who, what, old → new).
- **Where it lives.** `data/session-limits.json`: xbind's own, plain JSON
  (a sealed vault doesn't stop it), written only once someone sets
  something; absent, the defaults hold. A person's rule is bound to their
  account and an org's to the org: deleting either drops them, and a later
  account or org given the same id inherits nothing. A file xbind can't
  read leaves the defaults in force (never "no limit"), is logged, is said
  on the page and is never overwritten — fix or remove it by hand. An older
  xbind ignores the file: the built-in 32 and 64 hold there.

### Sandboxes that are no session (D354, D356)

Two kinds of sandbox xbind starts for "Diagnose context" are no session:
no list, directory, status bar or history shows them, they hold no build
of their tile (D344), they say nothing to anyone, and they count against
no person's session limit — each kind is bounded on its own instead.

- **A trace reader** reads an ended xbin Agent session's trace: xbin
  Agent's program started again in that session's sandbox — its tile, its
  home, its partition, as a resume would open it — in a read-only trace
  mode: no model, no key, network none, no tile API, the session's database
  opened read-only but for the one write of an analysis xbind hands it
  (below). One per past session, 2 per person, 8 in all; it ends 60 s after
  its last read ([protocol/trace.md](/docs/protocol/trace.md)
  §Transports).
- **An analysis's session** runs one "Summarise" or "Why?" of a tile agent
  session's trace for its person: xbin Agent's program in its analyst mode,
  in a sandbox of its own that holds **nothing of the workspace** — the
  base image with an ephemeral upper, xbind's `bx` and the program
  read-only; no tile, no home, no instruction file — with network `none`
  but the LLM connector's door, a key of its own metered to the asker, no
  tile API token and no xbind URL. Its conversation lives in the program's
  memory: nothing it read of the trace is written to any disk. Its one MCP
  server is xbind's door, which offers it the analyst's tools alone — each
  reading only the one trajectory the analysis was admitted to — and
  nothing else (it is offered no other door tool, and no other session is
  offered its tools). It asks nobody anything, and it ends with its
  analysis — written, stopped, past its ceiling or its 15 minutes, its
  person signed out, disabled or deleted, the vault sealed under it. At
  most 3 per person, 2 per session analysed, 8 in all
  ([protocol/agents.md](/docs/protocol/agents.md) §The analysis session).

### Asking for more (D203)

A tile that needs more than the defaults asks in its manifest — `"limits":
{"memory", "disk", "sandboxes": {"memory", "vcpus", "disk"}}`, and a VM
backend's `"vm"` sizes above the VM policy ([elements.md](/docs/elements.md))
— and a human decides: a workspace admin, or an admin of the org that owns
the tile up to the org's per-tile ceiling ([auth.md](/docs/auth.md)
§Ownership). Until then the default applies; an org admin sees an ask
above the org's ceiling greyed, with the ceiling named. A tile that meets a cap (an
OOM kill, a new version too large for the memory limit, a full quota, a
sandbox refused or stopped at its tile's total) gets an alert that offers to raise it by +25 %, +50 % (pre-selected) or
+100 %. The prompt shows on the tile's window, the shell's banner, its ⚙ →
Limits, the admin console's runtime → limits tab, the `/xbin/limits` page
(served by xbind, so it works with any scaffold) and `bx limits`. The hit
stays until a decision on that kind or an approver dismisses it.

- **What fits.** A raise from *e* to *v* fits when *v − e* is at most the
  free room — `MemAvailable` (within xbind's own cgroup), or the data
  partition's free space — less a 10 % reserve and less what other tiles
  were granted above their default and don't use. A tile at its default
  promises nothing: the default is a fair share, not a reservation. A
  choice that doesn't fit is greyed with that arithmetic; a workspace admin
  may override it. vCPUs only meet the host's count: they are shared by
  weight. Every decision is re-checked under the store's lock.
- **When it applies.** A memory raise resizes the running backend's leaf
  at once (`memory.max`); a crash-looping tile restarts, and so does one whose
  new version was stopped for its size (a deploy that failed for it is asked
  for again). A lower value — a revert — waits for the backend's next start,
  so an edit never OOM-kills it. Every deployment and every person's
  partition gets the raised cap, each its own (never one shared cap). A
  disk raise lifts the `507` within seconds (the disk monitor rescans). A
  sandbox grant raises the manager's total and one sandbox's maximum at the
  next start of a sandbox. A VM's size applies at its next start; the
  approver may restart it at once.
- **Not detected (yet).** An OOM inside a VM guest is the guest kernel's
  and invisible to xbind. A backend leaf has no `memory.swap.max`, so on a
  host with swap a backend over its cap swaps rather than being killed (as
  before).
- **Where it lives.** Decisions and hits are in `data/tile-limits.json`
  (xbind-owned, never the tile's; unreadable, every tile has its defaults
  and admins get an alert); an org's ceilings in `data/users.json`.

**Backend hardening.** A tile backend needs no privilege, so it runs with **all
capabilities dropped** and a **seccomp block-list** of system-damaging syscalls
(mount family, module load, kexec, reboot, ptrace, bpf, keyrings, device nodes,
clock/quota), and gets no socket of the kernel's ciphers (`AF_ALG`). A wedged or
buggy tile can't reach past its own process. The next release adds io_uring and
new user namespaces to the list ([Kernel interfaces closed to a
backend](#kernel-interfaces-closed-to-a-backend)). Terminals
are different — they keep capabilities (for `apt`, nested namespaces) and rely on
the narrower mount/read guards above.

**Alerts.** At-limit and blocking events (a tile over disk quota, low workspace
disk, a tile OOM-killed or at its pids cap) surface as `GET /api/xbin/alerts` and
show as a banner in the **workspace shell** (system-wide notices to everyone)
and the **admin console** (all of them). So an operator sees a degrading
workspace immediately, not after it breaks.
