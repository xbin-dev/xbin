# xbind configuration

Every setting the daemon reads, in one place. This page is generated from
the daemon's configuration struct (`internal/boot.Config`; `make check` fails
when it is stale), so it is complete by construction.

**Precedence:** a command-line flag beats its environment variable, which
beats the default. A flag's default *is* the environment variable's value
when one is set (`xbind -h` shows the resolved defaults). Boolean flags have
no environment form. Settings marked *read by* are consulted by that
package where they are used, not at boot; they are listed here so nothing
is undocumented.

```
xbind init <dir>     scaffold a workspace (also happens automatically on an
                     empty --workspace)
xbind [flags]        serve a workspace
xbind version
```

| Setting | Flag | Environment | Default | Read by | What it does |
|---|---|---|---|---|---|
| Workspace | `--workspace` | `XBIN_WORKSPACE` | `/workspace` | boot | workspace directory |
| Listen | `--listen` | `XBIN_LISTEN` | `127.0.0.1:8642` | boot | listen address |
| Dev | `--dev` |  | off | boot | dev mode: web/docs served from source tree, debug logs |
| DevOverlay | `--dev-overlay` | `XBIN_DEV_OVERLAY` |  | boot | dev only (needs --dev): a directory whose files shadow the workspace's on the /c/ static plane — `make dev` points it at workspace-template/ so the shell and admin tile are served from source without copying them into the workspace; manifests are never overlaid |
| NoAuth | `--no-auth` |  | off | boot | disable auth (dev only; every request is admin) |
| ScopeUIDs | `--scope-uids` |  | off | boot | run each scope's backends under a dedicated uid (requires root; auth tier 2) |
| InsecureVault | `--insecure-vault` |  | off | boot | store secrets AND resource data as PLAINTEXT at rest (not recommended; --no-auth implies it; a bare --dev instead auto-encrypts with a dev key) |
| Isolate | `--isolate` |  | off | boot | run each backend in a per-component sandbox (namespaces + overlay rootfs; auth tier 3, needs --rootfs) |
| Rootfs | `--rootfs` | `XBIN_ROOTFS` |  | boot | base rootfs dir (unpacked OCI image) for --isolate sandboxes |
| IngressListen | `--ingress-listen` | `XBIN_INGRESS_LISTEN` |  | boot | public ingress HTTP listener (docs/ingress.md; "" = off). Serves ONLY published tile routes — never the console |
| IngressCert | `--ingress-cert` | `XBIN_INGRESS_CERT` |  | boot | TLS certificate (PEM) for the ingress listener (with --ingress-key; reloaded on change) |
| IngressKey | `--ingress-key` | `XBIN_INGRESS_KEY` |  | boot | TLS key (PEM) for the ingress listener |
| TrustedProxy | `--trusted-proxies` | `XBIN_TRUSTED_PROXIES` |  | boot | comma-separated IPs/CIDRs of trusted reverse proxies whose X-Forwarded-For is honored (login throttle, session IP attribution, /c/ warm-IP gate). Default: trust nobody. REQUIRED when xbind sits behind a proxy, else all clients key on the proxy's IP |
| ExternalURL | `--external-url` | `XBIN_EXTERNAL_URL` |  | boot | the console's public base URL, e.g. https://xbin.corp.example — the stable address SSO redirect URIs are registered under (required for SSO login); also used for printed login/invite links. Empty on tunnel-only setups |
| TileAssets | `--tile-assets` | `XBIN_TILE_ASSETS` | `legacy` | boot | how tile frontends' files are authorized (docs/auth.md §Tile asset gating): legacy = today's credential-less subresource rule (Fetch-Metadata + a recently signed-in IP; removed in the next release); tokens = strict, relative URLs carry a path-scoped asset token; origins = strict, each tile on its own origin under --tiles-domain (needs --external-url, wildcard DNS + TLS) |
| TilesDomain | `--tiles-domain` | `XBIN_TILES_DOMAIN` |  | boot | parent domain of the per-tile origins for --tile-assets=origins, e.g. tiles.xbin.corp.example (tiles at t-<id>.tiles.xbin.corp.example); must be same-site with --external-url; optional :port. Dev: shell at http://xbin.localhost:PORT, --tiles-domain xbin.localhost |
| HomesEncrypt | `--homes-encrypt` | `XBIN_HOMES_ENCRYPT` | `auto` | boot | whether people's homes are encrypted (docs/isolation.md, Your home and what the host sees): auto = they are, wherever they can be — the workspace runs with --isolate, has a vault passphrase, and this host can mount an encrypted home: a new home is created encrypted, and an unencrypted one is replaced by a new, empty encrypted home at its person's next session (it is kept, not carried over); off = homes are unencrypted, as before this version: no home is made encrypted, and a person whose previous unencrypted home is still there uses it again (their encrypted home is kept, unmounted, until it is switched on again); a person with only an encrypted home keeps using it. To stay unencrypted through an upgrade to this version, set XBIN_HOMES_ENCRYPT=off before it |
| TileDeploys | `--tile-deployments` | `XBIN_TILE_DEPLOYMENTS` | `on` | boot | whether tiles may opt in to tile deployments — pausing live reload, deployments, promotion (docs/tile-deployments.md, The operator's switch): on = they may; off = nothing creates or extends deployment state, while resuming live reload onto main, restarting, removing a deployment, resetting its data, unprotecting, run now and purging a checkpoint stay allowed, so every tile can return to today's behaviour. Either way, existing deployment records keep governing what runs, and a tile that never opted in is untouched |
| VaultPassphrase |  | `XBIN_VAULT_PASSPHRASE` |  | boot | vault passphrase: auto-init/unseal the encryption barrier at boot (docs/auth.md §vault). Unset in production means the daemon starts SEALED (or LOCKED before first setup) until an admin unseals *(secret: never logged)* |
| TempDemo |  | `XBIN_TEMP_DEMO` | `off` | boot | a temporary demo workspace (docs/auth.md, Temporary demo workspaces): on (or 1) = nobody is asked for an account or a vault passphrase. In a workspace nobody has an account in, xbind makes the vault's passphrase itself and keeps it in .xbin/demo.json, opening the vault with it at every start (unless XBIN_VAULT_PASSPHRASE gives one, or the vault was set up before); at the first visit through the sign-in link the first-run sheet has xbind make an admin account with a password nobody knows, and the link signs a browser in as that account from then on, in sessions that end when the owner token is rotated or token sign-in is turned off. Whoever has the link is the demo's admin, and the vault's passphrase lies beside its data: only for a workspace that holds nothing worth keeping. A first-run page for the language model still follows where the host's file (XBIN_LLM_CONFIG) brings none. Nothing changes for a workspace that already has accounts. Ignored with --dev and --no-auth |
| Previews |  | `XBIN_PREVIEWS` | `on` | boot | previews — xbind rendering a tile or a screen as the person who asks, read-only, in a confined headless Chromium (docs/protocol/preview.md): on = available when the workspace runs with --isolate, the base rootfs has Chromium and xbind's cgroup is delegated (so a render's memory is capped: XBIN_PREVIEW_MEM); uncapped = as on, and also where the cgroup is not delegated — a render then has no memory cap but its sized tmpfs mounts; off = POST /api/xbin/preview answers 503 |
| PreviewPerUser |  | `XBIN_PREVIEW_PER_USER` | `1` | boot | previews one person may have rendering at a time (the next waits its turn in line: XBIN_PREVIEW_QUEUE_PER_USER) |
| PreviewTotal |  | `XBIN_PREVIEW_TOTAL` | `2` | boot | previews rendering at a time across the workspace; each holds a browser of its own (about 0.4 GB while it runs) |
| PreviewQueuePer |  | `XBIN_PREVIEW_QUEUE_PER_USER` | `8` | boot | previews of one person's that may wait in line for a turn to render (1–64, at most XBIN_PREVIEW_QUEUE_TOTAL); one past it is answered 429. A waiting preview holds no browser: its caller waits for its answer, up to a minute in line (less when XBIN_PREVIEW_TIMEOUT is over 45s: the wait and the render together stay within 105s) |
| PreviewQueue |  | `XBIN_PREVIEW_QUEUE_TOTAL` | `16` | boot | previews that may wait in line across the workspace (1–256); when a render ends the next goes round-robin across the people who wait, so one person's line doesn't hold back another's |
| PreviewTimeout |  | `XBIN_PREVIEW_TIMEOUT` | `45s` | boot | the longest one preview may take (a Go duration, 10s–120s); at it the render's sandbox is killed |
| PreviewMem |  | `XBIN_PREVIEW_MEM` | `1G` | boot | one preview's memory cap — plain bytes or a K/M/G/T suffix; a cgroup's, so it needs xbind's cgroup delegated (as XBIN_LIMIT_MEM); without that previews are unavailable unless XBIN_PREVIEWS=uncapped, and GET /api/xbin/preview reports memoryCap:false |
| LimitMem |  | `XBIN_LIMIT_MEM` | `2G` | boot | each tile backend's default cgroup v2 memory cap — plain bytes or a K/M/G/T suffix; active only when xbind's cgroup is delegated (systemd Delegate=yes / a container); an approver may raise it per tile (docs/isolation.md §Resource limits) |
| Bin |  | `XBIN_BIN` |  | boot | directory holding the bx CLI, put on terminals' PATH (without --isolate: an isolated terminal's PATH is the rootfs's, whose bx it runs); default: next to the xbind binary, the repo's bin/ under --dev, then whatever is already on xbind's PATH |
| PushRelay |  | `XBIN_PUSH_RELAY` | `https://notif-fwd.xbin.dev` | boot | the push relay for the xbin app's notifications (relay/README.md); the default is the one the xbin project runs, the relay the App Store app registers its devices with. With XBIN_PUSH_RELAY_KEY: push is on and configured here (the admin route is read-only); alone: the relay an admin's opt-in (PUT /api/xbin/push/config) uses when it names none. Push stays off until an admin opts in |
| PushRelayKey |  | `XBIN_PUSH_RELAY_KEY` |  | boot | this workspace's key at XBIN_PUSH_RELAY (what the relay's POST /v1/workspaces answered). A different key is a different relay workspace: the apps' handles that delivered under the old one read needsNewHandle until the apps renew them. The relay deletes a key never used within 30 days and one unused for 180; xbind checks the key at start and daily (a use), and GET /api/xbin/push/config reports keyError when the relay forgot it — then mint a new key and set it here *(secret: never logged)* |
| IrohRelay |  | `XBIN_IROH_RELAY` |  | boot | the app tunnel's relay (docs/app-tunnel.md), over the admin's choice: n0 (n0's public relays), an https:// URL of a self-hosted iroh-relay (its token stays the admin's), or disabled (direct addresses only: tests and a LAN). Unset: what the admin console sets |
| LLMConfig |  | `XBIN_LLM_CONFIG` |  | boot | the host's settings for the built-in LLM connector (docs/llm.md): a JSON file (comments allowed) with upstreams (keys by file: keyFile), default models, aliases, switches (what coding agents and terminals get of it among them: sessions) and quotas. What it sets is locked: the admin API and console show it read-only, as set by your host; lockAll: true locks every setting. Read at boot (a file that can't be read or is invalid stops the boot) and again when it or a key file changes. Unset: an admin configures the connector |
| LLMCancelGrace |  | `XBIN_LLM_CANCEL_GRACE` | `5s` | boot | how long the LLM connector keeps an upstream call whose client went away (docs/llm.md): providers report a call's usage at its end, so the answer is still read for this long to meter it exactly; after it the call is cut and what was relayed is charged as an estimate. A Go duration, at most 10m |
| SDKPath |  | `XBIN_SDK_PATH` |  | `internal/deps` | the xbin Go SDK checkout for the generated go.work and the sandbox bind (default: /opt/xbin/sdk, else the repo's sdk/ under --dev) |
| LimitDisk |  | `XBIN_LIMIT_DISK` | `50G` | `internal/broker` | each scope's default disk quota for tile state — plain bytes or a K/M/G/T suffix; an approver may raise it per scope (docs/isolation.md §Resource limits) |
| Gocryptfs |  | `XBIN_GOCRYPTFS` |  | `internal/resenc` | the gocryptfs binary for encrypted file-backed resources (default: bundled next to xbind, then PATH; none ⇒ a tile that uses a filesystem, sqlite or blob resource is held until there is one — never plaintext) |
| FuseOverlayfs |  | `XBIN_FUSE_OVERLAYFS` |  | `internal/sandbox` | the fuse-overlayfs binary mounting sandbox roots (default: bundled next to xbind, then PATH; none ⇒ the kernel overlay) |
| Iroh |  | `XBIN_IROH` |  | `internal/apptunnel/sidecar` | the xbin-iroh sidecar binary the app tunnel runs (default: the one embedded in xbind; a build without one and no XBIN_IROH ⇒ the tunnel reads unavailable) |
| IrohLog |  | `XBIN_IROH_LOG` |  | `internal/apptunnel/sidecar` | the iroh sidecar's log level, error \| warn \| info \| debug \| trace, passed to xbin-iroh; its lines land in xbind's log. Unset: info for the sidecar, warn for iroh |
| SandboxDebug |  | `XBIN_SANDBOX_DEBUG` |  | `internal/sandbox` | set to anything to make the sandbox init log its steps |
| ConfineRoot |  | `XBIN_CONFINE_ROOT` |  | `internal/confine` | what mounts the throwaway root of a confined tool run (git, go, du … on workspace data; docs/isolation.md §Confined tool runs). Unset: the kernel's overlay, and fuse-overlayfs where the kernel refuses one. fuse: fuse-overlayfs, as terminals and backends use and as tool runs did up to v0.3.85 — slower to start; there in case a kernel's overlay misbehaves |
| ConfineTrace |  | `XBIN_CONFINE_TRACE` |  | `internal/confine` | a file each confined tool run (git, go, … on workspace data) appends one line to: its start and end in Unix nanoseconds, 1 when sandboxed, and the tool — a measurement aid (the latency tests read it); unset: nothing is written |
| BuildNet |  | `XBIN_BUILD_NET` |  | `internal/runner` | network of the sandboxed Go build under --isolate (D78): unset = public addresses only; host = the host's network (a GOPROXY or private modules on the LAN) |
| Firecracker |  | `XBIN_FIRECRACKER` |  | `internal/vm` | the Firecracker binary VM sandboxes run in their namespace jail (default: bundled next to xbind, then PATH; none ⇒ VM sandboxes unavailable) |
| VMKernel |  | `XBIN_VM_KERNEL` |  | `internal/vm` | the VM sandboxes' guest kernel (default: vmlinux next to xbind) |
| VMAgent |  | `XBIN_VM_AGENT` |  | `internal/vm` | the guest agent packed as VM sandboxes' initramfs (default: xbin-vmagent next to xbind) |
| MkfsErofs |  | `XBIN_MKFS_EROFS` |  | `internal/vm` | the static mkfs.erofs that builds the VM guests' read-only rootfs image (default: bundled next to xbind, then PATH) |
| QEMU |  | `XBIN_QEMU` |  | `internal/vm` | the static qemu-system-x86_64 that emulates VM sandboxes where KVM isn't usable; its boot blobs qemu-bios-microvm.bin and qemu-pvh.bin sit next to it (default: bundled next to xbind; none ⇒ no emulation) |
| VhostVsock |  | `XBIN_VHOST_VSOCK` |  | `internal/vm` | the static vhost-device-vsock serving an emulated VM's vsock (default: bundled next to xbind) |
| VMAccel |  | `XBIN_VM_ACCEL` |  | `internal/vm` | how VM sandboxes run: unset = Firecracker on KVM, else emulated when KVM isn't usable; kvm = never emulate; emulate = always (testing) |

The vault's boot mode follows from these settings, first match wins:
`XBIN_VAULT_PASSPHRASE` set → auto-unseal; `--insecure-vault` or `--no-auth` →
plaintext at rest; `--dev` → a built-in dev key (insecure); otherwise the
daemon starts sealed (a barrier exists) or locked (none yet) until an admin
unseals it — see [auth.md](/docs/auth.md).
