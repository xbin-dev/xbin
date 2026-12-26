# coding-sandbox — the builtin sandbox manager

A **sandbox manager** (docs/sandbox-manager.md, D115): it serves the
`sandbox-manager` contract, protocol 1, to the tiles bound to it — the agent
(a conversation works in a sandbox), `sandbox-terminal`, any tile — and runs
their sandboxes on a **backend**: xbind's own tile-sandbox runtime by default
(VMs where they run, docs/protocol.md §Tile sandboxes), or whatever a copy
adds (a cloud's API and ssh: AGENTS.md). Each copy of this template is a
manager of its own, with its own images, sizes and quotas (D122).

The contract is the manager's whole face to consumers; this page is what it
adds, the tile's own page, and the operators' API.

## Wiring

```sh
bx template new coding-sandbox as apps/coding-sandbox
# an admin approves cap:sandboxes (the tile's pending grants)
bx bind apps/agent sandboxes+=apps/coding-sandbox     # a consumer
bx bind apps/coding-sandbox internet=internet          # sandboxes may reach the internet
bx bind apps/coding-sandbox open=lan:10.42.0.0/16      # …and, as `open`, a network of yours
```

- **`provides.sandboxes`** — `{kind: http, service: sandbox-manager, role:
  consumer}`. The binding grants the consumer the `consumer` role, which
  reaches `/sbx/*` only.
- **`uses`** — its sqlite `db` and **`cap:sandboxes`** (xbind's tile-sandbox
  runtime; only a workspace admin approves it, docs/auth.md).
- **`interfaces.internet` and `interfaces.open`** — `sandbox-net` classes: the
  networks its *sandboxes* may use, never its backend's own. A consumer is
  offered `internet` while the `internet` class is bound to the public
  internet (reach `internet`), and `open` while the `open` class is bound to
  anything; unbound, both are left out and sandboxes get `none`
  (docs/overview/12-egress.md §Sandbox network classes). A sandbox's `egress`
  is its class's word, or its reach when that is wider — it never claims
  less than it can reach.

## Who is asking

As the contract says: the consumer is `X-XBin-From`; a person is verified
(`X-XBin-User`, a page's call) or asserted (`Sbx-User`, a backend's call).
A **partitioned** consumer's user partition is a consumer of its own —
(`X-XBin-From`, `X-XBin-Partition-Id`), its person verified — and its
global instance is the consumer as before (hello's caps say `partitions`;
the contract's §Partitioned consumers). A call whose partition headers
don't agree, or that names a person other than its user partition's, is
`403 not-allowed`.
`/sbx/*` admits the `consumer` role and the tile itself (its own page is a
consumer of its own). **Operators** — the tile's owner and
the people with write access to it — use `/ops/*`: they see every
sandbox's metadata and run its lifecycle (start, stop, delete, snapshots)
within the quotas they set. They never change who may use a sandbox: its
`visibility`, `members` and `shares` change only through its home consumer
(that consumer's backend, or its verified owner there). No route reads or
writes a sandbox's contents except as a consumer that may use it.

**The tile's own page** is a consumer like any other, with one more rule
(docs/auth.md, D29's rule for mutating endpoints): its calls run at the
tile's own role, so a change needs the verified person's **write** access
to the tile (write or terminal). With read access a person may look: hello,
the list, a sandbox, a running sandbox's files and trees, its execs and
their output, its snapshots. Every change is `403 not-allowed` before it is
routed: create, PATCH, DELETE, start and stop, run, execs and their stdin,
signals and resizes, terminals (both `tty` routes), stdio sockets (one
writes its exec's stdin) and every other WebSocket upgrade (a port's
too — the ports route refuses this page's readers altogether), file
writes, moves and removes, `PUT …/tar`, and taking, restoring or deleting
snapshots. A read
never starts a stopped sandbox for them: that is `403 not-allowed` too, and
`409 state` while one starts. Calls from every other consumer are as the
contract says, whatever the person's level on this tile: the contract
trusts its consumers.

## What it adds to the contract

- **Ids.** A sandbox's contract id is `sb-<10 hex>`; the substrate's
  sandbox behind it has a name of its own, never shown to consumers. Errors
  that name it are rewritten to the id, and so are a clone's errors that
  name its source; an image's template sandbox is `image:<id>`. Exec and
  snapshot ids are the substrate's.
- **Its own table** (the `db` resource): per sandbox the id, runtime name,
  name, image, size, egress asked, owner, visibility, members, shares,
  labels, layout, whether its user may sudo, version and an overlay state
  (`creating`, `deleting`, `error`); create and snapshot `clientId`s (per
  consumer; per consumer and sandbox — a user partition is a consumer of
  its own); the built images;
  the config. Execs and their output are the
  substrate's; exec `clientId`s are deduped in memory, and passed to the
  substrate prefixed with the consumer, so two consumers of a shared
  sandbox never collide.
- **`version`** is the manager's: it grows with every change the manager
  makes — PATCH, start, stop, an auto-start, a restore.
- **Creating.** A plain or cloned sandbox is made before the create answers
  (`running`, or `stopped` with `start: false`). The first sandbox of an image
  with a setup script waits for the image to build: the create answers after
  at most `?wait=` seconds, `creating` until it is done (poll `GET`); a build
  that fails leaves the sandbox in `error`, its `stateDetail` the script's
  last lines. A restarted manager finishes creations and deletions it left.
- **Starting.** A stopped sandbox starts on a command, a file operation or a
  terminal, as the contract says; the manager starts it itself first, so the
  start counts against the quotas (`429 limit` when over). The first start
  makes the workdir and home, and makes the layout's user the image's
  account of its uid, as `usermod -l` would: the uid's entry renamed (its
  home and shell the layout's; else one added), its group and group
  memberships following. So `id -un`, the prompt and a tool reading the
  home from the account database (OpenSSH's `~/.ssh`) agree with `USER`
  and `HOME`. A name the image gives another uid stays the image's.
- **Inside.** Every command runs as the layout's user (uid/gid) with `HOME`,
  `USER`, `IN_SANDBOX=1`, `IS_SANDBOX=1` (the spelling coding agents check —
  Claude Code; part of the sandbox's defaults, so one made before it has it
  from its next rename), `SANDBOX_ID` and `SANDBOX_NAME`; `cmd` runs in the
  layout's shell. A terminal's command also gets `TERM`, `COLORTERM` and
  `LANG` (the runtime's, docs/protocol.md §Tile sandboxes). On a substrate
  that runs everything as root (the runtime's `users: root`), the user is
  root at `/root`. The user may become root with `sudo` only where its
  image says so (`sudo`, §Images) — in a VM sandbox on KVM, never a
  namespace one or an emulated VM.
- **`caps`** are the substrate's (`exec`, `files`, `tar`, `tty`,
  `snapshots`, `clone`, and `ports`, `stdio` and `llm` where xbind serves
  them — `llm`: `POST /sbx/sandboxes {llm: true}` gives the sandbox the
  workspace's LLM connector, and its row names the address, `llm.url`;
  docs/sandbox-manager.md §The LLM connector in a sandbox);
  `archive` isn't offered yet (its routes answer 501). Hello's also carry
  `partitions`, the manager's own (a sandbox's `caps` never do).
- **stdio** (docs/sandbox-manager.md §stdio): `POST …/execs {split: true}`
  keeps a non-tty exec's stderr apart (`…/output?stream=stderr`, the
  exec's `errTotal`), and `GET …/execs/{eid}/stdio?since=&errSince=` is a
  relay of the runtime's stdio WebSocket, checked as an exec is — the
  consumer (a user partition is its own), the person rules — its frames as
  the runtime sends them (the exec ids are the runtime's). Offered while
  the runtime's `caps` carry `stdio` and the backend serves it
  (`StdioBox`); otherwise `split` and `stream` are ignored, as by any
  manager without it, and the route answers 501.
- **Ports** (D135): `ANY /sbx/sandboxes/{id}/ports/{port}/{path…}` is
  checked as an exec is — the consumer (a user partition is its own), the
  person rules; this page's readers get `403 not-allowed`, whatever the
  method — then forwarded to the runtime's ports route (the SDK's
  `PortRoute`), the consumer's escaped path and query unchanged. A
  stopped sandbox is 409 `state`, never started for it. Offered while the runtime's `caps` carry `ports`
  (an xbind from before D135 doesn't: the route answers 501). A sandbox
  whose in-box agent predates ports (it started under an older xbind, or
  from a VM image from before them) makes the runtime answer 501
  `unsupported` on the route; the manager then reports it
  **`restartNeeded: true`**, its `stateDetail` saying why, until it runs
  again (the substrate's `started` after that answer) — a restart brings
  today's agent.
- **`usage`** (D215, docs/sandbox-manager.md §The sandbox): a running
  sandbox's CPU and memory, the substrate's passed on as it gives them —
  on xbind, its `SandboxInfo.usage`, the sandbox's cgroup read once a
  minute, the last hour kept: `{at, cpuPct, memBytes, memMaxBytes?, pids,
  series?}`. `GET /sbx/sandboxes/{id}` carries its `series`; the list and
  every other answer carrying a sandbox (create, PATCH, start, stop, the
  operators' `/ops/state`) leave the series out. Absent before the
  substrate's first reading, once stopped, on an xbind without cgroup
  delegation or from before it, and on a backend that doesn't measure.
- **`execsRunning`** and **`diskBytes`** on every answer carrying a sandbox:
  how many commands run in it now, and what it takes on disk, the
  substrate's figures. Left out at 0. The app's view asks before it stops a
  sandbox something runs in, and stops another at once.
- **`hello.limits`** are the substrate's, with `sandboxes` the caller's
  effective count quota, plus (additive) `running`, `memMiB`, `vcpus` and
  `diskGiB` — 0 is no fixed limit. `hello.notes`, when present, says what
  isn't offered and why.

## Images

An image is the substrate's base plus an optional **setup script**:

```jsonc
{"id": "node", "title": "Node 22 + pnpm", "tools": ["git", "node", "pnpm"],
 "setup": "apt-get update && apt-get install -y nodejs npm && npm i -g pnpm",
 "buildEgress": "internet",
 "harnesses": [{"id": "claude"}, {"id": "codex", "login": "codex login --device-auth"}]}
```

`tools` and `harnesses` are what hello says of the image — the operators'
word, nothing checks it. **`harnesses`** are its coding agents that speak
ACP, `[{id, title?, argv?, login?}]` (docs/sandbox-manager.md §hello: ids
of the grammar above, once each; `argv` the adapter's command; `login` a
one-line shell command that signs it in at a terminal). A new manager's
`base` lists the four xbin's base rootfs installs:

| id | title | argv | login |
|---|---|---|---|
| `claude` | Claude Code | `claude-agent-acp` | `claude auth login` |
| `codex` | Codex | `codex-acp` | `codex login --device-auth` |
| `gemini` | Gemini CLI | `gemini --acp` | `NO_BROWSER=true gemini` |
| `opencode` | OpenCode | `opencode acp` | `opencode auth login` |

— signing in without a browser in the sandbox (a URL to open and a code to
paste back, a device code), whose login callback on the sandbox's
`localhost` a person's browser couldn't reach. Claude Code's is `claude
auth login` (D178: one sign-in, a link and a pasted code; `claude /login`
signs a fresh home in twice, through its onboarding first). A manager made
before 2026-09-30 advertised `claude /login`, one made before 2026-10-01
`CLAUDE_CODE_REMOTE=1 claude /login`; both still sign Claude Code in. A saved config keeps
the harnesses it was saved with, logins included: one saved before them lists none (a consumer
then probes for the agents it knows), until an operator adds them. The
page's image editor keeps an image's harnesses; `PUT /ops/config` sets them.
A sign-in's credentials stay in the sandbox's home, for everyone the
sandbox serves and its clones (docs/sandbox-manager.md §hello,
§Partitioned consumers), and `argv` and `login` run beside them: the
operators who set them are in the trust base of every person who uses
these agents. A consumer's advertised `login` is what its terminal sign-in
runs (the agent template: D179, over its own default). The agent template
also signs Claude Code in without a terminal (its guided sign-in, D179):
`claude auth login --claudeai` as a non-`tty` exec with `stdin`, or
`claude setup-token` as a `tty` exec at 1000 columns for a person's saved
sign-in — this manager sees those as any exec, deleted once the sign-in is
over. A saved sign-in reaches a coding agent as an `env` entry of its
exec request (`CLAUDE_CODE_OAUTH_TOKEN`, `CODEX_API_KEY`, …), only in a
sandbox the person owns and shares with no one (visibility unset or
`private`, no members, no shares) and no hosted conversation used: the
manager passes it to the process and keeps it nowhere (an exec's record
lists no `env`). The agent's `setup-token` runs the image's own `claude`
(found on the image's directories, not the sandbox's `PATH`) with an
empty environment and a throwaway `HOME`. When codex is handed a key
(it writes `~/.codex/auth.json`), the agent removes that file with a
`/run` whose `stdin` carries the key to match — never its argv. **The
trust base** (D179): this manager receives each saved secret in an
exec request and can read a running process's environment, so its
operators — like xbind's admins — are trusted by every person whose
saved sign-in reaches a sandbox here; and a same-user process in the
person's own sandbox can read the agent's environment (the agent template
redacts what the agent prints, not what such a process does).

The first sandbox of an image builds it: a template sandbox of its own is
made and prepared, the script runs in it **as root** in the workdir (with
`IMAGE_ID`, `SANDBOX_USER`, `SANDBOX_HOME`, `SANDBOX_WORKDIR`), and the
sandbox is stopped and snapshotted. Every later sandbox of the image is a
**clone** of that snapshot. A changed script, a changed mode or an outdated
base rebuilds it at the next use. The old template sandbox goes only once
the new build is ready: **a rebuild that fails keeps the previous good
build**. While that build is still current for the script and the mode (an
outdated base, an operator's rebuild), new sandboxes clone it, and the
failure is the image's `detail`. A changed script whose build fails leaves
the new sandboxes of the image in `error` as a first build does; the old
build waits, and a script changed back clones it at once. The
build's network is `buildEgress` (default: `internet` where that class is
bound, else `none`). A built image keeps its template sandbox, stopped: it
counts against the substrate's sandbox limit for the tile. Building needs
the substrate's `snapshots` and `clone`; where they're missing, images with
a script aren't offered and hello's `notes` say so — plain images (no
`setup`) always are.

**`sudo`** (default off) lets the layout's user become root with `sudo`,
no password (the account's is locked), in a **VM sandbox** (D182). A
sandbox's first start writes the grant — an image with a setup script's
build does, so every clone has it: `/etc/sudoers.d/<user>` (`<user>
ALL=(ALL:ALL) NOPASSWD: ALL`, 0440) names the user, since commands run
without supplementary groups and a `%sudo` membership wouldn't reach them;
and `/etc/xbin-vm-devices` has the VM make `/dev/fuse` and `/dev/net/tun`
everyone's at each boot, as a distribution's udev rules do — rootless
podman and FUSE mounts need them (docs/isolation.md §VM sandboxes). Root
in the VM is the VM's own: the sandbox's network, mounts and files outside
it stay what they were. A namespace sandbox runs with no new privileges,
where `sudo` can't work: a manager whose mode is `namespace` refuses an
image with it, and in `auto` mode, while the substrate offers no VMs, its
sandboxes get none and hello's `notes` say so. Only a VM on KVM
(Firecracker; the runtime's `vm` mode with `accel: "kvm"`) gives it: on a
host that emulates its VMs (`accel: "emulate"`, no usable KVM) or another
substrate's own mode, sandboxes get none, and hello's `notes` say so.
A changed `sudo` rebuilds
an image with a setup script, as a changed script does; a sandbox keeps
what it was made with (a clone, its source's), and `/ops/state` marks the
sandboxes that have it. The setup script runs as root either way: `sudo`
is for the user's own commands, a coding agent's included.

### An image that develops xbin

xbin's own checks (its `make check`, the isolated suites, rootfs builds
with podman) want more of a machine than the base gives: root, rootless
containers, FUSE, a newer Node. An image like this one, documented here
and not a default, gives a VM sandbox what they need (its script below;
the page's image editor takes it as it is):

```jsonc
{"id": "xbin-dev", "title": "xbin development: sudo, podman, Node 24", "sudo": true,
 "tools": ["git", "go", "node", "make", "podman", "shellcheck", "zstd"], "buildEgress": "internet",
 "harnesses": [{"id": "claude"}, {"id": "codex"}],
 "setup": "…the script below…"}
```

```sh
set -eu
apt-get update
apt-get install -y --no-install-recommends zstd fuse3 uidmap podman attr libcap2-bin shellcheck python3-yaml
# rootless podman for the sandbox's user: its subordinate ids; FUSE mounts others may enter
for f in /etc/subuid /etc/subgid; do
  grep -q "^$SANDBOX_USER:" "$f" 2>/dev/null || echo "$SANDBOX_USER:100000:65536" >> "$f"
done
grep -qx user_allow_other /etc/fuse.conf || echo user_allow_other >> /etc/fuse.conf
# Node 24 (xbin's CI) in place of the base's; the global packages stay
case "$(dpkg --print-architecture)" in amd64) na=x64 ;; arm64) na=arm64 ;; esac
v=$(curl -fsSL https://nodejs.org/dist/index.json | grep -o '"version":"v24\.[0-9.]*"' | head -n 1 | cut -d'"' -f4)
f=node-$v-linux-$na.tar.xz
curl -fsSL -o "/tmp/$f" "https://nodejs.org/dist/$v/$f"
curl -fsSL "https://nodejs.org/dist/$v/SHASUMS256.txt" | grep " $f\$" | (cd /tmp && sha256sum -c -)
rm -rf /usr/local/node/bin/node /usr/local/node/include/node /usr/local/node/lib/node_modules/npm /usr/local/node/lib/node_modules/corepack
tar -C /usr/local/node --strip-components=1 -xJf "/tmp/$f" && rm -f "/tmp/$f"
# Chromium's system libraries, for the Playwright tests
playwright install-deps chromium
apt-get clean && rm -rf /var/lib/apt/lists/*
```

In a sandbox of it, `hack/dev-setup.sh --check` (in xbin's checkout) says
what is still missing, and `hack/dev-setup.sh` fixes what it can as the
user, with `sudo` for the rest. The VM runs no init, so what a boot resets
is yours to redo — `sudo sysctl -w fs.inotify.max_user_watches=524288`
when a file watcher runs out, say. Without systemd the tests that need a
delegated cgroup skip, and a VM xbind starts inside runs emulated (the
guest has no KVM).

## Quotas

Set by operators (`config.quotas`), each field 0 for no limit:

```jsonc
"quotas": {
  "consumer":  {"sandboxes": 20, "running": 8, "memMiB": 16384, "vcpus": 16, "diskGiB": 400},
  "person":    {"sandboxes": 4, "running": 2},
  "consumers": {"apps/agent": {"sandboxes": 50, "running": 12}},   // replaces "consumer" for it
  "people":    {"alice": {"sandboxes": 10, "running": 4}}          // replaces "person" for her
}
```

A consumer's quota counts the sandboxes whose home it is — a partitioned
consumer's, those of all its partitions together (quotas name tiles); a
person's, those they own (`owner.user`, verified or asserted) across
consumers. `sandboxes`
and `diskGiB` are checked when a sandbox is made (and a size change for
disk); `running`, `memMiB` and `vcpus` when one starts. The substrate's own
limits for the whole tile bind too.

## Config

`GET /ops/state` shows it; `PUT /ops/config` replaces the top-level fields
it carries (each whole) and answers the state:

| field | default | |
|---|---|---|
| `backend` | `"xbin"` | a registered backend; changing it needs no sandboxes or built images left |
| `backendConfig` | `{}` | the backend's own settings |
| `mode` | `vm` (a manager made before 2026-09-28: `auto`) | `auto` (or `""`): a VM where the substrate offers VMs now, else a namespace (else another backend's first mode); `vm` or `namespace`: only that — while the substrate lacks it no sandbox is made (`503`, its reason; hello's `notes` say so), never another mode. A sandbox's `isolation` says the mode it got, and its `confined` (D312) is true for one on xbind's runtime with no writable mount — everything it shows is its own. Another backend may name its own (`container`, `cloud-vm`) |
| `images` | `base` (the substrate's base, no script; its tools and the four coding agents) | above; one is the default |
| `sizes` | `small` 2 GiB/2/20 GiB, `medium`, `large` | `{id, title, memMiB, vcpus, diskGiB, default}`; sizes over the substrate's per-sandbox caps aren't offered |
| `quotas` | none | above |
| `layout` | `/work`, `/home/dev`, `dev` 1000:1000, `/bin/bash` | `{workdir, home, user, uid, gid, shell}` |
| `autoStopMin` | 0 (the substrate's) | a new sandbox's idle stop (the runtime's `idleStopMin`). A terminal or stdio socket open on a sandbox is activity on it every 30 s, so its `lastActive` keeps up and the idle stop counts from when the last one closed |
| `mounts` | none | `[{res, path?, at, ro?}]`: filesystem resources this tile holds (`res:<scope>/<name>`, its own scope's or granted to it; `path` a clean sub-path) mounted at `at` in every new sandbox — never under `/proc`, `/sys`, `/dev`, `/run/xbin`, `/opt/xbin`; a reader grant is read-only whatever `ro` says. Image builds get none |

## The operators' API

Every route needs an operator (the owner, or a person with write access to
the tile): `403 not-allowed` otherwise. Errors are the contract's shape.

| Route | |
|---|---|
| `GET /me` | `{user, level, write, operator, self}` — anyone the tile serves: the person, their level on the tile (`read`, `write`, `terminal`; `""` with no person), whether they may change sandboxes on the page, whether they are an operator |
| `GET /ops/state` | `{self, backend: {name, registered, error?}, runtime?, runtimeError?, listError?, offer: {caps, egress, images, sizes, notes}, config, images: [built image], sandboxes: [sandbox + {consumer, runtime, mode, diskBytes, execsRunning, base, sudo?}], orphans: [{name, state, labels, created}], usage: {consumers, people}}` |
| `PUT /ops/config` | above → the state |
| `PATCH /ops/sandboxes/{id}` | the contract's PATCH body without who may use it (name, labels, egress, size, autoStopMin, version) → the sandbox. `visibility`, `members` or `shares` are `403 not-allowed`: they change only through the home consumer |
| `POST /ops/sandboxes/{id}/start` · `/stop` | `?wait=` → the sandbox |
| `DELETE /ops/sandboxes/{id}` | 204 |
| `GET /ops/sandboxes/{id}/snapshots` | `{snapshots: [{id, name, created, bytes?}]}` — any consumer's sandbox (`501 unsupported` while the substrate keeps none) |
| `POST /ops/sandboxes/{id}/snapshots` | `{name}` → 201 the snapshot (it may stop the sandbox briefly) |
| `POST /ops/sandboxes/{id}/snapshots/{sid}/restore` | → the sandbox (its execs are killed) |
| `DELETE /ops/sandboxes/{id}/snapshots/{sid}` | 204 |
| `POST /ops/images/{id}/build` | 202 — (re)build an image now |
| `DELETE /ops/orphans/{name}` | 204 — a substrate sandbox the manager doesn't know (a creation cut short before it was written down) |

Every sandbox these routes answer is as its home consumer sees it, with one
exception: a sandbox homed in a partitioned consumer's **user partition**
(`owner.partitionId`) is named `<consumer>/<partition id, first 8> #<n>`
(`n` its place among that partition's sandboxes, oldest first) and has no
`labels`, and `GET /ops/sandboxes/{id}/snapshots` names its snapshots
`snapshot #<n>` (oldest first) — a person's agent may have named them
after their work — unless it is shared with the operator asking (they
could use it as a consumer). Its owner, consumer, state, sizes, usage and
snapshot ids are shown as for any other. A call to `/ops/*` whose
partition headers don't agree is `403 not-allowed`, as on `/sbx/*`.

### Ports rows (both pages)

For the per-sandbox Ports row (a diagnostic, never the page's body): the
page can't use the contract's ports route for another consumer's sandbox,
and a reader can't at all, so these check the viewer themselves — an
operator (any sandbox), or a person the port proxy itself would admit on
this page (this tile's partition and the person rules, with write access);
a reader is `403`, another tile `404`.

| Route | |
|---|---|
| `GET /ports/{id}` | `{offered, why?, restartNeeded?}` — whether this manager offers ports, and why not: the runtime lacks them (an older xbind, or no isolation), the backend doesn't forward, or this sandbox's agent predates them (`restartNeeded`) |
| `GET /ports/{id}/{port}?path=` | one `GET` of the page as the port proxy forwards it → `{ok, status?, contentType?, refusal?, error?, path, ms}` (a refusal: `not-listening`, `state` — never started for it —, `unsupported`, …) |

A built image is `{id, runtime, snapshot, setupHash, mode, state:
building|ready|error, detail, log, started, built, previous?}`. `previous`
is the last good build (`{id, runtime, snapshot, setupHash, mode, state:
ready, started, built}`), kept while this one is building or failed.

## The page

`index.html` draws `model/` with lit (`web.js`, `web-ops.js`,
`web-settings.js`, `web-mine.js`); the app's native view (`native.js`,
`native/`) draws the same model. `model/features.js` lists every feature,
and `web-features.js` / `native-features.js` say where each view implements
it (`hack/coding-sandbox-ui.test.mjs` holds them level, D96).

- **Operators** (write access to the tile) get four tabs:
  - **Sandboxes** — every consumer's sandboxes, most recently active first:
    state (and why), consumer, owner (asserted ones say so), who may use it
    (shown, never changed here), image, size, network, isolation (and
    whether its user may sudo), disk and
    last activity; start, stop, delete; snapshots (take, restore, delete);
    **Ports** (whether it serves ports and why not, and a probe of one).
    Usage by consumer and person against the
    quota that binds each; the substrate (its errors, modes, capabilities,
    hello's notes — and, while `cap:sandboxes` waits, who approves it);
    orphans.
  - **Images** — each image's build (built, building, failed and why, and
    the previous good build a failed or running rebuild keeps), its script
    and last output, whether its user may sudo (and why that gives nothing
    while the manager makes namespace sandboxes); build now; add, edit,
    remove.
  - **Settings** — the mode (and what new sandboxes get with it now, or why
    none can be made), the `sandbox-net` classes (bound to what, reaching
    what, offered or not, the `bx bind` to bind one), sizes, quotas (the
    defaults and each override), the layout, the idle stop and mounts.
  - **Yours** — below.
- **People with write access** get **their own sandboxes** (the operators'
  Yours tab): the page calls `/sbx/*` as a consumer of its own (the
  consumer is this tile's path; the person is verified), within the
  per-person quota. Create
  (name, image, size, network, who may use it), start, stop, delete,
  visibility and shares; a **file browser** (list, view the first 256 KiB of
  a text file, download, upload, a new folder, remove) over the contract's
  `files/*` routes; a **terminal**: `<bx-terminal src="/api/<self>/sbx/sandboxes/{id}/tty?cwd=<workdir>">`,
  dialled with the frame token (docs/elements.md), ended at the manager
  (`DELETE …/execs/{session}`) when it is closed; **Ports** (as the
  operators' row).
- **People with read access** get a read-only view (`/me`'s `write` is
  false) of the sandboxes they may use: the ones the team may use, or those
  they are a member of. They see the list and its facts, and a running
  sandbox's files (browse, view, download). Every change is hidden or
  disabled with the reason: New sandbox, start, stop, delete, sharing, the
  terminal, upload, new folder, remove. A stopped sandbox's files say that
  starting it needs write access.
- **The native view** has the same, made for a thumb. The sandboxes are one
  list, in sections by what a person decides (needs a look, running,
  stopped): theirs, and for an operator everyone's behind a chip. A row
  says what works in it and how full its memory is; a swipe starts or stops
  it (asking only when `execsRunning` says something runs in it) or opens a
  terminal. One sandbox's screen has what runs in it (`GET …/execs`; end
  one), its processor, memory and disk with the last hour (`usage`,
  `diskBytes`), files, ports, snapshots, what it is made of and who may use
  it. Images and Settings are an operator's tabs; every form is a sheet.
  Its terminal is the app's `terminal` on the tile's own route: it starts a
  login shell as a `tty` exec (`POST …/execs {argv: [<shell>, -l], tty:
  true}`) and attaches to `sbx/sandboxes/{id}/execs/{eid}/tty`, so a
  reconnect is the same shell; leaving the screen ends it. A file is shared
  through the app's share sheet, a picture or a document opens in its
  viewer, and files are added from the phone (`PUT …/files/content`).
- **The card** on the app's mobile screens (`native/card.js`,
  `"mobile"` in `xbin.json`): the sandboxes you may use here — how many
  run, each one's state and last use, **Start** and **Stop** (the app sends
  `POST /sbx/sandboxes/{id}/start|stop?wait=30` with the tile's own
  credential: the page's call, so a reader is refused as on the page; Stop
  asks first) — New sandbox, and for an operator the fleet's counts and
  the images building or failed. It reads one route, `GET /card` (anyone
  the page serves, as the person the frame carries; a consumer tile is
  `403`): `{user, write, operator, sandboxes: [{id, name, state, detail,
  image, size, lastActive, mine}] (the 6 most recently active), total,
  running, fleet?: {running, stopped, failed, total, consumers, building,
  buildFailed, images}, problem?}`, under an ETag (`If-None-Match` → 304).
  Every write of a sandbox's record or an image's build calls xbind's
  `tile-changed` (keys `sandboxes`, `images`; at most once a second), so the
  card reloads only then — a sandbox the substrate stops by itself (its idle
  stop) shows at the card's next reload. The card's places are the native
  view's addresses: `#mine`, `#mine=<id>`, `#ops`, `#ops=<id>`, `#images`,
  `#settings`, `#new` (the new sandbox sheet).
- Tests: `hack/coding-sandbox-ui.test.mjs` (`make js-test`: the model, the
  parity, the native trees against `test/stub.mjs`); `test/web.mjs`
  (`PLAYWRIGHT_DIR=… node test/web.mjs`, `SHOTS=<dir>` for screenshots);
  the UI harness's `codingSandbox` pass (a copy on the fake backend, bound
  to the agent).

## Backends

`_backend/backend.go` is the seam: a **Backend** is a `Fleet` (the
substrate's offer, and sandboxes by name: list, create — clones with
`from` —, get, patch, delete, start, stop) and a `Box` per sandbox (run,
execs and their output by offset, stdin, signals, resizes, the terminal
relay, files, trees, snapshots — and, optionally, the stdio socket relay:
`StdioBox`). The shapes are the Go SDK's
(`sdk/sandbox*.go`). Refusals are `*xbin.SandboxError` with the contract's
refusal enum; any other error answers `503 unavailable`. Adding one — a
cloud's API and ssh, say — is `AGENTS.md`.

**`xbin`** (the default, `_backend/backend_xbin.go`) is xbind's tile-sandbox
runtime (docs/protocol.md §Tile sandboxes): `*xbin.Sandboxes` and
`*xbin.Sandbox` themselves, every method one `/api/xbin/sandboxes` route
(D120; D122). What the manager sends it:

- **create**: `mode` (above — never chosen by the runtime), the size's
  `memMiB`/`vcpus`/`diskGiB`, `net.egress` `none` or `class:internet` /
  `class:open`, `defaults` (the layout: cwd, uid/gid, shell, `HOME`, `USER`,
  `IN_SANDBOX`, `IS_SANDBOX`, `SANDBOX_ID`, `SANDBOX_NAME`), the operators' `mounts`,
  `idleStopMin` (`autoStopMin`), `for`/`forUser` (the consumer and the
  person, as claims — `for` the consumer tile, whichever partition of it),
  `labels` `{coding-sandbox/id}`, plus `coding-sandbox/partition` for a
  sandbox homed in a user partition (never the consumer's own labels; the
  runtime keeps them with the definition — the admin's sandbox registry
  lists `for`/`forUser`, not labels),
  `clientId` = the runtime name, and `from` for clones and images;
- **PATCH**: `net`, the sizes, `idleStopMin`, and `defaults` on a rename;
- **commands**: `uid`/`gid` the layout's (the first start's prepare runs as
  root), `forUser` the person, exec `clientId`s prefixed per consumer;
- **terminals**: relayed byte for byte (`RelayTTY` / `RelayNewTTY`) with
  `forUser` = the person — verified, or the one a consumer's backend names
  (`Sbx-User`), so xbind's `noTerminal` applies to a terminal a consumer
  relays too — and the session frame's ids = the contract's; a
  refusal before the upgrade comes back with the runtime's name for the
  sandbox replaced by its id. The consumer's headers never travel.
  While a terminal or stdio socket is open, the manager lists the
  sandbox's execs every 30 s — activity in the runtime — so its
  `lastActive` moves and its idle stop waits for the last socket to
  close, however quiet the socket (a coding agent's ACP pipe through a
  long command);
- **ids**: exec and snapshot ids are the runtime's, as they are. One its
  grammar can't hold (`xbin.IsExecID`, `xbin.IsSnapshotID`) is `not-found`
  here and never reaches the runtime, so a consumer's id can't name
  another route or sandbox;
- **copies**: the runtime copies a snapshot, a clone and a restore off the
  request, and answers one still copying after its `waitMaxSec` as it
  stands — a snapshot `pending` (202), a clone `creating`, a restore with
  the sandbox's `stateDetail` `busy: …`. The manager waits each out
  (`_backend/settle.go`, polling while the caller waits), so the contract
  answers it done: an image's snapshot before its clones are made, a
  consumer's snapshot `201`, a restore the sandbox restored. The runtime
  clones only a stopped sandbox, or a snapshot: a clone of a running one
  without a `snapshot` (the contract's "the sandbox now") is made of a
  snapshot taken for it, which is deleted once the clone is made.

It needs **`cap:sandboxes`**, which only a workspace admin approves: until
then every call is refused and the page says who approves it. On an xbind
without `--isolate` the runtime runs nothing, and says so. Where the runtime
lacks something its answer leaves it out of `caps` (routes still being
built answer `501`): hello offers only what it lists — no images with a
setup script without `snapshots` and `clone`, no terminals without `tty`,
never `archive` — and `notes` say what is missing.

The **`fake`** backend (`_backend/fake_*_test.go`: host directories, host
processes, host pseudo-terminals) exists in the tests alone — never in a
build of the tile; `contract_test.go` runs the contract's conformance suite
(`sdk/sandboxcontract`) against this manager over it
(`hack/tile-check.sh coding-sandbox`). The UI harness copies it into a
throwaway instance (`backendConfig.root` `res:<resource>`), and nothing
else should.

## Testing on xbind

`_backend/backend_xbin_test.go` checks the `xbin` backend against a double of
the runtime's routes, and `_backend/contract_test.go` runs the conformance
suite over the fake backend. The live end to end is
`test/isolated/codingsandbox_test.go` in xbind's repo (D120's WP-21, beside
`examples/sandbox-go`): `TestCodingSandbox[VM]` walks this plan,
`TestCodingSandboxContract[VM]` runs the suite, on an `--isolate` xbind of
the test's own, or on another through `XBIN_E2E_URL` (D120's testing
notes have the commands):

1. An `--isolate` xbind (range-uid; KVM VMs; emulated VMs are a known
   issue of D120's: large reads stall) with owner auth on, so people are
   accounts:
   `bx template new coding-sandbox as apps/cs`, approve `cap:sandboxes`,
   `bx bind apps/cs internet=internet`, and a consumer tile whose
   `sandboxes` slot is bound to it (`bx bind apps/csc sandboxes=apps/cs`).
   Binding another consumer doesn't restart the manager: calls in flight
   (relayed terminals, long polls) carry on.
2. Hello: `caps` are the runtime's (`exec files tar tty stdio snapshots
   clone ports`) and the manager's `partitions`, `egress` `none
   internet`, no `notes` but the missing ones.
3. The conformance suite through xbind's proxy, every section but
   `archive`: each consumer the suite names (`apps/ct-…`) is a tile bound
   to `apps/cs`, calling with its page's frame token (xbind sets
   `X-XBin-From`); a verified person is that token minted by the person's
   session (xbind sets `X-XBin-User`); an asserted one is `Sbx-User`. On a
   `--no-auth` xbind there are no verified people: the checks that act as
   them (`people/visibility`, `people/owners`, `partitions/shares`,
   `tty/refusals`, `stdio/refusals`) go in `Target.Skip`, saying so.
   `user-partitions` needs a partitioned consumer's calls, which xbind
   makes (and strips from anyone else): its consumers are partitioned
   tiles, and a person's partition is their page of one. Its checks that
   need a caller xbind never makes, or the suite's own partition ids
   (`apart`, `shares`, `person`, `recreated`), are skipped, saying so, and
   run in-process (`_backend/contract_test.go`); `global`, `global-home`
   and `sockets` run through xbind.
4. `mode`: `auto` gives `vm` with KVM (the sandbox's `isolation` `vm`),
   `namespace` without; `vm` on a host without VMs refuses the create with
   the runtime's reason.
5. The first start makes the workdir and home as root (the runtime must let
   a tile sandbox run uid 0); a command runs as 1000:1000 with `HOME`
   `/home/dev`, `id -un` is `dev` (`getent passwd 1000`: `/home/dev`,
   `/bin/bash`), and a file written through the contract is 1000's.
   Nothing of xbin's is inside: no `XBIN_*` variable, no `xbin` host.
6. Commands: `run`'s result, an output long poll answering when output
   comes, stdin, a signal to the group, the exec list; files with etags
   (`ifMatch`), move and list; tar both ways.
7. Snapshots, a restore, a clone of a snapshot and of the running sandbox
   (made of a snapshot taken for it and deleted after: the source's
   snapshots are as they were).
8. Images: a setup script builds once, as root, with `IMAGE_ID` and the
   layout in its environment (a template sandbox, snapshotted); the next
   sandbox of it is a clone (`from`), a changed script rebuilds. An image's
   `sudo`: in a VM, `sudo -n id -u` answers 0 (on a rootfs with
   `/etc/xbin-rootfs-modes`) and `/dev/fuse` and `/dev/net/tun` are 0666
   at the first boot and after a restart; in a namespace sandbox there is
   no grant, and hello's `notes` say why.
9. Terminals through a consumer and through the page (`<bx-terminal
   src>`), with a gorilla client through the proxy as a page's `xbin.ws`:
   the session frame carries the contract's ids, a tty exec outlives its
   client; `forUser` reaches the runtime: a `noTerminal` person is refused
   (D88); people with read access to the tile may look and never change.
10. Quotas, per person (verified or asserted) and per consumer: a create
    or a start over one is `429 limit`; the operators' usage counts them.
11. The operators' views: every consumer's sandboxes with their consumer
    and owner, lifecycle and labels, never who may use a sandbox.
12. Egress: `internet` reaches the internet and not the LAN nor the host's
    own addresses (on a server, its public one); `none` reaches nothing;
    an unbound `open` isn't offered; a PATCH of a running sandbox's egress
    sets `egressNext`.
13. `idleStopMin` stops an idle sandbox; the next command starts it again
    within the quotas.
14. A restart of xbind: execs `lost`, sandboxes `stopped`, state kept (a
    read starts one again); a creation the restart cut (an image build) is
    finished by the manager.
