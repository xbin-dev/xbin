# Notifications: the inbox xbind keeps for each person (D347)

> Status: live — phase 1 (xbind) built on `nx/inbox`; phases 3 and 5 (agents notify on
> purpose) on `nx/agent-notify`; 2 and 4 to come.
> The design choices below are the study's recommendations; the owner has
> not confirmed them, and each is one place to change.

The owner (2026-12-16): "can we add a (persistent, dismissable)
notifications system in the webapp beyond the short popups? Mobile
notifications - should navigate to the notification source … and dismiss
the notification (so it doesn't appear duplicate in the web, generally open
in one place should dismiss others, with option to see history in web)" and
"Can agents set urgency/persistence level?"

The contract is [docs/protocol/notifications.md](../docs/protocol/notifications.md);
the builder's side is docs/sdk.md §Notifying a person; compatibility is
docs/compat.md §The notification inbox.

## D347 — every notification is a row of its person's

- **The model.** One row per person per notification, owned by xbind:
  `{id, sender: tile|xbin|wsagent, source, tile, group {key, title}, ref,
  kind, title, body, link, level, asked, limited, why, needs, expires,
  state, at, via, created, updated, count, seq}`. A send with the same
  `(sender, tile, ref)` takes the row over (collapse: count + 1, unread
  again, out of history too). States: unread → read → dismissed; resolved
  (its source); expired (its sender's expires). Shared by every device.
- **Levels.** quiet (inbox only, never pushed, not counted), normal (every
  sender that exists today), important (counted, first; pushed like normal
  until the iOS phase draws it time-sensitive). No critical level (Apple's
  entitlement is for health and safety). One place: `inbox.ParseLevel`,
  and `push.xbindLevel` for xbind's own senders.
- **Every sender writes its row** before its push, whether push is on or
  not: a tile's POST /notify (the agent template's needs, digests, failures
  included), agent sessions' requests and questions (after their 3 s grace,
  `needs`, resolved when answered or when the session closes) and turn
  ends (born read while one of the person's clients follows the session's
  events — the only "watching" xbind can see), scheduled jobs (group
  `agent-jobs/<job>`), partition, account and import notices (caps don't
  apply, as mutes didn't), the workspace agent's requests and change sets
  (resolved where the in-memory take-back was; their expiry is the
  thing's) and its holder's question and report (xbind's words).
- **What reaches phones does not change in phase 1**: same pushes, same
  budgets, the payload's existing fields byte for byte; the payload gains
  `id`, `level`, `group`, `badge` after them. A row the sender asked quiet,
  or one from a source the person capped quiet or off (a muted tile, as
  before), isn't pushed.
- **A muted tile is a tile capped quiet**: kept in the inbox, never pushed
  (it was dropped). Caps per source: all, normal, quiet, off. The inbox's
  caps and push.json's `mutedTiles` are kept in step both ways (a cap
  written here is written there for a downgrade; a mute an older xbind
  wrote is taken over at the person's next touch).
- **Budgets on rows** (xbind's, on top of each sender's): per source and
  person quiet 120/h, normal 30/h burst 10, important 6/h and 20/day; per
  person important 40/day. Over a budget nothing is lost: the row goes a
  level lower, limited, with a `why` naming the numbers; past the quiet
  budget the hour's rows collapse into one "N more". Three important
  refusals in a day hold the source to normal for 24 h. A sender is told
  only what its own budget and the person's cap for it made of its row.
  One place: `inbox.DefaultBudgets`.
- **Lifetime.** Read rows go to history after 7 days (waiting rows stay);
  history kept 30 days, at most 2,000; at most 300 live. One place:
  `inbox.DefaultLimits`.
- **Storage**: one bbolt file, `data/inbox/inbox.db` — the engine partition
  mail already uses for bounded per-person boxes of small items; rows change
  one at a time while a person holds up to 2,300, which per-person JSON
  files (delegation, agentprefs) would rewrite whole on every send and
  read mark. Created by the first write; opened without a write at boot;
  nothing walks the workspace or every person — a person's rows are pruned
  and expired when that person is touched. xbind's own waiting rows whose
  thing no longer waits (a restart, a lost event) are resolved at the
  person's next read (`Options.Stands`).
- **Who reads**: the person alone, in their own session (or the root token,
  its own); never a tile's credential, view-as, a preview, the person's
  workspace agent; no admin route. The `notifications` event reaches the
  person's own sockets alone.

**Rejected:** per-person JSON files (above); dropping over-budget
notifications; changing pushes in phase 1; an admin pass into someone's
inbox; rows for the workspace agent's over-budget summary push (each thing
has its own row); rows for requests answered within their grace; deciding
"watching" for the web's Agent tab on the server (it can't know which
session a tab shows: the page marks its session's rows read itself); fixing
the general broadcast of tile events here (a wider decision: the list is in
the phase-1 report).

## P3 and P5 — agents tell a person on purpose (D347, built on `nx/agent-notify`)

- **The agent template's `notify_user`** `{title, body?, level?, key?}`: the
  person is the conversation's (a task's person, an automation's owner),
  the link the conversation (a coordinator's: its project), the key scoped
  to the conversation or the automation across its runs (`notify:<place>:
  <key>`). Offered at every top-level run; never to a subagent, a channel
  run or a trigger answering into a chat, a hosted conversation, tile mode
  or the sealed workspace agent. A schedule's, watcher's or trigger's run
  gets one prompt line saying how to tell the person; a watcher round that
  notifies is kept. Budgets on top of xbind's (`notifyBudgets`): 3 a turn,
  6 an hour per place, important 2 an hour per place and 6 a day per
  person; over one the call is stored quiet (an important one normal),
  and the answer gives the numbers and what xbind made of it.
- **The template's automatic notifications** carry a level by kind
  (`autoLevel`: question, approval, grant, sign-in important and waiting;
  a task handed or blocked waiting at normal; all-done quiet; the rest
  normal) and their group (`c=<root>`, a digest's `proj=<id>`), and are kept
  in `notify_log`: a read by their person marks them read, a run that stops
  waiting resolves its waiting one, a deleted conversation resolves its
  own — only what was sent and is live, once.
- **The `xbin_call` side door** to `POST /notify`, `/notify/resolve` and
  `/tile-report` is closed (any spelling), naming `notify_user`.
- **The door's `notify_user`** (internal/push door.go) is the session's
  terminal's own `POST /notify`, served through `ServeAPIAs` (one place
  for every rule); a context mark only the tool can set makes the link and
  group the session's. Offered to every session holding the tile API.
  Budgets per session (3 in ten minutes, 6 an hour, important 2 an hour)
  and person (important 6 a day), in memory.
- **A scheduled job's `notify`**: `always` (every run's end; a job file
  without the field) or `failures` (failed, stopped, needs-you, and the
  run's own `notify_user`; a new job's default). The run's prompt ends
  with a line saying which. The web's job view has the choice; `bx agent
  jobs notify`; `?tile=&job=` in the shell's link grammar opens a job.

**Rejected:** a per-turn budget for the door (it knows no turns: ten
minutes stands in); the door's rows as `xbin`'s (the source would be every
tile's agents at once, and its cap would mute them all); a `job` link the
shell rewrites (it is a request taken on landing, like `session`); "always"
for new jobs (the owner's call 10 recommends failures).

## Phases

| Phase | What |
|---|---|
| P1 xbind (D347, built) | `internal/inbox`, every sender's row, `/notify` fields, `/notify/resolve`, the person's routes, prefs and caps, budgets, the event, the payload's fields, `inbox/1`, the SDK, the docs |
| P2 web | the shell's inbox chip and panel, history, filters, settings (sources, quiet hours) — built from the protocol page alone |
| P3 agent template (built) | `notify_user` with levels and budgets; levels on its automatic pushes; resolve on read; the `xbin_call` side door to `/notify` closed |
| P4 iOS (built) | the payload's fields drawn (interruption level, thread, badge), tap → read, the sweep, the inbox section and history, settings, `agent-jobs/<id>` deep link |
| P5 tile agents and jobs (built) | the door's `notify_user`, a job's notify setting |

## P4 — the app, as built

native/spec/push.md §2.2, §4.1–§4.2; native/AGENTS.md §The notification
inbox. Only where `inbox/1` is listed; against an older xbind the app is
what it was.

- **Drawn**: important → time-sensitive, normal → active, quiet →
  passive and silent (none today: xbind pushes no quiet row); never
  critical; the workspace agent's approvals stay time-sensitive (D241).
  Thread `<ws>/<tile>/<group key>` (per tile without a group;
  `<ws>/<group key>` for xbind's own groups). Subtitle "<tile> in
  <workspace>" (the tile's last path part: the extension has no catalog).
  The row id in `userInfo.nid`.
- **Opened**: a tap, Open or Review… opens the link and `POST
  /notifications/<id>/read`; Mute, Deny, Allow once and Reply don't read
  (they act on the thing; xbind resolves what they settle). Opening a place
  in the app reads the unread rows whose link names exactly that place, and
  so does a window showing it when the app comes to the front or a row about
  it arrives — the web's chrome does the same.
- **Banner**: held back only at the very place — a tile's link with a
  fragment compares the fragment the tile's view is at now (a native view's
  `location.hash`, which the agent template keeps at its conversation), not
  merely the tile.
- **Handled elsewhere**: the sweep (each activation, background refresh,
  each `notifications` event) removes delivered notifications whose row is
  read, out of the inbox, or — every live row held — not live and older
  than the sweep. `inbox.clear` (a background push naming rows) is handled
  and its kind registered; xbind doesn't send it yet.
- **Badge**: the live rows counted or waiting plus what Needs you lists,
  each thing once (a waiting row that stands for a session or request Needs
  you lists is that thing); the extension adds the app's last difference to
  xbind's `badge`.
- **Inbox**: under Needs you, a Notifications section per workspace —
  rows by source and group, the level's glyph as the web draws it, swipe to
  dismiss, Mark read, Mark all read, History (30 days) with Restore; what
  Needs you lists above isn't listed twice. Settings › Notifications ›
  Sources: the caps (All, Up to normal, Quiet, Off; a muted tile is Quiet,
  All unmutes it), quiet hours as stored, saying nothing follows them yet.
- **Not done**: Home's Needs you row still counts Needs you alone (the
  mobile screens rework owns Home); quiet hours and phoneQuiet are shown, not
  edited, in the app.

## Open with the owner

Three levels and no critical; muted → quiet; the budget numbers; 7 / 30
days, 300 / 2,000 rows; a muted tile's rows counting against its 120/h call
limit (they cost nothing before); xbind's rows about a tile capped as
`xbin`, not by the tile; important pushed like normal until P4; governance
notices ignoring caps; the workspace agent's approvals stored `normal`
(iOS draws them time-sensitive today); quiet hours stored, not acted on.
