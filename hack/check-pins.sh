#!/usr/bin/env bash
# hack/check-pins.sh — guard the pinned inputs that rot silently: vendored
# frontend files edited by hand, Go versions that drift apart between the
# files that state one, or that are no longer the newest, an Alpine release
# ageing out of support (the 3.20 pin sat four months past EOL before anyone
# noticed), a Go or traefik tarball URL that stops being served. Run by
# deploy/publish-release.sh before every release build and by `make check`
# (offline part); runnable standalone any time.
#
#   hack/check-pins.sh [--offline] [--strict]
#     --offline   only the checks that need no network (make pins-offline)
#     --strict    warnings are fatal too
#
# Offline:
#   1. web/vendor ↔ hack/vendor.sha256 (every file listed, fonts/ included,
#      every hash matches)
#   2. Go versions agree: go.mod, go.work and our other modules, what
#      install.sh brings and replaces, the base image's
#      (docker/rootfs.Dockerfile), the one docs/elements.md names; CI installs
#      go.mod's; the base image's satisfies every go.mod.tile / sdk / example
#      `go` directive, since terminals build tiles with it; gocryptfs's builder
#      has no older one than go.mod
#   3. alpine pins agree across hack/build-*.sh and deploy/install.sh
#   3b. the rootfs's pinned builds: Playwright (the preview browser) and
#      OpenSSH (version + a SHA-256 the build checks, D296)
#   3c. the traefik of the public HTTPS tile: its setup checks a SHA-256 for
#      each processor before it unpacks anything
#   4. prebuilt helpers: hack/helpers.sha256 is well-formed, and each helper
#      group's current key is published for amd64 (the CI arch) — WARN when
#      not: CI and `make helpers` build that group from source until a
#      maintainer runs `make helpers-publish`; never blocks a PR or release
# Online:
#   5. currency — pinned distro releases vs the endoflife.date API:
#      FAIL past EOL, WARN within 60 days (API unreachable = warn, not fail);
#      Go vs go.dev's list, traefik vs its latest release: WARN when a newer
#      stable one is out (a traefik of 2024 was in the tile until the end of 2026)
#   6. reachability — Alpine APKINDEX (both arches), the pinned Go tarballs,
#      the Firecracker release + guest kernel tarball + its guest config (D89),
#      the QEMU tarball + vhost-device-vsock crate of emulated VMs
#      (installer + rootfs-baked toolchain), the rootfs's OpenSSH tarball,
#      the traefik release tarball the
#      builtin tile's setup script downloads (its two sums against the
#      release's own list), and each published helper
#      set's object in the helpers bucket
#   4b. gocryptfs's build (it handles the keys of people's homes, D254):
#      its two sources carry a module hash and a commit, and its builder
#      image a digest — WARN while BUILDER_DIGEST in hack/build-gocryptfs.sh
#      is empty (publishing a set built from it is refused there)
#
# GNU date required (date -d) — fine everywhere we build releases (Linux).
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
STRICT=0 OFFLINE=0
for a in "$@"; do
  case "$a" in
    --strict) STRICT=1 ;;
    --offline) OFFLINE=1 ;;
    -h|--help) sed -n '2,50p' "$0"; exit 0 ;;
    *) echo "unknown flag: $a" >&2; exit 2 ;;
  esac
done

fails=0 warns=0
ok()   { printf '  \342\234\223 %s\n' "$*"; }
warn() { printf '  ! %s\n' "$*"; warns=$((warns + 1)); }
fail() { printf '  \342\234\227 %s\n' "$*"; fails=$((fails + 1)); }

head_ok() { curl -fsIL -o /dev/null --max-time 20 "$1"; }
eol_of()  { curl -fsSL --max-time 20 "https://endoflife.date/api/$1/$2.json" 2>/dev/null | sed -n 's/.*"eol":"\([0-9-]*\)".*/\1/p' || true; } # (nothing where it can't be reached)

# semver-ish compare: vge A B → A >= B (numeric, dot-separated)
vge() {
  local a b i
  IFS=. read -r -a a <<< "$1"; IFS=. read -r -a b <<< "$2"
  for i in 0 1 2; do
    local x=${a[i]:-0} y=${b[i]:-0}
    [ "$x" -gt "$y" ] && return 0
    [ "$x" -lt "$y" ] && return 1
  done
  return 0
}

check_eol() { # product version label
  local eol days
  eol=$(eol_of "$1" "$2")
  if [ -z "$eol" ]; then
    warn "$3 $2: no EOL data (endoflife.date unreachable, or unknown release)"
    return
  fi
  days=$(( ($(date -d "$eol" +%s) - $(date +%s)) / 86400 ))
  if [ "$days" -lt 0 ]; then
    fail "$3 $2 went EOL on $eol ($((-days)) days ago) — bump the pin"
  elif [ "$days" -lt 60 ]; then
    warn "$3 $2 reaches EOL on $eol — $days days left; plan the bump"
  else
    ok "$3 $2 supported until $eol"
  fi
}

# --- 1. vendored frontend deps ---------------------------------------------
echo "== vendored frontend deps (web/vendor ↔ hack/vendor.sha256)"
if [ ! -f "$repo/hack/vendor.sha256" ]; then
  fail "hack/vendor.sha256 missing — run ./hack/vendor.sh"
else
  if (cd "$repo/web/vendor" && sha256sum -c --quiet --strict "$repo/hack/vendor.sha256" >/dev/null 2>&1); then
    ok "web/vendor matches hack/vendor.sha256 ($(grep -c . "$repo/hack/vendor.sha256") files)"
  else
    fail "web/vendor differs from hack/vendor.sha256 — $(cd "$repo/web/vendor" && sha256sum -c --quiet "$repo/hack/vendor.sha256" 2>&1 | tr '\n' ' ')(re-run ./hack/vendor.sh if the change is intended)"
  fi
  # every file, fonts/ included (D184), by its path under web/vendor/
  listed=$(sed -n 's/^[0-9a-f]\{64\}  //p' "$repo/hack/vendor.sha256")
  unlisted=""
  while IFS= read -r name; do
    grep -qxF -- "$name" <<< "$listed" || unlisted="$unlisted $name"
  done < <(cd "$repo/web/vendor" && find . -type f | sed 's|^\./||' | LC_ALL=C sort)
  [ -z "$unlisted" ] || fail "web/vendor has files not in hack/vendor.sha256:$unlisted"
fi

# --- 2. Go versions ---------------------------------------------------------
echo "== Go versions"
first() { sed -n "$1" "$repo/$2" | head -1; }
mod_go=$(first 's/^go \([0-9.]*\).*/\1/p' go.mod)
inst_go=$(first 's/.*XBIN_GO_VERSION:-\([0-9.]*\).*/\1/p' deploy/install.sh)
rootfs_go=$(first 's/^ARG GO_VERSION=\([0-9.]*\).*/\1/p' docker/rootfs.Dockerfile)
# Everything that names the newest Go: our own modules (never the sdk's, an
# example's or a tile's go line: those say how old a builder's Go may be), what
# the installer brings and replaces, the base image, which most servers build
# their tiles with, and the page that says so.
apart=""
says() { [ "$2" = "$mod_go" ] || apart="$apart${apart:+,} $1 (${2:-?})"; }
for f in go.work relay/go.mod test/torn/go.mod test/reusefs/go.mod; do says "$f" "$(first 's/^go \([0-9.]*\).*/\1/p' "$f")"; done
says "deploy/install.sh's XBIN_GO_VERSION" "$inst_go"
says "deploy/install.sh's GO_MIN" "$(first 's/^GO_MIN="\([0-9.]*\)".*/\1/p' deploy/install.sh)"
says "docker/rootfs.Dockerfile's GO_VERSION" "$rootfs_go"
says "docs/elements.md" "$(first "s/.*base image, Go \([0-9.]*\) in this version.*/\1/p" docs/elements.md)"
if [ -z "$apart" ]; then
  ok "our modules, the installer, the base image and the docs name Go $mod_go"
else
  fail "go.mod says Go $mod_go, and not so:$apart (docs/maintenance.md, Moving to another Go)"
fi
ci="$repo/.github/workflows/ci.yml"
if [ "$(grep -c 'uses: actions/setup-go@' "$ci")" = "$(grep -c '^ *go-version-file: go\.mod$' "$ci")" ] && ! grep -q '^ *go-version:' "$ci"; then
  ok "CI installs the Go that go.mod names (gofmt and vet differ across versions)"
else
  fail "ci.yml: a setup-go step doesn't say go-version-file: go.mod — gofmt and vet differ across versions"
fi
# The rootfs toolchain is what terminals (and agents in them) build tiles
# with: it must satisfy every shipped tile's / the sdk's `go` directive.
need=""
for f in "$repo"/sdk/go.mod "$repo"/builtin-tiles/*/go.mod.tile "$repo"/builtin-templates/*/go.mod.tile "$repo"/examples/*/go.mod; do
  [ -f "$f" ] || continue
  v=$(sed -n 's/^go \([0-9.]*\).*/\1/p' "$f" | head -1)
  [ -n "$v" ] || continue
  if [ -z "$need" ] || ! vge "$need" "$v"; then need=$v; fi
done
if vge "$rootfs_go" "$need"; then
  ok "rootfs toolchain Go $rootfs_go satisfies every shipped go directive (max go $need)"
else
  fail "rootfs toolchain Go $rootfs_go is older than a shipped go directive (go $need) — tiles won't build in terminals; bump ARG GO_VERSION in docker/rootfs.Dockerfile"
fi

# --- 3. Alpine pin agreement -----------------------------------------------
echo "== pinned build inputs"
pins=$( { grep -rhoE 'alpine:[0-9]+\.[0-9]+' "$repo/hack" "$repo/deploy" 2>/dev/null || true
          sed -n 's/^ALPINE_PIN=\([0-9.]*\).*/alpine:\1/p' "$repo/deploy/install.sh"; } | sort -u)
if [ "$(printf '%s\n' "$pins" | grep -c .)" -gt 1 ]; then
  # shellcheck disable=SC2086
  fail "alpine pins disagree: $(echo $pins) — keep hack/build-*.sh and install.sh ALPINE_PIN in sync"
else
  ok "alpine pin agreed: ${pins:-none}"
fi

# --- 4. prebuilt helpers ---------------------------------------------------
echo "== prebuilt helpers (hack/helpers.sha256)"
# shellcheck source=hack/helpers-lib.sh
. "$repo/hack/helpers-lib.sh"
helpers_live=""   # "<group> <key>" of the published amd64 sets, for the online check
if probs=$(helpers_manifest_check); then
  for g in $HELPERS_GROUPS; do
    k=$(helpers_key "$g")
    if helpers_published "$g" "$k" amd64; then
      ok "$g helpers: key $k published (amd64)"
      helpers_live="$helpers_live$g $k
"
    else
      warn "$g helpers: key $k (amd64) is not published — CI and \`make helpers\` build them from source until a maintainer runs \`make helpers-publish\`"
    fi
  done
else
  fail "hack/helpers.sha256 is malformed: $(echo "$probs" | tr '\n' ' ')"
fi
# gocryptfs's build inputs (4b)
gb="$repo/hack/build-gocryptfs.sh"
if [ "$(grep -cE '^[[:space:]]+echo "h1:[A-Za-z0-9+/]{43}= [0-9a-f]{40}" ;;$' "$gb")" -ge 2 ]; then
  ok "gocryptfs and go-fuse: pinned by module hash and commit"
else
  fail "hack/build-gocryptfs.sh no longer pins gocryptfs and go-fuse by module hash and commit (pins())"
fi
# The image the binary that holds people's keys is compiled in: an explicit
# go and alpine version AND its digest — a missing one FAILS (it was a
# warning, and the release was built on whatever golang:alpine was that
# day) — and nothing installed into it.
if grep -qE '^BUILDER_DIGEST="sha256:[0-9a-f]{64}"$' "$gb" &&
   grep -qE '^BUILDER_IMAGE="docker\.io/library/golang:[0-9]+\.[0-9]+\.[0-9]+-alpine[0-9]+\.[0-9]+"$' "$gb"; then
  ok "gocryptfs builder image: an explicit version, pinned by digest"
else
  fail "gocryptfs builder image is not pinned: hack/build-gocryptfs.sh needs BUILDER_IMAGE with an explicit go and alpine version (never alpine or latest) and BUILDER_DIGEST=sha256:…"
fi
gb_go=$(sed -n 's/^BUILDER_IMAGE=".*golang:\([0-9.]*\)-alpine.*/\1/p' "$gb")
if [ -n "$gb_go" ] && ! vge "$gb_go" "$mod_go"; then
  fail "gocryptfs is compiled with Go $gb_go, older than go.mod's $mod_go: change BUILDER_IMAGE and BUILDER_DIGEST in hack/build-gocryptfs.sh"
fi
# (any apk line that adds, upgrades or fixes, whatever its options:
# "apk --no-cache add" was not seen by the first form of this check)
if grep -qE '^[^#]*\bapk\b[^#]*[[:space:]](add|upgrade|fix)\b' "$gb"; then
  fail "hack/build-gocryptfs.sh installs a package into the builder image (apk): whatever version the mirror has that day — the build takes nothing from outside its pins"
else
  ok "gocryptfs build: nothing is installed into the builder image"
fi
if grep -q 'GOCRYPTFS_REQUIRE_PINNED=1' "$repo/deploy/publish-release.sh" && grep -q 'GOCRYPTFS_REQUIRE_PINNED=1' "$repo/hack/publish-helpers.sh"; then
  ok "gocryptfs: the release and the helper set are built with GOCRYPTFS_REQUIRE_PINNED=1"
else
  fail "deploy/publish-release.sh or hack/publish-helpers.sh no longer sets GOCRYPTFS_REQUIRE_PINNED=1: a release's gocryptfs could be built unpinned"
fi
# The preview browser (D234): the rootfs's Playwright — and so its Chromium
# build — is a pin, never "latest": it renders people's tiles for them.
pw=$(sed -n 's/^ARG PLAYWRIGHT_VERSION=\([0-9.]*\).*/\1/p' "$repo/docker/rootfs.Dockerfile" | head -1)
# shellcheck disable=SC2016 # the Dockerfile's own ${…}, literally
if [ -n "$pw" ] && grep -q 'playwright@${PLAYWRIGHT_VERSION}' "$repo/docker/rootfs.Dockerfile"; then
  ok "rootfs Playwright (the preview browser's Chromium) is pinned: $pw"
else
  fail "docker/rootfs.Dockerfile installs Playwright unpinned — previews render tiles in its Chromium: keep ARG PLAYWRIGHT_VERSION and install playwright@\${PLAYWRIGHT_VERSION}"
fi
# The rootfs's ssh (D296): OpenSSH compiled from its release tarball, pinned
# by version and by the SHA-256 the build checks before it compiles — every
# sandbox's git and ssh run it, so a tarball that is not the release's never
# gets built.
ossh=$(sed -n 's/^ARG OPENSSH_VERSION=\([0-9.]*p[0-9]*\)$/\1/p' "$repo/docker/rootfs.Dockerfile" | head -1)
# shellcheck disable=SC2016 # the Dockerfile's own ${…}, literally
if [ -n "$ossh" ] && grep -qE '^ARG OPENSSH_SHA256=[0-9a-f]{64}$' "$repo/docker/rootfs.Dockerfile" \
   && grep -qF 'echo "${OPENSSH_SHA256}  /tmp/$f" | sha256sum -c -' "$repo/docker/rootfs.Dockerfile"; then
  ok "rootfs OpenSSH is pinned by version and SHA-256: $ossh"
else
  fail "docker/rootfs.Dockerfile builds OpenSSH without a pinned version and a checked SHA-256: keep ARG OPENSSH_VERSION, ARG OPENSSH_SHA256 (64 hex digits, from the release notes) and the sha256sum -c before the build"
fi
alp="${pins##*:}"
ub=$(sed -n 's|^FROM docker.io/library/ubuntu:\([0-9.]*\).*|\1|p' "$repo/docker/rootfs.Dockerfile" | head -1)
# The public HTTPS tile's traefik ends TLS for everybody who visits: what its
# setup unpacks is the release's own, or nothing is.
ts=$(grep -E '^  "setup":' "$repo/builtin-tiles/traefik/xbin.json" || true)
traefik=$(grep -oE 'V=[0-9]+\.[0-9]+\.[0-9]+' <<< "$ts" | head -1 | cut -d= -f2 || true)
traefik_sum() { sed -n "s/.*[ ;]$1) S=\([0-9a-f]\{64\}\);;.*/\1/p" <<< "$ts"; }
# shellcheck disable=SC2016 # the script's own $S, literally
if [ -n "$traefik" ] && [ -n "$(traefik_sum amd64)" ] && [ -n "$(traefik_sum arm64)" ] && grep -q '| sha256sum -c -; tar ' <<< "$ts" && grep -qF '$S  t.tgz' <<< "$ts"; then
  ok "the public HTTPS tile's traefik is pinned by version and SHA-256: $traefik"
else
  fail "builtin-tiles/traefik/xbin.json: the setup unpacks a traefik without a pinned version and a checked SHA-256 for amd64 and arm64"
fi

if [ "$OFFLINE" = 1 ]; then
  echo "  (offline: skipping EOL and reachability checks)"
else
  # --- 5. currency ---------------------------------------------------------
  if [ -z "$alp" ]; then
    warn "no alpine pin found (grep came up empty — did the scripts move?)"
  else
    check_eol alpine-linux "$alp" "Alpine"
    for a in x86_64 aarch64; do
      url="https://dl-cdn.alpinelinux.org/alpine/v$alp/main/$a/APKINDEX.tar.gz"
      if head_ok "$url"; then ok "APKINDEX served: v$alp/$a"; else fail "APKINDEX unreachable: $url"; fi
    done
  fi
  if [ -n "$ub" ]; then check_eol ubuntu "$ub" "Ubuntu (rootfs base)"; else warn "no ubuntu pin found in docker/rootfs.Dockerfile"; fi
  # (go.dev lists the supported releases, the newest first)
  newest_go=$(curl -fsSL --max-time 20 'https://go.dev/dl/?mode=json' 2>/dev/null | sed -n 's/^ *"version": *"go\([0-9.]*\)".*/\1/p' | head -1 || true)
  if [ -z "$newest_go" ]; then
    warn "Go $mod_go: no list of releases (go.dev unreachable)"
  elif vge "$mod_go" "$newest_go"; then
    ok "Go $mod_go is the newest stable release"
  else
    warn "Go $newest_go is out, the pins say $mod_go — move them (docs/maintenance.md, Moving to another Go; is go.dev/issue/83882 in it?)"
  fi

  # (the address of the latest release is where this one leads)
  newest_traefik=$(curl -fsSI --max-time 20 https://github.com/traefik/traefik/releases/latest 2>/dev/null | tr -d '\r' | sed -n 's|^[Ll]ocation: .*/tag/v\([0-9.]*\)$|\1|p' || true)
  if [ -z "$newest_traefik" ]; then
    warn "traefik $traefik: no latest release (github.com unreachable)"
  elif vge "${traefik:-0}" "$newest_traefik"; then
    ok "traefik $traefik is the newest release"
  else
    warn "traefik $newest_traefik is out, the public HTTPS tile has $traefik: move it (docs/maintenance.md, Moving to another traefik)"
  fi

  # --- 6. reachability -----------------------------------------------------
  for v in $(printf '%s\n%s\n' "$inst_go" "$rootfs_go" | sort -u | grep . || true); do
    for a in amd64 arm64; do
      url="https://go.dev/dl/go${v}.linux-${a}.tar.gz"
      if head_ok "$url"; then ok "Go tarball served: $v ($a)"; else fail "Go tarball unreachable: $url"; fi
    done
  done
  if [ -n "$ossh" ]; then
    url="https://cdn.openbsd.org/pub/OpenBSD/OpenSSH/portable/openssh-${ossh}.tar.gz"
    if head_ok "$url"; then ok "OpenSSH tarball served: $ossh"; else fail "OpenSSH tarball unreachable (docker/rootfs.Dockerfile): $url"; fi
  fi
  if [ -n "$traefik" ]; then
    own=$(curl -fsSL --max-time 20 "https://github.com/traefik/traefik/releases/download/v${traefik}/traefik_v${traefik}_checksums.txt" 2>/dev/null || true)
    for a in amd64 arm64; do
      f="traefik_v${traefik}_linux_${a}.tar.gz"
      url="https://github.com/traefik/traefik/releases/download/v${traefik}/$f"
      if head_ok "$url"; then ok "traefik tarball served: v$traefik ($a)"; else fail "traefik tarball unreachable (builtin-tiles/traefik setup): $url"; fi
      sum=$(sed -n "s|^\([0-9a-f]\{64\}\)  \(\./\)\{0,1\}$f\$|\1|p" <<< "$own")
      if [ -z "$sum" ]; then warn "traefik v$traefik ($a): the release's list of sums can't be read"
      elif [ "$sum" = "$(traefik_sum "$a")" ]; then ok "traefik v$traefik ($a): the tile's SHA-256 is the release's own"
      else fail "traefik v$traefik ($a): the release says $sum, the tile's setup another (builtin-tiles/traefik/xbin.json)"; fi
    done
  else
    warn "no traefik version pin found in builtin-tiles/traefik/xbin.json"
  fi
  # VM sandboxes (D89): the pinned Firecracker release, the guest kernel
  # tarball and Firecracker's CI guest config it builds on
  fc=$(sed -n 's/^VERSION="\${FIRECRACKER_VERSION:-\(v[0-9.]*\)}"$/\1/p' "$repo/hack/fetch-firecracker.sh")
  kv=$(sed -n 's/^KERNEL_VERSION="\${KERNEL_VERSION:-\([0-9.]*\)}"$/\1/p' "$repo/hack/build-vmkernel.sh")
  fctag=$(sed -n 's/^FC_TAG="\${FC_TAG:-\(v[0-9.]*\)}"$/\1/p' "$repo/hack/build-vmkernel.sh")
  if [ -n "$fc" ]; then
    url="https://github.com/firecracker-microvm/firecracker/releases/download/${fc}/firecracker-${fc}-x86_64.tgz"
    if head_ok "$url"; then ok "Firecracker release served: $fc"; else fail "Firecracker release unreachable: $url"; fi
  else
    warn "no Firecracker pin found in hack/fetch-firecracker.sh"
  fi
  if [ -n "$kv" ] && [ -n "$fctag" ]; then
    url="https://cdn.kernel.org/pub/linux/kernel/v${kv%%.*}.x/linux-${kv}.tar.xz"
    if head_ok "$url"; then ok "guest kernel tarball served: $kv"; else fail "guest kernel tarball unreachable: $url"; fi
    url="https://raw.githubusercontent.com/firecracker-microvm/firecracker/${fctag}/resources/guest_configs/microvm-kernel-ci-x86_64-$(echo "$kv" | cut -d. -f1-2).config"
    if head_ok "$url"; then ok "Firecracker guest config served: $fctag"; else fail "Firecracker guest config unreachable: $url"; fi
    [ "$fc" = "$fctag" ] || warn "Firecracker pins differ: fetch $fc, kernel config $fctag"
  else
    warn "no guest kernel pin found in hack/build-vmkernel.sh"
  fi
  # emulated VMs (no KVM): the QEMU tarball and the vhost-device-vsock crate
  qv=$(sed -n 's/^VERSION="\${QEMU_VERSION:-\([0-9.]*\)}"$/\1/p' "$repo/hack/build-qemu.sh")
  vv=$(sed -n 's/^VERSION="\${VHOST_VSOCK_VERSION:-\([0-9.]*\)}"$/\1/p' "$repo/hack/build-vhost-vsock.sh")
  if [ -n "$qv" ]; then
    url="https://download.qemu.org/qemu-${qv}.tar.xz"
    if head_ok "$url"; then ok "QEMU tarball served: $qv"; else fail "QEMU tarball unreachable: $url"; fi
  else
    warn "no QEMU pin found in hack/build-qemu.sh"
  fi
  if [ -n "$vv" ]; then
    url="https://static.crates.io/crates/vhost-device-vsock/vhost-device-vsock-${vv}.crate"
    if head_ok "$url"; then ok "vhost-device-vsock crate served: $vv"; else fail "vhost-device-vsock crate unreachable: $url"; fi
  else
    warn "no vhost-device-vsock pin found in hack/build-vhost-vsock.sh"
  fi
  # the published helper sets `make helpers` downloads
  hbase=$(helpers_base_url)
  while read -r g k; do
    [ -n "$g" ] || continue
    if [ -z "$hbase" ]; then
      warn "$g helpers $k are published but no helpers URL is configured (HELPERS_URL_DEFAULT in hack/helpers-lib.sh) — make helpers can't fetch them"
      continue
    fi
    url="$hbase/$(helpers_prefix)$(helpers_object "$g" "$k" amd64)"
    if head_ok "$url"; then ok "$g helpers served: $k"; else fail "$g helpers unreachable: $url"; fi
  done <<< "$helpers_live"
fi

echo
if [ "$fails" -gt 0 ]; then
  echo "FAIL: $fails hard failure(s)$([ "$warns" -gt 0 ] && printf ', %s warning(s)' "$warns")"
  exit 1
fi
if [ "$warns" -gt 0 ]; then
  echo "OK with $warns warning(s)$([ "$STRICT" = 1 ] && echo ' — fatal under --strict')"
  [ "$STRICT" = 1 ] && exit 1
  exit 0
fi
echo "OK: all pins agree and are served"
