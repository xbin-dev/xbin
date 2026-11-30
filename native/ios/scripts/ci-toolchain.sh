#!/usr/bin/env bash
# native/ios/scripts/ci-toolchain.sh — say which Xcode the job builds with
# and log the Apple toolchain at the start of every ios.yml job: before using
# an API, check the SDK the runner actually has (native/AGENTS.md → "Apple").
#
#   the Xcode: XBIN_XCODE (an .app) if set, else the newest release Xcode
#       under XBIN_XCODE_ROOT (/Applications) — ci-lib.sh's rule, the same in
#       every script; in Actions handed to the job's later steps as
#       DEVELOPER_DIR (GITHUB_ENV), so they never pick on their own
#
# Prints: that Xcode, its iOS SDK and whether the build gets the iPhone Duo
# code (D200: from the iOS 27.1 SDK on); xcodebuild -version, swift
# --version, the installed Xcodes (release or beta, the picked one marked),
# xcodebuild -showsdks, and `xcrun simctl list` of device types, runtimes
# and available devices; one line of it goes to the job summary, and the
# step output `xcode` is the Xcode's version-build ("27.0-27A266a").
set -euo pipefail
# shellcheck source=SCRIPTDIR/ci-lib.sh
. "$(dirname "$0")/ci-lib.sh"

if [ -n "${XBIN_XCODE:-}" ]; then
  dev="${XBIN_XCODE%/}/Contents/Developer"
  if [ ! -d "$dev" ]; then
    ci_error "XBIN_XCODE=$XBIN_XCODE is not an Xcode (no $dev); installed:"
    ls -d "${XBIN_XCODE_ROOT:-/Applications}"/Xcode*.app 2>/dev/null || true
    exit 1
  fi
  export DEVELOPER_DIR=$dev
fi
if [ -n "${DEVELOPER_DIR:-}" ] && [ -n "${GITHUB_ENV:-}" ]; then
  echo "DEVELOPER_DIR=$DEVELOPER_DIR" >>"$GITHUB_ENV"
fi

ci_group "toolchain"
echo "developer dir: $(xcode-select -p 2>/dev/null || echo '?')${DEVELOPER_DIR:+ (DEVELOPER_DIR=$DEVELOPER_DIR)}"
echo "builds with: $(ci_xcode_line)"
xcodebuild -version
swift --version 2>&1 || true
sw_vers 2>/dev/null || true
echo "installed Xcodes (path, iOS SDK, version, build; the newest release is the default, XBIN_XCODE overrides):"
picked=$(ci_xcode_app)
tab=$(printf '\t')
found=0
while IFS= read -r line; do
  [ -n "$line" ] || continue
  found=1
  x=${line%%"$tab"*}
  mark=""
  [ "$x" != "$picked" ] || mark="  <- builds"
  if [ -L "$x" ]; then mark=" (-> $(readlink "$x"))$mark"; fi
  printf '  %s%s\n' "$(printf '%s' "$line" | tr '\t' ' ')" "$mark"
done <<XCODES
$(ci_xcodes)
XCODES
[ "$found" = 1 ] || echo "  (none with an iOS SDK under ${XBIN_XCODE_ROOT:-/Applications})"
command -v xcodegen >/dev/null 2>&1 && echo "xcodegen $(xcodegen --version 2>/dev/null </dev/null)"
command -v xcbeautify >/dev/null 2>&1 && echo "xcbeautify $(xcbeautify --version 2>/dev/null </dev/null)"
ci_endgroup

ci_group "SDKs (xcodebuild -showsdks)"
xcodebuild -showsdks || true
ci_endgroup

# `simctl list` takes one kind per call (a second word is a search term).
ci_group "simulator device types"
xcrun simctl list devicetypes || true
ci_endgroup
ci_group "simulator runtimes"
xcrun simctl list runtimes || true
ci_endgroup
ci_group "available simulators"
xcrun simctl list devices available || true
ci_endgroup

xcode=$(xcodebuild -version 2>/dev/null | tr '\n' ' ' | sed 's/ *$//')
sdks=$(xcodebuild -showsdks 2>/dev/null | sed -n 's/.*-sdk \(iphone[a-z]*[0-9.]*\).*/\1/p' | tr '\n' ' ' | sed 's/ *$//')
ci_summary "**Toolchain:** ${xcode:-?} · iOS SDKs: ${sdks:-none}" "**Builds with:** $(ci_xcode_line)"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "xcode=$(ci_xcode_slug)" >>"$GITHUB_OUTPUT"
fi
