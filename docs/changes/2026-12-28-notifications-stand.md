# A notification that isn't quiet stands until it is done

**BREAKING for tiles that notify people** (`xbin.NotifyUser` and its kin,
`POST /api/xbin/notify`). Everything still sends. What changes is what takes
a notification from in front of its person: your tile must say it, where
until now being opened was enough.

## What changed

- One at level `normal` (the default) or `important` stays, as a pop-up on the
  web and on the phone with its badge, until your tile says it is done, its
  `expires` passes, or its person puts it away, on the web and on their phones
  each for itself. Opening it ends nothing, and neither does being at its place.
- `ResolveNotification(…, NotificationRead)` (`POST /notify/resolve` with
  `state: "read"`) ends only a `quiet` one. It marks any other opened.
- A `quiet` one reaches the phone too, without a sound or a banner. It ends
  when it is opened, or after a week.

## Who's affected

Every tile of yours that notifies at `normal` or `important` and never says
that the thing is done, or says `read` for it: its notifications now pile up in
front of people until they clear them by hand. The builtin tiles and the agent
template are done: they come with their updates (`bx builtin update`, the
template's update). An agent that isn't updated leaves a failed run and what its
model chose to tell until they are cleared. The workspace agent and the tile
agents need nothing.

`bx status` of a tile says when a notification of it can't be ended or has no
place to act.

## How to migrate

For each notification your tile sends, ask what the person can do about it:

- **Something waits for them** (an approval, a question, a deadline): replace the
  sends by one function that returns everything that waits right now, named once
  before `Serve`. xbind tells what is new and ends what is gone:

  ```go
  xbin.Waits("approvals", a.waiting) // func(context.Context) ([]xbin.Waiting, error)
  ```

- **Something of theirs finished**: `xbin.NotifyFinished`, which is quiet.
- **Something happened that they must know**: `xbin.NotifyKnow`. It stays until
  they put it away.
- **None of these** ("Sync ran"): don't notify.

A tile that should stay as it is for now can end what it told with
`xbin.NotifyDone(ctx, collapseID)` where it said `read`, or send at `quiet`.
The whole of it: [sdk.md](/docs/sdk.md) §Notifying a person. In other runtimes:
`POST /api/xbin/notify/waiting` and `/api/xbin/notify/resolve`
([notifications.md](/docs/protocol/notifications.md)).

## Why

Something important went from the screen because a page happened to be open,
or was read on another device, and nobody acted on it. What waits for a person
is now in front of them until it no longer does, and what only finished no
longer interrupts.
