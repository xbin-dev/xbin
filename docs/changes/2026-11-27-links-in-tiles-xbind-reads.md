# What xbind reads and writes in a tile is never reached through a link

**BREAKING only for setups that relied on xbind following a link a tile's
writer controls.** Security fixes of 2026-11-27: they close holes present
in every release up to v0.3.85. Each section says what changed, who is
affected and how to migrate.

## A backend's socket

**What changed.** xbind connects to a backend's socket (`$XBIN_SOCKET`)
for every request and for the health check only when the name is a socket
— never through a symbolic link there — and, under `--isolate`, only when
the listener was opened by a process of the backend's own sandbox that
still runs.

**Who's affected.** A backend that hands its listening socket to a child
process and exits (a daemonizing fork, a self-upgrade that passes the
socket on) — none that xbin ships; every SDK listens in the serving
process. Its health check now fails with `timeout dialing backend socket:
its name holds no socket of this generation's: … its listening process
… has ended`.

**How to migrate.** Listen in the process that serves.

## `deps/`

**What changed.** xbind makes a tile's `deps/<name>` links (from the
manifest's `"deps"`) only inside the tile: the tile's directory and
`deps/` are reached without following any link, and `deps/` must be a
real directory. A `deps` that is a symbolic link or a file is left as it
is, no link is made, and the tile's manifest error says so (`bx doctor`,
the status API): `deps is a symbolic link: xbind makes deps/ links only in
a real directory of the tile's own …`. A link in `deps/` that the manifest
no longer declares is removed only when it is one xbind made (its text is
the relative path to the component named like it); a link of your own
there now stays.

**Who's affected.** A tile whose `deps` was a link to a directory
elsewhere: its `deps/` links are no longer made there.

**How to migrate.** Remove the `deps` link (`rm deps`, not `rm -r`); the
next rescan makes `deps/` and its links in the tile.

## Manifests, pages and `API.md`

**What changed.** xbind reads a tile's `xbin.json` and `scope.json` (at
boot and on every rescan) only as the files at those names, beneath the
tile's directory, which is itself reached from the workspace root without
a link: a link that leaves the directory — to another tile's manifest,
`/dev/zero`, a file of the host — anything but a regular file, and a file
over 1 MiB (the cap a checkpoint's manifest already had) are not read, and
the tile's manifest error says why (`xbin.json leaves the tile through a
symbolic link: not read`, `… is not a regular file …`, `… is larger than
1048576 bytes …`); the tile runs as with an empty manifest, and a
`scope.json` so refused makes an empty scope. A link inside the tile is
read as before. A page is served with its injection placed from its first
MiB and the rest streamed; the components API shows the first MiB of an
`API.md`.

**Who's affected.** A tile whose `xbin.json` or `scope.json` was a link to
a file outside its directory, or over 1 MiB. A page whose `<head>` starts
after its first MiB gets the injection at its top instead.

**How to migrate.** Put the manifest's content in the file itself
(`cp --remove-destination "$(readlink -f xbin.json)" xbin.json`).

## A link to another tile's files on `/c/`

**What changed.** On the legacy plane (`--tile-assets=legacy`, the
default) a link in a tile may still lead to another tile's files, but the
file it reaches is served only to who may read *that* tile — the same
gate its own URL has, the rule a pinned deployment's `deps/` already
followed. A tile's sandboxed frame loading another tile's script or style
through `deps/` without credentials is served as before (the
credential-less rule doesn't name a tile).

A link to a workspace path that belongs to no tile — a file at the
workspace's top (`apps/a/top.txt → ../../toplevel.txt`), a directory an
operator shares without an `xbin.json` (`<ws>/lib/`) — is answered exactly
as that path's own URL (`/c/toplevel.txt`, `/c/lib/shared.js`) is: its
gate is the one `/c/` applies to a path no tile owns, named by its first
segment (`toplevel.txt`, `lib`). A link is never stricter or looser than
the direct request.

**Who's affected.** Someone who could read tile A but not tile B, who was
shown B's files through a link in A. And anyone but an admin loading,
with their session (a page, a `fetch` with the frame token), a file that
a link in a tile they read leads to outside every tile: that is now 403,
as the file's own URL already was. A deps import of a tile its readers may
read is unaffected, and so are a sandboxed frame's credential-less script,
style and image loads (they name no tile).

**How to migrate.** Give the people who need the files read on the tile
that holds them, or copy the files into the tile that serves them. A file
shared outside every tile: move it into a tile its readers may read (give
`lib/` an `xbin.json` and grant read on it), or grant read on the path's
first segment.

## Why

A tile's directory is written from inside sandboxes — terminals, coding
agents, its backend's run directory — and xbind works on it on the host,
as its own user. A link the writer put where xbind looks made xbind act on
whatever the link named, with xbind's rights: a request with its callers'
identity delivered to another tile's backend; links deleted and made in
another person's `~/.config`; another tile's manifest parsed as this
one's, or a FIFO that held every rescan and boot forever; another tile's
source shown to someone who may not read it.
