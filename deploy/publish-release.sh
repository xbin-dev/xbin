#!/usr/bin/env bash
# Build and publish prebuilt xbin bundles for a release tag.
#
# A bundle is everything an install needs with NO build on the target: the
# four native binaries + the unpacked base rootfs + the SDK, one tarball per
# architecture. `install.sh --prebuilt-rootfs` downloads the manifest, picks
# the arch variant, verifies its sha256, and unpacks it — no podman, no Go, no
# docker, no multi-GB rootfs build on the box.
#
#   deploy/publish-release.sh [--tag vX.Y.Z] [--arch amd64,arm64] [--out DIR]
#                             [--no-upload | --build-only] [--dry-run]
#
# Produces, under --out (default ./dist):
#   xbin-<tag>-linux-<arch>.tar.zst        (bin/ + rootfs/ + sdk/)
#   release-manifest.json                  (version, baseVersion, variants[])
#   logs/xbin-<tag>-<arch>.log             (that arch's build, pack and upload,
#                                           each line prefixed by its step)
# and, unless --no-upload, uploads them as GitHub Release assets on <tag>.
#
# The order. Every arch's rootfs image builds at once, from the start; the
# binaries build beside them, one arch after another (`make build` writes
# the shared bin/; this machine's arch last, so bin/ is left with binaries
# that run here). An arch packs as soon as both are there (to a .part
# name, renamed when whole) and uploads as soon as it is packed, to a DRAFT
# release, which no installer, updater or QA box can see (they fetch
# releases/download/<tag>/release-manifest.json: a 404 for a draft). When
# every bundle is up, the manifest goes up last, the release's assets are
# checked against what was packed, and only then is it published: from that
# moment everything is there at once. A release that is already published
# (a re-run) is never made a draft again: its bundles go up when all are
# packed, then the manifest — the old order. A failure of any step stops
# the others and publishes nothing; a draft it leaves is reused by the next
# run. A bundle of 2 GiB or more (GitHub's limit) is refused before it is
# uploaded, and before the release is created when it is the first packed.
# The terminal gets a line per step; the details are in the logs.
#
# --build-only builds and packs to --out and uploads nothing; it needs no
# tag (the bundles are named after `git describe` of HEAD unless --tag
# names them) and no gh. It is how a release is rehearsed. --no-upload is
# the same with a tag. --dry-run prints the sequence and runs nothing.
#
# Native arch builds directly (fast). A foreign arch cross-builds: pure-Go
# binaries via GOARCH (no emulation), the rootfs + fuse-overlayfs via
# `--platform` and the engine's qemu (SLOW — register binfmt first, or run
# this on native hardware of that arch). Needs: bash 5.1+, podman|docker,
# git, zstd, sha256sum, python3, and (to upload) an authenticated `gh`; room
# in TMPDIR for every arch's unpacked base image at once (about 6 GB each).
#
# Env:
#   DOCKER               the engine (default: podman, else docker)
#   XBIN_BUILDX_BUILDER  a BuildKit builder (`docker buildx ls`): the rootfs is
#                        built there (hack/build-rootfs-buildx.sh) with a
#                        build cache that outlives the builder. Unset:
#                        hack/build-rootfs.sh with the engine, as before, and
#                        no cache of ours
#   XBIN_BUILDX_ARCHES   the arches that builder builds (default: all; e.g.
#                        arm64 when the engine's own cache keeps amd64 warm)
#   XBIN_BUILD_CACHE     that cache: <dir>/<arch> holds the last successful
#                        build's layers, replaced whole by each build (so it
#                        never holds two). Default
#                        ${XDG_CACHE_HOME:-~/.cache}/xbin/rootfs-buildcache;
#                        "off": none
set -euo pipefail

TAG=""
ARCHES="amd64,arm64"
UPLOAD=1
BUILD_ONLY=0
DRY=0
OUTDIR=""
while [ $# -gt 0 ]; do
  case "$1" in
    --tag) TAG="$2"; shift 2 ;;
    --tag=*) TAG="${1#*=}"; shift ;;
    --arch) ARCHES="$2"; shift 2 ;;
    --arch=*) ARCHES="${1#*=}"; shift ;;
    --no-upload) UPLOAD=0; shift ;;
    --build-only) UPLOAD=0; BUILD_ONLY=1; shift ;;
    --dry-run) DRY=1; shift ;;
    --out) OUTDIR="$2"; shift 2 ;;
    --out=*) OUTDIR="${1#*=}"; shift ;;
    -h|--help) sed -n '2,62p' "$0"; exit 0 ;;
    *) echo "error: unknown argument: $1" >&2; exit 1 ;;
  esac
done

die() { echo "error: $*" >&2; exit 1; }
info() { echo ">> $*" >&2; }

((BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1))) \
  || die "bash 5.1 or newer is needed (wait -n -p); this is $BASH_VERSION"

repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"
OUTDIR="${OUTDIR:-$repo/dist}"

# Tag: explicit, else the tag pointing at HEAD (publishing = tag then
# publish); a build-only run names its bundles after HEAD instead.
if [ -z "$TAG" ] && [ "$BUILD_ONLY" = 1 ]; then
  TAG=$(git describe --tags --always --dirty 2>/dev/null) || die "--build-only: not a git checkout — pass --tag NAME"
fi
if [ -z "$TAG" ]; then
  TAG=$(git describe --tags --exact-match HEAD 2>/dev/null) \
    || die "HEAD is not tagged — pass --tag vX.Y.Z (tag the release first), or --build-only"
fi
if [ "$BUILD_ONLY" = 1 ]; then
  [[ "$TAG" =~ ^[A-Za-z0-9][A-Za-z0-9._+-]*$ ]] || die "a bundle name is letters, digits and ._+- (got: $TAG)"
else
  case "$TAG" in v[0-9]*) ;; *) die "tag must look like vX.Y.Z (got: $TAG)";; esac
fi

# GitHub refuses a release file of 2 GiB or more ("size must be less than
# 2147483648"). XBIN_RELEASE_MAX_ASSET can only lower it (the tests do).
MAX_ASSET=2147483648
if [ -n "${XBIN_RELEASE_MAX_ASSET:-}" ] && [ "$XBIN_RELEASE_MAX_ASSET" -lt "$MAX_ASSET" ]; then
  MAX_ASSET=$XBIN_RELEASE_MAX_ASSET
fi

ENGINE="${DOCKER:-}"
[ -n "$ENGINE" ] || { command -v podman >/dev/null && ENGINE=podman || ENGINE=docker; }
BUILDER="${XBIN_BUILDX_BUILDER:-}"
BUILDER_ARCHES="${XBIN_BUILDX_ARCHES:-$ARCHES}"
CACHE="${XBIN_BUILD_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/xbin/rootfs-buildcache}"
IFS=',' read -r -a arch_list <<<"$ARCHES"
[ "${#arch_list[@]}" -gt 0 ] || die "--arch names no architecture"
LOGDIR="$OUTDIR/logs"
NOTES="xbin $TAG — prebuilt install bundles (see release-manifest.json)."

host_arch=$(dpkg --print-architecture 2>/dev/null || case "$(uname -m)" in
  x86_64|amd64) echo amd64 ;; aarch64|arm64) echo arm64 ;; *) echo "$(uname -m)" ;;
esac)
on_builder() { [ -n "$BUILDER" ] && [[ ",$BUILDER_ARCHES," == *",$1,"* ]]; }
# The binaries' order: make build writes the shared bin/, so the host's arch
# goes last and leaves bin/ runnable here (a rehearsal in a dev checkout).
bin_order=()
for a in "${arch_list[@]}"; do [ "$a" = "$host_arch" ] || bin_order+=("$a"); done
for a in "${arch_list[@]}"; do [ "$a" != "$host_arch" ] || bin_order+=("$a"); done

if [ "$DRY" = 1 ]; then
  echo "   publish $TAG (${arch_list[*]}) to $OUTDIR; logs: $LOGDIR/xbin-$TAG-<arch>.log"
  echo "   \$ hack/check-pins.sh"
  if [ "$UPLOAD" = 1 ]; then echo "   \$ gh auth status"; fi
  echo "   at once, from the start, each arch's rootfs:"
  for a in "${arch_list[@]}"; do
    if on_builder "$a"; then
      echo "     $a: \$ XBIN_BUILDX_BUILDER=$BUILDER PLATFORM=linux/$a hack/build-rootfs-buildx.sh <work>/$a/rootfs   (image xbin-rootfs:dev-$a; cache: $([ "$CACHE" = off ] && echo off || echo "$CACHE/$a"))"
    else
      echo "     $a: \$ XBIN_ROOTFS_TAG=xbin-rootfs:dev-$a make rootfs ROOTFS=<work>/$a/rootfs   (engine $ENGINE$([ "$a" != "$host_arch" ] && echo ", PLATFORM=linux/$a"))"
    fi
  done
  echo "   beside them, one arch after another (${bin_order[*]}): \$ make build$([[ ",$ARCHES," == *",amd64,"* ]] && echo " (amd64: + make vm-assets)"); xbind sealed-build --check --tiles → <work>/<arch>/stage"
  echo "   each arch once its binaries and rootfs are there: \$ tar -C <stage> -cf - bin rootfs sdk | zstd -T0 -19 --long=27 → xbin-$TAG-linux-<arch>.tar.zst.part; refused at ≥ $((MAX_ASSET/1024/1024)) MiB; renamed"
  if [ "$UPLOAD" = 1 ]; then
    echo "   the first bundle packed: \$ gh release view $TAG --json isDraft"
    echo "     no release: \$ gh release create $TAG --draft --verify-tag --title $TAG --notes '$NOTES'"
    echo "     a draft:    reused"
    echo "     published:  never a draft again; every bundle once all are packed, then the manifest (the old order)"
    echo "   each bundle as soon as it is packed: \$ gh release upload $TAG xbin-$TAG-linux-<arch>.tar.zst --clobber"
    echo "   every bundle up: write release-manifest.json (variants in --arch order)"
    echo "   \$ gh release upload $TAG release-manifest.json --clobber"
    echo "   \$ gh release view $TAG --json assets   (each bundle and the manifest, at its size)"
    echo "   \$ gh release edit $TAG --draft=false   (published: installers and the QA box see it from here)"
  else
    echo "   every bundle packed: write release-manifest.json; nothing is uploaded"
  fi
  exit 0
fi

command -v "$ENGINE" >/dev/null || die "no container engine ($ENGINE) — install podman or docker"
command -v zstd >/dev/null || die "zstd not found (needed to compress bundles)"
command -v sha256sum >/dev/null || die "sha256sum not found"
command -v python3 >/dev/null || die "python3 not found (writes the manifest)"
if [ "$UPLOAD" = 1 ]; then
  # Said before the builds, not after them.
  command -v gh >/dev/null || die "gh not found — install it or pass --no-upload"
  gh auth status >/dev/null 2>&1 || die "gh is not authenticated (gh auth login) — or pass --no-upload"
fi

# Ensure the engine can run a foreign platform (qemu/binfmt). Best-effort
# auto-register; fatal for that arch if it still can't.
ensure_platform() {
  local arch="$1"
  # --network none: neither needs one, and a container on the default bridge
  # adds an interface to the host (every running browser then fails its
  # in-flight loads with ERR_NETWORK_CHANGED; hack/check-sh.sh)
  "$ENGINE" run --rm --network none --platform "linux/$arch" docker.io/library/alpine:3.22 true 2>/dev/null && return 0
  info "registering qemu/binfmt for linux/$arch (foreign-arch cross-build)"
  "$ENGINE" run --rm --network none --privileged docker.io/tonistiigi/binfmt --install "$arch" >/dev/null 2>&1 || true
  "$ENGINE" run --rm --network none --platform "linux/$arch" docker.io/library/alpine:3.22 true 2>/dev/null \
    || die "cannot run linux/$arch under $ENGINE — install qemu-user-static/binfmt, or run this on native $arch hardware"
}

# Pinned build inputs rot silently (an EOL'd Alpine, a vanished Go tarball) —
# verify them before spending an hour on multi-arch builds. Hard failures
# block the release; near-EOL warnings print but proceed.
info "checking pinned build inputs"
"$repo/hack/check-pins.sh" || die "pinned build inputs failed verification — bump the pins (see hack/check-pins.sh output) before publishing"

for a in "${arch_list[@]}"; do
  if [ "$a" != "$host_arch" ]; then ensure_platform "$a"; fi
done

mkdir -p "$OUTDIR" "$LOGDIR"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/xbin-publish-$TAG.XXXXXX")

# The env of an arch's builds. GOCRYPTFS_REQUIRE_PINNED: the release's
# gocryptfs — the binary that holds people's keys — is built from pinned
# sources in the pinned builder image, or the build fails
# (hack/build-gocryptfs.sh).
arch_env() {
  ENV_PRE=(DOCKER="$ENGINE" GOCRYPTFS_REQUIRE_PINNED=1)
  if [ "$1" != "$host_arch" ]; then ENV_PRE+=(PLATFORM="linux/$1" GOOS=linux GOARCH="$1"); fi
}

# --- the steps: each runs as a job, its output in its arch's log -------------

step_rootfs() {
  local arch="$1"
  arch_env "$arch"
  # a release's image has every tool, or there is none
  export XBIN_ROOTFS_BEST_EFFORT=0
  if on_builder "$arch"; then
    # The platform always named: a builder's default is its own host's.
    env "${ENV_PRE[@]}" PLATFORM="linux/$arch" XBIN_BUILDX_BUILDER="$BUILDER" XBIN_BUILD_CACHE="$CACHE" \
      "$repo/hack/build-rootfs-buildx.sh" "$WORK/$arch/rootfs"
  else
    # An image name per arch: the two build at once.
    env "${ENV_PRE[@]}" XBIN_ROOTFS_TAG="xbin-rootfs:dev-$arch" make -C "$repo" rootfs ROOTFS="$WORK/$arch/rootfs"
  fi
}

step_bin() {
  local arch="$1" stage="$WORK/$1/stage"
  arch_env "$arch"
  # Force a clean per-arch build: make's file targets would otherwise reuse
  # the previous arch's bin/gocryptfs etc. — and bin/xbin-iroh, the app
  # tunnel's sidecar, which `make build` embeds in xbind (D204) from
  # internal/apptunnel/sidecar/embedded/xbin-iroh.linux-<arch>.gz.
  if [ -d "$repo/bin/sealed" ]; then rm -rf "$repo/bin/sealed"; fi   # the previous arch's sealed backends (same names)
  rm -f "$repo/bin/xbind" "$repo/bin/bx" "$repo/bin/gocryptfs" "$repo/bin/fuse-overlayfs" \
        "$repo/bin/xbin-vmagent" "$repo/bin/firecracker" "$repo/bin/vmlinux" "$repo/bin/mkfs.erofs" \
        "$repo/bin/qemu-system-x86_64" "$repo/bin/qemu-bios-microvm.bin" "$repo/bin/qemu-pvh.bin" \
        "$repo/bin/vhost-device-vsock" "$repo/bin/xbin-iroh" \
        "$repo/internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz"
  env "${ENV_PRE[@]}" make -C "$repo" build
  [ -s "$repo/internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz" ] \
    || { echo "make build embedded no iroh sidecar (internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz)"; return 1; }
  # VM sandboxes (D89) are amd64-only for now: the guest kernel config is
  # x86_64's (and QEMU, for hosts without KVM, emulates x86_64). Optional in
  # the bundle — the installer warns when absent.
  if [ "$arch" = amd64 ]; then
    env "${ENV_PRE[@]}" ARCH=x86_64 make -C "$repo" vm-assets
  fi
  mkdir -p "$stage/bin"
  local b
  for b in xbind bx gocryptfs fuse-overlayfs xbin-vmagent; do
    [ -f "$repo/bin/$b" ] || { echo "the build produced no bin/$b"; return 1; }
    cp "$repo/bin/$b" "$stage/bin/$b"
  done
  for b in firecracker vmlinux mkfs.erofs qemu-system-x86_64 qemu-bios-microvm.bin qemu-pvh.bin vhost-device-vsock; do
    if [ -f "$repo/bin/$b" ]; then cp "$repo/bin/$b" "$stage/bin/$b"; else echo "no bin/$b — this bundle has no VM sandboxes"; fi
  done
  # The sealed components' backends (D227): bin/sealed/<name>-<digest>, built
  # by `make build` for this arch from the source xbind embeds. A production
  # xbind never compiles one, so a bundle without one of them would ship a
  # component that can't run: checked here against the table (host-run).
  # Beside them the builtin tiles' (tile-<name>-<digest>, D415): without one
  # every workspace compiles that tile.
  mkdir -p "$stage/bin/sealed"
  if [ -d "$repo/bin/sealed" ]; then cp -a "$repo/bin/sealed/." "$stage/bin/sealed/"; fi
  env -u GOOS -u GOARCH CGO_ENABLED=0 go run ./cmd/xbind sealed-build --check --tiles --os linux --arch "$arch" --out "$stage/bin/sealed" \
    || { echo "bin/sealed doesn't hold this source's sealed backends"; return 1; }
  cp -a "$repo/sdk" "$stage/sdk"
}

step_pack() {
  local arch="$1" stage="$WORK/$1/stage" out sha size
  mv "$WORK/$arch/rootfs" "$stage/rootfs"
  if [ -f "$stage/rootfs/etc/xbin-base-version" ]; then cat "$stage/rootfs/etc/xbin-base-version"; else echo unknown; fi >"$WORK/$arch/base"
  out="$OUTDIR/xbin-$TAG-linux-$arch.tar.zst"
  # Level 19 with a 128 MiB window (--long=27): a GitHub release file must be
  # under 2 GiB, and at the old level 6 the amd64 bundle of v0.3.98 came to
  # 2.15 GiB (1.74 GiB like this, from the same 6 GiB of files). 2^27 is the
  # largest window a plain `zstd -d` reads without flags — what install.sh
  # runs; a larger one would need --long there too. Written to .part and
  # renamed once whole: a name without it is always a whole bundle.
  tar -C "$stage" -cf - bin rootfs sdk | zstd -T0 -19 --long=27 -q -f -o "$out.part"
  sha=$(sha256sum "$out.part" | cut -d' ' -f1)
  size=$(stat -c %s "$out.part" 2>/dev/null || wc -c <"$out.part")
  # Said before this bundle is uploaded: the release would otherwise be
  # created and its manifest published, with this bundle refused (v0.3.98).
  if [ "$size" -ge "$MAX_ASSET" ]; then
    rm -f "$out.part"
    echo "$(basename "$out") is $((size/1024/1024)) MiB: a GitHub release file must be under $((MAX_ASSET/1024/1024)) MiB — the base image has to lose weight (docker/rootfs.Dockerfile) before this release can be published"
    return 1
  fi
  mv -f "$out.part" "$out"
  printf '%s\t%s\t%s\t%s\n' "$arch" "$(basename "$out")" "$sha" "$size" >"$WORK/$arch/variant"
  # The staged rootfs carries a read-only Go module cache (/root/go/pkg/mod,
  # mode 0444) that plain rm refuses — chmod first, never fatal.
  chmod -R u+w "$stage" 2>/dev/null || true
  rm -rf "$stage" 2>/dev/null || true
}

step_upload() { gh release upload "$TAG" "$1" --clobber; }

# --- jobs ---------------------------------------------------------------------
# set -m: each job is a process group of its own, so a failure (or ^C) stops
# a step whole — make, docker, tar, zstd, gh — not just its shell.
set -m
declare -A JOB=() JOB_T=()
T0=$SECONDS
dur() { local s=$(($1)); printf '%dm%02ds' $((s / 60)) $((s % 60)); }
logof() { echo "$LOGDIR/xbin-$TAG-$1.log"; }

start() { # name (step:arch), then the command
  local name="$1" arch="${1#*:}" step="${1%%:*}"; shift
  (
    set -o pipefail
    { echo "== $step started at $(date -u +%H:%M:%S)"; "$@"; } </dev/null 2>&1 | sed -u "s/^/$step| /" >>"$(logof "$arch")"
  ) &
  JOB[$!]="$name"
  JOB_T["$name"]=$SECONDS
}

stop_jobs() {
  local pid
  for pid in "${!JOB[@]}"; do kill -TERM -- "-$pid" 2>/dev/null || true; done
  for pid in "${!JOB[@]}"; do wait "$pid" 2>/dev/null || true; unset 'JOB[$pid]'; done
}

DRAFT=""   # yes: this run uploads to a draft and publishes it; no: already published
cleanup() {
  local rc=$?
  trap - EXIT INT TERM
  stop_jobs
  local a
  for a in "${arch_list[@]}"; do rm -f "$OUTDIR/xbin-$TAG-linux-$a.tar.zst.part"; done
  rm -f "$OUTDIR/release-manifest.json.part"
  chmod -R u+w "$WORK" 2>/dev/null || true
  rm -rf "$WORK" 2>/dev/null || true
  if [ "$rc" != 0 ] && [ "$DRAFT" = yes ]; then
    info "nothing is published: the draft release $TAG holds what was uploaded; a re-run reuses it (or: gh release delete $TAG)"
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

failed() { # a job's name: its last lines, then stop everything
  local name="$1" arch="${1#*:}" step="${1%%:*}"
  echo "error: [$arch] $step failed after $(dur $((SECONDS - JOB_T[$name]))) — the last lines of $(logof "$arch"):" >&2
  grep "^$step| " "$(logof "$arch")" | tail -n 40 | sed 's/^/   /' >&2 || true
  exit 1
}

# The release, the first time a bundle is ready to go up.
ensure_release() {
  [ -z "$DRAFT" ] || return 0
  local st
  st=$(gh release view "$TAG" --json isDraft --jq .isDraft 2>/dev/null) || st=""
  case "$st" in
    true) DRAFT=yes; info "release $TAG is a draft: uploading to it" ;;
    false) DRAFT=no; info "release $TAG is already published: its bundles go up when all are packed, then the manifest" ;;
    *)
      gh release create "$TAG" --draft --verify-tag --title "$TAG" --notes "$NOTES" >/dev/null \
        || die "could not create the draft release $TAG"
      DRAFT=yes; info "created the draft release $TAG (nobody sees it until it is published)" ;;
  esac
}

declare -A BIN_OK=() ROOTFS_OK=() PACKED=()
BIN_NEXT=0
next_bin() {
  if [ "$BIN_NEXT" -lt "${#bin_order[@]}" ]; then
    local a="${bin_order[BIN_NEXT]}"
    BIN_NEXT=$((BIN_NEXT + 1))
    start "bin:$a" step_bin "$a"
  fi
}
maybe_pack() {
  if [ -n "${BIN_OK[$1]:-}" ] && [ -n "${ROOTFS_OK[$1]:-}" ]; then start "pack:$1" step_pack "$1"; fi
}
all_packed() { local a; for a in "${arch_list[@]}"; do [ -n "${PACKED[$a]:-}" ] || return 1; done; }
upload_bundle() { start "upload:$1" step_upload "$OUTDIR/xbin-$TAG-linux-$1.tar.zst"; }

for a in "${arch_list[@]}"; do
  : >"$(logof "$a")"
  mkdir -p "$WORK/$a"
done
how=""
for a in "${arch_list[@]}"; do
  if on_builder "$a"; then how+=" $a: builder $BUILDER, cache $CACHE;"; else how+=" $a: engine $ENGINE;"; fi
done
info "building ${arch_list[*]} at once (rootfs:${how%;}); logs: $LOGDIR/xbin-$TAG-<arch>.log"
for a in "${arch_list[@]}"; do start "rootfs:$a" step_rootfs "$a"; done
next_bin

while [ "${#JOB[@]}" -gt 0 ]; do
  pid=""
  rc=0
  wait -n -p pid "${!JOB[@]}" || rc=$?
  [ -n "$pid" ] || die "lost track of the jobs (wait: $rc)"
  name="${JOB[$pid]}"
  unset 'JOB[$pid]'
  if [ "$rc" != 0 ]; then failed "$name"; fi
  a="${name#*:}"
  took=$(dur $((SECONDS - JOB_T[$name])))
  case "$name" in
    rootfs:*) ROOTFS_OK[$a]=1; info "[$a] rootfs built ($took)"; maybe_pack "$a" ;;
    bin:*) BIN_OK[$a]=1; info "[$a] binaries built ($took)"; next_bin; maybe_pack "$a" ;;
    pack:*)
      PACKED[$a]=1
      IFS=$'\t' read -r _ file _ size <"$WORK/$a/variant"
      info "[$a] packed $file ($((size/1024/1024)) MiB, $took; $(dur $((SECONDS - T0))) since the start)"
      if [ "$UPLOAD" = 1 ]; then
        ensure_release
        if [ "$DRAFT" = yes ]; then upload_bundle "$a"
        elif all_packed; then for b in "${arch_list[@]}"; do upload_bundle "$b"; done
        fi
      fi ;;
    upload:*) info "[$a] uploaded ($took)" ;;
  esac
done

# --- manifest (no jq: emit via python3, which every publisher host has) ------
# Variants in --arch order, whichever packed first; baseVersion the first's.
VARIANTS_TSV=""
for a in "${arch_list[@]}"; do VARIANTS_TSV+="$(cat "$WORK/$a/variant")"$'\n'; done
BASE_VERSION=$(cat "$WORK/${arch_list[0]}/base")
MANIFEST="$OUTDIR/release-manifest.json"
VARIANTS_TSV="$VARIANTS_TSV" TAG="$TAG" BASE_VERSION="$BASE_VERSION" python3 - "$MANIFEST.part" <<'PY'
import json, os, sys
rows = [l for l in os.environ["VARIANTS_TSV"].splitlines() if l.strip()]
variants = []
for l in rows:
    arch, file, sha, size = l.split("\t")
    variants.append({"arch": arch, "flavor": "full", "file": file,
                     "sha256": sha, "size": int(size)})
doc = {"version": os.environ["TAG"], "baseVersion": os.environ["BASE_VERSION"],
       "variants": variants}
open(sys.argv[1], "w").write(json.dumps(doc, indent=2) + "\n")
PY
mv -f "$MANIFEST.part" "$MANIFEST"
info "wrote $MANIFEST ($(dur $((SECONDS - T0))) since the start)"

if [ "$UPLOAD" = 0 ]; then
  info "artifacts in $OUTDIR (nothing uploaded)"
  exit 0
fi

# The manifest last: it is what an installer or an updater reads, and it
# must never name a file that is not there.
t=$SECONDS
gh release upload "$TAG" "$MANIFEST" --clobber
info "uploaded the manifest ($(dur $((SECONDS - t))))"

# Every file there at the size packed, before anyone can see the release.
want=$(for a in "${arch_list[@]}"; do IFS=$'\t' read -r _ file _ size <"$WORK/$a/variant"; echo "$file $size"; done
       echo "release-manifest.json $(stat -c %s "$MANIFEST")")
have=$(gh release view "$TAG" --json assets --jq '.assets[] | "\(.name) \(.size)"') \
  || die "could not list the assets of release $TAG"
while read -r line; do
  grep -qxF "$line" <<<"$have" || die "release $TAG lacks $line (it has: $(tr '\n' ' ' <<<"$have"))"
done <<<"$want"

if [ "$DRAFT" = yes ]; then
  gh release edit "$TAG" --draft=false >/dev/null || die "could not publish the draft release $TAG"
  info "published release $TAG: its bundles and manifest at once ($(dur $((SECONDS - T0))) since the start)"
else
  info "uploaded manifest + ${arch_list[*]} bundle(s) to the published release $TAG"
fi
