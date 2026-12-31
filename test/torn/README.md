# torn: encrypted databases after a power cut

xbin keeps the files and databases of a tile in encrypted volumes, each
served by gocryptfs. gocryptfs encrypts blocks of 4,096 bytes as one piece.
SQLite is made for a power cut in the middle of a write: it knows what to do
with old, new or garbled bytes. It isn't made for a block that can't be read
at all, and that is what an encrypted block becomes when only half of it
reached the disk.

This program decides whether databases survive that. It

1. **records**: a file system of its own lies under the ciphertext folder and
   writes down every write, truncation, name and sync the program makes,
   while SQLite works on the volume above;
2. **cuts**: for each moment between two of these calls it makes the folders
   that a power cut could have left there;
3. **opens** each of them with the real program and with SQLite, reads
   everything, compares it with what the database may hold, writes to it and
   changes every row, opens it again, reads all of its files to the end as for
   a copy, and after a clean unmount opens it once more with an older program;
4. **goes on** from some of them: the power goes a second time while the
   database is being put right (ten minutes after the first, for a server is
   up again only some time after it lost its power, or at once, as after a
   kill), or somebody goes back to the last release in between;
5. **says** for each whether the database is right, refused or wrong.

It knows nothing of the program's insides but the format of a volume, so it
judges any build of it.

## Running it

It is a module of its own (`GOWORK=off`). From the repository's root:

| | |
|---|---|
| `make torn` | the short run, some 4,000 states: what `make integration` runs as its suite `torn` |
| `make torn TORN=-full` | all workloads with all settings, some 400,000 states |
| `make torn TORN='-full -only "^large, WAL FULL 4096"'` | some of it (`-list` shows the names) |
| `make torn TORN='-full -keep /some/folder'` | keep the first bad states of each kind in a new folder; each is printed with the line that judges it again |
| `make torn TORN='-state /some/folder/017-small-WAL-FULL-4096'` | one kept state again, with all there is to say about it |
| `make torn TORN='-only "^small, WAL FULL 4096" -calls'` | the recording itself, call by call |
| `make torn TORN='-full -plain'` | the control: the same power cuts without any encryption |
| `make torn TORN=-single-tenant` | the volumes of tiles that run containers, which are mounted with `-xbin-single-tenant` |

The program is `XBIN_GOCRYPTFS`, else `bin/gocryptfs` (`-gocryptfs` with
`go run .`). `XBIN_GOCRYPTFS_STOCK` (`-old`) is that of the last release. With
it the judge asks more, for people go back to the last release and come
forward again:

- it must read every volume after the judged program was done with it;
- each fourth state that is right goes to the old program first and to the
  judged one after that. What the old one wrote must be there, and what the
  judged one had kept for itself, which is out of date by then, does no harm.
  What the old one loses by itself, without a word, isn't asked for;
- where the judged program keeps a file of its own in the ciphertext folder,
  the old one goes on from some of the states and is cut again in the middle
  of its work. The judged one may refuse what comes of that, for nothing
  protected those writes, but it must not get it wrong. (A transaction that
  the first cut could have taken as well may be gone. And what is wrong for
  the old one alone too was lost in its own session.) The files that the
  old one changed are ten minutes younger than the rest, as long as it takes
  at least to install another release. The same right after the cut has a
  table of its own and doesn't count: a program that goes by the times of
  files can't tell then who wrote last;
- it must not have right what the judged program refuses (`-expect safe`);
- the report compares the number of syncs, for each kind of step, and a safe
  program may not make more than is promised (`promised` in `report.go`): one
  more for each sync of a log and each time it begins again; for a journal none
  with `FULL` and one with `NORMAL`, and as many as there were for it already
  when a transaction doesn't fit into SQLite's memory.

Everything runs in a user, mount and process namespace of its own, on a file
system in memory. Nothing is left behind, whatever ends it. It needs FUSE,
user namespaces without privileges and seccomp's notifications, and says so
where something is missing (exit code 77). The short run takes about a
gigabyte of memory, the full one up to ten.

## Reading the answer

| | |
|---|---|
| as told | it holds what it held after the last transaction that was told as done |
| under way | what the transaction whose commit had begun made of it |
| earlier | an earlier transaction, where SQLite promises no more: with `synchronous=NORMAL` and a log, back to its last sync; with a rollback journal the last transaction only, as long as the journal's removal (with `TRUNCATE` and `NORMAL` its truncation) isn't on the disk |
| refused | an error, because something can't be read. Also when the database can be read but not written any more, or when one of its files can't be copied |
| broken | SQLite calls it malformed though all of it can be read |
| wrong | it opens with something else in it, or it has lost what was told as done, or the older program doesn't find the same, or something is left in the ciphertext folder that no volume has |
| SQLite alone | broken or wrong, but so it is without encryption. Only with `synchronous=NORMAL` and a rollback journal, where SQLite syncs the journal once and its checksum looks at every 200th byte. It is tried: the same files are made without encryption, with every block that can't be read in each version that may be there |
| stuck | no answer in a minute; counted as wrong. The report says what each thread of the program and of SQLite was waiting for |

What is expected (`-expect`): of a **safe** program that no state with pages
of 4,096 bytes and more is refused, broken or wrong, none with smaller pages
wrong or broken, and no step makes more syncs than promised. Of **today**'s that
some are refused, or this judge is blind. `auto`, the default, takes a program for safe when it keeps an undo
log for SQLite's files. One that can (it has `-xbin-no-undo`) is judged with it,
and with `-no-undo` without, which is how xbind mounts volumes unless
`XBIN_VOLUME_UNDO=on`: a change of the patches needs both. The exit code is 1
when it isn't as expected.

Two things are known. When a file gets shorter, gocryptfs cuts off the last
block and writes its beginning anew, and what was in it is gone for that
moment. For databases with pages under 4,096 bytes that is only reported. For
a log that SQLite cuts to `journal_size_limit` it is a fault that costs commits
which were told as done, and is excused for a program of today only.

At the end some files are written without any cut at all: one is shortened by
its name and then written on through an open file, others are emptied by
their name and written anew while somebody reads them. A safe program loses
none.

xbind's own part is copied here and not run: what it does with a ciphertext
folder before it mounts it (`ensureInit` in `program.go`, after
`internal/resenc`). A change there belongs here as well.

## What is assumed of the disk

The file system has a journal, as ext4 (`data=ordered`, its default) and xfs
have. [disk.go](disk.go) says it in full, with the places in the kernel's
sources. In short:

- Each page of 4,096 bytes of a file gets to the disk at any time after the
  write, in any order. After a cut it holds what it held at the file's last
  completed sync, or anything it was given since. A page that was there
  before may be new in some of its sectors of 512 bytes and old in others.
- Creations, renames, removals and truncations are there in the order they
  were made: never a later one without an earlier one. A sync of a file
  brings all of them up to the file's own last change.
- A file's new length and its new data come independently: it may be long and
  hold zeros, or be short though the data was written. Neither is there
  without the names that were made before the write.
- What a truncation gave back doesn't come back once the truncation is on the
  disk. The page it falls into is zeroed from there on by a write of its own,
  which may arrive before the truncation does.
- A state counts only if ext4 alone or xfs alone can leave it. ext4 is two
  here: since Linux 6.16 it has large folios and notes some lengths later.

Each state says in words what is missing in it and which of them leaves it.
`minifs_test.go` holds all this against small file systems that do step by
step what ext4 and xfs do: what they leave and what the model lists must be the
same, in both directions (`TORN_SCENARIOS=3000 go test -run Miniatures .` for
a long comparison). In December 2026 it was also held against the kernel's own
ext4 and xfs (Linux 7.2), all workloads with all settings, in a virtual machine
whose disk was cut off between two of its writes, at 75,000 places: what was
found afterwards was in the model each time.

A kill of the program is the same with nothing missing, and one that hits it
in the middle of a write leaves the write's first pages.

Where a recording is too large for all states, each kind of cut (by file, place
in the file, step of the workload, and whether one thing is missing or one is
there alone) gets an equal share, spread evenly over the recording. The choice
is the same each time; the recordings differ a little, because the kernel
writes mapped pages when it likes.

## What it doesn't cover

- File systems without a journal, `data=writeback`, `nobarrier`, drives that
  lose what they said was flushed, network file systems.
- `journal_mode=OFF` and `MEMORY`, `synchronous=OFF`, transactions over several
  databases (`ATTACH`), a mapped database (`mmap_size`), hard links, special
  files.
- Pages of 512, 2,048, 16,384 and 32,768 bytes.
- Homes and what else isn't a tile's volume: they are mounted another way
  (`-xbin-fuse-fd`).
- Times of files, but for the old release in between: all files of a state are
  equally old.
- What a program does after hours: each of these volumes lives for seconds,
  and gocryptfs runs without garbage collection (`environ` in `program.go`
  says why).
- Damage from anything else than a cut or a kill.

## The files

`record.go` the recording file system, `watch.go` the two calls it isn't told
of; `disk.go` what a disk may hold; `cuts.go` which states are made and what
each may hold; `workloads.go` what the databases go through; `session.go` a
workload while it is recorded; `judge.go` one state opened; `blocks.go` which
blocks can't be read, and the same state without encryption; `others.go` files
beside the databases; `program.go` gocryptfs as xbind starts it; `sqlserve.go`,
`helper.go` SQLite in a process of its own; `apart.go` the
namespaces; `run.go`, `report.go`, `keep.go`, `main.go` the run and its answer;
`uncut.go` file work without a cut; `wrongcure.go` two cures that are known to
be wrong, to see that they are found.
