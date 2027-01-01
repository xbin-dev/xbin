#!/bin/sh
# Builds xbin-icon, xbind's tile icon renderer (D368, sidecar/xbin-icon):
# resvg compiled to WebAssembly (wasm32-unknown-unknown, no imports), which
# xbind runs inside itself under wazero to draw a tile's icon.svg
# (internal/tileicon). A .wasm is the same file on every architecture, so
# the build is COMMITTED, gzipped: internal/tileicon/xbin-icon.wasm.gz —
# `make dev`, `go test` and CI's unit jobs need no docker and no Rust.
# --verify rebuilds it from the crate and fails unless the build is the
# committed module byte for byte (make release, CI's icon-check job).
#
# The builder is the iroh sidecar's digest-pinned image (hack/build-xbin-
# iroh.sh) plus the wasm32 standard library of the same Rust release;
# `--locked`, so the committed Cargo.lock is what is built; fixed paths
# (/src, the image's cargo home), so the build doesn't depend on where it
# runs.
#
#   hack/build-xbin-icon.sh            # rebuild and write internal/tileicon/xbin-icon.wasm.gz
#   hack/build-xbin-icon.sh --verify   # rebuild; fail unless it equals the committed module
#   hack/build-xbin-icon.sh --test     # cargo fmt --check, clippy, test (make icon-check)
#   hack/build-xbin-icon.sh --deny     # cargo deny: advisories + licences (make release)
#
# Env: DOCKER, XBIN_ICON_BUILDER (another image).
set -eu

BUILDER="${XBIN_ICON_BUILDER:-ghcr.io/rust-cross/cargo-zigbuild:0.24.0@sha256:eb5578cfc06e070a09deb7b5852474bd128a4e561f9f123261b5ed2405e478b1}"
CARGO_DENY_VERSION=0.20.2
DOCKER="${DOCKER:-docker}"
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CRATE="$ROOT/sidecar/xbin-icon"
BLOB="$ROOT/internal/tileicon/xbin-icon.wasm.gz"
SUMFILE="$ROOT/internal/tileicon/xbin-icon.wasm.sha256"
TARGET=wasm32-unknown-unknown

MODE=build
case "${1:-}" in
  --verify) MODE="verify" ;;
  --test) MODE="test" ;;
  --deny) MODE="deny" ;;
  -h|--help) sed -n '2,22p' "$0"; exit 0 ;;
  "") ;;
  *) echo "build-xbin-icon: unknown argument $1 (--verify, --test, --deny)" >&2; exit 2 ;;
esac

ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
mkdir -p "$ctx/src"
# the crate, minus a local target/
tar -C "$CRATE" --exclude=./target -cf - . | tar -C "$ctx/src" -xf -

cat > "$ctx/Dockerfile" <<EOF
FROM ${BUILDER} AS base
RUN rustup target add ${TARGET}
WORKDIR /src
COPY src/ /src/

FROM base AS build
RUN --mount=type=cache,id=xbin-icon-cargo,target=/usr/local/cargo/registry \\
    cargo build --locked --release --target ${TARGET} --target-dir /tmp/target \\
 && cp /tmp/target/${TARGET}/release/xbin_icon.wasm /xbin-icon.wasm

FROM base AS test
RUN --mount=type=cache,id=xbin-icon-cargo,target=/usr/local/cargo/registry \\
    rustup component add rustfmt clippy >/dev/null 2>&1; \\
    { cargo fmt --check && cargo clippy --locked --all-targets -- -D warnings \\
      && cargo clippy --locked --target ${TARGET} -- -D warnings \\
      && cargo test --locked; } > /test.log 2>&1; rc=\$?; cat /test.log; echo "rc=\$rc" >> /test.log; exit 0

FROM base AS deny
RUN --mount=type=cache,id=xbin-icon-cargo,target=/usr/local/cargo/registry \\
    cargo install --locked cargo-deny --version ${CARGO_DENY_VERSION} --root /opt/deny
RUN --mount=type=cache,id=xbin-icon-cargo,target=/usr/local/cargo/registry \\
    /opt/deny/bin/cargo-deny --locked check advisories licenses > /deny.log 2>&1; rc=\$?; cat /deny.log; echo "rc=\$rc" >> /deny.log; exit 0

FROM scratch AS build-out
COPY --from=build /xbin-icon.wasm /xbin-icon.wasm
FROM scratch AS test-out
COPY --from=test /test.log /test.log
FROM scratch AS deny-out
COPY --from=deny /deny.log /deny.log
EOF

# run <target>: the stage's file(s) land in $ctx/out. Both stages are made
# anew: the verdict is read from the file, and the one that only copies it was
# taken from the cache at times, with the file of an earlier run.
run() {
  DOCKER_BUILDKIT=1 "$DOCKER" build --progress=plain --no-cache-filter "$1" --no-cache-filter "$1-out" -f "$ctx/Dockerfile" \
    --target "$1-out" -o "type=local,dest=$ctx/out" "$ctx" > "$ctx/build.log" 2>&1 || {
    tail -40 "$ctx/build.log" >&2
    echo "build-xbin-icon: the docker build failed" >&2
    exit 1
  }
}

# the stage's own exit code, which it writes as the log's last line
stage_rc() {
  rc=$(sed -n 's/^rc=\([0-9]*\)$/\1/p' "$1" | tail -1)
  [ "${rc:-1}" = 0 ]
}

case "$MODE" in
  test)
    echo ">> icon-check: cargo fmt, clippy (host and $TARGET), test in $BUILDER"
    run test
    grep -E '^(test |error|warning: |Diff in|failures|---- |test result)|FAILED|panicked' "$ctx/out/test.log" || true
    stage_rc "$ctx/out/test.log" || { echo "icon-check: FAILED" >&2; exit 1; }
    ;;
  deny)
    echo ">> cargo deny $CARGO_DENY_VERSION: advisories + licences (sidecar/xbin-icon/deny.toml)"
    run deny
    tail -20 "$ctx/out/deny.log"
    stage_rc "$ctx/out/deny.log" || { echo "cargo deny: FAILED" >&2; exit 1; }
    ;;
  build|verify)
    echo ">> building xbin-icon for $TARGET in $BUILDER (needs $DOCKER; cached after)"
    run build
    wasm="$ctx/out/xbin-icon.wasm"
    sum=$(sha256sum < "$wasm" | cut -d' ' -f1)
    size=$(wc -c < "$wasm" | tr -d ' ')
    have=""
    [ -f "$BLOB" ] && have=$(gzip -dc "$BLOB" | sha256sum | cut -d' ' -f1)
    pinned=$(cut -d' ' -f1 "$SUMFILE" 2>/dev/null || true)
    if [ "$MODE" = verify ]; then
      if [ "$have" != "$sum" ] || [ "$pinned" != "$sum" ]; then
        echo "build-xbin-icon --verify: FAILED: the build from sidecar/xbin-icon is $sum ($size bytes);" >&2
        echo "  committed: ${have:-none} (internal/tileicon/xbin-icon.wasm.gz), pinned: ${pinned:-none} (xbin-icon.wasm.sha256)." >&2
        echo "  A crate change needs hack/build-xbin-icon.sh and both files committed; otherwise find what made the build differ." >&2
        exit 1
      fi
      echo ">> verified: the build is the committed module ($sum, $size bytes)"
    else
      if [ "$have" != "$sum" ]; then # an unchanged module keeps its gzip bytes
        gzip -9 -n -c "$wasm" > "$BLOB.tmp"
        mv "$BLOB.tmp" "$BLOB"
      fi
      printf '%s  xbin-icon.wasm\n' "$sum" > "$SUMFILE"
      echo ">> $BLOB: module $sum, $size bytes ($(wc -c < "$BLOB" | tr -d ' ') gzipped)"
    fi
    ;;
esac
