#!/usr/bin/env bash
# native/ios/scripts/release-build.sh — archive the app for the App Store and
# export it (or upload it to TestFlight), signed by Xcode's automatic signing
# with an App Store Connect API key: the distribution certificate is Apple's
# cloud-managed one, so no distribution private key is made on this Mac.
# Scaffolding — nothing has been signed with it yet (native/AGENTS.md →
# "Mac mini" → "Signing and releases").
#
# Who and where: the standard user `release` (XBIN_RELEASE_USER), by hand
# over ssh, from its own clean checkout. Never as the CI user (XBIN_CI_USER,
# default ci), never an admin, never from a pull_request- or fork-triggered
# workflow; in Actions at all only with XBIN_RELEASE_FROM_ACTIONS=1 (a
# protected, manually dispatched workflow on a runner of this user — none
# exists).
#
#   release-build.sh --team T --key-id K --issuer I [--upload] [--version V]
#                    [--build N] [--key P] [--out DIR] [--allow-dirty]
#                    [--allow-beta-xcode] [--dry-run]
#
#   --team T        the Apple Developer team id (XBIN_TEAM_ID)
#   --key-id K      the API key's id (XBIN_ASC_KEY_ID)
#   --issuer I      the API keys' issuer id, a UUID (XBIN_ASC_ISSUER_ID)
#   --key P         the key (XBIN_ASC_KEY), default
#                   ~/.appstoreconnect/private_keys/AuthKey_<K>.p8: a file this
#                   user owns, mode 600 (or 400), outside any git checkout
#   --upload        export straight to App Store Connect (TestFlight) instead
#                   of an .ipa here
#   --version V     MARKETING_VERSION (default: project.yml's)
#   --build N       CURRENT_PROJECT_VERSION (default: the UTC time, YYYYMMDDHHMM)
#   --out DIR       default ~/xbin-release/<build>-<commit>, mode 700
#   --allow-dirty   build a tree with uncommitted changes (never for a real release)
#   --allow-beta-xcode  archive with a beta Xcode (a test build: App Store
#                   Connect refuses an upload built with one)
#   --dry-run       the checks, then the commands it would run (nothing built)
#
# The Xcode: XBIN_XCODE, else the newest release Xcode in /Applications
# (ci-lib.sh — whichever xcode-select names doesn't matter): a new Xcode
# unpacked there is used from the next run on, no variable needed. A beta is
# refused before anything is built (--allow-beta-xcode). It says which Xcode
# and iOS SDK it archives with and whether the iPhone Duo code is in (D200:
# every build against the iOS 27.1 SDK or later has it), and checks the
# archive for it: an SDK that should have given it and an archive without it
# stop the run before the export or upload. The archive is signed
# with a development identity before the export re-signs it for
# distribution. That identity lives in a keychain of this script's own,
# ~/Library/Keychains/xbin-signing.keychain-db (XBIN_SIGNING_KEYCHAIN), made
# on the first run with a random password kept in ~/.appstoreconnect
# (mode 600): over ssh, with no desktop session, codesign can't use a key
# in the login keychain (errSecInternalComponent — unlocked or not), but can
# in a keychain like this one. Nothing to unlock by hand.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=SCRIPTDIR/ci-lib.sh
. "$here/ci-lib.sh"

team=${XBIN_TEAM_ID:-} kid=${XBIN_ASC_KEY_ID:-} issuer=${XBIN_ASC_ISSUER_ID:-} key=${XBIN_ASC_KEY:-}
upload=0 version="" build="" out="" allow_dirty=0 allow_beta=0 dry=0
while [ $# -gt 0 ]; do
  case $1 in
  --team) team=${2:?--team needs a value}; shift 2 ;;
  --key-id) kid=${2:?--key-id needs a value}; shift 2 ;;
  --issuer) issuer=${2:?--issuer needs a value}; shift 2 ;;
  --key) key=${2:?--key needs a path}; shift 2 ;;
  --upload) upload=1; shift ;;
  --version) version=${2:?}; shift 2 ;;
  --build) build=${2:?}; shift 2 ;;
  --out) out=${2:?}; shift 2 ;;
  --allow-dirty) allow_dirty=1; shift ;;
  --allow-beta-xcode) allow_beta=1; shift ;;
  --dry-run) dry=1; shift ;;
  -h | --help) sed -n '2,/^set -euo/p' "$0" | sed '$d; s/^# \{0,1\}//'; exit 0 ;;
  *) echo "release-build: unknown argument $1 (--help)" >&2; exit 2 ;;
  esac
done

refuse() { echo "release-build: $*" >&2; exit 2; }
ci_user=${XBIN_CI_USER:-ci}
release_user=${XBIN_RELEASE_USER:-release}
me=$(id -un)

# ---- who, and from where -------------------------------------------------
[ "$(uname -s)" = Darwin ] || refuse "this runs on the Mac (uname: $(uname -s))"
[ "$me" != "$ci_user" ] || refuse "never as the CI user $ci_user: the runner runs code from any pushed branch, and the release key must be out of its reach"
[ "$me" = "$release_user" ] || refuse "run this as $release_user (the standard user that owns the App Store Connect key), not $me"
if dsmemberutil checkmembership -U "$me" -G admin 2>/dev/null | grep -q 'is a member'; then
  refuse "$me is an admin: the release user must be a standard user (System Settings → Users & Groups)"
fi
if [ -n "${GITHUB_ACTIONS:-}" ] || [ -n "${RUNNER_NAME:-}" ]; then
  case ${GITHUB_EVENT_NAME:-} in
  pull_request* | issue_comment | workflow_run)
    refuse "never from a ${GITHUB_EVENT_NAME} workflow: pull requests (forks included) must never reach a release key" ;;
  esac
  [ -z "${GITHUB_HEAD_REF:-}" ] || refuse "never from a pull request's workflow (GITHUB_HEAD_REF=${GITHUB_HEAD_REF})"
  if [ -n "${GITHUB_EVENT_PATH:-}" ] && [ -f "$GITHUB_EVENT_PATH" ] &&
    python3 -c 'import json,sys; e=json.load(open(sys.argv[1])); sys.exit(0 if (e.get("repository") or {}).get("fork") or ((e.get("pull_request") or {}).get("head") or {}).get("repo", {}).get("fork") else 1)' \
      "$GITHUB_EVENT_PATH" 2>/dev/null; then
    refuse "never from a fork's workflow"
  fi
  [ "${XBIN_RELEASE_FROM_ACTIONS:-0}" = 1 ] ||
    refuse "not in a workflow: releases run by hand as $release_user (XBIN_RELEASE_FROM_ACTIONS=1 only for a protected, manually dispatched one)"
fi

# ---- the key and its ids -------------------------------------------------
printf '%s' "$team" | grep -Eq '^[A-Z0-9]{10}$' || refuse "--team: the 10-character team id (developer.apple.com → Membership details), got '${team}'"
printf '%s' "$kid" | grep -Eq '^[A-Z0-9]{10}$' || refuse "--key-id: the API key's 10-character id, got '${kid}'"
printf '%s' "$issuer" | grep -Eqi '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' ||
  refuse "--issuer: the issuer id (a UUID, above the keys in App Store Connect → Users and Access → Integrations), got '${issuer}'"
key=${key:-$HOME/.appstoreconnect/private_keys/AuthKey_$kid.p8}
if [ ! -f "$key" ] || [ -L "$key" ]; then
  refuse "no key file at $key (a regular file, not a link — native/AGENTS.md → Mac mini says how to put it there)"
fi
file_owner() { stat -c %U "$1" 2>/dev/null || stat -f %Su "$1"; }
file_mode() { stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"; }
[ "$(file_owner "$key")" = "$me" ] || refuse "$key belongs to $(file_owner "$key"), not $me"
case $(file_mode "$key") in
600 | 400) ;;
*) refuse "$key is mode $(file_mode "$key"): chmod 600 (only $me may read it)" ;;
esac
keydir=$(cd "$(dirname "$key")" && pwd)
case $(file_mode "$keydir") in
700 | 500) ;;
*) ci_warn "$keydir is mode $(file_mode "$keydir"): chmod 700 keeps other users from even listing it" ;;
esac
if git -C "$keydir" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  refuse "$key is inside a git checkout ($(git -C "$keydir" rev-parse --show-toplevel)): keep it in ~/.appstoreconnect/private_keys"
fi

# ---- the tree ------------------------------------------------------------
cd "$XBIN_REPO"
commit=$(git rev-parse --short=12 HEAD 2>/dev/null) || refuse "$XBIN_REPO is not a git checkout"
if [ -n "$(git status --porcelain 2>/dev/null)" ] && [ "$allow_dirty" = 0 ]; then
  refuse "the tree has uncommitted changes: release from a clean checkout of a tag (--allow-dirty for a test build)"
fi
build=${build:-$(date -u +%Y%m%d%H%M)}
printf '%s' "$build" | grep -Eq '^[0-9]+(\.[0-9]+){0,2}$' || refuse "--build: digits and dots, got '$build'"
[ -z "$version" ] || printf '%s' "$version" | grep -Eq '^[0-9]+(\.[0-9]+){0,2}$' || refuse "--version: like 1.2.3, got '$version'"
out=${out:-$HOME/xbin-release/$build-$commit}

# ---- the Xcode -------------------------------------------------------------
# ci-lib.sh has set DEVELOPER_DIR: the newest release Xcode, or XBIN_XCODE,
# which wins here over a DEVELOPER_DIR from the environment too.
if [ -n "${XBIN_XCODE:-}" ]; then export DEVELOPER_DIR=${XBIN_XCODE%/}/Contents/Developer; fi
xcodebuild -version >/dev/null 2>&1 || refuse "no working xcodebuild (XBIN_XCODE, or an Xcode in /Applications)"
xcode_app=$(ci_xcode_app)
sdk=$(ci_sdk_version)
xcode_line=$(ci_xcode_line)
if [ -n "$xcode_app" ] && ci_xcode_beta "$xcode_app"; then
  [ "$allow_beta" = 1 ] ||
    refuse "$xcode_app is a beta Xcode (its name says so): App Store Connect refuses an upload built with one. Install the release beside it (native/AGENTS.md → Mac mini → A new Xcode) — this script then uses it with no variable — or, for a test build nobody uploads, --allow-beta-xcode"
  ci_warn "archiving with a beta Xcode ($xcode_app, --allow-beta-xcode): App Store Connect refuses to take such a build"
fi
duo_sdk=0
if ci_duo_sdk "$sdk"; then duo_sdk=1; else
  ci_warn "the iOS SDK is ${sdk:-unknown}: this build has no iPhone Duo code (the vertical bar needs the iOS $XBIN_DUO_SDK SDK or later — install the newest release Xcode, native/AGENTS.md → Mac mini → A new Xcode)"
fi
# Non-interactive ssh sessions skip the login profile: Homebrew's PATH
# (mac-setup.sh installs xcodegen there). Appended, never prepended: the
# export runs rsync by name, and Homebrew's (3.x) in front of the system's
# fails it ("exportArchive Copy failed": rsync syntax or usage error).
path_extra=${XBIN_MAC_PATH_PREFIX-/opt/homebrew/bin:/usr/local/bin}
if [ -n "$path_extra" ]; then PATH="$PATH:$path_extra"; fi
export PATH
command -v xcodegen >/dev/null 2>&1 || refuse "xcodegen not found (brew install xcodegen, as mac-setup.sh does)"

auth=(-allowProvisioningUpdates -authenticationKeyPath "$key" -authenticationKeyID "$kid" -authenticationKeyIssuerID "$issuer")
# As in CI: xcodebuild otherwise stops at "Validate plug-in" — the trust
# prompt Xcode's UI shows. The one plugin is SwiftTerm's build-info
# generator; project.yml pins SwiftTerm to an exact version, so a release
# never runs a plugin nobody looked at, and Xcode sandboxes its commands.
trust=(-skipPackagePluginValidation -skipMacroValidation)
settings=(DEVELOPMENT_TEAM="$team" CODE_SIGN_STYLE=Automatic CURRENT_PROJECT_VERSION="$build")
[ -z "$version" ] || settings+=(MARKETING_VERSION="$version")
destination="export"
[ "$upload" = 0 ] || destination="upload"

echo "release-build: $commit, build $build${version:+, version $version}, team $team, key $kid → $destination"
echo "               as $me, into $out"
echo "               with $xcode_line"

# A distribution identity in this keychain would be used instead of the
# cloud-managed certificate — and is a distribution private key on disk.
if security find-identity -v -p codesigning "$HOME/Library/Keychains/login.keychain-db" \
  "${XBIN_SIGNING_KEYCHAIN:-$HOME/Library/Keychains/xbin-signing.keychain-db}" 2>/dev/null | grep -q 'Apple Distribution'; then
  ci_warn "an Apple Distribution identity is in $me's keychain: delete it (Keychain Access) so the export uses the cloud-managed certificate and no distribution key stays on this Mac"
fi

if [ "$dry" = 1 ]; then
  echo "dry run — would sign with the keychain ${XBIN_SIGNING_KEYCHAIN:-$HOME/Library/Keychains/xbin-signing.keychain-db} and run, in $XBIN_REPO/native/ios:"
  echo "  xcodegen generate --spec project.yml"
  echo "  xcodebuild archive -project Xbin.xcodeproj -scheme Xbin -configuration Release -destination generic/platform=iOS -archivePath $out/Xbin.xcarchive -derivedDataPath $out/derived ${trust[*]} ${auth[*]} ${settings[*]}"
  echo "  xcodebuild -exportArchive -archivePath $out/Xbin.xcarchive -exportPath $out/export -exportOptionsPlist $out/ExportOptions.plist ${auth[*]}"
  exit 0
fi

umask 077

# ---- the signing keychain ------------------------------------------------
# Only the development identity xcodebuild makes for the archive (it can't
# publish anything; distribution is Apple's cloud-managed certificate) and
# Apple's public WWDR intermediates live here. Its password sits next to
# the API key, which is worth more. For the build it is the user's only
# keychain and the default one — so xcodebuild uses, or makes, the identity
# here and not in the login keychain — and both come back on exit.
kc=${XBIN_SIGNING_KEYCHAIN:-$HOME/Library/Keychains/xbin-signing.keychain-db}
kcpass_file=$HOME/.appstoreconnect/signing-keychain.pass
if [ ! -f "$kc" ]; then
  [ ! -f "$kcpass_file" ] || refuse "$kcpass_file exists but $kc doesn't: remove the stale password file to start over"
  head -c 24 /dev/urandom | base64 >"$kcpass_file"
  chmod 600 "$kcpass_file"
  security create-keychain -p "$(cat "$kcpass_file")" "$kc"
  echo "release-build: made the signing keychain $kc"
fi
[ -f "$kcpass_file" ] || refuse "$kc exists but its password file $kcpass_file doesn't: security delete-keychain $kc to start over"
case $(file_mode "$kcpass_file") in
600 | 400) ;;
*) refuse "$kcpass_file is mode $(file_mode "$kcpass_file"): chmod 600" ;;
esac
kcpass=$(cat "$kcpass_file")
security unlock-keychain -p "$kcpass" "$kc"
security set-keychain-settings -l -u -t 7200 "$kc"
# The intermediates (public certs; an "already exists" is fine): Apple's
# current WWDR CAs, G3–G6 from apple.com/certificateauthority, kept next to
# this script — a user who never logged in to the desktop has no login
# keychain for Xcode to have put them in, and the System keychain holds
# only the first one, expired in 2023 — and any the keychains Xcode uses
# have.
wwdr=$(mktemp "${TMPDIR:-/tmp}/wwdr.XXXXXX")
cat "$here/apple-wwdr-intermediates.crt" >"$wwdr"
security find-certificate -a -c "Apple Worldwide Developer Relations" -p \
  "$HOME/Library/Keychains/login.keychain-db" /Library/Keychains/System.keychain >>"$wwdr" 2>/dev/null || true
if [ -s "$wwdr" ]; then security import "$wwdr" -k "$kc" -t cert -f pemseq >/dev/null 2>&1 || true; fi
rm -f "$wwdr"
kc_list=()
while IFS= read -r l; do
  l=${l#"${l%%[![:space:]]*}"}
  l=${l#\"}
  l=${l%\"}
  [ -n "$l" ] && kc_list+=("$l")
done < <(security list-keychains -d user)
# (none for a user who never logged in to the desktop: nothing to put back)
kc_default=$(security default-keychain -d user 2>/dev/null | sed 's/^[[:space:]]*"//; s/"$//') || kc_default=""
kc_restore() {
  security list-keychains -d user -s ${kc_list[@]+"${kc_list[@]}"} || true
  [ -z "$kc_default" ] || security default-keychain -d user -s "$kc_default" || true
  security lock-keychain "$kc" || true
}
trap kc_restore EXIT
security list-keychains -d user -s "$kc"
security default-keychain -d user -s "$kc"
# codesign may use the key without a prompt (a no-op before the first
# identity exists; the archive below retries once after making one).
kc_partition() { security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$kcpass" "$kc" >/dev/null 2>&1 || true; }
kc_partition

mkdir -p "$out"
chmod 700 "$out"
cat >"$out/ExportOptions.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>method</key>
	<string>app-store-connect</string>
	<key>destination</key>
	<string>$destination</string>
	<key>teamID</key>
	<string>$team</string>
	<key>signingStyle</key>
	<string>automatic</string>
	<key>uploadSymbols</key>
	<true/>
	<key>manageAppVersionAndBuildNumber</key>
	<false/>
</dict>
</plist>
EOF

cd native/ios
proj=""
ci_project
ci_metal
archive() {
  ci_xcodebuild "$out/archive.log" archive -project "$proj" -scheme Xbin -configuration Release \
    -destination generic/platform=iOS -archivePath "$out/Xbin.xcarchive" -derivedDataPath "$out/derived" \
    "${trust[@]}" "${auth[@]}" "${settings[@]}"
}
# A first run makes the development identity and its profiles mid-build,
# and trips over both: the new key can't be used without a prompt yet
# (errSecInternalComponent), and a profile the build planned with was
# replaced by a newer one ("Build input file cannot be found: …
# .mobileprovision"). Both pass on a second try — at most two retries.
tries=0
until archive; do
  tries=$((tries + 1))
  # Apple keeps one development certificate per Mac: one whose key sits
  # elsewhere (the login keychain, from before this keychain existed) must
  # go before xcodebuild makes the one here.
  if grep -q 'Revoke certificate' "$out/archive.log" 2>/dev/null; then
    refuse "this Mac already has an Apple Development certificate whose key isn't in $kc (made outside this script): revoke it — developer.apple.com → Certificates, Identifiers & Profiles → Certificates — and run this again; the next run makes the new one in $kc"
  fi
  [ "$tries" -le 2 ] || refuse "the archive failed (see $out/archive.log)"
  if grep -q errSecInternalComponent "$out/archive.log" 2>/dev/null; then
    echo "release-build: a new signing identity — letting codesign use its key, then archiving again"
    kc_partition
  elif grep -q 'Build input file cannot be found: .*\.mobileprovision' "$out/archive.log" 2>/dev/null; then
    echo "release-build: a provisioning profile was replaced mid-build — archiving again"
  else
    refuse "the archive failed (see $out/archive.log)"
  fi
  rm -rf "$out/Xbin.xcarchive"
done
[ -d "$out/Xbin.xcarchive" ] || refuse "no archive at $out/Xbin.xcarchive (see $out/archive.log)"
# The iPhone Duo code: there whenever the SDK has its APIs, or nothing leaves.
archived=$out/Xbin.xcarchive/Products/Applications/Xbin.app
if ci_duo_linked "$archived"; then
  echo "release-build: the archive has the iPhone Duo code (iOS SDK $sdk)"
elif [ "$duo_sdk" = 1 ]; then
  refuse "the iOS SDK is $sdk, yet the archive has no iPhone Duo code (no axisBehavior in $archived): the gate in XbinRenderer's VerticalBar.swift no longer matches this SDK (D275) — nothing exported or uploaded"
else
  echo "release-build: the archive has no iPhone Duo code (iOS SDK ${sdk:-?})"
fi
ci_xcodebuild "$out/export.log" -exportArchive -archivePath "$out/Xbin.xcarchive" -exportPath "$out/export" \
  -exportOptionsPlist "$out/ExportOptions.plist" "${auth[@]}"
rm -rf "$out/derived"

if security find-identity -v -p codesigning "$kc" 2>/dev/null | grep -q 'Apple Distribution'; then
  ci_warn "the export left an Apple Distribution identity in $me's keychain (the key had no cloud-signing access?): delete it, and check the key's role (native/AGENTS.md → Mac mini)"
fi
if [ "$upload" = 1 ]; then
  echo "release-build: uploaded build $build to App Store Connect (TestFlight processes it next); archive and logs in $out"
else
  ipa=$(find "$out/export" -maxdepth 1 -name '*.ipa' 2>/dev/null | head -n 1 || true)
  [ -n "$ipa" ] || refuse "no .ipa in $out/export (see $out/export.log)"
  echo "release-build: $ipa ($(ci_sha256 <"$ipa"))"
fi
