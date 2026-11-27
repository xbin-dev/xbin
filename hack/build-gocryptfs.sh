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
# WHAT IS PINNED. gocryptfs handles the keys of people's homes (D254), so
# what it is built from is held three ways:
#   - each source by the COMMIT its tag named when it was pinned, and by
#     the Go module hash (h1:) of that tree. Both are checked, in both
#     build paths, by the same script (the "inner build" below): the
#     module is fetched through the Go module proxy, go checks it against
#     the checksum database, and this script checks the hash and the
#     commit the proxy reports against the pins. A tag that was moved, or
#     a tree that differs by a byte, fails the build.
#   - the builder image by DIGEST — see BUILDER_DIGEST. NOT PINNED YET: the
#     digest has to be looked up in the registry once, and whoever wrote
#     this had neither docker nor the network to do it with. Until it is
#     filled in, a source build warns, and a build for a PUBLISHED set
#     (hack/publish-helpers.sh sets GOCRYPTFS_REQUIRE_PINNED=1) is refused.
#   - GOCRYPTFS_LOCAL=1 builds with this machine's go instead of docker (a
#     developer's box without an engine, or one that may not run it): the
#     same inner build, so the same sources and the same checks. The go
#     that compiles is then this machine's, not the image's: a release's
#     binary comes from the docker build.
#
# Not run through docker since the inner build was shared between the two
# paths (2026-11-27): the local path is what was exercised.
set -eu

DEST="${1:-./bin}"
VERSION="${GOCRYPTFS_VERSION:-v2.6.1}"
GOFUSE_VERSION="${GOFUSE_VERSION:-v2.8.0}"
DOCKER="${DOCKER:-docker}"
PATCHES="$(cd "$(dirname "$0")" && pwd)/gocryptfs-patches"
GOFUSE_PATCHES="$(cd "$(dirname "$0")" && pwd)/gofuse-patches"

# The pins of the two versions above: <h1 module hash> <commit>. Another
# version (an override) has none here: it builds with a warning, and never
# for a published set.
pins() { # <module> <version>
    case "$1@$2" in
        github.com/rfjakob/gocryptfs/v2@v2.6.1)
            echo "h1:yyhDLsJM+KGuIoafppjPoIOFZQSZqxMjQkVuhKxsVKA= 25e85a4454e93643ad92397d01ed532a360d7ee2" ;;
        github.com/hanwen/go-fuse/v2@v2.8.0)
            echo "h1:wV8rG7rmCz8XHSOwBZhG5YcVqcYjkzivjmbaMafPlAs= ee34567408d6ab557a0169089879ec111bd74408" ;;
    esac
}
GOCRYPTFS_PINS=$(pins github.com/rfjakob/gocryptfs/v2 "$VERSION")
GOFUSE_PINS=$(pins github.com/hanwen/go-fuse/v2 "$GOFUSE_VERSION")

# The builder image of the docker build: the tag says what it is, the
# digest pins it. To fill the digest in (one registry lookup):
#   docker buildx imagetools inspect docker.io/library/golang:alpine --format '{{.Manifest.Digest}}'
# — the digest of the image INDEX, so that it holds for amd64 and arm64.
BUILDER_IMAGE="docker.io/library/golang:alpine"
BUILDER_DIGEST=""
BUILDER="${GOCRYPTFS_BUILDER:-$BUILDER_IMAGE${BUILDER_DIGEST:+@$BUILDER_DIGEST}}"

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
mkdir -p "$ctx/patches" "$ctx/gofuse-patches"
cp "$PATCHES"/*.patch "$ctx/patches/"
cp "$GOFUSE_PATCHES"/*.patch "$ctx/gofuse-patches/"

# The inner build: fetch, verify, patch, build — the SAME words on the host
# (GOCRYPTFS_LOCAL) and in the builder image. It reads WORK (a scratch
# directory), OUT (the binary to write), PATCHES and GOFUSE_PATCHES (the
# two patch directories), VERSION and GOFUSE_VERSION, and the pins.
cat > "$ctx/build-inner.sh" <<'INNER'
#!/bin/sh
set -eu
: "${WORK:?}" "${OUT:?}" "${PATCHES:?}" "${GOFUSE_PATCHES:?}" "${VERSION:?}" "${GOFUSE_VERSION:?}"

# field <json> <name>: the value of a string field of `go mod download
# -json` (one field per line; "Sum" is not "GoModSum").
field() { printf '%s\n' "$1" | sed -n 's/^[[:space:]]*"'"$2"'": "\(.*\)",\{0,1\}$/\1/p' | head -1; }

# fetch_module <module> <version> <pins: "h1 commit" or ""> <dest>: the
# module through the proxy — go checks it against the checksum database —
# its hash and the commit the proxy reports checked against the pins, the
# tree copied writable to <dest>.
fetch_module() {
    info=$(cd "$WORK" && GOFLAGS=-mod=mod go mod download -json "$1@$2") || {
        echo "error: go mod download $1@$2 failed" >&2
        exit 1
    }
    dir=$(field "$info" Dir)
    sum=$(field "$info" Sum)
    commit=$(field "$info" Hash)
    if [ -z "$dir" ] || [ ! -d "$dir" ]; then
        echo "error: go mod download $1@$2 gave no directory" >&2
        exit 1
    fi
    if [ -z "$3" ]; then
        echo "warning: $1@$2 is not a pinned version (an override): building $sum, commit ${commit:-unknown}, unchecked" >&2
    else
        want_sum=${3%% *}
        want_commit=${3##* }
        if [ "$sum" != "$want_sum" ]; then
            echo "error: $1@$2 is $sum, pinned $want_sum" >&2
            exit 1
        fi
        if [ "$commit" != "$want_commit" ]; then
            echo "error: $1@$2 is commit ${commit:-(the proxy did not say)}, pinned $want_commit" >&2
            exit 1
        fi
        echo ">> $1@$2: $sum, commit $commit — as pinned"
    fi
    cp -r "$dir" "$4"
    chmod -R u+w "$4"
}

printf 'module xbin-gocryptfs-build\n\ngo 1.21\n' > "$WORK/go.mod"
fetch_module github.com/rfjakob/gocryptfs/v2 "$VERSION" "${GOCRYPTFS_PINS:-}" "$WORK/src"
fetch_module github.com/hanwen/go-fuse/v2 "$GOFUSE_VERSION" "${GOFUSE_PINS:-}" "$WORK/go-fuse"
# Apply both patchsets, in name order; any hunk failure aborts the build.
for p in "$PATCHES"/*.patch; do
    echo ">> applying $(basename "$p")"
    patch -p1 -s -d "$WORK/src" < "$p"
done
for p in "$GOFUSE_PATCHES"/*.patch; do
    echo ">> applying $(basename "$p") (go-fuse)"
    patch -p1 -s -d "$WORK/go-fuse" < "$p"
done
cd "$WORK/src"
go mod edit -replace "github.com/hanwen/go-fuse/v2=$WORK/go-fuse"
# without_openssl → Go stdlib crypto only (no CGO); fully static binary.
GOFLAGS=-mod=mod GOWORK=off CGO_ENABLED=0 go build -trimpath -tags without_openssl \
    -ldflags "-s -w -X main.GitVersion=${VERSION}+xbin -X main.BuildFlags=static" \
    -o "$OUT" .
INNER

if [ -n "${GOCRYPTFS_LOCAL:-}" ]; then
    if [ -n "${GOCRYPTFS_REQUIRE_PINNED:-}" ]; then
        echo "error: a published gocryptfs is built in the pinned builder image, not with this machine's go (GOCRYPTFS_LOCAL)" >&2
        exit 1
    fi
    echo ">> building static gocryptfs ${VERSION}+xbin with $(go version | cut -d' ' -f3) (GOCRYPTFS_LOCAL)"
    mkdir "$ctx/work"
    WORK="$ctx/work" OUT="$DEST/gocryptfs" PATCHES="$ctx/patches" GOFUSE_PATCHES="$ctx/gofuse-patches" \
        VERSION="$VERSION" GOFUSE_VERSION="$GOFUSE_VERSION" \
        GOCRYPTFS_PINS="$GOCRYPTFS_PINS" GOFUSE_PINS="$GOFUSE_PINS" \
        sh "$ctx/build-inner.sh"
    chmod +x "$DEST/gocryptfs"
    check_built
    exit 0
fi

case "$BUILDER" in
    *@sha256:*) ;;
    *)
        if [ -n "${GOCRYPTFS_REQUIRE_PINNED:-}" ]; then
            echo "error: the builder image ($BUILDER) is not pinned by digest — set BUILDER_DIGEST in $0 (the lookup is in its comment) before a gocryptfs is published" >&2
            exit 1
        fi
        echo "warning: the builder image ($BUILDER) is not pinned by digest — fine for a build of your own, never for a published one (BUILDER_DIGEST in $0)" >&2 ;;
esac
if [ -n "${GOCRYPTFS_REQUIRE_PINNED:-}" ] && { [ -z "$GOCRYPTFS_PINS" ] || [ -z "$GOFUSE_PINS" ]; }; then
    echo "error: gocryptfs $VERSION / go-fuse $GOFUSE_VERSION are not the pinned versions — a published gocryptfs is built from pinned sources" >&2
    exit 1
fi

cat > "$ctx/Dockerfile" <<EOF
FROM ${BUILDER} AS build
RUN apk add --no-cache patch
COPY patches/ /patches/
COPY gofuse-patches/ /gofuse-patches/
COPY build-inner.sh /build-inner.sh
RUN mkdir /work && WORK=/work OUT=/gocryptfs PATCHES=/patches GOFUSE_PATCHES=/gofuse-patches \\
    VERSION="${VERSION}" GOFUSE_VERSION="${GOFUSE_VERSION}" \\
    GOCRYPTFS_PINS="${GOCRYPTFS_PINS}" GOFUSE_PINS="${GOFUSE_PINS}" \\
    sh /build-inner.sh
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
