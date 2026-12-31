# Resources: filesystem, kv, blob, bus, cron, sqlite

Resources are broker-provisioned shared state and infrastructure, addressed
in the same grant grammar as element APIs. Declare them at the scope (or
workspace) level; request access in `uses`; same-scope is auto-granted,
cross-scope needs owner approval ([auth.md](/docs/auth.md)).

```jsonc
// apps/thing/scope.json — this subtree is an app with these resources
{ "resources": {
    "store":  { "type": "filesystem" },
    "events": { "type": "kv" },
    "files":  { "type": "blob" },
    "bus":    { "type": "bus" },
    "cron":   { "type": "cron" } } }

// workspace-level (rare): declare in the workspace xbin.json "resources";
// address as res:workspace/<name>.
```

**Names** are letters, digits, `.`, `_` and `-`, start with a letter or
digit, and are at most 64 characters (D118). A name becomes a directory, a
key-derivation label and a kv bucket suffix, so anything else (`a/b`, `..`,
spaces) is refused. The resource isn't provisioned, and the scope's tiles
show a manifest error naming it (`bx doctor`, `manifestError`). A
workspace-level one is left out and logged.

```jsonc
// a component's xbin.json
{ "uses": [
    { "target": "res:apps/thing/events", "role": "writer" },
    { "target": "res:apps/thing/bus",    "role": "reader" } ] }
```

Delivery: each granted resource appears in the backend env as
`XBIN_RES_<NAME>` (name uppercased; e.g. `events` → `XBIN_RES_EVENTS`).
For brokered types (kv/blob/bus/cron) the value is the canonical id you pass to
the APIs; for **filesystem** it's a directory path, and for **sqlite** a file
path (both a real rw path bound into your sandbox — the *decrypted* mount,
see §Encryption). The on-disk bytes are ciphertext under
`data/resources-enc/<scope>/` — gitignored, captured by backups.

That `<scope>` is the scope's **data key**: its path with `/` written as `~`
(`apps/thing` → `apps~thing`; workspace-level resources use `workspace`).
Two paths can map to one key (`apps/thing` and a directory literally named
`apps~thing`, or a scope at a top-level `workspace/`), so each key has one
holder: the scope that had it first (D118). It keeps the key once its
directory is gone, while its data stays on disk under the key: re-created
at its own path it gets it back, and only a workspace admin hands it to
another (`bx tile-names release|assign`, [elements.md](/docs/elements.md)
§Tile paths and the names xbind keeps). A scope whose key another scope
holds keeps being a scope, but none of its resources are provisioned, and
its tiles show a manifest error naming the holder (`bx doctor`,
`manifestError`). Rename its directory. Creating a tile at such a path is
refused, and so is a `~` in a new tile's path.

Roles: `reader` / `writer` as usual (`subscriber`/`publisher` accepted for
bus).

## Encryption at rest

**Resource state is always encrypted at rest under vault-derived keys** — there
is no plaintext resource path. `filesystem`, `sqlite`, and `blob` are each a
per-resource gocryptfs mount (xbind mounts the *decrypted* view into your
sandbox); `kv` values are envelope-encrypted per bucket. It's **transparent to
your code** — you always read and write plaintext; only the on-disk bytes
(`data/resources-enc/…`, `data/kv.db`) are ciphertext, so a stolen disk or backup
snapshot yields nothing without the key. The key comes from the vault barrier —
a passphrase / manual unseal in production, or a built-in dev key under a bare
`make dev` ([auth.md](/docs/auth.md)). Consequences:

- **If encryption can't run, the resource is unavailable — never plaintext.** A
  component that uses a `filesystem`/`sqlite`/`blob`/`kv` resource is **held**
  (won't spawn) while the vault is sealed or gocryptfs is missing, and
  `kv`/`blob` API calls return `503`. A call to a held component's backend
  answers `502` naming the resource and the cause ("component apps/x is held:
  it uses the encrypted resource res:apps/x/db, and …"). Everything resumes on
  unseal. Where a `filesystem` or `sqlite` resource of its own can't be
  mounted, a start of the component answers the same, a version that runs
  goes on, and the next request tries again: it works once the cause is gone,
  and nobody has to save or restart anything. A `blob` that can't be mounted
  holds nobody; the calls for it answer `503`. Admins get an alert that names
  the volume and the cause (kind `unmountable-volume`), until a mount works.
- **A volume is mounted while something uses it**, and for five minutes after:
  while a backend or a tile sandbox runs that has it, and while a blob is read
  or written or a backup is made. Neither unsealing the vault nor saving a file
  mounts one. A tile that nobody used for a while so answers its first request
  a little later, by the time its volumes take to mount (about a twentieth of a
  second). A volume made before v0.3.107 takes longer, and stays mounted for an
  hour. `XBIN_VOLUME_IDLE` sets another time for all of them, or keeps what was
  mounted once until the vault is sealed ([config.md](/docs/config.md)).
- **The decrypted views are xbind's.** They are mounted under the workspace's
  `.xbin/resenc/` while they are in use, and the rest of the time there is no
  folder. A script on the server that wants a tile's files asks the tile for
  them, or takes them from a [backup](/docs/overview/14-lifecycle.md).
- **Sealing ends every decrypted view.** The components using one are
  stopped first. A view that something still has then (a backup or a blob
  download reads a file in it, a sandbox hasn't ended) is detached at once,
  and its gocryptfs ended after a few seconds' grace for the holder to let
  go: nothing reads or writes it decrypted after the seal, and its key is
  out of memory. A view that can't be ended is named in the seal's answer
  (`resourcesError`; `bx vault seal` fails) and in xbind's log.
- **On Ubuntu, AppArmor must let `fusermount3` mount under the workspace.**
  gocryptfs mounts through `fusermount3`, whose AppArmor profile allows FUSE
  mount points only under home dirs, `/mnt`, `/media` and `/tmp`. With the
  workspace elsewhere (the installer's `/opt/xbin/workspace`) every mount
  fails, those components don't start, and xbind logs `resource encryption:
  mount failed … fusermount3: mount failed: Permission denied` followed by
  the fix, which the admins' alert has too. The system installer adds the rule
  for you (D110,
  [operations](/docs/overview/15-operations.md)); by hand, as root, for a
  workspace at `/srv/ws`:

  ```sh
  sudo tee -a /etc/apparmor.d/local/fusermount3 >/dev/null <<'EOF'
  # BEGIN xbin (install.sh) — encrypted resources (gocryptfs) under the workspace
  mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> "/srv/ws/.xbin/resenc/**/",
  umount "/srv/ws/.xbin/resenc/**/",
  # END xbin
  EOF
  sudo apparmor_parser -r /etc/apparmor.d/fusermount3
  ```

  The tiles then work at their next request. xbind needn't be restarted.
- **A server has a limit of FUSE mounts, and each mounted volume is one.**
  `fusermount3` refuses a user that isn't root another mount once the server
  has `mount_max` of them (`/etc/fuse.conf`, on openSUSE `/etc/fuse3.conf`),
  everybody's counted: 1,000 where the file doesn't say. At the limit xbind
  closes the volumes that nobody has used for longest. Where all are in use, the
  tile whose volume would come next doesn't start and says "the server's limit
  of FUSE mounts is reached: mount_max in /etc/fuse.conf". The system installer
  sets 20,000, at an upgrade too, and keeps a higher number; for a user install
  root adds the line once:

  ```sh
  printf '\nmount_max = 20000\n' | sudo tee -a /etc/fuse.conf
  ```

  The file is read at every mount: a volume that was refused is mounted at the
  tile's next request. `bx doctor` and the admin console (runtime → resources)
  say how near the limit is. An xbind that runs as root has none.
- **Backups are sealed.** `bx backup` reads the *decrypted* data and xbind
  seals every archive itself under a backup key the vault's data key wraps
  (AES-256-GCM), so the archiver tile only ever holds ciphertext; a plain
  archive made before sealing still restores. Restoring on a new machine
  needs the exported key bundle (`bx backup keys export`) and the vault
  passphrase; `bx backup erase` crypto-erases a tile's backups
  ([14-lifecycle.md](/docs/overview/14-lifecycle.md) §Sealed archives). No
  backup runs while the vault is sealed or not set up yet.
- **What a volume keeps, and when xbind stops.** The decrypted view has no
  write cache: a `write` that returned is in the ciphertext files on the
  host before it returns, and on disk as any host file is (at once after an
  `fsync`, which reaches the ciphertext file). When xbind stops
  (`systemctl stop`/`restart`, an upgrade), your backend gets SIGTERM and
  5 s, and its volumes stay mounted for it until it has exited: a backend
  that saves on SIGTERM — appends a line and fsyncs, commits a row, closes
  its database — keeps it, as it would in a plain directory. xbind
  unmounts the volumes after the backends; each volume's gocryptfs ignores
  the service manager's stop signal, and ends with xbind if xbind dies
  (xbin's gocryptfs, `-xbin-stop-fd`; a distribution's, if xbind found
  one on `PATH` instead, still ends on the signal).
  (Through v0.3.88 it ended on that signal: harmlessly as a rule — it kept
  serving the sandboxes that still had the view mounted — but at once when
  xbind itself had a file of the volume open at that moment, a backup
  reading it, and a save under way then failed with "transport endpoint is
  not connected". D274; [isolation.md](/docs/isolation.md) §The backend
  sandbox.)
- **What a power cut leaves.** What was `fsync`ed is there, with its name
  and the folders it is in. What was being written at that moment is old,
  new or lost. One thing is different from a plain directory: a volume is
  encrypted in blocks of 4,096 bytes, and a block that was written only half
  can't be read at all, nor what was in it before. A line that is being
  added to a file can take the lines in the same block with it, synced or
  not, and reading them is an I/O error (`EIO`) where a plain file would
  have garbled bytes at most. The same when a volume's gocryptfs is killed.
- **A SQLite database survives that with SQLite's own settings**
  (`journal_mode=DELETE`, `synchronous=FULL`, pages of 4,096 bytes). SQLite is
  made for garbled bytes in what it wrote last and not for an error, so xbin's
  gocryptfs reads such a block as zeros wherever SQLite then puts it right by
  itself or has no use for it: the beginning of a rollback journal, the first
  page of a database with its journal or log beside it, a free page of a
  database, and a `-shm` file. Two things that doesn't cover: a write-ahead log
  (`journal_mode=WAL`), and a transaction larger than SQLite's cache (2 MB if you
  set nothing). SQLite adds to those in the middle of a block. If the power goes in
  that moment, or the volume's gocryptfs is killed, the block can't be read any
  more, and the database may answer with an I/O error from then on. So may one with
  smaller pages, which share a block (`PRAGMA journal_mode=DELETE; PRAGMA
  page_size=4096; VACUUM;` makes them larger). With `synchronous=OFF`, or
  `journal_mode=MEMORY` or `OFF`, a power cut can break a database anywhere.
- **The undo log covers those two as well. It is new, and off unless you switch it
  on**: `XBIN_VOLUME_UNDO=on` in xbind's environment ([config.md](/docs/config.md)),
  for all volumes and homes, from xbind's next start. Before gocryptfs writes
  again into a block of a journal or a log that was synced, it keeps the old bytes
  in a file of its own; the next mount puts them back where the block can't be
  read. A database with pages of 4,096 bytes or more then has what SQLite promises
  for any disk. With `synchronous=FULL` each transaction that was told as done is
  there (with `journal_mode=DELETE` the very last one only with `EXTRA`). With
  `NORMAL` a power cut may take the last ones, and breaks nothing. With WAL and
  `FULL` it costs one more sync for each commit, so a commit takes about twice as
  long; databases in one volume that commit at the same time share it. With `NORMAL`
  it costs none until the next checkpoint. With a rollback journal and `FULL` none,
  unless a transaction is larger than SQLite's cache; with `NORMAL` one for each
  commit. No other file pays anything.
  With it a journal that SQLite uses again (`journal_mode=PERSIST`, or a rollback
  journal with `locking_mode=EXCLUSIVE`) is emptied each time SQLite ends or begins
  it, so that nothing of the last transaction is in the way after a power cut. It
  stays as long as it was (rounded up to 4,096 bytes) and reads as zeros behind what
  the present transaction has written, and takes no room for them. So on a full disk
  such a database can't be written, as one with `journal_mode=DELETE` can't.
- **On a full disk** a write fails ("no space left on device", SQLite's
  "database or disk is full"), and what was there before stays as it was. Where
  the file system has no room even to put that back (btrfs), gocryptfs keeps it
  in memory and does it within seconds of there being room; until then nothing
  more can be written to that file. xbind's log says so. Make room before you
  stop xbind then: the block that waited can't be read any more at the next mount
  (but for a database whose undo log is switched on).
- **When a file can't be read.** The program that reads it gets `EIO`, and
  xbind's log says which tile, resource, file and block it was, once for each
  file while xbind runs. It may be a block that was written only half, or that
  has changed on the disk since, or the disk itself refuses to read. Admins get
  one alert for each volume that has such files (kind `unreadable-file` in
  `GET /alerts`), until one of them dismisses it. Of a person's partition the
  log and the alert say whose it is and which resource, never a file. (It takes
  the gocryptfs that comes with xbin: with another in `XBIN_GOCRYPTFS`, or a
  distribution's, nobody is told.)

  Look before you restore anything: a database may be whole all the same.
  `PRAGMA integrity_check`, run by the tile's backend, says whether it is; the
  tile's terminal doesn't see its database. With `journal_mode=WAL` the page
  that can't be read may be in the log too, and the next checkpoint writes it
  anew; until then a plain copy of the file fails (`PRAGMA
  wal_checkpoint(TRUNCATE)` makes one at once). If the database isn't whole, a
  backup brings the file back; nothing else does.
- **What is gocryptfs's own in a volume's ciphertext folder**
  (`data/resources-enc/<scope~key>/<name>/`): `gocryptfs.conf`, the volume's
  key, wrapped by the vault's; `gocryptfs.diriv`, in each folder, 16 bytes
  the names in it are encrypted with; and, where it is switched on,
  `gocryptfs.xbin-undo`, the undo log, a megabyte or so at most and encrypted like
  the files it is for. It is there while the volume is mounted and has a database in
  use, and a proper unmount removes it. All else there is what your code stored, under encrypted
  names (for a name of more than 175 bytes two files,
  `gocryptfs.longname.…`). A gocryptfs that doesn't know the last one
  passes over it, says `could not decrypt entry "gocryptfs.xbin-undo"`, and
  its `-fsck` counts it as one corrupt entry (exit status 26).

  An undo log in a volume that isn't mounted says that the last mount was cut
  short, or that the disk was full at its end. Leave it where it is, for the
  next mount needs it, and take it along when you copy the folder. If it can't
  be used then (the disk can't read it, or has no room for what has to be put
  back), the volume isn't mounted: the tile is held, xbind's log says why, and
  the next try may work. Move the file
  away only if none does, and see whether the databases are whole. If somebody
  else has the folder locked (another gocryptfs; on a network disk for some
  minutes a server that lost its power), a mount waits three seconds and goes
  on without an undo log. xbind's log says so, and the first mount that has the
  lock puts right what is still half written.

  Each folder has its 16 bytes a second time, in the attribute
  `user.xbin.diriv`: if the file is lost it is written again from there, unless
  the names in the folder can't be read with them. A copy without attributes is
  as good. Bring a ciphertext folder back from a copy while the tile is stopped,
  not under it. A volume whose making was cut short is finished at the tile's
  next start. Nobody can read a volume without its `gocryptfs.conf`. If that is
  gone and the folder isn't empty, nothing in the folder is changed: the tile is
  held, and xbind's log says which file to bring back from a copy.

`--insecure-vault` (or `--no-auth`) leaves the vault without a key: secrets
are stored plaintext, and a component that uses a `filesystem`, `sqlite` or
`blob` resource is **held** — there is nothing to encrypt its volume with,
and no plaintext volume. Those setups are for throwaway inspection.

## kv — small structured state

Namespaced key-value store (single workspace bbolt db under the hood).
Values up to 1 MiB. Keys are strings; use `/`-separated prefixes and the
prefix-list to model collections.

```go
kv := xbin.KV(xbin.Resource("events"))
kv.PutJSON("2026-07-02/standup", ev)
var ev Event; err := kv.GetJSON("2026-07-02/standup", &ev)
keys, _ := kv.List("2026-07-02/")
kv.Delete("2026-07-02/standup")
```

HTTP (any language, via the gateway with your instance token):

```
GET    /api/xbin/kv/res:apps/thing/events/?prefix=2026-07-02/   → {"keys":[…]}
GET    /api/xbin/kv/res:apps/thing/events/<key>                 → raw bytes
PUT    /api/xbin/kv/res:apps/thing/events/<key>   (body = value)
DELETE /api/xbin/kv/res:apps/thing/events/<key>
```

## blob — files with a home

A directory served/written through the broker. For attachments, uploads,
generated artifacts. 256 MiB per write.

```
GET    /api/xbin/blob/res:apps/thing/files/          → {"entries":[…]} (dirs end with /)
GET    /api/xbin/blob/res:apps/thing/files/a/b.png   → bytes
PUT    /api/xbin/blob/res:apps/thing/files/a/b.png   (body = content)
DELETE /api/xbin/blob/res:apps/thing/files/a/b.png
```

A PUT replaces the blob whole: the new bytes are written beside it and put
in its place, so a reader sees the old file or the new one, and a failed
upload leaves the old one. An upload that is still under way ten seconds after
somebody has reset, restored or deleted the data is answered 503 ("cut off, and
nothing was written …", with `Retry-After`), and a download ends short of its
`Content-Length`. Only the API writes a blob volume, so it holds
regular files and directories only: a symbolic link or a FIFO in it (left
there while the volume was another type's, below) is never followed or
opened — a read of it answers 404, a PUT at its name replaces it, a DELETE
removes the link itself, and a path through one answers 404 (409 for a
PUT).

### Changing a resource's type

A resource's data is its scope and name, not its type: re-declare
`"store"` from `filesystem` to `sqlite` in `scope.json` and the backend
finds the same files. Two changes are not the same:

- **`filesystem` or `sqlite` → `blob` is refused** (since 2026-11-27). A
  filesystem or sqlite resource is bound into the scope's backends, which
  write it directly; the blob API is xbind's own and serves only what it
  wrote. A volume that was ever mounted as a filesystem or sqlite resource
  answers every blob route with 409 ("… its volume was mounted as a
  filesystem resource …"), and a deployment's seed of it fails saying the
  same. Declare it `filesystem` (or `sqlite`) again, or declare the blob
  under a **new name** and copy what it needs into it through the backend
  (its own scope's blob is reachable with its credential).
- **`blob` → `filesystem` or `sqlite` works**: the backend gets the files
  the API wrote. From then on the volume is a backend's, and declaring it a
  blob again is refused as above.

While the backend of a pinned deployment runs (live reload paused, or a version
deployed), a new version that changes a type as below isn't started, and the
deploy fails with the reason. The running version would lose that data from the
moment the new one starts, also if the new one then failed:

- `blob` → `filesystem` or `sqlite`;
- in a tile that runs containers (`cap:containers`), `filesystem` → `sqlite`
  or `blob`, and `sqlite` or `blob` → `filesystem`: a container store is
  mounted in a way of its own.

Declare the resource under a **new name** and copy what the new version needs
into it. Every other change of type starts.

xbind records what each volume was mounted and handed to a backend as —
before any backend gets a bind on it — in its own state
(`data/resource-types/`, laid out as `data/resources-enc/` is; the record
goes where its volume goes), never in the volume. A volume with no record —
every volume before 2026-11-27 — takes the type it is declared with at the
vault's next unseal, or where `main` doesn't declare it when it is next mounted.

## bus — cross-app reactivity

In-memory pub/sub topics. **At-most-once**: subscribers that are offline
miss messages — the bus is for "something changed, go look", not for
durable queues. Keep the truth in kv/sqlite and treat bus messages as cache
invalidation.

Publish (backend):

```go
xbin.Publish(xbin.Resource("bus"), "events/created", ev)
```

Subscribe (frontend — this is how an email widget updates live when the
calendar changes):

```js
xbin.bus.on('res:apps/thing/bus/events/', (topic, data) => refresh());
```

Publishing over HTTP:
`POST /api/xbin/bus/publish {"resource":"res:…","topic":"…","data":…}`.

A backend that must *react* to bus traffic registers a **push
subscription** (D85) instead of holding a socket (idle reaping would sever
it): xbind POSTs each matching event to one of its own endpoints, starting
an idle backend the way a cron tick does.

```
PUT /api/xbin/bus/subscriptions
{"name":"deploys","resource":"res:apps/ci/bus","prefix":"deploy/",
 "path":"/on-deploy","role":"writer"}
```

- The subscriber needs `reader` on the bus (declare it in `uses`); it is
  checked at registration and again at every delivery. Like cron, a
  component subscribes only itself (the owner may name one with
  `component`); `role` (default `writer`) is what the delivery carries.
- Each delivery is `POST <path>` with `X-XBin-From: xbin/bus` and
  `{"id","subscription","resource","topic","data","ts"}`; `id` is the
  event's, shared by every subscription it reaches.
- **At-most-once**, like the bus: one queue per subscription (256; the
  newest dropped when full), one POST in flight, 2 min timeout, no retries,
  and at most 100 events a second (a loop guard for a handler that
  publishes to the bus it consumes). Treat it as "go look", keep truth in
  kv/sqlite.
- Idempotent by name (subscribe at every start); ≤64 per component.
  `GET /api/xbin/bus/subscriptions` lists yours with
  delivered/dropped/failed counters and the last error;
  `DELETE /api/xbin/bus/subscriptions/<name>` removes one. SDK:
  `xbin.Subscribe` / `xbin.Unsubscribe` / `xbin.BusEvent`.
- They persist, ride along in the component's backup, and pause while the
  component is disabled; a subscriber that no longer exists loses them.
- In a tile deployment that isn't the primary they deliver to that
  deployment (§Tile deployments below), unless a tile manager switched its
  deliveries off: then the subscription answers 200 with `"dormant": true`
  and receives nothing. A subscription on the tile's own bus receives only
  events published in its deployment's data; one on another scope's bus
  receives that scope's primary's, under the edge policy.
- In a partitioned tile ([partitions.md](/docs/partitions.md)) each
  person's partition subscribes for itself (at most 16): it receives its
  own partition's events on its scope's bus — which start it only when its
  own tile published them — and a shared bus's, or one another tile
  published for the person, only while it runs (counted as `dormantDrops`
  otherwise) — never the global instance's. Another partitioned tile's bus
  needs the person to be able to read that tile (and, with the
  `partitionConsent` policy on, their consent, unless the bus is shared):
  403 otherwise.

Document your topics in your `API.md` — they're part of your contract.

## cron — scheduled work

Elements register jobs that call **their own endpoints** on a schedule
(cron can't be aimed at other elements; the owner can register anything).
Invocations arrive as `POST <path>` with `X-XBin-From: xbin/cron` and the
role you chose at registration (a job is self-targeted — a tile is already
admin of itself — so the role isn't separately vetted). Jobs persist across
restarts; a tick on an idle backend wakes it (lazy start), so cron + idle
reaping compose correctly.

```
PUT /api/xbin/cron/jobs
{"name":"sweep","resource":"res:apps/thing/cron",
 "schedule":"*/5 * * * *","path":"/sweep","role":"writer"}
```

A job's `name` is a short label: at most 128 characters, no control or
formatting character (a name a tile registered before this rule keeps
working; a workspace agent's tile read shows names past 64 characters cut
short). Schedules: standard 5-field cron or `@every 30s` / `@hourly`, on the
clock of the machine xbind runs on (the list's `zone`) unless it names another:
`CRON_TZ=Europe/Warsaw 0 9 * * *`. List:
`bx cron ls` or `GET /api/xbin/cron/jobs`. Delete:
`DELETE /api/xbin/cron/jobs/<name>`. Failures are logged (xbind log +
component log); there are no retries — make handlers idempotent and let the
next tick catch up. In a tile deployment that isn't the primary a job ticks
that deployment (§Tile deployments below); while a tile manager has its
deliveries off it is dormant — registered (`"dormant": true`), never
ticking. In a partitioned tile ([partitions.md](/docs/partitions.md)) each
person's partition schedules its own jobs — at most 16, none more often than
once a minute — which tick that partition while its person can use the
tile; a tick whose start is deferred (too many people's instances starting)
is tried again before the next one is due.

## filesystem — a persistent read-write directory

The primitive for "my backend needs a real writable directory": a db, a cache,
generated files, a git checkout, whatever. xbind binds it read-write into your
sandbox and backs it up.

```jsonc
{ "resources": { "store": { "type": "filesystem" } } }
// component: { "uses": [{ "target": "res:apps/thing/store", "role": "writer" }] }
```

Same-scope components get `XBIN_RES_STORE` = a **directory** path.
**Write only inside it** — anywhere else is the backend's
throwaway overlay (lost on restart, not backed up).

```go
dir := xbin.Resource("store")             // == $XBIN_RES_STORE, a directory
os.WriteFile(filepath.Join(dir, "notes.txt"), data, 0o644)
db, _ := sql.Open("sqlite", filepath.Join(dir, "app.db")+"?_pragma=journal_mode(WAL)")
```

### Container stores (cap:containers scopes)

A container layer store is the one workload a normal encrypted mount can't
host: podman writes `0555` layer directories and then creates inside them,
chowns files to arbitrary sub-uids, and expects whiteouts and file
capabilities to round-trip — all things an unprivileged FUSE daemon doing the
real I/O must refuse. So **filesystem resources of a scope holding
`cap:containers` mount in gocryptfs *single-tenant mode*** (an xbin patch,
`hack/gocryptfs-patches/`), automatically:

- **Ownership, mode, and special files are virtualized**: chown/chmod/mknod
  always succeed; uid/gid/mode/rdev live in an *encrypted* xattr on the cipher
  file, so identity metadata is as opaque at rest as contents. Device nodes,
  FIFOs and whiteouts are stored as empty cipher files with their virtual
  type. `security.capability` round-trips (encrypted) so file caps in image
  layers survive.
- **No permission checks inside the mount.** The mount serves exactly this
  scope's sandboxes — which already share the resource read-write — so
  reaching it *is* the access decision. Nothing outside the sandbox can see
  the decrypted view (the mountpoint sits under xbind's 0700 runtime dir).
- **Same on-disk format.** Granting or revoking `cap:containers` changes how
  the store is mounted, and existing files keep working (files written pre-grant
  appear with their real attributes). A mount has one mode at a time, so
  whatever has the scope's filesystem resources stops for it: the backend of
  every tile of the scope, of each deployment and person, and the tile sandboxes
  that mount one. The backends that ran start again at once, a moment later;
  a sandbox keeps its state, and its manager starts it again. An org's policy
  that takes `cap:containers` away does the same.

Requirements (checked by `bx doctor`): the xbin-built gocryptfs (`make build`
applies the patchset — a stock binary refuses with a pointed error, never a
silently broken store) and `user_allow_other` in `/etc/fuse.conf` (the system
installer enables it; user-mode installs need root to add it once).

Known limits: symlink ownership is not preserved (Linux forbids user xattrs
on symlinks — extraction still succeeds; `podman diff`/commit see them
daemon-owned), and creating *real* device nodes stays kernel-refused for
rootless podman on any filesystem — extraction skips them, same as on a plain
directory.

## sqlite — a filesystem resource pointed at a db file

A convenience over `filesystem` for the common "I just want one sqlite db" case:

```jsonc
{ "resources": { "db": { "type": "sqlite" } } }
```

Same rw-directory mechanism, but `XBIN_RES_DB` is the `.sqlite` **file** path —
just open it. Use WAL if multiple same-scope components share it. Prefer
`filesystem` when you need a general directory rather than a single db.

In Go use **`modernc.org/sqlite` v1.60.1** (`go mod edit
-require=modernc.org/sqlite@v1.60.1`, or the line by hand in `go.mod`), which
needs no CGO. After the first tile that uses that version xbind compiles
it once for the whole server and keeps its sources: every new tile with it then
builds as fast as one without a database. The first one, and a tile with any
other version, has it downloaded and compiled for itself, some 20 s of processor
time and 350 MB on the drive.

```go
db, _ := sql.Open("sqlite", xbin.Resource("db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
```

`modernc.org/sqlite` reads only `_pragma=name(value)` (repeatable) and
`_txlock=` from the DSN; mattn-style keys like `_busy_timeout=5000` are
silently ignored, so a "busy" write fails at once instead of waiting.

**Cross-scope direct filesystem/sqlite is deliberately not a thing.** The path is
only handed to same-scope components; other apps go through your service API.
Sharing files across app boundaries welds schemas together — the whole point of
the roles/API model is to avoid that.

## Tile deployments: data per deployment

A tile can run several deployments of its code
([tile-deployments.md](/docs/tile-deployments.md)). The primary keeps the
data this page describes; each other deployment (`dev`, …) has data of its
own, so testing against it never touches what everyone else sees.

- **Its own data in the tile's scope.** Each deployment beyond `main` keeps
  its own kv, blob, bus and filesystem and sqlite volumes in its tile's scope.
  The scope's tiles that each have a deployment of the same name share that
  data, as the scope's tiles share the primary's. Resource ids and
  `XBIN_RES_*` values are the same in every deployment — a file resource's
  path is bound to the deployment's own volume — so code that stores absolute
  paths keeps working, and nothing in your code changes. kv, blob and bus
  calls resolve in the caller's deployment's data.
- **Declared by its own code.** A deployment's resources are what its own
  code's `scope.json` declares: a pinned deployment's checkpoint, the live
  reload target's work tree. A checkpoint that is about to run gets its
  resources before it starts
  ([tile-deployments.md](/docs/tile-deployments.md#what-a-pinned-deployment-runs)).
  A resource the primary's code doesn't declare exists only in the deployments
  that do. Beyond `main`, a deployment's data
  holds at most 64 resources, and its volumes mount on first use (a start, a
  blob request).
- **Other scopes read-only.** Other scopes' data, and the workspace's, are
  read-only to non-primary deployments: a write answers 403 `<tile>+<name>
  may not write <res>: non-primary deployments reach other scopes read-only
  (edge policy "read")`.
- **Registrations are the deployment's own.** A deployment beyond `main`
  registers cron jobs and bus push subscriptions into its own store, never
  `main`'s, and they fire for it: a tick or delivery always reaches the
  deployment that registered it, never the primary. A tile manager can
  switch a non-primary deployment's deliveries off (`main` beside another
  primary included; on by default): its registrations are then dormant
  (registering still answers 200, with `"dormant": true`) — a dormant job
  doesn't tick and a dormant subscription receives nothing — until they are
  switched on again or it becomes the primary. A tile's credential lists its own
  deployment's jobs and subscriptions: rows carry `deployment` (absent for
  `main`) and `dormant` (absent while active), and bus rows count
  `dormantEvents`. Admins pass `?deployment=<name>` to list, register or
  delete another deployment's, and the answer echoes it. A registration on
  another scope's resource is refused while its edge is `block`, and stored
  under `read` (a subscription then reads that scope's primary's bus, its
  edge re-checked at every delivery). Each deployment may hold 64 push
  subscriptions. `bx
  deployment run-now` delivers one job of a non-primary deployment once, as
  `xbin/cron` with the job's role, whatever its deliveries switch says (one
  run of a job at a time).
- **Where it comes from.** A new deployment's data starts empty, unless a
  tile manager seeds it from the primary's: kv consistent at one moment,
  each SQLite database at one point in time, files and blobs file by file,
  or everything at one point in time with the primary stopped (required for
  a container store and for a VM primary with file resources). A seed copies
  the resources both deployments' code declare with the same type; those
  only the new code declares start empty, the rest are skipped and listed.
  Special files (FIFOs, sockets) aren't copied, and neither are the vault,
  cron jobs, bus subscriptions or registrations. An admin can back a
  deployment's data up, now or on a schedule of its own, and restore an
  archive into it, replacing what it held (`/api/xbin/deployments/backup`,
  `restore`: [protocol/deployments.md](/docs/protocol/deployments.md)).
- **Reset** empties it: terminal level on every tile of the scope that has
  that deployment (the refusal names the tile that blocks), `main`'s only by
  a tile manager while `main` isn't the primary, never data some tile serves
  as its primary, never `res:workspace/*`.
- **While a seed, reset or restore runs**, that data's kv, blob and bus
  requests answer 503 with `Retry-After`, the deployments using it don't
  start, and another such act answers 409. One cut short leaves the data
  partial, and its deployments refuse to start (`<act> of <scope> for <name>
  failed at <step>: reset or seed again`; after a restore: `restore it again, or
  reset or seed it`) until one of those is done. The
  state shows as `original` (`main`, untouched), `empty`, `seeded`,
  `restored` or `partial`.
- **Removal.** Removing a deployment deletes its data only with the scope's
  last tile that has that deployment. Data no tile claims any more (a
  `scope.json` that went away, a deployment record gone) is kept 14 days,
  listed to admins, then deleted; `main`'s data is never collected.
- **Disk.** Each deployment's data beyond `main` is a quota bucket of its
  own, at the scope quota or a lower per-deployment `diskGiB` limit (the
  lowest among the tiles sharing it), which a tile manager sets on the
  scope's root tile. When the workspace disk is low, non-primary data is
  write-blocked first (507).
- **On disk** it sits under `data/resources-enc/.deployments/<scope>/<name>/`
  (its `kv.db`, and `fs/<resource>/` per volume), apart from the primary's;
  a scope whose data key is longer than 200 bytes can't have deployments
  beyond `main`.

## Partitioned tiles: `shared`

A tile whose `xbin.json` asks for `"partition"` ([elements.md](/docs/elements.md)
§Manifest) keeps its scope's data per partition. A resource of that scope
opts out with `"shared"`, keeping one copy:

```jsonc
{ "resources": {
    "db":   { "type": "sqlite" },                     // per partition (the default)
    "conf": { "type": "kv",     "shared": "read" },   // the global instance writes, people's partitions read
    "team": { "type": "sqlite", "shared": true } } }  // every partition reads and writes one copy
```

`shared` is ignored in a scope no tile partitions, so a template can ship it
ready, and on a `cron` resource. In a partitioned scope any other value, and
`"read"` on a `sqlite` resource (its readers write its journal), make the
tile's partition request invalid: its backend doesn't run, and the manifest
error names the resource.

What each partition sees:

- **The same names and paths.** `XBIN_RES_<NAME>` and `res:` ids are the
  same in every partition, so the code doesn't change: xbind binds each
  partition's own volume at the canonical path, and a shared one's single
  copy there. A `"read"` directory is mounted read-only in people's
  partitions; a `"read"` kv, blob or bus answers their writes 403
  `res:<scope>/<name> is read-only for people's partitions`.
- **Its own disk ceiling.** A person's partition is measured on its own
  (by default at the tile's per-namespace quota): when it is full, that
  person's kv and blob writes answer 507 — nobody else's.
- **On disk** a person's partition sits under
  `data/resources-enc/.partitions/<scope>/<deployment>/<partition id>/`
  (its `kv.db`, `fs/<resource>/` per volume and `ns.json`, which names
  the person), beside the tile's own data, which keeps today's keys and is
  the global instance's. Its volumes are mounted while an instance of that
  person runs or something else uses them, and for five minutes after, as every
  volume is — or for half a minute at most when xbind stopped the instance to
  make room ([partitions.md](/docs/partitions.md) §How people's partitions run).
- **Other tiles' access** is today's grants: an unpartitioned tile, or the
  global instance of a partitioned one, reaches the tile's own (global's)
  data; a person's partition of another partitioned tile reaches that same
  person's partition here, and only when they can read this tile (and, if
  the workspace's `partitionConsent` policy is on, have allowed it).

A partition's data is deleted 30 days after its person is deleted (or
their id is given to someone new) or its tile is removed (unless the tile
comes back), and at once when a tile manager switches the tile's partition
mode or the partition is reset ([partitions.md](/docs/partitions.md)).

## Choosing

| Need | Use |
|------|-----|
| A writable directory (files, caches, a git checkout, anything) | `filesystem` |
| App state, queries, transactions (one db) | `sqlite` |
| Settings, small documents, indexes by prefix | `kv` |
| Files | `blob` |
| "Something changed" notifications | `bus` |
| Periodic work | `cron` |
| Another app's data | **their API** with a `reader` grant |
| Credentials for external services | the vault ([auth.md](/docs/auth.md)) — not a resource, private per element |
