# A tile's encrypted files are mounted only while something uses them

**A changed default.** Nothing in a tile changes: its backend, its people, its
sandboxes and the blob API find the same files at the same places. A script on
the server that reads tiles' files from the workspace's `.xbin/resenc/` has to
get them another way.

## What changed

Every `filesystem`, `sqlite` and `blob` resource is an encrypted volume of its
own, and its readable view is mounted under `<workspace>/.xbin/resenc/`. All
views of `main` used to be mounted as soon as the vault was unsealed, and stayed
so until it was sealed. Now a view is mounted when something first uses it: a
backend or a tile sandbox that starts, a call of the blob API, a backup. It goes
once nothing has used it for five minutes; for a volume made before v0.3.107,
whose every mount takes longer, that is an hour.

- Unsealing the vault and saving a file no longer mount anything.
- The first request to a tile that stood still for a while takes a little
  longer: about a twentieth of a second for its volumes, 0.1 to 0.3 seconds for
  each one made before v0.3.107.
- A tile whose volume can't be mounted says so when it is used, and works at its
  next request once the cause is gone. It needed a restart of xbind, or a saved
  file, before. A blob volume that can't be mounted no longer holds its tile:
  only the calls for its blobs fail.
- Granting or revoking `cap:containers`, or an org's policy that takes it away,
  stops every backend of the tile's scope that has a `filesystem` resource and
  starts it again with that mounted anew, and stops the tile sandboxes that mount
  one. A running backend went on before, and lost what it wrote: for some seconds
  the tile that got the grant, until its next start another tile of the scope.
- A stop (a disable, a reset, the vault's seal) also ends the version that a save
  replaced a moment before, within five seconds. It had up to thirty to finish
  what it was at.

Nothing on disk is different. The release before this one finds everything as
it left it, and mounts all volumes again as it starts.

## Who's affected

- **Scripts, cron jobs and tools on the server** that read or write below
  `.xbin/resenc/`: most of the time there is no folder there now. A program that
  makes one and writes into it leaves unencrypted files on the disk; xbind moves
  them to `.xbin/resenc-left/` before it mounts the volume, and its log names
  them.
- **Monitoring** that counts mounts or `gocryptfs` processes: there are as many
  as volumes in use.
- **A backend that needs longer than five seconds to save** when it gets SIGTERM,
  if it is stopped right after a save. Any other stop gave it five already.

Tiles, frontends, `bx` and the API need nothing.

## How to migrate

Take a tile's files from where they belong:

- from the tile, by a route of its backend, or by the blob API
  (`GET /api/xbin/blob/res:<scope>/<name>/<path>`);
- all of them with `bx backup <tile>`.

If something can't do without the mounted views for now, start xbind with

```
XBIN_VOLUME_IDLE=off
```

and a volume that was used once stays mounted until the vault is sealed or xbind
stops. One that nothing has used since isn't mounted even then. Any other
duration (`30m`, `2h`) is how long every volume stays.

A backend that takes long to save its state should save as it goes, not when it
is told to stop.

## Why

Each mounted volume is a process of its own with some megabytes of memory and
the volume's key in it, and one of the FUSE mounts the server allows. With a
hundred tiles, or with people who each have volumes of their own, nearly all of
them stand unused at any moment.
