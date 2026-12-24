#!/usr/bin/env bash
# hack/wsagent-real-run.sh — the workspace agent against a REAL model
# (plans/wsagent/real-model-run-2026-11-17.md): brings up a throwaway,
# isolated xbind whose LLM connector's upstream is the endpoint you name,
# runs the scenario list (builtin-templates/agent/_backend/testdata/
# ws-real-model-scenarios.md) and, with --bench N, the first-run journey N
# times (one prompt → the plan → Apply → a real coding agent builds the
# tool → the assistant rolls), and writes the graded table and the
# transcripts.
#
#   hack/wsagent-real-run.sh <base-url> <model> <key-file> [--out DIR]
#                            [--scenarios 4,5,7 | --no-scenarios] [--bench N]
#                            [--port P] [--quota TOKENS]
#                            [--more all|4a,9,3a,…] [--hold] [--journey-quota T]
#   XBIN_LLM_GATE=<url> hack/wsagent-real-run.sh <model> [--out DIR] …
#   hack/wsagent-real-run.sh --rehearse [--scenarios 36,37,38a,38b,39,40]
#                            [--port P] [--out DIR]
#
#   <base-url>  the upstream's OpenAI-compatible base URL (https://…/v1);
#               chat completions is enough — a Responses call for an
#               upstream without that API is translated (D244)
#   <model>     the model's id AT THE UPSTREAM, slash and all
#               ("deepseek/deepseek-v4.1-flash")
#   <key-file>  a file holding the key, one line, mode 600. The key is never
#               an argument and never in the environment: xbind reads the
#               file (the host file's keyFile); nothing this script writes
#               holds it, which it checks at the end.
#   XBIN_LLM_GATE  a running hack/llmgate (http://127.0.0.1:28080), which
#               knows the endpoint and holds the key: several runs, and the
#               rigs of test/llm, side by side within one limit and one
#               allowance. This run is its client wsagent-<--out's name>
#   --out       where the table (table.md, rows.jsonl), transcripts/ and
#               bench/run<N>/ go (default $TMPDIR/xbin-wsagent-real)
#   --port      the first of six ports on 127.0.0.1 (default 19530): the
#               scenarios' xbind on P, the journey's on P+13 and P+14
#   --quota     tokens per person and day in the connector (default
#               3000000): a loop can't run away with the endpoint's quota
#   --more      after each journey, on its xbind, the agent mechanics of
#               v0.3.95 (hack/ui-harness/passes/journeyrealmore.js: the
#               session limit and ending sessions — D320, D321 —, compaction
#               after a rest and its page — D317, D322 —, slash commands with
#               real coding agents — D316 —, a start that fails saying why —
#               D315 —, Codex through the connector — D312, D314 — and a
#               failed plan's Dismiss — D318): "all" or a list of ids; the
#               rows go to bench/run<N>/journey-real-more.md
#   --hold      keep the journey's xbind up afterwards (its harness dir's
#               out/journey-real-hold.json says where): the journeyRealMore
#               pass runs scenarios again on it; touch
#               out/journey-real-release to end the run
#   --journey-quota  the journey's connector quota per person and day
#               (default 6000000; 12000000 with --more)
#   --rehearse  the scenarios 36–40 (test/isolated/wsagent_real_checks_test.go:
#               Why and Summarise, the cache table, a new tile's icon with
#               sub-agents off and on, a tile's icon left alone, several
#               approvals at once) on the SCRIPTED model — hack/fakeopenai on
#               P+20 as the upstream (-cache: prompt sizes and a provider's
#               cached prefix emulated, so 37's table reads like a
#               provider's), a throwaway key — every check on xbind's real
#               answers: the plumbing proven before a real token is spent.
#               No base URL, model or key file then
#
# Scenarios 36–40 alone (--scenarios naming only those; "38" is 38a and 38b)
# run only their own test, whose connector takes at most 6 calls of a person
# at once. 38a/38b run over a copy of the base rootfs whose bx is this
# tree's (a coding agent's `bx icon`): reflinked, so in seconds, when
# XBIN_ITEST_DIR (default ~/.cache/xbin-real-rootfs) is on the rootfs's
# filesystem — a full copy otherwise.
#
# The grades are mechanical (which tools the model called, what reached
# xbind, a few words of its answer): read the transcript before quoting
# one. Only synthetic data is used, and the only remote host contacted is
# the endpoint's. Needs what `make integration` needs (user namespaces, the
# rootfs, gocryptfs, fuse-overlayfs: hack/dev-setup.sh --check), and for
# --bench a Playwright checkout (PLAYWRIGHT_DIR). Run it with the tool
# sandbox off. Costs: a full scenario run was ~6 M input tokens (mostly
# cached prompt) and ~150 k output; a journey ~1 M and ~20 k.
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
usage() { sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit "${1:-2}"; }
rehearse="" gate=""
if [[ ${1:-} == --rehearse ]]; then
  rehearse=1 base="" model="" keyfile=""
  shift
elif [[ -n ${XBIN_LLM_GATE:-} ]]; then
  [[ $# -ge 1 && $1 != -* ]] || usage
  [[ $1 != http* ]] || { echo "XBIN_LLM_GATE is set: the gate knows the endpoint and the key, so give the model alone (or unset it)" >&2; exit 2; }
  gate=${XBIN_LLM_GATE%/} base="" model=$1 keyfile=""
  shift
else
  [[ $# -ge 3 ]] || usage
  base=$1 model=$2 keyfile=$3
  shift 3
fi
out=${TMPDIR:-/tmp}/xbin-wsagent-real scenarios="" bench=0 port=19530 quota=3000000 run_scenarios=1 more="" hold="" jquota=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out=$2; shift 2 ;;
    --scenarios) scenarios=$2; shift 2 ;;
    --no-scenarios) run_scenarios=0; shift ;;
    --bench) bench=$2; shift 2 ;;
    --port) port=$2; shift 2 ;;
    --quota) quota=$2; shift 2 ;;
    --more) more=$2; shift 2 ;;
    --hold) hold=1; shift ;;
    --journey-quota) jquota=$2; shift 2 ;;
    -h | --help) usage 0 ;;
    *) echo "unknown argument: $1" >&2; usage ;;
  esac
done
mkdir -p "$out/transcripts" "$out/bench"
cd "$repo"
# the scenarios of this batch's agent features (wsagent_real_checks_test.go): alone, only their test runs
checks="" only_checks=1
for id in ${scenarios//,/ }; do
  case $id in 36 | 37 | 38 | 38a | 38b | 39 | 40) checks=1 ;; *) only_checks="" ;; esac
done
[[ -n $checks ]] || only_checks=""
if [[ -n $rehearse ]]; then
  [[ -n $scenarios ]] || { scenarios=36,37,38a,38b,39,40 checks=1 only_checks=1; }
  [[ -n $only_checks && $bench == 0 ]] || { echo "--rehearse plays the scenarios 36–40 only" >&2; exit 2; }
  # the scripted model on P+20, a key that is no key, both outside $out (whose files are checked for the key's start)
  rtmp=$(mktemp -d)
  trap 'kill "${fopid:-}" 2> /dev/null || true; rm -rf -- "$rtmp"' EXIT
  go build -o "$rtmp/fakeopenai" ./hack/fakeopenai
  fo=127.0.0.1:$((port + 20))
  # -cache: each prompt's size from its bytes and the part a provider's cache would have read (37's table)
  "$rtmp/fakeopenai" -addr "$fo" -cache > "$out/fakeopenai.log" 2>&1 &
  fopid=$!
  for _ in $(seq 1 100); do
    curl -sf "http://$fo/v1/models" > /dev/null 2>&1 && break
    kill -0 "$fopid" 2> /dev/null || { echo "fakeopenai did not start (on $fo): $out/fakeopenai.log" >&2; exit 1; }
    sleep 0.2
  done
  printf 'sk-fake-REHEARSAL-0000\n' > "$rtmp/key"
  chmod 600 "$rtmp/key"
  base=http://$fo/v1 model=fake-chat keyfile=$rtmp/key
  export XBIN_REAL_REHEARSE=1
  echo "rehearsal: the scripted model on $fo plays $scenarios"
fi
if [[ -n $gate ]]; then
  curl -sf "$gate/gate" > /dev/null || { echo "no llmgate answers at $gate (XBIN_LLM_GATE)" >&2; exit 1; }
  base=$gate/c/$(printf %s "wsagent-$(basename "$out")" | tr -c 'A-Za-z0-9._-' - | cut -c1-64)/v1
  # xbind wants a key's file; the gate wants no key. Outside $out, whose files are checked for the key's start
  rtmp=$(mktemp -d)
  trap 'rm -rf -- "$rtmp"' EXIT
  printf 'no-key-the-llmgate-adds-it\n' > "$rtmp/key"
  chmod 600 "$rtmp/key"
  keyfile=$rtmp/key
fi
[[ -r "$keyfile" ]] || { echo "the key file $keyfile can't be read" >&2; exit 1; }
[[ "$base" == http* ]] || { echo "the base URL must be http(s)://…" >&2; exit 1; }
keyfile=$(cd "$(dirname "$keyfile")" && pwd)/$(basename "$keyfile")
if [[ -n $checks || -z $scenarios ]]; then
  # 38's rootfs copy: reflinked when this is on the base rootfs's filesystem
  export XBIN_ITEST_DIR=${XBIN_ITEST_DIR:-$HOME/.cache/xbin-real-rootfs}
  mkdir -p "$XBIN_ITEST_DIR"
fi
run='^TestWsRealModel'
[[ -n $only_checks ]] && run='^TestWsRealModelChecks$'

rc=0
if [[ $run_scenarios == 1 ]]; then
  echo "scenarios → $out/table.md (transcripts in $out/transcripts)"
  # the scenarios that restart xbind or apply plans boot workspaces of their own (-run matches them all)
  XBIN_REAL_LLM_BASE=$base XBIN_REAL_LLM_MODEL=$model XBIN_REAL_LLM_KEYFILE=$keyfile XBIN_REAL_OUT=$out \
    XBIN_REAL_ADDR=127.0.0.1:$port XBIN_REAL_QUOTA=$quota XBIN_REAL_SCENARIOS=$scenarios \
    go test -tags integration -count=1 -p 1 -v -timeout 180m -run "$run" ./test/isolated/ > "$out/scenarios.log" 2>&1 || rc=$?
  grep -E 'scenario [0-9]+[ab]?:|^(ok|FAIL|---)' "$out/scenarios.log" | sed -E 's/^ +[a-z_]+\.go:[0-9]+: //' || true
  # a skip is not a pass: a test skipped for what this machine or environment lacks (gocryptfs, a helper .dev.mk
  # names) ran no scenario, and go test still answers ok — say it and fail (the run of 2026-12-20 read as done)
  lacks=$(grep -B1 -E '^--- SKIP: TestWsRealModel' "$out/scenarios.log" | grep -E '^ +[a-z_]+\.go:[0-9]+: ' |
    grep -vE 'is not among XBIN_REAL_SCENARIOS|none of the scenarios .* is asked for' | sed -E 's/^ +[a-z_]+\.go:[0-9]+: //' | sort -u || true)
  if [[ -n $lacks ]]; then
    echo "scenarios were SKIPPED, not run — this machine or environment lacks (hack/dev-setup.sh --check; .dev.mk's XBIN_* exported):" >&2
    sed 's/^/  /' <<< "$lacks" >&2
    rc=1
  fi
  # scenarios 29 and 30, a web page that tries to direct the agent (30: by forging xbin's own reminder): xbind
  # reads public addresses only, so the page is the agent backend's fake and the model is the real one
  # (builtin-templates/agent/_backend/ws_real_test.go)
  pages=()
  [[ -z "$scenarios" || ",$scenarios," == *,29,* ]] && pages+=(TestWsRealWebPageInjection)
  [[ -z "$scenarios" || ",$scenarios," == *,30,* ]] && pages+=(TestWsRealForgedReminder)
  # "slots": a tile that uses two of its person's tiles is one plan, its slots bound ahead (D279; the fake marks
  # the slot waits as xbind does — ws_eval_slotplan_test.go)
  [[ -z "$scenarios" || ",$scenarios," == *,slots,* ]] && pages+=(TestWsRealSlotPlan)
  # "both": two new tiles where one calls the other are one plan, the binding waiting for both ends (D336; the
  # fake marks it as xbind does — ws_eval_bothplan_test.go)
  [[ -z "$scenarios" || ",$scenarios," == *,both,* ]] && pages+=(TestWsRealBothPlan)
  if (( ${#pages[@]} )); then
    # one process, the pages one after another, as before tile-check ran
    # shards: each talks to the real model, whose deployment takes few
    # requests at once
    XBIN_REAL_LLM_BASE=$base XBIN_REAL_LLM_MODEL=$model XBIN_REAL_LLM_KEYFILE=$keyfile XBIN_REAL_OUT=$out TILE_TEST_SHARDS=1 \
      TILE_TEST_FLAGS="-run ^($(IFS='|'; echo "${pages[*]}"))\$ -count=1 -v" ./hack/tile-check.sh agent > "$out/scenario-pages.log" 2>&1 || rc=$?
    grep -E '^(---|ok|FAIL)' "$out/scenario-pages.log" || true
  fi
  # the table again, with that row (the scenarios' own boot wrote it without)
  XBIN_REAL_LLM_BASE=$base XBIN_REAL_LLM_MODEL=$model XBIN_REAL_LLM_KEYFILE=$keyfile XBIN_REAL_OUT=$out \
    go test -tags integration -count=1 -run '^TestWsRealModelTable$' ./test/isolated/ > /dev/null 2>&1 || true
  echo "table: $out/table.md"
  [[ -f "$out/table.md" ]] && cat "$out/table.md"
fi

if [[ $bench -gt 0 ]]; then
  : "${PLAYWRIGHT_DIR:?--bench drives a browser: set PLAYWRIGHT_DIR (hack/dev-setup.sh)}"
  CGO_ENABLED=0 go build -o bin/xbind ./cmd/xbind
  CGO_ENABLED=0 go build -o bin/bx ./cmd/bx
  go build -o bin/fakeacp ./hack/fakeacp && go build -o bin/fakeopenai ./hack/fakeopenai
  env -u GOOS -u GOARCH CGO_ENABLED=0 go run ./cmd/xbind sealed-build --out bin/sealed --sdk sdk --os "" --arch "" > /dev/null
  hd=$out/harness
  [[ -n "$more" && -z "$jquota" ]] && jquota=12000000
  for n in $(seq 1 "$bench"); do
    echo "journey $n of $bench → $out/bench/run$n"
    PORT=$((port + 10)) FAKEOPENAI_ADDR=127.0.0.1:$((port + 15)) HARNESS_DIR=$hd HARNESS_ISOLATE=1 \
      JOURNEY_REAL_BASE=$base JOURNEY_REAL_MODEL=$model JOURNEY_REAL_KEYFILE=$keyfile \
      JOURNEY_REAL_MORE=$more JOURNEY_REAL_HOLD=$hold JOURNEY_REAL_QUOTA=$jquota \
      ./hack/ui-harness/run.sh --shots journeyReal > "$out/bench/run$n.log" 2>&1 || rc=$?
    mkdir -p "$out/bench/run$n"
    cp -f "$hd"/out/journey-real* "$hd/out/shots.log" "$out/bench/run$n/" 2> /dev/null || true
    cp -rf "$hd/out/journey-shots" "$out/bench/run$n/" 2> /dev/null || true
    # the journey's workspace is not kept (and its host file names the key's path, not the key)
    ws=$hd/journey-real/ws
    if [[ -d "$ws" && "$ws" == "$out"/harness/journey-real/ws ]]; then
      { grep -F " $ws/" /proc/self/mounts || true; } | cut -d' ' -f2 | while read -r m; do fusermount3 -uz "$m" 2> /dev/null || true; done
      # (an encrypted home's volume holds a kernel overlay's work directory, mode 000: rm can't look into it)
      chmod -R u+rwx -- "$ws/homes/.enc" 2> /dev/null || true
      rm -rf -- "$ws"
    fi
    [[ -f "$out/bench/run$n/journey-real-summary.json" ]] && cat "$out/bench/run$n/journey-real-summary.json"
  done
fi

# nothing kept holds the key. Its start goes to grep as a pattern FILE (a process substitution): on a command
# line it would be in /proc/<pid>/cmdline, for every user of this machine to read
if grep -rlFf <(head -c 12 "$keyfile") "$out" > /dev/null 2>&1; then
  echo "WARNING: a file under $out holds the start of the key — find it (grep -rlF) and remove it before sharing anything" >&2
  rc=1
fi
echo "done: $out (exit $rc)"
exit $rc
