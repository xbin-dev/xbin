# WebAssembly backends: how a tile gets in and out, and what people see

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md).

## Two words in `xbin.json`

```jsonc
"sandbox": "wasm"        // WebAssembly where it can; a namespace where it can't
"sandbox": "namespace"   // never WebAssembly
                         // absent: a namespace, unless the administrator says "automatic"
"people": "apart"        // in WebAssembly: a process for each person all the same
```

`"vm": true` is a demand: somebody wants the stronger wall, so without one the backend fails. `"sandbox": "wasm"` is a wish. When it can't be had, **the tile runs natively, and what stands in the way is shown wherever its state is**. That makes the word safe to write: a tile that was made on a server and pulled from git onto a Mac runs, one whose agent adds a library that starts programs goes on running, and the
administrator's switch breaks nothing.

A word xbind doesn't know: for `sandbox` it is as if it weren't there; for `people` it means `apart`. Both show a warning on the tile's page. Both belong to the deployment's own code, as `vm` does. `sandbox` one tries on `dev`, looks, promotes. How people share a process can't be tried there: their instances run on the primary deployment only, and `dev` has one for everybody who opens it. That shows first on the primary, with `"people": "apart"` as the way back.

| what decides, in this order | |
|---|---|
| `"vm"` | as today |
| the server can't: arm64 at first, the program missing, not isolated (then a process of the host, as today) | namespace |
| the administrator says **off** (until step 3 has run for a while) | namespace, for every tile |
| what somebody who manages the tile has set in the Runtime tab | `WebAssembly` or `namespace`, kept by xbind beside the workspace's settings |
| the administrator says **on request** or **automatic** | tiles that say `wasm`; or every partitioned tile that fits, unless it says `namespace` (never the workspace agent) |
| does the tile fit? | below |

**Who should ask for it: tiles with an instance for each person, and very many people.** For others there is nothing to gain but the stronger wall. So new tiles don't begin with the word, and no existing tile is moved. The workspace's instructions for agents get two sentences: when to write it, and that a green `go test` in a terminal ran natively.

## When a tile doesn't fit, and when one learns it

A label that names the thing, the same in the Runtime tab and in `bx build`. The way out is mostly: leave it, it runs.

| when | what is looked at | labels |
|---|---|---|
| before the build | runtime other than Go; `setup`; `vm`; what needs a network of its own; `limits.memory` over 4 GB | `TCP from outside: exposes.ssh`, `Node`, `not on this server` |
| after the build | what doesn't compile (cgo, a package without wasm files, a newer Go in `go.mod`); `os.StartProcess`; files of its own that are for Linux only | `starts programs: os/exec, backend/pdf.go:14`, `Linux only: backend/gate_linux.go` |
| at the start | it never served, or ended before | asked for: an error as for any backend, the version before goes on running. Under "automatic": a namespace at once, remembered until the source changes |

It is not a notification: nothing is wrong. What no check finds is code that is slow there (big parsers, compression) or counts on several processors.

**A tile that gets busy does not move by itself.** A move is a restart, at the moment when it is busiest. The Runtime tab's processor chart is full at one processor for such an instance, and the button is beside it.

**Everything back at once**: "off" ends the WebAssembly versions by the ordinary hand-over, a few at a time. `XBIN_WASM=off` does it when the engine itself is what fails, without touching it. When the engine has a hole it is "people apart" for all ([06-boundary.md](06-boundary.md)).

## What people see

Few words. The word is "WebAssembly" where there is room and "wasm" in tables; never "executor", "engine", "instance".

| place | what |
|---|---|
| shell, card, window | nothing. A mode is no news |
| the tile window, Runtime tab (xbind's own page, so every workspace has it after the upgrade) | the row `Sandbox`: `WebAssembly`, or `namespace` as today and beside it, muted, the label; the row `People`: `one process` or `apart`. For those who manage the tile one button, `Run as WebAssembly` or `Run in a namespace`: both set the same note of xbind's, at once, and each undoes the other; `xbin.json` is for the author and the agent to write. On a pinned tile without a WebAssembly build the first is grey, with the tooltip `From the
next deploy`; on an imported tile it isn't there |
| the same tab, a request that has computed for ten seconds | its row with the time as a bar, and `Stop` |
| administrator | `bx settings` and the API from the first day: `off`, `on request`, `automatic`; `people apart for all`; the daily look for bad versions. The console's Sandboxes tab has `wasm` in its column and filter, the count `31 of 50 backends`, and a tile's people inside its row. That tab and the tile's settings page are files of the workspace, so an old workspace has them once it takes the update |
| `bx build`, `bx status` | `sandbox    namespace (asked for wasm: starts programs, os/exec in backend/pdf.go)`: this is what an agent reads |
| `bx doctor` | whether it can run here, its version, how many people it holds apart |
| API | `GET /wasm`, `PUT /wasm/policy` for workspace admins, the twins of `/vm`; `sandbox` and `sandboxWhy` in a backend's state |
| the app | nothing: it shows no backend's mode today |
| documentation | one new page (what fits, what is different, how to see it, how to leave it, when to say "apart"), a paragraph each in `elements.md`, `isolation.md`, `partitions.md`, `sdk.md`, `resources.md`, `docs/protocol/runtime.md` |

**No word of "millions" or "kilobytes" in the docs before step 3 has run with a hundred thousand real states for weeks**, and none about memory before step 3 at all.

## Compatibility

- An older xbind ignores both keys and runs the tile natively. A console of v0.3.79 shows an unknown mode as its raw word; its tile settings hide the row.
- No data has another form until 4b, whose log an older xbind doesn't know: it is empty after a clean stop, and holds nothing for longer than some seconds, or ten minutes while a copy is made. Nothing is ever converted.
- Step 0: huge pages, buffers and closed volumes change nothing a tile can see, but that a start after a long pause mounts its volume first. What a small journal in gocryptfs writes beside a file (row 17) is gone after a clean stop; what an older one does with one that a crash left is part of that work. Fewer kernel calls come one release after a release that says which tiles use them (`docs/compat.md`, rule 11). Each has a changelog entry and a
  switch.
- Where the storage service holds a volume, what mounts it later moves it back first.
