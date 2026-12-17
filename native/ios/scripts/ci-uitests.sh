#!/usr/bin/env bash
# native/ios/scripts/ci-uitests.sh — the XCUITest target XbinUITests
# (native/ios/UITests: the app end to end on a simulator against a real
# xbind). Always builds it for testing — the ios.yml app job stops there,
# since a hosted runner has no xbind to talk to; with XBIN_E2E_URL set it
# also runs it (mac-remote.sh e2e, over an ssh tunnel to a harness xbind).
#
#   ci-uitests.sh "<destination>"     e.g. "$(pick-sim.sh)"
#
#   XBIN_E2E_URL, XBIN_E2E_USER, XBIN_E2E_PASSWORD  the xbind, as the
#                         simulator reaches it, and an admin account on it
#                         (the tests sign in through the app's Log in, as a
#                         person does); handed to the tests as
#                         TEST_RUNNER_XBIN_E2E_* (unset → the run is
#                         skipped; the tests themselves skip without them)
#   TEST_RUNNER_E2E_DIR   where the tests write their screenshots (default
#                         $XBIN_CI_OUT/e2e); each is also an attachment in
#                         the result bundle
#   XBIN_E2E_ERASE=1      erase the simulator first: a clean app, no saved
#                         workspace (use a dedicated one: XBIN_SIM_ENSURE);
#                         then, after it boots (and after any boot this
#                         run does), a warm-up: it settles for
#                         XBIN_E2E_WARMUP seconds (an iPad 90, else 30; 0
#                         skips the warm-up), Settings opens once — a fresh
#                         iPad's first tap hung without it (with 30 too)
#   XBIN_E2E_TUNNEL_FORWARD=1  the app reaches the xbind through its Debug
#                         loopback forwarder, as through an app tunnel (D204)
#   XBIN_E2E_ONLY         run only these tests (-only-testing: values, space
#                         separated, e.g. XbinUITests/XbinE2ETests/test03NativeCounter)
#   XBIN_E2E_ITERATIONS=N run each selected test N times (-test-iterations):
#                         a fix for a race is shown under repetition, never by
#                         one pass alone
#   XBIN_E2E_APPLOG=<mark> the app's own log lines that contain <mark> (Debug
#                         builds' NSLog) into $XBIN_CI_OUT/app-marked.log
#   XBIN_E2E_RECORD=1     film the simulator for the whole test run (simctl io
#                         recordVideo, H.264) into $TEST_RUNNER_E2E_DIR/
#                         recording.mov, its first frame's wall-clock time in
#                         recording.start; XbinDuoRecordingTests run only then
#                         and mark their clips in clips.tsv (rec-clips.sh cuts
#                         them). XBIN_E2E_RECORD_OPEN=1: those tests also
#                         record the Duo's open layout on simulated geometry
#                         (Debug's -XbinDuoOpenGeometry); XBIN_E2E_RECORD_DISPLAY
#                         the screen to film (a closed Duo: LCD)
#   XBIN_SIGNING          none (default when only building) or adhoc
#                         (default when running: the app's Keychain needs
#                         its entitlements)
#   XBIN_UITEST_SCHEME    default XbinUITests
#
# Results in $XBIN_CI_OUT: uitests-build.log (+ .xcresult); when run,
# uitests.xcresult and uitests.log. Builds into $XBIN_CI_DERIVED/app — the
# app build's tree, so after ci-build-app.sh only the test bundle compiles.
set -euo pipefail
# shellcheck source=SCRIPTDIR/ci-lib.sh
. "$(dirname "$0")/ci-lib.sh"

dest=${1:?usage: ci-uitests.sh "<xcodebuild destination>"}
scheme=${XBIN_UITEST_SCHEME:-XbinUITests}
ios="$XBIN_REPO/native/ios"
run=0
[ -n "${XBIN_E2E_URL:-}" ] && run=1

if [ ! -f "$ios/project.yml" ]; then
  ci_notice "no native/ios/project.yml yet — UI tests skipped"
  exit 0
fi
if [ "$run" = 1 ]; then
  XBIN_SIGNING=${XBIN_SIGNING:-adhoc}
  [ -n "${XBIN_E2E_USER:-}" ] && [ -n "${XBIN_E2E_PASSWORD:-}" ] ||
    { ci_error "XBIN_E2E_URL is set but XBIN_E2E_USER or XBIN_E2E_PASSWORD is not"; exit 2; }
fi
ci_signing
ci_conditions

cd "$ios"
ci_project
schemes=$(ci_schemes -project "$proj") || true
if ! printf '%s\n' "$schemes" | grep -qxF "$scheme"; then
  ci_warn "$proj lists no scheme \"$scheme\" — project.yml should declare it (schemes.$scheme)"
fi

mkdir -p "$XBIN_CI_OUT"
common=(
  -project "$proj"
  -scheme "$scheme"
  -destination "$dest"
  -derivedDataPath "$XBIN_CI_DERIVED/app"
  -clonedSourcePackagesDirPath "$XBIN_CI_SPM"
  -skipMacroValidation
  -skipPackagePluginValidation
)

ci_metal
rm -rf "$XBIN_CI_OUT/uitests-build.xcresult"
status=0
ci_xcodebuild "$XBIN_CI_OUT/uitests-build.log" build-for-testing "${common[@]}" \
  -resultBundlePath "$XBIN_CI_OUT/uitests-build.xcresult" \
  -IDEBuildingContinueBuildingAfterErrors=YES \
  COMPILER_INDEX_STORE_ENABLE=NO \
  "${CI_SIGN[@]}" ${CI_COND[@]+"${CI_COND[@]}"} || status=$?
if [ "$status" -ne 0 ]; then
  ci_error "xcodebuild build-for-testing -scheme $scheme failed (exit $status); uitests-build.log is in the xcresult-app artifact"
  ci_summary "**UI tests:** \`$scheme\` build **failed** (exit $status)."
  exit "$status"
fi
if [ "$run" = 0 ]; then
  ci_summary "**UI tests:** \`$scheme\` built; not run (no XBIN_E2E_URL — they need an xbind, see native/AGENTS.md → Mac mini)."
  echo "built $scheme; not run: XBIN_E2E_URL is unset"
  exit 0
fi

TEST_RUNNER_E2E_DIR=${TEST_RUNNER_E2E_DIR:-$XBIN_CI_OUT/e2e}
TEST_RUNNER_XBIN_E2E_URL=$XBIN_E2E_URL
TEST_RUNNER_XBIN_E2E_USER=$XBIN_E2E_USER
TEST_RUNNER_XBIN_E2E_PASSWORD=$XBIN_E2E_PASSWORD
# 1: the app reaches the xbind through its Debug loopback forwarder (D204)
TEST_RUNNER_XBIN_E2E_TUNNEL_FORWARD=${XBIN_E2E_TUNNEL_FORWARD:-}
# 1: the xbind runs its app tunnel and relay (XbinTunnelTests, D204)
TEST_RUNNER_XBIN_E2E_TUNNEL=${XBIN_E2E_TUNNEL:-}
# …and the workspace agent's (XbinWorkspaceAgentTests, D233): the xbind has one set up.
TEST_RUNNER_XBIN_E2E_WSAGENT=${XBIN_E2E_WSAGENT:-}
# …and its push relay (D241): the app's -pushRelay, xbind's sealed pushes spooled and handed to the simulator.
TEST_RUNNER_XBIN_E2E_PUSH_RELAY=${XBIN_E2E_PUSH_RELAY:-}
# 1: this run is filmed (XbinDuoRecordingTests run; below)
TEST_RUNNER_XBIN_E2E_RECORD=${XBIN_E2E_RECORD:-}
TEST_RUNNER_XBIN_E2E_RECORD_OPEN=${XBIN_E2E_RECORD_OPEN:-}
TEST_RUNNER_XBIN_E2E_RECORD_THEMES=${XBIN_E2E_RECORD_THEMES:-}
export TEST_RUNNER_E2E_DIR TEST_RUNNER_XBIN_E2E_URL TEST_RUNNER_XBIN_E2E_USER TEST_RUNNER_XBIN_E2E_PASSWORD \
  TEST_RUNNER_XBIN_E2E_TUNNEL_FORWARD TEST_RUNNER_XBIN_E2E_TUNNEL TEST_RUNNER_XBIN_E2E_WSAGENT TEST_RUNNER_XBIN_E2E_PUSH_RELAY \
  TEST_RUNNER_XBIN_E2E_RECORD TEST_RUNNER_XBIN_E2E_RECORD_OPEN TEST_RUNNER_XBIN_E2E_RECORD_THEMES
shots=$TEST_RUNNER_E2E_DIR
rm -rf "$shots"
mkdir -p "$shots"
echo "E2E_DIR=$shots"
echo "XBIN_E2E_URL=$XBIN_E2E_URL"

if udid=$(ci_udid "$dest"); then
  # (booted already: a simulator that settled; else this run boots it)
  fresh=1
  xcrun simctl list devices 2>/dev/null | grep -F "$udid" | grep -q "(Booted)" && fresh=0
  if [ "${XBIN_E2E_ERASE:-0}" = 1 ]; then
    fresh=1
    ci_group "erase simulator $udid"
    xcrun simctl shutdown "$udid" >/dev/null 2>&1 || true
    xcrun simctl erase "$udid"
    ci_endgroup
  fi
  ci_group "boot simulator $udid"
  ci_timeout 300 xcrun simctl bootstatus "$udid" -b ||
    ci_warn "simctl bootstatus $udid failed or took over 5 min; leaving the boot to xcodebuild"
  ci_endgroup
  # an iPad's first launch after an erase takes longer to settle
  ipad=$(xcrun simctl list -j devices 2>/dev/null | python3 -c '
import json, sys
u = sys.argv[1]
for devs in json.load(sys.stdin).get("devices", {}).values():
    for d in devs:
        if d.get("udid") == u:
            print("1" if "iPad" in d.get("deviceTypeIdentifier", "") else "0")
' "$udid" 2>/dev/null || true)
  if [ "$ipad" = 1 ]; then warm=${XBIN_E2E_WARMUP:-90}; else warm=${XBIN_E2E_WARMUP:-30}; fi
  if [ "$fresh" = 1 ] && [ "$warm" -gt 0 ]; then
    # A simulator just booted (erased or not) is still setting itself up
    # after bootstatus: the first test's first tap then hung, or backboardd
    # restarted under it and took the test runner down (an iPad, 2026-10-07).
    # Let it settle and open an app once (Settings) before the tests.
    ci_group "warm up simulator $udid (${warm}s)"
    sleep "$warm"
    xcrun simctl launch "$udid" com.apple.Preferences >/dev/null 2>&1 || ci_warn "could not open Settings on $udid"
    sleep $((warm / 3))
    xcrun simctl terminate "$udid" com.apple.Preferences >/dev/null 2>&1 || true
    sleep $((warm / 6))
    ci_endgroup
  fi
fi

# An app the last run left running (XBIN_E2E_ERASE=0 keeps the simulator)
# is ended before this run installs its build: the install replaces the
# binary under the live process, whose death then raced the first test's
# launch — "Simulator device failed to launch dev.xbin.app. No such
# process" (2026-11-15, the first test of a run, once).
if [ -n "${udid:-}" ]; then xcrun simctl terminate "$udid" dev.xbin.app >/dev/null 2>&1 || true; fi

only=()
for t in ${XBIN_E2E_ONLY:-}; do only+=("-only-testing:$t"); done
case ${XBIN_E2E_ITERATIONS:-} in
  '' | 1) ;;
  *[!0-9]*) ci_error "XBIN_E2E_ITERATIONS=$XBIN_E2E_ITERATIONS: a count"; exit 2 ;;
  *) only+=(-test-iterations "$XBIN_E2E_ITERATIONS") ;;
esac
rm -rf "$XBIN_CI_OUT/uitests.xcresult"
status=0
# "${only[@]+…}": an empty array under set -u is an error in bash 3.2.
# No sysdiagnose on a failure (XBIN_E2E_DIAGNOSE=1 to get one): it takes
# the simulator up to 10 minutes and the log + screenshots say enough.
diag=never
[ "${XBIN_E2E_DIAGNOSE:-0}" = 1 ] && diag=on-failure
# XBIN_E2E_RECORD=1: the whole run on film. recordVideo says "Recording
# started" once its first frame is in; that moment, in wall-clock seconds,
# is what the tests' clip marks are measured from.
rec_pid=""
if [ "${XBIN_E2E_RECORD:-0}" = 1 ] && [ -n "${udid:-}" ]; then
  # XBIN_E2E_RECORD_DISPLAY: which screen (simctl io <udid> enumerate) — a
  # closed iPhone Duo's is "LCD" (the outer one); without it simctl picks one,
  # not always the same from boot to boot, and the inner screen stays black
  disp=()
  [ -n "${XBIN_E2E_RECORD_DISPLAY:-}" ] && disp=("--display=$XBIN_E2E_RECORD_DISPLAY")
  xcrun simctl io "$udid" recordVideo --codec=h264 ${disp[@]+"${disp[@]}"} --force "$shots/recording.mov" 2>"$shots/recording.log" &
  rec_pid=$!
  i=0
  until grep -q "Recording started" "$shots/recording.log" 2>/dev/null || [ "$i" -ge 120 ]; do sleep 0.25; i=$((i + 1)); done
  python3 -c 'import time; print("%.3f" % time.time())' >"$shots/recording.start"
  grep -q "Recording started" "$shots/recording.log" || ci_warn "recordVideo did not say it started: $(cat "$shots/recording.log")"
fi
ci_xcodebuild "$XBIN_CI_OUT/uitests.log" test-without-building "${common[@]}" \
  -resultBundlePath "$XBIN_CI_OUT/uitests.xcresult" -collect-test-diagnostics "$diag" \
  ${only[@]+"${only[@]}"} || status=$?
if [ -n "$rec_pid" ]; then
  # SIGINT ends the film; recordVideo then writes out the frames in flight
  kill -INT "$rec_pid" 2>/dev/null || true
  i=0
  while kill -0 "$rec_pid" 2>/dev/null && [ "$i" -lt 120 ]; do sleep 0.5; i=$((i + 1)); done
  if kill -0 "$rec_pid" 2>/dev/null; then
    ci_warn "recordVideo ($rec_pid) did not end in 60 s: killing it"
    kill "$rec_pid" 2>/dev/null || true
  fi
  wait "$rec_pid" 2>/dev/null || true
  echo "recording: $shots/recording.mov ($(du -h "$shots/recording.mov" 2>/dev/null | cut -f1))"
  "$(dirname "$0")/rec-clips.sh" "$shots" || ci_warn "rec-clips.sh could not cut the clips"
fi

# The app tunnel's runs: the app's own tunnel lines (Debug builds' NSLog,
# `xbin-tunnel …`), so what the tunnel did is in the results (D211).
if [ -n "${udid:-}" ] && { [ "${XBIN_E2E_TUNNEL:-0}" = 1 ] || [ "${XBIN_E2E_TUNNEL_FORWARD:-0}" = 1 ]; }; then
  xcrun simctl spawn "$udid" log show --style compact --last 30m \
    --predicate 'eventMessage CONTAINS "xbin-tunnel"' >"$XBIN_CI_OUT/tunnel.log" 2>&1 ||
    ci_warn "could not read the simulator's tunnel log"
fi

# The app's lines a run asked for (XBIN_E2E_APPLOG=<mark>): what the app did, beside the tests' own words.
if [ -n "${udid:-}" ] && [ -n "${XBIN_E2E_APPLOG:-}" ]; then
  xcrun simctl spawn "$udid" log show --style compact --last 3h \
    --predicate "process == \"Xbin\" AND eventMessage CONTAINS \"${XBIN_E2E_APPLOG//\"/}\"" >"$XBIN_CI_OUT/app-marked.log" 2>&1 ||
    ci_warn "could not read the simulator's app log"
fi

pngs=$(find "$shots" -type f -name '*.png' | wc -l | tr -d ' ')
if [ "$pngs" -eq 0 ] && [ -d "$XBIN_CI_OUT/uitests.xcresult" ]; then
  ci_group "export result-bundle attachments"
  xcrun xcresulttool export attachments --path "$XBIN_CI_OUT/uitests.xcresult" --output-path "$shots/attachments" ||
    ci_warn "xcresulttool export attachments failed"
  ci_endgroup
  pngs=$(find "$shots" -type f -name '*.png' | wc -l | tr -d ' ')
fi
ci_group "screenshots ($pngs PNG)"
(cd "$shots" && find . -type f -name '*.png' | sed 's|^\./||' | sort)
ci_endgroup
if [ "$status" -eq 0 ]; then
  ci_summary "**UI tests:** \`$scheme\` passed against $XBIN_E2E_URL — $pngs screenshots."
else
  ci_error "xcodebuild test-without-building -scheme $scheme failed (exit $status); uitests.log and uitests.xcresult are in $XBIN_CI_OUT"
  ci_summary "**UI tests:** \`$scheme\` **failed** (exit $status) — $pngs screenshots."
fi
exit "$status"
