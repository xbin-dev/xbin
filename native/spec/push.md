# Push notifications — wire formats (v1)

> Status: implemented on the xbind and relay side (`internal/push`,
> `relay/`); the app's Notification Service Extension implements the device
> side against this page and [push-vectors.json](push-vectors.json) — the
> notification inbox's row fields (D347, §2.2, §4.2) included; xbind sends
> pictures, quiet pushes and the clearing push's rules of D438 (§2.4, §4.1),
> and the app is what §2.4, §4 and §4.3 say of it.
> Live
> Activities (§7): xbind and relay implemented and tested; the app side
> (`native/ios/App/Push/LiveActivities.swift`, `native/ios/Widgets`) is
> written against this page and compiles only on the Apple CI.
> Design: plans/native.md §14. Relay operations: relay/README.md.

Three parties:

| Party | Holds | Sees |
|---|---|---|
| **app** (per workspace) | an X25519 key pair; the last few secrets; the relay handle | everything, after decrypting |
| **relay** (run by the xbin project) | the APNs key; handle → device token | handles, tokens, ciphertext sizes, timing |
| **xbind** (self-hosted) | registrations: user, deviceId, handle, device public key, secret | what it notifies about |

## 1. Keys and registration

1. **Device key.** Per workspace the app generates an X25519 key pair
   (CryptoKit `Curve25519.KeyAgreement.PrivateKey`). It is *not* the device-login
   key (that is a P-256 Secure Enclave key; the enclave has no X25519). Store the
   private key in the Keychain in an access group shared with the Notification
   Service Extension, accessible `AfterFirstUnlock` (the extension runs while the
   phone is locked), and with it the workspace's name and the address the
   extension may fetch a notification's picture from (§2.4). Rotating it = registering again with the new public key.

   **The secret** (`push-secret/1` in `features`). The relay and Apple see
   every envelope and could keep them until X25519 is broken; all they would
   need then is the phone's public key, which nobody guards. So phone and
   workspace make a secret with one hybrid exchange, ML-KEM-768 and X25519,
   once the phone is registered, and every envelope's key comes of both, the
   secret and the X25519 agreement (§3):

   ```
   phone      k, K  = a fresh X-Wing key pair, for this exchange alone, in memory
              POST /api/xbin/devices/push {…, "exchange": "<K, base64url, 1216 bytes>"}
   workspace  enc, ctx = HPKE SetupBaseS(K, info = "xbin-push-v2")
              → {…, "exchange": "<enc, base64url, 1120 bytes>"}
   phone      ctx   = HPKE SetupBaseR(enc, k, info = "xbin-push-v2")
   both       secret = ctx.Export("secret", 32)      id = ctx.Export("id", 12), base64url
   ```

   HPKE is RFC 9180 in base mode with KEM 0x647a (X-Wing: MLKEM768-X25519 of
   draft-ietf-hpke-pq), KDF 0x0001 (HKDF-SHA256) and AEAD 0x0002
   (AES-256-GCM); nothing is encrypted with it, only its exporter (§5.3) is
   used. In CryptoKit: `XWingMLKEM768X25519.PrivateKey` and `HPKE.Recipient`
   with `.XWingMLKEM768X25519_SHA256_AES_GCM_256`; in Go: `crypto/hpke`.

   The phone keeps the secret beside the private key and **then** says so with
   its next look (step 4). Until that look the workspace seals as it did
   before. The phone keeps the last four, for notifications that are still on
   their way (APNs holds one for a day) and for a workspace whose store came
   back from a backup. It makes another when the workspace uses none that it
   holds, and when the one in use is a week old.
2. **Handle.** The app registers its APNs device token with the relay, **one
   handle per workspace**: `POST <relay>/v1/handles {apnsToken, topic, env}` →
   `{handle}` (`topic` = the app's bundle id; `env` = `production` |
   `development`). The first workspace that pushes to a handle owns it; another
   workspace gets 403 `handle_bound`. When APNs issues a new token: `PUT
   <relay>/v1/handles/<handle>` with the new token (the handle — and every
   workspace registration — stays; a 404 means the handle is gone: make a new
   one). When the user removes a workspace: `DELETE
   <relay>/v1/handles/<handle>` (cuts that workspace off for good) and `DELETE
   /api/xbin/devices/push/<deviceId>` on the workspace if it is reachable.
   The relay may check a new token with APNs by sending it a silent background
   notification (`{"aps":{"content-available":1}}`, no `xbin` key): ignore it.
   Relay errors are `{"error", "code"}`; the codes: relay/README.md.
3. **Registration with xbind**, with the device session (a human principal; a
   tile is refused). A device session registers under **its own device-login
   id** only (`403` for any other); a registration made with another session
   (the app's password or SSO session before the device is enrolled) lasts
   only as long as that session, and can't take over an enrolled device's id
   (`409`):

   ```
   POST /api/xbin/devices/push
   {"deviceId": "<the app's device id>", "handle": "<relay handle>",
    "publicKey": "<X25519 public key, base64url, 32 bytes>",
    "kinds": ["agent", "tile"],                         (optional; none = all)
    "exchange": "<X-Wing public key, base64url>"}       (optional: a new secret, step 1)
   → {"device": {"deviceId", "kinds", "created", "updated", "lastSent"?,
                 "needsNewHandle"?, "relayError"?, "secretId"?},
      "workspace": "<ws id>", "enabled": true|false, "exchange"?: "<enc, base64url>"}
   ```

   The app registers `["agent", "tile", "account", "test"]` (`account` since
   D181: without it `account.credential` never reaches the device; an older
   xbind accepts any well-formed kind and simply never sends it), and
   `inbox` too where the workspace lists `inbox/1` (D347: the clearing push
   of §4.1, which goes only to a registration that lists it — never to one
   that lists no kinds).
   Keep `workspace`: every payload of this workspace carries it as `ws`.
   `enabled` false = the admin has not turned push on yet (registration still
   succeeds and starts working when they do). Re-register on every launch that
   changes anything (token, key, kinds); it is idempotent per (user, deviceId).
   `GET /api/xbin/devices/push` lists the user's registrations, `POST
   /api/xbin/push/test` sends a test push, `GET`/`PUT /api/xbin/push/prefs`
   read and set `{mutedTiles: [tile path]}`.
4. **Keeping it working.** On launch and when coming to the foreground, per
   workspace, `GET /api/xbin/devices/push?secrets=<id>,<id>,…` and find this
   `deviceId`. `secrets` names every secret the phone holds, and an app that
   knows secrets sends it with every such request, empty when it has none.
   That is what the workspace goes by, for this login's own registration:
   - the one made last is used from the first look that names it;
   - the one in use stays in use while it is named;
   - a look that names the one before it and not the one in use puts the one
     before it in use again: the phone came back from a backup, or the look
     was sent before the phone had the new one and came late. The workspace
     keeps that one former secret for this;
   - a look that names neither ends it: the phone came back from a backup
     further back, or an app from before secrets was put back on it (its
     look has no `secrets`). Its notifications are sealed to the X25519 key
     alone again, which every app opens, until the next exchange. So does a
     registration with another `publicKey`. xbind's log has a line for each
     change, a warning for this one.

   The answer's `secretId` is the one in use; none: the X25519 key alone. In
   the list:
   - **missing** → register again (step 3). Registrations go when the user is
     signed out everywhere, disabled or deleted, when the device is removed
     (revoked on its own, `?devices=1` on sign-out-everywhere, a password
     change with `removeDevices`), when its device session signs out
     (`POST /logout`), when the owner token it registered with is rotated,
     when the session that registered it ends (one made before enrolling),
     when an admin revokes the registration, and when APNs
     reports the device token dead. Register with the device-login
     `deviceId`, from the device session, once the device is enrolled —
     that is the id revocation matches, and the only id that session may
     register;
   - **`needsNewHandle: true`** → the relay will not deliver to this handle for
     this workspace any more (`relayError`: `handle_bound` — the workspace
     re-registered with the relay, e.g. after an admin rotated its relay key;
     `handle_unknown` — the relay no longer knows the handle). Make a fresh
     handle (`POST <relay>/v1/handles`, and `DELETE` the old one) and register
     again with it. xbind skips such a registration until then; it never
     deletes it for this.

## 2. Payload

The plaintext is the UTF-8 JSON of:

| Field | Type | Meaning |
|---|---|---|
| `v` | int | `1` |
| `ws` | string | the workspace's push id (`workspace` from the registration) |
| `kind` | string | `agent.permission`, `agent.question`, `agent.turn`, `tile`, `tile.<kind>`, `account.credential`, `test` |
| `title` | string | plain text, at most 120 characters |
| `body` | string | plain text, may contain `\n`, at most 1000 characters |
| `link` | string | workspace-relative: `c/<tile>/[path][?query][#fragment]` for a tile, `agent/<session id>` for an agent session, `xbin/<page>` for one of xbind's own pages, `""` = none |
| `collapseId` | string | notifications with the same one replace each other (`""` = none) |
| `agent` | object, optional | the workspace agent's kinds only (`agent.approval`, `agent.changeset`, `agent.ask`, `agent.done`, `agent.clear`; D241): the request, set or conversation the notification is about, the person's count, what to take back — §2.1 |
| `id` | string, optional | the notification's inbox row (D347; `n_` and 20 of `0-9a-v`): `POST /api/xbin/notifications/<id>/read` when it is opened — §2.2 |
| `level` | string, optional | `quiet` \| `normal` \| `important` — how it interrupts (§4 step 4) |
| `group` | object, optional | `{key, title?}`: the place inside its source (an agent template's conversation `c=42`, xbind's `agent/<session>`): the phone's thread |
| `badge` | int, optional | the person's `counts.badge` in this workspace: what stands on their phones or waits for them there, each once; what they put away on the web is still in it |
| `count` | int, optional | with `id`: the send it is (the row's `count`), which a press (§2.3) and a dismissal told late (§4 step 7) name |
| `actions` | array, optional | a tile's buttons: 1–4 of `{id, label, icon?, destructive?, input?: {placeholder?, button?}, open?}` — §2.3 |
| `person` | object, optional | `{name}`: the person the notification is from, whom `picture` shows — §2.4 |
| `picture` | string, optional | the link's token of the notification's own picture: `GET <workspace>/api/xbin/push/picture/<picture>`, no credential, for a day — §2.4 |
| `icon` | string, optional | the tile's icon: a PNG in base64 (RFC 4648 §4, padded) — §2.4 |
| `inbox` | object, optional | `inbox.clear` only: the rows whose alert is to go — §4.1 |

Kinds (registration `kinds` match a kind and everything under it: `agent`
matches `agent.turn`; `test` is always delivered):

| kind | raised when | link |
|---|---|---|
| `agent.permission` | an ACP session's `permission.request` is still unanswered 3 s later | `agent/<session>` |
| `agent.question` | an ACP `elicitation.request`, likewise | `agent/<session>` |
| `agent.turn` | a turn ends (`turn.end`), except when the user cancelled it: `quiet` when it went through, `normal` when it stopped on an error | `agent/<session>` |
| `tile`, `tile.<kind>` | a tile called `POST /api/xbin/notify` | `c/<tile>/…` |
| `tile.partition-switch`, `tile.partition-deleted` | xbind: a tile's partition mode switch is requested (its managers), or deleted the person's partition | `xbin/partitions` — the partitions page, where managers decide and the person's notice is |
| `agent.approval` | xbind: a request of the person's workspace agent has waited 3 s for their approval (one it filed in the middle of its turn: 3 s after that turn ended, D383) — one a request (collapse `agent-approval:<request id>`; the text is xbind's, never the agent's); past the person's budget one summary (collapse `agent-approval`, link `xbin/agent#needs`) | `xbin/agent#r=<request id>` (an app before D241: `xbin/wsagent`, the holder's path, which it could not open) |
| `agent.changeset` | xbind: a plan, admin changes, or (to an admin) another person's ask waits (one the agent proposed in the middle of its turn: once that turn ended, D383) (collapse `agent-changeset:<id>`) | `xbin/agent#cs=<id>` |
| `agent.ask` | xbind, for the person's agent (its `POST /notify` kind `question`): the agent asks them something; the question rides in `agent.ask`, never the title (collapse `agent-conv:<conversation>`) | `xbin/agent#c=<conversation>` |
| `agent.done` | xbind, for the person's agent (kind `done`): a request of theirs is finished (the same collapse: it replaces that conversation's question) | `xbin/agent#c=<conversation>` |
| `agent.clear` | xbind: what notifications were about no longer waits — sent as a **background** push (§4.1), nothing shown | — |
| `inbox.clear` | xbind (D347, D438): rows that are done or expired, or were put away on another phone — a **background** push (§4.1) to registrations listing `inbox`, at most one every 30 s per device, nothing shown | — |
| `tile.partition-consent` | xbind: a partitioned tile's call into the person's data in another was refused for want of their consent (the workspace policy partitionConsent on; one a day per edge, collapse `partition-consent:<from>→<to>`) | `xbin/partitions` |
| `tile.partition-reset` | xbind: someone else (a tile manager or an admin) reset the person's partition of a tile | `xbin/partitions` |
| `account.credential` | xbind: someone else made a sign-in link, password, single sign-on email or provider change for the person's account, a partition holder (held for them to allow or refuse while the workspace policy credentialResetConfirm is on; collapse `credential:<id>`) | `xbin/partitions` |
| `test` | the user called `POST /api/xbin/push/test` | `""` |

`xbin/partitions` is xbind's partitions page (`GET /xbin/partitions`,
`partitions-page/1` in `GET /api/xbin/partitions`' features): a person's
partitions, consents, personal binds, credentials waiting for them and a
manager's switch decisions. It opens only top-level — never in a frame —
with the person's own sign-in: an app shows it in a browser view of its own
(signed in with a one-shot `POST /api/xbin/web-ticket`), and an app that
doesn't know the link opens the workspace.

### 2.1 The workspace agent's `agent` member (D241)

```json
{"v": 1, "badge": 3,
 "request": {"id": "<24 hex>", "kind": "call", "tile": "apps/invoices", "tileName": "Invoices",
             "expires": 1763400000, "offer": "once",
             "method": "POST", "target": "/api/apps/invoices/links/rebuild",
             "contentType": "application/json", "body": "{\"ids\":[1,2]}", "bodySize": 13, "bodySha256": "<hex>"}}
```

`badge` is what waits for the person in this workspace (requests, change
sets, their agent sessions that wait). `request` (`agent.approval`): `id`,
`kind` (`call` | `session` | `template` | `web` | `mcp`), `tile`,
`tileName` (xbind's name), `tiles` (how many, for a start on several tiles:
`tile` is the first of them; absent for one), `expires` (unix s), `offer` — and, **only when
`offer` is `once`**, the call itself: `method`, `target`, `contentType`,
`body` (whole), `bodySize`, `bodySha256`. `offer: "once"` is xbind's
lock-screen rule (protocol/delegation.md §Events and pushes): the app may
offer Allow once on the lock screen if its own check of the same fields
agrees and the person turned it on. `changeset` (`agent.changeset`):
`{id, items, warned, plan, asks, expires, danger?}` — `danger` (D353):
`delete` or `disable` when the plan holds a line that deletes or disables a
tile, which is approved on the full review only (its path typed): such a
notification offers Review alone, and its title and body say what is asked
("Your workspace agent wants to delete the tile apps/x — open to review.");
any other word is none. `conversation`
(`agent.ask`, `agent.done`): `{id}` — where a Reply goes; `ask`: the
agent's question, at most 200 characters, for the app to draw quoted as the
agent's own words (revealed). `clear` (`agent.clear`): `[collapse id]`. An
unknown `v` is not read. The title and body stay xbind's words with no
request data: what an app before D241 shows.

What the iOS app does with it (D181): it parses `xbin/<page>` for the pages
it knows (`partitions`; any other page is refused, so the notification opens
the workspace), asks `GET /api/xbin/partitions` whether the feature is
listed — not listed (a 404 included) or no answer: it opens the workspace —
and only then shows the page full screen in a web view with no tile bridge
and the chrome cookie store, loading the ticket's URL with `next`
`/xbin/partitions`. A refused or failed ticket is an error with Try again;
the app never loads the plain page (a password form) and never frames it.
Only xbind links its own pages: a tile's notification link is always under
its `c/<tile>/` and an agent's `agent/<id>`, so a tile that names a
`partition-…` kind still shows as that tile's (its actions, Mute included).
A system (sealed) component (`xbin/<name>`, docs/sealed.md) is a component
here too: its link is `c/xbin/<name>/…`, never `xbin/<name>`, which stays
the form of xbind's pages — so an app that predates system components reads
every link as it did.

The kinds' categories and groups (§4):

| payload | category (actions) | `threadIdentifier` |
|---|---|---|
| `account`, `account.<kind>` | `xbin.account` — Review… (foreground, after the device is unlocked) | `<ws>/xbin/partitions` when it links the page, else `<ws>` |
| any other kind linking `xbin/partitions` | `xbin.page.partitions` — Open your partitions (no Mute this tile) | `<ws>/xbin/partitions` |
| `tile`, `tile.<kind>` (a tile's link), unknown kinds | `xbin.tile` — Open, Mute this tile | `<ws>`; with an inbox row per tile and group (§2.2) |
| `agent.permission`, `agent.question` / `agent.turn` / `test` | as before | `<ws>`; with an inbox row `<ws>/agent/<session>` (§2.2) |
| `agent.approval` | by the action matrix (plans/wsagent/ios-stage2.md §3.5): `xbin.agent.request.allow-deny` (Allow once · Deny · Review…), `.allow`, `.deny`, `.review` | `<ws>/xbin/agent` |
| `agent.changeset` | `xbin.agent.changeset.reject` (Reject · Review…) or `.review` — always `.review` for a plan that deletes or disables a tile (`danger`, D353) | `<ws>/xbin/agent` |
| `agent.ask`, `agent.done` | `xbin.agent.conversation` (Reply · Open) | `<ws>/xbin/agent` |

`collapseId` collapses through the relay (APNs' collapse id) as for every
kind. Once the partitions page has loaded, the app opens the rows of that
workspace that link it (`POST /notifications/read`, §4 step 6): a quiet
one is over, any other stands until it is answered or put away — the
workspace listing `inbox/1` alone, the notifications are removed: the page
lists what they said (its notices, the credentials waiting, the consents
asked).

The deep link the app opens is `xbin://<app's workspace id>/<link>`
(plans/native.md §4). Decoders ignore unknown fields; new kinds may appear
(show them like `tile`).

### 2.2 The inbox row's fields (D347)

A push of a notification that has an inbox row (docs/protocol/notifications.md)
carries `id`, `level`, `group` and `badge` after the fields above, which keep
their bytes and truncation: an older app reads them as before. xbind adds
them in the room the relay's envelope leaves — the tile's icon goes first,
then the group's title, the picture with its person (§2.4), the buttons
(§2.3), the group, the badge, the level, the id with the count — so a long text can arrive
with some of them missing; each is read alone. An xbind without the inbox
sends none of them. A decoder reads only well-formed ones: an `id` of the
row shape, a `level` of the three (anything else, `critical` included, is no
level), a `group` object with a `key`, a non-negative `badge` (held to
0…9999).

The iOS app with them (XbinCore `InboxNotice`, `Shared/PushDraw.swift`):

| | drawn as |
|---|---|
| `level` | `important` → `.timeSensitive` (relevance 1), `normal` → `.active` (0.5), `quiet` → `.passive`, no sound, no banner (0.1): it waits in Notification Center. xbind sends quiet ones since D438, to a person who didn't choose `phoneQuiet` `none`; none → `.active`, as before. Never critical. The workspace agent's approvals and change sets stay time-sensitive whatever their level (D241) |
| thread | `<ws>/<tile>/<group key>` for a tile's link with a group — one agent template conversation stacks together, apart from its other conversations; `<ws>/<tile>` without a group; `<ws>/<group key>` for xbind's own groups (`agent/<session>`, `agent-jobs/<job>`; `xbin/partitions` and `xbin/agent` as before); `<ws>` with no row |
| subtitle | the tile and the workspace, "Calendar in Acme" (the tile's last path part, humanized: the extension has no catalog); the workspace alone for every other link |
| `userInfo.nid` | the row's `id`: a tap reads it (§4 step 6), the sweep (§4.2) and a clear (§4.1) take the notification back by it |
| `userInfo.count` | the send (`count`): what a press and a dismissal name |
| `content.badge` | `badge` plus what the app last added for this workspace — what Needs you lists that has no row (a session its person must sign in), less what was put away here and xbind isn't told of yet —, with the other workspaces' last counts. **Never 0**: an alert with a badge of 0 that arrives while the icon has one makes iOS 27 empty the app's Notification Center, itself and the quiet ones that wait there too (measured on the simulator with plain pushes; with none on the icon nothing goes); then the content carries none and the icon's is taken off with `setBadgeCount(0)`, which leaves them (`XbinInboxTests` test14). The app sets the same: with `inbox/2` its own count is xbind's, the rows that stand on the phones, and one put away here isn't counted though Needs you still lists its request; a workspace nothing could be read of keeps its last count |

### 2.3 A tile's buttons (D423)

```json
"count": 1, "actions": [
  {"id": "archive", "label": "Archive", "icon": "archive"},
  {"id": "reply", "label": "Reply…", "input": {"placeholder": "Your reply", "button": "Send"}},
  {"id": "delete", "label": "Delete", "destructive": true},
  {"id": "approve", "label": "Approve", "unlock": true},
  {"id": "open", "label": "See the thread", "open": "c/apps/mail/#thread=42"}]
```

What a button does is not in the payload: xbind keeps it with the row
(docs/protocol/notifications.md §Buttons), and a press is `POST
/api/xbin/notifications/<id>/act {"action", "count", "text"?}` with the
device's session. `open` is a workspace-relative link, as `link`, that the
app opens like it. `actions` comes with a `count` or not at all: all
the buttons or none, dropped before any byte of the title or the body is
cut (a `count` without `actions` is a notification without buttons). A decoder takes them only whole and well-formed — an `id` of the row
shape, a `count` of 1 or more, 1–4 actions, each `id` 1–32 of `A–Z a–z 0–9
. _ -` and its own, a `label` that isn't blank, an `open` that is a link of
the tile the payload's `link` is of — and else shows the notification
without buttons. The relay sees none of it.

The iOS app with them (XbinCore `NoticeActions`; the extension,
`Shared/PushDraw.swift`; the app, `App/Push/NoticeActions.swift`):

- **The category.** Buttons differ by notification, and iOS takes them from
  a registered category, so the extension registers one before it delivers:
  `xbin.do.<12 hex of SHA-256 over the actions>`, the same buttons being the
  same category. It reads the registered ones, adds its own beside the
  app's (which stay), leaves out the dynamic ones no delivered notification
  uses past the newest 24, sets them, and reads them back once: the system
  takes them asynchronously, and a notification delivered before it did
  has no buttons. Like every category of the app's it has
  `customDismissAction` (§4 step 7); one registered without it is made again.
- **What it holds**, in order: the tile's buttons, then Open and Mute this
  tile as every tile notification's. `input` is a text field with its
  `button` ("Send" without one) and `placeholder`; `destructive`, `input`
  and `unlock` ask for the phone to be unlocked (`authenticationRequired`); an `open` one
  brings the app to the front. An `icon` the app doesn't know is left out.
- **A press** runs in the background: one request with the device's session,
  within the time iOS gives. Done: the notification is gone here, and xbind
  clears the others. Anything else — refused, failed, no network, no time —
  is said by a quiet local notification, "Couldn't do 'Archive': <why>", that
  opens the row's place; nothing is kept to be sent later: an "Archive" that
  runs hours after the tap is worse than one that says it didn't. A 202 (the
  tile still works on it) is said the same way, "'Archive' isn't done yet";
  xbind clears that one, here too, when it is.
- **In the app's inbox** the row shows the same buttons; a reply opens a
  field in place, and `acted` is what the row says of the last press.

### 2.4 Pictures (D438)

```json
"person": {"name": "Ann Smith"}, "picture": "3q2-7wABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhs", "icon": "iVBORw0KGgo…"
```

- **`icon`** is the icon of the tile the row is about, in every push of a
  notification about one (a tile's, an agent session's, a job's), unless the
  text needs the room: a square PNG of 64 pixels in a palette, made by xbind
  from its own rendering, 0.1 to 0.5 KB for a drawn icon and never over 900
  bytes. A tile without an icon has the letter plate the shell shows for it.
  A decoder takes at most 4 KB that starts with a PNG's signature, and else
  has none.
- **`picture`** is a token of 43 base64url characters. The extension fetches
  `GET <the workspace's address>/api/xbin/push/picture/<token>` with no
  credential, no cookie and no redirect followed, within its time (it has
  about 30 s in all: 5 s for this), and takes a 200 of at most 128 KB whose
  type is `image/png` or `image/jpeg`: at most 128 by 128 pixels, xbind's own
  encoding. A 404 is unknown or expired (24 hours after the push was made, or
  its row is gone), a 429 too many at once: both mean no picture, and so does
  a workspace that doesn't answer (one reached through the app tunnel alone).
  Then `icon` is drawn. The address isn't in the payload: the app keeps each
  workspace's in the keyring the extension reads (§1.1).
- **`person`** says the notification is a message from someone: `name`, 1–80
  characters. With it the picture is their avatar, and iOS may draw the
  notification as a communication (`INSendMessageIntent`, the app's icon small
  on the avatar); without it `picture`, or else `icon`, is the picture at the
  alert's end (a `UNNotificationAttachment`). `person` may come without
  `picture` (xbind had none, or no room): the name with the tile's `icon`.
- Whose picture it is, and that there is one, only the sealed payload says.
  The link's rules and what it gives to whom: docs/protocol/notifications.md
  §Pictures.

The iOS app with them (XbinCore `NoticePicture`, `NoticePerson`; the
extension, `Shared/NoticePictures.swift` and `Shared/NoticeFetch.swift`, the
one request it makes):

- **The address** is the workspace's own (`https://…`, or the plain `http://…`
  the person entered). A workspace the app reaches through its tunnel and
  whose address is plain `http` on some network has none: away from home that
  address is somebody else's.
- **Decoded, then drawn.** A PNG or a JPEG by its first bytes, whatever it is
  called; its header's size at most 256 pixels a side before anything is
  decoded; encoded again, so iOS is handed no bytes that came from elsewhere.
- **A person's message** (`INSendMessageIntent`, donated as incoming, the
  content updated from it): iOS puts the name where the title was and shows no
  subtitle, so the title's words are the first line of its text, without the
  name when they began with it ("Ann Smith: lunch on Friday?" is Ann Smith,
  "lunch on Friday?"). The donation
  carries the name, the picture and hashes that tell one sender and one
  conversation from another, never the words. It goes with the workspace.
- **The notification comes first.** The text, the row's id and the buttons
  are set before any of this; no picture, a bad one, iOS refusing the
  donation or giving back a content that isn't the notification whole, the
  extension's time over: it is delivered without. What came of it is in the
  received record (§4.3).
- **The app's list** draws the same: the row's own `picture` by the person's
  session, its tile's icon small on it, else the tile's icon.

## 3. Sealing

Given the device's public key `R` (32 bytes), the secret in use `S` (32
bytes, §1.1; a registration may have none) and the payload bytes `P`:

```
e, E   = a fresh X25519 key pair (per notification)
shared = X25519(e, R)                                  32 bytes; refuse all-zero
key    = HKDF-SHA256(ikm = S || shared,                64 bytes
                     salt = E || R,                    64 bytes
                     info = "xbin-push-v2",            ASCII
                     length = 32)
         without a secret: ikm = shared, info = "xbin-push-v1"
n      = 12 random bytes
ct     = AES-256-GCM-Seal(key, nonce = n, plaintext = P, aad = none)
                                                       ciphertext || 16-byte tag
```

The envelope:

```json
{"v": 1, "epk": "<base64url E>", "n": "<base64url n>", "ct": "<base64url ct>"}
```

base64url is RFC 4648 §5 **without padding**. `ct` is at most 3200 characters
(the relay refuses more); xbind trims `body`, then `title`, until the payload
fits 2300 bytes. A secret takes no room, and an envelope looks the same with
it: `v` stays 1, for the relay takes no other.

`S || shared` is a hybrid shared secret as NIST SP 800-56C Rev. 2 §2 has it.
Whoever records envelopes needs `S`, which ML-KEM-768 protects. Whoever gets
at `S` later, from the server's disk or a copy of it, still needs the
agreement, whose `e` nobody has any more. Both together, a copy of the
workspace's store and a way to break X25519, open what was recorded under
the two secrets that copy holds, the one in use and the one before it: two
weeks or so for a phone that is opened every week. A phone still opens what
is sealed to its X25519 key alone, so the secret keeps envelopes closed; it
does not prove who sealed one.

Opening (the extension), with the device private key `r`, once with each
secret the phone holds for the workspace and once without:

```
shared = X25519(r, E);  key = HKDF-SHA256(S || shared, salt = E || R, info, 32)
P      = AES-256-GCM-Open(key, n, ct)   — failure = not this secret, or not for this key
```

In CryptoKit:

```swift
let epk = try Curve25519.KeyAgreement.PublicKey(rawRepresentation: e.epk)
let shared = try priv.sharedSecretFromKeyAgreement(with: epk).withUnsafeBytes { Data($0) }
let key = HKDF<SHA256>.deriveKey(inputKeyMaterial: SymmetricKey(data: secret + shared),
    salt: e.epk + priv.publicKey.rawRepresentation,
    info: Data("xbin-push-v2".utf8), outputByteCount: 32)
let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: e.n),
    ciphertext: e.ct.dropLast(16), tag: e.ct.suffix(16))
let payload = try AES.GCM.open(box, using: key)
```

## 4. What the device receives

The relay sends APNs (`apns-push-type: alert`, priority 10 unless xbind asked
for 5 — it does for a quiet one —, expiration 24 h, `apns-collapse-id` = a hash of `ws` and the
`collapseId` when there is one):

```json
{"aps": {"alert": "New activity", "mutable-content": 1, "sound": "default"},
 "xbin": {"v": 1, "epk": "…", "n": "…", "ct": "…"}}
```

The Notification Service Extension:

1. reads `userInfo["xbin"]`; absent or `v` ≠ 1 → leave the notification as is;
2. tries each workspace's private key, with each of its secrets and without
   (a few at most; the GCM tag tells the right one) — none opens it → leave
   "New activity";
3. checks the payload's `v` = 1 and `ws` = the workspace whose key opened it
   (else treat as unopened);
4. sets `title`, `body`, `threadIdentifier` = `ws` (grouping per workspace;
   xbind's notices linking one of its pages: `ws/xbin/<page>`, a group of
   their own, §2; with the inbox row, per source and group, §2.2),
   `userInfo` = `{ws, kind, link}` (and `nid`, §2.2), a category per kind
   and link (§2's table; each with `customDismissAction`; actions such as "Mute this tile" call `PUT
   /api/xbin/push/prefs` from the app — for a tile agent session's
   notify_user, link `agent/<session>`, the session's tile), and — with
   the inbox row — the
   interruption level, subtitle and badge of §2.2, then the picture (§2.4);
5. delivers, having written down that it did (§4.3). With the app in front a
   quiet one is presented in Notification Center alone, any other with its
   banner — but when the app is at the very place the link names: a quiet one
   is over there and isn't presented, any other waits in Notification Center
   without a banner (`willPresent`; with `inbox/1` alone neither is
   presented). The place is the same agent session, terminal,
   scheduled job or xbind page (the partitions page included: it updates
   itself), and for a tile's link with a fragment the same place inside the
   tile — the fragment the tile's view is at now (a native view's document
   hash, which the agent template keeps at its conversation: `c=42`; a web
   tile's, the one it was opened at) — never merely the same tile; a link to
   the tile itself, at the tile;
6. on a tap (or Open, Review…) the app opens the link and, for a
   notification with `nid`, sends `POST /api/xbin/notifications/<nid>/read`
   with the device's session. That ends a quiet row, on every device. A row
   that isn't quiet is marked `opened` and stands: iOS took the alert away,
   the row stays in the app's list and on the badge until it is done or put
   away. Opening a place directly in the app does the same for
   the rows whose link names exactly that place, and so does a window
   that shows it when the app comes to the front or a row about it arrives,
   once for each row;
7. when the person **swipes one away**, that is where it is put away on the
   phones: the category's `customDismissAction` tells the app (and since iOS
   tells of one alone of a stack cleared together, the app compares what is
   still delivered when it next runs), and it sends `POST
   /api/xbin/notifications/dismiss {"ids": ["<nid>", …], "seen": {"<nid>":
   <count>, …}}` with the device's session. The web's pop-up stays. Without a
   connection it keeps the ids and sends them when it has one: the call is
   idempotent, at most 500 ids, and `seen` — the payload's `count` — keeps it
   from putting away what was sent again since. The app's own Dismiss is the
   same. A workspace with `inbox/1` alone is told nothing: there a dismissal
   is every surface's.

   **What is no dismissal.** An alert that was tapped, whose button was
   pressed, that a clearing push or a sweep took off, that a new send
   replaced, or that iOS let go of after a week isn't there any more either.
   So the phone keeps a book of the alerts it was handed (XbinCore's
   `AlertLedger`): what went for a reason the app knows leaves it as that
   happens, and one is put away only when it is missing from Notification
   Center twice, 4 s apart — a tap says so a moment after the alert is
   gone. It isn't judged at all when it was handed over less than 15 s ago
   and wasn't there yet, when it is 6½ days old, while the person lets the
   app keep nothing in Notification Center, or (until it was seen there) while
   iOS holds alerts for its Scheduled Summary; and a book from another phone,
   another install or another build of the app says nothing. In doubt the row
   stands: a badge too many beats something that waits and isn't seen.

Live Activity updates cannot be decrypted by an extension, so they carry only
generic state (running, waiting, elapsed): §7.

### 4.1 Background pushes (`agent.clear`, `inbox.clear`)

With relay type `background` (relay/README.md; listed in `GET
/v1/workspace` → `features`) the device receives
`{"aps": {"content-available": 1}, "xbin": <envelope>}` at priority 5: no
alert, no extension. The app opens it in `didReceiveRemoteNotification`
with the same keys and rules (§3, §4 steps 1–3), removes the delivered
notifications whose `collapseId` the payload's `agent.clear` names, and sets
the badge. iOS rations these and delivers none to an app the person
force-quit, so the app also sweeps on foreground and background refresh.

`inbox.clear` (D347) is the inbox's. Its payload is `{"v": 1, "ws",
"kind": "inbox.clear", "title": "", "body": "", "link": "", "collapseId":
"", "badge": <counts.badge>, "inbox": {"v": 1, "ids": ["n_…", …], "seq":
<the person's seq>}}` (a vector in §5), `badge` and `seq` as they were
after the change. xbind sends it for rows whose alert is to go from the
phones (D438): one that isn't quiet when it is **done** (`resolved`), when it
**expired**, when it was put away on **another phone**, or past the inbox's
bound — **never** because it was put away or opened on the web; a quiet one
when it was read or dismissed anywhere else, or its week is over (an expiry
and a week are seen when the person's inbox is next touched: nothing walks
the rows). It names each such row that may have been pushed: never one the
change itself added, nor one never pushed. Nothing is sent for a row that is
off the phones already, nor for a change that brings one back. It goes:

- only to registrations whose `kinds` list `inbox` (or `inbox.clear`) — the
  app registers it where `inbox/1` is listed; one that lists no kinds takes
  every alert but never this, so an older app gets none;
- never to the device whose own session made the change (the row's `via`
  is `device:<its id>`): it knows; every other one of the person's gets it;
- only where the relay lists `background`; nothing while push is off;
- per registration at most one every 30 s, with 1–24 ids: one out of its
  window gets the change's newest 24 at once, and a window opens; ids
  arriving inside it go with the next push at its end, carrying the newest
  `badge` and `seq`; past 24 waiting the newest 24 stay and the rest are
  left to the sweep. A bulk change (hundreds of quiet rows read at once)
  is one push, and at most one more 30 s later.

What waits is held in xbind's memory and dropped on a restart; a full queue
drops a push. Like `agent.clear` it is best-effort: iOS rations background
pushes and delivers none to an app the person force-quit — the sweep
(§4.2) is the mechanism, this push the shortcut. The app reads an `inbox`
member of `v` 1 (at most 64 ids), removes the delivered notifications whose
`nid` it names, sets the badge from `badge` (§2.2) and sweeps (§4.2).
Another `v` is not read.

### 4.2 The sweep (`inbox/1`)

What a background push may never deliver the sweep does whenever the app
runs: on every activation, on background refresh and on each
`notifications` event while its events socket is up, per workspace that
lists `inbox/1`. The first read is the inbox's list (`GET
/api/xbin/notifications?view=inbox`, every live row); after it `GET
/api/xbin/notifications?since=<seq>` reads what changed (pages while
`more`), and a `reset` answer is a fresh list. Every row is answered as the
phones have it: one put away on a phone reads `dismissed`, one put away on
the web alone still `unread` (its `away` says so). Then a delivered
notification with `nid` goes from the phone when its row is `read` (a quiet
one), or out of the inbox (dismissed, resolved, expired), or — every live row held — not
live and delivered before the sweep began (a newer one may be a row the
sweep hasn't seen yet). Notifications without `nid` stay. The badge is set
from the rows held and what Needs you lists, each thing once.

### 4.3 What the phone records and shows (D394)

The extension and the app each keep a ring of what they did with a
notification, the newest 50, in the Keychain group of step 1 (service
`dev.xbin.pushreceived`, account `nse` for the extension's and `app` for
the app's: an item each, so neither overwrites the other's write;
`AfterFirstUnlock`, as the keys). An entry is content-free JSON — never a
title or a body: `{"i": <the notification's identifier>, "r": <nid>, "k":
<kind>, "w": <the app's workspace id>, "t": <seconds>, "o": <what>, "x":
<why>, "p": <picture>}` (empty members left out). `o` is `shown` (the extension drew it),
`unopened` (it stays "New activity"; `x`: `none` — no `xbin`, `envelope` —
not `v` 1 or of a wrong size, `locked` — the phone wasn't unlocked since it
started, `no-keys`, `no-key` — no key opens it, `payload` — opened but not
a payload, `workspace` — its `ws` isn't the key's workspace), `here` (no
banner: §4 step 5), `removed` (taken back, `x`: `done`, `expired`, `read`,
`dismissed` on another device, `cleared` by a push that named it: §4.1,
§4.2), `dismissed` (put away here; `x` `app`: in the app's list) or `opened`
(§4 step 6). `p` says what it was drawn with: `own`, `icon` or `none`, `+p`
as a person's message or `-p` that iOS refused, and `/<why>` its own picture
isn't it (`address`, `tunnel`, `offline`, `time`, `gone`, `busy`, `redirect`,
`status`, `size`, `type`, `bad`).

Beside it, service `dev.xbin.alerts`: `nse`, the newest 64 alerts the
extension handed to iOS, numbered (`{identifier, workspace, nid, count, when,
counted}`), written by it alone; and in the app's own Keychain group `app`,
the book of §4 step 7 and what was put away and not told yet. Before the first unlock after a start the Keychain gives neither the
keys nor the record: the extension keeps the entry in memory for its next
write. Settings → the workspace's Notifications shows, per workspace, one
status line — the first of: no relay set, notifications not allowed (or
shown nowhere) on the phone, no APNs token (Apple's error), no handle (the
relay's error), not registered (xbind's error, `needsNewHandle`, missing
from `GET /api/xbin/devices/push`), push off (`GET /api/xbin/push/status`'s
`words`, with Turn on — `PUT /api/xbin/push/config {}`, then a fresh
registration — when its `admin` is true; an older xbind's `enabled:
false`; another `why` of it, its `words`). The same line heads the app's
notification inbox when it isn't on, except on a phone never asked for
permission and never registered there (no handle, no step, not listed).
`POST /api/xbin/push/test`'s `results[].words` per phone, as
they come (`pending`: no answer yet; a 409 has a `code` and no words: the
status's sentence for that code, else its `error`), and Diagnostics:
the permission's parts (what comes through a Focus and the Scheduled Summary
among them), how many put away here wait to be told, the token's first 8 characters, the environment,
the relay, the registration and its last result, the merged rings (each
with its picture's fate), and `GET
/api/xbin/push/status`'s `log` where xbind answers it.

## 5. Test vectors

[push-vectors.json](push-vectors.json) (generated by
`internal/push/seal_test.go`, checked by it and by the app's own code,
native/tools/app-check): each vector gives the recipient and ephemeral private keys,
the nonce, the intermediate `sharedSecret` and `key`, the exact `plaintext`, and
the resulting `envelope`; one sealed with a secret gives that `secret`, too. A
device implementation must (a) open every
`vectors[i].envelope` with `recipientPrivate` (and `secret`) to exactly
`plaintext`, and none that has a `secret` without it, (b)
reproduce `envelope.ct` from `ephemeralPrivate` + `nonce`, (c) fail on every
entry of `invalid`, and (d) make `exchange.secret` and `exchange.id` of
`exchange.encapsulated` with the X-Wing key whose 32-byte seed is
`exchange.phonePrivate`. The vectors after the first three carry the inbox row's
fields (§2.2): an important tile notification with a group, an agent turn
with xbind's group, a quiet one without a group; the first three are the
payloads an older xbind sends, byte for byte. Then one with a tile's
buttons (§2.3), one of each kind; three with pictures (§2.4): the tile's icon
beside every other field of a row, a person's picture with its link, and a
quiet agent turn. The last is an `inbox.clear`
(§4.1) naming two of those rows; the two after it are sealed with the
exchange's secret.

## 6. Versioning and security notes

- The envelope and payload `v` are 1. A new way of sealing changes the HKDF
  `info` (a new form of the envelope `v`, too: then the relay first); xbind
  sends it only to a phone that said it can open it.
- Each notification uses a fresh ephemeral key, but the device key is long-lived:
  someone who later steals it, and the secrets with it, can read what they
  recorded while the phone's last four secrets were in use, about four weeks
  on a phone that is opened every week. Without a secret that is everything
  since the phone was registered.
- Sealing without a secret goes on for apps and workspaces from before it.
  What it takes to end that: every phone that is still used opened once with an
  app that makes secrets (`secretId` in `GET /push/devices`, for an admin).
- The relay learns which handles a workspace notifies and when — not what. Its
  collapse ids are hashes; xbind never sends tile paths or session ids in
  clear.
- Live Activity pushes (§7) are the one unsealed channel: the relay and APNs
  see that an agent turn runs, waits or ended, since when and how many
  requests wait — never a name, a title or text (the relay refuses any) —
  and a push-to-start's `ws` and random `ref`.

## 7. Live Activities

The app shows an agent turn as a **Live Activity** (the lock screen and the
Dynamic Island): which session, running or waiting for you, since when, how
many requests wait. It is **generic on purpose**. An ActivityKit payload is
decoded and drawn by the system before any code of the app runs, so it can't
be sealed; xbind sends only the state below and the relay builds the APNs
body from it, refusing anything else (relay/README.md §Live Activities).
Names — the workspace's, the session's — exist only on the device. The
decisions: D102.

### 7.1 The card

ActivityKit attributes type `AgentActivityAttributes` (XbinAgent), fixed for
the activity's life; all strings, a missing one reads as `""`:

| Field | Set by the app | In a push-to-start |
|---|---|---|
| `ws` | xbind's push id of the workspace (`workspace` of §1.3), or `""` | the same |
| `ref` | `""` | the reference the app registers the token under (§7.3) |
| `workspace`, `session` | display names | `""` (the widget looks `ws` up in the app's push keyring) |
| `appWorkspace`, `sessionID` | the app's workspace id and the agent session id — the card's link `xbin://<appWorkspace>/agent/<sessionID>` | `""` (the link opens the workspace) |

Content state (`ContentState`, `AgentActivityState`):

```json
{"phase": "running" | "waiting" | "idle", "since": <unix s, the turn's start; 0 = unknown>, "pending": <0–99>}
```

`waiting` = a permission request or a question is unanswered (or the agent
says `waiting_permission`); `pending` counts both; `idle` = the turn is
over (the last state, shown until dismissed). Decoders are lenient: an
unknown phase reads as `running`, a missing number as 0.

A card is **one turn**: it starts when a turn has run 10 s (quick turns at
the desk never flash one), at once when it waits for the user, or when the
app leaves the foreground mid-turn (ActivityKit starts activities only from
the foreground); it ends at the turn's `turn.end` (idle, dismissed 10
minutes later). A card the user swiped away stays away for that turn —
the app remembers it across a relaunch, and xbind starts none by push (the
app's DELETE, §7.3). One card per session: a card the app started before
its process ended is taken back at launch, never started again; when
xbind started one because the app's own never reached it (§7.4), the
pushed card — the one xbind follows — stays and the app's ends.

### 7.2 Tokens and handles

ActivityKit gives the app one push token per activity (its updates) and one
per app (push-to-start). Each goes to the relay as a **Live Activity handle
under the workspace's device handle** (§1.2):

```
POST <relay>/v1/handles {"apnsToken": "<hex>", "topic": "<bundle id>", "env": …,
                         "pushType": "liveactivity", "parent": "<the workspace's device handle>",
                         "start": true}                     (the push-to-start token only)
→ {"handle"}
```

It lives, binds and goes with its parent: deleting the parent (removing the
workspace from the app), a rotation that orphans it (`needsNewHandle`), or
APNs killing the device token takes the Live Activity handles along — the
app makes new ones under its new device handle. The same token under the
same parent answers the same handle. The first push to the device handle or
any handle under it binds them all to the pushing workspace. A parent holds
one push-to-start handle (it takes `start` events only; a new token
replaces it) and at most 16 activity handles (they take `update` and `end`
only; the least recently used go first, never the push-to-start handle). An
`end` APNs took retires the activity's handle at the relay; the app also
deletes (`DELETE /v1/handles/<handle>`) the handles of a card it ends or
loses, and one xbind answered 404 for.

### 7.3 Registration with xbind

- **Push-to-start**: the device's registration carries it —
  `POST /api/xbin/devices/push {…, "startHandle": "<Live Activity handle>"}`
  (absent keeps the one registered, `""` removes it: the user turned
  push-started cards off). A new device `handle` drops it and every
  activity registration (they hang off the old handle at the relay);
  `GET /api/xbin/devices/push` shows `pushToStart: true` and
  `activities: [session]` per device.
- **An activity**: once ActivityKit hands its update token,
  ```
  POST /api/xbin/devices/push/activities {"deviceId", "session": "<agent session id>", "handle", "since"?}   (one the app started)
  POST /api/xbin/devices/push/activities {"deviceId", "ref": "<attributes.ref>", "handle"}                   (one xbind started)
  → {"activity": {"session", "created", "ended"?: true}}
  ```
  `since` is the turn's start the card shows (unix seconds); xbind takes it
  only for a turn it did not see begin (the user had no device then), so
  its updates keep the card's clock. `ended`: the turn is over already —
  xbind sends the card its `end` and keeps no registration; the app ends
  the card too. A push-started card whose turn ended before its token came
  is answered so for 4 hours (xbind remembers its ref, in memory); after
  that, after an xbind restart, and for a ref xbind never gave (a start
  another workspace sent under this one's `ws`) the answer is 404, and the
  app ends the card: a card it can't place — no workspace with that `ws`,
  or xbind's 404 — never stays up.
  The session must be the caller's (404 otherwise); the registration is the
  caller's own (the device session: its own `deviceId`, 403 otherwise).
  `DELETE /api/xbin/devices/push/<deviceId>/activities/<session>` when the
  user dismissed the card (→ 204): xbind stops pushing to it and starts no
  card for the session on that device by push for the rest of the turn —
  also when the card was never registered (its registration failed), so
  the app sends it for every dismissed card. 404: neither a registration
  nor a running turn of the caller's by that id.

### 7.4 What xbind sends

xbind follows the agent sessions of users with a registered device from
their events (a session whose user has none left, or while push is off, is
no longer followed: its next turn starts afresh) and posts to the relay (`POST /v1/push {handle, type:
"liveactivity", activity, priority}`, relay/README.md):

| When | `event` | To | Priority |
|---|---|---|---|
| the phase or the pending count changes | `update` (+ `staleDate` now + 4 h) | each registered activity of the session | 10 for `waiting`, else 5 |
| `turn.end`, the session going busy → idle, error, exited, or closing | `end` (idle, + `dismissalDate` now + 10 min); the registrations go | the same | 10 |
| a turn still busy after 30 s, on a device with a `startHandle`, `agent` kinds, no card for the session, and none the user dismissed this turn | `start` (`ws`, a fresh random `ref`, the state) | the device's `startHandle` | 10 |
| the device's registration goes (`DELETE /devices/push/<id>`, the device removed or signed out, sign-out-everywhere, an admin's revoke) | `end` (idle, dismissed at once) | each of its activities | 5 |
| xbind starts (agent sessions do not outlive it) | `end` | every registered activity | 5 |

`timestamp` is unix seconds, strictly increasing per session (the device
drops an update older than what it shows). The relay's 410, `handle_bound`
or `handle_unknown` for an activity's handle drops that registration (for
the `startHandle`: the start handle — and so does a `start` the relay
answers `bad_request`, a handle it does not hold as push-to-start); the app
registers the next one — no `needsNewHandle` round for these. Limits: 240 updates/hour per activity
(burst 30), 240 activity registrations/hour per person (burst 30). An
update over its limit is not dropped: once the limit allows again, the
activity gets the turn's state as it is then (nothing, if it is back to
what the card shows).

A push-started card's token reaches the app in the background
(ActivityKit's `activityUpdates` / `pushTokenUpdates`); the app registers it
by `ref`, and xbind answers with the session and sends what changed since
the start (or `ended` and the end, §7.3). A registration that failed —
offline, a 5xx or 429, the app suspended mid-way — is retried when the app
next becomes active, for the app's own cards as for push-started ones.

### 7.5 The workspace agent's card (D241)

A card of its own type, `WorkspaceAgentActivityAttributes` (XbinAgent):
`{ws, ref, workspace, appWorkspace}` (a push-started one carries `ws` and
`ref` only); content state `{"phase": "running" | "waiting" | "paused" |
"idle", "since": <unix s>, "pending": <0–99>, "agents": <0–99>}` — one per
workspace while the person's agent works or something waits for them;
`agents` counts the tile agents it started that are working. Registered as
the Activity `{agent: true}` (§7.3; the store's session `@agent`), its
push-to-start token as the registration's `agentStartHandle`; relay activity
`kind: "agent"`. xbind's side: protocol/devices.md §The workspace agent's
card; the app's: plans/wsagent/ios-stage2.md §5.

## 8. Relay registration and proof of work

xbind mints the workspace's relay key with `POST <relay>/v1/workspaces`.
A relay may ask for a proof of work (`-registration-pow`,
relay/README.md §Proof of work): xbind reads `GET
/v1/workspaces/challenge`, finds the first decimal nonce with SHA-256
(`challenge ":" nonce`) starting with `bits` zero bits (at most 28), and
posts `{"pow": {"challenge", "nonce"}}`; a 401 `pow_required` /
`pow_invalid` carries a fresh challenge, solved once more. The app is not
involved.
