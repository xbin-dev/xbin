# Notifications: seen for certain, or not in the way

> Status: live. The wire contract is docs/protocol/notifications.md (D438; amends D347, D391, D423); xbind and the SDK are on `wp/b`, the web and the app are built on it, all in the release after v0.3.109. Where this page and that one differ, that one is right: D438 says why.

The owner: "can we make 'mark as read' on non-quite notifications only happen if
the user dismisses the notification pop-up in the webui explicitly? This should be
for actually important notifications, like 'AgTT automation noticed action required
on some task' … notifications like 'workspace agent needs approval' - those should
be at that level, but should self-dismiss also when the user gives the approval
through workspace agent ui (generally allow non-quitet notifications to
self-dismiss but only when the action was done, only other to dismiss those is when
the user explicitly dismisses.). Generally ALL xbin notifications … must be
Actionable by the user. Quiet action = sth that was running in the background has
finished, ready to pick up again, Non-quiet = Something got stuck and requires user
action, Something happened that the user MUST know about or requires user action or
both. Dismiss on iphone should be separate from dismiss on web. The heuristic should
be 'User WILL see important stuff, user will not be bothered much with un-important
stuff'. Note most 'Important' notifications are user tile (incl AgTT) generated, so
make sure tiles have good framework to work with; iOS - can notification icons
include source tile icon (and even better can we allow tiles to supply additional
custom graphic for notifications, eg email tile would supply user avatar …?)"

## Two kinds

| | says | web | phone | ends |
|---|---|---|---|---|
| **quiet** | something in the background finished, pick it up when you like | in the list, no pop-up, not counted | in Notification Center, no sound, no banner | opened, or looked at where it is; or a week |
| **not quiet** (`normal`, `important`) | something is stuck on you, or you must know it | a pop-up that stays, counted | an alert that stays, counted on the badge | **done**, or **dismissed by the person**, nothing else |

`important` is `normal` that also breaks through a Focus and stands first. Being at
its place, opening it, a tile's `read`, time: none of them ends a non-quiet one. A
tile that names no level sends `normal`: nothing that might matter is lost by an
omission.

## The row

- `state` stays `unread | read | dismissed | resolved | expired`. A non-quiet row
  goes `resolved` when its sender says the thing is done, `expired` past the sender's
  `expires`, `dismissed` once the person has put it away **everywhere it was shown**.
- New: `away: {web?: <unix s>, app?: <unix s>}`: where the person dismissed it.
  `POST /notifications/dismiss` and `/read` act for the surface of the caller's
  credential (`via`: `web`, or `device:<id>` = `app`); on a quiet row for both, as today.
- New: `opened: <unix s>`: the person opened it, on either. It changes how the row
  is drawn, never whether it is counted or stays.
- `counts` gains `web` and `app`: live non-quiet rows not put away there. `unread` is
  the caller's surface's; `badge` is `app` (with what waits, as now). An
  `inbox.clear` push goes for `resolved`, `expired` and rows put away on **another
  phone**; never for a dismissal on the web.
- A person without a registered phone: put away on the web is `dismissed`.
- A tile's `POST /notify/resolve {state: "read"}` sets `opened` on a non-quiet row and
  reads a quiet one. Agent instances from before this send it when a conversation is
  looked at; it must not end a notification any more.
- `needs: true` says there is something to do; false on a non-quiet row says "know this".

## Who sends what

| | today | |
|---|---|---|
| an agent turn that ended (`end_turn`), a job's run that finished, `agent.done`, a project's tasks all done, an import's update there | normal (some quiet) | quiet |
| a turn that ended in an error or was cut, a job that failed or was switched off, a CI stuck, a task failed | normal | normal, resolved by the next success or by the retry |
| a permission request, a question, an approval, a change set, a sign-in, a credential held, a partition switch to decide, a wipe that failed | normal or important | important, `needs`, resolved by the answer wherever it is given |
| a partition deleted or reset, an account changed by someone else, a wipe due | normal or important | normal or important as now, never resolved by itself |

Each one's way of ending is written beside it in `docs/protocol/notifications.md`, with a
test that gives the answer in another place (the agent's own page, a terminal, another
person) and finds the row resolved.

## On the web

- A pop-up per non-quiet row not put away on the web, three at most, then "N more". It
  stays over reloads and in every tab. **×** is the dismissal, for the web everywhere;
  a press on its body opens the place and leaves it; a button that did its job ends it.
- While its place is on screen the pop-up is held back (the approval card is there to
  see), and stands again when the person leaves with the thing undone.
- The list: what waits, then what to know, then quiet. Dismiss there is the same as ×.

## On the phone

- Swiping an alert away puts it away on the phones (`customDismissAction`; and since iOS
  tells of only one of a stack cleared together, the app compares what is still
  delivered when it next runs). The badge follows; the web's pop-up stays.
- A tap opens the place. iOS removes the alert; the row stays in the app's list and on
  the badge until it is done or dismissed there.

## A picture

- **The tile's icon**, always: a 64 px palette PNG inside the sealed payload (0.3 to 0.9
  KB for a drawn icon), left out when the text needs the room.
- **A tile's own**, `picture` on `POST /notify`: a PNG, JPEG or WebP of at most 256 KB, or
  a path of the tile's own API; xbind re-encodes it to 128 px and keeps it with the row.
  With `person: {name}` it is someone: an avatar. The phone's extension fetches it
  through a link of its own, random and good for a day, `GET /push/picture/<token>`,
  within its time; no answer (a workspace reached by the tunnel alone): the tile's icon.
- Drawn as Apple's communication notification (an avatar with the app's icon small on it;
  the capability must be added to the app) **where the tile named a person**; else as the
  picture at the alert's end, which needs nothing of Apple's.
- The web's pop-up and list show the same two.

## For a tile's author, and for an agent writing one

- `sdk`: `NotifyFinished(ctx, user, …)`, `NotifyNeeds(ctx, user, key, …)` and
  `NotifyKnow(…)` over `NotifyUserWith`; `NotifyDone(ctx, key)`, which every `NotifyNeeds`
  is paired with. The browser's `xbin` has the same.
- The rule, in `workspace-template/AGENTS.md`, the door's `notify_user`, the agent
  template's and the workspace agent's prompts, in the same words: *notify only when the
  person can do something about it, say in the title what; quiet for what finished;
  otherwise it stays in front of them until it is done, so say when it is.*
- A non-quiet notification with neither a link into the tile nor a button is accepted and
  its answer says so (`hint`), and so does `tile_status` to an agent building the tile.
- The agent template: `notify_user` takes `done` for a key; an automation's "action
  required" is resolved when the agent finds it done or the person says so in its
  conversation; opening the conversation ends nothing.

## Not now

Quiet hours on the phone (stored since D347, not followed yet); a picture in a Live Activity.
