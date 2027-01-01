#!/usr/bin/env bash
# hack/build-rootfs-buildx.sh — hack/build-rootfs.sh's base rootfs, built by
# a BuildKit builder (docker buildx) with a build cache that outlives the
# builder. deploy/publish-release.sh runs it for an arch when
# XBIN_BUILDX_BUILDER names a builder; plain docker/podman and `make rootfs`
# keep hack/build-rootfs.sh.
#
#   XBIN_BUILDX_BUILDER=<builder> [PLATFORM=linux/<arch>] [XBIN_BUILD_CACHE=<dir>|off] \
#     [XBIN_ROOTFS_TAG=<image>] [DOCKER=<docker>] hack/build-rootfs-buildx.sh <output-dir>
#
# The cache: <XBIN_BUILD_CACHE>/<arch> (default
# ${XDG_CACHE_HOME:-~/.cache}/xbin/rootfs-buildcache/<arch>; "off": none) is
# an OCI layout of every layer of that arch's last successful build, the
# openssh stage's too (mode=max). The build imports it (--cache-from) and
# exports a fresh one to <arch>.new (--cache-to), which replaces <arch> only
# when the build succeeded and the export is whole. So it never holds more
# than one build's layers — old layers go with the directory they were in —
# and a failed build keeps the previous one. A failed export doesn't fail the
# build (ignore-error): it costs the next build its cache, nothing else.
#
# The tree is made as hack/build-rootfs.sh makes it: the image is loaded
# into the engine, a container of it created and exported, the stream
# unpacked by an unprivileged tar (none of the image's setuid, setgid or
# sticky bits nor its owners; VM guests put the bits back from
# /etc/xbin-rootfs-modes). NOT the builder's own filesystem export
# (--output type=tar|local): that walks the builder's live snapshots, which
# are not the image's layers. A step that changes nothing about a hardlinked
# file but touches it (every `bun add -g` re-chmods every global bin) copies
# that one name up in the builder's overlay, breaking the link there, while
# the layer differ drops the unchanged copy-up — the layers keep the link.
# The export then depends on whether the builder ran the steps or took them
# from a cache; for this image it lost 13 links, the 335 MB arm64 claude
# binary twice in the bundle. With a warm cache the load costs seconds (the
# engine has every unchanged layer).
#
# The base version is stamped by hack/build-rootfs.sh's recipe hash, over
# the same two files: docker/rootfs.Dockerfile + hack/build-rootfs.sh. That
# script's bytes are part of every install's base version (a change makes
# every terminal upgrade its base), so it is left alone; keep the two
# formulas the same (hack/release.test.mjs checks they agree).
set -euo pipefail

OUT="${1:?usage: XBIN_BUILDX_BUILDER=<builder> hack/build-rootfs-buildx.sh <output-dir>}"
BUILDER="${XBIN_BUILDX_BUILDER:?XBIN_BUILDX_BUILDER names the buildx builder}"
DOCKER="${DOCKER:-docker}"

repo=$(cd "$(dirname "$0")/.." && pwd)
arch="${PLATFORM:-linux/$(go env GOARCH)}"; arch="${arch#linux/}"
TAG="${XBIN_ROOTFS_TAG:-xbin-rootfs:dev-$arch}"

cache=""
case "${XBIN_BUILD_CACHE:-}" in
  off) ;;
  "") cache="${XDG_CACHE_HOME:-$HOME/.cache}/xbin/rootfs-buildcache/$arch" ;;
  *) cache="$XBIN_BUILD_CACHE/$arch" ;;
esac

ctx=$(mktemp -d)
cid=""
cleanup() {
  rm -rf "$ctx"
  if [ -n "$cache" ]; then rm -rf "$cache.new"; fi
  if [ -n "$cid" ]; then "$DOCKER" rm "$cid" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
trap 'exit 143' TERM
trap 'exit 130' INT

# The Dockerfile COPYs a bx of the image's arch from the build context.
cp "$repo/docker/rootfs.Dockerfile" "$ctx/Dockerfile"
( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$ctx/bx" ./cmd/bx )

flags=(--builder "$BUILDER" --platform "linux/$arch")
if [ -n "$cache" ]; then
  mkdir -p "$(dirname "$cache")"
  rm -rf "$cache.new"
  if [ -f "$cache/index.json" ]; then
    flags+=(--cache-from "type=local,src=$cache")
    echo ">> build cache: $cache ($(du -sh "$cache" 2>/dev/null | cut -f1))"
  else
    echo ">> build cache: $cache (empty: a cold build)"
  fi
  flags+=(--cache-to "type=local,dest=$cache.new,mode=max,ignore-error=true")
fi

echo ">> building $TAG (linux/$arch) on builder $BUILDER"
if [ -n "${XBIN_ROOTFS_BEST_EFFORT:-}" ]; then flags+=(--build-arg "BEST_EFFORT=$XBIN_ROOTFS_BEST_EFFORT"); fi # as hack/build-rootfs.sh
"$DOCKER" buildx build "${flags[@]}" --load -t "$TAG" "$ctx"

echo ">> unpacking to $OUT"
mkdir -p "$OUT"
cid=$("$DOCKER" create --platform "linux/$arch" "$TAG")
"$DOCKER" export "$cid" | tar -C "$OUT" -xf -
"$DOCKER" rm "$cid" >/dev/null
cid=""

# hack/build-rootfs.sh's stamp, over the same two files (see above).
ver=$(cat "$repo/docker/rootfs.Dockerfile" "$repo/hack/build-rootfs.sh" | sha256sum | cut -c1-12)
printf '%s\n' "$ver" > "$OUT/etc/xbin-base-version"
echo ">> base version $ver"

if [ -n "$cache" ]; then
  if [ -f "$cache.new/index.json" ]; then
    rm -rf "$cache.old"
    if [ -e "$cache" ]; then mv "$cache" "$cache.old"; fi
    mv "$cache.new" "$cache"
    rm -rf "$cache.old"
    echo ">> build cache kept: $cache ($(du -sh "$cache" 2>/dev/null | cut -f1))"
  else
    echo ">> build cache NOT exported (see the build's output); the next build of linux/$arch starts from $([ -e "$cache" ] && echo "the previous one" || echo "nothing")"
  fi
fi
