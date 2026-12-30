# WebAssembly backends: the code tiles have in common (step S)

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md). Built when more than sixteen different tiles are busy for each eight cores (nine with a Go older than 1.28), or when saves on small servers ask for it.

## What it is about

A small Go tile is 14 MB of wasm and 25 MB of machine code, of which the tile itself is a fraction of a percent. The rest is Go's runtime and library and the SDK, the same functions in every tile. And yet two tiles have 1 % of their bytes in common: each function contains its own number and the addresses of data, and one function more in front shifts them all. So every tile costs its own copy: in the processor's caches,
on the drive, and at every save.

| | each tile whole | on a shared base |
|---|---|---|
| a request in the executor, 16 busy tiles for each 8 cores | 78 µs | 73 at best |
| … 40 for each 8 | 142 | 73 at best |
| 1,000 different tiles asked in turn, one thread | 181 µs | 47 (as many instances of one tile: 42) |
| from a save to machine code | 0.74 s on 16 cores, 11.4 s of processor | 0.18 s, **0.43 s** |
| a tile's own compiled code | 25 MB | 0.6 MB (mean of 14, with the SDK in the base) |
| a small tile in a process of its own | 12.3 MB, some 10 of it code the kernel may drop | 2.4 MB |

("At best": one program in all tiles, which is the most that sharing can bring. The base was not yet run in the joined system.)

**So it isn't needed at first.** On a server with up to sixteen busy tiles for each eight cores it saves 5 of some 115 µs. Long compiles don't hold anybody up, because the native build serves meanwhile. And in memory a process of its own is no lighter with it than a native one after step 0. It matters where very many *different* tiles are warm.

## How

**Two modules.** The base has the runtime and the whole standard library, and defines memory, function table and Go's registers. A tile's module imports those, brings its own functions and data behind the base's, and is for Go's runtime a second module, which is what a plugin is on other platforms. For wasmtime it is nothing special: two instances side by side, public functions only.

| what it takes | size |
|---|---|
| Go's own linker, built from the installed Go's source with 32 places changed and one part added; `go build -toolexec` puts it in | about 1,050 lines |
| nine places in Go's runtime, by the overlay we have anyway | 40 lines, and 80 for the next point |
| the executor: instance of the base, instance of the tile beside it | 45 lines |
| xbind: making it, naming it, refusing another, keeping old ones | about 700 |

**The SDK isn't in it.** It changed in 12 of the last 16 releases; with it inside, every release would make a new base on every server and link every tile again. Without it a small tile brings 0.1 to 0.2 MB of wasm more, and a base lives as long as a Go version.

**A base that has already started.** It can run Go's runtime and the libraries' own beginnings without any tile and be kept as it then is; a tile is attached to that. A light tile is then ready in 0.3 ms instead of 0.7 and has 0.5 MB of its own instead of 1.2. No secret is in the picture (the random numbers are renewed), but the runtime's hash keys are. So the release brings the base compiled, and each server only
starts it once and keeps the picture. Until it is there tiles run natively.

**A tile names its base by hash**, and another is refused. A package that isn't byte for byte the base's makes the linker say so, and that tile is linked whole.

## After an update of Go or of the engine

- What is asked for first is linked and compiled first, 0.4 to 1 s of processor each, answered by its native build meanwhile; then the tiles used in the last days, from a list xbind keeps. Never all of them, and no walk.
- **Pinned and protected deployments don't move.** Their build is kept and reused; that is promised (`docs/tile-deployments.md`). A pinned checkpoint is linked whole, or its base is kept for as long as it is pinned. A new engine makes only its machine code again, from the kept module. And a deploy builds the native binary too and keeps it beside the module, so that falling back compiles nothing and runs what was deployed.

## Is it right?

| | |
|---|---|
| eight tiles' own tests | 203 of 203 |
| the agent tile's suite, freed memory overwritten | the same 1,357 pass as with a whole module |
| 71 packages of Go's standard library, their own tests, freed memory overwritten | 3,186 whole, 3,186 on the base |
| a stress program, collections at 5 % growth | 71,000 rounds right |
| the control: the collector told to forget every fifth variable | dies within seconds, so it would notice |

With Go 1.27.5; on the candidate of 1.28 base and tile ran. In 1.26.3, which servers have today, five of the 41 places look different: it needs 1.27 or newer. These tests run again for every Go version; they take ten minutes.

## What speaks against it

- **A linker of our own** is the most unusual thing in this plan, and has to be looked at with each Go version. The way out stays open: whole modules, or the native build.
- **One fault in the base is a fault in all tiles at once.**
- Shared code can be watched ([06-boundary.md](06-boundary.md)): a copy for each owner.
- A tile's own functions that call each other all the time are 13 to 16 % slower; ordinary code isn't.
- 32-bit integers (`GOARCH=wasm32`) need one more part of the linker.

## What the steps before it have to leave open

Building goes through our overlay from the start, and has a place for a linker. Tiles never import host functions by themselves. A module's record says which base it wants (none at first). What a state is compared with (step 3) may have two layers, base and tile.

## Later: one slot for all tiles

Because all small tiles then begin with the same memory, one slot can serve all of them: a tile is the pieces in which it differs from the base's picture (52 kB), a person's instance those in which it differs from its tile. A thousand different tiles, sixteen threads: 234,000 requests a second, 94 kB a tile. It is for the tiles of one owner in one process, if JavaScript hasn't made that unnecessary.
