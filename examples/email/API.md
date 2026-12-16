# apps/email API

A demo with no mail: one tile reading another's API server-side, and a
secret kept in its vault. Its backend calls `apps/calendar` with its own
identity (the calendar sees `X-XBin-From: apps/email`, role `reader`) — a
cross-scope grant declared in `xbin.json`, which waits for the owner's
approval (the grants panel, or `bx grant apps/email apps/calendar:reader`).

## Endpoints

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

## The card and the native view

`native.js` is the app's native view: the same facts as `index.html`.
`card.js` is its card on the app's mobile screens (`"mobile"` in
`xbin.json`): today's events read from `apps/calendar` — or the grant it
waits for, who approves it and where — and whether the IMAP password is
set, opening the page.
