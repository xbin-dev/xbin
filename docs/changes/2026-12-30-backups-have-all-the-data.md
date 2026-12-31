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
archive, and the backup's answer (`unreadable`), an alert and the restore say
which file and block it was. Up to v0.3.111 one such block failed every backup
of its tile. A kv value that doesn't decrypt is left out and named in the same
way; the archive used to end at it, without a word.

A scheduled backup that fails is an alert to admins now (it was a line in the
log), and so is one that lacks something.

## Who's affected

- Workspaces where a tile's volume doesn't mount, or a file has a damaged
  block. The backups of the first said ok and fail now; those of the second
  failed and work now, with a warning.
- Whoever keeps backups that v0.3.111 or an earlier version made while a tile's
  volume wasn't mounted. They lack its files, and nothing in them says so.

The format is the same. This version restores older archives, and older
versions restore this one's.

## How to migrate

1. Back every tile up once with this version (`bx backup <tile>`, or let the
   schedule run), and keep the versions you have until then.
2. Look at the admin console's alerts after the first scheduled run. For "can't
   be mounted", the words after the colon say why. For "isn't whole", take the
   file from a backup that has it (`bx restore <tile> --file
   data/sqlite/db/db.sqlite --version <v>`) and put it in the damaged one's
   place. Retention keeps the newest backup that has everything until the next
   one has it too.
3. To know whether an older version has a file, ask for it in the same way.

## Why

A backup that lacks data and says ok is found out on the day it is needed, and
by then retention has deleted the good ones.
