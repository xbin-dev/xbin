#!/usr/bin/env bash
# UI harness for xbin: fresh workspace → seed orgs/net-sets/users/tiles via the
# API → Playwright screenshots of the org-networking surfaces (D54) into
# $HARNESS_DIR/out, so a change to the admin console, the organisations tile,
# the tile popover or the terminal scope menu can be eyeballed without a
# browser session. Not a test suite (AGENTS.md: the frontend has none) — a
# way to LOOK. Needs node + Playwright with its Chromium: `npm i -g playwright
# && npx playwright install chromium`, or point PLAYWRIGHT_DIR at a checkout
# that has it in node_modules.
#
#   ./run.sh --all [-j N]      THE TEST RUN: every asserting pass, each on a
#                       fresh instance of the kind it declares (passes.js),
#                       N at once, one summary, non-zero on any FAIL, SKIP
#                       that wasn't declared, or pass that couldn't run —
#                       all.js; README.md has the options (--changed REV, …)
#   ./run.sh            build, fresh workspace, seed, shoot, stop xbind
#   ./run.sh --keep     same, but leave xbind running on $PORT
#   ./run.sh --boot     fresh workspace and seed, no pass; xbind stays up
#                       (HARNESS_NO_BUILD=1: the binaries are built already)
#   ./run.sh --restart  rebuild xbind and restart it on the EXISTING workspace
#                       (no reseed), then shoot; xbind stays up
#   ./run.sh --shots [pass…]   only shoot against the running instance —
#                       every pass, or just the named ones (node shots.js --list)
#   ./run.sh --stop     stop xbind
#   TILE_ASSETS=tokens|origins ./run.sh …   the same under strict tile asset gating
#   HARNESS_THEME=light ./run.sh …   every browser context reports a light
#                       system (default dark, lib.js): documents that follow
#                       the person's theme draw Concrete Day (D184)
#   HARNESS_ISOLATE=1 (or ISOLATE=1) [ROOTFS=dir] ./run.sh …   xbind --isolate
#                       over ROOTFS (else $XBIN_TEST_ROOTFS, else the repo's
#                       .rootfs): backends and tile sandboxes run live, and
#                       the livereload, deployments and sandboxes passes drive
#                       them; the other passes are written for the default,
#                       unisolated harness
#   HARNESS_NO_OVERLAY=1 ./run.sh --keep oldScaffold   serve the workspace's
#                       own scaffold copies (no --dev-overlay): the oldScaffold
#                       pass swaps shell/ and tiles/admin/ for the last
#                       release's (HARNESS_OLD_SCAFFOLD, a git tag) and puts
#                       them back; under the overlay it SKIPs, said so
#   HARNESS_ISOLATE=1 HARNESS_AGENT_PARTITION=1 ./run.sh …   seed apps/agent
#                       partitioned (the template's default for new
#                       instances; otherwise it is seeded unpartitioned, as
#                       every other agent pass and the isolated sandbox
#                       passes expect): the admin's page is their own
#                       partition — the agentTemplate pass runs against it,
#                       and agentHomes (shared chats, two homes) needs it,
#                       as does agentHosted (non-secure, hosted chats)
#   HARNESS_IROH=path ./run.sh …   the app tunnel's sidecar xbind runs
#                       (XBIN_IROH, relays off): default bin/xbin-iroh when
#                       built (hack/build-xbin-iroh.sh bin), else bin/fakeiroh
#                       (built here); the apptunnel and pairing passes pair
#                       real phones through it (bin/tunnelpair)
#   HARNESS_GO_TAGS=sealedfixture ./run.sh …   build xbind with these go
#                       build tags: sealedfixture gives it two fixture
#                       system components (internal/sealed/table_fixture.go),
#                       which the systemPage pass lists and the oldScaffold
#                       pass checks an old shell never shows
#   HARNESS_GO_TAGS=xbin_harness_gitca ./run.sh --keep importSignIn   an
#                       xbind whose git trusts the certificate the pass's
#                       https git server writes to $HARNESS_DIR/gitca.pem
#                       (XBIN_HARNESS_GIT_CAINFO; that build alone reads it)
#   HARNESS_SEED=demo ./run.sh --keep [pass…]   seed the demo film set
#                       (hack/demo/seed.sh: Larkspan, a fictional company's
#                       workspace — hack/demo/README.md) instead of the test
#                       seed, with fakeopenai playing hack/demo's script; the
#                       passes default to demoStills (the test passes need
#                       the test seed)
set -euo pipefail
H="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$H/../.." && pwd)"
# the parallel test run is all.js's: it picks ports, dirs and instances itself
case "${1:-}" in
  --all|--changed|--list-runs) exec node "$H/all.js" "$@" ;;
  ''|--keep|--boot|--restart|--shots|--stop) ;;
  # (anything else once was the default run: --help stopped what ran on $PORT and wiped the workspace)
  -h|--help) sed -n '2,/^set -euo/{/^#/s/^# \{0,1\}//p}' "$H/run.sh"; exit 0 ;;
  *) echo "run.sh: no such mode: $1 (run.sh --help lists them)" >&2; exit 2 ;;
esac
export PORT=${PORT:-8697}
# the xbind this instance runs: bin/xbind (built below), or HARNESS_XBIND —
# all.js's build with HARNESS_GO_TAGS, kept apart from bin/xbind so the
# instances beside it run the default build
XBIND=${HARNESS_XBIND:-$REPO/bin/xbind}
# Workspace + screenshots live OUTSIDE the repo by default (set HARNESS_DIR
# to move them); both are throwaway.
export HARNESS_DIR=${HARNESS_DIR:-${TMPDIR:-/tmp}/xbin-ui-harness}
export WS="$HARNESS_DIR/ws"
# TILE_ASSETS selects strict tile asset gating (docs/auth.md §Tile asset
# gating): legacy (default), tokens, or origins — origins serves the shell at
# xbin.localhost and each tile at t-<id>.xbin.localhost (browsers resolve
# *.localhost to loopback; shots.js pins it for Chromium).
export TILE_ASSETS=${TILE_ASSETS:-legacy}
if [[ "$TILE_ASSETS" == origins ]]; then
  export URL="http://xbin.localhost:$PORT"
  asset_flags=(--tile-assets origins --tiles-domain xbin.localhost)
else
  export URL="http://127.0.0.1:$PORT"
  asset_flags=(--tile-assets "$TILE_ASSETS")
fi
# HARNESS_ISOLATE=1 (ISOLATE=1 alike): xbind runs backends in per-component
# sandboxes (--isolate) on a rootfs: ROOTFS, else XBIN_TEST_ROOTFS, else the
# repo's .rootfs (make rootfs; a worktree borrows the main checkout's). Passes
# read HARNESS_ISOLATE: without it a backend half asserts the isolation
# refusal and prints SKIP; under it tile sandboxes run live and the sandboxes
# pass drives one. Needs user namespaces; XBIN_FUSE_OVERLAYFS reaches xbind
# from the environment. Run it for the passes that ask for it: the scripted
# fake agent (XBIN_AGENT_FAKE, a host path) can't start inside a tile
# sandbox, so the agent passes (agentTab…) fail under it.
HARNESS_ISOLATE=${HARNESS_ISOLATE:-${ISOLATE:-}}
if [[ "$HARNESS_ISOLATE" == 0 ]]; then HARNESS_ISOLATE=""; fi
export HARNESS_ISOLATE
iso_flags=()
if [[ -n "$HARNESS_ISOLATE" ]]; then
  ROOTFS=${ROOTFS:-${XBIN_TEST_ROOTFS:-$REPO/.rootfs}}
  iso_flags=(--isolate --rootfs "$ROOTFS")
fi
export OUT="$HARNESS_DIR/out"
export REPO
# the scripted OpenAI-compatible upstream the agentTemplate pass talks to
# through llm-gw (hack/fakeopenai)
export FAKEOPENAI_ADDR=${FAKEOPENAI_ADDR:-127.0.0.1:$((PORT + 10280))}
# the ingress listener the channels pass's webhooks arrive on
export INGRESS_ADDR=${INGRESS_ADDR:-127.0.0.1:$((PORT + 1))}
# the host port the sandbox-terminal tile's SSH is published on (the
# sandboxTerminal pass logs in there with OpenSSH)
export SBXTERM_SSH_ADDR=${SBXTERM_SSH_ADDR:-127.0.0.1:$((PORT + 2))}
# …and, without --isolate, the loopback port its backend listens on behind
# that relay (seed.sh moves the copy off the manifest's 2222)
export SBXTERM_PORT=${SBXTERM_PORT:-$((PORT + 5))}
# the app tunnel's sidecar (D204): the real one when built, else the fake;
# relays off, so nothing leaves the box. The passes' phones (bin/tunnelpair)
# dial through the same binary's client mode.
if [[ -z "${HARNESS_IROH:-}" ]]; then
  HARNESS_IROH="$REPO/bin/fakeiroh"
  [[ -x "$REPO/bin/xbin-iroh" ]] && HARNESS_IROH="$REPO/bin/xbin-iroh"
fi
export HARNESS_IROH
# the LLM connector's deployment file the harness xbind runs with (start)
export LLM_HOST_FILE="$HARNESS_DIR/llm-host.jsonc"
# the coding agents' versions (D339): a harness xbind never asks the real
# registries — a check (an admin opening the section) gets "connection
# refused" from a closed port on this machine, which the harnessAdmin pass
# shows as a registry that couldn't be reached. An xbind built with
# -tags harnessfixture (the isoharness profile) also has the fixture
# harness "fake", whose release comes from $HARNESS_DIR/harness-fixture
# (the harnessReal pass writes it; internal/harness/fixture.go)
export XBIN_HARNESS_NPM_REGISTRY=${XBIN_HARNESS_NPM_REGISTRY:-http://127.0.0.1:9} XBIN_HARNESS_GITHUB_API=${XBIN_HARNESS_GITHUB_API:-http://127.0.0.1:9}
# an isolated harness xbind compiles no shared Go caches beside the passes
# (docs/maintenance.md → "Go builds of tiles"): HARNESS_GOCACHE has the tiles'
export XBIN_GO_CACHE=${XBIN_GO_CACHE:-own}
if [[ " ${HARNESS_GO_TAGS:-} " == *" harnessfixture "* || "${HARNESS_GO_TAGS:-}" == harnessfixture* ]]; then
  export XBIN_HARNESS_FIXTURE="$HARNESS_DIR/harness-fixture"
fi
mkdir -p "$OUT"
mode="${1:-}"
[[ $# -gt 0 ]] && shift
passes=("$@")   # --shots [pass…]
# HARNESS_SEED=demo: the demo film set (hack/demo) — its seed, its model
# script, and its passes unless some are named
export HARNESS_SEED=${HARNESS_SEED:-}
seed_sh="$H/seed.sh" fake_args=()
# the test seed's fakes: the scripted ACP agent registered as the "fake"
# provider (D74), fakesbx's scripted coding agent (D147 §7.3), and fakebin's
# scripted `claude` leading xbind's PATH (D178; beside it stand-ins for
# codex, gemini and opencode that only fail: no pass can start a real
# coding-agent CLI this machine happens to have) — never on the demo set,
# where a terminal's "+" launcher or a pick of Claude Code is filmed
# (HARNESS_AGENT_FAKE: another command for it — the isoharness profile's
# bare `fakeacp`, which only the coding agents' fixture release puts on a
# sandbox's PATH); and the same scripted agent as xbin Agent's program
# (XBIN_AGENT_PROGRAM, D342: a development xbind would compile the agent
# template's backend, whose tile mode a harness can't script — the
# xbinAgent pass; HARNESS_XBIN_AGENT: another command, or `own`: no
# stand-in, the development xbind's own build of the real program, which
# the traceAnalyseTile pass drives on hack/fakeopenai)
xbin_program="${HARNESS_XBIN_AGENT:-$REPO/bin/fakeacp}"
[[ "$xbin_program" == own ]] && xbin_program=""
# (HARNESS_AGENT_FAKE_ARGS: flags for it — the codexdevice profile's)
fake_env=(PATH="$H/fakebin:$PATH" XBIN_AGENT_FAKE="${HARNESS_AGENT_FAKE:-$REPO/bin/fakeacp}${HARNESS_AGENT_FAKE_ARGS:+ $HARNESS_AGENT_FAKE_ARGS}"
  FSB_HARNESS_FAKE="$REPO/bin/fakeacp --steer --auto-mode --require-login --persist"
  XBIN_AGENT_PROGRAM="$xbin_program")
if [[ "$HARNESS_SEED" == demo ]]; then
  seed_sh="$REPO/hack/demo/seed.sh" fake_env=()
  # the set's clock (hack/demo/clock.py: one zone, one now, one day, TZ for
  # xbind, the model and the seed) — kept with the set, so a --restart or a
  # --shots run later reads the day it was seeded on
  . "$REPO/hack/demo/lib.sh"
  if [[ -z "$mode" || "$mode" == --keep ]] || [[ ! -f "$HARNESS_DIR/demo-clock" ]]; then
    unset NOW_MS DEMO_DAY
    demo_clock
    mkdir -p "$HARNESS_DIR"
    printf 'DEMO_TZ=%s\nNOW_MS=%s\nDEMO_DAY=%s\n' "$DEMO_TZ" "$NOW_MS" "$DEMO_DAY" > "$HARNESS_DIR/demo-clock"
  else
    while IFS= read -r line; do
      [[ "$line" =~ ^(DEMO_TZ|NOW_MS|DEMO_DAY)=([A-Za-z0-9_/+:.-]+)$ ]] && export "${BASH_REMATCH[1]}=${BASH_REMATCH[2]}"
    done < "$HARNESS_DIR/demo-clock"
    export TZ="$DEMO_TZ"
  fi
  fake_args=(-script "$REPO/hack/demo/data/model-script.json" -day "$DEMO_DAY")
  [[ ${#passes[@]} -eq 0 ]] && passes=(demoStills)
elif [[ -n "$HARNESS_SEED" ]]; then
  echo "HARNESS_SEED=$HARNESS_SEED: unknown (demo, or unset for the test seed)" >&2; exit 1
fi
# a mode that starts xbind needs the rootfs before it builds or wipes anything
if [[ -n "$HARNESS_ISOLATE" && "$mode" != --stop && "$mode" != --shots && ! -x "$ROOTFS/bin/sh" ]]; then
  echo "HARNESS_ISOLATE=1: no rootfs at $ROOTFS (make rootfs, or ROOTFS=dir / XBIN_TEST_ROOTFS=dir)" >&2; exit 1
fi

# stop_pid FILE WANT: SIGTERM the process FILE names (start writes them) —
# only while its command line still has WANT in it (a pid is reused); prints
# the pid it signalled
stop_pid() {
  local f=$1 want=$2 pid
  [[ -f "$f" ]] || return 0
  pid=$(cat "$f"); rm -f "$f"
  [[ "$pid" =~ ^[0-9]+$ ]] || return 0
  if tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | grep -qF -- "$want"; then
    kill "$pid" 2>/dev/null && echo "$pid"
  fi
  return 0
}
# The instance's own processes by their pid files first; then, for an
# instance started before those (or by another checkout), the patterns —
# the [x] keeps pkill from matching this script's own command line. Also
# stop a harness instance from another HARNESS_DIR still holding the port.
stop() {
  local pids fake
  # the address the instance's fakeopenai was started on (start records it):
  # a --stop run without the same FAKEOPENAI_ADDR in its environment still
  # stops it
  fake=$(cat "$HARNESS_DIR/fakeopenai.addr" 2>/dev/null || echo "$FAKEOPENAI_ADDR")
  pids=$(stop_pid "$HARNESS_DIR/fakeopenai.pid" "-addr $fake"; stop_pid "$HARNESS_DIR/xbind.pid" "--workspace $WS ")
  rm -f "$HARNESS_DIR/fakeopenai.addr"
  pkill -f "bin/[f]akeopenai -addr $fake( |$)" 2>/dev/null || true
  pkill -f "bin/[x]bind --dev --workspace $WS " 2>/dev/null || true
  pkill -f "bin/[x]bind --dev .*--listen 127.0.0.1:$PORT " 2>/dev/null || true
  # xbind unmounts encrypted resources (gocryptfs) on its way out; give it
  # the time, then lazily drop whatever a killed one left behind — a stale
  # mount makes the fresh mode's rm -rf fail.
  for _ in $(seq 1 80); do
    local up=""
    for p in $pids; do [[ -d /proc/$p ]] && up=1; done
    [[ -z "$up" ]] && ! pgrep -f "bin/[x]bind --dev .*127.0.0.1:$PORT " >/dev/null && break
    sleep 0.25
  done
  { grep -F " $WS/" /proc/self/mounts 2>/dev/null || true; } | cut -d' ' -f2 | while read -r m; do
    fusermount3 -uz "$m" 2>/dev/null || fusermount -uz "$m" 2>/dev/null || true
  done
  gocache_out
}
# HARNESS_GOCACHE=dir (all.js sets it): the tiles' Go builds share one build
# cache across harness workspaces, so only the first instance on a machine
# compiles the agent template and the other Go tiles — the rest find even
# the linked binary in it (31 s → 5 s a boot). xbind runs with GOFLAGS=
# "-trimpath -buildvcs=false" (start): a package's cache key holds its
# directory otherwise, and every workspace is at a path of its own; and a
# tile made from a template is a repository with a commit of its own, whose
# stamp would make every link a new one (an isolated build never stamps:
# runner/build.go). Without --isolate the workspace's one cache is a
# link to it (Go's cache takes any number of builds at once). Under it each
# tile has its own cache, bound into its build sandbox, which takes no
# symlink: the seed hard-links the shared copies in as it makes each Go tile
# (seed.sh prime: creating a tile moves aside what its name held) and what
# the builds added is linked back when xbind stops (gocache_out). Cache
# entries are content-addressed and never edited in place.
gocache_in() {
  [[ -n "${HARNESS_GOCACHE:-}" ]] || return 0
  mkdir -p "$HARNESS_GOCACHE/ws" "$HARNESS_GOCACHE/tile"
  [[ -z "$HARNESS_ISOLATE" ]] && { mkdir -p "$WS/.xbin/cache"; ln -sfn "$HARNESS_GOCACHE/ws" "$WS/.xbin/cache/go-build"; }
  return 0
}
gocache_out() {
  [[ -n "${HARNESS_GOCACHE:-}" && -n "$HARNESS_ISOLATE" && -d "$WS/.xbin/cache/tile" ]] || return 0
  local d k
  for d in "$WS"/.xbin/cache/tile/*/; do
    [[ -d "$d" ]] || continue
    k=$(basename "$d")
    mkdir -p "$HARNESS_GOCACHE/tile/$k"
    for c in go-build mod; do [[ -d "$d$c" ]] && cp -aln "$d$c" "$HARNESS_GOCACHE/tile/$k/" 2>/dev/null; done
  done
  return 0
}
# HARNESS_NO_OVERLAY=1: no --dev-overlay — the workspace's own scaffold copies
# are served (the oldScaffold pass swaps them for the last release's)
overlay_flags=(--dev-overlay "$REPO/workspace-template")
[[ -n "${HARNESS_NO_OVERLAY:-}" ]] && overlay_flags=()
# A workspace holds its own copies of the scaffold (xbind init); --dev-overlay
# serves the repo's workspace-template/ over them, so the shell and tiles
# under test are always the source tree (web/ is served from source by --dev).
start() {
  # XBIN_AGENT_FAKE registers the scripted "fake" agent provider (D74),
  # XBIN_BIN points the daemon at the bx it binds in as the agent host, and
  # XBIN_SDK_PATH lets Go backends (llm-gw, the agent template) build
  # against this checkout's sdk/. FSB_HARNESS_FAKE is the coding agent
  # "fake" apps/fakesbx (hack/fakesandbox as a tile) advertises on its image
  # (D147 §7.3): the scripted ACP agent with steering, an auto mode,
  # sign-in and persisted sessions — the agentHarness pass. A host path
  # works here: without --isolate fakesbx runs on the host, every sandbox
  # command is a host process, and a variable without the XBIN_ prefix
  # reaches its backend. Under HARNESS_ISOLATE neither holds (the agent
  # passes don't run there). fakebin/ leads xbind's PATH, which the
  # (host) shells inherit: its scripted `claude` is what the Agent tab's
  # guided sign-in runs (D178; the agentTab pass). The demo set gets none
  # of the three (fake_env, above).
  # HARNESS_MODEL_DUMP=1: every request the scripted model gets is kept in
  # $HARNESS_DIR/model-requests (<n>-chat.json…): what an agent sent its
  # model, which a pass reads (the isodump profile; wsScreens[agent])
  [[ -n "${HARNESS_MODEL_DUMP:-}" ]] && fake_args+=(-dump "$HARNESS_DIR/model-requests")
  # (each pid in a file: stop() signals exactly these)
  (cd "$REPO" && { nohup bin/fakeopenai -addr "$FAKEOPENAI_ADDR" "${fake_args[@]}" > "$HARNESS_DIR/fakeopenai.log" 2>&1 < /dev/null &
    echo $! > "$HARNESS_DIR/fakeopenai.pid"; echo "$FAKEOPENAI_ADDR" > "$HARNESS_DIR/fakeopenai.addr"; })
  # the LLM connector's deployment file (XBIN_LLM_CONFIG, D226): empty —
  # it sets and locks nothing — until the llm pass writes a host's settings
  # into it (xbind reads it again when it changes) and empties it again
  [[ -f "$LLM_HOST_FILE" ]] || printf '{}\n' > "$LLM_HOST_FILE"
  # XBIN_PUSH_RELAY: the relay an admin's Turn on uses is the fake on
  # $PORT+8 that the pushDiag, devices and appPush passes start
  # (fakerelay.js; nothing listens there otherwise), so no harness xbind
  # ever registers with the project's relay
  local goflags=()
  [[ -n "${HARNESS_GOCACHE:-}" ]] && goflags=(GOFLAGS="${GOFLAGS:+$GOFLAGS }-trimpath -buildvcs=false")
  (cd "$REPO" && { env ${fake_env[@]+"${fake_env[@]}"} ${goflags[@]+"${goflags[@]}"} XBIN_BIN="$REPO/bin" XBIN_SDK_PATH="$REPO/sdk" \
      XBIN_IROH="$HARNESS_IROH" XBIN_IROH_RELAY=disabled XBIN_LLM_CONFIG="$LLM_HOST_FILE" XBIN_HARNESS_GIT_CAINFO="$HARNESS_DIR/gitca.pem" \
      XBIN_PUSH_RELAY="http://127.0.0.1:$((PORT + 8))" \
      nohup "$XBIND" --dev "${overlay_flags[@]}" --workspace "$WS" --listen "127.0.0.1:$PORT" \
      --ingress-listen "$INGRESS_ADDR" --external-url "$URL" "${asset_flags[@]}" "${iso_flags[@]}" > "$HARNESS_DIR/xbind.log" 2>&1 < /dev/null &
    echo $! > "$HARNESS_DIR/xbind.pid"; })
  for _ in $(seq 1 1200); do curl -sf -o /dev/null "$URL/login" && return 0; sleep 0.05; done
  echo "xbind did not come up; see $HARNESS_DIR/xbind.log" >&2; exit 1
}
build() {
  # HARNESS_NO_BUILD=1: the caller built every binary below (all.js does,
  # once for all its instances)
  [[ -n "${HARNESS_NO_BUILD:-}" ]] && return 0
  (cd "$REPO" && go build ${HARNESS_GO_TAGS:+-tags "$HARNESS_GO_TAGS"} -o bin/xbind ./cmd/xbind && CGO_ENABLED=0 go build -o bin/bx ./cmd/bx && go build -o bin/fakeacp ./hack/fakeacp && go build -o bin/fakeopenai ./hack/fakeopenai \
    && CGO_ENABLED=0 go build -o bin/fakeiroh ./hack/fakeiroh && go build -o bin/tunnelpair ./hack/tunnelpair)
  # VMs need the in-guest agent beside xbind (the demo set's coding
  # sandboxes are VMs; without it they stay empty)
  if [[ -n "$HARNESS_ISOLATE" ]]; then (cd "$REPO" && CGO_ENABLED=0 go build -o bin/xbin-vmagent ./cmd/xbin-vmagent); fi
  # the fixture harness's program runs in the sandboxes' own root: a static build of the scripted agent
  if [[ -n "${XBIN_HARNESS_FIXTURE:-}" ]]; then (cd "$REPO" && CGO_ENABLED=0 go build -o bin/harness/harnessfixture/fakeacp ./hack/fakeacp); fi
}
# The seeded agent tiles keep their data in encrypted resources: without a
# gocryptfs binary xbind HOLDS them (every call a 502). Look for one the way
# xbind does (internal/resenc Resolve: $XBIN_GOCRYPTFS, next to bin/xbind,
# $PATH); none ⇒ HARNESS_NO_GOCRYPTFS says why and the passes that need those
# tiles print SKIP instead of timing out. A fresh worktree has no bin/gocryptfs
# (make gocryptfs builds it; copying one from another checkout's bin/ works).
if [[ -n "${XBIN_GOCRYPTFS:-}" ]]; then gcf=$XBIN_GOCRYPTFS; [[ -x "$gcf" && ! -d "$gcf" ]] || gcf=""
elif [[ -x "$REPO/bin/gocryptfs" ]]; then gcf=$REPO/bin/gocryptfs
else gcf=$(command -v gocryptfs || true); fi
if [[ -z "$gcf" ]]; then
  export HARNESS_NO_GOCRYPTFS="no gocryptfs (XBIN_GOCRYPTFS, $REPO/bin/gocryptfs, PATH): make gocryptfs, or point XBIN_GOCRYPTFS at one"
  echo "warning: $HARNESS_NO_GOCRYPTFS — the agent-template passes will SKIP" >&2
fi

case "$mode" in
  --stop) stop; exit 0 ;;
  --shots) if [[ "$HARNESS_SEED" == demo ]]; then demo_password "$WS"; fi ;;
  --restart) stop; build; start; if [[ "$HARNESS_SEED" == demo ]]; then demo_password "$WS"; fi ;;
  *)
    stop; build
    rm -rf "$WS"; "$XBIND" init "$WS" >/dev/null
    gocache_in
    # the demo set's people's password: random, mode 600 at $WS.password
    # (hack/demo/lib.sh); the passes read it from DEMO_PASSWORD
    if [[ "$HARNESS_SEED" == demo ]]; then unset DEMO_PASSWORD; demo_password "$WS" new; fi
    # auth ON (no --no-auth): --dev seeds admin/admin, so other users can log in.
    start
    export TOKEN; TOKEN=$(cat "$WS/.xbin/token")
    bash "$seed_sh" > "$OUT/seed.log" 2>&1 || { echo "seed failed:"; tail -20 "$OUT/seed.log"; exit 1; }
    echo "seeded (log: $OUT/seed.log)"
    [[ "$mode" == --boot ]] && exit 0 ;;
esac

# a failed default run stops xbind too (only --keep/--restart/--shots leave it up)
(cd "$H" && node shots.js "${passes[@]}") > "$OUT/shots.log" 2>&1 || {
  echo "shots failed:"; tail -30 "$OUT/shots.log"; if [[ -z "$mode" ]]; then stop; fi; exit 1; }
tail -40 "$OUT/shots.log"
# what this environment could not exercise, with the reason (checker skip())
grep -F '[shots] SKIP' "$OUT/shots.log" || true
[[ "$mode" == "" ]] && stop
echo "screenshots: $OUT"
ls "$OUT"
