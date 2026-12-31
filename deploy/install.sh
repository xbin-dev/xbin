#!/usr/bin/env bash
# xbin — VM/host installer.
#
#   system-wide:  curl -fsSL https://xbin.dev/install.sh | sudo bash
#   user-only:    curl -fsSL https://xbin.dev/install.sh | bash -s -- --user
#   undecided:    curl -fsSL https://xbin.dev/install.sh | bash
#                 (shows BOTH plans, explains the difference, offers to sudo)
#
# Two modes:
#   --system  (default as root)     system service, dedicated `xbin` user,
#                                   /opt/xbin, subuid delegation, packages
#                                   installed via your distro's manager.
#   --user    (only as non-root)    no root anywhere: runs as YOU, installs to
#                                   ~/.local/opt/xbin, a systemd *user* unit
#                                   (+ linger so it survives logout). Missing
#                                   distro packages or subuid ranges are
#                                   reported with the exact root command to
#                                   run, then the installer stops untouched.
#
# Run WITHOUT a mode flag as non-root and it explains both modes, prints both
# numbered plans (system-mode probes are read-only, re-verified after sudo),
# and asks: [s]ystem via sudo from here, [u]ser-only, or quit.
#
# Before touching anything it prints a numbered plan of exactly what it will
# do on THIS run (steps already in place are listed as such) and asks once.
# Idempotent: re-run to upgrade in place. Flags: --check-only (preflight +
# plan, no changes), --yes (skip the prompt; needs an explicit mode), --help.
#
#   Prebuilt bundles are the DEFAULT when the pinned release ships one for
#   this arch (auto-detected from its release-manifest.json): native binaries
#   + base rootfs + SDK, sha256-verified — no podman/docker, no Go, no build.
#   --build-from-source  opt out: compile on this host even when a bundle
#     exists (also the automatic path for untagged refs, unbundled arches,
#     XBIN_SRC checkouts, or when the manifest probe fails).
#   --prebuilt-rootfs[=SPEC]  force the bundle path / point it elsewhere:
#       (omitted)      this release's manifest on GitHub (needs a tagged run)
#       URL/path .json a release-manifest.json (variant picked by arch)
#       URL/path .tar* a specific bundle tarball (variant pre-chosen)
#       local DIR      an already-unpacked bundle (bin/ rootfs/ sdk/)
#     Also settable as XBIN_PREBUILT=<spec>.
# Everything below is overridable via the environment (see "Config").
set -euo pipefail

# ---- Args -----------------------------------------------------------------
MODE=""
CHECK_ONLY=0
ASSUME_YES="${XBIN_ASSUME_YES:-0}"
PREBUILT_SPEC=""
FORCE_SOURCE=0
for a in "$@"; do case "$a" in
  --system) MODE=system ;;
  --user) MODE=user ;;
  --check-only|--check) CHECK_ONLY=1 ;;
  --yes|-y) ASSUME_YES=1 ;;
  --prebuilt-rootfs) PREBUILT_SPEC=default ;;
  --prebuilt-rootfs=*) PREBUILT_SPEC="${a#*=}" ;;
  --build-from-source) FORCE_SOURCE=1 ;;
  -h|--help) sed -n '2,42p' "$0" 2>/dev/null || true; exit 0 ;;
  *) printf 'error: unknown argument: %s\n' "$a" >&2; exit 1 ;;
esac; done

# ---- Output helpers -------------------------------------------------------
if [ -t 1 ]; then B=$'\e[1m'; R=$'\e[0m'; G=$'\e[32m'; Y=$'\e[33m'; RED=$'\e[31m'; C=$'\e[36m'
else B=; R=; G=; Y=; RED=; C=; fi
info() { printf '%s==>%s %s\n' "$C" "$R" "$*"; }
ok()   { printf '  %s✓%s %s\n' "$G" "$R" "$*"; }
warn() { printf '  %s!%s %s\n' "$Y" "$R" "$*"; }
fail() { printf '  %s✗%s %s\n' "$RED" "$R" "$*"; }
die()  { printf '%serror:%s %s\n' "$RED" "$R" "$*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }

TTY=/dev/tty
have_tty() { [ -e "$TTY" ] && { : >>"$TTY"; } 2>/dev/null; }
ask() { # ask "prompt" "default" -> stdout
  local p="$1" def="${2:-}" ans=
  if [ "$ASSUME_YES" = 1 ] || ! have_tty; then printf '%s' "$def"; return; fi
  printf '%s' "$p" >"$TTY"; IFS= read -r ans <"$TTY" || ans=
  [ -n "$ans" ] && printf '%s' "$ans" || printf '%s' "$def"
}
ask_secret() { local p="$1" ans=; printf '%s' "$p" >"$TTY"; IFS= read -rs ans <"$TTY" || ans=; printf '\n' >"$TTY"; printf '%s' "$ans"; }
confirm() { # confirm "prompt" -> 0 yes / 1 no
  local ans; [ "$ASSUME_YES" = 1 ] && return 0; have_tty || return 0
  printf '%s [Y/n] ' "$1" >"$TTY"; IFS= read -r ans <"$TTY" || ans=
  case "$ans" in n|N|no|NO|No) return 1;; *) return 0;; esac
}

# ---- Platform / mode ------------------------------------------------------
case "$(uname -s)" in
  Linux) ;;
  Darwin)
    printf '%serror:%s this is the LINUX installer — but your Mac is covered.\n\n' "$RED" "$R" >&2
    {
      echo "  xbin's per-tile sandboxing is built on Linux kernel primitives (namespaces,"
      echo "  seccomp, Landlock), so on macOS it runs inside a lightweight Linux VM."
      echo "  The one-liner sets that up for you — Lima VM, sized by you, xbin inside,"
      echo "  UI forwarded to http://127.0.0.1:8642 on the Mac:"
      echo ""
      echo "    curl -fsSL https://xbin.dev/install.sh | sh"
      echo ""
      echo "  (It prints its full plan and asks before touching anything.)"
    } >&2
    exit 1 ;;
  *)
    die "unsupported OS: $(uname -s) — xbin's sandboxing needs a Linux kernel (namespaces, seccomp, Landlock). Install on a Linux server or VM." ;;
esac

EUID_NOW="$(id -u)"
# Root without a flag = system mode, exactly as before. Non-root without a
# flag no longer guesses: it explains both modes, shows both plans, and asks
# (see the chooser in Main). --system as non-root shows the read-only system
# plan and offers to sudo from here rather than dying immediately.
CHOOSER=0
if [ -z "$MODE" ]; then
  if [ "$EUID_NOW" = 0 ]; then MODE=system; else CHOOSER=1; fi
fi
if [ "$MODE" = user ] && [ "$EUID_NOW" = 0 ]; then
  die "--user as root is a confusion trap (a root-owned \"user\" install). Run it as your normal account, or use --system for the system-wide service."
fi

have systemctl || die "systemd is required (systemctl not found)"
# systemctl existing isn't enough — systemd must be PID 1 (WSL2 ships systemd
# disabled by default; enable it rather than fail on every systemctl call).
[ -d /run/systemd/system ] || die "systemd is installed but not running as init. On WSL2: add '[boot]' + 'systemd=true' to /etc/wsl.conf, then 'wsl --shutdown' and reopen."

# sc: the mode's systemctl; user units live in the caller's systemd manager.
sc() { if [ "$MODE" = user ]; then systemctl --user "$@"; else systemctl "$@"; fi }

# ---- Config (override via env) --------------------------------------------
RUN_USER="$(id -un)"
# Mode-dependent config, derivable more than once: the no-flag chooser builds
# BOTH plans (system read-only, then user) before a mode is picked.
set_mode_config() {
  if [ "$MODE" = system ]; then
    PREFIX="${XBIN_PREFIX:-/opt/xbin}"
    XBIN_USER="${XBIN_USER_OVERRIDE:-xbin}"
    BUILD_DIR="${XBIN_BUILD_DIR:-/var/tmp/xbin-build}"
    UNIT_PATH=/etc/systemd/system/xbin.service
    ENV_FILE=/etc/xbin/xbin.env
    BX_LINK=/usr/local/bin/bx
    GO_PREFIX=/usr/local
    JOURNAL_HINT="journalctl -u xbin"
  else
    PREFIX="${XBIN_PREFIX:-$HOME/.local/opt/xbin}"
    XBIN_USER="$RUN_USER"
    BUILD_DIR="${XBIN_BUILD_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/xbin-build}"
    UNIT_PATH="$HOME/.config/systemd/user/xbin.service"
    ENV_FILE="$HOME/.config/xbin/xbin.env"
    BX_LINK="$HOME/.local/bin/bx"
    GO_PREFIX="$HOME/.local"
    JOURNAL_HINT="journalctl --user -u xbin"
  fi
  WORKSPACE="${XBIN_WORKSPACE:-$PREFIX/workspace}"
}
XBIN_USER_OVERRIDE="${XBIN_USER:-}"
set_mode_config
LISTEN="${XBIN_LISTEN:-127.0.0.1:8642}"

# ---- Existing-install detection (read-only, no root needed) ----------------
# The binary, unit files, and unit ExecStart are world-readable, so even a
# non-root run knows whether this box already runs xbin — the chooser then
# leads with "upgrade" instead of presenting two fresh installs, and a user
# instance next to a system one moves off its port instead of colliding.
SYS_INSTALLED=0 SYS_VERSION='' SYS_RUNNING=no SYS_LISTEN=''
USR_INSTALLED=0
detect_existing() {
  local p="${XBIN_PREFIX:-/opt/xbin}"
  if [ -x "$p/bin/xbind" ] || [ -f /etc/systemd/system/xbin.service ]; then
    SYS_INSTALLED=1
    SYS_VERSION="$("$p/bin/xbind" version 2>/dev/null | awk '{print $NF}')" || SYS_VERSION=
    systemctl is-active --quiet xbin 2>/dev/null && SYS_RUNNING=yes
    # Its listen address: env file when readable (root), else the unit's
    # ExecStart (world-readable), else the default.
    [ -r /etc/xbin/xbin.env ] && SYS_LISTEN="$(sed -n 's/^XBIN_LISTEN=//p' /etc/xbin/xbin.env | tail -1)"
    [ -n "$SYS_LISTEN" ] || SYS_LISTEN="$(sed -n 's/.*--listen \([^ ]*\).*/\1/p' /etc/systemd/system/xbin.service 2>/dev/null | tail -1)"
    [ -n "$SYS_LISTEN" ] || SYS_LISTEN=127.0.0.1:8642
  fi
  local up="${XBIN_PREFIX:-$HOME/.local/opt/xbin}"
  if [ -x "$up/bin/xbind" ] || [ -f "$HOME/.config/systemd/user/xbin.service" ]; then
    USR_INSTALLED=1
  fi
}
detect_existing

# port_in_use host port — connect probe (definitive for loopback), then an
# ss listener scan for sockets that don't accept immediately.
port_in_use() {
  ( : <"/dev/tcp/$1/$2" ) 2>/dev/null && return 0
  have ss && ss -ltnH 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$2\$"
}

# resolve_listen: runs per-mode AFTER upgrade detection. Upgrades preserve
# the existing unit's --listen (a bumped port must survive re-runs); a fresh
# USER install auto-moves off a busy default port (the system install case)
# and says so; an explicitly requested busy port is a recorded blocker, not
# a doomed install.
LISTEN_NOTE='' LISTEN_BLOCKED=''
resolve_listen() {
  LISTEN_NOTE='' LISTEN_BLOCKED=''
  if [ -n "${XBIN_LISTEN:-}" ]; then
    LISTEN="$XBIN_LISTEN"
    if [ "$UPGRADE" = 0 ] && port_in_use "${LISTEN%:*}" "${LISTEN##*:}"; then
      LISTEN_BLOCKED="XBIN_LISTEN=$LISTEN is already in use$([ "$SYS_INSTALLED" = 1 ] && [ "$LISTEN" = "$SYS_LISTEN" ] && printf ' (by the system-wide xbin install)' || true) — pick a free port"
    fi
    return 0
  fi
  LISTEN=127.0.0.1:8642
  if [ "$UPGRADE" = 1 ] && [ -f "$UNIT_PATH" ]; then
    local cur; cur="$(sed -n 's/.*--listen \([^ ]*\).*/\1/p' "$UNIT_PATH" | tail -1)"
    [ -n "$cur" ] && LISTEN="$cur"
    return 0
  fi
  if [ "$MODE" = user ]; then
    local host="${LISTEN%:*}" port="${LISTEN##*:}" tries=0
    while port_in_use "$host" "$port" && [ "$tries" -lt 10 ]; do
      port=$((port+1)); tries=$((tries+1))
    done
    if [ "$host:$port" != "$LISTEN" ]; then
      LISTEN="$host:$port"
      if [ "$SYS_INSTALLED" = 1 ]; then
        LISTEN_NOTE="listen on $LISTEN — ${SYS_LISTEN:-127.0.0.1:8642} is taken by the system install"
      else
        LISTEN_NOTE="listen on $LISTEN — 8642 is already in use"
      fi
    fi
  fi
}
REPO_URL="${XBIN_REPO_URL:-https://github.com/xbin-dev/xbin}"
REF="${XBIN_REF:-master}"
SUBID_START="${XBIN_SUBID_START:-100000}"
SUBID_COUNT="${XBIN_SUBID_COUNT:-65536}"
GO_VERSION="${XBIN_GO_VERSION:-1.27.5}"   # go.mod requires >= this
GO_MIN="1.27.5"                           # (a build from source replaces an older one)

# Optional: skip building by pointing at prebuilt artifacts.
XBIN_SRC="${XBIN_SRC:-}"                 # existing repo checkout
XBIN_PREBUILT_BIN="${XBIN_PREBUILT_BIN:-}"   # dir with xbind, bx, fuse-overlayfs
XBIN_ROOTFS_DIR="${XBIN_ROOTFS_DIR:-}"       # prebuilt unpacked base rootfs
XBIN_SDK_SRC="${XBIN_SDK_SRC:-}"             # sdk source dir
# --prebuilt-rootfs[=SPEC] (or XBIN_PREBUILT=<spec>): download + unpack a
# prebuilt bundle instead of building. Folds the env default in when the flag
# was not passed.
PREBUILT_SPEC="${PREBUILT_SPEC:-${XBIN_PREBUILT:-}}"

# ---- Package manager ------------------------------------------------------
PKG=
if   have apt-get; then PKG=apt
elif have dnf;     then PKG=dnf
elif have yum;     then PKG=yum     # RHEL-likes without dnf (Amazon Linux 2, CentOS 7)
elif have pacman;  then PKG=pacman
elif have zypper;  then PKG=zypper
fi
pkg_install() {
  case "$PKG" in
    apt)    DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y "$@" ;;
    dnf)    dnf install -y "$@" ;;
    yum)    yum install -y "$@" ;;
    pacman) pacman -Sy --needed --noconfirm "$@" ;;
    zypper) zypper --non-interactive install "$@" ;;   # --non-interactive answers yes; `install -y` is not portable across zypper versions
    *) return 1 ;;
  esac
}
# pkg_install_hint <pkgs...>: the exact root command for this distro.
pkg_install_hint() {
  case "$PKG" in
    apt)    echo "sudo apt-get install -y $*" ;;
    dnf)    echo "sudo dnf install -y $*" ;;
    yum)    echo "sudo yum install -y $*" ;;
    pacman) echo "sudo pacman -Sy --needed $*" ;;
    zypper) echo "sudo zypper install $*" ;;
    *)      echo "install with your package manager: $*" ;;
  esac
}
# Distro-specific package names.
case "$PKG" in
  apt)     UIDMAP_PKG=uidmap;        FUSE_PKG=fuse3; RUN_PKGS="git ca-certificates curl tar";        PODMAN_PKG=podman ;;
  dnf|yum) UIDMAP_PKG=shadow-utils;  FUSE_PKG=fuse3; RUN_PKGS="git ca-certificates curl tar";        PODMAN_PKG=podman ;;
  pacman)  UIDMAP_PKG=shadow;        FUSE_PKG=fuse3; RUN_PKGS="git ca-certificates curl";            PODMAN_PKG=podman ;;
  zypper)  UIDMAP_PKG=shadow;        FUSE_PKG=fuse3; RUN_PKGS="git ca-certificates curl tar";        PODMAN_PKG=podman ;;
  *)       UIDMAP_PKG=; FUSE_PKG=; RUN_PKGS=; PODMAN_PKG= ;;
esac
go_arch() { case "$(uname -m)" in x86_64|amd64) echo amd64 ;; aarch64|arm64) echo arm64 ;; *) die "unsupported arch $(uname -m)" ;; esac; }

BUILD_FROM_SOURCE=1
[ -n "$XBIN_PREBUILT_BIN" ] && [ -n "$XBIN_ROOTFS_DIR" ] && BUILD_FROM_SOURCE=0
# A prebuilt bundle is fetched during the build phase (fetch_prebuilt), which
# then populates the three vars above — so no source build, no podman, no Go.
[ -n "$PREBUILT_SPEC" ] && BUILD_FROM_SOURCE=0
[ "$FORCE_SOURCE" = 1 ] && { BUILD_FROM_SOURCE=1; PREBUILT_SPEC=; }
# auto_select_prebuilt (below, after the download helpers) may still flip
# this to the bundle path when the pinned release ships one for this arch.
PREBUILT_AUTO=0       # 1 = bundle chosen by the auto-probe, not a flag
PREBUILT_PROBE_MISS=  # set when a tagged run probed for a bundle and found none

# ---- Preflight checks -----------------------------------------------------
PREFLIGHT_FATAL=0
preflight() {
  info "Preflight checks ($MODE mode)"

  # Unprivileged user namespaces — the load-bearing one.
  local uc=/proc/sys/kernel/unprivileged_userns_clone
  local mn=/proc/sys/user/max_user_namespaces
  local ar=/proc/sys/kernel/apparmor_restrict_unprivileged_userns
  if [ -r "$uc" ] && [ "$(cat "$uc")" = 0 ]; then
    fail "kernel.unprivileged_userns_clone=0 — unprivileged user namespaces are DISABLED"
    warn "  enable (root): echo 'kernel.unprivileged_userns_clone=1' >/etc/sysctl.d/99-userns.conf && sysctl --system"
    PREFLIGHT_FATAL=1
  elif [ -r "$mn" ] && [ "$(cat "$mn")" = 0 ]; then
    fail "user.max_user_namespaces=0 — user namespaces are DISABLED"; PREFLIGHT_FATAL=1
  elif [ -r "$ar" ] && [ "$(cat "$ar")" = 1 ]; then
    if [ "$MODE" = system ]; then
      warn "AppArmor restricts unprivileged user namespaces (Ubuntu 23.10+) — installer will lift kernel.apparmor_restrict_unprivileged_userns"
    else
      fail "AppArmor restricts unprivileged user namespaces (Ubuntu 23.10+) — a user install can't lift this"
      warn "  fix (root): echo 'kernel.apparmor_restrict_unprivileged_userns=0' | sudo tee /etc/sysctl.d/99-xbin.conf && sudo sysctl --system"
      PREFLIGHT_FATAL=1
    fi
  else
    ok "unprivileged user namespaces appear enabled (functional test runs before install)"
  fi

  # cgroup v2 — optional (accounting only).
  if [ -f /sys/fs/cgroup/cgroup.controllers ]; then ok "cgroup v2 present (per-component accounting)"
  else warn "cgroup v2 not found — per-component CPU/mem/pids accounting will be unavailable (non-fatal)"; fi

  # /dev/fuse — fuse-overlayfs rootfs; falls back to kernel overlay if absent.
  if [ ! -e /dev/fuse ] && [ "$MODE" = system ]; then modprobe fuse 2>/dev/null || true; fi
  if [ -e /dev/fuse ]; then ok "/dev/fuse present (fuse-overlayfs; apt in terminals works)"
  elif [ "$MODE" = user ]; then warn "/dev/fuse missing — ask root for 'modprobe fuse' (falls back to kernel overlayfs; apt installs in sandboxes may fail)"
  else warn "/dev/fuse missing — xbind falls back to kernel overlayfs (apt installs in sandboxes may fail)"; fi

  # /dev/net/tun — egress relay.
  if [ ! -e /dev/net/tun ] && [ "$MODE" = system ]; then modprobe tun 2>/dev/null || true; fi
  if [ -e /dev/net/tun ]; then ok "/dev/net/tun present (egress relay / terminal internet scope)"
  elif [ "$MODE" = user ]; then warn "/dev/net/tun missing — ask root for 'modprobe tun' (no component egress until then)"
  else warn "/dev/net/tun missing — no component egress or terminal internet scope until 'modprobe tun'"; fi

  # /dev/kvm — VM sandboxes (D89, plans/vm-sandbox.md). Optional: without it
  # they run emulated (QEMU, several times slower), and nothing else needs it.
  if [ ! -e /dev/kvm ] && [ "$MODE" = system ]; then kvm_modprobe; fi
  if [ -e /dev/kvm ]; then ok "/dev/kvm present (VM sandboxes on KVM, for terminals and backends)"
  else warn "/dev/kvm missing (no hardware virtualization, or nested virtualization is off on this VM) — VM sandboxes will run emulated, several times slower, so a new VM policy turns them on for terminals only; nothing else needs it"; fi

  # AppArmor confining fusermount3 (Ubuntu): encrypted resources mount
  # through it, under the workspace (D110).
  aa_fuse_plan
  case "$AA_STATE" in
    skip) ;;
    current) ok "AppArmor: fusermount3 may mount encrypted resources under $AA_DIR" ;;
    write)
      if [ "$AA_COVERED" = 1 ]; then ok "AppArmor: the stock fusermount3 profile allows $AA_DIR$([ "$MODE" = system ] && printf ' %s' "(the stale xbin block in $AA_LOCAL will be dropped)")"
      elif [ "$MODE" = system ]; then ok "AppArmor confines fusermount3 — the installer will allow encrypted-resource mounts under $AA_DIR ($AA_LOCAL)"
      else aa_fuse_warn; fi ;;
    *) aa_fuse_warn ;;
  esac

  if [ "$MODE" = user ]; then
    preflight_user
  else
    # uid-mapping helpers (root installs them later if missing).
    if have newuidmap && have newgidmap; then ok "newuidmap / newgidmap available (full uid-range mapping)"
    else warn "newuidmap/newgidmap not found yet — will install $UIDMAP_PKG"; fi
    if [ "$PKG" = "" ] && [ "$BUILD_FROM_SOURCE" = 1 ]; then
      warn "unrecognized package manager — install deps yourself (see README) or pass XBIN_PREBUILT_BIN/XBIN_ROOTFS_DIR"
    fi
  fi

  # Remote inputs of a SOURCE build — probe from the host now rather than
  # failing minutes (and several apt transactions) into the plan. The
  # in-container probe runs in ensure_engine, once an engine exists.
  if [ "$BUILD_FROM_SOURCE" = 1 ]; then
    if dl_head "$(apkindex_url)"; then ok "Alpine v$ALPINE_PIN package index reachable (static-binary build containers)"
    else
      fail "cannot reach the Alpine v$ALPINE_PIN package index — the container builds WILL fail (mirror/CDN hiccup or restricted egress)"
      warn "  retry later, or skip building: re-run with --prebuilt-rootfs"
      PREFLIGHT_FATAL=1
    fi
    if ! go_ok; then
      if dl_head "https://go.dev/dl/go${GO_VERSION}.linux-$(go_arch).tar.gz"; then ok "Go ${GO_VERSION} tarball reachable"
      else
        fail "cannot reach the Go ${GO_VERSION} tarball at go.dev — the toolchain install would fail"
        PREFLIGHT_FATAL=1
      fi
    fi
  fi

  if [ "$PREFLIGHT_FATAL" = 1 ]; then
    if [ "${PREVIEW:-0}" = 1 ]; then
      warn "user-mode preflight has blockers (✗ above) — fix them, or pick the system install (it can)"
      return 0
    fi
    die "preflight failed — fix the items above and re-run"
  fi
  ok "preflight OK"
}

# preflight_user: a --user install can't escalate, so anything that needs root
# is CHECKED here and reported with the exact root command — nothing has been
# touched yet, so aborting is safe.
preflight_user() {
  # VM sandboxes open /dev/kvm as this user: membership of its group is root's
  # to grant (and takes a fresh login, or a restart of the user manager).
  if [ -e /dev/kvm ] && ! { [ -r /dev/kvm ] && [ -w /dev/kvm ]; }; then
    warn "/dev/kvm is not usable by $RUN_USER — VM sandboxes would run emulated (slower); for KVM run once as root: sudo usermod -aG kvm $RUN_USER, then log in again (or: sudo systemctl restart user@$(id -u))"
  fi
  # The user's systemd manager must be reachable (ssh sessions without a
  # session bus can't manage --user units).
  if systemctl --user show-environment >/dev/null 2>&1; then
    ok "systemd user manager reachable (systemctl --user)"
  else
    fail "systemd user manager not reachable — user units need a session bus"
    warn "  over ssh, enable lingering first (root): sudo loginctl enable-linger $RUN_USER — then log in again"
    PREFLIGHT_FATAL=1
  fi

  # Distro packages can't be installed without root: check the binaries and
  # report one exact install command for whatever is missing.
  local missing_bins=() missing_pkgs=()
  need() { # bin pkg
    have "$1" && return 0
    missing_bins+=("$1"); [ -n "$2" ] && missing_pkgs+=("$2"); return 0
  }
  need newuidmap "$UIDMAP_PKG"
  need newgidmap ""            # same package as newuidmap
  need fusermount3 "$FUSE_PKG"
  need git git
  need curl curl
  need tar tar
  if [ "$BUILD_FROM_SOURCE" = 1 ]; then
    need make make
    if ! have podman && ! have docker; then missing_bins+=("podman"); missing_pkgs+=("$PODMAN_PKG"); fi
  fi
  if [ ${#missing_bins[@]} -gt 0 ]; then
    local uniq; uniq=$(printf '%s\n' "${missing_pkgs[@]:-}" | awk 'NF && !seen[$0]++' | tr '\n' ' ')
    fail "missing tools (a user install can't add packages): ${missing_bins[*]}"
    warn "  run once as root:  $(pkg_install_hint ${uniq})"
    PREFLIGHT_FATAL=1
  else
    ok "required tools present (newuidmap, fusermount3, git, curl, tar$([ "$BUILD_FROM_SOURCE" = 1 ] && echo ", make, podman/docker"))"
  fi

  # Subordinate ids for THIS user (sandbox uid ranges + rootless podman). Most
  # distros pre-provision them for normal users.
  local f missing_sub=0
  for f in /etc/subuid /etc/subgid; do
    if grep -Eq "^($RUN_USER|$(id -u)):" "$f" 2>/dev/null; then
      ok "$(basename "$f"): range present for $RUN_USER"
    else
      fail "$(basename "$f"): no range for $RUN_USER"
      missing_sub=1
    fi
  done
  if [ "$missing_sub" = 1 ]; then
    warn "  run once as root:  sudo usermod --add-subuids ${SUBID_START}-$((SUBID_START+SUBID_COUNT-1)) --add-subgids ${SUBID_START}-$((SUBID_START+SUBID_COUNT-1)) $RUN_USER"
    PREFLIGHT_FATAL=1
  fi

  # inotify budget: can't be raised without root; xbind runs, bx doctor nags.
  local watches; watches=$(cat /proc/sys/fs/inotify/max_user_watches 2>/dev/null || echo 0)
  if [ "$watches" -lt 65536 ]; then
    warn "fs.inotify.max_user_watches=$watches is low — recommended (root): echo 'fs.inotify.max_user_watches=524288' | sudo tee /etc/sysctl.d/99-xbin.conf && sudo sysctl --system"
  fi

  fuse_conf_warn # /etc/fuse.conf is root's: user mode just points at what it lacks
}

# ---- Dependencies ---------------------------------------------------------
# path_go: the version of the `go` on PATH, its own: in a checkout, whose go.mod
# may ask for a newer one, it would fetch that and name it.
path_go() { GOTOOLCHAIN=local go env GOVERSION 2>/dev/null | sed 's/^go//'; }
go_ok() { # true if a `go` >= $GO_MIN is on PATH
  have go || return 1
  local v; v=$(path_go) || return 1
  [ -n "$v" ] || return 1
  printf '%s\n%s\n' "$GO_MIN" "$v" | sort -V -C
}
# older_go: the Go in $GO_PREFIX/go when it is older than this release's. Tiles
# are built with that one, for the unit's PATH has it before the base image's,
# and only a build from source brings it up to date: whoever put it there may
# want it as it is.
older_go() {
  local v; v=$(sed -n '1s/^go\([0-9.]*\).*/\1/p' "$GO_PREFIX/go/VERSION" 2>/dev/null) || true
  if [ -n "$v" ] && ! printf '%s\n%s\n' "$GO_MIN" "$v" | sort -V -C; then printf '%s' "$v"; fi
}
install_go() {
  go_ok && { ok "Go $(path_go) already satisfies >= $GO_MIN"; return; }
  local arch; arch=$(go_arch)
  info "installing Go ${GO_VERSION} to $GO_PREFIX/go"
  # beside the one that is there: a running xbind builds tiles with that until
  # the new one is whole, and a download that breaks off leaves it as it was
  rm -rf "$GO_PREFIX/go.new"
  mkdir -p "$GO_PREFIX/go.new"
  curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${arch}.tar.gz" | tar -C "$GO_PREFIX/go.new" --strip-components=1 -xzf - \
    || { rm -rf "$GO_PREFIX/go.new"; die "could not download Go ${GO_VERSION} from go.dev; $GO_PREFIX/go is as it was"; }
  rm -rf "$GO_PREFIX/go"
  mv "$GO_PREFIX/go.new" "$GO_PREFIX/go"
  export PATH="$GO_PREFIX/go/bin:$PATH"
  ok "Go $("$GO_PREFIX/go/bin/go" version | awk '{print $3}')"
}
ensure_engine() {
  if have podman; then ENGINE=podman
  elif have docker; then ENGINE=docker
  elif [ "$MODE" = system ]; then
    info "installing podman (build tool for the base rootfs)"
    pkg_install "$PODMAN_PKG" || die "could not install a container engine (podman/docker) — needed to build the rootfs"
    ENGINE=podman
  else
    die "no container engine — preflight should have caught this ($(pkg_install_hint "$PODMAN_PKG"))"
  fi
  ok "container build engine: $ENGINE"
  # Fail fast with a real diagnosis, not ten minutes in with apk noise: the
  # entire build step depends on containers having egress. (The alpine image
  # pulled here is the same one the build uses — nothing is wasted.)
  if container_egress_ok "$ENGINE"; then ok "container egress verified (alpine v$ALPINE_PIN index reachable from inside a container)"
  else die_container_egress; fi
}
install_deps() { # system mode only (user mode verified everything in preflight)
  if [ -n "$PKG" ]; then
    # shellcheck disable=SC2086
    pkg_install $UIDMAP_PKG $FUSE_PKG $RUN_PKGS || warn "some packages failed to install — continuing"
  else
    warn "no known package manager; assuming uidmap/fuse3/git are already present"
  fi
  have newuidmap && ok "newuidmap present" || warn "newuidmap still missing — full-range uid mapping (apt/sudo in sandboxes) will be degraded"
  if [ "$BUILD_FROM_SOURCE" = 1 ]; then
    have make || pkg_install make || warn "could not install make automatically"
    have make || die "make is required to build from source (install it and re-run)"
  fi
}

# ---- Fetch + build --------------------------------------------------------
SRC=
SRC_KIND=   # env | cwd | clone
resolve_source() { # read-only: decide where source comes from (for the plan)
  [ "$BUILD_FROM_SOURCE" = 1 ] || return 0
  if [ -n "$XBIN_SRC" ]; then SRC="$XBIN_SRC"; SRC_KIND='env'
  elif [ -f ./go.mod ] && grep -q 'module github.com/xbin-dev/xbin' ./go.mod 2>/dev/null; then SRC="$(pwd)"; SRC_KIND='cwd'
  else SRC="$BUILD_DIR/xbin"; SRC_KIND=clone; fi
}
fetch_source() {
  [ "$BUILD_FROM_SOURCE" = 1 ] || return 0
  if [ "$SRC_KIND" = clone ]; then
    if [ -d "$SRC/.git" ]; then git -C "$SRC" fetch --depth 1 origin "$REF" && git -C "$SRC" checkout -q FETCH_HEAD
    else mkdir -p "$BUILD_DIR"; git clone --depth 1 --branch "$REF" "$REPO_URL" "$SRC"; fi
  fi
  ok "source: $SRC"
}
build_artifacts() {
  [ "$BUILD_FROM_SOURCE" = 1 ] || { info "using prebuilt artifacts"; return 0; }
  export PATH="$GO_PREFIX/go/bin:$PATH"
  # Hermetic Go caches: provisioners (cloud-init, systemd-run) hand us an
  # environment WITHOUT HOME, and Go then refuses with "neither GOMODCACHE
  # nor GOPATH is set" — the exact failure that broke the first real-Mac
  # Lima install. Pin everything under the build dir; no invoker env needed.
  export HOME="${HOME:-$BUILD_DIR/home}"
  export GOPATH="$BUILD_DIR/go" GOMODCACHE="$BUILD_DIR/go/pkg/mod" GOCACHE="$BUILD_DIR/go-cache"
  mkdir -p "$HOME" "$GOPATH" "$GOCACHE"
  # Container builds fetch from registries and package mirrors — transient
  # CDN errors are common enough to deserve one automatic retry (make's file
  # targets resume where the failed attempt left off).
  retry 2 make -C "$SRC" build DOCKER="$ENGINE" \
    || die "build failed twice — see the output above (container-network trouble? skip building: re-run with --prebuilt-rootfs)"
  # VM sandboxes' pieces (D89): the guest kernel and QEMU (emulation without
  # KVM) builds take minutes on a small host — best effort, x86_64 only;
  # XBIN_BUILD_VM=0 skips them.
  if [ "${XBIN_BUILD_VM:-1}" = 1 ] && [ "$(uname -m)" = x86_64 ]; then
    make -C "$SRC" vm-assets DOCKER="$ENGINE" || warn "VM sandbox assets did not build — VM sandboxes will report unavailable (everything else is fine)"
  fi
  rm -rf "$BUILD_DIR/rootfs"
  retry 2 make -C "$SRC" rootfs DOCKER="$ENGINE" ROOTFS="$BUILD_DIR/rootfs" \
    || die "rootfs build failed twice — see the output above (container-network trouble? skip building: re-run with --prebuilt-rootfs)"
  XBIN_PREBUILT_BIN="$SRC/bin"
  XBIN_ROOTFS_DIR="$BUILD_DIR/rootfs"
  XBIN_SDK_SRC="$SRC/sdk"
  ok "build complete"
}

# retry N cmd… — run again after a pause on failure (transient CDN/registry
# errors during container builds). Returns the last attempt's status.
retry() {
  local n="$1" i=1; shift
  while ! "$@"; do
    [ "$i" -ge "$n" ] && return 1
    warn "attempt $i/$n failed — retrying in 15s"
    sleep 15
    i=$((i+1))
  done
}

# dl URL DEST — fetch a URL to a file (curl, wget fallback).
dl() {
  if have curl; then curl -fSL --retry 3 -o "$2" "$1"
  elif have wget; then wget -qO "$2" "$1"
  else die "need curl or wget to download prebuilt bundles"; fi
}
# dl_stdout URL — fetch a URL to stdout (for small text like the manifest).
dl_stdout() {
  if have curl; then curl -fsSL "$1"
  elif have wget; then wget -qO- "$1"
  else die "need curl or wget"; fi
}
# manifest_value ARCH KEY < manifest.json — pull the string KEY of the variant
# whose "arch" matches ARCH. Awk-only (no jq/python on the target): keys sit on
# their own lines after "arch", so track membership of the current variant.
manifest_value() {
  awk -v arch="$1" -v key="$2" '
    /"arch"[ ]*:/ { cur = ($0 ~ "\"" arch "\"") ? 1 : 0 }
    cur && $0 ~ "\"" key "\"[ ]*:" {
      v = $0; sub(/.*"[ ]*:[ ]*"/, "", v); sub(/".*/, "", v); print v; exit
    }'
}
# dl_head URL — reachability probe without downloading the body.
dl_head() {
  if have curl; then curl -fsIL -o /dev/null "$1"
  elif have wget; then wget -q --spider "$1"
  else return 1; fi
}
ensure_zstd() {
  have zstd && return 0
  if [ "$MODE" = system ]; then info "installing zstd (to unpack the bundle)"; pkg_install zstd || true; fi
  have zstd || die "zstd not found (needed to unpack the prebuilt bundle) — $(pkg_install_hint zstd)"
}

# ---- Prebuilt by default ---------------------------------------------------
# Building on the target was the original default, but it is the slowest and
# most fragile path: it drags Go, a container engine, and Alpine package
# fetches (inside build containers) onto every install — a VM with broken
# in-container DNS dies ten minutes and three apt transactions in. When the
# pinned release ships a bundle for this arch, prefer it; one small manifest
# fetch decides. Source build remains for: --build-from-source, untagged refs
# (master has no release assets), XBIN_SRC / repo-checkout runs (dev flow),
# unbundled arches, and probe failures (offline → the old behavior).
auto_select_prebuilt() {
  [ "$FORCE_SOURCE" = 1 ] && return 0
  [ "$BUILD_FROM_SOURCE" = 1 ] || return 0   # a flag/env already chose prebuilt
  [ -n "$XBIN_SRC" ] && return 0
  if [ -f ./go.mod ] && grep -q 'module github.com/xbin-dev/xbin' ./go.mod 2>/dev/null; then
    return 0 # running from a checkout — build what's here
  fi
  case "$REF" in v[0-9]*) ;; *) return 0 ;; esac
  local m
  if ! m=$(dl_stdout "$REPO_URL/releases/download/$REF/release-manifest.json" 2>/dev/null); then
    PREBUILT_PROBE_MISS="no prebuilt manifest published for $REF"
    return 0
  fi
  if [ -z "$(printf '%s' "$m" | manifest_value "$(go_arch)" sha256)" ]; then
    PREBUILT_PROBE_MISS="the $REF release has no prebuilt bundle for $(go_arch)"
    return 0
  fi
  PREBUILT_SPEC=default
  BUILD_FROM_SOURCE=0
  PREBUILT_AUTO=1
}

# ---- Remote build inputs (preflight + fail-fast probes) ---------------------
# The Alpine release our static-binary build containers use — keep in sync
# with hack/build-*.sh (hack/check-pins.sh guards the drift and the EOL date).
ALPINE_PIN=3.22
apk_arch() { case "$(uname -m)" in x86_64|amd64) echo x86_64 ;; *) echo aarch64 ;; esac; }
apkindex_url() { echo "https://dl-cdn.alpinelinux.org/alpine/v$ALPINE_PIN/main/$(apk_arch)/APKINDEX.tar.gz"; }

# container_egress_ok ENGINE — can a build container reach the Alpine mirror?
# The image pull exercises host networking; the wget exercises the container's
# own netns/DNS — the two failing DIFFERENTLY is the classic fresh-podman trap
# this probe exists to catch before a ten-minute build does.
container_egress_ok() {
  # --platform pins the native arch: a host that once cross-built (qemu) may
  # have a FOREIGN-arch alpine cached under the same tag, and running that
  # dies with "exec format error" instead of probing anything.
  "$1" run --rm --platform "linux/$(go_arch)" "docker.io/library/alpine:$ALPINE_PIN" \
    wget -q --spider -T 20 "$(apkindex_url)" >/dev/null 2>&1
}
die_container_egress() {
  fail "a build container cannot reach the Alpine package mirror"
  if dl_head "$(apkindex_url)"; then
    warn "  the HOST reaches it fine — in-container networking/DNS is broken (common on fresh"
    warn "  container-engine installs: try a reboot; check net.ipv4.ip_forward, firewall/nftables,"
    warn "  and /etc/resolv.conf handling for containers)"
  else
    warn "  the host cannot reach it either — mirror/CDN hiccup or restricted egress; retry later"
  fi
  die "container builds would fail exactly like this mid-install — fix the above, or skip building entirely: re-run with --prebuilt-rootfs"
}

# fetch_prebuilt: resolve PREBUILT_SPEC → download + sha256-verify + unpack a
# bundle, then point the install at bin/ rootfs/ sdk/ inside it (no build).
fetch_prebuilt() {
  local spec="$PREBUILT_SPEC" arch dest sha want out
  arch=$(go_arch)
  mkdir -p "$BUILD_DIR"
  dest="$BUILD_DIR/prebuilt"
  rm -rf "$dest"; mkdir -p "$dest"

  # A local already-unpacked bundle dir: use it as-is.
  if [ -d "$spec" ]; then
    [ -d "$spec/bin" ] && [ -d "$spec/rootfs" ] || die "$spec is not an unpacked bundle (need bin/ and rootfs/)"
    XBIN_PREBUILT_BIN="$spec/bin"; XBIN_ROOTFS_DIR="$spec/rootfs"; XBIN_SDK_SRC="$spec/sdk"
    ok "prebuilt bundle: $spec (local, no download)"
    return 0
  fi

  out="$dest/bundle.tar.zst"
  case "$spec" in
    default|*.json)
      local murl base file
      if [ "$spec" = default ]; then
        case "$REF" in
          v[0-9]*) ;;
          *) die "--prebuilt-rootfs needs a tagged release (REF is '$REF'). Pin one: XBIN_VERSION=vX.Y.Z … (via xbin.dev/install.sh), or pass a manifest URL: --prebuilt-rootfs=<url>/release-manifest.json" ;;
        esac
        murl="$REPO_URL/releases/download/$REF/release-manifest.json"
      else
        murl="$spec"
      fi
      base="${murl%/*}"
      info "fetching prebuilt manifest: $murl"
      case "$murl" in
        /*|./*|../*) [ -f "$murl" ] || die "manifest not found: $murl"; cp "$murl" "$dest/manifest.json" ;;
        *) dl_stdout "$murl" > "$dest/manifest.json" || die "could not fetch manifest: $murl"; ;;
      esac
      file=$(manifest_value "$arch" file < "$dest/manifest.json")
      want=$(manifest_value "$arch" sha256 < "$dest/manifest.json")
      [ -n "$file" ] || die "no prebuilt variant for arch '$arch' in $murl — build from source (drop --prebuilt-rootfs) or pass a bundle URL"
      case "$base" in
        /*|.*) [ -f "$base/$file" ] || die "bundle not found beside manifest: $base/$file"; cp "$base/$file" "$out" ;;
        *) info "downloading bundle: $base/$file"; dl "$base/$file" "$out" ;;
      esac
      ;;
    *.tar.zst|*.tar.gz|*.tar.xz|*.tgz)
      case "$spec" in
        /*|./*|../*) [ -f "$spec" ] || die "bundle not found: $spec"; cp "$spec" "$out" ;;
        *) info "downloading bundle: $spec"; dl "$spec" "$out" ;;
      esac
      warn "direct bundle (no manifest) — checksum not verified; trusting $spec" ;;
    *) die "unrecognized --prebuilt-rootfs spec: $spec (expected a .json manifest, a .tar.* bundle, or a local dir)" ;;
  esac

  if [ -n "${want:-}" ]; then
    sha=$( (sha256sum "$out" 2>/dev/null || shasum -a 256 "$out") | awk '{print $1}')
    [ "$sha" = "$want" ] || die "checksum mismatch for the prebuilt bundle (got $sha, want $want) — refusing to install"
    ok "bundle sha256 verified"
  fi

  ensure_zstd
  info "unpacking bundle → $dest"
  ( cd "$dest" && zstd -dc "$out" | tar -xf - ) || die "could not unpack the bundle"
  rm -f "$out"
  [ -d "$dest/bin" ] && [ -d "$dest/rootfs" ] || die "bundle is missing bin/ or rootfs/"
  XBIN_PREBUILT_BIN="$dest/bin"; XBIN_ROOTFS_DIR="$dest/rootfs"; XBIN_SDK_SRC="$dest/sdk"

  # Sanity: the shipped xbind must execute on this host (catches an arch
  # mismatch or a corrupt bundle before we wire up a service around it).
  "$XBIN_PREBUILT_BIN/xbind" version >/dev/null 2>&1 \
    || die "prebuilt xbind does not run on this machine (arch mismatch or corrupt bundle) — build from source instead"
  ok "prebuilt bundle ready ($arch, base $(cat "$dest/rootfs/etc/xbin-base-version" 2>/dev/null || echo '?'))"
}

# ---- System setup ---------------------------------------------------------
create_user() { # system mode
  if id "$XBIN_USER" >/dev/null 2>&1; then ok "user $XBIN_USER exists"
  else
    useradd --system --create-home --home-dir "$PREFIX" --shell /bin/bash "$XBIN_USER"
    ok "created $XBIN_USER"
  fi
  install -d -m 0755 -o "$XBIN_USER" -g "$XBIN_USER" "$PREFIX"
}
setup_subids() { # system mode (user mode: verified in preflight)
  local f
  for f in /etc/subuid /etc/subgid; do
    touch "$f"
    if grep -q "^$XBIN_USER:" "$f"; then ok "$(basename "$f"): $XBIN_USER range present"
    else printf '%s:%s:%s\n' "$XBIN_USER" "$SUBID_START" "$SUBID_COUNT" >>"$f"; ok "$(basename "$f"): delegated $SUBID_START+$SUBID_COUNT to $XBIN_USER"; fi
  done
}
setup_kernel() { # system mode
  modprobe fuse 2>/dev/null || true; modprobe tun 2>/dev/null || true
  install -d /etc/modules-load.d /etc/sysctl.d # openSUSE's systemd brings no modules-load.d
  printf 'fuse\ntun\n' >/etc/modules-load.d/xbin.conf
  # Big workspaces exhaust the default inotify budget; bx doctor checks this.
  printf 'fs.inotify.max_user_watches=524288\n' >/etc/sysctl.d/99-xbin.conf
  # Ubuntu 23.10+/24.04 gate unprivileged user namespaces behind an AppArmor
  # knob (kernel.apparmor_restrict_unprivileged_userns=1). With it on, even a
  # correctly-subuid'd user can't create a userns and NO sandbox comes up. This
  # host is dedicated to running sandboxed workspaces, so lift the restriction.
  local userns_lifted=
  if [ -e /proc/sys/kernel/apparmor_restrict_unprivileged_userns ]; then
    printf 'kernel.apparmor_restrict_unprivileged_userns=0\n' >>/etc/sysctl.d/99-xbin.conf
    userns_lifted=1
  fi
  sysctl -q -p /etc/sysctl.d/99-xbin.conf 2>/dev/null || true
  if [ -n "$userns_lifted" ]; then
    ok "fuse+tun autoload persisted; inotify raised; AppArmor userns restriction lifted"
  else
    ok "fuse+tun autoload persisted; inotify watches raised"
  fi
}
# BEGIN fuse.conf (hack/dev-setup.sh takes what is between these two lines)
# What fusermount3, which mounts for users that aren't root, reads in
# /etc/fuse.conf at every mount (nothing needs a restart):
#   user_allow_other  a container tile's store mounts with -allow_other (docs/resources.md)
#   mount_max         how many FUSE mounts there may be on the server, everybody's
#                     counted, before it refuses one: 1000 where the file doesn't say
# Each encrypted volume of a tile is a FUSE mount, so at 1000 no further tile
# with files starts. A volume's process takes some 4 MB, so 20000 end with the
# server's memory, not here; the kernel's own end is at 100000 mounts of any kind.
FUSE_CONF=/etc/fuse.conf
if [ "${PKG:-}" = zypper ]; then FUSE_CONF=/etc/fuse3.conf; fi # openSUSE's fusermount3 reads a file of its own
FUSE_MOUNT_MAX=20000

# fuse_mount_max: the limit the file sets, its last "mount_max = N": 1000
# without one, -1 is none at all.
fuse_mount_max() {
  local n
  n=$(sed -n 's/^[[:space:]]*mount_max[[:space:]]*=[[:space:]]*\(-\{0,1\}[0-9][0-9]*\).*/\1/p' "$FUSE_CONF" 2>/dev/null | tail -n 1) || true
  printf '%s' "${n:-1000}"
}
# fuse_conf_lacks: what to append to the file so that it has both, as printf
# takes it; nothing when it has them. The last mount_max counts, so a lower one
# further up can stay, as every other line does. fusermount3 doesn't read a last
# line that doesn't end: it is ended first.
fuse_conf_lacks() {
  local n; n=$(fuse_mount_max)
  [ -z "$(tail -c 1 "$FUSE_CONF" 2>/dev/null)" ] || printf '\\n'
  if [ "$n" != -1 ] && [ "$n" -lt "$FUSE_MOUNT_MAX" ]; then printf 'mount_max = %s\\n' "$FUSE_MOUNT_MAX"; fi
  grep -q '^user_allow_other$' "$FUSE_CONF" 2>/dev/null || printf 'user_allow_other\\n'
}
# fuse_conf_warn: the command for root, where the installer can't do it (a user
# install, a file nobody can write).
fuse_conf_warn() {
  local add; add=$(fuse_conf_lacks)
  [ -n "$add" ] || return 0
  warn "$FUSE_CONF allows $(fuse_mount_max) FUSE mounts on this machine, and each encrypted volume of a tile is one; container tiles (cap:containers) need user_allow_other in it. Run once as root:"
  warn "  printf '$add' | sudo tee -a $FUSE_CONF"
}
# setup_fuse_conf appends it. A file that can't be written (a read-only /etc) is
# never why an install or an upgrade stops.
setup_fuse_conf() { # system mode, fresh installs and upgrades alike
  local add; add=$(fuse_conf_lacks)
  if { { [ -e "$FUSE_CONF" ] || install -m 0644 /dev/null "$FUSE_CONF"; } && printf '%b' "$add" >>"$FUSE_CONF"; } 2>/dev/null; then
    ok "$FUSE_CONF: mount_max = $(fuse_mount_max), user_allow_other"
  else
    fuse_conf_warn
  fi
}
# END fuse.conf
kvm_modprobe() { # load the CPU's KVM module (no-op without VT-x/AMD-V)
  if grep -qw vmx /proc/cpuinfo 2>/dev/null; then modprobe kvm_intel 2>/dev/null || true
  elif grep -qw svm /proc/cpuinfo 2>/dev/null; then modprobe kvm_amd 2>/dev/null || true; fi
}
setup_kvm() { # system mode, fresh installs and upgrades alike
  kvm_modprobe
  local mod=
  if grep -qw vmx /proc/cpuinfo 2>/dev/null; then mod=kvm_intel; elif grep -qw svm /proc/cpuinfo 2>/dev/null; then mod=kvm_amd; fi
  if [ -n "$mod" ] && ! grep -qx "$mod" /etc/modules-load.d/xbin.conf 2>/dev/null; then
    install -d /etc/modules-load.d && printf '%s\n' "$mod" >>/etc/modules-load.d/xbin.conf
  fi
  # Group, not a unit SupplementaryGroups=: that fails the unit where the
  # group doesn't exist, and systemd applies the user's groups for User=.
  if getent group kvm >/dev/null 2>&1; then
    if id -nG "$XBIN_USER" | tr ' ' '\n' | grep -qx kvm; then ok "$XBIN_USER is in the kvm group (VM sandboxes)"
    else usermod -aG kvm "$XBIN_USER" && ok "added $XBIN_USER to the kvm group (VM sandboxes)"; fi
  else
    warn "no kvm group on this host — VM sandboxes need /dev/kvm readable+writable by $XBIN_USER"
  fi
}

# ---- AppArmor: encrypted-resource mounts under the workspace (D110) ---------
# Encrypted resources are gocryptfs mounts at <workspace>/.xbin/resenc/<scope>/
# <name>/ (internal/resenc), and gocryptfs mounts through the setuid
# fusermount3. Ubuntu's AppArmor profile for fusermount3 (seen on 26.04)
# allows FUSE mount points only under home dirs, /mnt, /media, /tmp and
# /run/user/<uid>: under /opt/xbin every such mount fails "Permission denied"
# and the tiles using those resources are held forever. The profile includes
# local/fusermount3, and the installer owns one marked block there. That is
# the only host-side FUSE mount xbind makes: sandbox roots (fuse-overlayfs)
# mount inside the sandbox's own user namespace, and a VM's files are served
# over vsock — neither goes through fusermount3.
AA_PROFILE=/etc/apparmor.d/fusermount3
AA_LOCAL=/etc/apparmor.d/local/fusermount3
AA_BEGIN='# BEGIN xbin (install.sh)'
AA_END='# END xbin'
AA_STATE='' AA_DIR='' AA_COVERED=0

aa_enabled() { [ "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" = Y ]; }

# aa_path_escape PATH — PATH spelled for an AppArmor quoted path: its glob,
# variable and quote characters backslash-escaped. Fails on control
# characters, which have no safe spelling.
aa_path_escape() {
  case "$1" in *[[:cntrl:]]*) return 1 ;; esac
  printf '%s' "$1" | sed 's/[][\\"*?{}^@]/\\&/g'
}

# aa_fuse_block DIR — the marked block letting fusermount3 mount (and
# unmount) FUSE filesystems anywhere under DIR. The rules mirror the stock
# profile's own, flags included (gocryptfs mounts rw,nosuid,nodev).
aa_fuse_block() {
  local e; e=$(aa_path_escape "$1") || return 1
  printf '%s\n' \
    "$AA_BEGIN — encrypted resources (gocryptfs) under the workspace" \
    "mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> \"$e/**/\"," \
    "umount \"$e/**/\"," \
    "$AA_END"
}

# aa_block_of FILE — the xbin block(s) now in FILE, markers included.
aa_block_of() {
  [ -f "$1" ] || return 0
  awk -v b="$AA_BEGIN" -v e="$AA_END" '
    index($0, b) == 1 { on = 1 }
    on { print }
    on && index($0, e) == 1 { on = 0 }' "$1"
}

# aa_markers_ok FILE — every BEGIN has its END, nothing nested. A hand-edited
# file that breaks this is left alone: replacing would eat the admin's lines.
aa_markers_ok() {
  [ -f "$1" ] || return 0
  awk -v b="$AA_BEGIN" -v e="$AA_END" '
    index($0, b) == 1 { if (on) bad = 1; on = 1; next }
    index($0, e) == 1 { if (!on) bad = 1; on = 0 }
    END { exit (bad || on) ? 1 : 0 }' "$1"
}

# aa_replace_block FILE BLOCKFILE — FILE's text (FILE may be missing) with
# every xbin block dropped and BLOCKFILE's lines where the first one was, or
# appended; an empty BLOCKFILE only removes. Every other line is kept.
aa_replace_block() {
  local src="$1"; [ -f "$src" ] || src=/dev/null
  awk -v b="$AA_BEGIN" -v e="$AA_END" -v blk="$2" '
    function emit(  l) { while ((getline l < blk) > 0) print l; close(blk); done = 1 }
    index($0, b) == 1 { if (!done) emit(); skip = 1; next }
    skip { if (index($0, e) == 1) skip = 0; next }
    { print }
    END { if (!done) emit() }' "$src"
}

# aa_fuse_covered DIR — the stock profile already allows FUSE mounts under
# DIR (a workspace under a home dir, /mnt, /media or /tmp) — checked against
# the profile's own rules, not assumed.
aa_fuse_covered() {
  local g
  case "$1" in
    /home/*/*|/root/*) g='@{HOME}/' ;;
    /mnt/*) g='/mnt/' ;;
    /media/*) g='/media/' ;;
    /tmp/*) g='/tmp/' ;;
    *) return 1 ;;
  esac
  grep -qF -- "-> $g" "$AA_PROFILE" && grep -qF -- "umount $g" "$AA_PROFILE"
}

# aa_fuse_plan — read-only: what this host needs for $WORKSPACE. Sets AA_DIR
# (the resenc dir), AA_COVERED and AA_STATE:
#   skip       AppArmor off, or no fusermount3 profile: nothing to do
#   noinclude  the profile has no local/fusermount3 include
#   badpath    the workspace path can't be spelled as an AppArmor rule
#   badmarks   the local file's xbin markers are unbalanced (hand-edited)
#   current    the local file already says exactly what it should
#   write      the block must be written — or removed, when the stock profile
#              covers the workspace already (AA_COVERED=1)
aa_fuse_plan() {
  AA_STATE=skip AA_COVERED=0 AA_DIR=''
  aa_enabled && [ -f "$AA_PROFILE" ] || return 0
  AA_DIR="$(realpath -m -- "$WORKSPACE" 2>/dev/null || printf '%s' "$WORKSPACE")/.xbin/resenc"
  if ! grep -Eq '^[[:space:]]*#?include([[:space:]]+if[[:space:]]+exists)?[[:space:]]*<local/fusermount3>' "$AA_PROFILE"; then
    AA_STATE=noinclude; return 0
  fi
  local want=''
  if aa_fuse_covered "$AA_DIR"; then AA_COVERED=1
  elif ! want=$(aa_fuse_block "$AA_DIR"); then AA_STATE=badpath; return 0; fi
  if ! aa_markers_ok "$AA_LOCAL"; then AA_STATE=badmarks; return 0; fi
  if [ "$(aa_block_of "$AA_LOCAL")" = "$want" ]; then AA_STATE='current'; else AA_STATE='write'; fi
}

# aa_fuse_manual — the fix by hand, for whatever the installer won't write
# itself (a user install, a profile without the include, a hand-edited file).
# Printed flush-left, so a pasted heredoc still ends at its EOF.
aa_fuse_manual() {
  local blk; blk=$(aa_fuse_block "$AA_DIR") || return 0
  case "$AA_STATE" in
    noinclude) warn "  add the two rules below inside the profile in $AA_PROFILE (before its closing brace), then: sudo apparmor_parser -r $AA_PROFILE" ;;
    badmarks)  warn "  make the xbin block in $AA_LOCAL read as below (one BEGIN, one END), then: sudo apparmor_parser -r $AA_PROFILE" ;;
    *)
      warn "  run once as root (drop an older '$AA_BEGIN' block from $AA_LOCAL first, if there is one):"
      printf '\n%s\n%s\n%s\n%s\n\n' "sudo tee -a $AA_LOCAL >/dev/null <<'EOF'" "$blk" "EOF" "sudo apparmor_parser -r $AA_PROFILE"
      return 0 ;;
  esac
  printf '\n%s\n\n' "$blk"
}

# aa_fuse_warn — the preflight warning (and, as a plan step, the run-time
# one) for a host where encrypted resources would not mount.
aa_fuse_warn() {
  case "$AA_STATE" in
    write)     warn "AppArmor's fusermount3 profile allows FUSE mounts only under home dirs, /mnt, /media and /tmp — encrypted resources (gocryptfs) under $AA_DIR won't mount until root allows it:" ;;
    noinclude) warn "AppArmor confines fusermount3, and $AA_PROFILE has no 'include if exists <local/fusermount3>' — encrypted resources (gocryptfs) under $AA_DIR won't mount until you allow it:" ;;
    badmarks)  warn "AppArmor: encrypted resources (gocryptfs) under $AA_DIR need the xbin block in $AA_LOCAL, whose markers look hand-edited:" ;;
    badpath)   warn "AppArmor confines fusermount3, and the workspace path has characters an AppArmor rule can't spell — encrypted resources under $AA_DIR won't mount; move the workspace to a plain path"; return 0 ;;
    *) return 0 ;;
  esac
  aa_fuse_manual
}

setup_apparmor_fuse() { # system mode, fresh installs and upgrades alike
  aa_fuse_plan # again: the plan may have been built without root
  case "$AA_STATE" in
    current) ok "AppArmor: fusermount3 may mount encrypted resources under $AA_DIR"; return 0 ;;
    write) ;;
    *) aa_fuse_warn; return 0 ;;
  esac
  if ! have apparmor_parser; then
    warn "apparmor_parser not found — can't reload AppArmor's fusermount3 profile"; aa_fuse_warn; return 0
  fi
  local blk new err old=''
  blk=$(mktemp); new=$(mktemp); err=$(mktemp)
  [ "$AA_COVERED" = 1 ] || aa_fuse_block "$AA_DIR" >"$blk"
  aa_replace_block "$AA_LOCAL" "$blk" >"$new"
  if [ -f "$AA_LOCAL" ]; then old=$(mktemp); cp -p "$AA_LOCAL" "$old"; fi
  install -d -m 0755 "$(dirname "$AA_LOCAL")"
  install -m 0644 "$new" "$AA_LOCAL"
  # -W refreshes the boot cache too (it would be rebuilt anyway: the local
  # file is newer than it).
  if apparmor_parser -r -W "$AA_PROFILE" 2>"$err"; then
    if [ "$AA_COVERED" = 1 ]; then ok "AppArmor: dropped the xbin block from $AA_LOCAL — the stock fusermount3 profile already allows $AA_DIR"
    else ok "AppArmor: fusermount3 may mount encrypted resources under $AA_DIR ($AA_LOCAL; profile reloaded)"; fi
  else
    # Never leave a local file that breaks the profile at the next boot.
    if [ -n "$old" ]; then cp -p "$old" "$AA_LOCAL"; else rm -f "$AA_LOCAL"; fi
    apparmor_parser -r "$AA_PROFILE" >/dev/null 2>&1 || true
    warn "apparmor_parser refused the new rule ($(tr '\n' ' ' <"$err")) — $AA_LOCAL restored; encrypted resources under $AA_DIR won't mount"
    aa_fuse_manual
  fi
  rm -f "$blk" "$new" "$err" ${old:+"$old"}
}

test_userns() {
  local ok_ns=0
  if [ "$MODE" = system ]; then
    runuser -u "$XBIN_USER" -- unshare -Ur true 2>/dev/null && ok_ns=1
  else
    unshare -Ur true 2>/dev/null && ok_ns=1
  fi
  if [ "$ok_ns" = 1 ]; then
    ok "user namespaces work for $XBIN_USER"
  else
    fail "could not create a user namespace as $XBIN_USER"
    warn "  sandboxing will not come up. Common causes:"
    warn "    kernel.apparmor_restrict_unprivileged_userns=1 (Ubuntu 23.10+)"
    warn "    kernel.unprivileged_userns_clone=0, or AppArmor/seccomp policy blocking unshare"
  fi
}
# stop_running stops a running xbind for an upgrade: SIGTERM to xbind
# first and alone, which ends its tiles, sessions and volumes in order, and
# a wait for it — also for an install whose unit still sends the stop
# signal to every process at once (KillMode=control-group, before D274) —
# then the unit's own stop for whatever is left.
stop_running() {
  sc is-active --quiet xbin 2>/dev/null || return 0
  info "stopping running xbin for upgrade"
  if sc kill --kill-who=main --signal=SIGTERM xbin 2>/dev/null; then
    local i=0 pid
    while [ "$i" -lt 90 ]; do
      pid=$(sc show -p MainPID --value xbin 2>/dev/null) || break
      [ -n "$pid" ] && [ "$pid" != 0 ] || break
      sleep 1; i=$((i+1))
    done
  fi
  sc stop xbin
}
# own_tree <dir>: in system mode, hand a tree this run just wrote to xbind's
# user (user mode writes everything as the user it runs as). Only such a
# tree, never $PREFIX as a whole: by default the workspace is inside it, and
# a walk of it is one metadata write per file (millions, on a network
# filesystem) that also sets every file a sandbox's own users hold — a
# database's directory in a terminal's layer, owned by a sub-uid — to
# xbind's user and drops its setuid and setgid bits. The rootfs is such a
# tree and stays one: its walk is what leaves the install without a
# setuid-root file (D182).
own_tree() { [ "$MODE" != system ] || chown -R "$XBIN_USER:$XBIN_USER" "$1"; }
install_files() {
  stop_running
  install -d -m 0755 "$PREFIX" "$PREFIX/bin"
  local b; for b in xbind bx fuse-overlayfs gocryptfs; do
    [ -f "$XBIN_PREBUILT_BIN/$b" ] || die "missing artifact: $XBIN_PREBUILT_BIN/$b"
    install -m 0755 "$XBIN_PREBUILT_BIN/$b" "$PREFIX/bin/$b"
  done
  # VM sandboxes' pieces (D89) — optional: a bundle without them (arm64, an
  # older release) just has no VM sandboxes. Firecracker runs them on KVM;
  # QEMU (+ its boot blobs and vsock backend) emulates them without KVM.
  local vm_missing=
  for b in xbin-vmagent firecracker vmlinux mkfs.erofs qemu-system-x86_64 qemu-bios-microvm.bin qemu-pvh.bin vhost-device-vsock; do
    if [ -f "$XBIN_PREBUILT_BIN/$b" ]; then
      case "$b" in *.bin) install -m 0644 "$XBIN_PREBUILT_BIN/$b" "$PREFIX/bin/$b" ;; *) install -m 0755 "$XBIN_PREBUILT_BIN/$b" "$PREFIX/bin/$b" ;; esac
    else vm_missing="$vm_missing $b"; fi
  done
  [ -z "$vm_missing" ] || warn "this bundle has no$vm_missing — VM sandboxes may report unavailable"
  # The sealed components' backends (bin/sealed/<name>-<digest>, D227): the
  # release's own builds, replaced whole so no other release's remain. A
  # bundle from before sealed components has none.
  rm -rf "$PREFIX/bin/sealed.new"
  install -d -m 0755 "$PREFIX/bin/sealed.new"
  if [ -d "$XBIN_PREBUILT_BIN/sealed" ]; then
    for b in "$XBIN_PREBUILT_BIN/sealed"/*; do
      # (sealed.json is the manifest of their hashes: xbind runs only a file it lists)
      [ -f "$b" ] && install -m 0755 "$b" "$PREFIX/bin/sealed.new/$(basename "$b")"
    done
  fi
  rm -rf "$PREFIX/bin/sealed"; mv "$PREFIX/bin/sealed.new" "$PREFIX/bin/sealed"
  info "installing base rootfs (this copies a few GB)"
  rm -rf "$PREFIX/rootfs.new"
  cp -a "$XBIN_ROOTFS_DIR" "$PREFIX/rootfs.new"
  own_tree "$PREFIX/rootfs.new" # before it is in place: a base at its name is always xbind's
  # Preserve the current base as rootfs-<version> when the version changes, so
  # terminals still pinned to it keep resolving — xbind refuses to stack a
  # terminal's overlay on a different base (plans/component-env.md). Unreferenced
  # preserved bases are GC'd by xbind once every terminal has upgraded.
  if [ -d "$PREFIX/rootfs" ]; then
    oldver=$(cat "$PREFIX/rootfs/etc/xbin-base-version" 2>/dev/null || echo v0)
    newver=$(cat "$PREFIX/rootfs.new/etc/xbin-base-version" 2>/dev/null || echo v0)
    if [ "$oldver" != "$newver" ] && [ ! -e "$PREFIX/rootfs-$oldver" ]; then
      info "preserving old base image as rootfs-$oldver (for terminals not yet upgraded)"
      mv "$PREFIX/rootfs" "$PREFIX/rootfs-$oldver"
    else
      rm -rf "$PREFIX/rootfs"
    fi
  fi
  mv "$PREFIX/rootfs.new" "$PREFIX/rootfs"
  # The Go SDK source: xbind's generated go.work resolves
  # github.com/xbin-dev/xbin/sdk here (deps.SDKPath → $PREFIX/sdk), and
  # terminals get it as a read-only bind so `go build` works offline.
  if [ -n "${XBIN_SDK_SRC:-}" ] && [ -d "$XBIN_SDK_SRC" ]; then
    rm -rf "$PREFIX/sdk.new"
    cp -a "$XBIN_SDK_SRC" "$PREFIX/sdk.new"
    own_tree "$PREFIX/sdk.new"
    rm -rf "$PREFIX/sdk"; mv "$PREFIX/sdk.new" "$PREFIX/sdk"
  elif [ ! -d "$PREFIX/sdk" ]; then
    warn "no SDK source staged — Go component builds will try the network for the sdk module"
  fi
  local ws_made=0; [ -d "$WORKSPACE" ] || ws_made=1
  install -d -m 0755 "$WORKSPACE"
  mkdir -p "$(dirname "$BX_LINK")"
  ln -sf "$PREFIX/bin/bx" "$BX_LINK"
  own_tree "$PREFIX/bin"
  if [ "$MODE" = user ]; then
    case ":$PATH:" in *":$(dirname "$BX_LINK"):"*) ;; *) warn "$(dirname "$BX_LINK") is not on your PATH — add it to use bx" ;; esac
  else
    # The two directories themselves, never what is in them (own_tree): the
    # prefix is xbind's home, and the workspace's directory is xbind's where
    # this run made it or it is inside the prefix, as every install left it.
    chown "$XBIN_USER:$XBIN_USER" "$PREFIX"
    case "$ws_made:$WORKSPACE/" in
      1:*|0:"$PREFIX"/*) chown "$XBIN_USER:$XBIN_USER" "$WORKSPACE" ;;
    esac
  fi
  ok "binaries in $PREFIX/bin, rootfs in $PREFIX/rootfs, sdk in $PREFIX/sdk, workspace $WORKSPACE"
}

# ---- VM sandboxes on by default (D110) ---------------------------------------
# xbind keeps VM sandboxes off until an admin writes the workspace's policy
# (internal/vm/policy.go). An installed workspace whose policy was never
# written gets one here, on fresh installs and upgrades alike: terminals on
# (each terminal still opts in with its VM toggle), backends and tile
# sandboxes (the VMs a manager tile runs, D120) on only when KVM is usable —
# an emulated VM is several times slower, too slow to be what a manifest's
# "vm" or a manager's VM sandbox silently gets. An existing file is an
# admin's choice ("off" included) and is never touched; one written before
# tile sandboxes has no "tiles", which xbind reads as following "backends"
# (the same KVM rule). Sizes stay unset (= xbind's defaults). xbind reads the file on first
# use, and every run that writes it has stopped xbind (install_files) and
# starts it again (start_service).
vm_policy_file() { printf '%s/.xbin/vm/policy.json' "$WORKSPACE"; }
vm_have() { local f; for f in "$@"; do [ -f "$PREFIX/bin/$f" ] || return 1; done; }
# vm_kvm_ok: Firecracker would run here — /dev/kvm opens read-write for
# xbind's user, as internal/vm opens it (the kvm group setup_kvm just added
# counts: runuser re-reads it). An open, not `test -r/-w`: Ubuntu 26.04's
# test binary (uutils) ignores supplementary groups.
vm_kvm_ok() {
  vm_have firecracker && [ -e /dev/kvm ] || return 1
  if [ "$MODE" = system ]; then runuser -u "$XBIN_USER" -- sh -c ': <>/dev/kvm' 2>/dev/null
  else { : <>/dev/kvm; } 2>/dev/null; fi
}
vm_emulation_ok() { vm_have qemu-system-x86_64 qemu-bios-microvm.bin qemu-pvh.bin vhost-device-vsock; }
# vm_policy_json BACKENDS TILES — the policy the installer writes.
vm_policy_json() { printf '{\n  "terminals": true,\n  "backends": %s,\n  "tiles": %s\n}\n' "$1" "$2"; }

setup_vm_policy() { # fresh installs and upgrades alike
  local f; f=$(vm_policy_file)
  if [ -e "$f" ]; then ok "VM sandbox policy already set ($f) — never rewritten"; return 0; fi
  if ! vm_have xbin-vmagent vmlinux mkfs.erofs || ! { vm_kvm_ok || vm_emulation_ok; }; then
    warn "this install has no VM sandbox pieces — VM sandboxes stay off (no policy written; a later upgrade that ships them turns them on)"
    return 0
  fi
  local kvm=false d
  vm_kvm_ok && kvm=true
  for d in "$WORKSPACE/.xbin" "$WORKSPACE/.xbin/vm"; do
    [ -d "$d" ] && continue
    if [ "$MODE" = system ]; then install -d -m 0755 -o "$XBIN_USER" -g "$XBIN_USER" "$d"; else install -d -m 0755 "$d"; fi
  done
  vm_policy_json "$kvm" "$kvm" >"$f.tmp" # backends and tile sandboxes: KVM only
  chmod 0644 "$f.tmp"
  if [ "$MODE" = system ]; then chown "$XBIN_USER:$XBIN_USER" "$f.tmp"; fi
  mv "$f.tmp" "$f"
  if [ "$kvm" = true ]; then
    ok "VM sandboxes on for terminals, backends and tile sandboxes (KVM) — $f; an admin changes it in the admin console or PUT /api/xbin/vm/policy"
  else
    ok "VM sandboxes on for terminals only: no usable KVM, so they'd run emulated (several times slower); backends and tile sandboxes stay off until an admin turns them on — $f"
  fi
}

configure_vault() {
  install -d -m 0700 "$(dirname "$ENV_FILE")"
  local mode="${XBIN_VAULT_MODE:-}"
  if [ -z "$mode" ] && [ "$ASSUME_YES" != 1 ] && have_tty; then
    { echo "  1) auto-unseal — store a passphrase in $ENV_FILE (hands-off restarts)"
      echo "  2) manual unseal — store nothing; an admin unseals after each boot (stronger)"; } >"$TTY"
    mode=$(ask "  choose [1/2] (default 2): " 2)
  fi
  case "${mode:-2}" in
    1|auto)
      local pass="${XBIN_VAULT_PASSPHRASE:-}"
      [ -z "$pass" ] && have_tty && pass=$(ask_secret "  vault passphrase: ")
      if [ -n "$pass" ]; then
        ( umask 077; printf 'XBIN_VAULT_PASSPHRASE=%s\n' "$pass" >"$ENV_FILE" )
        chmod 600 "$ENV_FILE"
        ok "auto-unseal configured ($ENV_FILE, mode 600)"
      else warn "no passphrase — using manual unseal"; rm -f "$ENV_FILE"; fi ;;
    *) rm -f "$ENV_FILE"; ok "manual unseal — run 'bx vault unseal' or use the admin console after first login" ;;
  esac
}
install_unit() {
  local tmp
  tmp=$(mktemp)
  mkdir -p "$(dirname "$UNIT_PATH")"
  {
    cat <<UNIT
# xbin workspace daemon — generated by deploy/install.sh ($MODE mode). See README.
# Do NOT add namespace/filesystem hardening (PrivateUsers, RestrictNamespaces,
# ProtectSystem=strict, NoNewPrivileges=yes, ...) — xbind builds rootless
# sandboxes itself and those directives break it.
[Unit]
Description=xbin self-modifying workspace daemon
Documentation=https://github.com/xbin-dev/xbin
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
UNIT
    if [ "$MODE" = system ]; then
      cat <<UNIT
User=$XBIN_USER
Group=$XBIN_USER
Environment=HOME=$PREFIX
UNIT
    fi
    cat <<UNIT
WorkingDirectory=$PREFIX
Environment=PATH=$PREFIX/bin:$GO_PREFIX/go/bin:$PREFIX/rootfs/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
Environment=XBIN_ROOTFS=$PREFIX/rootfs
Environment=XBIN_HARNESS_DIR=$PREFIX/harnesses
Environment=XBIN_FUSE_OVERLAYFS=$PREFIX/bin/fuse-overlayfs
Environment=XBIN_GOCRYPTFS=$PREFIX/bin/gocryptfs
Environment=XBIN_SDK_PATH=$PREFIX/sdk
EnvironmentFile=-$ENV_FILE
ExecStart=$PREFIX/bin/xbind --isolate --rootfs $PREFIX/rootfs --workspace $WORKSPACE --listen $LISTEN
Restart=on-failure
# A workspace spawns sandboxed children (tiles, rootless podman) in a delegated
# cgroup subtree; give it time to drain before the new instance attaches, or the
# immediate restart can fail with 219/CGROUP ("cgroup busy") and flap.
RestartSec=15
# A stop sends SIGTERM to xbind alone: it ends its tiles, sandboxes,
# terminals and volumes in order; then SIGKILL to what is left (D274).
KillMode=mixed
TimeoutStopSec=90
# tmpfs run dir for IPC sockets — bind-mounted RW into sandboxes, so it must be
# tmpfs not host disk (plans/isolation.md).
RuntimeDirectory=xbin
RuntimeDirectoryMode=0700
Delegate=yes
LimitNOFILE=1048576
TasksMax=infinity
OOMPolicy=continue

[Install]
UNIT
    if [ "$MODE" = system ]; then echo "WantedBy=multi-user.target"; else echo "WantedBy=default.target"; fi
  } >"$tmp"
  if [ -f "$UNIT_PATH" ] && ! cmp -s "$tmp" "$UNIT_PATH"; then
    cp -a "$UNIT_PATH" "$UNIT_PATH.bak"
    info "previous unit differed — saved to $UNIT_PATH.bak"
  fi
  mv "$tmp" "$UNIT_PATH"; chmod 644 "$UNIT_PATH"
  selinux_relabel
  sc daemon-reload
  ok "unit written to $UNIT_PATH"
  local old; old=$(older_go)
  [ -z "$old" ] || warn "tiles are built with the Go $old in $GO_PREFIX/go, as before; its library has known holes that this release's $GO_MIN closes. Update it, or remove $GO_PREFIX/go, then restart xbin, and they are built with the newer one"
}
# selinux_relabel — SELinux (Fedora/RHEL), where enforcing: mv from /tmp keeps
# tmp_t on the unit, and the rootfs cp -a preserved /var/tmp contexts —
# restore the proper labels of what the installer wrote, and of nothing else
# under $PREFIX: like own_tree, never a walk of the workspace.
selinux_relabel() {
  have getenforce && [ "$(getenforce 2>/dev/null)" = "Enforcing" ] || return 0
  info "SELinux enforcing — restoring file contexts (can take a moment on the rootfs)"
  restorecon "$UNIT_PATH" 2>/dev/null || true
  restorecon "$PREFIX" 2>/dev/null || true
  local t; for t in bin rootfs sdk; do
    [ ! -e "$PREFIX/$t" ] || restorecon -R "$PREFIX/$t" 2>/dev/null || true
  done
}
enable_linger() { # user mode: keep the user manager (and xbind) alive after logout
  if loginctl show-user "$RUN_USER" 2>/dev/null | grep -q '^Linger=yes'; then
    ok "lingering already enabled for $RUN_USER"
    return 0
  fi
  if loginctl enable-linger "$RUN_USER" 2>/dev/null; then
    ok "lingering enabled — xbind keeps running after you log out"
  else
    warn "could not enable lingering without root — xbind stops when your last session ends"
    warn "  run once as root:  sudo loginctl enable-linger $RUN_USER"
  fi
}
install_needrestart_dropin() { # system mode
  # needrestart (Debian/Ubuntu; the thing unattended-upgrades runs) auto-restarts
  # every service whose libraries a security update replaced. Restarting xbind
  # mid-run seals the vault — and, because it manages a delegated cgroup subtree
  # of sandboxes/containers, the immediate restart can fail 219/CGROUP and flap.
  # Exclude it: upgrades still INSTALL, but you restart xbind (and unseal) on your
  # own schedule with `systemctl restart xbin`. Only relevant where needrestart is
  # (or may be) present — skip other distros.
  if [ "$PKG" != apt ] && ! have needrestart && [ ! -d /etc/needrestart ]; then
    return 0
  fi
  install -d -m 0755 /etc/needrestart/conf.d
  cat >/etc/needrestart/conf.d/xbin.conf <<'NR'
# Managed by deploy/install.sh. Keep OS security updates installing, but do NOT
# let needrestart / unattended-upgrades auto-restart the xbin daemon — a mid-run
# restart seals the vault (and can leave a busy sandbox cgroup). Restart it
# yourself after patch days:  sudo systemctl restart xbin
$nrconf{override_rc}{qr(^xbin\.service$)} = 0;
NR
  ok "needrestart: xbin.service excluded from auto-restart (/etc/needrestart/conf.d/xbin.conf)"
}
start_service() {
  sc enable --now xbin || { fail "could not enable/start the unit — see: $JOURNAL_HINT -n 80"; return 0; }
  local url="http://${LISTEN}/healthz" i=0
  printf '  waiting for /healthz'
  until curl -fsS "$url" >/dev/null 2>&1; do
    i=$((i+1)); [ "$i" -ge 60 ] && { printf '\n'; fail "not healthy after 60s — see: $JOURNAL_HINT -n 80"; return 0; }
    printf '.'; sleep 1
  done
  printf '\n'; ok "xbind is healthy"
}
show_summary() {
  local login jc
  if [ "$MODE" = user ]; then jc="journalctl --user -u xbin"; else jc="journalctl -u xbin"; fi
  login=$($jc --no-pager -o cat 2>/dev/null | grep -oE 'http://[^ ]+/login\?token=[A-Za-z0-9._-]+' | tail -1 || true)
  echo
  info "${B}xbin is installed and running ($MODE mode).${R}"
  if [ "$MODE" = user ]; then
    echo "    service : systemctl --user status xbin   |   logs: $jc -f"
  else
    echo "    service : systemctl status xbin   |   logs: $jc -f"
  fi
  echo "    workspace: $WORKSPACE   (auto-initialized on first boot)"
  echo "    listen  : $LISTEN   (loopback — not reachable from the network yet)"
  [ -n "$LISTEN_NOTE" ] && echo "              ($LISTEN_NOTE)"
  echo
  if [ -n "$login" ]; then
    echo "  ${B}Log in:${R}  $login"
  else
    echo "  ${B}Log in:${R}  $jc | grep -i login   # one-time token URL"
  fi
  echo
  echo "  Reach it (never raw-expose the port):"
  echo "    • Tailscale:  tailscale serve --bg $LISTEN     (or map the port on the tailnet)"
  echo "    • TLS proxy:  point Caddy/Traefik at $LISTEN   (cookie flips to Secure behind X-Forwarded-Proto: https)"
  echo
  echo "  Upgrade: re-run this script (rebuilds + swaps in place)."
  if [ "$MODE" = user ]; then
    echo "  Remove : systemctl --user disable --now xbin; rm $UNIT_PATH; rm -rf $PREFIX"
  else
    echo "  Updates: OS security updates install but won't auto-restart xbind (that would seal the vault)."
    echo "           After patch days, restart on your schedule:  sudo systemctl restart xbin"
    echo "  Remove : systemctl disable --now xbin; rm $UNIT_PATH; userdel -r $XBIN_USER"
  fi
}

# ---- Plan (what THIS run will do) -----------------------------------------
# Every mutating step is declared here with a description built from the SAME
# variables execution uses; run_plan executes exactly this list, numbered.
STEPS=()     # "func::description"
INPLACE=()   # "already-done description"
plan()    { STEPS+=("$1::$2"); }
inplace() { INPLACE+=("$1"); }

# missing_runtime_tools: the distro tools xbind needs at runtime that aren't
# on PATH yet (uidmap's newuidmap/newgidmap, fuse3's fusermount3, git, …).
missing_runtime_tools() {
  local t out=
  for t in newuidmap newgidmap fusermount3 git curl tar; do have "$t" || out="$out$t "; done
  printf '%s' "${out% }"
}

build_plan() {
  # Runtime packages (system mode): planned whenever a required tool is
  # missing — prebuilt or source, fresh or UPGRADE. An upgrade onto a host
  # that never got uidmap (preflight said "will install") must still get it;
  # skipping this on upgrades is how newuidmap went missing after re-runs.
  if [ "$MODE" = system ]; then
    local missing; missing=$(missing_runtime_tools)
    if [ -n "$missing" ]; then
      plan install_deps "install packages via $PKG: $UIDMAP_PKG $FUSE_PKG $RUN_PKGS (missing: $missing)$([ "$BUILD_FROM_SOURCE" = 1 ] && echo ' (+make if missing)')"
    elif [ "$BUILD_FROM_SOURCE" = 1 ] && [ "$UPGRADE" = 0 ]; then
      plan install_deps "install packages via $PKG: $UIDMAP_PKG $FUSE_PKG $RUN_PKGS (+make if missing)"
    else
      inplace "distro tools present (newuidmap, fusermount3, git, curl, tar)"
    fi
  fi
  # Toolchain.
  if [ "$BUILD_FROM_SOURCE" = 1 ]; then
    if [ "$MODE" = system ]; then
      if go_ok; then inplace "Go $(path_go) ≥ $GO_MIN"
      else plan install_go "install Go $GO_VERSION to $GO_PREFIX/go"; fi
      if have podman || have docker; then
        plan ensure_engine "use container build engine: $(have podman && echo podman || echo docker)"
      else
        plan ensure_engine "install $PODMAN_PKG and use it as the container build engine"
      fi
    else
      # user mode: distro tools were verified in preflight; only Go may install.
      inplace "distro tools verified (no root needed from here on)"
      if go_ok; then inplace "Go $(path_go) ≥ $GO_MIN"
      else plan install_go "install Go $GO_VERSION to $GO_PREFIX/go (no root: user-dir tarball)"; fi
      plan ensure_engine "use container build engine: rootless $(have podman && echo podman || echo docker)"
    fi
    case "$SRC_KIND" in
      env) inplace "source checkout: $SRC (XBIN_SRC)"; plan fetch_source "use source at $SRC" ;;
      cwd) inplace "source checkout: $SRC (current directory)"; plan fetch_source "use source at $SRC" ;;
      clone) plan fetch_source "fetch $REPO_URL@$REF into $SRC" ;;
    esac
    plan build_artifacts "build xbind, bx, fuse-overlayfs, gocryptfs + the base rootfs (podman/docker; several minutes on first run)"
  elif [ -n "$PREBUILT_SPEC" ]; then
    plan fetch_prebuilt "download + verify the prebuilt bundle for $(go_arch) ($([ "$PREBUILT_SPEC" = default ] && echo "this release's manifest" || echo "$PREBUILT_SPEC")) — no podman/Go, no build"
  else
    inplace "prebuilt artifacts: $XBIN_PREBUILT_BIN + $XBIN_ROOTFS_DIR (no build)"
  fi

  # One-time system setup.
  if [ "$MODE" = system ]; then
    if [ "$UPGRADE" = 0 ]; then
      if id "$XBIN_USER" >/dev/null 2>&1; then inplace "system user $XBIN_USER"
      else plan create_user "create system user $XBIN_USER (home $PREFIX)"; fi
      if grep -q "^$XBIN_USER:" /etc/subuid 2>/dev/null && grep -q "^$XBIN_USER:" /etc/subgid 2>/dev/null; then
        inplace "subuid/subgid range for $XBIN_USER"
      else
        plan setup_subids "delegate subuid/subgid $SUBID_START+$SUBID_COUNT to $XBIN_USER (/etc/subuid, /etc/subgid)"
      fi
    fi
    if [ -e /dev/kvm ] || grep -qwE 'vmx|svm' /proc/cpuinfo 2>/dev/null; then
      plan setup_kvm "load + persist the KVM module and add $XBIN_USER to the kvm group (VM sandboxes)"
    fi
    plan setup_kernel "persist fuse+tun autoload + raise inotify watches$([ -e /proc/sys/kernel/apparmor_restrict_unprivileged_userns ] && echo ' + lift the AppArmor userns restriction') (/etc/modules-load.d, /etc/sysctl.d)"
    local fuse_add; fuse_add=$(fuse_conf_lacks)
    if [ -n "$fuse_add" ]; then plan setup_fuse_conf "append '$fuse_add' to $FUSE_CONF (each encrypted volume of a tile is a FUSE mount: $(fuse_mount_max) allowed so far; container tiles' stores)"
    else inplace "$FUSE_CONF: mount_max = $(fuse_mount_max), user_allow_other"; fi
    aa_fuse_plan
    case "$AA_STATE" in
      write)
        if [ "$AA_COVERED" = 1 ]; then plan setup_apparmor_fuse "drop the stale xbin block from $AA_LOCAL (the stock fusermount3 profile already allows $AA_DIR) + reload the profile"
        else plan setup_apparmor_fuse "let AppArmor's fusermount3 profile mount encrypted resources (gocryptfs) under $AA_DIR: the marked xbin block in $AA_LOCAL + reload the profile"; fi ;;
      current)
        if [ "$AA_COVERED" = 1 ]; then inplace "AppArmor: the stock fusermount3 profile allows encrypted-resource mounts under $AA_DIR"
        else inplace "AppArmor: fusermount3 may mount encrypted resources under $AA_DIR ($AA_LOCAL)"; fi ;;
      noinclude|badmarks|badpath)
        plan setup_apparmor_fuse "print the manual AppArmor fix for encrypted resources under $AA_DIR (the installer can't write it here: see the preflight warning)" ;;
    esac
  else
    inplace "runs as $RUN_USER — no system user, no /etc changes"
  fi
  plan test_userns "verify a user namespace comes up for $XBIN_USER"

  # Files + service.
  plan install_files "install binaries → $PREFIX/bin, base rootfs → $PREFIX/rootfs (copies a few GB), SDK → $PREFIX/sdk; workspace dir $WORKSPACE$([ -x "$PREFIX/bin/xbind" ] && echo ' (upgrade in place: stop service, swap, old base preserved if version changes)'); link bx → $BX_LINK"
  if [ -e "$(vm_policy_file)" ]; then
    inplace "VM sandbox policy already set ($(vm_policy_file)) — never rewritten; admins change it in the admin console"
  else
    plan setup_vm_policy "turn VM sandboxes on in $(vm_policy_file) (never configured): terminals + backends + tile sandboxes with a usable KVM, terminals only where they'd run emulated; nothing without the VM pieces"
  fi
  if [ "$UPGRADE" = 0 ]; then
    plan configure_vault "choose vault unseal mode (auto → passphrase stored in $ENV_FILE mode 600, or manual unseal each boot)"
  else
    inplace "vault configuration"
  fi
  plan install_unit "write systemd unit $UNIT_PATH + daemon-reload$([ -f "$UNIT_PATH" ] && echo ' (existing unit backed up on change)')"
  if [ "$MODE" = user ]; then
    plan enable_linger "enable lingering for $RUN_USER (service survives logout; prints the sudo command if refused)"
  fi
  if [ "$MODE" = system ] && { [ "$PKG" = apt ] || have needrestart || [ -d /etc/needrestart ]; }; then
    plan install_needrestart_dropin "exclude xbin.service from needrestart auto-restart (/etc/needrestart/conf.d/xbin.conf)"
  fi
  plan start_service "enable + start the unit, wait for /healthz on $LISTEN${LISTEN_NOTE:+ ($LISTEN_NOTE)}"
}

print_plan() {
  echo
  local i=0 s
  info "${B}This will ($MODE mode$([ "$UPGRADE" = 1 ] && printf ' %s' '— upgrade the existing install')):${R}"
  for s in "${STEPS[@]}"; do
    i=$((i+1))
    printf '  %2d. %s\n' "$i" "${s#*::}"
  done
  if [ ${#INPLACE[@]} -gt 0 ]; then
    local d
    echo "  already in place (skipped this run):"
    for d in "${INPLACE[@]}"; do printf '      · %s\n' "$d"; done
  fi
  echo "  then: print the one-time login URL ($JOURNAL_HINT)"
  [ -n "$LISTEN_BLOCKED" ] && fail "$LISTEN_BLOCKED"
  return 0
}

run_plan() {
  local total=${#STEPS[@]} i=0 s
  for s in "${STEPS[@]}"; do
    i=$((i+1))
    info "[$i/$total] ${s#*::}"
    "${s%%::*}"
  done
  to_drive
}
# to_drive: what this run wrote is on the drive before it ends. The kernel takes
# half a minute, and a server that lost its power in that time had an xbind, an
# SDK and helpers of no bytes at all: none of its tiles started. It comes after
# the start of the service, so nobody waits for it.
to_drive() { sync -f "$PREFIX" 2>/dev/null || sync; }

# ---- Main -----------------------------------------------------------------
# Upgrade mode: an installed xbind + unit means the one-time setup (user,
# subids, vault choice, dependency packages) is done — just rebuild and swap.
# XBIN_FULL_INSTALL=1 forces the full path (e.g. to re-run vault config).
UPGRADE=0

# prepare_mode <mode>: derive config, detect upgrade, resolve source, and
# build the plan — all read-only, so it runs for BOTH modes in the chooser.
prepare_mode() {
  MODE=$1
  set_mode_config
  UPGRADE=0
  if [ "${XBIN_FULL_INSTALL:-0}" != 1 ] && [ -x "$PREFIX/bin/xbind" ] && [ -f "$UNIT_PATH" ]; then
    UPGRADE=1
  fi
  resolve_listen
  SRC=; SRC_KIND=
  resolve_source
  STEPS=(); INPLACE=()
  build_plan
}

# describe_artifacts: the one-line "where do the bits come from" statement,
# shared by the banner and the no-mode chooser header.
describe_artifacts() {
  if [ "$BUILD_FROM_SOURCE" = 1 ]; then
    echo "  building from source ($REPO_URL@$REF)${PREBUILT_PROBE_MISS:+ — $PREBUILT_PROBE_MISS}$([ "$FORCE_SOURCE" = 1 ] && printf ' %s' '(--build-from-source)')"
  elif [ "$PREBUILT_AUTO" = 1 ]; then
    echo "  prebuilt bundle: $REF release ($(go_arch)) — auto-selected, no build on this host (--build-from-source to compile instead)"
  elif [ -n "$PREBUILT_SPEC" ]; then
    echo "  prebuilt bundle: $([ "$PREBUILT_SPEC" = default ] && echo "$REF release ($(go_arch))" || echo "$PREBUILT_SPEC")"
  else
    echo "  using prebuilt artifacts"
  fi
}

banner() {
  echo "${B}xbin installer${R}  →  mode=$MODE prefix=$PREFIX user=$XBIN_USER listen=$LISTEN"
  describe_artifacts
  [ "$UPGRADE" = 1 ] && echo "  existing install detected → ${B}upgrade${R} (rebuild + swap binaries/rootfs/sdk/unit, restart; user, subids, vault, and workspace untouched but for a VM policy nobody ever set — XBIN_FULL_INSTALL=1 forces the full path)"
  if [ "$MODE" = system ] && [ "$EUID_NOW" = 0 ] && [ -n "${SUDO_USER:-}" ]; then
    local sh_home; sh_home="$(getent passwd "$SUDO_USER" 2>/dev/null | cut -d: -f6 || true)"
    [ -n "$sh_home" ] && [ -f "$sh_home/.config/systemd/user/xbin.service" ] && \
      echo "  note: a user-mode xbin also exists for $SUDO_USER (separate instance; this system install won't touch it)"
  fi
  return 0
}

# explain_modes: shown when no mode was chosen — the difference in six lines.
explain_modes() {
  echo
  info "${B}Two ways to install${R}"
  echo "  ${B}system${R} (sudo)  A dedicated ${B}xbin${R} system user owns the service and workspace"
  echo "                 under /opt/xbin — better separation from your account, and the"
  echo "                 usual choice for a shared or long-lived box. Needs root."
  echo "  ${B}user${R}   (no root, ever)  Everything lives under YOUR account in ~/.local and"
  echo "                 the service runs as you (systemd --user + lingering). Anything"
  echo "                 that would need root is printed as an exact command instead."
}

SYSTEM_PLAN_NOTE="      (probes ran read-only without root; after sudo, preflight and this plan are re-verified, re-printed, and confirmed before anything changes)"

# sudo_reexec: escalate to an explicit --system run from inside the script,
# forwarding the original arguments and only XBIN_* environment (no blanket
# sudo -E). Piped stdin has no script file to re-run — print the command.
sudo_reexec() {
  if [ -f "$0" ] && [ -r "$0" ]; then
    local envs=() kv
    while IFS= read -r kv; do envs+=("$kv"); done < <(env | grep -E '^XBIN_[A-Za-z0-9_]+=' || true)
    echo
    info "escalating:  sudo bash $0 --system $*"
    exec sudo env "${envs[@]}" bash "$0" --system "$@"
  fi
  echo
  info "this run came from a pipe, so there is no script file to sudo — re-run:"
  echo "    curl -fsSL https://xbin.dev/install.sh | sudo bash"
  exit 0
}

# Decide the artifact path once, before any plan is built: prefer the pinned
# release's prebuilt bundle when it exists for this arch (see the function's
# comment for when source build still wins). One small network fetch.
auto_select_prebuilt

if [ "$CHOOSER" = 0 ]; then
  # Explicit mode (or root default = system): the single-mode flow.
  if [ "$MODE" = system ] && [ "$EUID_NOW" != 0 ]; then
    # --system without root: show the read-only system plan, then offer sudo.
    prepare_mode system
    banner
    print_plan
    echo "$SYSTEM_PLAN_NOTE"
    if [ "$CHECK_ONLY" = 1 ]; then echo; info "check-only: no changes made"; exit 0; fi
    echo
    if have_tty && confirm "Continue system-wide via sudo now?"; then
      sudo_reexec "$@"
    fi
    die "--system needs root:  curl -fsSL https://xbin.dev/install.sh | sudo bash   (or: sudo bash install.sh --system). For a no-root install under your own account, use --user."
  fi
  prepare_mode "$MODE"
  banner
  preflight
  print_plan
  if [ "$CHECK_ONLY" = 1 ]; then echo; info "check-only: no changes made"; exit 0; fi
  [ -n "$LISTEN_BLOCKED" ] && die "$LISTEN_BLOCKED"
  echo
  confirm "Proceed?" || die "aborted"
  run_plan
  show_summary
  exit 0
fi

# ---- No mode chosen (non-root): explain, plan, ask --------------------------
# Fresh box: both full plans. Existing install: the UPGRADE is the main path
# — only its plan prints in full; the other mode is a single option line, its
# plan shown only if picked.
echo "${B}xbin installer${R}  →  run as $RUN_USER (no mode chosen)"
describe_artifacts
if [ "$SYS_INSTALLED" = 1 ]; then
  echo
  info "${B}A system-wide xbin is already installed${R}${SYS_VERSION:+ ($SYS_VERSION)} — running: $SYS_RUNNING, listening on ${SYS_LISTEN:-127.0.0.1:8642}"
elif [ "$USR_INSTALLED" = 1 ]; then
  echo
  info "${B}A user-mode xbin is already installed for $RUN_USER${R}"
else
  explain_modes
fi

# User-mode preflight first (read-only; records blockers instead of dying so
# the system option stays available — root can install what's missing).
MODE=user; set_mode_config
PREVIEW=1
preflight
PREVIEW=0
USER_FATAL=$PREFLIGHT_FATAL

USER_PLAN_SHOWN=0
if [ "$SYS_INSTALLED" = 1 ]; then
  # Main path: upgrade the system install. Its plan prints from read-only
  # probes (root-only verification re-runs after sudo).
  prepare_mode system
  print_plan
  echo "$SYSTEM_PLAN_NOTE"
  # The alternative is ONE line — its plan shows only if picked. prepare_mode
  # still runs (read-only) so the line names the real port and the [u] branch
  # has its state ready.
  prepare_mode user
  echo
  if [ "$UPGRADE" = 1 ]; then
    echo "  · alternative: upgrade the existing user-mode instance too (listens on $LISTEN) — pick [u] to see its plan first"
  else
    echo "  · alternative: add a separate user-only instance (own workspace, listens on $LISTEN) — pick [u] to see its plan first"
  fi
elif [ "$USR_INSTALLED" = 1 ]; then
  # Main path: upgrade the user install (prepare_mode detects UPGRADE and
  # print_plan carries the upgrade headline).
  prepare_mode user
  print_plan
  USER_PLAN_SHOWN=1
  echo
  echo "  · alternative: install system-wide via sudo (dedicated xbin user under /opt/xbin) — pick [s]; its plan is shown after sudo, before anything changes"
else
  # Fresh box: both full plans, system first.
  prepare_mode system
  print_plan
  echo "$SYSTEM_PLAN_NOTE"
  prepare_mode user
  print_plan
  USER_PLAN_SHOWN=1
fi

if [ "$CHECK_ONLY" = 1 ]; then echo; info "check-only: no changes made"; exit 0; fi

if [ "$ASSUME_YES" = 1 ] || ! have_tty; then
  echo
  info "a mode must be chosen explicitly (no terminal to ask on, or --yes given without --system/--user):"
  echo "    system:  curl -fsSL https://xbin.dev/install.sh | sudo bash"
  echo "    user:    curl -fsSL https://xbin.dev/install.sh | bash -s -- --user"
  exit 1
fi

echo
if [ "$SYS_INSTALLED" = 1 ]; then
  CHOICE=$(ask "Upgrade the [s]ystem install via sudo (Enter), add a separate [u]ser-only instance, or [q]uit? " s)
elif [ "$USR_INSTALLED" = 1 ]; then
  CHOICE=$(ask "Upgrade the [u]ser install (Enter), install [s]ystem-wide via sudo, or [q]uit? " u)
else
  CHOICE=$(ask "Install [s]ystem-wide via sudo, [u]ser-only, or [q]uit? " q)
fi
case "$CHOICE" in
  s|S|system)
    sudo_reexec "$@" ;;
  u|U|user)
    [ "$USER_FATAL" = 1 ] && die "user-mode preflight failed — run the commands above as root first, or pick the system install"
    # If the user plan was only an option line, show it in full now.
    if [ "$USER_PLAN_SHOWN" = 0 ]; then print_plan; fi
    [ -n "$LISTEN_BLOCKED" ] && die "$LISTEN_BLOCKED"
    echo
    confirm "Proceed?" || die "aborted"
    run_plan
    show_summary ;;
  *)
    info "nothing installed. Re-run any time:  bash install.sh [--system|--user]"
    exit 0 ;;
esac
