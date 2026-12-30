# Backends will lose io_uring, AF_ALG sockets and user namespaces

Announced on 2026-12-30. **Nothing is refused in this release.** The next one
refuses a tile's backend three kernel interfaces that few tiles use, and this one
tells you which of yours do. [isolation.md, Kernel interfaces a backend
is about to lose](/docs/isolation.md#kernel-interfaces-a-backend-is-about-to-lose)
is the reference.

## What changed

In this release:

- xbind notes when a tile's backend asks for io_uring, for a socket of the
  kernel's ciphers (`AF_ALG`) or for a user namespace of its own (`clone` or
  `unshare` with `CLONE_NEWUSER`). Every such call works as before.
- For each tile and each of the three, once: an alert to the workspace's admins
  and the tile's managers, and a line in xbind's log. `bx doctor` lists all of
  them. Dismissing an alert ends it for everybody, also after a restart.

From the next release on, in the backend of an ordinary tile:

- `io_uring_setup`, `io_uring_enter` and `io_uring_register` answer `ENOSYS`;
- `socket(AF_ALG, …)` answers `EAFNOSUPPORT`;
- `clone` and `unshare` with `CLONE_NEWUSER` answer `EPERM`, and `clone3` answers
  `ENOSYS`, after which the C library uses `clone`.

## Who's affected

A tile whose backend, or a program it starts, needs one of the three and has no
other way. You have one if an alert or `bx doctor` names it and the program
isn't one of those that go on without.

Not affected:

- Node, and uvloop in Python: they ask for io_uring at each start and go on
  when they get none. No alert names them.
- Chromium, Playwright, Puppeteer: in a backend they run with `--no-sandbox`
  already, and make no namespace then.
- What runs in a Docker container with Docker's default settings, which refuse
  the same three.
- Tiles with `cap:net-admin` or `cap:containers`, backends in a VM (`"vm": true`),
  terminals, agent sessions, tile sandboxes, and workspaces without `--isolate`.

## How to migrate

1. Run `bx doctor`, or look at the alerts. A tile that hasn't run since the
   upgrade isn't known yet: open it once.
2. Try the program without: start it in a terminal on the tile, which refuses
   io_uring and `AF_ALG` already (a restricted person's also user namespaces), or
   in a Docker container with the default settings. If it runs, dismiss the alert.
3. If it doesn't:
   - io_uring: use epoll or threads; a library that can use io_uring usually has
     another way.
   - `AF_ALG`: use the language's own ciphers, or OpenSSL without its `afalg`
     engine.
   - user namespaces: turn the program's own sandbox off (`--no-sandbox` for a
     browser). The backend is in one.
   - a program that needs io_uring or user namespaces whatever you do: run the
     backend in a VM (`"vm": true` in `xbin.json`, once an admin has allowed VM
     backends). Its kernel has both; it has no `AF_ALG`.

If `bx doctor` says that uses can't be seen on your host (a kernel before
Linux 5.5, or xbind under another supervisor), go by this list alone. A user
namespace made with `clone3` isn't seen anywhere.

## Why

What keeps a tile's backend in its sandbox is the kernel, and many of its holes
of the last years were in three of its parts, or were reached through them:

- **io_uring.** 60 % of the exploits sent to Google's kernel reward programme in
  the year before June 2023 used it. Google switched it off on its own servers,
  in Android's apps and in ChromeOS, and Docker has refused it by default since
  version 25.
- **`AF_ALG`.** With CVE-2026-31431 ("Copy Fail", April 2026) a program that could
  open such a socket could change what the whole machine sees of a file. Docker
  has refused these sockets by default since.
- **User namespaces.** In one a program is root, and reaches parts of the kernel
  that only root reached before. A backend is in one already, with all of root's
  rights taken away; a second one gives them back.

Terminals have been without the first two since 2026-12-13
([2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md)).
A backend may have come to rely on them, so this is said for one release first
([compat.md](/docs/compat.md), rule 11).
