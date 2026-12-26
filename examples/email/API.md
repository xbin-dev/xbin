# apps/email API

An inbox of made-up letters for the xbin app (`native.js`, to read and to copy
from), and two things a backend does: one tile reading another's API
server-side, and a secret kept in its vault. Its backend calls `apps/calendar` with its own
identity (the calendar sees `X-XBin-From: apps/email`, role `reader`) — a
cross-scope grant declared in `xbin.json`, which waits for the owner's
approval (the grants panel, or `bx grant apps/email apps/calendar:reader`).

## Endpoints

### GET /letters

Every letter, newest first, without its body, under an `ETag`. The letters are
made up and live in memory: a restart brings them back. Nothing is sent
anywhere.

```json
{"me": {"name": "Nora Lind", "email": "nora@fieldnotes.example"},
 "letters": [{"id": "m1", "box": "inbox", "from": {"name": "Ada Okafor", "email": "…"}, "to": [{"name": "…", "email": "…"}],
   "subject": "…", "preview": "how it starts, on one line", "at": 1782984600000, "unread": true}]}
```

`box` is `inbox`, `archive`, `bin` or `sent`.

### GET /letters/{id}

The same, with `text` and, where the letter has one, `html`: the original, as
its sender wrote it.

### PATCH /letters

Moves and marks letters, one or many: `{"m1": {"box": "archive"}, "m2": {"unread": false}}`.
What they were before is the body that undoes it. Role `writer`; `204`.

### POST /letters, DELETE /letters/{id}

A letter of the person's own, `{"to": [{"name", "email"}], "subject", "text"}`,
goes to `sent` and answers `{"id"}`; `DELETE` takes one of those back (the
view's Undo after Send). Role `writer`.

### GET /today

`apps/calendar`'s `GET /events` (today), passed through as it answers —
its status too: a `403` until the grant is approved.

### GET /imap-status

`{"configured": true|false}`: whether the vault holds `imap-pass`
(`bx vault set apps/email imap-pass`). Real code would open IMAP with it.

### GET /card

What the tile's card on the xbin app shows, under a strong `ETag` (an
unchanged answer to `If-None-Match` is a `304`):

```json
{"imap": {"configured": false},
 "mail": {"unread": 2, "latest": [{"id": "m1", "from": {"name": "…"}, "subject": "…", "at": 1782984600000, "unread": true}]},
 "calendar": {"state": "ok", "day": "2026-07-02", "events": [{"id": "…", "day": "2026-07-02", "time": "09:30", "title": "standup", "at": 1782984600000}]}}
```

`calendar.state` is `ok`, `refused` (the calendar answered `401`/`403`: the
grant waits for an approval, or was revoked — `status` and `error` say
which) or `unreachable` (no such tile, or its backend didn't answer).

### POST /bus/calendar

Deliveries of `apps/calendar`'s `events/…` (a push subscription the backend
makes at start, and again when its card is read until it holds: it needs the
`res:apps/calendar/bus` reader grant). Only xbind's bus (`X-XBin-From:
xbin/bus`) may call it; each delivery calls `xbin.TileChanged` (key
`today`), so the app refreshes the card when the calendar changes — no poll.

## The app's view and card

`native.js` is the inbox: a list with swipes, Undo, filters, a search and
picking many; a letter; `compose.js`, a letter to write. Addresses: `#new`,
`#m=<letter>`. `card.js` is the card (`"mobile"` in `xbin.json`): how many
letters wait, the newest, New, and what `apps/calendar` has next today, or that
its grant waits for an approval. The web page (`index.html`) shows the calendar
half alone.
