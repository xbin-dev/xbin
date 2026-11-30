#!/usr/bin/env bash
# native/ios/scripts/ci-pick-xcode.sh [--sdk-min V] [--beta] — print the
# Xcode a build uses (ci-lib.sh ci_pick_xcode): the newest RELEASE Xcode
# under XBIN_XCODE_ROOT (default /Applications) — the newest iOS SDK, then
# the newest version; never a beta, and whichever is selected (xcode-select)
# doesn't matter. In Actions it is also handed to the job's later steps as
# XBIN_XCODE (GITHUB_ENV). None qualifies: an error listing the Xcodes there.
#
#   --sdk-min V   only an Xcode whose iOS SDK is V or newer
#   --beta        a beta when no release qualifies (never for a release
#                 build: release-build.sh refuses one)
#
#   ci-pick-xcode.sh                        the default: what every script uses
#   ci-pick-xcode.sh --sdk-min 27.1 --beta  the iPhone Duo's (D200; ios.yml's duo
#                                           job, mac-remote.sh XBIN_DUO=1): the
#                                           default once it has the iOS 27.1 SDK,
#                                           until then a beta that has it
#   ci-pick-xcode.sh 27.1                   the same (the older form)
set -euo pipefail
# shellcheck source=SCRIPTDIR/ci-lib.sh
. "$(dirname "$0")/ci-lib.sh"

args=()
case ${1:-} in
[0-9]*) args=(--sdk-min "$1" --beta); shift ;;
esac
args+=("$@")
root=${XBIN_XCODE_ROOT:-/Applications}
if ! x=$(ci_pick_xcode ${args[@]+"${args[@]}"}); then
  ci_error "no Xcode in $root qualifies (${args[*]:-a release}); installed (path, iOS SDK, version, build, kind):"
  ci_xcodes >&2 || true
  exit 1
fi
if [ -n "${GITHUB_ENV:-}" ]; then
  echo "XBIN_XCODE=$x" >>"$GITHUB_ENV"
fi
echo "$x"
