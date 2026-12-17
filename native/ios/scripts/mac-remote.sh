#!/usr/bin/env bash
# native/ios/scripts/mac-remote.sh — the Mac over ssh: the Apple toolchain
# in minutes, not a CI round trip (native/AGENTS.md → "Mac mini"). Mirrors
# this working tree to the Mac (tracked and untracked files, .gitignore
# respected, deletions included), runs the same scripts CI runs there, and
# pulls the results back.
#
#   XBIN_MAC=user@host mac-remote.sh <command> [args]
#
#   sync                       mirror the tree to <XBIN_MAC_DIR>/tree
#   setup [--check] [args…]    sync, then mac-setup.sh there (interactive:
#                              sudo, the runner token)
#   toolchain                  ci-toolchain.sh (Xcode, SDKs, simulators)
#   packages [Pkg…]            swift test (ci-swift-test.sh)
#   build [--device]           xcodegen + build the app for a simulator
#                              (--device: for generic/platform=iOS, as the
#                              duo job does — compile only)
#   snapshots                  the renderer snapshots, package + hosted
#   uitests                    build the UI tests (compile only)
#   run [--url L] [--wait S]   build, boot a simulator, install, launch (open
#                              the xbin:// link L), screenshot after S s (8),
#                              the app's log
#   e2e [--port P] [--keep] [--only T]…
#                              the UI tests against an xbind on THIS box:
#                              e2e-xbind.sh starts one on 127.0.0.1:P (9871;
#                              or give XBIN_E2E_URL + XBIN_E2E_USER +
#                              XBIN_E2E_PASSWORD), an ssh reverse tunnel makes
#                              it 127.0.0.1:P on the Mac too, and XbinUITests
#                              runs on the simulator xbin-e2e, erased first;
#                              the account's name and password travel on
#                              ssh's stdin, never on a command line. --keep
#                              leaves the xbind running.
#   tunnel [--port P]          only the reverse tunnel, in the foreground
#   shell                      a login shell in the tree on the Mac
#   pull [command]             fetch the results again
#   cleanup [--dry-run]        mac-cleanup.sh there
#
#   XBIN_MAC           ssh destination (required), e.g. dev@mini.local — the
#                      dev loop's own user, never the runner's (XBIN_CI_USER,
#                      default ci): CI jobs from any pushed branch run as
#                      that one, and e2e and tunnel refuse it (native/
#                      AGENTS.md → The users)
#   XBIN_MAC_DIR       the base on the Mac, relative to its home unless
#                      absolute (default xbin-remote): tree/ (the mirror),
#                      derived/ (DerivedData, kept between runs), out/<command>/
#   XBIN_MAC_PULL      where results land here (default ${TMPDIR:-/tmp}/xbin-mac):
#                      <command>/ — logs, .xcresult bundles, PNGs
#   XBIN_MAC_SSH_OPTS  extra ssh options, e.g. "-p 2222 -i ~/.ssh/mini"
#   XBIN_SIM, XBIN_SIGNING, XBIN_XCODE, XBIN_SWIFT_CONDITIONS, XBIN_SIM_GUI=1,
#   XBIN_E2E_ERASE, XBIN_E2E_WARMUP, XBIN_SIM_ENSURE, XBIN_E2E_TUNNEL_FORWARD, XBIN_E2E_ITERATIONS, XBIN_E2E_APPLOG,
#   XBIN_SNAPSHOT_ONLY (snapshots: only the fixtures whose names contain one
#                      of these comma-separated words)
#                      passed through (pick-sim.sh, ci-*.sh; GUI: show the
#                      simulator on the Mac's screen: Simulator.app, or
#                      DeviceHub.app from Xcode 27 on; ENSURE: a
#                      simulator of that name, made if missing — e2e's
#                      default is xbin-e2e, give another to keep off it).
#                      The Xcode: XBIN_XCODE, else the newest release Xcode
#                      in /Applications (ci-lib.sh; xcode-select's choice
#                      doesn't matter)
#   XBIN_E2E_TIMEOUT   e2e: seconds a run may take in all (default 3600; 0:
#                      no limit). A run ends when the Mac says its command
#                      returned — never when ssh's forwarded connections
#                      close, which something on the Mac can hold open for
#                      hours (remote_until_done)
#   XBIN_E2E_PUSH (1: e2e-xbind.sh runs a spooling push relay; its pushes
#     reach the simulator through sim-push.sh — XbinWorkspaceAgentNotifyTests'
#     sealed push, D241),
#   XBIN_E2E_TUNNEL (1: e2e-xbind.sh runs the app tunnel and its relay,
#                      whose port the ssh carries too; XbinTunnelTests run)
#   XBIN_E2E_WSAGENT (1: e2e-xbind.sh sets the workspace agent up — it needs
#                      --isolate in XBIN_E2E_XBIND_ARGS — and
#                      XbinWorkspaceAgentTests run, D233)
#   XBIN_E2E_FAKE_ARGS (the scripted fake agent's flags, e2e-xbind.sh: with
#                      "--require-login --codex-auth --device-ms=20000
#                      --account=codex" and XBIN_E2E_WSAGENT=0
#                      XbinCodexSigninTests run, the rest of the bundle
#                      doesn't hold — give it --only XbinUITests/XbinCodexSigninTests)
#   XBIN_DUO           1: on an iPhone Duo (D200): run and e2e on the
#                      simulator xbin-e2e-duo (made on the newest iOS runtime
#                      from 27.1 on: the Duo is its device type), built with
#                      the Xcode every script uses once that has the iOS 27.1
#                      SDK — whose builds have the Duo code by themselves —
#                      and until then with one that has (ci-pick-xcode.sh
#                      --sdk-min 27.1 --beta: a beta, for this run only —
#                      DEVELOPER_DIR, never xcode-select — with DerivedData
#                      of its own, derived-duo/); XBIN_XCODE and
#                      XBIN_SIM_ENSURE still win
#
# The same file runs on the Mac as `mac-remote.sh --on-mac <command>` (what
# the commands above invoke over ssh; usable at the Mac too). Bash 3.2.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../.." && pwd)

say() { echo "mac-remote: $*" >&2; }
usage() { sed -n '2,/^set -euo/p' "$0" | sed '$d; s/^# \{0,1\}//'; }

# ======================================================================
# On the Mac
# ======================================================================
on_mac() {
  local cmd=${1:-}
  [ $# -gt 0 ] && shift
  # Non-interactive ssh sessions skip the login profile: Homebrew's PATH.
  local prefix=${XBIN_MAC_PATH_PREFIX-/opt/homebrew/bin:/usr/local/bin}
  if [ -n "$prefix" ]; then PATH="$prefix:$PATH"; fi
  export PATH
  local base derived=derived
  base=${XBIN_MAC_BASE:-$(dirname "$repo")}
  # XBIN_DUO=1: an iPhone Duo (see the header). Set before ci-lib.sh, which
  # turns XBIN_XCODE into DEVELOPER_DIR; another Xcode's build products never
  # mix with the default one's.
  if [ "${XBIN_DUO:-0}" = 1 ]; then
    local default_xcode
    default_xcode=$(env -u DEVELOPER_DIR -u XBIN_XCODE "$here/ci-pick-xcode.sh" 2>/dev/null) || default_xcode=""
    if [ -z "${XBIN_XCODE:-}" ]; then
      XBIN_XCODE=$(env -u DEVELOPER_DIR -u XBIN_XCODE "$here/ci-pick-xcode.sh" --sdk-min 27.1 --beta) || return 1
    fi
    XBIN_XCODE=${XBIN_XCODE%/}
    XBIN_SIM_ENSURE=${XBIN_SIM_ENSURE:-xbin-e2e-duo}
    XBIN_SIM_TYPE=${XBIN_SIM_TYPE:-iPhone Duo}
    export XBIN_XCODE XBIN_SIM_ENSURE XBIN_SIM_TYPE
    if [ "$XBIN_XCODE" != "$default_xcode" ]; then derived="derived-duo"; fi
    say "iPhone Duo: $XBIN_XCODE$([ "$derived" = derived ] && echo ' (the default Xcode)'), simulator $XBIN_SIM_ENSURE"
  fi
  export XBIN_CI_OUT="$base/out/$cmd" XBIN_CI_DERIVED="$base/$derived"
  export XBIN_CI_TOOLS="$base/tools"
  rm -rf "$XBIN_CI_OUT"
  mkdir -p "$XBIN_CI_OUT" "$XBIN_CI_DERIVED"
  touch "$XBIN_CI_DERIVED" # mac-cleanup.sh drops it after a week unused
  # shellcheck source=SCRIPTDIR/ci-lib.sh
  . "$here/ci-lib.sh"
  local S=$here dest udid status=0
  xcodegen_on_path() {
    local p
    p=$(mktemp "${TMPDIR:-/tmp}/xcodegen-path.XXXXXX")
    GITHUB_PATH=$p "$S/ci-xcodegen.sh" >/dev/null
    if [ -s "$p" ]; then PATH="$(cat "$p"):$PATH"; fi
    rm -f "$p"
  }
  case $cmd in
  toolchain) "$S/ci-toolchain.sh" ;;
  packages) "$S/ci-swift-test.sh" "$@" ;;
  build)
    xcodegen_on_path
    # --device: for a device, no simulator — what ios.yml's duo job builds
    # (a beta Xcode's simulators may not run here).
    if [ "${1:-}" = --device ]; then dest="generic/platform=iOS"; else dest=$("$S/pick-sim.sh"); fi
    "$S/ci-build-app.sh" "$dest"
    ;;
  uitests)
    xcodegen_on_path
    dest=$("$S/pick-sim.sh")
    XBIN_E2E_URL="" "$S/ci-uitests.sh" "$dest"
    ;;
  snapshots)
    xcodegen_on_path
    dest=$("$S/pick-sim.sh")
    # XBIN_SNAPSHOT_ONLY: the fixtures whose names contain one of these (comma-separated) — a targeted run
    export TEST_RUNNER_SNAPSHOT_ONLY="${XBIN_SNAPSHOT_ONLY:-}"
    TEST_RUNNER_SNAPSHOT_DIR="$XBIN_CI_OUT/snapshots" "$S/ci-snapshots.sh" "$dest" || status=$?
    TEST_RUNNER_SNAPSHOT_DIR="$XBIN_CI_OUT/snapshots/hosted" "$S/ci-hosted-snapshots.sh" "$dest" || status=$?
    return "$status"
    ;;
  run)
    local url="" wait=8 app
    while [ $# -gt 0 ]; do
      case $1 in
      --url) url=$2; shift 2 ;;
      --wait) wait=$2; shift 2 ;;
      *) say "run: unknown argument $1"; return 2 ;;
      esac
    done
    xcodegen_on_path
    dest=$("$S/pick-sim.sh")
    udid=$(ci_udid "$dest")
    # Signed to run locally: the app's Keychain needs its entitlements.
    XBIN_SIGNING=${XBIN_SIGNING:-adhoc} "$S/ci-build-app.sh" "$dest"
    app="$XBIN_CI_DERIVED/app/Build/Products/Debug-iphonesimulator/Xbin.app"
    [ -d "$app" ] || { ci_error "no $app after the build"; return 1; }
    xcrun simctl boot "$udid" >/dev/null 2>&1 || true # already booted is fine
    ci_timeout 300 xcrun simctl bootstatus "$udid" -b || ci_warn "simulator $udid did not finish booting"
    if [ "${XBIN_SIM_GUI:-0}" = 1 ]; then
      # Xcode ≤ 26: Simulator.app; Xcode 27 replaced it with DeviceHub.app.
      dev=$(xcode-select -p)
      for gui in "$dev/Applications/Simulator.app" "${dev%/Developer}/Applications/DeviceHub.app"; do
        if [ -d "$gui" ]; then
          open -a "$gui" --args -CurrentDeviceUDID "$udid" || true
          break
        fi
      done
    fi
    xcrun simctl install "$udid" "$app"
    xcrun simctl launch --terminate-running-process --stdout="$XBIN_CI_OUT/app.stdout.log" \
      --stderr="$XBIN_CI_OUT/app.stderr.log" "$udid" dev.xbin.app
    if [ -n "$url" ]; then
      sleep 2
      xcrun simctl openurl "$udid" "$url"
    fi
    sleep "$wait"
    xcrun simctl io "$udid" screenshot --type=png "$XBIN_CI_OUT/screen.png"
    xcrun simctl spawn "$udid" log show --style compact --last 5m --predicate 'process == "Xbin"' \
      >"$XBIN_CI_OUT/app.log" 2>&1 || true
    echo "screenshot: $XBIN_CI_OUT/screen.png"
    ;;
  e2e)
    local url="" user="" password="" only="" i
    while [ $# -gt 0 ]; do
      case $1 in
      --url) url=$2; shift 2 ;;
      --only) only="$only $2"; shift 2 ;;
      *) say "e2e: unknown argument $1"; return 2 ;;
      esac
    done
    [ -n "$url" ] || { say "e2e: --url is required"; return 2; }
    # Never as the runner's user: its jobs (code from any pushed branch)
    # could reach the tunnel's port and this run's password.
    if [ "$(id -un)" = "${XBIN_CI_USER:-ci}" ] || [ -f "${XBIN_RUNNER_DIR:-$HOME/actions-runner}/.runner" ]; then
      say "e2e: not as $(id -un), the Actions runner's user — run the dev loop as its own user (native/AGENTS.md → The users)"
      return 2
    fi
    # The account arrives on stdin, a line each (never on a command line).
    IFS= read -r user || true
    IFS= read -r password || true
    [ -n "$user" ] && [ -n "$password" ] || { say "e2e: no account (user, password) on stdin"; return 2; }
    # The tunnel is up once the xbind answers through it.
    i=0
    until curl -fsS -o /dev/null --max-time 5 "$url/healthz"; do
      i=$((i + 1))
      [ "$i" -lt 20 ] || { ci_error "$url does not answer from the Mac (is the tunnel up?)"; return 1; }
      sleep 1
    done
    xcodegen_on_path
    dest=$(XBIN_SIM_ENSURE=${XBIN_SIM_ENSURE:-xbin-e2e} "$S/pick-sim.sh")
    XBIN_E2E_URL=$url XBIN_E2E_USER=$user XBIN_E2E_PASSWORD=$password XBIN_E2E_ERASE=${XBIN_E2E_ERASE:-1} \
      XBIN_E2E_ONLY=${only# } "$S/ci-uitests.sh" "$dest"
    ;;
  cleanup) "$S/mac-cleanup.sh" "$@" ;;
  *) say "--on-mac: unknown command ${cmd:-(none)}"; return 2 ;;
  esac
}

if [ "${1:-}" = --on-mac ]; then
  shift
  rc=0
  on_mac "$@" || rc=$?
  # (the run's end, said: remote_until_done on the other side waits for this
  # line, not for ssh — which a forwarded connection can hold up)
  if [ -n "${XBIN_MAC_SENTINEL:-}" ]; then echo "$XBIN_MAC_SENTINEL $rc"; fi
  exit "$rc"
fi

# ======================================================================
# Here (the Linux box)
# ======================================================================
cmd=${1:-}
[ $# -gt 0 ] && shift
case $cmd in
"" | -h | --help | help) usage; exit 0 ;;
esac
[ -n "${XBIN_MAC:-}" ] || { say "set XBIN_MAC=user@host (the Mac's ssh destination)"; exit 2; }
# The runner's user runs code from any pushed branch: the dev loop has its
# own (native/AGENTS.md → The users). A tunnel or the e2e password must never
# reach it; the rest only shares its simulators, which every job shuts down.
mac_user=""
case $XBIN_MAC in *@*) mac_user=${XBIN_MAC%%@*} ;; esac
if [ -n "$mac_user" ] && [ "$mac_user" = "${XBIN_CI_USER:-ci}" ]; then
  case $cmd in
  e2e | tunnel)
    say "$cmd: not as $mac_user, the Actions runner's user — its jobs could reach the tunnel and the password; XBIN_MAC=${XBIN_DEV_USER:-dev}@… (native/AGENTS.md → The users)"
    exit 2
    ;;
  build | snapshots | uitests | run) say "warning: $mac_user is the Actions runner's user — every job shuts its simulators down; the dev loop has its own user (XBIN_MAC=${XBIN_DEV_USER:-dev}@…)" ;;
  esac
fi
rbase=${XBIN_MAC_DIR:-xbin-remote}
rtree=$rbase/tree
pull_dir=${XBIN_MAC_PULL:-${TMPDIR:-/tmp}/xbin-mac}
# shellcheck disable=SC2206 # options, split on purpose
ssh_opts=(${XBIN_MAC_SSH_OPTS:-})
# The Mac's own rsync is openrsync; mac-setup.sh installs Homebrew's.
rsync_path='PATH=/opt/homebrew/bin:/usr/local/bin:$PATH rsync'

q() { # the arguments, quoted for the remote shell
  local out="" a
  for a in "$@"; do out="$out $(printf '%q' "$a")"; done
  printf '%s' "${out# }"
}

# remote [ssh options…] -- <on-mac args…> — run this script's --on-mac half
# in the mirror, passing XBIN_SIM/XBIN_SIGNING/XBIN_XCODE/… through.
remote() {
  local opts=() envs=""
  while [ $# -gt 0 ] && [ "$1" != -- ]; do opts+=("$1"); shift; done
  [ $# -gt 0 ] && shift
  local v
  for v in XBIN_MAC_SENTINEL XBIN_SIM XBIN_SIGNING XBIN_XCODE XBIN_SWIFT_CONDITIONS XBIN_SIM_GUI XBIN_E2E_ERASE XBIN_E2E_WARMUP XBIN_SIM_ENSURE XBIN_SIM_TYPE \
    XBIN_E2E_TUNNEL_FORWARD XBIN_E2E_TUNNEL XBIN_E2E_WSAGENT XBIN_E2E_PUSH_RELAY XBIN_DUO XBIN_E2E_RECORD XBIN_E2E_RECORD_OPEN XBIN_E2E_RECORD_THEMES XBIN_E2E_RECORD_DISPLAY \
    XBIN_SNAPSHOT_ONLY XBIN_E2E_ITERATIONS XBIN_E2E_APPLOG; do
    if [ -n "${!v:-}" ]; then envs="$envs $v=$(printf '%q' "${!v}")"; fi
  done
  REMOTE_SSH=(ssh ${ssh_opts[@]+"${ssh_opts[@]}"} ${opts[@]+"${opts[@]}"} "$XBIN_MAC"
    "cd $(printf '%q' "$rtree") && env${envs} /bin/bash native/ios/scripts/mac-remote.sh --on-mac $(q "$@")")
  [ "${REMOTE_BUILD_ONLY:-0}" = 1 ] || "${REMOTE_SSH[@]}"
}

# remote_until_done [ssh options] -- <command> [args]: `remote`, for a run
# that carries port forwards (e2e). ssh does not return while a forwarded
# connection is open, and something on the Mac can keep one open long after
# the tests ended — a simulator's networking process with the app's sockets
# (keep-alive requests, the events socket), another booted simulator's app.
# A run once sat for hours that way with nothing left running on the Mac.
# So the end is said, not inferred: the Mac's side prints a line once its
# command returned (its status in it), and when that line arrives ssh gets a
# few seconds to end by itself and is then ended here — this run's own ssh,
# by its pid; the forwards go with it. Without the line (ssh died, the Mac
# went away) the status is ssh's. XBIN_E2E_TIMEOUT (seconds, default 3600;
# 0: none) ends a run that says nothing at all for that long in total.
REMOTE_PID=""
remote_until_done() {
  local fifo line rc="" i=0 deadline=${XBIN_E2E_TIMEOUT:-3600} started=$SECONDS
  XBIN_MAC_SENTINEL="mac-remote-done-$$-$RANDOM"
  export XBIN_MAC_SENTINEL
  REMOTE_BUILD_ONLY=1 remote "$@"
  fifo=$(mktemp -u "${TMPDIR:-/tmp}/mac-remote-out.XXXXXX")
  mkfifo "$fifo"
  "${REMOTE_SSH[@]}" <&0 >"$fifo" 2>&1 &
  REMOTE_PID=$!
  exec 9<"$fifo"
  rm -f "$fifo"
  while :; do
    if IFS= read -r -t 20 line <&9; then
      case $line in
      "$XBIN_MAC_SENTINEL "*) rc=${line#"$XBIN_MAC_SENTINEL "}; break ;;
      *) printf '%s\n' "$line" ;;
      esac
    else
      # nothing for 20 s, or the end of ssh's output: which, ssh says
      kill -0 "$REMOTE_PID" 2>/dev/null || break
      sleep 1 # (ssh closing its output a moment before it exits: no spinning)
      if [ "$deadline" -gt 0 ] && [ $((SECONDS - started)) -ge "$deadline" ]; then
        say "the Mac's run said nothing final within ${deadline}s (XBIN_E2E_TIMEOUT): ending it"
        rc=124
        break
      fi
    fi
  done
  exec 9<&-
  if [ -n "$rc" ]; then
    # the command returned (or ran out of time): ssh may stay up on a forward
    while kill -0 "$REMOTE_PID" 2>/dev/null && [ "$i" -lt 10 ]; do sleep 1; i=$((i + 1)); done
    if kill -0 "$REMOTE_PID" 2>/dev/null; then
      [ "$rc" = 124 ] || say "the Mac's run ended (status $rc) and ssh stayed up on a forwarded connection: ending this run's ssh ($REMOTE_PID)"
      kill "$REMOTE_PID" 2>/dev/null || true
    fi
    wait "$REMOTE_PID" 2>/dev/null || true
  else
    wait "$REMOTE_PID" 2>/dev/null
    rc=$?
  fi
  REMOTE_PID=""
  return "$rc"
}

sync_tree() {
  local list
  list=$(mktemp "${TMPDIR:-/tmp}/mac-remote-files.XXXXXX")
  # Every tracked and untracked-but-not-ignored path, as anchored rsync
  # include rules, each parent directory included first; then exclude the
  # rest. --delete-excluded makes the mirror exact, except what the Mac
  # builds in it (P: protected).
  (cd "$repo" && git ls-files -co --exclude-standard) | awk '
    { gsub(/[][*?\\]/, "\\\\&") }
    {
      n = split($0, p, "/"); d = ""
      for (i = 1; i < n; i++) { d = d p[i] "/"; if (!(d in seen)) { seen[d] = 1; print "+ /" d } }
      print "+ /" $0
    }' >"$list"
  echo "- *" >>"$list"
  ssh -n ${ssh_opts[@]+"${ssh_opts[@]}"} "$XBIN_MAC" "mkdir -p $(printf '%q' "$rtree")"
  # shellcheck disable=SC2086 # XBIN_MAC_RSYNC_OPTS: extra options, split on purpose
  if ! rsync -a --delete --delete-excluded -e "ssh ${XBIN_MAC_SSH_OPTS:-}" --rsync-path="$rsync_path" \
    --filter='P .build/' --filter='P .swiftpm/' --filter='P *.xcodeproj/' \
    --filter=". $list" ${XBIN_MAC_RSYNC_OPTS:-} "$repo/" "$XBIN_MAC:$rtree/"; then
    rm -f "$list"
    say "rsync to $XBIN_MAC failed — on a fresh Mac run \`mac-remote.sh setup\` first (it installs Homebrew's rsync)"
    return 1
  fi
  rm -f "$list"
  say "synced $(cd "$repo" && git ls-files -co --exclude-standard | wc -l | tr -d ' ') files to $XBIN_MAC:$rtree"
}

pull() { # pull <command>
  mkdir -p "$pull_dir/$1"
  rsync -a --delete -e "ssh ${XBIN_MAC_SSH_OPTS:-}" --rsync-path="$rsync_path" \
    "$XBIN_MAC:$rbase/out/$1/" "$pull_dir/$1/" || { say "nothing to pull for $1"; return 0; }
  say "results: $pull_dir/$1"
  # The first 40, read to the end: `head` would close the pipe on a longer
  # listing and, under pipefail, end the run with SIGPIPE (141) in place of
  # the Mac's status (a snapshots run pulls 500+ PNGs).
  (cd "$pull_dir/$1" && find . -maxdepth 3 \( -name '*.png' -o -name '*.log' -o -name '*.xcresult' \) | sed 's|^\./|  |' | sort | sed -n '1,40p') >&2
}

status=0
case $cmd in
sync) sync_tree ;;
setup)
  # Only the scripts, by tar: a fresh Mac has no Homebrew rsync yet (its own
  # is openrsync), and mac-setup.sh is what installs it.
  tar -C "$repo" -cf - native/ios/scripts |
    ssh ${ssh_opts[@]+"${ssh_opts[@]}"} "$XBIN_MAC" "mkdir -p $(printf '%q' "$rtree") && tar -C $(printf '%q' "$rtree") -xf -"
  ssh -t ${ssh_opts[@]+"${ssh_opts[@]}"} "$XBIN_MAC" \
    "cd $(printf '%q' "$rtree") && /bin/bash native/ios/scripts/mac-setup.sh $(q "$@")"
  ;;
toolchain | packages | build | snapshots | uitests | run | cleanup)
  sync_tree
  remote -n -- "$cmd" "$@" || status=$?
  pull "$cmd"
  exit "$status"
  ;;
e2e)
  port=${XBIN_E2E_PORT:-9871} keep=0 only=()
  while [ $# -gt 0 ]; do
    case $1 in
    --port) port=$2; shift 2 ;;
    --keep) keep=1; shift ;;
    --only) only+=(--only "$2"); shift 2 ;;
    *) say "e2e: unknown argument $1"; exit 2 ;;
    esac
  done
  url=${XBIN_E2E_URL:-} user=${XBIN_E2E_USER:-} password=${XBIN_E2E_PASSWORD:-} started=0
  if [ -z "$url" ]; then
    e2e_dir=${XBIN_E2E_DIR:-${TMPDIR:-/tmp}/xbin-e2e}
    case " ${XBIN_E2E_XBIND_ARGS:-} " in
    *" --isolate "*) ;;
    *) say "e2e: the xbind runs unsandboxed (no --isolate in XBIN_E2E_XBIND_ARGS): its terminals are shells as you on this box, open to whoever signs in as the e2e account — only this run's ssh session to $XBIN_MAC gets its password" ;;
    esac
    XBIN_E2E_DIR=$e2e_dir "$here/e2e-xbind.sh" start --port "$port"
    started=1
    url=$(sed -n 's/^XBIN_E2E_URL=//p' "$e2e_dir/env")
    user=$(sed -n 's/^XBIN_E2E_USER=//p' "$e2e_dir/env")
    password=$(sed -n 's/^XBIN_E2E_PASSWORD=//p' "$e2e_dir/env")
    if [ "$keep" = 0 ]; then trap 'XBIN_E2E_DIR=$e2e_dir "$here/e2e-xbind.sh" stop' EXIT; fi
  fi
  # (this run's ssh never outlives it — a signal, a timeout around the script)
  trap '[ -z "$REMOTE_PID" ] || kill "$REMOTE_PID" 2>/dev/null || true; exit 143' INT TERM
  [ -n "$user" ] && [ -n "$password" ] || { say "e2e: XBIN_E2E_URL without XBIN_E2E_USER and XBIN_E2E_PASSWORD"; exit 2; }
  # A loopback xbind reaches the Mac through a reverse tunnel on the same
  # port (the workspace's origin stays http://127.0.0.1:P on both sides).
  tunnel=()
  case $url in
  http://127.0.0.1:* | http://localhost:*)
    p=${url##*:}
    p=${p%%/*}
    tunnel=(-o ExitOnForwardFailure=yes -R "127.0.0.1:$p:127.0.0.1:$p")
    ;;
  esac
  # …and an app-tunnel run's relay (XBIN_E2E_TUNNEL=1, D204): both iroh
  # endpoints meet on it, at the same loopback URL on both sides.
  relay=$(sed -n 's/^XBIN_E2E_RELAY_PORT=//p' "${e2e_dir:-/nonexistent}/env" 2>/dev/null || true)
  [ -n "$relay" ] && tunnel+=(-R "127.0.0.1:$relay:127.0.0.1:$relay")
  # …and a push run's relay (XBIN_E2E_PUSH=1, D241): the app reaches it on
  # the same loopback URL, and what it spools here — xbind's sealed pushes —
  # goes to the simulator one file at a time (sim-push.sh on the Mac), until
  # this script ends.
  push_relay=$(sed -n 's/^XBIN_E2E_PUSH_RELAY=//p' "${e2e_dir:-/nonexistent}/env" 2>/dev/null || true)
  sync_tree
  if [ -n "$push_relay" ]; then
    pp=${push_relay##*:}
    tunnel+=(-R "127.0.0.1:$pp:127.0.0.1:$pp")
    export XBIN_E2E_PUSH_RELAY=$push_relay
    sim_name=${XBIN_SIM_ENSURE:-xbin-e2e}
    (
      while kill -0 $$ 2>/dev/null; do
        for f in "$e2e_dir/spool"/*.apns; do
          [ -e "$f" ] || continue
          ssh ${ssh_opts[@]+"${ssh_opts[@]}"} "$XBIN_MAC" \
            "cd $(printf '%q' "$rtree") && /bin/bash native/ios/scripts/sim-push.sh $(printf '%q' "$sim_name")" <"$f" >>"$e2e_dir/sim-push.log" 2>&1 || true
          rm -f "$f"
        done
        sleep 1
      done
    ) &
  fi
  remote_until_done ${tunnel[@]+"${tunnel[@]}"} -- e2e --url "$url" ${only[@]+"${only[@]}"} < <(printf '%s\n%s\n' "$user" "$password") || status=$?
  pull e2e
  if [ "$started" = 1 ] && [ "$keep" = 1 ]; then say "the xbind stays up: $url (e2e-xbind.sh stop)"; fi
  exit "$status"
  ;;
tunnel)
  port=${XBIN_E2E_PORT:-9871}
  [ "${1:-}" = --port ] && port=$2
  say "tunnel: the Mac's 127.0.0.1:$port → this box's 127.0.0.1:$port (Ctrl-C ends it)"
  exec ssh -N -o ExitOnForwardFailure=yes -R "127.0.0.1:$port:127.0.0.1:$port" ${ssh_opts[@]+"${ssh_opts[@]}"} "$XBIN_MAC"
  ;;
shell)
  exec ssh -t ${ssh_opts[@]+"${ssh_opts[@]}"} "$XBIN_MAC" "cd $(printf '%q' "$rtree") && exec \$SHELL -l"
  ;;
pull) pull "${1:-e2e}" ;;
*) say "unknown command $cmd"; usage >&2; exit 2 ;;
esac
