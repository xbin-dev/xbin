# Installing and running xbin

This page covers installing xbin, the first login, and day-to-day running.
[overview/15-operations.md](/docs/overview/15-operations.md) is the full
reference: the deployment's layout, the systemd unit, what boots in what
order, every flag, observability and upgrades. Building in a running
workspace starts at [getting-started.md](/docs/getting-started.md).

## Where it runs

xbind runs the workspace on a Linux host, and it **is the sandbox runtime**
for its components: it builds each one's namespaces, overlay rootfs and
egress relay itself. It runs rootless, using unprivileged user namespaces.
Building sandboxes from *inside* someone else's unprivileged container is
fragile (nested user namespaces, missing devices), so xbin runs on a **Linux
VM or bare-metal host it controls**. The host or hypervisor is the outer
boundary, and each component's namespaces are the inner one.

No root is needed, but the host must provide:

| Requirement | Why |
|---|---|
| **Unprivileged user namespaces** (`kernel.unprivileged_userns_clone=1`; on by default on Debian/Arch) | Builds the sandbox user namespaces. xbind logs whether isolation came up. |
| **`/etc/subuid` + `/etc/subgid`** delegating a range to xbind's user (e.g. `xbin:100000:65536`) | Maps a *full uid range*, so `apt`, `sudo` and non-root users inside containers work. Without it xbind falls back to a single uid: backends still run, but apt and switching users won't. |
| **`newuidmap` / `newgidmap`** (the `uidmap` package) | Apply that range rootlessly (setuid, or file caps `cap_setuid,cap_setgid`). |
| **`/dev/fuse`** | Each sandbox root is mounted with fuse-overlayfs, so unprivileged directory renames work (`apt install`). xbind ships a static fuse-overlayfs. Without `/dev/fuse` it falls back to the kernel overlay. Encrypted resources (gocryptfs) need FUSE too: each volume is a mount, and a server allows 1,000 unless `mount_max` in `/etc/fuse.conf` says more ([resources.md](/docs/resources.md) §Encryption at rest). |
| **`/dev/net/tun`** | The per-network-namespace egress relay. Needed for any `net:*` grant and for the terminal's internet scope. |
| **KVM** (optional) | VM sandboxes: terminals and backends in a Firecracker microVM, root in their own kernel. Needs `/dev/kvm` usable by xbind's user (the `kvm` group). Without it (most small cloud VMs) VMs run emulated under QEMU, much slower. See [isolation.md](/docs/isolation.md) §VM sandboxes. |
| **cgroup v2** (optional) | Per-component memory, pids and CPU **limits**, plus accounting. Under systemd, `Delegate=yes`. |
| **NVIDIA driver** (optional) | Enables `gpu:*` grants. Components and terminals get GPUs by binding the world-readable `/dev/nvidia*` and the host's driver libraries (rootless, no container toolkit). |

The base rootfs (Go, Node, Python, git, OpenSSH 10.6, the agent CLIs and
`bx`) is mounted read-only under every sandbox and terminal. Release bundles ship it; from
source it is `make rootfs`, built from `docker/rootfs.Dockerfile`.

**xbind builds the tiles' Go backends with the Go of that rootfs**, so the
server needs none of its own, and each release brings the newest. One in
`/usr/local/go` (`~/.local/go` for a user install) comes before it, as a build
from source leaves it there. An upgrade with the bundle leaves that one alone
and says so where it is older than the release's: tiles go on being built with
it until you update or remove it (and restart xbin), but for those whose `go.mod`
asks for a newer one.

## Install

One command, in either of two modes:

```sh
# system-wide: a system service under a dedicated `xbin` user in /opt/xbin
curl -fsSL https://xbin.dev/install.sh | sudo bash

# user-only: no root anywhere. Runs as YOU, in ~/.local/opt/xbin, as a
# systemd *user* unit (with lingering, so it survives logout)
curl -fsSL https://xbin.dev/install.sh | bash -s -- --user
```

The bootstrap at `xbin.dev/install.sh` runs the latest release's
`deploy/install.sh`. Pin a release with `XBIN_VERSION=vX.Y.Z`. To run
master's copy instead, fetch
`https://raw.githubusercontent.com/xbin-dev/xbin/master/deploy/install.sh`.

Run it with no mode flag and no sudo and it explains the difference (system
mode creates a dedicated `xbin` user, for better separation). It shows
**both** numbered plans, probing for system mode read-only, and asks whether
to escalate to the system install via sudo, do the user install, or quit.

**On a Mac**, the same one-liner (no sudo) runs
[`deploy/install-macos.sh`](https://github.com/xbin-dev/xbin/blob/master/deploy/install-macos.sh)
instead:
- It sets up a lightweight Linux VM with [Lima](https://lima-vm.dev). You pick
  the size at install time; the defaults are a 32 GiB thin-provisioned disk,
  4 GiB RAM and 4 CPUs (`XBIN_VM_DISK`, `XBIN_VM_MEM`, `XBIN_VM_CPUS`).
- Inside the VM it runs the regular Linux installer in system mode, pinned to
  the same release.
- It forwards the UI to `http://127.0.0.1:8642` on the Mac, on loopback only.
- It needs Homebrew (to install Lima) but never installs Homebrew itself.

Re-run it to upgrade; `limactl delete xbin` removes everything.

**Before touching anything**, the installer prints a **numbered plan of
exactly what this run will do**: the user it will create or reuse, the
packages, the subuid range, the unit path, the bundle or build steps, and the
workspace directory. Steps already in place are listed as skipped. It then
asks once. `--yes` skips the question; `--check-only` stops after the
preflight report and the plan.

**User mode** never escalates:
- Anything that would need root is found in preflight and reported with the
  exact one-line root command to run, and the installer stops before changing
  anything. That covers missing packages (`uidmap`, `fuse3`, …), a missing
  `/etc/subuid` range for your user, and an AppArmor userns restriction.
- Most distros pre-provision subids for normal users, so on a typical machine
  it just works.
- If lingering can't be enabled without root, it says so (the service then
  runs only while you're logged in) and prints the `sudo loginctl
  enable-linger` line.

**A machine that already runs a system-wide xbin** is detected (read-only, no
root needed), and the installer leads with upgrading it: plain Enter upgrades
via sudo. User mode is then offered as a *separate second instance*, with its
own workspace and the next free port (e.g. `127.0.0.1:8643`). An explicit
`XBIN_LISTEN` that is already in use fails the plan up front.

The installer is interactive and idempotent (re-run to upgrade). It:
- **Preflights** the kernel features above. `-s -- --check-only` prints just
  that report.
- **Installs** `uidmap`, `fuse3` and `git` for your distro
  (apt/dnf/pacman/zypper).
- **Downloads and verifies the release's prebuilt bundle** for the host's
  architecture (amd64, arm64): `xbind`, `bx`, a static `fuse-overlayfs` and
  `gocryptfs`, the base rootfs and the Go SDK. It needs no Go and no podman.
  It builds from source only for an untagged ref (master), an architecture
  without a bundle, or `--build-from-source`; that path also installs Go and
  podman.
- **Creates** the `xbin` system user with home `/opt/xbin`, delegates it a
  `/etc/subuid`+`/etc/subgid` range, and verifies a user namespace comes up
  for that user.
- **Lets AppArmor's `fusermount3` mount encrypted resources** under the
  workspace, with one marked block in `/etc/apparmor.d/local/fusermount3`,
  replaced in place on every run.
- **Raises the server's limit of FUSE mounts** at the end of
  `/etc/fuse.conf` (`mount_max`; openSUSE has `/etc/fuse3.conf`), where each
  encrypted volume counts, and allows container stores there
  (`user_allow_other`). It keeps a higher limit and every line that is there.
  A user install can't write the file and prints the command instead.
- **Turns VM sandboxes on** for a workspace that has no VM policy yet:
  terminals, plus backends where KVM is usable. It never touches a policy an
  admin set.
- **Installs and starts** the service, waits for `/healthz`, and prints your
  one-time login URL.

What it leaves on disk in system mode:

```
/opt/xbin/bin/{xbind,bx,fuse-overlayfs,gocryptfs}   # owned by the xbin user
/opt/xbin/rootfs/                          # the unpacked base rootfs
/opt/xbin/sdk/                             # Go SDK source (go.work + terminal builds)
/opt/xbin/harnesses/                       # coding agents' versions installed later (docs/harnesses.md); empty at first
/opt/xbin/workspace/                       # your data (initialised on first boot)
/etc/systemd/system/xbin.service           # rendered from deploy/xbin.service
/etc/xbin/xbin.env                         # optional vault passphrase, mode 0600
```

User mode uses `~/.local/opt/xbin`, `~/.config/systemd/user/xbin.service`
and `~/.config/xbin/xbin.env`, and links `bx` into `~/.local/bin`.

From there it's plain systemd: `systemctl status xbin`, `journalctl -u xbin
-f`. The login URL is in the log: `journalctl -u xbin | grep login`.

The service binds **loopback only** by design; see
[Exposure](#exposure) to reach it.

Upgrade by re-running the script. It takes a fast path: it stops xbind
(SIGTERM to xbind first and alone, so it ends its tiles and sessions in
order), swaps the binaries, rootfs and SDK, rewrites the unit and starts
it. The user, the vault and the workspace are untouched, except for a VM
policy nobody ever set.

The installer hands `bin`, `rootfs` and `sdk` to the `xbin` user, and the
two directories `/opt/xbin` and the workspace themselves. It never changes
the owner of a file inside the workspace, so an upgrade takes the same time
whatever the workspace holds. A file you put there as root (a restored
backup, say) stays root's: hand it over yourself with
`chown -R xbin:xbin <that path>`, not the whole workspace, where sandboxes
keep files of their own users.

Uninstall with `systemctl disable --now xbin && rm
/etc/systemd/system/xbin.service && userdel -r xbin`. What the installer set
in files of the system stays until you take it out: `/etc/sysctl.d/99-xbin.conf`,
`/etc/modules-load.d/xbin.conf`, `mount_max` and `user_allow_other` at the end
of `/etc/fuse.conf`, and on Ubuntu the marked block in
`/etc/apparmor.d/local/fusermount3`.

## First login, then an account, then lock the door

The login URL, `http://127.0.0.1:8642/login?token=…`, carries the
**owner/bootstrap** credential: the root key, not a person's account.
Opening it the first time shows xbin's **first-run sheet** (D276;
[auth.md §Owner login mechanics](/docs/auth.md#owner-login-mechanics)),
which moves you to a real account in one go:

1. **Welcome to your workspace.** A username (it starts as `admin`) and a
   password — this becomes an admin account, and the browser is signed in
   as it at once. If you chose **manual unseal** at install, the vault
   boots *unconfigured* and the sheet asks for its passphrase twice:
   **Generate** makes one and **Copy** puts it on your clipboard. Keep it:
   it cannot be recovered, and after every daemon restart you unseal the
   vault with it again (the admin console's **vault**, or `bx vault
   unseal`; [auth.md](/docs/auth.md)). Where the installer unseals it
   (`XBIN_VAULT_PASSPHRASE`) nothing is asked.
2. **Connect a language model** — only when the server wasn't started
   with one (`XBIN_LLM_CONFIG`, [llm.md](/docs/llm.md)): OpenAI,
   OpenRouter, or any OpenAI-compatible address, its API key, and the
   default model. Your workspace agent is turned on for you once a model
   is in force.
3. **Disable token login** when you invite anyone else in: the admin
   console's **user management → sign-in → Disable token-URL login**.
   - The `…/login?token=` URL and the owner-token cookie stop working; from
     then on everyone signs in with an account.
   - The `bx` CLI's `Bearer` token is deliberately unaffected. To revoke it
     too, rotate `.xbin/token` and restart.

**A throwaway workspace** (a hosted "try it" instance, a workshop
machine) can skip steps 1 and 2: start xbind with `XBIN_TEMP_DEMO=on` and
a model from the host's file (`XBIN_LLM_CONFIG`), and the first visit asks
nothing — xbind makes the vault's passphrase and an admin account itself,
and the login URL signs in as that account from then on. Whoever has the
URL is its admin and the vault's key lies beside its data: never for a
workspace that holds anything worth keeping
([auth.md §Temporary demo workspaces](/docs/auth.md#temporary-demo-workspaces)).

Leaving token login on is fine on a solo machine behind Tailscale, where
the login token is the only lock. More people get accounts in the admin
console's **user management → users** (the `admin` role reaches **every**
tile; regular users get an explicit tile allow-list and no terminal by
default).

**Wiring it up by hand?** The unit is
[`deploy/xbin.service`](https://github.com/xbin-dev/xbin/blob/master/deploy/xbin.service)
and the installer is
[`deploy/install.sh`](https://github.com/xbin-dev/xbin/blob/master/deploy/install.sh);
both are short and commented. By hand, xbind runs as:

```sh
xbind --isolate --rootfs /opt/xbin/rootfs \
       --workspace /opt/xbin/workspace --listen 127.0.0.1:8642
```

The one rule: **don't add systemd namespace or filesystem hardening**
(`PrivateUsers`, `RestrictNamespaces`, `ProtectSystem=strict`,
`NoNewPrivileges=yes`, …). xbind builds the sandboxes itself, and those
directives break it. The boundary is the VM, kept on loopback behind
Tailscale or a proxy.

A unit of your own should also stop xbind as the installer's does (D274):

```ini
KillMode=mixed
TimeoutStopSec=90
```

A stop then sends SIGTERM to xbind alone, which ends its backends,
sandboxes, VMs, terminals and volumes in order before it exits; systemd
kills what is left after. Without them systemd's default sends SIGTERM to
every process of the unit at the same instant: VMs and terminals' programs
then end before xbind has stopped them. Your own process supervisor: send
SIGTERM to xbind only, and wait for it (under a minute).

## Operating

**Data.** Everything is the workspace directory:
- Source, manifests and the grant table are plain files you can commit.
- `.xbin/` (build cache, sockets, logs) and `data/` (resource state, vault,
  kv) are the runtime parts.
- To back up, copy the workspace directory (`tar` it, minus `.xbin/`), or
  run `bx backup <tile>` to snapshot one tile to a bound **archiver tile**.
  That covers its source, resource data and dev layer, scheduled or on
  demand, with offload and restore on the same path.
- <a id="backups"></a>**People's homes** are in no `bx backup`: they travel
  with the copy of the workspace directory. An encrypted home (D254,
  [isolation.md](isolation.md#your-home-and-what-the-host-sees)) is three
  things that belong in the same backup: its volume under `homes/.enc/`,
  xbind's record of the encrypted homes in `data/homestore/homes.json`, and
  the vault — its key file `data/vault/.barrier.json` and the passphrase
  that unwraps it. **Losing the vault's passphrase or its key file loses
  every encrypted home**, as it loses encrypted tile data; there is no
  other key. A backup taken while sessions are open is a copy of a live
  filesystem — seal the vault or stop xbind for a clean one. If `homes/`
  is on a disk of its own, back it up together with `data/`: a `data/`
  restored without its `homes.json`, beside a `homes/` without `.enc/`,
  looks like a workspace that never had an encrypted home.
- Upgrades migrate the workspace schema forward untouched; roll back by
  pinning the previous version.

**Vault.** Production never stores secrets in the clear. There are two ways
to run the encryption barrier:
- **Env auto-unseal**: set `XBIN_VAULT_PASSPHRASE` (a systemd
  `EnvironmentFile`, or a secret store). Hands-off; the passphrase lives in
  the process environment.
- **Manual unseal** (stronger): leave it unset. xbind boots with the vault
  **locked**: it runs and you can sign in, but secret storage is refused until
  an admin unseals it once (`bx vault unseal` or the admin console). The
  passphrase never touches the environment or disk; you re-unseal after each
  restart.

The barrier also encrypts **resource data** (kv, filesystem, sqlite, blob),
not just secrets: see [resources.md](/docs/resources.md) — and people's
homes: with a vault passphrase and `--isolate`, each person's home is an
encrypted volume. **Giving a workspace a vault passphrase later** (one that
ran with `--insecure-vault`) replaces every existing unencrypted home with a
new, empty encrypted one at each person's next session; the old ones are kept
on the host and listed to admins (`bx homes status`) until an admin removes
them ([isolation.md](/docs/isolation.md#your-home-and-what-the-host-sees),
`XBIN_HOMES_ENCRYPT=off` keeps homes unencrypted).
- `--insecure-vault` (or `--no-auth`) stores everything in plaintext, for
  throwaway setups.
- A bare `--dev` encrypts with a built-in, insecure dev key, so `make dev`
  exercises encryption.

Lose the passphrase and encrypted data is unrecoverable.

<a id="exposure"></a>**Exposure.** xbin runs arbitrary code by design and
does no TLS itself. Bind it to `127.0.0.1` and reach it over **Tailscale**,
or through a **TLS reverse proxy** (Caddy or Traefik; the session cookie
becomes `Secure` behind `X-Forwarded-Proto: https`). Never expose the port
raw to the internet. To publish a tile itself (HTTP(S), TCP or UDP), use
ingress ([ingress.md](/docs/ingress.md)), not the workspace port.

<a id="key-exchange"></a>**The front's key exchange.** What passes through a TLS connection or a
VPN can be recorded now and read once a quantum computer breaks the key exchange that began it, as
one would X25519 or P-256 alone. So a front should agree on **X25519MLKEM768**, which adds ML-KEM to
X25519. Browsers offer it by themselves (Chrome and Edge since 131, Firefox since 132, Safari since
26), always with TLS 1.3, and an older one gets X25519 from the same front as before. What each
front needs:

| In front | Has it | See to |
|---|---|---|
| the **Public HTTPS (Traefik)** tile | from the tile's version 13 | [updating the tile](/docs/changes/2026-12-31-public-https-post-quantum.md) |
| xbind's own listener for published tiles, with a certificate (`--ingress-cert`) | yes | nothing |
| Caddy | from 2.10 | no `curves` in the `tls` directive |
| nginx | with OpenSSL 3.5 or later (`nginx -V` says which): Ubuntu 26.04, Debian 13, RHEL 10.1, Alpine 3.22 | `TLSv1.3` in `ssl_protocols`, and no `ssl_ecdh_curve` that names curves: such a line replaces OpenSSL's list, and takes the new exchange out |
| Cloudflare | yes | the connection from there to your server is another one: your server needs it, too |
| Google Cloud's load balancers | since October 2026 | no SSL policy that says `DEFERRED` |
| Amazon CloudFront | yes | nothing |
| Amazon's load balancers (ALB, NLB) | with a security policy that has `PQ` in its name, and not `CNSA2` (those have ML-KEM-1024 alone, which browsers don't offer) | naming one, such as `ELBSecurityPolicy-TLS13-1-2-Res-PQ-2025-09`: the command line and CloudFormation take one without it otherwise |
| Tailscale | from 1.106, on both devices | updating both |
| WireGuard | no | a `PresharedKey` for each peer, taken there by another way than the tunnel, or TLS inside it |

The way from the front to xbind counts as well: xbind's own port speaks plain HTTP, so keep the
front on the same machine, or put one of the last two between them.

The tile, xbind's listener, Caddy 2.11 and the nginx of Ubuntu 26.04 were tried; the other rows are
what their makers' pages said in December 2026. To see what yours agrees on (OpenSSL 3.5 or later):

```sh
openssl s_client -connect blog.example.com:443 -servername blog.example.com </dev/null 2>/dev/null | grep 'TLS1.3 group'
```

It answers `Negotiated TLS1.3 group: X25519MLKEM768`, and nothing where the exchange is an old one.

**Sysctl** (on the host, once, for large workspaces): raise
`fs.inotify.max_user_watches` ([getting-started.md](/docs/getting-started.md)).
`bx doctor` checks the effective limit.
