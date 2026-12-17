# apps/calendar API

Calendar events for the workspace. The reference example of a scope exposing
a service API + a bus other apps can tap into (the "email reads calendar"
story from the xbin docs).

## Roles

| Role   | Grants |
|--------|--------|
| reader | Read events and calendars |
| writer | Create and modify events |
| admin  | Manage calendar settings |

## Endpoints

Every event a read answers carries `at`: when it starts, in ms since the
epoch — its `day` and `time` read in **the backend's zone** (its `TZ`; UTC
when it has none, as in most sandboxes). An all-day event (`time` `""`) has
no `at`. Reads answer under a strong `ETag` (`xbin.JSONETag`): send it back
in `If-None-Match` and an unchanged answer is a `304` with no body.

### GET /events?day=YYYY-MM-DD — role: reader

Day defaults to today. In order: all-day events first, then by time.

```json
{"day":"2026-07-02","events":[{"id":"2026-07-02/17513…","day":"2026-07-02","time":"09:30","title":"standup","at":1782984600000}]}
```

### GET /upcoming?days=N — role: reader

Today's events (the ones already past too: a reader decides what has
passed) and the next days', `days` days in all (1–14, default 7), in order,
at most 20, and `slot`: when `POST /events/quick` would hold an event now
(ms since the epoch). What the tile's card on the xbin app shows.

```json
{"day":"2026-07-02","days":7,"zone":"UTC","events":[{"id":"2026-07-02/17513…","day":"2026-07-02","time":"09:30","title":"standup","at":1782984600000}],"slot":1782986400000}
```

### POST /events — role: writer

Body: `{"day":"YYYY-MM-DD","time":"HH:MM","title":"…"}` (`time` may be
`""`: all day). Returns the created event. Publishes `events/created` on
`res:apps/calendar/bus`, and tells the people who show the tile that it
changed (`xbin.TileChanged`, keys `events` and `day/<day>`): the app's cards
and open views refresh.

### POST /events/quick — role: writer

Body (optional): `{"title":"…","in":30,"at":1782986400000}`. An event at a
time the backend picks: `in` minutes from now (5–720), else `at` — the
`slot` the card showed — while it is still a free full or half hour at
least 10 minutes away, else the next free full or half hour at least 10
minutes away (a slot an event already starts at is passed over, so a
second tap holds the next) — today, or tomorrow past midnight; titled
`title` (default `"Hold"`). Otherwise as `POST /events`. The card's **Hold
14:30** sends it with the slot it shows: a card drawn from a kept copy
never holds a time that has passed.

## The card and the native view

`native.js` is the app's native view (today's events and an add form;
`#new`, a new event's form, and `#day=YYYY-MM-DD`, that day's events, are
inner screens pushed over it). `card.js` is its card on the app's mobile
screens (`"mobile"` in `xbin.json`, docs/native.md §The control kit): the
next event and how soon, the later ones as a schedule (each opening its
day), **New event** (`#new`) and **Hold 14:30** (`POST /events/quick`,
the next free slot in the reader's own clock) — four columns by four rows,
from two columns by three up to full width.

## Bus topics — resource `res:apps/calendar/bus` (role: reader to subscribe)

| Topic | Payload |
|-------|---------|
| `events/created` | the created event object |

## Use it

```jsonc
// caller's xbin.json
{
  "uses": [
    { "target": "apps/calendar",         "role": "reader" },
    { "target": "res:apps/calendar/bus", "role": "reader" }
  ]
}
```

```go
resp, _ := xbin.Client().Get("http://xbin/api/apps/calendar/events?day=2026-07-02")
```

```js
// frontend
xbin.bus.on('res:apps/calendar/bus/events/', (topic, ev) => refresh());
```
