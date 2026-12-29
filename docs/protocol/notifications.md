# Protocol: notifications — the inbox

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page: the **notification inbox** xbind
keeps for each person (D347) — the rows, their two kinds and what ends each
(D438), the routes a person's web shell and app read and change them with,
the `notifications` event, an app's sweep, pictures, the budgets and
preferences, `POST /notify/waiting`, by which a tile says what waits for
people, and `POST /notify/resolve`, by which it says that one thing is done. How a tile sends one (`POST /notify`, the push
plane): [devices.md](/docs/protocol/devices.md) §Push notifications; the
SDK: [sdk.md](/docs/sdk.md) §Notifying a person.

Every notification a person gets becomes a **row** of theirs, whether push
is on or not and whether they have a device or not. A row is one of two
kinds:

| | says | on the web | on a phone | ends |
|---|---|---|---|---|
| **quiet** | something in the background finished: pick it up when you like | in the list, no pop-up, not counted | in Notification Center: no sound, no banner, no badge | opened, or looked at where it is; or a week |
| **not quiet** (`normal`, `important`) | something is stuck on them, or they must know it | a pop-up that stays, counted | an alert that stays, counted on the badge | **done**, or **put away by the person**, nothing else |

`important` is `normal` that also breaks through a Focus and stands first.
Opening a notification that isn't quiet, being at its place, a tile's
`read`, time: none of them ends it.

| Sender (`sender`) | What | Link |
|---|---|---|
| `tile` | a tile's `POST /notify` (a backend, a frontend for its own person, a person's partition) — everything the agent template sends, its model's `notify_user` too | `c/<tile>/<tile-relative link>` |
| `tile` | a tile agent session's `notify_user` through the door ([agent-tools.md](/docs/agent-tools.md#notify_user)): that session's terminal's own `POST /notify`, to its person, kind `tile.notify`, in the session's group | `agent/<session>` |
| `xbin` | xbind's own about an agent session, a scheduled job, a partition, an account, an imported or a deleted tile (§xbind's own) | below |
| `wsagent` | the person's workspace agent: a request or change set that waits, its question, its report, in xbind's words (§xbind's own) | `xbin/agent#r=<id>`, `#cs=<id>`, `#c=<conversation>` |

A row's `link` is exactly its push's link: workspace-relative, the one
string the web shell and the app both open (below, *Opening a row*).

Toasts (`xbin.notify`), tile status dots, alerts and the decision strip
are not notifications and stay as they are. A non-primary deployment's
notifications are held as would-notify and make no rows.

```
GET    /notifications                   a person, their own. ?view=inbox|history|all, ?source=, ?tile=, ?group=, ?level=, ?needs=1, ?unread=1, ?cursor=, ?limit= → {items: [row], counts, cursor?, seq}; ?since=<seq>&limit= → the sweep {items, seq, more?, reset?, counts}
GET    /notifications/counts            a person, their own. → {unread, needs, important, badge, web, app, seq}
POST   /notifications/read              a person, their own. {ids, seen?} | {source?, tile?, group?} | {all: true}: they opened or saw them → {changed, counts, seq}
POST   /notifications/dismiss           a person, their own. the same: they put them away, where they are → {changed, counts, seq}
POST   /notifications/restore           a person, their own. the same: back where they are → {changed, counts, seq}
POST   /notifications/<id>/read         a person, their own. they opened it → {row, counts, seq}; 404 not theirs
GET    /notifications/<id>/picture      a person, their own. the picture its tile sent with it (§Pictures) → image/png | image/jpeg; 404 none
POST   /notifications/<id>/act          a person, their own. {action, count, text?}: they press one of its buttons (§Buttons) → {row, counts, seq}, 202 while the tile still works; 403, 404, 409 {error, code, row?}
POST   /notifications/page/dismiss      the person, or the shell they drive. the alert naming /xbin/inbox ends for them, for good → {ok: true}
GET    /notifications/prefs             a person, their own. → {sources, quietHours?, phoneQuiet, caps, known}
PUT    /notifications/prefs             a person, their own. {sources?, quietHours?, phoneQuiet?} (replaces) → as GET
GET    /push/picture/<token>            nobody signed in: the token is the credential, for a day. the picture of one notification, for a phone's notification extension (§Pictures) → image/png | image/jpeg; 404; 429
POST   /notify/waiting                  element: a tile's backend (a person's partition for its own person). {list, waiting: [{user, key, title, body?, link?, kind?, level?, group?, actions?, picture?, person?}]}: everything of that name that waits for people now (§What waits) → {ok, told, standing, changed, done, refused?, retryAfter?, hint?}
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
  "state": "unread",                // unread | read | dismissed | resolved | expired, as your surface has it
  "away": {"app": 1797420000},      // where the person put it away, and when (unix s): web, app (absent: nowhere)
  "opened": 1797419900,             // when they first opened it, on either (unix s; absent: not yet)
  "at": 1797419000,                 // when the state was set (unix s)
  "via": "device:ph-7f2c",          // who set it last: web | device:<id> | device | source | auto | limit | watch
  "created": 1797419000, "updated": 1797420000,   // updated: the last send (collapse) or state change
  "count": 3,                       // sends collapsed into it
  "seq": 118,                       // the person's change counter at its last change
  "push": {"state": "pushed", "why": "", "words": "Sent to 1 phone.",   // what became of its push (below;
           "devices": 1, "delivered": 1, "at": 1797419001},             //   absent on a row made before it)
  "picture": "/api/xbin/notifications/n_…/picture?c=3",                  // the picture its tile sent (§Pictures; absent: none, draw the tile's icon)
  "person": {"name": "Ann Smith"},                                       // whom the picture shows: draw an avatar (absent: nobody)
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

**Two surfaces.** A person reads their notifications on the **web** (any
sign-in that is not a device's) and on the **app** (their phones, all of
them as one). A quiet row is one for both: read or dismissed on either is so
everywhere. A row that isn't quiet is put away on each for itself: `away`
says where, and every answer says `state` as the surface that asked has it:

| what happened to a row that isn't quiet | `state` on the web | `state` on the app | `away` |
|---|---|---|---|
| nothing, or it was opened on either | `unread` | `unread` | |
| put away on the web | `dismissed` | `unread` | `{web}` |
| put away on a phone | `unread` | `dismissed` | `{app}` |
| put away on both; or on the web, by a person with no phone registered here (`POST /devices/push`) | `dismissed` | `dismissed` | as it was |
| its sender said it is done | `resolved` | `resolved` | as it was |
| its `expires` passed | `expired` | `expired` | as it was |

So a client draws and counts by `state` alone: a row that is `unread` and not
quiet **stands** there (a pop-up, an alert, counted), whether `opened` or not;
`opened` only changes how it is drawn. `at` and `via` of a row put away on
your surface are that putting away's.

`counts`: `{unread, needs, important, badge, web, app}` — **web** and **app**:
the rows that stand there (live, not quiet, not put away there); **unread**:
the same for the surface that asks; **needs**: live rows that wait for the
person, not put away there; **important**: the important ones of `unread`;
**badge**: what an app's badge shows for this workspace, whoever asks: the
rows of `app`, and a quiet row that waits. Opening a row moves no count.

**Levels.** `quiet`, `normal`, `important`, as above. A sender that names
none sends `normal`: nothing that might matter is lost by an omission. There
is no critical level. `needs: true` says there is something to do; a row that
isn't quiet without it says "know this".

**States.** A new row is `unread`.

- **Quiet**: `read` once the person opened it, read it on any surface, or its
  source said it was seen there; after a week it goes to history (`dismissed`,
  `via` auto), and so does one nobody opened, a week after it was sent.
  `dismissed` on any surface is dismissed on all. One that waits (`needs`)
  stays, read or not, until it is resolved or dismissed.
- **Not quiet**: `unread` until it ends: `resolved` (its source said it is
  done), `expired` (its sender's `expires` passed), `dismissed` (the person put
  it away everywhere it was shown). It never becomes `read`. (One that reads
  `read` was read before D438, when that was the end of it: it isn't counted,
  raises nothing, and goes a week after.)

`unread` and `read` are the **inbox** (live rows); the other three are
**history**. xbind itself puts a row away only past the inbox's bound
(`via` limit): quiet and read rows first, then rows put away somewhere, then
opened ones, those that wait last.

**Collapse.** A send with the same `(sender, tile, ref)` as an earlier row
takes that row over — new text, link, level and group, `count` + 1, `updated`
now, unread again and put away nowhere, out of history too — and keeps its
`id`: a new send is a new notification. A tile's refs are
its own: another tile, or xbind about the same tile, never collapses or
resolves into them.

**Lifetime.** Quiet rows go to history 7 days after they were read, or sent
if nobody opened them (a waiting row stays); a row that isn't quiet stays
until it ends. History keeps rows 30 days. At most 300 live rows a person
(past it the least of them go to history, as above) and 2,000 in history
(past it the oldest are deleted, down to 1,900). All of this runs when the
person's inbox is touched — a send to them, a read, a change — never as a
pass over every person. An account's rows go with the account; an id given
again to a new account starts empty.

## xbind's own: what each says, and what ends it

Every one of these is ended by the thing itself, **wherever it is done**: in
the row's place, in another window, by `bx`, on a phone, by another person.

| Kind | Raised when | Level | Ended (`resolved`) by |
|---|---|---|---|
| `agent.permission`, `agent.question` | an agent session's request or question is still unanswered 3 s later | important, `needs` | its answer, its withdrawal, the session's close |
| `agent.turn` | a session's turn ended (`end_turn`) — not when its own `notify_user` reached the person in that turn: that row opens the same session, so one thing is said once | quiet; born read, and not pushed, when the person was watching | the session's next turn |
| `agent.turn` | a turn ended in an error or was cut (any other stop reason but the person's own stop) | normal; born `opened` when they were watching | the session's next turn: the retry; its close, once they opened it |
| `agent.turn` | somebody else than its person ended a session, an agent's or a terminal's (an admin's Stop); none when the person was watching it | normal | the person; a page that shows the ended session puts it away there, as it says the same |
| `agent.turn` | a scheduled job's run finished, or its person stopped it (on `notify: always`; on `failures`, one that had waited for them) | quiet | |
| `agent.turn` | a run failed or was stopped at its limit: one row a job, the latest failure | normal | a run of the job that finishes, **Run now**, the job deleted |
| `agent.turn` | a run's agent waits for its person | important, `needs` | the answer; the run's end |
| `agent.turn` | a job was switched off after three skips | normal | the job switched on, a run that finishes, the job deleted |
| `agent.approval`, `agent.changeset` | a request, a plan or a change set of the person's workspace agent has waited 3 s (for one filed in the middle of the agent's turn, the push only after that turn ended: [delegation.md](/docs/protocol/delegation.md) §To be announced) | important, `needs` | the decision, its withdrawal or replacement, its expiry, the agent switched off |
| `agent.ask` | the person's workspace agent asks them something | important, `needs` | their answer in that conversation, wherever they write it |
| `agent.done` | the person's workspace agent finished a request | quiet | |
| `tile.partition-switch` | a tile's partition mode switch waits for its managers | important, `needs` | the switch or the keep, by any of them; the request's withdrawal |
| `tile.partition-consent` | another tile asks for the person's data in a partitioned one | important, `needs` | the person allowing it |
| `account.credential` | someone else made a sign-in link, a password, a sign-in email or a provider change for them, **held** until they answer | important, `needs` | their answer (after 24 hours without one, the row says it took effect, and stands) |
| `account.credential` | the same, not held | normal | nothing but the person |
| `tile.partition-deleted`, `tile.partition-reset`, `tile.partition-restored` | someone else deleted, reset or restored the person's data in a tile | normal | nothing but the person |
| `tile.import-update` | an update of an imported tile is there to install | quiet | its install, or what makes it moot |
| `tile.import-review`, `tile.import-moved` | an update only a person may install; the repository moved | normal, `needs` | the same |
| `tile.import-failed`, `tile.import-unreachable` | an update didn't go through; the repository can't be reached | normal | the next one that does |
| `tile.deleted`, `tile.deleted-mine` | a tile was deleted: its admins and managers, and whose data it held | normal | the tile's restore; its wipe, which is told in its place |
| `tile.wipe-soon`, `tile.wipe-grace` | its data is wiped tomorrow; or in 24 hours | important | its restore, a postponed wipe, the wipe |
| `tile.wipe-failed` | the wipe failed | important, `needs` | the wipe that goes through, the tile's restore |
| `tile.wiped` | the data is gone | normal | nothing but the person |

Links: an agent session's `agent/<session>`; a job's run its session's, or
`agent-jobs/<job>`; the workspace agent's `xbin/agent#…`; the partition and
account notices `xbin/partitions`; an import's `c/<tile>/`; a deleted tile's
where the reader finds it (§Opening a row). The partition, account, import
and deletion notices ignore the person's caps, as they ignore a mute. A
waiting row of xbind's whose thing no longer waits — xbind restarted, an
event was lost — is resolved at the person's next read (`via` source).

## Pictures

A notification shows whose it is. **The tile's icon**, always: a client on
the web draws it as it draws the tile anywhere (`GET /tile-icon`), a phone
gets it in the push (§The push payload). And a picture **of the tile's own**,
when it sent one: a sender's face, a camera's frame, a chart.

`POST /notify` takes `picture`, a string, and `person`, `{name}`:

```jsonc
{ "user": "alice", "title": "Ann Smith: lunch on Friday?", "link": "#m=42",
  "picture": "data:image/jpeg;base64,/9j/4AAQ…",   // the bytes: a PNG or a JPEG, at most 256 KB…
  "person": {"name": "Ann Smith"} }                // …and whom it shows: drawn as an avatar
{ …, "picture": "avatars/ann?v=3" }                // …or a path of the tile's own API, which xbind GETs
```

- **The bytes** are a PNG or a JPEG of at most 256 KB and 2048 pixels a side.
  xbind reads what they are from their first bytes, never from what they are
  called, holds them to those bounds before anything decodes them, and keeps
  its own encoding of the pixels, at most 128 by 128 — never the bytes it was
  sent. It decodes no WebP, no GIF and no SVG.
- **A path** is one of the tile's own API, by the rules of a button's `call`
  (§Buttons), read with `GET` as the caller of `/notify` itself (its instance,
  its partition), before `/notify` answers and for 3 seconds at most. A
  backend that handles one request at a time can't answer it meanwhile: send
  the bytes.
- **A picture never costs the notification.** One that can't be used — too
  large, of another type, broken, a path that answers anything but 200 — is
  left out, the notification goes, and the answer's `hint` says why. Only a
  body of more than 4 MB is refused, unread (413).
- `person.name` is 1–80 characters of one line, cut and cleaned of what can't
  be shown. A phone draws a notification that names a person as one *from*
  them: name a person only where the notification is their message. A
  `person` without a `picture` is a name alone.

**Reading one.** The row's `picture` is a path on this workspace, `GET
/notifications/<id>/picture?c=<count>`: for the person's own session alone,
as every route here (an `<img src>` of xbind's chrome, the app with its
session). It answers `image/png` or `image/jpeg`, `Cache-Control: private,
max-age=604800, immutable` (a new send has a new `c`), and 404 once the row
has none. A picture is kept as long as its row, and of one person's at most
the newest 400.

**A phone's link.** The app's notification extension has no session. So a
push carries `picture`, a token, and the extension fetches `GET
/api/xbin/push/picture/<token>` from the workspace, without any credential:

```
200  Content-Type: image/png | image/jpeg    the bytes, at most 128 × 128
404  {"error": "no such picture"}            unknown, expired, or its row is gone: always the same answer
429  Retry-After                             too many asked at once
```

*What this open route gives, and to whom.* It is reached by anyone who can
reach the workspace, by design. (1) A token is 32 random bytes, made for one
send of one notification, sealed to the person's own devices with the rest
of the push: the relay and Apple never see it. It says nothing of itself —
no person, no tile, no row — and guessing one is hopeless at any rate. (2)
What it opens is those bytes, re-encoded by xbind, and nothing else: no
title, no name, not that the row exists; `GET` alone, no listing, no
redirect, no parameter. (3) It ends by itself after 24 hours, and sooner with
its row, a new send of it, or the picture. (4) Unknown, malformed and expired
get one constant answer. (5) xbind keeps the token's SHA-256, so its store
opens nothing; and it is written in no log. (6) Requests are held to a rate
per address (60 at once, then one a second) and in all (300 at once, then ten
a second), checked before a token is looked at. (7) The answer is `no-store`,
`nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`,
`Referrer-Policy: no-referrer`, `Cross-Origin-Resource-Policy: same-origin`.
Who holds a person's phone unlocked, or their device key, can read their
pictures as they read their notifications; whoever gets a token from there
has one picture for the rest of its day.

An app that reaches the workspace through its tunnel alone gets no answer in
its extension, and draws the tile's icon.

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
`{all: true}`. Each acts for the **surface of the caller's credential**: an
enrolled device's session is the `app`, any other sign-in the `web`.

| | a quiet row | a row that isn't quiet |
|---|---|---|
| `read`, `<id>/read` | `read`, on both | `opened` is set, once; it stands on, on both |
| `dismiss` | `dismissed`, on both | put away on this surface; on the other it stands |
| `restore` | back in the inbox, `read` | back on this surface, standing again; not on the other |

`POST /notifications/<id>/read` is the open of one row (the web's click, the
app's tap). Each answers `{changed, counts, seq}`, the counts as this surface
has them; a row already so doesn't change, one that isn't theirs or is gone is
passed over. `restore` acts on what this surface has in its history; a row
that had ended comes back without its expiry.

**Told late.** All of it is idempotent, and may be said long after: a phone
that was offline when an alert was swiped away sends the ids when it can.
`seen` guards what was sent again meanwhile: `{"ids": ["n_…"], "seen":
{"n_…": 2}}` — the row's `count` as the person saw it, which the push
carries. A row whose `count` is higher now is another notification, and is
left as it is. An id without a `seen` acts on the row as it is.

**Opening a row.** Open the `link`, then mark it read (which ends a quiet
one, and leaves any other standing). The shell and the app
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
`read` (`via` watch), or `opened` when it ended in an error: watching is what xbind can know — one of the person's
own clients holds the session's event stream open (`GET
/term/sessions/<id>/events?follow=1`: the app's session view, `bx agent
follow`). The web's Agent tab reads its session from `/ws/events`, which
carries all of the person's sessions, so a page showing a session says what
was seen itself: it reads the **quiet** rows of that place (`POST
/notifications/read {ids}`), and no other: a row that isn't quiet it leaves
as it is, and holds its pop-up back meanwhile.
xbind's web chrome does (docs/elements.md §The notification inbox), for what
can be seen on the screen: the
Agent tab while a transcript is there (source `xbin`, group
`agent/<session>`; what the session sent through the door's `notify_user`,
source the tile; a scheduled run's row that links the session), the workspace
agent's dock while open (source `wsagent`), a tile's Scheduled tab (group
`agent-jobs/<job>`), `/xbin/partitions` (group `xbin/partitions`), and a tile's
page at a fragment (the rows that link exactly there).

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
  "phoneQuiet": "silent",           // how a phone shows quiet rows: silent (the default: no sound, no banner) | none (not at all)
  "caps": ["all", "normal", "quiet", "off"],
  "known": [{"source": "apps/cal", "sender": "tile", "tile": "apps/cal", "last": 1797420000, "rows": 41}] }
```

`phoneQuiet` is answered as it applies: `silent` for a person who never chose.
With `none` a quiet row is kept and not pushed.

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
when. **A row that waits (`needs`) never goes below normal by a budget**, nor
one of xbind's own that ignores caps: what is stuck on a person stands before
them, however busy its sender was (the flood bound, below, still holds). **A sender learns only about its own budget**: `POST /notify`'s answer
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
 "data": {"op": "add", "ids": ["n_…"], "counts": {"unread": 3, "needs": 1, "important": 0, "badge": 4, "web": 3, "app": 4}, "seq": 118}}
```

After every change to a person's rows or preferences, one event to that
person's own `/ws/events` sockets — their browsers', the app's — and nobody
else's: never a tile's frame or backend, an admin's, view-as, or their
workspace agent's. The `counts` are as the
surface of the socket's sign-in has them. `op`: `add` (rows were added; others may have changed),
`update` (a send collapsed into a row), `state` (opened, read, put away, restored,
resolved, expired, pruned, a button pressed or how it ended), `prefs`, `push` (rows' push trails changed:
nothing else of them; a client that doesn't know an op sweeps as for any). `ids` names the rows (at most 100;
past that `more: true` and none: list again). A client that keeps rows
re-reads the named ones (`?since=` its last `seq`) or the list; the counts
are inline.

## What waits (a tile's list)

`POST /notify/waiting` says **everything of one name that waits for people at
this moment**, for all of them (the SDK's `Waits` sends it whenever it changed;
its `NotifyWaiting`, at once):

```jsonc
{ "list": "approvals",            // what waits: 1–32 of A–Z a–z 0–9 . _ -, a kind of thing, no date and no id
  "waiting": [                    // all of it, now; [] when nothing does (absent: 400, never "nothing")
    { "user": "alice", "key": "req-17",   // who it waits for, and the thing's id: 1–64 of A–Z a–z 0–9 . _ : -
      "title": "Approve or reject: Trip to Oslo", "body": "It lapses on 3 January.", "link": "#requests/17",
      "level": "important",               // the default here; or normal; never quiet
      "actions": [ … ], "group": { … }, "kind": "…", "picture": "…", "person": { … } } ] }   // as POST /notify's
→ { "ok": true, "told": 1, "standing": 4, "changed": 0, "done": 2,
    "refused": [ { "user": "bob", "key": "req-9", "why": "that user cannot read this tile" },
                 { "user": "ann", "key": "req-31", "why": "too many new ones at once: the next call tells it", "later": true } ],
    "retryAfter": 30 }
```

xbind holds it against what it told of this list before:

| an entry (a `user` and a `key`) | |
|---|---|
| is new | a row that waits (`needs`) and its push, as `POST /notify` makes them: the person's cap, their budgets, a push trail |
| was on the list already | stays **as it is**, whatever became of its row: standing, opened, put away, deleted from history since. Another `title`, `body` or `link` is written into the row where it is (its `seq` moves, its `count` and `updated` don't); nothing is pushed and nothing pops up. Everything else of it stays as it was told: its buttons do what the person was shown |
| is on the list no more | **done**: `resolved`, on every surface, and forgotten: with the same key again it is new |

- **Nobody is told twice, and no end is lost.** The calls of one list run one at
  a time, in the order they came; the last is what holds. That a person was told
  is written with their row.
- **An entry that can't be told costs the others nothing**, and is `refused`
  with its `why`. It still is on the list: what stands of it stands. Only where its
  person can no longer read the tile does it go from their screens. `later`: nothing
  is wrong with it; it is told by the next call (`retryAfter`: seconds until the
  first can be). A person who turned the tile off is told nothing, and it isn't
  said; what still waits when they turn it on again is new.
- **Bounds.** Of new entries 100 at once and 120 an hour per tile are told, of
  their own bucket (a list's never go quiet: they wait). 1,000 entries are read of
  one list; those past them are `refused` and not ended. A body over 4 MB is
  refused unread and changes nothing (413): give pictures as paths. 20 lists of a tile
  may have something on them (400 past it: a name with a date in it is a new list
  every day, and the old ones would stand). Calls share `/notify/resolve`'s rate
  (429, nothing changed).
- **Its rows are the list's**: they have a `ref` no tile can name, so `POST
  /notify` and `/notify/resolve` with the same key never touch them, nor the other
  way round. A press of a button that answers 2xx takes its row away as ever; on
  the list still, the thing isn't told again.
- **Who.** A tile's backend (403 for a frontend and a terminal, which know one
  person's part and would end the rest). A person's partition has lists of its own,
  for its person alone, beside the global instance's of the same name. From a
  non-primary deployment `{ok: true, suppressed: true}`: listed as would-notify, each
  thing once. A tile made anew at the path of a deleted one has told nobody. 503
  without an inbox: nothing would remember who was told.
- The counts are the list's own arithmetic: nothing says whether anyone opened
  or put away an entry.

An xbind before this route answers 404: the SDK's `ErrNotificationsUnsupported`,
and nobody is told.

## Resolve (a tile)

`POST /notify/resolve {ref | refs, user?, state?}` — `refs` are the
`collapseId`s the tile notified with (1–100). `state`: `resolved` (the
default: **it is done** — answered, fixed, gone: a live row goes to history,
off the person's web and phones) or `read` (it was seen at the source — a
quiet row is read; any other is marked `opened` and stands on, for seeing it
isn't doing it). Only this tile's own
rows are touched. A backend names one person, or none: then everyone it
notified with those refs (xbind keeps who holds each ref; nobody else is
visited). A frontend, a terminal and a person's partition resolve their own
person's only (403 naming anyone else). Answers `{ok: true}` whatever it
found. From a non-primary deployment: `{ok: true, suppressed: true}` (it
made no rows); 410 for a deployment that no longer exists; 429 +
`Retry-After` past 1,200 an hour (burst 120) per tile (per tile and person
for a frontend), lists of what waits (above) counted with them. An xbind without the inbox answers 404 (no such route) —
the SDK's `ErrNotificationsUnsupported`.

What a tile told someone they must act on it resolves when that is done,
wherever it was done: in the tile, by another person, by itself. Nothing else
but the person takes it from in front of them (sdk.md §Notifying a person:
`Waits`, whose list needs no resolve; `NotifyNeeds` and `NotifyDone`). One the
person had put away already says so in history: how it ended is that it was
done. xbind resolves its own (§xbind's own).
A resolve ends what was notified before it: one that overtakes its `notify`
finds nothing, and the notification then stands. A tile that notifies in the
background looks, once `notify` answered, whether it still holds; a list
(§What waits) has no such order to keep.

**A hint.** `POST /notify`'s answer carries `hint` when the notification was
taken but could be better: a sentence or two for whoever writes the tile. It
stands and names no place to act (not quiet, without a `link` into the tile
and without a button); it waits (`needs`) without a `collapseId`, so nothing
can say it is done; its `picture` was left out, and why. A tile's last one
since xbind started is `notifyHint` in `GET /tile-status`
([runtime.md](/docs/protocol/runtime.md)) and in what an agent building it reads
(`tile_status`, `bx status`). It holds nothing of a notification, and says
neither whom one was for nor when.

## The push payload

A push of a notification that has a row carries it, sealed with the rest
(native/spec/push.md in the repository; `v` stays 1):

```jsonc
{ "v": 1, "ws": "…", "kind": "tile.question", "title": "…", "body": "…", "link": "c/apps/cal/#c=42", "collapseId": "…",
  "id": "n_…",                                 // the row: POST /notifications/<id>/read on a tap
  "level": "normal",                           // quiet | normal | important
  "group": {"key": "c=42", "title": "…"},      // the place inside the source: the phone's thread
  "badge": 4,                                  // counts.badge in this workspace
  "count": 1,                                  // the send: what a press, and `seen`, name
  "actions": [{"id": "archive", "label": "Archive"}],   // the row's buttons
  "person": {"name": "Ann Smith"},             // whom the picture shows
  "picture": "<token>",                        // GET /api/xbin/push/picture/<token> (§Pictures)
  "icon": "<base64>" }                         // the tile's icon: a 64 px PNG of at most 900 bytes
```

Every field an older app reads keeps its bytes and its truncation; the new
ones go in the room the relay's envelope leaves. When there is none, they are
left out one after another: the icon, the group's title, the picture with its
person, the buttons (all of them), the group, the badge, the level, the id
with the count.

Which are pushed: every row, but one from a source the person capped `quiet`
or `off`, a quiet one they were watching happen, a quiet one where they want
none on a phone (`phoneQuiet` `none`), and what a flood bound or a session's
own budget kept back. **A quiet one is pushed passively**: at the relay's
lower priority, `level` `quiet`, which the phone draws without a sound, a
banner or the badge; after every other push that waits, and only while more
than half of the person's push budget is left, so it never costs one that
isn't quiet its place.

**Taken off the phones: `inbox.clear`.** xbind sends a **background** push
(nothing shown) naming rows whose alert is to go, so a phone takes them off
without being opened:

- a row that isn't quiet: when it is `resolved` or `expired`, when it was put
  away on **another phone**, and past the inbox's bound. **Never** for its
  being put away, or opened, on the web: what a phone shows is put away on a
  phone;
- a quiet row: when it was read or dismissed anywhere else, for that is for
  both, and when its week is over.

```jsonc
{ "v": 1, "ws": "…", "kind": "inbox.clear", "title": "", "body": "", "link": "", "collapseId": "",
  "badge": 3,                                    // counts.badge after the change
  "inbox": {"v": 1, "ids": ["n_…", "n_…"], "seq": 120} }   // 1–24 rows; the person's seq after the change
```

- It names the rows that may have been pushed — by the row's `push` (pushed,
  or still on its way): never one the change itself added, nor one whose
  trail says none or failed; nothing for a row already off the phones, nor
  for a change that brings one back (a send, a restore). An expiry is seen
  when the person's inbox is next touched (nothing walks the rows).
- It goes only to registrations whose `kinds` list `inbox` (`POST
  /devices/push`; the app lists it where `inbox/1` is listed) — one that
  lists no kinds takes every alert but never this — and never to the device
  whose own session made the change (the row's `via`, `device:<its id>`):
  it knows. Nothing while push is off, or where the relay doesn't list
  background pushes.
- Per registration at most one every 30 s, with up to 24 rows: one out of
  its window gets the change's newest 24 at once; rows that follow
  inside the window go with the next push at its end, with the newest
  `badge` and `seq`; past 24 waiting the newest 24 stay. A bulk change
  (a hundred quiet rows read at once) is one push, and at most one more 30 s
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
`inbox/1` while the inbox is up, and `inbox/2` with it from D438 on: `away`,
`opened`, a surface's own `state` and counts, pictures, quiet pushes. An
xbind that lists `inbox/1` alone has one `state` for both surfaces, where
`read` ends every row, and pushes no quiet one. An older one lists neither
and has none of these routes (404); its pushes carry none of the new payload
fields.
