# shellcheck shell=bash
# native/ios/scripts/ci-lib.sh — helpers the ci-*.sh scripts source. They
# work the same in GitHub Actions (log groups, annotations, the step
# summary) and in a plain shell (a Mac over ssh): outside Actions the
# workflow commands degrade to plain lines.
#
# Bash 3.2 (macOS's /bin/bash): no mapfile, no associative arrays, no
# ${var,,}, and "${arr[@]}" of an empty array under `set -u` is an error.
#
# pipefail (every script here): a pipeline whose status counts never has a
# reader that stops before its input ends — grep -q, head, awk's exit, sed's
# q. The writer, still writing, dies of SIGPIPE and its 141 becomes the
# pipeline's status: a match read as none, a value thrown away (bash's own
# printf writes a line at a time into a pipe). Read to the end (sed -n 1p,
# an awk flag), or feed the reader a variable (<<<"$text").

# The repository root, from this file's location.
XBIN_REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)
export XBIN_REPO

# Where results go (uploaded as artifacts): $XBIN_CI_OUT, default
# $RUNNER_TEMP/xbin-ci. DerivedData lives beside it, never inside it.
XBIN_CI_OUT=${XBIN_CI_OUT:-${RUNNER_TEMP:-${TMPDIR:-/tmp}}/xbin-ci}
XBIN_CI_DERIVED=${XBIN_CI_DERIVED:-${RUNNER_TEMP:-${TMPDIR:-/tmp}}/xbin-derived}
# SwiftPM's clones (SourcePackages) for every xcodebuild of a job: one
# directory, next to the DerivedData, so a cache (ci-cache.sh) holds both.
XBIN_CI_SPM=${XBIN_CI_SPM:-$XBIN_CI_DERIVED/SourcePackages}
export XBIN_CI_OUT XBIN_CI_DERIVED XBIN_CI_SPM

in_actions() { [ "${GITHUB_ACTIONS:-}" = true ]; }

# ---- the Xcode -----------------------------------------------------------
# Every script that sources this builds with the same Xcode — DEVELOPER_DIR,
# set here for the script and all it runs (`mac-remote.sh build`/`run`/`e2e`
# call the scripts directly, so ci-toolchain.sh alone can't decide it; they
# once built with the Mac's default though XBIN_XCODE said the beta,
# 2026-10-26). In this order:
#   1. a DEVELOPER_DIR already set (Actions: ci-toolchain.sh hands its choice
#      to the job's later steps that way);
#   2. XBIN_XCODE, an Xcode .app;
#   3. the newest RELEASE Xcode under XBIN_XCODE_ROOT (default /Applications)
#      — the newest iOS SDK, then the newest version (ci_pick_xcode) — never
#      a beta, and not merely the selected one: an Xcode unpacked beside the
#      others is used from the next run on, xcode-select untouched (that is
#      the admin's, changed once the new one has proven itself; D275);
#   4. no Xcode there (Linux, a dry run): nothing — xcode-select's.

# ci_vkey <version> — a dotted version as text that sorts as the version
# does: 27.2 → 000027000002000000000000 (four parts, six digits each).
ci_vkey() { printf '%s\n' "$1" | awk -F. '{ printf "%06d%06d%06d%06d\n", $1 + 0, $2 + 0, $3 + 0, $4 + 0 }'; }
# ci_version_ge <a> <b> — version a is b or newer.
ci_version_ge() { [[ ! "$(ci_vkey "$1")" < "$(ci_vkey "$2")" ]]; }

# ci_plist_string <XML plist> <key> — the string of a key (Xcode's
# Contents/version.plist is XML); nothing when there is none.
ci_plist_string() {
  [ -f "$1" ] || return 0
  awk -v k="<key>$2</key>" '
    f && match($0, /<string>[^<]*<\/string>/) { print substr($0, RSTART + 8, RLENGTH - 17); exit }
    index($0, k) {
      f = 1
      $0 = substr($0, index($0, k) + length(k))
      if (match($0, /<string>[^<]*<\/string>/)) { print substr($0, RSTART + 8, RLENGTH - 17); exit }
    }' "$1"
}

# ci_xcode_sdk <Xcode.app> — the newest iOS SDK it carries ("27.2", from
# its SDKs' directory names); nothing for none.
ci_xcode_sdk() {
  local s v best=""
  for s in "${1%/}"/Contents/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS[0-9]*.sdk; do
    [ -d "$s" ] || continue
    v=${s##*/iPhoneOS}
    v=${v%.sdk}
    if [ -z "$best" ] || ! ci_version_ge "$best" "$v"; then best=$v; fi
  done
  printf '%s\n' "$best"
}

# ci_xcode_beta <Xcode.app> — true for a beta. Nothing inside an Xcode says
# so (the 27.1 beta, 27A9269, has the release's licence type, GM, version
# keys and icon), so its name does, or the name of what a link points to:
# Apple's beta downloads unpack as Xcode-beta.app, the hosted runners' are
# Xcode_<v>_beta.app (their Xcode_<v>.app may be a link to one), xcodes
# names them …-Beta…. A beta renamed Xcode.app passes for a release — and
# App Store Connect refuses what it builds.
ci_xcode_beta() {
  local a=${1%/} real
  real=$a
  if [ -L "$a" ]; then real=$(cd "$a" 2>/dev/null && pwd -P) || real=$a; fi
  case "$(basename "$a") $(basename "$real")" in *[Bb][Ee][Tt][Aa]*) return 0 ;; esac
  return 1
}

# ci_xcodes — every Xcode under XBIN_XCODE_ROOT (default /Applications) with
# an iOS SDK, the best first: the newest iOS SDK, then the newest version,
# then a directory before a link to one. A line each, tab-separated:
# <path> <iOS SDK> <version> <build> <release|beta>.
ci_xcodes() {
  local root=${XBIN_XCODE_ROOT:-/Applications} a sdk v b kind real
  for a in "$root"/Xcode*.app; do
    [ -d "$a" ] || continue
    sdk=$(ci_xcode_sdk "$a")
    [ -n "$sdk" ] || continue
    v=$(ci_plist_string "$a/Contents/version.plist" CFBundleShortVersionString)
    b=$(ci_plist_string "$a/Contents/version.plist" ProductBuildVersion)
    kind=release
    if ci_xcode_beta "$a"; then kind=beta; fi
    real=1
    if [ -L "$a" ]; then real=0; fi
    printf '%s%s%s\t%s\t%s\t%s\t%s\t%s\n' "$(ci_vkey "$sdk")" "$(ci_vkey "${v:-0}")" "$real" "$a" "$sdk" "${v:-?}" "${b:-?}" "$kind"
  done | LC_ALL=C sort -r -t "$(printf '\t')" -k1,1 | cut -f2-
}

# ci_pick_xcode [--sdk-min V] [--beta] — the path of the best Xcode
# (ci_xcodes) that is a release; with --sdk-min, the best whose iOS SDK is V
# or newer; with --beta, the best beta when no release qualifies. Status 1
# and nothing printed when none does.
# shellcheck disable=SC2120 # ci-pick-xcode.sh and mac-remote.sh pass them
ci_pick_xcode() {
  local beta=0 min="" path sdk kind pick="" beta_pick="" tab
  tab=$(printf '\t')
  while [ $# -gt 0 ]; do
    case $1 in
    --beta) beta=1; shift ;;
    --sdk-min) min=${2:?--sdk-min needs a version}; shift 2 ;;
    *) echo "ci_pick_xcode: unknown argument $1" >&2; return 2 ;;
    esac
  done
  while IFS=$tab read -r path sdk _ _ kind; do
    [ -n "$path" ] || continue
    if [ -n "$min" ] && ! ci_version_ge "$sdk" "$min"; then continue; fi
    if [ "$kind" = release ]; then
      pick=$path
      break
    fi
    [ -n "$beta_pick" ] || beta_pick=$path
  done <<EOF
$(ci_xcodes)
EOF
  if [ -z "$pick" ] && [ "$beta" = 1 ]; then pick=$beta_pick; fi
  [ -n "$pick" ] || return 1
  printf '%s\n' "$pick"
}

# ci_xcode_app — the Xcode.app this script builds with (DEVELOPER_DIR's,
# else xcode-select's); nothing when neither is an Xcode.app.
ci_xcode_app() {
  local d=${DEVELOPER_DIR:-}
  [ -n "$d" ] || d=$(xcode-select -p 2>/dev/null || true)
  d=${d%/}
  case $d in *.app/Contents/Developer) printf '%s\n' "${d%/Contents/Developer}" ;; esac
}

# ci_sdk_version — the version of the iOS SDK builds use ("27.2"); nothing
# when xcodebuild can't say.
ci_sdk_version() {
  local v
  v=$(xcodebuild -version -sdk iphoneos SDKVersion 2>/dev/null | tail -n 1 | tr -d ' ') || v=""
  case $v in [0-9]*) printf '%s\n' "$v" ;; esac
}

# The iPhone Duo code (D200: the vertical bar, the hinge's panes, the
# folded terminal) is in every build against the iOS 27.1 SDK or later and in
# no other: its gate is XbinRenderer's VerticalBar.swift, which reads the
# SDK's own SwiftUI version (D275) — no setting turns it on or off.
XBIN_DUO_SDK=27.1
# ci_duo_sdk <iOS SDK version> — true when that SDK has the Duo's APIs.
ci_duo_sdk() { [ -n "${1:-}" ] && ci_version_ge "$1" "$XBIN_DUO_SDK"; }
# ci_duo_linked <Xbin.app> — true when a built app has the Duo code: the
# vertical bar's SwiftUI call, axisBehavior, among the symbols of its binary
# (or of a Debug build's Xbin.debug.dylib).
ci_duo_linked() {
  local f
  for f in "${1%/}/Xbin" "${1%/}/Xbin.debug.dylib"; do
    if [ -f "$f" ] && LC_ALL=C grep -a -q axisBehavior "$f"; then return 0; fi
  done
  return 1
}

# ci_xcode_line — what the build uses, in a line: the Xcode (version, build,
# release or beta, where), its iOS SDK and whether the Duo code is in.
ci_xcode_line() {
  local app ver v b sdk kind=release duo
  app=$(ci_xcode_app)
  # all of it, then the lines (the header's pipefail note: an awk that
  # stopped at its line, fed by xcodebuild, cost the version — "Xcode ?")
  ver=$(xcodebuild -version 2>/dev/null) || ver=""
  v=$(awk '/^Xcode /{ print $2; exit }' <<<"$ver")
  b=$(awk '/^Build version /{ print $3; exit }' <<<"$ver")
  sdk=$(ci_sdk_version)
  if [ -n "$app" ] && ci_xcode_beta "$app"; then kind=beta; fi
  if ci_duo_sdk "$sdk"; then duo="the iPhone Duo code is in"
  else duo="no iPhone Duo code (it needs the iOS $XBIN_DUO_SDK SDK or later)"; fi
  printf 'Xcode %s (%s, %s) at %s, iOS SDK %s: %s\n' "${v:-?}" "${b:-?}" "$kind" "${app:-?}" "${sdk:-?}" "$duo"
}

if [ -z "${DEVELOPER_DIR:-}" ]; then
  if [ -n "${XBIN_XCODE:-}" ]; then
    if [ -d "${XBIN_XCODE%/}/Contents/Developer" ]; then DEVELOPER_DIR="${XBIN_XCODE%/}/Contents/Developer"; fi
  elif ci_x=$(ci_pick_xcode 2>/dev/null); then
    DEVELOPER_DIR="$ci_x/Contents/Developer"
  fi
  unset ci_x
  if [ -n "${DEVELOPER_DIR:-}" ]; then export DEVELOPER_DIR; fi
fi

ci_group() { if in_actions; then echo "::group::$*"; else echo ">> $*"; fi; }
ci_endgroup() { if in_actions; then echo "::endgroup::"; fi; }
ci_notice() { if in_actions; then echo "::notice::$*"; else echo "notice: $*"; fi; }
ci_warn() { if in_actions; then echo "::warning::$*"; else echo "warning: $*" >&2; fi; }
ci_error() { if in_actions; then echo "::error::$*"; else echo "error: $*" >&2; fi; }

# ci_summary line… — append Markdown to the job's summary page (no-op
# outside Actions).
ci_summary() {
  if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    printf '%s\n' "$@" >>"$GITHUB_STEP_SUMMARY"
  fi
}

# ci_udid <destination> — the id= part of "platform=iOS Simulator,id=<UDID>".
ci_udid() {
  case $1 in
  *id=*) printf '%s\n' "${1##*id=}" | cut -d, -f1 ;;
  *) return 1 ;;
  esac
}

# ci_timeout <seconds> <command…> — run command; kill it after <seconds>
# (status 124). macOS ships no timeout(1).
ci_timeout() {
  local secs=$1 waited=0 pid
  shift
  "$@" &
  pid=$!
  while kill -0 "$pid" 2>/dev/null; do
    if [ "$waited" -ge "$secs" ]; then
      kill "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
      return 124
    fi
    sleep 1
    waited=$((waited + 1))
  done
  wait "$pid"
}

# ci_xcodebuild <logfile> <xcodebuild args…> — run xcodebuild, keep the
# full log in <logfile> (uploaded next to the .xcresult), and show it
# through xcbeautify when the runner has it (XCBEAUTIFY=0 turns that off);
# in Actions its github-actions renderer turns errors into annotations.
# Returns xcodebuild's status.
ci_xcodebuild() {
  local log=$1
  shift
  mkdir -p "$(dirname "$log")"
  echo "+ xcodebuild $*"
  if [ "${XCBEAUTIFY:-1}" = 0 ] || ! command -v xcbeautify >/dev/null 2>&1; then
    NSUnbufferedIO=YES xcodebuild "$@" 2>&1 | tee "$log"
    return
  fi
  local help
  help=$(xcbeautify --help 2>&1 || true)
  case $help in
  *--renderer*)
    if in_actions; then
      NSUnbufferedIO=YES xcodebuild "$@" 2>&1 | tee "$log" | xcbeautify --renderer github-actions
      return
    fi
    ;;
  esac
  NSUnbufferedIO=YES xcodebuild "$@" 2>&1 | tee "$log" | xcbeautify
}

# ci_schemes [xcodebuild -list args…] — the scheme names `xcodebuild -list`
# prints (run in the current directory: a package, or pass -project), one
# per line; ci_schemes_in parses that output from stdin (tested on Linux).
ci_schemes() { xcodebuild -list "$@" 2>/dev/null | ci_schemes_in; }
ci_schemes_in() {
  # to the end of its input, past the section (f = 2): never a SIGPIPE for
  # the xcodebuild that feeds it (the header's pipefail note)
  awk 'f == 1 { sub(/^[ \t]+/, ""); if ($0 == "") f = 2; else print } f == 0 && /^[ \t]*Schemes:[ \t]*$/ { f = 1 }'
}

# ci_content_mtimes <path>… — give every file git tracks under <path>
# (relative to the repository) an mtime that is a function of its content
# (its blob id): the same bytes get the same mtime in every checkout,
# different bytes a different one (1 in ~4.6e8 collides). A fresh checkout
# stamps every file "now", so a DerivedData restored from a cache
# (ci-cache.sh) would recompile every source: Xcode's build system and the
# Swift driver decide by mtime (and size), not content. Outside a git
# checkout it does nothing. Prints how many files it stamped.
ci_content_mtimes() {
  local n=0 stamp path
  if ! git -C "$XBIN_REPO" rev-parse --git-dir >/dev/null 2>&1; then
    echo 0
    return 0
  fi
  while read -r stamp path; do
    [ -n "$path" ] && [ -f "$XBIN_REPO/$path" ] || continue
    TZ=UTC touch -t "$stamp" "$XBIN_REPO/$path"
    n=$((n + 1))
  done <<EOF
$(git -C "$XBIN_REPO" -c core.quotePath=false ls-files -s -- "$@" | ci_content_stamps)
EOF
  echo "$n"
}
# ci_content_stamps — `git ls-files -s` lines on stdin → "<touch -t stamp>
# <path>": the blob id's first 8 hex digits spread over 2001–2016 × month
# × day 1–28 × hour × minute × second (UTC) — past dates, so no tool sees
# a file from the future. Tested on Linux (ci-dry-test.sh).
ci_content_stamps() {
  awk -F'\t' '{
    split($1, m, " "); h = m[2]; v = 0
    for (i = 1; i <= 8; i++) v = v * 16 + index("0123456789abcdef", substr(h, i, 1)) - 1
    y = 2001 + v % 16; v = int(v / 16)
    mo = 1 + v % 12; v = int(v / 12)
    d = 1 + v % 28; v = int(v / 28)
    hh = v % 24; v = int(v / 24)
    mi = v % 60; v = int(v / 60)
    printf "%04d%02d%02d%02d%02d.%02d %s\n", y, mo, d, hh, mi, v % 60, $2
  }'
}

# ci_sha256 — the SHA-256 of stdin, hex (macOS: shasum; Linux: sha256sum).
ci_sha256() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 | cut -d' ' -f1
  else
    sha256sum | cut -d' ' -f1
  fi
}

# ci_xcode_slug — "27.0-27A266a" from `xcodebuild -version` (cache keys, the
# self-hosted cache directory); "unknown" when xcodebuild says nothing.
ci_xcode_slug() {
  local v
  v=$(xcodebuild -version 2>/dev/null | awk '/^Xcode /{x=$2} /^Build version /{b=$3} END{if (x != "") print x (b != "" ? "-" b : "")}')
  printf '%s\n' "${v:-unknown}"
}

# ci_signing — sets CI_SIGN, the code-signing settings an app build gets,
# from XBIN_SIGNING:
#   none   (default) CODE_SIGNING_ALLOWED=NO: nothing is signed (what CI
#          needs to compile; no team, no identity)
#   adhoc  "Sign to Run Locally" (identity -, no team, no profile): what a
#          simulator run needs so the app's entitlements (the Keychain)
#          apply — mac-remote.sh's run and e2e
# shellcheck disable=SC2034 # CI_SIGN is for the caller
ci_signing() {
  case ${XBIN_SIGNING:-none} in
  none) CI_SIGN=(CODE_SIGNING_ALLOWED=NO) ;;
  adhoc) CI_SIGN=(CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= PROVISIONING_PROFILE_SPECIFIER=) ;;
  *)
    ci_error "XBIN_SIGNING=${XBIN_SIGNING}: expected none or adhoc"
    return 1
    ;;
  esac
}

# ci_conditions — sets CI_COND, the build settings that add Swift
# compilation conditions from XBIN_SWIFT_CONDITIONS (space-separated; ios.yml's
# env sets it, empty by default). Empty → none. (The iPhone Duo code needs
# none: it follows the SDK, D275.)
# shellcheck disable=SC2034 # CI_COND is for the caller
ci_conditions() {
  CI_COND=()
  local c=${XBIN_SWIFT_CONDITIONS:-}
  c=$(printf '%s' "$c" | tr -s ' ' | sed 's/^ //; s/ $//')
  [ -z "$c" ] || CI_COND=("SWIFT_ACTIVE_COMPILATION_CONDITIONS=\$(inherited) $c")
}

# ci_project — in native/ios: `xcodegen generate` (project.yml → the
# .xcodeproj, never committed), then set proj to the one .xcodeproj there.
# A second one (a committed or stale project) is an error.
ci_project() {
  command -v xcodegen >/dev/null 2>&1 || {
    ci_error "xcodegen not found (native/ios/scripts/ci-xcodegen.sh, or brew install xcodegen)"
    return 1
  }
  ci_group "xcodegen generate"
  xcodegen generate --spec project.yml || { ci_endgroup; return 1; }
  ci_endgroup
  # XcodeGen names the project after project.yml's `name:`; a fresh
  # checkout holds exactly the one it just generated.
  proj=""
  local p
  for p in *.xcodeproj; do
    if [ -d "$p" ]; then
      if [ -n "$proj" ]; then
        ci_error "several .xcodeproj in native/ios ($proj, $p) — is one committed? (native/AGENTS.md: never commit it)"
        return 1
      fi
      proj=$p
    fi
  done
  [ -n "$proj" ] || { ci_error "xcodegen generated no .xcodeproj in native/ios"; return 1; }
}

# ci_metal — SwiftTerm compiles a Metal shader; since Xcode 26 the Metal
# toolchain is a separate component that runner images may lack ("cannot
# execute tool 'metal' due to missing Metal Toolchain"). Nothing to do when
# `xcrun metal` works; else fetch it. A failed fetch is only a warning: the
# build that needs it says what broke.
ci_metal() {
  ci_group "Metal toolchain"
  if xcrun metal --version >/dev/null 2>&1; then
    xcrun metal --version 2>&1 | sed -n 1p
  else
    echo "missing — xcodebuild -downloadComponent MetalToolchain"
    ci_timeout 900 xcodebuild -downloadComponent MetalToolchain ||
      ci_warn "xcodebuild -downloadComponent MetalToolchain failed; SwiftTerm's shader will not compile"
  fi
  ci_endgroup
}
