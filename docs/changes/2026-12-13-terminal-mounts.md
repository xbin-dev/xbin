# A terminal can no longer change its mounts

**BREAKING for anything that mounts, unmounts or re-flags a filesystem
inside a tile terminal, an agent session or a tile sandbox**, and for tools
there that need io_uring, packet sockets or nftables. A security fix (D307,
2026-12-13). [isolation.md §Terminal isolation](/docs/isolation.md#terminal-isolation-ownerediting-plane)
is the reference.

## What changed

In a tile terminal, an agent session and a tile sandbox (not in a tile's
backend, and not inside a VM sandbox's guest):

- **The mount table is frozen.** `mount`, `umount`, `pivot_root`,
  `mount_setattr`, `open_tree`, `open_tree_attr`, `move_mount` and
  `open_by_handle_at` answer `EPERM`; the new mount API (`fsopen`,
  `fsconfig`, `fsmount`, `fspick`) answers `ENOSYS`. That covers every kind
  of mount: a new filesystem (tmpfs, proc, overlay, FUSE), a bind, a
  remount. One thing is left: a `mount` call that only changes propagation
  (`mount --make-rprivate /`, which `unshare -m` does first) works as
  before. Until now only unmounting and moving a mount were refused.
- **`/dev/fuse` is gone** from these sandboxes' `/dev`. Nothing in them can
  mount a FUSE filesystem any more.
- **An admin's terminal no longer holds `CAP_SYS_PTRACE`.** `gdb` and
  `strace` on a program you start under them work as before. Attaching to a
  process that is not a child of the debugger (`gdb -p`, `strace -p`) is
  refused on a host whose `kernel.yama.ptrace_scope` is 1 or more, which is
  most distributions' default.
- **A narrower kernel surface** (the operator can turn this part off, see
  below): `io_uring_setup`, `io_uring_enter` and `io_uring_register` answer
  `ENOSYS`; `socket()` of a family other than unix, inet, inet6 and netlink
  answers `EAFNOSUPPORT` (so no packet, vsock, AF_ALG, RDS, CAN, TIPC or
  Bluetooth sockets); a netlink socket for netfilter or xfrm answers
  `EPROTONOSUPPORT`.
- **A system call newer than this xbind has looked at answers `ENOSYS`**, as
  a kernel without it would (today: one numbered above 472).
- **Where the kernel has Landlock, a session whose read guard cannot be
  installed does not start.** It used to start without the guard, silently.

## Who's affected

A workspace where something in a terminal or an agent session:

- mounts anything: `mount -t tmpfs`, `mount --bind`, `unshare --mount-proc`,
  a FUSE tool (`sshfs`, `rclone mount`, an AppImage run without
  extraction), `bwrap`, `apptainer`, rootless `podman` or `buildah`, `nix`
  with its build sandbox on. (Container runtimes and `bwrap` already failed
  there on their unmount; now they fail earlier.)
- needs io_uring and has no fallback. Node, Bun, the Go runtime and
  PostgreSQL fall back or never used it.
- opens a packet socket (`tcpdump`, `nmap -sS`, `arping`) or talks to
  netfilter or IPsec (`nft`, `iptables`, `ip xfrm`).
- attaches a debugger to a process it did not start.

A tile's backend is not affected (its own block-list gained three calls it
could not use anyway: `mount_setattr`, `open_tree_attr`,
`open_by_handle_at`). A container-host tile's backend (`cap:containers`)
mounts as before. A VM sandbox's guest is not affected.

## How to migrate

- **A scratch filesystem**: use `/tmp` or `/dev/shm`, which are the
  session's own tmpfs, instead of mounting one.
- **A bind mount**: a symlink, or a copy.
- **`unshare`**: `unshare -m`, `-U`, `-n`, `-p -f` work. Drop
  `--mount-proc`; inside the new pid namespace `/proc` still shows the outer
  one.
- **FUSE tools**: `rclone copy` or `sync` and `sftp` instead of a mount;
  `--appimage-extract-and-run` for an AppImage.
- **Containers, `bwrap`, nested sandboxes that mount**: run them in a
  container-host tile's backend (`cap:containers`), or in a VM terminal,
  whose guest kernel is its own
  ([isolation.md §VM sandboxes](/docs/isolation.md#vm-sandboxes--a-kernel-of-your-own-d89)).
  Chromium and Playwright are not in this list: their sandbox uses
  namespaces without mounting and keeps working.
- **io_uring, packet sockets, netfilter**: a VM terminal; or, for the whole
  workspace, the operator sets `XBIN_TERMINAL_SURFACE=wide`
  ([config.md](/docs/config.md)), which gives back those interfaces and
  nothing of the mount table.
- **A debugger on a running process**: start the process under the
  debugger.
- **A session that no longer starts and says "install the read guard"**:
  the kernel reports Landlock and refused the ruleset. That is a host
  problem worth knowing about; the message carries the kernel's reason.

There is no setting that gives a terminal its mounts back.

## Why

A tile terminal's shell is root of the user namespace that owns its mount
namespace, and an admin's keeps `CAP_SYS_ADMIN` there. The kernel protects a
mount only from a namespace with *less* privilege than the one that made it,
so everything the terminal's scope rests on — the read-only bind of the
workspace, the empty masks over `.xbin/`, `data/` and other people's homes —
was the shell's to change. The mount guard refused the calls that remove or
move a mount. A second look on 2026-12-13, prompted by a red-team run that
had not got through (its host had Landlock, and it tried to read), found
what the guard did not refuse:

- **Writing, on every kernel.** `mount_setattr` made the read-only
  workspace writable: another tile's source and the workspace's `xbin.json`
  could be changed from a session scoped to one tile. Applied to a detached
  clone of the workspace's mount (`open_tree`), it reached under the masks
  as well: a file could be written into `.xbin/` or `data/`. Landlock has
  no say over either call, and the read guard never covered writes.
- **Reading, on a kernel without Landlock.** A bind that is not recursive,
  an overlay with the workspace as a lower layer, and the same overlay
  through the new mount API all show what a mask covers, so the owner token
  was readable. Where the kernel has Landlock it refuses a guarded
  session's `mount` by itself, and the read guard refused reading through a
  detached mount: only names and sizes showed there.
- **The root filesystem's helper, on a kernel without Landlock.** The
  helper (fuse-overlayfs) is started before any guard and holds descriptors
  on host directories next to the workspace's secrets. An admin's shell
  could walk from them to the secrets, or trace the helper. Landlock refuses
  both.

All of these needed an admin's terminal or agent session: a non-admin's
(restricted) terminal and a tile sandbox hold no capability to mount with,
and a backend's mounts are locked by the kernel. But an admin's session is
what every coding agent in a single-owner workspace runs in, and the point
of a tile-scoped session is that the agent in it can touch its own tile and
nothing else.

A list of ways to misuse a mount was the wrong shape: a terminal needs none
of them, and the next kernel adds another (`open_tree_attr` arrived in
6.15). So the table is frozen, calls nobody has looked at are answered as
missing, and the helper is out of the shell's reach by capability as well as
by Landlock. The surface part is separate and not about the masks: io_uring,
netfilter and the rarer socket families are where most kernel bugs reachable
from a user namespace have been, and a terminal has no use for them.
