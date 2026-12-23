# Where a notification went, and what the app is doing (D391–D396)

> Status: live — the contract of the batch being built (2026-12-21).

The contract for the batch of 2026-12-21. The owner's words: "Let's build
some more debug infra around notifications, especially for the ios app",
and "In the app sometimes I have 'Refreshing' spinner but that doesn't say
what is happening actually, would be better as 'connecting/loading xyz' etc
more detailed status".

What started it: an agent's `notify_user` reached the workspace's inbox and
never his iPhone, and nothing anywhere said why. A notification can be
dropped at twenty points between a tile and a lock screen, and all of them
are silent: push off for the workspace (no UI turns it on), no usable
registration, a budget, the relay or Apple refusing, an alert taken back
because its row was read on the web, notifications not allowed on the phone.
The tools say "Sent" in every case. In the app, "Refreshing" covers one
refresh of about eight request stages with no time limit and swallowed
errors.

Five parts, and a sixth (D396) from the owner's first look at his own
workspace. The shapes below are fixed: four builders work in parallel
against them. Everything is additive (compat: docs/compat.md) — an older
app and an older relay keep working with a new xbind and the reverse.

## Rules that bind every part

- The relay never sees a title or a body; its logs never carry envelopes
  (D94, relay/README.md). Nothing here changes what the relay learns.
- There is no admin route into another person's inbox
  (docs/protocol/notifications.md). The trail of a notification belongs to
  the person it was for. An admin sees registrations and errors (as
  `GET /push/devices` already shows registrations), never rows.
- A sender learns only about its own budget. A tile, its agent or its
  backend is never told whether a person has a phone, whether push is on,
  or whether an alert was delivered. `POST /notify` answers as before.
- The trail is content-free: ids, kinds, sources, codes, times. No title,
  no body, in memory, on disk, in a log line or on the phone's record.
- Every sentence a person reads is written once, by xbind (`words`), and
  shown verbatim by the web, `bx` and the app. No '·' anywhere; two facts
  are two elements.
- Nothing walks the workspace; nothing new is read at boot beyond the one
  push state file that already is.

## D391 — a notification's trail (xbind)

### The trail

One trail per notification xbind made a row for or tried to push:

```json
{"state": "pushed", "why": "", "words": "Sent to 1 phone.",
 "devices": 1, "delivered": 1, "at": 1766330000,
 "cleared": {"at": 1766330004, "via": "web"}}
```

- `state`: `pushed` (Apple accepted it for at least one registration),
  `none` (never handed to the relay), `failed` (handed over, nobody
  accepted it), `pending` (queued or being retried).
- `why`, for `none` and `failed` — one code:

  | code | meaning | words (xbind's, exact) |
  |---|---|---|
  | `off` | push is off for the workspace | Not sent to a phone: phone notifications are off for this workspace. |
  | `no-device` | the person has no registration | Not sent to a phone: none of your phones is registered here. |
  | `stale` | every registration needs a new relay handle | Not sent to a phone: your phone has to register again (it does when the app next opens). |
  | `kinds` | no registration takes this kind | Not sent to a phone: your phones don't take this kind of notification. |
  | `muted` | the tile is muted for the person | Not sent to a phone: you muted this tile. |
  | `quiet` | a quiet row is never pushed | Not sent to a phone: it is a quiet notification. |
  | `budget` | a budget held it back | Not sent to a phone: too many notifications in a short time. |
  | `queue` | the send queue was full | Not sent to a phone: xbin was sending too many at once. |
  | `relay` | the relay refused or could not be reached (retries spent) | Not delivered: the notification relay refused it (CODE). |
  | `apple` | Apple refused it | Not delivered: Apple refused it (REASON). |
  | `gone` | Apple says the phone no longer takes them; the registration was removed | Not delivered: your phone no longer accepts notifications from this app. |

- `devices` / `delivered`: registrations it was handed to / accepted for.
- `cleared`, when xbind told the phones to take the alert back (the row was
  read or settled elsewhere): `via` as on the row (`web`, `device:<id>`,
  `source`, `auto`). Its words: "Taken back from your phone: read on the
  web." (and the like, per `via`).
- A `pushed` trail's words: "Sent to N phone(s)."; `pending`: "On its way
  to your phone.".

### Where it is

- On the person's own row: `Row.push` (the routes of
  docs/protocol/notifications.md that answer rows). Absent on a row made
  before this version.
- In the person's push log: a ring of the last 200 notifications per
  person, newest first: `{id, at, row?, kind, source, push, devices?}` with
  `devices: [{deviceId, result, words, at}]` (`result`: `ok` or a code of
  the table). In memory; kept across a restart in the push state (written
  with it, at most once in 30 s, never per notification).
- On a registration (`deviceView`, additive): `lastTry`, `lastResult`
  (`ok` or a code), `lastWords`, `sent`, `failed`.

### Routes

| route | who | answer |
|---|---|---|
| `GET /push/status` | the person | `{enabled, why, words, workspace, admin, devices: [deviceView], log: [entry]}` — `why` `off` when push is off, `admin` whether the caller may turn it on, `log` the last 50 |
| `POST /push/test` | the person | waits for each registration's answer (10 s each at most, together): **202** `{devices: N, results: [{deviceId, result, words}], words}`. Refusals keep 409 and gain `code`: `off`, `no-device`, `stale`. An older app reads the 202 as before. |
| `GET /push/config` | admin | gains `errors: [{at, user, deviceId, code, words}]` (the last 20) and `stats.since` |

`POST /notify` and the tools' answers to a sender do not change in what
they reveal; the tools' sentence becomes true: "Listed in NAME's
notifications as LEVEL." (it said "Sent to NAME"), in the door's
`notify_user` and the agent template's.

Every `none` and `failed` is logged once at Debug with its code, the
person and the source — never a title.

### As built (2026-12-21, all additive to the shapes above)

- `cleared` carries its own `words` ("Taken back from your phone: read on
  the web.", and one per `via`).
- `GET /push/status`'s `why` is `""`, `off`, `no-device` or `stale`, each
  with its sentence; `admin` is false when the environment configures the
  relay (nothing to turn on or off there).
- A phone that gave no answer within the test's bound has `result:
  "pending"` ("No answer yet: it may still arrive."); one that accepted
  reads "Sent to this phone."; a refusal's 409 has `code` and `error`.
- Three more codes: `restart` (a `pending` trail older than every retry
  could take — about four hours, the sender's own numbers — reads `failed`
  where it is read, never written: "Not known: xbin restarted before it
  had an answer."), `turn` (state `pending`: a workspace agent's
  notification that waits for its turn's end, D383: "Waiting for your
  agent to finish its turn.") and `resolved` (state `none`: what waited
  for the turn's end was withdrawn or decided first). Clients show
  `words`; none holds a closed list.
- What never became a row (a muted tile on an xbind without the inbox, a
  source the person turned off) is one log entry per source, `muted`, with
  no `row`.
- Push off reads by who asks: "…A workspace admin turns them on." for
  someone who cannot, the short sentence for an admin.
- A change that touches only a row's trail is the inbox event op `push`:
  the person's change counter moves, nothing else of the row does.
- `Row.push` is persisted with the inbox's rows: born with the row in the
  row's own transaction; later changes (the relay's answers, a clear)
  are gathered per person and written once per 2 s window.

## D392 — the relay says why Apple refused

`POST /v1/push` answering 400 `apns_refused` or 502 carries `reason`
(Apple's reason string, as `BadTopic`) and `apnsStatus`; the relay logs a
Warn with the reason and the handle's first 8 characters. xbind keeps the
reason in the trail and on the registration; a relay that sends none
leaves `relay`/`apple` with its code alone. Deploying the relay is the
owner's.

## D393 — phone notifications where people look (web, bx)

- xbind's own page `/xbin/devices` gains **Phone notifications**: the
  status sentence; for an admin, Turn on / Turn off (the `PUT`/`DELETE
  /push/config` that exist), the relay's host, the key check and the last
  errors; for everyone, their registered phones with each one's last
  result, **Send a test notification** with each phone's answer, and their
  log (when, from, what happened).
- The inbox (xbind's own, web): a row says its trail in its facts only
  when something went wrong that the person did not choose and would not
  expect — `stale`, `budget`, `queue`, `relay`, `apple`, `gone` ("not sent
  to a phone" / "not delivered", the words as its title). Never for `off`
  or `no-device` (every row would carry it: the preferences say it once),
  `muted`, `quiet` or `kinds` (the person's own choice), nor for `cleared`
  (reading on the web takes the alert back: the normal course, shown in
  the log). The inbox preferences say in one line when push is off or no
  phone is registered, linking to the page.
  (D396 widened this: the row is always there, and carries Turn on.)
- `bx push status | on | off | test | log`.

## D394 — the app's notification diagnostics (iOS)

Settings, the workspace's Notifications section, in this order: the status
line; Send a test notification (each phone's answer, verbatim); Diagnostics;
then what is there today.

- The status line is the first thing that is wrong, in the app's words
  when the phone knows it and xbind's when the workspace does: not allowed
  on this iPhone (with Open Settings); no token from Apple (the error);
  not registered at the relay (the error, Register again); not registered
  with this workspace (the error, Register again); off for this workspace
  (xbind's words); else "On for this iPhone".
- **Diagnostics**: This iPhone (permission and its parts — lock screen,
  notification centre, banners, sounds; Apple's token: yes with its first
  8 characters, or the error; environment; relay host; relay handle: when,
  or the error; this workspace: registered when, kinds, needs a new handle,
  last sent, last result); Received (the last 50 this app handled: when,
  kind, what happened — shown; shown as "New activity" because it could
  not be opened, with the reason; not shown because you were looking at
  it; removed because it was read elsewhere; opened); The workspace's
  record (`GET /push/status`'s log: when, from, xbind's words); Register
  again; Copy diagnostics.
- The record of what was received is shared between the notification
  service extension and the app through the keychain group they already
  share (the app has no app group, and a new entitlement is not taken for
  this): 50 entries, content-free (id, kind, time, a code). D211 kept the
  tunnel's log out of the disk because it can hold addresses; this one
  holds none.
- Failures are no longer dropped: a failed registration with Apple, with
  the relay or with the workspace is kept with its words and shown;
  permission is read each time the app comes to the front.

### As built (2026-12-21)

- An admin turns push on from the app: with `admin: true` and push off the
  status line's fix is **Turn on** (`PUT /push/config {}`, no
  confirmation), after which this iPhone registers at once. No Turn off in
  the app.
- Needs you says it once: its first row is one quiet line per workspace
  whose status is not On (the status line's own words), opening that
  workspace's Diagnostics. None when it is On, on a new install (never
  asked and never registered: not a fault), or on a build without a relay.
- The received record: keychain service `dev.xbin.pushreceived` in the
  shared group, one item per writer (the extension, the app), a ring of 50
  each. Before the first unlock since boot the extension can read no key
  and write no receipt: the push stays "New activity" and its receipt
  (reason `locked`) waits in the extension's memory for its next write.
- The device's noun is its idiom: on an iPad every sentence of this part
  says "this iPad" (`DeviceNoun` in XbinCore, passed in by the app; the
  status line, its Needs you line, Diagnostics' section and parts, the
  received rows' reasons, the test answer's own row, Copy diagnostics).
  Older sentences elsewhere in the app say "phone" and are left as they
  are; xbind's own words ("Sent to this phone.") are xbind's.
- Debug seam for tests: `-XbinPushPermission denied|notDetermined|…`.
- The UI tests that count phones remove the account's other push
  registrations first (the person's own `DELETE /devices/push/<id>`), and
  every seed of the layout is an informed write (read, then written, under
  one `X-Prefs-Writer`), so a screen the workspace agent made in an
  earlier class does not stay through it (D363).
- Not proven on a real phone: the extension's own writes (a simulated
  push does not wake the extension; the UI tests use the in-app draw).
  Not proven on a real iPad: the noun (simulators only).

## D395 — the app says what it is doing (iOS; amends D213 and D348)

- The mark stays where it is (Home's header, a screen's title) with its
  one working line (D313). Its words are the step: **Connecting**,
  **Signing in**, **Loading tiles**, **Loading the rest**; after 5 s in a
  step its seconds stand beside it as an element of their own. A failure
  reads **Can't connect** (or **Can't sign in**, **Can't load**) with
  "trying again in N s" under it where a retry is due; its reason, in the
  transport's own words, is Home's error row's and Connection's, not the
  bar's (as built, below). **Offline** is only a phone without a
  network. The mark opens Connection.
- D213 holds for behaviour: nothing above the transport branches on
  tunnel or internet. It is amended for words: the reason line and the
  Connection screen say what the transport is doing ("reaching the relay",
  "dialling the workspace", "the workspace didn't answer in 8 s").
- A refresh is one at a time, in named steps, each with a deadline; a
  step that fails is recorded, never swallowed; a refresh that failed runs
  again when the transport comes back and when the event stream reopens.
  The last error keeps the underlying reason and shows while offline.
  A request through the tunnel that cannot open its stream in 10 s fails
  over to a new connection instead of waiting for the 60 s idle timeout.
- Connection is for every workspace, direct ones too: the status, the
  steps of the last refresh with their times, live updates (connected,
  reconnecting in N s, stopped and why), Try again, the log, Copy
  diagnostics.

As built (the bar's layout and when "Signing in" begins: changed by D402,
which puts the mark under the title):

- The bar: the title comes first (its layout priority) and the mark gives
  way to it — its second line (a working step's transport words, a
  failure's retry), then its seconds, then its word, never cut mid-word —
  but it never vanishes. Its least form is kept in every bar: the 14 pt
  working line, the warning glyph, `wifi.slash`, so a title gives up at
  most the mark's lead + 14 pt. On Home a working step's least form is its
  word (it is transient, and the word is what this decision is for): the
  workspace's title is cut in the middle while the step lasts. Two earlier
  forms were rejected on their screenshots: a mark that took the title's
  room (the workspace's name cut to "1…"), and one that gave way to
  nothing (a long host as title, and no step or failure in sight).
- A failure's reason is never in the bar: Home shows it whole in its error
  row (also while offline), a screen has it in Connection, VoiceOver hears
  it as the word's value.
- The steps: connect, sign in, whoami; then catalog, screens, the phone's
  arrangement, reports and theme side by side; layout (Home is rebuilt:
  the tiles are in); then branding, sessions, partitions and the agent;
  last the tunnel upgrade. The way in, who the person is and the tiles
  are required: their failure ends the refresh with its reason. Any other
  step's is recorded and what Home had stays.
- One at a time: a caller joins the refresh in flight while it has read
  nothing but who the person is, else the one queued after it; a launch's
  callers (the window, the scene) join any. A failed refresh runs again
  after 2 s doubling to 60 s while the workspace is on screen in front,
  and at once when its tunnel answers or its event stream opens.
- The sign-in step signs in with the device key only when there is no
  usable session and one can be had, as the first 401 did before; its
  events carry no token, key or nonce.
- Debug seams for tests: `-XbinHoldStep`, `-XbinFailStep`,
  `-XbinHoldTunnel`, `-XbinHoldSeconds`.
- Not proven on a device: the tunnel's "reaching" and "checking" phases
  and the stream failover (package tests only: the tunnel's UI tests need
  a rig the Mac does not have).

## D396 — push is turned on where its being off is said (web, shell, admin console; extends D393)

The owner, 2026-12-22, on his own workspace: "I saw 'Push notifications are
off on this workspace: an admin turns them on, and registrations wait until
then.' in devices, in ws settings, especially in Notifications tab that
should be more visible. In admin tile in 'xbin app' and also seemingly
nowhere else - there's no enable push notifications setting it seems". Push
was off there, which is why his iPhone stayed silent. D393's switch sat on
`/xbin/devices`, in `bx` and in the app: none of them a place he looked.

The rule: wherever the off state is said to someone who can turn push on,
Turn on is there, one click, no confirmation. The setting's home is the
admin console's "xbin app" tab. Push stays opt-in (turning it on registers
the workspace with a relay outside it). No new route.

- **Settings › Notifications** (xbind's row, `web/inbox-prefs.js`): shown
  whenever `GET /push/status` answers, first, with xbind's `words` in every
  state. Off is a warning, with Turn on for one who may (`admin`). On, with
  a phone of theirs registered: Send a test notification, each phone's
  answer under the row. "Phones and log" leads to `/xbin/devices#push`. No
  Turn off: a person's preferences tab does not switch the workspace off.
  The navigation's Notifications item wears the needs-you mark only while
  push is off, the person may turn it on and a phone of theirs is
  registered. The mark does not reach the top bar: no settings badge does.
- **Settings › Devices** (the shell's `bx-devices.js`): the dead-end
  sentence is replaced by xbind's words as a warning with Turn on, at the
  top of the section, whenever push is off (with no registration too); the
  small dialog leaves it out while a pairing code is on screen, so the QR
  code, the steps and the foot still fit. The
  shell imports nothing new for it; on an xbind without the status route it
  shows the old sentence under the old condition.
- **A banner for admins** (`GET /alerts`, kind `push-off`, warn): while
  push is off — never where the environment sets the relay — and at least
  one registration exists. It rides the chain the LLM connector's alerts
  use: an admin's own session, the admin console, the shell an admin
  drives; never a non-admin, an ordinary tile, a terminal, a view-as
  session or a person's workspace agent. Its words carry no number and no
  name, so a person's dismissal holds, and they name `/xbin/devices` for a
  shell from before it. The shell's banner has Turn on (the person's own
  session); the admin console's row leads to its xbin app tab.
- **Admin console → workspace → xbin app** (`tabs/apppush.js`): the card
  Phone notifications. The switch: on is `PUT /push/config {}`, off is
  `DELETE`, and neither asks (off keeps the key and every registration);
  greyed where the environment sets the relay. Under it an admin's facts:
  the relay, who turned push on or off and when, the key's last check,
  registrations and how many wait for a new handle, counts, the last
  errors. The console imports no `/vendor` module new to it.
- **`by`** (who turned push on or off) names the person when a tile's page
  did it for them: `user:<id> via <tile>`; before, the console's use read
  as the console's.

What arrives how: the Notifications row, the banner's words and the devices
page come with the upgrade. The Devices line, the banner's button and the
admin card are a workspace's own files and come with `bx builtin update`.

The devices page still asks once before Turn off (its button sits among a
person's own things); the console's switch does not, like its siblings.

## Tests

- xbind: each code of the table from its real cause (unit), the routes'
  access (a person never reads another's trail; an admin never reads
  rows), the test route's per-device answers against a fake relay, the
  state file's write rate, an old state file read.
- relay: the reason passed on; nothing of an envelope in the log line.
- web: the page section and the row's fact in the UI harness against a
  real xbind and the development relay.
- iOS: the status line for each wrong thing (launch arguments and the
  development relay's spool, `XBIN_E2E_PUSH=1`), the diagnostics screen,
  the received record written by the extension; each step word of the mark
  and a failed step against an xbind made slow or unreachable.
- D396: the alert's condition, and that only admins get it (unit, and a
  real daemon); who is recorded as turning push on or off; the
  Notifications row, the Devices line, the banner's Turn on and the admin
  card in the UI harness against a fake relay (`pushDiag`, `devices`,
  `appPush`).
