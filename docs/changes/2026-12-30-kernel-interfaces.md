# Backends have no AF_ALG sockets, no io_uring and no user namespaces of their own

**BREAKING for a tile whose backend needs io_uring, a user namespace of its own, or the
kernel's ciphers (`AF_ALG` sockets).** A security measure in two steps: v0.3.112
(2026-12-31) refused the ciphers, announced the other two and named the tiles that used
them; from v0.3.113 (2027-01-01) on they are refused as well. [isolation.md, Kernel
interfaces closed to a backend](/docs/isolation.md#kernel-interfaces-closed-to-a-backend)
is the reference.

## What changed

In the backend of an ordinary tile, and in every program it starts:

| Since | Call | Answer |
|---|---|---|
| v0.3.113 | `io_uring_setup`, `io_uring_enter`, `io_uring_register` | `ENOSYS`, "Function not implemented" |
| v0.3.113 | `clone` and `unshare` with `CLONE_NEWUSER` | `EPERM`, "Operation not permitted" |
| v0.3.113 | `clone3` | `ENOSYS`, after which the C library uses `clone` |
| v0.3.112 | `socket(AF_ALG, …)` | `EAFNOSUPPORT`, "Address family not supported by protocol" |
| v0.3.112 | `setsockopt` at the level `SOL_ALG` | `ENOPROTOOPT` |

`setns` was `EPERM` before, and `/proc/sys/user/max_user_namespaces` reads 0 in a
backend now. Threads and child processes are made as ever. The programs xbind runs
on a tile's files (git, go, the browser of a preview) lose the same; none of those
needs any.

What warned in v0.3.112 is gone with it: the alert to administrators (kind
`refused-next`), the line of `bx doctor`, and `refusedNext` in `GET /api/xbin/runtime`,
which was there only while there was a tile to name.

## Who's affected

A tile whose backend, or a program it starts, needs one of the three and has no other
way. These are rare:

- **io_uring**: programs and libraries made for it alone (tokio-uring, glommio, a
  program that uses liburing and has no other path). What can use it beside epoll or
  threads goes on with those.
- **User namespaces**: programs that build a sandbox or a container of their own:
  `unshare -U`, `bwrap`, `nsjail`, a browser without `--no-sandbox`.
- **`AF_ALG`**: a program that asks for such a socket by name (`socket.AF_ALG` in Python,
  OpenSSL's `afalg` engine, libkcapi).

The program says what it was told, in the tile's log ("Function not implemented",
"Operation not permitted", "Address family not supported by protocol"). If you
upgrade from v0.3.111 or earlier, nothing has named your tiles; look there for those
words if a backend stops working.

Not affected:

- Node, and what else is built on its event loop libuv (uvloop in Python, CMake): they
  ask for io_uring at each start and go on when they get none. Bun, Go, Python with
  asyncio, and C programs with threads work as before.
- Chromium, Playwright, Puppeteer with `--no-sandbox`, which they needed in a backend
  before, too. Firefox asks for namespaces and goes on without.
- What runs in a Docker container with Docker's default settings, which refuse
  the same three.
- Tiles with `cap:net-admin` or `cap:containers`, `setup` scripts, backends in a VM
  (`"vm": true`), terminals, agent sessions, tile sandboxes, and workspaces without
  `--isolate`.

## How to migrate

No setting brings the three back.

- **io_uring:** use epoll or threads; a library that can use io_uring usually has
  another way, by a setting or under another name (tokio, not tokio-uring).
- **User namespaces:** turn the program's own sandbox off (`--no-sandbox` for a
  browser). The backend is in one.
- **`AF_ALG`:** use the language's own ciphers, or OpenSSL without its `afalg` engine.
- **A program that needs io_uring or a user namespace whatever you do:** run the
  backend in a VM (`"vm": true` in `xbin.json`, once an admin has allowed VM backends).
  Its kernel has both; it has no `AF_ALG`.

To try a program without them first, start it in a Docker container with the default
settings. A terminal on the tile refuses io_uring and `AF_ALG` too (not where the operator
set `XBIN_TERMINAL_SURFACE=wide`), and a restricted person's also user namespaces.

## Why

What keeps a tile's backend in its sandbox is the kernel, and many of its holes
of the last years were in three of its parts, or were reached through them:

- **`AF_ALG`.** With CVE-2026-31431 ("Copy Fail", April 2026) a program that has such a
  socket can change what the whole server sees of a file it may only read, and so
  become root of the server. Docker has refused these sockets by default since. A hole
  is closed in the release that finds it ([compat.md](/docs/compat.md), rule 11), so these
  went first. v0.3.112 left a way open: io_uring makes such a socket, too (Linux 5.19 and
  later), where no filter looks, and on some kernels of March and April 2026 (6.12.78 to
  6.12.84, 6.18.16 to 6.18.21, 6.19.6 to 6.19.11) it gives it the key that the attack
  needs. Without io_uring that way is closed. Keep the server's kernel up to date all
  the same. Kernels with the fix: 5.10.254, 5.15.204, 6.1.170, 6.6.137, 6.12.85, 6.18.22,
  6.19.12, 7.0 and later, or your distribution's update of May 2026.
- **io_uring.** 60 % of the exploits sent to Google's kernel reward programme in
  the year before June 2023 used it. Google switched it off on its own servers,
  in Android's apps and in ChromeOS, and Docker has refused it by default since
  version 25.
- **User namespaces.** In one a program is root, and reaches parts of the kernel
  that only root reached before. A backend is in one already, with all of root's
  rights taken away; a second one gives them back.

Terminals have been without the first two since 2026-12-13
([2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md)).
A backend may have come to rely on io_uring or on user namespaces, so of those it was
said for one release first.
