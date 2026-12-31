// Package boot is the xbind daemon: everything cmd/xbind does after parsing
// its command line, as a function of one Config — Run(ctx, cfg). The steps
// a boot performs (auto-init, backfills, the privilege drop, the home
// migration, registry, broker, vault, ingress, isolation, the console) are
// an ordered list (Steps) so their edges are visible and testable, and the
// same code boots a workspace in a test process: no os.Exit, no signal
// handling, an injectable listener.
package boot

import (
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/sealed"
)

// Config is everything the daemon reads at boot: the flag block of
// cmd/xbind, the env-only settings boot consumes, and — documented in the
// same list so docs/config.md stays whole — the env-only settings other
// packages read where they are used (`readBy`). Precedence is flag, then
// env, then the default: a flag's default IS its env value. Struct tags:
//
//	flag   the --name (RegisterFlags); absent = env-only
//	env    the XBIN_* variable
//	def    the default when neither is set
//	doc    the help text (flag -h) and the docs/config.md description
//	readBy the package that reads the variable lazily (not boot)
//	secret never printed
type Config struct {
	Workspace     string `flag:"workspace" env:"XBIN_WORKSPACE" def:"/workspace" doc:"workspace directory"`
	Listen        string `flag:"listen" env:"XBIN_LISTEN" def:"127.0.0.1:8642" doc:"listen address"`
	Dev           bool   `flag:"dev" doc:"dev mode: web/docs served from source tree, debug logs"`
	DevOverlay    string `flag:"dev-overlay" env:"XBIN_DEV_OVERLAY" doc:"dev only (needs --dev): a directory whose files shadow the workspace's on the /c/ static plane — \x60make dev\x60 points it at workspace-template/ so the shell and admin tile are served from source without copying them into the workspace; manifests are never overlaid"`
	NoAuth        bool   `flag:"no-auth" doc:"disable auth (dev only; every request is admin)"`
	ScopeUIDs     bool   `flag:"scope-uids" doc:"run each scope's backends under a dedicated uid (requires root; auth tier 2)"`
	InsecureVault bool   `flag:"insecure-vault" doc:"store secrets AND resource data as PLAINTEXT at rest (not recommended; --no-auth implies it; a bare --dev instead auto-encrypts with a dev key)"`
	Isolate       bool   `flag:"isolate" doc:"run each backend in a per-component sandbox (namespaces + overlay rootfs; auth tier 3, needs --rootfs)"`
	Rootfs        string `flag:"rootfs" env:"XBIN_ROOTFS" doc:"base rootfs dir (unpacked OCI image) for --isolate sandboxes"`
	IngressListen string `flag:"ingress-listen" env:"XBIN_INGRESS_LISTEN" doc:"public ingress HTTP listener (docs/ingress.md; \"\" = off). Serves ONLY published tile routes — never the console"`
	IngressCert   string `flag:"ingress-cert" env:"XBIN_INGRESS_CERT" doc:"TLS certificate (PEM) for the ingress listener (with --ingress-key; reloaded on change)"`
	IngressKey    string `flag:"ingress-key" env:"XBIN_INGRESS_KEY" doc:"TLS key (PEM) for the ingress listener"`
	TrustedProxy  string `flag:"trusted-proxies" env:"XBIN_TRUSTED_PROXIES" doc:"comma-separated IPs/CIDRs of trusted reverse proxies whose X-Forwarded-For is honored (login throttle, session IP attribution, /c/ warm-IP gate). Default: trust nobody. REQUIRED when xbind sits behind a proxy, else all clients key on the proxy's IP"`
	ExternalURL   string `flag:"external-url" env:"XBIN_EXTERNAL_URL" doc:"the console's public base URL, e.g. https://xbin.corp.example — the stable address SSO redirect URIs are registered under (required for SSO login); also used for printed login/invite links. Empty on tunnel-only setups"`
	TileAssets    string `flag:"tile-assets" env:"XBIN_TILE_ASSETS" def:"legacy" doc:"how tile frontends' files are authorized (docs/auth.md §Tile asset gating): legacy = today's credential-less subresource rule (Fetch-Metadata + a recently signed-in IP; removed in the next release); tokens = strict, relative URLs carry a path-scoped asset token; origins = strict, each tile on its own origin under --tiles-domain (needs --external-url, wildcard DNS + TLS)"`
	TilesDomain   string `flag:"tiles-domain" env:"XBIN_TILES_DOMAIN" doc:"parent domain of the per-tile origins for --tile-assets=origins, e.g. tiles.xbin.corp.example (tiles at t-<id>.tiles.xbin.corp.example); must be same-site with --external-url; optional :port. Dev: shell at http://xbin.localhost:PORT, --tiles-domain xbin.localhost"`
	HomesEncrypt  string `flag:"homes-encrypt" env:"XBIN_HOMES_ENCRYPT" def:"auto" doc:"whether people's homes are encrypted (docs/isolation.md, Your home and what the host sees): auto = they are, wherever they can be — the workspace runs with --isolate, has a vault passphrase, and this host can mount an encrypted home: a new home is created encrypted, and an unencrypted one is replaced by a new, empty encrypted home at its person's next session (it is kept, not carried over); off = homes are unencrypted, as before this version: no home is made encrypted, and a person whose previous unencrypted home is still there uses it again (their encrypted home is kept, unmounted, until it is switched on again); a person with only an encrypted home keeps using it. To stay unencrypted through an upgrade to this version, set XBIN_HOMES_ENCRYPT=off before it"`
	HarnessDir    string `flag:"harness-dir" env:"XBIN_HARNESS_DIR" doc:"where the coding agents' managed versions are kept (docs/harnesses.md): one install per release, made by a sandbox and bound read-only into every terminal, agent session and tile sandbox; keep it off the workspace's filesystem, beside the base image (deploy/install.sh sets $PREFIX/harnesses). Default: <workspace>/.xbin/harness"`
	TileDeploys   string `flag:"tile-deployments" env:"XBIN_TILE_DEPLOYMENTS" def:"on" doc:"whether tiles may opt in to tile deployments — pausing live reload, deployments, promotion (docs/tile-deployments.md, The operator's switch): on = they may; off = nothing creates or extends deployment state, while resuming live reload onto main, restarting, removing a deployment, resetting its data, unprotecting, run now and purging a checkpoint stay allowed, so every tile can return to today's behaviour. Either way, existing deployment records keep governing what runs, and a tile that never opted in is untouched"`

	// env-only, consumed by boot
	VaultPassphrase  string `env:"XBIN_VAULT_PASSPHRASE" secret:"true" doc:"vault passphrase: auto-init/unseal the encryption barrier at boot (docs/auth.md §vault). Unset in production means the daemon starts SEALED (or LOCKED before first setup) until an admin unseals"`
	TempDemo         string `env:"XBIN_TEMP_DEMO" def:"off" doc:"a temporary demo workspace (docs/auth.md, Temporary demo workspaces): on (or 1) = nobody is asked for an account or a vault passphrase. In a workspace nobody has an account in, xbind makes the vault's passphrase itself and keeps it in .xbin/demo.json, opening the vault with it at every start (unless XBIN_VAULT_PASSPHRASE gives one, or the vault was set up before); at the first visit through the sign-in link the first-run sheet has xbind make an admin account with a password nobody knows, and the link signs a browser in as that account from then on, in sessions that end when the owner token is rotated or token sign-in is turned off. Whoever has the link is the demo's admin, and the vault's passphrase lies beside its data: only for a workspace that holds nothing worth keeping. A first-run page for the language model still follows where the host's file (XBIN_LLM_CONFIG) brings none. Nothing changes for a workspace that already has accounts. Ignored with --dev and --no-auth"`
	RequireReadGuard string `env:"XBIN_REQUIRE_READ_GUARD" def:"off" doc:"whether a tile terminal or agent session may start without the read guard (docs/isolation.md, Terminal isolation): off = on a kernel without Landlock it starts, guarded by its frozen mount table alone, and xbind says so at boot and in the admin console's runtime tab; on (or 1) = it does not start there. On a kernel with Landlock the guard is always installed or the session fails, whatever this says"`
	TerminalSurface  string `env:"XBIN_TERMINAL_SURFACE" def:"narrow" doc:"the kernel interfaces a tile terminal, agent session or tile sandbox is refused beyond the mount table (docs/isolation.md, Terminal isolation): narrow = io_uring, and sockets other than unix, inet, inet6 and netlink (netlink without netfilter and xfrm); wide = those stay available, as before v0.3.94. The mount table is frozen either way. A VM sandbox has its own kernel and is not under it"`
	Previews         string `env:"XBIN_PREVIEWS" def:"on" doc:"previews — xbind rendering a tile or a screen as the person who asks, read-only, in a confined headless Chromium (docs/protocol/preview.md): on = available when the workspace runs with --isolate, the base rootfs has Chromium and xbind's cgroup is delegated (so a render's memory is capped: XBIN_PREVIEW_MEM); uncapped = as on, and also where the cgroup is not delegated — a render then has no memory cap but its sized tmpfs mounts; off = POST /api/xbin/preview answers 503"`
	PreviewPerUser   string `env:"XBIN_PREVIEW_PER_USER" def:"1" doc:"previews one person may have rendering at a time (the next waits its turn in line: XBIN_PREVIEW_QUEUE_PER_USER)"`
	PreviewTotal     string `env:"XBIN_PREVIEW_TOTAL" def:"2" doc:"previews rendering at a time across the workspace; each holds a browser of its own (about 0.4 GB while it runs)"`
	PreviewQueuePer  string `env:"XBIN_PREVIEW_QUEUE_PER_USER" def:"8" doc:"previews of one person's that may wait in line for a turn to render (1–64, at most XBIN_PREVIEW_QUEUE_TOTAL); one past it is answered 429. A waiting preview holds no browser: its caller waits for its answer, up to a minute in line (less when XBIN_PREVIEW_TIMEOUT is over 45s: the wait and the render together stay within 105s)"`
	PreviewQueue     string `env:"XBIN_PREVIEW_QUEUE_TOTAL" def:"16" doc:"previews that may wait in line across the workspace (1–256); when a render ends the next goes round-robin across the people who wait, so one person's line doesn't hold back another's"`
	PreviewTimeout   string `env:"XBIN_PREVIEW_TIMEOUT" def:"45s" doc:"the longest one preview may take (a Go duration, 10s–120s); at it the render's sandbox is killed"`
	PreviewMem       string `env:"XBIN_PREVIEW_MEM" def:"1G" doc:"one preview's memory cap — plain bytes or a K/M/G/T suffix; a cgroup's, so it needs xbind's cgroup delegated (as XBIN_LIMIT_MEM); without that previews are unavailable unless XBIN_PREVIEWS=uncapped, and GET /api/xbin/preview reports memoryCap:false"`
	LimitMem         string `env:"XBIN_LIMIT_MEM" def:"2G" doc:"each tile backend's default cgroup v2 memory cap — plain bytes or a K/M/G/T suffix; active only when xbind's cgroup is delegated (systemd Delegate=yes / a container); an approver may raise it per tile (docs/isolation.md §Resource limits)"`
	Bin              string `env:"XBIN_BIN" doc:"directory holding the bx CLI, put on terminals' PATH (without --isolate: an isolated terminal's PATH is the rootfs's, whose bx it runs); default: next to the xbind binary, the repo's bin/ under --dev, then whatever is already on xbind's PATH"`
	PushRelay        string `env:"XBIN_PUSH_RELAY" def:"https://notif-fwd.xbin.dev" doc:"the push relay for the xbin app's notifications (relay/README.md); the default is the one the xbin project runs, the relay the App Store app registers its devices with. With XBIN_PUSH_RELAY_KEY: push is on and configured here (the admin route is read-only); alone: the relay an admin's opt-in (PUT /api/xbin/push/config) uses when it names none. Push stays off until an admin opts in"`
	PushRelayKey     string `env:"XBIN_PUSH_RELAY_KEY" secret:"true" doc:"this workspace's key at XBIN_PUSH_RELAY (what the relay's POST /v1/workspaces answered). A different key is a different relay workspace: the apps' handles that delivered under the old one read needsNewHandle until the apps renew them. The relay deletes a key never used within 30 days and one unused for 180; xbind checks the key at start and daily (a use), and GET /api/xbin/push/config reports keyError when the relay forgot it — then mint a new key and set it here"`
	IrohRelay        string `env:"XBIN_IROH_RELAY" doc:"the app tunnel's relay (docs/app-tunnel.md), over the admin's choice: n0 (n0's public relays), an https:// URL of a self-hosted iroh-relay (its token stays the admin's), or disabled (direct addresses only: tests and a LAN). Unset: what the admin console sets"`
	LLMConfig        string `env:"XBIN_LLM_CONFIG" doc:"the host's settings for the built-in LLM connector (docs/llm.md): a JSON file (comments allowed) with upstreams (keys by file: keyFile), default models, aliases, switches (what coding agents and terminals get of it among them: sessions) and quotas. What it sets is locked: the admin API and console show it read-only, as set by your host; lockAll: true locks every setting. Read at boot (a file that can't be read or is invalid stops the boot) and again when it or a key file changes. Unset: an admin configures the connector"`
	LLMCancelGrace   string `env:"XBIN_LLM_CANCEL_GRACE" def:"5s" doc:"how long the LLM connector keeps an upstream call whose client went away (docs/llm.md): providers report a call's usage at its end, so the answer is still read for this long to meter it exactly; after it the call is cut and what was relayed is charged as an estimate. A Go duration, at most 10m"`

	// env-only, read by the package that uses it (listed here so the
	// configuration reference is complete)
	SDKPath       string `env:"XBIN_SDK_PATH" readBy:"internal/deps" doc:"the xbin Go SDK checkout for the generated go.work and the sandbox bind (default: /opt/xbin/sdk, else the repo's sdk/ under --dev)"`
	LimitDisk     string `env:"XBIN_LIMIT_DISK" readBy:"internal/broker" def:"50G" doc:"each scope's default disk quota for tile state — plain bytes or a K/M/G/T suffix; an approver may raise it per scope (docs/isolation.md §Resource limits)"`
	Gocryptfs     string `env:"XBIN_GOCRYPTFS" readBy:"internal/resenc" doc:"the gocryptfs binary for encrypted file-backed resources (default: bundled next to xbind, then PATH; none ⇒ a tile that uses a filesystem, sqlite or blob resource is held until there is one — never plaintext)"`
	VolumeIdle    string `env:"XBIN_VOLUME_IDLE" readBy:"internal/resenc" doc:"how long the encrypted volume of a filesystem, sqlite or blob resource stays mounted once nobody uses it any more (docs/resources.md, Encryption at rest): a Go duration, for every volume; off = until the vault is sealed or xbind stops. Unset: 5m, and 1h for a volume made before v0.3.107, each mount of which takes 0.1 to 0.3 s and 76 MB. The next use mounts it again"`
	VolumeUndo    string `env:"XBIN_VOLUME_UNDO" readBy:"internal/resenc, internal/homestore" doc:"on = each volume's gocryptfs keeps an undo log for SQLite's files, so that a power cut in the middle of a write takes nothing that was synced, with a write-ahead log and with large transactions too (docs/resources.md, Encryption at rest). It costs one more sync for each commit into a write-ahead log. Unset or off: none is kept, as up to v0.3.111, and one that is there is still used, and removed. It counts from xbind's next start"`
	FuseOverlayfs string `env:"XBIN_FUSE_OVERLAYFS" readBy:"internal/sandbox" doc:"the fuse-overlayfs binary mounting sandbox roots (default: bundled next to xbind, then PATH; none ⇒ the kernel overlay)"`
	Iroh          string `env:"XBIN_IROH" readBy:"internal/apptunnel/sidecar" doc:"the xbin-iroh sidecar binary the app tunnel runs (default: the one embedded in xbind; a build without one and no XBIN_IROH ⇒ the tunnel reads unavailable)"`
	IrohLog       string `env:"XBIN_IROH_LOG" readBy:"internal/apptunnel/sidecar" doc:"the iroh sidecar's log level, error | warn | info | debug | trace, passed to xbin-iroh; its lines land in xbind's log. Unset: info for the sidecar, warn for iroh"`
	SandboxDebug  string `env:"XBIN_SANDBOX_DEBUG" readBy:"internal/sandbox" doc:"set to anything to make the sandbox init log its steps"`
	ConfineRoot   string `env:"XBIN_CONFINE_ROOT" readBy:"internal/confine" doc:"what mounts the throwaway root of a confined tool run (git, go, du … on workspace data; docs/isolation.md §Confined tool runs). Unset: the kernel's overlay, and fuse-overlayfs where the kernel refuses one. fuse: fuse-overlayfs, as terminals and backends use and as tool runs did up to v0.3.85 — slower to start; there in case a kernel's overlay misbehaves"`
	TestWipeClock string `env:"XBIN_TEST_WIPE_CLOCK" readBy:"internal/broker" doc:"tests only: a Go duration (+169h) the clock deleted tiles' wipes run on is shifted by, to drive their 7-day schedule (D352); never on a workspace whose data matters — xbind warns at boot when it is set"`
	TestMachine   string `env:"XBIN_TEST_MACHINE" readBy:"internal/boot" doc:"tests only: a fixed machine xbind reads in place of this one for the tile limits' maxima and rooms and the disk monitor — mem=<total>/<free>,disk=<total>/<free> in whole GiB, either part alone (the UI harness's limits pass runs on mem=64/48,disk=500/400); never on a workspace whose data matters — xbind warns at boot when it is set, and a value that is not one stops the boot"`
	TestAgentRing string `env:"XBIN_TEST_AGENT_RING" readBy:"internal/agent" doc:"tests only: an agent session's in-memory event ring holds this many events instead of its default (40 000 within 8 MiB) — the UI harness's agentKept pass overflows it in a few turns; pages older than the ring come from the session's kept log either way"`
	ConfineTrace  string `env:"XBIN_CONFINE_TRACE" readBy:"internal/confine" doc:"a file each confined tool run (git, go, … on workspace data) appends one line to: its start and end in Unix nanoseconds, 1 when sandboxed, and the tool — a measurement aid (the latency tests read it); unset: nothing is written"`
	HarnessNPM    string `env:"XBIN_HARNESS_NPM_REGISTRY" readBy:"internal/harness" doc:"the npm registry the coding agents' managed versions are looked up at and installed from (docs/harnesses.md), for a mirror: an http(s) URL (default: https://registry.npmjs.org). Not one: managed versions read unavailable, naming it"`
	HarnessGitHub string `env:"XBIN_HARNESS_GITHUB_API" readBy:"internal/harness" doc:"the GitHub API OpenCode's latest release is looked up at (docs/harnesses.md), for a mirror: an http(s) URL (default: https://api.github.com). Its tarball is still downloaded from github.com, and checked against the API's sha256 digest when it gives one"`
	BuildNet      string `env:"XBIN_BUILD_NET" readBy:"internal/runner" doc:"network of the sandboxed Go build under --isolate (D78): unset = public addresses only; host = the host's network (a GOPROXY or private modules on the LAN)"`
	GoCache       string `env:"XBIN_GO_CACHE" readBy:"internal/runner" doc:"the caches of the sandboxed Go builds under --isolate (docs/maintenance.md, Go builds of tiles): unset = a new tile's own behind the server's shared ones, which hold Go's library and, once a tile uses it, SQLite, compiled once, and which xbind makes in the background; own = each tile's own alone, as before, and no shared one is made"`
	GoBuild       string `env:"XBIN_GO_BUILD" readBy:"internal/runner" doc:"when a start runs go build under --isolate: unset = when something that the tile's last build read has changed (docs/elements.md, Runtimes & backend lifecycle), at every start where GOFLAGS, GOAMD64, GOARM64, GOEXPERIMENT or a GOTOOLCHAIN is set; always = at every start, as before"`
	Firecracker   string `env:"XBIN_FIRECRACKER" readBy:"internal/vm" doc:"the Firecracker binary VM sandboxes run in their namespace jail (default: bundled next to xbind, then PATH; none ⇒ VM sandboxes unavailable)"`
	VMKernel      string `env:"XBIN_VM_KERNEL" readBy:"internal/vm" doc:"the VM sandboxes' guest kernel (default: vmlinux next to xbind)"`
	VMAgent       string `env:"XBIN_VM_AGENT" readBy:"internal/vm" doc:"the guest agent packed as VM sandboxes' initramfs (default: xbin-vmagent next to xbind)"`
	MkfsErofs     string `env:"XBIN_MKFS_EROFS" readBy:"internal/vm" doc:"the static mkfs.erofs that builds the VM guests' read-only rootfs image (default: bundled next to xbind, then PATH)"`
	QEMU          string `env:"XBIN_QEMU" readBy:"internal/vm" doc:"the static qemu-system-x86_64 that emulates VM sandboxes where KVM isn't usable; its boot blobs qemu-bios-microvm.bin and qemu-pvh.bin sit next to it (default: bundled next to xbind; none ⇒ no emulation)"`
	VhostVsock    string `env:"XBIN_VHOST_VSOCK" readBy:"internal/vm" doc:"the static vhost-device-vsock serving an emulated VM's vsock (default: bundled next to xbind)"`
	VMAccel       string `env:"XBIN_VM_ACCEL" readBy:"internal/vm" doc:"how VM sandboxes run: unset = Firecracker on KVM, else emulated when KVM isn't usable; kvm = never emulate; emulate = always (testing)"`

	// Runtime injection — not settings. Version is the build id main
	// resolves; Listener replaces the console listener (tests bind :0 and set
	// Listen to the bound address); Ready runs once the console listener
	// serves; Privileges nil ⇒ the real setuid path; Stdout nil ⇒ os.Stdout;
	// GoVersionsDelay is how long after boot the D166 upgrade check's first
	// pass waits (0 ⇒ 30 s; tests shorten it); IconsAhead makes the tile icon
	// renderer ready as soon as xbind serves (main; a test's boot draws none).
	Version string
	// Sealed replaces the compiled-in table of sealed components
	// (sealed.Table) — tests only; nil ⇒ the table. Never a setting: no
	// flag, variable or workspace file declares a sealed component.
	Sealed []sealed.Spec
	// SealedBin is the directory of the release's prebuilt sealed backends
	// ("" ⇒ sealed/ beside the xbind binary); tests point it at a fixture.
	SealedBin string
	// sealedGateOff serves without the sealed route gate (tests only, and
	// only from this package: server.Server.SealedGateOff).
	sealedGateOff   bool
	Listener        net.Listener
	Ready           func(addr string)
	Privileges      Privileges
	Stdout          io.Writer
	GoVersionsDelay time.Duration
	IconsAhead      bool
}

// RegisterFlags declares every `flag`-tagged field on fs, its default being
// the env value when set, else `def` (that is the precedence: flag > env >
// default). Bool flags have no env form.
func (c *Config) RegisterFlags(fs *flag.FlagSet) {
	v := reflect.ValueOf(c).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := f.Tag.Get("flag")
		if name == "" {
			continue
		}
		doc := f.Tag.Get("doc")
		switch f.Type.Kind() {
		case reflect.String:
			fs.StringVar(v.Field(i).Addr().Interface().(*string), name, envOr(f.Tag.Get("env"), f.Tag.Get("def")), doc)
		case reflect.Bool:
			fs.BoolVar(v.Field(i).Addr().Interface().(*bool), name, false, doc)
		}
	}
}

// FromEnv fills the env-only string settings from the environment (or their
// defaults). Flag-tagged fields are left alone: RegisterFlags gave them the
// env value as their default.
func (c *Config) FromEnv() {
	v := reflect.ValueOf(c).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Tag.Get("flag") != "" || f.Tag.Get("env") == "" || f.Type.Kind() != reflect.String {
			continue
		}
		v.Field(i).SetString(envOr(f.Tag.Get("env"), f.Tag.Get("def")))
	}
}

// Setting is one row of the configuration reference (docs/config.md).
type Setting struct {
	Field, Flag, Env, Default, ReadBy, Doc string
	Bool, Secret                           bool
}

// Settings lists every setting in Config order — the source of docs/config.md.
func Settings() []Setting {
	var out []Setting
	t := reflect.TypeOf(Config{})
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Tag.Get("flag") == "" && f.Tag.Get("env") == "" {
			continue
		}
		out = append(out, Setting{
			Field: f.Name, Flag: f.Tag.Get("flag"), Env: f.Tag.Get("env"), Default: f.Tag.Get("def"),
			ReadBy: f.Tag.Get("readBy"), Doc: f.Tag.Get("doc"),
			Bool: f.Type.Kind() == reflect.Bool, Secret: f.Tag.Get("secret") == "true",
		})
	}
	return out
}

// derived is what Validate resolves from the raw settings.
type derived struct {
	ws          string
	trusted     []netip.Prefix
	externalURL string
	overlay     string
}

// Validate checks the settings the way main always did — the same messages,
// as errors instead of exits — and resolves the derived values.
func (c *Config) Validate() (derived, error) {
	var d derived
	trusted, err := ParseTrustedProxies(c.TrustedProxy)
	if err != nil {
		return d, fmt.Errorf("bad --trusted-proxies: %w", err)
	}
	d.trusted = trusted
	d.externalURL = strings.TrimRight(c.ExternalURL, "/")
	if d.externalURL != "" {
		u, err := url.Parse(d.externalURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
			return d, fmt.Errorf("bad --external-url %q: want http(s)://host[:port] with no path", c.ExternalURL)
		}
	}
	if err := c.validateTileAssets(d.externalURL); err != nil {
		return d, err
	}
	if c.HomesEncrypt != "" && c.HomesEncrypt != "auto" && c.HomesEncrypt != "off" {
		return d, fmt.Errorf("bad --homes-encrypt %q: want auto or off", c.HomesEncrypt)
	}
	if c.TileDeploys != "" && c.TileDeploys != "on" && c.TileDeploys != "off" {
		return d, fmt.Errorf("bad --tile-deployments %q: want on or off", c.TileDeploys)
	}
	switch c.TempDemo {
	case "", "off", "0", "on", "1":
	default:
		return d, fmt.Errorf("bad XBIN_TEMP_DEMO %q: want on or off", c.TempDemo)
	}
	switch c.RequireReadGuard {
	case "", "off", "0", "on", "1":
	default:
		return d, fmt.Errorf("bad XBIN_REQUIRE_READ_GUARD %q: want on or off", c.RequireReadGuard)
	}
	if c.TerminalSurface != "" && c.TerminalSurface != "narrow" && c.TerminalSurface != "wide" {
		return d, fmt.Errorf("bad XBIN_TERMINAL_SURFACE %q: want narrow or wide", c.TerminalSurface)
	}
	if d.ws, err = filepath.Abs(c.Workspace); err != nil {
		return d, err
	}
	if c.DevOverlay != "" {
		if !c.Dev {
			return d, fmt.Errorf("--dev-overlay needs --dev (it serves unreviewed files over the workspace's)")
		}
		if d.overlay, err = filepath.Abs(c.DevOverlay); err != nil {
			return d, err
		}
		if fi, err := os.Stat(d.overlay); err != nil || !fi.IsDir() {
			return d, fmt.Errorf("--dev-overlay %q is not a directory", d.overlay)
		}
	}
	return d, nil
}

// ParseTrustedProxies parses the --trusted-proxies value: comma-separated
// IPs (→ host prefixes) or CIDRs.
func ParseTrustedProxies(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if a, err := netip.ParseAddr(part); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		return nil, fmt.Errorf("%q is neither an IP nor a CIDR", part)
	}
	return out, nil
}

func envOr(k, def string) string {
	if k == "" {
		return def
	}
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// validateTileAssets checks --tile-assets / --tiles-domain: origins needs
// both a tiles domain and the external URL (scheme and port of the tile
// origins, and the site they must share), and the tiles domain must plausibly
// be same-site with it — a tile cookie on another site is third-party in the
// embedding shell and browsers drop it. (A real same-site check needs the
// public-suffix list; this refuses the shapes that are certainly wrong.)
func (c *Config) validateTileAssets(external string) error {
	switch c.TileAssets {
	case "", "legacy", "tokens", "origins":
	default:
		return fmt.Errorf("bad --tile-assets %q: want legacy, tokens or origins", c.TileAssets)
	}
	td := c.tilesDomain()
	if c.TileAssets != "origins" {
		if td != "" {
			return fmt.Errorf("--tiles-domain is only used with --tile-assets=origins")
		}
		return nil
	}
	if td == "" || external == "" {
		return fmt.Errorf("--tile-assets=origins needs --tiles-domain and --external-url (the tile origins share the console's site, scheme and port)")
	}
	host := td
	if h, _, err := net.SplitHostPort(td); err == nil {
		host = h
	}
	if strings.ContainsAny(host, "/:*@ ") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || !strings.Contains(host, ".") && host != "localhost" {
		return fmt.Errorf("bad --tiles-domain %q: want a hostname like tiles.xbin.example.com (optionally :port), no scheme or wildcard", c.TilesDomain)
	}
	u, _ := url.Parse(external)
	ext := strings.ToLower(u.Hostname())
	if net.ParseIP(ext) != nil || !strings.Contains(ext, ".") {
		return fmt.Errorf("--tile-assets=origins needs --external-url on a hostname with a parent domain (not %q): tile origins must be same-site subdomains — dev: http://xbin.localhost:PORT", ext)
	}
	parent := ext[strings.IndexByte(ext, '.')+1:]
	if host != ext && !strings.HasSuffix(host, "."+ext) &&
		!(strings.HasSuffix(host, "."+parent) && strings.Count(host, ".") >= strings.Count(ext, ".")) {
		return fmt.Errorf("--tiles-domain %q is not same-site with --external-url %q: use a subdomain of %s (e.g. tiles.%s)", host, external, parent, ext)
	}
	return nil
}

// tempDemo reports XBIN_TEMP_DEMO=on in a workspace that signs people in:
// --dev seeds its own admin and --no-auth has no sign-in, so neither has a
// first run to shorten (tempdemo.go).
func (c *Config) tempDemo() bool {
	return (c.TempDemo == "on" || c.TempDemo == "1") && !c.Dev && !c.NoAuth
}

// tileDeploysClosed reports --tile-deployments=off: opting in to tile
// deployments is closed ("" is the default, on).
func (c *Config) tileDeploysClosed() bool { return c.TileDeploys == "off" }

// homesEncryptOff reports --homes-encrypt=off: no home is made encrypted,
// and a person whose previous plaintext home is still there uses it again
// (D262); a person with only an encrypted home keeps it.
func (c *Config) homesEncryptOff() bool { return c.HomesEncrypt == "off" }

// tilesDomain is --tiles-domain normalized (lowercase, trimmed).
func (c *Config) tilesDomain() string { return strings.ToLower(strings.TrimSpace(c.TilesDomain)) }

// secureOrigin: an https external URL, or a *.localhost one (a secure
// context in browsers).
func secureOrigin(external string) bool {
	u, err := url.Parse(external)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return u.Scheme == "https" || h == "localhost" || strings.HasSuffix(h, ".localhost")
}
