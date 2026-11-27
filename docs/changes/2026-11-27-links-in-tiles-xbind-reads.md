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

## Why

A tile's directory is written from inside sandboxes — terminals, coding
agents, its backend's run directory — and xbind works on it on the host,
as its own user. A link the writer put where xbind looks made xbind act on
whatever the link named, with xbind's rights: a request with its callers'
identity delivered to another tile's backend; links deleted and made in
another person's `~/.config`.
