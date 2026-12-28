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
                                   can skip its own writes; on a read of
                                   the shell's `layout` it names the reader
                                   (§Screens a plan writes). Two keys of the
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
                                   `mobileDrafts` {v: 1, org: {<id>:
                                   {tiles, arrange?, baseRev}}} holds the
                                   person's unsaved drafts of org mobile
                                   screens (D348, §Mobile screens).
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
                                   items, whose org keeps it out (D228)
                                   — a Tiled tree without them too, and
                                   no screen's blocks (D362).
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

The current shell keeps mobile screens aside — never a tab, a row of a
folder or a canvas — and writes them back untouched (`shell/modes.js`
`splitScreens`, `joinScreens`); a layout holding only mobile screens gets a
web Home beside them. A screen's `icon` (web or mobile) is one emoji, the
rule above; a reader shows a value that isn't one as no icon
(`shell/modes.js` `screenIcon`). The app lists only mobile screens (empty
until the person makes one).

**The web editor** (`/vendor/bx-mobile-screen.js`, in the shell's Mobile
screens group and on xbind's page `/xbin/mobile#<id>`,
[core.md](/docs/protocol/core.md)) writes by these rules, each one a check
in `hack/mobile-screens.test.mjs` (`web/mobile-screens.js`
`writerProblems`):

- **Every edit rewrites the screen's `tiles` in card order**: `mobile`
  `{i, span, rows}` with `i` from 0, every other field of an entry kept
  (unknown ones too, inside `mobile` as well), and the canvas place of
  the k-th card `x = (k mod 2)·576, y = ⌊k/2⌋·384, w = 576, h = 384` — so
  a client that reads the screen as a canvas (an app before mobile
  screens) lists the cards in their order. A card never floats.
- **A size within the tile's range**: `span` and `rows` stay inside its
  manifest's `mobile.card` `min` and `max` (none: 1–12, 1–8 or `"auto"`);
  `"auto"` only where `max.rows` is `"auto"` or absent. A tile's first
  size is its proposal (`mobile.card`), else 2 × 3 with native code, 2 × 2
  without.
- **A mobile copy** of a web screen (the shell's Layout menu, the page's
  From a web screen) is a new screen: a new id, the web screen's name and
  emoji, its tiles in reading order (the shell's, by its mode — top to
  bottom then left to right on the canvas, the rows of Document, the
  split tree of Tiled; the page's by the canvas place), each at its first
  size. The web screen is not written.
- **`/xbin/mobile` writes read-modify-write**: each save reads the layout
  pref again and puts back only the mobile screens it changed (and, for a
  deleted one, its `#mobile:` items), with `X-Prefs-Writer`; the shell's
  own saves are its whole layout, as ever. A layout without a web screen
  gets the Home (the workspace default's tiles the person may read, its
  mode and arrange) before its first mobile screen, `active` naming it.
- **An org mobile screen's draft** is the person's, in the root bucket's
  `mobileDrafts` pref (§Preferences): `{v: 1, org: {<id>: {tiles,
  arrange?, baseRev}}}`, only dirty drafts, written read-modify-write per
  id. It is published as D55's are — `PUT /screens/org {id, org, tiles,
  rev: baseRev}`, a 409 offering to reload theirs or overwrite — and its
  name and emoji are meta-only (`{id, org, name?, icon?}`, the org's
  admins'). A person's screen is shared with an org they administer as a
  new one: `PUT /screens/org {org, name, icon?, mode: "mobile", tiles,
  arrange}`.
- The shell keeps how its sidebar stands in the layout's `side`, which every
  shell keeps whole (D405): the view shown in `side.tab` (`tiles`, `screens` or
  `mobile`), each section's fold, A–Z, height and whether it is a pane of its
  own in `side.sec`, and the mobile screens open as tabs in `side.mobileTabs`,
  a list of ids. (Before D405 the mobile group's fold was `side.mobileFolded`.)
- The person's **tab groups** (D434) are `side.tabGroups`:
  `[{id, name, icon?, tabs, open?, listed?, shut?, last?}]`. `tabs` are screen
  ids of any kind in the group's order, closed ones too; an id is in one group
  at most, and one nothing answers to is skipped. `open`: unfolded in the tabs;
  `listed`: in the sidebar, in the folder holding the item `#tabs:<id>` or else
  in the list; `shut`: folded there; `last`: the screen of it shown last.
  `tabOrder` keeps a group's ids side by side, so a client that knows no groups
  shows the same tabs in the same order; an order it saved leaves the group
  where its first tab stands. **Pinned** (D436): a tab by its id in
  `side.pinnedTabs` (one in a group counts for nothing there), a group by
  `pinned: true` of its own; `tabOrder` has them first.
- The tiles **pinned in the top bar** (D437) are `side.pins`:
  `[{path, x?, y?, w?, h?}]`, in the bar's order. `x`, `y`, `w` and `h` are where
  the tile's window was last put and how large, in the shell's own px, absent
  until the person moved or resized it; a reader keeps the window inside its
  page. An entry whose tile isn't listed for the person now is kept, and shown
  nowhere.

### Screens a plan writes (D362, D363)

A person's workspace agent proposes screens as lines of a plan
(`screen.new`, `screen.layout`, `screen.set`: delegation.md §Screens). A
line on the person's **own** screen is applied by xbind itself, when that
person approves it: under the bucket's lock it reads the `layout` pref,
changes that one screen (or adds one), writes it, and publishes the `prefs`
event for `root`/`layout` **with no writer id**, so every open client of the
person reloads — the tab that approved included. xbind writes only what the
clients' own writers write (the shell's new screen, its Tiled tree as
`tiling.js` draws it, the mobile writer's cards; `hack/screen-layout.test.mjs`
holds the Go port to them): a new web screen goes after the last web screen
(the tab order lists it last), a new phone screen last; a layout without a
web screen gets the Home first (as the mobile writer does); `active` never
changes otherwise. An org's screen or the workspace default is written
through `PUT /screens/org` (with the `rev` the line was described at) or
`PUT /screens/default`, as the approving person.

**The stale-save rule** — what every client author must know. A client
that has not reloaded yet saves its whole stale layout, which would undo
the line. So xbind remembers each line it applied (in memory: at most 32 a
person, 24 h each; a restart forgets them) and looks at every
`PUT /prefs/layout` of that person's own bucket while they have any.

Who has seen a line is decided by **reads**, never by what a save holds. A
`GET /prefs` or `GET /prefs/layout` of the person's own bucket by their own
session (not a tile's, their agent's, a terminal's, the owner token's as a
bearer, a view-as or a preview) is noted on every line they have: by its
`X-Prefs-Writer` when the read carries one — that client exactly, so send
the **same id on the layout's read as on its write** — else by its login
(a browser login: every tab of it; the app: its enrolled device; a login
with the owner token, and `--no-auth`: the person). A line keeps its 16
newest readers; one dropped counts as not having read it. A save by writer
`w` under login `k` **has seen** a line when `w` read the layout since, or
when `k` did and the plan's apply ended more than 5 s before the save (a
login's read says that some tab of it reloaded, not which: in those first
seconds an older shell's save already on its way is not excused by
another tab's read). Times are from the end of the plan's whole apply, not
of the line: the page that pressed Apply acts once Apply answered.

On a PUT, per line, oldest first, for the body's screen of the line's id:

0. a write with no writer id and no session of a person's (a script, `bx`
   with a token) is a tool's deliberate write, never a client that is
   behind the layout: it is treated as one that has seen the line;
1. the client has seen the line → the body stands (a body without the
   screen: the person closed it; the line is forgotten);
2. it has not, and the body lacks the screen: the line made it → it is
   added; the line changed one → the person closed it, the line is
   forgotten;
3. it has not, and the body's screen is exactly what it was before the
   line (as JSON values) → the line's result is put in its place;
4. it has not, and the screen differs from that: within 60 s → a save
   already on its way: the result in its place, with any tile the body's
   screen has that neither the before nor the result has (a tile just
   opened there); later → the person's own edit stands, and that client
   has seen the line from then on (its writer id, or its login when it
   sent none).

A body xbind did not change is stored byte for byte and its `prefs` event
carries the writer as ever. A body xbind changed is stored merged and its
event carries **no writer id**, so the tab that wrote it reloads too.
Nothing else about `PUT /prefs/<key>` changes: no other key, no tile's
bucket, no other person's.

So: reload the layout on a `prefs` event whose writer is not your own, as
every shell since v0.3.62 does, and send your writer id on that read as on
your writes — then every save after it stands. A client that sends none is
known by its login (the app: by its device): once any tab of that login
has read the layout, the login's saves stand from 5 s after the apply's
end; one in those seconds is judged as not having seen the line. A client
that has not read since the line: a save without a screen the line made
gets it back; one with the screen as it was before gets the line's
result; any other change to it within 60 s gets the result plus the tiles
it opened, and a later one stands.


## Branding, native runtime, workspace settings, chrome, defaults

```
GET    /branding                  authenticated. {title, icon, hasIcon} — the
                                   workspace's branding (D76): title replaces
                                   "workspace" in the shell header and the
                                   tab title ("<title> — xbin"); icon is a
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
