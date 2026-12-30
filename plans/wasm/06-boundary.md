# WebAssembly backends: the boundary

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

## Who shares a process

The wish was: the tiles' boundary is the wasm runtime's, not a namespace's. Proposed is that between the people of a tile, and a process for each tile.

| between | the wall | why |
|---|---|---|
| people (partitions) of one tile | the wasm runtime, from step 2, where the tile says so | this is where very many backends come from |
| tiles | **a process for each tile in use**, in the tile's namespaces and cgroup as today | the kernel goes on doing limits, crashes and accounts for each tile, and an escape reaches one tile |
| owners (people, organizations) | processes, always | a token was read across tenants through Spectre in production this August, on a platform with frozen clocks |
| a tile's global instance, a person of the workspace agent | a process each, always | the first writes what people may only read, the second acts as that person at xbind |

What the process for each tile costs, measured in the joined system with 200 tiles and a million people: 142 against 133 µs in the executor at 100,000 requests a second (73 against 69 with one program), 245,000 against 276,000 a second at most, 1.5 MB for each tile. At 200,000 a second and with 200 different programs up to 36 µs.

Very many *different* tiles can't have one each: ten thousand are 15 GB. For them the tiles of one owner share a process, by an administrator's setting, never an imported one with the owner's own; or they are JavaScript, where nothing of a tile's is ever compiled ([02-guest.md](02-guest.md)).

**"People apart"**: each person's instance in a process of its own. A word of the tile's, and an administrator's for everybody.

**Until step 2 nothing changes in who is kept from whom by what.** An executor with one instance has the namespaces, the cgroup, the folders and the network a backend has today, and the engine is one more wall inside. A hole in it is no emergency then. From step 2 on it is one.

## How good is the runtime as a wall

- wasmtime has had 118 advisories since 2021, 94 of them in 2026: the maintainers let language models search. In 24 of all a guest could see or change foreign memory. **In the set that Go guests need, five: 2021, 2023, and three in the last ten weeks.** No proof covers its x86-64 output, and nothing independent checks it.
- As far as the advisories tell (nobody tried), three rules of ours would have stopped all five before any update: **admission** (a function has at most 1 MB, 1,024 locals, 2 million blocks × locals), **a cap on the machine code** (512 MB), **wide guard regions** (64 GB on both sides of a memory, since wasmtime has one size for both; the holes of 2021 and 2023 needed 2 in front and 34 behind).
- Off: component model, references, GC, exceptions, tail calls, threads, 64-bit memory, multi-memory, relaxed SIMD, the quick compiler. The executor has no compiler in it.
- **Ours is the larger risk**: the calls a guest can make ([04-interface.md](04-interface.md)), from step 3 on the exchange of memory ([03-executor.md](03-executor.md)), and from 4a on SQLite beside it. More than half of wasmtime's own advisories were in the first kind of code.

**An escape is any code the attacker likes, in that process. What it reaches is who shares the process and what the process holds**: the tokens and folders of up to 900 people of one tile, the tile's network. To keep it at that, the process holds no descriptor of a folder from outside ([05-storage.md](05-storage.md)), its volumes are mounted without the right to execute, and where the kernel has Landlock it is limited to
these folders as well. A test build that runs code given to it proves it for each release.

**Plan for one escape a year.** When there is one:
1. **xbind hears of it**: once a day it asks for a signed list of versions with a hole that matters, of the engine, of SQLite and of the executor itself. The list has a date and ends after two weeks: a server without a fresh one says so on the administrator's page and in `bx doctor`. It can only ask for more walls, never for fewer. **It needs a key, the first one of the project**: nothing that is released is signed
   today, there is only a checksum beside the file. The owner keeps it, not the build machine, and how it is changed and given up when lost is part of the work.
2. **"People apart" for everybody, by itself or by one switch**: the same modules, each person behind the kernel's wall. It costs what a person costs after step 0, about 2.7 MB; past the server's memory people wait, and the administrator's page says beforehand how many it holds that way. (Not namespaces for all: natively that is no more people.)
3. **The fix comes as a file of its own**: executor and compiler lie beside xbind, signed with that key, and one command replaces them alone. xbind checks them when they are put there and at its own start, compiles in the background, and exchanges tile by tile.

## People who share a process share more than that

The adversary between people isn't the tile's author, who can make the tile read what it handles for each person anyway. It is somebody who may only *use* the tile, and gets the engine, SQLite or the tile's code to work for them.

- **Shared caches, one address space, unguarded indirect jumps** (Cranelift emits none of the guards): what was shown across tenants elsewhere is conceivable here between people of a tile. It takes code running in the process; somebody without write access has none unless the tile lets them run some (a console, an interpreter). Nothing but "people apart" stops it.
- So a tile that lets people run code of their own is one for "people apart", and the documentation says so.

**Shared code can be watched** (step S): tiles that share the pages of a common library share cache lines, and one look tells in 81 % of the cases which of two library functions a tile on the next core uses. Hence a copy of it for each owner (13 MB of touched pages; with two copies it is guessing), and ciphers outside the guest. Processes forked from one parent have their code at the same addresses: cheaper, and a help
for whoever has escaped. So a parent for each owner at most, and none at first.

## The executor's own sandbox

It is the backend's of today: an empty root but for what is named, user, mount, pid, net, ipc and uts namespaces, no capabilities, the tile's network and folders. On top a filter that lists the calls it needs (about 45 with files and network) and ends the process for any other. 14 hostile guests end as errors and the process lives.

A process without files and network (step 5 and the storage service) needs 22. There the shelf of step 3 could be mapped as code, with the kernel's seal against execution as without it (tried). So the tile's code is mapped first, and from then on a second filter refuses every mapping with the right to execute.

## The compile box

Source to wasm as today (`go build` in the confined run). Wasm to machine code in a second throwaway process: it reads stdin and writes stdout, nothing else. A hostile module of 43 kB took 7 GB and 13 s before admission and limits (1 GB + 40 MB a MB of wasm; 30 s + 5 s a MB).

**Its output lies where no build comes.** A tile's build folder is writable for its later builds, so a build could put other machine code there. The module and the native binary get a folder of their own that is masked in every build, as pinned checkpoints are; the machine code lies beside the installation; all hashes are in xbind's own record. xbind checks them once after writing and once after a boot, and keeps
the descriptor.

The box protects the host, not other tiles: a module that takes over the compiler can write any machine code *into its own tile*. From step 2 on that reaches the tile's other people, so the two checkers inside the compiler are switched on for what isn't the release's own (2.3 times the compile time).

## Limits

- **One instance in a process: exactly as today.** The tile's cgroup has the limits, the alert and "raise it" (D203) without a line changed.
- **Shared**: the cgroup stays for the tile. Inside it a share of memory at which the largest is ended and then the quiet are dropped ([03-executor.md](03-executor.md)), processor time for each instance counted by the kernel for its thread, a number of streams and timers, log lines a second, wake-ups from bus and cron behind people's requests. The alert works on the same numbers. **People wait in a queue** when more is
  asked at once than the processors can do; nobody's request is ended for taking long.
- **An instance that wants more than 256 MB ends there, as a backend ends at its limit, and its next start is in a process of its own**, in a cgroup leaf of its own with the tile's whole limit, as each person has today. After it has been stopped once for quiet it comes back among the others. (To move it while it runs takes what step 3 builds.)
- An instance that was running when its process died twice in ten minutes runs alone.

## What gets weaker, what gets stronger

| today | with WebAssembly | |
|---|---|---|
| the kernel's calls within a tile's reach, minus a list | none at all; after an escape, those the executor needs | stronger, from step 1 |
| a tile can't see another tile | the same: another process | same |
| one person's partition can't see another's: the kernel | the wasm runtime, unless "people apart" | **weaker, from step 2** |
| other people's caches and branch predictors: another address space | the same address space | **weaker, from step 2** |
| a process holds one person's token and folders | those of up to 900 people | **weaker, from step 2** |
| a crash or the memory limit ends one person's instance | it ends everybody's in that process (their memory is gone in step 2, kept from step 3 on) | **weaker, from step 2** |
| faults in the wall are fixed by the host's updates | by xbin's: a duty | **weaker, from step 2** |
| each person's instance has a log, a limit and an exit of its own from the kernel | our code does it | **weaker, from step 2** |
| what a stopped instance held is gone | a rested one lies in memory until it is wiped | **weaker, from step 3** |
| a process and a key for each encrypted volume | one service holds the keys of many | **weaker, from step 4b** |

In the tile window's Runtime tab that is one row, `People`: `one process` or `apart`, with the tooltip "What keeps people's data apart: WebAssembly or the kernel". The rest is on the documentation page.
