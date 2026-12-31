#!/bin/sh
# Builds a STATIC gocryptfs binary from source (pinned) and drops it where
# xbind looks (next to its own binary). xbind mounts each *encrypted* resource
# (filesystem/sqlite) with it: ciphertext lives under data/resources-enc/, the
# decrypted view is bind-mounted into the component sandbox, and the key is
# derived from the vault barrier — so a stolen workspace/disk yields only
# ciphertext (plans/vault-data.md).
#
# Two pinned sources are patched before building:
#   - gocryptfs + hack/gocryptfs-patches/, applied in name order; each says at
#     its top what it does and why:
#       0001  the single-tenant mode (-xbin-single-tenant), which
#             container-store resources need (docs/resources.md)
#       0002  serving an inherited FUSE fd as root (-xbin-fuse-fd), which
#             encrypted homes need (plans/homes/encrypted-homes.md, D254)
#       0003  a mount that outlives the service manager's stop signal and ends
#             with its starter (-xbin-stop-fd): a tile's volume stays up while
#             its backends save at a stop (D274)
#       0004  a file cut by its name is cut under its lock: without it files
#             were lost
#       0005  a sync covers what a file is found by, and what a power cut or a
#             kill left half made is finished
#       0006  what of SQLite's files reads as empty when it can't be read, for
#             SQLite puts it right then, or has no use for it
#       0007  less memory for a mount that does nothing, and a fault of Go's
#             for which a volume answered nobody for a minute
#       0008  whoever starts a mount is told of files that can't be read
#             (-xbin-event-fd)
#       0009  a mount ends when all that follows its unmount is done
#       0010  an undo log for what SQLite adds to its journals and logs, so that
#             a power cut or a kill in the middle of a write takes nothing that
#             was synced before (-xbin-no-undo switches it off);
#             and no block of any file stays half written when the disk is full
#       0011  after a file's mode or times were set the kernel looks at it
#             anew: else it could keep a page as it was before a write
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
#   - the builder image by an explicit version tag AND its DIGEST
#     (BUILDER_IMAGE, BUILDER_DIGEST): the go that compiles, and nothing
#     else — the build installs NO package into it. The patches are applied
#     by hack/applypatch, a few lines of Go's standard library run by the
#     image's own go (it used to be `apk add patch`, whatever version the
#     mirror had that day).
#   - a build for a RELEASE or a published helper set sets
#     GOCRYPTFS_REQUIRE_PINNED=1 (deploy/publish-release.sh,
#     hack/publish-helpers.sh): then a missing digest, an image named some
#     other way, a source version without pins, or GOCRYPTFS_LOCAL FAILS
#     the build, and the patch's own test must PASS, not skip.
#   - GOCRYPTFS_LOCAL=1 builds with this machine's go instead of docker (a
#     developer's box without an engine, or one that may not run it): the
#     same inner build, so the same sources, the same applier and the same
#     checks. The go that compiles is then this machine's, not the image's:
#     a release's binary comes from the docker build.
#
# The patches' own tests are run by the inner build before anything is
# compiled into a binary. Each is named TestXbin…; they call the front end
# without a mount, so they need neither FUSE nor root, and one that fails
# fails the build. One more, TestAsUserKeepsUndumpable (internal/syscallcompat:
# gocryptfs stays non-dumpable across its changes of ids), needs root and
# a second uid: the image's build is root; on a host it runs in a user
# namespace with a uid range where that can be had, and is otherwise
# reported as NOT RUN (GOCRYPTFS_PATCH_TEST=require makes that a failure).
#
# NOT RUN THROUGH DOCKER since the inner build was shared between the two
# paths, the digest was pinned and `apk add patch` dropped (2026-11-27):
# containers on the machine this was written on have no network. The local
# path is what was exercised; hack/applypatch was checked to leave exactly
# the trees `patch -p1` leaves, for all three patches.
set -eu

DEST="${1:-./bin}"
VERSION="${GOCRYPTFS_VERSION:-v2.6.1}"
GOFUSE_VERSION="${GOFUSE_VERSION:-v2.8.0}"
DOCKER="${DOCKER:-docker}"
PATCHES="$(cd "$(dirname "$0")" && pwd)/gocryptfs-patches"
GOFUSE_PATCHES="$(cd "$(dirname "$0")" && pwd)/gofuse-patches"
APPLYPATCH="$(cd "$(dirname "$0")" && pwd)/applypatch/main.go"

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

# The builder image of the docker build: an explicit go and alpine version
# (never "alpine" or "latest"), and the digest that pins it — the digest of
# the image INDEX, so that it holds for amd64 and arm64. Looked up on
# 2026-12-31. The go is go.mod's (hack/check-pins.sh fails for an older one).
# To move to another, change BOTH from one lookup:
#   docker buildx imagetools inspect docker.io/library/golang:<go>-alpine<ver> --format '{{.Manifest.Digest}}'
BUILDER_IMAGE="docker.io/library/golang:1.27.5-alpine3.24"
BUILDER_DIGEST="sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868"
BUILDER="${GOCRYPTFS_BUILDER:-$BUILDER_IMAGE${BUILDER_DIGEST:+@$BUILDER_DIGEST}}"
# The patches' own tests: run (the default: the one that could not be run is
# said), require (that one must pass too), skip.
PATCH_TEST="${GOCRYPTFS_PATCH_TEST:-run}"
[ -n "${GOCRYPTFS_REQUIRE_PINNED:-}" ] && PATCH_TEST=require

# check_built: the modes are not optional — container-store resources are
# held without the first (internal/resenc probes for it at mount time), no
# home is encrypted without the second (internal/homestore's probe),
# without the third a tile's volume ends at the stop signal (D274), without
# the fourth nobody hears of a file that can't be read, and without the fifth
# there is no undo log for SQLite's files.
check_built() {
    "$DEST/gocryptfs" --version | head -1
    for mode in xbin-single-tenant xbin-fuse-fd xbin-stop-fd xbin-event-fd xbin-no-undo; do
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
cp "$APPLYPATCH" "$ctx/applypatch.go"

# The inner build: fetch, verify, patch, build — the SAME words on the host
# (GOCRYPTFS_LOCAL) and in the builder image. It reads WORK (a scratch
# directory), OUT (the binary to write), PATCHES and GOFUSE_PATCHES (the
# two patch directories), APPLYPATCH (hack/applypatch's source),
# PATCH_TEST, VERSION and GOFUSE_VERSION, and the pins.
cat > "$ctx/build-inner.sh" <<'INNER'
#!/bin/sh
set -eu
: "${WORK:?}" "${OUT:?}" "${PATCHES:?}" "${GOFUSE_PATCHES:?}" "${APPLYPATCH:?}" "${VERSION:?}" "${GOFUSE_VERSION:?}"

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
# Apply both patchsets, in name order, with hack/applypatch (exact: no
# fuzz; the go that builds the binary builds the applier). Any hunk that
# does not apply aborts the build.
mkdir "$WORK/applypatch"
cp "$APPLYPATCH" "$WORK/applypatch/main.go"
(cd "$WORK/applypatch" && GOFLAGS= GOWORK=off CGO_ENABLED=0 go build -o "$WORK/applypatch/applypatch" main.go)
for p in "$PATCHES"/*.patch; do
    echo ">> applying $(basename "$p")"
    "$WORK/applypatch/applypatch" -p 1 -d "$WORK/src" < "$p"
done
for p in "$GOFUSE_PATCHES"/*.patch; do
    echo ">> applying $(basename "$p") (go-fuse)"
    "$WORK/applypatch/applypatch" -p 1 -d "$WORK/go-fuse" < "$p"
done
cd "$WORK/src"
go mod edit -replace "github.com/hanwen/go-fuse/v2=$WORK/go-fuse"
# The patches' own tests, before a binary is made of them: those named
# TestXbin…, which need nothing but the sources (gocryptfs's own beside them
# start a binary that isn't there yet, so these are picked by name)…
if [ "${PATCH_TEST:-run}" != skip ]; then
    t=$(GOFLAGS=-mod=mod GOWORK=off CGO_ENABLED=0 TMPDIR="$WORK" go test -count=1 -tags without_openssl \
        -run '^TestXbin' -v . ./internal/... 2>&1) || { printf '%s\n' "$t"; echo "error: a test of the patches failed" >&2; exit 1; }
    n=$(printf '%s\n' "$t" | grep -c '^--- PASS: TestXbin') || true
    not=$(printf '%s\n' "$t" | grep '^ *--- SKIP: TestXbin') || true
    if [ "$n" = 0 ] || { [ -n "$not" ] && [ "${PATCH_TEST:-run}" = require ]; }; then
        printf '%s\n' "$t"
        echo "error: the patches' tests did not all run ($n passed)" >&2
        exit 1
    fi
    [ -z "$not" ] || echo "warning: tests of the patches were NOT RUN here (a file system without user attributes?): $not" >&2
    echo ">> the patches' tests: $n passed"
fi
# … and this one: gocryptfs stays non-dumpable when it takes on a caller's
# ids. It needs root and a second uid — the image's build has both; a host
# gets them from a user namespace with a uid range, where it can.
patch_test() {
    GOFLAGS=-mod=mod GOWORK=off CGO_ENABLED=0 "$@" go test -count=1 -tags without_openssl \
        -run '^TestAsUserKeepsUndumpable$' -v ./internal/syscallcompat/ 2>&1
}
case "${PATCH_TEST:-run}" in
    skip) echo ">> the patch's test: skipped (GOCRYPTFS_PATCH_TEST=skip)" ;;
    *)
        if [ "$(id -u)" = 0 ]; then
            t=$(patch_test) || { printf '%s\n' "$t"; echo "error: the patch's test failed" >&2; exit 1; }
        elif unshare -U --map-root-user --map-auto true 2>/dev/null; then
            t=$(patch_test unshare -U --map-root-user --map-auto) || { printf '%s\n' "$t"; echo "error: the patch's test failed" >&2; exit 1; }
        else
            t="--- NOT RUN: no root and no user namespace with a uid range here"
        fi
        if printf '%s\n' "$t" | grep -q '^--- PASS: TestAsUserKeepsUndumpable'; then
            echo ">> the patch's test: TestAsUserKeepsUndumpable passed"
        elif [ "${PATCH_TEST:-run}" = require ]; then
            printf '%s\n' "$t"
            echo "error: the patch's test (TestAsUserKeepsUndumpable) did not RUN and pass — required for this build" >&2
            exit 1
        else
            echo "warning: the patch's test (TestAsUserKeepsUndumpable) was NOT RUN here: $(printf '%s\n' "$t" | grep -m1 -E 'SKIP|NOT RUN' || echo 'see above')" >&2
        fi ;;
esac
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
        APPLYPATCH="$ctx/applypatch.go" PATCH_TEST="$PATCH_TEST" \
        VERSION="$VERSION" GOFUSE_VERSION="$GOFUSE_VERSION" \
        GOCRYPTFS_PINS="$GOCRYPTFS_PINS" GOFUSE_PINS="$GOFUSE_PINS" \
        sh "$ctx/build-inner.sh"
    chmod +x "$DEST/gocryptfs"
    check_built
    exit 0
fi

# The image: named by digest, and — for anything published — the one this
# script pins, by an explicit version. An empty or missing pin FAILS there;
# a build of your own with another image (GOCRYPTFS_BUILDER) only warns.
case "$BUILDER_IMAGE" in
    *:alpine|*:latest|*:alpine@*|*:latest@*)
        echo "error: BUILDER_IMAGE ($BUILDER_IMAGE) names no version — an explicit go and alpine version, never alpine or latest" >&2
        exit 1 ;;
esac
pinned=1
case "$BUILDER" in
    *@sha256:????????????????????????????????????????????????????????????????) ;;
    *) pinned="" ;;
esac
if [ -n "${GOCRYPTFS_REQUIRE_PINNED:-}" ]; then
    if [ -z "$pinned" ] || [ -z "$BUILDER_DIGEST" ] || [ "$BUILDER" != "$BUILDER_IMAGE@$BUILDER_DIGEST" ]; then
        echo "error: the builder image ($BUILDER) is not the one this script pins by digest ($BUILDER_IMAGE@${BUILDER_DIGEST:-<no digest>}) — a published gocryptfs is built in that image and no other" >&2
        exit 1
    fi
    if [ -z "$GOCRYPTFS_PINS" ] || [ -z "$GOFUSE_PINS" ]; then
        echo "error: gocryptfs $VERSION / go-fuse $GOFUSE_VERSION are not the pinned versions — a published gocryptfs is built from pinned sources" >&2
        exit 1
    fi
elif [ -z "$pinned" ]; then
    echo "warning: the builder image ($BUILDER) is not pinned by digest — fine for a build of your own, never for a published one" >&2
fi

cat > "$ctx/Dockerfile" <<EOF
FROM ${BUILDER} AS build
COPY patches/ /patches/
COPY gofuse-patches/ /gofuse-patches/
COPY applypatch.go /applypatch.go
COPY build-inner.sh /build-inner.sh
RUN mkdir /work && WORK=/work OUT=/gocryptfs PATCHES=/patches GOFUSE_PATCHES=/gofuse-patches \\
    APPLYPATCH=/applypatch.go PATCH_TEST="${PATCH_TEST}" \\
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
# The engine goes by the digest and not by the name beside it: one that was
# left as it was, or looked up for another image, brings that image's Go.
want=${BUILDER_IMAGE##*:}
want=go${want%%-*}
if [ "$BUILDER" = "$BUILDER_IMAGE@$BUILDER_DIGEST" ] && ! "$DEST/gocryptfs" --version | grep -q " $want "; then
    echo "error: this was not compiled by $want: BUILDER_DIGEST is another image's than BUILDER_IMAGE (change both from one lookup)" >&2
    exit 1
fi
