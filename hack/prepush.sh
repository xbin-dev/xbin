#!/usr/bin/env bash
# hack/prepush.sh — everything a push needs, on the commit this checkout
# holds, as a graph (make prepush; docs/maintenance.md → "Before a push").
#
# The set is the table below: each step's name, what it needs, its command
# and what it is there to catch. A small scheduler starts every step whose
# needs are free, in the table's order, and the next as each one ends:
#
#   quiet         the step asserts wall-clock budgets (integration's latency
#                 tests, the UI harness's alone phase): never two at once,
#                 and only steps marked beside-quiet run beside one
#   beside-quiet  measured beside the quiet steps without moving their
#                 budgets (docs/maintenance.md → "Before a push" has the
#                 numbers); a step without it never overlaps a quiet one
#   pair          a pinned pair of CPUs of its own (taskset): the first
#                 threads of two physical cores from the bottom of the
#                 machine, their hyperthread siblings kept idle; every other
#                 step runs on the CPUs left (taskset too), so a two-core
#                 step has its two cores to itself, as in a serial run
#   <word>        a named exclusion: steps that name the same word never
#                 overlap (a fixed build directory, a port)
#
# A step runs in a session of its own (setsid), stdin from /dev/null, its
# output in <logs>/<name>.log, with $STEP_DIR (<logs>/<name>/) for logs of its
# own; what it leaves running when it ends is listed (<logs>/<name>.left),
# stopped and said. A step that stands still (nothing in its log and no CPU
# time for PREPUSH_STUCK seconds) hangs: its processes are listed
# (<logs>/<name>.stuck) and it is stopped, so it fails by name instead of
# holding what waits for it for good. Every step runs even after one failed;
# the exit status is 1 when any failed, 2 when the run was refused, 130 when
# interrupted. A line as each step starts and ends,
# then a table by end time with the wall time and the sum of the steps' times
# (what they took one after another), and <logs>/results.txt: `name=rc (Ns)`.
#
#   hack/prepush.sh                 # the whole set (make prepush)
#   hack/prepush.sh --list          # the table
#   hack/prepush.sh --only a,b      # these steps
#   hack/prepush.sh --serial        # one after another (to compare; a small machine)
#   hack/prepush.sh --failed FILE   # only what failed in FILE (a results.txt): for
#                                   # AFTER A FIX, never as a retry — a step that fails
#                                   # once and passes on a rerun is not green; find why
#   hack/prepush.sh --dirty         # a tree with changes (refused otherwise)
#
# The machine's facts come from the environment, else from .dev.mk (what
# hack/dev-setup.sh wrote for make), else these defaults:
#   XBIN_TEST_ROOTFS   the rootfs of integration and of the harness's isolated
#                      instances (the repo's .rootfs)
#   PLAYWRIGHT_DIR     Playwright for the agent template's scripts and the harness
#   HARNESS_PORTS, HARNESS_ROOT   the harness's port range and scratch (its own)
#   XBIN_SCRATCH       make check's and make test's scratch (their own choice)
#   DOCKER, DOCKER_CONFIG   the engine of the docker steps (docker), which run it
#                      through hack/docker-hostnet.sh: their builds on the host's
#                      network, never on docker's bridge, whose new interface
#                      breaks every running Chromium (hack/check-sh.sh)
#   PREPUSH_GO_MIN     the oldest Go the tree supports (go + go.mod's go line)
#   PREPUSH_GO_TILES   the oldest Go the builtin tiles and templates promise a
#                      builder (go + the highest go line of their go.mod.tile)
#   PREPUSH_GO_VULN    the Go vulncheck judges the standard library on: the one
#                      that builds the release (default: the go on PATH)
#   PREPUSH_PAIRS      reserved CPU pairs (one per two-core step, at most one per
#                      16 cores; --serial: one)
#   PREPUSH_LOGS       the logs (~/.cache/xbin-dev/prepush/<commit>-<time>)
#   PREPUSH_STUCK      after how long without a sign of life a step is stopped (1200 s)
# Linux, bash 5.1 or later (wait -n -p), util-linux's taskset and setsid.
set -uo pipefail

die() { echo "prepush: $*" >&2; exit 2; }
if ((BASH_VERSINFO[0] < 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] < 1))); then
  die "needs bash 5.1 or later (wait -n -p); this is $BASH_VERSION"
fi

repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo" || exit 2

# The set. Not here though the hand-run list before this script had them,
# each a duplicate: js-test and native-check (make check runs both as its
# guards, `make js-test` / `make native-check`), app-stubcheck (make
# swift-stubcheck runs native/tools/app-stubcheck/run.sh, the same command),
# uitest-stubcheck (ci-local-check.sh runs native/tools/uitest-stubcheck/
# run.sh), and a plain `go test ./...` and `cd sdk && go test ./...` on the
# oldest Go: test_gomin runs the same packages on it (make test: ./...,
# ./sdk/..., relay, the MCP example; -count=1, go test's vet on), and
# kdf_gomin the two packages whose production-KDF test files make test's
# build tag leaves out — the only files the tag selects
# (hack/check/cheapkdf_test.go). Where the go on PATH is go.mod's, check and
# the two-core steps have run both already, and these two say so (on_gomin).
# The plain `go test ./...` on a pinned pair
# runs as two halves on two pairs (twocore_go1, twocore_go2), and
# internal/broker as two more (twocore_broker1, twocore_broker2): each package
# still on two cores beside at most one other, as `go test -p 2` on two
# CPUs runs them, but a pair runs ~1.5× slower while the rest of the chip is
# busy (its power budget), and whole it would set the wall. Named
# exclusions, from what runs A and B (docs/maintenance.md) showed: heavy —
# the steps that size themselves to every CPU they are given (make check,
# make test, tile-check, the agent template's page, the Swift tests,
# vulncheck) and the harness: one at a time, so a step's timed tests never
# meet another's whole-machine load (stacked, the agent template's job tests
# missed a 400 ms wait for a 200 ms command, make check's push test read its
# key check before it was recorded); integration (its own token pool and
# process cap) runs beside them; build — the compile-only steps (the stub
# check, the docker steps): one at a time, BuildKit's processes being
# dockerd's, not ours to pin, so they land on the pairs too. A command never
# contains a `|`.
steps_table() {
  if [ -n "${PREPUSH_TABLE:-}" ]; then cat "$PREPUSH_TABLE"; return; fi
  cat <<'EOF'
# name          | needs              | command                                                                                                   | catches
integration     | quiet              | need "$XBIN_TEST_ROOTFS/bin/sh" && make integration XBIN_TEST_ROOTFS="$XBIN_TEST_ROOTFS" LOGS="$STEP_DIR" | the end-to-end suites over real sandboxes, isolated xbinds and VMs; the latency budgets (its alone tests)
harness         | quiet heavy        | hack/ui-harness/run.sh --all                                                                              | every UI pass in Chromium against real instances; the alone phase's budgets
twocore_go1     | pair beside-quiet  | go test -count=1 $(pkgshare 1 2)                                                                          | races and timing that only show on two cores; every package on the production Argon2 (half of them)
twocore_go2     | pair beside-quiet  | go test -count=1 $(pkgshare 2 2)                                                                          | the same, the other half
twocore_broker1 | pair beside-quiet  | testshare 1 2 ./internal/broker                                                                           | the same for internal/broker, by far the longest (half of its tests)
twocore_broker2 | pair beside-quiet  | testshare 2 2 ./internal/broker                                                                           | the same, the other half
twocore_tiles   | pair beside-quiet  | TILE_TEST_FLAGS=-count=1 hack/tile-check.sh                                                               | the same for the builtin tiles' and the agent template's backends, one process each
twocore_agentui | pair beside-quiet  | make agent-ui-check PLAYWRIGHT_DIR="$PLAYWRIGHT_DIR"                                                      | the builtin templates' pages on two cores, as CI's runners have
twocore_sdk     | pair beside-quiet  | cd sdk && go test ./... -count=1                                                                          | the sdk on two cores
test_gomin      | beside-quiet heavy | on_gomin make test TESTFLAGS=-count=1                                                                     | the unit tests, sdk, relay and MCP example on the oldest Go go.mod allows
kdf_gomin       | beside-quiet       | on_gomin go test -count=1 ./internal/users/ ./internal/vault/                                             | the production Argon2 parameters' known answers, which make test's build leaves out
check           | beside-quiet heavy | GOFLAGS="${GOFLAGS:+$GOFLAGS }-count=1" make check                                                        | the definition of done: every guard (js-test and native-check among them) and the unit tests
cilocal         | beside-quiet       | need swift && native/ios/scripts/ci-local-check.sh                                                        | the iOS CI's workflows and scripts (its dry tests), the UI tests against the XCUITest stubs
tileall         | beside-quiet heavy | hack/tile-check.sh                                                                                        | the builtin tiles' and the agent template's backends as a workspace builds them
tileall_gomin   | beside-quiet heavy | GOTOOLCHAIN="$PREPUSH_GO_TILES" hack/tile-check.sh                                                        | the same on the oldest Go their go lines promise a builder (a server may have it)
cargodeny       | beside-quiet build | hostnet hack/build-xbin-iroh.sh --deny                                                                    | RustSec advisories and licences of the iroh sidecar (the release's gate)
icondeny        | beside-quiet build | hostnet hack/build-xbin-icon.sh --deny                                                                    | the same for the tile icon renderer (the release's gate)
iconcheck       | beside-quiet build | hostnet make icon-check                                                                                   | the icon renderer's fmt, clippy and tests; its module rebuilt to the committed bytes
swiftstub       | beside-quiet build | need swift && make swift-stubcheck                                                                        | the app's SwiftUI/UIKit code against the SDK stubs (app-stubcheck among them)
swifttest       | beside-quiet heavy | need swift && make swift-test                                                                             | the native client's Swift packages
appcheck        | beside-quiet heavy | need swift && make app-check                                                                              | the app's UIKit-free sources: push crypto, the tunnel's Noise layer, the terminal's glue
agentui         | beside-quiet heavy | make agent-ui-check PLAYWRIGHT_DIR="$PLAYWRIGHT_DIR"                                                      | the builtin templates' pages (the agent's, coding-sandbox's) in Chromium against their stubbed backends
vulncheck       | beside-quiet heavy | with_go "$PREPUSH_GO_VULN" make vulncheck                                                                 | a known vulnerability the release's Go code reaches (the release's gate)
EOF
}

# What a step's command may call (exported into its bash).
# need <tool|path>…: fail, never skip quietly, when what the step checks with
# is missing (make swift-test and ci-local-check.sh skip without swift and
# pass; integration's sandbox tests skip without a rootfs).
need() {
  local x
  for x in "$@"; do
    case $x in
    "") echo "prepush: $PREPUSH_STEP needs a path that is not set" >&2; return 3 ;;
    */*) [ -e "$x" ] || { echo "prepush: $PREPUSH_STEP needs $x, which is missing: the step would skip what it checks" >&2; return 3; } ;;
    *) command -v "$x" >/dev/null || { echo "prepush: $PREPUSH_STEP needs $x on PATH: without it the step skips what it checks" >&2; return 3; } ;;
    esac
  done
}
# with_go <toolchain> cmd…: cmd under GOTOOLCHAIN=<toolchain>, or as it is when empty.
with_go() {
  local v=$1
  shift
  if [ -n "$v" ]; then GOTOOLCHAIN=$v "$@"; else "$@"; fi
}
# on_gomin cmd…: cmd on the oldest Go that go.mod allows; nothing where that is
# the go on PATH, on which the other steps run the same.
on_gomin() {
  if [ "$(go env GOVERSION | sed 's/-.*//')" = "$PREPUSH_GO_MIN" ]; then echo "the go on PATH is $PREPUSH_GO_MIN: check and the two-core steps run this"; return 0; fi
  GOTOOLCHAIN=$PREPUSH_GO_MIN "$@"
}
# hostnet cmd…: cmd with $DOCKER behind hack/docker-hostnet.sh (its builds on
# the host's network: no bridge interface to break a running browser).
hostnet() {
  local engine=${DOCKER:-docker}
  XBIN_DOCKER=$engine DOCKER=$PWD/hack/docker-hostnet.sh "$@"
}
# pkgshare i n: the i-th of n shares of the main module's packages (go list
# ./...), dealt round-robin in import-path order: n steps of them test every
# package once. Without internal/broker, which testshare splits by its tests:
# whole on two cores it takes nine minutes and more, and go test ends a
# package at ten.
pkgshare() { go list ./... | grep -v '/internal/broker$' | awk -v i="$1" -v n="$2" '(NR - 1) % n == i - 1'; }
# testshare i n pkg: the i-th of n shares of pkg's tests, by name, run.
testshare() {
  local all share
  all=$(go test -list . "$3") || { printf '%s\n' "$all"; return 1; }
  share=$(awk -v i="$1" -v n="$2" '/^(Test|Example|Fuzz)/ && k++ % n == i - 1 { printf "%s%s", s, $1; s = "|" }' <<<"$all")
  [ -n "$share" ] || { echo "testshare: no tests in $3"; return 1; }
  go test -count=1 -run "^($share)\$" "$3"
}
export -f need with_go on_gomin hostnet pkgshare testshare

usage() { awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; }

# --- arguments
list=0 serial=0 dirty=0 only="" failed=""
while [ $# -gt 0 ]; do
  case $1 in
  --list) list=1 ;;
  --serial) serial=1 ;;
  --dirty) dirty=1 ;;
  --only) [ $# -ge 2 ] || die "--only takes a comma-separated list of steps"; only=$2; shift ;;
  --only=*) only=${1#*=} ;;
  --failed) [ $# -ge 2 ] || die "--failed takes a results file"; failed=$2; shift ;;
  --failed=*) failed=${1#*=} ;;
  -h | --help) usage; exit 0 ;;
  *) die "unknown argument $1 (--help)" ;;
  esac
  shift
done
[ -z "$only" ] || [ -z "$failed" ] || die "--only and --failed: one or the other"

# --- the table
trim() { local s=$1; s=${s#"${s%%[![:space:]]*}"}; printf '%s' "${s%"${s##*[![:space:]]}"}"; }
names=() needs=() cmds=() whats=()
declare -A index=()
while IFS= read -r line; do
  [[ $line =~ ^[[:space:]]*(#|$) ]] && continue
  IFS='|' read -r n d c w <<<"$line"
  n=$(trim "$n") d=$(trim "${d:-}") c=$(trim "${c:-}") w=$(trim "${w:-}")
  [[ $n =~ ^[a-z0-9_]+$ ]] || die "table: step name '$n' (lower case, digits, _)"
  [ -z "${index[$n]:-}" ] || die "table: $n twice"
  [ -n "$c" ] || die "table: $n has no command"
  for x in $d; do [[ $x =~ ^[a-z0-9-]+$ ]] || die "table: $n needs '$x'"; done
  [[ " $d " != *" quiet "*" beside-quiet "* && " $d " != *" beside-quiet "*" quiet "* ]] || die "table: $n is quiet and beside-quiet"
  index[$n]=${#names[@]}
  names+=("$n") needs+=("$d") cmds+=("$c") whats+=("$w")
done < <(steps_table)
nsteps=${#names[@]}
[ "$nsteps" -gt 0 ] || die "the table is empty"
has() { [[ " ${needs[$1]} " == *" $2 "* ]]; }

if [ "$list" = 1 ]; then
  printf '%-16s %-18s %s\n' STEP NEEDS 'CATCHES / COMMAND'
  for ((i = 0; i < nsteps; i++)); do
    printf '%-16s %-18s %s\n%35s %s\n' "${names[i]}" "${needs[i]:--}" "${whats[i]}" '' "${cmds[i]}"
  done
  exit 0
fi

# --- the commit
status=$(git status --porcelain 2>/dev/null) || die "$repo is not a git checkout"
sha=$(git rev-parse HEAD) || die "no commit"
state=clean
if [ -n "$status" ]; then
  [ "$dirty" = 1 ] || { printf '%s\n' "$status" | head -20 >&2; die "the tree has changes (above): commit them, or --dirty to run on it as it is"; }
  state=dirty
fi

# --- which steps
sel=()
for ((i = 0; i < nsteps; i++)); do sel[i]=1; done
if [ -n "$only" ] || [ -n "$failed" ]; then
  for ((i = 0; i < nsteps; i++)); do sel[i]=0; done
  if [ -n "$failed" ]; then
    [ -f "$failed" ] || die "--failed $failed: no such file"
    only=$(sed -n 's/^\([a-z0-9_]*\)=\([0-9]*\) .*/\1 \2/p' "$failed" | awk '$2 != 0 { print $1 }' | paste -sd, -)
    [ -n "$only" ] || { echo "prepush: nothing failed in $failed"; exit 0; }
    was=$(sed -n 's/^# commit \([0-9a-f]*\) \([a-z]*\).*/\1 \2/p' "$failed" | head -1)
    if [ "$was" = "$sha clean" ] && [ "$state" = clean ]; then
      die "$failed was this same commit, unchanged: --failed is for after a fix, and running again what failed with nothing changed is a retry (a step that passes then is not green: find why). A fix outside the tree (the machine): --only <steps>"
    fi
    echo "prepush: running again what failed in $failed ($only) — after a fix, never as a retry"
  fi
  IFS=, read -ra want <<<"$only"
  for n in "${want[@]}"; do
    n=$(trim "$n")
    [ -n "$n" ] || continue
    [ -n "${index[$n]:-}" ] || die "no step $n (--list)"
    j=${index[$n]}
    sel[j]=1
  done
fi
nsel=0 npairsteps=0
for ((i = 0; i < nsteps; i++)); do
  [ "${sel[i]}" = 1 ] || continue
  nsel=$((nsel + 1))
  if has "$i" pair; then npairsteps=$((npairsteps + 1)); fi
done
[ "$nsel" -gt 0 ] || die "no step to run"

# --- the machine's facts: the environment, else .dev.mk, else defaults
if [ -f "$repo/.dev.mk" ]; then
  while IFS= read -r line; do
    [[ $line =~ ^export[[:space:]]+([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*:=[[:space:]]*(.*)$ ]] || continue
    k=${BASH_REMATCH[1]} v=${BASH_REMATCH[2]}
    if [ "$k" = PATH ]; then
      v=${v//\$(PATH)/}
      v=${v%:}
      case ":$PATH:" in *":$v:"*) ;; *) PATH="$v:$PATH" ;; esac
      export PATH
    elif [ -z "${!k+x}" ]; then
      export "$k=$v"
    fi
  done <"$repo/.dev.mk"
fi
export XBIN_TEST_ROOTFS=${XBIN_TEST_ROOTFS:-$repo/.rootfs}
export PLAYWRIGHT_DIR=${PLAYWRIGHT_DIR:-}
goline() { sed -n 's/^go[[:space:]][[:space:]]*\([0-9][0-9.]*\).*/\1/p' "$@" 2>/dev/null | sort -V | tail -1; }
export PREPUSH_GO_MIN=${PREPUSH_GO_MIN:-go$(goline go.mod)}
export PREPUSH_GO_TILES=${PREPUSH_GO_TILES:-go$(goline builtin-tiles/*/go.mod.tile builtin-templates/*/go.mod.tile)}
export PREPUSH_GO_VULN=${PREPUSH_GO_VULN:-}
logs=${PREPUSH_LOGS:-${XDG_CACHE_HOME:-$HOME/.cache}/xbin-dev/prepush/${sha:0:9}-$(date +%Y%m%d-%H%M%S)}
mkdir -p "$logs" || die "cannot make $logs"
logs=$(cd "$logs" && pwd)

# --- CPUs: the pairs for the two-core steps and the rest for everything else
expand() { # "0-3,8" → one number a line
  local IFS=, p c
  for p in $1; do
    if [[ $p == *-* ]]; then for ((c = ${p%-*}; c <= ${p#*-}; c++)); do echo "$c"; done
    elif [ -n "$p" ]; then echo "$p"; fi
  done
}
compress() { # numbers (sorted) → "0-3,8"
  awk 'NR == 1 { a = b = $1; next } $1 == b + 1 { b = $1; next }
       { printf "%s%s,", a, (a == b ? "" : "-" b); a = b = $1 }
       END { if (NR) printf "%s%s", a, (a == b ? "" : "-" b) }'
}
allowed_list=${PREPUSH_CPUS:-$(sed -n 's/^Cpus_allowed_list:[[:space:]]*//p' /proc/self/status)}
mapfile -t allowed < <(expand "$allowed_list" | sort -n)
[ "${#allowed[@]}" -gt 0 ] || die "no CPUs (Cpus_allowed_list)"
sys=${PREPUSH_SYS:-/sys}
declare -A seen=()
core_first=() core_threads=()
for c in "${allowed[@]}"; do
  [ -z "${seen[$c]:-}" ] || continue
  sib=$(cat "$sys/devices/system/cpu/cpu$c/topology/thread_siblings_list" 2>/dev/null) || sib=$c
  t=$(expand "$sib" | tr '\n' ' ')
  for x in $t; do seen[$x]=1; done
  core_first+=("$c") core_threads+=("$t")
done
ncores=${#core_first[@]}
pairs=()
rest=""
if [ "$npairsteps" -gt 0 ]; then
  if [ "$serial" = 1 ]; then np=1
  else
    np=${PREPUSH_PAIRS:-$((ncores / 16))}
    [ "$np" -ge 1 ] || np=1
    [ "$np" -le "$npairsteps" ] || np=$npairsteps
  fi
  [ $((2 * np)) -le "$ncores" ] || die "$ncores cores: too few for $np pinned pair(s); --serial, or PREPUSH_PAIRS=…"
  declare -A reserved=() paired=()
  for ((k = 0; k < np; k++)); do
    pairs+=("${core_first[2 * k]},${core_first[2 * k + 1]}")
    paired[${core_first[2 * k]}]=1 paired[${core_first[2 * k + 1]}]=1
    for x in ${core_threads[2 * k]} ${core_threads[2 * k + 1]}; do reserved[$x]=1; done
  done
  if [ "$serial" = 0 ]; then
    rest=$(for c in "${allowed[@]}"; do [ -n "${reserved[$c]:-}" ] || echo "$c"; done | compress)
    [ "$(expand "$rest" | wc -l)" -ge 2 ] || die "$ncores cores: too few to keep ${#pairs[@]} pair(s) apart from the rest; --serial, or PREPUSH_PAIRS=…"
    idle=$(for c in "${!reserved[@]}"; do [ -n "${paired[$c]:-}" ] || echo "$c"; done | sort -n | compress)
  fi
fi
command -v setsid >/dev/null || die "needs setsid (util-linux)"
[ -z "$rest" ] && [ "${#pairs[@]}" -eq 0 ] || command -v taskset >/dev/null || die "needs taskset (util-linux)"

mode=graph
[ "$serial" = 0 ] || mode=serial
echo "prepush: $sha ($state) on $(git rev-parse --abbrev-ref HEAD): $nsel step(s), $mode"
echo "  logs       $logs"
if [ "${#pairs[@]}" -gt 0 ]; then
  if [ "$serial" = 1 ]; then echo "  CPUs       ${#allowed[@]}: the two-core steps on ${pairs[0]}, the rest on all of them, one at a time"
  else echo "  CPUs       ${#allowed[@]}: two-core pairs ${pairs[*]} (their siblings ${idle:-none} idle), every other step on $rest"; fi
else echo "  CPUs       ${#allowed[@]}"; fi
echo "  rootfs     XBIN_TEST_ROOTFS=$XBIN_TEST_ROOTFS"
echo "  harness    HARNESS_PORTS=${HARNESS_PORTS:-(its default)} HARNESS_ROOT=${HARNESS_ROOT:-(its default)}"
echo "  browser    PLAYWRIGHT_DIR=${PLAYWRIGHT_DIR:-(unset)}"
echo "  docker     DOCKER=${DOCKER:-docker}${DOCKER_CONFIG:+ DOCKER_CONFIG=$DOCKER_CONFIG}, its builds on the host's network (hack/docker-hostnet.sh)"
echo "  go         $(GOTOOLCHAIN=${GOTOOLCHAIN:-local} go env GOVERSION 2>/dev/null || echo '(no go)'); oldest supported $PREPUSH_GO_MIN, the tiles' $PREPUSH_GO_TILES; vulncheck on ${PREPUSH_GO_VULN:-the go on PATH}"

# --- the run
res="$logs/results.txt"
printf '# commit %s %s, %s, %s\n' "$sha" "$state" "$(date -Is)" "$mode" >"$res"
now() { NOW=${EPOCHREALTIME//[!0-9]/}; NOW=$((NOW / 1000)); }
now
t_start=$NOW
st=() pid=() t0=() t1=() rc=() note=() pair_of=()
declare -A pid2i=()
pair_busy=()
for ((k = 0; k < ${#pairs[@]}; k++)); do pair_busy[k]=""; done
for ((i = 0; i < nsteps; i++)); do st[i]=pending note[i]=""; done
running=0 finished=0 interrupted=0
say() { now; printf '[%s %+6ds] %s\n' "$(date +%T)" $(((NOW - t_start) / 1000)) "$*"; }

free_pair() { local k; for ((k = 0; k < ${#pairs[@]}; k++)); do [ -n "${pair_busy[k]}" ] || { echo "$k"; return 0; }; done; return 1; }
can_start() {
  local i=$1 j x
  [ "$serial" = 0 ] || { [ "$running" = 0 ]; return; }
  for ((j = 0; j < nsteps; j++)); do
    [ "${st[j]}" = running ] || continue
    if has "$i" quiet; then
      if has "$j" quiet || ! has "$j" beside-quiet; then return 1; fi
    elif ! has "$i" beside-quiet && has "$j" quiet; then return 1; fi
    for x in ${needs[i]}; do
      case $x in quiet | beside-quiet | pair) continue ;; esac
      if has "$j" "$x"; then return 1; fi
    done
  done
  if has "$i" pair; then free_pair >/dev/null || return 1; fi
  return 0
}
start() {
  local i=$1 n=${names[$1]} c="" k
  if has "$i" pair; then
    k=$(free_pair)
    pair_busy[k]=$i pair_of[i]=$k c=${pairs[k]}
  elif [ "$serial" = 0 ]; then c=$rest
  fi
  mkdir -p "$logs/$n"
  now
  t0[i]=$NOW st[i]=running
  (
    export PREPUSH_STEP=$n STEP_DIR="$logs/$n" PREPUSH_STEP_CPUS=$c
    unset MAKEFLAGS MFLAGS MAKELEVEL MAKEOVERRIDES
    printf '# prepush %s: %s\n# CPUs: %s; started %s\n' "$n" "${cmds[i]}" "${c:-all}" "$(date -Is)"
    if [ -n "$c" ]; then exec setsid taskset -c "$c" bash -c "${cmds[i]}"; fi
    exec setsid bash -c "${cmds[i]}"
  ) >"$logs/$n.log" 2>&1 </dev/null &
  pid[i]=$!
  pid2i[$!]=$i
  running=$((running + 1))
  say "start $(printf '%-16s' "$n") ${needs[i]:+(${needs[i]}) }${c:+on CPUs $c}"
}
finish() {
  local i=$1 code=$2 n=${names[$1]}
  now
  [ -z "${sig[i]:-}" ] || [ "$code" != 0 ] || code=124 # stopped for standing still, whatever it made of that
  t1[i]=$NOW rc[i]=$code st[i]=ended
  running=$((running - 1)) finished=$((finished + 1))
  [ -z "${pair_of[i]:-}" ] || pair_busy[pair_of[i]]=""
  # the step's session: whatever it left running goes now — listed first
  # (<logs>/<name>.left: pid, parent, state, age, command), so a leftover
  # has a name to find it by
  if kill -0 -- "-${pid[i]}" 2>/dev/null; then
    ps -eo pid=,ppid=,pgid=,stat=,etime=,args= 2>/dev/null | awk -v g="${pid[i]}" '$3 == g' >"$logs/$n.left" || true
    kill -TERM -- "-${pid[i]}" 2>/dev/null
    note[i]="${note[i]:+${note[i]}; }left processes running (stopped)"
  fi
  local secs=$(((t1[i] - t0[i] + 500) / 1000)) word=ok why=""
  [ "$code" = 0 ] || word=FAIL why=" exit $code: $logs/$n.log"
  printf '%s=%s (%ss)\n' "$n" "$code" "$secs" >>"$res"
  say "$(printf '%-5s %-16s %5ss' "$word" "$n" "$secs")$why${note[i]:+ — ${note[i]}}"
}
# look: which running step has given no sign of life since it was last looked
# at — its log's size, its session's processes and their CPU seconds — for
# $stuck seconds. A test that waits for what never comes looks like that: a
# Swift one stood for 80 minutes, with the harness waiting behind it.
stuck=${PREPUSH_STUCK:-1200}
tick=$((stuck / 20))
((tick >= 1)) || tick=1
((tick <= 60)) || tick=60
life=() since=() sig=()
look() {
  local i n l
  now
  for ((i = 0; i < nsteps; i++)); do
    [ "${st[i]}" = running ] || continue
    n=${names[i]}
    if [ -n "${sig[i]:-}" ]; then kill -KILL -- "-${pid[i]}" 2>/dev/null; continue; fi # told to stop a look ago
    l="$(stat -c %s "$logs/$n.log" 2>/dev/null) $(ps -s "${pid[i]}" -o pid=,cputimes= 2>/dev/null | cksum)"
    if [ "$l" != "${life[i]:-}" ]; then life[i]=$l since[i]=$NOW; continue; fi
    [ $((NOW - since[i])) -ge $((stuck * 1000)) ] || continue
    ps -s "${pid[i]}" -Lo pid,lwp,ppid,stat,etime,cputime,wchan:24,args >>"$logs/$n.stuck" 2>/dev/null
    say "stuck $(printf '%-16s' "$n") no output and no CPU time for ${stuck}s: stopped; what it was doing: $logs/$n.log, its processes: $logs/$n.stuck"
    note[i]="stood still for ${stuck}s (stopped)" sig[i]=TERM
    kill -TERM -- "-${pid[i]}" 2>/dev/null
  done
}
stop_all() {
  trap '' INT TERM HUP
  interrupted=1
  echo "prepush: interrupted — stopping the running steps" >&2
  local i
  for ((i = 0; i < nsteps; i++)); do
    [ "${st[i]}" = running ] && kill -TERM -- "-${pid[i]}" 2>/dev/null
  done
}
trap stop_all INT TERM HUP

ticker=""
while [ "$finished" -lt "$nsel" ]; do
  if [ "$interrupted" = 0 ]; then
    for ((i = 0; i < nsteps; i++)); do
      [ "${sel[i]}" = 1 ] && [ "${st[i]}" = pending ] || continue
      can_start "$i" && start "$i"
    done
  fi
  if [ "$running" = 0 ]; then
    [ "$interrupted" = 1 ] && break
    die "nothing can start: the table's needs can never be met (a pair step with no pairs?)"
  fi
  if [ -z "$ticker" ]; then sleep "$tick" & ticker=$!; fi
  wpid=""
  wait -n -p wpid
  code=$?
  if [ "${wpid:-}" = "$ticker" ]; then ticker=""; look; continue; fi
  [ -n "${wpid:-}" ] && [ -n "${pid2i[$wpid]:-}" ] || continue # a signal, not a step
  finish "${pid2i[$wpid]}" "$code"
done

[ -z "$ticker" ] || kill "$ticker" 2>/dev/null

# --- the table, by end time
now
wall=$(((NOW - t_start + 500) / 1000))
sum=0 failed_steps=()
echo
printf '%-16s %-18s %7s %7s %7s  %s\n' STEP NEEDS START END TIME RESULT
for i in $(for ((j = 0; j < nsteps; j++)); do [ "${st[j]}" = ended ] && echo "${t1[j]} $j"; done | sort -n | awk '{ print $2 }'); do
  secs=$(((t1[i] - t0[i] + 500) / 1000))
  sum=$((sum + secs))
  r=ok
  if [ "${rc[i]}" != 0 ]; then r="FAIL (exit ${rc[i]})"; failed_steps+=("${names[i]}"); fi
  printf '%-16s %-18s %6ss %6ss %6ss  %s\n' "${names[i]}" "${needs[i]:--}" $(((t0[i] - t_start) / 1000)) $(((t1[i] - t_start + 500) / 1000)) "$secs" "$r${note[i]:+; ${note[i]}}"
done
notrun=()
for ((i = 0; i < nsteps; i++)); do
  if [ "${sel[i]}" = 1 ] && [ "${st[i]}" != ended ]; then notrun+=("${names[i]}"); fi
done
echo
ratio=$(awk -v s="$sum" -v w="$wall" 'BEGIN { printf "%.1f", (w > 0 ? s / w : 0) }')
echo "wall ${wall}s; the steps took ${sum}s one after another (${ratio}× in this run)"
printf '# wall %ss, sum %ss\n' "$wall" "$sum" >>"$res"
after=$(git status --porcelain 2>/dev/null)
[ "$after" = "$status" ] || { echo "prepush: the tree changed during the run (now):"; printf '%s\n' "$after" | sed 's/^/  /'; }
for ((i = 0; i < nsteps; i++)); do rmdir "$logs/${names[i]}" 2>/dev/null; done # a step's own log directory, when it wrote none
echo "logs: $logs (results.txt)"
if [ "$interrupted" = 1 ]; then echo "prepush: INTERRUPTED; not run: ${notrun[*]:-none}"; exit 130; fi
if [ "${#failed_steps[@]}" -gt 0 ]; then echo "prepush: FAILED: ${failed_steps[*]}"; exit 1; fi
echo "prepush: green ($sha, $state)"
