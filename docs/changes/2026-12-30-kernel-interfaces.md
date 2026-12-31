# Backends lose AF_ALG sockets now, io_uring and user namespaces with the next release

**BREAKING for a tile whose backend uses the kernel's ciphers (`AF_ALG` sockets).** A
security fix, 2026-12-30. The next release refuses two more kernel interfaces, and
this one tells you which of your tiles use those. [isolation.md, Kernel interfaces
closed to a backend](/docs/isolation.md#kernel-interfaces-closed-to-a-backend) is the
reference.

## What changed

From this release on, in the backend of an ordinary tile:

- `socket(AF_ALG, …)` answers `EAFNOSUPPORT` ("Address family not supported by
  protocol"), as a kernel without these sockets does, and `setsockopt` at the level
  `SOL_ALG` answers `ENOPROTOOPT`. The programs xbind runs on a tile's files (git, go,
  the browser of a preview) lose them too; none of those uses any.

From the next release on:

- `io_uring_setup`, `io_uring_enter` and `io_uring_register` answer `ENOSYS`;
- `clone` and `unshare` with `CLONE_NEWUSER` answer `EPERM`, and `clone3` answers
  `ENOSYS`, after which the C library uses `clone`.

Until then those two work as before, and xbind says which tiles use them.

## Who's affected

**Now:** a tile whose backend opens an `AF_ALG` socket. A program does that by name
(`socket.AF_ALG` in Python, OpenSSL's `afalg` engine, libkcapi), so it is rare. Nothing
in the base image and no tile that comes with xbin does. xbind names nobody here: the
program says what it was told ("Address family not supported by protocol").

**With the next release:** a tile whose backend, or a program it starts, needs io_uring
or a user namespace of its own and has no other way. Look at the tiles that the alert and
`bx doctor` name. A program that lives for seconds can be missed: try such a one
without, as below.

Not affected:

- Node, and what else is built on its event loop libuv (uvloop in Python, CMake): they
  ask for io_uring at each start and go on when they get none. They aren't named.
  (Where libuv is part of the program itself and that isn't Node, xbind can't tell, and
  names the tile though there is nothing to do.) Bun asks for none of the three.
- Chromium, Playwright, Puppeteer: in a backend they run with `--no-sandbox`
  already, and make no namespace then. Firefox asks for some and goes on without; its
  tile is named all the same.
- What runs in a Docker container with Docker's default settings, which refuse
  the same three.
- Tiles with `cap:net-admin` or `cap:containers`, `setup` scripts, backends in a VM
  (`"vm": true`), terminals, agent sessions, tile sandboxes, and workspaces without
  `--isolate`.

## How to migrate

**`AF_ALG`, now:** use the language's own ciphers, or OpenSSL without its `afalg`
engine. No setting brings the sockets back. And keep the server's kernel up to date:
that is what closes the hole for good (see Why).

**io_uring and user namespaces, before the next release:**

1. Run `bx doctor` with admin credentials while your tiles run. A tile that hasn't
   run since xbind started isn't known: open it once.
2. Try the program without: start it in a terminal on the tile, which refuses
   io_uring already (a restricted person's also user namespaces; not where the
   operator set `XBIN_TERMINAL_SURFACE=wide`), or in a Docker container with the
   default settings. If it runs, there is nothing to do, and Dismiss hides the alert
   for you.
3. If it doesn't:
   - io_uring: use epoll or threads; a library that can use io_uring usually has
     another way, by a setting or under another name (tokio, not tokio-uring).
   - user namespaces: turn the program's own sandbox off (`--no-sandbox` for a
     browser). The backend is in one.
   - a program that needs one of the two whatever you do: run the backend in a VM
     (`"vm": true` in `xbin.json`, once an admin has allowed VM backends). Its
     kernel has both; it has no `AF_ALG`.

## Why

What keeps a tile's backend in its sandbox is the kernel, and many of its holes
of the last years were in three of its parts, or were reached through them:

- **`AF_ALG`.** With CVE-2026-31431 ("Copy Fail", April 2026) a program that has such a
  socket can change what the whole server sees of a file it may only read, and so
  become root of the server. Docker has refused these sockets by default since. A hole
  is closed in the release that finds it ([compat.md](/docs/compat.md), rule 11).
  This is whole only with the next release: until io_uring is refused as well, a program
  can have io_uring make the socket (Linux 5.19 and later), where no filter looks. On
  most of the kernels with the hole io_uring can't give it the key that the attack
  needs; on some of March and April 2026 (6.12.78 to 6.12.84, 6.18.16 to 6.18.21,
  6.19.6 to 6.19.11) it can. Kernels with the fix: 5.10.254, 5.15.204, 6.1.170,
  6.6.137, 6.12.85, 6.18.22, 6.19.12, 7.0 and later, or your distribution's update
  of May 2026.
- **io_uring.** 60 % of the exploits sent to Google's kernel reward programme in
  the year before June 2023 used it. Google switched it off on its own servers,
  in Android's apps and in ChromeOS, and Docker has refused it by default since
  version 25.
- **User namespaces.** In one a program is root, and reaches parts of the kernel
  that only root reached before. A backend is in one already, with all of root's
  rights taken away; a second one gives them back.

Terminals have been without the first two since 2026-12-13
([2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md)).
A backend may have come to rely on io_uring or on user namespaces, so of those it is
said for one release first.
