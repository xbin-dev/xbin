# WebAssembly backends: the executor

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

The executor is a program of its own (Rust, on the wasmtime crate), without a compiler in it: it maps code that was compiled before. It stands where a tile's program stands today, in the tile's namespaces and cgroup.

## What it holds

| | in one process | from step |
|---|---|---|
| a tile with one instance | that instance | 1 |
| **a tile whose people share** | an instance for each person: at most 900 small ones, or fifty large, or half a gigabyte (some 340 people at 1.5 MB, many more once they are put away); then a second process. xbind picks by the person | 2 |
| **a tile's global instance, and each person of the workspace agent** | one instance, always: the first writes what people may only read and speaks for the tile, the second's token is the person at xbind | 2 |
| "people apart", and an instance that wanted more than 256 MB or was ended because its process was full | one instance | 2 |
| the tiles of one owner, by an administrator's setting | tiles, for very many small ones | 5, if ever |

The limit on people for each process bounds three things at once: what a crash takes along, how fast a process at its memory limit is back, and addresses (with wide guards 992 instances fill a process's).

## Step 2: an ordinary wasmtime instance for each person

- Made at the person's first request (0.3 ms for the engine's part, 1 to 1.5 for Go's start and the tile's own), kept while it is used, **dropped when nobody has asked for ten minutes**, as a person's backend is stopped today.
- **1.5 MB** when young, 1.8 after a hundred requests. The executor asks a guest to collect when it has grown and before a rest, or it would grow to Go's first collection at 4 MB.
- **No byte passes from one person to another through code of ours**: each has a memory that wasmtime made and wasmtime destroys. That is what this step is for: people as numbers in xbind, shared processes, limits, logs and stops are proved with it, and step 3 is compared against it, answer by answer. In memory it brings little (2.7 → 1.5 MB), so it isn't a place to stop.

**A budget, below the tile's limit.** When a shared process reaches 80 % of its part, whoever holds more than four times the usual is ended first and starts again in a process of their own, as one that wants more than 256 MB; only then are those who have been quiet longest dropped. Otherwise one person who takes memory without end empties everybody else's. If the kernel ends the process at the limit all the same, everybody in it starts anew, as one person's backend does today.

## Threads, stacks, long calls

- **One thread for each guest that runs**, started before the lock, twice the processors and at least 32. Which of them runs is the kernel's to say: they are the tile's threads, in the tile's share. A woken one waits 2 ms (p99) beside a busy one, 75 µs when it has asked for short slices (`sched_setattr`, Linux 6.12; without it, 2 ms).
- An instance has one thread at most, so one person can hold up one thread (from step 4a on up to two more, for long statements of SQLite).
- **Nobody's request is ended for taking long**, as natively. One that has used ten seconds of processor is shown in the Runtime tab with `Stop`; an end by itself is a setting, off. Only when all threads of a process are taken is the longest one ended, and the tile's log says so. The end is a signal, in wasmtime as released (50,000 of 50,000).
- **One stack for each thread**, and at rest none: a guest is called on the thread's own stack (14 ns). 8 MB of address space, so that deep recursion in Go doesn't end it; what a deep run touched is given back.
- A read or a query holds the guest and its thread for that time. (A Go guest can be left in the middle of any call and taken up again later, because every frame of Go's is in its own memory: 64 guests with 1,344 reads of 5 ms on one thread took 189 ms. For step 3, where threads are few.)

**Preemption in the middle** isn't needed for that, and it is ready if the gate says otherwise. A signal stops compiled wasm at any instruction, another guest runs on the same thread, and the first goes on later, there or elsewhere: 363 million times without an error, 2 to 3 µs each time, nothing otherwise. It takes 28 lines in wasmtime (two hooks). wasmtime's own ways are paid by every
request: for Go programs epochs 14 %, fuel 18; its new "MMU interruption" is a switch without an effect in version 52.

The owner's questions, one by one: *cheap preemption in wasmtime without instrumentation*: not yet; *signals*: yes, they do it at any instruction; *a "preempt me after a while" from Linux*: `timer_create` with a thread as its target, a system call for each guest (0.6 µs), where a watching thread reads one word in memory; *an EEVDF of our own*: no, the kernel has one and the guests that run are
threads. If they ever are more than threads (steps 3 and 5), two queues do it: new work first, and whoever has used 1 ms goes to the second, ordered by time used. A third for what nobody waits for (cron, bus, timers), or a hundred thousand jobs on the minute hold up everybody.

Learnt from the prototype that had stops:
1. The signal handler asked "is this the guest's code?" by two bounds, of which one was cleared after a turn: then the host's own code passed the test, and two turns shared a buffer. 136 wrong answers. "No guest" has to be **one** value; and test at stops every 30 µs, a rate no product has.
2. "Has used 1 ms" needs the kernel's account of processor time. By wall time, innocent guests on a busy machine were stopped in their thousands.
3. A guest stopped after it had answered may have its answer leave before its state is put away.

## Too much to do

One of the prototypes collapsed at 100,000 requests a second with its processors 58 % busy, and didn't come back while the load lasted: too many at work throw each other's code out of the caches, each request takes longer, so more are at work. Hence from step 2 on:

- **At most two guests run at a time for each processor, tiles taking turns. The others wait**, people before cron, bus and timers.
- **What waits for something holds no place**: an open event stream, a WebSocket, a call to a model or to another tile. xbind can't see that over HTTP, so the executor counts: a place is taken when a guest is entered and given back when it returns. xbind tells each shared process once a second how many places it has, by how many tiles are busy.
- A guest that has used a second of processor no longer counts: it has a thread of its own and the kernel shares out.
- 503 with `Retry-After` only when the wait would be longer than ten seconds.

Whether two is right has to be measured on a quiet machine and on a small one (in the one series there is, a little more and a little less were both worse than none), so it should find its number by itself.

**Timers and jobs.** The ticks of different backends are spread over their interval, and xbind hands out the jobs due on the same minute over ten seconds, behind people's requests, or a hundred thousand wake in one instant.

## Step 3: put away as what it differs by

A Go guest that has returned is its memory and two numbers (stack pointer, current goroutine), and nearly all of that memory is the same as in every other instance of the tile. So a rested one is **the 64-byte pieces in which it differs from a picture of the tile's memory**. No mapping, no stack, no thread, nothing in the kernel.

| small Go tile | measured: 32-bit pointers, all copied from one picture | as this plan builds it, reckoned |
|---|---|---|
| after its first request | 7 to 13 kB, packed 1.6 | 17 to 45 kB |
| after 20 | 59 to 75, packed 5 | 76 to 104 |
| after 12,000 | 190 | 260 to 290 |
| the agent tile, after four short prompts | 11.6 MB (in pages), packed 0.6 | packed 0.9 |

- **A slot** is one instance of the tile's module, kept by a thread. A turn: lay the person's pieces over the picture, set the numbers, call; then find what changed, put it away, put the picture's bytes back, *then* send the answer.
- **What changed is found by comparing** the pages that are resident with the picture. That relies on no other code being right. Which pages to look at is asked of the kernel whenever the thread had any fault, minor or major: a page whose picture was in swap comes as a major one (the prototype counted only minor ones, and would have left such a page to the next person). `memory.swap.max` is 0 for these
  processes and their shelves, because a resting state is people's data in the clear.
- It is the slower way: finding the changes takes 86 µs against 17 with a thousand people a tile. The other way is *marks*: code added before each store says "this kilobyte was written", which costs a small request 8 to 12 % and a sort 41. A forgotten mark is another person's data, and three faults of that kind were made on the way. **So comparing first; marks when the load asks for it (step S)**, with a second pass that
  finds any store without its mark, and compared with comparing in production.
- **All of the slot is looked at, also behind the size the guest declares**; every thousandth turn the whole slot is compared with the picture, always; and a test in which every page carries its owner, over millions of turns.
- **The shelf** is a memory file for each process, kept by xbind: pieces of 4 kB, two versions of each record, so that whenever the executor dies the last whole state is there. It could be mapped as code, and the kernel's seal against execution (`MFD_NOEXEC_SEAL`) doesn't prevent that (tried); so **the tile's machine code is mapped first, and then a second filter refuses every mapping with the right to execute** (tried). What lies in the shelf is **wiped** when the vault is sealed, a person or the tile is deleted or disabled, or the time for idle ones is over.
- **At the memory limit it needs xbind's help**: the shelf outlives the process, so the kernel's kill frees nothing, and the next process would be killed at its first page. The cgroup lives as long as its shelf. States may take half of the limit: from 40 % on they are packed, above half the longest quiet are dropped. After a kill xbind drops before it starts the next. When the machine itself runs short, xbind drops
  states first, because the kernel can't.
- **Large ones stay.** At megabytes, putting away after each request costs 300 µs where staying mapped costs 39. Beyond 300 to 500 kB a backend keeps an instance of its own, as in step 2, and is packed only after long quiet.
- **An update of the engine keeps the states**: there is no trace of the engine in them (48.0.12 and 52.0.1 took each other's 53 times under load, 11 to 22 ms). In step 2 it starts everybody anew, as a restart does today. xbind's own restart ends all executors in either step, unless systemd keeps the shelf for it (its descriptor store; to be tried before this step, since xbind is updated far more often than the engine).

## Code

- A file, mapped read-only from a descriptor that xbind opened and checked: 0.25 to 0.4 ms for a whole module. The kernel drops and reads it as it needs memory. **Machine code lies beside the installation**, on the server's own drive, where no build comes, and not in the workspace, which may be on a network: a page of code that comes back over a network holds a thread that no signal can free. Module and native binary stay with the tile
  ([09-xbind.md](09-xbind.md)).
- **A tile's threads stay in one group of cores that share a cache.** With up to sixteen busy tiles for each eight cores (nine with a Go older than 1.28) it hardly matters whose code it is; with 200 different ones a request costs 190 µs instead of 51. Beyond that [07-shared-code.md](07-shared-code.md) helps, and nothing else that was tried: fetching code ahead, huge pages, shorter slices.
- Huge pages are off for executors, as for backends from step 0 on.

## Which wasmtime

**48, the long-term release** (security fixes until August 2028), core wasm only, all proposals off that Go guests don't need, built with `runtime` and `std` alone: 1.3 MB. Slots, lock and the change of engine under load were run against it.

Threads (which wasmtime doesn't fuzz, and for whose flaws it writes no advisories), 64-bit memory (bounds checks: 8 to 10 %, tight loops twice) and SIMD work in the same program. Go makes neither of the first two, and xbin runs no language that does; SIMD comes with Go 1.28 for a tile that asks.

## What it needs of a server

| | since | without it |
|---|---|---|
| what isolation needs today | | the tile runs as it does now |
| short slices (`sched_setattr`) | Linux 6.12 | a woken thread waits up to 2 ms beside a busy one |
| mounts that pass into a running namespace ([05-storage.md](05-storage.md)) | not where xbind runs in some containers | people of tiles with files are apart |
| protection keys over the shelf while a guest runs (17 ns) | processor, not in every virtual machine, not on arm64; never tried together with wasmtime's signal handler | the shelf is mapped only while a turn copies (step 3) |
