#!/usr/bin/env bash
# hack/check-sh.sh — shellcheck every shell script in the repo at warning
# level (make shellcheck). Uses a local shellcheck when present, else the
# pinned upstream container image (docker/podman), else says so and passes:
# CI installs shellcheck, so a dev box without it is never the last line.
#
#   hack/check-sh.sh            # all scripts
#   hack/check-sh.sh file…      # just these
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"

SC_VERSION=v0.10.0
SC_IMAGE="docker.io/koalaman/shellcheck:$SC_VERSION"

if [ $# -gt 0 ]; then
  files=("$@")
else
  files=(deploy/*.sh hack/*.sh hack/demo/*.sh hack/demo/*/*.sh hack/ui-harness/*.sh hack/ui-harness/fakebin/* .githooks/* website/install.sh native/ios/scripts/*.sh)
fi

# The scripts in contiguous runs of about equal size (lines), one shellcheck
# per run, all at once — up to a run per thread natively, 16 containers —
# and their output in the scripts' order, as one shellcheck would print it.
check_runs() { # max-runs, then the command before the files
  local max=$1; shift
  local total=0 f n
  local -a lines=()
  for f in "${files[@]}"; do n=$(wc -l <"$f"); lines+=("$n"); total=$((total + n)); done
  local per=$(( (total + max - 1) / max )) acc=0 i=0 k=0
  local -a runs=() pids=()
  for i in "${!files[@]}"; do
    runs[k]+="${files[i]}"$'\n'
    acc=$((acc + lines[i]))
    if [ "$acc" -ge "$per" ]; then acc=0; k=$((k + 1)); fi
  done
  local out
  out=$(mktemp -d "${TMPDIR:-/tmp}/check-sh.XXXXXX")
  for k in "${!runs[@]}"; do
    local -a these=()
    while IFS= read -r f; do these+=("$f"); done <<<"${runs[k]%$'\n'}"
    "$@" "${these[@]}" >"$out/$k" 2>&1 &
    pids[k]=$!
  done
  local rc=0
  for k in "${!runs[@]}"; do
    wait "${pids[k]}" || rc=1
    cat "$out/$k"
  done
  rm -rf "$out"
  return $rc
}

threads=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)
if command -v shellcheck >/dev/null; then
  echo "shellcheck ($(shellcheck --version | sed -n 's/^version: //p')): ${#files[*]} scripts"
  check_runs "$threads" shellcheck -S warning -x
  exit
fi

engine=""
for e in podman docker; do
  if command -v "$e" >/dev/null; then engine=$e; break; fi
done
if [ -z "$engine" ]; then
  echo "shellcheck: SKIPPED — no shellcheck binary and no container engine (apt install shellcheck)" >&2
  exit 0
fi
echo "shellcheck ($SC_IMAGE via $engine): ${#files[*]} scripts"
# --network none: a container on the default bridge adds an interface to the
# host, and every browser on the machine (js-test's Chromium, beside this in
# make check) then fails its in-flight loads with ERR_NETWORK_CHANGED
check_runs "$((threads < 16 ? threads : 16))" "$engine" run --rm --network none -v "$repo:/mnt:ro" -w /mnt "$SC_IMAGE" -S warning -x
