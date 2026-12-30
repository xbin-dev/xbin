# xbin developer entry points (plans/dev-flow.md).

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: guards sealed dev dev-noauth dev-plaintext rootfs fuse-overlayfs gocryptfs homes-check gocryptfs-patch-test torn vm-assets helpers helpers-build helpers-publish integration-deps large-files build test integration vet fmt-check fmt vendor dev-reset website website-guard website-check agent-ui-check website-og website-chart website-images check prepush js-check native-check swift-test swift-stubcheck app-check theme-check tile-check shellcheck actionlint pins pins-offline hooks release vulncheck sidecar-check xbin-iroh icon-wasm icon-check

# Dev runs ISOLATED (per-component namespaces + overlay rootfs + egress relay):
# the sandbox network/fs model is different enough from unsandboxed that dev must
# match it. Rootless — no root needed — but requires unprivileged user
# namespaces, and a base rootfs (built once from an OCI image via `make rootfs`).
# Override the rootfs with `ROOTFS=/path make dev`.
ROOTFS ?= $(CURDIR)/.rootfs
FUSE_OVERLAYFS ?= $(CURDIR)/bin/fuse-overlayfs
GOCRYPTFS ?= $(CURDIR)/bin/gocryptfs
FIRECRACKER ?= $(CURDIR)/bin/firecracker
VMKERNEL ?= $(CURDIR)/bin/vmlinux
MKFS_EROFS ?= $(CURDIR)/bin/mkfs.erofs
QEMU ?= $(CURDIR)/bin/qemu-system-x86_64
VHOST_VSOCK ?= $(CURDIR)/bin/vhost-device-vsock
XBIN_IROH ?= $(CURDIR)/bin/xbin-iroh

# This machine's test environment, written by hack/dev-setup.sh (gitignored):
# the helpers, the rootfs, the previous release's xbind, Playwright, CI's
# gofmt and toolchains it installed, so the checks use them without exports
# by hand. CI has none and sets its own.
-include $(CURDIR)/.dev.mk
GOFMT ?= gofmt

# DELEGATE: the go test -exec the delegated integration suites run under
# (hack/integration.jsonc): each test binary alone in a Delegate=yes scope of
# the user's systemd manager — what the cgroup tests (internal/cgroup's
# leaves, the tile sandboxes' leaves and memory.max kills) need to make
# their own leaves; empty where no user manager can make one (a sandboxed
# shell), and those tests skip there.
DELEGATE = $(shell systemd-run --user --scope -p Delegate=yes --quiet -- true >/dev/null 2>&1 && echo "systemd-run --user --scope -p Delegate=yes --quiet --")

# SHARD: one shard of `make test` (i/N: its packages) or of `make
# integration` (i/N: its tests; or a job's name, e.g. vm), as a CI job runs
# it (.github/workflows/ci.yml, hack/testshard). Unset: everything.
SHARD ?=

# Build the dev/base rootfs (docker → unpacked dir). Rebuilds when the
# Dockerfile or build script change; otherwise cached.
$(ROOTFS)/etc/os-release: docker/rootfs.Dockerfile hack/build-rootfs.sh
	@echo ">> building base rootfs into $(ROOTFS) (needs docker; cached after)"
	@# the image's Go module cache is read-only (Go makes it so): writable first, or rm stops half-way
	@if [ -d $(ROOTFS) ]; then chmod -R u+w $(ROOTFS); fi
	rm -rf $(ROOTFS)
	./hack/build-rootfs.sh $(ROOTFS)
	@# the image's own mtime is older than the Dockerfile: mark the build's time, or every make rebuilds
	touch $@
rootfs: $(ROOTFS)/etc/os-release

# Our own static fuse-overlayfs (built from source, cached). xbind mounts each
# sandbox root with it so unprivileged directory renames work — i.e. `apt
# install` succeeds in a terminal. Without it xbind falls back to kernel
# overlayfs. It sits in bin/ next to xbind, which finds it automatically.
$(FUSE_OVERLAYFS): hack/build-fuse-overlayfs.sh
	./hack/build-fuse-overlayfs.sh $(CURDIR)/bin
fuse-overlayfs: $(FUSE_OVERLAYFS)

# Our own static gocryptfs (built from source + hack/gocryptfs-patches,
# cached). xbind mounts each *encrypted* file-backed resource with it, keyed
# by the vault barrier, so a stolen disk/backup yields only ciphertext
# (plans/vault-data.md); the patchset adds the single-tenant mode container
# stores need (docs/resources.md). Sits in bin/ next to xbind, which finds it
# automatically.
$(GOCRYPTFS): hack/build-gocryptfs.sh hack/applypatch/main.go $(wildcard hack/gocryptfs-patches/*.patch) $(wildcard hack/gofuse-patches/*.patch)
	./hack/build-gocryptfs.sh $(CURDIR)/bin
gocryptfs: $(GOCRYPTFS)

# The app tunnel's iroh sidecar (D204, sidecar/xbin-iroh): a static, stripped
# musl binary built by cargo-zigbuild in a digest-pinned image (docker), for
# PLATFORM's arch (cross-compiled natively) or the host's. `make build`
# embeds it in xbind; `make dev*` hands it over as XBIN_IROH when it's here.
# Its inputs are every file of the crate but cargo's target/ — the iroh
# helper group's key (hack/helpers-lib.sh) hashes the same.
IROH_INPUTS := hack/build-xbin-iroh.sh $(shell find sidecar/xbin-iroh -path sidecar/xbin-iroh/target -prune -o -type f -print 2>/dev/null)
$(XBIN_IROH): $(IROH_INPUTS)
	./hack/build-xbin-iroh.sh $(CURDIR)/bin
xbin-iroh: $(XBIN_IROH)
# where `make build` puts the gzip xbind embeds (gitignored): GOARCH's, so a
# cross build (deploy/publish-release.sh) embeds the matching binary
IROH_EMBED = internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$(shell go env GOARCH).gz
# XBIN_IROH=… for the dev targets when there is a sidecar to run (they `go
# run` xbind without the embed)
DEV_IROH = $(if $(wildcard $(XBIN_IROH)),XBIN_IROH=$(XBIN_IROH))

# The sidecar's own checks: cargo fmt --check, clippy -D warnings and cargo
# test (the wire vectors Go writes, control parsing, the fd pass, the hook,
# a loopback round trip), in the same pinned image; XBIN_IROH_LOCAL=1 uses
# this machine's cargo instead. Not in `check` (docker, a couple of minutes
# cold); CI runs it as a job of its own.
sidecar-check:
	@./hack/build-xbin-iroh.sh --test

# The tile icon renderer (D368, sidecar/xbin-icon): resvg compiled to
# WebAssembly, which xbind runs under wazero. Its module is committed
# (internal/tileicon/xbin-icon.wasm.gz), so nothing else here needs docker
# or Rust. icon-wasm rebuilds it after a change to the crate (commit both
# files it writes); icon-check runs the crate's fmt, clippy and tests and
# then rebuilds it, failing unless the build is the committed module byte
# for byte. Not in `check` (docker); CI runs icon-check as a job, `make
# release` the rebuild and cargo deny.
icon-wasm:
	@./hack/build-xbin-icon.sh
icon-check:
	@./hack/build-xbin-icon.sh --test
	@./hack/build-xbin-icon.sh --verify

# VM sandboxes (plans/vm-sandbox.md, D89): the pinned Firecracker release, the
# guest kernel (6.18 LTS on Firecracker's CI config + hack/vmkernel/xbin.config)
# and a static mkfs.erofs (the guest's rootfs image); for hosts without KVM, a
# static QEMU (software emulation, microvm only, + its two boot blobs) and
# vhost-device-vsock. Optional — without them VM sandboxes report
# "unavailable" and nothing else changes. xbin-vmagent (the guest's init) is
# built by `make build`. NATIVE=1 builds the kernel/mkfs on the host instead
# of in docker.
$(FIRECRACKER): hack/fetch-firecracker.sh
	./hack/fetch-firecracker.sh $(CURDIR)/bin
$(VMKERNEL): hack/build-vmkernel.sh hack/vmkernel/xbin.config
	./hack/build-vmkernel.sh $(CURDIR)/bin
$(MKFS_EROFS): hack/build-mkfs-erofs.sh
	./hack/build-mkfs-erofs.sh $(CURDIR)/bin
$(QEMU): hack/build-qemu.sh
	./hack/build-qemu.sh $(CURDIR)/bin
$(VHOST_VSOCK): hack/build-vhost-vsock.sh
	./hack/build-vhost-vsock.sh $(CURDIR)/bin
vm-assets: $(FIRECRACKER) $(VMKERNEL) $(MKFS_EROFS) $(QEMU) $(VHOST_VSOCK)
	CGO_ENABLED=0 go build -o bin/xbin-vmagent ./cmd/xbin-vmagent

# Prebuilt helpers (docs/maintenance.md → "Prebuilt helpers"): the three
# groups above — containerfs (gocryptfs, fuse-overlayfs), vm (vmlinux,
# mkfs.erofs, QEMU + its blobs, vhost-device-vsock) and iroh (xbin-iroh) —
# keyed by a hash of
# their build inputs. `make helpers` downloads the set hack/helpers.sha256
# pins for the current key and verifies every file (a mismatch is fatal),
# or builds from source with the same scripts when the key isn't published
# (a PR that changed the inputs). `helpers-build` always builds from
# source; `helpers-publish` (maintainers, never CI) builds, uploads to the
# helpers bucket and rewrites the manifest. HELPERS=<group…> narrows them.
HELPERS ?=
helpers:
	@./hack/fetch-helpers.sh --dest $(CURDIR)/bin $(HELPERS)
helpers-build:
	@./hack/fetch-helpers.sh --build --dest $(CURDIR)/bin $(HELPERS)
helpers-publish:
	@./hack/publish-helpers.sh $(HELPERS)

# Everything `make integration` uses, ready: the helpers (xbin-iroh among
# them), the pinned Firecracker, xbind/bx/xbin-vmagent and the fake iroh
# sidecar (hack/fakeiroh) from this tree, and .rootfs when it is missing
# (never rebuilt here when present: `make rootfs` does that).
integration-deps: helpers $(FIRECRACKER)
	CGO_ENABLED=0 go build -ldflags "-X main.version=$(VERSION)" -o bin/xbind ./cmd/xbind
	CGO_ENABLED=0 go build -o bin/bx ./cmd/bx
	CGO_ENABLED=0 go build -o bin/xbin-vmagent ./cmd/xbin-vmagent
	CGO_ENABLED=0 go build -o bin/fakeiroh ./hack/fakeiroh
	@if [ ! -e "$(ROOTFS)/etc/os-release" ]; then \
	  echo ">> $(ROOTFS) missing — building the base rootfs (docker; several GB and a while, once)"; \
	  $(MAKE) rootfs; \
	fi

# The core loop: xbind from source against ./devws, isolated.
# Live-editable core assets + debug logs, with auth ON (multi-user works).
# --dev-overlay serves the scaffold (shell, admin tile, organisations, …)
# straight from workspace-template/ over devws's copies — edit the source,
# reload the page; nothing to copy or commit inside devws.
# First run seeds a dev admin: login 'admin' / 'admin'. The token URL is also
# printed for the root admin. Use `make dev-noauth` for admin-everything.
dev: rootfs $(FUSE_OVERLAYFS) $(GOCRYPTFS)
	@mkdir -p devws
	CGO_ENABLED=0 go build -o bin/bx ./cmd/bx   # so terminals have bx on PATH in dev; static: it is also the agent host bound into sandboxes (D74)
	XBIN_FUSE_OVERLAYFS=$(FUSE_OVERLAYFS) XBIN_GOCRYPTFS=$(GOCRYPTFS) $(DEV_IROH) XBIN_SDK_PATH=$(CURDIR)/sdk go run ./cmd/xbind --dev --dev-overlay $(CURDIR)/workspace-template --isolate --rootfs $(ROOTFS) --workspace ./devws --listen 127.0.0.1:8642

# Frictionless mode: no auth, every request is admin (still isolated).
dev-noauth: rootfs $(FUSE_OVERLAYFS) $(GOCRYPTFS)
	@mkdir -p devws
	CGO_ENABLED=0 go build -o bin/bx ./cmd/bx
	XBIN_FUSE_OVERLAYFS=$(FUSE_OVERLAYFS) XBIN_GOCRYPTFS=$(GOCRYPTFS) $(DEV_IROH) XBIN_SDK_PATH=$(CURDIR)/sdk go run ./cmd/xbind --dev --dev-overlay $(CURDIR)/workspace-template --no-auth --isolate --rootfs $(ROOTFS) --workspace ./devws --listen 127.0.0.1:8642

# A bare `make dev` encrypts tile data at rest by default (a built-in dev key;
# plans/vault-data.md) — filesystem/sqlite/blob become gocryptfs mounts and kv
# values are encrypted. `dev-noauth` and `dev-plaintext` stay plaintext (they set
# --no-auth / --insecure-vault) for frictionless work or inspecting on-disk data.
# Start from a fresh ./devws (make dev-reset) when switching modes — plaintext
# sqlite isn't auto-migrated.
dev-plaintext: rootfs $(FUSE_OVERLAYFS) $(GOCRYPTFS)
	@mkdir -p devws
	CGO_ENABLED=0 go build -o bin/bx ./cmd/bx
	XBIN_FUSE_OVERLAYFS=$(FUSE_OVERLAYFS) XBIN_GOCRYPTFS=$(GOCRYPTFS) $(DEV_IROH) XBIN_SDK_PATH=$(CURDIR)/sdk go run ./cmd/xbind --dev --dev-overlay $(CURDIR)/workspace-template --insecure-vault --isolate --rootfs $(ROOTFS) --workspace ./devws --listen 127.0.0.1:8642

dev-reset:
	rm -rf devws

build: $(FUSE_OVERLAYFS) $(GOCRYPTFS) $(XBIN_IROH)
	@mkdir -p $(dir $(IROH_EMBED))
	gzip -9 -n -c $(XBIN_IROH) > $(IROH_EMBED)
	CGO_ENABLED=0 go build -tags xbin_iroh -ldflags "-X main.version=$(VERSION)" -o bin/xbind ./cmd/xbind
	CGO_ENABLED=0 go build -o bin/bx ./cmd/bx
	CGO_ENABLED=0 go build -o bin/xbin-vmagent ./cmd/xbin-vmagent
	$(MAKE) sealed

# The release's builds of its sealed components' backends, bin/sealed/
# <name>-<digest> (D227, docs/maintenance.md → Sealed components): a
# production xbind runs these and never compiles one. And of its builtin
# tiles' and templates' (bin/sealed/tile-<name>-<digest>, D415), which an
# unchanged copy of one in a workspace runs in place of a compile. The tool runs on this
# host (GOOS and GOARCH unset for it) and builds for the target they name.
sealed:
	env -u GOOS -u GOARCH CGO_ENABLED=0 go run ./cmd/xbind sealed-build --tiles --out bin/sealed --sdk sdk --os "$(GOOS)" --arch "$(GOARCH)"

# test: go test ./... and the sdk, the push relay and the MCP example (their
# own modules, go.work), as hack/check runs them: several processes at once,
# a long package's tests split into parts, built with -tags xbin_cheapkdf
# (the unit tests' cheap password hashing). CI's shards (SHARD=i/N) run
# plain go test over hack/testshard's split. The short loop narrows it, run
# the same way: PKGS='./internal/broker/ …' (package patterns; one that
# names nothing fails), RUN=<go test -run regexp>, TESTFLAGS='-count=20
# -race' (-count -race -cpu -timeout -short -failfast -shuffle -parallel).
test:
ifeq ($(SHARD),)
	@go run ./hack/check -name test $(if $(PKGS),-pkgs '$(PKGS)') $(if $(RUN),-run '$(RUN)') $(if $(TESTFLAGS),-testflags '$(TESTFLAGS)') test
else
	@$(if $(PKGS)$(RUN)$(TESTFLAGS),echo 'SHARD runs a CI shard whole: PKGS/RUN/TESTFLAGS narrow make test without it' >&2; exit 2;)
	@go run ./hack/testshard unit -shard $(SHARD)
endif

# The integration suites (hack/integration.jsonc says what each covers and
# what it skips without): the end-to-end suite over a real xbind, the
# confined tool runs and sandboxes, the cgroup leaves (under $(DELEGATE)),
# tile sandboxes over each lower and in VM mode, a live terminal's layer, VM
# sandboxes, and tile sandboxes end to end over an isolated xbind — split
# into shards by test (hack/testshard; every test runs exactly once across
# them). Without SHARD every shard and job runs at once, each into a log of
# its own under $TMPDIR, and the failures are summarised at the end; SHARD
# runs one in the foreground (CI's jobs: SHARD=i/N, SHARD=vm). Integration
# needs a lot of $TMPDIR inodes at once: TMPDIR=… where /tmp is a small
# tmpfs. LOGS=dir keeps the logs there, green or not (testshard timings
# reads them). `go run ./hack/testshard list [-shard …]` prints the go test
# commands without running them.
integration:
	@go run ./hack/testshard run $(if $(SHARD),-shard $(SHARD)) $(if $(LOGS),-logs $(LOGS)) $(if $(JOBS),-jobs $(JOBS)) $(if $(CHANGED),-changed $(CHANGED)) $(if $(ONLY),-only '$(ONLY)') $(if $(SCRATCH),-scratch $(SCRATCH)) -exec "$(DELEGATE)"

# Encrypted homes (D254) with every prerequisite REQUIRED: the hold's stack
# (a gocryptfs volume in a hold and the overlays over it), internal/homestore
# over real holds and a real vault, and a confined run with the volume
# attached. These tests are in `make integration` too, where — like every
# test there — they SKIP on a machine that lacks user namespaces, FUSE, a
# rootfs or xbin's gocryptfs with -xbin-fuse-fd; here a skip is a FAILURE
# (XBIN_E2E_REQUIRE), so a prerequisite that goes missing — a gocryptfs
# built without the patch, a runner image without FUSE — is seen. CI runs
# it as the job `homes`, after building the patched gocryptfs (make helpers
# HELPERS=containerfs). The sandboxes run on XBIN_TEST_ROOTFS, the repo's
# .rootfs, or — neither there, as on a CI runner — this machine's own root
# (its sh, python3 and setpriv, under fuse-overlayfs). The hold's cgroup
# leaf alone stays optional: it is checked where the user's systemd manager
# delegates one.
HOMES_ROOTFS = $(or $(XBIN_TEST_ROOTFS),$(if $(wildcard $(ROOTFS)/bin/sh),$(ROOTFS),/))
# A gocryptfs WITHOUT xbin's mode (any distribution's): the "a stock binary
# is refused" cases need one, and under XBIN_E2E_REQUIRE they fail without.
HOMES_STOCK = $(or $(XBIN_GOCRYPTFS_STOCK),$(shell command -v gocryptfs 2>/dev/null))
# The hold's cgroup leaf — the one place a home's key is kept out of swap —
# is tested where xbind can be given a delegated cgroup ($(DELEGATE)). Where
# it cannot, the leaf's test is NOT run and the target says so, loudly and
# into the job's summary: never a silent pass.
homes-check:
	@stock='$(HOMES_STOCK)'; patched='$(or $(XBIN_GOCRYPTFS),$(GOCRYPTFS))'; \
	if [ ! -x "$$patched" ] || ! "$$patched" -hh 2>&1 | grep -q xbin-fuse-fd; then \
		echo "homes-check: no gocryptfs with xbin's -xbin-fuse-fd at '$$patched': build it (make helpers HELPERS=containerfs, or GOCRYPTFS_LOCAL=1 make gocryptfs) or set XBIN_GOCRYPTFS=<path>" >&2; exit 1; \
	fi; \
	if [ -z "$$stock" ]; then \
		echo "homes-check: no STOCK gocryptfs (one WITHOUT -xbin-fuse-fd) for the \"a stock binary is refused\" cases: none on PATH and XBIN_GOCRYPTFS_STOCK is not set — install the distribution's (apt-get install gocryptfs; pacman -S gocryptfs) or set XBIN_GOCRYPTFS_STOCK=<path>" >&2; exit 1; \
	elif [ ! -x "$$stock" ] || "$$stock" -hh 2>&1 | grep -q xbin-fuse-fd; then \
		echo "homes-check: XBIN_GOCRYPTFS_STOCK='$$stock' is not a stock gocryptfs (missing, or it has xbin's -xbin-fuse-fd): point it at a distribution's build" >&2; exit 1; \
	fi
	@if [ -z "$(DELEGATE)" ]; then \
		msg="homes-check: NO delegated cgroup here (systemd-run --user --scope -p Delegate=yes does not work): the no-swap rule of a home's key — memory.swap.max=0 in the hold's leaf, TestHomeKeyHolders — was NOT TESTED in this run."; \
		echo "::warning::$$msg"; echo "$$msg" >&2; \
		[ -z "$$GITHUB_STEP_SUMMARY" ] || printf '### %s\n' "$$msg" >> "$$GITHUB_STEP_SUMMARY"; \
	fi
	XBIN_E2E_REQUIRE=1 XBIN_TEST_ROOTFS=$(HOMES_ROOTFS) XBIN_GOCRYPTFS=$(or $(XBIN_GOCRYPTFS),$(GOCRYPTFS)) \
		XBIN_GOCRYPTFS_STOCK=$(HOMES_STOCK) $(if $(DELEGATE),,XBIN_E2E_NO_CGROUP=1) \
		$(if $(or $(XBIN_FUSE_OVERLAYFS),$(wildcard $(FUSE_OVERLAYFS))),XBIN_FUSE_OVERLAYFS=$(or $(XBIN_FUSE_OVERLAYFS),$(FUSE_OVERLAYFS))) \
		go test -tags=integration -count=1 $(if $(DELEGATE),-exec "$(DELEGATE)") \
		-run '^(TestHoldStack|TestHoldEnd|TestHoldRequestThatFailsEndsTheHold|TestHoldServerThatHasStopped|TestHoldStartSaysWhereItStopped|TestHome[A-Z]|TestPolicy|TestKeptHomes|TestSandboxesCannotReachAHold|TestMountedVolume|TestCheckGocryptfsRealBinary)' \
		./internal/sandbox/ ./internal/homestore/ ./internal/confine/
	# the terminals on encrypted homes (D254 WP3): real sessions, the real store
	XBIN_E2E_REQUIRE=1 XBIN_TEST_ROOTFS=$(HOMES_ROOTFS) XBIN_GOCRYPTFS=$(or $(XBIN_GOCRYPTFS),$(GOCRYPTFS)) \
		$(if $(or $(XBIN_FUSE_OVERLAYFS),$(wildcard $(FUSE_OVERLAYFS))),XBIN_FUSE_OVERLAYFS=$(or $(XBIN_FUSE_OVERLAYFS),$(FUSE_OVERLAYFS))) \
		go test -tags=integration -count=1 -run '^(TestEncHomeLive|TestEncHomeSwitchLive)' ./internal/term/

# The gocryptfs patches' own tests (TestXbin…, which every build of it runs,
# and TestAsUserKeepsUndumpable: gocryptfs stays non-dumpable across its
# changes of ids), REQUIRED to run and pass: the patched tree is built from
# the pinned sources with this machine's go and the build fails if a test
# fails or cannot run (hack/build-gocryptfs.sh). The binary lands in bin/gocryptfs-patch-test/
# (bin/ is ignored) and is nobody's to use. Needs a user namespace with a
# uid range, and the module proxy.
gocryptfs-patch-test:
	GOCRYPTFS_LOCAL=1 GOCRYPTFS_PATCH_TEST=require ./hack/build-gocryptfs.sh $(CURDIR)/bin/gocryptfs-patch-test

# What a power cut leaves of encrypted SQLite databases, judged with this
# machine's gocryptfs (test/torn/README.md; a module of its own). A short run,
# the one `make integration` has as its suite "torn"; TORN='-full' is all of
# it, for before a change to gocryptfs or to how volumes are mounted ships.
TORN ?=
torn:
	cd test/torn && XBIN_GOCRYPTFS=$(or $(XBIN_GOCRYPTFS),$(GOCRYPTFS)) CGO_ENABLED=0 GOWORK=off go run . $(TORN)

# VET_PKGS: only these packages (make check CHANGED=… passes the changed
# ones and their importers).
vet:
ifeq ($(VET_PKGS),)
	go vet ./...
	go vet ./sdk/... ./relay/... ./examples/mcp-server/...
else
	go vet $(VET_PKGS)
endif

# Every tree that holds Go sources — listed explicitly so gofmt never walks
# devws*/ or .rootfs/ (a whole distro of files; the old `gofmt -l .` spent
# seconds filtering them out and silently depended on the grep).
GOFMT_DIRS := $(wildcard *.go) ./cmd ./internal ./sdk ./relay ./test ./builtin-tiles ./builtin-templates ./examples

fmt-check:
	@out="$$($(GOFMT) -l $(GOFMT_DIRS))"; test -z "$$out" || (echo "$$out"; echo 'gofmt needed (make fmt)'; exit 1)

fmt:
	gofmt -w $(GOFMT_DIRS)

# The definition of done (docs/maintenance.md): the guards and the unit
# tests, all at once (hack/check: each guard is `make <guard>`, its output
# one block under its name; the unit tests as `make test` runs them). CI
# runs the same split over parallel jobs (`make guards`, `make test
# SHARD=i/N`), and `make integration`'s shards. Each guard is its own target
# so a failure names itself. CHANGED=<rev>: gofmt, vet and shellcheck over
# what changed since rev (and untracked files), the rest whole; the unit
# tests through Go's test cache either way. XBIN_SCRATCH=dir: the scratch
# directory (TMPDIR, GOTMPDIR) instead of the roomiest RAM filesystem.
GUARDS := fmt-check vet js-check js-test native-check theme-check shellcheck actionlint pins-offline large-files website-guard
guards: $(GUARDS)
check:
	@$(if $(PKGS)$(RUN)$(TESTFLAGS),echo 'make check runs everything (the definition of done): PKGS/RUN/TESTFLAGS narrow make test' >&2; exit 2;)
	@go run ./hack/check $(if $(CHANGED),-changed $(CHANGED)) $(GUARDS) test

# Everything a push needs (hack/prepush.sh; docs/maintenance.md → "Before a
# push"): make check, tile-check and the unit tests on the oldest Go too,
# integration, the UI harness, the two-core pass on pinned CPU pairs, the
# native client's Linux checks, the agent template's page, the icon module
# and the release's vulnerability and licence gates — as a graph, every
# step whose needs are free at once, a log each, a table at the end
# (13–15 minutes on a 192-thread machine; ~56 one after another).
# PREPUSH_FLAGS: --list, --only a,b, --serial, --failed <results.txt> (after
# a fix, never as a retry), --dirty. The machine's facts (rootfs, harness
# ports and root, DOCKER, the Go versions) from the environment, else
# .dev.mk: the script's header lists them.
prepush:
	@./hack/prepush.sh $(PREPUSH_FLAGS)

# Unit tests for pure frontend modules (node's built-in runner, no deps):
# hack/*.test.mjs — the shell's menu builders today.
js-test:
	@node --test hack/*.test.mjs

# The native client's contract (native/): the xb-native runtime's tests, then
# every native/fixtures/<name> rendered in node and compared with its
# expected.json, plus the vocabulary coverage (native/fixtures/README.md).
native-check:
	@node --test hack/xb-native*.test.mjs hack/xbn-runner.test.mjs native/tools/*.test.mjs
	@node native/tools/fixture.mjs --check

# The native client's Swift packages (native/ios/Packages, Foundation only)
# on this machine — Linux included (native/AGENTS.md §3). Skipped when no
# swift toolchain is on PATH; not in `check` (ci.yml's native job installs
# one and runs this; the Apple CI runs them on macOS). Every package runs;
# any failure fails. The tests run with 512 KiB stacks, what Swift
# Testing's threads get on Apple platforms (Linux: 8 MiB; glibc sizes
# threads by `ulimit -s`), so deep recursion fails here rather than as a
# SIGBUS on CI; the build doesn't.
SWIFT_PACKAGES := XbinCore XbinTerm XbinAgent XbinRenderer
swift-test:
	@command -v swift >/dev/null || { echo 'swift-test: no swift on PATH (native/AGENTS.md §3) — skipped'; exit 0; }; \
	rc=0; for p in $(SWIFT_PACKAGES); do echo ">> swift test: $$p"; \
	  (cd native/ios/Packages/$$p && swift build --build-tests && ulimit -s 512 && swift test --skip-build) || rc=1; done; exit $$rc

# The app's UIKit-free sources on Linux (native/tools/app-check, the files
# symlinked from native/ios): push crypto against native/spec/push-vectors
# .json, the app tunnel's Noise layer against the published Noise vectors
# and native/spec/tunnel-vectors.json, the terminal's SwiftTerm glue, the
# events socket, navigation. Needs network for swift-crypto and SwiftTerm on
# its first run. Same 512 KiB stacks as swift-test; ci.yml's native job.
app-check:
	@command -v swift >/dev/null || { echo 'app-check: no swift on PATH (native/AGENTS.md §3b) — skipped'; exit 0; }; \
	cd native/tools/app-check && swift build --build-tests && ulimit -s 512 && swift test --skip-build

# The app's SwiftUI/UIKit code type-checked on Linux against SDK stubs
# (native/tools/*-stubcheck, a README in each): the renderer, the terminal
# (and its iOS 27.1 code), the app's Model/Shell/hatches/Agent tab, the
# widget extension. A pass means "consistent with the stubs", not "compiles
# for iOS" — only the Apple CI says that. ci.yml's native job runs it.
swift-stubcheck:
	@command -v swift >/dev/null || { echo 'swift-stubcheck: no swift on PATH (native/AGENTS.md §3) — skipped'; exit 0; }; \
	rc=0; for c in swiftui-stubcheck term-stubcheck term-stubcheck:--sdk-27-1 app-stubcheck widget-stubcheck; do \
	  t=$${c%%:*}; a=; case $$c in *:*) a=$${c#*:};; esac; log="$${TMPDIR:-/tmp}/xbin-$$t$$a.log"; echo ">> $$t $$a"; \
	  native/tools/$$t/run.sh $$a >"$$log" 2>&1 || { tail -40 "$$log"; echo "$$t $$a: FAILED (full log: $$log)"; rc=1; }; done; exit $$rc

# The xbin.dev site's guard (website/README.md → "Checks"), in make guards: the
# preserved files, no third-party loads, nothing stored, the per-page budgets,
# one header and footer, every image's alt and size, the media lock.
website-guard:
	@./hack/check-website.sh

# The guard, then every page in Chromium (hack/website-check.mjs, Playwright from
# PLAYWRIGHT_DIR; website/README.md → "Checks"): six widths in light, dark and
# reduced motion (and 320 px for overflow), served by python3 -m http.server on
# 127.0.0.1:9424, failing on
# console errors, requests that leave it, horizontal overflow, layout shift,
# focus rings that do not show, missing images. Not in make guards (it needs a
# browser). WEBSITE_CHECK_FLAGS passes --dist, --page NAME or --shots DIR.
website-check: website-guard
	@PLAYWRIGHT_DIR="$(PLAYWRIGHT_DIR)" node hack/website-check.mjs $(WEBSITE_CHECK_FLAGS)

# The builtin templates' browser scripts (builtin-templates/agent/test/*.mjs,
# and every other template's test/ as <template>/<script>, coding-sandbox's
# web.mjs: the real page in Chromium against a stubbed backend), every one, 8 at a
# time (hack/agent-ui-check.mjs; Playwright from PLAYWRIGHT_DIR): a script
# that fails, skips, ends without its verdict or runs past the timeout fails
# the target. Not in make guards (it needs a browser); CI runs it as a job.
# AGENT_UI="attach ci" runs those; AGENT_UI_JOBS, AGENT_UI_TIMEOUT (seconds).
agent-ui-check:
	@PLAYWRIGHT_DIR="$(PLAYWRIGHT_DIR)" node hack/agent-ui-check.mjs $(AGENT_UI)

# Re-render the share card, website/og.png, from website/og.html (Playwright from
# PLAYWRIGHT_DIR, over file://; website/README.md → "og.png").
website-og:
	@PLAYWRIGHT_DIR="$(PLAYWRIGHT_DIR)" node hack/website-og.mjs

# Re-draw the home page's curve (visual D-1) into website/index.html from
# website/data/github-pushes.json (hack/website-chart.mjs): edit the data,
# never the drawn block.
website-chart:
	@node hack/website-chart.mjs

# Re-export the site's photographs at web sizes (website/img/: AVIF and JPEG, 1×
# and 2×) and the film's poster placeholders from the masters in website/art/
# (hack/website-images.py, Pillow with AVIF; website/README.md → "Assets").
website-images:
	@python3 hack/website-images.py

# The theme guard (D184, docs/maintenance.md): every var(--bx-*, <literal>)
# fallback in shipped frontends equals web/theme.css's Night and its two Day
# blocks agree; no colour, radius, font stack, small type or emoji outside
# the tokens (hack/theme-allow.txt and `theme-ok:` name the exceptions); the
# tokens' contrast pairs hold. Both run, so one failure doesn't hide the other.
theme-check:
	@rc=0; node hack/theme-fallbacks.mjs || rc=1; node hack/theme-lint.mjs || rc=1; exit $$rc

# Builtin tile backends + the agent template's, vetted and tested against
# their own go.mod.tile with the sdk replaced by this checkout — what a
# workspace actually builds (make vet compiles them against the root go.mod).
# Not in `check`: needs network for each tile's deps on first run; CI runs it.
tile-check:
	@./hack/tile-check.sh

# Parse every shipped .js and every inline <script type="module"> block; and
# the UI harness may only drive the elements' testApi() (never a `_member`
# that a refactor renames).
js-check:
	@node hack/check-js.mjs
	@! grep -nE '\._[a-zA-Z]' hack/ui-harness/*.js hack/ui-harness/passes/*.js || (echo 'js-check: hack/ui-harness drives private members — use testApi() (docs/maintenance.md → "UI harness")'; exit 1)

shellcheck:
	@./hack/check-sh.sh

# The workflows through actionlint (config .github/actionlint.yaml) when it
# is installed — CI's native ci-local-check job always runs it; here a
# missing binary says SKIP rather than passing quietly.
actionlint:
	@if command -v actionlint >/dev/null 2>&1; then \
		actionlint -config-file .github/actionlint.yaml .github/workflows/ci.yml .github/workflows/ios.yml || exit 1; \
		echo "actionlint: ok"; \
		command -v shellcheck >/dev/null 2>&1 || echo "SKIP actionlint's shellcheck of run: scripts: no shellcheck on PATH"; \
	else echo "SKIP actionlint: not installed (CI_LOCAL_FETCH_ACTIONLINT=1 native/ios/scripts/ci-local-check.sh fetches the pinned one)"; fi

# No big or native binaries in git (hack/large-files.allow for the
# exceptions): helpers and bundles live in the bucket and on release tags.
large-files:
	@./hack/check-large-files.sh

# Pinned inputs: vendor checksums, Go versions agreeing across files, alpine
# pins (offline); `make pins` adds EOL + reachability checks (network).
pins-offline:
	@./hack/check-pins.sh --offline
pins:
	@./hack/check-pins.sh

# Install the sub-second pre-commit hook (.githooks/pre-commit).
hooks:
	git config core.hooksPath .githooks
	@echo ">> pre-commit hook active: make fmt-check js-check large-files"

# The release's vulnerability gate (hack/vulncheck): govulncheck over the Go
# a release builds from this checkout — xbind's programs (linux/amd64 and
# arm64), the relay, the sdk, and each builtin tile's and template's backend
# read-only against its own go.mod.tile, as xbind builds it — failing on a
# known vulnerability their code reaches that hack/vulncheck-allow.txt
# doesn't list (with why). Standard-library findings gate xbind's programs
# and the relay, judged on the release of the go running it: run it with
# the go that builds the release. Prebuilt helpers (gocryptfs) and the
# rootfs's tools aren't scanned. `make release` runs it before tagging; not
# in `check`: it needs network (the vulnerability database, each module's
# dependencies). VULNCHECK=<target…> narrows it
# (make vulncheck VULNCHECK=builtin-tiles/sandbox-terminal).
GOVULNCHECK ?= golang.org/x/vuln/cmd/govulncheck@v1.8.0
VULNCHECK ?=
vulncheck:
	@go run ./hack/vulncheck -govulncheck $(GOVULNCHECK) $(VULNCHECK)

# The whole release: make release TAG=vX.Y.Z (hack/release.sh — checks, the
# vulnerability gate, tag, push, build+publish from a detached worktree,
# watch CI, prune dist/).
release:
	@./hack/release.sh $(TAG) $(RELEASE_FLAGS)

vendor:
	./hack/vendor.sh

# Assemble the static xbin.dev site into website/dist (no build step: the
# files as they are, website/README.md): every page, css/, fonts/, img/ (the
# marks, the photographs at web sizes and the product shots), js/, data/,
# app/, install.sh, og.png and the icons, and website/media/ as
# website/media.lock pins it. The photographs' masters in art/ stay out, and so
# do the film's placeholder posters in img/film/ until the lock pins the film.
# The site's guard runs first, with --dist, and refuses a site that is not
# ready to deploy: a {{DATA}} slot or a shot still waiting on a page, a media
# file media.lock pins missing, or a prebuilt helper set missing. The site
# serves every set hack/helpers.sha256 lists at /static/helpers, so each
# <group>/<key>/<arch>.tar.zst must be in website/static-helpers/ with the
# manifest's sha256 (stage it with hack/helpers-static.sh; docs/maintenance.md
# → "Prebuilt helpers").
website:
	@./hack/check-website.sh --dist
	@rm -rf website/dist
	@mkdir -p website/dist
	@cp website/*.html website/install.sh website/og.png website/favicon.svg website/apple-touch-icon.png website/dist/
	@rm website/dist/og.html
	@cp -r website/css website/fonts website/img website/data website/app website/dist/
	@grep -q '^[0-9a-f]\{64\}[[:space:]][[:space:]]*film/' website/media.lock || rm -rf website/dist/img/film
	@if [ -d website/js ]; then cp -r website/js website/dist/; fi
	@grep '^[^#[:space:]]' website/media.lock | awk '{print $$2}' | while read -r f; do \
	  mkdir -p "website/dist/media/$$(dirname "$$f")" && cp "website/media/$$f" "website/dist/media/$$f"; done
	@if [ -d website/static-helpers ]; then mkdir -p website/dist/static/helpers && cp -r website/static-helpers/. website/dist/static/helpers/ && echo ">> website/dist/static/helpers: the prebuilt helpers (hack/helpers-static.sh)"; fi
	@echo ">> website/dist ready: $$(ls website/dist | tr '\n' ' ')"
