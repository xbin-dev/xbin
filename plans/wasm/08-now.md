# WebAssembly backends: step 0, repairs that pay without any wasm

> Status: implemented (2026-12-31), all eighteen rows, D446 to D462; the undo log of row 17 is built and off by itself. Part of [../wasm-backends.md](../wasm-backends.md). Below the first table is the plan as it was; what it came to stands first.

## What it came to

| | before (v0.3.111) | now | |
|---|---|---|---|
| 1 | a small Go tile's own memory 6.4 MB on four processors, 15 on 192 | **1.6 MB**, 2.0 with SQLite | D446 |
| 2 | a volume's gocryptfs 17 MB after a little work, 34 after large files | **4 to 6 MB**, 7 to 9 | D460 |
| 3 | a start with fifty tiles that have two volumes each: 100 volumes, 2.1 GB, an answer after 13.5 s | **2 volumes, 8 MB, 2.5 s**; a stopped tile's first answer 13 ms later | D452 to D456 |
| 4 | a new tile's first build 4.1 s and 94 MB, with SQLite 10.3 s and 444 MB | **0.56 s and 4 MB, 0.64 s** | D450, D459 |
| 5 | a stopped tile's first answer 129 ms | **35 ms** | D449 |
| 6 | a request to a tile with files reads the table of mounts, 0.9 to 1.4 ms at 70 mounts | 2 µs, however many there are | D452 |
| 7, 8 | with 1,000 tiles: a call from tile to tile 0.2 ms, a kv read 0.9 ms | **0.3 µs, 5.5 µs** | D447 |
| 9, 13 | people of a small tile at once with 4 GB: 10; of the agent tile: 10 | **334; 31** | D446 |
| 10 | a small answer | a fifth less of xbind's processor time | D447 |
| 11 | 1,000 backends: 1,037 threads of xbind | **38** | D446 |
| 12 | a save with 5,000 people's partitions waits a quarter of a second | nothing | D447 |
| 14, 15 | 1,000 volumes on a server, and nobody sees how near that is | 20,000; `bx doctor` and the admin's page say it | D448 |
| 16 | of the states that a power cut leaves of ordinary commits with SQLite's own settings, half don't open | all do | D460 |
| 17 | with a write-ahead log one in two doesn't | all do, where `XBIN_VOLUME_UNDO=on` | D461 |
| 18 | | AF_ALG is refused; io_uring and user namespaces are announced for the next release | D451 |

**The size was reckoned wrong, by seven times.** This page says 1,500 lines. It is 10,600 in xbin (net; a third of what was added are comments) and 3,200 in gocryptfs, and more than thirty thousand lines of tests. What was missing in the reckoning is what a thing needs when nothing may be lost: closing a volume was a constant and a count, and became a protocol of who has what, with every start, stop, reset, backup and
seal going by it; the small journal of 250 lines is 1,900. Some of it is repairs of what was wrong before and showed only now: a backup that said ok without the files, an offloaded tile that its own backup schedule deleted, a file that was lost when it was emptied while somebody read it. **The other steps of this plan are reckoned in the same way as this one was.**

**What found the faults.** Each part had an author, a judge that computes what a power cut can leave, and then somebody who hadn't written it and tried to break it. Of the faults that would have lost data, most came from the last, and two only from a new kind of program beside the database. So the undo log is off by itself until it has run for some weeks where somebody wanted it.

## The plan as it was

Found while measuring the backends of December; each stands by itself.

| | what | measured | what to do | lines |
|---|---|---|---|---|
| – | **Every sandbox held the network devices of the others**, and through them the tokens of terminals and agent sessions | up to 14 in one backend | done (D444) | |
| 1 | **Huge pages.** Where the system gives them to everybody (as here and with Debian's kernels, not with Ubuntu's), each Go process holds pieces of 2 MB it hardly uses | a small backend 4.6 → **1.6 MB**, with SQLite 5.2 → 2.1, the agent 15 → 12, a volume's gocryptfs 13.4 → **5.4**; requests and synced writes cost the same, a heap of 600 MB is looked up 8 % slower | off for backends and gocryptfs (`PR_SET_THP_DISABLE`), set where each of the two is started, not in xbind: VMs, tile sandboxes, terminals, builds and tiles with containers or GPUs keep them. Where the kernel has the form that leaves them to programs that ask, that one. On servers with more than 16 processors also a `GOMAXPROCS` of 16 for backends, which a tile can override | 30 |
| 2 | A volume's gocryptfs keeps buffers of 1 MB for each request under way, and up to 16 readers | right after use 10 → **6 MB**, five minutes later 5.0 to 5.4 → **3.5 to 4.6**, after large files 15 → 4.5 (2×). Synced writes and large files are as quick as before | 128 kB, the library's own default, in the patch of it we carry, and `GOMAXPROCS=4` for gocryptfs. Volumes of tiles that run containers keep theirs | 10 |
| 3 | A person's volumes stay mounted for an hour after their last use, a tile's until the vault is sealed; their backends stop after 10 and 30 minutes | 4 to 13 MB each, for nothing | **People's: five minutes**, one constant; xbind already counts who uses them. **A tile's: mounted at first use and closed by the same count**: every backend of the scope, starts under way, tile sandboxes, blobs, backups, seeds. Never by asking whether something has it open: an unmount succeeds although a sandbox has the folder, and the next start would end the encryption process under it (tried). **First** everything that relies on "always mounted" learns to mount and hold: the nightly backup of a tile whose volume is closed would be written without its files and without an error. And a save stops mounting everything again. Volumes from before v0.3.107 cost 0.1 to 0.3 s and 76 MB at each mount: those wait an hour | 230 |
| 4 | A new tile's first build compiles Go's library again, for each tile, and SQLite's | 23 s of processor and 94 MB, 22 s and 58 MB more with SQLite | a read-only cache of both in front of each tile's own (`GOCACHEPROG`), made once on the server in a confined run with the Go that builds. **0.5 s, 1 MB, the same binary** (Go's library tried, natively and for wasm; SQLite's in the version our documentation names, by the same rule). The helper drops what wasn't used for five days, as Go does by itself | 230 |
| 5 | A start runs `go build` though nothing changed | 90 of 131 ms | skip it when nothing that build read has changed: the tile's files, every module its `go.work` names, the SDK, `go.sum`, the toolchain, the operator's Go settings, written down at the build and looked at again at the start. That no change was *seen* is never the reason: a tile's dependency tells nobody | 150 |
| 6 | Each request to a tile with a file resource reads and parses `/proc/self/mountinfo` (`resenc.isMounted`) | 71 % of xbind's processor time at 149 mounts | `statx` of the one folder: 1.2 µs however many there are (tried: the same answers, also for a dead view) | 20 |
| 7 | A tile that calls a tile looks through all grants and copies them (`grantedRole`) | 259 µs at 1,000 grants, 2.7 ms at 10,000 | an index by caller, made again when they change | 60 |
| 8 | A kv, blob or bus call copies the map of all scopes several times (`Registry.Scopes`) | 14 µs with one, 0.55 ms with 1,000 | an accessor that returns one | 15 |
| 9 | Each request to a person's partition walks all states of the runner (`stopStale`, `partStates`); the disk monitor does, for each volume | + 70 µs at 1,000 | a map by tile and person | 50 |
| 10 | An answer is written twice (`FlushInterval: -1`) | 99 → 82 µs a request at 20,000 a second | once for answers up to 32 kB whose length is known; the others as today, or a slow answer's beginning would wait. In two places | 6 |
| 11 | Each running backend keeps a thread of xbind's (`cmd.Wait`); Go ends the program at 10,000 | read and counted | wait for a pidfd first, in Go's poller: 400 children, 11 threads instead of 403. (A backend with a network keeps one more, for its relay; so the limit is raised too) | 40 |
| 12 | A save sweeps the namespaces of the whole workspace | 5,000 partitions: about 0.1 s | on a clock, not on a save | 30 |
| 13 | How many people may use a tile at once is reckoned at 96 MB each | with 4 GB the eleventh is turned away while the ten were there in the last two minutes | count what they take, and stop the longest quiet first when memory gets short | 80 |
| 14 | At about 990 FUSE mounts no further tile with files starts (`mount_max` in `fuse.conf`) | hit at 992 | the installer raises it; `bx doctor` and the admin's page say when it is near | 40 |
| 15 | Nobody sees the numbers that call for the next steps | | `bx doctor` and the admin's page: most people at once, how many were turned away, most volumes open, the busiest minute's requests | 60 |
| 16, 17 | **A power cut can leave an encrypted SQLite database that doesn't open** | below | below | 120, 250 |
| 18 | Backends may use io_uring and AF_ALG, where kernel holes are found, and user namespaces; most terminals may not | read in the filter | refused, one release after a release that says which tiles use them (`docs/compat.md`, rule 11), but for `cap:net-admin` and `cap:containers` tiles | 80 |

1,500 lines, and as many of tests as half of that. The tests count what is walked, opened and started, not how long it takes, so a busy machine doesn't fail them.

**What people feel**: a new Go tile's first build is there at once; a stopped tile answers in 40 ms instead of 130; tiles with files stop costing half a millisecond a request on busy servers. An installation with 50 tiles and 20 agents, everything in use, needs 1.1 GB instead of 1.8 where huge pages are for everybody. On Ubuntu that is what it needs today, and it gains what the buffers and closed volumes bring. What nobody uses takes next to nothing.

## 16 and 17: databases and power cuts

gocryptfs rewrites a whole block where SQLite wrote a few bytes. If the power goes in the middle, that block can't be read any more, and SQLite, which would know what to do with rubbish, gets an I/O error. All states a cut can leave were made from a recording and opened: with a rollback journal one in fourteen doesn't open today, **with a write-ahead log one in two**. Our documentation and the instructions for agents open every
database with a write-ahead log.

**The tempting cure, every unreadable block of a journal or log reads as empty, is wrong**: in the same test hundreds of states then opened with half a transaction in them, and nobody would have been told. So:

- **16, now, 120 lines** in our gocryptfs. Three things read as empty when they can't be read, because SQLite then does what is right by itself: the first block of a `-journal`, or the 18 bytes gocryptfs writes in front of it; the first of the database itself while a journal or a log lies beside it; any of a `-shm`, which whoever opens first throws away. **The first two only when the database's pages are 4,096 bytes or more**, which is
  SQLite's default (for the database's own block the head of the journal or log says it): smaller pages share that block with others that no journal has, and the database would open with those empty and call itself whole (tried). Nothing else. Each time the file is named in the log. Five such states were opened through the real one; of 34,883 made in memory, with pages from 4,096 bytes, none opens wrong, and with SQLite's defaults every
  ordinary commit opens. It is what the agent tile needs. For the write-ahead log it does little.
- **17, right after, about 250 lines**: a small journal of our own in gocryptfs. A block of a database's log, journal or first page that is already on the drive keeps its old content until the new one is safe. One more sync for each commit. Until it is there the documentation and the agents' instructions advise the rollback journal, and a tile whose database says "disk I/O error" after a power cut is shown to the administrator with the name of the file.

**Gate for both**: every state made from a recording of all writes, in every journal mode, with pages of 1,024 to 16,384 bytes and transactions larger than the cache, opens with what the database held before or after, or gives an error, never anything else; with SQLite's defaults every state of an ordinary commit opens; and a handful of them through the real gocryptfs.

Together with 3 these are the rows where a mistake costs people's data.

## Looked at and left out

**One gocryptfs for all volumes.** It was the first idea for the largest saving. With 1 and 2 done it takes only 1 to 2 MB a volume off, and when it dies it doesn't come back by itself: each running backend and tile sandbox holds the dead view until it is started again (tried), xbind doesn't notice, and the keys of all owners would be in one process.

**Quiet backends packed by the kernel.** Where a server has compressed swap in memory (zram), a native backend that nobody has asked for a minute can be handed to it, about 150 lines: a small tile's own memory 1.6 → 0.1 MB, the agent's 12 → 1.2, and the next answer comes after 1 to 3 ms. With the kernel's part a quiet person then takes about 1 MB. Tried for minutes; Go's own collection every two minutes brings part of it back, and the
installer would have to set up the swap. It is the cheapest way to carry some thousand people more without WebAssembly, so it comes before steps 1 to 3 if memory is what is short.

**Known, and needed only by very many**: the first boot with 1,000 tiles takes 63 s (the tile-names file is written again for each); the disk monitor walks every scope every 45 s; the rest of what a save walks ([09-xbind.md](09-xbind.md)).
