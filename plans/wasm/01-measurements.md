# WebAssembly backends: what was measured

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

Twelve studies in two rounds and ten reviews, all on 2026-12-30, each with programs that run. Reports, programs and raw results are kept outside this repository. The machine: Threadripper PRO 7995WX (96 cores, 192 threads, 12 L3 groups of 8 cores), 754 GB, Linux 7.2.15, huge
pages given to everybody; Go 1.27.5 unless said, wasmtime 52.0.1 and 48.0.12. It is somebody's workstation and never quite quiet; runs that others disturbed were repeated.

"µs" is time of one processor thread for a request, unless it says latency. **2×**: run a second time by somebody else, with the same programs or their own.

## 1. A backend today, and what huge pages do to it (2×, four programs)

Four processors, twenty requests, volumes five minutes after some work. "Own memory" is what the kernel can't drop.

| | huge pages for everybody, as here | off for the process |
|---|---|---|
| small Go tile: own memory | 4.6 MB | **1.6** |
| tile with SQLite | 5.2 | **2.1** |
| agent tile, fresh; after twenty requests | 14 to 15; 16 | **11 to 12**; 12 |
| an encrypted volume (gocryptfs) | 13.4 (20 to 23 right after work) | **5.4** (9 to 10) |
| … with buffers of 128 kB instead of 1 MB, and four processors (2×) | | **3.5 to 4.6** (5.7) |
| one more person of the small tile, in namespaces and a cgroup of its own | 5.7 | **2.7** |
| a small Node backend | 15.5 | 13.7 |

- 1.0 MB of the row "one more person" is the kernel's; 0.4 of that is there because the machine has 192 processors.
- Beside that each different tile has its program's pages in memory, 6 MB for a small one, 11 with SQLite. The kernel can drop them; 200 requests touch 1.2 MB of them.
- Right after a thousand requests the small tile holds 9.8 and 6.7 MB.
- A request costs the same with huge pages off: 22 µs for a small tile, 124 for the agent tile, a synced write to a volume 42 against 40. A large heap pays: at 600 MB a map lookup takes 110 ns instead of 102, filling 4 GB 1.6 s instead of 0.3.
- With all 192 processors a small tile holds 15 MB, 7 with huge pages off, 1.9 when Go is told to use sixteen.
- **Ubuntu's kernels give huge pages only to programs that ask, so servers there have had the right column all along.** The one server measured (October, Ubuntu, four processors): 26 MB for one more person's agent, its two volumes 16 of them.
- Packed by the kernel into compressed swap (tried for minutes): a quiet small tile's own memory 1.6 → 0.1 MB, the agent's 12 → 1.2; the next answer after 0.7 to 3 ms.
- A request: 260 to 330 µs, half in xbind. A cold start: 131 ms, 90 of them a `go build` that finds nothing to do. A new tile's first build: 23 s of processor and 94 MB for Go's library, 22 s and 58 MB more for SQLite's.
- It ends at about 1,000 FUSE mounts (seen at 992) and at 10,000 running backends (a thread of xbind's each).

**An installation with 50 tiles (30 small, 20 with SQLite), 20 people's agents and 60 volumes, all in use at once**, reckoned from the table with the programs' pages: 1.8 GB where huge pages are for everybody; 1.1 with them off, which is also what an Ubuntu server has today; a little less with the smaller buffers.

## 2. An ordinary wasmtime instance for each backend (2×)

| a small Go tile, huge pages off | memory, all counted | a request |
|---|---|---|
| **each ran its own start** (a thousand in one process) | **1.5 MB** after 3 and after 20 requests, 1.8 after 100 | 43 to 47 µs on one thread |
| all copied from one picture taken after `main` (100,000 in 16 processes on 16 cores) | 0.40 after 5, 0.55 after 20, 0.95 after 100 | 68 µs, 233,000 a second |
| our slots, comparing, from the same picture | 0.08 (0.03 the state, most of the rest room in the test's store) | 72 µs, 223,000 a second |

An instance keeps every page its own start has touched. The agent tile with a start of its own: 21 MB of pages and 1.7 of the engine's tables, before any collection; natively 12. One process ends at 32,000 instances (addresses), at about 990 with the wide guards of [06-boundary.md](06-boundary.md).

## 3. A million, put away as differences (2×, the first minute)

A load generator, **a small HTTP front in Go in xbind's place**, 200 processes (one for each tile, locked, in a cgroup of its own), 5,000 people a tile, each with a map of 1,000 items it changes. No kv, no database, no files. 45 cores, a limit of 16 requests at work for each L3 group. **Go 1.28rc1 with 32-bit pointers; everybody copied from one
picture taken after `main`; marks before each store; each tile's functions in the order in which requests use them; wasmtime 52.0.1 with two hooks of ours.** Every answer compared with what that backend must hold.

| | latency p50 / p99 / p99.9 | front | executors | states, executors, kernel |
|---|---|---|---|---|
| one request each | | 37 µs | 128 µs | **12.3 GB** (13 kB each) |
| 100,000 a second, first 50 s | 0.20 / 1.2 / 2.4 ms | 42 | 153 | 26 GB |
| the same, 150 to 200 s (21 requests each) | 0.22 / 0.81 / 1.2 ms | 39 | 199 | **55 GB** (59 kB each) |
| then as fast as it goes | 0.56 / 2.2 / 3.0 ms | 39 | 331 | 170,000 a second |
| fresh states as fast as it goes (other runs) | | 36 | 192 to 232 | 221,000 to 245,000 a second |
| five million, each asked once in 50 s | 0.18 / 0.82 / 1.4 ms | 39 | 142 | 59 to 85 GB |

- 3.8 GB of code and pictures in the page cache come on top.
- **From 45 cores to 96, reckoned**: it ends at about 360,000 requests a second with states in use, half a million with fresh ones; 100,000 are 19 to 28 % of the machine.
- **By comparing instead of marks**, as step 3 begins, it has not run with the million. With one tile and a thousand people the executor took 172 µs a request in place of 105 (finding the changes 86 in place of 17), and one thread did a third fewer; so the ends are more like 240,000 to 340,000.
- **States and cost still grew when it ended.** After 108 requests a state is 80 kB and a request costs the executor 264 µs; after 12,000, a day and a half at 0.1 a second, 190 kB.
- With 64-bit integers a state is 38 % larger (59 % packed); a start of one's own for each person adds 28 kB (6 packed). So this plan's build has, reckoned: 17 to 45 kB after the first request, 76 to 104 after twenty, 260 to 290 after 12,000.
- **An earlier build of it broke down at this very load**, with Go 1.27, states some forty requests old and no limit on requests at work: the median went to 3 to 7 seconds and stayed there. With the limit: not seen, but nothing ran longer than minutes. At 200,000 a second a limit of 16 gave the best p99 (3 to 4 ms), 12 and 24 were worse than none; one series, on a disturbed machine.
- 345 million answers over all runs; 136 wrong, all in two early runs with stops by signal ([03-executor.md](03-executor.md)). In the repetition 5.6 million, none.

| | what the others notice, p50 / p99 (stops by signal on) |
|---|---|
| nothing going on | 0.18 / 1.02 ms |
| endless loops, ten in ten tiles or ten in one | 0.19 / 1.07 |
| a guest that fills its memory 490 times a second; 3,600 crashes a second | 0.19 / 0.84; 0.20 / 1.01 |
| 10,000 requests at once for one tile | 0.18 / 5.4 (2.5 without them) |

| under 100,000 requests a second | lost | the tile's requests wait |
|---|---|---|
| `kill -9` of a tile's process | the 1 to 6 requests that ran; the states at rest are there | 13 to 21 ms |
| another version of the engine (52.0.1 ↔ 48.0.12), 53 times | nothing | 11 to 22 ms |

- **At its memory limit such a process does not recover by itself**: the states lie in memory that xbind holds, the kernel's kill frees nothing, and each next process is killed too (tried).
- **Comparing asks the kernel which pages to look at.** The prototype asked by counting minor faults; a page whose picture had been put out to swap comes as a major one, and would have been left to the next person (200 of 200 missed, tried).

## 4. A request costs cold machine code

| tiles that share 8 cores | 1 | 4 | 8 | 16 | 32 | 64 | 200 |
|---|---|---|---|---|---|---|---|
| the executor, µs, Go 1.28 | 51 | 55 | 61 | 72 | 119 | 156 | 190 |
| Go 1.27, another layout | 85 | 97 | 114 | 150 | 213 | 279 | 316 |

- 200 different programs on 40 cores: 142 µs in the executor. The same 200 processes with **one** program: 73, which is the most that sharing code could bring; with the front 181 and 111. With 16 tiles for each 8 cores: 78.
- Between two small Go tiles 99.6 % of the code are the same functions and 1 % of the bytes are the same.
- With the common part in a module of its own (2×), instances of different tiles in turn on one thread, µs:

| different tiles | 1 | 16 | 64 | 1,000 |
|---|---|---|---|---|
| each its own whole module | 18 | 58 | 177 to 185 | 181 |
| on the base | 18 | 22 | 24 | 47 |

| | whole module | on the base |
|---|---|---|
| a small tile's own code | 14 MB of wasm, 25 compiled | 0.3 and 0.6 (mean of 14) |
| a process of its own, light tile / with 1,000 items | 12.3 / 13.2 MB, some 10 of it code the kernel may drop | 2.4 / 3.8; forked from a parent 1.1 / 2.6 |
| from a save to machine code | 0.74 s on 16 cores, 11.4 s of processor | 0.18 s, 0.43 s |

A small tile whole on one core with both its threads: 4.5 s, 8.5 of processor, 260 MB. The agent tile: 75 s of processor, 2.6 GB.

## 5. Preemption

| to stop a guest in the middle | costs every guest, always | costs when it happens |
|---|---|---|
| **a signal, no change to the code** | 0 | 2 to 3 µs |
| wasmtime's epochs / fuel | Go 14 % / 18 (all programs 10 / 13) | 0.1 to 3 µs |
| wasmtime's "MMU interruption" | 3.5 to 5 %, in a branch; the switch in 52.0.1 does nothing | 4 to 6 µs |
| a gas counter in each block, as `fvm-wasm-instrument` puts it | 142 %; 48 when wasmtime inlines the call | |

- In a test of its own 363 million stops at any instruction, 11 different guests: every result right. In the joined system two early runs with 320,000 stops gave the 136 wrong answers; all others, 1.7 million stops, none.
- A guest *ended* by a signal, wasmtime as released: 50,000 of 50,000.
- A woken thread beside a busy one waits 2.0 ms (p99), 75 µs when it has asked for short slices (Linux 6.12).
- Simulated, 2,000 guests that never stop and 70 % load besides: an ordinary request waits 68 ms first come first served, 14 with an EEVDF, 0.028 with two queues. With ten such guests there is no difference.
- "Preempt me after a while": `timer_create` for one thread, 0.6 µs each time it is set.
- Goroutines take turns when the host writes one word into the guest's memory now and then: 6.4 million times from a timer signal, every result right, 21 to 25 % quicker than with epochs.
- A mark before each store, to tell what a request changed: 8 to 12 % of a small request, 41 % of a sort.

## 6. In and out

| a request to a small Go guest, everything included | |
|---|---|
| WASI 0.3 and the component model | 136 µs |
| a core module with six calls of our own | 36 µs |

- HTTP parsed in the guest: 22 to 30 µs and 23 kB a connection more.
- xbind's own part of a request: 88 µs as today, 66 with frames behind the same `ReverseProxy`, 39 when the handler writes the frame. With a guest behind it about 84 in place of 114, and 57 (reckoned).
- A unix socket, both sides: 12 µs at 100,000 a second over eight sockets, 29 at 1,000. In the joined system the executor's side alone 14, nearly all of it waking.
- An open page's event stream costs xbind 92 kB; an open kv file 19 kB.
- 35 checks of the interface, with Go 1.27.5 and with 1.26.3, which servers build with.

## 7. The guest

- All 16 Go backends of this repository compile for wasm, 14 with nothing added; 12 can run there. Traefik starts a program, the SSH tile takes TCP from outside, egress-approver and netrouter route packets in the kernel.
- The agent tile's source unchanged under a real xbind (2×): seven browser passes, 233 of 233 checks: 170 its own, 23 the bridge's and webhooks', 40 the SSH terminal's. Not run: some twenty more passes, among them those with an agent for each person. HTTP was parsed in the guest, over today's socket. Its own suite in wasm: 1,458 of 1,497.
- Go code: 3 to 7 times slower than native, 2 to 3.5 with 1.28. SHA-256 13 times (native again as a call of the host), AES-GCM 190, an RSA signature 6. In wasm Go asks a server for ChaCha20 first: a handshake 3.5 ms, a megabyte 8.8, natively 0.7 and 0.7.
- Root certificates, time zones and content types are missing there: Go reads them from files.
- JavaScript on QuickJS: an instance changes 0.25 MB. Nobody has measured a whole tile in it.

## 8. SQLite and files (in memory, where a sync costs nothing)

| | today: from Go, on the mount | called by the host, on a volume of its own: as wasm / native | from a Go guest, SQLite as wasm beside it, on a volume of its own, one run |
|---|---|---|---|
| read by id | 11 µs | 1.1 / 0.6 | 5 |
| insert in a transaction | 731 µs (76 without the mount) | 18 to 36 / 14 to 33 | 48 |
| 10,000 rows | 4.3 ms | 1.3 / 0.8 ms | 19 ms, nearly all of it Go in the guest |

- Native SQLite in the executor, on today's mount and called from a guest, wasn't measured; the mount's 650 µs stay.
- The agent tile's own tests natively with our driver in modernc's place: 1,943 pass with either.
- A service with one log: 250 kills in the middle of writing, 56,111 transactions told as done, none lost.

**What a power cut leaves of an encrypted database, today** (2×): gocryptfs rewrites whole blocks where SQLite wrote a few bytes, and a block that was cut is an error. Every state a cut can leave was made from a recording of all writes and opened with SQLite:

| | rollback journal, pages of 4,096 bytes and more | write-ahead log |
|---|---|---|
| states | 34,883 | 5,487 |
| don't open today | 2,489 | **2,681** |
| don't open with the narrow cure of [08-now.md](08-now.md) | 1,963, nearly all after transactions larger than SQLite's cache | 2,645 |
| open and are wrong, with it | none | none |
| open and are wrong, if every unreadable block of a journal or log read as empty | **652** of 59,303 | **81** of 8,687 |

(States, not likelihoods. With SQLite's defaults the states of an ordinary commit all open with the cure.)

## 9. The wall

- wasmtime: 118 published advisories since 2021, 94 of them in 2026, most found by its own maintainers with language models. In the set of features Go guests need **five** in which a guest gets out of its memory: 2021, 2023, three in the last ten weeks.
- A locked executor without files and network: 0.48 MB, 22 system calls. Of 19 things an escaped guest would try 18 end the process and one finds nothing.
- Not among them, and tried since: a memory file, sealed or not, and a file in a mounted volume can be mapped as code, unless the filter refuses it or the volume is mounted `noexec`; and **from the descriptor of a folder opened outside its sandbox, code walks up with `..` to everything xbind can reach**.
- A process for each tile: 4 to 9 µs a request more at 100,000 a second in the joined system, up to 36 at twice that; 27 and 75 in two small tests where one processor changed the process at every request. 1.5 MB a tile.
- Shared code can be watched: one look tells in 81 % of the cases which of two library functions a tile on the next core uses; 51 to 53 % when each has a copy.

## 10. Not measured

Hours and days. A small server. A memory limit reached. More than 45 cores, more than one front. kv, SQLite, files and open streams in numbers. The base together with the million, comparing with the million. Real tiles of real workspaces. The agent tile's state after days. A power cut on a real drive. arm64. A second thread for a long statement of SQLite.
