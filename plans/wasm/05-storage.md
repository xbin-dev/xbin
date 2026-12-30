# WebAssembly backends: files and SQLite

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

An encrypted resource is a gocryptfs process of its own and a FUSE mount. After step 0 that process holds about 4 MB some minutes after use and 6 right after ([08-now.md](08-now.md)); it is what is left of a person's cost once their instance is small.

| | files | SQLite | step |
|---|---|---|---|
| **as mounted today** | WASI's file calls beneath the folders a backend sees | – | 1 to 3 |
| | the same | **native in the executor, on those files** | 4a |
| **one storage service** | no mount, no process, kilobytes for each volume | the same, over the service | 4b |

## A person's folder in a shared process

**Never as a descriptor from xbind.** From a folder that was opened outside its sandbox, code after an escape walks up with `..` to everything xbind can read and write, other tiles' decrypted volumes among it (tried; `openat2` binds our code, not the attacker's, and a filter can't see a path). Instead **each group of people that shares a process has a folder of its own** under `.xbin/resenc`. It is bound into the group's process once, at its start, and at a hand-over into the new version's as
well, in such a way that what xbind mounts there later appears by itself (mount propagation; tried with the real gocryptfs, also with two versions at once). It belongs to the group because a volume has one mount and one gocryptfs, and a second mount elsewhere would end the first under the version that still serves. xbind mounts a person's volume there when their instance is made and closes it by the count of
[08-now.md](08-now.md), 3; `..` ends at the sandbox's own root. **Mounted `noexec`**, or a file written there could be mapped as code (tried). Where the server's mounts don't pass on (xbind in some containers), people of
tiles with files are apart.

## SQLite (step 4a): a driver at modernc's path, the engine native

A tile imports `modernc.org/sqlite` and says `sql.Open("sqlite", …)`. The build puts a driver of ours at that path. The agent tile compiles against it unchanged, and its test suite does natively as with modernc's: 1,943 pass with either. Behind the driver is a narrow shim in C and SQLite itself, pinned, native in the executor.

- **Its locks are made for each open file, not for the process** (`F_OFD_SETLK`; tried on today's mount, also against another program's ordinary ones). In a process that people share the ordinary ones don't keep two of them apart, and any guest that reads the database as a file and closes it would drop them all. With these two people of one process, two versions at a hand-over, another tile of the scope and a Node tile
  are kept apart as today. SQLite as WebAssembly has none of that.
- **It is part of the wall from the day people share a process.** What somebody types into a tile's search reaches SQLite's own code. So its version stands in the signed list beside the engine's and is replaced by the same command; it is opened defensively (`SQLITE_DBCONFIG_DEFENSIVE`, no trusted schema, no extensions), and its file layer knows only that person's folders, also for `ATTACH`, `VACUUM INTO` and
  temporary files.
- **A statement has a size and can be ended**: at most two long ones for a person at a time, ended by `sqlite3_interrupt` where a guest would be ended by a signal; a value of at most 64 MB, a cache of at most 8, sorting in files.
- A connection holds 26 kB with a small schema, 312 with the agent tile's. A quiet one is closed: opening costs 24 µs, 620 with that large schema.
- **On today's mount a write stays as slow as it is**: of 731 µs for an insert 650 are the mount's. That ends with 4b.
- **A long statement must not hold up the instance.** Natively another request of the same person goes on meanwhile. So after about a millisecond a statement goes on in a second thread and its answer comes as an event. Nobody has tried this: it is the first thing to try.
- Not inside the guest: 21 to 26 MB more machine code for each tile and three times the compile, and no locks.
- Not carried: functions, collations and virtual tables written in Go; hooks. No builtin tile uses them; the build says so and the tile runs natively.

## One storage service (step 4b)

*Built when about a thousand volumes are in use at once*: that is 4 GB of processes, and the usual end of FUSE mounts. A process of its own (Rust) has the folders, the keys and one log for all volumes. Executors keep a cache of pages, ask for what they miss, and hand over each commit.

- **It speaks gocryptfs's format**, so a tile goes back without conversion. Checked both ways against the gocryptfs that xbind ships. Opening a volume takes 14 µs with its key at hand. **Old volumes keep their file as it is**: their key takes 0.1 to 0.3 s and 76 MB to get out, once after each unseal, and is then held in memory. Wrapping it anew would rewrite the one file without which a volume is lost.
- **One log.** A commit is one append and one sync for everybody who waits, 0.7 to 1.2 kB in place of 34 kB and four syncs. SQLite goes on, and **whatever leaves the instance waits until the log is on disk**: the answer, the bytes of a stream, calls to other tiles and outside, bus and mail.
- **The log lies under `data/`, in the file system of the volumes, always**: what fails together is whole together, also in a snapshot. Never under `.xbin/`, which our documentation tells people to leave out of a backup. On a network file system each commit waits for that; how long has to be measured before it is promised.
- **Copying the files while xbind runs is not a snapshot**, and our documentation on backups shows a `tar`. For that there is one command: the service writes everything back and then only fills the log until it is told to go on or ten minutes have passed. A volume that is being written back has a mark in its folder, so that an xbind that finds it without its log says so instead of opening it.
- **It never laps itself**: a piece of the log is used again only once what it holds is in the volumes' files and synced. A tile that writes faster than that waits, and waits for itself: each tile has its share of the log. (The prototype's log was a ring without that check.)
- A full drive: the tile gets `SQLITE_FULL`, today nothing can refuse, and what was told as done stays.
- 250 kills in the middle, 56,111 transactions told as done, none lost.
- It counts sizes as it writes, so nothing walks the workspace for quotas. Locks (`flock`, and SQLite's between two versions) are its table, dropped when an instance ends.
- kv for very many people lives there too: today each person's is a database file of its own that xbind keeps open ([09-xbind.md](09-xbind.md)).

**Who may use it.** Many volumes are opened by more than a backend: a tile's files are mounted into its tile sandboxes, another tile of the scope may be Node, blobs are served from the mount, backups and seeds read through it. A volume that has a mount can't have the service. So: **a volume goes to the service only while nothing but WebAssembly executors may open it**, which the scope's manifests and
the tile's sandbox definitions say, and whoever needs a mount later moves it back first. xbind's own readers (blobs, backup, seed) learn to ask the service. It is decided in one place, `internal/resenc`.

**What it weakens**: today each volume's key and pages are in a process of their own; then one process has all of them. It runs locked, without a network, and reads only what executors and xbind send.

**Here a mistake loses people's data** (as in two rows of step 0). Hence its own rules: the real gocryptfs is the judge in every test, in both directions; nothing stays in the log longer than some seconds, but for the pause for a copy, and nothing at all after a clean stop, because an older xbind doesn't know the log (`docs/compat.md`); power cuts are made from a recording of every write, in any order between two syncs, and some by
cutting power; one release on request before it is the usual way.

## Files

Built-in backends need almost nothing beside SQLite: `flock`, one temporary file, the tile's own folder read-only at its path. A tile's `filesystem` resource was promised as a real folder, so the ordinary calls are there from step 1 (open, read, write, sync, rename, list, stat). No `mmap`: bbolt and badger run natively.

## Found on the way: a power cut can break an encrypted database, today

gocryptfs rewrites blocks of 4,128 bytes in place. SQLite counts on a smaller write not to spoil its neighbours, and has no answer to an I/O error where it expects rubbish. A block that a power cut caught in the middle can't be read, and the database says "disk I/O error" and doesn't open. It concerns ext4 and xfs. Of all states a cut can leave, one in fourteen with a rollback journal and **half with a write-ahead
log** don't open today ([01-measurements.md](01-measurements.md), 8); what is really lost is the last transaction at most, but no program gets at the rest. The cure is in [08-now.md](08-now.md), 16 and 17; the log of 4b has none of the trouble.
