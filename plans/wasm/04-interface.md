# WebAssembly backends: the way in and out

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

## Which standard

A guest is a **core module**: WASI 0.1 for what a standard library wants of a system (clock, randomness, output, arguments, files), and one import module of our own, `xbin_v1`, for requests, streams and outgoing calls. Not the component model, not WASI 0.3:

- a Go request takes 136 µs that way, 36 this way, everything included;
- it has no WebSocket (`Upgrade` is a forbidden header);
- an instance at rest can't leave the engine: what it waits for are objects of wasmtime's;
- 31 of wasmtime's 118 advisories are in it, one of them critical this October.

Tiles never import a host function by themselves, only the SDK and our overlay do. No page of ours promises "WASI": what is promised is Go's library and the SDK.

## Between the guest and the executor: `xbin_v1`, six calls

A guest never waits inside a call. It takes what has happened, runs until nothing in it can run, and returns.

| the guest exports | |
|---|---|
| `_start()` | runs `main` until nothing can run |
| `xb_run() -> i64` | takes the waiting events, runs, answers when its next timer is due |

| it imports | |
|---|---|
| `event(p, cap)` | the next event |
| `respond(h, status, headers, body, flags)` | the head of an answer and the start of its body; a flag for "bytes both ways from here" (WebSocket) |
| `read(h, p, cap)`, `write(h, p, n, flags)` | a stream's bytes; −1: not now |
| `open(kind, p, n, flags)` | a request to xbind, a plain connection to xbind's gateway (a WebSocket with a library of one's own), TCP, a name; later a database, a module beside |
| `close(h, how)` | |

Events: a request, readable, writable, the head of an answer, opened, gone, stop. Between two runs the executor holds no address in the guest's memory, and everything it knows of a guest at rest is plain data: about 100 bytes for each open stream. Backpressure is a credit of 64 kB for each stream and direction.

Checked with a prototype: uploads and downloads of megabytes, event streams at rest, contexts that end when the client leaves, WebSocket echo, 50 timers, TCP, names, TLS in the guest, forged identities, a panic: 35 checks.

**Pings are the executor's.** A WebSocket's keep-alive would wake every guest for nothing.

## Between xbind and the executor: today's sockets, until the front is full

The executor speaks HTTP on a unix socket where the tile's program does so today, and hands requests to guests by the six calls. The reverse proxy, a request that a swap cut off, meters, previews, streams and cookies stay as they are.

**Each person's instance has a socket of its own, as today** (step 2). xbind binds it and hands it to the executor, **which listens on it once that person's guest has called `Serve`**. It has to be the executor that listens: at every new connection xbind asks the kernel who does, and refuses a process outside the generation's sandbox (`backendsock.go`; tried). So *whose* instance is meant is which socket xbind dials, and nothing else: the header `X-XBin-Partition-Id` says who *calls*, and when somebody's page calls the tile's global instance it carries that person's id. And no connection is ever shared between people: bytes that one person's guest
writes late can't become the next person's page. The executor frames every answer itself and closes the connection when a guest's bytes don't fit it; that rule isn't left to the guest.

**One more socket is for control**, handed over at the executor's start. On it xbind says that a person's instance may be made, with its environment, its token and its socket, or that it has to go, and how many places there are; and hears that a guest has called `Serve`, who is there, what they take, whose lines are whose, and who was running when something went wrong. Small, one message at a time, and
fuzzed on xbind's side. **Folders never travel on it** ([05-storage.md](05-storage.md)).

**So nothing about trust changes up to step 5**: the executor sits in the tile's own namespaces, calls xbind over the tile's gateway socket, reaches the network through the tile's own relay with today's rules, pins and published names, and has the tile's folders. But for the control socket xbind reads nothing from it that it doesn't read from a backend today.

It costs about 30 of 114 µs a request against what follows, 57 once xbind's handler writes the frame itself (reckoned). At ten thousand requests a second that is a third to a little over half of a processor.

**Frames** (step 5): one stream of 32-byte frames for each executor thread, any number of requests at once. Then the network, tokens and names of tiles move into xbind too, and with them duties that don't exist today: header names are whatever bytes a guest writes, so `X-XBin-*` has to go by comparing without regard to case before any map is made; answers from outside wait in xbind's own memory, so there
is a limit for each stream (64 kB), each tile and all (Go's client takes 4 MB a stream by itself); published names of the workspace have to stay inside. No shared-memory rings (what costs is waking, not copying), no io_uring, no spinning.

## Who calls, and who is called

- **Into a tile**: xbind resolves the credential, decides, and writes the identity headers after dropping what came from outside, as today. `xbin.Caller(r)` stays.
- **Out of a tile: each instance has its own token, as today** (`XBIN_TOKEN`). It is registered for that person's instance and good for that person's calls only. So the scheme (`Bearer` for the tile, `XBin-Delegate` for the person) and every header stay as the guest writes them, and code that dials the gateway itself goes on working, which the SDK's documentation shows. xbind keeps the list of what it has handed
  to which process and never asks the executor for it: **a person's token is revoked before the executor is told to stop that instance, and all of a process's tokens at once when it ends**, however it ended.
- **Who am I?** `XBIN_PARTITION`, `XBIN_COMPONENT`, `XBIN_DEPLOYMENT` are in the instance's environment as today.

## Rules for writing the executor's side

More than half of wasmtime's advisories are in code that takes calls from a guest. Ours is new, so: one function gives access to guest memory and answers an error (a host written with slices died within three random programs, the checked one took 3.1 million); copy in, check the copy, use the copy; every call has a largest size and a price even when empty; whatever is kept for a guest is in
a list with an end and counts as its memory; handles are places in the instance's own table with a generation; no `unwrap`, no recursion over guest data; an instance that trapped is never entered again; buffers are cleared before they are given back. A fuzzer runs from the first day.
