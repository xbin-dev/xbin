# The xbin component base rootfs (plans/runtime.md RT-2).
#
# This is NOT a deployment image. xbind overlays it read-only under every
# per-component sandbox and every terminal; a component is layered on top. It
# carries the toolchains + agent CLIs so terminals are a first-class builder
# shell and node/python backends have their runtimes. Go backends are built
# static by xbind, so they need nothing from here.
#
# Build + unpack with hack/build-rootfs.sh (docker build → docker export → dir).
# Customize by FROM-ing this image and adding layers, then point --rootfs at the
# unpacked result — there is no -slim/-fat split to maintain (we only overlay).

# OpenSSH's client tools, newer than Ubuntu's (D296): 10.6 is the first with
# the post-quantum hybrid key type ssh-mldsa44-ed25519 that xbind makes ssh
# keys of, and no Ubuntu series packages it (2026-12-07: 26.04 has 10.2p1 in
# -updates, nothing in -backports; the development series has 10.5p1). Built
# from the release tarball, pinned by the SHA-256 its release notes give
# (https://www.openssh.com/txt/release-<version>, in base64: `base64 -d |
# xxd -p -c 64` makes it the hex below; make pins checks the pin is there),
# in a stage of its own: no compiler or -dev package reaches the image, only
# the programs under /out. Configured as Ubuntu's own client is where a
# client cares — /etc/ssh/ssh_config, GSSAPI (the distro's ssh_config turns
# it on: without it every ssh would warn), libedit for sftp, FIDO security
# keys — so a config that worked keeps working. Not built: sshd (nothing
# here serves ssh) and ssh-keysign (host-based login; setuid). The same base
# as the image's, so the libraries it links are the image's. To bump: both
# ARGs, from the new release's notes (the final stage checks the version).
ARG OPENSSH_VERSION=10.6p2
ARG OPENSSH_SHA256=9ae44872090cf2f06b3cf9ff147e7f16f309671340763ed2f99248398ae29d5b
FROM docker.io/library/ubuntu:26.04 AS openssh
ARG OPENSSH_VERSION
ARG OPENSSH_SHA256
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl build-essential pkg-config \
      libssl-dev zlib1g-dev libedit-dev libfido2-dev libkrb5-dev
RUN f="openssh-${OPENSSH_VERSION}.tar.gz" \
    && { curl -fsSL "https://cdn.openbsd.org/pub/OpenBSD/OpenSSH/portable/$f" -o "/tmp/$f" \
         || curl -fsSL "https://ftp.openbsd.org/pub/OpenBSD/OpenSSH/portable/$f" -o "/tmp/$f"; } \
    && echo "${OPENSSH_SHA256}  /tmp/$f" | sha256sum -c - \
    && tar -C /tmp -xzf "/tmp/$f" \
    && cd "/tmp/openssh-${OPENSSH_VERSION}" \
    && ./configure --prefix=/usr/local --sysconfdir=/etc/ssh \
         --with-kerberos5=/usr --with-libedit --with-security-key-builtin \
         --with-xauth=/usr/bin/xauth \
    && make -j"$(nproc)" ssh scp sftp ssh-add ssh-agent ssh-keygen ssh-keyscan ssh-sk-helper ssh-pkcs11-helper \
    && install -d /out/usr/local/bin /out/usr/local/libexec \
    && install -s -m 755 ssh scp sftp ssh-add ssh-agent ssh-keygen ssh-keyscan /out/usr/local/bin/ \
    && install -s -m 755 ssh-sk-helper ssh-pkcs11-helper /out/usr/local/libexec/

FROM docker.io/library/ubuntu:26.04

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl wget git ripgrep less vim nano tmux \
      python3 python3-pip python3-venv python-is-python3 \
      build-essential pkg-config passwd sudo \
      iproute2 iputils-ping traceroute dnsutils net-tools \
      procps psmisc lsof strace \
      jq unzip zip xz-utils file tree xxd \
      htop netcat-openbsd socat rsync openssh-client gnupg \
      fd-find bat shellcheck zsh \
    && rm -rf /var/lib/apt/lists/*

# Every manually-downloaded toolchain below is arch-specific. Read the image's
# own architecture (dpkg gives amd64|arm64) and map it to each vendor's naming
# once — so the SAME Dockerfile builds correctly under `podman build --platform
# linux/amd64` or `linux/arm64` (prebuilt-bundle variants) with no build-args.
#   DPKG_ARCH : amd64 | arm64      (Go's naming, and apt's [arch=])
#   NODE_ARCH : x64   | arm64      (nodejs.org)
#   OC_ARCH   : x64-baseline | arm64   (opencode release asset)

# Go (full toolchain — components build against it). Terminals and agents
# build tiles with it, and so does xbind: a server installed from a bundle has
# none of its own, and one that has builds with this one what its own is too old
# for (deploy/xbin.service, PATH). It is go.mod's, the newest, and so meets every
# shipped go.mod's go line (hack/check-pins.sh checks both).
ARG GO_VERSION=1.27.5
RUN a="$(dpkg --print-architecture)" \
    && curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${a}.tar.gz" | tar -C /usr/local -xz

# Node LTS. Keep this fresh within the LTS line: current pnpm requires
# >=22.13, and an old pin ships a silently broken pnpm (2026-08-07 find).
ARG NODE_VERSION=22.24.0
RUN case "$(dpkg --print-architecture)" in amd64) na=x64 ;; arm64) na=arm64 ;; esac \
    && mkdir -p /usr/local/node \
    && curl -fsSL "https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-${na}.tar.xz" \
       | tar -C /usr/local/node --strip-components=1 -xJ

# Bun — the package installer for the JS tools below (~10x faster than npm:
# claude-code installs in <1s vs ~10s) and a first-class runtime builders
# reach for anyway. Global installs land in $BUN_INSTALL/bin (also wired into
# xbind's sandbox PATHs — internal/term, internal/runner/env.go).
#
# CPU matters (amd64): bun's stock x64 build needs AVX2 (Haswell+) and dies
# with SIGILL ("Illegal instruction") on CPUs without it — some cloud VMs. The
# rootfs runs on the host it's built on, so pick the build host's tier: the
# baseline build (x86-64-v2/SSE4.2) unless avx2 is advertised. arm64 has no
# such split — one aarch64 build. Then VERIFY bun executes; if even baseline
# can't run (pre-v2 CPU), drop bun so the JS steps below fall back to npm —
# the agent CLIs must land on any hardware.
ARG BUN_VERSION=1.3.14
ENV BUN_INSTALL=/usr/local/bun
RUN case "$(dpkg --print-architecture)" in \
      arm64) asset=bun-linux-aarch64 ;; \
      *) if grep -qw avx2 /proc/cpuinfo; then asset=bun-linux-x64; else asset=bun-linux-x64-baseline; fi ;; \
    esac \
    && echo ">> bun: using $asset" \
    && curl -fsSL "https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/${asset}.zip" -o /tmp/bun.zip \
    && unzip -q /tmp/bun.zip -d /tmp \
    && install -m755 "/tmp/${asset}/bun" /usr/local/bin/bun \
    && rm -rf /tmp/bun.zip "/tmp/${asset}"; \
    bun --version || { echo ">> bun cannot execute on this CPU — JS tools will use npm"; rm -f /usr/local/bin/bun; }

# apt normally drops privileges to the `_apt` user for downloads. In a rootless,
# single-uid sandbox namespace only one uid is mapped, so that setuid/setgid
# fails ("setgroups … Operation not permitted") and `apt update`/`install` break.
# Tell apt to run as root instead — the standard fix for unprivileged containers.
#
# apt's `partial/ → parent` rename (both /var/cache/apt/archives and
# /var/lib/apt/lists) fails with EXDEV ("Invalid cross-device link") on some
# kernels when those dirs live on fuse-overlayfs. We do NOT try to dodge that by
# relocating the dirs (a base-absent path doesn't change fuse-overlayfs's
# cross-layer rename behavior — it was tried and regressed `apt update`).
# Instead xbind mounts a real tmpfs over both dirs in the terminal sandbox, so
# the rename happens on a normal filesystem and can never cross devices
# (internal/term; docs/isolation.md). Nothing to configure here beyond the
# sandbox-user fix; apt keeps its default paths.
RUN printf 'APT::Sandbox::User "root";\n' > /etc/apt/apt.conf.d/00xbin-no-sandbox

# (/usr/sbin included: useradd lives there — without it the builder-user
# step below failed silently under its || true for every past build.)
ENV PATH=/usr/local/go/bin:/usr/local/node/bin:/usr/local/bun/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

# The install steps below are best-effort: a registry that doesn't answer must
# not keep anybody from building the image at home, and the inventory at the end
# says what is missing. A release is built with BEST_EFFORT=0: a download that
# fails ends the build there, and the step isn't kept in the cache as done. (The
# arm64 image of v0.3.112 was built without its browser on a line that dropped
# out, and every build after it would have taken that step from the cache.)
ARG BEST_EFFORT=1

# JS package managers every frontend agent reaches for. Via bun, NOT corepack
# (this node's bundled corepack has stale signing keys and rejects current
# pnpm/yarn — and its shims would hit the same failure on first use). bun add
# when bun runs here, else npm (see the bun verify above).
RUN bun add -g pnpm yarn || npm install -g pnpm yarn || [ "$BEST_EFFORT" = 1 ]

# Agent CLIs — so an opened terminal is AI-assisted with zero setup (RT-4).
# ONE TOOL PER STEP: a single shared npm invocation was a transaction — when
# opencode's postinstall broke, npm rolled back claude and codex with it, and
# `|| true` shipped a green image missing all three (2026-08-07). Each step is
# bun-preferred, npm-fallback (bun is absent when its verify failed), and
# best-effort — a registry hiccup must not brick base builds; the inventory
# step at the end reports anything missing, loudly.
# PINNED versions: an unpinned "latest" here freezes at whatever was current
# when the layer was FIRST built — the docker cache served claude-code
# 2.1.207 across a month of releases. Bumping an ARG both updates the tool
# and busts the cache; updating the base image = bump → release.
ARG CLAUDE_CODE_VERSION=2.1.347
RUN bun add -g @anthropic-ai/claude-code@${CLAUDE_CODE_VERSION} || npm install -g @anthropic-ai/claude-code@${CLAUDE_CODE_VERSION} || [ "$BEST_EFFORT" = 1 ]
ARG CODEX_VERSION=0.177.4
RUN bun add -g @openai/codex@${CODEX_VERSION} || npm install -g @openai/codex@${CODEX_VERSION} || [ "$BEST_EFFORT" = 1 ]

# ACP adapters — what an AGENT SESSION drives over the Agent Client Protocol
# (D74): claude-agent-acp wraps the Claude Agent SDK (node ≥ 22, bundles its
# own Claude Code), codex-acp wraps Codex's app server (bundles its own
# codex), gemini speaks ACP natively (`gemini --acp`), and so does opencode
# (`opencode acp`, above). Same one-tool-per-step, pinned, best-effort rule.
ARG CLAUDE_ACP_VERSION=0.117.1
RUN bun add -g @agentclientprotocol/claude-agent-acp@${CLAUDE_ACP_VERSION} || npm install -g @agentclientprotocol/claude-agent-acp@${CLAUDE_ACP_VERSION} || [ "$BEST_EFFORT" = 1 ]
ARG CODEX_ACP_VERSION=2.15.0
RUN bun add -g @agentclientprotocol/codex-acp@${CODEX_ACP_VERSION} || npm install -g @agentclientprotocol/codex-acp@${CODEX_ACP_VERSION} || [ "$BEST_EFFORT" = 1 ]
ARG GEMINI_CLI_VERSION=0.73.0
RUN bun add -g @google/gemini-cli@${GEMINI_CLI_VERSION} || npm install -g @google/gemini-cli@${GEMINI_CLI_VERSION} || [ "$BEST_EFFORT" = 1 ]

# opencode from its release binary (same asset its official installer uses),
# NOT npm: its npm postinstall re-invokes npm with the parent's lifecycle env
# (npm_config_global etc.) and misplaces the platform binary, and npm treats
# a failed optionalDependency as a silent skip — both bit us. A pinned glibc
# binary sidesteps every layer of that. Bump the pin to update. amd64 takes
# the -baseline build: the stock x64 one needs AVX2 and dies with SIGILL on
# CPUs without it, and a PREBUILT bundle is built on one host and run on
# another — baseline runs on every x86-64 we support.
ARG OPENCODE_VERSION=2.5.1
RUN case "$(dpkg --print-architecture)" in amd64) oa=x64-baseline ;; arm64) oa=arm64 ;; esac \
    && curl -fsSL "https://github.com/anomalyco/opencode/releases/download/v${OPENCODE_VERSION}/opencode-linux-${oa}.tar.gz" \
       | tar -xz -C /usr/local/bin opencode \
    && chmod 755 /usr/local/bin/opencode || [ "$BEST_EFFORT" = 1 ]

# Go dev tools every Go agent installs, into a system GOBIN on PATH (each
# terminal has its own GOPATH, so a plain `go install` wouldn't be shared).
# What was compiled and downloaded for them goes in the same step: it is a
# gigabyte in root's home, where every terminal has another home over it.
RUN ok=1; \
    GOBIN=/usr/local/bin GOFLAGS=-mod=mod go install golang.org/x/tools/gopls@latest || ok=0; \
    GOBIN=/usr/local/bin go install github.com/go-delve/delve/cmd/dlv@latest || ok=0; \
    curl -fsSL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh \
       | sh -s -- -b /usr/local/bin && command -v golangci-lint || ok=0; \
    go clean -cache -modcache || true; \
    [ $ok = 1 ] || [ "$BEST_EFFORT" = 1 ]

# GitHub CLI (official apt repo).
RUN mkdir -p -m 755 /etc/apt/keyrings \
    && wget -qO- https://cli.github.com/packages/githubcli-archive-keyring.gpg > /etc/apt/keyrings/githubcli-archive-keyring.gpg \
    && chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" > /etc/apt/sources.list.d/github-cli.list \
    && apt-get update && apt-get install -y --no-install-recommends gh && rm -rf /var/lib/apt/lists/* || [ "$BEST_EFFORT" = 1 ]

# Chromium + Playwright for frontend / e2e agents — and for xbind's own
# previews (D234, docs/protocol/preview.md): the browser that renders a
# person's tiles for them is this one, so its build is a pin, not "latest".
# A Playwright release fixes its Chromium build; bumping the pin is how the
# preview browser gets Chromium's security fixes — bump it with the agent
# CLIs above. 1.63.0 ships Chromium 153.0.8010.12 (GET /api/xbin/preview
# reports the running build to admins). Browsers land in a system path
# (terminals run under a different $HOME, so the default ~/.cache wouldn't
# be found), and --with-deps pulls chromium's system libraries.
ARG PLAYWRIGHT_VERSION=1.63.0
ENV PLAYWRIGHT_BROWSERS_PATH=/usr/local/ms-playwright
RUN npm install -g playwright@${PLAYWRIGHT_VERSION} @playwright/test@${PLAYWRIGHT_VERSION} \
    && playwright install --with-deps chromium || [ "$BEST_EFFORT" = 1 ]

# Ship no build-time .debs or package index lists (the terminal tmpfs mounts
# start these dirs empty at runtime anyway; keep the image lean).
RUN apt-get clean && rm -rf /var/cache/apt/archives/* /var/lib/apt/lists/*

# OpenSSH 10.6 (the openssh stage above) is THE ssh here, whatever a PATH
# says. Ubuntu's openssh-client stays installed: its /etc/ssh/ssh_config and
# the libraries 10.6 links (GSSAPI, libedit, libfido2) stay as Ubuntu has
# them, and dpkg keeps knowing who owns /usr/bin/ssh — removed, the next
# `apt install` in a terminal that pulls it in (git recommends it) would
# silently put 10.2 back over an unowned file. dpkg diverts its seven client
# programs to /usr/lib/openssh/distrib/ (on no PATH) and /usr/bin/<tool>
# links to /usr/local/bin/<tool>: git, terminals, a script that names
# /usr/bin/ssh and a PATH without /usr/local all reach 10.6, never a 10.2
# beside it, and an `apt upgrade` in a terminal updates the diverted copies,
# never the links. Unlike the best-effort steps, this one fails the build:
# an image whose ssh cannot make the keys xbind chooses must not ship.
COPY --from=openssh /out/ /
ARG OPENSSH_VERSION
RUN mkdir -p /usr/lib/openssh/distrib \
    && for t in ssh scp sftp ssh-add ssh-agent ssh-keygen ssh-keyscan; do \
         dpkg-divert --quiet --local --rename --divert "/usr/lib/openssh/distrib/$t" --add "/usr/bin/$t" \
         && ln -s "/usr/local/bin/$t" "/usr/bin/$t" || exit 1; \
       done \
    && { ssh -V 2>&1 | grep -q "^OpenSSH_${OPENSSH_VERSION}," \
         && /usr/bin/ssh -Q key | grep -qx ssh-mldsa44-ed25519 \
         && ! ldd /usr/local/bin/ssh /usr/local/bin/scp /usr/local/bin/sftp /usr/local/bin/ssh-add \
                  /usr/local/bin/ssh-agent /usr/local/bin/ssh-keygen /usr/local/bin/ssh-keyscan \
                  /usr/local/libexec/ssh-sk-helper /usr/local/libexec/ssh-pkcs11-helper | grep 'not found'; } \
    || { echo "!! the image's ssh is not a working OpenSSH ${OPENSSH_VERSION} that knows ssh-mldsa44-ed25519: $(ssh -V 2>&1)" >&2; exit 1; } \
    && echo ">> ssh: $(ssh -V 2>&1)"

# The xbin CLI (built by hack/build-rootfs.sh into the build context).
COPY bx /usr/local/bin/bx
RUN chmod +x /usr/local/bin/bx

# A neutral home for terminals (xbind mounts the real $HOME over it).
RUN useradd -m -s /bin/bash builder || true

# Tool inventory — the last word in the build log. Steps above are
# best-effort by design; this makes anything missing IMPOSSIBLE to miss and
# stamps the manifest into the image for doctor-style checks. The build
# stays green where it is best-effort, the log does not stay quiet.
RUN set -- node bun go claude codex opencode claude-agent-acp codex-acp gemini pnpm yarn npm gopls dlv golangci-lint gh bx playwright; \
    ok=1; : > /etc/xbin-rootfs-tools; \
    for t in "$@"; do \
      if command -v "$t" >/dev/null 2>&1; then \
        printf '%s\n' "$t" >> /etc/xbin-rootfs-tools; \
      else \
        echo "!! ROOTFS MISSING TOOL: $t" >&2; ok=0; \
      fi; \
    done; \
    ls -d "$PLAYWRIGHT_BROWSERS_PATH"/chromium-* >/dev/null 2>&1 || { echo "!! ROOTFS MISSING TOOL: playwright's chromium" >&2; ok=0; }; \
    if [ $ok = 1 ]; then echo ">> rootfs tool inventory complete: $*"; \
    else echo ">> rootfs built WITH MISSING TOOLS (see above)"; [ "$BEST_EFFORT" = 1 ]; fi

# The coding agents' package versions this image carries, one "<package>
# <version>" line each (D339): xbind reads them as each harness's built-in
# versions (internal/harness, /etc/xbin-harness-versions) — what an update
# is newer than, and what an installed release is compared with on every
# image a sandbox still runs on. From the ARGs above (still in scope: the
# same stage), a line only for a package whose program is on PATH: the
# install steps are best-effort, and a program that didn't land has no
# built-in version — xbind then offers the latest as an update, which
# mends it. Down here, beside the inventory, so that bumping a pin rebuilds
# from its own step on and this one costs nothing.
RUN : > /etc/xbin-harness-versions; \
    set -- claude "@anthropic-ai/claude-code" "${CLAUDE_CODE_VERSION}" \
           codex "@openai/codex" "${CODEX_VERSION}" \
           claude-agent-acp "@agentclientprotocol/claude-agent-acp" "${CLAUDE_ACP_VERSION}" \
           codex-acp "@agentclientprotocol/codex-acp" "${CODEX_ACP_VERSION}" \
           gemini "@google/gemini-cli" "${GEMINI_CLI_VERSION}" \
           opencode "anomalyco/opencode" "${OPENCODE_VERSION}"; \
    while [ $# -ge 3 ]; do \
      if command -v "$1" >/dev/null 2>&1; then printf '%s %s\n' "$2" "$3" >> /etc/xbin-harness-versions; fi; \
      shift 3; \
    done; \
    echo ">> coding agents carried:"; cat /etc/xbin-harness-versions

# The special modes this image sets (setuid, setgid, sticky) for VM sandboxes
# (D182). An unprivileged unpack of the image (hack/build-rootfs.sh,
# deploy/install.sh) drops them on the host, on purpose: no setuid-root
# program sits in xbind's install directory, and a namespace sandbox runs
# with no new privileges anyway. A VM guest is a machine of its own, so its
# agent puts them back at each boot from this list, one "<mode> <uid> <gid>
# <f|d> <path>" a line (internal/sandbox/vm/guest: modes_linux.go; its
# TestRecordModes runs this step). LAST, after every install; a name with a
# newline would split its line, so it is left out. An image FROM-ing this
# one that adds setuid programs runs the same step again as its last.
RUN nl="$(printf '\n.')" && nl="${nl%.}" \
    && find / -xdev -name "*${nl}*" -prune -o \( -type f -o -type d \) -perm /7000 \
         -printf '%m %U %G %y %p\n' > /etc/xbin-rootfs-modes \
    && echo ">> special modes recorded for VM sandboxes: $(wc -l < /etc/xbin-rootfs-modes) paths"
