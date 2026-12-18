#!/usr/bin/env bash
# native/ios/scripts/mac-dry-test.sh — mac-setup.sh, mac-cleanup.sh and
# mac-remote.sh on Linux against fake Mac tools (dry-lib.sh), the Mac itself
# played by a fake ssh that runs the remote command in a scratch "home"
# here. Real rsync and git do the mirroring, so what reaches the Mac — and
# what is deleted or kept there — is checked for real. What a real Mac,
# Xcode, Homebrew or GitHub's runner do with the commands is not: only the
# Mac mini can say. Part of ci-local-check.sh.
set -euo pipefail
# shellcheck source=SCRIPTDIR/dry-lib.sh
. "$(dirname "$0")/dry-lib.sh"

# A fake ssh: log the call, then run the remote command in $FAKE_REMOTE_HOME
# (sh -c, as sshd runs it through the login shell; /bin/bash → bash for
# boxes without one). -N (a tunnel only) runs nothing; -n closes stdin.
cat >"$bin/ssh" <<'SH'
#!/bin/sh
echo "ssh $*" >>"$FAKE_LOG"
nocmd=0 nostdin=0 forward=0
while [ $# -gt 0 ]; do
  case $1 in
  -R) forward=1; shift 2 ;;
  -o | -L | -p | -i | -F | -l | -J | -E) shift 2 ;;
  -N) nocmd=1; shift ;;
  -n) nostdin=1; shift ;;
  -*) shift ;;
  *) break ;;
  esac
done
shift # the host
[ "$nocmd" = 1 ] && exit 0
cd "$FAKE_REMOTE_HOME" || exit 1
cmd=$(printf '%s' "$*" | sed 's#/bin/bash #bash #g')
if [ "$nostdin" = 1 ]; then exec sh -c "$cmd" </dev/null; fi
# FAKE_SSH_LINGER=<seconds>: a session with a forward stays up that long
# after its command returned — a forwarded connection something on the Mac
# still holds (ssh waits for those). For real: the real sleep, whatever
# sleep the run has on PATH (dry-lib.sh: FS).
if [ "$forward" = 1 ] && [ -n "${FAKE_SSH_LINGER:-}" ]; then
  rc=0
  sh -c "$cmd" || rc=$?
  "${FAKE_REAL_SLEEP:-sleep}" "$FAKE_SSH_LINGER" &
  lp=$!
  trap 'kill "$lp" 2>/dev/null; exit 143' TERM INT
  wait "$lp"
  exit "$rc"
fi
exec sh -c "$cmd"
SH
# pgrep: FAKE_PGREP=0 — every pattern matches; FAKE_PGREP_MATCH — the
# patterns containing that text do.
cat >"$bin/pgrep" <<'SH'
#!/bin/sh
[ "${FAKE_PGREP:-1}" = 0 ] && exit 0
if [ -n "${FAKE_PGREP_MATCH:-}" ]; then
  case "$*" in *"$FAKE_PGREP_MATCH"*) exit 0 ;; esac
fi
exit 1
SH
# pkill: logged, never run (mac-setup.sh restarts a LaunchDaemon's runner)
cat >"$bin/pkill" <<'SH'
#!/bin/sh
echo "pkill $*" >>"$FAKE_LOG"
exit 0
SH
# gh: the fork pull request approval setting (FAKE_GH_APPROVAL; unset: gh
# is not signed in) — never the network.
cat >"$bin/gh" <<'SH'
#!/bin/sh
echo "gh $*" >>"$FAKE_LOG"
case "$*" in
*fork-pr-contributor-approval*) [ -n "${FAKE_GH_APPROVAL:-}" ] || exit 4; echo "$FAKE_GH_APPROVAL" ;;
*) exit 1 ;;
esac
SH
chmod +x "$bin/ssh" "$bin/pgrep" "$bin/pkill" "$bin/gh"

have() { command -v "$1" >/dev/null 2>&1; }
local_env() { # a dev box, not Actions
  reset_env
  unset GITHUB_ACTIONS GITHUB_STEP_SUMMARY GITHUB_ENV GITHUB_OUTPUT GITHUB_PATH RUNNER_TEMP
}

# ---- mac-setup.sh --------------------------------------------------------
apps=$tmp/Applications
mkdir -p "$apps/Xcode_26.4.app/Contents/Developer" "$apps/Xcode_27.0.app/Contents/Developer"
xdev=$apps/Xcode_27.0.app/Contents/Developer
# The runner release, as a fake: config.sh leaves .runner (and logs whether
# the job hook was in .env by then), svc.sh install a LaunchAgent.
mkdir -p "$tmp/rt"
cat >"$tmp/rt/config.sh" <<'SH'
#!/bin/sh
n=$(grep -c '^ACTIONS_RUNNER_HOOK_JOB_STARTED=' .env 2>/dev/null) || true
echo "config.sh $* (hooked: ${n:-0})" >>"$FAKE_LOG"
echo '{"agentName":"fake"}' >.runner
SH
cat >"$tmp/rt/svc.sh" <<'SH'
#!/bin/sh
echo "svc.sh $*" >>"$FAKE_LOG"
if [ "$1" = install ]; then
  mkdir -p "$HOME/Library/LaunchAgents"
  touch "$HOME/Library/LaunchAgents/actions.runner.xbin-dev-xbin.xbin-mini.plist"
fi
[ "$1" = start ] && touch "$FAKE_STATE/launchd-actions.runner.xbin-dev-xbin.xbin-mini"
exit 0
SH
chmod +x "$tmp/rt/config.sh" "$tmp/rt/svc.sh"
tar -czf "$tmp/runner.tar.gz" -C "$tmp/rt" config.sh svc.sh
rsum=$(lib ci_sha256 <"$tmp/runner.tar.gz")

setup_env() { # a Mac with Xcode unpacked and nothing else done
  local_env
  export HOME=$tmp/mac1 FAKE_STATEFUL=1 XBIN_APPLICATIONS=$apps
  rm -rf "$HOME"
  mkdir -p "$HOME"
  cp "$td/simctl-typical.json" "$tmp/sim.json"
  export FAKE_SIMCTL_JSON=$tmp/sim.json FAKE_SDK=27.0 FAKE_XCODE_SELECT=/Library/Developer/CommandLineTools
  export FAKE_LICENSE_STATUS=69 FAKE_FIRSTLAUNCH_STATUS=69 FAKE_METAL_STATUS=1 FAKE_SLEEP=1 FAKE_AUTOLOGIN=""
  export FAKE_CURL_FILE=$tmp/runner.tar.gz XBIN_RUNNER_SHA256=$rsum
  export XBIN_LAUNCHDAEMONS=$tmp/LaunchDaemons XBIN_DAEMON_LOGS=$tmp/daemon-logs XBIN_USERS_DIR=/Users FAKE_BREW_PREFIX=$tmp/brew
  rm -rf "$XBIN_LAUNCHDAEMONS" "$XBIN_DAEMON_LOGS" "$FAKE_BREW_PREFIX"
  mkdir -p "$XBIN_LAUNCHDAEMONS"
}
realhome=$HOME

setup_env
run "$S/mac-setup.sh" --check
eq "mac-setup --check: a fresh Mac is not ready" "$rc" 1
for want in "MISSING xcode-select → an Xcode ($xdev when it names none)" "MISSING Xcode licence accepted" "MISSING Xcode first-launch packages" \
  "MISSING iOS 27.0 simulator runtime" "MISSING Metal toolchain" "MISSING brew: xcodegen" "MISSING brew: rsync" \
  "MISSING simulator xbin-e2e" "MISSING daily cleanup" "MISSING Actions runner xbin-mini"; do
  has "mac-setup --check: $want" "$out" "$want"
done
has "mac-setup --check: picks the newest Xcode*.app when xcode-select names none" "$out" "ok      Xcode ($apps/Xcode_27.0.app)"
has "mac-setup --check: warns about sleep" "$out" "warn    the Mac may sleep"
has "mac-setup --check: warns about automatic login" "$out" "warn    no automatic login"
log=$(cat "$FAKE_LOG")
hasnt "mac-setup --check: changes nothing (no sudo)" "$log" "sudo "
hasnt "mac-setup --check: …no brew install" "$log" "brew install"
hasnt "mac-setup --check: …no simulator created" "$log" "simctl create"
hasnt "mac-setup --check: …no download" "$log" "-download"

setup_env
run "$S/mac-setup.sh" --runner-token tok-registration
eq "mac-setup: sets a fresh Mac up" "$rc" 0
has "mac-setup: …ready" "$out" "mac-setup: ready."
log=$(cat "$FAKE_LOG")
has "mac-setup: selects the Xcode" "$log" "sudo xcode-select -s $xdev"
has "mac-setup: accepts the licence (for the Xcode it picked: sudo drops DEVELOPER_DIR)" "$log" "sudo env DEVELOPER_DIR=$xdev xcodebuild -license accept"
has "mac-setup: first launch" "$log" "sudo env DEVELOPER_DIR=$xdev xcodebuild -runFirstLaunch"
has "mac-setup: the iOS platform" "$log" "xcodebuild -downloadPlatform iOS"
has "mac-setup: the Metal toolchain" "$log" "xcodebuild -downloadComponent MetalToolchain"
for f in xcodegen xcbeautify rsync; do has "mac-setup: brew install $f" "$log" "brew install $f"; done
has "mac-setup: creates the xbin-e2e simulator" "$log" "xcrun simctl create xbin-e2e com.apple.CoreSimulator.SimDeviceType.iPhone-17"
has "mac-setup: loads the cleanup agent" "$log" "launchctl bootstrap gui/$(id -u) $HOME/Library/LaunchAgents/dev.xbin.ci-cleanup.plist"
has "mac-setup: downloads the pinned runner" "$log" "curl https://github.com/actions/runner/releases/download/v2.337.0/actions-runner-osx-arm64-2.337.0.tar.gz"
has "mac-setup: registers it repository-scoped, labelled xbin-mini" "$log" \
  "config.sh --unattended --url https://github.com/xbin-dev/xbin --token tok-registration --name xbin-mini --labels xbin-mini --work _work --replace"
has "mac-setup: …as a launchd service" "$log" "svc.sh install"
has "mac-setup: …started" "$log" "svc.sh start"
hasnt "mac-setup: never prints the token" "$out" "tok-registration"
eq "mac-setup: the job hooks in the runner's .env" "$(grep '^ACTIONS_RUNNER_HOOK' "$HOME/actions-runner/.env")" \
  "ACTIONS_RUNNER_HOOK_JOB_STARTED=$HOME/xbin-ci/bin/job-hook.sh
ACTIONS_RUNNER_HOOK_JOB_COMPLETED=$HOME/xbin-ci/bin/job-hook.sh"
has "mac-setup: the hook runs mac-cleanup.sh --job-hook" "$(cat "$HOME/xbin-ci/bin/job-hook.sh")" "mac-cleanup.sh --job-hook"
has "mac-setup: …for this repository only" "$(cat "$HOME/xbin-ci/bin/job-hook.sh")" "XBIN_CI_REPO=xbin-dev/xbin exec /bin/bash"
# the installed hook, as the runner starts it: this repository's ios.yml on
# a push runs; a pull request's job, a fork's, another workflow don't
setup_out=$out
# (/bin/bash → bash: a box without one, as the fake ssh does)
hook() { env GITHUB_REPOSITORY=xbin-dev/xbin "$@" bash -c "$(sed 's#/bin/bash #bash #' "$HOME/xbin-ci/bin/job-hook.sh")"; }
run hook GITHUB_EVENT_NAME=push GITHUB_WORKFLOW_REF=xbin-dev/xbin/.github/workflows/ios.yml@refs/heads/feature
eq "mac-setup's hook: ios.yml on a push runs" "$rc" 0
run hook GITHUB_EVENT_NAME=pull_request GITHUB_WORKFLOW_REF=xbin-dev/xbin/.github/workflows/x.yml@refs/pull/7/merge GITHUB_HEAD_REF=f
eq "mac-setup's hook: a pull request's workflow is refused" "$rc" 1
out=$setup_out
if [ -x "$HOME/xbin-ci/bin/job-hook.sh" ]; then ok "mac-setup: the hook is executable"; else bad "mac-setup: hook not executable"; fi
if cmp -s "$S/mac-cleanup.sh" "$HOME/xbin-ci/bin/mac-cleanup.sh"; then ok "mac-setup: installs mac-cleanup.sh"; else bad "mac-setup: mac-cleanup.sh not installed"; fi
plist=$(python3 - "$HOME/Library/LaunchAgents/dev.xbin.ci-cleanup.plist" <<'PY'
import plistlib, sys
with open(sys.argv[1], "rb") as f:
    p = plistlib.load(f)
print(p["Label"], " ".join(p["ProgramArguments"]), p["StartCalendarInterval"]["Hour"], p["StartCalendarInterval"]["Minute"])
PY
)
eq "mac-setup: the LaunchAgent is a valid plist, daily at 04:30" "$plist" \
  "dev.xbin.ci-cleanup /bin/bash $HOME/xbin-ci/bin/mac-cleanup.sh 4 30"
has "mac-setup: next step named" "$out" "gh variable set XBIN_IOS_RUNNER --body '[\"self-hosted\",\"macOS\",\"xbin-mini\"]'"
: >"$FAKE_LOG"
run "$S/mac-setup.sh"
eq "mac-setup: a second run is a no-op" "$rc" 0
log=$(cat "$FAKE_LOG")
for w in "sudo " "brew install" "simctl create" "launchctl bootstrap" "config.sh" "svc.sh" "-download"; do
  hasnt "mac-setup: …again: no $w" "$log" "$w"
done
run "$S/mac-setup.sh" --check
eq "mac-setup --check: now ready" "$rc" 0
echo "# changed" >>"$HOME/xbin-ci/bin/mac-cleanup.sh"
: >"$FAKE_LOG"
run "$S/mac-setup.sh"
has "mac-setup: a changed cleanup script is reinstalled" "$(cat "$FAKE_LOG")" "launchctl bootstrap"
hasnt "mac-setup: …without touching the runner" "$(cat "$FAKE_LOG")" "svc.sh"

setup_env
run "$S/mac-setup.sh" --no-runner
eq "mac-setup --no-runner: ready without a runner" "$rc:$(grep -c 'config.sh' "$FAKE_LOG" || true)" "0:0"
has "mac-setup --no-runner: says so" "$out" "skip    the Actions runner (--no-runner)"
setup_env
run "$S/mac-setup.sh"
eq "mac-setup: no token, not a terminal → the runner stays missing" "$rc" 1
has "mac-setup: …and says how" "$out" "no --runner-token"
setup_env
XBIN_RUNNER_SHA256=0000 run "$S/mac-setup.sh" --runner-token tok
eq "mac-setup: a runner tarball with the wrong SHA-256 is not used" "$rc:$(grep -c 'config.sh' "$FAKE_LOG" || true)" "1:0"
setup_env
printf 'tok-from-stdin\n' >"$tmp/tokfile"
rc=0
out=$("$S/mac-setup.sh" --runner-token-stdin <"$tmp/tokfile" 2>&1) || rc=$?
eq "mac-setup --runner-token-stdin" "$rc" 0
has "mac-setup: …the token from stdin registers" "$(cat "$FAKE_LOG")" "--token tok-from-stdin"
setup_env
FAKE_UNAME=Linux run "$S/mac-setup.sh" --check
eq "mac-setup: not a Mac → refuses" "$rc" 1
has "mac-setup: …says so" "$out" "this runs on the Mac"
setup_env
XBIN_APPLICATIONS=$tmp/none run "$S/mac-setup.sh" --check
eq "mac-setup: no Xcode → stops there" "$rc" 1
has "mac-setup: …and says how to get one" "$out" "install the newest Xcode release"
# A new release Xcode beside the selected one (Xcode 27.2 next to 27.0 and the
# 27.1 beta): mac-setup readies it for the scripts, which use it at once, and
# leaves xcode-select to the admin.
setup_env
unset FAKE_SDK
x2=$tmp/apps2
rm -rf "$x2"
fake_xcode "$x2/Xcode.app" 27.0 27A266a 27.0
fake_xcode "$x2/Xcode-beta.app" 27.1 27A9269 27.1
export XBIN_APPLICATIONS=$x2 FAKE_XCODE_SELECT=$x2/Xcode.app/Contents/Developer
run "$S/mac-setup.sh" --check
has "mac-setup --check: the newest release Xcode, not the beta" "$out" "ok      Xcode ($x2/Xcode.app)"
has "mac-setup --check: …xcode-select names an Xcode: fine" "$out" "ok      xcode-select → an Xcode"
fake_xcode "$x2/Xcode_27.2.app" 27.2 27B52 27.2
x2dev=$x2/Xcode_27.2.app/Contents/Developer
: >"$FAKE_LOG"
run "$S/mac-setup.sh" --no-runner
log=$(cat "$FAKE_LOG")
has "mac-setup: a new release Xcode beside the selected one is the scripts' at once" "$out" "ok      Xcode ($x2/Xcode_27.2.app)"
hasnt "mac-setup: …xcode-select left where it is" "$log" "xcode-select -s"
has "mac-setup: …and a warning says when to move it" "$out" \
  "warn    xcode-select names $x2/Xcode.app; the scripts build with $x2/Xcode_27.2.app (the newest release Xcode, or XBIN_XCODE) whatever it names — once that one has proven itself, the admin: sudo xcode-select -s $x2dev"
has "mac-setup: …its licence accepted" "$log" "sudo env DEVELOPER_DIR=$x2dev xcodebuild -license accept"
has "mac-setup: …its first launch" "$log" "sudo env DEVELOPER_DIR=$x2dev xcodebuild -runFirstLaunch"
has "mac-setup: …its simulator runtime" "$out" "ok      iOS 27.2 simulator runtime (done)"
has "mac-setup: …the Xcodes listed, the beta marked" "$out" "$x2/Xcode-beta.app, iOS SDK 27.1"
unset XBIN_APPLICATIONS FAKE_XCODE_SELECT
setup_env
FAKE_SLEEP=0 FAKE_AUTOLOGIN=ci run "$S/mac-setup.sh" --check
has "mac-setup: sleep off is fine" "$out" "ok      system sleep off"
has "mac-setup: automatic login is fine" "$out" "ok      automatic login (ci)"

# The box, as native/AGENTS.md → "Mac mini" wants it (the fakes' defaults,
# FileVault on): every line ok, and the inventory.
me=$(id -un)
setup_env
FAKE_SLEEP=0 FAKE_FILEVAULT=On run "$S/mac-setup.sh" --check
for want in "ok      system sleep off" "ok      restarts after a power loss (pmset autorestart 1)" \
  "ok      wakes for network access (pmset womp 1)" "ok      restarts after a system freeze" "ok      FileVault on" \
  "ok      no automatic login (FileVault on: unlocking the disk as ci" "info    users: admin: owner; standard: ci release dev; this is $me" \
  "ok      user ci, standard" "ok      user dev, standard (the ssh dev loop" "ok      user release, standard" "ok      Remote Login on" \
  "ok      sshd: keys only (PasswordAuthentication no, KbdInteractiveAuthentication no)" "ok      sshd: no root login" \
  "ok      sshd: AllowUsers owner ci dev release" "ok      firewall on" "ok      firewall stealth mode on" \
  "ok      Screen Sharing off" "ok      no Apple ID signed in ($me)" "ok      a display is attached" "ok      disk: 200 GB free" \
  "info    Xcode 27.0 (27A5000a) $apps/Xcode_27.0.app" "info    SDKs: iphoneos27.0 iphonesimulator27.0" "info    simulator runtimes: iOS"; do
  has "mac-setup --check, the box: $want" "$out" "$want"
done
hasnt "mac-setup --check, the box: no warning about the box" "$(printf '%s\n' "$out" | sed -n '/^--      the box/,$p' | grep '^warn' || true)" "warn"
hasnt "mac-setup --check, the box: still no sudo" "$(cat "$FAKE_LOG")" "sudo "

# …and one that is none of it: each line says what to do.
setup_env
touch "$FAKE_STATE/launchd-com.apple.screensharing"
printf 'UsePAM yes\n' >"$XBIN_SSHD_CONFIG"
rm -f "$XBIN_SSHD_CONFIG.d"/*.conf
FAKE_AUTORESTART=0 FAKE_WOMP=0 FAKE_RESTARTFREEZE=Off FAKE_REMOTELOGIN=Off FAKE_USERS="owner:501 ci:502" FAKE_ADMINS="owner ci" \
  FAKE_FW=disabled FAKE_STEALTH=off FAKE_SCREENSHARING_USERS="owner ci" FAKE_APPLE_ID=someone@example.com FAKE_DISPLAY=0 \
  FAKE_DF_AVAIL_KB=10485760 run "$S/mac-setup.sh" --check
for want in "warn    the Mac may sleep: sudo pmset -a sleep 0" "warn    stays off after a power loss: sudo pmset -a autorestart 1" \
  "warn    no wake for network access: sudo pmset -a womp 1" "warn    no restart after a system freeze: sudo systemsetup -setrestartfreeze on" \
  "warn    FileVault off: this Mac holds the release user's App Store Connect key — sudo fdesetup enable" \
  "warn    ci is an admin (the Actions runner" "warn    no user release (the App Store Connect key" \
  "warn    no user dev (the ssh dev loop" \
  "warn    Remote Login off: sudo systemsetup -setremotelogin on" \
  "warn    sshd accepts passwords (PasswordAuthentication yes, KbdInteractiveAuthentication yes" \
  "warn    sshd: PermitRootLogin prohibit-password" "warn    sshd: no AllowUsers — every account may log in: AllowUsers <admin> ci dev release" \
  "warn    firewall off: sudo $XBIN_SOCKETFILTERFW --setglobalstate on" "warn    stealth mode off" \
  "warn    Screen Sharing lets owner ci in" "warn    an Apple ID is signed in for $me" "warn    no display attached" \
  "warn    disk: 10 GB free (under 50 GB"; do
  has "mac-setup --check, a bare box: $want" "$out" "$want"
done
setup_env
FAKE_SYSTEMSETUP_DENIED=1 FAKE_NC=1 run "$S/mac-setup.sh" --check
has "mac-setup --check as a standard user: restartfreeze unknown" "$out" "info    restart after a freeze: unknown (systemsetup needs an admin"
has "mac-setup --check as a standard user: Remote Login from the port" "$out" "warn    Remote Login seems off (nothing answers on port 22)"
setup_env
FAKE_SYSTEMSETUP_DENIED=1 run "$S/mac-setup.sh" --check
has "mac-setup --check as a standard user: sshd's port answers" "$out" "ok      Remote Login on (sshd answers on port 22)"
setup_env
touch "$FAKE_STATE/launchd-com.apple.screensharing"
FAKE_SCREENSHARING_USERS=owner run "$S/mac-setup.sh" --check
has "mac-setup: Screen Sharing for the admin only is fine" "$out" "ok      Screen Sharing on, only for: owner"

# Who holds the runner: never the release user, nor the dev loop's; an
# admin is warned about.
setup_env
XBIN_RELEASE_USER=$me run "$S/mac-setup.sh" --runner-token tok
has "mac-setup: not as the release user" "$out" "warn    the Actions runner: not as $me"
hasnt "mac-setup: …nothing registered" "$(cat "$FAKE_LOG")" "config.sh"
setup_env
XBIN_DEV_USER=$me run "$S/mac-setup.sh" --runner-token tok
has "mac-setup: not as the dev loop's user" "$out" "warn    the Actions runner: not as $me — the ssh dev loop's user never runs CI jobs"
hasnt "mac-setup: …nothing registered for it" "$(cat "$FAKE_LOG")" "config.sh"

# Fork pull requests' approval (GitHub's setting, read with gh when it is
# signed in as an admin): only "all external contributors" is quiet.
setup_env
run "$S/mac-setup.sh" --check
has "mac-setup --check: no gh sign-in → the fork approval is only named" "$out" "info    fork pull request approval: not checked"
setup_env
FAKE_GH_APPROVAL=first_time_contributors run "$S/mac-setup.sh" --check
has "mac-setup --check: a lax fork approval is warned about" "$out" \
  "warn    fork pull requests' workflows run without approval for some contributors (first_time_contributors)"
has "mac-setup --check: …asking the repository's own setting" "$(cat "$FAKE_LOG")" \
  "gh api repos/xbin-dev/xbin/actions/permissions/fork-pr-contributor-approval"
setup_env
FAKE_GH_APPROVAL=all_external_contributors run "$S/mac-setup.sh" --check
has "mac-setup --check: approval for all external contributors is fine" "$out" "ok      fork pull requests' workflows wait for approval"
setup_env
FAKE_ADMINS="owner $me" run "$S/mac-setup.sh" --runner-token tok
has "mac-setup: an admin's runner is warned about" "$out" "warn    the runner runs as $me, an admin: register it as the standard user ci"
has "mac-setup: …and the runner reported running" "$out" "ok      runner actions.runner.xbin-dev-xbin.xbin-mini running"

# --daemons (an admin, a headless box): ci's runner and ci's and dev's
# cleanups as LaunchDaemons entering their sessions; then ci's own run
# installs neither svc.sh's LaunchAgent nor the cleanup agent.
setup_env
run "$S/mac-setup.sh" --no-runner --daemons
eq "mac-setup --daemons: not as a standard user" "$rc" 1
has "mac-setup --daemons: …says so" "$out" "MISSING LaunchDaemons (--daemons): an admin's — $me is not one"
hasnt "mac-setup --daemons: …loads none" "$(cat "$FAKE_LOG")" "launchctl bootstrap system"
setup_env
FAKE_ADMINS="owner $me" run "$S/mac-setup.sh" --no-runner --daemons
eq "mac-setup --daemons: as an admin" "$rc" 0
log=$(cat "$FAKE_LOG")
for l in dev.xbin.ci-cleanup.ci dev.xbin.ci-cleanup.dev dev.xbin.actions-runner; do
  has "mac-setup --daemons: loads $l" "$log" "launchctl bootstrap system $XBIN_LAUNCHDAEMONS/$l.plist"
done
hasnt "mac-setup --daemons: none for the release user" "$log" "ci-cleanup.release"
daemons=$(python3 - "$XBIN_LAUNCHDAEMONS" <<'PY'
import plistlib, sys
for l in ("dev.xbin.actions-runner", "dev.xbin.ci-cleanup.dev"):
    with open(f"{sys.argv[1]}/{l}.plist", "rb") as f:
        p = plistlib.load(f)
    print(p["Label"], "|", " ".join(p["ProgramArguments"]), "|", p.get("KeepAlive"), "|", p.get("StartCalendarInterval"))
PY
)
eq "mac-setup --daemons: valid plists — ci's runner while registered, dev's cleanup at 04:30" "$daemons" \
  "dev.xbin.actions-runner | /bin/launchctl asuser 502 /usr/bin/sudo -u ci -H /bin/bash -c cd /Users/ci/actions-runner && exec /bin/bash ./bin/runsvc.sh | {'PathState': {'/Users/ci/actions-runner/.runner': True}} | None
dev.xbin.ci-cleanup.dev | /bin/launchctl asuser 504 /usr/bin/sudo -u dev -H /usr/bin/env PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin DEVELOPER_DIR=$xdev /bin/bash -c [ -f ~/xbin-ci/bin/mac-cleanup.sh ] || exit 0; mkdir -p ~/Library/Logs/xbin-ci && exec /bin/bash ~/xbin-ci/bin/mac-cleanup.sh >>~/Library/Logs/xbin-ci/cleanup.log 2>&1 | None | {'Hour': 4, 'Minute': 30}"
: >"$FAKE_LOG"
FAKE_ADMINS="owner $me" run "$S/mac-setup.sh" --no-runner --daemons
hasnt "mac-setup --daemons: a second run is a no-op" "$(cat "$FAKE_LOG")" "launchctl bootstrap"
# ci's own run (this user as ci) on a box with the daemons
setup_env
export XBIN_CI_USER=$me FAKE_USERS="owner:501 $me:502 release:503 dev:504"
FAKE_ADMINS="owner $me" run "$S/mac-setup.sh" --no-runner --daemons
: >"$FAKE_LOG"
run "$S/mac-setup.sh" --runner-token tok
eq "mac-setup as ci, with the daemons: ready" "$rc" 0
log=$(cat "$FAKE_LOG")
has "mac-setup as ci, with the daemons: the hook is in .env before config.sh registers" "$log" "--replace (hooked: 1)"
hasnt "mac-setup as ci, with the daemons: no svc.sh LaunchAgent" "$log" "svc.sh"
hasnt "mac-setup as ci, with the daemons: no cleanup LaunchAgent" "$log" "launchctl bootstrap"
hasnt "mac-setup as ci, with the daemons: a new runner isn't restarted (the daemon starts it)" "$log" "pkill"
has "mac-setup as ci, with the daemons: the cleanup is the daemon's" "$out" \
  "ok      daily cleanup ($HOME/xbin-ci/bin/mac-cleanup.sh, 04:30, the LaunchDaemon dev.xbin.ci-cleanup.$me)"
has "mac-setup as ci, with the daemons: says when the runner isn't up" "$out" \
  "warn    runner not running: the LaunchDaemon dev.xbin.actions-runner starts it"
has "mac-setup as ci, with the daemons: no automatic login needed" "$out" "ok      no automatic login needed (the runner and the cleanups are LaunchDaemons"
FAKE_PGREP=0 run "$S/mac-setup.sh" --check
eq "mac-setup --check as ci, with the daemons: ready" "$rc" 0
has "mac-setup --check as ci, with the daemons: the runner running" "$out" "ok      runner running (the LaunchDaemon dev.xbin.actions-runner)"
echo "# changed" >>"$HOME/xbin-ci/bin/job-hook.sh"
: >"$FAKE_LOG"
run "$S/mac-setup.sh"
has "mac-setup as ci, with the daemons: a changed hook restarts the running runner (launchd starts it again)" "$(cat "$FAKE_LOG")" \
  "pkill -TERM -u $(id -u) -f bin/RunnerService.js"
unset XBIN_CI_USER FAKE_USERS
export HOME=$realhome
unset FAKE_STATEFUL XBIN_APPLICATIONS FAKE_SDK FAKE_XCODE_SELECT FAKE_LICENSE_STATUS FAKE_FIRSTLAUNCH_STATUS FAKE_SLEEP FAKE_AUTOLOGIN XBIN_RUNNER_SHA256
unset XBIN_LAUNCHDAEMONS XBIN_DAEMON_LOGS XBIN_USERS_DIR FAKE_BREW_PREFIX

# ---- mac-cleanup.sh ------------------------------------------------------
local_env
export HOME=$tmp/mac2
old=202601010000
mk() { mkdir -p "$1"; touch -t "${2:-$old}" "$1"; }
mk "$HOME/Library/Developer/Xcode/DerivedData/Old-abc"
mk "$HOME/Library/Developer/Xcode/DerivedData/New-def" "$(date +%Y%m%d%H%M)"
mk "$HOME/Library/Caches/xbin-ci/xbin-mini/26.4-26E100"
mk "$HOME/Library/Caches/xbin-ci/xbin-mini/27.0-27A266a" "$(date +%Y%m%d%H%M)"
mk "$HOME/Library/Caches/xbin-ci/tools/xcodegen-2.46.0"
touch -t "$old" "$HOME/Library/Caches/xbin-ci/tools"
mk "$HOME/xbin-remote/out/build"
mk "$HOME/xbin-remote/derived"
run "$S/mac-cleanup.sh" --dry-run
eq "mac-cleanup --dry-run: removes nothing" "$rc:$(find "$HOME" -name Old-abc | wc -l | tr -d ' ')" "0:1"
has "mac-cleanup --dry-run: names what it would remove" "$out" "would remove $HOME/Library/Developer/Xcode/DerivedData/Old-abc"
: >"$FAKE_LOG"
run "$S/mac-cleanup.sh"
eq "mac-cleanup: runs" "$rc" 0
for gone in Library/Developer/Xcode/DerivedData/Old-abc Library/Caches/xbin-ci/xbin-mini/26.4-26E100 xbin-remote/out/build xbin-remote/derived; do
  if [ -e "$HOME/$gone" ]; then bad "mac-cleanup: $gone should be gone"; else ok "mac-cleanup: removes ~/$gone (a week unused)"; fi
done
for kept in Library/Developer/Xcode/DerivedData/New-def Library/Caches/xbin-ci/xbin-mini/27.0-27A266a Library/Caches/xbin-ci/tools/xcodegen-2.46.0; do
  isdir "mac-cleanup: keeps ~/$kept" "$HOME/$kept"
done
has "mac-cleanup: shuts the simulators down" "$(cat "$FAKE_LOG")" "xcrun simctl shutdown all"
has "mac-cleanup: deletes unavailable simulators" "$(cat "$FAKE_LOG")" "xcrun simctl delete unavailable"
mk "$HOME/Library/Developer/Xcode/DerivedData/Old-ghi"
FAKE_PGREP=0 run "$S/mac-cleanup.sh"
eq "mac-cleanup: skipped while a runner job runs" "$rc:$(find "$HOME" -name Old-ghi | wc -l | tr -d ' ')" "0:1"
has "mac-cleanup: …says so" "$out" "a runner job is running — skipped"
: >"$FAKE_LOG"
# the job hook: only this repository's ios.yml on a push or a dispatch
jobenv() { env XBIN_CI_REPO=xbin-dev/xbin GITHUB_REPOSITORY=xbin-dev/xbin GITHUB_EVENT_NAME=push \
  GITHUB_WORKFLOW_REF=xbin-dev/xbin/.github/workflows/ios.yml@refs/heads/feature "$@"; }
FAKE_SIMCTL_STATUS=1 run jobenv "$S/mac-cleanup.sh" --job-hook
eq "mac-cleanup --job-hook: a simulator that won't shut down never fails the job" "$rc" 0
has "mac-cleanup --job-hook: shuts the simulators down" "$(cat "$FAKE_LOG")" "xcrun simctl shutdown all"
run jobenv GITHUB_EVENT_NAME=workflow_dispatch "$S/mac-cleanup.sh" --job-hook
eq "mac-cleanup --job-hook: a manual dispatch of ios.yml runs" "$rc" 0
printf '{"repository": {"fork": false}, "ref": "refs/heads/feature"}' >"$tmp/push-event.json"
run jobenv GITHUB_EVENT_PATH="$tmp/push-event.json" "$S/mac-cleanup.sh" --job-hook
eq "mac-cleanup --job-hook: …with its event" "$rc" 0
printf '{"repository": {"fork": true}}' >"$tmp/fork-event.json"
for c in "a pull request:GITHUB_EVENT_NAME=pull_request" "pull_request_target:GITHUB_EVENT_NAME=pull_request_target" \
  "a pull request's head:GITHUB_HEAD_REF=feature" "a workflow a branch added:GITHUB_WORKFLOW_REF=xbin-dev/xbin/.github/workflows/x.yml@refs/heads/feature" \
  "ios.yml at a tag:GITHUB_WORKFLOW_REF=xbin-dev/xbin/.github/workflows/ios.yml@refs/tags/v1" \
  "another repository's:GITHUB_REPOSITORY=someone/xbin" "a fork's event:GITHUB_EVENT_PATH=$tmp/fork-event.json" \
  "no event:GITHUB_EVENT_NAME=" "no workflow ref:GITHUB_WORKFLOW_REF=" "no repository baked in:XBIN_CI_REPO="; do
  : >"$FAKE_LOG"
  run jobenv "${c#*:}" "$S/mac-cleanup.sh" --job-hook
  eq "mac-cleanup --job-hook: refuses $(printf '%s' "${c%%:*}")" "$rc:$(printf '%s' "$out" | grep -c 'refusing this job' || true)" "1:1"
  hasnt "mac-cleanup --job-hook: …before touching anything" "$(cat "$FAKE_LOG")" "simctl"
done
: >"$FAKE_LOG"
mk "$HOME/Library/Developer/Xcode/DerivedData/Old-jkl"
FAKE_PGREP_MATCH='mac-remote\.sh --on-mac (toolchain' run "$S/mac-cleanup.sh"
eq "mac-cleanup: skipped while a mac-remote.sh run is going" "$rc:$(find "$HOME" -name Old-jkl | wc -l | tr -d ' ')" "0:1"
has "mac-cleanup: …says so" "$out" "a mac-remote.sh or footage.sh run is going — skipped"
hasnt "mac-cleanup: …and leaves its simulators alone" "$(cat "$FAKE_LOG")" "simctl"
FAKE_PGREP_MATCH='footage\.sh --on-mac record' run "$S/mac-cleanup.sh"
eq "mac-cleanup: skipped while footage.sh records" "$rc:$(find "$HOME" -name Old-jkl | wc -l | tr -d ' ')" "0:1"
hasnt "mac-cleanup: …and leaves its simulator alone" "$(cat "$FAKE_LOG")" "simctl"
run "$S/mac-cleanup.sh" --bogus
eq "mac-cleanup: an unknown argument fails" "$rc" 2
export HOME=$realhome

# ---- release-build.sh ----------------------------------------------------
# In a scratch checkout of its own (a clean git tree), as the release user
# ($me here: XBIN_RELEASE_USER) with a key in ~/.appstoreconnect.
if have git; then
  local_env
  export HOME=$tmp/rel
  me=$(id -un)
  rel=$tmp/relrepo
  mkdir -p "$rel/native/ios/scripts" "$HOME/.appstoreconnect/private_keys"
  cp "$S"/*.sh "$S"/*.crt "$rel/native/ios/scripts/"
  echo "name: Xbin" >"$rel/native/ios/project.yml"
  printf 'native/ios/*.xcodeproj/\n' >"$rel/.gitignore"
  git -C "$rel" init -q
  git -C "$rel" add -A
  git -C "$rel" -c user.email=dry@test -c user.name=dry commit -qm tree
  R=$rel/native/ios/scripts/release-build.sh
  kid=ABCDE12345 iss=0c9d8e7f-1a2b-4c3d-8e9f-0123456789ab team=TEAM123456
  kdir=$HOME/.appstoreconnect/private_keys
  k=$kdir/AuthKey_$kid.p8
  chmod 700 "$kdir"
  printf -- '-----BEGIN PRIVATE KEY-----\nfake\n-----END PRIVATE KEY-----\n' >"$k"
  chmod 600 "$k"
  export XBIN_RELEASE_USER=$me XBIN_CI_USER=ci-nobody FAKE_SIMCTL_JSON=$td/simctl-typical.json
  set -- --team "$team" --key-id "$kid" --issuer "$iss"

  XBIN_CI_USER=$me run "$R" "$@"
  eq "release-build: never as the CI user" "$rc" 2
  has "release-build: …says why" "$out" "never as the CI user $me"
  XBIN_RELEASE_USER=release run "$R" "$@"
  eq "release-build: only as the release user" "$rc:$(printf '%s' "$out" | grep -c 'run this as release' || true)" "2:1"
  FAKE_ADMINS="owner $me" run "$R" "$@"
  eq "release-build: never an admin" "$rc:$(printf '%s' "$out" | grep -c 'is an admin' || true)" "2:1"
  GITHUB_ACTIONS=true GITHUB_EVENT_NAME=pull_request XBIN_RELEASE_FROM_ACTIONS=1 run "$R" "$@"
  eq "release-build: never from a pull_request workflow, opt-in or not" "$rc:$(printf '%s' "$out" | grep -c 'never from a pull_request workflow' || true)" "2:1"
  GITHUB_ACTIONS=true GITHUB_EVENT_NAME=pull_request_target XBIN_RELEASE_FROM_ACTIONS=1 run "$R" "$@"
  eq "release-build: …nor pull_request_target" "$rc" 2
  GITHUB_ACTIONS=true GITHUB_EVENT_NAME=push GITHUB_HEAD_REF=feature XBIN_RELEASE_FROM_ACTIONS=1 run "$R" "$@"
  eq "release-build: …nor anything with a pull request's head" "$rc" 2
  printf '{"repository": {"fork": true}}' >"$tmp/event.json"
  GITHUB_ACTIONS=true GITHUB_EVENT_NAME=workflow_dispatch GITHUB_EVENT_PATH=$tmp/event.json XBIN_RELEASE_FROM_ACTIONS=1 run "$R" "$@"
  eq "release-build: never from a fork's workflow" "$rc:$(printf '%s' "$out" | grep -c "never from a fork" || true)" "2:1"
  GITHUB_ACTIONS=true GITHUB_EVENT_NAME=workflow_dispatch run "$R" "$@"
  eq "release-build: not in a workflow without the opt-in" "$rc:$(printf '%s' "$out" | grep -c 'not in a workflow' || true)" "2:1"
  RUNNER_NAME=xbin-mini run "$R" "$@"
  eq "release-build: …a runner's environment counts as a workflow" "$rc" 2
  run "$R" --team bad --key-id "$kid" --issuer "$iss"
  eq "release-build: a malformed team id" "$rc:$(printf '%s' "$out" | grep -c -- '--team' || true)" "2:1"
  run "$R" --team "$team" --key-id "$kid" --issuer not-a-uuid
  eq "release-build: a malformed issuer id" "$rc" 2
  run "$R" --team "$team" --key-id ZZZZZ99999 --issuer "$iss"
  eq "release-build: no key file" "$rc:$(printf '%s' "$out" | grep -c 'no key file at' || true)" "2:1"
  chmod 644 "$k"
  run "$R" "$@"
  eq "release-build: a key others may read is refused" "$rc:$(printf '%s' "$out" | grep -c 'chmod 600' || true)" "2:1"
  chmod 600 "$k"
  cp "$k" "$rel/AuthKey_$kid.p8"
  run "$R" "$@" --key "$rel/AuthKey_$kid.p8"
  eq "release-build: a key inside a checkout is refused" "$rc:$(printf '%s' "$out" | grep -c 'inside a git checkout' || true)" "2:1"
  rm -f "$rel/AuthKey_$kid.p8"
  echo change >"$rel/dirty.txt"
  run "$R" "$@"
  eq "release-build: a dirty tree is refused" "$rc:$(printf '%s' "$out" | grep -c 'uncommitted changes' || true)" "2:1"
  run "$R" "$@" --allow-dirty --dry-run
  eq "release-build: …unless --allow-dirty" "$rc" 0
  rm -f "$rel/dirty.txt"
  run "$R" "$@" --version 1.x
  eq "release-build: a malformed version" "$rc" 2

  : >"$FAKE_LOG"
  run "$R" "$@" --dry-run --build 7
  eq "release-build --dry-run: runs" "$rc" 0
  has "release-build --dry-run: the archive it would run" "$out" "xcodebuild archive -project Xbin.xcodeproj -scheme Xbin -configuration Release"
  has "release-build --dry-run: …authenticated by the key" "$out" "-allowProvisioningUpdates -authenticationKeyPath $k -authenticationKeyID $kid -authenticationKeyIssuerID $iss"
  hasnt "release-build --dry-run: builds nothing" "$(cat "$FAKE_LOG")" "xcodebuild archive"
  hasnt "release-build --dry-run: …nor a keychain" "$(cat "$FAKE_LOG")" "create-keychain"

  : >"$FAKE_LOG"
  run "$R" "$@" --build 42 --version 1.2.3 --out "$tmp/rel-out"
  eq "release-build: archives and exports" "$rc" 0
  log=$(cat "$FAKE_LOG")
  skc=$HOME/Library/Keychains/xbin-signing.keychain-db
  has "release-build: makes its signing keychain" "$log" "security create-keychain -p *** $skc"
  eq "release-build: …its password file is private" "$(stat -c %a "$HOME/.appstoreconnect/signing-keychain.pass" 2>/dev/null || stat -f %Lp "$HOME/.appstoreconnect/signing-keychain.pass")" 600
  has "release-build: signs with only that keychain in the search list" "$log" "security list-keychains -d user -s $skc"
  has "release-build: …as the default (a new identity lands there)" "$log" "security default-keychain -d user -s $skc"
  has "release-build: …codesign may use its keys" "$log" "security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k *** $skc"
  has "release-build: puts the user's keychains back" "$log" "security list-keychains -d user -s $HOME/Library/Keychains/login.keychain-db"
  has "release-build: …and the default" "$log" "security default-keychain -d user -s $HOME/Library/Keychains/login.keychain-db"
  hasnt "release-build: never logs the keychain password" "$log" "$(cat "$HOME/.appstoreconnect/signing-keychain.pass")"
  has "release-build: generates the project" "$log" "xcodegen generate --spec project.yml (in ios)"
  has "release-build: the archive, automatic signing with the API key" "$log" \
    "xcodebuild archive -project Xbin.xcodeproj -scheme Xbin -configuration Release -destination generic/platform=iOS -archivePath $tmp/rel-out/Xbin.xcarchive -derivedDataPath $tmp/rel-out/derived -skipPackagePluginValidation -skipMacroValidation -allowProvisioningUpdates -authenticationKeyPath $k -authenticationKeyID $kid -authenticationKeyIssuerID $iss DEVELOPMENT_TEAM=$team CODE_SIGN_STYLE=Automatic CURRENT_PROJECT_VERSION=42 MARKETING_VERSION=1.2.3"
  has "release-build: the export, the same key" "$log" \
    "xcodebuild -exportArchive -archivePath $tmp/rel-out/Xbin.xcarchive -exportPath $tmp/rel-out/export -exportOptionsPlist $tmp/rel-out/ExportOptions.plist -allowProvisioningUpdates -authenticationKeyPath $k"
  eq "release-build: ExportOptions.plist (App Store Connect, automatic, export)" "$(python3 - "$tmp/rel-out/ExportOptions.plist" <<'PY2'
import plistlib, sys
with open(sys.argv[1], "rb") as f:
    p = plistlib.load(f)
print(p["method"], p["destination"], p["teamID"], p["signingStyle"], p["uploadSymbols"], p["manageAppVersionAndBuildNumber"])
PY2
)" "app-store-connect export $team automatic True False"
  eq "release-build: the output directory is private" "$(stat -c %a "$tmp/rel-out" 2>/dev/null || stat -f %Lp "$tmp/rel-out")" 700
  has "release-build: names the .ipa and its SHA-256" "$out" "$tmp/rel-out/export/Xbin.ipa ($(printf 'IPA' | lib ci_sha256))"
  hasnt "release-build: never prints the key" "$out" "BEGIN PRIVATE KEY"
  if [ -e "$tmp/rel-out/derived" ]; then bad "release-build: DerivedData left behind"; else ok "release-build: drops its DerivedData"; fi
  run "$R" "$@" --build 43 --upload --out "$tmp/rel-up"
  eq "release-build --upload: runs" "$rc" 0
  has "release-build --upload: exports with destination upload" "$(cat "$tmp/rel-up/ExportOptions.plist")" "<string>upload</string>"
  has "release-build --upload: says so" "$out" "uploaded build 43 to App Store Connect"
  FAKE_DIST_IDENTITY=1 run "$R" "$@" --build 44 --out "$tmp/rel-dist"
  has "release-build: warns about a distribution identity in the keychain" "$out" "an Apple Distribution identity is in $me's keychain"
  FAKE_NO_IPA=1 run "$R" "$@" --build 45 --out "$tmp/rel-noipa"
  eq "release-build: no .ipa → fails" "$rc" 2
  # a release user who never logged in to the desktop (a fresh Mac): no
  # login keychain, no default — and so no WWDR intermediates of Xcode's
  rm -f "$FAKE_STATE/imported"
  : >"$FAKE_LOG"
  FAKE_NO_KEYCHAINS=1 run "$R" "$@" --build 46 --out "$tmp/rel-fresh"
  eq "release-build, no keychains yet: archives and exports" "$rc" 0
  has "release-build, no keychains yet: signs with its own" "$(cat "$FAKE_LOG")" "security default-keychain -d user -s $skc"
  hasnt "release-build, no keychains yet: …and puts no default back" "$(cat "$FAKE_LOG")" "security default-keychain -d user -s $HOME/Library/Keychains/login.keychain-db"
  eq "release-build: imports Apple's current WWDR intermediates (G3–G6) from its own copy" \
    "$(grep -c 'BEGIN CERTIFICATE' "$FAKE_STATE/imported" 2>/dev/null || true)" 4
  # The Xcode: the newest release one in /Applications — a beta refused up
  # front — and the archive checked for the iPhone Duo code.
  RX=$tmp/rel-apps
  rm -rf "$RX"
  fake_xcode "$RX/Xcode.app" 27.0 27A266a 27.0
  fake_xcode "$RX/Xcode-beta.app" 27.1 27A9269 27.1
  XBIN_XCODE_ROOT=$RX run "$R" "$@" --dry-run --build 50
  eq "release-build: the newest release Xcode" "$rc" 0
  has "release-build: …says which, its SDK and the Duo code" "$out" \
    "with Xcode 27.0 (27A266a, release) at $RX/Xcode.app, iOS SDK 27.0: no iPhone Duo code (it needs the iOS 27.1 SDK or later)"
  has "release-build: …and warns that this build lacks it" "$out" "this build has no iPhone Duo code"
  : >"$FAKE_LOG"
  XBIN_XCODE_ROOT=$RX XBIN_XCODE=$RX/Xcode-beta.app run "$R" "$@" --build 51 --upload --out "$tmp/rel-beta"
  eq "release-build: a beta Xcode is refused" "$rc:$(printf '%s' "$out" | grep -c 'is a beta Xcode' || true)" "2:1"
  hasnt "release-build: …up front: nothing built" "$(cat "$FAKE_LOG")" "xcodebuild archive"
  XBIN_XCODE_ROOT=$RX XBIN_XCODE=$RX/Xcode-beta.app run "$R" "$@" --dry-run --build 52 --allow-beta-xcode
  eq "release-build: …unless --allow-beta-xcode" "$rc" 0
  has "release-build: …which it warns about" "$out" "archiving with a beta Xcode ($RX/Xcode-beta.app"
  fake_xcode "$RX/Xcode_27.2.app" 27.2 27B52 27.2
  : >"$FAKE_LOG"
  XBIN_XCODE_ROOT=$RX run "$R" "$@" --build 53 --upload --out "$tmp/rel-272"
  eq "release-build: Xcode 27.2 installed → used, no variable" "$rc" 0
  has "release-build: …says so" "$out" "with Xcode 27.2 (27B52, release) at $RX/Xcode_27.2.app, iOS SDK 27.2: the iPhone Duo code is in"
  has "release-build: …and checked the archive" "$out" "release-build: the archive has the iPhone Duo code (iOS SDK 27.2)"
  has "release-build: …then uploaded" "$out" "uploaded build 53 to App Store Connect"
  : >"$FAKE_LOG"
  FAKE_DUO_BROKEN=1 XBIN_XCODE_ROOT=$RX run "$R" "$@" --build 54 --upload --out "$tmp/rel-noduo"
  eq "release-build: an archive without the Duo code its SDK has is refused" "$rc:$(printf '%s' "$out" | grep -c 'yet the archive has no iPhone Duo code' || true)" "2:1"
  hasnt "release-build: …nothing exported or uploaded" "$(cat "$FAKE_LOG")" "-exportArchive"
  set --
  unset XBIN_RELEASE_USER XBIN_CI_USER
  export HOME=$realhome
else
  echo "skip release-build.sh: needs git here"
fi

# ---- mac-remote.sh -------------------------------------------------------
if ! have git || ! have rsync; then
  echo "skip mac-remote.sh: needs git and rsync here"
  dry_done mac-dry-test
  exit $?
fi
local_env
export HOME=$tmp/mac3
mkdir -p "$HOME"
# The scratch tree as a git checkout: tracked, untracked and ignored files.
printf 'ignored.txt\nbuild/\n' >"$repo/.gitignore"
echo "name: Xbin" >"$repo/native/ios/project.yml"
echo "soon gone" >"$repo/tracked-gone.txt"
git -C "$repo" init -q
git -C "$repo" add -A
git -C "$repo" -c user.email=dry@test -c user.name=dry commit -qm tree
echo untracked >"$repo/untracked.txt"
echo ignored >"$repo/ignored.txt"
echo odd >"$repo/odd [1] *.txt"
mkdir -p "$repo/build" && echo x >"$repo/build/out.o"
export XBIN_MAC=me@mini XBIN_MAC_DIR=xbin-remote XBIN_MAC_PULL=$tmp/pull FAKE_REMOTE_HOME=$tmp/machome XBIN_MAC_PATH_PREFIX=
mkdir -p "$FAKE_REMOTE_HOME"
mirror=$FAKE_REMOTE_HOME/xbin-remote/tree

run "$S/mac-remote.sh"
eq "mac-remote: no command → usage" "$rc" 0
has "mac-remote: …lists the commands" "$out" "e2e [--port P] [--keep] [--only T]"
XBIN_MAC="" run "$S/mac-remote.sh" build
eq "mac-remote: no XBIN_MAC → refuses" "$rc" 2
run "$S/mac-remote.sh" frobnicate
eq "mac-remote: an unknown command fails" "$rc" 2

run "$S/mac-remote.sh" sync
eq "mac-remote sync: runs" "$rc" 0
isfile "mac-remote sync: tracked files" "$mirror/native/ios/scripts/mac-remote.sh"
isfile "mac-remote sync: untracked files" "$mirror/untracked.txt"
isfile "mac-remote sync: odd names (rsync wildcards escaped)" "$mirror/odd [1] *.txt"
if [ -e "$mirror/ignored.txt" ] || [ -e "$mirror/build" ]; then bad "mac-remote sync: ignored files reached the Mac"; else ok "mac-remote sync: .gitignore respected"; fi
if [ -e "$mirror/.git" ]; then bad "mac-remote sync: .git reached the Mac"; else ok "mac-remote sync: no .git"; fi
if [ -x "$mirror/native/ios/scripts/ci-build-app.sh" ]; then ok "mac-remote sync: modes kept"; else bad "mac-remote sync: modes lost"; fi
# What the Mac built in the mirror stays; what is gone here goes there.
mkdir -p "$mirror/native/ios/Packages/XbinCore/.build/debug" "$mirror/native/ios/Xbin.xcodeproj"
echo stale >"$mirror/stale.txt"
rm -f "$repo/untracked.txt" "$repo/tracked-gone.txt"
run "$S/mac-remote.sh" sync
if [ -e "$mirror/stale.txt" ] || [ -e "$mirror/untracked.txt" ] || [ -e "$mirror/tracked-gone.txt" ]; then bad "mac-remote sync: deletions did not propagate"; else ok "mac-remote sync: deletions propagate (the mirror is exact)"; fi
isdir "mac-remote sync: keeps the Mac's .build" "$mirror/native/ios/Packages/XbinCore/.build/debug"
isdir "mac-remote sync: keeps the Mac's generated .xcodeproj" "$mirror/native/ios/Xbin.xcodeproj"
has "mac-remote sync: Homebrew's rsync on the Mac" "$(cat "$FAKE_LOG")" "PATH=/opt/homebrew/bin:/usr/local/bin:\$PATH rsync"
rm -rf "$mirror/native/ios/Xbin.xcodeproj"

local_env
export FAKE_SIMCTL_JSON=$td/simctl-typical.json FAKE_SCHEMES="Xbin XbinUITests"
run "$S/mac-remote.sh" build
eq "mac-remote build: runs" "$rc" 0
log=$(cat "$FAKE_LOG")
has "mac-remote build: over ssh, stdin closed, the --on-mac half in the mirror" "$log" \
  "ssh -n me@mini cd xbin-remote/tree && env /bin/bash native/ios/scripts/mac-remote.sh --on-mac build"
has "mac-remote build: builds into the Mac's persistent DerivedData" "$log" \
  "-derivedDataPath $FAKE_REMOTE_HOME/xbin-remote/derived/app -clonedSourcePackagesDirPath $FAKE_REMOTE_HOME/xbin-remote/derived/SourcePackages"
has "mac-remote build: …unsigned by default" "$log" "CODE_SIGNING_ALLOWED=NO"
isfile "mac-remote build: pulls the log back" "$tmp/pull/build/app-build.log"
isdir "mac-remote build: …and the result bundle" "$tmp/pull/build/app-build.xcresult"
# A run with more results than the listing shows (a snapshots run pulls 500+
# PNGs): the listing's first 40 lines must not end the script with SIGPIPE
# (141) before it exits with the Mac's status. 3000 names overflow the pipe,
# so the old `| head -n 40` failed every time, not by chance.
mkdir -p "$FAKE_REMOTE_HOME/xbin-remote/out/build/many"
(cd "$FAKE_REMOTE_HOME/xbin-remote/out/build/many" && for i in $(seq 1 3000); do : >"snapshot-of-a-fixture-with-a-long-name-$i-light-default.png"; done)
run "$S/mac-remote.sh" pull build
eq "mac-remote pull: a listing longer than it shows still exits 0" "$rc" 0
has "mac-remote pull: …and lists the first results" "$out" "app-build.log"
rm -rf "$FAKE_REMOTE_HOME/xbin-remote/out/build/many"
: >"$FAKE_LOG"
XBIN_SIGNING=adhoc XBIN_SIM="iPhone 17 Pro" run "$S/mac-remote.sh" build
has "mac-remote: passes XBIN_SIM / XBIN_SIGNING through" "$(cat "$FAKE_LOG")" "env XBIN_SIM=iPhone\\ 17\\ Pro XBIN_SIGNING=adhoc /bin/bash"
has "mac-remote: …and they apply there" "$(cat "$FAKE_LOG")" "-destination platform=iOS Simulator,id=BBBBBBBB-0000-4000-8000-000000002711"

: >"$FAKE_LOG"
FAKE_APP_PRODUCTS=$FAKE_REMOTE_HOME/xbin-remote/derived/app/Build/Products/Debug-iphonesimulator \
  run "$S/mac-remote.sh" run --url "xbin://127.0.0.1:9871/c/apps/counter" --wait 0
eq "mac-remote run: runs" "$rc" 0
log=$(cat "$FAKE_LOG")
u=BBBBBBBB-0000-4000-8000-000000002714
has "mac-remote run: builds signed to run locally" "$log" "CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual"
has "mac-remote run: boots" "$log" "xcrun simctl bootstatus $u -b"
has "mac-remote run: installs the app" "$log" "xcrun simctl install $u $FAKE_REMOTE_HOME/xbin-remote/derived/app/Build/Products/Debug-iphonesimulator/Xbin.app"
has "mac-remote run: launches it, output to files" "$log" \
  "xcrun simctl launch --terminate-running-process --stdout=$FAKE_REMOTE_HOME/xbin-remote/out/run/app.stdout.log --stderr=$FAKE_REMOTE_HOME/xbin-remote/out/run/app.stderr.log $u dev.xbin.app"
has "mac-remote run: opens the link" "$log" "xcrun simctl openurl $u xbin://127.0.0.1:9871/c/apps/counter"
has "mac-remote run: screenshots" "$log" "xcrun simctl io $u screenshot --type=png"
isfile "mac-remote run: pulls the screenshot" "$tmp/pull/run/screen.png"
isfile "mac-remote run: …and the app's log" "$tmp/pull/run/app.log"
rm -rf "$FAKE_REMOTE_HOME/xbin-remote/derived/app/Build"
run "$S/mac-remote.sh" run --wait 0
eq "mac-remote run: no app after the build fails" "$rc" 1

# XBIN_DUO=1: until a release Xcode has the iOS 27.1 SDK, the Xcode that has
# it (the beta), DerivedData of its own; once one does, the default Xcode —
# only the simulator differs. The Duo code follows the SDK, no setting.
DX=$tmp/duo-apps
rm -rf "$DX"
fake_xcode "$DX/Xcode.app" 27.0 27A266a 27.0
fake_xcode "$DX/Xcode-beta.app" 27.1 27A9269 27.1
: >"$FAKE_LOG"
XBIN_XCODE_ROOT=$DX XBIN_DUO=1 FAKE_APP_PRODUCTS=$FAKE_REMOTE_HOME/xbin-remote/derived-duo/app/Build/Products/Debug-iphonesimulator \
  run "$S/mac-remote.sh" build
eq "mac-remote XBIN_DUO=1: builds" "$rc" 0
has "mac-remote XBIN_DUO=1: the beta while no release has the iOS 27.1 SDK, the Duo simulator" "$out" \
  "iPhone Duo: $DX/Xcode-beta.app, simulator xbin-e2e-duo"
has "mac-remote XBIN_DUO=1: …DerivedData of its own" "$(cat "$FAKE_LOG")" "-derivedDataPath $FAKE_REMOTE_HOME/xbin-remote/derived-duo/app"
has "mac-remote XBIN_DUO=1: …the Duo code in" "$out" "The iPhone Duo code is in (iOS SDK 27.1)."
hasnt "mac-remote XBIN_DUO=1: …by no compilation condition" "$(cat "$FAKE_LOG")" "SWIFT_ACTIVE_COMPILATION_CONDITIONS"
XBIN_XCODE_ROOT=$DX FAKE_APP_PRODUCTS=$FAKE_REMOTE_HOME/xbin-remote/derived/app/Build/Products/Debug-iphonesimulator \
  run "$S/mac-remote.sh" build
has "mac-remote build: the newest release Xcode (27.0 here): no Duo code" "$out" "No iPhone Duo code: the iOS SDK is 27.0"
fake_xcode "$DX/Xcode_27.2.app" 27.2 27B52 27.2
: >"$FAKE_LOG"
XBIN_XCODE_ROOT=$DX FAKE_APP_PRODUCTS=$FAKE_REMOTE_HOME/xbin-remote/derived/app/Build/Products/Debug-iphonesimulator \
  run "$S/mac-remote.sh" build
has "mac-remote build: Xcode 27.2 installed → every build has the Duo code, no variable" "$out" "The iPhone Duo code is in (iOS SDK 27.2)."
: >"$FAKE_LOG"
XBIN_XCODE_ROOT=$DX XBIN_DUO=1 FAKE_APP_PRODUCTS=$FAKE_REMOTE_HOME/xbin-remote/derived/app/Build/Products/Debug-iphonesimulator \
  run "$S/mac-remote.sh" build
has "mac-remote XBIN_DUO=1: …then the default Xcode, only the simulator differs" "$out" \
  "iPhone Duo: $DX/Xcode_27.2.app (the default Xcode), simulator xbin-e2e-duo"
has "mac-remote XBIN_DUO=1: …in the default DerivedData" "$(cat "$FAKE_LOG")" "-derivedDataPath $FAKE_REMOTE_HOME/xbin-remote/derived/app"
rm -rf "$FAKE_REMOTE_HOME/xbin-remote/derived/app/Build" "$FAKE_REMOTE_HOME/xbin-remote/derived-duo"

: >"$FAKE_LOG"
run "$S/mac-remote.sh" packages XbinCore
eq "mac-remote packages: runs ci-swift-test.sh there" "$rc" 0
has "mac-remote packages: …for the named packages" "$out" "XbinCore: not present"

# e2e against an xbind given by URL + account (the start/stop path below).
# The e2e runs wait on nothing real: a sleep that only logs (dry-lib.sh: FS)
# stands in for the simulator's warm-up (an erased simulator's, by default:
# 45 s a run) and for mac-remote.sh's grace for a lingering ssh, and the
# tests read the waits from the log. A lingering ssh lingers for real.
plain_path=$PATH
PATH=$FS
local_env
cp "$td/simctl-typical.json" "$tmp/sim-e2e.json"
export FAKE_SIMCTL_JSON=$tmp/sim-e2e.json FAKE_SCHEMES="Xbin XbinUITests" FAKE_E2E_PNGS=3
XBIN_E2E_URL=http://127.0.0.1:9871 XBIN_E2E_USER=e2e XBIN_E2E_PASSWORD=pw-owner-secret \
  run "$S/mac-remote.sh" e2e --only XbinUITests/XbinE2ETests/test03NativeCounter
eq "mac-remote e2e: runs" "$rc" 0
log=$(cat "$FAKE_LOG")
has "mac-remote e2e: a reverse tunnel on the same port, failing if it cannot bind" "$log" \
  "ssh -o ExitOnForwardFailure=yes -R 127.0.0.1:9871:127.0.0.1:9871 me@mini"
hasnt "mac-remote e2e: the password is on no command line" "$(grep '^ssh ' "$FAKE_LOG")" "pw-owner-secret"
has "mac-remote e2e: waits for the xbind through the tunnel" "$log" "curl http://127.0.0.1:9871/healthz"
has "mac-remote e2e: the simulator xbin-e2e (created when missing)" "$log" "xcrun simctl create xbin-e2e"
has "mac-remote e2e: …erased first" "$log" "xcrun simctl erase 99999999-0000-4000-8000-00000000C0DE"
has "mac-remote e2e: …then warmed up as an iPhone (30 s)" "$out" "warm up simulator 99999999-0000-4000-8000-00000000C0DE (30s)"
eq "mac-remote e2e: …30 s, Settings opened, 10 s, closed, 5 s" "$(warmup_of "$FAKE_LOG")" \
  "sleep 30|launch Settings|sleep 10|terminate Settings|sleep 5|"
has "mac-remote e2e: the tests get the URL and the account" "$log" "e2e-env URL=http://127.0.0.1:9871 USER=e2e PASSWORD=pw-owner-secret"
has "mac-remote e2e: --only filters" "$log" "-only-testing:XbinUITests/XbinE2ETests/test03NativeCounter"
eq "mac-remote e2e: pulls the screenshots" "$(find "$tmp/pull/e2e" -name '*.png' | wc -l | tr -d ' ')" 3
: >"$FAKE_LOG"
XBIN_SIM_ENSURE=xbin-e2e-mine XBIN_E2E_WARMUP=12 XBIN_E2E_URL=http://127.0.0.1:9871 XBIN_E2E_USER=e2e XBIN_E2E_PASSWORD=pw-owner-secret run "$S/mac-remote.sh" e2e
has "mac-remote e2e: XBIN_SIM_ENSURE passes through" "$(cat "$FAKE_LOG")" " XBIN_SIM_ENSURE=xbin-e2e-mine /bin/bash"
has "mac-remote e2e: …and names the run's own simulator" "$(cat "$FAKE_LOG")" "xcrun simctl create xbin-e2e-mine"
has "mac-remote e2e: XBIN_E2E_WARMUP passes through" "$(cat "$FAKE_LOG")" " XBIN_E2E_WARMUP=12 "
eq "mac-remote e2e: …and the warm-up's waits follow it" "$(warmup_of "$FAKE_LOG")" \
  "sleep 12|launch Settings|sleep 4|terminate Settings|sleep 2|"
hasnt "mac-remote e2e: the line that says the Mac's run ended is not shown" "$out" "mac-remote-done"
# ssh held up by a forwarded connection after the tests ended (it once sat
# for hours): the run returns when the Mac says its command returned, with
# that command's status, and ends its own ssh. The fake ssh lingers 300 s
# for real while the grace loop's waits are the logging sleep's, so ssh is
# still up when the grace ends — every time, not by timing.
t0=$SECONDS
FAKE_SSH_LINGER=300 XBIN_E2E_URL=http://127.0.0.1:9871 XBIN_E2E_USER=e2e XBIN_E2E_PASSWORD=pw-owner-secret run "$S/mac-remote.sh" e2e
eq "mac-remote e2e: a held-up ssh doesn't hold the run" "$rc" 0
if [ $((SECONDS - t0)) -lt 60 ]; then ok "mac-remote e2e: …it returns within a minute"; else bad "mac-remote e2e: took $((SECONDS - t0))s with ssh held up"; fi
has "mac-remote e2e: …and says it ended its ssh" "$out" "ssh stayed up on a forwarded connection"
eq "mac-remote e2e: …having pulled the screenshots" "$(find "$tmp/pull/e2e" -name '*.png' | wc -l | tr -d ' ')" 3
FAKE_XCODEBUILD_STATUS=65 FAKE_SSH_LINGER=300 XBIN_E2E_URL=http://127.0.0.1:9871 XBIN_E2E_USER=e2e XBIN_E2E_PASSWORD=pw-owner-secret run "$S/mac-remote.sh" e2e
if [ "$rc" != 0 ]; then ok "mac-remote e2e: a failed run's status comes through a held-up ssh ($rc)"; else bad "mac-remote e2e: a failed run read as passed"; fi
XBIN_E2E_URL=http://127.0.0.1:9871 run "$S/mac-remote.sh" e2e
eq "mac-remote e2e: a URL without an account fails" "$rc" 2
# never as the runner's user: its jobs could reach the tunnel and the password
: >"$FAKE_LOG"
XBIN_MAC=ci@mini XBIN_E2E_URL=http://127.0.0.1:9871 XBIN_E2E_USER=e2e XBIN_E2E_PASSWORD=pw-owner-secret run "$S/mac-remote.sh" e2e
eq "mac-remote e2e: refused as the runner's user" "$rc:$(printf '%s' "$out" | grep -c "not as ci, the Actions runner's user" || true)" "2:1"
hasnt "mac-remote e2e: …before any ssh" "$(cat "$FAKE_LOG")" "ssh "
XBIN_MAC=ci@mini run "$S/mac-remote.sh" tunnel
eq "mac-remote tunnel: refused as the runner's user" "$rc" 2
XBIN_MAC=ci@mini XBIN_CI_USER=runner run "$S/mac-remote.sh" tunnel --port 9874
eq "mac-remote tunnel: XBIN_CI_USER names the runner's user" "$rc" 0
XBIN_MAC=ci@mini run "$S/mac-remote.sh" build
has "mac-remote: the runner's user shares its simulators — warned" "$out" "warning: ci is the Actions runner's user"
# …and on the Mac: a user with a registered runner doesn't run the tests
mkdir -p "$tmp/rr" && echo '{}' >"$tmp/rr/.runner"
: >"$FAKE_LOG"
XBIN_RUNNER_DIR=$tmp/rr XBIN_E2E_URL=http://127.0.0.1:9871 XBIN_E2E_USER=e2e XBIN_E2E_PASSWORD=pw-owner-secret run "$S/mac-remote.sh" e2e
eq "mac-remote e2e: refused on the Mac where the runner is registered" "$rc:$(printf '%s' "$out" | grep -c "e2e: not as" || true)" "2:1"
hasnt "mac-remote e2e: …no tests" "$(cat "$FAKE_LOG")" "xcodebuild"
: >"$FAKE_LOG"
XBIN_E2E_URL=http://10.0.0.5:8642 XBIN_E2E_USER=u XBIN_E2E_PASSWORD=p run "$S/mac-remote.sh" e2e
hasnt "mac-remote e2e: an xbind the Mac reaches itself → no tunnel" "$(cat "$FAKE_LOG")" " -R "

# e2e starting (and stopping) its own xbind: e2e-xbind.sh stood in for.
cat >"$S/e2e-xbind.sh" <<'SH'
#!/bin/sh
echo "e2e-xbind $*" >>"$FAKE_LOG"
if [ "$1" = start ]; then
  mkdir -p "$XBIN_E2E_DIR"
  printf 'XBIN_E2E_URL=http://127.0.0.1:%s\nXBIN_E2E_USER=e2e\nXBIN_E2E_PASSWORD=pw-started\n' "$3" >"$XBIN_E2E_DIR/env"
fi
SH
chmod +x "$S/e2e-xbind.sh"
: >"$FAKE_LOG"
XBIN_E2E_DIR=$tmp/e2edir run "$S/mac-remote.sh" e2e --port 9872
eq "mac-remote e2e: starts an xbind here" "$rc:$(grep '^e2e-xbind' "$FAKE_LOG" | tr '\n' '|')" "0:e2e-xbind start --port 9872|e2e-xbind stop|"
has "mac-remote e2e: …tunnels its port" "$(cat "$FAKE_LOG")" "-R 127.0.0.1:9872:127.0.0.1:9872"
has "mac-remote e2e: …hands its account over" "$(cat "$FAKE_LOG")" "USER=e2e PASSWORD=pw-started"
has "mac-remote e2e: an unsandboxed xbind is said to be one" "$out" "the xbind runs unsandboxed"
XBIN_E2E_XBIND_ARGS="--isolate --rootfs /r" XBIN_E2E_DIR=$tmp/e2edir run "$S/mac-remote.sh" e2e --port 9872
hasnt "mac-remote e2e: …an isolated one is not" "$out" "unsandboxed"
: >"$FAKE_LOG"
XBIN_E2E_DIR=$tmp/e2edir run "$S/mac-remote.sh" e2e --port 9872 --keep
eq "mac-remote e2e --keep: leaves it running" "$(grep '^e2e-xbind' "$FAKE_LOG" | tr '\n' '|')" "e2e-xbind start --port 9872|"
git -C "$repo" checkout -q -- native/ios/scripts/e2e-xbind.sh
PATH=$plain_path # (the e2e runs' logging sleep ends here)

: >"$FAKE_LOG"
run "$S/mac-remote.sh" tunnel --port 9873
has "mac-remote tunnel: ssh -N with the reverse forward" "$(cat "$FAKE_LOG")" \
  "ssh -N -o ExitOnForwardFailure=yes -R 127.0.0.1:9873:127.0.0.1:9873 me@mini"
: >"$FAKE_LOG"
rm -rf "$FAKE_REMOTE_HOME/fresh"
XBIN_MAC_DIR=fresh XBIN_MAC_SSH_OPTS="-p 2222" run "$S/mac-remote.sh" setup --check
has "mac-remote setup: mac-setup.sh on a terminal there, with the ssh options" "$(cat "$FAKE_LOG")" \
  "ssh -t -p 2222 me@mini cd fresh/tree && /bin/bash native/ios/scripts/mac-setup.sh --check"
hasnt "mac-remote setup: no rsync before the Mac has Homebrew's" "$(cat "$FAKE_LOG")" "rsync"
isfile "mac-remote setup: the scripts reach the Mac by tar" "$FAKE_REMOTE_HOME/fresh/tree/native/ios/scripts/mac-setup.sh"
if [ -e "$FAKE_REMOTE_HOME/fresh/tree/untracked.txt" ] || [ -e "$FAKE_REMOTE_HOME/fresh/tree/native/ios/project.yml" ]; then
  bad "mac-remote setup: sent more than the scripts"
else
  ok "mac-remote setup: only the scripts"
fi
: >"$FAKE_LOG"
run "$S/mac-remote.sh" cleanup --dry-run
has "mac-remote cleanup: mac-cleanup.sh there" "$out" "mac-cleanup: sweep"
export HOME=$realhome

dry_done mac-dry-test
