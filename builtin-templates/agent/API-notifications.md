# agent — API: Notifications

What the agent template **tells a person**, split out of its `API.md` so that
each file stays well under the size every embedded file, and every whole-file
read of one (`/code/file`, `tile_api_doc`), may have. `API.md` has the rest and
the conventions this part shares: paths are relative to `/api/<this-component>`,
every endpoint is admin-only at the platform level, and a § this file doesn't have
is `API.md`'s (§Who sees what, §Not finished, §Coding agents…), or, of a
project's tasks, `API-projects.md`'s. What xbind makes of a notification:
[/docs/protocol/notifications.md](/docs/protocol/notifications.md).

## Needs you on your phone

(D106.) The moments `/needs` lists are also pushed to the
xbin app of each person who would see them there (`xbin.NotifyUserWith` →
`POST /api/xbin/notify`; xbind delivers only to people who can read this tile,
sealed to their devices, and only when the workspace has push set up):

| When | Who | Notification | Buttons |
|---|---|---|---|
| a run (or a subagent) starts waiting on an `ask_user` question | its owner and participant members | kind `question` (the app sees `tile.question`), the question as the body | Reply… |
| a run (or a subagent) parks a tool call for approval | its owner and participant members | kind `approval`, what it is about in plain words, and under it all of what would run where that is short ("Needs your approval: Put it live", then "$ make deploy") | Approve, Deny — only where the body says all of it |
| a run asks its owner for a grant (D111) | its owner alone | kind `approval`, what it asks to read | — |
| a coding agent parks a permission request or a question (D147 §4.3.9) | its owner and participant members | kind `approval` ("‹name› needs your approval: ‹title›", then "$ ‹command›", else "‹name› wants to run ‹title› — approve or deny.") or `question` (what its form asks, else its message) | Approve, Deny as above; a question's choices, at most three short ones, and Reply… where words answer it |
| a coding agent waits for a sign-in; a project's task for one at its repository's host | its owner and participant members | kind `login` ("‹name› needs you to sign in to it.") | — |
| a coding agent's or project's turn ends cleanly but stopped part-way (the judge, §Not finished) | its owner and participant members | kind `unfinished` ("‹name› stopped before finishing: ‹reason›") | Go on |
| an automation's run (schedule, watcher, channel, trigger) fails | its owner | kind `failed`, the error | — |
| a chat's turn ended and nobody has looked at it 3 s later | who asked, else its owner | kind `done`, how the answer begins; `failed`, the error, when it failed or was cut | — |

The title says what it is, then the conversation ("Permission needed — Nightly
deploy", "Failed — Price watch"); tapping it opens `#c=<run>` (the subagent's
own run for a subagent's approval — where its card is); `collapseId`
`needs:<run>` lets a later one for the same run replace an earlier one. A
schedule's or a watcher's failures are one (`failed:schedule:<id>`), whichever
of its runs failed. The workspace agent's go out as `agent-conv:<run>`, the
name xbind keeps them under.

### Two kinds, and what ends each

(D438; `notify_ends.go`.) Each is a row in the
person's **notification inbox** (xbind's:
[/docs/protocol/notifications.md](/docs/protocol/notifications.md)), grouped by
its conversation (`c=<root>`; a project's digest by its project,
`proj=<id>`). A **quiet** one says something finished: no sound, not counted,
and over once its person looks at the conversation. Any other stands in front of
them, on the web and on their phones, until it is **done**, wherever it gets
done — in the chat, from its button, in the app, a channel, by another person, by
itself — or until they put it away in xbin, which tells nobody:

| Kind | Level | Ends |
|---|---|---|
| `question`, `approval`, `login` | important, waits | its run waits for that no more: answered, denied, withdrawn, signed in, stopped; or it asks something else now |
| `hosted` (a non-secure conversation: a wider audience waits for its host) | important, waits | confirmed, declined, dropped, or the audience is back within what was confirmed |
| `unfinished` | normal, waits | the next turn starts; someone marked it finished |
| `handed`, `blocked` (a task: §Settling a task) | normal, waits | the task works again, is settled, or waits for something else |
| `pr-ready` (a task's pull request is theirs to review and merge) | normal, waits | merged, closed, new commits |
| `failed` | normal | a run that ends well (any run of the schedule); a person starts it again: Retry, Run now, a message; the automation is deleted, or switched off by its owner; stopped |
| `task-failed` | normal | the same for a task; for its workspace: once that no longer is |
| `ci-stuck` | normal | its checks pass, new commits, merged, closed |
| `notify` (`notify_user`, below) | as the model said | the model says it is done; a person does, on its card |
| `done` | quiet | they looked at it; the next turn starts |
| `all-done` (every task of a project) | quiet | they looked at it; a new task |

And any of them when its conversation is deleted, or put away (archived) by its
person: for them alone. Opening or reading a conversation (`POST
/runs/{id}/read`, their own message in it, opening its automation — never an
admin viewing as them) is told to xbind as seen (`read`) and ends the quiet ones
alone. What ended and comes about again is told again.

Every notification is a row of `notify_log` (its ref, person, conversation,
what it is about, the level xbind kept it at), written before it is sent, so
that what ends it on its way finds it; a failure's and a project's with what
raised it, and it is sent only if nothing ended it since. What a conversation
waits for is looked at again once it was sent. So nothing is told after its end,
where it would stand for good. An end xbind didn't take is said again,
also when the backend next starts, and nothing said about one overtakes what was
said before it (`notify_wire.go`). At its start the backend also ends what is no
longer so and tells of what began to wait in the last seconds before the stop.

On an xbind from before the two kinds (`inbox/1` without `inbox/2`) the levels
are the ones it always had (`done`, `pr-ready` and `hosted` normal, nothing told
of a chat's ended turn), and what was seen is over there. On one without the
inbox the level and group are ignored and a resolve's
`ErrNotificationsUnsupported` pauses resolving for 10 minutes — nothing fails.

### Buttons on a notification

(D428; `needs_acts.go`,
[/docs/protocol/notifications.md](/docs/protocol/notifications.md) §Buttons).
They call the routes the page calls, as the person who pressed, so each may do
what they may in the page; every one asks a phone to be unlocked first; a kind
of notification has none until it is given some there, and a tap opens the
conversation as ever.

- **An approval's words** are two things, never mixed: what it is about — the
  model's own summary where the call has one, as one short plain line, else a
  word for the tool ("Run a command", "Call apps/mail", "2 actions"); the same
  as over the composer (`model/waits.js`) — and, a line each, what would run: a
  command as it is typed (`$ make deploy`), a request as it is sent (`POST
  /api/apps/mail/send, body {…}`), any other call by its name.
- **Approve** is there only where those lines say all of what would run,
  whatever the summary says: at most three calls, 240 characters together,
  every argument by its name and each one plain line (no line break, no hidden or direction character, no run
  of spaces that pushes the rest away), no secret's shape in it. Of a coding
  agent: a command and no more than that (an edit, a plan, another kind of
  tool, one its agent would say no to are looked at), and an "allow once" to
  answer with. A grant is given in the conversation.
- **Too late** is a 409, which xbind words ("already decided, or changed
  since"): every button names what it answers — `park`, the question
  (`asked`), the mark (`at`) — so a press never lands on what came after.
- The one who presses takes theirs back; the others' goes as the run moves on,
  as above.

Recipients come from the run's own access list only — never from a request —
so an admin's view-as (D64) neither triggers nor receives one, and a
team-wide role reaches nobody in particular (those people see it under Needs
you when they look). After a 3 s grace the run is read
again and nothing is sent if it moved on (someone answered at once). A
question or approval is sent once per 6 h (a new one in the same run, or the
same one after it was answered, is news again), a run or a schedule that keeps
failing once per 6 h. Each person gets at most 10 at once, refilled one per
6 min, over the whole tile: past it one goes quiet, but never one that waits for
them. xbind's own limits apply on top; one that waits and wasn't taken is sent
again after 15 s, 1, 5 and 30 min. `needs_push.go`, `notify_turn.go`; an
instance that wants none sets `agent.needs = nil` in `main.go`.

## Telling a person

(D347, D438.)

`notify_user {title, body?, level?, needs?, key?, done?}` tells the person a
conversation belongs to something on purpose. The rule its description gives is
every sender's ([/docs/sdk.md](/docs/sdk.md) §Notifying a person): **notify only
when the person can do something about it, say in the title what; quiet for what
finished; otherwise it stays in front of them until it is done, so say when it
is.** The model chooses the words and the kind; the tool fixes the rest:

| | |
|---|---|
| who | the conversation's owner — a project task's person (who made the task), a schedule's, a watcher's or a trigger's owner; nobody when it belongs to no person (a team-wide legacy one, a tile's): the answer says so |
| link and group | the conversation (`#c=<root>`, group `c=<root>`); a project coordinator's: its project (`#proj=<id>`, `proj=<id>`) |
| level | `quiet`: something they waited for is ready; no sound, over once they looked. `normal` (the default) and `important` (the default with `needs`): they must do something about it or must know it; it stands until it is done |
| needs | `true`: there is something for them to do. Such a one is never made quiet, by a budget here or by asking for it |
| key | `a–z 0–9 -`, at most 40: what `done` names, and a later call with the same key replaces the notification (`collapseId` `notify:<place>:<key>`; the place is the conversation, or an automation's across its runs). A call without one gets one (`_12`), which its answer names |
| done | `true`, with a key and nothing else: what was told under it is settled. It goes from all their screens, sends nothing and costs no budget |
| text | plain: title 80 characters, body 400 (cut, and the answer says so) |

**Its end.** Only this agent knows when what it told is done, so it says so:

- the model, by the key — later in the conversation, or in a later run of the
  same automation, which never saw the call. So what still stands goes with every
  model call of its place, in xbin's closing note (`<task-reminder>`,
  `standingLine`): `You told alice, and it still stands in front of them:
  invoice-17 ("Pay invoice 17", 3 h ago). …` — at most six, newest first. In an
  automation's runs, which each begin anew, the note names the last three of a week
  that were quiet too (`You told alice before, quietly: …`), so that what is ready
  is told once;
- the person, in the conversation ("I paid it": the model reads the same line),
  or on the call's card: `POST /runs/{id}/notices/{nid}/done` (who may talk
  there; for everyone it reached; again: 200) → `{ok}`, 409 once it was sent
  again since, 404 for one that isn't this conversation's.

A `notify_user` result in a view or an event carries `notice: {id, state: open |
done | again, level, needs, by?, at?}` unless it went quiet or wasn't sent:
`done` with who ended it (`agent`, a user id) and when, `again` once a later call
with its key took its place.

Offered to every top-level run of every class — never to a subagent, a
channel's run or a trigger that answers into a chat (its answer is
posted there), a hosted conversation, tile mode (xbind's door has its own
`notify_user`) or the sealed workspace agent (its notices are xbind's
words); refused if called anyway. A run of a schedule, a watcher or a
trigger carries a line in its prompt: "Nobody watches this run:
notify_user is how you tell the person something; your answer is kept under
Automations either way. A check that finds nothing sends nothing, not even a quiet
one. The next run looks again: don't wait for it here. What you tell them that
isn't quiet stays in front of them until it is done: when you find it settled, in
this run or a later one, end it (notify_user with its key and done)." (A trigger's
says nothing of a next run.) A watcher's round that calls it is kept,
as with `state_changed`.

**Budgets**, this agent's own, on top of xbind's per tile and person
(`notifyBudgets`, `notify.go`): of the calls that aren't quiet
at most 3 a turn and 6 an hour per place (a conversation, or
an automation's runs together); of `important` ones at most 2 an hour per
place and 6 a day per person. Over an important budget the call goes as
`normal`, over the others as `quiet` — but one that `needs` something of the
person stays `normal`: what is stuck on them they will see. The answer names the
budget with its numbers. A call that wasn't sent costs nothing.

**The answer** says what was kept, in its first words: `Listed in
<person>'s notifications as <level>.`, `Kept in <person>'s inbox as quiet:
no sound, not counted, and gone once they looked at it.`, `Handed to xbin for
<person>…` (an xbind without
the inbox) or `Not sent: <why>` — never whether a phone got it: that is the
person's to read (D391), and an agent learns nothing of their devices —
then, when the level is lower than asked, why: this agent's budget, xbind's budget for it (`limited`; past xbind's flood bound
— 20 at once, 120 an hour — its `why`, in xbind's words with the numbers), or the
person's cap for this tile ("their settings hold this agent's notifications to
normal"); and, for one that stands, how to end it: `It stays in front of them
until it is done: when you find it settled, or they say so, end it with
notify_user {"key": "invoice-17", "done": true}.` An end answers `Ended <key>: it
is off their screens.`, or `Nothing stands under the key <key>…` with what does —
`Not sent: done only ends what you told them before…` where the call had a title or
a body, which `done` never sends.
Past the flood bound's quiet room xbind refuses the call: `Not sent: <xbind's
words>. xbin has refused N notify_user calls of yours this turn: say what they
held in your answer instead…` (such a call costs no budget; `notify_log` keeps it
as `refused`).

**The card**, on the page and in the app: its chip is `important → alice`,
`quiet → alice`, `done` or `not sent` (`model/tool-heads.js`); under one that
stands, "Not done yet" and **Mark as done**, then "Done" and by whom
(`model/told.js`; `told-line.js`, `native/told.js`). In the app that is a banner
outside the turn's folded work: a person comes there from the notification.

**Agents that build tiles** are told the same rule, and the SDK's words for it
(`NotifyFinished`, `NotifyNeeds` with `NotifyDone`, `NotifyKnow`): a tile's coding
agent in its prompt (`tile_prompt.go`), the workspace agent for the briefs it
writes (`ws_prompt.go`), any other coding agent by the workspace's `AGENTS.md`.

`xbin_call` does not reach xbind's `POST /notify` (`/notify/resolve`) or
`POST /tile-report`, however the path is spelled: a model would choose
whom to tell and what opens, past these budgets — and a toast reaches every
signed-in person. It answers with an error that names `notify_user`.
Reading the tiles' reports (`GET /tile-report`) still works.
