# Changelog

Builder-visible changes to xbind, `bx`, the SDK, core elements, and builtin
tiles — newest first. Entries marked **BREAKING** link a migration note under
`/docs/changes/` with exactly what to change; **read those after every xbind
upgrade** (`curl -s -H "Authorization: Bearer $XBIN_TOKEN"
"$XBIN_URL/docs/changelog.md?raw=1"` from any terminal).

Maintainers: every builder-visible change lands an entry here in the same
commit; breaking ones add `changes/YYYY-MM-DD-<slug>.md` (rules: repo
`AGENTS.md`).

## 2027-01-01

- **BREAKING for a backend that needs them: no io_uring and no user namespace of its own in a tile's backend**
  ([changes/2026-12-30-kernel-interfaces.md](changes/2026-12-30-kernel-interfaces.md)). v0.3.112 announced it and
  named the tiles that use them. In a backend, and in what it starts, the io_uring calls answer `ENOSYS` now, `clone`
  and `unshare` with `CLONE_NEWUSER` answer `EPERM`, and `clone3` answers `ENOSYS`, after which the C library uses
  `clone`. Many of the kernel's holes of the last years were in these two or were reached through them, and a server
  needs neither. It also closes the way that was left to a cipher socket (`AF_ALG`, refused since v0.3.112): a ring of
  io_uring made one. Node, Bun, Python, Go, threads, child processes and Chromium with `--no-sandbox` work as before.
  What stops working: a program made for io_uring alone (use epoll or threads), and one that builds a sandbox or a
  container of its own (`bwrap`, `unshare -U`, a browser without `--no-sandbox`: turn that off, the backend is in a
  sandbox already). A program that can't do without runs in a VM backend (`"vm": true`). Tiles with `cap:net-admin` or
  `cap:containers`, `setup` scripts, terminals, agent sessions and tile sandboxes keep what they had. Gone with it is
  what warned: the alert `refused-next`, its line in `bx doctor`, `refusedNext` in `GET /api/xbin/runtime`.

- **A Go tile uses its memory limit, and gives memory back when it is idle** ([elements.md](elements.md), *Small by
  default*). Go knows no limit by itself and lets its memory double before it collects, so a backend with more than half of
  its limit in use was ended for garbage: with 2 GB, one that needed 1.2. With `xbin.Serve` it collects before it holds 80 %
  of the tile's limit now, which xbind tells it (`XBIN_MEMORY_LIMIT`). And one that had needed much for a moment kept it for
  about five minutes; it has given it back after some ten seconds of doing nothing now: 420 MB came down to 20. Go tiles have
  both with the build that follows the upgrade; there is nothing to change. A tile that sets its own target keeps it. A
  version pinned to an older build, and a tile that serves without `xbin.Serve`, stay as they were.

- **Applying what your workspace agent proposed asks for no password any more** ([workspace-agent.md](workspace-agent.md)).
  A plan with an admin's line, a request from somebody else, and a plan that deletes a tile asked for a sign-in of the last ten
  minutes, or the password. The same change made by hand never did. Your ticks and Apply are enough now; warned lines still
  start unticked, and a deletion is still confirmed line by line. An admin who wants the password asked for turns that on:
  **Admin changes an agent proposes** on the agent's card on `/xbin/system`, or `PUT /api/xbin/delegate/workspace
  {"planPassword": true}`, from their own session. Adding a device asks as before. The app needs no update.

- **The review of a plan says each thing once, and shows it** ([workspace-agent.md](workspace-agent.md#approvals)). A
  binding was a sentence, two tags, a warning that said the sentence again, a before, an after and an effect. It is one line
  now: the tile with its icon, the slot, and what it is bound to as an element of its own, such as a host with its port. A
  warning is a few words in red, and xbind's whole sentences show when the pointer rests on an element. A plan of three lines
  or more begins with its contents, a row for each tile. What starts unticked, what can't be ticked and what needs an admin
  are as before, and a warning without short words is shown whole. The app's review reads the same. Tips on xbin's own sheets
  were drawn behind them and could not be seen: fixed.

- **The base image of a release has every tool it should, or there is no release.** A step of its build that couldn't
  download something was passed over, and only the build's log said so. Operators who build the image themselves: as before,
  what can't be had is left out and named at the end; `XBIN_ROOTFS_BEST_EFFORT=0` has the build end there instead.
- A plan's line on one of your own screens stays good when you only open that
  screen or bring a window to the front before you press Apply. It used to say
  the screen had changed.
- The workspace agent finds a session whose id has no letters in it, and can
  end it.
- A tile sandbox that is stopped in the instant its network comes up (its tile
  switched off, a policy, a seal) could keep its start for good: it could be
  neither started nor stopped again until xbind was restarted. It answers and
  ends stopped now.

## 2026-12-31

- **Security: a caller can't pose as somebody else with `X_XBin_User`**
  ([changes/2026-12-31-identity-headers-in-any-spelling.md](changes/2026-12-31-identity-headers-in-any-spelling.md)).
  xbind tells a backend who calls in `X-XBin-*` headers and strips the ones a caller sent, but
  only with dashes, in every version up to v0.3.111. To a backend in PHP, behind Python's WSGI,
  Rack or CGI the name with underscores is the same variable, so a visitor of a public tile
  could be anybody to it. They are stripped however they are spelled now. Backends in Go and
  Node were never open to this. Nothing changes for tiles; install this version soon.

- **Security. BREAKING for a backend that uses the kernel's ciphers: it gets no `AF_ALG` socket any more**
  ([changes/2026-12-30-kernel-interfaces.md](changes/2026-12-30-kernel-interfaces.md)).
  On a server whose kernel lacks the fix for CVE-2026-31431 (April 2026) a program with such a
  socket can become root of the server. In a tile's backend `socket(AF_ALG, …)` answers
  `EAFNOSUPPORT` now, as a kernel without these sockets does. A program asks for one by name
  (`socket.AF_ALG` in Python, OpenSSL's `afalg` engine), so few do; nothing in the base image and
  no tile that comes with xbin does. Use the language's own ciphers. Tiles with `cap:net-admin` or
  `cap:containers` keep theirs. What closes the hole for good is an updated kernel: see to that too.

- **Announced: from the next release on, a tile's backend may not use io_uring or user
  namespaces of its own**
  ([changes/2026-12-30-kernel-interfaces.md](changes/2026-12-30-kernel-interfaces.md)).
  Both work as before in this release, which tells you which of your tiles use one: `bx doctor`
  names them, and administrators get one alert for all of them together. xbind looks at the running
  backends every ten minutes and when `bx doctor` asks, so a program that lives for seconds can be
  missed: the note says how to try yours without, and what to use instead. Node,
  Python's uvloop and what else is built on libuv need nothing: they ask for io_uring at every start
  and go on without it, so they aren't named. Chromium runs with `--no-sandbox` in a backend already.
  What runs in a Docker container with its default settings runs without all three. New:
  `refusedNext` in `GET /api/xbin/runtime` while a tile uses one, the alert kind `refused-next`.

- **BREAKING: a tile's encrypted files are mounted only while something uses them**
  ([changes/2026-12-30-volumes-close-when-idle.md](changes/2026-12-30-volumes-close-when-idle.md)). Every `filesystem`,
  `sqlite` and `blob` resource is an encrypted volume, and all of `main`'s were mounted as long as the vault was open:
  a gocryptfs process each, with the volume's key in it, and one of the FUSE mounts a server allows. A volume is mounted
  by its first use now (a backend or a tile sandbox that starts, a call of the blob API, a backup), stays for as long as
  that takes, a slow download too, and goes five minutes after its last one, or an hour after for a volume made before
  v0.3.107. A workspace with fifty tiles that have two each had a hundred of these processes from the unseal on, which
  its restart waited for; it has those of the tiles in use. Nothing changes for tiles, frontends, `bx` and the API: the
  first request to a tile that stood still takes about a twentieth of a second longer. **Only a script on the server that
  reads tiles' files from `.xbin/resenc/` has to change**: most of the time there is no folder there now.
  `XBIN_VOLUME_IDLE` sets another time, or `off`. Nothing on disk is different.

- **BREAKING for a tile with a volume that doesn't mount: a backup has all of its data, or it fails**
  ([changes/2026-12-30-backups-have-all-the-data.md](changes/2026-12-30-backups-have-all-the-data.md)). A backup read the
  volumes that were mounted, and left out one whose mount had failed: it said ok, a restore of it brought the resource
  back empty, and retention deleted the older ones that had the files. Every volume is mounted before anything is sent
  now; one that can't be fails the backup and is named. Where that is an old resource that nobody uses, take it out of
  the tile's `scope.json`. An archive that is cut short isn't kept, whatever the archiver answered. Back every tile up
  once with this version.

- **An offloaded tile isn't backed up any more.** Its backup schedule went on after the offload and archived what was left
  here, an empty tile, as the newest version. Enabling the tile restored that one, and after as many nights as the schedule
  keeps backups the one that was the tile had been deleted: the tile came back without its code and its data. A schedule
  passes it over now, and `POST /backup` answers 409. Before you enable a tile that was offloaded with an older version,
  look at its versions
  ([changes/2026-12-30-backups-have-all-the-data.md](changes/2026-12-30-backups-have-all-the-data.md) says how).

- **Tiles are built with Go 1.27.5, and always with the newest from now on**
  ([changes/2026-12-31-go-1-27.md](changes/2026-12-31-go-1-27.md)). It was 1.26.3, whose
  library has known holes, and a tile's program contains what it uses of that. After the
  upgrade each Go tile is built once more at its first start, which compiles it whole: with 25
  tiles open that takes about a minute on a server with two processors and 2 GB, more where they are busy.
  Terminals have Go 1.27.5 as well.
  Your `go.mod`'s `go` line stays as it is. What differs for a tile that says 1.21 or 1.24:
  a request for several ranges of one file gets the whole file, and the words of
  `encoding/json`'s errors can be others.

- **A backend holds little while it does little**
  ([changes/2026-12-30-small-backends.md](changes/2026-12-30-small-backends.md)). A small Go
  backend held 4.6 to 6.4 MB of its own on four processors and 15 on 192; it holds 1.6 now, one
  with SQLite 2. A sandboxed backend gets no transparent huge pages it didn't ask for, where the
  system gives them to everybody (Debian does), and a Go backend starts with `GOMAXPROCS=16` on a
  server with more than 16 processors. A tile that computes on all of them, or on a heap of
  hundreds of megabytes, takes either back with one line in `main`
  ([elements.md](elements.md), *Small by default*). Backends in a VM, tiles with containers or a
  GPU, terminals, tile sandboxes and builds are as they were.

- **More people on a tile at once: they are weighed, not counted**
  ([changes/2026-12-30-people-by-memory.md](changes/2026-12-30-people-by-memory.md)). Each
  person's instance of a partitioned tile was reckoned at 96 MB, so with 4 GB the eleventh person
  got "too many people's instances", of a tile that takes 3 MB a person too, and 32 a tile was the
  end on any server. What counts now is what the instances take: a quarter of the memory for one
  tile's people, half for everybody's ([partitions.md](partitions.md), *Limits*). With 4 GB that is
  some three hundred people of a small tile and thirty of the agent template. As many as got in
  before still do, whatever they take. Many who come at the same moment start a few at a time, and
  the others wait for some seconds. While the server is short of memory, the instances that
  nobody used for the longest stop first; none that is in use, or that somebody has open. If it runs
  out all the same, the kernel ends a person's instance before an ordinary tile
  ([isolation.md](isolation.md), *Resource limits*). A number that an admin set stays that number,
  and a tile manager's still only lowers what there is.
  `GET /api/xbin/partitions?tile=` and `POST /partitions/limits`: where no number is set,
  `maxRunning` is how many could run at once as things are now, and the new `byMemory` is true;
  `atMost` is the number that was set, if one is; the tile's writers, managers and admins also get
  `running`, `fits`, `takesBytes` and `budgetBytes`. `capsHit` has the kind `memory`.
  `bx partition limits`, `bx doctor` and the admin console's Partitions view say it in these terms
  (`bx builtin update` for the console).

**Post-quantum cryptography**

- **Whoever runs the Public HTTPS (Traefik) tile should update it: visitors get a post-quantum key exchange**
  ([changes/2026-12-31-public-https-post-quantum.md](changes/2026-12-31-public-https-post-quantum.md)).
  After the upgrade: `bx builtin update traefik --safe`, or the Tile Manager's Updates. Its version 13 has Traefik 3.8.3
  instead of 3.1.7 of October 2024. A browser of today gets X25519MLKEM768 from it, which a quantum computer can't undo
  later, and an older one what it got before. Until then a public address has X25519 alone. The update takes seconds and
  ends the connections that are open; certificates stay. The setup also checks the SHA-256 of what it downloads. While that
  can't be had, the sites go on with the Traefik that was there, also after a restart of xbind, and the tile's page says so.
  And the first visitor after a start no longer gets Traefik's own certificate for a moment.

- **What a front needs for the same** is a table in [install.md](install.md#key-exchange): nginx, Caddy, Cloudflare,
  Google's and Amazon's load balancers, Tailscale, WireGuard, and a command that shows what yours agrees on. xbind's own TLS
  (`--ingress-cert`), what it asks of others, and tiles' Go programs have it already; tests hold on to that now.

- **New for tiles with a `setup`: `"setupFallback": true`** ([elements.md](elements.md)). While the setup fails, or hasn't
  run yet on a new base image, the backend starts with the environment that it had before, and the setup is tried again by
  itself. Without the key all is as it was: a failed setup keeps a tile that isn't up down until the next save.

- **Fixed: a running backend could lose what its `setup` had installed.** Its environment was removed as soon as the next
  one was built, also when the next backend then didn't come up and the old one went on.

- **SSH into sandboxes takes post-quantum keys** (`sandbox-terminal` v22; `API.md` in the tile, SSH). The US government
  asked on 2026-12-30 to replace Ed25519 and P-256. With OpenSSH 10.6 or later make a key with
  `ssh-keygen -t mldsa44-ed25519`, with an older one `ssh-keygen -t rsa -b 3072`, and add it on the tile's page, which has
  both commands. Every key that is registered goes on. The tile also has a second host key of the new type. The one it had
  stays, so no ssh warns; OpenSSH 10.6 learns the second when you log in. As long as the first is there, somebody who has
  broken it can pose as the tile: `API.md` has the line for `~/.ssh/config` that asks for the new one alone. What a
  connection carries was agreed on with X25519 and ML-KEM-768 before, for clients that know it (OpenSSH 9.9, PuTTY 0.83); a
  key exchange hashed with SHA-1 isn't offered any more. Update the tile to get it (`bx builtin updates`). It needs Go 1.27
  on the server, which xbin's own is; with an older Go in `/usr/local/go` the tile runs as before and refuses such keys,
  saying why.

- **Private repositories over ssh: a host's small elliptic-curve keys are asked for last**
  ([imported-tiles.md](imported-tiles.md), Private repositories, Host keys). A sign-in that uses an ssh key asks a host for
  the best key it knows of it: post-quantum, then RSA of 2048 bits or more, then the elliptic curves. ssh itself prefers
  Ed25519. It is an order and refuses nothing, and nobody has to do anything: a host known by its Ed25519 key alone goes on
  with that one, and so does one that has changed its RSA key since and kept the Ed25519 one. xbind's log then names the
  sign-in, and `bx import hostkey <id>` shows both sets to compare.

- **The app's notifications and its sign-in take post-quantum keys beside the old ones.** Nobody has to do
  anything: a phone does both by itself with the next version of the app, and one with today's app goes on as it is.
  A notification was sealed to an X25519 key of the phone alone; the push relay and Apple see the sealed envelopes and
  could keep them until such a key can be broken. Phone and workspace now make a secret with a hybrid exchange,
  ML-KEM-768 and X25519, and each envelope needs that secret, too. A notification may be as long as before, and the relay
  needs no update. An admin sees which phones have one in `GET /api/xbin/push/devices` (`secretId`), a person on the
  phone under Settings, the workspace's Notifications, Diagnostics: "Encryption". xbind's log has a line each time a
  phone's notifications are sealed with another secret, and a warning when they are sealed to the X25519 key alone again
  (the phone came back from an old backup, an older app was put back, or somebody else holds its session). For signing
  in the app keeps an ML-DSA-65 key beside its P-256 key, both in the Secure Enclave, and signs with both after one Face
  ID. The P-256 key signs for the second one, and xbind takes a second key on that word alone, so nobody between phone
  and workspace can name one. `GET /api/xbin/devices` says `mldsa65` for such a device and the audit line of a sign-in
  `keys=p256+mldsa65`. **The P-256 signature is still what lets a device in, alone**, so sign-in is no safer for the
  second key yet: it is there so that P-256 alone can be refused one day, and a phone that lost the second key signs in
  as ever ([auth.md](auth.md#device-login-the-native-app), [protocol/devices.md](protocol/devices.md),
  [compat.md](compat.md)).

- **The app tunnel's encryption is post-quantum** ([app-tunnel.md](app-tunnel.md) → What protects
  the traffic). The keys of a connection between the xbin app and xbind are made with X25519 and
  ML-KEM-768 together now (`X25519MLKEM768`, RFC 10024): somebody who records the traffic today,
  the relay's operator included, can't read it with a quantum computer one day. It needs both
  ends: this xbind and an app built after it (iroh 1.7.0 in `xbin-iroh`, IrohLib 2.0.0 in the
  app). Until a phone has that app it goes on as before, with X25519. **Nobody pairs again**, and
  no setting changes. `bx app tunnel` counts the open connections with it and without, `GET
  /app-tunnel` has `keyExchange` at each of its `conns`, and xbind's log names the endpoint of
  a device without it, once a day.
  **If you run a relay of your own**, update `iroh-relay` to 1.7.0 or later when it suits you: the
  same configuration file works, and an older one keeps working. The content is as safe with an
  old one; its access token and who talks to whom are what the new one protects better. Only
  behind a proxy that ends TLS and speaks TLS to the relay again may the new one need a line
  more, `relay_urls` ([app-tunnel.md](app-tunnel.md) → Running your own relay).

**Files and databases**

- **A power cut costs a SQLite database less** ([resources.md](/docs/resources.md) §Encryption at rest). A volume is
  encrypted in blocks of 4 KB, and one that was half written when the power went, or when the volume's gocryptfs was
  killed, can't be read at all. SQLite is made for garbled bytes there, not for an I/O error: of the states that a cut can
  leave of ordinary commits with SQLite's own settings more than half didn't open again. All of them do now: xbin's
  gocryptfs reads such a block as empty where SQLite then puts it right by itself. A page in which nothing was stored is no
  error any more either: the database was whole, and still a copy of the file, SQLite's backup and `VACUUM` failed ("database
  disk image is malformed"). Databases in people's encrypted homes have the same. Nothing to do.
- **New, and off unless you switch it on: an undo log for SQLite's files.** A write-ahead log (`journal_mode=WAL`), and a
  transaction larger than SQLite's cache, go on in the middle of such a block, and a cut in that moment still takes what
  was in it before: of the states that a cut can leave of a database with a write-ahead log, one in two doesn't open. With
  `XBIN_VOLUME_UNDO=on` ([config.md](/docs/config.md)) the volumes' gocryptfs keeps the old bytes of such a block until the
  new ones are safe, and the next mount puts them back. Then a database has what SQLite promises for any disk, with pages of
  4,096 bytes (SQLite's default) or more. With WAL and `synchronous=FULL` a commit takes about twice as long; with `NORMAL`,
  and with SQLite's own settings, next to nothing more. It is off in this release because it is new and stands in the way of
  every write to a database; try it on a server whose data you have elsewhere. Going back to an earlier release works: it
  passes over the undo log, a file `gocryptfs.xbin-undo` in the volume's ciphertext folder.
- **Fixed: a file that was emptied and written anew could be lost.** When a program opened a file of a tile's volume or of
  a person's home with `O_TRUNC`, or cut it by its name, while another program read it, now and then nobody could read the
  file any more, for good, in every version up to v0.3.111. `> file` in a shell and most languages' "write this file" go
  that way. It took no power cut: 64 of 122,560 files in a test that does nothing else, none of 162,901 now. The same
  happened every time to a file that a program was writing from front to back while it was cut by its name to some length,
  as Go's `os.Truncate` and Python's `os.truncate` do. A file that was hit before stays unreadable, and the alert below
  names it when somebody reads it.
- **A full disk no longer damages files in encrypted volumes.** On btrfs a write that ended for want of room could leave a
  block that nobody could read any more, in any file, and SQLite databases in use didn't open again when there was room.
  (On ext4 and XFS the room is asked for first.) Now what was there before stays, and everything goes on when there is
  room; xbind's log says when something waits for that. Make room before you stop xbind then.
- **Fixed: SQLite could read what had been there before a write**, where another program read the database's journal or log
  just as SQLite wrote it and a third one then set the file's mode or times (`chmod -R`, `touch`, a backup that puts them
  back). A rollback wrote it into the database, which was "malformed" then, with no power cut, in every version up to
  v0.3.111. It takes programs that are at a database's files all the time; `journal_mode=PERSIST` was hit the most.
- **A folder that was made just before a power cut is there with what was synced in it.** It was gone with everything in
  it, which for a new tile was all it had. A tile whose volume, or a folder whose key, was half made at that moment starts
  and works again; both stayed broken for good. Any gocryptfs still reads the volumes.
- **Admins hear of files that can't be read, and of volumes that can't be mounted.** A block that was half written when the
  power went, or that has changed on the disk since, or that the disk itself refuses to read, was an I/O error for the
  program that read it and a number in the system's log. Now xbind's log says which tile, resource, file and block it was,
  once for each file while xbind runs, and admins get one alert for each volume with such files: how many, and the first
  three by name. It stays until one of them dismisses it (`GET /alerts`, kind `unreadable-file`;
  `POST /unreadable-files/dismiss`). A volume that can't be mounted, because it has lost its `gocryptfs.conf` or the server
  refuses, is an alert too (kind `unmountable-volume`; one for each cause, with the volumes it concerns), until a mount of
  it works or its tile doesn't declare the resource any more. Of a person's partition both say whose it is and which resource, never a file. The first takes the gocryptfs
  that comes with this release: with another in `XBIN_GOCRYPTFS` nobody is told, as before.
- **An encrypted volume takes a fraction of the memory it took.** On four processors a volume's gocryptfs held 14 to 17 MB
  after a little work and 34 after a large file, on 192 it was 45 and 74, and most of it stayed. It is 4 to 6 MB now, and 7
  to 9 right after a large file, on any server. Files are read and written as fast as before, by one program or by many at
  once. People's encrypted homes have the same. Volumes of tiles with `cap:containers` are as they were: they move large
  files.
- **A volume no longer stands still for a minute.** Go 1.26 and 1.27 can stop a whole program for up to 60 s when it
  collects garbage just as a thread goes to wait for the kernel. A volume did that about once in ten thousand mounts, at the
  mount or later, and every program that touched it waited. A second is the most now.
- **Fixed: a folder that was moved onto an empty one with a very long name was in no list any more**, in a tile's volume or
  a home, with a name of more than 175 bytes. It was still there and opened by its name, but `ls` and backups didn't see it.
  Such a folder is in the list again once anything asks for it by its name.
- **A filesystem or database that a tile declares and never used takes no room any more**, and shows as 0 bytes. It was made
  at the next save (406 bytes).
- **After some time on an older release xbind's log no longer warns of every database** ("the database may refuse to
  open"), only of one whose log or journal really can't be read.

**Tiles**

- **A request to a tile in Node or Python is no longer lost now and then** with a 502 ("backend
  error: EOF"). xbind kept an idle connection to a backend for 90 seconds, while such servers close
  one after 2 to 5, and a POST sent at that moment can't be sent again. It keeps them for one
  second now, and published sites are served the same way. Nothing to change in a tile.

- **A Go tile that nothing changed for starts without a build**
  ([elements.md](elements.md) → Runtimes & backend lifecycle). Every start of a Go backend ran
  `go build`, only to learn that there was nothing to do. xbind now writes down what a build
  read (your files, what you embed, the modules you take from other tiles, the SDK, the
  `go.mod` and `go.sum` files, the host's Go, the binary) and looks at all of it again at the next
  start. A stopped backend gives its first answer after about 40 ms instead of 130. A change
  counts whenever it was made, while xbind was down too. A tile with links in its code is
  built at every start, as before. After this upgrade each Go tile is built once more, as after
  every upgrade. `XBIN_GO_BUILD=always` has every start build, and so does a setting of the
  operator's own for Go (`GOFLAGS`, `GOAMD64`, `GOARM64`, `GOEXPERIMENT`, a `GOTOOLCHAIN`). Under
  `--isolate`; without it nothing changed.
- **A new Go tile is built in less than a second, with SQLite too**
  ([isolation.md](isolation.md) → Confined tool runs, [resources.md](resources.md)). The first
  build of each tile compiled Go's own library, and SQLite's packages with it: 20 to 40 s of
  processor time and up to 440 MB on the drive for every tile. xbind has both compiled once
  for the whole server now, and builds read them without being able to write them. It compiles
  what programs use of Go's library in the background, soon after the first start of this version: some
  twenty seconds of processor time at the lowest priority, 115 MB under `.xbin/cache/go-shared/`, no
  network. SQLite follows once a tile uses it, in the version that is compiled for all:
  **`modernc.org/sqlite` v1.60.1**. The first tile that takes that version waits until that is done; every
  new one after it downloads and compiles nothing of it. That is 350 MB more, once for the server;
  the sources come from the host's Go module cache or your `GOPROXY`. Any other version works as
  before, for that tile alone. Tiles from before are built as they were, with the caches they
  have. In a new tile's stack traces a downloaded module is at `/run/gomod/…`. Operators:
  [maintenance.md](maintenance.md) → Go builds of tiles; `XBIN_GO_CACHE=own` switches it off.
- **A tile that a newer Go doesn't build goes on as it was** ([elements.md](elements.md) →
  Runtimes & backend lifecycle, Another Go). That happens to code nobody has touched: a module
  uses something that Go no longer has (Tailscale's `tsnet` from v1.88 to v1.98), or a
  `//go:debug` line asks for a setting that is gone (`tls10server`, `tlsrsakex`,
  `asynctimerchan` and four others). xbind runs the program of the last build then, and the
  tile's log says so and why. Once the tile's code changes the build has to succeed, and
  its error names the Go that made the last one. A server that is short of memory lets a tile
  whose modules would have to be compiled anew go on in the same way, until a start finds
  enough: SQLite takes 700 MB.
- **A tile whose files can't be mounted says so when it is used, and works once the cause is gone.** Until now it took a
  saved file or a restart of xbind, also after the disk, the AppArmor rule or the limit of mounts was mended. The backend
  isn't marked failed. An older version that serves goes on, the reason stands beside it (`bx status`), and xbind tries
  again by itself after 10 s, 1 min, 5 min and then every 5 minutes. Where none serves, each request tries, and so does a
  save, a grant or a deploy; a backend with `alwaysOn` is tried by xbind itself, and its status says why it doesn't run and
  when the next try is ([elements.md](/docs/elements.md)). Unsealing the vault and saving a file mount nothing any more.
- **A blob volume that can't be mounted no longer keeps its tile from running**, and neither does another scope's volume:
  only the calls for those blobs answer 503. And a blob volume whose folder can't be read is never answered as empty; that
  is a 503, too.
- **Granting or revoking `cap:containers`, or an org's policy that takes it away, loses nothing any more.** It stops every
  backend of the tile's scope that has a `filesystem` resource and starts it again with that mounted in the new way, a
  moment later, and stops the tile sandboxes that mount one (state kept). They went on before, and lost what they wrote: the
  tile itself for some seconds, another tile of the scope until its next start. Requests that come in that moment wait.
- **Two VMs never run on the same files.** A save that gave a tile in a VM one more file or database could start the new VM
  beside the old one, and so could switching `vm` on or off, a stop a moment before, or a person who came back while their
  instance was being stopped; each had its own idea of what is in the database.
- **A stop also ends the version that a save had replaced just before** (a disable, a reset, a restore, a deploy of other
  data, the vault's seal). That one went on for up to forty seconds, also after the seal, and wrote into data that was
  being replaced. It has the five seconds now that every version has which is stopped, where it had thirty: a program that
  takes longer than that to save when it is told to end loses the rest, as it always did when it was stopped. And it is told
  once: a disable during a save sent a second SIGTERM, which many programs take for "at once".
- **A backend whose files go from under it is replaced within a minute.** The process that decrypts them can be ended under
  a running backend, as the kernel does when memory is short; from then on every read and write failed, until somebody saved
  the tile or restarted it. A new version of the same code has them mounted anew and takes over as after a save.
- **A backend whose start was to be tried again isn't left down by a stop.** A start that was too slow is tried again
  after 10 seconds, a minute and five. If the tile was stopped in that time, for a seal, a backup's restore, or by an
  admin, nobody tried again, and every request got the old error until a save. The next request starts it now, and xbind
  does for a backend with `alwaysOn`, which stayed down after an unseal in more cases than this one.
- **A deploy that fails doesn't swallow a grant.** A grant, a revoke or a binding that changed at the moment a deploy
  began was taken for done with it. If the deploy failed the old version ran on with what had just been revoked.
- **An `xbin.json` that is saved while an earlier save is still being built counts.** The next version was built from the
  new code with the old manifest, so it had no new resource, entry or VM until something was saved again. Coding agents,
  which write the code and then the manifest, ran into it each time.
- **What went wrong once no longer keeps a tile down after a stop.** If the newest version hadn't started and an older one
  served, sealing the vault, a reset, a restore or a disable left that old error as the answer to every request until
  somebody saved; and so did a deploy or a restart that met a reset. The next request starts what the tile's record names.
  And a backend that is stopped while a save of its tile is being built stays down. A deployment that is held says why; it
  said "is not enabled".
- **A setup script (`setup` in `xbin.json`) has an end**: two hours. One that hung kept its tile building until xbind was
  started again.
- **A tile sandbox that mounts a resource of its tile starts whether or not the tile's backend runs.** It answered "isn't
  mounted yet" until it did. If the resource can't be mounted, the answer says why.
- Tiles without a `scope.json` of their own that use a file or database of the workspace: such a tile starts again when its
  primary is another deployment than `main`. The start was refused ("would bind main's data"), though the documentation says
  that the primary has it.
- Several tiles that change together: where memory is short they take over one after the other. If one of them was disabled
  or deleted just as its turn came, none of the others was started any more until somebody opened it. The turn goes on.

**Acts on a tile's data, and backups**

- **A reset, a restore, a seed, a partition switch and a tile's delete touch nothing while somebody has the data.** They took
  the files away by force from a download, a backup or a tile sandbox that was still at them after ten seconds, or stopped
  halfway with a path of the server in the error; with an upload whose client had stopped sending, or a backup whose
  archiver hung, they never ended, and a tile that was being backed up couldn't be deleted. Now who is at the data gets ten
  seconds and is cut off before anything goes: a download ends short, an upload is answered 503 ("cut off, and nothing was
  written …") and leaves the old file, a backup and an online seed fail and say why. A sandbox or a backend that doesn't end
  is named, 409: "db of apps/crm's deployment dev is in use by sandbox s1, so nothing was changed. Stop it, or try again
  when it is done". A reset, a restore and a seed of `main`'s data stop the tile sandboxes that have it mounted, state kept.
- **A seed no longer stops the primary's writes.** An online seed waited for every upload to the primary's data to end, and
  while it waited every other write was answered 503; with an upload that had stalled that lasted until xbind was started
  again. It holds up only the kv writes themselves now, for a moment.
- **A stopped seed is a copy of one moment.** Another tile of the scope that was asked meanwhile could start on the primary's
  files while they were copied, and lose them. It answers "a data operation … is under way" for that time.
- **A damaged block no longer costs a tile its backups.** One block that doesn't decrypt failed every backup of its tile. It
  is zeros in the archive now. A kv value that doesn't decrypt is left out (the archive used to end at it, without a word).
  The backup's answer says which file and block (`unreadable`), the lists of versions mark such a backup (`incomplete`), and
  so does the restore, before a person says yes to it and after, also of a single file (the header `X-XBin-Unreadable`); of a
  person's partition an admin hears the resource alone. While all the backups that a schedule keeps lack something, it also
  keeps the newest one that has everything.
- **A backup of data that was left partial no longer takes the place of the last whole one.** A restore, a reset or a seed
  that fails, or an xbind that is stopped in the middle of it, leaves a part of the data (state `partial`). The nightly backup
  archived that part as if it were everything, and after as many nights as the schedule keeps backups the last whole one was
  deleted, in every version so far. Such a backup is made still, says so (`unreadable`: "part of the data, which was left
  partial"; `incomplete` in the lists), and the last whole one stays.
- **A restore of a whole tile says so when it was cut off** ([protocol/backups.md](/docs/protocol/backups.md)). `POST
  /restore` merges an archive into the tile's data, file by file. An xbind that was stopped in the middle, or an archive
  that broke, left some of both, nobody was told, and the next backups counted as whole: some nights later retention
  deleted the one that was. The data is marked before the first byte is written now. If the restore doesn't come to its
  end, an alert says so (kind `partial-data`), backups of it are incomplete and push out no whole one, and restoring once
  more puts it right. While it runs it has the data to itself: the scope's other tiles and the sandboxes that have it
  stop, requests are told to come again, and a 409 names whoever doesn't let go within 20 seconds, with nothing written.
- **Offloading a tile loses no write.** A kv value or a blob that was written between the archive and the removal of the
  data was answered with ok and gone. Writes wait from before the archive is made (503, `Retry-After`), and once the tile
  is offloaded its own are 409 until it is enabled: what the archive has comes back over them.
- **All kv resources of an archive are of one moment.** Each was read by itself, so an archive made at the moment of a
  reset could have one from before and one from after.
- **A scheduled backup that fails is an alert to admins** until one works (`/alerts` kind `backup-failed`); it was a line in
  the log. So is one to an archiver that takes nothing any more: after an hour the backup is given up. A scheduled backup
  that comes during a reset, a restore or a seed of the data begins again when that is over, and is an alert, too, once such
  acts have kept it away for ten minutes. The console's alerts about backups lead to its Backup tab.
- **A deleted tile's recovery archive goes on past what can't be read**, and its last entry, `UNREADABLE.txt`, says what that
  is; one damaged block ended the download. A volume or a kv file that nothing opens any more is named there and in
  `README.txt`, and the rest is in the archive; where no volume can be mounted at that moment, the download says so before it
  starts. Two downloads of a deleted tile at once both get all of it. A restore of the tile ends a download of its archive
  that is under way, as a wipe does.
- **A backup of a tile with many people mounts one person's files at a time** and leaves none mounted. By its end everybody's
  were, with a process each, which could reach the server's limit of mounts.
- `bx backup`, `bx backups` and `bx restore` say what isn't in a backup or couldn't be brought back; `bx restore` said
  "restored" of a sealed backup whose data was erased or missing.

**The vault and the server**

- **A sealed vault is sealed.** A version of a tile that was just replaced, or a copy of a tile's data under way, kept its own
  access to the volume and wrote on decrypted for half a minute and more after the vault was said to be sealed. The view
  through which a deleted tile's volume is downloaded ends with the seal, too. Sealing is quicker as a rule, because the
  backends that have files stop all at once, and always comes to an end: a backend whose process is stuck, because the disk
  or the encrypted folder doesn't answer, kept it from being sealed for good. Where something doesn't let go the seal takes
  five seconds longer, and fifteen where a gocryptfs itself hangs. The same goes for disabling such a tile, and for xbind's
  own stop.
- **One slow thing no longer keeps everybody waiting**: a backend or a sandbox that doesn't end keeps nobody's files
  readable after a seal (20 seconds), a stuck start or a long copy of one tile sandbox holds up no act on the others, a
  look through everybody's data after a tile came or went holds up no saved file (it took half a minute with forty people
  on a slow drive), and it holds up the end of xbind for five seconds at most. Opening one person's kv file or volume no
  longer waits for the drive to answer for another's.
- **After a crash of xbind its next start ends the gocryptfs processes that were left of the tiles' volumes.** They went on
  running, with the volumes' keys in memory, also while the vault was sealed, until each volume was mounted again.
- **A volume whose gocryptfs has died is mounted again at its next use.** Everything of that tile answered "Transport endpoint
  is not connected" until xbind was restarted.
- **Files that a program wrote to a volume's folder while the volume wasn't mounted no longer keep the tile held.** They are
  moved to `.xbin/resenc-left/`, unencrypted as they are, and xbind's log names them. They go when the volume's data go:
  with a reset, a restore, or a wipe of the tile or of a person's data.
- **At the server's limit of FUSE mounts** (`mount_max`) xbind closes volumes that nobody has, the longest unused first, and
  mounts the one that is asked for. Volumes are mounted side by side: on two processors those of fifty tiles were there after
  2 to 3 s here, one after the other it was 9 to 15.
- When xbind has to end a gocryptfs while something uses its volume, it lets it finish the write it is at. Being killed in the
  middle of one could leave a block of a file that can never be read again. A mount that takes longer than a minute is ended
  and says so (three minutes for one that has something to put right after a power cut). On a machine without the `logger`
  program, mounts no longer hang.
- **A person's home ends cleanly.** When the last session on an encrypted home has ended, its gocryptfs is asked to finish
  what it is at and ends by itself, in milliseconds as a rule and two seconds at most. It was killed each time.
- **The volumes' gocryptfs no longer get xbind's settings.** Where the vault's passphrase is one of them
  (`XBIN_VAULT_PASSPHRASE`), it was in the environment of each volume's gocryptfs and of its logger too: two programs more for
  each tile and person that had it. It is still in xbind's own environment, where root and other programs of xbind's user on
  the host can read it as they always could; what runs in a sandbox can't.
- A request to a tile with files no longer reads the server's table of mounts: 0.9 to 1.4 ms here with 70 mounts on a busy
  server, and 44 ms with twenty thousand; 2 µs now.

**Speed and size**

- **A server gets through the first start after an update of Go.** Every tile compiled Go's
  library for itself at the same time: with 2 GB of memory none of 25 tiles came up, with
  4 GB half of them stayed down with `signal: killed`. The library is compiled for all
  first now and the builds wait for it, SQLite too where a tile uses the version that is
  compiled for all. As many builds run at once as the memory holds, which every upgrade that
  brings another SDK gains from. And a restart of xbind while tiles are being built takes a
  few seconds: the builds end with it, and begin again once it is back.
- **A small server gets through the upgrade's first minutes** ([maintenance.md](maintenance.md) → Go builds of
  tiles). Three things that came together there are apart now. Go's library, which xbind compiles once for all
  tiles, waits until no tile has been built for 20 seconds where less than 1.5 GB of memory are free, and stops when a
  tile's build begins. As many passwords are hashed at once as the processors have work for: six people who signed
  in at the same moment had xbind hold 500 MB for four minutes. And a workspace starts with a full drive: the files
  of the workspace agent (20 MB) take the place of the last release's, and where even that isn't enough only that one
  waits for room, not the whole workspace.
- calls: **a call from tile to tile, and every kv, blob and bus call, costs the same in a
  workspace of a thousand tiles as in one of three.** xbind went through all grants at each call
  between tiles and copied the list of all scopes several times at each resource call: with 1,000
  of each a call between tiles took xbind half a millisecond more and a kv read over a
  millisecond. Nothing else changes: who may call what is decided as before, and a revoked grant
  ends with the next call.
- calls: **an answer of a tile's backend that declares a `Content-Length` of at most 32 KiB goes
  out in one piece**, or with what came of it after 10 ms (`/api/<tile>/`, published sites, a
  sandbox's ports). Everything else is passed on piece by piece as it comes, as before: event
  streams, answers without a declared length, longer ones. A small request takes about a fifth less of
  xbind's processor time ([protocol/core.md](/docs/protocol/core.md) §Compression).
- partitions: **a saved file no longer makes xbind look through every person's partition.** With
  5,000 of them each save waited a quarter of a second for it. Now xbind does it when it starts, at
  once when a tile, a scope or a deployment came or went, and when it is time to delete what nobody
  claims any more. A removed tile's data is marked as before, is its tile's again when that comes
  back, and is deleted 30 to 31 days later (14 to 15 for a deployment's).
- limits: a saved file no longer reads the machine's memory and disk several times for every tile
  of the workspace to see which of them wait for a higher limit: only for those that ask for one.
- partitions: **`bx partition purge` leaves a tile that is there again alone**, also one that comes
  back while it is purged. It went by the mark that a tile's removal had left on its people's
  partitions, which is cleared a moment after the tile is back; a purge in that moment deleted
  their data.
- deployments: **the data of a tile whose deployment record can't be used is kept.** A record that
  was damaged, or written by a newer xbind before somebody went back to an older one, names no
  deployments; xbind took the data of all but `main` for nobody's and deleted it after 14 days, the data
  of the deployment people use among it. It waits for the record now.
- partitions: **what a deleted person had in people's partitions goes in every case.** Deleting a
  person marks their data to be deleted 30 days later. What it could not mark stayed for good: when
  xbind stopped in the middle of it, or while a tile was away that came back later. xbind knows a
  deleted account's data by the account's id and number now, and marks it when it next looks, at
  its first start with this version too.
- **A server has room for more than a thousand encrypted volumes** ([resources.md](resources.md) §Encryption
  at rest). Each volume of a tile is a FUSE mount, and a server allows a user that isn't root 1,000 of them
  unless `/etc/fuse.conf` says more: the next tile with files didn't start, and only xbind's log said why. The
  system installer adds `mount_max = 20000` at the end of the file now, at an upgrade too, unless a higher
  number or `-1` (no limit) is there. A user install can't write the file and prints the command for root. A
  tile that is held for this says "the server's limit of FUSE mounts is reached: mount_max in /etc/fuse.conf".
- **How near the server is to its ends** (`GET /api/xbin/capacity`, for administrators;
  [protocol/runtime.md](protocol/runtime.md) §The server's figures). People's instances and how often there was
  no room for one, encrypted volumes, FUSE mounts, requests in a minute and the memory the backends hold: each
  now, its highest of thirty days with the time, and the limit where there is one.
  People have one only where an admin set a number for the workspace: otherwise memory decides, and how often
  somebody was turned away says whether it was enough. The admin console shows people's instances, volumes, requests and memory as gauges on runtime → resources. `bx
  doctor` has a line for each figure that is at 80 % of its limit now, which counts as a problem, so it ends
  with 1 on such a server; a warning that doesn't count for one that was in the last thirty days; and one line
  for the others. The history begins with this version.
- **xbind holds no thread for each backend that runs.** It had one, and Go ends a program at
  10,000 of them. A request to a person's instance no longer looks through everybody's either.
- **`/ws/events`: nothing is lost at the moment the socket opens.** A client is subscribed before
  its handshake is answered. It was after, so what was published in between never reached it. Open
  the socket first, then read what you show ([protocol/events.md](protocol/events.md)).

**Installing and operating**

- **The installer ends once all that it wrote is on the drive**, after it has started xbind. A server whose power
  went in the half minute after an upgrade came back with programs of no bytes.
- **The base image is a gigabyte smaller on the drive.** What was downloaded and compiled for two Go tools in it (`gopls`,
  `dlv`) was left in root's home, where no terminal sees it. The tools are there as before.
- **The installer works on openSUSE.** It stopped where the system has no `/etc/modules-load.d`, and it wrote
  `user_allow_other` into `/etc/fuse.conf`, where openSUSE's `fusermount3` reads `/etc/fuse3.conf`: container
  tiles' stores could not be mounted. Run it again there.
- Operators: xbind's log says which Go builds tiles. A server with an older one of its own in
  `/usr/local/go` keeps it, and the installer and the log say so; tiles whose `go.mod` asks for
  a newer one are built with the base image's. A `GOTOOLCHAIN` in xbind's environment that names
  a release goes on deciding. A build from source replaces an older Go only once the new one is
  there whole.

## 2026-12-30

- **Security: a sandbox no longer holds the network devices of others**
  ([changes/2026-12-30-network-devices-of-others.md](changes/2026-12-30-network-devices-of-others.md)).
  A backend, terminal or agent session with a network of its own has a device that xbind
  relays for it. Every sandbox that was started later had an open handle on it, in every
  version up to v0.3.111: a program in one could read what another sent, the token with
  which a terminal or an agent session calls xbind among it, and send it packets. xbind
  keeps the handle to itself now, and a sandbox closes whatever it was started with that
  isn't its own. Nothing changes for tiles; install this version soon.

- **BREAKING: tiles have their limits again where the vault opens by itself**
  ([changes/2026-12-30-limits-with-an-open-vault.md](changes/2026-12-30-limits-with-an-open-vault.md)).
  On a workspace whose passphrase is in its settings, the servers of the encrypted volumes
  were started before xbind had made room for the tiles' limits, and the kernel then gives
  none: no tile there had a memory or a process limit after a restart, in any version so
  far, and nothing said so. xbind makes that room before it starts anything now. A tile that needs
  more than 2 GiB is stopped at its limit from this version on, and an alert offers to
  raise it. Where limits can't be had, the log and the admin console's Sandboxes tab say
  why (`health.isolation.cgroupNote`). A host that passes on memory and processes but not
  the CPU's shares has the first two; it had none.

## 2026-12-29 (evening)

- **The agent's Files show a file as what it is** (D442, [agent-chat.md](agent-chat.md)).
  A workbook opened from the list said its type and its size. It opens as a grid now:
  its sheets, what each cell shows in Excel, its formula, the rows of a large one as you
  scroll. So does a CSV; a PDF and a scan (TIFF, faxes too) open as their pages, a Word
  document and PowerPoint slides as they are drawn, and SVG, BMP, AVIF, sound, film and
  long logs as themselves. **Show large** gives a file the place of the messages, and a workbook the
  agent wrote opens there as the workbook, not as a picture of its first rows. The app
  shows the same files with its own viewer, as before.
- **What the agent says a sheet comes to is right, or isn't said.** `doc_read` and
  `sheet_write` calculated formulas with a library that was wrong for everyday ones
  (`ROUNDDOWN(10,2)` was 9.99, a `SUMPRODUCT` with a condition added up its first row alone),
  and took the 0 that some programs put beside every formula for a result. They calculate
  with the grid's own calculator now, which gives a result only where it is certainly
  Excel's; a formula without one is said to have none.
- **`sheet_write` leaves a workbook whole.** Renaming a sheet broke the formulas and charts
  that named it, making a row bold took its currency away, and a workbook in the Strict
  variant of the format was destroyed. A sheet's new name goes wherever the workbook has it,
  a style is laid over the look a cell has, and what can't be changed is refused. A protected
  sheet stays protected, a filter keeps its order, and a new sheet never takes another's place.
  A formula with a mistake is named to the agent, to be mended, instead of being written without
  a word.
- **`doc_read` sees all of a workbook.** A sheet's size is its true one, and its last rows can be
  read however many there are. An order number of 16 digits is said in full; a result that may be
  from before a change is marked, and so are values that Excel hides. What counts on today's
  date is today's, in Files too: a bill that is late by now was "open", as on the day the file
  was saved. A CSV of thousands of columns is read by its columns.
- **A workbook the agent wrote has its totals on a phone too.** Its formulas were in the file
  without what they come to, and a preview that calculates nothing (the app's, a mail
  program's) showed those cells empty. The results are stored with them.
- **Changes of one file in one step are made one after another.** An agent often writes the
  figures and the totals over them in two `sheet_write` calls at once, or edits a text in two
  places. These ran side by side: one of the two could be lost, or the totals were worked out
  before the figures were there. They run in the order the agent wrote them now, and what
  only looks at that file waits for them. A change of a workbook is refused, too, when somebody
  has put another file in its place meanwhile.
- **The agent can look at a scan.** `doc_view` shows it the pages of a TIFF as it does a PDF's.
- **The agent can see what is filled in on a form.** A page of a PDF it looked at (`doc_view`)
  was drawn without the contents of its form fields; and `doc_read` lists them now, with what somebody typed onto a page.
- **A document can no longer end the agent that reads it.** Formulas that wait for each
  other a hundred thousand deep overflowed the stack of the program that read them, and
  with it went the agent's backend, for everybody who used it: `doc_read` on such a
  workbook was enough. Office files and CSV are now read by a process of their own that
  can open no file, make no connection and start no program, for the agent's tools and for
  Files alike ("Files looked at" in the agent's own API-documents.md).
- **A text from an older program can be read.** One in Windows-1250, Windows-1252 or UTF-16
  had � for its letters in Files, and was a binary attachment to the agent. Both read it now,
  and a text from Windows keeps its line ends when it is edited.
- **A file keeps its name when it is brought into a conversation.** Every letter but a plain one
  became a dash: "październik.pdf" was `pa-dziernik.pdf`, and a workbook with a Cyrillic name
  was `xlsx`. Such letters are spelled in plain ones now (`pazdziernik.pdf`), and a name that
  can't be keeps its ending. Files that are there already keep the names they have.
- **A small server compiles the agent tile in less memory.** On a machine with less than 8 GB a
  tile's build holds itself to 1.1 GB, or to three eighths of what there is; the agent's needed
  1.3 before, and would need 1.6 with what is new in it.
- An agent tile you have already gets all of it with the template's update
  (`bx template updates` lists it).

## 2026-12-29

- **One session on several tiles** (D441, [several-tiles.md](several-tiles.md)). A
  terminal or a coding agent can have up to 50 tiles at once, for a change that has
  to fit in all of them: the source of each writable, its API with a token of its own,
  on every tile you may open a terminal on.
  - **Start one** with **Add tiles** on a tile's start screen, which has the ones it
    calls, the ones that call it and last time's set at hand, or in the head of a
    running session. Or ask your workspace agent: it starts one agent on all of them
    with one approval, which says for each tile why it is needed and who else can
    change it, and lets you leave one out. "Also invoices" gives the same agent one more
    ([workspace-agent.md](workspace-agent.md#several-tiles)). The same in the app; an
    older app can't allow such a start.
  - **It goes live together**, by itself, when the agent's turn ends. Every tile it
    changed is built, one that wasn't running too. Of those that run, none starts before
    all are compiled, and none takes over before all are up; where the memory for two
    versions of each isn't free, they follow one another. One that wasn't running goes
    live as soon as it is up, and the others don't wait for it. One that doesn't build or
    start keeps its version, the others go live, and the agent is told and goes on.
  - **It is yours alone.** It stands in the first tile's window; the others show that an
    agent works on them, and lead to it. Admins see these sessions as a group of their
    own, *Multi-tile*, in Sandboxes and Resources.
  - For agents: the tile tools take a `tile`, and `tile_build` without one builds all
    that changed. `bx` acts as the tile a command names, else the one whose directory
    you are in, else the first; new `bx -t <tile>` and `bx token [<tile>]`, and `bx
    agent run --tile a --tile b` opens one session on both, where the last one won
    without a word before.
  - On the wire: `tiles` beside `cwd`, only with several. Nothing changes for a session
    on one tile, and nothing to do. Worth knowing: whoever can edit one of the tiles
    can reach the others through such a session
    ([what follows from it](several-tiles.md#what-follows-from-it)).
- **Another sign-in, or more tiles, for an agent that is at work** waits for the end of
  its turn at xbind: close the window or load the page again, and it still happens. (A
  sign-in waited in the page.) Every browser and the app show what waits and can take it
  back. What you write meanwhile goes into the session once it was opened again; it used
  to be cut off. A session that is opened again keeps its tab, its place and the words in
  its message line, in every browser that shows it and in the app. Where that moves it to
  a fresh home, its agent is told what was said so far; a line opens the earlier
  conversation, and **Open that session** there leads back
  ([protocol/agents.md](protocol/agents.md#a-session-opened-again)).
- **Saving a tile while people use it no longer cuts off their requests.** A backend
  that was replaced takes connections for 250 ms more, and is told to stop once it has
  answered what can't be sent again, after ten seconds at most. That holds for every
  save, restart, deploy and grant, except on a tile in a VM with `sqlite` or `filesystem`
  resources, whose old version stops before the new one starts
  ([isolation.md](isolation.md)). An answer that takes longer needs a backend that
  finishes it when it is told to stop: `xbin.Serve` in Go does, and so does what `bx new
  --runtime python` writes now. Nothing to do; in an older Python tile you may do the
  same ([sdk.md](sdk.md)).
- **Two who save one file no longer lose one of the saves.** The tile window's editor, the
  updates of builtin tiles, `bx fix assets --write`, agents in a coding sandbox and xbin
  Agent compared a file with what they had read and then replaced it; what was saved in
  between was gone without a word. It stays now, and the other save is made again from it
  or refused. xbin Agent's `write` is refused over a file that somebody changed since it
  read it. A grant or a binding no longer undoes an edit of the workspace's `xbin.json`
  you saved a moment before, and is refused while that file doesn't parse, where it used
  to write over your text. On a file system that can't exchange two files (NFS, CephFS)
  the moment is much shorter, but still there. For your own Go tiles: `sdk/savefile`
  ([sdk.md](sdk.md)).
- **A page that was away reloads the tiles that changed meanwhile**, and no others: a
  laptop that slept, an app in the background. What changed before xbind itself was
  restarted it isn't told. A client of its own asks with `/ws/events?reloads=<mark>`
  ([protocol/events.md](protocol/events.md)).
- **An approval says which network the session gets.** It said "No internet" of a start
  whose tile has the internet by default, on the web, in the app and in a plan. `net` in
  the preview is what the session really gets, with `netLabel` beside it
  ([protocol/delegation.md](protocol/delegation.md)).
- **A build that fails is shown as failed**, also after *Reload now*, `bx build` and
  `tile_build` of one tile: a `reload` came after the `build-error` and wiped it. The
  reload comes first now. `GET /tile-build` has `failed`, the reason in one line, for who
  looks later ([protocol/runtime.md](protocol/runtime.md)).
- **When somebody else ends your session, it says who**, and you get a notification if
  you weren't looking at it. One that you or your workspace agent ended no longer says
  in red that the agent's process ended, as after a crash. **Stop** stands on every
  session's row in the admin console's Sandboxes; the console could not end one before.
- **A machine that runs out of memory loses a tile's backend, a terminal or a build
  first**, where the kernel used to end xbind and with it the whole workspace. An alert
  says which tile it was ([isolation.md](isolation.md)).
- **A tile that is stopped or disabled while it compiles stays down.** Its new version
  started all the same a moment later, and a disabled tile ran until it was idle. Now
  what is on its way ends with the stop, and requests that waited for it are told why.
  After a stop the next request starts the tile, as before.
- **`bx preview` opens a link**, `bx preview 'apps/orders?order=17#top'`, and leaves no
  picture in the tile: from inside the workspace it goes to the temporary directory, and
  the line it prints has the whole path. It no longer names a page error about
  `serviceWorker` that the page didn't make. `bx logs` without a name reads the
  terminal's own tile, and takes `-t <tile>`. Sessions on one tile have this with the
  next base image ([bx.md](bx.md)).
- **Security. BREAKING for a member who works on a tile set apart inside another tile's
  directory through that other one** ([who, and what to
  do](changes/2026-12-29-nested-tiles.md)). Their terminal or agent session no longer
  shows a tile that they may not read, that lies in its tile's directory and that was set
  apart from it, with an owner of its own or with `none` for that member: its directory is
  empty and read-only there, and the code view and its API don't read it through the outer
  tile either. What the outer tile's git history holds of it is still there. A tile's own
  pages and builds, which are tiles too when they hold an `index.html`, stay as they were.
- **Security.** An admin who views the workspace as a person no longer sees the names,
  command lines and live events of sessions that viewing as someone doesn't open.
- **A tile you write into the workspace by hand** while xbind runs is a git repository
  from the first session on it, no longer only from xbind's next start, so an agent's
  changes there show at once.
- Smaller things: in a small window the Agent tab's message line and Send cover nothing
  and stay in reach. A coding agent you start has the keyboard on its message line. A
  tile without a window no longer keeps the mark that its backend is starting. A link to
  a session that had only just started opens it. A notification's link with a `?query`
  opens the tile's page at it, as the documents said; the workspace agent's preview and
  `PreviewPlace` in the Go SDK take one too. A memory limit raised right when a new
  version was refused for its size starts that version. A tile's reported problem is
  cleared at its restart again after many tiles restarted at once. What an agent was
  running when its session ended says *cancelled*, no longer *running*. An agent that
  couldn't be started says why every time; now and then its session said only that the
  agent's process had ended. Messages to an agent go in in the order they were written,
  also one that is sent just as a turn ends and earlier ones go in.
- **In a workspace of yours** some of this comes with its own copies: `bx builtin update
  scaffold:tiles/admin --safe` for the group *Multi-tile* and **Stop** in the admin
  console, `bx builtin update scaffold:shell --safe` for a notification's link with a
  `?query` and for the mark of a tile without a window. `--safe` keeps changes of your
  own.

## 2026-12-28 (evening)

- **The tile window's start screen** (D439), what an empty pane shows: Bash and
  the coding agents are one grid of equal cells that follows the width of its
  pane, so nothing is cut off any more, in the smallest window and a split one
  either. Each cell has one line of its own ("your sign-in", "needs a sign-in",
  "workspace connector"), "last" marks the one started last, and what isn't
  offered on the tile is a cell too, with why. Recent sessions are a list with
  columns, beside the grid where the pane is wide enough. When you open the
  window the keyboard is on the agent started last: Enter starts it again. A
  second click while a session starts, or while xbind asks about its home, no
  longer starts another one. A list of coding agents that couldn't be read says so, with **Try again**,
  and a sign-in shows without a reload. When your workspace agent hands words to
  a tile's agent, the line that says they are not yours is always in sight, and
  nothing under it can be reached with the keyboard
  ([elements.md](elements.md#bx-frame)).
- **Every coding agent knows the rules of the tile it works on.** In an agent
  session Claude Code now reads a tile's own `AGENTS.md`: it left it out
  wherever a `CLAUDE.md` lies above, and every workspace root has one. Codex,
  OpenCode and Gemini CLI, which never see the workspace's `AGENTS.md` from a
  tile that is a git repository of its own, are told where it is and to read it
  first; so are Gemini CLI, which reads no `AGENTS.md`, and every agent on a
  partitioned tile, where a session starts in your `$HOME`, about the tile's.
  Nothing to do. If your own `~/.claude/settings.json` sets `instructionFiles`,
  the session's setting now stands above it, and there is a way to switch it
  off; Claude Code on an older base image keeps what it did. The agent
  template's Claude Code reads both files of a repository too
  ([agent-tools.md](agent-tools.md#how-an-agent-sees-it)).
- **A Go tile finishes what it is answering.** `xbin.Serve` returned the moment
  its backend was told to stop, so the process ended with the requests it held:
  every save of the tile answered the POSTs on their way with `502` (and ran the
  GETs twice). It now returns once they are over, at most 25 s later, as the
  documents said all along. A page's event stream (a GET that asks for
  `text/event-stream`) still ends at once, so that it reconnects to the new
  generation, and any other GET is told to end after 5 s, by its request's
  context. Nothing to do: a tile gets it with its next build
  ([sdk.md](sdk.md)).
- **Deleting a person no longer breaks notifications.** When an account was
  deleted while a notification of theirs waited, three things could go wrong:
  the deletion stopped half way and answered nothing (a request of their
  workspace agent was pending), a tile whose list of what waits had named them
  (`xbin.Waits`, `POST /notify/waiting`) got no answer from then on, and xbind
  itself crashed when a notification for them was written in the seconds after.
  Nothing to do: a list that fails today answers again
  ([protocol/notifications.md](protocol/notifications.md)).
- **A pinned tile can gain a resource.** With live reload paused, or a version
  promoted, a new version that declares one more database (or `filesystem`,
  `blob`, `kv`, `cron`, `bus` resource) and uses it as it starts failed each
  time with `KeyError: XBIN_RES_…`, until live reload was resumed: xbind read
  what the tile declares from the version that was running. The new version now
  gets what its own `scope.json` declares, made before it starts: with Reload
  now, `bx deploy`, a promote, a roll back and an imported tile's update, on
  `main` and on any other deployment. If it fails to start, the running version
  goes on untouched, and what the new one registered on its new cron and bus
  resources is forgotten. If a resource can't be made, because the vault is
  sealed for example, the deploy fails with that reason. It also fails when a
  resource changes its type in a way that would take the data from the running
  version, such as a `blob` that becomes a `filesystem`: give it a new name
  ([resources.md](resources.md#changing-a-resources-type)). Mended with it: a
  save that dropped a resource from `uses` took it from the paused version at
  its next restart, let its backend run on with the vault sealed, and left it
  down after the unseal; rolling back to a version with a resource that was
  removed since failed; and a cron or bus resource that only `dev` declares
  could not be registered on. One thing is as before: deleting `scope.json`
  itself takes the resources from the paused version, until the file is back.
  Nothing to do
  ([tile-deployments.md](tile-deployments.md#what-a-pinned-deployment-runs)).
- **A save no longer kills a tile that uses much of its memory limit.** While a
  new version starts beside the old one, both shared the tile's one limit. A
  tile that used more than half of it was over it for that moment: it crawled
  where the machine has swap, and elsewhere the kernel ended one of the two,
  often the one that served. Now each version has the limit for itself while
  more than one runs, and the tile's own limit holds again once the old one is
  gone. The number you see and set is the same as before. A new version that
  needs more than the limit before it answers is stopped, and the old one goes
  on: the approvers get the alert with its raise button, and the raise starts
  it. Nothing to do
  ([isolation.md](isolation.md#resource-limits-blast-radius-containment)).
- **A partition you stop and open again answers.** On a partitioned tile the
  new instance had the old one's socket name. If it came up while the old one
  still ended, that end took the name away, and calls got `502` until the
  instance was started anew. It now has a name of its own. Nothing to do.
- **A page left open stops when its person loses the tile.** A tile's page
  renewed its own token as long as the sign-in lived, also after every right on
  the tile was taken away. Each renewal now asks the person's level at that
  moment and is refused with `403` without one, so its token ends within 15
  minutes. A renewal that failed is tried again each minute while the token
  lives ([auth.md](auth.md)).
- **An open connection ends with the access it was opened with.** A WebSocket
  was checked once, when it was opened: a terminal, a tile's live connection or
  the event socket went on after its person signed out everywhere, was disabled
  or lost the tile. xbind now asks again every minute and closes it. A shell or
  agent session runs on, as before; only its window closes
  ([auth.md](auth.md), [terminals.md](protocol/terminals.md)).
- **What a session's token makes ends with the session.** A page token, asset
  token or path ticket a terminal's or an agent's `$XBIN_TOKEN` made for its own
  tile could go on being renewed after the session was over.
- **One tile's credential no longer ends sessions on another.** `DELETE
  /ws/term?session=` took any credential of the same person; now a session's
  token ends sessions of its own tile only, and a tile's page none. In their own
  login a person ends any session of theirs, also on a tile they have lost
  ([terminals.md](protocol/terminals.md)).
- **A tile whose `"agent"` is `off` takes no start from a person's workspace
  agent either.** A plan's line on such a tile was refused, as documented; a
  single request to start its coding agent was not, and reached the person's
  approval; nor was a message to one already at work there. The consoles (`tiles/admin`, `tiles/organisations`,
  `tiles/manager`) are such tiles
  ([delegation.md](protocol/delegation.md#a-tiles-agent-level)).

## 2026-12-28

- **Notifications on the phone** (D438, the app's part). An alert is put away on
  the phone by swiping it away, a stack at once too, or by Dismiss in the app's
  list: from the person's phones alone, the web's pop-up stays, and a phone
  without a connection says so later. Nothing else but its end takes one that
  isn't quiet: a tap opens its place and leaves it in the list and on the badge,
  which is the phones' own count now. Quiet ones (what finished) come without a
  sound or a banner and wait in Notification Center; Settings › Notifications ›
  Sources turns them off for the phones. A notification shows its tile's icon, or
  the `picture` its tile sends; with a `person` iOS draws it as a message of
  theirs: the picture is the avatar, their name stands where the title was and the
  rest of the title under it. The list says what waits, what to know and
  what finished, History how each ended, Diagnostics what was put away here and
  why a picture isn't there. Needs the app from this release on and an xbind that
  lists `inbox/2`; an older app keeps what it did
  ([notifications.md](protocol/notifications.md#a-row)).
- **Tab groups** (D434). In the workspace's tabs, drag a tab onto another to group
  them under a name; between two, the tabs move apart to show the order before you
  let go. A group is one tab with its own glyph that unfolds to its tabs, holds
  web, mobile and organisations' screens, and can be dragged into the sidebar,
  into a folder too, where it opens again as a whole. **Icon…** in the menu of a
  tab, a group or a folder picks an emoji for it (below). In a workspace of yours: `bx builtin update
  scaffold:shell`. The layout pref gains `side.tabGroups`; an older shell keeps it
  and shows the tabs one by one ([elements.md](elements.md#tab-groups-shell-chrome-d434),
  [workspace.md](protocol/workspace.md)). A new icon, `tabs`.
- **The top bar has more room** (D436). **Pin** in a tab's or a group's menu: its icon
  alone, first in the bar. Settings, Docs and Sign out are one menu, the bar's last
  button. The workspace agent's button is called **Workspace** and has the pointer of
  the agent tile's icon, which every agent has in the workspace now (`bx-icon`
  `agent`). The word "workspace" after xbin's mark is gone; a name a root page gives
  its shell (`<bx-shell name="…">`) or a title set in the admin console stays.
- **Tiles pinned in the top bar** (D437). Drag a tile onto the workspace's top bar,
  from the sidebar or by its window's title bar, or pick **Pin to the top bar** in
  its menu: its icon stands there, and a click opens the tile in a window over
  whatever tab is shown. Another click hides it with its page kept; it is on no
  screen, stays while the tabs change, and opens where it was last put. In a
  workspace of yours: `bx builtin update scaffold:shell`. The layout pref gains
  `side.pins`, which an older shell keeps and doesn't show; `<bx-frame>` gains
  `popZ` ([elements.md](elements.md#tiles-pinned-in-the-top-bar-shell-chrome-d437),
  [workspace.md](protocol/workspace.md)).
- **A window put aside isn't looked at.** A minimized window, or a pinned tile's that
  is hidden, is moved out of view, so its page can tell with an
  `IntersectionObserver`; `document.visibilityState` stays `visible` there. The
  agent template does: what comes to a conversation left open in one stays unread,
  its notification too, until the window is back. An instance gets it with the
  template's update.
- **BREAKING for tiles that notify: a notification stands until it is done** (D438,
  [what to change](changes/2026-12-28-notifications-stand.md)). One that isn't quiet no
  longer goes because it was opened, was on screen or was read elsewhere: it
  stays, on the web and on the phone, until the tile says it is done, its time
  passes, or its person puts it away, on the web and on their phones each for
  itself. What finished is quiet: on the phone too now, without a sound, and
  gone once opened. xbind's own follow: an approval or an agent's question goes
  when it is answered anywhere, a failed job when a run goes through, a deleted
  tile's when it is restored. **If your tile notifies**: what waits for people is
  `xbin.Waits` (below), what finished `xbin.NotifyFinished`, what they must know
  `xbin.NotifyKnow`. What you go on sending with `NotifyUser` stands until you say
  `xbin.NotifyDone(ctx, collapseID)` or its person clears it by hand.
  `ResolveNotification(…,
  NotificationRead)` ends only a quiet one now
  ([sdk.md](sdk.md#notifying-a-person--their-inbox-and-their-phone)).
- **On the web a notification stays in front until it is dealt with** (D438). Each
  that isn't quiet has a pop-up under the bell, in every tab and over reloads,
  until it is done or its × is pressed, which puts it away in all browsers and
  leaves the phone's. It comes whole and becomes one line; three at most, then
  "N more"; held back while the very thing it leads to is on screen, and there
  again if that is left undone. The stack can be dragged along its edge. The list
  has three parts, **Needs you**, **Take note** and **Quiet**; History says how each
  ended; the bell counts what stands. **If your tile links a place** (`link:
  "#lead/42"`), its page at that fragment is that place, so set it as people move.
  Settings › Notifications: quiet ones reach your phone without a sound, or not at
  all. In a workspace of yours: `bx builtin update scaffold:shell`
  ([elements.md](elements.md#the-notification-inbox-shell-chrome-d347)).
- **What the agent template tells you stays until it is done** (D438). An approval
  goes when it is given, a question with its answer, a failed schedule with a run
  that goes through or once you start it again, a stuck CI when its checks pass:
  in the chat, from the notification, or by someone else. Opening the conversation
  ends none of them. An automation says itself when what it told you is settled: its
  `notify_user` takes `done` with the key, and a later run reads what still
  stands, and what was told quietly, so that it isn't told twice. A check that finds
  nothing tells nothing. A coding agent's `notify_user` says so too, and where `done`
  comes with a title it answers that the title wasn't sent. You can too: **Mark as done** under the call in the chat, or in words.
  What finished is quiet: a chat's turn you weren't looking at tells you now,
  without a sound. A schedule that keeps failing is one notification, a task that
  waits for a sign-in at its repository's host is told, and what waits for you is
  never dropped by the agent's own limits. An instance gets it with the template's
  update; its API-notifications.md has each kind and its end. **scm-github** ends what it told
  by what GitHub says (checks pass, changes approved, you wrote back), also after
  its restart, and names who wrote a comment; **egress-approver** v11 ends a
  destination's for everyone it asked. What is over before it was told is not
  told, or is taken back at once.
- **`xbin.Waits`: say once what waits for people** (D438). For approvals, decisions,
  questions: one function of yours returns everything that waits right now, and
  `xbin.Waits("approvals", a.waiting)` before `xbin.Serve` is all there is to
  call. Serve asks it after every request that isn't a GET and every minute; xbind
  tells what is new, once, changes a title, body or link in place, and ends what
  isn't on the list any more, for everyone. You keep no account of who was told, and
  there is no end to forget. `xbin.NotifyWaiting` says a list at once, for a
  change that comes from no request; `NotifyNeeds` and `NotifyDone` are for a
  single thing that ends in one place. `POST /notify/waiting` for other runtimes
  ([sdk.md](sdk.md#notifying-a-person--their-inbox-and-their-phone),
  [notifications.md](protocol/notifications.md#what-waits-a-tiles-list)).
  `NotifyDone` goes on when the page whose handler called it is closed.
- **A scheduled job's run knows what earlier runs told you** (D438): its prompt
  names what none of them has said is done, with its key, and what they told you
  quietly in the last week, so that it ends the one and doesn't repeat the other
  ([agent-jobs.md](agent-jobs.md)).
- **Notifications show whose they are** (D438). A phone gets the tile's icon with
  each. A tile may send a picture of its own, a sender's face or a camera's
  frame, and say whom it shows: `Picture` or `PicturePath`, and `Person`
  ([notifications.md](protocol/notifications.md#pictures)). A page can notify the
  person using it: `xbin.notifyFinished`, `notifyNeeds`, `notifyKnow`,
  `notifyDone` ([elements.md](elements.md)). `POST /notify` answers a `hint` when
  a notification could be better, and `bx status` and an agent's `tile_status`
  say the last one. An agent's `notify_user` takes `done` with its key
  ([agent-tools.md](agent-tools.md#notify_user)). Feature word `inbox/2`; what
  older clients see: [compat.md](compat.md).
- **An emoji picker.** The mobile screen editor's emoji is a button that opens
  one: search by name or keyword, the recent ones first, the arrow keys and
  Enter, **Remove emoji**; on a phone a sheet. It was a text field for the
  system's own picker. A person's emoji in the workspace's own chrome (tabs, tab
  groups, folders, screens) are OpenMoji's line drawings now, in the text's colour;
  flags stay the system's, and a tile's own page is as it was. For the shell and
  xbind's pages: `pickEmoji()` and the `.emo` class of `/vendor/bx-emoji.js`, the
  tokens `--bx-emoji-font` and `--bx-emoji-filter`
  ([frontend-kit.md](frontend-kit.md#the-emoji-picker-vendorbx-emojijs)).
- **Highlighted words in the app** (D433). `text`, `markdown` and `message` take
  `highlights`: words, or in plain text a stretch, marked as with a highlighter,
  yellow or in a tone. Words are found as they are read, across bold, links and
  paragraphs. With an `id` a tap on them reports `highlight`. For a search's
  hits and noted passages, instead of a canvas. Soft: an older app draws the
  words without marks
  ([native-patterns.md](native-patterns.md#words-marked-as-with-a-highlighter)).
- **A git import no longer trips over a crash of git's own.** Where a version was
  looked for in a branch's history after the whole repository had been fetched (a
  tile that is a repository's root; a host that hands out no commit by its id),
  git aborted: the history came again with every file in it, and on a machine
  whose core dump handler was busy the check waited for that, up to "didn't
  answer in time". The commits come alone now, at once. And a tool xbind runs in
  its throwaway sandbox dumps no core: a crash ends there
  ([isolation.md](isolation.md)).

## 2026-12-27

- **The workspace agent sees the pull requests open to your tiles** (D431). Its
  map says how many a tile has, and where a tile stands names them. Its research
  sub-agents read one: what it says, its commits and files, the diff whole or a
  file at a time, the review thread. Ask it "what is proposed to Invoices, and is
  it sound?". It only reads: to have one applied or turned down it briefs a tile
  agent in that tile. For builders: a delegate may `GET /code/prs?target=`,
  `/code/pr` and `/code/pr/series`; `/code/prs` takes `brief=1`;
  `/delegate/map` and `/delegate/tile` carry `prs`
  ([code.md](protocol/code.md), [delegation.md](protocol/delegation.md)).
- **A compaction says what it did, and can be undone** (D432). The line where
  earlier turns were summarised has the context before and after, "41.2k tokens →
  14.1k tokens", as the provider counts it, and **Undo** on the newest one: the
  agent works from the whole conversation again, and what was said since stays.
  While a turn runs it waits for the end. Where the whole conversation is larger
  than its budget it is disabled, with the figures. It stays undone until the
  conversation has gone on and rested again. In the workspace agent and the agent
  template, on the web and in the app. For builders: the agent's `POST
  /runs/{id}/compact {"undo": <step>}`, `undo` in its view and as an event; a
  native `stack` may stand in a `transcript` and in `steps`; the icon `undo`.

## 2026-12-26

- **The agent template in the app is an app of its own** (D424 to D428). An
  instance gets it with the template's update; an older app keeps the screens it
  had; the web page looks and works as before.
  - *Four places*: Chats, Projects, Automations, Agents, tabs on a phone and
    chips on a wide screen. A link, a restart and Back come to where one was.
  - *Chats*: a row says when, who said the last thing and how it starts, and what
    it is at while it works. What waits for you is first and is approved, denied
    or told to go on from its row. Filters with counts, swipes with Undo, several
    at once, a search by person, files or kind that opens at the message found.
  - *A conversation* is what you asked, one line for the work behind it, the
    answer. The line is live while it goes on and opens to its steps. What waits,
    a subagent's too, stands over the message box with all of what would run. The
    box holds everything, a mic included. The title opens the rest: name, model,
    context, tokens, files, memory, sharing. The workspace agent's conversation
    folds the same way.
  - *Automations* are one list by what runs next, with the schedule in words;
    made with presets, days and a time, a cron line under Custom.
  - *Projects* is an inbox: tasks by what to do next, checks as they run, a change
    a file a page, the feed, the wiki. Workflows and runs read as a line of time.
  - *Files* as a tree with small pictures, read first and written in place; a
    delete can be undone for fifteen minutes; versions can be compared and put
    back. Sandboxes show memory and disk. A tool's call in full reads on a phone.
  - *Notifications are answered in place*: Approve and Deny where the notification
    says all of what would run (so it now carries a short command itself), a
    choice or a reply to a question, Go on for a turn that stopped early. Each
    asks for the phone to be unlocked. Sign-ins and grants only open. An approval
    reads the same there, in the list, on its card and in the conversation: what
    it is about, then exactly what would run.
  - API (the tile's API.md): `last` and `now` on conversation summaries, `filter`,
    `counts`, `from`, `has`, `kind` on `GET /conversations`, `GET /asks/recent`,
    `POST /runs/{id}/unfinished/continue`, a file's versions and restore, a task's
    change, the order of waiting tasks.
- **The other templates and the examples in the app.**
  - *scm-github*: your GitHub as an inbox: what waits for you, checks, reviews,
    files; comment, review, merge or run again **as yourself**, with your own
    sign-in and nothing the App may not do already. Notifications with buttons,
    off until you switch them on.
  - *coding-sandbox*: one list by what needs a look; start, stop, a terminal by a
    swipe. *agent-messaging-bridge*: its conversations, what was not sent and why,
    with Try again; channel messages are written down only with `PUT /config
    {"keep": true}`, a direct message's words never.
  - *examples/email* is a small whole inbox to copy from, *examples/calendar* has
    a month, a week and a day, *examples/counter-go* is the new quick start, and
    the starter has the start of a native view in `native.example.js`.
  - The admin console has a view in the app: what waits, what is down, people,
    updates. An existing workspace gets it with `bx builtin update`.
- **Native views: what an agent's conversation needs** (D425, D426;
  [native-patterns.md](/docs/native-patterns.md)). `steps` (the work behind an
  answer, one line) and `dock` (what waits, over the composer) need a branch; the
  rest is soft: `composer` `style="box"` and `dictate` (the app's own mic: speech
  becomes text on the device, and your tile gets the words once the person
  accepts them), `toolcard` `style="line"`, `message` `meta`, `actions`
  `menu="foot"`, `transcript` `latest`, `row` `live`, `approval` `icon` and
  `code`, `diff` `style` and `wrap`, a small picture in a row, marks under a
  calendar's days, a field for code. A `terminal` alone in a scroll screen takes
  the whole of it and is typed into there; an `empty` alone in one stands in its
  middle. On an iPad a month is as wide as a month, and what a swipe or a menu
  asks first (`confirm`) is an alert.
- A template your view hands over again unchanged costs nothing: a list of 400
  kept rows is drawn again in about 1 ms, from 9. Keep a row's `html` result
  while the row stays the same.
- Notifications: `Unlock` on a button (`xbin.NotificationAction`) asks for the
  phone to be unlocked first; a press on something already decided says so.
  `GET /cron/jobs` returns the clock's `zone`, and `next` for every job.
- **The builtin tiles in the app, rebuilt.** Each has a view made for a phone,
  an iPad's two columns and a card; the web pages are as they were. An older
  app shows what it showed.
  - *webhooks*: deliveries as an inbox, a test delivery, the triggers an
    endpoint runs. What senders send is **kept only where someone with write
    access to the tile switches it on** (*Keep what comes in*, `PUT /config
    {keep}`): then a delivery opens with its headers and body and has **Send
    again**, for the last 50, for 7 days, without credentials. Off, as it is
    after an upgrade, nothing of a body or a header is written down but the
    `User-Agent`; switching it off erases the rest at once (its API.md, What
    is kept of a delivery).
  - *egress-approver*: what asks is answered where it stands, for good or for an
    hour, with Undo; the name a tile looked up; who decided; notifications with
    the answer on them, for each person who turns them on. Allowing from one
    asks for the phone to be unlocked. **BREAKING: only people with write
    access to the tile answer**; anyone who could open it could say yes, for
    every tile bound to it. Others see the lists, marked *View only*
    ([what to do](changes/2026-12-26-egress-approver-write-access.md)).
  - *llm-gw* and *traefik* have a view for the first time: today's cost, days,
    failed calls, models; sites with their certificates and what went wrong.
  - *s3-archiver* shows what is backed up, how often, what is late and what
    failed; *prometheus-viewer* keeps the graphs you choose; *sandbox-terminal*
    opens terminals in the app; *chat* keeps your chats on the phone.
- **Typed text is never taken back by a render from a moment before** in the
  app. A tile that renders while somebody types (Save turns on with the first
  letter, a list beside the field is read again) sent the text of that moment
  back a frame later: the caret jumped to the end, and the last letters could
  stay gone. Nothing to do in your tile; every version of the app gets it with
  the workspace's update.
- **A change is drawn when it comes** in native views. As the first keyboard of
  a session came up, what your tile changed in that moment could stay unseen
  until its next change. An app from this release on has it.
- A tile's sandbox reads a path through a `../` link on a busy host too: it could
  fail with "resource temporarily unavailable".
- **A short conversation begins at the top** of a `transcript` in the app, under
  the bar, instead of standing at the message box. A longer one opens at its end
  and follows it, as before. Nothing to do in your tile.
- **A chart says its value under a finger** in native views: held, a rule stands
  at the nearest moment with each series' value. Nothing to do in your tile.
- **A sheet leaves the view under it as it is** in the app: what is typed, the
  place in a list and what is open stay when it opens and closes, and the
  keyboard goes. A `screen` under a sheet doesn't report `appear` again as the
  sheet closes, as the web preview never did. A `confirm` opens at its button.
  A plain list has no gap over its sections, so more of it is on the screen.
  `section` takes `reorder=${false}` in a list that may be reordered: its rows
  stay where they are.

## 2026-12-25

- **Native views have what an inbox needs, and what a phone app has besides**
  (D419). How it goes together, with examples:
  [native-patterns.md](/docs/native-patterns.md); each prop:
  [native.md](/docs/native.md). Nearly all of it is soft: an older app draws
  the rest of your view. What needs a branch: `tokenfield`, `files`, `player`,
  `map`, `pager`, `edits`, `separator`, a button's `attach`, a menu's `@tap`,
  a picker of many, a `toolbar` in a field.
  - *Rows and lists*: `row` `avatar`, `unread`, `text` (a third line), `marks`,
    `chips`, `badgeTone`, the time on the title's line (`detailPlace`), line
    breaks kept; `actions` `menu="press"` (no button in the row), a `menu`
    among them, a colour for each swipe (`button` `tone`), `place` swipe or
    menu alone; `list` `selecting` and `selected`, `reorder`, `density`, rows
    that come and go with a motion; `section` `index` and `more`; `separator`
    (a day in the reader's words, or "New"). A `plain` list makes its list
    screen plain, edge to edge.
  - *Writing*: `field` `focus` and `caret`, `plain`, `align`, `minLines` and
    `maxLines`, `suggestions`, `insert`, `max`, `clear`, `autofill`, kinds
    `datetime`, `tel`, `code` and `color`, `format="markdown"` (marks over the
    keyboard), a `toolbar` of your own there; `tokenfield` (recipients, with
    the person's contacts).
  - *Screens, menus, pickers*: `picker` `chips`, `sheet` and `wheel`, several
    at once; `menu` with `@tap` (Send; held: Send later), choices and switches
    in a menu; `button` `shortcut`, `style="filled"` and words in a bar;
    `sheet` `detents="fit"`, `hold` and `@attempt`; `pager`; `stack` `scroll`;
    search tokens; buttons on `notice` and `empty`; `time` `format="timer"`.
  - *Files, sound, places*: `files`, `player`, `map`, `button` `attach` (Photos,
    camera, a scanned document, Files), files pasted or dropped into a composer
    or a field. Any file opens in the app's viewer, a message's too.
  - *Text*: `canvas` `fit` (a letter in HTML as tall as it is) and
    `images="web"`; `text` and `message` `links`; `markdown` `selectable`;
    `selectionMenu` (your own items over selected words); `edits` (a rewrite
    accepted or rejected change by change).
  - *Chat*: `message` `avatar`, `status`, `quote`, `reactions`, `@reply` by a
    swipe; its actions on a long press.
  - 68 more icons.
- **What the app does when a tile's code asks** (D421, D422):
  `xbin.native.toast`, `undo` (a shake, three fingers, ⌘Z), `haptic`, `choose`,
  `preview`, `contact`, `scan`, `addEvent`; each has its `supports()`. The
  person picks on the system's own screen and the tile gets what was picked.
- `xbin.native.open` takes `http:`, `mailto:`, `tel:` and `sms:` too
  (`supports('open.schemes')`, D420), a `link` action the last three; the grant
  stays `cap:open-links`. It opens only from a tile on the screen, and refuses a
  user or password in the address.
- **A tile's notification can carry buttons** (D423): `POST /notify` takes up to
  four `actions`, each a call to your tile's own API or a place in the tile to
  open; one may ask for the person's words. They show on the phone's
  notification, in the app's inbox and in the web's. A press runs once, as your
  own page open in front of that person would call you: a 2xx takes the
  notification back on every device, anything else keeps it and says why. SDK:
  `xbin.UserNotification.Actions`; route `POST /notifications/<id>/act`; rows
  gain `actions` and `acted`
  ([protocol/notifications.md](/docs/protocol/notifications.md)). An older xbind
  ignores them, an older app shows none.
- Fixed: a static `canvas` could open a connection through `<link
  rel=preconnect>`; it now loads nothing at all, as documented. In a tile whose
  whole view is a bar of tabs (`tabs style="bar"`), the app's bar shows the
  title, buttons and search of the tab in front, which were nowhere before, and
  a bottom toolbar stands above the tabs.
- Fixed in the app: a letter typed while the view was being drawn could be lost,
  with the caret sent to the end. Rows fade out under a bottom toolbar of
  buttons alone, as they do under one with words.

## 2026-12-24

- **Long conversations open at once on a slow link** (D416, D417), a tile's
  agent, the agent template and the workspace agent alike. A conversation opens
  at its end with a small first page, the ones before it come as you scroll up,
  and pictures are small copies in boxes of the right size, so nothing jumps;
  a picture itself is read only when you open it large, over its copy. On
  1.5 Mbit/s a day's session with screenshots can be read after 0.3 s and 23 KB,
  where it took 29 s and 5.4 MB. Recent media fills its first view by itself.
  The app does the same (0.6 to 0.9 s on an iPhone, from 29 s), and it receives
  each agent event once, and no longer other conversations'.
- session events: `images=ref` on `GET /term/sessions/<id>/events`, `GET
  /agent/history/<id>/events` and `/ws/events` names a picture (type, size,
  `ref`) instead of sending its bytes; `GET /term/sessions/<id>/image` and `GET
  /agent/history/<id>/image` (`?ref=`, `&w=` for a small copy) serve it to
  whoever may read its event. `bytes=` beside `limit` and `before` bounds a page
  by weight, `/ws/events?skip=<type,type>` leaves types out. Without them every
  answer is what it was ([protocol/agents.md](/docs/protocol/agents.md)).
- agent template: `GET /runs/{id}/view?bytes=`, `part=transcript`,
  `/thumb?fmt=auto` (a JPEG where the picture is opaque), `w` and `h` on files,
  `pictures` on a message's row, and its own JSON compressed for a client that
  asks (its API.md). A subagent's card opens with its newest steps.
- Chat kit revision 15: pictures by reference, `/vendor/chat/previews.js`,
  `loadImage`'s `signal`, `plate` and `again`; `imageRead` is no longer called
  ([frontend-kit.md](/docs/frontend-kit.md)).
- **The workspace agent opens at once** (D415): on a new workspace of eight
  CPUs a quarter of a second after the click, where it took up to ten. xbind
  starts it before its person clicks, for people who were given it by name or
  have used it; its store is set up in one commit; its page waits for no model
  list. **Builtin tiles nobody has changed** (the LLM Gateway, the agent and
  the other Go builtins at their default path) run the release's own build
  instead of compiling; change a byte and they compile as before
  ([sealed.md](/docs/protocol/sealed.md), [isolation.md](/docs/isolation.md)).
- workspace agent: **one row at the top, one menu** (D412). The conversation,
  its tile agents, scope, model and context are in it; **Approvals**, ⋯ and ×
  are xbin's, drawn over the agent's page. Approvals is one panel, *Pending*
  over *Always allowed*, its button there only while something is pending; what
  said "Waiting for you" of that list says Approvals. **Pause is gone**: Stop
  ends a turn and what it started. An agent that is paused can be resumed, and
  `PUT /delegate/state {paused}` is as it was. The context is a gauge with
  **Summarise now** ([workspace-agent.md](/docs/workspace-agent.md)). Asked
  where something waits for you, the agent can say so.
- agent template: **a conversation's head is one row** at any width (D413). A
  state shows when there is one, the model is the message box's, **Share** says
  who sees the conversation, the rest is in one ⋯ menu. Its files and memory
  are in **This conversation**, beside the chat; files are a **tree of their
  directories**, one list a button away ([agent-chat.md](/docs/agent-chat.md)).
- agent template: **the settings are a dialog over the conversation** (D413),
  the whole agent's alone, with icons, each change saved as it is made
  ([agent-settings.md](/docs/agent-settings.md)). `PATCH /config` changes what
  it names; `PUT` replaces the whole. *Max iters* is *Model calls per turn*
  (`maxTurnSteps`); a stored value still counts.
- **The agents' pages explain nothing in the open** (D414): labels, values,
  states, errors and actions. A word more is a tip once the pointer has rested
  or the keyboard is there, with **Learn more** to a page of the docs with
  pictures. Chat kit revision 14: `tip.js`, `gauge.js`, `model-name.js`
  ([frontend-kit.md](/docs/frontend-kit.md)). A tile opens a page of the docs
  with `xbin.openDocs('/docs/<page>.md#<section>')` on its person's click.
- agent template: allowing a project's tasks without asking says beside the
  pick that they can push to any branch the repo doesn't protect.
- xbin Agent: a sub-agent, a fork or a workflow's agent keeps at most 100,000
  tokens of its conversation (a fork 50,000 above what it began with); a
  `tokenBudget` you set still wins. An answer of `xbin_docs` is at most 16 KiB
  and names the sections that follow.
- a turn that stops early says which sub-agents had answered, their answers a
  click away, and "go on" continues from them. A refused model call says whose
  allowance is used up, when it comes back and where to raise it.
- for an agent's page: `xbin:agent-chrome {left, right}`, `xbin:agent-show
  {view}` ([protocol/delegation.md](/docs/protocol/delegation.md)); keep the
  top 36 px clear at both ends. `GET /delegate/state` may answer `ahead`.
- app: **one bar and one ⋯ with icons on the agent screens** (D412, D413). The
  workspace agent's holds Notebook, What can it do?, Approvals, What my agent
  did, Preferences and Diagnose context, and nothing pauses it any more. The
  agent template has its model and class by the message box, its settings in a
  sheet over the conversation and its files as a tree. What a setting means is
  behind an info button, with Learn more into the docs; context is a ring.
- native views: a composer's own controls, gauges, tips, tree rows, inline
  values and a title that switches the screen; an `image` takes its size and a
  small copy to draw first, a message's file its size ([native.md](/docs/native.md)).
  A tile's first screen with a ⋯ of its own no longer gets the tile's inner
  screens added to it.
- coding agents: "Send now" is "Interrupt and send" on the web too.
- fixed: a prompt sent the moment a turn was over could be refused with "a turn
  is running"; in the app at the largest text sizes, approval buttons were cut
  off, a message's actions lay off the screen and a picker's rows over each
  other.
- fixed: the Agent tab lost the mark that events are missing, and put a
  sub-agent's thoughts into the conversation, on a page that starts midway; a
  notice dismissed while the list was read came back; some IPv6 addresses were
  called DNS-pinned; "1000k"; a new-file proposal was accepted when the tile's
  files couldn't be read.
- xbin Agent has **sub-agents of its own in every place it works** (D409). In a
  tile it had none unless you let it start other coding agents: it said so, and
  did the icon itself. Now it starts them in its own session, on the same files,
  with no switch. Each one's steps, tokens and answer show under the call that
  started it, a turn lasts until they are done, and Stop stops them all. In
  "Ask before changes" each asks for its own changes and the request says whose
  it is ([agent-tools.md](/docs/agent-tools.md)).
- **Forks** (D410): `subagent_spawn {fork: true}` starts a sub-agent with the
  whole conversation instead of blank, for a side job that needs it or several
  alternatives from one point. Its request begins as the conversation's own, so
  a provider's prompt cache is reused.
- **Workflows** (D411): the agent writes a script that starts and combines many
  sub-agents, `agent()`, `parallel()`, `pipeline()`, with phases and answers held
  to a JSON schema. The first 12 KB of its result come with
  the message that it ended. It runs in the background, survives a
  restart and can be resumed. On the web and in the app it is one card: a cell
  for each agent, who is at work and on what, what failed, what it cost, Stop.
  **Settings → You → Coding agents: Let xbin Agent run workflows**, on by
  default; `workflows: "on" | "off"` in the agent preferences.
- A workflow has **no limit of tokens unless you set one** (D418). Past 3 million
  its card says **large workflow** and it goes on. Under the switch, and in the
  agent template's settings under Limits: **Warn past** and **Stop past** (past
  that it starts no more agents); `workflowTokens: {warn, max}` in the agent
  preferences.
- app: a workflow is a card in the Agent tab too, a table on an iPad; an agent
  that waits for you leads to its request. Sub-agents' cards say their steps and
  tokens, whether they are a fork, and when one waits for you; one is open while
  it works, three or more started together are a line each.
- workspace agent: its sub-agents, forks and workflows **look and never act**.
  They read what it can read; what should be done they say in their answer, and
  the conversation asks you as before. What they answer, research included,
  reaches it marked as data. "Finished" waits for them.
- agent template: the features `forks` and `scripts` and the limits
  `maxWorkflowAgents` (200), `maxWorkflowParallel` (8), `workflowWarnTokens`
  (3,000,000) and `maxWorkflowTokens` (no limit) in its settings; tool `workflow`, `GET /runs/{id}/workflow`, stream
  event `workflow`; `cachedTokens` on a run (its API.md, "Forks", "Workflows"). More
  model calls run at once by default: 8 (was 4), and 6 for a person in a
  partitioned agent (was 2); a limit you set stays. The run tree is called
  "runs".
- session events: a tool call may carry `stats`, `workflow` and `fork`, a
  permission's `toolCall` a `parent`
  ([protocol/agents.md](/docs/protocol/agents.md)). Chat kit revision 13
  ([frontend-kit.md](/docs/frontend-kit.md)).
- xbin Agent sizes a job first: a thorough review or a large audit goes to a
  workflow in which another agent checks each finding, a side job that needs the
  conversation to a fork, and what a few reads hold it does itself.
- every tile's icon rule now says: a sub-agent of your own, in the background.
- fixed: a conversation that finished or was stopped started a turn only to read
  that its background sub-agents were cancelled; deleting a sub-agent left its
  parent waiting; two `js_eval` calls in one step shared state unguarded; a
  regular expression that backtracks without end now gives up after 2 s;
  "Diagnose context" said of a delivered answer that it never arrived; an
  analysis and research could run more at once than their limits; several edits
  of one file made in one step refused each other.

## 2026-12-23

- app: **one Face ID or Touch ID prompt at a time, and only for the workspace
  that is open** (D408). With two workspaces whose sessions had ended, the app
  asked for both at once, the two prompts cancelled each other, and each one
  that closed made the app start over: it never stopped asking (v0.3.105; the
  second workspace could rarely be reached before). Another workspace signs in
  when you open it. A prompt you cancel stays cancelled until you tap Try
  again, open the workspace or come back to the app, and the app's own lock
  behaves the same. You are asked less often as well: a session in use no
  longer counts as over 12 hours after its sign-in, and one kept while the
  phone was locked is found again. Signing out no longer asks to sign in at
  once, and too many wrong tries no longer say to add the device again.
- shell: **the sidebar is rebuilt in sections** (D405), as in an IDE: tabs at
  the top for Tiles, Screens and Mobile (the mobile screens). Drag a tab into
  the list, or pick Split view in its menu, for a pane of its own under the
  others. An admin has System at the foot. Each list is a
  tree (your folders, then Mine, your organisations, Workspace) or, with
  **A–Z**, everything in it in alphabetical order. A folder or an
  organisation is a bracket: a line drawn around what it holds, its name set
  into it, lit while the pointer is on anything inside; a click on the name
  folds it. Names that aren't open are much less grey, and nothing counts its
  items. Screens lists every
  screen, open or not. Every row has one `⋯` menu, the arrow keys walk the
  rows, and the filter covers all sections. The owner menu and the status
  block's seven rows are gone: groups fold, System is one line until opened.
  **Closing a tab no longer deletes the screen**: it stays in the sidebar,
  and Delete… is a menu line of its own. Tiles can be dragged into folders
  again (since D348 a desktop's sidebar rows did not drag).
- shell: **mobile screens open as tabs** beside the web ones (D406), with
  Back and Forward, and can be filed in your folders.
- shell: a click in the sidebar before a slow layout had arrived could save an
  empty layout over the person's; nothing is written until it is read. A
  mobile screen's card shows a save made within a second of its last load.
- mobile screens: **a card's tile is at hand in the editor** (D407): the
  selected card has Terminal, Source, Reload and the tile's menu, and the
  tile's window opens beside the phone, so an agent can work on a widget
  while you watch its card. `<bx-frame docked>` is that window alone
  ([elements.md](/docs/elements.md) §The sidebar, §The mobile screen
  editor). In a workspace of yours: `bx builtin update scaffold:shell`; the
  editor's part comes with xbind.
- resetting, removing or restoring a tile's data no longer fails with "still
  mounted: stop what uses it" because something looked at one of its encrypted
  volumes at that moment, as a free-space check of the machine does. The
  unmount waits up to 3 s for it; a volume really in use still stops it, and
  nothing is removed while one is mounted.
- app: the header no longer moves while the app connects or signs in (D402).
  The mark is under the workspace's or the screen's name, which keeps its
  place and its width whatever the mark says. **Signing in** shows only once
  the workspace has answered; until then it is **Connecting**, with
  "through its relay" or "waiting for its answer" beside it for a tunnel
  ([app-tunnel.md](/docs/app-tunnel.md)). A sign-in request that gets no
  answer fails after 15 s instead of 60 and says which one it was; the
  tunnel then checks its connection and takes a new one if it is dead, as it
  does when the phone's network changes. Diagnostics list each point of a
  sign-in: asked, answered, signed (Face ID), signed in (after v0.3.104).
- app: a phone finds its workspace again after the workspace moved to another
  of n0's public relays (D404). The phone knew only the relay named when it
  last connected, so it timed out after 30 s on every try until it was
  paired again. With no answer there in 2 s it now tries n0's other relays
  too; a relay of your own is never left for n0's
  ([app-tunnel.md](/docs/app-tunnel.md), after v0.3.104).
- app: the background refresh works. iOS woke the app for it and the app
  crashed at once, every time since the refresh was added: the agent's
  notices and the badge were brought up to date only by pushes or by opening
  the app (D403, after v0.3.104).
- welcome: the showcase is drawn whole beside another tile. On a 1280 px screen
  with a second tile, or with the agent's dock open, the welcome tile is about
  500 px wide, and the plan of step 7 lost the end of its last line there: the
  small drawing now keeps the height that plan needs. A new workspace has it;
  an existing one keeps its own welcome tile until
  `bx builtin update scaffold:apps/welcome`.

## 2026-12-22

- shell: a window takes the whole canvas (D397). **Maximize** (the square in
  every window's title bar, a double click on it, or the tile menu) puts the
  tile over the canvas's pane in any screen mode; its page isn't loaded
  again, it only sees a resize. The screen's other windows, pop-outs
  included, are tabs where the name was (arrow keys move through them).
  **Minimize**, on floating tiles and `xbin.window` pop-outs, keeps one
  running in a row at the canvas's foot. Both are the view of one browser
  tab (kept over a reload), never the layout, so a reader of a shared screen
  has them too. A title bar too narrow for the name leaves the terminal,
  tile admin, pin and minimize to the ⋯ menu. The square meant "pin back"
  before: pinning is the pin now. The shell's look (D400): the top bar and
  the sidebar have a shade and a soft gradient of their own; decisions
  waiting for you are in the warning colour; the sidebar fills the active
  window's tile alone, one open on the screen has a rule; the live square
  shows only while a tile builds, failed or is off, and no longer pulses;
  labels start with a capital. In a workspace of yours: `bx builtin update
  scaffold:shell` ([elements.md](/docs/elements.md) §Sizing)
- **The workspace's look outside the shell** (D400; [design.md](/docs/design.md)
  rules 3 and 8). Menus, the settings window, and the tile window's side panel,
  status bar and logs head have shades of their own (`--bx-pane-*`,
  `--bx-titlebar*`), so two panes side by side never look like one. The pane
  tokens are the workspace's own: a tile stays flat. In an agent session a
  running agent's square is the agent colour, idle and ended are hollow, and
  the warning colour means "waits for you" only. Tables in the shipped tiles
  take the row token (28 px, 32 comfortable). In a page that opted in to the
  themes (`data-bx-theme="auto"`) a `.bx` `<select>` is now as tall as the
  input beside it (it was 3 px taller); a page that did not is as it was, and a
  rule of your own still wins. Buttons, tabs and labels start with a capital:
  a script that finds one by its exact old text needs the new one.
- agent sessions: **the images an agent read are shown** (D398). In the
  Agent tab an image read's line ends with the picture, small, and its size;
  opened, the card is the picture with its facts and "As the agent saw it";
  a click shows it large. **Recent media** beside Diagnose is the gallery of
  a session's images, its sub-agents' included. Where an agent reports a
  path and no picture (Codex, xbin Agent) the card says so and offers the
  tile's file as it is now ([elements.md](/docs/elements.md),
  [protocol/agents.md](/docs/protocol/agents.md) §Images a call answered
  with). `tool.update` events no longer carry a picture twice: a string of
  `rawOutput` that is the data of an image in the same event's `content`
  reads `(the bytes in content)`. The agent template: a tool row says which
  version of a session file the model's request carried (`images`, `unseen`
  on one it left out), a coding agent's pictures are kept as session files
  of its run (`seen/`), `GET /runs/{id}/raw` and `/thumb` take `v=` and
  `sha=`, and its page has the same cards and Recent media (an instance gets
  it with the template's update).
- LLM connector: OpenCode on it sees images. A model whose provider's list
  says it takes them (`input_modalities`) is declared so to the session;
  before, OpenCode told such a model it could not look at a picture. xbin
  Agent is told the same (`images` in `XBIN_LLM_MODELS`).
- the app: **the images an agent read are shown there too** (D398): an image
  read's row ends with the picture and its size, its card is the picture with
  its facts and whether it is what the agent saw, a tap shows it large (zoom,
  newer, older), and Recent media is in the session's menu beside Diagnose
  context. The agent template's native view has the same with the vocabulary
  there is: a `toolcard`'s line holds words only, so the size is a chip and
  the picture is inside the card.
- agent sessions: **a small tool call is laid out where it is** (D399): at
  most 4096 bytes and 16 lines of arguments and answer, in the opened card,
  with Raw beside it; larger ones keep Show Pretty. A read's or a search's
  text is shown verbatim (or as its agent's fenced code), no longer drawn as
  markdown when it happens to look like it.
- fixed: a published port (a `stream` expose bound to `runtime`) that did not
  open is tried again until it does, and xbind's log says so. One whose
  tile's own port changed could stay closed until the next change of the
  workspace: the port was still taken for an instant when it was opened again.
- fixed: a change of the workspace's bindings, grants or settings made while
  xbind was re-reading the workspace stays. The older manifest could come
  back into effect, and the next change then wrote it to `xbin.json`. A
  published port opened or closed at such a moment follows the newest state.
- chat kit: revision 12 — `/vendor/chat/media.js`, `media-model.js`,
  `ToolRecord.images`, four optional `ChatCtx` members (`openImage`,
  `loadImage`, `imageNow`, `imageRead`), `inlineCall`
  ([frontend-kit.md](/docs/frontend-kit.md) §Images an agent read). A tile
  that draws tool cards gets the thumbnails and the laid-out calls without a
  change; one whose `setOpen` ignores a close should honour the fold `praw`.

## 2026-12-21

- phone notifications: where a notification went is shown where people
  look (D393). xbind's page `/xbin/devices` gains **Phone notifications**
  (`/xbin/devices#push`): xbind's sentence on whether push is on and why
  not; for an admin **Turn on** (one click — push was off until an admin
  called `PUT /api/xbin/push/config {}`, which nothing offered) and **Turn
  off…**, the relay's host, the key's check, the counts and the last
  errors; for everyone their registered phones with each one's last
  result, **Send a test notification** with each phone's answer, and their
  log ([auth.md](/docs/auth.md) §Device login). An inbox row the
  workspace couldn't get to a phone says "not sent to a phone" or "not
  delivered", xbind's words as its title. Wherever push off is said to
  someone who may turn it on, the switch is beside it (D396): Settings ›
  Notifications opens on **Phone notifications** — xbind's sentence in
  every state, a warning while push is off with **Turn on** for an admin
  (one click, no confirmation), **Send a test notification** with each
  phone's answer while it is on, and **Phones and log**
  (`/xbin/devices#push`) — and the settings window marks Notifications
  while push is off for an admin whose phone is registered
  ([elements.md](/docs/elements.md) §The notification inbox); Settings ›
  Devices says push off in xbind's words with Turn on, with or without a
  registration; the admin console's workspace → xbin app gains **Phone
  notifications**, the setting's home: *Send notifications to phones* on
  and off, the relay, who turned it on or off and when (`GET
  /push/config` `by` now names the person for a tile's page they have
  open: "user:<id> via tiles/admin", where it said "tiles/admin"), the
  key's check, the registrations, the counts and the last errors
  ([auth.md](/docs/auth.md) §Device login). The settings window's section
  elements get `settings.rebadge(id)`, and a joined section shows the
  host's count chip beside xbind's needs-you mark. Admins also get an
  alert of kind `push-off` from `GET /alerts` while push is off and a
  phone is registered (protocol/devices.md §Push notifications; no
  dismiss route, it goes with its cause), which the shell shows as a
  banner with **Turn on** (one click) and the admin console as a row with
  "turn on…" (workspace → xbin app). The Devices line (first in the
  section), the admin console's card, the banner's Turn on and the
  console's link arrive with `bx builtin update`; the alert's words,
  which name the page, with the upgrade. New `bx
  push status | on | off | test | log`
  ([bx.md](/docs/bx.md)). Nothing changes for a tile: a sender is never
  told whether a person has a phone or got the alert (after v0.3.102).
- push: a notification's push has a trail its person can read
  (protocol/devices.md §The trail): pushed, or not and why — one code of
  eleven (`off`, `no-device`, `stale`, `kinds`, `muted`, `quiet`, `budget`,
  `queue`, `relay`, `apple`, `gone`) with xbind's sentence — and whether
  the alert was taken back. It is on the person's own rows (`push`,
  protocol/notifications.md; a new event op `push` when only it changed),
  in their push log of 200 (new `GET /push/status`: whether push is on,
  their phones, the last 50), and on each registration (`lastTry`,
  `lastResult`, `lastWords`, `sent`, `failed`). `POST /push/test` now waits
  for each phone's answer (10 s at most) and answers 202 `{devices,
  results, words}`; its 409s carry `code` (`off`, `no-device`, `stale`).
  `GET /push/config` gains `errors` (the registrations' last 20 failures)
  and `stats.since`. Content-free: no title or body anywhere in it. A
  sender learns nothing new: `POST /notify` answers as before, and
  `notify_user` (the door's and the agent template's) now says "Listed in
  NAME's notifications as LEVEL." where it said "Sent to NAME". The relay's
  `apns_refused` and 502 answers carry Apple's `reason` and `apnsStatus`
  (relay/README.md), which the trail shows; a relay without them reads
  `relay` as before, and the relay's log lines no longer carry a device
  token (a failed connection to APNs named its URL). Three more codes: the
  workspace agent's notification held until its turn ends reads pending
  `turn` ("Waiting for your agent to finish its turn."), and `resolved`
  when it stopped waiting before that; a trail still pending past any
  retry (about 4 h) reads failed `restart` ("Not known: xbin restarted
  before it had an answer."). With push off, `GET /push/status` tells one
  who isn't an admin "… A workspace admin turns them on." (after
  v0.3.102).
- agent template: a conversation deleted, or moved to your own space,
  while the conversation list was loading no longer stays listed until the
  next reload. A list page read before the delete reached the page placed
  it again; in a person's partition a moved conversation could show twice,
  its shared row read before the move's delete beside its new row in your
  own space. Existing workspaces get it with the agent template's update
  (after v0.3.101).
- workspace agent: a count of none or of one reads as a sentence. The
  scope chip of a session whose tiles are in no org says "18 tiles", not
  "18 tiles in 0 orgs" (its screen-reader sentence too, and the session
  switcher drops the "0 orgs" fact); the empty conversation's lists say
  "Look across your 1 connected tile" and "See the 1 tile that isn't
  connected". Web and app; existing workspaces get it with the agent
  template's update (after v0.3.101).
- sign-ins: a guided sign-in's command now lives for the whole time the
  flow it shows does. It was bound to the flow's 15 minutes from before it
  started, while the flow's expiry is 15 minutes from when its page was
  shown, so a code brought back in the flow's last seconds could find the
  command already gone (after v0.3.101).
- coding agents: a session's plan usage keeps the agent's latest word. The
  usage its agent reported as the session opened was taken on a goroutine
  of its own, so it could land after a newer update (a turn's usage, or a
  turn the plan's limit refused) and replace it: the meters went back to
  that older reading (none, before the first turn) and "Plan limit
  reached" could go, until the agent's next update. The account and its
  usage are now taken in the order the agent sent them
  ([protocol/signins.md](/docs/protocol/signins.md#plan-usage-and-the-account))
  (after v0.3.101).
- tile sandboxes: a command that runs a namespace sandbox out of memory
  is the one killed, and the sandbox runs on — now also when the kernel
  is still taking back the memory of a command that just ended. The
  sandbox's commands have a cgroup of their own inside its leaf, and each
  is moved there before it runs: together they have the sandbox's
  `memMiB` and what the agent's reserve (48 MiB) leaves of the 128 MiB
  beside it, and the reserve is never theirs; at that cap the OOM killer
  chooses among the commands alone. Before, all of them shared the leaf
  with the agent, and a command's huge pages, charged to it for tens of
  milliseconds after its exit had been reported, could leave the agent
  the only process to kill: the whole sandbox ended "out of memory: 2
  processes were killed". A command's start takes about 2.5 ms longer
  (the step that holds it until the move). A host whose cgroup tree isn't
  mounted `nsdelegate` keeps the shared leaf, and the sandbox's log says
  so ([protocol/sandboxes.md](/docs/protocol/sandboxes.md)). After a
  downgrade, an older xbind can't remove a split leaf a crashed newer one
  left, and that sandbox won't start until the leaf is gone; where xbind
  runs as a systemd unit, the unit's restart removes its cgroup tree anyway
  (after v0.3.101).
- app: an agent's answer takes a tap on its Copy and its ⋯ (Why?) again.
  On an iPad's workspace agent, and on a phone's once a conversation held
  two answers, the selectable words of the answer reached up over the line
  above them and took the tap, so Copy did nothing and the ⋯ never opened.
  The line now comes first for touches; it looks the same (after
  v0.3.101).
- app: a second change made while the app is reading the first is no
  longer missed. The catalog (a tile switched off and on again, a tile
  deleted), the session directory and an agent's watched sessions are read
  again once for a burst of events, as before, and an event that arrives
  while that read is under way now brings one more read after it, instead
  of leaving the screen on the earlier state until some unrelated event
  (after v0.3.101).
- app: a tile switched off or on from the web or the API reaches the app
  at once: the `reload` xbind sends for a lifecycle change (and for a
  tile deleted or restored) makes the app read its catalog again, so a
  phone's screen draws the tile's card switched off instead of live. It
  had waited for the app's next return to the foreground or a pull to
  refresh (after v0.3.101).
- app: on a phone, a tile opened from a screen keeps its name and plate in
  the middle of its bar: the way back to the screen is the chevron alone
  (VoiceOver still says the screen's name), as iOS collapses a back title.
  With the switcher, More and the agent's button beside it, a long screen
  name had pushed the tile's name and plate out of the bar (after v0.3.101).
- app: a subagent's or tool's card keeps its Open inside the card at the
  largest text sizes: its chips (the subagent's id, its steps) wrap under
  the title instead of pushing the header past the card's edge, which an id
  of two digits did (after v0.3.101).
- app: the mark in Home's header and a screen's title says what the app
  is doing instead of "Refreshing": Connecting, Signing in, Loading tiles,
  Loading the rest, with the seconds beside it after 5 s and, for a tunnel,
  what it does under it (starting the local forwarder, reaching the
  workspace through its relay, checking that the workspace answers); a
  failure reads Can't connect, Can't sign in or Can't load, and under it
  when it tries again. The reason, in the connection's own words, is in
  Home's error row and in Connection. Beside a long name the mark gives
  way (its second line, then its seconds, then its word) down to a working
  line or a warning glyph, never to nothing; on Home a step keeps its word
  and the workspace's name is cut in the middle while the step lasts.
  Offline now means only that the phone has no network. A tap on the mark
  opens Connection, which every
  workspace has, direct ones too: what happens now, the steps of the last
  refresh with their times and results, live updates (connected,
  reconnecting in N s, stopped and why), Try again, the log and Copy
  diagnostics. A refresh now runs one at a time in steps that each have a
  time limit, a failed one tries again by itself and as soon as the
  workspace is reachable again, workspaces refresh side by side when the
  app comes back to the front, and a request through a tunnel whose stream
  doesn't open in 10 s goes on a new connection instead of waiting a
  minute (after v0.3.102).
- app: Settings → the workspace's Notifications says why a notification
  doesn't reach this iPhone. Its first line is the first thing that is
  wrong, with the fix where the app has one: not allowed on this iPhone
  (Open Settings), no token from Apple, not registered at the relay or with
  this workspace (each with the error, and Register again), off for this
  workspace (xbind's words, and Turn on for an admin: push on, then this
  iPhone registered at once); else "On for this iPhone" (an iPad's lines
  say "this iPad"). The same line
  heads Needs you, opening Diagnostics, whenever it isn't On (never for a
  new install not yet asked and never registered). Send a test
  notification shows each phone's answer in xbind's words, and Diagnostics
  shows the permission and its parts, Apple's token (its first 8
  characters), the environment, the relay and its handle, this workspace's
  registration and last result, what the app did with the last 50
  notifications it received (shown, left as "New activity" and why, not
  shown because you were looking at it, taken back because read elsewhere,
  opened — kept by the notification extension and the app in their shared
  Keychain group, without titles or texts), the workspace's own record
  where xbind keeps one (`GET /api/xbin/push/status`), Register again and
  Copy diagnostics. A failure to register with Apple, the relay or the
  workspace is no longer dropped, and the permission is read again each
  time the app comes to the front (after v0.3.102).

## 2026-12-20

- agent template: cancelling a project task in the moment its run is put
  to rest for its workspace cancels it. The cancel wrote `canceled` itself
  while the run's own pass, working from what it had read, parked the run on
  top: the run stayed `sleeping` with an empty inbox and nothing to wake it,
  still holding its project's slot, so the next queued task did not start.
  Only the run's pass writes its status now — a cancel that finds the run
  resting is applied by that pass (after v0.3.101).
- app, agents, terminals: the middle dot is gone from the iOS app and from
  the text xbind and the agent tile write for people — two facts are two
  elements side by side (the app's `FactsRow`, wrapping a fact whole), or
  one sentence. The workspace agent's `counts.summary`
  ([protocol/agents.md](/docs/protocol/agents.md)) reads "14 tiles in 3 orgs
  connected, 6 not connected" (its facts were joined by a middle dot); it
  was always a display string — read the counts, never the sentence. A
  partitioned terminal's `partitionNote` reads "partition: yours (user:ana).
  The tile directory is shared code — …"; a bus's usage detail "ephemeral, 2
  push subscriptions". The agent chrome's shared words
  (`/vendor/agent-chrome-words.js`, `agent-plan-words.js`) give facts as
  parts: `asked()`, `needChangeTitle().parts`, `planNeed().parts`, a
  Needs-you row's `parts`, `did().detail` and `homeStatus()` are lists, and
  the sentences read "34 bytes, shown in full", "Allowed once by you at
  10:14", "Always, for every change", "xbin: plan". In the app: the
  Deployments tool and the launcher ("Live reload paused (3)", "Reload now
  (3)"), the screen titles ("Terminal — Notes"), the tunnel status ("Tunnel:
  direct, 18 ms"), the Agent tab, the inbox, devices and the switcher follow
  the web's words. In the agent tile: automation summaries, channel and
  coordinator conversation titles, project push titles, the effort-switch
  note, the start-defaults line, chat /help and /status, sandbox exec
  labels; text a model reads is unchanged. `make theme-check` now fails on a
  middle dot in the app's Swift string literals and in the Go that writes UI
  text (after v0.3.101).
- agents: a scheduled job's run is one notification again, as
  [agent-jobs.md](/docs/agent-jobs.md) §When you are told says: on a loaded
  xbind its session's turn end could also raise the ordinary "Agent
  finished" row and push, and a request it made right at its start the
  ordinary one too — the session counted as a run's only between its
  prompt being taken and its run being over. It counts from its open until
  it is gone (after v0.3.101).
- isolation: a tool xbind runs in a throwaway sandbox (git, go, … on
  workspace data) that runs out of time now says how far its run got, with
  when: `git: timed out after 25s (the sandbox launched 0.00s, its init
  started 0.00s, its namespaces set up 0.01s, the tool started in it
  0.03s, the tool ended 25.00s; nothing more in 0.00s)`. A run whose time
  went into starting the sandbox on a busy server reads differently from
  one whose tool waited on a host that didn't answer (after v0.3.101).
- agents: a turn's `files.changed` summary is always there, however many
  calls the turn made. The snapshots' queue held 128 jobs and dropped what
  came past it, so a turn of more than about 128 quick calls on a sandboxed
  xbind lost its summary (and `GET …/diff?turn=`), and a next turn started
  at once took both turns' files in its own. Snapshots of edit, delete,
  move, read and search calls, which only move the tree on, now wait
  merged: 300 edit calls are a few snapshots, not 300, and each of those
  calls answers `GET …/diff?toolCallId=` with the snapshot it shared. A
  reporting call's snapshot is never merged; past 128 of them waiting, a
  call's is taken without a report (its changes in the turn's summary), no
  longer dropped into the next call's
  ([protocol/agents.md](/docs/protocol/agents.md) §Agent session events,
  `files.changed`) (after v0.3.101).
- agents: a page of a session's log (`GET …/events?limit=`, `?before=`)
  no longer waits for the snapshot of an edit, delete, move, read or search
  call: that snapshot reports no `files.changed` (an edit reports its own
  diff), so it holds no cut. On a sandboxed xbind a burst of such calls
  queues their snapshots for seconds, and a tail page of 30 asked meanwhile
  came back with hundreds of events (909 right after a 300-call turn); it is
  its limit now. A call whose snapshot may report, and the turn's, still
  holds the cut until it is reported ([protocol/agents.md](/docs/protocol/agents.md)
  §Pages) (after v0.3.101).
- shell: the tile window has a **Runtime** tool (the `gauge` glyph, above
  Logs): a tab with the tile's use over time (CPU, memory, requests in the
  unit nearest 10 on average, their duration, I/O, network, processes; 1h,
  24h or 30d; its active time and its starts, stops and wake-ups with their
  cause; one cursor across the charts), its sandboxes and their processes
  (open file descriptors included), who calls it and whom it calls (egress
  included) and its limits. Shown to workspace admins and people with
  terminal level on the tile; an admin can end or kill a process and
  restart or stop a backend, each confirmed in place. The range and unit
  picked are kept in the window pref as `runtime`; the window's `open()`
  takes `'runtime'` ([elements.md](/docs/elements.md) §The window is an
  IDE); `bx-icon` gains `gauge` (after v0.3.101).
- api: a tile's runtime over time, `GET /tiles/runtime?tile=&range=1h|24h|30d`
  — CPU, memory, processes, I/O, network, requests, errors, durations,
  active time and wake-ups in buckets aligned to the clock (null where xbind
  wasn't running), with each start, stop and wake-up and its cause — and
  `GET /tiles/runtime/peers`, who calls a tile and whom it calls (tiles,
  people, agents, cron, bus, the internet), for a workspace admin or a
  person with terminal access to the tile; kept in `.xbin/hist/`
  ([protocol/runtime.md](/docs/protocol/runtime.md) §A tile's runtime,
  D384–D386) (after v0.3.101).
- runtime: a tile's processes — `GET /api/xbin/tiles/runtime/procs?tile=`
  lists every sandbox of the tile (each deployment's and partition's
  backend, terminals, agent sessions, tile sandboxes) with its usage, its
  cgroup caps and its processes (pid as the sandbox sees it and the host's,
  parent, name, state, CPU, resident memory, threads, open descriptors,
  uptime; the command line only for the shared backends and the caller's
  own sandboxes), for a workspace admin or a person with terminal level on
  the tile; a workspace admin can end one with `POST
  /api/xbin/tiles/runtime/kill` (TERM or KILL, through a pidfd, only a
  process in that sandbox's cgroup now; its first process stops the
  sandbox its own way) and stop or restart a backend with `POST
  /api/xbin/tiles/runtime/backend` — a stopped backend starts again on its
  next request, as an idle-stopped one does. The reference:
  [protocol/runtime.md](/docs/protocol/runtime.md) §A tile's runtime
  (after v0.3.101).
- frontend kit: `/vendor/bx-chart.js`, `<bx-chart>` — a time series of
  buckets (lines, areas, bars, stacked; a `null` is a gap, never a zero)
  with a heading line of its values, a limit line, shaded bands and marks;
  the charts of one `group` in the document share a cursor (pointer,
  touch, ← →), each saying its own values at that time, the one moved over
  with a tooltip; `bx-chart-cursor` follows it. Exports `formatValue`,
  `UNITS`, `formatTime` (the charts' clock), `nearestTenUnit`, `rescale` ([frontend-kit.md](/docs/frontend-kit.md)
  §Charts). The admin tile's charts are drawn with it, one cursor a tab:
  on runtime → resources the active sandboxes, the workspace totals, every
  tile's cells and its opened row show their values at the time under the
  pointer, the active sandboxes' heading the counts at that time, and every
  time beside them on the charts' 24-hour clock; on runtime → sandboxes the
  active sandboxes (`bx builtin update`
  brings the admin tile to an existing workspace; on an xbind without the
  module it draws as before) (after v0.3.101).
- shell: the UI no longer separates facts with a middle dot; two facts are two
  elements (`.bx-facts`, `/vendor/bx-facts.js`) or one sentence, the frontend
  kit's new rule, which `make theme-check` enforces (after v0.3.101).
- agent template: its pages, native view and workspace agent page no
  longer separate facts with a middle dot: facts are elements of their
  own with a gap between, or one sentence (after v0.3.101).
- scaffold, builtin tiles: their UI no longer separates facts with a middle
  dot: each fact is its own element, or the words make one sentence; the
  workspace's tab title reads "<title> — xbin" (after v0.3.101).
- iOS app: the Agent transcript is more compact — a tool card's chips
  (`+2 −9`, `exit 2`) sit on its title's line when they fit; an agent
  message's sender (an npm-style `@scope/` dropped), time, "Thought for Ns",
  Copy and Why? (now an icon) share one line above the bubble.

## 2026-12-19

- ios: inside the agent template's native view on a regular width (an open
  Duo, an iPad) the top bar is one set: the tile's name and ⋯ no longer sit
  over the rendered screens' own titles and buttons (the tile's ⋯ joins the
  first screen's ⋯, as on a phone). The left-edge swipe on a split column's
  pushed screen (a project) goes back instead of revealing the list.
- workspace agent: the phone's notification for what the agent files in
  the middle of its turn now waits until that turn ends. It offered Deny,
  Review… and Allow once three seconds after filing, while the agent could
  still withdraw or replace what it filed — a person could decide
  something about to change. A filing may now say so: `POST
  /delegate/requests`, `/delegate/changesets` and `/delegate/plans` take
  `?announce=turn` — listed at once as before (the lists, the inbox row,
  the counts; the request or set carries `announceBy`), its push held — and
  the new `POST /delegate/announce {requests?, changesets?}` sends the
  pushes when the turn ended, after the usual grace, only for what still
  waits and only from the agent session that filed it. xbind announces
  what nobody did after 10 minutes, and at once when the person pauses
  their agent. The agent template marks what its turns file and announces
  it at every turn's end, and the Go SDK has `xbin.AtTurnEnd(ctx)` and
  `xbin.Announce`; a filing without the mark, and every backend before
  this, is pushed at filing as before. The person's log lists the call
  under Everything as "Announced what it asked at its turn's end", in the
  shell and the app (protocol/delegation.md §To be announced, D383)
  (after v0.3.101).
- vault: sealing the vault ends every encrypted resource's decrypted view,
  one still in use too. A view something had open as the seal came — a
  file a backup or a blob download was reading — refused the seal's
  unmount, and xbind then forgot it: it stayed mounted, decrypted and
  readable, its gocryptfs holding the key, while the seal answered
  `{"sealed": true}` and nothing would unmount it until xbind stopped.
  Such a view is now detached at once and its gocryptfs ended after a few
  seconds' grace, so nothing reads it decrypted after the seal; one that
  still can't be ended is named in the seal's new `resourcesError`, and
  `bx vault seal` fails (after v0.3.101).
- agent template: a schedule that reported into a conversation now gone
  keeps saying why its firings became runs of their own. Its `lastStatus`
  said so ("its conversation is gone: now a new run per firing") only
  until the run that firing started ended its turn, seconds later, which
  wrote a plain `ok` over it: Automations showed the schedule moved out
  of the chat with no reason given. That run now keeps the note after its
  own status (`ok (its conversation is gone: …)`) until the next run's
  turn ends (after v0.3.101).
- agent template: a new project's coordinator gets its starter message as
  soon as task #1's dream round is over. While the round runs, the
  `starter` job looks every 30 seconds; a round that ended during one of
  those looks still kicked the job, but the job slept its next 30 seconds
  out, so the coordinator's first message, and the initial wiki, came up
  to half a minute late. A `starter` job kicked while it runs now looks
  again as soon as that run ends, even when the run ended with a wait
  (after v0.3.101).
- agent template: a coding agent signed in through the conversation stays
  signed in. Now and then, on a busy machine, a word from the coding agent
  from before the sign-in was read after it: the message that waited went
  out and was answered, and the conversation then showed the coding agent
  signed out again, asking for a sign-in it had (after v0.3.101).
- agent template: a coding agent's turn judged "not finished" just as the
  agent saves or restarts keeps its mark. The judgement ran on its own,
  and the agent could exit while its verdict was still being stored: the
  conversation's "not finished" mark and its push could be lost, or
  written after the next process had started. The agent now waits (a few
  seconds at most) for a judgement under way before it exits (after
  v0.3.101).
- agent template: xbin Agent in a tile says how a turn ended before it
  ends it. A turn that stopped on an error ("The turn stopped. …") or at
  the step cap (its note) could, now and then, answer its prompt first:
  the Agent tab showed the turn over with those words missing, or after
  it, outside the turn. They now always come before the `session/prompt`
  answer; the conversation's name (`session_info_update`), given after
  the first answer, may come either side of it (after v0.3.101).
- agent template: a coding agent stopped just before the agent saves or
  restarts is stopped for good. Its stop closes its input, signals it a
  few seconds later and deletes it a few seconds after that; a restart
  within those seconds cut the stop off, and a coding agent that had not
  exited by itself — a turn that did not stop when asked, one stopped as
  its conversation was deleted — went on running in its sandbox, unread,
  with nothing left pointing at it. A stop under way now deletes it at
  once when the agent stops, and the agent waits (a few seconds at most)
  for that before it exits (after v0.3.101).
- agent template: a coding agent's device-code sign-in survives a save or
  restart of the agent that comes just after the code was shown. The
  coding agent starts such a sign-in only once it hears that its page was
  opened; that word could be lost with the restart, and the next process
  did not say it again — the person entered the code, and the
  conversation went on waiting for a sign-in that never completed, its
  message held, until they signed in again or used Retry. The next process
  now always says it again (the coding agent ignores a second one)
  (after v0.3.101).
- workspace agent: an approval xbin's dock has shown you live is never
  held again. When the agent's next turn began under load, its page
  could name the earlier plan as that turn's for an instant, and the
  plan's Apply went dead and waited again under your pointer; now only
  what the running turn filed, before it was ever live, waits for that
  turn's end (D381) (after v0.3.101)
- agent template: a CI read that was out when its watch moved to another
  head (a push, a task's merged pull request) now records nothing. Before,
  its answer — the old head's checks — was written over the newer head:
  the dock, the task's summary and the agent's outcome card showed the old
  commit's result as current (and a gone watch live again) until the next
  read (after v0.3.101).
- agent template: a CI read asked for after a watch moved to a new head no
  longer joins a read of the old head still in flight; it waits for that
  one, then reads the new head. Before, the new head stayed unread until
  the next event, someone opening the dock, or the refresher's next turn —
  at least the 2 minutes a push's event holds it off — the task's summary
  showing no CI for the new commit meanwhile (after v0.3.101).
- agent template: the reads, subscriptions, unsubscriptions and push
  detections a CI change starts end with the agent's engine: a restart or
  handoff cuts them short (a read writes nothing; the next owner reads
  again) and the shutdown waits for them, where before they ran on for up
  to a minute against the provider and the database after the engine had
  stopped (after v0.3.101).

- agent template: a coding agent's permission request always reaches its
  person. Now and then, on a busy machine, a request was taken for one
  already answered: the conversation went on showing the agent at work
  while the agent waited for an answer nobody had been asked for (a
  regression of v0.3.101). sdk/acp: `Permissions.Waiting(pid)` says
  whether a request still waits for an answer, shown to the clients or
  not yet — a consumer applying `permission.request` events as they come
  asks it; `List` lists a request only once the client has shown it, just
  after its event (after v0.3.101).
- agent template: a backend stopped right after it started keeps its way
  back. Its start clears the jobs the previous process left to start it
  again (`resume`, a person's partition's `wake`); a stop while one of
  those deletes was still on its way registered the stopping process's own
  job first, and the delete then removed it — work left pending was not
  picked up until someone opened the agent. The stop now waits for that
  delete to be answered, and none is sent after the stop began (after
  v0.3.101).
- agent template: a message to a coding agent that a backend handoff cut
  off on its way is kept. It may or may not have reached the agent, so it
  is still never sent twice by itself: the turn fails once ("send it
  again"), and now Resume sends it as it was. A project task's start lost
  this way was spent — nobody had typed it, so nobody could send it again,
  Resume sent nothing, and the task sat in error; Resume now sends it,
  its brief included (after v0.3.101).
- agent template: nothing reaches a project task's coding agent before its
  brief and its task. A person's own message to a task whose start was
  still waiting for a slot went to the agent alone, as its first prompt —
  no brief, no task — while the task itself kept waiting for the slot; and
  a message sent with "interrupt" to a task waiting for its workspace went
  ahead of the task's start. Such a message now waits behind the start and
  brings it (a message waiting for a task holds it a slot): the start goes
  first, the message right after. A start written by an older backend is
  taken for briefed only when it opens with that task's own brief line
  (after v0.3.101).
- agent template: stopping a project task that waits for its workspace
  no longer starts it. The stop let what waited (a coordinator's start, a
  message sent with the stop) through before the workspace existed: a
  coding agent failed at once ("this coding agent's sandbox is no longer
  attached to the conversation") and the task sat in error, its start
  spent, until someone pressed Resume. Now nothing starts — no turn ran
  to stop, and a note says so; what was sent to the task still waits for
  its workspace (cancel the task to drop it), and with nothing left
  waiting the task rests (after v0.3.101).
- agent template: a coding agent that starts a turn of its own as its
  prompt's turn ends (codex, when a message is steered in just then) no
  longer leaves the conversation reading idle while it works. When the
  prompt's end reached the engine after the steered message was stored
  and before the new turn was followed, the run rested: a message sent
  meanwhile was answered `queued: false` although it waited for that turn,
  and the turn's quiet end recorded no end of its own (after v0.3.101).
- sdk/acp: `DetachedTurn.Waiting(at)` notes a look at a detached turn
  that found a request waiting on a person, as of `at` — the time read
  before the look — and never moves the quiet time back past an event
  noted since (a person's answer). A look that saw the request before an
  answer and got to note it only after used to start the quiet time again
  past the answer. xbind's agent sessions and the agent template's engine
  look this way now (after v0.3.101).
- agent template: a project task's coding agent is always told its brief
  first — the project, its branch and the rules on it (stay on it, never
  `gh pr create`, never push the default branch, never merge), its
  checkouts, the repos' guidance — and then the task. A start taken in the
  moment its workspace became ready could reach the agent as the task's
  words alone, and so could every start the queue delivered while its
  task, prepared already, waited for a sign-in: the task read as running,
  its conversation opened with the bare task, the agent worked without
  any of those rules, and nothing said so. The brief is now put in front
  as the agent is given the start, whatever made the workspace ready; a
  start still waiting in the conversation's queue shows the task's words
  alone (after v0.3.101).
- workspace agent: what your agent files is shown from the moment it is
  filed, and opens when the turn that filed it ends (D381). The dock's
  foot shows the approval itself at once — the plan's review, the call's
  sheet, several calls as one — with everything on it that opens or
  decides disabled in its place under one line, "Available when your
  agent finishes its turn" ("Until then your agent can still change or
  withdraw it."). At that turn's end it comes alive by itself, Allow and
  Apply answering a moment later; what the agent withdraws or replaces
  meanwhile leaves or takes its place. Only that turn's filings wait: an
  earlier one stays decidable while a later turn runs. While any turn
  runs the message box stays, with the approval under it and no "Or tell
  your agent what to do instead…". The card in the conversation offers
  no "Show it" while its turn runs. Waiting for you stays the way to it:
  its rows of those requests say the agent may still change them and
  stay usable. The app does the same above its message box (Review…
  waits, then 600 ms), and Needs you's row says the same line.
  Components: `hold` on `<bx-agent-approve>`, `<bx-agent-changes>`,
  `<bx-agent-group>` and `<bx-agent-foot>`, `inPlace` on
  `<bx-agent-foot>`, `held` on `<bx-agent-needs>`; the page's
  `xbin:agent-waits` gains `turn` (the ids its running turn filed; an
  older chrome ignores it, an older page holds nothing) (after v0.3.101)
- delegation: a coding agent and a model the workspace agent names for a
  tile agent it asks to start are preselected on xbin's approval ahead of
  the person's own — their choice remembered for the tile, their
  preference — the model wherever the coding agent selected offers it
  (D380). The agent normally names neither (its tools now say so: xbin then
  uses the person's own choice). `preview.session.from.harness` and
  `from.model` say `agent`; the person's own coding agent and model stay in
  `choices`, labelled theirs (a harness's new `from`, a model's `from`, now
  on a connector's model too). A model that can't be taken (not in the
  connector's list) leaves the old result and is said: the new
  `preview.session.modelNotTaken`, xbind's line, which the sheet shows
  beside the model and a plan's line among its effects. A named coding
  agent never opens in a mode that asks less than the person's own choice
  would: its asking mode is preselected (`from.mode: "held"`), or, one
  with none, its own, and the new `preview.session.modeHeld` says so. Each
  coding agent in `choices` carries the model and mode the chain
  preselects for it (`model`, `modelFrom`, `mode`, `modeFrom`): the sheet
  selects them when the person switches coding agent. A start that names a
  coding agent, model or mode other than the person's own never starts
  under "start without asking" (before, one named where they had none of
  their own did): it is 403 `needs-approval`, and its dry run says
  `needsApproval: true` and, new, `chosen` — what its approval would
  preselect. A plan's `agent.start` line runs what it names the same way,
  and the agent template now passes its model on. A start's model must be
  a model id (1–200 letters, digits and `. _ : / @ + ~ = , -`): any other
  is refused when filed (`refusal: "model"`), and a stored choice that
  isn't one is never preselected. The mode keeps its order; the person's
  pick on the approval still wins; a coding agent or model left as
  preselected is never remembered (after v0.3.101).
- workspace agent: session files (D379) — text of one conversation that
  the agent writes once and uses by name: `file_write`, `file_edit` (an
  exact piece; a `.json` file's answer says whether it is still valid
  JSON, and where not) and `file_read`, then `plan_propose {from}` to
  propose the plan a file holds and `tile_call {body_from}` to send a file
  as a call's body. Every plan sent inline is kept as one (`plan-1.json`,
  …), so a large plan is dry-run, mended and proposed without being sent
  again. What you review is still xbin's description of what was
  proposed or asked. A file goes once the request made from it is
  decided, withdrawn, replaced or expired; any other after a day unused;
  at most 16 files (256 KiB each, 1 MiB together) a conversation, and all
  with the conversation (after v0.3.101).
- agent template: reading a PDF (`doc_read`, `doc_view`) closes the
  document before it answers. It used to answer first and close the
  document afterwards, while the PDF reader it had used was already being
  torn down from another goroutine, which the race detector caught
  (after v0.3.101).
- agent tabs: several permission requests as one approval mark a line
  "new" only when it joined once the approval had been on screen long
  enough to be answered (`ARM_MS`, chat kit `/vendor/chat/permgroup.js`;
  the app the same) — the last of ten asked at once, drawn a frame after
  the other nine on a busy machine, was marked "new" for good (after
  v0.3.101). The workspace agent's approval in the dock and in the app
  follow the same rule.
- agent sessions: a turn the coding agent started on its own (a message
  steered in as its turn ended) is no longer declared over under it when a
  person answers one of its requests late in a quiet moment: the answer —
  a permission, grouped or swept by an "always", or a question — starts the
  quiet time again, so what was allowed runs inside the turn and a message
  held for the turn's end isn't prompted into it. Such a turn's end is
  logged before the message held for it goes in: the session no longer
  reads idle while that message's turn runs. The agent template's engine
  follows the same rule, and no longer takes such a turn for quiet while
  it waits on a person at all (after v0.3.101).
- homes: an encrypted home whose start is not answered in time says where
  it stopped — "its start stopped at "gocryptfs is started" after 0.02s,
  waiting on "gocryptfs serves the volume" for 29.98s", with when each step
  was reached — in the error the person reads and in the log. The steps are
  a fixed list of names: never a path, a key or anything read from the
  home. A request to a running home that is not answered says whether it
  was taken at all, and a start that took long to end says how long (after
  v0.3.101).
- shell: a new terminal's status bar always says which home it has (D255);
  on a busy machine it could stay without its "home" chip until another
  session opened or closed (after v0.3.101).
- tiles: **every tile has an icon** (D369): a square plate whose colour says
  what the tile is about — Automation, Money, AI and code, People,
  Operations, Workspace, Knowledge and work — with one heavy pictogram; the
  design system is [tile-icons.md](/docs/tile-icons.md), and
  [tile-icon-brief.md](/docs/tile-icon-brief.md) is the brief a building
  agent hands the sub-agent that draws one. Every `/components` row carries
  `iconImage` (the tile's own icon, or the fallback xbind draws from its
  title: a grey plate with one capital) and `iconOwn`; `GET /tile-icon`
  answers 200 for every tile you can list.
- tiles: **a tile's icon is a file at its root**, `icon.svg` (preferred) or
  `icon.png` (square 256–1024 px, 512 recommended, ≤ 1 MiB) (D368). xbind
  draws the SVG in a WebAssembly sandbox (no fonts; nothing outside the file
  loads) and serves PNGs it encoded itself ([elements.md](/docs/elements.md)
  §Tile icon).
- API: `GET /api/xbin/tile-icon?tile=&size=[&ground=][&v=]` and `GET
  /api/xbin/tile-icon/check?tile=`; `/components` rows gain `iconImage`;
  `/tile-status` gains `icon` ([protocol/tiles.md](/docs/protocol/tiles.md)
  §Tile icons).
- icons: `/tile-icon/check` adds profile, design findings, plate, coverage,
  the nearest neighbours and the fallback; `/tile-status`'s `icon` adds
  `design`. Design findings never refuse an icon. `bx icon` prints them,
  writes `look-16.png` into `--look`, and exits 3 on design findings.
- bx: `bx icon [<tile>] [--out f.png]` says what xbind makes of a tile's
  icon and exits 1 without a usable one.
- builtin tiles: every builtin tile, template (except the starter), scaffold
  tile and example ships an `icon.svg`; `bx builtin updates` offers them.
- agents: a session on a tile without an icon of its own is told so when it
  starts; `AGENTS.md`, the starter, xbin Agent and the workspace agent's
  new-tile briefs say a sub-agent draws the icon.
- agents: the icon rule now says to start with the icon, before building (a
  sub-agent draws while the agent works; without one the agent draws it
  first), so a turn that runs out of steps still leaves a tile with its
  icon; `bx builtin update` brings the new words to a workspace's
  `AGENTS.md`.
- tile icons: the brief a sub-agent draws from says when an icon is finished
  — look at the 16 px picture once, stop after two redraws (on a real model
  the sub-agent had redrawn a clean icon ten times).
- web: `/vendor/bx-tile-icon.js` — `<bx-tile-icon tile size label>` draws a
  tile's icon (a grey square while it loads, your glyph as its child where
  the row has no `iconImage`); `feedTileIcons(rows)` hands it your page's
  listing ([frontend-kit.md](/docs/frontend-kit.md) §A tile's icon). Every
  place the workspace names a tile shows its icon left of the name; `bx
  builtin update` brings the shell's and the scaffold's part.
- agent sessions: **the Agent tab scrolls back to the first message**
  (D371). A session's whole event log is kept on disk as it goes, beside its
  history entry (`<id>.events/`) and under the history's rules; pages older
  than the in-memory ring (`GET /term/sessions/<id>/events?before=`, `GET
  /agent/history/<id>/events?before=`) come from it for whoever may read
  that entry. Pages gain `truncatedBy` (ring, cap, reader, disk) and a gap
  event `{from,to}` where the disk fell behind. The ring counts an event as
  its data + 256 B within 8 MiB (at most 40,000 events), not 5,000 events. A
  slow older page draws a grey loading row and lands without moving the
  view; "Diagnose" sits at the end of the tab's status row.
- Agent tab: a session's kept log holds its first events from the first
  prompt, so its scroll-back after an xbind restart reaches the session's
  start even when the disk is slow (a fast first turn could outrun the log's
  start, and the kept log began later).
- Agent tab: a session's log paged back past what the 64 MiB cap removed
  says why nothing is above (`truncatedBy: "cap"`).
- tile agents: **several waiting requests are one approval** (D372) in the
  Agent tab and the dock — all ticked except a warned one, one Allow under
  the misclick guard, a shared "Always allow", Deny for what was seen. An
  "Always allow" answers every waiting request of the session it covers
  (same kind and title; never a plan approval or an option that raises the
  mode), each logged `permission.resolved` by `"auto"` with the new `rule`;
  `GET /term/sessions/<id>` lists each waiting request's `meta`. xbin Agent
  asks a step's writing calls at once.
- xbin Agent: **"Always allow" covers what it says.** A command is allowed
  only as written (a different one asks again; a command shown clipped or on
  several lines offers no "always"); edits are allowed as "every edit",
  declared with the request (`_meta.permission.rule: "kind"`, honoured for
  edit, delete and move only), so that always also answers the edits waiting
  beside it. A session kept from before asks again for commands.
- agents: a model's tool call written as text is no longer shown as its
  answer: the agent asks the model once to make the call, says so in the
  transcript, and ends the turn in words if it happens twice.
- workspace agent: **several calls at once are one approval** (D378) in the
  dock and on `/xbin/agent` — a line each in xbind's words, all ticked
  except a warned one and one whose body is longer than a line (held until
  you open it), one Allow for exactly what is ticked, a line's own Deny,
  "Always, this exact action" and "Always, every change to ‹tile›" as the
  sheet has them. Calls asked after the conversation read the web join under
  the sheet's warning, each marked.
- delegation: **a standing approval allows what it covers that waits**
  (D378). "Always, this exact action / this tool / every change to this
  tile" allows every waiting request of the same agent it covers — the
  gate's own rule, never a binary body, another agent's or another kind; one
  asked after the conversation read the web only when the decision was made
  on such a request. Each becomes a once-ticket with `under:
  "approval:<id>"`; the approve answer lists `swept`; a request filed under
  an approval that covers it is filed allowed (not one that read the web).
  Log class `decision:covered`
  ([protocol/delegation.md](/docs/protocol/delegation.md)).
- delegation: **taking an approval back takes back what it allowed unused**:
  its tickets are voided (`DELETE /delegate/approvals/<id>` answers `200
  {voided}`, `204` when none; log class `decision:voided`), a ticket never
  outlives an hour approval, the same approval given again keeps its id, and
  a ticket is honoured only while its approval stands (refused with reason
  `voided` otherwise).
- workspace agent: **Diagnose context's Why and Summarise work on its
  conversations** (D365). An analysis's model calls run under the
  conversation's agent session (they were refused, `403 xbin_llm_policy`,
  since v0.3.99), on its model alone; a held session or a switched-off agent
  starts none, in words; a refusal of the LLM connector ends it with the
  connector's reason and to start it again
  ([protocol/trace.md](/docs/protocol/trace.md)).
- workspace agent: its per-call block (This session, Notebook) now ends each
  model request instead of sitting inside its system prompt: within a turn
  every call reads the rest of its prompt from the provider's cache (on the
  first real conversation looked at: about 16,000 fewer uncached tokens a
  call).
- Diagnose context: **the prompt cache is drawn over every call** (D366) —
  the part read from the provider's cache muted under a line, new input in
  full colour above it, a cache miss in caution stripes and a cache break
  where the prompt changed, each with a mark that selects it and its numbers
  in words; the head shows new input and missed tokens; the Request view's
  Tokens and Parts say where the cache ends. New detector `cache-miss`;
  `cache-collapse` now fires on a break only.
- Diagnose context: **the token axis zooms** — Height − + Fit, Shift+wheel,
  Shift+↑/↓, `h`, a drag on the axis; a tall stack pans. On a phone the
  panes' split drags.
- Diagnose context: "Ask why" shows the element it is about (a message, the
  reasoning, a tool call and its result, a part's range), in the form and
  beside the answer; a failed analysis says why once, with Ask again.
- trace: new detector `cache-break-repeat` — a part that broke the prompt
  cache on two or more calls of one conversation, with the tokens sent again
  and their share of the conversation's input (warn from 10%, bad from 30%);
  the synthetic source can plant it by name (`cacheChurn`,
  `EXTRA_SCENARIOS`) (D373).
- trace: the prompt cache's verdicts read a request in the order its
  provider does (`/vendor/trace/model/order.js`: system prompt, tools,
  conversation, whatever the body's order; `attribute()` gains `mask`,
  `order`, `pos`, `cachedCount`), and the provider's count bounds them:
  "could have been cached" is never below cached, and a change the provider
  read past is no break.
- agent trace: an analysis's "used" is final when it ends, the same live and
  in the copy kept with the session
  ([protocol/trace.md](/docs/protocol/trace.md)).
- **Show Pretty** (D364): a button on every block that shows a prompt, a
  tool description, a tool call or raw JSON — the debugger (an open part,
  Prompts, Wire, Response, Attempts, each side of a diff), the Agent tab
  (tool cards, approval sheets, briefs, scheduled prompts), the agent
  template and the workspace agent (system prompt, skills, class addenda,
  goals, tasks, MCP Test). It opens a pop-up that lays the value out for
  reading: strings as rendered markdown, JSON inside a string unpacked,
  messages by role, tool parameters as a table; Pretty/Raw, copy.
- security: in agent and model text, a markdown link whose scheme hid a tab
  or newline (`<java⇥script:…>`) is no longer live, and a link is live only
  with no scheme or on `http`, `https` or `mailto` — a `tel:`, `file:` or
  app-scheme link is now drawn as its text.
- security: someone viewing as a person no longer reads the history of a
  session whose home was kept encrypted for that person (403, as a live one
  already was).
- tiles: a restore of a deleted tile no longer fails with "its place is
  taken", and a partitioned tile no longer comes back held invalid, when
  provisioning or a rescan ran beside its delete or restore; a boot after an
  interrupted delete no longer changes a partitioned tile's mode. (A tile's
  backup still restores, with its file-backed data, into a workspace where
  the tile doesn't exist.)
- git imports: a failed attach is fully taken back before it shows as
  failed, so attaching again at once is safe.
- workspace agent: ending a coding-agent session it opened always says so
  ("this agent"), even when the session is already gone by the time the
  answer is written (the label read the session after its teardown and said
  "person"; the permission was never wrong).
- agent sessions: a session ended while xbin Agent's program is still being
  built goes at once (it waited for the build, then 5 s); a session whose
  process ended before its coding agent was started goes at once instead of
  after 5 s, and its last status (`why`) now quotes what the process wrote
  (D370).
- automations: a job's time limit now ends a coding agent that takes no
  cancel at all (the cancel went first and the wait for the kill started
  only once it returned).
- agent template: cancelling a subagent answers once it has stopped, so
  writing to the path it held works right away; a hosted conversation whose
  audience changes quickly is no longer paused again for a member who has
  already left; a coding agent's question that arrives during a backend
  handoff no longer ends its turn with "send it again"; Compact no longer
  answers "queued" for a compaction that has already happened; a live trace
  read includes the turn's last call.
- agent template: `bash_kill` no longer says a command it has just killed is
  still running on a busy machine (it waits for the killed command's end);
  cancelling a task right after creating it cancels its conversation instead
  of leaving it idle.
- agent template: a coding agent's subagent call whose parent card is
  further back is marked ↳ as soon as it shows, not only once it has
  finished (the card was drawn unmarked, then shifted when its result
  arrived).
- agent template: the scope panel keeps the keyboard focus where you put it;
  a background redraw no longer pulls it back to the row you last clicked,
  so Space ticks the row you see.
- turn hold: a save made as a coding agent's turn ends now reloads and
  rebuilds its tile once even when another tile is saved at the same moment
  (it happened twice); the admin console's "last change" is each tile's own
  time.
- welcome: the showcase keeps its tempo on a busy machine — each scene lasts
  what "Start the N-second showcase" counts, the typing at its composed
  speed.
- welcome: with reduced motion the showcase's stills don't move — no message
  fades in, no row slides in, no menu pops on Next (a jump to a step lands
  in place too).
- core elements: a tile's agent note no longer reads the session list again
  when a status says what it already knows
  ([elements.md](/docs/elements.md)).
- sandboxcontract: `Caller.Gone` counts a killed process its sandbox's init
  hasn't reaped yet as gone, so a manager whose sandboxes reap late, or
  never, no longer fails `run/timeout` and `execs/signal-delete`.
- proxy: every 5xx xbind answers itself for a tile's backend is logged with
  its cause (a failed build, a start that never became healthy, a partition
  stopped while starting, a transport error) and whether the backend's
  generation had been replaced.
- iOS app: every place the app names a tile shows its icon (D369) — Home's
  rows, card bars (a switched-off card's dimmed), a tile's bar, the
  switcher, the inbox's headings — square, never tinted, a grey square while
  it loads.
- iOS app: several waiting requests of a tile agent's session are one
  approval (D372), in the web's words; a request a rule answered reads
  "allowed by your ‘Always allow’ for ‘…’".
- iOS app: several tile calls your workspace agent waits on are one approval
  from the dock's Review… — Allow N, a line's own Deny, "Always" for this
  exact action or every change to a tile, a long body held until opened
  (D378); requests a standing approval allowed say so, and What my agent did
  shows the covered and voided ones.
- iOS app: an agent session scrolls back to its first message (D371); the
  top line says why nothing is above it (ring, cap, reader, disk); the
  loading row is grey.
- iOS app: Diagnose context's Why? shows the message it is about and says a
  failure once with Ask again; the head shows new input and missed tokens
  (D365, D366).
- iOS app: a screen a tile's native view pushes inside the agent sheet keeps
  its tree, so its buttons act — "Why?" on a workspace agent's answer now
  asks and shows the answer (the Ask tap did nothing).
- iOS app: links in agent text are live only on http, https and mailto
  (D364).
- iOS app, web reference renderer: an approval's settled line is two
  separate elements instead of one line with a "·".
- chat kit: revision 9 — `/vendor/chat/pretty.js` (`openPretty`,
  `prettyButton`) and `pretty-model.js`; a tile's page may open it
  ([frontend-kit.md](/docs/frontend-kit.md) §Show Pretty). A card's first
  row is now `.bxc-metarow` holding `.bxc-meta`.
- chat kit: revision 10 — `/vendor/chat/permgroup.js`, `permGroupView`,
  `ChatCtx.permGroup/where/mayAllow/settledAt`, a perm block's `byRule`;
  `agent-armed.js` `guardCtx`.
- chat kit: revision 10 also carries a group line's `hold` (why it can't be
  allowed yet).
- trace kit: revision 4 — `/vendor/trace/model/cache.js` (the cache ledger),
  `CACHE_WORDS`, the `cache` event ([frontend-kit.md](/docs/frontend-kit.md)
  §The prompt cache).
- maintainers: a release builds both architectures at once, packs and
  uploads each bundle as soon as it is ready to a draft release, and
  publishes it after the manifest: an installer never sees a manifest
  without its bundles. `deploy/publish-release.sh --build-only` rehearses a
  release; `XBIN_BUILDX_BUILDER` builds the base image with a cache that
  outlives the builder ([maintenance.md](/docs/maintenance.md)).
- maintainers: `make prepush` runs the whole pre-push set as a graph — every
  step once, scheduled by what it needs (quiet, its own core pair, the whole
  machine, a build) — in 13–15 minutes instead of about 56
  ([maintenance.md](/docs/maintenance.md) §Before a push) (D377).

## 2026-12-18

- coding agents: **switch the sign-in of an open session** (D361). The
  Agent tab's sign-in line is a menu — your other saved sign-ins for that
  coding agent (with plan and usage), its own login in your home, the
  workspace's models. The session restarts in place on what you chose and
  its conversation resumes where the coding agent can reopen it; your
  default and your other sessions are untouched. A refused or expired
  sign-in is shown and can't be chosen; on a tile that isn't only yours
  the trust card asks first; while a turn runs the switch waits for it to
  end (Switch now stops it, after saying what is lost).
- API: `POST /term/sessions/<id>/restart {signin}` also takes `"home"` and
  `"connector"`; `GET /agent/signins?session=<id>` answers `switch` — what
  that session may switch to, and why not. Both are its person's own,
  checked before anything else. A restart naming a refused sign-in is now
  `409` ([protocol/signins.md](/docs/protocol/signins.md),
  [protocol/agents.md](/docs/protocol/agents.md)).
- agent template: a conversation's Account switch marks the one in use,
  shows what can't be picked and why, asks its gate at the switch and
  removes the old key at once (API.md).
- xbin app (iOS): **the app switches an open session's sign-in too**
  (D361). On your own running session the agent screen's sign-in line is
  the Agent tab's menu — your saved sign-ins for that coding agent with
  plan and usage, its own login in this home, the workspace's models; the
  one in use ticked, one that can't be chosen greyed with why. A switch
  that starts a new conversation asks first; while a turn runs it waits
  for the turn's end on that screen (Cancel, Switch now); a sign-in that
  waits for your trust says it is answered on the web and opens the
  session there.
- workspace agent: **it makes and arranges screens and phone screens**
  (D362). It sees your own screens now, with their arrangement, and
  proposes a new screen, a new arrangement, or a name, icon or mode as
  lines of a plan (`screen.new`, `screen.layout`, `screen.set`): a line on
  your own screens starts ticked — one click — and xbin applies it, so a
  page you have open shows it; a line on an organisation's screen or the
  workspace default is warned and starts unticked. On a Tiled screen and a
  phone screen it arranges (what is beside what, how large); on a
  Document, Fixed or Canvas screen it adds and removes tiles and the mode
  places them. Tiles it may not see stay where they are and are never
  named to it. "Let my agent see and arrange my screens" in its
  Preferences turns it off for your own screens. A page or app from before
  this shows such a line but can't tick it.
- xbin app (iOS): the plan review knows the screen lines (D362) — their
  tags, an arrangement's before and after as an outline, a note xbind
  writes without a tag reads NOTE (the web's too: it read WARNING), "Changed
  a screen as you" in What my agent did; Preferences gains "Let my agent
  see and arrange my screens"; a phone screen a plan made shows on Home once
  the layout reloads, wherever the Apply was made. The app sends
  `X-Prefs-Writer` on its layout reads (D363).
- shell (`bx builtin update`): after your own Apply the shell shows the
  screen the plan made or arranged, and a tile a screen line places is no
  longer also opened on the screen you were on; the shell and the mobile
  editor send `X-Prefs-Writer` on their layout reads, so your own edits
  after an Apply always stand (D363). `bx-agent-created` gains `screens`.
- API: xbind now writes a person's own `layout` pref when they approve a
  line on one of their screens, and mends a save of it made by a client
  that had not read the layout since (D363): what a client must know is in
  [protocol/workspace.md](/docs/protocol/workspace.md) §Screens a plan
  writes — above all, send `X-Prefs-Writer` on the layout's read as on its
  write. `/delegate/map` lists a person's own screens too, each screen with
  its `ref`, mode, tiles, arrangement and a count of tiles left out; a
  workspace agent's `GET /screens` no longer carries a Tiled tree's hidden
  leaves or a screen's text blocks
  ([protocol/delegation.md](/docs/protocol/delegation.md) §Screens).

## 2026-12-16

- agent sessions: **a security fix: an admin's events socket carried the
  live events of other people's agent sessions that the sessions' own
  routes refuse them** — the transcript, tool output and patches of a
  session that has its person's real home or a home in their encrypted
  volume (where homes are encrypted, every session of theirs). `session` events of such a
  session now reach its person alone, as those of a session on a saved
  sign-in already did; one rule decides both the admin's pass into a
  session and who follows its events. `term` events (a session exists, its
  status) are unchanged ([protocol/events.md](/docs/protocol/events.md)).
- agent sessions: **xbin Agent** (`xbin`), xbin's own coding agent — the
  agent template's engine started as a tile's coding agent — is the fifth
  coding agent and **the default wherever a model is connected** (D342).
  It works on the tile's files and commands directly, like the other
  four, on the workspace's LLM connector only (no sign-in of any kind), in
  `auto` (Work without asking) inside a sandbox and `ask` (Ask before
  changes) without isolation; its version is xbind's. Its program is the
  release's own build, bound read-only at `/opt/xbin/bin/xbin-agent` in
  every agent sandbox, a tile pinned to an older base image included —
  nothing was added to the base image. Where no model is connected it is
  listed as unavailable with the reason, and the default is what it was.
  A coding agent a person saved as their default still wins
  ([harnesses.md](/docs/harnesses.md), [protocol/agents.md](/docs/protocol/agents.md)).
- `GET /agent/providers`: new `default` on the row a start that names no
  coding agent opens on (clients take it instead of computing a pick);
  `hostProgram` and `connectorOnly` on xbin Agent's row; its `unavailable`
  also without `?cwd=`, as one sentence with what an admin does.
- `POST /term/sessions`: `provider` is optional; absent, xbind starts the
  default. xbin Agent is refused with 409 where it is unavailable, and for
  `llm: "own"`.
- `bx agent run`: without `--provider` or `XBIN_AGENT_PROVIDER`, the
  default — xbin Agent where it can run (was `claude`).
- `GET /agent/harnesses`: the first row is xbin Agent with `partOf: "xbin"`
  (`active.source: "xbind"`); update and use answer 409. Settings, Coding
  agents shows it as "Part of xbin" and "Workspace models".
- agents policy: a harness list stored before a coding agent existed
  allows it — xbin Agent is shown in existing workspaces without anyone's
  earlier choices changing; an empty list stays empty. The record of which
  coding agents the stored lists know, and the workspace's sub-agents
  switch, are kept in `data/agents-policy.json`, beside `users.json`
  (which an older xbind rewrites whole), so a downgrade and upgrade keep
  an admin's "off" and a list that leaves xbin Agent out; unreadable,
  sub-agents are off and no coding agent is added to a stored list
  ([compat.md](/docs/compat.md)). Agent preferences: `credentials: "own"`
  is refused for xbin Agent.
- agents: **every coding agent session gets one MCP server from xbind**,
  `xbin` (`bx __agent-mcp`), named in its `session/new` and `session/load`
  for every provider (D343). It works in every network scope, `none`
  included, with no token, and its tools act as the session with exactly
  the rights of `bx` in its terminal: `xbin_docs` (xbind's docs listed,
  read and searched), `tile_status`, `tile_build`, `tile_logs`,
  `tile_deploy` and `tile_deployment` — the tile's state and logs, a build
  now, deploys, promotions, rollbacks and deployments
  ([agent-tools.md](/docs/agent-tools.md); worked sequences in
  [tile-deployments.md](/docs/tile-deployments.md#for-coding-agents);
  frames in [protocol/agents.md](/docs/protocol/agents.md), "The door").
  A tool moves code onto the primary, removes a deployment or resets its
  data only with `person_asked: true` (the person asked for it in this
  conversation), as `bx` does only with `--yes`. The tools answer within
  45 s (`wait_seconds` up to 600): an operation still running says so, and
  the same call again joins it. A session without the tile API gets
  `tile_status` and `tile_build` for its own tile.
- agents: Gemini CLI sessions start with `GEMINI_CLI_TRUST_WORKSPACE=true`,
  because it starts no MCP server in a folder it doesn't trust. It now
  also reads the tile's `.gemini/` settings, `GEMINI.md`, hooks and
  skills, and takes the mode it is given (untrusted, it refused every mode
  but `default`).
- agent host: an `_xbin/*` request from an agent is answered "method not
  found" (still never passed on), and an agent request whose id starts
  `_xbin/` is refused.
- agents: **while a coding agent works on a tile, its saves wait** (D344).
  From the moment a session takes a prompt until its turn ends or it
  stops to ask its person — people's own saves in that time too — a save
  neither reloads frames nor rebuilds the backend; frames reload and the
  backend rebuilds once, at the end of the turn, with today's `reload` and
  `build-*` events. A tile whose live reload a person paused is untouched
  ([compat.md](/docs/compat.md), "Held while an agent works").
- api: `GET /api/xbin/tile-build?tile=` returns a tile's hold; `POST`
  builds and reloads now, waits, and returns the result (ok, phase, error,
  first log lines, generation, duration), judged as reload now is.
  `/tile-status` gains `hold`; new event `hold`
  ([protocol/runtime.md](/docs/protocol/runtime.md), "Build now and the
  turn hold"). A holding agent session's own call to its tile builds what
  it saved first; the answer carries `X-XBin-Build`, and
  `X-XBin-Build-Error` after a failed build.
- bx: new `bx build [<tile>] [--json]`; `bx settings` knows
  `agent-turn-hold` and `agent-jobs`; `bx agent jobs
  list|add|show|on|off|run|remove`.
- settings: workspace settings `agentTurnHold` and `agentJobs`, both on by
  default, in `/workspace-settings`, Settings › Workspace › Coding agents
  and `bx settings`. `agentTurnHold` off restores a build on every save.
- shell: the tile window's status bar shows "Reload held" with the count
  of changed files and Reload now while saves wait (`/vendor/frame-hold.js`).
- agent sessions: **xbin Agent can start sub-agents** (D345) — the door's
  `agent_spawn`, `agent_message`, `agent_status`, `agent_cancel`, for a
  person who switches it on (Settings, Coding agents; off by default).
  Sub-agents are sessions of their own on the same tile, opened as the
  session's own `bx agent run` would, never wider; their results come back
  once (as a waiting call's answer, or as a message marked
  `from: "subagent"`), and their questions go to the person
  ([agent-tools.md](/docs/agent-tools.md#sub-agents-agent_spawn-agent_message-agent_status-agent_cancel)).
- sign-ins: a sub-agent carries your saved sign-in only when you chose
  "My sign-in" for its coding agent, opened xbin Agent yourself, and the
  sign-in rule allows it on that tile; otherwise it runs on the
  workspace's models, or doesn't start and says why. What it says is
  scrubbed of the credential before xbin Agent reads it (a guard against
  accidents, not a boundary)
  ([agent-signins.md](/docs/agent-signins.md#sub-agents-of-xbin-agent)).
- agent preferences: `subagents: {on, harness?, use}`; agents policy:
  `subagents: "on" | "off"` (workspace, allowed by default). Session
  directory and history: rows and entries gain `parent` and `job`; agent
  events gain `subagent`; `message.delta` gains
  `from: "subagent" | "parent" | "schedule"` and `child`.
- agents: **scheduled jobs** (D346). A prompt xbin Agent runs on a tile on
  a schedule (5-field cron or `@every`, at least 15 minutes apart), as a
  new session of yours with nobody connected: on the workspace's models,
  in its work-without-asking mode, never with a saved sign-in. At every
  run xbind checks your account, your terminal level on the tile, the tile
  and the model; a check that fails skips the run and says why, and three
  skips in a row switch the job off and tell you once. A run's summary and
  outcome stay on the job, its transcript in history, and you get one
  notification. Its changes build when its turn ends, like any agent
  turn's: bind a job to a deployment such as `dev` to keep it off what
  people use. 8 jobs a person per tile, one run of a job at a time, 4 runs
  at once in the workspace. The tile window's **Scheduled** tool,
  Settings › Coding agents, `bx agent jobs`, `/api/xbin/agent/jobs…` and
  the `agent-jobs` event ([agent-jobs.md](/docs/agent-jobs.md),
  [protocol/agent-jobs.md](/docs/protocol/agent-jobs.md)). xbin Agent
  only proposes one (`schedule_propose`, `schedule_list`,
  `schedule_remove`): a proposal runs nothing and shows as a card with
  **Enable**, which only you can press, in your own session.
- llm: on an upstream with chat completions only, a Responses call's tool
  namespaces are translated too — each tool in one is offered as a
  function `<namespace>__<tool>` (`mcp__xbin__xbin_docs`; hashed when that
  name is taken or over 64 characters) and the model's call comes back as
  the namespace's call; the namespaces' descriptions go once into a system
  message. Codex sessions on such an upstream now reach xbind's own tools,
  their MCP servers' tools and Codex's own sub-agent and goal tools —
  before, every namespace was dropped
  ([llm.md](/docs/llm.md), "Responses on a chat-only upstream").
- **Copy as Markdown on every message** (chat kit revision 7). The tile's
  Agent tab, the agent template and the workspace agent's page show one
  small button by every message — yours and the agent's, in sub-agents'
  and past sessions' transcripts too. It puts the message's markdown
  source on the clipboard as plain text alone, so a paste anywhere, a rich
  editor too, is the markdown as written. An agent message a tool call
  split is copied whole; a message still streaming copies what has
  arrived. The agent template's answer Copy used to write its rendering as
  HTML beside the text (D199); it now writes the text alone. Ctrl/⌘+C on a
  selection is unchanged. For builders: `/vendor/chat/copy.js`, `views.js`
  `copyView`, `ChatCtx.markdownOf` and `copyText`; the kit no longer calls
  `ChatCtx.copyMessage`; `xbin.copy({text})` without `html` writes
  text/plain alone; the workspace agent's dock answers its page's
  `xbin.copy`.
- Agent tab: **what you typed and did not send is kept.** The words in a
  tile agent's message box are kept in the browser per session
  (`/vendor/agent-draft.js`): another screen and back, a reload or a
  restart of the browser no longer lose them (the shell unmounts the
  windows of a screen that is not shown, and the box went with them).
  Text only; files staged for a message are not kept.
- Agent tab: xbin's informational lines at the top of a session (who
  serves its model calls, the saved sign-in it uses, why the connector
  doesn't serve it) have a × ("Don't show this again"): it hides the line
  in that session and every later one that says the same words, on all
  your devices; Settings, Notifications counts them and Show dismissed
  brings them back. A line that asks something or says something went
  wrong never gets one. `notice` events gain `info`; the chat kit gains
  `ChatCtx.noticeDismiss`; the `dismissed` pref gains the kind `notices`
  ([compat.md](/docs/compat.md), "Hidden agent notices").
- chat kit: an agent card says `needs` and wears the needs-you mark while
  it waits for its person, and shows `peek` folded
  ([frontend-kit.md](/docs/frontend-kit.md)). Agent tab: an unnamed agent
  tab shows its coding agent's name; a sub-agent's tab sits after its
  parent's, with "needs you" on both.
- agent template: `XBIN_AGENT_MODE=tile` runs the engine as a tile's
  coding agent speaking ACP on stdio (load with replay, prompt, cancel,
  steering, modes `auto`/`ask`, options `model`/`effort`); its coding
  tools work in the tile's sandbox directly with no sandbox manager,
  results are capped at 2,000 lines or 50 KiB with the whole of a cut
  result in a file it names, and its sessions are kept in
  `~/.local/state/xbin-agent/`. A session's MCP servers come from its ACP
  client, stdio ones included; nowhere else can a stdio server be named or
  started.
- agent template: `edit` and `file_edit`, when the exact text isn't in the
  file, match with the file's CRLF read as LF, then typographic quotes,
  dashes and spaces read as plain ones, then trailing whitespace ignored
  (a loose match must be unique too, and the answer says how it matched);
  a miss shows the closest lines or says the edit looks already applied.
  An MCP tool result marked `isError` now reaches the model as a failed
  tool, and `tools/list` follows `nextCursor` — for every MCP server.
- llm: a model configured by a name the provider lists only as an alias
  (`deepseek/deepseek-v4.1-flash`, listed as `…-1214` with `aliases`) now
  takes that model's context window: xbin Agent and the workspace agent no
  longer fall back to an assumed budget on such a model
  ([llm.md](/docs/llm.md)).
- xbin Agent: after you stop a turn, your next message tells the agent
  the turn was stopped (and that background jobs it started still run),
  so it doesn't carry the stopped work on; a model whose window xbind's
  list leaves out gets it from the connector's own list instead of an
  assumed budget for the whole session.
- notifications: **every notification a person gets is now also a row in
  their notification inbox** (D347), kept by xbind and shared by all their
  devices: read anywhere is read everywhere, with dismiss, restore and 30
  days of history. `GET /api/xbin/notifications` (inbox and history views,
  filters, `?since=` for an app's sweep), `/notifications/counts`,
  `POST /notifications/read|dismiss|restore`, `/notifications/{id}/read`,
  `GET|PUT /notifications/prefs`, and the `notifications` event to the
  person's own sockets; `inbox/1` in `GET /devices/push` and `GET /whoami`
  `features` ([protocol/notifications.md](/docs/protocol/notifications.md)).
- notify: `POST /api/xbin/notify` takes optional `level` (quiet | normal |
  important), `group {key, title}`, `expires` and `needs`, and its answer
  gains `id`, `level` and `limited`; new `POST /api/xbin/notify/resolve`
  (a tile says its notification was seen at the source or no longer
  stands). Rows are budgeted per tile and person: over a budget the row is
  stored a level lower, never lost. Without the new fields a notification
  is pushed exactly as before. sdk: `UserNotification` gains `Level`,
  `Group`, `GroupTitle`, `Expires`, `Needs`; new `NotifyUserResult`,
  `ResolveNotification`, `ErrNotificationsUnsupported`.
- push: a muted tile is a tile capped quiet — its notifications are kept
  in the person's inbox as quiet rows and still not pushed (they now count
  against the tile's 120-an-hour `/notify` limit); the sealed payload
  gains `id`, `level`, `group` and `badge` after today's fields (older
  apps ignore them).
- agent template: **`notify_user {title, body?, level?, key?}`** (D347) —
  the model tells the person a conversation belongs to something on
  purpose, at `quiet`, `normal` or `important`. It reaches only that
  person (a task's person, an automation's owner) and opens the
  conversation (a coordinator's: its project); the model chooses neither.
  Offered at every top-level run except chat channels, triggers answering
  into a chat, hosted conversations, tile mode and the workspace agent.
  Its own budgets (3 a turn; 6 an hour per conversation or automation;
  important 2 an hour and 6 a day per person) keep a call quiet past them
  (an important one normal), and the answer says why with the numbers.
  Runs of schedules, watchers and triggers are told in their prompt how to
  tell the person; a check whose condition is not met notifies nobody
  (API.md, "Telling a person"). Its card says what was sent, to whom and
  at what level (web and native view).
- agent template: its automatic notifications carry inbox levels and
  groups — a question, approval, grant or sign-in is `important` and waits
  in the inbox until answered; "every task is finished" is `quiet` and no
  longer pushed — and they are taken back: reading the conversation reads
  them on every device, answering resolves them
  (`xbin.ResolveNotification`).
- agent template: `xbin_call` no longer reaches xbind's `POST /notify`,
  `/notify/resolve` or a write to `/tile-report` (a model would choose
  whom to tell, past the budgets): use `notify_user`. Reading
  `GET /tile-report` is unchanged.
- agent sessions: **`notify_user` for every coding agent** (D343, D347) —
  xbind's tools gain it for every tile agent session that holds the tile
  API (all five agents, sub-agents, scheduled runs): the session's own
  `POST /notify`, to its own person, opening the session
  (`agent/<session>`), with budgets of its own (3 in ten minutes and 6 an
  hour per session; important 2 an hour per session and 6 a day per
  person) ([agent-tools.md](/docs/agent-tools.md#notify_user)).
- agent jobs: a job's `notify` is `always` (every run's end) or `failures`
  (a failed, stopped or waiting run, and what its agent tells its person
  with `notify_user`). New jobs default to `failures`; existing jobs keep
  `always`. `POST`/`PATCH /agent/jobs` take it; `bx agent jobs add
  --notify`, `bx agent jobs notify <id> always|failures`; "Notify me" in
  the job view.
- shell: a link may name one of the viewer's scheduled jobs,
  `?tile=<tile>&job=<id>`: it opens the tile's window on Scheduled with
  that job open (where an `agent-jobs/<id>` notification lands);
  `<bx-frame>` `open({job})`.
- web shell: **the notification inbox** (D347) — a bell in the top bar
  (`shell/shell-inbox.js`, xbind's `/vendor/bx-inbox.js`) counts a
  person's unread notifications and wears the needs-you mark while one
  that waits is unread. Its panel lists them by source and place (Needs
  you first), opens a row on its place — a tile at its fragment, an agent
  session, the workspace agent's dock, a tile's Scheduled tab — and reads
  it everywhere; dismisses one, a place, a source or what is shown (with
  Undo); filters; 30 days of History with Restore
  ([elements.md](/docs/elements.md), "The notification inbox"). A shell
  from before the chip has it as a page, `GET /xbin/inbox`
  ([protocol/core.md](/docs/protocol/core.md)); `bx builtin update` brings
  the chip.
- web shell: popups by level — a normal notification pops up briefly
  unless the person is at its source, an important one stays until opened,
  read or dismissed anywhere (three at most, then "N more in your inbox"),
  a quiet one raises nothing; reading it in another tab or on the phone
  closes it. `xbin.notify` toasts are unchanged.
- web inbox: a notification opens its exact place — the workspace agent's
  dock on the conversation it is about (`xbin/agent#c=<id>`;
  `/xbin/agent#c=<id>` too), a tile's Scheduled tab on the job (its row in
  view, the keyboard on it), the partitions page at the tile it is about
  (`/xbin/partitions#tile=<path>`). The workspace agent's page shows the
  conversation xbin's chrome names (`xbin:agent-conversation {id}`, chrome
  → page), re-reading its list for one begun since and saying so in the
  switcher when it is gone; the native view takes `#c=<id>` and the same
  message ([protocol/notifications.md](/docs/protocol/notifications.md),
  "Opening a row").
- web shell: under 480 px the top bar draws xbin's mark alone (no
  wordmark, no workspace title) and settings, docs and sign out as glyphs:
  nothing clips at 320–430 px.
- old shells: a shell without the inbox's bell shows one alert naming
  `/xbin/inbox` while something important or waiting is unread (`GET
  /alerts` kind `inbox-page`, `POST /api/xbin/notifications/page/dismiss`);
  its Dismiss, or opening `/xbin/inbox`, ends it for good; a current shell
  leaves it out ([compat.md](/docs/compat.md), "The notification inbox").
- settings window: fixed — a row a section draws after the filter matched
  is filtered as it is drawn (it could show for one frame).
- settings window: Notifications gains xbind's rows — each source's cap
  (All, Up to normal, Quiet, Off), Unmute for a tile muted on the phone,
  quiet hours (stored; nothing follows them yet) — above the shell's
  Dismissed row; a registry section may `joins` the host's section of the
  same id. The Agent tab, the workspace agent's dock, a tile's Scheduled
  tab and `/xbin/partitions` mark the notifications of what they show read.
- xbin app (iOS): **the notification inbox on the phone** (D347), where
  the workspace lists `inbox/1`. A notification is drawn by its level
  (important is time-sensitive, quiet is delivered silently, never
  critical), threaded per tile and conversation, with the tile and
  workspace as its subtitle. A tap opens its place — an agent template
  conversation natively, an agent session, the workspace agent's request,
  a tile, a scheduled job, the inbox — and marks its row read on every
  device. Notifications read, dismissed, resolved or expired elsewhere
  leave the phone at the next activation, on background refresh or on a
  `notifications` event. The app badge counts unread notifications and
  what needs you, each once. A banner is held back only at the very
  conversation, session or job in view. Needs you gains a Notifications
  section (by source and group, swipe to dismiss, Mark all read, History
  with Restore), and Settings › Notifications › Sources and quiet hours
  sets the caps shared with the web; a muted tile is Quiet and All unmutes
  it. Against an older xbind the app is unchanged. The app also registers
  the push kind `inbox` (`inbox.clear`; native/spec/push.md §4.1).
- push: **a notification read, dismissed or resolved elsewhere leaves the
  phone without the app being opened** (D347) — xbind sends `inbox.clear`,
  a background push naming the rows that left unread (read or dismissed on
  the web or another device, read or resolved at their source, expired),
  with the badge after the change, to each registration whose kinds list
  `inbox` — never to the device that made the change — where the relay
  lists background pushes: at most one every 30 s per device, with up to
  24 rows; one bulk "Mark all read" is one push. Best-effort (iOS rations
  background pushes): the app's sweep remains the mechanism
  ([protocol/notifications.md](/docs/protocol/notifications.md), "The push
  payload").
- screens: **mobile screens** (D348) — an org screen may be a mobile
  screen (`PUT /screens/org {mode:"mobile"}`), the xbin app's own list;
  `GET /screens` returns these in `orgMobile`, never in `org`; a web
  screen never becomes a mobile one. A person's are screens of the layout
  pref with `mode:"mobile"`, `parked:true`, each tile's placement in
  `tiles[].mobile`, filed as `#mobile:<id>`; the shell keeps them aside
  and writes them back
  ([protocol/workspace.md](/docs/protocol/workspace.md), "Mobile screens").
  Every screen may carry an `icon`, one emoji.
- manifest: new `"mobile"` key (a card entry, the card's size and range,
  inner screens, pack files; [native.md](/docs/native.md), "Mobile
  screens"); never a manifest error, `/components` lists its usable part
  as `mobile`. The runtime document passes a tile's card entry to `boot()`;
  a tile without one is unchanged.
- shell: **mobile screens are built on the web** (D348) — the sidebar's
  Mobile screens group lists yours and your organisations', each with its
  emoji, and opens one in an editor that draws the phone's grid as the app
  will: each card is the app's title bar over the tile's own live card, or
  its status line. Drag to reorder, resize by corners that snap within the
  tile's `mobile.card` range, keys for every action, an iPad width. Layout
  ▸ Mobile copy makes a new mobile screen from a web screen's tiles in
  reading order; the web screen is untouched
  ([elements.md](/docs/elements.md), "The mobile screen editor"). Every
  screen may carry one emoji: Emoji… in a tab's menu; the tabs and the
  sidebar show it. `bx builtin update` brings the group, the editor,
  Mobile copy and the emoji to an existing shell; `GET
  /xbin/mobile[#<screen>]` is the same editor as xbind's own page, for any
  shell. The shell's prefs bucket gains `mobileDrafts` (a person's unsaved
  drafts of org mobile screens).
- native: the preview's `&card=<span>x<rows>[&width=<pt>]` draws a widget
  as a mobile screen's card body at the app's grid size and posts
  `xbn:card` to a framing parent; the grid is one module,
  `/vendor/xb/card-grid.js` ([native.md](/docs/native.md), "The grid and
  the card"). Fixed: under `--tile-assets=origins` a browser opening
  `/c/<tile>/?native=1` was served on the workspace's origin, where its
  modules could not load; it is sent to the tile's own origin, as the
  tile's `index.html` is (the app and `bx` are unchanged). A `<bx-menu>`
  whose first line is a find box opens with the cursor in it.
- native: **packs** (D349) — `GET /c/<tile>/?native=pack`, files by
  `?h=<sha256>` (tile and `/vendor/`), `GET /api/xbin/native/packs?tiles=`,
  an `X-XBin-Native-Pack` header on runtime documents, `/components`
  `native.pack`, `whoami` `native:{runtime, packs, card}`
  ([native.md](/docs/native.md), "Packs"). `POST /api/xbin/tile-changed
  {keys?}` and the `tile-changed` event; sdk: `xbin.TileChanged`,
  `xbin.JSONETag`. `bx lint --native` learns the `"mobile"` key and
  reports the pack.
- shell: **a switched-off tile leaves the workspace's listings** (D351) —
  a disabled tile leaves every screen, the sidebar (behind *show hidden*)
  and *Open tile*, for everyone; a screen keeps its place, so enabling
  brings the card back where it was; its terminals and agent sessions keep
  working. Hidden tiles do the same, and the tile menu offers Disable
  alone. A page or frame load of a disabled or hidden tile is xbind's own
  page saying so and who enables it (409, `X-XBin-Lifecycle`); its other
  files are served as before. Existing workspaces get the listing change
  with `bx builtin update`; the page reaches every shell at once
  ([compat.md](/docs/compat.md)). The tile popover's lifecycle section
  works for the tile's managers, not only workspace admins, and the admin
  console asks before it disables or hides a tile.
- tiles: **deleting a tile** (D351) — `GET /tiles/delete-preview`,
  `POST /tiles/delete`, `GET /tiles/deleted`, `GET /tiles/deleted/{id}`,
  `POST /tiles/deleted/{id}/restore`: a tile manager's own act in their
  own session, with the path typed; no archive needed. The tile stops,
  what was bound to or from it is unbound and recorded, and everything of
  it is held aside in `data/deleted/` until its wipe; the path is free at
  once and a new tile there inherits nothing; a restore puts it back in
  place and offers the bindings and grants to re-apply
  ([protocol/tiles.md](/docs/protocol/tiles.md), "Deleting a tile").
  `GET /backups` leaves out a deleted tile's versions (`hidden`); `POST
  /restore` of a deleted tile's path with no tile there is 409. Event
  `deleted-tiles` (admins); alerts kind `tile-delete`.
- shell: **a tile's menu has Admin ▸ Delete…** for its managers (D351).
  xbind's dialog shows what the delete does — or why this tile cannot be
  deleted — before anything is typed: what stops, every binding and grant
  unbound both ways by name, what is held until the wipe's date, people's
  data, what is never held. It asks for the path typed; the red button is
  never focused and never answers Enter. A workspace admin may tick "Wipe
  now instead of in 7 days", with the path typed a second time.
  Afterwards the card leaves every screen, its place kept, and a notice
  offers **Undo** (a restore in place, with the bindings and grants
  re-applied) for as long as the record stands.
- admin console: **runtime → deleted tiles** (D351) — every held tile
  with its wipe's date, countdown and state; Restore, with the unbound
  bindings and grants ticked to re-apply in one click; Download… the
  recovery archive, with an optional password (Generate, shown once, never
  kept by xbin) or a GPG key where offered; Postpone…; Wipe now…. Live
  through `deleted-tiles`, which also reaches the console's frame when an
  admin drives it; `#deleted=<id>` opens one record. The components
  list's lifecycle filter and "switched off" count find the tiles the
  shell no longer lists.
- partitions: Your partitions lists deleted tiles that hold your data,
  each with **Download my data** until its wipe (D351).
- bx: `bx tile delete <tile> [--wipe-now] [--yes <tile>] [--dry-run]
  [--json]` shows the preview, then asks for the path typed (exit 4 with
  no terminal and no `--yes`); `bx tile deleted`, `restore <id|tile>`
  (re-applies bindings and grants; `--no-rebind`), `wipe`, `postpone
  --days N`, `archive [-o] [--password-file|--generate-password]
  [--gpg-key-file] [--mine]` — never a password on a command line — and
  `bx tile disable|enable`. A route an older xbind lacks exits 6 with
  "does not offer … yet" ([bx.md](/docs/bx.md), "Deleting a tile").
- mobile screens, notifications: the mobile screen editor's picker leaves
  out switched-off tiles; a card whose tile was switched off after it was
  placed is drawn as switched off in its place, never a frame, and a tile
  no longer in the workspace says so. An inbox row whose tile is switched
  off or deleted stays listed and readable, marked, and says what happened
  instead of opening a missing page (D351).
- tiles: **deleted tiles are wiped** (D352) — 7 days after the delete; at
  once when a workspace admin asks (`POST
  /api/xbin/tiles/deleted/{id}/wipe`, with the path typed, or `wipe:
  "now"` at the delete, which now begins the wipe); later when an admin
  postpones it (`…/postpone {days: 1..30}`). **Keys first** — the tile's
  backup keys tombstoned and dropped at the archiver by key (its archived
  backups become unreadable), each encrypted volume's `gocryptfs.conf`,
  the vault-sealed files — then the held data is overwritten where that
  means something (ext4 or xfs on a local spinning disk; elsewhere the
  record says why not, and nothing claims "shredded") and unlinked, in a
  throwaway sandbox that sees that record's holding folder alone. A wipe
  resumes forward after a crash and never goes back; a restore is refused
  once it began. A wipe already due when xbind starts waits 24 hours from
  that start, and the admins are told. One line in
  `data/deleted/log.jsonl` records who deleted, who wiped, and what was
  destroyed and how ([protocol/tile-wipe.md](/docs/protocol/tile-wipe.md)).
- tiles: **the recovery archive** (D352) — `POST
  /api/xbin/tiles/deleted/{id}/archive` answers a one-time link (60 s,
  single use, this login's) to a raw tar of a deleted tile with its data
  decrypted, streamed and never written to disk in the clear; with a
  password it is an age file (`age -d -o x.tar x.tar.age` opens it). A
  GPG recipient is not offered (501). People's partition data is never in
  it: each person downloads their own (`part: "mine"`).
- tiles, notifications: deleted-tile notices reach the inboxes of the
  workspace's admins and the tile's managers — at the delete, a day
  before the wipe, on the 24-hour wait, on a failed wipe, after it — and,
  once, each person whose partition data a deleted tile holds. `GET
  /tiles/deleted` gains `wipe` and `archive` and shows people the records
  that hold their own data; `/alerts` gains kind `tile-wipe`; event
  `deleted-tiles` gains ops `wiping`, `grace`, `postponed`, `wipe-failed`,
  `wiped`. A deleted tile's page answers 410, "deleted on <date>"
  (`X-XBin-Lifecycle: deleted`), for as long as its record stands and no
  tile is at its path.
- workspace agent: **your agent can propose switching a tile off or
  deleting it, and only you can do it** (D353). A plan's `tile.disable
  {tile}` or `tile.delete {tile}` line is xbind's own description — for a
  delete: what stops, every binding and grant unbound, who loses access,
  that it is held 7 days and restorable from the admin console's deleted
  tiles or `bx tile restore` — with your agent's reason shown as its own.
  xbin's review frames it in red with DANGER bands; the line is never
  ticked: you type the tile's path (for a disable: "Yes, disable …") and
  press its red button, which Enter never presses; Decline is the default.
  A recent sign-in always. It runs as you, through the same checks as the
  tile menu; nothing else approves it — not Apply, a standing approval, a
  notification, the agent's own page. If what it would do changed since it
  was proposed, nothing is applied and the review asks again. A plan
  deletes at most one tile, never one it also creates, and your agent can
  never propose a wipe. Its notification says what is asked and offers
  Review only. The iOS app has the same review
  ([workspace-agent.md](/docs/workspace-agent.md#disabling-or-deleting-a-tile),
  [protocol/delegation.md](/docs/protocol/delegation.md), "Lines that
  disable or delete a tile").
- delegation API: `POST /delegate/changesets/{id}/approve` takes `confirm:
  {"<n>": "<tile>"}` for a chosen `tile.disable`/`tile.delete` line (409
  `{confirm}` without it; 409 `{changed, danger: true}` when the line reads
  otherwise now); `knows` gains both kinds, and a set holding one undecided
  is approved only by a client that names it; a log row gains `line`; an
  `agent.changeset` push gains `changeset.danger`; a deleted tile's record
  gains `by.plan`. theme: `--bx-danger-ink`, `--bx-hazard-dark`,
  `--bx-hazard-ink`.
- docs, vendor: **the agent trace protocol and the "Diagnose context"
  kit's contract** (D354, D355) —
  [protocol/trace.md](/docs/protocol/trace.md): the trajectory model, how
  true each field is per source, and the read interface (head, calls,
  call, parts, body, steps, search, findings, analyses) with its bounds
  and three transports. `/vendor/trace/` (kit revision 1): the shapes as
  one table and typedefs, a validator, a synthetic trajectory source for
  testing views, detectors and sources, and the extension points' types.
- native: **the control kit** (D350) — tiles draw rich, interactive cards
  on the xbin app's mobile screens. New primitives `grid`, `group`,
  `stat`, `kv`, `meter`, `time` (kept current by the app), `avatar`,
  `stepper`, `slider`, `skeleton`; `button` `style` and `size`; `chart`
  kinds `donut` and `stackedBar` (features `chart.donut`,
  `chart.stackedBar`) ([native.md](/docs/native.md), "The control kit").
  **Actions the app runs itself:** `action` on `button`, `row`, `toggle`,
  `picker`, `stat`, `kv` rows, `stepper`, `slider` — `open` an inner
  screen, `web`, `copy`, `share`, or `call` the tile's own API with its
  own credential (never another tile, never xbind's API) — so a card
  drawn from the app's kept copy still works; a JS handler wins while the
  runtime is live; `@done` reports a call. **Cards, `ready()`, a store:**
  `xbin.native.card` (the card's box, `on('card')`), `cardState()`,
  `meta({live})`, `ready()` (the app swaps its kept copy for your tree by
  key), `on('changed')` (the `tile-changed` signal), `on('refresh')`,
  `xbin.native.store` (5 MiB a tile, never secrets); `/vendor/bx-kit.js`
  gains `cachedApi()` and `peekCached()`. `examples/counter-go` has a card
  entry using the whole kit. Previews play an app with kit cards
  (`&store=`, `&now=`, `&kept=1`). Not breaking: a tile with `widget()`
  and one `native.js` renders as before on every app, and an app from
  before the kit shows its standard card for a kit card.
- vendor, docs: **the "Diagnose context" kit's analysis modules** (D354,
  D356) — `/vendor/trace/detect/`: sixteen deterministic detectors (a tool
  loop, a result cut by a cap and never read on, a compaction that lost an
  instruction, a cache collapse, a retry storm and the rest) and
  `runDetectors`, each rule and threshold stated in
  [protocol/trace.md](/docs/protocol/trace.md); a detector that cannot
  know on a source says so instead of guessing.
  `/vendor/trace/model/cite.js`: the citation check, normative in the
  protocol page ("Citation checks") with vectors for other languages
  (`sdk/acp/testdata/trace/cites.json`). `from-acp.js`: a tile agent
  session's event log as a trajectory, for coding agents whose requests
  xbin cannot see. `infer.js`: a harness's own compaction read from two of
  its requests. The protocol's `ask` event may carry `ref` (a sub-agent's
  wait for its person).
- agent sessions, agent template, workspace agent: **"Diagnose context"
  on every agent** (D355) — right-click (or Shift+F10) a tile window's tab
  for a menu with Rename…, Diagnose context and End session or Close; the
  context debugger is also on Recent sessions, scheduled job runs,
  sub-agent cards and tabs, and Ctrl/⌘+Shift+D; `/xbin/trace#s=<session>`
  (`#h=<history id>`) opens it as a page of its own. The chat kit's
  revision 8 adds `ChatCtx.diagnose`: Diagnose on sub-agent cards, and
  Inspect request and Why? beside a message's Copy as Markdown (a host
  that does not set it renders as before). The agent template has its own
  context debugger — its page at `#debug&trace=<run>`, opened from the
  conversation's row menu, the title, projects, workflows, coding-agent
  cards, messages and the shortcut — which builders extend in
  `debug/ext.js` and `debug/source.js`. The workspace agent has it in its
  ⋯, its sessions popover, its messages and the dock's ⋯. Nothing of the
  debugger loads until it is opened. `xbin.window` gains `spec.hash`
  ([elements.md](/docs/elements.md), "Diagnose context").
- LLM connector, agent sessions: **what a coding agent sends its model is
  kept with its session, for its person alone** (D354) — an agent session
  whose coding agent runs on the workspace's LLM connector (Codex,
  OpenCode, …) keeps, with the session, exactly what it sent and what the
  connector sent on, with each call's attempts, timing and answer, for
  "Diagnose context". It is sealed under a key the vault derives for that
  person's account; only they read it, signed in as themselves — no
  admin, no view-as, no tile's or session's credential; it is deleted
  with the session's history entry and is at most 64 MiB a session. While
  the vault is sealed nothing is written and nothing can be read; a
  workspace without a vault keeps nothing. On by default: Settings → You
  → Coding agents switches it off for you and offers to delete what was
  kept (`keepRequests` in `/agent/prefs`, `DELETE
  /api/xbin/agent/requests`); Settings → Workspace → Coding agents, `bx
  llm sessions keep=off` or the host file's `sessions.keep` switches it
  off for everyone. xbin Agent keeps its own. The connector itself still
  keeps no bodies ([llm.md](/docs/llm.md), "What is kept of an agent
  session's calls"). Additive: `KeyGrant.session`; `sessions.keep` in
  `GET/PUT /llm/config`; the trace refusal `unavailable` (503). An agent
  session's id now exists before its LLM key, and every connector call
  made with a session's key is attributed to exactly that session.
- vendor: **"Diagnose context" gains three creative views** (D355),
  loaded only when opened, each with a 2D drawing that is the default
  under reduced motion or without WebGL2 — **Context volume** (calls ×
  place in the prompt × part group: WHERE a request changed and what that
  did to the provider's cache; a compaction is a visible cliff), **State
  path** (each call's state as a MinHash signature; it opens on a
  recurrence plot where a tool loop is a bright square, with the projected
  2D and 3D path beside it) and **Influence** (the prompt sentences the
  analyses cite and the actions they may have driven).
  `/vendor/trace/views3d/index.js` exports them as `VIEWS3D`;
  `/vendor/trace/gl/` is the debugger's own WebGL2 renderer (instanced
  bars, ribbons, lines and points, picking, an orbit camera with keys, DOM
  labels, colours from the theme's tokens), which an extension's own view
  may draw with ([frontend-kit.md](/docs/frontend-kit.md), "The
  debugger's creative views and their renderer"). 66 KB gzipped in all.
- sdk/sandboxcontract: the suite's timeout cases (`run/timeout`,
  `execs/idempotent-timeout`) no longer fail a correct manager on a loaded
  host. They are about what follows a TERM that is ignored — the grace,
  the KILL, the whole group — and a shell that had not reached its `trap`
  within the 200 ms timeout was ended by that TERM and read as "KILL never
  came". Each such command now says when it is set up, and the case runs it
  with a longer timeout (200 ms, then up to 12.8 s) until it was; what is
  asserted is unchanged, and a manager that sends no KILL fails as before.
- agent template, xbin Agent, workspace agent: **every model request of
  xbin's own engine is kept exactly as it was sent** (D354) — as its byte
  recipe over content-addressed parts in the conversation's own database
  (the bytes sent are the recipe's concatenation by construction; a system
  prompt shared by thousands of calls is stored once), with each part's
  kind and where it came from, the attempts, timings, cached tokens and
  the answer; additive tables, at most 256 MiB a conversation, deleted
  with it. Capture never costs a call: a failure to record is logged and
  the call goes on. Served as the trace protocol's reads at `GET
  /runs/{id}/trace/<read>` under the conversation's own access rules
  (API.md); conversations from before are served as reconstructed, with
  what may differ named. xbin Agent in a tile serves the same over ACP
  (`_xbin/trace/<read>`, `_meta.trace: {v:1}`), has a read-only trace mode
  for an ended session (`XBIN_AGENT_MODE=trace`, run in the session's own
  sandbox), and its message chunks carry `messageId`.
- agent sessions: `GET /api/xbin/term/sessions/<id>/trace/<read>` and `GET
  /api/xbin/agent/history/<id>/trace/<read>` — a tile agent session's
  trajectory ([protocol/trace.md](/docs/protocol/trace.md)). The routes
  admit whoever may drive the session; what its model was sent is read by
  its own person alone, signed in as themselves — never a terminal's or an
  agent session's token, a tile's credential, an admin's pass or view-as —
  and any other reader is answered 501 `unsupported` and shown the
  session's event log.
- vendor: **"Diagnose context": the debugger itself** (D355, kit revision
  2) — a graph of the context over time (each call a column stacked by
  part group, compactions drawn as folds with what was masked and folded
  reachable from the fold, sub-runs and sub-agent sessions as lanes,
  approvals, holds and retries, a minimap, keyboard navigation), the exact
  request of every call (its parts with kind, source, tokens and bytes;
  the raw body; a diff against any other call; the response and each
  attempt), the prompts with where each section came from and how it
  changed, findings, and analyses with their citations checked against
  the real text. It works on any source: an engine's run (exact), a
  connector capture laid beside its session's event log (its compactions
  inferred from its requests and drawn dashed), or an event log alone ("As
  xbind saw it over ACP"). Every pane says how true it is. A 5,000-call
  conversation is interactive in under half a second.
  `createDebugger({el, source, host, extensions, at, view, range, state})`
  and `<bx-trace>` ([elements.md](/docs/elements.md)); the kit's sources
  and model modules for builders, with a worked example of adding a view
  and a detector ([frontend-kit.md](/docs/frontend-kit.md), "The debugger
  kit").
- agent template, templates, examples: **the tiles xbin ships have cards
  on the xbin app's mobile screens** (D350) — each usable at a glance,
  acted on without opening the tile, and refreshed only when its backend
  says its data changed (one small per-person read under an ETag, and
  `TileChanged`; no card polls).
  - **Agent template:** what waits for you (questions, approvals,
    sign-ins) with what it asks, what runs for you (with its coding
    agent), your last answer, and New chat; every tap opens that
    conversation or the new-chat screen natively, from the app's kept copy
    too; two columns show the counts and the top need. `GET /card` (the
    caller's own) and inner screens `#list`, `#new`, `#auto` (API.md, "The
    card"). Merge the template's update into an instance to get it.
  - **coding-sandbox:** your sandboxes with Start and Stop (Stop
    confirmed) and New sandbox; an operator's fleet and failed builds.
    **scm-github:** in your partition, your open pull requests with their
    checks and reviews, each opening its screen in the tile; Sign in when
    signed out. **agent-messaging-bridge:** a native view and a card —
    connected or not and why, Reconnect, the last message either way (who
    and when, never the words). **starter:** `card.js`, the smallest
    correct card, commented as the outline of "Build a card".
  - **examples/calendar:** the next event and how soon, later events
    opening their day, New event, and Hold next slot (`POST /events/quick`
    picks the next free slot); `GET /upcoming`. **examples/email:** a
    native view and a card — today's events read from apps/calendar (or
    the grant it waits for and who approves it). **examples/counter-go:**
    its card fits its smallest boxes.
  - **The admin console** (workspace scaffold; existing workspaces get it
    with `bx builtin update`): alerts worst first with the needs-you mark,
    tiles switched off, deleted tiles and the next wipe.
- bx: `bx native tree <tile> --card <span>x<rows>` and `bx preview
  --native <tile> --card <span>x<rows> [--width <pt>]` draw a tile's card
  at that size and say when it does not fit; `bx lint --native` draws a
  card at each size its `"mobile"` key declares and warns when it clips,
  and reports as errors an action the app would refuse and a card entry
  the pack does not hold. [native.md](/docs/native.md) gains "Build a
  card", a walk-through on the starter template's card.
- agent template, workspace agent: **"Summarise this trajectory" and "Ask
  why the agent did this here"** in Diagnose context (D356) — an analysis
  runs as the agent's own `analyst` class, on the model you pick and your
  quota, within a budget it states before it starts. Its only tools read
  the one trajectory; everything it reads of it is quoted as data, never
  instructions to it. Every claim cites the request's exact words — a
  sentence of the system prompt, a tool's description, a message, a tool
  result — and the agent's backend checks every citation: one it cannot
  find gets one repair round, then shows as "not supported by the
  request". A long trajectory is read in windows by sub-runs within the
  budget. Routes: `GET/POST /runs/{id}/trace/analyses`, `GET
  …/analyses/{aid}`, `POST …/analyses/{aid}/stop` (API.md); a viewer
  reads finished analyses, a participant starts one. Trace protocol
  (additive): `AnalysesPage.offer`, `AnalysisStarted.budget`,
  `AnalysisSummary.progress` and `.used`, `AnalyseReq.findings`; debugger
  kit revision 3 (`TraceSource.stopAnalysis`). `sdk/acp`:
  `CheckTraceCite`, `TraceAnalystReads`, `TraceAnalystEmits`,
  `VerifyTraceOverview`, `VerifyTraceAnswer`.
- agent sessions: **"Summarise this trajectory" and "Ask why" for a
  tile's agent sessions** in the Agent tab's Diagnose context (D356) —
  xbin Agent's sessions, and a coding agent's whose model requests the LLM
  connector kept. Routes: `GET|POST /term/sessions/<id>/trace/analyses`,
  `GET …/analyses/<aid>`, `POST …/analyses/<aid>/stop`, and the same under
  `/agent/history/<id>/trace`. Who may: the trace's own rule (its person,
  signed in as themselves — no admin, no view-as, no tile). The list's
  `offer` holds the models the connector offers you there and the
  budgets; a head's `caps.analyse` says whether you may start one. Each
  analysis runs in a hidden xbin Agent session in a sandbox of its own —
  nothing of the workspace in it, no network but the connector, its only
  tools reading that one session — on your quota, for at most 15 minutes;
  xbind checks every citation before anything is kept. Kept with the
  session: xbin Agent's in the session's own database, a captured
  session's sealed beside its capture and deleted with it. A session whose
  requests were not kept answers `unsupported`, saying why.
  [protocol/trace.md](/docs/protocol/trace.md) §Analyses on xbind's
  transport, [protocol/agents.md](/docs/protocol/agents.md) §The analysis
  session, [isolation.md](/docs/isolation.md) §Sandboxes that are no
  session.
- xbin Agent: `initialize` says `_meta.trace.analyses: 1`; new methods
  `_xbin/trace/keep`, `_xbin/trace/analyses`, `_xbin/trace/analysis`
  (trace mode's one write is an analysis xbind hands it).
- fix: the agent template's engine looped forever on a call named
  `answer_emit` or `overview_emit` in a run that is not an analysis.
- xbin app (iOS): **mobile screens are the app's own** (D348). Home lists
  only mobile screens — yours and your organisations', each with its emoji;
  web screens leave Home. After the update Home is empty: New screen, or
  From a web screen…, which makes a COPY (the web screen is never
  changed). A screen is a column grid (4 columns on a phone, up to 12; 44
  pt rows), each card the size its screen or its tile says; Edit drags a
  card by its bar, resizes it by its corner within the tile's range,
  removes it; Edit on the web opens `/xbin/mobile#<screen>`.
- xbin app (iOS): every card has the app's own title bar — the tile's
  name, its status, and the one working or needs-you mark; a tap on it
  opens the tile. Under it the tile's own kit card draws in its real box
  (D350) and takes taps on its controls: its actions run from the app's
  kept copy too (a call to the tile's own API, its web page at a path, the
  share sheet), `xbin.native.store` is kept on the device per workspace,
  a tile that calls `ready()` keeps its kept card until it has, and a card
  refreshes when its tile says its data changed — or on pull. A placed
  card whose tile is switched off stays as a static "Switched off" card;
  one no longer in the workspace says so. Home's Needs you counts what the
  badge counts.
- xbin app (iOS): **a slow native tile no longer switches to its web page
  by itself**: after about 6 s (12 s over a kept copy) it says "Still
  loading", why, and offers the web page for this visit; a network failure
  keeps what the app has, with Retry. Native code is kept by content hash
  (D349) and the tiles on a screen are preloaded unless Settings → Preload
  code or Low Data Mode says not now; Home and each opened screen paint
  from the device at once.
- xbin app (iOS), cards, second round (D350): a card's `link` action
  opens the system browser when its tile holds `cap:open-links` (without
  it nothing opens and the screen says why in a line); the reader's text
  size reaches the cards — each grows by whole rows and its tile is told
  `textScale`, `grownRows` and `grownHeight`, again when the size changes
  (a card grown with the text rounds up past a point's slack: a 2 × 3
  card at the largest size takes 4 rows, in the app, the web editor and
  the preview alike); a card alone (the starter template, the admin
  console) draws, and its title bar and `open` actions open its web page;
  an `auto` card is as tall as what it draws, in whole rows; the default
  card's line is the tile's status, else what a tap does; a card whose
  tile was deleted says when, and until when it can be restored. A kept
  card becomes live in place — the runtime's tree adopted by key, so only
  what changed changes — with the one working mark on its title bar
  meanwhile. An iPad keeps twelve cards' runtimes live (six on a phone).
- shipped cards: the coding sandbox's says in short words that its
  `cap:sandboxes` grant waits; the admin console's shows each alert's
  summary on up to two lines; GitHub's, signed out, says what will show;
  the messaging bridge's half-width headline says "No agent" or "No
  credentials"; the calendar's says "+N" for more at the largest sizes.
- xbin app (iOS): **Diagnose context** from a tile agent session's tab
  menu and the agent screen's ⋯ (live and past sessions), the workspace
  agent's menu, and an agent template's conversation rows — a compact
  sheet first (how true the trajectory is, totals, the context's size
  over time, findings where the source serves them), then the full
  debugger in a signed-in full-screen web view. **Why?** on an agent
  message: for an agent template's conversation it names the model and
  the budget before it starts, shows the working mark and Stop, then each
  claim with its citations quoted and marked verified, moved or not
  supported; for a tile agent session it follows the head's
  `caps.analyse`, and says plainly when analyses are not served.
  Settings → Coding agents gains "Keep my agent sessions' model
  requests", with the offer to delete what was kept.
- xbin app (iOS): **Delete…** in a tile's menu for its managers — the
  server's preview, the path typed, a red button that is never the
  default, Undo while the record stands — and a **Deleted tiles** screen
  (Restore with its re-apply list preselected, Postpone, Wipe now with
  the path typed; the recovery archive is downloaded on the web). The
  inbox's deleted-tile rows open the record. xbin's informational lines
  at the top of an agent session are drawn, with the × that hides them
  for good; a notification's conversation link opens the workspace agent
  on that conversation; "Mute this tile" works on a session's
  notification; a scheduled job's view has "Notify me"; Needs you scrolls
  a group decision's outcome into view.
- `GET /api/xbin/whoami` always lists the features `trace/1` and
  `tile-delete/1` (the app shows its Diagnose and Delete entries only
  where they are listed).
- native cards (D350, second round — what real cards found missing):
  `row` rev 3 (`titleLines`, `subtitleLines`; `detailAt`/`detailFormat`,
  a trailing time the app keeps current; `titleAt`/`titleFormat`), `stat`
  rev 2 (`valueTone`), `time` rev 2 (`hour12`), `button` rev 4
  (`labelAt`/`labelFormat`: one `{time}` in the label, "Hold {time}") —
  all **soft**: an older app gets the tree without them and words for the
  times, never "update the app". New primitive `agenda` (a schedule: a
  time column the app formats and keeps current, a tappable title). New
  action `{link: "https://…"}` (feature `action.link`; needs the tile's
  `cap:open-links` grant): the system browser, the host named on the
  control; https only — every other scheme, a user or password, control
  or format characters, a non-ASCII host and an over-long URL are refused.
  `xbin.native.card` carries the reader's `textScale` and the grown box;
  the preview takes `&textScale=`.
- mobile screens: **a card without a native view** — a manifest's
  `"mobile": {"screen"}` alone boots the card entry and the app opens the
  tile's web page; the starter template and the admin console ship no
  `native.js` wrapper any more. `bx lint --native` counts such tiles as "a
  card alone", checks `agenda` actions, and warns about a link without
  `cap:open-links`. No shipped card clips at a size it declares (a test
  draws every one at its proposed, smallest and largest size).
- native renderers: a row outside a list is at least 44 pt on iOS too,
  small buttons are 28 pt in both, iOS breaks a long word only when it is
  wider than its line, and card heights are held level between the two
  renderers (`native/spec/card-heights.json`). The mobile screen editor
  sizes an `auto` card to its content. examples/calendar: `/upcoming`
  returns `slot`; `/events/quick` takes `at`.
- tests: `XBIN_TEST_MACHINE` (`mem=<total>/<free>,disk=<total>/<free>`,
  whole GiB) makes xbind read a fixed machine for the tile limits' rooms
  and the disk monitor — a test knob like `XBIN_TEST_WIPE_CLOCK`, warned
  about at boot, never for a workspace with data
  ([config.md](/docs/config.md)). The UI harness's limits pass runs on
  one (profile `machine`), so it no longer needs 110 GiB really free
  where the harness runs — it wrote nothing; a grant is only checked
  against the partition's room — and now runs on any machine, CI's too.
- agent template: the `schedule` tool refuses `watcher: true` with
  `deliver` "here" or "new", saying why — a watcher checks in a
  conversation of its own, which never sees the conversation's files or
  messages, so a model that asked for both got a check that could never
  see what it was told to watch. Its description and its answer for a
  watcher say so too (API.md). Found with a real model.
- fix (agent template's engine; xbin Agent's tile mode): a prompt could,
  rarely, end at once with nothing said while its turn ran on — the
  prompt's follower read the run before the message's delivery, and the
  turn could start between the two reads. And ending the agent right
  after an answer could lose the conversation's title, or write it after
  the database had closed: the engine now waits for the titler as it
  waits for its actors.
- notifications: a tile agent session's turn whose own `notify_user`
  reached its person at normal or important no longer also raises xbind's
  "Agent finished" row and push — one notification for one finish (D347);
  a turn that ends in an error is still said.
- `POST /api/xbin/notify` past a tile's limit (20 at once, 120 an hour) no
  longer refuses outright: up to 120 more an hour are stored quiet, never
  pushed, and answered `202 {level: "quiet", limited: true, why}`; past
  that, `429` with words saying it was not stored. A caller that retried
  on the old 429 now gets no error for those calls (compat.md). SDK:
  `NotifyResult.Why`. The door's and the agent template's `notify_user`
  say xbind's words, the template also how many of the turn's calls were
  refused ([protocol/notifications.md](/docs/protocol/notifications.md)
  §Budgets).
- agent template's engine (the workspace agent and xbin Agent too): a
  model answer with no text, no tool call and no usage is a failed call —
  retried like a stall, then "The model answered nothing: …" naming the
  model, the provider and the attempts — never an empty message. An empty
  answer that carries usage is taken as before.
- fix (terminal window): a tab whose session starts slowly no longer
  disappears, or comes back at the end of the strip, when other tabs start
  beside it — it keeps its place and says "starting" until its own session
  arrives (D357). Nothing changes on the wire; the fix is in xbind's own
  web files, so it arrives with the upgrade.
- tile delete: **restoring a deleted tile says what you may put back** —
  each offered binding and grant carries `may` (and `why`, `needsAdmin`);
  the web, the shell's Undo and `bx tile restore` re-apply only what you
  may and list the rest for a workspace admin, never ticked. The Delete…
  dialog and `GET /tiles/delete-preview` mark what only an admin could put
  back (`needsAdmin`, a NEEDS AN ADMIN warning).
- **`/xbin/deleted`**: xbind's own page of the deleted tiles you may see,
  with the acts you may take — for a tile's manager who is no workspace
  admin and cannot open the admin console. xbind's notices and inbox rows
  link it for them (`xbin/deleted#deleted=<id>`) and the admin console's
  tab for an admin. It works with any shell
  ([protocol/tiles.md](/docs/protocol/tiles.md)).
- workspace agent: it knows its person's role (`admin` in `GET
  /delegate/state`, additive), says on a delete or disable line whether
  they manage the tile, and never offers to enable or wipe a tile.
- agent sessions: a past session's trace that the home rule holds says
  what is held, why, and how to read it again (it was worded about
  resuming).
- agent template: **a subagent can be given session files** (D358).
  `subagent_spawn` takes `files: [{path, mode}]`: `ro` and `rw` share the
  parent's file or folder — what it writes under `rw` is the parent's
  file at once, one writer at a time — and `copy` writes a snapshot into
  the subagent's own files. Nothing else of the parent's is visible, a
  nested subagent can only be given less, and a coding-agent subagent
  refuses it (use `sandbox_upload`). The subagent's card says what it was
  given. Spawns without `files` behave as before; the tool's schema
  gains the argument. API.md "Giving a subagent session files".
- coding agents: **Codex sessions offer "Sign in with ChatGPT"** (D359) —
  Codex's own device-code sign-in, shown in xbin's card to the session's
  person alone (the page a link only when it is OpenAI's own device
  page), the login landing in your home for all your sessions on your own
  and trusted tiles. Providers rows gain `device`, a status's `login`
  gains `device`, new `POST/GET/DELETE /term/sessions/{id}/signin/device`
  (the session's person only). A Codex session refused signed out stays
  up for it instead of ending. For Codex alone, an MCP server's url-mode
  question is now declined (it used to arrive as a permission request).
- fix: Codex's terminal sign-in is `codex login --device-auth`; the bare
  `codex login` waited for a browser callback the sandbox cannot receive.
- sign-ins: a new saved kind, `access-token` — a ChatGPT workspace's
  `at-…` token for Codex, taken by Codex's own login on stdin in the
  session's private `CODEX_HOME`. `GET /agent/signins` rows gain
  `ownLogin`; Settings → Coding agents names a login in your home, with
  Sign out. Redaction masks JWT and `at-…` shapes.
- sdk/acp: `Provider.Device` / `DeviceSignin`, `Key.Login`,
  `Provider.Logout`, `ClientOptions.PrivateURL` / `AwaitDevice`,
  `Client.AuthenticateDevice`, `DevicePage`, `DeviceCodeOf`.
- fix (agent template, projects): `POST /projects/{pid}/sandbox/recreate`
  also answers `409` `refusal: "busy"` while a task's turn is about to
  start in a sandbox that is still there — a message for it not yet taken
  up while its workspace is ready — not only while one is at work. Taken
  in that moment, the turn went on in the old sandbox while the task was
  prepared again in the new one. (API-projects.md)
- coding agents: **plan usage and the account's name** (D360). Settings →
  You → Coding agents and the Agent tab's header show what your coding
  agent reports of its account (the plan, your email) and of its plan's
  usage (the 5-hour and weekly meters, with their resets). A saved Claude
  token says "usage appears after the first turn"; a used-up plan says
  "Plan limit reached" and when it resets. Yours alone: `GET
  /agent/usage` and the `agent-usage` event are the person's only, and
  none of it enters a session's events or history. xbind calls no
  provider for it. `turn.end` may carry `errorKind: "quota_exceeded"`
  with a fixed sentence. Agent template: `GET /prefs/harness-usage`, and
  the harness's Account section shows the plan and its binding meter.
- fix: **a notification for a user who no longer exists crashed xbind** —
  a tile's wipe telling a manager recorded at its delete whose account
  was deleted since (a nil record read in the push plane; in every
  release since v0.3.60). Such a notice now reaches nobody.
- xbin app (iOS): the workspace agent's menu offers **Diagnose context**
  (a conversation's id on a partitioned workspace is past 2^31, and the
  app refused it); a tile's manager who is no workspace admin sees in
  Delete… what only an admin can put back, the restore checklist ticks
  only what they may re-apply and lists the rest under "Needs a workspace
  admin", Deleted tiles shows them Restore and Download my data (never
  Postpone or Wipe now), and their inbox rows (`xbin/deleted#deleted=<id>`)
  open the record; a screen's name in an iPad's sidebar wraps before it is
  cut.
- mobile cards: every shipped card lays out in the box it grows to at
  large text sizes (the calendar lists more events, GitHub's words are
  whole, the starter drops its button rather than cut its sentence).
- agent template: on an iPad, the context debugger opened from a
  conversation row closes when the sidebar's button asks for the list.
- fix (agent template, projects): a fork base asked for as a git step of
  the sandbox ends (`POST /projects/{pid}/fork-base`, or the owner loop's)
  is taken. It could find the sandbox still held by that step after its
  job said done, and wait 30 s ("waiting for the sandbox to be quiet: a
  workspace job runs in it"); the loop's own was not taken, and not asked
  for again for an hour.
- fix (agent template, projects): the credential scrub after a project is
  archived, a repo removed or a team membership left is the project's
  `scrub` job (listed in its jobs, retried, taken up again after a
  restart). It ran on its own, and a restart in the middle could leave the
  files full and the credential `live`. (API-projects.md)
- xbin app (iOS): **Sign in with ChatGPT** (D359). A signed-out Codex
  session's banner offers it first: one tap opens a sheet with the page
  (a link, opened in Safari, only when it is ChatGPT's own page; else
  text with xbin's warning), the code large with Copy code, how long it
  has left, the CLI's warning and Cancel. The code is blurred while the
  app isn't in front and copied only on a tap, to that device alone.
  Settings → Coding agents names the home login with Sign out; the paste
  form says who can have an `at-…` access token.
- xbin app (iOS): **plan usage and the account** (D360). Settings →
  Coding agents shows each coding agent's binding meter or "Plan limit
  reached", and its page each sign-in's plan, account, meters with their
  resets, what can't be shown and how old it is; "Show my account's
  email" is per device. An agent screen shows the plan and the binding
  meter, and "Plan limit reached" with when it resets.
- xbin app (iOS), fixes: a notice line dismissed with its × no longer
  comes back when a read of the dismissals was on its way; Home says "No
  results" for a search that finds nothing (it was a blank page); a Codex
  session kept up for its sign-in is no longer shown as ended once it
  has signed in.
- fix (scheduled jobs): the service's "settled" now waits for a run's
  owner to be told — a reader could count a finished run before its
  notification was sent.
- fix (agent template): `browser_check`'s screenshot taken right after
  the load (`screenshots_ms: [0]`) could come back as an error on a busy
  machine — Chromium had no painted frame to copy yet ("Unable to capture
  screenshot"). The runner now waits for a painted frame first and tries
  that one refusal again.
- fix (agent template): a model request that holds a byte which is not
  UTF-8 is written as the backend's own Go writes it (`\ufffd` on the base
  image's Go 1.26, the character itself on 1.27) — the trace builder wrote
  the 1.27 form on every Go, so such a request's bytes had changed on a
  1.26 image.
- sdk/acp: `Config.MCPServers` (nil sends the empty list, as before),
  `MCPServer`, `ClientOptions.OnExtRequest`, `Provider.MCPEnv`,
  `Provider.HostProgram`, `Provider.ConnectorOnly`, `XbinAgentID`,
  `Catalog()` (every entry, xbin Agent first; `Providers()` is still the
  four CLIs on the image's PATH), `ConnectorModelEnv`,
  `ConnectorModelsEnv`, `Prompt.Child`.

## 2026-12-15

- **Base image: agent harnesses updated** — claude-code 2.1.347, codex
  0.177.4, claude-agent-acp 0.117.1, codex-acp 2.15.0, gemini-cli 0.73.0,
  opencode 2.5.1, node 22.24.0. Terminals and agent sessions pick them up
  on the next install/upgrade.
- sdk/acp: **a start that names no mode is put in the provider's default
  mode.** `acp.Config.Mode` empty now sends `session/set_mode` with
  `Provider.DefaultMode`, as the field always said; it left the session in
  the adapter's own pick, and claude-agent-acp 0.117.1 opens a new session
  in `auto` (a model decides its asks) where Claude Code's catalog default
  is `default` (asks before acting). A provider with no default (opencode,
  gemini) still opens as its adapter does. xbind's agent sessions and the
  agent template already named a mode. And a mode the adapter reports in
  effect while it answers `session/set_mode` stays the session's mode
  (Claude Code's `auto` on a model without it runs as `acceptEdits`, and
  now says so); a `Strict` start fails when that mode isn't `Safe`.
- llm: **an OpenCode session only the LLM connector may serve is ended
  when it opens on another model** — security. OpenCode 2.5.1 ranks
  `enabled_providers` / `disabled_providers` in a config file (the
  person's global `opencode.json`, a tile's) above the inline
  configuration xbind gives it, so a tile's `opencode.json` could leave a
  session under a "private models only" rule on another provider's model
  (seen live: OpenCode's own hosted free model). xbind now checks the
  model the session opened on, and every model it offers beside it —
  another provider's model in that list means another provider is
  enabled, which an agent of the tile's own could name — and ends the
  session, naming that model, before any prompt; without such a file
  nothing changes.
- agent sessions: **OpenCode 2.5.1.** It starts no package install of
  its own (the agent host's marking from D306 stays for older base
  images; 2.5.1 leaves it alone). It reads and writes outside the tile
  without asking unless your or the tile's `opencode.json` asks, and no
  longer reads `OPENCODE_PERMISSION`: xbind now also passes the sandbox's
  directories as the session's additional directories, which 2.5.1 takes
  as allows above those files (`sdk/acp` `ReachSetup.Dirs` for opencode;
  `OPENCODE_PERMISSION` stays for older OpenCode). It keeps sign-ins in
  `~/.local/share/opencode/opencode.db` (an `auth.json` is imported
  once), so a 2.5.1 sign-in isn't seen as the person's own when the LLM
  connector's own-first rule decides, and plan files in
  `~/.opencode/plan`. A session is two processes, about 570 MB together.
- agent sessions: **Codex's `workspace-write` mode.** codex-acp 2.15.0
  has four modes: `read-only` is now Codex's read-only sandbox (an edit
  asks), the new `workspace-write` ("Workspace access") is what
  `read-only` was (edits and commands in its directory go ahead where its
  own sandbox works), `agent` ("Auto review") and `agent-full-access` are
  as before. `workspace-write` is in the catalog (`GET /agent/providers`,
  `acp.Lookup("codex")`) as an ordinary mode — a person may start in it
  or switch to it; it was a mode the catalog didn't know (default-deny).
  The adapter opens a session in `agent` by itself; xbind and the SDK
  still put it in the catalog's default (`read-only`, or full access in
  a confined sandbox, D312). Inside xbind's sandbox, where Codex's own
  sandbox can't start, `read-only` and `workspace-write` ask before every
  edit and command, `agent` hands each to its guardian (checked live).
- agent sign-ins: **the guided Claude sign-ins read Claude Code
  2.1.347.** It refuses what isn't a whole code in new words ("That
  doesn't look like the full code…", and its own for a pasted web
  address, the sign-in's local address or a verification code), keeps its
  prompt — `setup-token` no longer waits for Enter after one — and says a
  failed `auth login` as "Couldn't log in: …". A malformed code then left
  the Agent tab's sign-in checking for ever and a saved sign-in's code
  waiting until it timed out; a refusal read as no answer. `GET
  /agent/providers`' `signin` gains `invalidMore` and `failMore` (more
  wordings of `invalid` and `fail`; after an `invalidMore` line the CLI
  asks again at once); `invalid` and `fail` keep the older versions'
  words. `sdk/acp`: `Signin.InvalidMore`, `FailMore`,
  `SigninState.Again`.
- settings, coding agents: **Coding agents in the settings window**
  (D340, [harnesses.md](harnesses.md)). **Workspace → Coding agents**
  (workspace admins; also the admin console's workspace → **coding
  agents** tab): auto-update, Check now and when it was checked, then a
  table, a coding agent a line — Shown (the workspace's bound on
  harnesses), In use (Built in or Updated <day>), Latest, and its state:
  Update, Up to date, Installing / Checking with the working mark, Failed
  with its reason and Try again, "Update N older images" where only
  sandboxes on older images lack the latest. A row opens to its releases,
  with Use built-in and Use previous. The navigation counts the updates.
  **You → Coding agents**: a coding agent a line — its version, how it
  signs in, Default, **Shown to me** — opening to what a new session of it
  starts with (mode, model, what it runs on, settings kept from sessions)
  and its saved sign-ins. Elements `<bx-harness-admin>`
  (`/vendor/harness-admin.js`) and `<bx-harness-prefs>`
  (`/vendor/harness-prefs.js`), [elements.md](/docs/elements.md) §The
  settings window. `GET /api/xbin/agent/harnesses?peek=1` reads the view
  without counting as opening the section (no check).
- tile window, Agent tab, workspace agent: **a coding agent you hid is
  folded under "Hidden by you"** (D340): the launcher's cards and its +
  menu, the Agent tab's picker (a line under it names them, each still a
  button), the workspace agent's Preferences and an approval's picker (an
  optgroup) leave it out of the offer and keep it one step away, with the
  way to the setting. Starting it still works; a session running on it
  goes on. xbind's chrome asks the shell for a settings section with the
  window event `bx-open-settings {section}` (the scaffold's shell takes it;
  elsewhere `/xbin/settings#<section>` opens).

- shell, core elements: **settings are one window** (D341). The top bar's
  **settings** chip opens `<bx-settings>` (`/vendor/bx-settings.js`,
  xbind's own): a window of 1120 × 780 px at most, the whole page on a
  phone, with a filter that narrows every section's rows, a navigation —
  **You**: Appearance (theme, this device, density, font size, grid
  scale), Account (password, partitions), Devices (the app's devices in a
  table, **Add a device** and its code in place), Sign-ins (the saved
  coding-agent sign-ins), Workspace agent (its preferences, also still in
  the dock), Notifications (what you dismissed), This screen (admins and
  org admins); **Workspace** (workspace admins): Admin console — and each
  section's settings as rows of one aligned grid. The last section is
  remembered per browser. `GET /xbin/settings` shows the window's own
  sections as a page for any shell, `#sign-ins` one of them. A section of
  xbind's is one line in `web/settings-registry.js`; a host hands its own
  as elements (`hostSections`); the rows, switch, segmented control and
  table are `/vendor/settings-css.js` `settingsCssText`
  ([elements.md](/docs/elements.md) §The settings window). New scaffold
  file `shell/shell-settings.js`; a shell from before keeps its menu, and
  this shell on an older xbind falls back to it
  ([compat.md](/docs/compat.md) §The settings window).
  `<bx-agent-signin view="manage">` takes `bare` (no heading of its own)
  and `<bx-agent-prefs>` `layout="settings"`.
- base images: **a released base image is removed whole.** Once nothing
  is pinned to an older base image (`<rootfs>-<version>`, kept after an
  upgrade for the terminals and tile sandboxes still on it) xbind removes
  it at start. The removal stopped at the directories an image keeps
  read-only (its Go module cache) after it had already removed the image's
  version stamp, so the rest — a few hundred MiB per upgrade — was never
  listed again and stayed on disk. The image is now moved aside as
  `<rootfs>-<version>.released`, made writable and removed; what an earlier
  removal left (a `.released` directory a stop cut short, or a
  `<rootfs>-<12 hex digits>` with no stamp from before this fix, unless a
  layer still pins that version) goes at the next start. Nothing an
  operator named otherwise is touched.
- coding agents: **their versions are managed here** (D339,
  [harnesses.md](harnesses.md), [protocol/harnesses.md](protocol/harnesses.md)).
  A workspace admin sees, per coding agent, the version built into the base
  image, what new sessions run and the latest; "Update" installs the latest
  in a sandbox, checks it in one with no network and only then switches new
  sessions to it (running ones keep theirs); "Use built-in" and "Use
  previous" switch back with no download. New routes `GET
  /api/xbin/agent/harnesses`, `POST …/check`, `POST …/<id>/update`, `POST
  …/<id>/use`, `POST …/alert/dismiss` (workspace admins in their own
  session), the `harnesses` event and the alert kind `harness-update`. The
  workspace setting `harnessAutoUpdate` (default off; `bx settings set
  harness-auto-update on`, `bx harness auto on`) checks daily and installs
  by itself (the coding agents the workspace shows); off, nothing is
  looked up on xbind's own schedule. Every terminal, agent session, guided
  sign-in and tile sandbox sees the store read-only at `/opt/xbin/harness`;
  each runs, per coding agent, the newer of its own image's version and
  the active release — the release first on its `PATH` unless its image
  carries it (a tile sandbox definition's own `PATH` still wins) — so a
  sandbox still on an older image after an upgrade keeps the release. Each
  harness of the view says `olderImages` and `updateScope` ("" | "all" |
  "olderImages"); `active` describes the current image. `bx harness
  list | check | update <id> | use <id> <release> | auto on|off`. Config:
  `XBIN_HARNESS_DIR` (`--harness-dir`; the installer sets
  `$PREFIX/harnesses`), `XBIN_HARNESS_NPM_REGISTRY`,
  `XBIN_HARNESS_GITHUB_API` for mirrors. The base image carries
  `/etc/xbin-harness-versions`. Without `--isolate` it reads unavailable
  and nothing changes.
- agents: **`GET /agent/providers` says each coding agent's version, and
  what a person hid** (D339, D340): a row gains `version` (what a new
  session runs, as people read it: its CLI's version; absent when unknown)
  and, for a person in their own session, `hidden`. A person's
  `agent/prefs` takes `harnesses.<id>.hidden: true` — the harness isn't
  offered to them; a start that names it still works, and the default
  harness is never a hidden one (hiding it clears the default). Keys inside
  a harness's entry that this xbind doesn't know are kept when it writes the
  file.
- iOS app: **Settings → Coding agents and Sign-ins** (D340). Per coding
  agent the workspace offers you: its version, what it signs in with (your
  saved sign-in by name, the workspace's model, your own login, or that it
  needs your sign-in; a refused or expired one marked as waiting for you),
  the Default (one tap) and Shown to me. An agent's page sets the mode, the
  model and the settings a new session starts with (`agent/prefs`; never a
  bypass mode; each clearable back to the agent's own) and lists its saved
  sign-ins. Sign-ins lists every saved sign-in with Make default, Rename,
  Remove and Add — xbind's guided sign-in or a pasted key; trusting a
  tile's source stays on the web. The app's launchers (a tile's, the Agent
  tab's, the build chooser) leave out what you hid, with a line naming it
  that opens the setting, put your default first, and start a session with
  your saved mode, model and settings, as the web does.

- chat kit: **a thought that streams stays at its end.** A thought's text
  sits in a box of capped height; while it streamed, the box stayed where
  it was and the new words arrived out of view. It now follows them — in
  the Agent tab, the agent template's chat and the workspace agent's page
  (`/vendor/chat/views.js` `thoughtView`) — until its reader scrolls up in
  it, and again once they are back at its end. A finished thought a person
  opens still starts at its top. `sdk/acp/acptest`: a `think long…` script
  (a thought of many paragraphs, 100 ms apart; cancel ends it).
- shell: **the workspace agent's dock starts wider and resizes further.**
  For a person who never set its width it starts at about a third of the
  window, no narrower than 480 px and no wider than 720 (it was 480
  everywhere); it resizes from 432 up to 1200 px (720 before), always
  leaving the canvas 240 px. A width a person set is kept as it is
  (`/prefs/agent-dock`). `/vendor/agent-chrome-words.js`: `dockStart`,
  `CHOICES.dockWide`, `dockShare`; `dockMax` is 1200.
- workspace agent: **a decided plan's card lists its lines as one aligned
  table of elements** (D337), on the agent's page and in the app: a row a
  line — its number, the action's glyph, the tile, the details as elements
  of their own (a template's glyph and name and whose the tile is; the
  coding agent, its model and mode and whether it asks; a slot, an arrow,
  the provider and the role), and the status as a glyph and a short word
  ("Applied", "Failed", "Waiting", …) in a column of its own, what it means
  beyond that (what it waits for, xbind's reason) on a line under the
  details. A line the card has no parts for — a grant, a limit, an import,
  a binding with a route, a record from before this — shows xbind's
  sentence there; none is dropped. The cards route's plan lines gain
  `args` (the arguments a row draws, never a brief), `start`,
  `templateName`, `role` and `held`, all from xbind's record
  (builtin-templates/agent API.md §Workspace mode). SDK:
  `ChangeSetItem` gains `Start`, xbind's `start` of an `agent.start` line.
- workspace agent, delegation: **a message written instead of deciding
  withdraws what waited** (D335, amending D302's S7; the owner: "when I
  provide feedback to a Plan it doesn't get dismissed"). Under a docked
  approval, request, plan or brief alike, "Or tell your agent what to do
  instead…" now arms the page: the dock says `xbin:agent-docked {expanded:
  false, focus: true, instead: true}`
  ([protocol/delegation.md](/docs/protocol/delegation.md) §The chrome), the
  message box says "Say what to do instead — sending withdraws what
  waits", and the next message carries xbind's ids of what waited then
  (`POST /runs/{id}/message {text, instead}`, the template's `API.md`
  §Workspace mode). Before that message's turn the agent's backend
  withdraws each one its conversation filed and still holds as waiting:
  off every list, its card "Withdrawn: you told your agent what to do
  instead" (`by: person`; a brief whose start it was is `aside`), and the
  model reads xbin's own line before the person's words saying so, or the
  truth about one decided meanwhile. Esc, Not now, closing the dock, a
  draft thrown away, a message queued before, or one after the review was
  opened again withdraw nothing. The xbin app has the same control beside
  its docked approval's Not now ([workspace-agent.md](/docs/workspace-agent.md)).
  Additive: an older page ignores the field, an older app never sends it.
- delegation, workspace agent: **a plan binds two tiles it is still to
  build, one calling the other, in its one review** (D336). A plan's
  `binding.set` may say what its provider is to provide — `provides:
  {service, role?}` (`role` reader when left out) — and when both of its
  tiles are ones the plan's own tile agents build (an earlier
  `agent.start` in each), neither declaring its end yet, the line waits
  for both: `wait: {on: "both", component, slot, tile, kind: "http",
  service, role}`, pinned to exactly that. xbind binds it by itself, as
  the person, once the consumer declares the slot (an http slot of no
  service or of `service`) **and** the provider declares that provide,
  for that role, as its one http interface — never otherwise: anything
  else either declares holds it, said to the person; it lapses after 24
  hours, and every rule of a waiting line holds. Every line of a plan
  that waits on such a tile must pin it alike (several consumers of one
  provider all wait); one that says otherwise than an earlier line is
  blocked, naming it. `provides` widens
  nothing else: on a slot wait it must equal what the provider provides,
  a slot declared already takes none, and a plan from an agent template
  that never sends it is described as before. Without it, a binding
  whose two ends are unbuilt is still not applied, and xbind's words now
  say how to make it wait. The agent template's `plan_propose` takes it,
  and the provider's start gets the provide to declare in its brief
  beside the consumer's slot (docs/workspace-agent.md). Client words read
  `on: "both"` (web, iOS); an `on` a client doesn't know reads as what
  the line waits for, never as applied
  ([protocol/delegation.md](/docs/protocol/delegation.md) §Lines that
  wait).

## 2026-12-14

- delegation, workspace agent: **a tile agent whose turn failed on
  something passing can be sent on with xbin's own words, unasked, and
  the conversation says when a failure was resolved** (D334). `POST
  /api/xbin/delegate/term-sessions/<id>/nudge {preset: "resume" |
  "report"}` sends a tile agent the person's agent started one of xbind's
  presets — "resume" only after a turn that stopped with an error (fixed
  words: the error is not quoted); "report" asks where it stands — with no approval:
  nothing of the agent's goes ([protocol/delegation.md](/docs/protocol/delegation.md)
  §Sending a tile agent on with xbin's words). Refused while the session
  waits for its person, works, ended, isn't the agent's, or the person
  turned it off — *Let my agent send its tile agents on after a failure*
  in Preferences, agent preferences `nudge` (on by default;
  [protocol/agents.md](/docs/protocol/agents.md)); at most two resumes in
  a row without a turn that ended well, three presets a session in 30
  minutes. Its audit row names the preset (`preset`). A prompt a
  person's workspace agent sends a session — its brief, a message, a
  preset — is echoed in the transcript with `from: "agent"` (and
  `preset`), and the Agent tab says so on it. The workspace agent's page
  and the iOS app list a tile agent's failures under its card's state —
  when, the error, and **Resolved** (when and how) or **Not resolved** —
  and the update that told of a failure carries the same mark; the agent
  template's cards carry them (`agents[].failures`, its `API.md`
  §Workspace mode).
- Agent tab, iOS app: **a failed turn's error no longer stays on the status
  line once the agent works again.** A turn that ended with an error
  ("rpc -32603: Internal error: …") left its text beside "running" for
  every later turn: a status's `detail` was kept until another detail
  replaced it. It goes with the status it came with now — in the tab, in a
  page's `state.status` (`GET …/events?before=`), and in the app's ended
  line, which could show an old turn's error for a session ended later
  ([protocol/agents.md](/docs/protocol/agents.md) → the `status` event). The
  failed turn keeps its error in the transcript. `sdk/acp/acptest`: the
  prompt `rpcerr` fails a turn that way.
- LLM connector: **a call the provider rate-limits for a moment waits and
  is made again instead of failing** (D333). An upstream's `429` (or a
  `503`/`529` with `Retry-After`) that isn't a used-up quota or balance is
  held — after the wait it states, else 1, 2, 4, 8, 15, 30 s — for up to
  three minutes in all; calls for the same model wait together and go one
  at a time when the limit lifts. A caller at its calls-in-flight cap now
  waits for a slot the same way before `xbin_llm_busy`. What changes for a
  client: such a call takes longer instead of answering `429` at once; a
  refusal that asks for a longer wait than is left is still answered at
  once, and so is the last one when the time is up. A held call's answer
  carries `X-XBin-LLM-Held: <ms>; tries=<n>`; `GET /llm/config` gains
  `rateLimitHold` and each upstream's `holds` (the models whose calls wait
  now, shown on `/xbin/llm`). Set it with `PUT /llm/config
  {rateLimitHold: <seconds>}` (at most 600), `bx llm hold <seconds>` or
  `/xbin/llm` → *Rate limits*; **`bx llm hold off` (`rateLimitHold: -1`)
  gives back the old answer-at-once behaviour.** The SDK's `sdk/llm` has the
  rule for your own client (`Throttled`, `RetryAfter`, `Backoff`,
  `HeldHeader`/`ParseHeld`). The agent template records a model call's hold
  (`heldMs`, `heldTries` on its `llm_call` step), and its retry note says
  when the connector had already held the call. The `llm-gw` tile (v14)
  holds by the same rule (180 s in all, in place of three tries at most 30 s apart;
  `5xx` retries unchanged) — a workspace's copy changes only when its owner
  updates the tile.
- workspace agent, LLM connector: **a conversation on a large model is no
  longer summarised every other message, and the agent says why it
  summarises and what context it has** (D332). On a 1 048 576-token model
  behind a relay that rate-limited its model list, the agent took "the
  list couldn't be read" for "no window", fell back to 32 000 tokens —
  less than its own ~31 000-token prompt — and folded a turn at every
  turn. Now: the connector keeps an upstream's last good model list while
  its refreshes fail (`upstream_errors` still says so), marks a model it
  never read `described: false` and names such upstreams in
  `upstreams_not_read` (`GET /api/xbin/llm/v1/models`), says every model's
  window as `contextWindow` with `contextWindowFrom: "upstream" | "admin"`,
  and takes an admin's window per upstream (`windows`, keyed like prices:
  `PUT /api/xbin/llm/upstreams/<name> {windows: {<model>: <tokens> |
  null}}`, `bx llm upstream set --window`, the provider's editor on
  `/xbin/llm`, whose *models…* — formerly *reasoning…* — shows each
  model's window and its source) — [llm.md](/docs/llm.md) §Context
  windows. The agent folds nothing for size while a window isn't known
  yet, and for a window its provider doesn't list assumes 32 000 tokens or
  its own prompt plus 24 000 of conversation, whichever is more (a known
  window is never raised; a small local model whose server lists no window
  may now overflow where it used to summarise every turn — set its window).
  The compaction line says why — the context budget (with what was in use
  and the budget as figures), a rest (and that Preferences sets when),
  "because you asked", or a window that leaves no room beyond the agent's
  own instructions — with the budget's sentence under **Show the summary**;
  the scope chip shows the context beside the model ("31k of 985k"), the
  scope panel the window and where it is from, the model picker each
  model's window; the app the same. The template's `compaction` step gains
  `reason` (`budget` | `idle` | `asked`), `window`, `windowFrom`,
  `overheadTokens`, `tight`; `GET /ws/sessions/{id}/connection`'s `budget`
  gains `from`, `windowFrom`, `inUse`, `overheadTokens`, `assumed`, and
  `GET /ws/state`'s models `window`, `windowFrom` (the template's
  `API.md`). Older steps keep their words.

- iOS app: **`clear` in a terminal leaves its prompt in view** (D331). In
  a terminal with output above the screen, `clear` (or anything that
  erases the scrollback, `ESC [ 3 J`) left the app's terminal scrolled
  below the new screen: a blank terminal, or the last lines of what came
  next at its top, until output filled the screen. The terminal now
  follows the erase as it follows a scroll — in the shell's terminals and
  in a native tile's `terminal` element.
- agent template: **a new assistant no longer says HALTED when nobody
  halted it** (D330). In a person's own space of a partitioned agent the
  halt switch reads as on until that space has read the shared settings —
  a few seconds on a first start — and the page, which asked once as it
  loaded, kept a red HALTED beside Home for good, on an assistant that
  then answered. `GET /halt` says `pending: true` for that; the page
  doesn't show it as halted and asks again until the settings are read,
  and while the switch does read HALTED, a run that moves makes it ask
  again (a message of yours takes a halt off at the backend).
- workspace agent: **when it summarises a conversation that has rested is
  a choice in Preferences** (D327). *Summarise a conversation after it has
  rested* — 1 hour, 6 hours (the default), 1 day, 1 week or Never — in the
  dock's Preferences and the app's, with what it does said under it. It is
  kept by xbind with the person's agent preferences, `idleCompact` of
  `GET`/`PUT /api/xbin/agent/prefs` (those choices as `"1h"`, `"6h"`,
  `"1d"`, `"7d"`, `"off"`, or any duration from a minute to a year, such
  as `"90m"`, which Preferences show as it is; anything else is 400 naming
  the choices; absent: six hours, as before), and only the person sets it.
  `GET /api/xbin/delegate/state` carries it as `idleCompact`, where their
  agent reads it: a change holds from the next conversation it judges,
  with nothing restarted. The agent's own `PUT /ws/prefs {idleCompact}`
  (v0.3.95) still holds where the preference was never set; once it is,
  that field follows it (`idleCompactFrom: "xbin"`) and a `PUT` of another
  value is 409. The agent's `GET /ws/state` says what it follows,
  `idleCompact: {after, afterMs, from}`. The agent template's ⚙ Config
  field is now labelled *Summarise after it has rested* (the same
  `idleCompactAfter`, off unless set).
- welcome tile: **one thing at a time, and the showcase at your pace**
  (D328). A first visit shows the showcase alone, centred, stopped under
  one button, **Start the N-second showcase** — N is the length of its
  motion, read from its scenes (150 s on a desk, 152 s in the phone's
  drawing). Each step plays once and stops on its last frame; **Next**,
  under the stage in the same place every time, waits for you (its edge
  breathes slowly while it waits; not under reduced motion), → and Space
  go on too, the step numbers and ← play a step again. After the last step
  **See the working parts** puts the notes in the showcase's place, and
  that is what the tile opens on from then on, with **Watch the showcase
  again** in its bar; **Skip to the working parts** does the same at any
  step. It is remembered per person in the tile's own preferences
  (`/api/xbin/prefs/tour`), on every device; a link to a note (`#rbac`)
  opens the notes whatever it says. The showcase no longer plays by itself
  and has no Pause (a step is at most about 20 s, and each waits for you).
  The pointer's "Click" and "Tap" labels now keep clear of the text being
  typed, its caret, the control pressed and, where there is room, what the
  click opens. In the working parts, **the mental model** is a note in
  "start here" beside the workspace agent, drawn as one diagram with a line
  of words per part, instead of a section under every note (`#model-h`
  lands on it); an opened note has a real way back, **Back to the working
  parts**, at the top left (and Escape). A new workspace has all of it; an
  existing one keeps its own welcome tile until `bx builtin update
  scaffold:apps/welcome`.
- iOS app: **an end of your sessions is approved in the app, and a failed
  plan's card has Dismiss** (D325). A request of your workspace agent to end
  terminals or coding-agent sessions you opened (D321) was one to "decide on
  the web"; now its sheet draws each session as xbind lists it — what it
  is, its name, the tile, when it started and was last active, whether it
  works or waits for you — every one ticked, and **End 2 sessions** follows
  your ticks, never with none; it sends exactly the ones still ticked
  (`end`, `knows: ["end"]`). Its row in Needs you denies it and opens the
  sheet; its notification says how many and offers no Allow. A decided
  plan's card in the conversation lists each line's outcome, and where one
  failed, went stale or was skipped, the failure mark's paragraph and
  **Dismiss** — kept by your agent, so the card is quiet on every device
  (D318). An end's card says what came of it ("1 ended, 1 not") and a tile
  agent your agent ended says "ended by your agent". An older app shows an
  end as one to decide on the web, as before.
- native: **the workspace agent's native view is level with its page**
  (D324; the iOS app). The turns a compaction summarised stay in the
  conversation, quieter, with the line's second sentence and **Show the
  summary**; the live marks (D313) on what works and what waits, the app's
  own cards included; the bar's control for the session's tile agents with
  its sheet and **Show in conversation**; xbin's slash commands in the
  composer (`/compact`, `/clear`, `/stop`, `/model`, `/help`); the "opened"
  signal, so an idle session is summarised before you type; and, while the
  agent starts, its own screen with a message box — never the template's
  view because the backend is slow. Vocabulary: `muted` on `message`,
  `thinking`, `toolcard` and `card`, `live` (`work`, `agent`, `needs`) on
  `card` and `toolcard`, each a rev 2 ([native.md](/docs/native.md) §The
  workspace agent's nodes). Additive: a tile sends either only when it is
  set, and an app before them gets the tile's web page as with any newer
  prop — the workspace agent's view asks `supports()` first and draws as
  before there. A tile agent the workspace agent ended now says so on its
  card in the app too. The app's own cards are quiet there as well: `muted`
  on `request` (rev 3) and `session` (rev 2) draws a decided request or a
  tile agent's card of a summarised turn like the rows around it (one that
  still waits stays in full); the workspace agent's view sets it where the
  app supports it.

- agent sessions, plans, the workspace agent: **what a real model showed
  of v0.3.95's mechanics, fixed** (D329).
  - A coding agent that ends before it answers says why to whoever
    opened it: the quote of what it wrote keeps its first line (where a
    CLI names the error and the file — OpenCode's broken-config line fell
    off a 400-byte tail) and then its last lines, within 600 bytes; the
    session's last status carries it as `why` (`docs/protocol/agents.md`),
    and a tile's Agent tab draws it in the ended state, whole and
    selectable — it said "the agent process ended" and nothing more. The
    tab's status line has no middots now (separate elements).
  - A workspace agent's failed start is said once ("approved by your
    person, but the tile agent didn't start: <why>.") — the update
    doubled xbind's words — and the agent is told to read what the coding
    agent wrote, tell its person exactly that without guessing whose fault
    it is, and that it can be tried again from the card once fixed.
  - A plan's start lines are judged against the session limit before the
    plan is proposed, as a single start's are, each with the starts
    before it: the dry run says `refusalCode: "limit"`, a proposal is
    refused 409 `{refusal: "limit", lines}` and nothing is put in front of
    the person; a start line that still meets the limit at Apply carries
    `cause: "limit"` (`docs/protocol/delegation.md`) and the agent is told
    the way forward.
  - The limit's way forward for the person's own sessions: one
    `session_end` naming the ones it would end — they untick the ones they
    keep — and no question first; the person's own sessions are theirs to
    keep unless they asked or a start needs the slot; a terminal is
    described only by its name, tile and last I/O; the summarizer keeps
    what the person decided on each request and doesn't call something
    open only because its answer is in the turns kept verbatim.
  - The workspace agent's page: a request that waits, filed in a turn a
    compaction summarised, keeps the bottom as the page opens (a step of
    that turn — the hidden "asked: …" line — took its card up among the
    dimmed turns, out of view).
  - A model's window not read yet is never taken for one its provider
    doesn't say. A conversation on a 1 M-token model was compacted at a
    32 000-token budget while the agent's backend didn't have the window
    for a moment: a model list a page was still reading when it closed
    was cached a minute as the provider's failure (and the LLM connector
    kept its upstream's list, cut off the same way, ten seconds, listing
    the models by name alone). Now neither is kept, a list that fails is
    asked again at once, a window once read stays known to the backend,
    and while a window still isn't known there is no budget and nothing is
    folded for size; the compaction step's `budgetFrom` says so, and the
    workspace agent's scope panel says "this model's window isn't known
    yet" (`budget.known: false` of `GET /ws/sessions/{id}/connection`)
    rather than "its provider doesn't say". Ordinary instances of the
    agent template alike (`tokenBudget` 0, as by default).
  - A summary is told where the requests it folds stand now, and xbin
    writes that under it: the summarizer sees only the oldest turns, so a
    real model still called a question "in progress" whose answer was the
    first message kept verbatim after the summary, whatever its
    instruction said. It is now shown, from the backend's own records, a
    line per request whose turns it folds — the reply that ended the
    agent's turn on it, or the question it asked back (and that the
    message stays after the summary), or that the next request came first,
    or no reply yet — and, in workspace
    mode, each request to the person with what came of it; the same lines
    follow the summary as stored (`runs.summary`, `summaries`), under
    "Where things stood at this summary, from xbin's records (they outrank
    the summary above where they differ):". The summarizer's first
    sentence is unchanged.
- workspace agent: **an approved tile-agent start that fails is told as
  one you can try again, and the session limit's way forward reaches
  it.** The agent's client of xbind kept only the words of xbind's
  refusal, not its `retry` and `cause`, so an approved start that didn't
  open (its coding agent exited before it answered, or a limit on open
  sessions, D320) was told to the model as one that can't be tried again,
  and the limit's "end your own finished tile agents first" (D321) never
  reached it. It reads the whole refusal now, as the SDK does. Found by
  running the agent against a real model.
- agent template: **what you type while a message is on its way stays in
  the box.** The page emptied the message box when the backend had taken
  a message — a moment after Send — of whatever it held by then, so a next
  message or a command typed in that moment was gone (on a slow link: a
  sentence). Only what was sent leaves the box now; text typed on behind
  it stays, and a box that was changed meanwhile is left as it is. The
  workspace agent's page and a tile's Agent tab already kept it. An
  instance gets the fix by merging the template (`model/sent.js`,
  `agent.js`, `harness-controls.js`).
- iOS app: **the Agent tab has xbin's own slash commands** (D326), as the
  web's has since D316: typing `/` lists `/compact`, `/clear` (`/new`),
  `/stop`, `/model`, `/mode`, `/effort` and `/help` with the coding agent's
  own (xbin's with an "xbin" tag, one that can't run now with why); the
  agent's `/compact` and `/clear` win and go to it as text; `/clear` starts
  a new session of the same agent in this one's place and ends this one
  (refused while a turn runs) — its "Starting a new … session" line goes
  when that new session ends before it answered (its coding agent died
  starting: the ended line with xbind's why is the news), while a start
  xbind refused stays said, in the warning tone, over the old session's
  ended line; `/model`, `/mode` and `/effort` open a
  picker or pick the choice you name; `/help` is a sheet. Only an exact
  command runs — `/etc/hosts is broken`, a second line, `//…` or a leading
  space are messages. Stop now takes the messages held for the turn's end
  back into the box first, as the web's does. A session refused at a limit
  on open sessions (D320) says which limit in the terminal ("Not started:
  …", from `GET /api/xbin/limits/sessions/mine?tile=`, where it said
  "Refused (400)") and in the Agent tab; a failed start's words (D315) are
  shown whole and selectable, once — also with nobody sending a message:
  the ended line says xbind's sentence from the session's last status
  (`why`, D329) where it said only "initialize: io: read/write on closed
  pipe"; a session that ended under the screen
  (a 404) leaves it in its ended state. The fake ACP agent
  (`sdk/acp/acptest`) fails its next start once when
  `$HOME/.fakeacp/start-dies` exists (a test's failed start).

## 2026-12-13

- terminals, agent sessions, tile sandboxes: **BREAKING, a security fix: a
  terminal can no longer change its mounts** (D307). An admin's tile
  terminal — which is what a coding agent runs in on a single-owner
  workspace — could get out of its tile's scope: `mount_setattr` made the
  read-only workspace writable (another tile's source, `xbin.json`, and
  through a detached clone of the mount the files under the `.xbin/` and
  `data/` masks), and on a kernel without Landlock a plain bind or overlay
  mount showed what the masks cover, the owner token included. A
  non-admin's terminal, a tile sandbox and a backend were not affected.
  Now, in every tile terminal, agent session and tile sandbox:
  - **the mount table is frozen**: `mount`, `umount`, `pivot_root`,
    `mount_setattr`, `open_tree`, `open_tree_attr`, `move_mount` and
    `open_by_handle_at` answer `EPERM`, the new mount API (`fsopen`,
    `fsconfig`, `fsmount`, `fspick`) answers `ENOSYS`, and `/dev/fuse` is
    gone. Only a propagation change (`unshare -m`) is left of the family.
    Nothing in a terminal mounts a tmpfs, a bind, an overlay or a FUSE
    filesystem any more; `/tmp` and `/dev/shm` are its scratch space, and
    containers belong in a container-host tile's backend or a VM terminal;
  - **an admin's session gives up `CAP_SYS_PTRACE`**, so it cannot reach
    the root filesystem's helper process, which holds open host
    directories. `gdb` and `strace` on a program started under them work;
    attaching to another process may be refused;
  - **io_uring, and sockets other than unix, inet, inet6 and netlink
    (netlink without netfilter and xfrm), are refused.** The operator can
    give this part back with `XBIN_TERMINAL_SURFACE=wide`;
  - **a system call newer than this xbind has looked at answers `ENOSYS`**;
  - **the read guard is never silently missing**: on a kernel with
    Landlock a session that cannot install it does not start. On a kernel
    without Landlock xbind warns at boot, and `XBIN_REQUIRE_READ_GUARD=on`
    refuses such sessions.

  What to change if something in a terminal mounted, used io_uring or a
  packet socket, or attached a debugger:
  [changes/2026-12-13-terminal-mounts.md](/docs/changes/2026-12-13-terminal-mounts.md).
  Reference: [isolation.md](/docs/isolation.md) §Terminal isolation.
  Backends: their block-list gained `mount_setattr`, `open_tree_attr` and
  `open_by_handle_at`, which they could not use; every filter now answers
  a call made through amd64's x32 numbering with `ENOSYS`.
- **Security: an SSO admin could make xbind fetch from inside its network
  and read the answer back** (D309) (every release since the SSO connection
  test, D53). The console's *Test connection* (`POST
  /auth-settings/sso/test`) fetched the issuer's discovery document and
  its `jwks_uri` with Go's default client, from any address, through any
  redirect, and reported a failed answer's body — so
  whoever may edit SSO settings (`xbin:users`) could point it at the
  cloud's metadata service or a service on xbind's own network and read
  what it said; a sign-in's log lines and a user's group-sync error quoted
  the provider's answers the same way. Every request xbind makes for SSO —
  discovery, the JWKS, the token exchange, UserInfo, GitHub's and Google's
  group APIs, and the connection test's — now goes through one client:
  - **A provider on loopback or a private network is reached as before.**
    Refused: link-local addresses (`169.254.0.0/16`, `fe80::/10`, where the
    clouds' metadata service sits), the clouds' metadata addresses off
    link-local (`fd00:ec2::254` and others), unspecified, multicast and
    broadcast — judged on the address actually connected to, for the issuer
    and for every URL its discovery document names.
  - **Redirects:** at most 3, on the request's own scheme and host.
    **Bounds:** http and https only, 20 s and 1 MiB an answer; a discovery
    document without an http(s) `authorization_endpoint`, `token_endpoint`
    and `jwks_uri` is refused by the test as by a sign-in.
  - **Failures in xbind's words:** a status (`answered 404 Not Found`; from
    a token endpoint, with its standard error code: `answered 401
    Unauthorized (invalid_client)`), a refusal, or a fixed sentence (`the
    answer isn't JSON`) — never the answer's body, in the test's report,
    the server's log or a group-sync error. Google's own explanation of a
    Cloud Identity failure is no longer shown; its status and the hint to
    enable the API stay.
  `HTTPS_PROXY` is honoured as before. A provider that worked only through
  a redirect to another host, or that answered a status other than 200
  with what sign-in needed, now fails, and the connection test or the
  server's log says why.
  [auth.md](/docs/auth.md) §Where SSO requests go,
  [protocol/users.md](/docs/protocol/users.md).
- agent sessions: **a session a terminal's own token opens (`bx agent
  run` in a shell, `POST /api/xbin/term/sessions` with its `XBIN_TOKEN`)
  never has more than that terminal.** (D311) Until now it got its *person's*
  pickers: with no `net` named, the person's default scope — the org
  network, internet — even from a terminal they had narrowed to one
  network set or to offline, and any `net` or `gpu` their account allowed.
  Code in a narrowed terminal could so start a wider sibling on the same
  tile and drive it. Now: no `net` named takes the terminal's scope; a
  scope the terminal doesn't reach runs on the terminal's own instead
  (offline, one of the tile owner's sets under the owner's network, and
  anything under host networking count as within); a GPU the terminal
  hasn't is dropped. The session's row says what it got. A terminal on
  its tile's default scope — the usual case — sees no change. Who may
  open sessions is unchanged; the person's own sessions (web, app) are
  unchanged. (The home was already capped so, D255.) Restarting such a
  session with the terminal's token applies the same rule.
- agent sessions: **a limit on how fast one terminal's token opens
  sessions** (D311): 32 a minute (restarts with the token count), and at most 31
  of the agent sessions it opened open at a time — every session a person
  may have besides the terminal itself, so nothing that worked is refused
  sooner; what is new is that sessions can't be opened and ended in a loop.
  One more is `429` with the API's
  error shape saying which limit — with `Retry-After` for the per-minute
  one; `bx agent run` prints it. `bx agent ls` / `bx agent stop <id>`
  free a slot. Sessions started from xbin on the web or the app have
  neither limit (a person's 32 sessions still apply, as before).
  ([protocol/agents.md](/docs/protocol/agents.md) `POST /term/sessions`)
- agent sessions: **OpenCode and Claude Code in a tile's sandbox no
  longer stop to ask before they read anything outside the tile.** (D312)
  OpenCode asked you to approve each directory it read or listed outside
  its tile — the workspace root (for its `AGENTS.md`), the SDK, `/tmp`,
  the Go toolchain's sources — and Claude Code asked before each such
  read too. Everything outside the tile is the sandbox's own (the
  workspace read-only but for the tile and your `$HOME`, secrets masked;
  the SDK bound read-only; `/tmp` and the root layer the session's own),
  so xbind now tells the coding agent, in its own setting, as a session
  starts: OpenCode gets `OPENCODE_PERMISSION` allowing its
  `external_directory` permission everywhere (beside the LLM connector's
  `OPENCODE_CONFIG_CONTENT`) — which covers writes too, so `build`
  writes outside the tile unasked where the sandbox lets it; Claude Code
  gets the read rule `Read(//**)` (its Read tool and a read-only
  command's paths) and the workspace, SDK, `/tmp` and `$HOME` as working
  directories (ACP `additionalDirectories`); Codex your `$HOME` as a
  writable root; Gemini CLI the SDK and `/tmp` as include directories.
  No mode becomes a bypass: a mode that asks before edits and commands
  still does (Claude Code asks for a write as its mode says), OpenCode
  still asks before it reads a `.env` file and its `plan` still edits
  nothing, and your own Claude Code deny and ask rules still win. Only in
  a sandbox: with isolation off nothing changes. A tile's
  `opencode.json` still loads, but its top-level `permission` no longer
  keeps a directory asking (a narrower rule after its `"*"` key, or an
  `agent.<name>.permission`, still applies). Details per coding agent:
  [agent sessions](/docs/overview/09-terminals.md). Go SDK, `sdk/acp`:
  `Provider.Reach` and `p.ReachSetup(acp.SandboxDirs{…, Confined})`
  render it (`Env`, `Args`, `Dirs`, `SessionMeta`); `Config.Dirs` go as
  `additionalDirectories` on `session/new` and `session/load` to an
  agent that advertises them.
  - **Codex starts in its full access in xbind's sandbox.** Codex's own
    sandbox can't start inside xbind's, so in `read-only` every command
    and edit asked you and in `agent` each went to its guardian model.
    With isolation on, `agent-full-access` — which lifts only Codex's own
    sandbox and asks — is where a Codex session starts when nobody picks
    a mode, a tile agent's default, and an ordinary mode (no longer kept
    as a bypass). Without isolation nothing changes. **And no mode of
    Codex counts as asking any more:** codex-acp 1.13's `read-only`
    ("Ask for approval") edits and runs in its directory unasked wherever
    its own sandbox works, so xbin no longer says it "asks before
    acting", and **your workspace agent no longer starts Codex unasked**
    under "Start without asking" — such a start comes to you on the
    sheet. Go SDK, `sdk/acp`: Codex's `ApproveMode`, `PlanMode` and
    `AskingMode()` are `""`; `p.Confined()` (`Provider.InSandbox`) is a
    provider's mode table in a confined sandbox.
  - **The agent template's coding agents run hands-off and know their
    sandbox.** A coding agent an agent or an automation starts, with no
    mode named, now takes your Auto setting's mode instead of the
    ask-first one, so a run no one watches doesn't stop for a click;
    `approve` stays yours to choose (Codex, which has no ask-first mode,
    then starts in `read-only`). In a sandbox the manager isolates, the
    coding agent is told `/tmp` and the sandbox's home are the
    sandbox's; where the manager says the sandbox is **confined** —
    the sandbox-manager contract's new optional `confined`, which the
    builtin coding-sandbox sets for a box on xbind's runtime with no
    writable mount — OpenCode asks about no directory, Claude Code reads
    anywhere, and Codex runs in its full access. A manager that doesn't
    say gets none of that. Update xbind before you merge this template
    into an instance: it builds against the SDK of the xbind that ships
    it (docs/compat.md).
- terminals, agent sessions: **the workspace's `go.work` stays readable in
  a terminal opened before it changed.** (D308) xbind regenerates it when a Go
  tile is added or a module's `go` line moves, and it used to do so by
  renaming a new file over the old one. A terminal's read guard allows
  reading each workspace-root file it found when the session started —
  that file, not its name — so the new one read as *permission denied*:
  every `go` command in that terminal failed (`go: open …/go.work:
  permission denied`) until it was reopened, and a coding agent fell back
  to a `GOWORK` of its own. xbind now rewrites `go.work` in place (a
  restricted terminal's filtered copy too), and only when its content
  changed. The workspace `xbin.json` likewise stays readable when xbind
  changes it (a grant, a network binding, a tile's lifecycle state): it
  is rewritten in place, and only when its content changed, through a
  journal under `.xbin/` — the whole new manifest is written there
  first, and a write a crash interrupts is finished from it at the next
  start, before anything reads the manifest, so a crash leaves the old
  manifest or the new one, never a torn one. Neither file is ever
  truncated first: a `cat` in a terminal finds the old content or the
  new, perhaps followed by blank lines. Still unreadable until the
  terminal is reopened: a root file a person replaces by renaming a new
  one over it (an editor that saves so, on the host), and a tile made
  directly at the workspace root rather than in an existing directory
  such as `apps/` ([isolation.md](/docs/isolation.md) §Terminal
  isolation, read guard).
- tile files: **`/c/xbin.json` no longer serves the workspace manifest**
  (security, D308). The root's `xbin.json` is no tile's file, but the
  `/c/` plane served it — to an admin, and under the default
  `--tile-assets=legacy` to a request without a credential that carried
  a sandboxed frame's Fetch-Metadata headers from an address someone had
  recently signed in from: the whole grant and binding topology,
  hostnames included, which a member's terminal shows only redacted. It
  is now refused like the reserved trees (`400 bad path`; through a link
  in a tile, `404`), in every asset mode. Admins read it on the host or
  in a terminal, and through the grants, bindings and lifecycle APIs. The
  root's `go.work` and `go.work.sum`, which name every Go tile, are
  refused the same way.
- runtime: **the admin console says when the host should reboot into a
  kernel it installed.** (D310) Sandboxes rest on kernel interfaces (user
  namespaces, FUSE, OverlayFS, io_uring) where many kernel CVEs land, and a
  fix does nothing until the host boots into it. Beside the terminal guards,
  runtime → resources and runtime → sandboxes now show the running kernel,
  the distribution and a reboot cell (*pending*, *none pending*, *unknown*),
  and under the card a warning for each thing that says a reboot is due: a
  newer kernel of the running one's kind installed (*kernel
  6.8.0-90-generic is installed, 6.8.0-45-generic is running*),
  `/run/reboot-required` (Debian, Ubuntu; with the packages it names), the
  running kernel's modules gone after an in-place upgrade (Arch), NixOS's
  current system on another kernel than it booted. xbind reads those files
  only: it never runs the package manager, so updates available but not yet
  installed don't show, and *none pending* is not "patched". In a container
  it says *unknown*. `GET /api/xbin/runtime` carries it as
  `host.hostKernel`, `GET /api/xbin/sandboxes` as
  `health.isolation.hostKernel` ([protocol](/docs/protocol/runtime.md));
  the existing keys are unchanged. `bx doctor` prints it in one line, a
  pending reboot as a warning that doesn't count as a problem
  ([isolation.md](/docs/isolation.md), "Host kernel").
- workspace brief (`AGENTS.md` of a new workspace; `bx builtin update`
  offers it to an existing one): **says the docs pages are fetched, not
  files.** It named pages as `docs/auth.md` and `/docs/changelog.md` beside
  one `curl` example, and a coding agent that looked for a `docs/`
  directory and found none went and downloaded xbin's source to read them.
- theme, frontend kit: **live marks** (D313) — one way, everywhere, to
  say "something related to this is running in the background" and "this
  waits for you". `theme.css` has two classes a tile can put on a card, a
  row or a chip, beside the words that name the state: `bx-working` (a 2px
  line that keeps moving along the element's top edge; `agent` beside it
  puts the line in the agent field: a coding agent is at work) and
  `bx-needs-you` (a warning rule on the left edge over the warning's
  tint). `/vendor/bx-live.js` exports the same rules as `liveCssText` for
  a shadow root. The moving line is the design rules' one sanctioned loop
  ([design.md](/docs/design.md) rule 10 and §Components, "Live marks");
  it is still under reduced motion. Nothing changes for a tile that uses
  neither class.
- llm connector: **a gateway that answers an unknown route with the list
  of its routes is found to be chat-only** (D314). With `responsesVia:
  "auto"` a Responses call is translated to a chat completion when the
  upstream says it has no such route — a `404`, `405` or `501` that
  doesn't speak of a model. A relay answering `/responses` with "this
  relay serves /v1/chat/completions, /v1/completions and /v1/models"
  named `/v1/models`, which read as a refusal of the model: its `404` went
  to the caller as it was, and Codex (which speaks Responses alone) failed
  on its first call with "unexpected status 404 Not Found". A path or a
  URL in the upstream's words is no longer taken for a word about a model.
  Nothing to set; an upstream with `responsesVia: "chat"` or `"upstream"`
  is served as before ([llm.md](/docs/llm.md) §Found by itself).
- chat kit, workspace agent, tile strip: **the live marks at work**
  (D313). The chat kit's stylesheet (`chatCssText`) ends with
  `liveCssText`, so a shadow root that holds the kit draws the marks; a
  `host` block may say its live state, `live: 'work' | 'agent' | 'needs'`,
  and the kit's frame then carries `bx-working`, `bx-working agent` or
  `bx-needs-you` and `data-live` ([frontend-kit.md](/docs/frontend-kit.md),
  "A card of the host's own"; an older xbind draws the card without the
  mark); a subagent's card has the agent field's live line while it works.
  The workspace agent's page puts them on its cards — a tile agent at work,
  and everything that waits for you, in one look — and its strip gains a
  control, there however far the conversation scrolls, for this session's
  tile agents that wait for you or work ("1 needs you", "2 working"), with
  their list, **Open** and **Show in conversation**
  ([workspace-agent.md](/docs/workspace-agent.md) §The agent's page). A
  tile's agent strip and the dock's **Waiting for you** wear the same
  marks.
- workspace agent's page: **a decided card stays in its turn after a
  reload**, and **Dismiss** quiets a plan's failure mark. The page opens on
  the newest 50 messages; a request, plan, brief or tile agent whose turn
  was further up had no line to sit after and was drawn at the bottom —
  plans applied in full or in part, and finished tile agents, reappeared
  under the agent's latest answer. Such a card is now drawn only once the
  earlier messages are loaded, at its turn's end (or above the first
  message, when a compaction took its turn); only what still waits for
  the person — a request or plan to review, a start to try again, a brief
  to start, a tile agent waiting for them — stays at the bottom. A plan's
  card that kept a failure mark (a line not applied) has **Dismiss** beside
  Open: one click turns it into its quiet record — the head, the agent's
  words, every line's outcome and Open stay, with a quiet *Dismissed* and
  the time — across reloads and devices; the model is told nothing and
  xbind's record is unchanged. The agent template's backend gains `POST
  /ws/sessions/{id}/requests/{rid}/dismiss` (owner only, idempotent, `409`
  for a request that still waits) and `dismissedMs` on `GET
  /ws/sessions/{id}/cards` requests (its API.md §Workspace mode;
  [workspace-agent.md](/docs/workspace-agent.md) §The agent's page). A
  workspace made by an earlier release gains the column when it opens.
- workspace agent, agent template: **the workspace agent's page while it
  starts**. On its first open (a person's backend is built or started, and
  xbind holds the page's `GET /ws/state` meanwhile) the page showed the
  agent template's normal page for seconds — a message box whose text was
  then thrown away — and, when the start failed four times in a row,
  loaded the normal page for good. Now, on a system component's path
  (`xbin/<name>`), `index.html` never shows its normal shell (it keys on
  the `<meta name="xbin-component">` xbind's injection puts in `<head>`),
  and `boot.js` draws the workspace agent's page in grey at once
  (`ws/loading.js`): inert placeholders, a status line with the live line
  ("Starting your workspace agent…"; after 20 s, that it takes longer and
  why; no connection or xbind's refusal in words with Try again) and a
  message box to type into. `pageMode()` keeps asking, at most 4 s apart,
  until an answer decides (a 404 or a 200); the native view keeps its
  four tries. The page takes over in one swap once it has the state, the
  sessions and the session in view: what was typed is the session's draft,
  with its caret and the focus, after an IME composition has ended. A
  normal instance of the template is unchanged (nothing hidden, nothing
  more loaded), and an instance's older `index.html` with this `boot.js`,
  or the reverse, works as before ([workspace-agent.md](/docs/workspace-agent.md)
  §The agent's page; the template's `API.md` §Workspace mode → The page).
- agent sessions: a session whose coding agent's process ends before it
  answers xbin's first message no longer fails with only "initialize: io:
  read/write on closed pipe". The error (a prompt's, a workspace agent's
  start, a plan's "start a tile agent" line) now says how the process
  ended (its exit status or signal), the last lines of the session's log
  (about 400 bytes, masked as that log is), and when the kernel stopped a
  process of it at the session's memory limit; the driver's words stay at
  the end in parentheses. The session's log goes with the session, so
  this is where the reason can still be read. Still a string where it was.
- homes, agent sessions: OpenCode's first start on a brand-new encrypted
  home no longer fails about one time in four with "ECHILD: unknown
  error, mkdir '…/.local/share/opencode/…'" (D315). A kernel without the
  overlayfs fix "ovl: set the revalidate flags after d_instantiate()"
  (Linux 7.3; the 6.18/6.12/6.6 stable trees since November 2026) answers
  a walk through a name another thread is creating with `ECHILD` on an
  overlay over FUSE — what an encrypted home is. A new home (encrypted, a
  tile's fresh home, a new plain one) is now born with `.cache`,
  `.config`, `.local/share` and `.local/state`, and OpenCode's own
  directories are made, one at a time, before it starts. Other tools that
  create a tree from several threads in a brand-new part of an encrypted
  home can still meet it once; running them again works
  ([isolation.md](/docs/isolation.md), "Your home and what the host
  sees").
- terminals, agent sessions, limits: **how many sessions a person may
  have open is set by the people who govern each scope**, no longer fixed
  at 32 per person and 64 in all (D320). Terminals and agent sessions stay
  one pool. A workspace admin sets the limit for each person (32 by
  default), a named person's own limit, and the total for everyone
  together (64); an admin of an org sets a limit for each person on the
  org's tiles and a named person's own there (none by default: an org only
  narrows). Every limit that applies holds; lowering one ends no session.
  A workspace with nothing set behaves exactly as before. The refusal now
  says which limit, whose and what to do ("you have 32 terminals and agent
  sessions open, the limit for each person in this workspace (xbin's
  default): close some, or ask a workspace admin to raise it") in place of
  "per-user terminal limit (32) reached — close some terminals" and
  "session limit (64) reached" — still 409 on `POST /term/sessions` and
  400 on a terminal's socket, whose start now says the words in the
  terminal. The limits a terminal's token has on the agent sessions it
  opens (D311) follow its person's limit: L − 1 open, L a minute. New:
  a Sessions section on `/xbin/limits` and the admin console's runtime →
  limits tab (each person's open sessions now, the limit that applies and
  where it comes from, an inline edit), `bx limits sessions`, and `GET
  /api/xbin/limits/sessions[/mine]`, `PUT /api/xbin/limits/sessions[/people/<user>]`
  ([isolation.md](/docs/isolation.md) §Sessions per person,
  [protocol/orgs.md](/docs/protocol/orgs.md)).

- agent template, Agent tab, workspace agent, chat kit: **slash commands
  of xbin's own** (D316). Typing `/` lists `/compact`, `/clear` (also
  `/new`), `/stop`, `/model`, `/help` and, where the surface has them,
  `/mode`, `/effort`, `/retry` (also `/resume`) and `/learn` — with an
  "xbin" chip, beside the commands a coding agent advertises. Each is a
  shortcut to an action the surface already has (Compact, Stop, a new
  conversation or session like this one — the old one kept —, the
  pickers, Retry, Learn skill), run by the page and never sent to a model;
  one that can't run now says why. A coding agent's own `/compact`
  or `/clear` wins and goes to it as text, as before (where it advertises
  no `/compact`, `/compact` says so and sends nothing); `/stop`, `/help`
  and a picker the surface has are always the page's own. Only an exact
  command runs: `/etc/hosts is broken`, a second line, or a line that
  starts with `//` or a space is a message. The chat kit is at revision 6:
  `/vendor/chat/commands.js` (the table and its rules) and
  `<bx-chat-composer xbinCommands noun agentName>` with
  `bx-chat-command` and `say()` ([frontend-kit.md](/docs/frontend-kit.md));
  a page that doesn't set `xbinCommands` is as before, and the template's
  page on an older xbind has no commands rather than failing
  ([elements.md](/docs/elements.md) §Agent tab,
  [workspace-agent.md](/docs/workspace-agent.md) §The agent's page).
- agent template, workspace agent: **a conversation idle for a while is
  compacted before it goes on** (D317). A provider caches a conversation
  for minutes, so the first answer after a long pause sends all of it
  again; now a top-level conversation idle for the config's new
  `idleCompactAfter` ("6h", "90m", "2d", "off"; the ⚙ Config tab's
  "Compact after idle"; off unless set) has its older turns summarised —
  before the next turn that starts from rest or a wait, or, in a workspace
  agent's session, as soon as its person opens it (the page's `PUT
  /ws/prefs {lastSession}`), or at the mark while the process happens to
  be up. **A workspace agent does it after six hours by default**, each
  person's own `idleCompact` of `/ws/prefs` over it. It keeps the newest
  ~8 000 tokens verbatim and runs only when at least 12 000 would be
  folded, and never while the agent is paused or a quota stops it; a skip
  is a journal step of kind `idle` the chat doesn't draw. The compaction
  step carries `seq`, and for this one `reason: "idle"` and `idleMs`: the
  chat says "Earlier turns were summarised after 9 hours without
  activity" — an older page shows today's line. Starting the backend
  compacts nothing ([workspace-agent.md](/docs/workspace-agent.md)
  §Running it; the template's `API.md` §The task and compaction).
- agent template, workspace agent: **summarised turns stay readable on the
  workspace agent's page** (D322). A compaction takes older turns out of
  what the model is sent, and no longer off the page: the person scrolls
  and loads earlier messages through the whole conversation; what the
  agent no longer has word for word is drawn dimmed (tokens only, 4.5:1 or
  more in both themes), its cards at their turns, dimmed with them, except
  what still waits for the person, which keeps the bottom in full; a
  question there nobody answered takes no answer. The compaction's line
  adds "Your agent now works from a summary of the dimmed turns above."
  and **Show the summary** unfolds that summary. For readers of the run
  view, additively: `GET /runs/{id}/view?limit=&before=&compacted=1` puts
  the compacted messages in the pages too, flagged `compacted: true`, by
  the same paging rules, with `summaries` — `[{step, id, uptoSeq,
  messages, at, text}]`, what each compaction step of the page folded its
  messages into; on the whole view `compacted=1` adds `summaries`; any
  other value is 400. Without it every page is as it was, and the model is
  sent the same either way. `model/session.js` takes the option
  `compacted` (off by default); the template's own page and the app's
  views leave it off and show what they did
  ([workspace-agent.md](/docs/workspace-agent.md) §The agent's page; the
  template's `API.md` §Paging the view).

- workspace agent: it sees the person's open sessions and ends the tile
  agents it started (D321). `GET /api/xbin/delegate/term-sessions` lists, to
  a person's workspace agent only, their open terminals and coding-agent
  sessions on the tiles the conversation is connected to as metadata — who
  opened each by xbind's own record, a name a person or a start gave it,
  when it started, when bytes last went through it (`lastIO`, to the second,
  never the bytes), and for a coding agent whether it works or waits for its
  person — with how many they hold against the per-person limit and how many
  it can't see. `POST /api/xbin/delegate/term-sessions/end {ids,
  evenIfWorking?}` ends the ones xbind says that agent opened at once; any
  other ends only under the person's approval of one request of the new kind
  `end` (its preview `end.sessions`; the approve's `end: [ticked ids]` and
  `knows: ["end"]`), and a session that works or waits for its person only
  with `evenIfWorking`. A delegate's `DELETE /api/xbin/term/sessions/{id}`
  of a session that works is now `409 {refusal: "working"}`, and a start's
  dry run at the limit says `refusalCode: "limit"`. The agent's tools
  `sessions` and `session_end`; xbin's sheet draws an end as a line per
  session, every one ticked; a tile agent the agent ended says "ended by
  your agent" on its card
  ([workspace-agent.md](/docs/workspace-agent.md#sessions-and-the-limit),
  [protocol/delegation.md](/docs/protocol/delegation.md#the-persons-open-sessions)).
- admin console, `/runtime`, `/sandboxes`, `/auth-overview`: **the
  runtime tabs for a big workspace** (D323). Resources and Sandboxes show
  the **active sandboxes**: how many run now and over the last minutes, in
  three classes — apps (tile backends, every deployment's and partition's
  generations), terminals (terminals and agent sessions) and sub-sandboxes
  (tile sandboxes a manager tile runs) — as figures beside a stacked chart;
  xbind keeps the history (`stats.active` on `GET /runtime`, `active` on
  `GET /sandboxes`, sampled every 2 s for 3 minutes from the sandbox
  registry's own table) and names each row's `class`. Sandboxes puts
  aggregate figures above its listing — by state, isolation and org, the
  memory in use, the oldest — each a filter; the listing sorts by tile,
  count, cpu, memory, pids or uptime and, past 100 rows, opens folded by
  tile or org. Components drops its uses column: a row opens to **uses**
  and **used by**, each a link to that row; every state badge has one
  width (a pending retry is said in its title and the open row); a control
  row filters by owner, state, runtime and sandbox and orders by name,
  state, runtime, owner, **created** and **last change** — `GET
  /auth-overview` now sends each component's `owner`, `createdAt` (its
  directory's birth time) and `changedAt` (the newest of a save xbind saw
  and its manifest's and index.html's modification times), both from the
  lookups the scan makes anyway. Resources is two tabs (live usage,
  brokered resources), the second sortable by every column. The vault page
  has a search. Filters, orders and tabs live in the console's hash, so a
  link keeps them. **An existing workspace gets the new console with `bx
  builtin update scaffold:tiles/admin`** (its copy is the workspace's; the
  older console keeps working against this xbind, which only adds fields)
  ([protocol/runtime.md](/docs/protocol/runtime.md),
  [protocol/grants.md](/docs/protocol/grants.md)). The chart also reads
  **the day**: xbind counts the three classes once a minute from the
  moment it starts serving and keeps 24 hours in memory (`active.long`:
  `intervalSec`, `since`, `points`, and with `?long=1` on `GET /runtime`
  or `GET /sandboxes` the `series`; the history starts at this xbind's
  start). A range control beside the chart picks 3 min, 1 h (the default)
  or 24 h, kept in the hash (`range=24h`); the chart says the range in
  words ("last hour, a point a minute", or "since 22:14, when this xbind
  started") and shows the range's **peak** ("peak 14 at 21:07"), the
  number to size limits by. Against an older xbind it shows 3 minutes, no
  control.

## 2026-12-12

- welcome tile: **the tour gives you time to follow it.** The pointer
  travels at half its speed and the pauses between a scene's steps are
  twice as long, so each step can be taken in before the next; typing,
  what builds itself on the drawn screen and its transitions keep their
  speed. The first scene, all pauses and pointer travel, takes about 7 s
  where it took under 4. The steps, Pause, Next step and the stills are as
  they were. A new workspace has it; an existing one keeps its own welcome
  tile until `bx builtin update scaffold:apps/welcome`.
- agent sessions: **an OpenCode session with internet no longer stalls or
  dies a few seconds in** (D306). In v0.3.92, where OpenCode became the
  default coding agent, a session whose network reaches the npm registry
  (`internet`, or a set that allows it) stopped answering after its first
  tool calls and never came back: OpenCode starts a package install of its
  own in `~/.config/opencode` as a session loads, and with the registry in
  reach OpenCode 1.18.32 never finishes it — it held 1 to 9 GB within a
  minute, against a sandbox capped at 2 GiB. A session with *its model
  only* was not affected. Two changes:
  - **OpenCode's own install no longer starts.** Before it starts
    OpenCode, the agent host marks its config directories
    (`~/.config/opencode`, `~/.opencode`, a tile's `.opencode/`) as having
    their packages: a `node_modules` directory and a `package-lock.json`
    (and a `package.json` where there is none) that name
    `@opencode-ai/plugin`. Nothing you put there is rewritten or removed.
    If a tool or plugin of your own imports that package, run `npm
    install` once in the directory.
  - **A sandbox that outgrows its memory cap is ended, never stalled.**
    Tile backends, restricted terminals and agent sessions had a soft
    memory ceiling (`memory.high`) an eighth under their cap. On a host
    without swap a process that held more than the soft ceiling was
    neither killed nor able to go on: it stalled for good, at full CPU,
    and nothing said why. The soft ceiling is gone: at the cap
    (`XBIN_LIMIT_MEM`, 2 GiB by default, or what a tile was raised to) the
    kernel ends the process, a tile's backend restarts with *OOM-killed*
    in its log and the alert that offers to raise its cap, and an agent
    session says "This session ran out of memory…" in its own log as it
    ends.
  A session that is stuck from before the upgrade ends with it; start it
  again. [isolation.md](/docs/isolation.md) §Resource limits,
  [overview/09-terminals.md](/docs/overview/09-terminals.md) §Agent
  sessions.
- theme: **new type: Atkinson Hyperlegible Next and Atkinson Hyperlegible
  Mono, a size up** (D305). The workspace's text is set in Atkinson
  Hyperlegible Next and its code and terminals in Atkinson Hyperlegible
  Mono, in place of Instrument Sans, Bricolage Grotesque and JetBrains
  Mono, and the type is larger: UI text 14.5px (was 13), timestamps and
  meta 14px (12), the caps label 13px (11), running text 15.5px (14), mono
  13px (12), headings 21px and 33px. Lines and rows are what they were. A
  tile that styles with the tokens changes with the workspace and has
  nothing to do. Worth knowing:
  - **Text is wider.** The same words take about 15 % more width as UI
    text, 25 % as meta, as a caps label or in bold, 11 % as running text
    and 10 % in mono; a terminal's cell is 8px wide at the default size
    (was 7), so it shows about an eighth fewer columns in the same width —
    a new tile window opens 784px wide (was 680), which keeps its
    terminal at 83 columns beside its tool strip. A layout that fit a
    label exactly may now truncate or wrap it: look at your tile once
    after the upgrade.
  - **The workspace agent's dock is wider**: `<bx-agent-dock>` opens
    480px wide (was 400) and resizes from 432px (was 360) to 720px, so
    its header keeps its title whole; a width a person kept below 432px
    opens at 432px. A shell that makes room on `bx-agent-dock {open,
    width}` has nothing to do.
  - **A tile window's status bar never cuts a short word**: a session's
    short name, the tile API and GPU pickers stay whole; the network and
    target pickers, the live reload chip and a long name give way first,
    and where the bar still doesn't fit it folds its pickers into one
    chip, as a window under 640px does ([elements.md](/docs/elements.md)).
  - **Weights are written as before.** `font-weight: 400` draws the text
    weight and `600`, `700` or `<b>` the strong one: the families are
    served as the cuts the design draws in (Atkinson's 450 and 780; mono
    500 and 800), so no rule has to name those numbers. `--bx-display`
    keeps true 600 and 800 for headings.
  - **Each role has a tracking**: `--bx-tracking-ui`, `-meta`, `-body` and
    `-code` are new, beside `-micro`, `-heading` and `-hero` (whose values
    changed: 0.09em, 0 and -0.01em). `body.bx` sets the UI one and `pre`,
    `code`, `kbd`, `samp` in a `.bx` document the code one. Where your own
    rule sets a role's font, set its tracking beside it — `font:
    var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta)`,
    `font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code)`
    — and give a control that takes `font: inherit` a `letter-spacing:
    inherit` too (the browser resets it on buttons and inputs). Without
    it the text still reads; it is spaced as its parent is. The one
    exception: an xterm.js terminal of your own takes the mono face with
    `letter-spacing: 0` — with a tracking on it, xterm draws every glyph a
    little further from its cell than the one before.
  - **`/vendor/fonts/`** serves the two Atkinson families (variable woff2,
    upright and italic) and JetBrains Mono 400 and 700, which the mono
    stack continues in for what Atkinson Mono, Latin only, has no glyph
    for (box drawing, arrows, Greek, Cyrillic), scaled to its cell.
    Instrument Sans, Bricolage Grotesque and JetBrains Mono 500 stay
    served and declared, though nothing of the workspace's draws in them:
    a document that named one of those families itself, instead of
    `--bx-sans`, `--bx-display` or `--bx-mono`, looks as it did.
  - A person's own terminal font size (the terminal's settings menu) is
    kept as they set it.
  - **The iOS app follows**: its large titles are Atkinson Hyperlegible
    Next 800, and its terminals, code and a native tile's `mono` text
    Atkinson Hyperlegible Mono 500 with 800 for bold (a terminal draws
    what it lacks in JetBrains Mono, as before); the native preview (`bx
    preview --native`) draws the same ([native.md](/docs/native.md) §Tokens).
  [frontend-kit.md](/docs/frontend-kit.md) §Theme,
  [theme-tokens.md](/docs/theme-tokens.md), [design.md](/docs/design.md)
  rule 5.
- hosting: **`XBIN_TEMP_DEMO=on` — a temporary demo workspace whose first
  visit asks nothing** (D304; [auth.md §Temporary demo
  workspaces](/docs/auth.md#temporary-demo-workspaces)). For a workspace
  made to be tried and thrown away, started with a model from the host's
  file (`XBIN_LLM_CONFIG`): xbind makes the vault's passphrase itself and
  opens the vault with it at every start (kept in `.xbin/demo.json`), the
  first-run sheet shows "Setting up your demo workspace" and makes one
  call (`POST /api/xbin/first-run/demo`) that creates the admin account
  `admin` with a random password nobody is told, and from then on the
  sign-in link signs any browser in as that account, in sessions that
  end when the owner token is rotated or token sign-in is turned off
  (both answer 409 to a caller signed in through the link itself). `GET
  /api/xbin/first-run` gains `demo`. **Whoever has the link is the demo's
  admin, and the vault's key lies beside its data: never for a workspace
  that holds anything worth keeping.** Off by default; nothing changes for
  a workspace without the variable, or for one whose accounts were made by
  people. Nothing to do in a workspace or a tile.

## 2026-12-11

- serving: **answers are gzip-compressed for a client that asks** (D303).
  A request that names `gzip` in `Accept-Encoding` — every browser, the
  app, `bx`, most HTTP libraries by default — gets what xbind itself
  serves as `Content-Encoding: gzip` when it is text or JSON of 1 KiB to
  8 MiB: a tile's files and documents, `/vendor/`, `/docs/`, xbind's pages
  and the API, on the console and the app's tunnel. A cold load of the
  workspace moves 1.6 MiB instead of 4.2, and at 1 Mbps the shell starts
  8.5 s after the navigation instead of 21.6. Nothing to do in a workspace
  or a tile: a client that doesn't ask gets what it got, and the decoded
  bytes and the `ETag` are the plain answer's. Only whole answers are
  compressed, and a flush is never held back, so WebSockets, ranges, event
  streams and anything sent as it is produced go out as before. **What a
  tile's backend answers is passed on as it comes, uncompressed** (xbind
  can't tell its answer from a stream); a backend that compresses its own
  answers is passed through. Calls over the gateway socket and published
  (ingress) routes are not compressed. Worth knowing if you read headers:
  a compressed answer's `Content-Length` is the compressed length — don't
  size a progress bar by it.
  [protocol/core.md](/docs/protocol/core.md) §Compression.
- dependencies: **security updates**. xbind is built with `go-jose` 4.1.6
  (SSO sign-in reads an identity provider's keys and tokens with it; 4.1.4
  could be made to panic or to exhaust memory by a crafted key set or
  token: GO-2026-6810, -6812, -6813), with `golang.org/x/net` 0.64.0
  (GO-2026-7051: a crafted host name could cost the workspace agent's web
  fetch excessive CPU; `x/crypto`, `x/sys` and `x/term` move with it) and
  with Go 1.27.5 (its standard-library fixes of December, among them
  GO-2026-7052 in the reverse proxy). The app tunnel's sidecar is built
  with `serde` 1.0.230; 1.0.229 was withdrawn by its authors.

## 2026-12-09

- tile sandboxes: **an output read that says the exec ended has all of its
  output**. `GET /api/xbin/sandboxes/<name>/execs/<id>/output` read the
  bytes, then the exec's state: an exec that wrote its last bytes and
  ended in between was answered `exited` with a `total` short of them, and
  a reader that stops at an ended exec once `end` reaches `total` lost
  them. Such an answer now reads the bytes again
  ([protocol/sandboxes.md](/docs/protocol/sandboxes.md) §Output); the
  sandbox-manager contract says the same of a manager's `…/output`
  ([sandbox-manager.md](/docs/sandbox-manager.md)), and the reference
  manager (`hack/fakesandbox`) keeps it.
- frontend: **an early loading indicator** (D298). While the workspace's
  `<bx-shell>` (or one of xbind's own pages' root elements) is not yet
  defined, `/vendor/theme.css` draws a short accent bar over "Loading the
  workspace…" from the first paint, and the undefined shell takes the box
  and canvas colour it will have; on a slow link a line under it says how
  much has arrived (`/vendor/bx-boot.js`, which `xbin-client.js` loads in a
  top-level document), and a page whose element never gets defined says
  it didn't start. Existing workspaces get it with no scaffold update; a
  tile document using none of these elements is untouched
  ([frontend-kit.md](/docs/frontend-kit.md) §The boot indicator).
- serving: **a tile's files revalidate instead of downloading every time**
  (D299). Under `/c/` on the workspace's origin, a file that is not an HTML
  document (up to 1 MiB) is
  `Cache-Control: private, no-cache` with a strong `ETag` of its bytes and
  `Vary: Origin`; `If-None-Match` is a `304` — so a reload fetches only
  what changed, and an edit is still seen on the next load. Documents,
  redirects, refusals and larger files stay `no-store`; a refused request
  never gets a `304` or an `ETag`. `/xbin/*` pages and `/docs/` carry a
  content `ETag` too ([protocol/core.md](/docs/protocol/core.md)), and so
  does `GET /api/xbin/openapi.json` (over half a megabyte, the same for
  every caller of one xbind: `private, no-cache`, was `no-store`). A
  sign-out (`POST /logout` with the session cookie) answers
  `Clear-Site-Data: "cache"`, and so does the sign-in page when a browser
  reaches it signed out, so what the browser kept to revalidate does
  not stay behind on a shared machine (browsers honour it over https).
  Where a sign-out could not take a file back it is not kept at all: the
  asset-token plane (`/c/~<token>/…`) and a tile's own origin
  (`--tile-assets=origins`) stay `no-store`.
  Nothing to change in a tile: code that fetches its own files gets the
  current bytes as before.
- `<bx-frame>`: **a tile says that a coding agent is working on it** (D301).
  While one of the viewer's own coding-agent sessions on the tile works,
  waits for them or has just finished, a 28 px strip of xbin's chrome along
  the bottom of the frame names the coding agent and its state — *is
  working on this tile*, *needs your answer*, *needs you to sign in*,
  *failed*, *finished* — that the person's workspace agent started it, its
  last line, and **Open** / **Answer** / **Sign in**, which open the tile
  window on that session; × hides it until the state changes. It sits under
  the page, never over it: while it shows, a fixed-height frame's iframe is
  28 px shorter (an auto-height frame grows by the strip instead), so a page
  that fills its viewport sees a smaller one then. Nothing for a tile to
  change. It reads the `?compact=1` session listing and `term` op `status`
  events the frame already hears ([elements.md](/docs/elements.md)
  §`<bx-frame>`).
- iOS app: **a tile's screen says it too** (D301) — the same strip, by the
  same rules, under the tile's page or native view, its button opening the
  session on the app's agent screen; Home's rows and a screen's cards show a
  working agent on the tile's sessions badge.
- `<bx-frame>`: **a loading bar** — a thin indeterminate bar along the
  frame's top edge while the tile's document hasn't fired `load` (the first
  load, a reload, a grant's re-navigation), shown only once the load has
  taken 300 ms.
- workspace agent: **a tile agent whose start names no coding agent runs
  on one the person is signed in to, else on OpenCode on the workspace's
  model** (D300; [workspace-agent.md](/docs/workspace-agent.md#which-coding-agent-a-tile-agent-runs-on)).
  After the person's own choices (the tile's remembered one, their
  preference), xbind picks the first coding agent, in the catalog's order,
  that runs on their own sign-in — a login a session saw, or a saved
  sign-in the approval offers — else the first the workspace's LLM
  connector serves with OpenCode ahead of the rest (was: Codex), else the
  first allowed. `GET /delegate/start-defaults` takes no `?tile=` too: the
  same answer for the workspace's rules alone, with no `chosen`
  ([protocol/delegation.md](/docs/protocol/delegation.md)). The workspace
  agent reads it each turn as a "Coding agents" line in its context, names
  a coding agent only when its person asked for one, and says so first
  when the one asked for needs a sign-in while another is ready.
- workspace agent: **an approval the agent's turn filed sits at the end of
  that turn, and — once the turn ended — xbin shows it where the message
  box is** (D302). The agent template's page (`ws/place.js` `compose()`,
  the native view too) places a request, a plan of admin changes and a
  brief after the last line of the turn whose tool call filed them (a turn
  ends at the person's next message or xbin's `[workspace updates — …]`),
  at the tail while that turn runs, and leaves a decided one where it
  waited; the filing call's row draws nothing. The marker is a quiet line
  and **Show it**. The page tells its dock what waits —
  `xbin:agent-waits {ids, busy, draft}`: xbind's request and change-set
  ids, oldest first, at most 16, and two booleans — and the dock
  (`<bx-agent-dock>`, `/xbin/agent`) shows the first one, as xbind lists
  and reads it, in its new foot (`<bx-agent-foot>`) below the page's
  frame: the approval sheet's own component (`<bx-agent-approve docked>`)
  or the plan's review (`<bx-agent-changes docked>`, with Open full
  review), armed afresh each time it appears, focus moved only to its
  heading, and "Or tell your agent what to do instead…" under it, which
  decides nothing. It tells the page `xbin:agent-docked {expanded,
  focus?}`, and the page hides its composer meanwhile. A page that never
  says what waits — an older one — has no foot; the sheet, the dialog,
  Review all and the tray are as before. Protocol:
  [delegation.md](/docs/protocol/delegation.md) §The chrome; builder page:
  [workspace-agent.md](/docs/workspace-agent.md).
- iOS app and native vocabulary: **the approval that waits docks above the
  composer in the app too** (D302) — `request` rev 2 adds `dock`, `more`,
  `busy` and `docked` ([native.md](/docs/native.md) §The workspace agent's
  nodes); the agent's native view places the first that waits before its
  composer, and the app draws it with Review… (its own sheet) and Not now,
  its card in the transcript a quiet line meanwhile.

## 2026-12-08

- **BREAKING, narrowly — "Allow every private host"
  (`imports.privateHosts`) is changed from an admin's own session alone**
  (D295; [migration note](/docs/changes/2026-12-08-private-hosts-write.md)).
  `PUT /workspace-settings` with `imports.privateHosts` now follows the
  rule `imports.allowHosts` has had since it shipped: a workspace admin in
  their own session (a cookie, a device, the root token — not viewing as
  someone), or the admin console's frame for its person. A terminal's or a
  coding agent's credential, a frame or backend of a tile that holds the
  xbin admin grant, and a view-as session get `403` with a sentence. In
  v0.3.91 they could turn the switch on: code in an admin's tile could not
  add one host to the list, and could allow every private host at once.
  The admin console's checkbox works as before.

## 2026-12-07

- app tunnel: the iroh sidecar is built with `serde_json` 1.0.157
  (RUSTSEC-2026-0649, a `RawValue` read from a map skipped JSON
  validation, and RUSTSEC-2026-0650, a deeply nested value could overflow
  the stack while it was parsed). Nothing else in its lock moved.

- **BREAKING — the Tile Manager's "from git" reaches this server's own
  network only when an admin allows the host** (D295;
  [migration note](/docs/changes/2026-12-07-git-private-hosts.md)). `GET
  /git/remote-info` and `POST /git/import` now follow the imports' host
  rule before anything is dialed or made: a repository on the server
  itself or inside its network answers `502 {refusal: "unreachable",
  marker: "private-host", host}` with the sentence that names the setting,
  until a workspace admin allows the host; under `--isolate` a host that
  isn't allowed is reached through the relay (public addresses alone).
  They still take `http://` and `git://`, ports and a credential in an
  https address; an address whose host xbind can't read (a stray `%`, more
  than one `@`, a host that ends in a number but isn't an IPv4 address
  written in full) is `400` with a sentence.
- **Imports from hosts a workspace admin allows, one by one; encrypted
  transports otherwise** (D295; [imported-tiles.md §Which
  hosts](/docs/imported-tiles.md#which-hosts)).
  - The workspace setting **`imports.allowHosts`**: host names
    (`git.corp.example`, that name alone), wildcards (`*.corp.example`),
    addresses and ranges (`10.0.0.0/8`: an address typed inside it, never a
    name by what it resolves to), at most 64. An allowed host is fetched on
    the server's own network whatever its addresses, over http and git://
    too. A write replaces the list, and is an admin's in their own session
    or the admin tile's (never a terminal's, a coding agent's or a tile's
    code: 403); `GET /workspace-settings` shows it to admins alone.
    `imports.privateHosts` stays: every private host.
  - **One strict reader of every address**: a `%` not followed by two
    hexadecimal digits, more than one `@` before the host, a host that ends
    in a number but isn't an IPv4 address written in full (`127.1`,
    `2130706433`, `0x7f000001`), a non-ASCII host — refused with a
    sentence, never dialed. A host xbind's resolver finds no address for is
    refused where git would run on the server's own network (every ssh
    source; https without `--isolate`) unless an admin allowed it by name.
    ssh never reaches the server itself: loopback and the unspecified
    addresses (`0.0.0.0`, `::`). A run on the server's network for a host
    no admin named dials the addresses xbind checked (https and http
    pinned for the run; an ssh run with a key xbind made connects to the
    checked address).
  - **`http://` and `git://` sources are refused** unless the host is
    allowed (or private while every private host is): `502 unreachable`,
    `marker: "insecure"`, with the https address to use — anyone on the way
    could swap the code xbind runs.
  - A refusal of a host carries **`marker`** (`private-host`, `insecure`)
    and **`host`** beside the sentence, on the look-ups and the acts, and a
    check's or a fetch's recorded refusal keeps them as fields
    (`state.check.marker`/`host`, `state.fetch.marker`/`host`), which the
    one click reads — never a host read out of a sentence. The
    private-host sentence now ends `a workspace admin can allow imports
    from <host> (the workspace setting imports.allowHosts).` Over ssh a
    failure shows only what git and the ssh client say themselves, never a
    server's banner or the far end's words.
  - Where a dialog refuses a repository on the server's own network, a
    workspace admin gets one button, **Allow imports from &lt;host&gt;**: the
    host goes on the list and the dialog looks again. The admin console's
    Imported tiles section has the list (**Private hosts imports may
    reach**, with Add and Remove) and **Allow every private host** under
    it.
  - **`bx import hosts`**, `bx import hosts add <host>`, `bx import hosts
    remove <host>` (admins).

- **Imports from private repositories: sign-ins the workspace keeps**
  (D296; [imported-tiles.md §Private repositories](/docs/imported-tiles.md#private-repositories),
  [protocol](/docs/protocol/imports.md#sign-ins-for-private-repositories)).
  A sign-in is a user name and a token or password, sent over https to the
  host it was made for alone, or an ssh key xbind makes — post-quantum
  (`ssh-mldsa44-ed25519`) when this server's ssh and the host both take it,
  else RSA 4096 with the reason. Its scope is the workspace (an admin's, for
  a host and path prefix), one imported tile, or a draft of yours before
  the tile exists. Secrets are sealed in the workspace vault and never
  answered, published or logged; every making, removal and use is audited.
  - New routes: `GET /imports/signins` (`?all=1`: every sign-in, for
    admins), `POST /imports/signins`, `DELETE /imports/signins/{id}` (an
    admin removes any), `POST /imports/signins/{id}/hostkey`. A sign-in
    whose secret was lost when the vault was set up again, or whose kept
    record isn't one xbind wrote, is listed `lost` or `broken` with the
    sentence in `error`, and never used; making a new one after the vault
    was set up again works. At most 500 sign-ins in all.
  - `GET /imports/resolve`, `POST /imports`, `POST /imports/attach` and
    `POST /imports/settings` take `signin` (a draft of yours; it becomes
    the tile's) — from your own session or the admin tile's, never a tile's
    credential; two requests can't make tiles with one draft (`409
    signin`). `GET /imports/resolve?tile=<path>` is a tile's own look-up
    (its Source section's Change… form), with its own sign-in. A tile's
    sign-in goes when the tile is deleted. A refusal of a host carries `needsSignIn: {host, prefix,
    kinds}` when a sign-in could open the repository, and `signin` when one
    was sent and refused; a changed host key answers `refusal: "host-key"`,
    a sealed vault `503 signin-unavailable`. `GET /imports` items carry
    `signin` (metadata; `{kind, scope}` alone for who can't change the
    tile's import settings). The `imports` event has the op `signin`
    (`{kind, scope}`).
  - A tile whose sign-in the sealed vault holds back isn't failing: no
    alert, nothing backs off; `state.fetch.error` says why.
  - `bx import signin`, `key`, `signins`, `signout`, `hostkey` ([bx.md](/docs/bx.md));
    `bx` never takes a token on its command line.
  - The sentences that said to edit `~/.ssh` of the account xbind runs as
    now offer both ways: a sign-in made here, or that account's own key.
  - **In the browser**: a look-up a host refused opens the sign-in form
    under the sentence in Create a new tile → Import from git and in Follow
    a git repository… — a user name and a token for https (the look-up
    runs again with it by itself), or **Make a key for this tile** for ssh
    (the key box: the public key with Copy, its type and why, the host's
    keys; **Look again**). A workspace admin can make it for every import
    from the repository's owner instead. The tile's Source section has a
    **Sign-in** row (Replace…, Remove, Show key, Sign in…, Look at the new
    key and Trust the new key, Make a new key); the admin console's
    Imported tiles section lists the workspace's sign-ins, adds and removes
    them, and shows the tiles' own
    ([imported-tiles.md §Private repositories](/docs/imported-tiles.md#private-repositories)).
  - An imported tile's failed check carries `state.check.signin: {needs?,
    refused?, hostKey?, unavailable?}` beside its sentence; a sign-in made,
    replaced or removed ends the 30 s sharing of the last check's answer.
  - **The workspace agent and private repositories.** What your agent reads
    of an imported tile now names the sign-in its updates use (whose it is,
    its kind and host, a token's user name, a key's type; never the secret)
    and what the last check said of sign-ins: one is needed, the host
    refused the one sent, the host's SSH key changed, or the vault is
    sealed. **What needs updating?** lists such a tile from its first such
    check, saying who makes or mends the sign-in and where: Create a new
    tile, then Import from git, for a new import; the tile's Deploy panel
    (Source section, Sign-in row) for one already imported; a workspace
    admin's console for every import from a host or an owner. The agent
    never asks for a token in the chat; if you paste one it won't use it
    and tells you to make the sign-in there instead. `GET /delegate/updates`'
    imports rows and `GET /delegate/tile`'s import gain `signin` and
    `checkSignIn` ([delegation](/docs/protocol/delegation.md)).


- **Imported tiles' sources follow Go's module semantics** (D297;
  [imported-tiles.md §Importing one](/docs/imported-tiles.md#importing-one),
  [protocol/imports.md](/docs/protocol/imports.md)).
  - **One form, `host/path[/folder][@ref]`.** Create a new tile → Import
    from git and Follow a git repository… show a pasted `https://` or
    `git://` address the short way at once (and a typed one once typing
    pauses): `https://github.com/acme/tiles.git` reads
    `github.com/acme/tiles`, with `Shown the short way: …` under the field
    — the text xbind records for it. A `git://` address becomes the https
    one, with **Keep git://** to put back what was typed. ssh, `http://`
    and browser addresses stay as typed. A spec whose folder would read as
    a page of its host (`github.com/acme/tiles//tree/x`) keeps its `//`.
  - **Where a repository ends is asked as `go get` asks**: on a host that
    isn't github.com, codeberg.org or bitbucket.org, a path without `.git`
    or `//` is first looked up on the host's `?go-get=1` page (its
    `go-import` tag) — GitLab subgroups, Gitea, Forgejo, sourcehut and
    vanity domains answer it — then probed as before. The source reads as
    typed; its `url` is the repository the page names. A page that names a
    repository on a host imports may not reach is `502 unreachable`.
  - **A repository that moved is followed to look, never to install
    unseen** ([imported-tiles.md §A repository that
    moved](/docs/imported-tiles.md#importing-one)): xbind follows the
    redirect git meets itself, hop by hop (at most 5, https only, each host
    under the rule of every source). A look-up answers where the
    repository is — `source` that address, **`movedFrom`** what was typed;
    the dialogs say `<typed> answers at <new> now.` — and the import
    records that address. An imported tile whose address starts to
    redirect installs nothing: its item's **`state.moved`** `{to, url,
    since, again?}` says where it answers, its managers are told once
    (alert `import-moved`), and the Source section's **Follow it there**
    (`POST /imports/moved {tile, to}`, `bx import moved <tile>`) makes the
    tile follow the new address — a roll back still reaches what it ran
    at the old one (`import.movedFrom`). When the old address answers by
    itself again (someone else may hold that name), it stays held:
    Follow the new address, or **Stay** with the old (`{tile, stay:
    true}`, `--stay`). One look-up makes at most 12 requests of xbind's own
    and takes at most 90 s. One that can't be followed says why:
    `<address> answers with a redirect xbind doesn't follow: <why>. …`.
  - **A host a page or a redirect named** — not the one you typed — is
    refused with `marker: "named-host"` and a sentence that says who named
    it; no dialog offers "Allow imports from …" for it.
  - **`POST /imports` takes `commit`** — the version the look-up showed —
    and answers `409 moved` when the repository names another by then: the
    create dialog and `bx import` look again and say the repository
    changed since. **`exact`** (POST /imports and /imports/attach) holds
    the look-up to the repository the source names — `409 elsewhere` when
    it followed a move or a page named another host: how a person's
    agent's import and follow lines are applied.
  - "Public" (xbind's own requests and every source's host) also leaves
    out NAT64, 6to4, Teredo, IPv4-compatible, site-local, reserved,
    benchmarking and documentation addresses. An `https://` address of a
    host without a dot (`https://gitserver/team/tiles.git`) keeps that
    address as its spec; an `@` that names nothing is refused.
  - A host that serves its repository as plain files stays refused; its
    sentence now says to import from an address a git server answers for,
    or to ask whoever runs the host.
- **Imported tiles in the shell, the tile window and the admin console,
  after the security reviews** (D293; [imported-tiles.md](/docs/imported-tiles.md)).
  - **Allow imports from private hosts** is a switch in the admin console,
    workspace → settings → Imported tiles (the workspace setting
    `imports.privateHosts`; off by default). Where a dialog refuses a
    repository on the server's own network, a workspace admin also reads
    where the switch is, with a button that opens the console there
    (`#settings/imports`); anyone else reads xbind's sentence alone. (Since
    D295, above: the switch is **Allow every private host**, under the list
    of hosts, and the dialogs' button allows the one host.)
  - **The import dialogs ask xbind sparingly.** Create a new tile → Import
    from git and Follow a git repository… look a source up at once on a
    paste or Enter and after 700 ms of quiet while you type (it was 400
    ms), spending at most half of the look-ups xbind lets a person make in
    a row; after a `429` or a `503` they say xbind's sentence and look
    again by themselves once its time has passed. A look-up superseded by
    a newer one is cancelled, its dry run too.
  - **Follow a git repository… after the repository moved on**: the act is
    refused (`409 moved`) and the dialog looks again by itself, showing
    What changes for the version the repository names now with a line
    saying so; you follow again. Nothing you didn't see is followed.
  - **A Fetching row** in an imported tile's Source section while fetching
    its versions fails (`state.fetch`): why, and when xbind tries again;
    a version waiting says it installs no sooner.
  - **Resume updates** now says xbind is checking the repository: it does
    so at once (D289), and installs what it finds as the tile's policy says.
  - **Resume live reload on an imported tile**: the live reload chip's
    menu and the Deployments panel offered no deployment while live reload
    had never been on one but `main`; each deployment now answers for
    itself (`main` stays locked), as the daemon and `bx` judge it (D292).
- **Imported tiles, and every tile with deployments: what two security
  reviews changed** (D293; [imported-tiles.md](/docs/imported-tiles.md),
  [protocol/imports.md](/docs/protocol/imports.md)).
  - **Deleting an account keeps its tiles' deployments.** `DELETE
    /users/<id>` now carries each orphaned tile's deployment record with
    it, as a transfer does. Before, the record kept naming the deleted
    owner and was ignored from then on: a pinned or protected primary went
    back to following its work tree, and an imported tile lost its lock.
    An imported tile whose record names another owner than the tile has
    (an owner store changed outside this xbind) is now **held** — `503`
    with a sentence, never run from its folder — until a workspace admin
    sets its owner again (`bx owner <tile> --transfer <owner>`).
  - **A pinned commit must be one the repository publishes.** A commit
    named by its id (`…@3f2a1c9`, `follow: {"kind": "pin", "name":
    "<commit>"}`) is accepted only when a branch or a tag names it or it is
    among the default branch's last 1000 commits; any other is refused
    (`404 ref` from resolve, `POST /imports` and attach; `400
    unknown-version` from `POST /imports/settings`) with `<source> doesn't
    publish commit <7 digits>: … Pin a tag or a commit of <branch>, or
    follow the branch it is on.` Hosts hand out commits by id that the
    repository never published (a fork's, a pull request's head): those
    could be installed and shown as the repository's. A pinned commit that
    is force-pushed away keeps running, and a person's check says so in
    `state.check.error`.
  - **Following a repository installs exactly what its dry run showed.**
    `POST /imports/attach`'s dry run answers `commit` (the version's whole
    commit id), and the act takes it back as `commit`: it installs that
    commit or answers `409` `moved` when the repository names another
    version by then. **On a protected primary `commit` and `seq` are now
    what the act requires** (`expect`, the short checkpoint id, is still
    compared when sent, and no longer enough: `400 … name the commit you
    reviewed (send commit and seq)`). `bx import attach` sends it.
    `POST /imports/update` and `/imports/fetch` refuse hex digits that
    name two versions (`400 unknown-version`): send the whole commit id.
  - **The routes that make xbind dial a git host answer only their own
    callers, and are bounded** ([protocol/imports.md §Routes that
    dial](/docs/protocol/imports.md#routes-that-dial)). `GET
    /imports/resolve` and **the existing `GET /git/remote-info`** refuse a
    navigation, and a cookie session whose request isn't this workspace's
    own page's fetch (`Sec-Fetch-Site: same-origin`): `403`, `refusal:
    "not-a-page-request"`. A link on any web page could otherwise make a
    signed-in person's xbind dial a host of its choosing. **A browser
    that sends no Fetch Metadata (before 2023) can no longer use these two
    look-ups with its cookie**; `bx`, the app, terminals and tile frames
    (a credential of their own) are unaffected. Those two, `POST /imports`
    and `POST /imports/attach` are counted per person (12 at once, one more
    every 5 s, 2 at a time: `429` + `Retry-After`, `refusal:
    "rate-limited"`, `retryAfter`) and share the update service's four git
    conversations (`503`, `refusal: "busy"`, when none is free in 20 s).
  - **A roll back names a version the tile ran from the repository it
    follows now.** A tile that stopped following one repository and follows
    another could be rolled back to the first one's commits (`400
    unknown-version` now).
  - **Filling an imported tile's folder is all or nothing.** When someone
    writes a name into the folder while it is being filled, the fill takes
    back what it had written and answers `409` `not-empty` naming what is
    there; before, it left half the files and a `.xbin-seed-…` directory
    behind, and every later fill and stop-following was refused.
  - **A check from a tile's own session only looks.** `POST
    /imports/check` applied the update policy for the tile's own terminal
    and coding-agent tokens too, so a session inside the tile's sandbox
    could make `main` install an update at a moment of its choosing. It now
    looks only, as a person's workspace agent's does, and its answer
    carries `note` saying so; `bx import check` in a tile's terminal prints
    it. A person's own session, and the admin tile under their login, apply
    the policy as before. `POST /imports/attach` answers `403` before `404`:
    someone who couldn't manage a tile at a path no longer learns from it
    whether one exists.
  - **A repository can't fill the disk.** One fetch brings at most 4 GiB
    (twice what a tile may hold) and is cut off there (`… is larger than a
    tile may be (4 GiB)`); a fetch that fails, is killed at its time
    limit, or whose version the checkpoint store refuses leaves nothing in
    `.xbin/imports` (it left the half-received pack, for ever); and a tile
    whose versions can't be fetched backs off — an hour, four more, then
    once a day (`state.fetch: {failures, next, error}` in `GET /imports`)
    — instead of fetching every hour. Where cgroups are on, the git that
    talks to a repository runs under a 2 GiB memory and a 256-process cap.
  - **The tile you are shown is the tile that runs.** An imported version
    is refused (checkpoint refusal `tree-hygiene`, `400 not-a-tile` from
    resolve's `notATile`, `POST /imports` and attach) when its folder is
    one git's own tools never write — a name twice, entries out of order,
    a name holding `/`, names that differ only in case, a name a file
    system reads as `.git` — or when its `xbin.json`, `scope.json` or
    `native.js` is a symbolic link: the manifest read to show a tile and
    the one read to run it could be different files. **A repository
    served as plain files ("dumb" HTTP) is no longer imported**: `502
    unreachable`, `<address> serves its repository as plain files, not
    through a git server: …`.
  - **BEHAVIOUR CHANGE (imported tiles, unreleased until today): imports
    are fetched from public hosts only, unless an admin allows private
    ones** ([imported-tiles.md §Which
    hosts](/docs/imported-tiles.md#which-hosts)). A source whose host is
    the server itself or inside its network (loopback, private and
    link-local ranges) is refused with `502 unreachable` and `<host> is
    inside this server's own network. Imports are fetched from public
    hosts: a workspace admin can allow private hosts for imports (the
    workspace setting imports.privateHosts).` — by `GET /imports/resolve`,
    `POST /imports`, attach, and at an import's daily check. **New
    workspace setting** `imports.privateHosts` (`PUT /workspace-settings
    {"imports": {"privateHosts": true}}`, admin; shown in `GET` only when
    true). With `--isolate` the default is enforced by the network (the
    sandbox's relay reaches public addresses alone); without it, by
    resolving the host first, which is weaker. An ssh source is refused
    only when it names the server itself. git follows no redirect any
    more (xbind follows a moved repository's itself, hop by hop, each
    hop judged: D297 above), and a server's own error text (git's `remote:`
    lines) is never shown or recorded. `POST /git/import` and `GET
    /git/remote-info` reach what they reached.
  - **`bx import upstream` checks where it pushes** ([bx.md](/docs/bx.md#notes-per-command)).
    It asks xbind what the tile follows (`GET /imports?tile=`; skipped
    when xbind isn't in reach) and, **when the work tree's import commit
    names another repository — or the tile follows none any more —
    refuses with exit 3 until the destination is named with `--to`, even
    with `--yes`**. The destination is printed before every push
    (`Destination: <address>, branch <name>`). A commit that only carries
    the import trailers is no longer taken for an import commit (it must
    have at most one parent and lead back through import commits alone),
    and nothing a shared work tree's `.git/config` names — a file-system
    monitor, hooks, content filters — runs as the person sending.
  - Smaller: an import's stage is removed under its lock; a direct tool
    run ended at its output bound ends what it started; every temporary
    stage is swept when xbind starts.
- **Imported tiles: a tile whose code comes from a git repository**
  (D288, [imported-tiles.md](/docs/imported-tiles.md)). `POST
  /api/xbin/imports {source, path?, owner?, follow?, policy?, dryRun?}`
  imports a repository, or one folder of it (`github.com/acme/tiles/calendar`,
  `…@v1.2.0`, a git address, a browser address), as a tile whose `main` is
  pinned to a checkpoint xbind made from one commit; the tile's directory
  stays empty, and the repository stays the source of truth. `GET
  /api/xbin/imports/resolve?source=` says what a source is before anything
  is made; `GET /api/xbin/imports[?tile=]` lists the imported tiles a
  caller may read ([protocol/imports.md](/docs/protocol/imports.md)). An
  `xbin.json` or `index.html` must be at the folder, not at the
  repository's root; a tile with a backend needs `--isolate`; a refused
  import leaves nothing behind. The existing one-time clone (`POST
  /git/import`, the Tile Manager's "from git") is unchanged.
  **The lock:** on an imported tile nobody — tile managers and workspace
  admins included — deploys other code onto `main` or moves the primary:
  `deploy`, `promote`, `rollback`, reload now, live reload onto `main`,
  `primary` and `protect` answer 409 with the new `refusal: "imported"`
  (also on their `can` entries in `GET /deployments`). Restart, the tile's
  other deployments, its data and settings are as before.
  **Additive, for every tile:** the deployment record takes an `import`
  field (no schema change: an xbind that predates it keeps the field and
  treats the tile as one with a pinned `main`); the deploy log a `how` and
  a `feed` of `import`; `GET /components` entries an `import` object;
  `GET /deployments` an `import` field and `refusal` beside a `can`'s
  `why`; `/ws/events` an `imports` event type. **Code API:** `GET
  /code/tree` and `GET /code/file` gain `readonly` beside `writable:
  false` — the word for why (`access`, `path`, `sealed`, `binary`,
  `notfile`, `imported`); on an imported tile whose directory was never
  filled they read the commit `main` runs, and `PUT /code/file` there is
  409 `imported`. A clone of such a tile is refused (there is nothing in
  the workspace to copy).
- **Imported tiles stay up to date** (D289, [imported-tiles.md
  §Updates](/docs/imported-tiles.md#updates)). xbind asks each imported
  tile's repository once a day — at a time of the tile's own — what it
  publishes, and installs a newer version once this workspace has seen it
  for the tile's **wait** (one day by default, D294 — a tile or the
  workspace sets `0s` for at once; counted from the first sight, never from
  the commit's own date; the version an import or a follow brings in never
  waits), and only while the repository still publishes it. A version that fails, or would switch the partition mode,
  or uses what doesn't exist here, waits for a tile manager; mode
  **notify** tells the managers and installs nothing. An import with no
  `@ref` now follows the repository's **release tags** when it has any for
  that folder (`calendar-v1.2.0`, `tiles/calendar/v1.2.0`, `calendar@1.2.0`
  or the repository's own `v1.2.0`), else its default branch; `@calendar-v*`
  names a prefix. **New routes** ([protocol/imports.md](/docs/protocol/imports.md)):
  `POST /api/xbin/imports/check {tile, install?}` (write access; a person's
  workspace agent may call it, and it only looks), `/imports/update {tile,
  to?, expect?}` (Update now, or roll back to a version the tile ran, which
  holds updates there; any other commit is refused), `/imports/fetch {tile,
  commit}` (a version's checkpoint, for the diff), `/imports/settings
  {tile, policy?, follow?, hold?}` and `/imports/detach {tile}` (stop
  following) — the last four a tile manager's, in their own session. The
  workspace's defaults are `imports: {mode, wait, every}` of `GET/PUT
  /workspace-settings`. **Additive:** `GET /imports` items gain `next` and
  `installing`; the deploy log's import entries `import: {commit, tag?,
  subject?}`, the version each install installed — every install has one,
  also of a version whose files main already ran (it builds and restarts
  nothing), and two versions with the same files are each named by their
  own; `GET /alerts` the kinds `import-update`, `import-review`,
  `import-failed`, `import-unreachable` for the tile's managers (and one
  push notice each, kinds `tile.import-…`); the `imports` event the ops
  `checked`, `available`, `installing`, `updated`, `failed`, `review`,
  `held`, `resumed`, `settings`, `detached`; `GET /tile-status` an `import`
  object. `GET /components/<path>` and `GET /components` now give an
  imported tile's `import` only to whoever may read the tile, and its
  `update`/`held` only to its writers. **`bx import`** imports a source
  (`bx import github.com/acme/tiles/calendar`, asking first), and `ls`,
  `status`, `check`, `update [--to]`, `hold`, `resume`, `set`, `detach` and
  `attach` act on an imported tile; `bx ls` and `bx status` say what an
  imported tile runs ([bx.md](/docs/bx.md)). Without isolation, a tool xbind
  runs on a cancel or deadline is now ended with everything it started.
- **Workspace agent: imported tiles as plan lines** (D291). Three new line
  kinds — `tile.import {source, name?, owner?, follow?}` (a plan's line),
  `import.update {tile, to?}` and `import.settings {tile, mode?, wait?,
  follow?, hold?}` — applied as the approving person through `POST
  /imports`, `/imports/update` and `/imports/settings`. xbind writes each
  line from its arguments and its own records, **without contacting the
  repository**; an import line always says it runs outside code (`CODE:
  …`) in the item's new `notes` and **starts ticked** like any line (D294:
  a change set item's `notes` are xbind's words in a warning's form that
  leave the line ticked; `warnings` still untick; the Go SDK's
  `ChangeSetItem` gains `Notes`; a chosen line that carries notes is
  applied only when the approve's `knows` names `"notes"` — the web's
  review and the app send it — so a client that doesn't show them never
  applies it); applied, an import or follow line must end on the
  repository it showed (`exact`: a repository that moved since, or a host
  that names one on another host, fails the line and nothing is made); a later line of the same plan may not name the imported tile
  ("import it first; plan the rest once it is there"); updates and
  settings are a tile manager's. They are newer kinds: an approve applies
  them only when its `knows` names them (`tile.import`, `import.update`,
  `import.settings`). The agent looks at a repository only through the web
  read (`repo_look`, offered where the web is on) and asks what it
  publishes with `import_check`, which never installs
  ([protocol/delegation.md §An imported tile's lines](/docs/protocol/delegation.md),
  [workspace-agent.md](/docs/workspace-agent.md#imported-tiles)).
- **Workspace agent: following a repository, stopping, and what needs
  updating** (D291). Two more line kinds: `import.attach {tile, source,
  follow?}` makes a tile that exists follow a repository (noted `CODE:`,
  starts ticked; applied as `POST /imports/attach`'s dry run and then
  the act naming the `checkpoint` and `seq` it answered, both as the
  approver, so a protected `main` takes it and a repository that moved in
  between changes nothing) and `import.detach {tile}` makes an imported
  tile stop following (`POST /imports/detach`); both are a tile manager's
  and newer kinds an approve names in `knows`. `GET /delegate/updates`
  gains `imports` rows — the person's imported tiles they may write whose
  updates need someone, each with the line xbind names (`line`: an
  `import.update`, or an `import.settings` that resumes held updates) or a
  `check` — and `GET /delegate/tile` gains `import`. A line's source is
  now read as xbind reads it everywhere (canonical spec, its refusals),
  and the line and the call come from that one reading: the host first and
  in full (`evil.example:acme/x (over ssh, as user github.com)`), a source
  still holding an `@` blocked; with no `@ref` it says "it follows the
  repository's version tags, or its default branch when it has none". A
  settings line that may install a version at once (resuming, `notify` to
  `auto`, a shorter wait) is noted `CODE:` with that version, and starts
  ticked (D294). Additive: an older client reads
  the rows as unknown fields and the kinds as lines it can't tick
  ([protocol/delegation.md §Updates](/docs/protocol/delegation.md)).
- **`bx import upstream`** (D292). In an imported tile's work tree, it
  sends the commits made since the imported version to the tile's
  repository as a branch (`xbin/<tile>`, or `--branch`; to `--to` another
  address, such as your ssh address or a fork), with your own git and
  credentials, and prints where to open the pull request on github.com,
  GitLab and Gitea/Forgejo hosts. The commits are replayed onto the
  repository's commit the import names, under its folder, with authors,
  dates and messages kept; a history with merges goes as one commit.
  `--patch` writes the series instead, `--dry-run` changes nothing; it
  never forces a push, and asks before pushing (or needs `--yes`); `--squash`
  sends one commit. With `--new-folder <folder> --to <address> [--onto
  <branch>]`, a tile that isn't imported sends its whole history as a new
  folder of that repository (a monorepo's `tiles/calendar`), and is told the
  next steps: merge, tag a release, `bx import attach`. xbind is not involved
  ([bx.md](/docs/bx.md#notes-per-command)).
- **Changing an imported tile, and making an existing tile one** (D292,
  [imported-tiles.md](/docs/imported-tiles.md#changing-an-imported-tile)).
  **The editable deployment:** `POST /deployments/add` that reads the work
  tree (`bx deployment add dev --attach`) on an imported tile whose folder
  was never filled now fills it first — the files of the version `main`
  runs, as a git repository whose newest commit is that version's import
  commit — records `import.seeded`, and then adds the deployment; before,
  it answered 409. A dry run carries the new `impact.fills` and writes
  nothing; a folder that holds somebody's files answers 409 with the new
  `refusal: "not-empty"`, naming them. **`import/main`:** an imported
  tile's checkpoint remote also serves the version `main` runs as
  `refs/heads/import/main`, with the import's earlier versions behind it,
  so `git fetch xbin-deploy && git merge import/main` brings a newer
  version into the work tree. Sessions of a tile with a deployment record
  now get a second fetch refspec for it
  (`+refs/heads/import/*:refs/import/*`, `GIT_CONFIG_COUNT` 5 instead of
  4); on a tile that isn't imported it matches nothing. **`POST
  /api/xbin/imports/attach {tile, source, follow?, policy?, dryRun?,
  expect?, seq?}`** makes an existing tile follow a repository in place
  (tile managers, in their own session): the dry run says whether the
  repository's version is identical to what `main` runs (`same`, `changed`);
  the act deploys it, and the tile becomes an imported one only when that
  deploy goes through — a deploy that fails leaves it exactly as it was.
  The tile's own files are kept (`import.seeded` with an empty `commit`).
  **`GET /api/xbin/imports`** items gain `workTree` for a caller who may
  write the tile (`{seeded, adopted?}`; with `?tile=` also `linked`,
  `base`, `ahead`, `behind`, `dirty`, computed on request). **Stop
  following** fills a never-filled folder first, so the tile it leaves has
  files. `GET /deployments/log?id=` answers for the deploy of an attach on
  a tile without deployments. Additive, except the 409 that became a fill
  ([protocol/imports.md](/docs/protocol/imports.md),
  [protocol/deployments.md](/docs/protocol/deployments.md)).
- **Base image: OpenSSH 10.6p2, for post-quantum ssh keys** (D296). `ssh`,
  `scp`, `sftp`, `ssh-add`, `ssh-agent`, `ssh-keygen` and `ssh-keyscan` in
  terminals, agent sessions, backends and the sandboxes xbind runs git in
  are OpenSSH 10.6p2 (Ubuntu 26.04's own is 10.2p1, and no Ubuntu package
  has 10.6 yet). It knows the hybrid post-quantum key type
  `ssh-mldsa44-ed25519` (`ssh-keygen -t mldsa44-ed25519`), which a host
  accepts only once its own ssh server knows it (none of the big git hosts
  does yet). It reads the same
  `/etc/ssh/ssh_config`, and `/usr/bin/ssh` and its siblings lead to the
  new programs, so git and every `PATH` find 10.6; Ubuntu's copies are
  kept in `/usr/lib/openssh/distrib/`. Two things Ubuntu's patched build
  allowed are refused, as upstream OpenSSH refuses them: Debian's own
  options (`GSSAPIKeyExchange` and its kin: "Bad configuration option"),
  and a `~/.ssh/config` its group may write ("Bad owner or permissions":
  `chmod 600 ~/.ssh/config`). Host-based login (`ssh-keysign`) is not
  included. Terminals and agent sessions pick it up on their next base
  update.

## 2026-12-06

- **Imported tiles in the shell and the tile window** (D290, D292,
  [imported-tiles.md](/docs/imported-tiles.md)). Create a new tile →
  Import from git imports a repository or a folder of one in one act; the
  Deploy panel's Source section, its acts and the status bar's chip follow
  the tile's `imports` events; **Follow a git repository…** (Deploy →
  tile-wide, tile managers) makes an existing tile follow one; an editable
  deployment's row says how its files stand to the import, with the git
  commands to copy. `GET /api/xbin/imports/resolve` now also answers
  `tagPrefix`, the release tags' prefix (`calendar-` of `calendar-v1.2.0`;
  `""` for the repository's own or none), whatever the source follows, and
  `POST /api/xbin/imports/attach` takes `commit` (the dry run's
  `version.commit`): an act whose source names another version now is
  refused with 409 `moved`. Additive
  ([protocol/imports.md](/docs/protocol/imports.md)).
- **The tile window has an Assistant** (D287). A coding assistant beside
  the editor: **Assist** in the window's tool strip, **Assistant** in a
  file's head, or Ctrl/Cmd+L in the editor (which also adds the selection
  to the next message) opens it as a tab, split to the right of the pane
  in focus. It runs in the person's browser on the workspace's LLM
  connector — no key reaches the page — reads the tile's files (unsaved
  edits included) and **proposes** changes: each shows in the file's
  editor as chunks to accept or reject one by one or all at once, and its
  list in the panel says what the person decided. **Nothing is written
  before the person accepts**; accepted text is an ordinary, undoable edit
  that autosave saves. It runs no commands (the Agent tab's coding agents
  do). Ctrl/Cmd+K in the editor rewrites the selection (or writes at the
  cursor) from one instruction, streamed in as a pending change.
  **Who:** a person with terminal level on the tile, when agent sessions
  are offered the connector (`bx llm sessions agents=on`, the default) —
  whatever the people switch says; their calls are metered to them and
  the tile and held to the tile's orgs' model rules. A person who may only
  read the tile is served only when the people switch admits them
  directly, and the assistant then explains changes and proposes none.
  **What an admin sets:** an upstream and the default model on the LLM
  page (the assistant's model picker preselects the default), the agents
  switch, quotas. When the connector says no, the panel says why in plain
  words and what an admin changes. The conversation stays for the tab's
  life (sessionStorage), with the tab moved, closed and opened again, and
  with New chat the proposals still waiting keep their rows
  ([llm.md](/docs/llm.md) §The tile window's assistant,
  [frontend-kit.md](/docs/frontend-kit.md)). A deployment's frame
  (`<bx-frame src="apps/x+dev">`) now reads and edits its tile's files in
  its window, as a window showing a deployment does; before, its code
  tools found nothing. **Code API:** `GET /code/tree` gains `writable`
  (this caller could write files there now); additive
  ([code.md](/docs/protocol/code.md)).

- **The tile window edits files** (D286). A file's tab
  (`<bx-code-view>`, the same element and attributes) is now an editor,
  CodeMirror 6 on the workspace's theme, for a person with terminal level on
  the tile (the server's `writable`); anyone else sees it read-only, as
  before. It saves itself about a second after the last keystroke and at
  once on Ctrl/Cmd+S, blur, a tab switch and closing (the person's
  **Autosave** switch, the `editor` pref, turns that off); a file changed
  on disk meanwhile is never overwritten — both texts show as a diff with
  Keep mine and Take theirs; a file with nothing unsaved follows the disk.
  The gutter marks lines changed since the last commit, with a look back
  and **Revert this change**; autocomplete takes the language's
  completions and the words of the tile's open files; Files has **New
  file**. For shell code (the tile window's assistant): the window's open
  files are `/vendor/code-buffers.js` — `buffersFor(tile)` with
  `active()`, `open()`, `read(path, {proposed})`, `propose(path, text,
  {label})` (shown as chunks the person accepts or rejects; nothing is
  written before) and `on('change')`, and `setInlineProvider(fn)` behind
  Ctrl/Cmd+K; Ctrl/Cmd+L dispatches `bx-assist-open`
  ([frontend-kit.md](/docs/frontend-kit.md),
  [elements.md](/docs/elements.md)). CodeMirror is vendored under
  `/vendor/cm/` — each package's own ESM file, its imports rewritten to
  `/vendor/cm/` URLs: no build step, no import map. Saves are ordinary
  saves: live reload is unchanged. The app's Code tool stays read-only.

- **Code API: a tile's files are written from the tile window's editor**
  (D285). New: `PUT /api/xbin/code/file?component=<path>&file=<rel>`
  `{content, base}` → `{path, rev, size}`, for a person (their own
  session, app or device, or the owner token) with **terminal** level on
  the tile the file lies in — whoever can change the tile's code in its
  terminal, and nobody else: never a tile's credential, a terminal's or
  agent session's token, view-as or a workspace agent. `base` is the rev
  last read: a file that changed since is `409 {refusal: "changed", rev}`;
  `base: ""` creates the file and its directories (`409 {refusal:
  "exists", rev}` over one). Written as sent (line endings kept), through
  a temporary file renamed over it, following no link; mode bits kept, a
  new file 0644. Refused: over 512 KiB (413), a NUL byte, a path under
  `.git`, `.xbin`, `node_modules` or `data`, a link, FIFO or directory at
  or on the way to the target, a tile deployment's checkpoint. A write is
  a save like any other: the tile reloads and its backend rebuilds (a
  failed build leaves the running backend serving), or, live reload
  paused, it counts as drift. `GET /code/file` gains, beside `content`,
  `rev` (the bytes' SHA-256; also the answer's strong ETag, and
  `If-None-Match` answers 304) and `writable` (this caller could write it
  now), and `&at=head` answers the file as committed at HEAD (`{path, at,
  content, rev}`, or `absent` / `norepo`), read by confined git. Existing
  members and answers are unchanged
  ([code.md](/docs/protocol/code.md)).

- **LLM connector: a person's call for a tile** (D287). A person's call
  with `X-XBin-LLM-Tile: <tile>` — the tile window's assistant sends it —
  is admitted when they have terminal level on that tile and agent
  sessions are offered the connector (`sessions.agents`), whatever the
  people switch says, and is then the tile's call for them: metered to
  the person and the tile, held to the tile's orgs' model rules (`GET
  /llm/v1/models` lists only what they allow; `GET /llm` answers
  `component`). Otherwise the header changes nothing — the people switch
  decides, the call is never metered to that tile — and the refusal says
  why the tile didn't admit it ([llm.md](/docs/llm.md) §Who may call,
  [protocol/llm.md](/docs/protocol/llm.md)).
- **Agent template: Settings › Recreate sandbox lets the project's owner
  pick the new sandbox's manager, image, size and network** — say, a bigger
  instance size. The form starts from the settings the sandbox has now and
  offers what the new-project wizard offers (each size said with its CPUs,
  memory and disk); change what you want and press Recreate sandbox once.
  It says first what happens to the old one: still there, it is left as it
  is (not deleted) and what was never pushed stays only there; gone, what
  was never pushed went with it. Settings › Status now shows the sandbox's
  settings, and a project keeps them: a later recreate without new settings
  (the API without `new`) makes the same again instead of the manager's
  defaults (a project from before this whose sandbox is already gone knows
  only its manager: pick the rest in the form). `GET /projects/{pid}/status`'s `sandbox`
  gains `provider`, `image`, `size`, `egress`; `POST
  /projects/{pid}/sandbox/recreate` refuses (400) a `new` image, size or
  egress its manager doesn't offer and answers `new`. A workspace that
  could not be made now shows on the web's Settings too, with Retry,
  Change settings… (the same form) and the provider's words behind
  Details (on the Activity tab too, those words now wrap instead of running
  off the side); the new-project wizard's sandbox step on the app gains the
  image and size pickers. Additive.
- **Agent template: pull requests from a project's tasks no longer name the
  task by its number.** A task's number is the project's own, and `#3` on
  GitHub (and the other providers) links to that repo's issue or pull request
  3 — an unrelated one. The pull request the platform opens is now titled with
  the task's title without a leading label (`#3 `, `3. `, `Task 3: `…), and a
  task title longer than 80 characters is shortened at a word with "…", no
  longer cut inside one. Its description, unless a person gives one, is what
  the branch's commits say — the only commit's message, or the subjects of
  several — then `Closes #12` for the issue the task was made from, as before;
  no more "Opened for task 3 of the project …". Task agents (the built-in
  agent and coding agents) are told that task numbers stay out of commit
  messages, pull requests and comments, and that their commit messages become
  the pull request's description; the coordinator, that a task's title becomes
  its pull request's title, so it is a plain summary of the change. A done
  task's follow-up form is titled `Follow-up: ‹title›` (was `Follow-up to #N:
  …`). Branch names are unchanged (`‹prefix›/‹n›-‹slug›`). An agent made from
  the template gets this when it takes the template's update; pull requests
  already open keep their title and description.
- **Agent template: a project whose sandbox could not be created says so in
  plain words, with Retry.** The project's note reads "couldn't create the
  project's workspace — the sandbox service is still starting up…" instead of
  the manager's raw error and a millisecond retry hint; the provider's own
  words ride in the event body's `detail` (shown behind a Details toggle on
  the Activity tab), in the job's `error` and in the server log.
  `GET /projects/{pid}/status` gains `workspace {failed, text, detail}` while
  the project has no sandbox and its sandbox job failed; Settings › Status
  shows it with Retry (on the app; on the web too, see above). Retry is `POST /projects/{pid}/sandbox/recreate`
  without `new`: for such a project it now queues the sandbox job again with
  the same settings and the same `clientId` (a create whose answer was lost is
  taken up, never made twice; `POST /projects/{pid}/warm` does the same) —
  before, it answered 409 "the project's sandbox is being made" because the
  settings it asked for were still waiting. That 409 now means only that the
  sandbox job is queued or at work. Additive.

- **Agent template: a task whose workspace has just become ready is no longer
  in Needs you.** Between its workspace turning ready and its first turn
  starting, a task's run is at rest with nothing to show, and the board put it
  in Needs you. It now stays in Working (state `working`) until its first turn
  ends; `preparing` (the workspace being made) is in Working too, not Queued.
  Real waits (a question, an approval, a sign-in, a failure, a block on a
  person) still derive `needs-you`.

- **Agent template: a project page says what its workspace is doing.**
  After a project was created the page showed nothing while its sandbox was
  made — often minutes — and then a task or a failure. `GET /projects/{pid}`
  now carries `workspace` (`state` pending / queued / creating / ready /
  failed, `since`, `step`, `waiting`), derived from the project's sandbox
  and repo jobs, and the page shows "creating the project workspace…
  3m 10s", then "workspace ready", with a placeholder card for the starter
  task in Queued until it is made. A new field: nothing to do.

- **Agent template: a task is woken by its CI result, and waits for it in
  the open.** A task whose turn ended while its pull request's checks run
  reads "awaiting CI" in the Pull request column, not Needs you (one its
  coordinator handed to you stays in Needs you), and the "stopped before
  finishing" check no longer flags an agent whose only open item is those
  checks. When they pass, a task at rest gets one input saying so, as it
  already gets the failing jobs and their logs when they fail; its brief
  tells it to end its turn once its work is pushed, not to wait for or
  poll the checks. Both inputs follow the project's `policy.ci.autoFix`
  ("Tell a task when its CI fails", on by default): off, the task gets
  neither and the events alone are written, as before.

- **Agent template: a finished task that delivers an answer settles itself
  to done.** The starter's first task (and any answer task, whoever
  created it) no longer waits in Needs you for a settle nobody could
  give: once its turn ends with an answer and its dream round is over it is
  `done`, with a line of what it delivered. Tasks with a pull request, a
  question or a block are untouched; `POST /runs/{id}/task/settle` still
  moves it anywhere. Nothing to do.
- **install.sh: an upgrade no longer walks the workspace.** In system mode
  the installer ran `chown -R xbin:xbin /opt/xbin` on every run, and the
  workspace is inside `/opt/xbin` by default: one metadata write per file,
  so an upgrade of a workspace with millions of files on a network
  filesystem took as long as the walk. The same walk gave every file a
  sandbox's own user held (a sub-uid's, in a terminal's layer) to the
  `xbin` user and dropped its setuid and setgid bits. The installer now
  hands over only what it wrote: `bin`, `rootfs` and `sdk`, and the prefix
  and workspace directories themselves. Under SELinux it relabels the same
  trees instead of the whole prefix. To do: nothing, unless you relied on
  an upgrade to take back files you had put in the workspace as root; hand
  those over yourself ([install.md](/docs/install.md)). Owners the old walk
  already changed are not restored.

## 2026-12-05

- app tunnel: the iroh sidecar is built with `pin-project-lite` 0.2.19 (its
  author withdrew 0.2.17 from crates.io; no advisory names it). Nothing to
  do: the sidecar is embedded in xbind.

- **Agent template: the page follows an un-shared conversation home even
  when it missed the event that said so.** A hosted conversation its host
  un-shares is back at the shared instance and moves on into its owner's
  own space at once. A page that read its view just before that move and
  connected its stream just after got 404 for a conversation that would
  never come back, retried for ever, and stayed where it was. The stream
  (`model/stream.js`) now says so once (`on.lost(run)`) when the run it
  follows answers 404, and the page reads the conversation again, which
  follows the move (`GET /moves/{id}`) or goes home. Instances made from
  the template get it when they take the template's update.

- **Plans: the person can change a binding's provider on the review**
  (D280). On the review of their own plan, a `binding.set` line that binds
  one provider tile to an http slot (declared, or still to be declared) —
  xbind marks it `pickable` — carries `Change…`: the tiles the slot could
  take instead, each as xbind would describe the line. The pick goes with
  Apply and the line is applied (or waits) as picked, under every rule a
  line of its kind has. New, all the person's own session's (403 to the
  agent, its conversation and its page): `GET
  /delegate/changesets/<id>/choices?n=<n>` → `{n, proposed, choices:
  [{provider, line, admin?, needsAdmin?, waits?, blocked?}], more?}` — the
  proposed tile first, then tiles the proposing conversation could name on
  a line that provide what the slot takes, at most 50; `POST
  …/describe {n, provider}` → `{n, provider, item, pin}`; and `…/approve`
  takes `picks: {"<n>": {provider, pin}}` — `409 {error, changed: [n]}`,
  nothing applied, where the picked line isn't as its pin, is blocked, or
  its tile is no longer a choice; `400` on a request from another person.
  A picked line's item carries `picked: true` and `proposed` (the agent's
  own arguments), its `args`, line, before/after, effects, warnings,
  `admin` and `wait` those of the binding as applied; the agent reads
  both, never the choices; the log row says `picked` and `proposed`
  ([protocol/delegation.md §The person's pick of a provider](/docs/protocol/delegation.md)).
  SDK: `ChangeSetItem` gains `Args`, `Picked`, `Proposed`. The workspace
  agent's update for the decided plan says, of a picked line, "Line 3 was
  applied with your person's change: … — you proposed apps/crm", and its
  card marks the line "changed by your person"; What my agent did says
  "you changed it". The iOS app has no picker: it shows and applies a plan
  as proposed, a picked line reads "changed on the web", and its sheet
  says "A binding can be changed on the web before you apply." where one
  could be. The welcome tile's "tile agents build" note says so (new
  workspaces; `bx builtin update scaffold:apps/welcome`). Not breaking:
  new routes and fields; a review from before it offers no `Change…`.
- **Shell: a tile the person's own Apply created opens on the screen**
  (D281; [workspace-agent.md §How approvals work](/docs/workspace-agent.md)).
  When the review of a plan applied in the shell closes, each tile its
  `tile.create` lines made opens on the screen in view, as a click on its
  sidebar row would — placed by a Tiled screen's layout, the tile in
  front on a phone — and the dock stays as it was; a "Create the tile" the
  person allowed on that page opens once the agent's call made it. Never
  for a line xbind applies later by itself, a set applied elsewhere, a
  tile already on the screen, or on `/xbin/agent`. xbin's dock says which
  with one composed event, `bx-agent-created {tiles: [path…]}`, which the
  shell (scaffold `shell/`: new workspaces, and shells that take the
  update — `bx builtin update scaffold:shell`) listens for; a shell from
  before it doesn't listen, and nothing opens.
- **Plans: a tile that uses other tiles is one review** (D279). A plan's
  `binding.set` of a slot its tile has not declared yet — a tile the plan
  creates, or one it starts a tile agent in, after that `agent.start`
  line — to a tile that provides exactly one http service now **waits**
  instead of being blocked: approved on the plan's review, xbind applies
  it by itself, as the person, once the tile's manifest declares that slot
  as an http slot (of no service, or of the provider's), and never
  otherwise. It is the mirror of D243's provide wait: the item's `wait`
  carries `on: "slot"` and is pinned to the provider's one http provide —
  its service and role — as it stood (`wait: {on, component, slot, tile,
  kind, service, role}`); the role stays the binding's limit
  (`bindingCaps`). xbind's words: "applies once apps/bot declares the slot
  crm; nothing is bound until then", `afterText` "apps/crm, once apps/bot
  declares crm"; a held line says why ("apps/bot declares crm as a net
  slot: …"); a lapsed one "apps/bot did not declare the slot crm within 24
  hours …". What can't wait for its slot (a provider with no or several
  http provides, both ends unbuilt, by instance, the LLM connector) is
  blocked with words that say to propose it again
  ([protocol/delegation.md §Lines that wait](/docs/protocol/delegation.md)).
  **For tile authors:** a slot a plan binds ahead is named in your brief —
  declare it exactly as an http slot under `interfaces`
  ([workspace-agent.md §For tile authors](/docs/workspace-agent.md)). Not
  breaking: `on` is a new field, absent on a provide wait (on disk and on
  the wire as before); a page or app from before it words a slot wait with
  the old sentence ("once apps/crm provides crm").
- **Plans: an admin's own binding may wait too** (D279). A waiting line —
  either kind — is no longer only a binding between the person's own
  tiles: one that takes an admin's rights waits for a person who can apply
  it themselves (a workspace admin, an org admin within their allowance),
  so an admin's agent-made tile can be wired ahead to a tile the admin made
  by hand (which is the workspace's). It is `admin`, approved with the
  plan's recent sign-in, and its `effects` add "it is applied as you, with
  an admin's rights, only if you still have them then": when it binds, the
  handler's check runs with the person's rights then, and someone who is
  no longer an admin gets nothing bound. Anyone else's such line stays
  blocked — "…only a binding you can apply yourself may wait for a tile to
  be built. Propose it again, in a plan of its own, once …" (the words were
  "…only a binding between your own tiles may wait…") — and no line of a
  request to the admins ever waits.
- **A plan's review: an admin's binding starts ticked** (D279). On a
  person's own plan an admin's `binding.set` or `binding.remove` line
  without a warning now starts ticked, like any line, keeping its `admin`
  tag and "An admin change — applied as you." — Apply's recent sign-in is
  the consent, so a plan that wires its tiles is one click. Warned lines,
  and an admin's grant, org share, limit, access and builtin update, still
  start unticked (`/vendor/agent-plan-words.js`: `planTicks`,
  `ADMIN_TICKED`; the iOS app the same). A waiting line's words say
  "declares" for both kinds ("xbin applies it by itself once the tile
  declares what you approved"), and a slot wait's "Waiting: …" row and card
  "xbin applies it once apps/bot declares the slot crm" (`waitWhat`).
- **The workspace agent proposes a tile that uses other tiles as one plan**
  (D279; the agent template). Its tool and prompt say to bind the slots a
  tile's coding agent is still to add in the same plan, after its start — an
  http interface slot for each tile it must call, the binding being the call
  grant (`grant.add` only for a target that provides no interface, in a
  later plan). Filing a plan, it first asks xbind's dry run which lines are
  slot waits, and the brief of the start in that tile gains, before xbin's
  standing lines, "Add to "interfaces" in this tile's xbin.json, exactly so
  and keeping what is there: "crm": {"kind": "http"} — these are the slots
  your person's plan binds.
  xbin binds each one they approved by itself once the manifest declares it
  exactly so; until a slot is bound, calls through it fail: show that on the
  page instead of crashing." A plan whose dry run has a line xbind can't
  apply is no longer filed: the agent reads xbind's description and mends
  it. The SDK's `ChangeSetWait` gains `On`, `Component` and `Slot`.

## 2026-12-01

- **The iOS app: on a phone, a native tile's screen with a ⋯ of its own
  keeps its title** (D275). Beside the way back, the workspace switcher,
  the screen's own button and the workspace agent's, the tile's ⋯ (Reload,
  Open as web page, Sessions & tools, New session…) next to the screen's
  own ⋯ left a phone's bar no room, and the bar dropped the title — the
  agent template's conversation list showed no "Agent" since the workspace
  agent's button came (D233). On a phone (a compact width) those four items
  now go at the end of the tile's first screen's ⋯, as a section of their
  own, and the bar has one ⋯; a screen without a ⋯ of its own (the native
  counter), an iPad and the web view keep the tile's ⋯ as before. Nothing
  changes for tiles.
- **The iOS app: at the accessibility text sizes the workspace agent's
  approval sheets are a page on an iPad** (D275). The default card left a
  band of two or three lines between the sheet's trusted bar and its
  buttons, both grown with the text, to read a request through. Below those
  sizes, and on a phone, the sheets are as before.
- **The iOS app: on a phone, a coding-agent session keeps the workspace
  agent's button in its bar** (D275, D233). The bar of a tile's sessions
  screen on an agent tab — the switcher, the way back, the session's model
  and mode button and its ⋯ — had no room left for the workspace agent's
  button, and the system tucked it into its own overflow ⋯. The agent's
  button now stays longest (then the way back): the session's model and
  mode button and its ⋯ (Full screen, Terminal on this tile, End session)
  go into the overflow ⋯ instead, one tap further. Where the bar has room
  (an iPad, a terminal tab) nothing changes.
- **The iOS app: after a device is removed from a workspace, signing in
  again works at once** (D275). Back in front, the app's requests each
  asked to sign in with the removed device — four or five refused attempts
  together, which xbind's sign-in throttle counts against the address: at
  five, the person's own password, typed into "Sign in again" within 30 s,
  was refused as "too many attempts". The app now asks once and takes the
  answer for the rest; enrolling again signs in as before.
- **The iOS app: on a closed iPhone Duo a swipe from the screen's right
  edge goes forward again** (D275), to the tile a swipe back left aside.
  The system's vertical bar sits between the panels and that edge, and a
  swipe that began over it was refused. Elsewhere nothing changes.
- **First run: a username, Generate for the vault's passphrase, and a
  language model on a page of its own; nothing opens by itself** (D276;
  [auth.md §Owner login mechanics](/docs/auth.md#owner-login-mechanics),
  [llm.md](/docs/llm.md#setting-it-up-admins),
  [protocol/users.md](/docs/protocol/users.md#first-run)). The sheet the
  login URL opens on a new workspace asks for a **username** (it starts
  as `admin`, selected) and a password — no "Your name" and no sign-in
  name made from it any more; the account is called by its id — and,
  where the vault is unconfigured, its passphrase, which **Generate** now
  makes (five groups of four letters and digits that read one way, about
  99 bits), shown in clear text with **Copy** beside it. When no model is
  in force — no admin's provider and none from the host's file
  (`XBIN_LLM_CONFIG`: a hosted workspace starts with one, and never sees
  this page) — a second page, **Connect a language model**, connects one:
  OpenAI, OpenRouter or any OpenAI-compatible base URL, its API key (kept
  in the vault), then the default model, one preselected; a refused key,
  an address that answers nothing or an empty model list is said in place.
  It has no skip, and that browser owes it until it is done: a reload
  brings it back for that account (xbind gates nothing: a workspace
  without a model works as before). Then, with a model in force, the
  person's workspace agent is turned on (the host's `workspaceAgent`
  still decides where it says so) and the workspace opens — with the dock
  closed. "Not now — set up by hand" and the shell's *Secure this
  workspace* card are gone; the sheet's directions name the admin
  console's real places (user management → sign-in; vault). No route
  changed. A shell from before this mounts the new sheet; only a reload
  during its second page doesn't bring that page back. On a phone's
  browser the sheet fills the screen above the keyboard (16 px fields,
  44 px targets), and **add a device** then offers **Open the xbin app on
  this phone** — the enroll link, one tap ([auth.md](/docs/auth.md)).
- **A new workspace's first screen: Tiled, the welcome tile alone** (D277;
  [overview/04-frontend.md](/docs/overview/04-frontend.md#the-shell-chrome-is-just-components)).
  `xbind init`'s root page seeds `apps/welcome` alone, and
  `<bx-shell seed-mode="tiled">` makes the seeded screen Tiled; the Tile
  Manager, API docs and admin console are in the sidebar and in **Open
  tile**. `seed-mode` takes any layout mode (`canvas`, `fixed`, `doc`,
  `tiled`); a root page without it seeds as before (Canvas, two per row),
  and a workspace default screen still wins. Only a person with no saved
  layout is seeded, so no existing screen changes (`bx builtin update
  scaffold:root` brings the new seed to people who haven't opened the
  workspace yet). On a phone, a Tiled screen now keeps the tile shown while
  that tile's own window — its terminal, a link to one of its sessions —
  is in front; it switched to the screen's first tile, hiding the window
  just opened.
- **Tile → shell: `xbin:open-agent` opens the person's workspace agent**
  (D278; [protocol.md](/docs/protocol.md) §Tile ↔ shell messaging). A
  tile's page can offer "Open my workspace agent": the message (no
  payload) asks the shell to do what the top bar's workspace agent chip
  does — the dock, its set-up steps for an admin before workspace agents
  are set up, nothing where the person has no chip — about nothing (the
  asking tile isn't offered as the message's subject). It carries no text,
  grants nothing and only opens; `<bx-frame>` passes it on (as
  `bx-open-agent {from}`) only on the person's own click or key in that
  tile and at most once a second. No answer; a shell from before today and
  the xbin app ignore it, so say the other ways in beside the control (the
  chip, Ctrl+J / ⌘J).
- **The welcome tile is rewritten** (D278; new workspaces — an existing
  one keeps its own until `bx builtin update scaffold:apps/welcome`): a
  short tour of the controls in twelve scenes, played once on an
  abstract workspace drawn in the theme's tokens. It starts on an empty
  screen: the workspace agent's chip, asking for an outcome, and the one
  plan that makes the tile, reviewed in xbin's own dialog (every line in
  xbind's words, ticked, Apply) that closes itself; the new tile opens on
  the screen and builds itself part by part as a tile agent would write
  it, and half-way through the person adds the CRM's address and API key
  in the tile's own Configure tab and the numbers come in; only then does
  Open show the tile agent's session, as it finishes the page. A second
  tile uses the first: wbr-bot, a weekly business review PDF sent to
  Slack every Monday — its plan binds its crm slot to new-users and its
  slack slot to the person's own slack-bridge ahead, xbin applies those
  bindings once the tile declares the slots, and Send now shows the data
  pulled from new-users and pushed through slack-bridge, on the tile's own
  schedule. Then right-click menus and the layout. Step markers (on a
  phone two rows of six), pause and replay, stills under reduced motion
  and a phone's own drawing; nothing around the stage moves while it
  plays; its end frame offers "Open my workspace agent". Then the working parts, now led by a **Workspace
  agent** note, each with a small picture that moves only under the
  pointer or focus, and the mental model below. Every note id and deep
  link (`#storage/kv`) is unchanged; the heading "the mental model" stays.
  [design.md](/docs/design.md) says why this tile alone animates, and that
  no other tile takes it as licence.
  On a phone's browser the page also says how to go on to the xbin app:
  settings, add a device, "Open the xbin app on this phone" (the app itself
  never shows that line).
- **Shell, on a phone: the workspace agent's dock no longer covers the
  top bar.** It filled the whole page with no × and hid the chip that
  closes it; it now fills the space under the top bar and the screen
  tabs, and the agent's button closes it again (scaffold `shell/`).

## Older entries

Entries before 2026-12-01 live in archive pages, unchanged, newest first:

- [changelog/2026-11b.md](/docs/changelog/2026-11b.md) — November 2026, 15th to 30th (2026-11-15 to 2026-11-30)
- [changelog/2026-11a.md](/docs/changelog/2026-11a.md) — November 2026, 1st to 14th (2026-11-01 to 2026-11-14)
- [changelog/2026-10.md](/docs/changelog/2026-10.md) — October 2026 (2026-10-01 to 2026-10-31)
- [changelog/2026-09b.md](/docs/changelog/2026-09b.md) — September 2026, 28th to 30th (2026-09-28 to 2026-09-30)
- [changelog/2026-09a.md](/docs/changelog/2026-09a.md) — September 2026, 4th to 27th (2026-09-04 to 2026-09-27)
- [changelog/2026-08.md](/docs/changelog/2026-08.md) — August 2026 (2026-08-01 to 2026-08-25)
- [changelog/2026-07.md](/docs/changelog/2026-07.md) — July 2026 (2026-07-05 to 2026-07-30)
