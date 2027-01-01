# Elements (components)

A **component** is a directory. It becomes visible to xbin when it contains
an `index.html` (a view), a `xbin.json` (a manifest), or both. Its
workspace-relative path *is* its identity — `mv` renames it, `cp -r` forks
it. Deleting it is a tile manager's act (`POST /api/xbin/tiles/delete`,
[protocol/tiles.md](/docs/protocol/tiles.md) §Deleting a tile): everything
xbind keeps of it is held aside and the path is free; a directory removed
by hand (`rm -r`) leaves that state behind, keyed by its path. There is no
registry beyond the filesystem. A tile's
deployments ([tile-deployments.md](/docs/tile-deployments.md)) share its
path and its principal; they are never components of their own.

```
apps/thing/
  xbin.json      # manifest (optional for pure-static components)
  index.html      # view, rendered in <bx-frame>
  backend/        # backend entry (runtime-specific, see below)
  API.md          # required when exposing roles (see §API contract)
  deps/           # managed symlinks to declared dependencies (don't edit)
  ...anything     # it's just a directory
```

`xbin.json` and `scope.json` are read as the files at those names: one
that is a link leaving the tile's directory, anything but a regular file
(a FIFO, a device), or a file over 1 MiB is not read — the tile's manifest
error says which (`bx doctor`) and the tile runs as with an empty manifest.
A link inside the tile (`xbin.json` → `conf/xbin.json`) is read.

Reserved names you cannot use: component id `xbin`; top-level dirs
`vendor`, `data`, `home`, `.xbin`. Dirs named `deps`, `node_modules`,
`.git`, or starting with `.` are never scanned or watched.

A tile's name never holds `+`: `<tile>+<name>` is a tile deployment's URL
(`/c/apps/crm+dev/`), so creating a tile with `+` in any segment of its path
is refused, admins included, by `bx new` and every creation route. A
directory named so before 2026-09-28 keeps working (an exact match wins),
but it can't get deployments, and `bx doctor` flags it
([changes/2026-09-28-plus-in-tile-names.md](/docs/changes/2026-09-28-plus-in-tile-names.md)).
Tile paths don't hold `:` either for non-admins (it separates grant targets
and identities, [auth.md](/docs/auth.md) §Creating tiles). Nor, since
2026-11-27, `~`, for anyone (below).

### Tile paths and the names xbind keeps

xbind keeps a tile's state under names made from its path:

- its **storage name** — the path's first 24 bytes (`/` written as `~`)
  and a 32-bit hash — names its vault, its build and Go caches, its env
  layer, its terminal layer, its logs, run directory and cgroup, its backup
  archives, PRs and prefs buckets;
- its **scope data key** — the path with `/` written as `~` — names a
  scope's resource data ([resources.md](/docs/resources.md)).

Neither is one-to-one: a path that shares another's first 24 bytes can be
picked to share its storage name (seconds of hashing), and `apps/a~b`
spells `apps/a/b`'s scope data key. So each name has **one owner path**,
kept in xbind's own state. **What holds a name:** a tile and a scope — from
its creation, or, for one from before 2026-11-27, from the first boot of an
xbind that keeps names, which also gives the paths it holds records for
(an offloaded tile, an owner entry, a deployment record, a grant, a PR
target) theirs. Nothing else does.

- **A removed or moved tile keeps its names** — the same path re-created
  gets them back, and no other path does. A name is free again only once
  its path has been gone for 30 days (across a restart of xbind), nothing
  of it is left — a vault, resource data, a terminal layer, a build, a log,
  anyone's prefs for it, an owner entry, a grant, a deployment or
  checkpoint record — and no directory kept inert for that name would take
  it. A workspace admin can release a name for good (`bx tile-names release
  <path>`).
- **A directory that can't take its storage name is inert**: it is not a
  tile, nothing in it is served, it gets no frame, session, backend, vault
  or resources of its own, and it is never treated as part of the tile it
  sits in (nor its checkpoints and deployments). That is a directory with an
  `xbin.json` or `index.html` whose name another path holds (a tile, a
  removed one); one that met others sharing a name none of them held
  (contested — below); one spelled with `~` that xbind didn't know; one
  made after the upgrade whose path is over 1 KiB; one taking a name new to
  it under which xbind keeps state that nothing explains (below); and
  anything inside such a directory. `bx doctor`, the shell's alert and `GET
  /api/xbin/components/<path>` say why. **Rename the directory.**
- **Contested names.** Paths that meet sharing a name none of them held —
  new directories in one scan, or tiles that already shared one when xbind
  first kept the names — are all inert, and no later scan or route gives
  the name to one, not even when the others are renamed. With one shared
  24-byte prefix and ~10^4 nested pages an accidental pair is about 1 %
  likely, so this is either an accident or an attack: check who made the
  newer one, rename it, and have a workspace admin assign the name to the
  path it belongs to (`bx tile-names assign <path>`: the answer says what
  is stored under it and moves). Assigning a name a **registered tile**
  holds is refused unless forced (`--force`): its vault, build, terminal
  layer and resources would move to the other path, and the tile would stop
  being one.
- **State nothing explains.** A vault, terminal layer, build, resource data
  … under a name no tile or record holds — left by a tile removed before
  xbind kept names, or made by an older xbind — goes to no other path on
  its own: a directory that would take that name stays inert until a
  workspace admin who knows the state is its assigns it the name. Admins
  get an alert listing such state.
- **Creating** a tile at a path whose name another path holds or several
  contest is refused, admins included (`can't create <path>: its storage
  name <key> … is <the owner's path>'s — pick another path`; "another
  path" when you can't read that one). `~` in a new tile's path is refused,
  like `+` (`can't create <path>: '~' isn't allowed in tile names ("/" and
  "~" map to one data key) — pick another path`); a `~` directory that
  existed when xbind first kept the names keeps working.
- **Re-creating at a removed tile's path.** Unless you are the person the
  path's owner entry names (re-creating your own tile keeps everything),
  the runtime state the removed tile left — for it and for every nested
  tile or directory under it that still holds a name: terminal layers,
  whatever they hold, its directories' layers, env layers, builds, Go
  caches, logs, people's prefs for it, and the tile sandboxes its manager
  defined (their definitions and state) — is not the new tile's: the
  creation route moves it to `.xbin/aside/<UTC time>-<key>/` before it
  writes the tile, and its answer says so (`movedAside`: what moved, and
  what it kept — the vault, resource data, PR and backup records), also
  when the create fails afterwards. An org's or the workspace's tile has no
  such person: always moved. Vault secrets, grants and entries left there
  still refuse a member, as before, and now resource data too; an admin
  creates there and keeps them, as before. Only creation routes move
  anything: a directory that comes back on disk at a path holding its names
  (a restored branch, a `git checkout`) keeps what is under them.
- **A directory inside a tile** has stores of its own, named after its
  tile and its full path, which no other path can share: a terminal opened
  in it keeps its own layer, a frame of its sub-path its own prefs. Its
  terminal starts on a fresh layer once after the upgrade: the layer an
  older xbind kept for the directory (named after the directory's storage
  name) stays on disk, untouched, and is never mounted again; admins see
  them counted in the alert and listed in `bx tile-names`. A sub-path
  frame's remembered layout starts fresh once.
- **Nothing is created at or beneath an inert directory**, by anyone: a
  path beneath one inside a tile is that tile's tree (a terminal asked
  there is told so, and where it opens). A refused creation changes nothing
  — no name claimed, nothing moved aside, nothing written: one refused
  after its writer ran (a write failing midway) removes what it wrote and
  puts back the removed tile's state it had moved or reset. **A restore**
  (`bx restore`, `POST /restore`, enabling an offloaded tile) claims the
  path's names — and the scope data key its archive roots — before it stops
  the tile or writes anything, as a creation does; the `~` rule for new
  names is not asked of it (a `~` tile from before comes back), the others
  are, and a refused restore changes nothing.
- **Directories xbind can't read.** The first boot is one scan, the first
  whose workspace root opened. A directory it — or any scan — can't open or
  list for a reason that says nothing (an I/O error, out of descriptors, a
  FUSE server gone) is **pending**: admins are alerted, `bx tile-names`
  lists it, nothing beneath it is registered that wasn't before, and once a
  scan reads one pending since the first boot, the tiles beneath it are
  admitted as the first boot would have; meanwhile a new tile whose
  storage name could be one of a tile in it is refused ("not yet"). A path
  longer than the kernel
  resolves, one xbind may not enter, and one that isn't there are answers:
  no tile, never pending.

What changes for an existing workspace:
[changes/2026-11-27-tile-names.md](/docs/changes/2026-11-27-tile-names.md).

## Manifest — `xbin.json`

JSONC (comments and trailing commas allowed). Everything is optional.

```jsonc
{
  // What the shell and the xbin app call the tile (D194): a name for people
  // (at most 80 characters shown) and an icon name from the workspace's set
  // (frontend-kit.md §Icons; an unknown one draws nothing). Without them the
  // tile is its path's last segment and a window glyph. They show beside the
  // tile's path, never instead of it; a page may change them while it is
  // open (xbin.meta, §Dialogs & windows). A picture of its own is a file,
  // not a key: icon.svg or icon.png at the tile's root (§Tile icon).
  "title": "Team mail",
  "icon": "mail",

  // Backend runtime: "static" (default, no backend), go, node, python.
  // ("cgi" was removed — a manifest error now; §Runtimes & backend lifecycle.)
  "runtime": "go",

  // Backend entry. Defaults: go "./backend" (a package), node
  // "backend/server.js", python "backend/server.py".
  "entry": "./backend",

  // Source-level dependencies: materialized as deps/<basename> symlinks so
  // a shell here can read/edit them. Editing-plane only — this grants no
  // runtime call rights (that's "uses").
  "deps": ["lib/ui-kit"],

  // Extra system/runtime deps this component's BACKEND needs beyond the base
  // rootfs (go/node/python + tools) — a freeform shell script run once at build
  // time to populate a cached environment layer (under isolation, with
  // fuse-overlayfs). Rebuilt only when this changes; the running backend stacks
  // the result read-only. Runs with net:internet in a sandbox, and is ended after
  // two hours. Update the system
  // and pin/verify what you install (see AGENTS.md). E.g. give the backend Ruby:
  "setup": "apt-get update && apt-get install -y --no-install-recommends ruby && gem install --no-document sinatra",

  // Go on with the environment from before while "setup" can't be run
  // (optional, default false): when it fails, or the base rootfs changed and it
  // hasn't run yet, a backend that isn't up starts at once in the newest
  // environment that a setup of this tile completed, and "setup" is tried again
  // by itself (after 10 s, 1 min, 10 min, then every hour) until it succeeds.
  // The backend is then replaced. Without it a failed setup keeps the tile down
  // until the next save. Your new code must run with the old programs, and those
  // with another base, so it is for a program that stands alone, in a tile that is
  // better up with an old one than down.
  "setupFallback": false,

  // Keep the backend running (optional, default false): started at boot and
  // whenever it becomes runnable, never idle-reaped, restarted after an exit
  // (1 s backoff doubling to 5 min; the crash-loop breaker still stops it).
  // For a tile that holds a connection open — a chat adapter's socket — and
  // so never gets the inbound request that would start it. Disable the tile
  // to stop it.
  "alwaysOn": false,

  // Run the backend in a VM sandbox — a Firecracker microVM, root in its own
  // kernel (optional, default false; docs/isolation.md §VM sandboxes): true,
  // or {"memory": "1G", "vcpus": 2}. Up to the workspace's VM policy the
  // sizes apply as written; above it they are a request an approver
  // approves, like "limits" below — until then the policy's size applies.
  // Needs --isolate, an admin who enabled VM backends, and KVM (without it,
  // the VM is emulated: the same, but several times slower); otherwise the
  // backend fails with the reason (never a silent fallback). Not with "setup".
  "vm": false,

  // More than the workspace's default resources (optional; D203,
  // docs/isolation.md §Resource limits): the backend's memory (a VM
  // backend's is "vm".memory, above), the data
  // disk quota of the scope this tile roots (ignored on a tile that doesn't
  // root its scope — the quota is the scope's), and a sandbox manager's
  // tile sandboxes, all together (read only with a cap:sandboxes grant). A
  // request only: a workspace admin approves it, or an admin of the org
  // that owns the tile, up to the per-tile ceiling a workspace admin set
  // for that org. Until then the default applies; an approval holds while
  // the manifest still asks, and only up to what it asks. A value at or
  // below the default asks nothing. Sizes are strings with a binary unit
  // ("512M", "4G", "1.5T"); vCPUs a whole number. A value xbind can't read,
  // a bare number, an unknown key ("pids") or a size under the minimum
  // (128M memory, 1G disk) is a manifest warning and ignored — the tile
  // keeps running.
  "limits": {
    "memory": "4G",
    "disk": "100G",
    "sandboxes": { "memory": "16G", "vcpus": 8, "disk": "200G" }
  },

  // A partitioned tile (optional): ["user"] asks for one backend per person
  // who uses the tile, ["user", "global"] for one more, background instance
  // that callers who aren't a person (other tiles, ingress, webhooks) reach.
  // It is a request: xbind records the mode it runs, and follows this key
  // by itself only while the tile holds no data (no kv key, volume file,
  // vault key, cron job, bus subscription or other registration). On a tile
  // that holds data, adding, removing or changing it — an edit, a rollback
  // or a promote — pauses the tile: its API answers 409, its backend
  // doesn't run (cron ticks are missed, bus deliveries dropped), and a tile
  // manager either switches, which deletes all the tile's data, or keeps
  // the current mode. Any other value ([], ["global"] alone, an unknown
  // word, a value that isn't a list) is invalid: the backend never runs,
  // and the manifest error says why. A tile with a recorded mode whose
  // xbin.json doesn't parse (or whose pinned checkpoint can't be read)
  // waits the same way until it can be read: a typo is never a switch
  // request. Not with chrome, vm, or an xbin, xbin:*,
  // cap:sandboxes, cap:net-admin or cap:containers grant; every tile of a
  // scope asks alike, and a tile that uses its scope's resources must root
  // that scope. /components reports the mode as partition. A template sets
  // its instances' mode in its "template" block instead (below).
  "partition": ["user", "global"],
  // Where xbind rings the partition mail doorbell on the addressee's
  // instance, global's or a person's partition's (docs/partitions.md
  // §Partition mail; an absolute path without a query; read only beside
  // "global"), and a
  // note of at most 280 characters shown, after xbind's own text, when a
  // mode switch is requested (read only beside "partition"). Where they are
  // read, a malformed partitionMail or a longer note makes the request
  // invalid, as above.
  "partitionMail": "/mailbox",
  "partitionNote": "Switching deletes every conversation, memory and schedule.",

  // How much of this tile's API a person's workspace agent may use when it
  // acts for them (docs/auth.md §Delegation): "full" — the default, absent
  // means it — everything that person's level allows, each write approved
  // by them; "read" — GET and HEAD only; "off" — nothing. An unknown word
  // reads as "off". Such calls carry X-XBin-Agent. Lowering it here takes
  // effect at once; raising it (or removing the line after it said less)
  // waits for someone who manages the tile to approve it. Decide it — see
  // "A person's agent" under API contract below — and say why in a comment.
  "agent": "full",

  // Runtime call rights this component wants (docs/auth.md). Targets are
  // component paths, resources ("res:<scope>/<name>"), reserved capabilities
  // ("cap:open-links" — links in new tabs from the frontend; "cap:net-admin",
  // "cap:containers" — admin-only; "cap:sandboxes" — a sandbox manager's
  // backend drives xbind's tile sandboxes, approved by a workspace admin
  // only), or — under isolation (xbind --isolate) —
  // GPUs ("gpu:all", "gpu:<index>", or "gpu:<uuid>"). All are owner-approved
  // grants. (Network egress is NOT a use — it is a "net" interface the owner
  // binds, below.)
  "uses": [
    { "target": "apps/calendar",         "role": "reader" },
    { "target": "res:apps/thing/db",     "role": "writer" },
    { "target": "cap:open-links",        "role": "writer" },
    { "target": "gpu:0",                 "role": "egress" }
  ],

  // Typed capability wiring (docs/overview/11-interfaces.md). "interfaces" are slots this
  // component REQUESTS; the owner binds each to a provider (a builtin or a tile).
  // This is how a sandboxed backend gets network egress — with nothing bound it
  // has zero IP egress ("internet" never covers LAN/RFC1918). "provides" are
  // slots it offers others (e.g. a firewall/VPN tile provides a "net" interface
  // that other components route their egress through). Kinds: net (L3 egress;
  // bind to "internet"/"host"/"lan:<cidr>"/a filtered
  // "internet:<host|ip|cidr>[:port][,…]" (egress restricted to the named
  // destinations, hostnames DNS-pinned — D35)/a provider tile), http (a service
  // endpoint, "service": "<contract>"), stream (a raw TCP dependency — bind
  // to a sibling's exposed stream slot, "provider#slot"; injected as
  // XBIN_IFACE_<slot>_ADDR), lan-ingress (an inbound link into a router/VPN
  // tile's subnet; injected as XBIN_IFACE_<slot>_IP), sandbox-net (request
  // side only: a class of network for the sandboxes a sandbox-manager tile
  // runs, not its own egress — bound like net to none/internet/
  // internet:<spec>/lan:<cidr>/org/personal/set:<name>, never host or a
  // provider tile; unbound = no network; (re)binding one restarts nothing;
  // a sandbox selects it as "class:<slot>"; slot names are
  // [a-z0-9][a-z0-9_-]{0,31}; see
  // /docs/isolation.md §Network egress), and — provide-side — ingress (an
  // HTTP ingress terminator tile, docs/ingress.md).
  //
  // Required (request side): "required": true marks a slot the component
  // can't do its work without (an agent's model); once every required slot
  // is bound, the shell folds the others into one line above the tile
  // instead of a popover over it. Grants nothing by itself.
  //
  // Multiplicity (http only): a REQUEST slot with "multi": true explicitly
  // accepts a SET of bindings — the backend gets XBIN_IFACE_<slot> as a JSON
  // array [{provider, instance?, url, service}] and xbin.iface(slot) returns
  // {service, multi, endpoints} instead of one url. A PROVIDE with
  // "instances": true is a template: the provider registers its concrete
  // instances at runtime — PUT /api/xbin/iface-instances {"instances":
  // {"<id>": "/m/1"}} with PROVIDER-RELATIVE path prefixes (xbind composes
  // /api/<provider>+path; absolute "/api/<self>/…" is rejected 400). Each
  // instance binds as provider#id — to multi AND plain slots alike (an
  // instance presents itself like any provider, so instance-unaware tiles
  // connect to one unchanged; the injected URL routes into the provider's
  // own API at that sub-path, e.g. per-account routes "GET /m/{acct}/…").
  //
  // Injected shapes, exactly:
  //   backend, single slot:  XBIN_IFACE_<SLOT>_URL   = "http://xbin/api/<prov><path>"
  //                          XBIN_IFACE_<SLOT>_INSTANCE = "<id>" (when instanced)
  //   backend, multi slot:   XBIN_IFACE_<SLOT> = JSON [{provider, instance?,
  //                          url: "http://xbin/api/…", service}]
  //   frontend (both):       xbin.iface(slot) urls are same-origin PATHS
  //                          ("/api/…") — fetch them directly.
  //   a partitioned tile:    a person's partition (and their frames) also
  //                          lists their personal binds on multi slots, each
  //                          with personal: true (/docs/partitions.md)
  // "http://xbin" is the gateway pseudo-host (backends dial the unix socket).
  // Rebinding a slot (or an instance re-registration) RESTARTS the requester
  // backend — the env is captured at spawn.
  "interfaces": { "net": { "kind": "net" },
                  "channels": { "kind": "http", "service": "comm", "multi": true } },
  "provides":   { "egress": { "kind": "net" },
                  "email":  { "kind": "http", "service": "comm", "role": "writer",
                              "instances": true } },

  // Endpoints offered to the OUTSIDE world (docs/ingress.md). Declaring is
  // inert — the endpoint becomes publicly reachable only when the owner
  // binds the slot to an ingress source (`bx expose`, or admin → interfaces
  // → ingress). http: "paths" is the public allowlist (default-deny; "/*" =
  // everything; anonymous callers arrive as X-XBin-From: ingress). stream:
  // the backend just net.Listen()s on "port" inside its sandbox; binding
  // relays a host port (tcp or udp) into it.
  "exposes": {
    "web":  { "kind": "http",   "paths": ["/", "/api/public/*"] },
    "game": { "kind": "stream", "proto": "udp", "port": 2456 }
  },

  // The callable surface this component offers to others. (Not "exposes"
  // above — that publishes ports; this declares the ROLES another tile may
  // be granted. A backend guard on a role missing here is a 403 nobody
  // can grant past; the builtin tiles are tested for exactly that.)
  "expose": {
    "roles": {
      // name → human description. Descriptions are REQUIRED — they render
      // in the grant-approval UI and `bx api`.
      "reader": "Read thing data",
      "writer": "Modify thing data"
    },
    // Optional, for custom role names: which roles a role includes.
    // reader/writer/admin ordering is built in (admin ⊃ writer ⊃ reader).
    "implies": { "auditor": ["reader"] }
  },

  // Set false to serve this component's HTML byte-exact, skipping the
  // standard <head> injection. You lose the import map, xbin-client.js, and
  // the frame token — so the frontend has NO identity at all (element APIs
  // 401/403 to it; the document is still sandbox-confined unless chrome).
  // Escape hatch for machine-targeted HTML; leave it alone normally. Under
  // strict tile asset gating's tokens mode (docs/auth.md) such a document
  // gets no asset <base> either, so none of its files load — see
  // §Asset URLs below.
  "inject": true,

  // The tile's native app UI (optional): the module the xbin app runs to
  // draw this tile natively instead of showing its web page, as a path
  // relative to the tile. Default: native.js when that file exists, so most
  // tiles never set this; false opts out of that convention. Old xbinds
  // ignore the key, and a value that is neither a path nor a boolean is
  // ignored too (never a manifest error). See §Native app UI below.
  "native": "./native.js",

  // How the tile shows on the xbin app's mobile screens (optional, D348):
  // its card entry (a small module booted first in the tile's one runtime;
  // without one, widget() draws the card), the card size it proposes and the
  // range a person may set (columns of the app's grid, 1–12; 44 pt rows, 1–8
  // or "auto"), its inner screens (routes of its native view the app opens
  // directly — the same deep links as #fragment links), and more files for
  // its pack (computed import()s; a directory lists its files, never
  // node_modules). "native" keeps its meaning; a card entry needs none (a
  // tile whose UI is its web page: its card runs alone, the app opens the
  // page, D350). A part that can't be used is left out and said in
  // /components' mobile.problem — never a manifest error. See
  // /docs/native.md §Mobile screens and §Packs.
  "mobile": {
    "screen": "./native/card.js",
    "card": { "span": 2, "rows": 3, "min": { "span": 2, "rows": 2 }, "max": { "span": 4, "rows": 6 } },
    "screens": [ { "route": "orders", "title": "Orders", "icon": "list" } ],
    "files": [ "native/", "model/fmt.js" ]
  },

  // ASKS to be TRUSTED CHROME: run this component's frames UNSANDBOXED, so
  // its frontend keeps the ambient session cookie and acts as whoever opens
  // it (like the shell itself — tiles/organisations works this way). Only a
  // request: it takes effect once a workspace admin approves the tile
  // (`bx chrome approve <tile>`, D118) — anyone who can write this file
  // could set it. Until then the tile runs sandboxed and /components says
  // chromeRequested. Without chrome, frames are sandboxed opaque origins and
  // the frame token is the tile's only credential (docs/auth.md §Who is
  // calling).
  "chrome": false,

  // Marks this component a TEMPLATE — a blueprint, not a live tile. It runs
  // no backend and isn't openable; you instantiate it into an independent
  // named copy (Tile Manager → "New from template", or `bx template new`),
  // which copies the files and strips this block. See docs/overview/03-components.md §Templates.
  "template": {
    "title": "AI Agent",
    "description": "A blank-slate agentic loop you clone and build up.",
    "defaultName": "agent",  // suggested instance basename (under apps/)
    // Optional: the mode new instances start in, written as the copy's own
    // top-level "partition" unless the creator opts out (--no-partition)
    // or xbind runs without --isolate (docs/partitions.md). Never put the
    // key at a template's top level.
    "partition": ["user", "global"],
    // Builtin templates only, optional: under --isolate the template's
    // update asks every EXISTING instance for that mode too — a merge of
    // its served repo adds the "partition" line, which on an instance
    // holding data is a switch request a manager decides (the agent
    // template's, D177; docs/partitions.md).
    "partitionOnUpdate": true
  }
}
```

Manifest errors don't take the workspace down: the component keeps serving
statically, the parse error shows in `bx ls` / `bx doctor` /
`/api/xbin/components`.

## Tile icon

**Every tile has an icon.** A tile is not finished without `icon.svg` at
its root. When the tile has none, start with it, before you build: start a
sub-agent of your own in the background, which draws while you work — hand
it the text of `/docs/tile-icon-brief.md`, the tile's title and one line on
what the tile does. Then check its work with `bx icon <tile>` until it exits
0, and look at the picture it writes (`look-16.png`). Only when you have no
tool that starts a sub-agent, say so and do the brief yourself as a
separate, focused step, first. A sub-agent given another job leaves the icon
alone.

What to draw — the plates and what they mean, the grid, the weights, what
never goes in — is the design system, [tile-icons.md](/docs/tile-icons.md)
(D369); the brief a sub-agent draws from is
[tile-icon-brief.md](/docs/tile-icon-brief.md). A tile without a usable
icon shows the **fallback** xbind draws from its title: a grey plate with
one white capital, a placeholder.

A tile's own picture is one of two files at the tile's root — there is no
manifest key:

- **`icon.svg`** — preferred. At most **64 KiB**, a **square `viewBox`**
  (`viewBox="0 0 24 24"`; width and height, when given, equal), at most
  4096 elements nested at most 64 deep, UTF-8 text (not gzip'd), no
  `<!DOCTYPE … [ … ]>` entity declarations.
- **`icon.png`** — **square, 256 to 1024 pixels a side (make it 512)**,
  8-bit RGB, RGBA or a palette (not 16-bit, not greyscale, not animated),
  at most **1 MiB**.

Both there: **`icon.svg` is the icon**, and a broken one is no icon
whatever the PNG. Anything outside these rules is "no icon", with a
reason: `bx icon` and the tile's status (`GET /tile-status`) say which
file and why, and the file is never served.

xbind never hands your file to anyone. It draws the SVG itself — with
resvg, compiled to WebAssembly and run inside xbind with nothing to reach
(D368; the renderer is the coordinator's choice, not yet confirmed by the
owner) — or decodes the PNG, scales the pixels to each served size (16,
24, 32, 48, 64, 96, 128, 180, 256 and 512 px) and encodes PNGs of its
own. So in an SVG:

- **text draws nothing** — there are no fonts: convert letters to paths;
- **nothing outside the file is loaded** — `<image>` (even a `data:` URI),
  `<use>` of another file, CSS `@import` and fonts draw nothing;
- **scripts never run** — `<script>`, `on…` handlers and `<foreignObject>`
  are ignored;
- a drawing that takes more than 2 seconds or more than 64 MiB to render
  is cut off: no icon, "its SVG took too long to draw".

**Check it** from the tile's terminal: `bx icon` says which file xbind
found, whether it is an icon or why not (with the line of an SVG's
problem, and notes on what draws nothing), and each size; then what the
design profile says of it — each rule it breaks with what to change, the
icons of other tiles nearest it at 16 px — and it writes the pictures to
look at (`look-16.png`: yours beside the nearest, enlarged, on both
themes; [tile-icons.md](/docs/tile-icons.md#checking-it)). `bx icon --out
icon-512.png` writes the PNG xbind serves (`--size 64`, `--ground
night`). It exits 1 when the tile has no usable icon, 3 when the design
profile has findings on it, 0 when it is clean. A design finding never
stops the icon from being shown: safety refuses, design advises. The
icon is the one the tile's pages are served from: while live reload is
paused, the deployed version's ([tile-deployments.md](/docs/tile-deployments.md)).

Clients (the shell, the app) learn of it from `iconImage` on the tile's
`/components` row — the tile's own picture or the fallback, on every row;
`iconOwn` says which — and fetch `GET /api/xbin/tile-icon`
([protocol/tiles.md](/docs/protocol/tiles.md#tile-icons)); the
manifest's `icon` name stays what is shown by a client of an xbind
without pictures. A
`ground` (day or night) is already part of that route: today both are
the same picture; a later design may draw one named ink colour of an SVG
differently on the dark theme. A PNG never changes with the ground.

The workspace names a tile with its picture: left of the tile's name in
the sidebar, a window's head and title bar in every screen mode, Open
tile ▸, the inbox, the mobile screen editor, the admin's lists and the
workspace agent's plan review, in place of the manifest's glyph (D369).
Your own page can do the same for any tile it shows with
`<bx-tile-icon tile="apps/x" size="16">` ([frontend-kit.md](/docs/frontend-kit.md#a-tiles-icon)).

## Views

`GET /c/<component>/` serves the component directory (`index.html` for the
dir itself, correct MIME for everything). It's a live system: a document
is `Cache-Control: no-store`, and every other file up to 1 MiB is
`private, no-cache` under a strong `ETag` of its bytes — the browser asks
again on each load and an unchanged file is a `304`, so an edit shows on
the next load and only the changed file travels (larger files are
`no-store`; [protocol/core.md](/docs/protocol/core.md), D299). HTML gets
exactly one transform on the way out: xbind injects into `<head>`:

- the merged **import map** (workspace `xbin.json` `importMap` + scope
  overrides) — so `import { LitElement } from 'lit'` works with no build step
- `<meta name="xbin-component">` and a short-lived frame token (minted only
  when a human or the tile itself loads the document — another tile that
  fetches your page gets it with an empty token)
- only when the person viewing chose an appearance in the shell's settings
  (D184): `<meta name="xbin-theme" content="light|dark">` (absent: follow
  the system) and `<meta name="xbin-density" content="comfortable">`
  (absent: compact). `/vendor/theme.css` reads them at first paint in a
  document that opts in with `<html data-bx-theme="auto">`
  ([frontend-kit.md](/docs/frontend-kit.md) §Theme); a document that
  doesn't is unaffected. A person who never chose gets none. A document
  whose URL carries `?xbin-appearance=light|dark` (what `<bx-frame>` adds
  while the browser overrides the person's theme, D188) gets that theme
  instead of theirs
- `<script type="module" src="/vendor/xbin-client.js">` — the in-frame API
  (`xbin.self`, `xbin.fetch`, `xbin.bus`; see [sdk.md](/docs/sdk.md))
- only at a tile deployment's URL (`/c/<tile>+<name>/`,
  [tile-deployments.md](/docs/tile-deployments.md)):
  `<meta name="xbin-deployment" content="<name>">` (read it as
  `xbin.deployment`) and one import-map entry sending `/c/<tile>/` to
  `/c/<tile>+<name>/`, so your absolute self-imports stay in that deployment.
  At the bare URL, which is the tile's primary, neither is there
- only when the xbin app requested the document (`X-XBin-Client:
  app/<version>`): `<meta name="xbin-ws-origin" content="wss://<host>">` —
  the app loads pages from its own URL scheme, which has no WebSocket origin
  to derive, so `xbin.ws` and the event stream connect there instead.
  Browsers never get it; their documents are unchanged.

Write your view as a plain HTML document. **Reference your own files with
relative URLs** (`src="app.js"`, `href="style.css"`, CSS `url(img/x.png)`) —
see §Asset URLs below. Vendored libraries: `lit` via the import map,
anything else you drop into your own component dir.

**Isolation (ND8).** Unless your component is trusted chrome, its document
runs in a **sandboxed opaque origin** (iframe `sandbox` + CSP header, also
on direct-tab opens): no parent/sibling DOM access, no `localStorage`/
IndexedDB/cookies, and no ambient session cookie on requests — the frame
token is your only credential, and `xbin.fetch`/`xbin.ws` carry it (that's
why raw `fetch` to other elements 403s *and* can't impersonate the user).
Your own static assets load with a credential the workspace attaches for
you when you use relative URLs (§Asset URLs). Keep per-session state in JS
memory; put durable state in your backend (prefs/kv); route any genuinely
cross-origin API calls through your backend (tile fetches go out as
`Origin: null`, cookie-free). The postMessage bridge (dialogs, windows,
auto-height) works as before. **File downloads work** (the sandbox carries
`allow-downloads`, ND10): hand data to the browser with
`xbin.download(filename, data)` — or stream straight from your backend with
`<a href="${xbin.url('/api/'+xbin.self+'/export')}" download>` and a
`Content-Disposition: attachment` response; build the URL at click time
(the embedded token is short-lived). Trigger downloads from a user gesture —
browsers throttle unprompted ones. **Links in new tabs** (`target="_blank"`,
`window.open`) need the `cap:open-links` grant (ND11): declare it in `uses`,
an admin approves it, and your frame's sandbox gains
`allow-popups allow-popups-to-escape-sandbox`; without it such links are
silently dropped (the console says which grant). Use `rel="noopener"`.
Top navigation is never allowed.

### Links to a place in your tile

A person can link someone to a place in the workspace (#7, D220): the
shell's page names it in its own query, readable —

```
/c/root/?screen=<screen id>&tile=apps/notes&at=projects/q3
```

`screen` is a tab (a personal screen, or an org screen its members share),
`tile` the window brought to the front on it, `at` **your page's
fragment** (`#projects/q3`). The URL follows the person: another screen or
another tile in front is a new browser history entry, your fragment
changing updates the entry in place. Opening the link (or Back and Forward
to it) lands there: the screen comes up, the tile is found on it — or on
another tab that holds it, or opened on the person's own screen — brought
to the front and scrolled to, and your page sent to `at`. A screen that is
gone or not shared with the viewer, or a tile that doesn't exist, isn't
theirs to read or is offloaded, says so in a strip above the canvas. A
personal screen's id means nothing to anyone else: share links to org
screens, or to a tile alone.

So keep where your page is **in its fragment**, and follow it both ways:

- read `location.hash` on start **and on `hashchange`** — a link to a tile
  that is already open, or Back in the shell, changes it under you
  (`xbin-client.js` replaces the fragment, so `hashchange` fires as for a
  link and your page adds no history entry of its own);
- write it as the person moves (`location.hash = …`, `history.pushState` /
  `replaceState` with a `#…` URL): `xbin-client.js` reports every change to
  the frame (`xbin:location`, [protocol.md](/docs/protocol.md) §Tile ↔
  shell messaging; at most 2 KiB, without the `#`). Your path and query
  are not part of the link: under strict asset gating they carry
  credentials.

`xbin-client.js` takes `xbin:navigate` only from its parent window (on a
tile's own origin, only from the workspace origin), and it asks for
nothing a link to `/c/<tile>/#<fragment>` couldn't: your page decides what
its fragment means — treat it as input, never as a command to act on
unasked.

**A link with a `?query`.** `?tile=apps/orders&q=order%3D17` loads your page
at `/c/apps/orders/?order=17`, as the link of a notification does
(`Link: "?order=17"`, [sdk.md](/docs/sdk.md)). It is a request too: taken once
on landing, never part of the shell's URL. A place a person comes back to is
better kept in the fragment.

**A link to a session** (D229). `?tile=apps/notes&session=<id>` opens the
tile's terminal window on one of the viewer's own sessions there — a
terminal, or an agent session: its tab while it is live, its transcript
once it has ended. The `session` part is a request, taken once on landing
and dropped from the URL (the window's state is not part of a place). A
session that isn't the viewer's on that tile says so in the strip above
the canvas; a shell from before D229 ignores the parameter and lands on
the tile. From your own page, ask for the same with
`xbin.openSession({tile, session})` (below).

The scaffold's admin console (`#users`, `#orgs/<id>`) and welcome notes
(`#storage/kv`) do both. A page that keeps no fragment is linked to as a
tile, opened where it starts.

### Asset URLs

Every load of a tile's files is authorized for the **user** the browser acts
for: they may load a tile's HTML, JS, CSS, images, fonts and data only if
they can read that tile ([auth.md §Tile asset gating](/docs/auth.md)). How
the credential rides along depends on the workspace's `--tile-assets` mode,
and one habit works in all of them — **relative URLs**:

- **Relative URLs always work** — `<script type="module" src="app.js">`,
  `<link href="style.css">`, `<img src="img/logo.png">`, `srcset`, CSS
  `url()`/`@import`, `import './lib.js'`, `import('./lazy.js')`,
  `new URL('data.json', import.meta.url)`, `fetch('data.json')`. Under the
  `tokens` mode the injection adds `<base href="/c/~<asset-token>/<tile>/<dir>/">`
  so they carry a path-scoped asset token, and whatever they load resolves
  under the same prefix. Another tile's files load relatively too
  (`../../lib/ui/button.js`) when the user can read that tile.
- **Absolute `/c/<tile>/…` URLs in markup and CSS don't** under `tokens`
  (`<img src="/c/apps/me/x.png">` carries no credential and fails; xbin-client
  logs why in the console). Absolute **module imports of your own tile** keep
  working (the import map remaps `/c/<tile>/`), as do workspace import-map
  entries. Under `origins` absolute URLs work too, but relative is the
  portable form.
- **`bx fix assets <tile>`** rewrites the absolute `/c/` URLs in your HTML,
  CSS, import maps and module imports to relative ones (dry run first,
  `--write` applies); `bx doctor` and `GET /api/xbin/tile-assets` list what
  remains. Relative URLs resolve to the same file in every mode, so the
  rewrite changes nothing today.
- **With the asset `<base>`** (tokens mode) xbin-client keeps the page
  behaving as if there were none: `href="#section"` scrolls, a relative link
  to another page of yours (`href="page2.html"`) navigates to it, and
  `history.pushState`/`replaceState` resolve relative URLs against the
  document URL. Setting `location.href = 'page2.html'` yourself would ask
  the asset plane for a document — navigate with an absolute path via
  `location.assign(xbin.url('/c/' + xbin.self + '/page2.html'))` instead. A
  document that sets its own `<base>` keeps it (ours then points at the
  same place, token-bearing).
- **`inject: false`** documents get no injection and so no asset `<base>`:
  under `tokens` none of their files load (use `origins`, or drop the flag).
- **`origins` mode** gives your tile its own origin: `fetch('/api/<you>/x')`
  works without `xbin.fetch` there (the tile cookie is your credential), and
  your tile gets its own `localStorage`/IndexedDB. `location.origin` is then
  the tile's origin, not the workspace's: a link built from it to a
  workspace page (`/login?invite=…`) or another tile is redirected to the
  workspace, but a link you hand to someone else is best built from a
  workspace-relative path. Your pages can be framed only by the workspace
  and by your own tile (`frame-ancestors`); your backend never sees the tile
  cookie and can't set cookies there (`Set-Cookie` is dropped). A
  sub-directory holding its own `index.html` is a component of its own and
  so gets its own origin: navigating your frame to it (a relative link)
  still works. Each tile deployment has an origin of its own too: at
  `/c/<tile>+<name>/` a raw `fetch('/api/<you>/x')` acts as that
  deployment, and its browser storage is its own.
- **In every mode**, a file that isn't `.html`/`.htm` (any case) is served
  with `Content-Security-Policy: sandbox`: as a subresource nothing changes,
  but opened directly or framed (`<iframe>`, `<object>`) an SVG's or an
  `.xhtml` file's scripts don't run. Ship an interactive page as `.html`.

`legacy` (today's default) still loads absolute self-references
credential-less; the next release removes that path
([compat.md](/docs/compat.md)).

**Sizing.** A view is framed inside a fixed-size card on the shell's snappable
grid (the user drags to size it, down to ~192px; content scrolls inside — it
can't stretch the card) and can also be opened full page. On a **Fixed
width** screen the card's width follows the browser window, and on a
**Tiled** one it is a share of the screen that changes as tiles come and go
(D193; a new screen starts Tiled, D205). Anyone may **maximize** a window over
the whole canvas (D397): your page isn't loaded again, its viewport grows and
shrinks back, so follow a resize as you would a browser window's. A hidden
or minimized window's page keeps running. On a screen in **Document mode** (D187) the card is as wide as its
row allows and **as tall as your document**: the frame takes the height your
page reports, so let it grow naturally — [frontend-kit.md](/docs/frontend-kit.md)
§Screen modes, §Document mode.
A screen may also hold headings and text between the cards (D192) — the
shell's own, never a tile ([frontend-kit.md](/docs/frontend-kit.md)
§Headings and text on a screen).
Design to be usable when **narrow** and to **reflow, never scroll
horizontally**: relative units, flexbox/grid, `max-width:100%` on media, and
wrap inherently wide content (tables, code, diagrams) in its own
`overflow-x:auto` container so the view body never overflows sideways.
Horizontal scroll on a tile is a bug — avoid it at all cost.

### `<bx-frame>`

```html
<bx-frame src="apps/thing"></bx-frame>            <!-- auto-height -->
<bx-frame src="apps/thing" height="420px"></bx-frame>
<bx-frame src="apps/thing" no-edit></bx-frame>
<bx-frame src="apps/thing" deployment="dev"></bx-frame> <!-- the page of apps/thing+dev -->
```

- **`deployment`** (optional): the tile deployment the page shows — the
  frame loads `/c/<src>+<deployment>/` and reloads and paints its build
  overlay from the tile's `deployments` events, while its terminal window,
  code, logs and proposals stay `src`'s. Empty or absent: the primary. The
  shell's window sets it from its deploy button
  ([tile-deployments.md](/docs/tile-deployments.md)). (The window's buttons
  draw `/vendor/bx-icons.js` glyphs, D184; this section names them.)
- **`docked`** (D407): the tile's window alone, filling the element — no
  page is loaded and no button drawn. Open it with `open(layout)`; `bx-pop`
  with `popBox()` null says it was closed. Its tabs are the tile window's,
  and the place, size and open state the person left that window in are not
  touched. For chrome that keeps a tile's terminals beside something else.

- **Place** (#7): `hash` is the page's fragment as it last reported it
  (without `#`; `''` for none), announced as a `bx-location` event
  `{path, hash}` (bubbles, composed) on every change; `navigate(hash)`
  sends the page there (`xbin:navigate`) — before the frame has loaded,
  its first load carries it. The shell's links use both (§Links to a
  place in your tile).
- **The terminal window, from outside** (D229): `open(layout)` opens the
  frame's terminal window (`'term'`, `'code'`, `'logs'`, `'prs'`,
  `'deployments'`; none keeps it as it is), and `open({session, layout?})`
  shows one of the viewer's sessions on the tile in it — the tab of a live
  session, the read-only transcript of one that ended — resolving `true`,
  or `false` when the id is neither (not theirs, another tile's, gone). A
  tile's page asks for it with `xbin.openSession` (below), which reaches
  the frame as the cancelable event `bx-open-session` `{from, tile,
  session}` for the embedder to take. `open({session: "new", draft?})`
  opens a new session's launcher instead, with `draft` as plain text for
  the composer of the session the person then picks — never sent by
  itself; only xbin's chrome for the workspace agent asks for it (a tile
  page's `session: "new"` is refused).
- **Auto-height**: the framed document reports its size via xbin-client
  (with hysteresis, so no resize loops). Set `height` for a fixed frame.
  The mode follows the element live (D187): setting or removing `height`
  — or a CSS `height` in its `style` — switches between fixed and
  auto-height in place, without reloading the tile; a frame turning auto
  takes the height its document last reported (clamped to 24–20000 px).
  The shell's Document mode relies on it.
- **Edit button**: 7×7 px, top-right, 35 % opacity until hover. Opens a
  **floating terminal window** with a shell cwd'd to `src`: it appears at
  the frame's corner and keeps its position *relative to the frame* — it
  follows the frame through scrolls and drags (D66); drags by its title bar,
  resizes by its bottom-right corner (a drag no tile page under the pointer
  can take, D217), and stacks above everything (click
  brings to front). A host may set the element's `popBounds` (a function
  returning a viewport rect) to fence the window in — the shell hands the
  canvas's tile extent, so a terminal never leaves the scroll area; the
  frame fires `bx-pop` when the window opens, moves, resizes or closes and
  exposes `popBox()` (its viewport box, `null` while closed) and `popZ` (its
  `z-index`, 0 while closed: for a host with a window to put over it).
  Ctrl+scroll inside adjusts the font size (remembered across terminals).
  Multiple terminal tabs per window; sessions persist server-side when you
  close it — reopening reattaches with scrollback, from any browser you are
  signed into (the session directory, D73: the frame asks
  `GET /api/xbin/term/sessions?cwd=` for its tabs, remembers nothing itself,
  and follows `term` events so a tab opened elsewhere appears here).
- **A window among windows** (D184): the pop-up has window chrome — its
  edge, its shadow, and a 3 px part tab across the top that says what its
  active tab is (a terminal, or an agent session). The window brought to
  the front last on the page is the active one: every kind of window says
  so with a `bx-window-front` event on `window` (`detail: {key}`, `key`
  empty once the active window closed) — these pop-ups, and the shell's
  cards, floating and spawned windows — so each knows whether it is the
  one.
- **Build state**: `buildState` is `'live'`, `'building'` (a build started)
  or `'failed'` (its last build failed: the overlay shows why); a change
  fires `bx-build` (`detail: {state, phase, retry}`, bubbles, composed), so
  an embedder's title bar can draw it (the shell's live square). While
  `'failed'`, `buildRetry` is the start xbind will try again —
  `{attempt, of, at, inSec}` (D242; §Runtimes & backend lifecycle) — or
  `null`.
- **Appearance relay**: when the frame's own document follows the person
  (`<html data-bx-theme="auto">`), the frame posts `xbin:appearance` to its
  iframe on every load and every change of the person's theme or density
  ([protocol.md](/docs/protocol.md) §Tile ↔ shell messaging); in a document
  that doesn't, it posts nothing. While this browser overrides the person's
  theme (D188: the shell's settings, *This device*), the frame's URL also
  asks xbind for the device's theme (`?xbin-appearance=light|dark`), so the
  tile's first frame is right, and the relay carries the device's theme.
- **Agent tab**: a pane's `+` (or the launcher) can open an **agent session**
  (D74) instead of a shell — a coding agent (Claude Code, Codex, Gemini, OpenCode) running
  in this tile's sandbox, driven over the Agent Client Protocol. The tab
  shows the transcript, tool cards, the plan, and a permission card any
  attached client can answer (first answer wins); an open tool card's first
  row ends with **Show Pretty** (the call's arguments and what came back,
  laid out for reading — §Show Pretty) — or, of a small call, has them laid
  out there already with **Raw** beside them (D399) —, as do the approval sheet's blocks
  (a request's body, a brief, a message, an MCP call); the same session is
  reachable from another browser or from `bx agent`
  (docs/overview/09-terminals.md §Agent sessions). A tab whose session
  ended keeps its transcript, greyed, until you dismiss it. **Images the
  agent read** (D398): the read's line ends with the picture, small, and its
  size; opened, the card is the picture with its type, size and weight and
  "As the agent saw it"; a click shows it large (newer, older, actual size,
  go to the call). An agent that reports a file's path and no picture (Codex,
  xbin Agent) gets those words instead, and "Open the file as it is now" when
  the file lies in the tile. **Recent media**, beside Diagnose once there is
  one (without a number while only events not read yet, or a sub-agent's own
  session, may have some), is the gallery of them, newest first, with its
  sub-agents' (All, This agent, Sub-agents); it fills its first view from the
  log, and Load older reads on. Everywhere but large a picture is a small
  copy, asked for when it is near the view (D417): the picture itself is read
  when it is opened large, over its copy, enlarged. A long transcript opens
  with a screen or two of its end, so it is there at once on a slow link too;
  scrolling up loads earlier entries in place (D124), and nothing moves as
  they or the pictures come.
  **Slash commands** (D316): typing `/` lists xbin's own commands beside
  the ones the coding agent advertises, xbin's with an "xbin" chip —
  `/compact`, `/clear` (also `/new`), `/stop`, `/model`, `/mode`, `/effort`,
  `/help` — each a shortcut to what the tab already does: `/clear` starts a
  new session of the same coding agent in this tab's place, as the launcher
  does (its mode and model are your last picks for that agent), and ends
  this one — its transcript stays in History, where it can be continued;
  while a turn runs it says to `/stop` first; `/stop` is Stop; `/model`, `/mode` and `/effort`
  open that picker over the box, or pick the choice you name (`/model
  sonnet`; a mode that stops the agent asking is confirmed first); `/help`
  lists the commands here. For what is done to its own context the coding
  agent's own command of the same name wins and is sent to it as text, as
  before — its `/compact` is the only compaction there is: where it
  advertises none, `/compact` says so ("OpenCode has no /compact") and
  sends nothing. The Agent tab's own controls stay xbin's whatever the
  agent advertises: `/stop` and `/help` always, a picker (`/model`, `/mode`,
  `/effort`) while the session has one. A command that can't run now
  is listed with why (`/stop: nothing is running`). Only an exact command
  runs: `/etc/hosts is broken`, a second line, or a line that starts with
  `//` or a space is a message. What a command came to is said over the box
  (a live region); Enter on the menu puts the command in the box, the next
  Enter runs it. **The iOS app's Agent tab** (a coding-agent session on the
  app's agent screen, D326) has the same commands by the same rules — the
  table, the parse and the clash rule are a port held to this module's own
  output — with the app's own parts: the menu over the message box (xbin's
  rows wear a small "xbin" tag; a tap puts the command in the box, Send runs
  it), `/help` in a sheet, `/model`, `/mode` and `/effort` open a picker
  sheet (a mode that stops the agent asking is confirmed first, in these
  words), and what a command came to is a line over the box that VoiceOver
  reads. Its Stop, like this tab's, takes the messages held for the turn's
  end back into the box before it cancels. A start xbind refuses — a limit
  on open sessions says which, whose and what to do (D320) — and a start
  that failed (D315) are shown whole and selectable, once — with nobody
  sending a message too, from the session's last status (`why`, D329: how
  the coding agent's process ended and what it wrote); a session that
  ended (here, elsewhere, or by your workspace agent) leaves the tab in its
  ended state with why where the session said why.
- **The agent note** (D301): while one of the viewer's own coding-agent
  sessions on the tile works, waits for them or has just finished, a slim
  strip of xbin's chrome along the frame's bottom edge says so — inside the
  frame and under the iframe, never over it: the iframe is the strip's
  height (28 px) shorter while it shows (a fixed-height frame keeps its
  height; an auto-height one grows by the strip), and the tile can't draw in
  it. It names the coding agent as the catalog does ("Claude Code",
  "opencode"…) and its state: *is working on this tile* (running, starting,
  cancelling), under the workspace's live line in the agent field
  (`bx-working agent`, D313); *needs your answer* (`waiting_permission`, or a
  permission or question unanswered) and *needs you to sign in*
  (`needsSignin`), in the warning tone with the waiting mark
  (`bx-needs-you`); *failed* (its turn failed while the page watched); *finished*
  (it went idle after working while the page watched — for a minute, or
  until the window is opened on it or it is dismissed). Then *started by your
  workspace agent* when the session's `origin` is `agent`, its last line (the coding agent's own words: quoted and slanted, hidden characters shown), a
  count when several have something to say ("2 agents": the one that needs
  the viewer first, then a failure, then one that works), and a button —
  **Open**, **Answer**, **Sign in** — that opens the frame's window on that
  session (`open({session})`). It hides while the window shows that
  session; its × hides it until the session's state changes. Narrower, the
  last line goes first, then who started it, then the count; the name, the
  state and the button stay. Two frames of one tile say the same. It reads
  `GET /api/xbin/term/sessions?cwd=<tile>&compact=1` (the viewer's own
  sessions) when the frame mounts on a tile that has one and on the
  directory's `term` events (a `status` that says what it holds already,
  read by a listing after the change: not), takes the state from `term` op
  `status` ([protocol/events.md](/docs/protocol/events.md)), and asks again
  for the last line every few seconds while a session works and the frame is on
  screen — never while the browser tab is hidden. A live region
  (`role="status"`), there while empty.
- **Loading bar** (D301): until the iframe's document fires `load` — its
  first load, a reload, the re-navigation after a grant change — a 2 px
  indeterminate bar runs along the frame's top edge, shown only once the
  load has taken 300 ms (`prefers-reduced-motion`: a still bar).
- **The window is an IDE** (D202): down its left a tool strip — each tool
  a glyph and one word: **Files** (`folder`), **Changes** (`diff`),
  **PRs** (`branch`, with the open count), **Assist** (`chat`, the
  Assistant: below), **Deploy** (`deploy`, on an xbind with tile
  deployments), **Scheduled** (`clock`) and, at the bottom, **Runtime**
  (`gauge`: below) and **Logs** (`list`). The
  rest is **panes**, each with its own tab strip: sessions (shells and
  coding agents), files, changes, change proposals and the Deployments
  page are all tabs. Files, Changes and PRs open their list in a side panel
  (the tool again closes it); a file, a not-yet-committed change, a commit
  or a proposal opens as a tab in the **focused pane** — the one last
  clicked or typed in — or shows where it already is. Deploy opens the
  Deployments panel as a tab. **Logs** opens a dock along the bottom with
  the backend's output. Each pane's `+` starts a session there (Bash or a
  coding agent); split right / split down divide a pane (its active tab
  moves to the new one), and a tab dragged onto another pane's middle moves
  there, onto its right or bottom edge splits it. Dividers drag (or move
  with the arrow keys once focused; a double-click evens them). An empty
  pane shows the start screen (below). A session never reloads when it moves: a shell
  keeps its scrollback, an agent its place. The layout is kept in your
  window pref (`ide`, beside the fields older frames read); `open(layout)`
  keeps its values — `term` the session in view, `code` (and `split`) the
  Files list, `logs` the dock, `prs` the proposals and the newest open one,
  `deployments` the Deployments tab, `runtime` the Runtime tab.
- **Start screen** (D439): what an empty pane shows. Bash and the coding
  agents offered on the tile are one grid of equal cells, one to four columns
  by the width of the pane, each with the one fact that tells it from its
  neighbours ("your sign-in", "needs a sign-in", "workspace connector"; all of
  it in the cell's title), the one started last marked "last". What isn't
  offered here comes last, not to be pressed, with why in a few words and
  xbind's sentence in its title; what you hid is under "Hidden by you". Beside
  the heading: the deployment a new session calls (once the tile has a
  deployments record) and, where VMs can run, the VM switch. The notices (an
  older base image, live reload paused) are a line each under the grid. Recent
  sessions and scheduled jobs stand beside the grid in a pane from 800 px,
  below it in a narrower one; the agent and the turns are columns only where
  the title keeps its room. A click is answered at once by the working mark
  on its cell, and nothing else can be started until the session is there,
  its question is cancelled or the window is shut. When you open the window
  the keyboard is on the cell started last, so Enter starts it again; the
  arrow keys move in the grid. A listing of the coding agents that failed
  says so, with Try again. A new session the workspace agent hands words to
  (`open({session: "new", draft})`) uses the same grid over the panes, with
  whose words they are above what scrolls; what it covers can't be reached
  meanwhile, and **Not now** also drops a start of it under way.
- **Runtime** (D388): the tool opens the tile's Runtime as a tab (one a
  window, never saved in the pref's tabs), `<bx-tile-runtime tile>`, a
  process manager for the tile. Top to bottom: a bar — the range (`1h`,
  `24h`, `30d`), the tile's state now (running or stopped since, restarts,
  last request, the wake-ups in range), the requests unit (per second,
  minute or hour; preselected as the one whose average over the range is
  nearest 10); the charts, one cursor for all of them (pointer, touch,
  ← →: each heading says its values at that time) — CPU and Memory against
  their limits, Requests (errors stacked) and their average Duration, I/O,
  Network, Processes, each with the tile's active time shaded and its
  starts, stops and wake-ups marked with their cause ("woke by a request
  from CRM", "stopped: idle"); the processes — the tile's sandboxes
  (backends of every deployment and partition, terminals, agent sessions,
  tile sandboxes: kind, name, owner, isolation, uptime, CPU, memory against
  its limit, processes) and under each its processes by parentage (pid,
  command, CPU, memory, threads, open file descriptors, uptime; a value
  xbind can't read is "—"), read every 3 s while in view; the peers — the
  tiles and callers that call this tile and those it calls, egress through
  a tile and to the internet included, with requests, errors, bytes and
  when last seen; and the tile's limits (`<bx-limits view="section">`, as
  its ⚙ has them). **Who sees it**: a workspace admin, or a person whose
  level on the tile is terminal (who may open its terminal); anyone else
  who opens the tab reads "Only people who can open this tile's terminal
  see its runtime." and nothing more (the tool is in every window's strip:
  the window doesn't know the person's level). A non-admin sees the shared
  backends and their own sandboxes; others' are counted, not described.
  A session on several tiles is a row in each of them ("6 tiles") without
  CPU, memory and processes: what it uses is none of the tiles' alone, and
  in none of their charts.
  **What an admin can do**: End a process (TERM), then Kill it (KILL; Shift
  with End asks Kill at once), and Restart or Stop a backend (a person's
  partition of it: Stop only) — each asked in a row under the one it is
  for, saying what it will do, never a modal; a refusal shows xbind's words
  in that row, and where xbind offers the sandbox's own stop instead (a
  sandbox without a cgroup of its own, a VM) the row asks that ("End shell
  instead? The terminal's session ends, and every process in it."). A
  sandbox's first process offers no End: ending it is the sandbox's stop.
  The range and the unit picked
  are kept in the window pref (`runtime: {range, unit}`, beside `ide`). It
  refreshes only while it is on screen and the page is visible. The routes
  are [protocol/runtime.md](/docs/protocol/runtime.md)'s.
- **The editor** (D286): a file's tab is `<bx-code-view component path>`
  (with `assist`, which the window sets, its head has an **Assistant**
  button that sends `bx-assist-open {component, path}`), CodeMirror 6 on
  the workspace's theme. A person with terminal level on the
  tile edits it — the server says so per file (`writable`,
  [protocol/code.md](/docs/protocol/code.md)) — and everyone else reads it,
  as before. Edits save themselves about a second after the last keystroke,
  and at once on Ctrl/Cmd+S, when the editor loses the focus, on a tab
  switch and when the window or the page closes; the head says how the save
  stands (Unsaved, Saving…, Saved, Changed on disk, Not saved and why), and
  so does the tab's word while it needs a look. The head's **Autosave**
  switch is the person's own pref (`GET`/`PUT /api/xbin/prefs/editor`
  `{autosave}`); off, Ctrl/Cmd+S saves. A save is a save like a terminal's:
  live reload does what it does for one. Each write carries the file's rev
  as the editor read it; a file changed meanwhile (an agent, a terminal) is
  never overwritten — the editor shows both as a diff with **Keep mine** and
  **Take theirs**. A file with nothing unsaved follows the disk (the tile's
  save events and, while its tab is in view, a conditional re-read every
  few seconds, as nothing is sent while live reload is paused), keeping
  its cursor and scroll. The gutter marks lines added, changed and deleted
  since the last commit (a new, untracked file: every line), live as you
  type and in a read-only view too; a click on a mark shows what was there,
  with **Revert this change**. Autocomplete offers the language's own
  completions where it has them, the file's words and the words of the
  tile's other open files. Files' **+** makes a new file (for who may
  write). The open files are the window's buffers (`/vendor/code-buffers.js`,
  [frontend-kit.md](/docs/frontend-kit.md)): a tab switch keeps unsaved
  text, undo and a pending change; an assistant reads them and **proposes**
  changes, which the editor shows as chunks with Accept and Reject (and
  Accept all / Reject all) — nothing of a proposal is written until it is
  accepted, and an accepted chunk is an ordinary edit (undo takes it back).
  **Ctrl/Cmd+K** asks the registered inline provider to rewrite the
  selection (or write at the cursor), streamed as a pending change —
  Ctrl/Cmd+Enter accepts, Esc rejects; **Ctrl/Cmd+L** sends the selection
  to the assistant (`bx-assist-open {component, path, selection}`, bubbling
  and composed). Ctrl/Cmd+S in the editor never reaches the shell's own
  Ctrl/Cmd+S. The app's Code tool stays read-only.
- **The Assistant** (D287): a tab (`assist`) beside the editor — **Assist**
  in the tool strip, **Assistant** in a file's head, or Ctrl/Cmd+L in the
  editor (which adds the selection to the next message) opens it split to
  the right of the pane in focus, and focuses it once it is open; a file
  it or a list opens goes in the pane beside it, never over it. It is a
  coding assistant on the workspace's LLM connector, run in your browser as
  you, for the tile ([llm.md](/docs/llm.md) §The tile window's assistant):
  it reads the tile's files — what the editor holds, unsaved edits
  included — and **proposes** changes, which open in the editor as chunks
  to accept or reject; its **Proposed changes** list follows what you
  decide there. Nothing is written before you accept. Its model picker
  preselects the workspace's default; **New chat** starts again (proposals
  still waiting keep their rows). With the editor's inline provider it
  also answers Ctrl/Cmd+K. Who may use it: whoever has terminal level on
  the tile (and anyone the people switch admits; a person who may only
  read the tile gets explanations and no proposals). When it can't serve,
  it says why in plain words and what an admin changes. The conversation
  lasts for the browser tab's life (`sessionStorage`); moving its tab or
  closing and opening it again keeps it. A deployment's frame (`<bx-frame
  src="apps/x+dev">`) reads and edits its tile's files in its window, as
  a window showing a deployment does.
- **The title bar and the status bar**: the 28 px title bar holds the live
  square, the tile's name and path, and the window's close (`xmark`) in a
  column of its own at the right — it never moves, however narrow the
  window or whatever it shows. The **status bar** along the bottom belongs
  to the session in view (the session tab last chosen or focused): its
  network scope, tile API (or target deployment), VM and GPU pickers, then
  the tile's live reload controls, a base update when the terminal layer is
  on an older base, and the reset. The pickers ask before restarting a live
  session, since the network scope, GPU and API token are fixed at spawn; an
  ended or past session shows only the tile's controls, and no session
  none. A window under 640 px (and the phone sheet) shows the tools as
  glyphs alone, opens the side panel over the panes, and folds the
  session's pickers into one chip whose menu holds the same choices — as a
  wider window's status bar does where its full form doesn't fit (a short
  session name, the tile API and GPU pickers are never cut short; the
  network and target pickers, the live reload chip and a long name give
  way first); on the phone sheet the panes don't split. A window restored open (a reload,
  another browser) loads the same pickers, VM toggle and base-update state
  as one opened by hand.
- **Live reload**: the most specific mounted frame for a changed path
  reloads — editing `apps/cal/widgets/month` reloads that frame, not the
  whole `apps/cal` frame, when both are mounted. Frames of a pinned
  deployment don't reload on saves; they reload once when a deploy changes
  the code it serves (§Live reload and tile deployments). While a coding
  agent works on the tile (D344), saves wait: its frames reload once, at
  the end of the agent's turn.
- **Reload held** (D344): while a coding agent works on the tile and saves
  wait for its turn's end, the status bar shows a chip — `pause`, "Reload
  held" and the count ("3 files"), never cut (in a folded bar the pickers'
  chip gives way) — and **Reload now** beside it, one click: the build now of
  `POST /api/xbin/tile-build`, the chip wearing the working mark until it
  answers (a failure: `error` on the chip, its words in the tooltip, and
  the frame's build overlay as for any build). The chip goes once nothing
  waits or the tile is let go. It reads `GET /api/xbin/tile-build` and
  follows the `hold` event (docs/protocol/runtime.md §Build now and the
  turn hold); a viewer who may not build the tile, or an older xbind, gets
  none.
- **A tile deployment**: `<bx-frame src="apps/cal+dev">` shows deployment
  `dev` of `apps/cal` (`/c/apps/cal+dev/`) to people who may open it — write
  access on the tile. It is never chrome, and it reloads and paints its
  build overlay from the tile's `deployments` events.
- **Build errors** render as an overlay with compiler output; cleared by the
  next successful build. A failed deploy of a checkpoint paints none: the
  tile keeps serving its previous code.
- **Live reload controls**: the terminal window's status bar shows the
  tile's live reload state. In the zero state that is one entry, `deploy`, whose menu
  offers Pause live reload; while live reload is paused, a chip (`pin`,
  "Live reload paused" and "3", the files changed since, each its own
  element; `pin` and "3" in a narrow window) and a Reload now offer
  (`refresh`, "Reload now (3)"), the
  chip's menu holding Reload now and a Resume live reload on submenu.
  Every operation confirms from a dry run of the exact request.
  The start screen has a line while live reload is paused (nothing is drawn
  over the page: in the shell the tile's window head carries `deploy`); open
  terminals print a grey line when live reload pauses or
  resumes, or code moves or fails to. With branch-assigned deployments
  (`branches/1`) the chip names the work tree's branch after a switch
  ("Live reload paused" beside "branch main") and its menu leads with the offers to
  follow it — resume or attach live reload on the deployment assigned that
  branch, keep the deployment on it this time, or add a deployment for it
  ([tile-deployments.md](/docs/tile-deployments.md) §Assigned branches).
  The **Deploy** tool opens the
  **Deployments panel** as a tab (its rows tag the session in view's target `Dev API`
  and the live reload target `live reload`, with the `live` glyph), and
  once a tile has more than an unprotected `main` the tile API select picks
  the session's target deployment ("target: dev"; switching restarts the
  session; an `<option>` holds no glyph, so the select's entries are words:
  "tile API", "no API"). An xbind without tile deployments draws today's
  window.

Frames nest. The root page is itself a component full of frames; you can
frame the root inside the root if you enjoy that sort of thing.

### `<bx-grants>` and `<bx-bindings>`

The decisions waiting for the viewer (`/vendor/bx-grants.js`,
`/vendor/bx-bindings.js`): `<bx-grants>` shows the pending grant requests
the viewer sees (`GET /api/xbin/grants` `pending`), each with **Approve**
(or who to ask, or why it is blocked); `<bx-bindings>` shows the
**interfaces to bind** — unbound slots the viewer may wire — with a
provider picker and **bind**. Each renders nothing when there is nothing to
decide, so a page can hold them permanently. The full list of grants and
bindings is the admin console's (*binding* → grants, wiring): `<bx-grants>`
no longer shows an "N grants active" line or its list (D188).

`tile="<path>"` shows only that tile's: its requests (`from`) or its slots
(`component`). **The shell draws them on the window of the tile that
asked** (D195), not in a strip at the top: a key badge in the window's
title bar counts what waits, and a popover over the top of the window
holds that tile's requests and slots (and its partition consent asks) — ⌃
folds it to the badge, the badge opens it again, a new decision opens it
too; on a phone, and on a Document-mode card, it sits in the card's flow
above the tile. A tile that isn't on the screen shows nothing but its
sidebar flag: its row carries the key, and a closed folder holding such
tiles counts them. Every instance on a page reads the same requests and
dismissals once (`/vendor/bx-requests.js`), so a dozen cost one fetch.

**Dismiss** (D188): every request and every row has a quiet **Dismiss**
that hides it for the viewer — on all their devices, and nowhere else:
the request stays pending, the tile is unchanged, and other admins, the
organisations tile and the admin console still show it. With nothing
left that the viewer hasn't dismissed, the element renders nothing — no
count, no restore line; the shell's settings window, under
**Notifications**, has **Show dismissed (N)**, which brings back everything
dismissed (requests, rows, warning banners, limit prompts and the Agent
tab's notices), with a count of each kind.
The dismissals are the viewer's pref `dismissed` in the bucket the page's
`xbin.fetch` reaches (the shell's, in the workspace root page;
[protocol/workspace.md](/docs/protocol/workspace.md) `/prefs`):

```json
{"grants":   {"<from>|<target>|<role>": "<dismissed at, ISO 8601>"},
 "bindings": {"<component>|<slot>|<kind>": "<dismissed at>"},
 "alerts":   {"<kind>|<message>": "<dismissed at>"},
 "limits":   {"<tile>|<kind>|<ask>": "<dismissed at>"},
 "notices":  {"<the line's words>": "<dismissed at>"}}
```

`notices` are the lines xbin says in a tile's Agent tab that it marks as
information alone (`info`, [protocol/agents.md](/docs/protocol/agents.md)
→ `notice`): their × — **Don't show this again** — hides the line in that
session and in every session that says the same words (white space runs
count as one space); a line whose words differ (another sign-in's name,
another reason) shows. The server lists no notices to prune them against,
so the newest 100 are kept and one older than 180 days goes; the Agent
tab renews a dismissal it applies once it is 30 days old, so a line still
said stays hidden. A kind an older shell doesn't know is still counted
and brought back by its Show dismissed (it goes over the file's `KINDS`).

A request whose key changes — another role, another target — is a new one
and shows again; a dismissal of something the server no longer lists
(approved, bound, withdrawn) is pruned once two reads of the list in a
row, about 5 s apart, don't name it (a tile gone for a moment — a
half-written `xbin.json` — keeps its dismissals). The person's other open
pages follow through the `prefs` event, and the shell's organisations
badge leaves dismissed items out. Every dismissal on a page is stored
through one chain, one at a time, so several at once never undo each
other; one that can't be stored is tried again, then shown again with a
message. The keys, the store, pruning and the badge's count are
`/vendor/bx-dismiss.js` (no imports).

### `<bx-terminal>`

The terminal of `<bx-frame>`'s pop-up: xterm.js with predictive echo (D70),
its settings menu (palette, font size, prediction) and Ctrl+scroll for the
font size. The palette is *Workspace (follows the theme)* unless the person
picks one: its colours are the `--bx-term-*` tokens, so an open terminal
turns light or dark with the workspace, live; the named palettes include
*Concrete Night* and *Concrete Day* (a dark terminal in a light workspace is
one pick) (D184). The font is the `--bx-mono` token, Atkinson Hyperlegible Mono (borders and arrows, which it has no glyphs for, are drawn by the stack's next face, JetBrains Mono, scaled to the same cell). It speaks the terminal wire ([protocol/terminals.md](/docs/protocol/terminals.md) §The terminal
wire) to one of two places:

- **xbind's `/ws/term`** — the `cwd`, `net`, `gpu`, `api`, `vm` and
  `session` attributes: a shell on a tile, for people with the terminal
  level. The shell uses this; its shape follows the shell. `for` names an
  agent session of yours on the same tile that a new shell runs a coding
  agent's sign-in for: the shell gets the home that session mounts
  (`/ws/term?for=`, D267).
- **`src`** (attribute or property) — any endpoint on the terminal wire,
  from a tile's own page. Typically a sandbox manager's terminal through
  your bound interface ([sandbox-manager.md](sandbox-manager.md)
  §Terminals):

  ```js
  import '/vendor/bx-terminal.js';
  const m = xbin.iface('sandboxes').endpoints[0];   // {provider, instance?, url}
  const t = document.createElement('bx-terminal');
  t.src = `${m.url}/sbx/sandboxes/${id}/tty?cwd=${encodeURIComponent('/work')}`;
  t.addEventListener('bx-session', (e) => { execId = e.detail.id; });
  t.addEventListener('bx-exit', (e) => console.log('ended', e.detail.code));
  box.append(t);   // give it a height: it fills its box
  ```

  A path on this host is dialled with your page's credential: in a tile
  its frame token (`xbin.ws`), so the callee sees your tile as
  `X-XBin-From` and the signed-in person as `X-XBin-User`; in chrome the
  session cookie. A `ws:`/`wss:` URL on another host is dialled as it is,
  with no credential. Every connect sends the terminal's size first; the
  `session` frame's id lands in the `session` attribute; with `echoAck`
  the terminal predicts as it does on `/ws/term`.
  - **A drop** (1006, 1001, an error code) reconnects with backoff — 500 ms
    doubling to 10 s, six tries, counted afresh once a socket stayed open
    5 s — keeping the screen. A sandbox manager's route
    (`…/sbx/sandboxes/{id}/tty`) reattaches to the same exec
    (`…/execs/{session}/tty`: its ring replays); any other `src` is dialled
    again, and whether that is the same shell is its server's call.
  - **A refused handshake** can't be read by a page (the socket just
    closes): after two in a row the terminal says it could not open and
    stops — check what you can before connecting. A reattach refused twice
    starts a fresh session at `src`.
  - **The end**: an `exit` frame, or a clean close (1000, or none), prints
    how it ended and fires `bx-exit` (`detail: {code, signal}`); the
    element stays, for its host to close or reuse.
  - **Another `src`** starts over there (after an exit too). Leaving the
    page, or removing the element, closes the socket and leaves the command
    running; ending it is the endpoint's route — a manager's `DELETE
    …/sbx/sandboxes/{id}/execs/{session}`.

Links (D178): a click on a URL a program printed opens it in a new tab with
no opener — http and https only, never one with a user part
(`https://a@b/`), and whole however it was drawn: an OSC 8 hyperlink opens
its target from any row it spans, a URL the program broke over rows with
real line breaks is joined back (it reaches the right edge and the next
rows are URL characters alone), and plain URLs link as before. An OSC 8
link opens at once only when what its cells show is part of its target
(and a host they show is the target's host) — a TUI's own long URL, one
piece per row; one that shows something else first asks, naming the host
and the whole URL it really opens. A program's OSC 52 copy (Claude Code's
"c to copy") writes the clipboard while the terminal has the focus, at
most 1 MiB; a read (`?`) is ignored — nothing is answered back. In a tile,
new tabs need `cap:open-links`.

Events: `bx-session` (`detail.id`; on `/ws/term` also the scope fields) and
`bx-exit`. A picked palette, the font size and prediction are kept in
`localStorage` where the document has one; a sandboxed tile has none, and
gets the defaults (the workspace palette, the theme's terminal size).
Escape goes to the program in the terminal — don't put it in a modal
`<dialog>`, which closes on Escape (the agent template's terminal pane is a
fixed panel for that reason).

### `<bx-trace>`

"Diagnose context" (D355): the debugger of one agent trajectory — what an
agent did, call by call, and every model request exactly as it was sent
([protocol/trace.md](/docs/protocol/trace.md) is what it reads;
[frontend-kit.md](/docs/frontend-kit.md) §The debugger kit how it is
built and extended). A host mounts it with `createDebugger` — it paints
its grey layout at once, then loads — or as an element:

```js
import { createDebugger } from '/vendor/trace/kit.js';   // kit revision ≥ 2 (/vendor/trace/rev.js)
import { HttpSource } from '/vendor/trace/sources/index.js';
const dbg = createDebugger({ el: box, source: HttpSource(base, fetch), host: { id: 'agtt', me, role, close } });
// or: const t = document.createElement('bx-trace'); t.source = src; t.host = ctx; t.extensions = []; box.append(t);
dbg.select('call:12'); dbg.show('prompts'); dbg.refresh(); dbg.destroy();
```

It fills its box (give the box a size: the shell's opener mounts it over
the page). What is on it:

- **The top bar**: the trajectory's title, its agent and models, whether
  it is a run, a live session or an ended one; the **truth chip** —
  "Exact", "Reconstructed: may differ in N ways", "As seen over ACP" —
  whose list says what this trajectory cannot show; the totals (calls and
  resends, tokens in with the cached share, out with reasoning, cost, wall
  and model time, tools, compactions, the window, the source); a search
  over the text of every part of every request (`/`), whose hits mark the
  calls that hold them; the tree's toggle, the keys, Close.
- **The tree** on the left: the runs (the root and its sub-runs, with
  their class, status and outcome), the sessions it started (a double
  click opens one in its host), the turns, each with the person's first
  words.
- **Two panes of views**, each a tab strip: Graph and Prompts in the wide
  one, Request, Findings and Analyses beside it. A view moves to the other
  pane (its tab's right-click, or the arrow at the strip's end); the
  divider drags and takes ← →. The panes' sizes, which pane each view is
  in and the tree are kept per browser (`localStorage`, when the document
  has one). Under 1000 px the panes stack and the tree folds away; the
  bar between them drags (↑ ↓ on it, a double-click resets) to give the
  graph more or less of the height, kept per browser too.
  - **Graph** — the trajectory over time: the root run's context, a column
    a call, its height the prompt's tokens stacked by group in the order a
    provider reads the prompt — the system prompt at the bottom, then the
    tool definitions, then the conversation, whatever the body's order
    ([frontend-kit.md](/docs/frontend-kit.md) §The prompt cache); the
    **prompt cache** over the whole width of every column, at every zoom
    (the terms: [frontend-kit.md](/docs/frontend-kit.md) §The prompt
    cache) — the cached part muted and hatched under a line (the
    provider's count; no line where it is not known), the new input above
    it at full colour, a cache miss's span (what could have been cached
    and was not) in caution stripes of the warn colour, what a cache break
    made the call send again in stripes of the danger colour, and above
    the column a mark with its words (● miss 24k, ◆ break 23k, ○ while the
    two requests are read): a click selects the call — a break's mark the
    part where it broke, its request opens there — and the hover says the
    numbers in words; a compaction a fold where each group's band flows
    from the stack before to the stack after (a tight one in the danger
    colour), the window and the compaction budget dashed, a switch of model
    or wire a line through it, the summariser's and the titler's calls
    faint; above it the overview's phases and the findings; below it each
    sub-run's lane joined by its spawn and its delivery, the sessions it
    started (a sub-agent's wait for its person on its row), the turns, the
    tool calls (a loop one bracket: "go test ×4"), the events (an approval
    as long as it waited, holds, retries, errors, caps), a strip of out
    tokens, latency, cost, cached share, new input or held time, the axis —
    calls, or time with idle over a minute drawn a minute long and marked —
    and the minimap. Wide enough, a column is its recipe: every part a
    segment, in order. Width: wheel or + − zoom, a drag, the minimap or a
    sideways scroll pans. Height (the token axis's own scale): Taller,
    Shorter and Fit height beside them, Shift+wheel around the pointer (a
    plain wheel over the axis too), Shift+↑ Shift+↓, `h` fits, a drag up or
    down on the axis, a double-click there fits; taller than the view, a
    drag (or ↑ ↓) pans it and the ticks follow. 0 and Fit fit both ways, t
    switches the axis, l the scale; a click selects, a double-click
    inspects, a right-click is the menu of what is under the pointer. The
    legend says each colour and mark (under 700 px behind its button).
  - **Request** — the selected call's request as sent: its head (run,
    purpose, the model and the one that answered, how it ended, the truth
    chip with its drift list, the tokens, cost, attempts and holds; Why?
    and Copy request) and its tabs: **Parts** (the recipe in order, a row a
    part — its kind, where it came from, its first words, tokens, bytes,
    its word for the cache: cached, missed — sent before unchanged, not
    read from the cache — or new; a boundary row where the cache ends,
    where what the call before sent unchanged ends, and where a break
    changed the prompt — virtualised; open, its
    text read a range at a time, the analyses' citations, the selected range
    and the search's hits marked; select words for Why? or a link to them;
    ↑ ↓ and Enter), **Wire** (the body as sent, read on as it scrolls; the
    connector's two bodies side by side; indented once all of it is read),
    **Diff** (against the run's call before for the same purpose, or any
    call: entered, left, masked to stubs, folded into a summary, replaced by
    a new version of its source — with a line diff — and the tokens of
    each), **Tokens** (by group and the largest parts, estimates scaled to
    the provider's count; the prompt cache: cached, new input, what the
    call before sent unchanged, and the verdict — a break at its part, a
    miss with its likely cause — saying what is the provider's count and
    what the kit's estimate),
    **Response** (its text, reasoning and the tool calls it asked for, each
    linked to its result), **Attempts** (each sending of the body, its
    status, timings, holds and error; the parameters). Every block of text
    or JSON here has **Show Pretty** (D364) beside its Copy, or in its
    heading: an open part, the Wire body, the answer's text and reasoning,
    the parameters, and each side of a version's diff — a pop-up that lays
    the value out for reading (see §Show Pretty below).
  - **Prompts** — the system prompt and the tool prompts at the selected
    call (or a pinned one), section by section, grouped (system prompt,
    instruction files, MCP instructions, tool definitions, summaries, the
    harness's own): where each came from (a constant's file and line, the
    class, the file and whether a cap cut it, the server, the note's key,
    the compaction a summary is of), its share of the context, a strip of
    the calls that held it, and its versions with the change from the one
    before. An open section has **Show Pretty** beside Show in the request:
    a tool definition reads as its name, its description as markdown and
    its parameters as a table.
  - **Findings** — the detectors' findings by severity (a possible one
    says so), each selecting its calls in every view and listing its refs as
    links; the detectors that could not know on this source and why; a
    detector that failed.
  - **Analyses** — "Summarise this trajectory" and "Ask why" (about the
    selected call, tool call, finding or words) on a chosen model, through
    the source's `analyse` (a source that does not analyse says so); under
    "About …", in the form and in a Why's detail, the element itself — a
    part's words, a message, a tool call and its result, a call's answer —
    a few lines with Show all ("not kept" when the source does not hold
    it); a failed one says why once, in its detail, with Ask again; a
    finished overview's phases as a graph (each selects its calls), its
    decisions and problems; an answer's claims; every citation a link that
    shows the cited words in the request and the prompts — verified, moved,
    or shown as not supported by the request.
- **The status line**: the selection in words, what is still being read
  (the working mark), the main keys.

Keys (`?` lists them): ← → the call before or after in its run (Alt: any
run), Shift+← → or PageUp/PageDown the turn, `[` `]` the compaction, `n`
`N` the finding, Home End, Enter the request; `g` `p` `i` `f` `a` the
views; `/` search; the graph's + − 0 t l, Shift+↑ Shift+↓ and `h`;
Escape closes a menu. The debugger keeps the keyboard:
a view that cannot take the focus leaves it on the frame.

The selection is one ref (`call:12`, `part:<hash>`, `tool:<id>`,
`cmp:<id>`, `step:<seq>`, `run:<id>`, `session:<id>`, `finding:<id>`):
every view follows it. The deep-link state — the view, the call, the part,
a range of its text, another ref — is read from `createDebugger({state})`
and told to the host as it moves (`DbgCtx.onState(state, text)`, the text
`view=inspector&call=12&part=…&range=67-117`; `/vendor/trace/link.js`
encodes and decodes it). A host's `at` the source does not hold opens it
with nothing selected; `view: 'why'` opens Analyses asking about `at`.
Errors say what to do: a backend from before the debugger ("update its
template"), a trajectory the reader may not read, one deleted, a sealed
vault (`unavailable`: "ask again once the vault is unsealed"), a connection
lost (Try again). A session through the LLM connector shows its capture
and its event log together (the approvals, waits and turn ends are the
log's), its compactions read from its requests and drawn dashed, marked
inferred. Colours are the theme's tokens,
read again when the appearance changes; motion follows
`prefers-reduced-motion`. `testApi()` is the harness's view of it
(`hack/ui-harness/passes/tracedebug.js`).

### Native app UI (`native.js`)

Every tile works in the xbin app as its web page. A tile may also ship a
**native UI entry** — `native.js` next to its `xbin.json`, or the path the
manifest's `"native"` names — a module the app runs to draw the tile with
native controls; anything the app can't show that way falls back to the web
page. How to write one — the template API, every primitive, the rules — is
[native.md](/docs/native.md). What xbind does for it:

- **Discovery.** `GET /api/xbin/components` lists `native: {entry, pack?}`
  (the tile-relative module path; the current pack's hash once xbind has
  computed it — listing never computes one) for each tile with one, and
  `mobile: {screen?, card?, screens?, files?, problem?}` for each tile whose
  manifest has the `"mobile"` key (D348: what is usable of it, and what was
  left out). `GET /api/xbin/whoami` says `native: {runtime: 1, packs: 1,
  card: 1}` — this xbind serves runtime documents, packs (D349) and boots
  card entries. Trusted chrome (root, shell, an approved `chrome: true`
  tile) never has a native UI: it acts as the signed-in human, so the app
  opens it in the browser.
- **The runtime document.** `GET /c/<tile>/?native=1` is generated by xbind,
  not a file: the same `<head>` injection as the tile's page (import map,
  identity, frame token, sandbox, interfaces, `xbin-client.js` — even under
  `inject: false`, since there are no tile bytes to keep), plus `<meta
  name="xbin-native" content="1">` and one module script that imports
  `/vendor/xb-native.js` and then your entry, relative to the tile directory
  — so the entry imports the same `./model.js` your `index.html` does, and
  `window.xbin` is all there. It is authorized, sandboxed and headed exactly
  like the tile's `index.html`, and carries a frame token under the same
  rule (never for another tile fetching it); a tile with no usable entry
  gets a 404 that says why. `&preview=1` adds `<meta
  name="xbin-native-preview" content="1">` and loads the preview host
  (`/vendor/xb/preview-host.js`) before the entry, for drawing in a
  browser. A tile with a card entry (`"mobile": {"screen"}`) gets it as
  `boot()`'s second argument, `{"screen": "./native/card.js"}` — a runtime
  the app opened for a card boots that first and the full entry when the
  tile is opened; a tile without one gets the same document as before, byte
  for byte. Every answer names the tile's current pack in an
  `X-XBin-Native-Pack` header.
- **Packs** (D349). `GET /c/<tile>/?native=pack` answers the files the
  runtime document loads — the entry, the card entry, everything they import
  inside the tile, `mobile.files`, and the `/vendor/` modules — each named by
  the SHA-256 of its bytes, so the app keeps them by hash and fetches only
  what changed; `?h=<sha256>` on any of those URLs is answered immutable when
  the bytes match and `409` otherwise. Nothing is bundled or rewritten: your
  files are served as they are. Computed when asked for, from the files the
  entries reach — never by walking the tile. [native.md
  §Packs](/docs/native.md) has the rules and the limits.
- **The workspace switch** (D101). An admin can turn native UIs off for the whole
  workspace — the admin console's *workspace → xbin app* tab, or `PUT
  /api/xbin/native-runtime {"enabled": false}`. `whoami` then says `native:
  {runtime: 0, disabled: true}`, the app opens every tile as its web page,
  and `?native=1` answers `410` with the reason; `&preview=1` (and so `bx
  native tree` / `bx preview --native` / `bx lint --native`) keeps working,
  so you can fix what the switch is covering for. Open apps are told by the
  `native` event and switch at once: a tile open natively turns into its
  web page where it is (and back when the switch goes on again).
- **Entry paths** are `.js`/`.mjs` modules inside the tile; each segment uses
  letters, digits and `. _ ~ + @ -`, with no `..` or hidden (`.name`)
  segments. A declared entry that is invalid or missing means no native UI.
- **Live reload.** Editing the entry reloads the tile (the usual `reload`
  event — web frames and native views alike) **without restarting its
  backend**, since no backend reads it. The exception is the undeclared
  `native.js` convention under a `node` backend, or a `go` backend built
  from the tile root (`"entry": "."`), which could import or embed the file:
  those keep restarting on every edit, as before. Declare `"native":
  "./native.js"` to opt out of the restart. The card entry (`"mobile":
  {"screen"}`) is always declared, so editing it never restarts the backend
  either. Any other file, including modules the entries share with
  `index.html` and the files `mobile.files` names, restarts the backend as
  always: nothing proves a backend doesn't read them.
- **The changed signal** (D349). A tile's backend calls `POST
  /api/xbin/tile-changed {keys?}` (Go: `xbin.TileChanged(ctx, keys...)`)
  after a write that changes what it shows; xbind tells the people who can
  read the tile with a `tile-changed` event, so the app refreshes the tile's
  cards and views on a real change instead of polling. Answer reads with
  ETags (`xbin.JSONETag`) and a refresh costs a 304. [native.md §The
  changed signal](/docs/native.md).
- **Checking it.** `bx native tree <tile>` prints what the entry renders,
  `bx preview --native <tile> --out shot.png` draws it with the reference
  renderer, and `bx lint --native` checks every native tile and reports the
  workspace's native coverage ([bx.md §Native UIs](/docs/bx.md)).

## Dialogs & windows

A tile is an iframe, so any modal or window it renders itself is **clipped to
its card**. To float over the whole workspace, a tile asks the **shell** to
spawn it. Two APIs on the in-frame `xbin` global (see [sdk.md](/docs/sdk.md)):
(The shell's own context menus are `<bx-menu>`, served at
`/vendor/bx-menu.js` — shell chrome with action closures, not a tile API;
tiles keep using the two calls below. Which `/vendor/` modules *are* for
tiles — `bx-kit`, `bx-dialog`, `bx-multiselect`, `bx-netrules`, `bx-allow`,
`bx-code`, `events-socket`, `theme.css` — is listed in
[frontend-kit.md](/docs/frontend-kit.md). Right-clicking selected text in a
tile carries the text to the shell, whose tile menu leads with **Copy**;
inputs and editable text keep the native menu.)

- **`xbin.dialog(spec) → Promise<{button, values}>`** — a modal the shell
  renders from a plain-data `spec` (`title`, `message`, `error`, `fields`,
  `buttons`; `error` shows as a red alert box — re-open the dialog with it
  set to say why a submit failed).
  It is **data-only**: strings are shown as text, never HTML, so a tile can't
  inject markup or script into workspace chrome. Resolves with the clicked
  button's `value` (`null` when dismissed via Escape / backdrop / Cancel) and
  the field `values`. Good for confirm / prompt / a few inputs. Falls back to
  an in-frame `<bx-dialog>` when the tile isn't inside the shell.
- **`xbin.ready()`** (D234) — "I have drawn". A page that fetches before
  it has anything to show can say when it does, and whatever is waiting
  for the tile stops waiting at once — today xbind's
  [preview browser](/docs/protocol/preview.md), which otherwise takes the
  picture when the network has gone quiet. A tile that will call it says
  so up front, `<meta name="xbin-ready" content="manual">` in its `<head>`,
  and is then waited for (about ten seconds at most) even while the network
  is quiet — for a page that draws from a timer, a worker or a socket.
  Calling it without the meta, twice, or never is harmless; the mark is
  `data-xbin-ready` on `<html>` (`pending` → `1`), and the shell's frame is
  told (`xbin:ready`).
- **`xbin.meta({title, icon, badge})`** (D194) — what the shell shows for
  your tile while this page is open: a title in place of its name (e.g. the
  open document's, "Inbox (3)"), an icon from the workspace's set, a badge
  (a count or a short word: at most 8 characters). Only the given fields
  change; `null` clears one. The shell shows them in the window's title bar
  and the sidebar, always beside the tile's path (the icon where the tile
  has no picture: a tile's own picture stands in its place, §Tile icon); they are this viewer's,
  for this window, and stored nowhere — the manifest's `title` and `icon`
  are what everyone sees otherwise. Opened full page, the title becomes the
  document's. The xbin app shows them too.
- **`xbin.window(spec) → { id, close(), closed }`** — a floating, draggable
  window whose body is a real tile frame. By default it frames a **sub-path of
  the calling component** (`spec.path`, e.g. `"compose"` → `/c/<self>/compose/`),
  so the window runs *your own* UI and, being an ordinary tile document, has its
  own `xbin` client and talks to your backend with the usual `xbin.fetch`
  ([auth.md](/docs/auth.md) — it's the same component identity). `spec.src`
  frames a full component path instead, subject to the same tile-access RBAC as
  any `<bx-frame>`. The window and the card are separate documents (no shared JS
  memory); coordinate through the shared backend / bus / kv. `closed` resolves
  when the window closes. `spec.hash` opens the page at that fragment (its
  `location.hash`; D355: the agent template opens its context debugger with
  `{src: xbin.self, hash: 'debug&trace=<run>'}` — its own page, its own
  identity). Note that a sub-path directory holding its own `index.html` is a
  component of its own (`apps/x/compose`): its document's `xbin.fetch` to
  `/api/apps/x/…` is a call to another component, refused until granted —
  a window that must act as the tile frames the tile itself (`spec.src`) with
  a `hash` its page reads.

- **`xbin.copy({text, html}) → Promise<boolean>`** — copy to the person's
  clipboard (D199): `text` is the plain flavour, `html` (optional) the rich
  one an editor pastes — lists, tables and emphasis survive. Without `html`
  the text goes alone, as text/plain, and nothing is made from it: a rich
  editor pastes it as it is (markdown stays markdown — the chat kit's Copy as
  Markdown, [frontend-kit.md](/docs/frontend-kit.md)). A tile frame
  has no clipboard of its own, so the page embedding it writes it, within
  the click that asked (call it from a click), and rebuilds your HTML from
  an allowlist first (paragraphs, emphasis, code, lists, tables, headings,
  quotes, http(s)/mailto links; no classes, styles or other attributes).
  Resolves `true` when it took, `false` when it didn't — or after 3 s on a
  page that doesn't answer (an older xbind, the app): then fall back to
  `document.execCommand('copy')` with a `copy` listener that sets both
  flavours, or ask the person to select and press Ctrl+C. A person's own
  Ctrl+C in your document is the browser's copy: listen for `copy` and set
  `text/html` and `text/plain` on `e.clipboardData` to shape it. A right-click
  with a selection already leads the shell's tile menu with Copy, and that
  Copy now writes the selection's HTML too.

- **`xbin.openSession({tile, session}) → Promise<boolean>`** — show one of
  the person's sessions (a terminal or an agent session, by its id from
  `GET /api/xbin/term/sessions` or `/agent/history`) in its tile's terminal
  window (D229): the tab of a live one, the transcript of one that ended.
  `tile` defaults to your own. The shell finds the tile on the person's
  screens or opens it, brings it to the front and opens its window on the
  session; your page stays where it is. Resolves `true` when the workspace
  took the request, `false` when it couldn't — the viewer doesn't list the
  tile, the page isn't in a workspace shell (the app, a bare tab), or
  nothing answered in 3 s. Call it from a click: a shell from before D229
  is given a link to the tile instead, and the frame follows a link only on
  the click that asked. The window lists the viewer's own sessions, so the
  request reveals and grants nothing: a session that isn't theirs simply
  isn't found.

- **`xbin.openDocs('/docs/<page>.md#<anchor>')`** — open a page of xbin's
  documentation in a tab of its own (D414): what a tip's **Learn more** does
  from a tile, whose frame opens no tabs. From a click only, and for pages
  under `/docs/` only, so it needs no grant. It isn't there on an older
  xbind nor in the xbin app: `if (xbin.openDocs) tipDocs(xbin.openDocs)`
  ([frontend-kit.md](/docs/frontend-kit.md) §Tips, gauges, a model's name).

**Permissions & trust.** Spawning UI is a tile affordance, not a privileged
capability — no grant is required — but four things bound it:

- **Verified origin**: the sender iframe *is* the identity, so a request is
  always attributed to the calling component; a tile can't spawn on another's
  behalf. Every **dialog shows its originating component**, so a tile can't
  pass its modal off as system/owner chrome (anti-phishing).
- **Data-only dialogs**: the shell renders from a plain spec (text, never
  HTML) — no markup/script from a tile runs in workspace chrome.
- **Windows are sandboxed sub-frames**, not tile markup in the top page. A
  sub-path is traversal-stripped; `spec.src` to another component runs the
  normal **frame-token / `CanUseTile`** check (§auth), so it grants nothing
  beyond embedding a `<bx-frame>` the tile could already place itself.
- **Rate-bounded**: one dialog and a handful of windows per tile at a time, so
  a misbehaving tile can't carpet-bomb modals or windows.

What is deliberately *impossible*: `xbin.window({html})` (tile HTML in the top
page = privilege escalation), spoofing another component's identity, and
framing a component the user may not use.

**In the xbin app** (iOS) a tile page is a top-level WebView rather than a
frame, and the app stands in for the shell: `xbin.dialog` opens a native
sheet from the same data spec (attributed to the tile, one at a time) and
`xbin.window` pushes a screen framing the same sub-path or component, with the
same traversal stripping and caps. Nothing changes in tile code; a tile page
without the app keeps the in-frame fallbacks above.

## Show Pretty: a prompt or a JSON value laid out for reading (D364)

A system prompt or a tool's description inside a raw request is one JSON
string with `\n` escapes. Every block that shows a prompt, a tool's
description or raw JSON — the debugger's (§Diagnose context), the Agent
tab's tool cards and approval sheets, the workspace agent's MCP server
Test, the agent template's prompts — has a **Show Pretty** button: a
pop-up with the same value laid out. Objects are key and value rows, nested
ones collapsible; arrays numbered items; a string that is long or has line
breaks is rendered markdown, a short one inline; a string that is itself
JSON (a tool call's arguments, most tool results) is laid out in place and
marked **JSON in a string**; escapes never show. A request reads without
special knowledge: each message under its role with its content blocks and
tool calls, each tool as its name, its description and its parameters as a
table (name, type, required, description), a response's choices; a system
prompt alone is its markdown. **Pretty / Raw** switch views, **Copy** copies
the raw text, Esc or Close shut it and the focus goes back to the button.
Big values open fast: below the root's own sections a block opens by itself
only while it is small (16 KB) and while what the open drew stays under
64 KB; the rest start closed and draw when opened, 100 items at a time.
The text is untrusted: markdown goes only through the hardened renderer
(`/vendor/chat/md.js`) — raw HTML shown as text, images as their text (the
pop-up fetches nothing), links on safe schemes in a new tab. A tile's own
page can open it too ([frontend-kit.md](/docs/frontend-kit.md) §Show Pretty).

A tool call whose arguments and answer are small together (at most 4 KB and
16 lines) needs no pop-up (D399): its opened card shows them laid out, with
**Raw** in the button's place. The text of a file read or a search is never
laid out or taken for markdown: it is shown as it is.

## Diagnose context: what opens the context debugger (D355)

Every agent UI opens the same debugger kit ([protocol/trace.md](/docs/protocol/trace.md),
[frontend-kit.md](/docs/frontend-kit.md) `/vendor/trace/…`); the menu item
reads **Diagnose context** everywhere, and **Ctrl/⌘+Shift+D** in an agent
view opens it on the conversation in view.

- **A tile's window** (xbind's chrome, `web/agent-trace.js`): every Agent
  tab — xbin Agent's and any coding agent's, live, ended or a past
  session's transcript — has **Diagnose** at the end of its status row
  (above the message box: where the session's state, model, sign-in and
  usage are; a button, so Tab reaches it), as an agent template's
  conversation bar does. A right-click
  on a tab — or the keyboard's menu key, Shift+F10 — opens its menu in the
  window's `<bx-menu>`: Rename…, **Diagnose context** (an agent session's,
  live or past; a shell has none), End session (a live one, as its ×) or
  Close. Recent sessions' rows in the launcher carry a Diagnose button and
  a right-click menu (Open the transcript, Resume, Diagnose context); a
  scheduled job's run rows a Diagnose context link; the Agent tab's chat
  the kit's Diagnose on a sub-agent's card and Inspect request / Why? on
  the agent's messages (chat kit revision 8, `ChatCtx.diagnose`). It opens
  `/vendor/trace/open.js`'s overlay over the page — its grey layout at once,
  Esc and × close it, the focus goes back to the tab — on the session's
  trace routes, or, where xbind serves none (a coding agent on its own
  sign-in), its event log, said as "As xbind saw it over ACP". **Open in a
  new tab** is `/xbin/trace#s=<session>&…` ([protocol/core.md](/docs/protocol/core.md)).
  Only the person's own sessions are listed there, who are exactly who may
  read a session's trace.
- **An agent template instance** opens its own page in debug mode
  (`#debug&trace=<run>&…`) as a window of its own (`xbin.window`): see the
  template's API.md §Diagnose context.
- **The workspace agent**: its page asks its dock (`xbin:agent-trace {run |
  session, at?, view?}`, which only shows; [protocol/delegation.md](/docs/protocol/delegation.md)
  §The chrome); the dock's ⋯ has Diagnose context for the conversation the
  page says is on screen (`xbin:agent-waits`'s `run`), and frames the
  agent's own page in debug mode over the window; a tile agent's card opens
  xbind's own debugger on that session.
- **The iOS app** (where `GET /whoami` lists `trace/1`): a tile agent
  session's tab menu in a tile's sessions screen (a past session's too, and
  a recent session's row in the launcher), the agent screen's ⋯ and an agent
  message's **Why?** open it on that session; the workspace agent's ⋯
  on the conversation its native view says is on screen (the view's
  `xbin:agent-waits` `run`, [native.md](/docs/native.md) §The agent
  bridge); an agent template's conversation rows carry it in their actions
  (its own `native/debug.js`). The debugger is the web's, full screen in a
  web view of the app's, signed in — xbind's `/xbin/trace#s=…` by a web
  ticket, a conversation's own page in debug mode as a page of its tile —
  with the app's **Done** (Esc on a keyboard) over it. On an iPhone a tile
  agent session's entry opens a compact native sheet first — the truth of
  what xbind holds, the totals, the context per call with its compactions,
  the findings where the source serves them (else a line to the full
  debugger, where the detectors run), the newest overview's phases, and
  Why? (an analysis where the source serves one: its offer's first model
  and budget said before it starts, its progress with Stop, then each
  claim with its citations quoted and marked verified, moved or not
  supported, and the ones the host rejected; where it can't be asked — the
  head's `caps.analyse` false, a session whose requests were not kept — it
  says so in the refusal's own words) — and **Open the full debugger** one
  tap further. An agent message of an agent template's conversation (the
  workspace agent's, an instance's) carries **Why?** in its ⋯: the
  template's own native screen (`native/why.js`) asks its instance's
  analyst the same way.

## The settings window (shell chrome, D341)

A person's settings are one window, `<bx-settings>`: xbind's own chrome,
served at `/vendor/bx-settings.js`, so every workspace gets it with xbind.
A shell hooks it — the scaffold's `shell/shell-settings.js` opens it from
**Settings** in the menu of the top bar's last button (with Docs and Sign out,
D436) and hands it the shell's own sections —
and `/xbin/settings` shows it as a page, with xbind's sections alone, for
any shell ([protocol/core.md](/docs/protocol/core.md); `#<section>` opens
one: `/xbin/settings#sign-ins`). It is shell-only: it works where the
person's own session is (the shell, an `/xbin/…` page), never in a tile's
frame. What older shells and older xbinds see: [compat.md](/docs/compat.md)
§The settings window.

The frame is a centred window over a scrim, `min(1120px, 100vw − 48px)` by
`min(780px, 100vh − 48px)` (under 720 px wide the whole page: the sections
first, then one with **Back**): a header with **Settings**, a filter and
Close; the navigation, two groups — **You** and, for a workspace admin,
**Workspace** — whose items may carry a count chip and the needs-you mark
(`.bx-needs-you`); and the section shown: its title, one line of what it
is, and its element. The filter narrows every section's **rows** — a row is
an element with class `bxs-row` (or the attribute `data-bxs-row`), in the
section's light DOM or its open shadow roots — to those whose words hold
every word typed; a section none of whose rows does is shown whole when its
own title, line or `terms` do, and otherwise hidden and dimmed in the
navigation. A row a section draws while the filter is on (its data read
late) is filtered as it is drawn — before any frame paints it, and before
any script reads it. Esc closes the window, after it has taken back what was typed
and not yet saved (the filter's text, a field's); the arrow keys, Home and
End move in the navigation; Tab stays inside; focus goes back to what had
it. The last section shown is remembered per browser
(`localStorage['xbin-settings-section']`).

```js
import '/vendor/bx-settings.js';
html`<bx-settings ?open=${open} .me=${whoami} .hostSections=${mine}
  @bx-settings-close=${() => { open = false; }}></bx-settings>`;
el.show('devices');            // that section, the filter cleared
```

| | |
|---|---|
| `open` | shown (Close, Esc and the scrim clear it and fire `bx-settings-close`) |
| `page` | the page variant: always shown, no scrim, no Close; a link back to the workspace |
| `section` | the section shown (the person's own choice once the window is up) |
| `hostSections` | the host's own sections, below |
| `me` | `GET /api/xbin/whoami`, when the host has it (read otherwise): `admin` lists the Workspace group |
| `show(id)`, `close()`, `whenReady()`, `testApi()` | methods (`whenReady`: settles once xbind's own sections are known and drawn); events `bx-settings-close`, `bx-settings-section {id}` (bubbling, composed) |

A host that zooms the subtree the window is in sets `--bxs-zoom` (the
shell does, for its font size) so the window still fits the viewport.

**Adding a section.** xbind's own sections are one line each in
`web/settings-registry.js` (`SECTIONS`), each loaded only when first shown:

```js
{ id: 'coding-agents', group: 'you', order: 40, title: 'Coding agents',
  about: 'Which coding agents you are offered, and how each starts.',
  load: () => import('/vendor/harness-prefs.js').then(() => document.createElement('bx-harness-prefs')) },
```

| Field | |
|---|---|
| `id` | the section's id: the remembered section, the page's fragment, `openSettings(id)` |
| `group` | `you` (the person's own) or `workspace` (listed for workspace admins only) |
| `order` | its place in its group, in one list with the host's (the shell's: appearance 10, account 20, devices 30, notifications 70, this screen 80; xbind's: coding agents 40, sign-ins 50, workspace agent 60, notifications 70; in Workspace, coding agents 50, admin console 90) |
| `title`, `about` | the navigation's name; the one line under the section's title, what is in it |
| `admin` | `true`: workspace admins only |
| `terms` | more words the filter shows the section by, for rows it can't see |
| `joins` | `true`: a host section with the same id is shown inside this one, under xbind's rows (its count chip too, when this one has none; the needs-you mark when either has it) |
| `when(ctx)` | listed at all (a boolean, or a promise of one); `ctx` is `{me, page}` |
| `badge(ctx)` | `{count, needs, note}` or `null` (or a promise): the item's count chip, `needs` its needs-you mark, `note` the chip's words |
| `load(ctx)` | a promise of the section's element, created once a window; import its module here, never at the top |

A **host section** is `{id, group, order, title, about, el, count?, needs?,
note?}` in `hostSections`: an element the host built and keeps current
(the shell draws each with lit into a `<div>` of its own, again on every
render while the window is open). A host section and one of xbind's with
the same id: the host's is shown — unless xbind's `joins` it, when the two
are one section, xbind's element first and the host's under it (the
filter searches both). Notifications is one: xbind's sources and quiet
hours, then the shell's row of dismissed prompts.

**What a section element gets.** It is put under the section's title,
inside the window's shadow root, so markup in its **light DOM** wears the
window's classes as it is; an element with a **shadow root** of its own
puts `settingsCssText` (`/vendor/settings-css.js`, plain text:
`unsafeCSS(settingsCssText)`) in its styles. Its `settings` property is set
to `{me, page, close(), show(id), rebadge(id)}` — the window, for a row that
closes it or opens another section, or that changed what a section's
`badge` says (`rebadge`: asked again; Notifications' Turn on does). A row the filter hides gets `data-bxs-hide`,
which the classes hide (`[data-bxs-hide] { display: none !important }`; a
shadow root that doesn't take `settingsCssText` carries that rule itself).
The classes, [design.md](/docs/design.md) §Settings rows:

| Class | |
|---|---|
| `bxs-rows` | the section's grid: two columns, the controls' starting at one edge for every row (at least 360 px, wider only for a wider control) |
| `bxs-row` (`bxs-start`: aligned at the top, for a tall control) | one setting: `bxs-label` (`bxs-name` and `bxs-about`, the line saying what it does; `bxs-about warn`: a line that is a warning, its `warning` glyph first) then `bxs-ctl` (`col`: its controls in a column) |
| `bxs-block` | something that needs both columns: a table, a long form |
| `bxs-group`, `bxs-note`, `bxs-msg ok\|bad` | a sub-heading; a muted line; a result's line with its glyph |
| `bxs-seg` | a segmented control: buttons, the chosen one `aria-pressed="true"` |
| `bxs-switch` | a switch: `<label class="bxs-switch"><input type="checkbox" role="switch"><span class="bxs-track"></span>Name</label>` — a real checkbox, square |
| `bxs-check`, `bxs-field`, `bxs-step`, `bxs-value`, `bxs-chip`, `bxs-btn` | a checkbox with its words; a 280 px field; a stepper's square button; a number beside it; a small bordered chip; a link drawn as a button |
| `bxs-table` | a table with aligned columns: the header's 2 px rule, hairlines between rows, `td.act` for a row's actions |

xbind's own sections today: **Coding agents** (`<bx-harness-prefs>`,
below), **Sign-ins** (`<bx-agent-signin view="manage"
bare>`), **Workspace agent** (`<bx-agent-prefs layout="settings">`, for a
person who has one — the dock keeps its own Preferences), **Notifications**
(`<bx-inbox-prefs>`, below §The notification inbox; with the shell's own
rows) and, for admins,
**Coding agents** of the workspace (`<bx-harness-admin>`, below) and
**Admin console** (one row that opens `tiles/admin` on the person's screen
through the shell's `bx-open-tile`, or its link `/?tile=tiles/admin`
anywhere else).

**Asking for a section.** xbind's chrome that leads to a setting (a
launcher's "Coding agents settings") dispatches the cancelable window
event `bx-open-settings` `{section}`; a shell takes it — it cancels the
event and opens the window on that section (the scaffold's
`shell/shell-settings.js` does) — and when nothing takes it the chrome opens
`/xbin/settings#<section>` in a new tab.

### The Coding agents sections (D340)

Both are xbind's, in the window's shadow root, and draw a table a section
(each coding agent a line at desktop widths, a `<tbody data-bxs-row>` of
its own, which the filter shows or hides whole; under 640 px of the
section each line becomes a small labelled block). What needs a sentence
— a failure's reason, a registry that couldn't be read, a refusal — is a
line under its row.

```js
html`<bx-harness-admin></bx-harness-admin>`        // in xbin's own documents: the page's fetch and /ws/events
html`<bx-harness-admin .fetcher=${(u, o) => xbin.fetch(u, o)}
  .events=${(cb) => xbin.events.on(cb)} poll="2000"></bx-harness-admin>`   // a tile (the admin console's tab)
html`<bx-harness-prefs></bx-harness-prefs>`         // xbin's own documents only
```

| `<bx-harness-admin>` | Workspace → Coding agents (workspace admins; [harnesses.md](/docs/harnesses.md)) |
|---|---|
| `fetcher` | `(url, init) → Response`; default the page's `fetch` with its cookie |
| `events` | `(cb) → off`, the event stream; default `/vendor/events-socket.js`. It reads the view again on `harnesses`, `workspace-settings` and `agents` |
| `poll` | ms: read again this often while an install or a check runs, for a page whose socket doesn't get the `harnesses` event (a tile's); 0 (default) never. It never polls while nothing runs |
| `testApi()` | `view`, `error`, `message`, `rows()` (each coding agent's `state`, `inUse`, `latest`, `notes`), `open(id)`, `reload()` |

| `<bx-harness-prefs>` | You → Coding agents (a person in their own session) |
|---|---|
| reads | `GET /api/xbin/agent/providers`, `/agent/prefs`, `/agent/signins`, `/agents/policy` |
| writes | `PUT /agent/prefs` (`harness`, `harnesses.<id>.{hidden, mode, model, credentials, options}`), the sign-in routes; after each write it refreshes the page's preferences store (`/vendor/agent-prefs.js`) and fires the window event `bx-agent-prefs` `{prefs}`, on which the page's launchers draw again |
| `testApi()` | `rows()` (each coding agent's `hidden`, `isDefault`, `off`, `version`, `signin`), `prefs`, `message`, `open(id)`, `reload()` |

## The sidebar (shell chrome, D405)

Sections, as an IDE has them. A switcher at the top, an icon and a word
each, shows one at a time; under it the filter, and the shown section's own
buttons.

- **Tiles**: every tile the person can use.
- **Screens**: their screens and their organisations', whether or not they
  are open as a tab.
- **Mobile screens**: the xbin app's, theirs and their organisations' (below).
- **System**, at the foot, for an admin: one line (processor, memory; a sealed vault
  instead, in the danger colour) that unfolds to the machine, the services,
  the vault and xbind's build.

**Split view.** Drag a section's tab into the list, or pick Split view in
its menu, and it is a pane of its own under the others: a header that stays
in view, a fold, its own scroll, and an edge that drags its height. Its
header dragged to the tabs, or the arrow on it, puts it back. One section
always stays in the switcher. Each view comes back scrolled where it was
left.

The first three are trees: the person's own folders, then a group for each
owner — **Mine**, each organisation, **Workspace** — with its shared,
curated folders in Tiles (D55). **A–Z** in a header turns that section into
one alphabetical list of everything in it, filed or not, each row saying
whose it is. A folder or a group is a **bracket**: a line around what it
holds, with its name set into it. A click on the name folds it to the line
alone; the line lights up while the pointer is on anything inside. The filter looks in all three at once, by a tile's name and path or a
screen's name, and opens what is folded; Escape or a tab ends it. The person's folders are one list
for the three sections: a folder holds tiles, screens and mobile screens
(drag a row, or a tab, onto it) and shows in every section it holds
something of. A header's `+` makes a new one; its `⋯` has New folder, the
shared folders to edit, Show switched-off tiles, and a mobile screen from a
web one. The tab shown, the panes, folds, A–Z and heights are kept with the
person's layout. Dragged narrow (140 px at the least), the tabs keep their
icons and drop their words, and the section's buttons go under the filter.

A row has one look: open (a window on the screen shown, a tab) is strong
with a rule, in front is the selection, the rest a step quieter; then its marks,
then `⋯`, which is also the right click and the long press. **Closing a tab
never loses a screen**: it stays in Screens, and a click opens it as it was;
**Delete…** in its menu is what removes it. (A new screen nobody named or
put anything on goes with its tab.) The keyboard: one Tab stop a section,
the arrow keys walk its rows, right and left unfold and fold, Enter opens,
Shift + F10 is the menu.

## Tab groups (shell chrome, D434)

Several tabs as one, under a name. **Drag a tab onto another**, its middle
three quarters: that one lights up, and letting go asks for the group's name
(empty: a free one, `Group 1`). Over the outer eighths, or between two tabs, a
drag **reorders**: the tabs move apart to the order the drop makes, before it is
made. Both are in a tab's menu too, under *Tab group*.

A group is one tab with a glyph of its own, a stack. A click unfolds it to its
tabs, one line under them all, and shows the one of them shown last; another
folds it, and while the screen shown is in it the folded tab names that one. A
tab dropped on it, or on one of its tabs, joins; dragged past its ends, it
leaves. The group's own tab moves the whole of it. Its menu goes to any of its
screens and has Rename…, Icon…, Add to the sidebar, Ungroup (the tabs stay)
and Close (the screens stay, D405; the group comes back with them). A group
holds web, mobile and organisations' screens alike, and is the person's own: an
organisation's screen is in a group for whoever put it there.

**Pinned tabs** (D436). *Pin* in a tab's menu, or a group's: it is its icon
alone, first in the bar, with its name on hover. It has no ×, a middle click
doesn't close it, and dragging keeps it among the pinned; Close is in its menu,
and it comes back pinned. A screen without an icon of its own shows the first
letter of its name. A tab pinned leaves its group; a pinned group unfolds in
place.

**In the sidebar.** Drag the group's tab there, or pick Add to the sidebar: it
is a bracket around its screens in Screens (its mobile ones in Mobile), which
are then listed there and not under Mine. It goes into a folder like any row. A
screen dropped on it joins, one dragged out leaves, in the tabs as well. Its
button opens whatever of it is closed. A screen or a group dragged from the
sidebar into the tabs opens where it is let go.

**Icons.** *Icon…* in the menu of a tab, a group, a mobile screen or a folder
opens the emoji picker ([frontend-kit.md](/docs/frontend-kit.md)); what is picked
stands before the name in the tabs and the sidebar.

## Tiles pinned in the top bar (shell chrome, D437)

A few tiles always at hand: each an icon in the top bar, right of the tabs, its
name in the tooltip. **Pin** one by dragging it onto the bar, its row from the
sidebar or its window by the title bar (in every layout, floating windows too:
let go there, the window is back where it was), or with **Pin to the top bar**
in the tile's menu. The pins move apart to show where it lands, and are put in
another order by dragging them. A pin's right click (held, on a phone) is the
tile's menu, with **Unpin from the top bar**.

**A click opens the tile in a window over whatever tab is shown**, a mobile
screen's editor too. The window is on no screen and in no layout, and stays
while the tabs change. Another click hides it with its page kept, so it comes
back as it was (a window that is covered comes to the front instead); **✕**
closes it, page and all. Several can be open, the one pressed last in front, over
the tab's floating windows and terminals too until one of those is pressed. It
moves by its title bar, resizes at its corner and maximizes over the canvas;
where it was put, and how large, is remembered for each tile. Its `⋯` has Open on
this screen, Reload and Unpin. The page is the tile's as in any window, with the
person's rights: a `<bx-frame no-edit>`, without a terminal of its own.

A tile's warning or error is a square on its pin, a decision waiting on it a
key, both in words in the tooltip. A tile that is switched off, deleted or no
longer shared with the person has no pin; its place is kept. When there isn't
room for all of them the pins scroll sideways. On a phone a pin's window is the
page under the top bar, one at a time.

## The mobile screen editor (shell chrome, D348)

The xbin app's screens are **mobile screens**, built on the web
([native.md](/docs/native.md) §Mobile screens has the grid and the card;
[protocol/workspace.md](/docs/protocol/workspace.md) §Mobile screens the
data and the writer's rules). Their editor is one element,
`<bx-mobile-screen>`: xbind's own chrome, served at
`/vendor/bx-mobile-screen.js`, in two places —

- **the shell**: the sidebar's **Mobile** tab (§The sidebar)
  lists the person's mobile screens and their organisations', each with its
  emoji (else the phone glyph). A click opens one as a tab among the screens'
  (D405), the editor in place of the canvas; closing the tab leaves the
  screen in the sidebar. `+` makes one, and a tile's row clicked while the
  editor shows adds its card. A web screen's Layout menu (its tab's menu,
  the canvas menu) has **Mobile copy**: a new mobile screen with that
  screen's tiles in reading order — kinds never convert, the web screen
  stays as it is. A screen's tab menu has **Icon…** for web screens too
  (§Tab groups). The mobile
  screen in front is in the page's URL as `?mobile=<id>`, a history entry
  of its own, so Back walks the tabs. A shell on an xbind without the editor
  lists the screens and says so when one is opened.
- **`/xbin/mobile#<id>`**, xbind's page
  ([protocol/core.md](/docs/protocol/core.md)): the person's mobile screens
  and their organisations' in a list (a menu under 720 px), New screen,
  From a web screen, and the editor — for any shell, an old one included,
  and the link the app's "Edit on the web" opens. It loads nothing of the
  shell.

What it draws: the bar — the screen's emoji (a button that opens the emoji
picker, [frontend-kit.md](/docs/frontend-kit.md); a save that is refused is
said in the bar) and name, the width (**Phone**, 390 pt, 4
columns; **iPad**, 820 pt, 8; remembered per browser), **Add tiles**,
**Delete** (it asks first); an org screen's strip — who shared it and
**Edit layout**, or the draft's **Discard** and **Save and update for
everyone** (D55; a newer revision offers **Reload theirs** and **Overwrite
with mine**); the device — the app's grid, its column guides, each card the
app's title bar over its body; and the inspector beside it — the selected
card (what its body is, its size with steppers within the tile's range,
"Height follows its content", its place, Open the tile, Remove) or the
screen (its grid's measures, Share with an organisation, the keys).

**The tile behind a card** (D407). The selected card has its tile's
controls over its title bar — **Terminal**, **Source**, **Reload the card**
and, where the host has one, the tile's own menu — and the inspector has
them in words. Terminal and Source (and the menu's panels) open the tile's
own window **docked beside the phone**: the same terminals, coding agents,
files, changes and logs as on a web screen, with the same rights, so a
person changes a widget with an agent and watches its card, which reloads
at each save. Its edge drags (the width is this browser's); it stays on its
tile while another card is selected, and closes with its ✕, its sessions
running on. In a narrow window it covers the editor, and the inspector goes
under the phone wherever there is no room beside it.

A **live card** — a tile with native code — is the tile's own runtime
document in a sandboxed frame,
`/c/<tile>/?native=1&preview=1&card=<span>x<rows>&width=<pt>`, framed as
`<bx-frame>` frames the tile (frame-info.js: its sandbox tokens, a
bootstrap frame token minted with the person's session, or its own origin
under `--tile-assets=origins`; never chrome): it runs with the person's
access and takes taps. It shows "Loading its card…" until the frame says
it drew (`xbn:card`, [native.md](/docs/native.md) §Checking it), and the
default card when it draws none or fails. A tile without native code is
the default card. A save of the tile's code reloads its card. The cards
keep one DOM order whatever their order on the screen, so a move never
reloads a frame.

**Tiles switched off or gone (D351).** A card whose tile is switched off
after it was placed (disabled or hidden) keeps its place and size and is
a static card in the editor's own look — never a frame of the tile:
"Switched off (disabled): an admin enables it again in the admin console.
Its terminals and agent sessions keep working." Enabling the tile brings
the live card back where it was. A card whose tile is no longer a
component (deleted, or not readable by this person) is drawn the same
way: "No longer in this workspace, or not shared with you", or, where the
host holds the tile's deleted record (`data.deleted`, `GET /tiles/deleted`:
workspace admins and the tile's recorded managers), "No longer in this
workspace: deleted on <date>; it can be restored until <date>". Both move
and go like any card; Open the tile is off for them. No picker offers a
switched-off tile, and adding one (a sidebar row behind *Show switched-off tiles*, an
older shell's picker) adds no card and says why in the bar.

Gestures and keys: drag a card by its title bar to move it (the others
reflow; the place it lands is outlined; Escape cancels), its corner to
resize it (it snaps to columns and rows within the tile's range; a chip
says the size), its corner button to remove it. On a focused card: the
arrow keys move the focus, **Alt + arrows** move the card earlier or
later, **Shift + Left/Right** narrower or wider, **Shift + Up/Down**
shorter or taller, **Delete** removes it and **Ctrl + Z** (or the bar's
Undo) puts it back. Every action has a button too.

```js
html`<bx-mobile-screen .data=${{ screen, kind: 'personal', components, status }} .ops=${{ edit, meta, remove }}></bx-mobile-screen>`
```

| Property | |
|---|---|
| `data` | `screen` (as shown: an org screen with its draft applied), `kind` (`personal` \| `org`), `org` (`{org, rev, updatedBy, updatedAt, canEdit, canMeta, draft, newer}`), `components` (`GET /components`), `status`, `building`, `prompts`, `adminOrgs`, `recent`, `whoLabel(id)`, `deleted` (`GET /tiles/deleted`'s records, optional: a gone card's dates) |
| `ops` | `edit(fn)` (fn(screen) → screen), `meta({name?, icon?})`, `remove()`, `enterDraft()`, `discardDraft()`, `publish(force)`, `copy()`, `share(org)` — each → `{ok, message?}`; `pickTile(anchor, onScreen)` → a path (the host's picker; without it the element's own), `openTile(path)` |
| `width` | `phone` \| `ipad` |
| methods | `addTile(path)`, `reload(path)`, `testApi()` (`cards` — order, size, place, `state` (`off` \| `gone` for a switched-off or missing tile, with `words` and `deleted`) — `selected`, `select(path)`, `card(path)`, `frame(path)`, `width`, `setWidth`, `scale`) |

The element holds no layout: each host keeps the writer's rules
(`/vendor/mobile-screens.js`; the page's store is `/vendor/mobile-store.js`,
the shell's `shell/shell-mobile.js`).

## The notification inbox (shell chrome, D347)

What a person is sent — a tile's `xbin.NotifyUser`
([sdk.md](/docs/sdk.md) §Notifying a person), xbind's own notices about
their agent sessions, scheduled jobs and partitions, their workspace
agent's requests — is a row of their **inbox**, which xbind keeps
([protocol/notifications.md](/docs/protocol/notifications.md)). The web
shows it as xbind's own chrome, served at `/vendor/bx-inbox.js`: the
scaffold's `shell/shell-inbox.js` puts a **bell** in the top bar (left of
the workspace agent's chip) — beside it, as an element of its own, how many
stand on the web (`counts.web`: not quiet, not ended, not put away here), and
the one needs-you mark (`.bx-needs-you`) while one of them waits for the
person — the panel under it, and the pop-ups;
`/xbin/inbox` shows the same panel as a page, for a shell without the
chip ([protocol/core.md](/docs/protocol/core.md)). It is shell-only, as
the settings window is: the routes answer the person's own session, never
a tile's frame. Older shells and older xbinds:
[compat.md](/docs/compat.md) §The notification inbox.

**Pop-ups** (D438), one small stack under the bell. **Every notification that
isn't quiet has one, until it is done or its person presses its ×**: over
reloads, in every tab and browser of theirs. Done is: its sender says so
(`POST /notify/resolve`), its time passes, one of its buttons did its job. The ×
is the web's own dismissal (`POST /notifications/dismiss`): gone from every
browser, still on the phone; one that didn't go through is back. Opening one (a
press on it) lands on its place and leaves it. Quiet ones have none.

- What just came is drawn whole for eight seconds: its title, who sent it, two
  lines, its picture. Then it is **one line** (whose, the title and what of the
  body fits beside it, its age, the ×; its buttons under it), and stays. Under the pointer or the keyboard, and
  while nobody can see the page, it stays whole. Those there when the page
  opens are lines.
- **Three at most**: important first, then those that wait, then the newest;
  "N more" opens the list. One that just came is seen in the last one's place
  while it is whole, and one whose reply is being written stays.
- **While its own place is on screen it is held back**, and stands again when
  the person leaves with the thing undone. Its own place is exactly what its
  link names: the session's transcript, the job in the Scheduled tab, the
  request where the dock shows it (the foot, the sheet, Approvals), the
  conversation there, the tile's page at that fragment. A link that names no
  place in its tile holds nothing back.
- **They keep out of the way.** They hang one title bar's height below the top
  bar, so a window's own buttons are free, a maximized one's too; beside the
  workspace agent's dock and beside a window over the tab (a pinned tile's, a
  pop-out) that is open right where they stand; on a phone's width not at all
  over the dock while it asks for a decision; under menus, dialogs and the
  settings window. Dragged, the stack moves along its edge, and this browser
  remembers where. While the list is open they are away. For a moment after a
  line came or went, a press on them does nothing.

Toasts from `xbin.notify` are the shell's own and separate.

**The panel.** A window hung under the chip — `min(max(680px, 38vw),
920px)` wide, as tall as its rows up to 860 px; on a narrow screen the
whole page under the top bar. Three parts, each under its heading: **Needs
you**, what waits for the person, wearing the mark; **Take note**, what they
must know; **Quiet**, what finished and what is muted, drawn lighter. What
waits is one list, important first, then newest, each with the tile it is
about. The other two are by **source** — a tile (its title, its path), xbin
(agent sessions, scheduled jobs), the workspace agent — and by **place** in it
(a row's `group`: a conversation, a session, a job): a place with several rows
has a heading of its own, one with a single row is named beside it; six rows,
then "N more". A row is separate elements in one aligned grid: its level's
glyph (filled until it was opened; important: a bolt; quiet: a dashed square),
its picture, the title, one line of the body, a count when later sends
collapsed into it, its age, and Dismiss. A tile's
**buttons** (`actions`, D423) stand under the row, and on its pop-up: one
that takes words opens a field in place (Enter sends, Shift+Enter is a
line), a press under way wears the working mark, a failure says its reason,
and in History a row says the one that settled it. **Opening** a
row ends it if it is quiet, on the phone too; any other stays, drawn as
opened. It lands on its place through the shell's link
grammar: `c/<tile>/#<frag>` the tile, its page at the fragment (`?tile=&at=`);
`agent/<session>` the session in the tile's window (a tile agent's
`notify_user` too: the tile's row, under the tile, the session its place);
`xbin/agent#r=…`, `#cs=…`, `#needs` the workspace agent's dock on the
request, the change set or Needs you; `xbin/agent#c=…` the dock on that
conversation (`conversation(id)`: told to the agent's page once its frame
has loaded, whether the dock was closed, open on another conversation, or
its page still starting); `agent-jobs/<job>` the tile's Scheduled tab with
that job open, its row scrolled into view (`?tile=&job=`); `xbin/<page>`
xbind's page (`/xbin/partitions` at the tile's card when the notice names
one). Filters: a part, and a source. **Dismiss** is the web's own, as the ×
is: on a row, a place, a source (what is listed under it there), all that is
quiet, and all shown; it takes the rows as they were seen, so one sent again
meanwhile stays; dismissing many can be undone for ten seconds. A source's
heading also mutes it (caps it Quiet). **History** (30 days) says how each
ended: Done, Dismissed (here), On the phone (a quiet one, which is one for
both), Expired (its time, a quiet one's week, the inbox's bound), each with
Restore, after which it stands again. Opening the panel ends nothing.
Keys: ↑ ↓ Home End between rows, Enter opens, Delete dismisses, Esc
closes (focus back on the chip).

**Whose it is** (D438). The tile's icon names it, as everywhere; the workspace
agent's have its pointer. A picture its tile sent
([protocol/notifications.md](/docs/protocol/notifications.md#pictures)) stands
beside it, from xbind's own route, as an image, its room kept while it loads:
round, with the name unless the title says it, where it shows a person, square
otherwise.

**Seen where it is shown.** xbind can't know what a page shows, so the
chrome that shows a row's source says so: the Agent tab while a
session's transcript is on screen, the workspace agent's dock while open,
a tile's Scheduled tab, `/xbin/partitions`, a tile's page at a fragment
(`/vendor/inbox-seen.js`: `seenWhile(el, () => place)`). It reads the **quiet**
rows of the place, and holds back the pop-up of a row that leads right there;
nothing on the web reads a row that isn't quiet for being looked at. On screen
is what can be seen: a window minimized, hidden, scrolled away or under another
isn't. A tile does the same for its own places with
`xbin.ResolveNotification(…, NotificationRead)`.

```js
import '/vendor/bx-inbox.js';   // <bx-inbox>, <bx-inbox-popups>; inboxStore(), chipCssText, targetOf
html`<bx-inbox ?open=${open} ?full=${narrow} .titleOf=${(tile) => title}
  @bx-inbox-open=${(e) => { if (land(e.detail.target)) e.preventDefault(); }}
  @bx-inbox-close=${() => { open = false; }}></bx-inbox>
  <bx-inbox-popups anchored ?full=${narrow} ?hidden=${open} @bx-inbox-show=${() => { open = true; }}></bx-inbox-popups>`;
```

| | |
|---|---|
| `open`, `page`, `full` | shown under a chip; the page variant (no Close, a link back to the workspace); the whole page under the top bar |
| `titleOf(tile)` | a tile's title for its source heading (else the page reads `GET /components`) |
| `tileState(tile)` | the host's: `null` (listed, or not known yet) \| `{state: disabled \| hidden \| gone, at?, wipesAt?, wiping?}` — a row of such a tile is marked (D351, below). Without it the page reads `GET /components` itself, and `GET /tiles/deleted` for a tile it misses |
| `bx-inbox-open {row, target}` | cancelable, composed: a row opened (in the panel or a pop-up); `target` is where its link leads (`{kind: tile \| session \| wsagent \| jobs \| page \| none, …, href}`). Taken (`preventDefault`): the host lands there and the panel closes; untaken: the row's `href` is followed |
| `bx-inbox-close {how}` | `key`, `button`, `outside` or `open`: a host gives the focus back to its chip unless the person clicked elsewhere or opened a row |
| `anchored`, `windows()` | the pop-ups': they hang under the element that holds them (it is positioned; a banner over the bar moves both), else under the window's top bar; the boxes of the windows the host shows over the tab, which they stand beside |
| `bx-inbox-show` | the pop-ups' "N more" |
| `inboxStore()` | `/vendor/inbox-client.js`: the page's one store — `state` (`ready`, `off` with `why`: no inbox for this person here), `inbox.counts`, `chip()` `{shown, unread, needsYou, label}` (`unread`: how many stand), `standing()` (the pop-ups drawn), `subscribe(cb)`, `change(op, selector)`, `open(row)`, `putAway(row)` |
| `testApi()` | the panel's: `live()`, `history()`, `drawn()` (each with `mark`), `markShown`, `note`, `setFilter`, `setSource`, `showHistory`, `open(id)`, `dismiss(id)`, `restore(id)`; the pop-ups': `shown()`, `more`, `held`, `open(id)`, `putAway(id)` |

**A tile switched off or deleted (D351).** A row stays whatever happens to
its tile: a deleted tile's rows stay listed and readable (its heading falls
back to the path). A row whose tile — the one its link opens (a tile, a
session, a job), or the row's `tile` for a link to one of xbind's pages —
is switched off or no longer a component wears a small mark beside its
source: "switched off", "deleted" (where the deleted record is known) or
"no longer here". In the shell, opening it lands as any row does and the
route strip says what became of the tile; `/xbin/inbox` says so in one
line instead of following the link. xbind's rows about a deleted tile link
`c/tiles/admin/#deleted=<id>` for a workspace admin — the admin console's
Deleted tiles, at that record — and `xbin/deleted#deleted=<id>` for its
manager who is no admin: xbind's deleted tiles page at that record
(protocol/tiles.md §Deleting a tile), a page link, which opens whatever
became of the tile. Under 600 px `/xbin/inbox` takes the phone layout.

**When its push went wrong (D393).** A row carries its trail (`push`,
[protocol/notifications.md](/docs/protocol/notifications.md)), and one
whose push went wrong in a way the person did not choose and would not
expect — their phone has to register again, a budget held it back, the
send queue was full, the relay or Apple refused it, the phone no longer
takes them, xbin restarted before it had an answer (`stale`, `budget`,
`queue`, `relay`, `apple`, `gone`, `restart`) — says so among its facts:
"not sent to a phone", or "not delivered" when the phones were handed it
and none took it, with xbind's sentence ("Not delivered: Apple refused it
(BadDeviceToken).") as its title and in what a screen reader reads of the
row. Nothing is said for push off or no phone registered (every row would
carry it: Settings › Notifications says it once), a muted tile, a quiet
row or a kind the phones don't take (the person's own choice), an alert
taken back from the phone (read elsewhere: the normal course), one that
reached a phone, one on its way, or a row from before the trail. A change
of the trail alone arrives as any change of a row (the event's op `push`).
The person's whole record — every phone's answer, what was taken back, a
test notification — is on `/xbin/devices#push` ([auth.md](/docs/auth.md)
§Device login).

**Settings › Notifications** (`<bx-inbox-prefs>`, `/vendor/inbox-prefs.js`,
joined with the shell's row of dismissed prompts): first, **Phone notifications**
(D396), drawn whenever `GET /push/status` answers (none on a 403 — a
view-as, a preview — or on an xbind without the route): xbind's sentence
(`words`) as it is, in every state, and **Phones and log**, the way to
`/xbin/devices#push` (the person's phones, their log, and an admin's Turn
off). While push is off for the workspace the sentence is a warning (its
glyph, the warning colour) and, for one who may turn it on (`admin`),
**Turn on** stands beside it: one click, no confirmation (`PUT
/push/config {}`, "Turning on…" meanwhile; a refusal's words in the
section's message line), after which the status is read again and the row
reads on. While push is on and a phone of theirs is registered, **Send a
test notification** (`POST /push/test`) lists each phone's answer under the
row — the phone by its sign-in device's name, xbind's words — or a
refusal's words. No Turn off here: it is a person's preferences. Then each
source the person has heard from, when it last sent and how many of its
rows are kept, and its cap — All, Up to normal, Quiet (a muted tile), Off —
saved as it is clicked, with Unmute on a capped one; **Quiet ones on your
phone** (`phoneQuiet`, D438): Without a sound, or Not at all; quiet hours,
kept with the preferences and said to do nothing yet. The settings window's
navigation marks Notifications needs-you while push is off, the person may
turn it on and a phone of theirs is registered (their phone waits for
them); its note is xbind's sentence, and Turn on takes the mark away. The
top bar's menu button carries no mark of its own.

## Deleting a tile (shell chrome, D351)

A tile's managers — a workspace admin, its user-owner, an admin of its
owning org — delete it from its tile menu, **Admin ▸ Delete…** (never
offered for the chrome and the essential tiles under `tiles/`). The dialog
is xbind's, `/vendor/bx-tile-delete.js`, which the shell loads when it is
first asked for (`shell/shell-delete.js`; an older xbind has none, and the
shell says so). It reads `GET /tiles/delete-preview` and shows, before
anything can be typed, either why this tile can't be deleted (a system
component — switch it off instead —, a tile holding others, an offloaded
one, an act under way) or what deleting it does: what stops, every binding
and grant that is unbound and revoked — both directions, by name — what
is held and until which date, how many people have data in it (each
downloads their own from Your partitions), what is never held or wiped and
what a restore doesn't bring back. Then the tile's path, typed: the red
**Delete** button is enabled only then, is never the focused control,
never answers Enter, and takes a click (or Space on it) only once it has
been in front of the person a moment. A workspace admin may tick **Wipe
now instead of in 7 days**, which asks for the path a second time below
the plain words of what that destroys.

After it the tile's card leaves every screen — its place is kept, so a
restore brings it back where it was — and a notice above the canvas stands
for as long as the record does: **Undo** restores the tile in place and
re-applies every binding and grant the delete unbound that the person may
— xbind's offer says which (`may`) —, as the person, through the ordinary
routes, saying row by row what couldn't be and what is left for a
workspace admin (a wipe asked at once has no Undo). The dialog marks, before
anything is typed, what only a workspace admin may put back after the
person's restore (`needsAdmin`). A link to a deleted tile says it was
deleted, by whom, and until when it can be restored.

**The iOS app** (where `GET /whoami` lists `tile-delete/1`) offers the same
to a tile's managers in its long-press menu — **Disable…** (the shell's
question, then `POST /lifecycle`) and **Delete…**, a sheet with the same
plan, words and rules (the path typed without autocorrect or capitals, the
red button never the default and never Return's, an admin's *Wipe now
instead of in 7 days* with the path again) — then the same notice with
**Undo** over the window. Settings has **Deleted tiles** for an admin and a
tile manager: each record with who and when, its wipe's date and countdown
and its state; Restore and its re-apply checklist (every row ticked, one
button), and for an admin Postpone and Wipe now (the path typed). The
recovery archive is the admin console's: the row opens its Deleted tiles on
the web, signed in. A notification's `c/tiles/admin/#deleted=<id>` opens
the app's screen on that record.

What a tile sees: nothing of its own changes until it is deleted; then its
frames get the bare `reload` and it is gone (a direct URL to it answers
404); the tiles that were bound to it, or granted it, get `grants` events
and their bindings to it are unbound. Nothing calls a tile on its way out:
data it keeps in other tiles is theirs, and stays.

The same acts elsewhere: the admin console's **runtime → deleted tiles**
(`/vendor/bx-tiles-deleted.js`: every record, its wipe's date and state,
Restore with the bindings and grants the person may re-apply ticked to
re-apply in one click and the rest listed under *Needs a workspace admin*,
Download… its recovery archive with an optional password — *Generate*
makes one, shown once, which xbin does not keep —, Postpone…, Wipe now…;
`#deleted=<id>` opens one), **`/xbin/deleted`** (`/vendor/deleted-page.js`:
the same list as a page of xbind's own, for anyone — the records `GET
/tiles/deleted` gives the person, with only the acts they may take:
`<bx-tiles-deleted admin>` false draws Restore and *Download my data…*,
never Postpone or Wipe now; the place a manager who is no admin restores a
tile once its Undo notice is gone, and where xbind's rows and words send
them), a person's **Your partitions** (Download my
data from a deleted partitioned tile, until its wipe), and `bx tile
delete | deleted | restore | wipe | postpone | archive`
([bx.md](/docs/bx.md) §Deleting a tile). The routes:
[protocol/tiles.md](/docs/protocol/tiles.md) §Deleting a tile.

## Status & notifications

A tile tells the workspace how it's doing over a small self-scoped channel; the
shell renders it as a status glyph on the tile's sidebar entry (each level its
own shape, colour and word, D184; nothing blinks), the same glyph on the screen
tab for `warn`/`error`, and the level's word in the browser-tab title.

- **`xbin.status(level, message)`** — set a **persistent, self-clearing**
  condition. `level` ∈ `ok | info | warn | error`. `ok` with an empty message
  **clears** it (or use `xbin.clearStatus()`); `ok` with a message shows the
  healthy glyph. Sticky until you change it — clear it when the condition passes.
- **`xbin.notify(level, message)`** — a **one-shot** notification (toast) that
  fades; does not change the persistent status. It is not kept anywhere: a
  notification a person should find later is one of the four below, a row of
  their inbox (§The notification inbox above).
- **To the person using this page, for when they are elsewhere** (D438) — each
  answers a promise of xbind's answer, `{ok, id?, level?, hint?}`, and throws
  when it was refused:
  - `xbin.notifyFinished(title, opts?)`: something of theirs finished in the
    background. Quiet; opening it ends it.
  - `xbin.notifyNeeds(key, title, opts?)`: something is stuck on them. It
    stays in front of them, here and on their phones, until
    `xbin.notifyDone(key)` or they put it away.
  - `xbin.notifyKnow(title, opts?)`: something happened they must know. It
    stays until they put it away.
  - `xbin.notifyDone(key)`: it is done.

  `opts`: `{body, link, group: {key, title}, kind, expires, actions, picture,
  person: {name}}`, as `POST /notify` takes them
  ([protocol/notifications.md](/docs/protocol/notifications.md)); `picture` may be a
  `Blob` too. A page tells only its own person; to tell others, or when nobody
  has the page open, notify from the backend
  ([sdk.md](/docs/sdk.md#notifying-a-person--their-inbox-and-their-phone), where the
  rule of when to is).
- Backend equivalents: `xbin.Status` / `xbin.ClearStatus` / `xbin.Notify`
  (SDK). Both planes POST `/api/xbin/tile-report` ([protocol/tiles.md](/docs/protocol/tiles.md)).

Status is per-component and self-reported (the owner sees all; other users only
tiles they can read), and it **resets when your backend restarts**. It speaks
of the tile's primary: a non-primary tile deployment's status shows only in
its Deployments panel, and its notifications are held there as "would
notify", never pushed ([tile-deployments.md](/docs/tile-deployments.md)). Keep
messages to a short headline. Full guidelines — when to use which level, and the
“always clear it” rule — are in the workspace `AGENTS.md`.

## Runtimes & backend lifecycle

Backends serve plain HTTP on a unix socket xbind hands them
(`XBIN_SOCKET`). xbind routes `ANY /api/<component>/<path>` to them,
stripping the prefix (your handler sees `/<path>`).

xbind connects only to a socket at exactly that name: never through a
symbolic link there, never to anything but a socket, and — in a sandbox
(`--isolate`) — only to a listener that a process of your backend's own
sandbox opened and still runs. Listen in the process that serves, as
`xbin.Serve` and every SDK do: a server that hands its listening socket to
a child and exits is refused, and so is a socket put there by anyone else.

| runtime | entry default | change behavior |
|---------|---------------|-----------------|
| `go` | `./backend` package | `go build` (the build's own go.work, made from your go.mod — §Cross-component code access), where something it reads has changed → new process → health check → atomic swap → 250 ms later the old one gets SIGTERM, 30 s drain. A builtin tile nobody changed skips the build: it runs the release's own binary of the same files ([isolation.md](isolation.md) → Confined tool runs) |
| `node` | `backend/server.js` | restart-on-change (same swap dance, no compile) |
| `python` | `backend/server.py` | restart-on-change |

`cgi` (a handler executed per request) **was removed** on 2026-09-27: it ran
the tile's code on the host as the daemon, outside every sandbox. A tile that
still declares it keeps serving its files, shows the removal as its manifest
error (`bx ls`, `bx doctor`, `/api/xbin/components`), and its `/api/` answers
410 — port the handler to one of the runtimes above
([changes/2026-09-27-cgi-removed.md](/docs/changes/2026-09-27-cgi-removed.md)).

Lifecycle facts that matter when writing backends:

- **Lazy start**: nothing runs until the first request (or first save).
- **A start builds what has changed, else nothing** (Go, with `--isolate`).
  A backend that was stopped, or whose xbind was restarted, starts from the
  binary its last build left while everything that build read is as it was:
  your module's files, the ones you embed and the directories they are in,
  each module it takes from the workspace (another tile's too), the SDK,
  the `go.mod`, `go.sum` and `go.work` files, and the host's Go. It then
  answers in about 40 ms instead of 130. xbind looks at the files
  themselves, so a change it didn't see happen counts as well. A file that
  changed while it was built, or in the 50 ms before, is built once more at
  the next start. Every start runs `go build` where the operator says so
  (`XBIN_GO_BUILD=always`, [config.md](/docs/config.md)) or has set
  something for Go itself (`GOFLAGS` and the like).
- **Another Go.** Your backend is built with the server's Go: the one in
  xbin's base image, Go 1.27.5 in this version, unless the server has its own in
  `/usr/local/go` that is new enough for your `go.mod`. When an upgrade brings
  a newer one, each Go tile is built with it at its next start, once, and all
  of it is compiled anew. Your
  `go.mod`'s `go` line stays as it is: it says how old a Go may be, and
  what the language means in your code. Now and then code that nobody touched
  doesn't build with the newer Go, mostly because of a module that is made
  for the one before. Such a tile goes on with the program it has, and its
  log says so and why. Once its code changes, the build fails with the
  compiler's words, and a line that says which Go the last build was made
  with; a newer version of the module that they name, written into `go.mod`,
  is the usual remedy. A server that is short of memory lets a tile
  whose modules would have to be compiled go on in the same way, until a start
  finds enough. What each Go changed:
  [changes/2026-12-31-go-1-27.md](/docs/changes/2026-12-31-go-1-27.md).
- **People see it build** (D196): while a backend is built and then while
  it starts (spawned, not yet healthy), the shell's window for the tile
  says so in its title bar — *Compiling…* (a Go build; *Preparing…* for
  node and python), *Setting up…* (the `setup` script's environment
  layer), *Starting…* — with the live square hollow, and the sidebar
  row carries a build glyph; a window opened mid-build knows from the
  `/components` row's `backend`. The xbin app's card says *Building…* /
  *Starting…*. A slow start is worth keeping short: requests wait for it.
- **Blue/green**: in-flight requests finish on the old generation. Requests
  during a rebuild wait for the new one (never connection-refused). A failed
  build keeps the old generation serving. Once the new one has taken over,
  every request goes to it, and the old one takes connections for 250 ms
  more before its SIGTERM, so that a request routed to it a moment earlier
  still reaches it. The SIGTERM waits up to 10 s longer while it is still
  answering a request that can't be sent again (a `POST`, say; not a stream of
  events). A stop that is no swap (an idle or a disabled tile's)
  gives its SIGTERM at once, also to a new version that is starting and to an
  old one that a swap a moment before left to finish: each has 5 s to end. One
  that is still being compiled, or that waits for its files, isn't started then. A request that a stop cut off before any
  answer goes to the generation that serves next when sending it again is
  safe: it has no body and is a `GET`, `HEAD`, `OPTIONS` or `TRACE` (or
  carries an `Idempotency-Key` header), or nothing of it reached the old
  one. Any other such request answers 502. One sent again whose new
  generation can't serve it answers as a request arriving then would: a
  failed build's 502, a removed deployment's 404, a person's partition
  refused at its cap 503 ([partitions.md](partitions.md)).
- **Statelessness pays**: a swap is a new process — keep state in resources
  (kv, sqlite), not memory. Long-lived connections (WS/SSE) to an old
  generation are killed at the 30 s drain deadline; reconnect.
- **Idle reaping**: ~30 min without requests → the process is stopped; the
  next request restarts it (~100–300 ms). Need periodic work? Use a `cron`
  resource, not a sleeping goroutine. A backend that must hold an outbound
  connection (a chat adapter) sets `"alwaysOn": true` instead: it starts at
  boot, is never reaped, and is restarted after an exit.
- **Two versions run for a moment at every swap**, and both do what they do by
  themselves: a loop that sends reminders, a poll, a chat connection. On a tile
  by itself that is the new one's start and 250 ms; a version that goes live with
  other tiles waits until the last of them has started, for seconds as a rule,
  five minutes at most ([several-tiles.md](/docs/several-tiles.md#when-it-goes-live)).
  Work that mustn't be done twice needs a lock (a file in the tile's data, a row
  in its sqlite) or a mark on each piece that is done. Requests need neither: each
  goes to one version. And both work on the same data: a migration that adds a
  column or a table leaves the old version working until the switch, one that
  replaces or drops what it reads doesn't. Drop it in a later change. Only where
  the two can't have the tile's files at once does the old one end first, and
  requests wait: one of them runs in a VM (`vm`), or `cap:containers` was
  granted or revoked since, which has the files mounted in another way.
- **Failed starts retry** (D242): a start that failed for a reason that
  can clear by itself is started again after 10 s, 1 min and 5 min — each a
  new generation of the same code, as a request after a save starts — and
  then stays failed with its last reason. Meanwhile the state is still
  `failed`, with the pending retry beside it (`bx status`: *failed ·
  retrying in 48s (2 of 3)*; the window's title bar: *failed, retrying*),
  one line per retry in the log, and a request gets the failure without
  shortening the wait. A save, a deploy, a restart or a healthy start
  resets the count; a stop or a hold (disabled, sealed, its data being
  restored) cancels a pending retry, and once the tile may run again its next
  request starts it, or xbind does with `alwaysOn`. People's partitions retry
  on their person's next request instead;
  a failed deploy or restart is the deploy's answer (the previous
  generation keeps serving).

  | the start's outcome | retried |
  |---|---|
  | running but never listened by the deadline (also: still waiting on xbind) | yes, 3× |
  | listening but never accepted a connection | yes, 3× |
  | the launch met a transient error: `EAGAIN`, `ENOMEM`, `EMFILE`, `ENFILE`, `ETXTBSY` | yes, 3× |
  | exited before it listened | once; exiting again stops the retries (a crash loop) |
  | a build or compile error, a manifest error | no — save a fix |
  | one of the tile's files can't be mounted now | for as long as it takes (below) |
  | refused by policy or a limit, disabled, held for another reason, sealed | no |
  | any other failure (a missing binary, the sandbox refused, …) | no |
- **Files that can't be mounted are no failed start.** Each version has the
  tile's `filesystem` and `sqlite` resources mounted before it starts. Where
  that doesn't work now, its code isn't at fault, and nobody has to save it
  again: `component apps/x is held: it uses the encrypted resource
  res:apps/x/db, and …`. While an older version serves, that one goes on, with
  the reason beside its state (`bx status`), and xbind tries again after 10 s,
  1 min, 5 min and then every 5 min for as long as it takes (the count stays at
  3 of 3). Where none serves, the tile isn't marked failed: every request, save,
  grant and deploy tries again and is told the reason if it still doesn't work;
  xbind does so by itself for a backend with `alwaysOn`, whose state is `idle`
  then, with the reason and the next try beside it.
- **Files can go from under a backend that runs**: the program that decrypts
  them ended, most often because the kernel took it when memory was short.
  Whatever the backend reads or writes there is an error from then on
  (`Transport endpoint is not connected`, `disk I/O error`). xbind sees it within
  a minute and starts a new version of the same code, which has the files again
  and takes over as after a save. Nothing that was synced is lost.
- **Crash loops**: 3 quick exits → marked failed (overlay + `bx status`)
  until you save a change — or, for a pinned deployment, until a deploy
  or a restart (a save doesn't reach it). Logs: `bx logs -f <component>`,
  or `tail -f $XBIN_WORKSPACE/.xbin/log/<key>.log` (a non-primary tile
  deployment's: `bx logs -f <component>+<name>`).
- **Graceful stop**: handle SIGTERM: stop taking connections, answer the
  requests you hold, then exit ([sdk.md](/docs/sdk.md) `xbin.Serve`
  does: it returns when they are over, so what you do after it, closing a
  database, comes last; an event stream ends at once, another GET that only
  waits after 5 s, both by the request's context). A backend that exits at
  once loses the requests it holds then: after a swap those that take longer than
  10 s, at any other stop all of them. xbind sends some of them again (Blue/green,
  above), which may then run twice.

Env every backend instance gets:

| Env | Meaning |
|-----|---------|
| `XBIN_SOCKET` | unix socket to listen on |
| `XBIN_COMPONENT` | own path (identity) — the same in every tile deployment |
| `XBIN_DEPLOYMENT` | only in a tile deployment that isn't the tile's primary: its name (`dev`); absent for the primary ([tile-deployments.md](/docs/tile-deployments.md)) |
| `XBIN_PARTITION` | only in a partitioned tile: `user:<id>` in a person's own instance, `global` in the global instance (and in a non-primary deployment whose code asks for partitions); absent in every tile that isn't partitioned ([partitions.md](/docs/partitions.md)) |
| `XBIN_GATEWAY`, `XBIN_TOKEN` | how to call other elements / xbin APIs (this generation's credential — dies at swap) |
| `XBIN_RES_<NAME>` | each granted resource ([resources.md](/docs/resources.md)) |
| `GOMAXPROCS` | only for a Go backend on a server with more than 16 processors: `16` (*Small by default*, below) |
| `XBIN_MEMORY_LIMIT` | only for a Go backend with a memory limit: that limit, in bytes (*Small by default*, below) |

Nothing else of xbind's own environment reaches a sandboxed backend: it gets
the rootfs `PATH` and only the locale (`LANG`, `LC_*`), `TZ` and proxy
(`HTTP(S)_PROXY`, `NO_PROXY`, `ALL_PROXY`) variables of the daemon. Put
configuration a backend needs in its manifest, a resource or the vault, not in
xbind's environment.

**Small by default.** There is a backend for each tile, and one for each person
of a tile that keeps people apart, so a sandboxed one starts such that it holds
little memory. Your code can change all of it, for itself and for the programs
it starts:

- **No huge pages unless it asks for them.** Where a system gives them to
  everybody, a program takes 2 MB of memory where it writes a few bytes. One
  that asks (`madvise` with `MADV_HUGEPAGE`) still gets them, unless the
  system gives them to everybody and its kernel is older than Linux 6.18. A
  program that works on a heap of hundreds of megabytes can be some per cent
  slower without. To have them as the system gives them, call
  `prctl(PR_SET_THP_DISABLE, 0, 0, 0, 0)` first thing in it (Go:
  `unix.Prctl(unix.PR_SET_THP_DISABLE, 0, 0, 0, 0)`).
- **16 processors for Go.** Go keeps memory for each processor it may use, so
  on a larger server a Go backend starts with `GOMAXPROCS=16`. One that
  computes on all of them calls `runtime.GOMAXPROCS(runtime.NumCPU())` first
  thing in `main`.
- **Go collects its garbage before it reaches the tile's memory limit.** By
  itself it lets memory double first, so a backend with more than half of its
  limit in use was ended for garbage. From `xbin.Serve` on the collector's
  target is 80 % of the limit. The rest is for what Go doesn't count: programs
  you start, memory you map. A backend that needs more than that gets more room,
  up to close to the limit. To set a target of your own call
  `debug.SetMemoryLimit`; xbin leaves that alone. One that serves without
  `xbin.Serve` has no target: `XBIN_MEMORY_LIMIT` says what to set it from.
- **An idle Go backend gives its memory back.** With `xbin.Serve`, one that has
  worked and then allocates next to nothing for ten seconds collects once and
  returns what is free to the system. It costs about 0.3 ms of a processor for
  each MB in use, and nothing while it goes on being idle. One that works for a
  moment again and again does it less often the more it holds: with 400 MB every
  two minutes, and at the least every five.

A backend in a VM and a tile with containers (`cap:containers`) or a GPU start
with what the system gives, as terminals, tile sandboxes and builds do.

## Live reload and tile deployments

A save reaches everyone — unless the tile's developers paused its live
reload, or gave it tile deployments. Every tile that never does keeps
exactly today's behaviour: saves reload live, there is no deploy step, and no
manifest key or file of yours is involved (the state lives in xbind's
`data/`, never in the tile).

- **Pausing live reload** (`bx live-reload pause`, or the terminal window's
  `deploy` button → Pause live reload) pins the deployment live reload followed to a
  checkpoint of the work tree. Saves then change the files and nothing else:
  frames don't reload, the backend doesn't rebuild. **Reload now** ships the
  work tree once and stays paused; **resuming** follows every save again,
  and on a tile whose only deployment is `main`, with nothing else set,
  returns it to the zero state.
- **Tile deployments** (`bx deployment add dev`) are named runtimes of one
  tile, each with its own code, data, secrets, backend, logs and URL
  (`/c/<tile>+dev/`, `/api/<tile>+dev/…`). Live reload follows at most one of
  them; the others run pinned checkpoints. The **primary** (usually `main`)
  is what everyone and everything else reaches at the bare URLs; the others
  are open only to people who write the tile and to the tile's own terminals
  and agents. **Promote** (`bx promote dev main`) moves code only.
- **Your code runs unchanged in every deployment.** `XBIN_COMPONENT` and
  `xbin.self` stay the tile path, resource ids and `XBIN_RES_*` paths are the
  same, and xbind picks the deployment's own data, vault and self-calls from
  its credentials. Reference your files with relative URLs: an absolute
  `/c/<tile>/…` in markup or CSS loads the primary's file in the legacy asset
  mode. `XBIN_DEPLOYMENT` (backend) and `xbin.deployment` (frontend) name a
  non-primary deployment, and are absent at the primary.
- **What a non-primary deployment doesn't do:** it starts with empty data;
  its calls to other tiles reach their primary as `reader` (so, for example,
  LLM turns through llm-gw are refused), and edges that can't be limited to
  reading are blocked; its interface instances and ingress hosts are
  registered dormant (the call succeeds, nothing routes), while its cron jobs
  and bus subscriptions fire for it unless a tile manager switched its
  deliveries off; its notifications are held; its status shows only in the
  Deployments panel.
- **What runs from a checkpoint**: the pages, the backend (at every
  restart), and the manifest fields that say how the deployment runs —
  `runtime`, `entry`, `setup`, `setupFallback`, `alwaysOn`, `vm`, `inject`,
  `native`, and
  `scope.json`'s resources and import map. What the tile offers others
  (`exposes`, `expose`, `provides`, `template`, `chrome`) follows the
  primary's code; `uses`, `interfaces` and `deps` stay the work tree's, so
  declaring a new `uses` works as always.
- **Backends need `--isolate`** to be pinned or to run a non-primary
  deployment; static tiles pause everywhere.
- **Before you test or debug, run `bx live-reload` and `bx deployment ls`**:
  saves reach the live reload target (nobody while it says `paused`), and
  your terminal's calls reach its target (`$XBIN_DEPLOYMENT`, unset = the
  primary). Resuming, Reload now, `bx deploy` and `bx promote` onto the
  primary ship to everyone using the tile — do them when the user asked, not
  as part of committing. Committing never deploys.

The whole story — targets, data and secrets per deployment, what a
non-primary deployment can reach, the primary's protection, the deploy log,
roll back, the diff, `git fetch xbin-deploy`, backups, limits — is
[tile-deployments.md](/docs/tile-deployments.md).

## Scopes

A `scope.json` marks a directory as a **scope** — an app boundary:

```jsonc
// apps/thing/scope.json
{
  "resources": { "db": { "type": "sqlite" }, "bus": { "type": "bus" } },
  "importMap": { "thing-ui": "/c/apps/thing/ui/lib.js" }   // merged over workspace map
}
```

Components inside a scope get **auto-approved** grants to that scope's
resources and to each other (declaring in `uses` is still required — the
manifest documents the graph). Everything cross-scope needs one-time owner
approval. Rule of thumb: one scope = one app = one trust unit.

## API contract (the docs standard)

If your component sets `expose`, ship an **`API.md`** in its root. This is a
convention with teeth: `bx doctor` warns when it's missing, `bx api <path>`
and the grants UI render it, and it's how the next builder (human or agent)
integrates with you in minutes. Standard shape (scaffolded by
`bx new --expose`):

1. One-paragraph overview.
2. **Roles** table mirroring the manifest descriptions.
3. **Endpoints**: method, path, minimum role, request/response example.
4. **Bus topics** you publish, if any.
5. **Use it**: a copy-paste `uses` snippet.

Keep it truthful over pretty — it's a contract, not marketing. Keep it
well under 512 KiB: it is read whole, and a read through `/code/file` (the
workspace agent's) gets none of a larger file. A large one moves
self-contained sections into parts beside it, `API-<part>.md` (lowercase
letters, digits, dashes), and names each in a short section of its own:
`bx api <path> API-<part>.md` and the workspace agent read a part by name.

### A person's agent

A person can have a **workspace agent**: software a model drives, which
xbind lets call your tile's API *as that person*
([auth.md §Delegation](/docs/auth.md#delegation-a-persons-workspace-agent);
what the agent is and does: [workspace-agent.md](/docs/workspace-agent.md)).
Its calls look like the person's — `X-XBin-From: user:<id>`, `X-XBin-User`,
their level — at role `reader` or `writer`, never `admin`, plus
**`X-XBin-Agent`** (`xbin.Caller(r).ByAgent()`). xbind asks the person
before every write the agent makes, but it approves a *call*: only your
tile knows what a call means. Before your tile has a backend with people
in it, decide:

1. **Say it in the manifest.** `"agent": "off"`, `"read"` or `"full"`,
   with the reason in a comment. Absent means `full`. `read` if agents
   should see what the person sees and change nothing; `off` if the API
   hands out secrets or is itself a control surface (firewall rules,
   tokens, routes, terminals). An ordinary app can leave the key out: that
   is what a workspace agent is for, and each write still asks the person.
   The infrastructure that ships with xbind says `off` (`read` for the
   metrics viewer and the agent template); the chat tile and the starter
   template say nothing.
2. **Refuse an agent the answers that are a person's.** With `full`, any
   route that *answers* something a person was asked — an approval, a
   permission request, a question, a consent, a sign-in — or that changes
   what your tile's own agents and automations may do, must refuse a
   caller with `ByAgent()`:

   ```go
   if xbin.Caller(r).ByAgent() {
   	xbin.WriteError(w, http.StatusForbidden, "this is for the person themselves")
   	return
   }
   ```

   Otherwise a person's agent approves its own way through your tile: the
   person's "always allow this call" on your `…/approve` route is one click.
   Prefer a closed rule — refuse every write from an agent, and list the
   routes it may use — over a list of routes to refuse (the agent
   template's `_backend/wsagent.go` is the worked example).
3. **Don't trust `user:` to mean an admin, or a WebSocket to be a read.**
   Judge by `X-XBin-Role` / `X-XBin-User-Level`; treat an upgrade as a
   write.
4. **Record who acted.** When an agent's call changes something, store
   `Caller(r).Agent` beside the user, so your history says "Ada's agent",
   not "Ada".

A backend written before workspace agents ignores the header and treats
the agent as the person, at their level. If that is wrong for your tile,
set `"agent": "read"` or `"off"` until its routes tell the two apart.

## Cross-component code access (editing plane)

- Children are just subdirectories; a shell in the parent sees them.
- `deps` in the manifest materializes `deps/<name>` symlinks (relative, so
  the workspace stays relocatable). Follow them, edit through them, build
  against them. xbind makes them only in a real `deps/` directory of the
  tile's own — a `deps` that is a link or a file is left alone, and the
  tile's manifest error says so — and removes only links it made itself.
- Go: xbind maintains a generated `go.work` at the workspace root listing
  every Go component and the xbin SDK — any shell can `go build`/`gopls`
  across the whole workspace. Its `go` line is the highest of `1.24` and
  the listed modules' (the go command refuses a `go.work` older than a
  module it uses): one tile at `go 1.26.0` makes it `go 1.26.0`, and a
  terminal whose Go is older fetches that toolchain (`GOTOOLCHAIN=auto`,
  the default; network needed). An older base image has an older Go than
  this version's (§Runtimes & backend lifecycle, Another Go), and **⬆ base
  update** moves a terminal to the current one
  ([changes/2026-09-30-builtins-go-1-26.md](/docs/changes/2026-09-30-builtins-go-1-26.md)).
  If you hand-edit `go.work`, remove the generated-marker line and xbind
  will leave it alone.
- Go, **your tile's build** (D166): xbind builds your backend with a
  `go.work` of its own, made from your `go.mod` at each build — never the
  root one, whose single module graph let every tile's `go.mod` change what
  every other tile compiled (a newer requirement, a `replace`, a module
  declaring a path someone else imports). It uses:
  - your tile's module (at its root, or in `backend/`; and the one holding
    your `entry` package, when that is another), and the xbin SDK. A tile
    with no `go.mod` of its own, inside another component's module
    (`apps/suite/admin` in `apps/suite`), builds in that module, as before;
  - each other tile's module **your own `go.mod`, manifest or code
    chooses** — and on through what those modules choose. Only these
    choose one; nothing another tile's `go.mod` says does:
    - a `require` of a module path with no dot in its first element
      (`calendar`, `lib/greet`: no proxy serves it), or at `v0.0.0`, is
      the workspace's module with that path;
    - a `replace` with a tile's directory is that tile's module — and a
      `require` your `go.mod` also replaces is the replace's alone (your
      `replace example.com/lib => ./lib` is never another tile's
      `example.com/lib`);
    - an import no `require` or `replace` of the build covers is the one
      workspace module that holds the package — for a dotless path, or a
      module nested in your own module's directory (a child component). When
      two could (`calendar`'s `store/` and a module declaring
      `calendar/store`), neither is used and the build says so (name the
      one you mean in `deps`, or require it with a `replace` to its
      directory);
    - a tile your manifest names in `deps` is your choice of its code: its
      module serves your references to the path it declares — even a
      dotted one at a published version, or an import with no `require` —
      and its `replace` lines come along. Name only tiles you'd let into
      your binary;
    - with a hand-managed root `go.work`, a module it `use`s outside every
      tile (the workspace's own, which only admins write) serves any
      reference to its path.

    Never: a module declaring your own path, the SDK's or one beneath it; an
    import under a path a `go.mod` of the build requires (another tile
    declaring `golang.org/x/sys/unix` never stands in for the x/sys you
    require); a standard-library package; a namesake of one of your own
    packages elsewhere (a module beneath your module path counts only
    nested in your directory, or named in `deps`). A dotted path at a
    **published** version
    (`golang.org/x/crypto v0.57.0`) resolves as a normal module even when a
    tile declares that path — unless you name that tile in `deps`. A
    module your build uses brings its `go.mod`'s `replace` lines along (in
    workspace mode they apply to the whole build): you chose to build with
    its code;
  - with a hand-managed root `go.work`, its `go`, `toolchain`, `godebug`
    and `replace` lines. The build's `go` line is the highest of `1.24`,
    that one and your modules' (`go mod init` in a terminal writes its
    Go's version).

  So **require what you import**, and to build against another tile's
  module, name the tile in `deps` — or `require` it with a `replace` to its
  directory (`require example.com/lib v0.0.0` + `replace example.com/lib
  => ../lib`). A bare `require … v0.0.0` of a workspace module works only
  until the go command loads the whole module graph (any import from
  outside the workspace), then fails looking that version up — the go
  command's rule, with any go.work. A package another tile's `go.mod`
  happened to pull in no longer reaches your build: the build fails with
  `no required module provides package …` (or `package … is not in std`
  for a dotless path), and xbind adds a line saying what to put in your
  `go.mod` or manifest — naming module paths and versions, never another
  tile ([changes/2026-09-30-go-build-workspace.md](/docs/changes/2026-09-30-go-build-workspace.md)).
  The build's `go.work` and `go.work.sum` live under
  `.xbin/cache/tile/<key>/work/`; a Go tile with no module at all builds
  with `GOWORK=off`.
