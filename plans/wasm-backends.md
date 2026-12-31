# WebAssembly backends

> Status: live, a plan (2026-12-30, third version, after ten reviews). Step 0 is built (2026-12-31, D446 to D462, [wasm/08-now.md](wasm/08-now.md)), nothing of WebAssembly is. What the owner has to decide is in §6.

The owner, 2026-12-30: "a wasm backend/sandbox mode. Wasm backend ideally can have the same codebase as Namespace backend, but is waay lighter.
Today a namespace based backend uses 32MB of ram, the idea with wasm sandboxes is that they can use kilobytes of RAM, targetting millions of 'warm/tepid' backends per
server, each serving 0.1~1 reqs/s."

He named wasmtime, compiling ahead of time in a sandbox, one stack reused by each executor, preemption out of wasm's guarantees or by something Linux offers, an EEVDF of our own only if it takes one, interfaces broad enough for the agent tile, code written as
today (SQLite replaced and other such tricks), executors that can have threads, 64-bit memory and SIMD, and the tiles' boundaries held by our runtime instead of namespaces.

## 1. The answer

**It works. It pays from some thousands of people whose backends are warm at the same time on one server. Below that, today's backends are light enough once a few things are repaired.**

*Proposed*: step 0, the repairs, now: 1,500 lines, no WebAssembly. (Done. It came to seven times that, and the figures below were reckoned in the same way.) The WebAssembly way when a server is to hold more people than that, and then to the end of step 3 (15,600 lines more), because stopping before it isn't worth it. Nothing is built until you say so.

**The 32 MB.** A tile with a database takes 30 MB on this workstation: 13 the process that encrypts its volume, 5 the backend's own memory, 11 its program, mapped from the file, 1 in the kernel. Of the first 18, 11 are *huge pages*: here and with Debian's kernels every process gets memory in pieces of 2 MB, and a small Go program hardly fills them. Ubuntu's don't do that, so servers with it are lighter already
(`cat /sys/kernel/mm/transparent_hugepage/enabled` says `[always]` or `[madvise]`).

**What one more person on a tile costs** while their backend is kept ready ("warm": they asked for something in the last minutes):

| | a small tile | a tile with a database | the agent tile |
|---|---|---|---|
| today, with huge pages (here, Debian) | 5.7 MB | 20 MB | 44 MB |
| today without them (Ubuntu) | 2.7 | 9 | 24 (26 measured in October) |
| **step 0: repairs** | **2.7** | **7** | **21** |
| 1 and 2: the tile's people share one process, as WebAssembly | 1.5 | 7, native until 4a | 21, stays native |
| **3: put away as what they differ by from a fresh start** | **0.02 to 0.3** | the same; with 4a 4 to 5, the volume's process | the same |
| 4b: one storage service for all volumes | the same | **0.1 to 0.5** | (step A) 23 in use, 1 while quiet |

After twenty requests, volumes five minutes after their last use; the row of step 3 goes from the first request to the twelve thousandth (0.1 after twenty). xbind's own share comes on top: 92 kB while a page of theirs is open, 19 kB while their kv file is. A tile in Go that nobody shares gains nothing in memory: in a process of its own WebAssembly is as heavy as a native backend is after step 0.

**A million.** A prototype of the executor with all that belongs to it, behind a small front in xbind's place and without kv, databases or files, held a million Go backends, each with a state of its own, 200 different programs with 5,000 people each, and answered 100,000 requests a second for 200 seconds: median 0.2 ms, p99 about 1 ms, on 19 to 28 % of this machine (reckoned from the 45 cores it had). 345 million
answers were compared with what that backend must hold; 136 were wrong, all in two early runs, from two faults that were found and mended; since then none. A killed process lost the requests it was running; its other 5,000 people's states were there 15 ms later.

- *Memory*: 12 GB with one request each, 55 GB after 21. That build had 32-bit integers and everybody copied from one picture. As this plan builds it, reckoned: 17 to 45 GB, 76 to 104 GB, and **260 to 290 GB after a day and a half**, because states grow with what people keep in them.
- *Processor*: that build marked each store, which is step S here. With marks this machine ends, reckoned from 45 cores to 96, at about 360,000 requests a second with states in use and half a million with fresh ones. By comparing, as step 3 begins, it is more like 240,000 to 340,000, so a million at 0.1 takes 30 to 40 % of it; that hasn't been run. **At 1 request a second: no**, either way.

**The agent tile**, its source unchanged, ran as WebAssembly under a real xbind through seven browser passes: 233 of 233 checks, 170 of them its own. So the interface is broad enough. But it doesn't get lighter: 23 MB in use against 12 natively. It is the test of the interface, not a user of it.

**Who would use it first**: of the tiles that ship, nobody. Two run once for each person, the agent and `scm-github`. It is for tiles still to be written, and for servers with very many people.

Measured twice, by different people: today's backends and volumes with and without huge pages, the smaller buffers, the 1.5 MB, the million (the first minute again), the agent tile. The cells with a volume are sums of these; the rows of steps 3 and 4b are reckoned. Figures and conditions: [01-measurements.md](wasm/01-measurements.md).

| asked | what it comes to |
|---|---|
| the same code | **yes**: one source, two builds, and back at any time. All 16 Go backends of the repository compile; ten run with step 1, one needs SQLite (4a), the agent tile step A. Four can't: they start a program, take TCP from outside, or route packets in the kernel |
| kilobytes | for one of many people on a tile, from step 3 on: 17 to 45 after the first request, 76 to 104 after twenty, 260 to 290 after twelve thousand (reckoned; a lighter build had 13, 59 and 190) |
| millions, each 0.1 to 1 request a second | a million at 0.1, with steps 1, 2, 3, 4b and 5. Not at 1 |
| the tiles' boundary is the runtime's | *proposed*: only between the people of one tile. A process for each tile costs 4 to 9 µs a request and 1.5 MB a tile, and the kernel keeps limits, crashes and accounts |
| cheap preemption without instrumentation | **yes, by signals**: 2 to 3 µs when it happens, nothing otherwise. wasmtime's own ways cost Go programs 14 to 18 %; its new cheap one (3.5 to 5 %) isn't finished and does nothing in version 52. A counter in the code: 142 % as your library writes it, 48 when wasmtime inlines it |
| "preempt me after a while" from Linux | exists (`timer_create` for one thread), 0.6 µs each time it is set; one watching thread does the same for 1 ns |
| an EEVDF of our own | **no**: a thread for each guest that runs, and the kernel's EEVDF shares out |
| compiled ahead, in a sandbox | yes: a process for each module that reads one thing and writes one thing, with limits before and after. 7 to 11 s of processor time for a small tile; the native build serves meanwhile |
| one stack for each executor | yes, and an instance at rest has none |
| quick switch, quick loading | exchanging two people 11 µs with marks and about 30 by comparing when all is in the caches, up to 95 when many take turns; a program is there in 0.3 ms |
| code and states on disk | the kernel drops and reads code by itself. States on disk gain nothing at these rates |
| threads, 64-bit memory, SIMD | the engine can; Go makes no threads and no 64-bit memory, so no step brings them |

**What it doesn't do**: start programs, take TCP from outside, UDP, gRPC, cgo, `mmap`; more than one processor for an instance; Node and Python at first; arm64 at first. Go code runs 3 to 7 times slower than natively, 2 to 3.5 with Go 1.28 (February). There is no debugger and no processor profile in it: for those a tile runs natively, one click.

**Who else has done it**: nobody all of it. wasmCloud holds 1.42 million instances of one program without a state in one process, by its own words not for people who don't trust each other. The Internet Computer runs up to 93,000 different programs with state on a machine, on wasmtime, a process each, at some milliseconds a request. There is no library to take.

## 2. How it works

```
 browser ── HTTP ──► xbind ── HTTP on each person's socket, as today ──► executor of the tile (Rust, wasmtime)
                      │                                                   ├─ step 2: an ordinary instance for each person
                      │                                                   ├─ step 3: a few instances, and each person as
                      │  today's gateway, network and folders ◄───────────┤          what their memory differs by
                      │                                                   └─ a thread for each that runs
   save ──► go build (confined, as today) ──► .wasm ──► compile box (locked, thrown away) ──► machine code, only ever mapped
```

- **The executor stands where the tile's program stands today**: the same namespaces, cgroup, sockets, network and folders. So up to step 5 nothing about who may do what changes, and xbind reads nothing new but a small control socket. ([09](wasm/09-xbind.md))
- **The guest is ordinary Go**: the stock toolchain with an overlay over about a dozen of its files, the SDK's own side, a SQLite driver at modernc's path. It returns to the executor whenever nothing in it can run; then it is its memory and two numbers. ([02](wasm/02-guest.md))
- **Six calls of our own beside WASI 0.1**, not the component model, which takes four times as long for a request and has no WebSocket. ([04](wasm/04-interface.md))
- **Step 2 is an ordinary wasmtime instance for each person**: 1.5 MB, and no code of ours copies anybody's memory. It is there to get people sharing a process right.
- **Step 3 keeps a quiet person only as what their memory differs by from a fresh start**, in pieces of 64 bytes: copied in before a request, what changed copied out after it. That is where kilobytes come from, and where our code stands between people. ([03](wasm/03-executor.md))
- **People apart**: one word gives each person a process again. It is also the way out when the engine has a hole. ([06](wasm/06-boundary.md))
- **A tile asks with one word** in `xbin.json`, and where it can't be it runs natively. ([10](wasm/10-tiles-and-people.md))

## 3. The steps

| | what | lines | when |
|---|---|---|---|
| **0** | **repairs, no WebAssembly**: huge pages off, volumes closed when nobody uses them, no build where nothing changed, databases that survive a power cut, … | 1,500 | **now.** An installation with 50 tiles and 20 agents, everything in use, goes from 1.8 to 1.1 GB (on Ubuntu it is there already); a new tile's first build takes half a second instead of 23, a stopped tile answers in 40 ms instead of 130 |
| **1** | the path: guest, build, compile box, executor with one instance | 7,500 | with 2 and 3, switched off until then |
| **2** | a tile's people share a process | 5,700 | the same |
| **3** | **put away as what they differ by** | 2,400 | when some thousands of people are warm at once on a server: 2.7 GB for each thousand on a small tile become 0.1 to 0.3 |
| **4a** | SQLite, native in the tile's process, by a driver of ours | 2,000 | with 3, for tiles with databases: then nearly every Go tile fits |
| **4b** | one storage service for all volumes, and for kv | 4,500 | when about a thousand volumes are in use at once, or a hundred thousand people use kv (sooner on a slow drive: each write is two syncs today) |
| **5** | very many through xbind: a binary protocol to the executors instead of HTTP, several processes that take requests, lists in pages | 5,000 | when xbind is what is full: some tens of thousands of requests a second |
| **S** | one copy of Go's library for all tiles; marks before stores (300 of the lines) | 2,200 | when more than sixteen different tiles are busy for each eight cores |
| **J** | JavaScript tiles, on one small engine | 2,500 | by how many tiles are Node (§6, 5) |
| **A** | the agent tile in it | 2,000 | when its wall is wanted; not for memory |

Everything is 35,300 lines, a third of it Rust; tests are half as much again. Packages and the gate of each step: [11-releases.md](wasm/11-releases.md).

**Before step 3 is built**: the prototype for 72 hours in a virtual server with two processors and 4 GB, with states ten thousand requests old, driven into its memory limit and given three times the load it can take. An earlier build of it broke down at 100,000 requests a second once states were some forty requests old, and nothing has run longer than minutes.

## 4. What was decided, and against what

| question | chosen | instead of |
|---|---|---|
| to carry more people | repairs, then WebAssembly to step 3 | **quiet native backends packed by the kernel into compressed swap**: 150 lines, about 1 MB for a quiet person on a small tile, the next answer after 1 to 3 ms. Tried for minutes. It comes first if memory gets short before WebAssembly is there |
| runtime | wasmtime 48, the long-term line, as released | V8 (7.5 MB an instance), wazero (3 times slower), WAMR, one of our own on Cranelift |
| standard | core modules, WASI 0.1, six calls | WASI 0.3 and components: 136 µs instead of 36 a request |
| who shares a process | *proposed*: the people of a tile, at most 900 to a process | all tiles in one: saves 4 to 9 µs and 1.5 MB a tile, and one escape is everybody's |
| at rest | the 64-byte pieces that differ, found by comparing | an instance each (1.5 MB); page tables, userfaultfd, soft-dirty bits (at least twice as slow); a new instance for each request (no state, no streams, no timers); states on drives (a drive is worn out in nine months) |
| what a request changed | by comparing with the picture, which relies on no other code | a mark before each store, your kind of instrumentation: 8 to 12 % of a small request, 41 % of a sort, five times quicker to find; later, when the load asks for it |
| the way in | HTTP on today's sockets, a binary protocol when the front is full | that at once: 30 µs a request less, 57 with a rewrite, and xbind takes over network, names and tokens |
| TLS | the guest's own, with the executor's ciphers | the host's: a tile's own certificates and checks would be lost in silence |
| SQLite | native in the tile's process, our driver at modernc's path | inside each tile: 3 times the compile, no locks |
| encryption | a gocryptfs for each volume, lighter and closed when idle; later one service in the same format | one gocryptfs for all: saves 1 to 2 MB a volume after step 0, and when it dies every tile with files has to be started again |
| integers | 64 bits, as tiles are written | Go 1.28's 32-bit mode: a third less memory, and `int` overflows in silence |
| long computations | nobody's request is ended for taking long; it is shown, with `Stop` | a limit |

## 5. What it costs us to have it

- **From step 2 on a hole in wasmtime is our emergency.** Since 2021 it had five that would have concerned us, three of them in the last ten weeks. As far as the advisories tell, three rules of ours would have stopped all five before any update; nobody tried it. The answer to one is "people apart" for everybody, by one switch, until the fix is there.
- **People who share a process share caches too.** Somebody who may only *use* a tile could, with great effort, learn something about others on it. Nothing stops that but "people apart".
- **From step 3 on, the code that takes one person's memory out and puts the next one's in is ours.** One forgotten byte is another person's data. It compares with the fresh start each time and checks all of it every thousandth time, in production too.
- **Two repairs of step 0 (volumes, databases) and step 4b are the places where a mistake loses people's data.**
- **An overlay over Go that moves with each Go version**, with step S a linker too. The way out is always there: the native build.
- **A second language**: about 11,000 lines of Rust in the end, 2,000 today.

## 6. To decide

1. **Step 0 now?** Yes ("Let's keep the plan, execute Step 0 for now", 2026-12-30), and done. What was asked: *Proposed: yes*, all of it. One part you should know of: **a power cut can leave an encrypted database that no longer opens, today**, on ext4 and xfs. Of the states a cut can leave, one in fourteen with a rollback journal, one in two with a write-ahead log, which our documentation tells everybody to use. A small cure in our gocryptfs (120 lines, tried) mends what the agent tile does; a
   journal of our own there (250 lines, one more sync for each commit) mends the rest, right after it. The quick cure that comes to mind would open some databases that are wrong without a word.
2. **WebAssembly: how many people at once is one server to hold?**
   - *Up to some thousand*: step 0 is enough. Each thousand take 2.7 GB on small tiles, 7 with databases.
   - *Up to about a hundred thousand*: 0, 1, 2, 3, which are 17,100 lines, for tiles that keep their state in kv; 23,600 with databases and files (4a, 4b).
   - *A million*: 26,600 lines, 28,600 with databases (and 5).

   *Proposed*: not before a server with more than some thousand people is in sight; from step 0 on `bx doctor` shows how many are there at once and how many were turned away. If you want it sooner because that is where xbin should go, the order is the same.

3 to 5 need an answer only when you go past step 0.

3. **Who shares a process?** You wrote: the runtime holds the tiles' boundaries. *Proposed*: only between the people of a tile, and only where its `xbin.json` says so, until it has run on your servers for some weeks. *For*: the kernel's limits and crashes stay for each tile, and an escape reaches one tile. *Against*: 1.5 MB for each tile in use, so ten thousand different tiles are 15 GB; then the tiles of one owner
   can share, or are JavaScript.
4. **May xbind look once a day whether its engine has a hole?** It reads a signed file beside the releases and sends nothing about the server. *Proposed*: on from step 2, with a switch. Servers are updated by hand, and without it nobody hears of one. It takes a signing key, the first one of the project, that you keep: today a release has only a checksum beside it.
5. **JavaScript: first, last or never?** `bx ls` shows each tile's runtime. A small Node backend holds 14 MB of its own after step 0 and would hold about 1.5 on a small engine (reckoned), with nobody sharing anything. *Proposed*: from some thirty Node tiles on a server it comes before the rest: 6,750 lines beside step 0. *Against*: "Node" is then `http`, `fs`, `path` and `fetch` written by us, and a tile that imports more stays as it is.

## 7. The parts

| | |
|---|---|
| [01-measurements.md](wasm/01-measurements.md) | every figure and its condition, what was not measured |
| [02-guest.md](wasm/02-guest.md) | how a Go tile stays as it is |
| [03-executor.md](wasm/03-executor.md) | instances, threads, preemption, putting away, crashes |
| [04-interface.md](wasm/04-interface.md) | the calls, the way in and out, who asks |
| [05-storage.md](wasm/05-storage.md) | SQLite, files, the storage service |
| [06-boundary.md](wasm/06-boundary.md) | who shares a process, how good the wall is, limits, what gets weaker |
| [07-shared-code.md](wasm/07-shared-code.md) | one copy of Go's library for all tiles |
| [08-now.md](wasm/08-now.md) | step 0 |
| [09-xbind.md](wasm/09-xbind.md) | place by place, and what in xbind grows with the number of backends |
| [10-tiles-and-people.md](wasm/10-tiles-and-people.md) | the words in `xbin.json`, what is shown, compatibility |
| [11-releases.md](wasm/11-releases.md) | packages, sizes, gates, tests |
