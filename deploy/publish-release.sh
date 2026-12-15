#!/usr/bin/env bash
# Build and publish prebuilt xbin bundles for a release tag.
#
# A bundle is everything an install needs with NO build on the target: the
# four native binaries + the unpacked base rootfs + the SDK, one tarball per
# architecture. `install.sh --prebuilt-rootfs` downloads the manifest, picks
# the arch variant, verifies its sha256, and unpacks it — no podman, no Go, no
# docker, no multi-GB rootfs build on the box.
#
#   deploy/publish-release.sh [--tag vX.Y.Z] [--arch amd64,arm64]
#                             [--no-upload] [--out DIR]
#
# Produces, under --out (default ./dist):
#   xbin-<tag>-linux-<arch>.tar.zst        (bin/ + rootfs/ + sdk/)
#   release-manifest.json                  (version, baseVersion, variants[])
# and, unless --no-upload, uploads them as GitHub Release assets on <tag>.
#
# Native arch builds directly (fast). A foreign arch cross-builds: pure-Go
# binaries via GOARCH (no emulation), the rootfs + fuse-overlayfs via
# `--platform` and the engine's qemu (SLOW — register binfmt first, or run
# this on native hardware of that arch). Needs: podman|docker, git, zstd,
# sha256sum, and (to upload) an authenticated `gh`.
set -euo pipefail

TAG=""
ARCHES="amd64,arm64"
UPLOAD=1
OUTDIR=""
while [ $# -gt 0 ]; do
  case "$1" in
    --tag) TAG="$2"; shift 2 ;;
    --tag=*) TAG="${1#*=}"; shift ;;
    --arch) ARCHES="$2"; shift 2 ;;
    --arch=*) ARCHES="${1#*=}"; shift ;;
    --no-upload) UPLOAD=0; shift ;;
    --out) OUTDIR="$2"; shift 2 ;;
    --out=*) OUTDIR="${1#*=}"; shift ;;
    -h|--help) sed -n '2,21p' "$0"; exit 0 ;;
    *) echo "error: unknown argument: $1" >&2; exit 1 ;;
  esac
done

die() { echo "error: $*" >&2; exit 1; }
info() { echo ">> $*" >&2; }

repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"
OUTDIR="${OUTDIR:-$repo/dist}"

# Tag: explicit, else the tag pointing at HEAD (publishing = tag then publish).
if [ -z "$TAG" ]; then
  TAG=$(git describe --tags --exact-match HEAD 2>/dev/null) \
    || die "HEAD is not tagged — pass --tag vX.Y.Z (tag the release first)"
fi
case "$TAG" in v[0-9]*) ;; *) die "tag must look like vX.Y.Z (got: $TAG)";; esac

# GitHub refuses a release file of 2 GiB or more ("size must be less than 2147483648").
MAX_ASSET=2147483648

ENGINE="${DOCKER:-}"
[ -n "$ENGINE" ] || { command -v podman >/dev/null && ENGINE=podman || ENGINE=docker; }
command -v "$ENGINE" >/dev/null || die "no container engine ($ENGINE) — install podman or docker"
command -v zstd >/dev/null || die "zstd not found (needed to compress bundles)"
command -v sha256sum >/dev/null || die "sha256sum not found"

host_arch=$(dpkg --print-architecture 2>/dev/null || case "$(uname -m)" in
  x86_64|amd64) echo amd64 ;; aarch64|arm64) echo arm64 ;; *) echo "$(uname -m)" ;;
esac)

# Ensure the engine can run a foreign platform (qemu/binfmt). Best-effort
# auto-register; fatal for that arch if it still can't.
ensure_platform() {
  local arch="$1"
  "$ENGINE" run --rm --platform "linux/$arch" docker.io/library/alpine:3.22 true 2>/dev/null && return 0
  info "registering qemu/binfmt for linux/$arch (foreign-arch cross-build)"
  "$ENGINE" run --rm --privileged docker.io/tonistiigi/binfmt --install "$arch" >/dev/null 2>&1 || true
  "$ENGINE" run --rm --platform "linux/$arch" docker.io/library/alpine:3.22 true 2>/dev/null \
    || die "cannot run linux/$arch under $ENGINE — install qemu-user-static/binfmt, or run this on native $arch hardware"
}

# Pinned build inputs rot silently (an EOL'd Alpine, a vanished Go tarball) —
# verify them before spending an hour on multi-arch builds. Hard failures
# block the release; near-EOL warnings print but proceed.
info "checking pinned build inputs"
"$repo/hack/check-pins.sh" || die "pinned build inputs failed verification — bump the pins (see hack/check-pins.sh output) before publishing"

mkdir -p "$OUTDIR"
VARIANTS_TSV=""   # arch<TAB>file<TAB>sha256<TAB>size, one per line
BASE_VERSION=""

build_arch() {
  local arch="$1"
  local bdir stage out sha size
  bdir=$(mktemp -d)
  stage="$bdir/stage"
  mkdir -p "$stage/bin"

  info "[$arch] building binaries + rootfs (${arch} == $host_arch native? $([ "$arch" = "$host_arch" ] && echo yes || echo NO — qemu cross))"
  # Force a clean per-arch build: make's file targets would otherwise reuse
  # the previous arch's bin/gocryptfs etc. — and bin/xbin-iroh, the app
  # tunnel's sidecar, which `make build` embeds in xbind (D204) from
  # internal/apptunnel/sidecar/embedded/xbin-iroh.linux-<arch>.gz.
  [ -d "$repo/bin/sealed" ] && rm -rf "$repo/bin/sealed"   # the previous arch's sealed backends (same names)
  rm -f "$repo/bin/xbind" "$repo/bin/bx" "$repo/bin/gocryptfs" "$repo/bin/fuse-overlayfs" \
        "$repo/bin/xbin-vmagent" "$repo/bin/firecracker" "$repo/bin/vmlinux" "$repo/bin/mkfs.erofs" \
        "$repo/bin/qemu-system-x86_64" "$repo/bin/qemu-bios-microvm.bin" "$repo/bin/qemu-pvh.bin" \
        "$repo/bin/vhost-device-vsock" "$repo/bin/xbin-iroh" \
        "$repo/internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz"

  # GOCRYPTFS_REQUIRE_PINNED: the release's gocryptfs — the binary that
  # holds people's keys — is built from pinned sources in the pinned
  # builder image, or the build fails (hack/build-gocryptfs.sh).
  local env_pre=(DOCKER="$ENGINE" GOCRYPTFS_REQUIRE_PINNED=1)
  if [ "$arch" != "$host_arch" ]; then
    ensure_platform "$arch"
    env_pre+=(PLATFORM="linux/$arch" GOOS=linux GOARCH="$arch")
  fi
  env "${env_pre[@]}" make -C "$repo" build
  [ -s "$repo/internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz" ] \
    || die "[$arch] make build embedded no iroh sidecar (internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz)"
  env "${env_pre[@]}" make -C "$repo" rootfs ROOTFS="$bdir/rootfs"
  # VM sandboxes (D89) are amd64-only for now: the guest kernel config is
  # x86_64's (and QEMU, for hosts without KVM, emulates x86_64). Optional in
  # the bundle — the installer warns when absent.
  if [ "$arch" = amd64 ]; then
    env "${env_pre[@]}" ARCH=x86_64 make -C "$repo" vm-assets
  fi

  local b
  for b in xbind bx gocryptfs fuse-overlayfs xbin-vmagent; do
    [ -f "$repo/bin/$b" ] || die "[$arch] build produced no bin/$b"
    cp "$repo/bin/$b" "$stage/bin/$b"
  done
  for b in firecracker vmlinux mkfs.erofs qemu-system-x86_64 qemu-bios-microvm.bin qemu-pvh.bin vhost-device-vsock; do
    if [ -f "$repo/bin/$b" ]; then cp "$repo/bin/$b" "$stage/bin/$b"; else info "[$arch] no bin/$b — this bundle has no VM sandboxes"; fi
  done
  # The sealed components' backends (D227): bin/sealed/<name>-<digest>, built
  # by `make build` for this arch from the source xbind embeds. A production
  # xbind never compiles one, so a bundle without one of them would ship a
  # component that can't run: checked here against the table (host-run).
  mkdir -p "$stage/bin/sealed"
  if [ -d "$repo/bin/sealed" ]; then cp -a "$repo/bin/sealed/." "$stage/bin/sealed/"; fi
  env -u GOOS -u GOARCH CGO_ENABLED=0 go run ./cmd/xbind sealed-build --check --os linux --arch "$arch" --out "$stage/bin/sealed" \
    || die "[$arch] bin/sealed doesn't hold this source's sealed backends"
  mv "$bdir/rootfs" "$stage/rootfs"
  cp -a "$repo/sdk" "$stage/sdk"

  [ -n "$BASE_VERSION" ] || BASE_VERSION=$(cat "$stage/rootfs/etc/xbin-base-version" 2>/dev/null || echo unknown)

  out="$OUTDIR/xbin-$TAG-linux-$arch.tar.zst"
  info "[$arch] packing $out"
  # Level 19 with a 128 MiB window (--long=27): a GitHub release file must be
  # under 2 GiB, and at the old level 6 the amd64 bundle of v0.3.98 came to
  # 2.15 GiB (1.74 GiB like this, from the same 6 GiB of files). 2^27 is the
  # largest window a plain `zstd -d` reads without flags — what install.sh
  # runs; a larger one would need --long there too.
  tar -C "$stage" -cf - bin rootfs sdk | zstd -T0 -19 --long=27 -q -f -o "$out"
  sha=$(sha256sum "$out" | cut -d' ' -f1)
  size=$(stat -c %s "$out" 2>/dev/null || wc -c <"$out")
  # Said here, before anything is uploaded: the release would otherwise be
  # created and its manifest published, with this bundle refused (v0.3.98).
  [ "$size" -lt "$MAX_ASSET" ] || die "[$arch] $(basename "$out") is $((size/1024/1024)) MiB: a GitHub release file must be under $((MAX_ASSET/1024/1024)) MiB — the base image has to lose weight (docker/rootfs.Dockerfile) before this release can be published"
  VARIANTS_TSV="${VARIANTS_TSV}${arch}	$(basename "$out")	${sha}	${size}
"
  # Best-effort cleanup: the staged rootfs carries a read-only Go module cache
  # (/root/go/pkg/mod, mode 0444) that plain rm refuses — chmod first, never fatal.
  chmod -R u+w "$bdir" 2>/dev/null || true
  rm -rf "$bdir" 2>/dev/null || true
  info "[$arch] done: $(basename "$out") ($((size/1024/1024)) MiB, sha256 ${sha:0:12}…)"
}

IFS=',' read -r -a arch_list <<<"$ARCHES"
for a in "${arch_list[@]}"; do build_arch "$a"; done

# --- manifest (no jq: emit via python3, which every publisher host has) ------
MANIFEST="$OUTDIR/release-manifest.json"
VARIANTS_TSV="$VARIANTS_TSV" TAG="$TAG" BASE_VERSION="$BASE_VERSION" python3 - "$MANIFEST" <<'PY'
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
info "wrote $MANIFEST"

if [ "$UPLOAD" = 1 ]; then
  command -v gh >/dev/null || die "gh not found — install it or pass --no-upload"
  gh auth status >/dev/null 2>&1 || die "gh is not authenticated (gh auth login) — or pass --no-upload"
  gh release view "$TAG" >/dev/null 2>&1 \
    || gh release create "$TAG" --title "$TAG" --notes "xbin $TAG — prebuilt install bundles (see release-manifest.json)."
  # The bundles first and the manifest last: the manifest is what an
  # installer or an updater reads, and it must never name a file that is
  # not there yet.
  # shellcheck disable=SC2046
  gh release upload "$TAG" $(ls "$OUTDIR"/xbin-"$TAG"-linux-*.tar.zst) --clobber
  gh release upload "$TAG" "$MANIFEST" --clobber
  info "uploaded manifest + $(echo "$ARCHES" | tr ',' ' ') bundle(s) to release $TAG"
else
  info "artifacts in $OUTDIR (not uploaded; --no-upload)"
fi
