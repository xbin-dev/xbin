# Protocol: tiles — listing, creating, templates, lifecycle

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
the component list and tile assets, tile icons, creating and cloning
tiles, builtins and templates, lifecycle (disable, offload, remove…) and
tile reports.

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Components and assets

```
GET    /components                 any. [{path, scope, runtime, hasIndex,
                                   title?, icon? (what the tile calls
                                   itself, D194: the manifest's title —
                                   control and bidi characters out, at most
                                   80 characters — and icon name, absent
                                   when none; show them beside the path,
                                   never instead of it),
                                   iconImage (the content tag of the
                                   tile's picture, §Tile icons: its own
                                   icon.svg or icon.png, D368, or when it
                                   has no usable one the fallback xbind
                                   draws from its title, D369; absent only
                                   from an xbind before D369, and then
                                   when the tile has no icon; the tile's
                                   icon name stays in icon), iconOwn?
                                   (true: the picture is the tile's own
                                   file),
                                   state? (lifecycle; absent = enabled),
                                   roles, uses, deps, manifestError,
                                   agent? ("off" | "read": the manifest's
                                   "agent" key, when it narrows what a
                                   person's workspace agent may use of the
                                   tile's API; absent = full),
                                   chrome? (trusted chrome — bx-frame does
                                   not sandbox these: root, shell, shipped
                                   tiles/organisations, admin-approved tiles),
                                   chromeRequested? (the manifest says
                                   chrome: true but no workspace admin
                                   approved it — it runs sandboxed; D118),
                                   sandbox? (extra iframe/CSP sandbox tokens
                                   the tile's grants unlock — cap:open-links
                                   → allow-popups allow-popups-to-escape-
                                   sandbox, ND11; bx-frame appends them),
                                   native? ({entry, pack?}: the tile's
                                   native app UI module, tile-relative —
                                   its runtime document is /c/<path>/
                                   ?native=1 — and its current pack's hash
                                   once xbind has computed it (D349; never
                                   computed for this listing); absent when
                                   none, and on chrome),
                                   mobile? ({screen?, card?, screens?,
                                   files?, problem?}: the usable part of the
                                   manifest's "mobile" key — the card entry,
                                   the card size {span, rows, min?, max?}
                                   (rows "auto" or 1–8), inner screens
                                   [{route, title, icon?}], pack files —
                                   and what was left out, in words (D348);
                                   absent when the manifest has none),
                                   origin? (--tile-assets=origins only: the
                                   tile's own origin, e.g.
                                   https://t-<id>.tiles.example.com — bx-frame
                                   frames the tile's workspace URL, which the
                                   server sends there, with allow-same-origin
                                   and no credentialless, and talks to it with
                                   that postMessage origin)}]
                                   The entry of a tile with deployments (a
                                   deployment record: live reload paused, or
                                   a deployment beyond main) gains
                                   deployments: {primary, pinned, protected},
                                   the same for every caller who sees it
                                   (pinned: its primary doesn't follow the
                                   work tree; no other deployment's name, no
                                   count); runtime, hasIndex, native, chrome
                                   and template then describe the primary's
                                   code (its checkpoint while pinned), roles,
                                   uses, deps and manifestError the work
                                   tree, and origin is the primary's.
                                   Deployments are never rows.
                                   The entry of an imported tile
                                   (docs/imported-tiles.md) gains import:
                                   {spec, version, update?, held?} — the
                                   source as people read it, the tag its
                                   main runs or the commit's first seven
                                   digits, update: true when a newer one is
                                   known, held: true when updates are held
                                   — the same for every caller who sees it;
                                   its roles, uses and deps are then the
                                   import's (what the code its main runs
                                   declares, with what a filled directory
                                   adds), and its empty directory is no
                                   manifestError.
                                   The entry of a tile whose primary's code
                                   asks for a "partition", or whose
                                   recorded partition mode has one, gains
                                   partition: {state: partitioned |
                                   unpartitioned | pending | invalid, user,
                                   global (the recorded mode), request?:
                                   {user, global, declined} (what the code
                                   asks when it differs: pending, or kept
                                   by a tile manager — declined), note?
                                   (while pending: the code's
                                   partitionNote, trimmed — the tile's own
                                   words, sandbox-writable: show it as
                                   text, attributed to the tile)} and, for
                                   an invalid request, partitionError (also
                                   in manifestError). A tile with a
                                   recorded mode whose code's xbin.json, or
                                   whose mode record, can't be read is
                                   invalid too, with partitionError saying
                                   so (user and global: the recorded mode,
                                   both false when the record can't be
                                   read). Both are absent for every other
                                   tile.
                                   The entry of a tile whose primary
                                   backend is building, starting or failed
                                   gains backend: {state: building |
                                   starting | failed} (D196) — what a
                                   window opened mid-build shows before the
                                   next event; absent while it serves or
                                   sleeps
GET    /components/<path>          any. {component, apiDoc: <API.md text>}
                                   (component as above, native included)
GET    /tile-assets                any (read-filtered); ?component=<p> for one.
                                   The tile asset report:
                                   per sandboxed tile, what strict tile asset
                                   gating refuses — {mode, tiles:[{component,
                                   injectFalse?, files, findings:[{file, line,
                                   col, kind: html-attr|importmap|css-url|
                                   js-import|js-string|inject-false|base-tag|
                                   symlink-escape, ref, target, breaks:
                                   ""|tokens|strict, fix (the relative URL bx
                                   fix assets writes; "" = by hand), note}],
                                   truncated?, breaking:{tokens, origins}}]}.
                                   Only tiles with findings unless
                                   ?component= (404 if unknown/unreadable).
```

## Tile icons

A tile's icon is a file at its root: `icon.svg`, or `icon.png` — the SVG
when both are there ([elements.md](/docs/elements.md#tile-icon) has the
rules for authors). xbind never serves that file: it checks it, draws the
SVG with resvg compiled to WebAssembly and run inside xbind with no access
to anything (no files, no network, no fonts; a memory cap and a time
bound — D368; the owner has not confirmed this renderer yet), or decodes
the PNG, and serves PNGs it encoded itself, at a fixed set of sizes.

Every tile has a picture (D369). A tile with no usable icon file gets
the **fallback**, which xbind draws from the tile's title alone: a
concrete-grey plate (`#666A7E`) with one white block capital — the first
letter or digit that starts a word of the title (the manifest's `title`,
or when it has none the last part of the tile's path, the name the shell
shows), folded to A–Z or 0–9 (`Ø` → O, `É` → E), or `?` when there is
none. It is a placeholder that reads as "not finished": its letter
collides and its grey claims no kind ([tile-icons.md](/docs/tile-icons.md#a-tile-with-no-icon)).
No file of the tile is read for it, and its tag is the letter's and the
design profile's version: a new title is a new tag, and tiles whose
titles start alike share one picture.

`iconImage` on a `/components` row is the content tag of what
`/tile-icon` serves for the tile — its own icon's, or the fallback's —
on every row; `iconOwn: true` when it is the tile's own file (absent for
the fallback). It changes whenever the file or the title does (and when
xbind changes how icons are drawn): re-read `/components` on the tile's
change event. A row without `iconImage` comes from an xbind before D369:
show what you showed before (the manifest's `icon` name, or nothing).

**Drawing one** (every client): `<img src="/api/xbin/tile-icon?tile=<path>&size=<n>&v=<iconImage>">`,
`n` the smallest served size at least the drawn size times the device
pixel ratio. The picture is a full square plate: drawn edge to edge,
square corners, no border, background or rounding of the client's,
never tinted or recoloured (a disabled tile is dimmed by the client,
never repainted grey); nothing is drawn over it but a badge on its
top-right corner where a surface already shows one. Send
`ground=night` on the dark theme.

```
GET    /tile-icon?tile=<t>&size=<px>     whoever sees the tile's row in
       [&ground=day|night][&v=<tag>]     /components (the same rule: chrome
                                         to everyone, else read on the tile
                                         or a code grant on it; a person's
                                         workspace agent not for a tile its
                                         organisation keeps it out of; an
                                         element principal — a tile's frame,
                                         terminal or backend — its own tile,
                                         and beyond it what its person reads
                                         or a grant gives: a backend's
                                         instance token, its own tile only).
                                         The icon as image/png, size one of
                                         16, 24, 32, 48, 64, 96, 128, 180,
                                         256, 512 — ask for the smallest at
                                         least what you draw (180: a
                                         60-point icon at 3x). The PNG is
                                         xbind's encoding of the pixels: no
                                         chunk of the tile's file is in it.
                                         ground: the theme it is drawn for,
                                         day (absent) or night; today both
                                         are the same picture — an SVG may
                                         later be drawn with one named ink
                                         colour swapped for night, and the
                                         ground is already in the URL and
                                         the ETag so nothing changes for
                                         clients then; an icon.png is the
                                         same on every ground.
                                         Caching: with v= naming the icon's
                                         current tag (the row's iconImage),
                                         Cache-Control: private,
                                         max-age=31536000, immutable — the
                                         URL changes when the icon does;
                                         without v=, or naming another tag,
                                         private, no-cache. Always ETag
                                         "<tag>-<ground>-<size>" (If-None-
                                         Match answers 304), X-Content-Type-
                                         Options: nosniff and a CSP that
                                         lets nothing run. 400 a size not
                                         listed, a ground not day or night.
                                         404 {error: "no such tile"} for a
                                         tile that doesn't exist AND for one
                                         the caller may not see — answered
                                         before anything of the tile is read.
                                         A tile the caller sees is always 200:
                                         its own icon, or the fallback when it
                                         has no usable one (why not: /tile-
                                         icon/check, /tile-status); before
                                         D369, 404 {error: "no icon: <why>"}.
                                         503: xbind can't draw icons now.
GET    /tile-icon/check?tile=<t>         as GET /tile-icon. What xbind makes
                                         of the tile's icon, drawing it when
                                         it isn't drawn yet — what `bx icon`
                                         prints: {tile, file? (the file
                                         found), tag?, problem? (why it is no
                                         icon), findings?: [{rule, level:
                                         error | note, line?, message}] (an
                                         SVG's: an error refuses it, a note
                                         says what draws nothing), sizes,
                                         bytes? ({"16": n, …}), ms? (making
                                         it), limits: {files, svgBytes,
                                         pngBytes, pngMin, pngMax,
                                         pngRecommended, svgElements,
                                         svgDepth}, and the design system's
                                         word on it (D369, tile-icons.md):
                                         profile: {name, version, guide,
                                         brief} (the docs' paths), design:
                                         [{rule, line?, detail?, message}]
                                         (the profile's rules the icon
                                         breaks — message is the profile's
                                         sentence on what to change; advice:
                                         the icon is served all the same;
                                         [] = clean), plate? (the plate's
                                         name), coverage? (% of the plate the
                                         pictogram covers at 32 px),
                                         neighbours?: [{tile, tag, pixels,
                                         need, plate}] (the five icons of
                                         other tiles the caller may list
                                         nearest it at 16 px: pixels apart,
                                         and how many it must be), fallback?:
                                         {char, tag} (shown while the tile
                                         has no usable icon of its own)}.
                                         200 whether or not there is an icon.
```

Which file: the one the tile's pages are served from — its work tree, or
the checkpoint its primary is pinned to while live reload is paused, an
imported tile's version (an import has an icon once its `main` runs a
version with one; a pending import has none), a system component's
release. It is opened as `/c/` opens files: beneath the tile, never
through a link that leaves it (`icon.svg is a link that leaves the
tile`), never a FIFO or a directory (`not a regular file`). It is found
when asked for and drawn on first use; a save in the tile is seen at the
next request. `GET /tile-status` carries `icon: {file, tag, problem,
design}` for a tile that has an icon file ([runtime.md](/docs/protocol/runtime.md)).

**The design profile** (D369, "Section plates";
[tile-icons.md](/docs/tile-icons.md) is the guide): an icon.svg is
read against the profile's static rules (the grid, the plates and
their tones, the shapes, how heavy) and, when it passes them, its
drawing against the render checks (how much of the plate it covers, how
far it is at 16 px from the fallback's letters and from the icons of the
other tiles the caller may list); an icon.png gets the render checks
only, its plate taken to be the plate colour nearest its corner pixel.
Safety refuses; design advises: a design finding never stops an icon
from being served. A tile's icon is compared with other tiles' icons
only when it is checked — `distinct` is the check's, not
`/tile-status`'s, so a tile installed later never changes what an
existing tile's status says — and never with an icon that is the same
file (the instances of one template share their template's icon).

## Creating tiles, builtins and templates

```
POST   /create                     owner/admin, a user creating a tile
                                   they will own, or an element granted
                                   target "xbin" at role writer (workspace
                                   management). body {path, runtime?,
                                   title?, expose?, owner?} → {path, files,
                                   owner?}. owner: "org:<id>" creates the
                                   tile OWNED by that org — gated by the
                                   org's Create knob / org admin (elements
                                   still need the xbin:writer capability).
                                   Non-admin humans (directly, or driving
                                   an element) get 403 when the path is
                                   reserved (tiles/…, root, shell, a ':'
                                   in any segment), inside a scope the new
                                   owner doesn't own, or still carries
                                   leftovers of a removed tile (grant
                                   rows, bindings, vault, others' access
                                   entries, a deployment record or
                                   checkpoint store; and, at the path or
                                   under it, a deployment's vault,
                                   registrations or data, a partitioned
                                   tile's partition mode record or its
                                   people's partition data — listed in the
                                   error; the path's owner is exempt:
                                   the person themselves, or an admin of
                                   the owning org — not a member with
                                   Create);
                                   creation by anyone drops a deployment
                                   record left at the path, so the new
                                   tile starts with plain live reload; D82,
                                   docs/auth.md §Creating tiles. Default:
                                   the human creator becomes
                                   user-owner, admin/automation →
                                   workspace-owned. Under the org-only
                                   tile-creation policy (/defaults, D52) —
                                   or the account's noPersonalTiles (D88) — a
                                   non-admin's "user:" owner is refused and
                                   an empty one resolves to their single
                                   Create org. Same scaffolder as `bx
                                   new`; never overwrites. Clone/imports
                                   take the same owner? and assign the
                                   same default ownership. Every creator
                                   (admins too, every creation route) gets
                                   409 for a path nested with an existing
                                   component, or whose scope data key
                                   ("/" → "~") another scope has — e.g.
                                   apps~x beside apps/x, or workspace
                                   (D118, docs/resources.md). Every
                                   creator, admins included, every
                                   creation route (and `bx new`'s local
                                   write): 403 "can't create <path>: '+'
                                   isn't allowed in tile names (it names
                                   a tile deployment in URLs,
                                   /c/<tile>+<name>/) — pick another
                                   path" for a '+' in any segment (D127j).
                                   A directory already named with '+'
                                   keeps resolving (an exact match wins)
                                   but can't get deployments.
                                   The directory is made (or found)
                                   beneath the workspace following no
                                   link, and each file by an exclusive
                                   create that follows none: a name that
                                   is there, a link included, is left as
                                   it is. A symbolic link (or a file) on
                                   the way to path → 400 "<path>: a
                                   symbolic link or a file is on the way
                                   to it — nothing is created through
                                   it", for every creator. A directory
                                   already at path with files in it that
                                   isn't a tile becomes a tile only for
                                   an admin, unattributed automation, the
                                   path's recorded owner when that is the
                                   person, or an admin of the org that
                                   owns it; anyone else (an org member
                                   with Create who isn't its admin too)
                                   → 409 "can't create <path>: a
                                   directory with files in it is there,
                                   and it isn't a tile — only a workspace
                                   admin can make a tile of a directory's
                                   files; pick another path" (an empty
                                   one is fine). /templates/new and
                                   /builtins/import answer the same 409
                                   (/templates/new to a person's agent —
                                   a delegate's call, the dry run it is
                                   shown — says "can't create <path>:
                                   the place is taken — pick another
                                   path", naming nothing of what is
                                   there).
                                   Every creation route (/create,
                                   /clone, /git/import, /templates/new,
                                   /builtins/import): one creation at a
                                   path at a time — a second at a path
                                   nesting with one under way → 409
                                   "can't create <path>: another creation
                                   at that path is under way — try again
                                   when it is done". A failed creation
                                   removes what it made, never what was
                                   renamed into its path meanwhile.
                                   The same, every creator and route:
                                   403 for a '~' in any segment and for
                                   a path whose storage name another
                                   path owns or several contest;
                                   movedAside in the answer when a
                                   removed tile's runtime state was
                                   moved aside — §Tile names.
POST   /clone                      same authority as /create (the
                                   ownership path rule; the deputy clamp applies)
                                   + the human must have READ on `from`
                                   (copying is reading). body {from, to,
                                   owner?}
                                   → {path, from, rewritten, pendingGrants}.
                                   Forks a component: copies it (git history
                                   included; a nested tile that was set
                                   apart and the human may not read is
                                   left out, protocol/code.md), rewrites old-path references
                                   across its files, registers it fresh; a
                                   template instance's copy gets its
                                   manifest's merge driver for its own path
                                   (docs/overview/03-components.md §Templates).
                                   Secrets/resource data are NOT copied;
                                   unresolvable uses reject the clone.
                                   The source is read by descriptor,
                                   following no link: a symbolic link is
                                   copied as a link (its target as it
                                   reads), FIFOs, sockets and devices are
                                   left out, and an entry that changes
                                   under the copy (a directory swapped
                                   for a link) fails it → 500 "copy
                                   failed: … changed while it was read",
                                   the copy removed. `to` is made by this
                                   call: 409 "<to> already exists" for
                                   anything there, 409 "can't clone to
                                   <to>: a symbolic link or a file is on
                                   the way to it …" for a link on the way.
GET    /builtins                   any. optional tile catalog
                                   [{name,title,description,defaultPath,installed}]
POST   /builtins/import            same authority as /create, checked on
                                   the resolved target (path? or the tile's
                                   defaultPath). body {name, path?, owner?}
                                   → {path, files, pendingGrants}
                                   — installs an
                                   embedded tile (docs/overview/14-lifecycle.md §Getting code in).
                                   A retired tile (`devbox`) → 410 {error}
                                   saying what replaces it.
GET    /builtins/updates            any. builtins (scaffold + imported tiles) with
                                   a newer embedded version. [{id,installPath,
                                   fromVersion,toVersion,adopted,files:[{path,
                                   status,note?}],clean,conflicts}] (docs/overview/14-lifecycle.md §Keeping code fresh).
                                   A file is read as the file at its path:
                                   a symbolic link (anywhere on the path),
                                   a FIFO, socket or device, a directory, a
                                   file over 32 MiB, or a file inside a
                                   component nested in the unit that the
                                   unit doesn't ship is never followed or
                                   read — it is a "conflict" whose note says
                                   why ("apps/chat/index.html is a symbolic
                                   link: not read, and no update writes it").
                                   Files are hashed as a stream; one listing
                                   runs at a time (a caller during one gets
                                   its result; 503 past 30 s).
POST   /builtins/update             xbin:writer. body {id, mode:
                                   replace|merge|safe|pr|pin|unpin, pin?}. replace
                                   overwrites, merge 3-way-merges (git merge-file);
                                   both → {files, notes?} and re-record provenance
                                   eagerly. safe (D248) never loses a local
                                   edit: merge's plan, written only when every
                                   file merges cleanly → {applied: "updated",
                                   files, notes?}; a missing essential page is
                                   installed where nothing is → {applied:
                                   "installed", files}; a file deleted here
                                   stays deleted while upstream didn't change
                                   it; where anything would conflict
                                   (markers, upstream removing a file edited
                                   here or changing one deleted here, a file
                                   no update reads) nothing is written and
                                   the update is filed as "pr" files it →
                                   {applied: "proposed", pr, conflicts}; an
                                   adopted copy is always filed so. pin (safe
                                   only): the update as approved — one that
                                   no longer holds writes nothing (409); a
                                   file changed while it is written stops it
                                   there (409, naming what was written
                                   before). One update of a unit at a time,
                                   every mode (safe, replace, merge, pr, the
                                   proposal's recording, pin): another
                                   holding it past 30 s is 503. The pin
                                   holds the recorded base too. A pinned unit,
                                   one with no update, one not installed: 400
                                   with why. A workspace agent's
                                   builtin.update line applies this mode
                                   (docs/protocol/delegation.md). No mode adds, removes or changes a
                                   tile's mode request, each xbin.json's
                                   top-level "partition" (any key case, as
                                   xbind reads it — docs/partitions.md):
                                   replace writes the INSTALLED value (present,
                                   absent or its list, spliced where the
                                   installed file has it; from the builder's
                                   own side of conflict markers an earlier
                                   merge left; for a file that doesn't parse,
                                   the mode xbind last read from the tile —
                                   and when even that is unknown the manifest
                                   is left as it is and the update stays
                                   offered); merge and "pr" undo upstream's own
                                   change to the key before git sees it, so
                                   the builder's line merges untouched. notes
                                   (absent when empty) name each manifest
                                   where upstream asks otherwise ("…/xbin.json:
                                   partition kept as installed (<ours>; upstream
                                   asks <theirs>): edit it deliberately to
                                   request a switch") — replace whenever it
                                   does, merge and "pr" when upstream changed
                                   the key — and a "pr" proposal's message
                                   says so too. No mode reads or writes
                                   through a link or opens a FIFO: merge
                                   and "pr" leave such a file (and a file
                                   in a nested component) as it is and note
                                   it, and the update stays offered;
                                   replace puts upstream's regular file in
                                   place of a link or a FIFO at a file's
                                   path (never following it) and leaves a
                                   file beneath a link, a directory, or a
                                   nested component's file, noted — and a
                                   link or FIFO it replaced is noted too.
                                   What merge and replace leave alone keeps
                                   its recorded base, so the update stays
                                   offered for those files only (a later
                                   merge never re-merges a merged one).
                                   Each file keeps its permission bits (a
                                   new one is 0644); each is written beside
                                   itself and renamed in; merge writes a file only
                                   while it is what merge read (a file
                                   changed meanwhile stops the merge there:
                                   400 naming it and the files written
                                   before) and never rewrites a file it
                                   leaves as it is. mode "pr" (D49) writes NOTHING:
                                   the update is filed as a change proposal
                                   against the tile → {pr:{target,number,…}} —
                                   the tile's own plane reviews and `git am`s
                                   it, and provenance refreshes only when the
                                   PR closes merged. When upstream changed
                                   nothing but a partition there is nothing to
                                   propose: "pr" answers {files: [], notes}
                                   instead and records the version as applied
                                   (the tile's files are what a merge would
                                   leave). Idempotent per embed
                                   version; a newer embed auto-withdraws the
                                   stale open proposal. Such PRs carry
                                   kind:"builtin-update" + builtin/toVersion/
                                   toHash in their meta; closing one merged
                                   is a person's call, and records only
                                   what the tile then holds
                                   (docs/protocol/code.md POST
                                   /code/pr/state). Never touches
                                   template instances.
GET    /templates                   any. template blueprints (builtin ∪ workspace).
                                   [{id,source,title,description,defaultName,
                                   partition?,partitionSkipped?}] — partition:
                                   the mode new instances start in (the
                                   template block's "partition", e.g.
                                   ["user","global"]); partitionSkipped:
                                   "needs --isolate" when this xbind runs
                                   without isolation and won't write it. Both
                                   absent for a template that names no mode.
POST   /templates/new               same authority as /create on the
                                   resolved target; a workspace-template
                                   source also needs READ. body {source,
                                   path?, owner?, partition?} → {path,
                                   files, pendingGrants, partition?,
                                   partitionSkipped?, skipped?, notes?} —
                                   instantiates a template into a named copy
                                   (docs/overview/03-components.md §Templates).
                                   A workspace template's link, FIFO,
                                   socket, device or file over 32 MiB is not
                                   copied (never followed): skipped names
                                   each ("<rel>: a symbolic link"), notes
                                   says so, and the rest is copied with its
                                   executable bit.
                                   The copy's top-level "partition" is the
                                   template block's (docs/partitions.md) unless
                                   the body says "partition": false or xbind
                                   runs without --isolate; the answer carries
                                   partition (the mode written) or
                                   partitionSkipped ("opted out" | "needs
                                   --isolate"), both absent when the template
                                   names no mode. Without the default the copy
                                   asks for no mode at all. An xbind older
                                   than partitioned tiles refuses the
                                   partition field (400 "need {source, path?,
                                   owner?}"); it never writes a mode, so send
                                   the field only when opting out. A
                                   builtin-template instance gets a read-only
                                   `template` git remote (below), and its repo
                                   is SEEDED from the template's repo (D50):
                                   main = the template snapshot + one commit of
                                   instantiate rewrites — so `git fetch
                                   template && git merge template/main` applies
                                   upstream template fixes cleanly (shared
                                   ancestry; the builder picks what to adopt).
                                   The instance's xbin.json is the template's
                                   JSONC without the block (and the comment
                                   lines above it), its partition the line
                                   after "{" — in a workspace whose template
                                   repo this xbind created, the served one
                                   plus that line. Its repo names the merge
                                   driver for it (merge.xbin-manifest, bx
                                   template merge-manifest: where the line
                                   merge of the template's change conflicts,
                                   xbin.json merges by keys;
                                   docs/overview/03-components.md §Templates).
GET    /templates/updates           authenticated. → {instances:[{path,
                                   template, head, legacy}]} — instances whose
                                   builtin template gained snapshots they
                                   haven't merged (filtered to tiles the
                                   caller can read; all local git plumbing).
                                   legacy = pre-seeding instance (unrelated
                                   history): its FIRST merge needs
                                   --allow-unrelated-histories, then it's
                                   normal.
GET    /templates/{repo}/{rest...}  authenticated. Read-only dumb-HTTP git server for a
                                   builtin template's source repo, e.g.
                                   /templates/agent.git/info/refs. Each instance
                                   has it as its `template` remote, so a builder
                                   pulls upstream fixes: git fetch template &&
                                   git merge template/main. Its xbin.json never
                                   changes the "template" block (instances never
                                   carry it): a repo xbind creates has none (nor
                                   the comment lines above it), one
                                   an older xbind created keeps its own; a
                                   change to the block is a snapshot whose
                                   message says so (an empty commit when nothing
                                   else changed; trailer Xbin-Template-Block).
```

## Tile names

xbind keeps a tile's state under names derived from its path: its
**storage name** (`util.CompKey` — the path's first 24 bytes, "/" → "~",
and a 32-bit hash) names its vault, build, Go caches, env layer, terminal
layer, logs, run directory, cgroup leaves, archives, PRs and prefs
buckets; its **scope data key** (`util.ScopeKey`, "/" → "~") names a
scope's resource data. Neither is one-to-one, so each name has one owner
path. The table, `data/tile-names.json` (`"v"` first: 2; a table of a
newer version fails the boot closed, saying so), holds tiles and scopes —
their paths, the names recomputed at load — and a claim stays until its
path has been gone 30 days across a restart with nothing left under its
names and no inert directory to take them ([elements.md](/docs/elements.md)
§Tile paths and the names xbind keeps).

- Every creation route (`/create`, `/clone`, `/templates/new`,
  `/builtins/import`, `/git/import`), admins included, refuses a path at
  or beneath an inert directory — 409 "<path> is a directory not
  registered as a tile for its storage name" / "<path> lies inside <dir>,
  a directory not registered as a tile for its storage name: nothing is
  created in it until a workspace admin settles its name"; a path beneath
  one inside a tile is that tile's tree — and a path whose storage name
  another path owns or several contest: 403 "can't
  create <path>: its storage name <key> … is <the owner, or "another path"
  when the caller can't read it>'s — pick another path" (409 with the same
  text for the loser of two creates racing for one name: the route claims
  the name right before it writes). A '~' in any segment of a new path is refused at
  once, like '+': 403 "can't create <path>: '~' isn't allowed in tile names
  ("/" and "~" map to one data key) — pick another path".
- **Re-creating at a removed tile's path.** Unless they are the creator's
  own (the person the path's owner entry names; of the nested tiles under
  it, those whose owner entry names that person), the route moves the
  runtime state left under the names of the path and of every path under
  it that holds one (a nested tile the new tree may bring back) — terminal
  layers,
  their directories' layers, env layers, builds, Go caches, logs, people's
  prefs buckets (main's, directories', deployments'), and the tile
  sandboxes their managers defined (stopped; their definitions dropped
  from `data/sandboxes.json` into the aside directory's `sandboxes.json`,
  their state with them) — to `.xbin/aside/<UTC time>-<key>[-<n>]/`, each
  under its workspace-relative path, beside a `moved.json`, and says so in
  its answer: `movedAside: {dir, path, time, moved: [<workspace-relative
  path as it was, or data/sandboxes.json#<tile>>], kept: [<the removed
  tile's vault, resource data, PR and backup records left in place>]}`.
  **A refused creation changes nothing** — this one included: every route
  checks what it can before it claims, and one refused (or failing) after
  the claim and the move — a clone whose uses don't resolve, a repository
  that isn't a tile, a move that fails, a scaffold, builtin or template
  whose write fails midway (ENOSPC, EIO) — removes what it wrote
  (everything in a directory the route made; in one that was there, only
  what is new), puts back the removed tile's deployment record and journal
  it reset (D119i) and what it moved aside, brings parked sandboxes back
  and drops its claim; only what could not be put back is said, as
  `movedAside` in the error answer. Every terminal layer that moves is held while it moves (its
  sessions ended): one that hasn't let go within 5 s — 409 naming the
  layer (`.xbin/term/<key>`), try again.
  xbind never deletes anything in `.xbin/aside/`. Vault secrets, resource
  data and the other leftovers refuse a member (403, as before); an
  admin's create keeps them.
- A directory the scan finds is **inert** when its storage name another
  path owns; when it shares one with other paths none of which held it
  (contested: also at the first boot with no table, for tiles that already
  share one — no scan order and no later route picks a winner, only an
  admin's assignment); when it is spelled with a '~' the table doesn't
  know; when it is new and its path is over 1 KiB; when its name is new to
  it and xbind keeps state under that name no claim explains (a vault, a
  terminal layer, a build, resource data … — `unexplained`); or when it
  lies inside such a directory. No component: every plane answers 404 for
  it and beneath it — `/c/`, frame tokens, sessions, its backend, vault,
  resources, its parent's checkpoints and deployments — never as the tile
  it sits in. `GET /alerts` carries one alert of kind `tile-name` per such
  directory, for admins and the readers of the tile it sits in; `GET
  /components/<path>` answers 404 with the reason.
- A directory inside a tile is no tile and claims nothing: a terminal
  session there keeps its layer, and a frame of a sub-path its prefs
  bucket, under `util.DirKey(tile, path)` — the tile's storage name, `+`,
  and 32 hex digits of SHA-256 of the full path — which no other path can
  share. A layer an older xbind kept for a directory (under its storage
  name) is never mounted again: the directory's terminal starts on a fresh
  layer once, the old one stays on disk.
  `GET /backups?component=`, `POST /restore` and `POST /lifecycle` answer
  409 for a path whose storage name is another's. A restore (and the
  restore that brings an offloaded tile back) claims the path's names, and
  the scope data key when the archive roots a scope, before it stops the
  tile or writes anything — a path with no claim is a restored tile's, not
  a newcomer's; the `~` rule for new names is not asked of it. 409, with
  nothing stopped or written, when another path holds either name, the name
  is contested or may be a tile's in an unread pending directory, the
  archive roots a scope and another registered tile or scope has the same
  scope data key by another spelling, or the path lies inside an inert
  directory. A restore that fails afterwards drops what it claimed. A
  creation route's claim whose storage name could be one of a tile in an
  unread pending directory is refused, 409 "not yet".
- **Pending directories.** The first boot (no table) is one scan, the
  first whose workspace root opened, and writes the table. A directory a
  scan can't open or list for a reason that says nothing (EIO, EMFILE,
  ENOTCONN — every errno but ENOENT, ENOTDIR, ELOOP, EXDEV, EACCES, EPERM
  and ENAMETOOLONG) is pending, kept in the table with why and since when:
  nothing beneath it is registered that wasn't (a walked newcomer there is
  inert with `pending`), and the scan that reads one pending since the
  first boot (`unread`) admits what is beneath it as the first boot would.
  `GET /alerts` carries one admins' alert of kind `tile-name` while any
  is. A deployment URL into an inert directory
  (`/c/<tile>+<name>/<inert>/…`) is a 404 as the plain one is.

```
GET    /tile-names                 admin. → {refused: [{path, key, holder?,
                                   others?, tilde?, tooLong?, unexplained?,
                                   inside?, pending?, message}], claims: {comp,
                                   scope, contested} (counts), unexplained:
                                   [<path>] (state under a name no claim
                                   explains: at most 50 of the other stores,
                                   then at most 50 terminal layers),
                                   unexplainedLayers: <how many terminal
                                   layers no claim explains — most likely
                                   sub-directories' from before 2026-11-27>,
                                   aside: [{dir, path, time,
                                   moved, bytes, partial?}] (newest first;
                                   bytes counted over at most 200,000
                                   entries, partial past that), pending:
                                   [{path, why, since, unread?}] (the
                                   directories no scan could read, "." the
                                   workspace root; unread: not read since
                                   names were first kept — what is beneath
                                   it is admitted as the first boot would
                                   when it is)}; ?path=<p>
                                   adds path: {path, compKey, compHolder,
                                   scopeKey, scopeHolder, contest}. bx
                                   tile-names.
POST   /tile-names/assign          a workspace admin as a person (their
                                   session, bx, the root token, the admin
                                   console they drive; never tile code).
                                   body {path, force?} → {path, moved (in
                                   words), moves: {compKey?, from?,
                                   fromLive?, contest?,
                                   scopeKey?, scopeFrom?, scopeFromLive?,
                                   stores}, refused}. path owns its storage
                                   name (and, when a scope roots there, its
                                   scope data key), taken from its holder,
                                   from the paths contesting it, or free;
                                   what is stored under them becomes
                                   path's. While the holder is a registered
                                   tile or a live scope: 409 {error,
                                   moves}, spelling out what would move and
                                   that the holder stops being a tile —
                                   send force: true. 400 for a path that is
                                   no tile path (xbin/… included).
POST   /tile-names/release         the same callers. body {path} → {path,
                                   released: [<key> | scope:<key>],
                                   refused}. Drops every name path owns —
                                   for a removed tile whose state is gone
                                   or meant for whoever is given the name
                                   next (a directory that appears under it
                                   while state is left stays inert; a
                                   creation route takes it). 409 for a
                                   registered tile or a live scope. A
                                   contested name is never released: an
                                   assignment settles it.
```

## Lifecycle

```
POST   /lifecycle                  admin, the tile's user-owner, or an
                                   owning-org admin (D24: lifecycle is the
                                   owner's). body {component, state} — component
                                   lifecycle (docs/overview/14-lifecycle.md). state
                                   also takes `hidden` — disabled + kept
                                   out of sidebars/listings until unhidden
                                   (D42; refused while offloaded). state:
                                   enabled | disabled | offloaded | offloaded-full.
                                   A non-enabled backend is not spawned (the proxy
                                   returns 409 + an X-XBin-Lifecycle header);
                                   disabling stops a running backend now. Offload
                                   archives then frees local bytes (data, or +
                                   source/term-env for -full, which ends the
                                   tile's terminal sessions first — 502, nothing
                                   removed, if one won't end); enabling an
                                   offloaded component restores it. Offloading
                                   a partitioned tile is refused (409 "can't
                                   offload …", nothing archived or stopped;
                                   docs/partitions.md). State is in the
                                   overview's component list (state field).
                                   Lifecycle is the tile's: disabling, hiding
                                   or offloading stops every deployment;
                                   enabling starts the primary (an alwaysOn
                                   primary at once), a deployment beyond it
                                   by its own alwaysOn switch or on its next
                                   request. A change emits the bare reload as
                                   before and, for each deployment that isn't
                                   the primary, a deployments event {op:
                                   "reload", deployment}. A qualified name
                                   (<tile>+<name>) has no lifecycle (404).
                                   Offloading archives every deployment's
                                   data before removing anything; beyond main
                                   it frees the kv data, and file resources
                                   stay on disk. From the first archive to the
                                   end nobody writes to that data: its kv and
                                   blob requests answer 503 with Retry-After,
                                   and once the tile is offloaded its own writes
                                   are 409 until it is enabled, for what the
                                   archive has comes back over them. A backup of
                                   the tile that is under way is cut off after a
                                   while; 409 when something else has its
                                   backups (an erase of its keys).
                                   Every state but enabled also stops the tile
                                   sandboxes the tile manages (state kept), and
                                   an offload is refused 409 — nothing archived
                                   — while any of them holds state (an upper, a
                                   disk, a snapshot): offload can't carry it yet.
                                   {ok, state}; enabling an offloaded tile adds
                                   what its restore answers (POST /restore):
                                   deployments, sandboxesSkipped?, and
                                   dataErased? / dataMissing? when a sealed
                                   backup's data couldn't come back.
```

While a tile is `disabled` or `hidden`, a document of it — what a browser
loads as a page or a frame (`Sec-Fetch-Dest` document or iframe; without
Fetch Metadata, a directory URL or an `.html` file under a person's login
or the tile's own frame), at its bare URL or any of its deployments' — is
xbind's own page instead of the tile's: **409**, `X-XBin-Lifecycle:
<state>`, no-store, a sandbox CSP with no script, saying the tile is
switched off, that its terminals and agent sessions keep working, and who
switches it on again (D351). Its other files, and its HTML read as a file
(a fetch, a bearer, a code grant), are served as before. The workspace
chrome (`root`, `shell`), the essential tiles under `tiles/` and the
system components (`xbin/…`) never get the page.

## Deleting a tile

A tile manager deletes a tile in their own session (D351): it stops, what
is bound to it and every grant naming it are unbound and revoked
(recorded), every store xbind keeps under its path or a key of it moves by
rename into the holding area `data/deleted/<id>/` (`.xbin/deleted/<id>/`
for the stores under `.xbin` when `.xbin` is on another filesystem), and
its names are released: **the path is free at once**, and a new tile there
inherits nothing — no kv bucket, vault, data, deployment or terminal state,
agent history or job, lifecycle row or backup key. Nothing is destroyed at
the delete: until its **wipe** (D352, 7 days after the delete; below) the
tile is **restored in place**, and a workspace admin can download its
**recovery archive**. No backup destination is involved. Each step is
journaled first: a failure before the commit undoes everything, and a boot
that finds a delete left open undoes it and says so (`/alerts` kind
`tile-delete`). An older xbind never reads `data/deleted/`.

The routes are a person's own: a browser's, the app's, bx with a login or
the root token. A tile's backend, frame, terminal or agent session, cron,
bus, view-as and the workspace agent are refused (403) — the admin console
lists and restores through its frame under its person's login, never
deletes.

```
GET    /tiles/delete-preview?tile=P  a tile manager (a workspace admin, its
                                     user-owner, an admin of its owning
                                     org). What a delete does, read cheaply
                                     (no walk): {tile, refusal?, consumers,
                                     own, grants, people, names?,
                                     partitions, deployments?, jobs,
                                     sandboxes, imported?, backupKeys,
                                     stores, wipesAt, warnings, kept}.
                                     consumers/own: bindings to it and its
                                     own, [{consumer, slot, ref, provider,
                                     cap?, mine?, needsAdmin?, why?}];
                                     grants: either way, [{from, target,
                                     role, needsAdmin?, why?}] — needsAdmin:
                                     after a restore by the caller, only a
                                     workspace admin may put it back (why:
                                     POST /bindings' or /grants' refusal of
                                     them, in its words);
                                     warnings: ARCHIVER (it is the
                                     workspace's archiver), PUBLIC, PEOPLE'S
                                     DATA, IMPORTED, NO DATA OF ITS OWN,
                                     NEEDS AN ADMIN (names those entries);
                                     refusal: why this version can't delete
                                     it. 404 for no such tile.
POST   /tiles/delete                 a tile manager. body {tile, confirm,
                                     wipe?, confirmWipe?}: confirm is the
                                     tile's path (409 {error, confirm}
                                     otherwise). wipe: "now" — a workspace
                                     admin only (403), with confirmWipe the
                                     path again (409 {error, confirmWipe}) —
                                     begins the wipe at once (state wiping) —
                                     never on a plan's line (403). → {id,
                                     tile, state: deleted | wiping,
                                     wipesAt, wipeNow,
                                     unbound: {bindings, grants}, moved: [the
                                     paths moved], kept: [what stays
                                     elsewhere, and why]}. Refused with
                                     nothing done: a system component, the
                                     chrome or an essential tile (400); a
                                     tile holding other tiles, an offloaded
                                     one, a store on another filesystem than
                                     the holding area, a creation, delete,
                                     restore or partition switch under way
                                     on it, something that doesn't end and
                                     has one of its volumes (the error names
                                     it), a name another path holds (409);
                                     no such tile (404). Requests that are at
                                     its data, a backup and a seed of it get
                                     ten seconds at most and are cut off
                                     then. A failure
                                     after it began: 500, everything undone.
GET    /tiles/deleted                a workspace admin (every record) or a
                                     person recorded as one of the tile's
                                     managers when it was deleted (theirs).
                                     {deleted: [{id, tile, state: deleting |
                                     deleted | restoring | failed | wiping,
                                     at, by: {user?, owner?, via, plan?: {set,
                                     line, agent}} (plan: the act was a line
                                     of the person's workspace agent's plan
                                     they approved — protocol/delegation.md
                                     §Lines that disable or delete a tile),
                                     committed, wipesAt, wipeNow, owner,
                                     unbound, kept, partitions, backupKeys,
                                     stores, error?, restoreError?, wipe?,
                                     archive, postponed?}], unreadable?:
                                     {id: why} (admins)}, newest first.
                                     wipe (D352): {at, overdueSince?, state:
                                     scheduled | grace | wiping | failed,
                                     error?, nextTry?, failures?, keysGone?,
                                     began?, by?, steps?: {done, of}, shred:
                                     {viable, why}} — at is when it runs
                                     (scheduled, grace) or began (wiping,
                                     failed); grace: it was due when xbind
                                     started and waits 24 hours from that
                                     start; failed: a step failed (error),
                                     tried again at nextTry; keysGone: its
                                     keys are destroyed, its data
                                     unreadable whatever is left; shred:
                                     whether its holding roots' filesystems
                                     make an overwrite mean something, and
                                     why in words. archive: {available (the
                                     whole tile's, for this caller: a
                                     workspace admin while it is deleted),
                                     partitions (how many people's it
                                     holds), mine (the caller's own is in
                                     it), recipient (POST …/archive takes a
                                     GPG key: false in this version)}. postponed: [{by, days, from, to}].
                                     A person whose partition data it holds,
                                     neither admin nor manager, gets the
                                     record as {id, tile, state, committed,
                                     wipe: {at, state}, archive: {available,
                                     mine, recipient}, mine: true} — nothing
                                     of who did what, or of other people.
GET    /tiles/deleted/{id}           the same callers. The record, with its
                                     journal: [{n, op, store, from?, to?,
                                     done, undone?}] and, once its wipe
                                     began, wipeSteps: [{n, op, target?,
                                     done, note?, at?}]. 404 for one the
                                     caller may not see.
POST   /tiles/deleted/{id}/restore   the same callers. The tile back in
                                     place, in the lifecycle state it had:
                                     its stores moved back, its rows put
                                     back, its jobs (on as they were),
                                     registrations and deployment record read
                                     again, its names claimed. Bindings and
                                     grants, both directions, are OFFERED,
                                     not applied: {id, tile, restored,
                                     lifecycle, offer: {bindings, grants,
                                     admin?: [entries only an admin puts
                                     back]}, note} — each is re-applied
                                     through POST /bindings and POST /grants
                                     as the restorer, under their checks.
                                     Each binding and grant carries the
                                     verdict of those very checks for the
                                     restorer, now: may (the route would
                                     take it), and when not why (its words)
                                     and needsAdmin (a workspace admin
                                     may). A client preselects what may
                                     be, lists the rest apart, never
                                     ticked; the route stays the gate (an
                                     entry posted anyway is refused).
                                     409 while the path, its names or the
                                     place of one of its stores is taken (the
                                     record stays deleted, restoreError says
                                     why), or the record isn't deleted (one
                                     restore wins a race: {error, state};
                                     once its wipe began, nothing restores
                                     it).
```

The wipe and its routes — wipe now, postpone, the recovery archive and its
one-time download — what the archive holds, what a wipe destroys and what
"shredded" means where, and the page a deleted tile's path answers:
[protocol/tile-wipe.md](/docs/protocol/tile-wipe.md) (D352).

`POST /restore` (a backup's) of a path whose tile was deleted, with no
tile there since, is refused (409, naming the record): what is held is
newer than any backup. `GET /backups?component=P` leaves out every version
sealed under a backup key a deleted tile's record holds, and says how many
(`hidden`): a new tile at the path never lists or restores the deleted
one's archives (archives made before sealing carry no key, and are listed
as before).

The admin-only event `deleted-tiles` `{op: deleted | restored | wiping |
grace | postponed | wipe-failed | wiped, id, tile}` reaches workspace
admins' own sockets and the admin console's frame an admin drives (its
Deleted tiles tab follows it; never a non-admin's console, a terminal's
frame or view-as); the tile's frames get the bare `reload`, and `grants`
and `users` follow the unbinding.

People are told through their inbox (sender `xbin`, group
`xbin/deleted/<id>`, docs/protocol/notifications.md), each once: the
workspace's admins, the root token's inbox and the tile's recorded managers
at the delete (kind `tile.deleted`, "wiped on <date>", link
`c/tiles/admin/#deleted=<id>` for an admin, `xbin/deleted#deleted=<id>` —
the deleted tiles page, below — for a manager who is no admin, each row's
words naming that place and only the acts that are the reader's), a day
before the wipe (`tile.wipe-soon`,
important), when a wipe waits its 24 hours after a start
(`tile.wipe-grace`, important), on a failed wipe (`tile.wipe-failed`,
important, waiting on them; resolved once the wipe ends) and after it
(`tile.wiped`); each person whose partition data it holds at the delete
(`tile.deleted-mine`, link `xbin/partitions`, the row's tile the deleted
one: the page lands on its card, where they download theirs) and after the
wipe.

Where people do it (the surfaces, D351): the shell's tile menu, **Admin ▸
Delete…** (its managers; the plan from the preview before anything is
typed — what only a workspace admin may put back marked —, the path
typed, and for a workspace admin *Wipe now instead of in 7
days* with the path typed again), then a notice with **Undo** — a restore
that re-applies every offered binding and grant the person may, and says
which are left for a workspace admin — for as
long as the record stands; the admin console's **runtime → deleted
tiles** (`#deleted=<id>` opens a record: the link of xbind's inbox rows
about it, for an admin); **`/xbin/deleted`**, xbind's deleted tiles page
(protocol/core.md), for everyone — the place a tile's manager who is no
admin restores it once the Undo notice is gone: the records `GET
/tiles/deleted` gives them, each with the acts the routes above allow them
(Restore; Download my data where their partition data is in it; for a
workspace admin also Download…, Postpone… and Wipe now…), `#deleted=<id>`
opening one (the link of xbind's inbox rows and words for such a manager),
served by xbind alone, so it works whatever the workspace's shell; `bx
tile delete | deleted | restore | wipe | postpone | archive`
([bx.md](/docs/bx.md) §Deleting a tile).

## Tile reports

```
GET    /tile-report                      any signed-in user (read-filtered).
                                         {statuses:{<component>:{level,message,ts}}}
                                         — status tiles reported about themselves,
                                         for the shell's sidebar/tab indicators.
                                         (Distinct from /tile-status = runtime
                                         metrics, protocol/runtime.md.)
POST   /tile-report                      element (self) or owner (?component=).
                                         body {level:ok|info|warn|error, message?,
                                         transient?}. Sets this tile's persistent,
                                         self-clearing status (ok+empty message
                                         clears it); transient=true fires a one-shot
                                         notification instead. Publishes a `status`
                                         event. SDK xbin.Status/Notify; JS
                                         xbin.status/notify. Cleared on backend
                                         restart. Guidelines: workspace AGENTS.md.
                                         From a non-primary deployment's
                                         credentials: the same answer; kept for
                                         that deployment and sent as a
                                         deployments event, op status
                                         {deployment, level, message, ts,
                                         transient}, never `status`; GET
                                         /tile-report never lists it. It clears
                                         when that deployment rebuilds or a
                                         deploy swaps onto it; a reassignment
                                         exchanges it with the primary's.
                                         From a user partition's credentials
                                         (partitioned tiles, protocol.md §Authentication):
                                         kept for that partition, never the
                                         tile's status; its `status` event
                                         carries partition and reaches only
                                         that person (protocol/events.md); GET
                                         /tile-report answers such a caller
                                         its partition's own record for its
                                         tile (none: no entry), and never a
                                         deleted person's to one created
                                         later under the same id. Cleared when
                                         that partition's instance restarts
                                         or the tile's code rebuilds
POST   /tile-changed                     element (self): the tile's own backend,
                                         frame or terminal (a sealed component's
                                         backend only; anyone else 403). body
                                         {keys?: ["…"]} (≤ 32 keys, each 1–128
                                         characters of text) → {ok, queued}.
                                         The calling tile's data changed (D349):
                                         publishes a `tile-changed` event
                                         {keys?, deployment?} (protocol/events.md)
                                         to the people who can read the tile and
                                         the tile's own principals of the same
                                         deployment — never another tile's. A
                                         client that keeps the tile's answers
                                         (the xbin app's cards, docs/native.md
                                         §The changed signal) refreshes on it
                                         instead of polling; no keys means
                                         anything may have changed. From a user
                                         partition's credentials the event
                                         carries partition and reaches that
                                         person alone; from a non-primary
                                         deployment's it names the deployment and
                                         reaches who may open it (write on the
                                         tile) and its own principals. One event
                                         a second per tile, deployment and
                                         partition: calls inside the second are
                                         merged — keys united, none past 32 —
                                         and sent when it ends (queued: true);
                                         the last change is never dropped.
                                         Stores nothing. SDK xbin.TileChanged
```
