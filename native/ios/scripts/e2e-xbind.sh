#!/usr/bin/env bash
# native/ios/scripts/e2e-xbind.sh — the xbind the UI tests (native/ios/
# UITests) run against, on this (Linux) box: a fresh workspace with the
# native counter (examples/counter-go, native.js included), the scripted
# "fake" agent and apps/agent — the agent template answering through
# llm-gw from hack/fakeopenai's scripted model (XbinAgentNativeTests) —
# started the way the UI harness starts it (hack/ui-harness/run.sh).
# mac-remote.sh e2e starts it, tunnels its port to the Mac and hands the URL
# and an account's name and password to the tests, which sign in through
# the app's Log in screens as a person does (the app has no token login).
#
#   e2e-xbind.sh start [--port P]   build bin/{xbind,bx,fakeacp,fakeopenai},
#                                   init a fresh workspace (+ testdata/
#                                   e2e-tiles/* as apps/*, and apps/projects:
#                                   the agent's native Projects over a fake
#                                   backend, written by its test/native-tile.mjs
#                                   where there is node), start fakeopenai
#                                   on 127.0.0.1:P+1 and xbind on 127.0.0.1:P,
#                                   create the admin account e2e with a random
#                                   password, delete the login --dev seeds
#                                   (admin/admin), set up apps/agent (below)
#                                   and wait until the counter's and the
#                                   agent's backends answer
#   e2e-xbind.sh stop               stop it (and drop any mount it left)
#   e2e-xbind.sh env                XBIN_E2E_URL=…, XBIN_E2E_USER=… and
#                                   XBIN_E2E_PASSWORD=… lines
#   e2e-xbind.sh invite             create an account with an invite and print
#                                   its link (the tests make their own)
#   e2e-xbind.sh smoke              what the UI tests need of the server,
#                                   checked over HTTP: the account signs in,
#                                   the sign-in methods, the counter (read,
#                                   +1), the fake agent answering, an invite
#                                   checked — and that admin/admin is gone
#
#   XBIN_E2E_PORT       default 9871 (the tunnel keeps the same port on the
#                       Mac, so the workspace's origin is the same on both
#                       sides: http://127.0.0.1:P)
#   XBIN_E2E_DIR        default ${TMPDIR:-/tmp}/xbin-e2e: ws/ (the workspace),
#                       xbind.log, xbind.pid, env
#   XBIN_E2E_FAKE_ARGS  flags for the scripted "fake" coding agent (sdk/acp/
#                       acptest ParseArgs; none by default) — e.g.
#                       "--require-login --codex-auth --device-ms=8000" makes
#                       it Codex-shaped and signed out, its device sign-in
#                       offered (XbinCodexSigninTests; the web harness's
#                       codexdevice profile). Every fake session gets them:
#                       an xbind of its own for such suites, with
#                       XBIN_E2E_WSAGENT=0 — the workspace agent's LLM
#                       connector would serve the fake, never signed out
#   XBIN_E2E_AGENT      1 (default): apps/agent, a copy of the agent builtin
#                       template (unpartitioned) whose model is fake/fake-chat
#                       through apps/llm-gw → fakeopenai; 0 leaves it out.
#                       Its data are encrypted resources: without gocryptfs
#                       ($XBIN_GOCRYPTFS, bin/gocryptfs, PATH) xbind holds
#                       it, so start leaves it out and says so
#   XBIN_E2E_AGENT_PARTITION
#                       1: apps/agent keeps the template's partitioned
#                       default (docs/partitions.md: a person's conversations
#                       in their own partition — what a workspace runs; needs
#                       --isolate in XBIN_E2E_XBIND_ARGS), and the e2e
#                       account's partition gets the model the global
#                       instance does (its config is its own). 0 (default):
#                       unpartitioned, the e2e account's conversations the
#                       instance's own
#   XBIN_E2E_WSAGENT    1: the workspace agent (xbin/wsagent, D233;
#                       XbinWorkspaceAgentTests — they skip without it). Needs
#                       --isolate (and a --rootfs) in XBIN_E2E_XBIND_ARGS and
#                       gocryptfs: a person's agent is their own partition.
#                       start connects hack/fakeopenai as the LLM connector's
#                       one upstream (model fake/fake-chat; a message line
#                       "ws: <steps>" scripts its tool calls, hack/fakeopenai/
#                       ws.go), turns workspace agents on for everyone, adds
#                       apps/note (testdata/e2e-wsagent-tiles: a note with a Go
#                       backend an agent may write, the scripted coding agent's
#                       binary beside it — under --isolate a tile's sandbox
#                       sees only its own directory) and waits for the e2e
#                       account's agent: a --dev xbind compiles its backend
#                       from the checkout the first time it is opened (minutes
#                       on a cold Go cache). The env file gains
#                       XBIN_E2E_WSAGENT=1. 0 (default): none of it
#   XBIN_E2E_PUSH       1: a development push relay (relay/, -spool-dir) on
#                       P+3, xbind's push set up with it: what xbind sends
#                       — sealed — is spooled in <dir>/spool as simctl push
#                       takes it (mac-remote.sh hands each file to the
#                       simulator); the env file gains XBIN_E2E_PUSH_RELAY
#                       (the app's relay: -pushRelay). 0 (default): none
#   XBIN_E2E_XBIN_AGENT 1: xbin Agent (D342) is itself, its program compiled by
#                       this --dev xbind from the checkout the first time a
#                       session starts one, on hack/fakeopenai through the LLM
#                       connector (so with XBIN_E2E_WSAGENT=1): its sub-agents
#                       and workflows (D409-D411; XbinAgentWorkflowEngineTests
#                       test04). 0 (default): the scripted agent in its place
#   XBIN_E2E_BIN        where start builds xbind, bx, fakeacp and fakeopenai
#                       (default <repo>/bin; a directory elsewhere keeps a
#                       full disk's checkout small)
#   XBIN_E2E_UNSHARE    1: xbind runs in a user and mount namespace of its own
#                       (unshare -Urm) — where fusermount3's setuid can't
#                       work (a sandbox with no_new_privs), FUSE still mounts
#                       there, so the agent's gocryptfs volumes do
#   XBIN_E2E_XBIND_ARGS extra xbind flags, e.g. "--isolate --rootfs …" —
#                       without --isolate its terminals are shells as you on
#                       this box, for whoever signs in (the e2e account's
#                       password; the tunnel makes the port reachable on
#                       the Mac: never tunnel it to the runner's user,
#                       native/AGENTS.md)
#
# The flags, for doing it by hand: `xbind init <ws>`; cp -r
# examples/counter-go <ws>/apps/counter; XBIN_AGENT_FAKE=bin/fakeacp (and
# XBIN_AGENT_PROGRAM, xbin Agent's program, the same)
# XBIN_BIN=bin XBIN_SDK_PATH=sdk bin/xbind --dev --dev-overlay
# workspace-template --workspace <ws> --listen 127.0.0.1:P --external-url
# http://127.0.0.1:P; the owner token is <ws>/.xbin/token (it stays on this
# box: start uses it to create the e2e account, POST /api/xbin/users, and
# to delete the admin/admin --dev seeds, DELETE /api/xbin/users/admin).
set -euo pipefail

repo=$(cd "$(dirname "$0")/../../.." && pwd)
cmd=${1:-}
[ $# -gt 0 ] && shift
port=${XBIN_E2E_PORT:-9871}
while [ $# -gt 0 ]; do
  case $1 in
  --port) port=$2; shift 2 ;;
  *) echo "e2e-xbind: unknown argument $1" >&2; exit 2 ;;
  esac
done
dir=${XBIN_E2E_DIR:-${TMPDIR:-/tmp}/xbin-e2e}
bin=${XBIN_E2E_BIN:-$repo/bin}
wsagent=${XBIN_E2E_WSAGENT:-0}
ws=$dir/ws
url="http://127.0.0.1:$port"

say() { echo "e2e-xbind: $*" >&2; }

running() { [ -f "$dir/xbind.pid" ] && kill -0 "$(cat "$dir/xbind.pid")" 2>/dev/null; }

stop() {
  if [ -f "$dir/xbind.pid" ]; then
    pid=$(cat "$dir/xbind.pid")
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      # xbind unmounts encrypted resources on its way out; give it the time.
      for _ in $(seq 1 40); do kill -0 "$pid" 2>/dev/null || break; sleep 0.25; done
      kill -9 "$pid" 2>/dev/null || true
    fi
    rm -f "$dir/xbind.pid"
  fi
  if [ -f "$dir/fakeopenai.pid" ]; then
    kill "$(cat "$dir/fakeopenai.pid")" 2>/dev/null || true
    rm -f "$dir/fakeopenai.pid"
  fi
  if [ -f "$dir/relay.pid" ]; then
    kill "$(cat "$dir/relay.pid")" 2>/dev/null || true
    rm -f "$dir/relay.pid"
  fi
  if [ -f "$dir/pushrelay.pid" ]; then
    kill "$(cat "$dir/pushrelay.pid")" 2>/dev/null || true
    rm -f "$dir/pushrelay.pid"
  fi
  # A killed xbind can leave FUSE mounts under the workspace; a stale one
  # makes the next start's rm -rf fail.
  if [ -r /proc/self/mounts ]; then
    { grep -F " $ws/" /proc/self/mounts 2>/dev/null || true; } | cut -d' ' -f2 | while read -r m; do
      fusermount3 -uz "$m" 2>/dev/null || fusermount -uz "$m" 2>/dev/null || true
    done
  fi
}

token() { tr -d '[:space:]' <"$ws/.xbin/token"; }

# api <method> <path> [body] — the workspace API as the owner; prints the
# body, fails on a non-2xx.
api() {
  local m=$1 p=$2
  if [ $# -gt 2 ]; then
    curl -fsS -X "$m" -H "Authorization: Bearer $(token)" -H 'Content-Type: application/json' -d "$3" "$url$p"
  else
    curl -fsS -X "$m" -H "Authorization: Bearer $(token)" "$url$p"
  fi
}

# as_e2e <method> <path> [body] — the API as the e2e account's own session
# ($session): what the app's chrome sends. Prints the body; fails on non-2xx.
as_e2e() {
  local m=$1 p=$2
  if [ $# -gt 2 ]; then
    curl -fsS -X "$m" -H "Authorization: Bearer $session" -H 'Content-Type: application/json' -d "$3" "$url$p"
  else
    curl -fsS -X "$m" -H "Authorization: Bearer $session" "$url$p"
  fi
}

# as_page <method> <path> [body] — the workspace agent's own routes with its
# page's credential ($frame: the e2e account's frame token of xbin/wsagent —
# all a native tile's runtime ever holds). Prints the body; fails on non-2xx.
as_page() {
  local m=$1 p=$2
  if [ $# -gt 2 ]; then
    curl -fsS -X "$m" -H "X-XBin-Frame-Token: $frame" -H 'Content-Type: application/json' -d "$3" "$url$p"
  else
    curl -fsS -X "$m" -H "X-XBin-Frame-Token: $frame" "$url$p"
  fi
}

e2e_login() { # the e2e account's session token, from the env file's password
  local u pw
  u=$(sed -n 's/^XBIN_E2E_USER=//p' "$dir/env")
  pw=$(sed -n 's/^XBIN_E2E_PASSWORD=//p' "$dir/env")
  curl -fsS -X POST -H 'Content-Type: application/json' -d "{\"username\":\"$u\",\"password\":\"$pw\"}" "$url/api/xbin/login" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])'
}

wait_for() { # wait_for <seconds> <what> <command…>
  local secs=$1 what=$2 i=0
  shift 2
  until "$@" >/dev/null 2>&1; do
    i=$((i + 1))
    if [ "$i" -gt $((secs * 2)) ]; then
      say "$what did not come up in ${secs}s — $dir/xbind.log:"
      tail -n 30 "$dir/xbind.log" >&2 || true
      return 1
    fi
    sleep 0.5
  done
}

# wait_up — until xbind answers: a loaded machine takes as long as it takes to
# start it, and one that has ended never will.
wait_up() {
  until curl -fsS -o /dev/null "$url/healthz" 2>/dev/null; do
    if ! running; then
      say "xbind ended before it was up — $dir/xbind.log:"
      tail -n 30 "$dir/xbind.log" >&2 || true
      return 1
    fi
    sleep 0.25
  done
}

# node: open a shell on apps/welcome, wait for the prompt, type what
# XbinE2ETests.test04TerminalEcho types, wait for the title to come back.
term_check='
const [url, token] = process.argv.slice(1);
const ws = new WebSocket(url.replace(/^http/, "ws") + "/ws/term?cwd=apps/welcome", { headers: { Authorization: "Bearer " + token } });
ws.binaryType = "arraybuffer";
let out = "", sent = false, sid = "";
const done = (code) => fetch(url + "/ws/term?session=" + sid, { method: "DELETE", headers: { Authorization: "Bearer " + token } }).finally(() => process.exit(code));
setTimeout(() => done(1), 20000);
ws.onerror = () => process.exit(1);
ws.onmessage = (e) => {
  if (typeof e.data === "string") {
    const m = JSON.parse(e.data);
    if (m.op === "session") { sid = m.id; ws.send(JSON.stringify({ op: "resize", cols: 80, rows: 24 })); }
    return;
  }
  out += new TextDecoder().decode(e.data);
  if (!sent && out.length > 0) {
    sent = true;
    setTimeout(() => ws.send(new TextEncoder().encode("printf \x27\\033]0;xbin-e2e-%d\\007\x27 $((40+2))\r")), 500);
  }
  if (out.includes("\x1b]0;xbin-e2e-42\x07")) done(0);
};
'

case $cmd in
start)
  command -v go >/dev/null 2>&1 || { say "needs go"; exit 1; }
  stop
  mkdir -p "$dir"
  dir=$(cd "$dir" && pwd) # absolute: the start below runs from the repo
  ws=$dir/ws
  mkdir -p "$bin"
  bin=$(cd "$bin" && pwd)
  say "building xbind, bx, fakeacp, fakeopenai into $bin"
  (cd "$repo" && go build -o "$bin/xbind" ./cmd/xbind && CGO_ENABLED=0 go build -o "$bin/bx" ./cmd/bx &&
    CGO_ENABLED=0 go build -o "$bin/fakeacp" ./hack/fakeacp && go build -o "$bin/fakeopenai" ./hack/fakeopenai)
  if [ "${XBIN_E2E_PUSH:-0}" = 1 ]; then
    (cd "$repo/relay" && CGO_ENABLED=0 go build -o "$bin/xbin-relay" ./cmd/xbin-relay) || { say "could not build the push relay"; exit 1; }
  fi
  # apps/agent needs gocryptfs (its db, files and team are encrypted
  # resources; xbind finds it as internal/resenc Resolve does).
  agent=${XBIN_E2E_AGENT:-1} gcf=""
  agent_new='{"source":"agent","path":"apps/agent","partition":false}'
  [ "${XBIN_E2E_AGENT_PARTITION:-0}" = 1 ] && agent_new='{"source":"agent","path":"apps/agent"}'
  if [ "$agent" = 1 ]; then
    if [ -n "${XBIN_GOCRYPTFS:-}" ]; then gcf=$XBIN_GOCRYPTFS
    elif [ -x "$bin/gocryptfs" ]; then gcf=$bin/gocryptfs
    elif [ -x "$repo/bin/gocryptfs" ]; then gcf=$repo/bin/gocryptfs
    else gcf=$(command -v gocryptfs || true); fi
    if [ -z "$gcf" ] || [ ! -x "$gcf" ]; then
      say "no gocryptfs (XBIN_GOCRYPTFS, $repo/bin/gocryptfs, PATH): apps/agent left out — XbinAgentNativeTests will skip (make gocryptfs)"
      agent=0
    fi
  fi
  # The workspace agent (D233): a person's agent is their own partition —
  # encrypted volumes, a sandbox — so it needs gocryptfs and --isolate.
  if [ "$wsagent" = 1 ]; then
    if [ -z "$gcf" ]; then
      if [ -n "${XBIN_GOCRYPTFS:-}" ]; then gcf=$XBIN_GOCRYPTFS
      elif [ -x "$repo/bin/gocryptfs" ]; then gcf=$repo/bin/gocryptfs
      else gcf=$(command -v gocryptfs || true); fi
    fi
    [ -n "$gcf" ] && [ -x "$gcf" ] || { say "XBIN_E2E_WSAGENT=1 needs gocryptfs (XBIN_GOCRYPTFS, $repo/bin/gocryptfs, PATH)"; exit 1; }
    case " ${XBIN_E2E_XBIND_ARGS:-} " in
    *" --isolate "*) ;;
    *) say "XBIN_E2E_WSAGENT=1 needs --isolate (and --rootfs …) in XBIN_E2E_XBIND_ARGS: a workspace agent runs in a sandbox"; exit 1 ;;
    esac
  fi
  # (an encrypted home a stopped xbind left behind keeps its gocryptfs directories at mode 0: rm can't enter them)
  if [ -d "$ws" ]; then chmod -R u+rwx "$ws" 2>/dev/null || true; fi
  rm -rf "$ws"
  "$bin/xbind" init "$ws" >/dev/null
  cp -r "$repo/examples/counter-go" "$ws/apps/counter"
  [ -f "$ws/apps/counter/native.js" ] || { say "examples/counter-go has no native.js"; exit 1; }
  # The UI tests' own pages (XbinE2ETests.test06): apps/wide, desktop-first
  # and wider than a phone, and apps/phone, with a mobile viewport; and
  # apps/parted, a partitioned tile (XbinPartitionsTests, D181).
  for t in "$repo"/native/ios/scripts/testdata/e2e-tiles/*/; do cp -r "$t" "$ws/apps/$(basename "$t")"; done
  # apps/projects (XbinAgentProjectsTests): no provider, no sandbox, no backend
  if command -v node >/dev/null 2>&1; then
    node "$repo/builtin-templates/agent/test/native-tile.mjs" "$ws/apps/projects"
    # apps/boxes (XbinAgentSandboxesTests): its shells are its own backend's, copied above
    node "$repo/builtin-templates/agent/test/native-tile.mjs" "$ws/apps/boxes" sandboxes
  else
    rm -rf "$ws/apps/boxes"
    say "no node: apps/projects and apps/boxes left out — XbinAgentProjectsTests and XbinAgentSandboxesTests will skip"
  fi
  cp -r "$repo/examples/calendar" "$ws/apps/calendar"
  cp -r "$repo/examples/email" "$ws/apps/email"
  # Three templates' native views on a stand-in backend of their own
  # (XbinTemplateTilesTests): apps/gh is scm-github with a scripted GitHub,
  # apps/sandboxes the sandbox manager with scripted sandboxes, apps/bridge
  # the messaging bridge with a scripted chat platform. The stand-in
  # (e2e-tiles/<name>: stub.js, native.js) is copied above; the view is the
  # template's own files, under tile/.
  for v in gh:scm-github sandboxes:coding-sandbox bridge:agent-messaging-bridge; do
    to=$ws/apps/${v%%:*} from=$repo/builtin-templates/${v#*:}
    [ -d "$to" ] || continue
    mkdir -p "$to/tile"
    cp "$from"/*.js "$to/tile/"
    for d in native model test; do if [ -d "$from/$d" ]; then cp -r "$from/$d" "$to/tile/$d"; fi; done
  done
  # …and apps/things, the starter template's start of a native view as a
  # tile that took it (native.example.js, named native.js)
  mkdir -p "$ws/apps/things"
  cp "$repo/builtin-templates/starter/index.html" "$repo/builtin-templates/starter/card.js" "$ws/apps/things/"
  cp "$repo/builtin-templates/starter/native.example.js" "$ws/apps/things/native.js"
  echo '{ "title": "Things" }' >"$ws/apps/things/xbin.json"
  fakeacp=$bin/fakeacp
  if [ "$wsagent" = 1 ] || [ -n "${XBIN_E2E_FAKE_ARGS:-}" ]; then
    # apps/note: a note an agent may write (XbinWorkspaceAgentTests), with the
    # scripted coding agent's binary in its own directory — the one place
    # that tile's sandbox has at the same path as xbind does. (A fake with
    # flags and no workspace agent — the Codex suite's xbind, no LLM
    # connector to serve it — needs that binary too: apps/note alone.)
    if [ "$wsagent" = 1 ]; then
      for t in "$repo"/native/ios/scripts/testdata/e2e-wsagent-tiles/*/; do cp -r "$t" "$ws/apps/$(basename "$t")"; done
    else
      cp -r "$repo/native/ios/scripts/testdata/e2e-wsagent-tiles/note" "$ws/apps/note"
    fi
    mkdir -p "$ws/apps/note/.bin"
    cp "$bin/fakeacp" "$ws/apps/note/.bin/fakeacp"
    fakeacp=$ws/apps/note/.bin/fakeacp
  fi
  # XBIN_AGENT_FAKE registers the scripted "fake" agent provider (D74),
  # XBIN_BIN is where the daemon finds the bx it binds in as the agent
  # host, XBIN_SDK_PATH builds the counter's Go backend against this sdk/.
  extra=()
  # shellcheck disable=SC2206 # extra flags, split on purpose
  [ -n "${XBIN_E2E_XBIND_ARGS:-}" ] && extra=(${XBIN_E2E_XBIND_ARGS})
  # A simple command in the background, so $! is xbind itself (a `(cd &&
  # … &)` list would leave a shell as its parent, holding our stdout, and
  # the pid file would name that shell).
  cd "$repo"
  fake_addr=127.0.0.1:$((port + 1))
  if [ "$agent" = 1 ] || [ "$wsagent" = 1 ]; then
    nohup "$bin/fakeopenai" -addr "$fake_addr" >"$dir/fakeopenai.log" 2>&1 </dev/null &
    echo $! >"$dir/fakeopenai.pid"
  fi
  # --persist: an agent that reopens a session replays what was said in it, as
  # the real ones do (XbinGoesOnTests: the reader keeps their place in it).
  # XBIN_AGENT_PROGRAM (D342): xbin Agent's program is the same scripted
  # agent — a development xbind would otherwise compile the agent template's
  # backend in tile mode, which a test can't script (the web's UI harness
  # does the same). xbin Agent is offered only where the LLM connector
  # serves the person: with XBIN_E2E_WSAGENT=1 (fakeopenai), else it is
  # listed as unavailable with xbind's reason.
  envs=(XBIN_AGENT_FAKE="$fakeacp --persist${XBIN_E2E_FAKE_ARGS:+ $XBIN_E2E_FAKE_ARGS}" XBIN_BIN="$bin" XBIN_SDK_PATH="$repo/sdk")
  [ "${XBIN_E2E_XBIN_AGENT:-0}" = 1 ] || envs+=(XBIN_AGENT_PROGRAM="$fakeacp")
  # XBIN_AGENT_JOBS_MIN_EVERY (D346, tests only): scheduled jobs' runs may come
  # 1 minute apart (15 in a workspace), so a test can schedule one
  envs+=(XBIN_AGENT_JOBS_MIN_EVERY="${XBIN_E2E_JOBS_MIN_EVERY:-1m}")
  # The app tunnel (D204, XBIN_E2E_TUNNEL=1): the sidecar xbind runs
  # (XBIN_IROH) and an `iroh-relay --dev` on P+2 with a shared token
  # (XBIN_IROH_RELAY_BIN) — plain http on loopback, which mac-remote.sh
  # carries to the Mac like xbind's port, so both ends meet on the relay.
  relay_port=$((port + 2))
  relay_token=""
  if [ "${XBIN_E2E_TUNNEL:-0}" = 1 ]; then
    [ -x "${XBIN_IROH:-}" ] || { say "XBIN_E2E_TUNNEL=1 needs XBIN_IROH (hack/build-xbin-iroh.sh bin)"; stop; exit 1; }
    [ -x "${XBIN_IROH_RELAY_BIN:-}" ] || { say "XBIN_E2E_TUNNEL=1 needs XBIN_IROH_RELAY_BIN (an iroh-relay 1.7)"; stop; exit 1; }
    relay_token=$(head -c 32 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | cut -c 1-32)
    printf 'http_bind_addr = "127.0.0.1:%s"\nenable_metrics = false\naccess.shared_token = ["%s"]\n' \
      "$relay_port" "$relay_token" >"$dir/relay.toml"
    chmod 600 "$dir/relay.toml"
    nohup "$XBIN_IROH_RELAY_BIN" --dev --config-path "$dir/relay.toml" >"$dir/relay.log" 2>&1 </dev/null &
    echo $! >"$dir/relay.pid"
    envs+=(XBIN_IROH="$XBIN_IROH")
  fi
  # The push relay (XBIN_E2E_PUSH=1, D241): the real relay, spooling what it
  # would send to APNs; loopback on P+3, carried to the Mac like xbind's port.
  push_port=$((port + 3))
  if [ "${XBIN_E2E_PUSH:-0}" = 1 ]; then
    rm -rf "$dir/spool" "$dir/pushrelay-state.json" "$dir/pushrelay-state.json.log"
    mkdir -p "$dir/spool"
    nohup "$bin/xbin-relay" -listen "127.0.0.1:$push_port" -state "$dir/pushrelay-state.json" -spool-dir "$dir/spool" \
      >"$dir/pushrelay.log" 2>&1 </dev/null &
    echo $! >"$dir/pushrelay.pid"
  fi
  [ -n "$gcf" ] && envs+=(XBIN_GOCRYPTFS="$gcf")
  ns=()
  [ "${XBIN_E2E_UNSHARE:-0}" = 1 ] && ns=(unshare -Urm) # it execs xbind: $! stays xbind's pid
  env "${envs[@]}" nohup ${ns[@]+"${ns[@]}"} "$bin/xbind" --dev --dev-overlay "$repo/workspace-template" --workspace "$ws" \
    --listen "127.0.0.1:$port" --external-url "$url" ${extra[@]+"${extra[@]}"} \
    >"$dir/xbind.log" 2>&1 </dev/null &
  echo $! >"$dir/xbind.pid"
  # whatever ends this start before it is up (a wait that runs out, set -e) ends what it started: one left
  # behind held the port, and the next start on it failed
  trap 'say "the start did not finish — stopping"; stop' EXIT
  wait_up
  # The tests' account: an admin (the tests read the counter and end their
  # sessions with it, and make invites), with a random password that
  # travels to the Mac on ssh's stdin as the owner token used to.
  password=$(head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | cut -c 1-24)
  api POST /api/xbin/users "{\"id\":\"e2e\",\"name\":\"E2E Tester\",\"role\":\"admin\",\"password\":\"$password\"}" >/dev/null ||
    { say "could not create the e2e account — stopping"; stop; exit 1; }
  # The tests enroll (and replace) devices of this one account all along:
  # its own limit (the cap, 32), over the workspace's default of one per
  # person (D204).
  api PATCH /api/xbin/users/e2e '{"maxDevices":32}' >/dev/null ||
    { say "could not raise the e2e account's device limit — stopping"; stop; exit 1; }
  # --dev seeds admin/admin into a workspace with no users: anything that
  # reaches the port (the tunnel's end on the Mac is every local user's)
  # could sign in with it. Only the e2e account's random password opens
  # this one (and the owner token, which stays here).
  api DELETE /api/xbin/users/admin >/dev/null || { say "could not delete the dev login admin/admin — stopping"; stop; exit 1; }
  # The stand-in GitHub's links and a letter's open outside the app (XbinTemplateTilesTests).
  for t in apps/gh apps/email; do
    api POST /api/xbin/grants "{\"from\":\"$t\",\"target\":\"cap:open-links\",\"role\":\"writer\"}" >/dev/null ||
      { say "could not let $t open links — stopping"; stop; exit 1; }
  done
  # apps/agent, as the UI harness seeds it (hack/ui-harness/seed.sh): llm-gw
  # with host egress (fakeopenai listens on loopback) and one backend
  # "fake"; the agent's `llm` bound to it, unpartitioned (the e2e account's
  # conversations are the instance's own), no web egress, its model
  # fake/fake-chat with subagents on. Its Go backend and llm-gw's build
  # meanwhile the counter's does.
  if [ "$agent" = 1 ]; then
    api POST /api/xbin/builtins/import '{"name":"llm-gw"}' >/dev/null &&
      api POST /api/xbin/bindings '{"component":"apps/llm-gw","slot":"net","provider":"host"}' >/dev/null &&
      api PUT /api/xbin/vault/apps/llm-gw/api-token-fake '{"value":"sk-fake"}' >/dev/null &&
      api POST /api/xbin/templates/new "$agent_new" >/dev/null &&
      api POST /api/xbin/bindings '{"component":"apps/agent","slot":"llm","providers":["apps/llm-gw"]}' >/dev/null &&
      api POST /api/xbin/bindings '{"component":"apps/agent","slot":"net","provider":"none"}' >/dev/null ||
      { say "could not set up apps/agent — stopping"; stop; exit 1; }
  fi
  if [ -n "$relay_token" ]; then
    api PUT /api/xbin/app-tunnel "{\"enabled\":true,\"relay\":{\"mode\":\"custom\",\"url\":\"http://127.0.0.1:$relay_port\"}}" >/dev/null &&
      api POST /api/xbin/app-tunnel/relay-tokens "{\"action\":\"set-current\",\"token\":\"$relay_token\"}" >/dev/null ||
      { say "could not turn the app tunnel on — stopping"; stop; exit 1; }
    tunnel_running() { grep -q '"state":"running"' <<<"$(api GET /api/xbin/app-tunnel)"; }
    wait_for 60 "the app tunnel's sidecar" tunnel_running
    say "app tunnel: relay http://127.0.0.1:$relay_port (log $dir/relay.log)"
  fi
  if [ "${XBIN_E2E_PUSH:-0}" = 1 ]; then
    wait_for 20 "the push relay" curl -fsS -o /dev/null "http://127.0.0.1:$push_port/healthz"
    api PUT /api/xbin/push/config "{\"relay\":\"http://127.0.0.1:$push_port\"}" >/dev/null ||
      { say "could not turn push on with the spooling relay — stopping"; stop; exit 1; }
    say "push: relay http://127.0.0.1:$push_port spooling to $dir/spool (log $dir/pushrelay.log)"
  fi
  # The counter's Go backend builds on first use (a cold build can take a
  # minute or two); the UI tests should not wait for it.
  wait_for 240 "the counter's backend" api GET /api/apps/counter/count
  if [ "$agent" = 1 ]; then
    wait_for 240 "llm-gw's backend" api GET /api/apps/llm-gw/config
    api PUT /api/apps/llm-gw/config/backend "{\"name\":\"fake\",\"baseURL\":\"http://$fake_addr\"}" >/dev/null ||
      { say "could not point llm-gw at fakeopenai — stopping"; stop; exit 1; }
    wait_for 240 "the agent's backend" api GET /api/apps/agent/config
    api GET /api/apps/agent/config | python3 -c 'import json,sys
c=json.load(sys.stdin); c.update(model="fake/fake-chat", subagents=True, maxActiveRuns=4)
print(json.dumps(c))' >"$dir/agent-config.json"
    api PUT /api/apps/agent/config "$(cat "$dir/agent-config.json")" >/dev/null ||
      { say "could not set the agent's model — stopping"; stop; exit 1; }
    if [ "${XBIN_E2E_AGENT_PARTITION:-0}" = 1 ]; then
      # the e2e account's own partition (its first call starts it) reads
      # its own config: the same model, set as the account
      session=$(curl -fsS -X POST -H 'Content-Type: application/json' \
        -d "{\"username\":\"e2e\",\"password\":\"$password\"}" "$url/api/xbin/login" |
        python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])') ||
        { say "could not sign in as e2e — stopping"; stop; exit 1; }
      wait_for 240 "the e2e account's partition of apps/agent" \
        curl -fsS -o /dev/null -H "Authorization: Bearer $session" "$url/api/apps/agent/config"
      curl -fsS -X PUT -H "Authorization: Bearer $session" -H 'Content-Type: application/json' \
        -d "$(cat "$dir/agent-config.json")" "$url/api/apps/agent/config" >/dev/null ||
        { say "could not set the e2e partition's model — stopping"; stop; exit 1; }
      say "apps/agent is partitioned: the e2e account's conversations live in its own partition"
    fi
    rm -f "$dir/agent-config.json"
  fi
  {
    echo "XBIN_E2E_URL=$url"
    echo "XBIN_E2E_USER=e2e"
    echo "XBIN_E2E_PASSWORD=$password"
    [ -n "$relay_token" ] && echo "XBIN_E2E_RELAY_PORT=$relay_port"
    [ "$wsagent" = 1 ] && echo "XBIN_E2E_WSAGENT=1"
    [ "${XBIN_E2E_PUSH:-0}" = 1 ] && echo "XBIN_E2E_PUSH_RELAY=http://127.0.0.1:$push_port"
  } >"$dir/env"
  chmod 600 "$dir/env"
  # The workspace agent (D233), as an admin sets it up (docs/workspace-agent.md
  # §Setting it up): a language model — fakeopenai as the connector's one
  # upstream —, the workspace's switch, everyone gets one. Then the e2e
  # account's own agent is opened once, so its backend is built and its Main
  # session made before a test waits for either.
  if [ "$wsagent" = 1 ]; then
    api PUT /api/xbin/llm/upstreams/fake "{\"baseURL\":\"http://$fake_addr/v1\",\"key\":\"sk-fake-E2E-0000\"}" >/dev/null &&
      api PUT /api/xbin/llm/config '{"defaults":{"model":"fake/fake-chat"}}' >/dev/null &&
      api PUT /api/xbin/delegate/workspace '{"enabled":true,"who":"everyone"}' >/dev/null ||
      { say "could not set up the workspace agent — stopping"; stop; exit 1; }
    wait_for 240 "apps/note's backend" api GET /api/apps/note/seen
    session=$(e2e_login) || { say "could not sign in as e2e — stopping"; stop; exit 1; }
    frame=$(as_e2e GET '/api/xbin/frame-token?component=xbin/wsagent' | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])') ||
      { say "no frame token of xbin/wsagent for the e2e account — stopping"; stop; exit 1; }
    say "waiting for the e2e account's workspace agent (a --dev xbind compiles it on first use)"
    ws_mode() { grep -Eq '"mode": ?"workspace"' <<<"$(as_page GET /api/xbin/wsagent/ws/state)"; }
    wait_for "${XBIN_E2E_WSAGENT_WAIT:-900}" "the e2e account's workspace agent" ws_mode ||
      { say "the workspace agent did not start — stopping"; stop; exit 1; }
    as_page POST /api/xbin/wsagent/ws/sessions '{"main":true}' >/dev/null ||
      { say "the workspace agent's Main session could not be made — stopping"; stop; exit 1; }
    say "the workspace agent is up for e2e (xbin/wsagent, model fake/fake-chat)"
  fi
  trap - EXIT
  say "up: $url (workspace $ws, log $dir/xbind.log); env in $dir/env"
  ;;
stop)
  stop
  say "stopped"
  ;;
env)
  running || { say "not running ($dir)"; exit 1; }
  cat "$dir/env"
  ;;
invite)
  running || { say "not running ($dir)"; exit 1; }
  id="invitee-$(date +%s)"
  api POST /api/xbin/users "{\"id\":\"$id\",\"name\":\"Invited Tester\"}" |
    python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("inviteLink") or sys.argv[1] + d["inviteUrl"])' "$url"
  ;;
smoke)
  running || { say "not running ($dir)"; exit 1; }
  fail=0
  check() { if "$@" >/dev/null 2>&1; then echo "ok   $what"; else echo "FAIL $what"; fail=1; fi; }
  e2e_user=$(sed -n 's/^XBIN_E2E_USER=//p' "$dir/env")
  e2e_password=$(sed -n 's/^XBIN_E2E_PASSWORD=//p' "$dir/env")
  signs_in() { # the e2e account's password (as the app's Log in sends it)
    grep -q '"token"' <<<"$(curl -fsS -X POST -H 'Content-Type: application/json' \
      -d "{\"username\":\"$e2e_user\",\"password\":\"$e2e_password\"}" "$url/api/xbin/login")"
  }
  what="the e2e account signs in with its password (POST /api/xbin/login)"
  check signs_in
  refused() { # the dev login --dev seeds does not open it
    [ "$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' \
      -d '{"username":"admin","password":"admin"}' "$url/api/xbin/login")" = 401 ]
  }
  what="admin/admin, --dev's seed, is gone"
  check refused
  methods() { grep -Eq '"enabled": ?true' <<<"$(curl -fsS "$url/api/xbin/login/methods")"; }
  what="the sign-in methods answer, password on (GET /api/xbin/login/methods)"
  check methods
  invite_checked() { # a fresh invite reads back, unspent (POST /api/xbin/invite/check)
    local link tok
    link=$("$0" invite --port "$port") && tok=${link##*invite=} &&
      grep -q '"Invited Tester"' <<<"$(curl -fsS -X POST -H 'Content-Type: application/json' -d "{\"invite\":\"$tok\"}" "$url/api/xbin/invite/check")"
  }
  what="an invite made here reads back (POST /api/xbin/invite/check)"
  check invite_checked
  what="apps/counter's runtime document (/c/apps/counter/?native=1)"
  check curl -fsS -o /dev/null -H "Authorization: Bearer $(token)" "$url/c/apps/counter/?native=1"
  what="apps/welcome, the web tile, is served"
  check curl -fsS -o /dev/null -H "Authorization: Bearer $(token)" "$url/c/apps/welcome/"
  what="apps/wide and apps/phone, the viewport pages, are served"
  check sh -c 'curl -fsS -o /dev/null -H "Authorization: Bearer $1" "$2/c/apps/wide/" && curl -fsS -o /dev/null -H "Authorization: Bearer $1" "$2/c/apps/phone/"' _ "$(token)" "$url"
  parted() { # apps/parted's row says partitioned, and the partitions page is served (D181)
    api GET /api/xbin/components | python3 -c 'import json,sys; r=[c for c in json.load(sys.stdin) if c["path"]=="apps/parted"]; sys.exit(0 if r and (r[0].get("partition") or {}).get("user") else 1)' &&
      grep -q '"partitions-page/1"' <<<"$(api GET /api/xbin/partitions)"
  }
  what="apps/parted is partitioned and xbind serves the partitions page"
  check parted
  n=$(api GET /api/apps/counter/count | python3 -c 'import json,sys; print(json.load(sys.stdin)["count"])')
  api POST /api/apps/counter/count >/dev/null
  m=$(api GET /api/apps/counter/count | python3 -c 'import json,sys; print(json.load(sys.stdin)["count"])')
  what="the counter's +1 ($n → $m)"
  check [ "$m" = $((n + 1)) ]
  # apps/agent answers through llm-gw from fakeopenai's script ("quick" →
  # "Quick answer."); the run is deleted after, so the tests' list starts empty
  agent_answers() {
    local id i
    id=$(api POST /api/apps/agent/ask '{"text":"quick"}' | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("id") or d["run"]["id"])') || return 1
    for i in $(seq 1 60); do
      grep -q 'Quick answer\.' <<<"$(api GET "/api/apps/agent/runs/$id")" && { api DELETE "/api/apps/agent/runs/$id" >/dev/null; return 0; }
      sleep 0.5
    done
    api DELETE "/api/apps/agent/runs/$id" >/dev/null 2>&1
    return 1
  }
  if [ -d "$ws/apps/agent" ]; then
    what="apps/agent answers from the fake model (POST /api/apps/agent/ask)"
    check agent_answers
  else
    echo "skip apps/agent — not set up (no gocryptfs, or XBIN_E2E_AGENT=0)"
  fi
  has_fake() { grep -Eq '"id": ?"fake"' <<<"$(api GET /api/xbin/agent/providers)"; }
  what="the fake agent is a provider"
  check has_fake
  # The workspace agent (XBIN_E2E_WSAGENT=1, D233): what the app's chrome
  # and the agent's native view need of the server — and that the view's
  # credential, the only one a native tile's runtime ever holds, can't grant.
  if grep -q '^XBIN_E2E_WSAGENT=1' "$dir/env"; then
    session=$(e2e_login) && frame=$(as_e2e GET '/api/xbin/frame-token?component=xbin/wsagent' |
      python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])') || { echo "FAIL the e2e account's session and its frame token of xbin/wsagent"; exit 1; }
    has_agent() {
      as_e2e GET /api/xbin/delegate/state | python3 -c 'import json,sys; d=json.load(sys.stdin); sys.exit(0 if d.get("workspace") and d.get("access") and d.get("agent")=="xbin/wsagent" and not d.get("held") else 1)'
    }
    what="the e2e account has a workspace agent (GET /delegate/state: on, access, agent xbin/wsagent)"
    check has_agent
    native_view() { # the sealed row is listed only when asked for, with its native entry; its runtime document is the page's own
      as_e2e GET '/api/xbin/components?sealed=1' | python3 -c 'import json,sys; r=[c for c in json.load(sys.stdin) if c["path"]=="xbin/wsagent"]; sys.exit(0 if r and r[0].get("sealed") and (r[0].get("native") or {}).get("entry") else 1)' &&
        ! grep -q '"xbin/wsagent"' <<<"$(as_e2e GET /api/xbin/components)" &&
        curl -fsS -o /dev/null -H "X-XBin-Frame-Token: $frame" "$url/c/xbin/wsagent/?native=1"
    }
    what="xbin/wsagent: a sealed row with a native entry (only with ?sealed=1) and its runtime document (/c/xbin/wsagent/?native=1)"
    check native_view
    grant_is_the_persons() {
      local run ref i code
      run=$(as_page POST /api/xbin/wsagent/ws/sessions '{"name":"smoke"}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["session"]["id"])') || return 1
      as_page POST "/api/xbin/wsagent/runs/$run/message" '{"text":"ws: tile_call {\"tile\":\"apps/note\",\"method\":\"PUT\",\"path\":\"/note\",\"body\":\"\\\"smoke\\\"\",\"why\":\"the smoke test\"}"}' >/dev/null || return 1
      ref=""
      for i in $(seq 1 60); do
        ref=$(as_page GET "/api/xbin/wsagent/ws/sessions/$run/cards" | python3 -c 'import json,sys; r=[q for q in json.load(sys.stdin)["requests"] if q["state"]=="pending"]; print(r[0]["ref"] if r else "")') || true
        [ -n "$ref" ] && break
        sleep 0.5
      done
      [ -n "$ref" ] || return 1
      # the agent's own page (its frame token): refused, and the request still waits
      code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "X-XBin-Frame-Token: $frame" -H 'Content-Type: application/json' \
        -d '{"grant":"once"}' "$url/api/xbin/delegate/requests/$ref/approve")
      [ "$code" = 403 ] || { echo "the page's credential approving: $code" >&2; return 1; }
      grep -Eq '"state": ?"pending"' <<<"$(as_e2e GET "/api/xbin/delegate/requests/$ref")" || return 1
      # the person's own session: approved, and the agent's backend makes the call
      as_e2e POST "/api/xbin/delegate/requests/$ref/approve" '{"grant":"once"}' >/dev/null || return 1
      for i in $(seq 1 60); do
        grep -q 'note="smoke"' <<<"$(api GET /api/apps/note/seen)" && break
        sleep 0.5
      done
      grep -q 'note="smoke".*agent=xbin/wsagent' <<<"$(api GET /api/apps/note/seen)" || return 1
      as_page DELETE "/api/xbin/wsagent/ws/sessions/$run" >/dev/null 2>&1 || true
    }
    what="a scripted turn files a request; the agent page's credential can't approve it (403), the person's session does, and the note changes"
    check grant_is_the_persons
  else
    echo "skip the workspace agent — not set up (XBIN_E2E_WSAGENT=1)"
  fi
  sid=$(api POST /api/xbin/term/sessions '{"cwd":"apps/welcome","kind":"agent","provider":"fake"}' |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
  # the session starts, then takes one prompt
  for _ in $(seq 1 40); do api POST "/api/xbin/term/sessions/$sid/prompt" '{"text":"hello from the smoke test"}' >/dev/null 2>&1 && break; sleep 0.5; done
  got=""
  for _ in $(seq 1 40); do
    got=$(api GET "/api/xbin/term/sessions/$sid/events" 2>/dev/null || true)
    case $got in *"echo: hello from the smoke test"*) break ;; esac
    sleep 0.5
  done
  what="an agent session on apps/welcome answers (echo: …)"
  case $got in *"echo: hello from the smoke test"*) check true ;; *) check false ;; esac
  api DELETE "/api/xbin/term/sessions/$sid" >/dev/null 2>&1 || true
  # The terminal test's command, typed into a shell on apps/welcome over
  # /ws/term: the title it sets must come back (node's WebSocket).
  what="a terminal on apps/welcome runs the UI test's command (its OSC title comes back)"
  if command -v node >/dev/null 2>&1; then
    check node --input-type=module -e "$term_check" "$url" "$(token)"
  else
    echo "skip $what — no node"
  fi
  exit "$fail"
  ;;
*)
  sed -n '2,/^set -euo/p' "$0" | sed '$d; s/^# \{0,1\}//'
  exit 2
  ;;
esac
