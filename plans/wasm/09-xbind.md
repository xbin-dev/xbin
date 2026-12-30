# WebAssembly backends: the changes in xbind

> Status: live, a plan (2026-12-30), nothing is built. Part of [../wasm-backends.md](../wasm-backends.md). Places in the code are those of commit `7d69bfdd9`.

## The fork is where the VM's is

A backend that runs as WebAssembly is, for xbind, a backend whose program is ours. It has a pid, a cgroup leaf, a socket, a log, an exit code and a stop signal, as today. The seam is `intendedMode` and `modeOf` (`internal/runner/sbx.go`), `startDeployment` (`runner.go`) and `sandboxCmd`, as for VMs. Not the `engine` struct in `engine.go`: that is for tests.

## Step 1: one instance in a process

| place | today | what changes | lines |
|---|---|---|---|
| `xbin.json` | `registry.Manifest`; `"vm"` is the precedent (`registry/vm.go`) | two keys, `"sandbox"` and `"people"`, decided by the deployment's own code as `vm` is (`deployview.go`), ignored on sealed rows. [10-tiles-and-people.md](10-tiles-and-people.md) | 70 |
| **build** | `goBuildCmd` is a pure function of what is bound and set; xbind writes each build's `go.work` | a second target with the overlay; the base image's Go, always | 80 |
| … does it fit? | | what `xbin.json` and the grants say; the tile's own files that a wasm build leaves out (`go list` for both targets); what the linker kept (`os.StartProcess`). The three together sort our 16 tiles as trying them does | 200 |
| … to machine code | | the compile box: a bare sandbox (`sandbox.Launch`, as the tunnel's program has), stdin to stdout, a leaf with a memory limit, admission first, one at a time on small servers | 250 |
| … kept where | `.xbin/build/<key>/`, writable for the tile's builds; `c/<tree>/` for pinned checkpoints, masked in them | the module and the native binary in a folder of their own under the key, masked in every build as `c/` is; the machine code beside the installation, on the server's own drive. The hashes in xbind's own record. Delete, rename, orphans and the disk figure know the first place already and learn the second | 120 |
| … when it fails | a `BuildError` on the tile's page and in `bx build` | the tile runs natively and one line says why. Only what fails for both is an error, with the native build's words | 40 |
| **start** | `spawnSetup`, then the program | the same call, then the executor, with the code by descriptor. First the tail that every start shares comes out of `runner.go`, which is at its size budget | 200 |
| **healthy** | the socket accepts within 5 s, longer while the backend waits for xbind (`health.go`) | the same: **the executor opens the socket only once the guest has called `Serve`**, or a version that fails in `main` would count as healthy and replace the one that runs | 0 |
| stop, retries, crashes, limits, "raise it", history, kill, disable, delete, backup | | nothing: SIGTERM becomes the guest's "stop" | 0 |
| **proxy, gateway, network, folders, kv, blob, bus, cron, vault, mail** | | nothing | 0 |
| what is shown | processes, mode | the mode's word | 50 |

What can't be had there stays native: `net` bound to the host or to a provider tile, `lan-ingress`, stream exposes and interfaces, `provides` of `net` or `ingress`, `cap:net-admin`, `cap:containers`, `gpu:*`, `"setup"`, `"vm"`. (Of a partitioned tile most of these belong to its global instance, which runs by itself anyway, so they don't keep the tile's people from WebAssembly.)

A tile's terminals, agent sessions and tile sandboxes don't change.

**The programs**: executor and compiler, Rust, static, built in a pinned builder as `xbin-iroh` is, `cargo deny`, a CI job. **They lie beside xbind as files, signed, not inside it**, so that one can be replaced without the other. The release file has little room left: GitHub ends at 2 GiB, the last one had 243 MiB. Its size is a line in each gate.

**Restart, upgrade, downgrade.** A restart of xbind ends every backend today and executors too. A new engine makes the machine code useless, never the modules: a request is answered by the native build until its tile is compiled. An older xbind ignores the keys and builds the native binary at the first start.

**arm64**: wasmtime calls it tier 2 there and doesn't fuzz it. With one instance in a process that is no question of safety; shared processes come there last. First x86-64, and the page says "not on this server".

## Step 2: a tile's people share a process

What a pid, a leaf and an exit code did for each person has to be made. The runner's five partition files are 1,741 lines today, the broker's 15,000; 2,900 lines for this are an estimate.

| what each person has today | what has to stand in its place |
|---|---|
| a state in the runner, started at the first request (`EnsurePartition`) | a state for each process of the tile, and in it who is there. xbind picks the process by the person and tells it on the control socket to make the instance |
| **a socket** the proxy dials, which is how whose instance is meant is decided | the same: xbind binds it and hands it over, one for each person, and the executor listens on it (xbind's own check refuses any other listener). The proxy, its pools, retries and stops stay as they are |
| healthy when it accepts | the same: the executor listens on a person's socket only when their guest has called `Serve` |
| a token of their own, registered with who they are, revoked when their process ends | the same token, handed over with the instance. xbind keeps the list of what it has handed to which process: revoked before the executor is told to stop that instance, and all of a process's at once when it ends |
| their folders, bound at the start | mounted into their group's folder, which the old and the new version's process both have ([05-storage.md](05-storage.md)) |
| **a log nobody else reads**, managers included (`docs/partitions.md`) | the executor numbers each line; xbind writes it to that person's file. Never in another's, nor in the executor's own |
| a stop that returns when nothing of theirs runs, which wipes and deletions rely on | a stop that the executor answers when the instance is gone, and from step 3 on when its record is wiped. Also when somebody is disabled, and when the vault is sealed |
| three crashes and it is held back | the executor says who was running when it died; twice in ten minutes: alone |
| the tile's whole memory limit | a share of the process; who wants more than 256 MB starts again in a process of their own |
| their own network figures in Activity | the tile's together; a person's when frames are there |
| a hand-over for each: the old one goes when the new one serves | in the new version's process the instance of somebody who is there now is started first. If it doesn't serve, that process is ended, the old one goes on, and the error is shown as today. The others begin in the new process at their next request |
| **the global instance**, for what is the tile's and not a person's | a process of its own, always |

Beside that:

- **Places for guests that run**, handed out by xbind to the shared processes, counted by the executor ([03-executor.md](03-executor.md)): 200 lines.
- **kv for many people.** Each person's kv is a database file of its own that xbind opens under one lock for all, maps and keeps open for an hour: about 19 kB, a descriptor and a mapping each, and xbind has 65,530 mappings where the kernel's default stands. Files are closed after a minute of quiet, and opened outside that lock, and the installer raises the limit: 150 lines. People who come back every ten seconds keep theirs
  open all the same, so **a million need kv in the storage service** (4b).
- **"People apart"**: a process for each person, step 1's way. It is the same code path with one difference: who is in the process.

## What grows with the number of backends

xbind walks lists that were short when they were written. "Felt" means a request, a save or a tick gets noticeably slower, or something ends.

| | when | felt from | what to do | step |
|---|---|---|---|---|
| is this volume mounted? reads all of `mountinfo` | each request to a tile with files | 30 volumes | `statx` | 0 |
| which scope? copies all | each kv, blob, bus call | 100 tiles | an accessor | 0 |
| who may call whom? copies all grants | each call from tile to tile | 300 grants | an index | 0 |
| which of this person's instances is old? | each request to a partition | 1,000 partitions | a map | 0 |
| FUSE mounts | each volume in use | **1,000: the end** | raise the limit; the storage service | 0, 4b |
| `cmd.Wait`, relays | each running process | **10,000: xbind dies** | the poller; fewer processes | 0, 2 |
| **a person's kv: an open, mapped file** | each person who uses it | **65,000: the end** by default | closed when quiet; the storage service | 2, 4b |
| limits, history, reapers look at every leaf | 45 s to a minute | 10,000 leaves | a leaf for each process; the kernel's own events | 2 |
| cgroup leaves: 0.4 MB each with 192 processors | each running backend | 10,000 | the same | 2 |
| lists for pages: a row each, all of them | each look | 5,000 rows | pages and sums; the console by tile | 2 |
| scheduled jobs: each one added sorts all | each | 20,000 (1.1 s to add them) | another store for them | 2 |
| the disk monitor measures every scope and partition | every 45 s | 10,000 volumes | what ran since; the service counts as it writes | 4b |
| **a save**: rescans every folder of the workspace, all scopes, all pending asks | each batch of saved files | 1,000 tiles; much earlier on a network file system | give each step the batch's paths | 5 |
| the first boot writes the tile-names file for each tile; the start reads every person's record | once | 1,000 tiles: 63 s | once at the end; when they come | 5 |
| people, organizations, sign-ins: one file, written whole | each change | 10,000 people | a log beside it, or SQLite; an index | 5 |
| `inotify`: a watch for each folder | always | 50,000 tiles | watch what is open or was edited lately | 5 |
| a socket for each person's instance | always | 100,000 | frames | 5 |
| **an open page: 92 kB in xbind**, more than a person's instance after step 3 | each event stream | 10,000: 1 GB | a front process of its own; 28 kB is what `net/http` allows | 5 |
| requests: 90 to 130 µs each, in one Go process | always | some tens of thousands a second | frames, decisions that are kept, several fronts | 5 |

One thing to look at early: runner, registry and broker each have one lock for all. Nobody measured when that is felt.
