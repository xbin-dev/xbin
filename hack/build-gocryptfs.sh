#!/bin/sh
# Builds a STATIC gocryptfs binary from source (pinned) and drops it where
# xbind looks (next to its own binary). xbind mounts each *encrypted* resource
# (filesystem/sqlite) with it: ciphertext lives under data/resources-enc/, the
# decrypted view is bind-mounted into the component sandbox, and the key is
# derived from the vault barrier — so a stolen workspace/disk yields only
# ciphertext (plans/vault-data.md).
#
# Two pinned sources are patched before building:
#   - gocryptfs + hack/gocryptfs-patches/, applied in name order: the xbin
#     single-tenant mode (-xbin-single-tenant), which container-store
#     resources need (docs/resources.md), and serving an inherited FUSE fd
#     as root (-xbin-fuse-fd), which encrypted homes need
#     (plans/homes/encrypted-homes.md, D254);
#   - go-fuse + hack/gofuse-patches/: the FUSE writeback-cache opt-in the
#     single-tenant mode uses to batch small writes (go-fuse never wired
#     the flag upstream). Wired in with a local `replace`.
# A patch that no longer applies fails the build loudly rather than shipping
# a binary that silently lacks the mode.
#
# Built with `-tags without_openssl` so it's pure-Go and fully static (no CGO,
# no libcrypto) — one portable binary across host distros, same spirit as
# build-fuse-overlayfs.sh. At runtime it needs fusermount3 (the fuse3 package,
# which the installer already pulls in) to mount rootlessly.
#
#   hack/build-gocryptfs.sh [dest-dir]     # default: ./bin
#
# GOCRYPTFS_LOCAL=1 builds with this machine's go instead of docker (a
# developer's box without an engine, or one that may not run it): the same
# two pinned versions, fetched as Go modules — each checked against the
# h1: hash pinned below, and by go against the checksum database — copied
# out of the module cache, patched and built with the same tags and flags.
# The go that builds it is this machine's, not the image's: a release's
# binary comes from the docker build.
set -eu

DEST="${1:-./bin}"
VERSION="${GOCRYPTFS_VERSION:-v2.6.1}"
GOFUSE_VERSION="${GOFUSE_VERSION:-v2.8.0}"
DOCKER="${DOCKER:-docker}"
PATCHES="$(cd "$(dirname "$0")" && pwd)/gocryptfs-patches"
GOFUSE_PATCHES="$(cd "$(dirname "$0")" && pwd)/gofuse-patches"

# The pinned versions' module hashes (go.sum's h1:), for GOCRYPTFS_LOCAL.
GOCRYPTFS_H1_v2_6_1="h1:yyhDLsJM+KGuIoafppjPoIOFZQSZqxMjQkVuhKxsVKA="
GOFUSE_H1_v2_8_0="h1:wV8rG7rmCz8XHSOwBZhG5YcVqcYjkzivjmbaMafPlAs="

# check_built: the two modes are not optional — container-store resources are
# held without the first (internal/resenc probes for it at mount time), and
# no home is encrypted without the second (internal/homestore's probe).
check_built() {
    "$DEST/gocryptfs" --version | head -1
    for mode in xbin-single-tenant xbin-fuse-fd; do
        "$DEST/gocryptfs" -hh 2>&1 | grep -q -- "$mode" || {
            echo "error: built gocryptfs lacks -$mode (patch not applied?)" >&2
            exit 1
        }
    done
    echo ">> built $DEST/gocryptfs (xbind next to it uses it automatically)"
}

mkdir -p "$DEST"
DEST=$(cd "$DEST" && pwd)
ctx=$(mktemp -d)
# (the module cache's files are read-only, and so are their copies)
trap 'chmod -R u+w "$ctx" 2>/dev/null; rm -rf "$ctx"' EXIT

if [ -n "${GOCRYPTFS_LOCAL:-}" ]; then
    echo ">> building static gocryptfs ${VERSION}+xbin with $(go version | cut -d' ' -f3) (GOCRYPTFS_LOCAL)"
    # fetch_module <module path> <version> <pinned h1 or ""> <dest>: the
    # module from the proxy, its hash checked, copied writable to <dest>.
    fetch_module() {
        info=$(cd "$ctx" && GOFLAGS=-mod=mod go mod download -json "$1@$2") || {
            echo "error: go mod download $1@$2 failed" >&2
            exit 1
        }
        dir=$(printf '%s\n' "$info" | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",\{0,1\}$/\1/p')
        sum=$(printf '%s\n' "$info" | sed -n 's/^[[:space:]]*"Sum": "\(.*\)",\{0,1\}$/\1/p')
        if [ -z "$dir" ] || [ ! -d "$dir" ]; then
            echo "error: go mod download $1@$2 gave no directory" >&2
            exit 1
        fi
        if [ -n "$3" ] && [ "$sum" != "$3" ]; then
            echo "error: $1@$2 is $sum, pinned $3" >&2
            exit 1
        fi
        [ -n "$3" ] || echo "warning: $1@$2 has no hash pinned here (a version override): $sum" >&2
        cp -r "$dir" "$4"
        chmod -R u+w "$4"
    }
    printf 'module xbin-gocryptfs-build\n\ngo 1.21\n' > "$ctx/go.mod"
    pin=""
    [ "$VERSION" = v2.6.1 ] && pin=$GOCRYPTFS_H1_v2_6_1
    fetch_module github.com/rfjakob/gocryptfs/v2 "$VERSION" "$pin" "$ctx/src"
    pin=""
    [ "$GOFUSE_VERSION" = v2.8.0 ] && pin=$GOFUSE_H1_v2_8_0
    fetch_module github.com/hanwen/go-fuse/v2 "$GOFUSE_VERSION" "$pin" "$ctx/go-fuse"
    # Apply both patchsets; any hunk failure aborts the build.
    for p in "$PATCHES"/*.patch; do
        echo ">> applying $(basename "$p")"
        patch -p1 -s -d "$ctx/src" < "$p"
    done
    for p in "$GOFUSE_PATCHES"/*.patch; do
        echo ">> applying $(basename "$p") (go-fuse)"
        patch -p1 -s -d "$ctx/go-fuse" < "$p"
    done
    (
        cd "$ctx/src"
        go mod edit -replace "github.com/hanwen/go-fuse/v2=$ctx/go-fuse"
        # without_openssl → Go stdlib crypto only (no CGO); fully static binary.
        GOFLAGS=-mod=mod GOWORK=off CGO_ENABLED=0 go build -trimpath -tags without_openssl \
            -ldflags "-s -w -X main.GitVersion=${VERSION}+xbin -X main.BuildFlags=static" \
            -o "$DEST/gocryptfs" .
    )
    chmod +x "$DEST/gocryptfs"
    check_built
    exit 0
fi
mkdir -p "$ctx/patches" "$ctx/gofuse-patches"
cp "$PATCHES"/*.patch "$ctx/patches/"
cp "$GOFUSE_PATCHES"/*.patch "$ctx/gofuse-patches/"

cat > "$ctx/Dockerfile" <<EOF
FROM docker.io/library/golang:alpine AS build
RUN apk add --no-cache git patch
RUN git clone --depth 1 --branch ${VERSION} \\
    https://github.com/rfjakob/gocryptfs /src
RUN git clone --depth 1 --branch ${GOFUSE_VERSION} \\
    https://github.com/hanwen/go-fuse /go-fuse
COPY patches/*.patch /patches/
COPY gofuse-patches/*.patch /gofuse-patches/
# Apply both patchsets; any hunk failure aborts the build.
RUN set -e; for p in /patches/*.patch; do \\
        echo ">> applying \$(basename "\$p")"; \\
        patch -p1 -d /src < "\$p"; \\
    done; \\
    for p in /gofuse-patches/*.patch; do \\
        echo ">> applying \$(basename "\$p") (go-fuse)"; \\
        patch -p1 -d /go-fuse < "\$p"; \\
    done
WORKDIR /src
RUN go mod edit -replace github.com/hanwen/go-fuse/v2=/go-fuse
# without_openssl → Go stdlib crypto only (no CGO); fully static binary.
RUN CGO_ENABLED=0 go build -tags without_openssl \\
    -ldflags "-s -w -X main.GitVersion=${VERSION}+xbin -X main.BuildFlags=static" \\
    -o /gocryptfs .
FROM scratch AS out
COPY --from=build /gocryptfs /gocryptfs
EOF

echo ">> building static gocryptfs ${VERSION}+xbin (needs $DOCKER; cached after)"
# PLATFORM (e.g. linux/arm64) cross-builds via the engine's qemu emulation —
# set by deploy/publish-release.sh when producing a foreign-arch bundle.
DOCKER_BUILDKIT=1 "$DOCKER" build ${PLATFORM:+--platform "$PLATFORM"} -f "$ctx/Dockerfile" --target out \
    -o "type=local,dest=$DEST" "$ctx"
chmod +x "$DEST/gocryptfs"
check_built
