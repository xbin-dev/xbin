# WebAssembly backends: the guest, or how a Go tile stays as it is

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

What has to stand under an ordinary Go backend so that the same source runs as a process and as a wasm module, what a tile can't do there, and what breaks when Go moves on.

## The rule

**One source, two builds.** xbind builds a tile's backend as today, or with `GOOS=wasip1 GOARCH=wasm` and an overlay. Nothing in the tile's code says which, and **nothing may ever work only in wasm**: every call of ours stands behind a package that also works natively. So a tile can go back at any time, with its data.

All 16 Go backends of this repository compile for wasm, 14 with nothing added, and 12 can run there. The agent tile (900 files, SQLite, excelize, goja, PDFium) needs one replaced module and two additions to `syscall`, and not a line of its own changed.

## Three layers under the tile

1. **The SDK.** `xbin.Serve(mux)` calls the mux with requests that come as fields, not as bytes on a connection; `xbin.Client()` hands requests out the same way. That saves 22 to 30 µs a request and 23 kB a connection. What `net/http`'s server did besides is the SDK's to do: 200 when nothing was
   said, the sniffed type, the length of a short answer, nothing after HEAD, 204 and 304, a panic as a 500, deadlines, full duplex, hijack. A goroutine is kept for the next request.
2. **An overlay over Go's own library**, by `go build -overlay`: the toolchain stays stock.

   | file | what for | step |
   |---|---|---|
   | `runtime/lock_wasip1.go` | the guest returns to its executor whenever no goroutine can run, and says when its next timer is due. At rest it is its memory and two numbers: no native stack | 1 |
   | `runtime` (`stack.go`, `os_wasip1.go`, `os_wasm.go`, `proc.go`) | the executor can ask the running goroutine to give way; SIGTERM arrives; `GOMAXPROCS` and `LockOSThread` do nothing instead of ending the program | 1 |
   | `runtime` (`mem_sbrk.go`) | **freed memory goes back.** Go's wasm port never gives any back: a tile that once took a large upload would stay that large for weeks. The executor also asks for a collection after some quiet | 1 |
   | `net` (`net_fake.go`, `lookup_unix.go`) | `net.Dial`, `net.Listen`, names, through the executor. **A dialer's own check (`Dialer.Control`) must be called**: the agent tile's guard against reaching inside the network is one, and the first prototype lost it silently | 1 |
   | block functions of SHA-256, SHA-512, AES-GCM, ChaCha20-Poly1305, P-256, X25519, ML-KEM, Ed25519, RSA; one line in `crypto/tls` that says AES is fast | native, as calls of the executor, behind Go's own packages. (In wasm Go believes the processor has no AES and asks every server for ChaCha20 first) | 1 |
   | `time`, `crypto/x509`, `mime` | the tables they read from files: below | 1 |
   | `syscall` (`Flock`) | file locks | 4a |
   | `runtime` (the sweeper, dead stacks) | freed objects get the picture's bytes back, so that they aren't stored: half the size at rest | 3 |
   | `syscall` (`SysProcAttr`), `os` | a second instance of the program itself, for the agent tile's documents | A |

3. **Modules in the place of others**, by `replace` in the build's `go.work`, which xbind writes already: `modernc.org/sqlite` ([05-storage.md](05-storage.md)); for the agent tile later `github.com/tetratelabs/wazero` (its PDFium runs beside the tile: a page takes 5 ms, 21 natively today, 1,800 when interpreted in the guest).

**TLS stays the guest's own code, with native ciphers.** Letting the host make a tile's HTTPS requests was the first idea. It would lose, in silence, whatever a tile sets for itself: its own root certificate, a client certificate, a pinned check. With the ciphers native there is no need for it, and `http.Get` and every `http.Transport` work as they are.

**Files Go's library reads.** A backend sees the base image today, and Go takes root certificates, time zones and content types from it. In wasm there are none: a tile that speaks TLS would trust nobody, `time.LoadLocation("Europe/Warsaw")` fails, 20 of 30 file endings have no type. All of that compiles, starts and answers. So the executor shows `/etc/ssl/certs/ca-certificates.crt`,
`/usr/share/zoneinfo` and `/etc/mime.types` of the base image, read-only, and there is a test for each.

**Goroutines take turns as they do natively.** Go's wasm port has no preemption: one long handler holds up the tile's other requests, streams and timers. A timer signal every 10 ms writes one word into the running goroutine's record, as Go's own watcher does, and the next function that is entered gives way. No change to the engine, no checks in the code. Two other ways that
look right corrupt memory. A loop that calls nothing still holds its instance, which is one person's.

## Which Go

**The one in xbin's own base image, always** (`docker/rootfs.Dockerfile`), with `GOTOOLCHAIN=local`: one version for each release, so that overlay and compiler are a pair, and a guard in `hack/check-pins.sh` lets neither move alone. A tile whose `go.mod` asks for a newer Go runs natively and says so.

- Today that is 1.26.3, and the overlay fits it without a change. With 1.28 (February 2027) Go in wasm becomes 30 to 40 % cheaper; the image moves to it as it always does.
- The overlay is made by replacement rules that fail when a place they change isn't there exactly once, and is run against Go's own runtime tests, the tiles' suites and a stress program (eight goroutines under forced switches; it found in a tenth of a second what 1,900 tests had let pass).
- Go is asked for the most delicate of the hooks upstream (`runtime.wasiOnIdle`, golang/go#76775, open).
- `GOWASM=stackswitch` (1.28) must never be used: goroutines then live on the engine's stacks, and a guest at rest couldn't be put away.

**64-bit integers stay.** Go 1.28 brings `GOARCH=wasm32`: about a third less memory at rest, a tenth faster at best. There an `int` has 32 bits: `int(t.UnixMilli())` or a byte count over 2 GiB compiles and goes wrong. The promise is "the same code", and this would break it silently. A tile may choose it, later.

## The start, and what people may share of it *(step 3)*

In step 2 every person's instance runs its start itself: 1 to 1.5 ms for a small tile, and 1.5 MB, because an ordinary instance keeps every page its start has touched. (All copied from one picture taken after the start it would be 0.4.) When instances are put away as differences, two pictures are wanted:

- **to start from**: the program before any of the tile's own code has run. The same for everybody; fresh random numbers are laid in first.
- **to compare with**: the memory after the start of an instance that was started for nobody. Nobody is ever given its content; what a person's state has in common with it just isn't stored.

A start could be copied for everybody only if nothing of the tile's own code read the environment, the clock or a random number in it. The host can't see that: Go's runtime reads all three in every program, and hands them out later without a call. The overlay can report it (three places). Until it does, everybody has a start of their own, which costs a small tile 28 kB.

## What a tile notices

| | natively | in wasm |
|---|---|---|
| speed of its own code | | 3 to 7 times slower with Go 1.26 and 1.27, 2 to 3.5 with 1.28; hashes and ciphers native |
| processors | as many as it uses | one at a time for each instance |
| memory | the tile's limit | the same; where people share a process, an instance that wants more than 256 MB, or much more than the others when the process is full, ends there, as a backend ends at its limit, and is started again in a process of its own with the tile's whole limit |
| how long a request may compute | as long as it takes | the same. One that has used ten seconds of processor is shown in the Runtime tab with `Stop` |
| goroutine stacks, JSON nested 10,000 deep | fine | fine with an 8 MB native stack; wasmtime's default ends the guest at 2,500 |
| files, `flock`, SQLite, WebSocket, event streams, outgoing TCP and TLS | yes | yes |
| programs, pseudo-terminals, TCP from outside, UDP, raw sockets, `mmap`, cgo, `/proc`, HTTP trailers, gRPC servers | yes | no: the build says so where it can, and the tile runs natively |
| debugger, processor profile | yes | no: run it natively, one click. Logs and stack traces are as today |

Tests in a tile's terminal run natively. Whether it works as WebAssembly `bx build` says, and the word for it in the docs is plain: a green `go test` says nothing about what runs.

## Compiling

A small tile's module takes 7 to 11 s of processor time, 0.5 s on 16 cores, 4.5 s on one core here and perhaps twice that on a rented one. The agent tile: 75 s and 2.6 GB. So:

**A save never waits for a long compile, and a request never does.** When a compile is expected to take more than two seconds, the native build serves, as today, and the wasm version takes over by the ordinary hand-over once the tile has not been saved for some minutes. A tile without machine code (after an update of the engine) is answered by its native build. On a server without the memory
for a compile a tile stays native. The shared base ([07-shared-code.md](07-shared-code.md)) makes a save 0.4 s of processor.

## Other languages

No builtin tile is written in Node or Python; the scaffold offers both, people's agents use them, and five of the six demo tiles with a backend are Node.

**JavaScript on QuickJS** (step J): a small Node backend holds 15.5 MB of its own today, 13.7 after step 0; on this engine it would be about 1.5 in a process of its own (reckoned: an instance changes 0.25), **with nobody sharing anything**. A save compiles nothing, because a tile brings text and not a module. So nothing of a tile's ever reaches the compiler, and all JavaScript tiles run one program: the shared code of [07](07-shared-code.md) without a linker. That makes it the cheapest way to very many *different* tiles, and the one place where the runtime
could be the boundary between tiles as the owner wished. It needs a small `http`, `fs`, `path`, `process`, `fetch` of our own. "Node" is what people think it is; every missing module is a surprise.

Python when 3.16 is out (sockets on WASI, October 2027). Packages with native code run natively.
