# Protocol: notifications — the inbox

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page: the **notification inbox** xbind
keeps for each person (D347) — the rows, their levels and states, the
routes a person's web shell and app read and change them with, the
`notifications` event, an app's sweep, the budgets and preferences, and
`POST /notify/resolve`, by which a tile says one of its notifications was
seen or no longer stands. How a tile sends one (`POST /notify`, the push
plane): [devices.md](/docs/protocol/devices.md) §Push notifications; the
SDK: [sdk.md](/docs/sdk.md) §Notifying a person.

Every notification a person gets becomes a **row** of theirs, whether push
is on or not and whether they have a device or not:

| Sender (`sender`) | What | Link |
|---|---|---|
| `tile` | a tile's `POST /notify` (a backend, a frontend for its own person, a person's partition) — everything the agent template sends, its model's `notify_user` too | `c/<tile>/<tile-relative link>` |
| `tile` | a tile agent session's `notify_user` through the door (D347; [agent-tools.md](/docs/agent-tools.md#notify_user)): that session's terminal's own `POST /notify`, to its person, kind `tile.notify`, in the session's group | `agent/<session>` |
| `xbin` | an agent session's permission request or question still unanswered 3 s later (`needs`), and its turn's end (kinds `agent.permission`, `agent.question`, `agent.turn`) — not the end (`end_turn`) of a turn whose own `notify_user` reached the person at `normal` or `important`: that row opens the same session, so one thing is said once (one that went `quiet` — asked so, lowered by a budget or the person's cap — or was refused leaves it as before; a turn that ends in an error or another stop reason is still said) | `agent/<session>` |
| `xbin` | a scheduled job's run: its end — every run's on `notify: always`, a failed or stopped one's (and one that waited) on `failures` — or that its agent waits (`needs`); a job switched off (kind `agent.turn`) | `agent/<session>`, or `agent-jobs/<job>` for a run without a session |
| `xbin` | xbind's partition and account notices (`tile.partition-*`, `account.credential`) and an imported tile's update notices — these ignore the person's caps, as they ignored a mute | `xbin/partitions`, `c/<tile>/` |
| `wsagent` | the person's workspace agent: a request or change set that waits (`agent.approval`, `agent.changeset`, `needs`; the row once it has waited 3 s — and, for one filed in the middle of the agent's turn, the push only after that turn ended: D383, [delegation.md](/docs/protocol/delegation.md) §To be announced), its question and its report (`agent.ask`, `agent.done`), in xbind's words | `xbin/agent#r=<id>`, `#cs=<id>`, `#c=<conversation>` |

A row's `link` is exactly its push's link: workspace-relative, the one
string the web shell and the app both open (below, *Opening a row*).

Toasts (`xbin.notify`), tile status dots, alerts and the decision strip
are not notifications and stay as they are. A non-primary deployment's
notifications are held as would-notify and make no rows.

```
GET    /notifications                   a person, their own. ?view=inbox|history|all, ?source=, ?tile=, ?group=, ?level=, ?needs=1, ?unread=1, ?cursor=, ?limit= → {items: [row], counts, cursor?, seq}; ?since=<seq>&limit= → the sweep {items, seq, more?, reset?, counts}
GET    /notifications/counts            a person, their own. → {unread, needs, important, badge, seq}
POST   /notifications/read              a person, their own. {ids} | {source?, tile?, group?} | {all: true} → {changed, counts, seq}
POST   /notifications/dismiss           a person, their own. the same selector → {changed, counts, seq}
POST   /notifications/restore           a person, their own. the same selector (history rows) → {changed, counts, seq}
POST   /notifications/<id>/read         a person, their own. they opened it → {row, counts, seq}; 404 not theirs
POST   /notifications/<id>/act          a person, their own. {action, count, text?}: they press one of its buttons (§Buttons) → {row, counts, seq}, 202 while the tile still works; 403, 404, 409 {error, code, row?}
POST   /notifications/page/dismiss      the person, or the shell they drive. the alert naming /xbin/inbox ends for them, for good → {ok: true}
GET    /notifications/prefs             a person, their own. → {sources, quietHours?, phoneQuiet?, caps, known}
PUT    /notifications/prefs             a person, their own. {sources?, quietHours?, phoneQuiet?} (replaces) → as GET
POST   /notify/resolve                  element: a tile (its backend; a frontend, terminal or person's partition for its own person). {ref | refs, user?, state?: resolved|read} → {ok: true}
```

**Who.** The person routes answer the caller's own inbox and nothing
else: a person in their own signed-in session — a browser's, the app's
(`Authorization: Bearer` with its device session), an enrolled device's —
or the root token, whose rows are those of the key `owner` (the push plane's
for it). A tile's credentials (frame, instance, terminal tokens), an admin's
view of someone (view-as, a preview) and a person's workspace agent are
refused (403). There is **no admin route into another person's inbox**:
reading someone's notifications is reading their mail. A workspace whose
inbox store can't be opened answers every route 503 (said in xbind's log);
its notifications are pushed as before.

## A row

```jsonc
{ "id": "n_0p6v3m8k4s2g000cq1x7",   // xbind's, time-ordered ("n_" + 20 of 0-9 a-v)
  "sender": "tile",                 // tile | xbin | wsagent
  "source": "apps/cal",             // what the caps go by: the tile for a tile's rows, else the sender
  "tile": "apps/cal",               // the tile it is about ("" / absent: the workspace's); an agent
                                    //   session's or job's tile for xbind's rows about them
  "group": {"key": "c=42", "title": "Plan the offsite"},  // the place inside the source (absent: none)
  "ref": "needs:42",                // the sender's key: a tile's collapseId, xbind's own collapse id
  "kind": "tile.question",          // today's push kinds, unchanged
  "title": "…", "body": "…",        // plain text: ≤ 120 / 1000 characters
  "link": "c/apps/cal/#c=42",       // workspace-relative (below)
  "level": "normal",                // quiet | normal | important
  "asked": "important",             // what the sender asked, when xbind stored it lower
  "limited": true,                  // a budget lowered it (absent: not)
  "why": "Stored as normal: …",     // why it is at its level, with the numbers (absent: as asked)
  "needs": true,                    // it waits for the person: a question, an approval (absent: false)
  "expires": 1797427200,            // unix s: it goes to history by itself after it (absent: never)
  "state": "unread",                // unread | read | dismissed | resolved | expired
  "at": 1797420000,                 // when the state was set (unix s)
  "via": "device:ph-7f2c",          // who set it: web | device:<id> | source | auto | limit | watch
  "created": 1797419000, "updated": 1797420000,   // updated: the last send (collapse) or state change
  "count": 3,                       // sends collapsed into it
  "seq": 118,                       // the person's change counter at its last change
  "push": {"state": "pushed", "why": "", "words": "Sent to 1 phone.",   // what became of its push (below;
           "devices": 1, "delivered": 1, "at": 1797419001},             //   absent on a row made before it)
  "actions": [{"id": "archive", "label": "Archive", "icon": "archive"}],   // a tile's buttons (§Buttons; absent: none)
  "acted": {"action": "archive", "state": "done", "via": "web",        // what became of the one pressed: running |
            "at": 1797420000} }                                        //   done | failed, with a why (absent: none was)
```

**Its push** (`push`, D391): what became of the notification's push — its
trail, protocol/devices.md §The trail: `state` pushed | none | failed |
pending, `why` one code for none and failed (`off`, `no-device`, `stale`,
`kinds`, `muted`, `quiet`, `budget`, `queue`, `relay`, `apple`, `gone`,
`resolved`, `restart`; `turn` for a pending one held until the workspace
agent's turn ends),
`words` xbind's sentence to show as is, `devices` / `delivered` the
registrations it was handed to / accepted for, `at`, and `cleared` `{at,
via, words}` once xbind told the phones to take the alert back. A row is
born with it (push off, no phone, a quiet row… or "On its way to your
phone."); the relay's answer and a clearing land after, as a change of the
row: a new `seq`, re-sent by a sweep, the event's `op` `push` — while its
`state`, `at`, `updated`, place in the list and the counts stay as they
were, and nothing is notified or pushed for it. Content-free (no title, no
body), and the person's own, like every row: no sender and no admin reads
it. Absent on a row made before this version. A trail still `pending`
longer than any push can be on its way reads `failed` `restart` ("Not
known: xbin restarted before it had an answer.") in every answer — decided
as it is read, nothing written for it.

`counts`: `{unread, needs, important, badge}` — **unread**: unread rows that
aren't quiet; **needs**: live rows that wait for the person, read or not;
**important**: unread important rows; **badge**: live rows that are counted
or wait (each once) — what an app's badge shows for this workspace.

**Levels.** `quiet`: in the inbox, not counted, never pushed. `normal` (the
default, and every sender's level before D347): counted, pushed as before.
`important`: counted and shown first; pushed like normal in this phase (an
app will draw it time-sensitive). There is no critical level.

**States.** A new row is `unread`. `read`: the person opened it, read it
anywhere, or its source said it was seen there. `dismissed`: the person put
it away (or xbind did: `via` auto, a read row's week; `via` limit, past the
inbox's bound). `resolved`: its source said it no longer stands (a question
answered, a request decided, a session closed). `expired`: its sender's
`expires` passed. The first two are the **inbox** (live rows); the other
three are **history**. A row that waits (`needs`) is not read away: it stays
in the inbox, still counted in `needs` and the badge, until it is resolved
or dismissed. Restoring a history row brings it back read, without its
expiry. A state is the person's, shared by every device: read on the web is
read on the phone.

**Collapse.** A send with the same `(sender, tile, ref)` as an earlier row
takes that row over — new text, link, level and group, `count` + 1, `updated`
now, unread again, out of history too — and keeps its `id`. A tile's refs are
its own: another tile, or xbind about the same tile, never collapses or
resolves into them.

**Lifetime.** Read rows go to history 7 days after they were read (a waiting
row stays). History keeps rows 30 days. At most 300 live rows a person (past
it the oldest go to history, those that wait last) and 2,000 in history
(past it the oldest are deleted, down to 1,900). All of this runs when the
person's inbox is touched — a send to them, a read, a change — never as a
pass over every person. An account's rows go with the account; an id given
again to a new account starts empty.

## Buttons

A tile's notification can carry up to four buttons (D423): its person
answers it where it stands — on the phone's lock screen, in the app's
inbox, in the web's panel — without opening the tile. `POST /notify`
takes them as `actions`:

```jsonc
"actions": [
  { "id": "archive",                       // 1–32 of A–Z a–z 0–9 . _ -, each once
    "label": "Archive",                    // 1–40 characters of one line
    "icon": "archive",                     // optional: an icon's name (native.md §Icons)
    "call": { "path": "messages/42/archive", "body": {"from": "notification"} } },
  { "id": "reply", "label": "Reply…",
    "input": { "placeholder": "Your reply", "button": "Send" },   // one of them may take words
    "call": { "path": "messages/42/reply" } },                    // → {"text": "<the person's words>"}
  { "id": "delete", "label": "Delete", "destructive": true,
    "call": { "method": "DELETE", "path": "messages/42" } },
  { "id": "open", "label": "See the thread", "open": "#thread=42" } ]   // opens, calls nothing
```

- **`call`** is a request to the tile's **own API**, by the rules of a
  card's `call` (native.md §Actions): `method` POST (the default), PUT,
  PATCH or DELETE; `path` relative, `/x` or `/api/<tile>/x`, never another
  tile's, one nested under it, a deployment's, or xbind's; `body` JSON, at
  most 4 KiB (8 KiB for all of them together). There is no `confirm`: a
  button that destroys says `destructive`, or opens the tile. `open` is a
  link as the notification's own.
- **`unlock`** `true`: a phone asks to be unlocked first (Face ID, the
  code). `destructive` and `input` do by themselves; say it for whatever else
  isn't a passer-by's to press, such as an approval.
- **`input`** asks for the person's words first, at most 4000 characters;
  they arrive as the body's `text` (`body` is an object then, or absent).
- A label with a control character, a line break or an invisible character
  that changes how the rest reads is refused. Anything wrong is a 400 that
  names it, and nothing is stored.
- **The call stays in xbind**: the row, the push and every answer carry
  `id`, `label`, `icon`, `destructive`, `unlock`, `input` and `open` alone — never a
  method, a path or a body.

**Pressing one** is `POST /notifications/<id>/act {action, count, text?}`,
the person's own session: `count` is the row's as they saw it, so a button
of a notification that was sent again since does nothing. xbind then makes
the call **as the tile's own page open in front of that person would**: a
frame token minted from their login, so the same `X-XBin-User`, level and
role, their own partition of a partitioned tile, the tile's primary
deployment — and never the person's or xbind's own credential.

- **Once.** While one press of a send runs, and after it was done, another
  answers 409 (`code` `acted`) with the row, whose `acted` says what the
  first did. After a failure the person may press again.
- **Done** is a 2xx of the tile's: the row is `resolved` (`via` the web or
  the device that pressed it), and the alert goes from the person's other
  devices. The tile needn't resolve it.
- **Failed** leaves the row as it was, unread, with `acted.why` in xbind's
  words and the tile's status ("mail answered 500.") — never its answer. Two
  statuses say more: 409 (and 410), "mail says it was already decided, or
  has changed since (409)."; 403, "mail says you may not do this (403)." So
  answer a press on something settled meanwhile with 409.
- **Slow**: a tile that takes over 20 s — its backend still starts — is
  answered 202 with `acted.state` `running`; the call goes on, 2 minutes at
  most, and the event says how it ended (`inbox.clear` then goes to the
  device that pressed it too).
- **Refused, nothing run**: 400 `bad` (the press itself) or `action` (no such
  button, or one that opens), 403 `tile` (they can no longer open the tile),
  404 `gone` (not theirs), 409 `stale` (`count`), `live` (no longer in the
  inbox), `tile` (switched off, deleted, or another tile was made at its
  path). A tile's credential, view-as, a preview and a person's workspace
  agent get 403.

Only a tile's own `POST /notify` has buttons: not an agent session's
`notify_user`, xbind's or the workspace agent's notifications, nor a
row that stands for several ("N more from …"). A push carries them where
the envelope has the room (§The push payload). An older xbind ignores
`actions`, an older app shows the notification without them.

## Listing, counting, sweeping

`GET /notifications` lists newest first (by `updated`). `view`: `inbox` (the
default: unread and read rows), `history`, `all`. Filters combine: `source`
(a tile path, `xbin`, `wsagent`), `tile` (rows about the tile from any
sender: a tile's own and its agent sessions' and jobs'), `group` (a group
key), `level`, `needs=1`, `unread=1`. `limit` 100, at most 500; a page
that isn't the last carries `cursor`, which the next call passes as
`?cursor=` with the same filters.

`GET /notifications?since=<seq>` is an **app's sweep**: every row changed
after the cursor, in change order, each as it is now — the ones read,
dismissed, resolved or expired elsewhere are the delivered notifications an
app removes from the phone. `seq` is the next call's cursor; `more: true`
says another page follows from it (`limit` 500, at most 1000). Every answer
and every event carries the person's `seq`. `reset: true`: the cursor is
older than rows deleted since (history's bounds), whose last change it
never saw; `items` are then every live row, and a notification the app
shows that isn't among them unread or waiting is gone. `since=0` is the
first sweep.

## Changing state

`POST /notifications/read | dismiss | restore` take a selector: `{ids}` (at
most 500), or filters that must all match — `{source?, tile?, group?}` — or
`{all: true}`. Read and dismiss act on live rows, restore on history rows.
`POST /notifications/<id>/read` is the open of one row (the web's click, the
app's tap). Each answers `{changed, counts, seq}`; a row already in that
state doesn't change.

**Opening a row.** Open the `link`, then mark it read. The shell and the app
already understand every form:

| `link` | Web shell (shell/route.js) | App (`DeepLink`) |
|---|---|---|
| `c/<tile>/` `c/<tile>/#<frag>` `c/<tile>/<path>?…` | `?tile=<tile>&at=<frag>` | `xbin://<ws>/c/<tile>#<frag>` |
| `agent/<session>` | `?tile=<row.tile>&session=<session>` (the row's `tile` is the session's) | `xbin://<ws>/agent/<session>` |
| `xbin/agent#r=<id>` (`#cs=`, `#needs`) | the workspace agent's dock on the request, the change set or Needs you; else `/xbin/agent#…` | `xbin://<ws>/xbin/agent#…` |
| `xbin/agent#c=<conversation>` | the dock on that conversation — opened, the agent's page told once its frame has loaded (`xbin:agent-conversation`, [delegation.md](/docs/protocol/delegation.md) §The chrome); else `/xbin/agent#c=<conversation>`, which does the same | `xbin://<ws>/xbin/agent#c=…`: the native view's address `c=<id>` |
| `xbin/partitions` | `/xbin/partitions`, at the card of the row's `tile` when it names one (`#tile=<tile>`) | `xbin://<ws>/xbin/partitions` (at the row's `tile` too) |
| `c/tiles/admin/#deleted=<id>` (a deleted tile's rows, D352) | the admin console's Deleted tiles, at that record | the app's own Deleted tiles on that record, for an admin or a manager; else the admin console's page |
| `xbin/deleted#deleted=<id>` (the same rows for a manager who is no admin, D353) | `/xbin/deleted#deleted=<id>`, xbind's deleted tiles page at that record | `xbin://<ws>/xbin/deleted#deleted=…`: the app's own Deleted tiles on that record (`xbin/deleted` alone: the list), with the acts that are the reader's |
| `agent-jobs/<job>` | `?tile=<row.tile>&job=<job>`: the tile's window on Scheduled, the job open (a request taken on landing, like `session`) | `xbin://<ws>/agent-jobs/<job>`: the tile's Scheduled tool on that job |
| `xbin/inbox` | `/xbin/inbox` | `xbin://<ws>/xbin/inbox`: Needs you's Notifications |

Every form lands on its exact place — `xbin/partitions` with the row's
`tile` at that tile's card (`/xbin/partitions#tile=<tile>`) — but one: a
link with a path inside the tile (`c/<tile>/<path>?…#<frag>`) lands on the
tile at the fragment alone (the shell's link carries a place in a tile as
its fragment).

**A shell without the chip.** A workspace keeps its own copy of the shell,
so one from before the inbox's chip has none. Its person learns of
`/xbin/inbox` through one alert: `GET /alerts` carries kind `inbox-page`
(warn) for them — their own session, the shell they drive — while an
important row of theirs is unread or a row waits for them (`counts.important`
or `counts.needs`), its words naming `/xbin/inbox`, its `dismiss` the
route above. Posting it — the alert's Dismiss, or `/xbin/inbox` itself as
it loads — ends it for that person for good. A shell with the chip leaves
the kind out (xbind can't tell the two apart).

**Watching.** An agent turn that ends while its person watches is born
`read` (`via` watch): watching is what xbind can know — one of the person's
own clients holds the session's event stream open (`GET
/term/sessions/<id>/events?follow=1`: the app's session view, `bx agent
follow`). The web's Agent tab reads its session from `/ws/events`, which
carries all of the person's sessions, so a page showing a session marks its
rows read itself: `POST /notifications/read {group: "agent/<session>"}`.
xbind's web chrome does (docs/elements.md §The notification inbox): the
Agent tab while a transcript is on screen (`{source: "xbin", group:
"agent/<session>"}`, and `{source: <tile>, group: "agent/<session>"}` for
what the session sent through the door's `notify_user`), the workspace
agent's dock while open (`{source:
"wsagent"}`), a tile's Scheduled tab (`{source: "xbin", tile, group:
"agent-jobs/<job>"}`) and `/xbin/partitions` (`{source: "xbin", group:
"xbin/partitions"}`) — by `ids` where the page holds the rows, which also
reads a scheduled run's row that links the session on screen.

The iOS app does the same for the places its windows show (a session, a
job, a tile at a fragment: the rows whose `link` names exactly that place,
by `ids`), and holds a foreground banner back only at that place
(native/spec/push.md §4).

## Groups

A row's `group` is the place inside its source: what the web groups by and
an app threads by. A tile names its own (`POST /notify` `group: {key,
title}`: the agent template's `c=<run>`, `proj=<id>`). xbind's:

| Group key | Title | Rows |
|---|---|---|
| `agent/<session>` | the session's name (else the tile's last part) | an agent session's requests, questions and turn ends — and its own `notify_user` rows (sender `tile`) |
| `agent-jobs/<job>` | the job's name | a scheduled job's runs and its switch-off |
| `xbin/agent` | "Your workspace agent" | the workspace agent's rows |
| `xbin/partitions` | "Your partitions" | the notices that link the partitions page |

## Preferences

```jsonc
{ "sources": {"apps/cal": "quiet", "apps/digest": "off", "xbin": "normal"},  // absent: all
  "quietHours": {"from": "22:00", "to": "07:00", "tz": "Europe/Warsaw"},   // stored; pushes don't follow it yet
  "phoneQuiet": "silent",           // how a phone shows quiet rows: none (default: not at all) | silent
  "caps": ["all", "normal", "quiet", "off"],
  "known": [{"source": "apps/cal", "sender": "tile", "tile": "apps/cal", "last": 1797420000, "rows": 41}] }
```

A **cap** per source: `all` (as sent; never stored), `normal` (important is
stored as normal), `quiet` (stored quiet, never pushed), `off` (nothing is
stored or pushed). The source of a tile's rows is the tile; of xbind's own
rows about agent sessions and jobs `xbin`; of the workspace agent's
`wsagent`. xbind's partition and account notices ignore caps. `known` lists
the sources of the person's rows (inbox and history), newest first — the
list a settings page offers caps for. `PUT` replaces the preferences (at
most 1,000 sources) and answers as `GET`.

**A muted tile is a tile capped quiet.** `GET /push/prefs` lists the tiles
capped `quiet` or `off` as `mutedTiles`; `PUT /push/prefs {mutedTiles}` caps
each listed tile quiet (one capped off stays off) and lifts the quiet or off
cap of a tile it doesn't list; other caps stay. Today's mutes are taken over
at each person's first touch, and the caps are written back to the push
plane's own file, so an older xbind (a downgrade) reads the same mutes.

## Budgets

On top of the push plane's (unchanged: what reaches a phone is bounded as
before), xbind bounds the **rows** each source stores at each level for a
person — a source is a sender and its tile (a tile; xbind about a tile; the
workspace agent):

| | quiet | normal | important |
|---|---|---|---|
| one source → one person | 120 an hour | 30 an hour, 10 at once | 6 an hour, 20 a day |
| all sources → one person | the inbox's bound | — | 40 a day |

**Over a budget nothing is lost.** The row is stored a level lower —
important → normal → quiet — and marked `limited`, with `asked` and a `why`
naming the budget and its numbers. Past the quiet budget, a source's rows of
the hour collapse into one quiet row, "N more from <source>", whose body is
the latest's title. A source that goes past its important budget three times
in a day is held to normal for the next 24 hours, and its rows say until
when. **A sender learns only about its own budget**: `POST /notify`'s answer
gives the level its own budgets and the person's cap for it allow, with
`limited` when its own budget lowered it — never that the person-wide
important budget did, which would tell it what others send.

**The flood bound.** Before the rows, the push plane bounds a tile's `POST
/notify` calls ([devices.md](/docs/protocol/devices.md) §Push
notifications): 20 at once and 120 an hour per tile — a frontend's or
terminal's per tile and person — go as asked. Past that a notification is
**not lost**: up to 120 more an hour (120 at once) are stored as **quiet**
rows — never pushed, no pop-up, the badge doesn't move, `needs` dropped —
marked `limited`, with `asked` and the `why` "Stored as quiet: ‹tile› sent
more notifications than xbin pushes from one tile (20 at once, 120 an
hour); past that they are kept here without a push." Its sender is told
`{level: "quiet", limited: true, why}`, `why` in xbind's words with the
numbers (a `quiet` it asked is stored as asked, with nothing to say). Past
both the call is refused: `429` + `Retry-After`, its `error` saying it was
refused and not stored, with the numbers. The 120 is the quiet budget of
one source above, so what a tile keeps in an inbox past its bucket never
outgrows what the inbox keeps of one source before folding the rest into
"N more" (and one tile's burst, ≤ 131 rows, stays inside the person's 300).
Without an inbox nothing can be kept quiet: such an xbind refuses past the
20/120 as before; the person's workspace agent's notices too.

## The event

```jsonc
{"type": "notifications",
 "data": {"op": "add", "ids": ["n_…"], "counts": {"unread": 3, "needs": 1, "important": 0, "badge": 4}, "seq": 118}}
```

After every change to a person's rows or preferences, one event to that
person's own `/ws/events` sockets — their browsers', the app's — and nobody
else's: never a tile's frame or backend, an admin's, view-as, or their
workspace agent's. `op`: `add` (rows were added; others may have changed),
`update` (a send collapsed into a row), `state` (read, dismissed, restored,
resolved, expired, pruned, a button pressed or how it ended), `prefs`, `push` (rows' push trails changed:
nothing else of them; a client that doesn't know an op sweeps as for any). `ids` names the rows (at most 100;
past that `more: true` and none: list again). A client that keeps rows
re-reads the named ones (`?since=` its last `seq`) or the list; the counts
are inline.

## Resolve (a tile)

`POST /notify/resolve {ref | refs, user?, state?}` — `refs` are the
`collapseId`s the tile notified with (1–100). `state`: `resolved` (the
default: the thing no longer stands — a live row goes to history) or `read`
(it was seen at the source — an unread row is read). Only this tile's own
rows are touched. A backend names one person, or none: then everyone it
notified with those refs (xbind keeps who holds each ref; nobody else is
visited). A frontend, a terminal and a person's partition resolve their own
person's only (403 naming anyone else). Answers `{ok: true}` whatever it
found. From a non-primary deployment: `{ok: true, suppressed: true}` (it
made no rows); 410 for a deployment that no longer exists; 429 +
`Retry-After` past 1,200 an hour (burst 120) per tile (per tile and person
for a frontend). An xbind without the inbox answers 404 (no such route) —
the SDK's `ErrNotificationsUnsupported`.

xbind resolves its own: an agent session's request when it is answered (or
the session closes), the workspace agent's request or change set when it is
decided, withdrawn or expires anywhere. A waiting row of xbind's whose thing
no longer waits — xbind restarted, an event was lost — is resolved at the
person's next read (`via` source).

## The push payload

A push of a notification that has a row carries it, sealed with the rest
(native/spec/push.md in the repository; `v` stays 1):

```jsonc
{ "v": 1, "ws": "…", "kind": "tile.question", "title": "…", "body": "…", "link": "c/apps/cal/#c=42", "collapseId": "…",
  "id": "n_…",                                 // the row: POST /notifications/<id>/read on a tap
  "level": "normal",                           // quiet | normal | important
  "group": {"key": "c=42", "title": "…"},      // the place inside the source: the phone's thread
  "badge": 4,                                  // counts.badge in this workspace
  "count": 1, "actions": [{"id": "archive", "label": "Archive"}] }   // the row's buttons, and the count a press names
```

Every field an older app reads keeps its bytes and its truncation; the new
ones go in the room the relay's envelope leaves (the group's title first,
then the buttons — all of them, with the count — the group, the badge, the
level and the id are left out when there is none). Which notifications are pushed is as before, except that a row
the sender itself asked `quiet`, or one from a source the person capped
`quiet` or `off`, isn't.

**Handled elsewhere: `inbox.clear`.** When rows of a person's leave
`unread` — read or dismissed on the web or another device, read or
resolved at their source, expired, put away past the inbox's bound — xbind
sends a **background** push (nothing shown) naming them, so a phone takes
those notifications off without being opened:

```jsonc
{ "v": 1, "ws": "…", "kind": "inbox.clear", "title": "", "body": "", "link": "", "collapseId": "",
  "badge": 3,                                    // counts.badge after the change
  "inbox": {"v": 1, "ids": ["n_…", "n_…"], "seq": 120} }   // 1–24 rows; the person's seq after the change
```

- It names the rows that may have been pushed — by the row's `push` where
  it has one (pushed, or still on its way), else by its level: never one
  the change itself added, nor one that never was (the sender asked
  `quiet`, the person capped its source `quiet`, or its trail says none or
  failed); nothing for a row already read, nor for a
  change that makes a row unread (a send, a restore). An expiry is seen
  when the person's inbox is next touched (nothing walks the rows).
- It goes only to registrations whose `kinds` list `inbox` (`POST
  /devices/push`; the app lists it where `inbox/1` is listed) — one that
  lists no kinds takes every alert but never this — and never to the device
  whose own session made the change (the row's `via`, `device:<its id>`):
  it knows. Nothing while push is off, or where the relay doesn't list
  background pushes.
- Per registration at most one every 30 s, with up to 24 rows: one out of
  its window gets the change's newest 24 at once; rows that leave unread
  inside the window go with the next push at its end, with the newest
  `badge` and `seq`; past 24 waiting the newest 24 stay. A bulk change
  (Mark all read, Dismiss shown) is one push, and at most one more 30 s
  later. What waits is in xbind's memory: a restart drops it. Once the
  relay takes one, the rows it names gain `push.cleared`.

The route that made the change answers before any of this; the push is
best-effort — iOS rations background pushes and delivers none to an app
the person force-quit, and a dropped one is not resent. **The sweep is the
mechanism, this push the shortcut**: an app catches up with `GET
/notifications?since=` whenever it runs (foreground, background refresh,
each `notifications` event), which takes off whatever a clearing push
didn't. Wire format and a sealed vector: native/spec/push.md §4.1, §5 in
the repository.

## Feature detection

`GET /devices/push` → `features` and `GET /whoami` → `features` list
`inbox/1` while the inbox is up. An older xbind lists neither and has none
of these routes (404); its pushes carry none of the new payload fields.
