# WebAssembly backends: steps, packages of work, gates

> Status: live, a plan (2026-12-30); step 0 is built (2026-12-31), nothing else. Part of [../wasm-backends.md](../wasm-backends.md). Sizes are lines without tests, reckoned from the prototypes and the code they go into; tests are half as much again. **Step 0 came to seven times what is said here** ([08-now.md](08-now.md)), and the others were reckoned in the same way: measure one part of step 1 against its number before the rest is begun.

## The order

```
0 repairs     1 the path ── 2 people share ── 3 put away ──┬── 4a SQLite ── A the agent tile: when its wall is wanted
                    │                                      ├── 4b storage service
                    │                                      ├── 5 very many
                    └── J JavaScript                       └── S shared code
```

0 needs nothing and nothing needs it. **1, 2 and 3 are one piece of work with two stops where it can be looked at**: only at its end is one more person lighter than natively by more than half. 4a, 4b, 5 and S don't need each other; each has the number that calls for it. J needs only what of step 1 isn't about Go.

| | warm people on one server | | lines |
|---|---|---|---|
| native | some thousand: 2.7 GB a thousand on small tiles, 7 with databases | 0 | 1,500 |
| WebAssembly | tens of thousands, up to about a hundred thousand | 0, 1, 2, 3; with databases 4a and 4b | 17,100; 23,600 |
| | a million | 0, 1, 2, 3, 4b, 5; with databases 4a | 26,600; 28,600 |
| everything | | also S, J, A | 35,300 |

## Step 0: 1,500 lines (done, 2026-12-31: 13,800)

[08-now.md](08-now.md). **Gate**, met: counts, not times. No process of a small backend or a volume holds a huge page. No volume is mounted ten minutes after its last user went, those from before v0.3.107 an hour; a saved file mounts nothing, a backup of a tile whose volume is closed holds its files, and a tile sandbox that writes into the tile's folder while the backend stops, the time runs out and the backend starts again loses not one write, with one
gocryptfs for each volume at any moment. No request reads `mountinfo`. No start of an unchanged tile runs `go build`, and a change in a module it uses does. A new tile's first build takes under two seconds of processor. 400 backends without a network don't make 400 threads. The databases of rows 16 and 17 as said there.

## Step 1: the path, 7,500 lines, switched off

First one page that nothing may change afterwards without both sides: the six calls, the events, what a guest exports, the control socket. Then A, C and D side by side; B after A; F when D speaks; G and H beside F.

| | package | lines | hard, uncertain |
|---|---|---|---|
| A | **the guest's side**: the overlay for the base image's Go, by rules that refuse a file they don't know; freed memory given back; native ciphers; certificates, time zones, content types; the SDK's `Serve` and `Client` | 1,900 | the runtime file: returning when idle, timers, giving way. Keep the stress program as a test. The SDK stays without dependencies |
| B | **the build**: second target, what fits, where it is kept, falling back | 800 | to say which file brings in `os/exec` |
| C | **the compile box**, admission | 550 | memory on small servers |
| D | **the executor**: one instance; HTTP on the backend's socket, opened when the guest serves; six calls, 22 of WASI's, file calls beneath given folders; the gateway, TCP and names in the tile's own network; ciphers; the tick; the lock | 2,900 | the lock together with files and network |
| F | **the runner**: the shared tail of a start taken out first, without a change; mode, the keys, the settings | 600 | `runner.go`'s size budget |
| G | what people see, one page of docs | 400 | |
| H | release and CI: two programs beside xbind, `cargo deny`, the rule "overlay = the base image's Go", the size of the release file | 350 | 200 crates to look through once |

**Gate**: ten of our Go tiles run in it with their own suites and browser passes, `llm-gw`, `scm-github` and the bridge among them; a call as a person with an approval ticket; a WebSocket through the gateway with a foreign library; a tile with its own root certificate and one with a pinned check; a version that fails in `main` replaces nothing; the integration suites for streams, hand-over and limits with every tile in it that fits; a
tile that held 200 MB for one request is below 10 MB a minute later; 14 hostile guests; the fuzzers have run a night.

## Step 2: a tile's people share a process, 5,700 lines, still switched off

| | package | lines | hard, uncertain |
|---|---|---|---|
| a | **many instances**: made at the first request, dropped when quiet, a budget; queues, timers; a thread for each that runs; an end by signal | 1,400 | |
| b | **a person is not a process**: who is where, sockets, tokens, folders, log, stop and wipe, crashes, hand-over, the global instance ([09-xbind.md](09-xbind.md)) | 2,900 | everything that asks "is this partition running" |
| c | places for guests that run, turns, the queue | 200 | the right number, on small and large servers |
| d | kv files closed when quiet | 150 | |
| e | the duties: engine as a file of its own with one command, the key and checking it, the list with a date, checked compiles, "people apart" for all, advisories every night | 650 | from here on a hole in wasmtime is an emergency |
| f | figures from the executor, lists by tile, pages, `Stop` | 400 | |

**Gate**, on a virtual server with two processors, 4 GB, no swap, Debian's kernel, and again on this machine:
- *72 hours* without a restart, 20 tiles with 50 people each (a thousand instances, 1.5 to 1.8 GB): memory of each process and of xbind at hour 72 within a tenth of hour 4; a quarter of the requests write kv; an idle server is woken less than ten times a second.
- *Its limit*: a process driven into its memory limit twenty times in an hour answers again within a second each time, and other tiles' p99 rises by less than a tenth. *One who grows*: a person who takes memory without end ends alone; nobody else's instance is dropped.
- *Too much*: three times what goes, for five minutes, while half of the people hold an event stream open and a tenth wait ten seconds for an answer from outside; the old figures again five seconds after it ends.
- *The full minute*: 50,000 timers and jobs due at once; people's requests stay under 20 ms (on this machine).
- *Hogs*: as many endless guests in one tile as its process has threads, and one more; its other people under 10 ms at p99. If not, stops by signal come now (300 lines and the 28 in wasmtime).
- *People*: every answer compared; no line of one person's log in another's; a call to the global instance reaches it; a mark that a person wrote into memory, files, requests and answers isn't found in the process's memory after the stop has answered.
- *An escape*: a test build of the executor that runs machine code given to it reaches the people of its process and nothing else: no file of another tile, of xbind or of the server.
- *A save* while fifty people use a tile with files: nobody's files are gone at any moment, and a version that fails in `main` replaces nothing.
- *The hole*: "apart" thrown with a thousand people warm; an engine exchanged under load; an upgrade of xbind while in use, every tile answering within two seconds.
- A review by somebody who didn't write it.

## Step 3: put away as differences, 2,400 lines

**Before it is built**: the prototype for 72 hours on the small server of step 2, 20 tiles with 200 people each (about 1.2 GB of states), 64-bit integers, comparing, states first made ten thousand requests old, driven into its memory limit, given three times the load it can take. And systemd's descriptor store for the shelf.

Slots by comparing, large ones that stay 900; the shelf, wiping, packing 700; the memory limit together with xbind, faults and swap 300; the start's report and two pictures 200; taking states over at an engine update 300.

**Gate**: what step 2 asks, with states as old; once more with swap on, pictures and slots put out again and again while turns go on; every page carries its owner and none is found with another; the whole slot compared after every thousandth turn, never a difference, in production too; answers equal to those of step 2's way for the same requests; an hour at 100,000 requests a second for a million behind the prototype's front (this machine).

## Step 4a: SQLite, 2,000 lines

The driver at `modernc.org/sqlite` (`database/sql`, its DSN, `*Error`) 700; SQLite, pinned, native in the executor with its own file layer, locks for each open file, limits, `flock` 900; long statements in a second thread 300; the replaced module in the build 100.

**First**: a long statement on a second thread, which nobody has tried. **Gate**: the agent tile's 1,943 tests natively with the driver, and what runs of them in WebAssembly beside the control; two people of one process, the tile's next version and a Node tile, 2,000 transactions each on one database, while a guest opens and closes the file; on today's mounts, from Go in WebAssembly, a read by id and an insert no slower than today, 10,000
rows in at most five times today's 4.3 ms; while a query runs five seconds the same person's other requests take under 20 ms; ten endless statements of one person; a statement that asks for 1 GB.

## Step 4b: one storage service, 4,500 lines

| | package | lines | hard, uncertain |
|---|---|---|---|
| a | volumes in gocryptfs's format | 1,200 | the real gocryptfs is the judge |
| b | one log: append, one sync for many, replay, writing back, never lapping, a share for each tile, a pause for copies | 1,000 | **a mistake loses people's data** |
| c | the executor's side: file calls, SQLite's file layer, a page cache | 700 | |
| d | xbind: which volumes may go there, moving them back, seal, quota by counters, blobs, backups and seeds through it | 1,100 | a volume with a second reader |
| e | kv on the same log | 400 | |
| f | going back to an older xbind | 100 | |

**Gate**: a thousand kills, and power cuts made from a recording of every write to the log and the volumes, in any order between two syncs, and with a sync that fails; some by cutting power: nothing told as done is lost; both formats, both ways; a full drive; a network file system, with the figures told; a `tar` of the running workspace, with the command and without: every database in it is whole, or is refused with that reason; v0.3.79 after a clean
stop finds everything; one release on request before it is the usual way.

## Step 5: very many through xbind, 5,000 lines

Frames, and with them network, tokens and names in xbind (1,500); several fronts with decisions that are kept (1,500); a tile calls a tile without HTTP (300); people and organizations out of one file (300); lists by page (300); saves and `inotify` by what is in use (450); the tiles of one owner in one process, turns for each group of cores (650).

**Gate**: a million instances, 100,000 requests a second through xbind itself, p99 under 5 ms, three days.

## S: shared code, 1,900 lines, and marks, 300

[07-shared-code.md](07-shared-code.md). **Gate**: the 71 packages, the stress program and the control for each Go version; a pinned deployment isn't touched by an update; it pays in the joined system what it paid alone. Marks: a second pass finds every store without one; a month beside comparing in production without a difference.

## J: JavaScript, 2,500 lines, and 4,250 of step 1 if it comes first

QuickJS-ng as a module of ours with the six calls (500); `http`, `fs`, `path`, `os`, `process`, `fetch`, timers (1,800); the check that reads a tile's imports (200). It needs packages D, F, G and H of step 1 and neither overlay nor compile box. **First**: which modules people's tiles import, and one of the demo's Node tiles measured in it.

## A: the agent tile, 2,000 lines

A second instance of the program for documents (350), modules beside the tile for PDFium (850), large states (300), the release brings it compiled and edited copies stay native until theirs is (500). It needs 4a. In use it is about twice as heavy there as natively. **Its suite and the browser passes that drive it run in WebAssembly every night from step 1 on**, until 4a and A are there with the prototype's stand-ins (SQLite translated to Go at modernc's path, `flock` and a second instance in the overlay), which are test code and ship with nothing: it is the test of the interface. **Gate**: all passes that drive it, those with an agent for each
person first; a day with a real model.

## Tests that come with step 1 and stay

| what | how | when |
|---|---|---|
| what an executor reads from a guest, what xbind reads on the control socket | fuzzers | every night, a minute on each change |
| `test/` once more with every tile in it that fits (`XBIN_TEST_WASM=1`) | the pattern of `vm-emulate` in `hack/integration.jsonc` | streams, hand-over, limits on each change, the rest before a push |
| a server without it: arm64, switched off, the program missing | every tile runs and says why | on each change |
| going back to v0.3.79 with a tile that says `wasm` | `downgrade_test.go` | before a push |
| browser passes with an `isowasm` profile | sandboxes, tileRuntime, livereload, channels; the agent's at night | before a release |
| hostile guests, the lock, the compile box | 14, 19 and 13 cases | on each change |
| Debian 12 and 13, Ubuntu 22.04 and 24.04 | virtual machines, the suites | every night |
| a new Go version | the overlay's rules, Go's runtime tests, the stress program | when it moves |
