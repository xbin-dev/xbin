# Protocol: status, runtime and logs

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
what is running and how it is doing — status, backends, the
runtime view, how near the server is to its ends, GPUs, Go build versions,
kernel interfaces that backends lose with the next release, VM sandboxes, the sandbox
inventory, a tile's metrics and logs, and workspace alerts.

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Status, runtime and logs

```
GET    /status                     admin. terminals ({id,cwd,tiles?,net,kind,vm,user,
                                   …}), component count, host
                                   {cpuBusy,cpuTotal,memTotal,memAvail,
                                   diskTotal,diskFree}, traffic
                                   {reqs,bytesOut,uptimeSec} (cumulative —
                                   delta two polls for rates), and version (the
                                   running xbind build commit). A terminal
                                   whose session targets a named deployment
                                   carries deployment; a person's session
                                   on a partitioned tile carries partition
                                   ("user:<id>", or "global" when it
                                   targets a non-primary deployment) and
                                   an empty name
GET    /backends                   admin. per-component backend state
                                   {<path>: {state, gen, error?, retry?}}
                                   (retry {attempt, of, at, inSec}: a
                                   failed start xbind will try again, D242
                                   — the state stays failed; or healthy,
                                   with error, while an older version
                                   serves and the newest can't have its
                                   files mounted, or idle, with error,
                                   where nothing of a backend with alwaysOn
                                   runs for that reason: tried on for as
                                   long as it takes, attempt then stays at
                                   of).
                                   The row
                                   stays the primary's; a tile with
                                   deployments adds deployment (the primary's
                                   name) and, for admins in a person's own
                                   session, deployments: {<name>: {state, gen,
                                   error?}} of its other deployments that
                                   run. A tile running only another
                                   deployment shows the primary's idle row
                                   {state: idle, gen: 0}. Other tiles'
                                   credentials an xbin grant makes admin get
                                   the primary rows only. A partitioned
                                   tile's row adds partitions: [{partition,
                                   state, gen, uptimeSec, rssKb, restarts,
                                   crashLoop?, lastExit?, lastStarted?,
                                   errorClass?}] — its people's running
                                   instances, metadata only (errorClass:
                                   crash-loop | build | start | exit |
                                   other, never the text); a tile whose
                                   global instance isn't running gets the
                                   idle row to hold them
GET    /runtime                    admin. full runtime visibility →
                                   {host:{version,kernel,pid,uid,numCPU,goroutines,
                                   heapMB,uptimeSec,isolate,rootfs,scopeUids,
                                   protections:{seccomp,landlock,landlockAbi,
                                   readGuardRequired,wideSurface},
                                   hostKernel:{release,distro?,distroName?,
                                   reboot,reasons?:[{kind,path,release?,
                                   packages?,kernel?}],note?}},
                                   backends:[{path,runtime,state,retry?,isolated,
                                   sandbox,vm?:{memMiB,vcpus,emulated?},
                                   checkpoint?,pid,gen,
                                   uptimeSec,restarts,activeConns,rssKb,threads,fds,
                                   cpuSec,namespaces:{<ns>:{id,isolated}},egress:[…],
                                   netRef?,net?,netSource?,netNote?,
                                   cgroup:{memCurrent,memMax,cpuUsec,pidsCurrent},
                                   activity:{allowed,denied,active,txBytes,rxBytes,
                                   recent:[{proto,dst,port,allowed,txBytes,rxBytes,
                                   start,end}]}}], resources:[{id,type,size,detail}],
                                   stats:{cgroup,intervalSec,tiles:[{path,owner,
                                   cur:{t,cpu,mem,rbps,wbps,riops,wiops,pids},
                                   series:[point…]}],active:{intervalSec,
                                   cur:{t,apps,terminals,sub},series:[{t,apps,
                                   terminals,sub}…]},several?:[{id,kind,
                                   user?,label?,tiles,started,memMax?,cur,
                                   series}]}} — stats is the live
                                   per-tile sampler (~2s cadence, ~3 min of
                                   points; demand-driven — sampling runs only
                                   while /runtime is being polled). active
                                   (D323) is how many sandboxes run, by class:
                                   apps (backends: every deployment's
                                   generations, a person's partition's),
                                   terminals (terminals and agent sessions),
                                   sub (tile sandboxes a manager tile runs, and
                                   anything nested under another sandbox) —
                                   GET /sandboxes' rows' class. cur is counted
                                   at the request; series is sampled at the
                                   tiles' cadence and retention, in memory,
                                   from the sandbox registry's own table (no
                                   /proc, no filesystem), and keeps sampling
                                   while nobody polls once the sampler started.
                                   active.long:{intervalSec (60),since (unix
                                   ms: the first point, this xbind's start),
                                   points,series?:[{t,apps,terminals,sub}…]}
                                   is the same three counts once a minute
                                   from the moment this xbind starts serving
                                   (not from a poll), the last 24 hours kept
                                   (1440 points, in memory, nothing on disk):
                                   the history starts at this xbind's start,
                                   and stopping it ends it. series comes only
                                   with ?long=1 (the rest of the answer as
                                   without it); the summary always. An older
                                   xbind sends no active, or one without long.
                                   several (D441; absent while there is none)
                                   is each running session on several tiles
                                   (kind terminal | agent, label an agent's
                                   provider, tiles its first one first), with
                                   cur and series as a tile's: what it uses is
                                   in no tile of tiles. memMax is the memory its
                                   cgroup holds it to, bytes; absent with no cap.
                                   cpu is % of
                                   one core; rbps/wbps + riops/wiops are
                                   syscall-level I/O rates (includes FUSE-backed
                                   resource I/O); cgroup=true means exact
                                   whole-tree accounting via cgroup v2
                                   delegation, false = /proc-tree sampling
                                   {state: idle|building|healthy|failed, gen, error?}.
                                   netRef = the bound/defaulted net ref (`org`,
                                   `internet`, `lan:…`, a provider), net = the
                                   effective mode host|relay|splice|none,
                                   netSource = "org:<id> (<sets>)" for org
                                   reach, netNote = why a stored binding is
                                   inert (D54). sandbox = how the backend is
                                   isolated, vm | namespace | host (a running
                                   generation's, else how it would start;
                                   D112); vm = a VM generation's guest size
                                   and whether it is emulated. For a VM
                                   backend pid, namespaces, rssKb, threads and
                                   fds describe its host-side jail (the shim,
                                   whose child VMM holds guest memory) — read
                                   cgroup for what the VM uses. checkpoint:
                                   the full tree id of the checkpoint the
                                   running generation runs (live reload
                                   paused); absent while it runs the work
                                   tree. backends[] keeps one row per tile,
                                   the primary's, which gains deployment on a
                                   tile with deployments; the others' rows (the
                                   same shape plus deployment) are listed in a
                                   top-level deploymentBackends[], to people
                                   only, absent while none runs. resources[]
                                   rows gain deployment on a scope with a
                                   deployment record or deployments beyond
                                   main ("main" for main's), and a scope's
                                   data beyond main has rows of its own (kv,
                                   blob, sqlite, filesystem), one per
                                   deployment's data. A partitioned scope's
                                   people's partitions have rows of their own
                                   too, one per partition and resource that
                                   isn't shared, with deployment and
                                   partition ("user:<id>"; the partition id
                                   when its record can't be read).
                                   host.hostKernel: what the host's files say
                                   about its running kernel (isolation.md,
                                   "Host kernel"; re-read at most every 30
                                   s). release = uname -r; distro,
                                   distroName = os-release's ID and
                                   PRETTY_NAME; reboot = required | no |
                                   unknown. required lists its reasons, each
                                   with kind and path (the file or directory
                                   that says so, as on the host):
                                   reboot-required (/run/reboot-required;
                                   packages = what reboot-required.pkgs
                                   names, kernel packages first, at most 16;
                                   kernel = a kernel package among them),
                                   newer-kernel (release = the newest
                                   installed release of the running one's
                                   form: the same text, only the numbers
                                   differing; path its modules directory or
                                   /boot/vmlinuz-*), modules-gone (path = the
                                   running release's missing modules
                                   directory), booted-system (NixOS: path
                                   /run/current-system/kernel). unknown says
                                   why in note (in a container; no installed
                                   kernel to compare with). xbind reads
                                   files only, never the package manager:
                                   no is "nothing installed says so", never
                                   "no update available". An older xbind
                                   sends no hostKernel
GET    /capacity                   admin. how near this server is to its
                                   ends (§The server's figures, below) →
                                   {at, since?, people:{…figure,
                                   capsHit:{today,days30,at?}},
                                   backends, volumes, fuseMounts, requests,
                                   memory:{…figure, inUse}}, each a figure
                                   {now, today:{high,at?}, days30:{high,
                                   at?}, limit?}. An older xbind has no such
                                   route (404)
GET    /gpus                       admin. host NVIDIA GPUs for gpu:* grants and
                                   the terminal picker → {gpus:[{index,uuid,
                                   name,node}]}
GET    /go-build-versions          admin. the D166 upgrade check's latest
                                   result → {since?, done, fresh?, running,
                                   checkedAt?, workspaceError?, tiles:[{tile,
                                   require:["<module> <version>"], minimal,
                                   changes:[{module, had?, now?}], dismissed,
                                   checkedAt}], errors:[{tile, error}]}.
                                   tiles: each Go tile whose own build (its
                                   go.mod's versions) links a module lower
                                   than the workspace's shared go.work did,
                                   with the fewest require lines that keep
                                   what it had (minimal:false = the raw
                                   differing lines: the search gave up);
                                   a change without now is no longer
                                   linked, one without had newly linked.
                                   errors: tiles it couldn't compare (their
                                   build fails one way or the other).
                                   workspaceError: the shared go.work itself
                                   doesn't load (`go list -m` refuses it),
                                   said once for every tile it left
                                   uncompared. since: the xbind version the
                                   change came with; done: the first pass
                                   completed; fresh: no Go build of an
                                   earlier xbind was found, nothing
                                   compared. It runs once on its own, in the
                                   background after the first boot of an
                                   xbind with it on a workspace an earlier
                                   xbind built Go tiles in (a work-tree
                                   binary, or a checkpoint artifact whose
                                   build.json records the shared go.work;
                                   marker: data/go-build-versions.json),
                                   over the Go tiles the workspace has then,
                                   keeping what each linked under the shared
                                   go.work (its baseline). A tile it names is
                                   listed again after a build of it (work
                                   tree or checkpoint) once its go.mod, or
                                   another go.mod or the go.work its build
                                   uses, changed — and leaves once its
                                   go.mod caught up. Only tiles the
                                   workspace still has as Go tiles are
                                   listed. `bx doctor` renders it
POST   /go-build-versions/check    admin. compare the check's tiles again, in
                                   the background, a few at a time → 202
                                   {running:true, started} (started false: a
                                   pass is already running; GET shows
                                   running until it is done). Each tile is
                                   compared with its baseline — only the
                                   modules it links both ways count — and
                                   the shared go.work is listed only for a
                                   tile that has none yet; a tile added
                                   since the upgrade is not compared (it
                                   never built with the shared go.work).
                                   200 {running:false, started:false,
                                   reason} when no tile has anything to
                                   compare (a fresh workspace); 503 while
                                   xbind stops
POST   /go-build-versions/dismiss  admin. body {tile?} (none: every tile the
                                   alert names) → the GET report. Hides the
                                   alert's line for the tile until its lines
                                   change; 404 a tile the check doesn't list
GET    /kernel-use                 any. tiles whose backends use a kernel
                                   interface that the next release refuses
                                   them (docs/isolation.md): {watched, why?,
                                   docs, uses:[{tile, kind, program?, first,
                                   last, dismissed?, message}]}. A workspace
                                   admin gets every tile, a person those they
                                   manage, a tile's own credentials (its
                                   terminal's) that tile. kind: io_uring or
                                   userns (new user namespaces). program:
                                   who made the call the first time, absent
                                   when it had ended before xbind looked or
                                   ran in a person's partition. last: the
                                   latest start of the tile that did, to the
                                   hour. Kept over restarts in
                                   data/kernel-use.json. Node and what else
                                   is built on libuv, which do without,
                                   aren't listed.
                                   watched false: uses can't be seen here,
                                   and why (no --isolate, a kernel before
                                   5.5, another seccomp listener above
                                   xbind). `bx doctor` renders it
POST   /kernel-use/dismiss?tile=&kind= a workspace admin or a manager of the
                                   tile, in their own session (or the shell
                                   they drive): somebody knows of it. The
                                   alert ends for everybody, for good; GET
                                   /kernel-use still lists it → 204. 404 no
                                   such use was seen
GET    /vm                         authenticated. VM sandboxes (D89)
                                   → {status:{available,reason,emulated?,
                                   note?}, policy:
                                   {terminals,backends,memMiB,vcpus,maxVMs,
                                   budgetMiB,diskGiB,tiles,tilesBudgetMiB,
                                   tilesEmulated}, used?:{vms,memMiB},
                                   usedTiles?:{vms,memMiB}} (used,
                                   usedTiles: admins; usedTiles is the part
                                   of used that tile sandboxes hold).
                                   available=false names why: no /dev/kvm, the
                                   xbind user not in the kvm group, a missing
                                   asset (firecracker, vmlinux, xbin-vmagent,
                                   mkfs.erofs, a static bx), no --isolate.
                                   emulated=true: no usable KVM, so VMs run
                                   under QEMU's emulation, much slower (D90);
                                   note says why
PUT    /vm/policy                  admin. body: any of {terminals,backends,
                                   memMiB,vcpus,maxVMs,budgetMiB,diskGiB,
                                   tiles,tilesBudgetMiB,tilesEmulated},
                                   merged onto the stored policy (a field the
                                   body leaves out keeps its value) →
                                   {status, policy, stored}.
                                   Off by default (the installer writes
                                   terminals on, backends and tiles on with
                                   KVM, for a workspace with no policy: D110,
                                   D120); zero
                                   sizes = defaults (2048 MiB, 2 vCPUs, 8
                                   VMs, budget maxVMs×memMiB,
                                   a 20 GiB VM terminal disk — grown, never
                                   shrunk). Turning backends off stops new VM
                                   generations; running ones keep going.
                                   tiles: the sandboxes manager tiles run
                                   (cap:sandboxes) may use VM mode; their VMs
                                   also count against tilesBudgetMiB (0 =
                                   half the budget; at most budgetMiB);
                                   tilesEmulated also allows it where VMs run
                                   emulated. Turning tiles off stops the
                                   running tile VM sandboxes, and
                                   tilesEmulated off those running emulated
                                   (state kept; a start answers 503 with the
                                   reason until it is back on). 400 on
                                   unknown fields or out-of-range sizes, 409
                                   without --isolate
GET    /sandboxes?tile=            admin. every sandbox xbind runs (D112) →
                                   {sandboxes:[{id,kind (backend|terminal|
                                   agent|tile),tile,tiles? (a session on
                                   several tiles: all of them, tile the
                                   first — one sandbox, listed once, and
                                   ?tile= any of them finds it; its use is
                                   in no tile's history),parent?,user?,label?,
                                   for?,forUser?,partition? (a person's
                                   partition's backend: user:<id>),mode
                                   (vm|namespace|host),accel? (kvm|emulate),
                                   memMiB?,vcpus?,pid,gen?,started,leaf?,
                                   disk?,net?,restricted?,class (apps|
                                   terminals|sub, D323: what it is for, as
                                   active counts it),owner?,name?,
                                   status?,personal? (a person's terminal
                                   or agent session on a partitioned tile,
                                   or on several, listed without its name),
                                   owners? (of a session on several tiles:
                                   who owns them, each once, "workspace" for
                                   no one),memMax? (of one, too: the memory
                                   its cgroup holds it to, bytes; absent with
                                   no cap),uptimeSec,
                                   stats?:{cpu,mem,pids,
                                   scope}}], disks:[{kind (terminal|tile|
                                   person-terminal),
                                   key,sandbox?,sandboxUid?,path,tile?,
                                   apparentBytes,allocatedBytes,inUse}],
                                   failures:[{time,kind,tile,partition?,user?,mode,stage
                                   (refused|start|health|exit),error,count}],
                                   failureCounts:{<stage>:n}, cgroup,
                                   intervalSec, active (as /runtime's
                                   stats.active, every class of the whole
                                   registry whatever ?tile= narrows, its
                                   long.series with ?long=1; D323),
                                   health:{isolation:{tier,
                                   isolate,rootfs,scopeUids,protections,
                                   hostKernel (as /runtime's host.hostKernel),
                                   cgroup (whether tiles have their memory
                                   and process limits),cgroupNote? (why
                                   not),uidRange?,uidRangeNote?},vm:{
                                   available,reason?,emulated?,note?,accel?,
                                   forced?,assets:{piece:path},missing?:[…],
                                   kvm?,emulation?,policy,stored,used,
                                   usedTiles,usedBy:{<tile>:{vms,memMiB}},
                                   usedSeveral?:{vms,memMiB} (the VMs of
                                   sessions on several tiles, D441: of used,
                                   and in no tile's usedBy)},
                                   tileSandboxes:{cgroup,flows:{used,cap},
                                   total:{memMiB:{used,cap},pids:{used,cap}},
                                   policyError,lowDisk,trash:{entries,
                                   bytes}}}}.
                                   A backend
                                   is listed per generation (blue/green shows
                                   two; stats scope "tile" is the tile's
                                   shared leaf — count it once), a session
                                   by its id; stats are the live sampler's
                                   (demand-driven, like /runtime). stored is
                                   the VM policy as set (0 = default) — what
                                   an editor PUTs back. disks: the VM disks
                                   on the host — a tile's terminal layer's
                                   (kind terminal), its tile sandboxes'
                                   (kind tile, with the sandbox's name and
                                   uid) and, on a partitioned tile, each
                                   person's terminal layer's (kind
                                   person-terminal: key is the tile's
                                   storage key, the person unnamed). A
                                   person's terminal or agent session on a
                                   partitioned tile is listed without its
                                   name. A running tile sandbox (D120) is a
                                   kind tile row: its name, its manager's
                                   claims for/forUser, stats from its own
                                   leaf. health.tileSandboxes: why tile
                                   sandboxes run without cgroup limits
                                   although xbind's cgroup is delegated
                                   (cgroup; "" = they have them, or nothing
                                   does), their relays' shared cap on
                                   concurrent connections (flows), the
                                   memory the running ones may take of the
                                   policy's total (total.memMiB, MiB; cap 0 =
                                   none) and the processes they hold of it
                                   (total.pids; used -1 = unknown, no
                                   cgroup), why the sandboxes policy file
                                   can't be read (policyError; "" = it can —
                                   tile sandboxes are off while it can't),
                                   whether starts are held for a low disk
                                   (lowDisk), and the state deleted or reset
                                   that waits for its confined removal
                                   (trash: entries, bytes as last measured).
                                   failures: the newest 64, identical ones
                                   within 10 min coalesced (count). ?tile=
                                   narrows.
                                   Deployments follow the registry's name
                                   rule: main's backend rows are unchanged
                                   (id backend:<key>:g<gen>, no deployment,
                                   stats scope "tile"); another deployment's
                                   have the id backend+<name>:<key>:g<gen>,
                                   deployment, tile (the tile's path) and
                                   stats scope "deployment" (its cgroup leaf,
                                   shared by its generations). While a tile
                                   runs a deployment beyond main, main's
                                   "tile" stats are its own leaf's, so a
                                   tile's rows sum per leaf. leaf is the
                                   generation's own: the flat <key> while main
                                   runs alone, tile-<key>/d-<name>/backend
                                   otherwise. A person's partition's backend
                                   (docs/partitions.md) has the id
                                   backend@<pkey>:<key>:g<gen>, partition
                                   (user:<id>), its own leaf
                                   tile-<key>/p-<hash>/backend and stats
                                   scope "partition"; metadata only.
                                   failures[] of another deployment
                                   carry deployment? (a start past the caps
                                   or the VM room of protocol/deployments.md shows
                                   here, stage refused).
                                   &deployment=<name> narrows rows and
                                   failures (main: the rows without a
                                   deployment) and is echoed as a top-level
                                   deployment; a malformed name → 400.
                                   health.vm.usedBy stays keyed by tile.
                                   tileSandboxes:[{tile,name,uid,state,
                                   stateDetail?,mode,accel?,memMiB,vcpus,
                                   diskGiB,diskBytes,for?,forUser?,
                                   lastActive?,tileExists,agentPorts?,
                                   ports?}] — every tile
                                   sandbox definition (D120), stopped ones
                                   and those of removed tiles too (an admin
                                   stops or deletes one with ?tile=).
                                   agentPorts: whether the running one's
                                   in-box agent serves ports (serves |
                                   predates — restart it), as a port
                                   request found; ports: its latest 8 port
                                   requests (D135), newest last, [{at,port,
                                   status?,refusal?,from}] (from: the calling
                                   manager tile); both absent until one. A manager
                                   tile's backend gets its own tile sandboxes
                                   instead (protocol/sandboxes.md)
GET    /tile-status?component=<p>  self or admin; a person's workspace agent
                                   for a tile that person can read
                                   (protocol/delegation.md). one tile's runtime metrics —
                                   backend {state,gen,sandbox,vm?,cpuSec,cgroup:{mem,pids},
                                   rssKb,fds,activeConns,egress,retry?}, disk {usage,
                                   quota,blocked}, alerts[], net {netRef, net,
                                   netRules, netSource, netNote} (the effective
                                   network, D54). Readable from that tile's
                                   terminal (tile-scoped token). `bx status`
                                   renders it.
                                   &deployment=<name>: the deployment reported
                                   (default: the caller's bound deployment —
                                   a tile credential's — else the primary).
                                   400 a malformed name, and a component=
                                   that names a deployment as tile+name
                                   (D127j: "a deployment is named with
                                   deployment=, …"); 403 "a tile's own
                                   credentials act only on their own
                                   deployment (<bound>)" (a tile's frames and
                                   backends read their own only); 403
                                   "deployments of <tile> need write access"
                                   for a non-primary deployment and a caller
                                   outside its audience, whether or not it
                                   exists (a frame bound beyond the primary
                                   whose user no longer writes the tile
                                   included); 403 for a session that follows
                                   a protected primary; 404 unknown. The
                                   answer gains deployment on a tile with
                                   deployments or when one was named (the
                                   echo), and for admins and the tile's
                                   terminal/agent tokens whose user writes it
                                   deployments: {primary, liveReload,
                                   items:[{name, state, gen, checkpoint?}]}
                                   (checkpoint: the pinned id). An imported
                                   tile's answer gains import: {spec,
                                   version, held?} (held: the write
                                   audience's only; protocol/imports.md). A person's
                                   partition's own credential (its backend,
                                   the person's frames, terminals, agent
                                   sessions) gets its partition's: backend
                                   (its instance, or null), disk (the
                                   partition's bytes and ceiling) and
                                   partition: "user:<id>" — never the
                                   global instance's. hold {held, changed,
                                   sessions, building?, tiles?}: present while a
                                   coding agent works on the tile, saves
                                   wait for its turn's end, or a build now
                                   runs (D344, below); absent otherwise.
                                   icon {file, tag?, problem?, design?}:
                                   the tile's icon file (icon.svg or
                                   icon.png) and what xbind makes of it —
                                   the tag /components shows, or why it is
                                   no icon (D368, protocol/tiles.md §Tile
                                   icons); design: how many findings the
                                   design profile has on the file and its
                                   drawing alone (D369; 0 = clean; the
                                   comparison with other tiles' icons is
                                   GET /tile-icon/check's); always the
                                   primary's; absent when the tile has no
                                   icon file (it shows the fallback).
                                   notifyHint: how the last notification the
                                   tile sent could be better, a sentence or
                                   two (D438, protocol/notifications.md
                                   §Resolve); to admins and the tile's backend
                                   and terminals, not its page; absent when
                                   nothing was said since xbind started
GET    /tile-build?tile=<p>        terminal level on the tile, or its own
                                   terminal and agent sessions (judged as
                                   reload now, below). the tile's hold
                                   (D344) → {tile, enabled, held, changed,
                                   paths?, sessions, since?, building?,
                                   tiles?, liveReload, failed?}: enabled is the workspace
                                   setting agentTurnHold; held: a coding
                                   agent session works on it; changed: the
                                   files saved and not built since (paths:
                                   them, tile-relative, at most 1000);
                                   sessions: the agent sessions working on
                                   it; since: when it became held;
                                   building: a build now runs; tiles: how
                                   many the session has that holds it, when
                                   it has several (D441); liveReload:
                                   the deployment saves drive ("" while
                                   live reload is paused); failed: why its
                                   last build or start failed, in one line,
                                   until one goes well (the version before
                                   it may be serving). ?tile= defaults
                                   to the caller's own tile. 400 a sealed
                                   component or tile+name; 403; 404
POST   /tile-build?tile=<p>        the same. build and reload the tile now,
                                   wait, → the result, 200 whether it built
                                   or not: {tile, deployment? (when not
                                   main), ok, backend (false: no backend —
                                   the frames reloaded, nothing built),
                                   phase? (build | start: where it failed),
                                   error? (the compiler's output, or why the
                                   backend didn't start), gen? (the
                                   generation serving now; after a failure
                                   the one that keeps serving), log? (the
                                   new generation's first lines; after a
                                   failed start the failed one's; ≤ 30 lines,
                                   8 KiB), durationMs}. 409 while live
                                   reload is paused (bx live-reload now) or
                                   follows a deployment assigned a branch
                                   (D131); 504 when the caller stopped
                                   waiting (the build goes on). `bx build`
GET    /term-net?tile=<p>          terminal access on the tile. the network
                                   scopes a terminal there may take for the
                                   caller (D54): {tile, scopes:[{id,label,
                                   desc}], default, label, org, personal} —
                                   `org` where the owning org has network
                                   sets, `personal` where a personal tile's
                                   owner has network sets (D88 — added to
                                   internet, not replacing it), `set:<name>`
                                   for each set the caller may pick (the
                                   owner's sets; every set for a workspace
                                   admin, D65), internet/host where
                                   allowed, offline always. The
                                   picker offers exactly this list; default
                                   is never a set
GET    /logs?component=<p>         admin, the tile itself, or a user with
                                   TERMINAL-level access on it (read/write
                                   users don't — output can carry secrets).
                                   text/plain tail of the backend's captured
                                   stdout/stderr (.xbin/log/<key>.log, all
                                   generations). ?tail=<bytes> (default 64K,
                                   max 1M) sizes it; ?follow=1 keeps streaming
                                   appended bytes (chunked) until the client
                                   goes away (sent with X-Content-Type-Options:
                                   nosniff, so a client doesn't hold back the
                                   first bytes to sniff them). The HTTP twin of `bx logs [-f]`
                                   (which streams it in an isolated terminal,
                                   where .xbin is masked); the terminal
                                   window's read-only logs dock. A failed
                                   deploy of a checkpoint appends
                                   "--- deploy of c:<id> failed <time> ---"
                                   and the compiler output.
                                   &deployment=<name>: one deployment's log
                                   (default: the caller's bound deployment —
                                   a frame's or backend's, a session's named
                                   target — else the primary). A tile's
                                   frames and backend read only their own
                                   (403 "a tile's own credentials act only on
                                   their own deployment (<bound>)"); the
                                   tile's terminal/agent tokens, people with
                                   terminal level and admins read any. 404
                                   unknown, 400 malformed, and 400 for a
                                   component= that names a deployment as
                                   tile+name (D127j). X-XBin-Deployment:
                                   <name> on a non-primary answer and on every
                                   answer to a request that named a
                                   deployment (the echo of a text/plain
                                   answer). A deployment beyond main keeps
                                   its log inside xbind's state
                                   (.xbin/deploy/<tile-key>/d/<name>/
                                   backend.log), with its setup output.
                                   A partitioned tile (docs/partitions.md
                                   §Logs and status): the caller's own
                                   partition's log at any level — a
                                   person's session, their frames,
                                   terminals and agent sessions, the
                                   partition's backend
                                   (.xbin/partition/<tile-key>/<dep>/<pkey>/
                                   backend.log); &user=<id>: that person's,
                                   for them, or for an admin or a tile
                                   manager in their own session while the
                                   person shares it (POST
                                   /partitions/share-log; else 403);
                                   &xbin-partition=global: the global
                                   instance's under the rule above (a
                                   partition's 403 but a writer's, D218); a credential
                                   acting in no person's partition (the
                                   root token, another tile) reads the
                                   global instance's as before;
                                   &partition= 400. X-XBin-Partition names
                                   the partition served. A follow of a
                                   partition's log asks again every few
                                   seconds and ends (with a closing line)
                                   once the reader may no longer read it —
                                   a share that ended or was revoked
```

## The server's figures

`GET /capacity` says how near the server is to its ends, for administrators.
Each figure is what it is `now`, its highest value `today` and in the last
thirty days (`days30`) with the time it was reached (`at`, unix seconds;
absent while the figure was never above 0), and the `limit` where there is
one, as it is now.

| figure | what it counts | limit |
|---|---|---|
| `people` | people's own instances of partitioned tiles that run at once | the number an administrator set for the workspace; without one the memory they take limits them ([partitions.md](/docs/partitions.md), *Limits*), and `capsHit` says how often it did |
| `backends` | backends that run: every deployment's, people's instances among them | |
| `volumes` | encrypted volumes that are mounted | (each is a FUSE mount) |
| `fuseMounts` | FUSE mounts on the server: the volumes, and other programs' | `mount_max` in `/etc/fuse.conf`, 1,000 where it isn't set ([resources.md](/docs/resources.md) §Encryption at rest); none where xbind runs as root |
| `requests` | calls sent on to tiles' backends in a minute; `now` is the last whole minute | |
| `memory` | bytes the backends hold that the kernel can't take back: not their programs' pages or files they read | the server's memory, or less where a cgroup caps xbind |

`people.capsHit` counts how often there was no room for people's instances,
in the workspace or in one tile: each start that was refused or put off, and
each quiet instance that was stopped for somebody's start or because the
server was short of memory. It has the count of `today`, of `days30` and the
time of the last one (`at`). `memory.inUse` is what everything on the server
takes now, the backends included.

A day begins at midnight on the server's own clock, and the thirty include
today. xbind looks at the figures every 10 s while anything runs, and at the
memory and other programs' mounts once a minute. The highs are kept in
`.xbin/hist/capacity.json`, written at most every 10 minutes and only when one
grew, and as xbind stops; `since` is the midnight their first day began at.
`bx doctor` and the admin console (runtime → resources) show them.

## A tile's runtime

D384–D386. What the tile window's Runtime tool reads: a tile's use over
time, its starts, stops and wake-ups with their causes, and who calls it.
Every route here is read by a **workspace admin** (a person) or a **person
whose level on the tile is terminal** — the people who can open its
terminal; never by a tile's credentials (its backend, page or terminal:
403), never by a person's workspace agent (refused by the delegation cap)
and never about a system component (400). `tile` that names no tile is
404; a `range` other than `1h`, `24h` or `30d` is 400 (none: `1h`). A
partitioned tile's numbers are the tile's totals, never one person's.

```
GET    /tiles/runtime?tile=<path>&range=1h   a tile's use over time (D384, D386) →
                                   {tile, range, step, t0, n, now, since,
                                    series, marks, limits, state}
GET    /tiles/runtime/peers?tile=<path>&range=1h   who calls a tile and whom it
                                   calls (D385) → {tile, range, in, out}
```

**History.** Buckets aligned to the wall clock (bucket index = unix /
`step`): `1h` is 360 buckets of 10 s, `24h` 288 of 5 min, `30d` 360 of 2 h.
`t0` is the unix second the first bucket begins, `n` how many there are,
the last one the bucket `now` falls in; `since` is when xbind began keeping
history. `series` holds `n` numbers each:

| series | what a bucket holds |
|---|---|
| `cpuAvg`, `cpuMax` | CPU, cores (1.0 = one core): the average and the highest of the 10 s samples |
| `memAvg`, `memMax` | memory, bytes |
| `procsMax` | processes |
| `ioRead`, `ioWrite` | bytes read and written (system calls) |
| `netTx`, `netRx` | bytes out and in through the tile's relay, or through the provider tile its network goes through |
| `req`, `err` | calls the proxy sent on to its backend; `err` those answered 5xx |
| `durMs` | those calls' durations, summed, ms (`durMs / req` is the average) |
| `active` | seconds a backend of the tile ran |
| `wakes` | starts that demand caused on a stopped backend |

A number is `null` where xbind wasn't observing (it was down; for `1h`,
anything before this xbind's start) and `0` where it was and nothing
happened. Samples are taken every 10 s while anything of the tile runs —
its backends of every deployment and partition, and its sandboxes,
together — and nothing is sampled while nothing runs.

`marks` are the range's lifecycle marks, oldest first, `{t, kind, cause,
by?}`: `kind` is `start`, `stop` or `wake`; a start's `cause` is
`request` (with `by`, the caller's peer key, below), `cron`, `bus`,
`always-on`, `deploy`, `reload`, `retry`, `terminal` or `manual`, a stop's
`idle`, `crash`, `oom`, `stop`, `reload` or `deploy`. A blue/green swap is
one `start`. The last 200 marks a tile are kept. `limits` are today's caps
for the charts' ceilings, `{memBytes?, cpu?, pids?}` (absent: none).
`state` is the tile now: `{running, since?, restarts?, lastRequest?}` —
`since` (since when it runs, or, stopped, since its last stop; absent when
xbind has no mark of either) and `lastRequest` unix seconds, `restarts` the
backend's exits by itself (a crash, an OOM kill) in the range. In a bucket
where a backend ran and no sample was taken yet — the seconds after a
wake-up — `cpuAvg`, `cpuMax`, `memAvg`, `memMax` and `procsMax` are `null`
(unknown), not 0; the counts are numbers there.

**Peers.** `in` is who called the tile, `out` whom it called and where its
network went; each is the ten largest, then one `{peer: "other", …}` for
the rest. A row is `{peer, name?, hidden?, kind, req, err, bytes?, conns?,
denied?, last}`:

| peer | who |
|---|---|
| a tile's path | another tile — its backend, or its page or terminal through a binding (`name`: its title) |
| `people` | a person's browser, app or terminal (a tile's own page and terminal on it), a public visitor; never which person |
| `agents` | a person's workspace agent |
| `cron`, `bus` | xbind's deliveries |
| `xbind` | xbind's own calls |
| `internet` | the tile's own relay (`out`) |

`kind: "api"` rows count calls the proxy sent on: `req`, `err`, and
`bytes` (the bodies whose length was declared) when there are any.
`kind: "egress"` rows count network: to a provider tile, through the
splice, `conns` (TCP connections opened) and `bytes`; to `internet`,
`conns` (connections allowed), `denied` and `bytes`; their `req` and `err`
are 0. `last` is when the edge was last seen (unix). A peer tile the
caller can't read is `{peer: "", hidden: true}` with its numbers. The
table keeps 4,096 edges, the least recently seen giving way.

**Kept.** The `24h` and `30d` rings, the marks and the edge table are
kept in `.xbin/hist/` (one file a tile, and `edges.bin`), written at most
every 10 minutes and only when they changed, and at shutdown; the `1h`
ring is memory only. A file is read the first time it is needed; one an
xbind can't read is an empty history. Deleting a tile removes its history
and its edges; restoring it brings none back.

The tile window's Runtime view (D387 and its siblings): a tile's
sandboxes and their processes, and an admin's verbs on them. Who may see
it: a workspace admin, or a person with terminal level on the tile, in
their own session — never a tile's credential (its backend, frame,
terminal or agent session; a tile holding `xbin:admin` included), never a
person's workspace agent. A system component has no Runtime view (400).

```
GET    /tiles/runtime/procs?tile=<path>
                                   a workspace admin, or a person with
                                   terminal level on the tile. {tile, at,
                                   canKill, sandboxes: [{id, kind, name?,
                                   deployment?, partition?, owner?, mine,
                                   mode, tiles?, parent?, started, status, usage:
                                   {cpu, mem, pids, ioRead?, ioWrite?},
                                   limit: {mem?, cpu?, pids?}, procs: [{pid,
                                   hostPid?, ppid, start, first?, name, cmd?,
                                   state, cpu, rss, threads, fds, uptime}],
                                   procsNote?}], others: {sandboxes}}
POST   /tiles/runtime/kill         a workspace admin in their own session.
                                   {tile, sandbox, pid, start, signal: TERM |
                                   KILL} → {action: signal | stop, tile,
                                   sandbox, pid, name, signal?}; refused:
                                   {error, refusal, stop?}
POST   /tiles/runtime/backend      a workspace admin in their own session.
                                   {tile, deployment?, partition?, action:
                                   restart | stop} → {tile, deployment,
                                   partition?, action, stopped?, gen?}
```

**The listing.** Every sandbox the registry has for the tile: each
deployment's and each person's partition's backend generations, terminals,
agent sessions and tile sandboxes, oldest first. A sandbox's `usage` is the
2 s sampler's latest point — `cpu` in cores (1.0 is one core, as the
tile's history has it; `GET /sandboxes` says the same in percent), `mem`
bytes, `pids` — and `null` before its first sample; `ioRead`/`ioWrite` (bytes a second) only for a sandbox
without isolation, where xbind can read every process's counters. `limit`
is its cgroup leaf's caps (memory bytes, CPU in cores, processes), each
absent where nothing caps it; a backend's `mem` is the tile's own limit, also
while two versions share the leaf and the kernel allows them more
([isolation.md](/docs/isolation.md) §Resource limits), when `usage.mem`, both
versions' together, can be above it. `started` and `at` are unix
seconds. `status` is `running`, `draining` (an older generation of a
backend finishing its requests), or an agent session's own status.

A sandbox's `procs` are the processes in its cgroup leaf — or, for one
without a leaf (an admin's terminal, say), its first process and that
process's descendants — in tree order, at most 500 (`procsNote` says when
it was cut). `pid` is as the sandbox sees it, `hostPid` the host's where
that differs; `ppid` is the parent's in the same numbering, 0 for a parent
outside the sandbox. `start` is the process's start time from
`/proc/<pid>/stat` (clock ticks after boot) and `uptime` its age in
seconds. `first: true` marks the sandbox's first process: ending it is
the sandbox's stop (below). `cpu` is in cores since the caller's previous
listing of the tile — kept 30 s — and `null` on a first listing; `rss` bytes;
`fds` the open descriptors, `null` where xbind can't count them (on Linux
6.2 and later it can for every process). What xbind can't read of a
process is `null`, never guessed: xbind reads `/proc` and the cgroup files
and runs nothing inside a sandbox. A VM's processes run inside it: its row
lists the host's side of it (the VM itself) and carries `procsNote`.

Who sees what: a non-admin gets the tile's shared backends and the
sandboxes they drive themselves (`mine`: their own terminal and agent
sessions, their own partition's backend); every other sandbox is only
counted, in `others.sandboxes`. An admin gets every sandbox; another
person's session on a partitioned tile keeps its `owner` and has no
`name` (PD-09), and so does one on several tiles.
A session of the caller's own that its routes would refuse them
([agents.md](/docs/protocol/agents.md)) is another's here: one on several
tiles once they lost one of them, and, for an admin viewing as a person, that
person's sessions on several tiles, on a partitioned tile, with their saved
sign-in or with an encrypted home; their partition's backend too.

A session on several tiles (D441) is in the listing of each of them, with
`tiles`: all of them, its first one first. What it uses and its processes
are on none of them alone: the values of `usage` are `null`, `limit` is
empty and `procs` too, and `GET /sandboxes` and `GET /runtime` have its use.

A command line can hold secrets: `cmd` is given for the
tile's shared backends and the sandboxes the caller drives — for admins
too — and every other process has its `name` alone. `canKill` says the
caller may use the two routes below.

**Ending a process.** `pid` is the listing's `hostPid` (its `pid` where
it gave none) and `start` the listing's `start`. xbind signals only a
process that is in that sandbox's cgroup leaf now and has that start time:
it holds the process with a pidfd, checks both again, and sends the signal
through the pidfd, so a pid the kernel gave to another process is never
signalled. The sandbox's first process is never signalled: naming it
stops the sandbox its own way — a session's end, a tile sandbox's stop,
the backend's stop below — and the answer's `action` is `stop`. Refusals
(nothing signalled): 400 a `signal` other than `TERM` or `KILL`; 404 a
sandbox that isn't running on that tile; 409 with `refusal` `no-leaf` (a
sandbox without a cgroup of its own: xbind can't be sure a process is its)
or `vm` (what the host sees of a VM is the VM itself), each with `stop:
{sandbox, pid, start}`, the request that stops the sandbox instead; `first`
(another sandbox's first process: generations of a backend share a leaf);
`moved` ("that process is not in this sandbox any more"); `ended` ("that
process ended already", also when its number belongs to another process
now).

**A backend's stop and restart.** `deployment` defaults to the tile's
primary; `partition` (`user:<id>`) names a person's partition of it, which
takes `stop` only. `stop` is the runner's own stop: the backend's
generation ends as an idle stop ends it — no crash is counted, no retry is
kept — and **it starts again on its next request**, as an idle-stopped one
does (`stopped` says whether one was running). A new version that a save had
put on its way ends with it, compiling or starting; a restart or a deploy that
is under way goes on. `restart` starts a new
generation of the deployment's current code and clears its crash breaker
(`gen` is the new one's number); 409 with the reason when it fails. 400
for a tile without a backend, 404 for no such tile or deployment.

Every kill, stop and restart is written to xbind's log with the admin's
id, the tile, the sandbox, the pid, its name and the signal, and as one
line of the tile's backend log (the deployment's, a partition's own; the
primary's for a session or a tile sandbox, which names it by its id).

## Build now and the turn hold

D344. While a coding agent session on a tile is working — from the moment
it takes a prompt (or runs a turn of its own: codex's detached turn) until
the turn ends, the agent stops to ask its person (a permission request, a
question), or the session ends, is cancelled or crashes — the tile is
**held**: a save neither reloads its frames nor rebuilds its backend.
Everything else a save drives runs as always (the rescan, grants and
manifest handling, `deps`, go.work). xbind remembers the files the watcher
saw, and when the last working session on the tile stops, it reloads and
rebuilds the tile once, for the deployment live reload follows then —
exactly what those saves would have driven, through the same path: one
`reload` (or `deployments` op `reload`), then the rebuild with today's
`build-*` events. A turn that ends with messages queued (D197) starts the
next turn at once, and the tile stays held. Several sessions, of one person
or several, can hold one tile; it is held while any works. A person's own
saves while an agent works are held too: the tile window's status bar
shows **Reload held** with the number of changed files and **Reload now**.

- **Not the paused live reload.** A tile whose live reload a person paused
  (tile deployments) drives nothing on a save, and nothing is held for it
  or built at a turn's end. The hold is in memory beside the save router:
  no record, no checkpoint, nothing survives a restart (sessions end with
  xbind).
- **Build now** (`POST /tile-build`, `bx build`, Reload now) builds and
  reloads the tile at once, held or not, waits, and answers the result;
  what the hold withheld is built and cleared, and the tile stays held.
  Its `reload` comes when the new version serves; one that fails has it
  right before its `build-error`, so the failure stays on the tile's card.
  Concurrent calls share one build. It is judged as reload now is (the
  deployments authority table's `live-reload/now` row): a person with
  terminal level on the tile, or the tile's own terminal and agent
  sessions while their person has it; onto a protected primary only a
  tile manager in their own session.
- **Build first.** When a session that holds its tile while its saves
  wait calls that tile through xbind with its own token (`/api/<tile>/…`,
  reaching the deployment live reload follows), xbind builds first, then
  serves, so an agent that edits and calls its endpoint gets its new code.
  Concurrent calls share one build. The response carries `X-XBin-Build:
  ok; gen=<n>; ms=<n>`, or `X-XBin-Build: failed; phase=build|start;
  gen=<n>; ms=<n>` with `X-XBin-Build-Error: <the first words of the error,
  one line>` — a failed build serves the generation before it, as a failed
  save does. Requests of anyone else, and requests when nothing waits,
  carry neither header.
- **The event.** `{"type":"hold","component":"<tile>","data":{"held":true,
  "changed":3,"sessions":1,"building":false}}` on `/ws/events`, to the
  tile's readers, when a tile's hold or its count of changed files moves
  (coalesced, ~200 ms). `tiles` is there when a session that holds the tile
  has several: how many (the most, with more than one such session).
- **The setting.** `agentTurnHold` in `/workspace-settings` (on by
  default; `bx settings set agent-turn-hold off`) turns it off: every save
  then reloads and rebuilds at once, as before, and what was held is built
  at once.

### Several tiles go live together

D441. A session that has several tiles
([agents.md](/docs/protocol/agents.md#sessions-on-several-tiles)) holds all of
them from before its agent has a prompt, and lets go of all in one step when
the turn ends. What it changed is then one change:

- All tiles that were saved **build at once**, and **no new version starts before
  every one is compiled** or has failed; what a `setup` script installs counts as
  compiling. The phase of one that is compiled and waits stays `building`. Then all
  start beside the ones that serve, as after any save, and one that is up **waits**
  until every other one is up or has failed; its phase is `starting` until then.
  Then all take over within milliseconds, each with its `build-ok`. A small
  machine compiles a few at a time, and starts as many: two, or half of its
  processors where that is more. The two waits end five minutes after the first
  one was compiled at the latest.
- So a new version that changes stored data when it starts (a migration) does
  that beside the version it replaces for as long as the slowest of them takes to
  start, not to compile. On a tile by itself it is as long as its own start takes.
- The `reload` events of all of them follow, also of the tiles that only have
  pages. On a tile by itself `reload` comes before the build, as ever.
- **A tile that doesn't start is started once more** when the others have taken over:
  its start may have asked one of them for something that only its new version has.
  Nobody is told before that. Its phase stays `starting`, requests go to the version
  before it (where there is none they get the start's error, and it is started again
  after 10 s at the latest), and the log says that it is tried again. A second
  `build-start` precedes that start. Only then does it fail, and its retries begin.
- A tile that doesn't build or start keeps its version (`build-error`), and the
  others go live. Its own `reload` comes right before the `build-error`, not with
  theirs: as after a save, a `reload` after a failure means that the failure is over.
- **Work a tile does by itself** (a timer, a poll, a chat connection it holds) is done
  by both versions from the moment the new one starts until the old one ends. On a tile
  by itself that is its own start and the 250 ms after it; here it is until the last of
  the tiles has started, as a rule seconds, five minutes at most. Work that mustn't be
  done twice needs a lock or a mark in the tile's data
  ([elements.md](/docs/elements.md#runtimes--backend-lifecycle)).
- Only the saves in these tiles are handed over when the turn ends. Everybody
  else's keep the 300 ms in which a save's files are gathered.
- **A backend that isn't running** is built and started as well, unless it may
  not run (disabled, offloaded, held). It takes over as soon as it is up, and
  the others don't wait for it. At most two of these are built at once, or a
  quarter of the machine's processors where that is more; one that is asked for
  before its turn is built at once. Its start has the cause `reload` in the
  tile's history, and it stops after the idle time like any other. A deployment
  that isn't the primary is left for its next request once half of the 12 that
  may run at once are taken, and so is a partitioned tile's instance of a person
  who isn't using it. Only a turn's end of a session on several tiles does this:
  after a save, or a turn of a session on one tile, a backend that isn't running
  stays idle until its next request.
- **Where memory is short** the tiles take over one after the other. That is when what
  the running versions of them hold is more than what is free, in the machine and in
  the cgroups xbind is in. All are compiled first, as ever. Then one starts and takes
  over as soon as it is up, with its `build-ok` and its `reload`, and the next starts
  once the version it replaced has ended.
- **The next turn may begin before all are built.** A tile that still waits for its
  turn to compile, or for the others before a start that reads its files (Python,
  Node), and that has been saved again by then, isn't built: its change goes live with
  those saves, when that turn ends. The others go on without it. No `reload` follows
  for it, and where a `build-start` went out for it, a `build-ok` does: the version
  before it serves on. A build that has begun goes on.
- **Not waiting**: a person's partition, a tile a deploy or a restart is asked for
  meanwhile, and a VM backend with file resources once it is up: its old version
  has to stop before it starts, which it does when all are compiled. A save or a
  grant that comes while a new version is built or waits has it built again, in its
  place; the others wait for that, also those that have started.
- A paused tile, one whose live reload follows a deployment with an assigned
  branch, and one another session works on do what they do for a session on one
  tile: nothing, the branch check, and going live when that session stops.
- **Build now** of one of the tiles is that tile's alone: also where its new version
  waits for the others, it is built and takes over by itself. The coding agent's
  `tile_build` without a tile builds all of them that have changes as one change.
- **A turn that stops to ask** its person something lets go as well, and goes on once
  it is answered, while what it let go of may still be building. `tile_build` without
  a tile then waits for that build and answers how it went, and so does the next
  request that builds first; what was saved since is built after it.
- **Build first**: a request with any of the session's tokens to any of its
  tiles builds all that changed first. The answer says it for all of them:
  `X-XBin-Build: ok; ms=<n>; tiles=<tile>,<tile>` or `X-XBin-Build: failed;
  phase=build|start; ms=<n>; tiles=<all built>; failed=<those that failed>`, with
  `X-XBin-Build-Error: <tile>: <its first words> | <tile>: …` (at most 20 tiles
  named, then `+<n>`).
- **What failed after the turn** is told to the agent, which nobody else would
  tell: xbind sends it a message of its own (`message.delta` with `from: "xbin"`)
  that names each tile and says why, whether its version from before serves on or
  nothing does, and the agent goes on. It also says which of the tiles it changed are
  live, and which are not for another reason: live reload is paused, the deployment is
  assigned a branch, another session works there. Only to a session whose turn ended
  by itself and that waits for nobody, and twice in a row at most. Where it let go more
  than once, it is told when the last of these builds has ended; where somebody wrote
  meanwhile, when that turn has ended, of what fails then. A build that its
  `tile_build` was answered "still building" about is one of these: an agent that
  ends its turn instead of calling again is told when that fails. What `tile_build`
  has answered it isn't told again.

## Alerts

```
GET    /alerts                    any. workspace health {alerts:[{level,kind,
                                   tile?,message,system,dismiss?}]} — disk
                                   quota / low disk / cgroup at-limit; system
                                   alerts to all, tile alerts to admins +
                                   that tile's users (a person's workspace
                                   agent: not the tiles whose org keeps it
                                   out, D228). A workspace setting
                                   xbind can't read is kind
                                   `workspace-settings`, admins only: crit
                                   while a partitioned tiles' switch can't
                                   be read, warn for base auto-update alone
                                   (`policies` before D180). Admins also get
                                   kind go-build-versions (warn): Go tiles
                                   that build with older dependency versions
                                   since each builds with its own go.mod
                                   (D166), and the require lines that keep
                                   what each had (GET /go-build-versions).
                                   dismiss: the route a POST to which
                                   dismisses the alert
                                   (/go-build-versions/dismiss). Kind
                                   kernel-use (warn, tile), to admins and
                                   the tile's managers: its backend uses
                                   what the next release refuses it (GET
                                   /kernel-use); dismiss
                                   /kernel-use/dismiss?tile=&kind=. Kinds
                                   llm, llm-quota and llm-setup (D226,
                                   protocol/llm.md): the LLM connector's,
                                   to admins and to the shell an admin
                                   drives. Kind harness-update (D339,
                                   warn, protocol/harnesses.md): an
                                   automatic update of a coding agent
                                   failed — each one and its reason —, to
                                   admins and the shell an admin drives;
                                   dismiss /agent/harnesses/alert/dismiss.
                                   Kind push-off (D396, warn,
                                   protocol/devices.md §Push
                                   notifications): phone notifications are
                                   off for the workspace while a phone is
                                   registered, to admins and the shell an
                                   admin drives; no dismiss (it goes when
                                   push is on or nothing is registered).
                                   Kind unreadable-file (warn): files of an
                                   encrypted volume that a program couldn't
                                   read, to admins and the shell an admin
                                   drives. One for each volume: how many
                                   files, the tile, the resource and the
                                   first three names; of a person's
                                   partition whose it is and the resource,
                                   never a name in it. tile is the volume's
                                   scope. Each file once while xbind runs;
                                   ten volumes at once, one more alert
                                   counts the others. dismiss
                                   /unreadable-files/dismiss?volume=<v>&files=<n>
                                   (/docs/resources.md §Encryption at
                                   rest).
                                   An alert about a deployment's data beyond
                                   the primary's main carries deployment (the
                                   data's deployment; tile is then the data's
                                   scope, or absent for main while main isn't
                                   the primary): admins only. A limit alert
                                   names the deployment whose cgroup leaf hit
                                   its cap; a tile's checkpoint and build
                                   storage warns at 90% of its quota. Kind
                                   backup-keys (admins only, warn): N backup
                                   keys aren't in any exported key bundle
                                   yet, or the vault passphrase changed
                                   after the last export (GET /backup-keys;
                                   cleared by POST /backup-keys/export).
                                   Kinds backup-failed and backup-incomplete
                                   (admins only, warn, tile): a scheduled
                                   backup failed, and why; the last backup
                                   lacks a kv value that doesn't decrypt (of
                                   a person's partition the resource alone
                                   is named). A damaged file is none of
                                   these. Each goes when the next one of the
                                   same data works, or is whole; more than
                                   five of a
                                   kind are one alert, without tile. After a
                                   restart of xbind the next backup says it
                                   again (protocol/backups.md).
                                   Kind partition-switch (warn, tile): a
                                   partition mode switch is requested for
                                   the tile, which doesn't run until a tile
                                   manager switches or keeps the current
                                   mode (POST /partitions/mode; the message
                                   names bx partition switch|keep and
                                   /xbin/partitions) — admins and
                                   the tile's readers; it goes when the
                                   request is decided or withdrawn. Kind
                                   partition-invalid (warn, tile): the
                                   tile's partition request can't run (or
                                   its mode record can't be read), so its
                                   primary doesn't — same audience. Kind
                                   partition-consents (warn, admins only):
                                   person consent records in
                                   data/partitions/consents this xbind
                                   can't read (each named; POST /partitions/
                                   consents). An alert about a cap carries
                                   action (D203): {action: raise-limit,
                                   tile, scope?, kind, unit, current,
                                   approvers, choices: [{pct, value, fits,
                                   why?, approvable, default?}]} — choices'
                                   approvable decorated for the viewer
                                   (the shell's frame: the person driving
                                   it), dismiss (POST /limits/dismiss…)
                                   for approvers only. Kinds oom (warn,
                                   sticky: OOM-killed at its memory
                                   limit, or a new version stopped
                                   because it needs more), sbx-cap (tile
                                   sandboxes at their total), quota (a
                                   scope at its disk quota), quota-near
                                   (warn, from 90 % of it, with the
                                   action), tile-limits
                                   (crit, admins: data/tile-limits.json
                                   can't be read). Kind memory (warn,
                                   passing): a backend under memory
                                   pressure at its cap that wasn't killed
                                   — before D203 it was oom; or one the
                                   kernel ended because the machine had no
                                   memory left, for an hour, without an
                                   action: its own cap wasn't met; pids (warn,
                                   passing): at its pids cap. oom and pids
                                   of a session on several tiles (D441):
                                   one alert, its tile the first of them;
                                   the message names them all to an admin
                                   and to whoever reads each, and says how
                                   many to another reader of the first. Kind
                                   tile-name (warn; admins and whoever
                                   reads the tile the directory sits in):
                                   a directory not registered as a tile
                                   for its storage name (another path's,
                                   contested, a '~' xbind didn't know, new
                                   and over 1 KiB, new to a name under
                                   which state no claim explains is kept,
                                   or inside such a directory), its tile
                                   the directory, the other path named
                                   only to who may know of it; for admins
                                   also one without a tile listing the
                                   state no claim explains, and one for
                                   an account named root (its prefs are
                                   the owner token's); each lasts while
                                   its cause does (docs/protocol/tiles.md
                                   §Tile names)
POST   /unreadable-files/dismiss  admin, or the shell an admin drives. Ends
                                   an alert of kind unreadable-file, whose
                                   dismiss is this with ?volume=<v>&files=<n>:
                                   that volume's, for the n files it had (one
                                   that came to it since stays). Without a
                                   volume all of them → {dismissed: how many
                                   files}. A file isn't told again while
                                   xbind runs.
```
