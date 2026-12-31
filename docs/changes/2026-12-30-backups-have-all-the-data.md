# Backups have all of a tile's data, or they fail

## What changed

A backup of a tile read the resource volumes that were mounted. A
`filesystem`, `sqlite` or `blob` resource whose encrypted volume wasn't
mounted at that moment, because the mount had failed, was left out: the backup
said ok, a restore of it brought the resource back empty, and the schedule's
retention deleted the older backups that had the files. An archiver whose
upload was cut short could keep the piece as a version.

Now every volume is mounted before anything is sent. One that can't be mounted
fails the backup and is named: `<tile>'s <resource> can't be mounted to be
archived: …`. The same goes for the archives of deployments and of people's
partitions. A stored version has all of the tile's data.

What can't be *read* doesn't fail a backup. A power failure can leave a block
of a file (4,096 bytes) that doesn't decrypt any more. It is zeros in the
archive; the backup's answer (`unreadable`), the list of versions
(`incomplete`) and the restore say so. Up to v0.3.111 one such block failed
every backup of its tile. A kv value that doesn't decrypt is left out and named
in the same way; the archive used to end at it, without a word. So is a backup of
data that a restore, a reset or a seed left partial: it counted as a whole one,
and after as many nights as the schedule keeps backups the last whole one was
deleted. Now that one stays.

A scheduled backup that fails is an alert to admins now (it was a line in the
log).

An **offloaded** tile isn't backed up any more. Its schedule went on, and
archived what was left of the tile here as its newest version. Enabling the tile
restores that one, and after as many nights as the schedule keeps backups the
one that was the tile was deleted.

## Who's affected

- Workspaces where a tile's volume doesn't mount, or a file has a damaged
  block. The backups of the first said ok and fail now; those of the second
  failed and work now, with a warning.
- A tile that declares a resource which nobody uses and whose old volume
  nothing opens any more: every backup of it fails now, and says which one.
- A tile that is offloaded and has a backup schedule.
- Whoever keeps backups that v0.3.111 or an earlier version made while a tile's
  volume wasn't mounted. They lack its files, and nothing in them says so.

The format is the same. This version restores older archives, and older
versions restore this one's.

## How to migrate

1. If a tile is offloaded, look at its versions before you enable it (`bx
   backups <tile>`). If there are newer ones than the day it was offloaded, the
   tile is the last one before their size drops, as the later ones hold what was
   left of it: enable it, and then restore that one (`bx restore <tile>
   --version <v>`).
2. Back every other tile up once with this version (`bx backup <tile>`, or let
   the schedule run), and keep the versions you have until then.
3. Look at the admin console's alerts after the first scheduled run. For "can't
   be mounted", the words after the colon say why. If it is an old resource that
   nobody uses, take it out of the tile's `scope.json`: what the tile doesn't
   declare isn't backed up, and its volume stays where it is.
4. For a file that can't be read, take it from a backup that has it (`bx restore
   <tile> --file <path in the archive> --version <v>`) and put it in the damaged
   one's place. **A SQLite database can be two files**: with a write-ahead log its
   latest rows, or all of them, are in `data/sqlite/db/db.sqlite-wal` and not in
   `db.sqlite`. Stop the tile, take both from the same version, and remove the
   `-wal` and `-shm` that are there before you put them in place. Retention keeps the newest backup that has everything until
   the next one has it too.
5. To know whether an older version has a file, ask for it in the same way.

## Why

A backup that lacks data and says ok is found out on the day it is needed, and
by then retention has deleted the good ones.
