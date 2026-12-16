# Protocol: workspace settings

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
per-person preferences, screens and sidebar folders,
branding, the native runtime switch, workspace settings, chrome approval
and the defaults for new users.

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Preferences

```
GET    /prefs                     the caller's per-(user×tile) prefs object
GET    /prefs/<key>               one pref value (arbitrary JSON) | 404
PUT    /prefs/<key>               set it (body = JSON value)
DELETE /prefs/<key>               remove it
                                  (each principal reads/writes only its own
                                   bucket; the shell stores layout here; a
                                   tile's bucket is named after its
                                   storage name, a sub-path's after the
                                   tile and its full path (util.DirKey);
                                   a frame of a path at or in a directory
                                   not registered for its storage name, or
                                   of a path in no tile whose name another
                                   path holds, reads {} and its writes get
                                   409 (tiles.md §Tile names); a
                                   tile credential acting in a deployment
                                   beyond main keeps a bucket per user and
                                   deployment, which doesn't follow a
                                   reassignment of the primary. Writes to
                                   one bucket are serialised — concurrent
                                   writes of different keys all land. A
                                   successful PUT/DELETE publishes a
                                   `prefs` event to the bucket owner's own
                                   clients; an optional request header
                                   `X-Prefs-Writer: <id>` (≤64 chars) is
                                   echoed in it as data.writer, so a client
                                   can skip its own writes. Two keys of the
                                   shell's own bucket are the person's
                                   appearance (D184), which xbind reads into
                                   every document it serves them:
                                   `theme` "light" | "dark" (absent or
                                   "system": follow the system) and
                                   `density` "comfortable" (absent:
                                   compact); any other value reads as the
                                   default. Another is the shell's
                                   `dismissed` (D188): the grant requests
                                   and interfaces to bind the person
                                   dismissed, {grants:{"from|target|role":
                                   at}, bindings:{"component|slot|kind":
                                   at}, alerts, limits, notices} (docs/
                                   elements.md §bx-grants); `notices` are
                                   the Agent tab's hidden lines, by their
                                   words ({"<words>": at}: the newest 100,
                                   none older than 180 days).
                                   And `editor` {autosave: false} turns
                                   the tile window's autosave off for the
                                   person (D286; absent: on).
                                   Only chrome writes that bucket —
                                   a tile's PUT lands in its own)
```

## Screens

```
GET    /screens                   signed-in. {default: {tiles,blocks?,
                                   mode?,arrange?}|null,
                                   org: [{id,org,name,icon?,edit,mode?,
                                   tiles,blocks?,arrange?,rev,updatedBy,
                                   updatedAt,canEdit}],
                                   orgMobile: [… the same shape, mode
                                   "mobile"],
                                   folders: {"ws":
                                   {folders,rev,updatedBy,updatedAt,canEdit},
                                   "org:<id>": {…}}} — the ws default
                                   screen, your orgs' screens, and the
                                   shared sidebar folder sets you may see
                                   (ws always; each org you belong to;
                                   ws-admins: every org) (D37/D55). A
                                   person's workspace agent reads it
                                   without the tiles, and the folder
                                   items, whose org keeps it out (D228).
                                   The orgs' mobile screens (D348, the
                                   xbin app's) come in orgMobile — a field
                                   older clients ignore — never in org, the
                                   list every shell and app before draws
PUT    /screens/default           ws-admin. {tiles, blocks?, mode?,
                                   arrange?} — the seed screen new users
                                   start from (opaque; its mode and
                                   arrange seed theirs, D193)
PUT    /screens/org               {id?,org,name?,icon?,edit?,mode?,tiles?,
                                   blocks?,arrange?,rev?,force?}
                                   — create (no id; org admin) → {ok,id,
                                   rev:1,…}; a tiles update follows the
                                   screen's edit knob (admins|write|
                                   members) and carries `rev`, the
                                   revision it was based on: stale → 409
                                   {error, rev, screen} unless force:true;
                                   no rev = legacy overwrite. No tiles =
                                   meta-only (name/icon/edit/mode; org
                                   admin), which never bumps the revision
                                   (D55).
                                   mode: "canvas"|"fixed"|"doc"|"tiled",
                                   how the shell arranges the screen
                                   (D187, D193), or "mobile": a screen of
                                   the xbin app's (D348), listed in
                                   orgMobile; anything else → 400. Absent
                                   in GET = canvas, and a PUT without it
                                   keeps the stored one. A web screen
                                   never becomes a mobile one, nor back
                                   (400: make a new screen — a mobile
                                   copy); web modes switch freely.
                                   icon: one emoji (a pictograph with its
                                   selector, skin tone, tags and joins, a
                                   flag or a keycap; ≤ 32 bytes; anything
                                   else → 400), "" clears, absent keeps —
                                   on any screen, web or mobile (D348).
                                   A mobile screen's tiles are the shell's
                                   shape too, each entry's placement in
                                   `mobile` {i, span, rows} (below).
                                   blocks: the screen's headings and text
                                   (D192) — a JSON array, the shell's
                                   shape [{id,kind,text,level?,x,y,w,h,
                                   doc?}], opaque here (not an array →
                                   400). Content like tiles: the same
                                   edit knob, `rev` and 409; a save of
                                   tiles and/or blocks bumps the
                                   revision; a PUT without blocks keeps
                                   the stored ones (so a shell from
                                   before D192 never wipes them);
                                   blocks:[] clears.
                                   arrange: the screen-level layout
                                   (D193) — a JSON object, the shell's
                                   shape {docWidth?, tiling?}, opaque
                                   here (not an object → 400). Content
                                   like blocks: the edit knob, `rev` and
                                   409, bumps the revision, kept by a
                                   PUT without it; arrange:{} clears
DELETE /screens/org               org admin. {id, org}
PUT    /screens/folders           {scope:"ws"|"org:<id>", folders:[…], rev,
                                   force?} — replace one owner section's
                                   curated sidebar tree (ws: ws-admin;
                                   org: its admins). rev 0 for a scope's
                                   first save; stale → 409 {error, rev,
                                   folders}; folders:[] clears (D55)
```

### Mobile screens (D348)

A **mobile screen** is a screen of the xbin app's — its own list, not the
web's. It is a screen with `"mode": "mobile"`, stored where screens live:

- **A person's own**: an entry of `screens` in their `layout` pref (the
  shell's bucket, `PUT /api/xbin/prefs/layout`), written read-modify-write
  with every other field kept, as the app writes it today. Shape:

  ```jsonc
  { "id": "k3x9q2a", "name": "Ops", "icon": "🚦",
    "mode": "mobile",
    "parked": true,               // REQUIRED: a shell from before D348 then shows it nowhere
    "tiles": [                    // membership, in the shell's shape: x/y/w/h kept canvas-valid
      { "path": "apps/deploys", "x": 0, "y": 0, "w": 576, "h": 384,
        "mobile": { "i": 0, "span": 4, "rows": 3 } } ],   // order, columns, rows ("auto" too)
    "arrange": { "mobile": { "v": 1 } } }                   // screen-level options, reserved
  ```

- **An org's**: an org screen made with `mode: "mobile"` (above), returned
  in `orgMobile`; its drafts follow D55 — but never under the layout pref's
  `drafts.org`, whose dirty entries a shell forks into personal web screens
  when the org screen isn't in `org`.

The rules a writer keeps, each checked against a v0.3.79 shell
(`hack/mobile-screens.test.mjs`):

- **Per-screen fields only.** A shell from before D348 loads `layout`,
  keeps every field of every screen and every tile, and writes back only
  the top-level keys it knows (`screens, active, side, tabOrder, hiddenOrg,
  recent, drafts`): nothing of a mobile screen lives at the top level.
- **`parked: true`**, so an old shell lists it in no tab (it reads the
  unknown mode as a canvas); never `active`.
- **Never a layout of mobile screens alone**: an old shell with no tab to
  fall back on draws the active one as a canvas. A writer adding the first
  screen to an empty layout seeds the web "Home" first (the workspace
  default's tiles), as the app's "New screen" does.
- **Filed as `#mobile:<id>`** in a folder's `items`, never `#screen:<id>`:
  an old shell lists a `#screen:` item as a tab in its tree, and opening it
  there un-parks it. An item it doesn't know is not a component, so it is
  kept and shown nowhere.
- **Placement in `tiles[].mobile`**: `i` orders the cards; a tile without
  `mobile` (added by a web shell, or an older app) follows the ordered
  ones at a default size. Removing a tile from `tiles` removes its card.

The current shell keeps mobile screens aside — never a tab, a tree row or a
canvas — and writes them back untouched (`shell/modes.js` `splitScreens`,
`joinScreens`); a layout holding only mobile screens gets a web Home beside
them. A screen's `icon` (web or mobile) is one emoji, the rule above; a
reader shows a value that isn't one as no icon (`shell/modes.js`
`screenIcon`). The app lists only mobile screens (empty until the person
makes one).


## Branding, native runtime, workspace settings, chrome, defaults

```
GET    /branding                  authenticated. {title, icon, hasIcon} — the
                                   workspace's branding (D76): title replaces
                                   "workspace" in the shell header and the
                                   tab title ("<title> · xbin"); icon is a
                                   data: URI that replaces xbin's mark as the
                                   favicon and logo on the workspace page and
                                   the sign-in / invite pages. Empty = xbin's
                                   own. The shell reads it at boot and on the
                                   `branding` event
PUT    /branding                  admin. {title?, icon?}: each present key
                                   is a whole-value replace ("" clears), an
                                   absent one is left alone. title ≤ 64 chars;
                                   icon a base64 data: URI of image/svg+xml |
                                   png | jpeg | webp | x-icon whose bytes
                                   match, ≤ 256 KiB (body ≤ 512 KiB) → the
                                   full view; publishes `branding`; audited.
                                   Kept in data/branding.json — readable while
                                   the vault is sealed, so the sign-in page
                                   shows it
GET    /native-runtime            authenticated. {enabled, runtime,
                                   version} — the workspace's native-runtime
                                   switch: runtime is whoami's native.runtime
                                   (version while enabled, 0 while off)
PUT    /native-runtime            admin. {enabled: bool} → the same view.
                                   Off: whoami says native {runtime: 0,
                                   disabled: true} (the app opens tiles as
                                   web pages) and /c/<tile>/?native=1
                                   answers 410 with the reason (&preview=1
                                   still served). Kept in users.json;
                                   publishes `native`; audited
GET    /workspace-policies        an alias (v0.3.66's route, D180): the
                                   partitioned tiles' two switches of GET
                                   /workspace-settings, from the same store.
                                   A person (session, device, or a terminal
                                   or agent session they drive, any
                                   deployment) or admin; other tile
                                   principals (frames, instances, cron, bus)
                                   403. {schema: 1, partitionConsent,
                                   credentialResetConfirm}; while one can't
                                   be read, 500 (admins get the reason)
PUT    /workspace-policies        an alias (D180): admin.
                                   {partitionConsent?,
                                   credentialResetConfirm?} — PUT
                                   /workspace-settings with those keys only
                                   (at least one; any other key, base
                                   auto-update's included, is 400) → the
                                   alias's view; publishes
                                   `workspace-settings` and `policies`;
                                   audited with each setting's old→new

GET    /workspace-settings        authenticated; the partitioned tiles'
                                   keys only for a person (session, device,
                                   or a terminal or agent session they
                                   drive) or admin — other tile principals
                                   get the rest. {baseAutoUpdate,
                                   partitionConsent?, credentialResetConfirm?,
                                   harnessAutoUpdate, agentTurnHold, agentJobs,
                                   imports, errors?, error?} — the workspace
                                   settings (D175, D180, D289, D339, D344,
                                   D346), by topic.
                                   Coding agents: harnessAutoUpdate (default
                                   false): xbind checks the coding agents'
                                   latest versions daily and installs and
                                   switches to a new one by itself once its
                                   check passed (protocol/harnesses.md);
                                   false: nothing is looked up on xbind's
                                   own schedule. Unreadable, it reads false.
                                   agentTurnHold (default true): while a
                                   coding agent works on a tile, its saves
                                   (and a person's) wait for the end of its
                                   turn to reload and rebuild it, once
                                   (protocol/runtime.md §Build now and the
                                   turn hold); false: every save reloads and
                                   rebuilds at once, as before. Unreadable,
                                   it reads false.
                                   agentJobs (default true): people's
                                   scheduled tile-agent jobs run
                                   (protocol/agent-jobs.md); false: no job
                                   runs, and none can be created or
                                   switched on. Unreadable, it reads false.
                                   Terminals: baseAutoUpdate (default true):
                                   a tile's terminal layer built on an older
                                   base image moves to the current base at
                                   its next session start (everything
                                   outside the workspace files and $HOME is
                                   reset: installed packages, /etc, /var,
                                   /opt…, a VM terminal's disk; a running
                                   session keeps its base until it ends);
                                   false: it stays, and the terminal window
                                   offers the base update.
                                   Partitioned tiles (PD-55), both default
                                   false: partitionConsent — a partitioned
                                   tile uses another partitioned tile's
                                   data of a person only with that person's
                                   consent; credentialResetConfirm — an
                                   admin-set sign-in link, password or SSO
                                   email for someone holding partitions
                                   waits for them to confirm, or 24 h after
                                   they are notified.
                                   Imported tiles (D289): imports {mode,
                                   wait, every}, default {"auto", "24h",
                                   "24h"} (D294) — the update policy of every
                                   imported tile that doesn't set its own
                                   mode or wait: auto installs a version
                                   once this workspace has seen it for
                                   wait, notify tells the tile's managers
                                   and a person installs it; every is how
                                   often each import is checked (one
                                   ls-remote at a time of the day that is
                                   the import's own). Durations are Go's,
                                   written "0s", "24h", "168h". imports
                                   also holds privateHosts (D293), shown
                                   only when true: imported tiles are
                                   fetched from public hosts unless an
                                   admin sets it — a source whose host is
                                   this server or inside its network is
                                   then refused, naming the setting below
                                   (imported-tiles.md §Which hosts). And
                                   allowHosts (D295): the hosts imports may
                                   reach whatever their addresses, and over
                                   http or git:// too — each a host name
                                   ("git.corp.example", that name alone), a
                                   wildcard ("*.corp.example", the names
                                   under it), an IP address or a CIDR range
                                   ("10.0.0.0/8"), at most 64, in one form
                                   (lower case, ASCII, a range masked);
                                   shown to admins alone, while it has
                                   entries (it names hosts of the server's
                                   own network). A list that can't be read
                                   reads as empty, with its reason in
                                   errors.imports (imports takes its
                                   fail-safe value).
                                   errors: {key: why} for each setting xbind
                                   can't read (the file not a JSON object, a
                                   value not true or false, a partitioned
                                   tiles' key spelled in another case) —
                                   people get a generic reason, admins the
                                   file's; such a setting takes its
                                   fail-safe value: base auto-update off, a
                                   partitioned tiles' switch the last value
                                   xbind read, or on, imports {"notify",
                                   "0s", "24h"} (nothing installs by
                                   itself on a guess). error: base
                                   auto-update's, as D175 gave it. Admins
                                   see a `workspace-settings` alert until
                                   the file is fixed by hand (for a switch;
                                   imports' own problem is in errors only)
PUT    /workspace-settings        admin; imports.allowHosts and
                                   imports.privateHosts only from an
                                   admin's own session (a cookie, a device,
                                   the root token — not viewing as someone)
                                   or the admin tile's frame for its person:
                                   a tile's credential (a terminal, a coding
                                   agent, a frame or backend of a tile with
                                   the xbin admin grant) or a workspace agent
                                   writing either is 403 with a sentence (the
                                   review of 2026-12-07; privateHosts since
                                   2026-12-08). {baseAutoUpdate?, partitionConsent?,
                                   credentialResetConfirm?, harnessAutoUpdate?,
                                   agentTurnHold?, agentJobs?: bool, imports?:
                                   {mode?, wait?, every?, privateHosts?:
                                   bool, allowHosts?: [host]}}: each present key
                                   replaces its setting (imports: each field
                                   it names; mode "auto" or "notify", wait
                                   0s to 720h, every 1h to 720h,
                                   privateHosts true or false, allowHosts
                                   the whole list — [] clears it; an entry
                                   that isn't a host, a wildcard, an
                                   address or a range is 400 with a
                                   sentence naming it, "git.corp.example:22"
                                   names a port: name the host alone…), an absent
                                   one is left alone; an unknown key, a
                                   value out of its bounds (the error says
                                   which) or no key is 400 → the full view;
                                   500 without writing while a switch can't
                                   be read (an imports value that can't be
                                   read doesn't stop a write: one that sets
                                   imports drops its unreadable fields).
                                   Publishes `workspace-settings`
                                   {baseAutoUpdate, harnessAutoUpdate,
                                   agentTurnHold, agentJobs, changed: [keys]} (open
                                   terminal windows re-read GET /ws/term/env
                                   on it; a console re-reads GET) and, when
                                   a partitioned tiles' switch is set,
                                   `policies` (what clients before D180
                                   follow); audited with each setting's
                                   old→new.
                                   Kept in data/workspace-settings.json,
                                   each setting by its exact key, whose
                                   other keys (a newer xbind's) are kept;
                                   an older xbind ignores the keys it
                                   doesn't know. The partitioned tiles'
                                   switches were v0.3.66's
                                   data/workspace-policies.json: imported on
                                   the first read after the upgrade, and
                                   written there too at each change, for a
                                   downgrade (one that file gets from an
                                   older xbind is imported again)
GET    /chrome                    admin. {tiles: [{path, requested,
                                   approved, shipped?, chrome, missing?}]} —
                                   every component whose xbin.json says
                                   chrome: true and every approved path
                                   (D118). chrome = effective (runs
                                   unsandboxed); missing = approved, no
                                   component there now. root/shell (implicit
                                   chrome) are not listed
PUT    /chrome                    admin. {path, approved: bool} → that row.
                                   Approving needs a component at the path
                                   and applies while its xbin.json says
                                   chrome: true: its documents then run with
                                   the session cookie, acting as whoever
                                   opens it — approve only a tile whose every
                                   writer you trust like the shell. 400 for
                                   root/shell; 404 approving a missing path.
                                   Kept in users.json (a leftover a new tile
                                   at the path would inherit); publishes
                                   `grants` for the tile; audited
GET    /defaults                  admin/xbin:users. {defaultTiles:
                                   {pattern: level}, newUsers: {tiles,
                                   termApi, termNet, orgs: [{org, level,
                                   create}], noPersonalTiles, noTerminal,
                                   sets, netSets, canCreate (deprecated,
                                   ignored — D82)}, tileCreation:
                                   any|org-only, personalDefaults: {sets,
                                   netSets}}. personalDefaults = the live
                                   personal plane every non-admin gets on
                                   top of their own sets, for the tiles
                                   they own (D88; a network change
                                   restarts every personal net tile). defaultTiles = the live
                                   visibility baseline every user gets
                                   (D27). newUsers = what every NEW account
                                   starts with, copied onto the row at
                                   creation — admin-added, invited, or SSO
                                   auto-provisioned — as a UNION with the
                                   request (never admin; D52). tileCreation
                                   = whether non-admins may own tiles
                                   personally — the knob that restricts
                                   personal creation (org-only: they may only
                                   create org-owned tiles — an unspecified
                                   owner resolves to their single Create
                                   org, several → they must name one, none
                                   → refused; admins unaffected)
PUT    /defaults                  admin/xbin:users. each present key
                                   replaces that setting wholesale (absent
                                   = untouched); default orgs must exist.
                                   → the resulting defaults
GET    /native/packs?tiles=<a>,<b>,<tile>+<deployment>
                                   authenticated; 1–64 tiles. {packs:
                                   {<tile>: <sha256>}, errors: {<tile>:
                                   {status, error}}} — the current native
                                   pack (D349, docs/native.md §Packs) of
                                   each tile, answered exactly as GET
                                   /c/<tile>/?native=pack would answer the
                                   caller (the same gates; <tile>+<name>: that
                                   deployment's, under a deployment URL's
                                   gate): one request for a whole screen of
                                   the xbin app. A tile without a native
                                   entry, or one the caller can't read, is an
                                   error with the plane's status. Computes a
                                   pack only when none is computed for the
                                   tile's current code
```
