# Protocol: delegation (a person's workspace agent)

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
how a sealed system component acts as its person (the delegate call), the
routes the person's clients and the agent call about it (`/delegate/…`):
the switches, approval requests and tickets, standing approvals, admin
change sets and the audit log. The rules — who may delegate, what a
delegate reaches, what a tile sees — are in
[auth.md §Delegation](/docs/auth.md#delegation-a-persons-workspace-agent).

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it. Three callers appear:

- **the person** — their own top-level credential: a browser session, the
  app's session or a device's. Never a view-as session, a tile's
  credential or the root token. **Everything that grants is the person's
  alone**: approving a request, a standing approval, resuming a paused
  agent, the admin opt-in, deciding a change set, reading the log;
- **the agent's page** — the sealed component's own frame, when its token
  was minted under the person's own login. It shows the agent's cards, and
  it renders what the agent wrote — so it only **reads** (the state, the
  requests, the standing approvals, the change sets) and may **pause** the
  agent. A script injected into it can approve nothing. The approval
  itself is given in chrome xbind serves, or in the app;
- **the agent** — the sealed component's backend making a *delegate call*
  (below). It asks; it never answers itself.

Nothing on this page exists until an admin turns workspace agents on
(`PUT /delegate/workspace`), and no credential delegates on an xbind that
ships no sealed workspace-agent component.

## The delegate call

A person's partition of a sealed component that holds delegation calls
xbind **as that person** by sending its own instance token under another
scheme, on the gateway socket:

```
Authorization: XBin-Delegate <XBIN_TOKEN>
```

- The same token as `Bearer` is the component itself (its own kv, vault,
  bus…). Under `XBin-Delegate` it is the person the partition belongs to.
  Nothing the caller sends names the person.
- Honoured on the **gateway socket** only (`XBIN_GATEWAY`), and only on
  `/api/…`. Everywhere else — the console listener, `/c/`, `/ws/…`,
  `/docs/`, a device's tunnel — it is no credential: `401`.
- `403 {error, refusal}` while delegation is off: `paused` — the person
  paused their agent; `workspace-off` — the workspace's switch; `no-sandbox`
  — an xbind that runs tiles without sandboxes (`--isolate` off; `--dev`
  and `--no-auth` excepted); `no-agent` — the person wasn't given an agent
  (§The switches: the admin role alone gives none); `held` — the agent
  is held on this xbind (`held` of `GET /delegate/state`).
- A request that carries the scheme is judged as the delegate's or refused,
  whatever else it carries.
- A call to a tile's API carries **these request headers and no other**
  to the tile: `Accept`, `Accept-Encoding`, `Accept-Language`,
  `Content-Type`, `Content-Length`, `If-Match`, `If-None-Match`,
  `If-Modified-Since`, `If-Unmodified-Since`, `Range`, `Cache-Control`,
  `User-Agent` (xbind adds its `X-XBin-*`). Cookies, `Origin`, forwarded
  addresses, `Content-Encoding` and every `X-…` switch are dropped: a
  header a tile could act on would be a part of the call nobody approved.
- A tile's answer never sends the call on: `Location`, `Content-Location`
  and `Refresh` are removed from it (the status stays). Every request is
  judged as it arrives, on its own.
- The method judged is the method made: `X-HTTP-Method-Override`,
  `X-HTTP-Method` and `X-Method-Override` are removed before a tile sees
  the call, and a call whose query carries `_method` is refused (`403`).

Request headers a delegate may add (xbind reads them at the gate and never
forwards them):

| Header | Meaning |
|---|---|
| `X-XBin-Agent-Session: <id>` | the agent session (handle) the call runs under — required on every call but the bootstrap ones ([Agent sessions](#agent-sessions)). It is where the conversation's scope and model come from; `X-XBin-Agent-Model` is ignored |
| `X-XBin-Dry-Run: 1` | describe the call instead of making it (below) |
| `X-XBin-Ticket: <request id>` | the approved request this side effect runs under (below) |

**What a delegate reaches** is a closed list — the delegation cap:

| Class | Routes |
|---|---|
| reads, at the person's level | `GET /whoami`, `/components`, `/components/<path>`, `/tile-status`, `/tile-report`, `/logs`, `/alerts`, `/screens`, `/templates`, `/agent/providers`, `/term/sessions`, `/term/sessions/<id>`, `/limits/sessions/mine` (the session limits that apply to the person: what a refused start met, D320), `…/events`, `…/log`, `…/diff`, `/agent/history`, `/agent/history/<id>/events`, `/code/tree`, `/code/file`, `/code/prs?target=`, `/code/pr`, `/code/pr/series` (the pull requests open to a tile, D431: [code.md](/docs/protocol/code.md); a tile one came from, or whose session wrote in its thread, that the conversation can't see is `"another tile"`, and one it can taints it), `/delegate/tile` (§Where a tile stands), `/delegate/updates` (§Updates), and its own `/delegate/state`, `/delegate/approvals`, `/delegate/requests/<id>`, `/delegate/changesets[/<id>]` |
| a tile's API | `/api/<tile>/…` where the person can read the tile: `GET`/`HEAD` freely; any other method needs the person's approval — except on a tile's declared MCP endpoint, where `initialize`, `ping` and `tools/list` are reads and every other POST is refused (§MCP tiles) |
| acts | `POST /preview` (a picture of one tile, as the person: [preview.md](/docs/protocol/preview.md) — no approval; an act for the rate limit; past the person's running preview limit it waits its turn in the line and answers when drawn), `POST /term/sessions` (approval, or the person's preference), `POST /templates/new` (approval); on sessions **it opened**: `…/prompt`, `…/queue`, `POST /delegate/term-sessions/<id>/nudge` (xbin's own preset words, no approval: §Sending a tile agent on with xbin's words), `DELETE …/queue[/<qid>]`, `…/cancel`, `DELETE /term/sessions/<id>`; asking: `POST`/`DELETE /delegate/requests…`, `POST`/`DELETE /delegate/changesets…`, `POST /delegate/plans`, `POST /delegate/accounts/lookup` (§A person's access); the web: `POST /delegate/web/fetch` (§Web and MCP: the person's approval of the URL when the conversation holds data); MCP tiles: `POST /delegate/mcp/call` (approval of each tool, §MCP tiles) |
| admin reads, only for an admin who opted in | `GET /grants`, `/bindings`, `/orgs` (without SSO group rules), `/limits` — answered as the person |
| refused | everything else: `403 {error, refusal: "not-delegated", class}`. In particular: answering a tile agent's permission request or question, a session's options and restart, terminals, deleting or disabling tiles, code writes, filing, commenting on and deciding pull requests, the account, devices and sign-in tickets, frame tokens and path tickets, view-as, a person's consents, tile stores, the admin API (the session limits a person governs among it: `GET`/`PUT /limits/sessions…`, D320), and every approval on this page |

A tile that isn't there and a tile the person can't read get **one
answer** — `403 {refusal: "tile"}` with the same words, naming no tile — on
a call, its dry run, a request for approval and the routes that name a
tile.

Listings leave out the tiles whose org keeps the workspace agent out (on
the model it says it is on) — the rows of `/components`, `/tile-report`,
`/term/sessions` and `/agent/history`, a tile's alerts in `/alerts`, the
tiles and folder items of `/screens`; a request about such a tile is `403
{refusal: "tile"}` with the org's reason. The org rules are the ones admins
set ([protocol/orgs.md](/docs/protocol/orgs.md): `workspaceAgent`,
`models`, `harnesses`); whether an agent starts a tile agent without asking
is the person's agent preference (`PUT /agent/prefs`, theirs alone to
set). The rules themselves, the connection view (`/agents/connection`,
which names the tiles the rules block) and the LLM connector's routes are
not in the cap. No WebSocket upgrade (`403`). An admin's
agent is not an admin.

Refusals are `403 {error, refusal, class, docs}` with `refusal` one of
`not-delegated`, `tile`, `needs-approval`, `ticket`, `admin-read`, the
off reasons above, and the web's (§Web and MCP);
`413 {refusal: "too-large"}` for a ticketed body over 256 KiB; and
`429 {refusal: "rate-limited"}` + `Retry-After` past 30 acts a minute (a
burst of 30, one more every 2 seconds; reads and dry runs don't count).

**A call ends with what allowed it.** A call in flight (a followed stream,
a slow tile) is cut when the person pauses their agent or the workspace's
switch goes off — at once — and when the person is disabled or deleted,
loses the tile, the tile or its org turns agents away, or the standing
approval a write ran under is revoked: at once where xbind makes the
change, within 3 seconds otherwise.

### Dry run

Any allowed delegate call with `X-XBin-Dry-Run: 1` answers `200` and runs
nothing:

```
{dryRun: true, allowed, class, as, agent, sideEffect,
 tile?, owner?, level?, role?, agentAccess?,
 reversible?: false, needsApproval?, under?, refusal?, refusalCode?,
 create?}
```

`class` is `read`, `act`, `admin-read`, `tile-read` or `tile-write`;
`level` and `role` what a tile call would carry; `needsApproval` whether a
ticket is needed now (`false` with `under: "approval:<id>"` when a standing
approval covers it); `allowed: false` with `refusal` when the tile or its
org would refuse it. A call the cap refuses is refused as without the
header.

A dry run of a session start (`POST /term/sessions`, with the body the
start would send) answers for that start: `tile`; `needsApproval: false`
with `under: "preference"` when the person's preference lets that harness
start there without asking and the body names no mode, network, API
access, VM or resume of its own, nor a coding agent or model other than the
person's own (D380: §The person's pick); `chosen: {harness, model, mode,
asks, from, modeHeld?}` — what the start's approval would preselect, and
from where (start-defaults' `chosen` with this start's suggestion in it:
what the agent tells its person the start would run on; started unasked,
it runs in the mode start-defaults gives that harness); `allowed: false` with the reason when the
start would be refused whatever approves it (its first prompt begins with
a harness command, or the conversation's taint keeps it from briefing a
session on that tile — §Agent sessions; or the open itself would refuse it:
no terminal level there, an unknown coding agent or mode, an org's rule).

**A dry run says what the real call would do.** For every act whose
handler narrows a delegate below the gate, the dry run runs the handler's
own check, without the act, and answers `allowed: false` with the
handler's sentence in `refusal` and a code in `refusalCode` — `command` |
`taint` | `start` | `limit` (a session start; `limit`: the person holds
as many sessions as one may — D321, §The person's open sessions), `brief` (a start that names a
brief xbind has none of: `{"template": "update"}` for a tile with no
update a tile agent applies), `create` (`POST /templates/new`),
`session` | `mode` (driving or messaging a session), `working` (ending a
session that works without `evenIfWorking`), `session` | `end-body` (an
end), `preview` (`POST /preview`). A dry run of `POST /templates/new` (with the body the
creation would send) answers `create: {template, path, owner,
partition?}` — where the tile would be made and whose it would be: under
delegation a creation that names no owner is the person's (`user:<id>`),
for an admin too. What a creation is refused for says nothing of tiles the person
can't see: a template they can't read is "no such template", a place taken
by a tile they can't read is "taken" with no name, and the state a removed
tile left at a path is not listed. The same check runs when a request for the call is
filed (403 instead of a request the person could only approve in vain;
the request's `preview.create` carries the same answer, and the sheet's
*Owner* row is drawn from it) and again when the approved call is made.

### What a tile sees

A delegate's call to `/api/<tile>/…` reaches the tile's primary — the
person's own partition of a partitioned tile — with:

| Header | Value |
|---|---|
| `X-XBin-From` | `user:<id>` |
| `X-XBin-User`, `X-XBin-User-Level` | the person and their level on the tile now |
| `X-XBin-Role` | `reader` for read, `writer` for write and terminal — never `admin` |
| `X-XBin-Agent` | the sealed component's path: the call is the person's agent's, not their own hand |
| `X-XBin-Partition`, `X-XBin-Partition-Id` | the person's partition, on a partitioned tile |

A tile limits what agents use of its API with `"agent"` in its manifest
(`"off"`, `"read"`, `"full"`), and its backend tells an agent's call from
the person's own by `X-XBin-Agent`
([elements.md → A person's agent](/docs/elements.md)).

`?xbin-partition=global` on such a call reaches a partitioned tile's global
instance under the same rules as the person's own partition: with
`partitionConsent` on it needs the person's consent for *agent → tile*, and
it is counted in their ledger.

## Agent sessions

An **agent session** is xbind's record of one conversation of a person's
agent: its **scope** (what the person let it see), its **model**, and its
**taint** (the orgs whose data it has touched). The agent no longer says
what model it is on: it opens a handle, and every call carries it.

```
POST   /delegate/sessions       the person's agent. {scope: {orgs: […],
                                 tiles: […]} | null, model:
                                 "<upstream>/<model>"} → {id, scope,
                                 model, tainted: [org], created, used,
                                 connection: {counts}}. scope null:
                                 everything the person can see; orgs takes
                                 "workspace" for the tiles in no org. At
                                 most 32 a person and holder (the least
                                 recently used go); gone after 24 h unused
GET    /delegate/sessions/<id>  the person's agent. The session
PATCH  /delegate/sessions/<id>  the person's agent. {scope?, model?} → the
                                 session. The scope may always change. The
                                 model may change only to one every
                                 tainted org's rules allow: 409 {code:
                                 "model_taint", orgs, reason, error}
                                 otherwise — open a new session
DELETE /delegate/sessions/<id>  the person's agent. 204
GET    /delegate/sessions/<id>/connection
                                 the person's agent. [?whatIf=<model>] →
                                 {id, model, scope, orgs, tiles:
                                 [{tile, name, org, harnesses}], blocked:
                                 [{org, blocked, reason, rule}], counts,
                                 tainted, whatIf?: {model, connects,
                                 disconnects, counts, allowed,
                                 taintedOrgs}}
POST   /delegate/sessions/<id>/allows
                                 the person's agent. {orgs: [id, …]} →
                                 {id, model, allowed, reasons: {org:
                                 why}}: does the session's model satisfy
                                 those orgs' rules. 403 for an org the
                                 person can't see
POST   /delegate/sessions/<id>/taint
                                 the person's agent. {orgs: [id, …]} → the
                                 session, with them in tainted. Add-only.
                                 403 for an org the person can't see; 409
                                 {code: "model_taint", orgs, reason} for
                                 one the session's model may not see
GET    /delegate/start-defaults  the person's agent. [?tile=[&tiles=…]]
                                 (tiles, repeated: the tiles beside it of
                                 a start on several, §A start on several
                                 tiles) → {tile,
                                 harness, harnesses: [{id, name, mode,
                                 asks, net, netLabel?, api, needsTicket, noSignIn,
                                 signIn?, signInOffered?}], why?}: what a tile agent
                                 started there opens with; noSignIn: it
                                 runs on the workspace's LLM connector, no
                                 sign-in of the person's needed; signIn:
                                 what it would run on — never a saved
                                 sign-in, which a session the agent starts
                                 has only by the person's tick on that
                                 start's approval (signInOffered: they
                                 have one to tick) — "connector",
                                 "own" (the tile's own login, as a session
                                 last saw it — in the home a session it
                                 starts there would mount: the person's
                                 own, or the tile's fresh home) or
                                 "needed" (none: the person signs in
                                 first — the agent says so when it asks;
                                 the sheet says the start would begin
                                 signed out and offers the sign-in in
                                 place; started so, the session waits
                                 for them, needsSignin on its row, its
                                 brief held: protocol/agents.md). chosen: {harness,
                                 model, mode, asks, from: {harness, model,
                                 mode}} — what a start filed now would
                                 preselect on the approval, and where each
                                 part came from (D250, §The person's
                                 pick): the agent reads its person's
                                 choice here, and names a coding agent,
                                 model or mode in a start only where the
                                 person named one. 403 without terminal
                                 access to the tile. harness: what a
                                 start that names none opens on (§What
                                 a start leaves out). No ?tile= (D300):
                                 the same for no tile, tile "" — the
                                 workspace's rules alone, the logins a
                                 session saw in the person's own home,
                                 signInOffered as on a tile of their
                                 own, no chosen. A tile can still narrow
                                 it: its orgs' lists and model rules, a
                                 fresh home of its own, its source's
                                 trust, its remembered choice
GET    /delegate/map            a person, or their agent. {user, tiles:
                                 [{tile, title, kind: "app" | "page",
                                 orgs, state, agent, tileAgents, prs?}]
                                 (prs: how many pull requests are open
                                 to it; absent: none), screens: [{ref, id, name, for: "me" |
                                 "org:<id>" | "everyone", org?, phone?,
                                 mode, icon?, tiles, others?, canEdit,
                                 layout?}], ownScreensOff?: true, orgs:
                                 [{id, name, level, admin, suspended}],
                                 leftOut: {hiddenByYou, blocked}}.
                                 screens (D362): the person's own (their
                                 layout pref) — left out, and
                                 ownScreensOff, while they keep their
                                 agent out of them (agents.md §Agent
                                 preferences) —, the workspace default
                                 and their orgs'; ref is how a line names
                                 it (§Screens), tiles its tiles the
                                 conversation may see in reading order,
                                 others how many more it holds (never
                                 named), canEdit whether the person may
                                 change it, layout its arrangement in the
                                 layout language (a Tiled screen's rows
                                 and columns, a phone screen's cards;
                                 absent for the other modes). A screen's
                                 text is never in it
GET    /delegate/tile           the person's agent. ?tile= → where one
                                 tile stands, as the reads below give
                                 it to this agent (§Where a tile stands)
GET    /delegate/updates        the person's agent. [?tile=] → what has
                                 an update waiting, as the person's own
                                 update listings give it, under this
                                 conversation's gates, each row with its
                                 next step (§Updates)
GET    /docs/search             signed in. ?q= (≤ 200 bytes; 8 words)
                                 &limit= (≤ 20, default 8) → {q, results:
                                 [{path, title, section, heading, score,
                                 snippet}], total}
GET    /docs/page               signed in. ?path=&section= → {path, title,
                                 section?, markdown, truncated?, sections:
                                 [{section, heading}]}; at most 64 KiB
```

- **Every delegate call carries `X-XBin-Agent-Session`.** Without a live
  handle of that person and that holder: `403 {refusal: "no-session"}`.
  Excepted, so an agent can start: `POST /delegate/sessions`,
  `GET /delegate/state`, `GET /whoami`, `GET /docs/search`, `/docs/page`.
- **The model is the handle's.** The orgs' model rules are asked with it,
  and the LLM connector holds the holder's own model calls to it
  ([llm.md](/docs/llm.md)): the model a tile's data is judged against is the
  model the conversation's text goes to.
- **The scope confines.** A tile outside it is `403 {refusal: "hidden"}`
  ("hidden by you"), and left out of listings; a tile the orgs' rules keep
  the agent out of stays `{refusal: "tile"}` with the org's reason.
- **Taint.** The first allowed call that touches a tile — a read, a row of
  a listing, the map — adds the tile's orgs to the handle's `tainted`. It
  only grows.
- **The connection view here is redacted**: connected tiles by name;
  blocked, hidden and no-access ones as counts and org-level reasons. It
  enters a model's context, and a blocked tile's name is the blocking
  org's data. The agent's page shows its person the full view:
  `GET /agents/connection?session=<id>[&whatIf=]`, answered only for the
  holder's own frame and its driver's session
  ([agents.md](/docs/protocol/agents.md)).
- **The map** is what the person sees, compact, within the scope and the
  rules; what is left out is counted. A tile's own `API.md` is read with
  `GET /code/file?component=<tile>&file=API.md` (the code-read rule: read
  on the tile).
- **The session directory**: `GET /term/sessions?origin=agent` lists the
  tile agents this agent started for the person; `&compact=1` answers
  `[{id, cwd, kind, provider, mode, status, origin, pending, questions,
  turn, last}]` — for an agent session, how many permission requests and
  questions wait for its person, the number of the turn it is on (0
  before its first prompt), and the last line it wrote (`last`: only in a
  person's own listing, their agent's included — never in an admin's of
  someone else's). With `&ids=a,b` it
  adds, for each id that isn't live any more, `{id, status: "ended",
  endedBy, ended?, last?}`: `endedBy: "exit"` when xbind recorded the end
  — its history entry (`ended` is when), or, for a session that ended
  since xbind started without leaving a transcript (it never took a
  prompt: its start failed, a resume its coding agent couldn't reopen),
  when, and `last`, the line it ended on (its error); `"restart"` when
  xbind has no record of it — it was live when an earlier xbind stopped
  without saving it: no transcript, nothing a resume could reopen.
- **Taint binds what the agent tells tile agents.** What a conversation
  sends a tile agent — a start's first prompt, `…/prompt`, `…/queue` —
  goes to THAT session's model. So each is refused (`403 {refusal:
  "taint"}`, with the org and its rule) unless the session's model source
  satisfies the model rule of every org in the handle's `tainted`: the
  session's own tile is under that org's rule (its sessions run on the LLM
  connector alone, which asks the rule for every call), or the session is
  held to the connector — not merely offered it — on a model the rule
  allows (the connector's model it calls: the one its model setting names
  when that is one of the connector's, else the connector's default). A session on its person's own sign-in is refused wherever a
  tainted org has a model rule other than `any`: nobody can say which
  model it calls — and so is a running session nothing says who serves
  (a workspace with no connector, or one not settled yet). A session that
  isn't started yet is judged by what xbind can vouch for beforehand: a
  start passes on a tile under the rule, and where the agents policy holds
  coding agents to the connector (the workspace's `connector-only`) when
  every model the session may start on — the one the start names and the
  connector's default — satisfies the rule; a start that would run on the
  person's own sign-in, or by their choice, is refused. An org with no model
  rule binds nothing. Reading a session — its row, events, log or diff —
  adds its tile's orgs to the taint like any other read. A session's
  person changing its model later is their own act: it isn't judged again.
- **What a session the agent started takes from it.** Besides the taint
  rule, a prompt or a queued message is refused:
  `403 {refusal: "command"}` when its text begins with `/` (after any
  white space) — every shipped harness reads that as one of its own
  commands (a model change, a sign-out, a project command that carries its
  own tool permissions, a restore of files), and those are the person's to
  give; a start's first prompt alike, approved or not, and a request for
  such a start isn't taken. `403 {refusal: "mode"}` when the session's
  CURRENT mode doesn't ask before every edit and command — the default of
  the sessions the agent starts (D251) — whatever mode its person
  approved the start in: each text to it goes only once the person
  approves that one message, a request of kind `message` (§Approval
  requests and tickets). The person's own messages are never judged by
  these.
- **Taint from elsewhere.** What the agent keeps itself (its notebook) is
  stamped with orgs by the agent: before reading a page into a
  conversation it asks `…/allows` for the page's orgs, and after reading
  adds them with `…/taint`; a page it writes carries the session's whole
  `tainted` set. Taint is add-only — no call removes an org — and binds
  later model changes like taint xbind recorded. A holder keeps what a
  conversation holds with the conversation, and gives a handle it opens
  again for it (the old one gone after 24 h unused) all of it with
  `…/taint` before the handle carries anything: a `409 model_taint` there
  means the conversation can't go on on that model.
- Audit rows carry `session`.

### Where a tile stands

`GET /delegate/tile?tile=<path>` answers, in one read, what the reads an
agent makes of a tile give it — each part under the gate of the read it
replaces, so it reaches nothing those don't (D246):

```
{tile, title, kind, runtime, orgs, level, agent, agentRequested?, mcp?,
 owner?: {kind: user | org | workspace, id?, name?},
 backend: {state, error?, restarts?, retry?: {attempt, of, at},
           flag?: "crash-loop" | "retrying" | "failed", lifecycle?, words},
 saved?: {state: live | building | failed | held | paused | branch,
          why?, serves?, deployment?},
 report?: {level, message}, alerts?: [string],
 wiring, unmet?, slots: [{slot, kind, service?, required, multi?, bound?}],
 uses: [{target, role, granted?, pending?}],
 provides: [{slot, kind, service?, role?}], exposes: [{slot, kind, paths?}],
 cron?: [{name, schedule, path, next?, lastRun?, lastStatus?, dormant?}],
 log: {shown, lines?, why?},
 prs?: [{n, title, from?, by?, kind?, comments?, created, updated}], prsOpen?,
 sessions: [{id, by: person | "this agent" | "another agent", status, mode?,
             provider?, model?, asks, started?, since?, waits?, turn?, last?}],
 import?: {spec, version, follow: {kind, name?}, policy?: {mode, wait},
           effective?: {mode, wait, every}, held?, newer?: {version,
           installsAt?}, failed?, review?, checked?, checkError?,
           signin?: {kind, scope, host, keyType?},
           checkSignIn?: {needs?: {host, prefix, kinds}, refused?: {kind,
           scope, host, keyType?}, hostKey?, unavailable?}}}
```

| Part | As | Its gate |
|---|---|---|
| title, kind, orgs, agent level, mcp | `GET /delegate/map`'s row | the map's |
| runtime | `GET /components/<path>` | read |
| report, alerts | `GET /tile-report`'s row; `GET /tile-status`'s alerts about the tile | read |
| owner | `GET /components`' `owner`; a person's display name only where the account lookup gives it (§A person's access) or for themselves, an org's for an org of theirs (the map's `orgs`) | read |
| backend | `GET /tile-status`'s row of the primary, in words: a crash loop is "keeps exiting: …", a start that retries (D242) "crashing on start: … — xbin starts it again by itself (attempt 2 of 3) at …", a newest version whose files can't be mounted while the one before serves "healthy, with the version before the newest, which can't start: … — that is no fault of its code, and xbin tries again by itself, next at …" and no `flag`; one with `alwaysOn` that doesn't run for that reason "not running, though it is to stay up: …", the same | read |
| saved | whether what is saved in the tile is what runs, from what xbind knows of its builds (`GET /tile-build`): `live`; `building` — being built or started, or about to be; `failed` — it doesn't build or start, `why` in the compiler's or the start's words, `serves: true` while the version before it serves on; `held` — an agent session works on the tile, it goes live when that one stops; `paused` — the tile's live reload is paused, it reaches nothing; `branch` — it goes to a deployment that is assigned a branch, while the work tree is on that one. `deployment`: where saves go, where that isn't the one people use | read |
| slots' `bound`, uses' `granted` / `pending` (`wiring: true`) | this agent's own `GET /bindings` and `GET /grants` — admin reads, as they answer the person; a bound tile the conversation can't see (outside its scope, kept out by its orgs' rules) is `"another tile"`, one it can taints it with its orgs | an admin of the workspace or of an org who lets their agent read admin state (§Change sets); for an org admin, a tile they write or one their org owns. Without it, `unmet: true` alone says a required slot is unbound or a use isn't granted |
| slots declared, provides, exposes | the manifest (`GET /code/file?file=xbin.json`) | read |
| `cron` | `GET /cron/jobs` as the person's terminal on the tile lists its own — the one part no delegate read gives (`GET /cron/jobs` is never delegated), said at `GET /logs`' gate, whose lines tell of the same runs; a name past 64 characters cut short | a workspace admin, or terminal level (on a partitioned tile, whose terminals list their partition's: an admin) |
| `log` | `GET /logs` (its last 30 lines, 4 KiB) | terminal level, on a tile that isn't partitioned (each partition keeps its own); else `shown: false` and why |
| `import` | an imported tile's `GET /imports?tile=` item as the person reads it (D291): `spec`, `version` (its tag, else its 7-digit commit) and `follow` for any reader; for the tile's write audience also its own `policy`, the one in `effect`, the version it is `held` at, the `newer` version seen and when it installs by itself, a `failed` install's version, one that waits for a person's `review` (the version and why, the update checker's words), when it was last `checked` and why that check didn't reach the repository (`checkError`); and (D296) the sign-in its runs use (`signin`: its kind, `token` or `ssh`, whose it is, `tile` or `workspace`, its host, a token's user name, a key's type — metadata alone: never its id, a key's fingerprint or a secret) and what the last check said of sign-ins (`checkSignIn`, `GET /imports`' `state.check.signin`: one would open the repository — where, and the kinds its address takes; the host refused the one sent, named the same way; the ssh host's key isn't the one trusted; the vault is sealed). A commit subject, an error and a reason are the repository's, a build's or a person's words | read; the updates part, write |
| `prs`, `prsOpen` | `GET /code/prs?target=<path>&state=open`, in short (D431): the newest 20, and how many there are — both absent with none open. `from` is the tile one came from (`"another tile"` where the conversation can't see it; absent when a person filed it), `by` the person driving it; `title` is its author's words | read |
| `sessions` | the person's `GET /term/sessions?compact=1`, with each one's model, whether its mode asks before acting (`asks`), when it started and when it last did something (`since`) — what the agent needs to follow up in the session that is there (D250) | their own sessions |

The request is held as any read that names a tile: one answer for a tile
that isn't there or that the person can't read (`403 {refusal: "tile"}`),
`hidden` outside the conversation's scope, the orgs' rules — and the
conversation is tainted with the tile's orgs. A system component is
refused. It is written to the person's log (it carries a log's tail). Not
in it: the tile's template (xbind keeps no record of it outside the
tile's git history), anyone's access to it, other people's sessions.

### Updates

`GET /delegate/updates[?tile=<path>]` answers what has an update waiting,
as the person's own update listings give it — `GET /builtins/updates` and
`GET /templates/updates`, the same rows — each held to this conversation's
gates, with its next step (D248):

```
{builtins: [{id, kind: "tile" | "scaffold", tile, title?, from, to,
             missing?, adopted?, clean, conflicts, edited, level, agent?,
             proposal?, next, why?, brief?}],
 instances: [{tile, title?, template, behind, local, legacy?, level,
              agent?, next, why?, brief?}],
 imports: [{tile, title?, spec, version, follow: {kind, name?},
            newer?: {version, installsAt?}, held?, failed?, review?,
            unreachable?, signin?, checkSignIn?, level, agent?, next,
            line?: {kind, args}, why?}],
 leftOut: {hiddenByYou, blocked}}
next:  "propose" | "tile-agent" | "check" | "by-hand"
brief: {goal, doneWhen, leaveAlone, checkBy, known, commands: [string]}
```

| Part | As | Its gate |
|---|---|---|
| a builtin row: `id`, `kind`, `from`, `to`, `missing`, `adopted`, `clean`, `conflicts` | `GET /builtins/updates`' row | the row's tile: the person can read it, inside the conversation's scope, its orgs' rules let the agent in — a row that fails is left out (counted in `leftOut` when the person can read it), one that is shown taints the conversation with the tile's orgs |
| `edited` | the same row's files with status `user` (changed here only: kept by every update), counted | as above |
| `proposal` | the open builtin-update proposal on the tile, as the person's `GET /code/prs?target=` lists it | as above |
| an instance row: `tile`, `template`, `legacy` | `GET /templates/updates`' row — a tile is an instance only when its `template` remote is exactly xbind's URL for a builtin template (both listings): a remote of that name pointing anywhere else makes no row | as above |
| `behind`, `local` | the instance's git history and its template's: the template's commits it lacks; its own non-merge commits that are neither the template's nor xbind's instantiate commit (`-1`: not counted, a history past 20 000 commits) | as above |
| `title`, `agent` | the map's row | as above |
| `level` | the person's level on the tile | as above |
| an imports row (D291) | the person's own `GET /imports` item of an imported tile they may write (its write audience: a reader gets no row) whose updates need someone — a `newer` version waits, they are `held`, an install `failed`, a version waits for a person's `review`, or the last three checks couldn't reach the repository (`unreachable`), or the last check says a sign-in would mend it (`checkSignIn`, D296: from the first such check); `signin` and `checkSignIn` as `GET /delegate/tile`'s import has them; versions are a tag, else a 7-digit commit | as above |

- **An imports row's `next`** is `propose`, with `line` — the line to
  propose, as xbind takes it: `import.update {tile}` when a newer version
  waits (it also clears a hold, and retries a version that failed),
  `import.settings {tile, hold: false}` when updates are held and nothing
  newer waits — and, when the person doesn't manage the tile, `why`: the
  line needs an admin; `check` when nothing can be proposed (a failure or
  a review with nothing newer, a repository that can't be reached):
  `import_check` asks the repository now and says why; `by-hand` for a tile
  whose agent level is `off`, and for one whose last check says a sign-in
  would mend it (D296), whatever else waits — nothing reaches the
  repository until a person mends it: `why` says who makes or mends one
  and where (the tile's Deploy panel, Source section, Sign-in row; for
  every import from the host's owner a workspace admin's admin console;
  the vault's unsealing an admin's), and that a workspace agent makes none
  and takes no token. An xbind with imported tiles always sends
  `imports`, empty when nothing waits; an older one sends none.
- **`next`** is xbind's: `propose` — a `builtin.update` line (below);
  `tile-agent` — the tile's own coding agent, with `brief`: a template
  instance's merge, or a builtin update that was filed as a proposal
  (`proposal`); `by-hand`, with `why` — what a workspace agent can't take
  further: a tile whose agent level is `off` (the consoles always are), a
  tile where the person has no terminal level (a tile agent opens as
  them), the shell and `root` (no tile agent opens there), a tile whose
  path holds a control character (no command carries it). A builtin
  whose only difference is a file deleted here (upstream left it as it
  was) has no row: a `builtin.update` writes nothing for it (the by-hand
  listing still offers to restore the file).
- **`brief`** is xbind's text for that tile agent — the goal, how to tell
  it is done, what to leave alone, how to check, what is known with the
  exact commands, which `commands` lists in order — built from xbind's own
  names only: the tile's path, the template's catalog name, the builtin's
  id, counts, a proposal's number. Never a title, a commit message or
  anything else the tile wrote. Its commands never rely on what the tile's
  own git config names: a template's merge fetches xbind's URL into
  `FETCH_HEAD` (`git fetch 'http://xbin/api/xbin/templates/<name>.git'
  main`, with no credential helper or ssh command and only the http(s)
  transports), checks that `FETCH_HEAD` is exactly the template's head
  commit as xbind serves it — "verified", or STOP: merge nothing — and
  merges that commit (`git merge --no-edit <hash>`); every git command
  runs as `git -c core.fsmonitor= -c core.hooksPath=/dev/null -c
  protocol.ext.allow=never …` — no hook, fsmonitor command or `ext::`
  transport of the tile's runs. (The tile's own `url.*.insteadOf` can
  still send the fetch elsewhere — no `-c` removes it — which the check
  catches.) Every path is single-quoted, so nothing in
  a directory name expands. What stays the tile writer's in a session
  there — its `.gitattributes`, filters and merge drivers — runs as any of
  the tile's code does, inside the session's confinement.
- **A start names xbind's brief** rather than sending its text: an
  `agent.start` line's `brief` (§Plans) and a single start's body (`POST
  /term/sessions`) take `{"template": "update"}` in place of the text, and
  xbind writes the text — this tile's `brief`, in the layout a workspace
  agent's briefs have. The review then labels it **xbin's update brief**;
  a brief sent as text is labelled **written by your agent**, whatever it
  says (`start.briefBy`, `preview.session.briefBy`: `"xbin"` |
  `"agent"` | `"agent+xbin"`, below).
- **xbin's standing lines** (D270) end every brief: the SDK's
  `xbin.BriefStanding`, word for word, after a blank line — keep test and
  fixture data out of the tile's live data (a copy, or a deployment of the
  tile: [tile-deployments.md](/docs/tile-deployments.md)), don't restart
  the live backend unless the task needs it and say so when it did, and
  end the last message with a line that sums up what was done and what is
  left (`xbin.BriefStandingSeveral` says the same of all the tiles of a start
  on several; xbind takes either). The workspace agent writes them under its briefs; xbind ends its
  own update brief with them. A brief sent as text that ends with them is
  `briefBy: "agent+xbin"` — the text above them the agent's, the block
  xbin's own (a sheet that doesn't know the value shows it as the
  agent's); one that carries their first line anywhere else is refused,
  `400`, in a single start, its dry run and a plan's `agent.start` line
  alike — no text passes itself off as xbin's block. The ticket binds the
  brief as sent, block and all. Where xbind recognised the block at the
  end — `briefBy` `"agent+xbin"`, and its own update brief (`"xbin"`) —
  it says where it is: `briefStanding: {at, len}` beside `briefBy` (on
  `preview.session`, a plan line's `start` and a start's dry run), in
  UTF-8 bytes of the brief — `prompt[at:at+len]` is the blank line and the
  block that end it, word for word, and the text above them is
  `prompt[:at]`. A client draws only that text in the brief's box —
  measured, clipped and shown whole by the usual rules — and the block as
  one labelled element under it, closed until its person opens it
  ("xbin's standing lines"): xbin's fixed words, which need not be read
  each time. The approval still says how much of the brief was on screen
  (`seen.textLen`, the whole length once the text above was all on screen
  with the element drawn). A client draws the block apart only by this
  field — never by its own search for the words; with no `briefStanding`
  (an older xbind, a brief without the block) the brief is one text, as
  before.
- With `?tile=` the read is about that tile, held as any read that names
  one (`403 {refusal: "tile" | "hidden"}`). Not audited (it carries no
  code, log or diff). A system component is refused: it updates with xbin
  itself.
- It runs no merge: whether a builtin's update merges cleanly is said by
  the line's description, which runs it dry.

### The person's open sessions

xbind caps the sessions one person holds open — terminals and coding-agent
sessions together (32 unless a workspace or org admin set another limit:
[orgs.md](/docs/protocol/orgs.md) §Open sessions per person) — and a tile agent the workspace agent started stays
open after its turn, holding a slot. So the agent can see the person's open
sessions and end the ones it started (D321):

```
GET  /delegate/term-sessions      → {sessions: [{id, tile, tiles?, kind: terminal |
                                    agent, provider?, providerName?,
                                    by: "this agent" | "another agent" |
                                    person, name?, started, lastIO,
                                    status?, working?, waits?, pending?,
                                    questions?, needsSignin?}],
                                    open, limit, notListed}
POST /delegate/term-sessions/end  {ids: [1–64 ids], evenIfWorking?: true}
                                  → {ended: [{id, tile, kind, by,
                                    interrupted?}], skipped: [{id, why:
                                    kept | gone | working, said}],
                                    request?}
```

- **The listing** holds the person's open sessions on tiles inside the
  conversation's scope that the orgs' rules let the agent into, as metadata
  only. `by` is xbind's own record of who opened it (the `origin` it wrote
  when the session opened, never a claim of the request's). `name` is one a
  person or a start gave it; a coding agent's own title (drawn from its
  conversation) is left out on a session this agent didn't start.
  `lastIO` is when bytes last went through the terminal — its output, a
  client's input — or, for an agent session, when its coding agent last
  reported an event: a time to the second, never the bytes; attaching or
  leaving doesn't move it. `status`, `working` (starting, or a turn runs)
  and `waits` (a permission request, a question or a sign-in waits for the
  person) are an agent session's: a terminal's aren't known — xbind doesn't
  look inside a sandbox — so a terminal says only its last I/O. Never a
  terminal's output, a command, an environment, a title a program set or a
  session's last line (the compact `GET /term/sessions` gives the agent the
  last line of its own sessions). `open` is every session the person holds
  against `limit`; `notListed` how many of them the conversation can't see
  (on tiles outside its scope or kept from agents, a guided sign-in's
  shell), counted only. Another person's sessions never appear. A shown row
  taints the conversation with its tile's orgs, as `GET /term/sessions`
  does.
- **Ending** stops the process: the session leaves the directory and stops
  counting toward the limit; a coding-agent session's transcript stays in
  History, as for any session that ended. A session xbind's record says
  this person's agent opened — in any of its conversations — ends at once,
  no approval (it made it). Any other — the person's own terminal or
  coding-agent session, one another agent opened — ends only under the
  person's approval: without a ticket the call is `403 {refusal:
  "needs-approval", needsApproval: [ids], own: [ids]}` and nothing ends.
  The agent files one request naming them (`POST /delegate/requests` with
  this call, kind `end`, below) and makes the call with its id as
  `X-XBin-Ticket` once the person approved.
- **A session that works** — starting, a turn running, a permission
  request, question or sign-in waiting for the person — ends only when the
  call says `evenIfWorking: true` (`409 {refusal: "working", busy}`
  otherwise, nothing ended); an ended row says what it `interrupted`. A
  delegate's older `DELETE /term/sessions/<id>` of its own session holds to
  the same rule (`409 {refusal: "working"}`).
- An id that isn't an open session of the person's the conversation can
  see — another person's, one that ended, one on a tile outside the
  conversation — is `404 {refusal: "session"}`, all alike. Each session's
  tile is judged as stopping a tile agent's turn is: readable, in scope, its
  orgs' agent rules (an org that keeps agents off its tiles keeps this off
  them). The audit row of an end names the sessions it ended
  (`sessions`).
- **The request** (kind `end`): `POST /delegate/requests {method: "POST",
  path: "/api/xbin/delegate/term-sessions/end", body: {ids,
  evenIfWorking?}}`. Its preview is `end: {sessions: [as the listing's
  rows], evenIfWorking, tiles}`; `400` when it names a session the agent
  opened itself (it ends those without asking), `404` for one it can't
  see, `409` for one working without `evenIfWorking`. The person sees each
  session — tile, kind, name, when it started, its last I/O — every one
  ticked, and may untick some: the approve carries `end: [the ticked
  ids]` (absent: all; at least one) and `knows: ["end"]` — an end is
  approved only from a sheet that shows its sessions (`409 {review:
  true}` otherwise), never from a notification. With the ticket the call
  ends the ticked ones, each judged again: one the person unticked is
  `kept`, one that ended meanwhile `gone`, one working now without
  `evenIfWorking` `working`. A request names exactly those ids; it never
  widens.
- When a start would open a session past the limit, its dry run says so
  (`refusalCode: "limit"`), pointing at these routes; an approved start
  that meets the limit fails as any start that can't open does (the person
  can try it again), with `cause: "limit"`. A plan's start lines are judged
  the same way before it is proposed — each with the starts before it in
  the plan — and one at the limit is refused then, not at Apply (D329;
  `POST /delegate/plans` below); one that meets it at Apply carries
  `cause: "limit"` on its line.

### Sending a tile agent on with xbin's words

A tile agent's turn that fails — a provider's rate limit, a network error,
a used-up quota — leaves its session open, at rest, status `error`. A
message from the agent to a tile agent that acts without asking goes only
with its person's approval of that text (D251), and that approval guards
one thing: the agent's own words reaching a coding agent that acts on
them. A **preset** carries none of them, so it needs no approval (D334):

```
POST /delegate/term-sessions/<id>/nudge  {preset: "resume" | "report",
                                          dryRun?: true}
         → {sent: true, preset, session, tile, turn, text}
         (dryRun → {dryRun: true, allowed: true, preset, session, tile,
          text}; nothing sent, nothing counted)
```

- **The body names a preset and nothing else**: any other key — a text, a
  key in another case, a second `preset` — is `400 {refusal:
  "nudge-body"}`, read one way only like every described body (D252). The
  words are xbind's own:
  - `resume` — only after a turn that stopped with an error: "Your last
    turn stopped with an error. Its cause may be gone now. Continue the
    task from where you stopped. If the same error comes back, stop and
    say so." The error itself is not quoted: its text can echo what
    somebody chose (a model's name, a path, a page a tool read), and a
    preset goes unasked only because nobody's words but xbind's are in it.
  - `report` — at rest, idle or after an error: "In a few lines, say what
    is done, what is left, and what stopped you, if anything. Change
    nothing for this."
- **Whose**: only a session xbind's own record says this person's agent
  opened — the rule an end follows without asking (§The person's open
  sessions) — `403 {refusal: "not-own"}` otherwise; one the conversation
  can't see, another person's, or one that ended is `404 {refusal:
  "session"}`, all alike (an ended one is continued with a resume start,
  which its person approves). The session's tile is judged as any call
  that drives a session is: readable, in scope, its orgs' agent rules.
- **Never instead of the person**: `409 {refusal: "waits"}` while a
  permission request, a question or a sign-in waits for them; `409
  {refusal: "working"}` while a turn runs, it starts, or a prompt is going
  in; `409 {refusal: "not-failed"}` for `resume` when the last turn didn't
  stop with an error; `403 {refusal: "nudge-off"}` while the person turned
  presets off (agent preferences `nudge: false`, *Let my agent send its
  tile agents on after a failure* in Preferences; on by default); and
  every switch that stops the agent (the workspace's, a pause, no agent,
  held) refuses it as any act. The conversation's taint holds as for a
  message: a session on a model an org whose data the conversation holds
  doesn't allow takes no preset either (`403 {refusal: "taint"}`).
- **It can't loop**, by xbind's count, never the caller's: at most **two
  `resume` in a row** for a session without a turn of its that ended well
  — neither in an error nor cancelled — in between (`409 {refusal:
  "resumed-twice"}`: "it stopped with an error again after being sent on
  twice … tell <person>, with the error"), and at most **three presets a
  session in any 30 minutes** (`429 {refusal: "nudge-limit"}` with
  `Retry-After`). A preset whose prompt didn't go isn't counted.
- **On the record**: an act, counted by the rate limit; its audit row
  names the session (`sessions`) and the preset (`preset`), never the
  words. The session's transcript echoes the prompt with `from: "agent"`
  and `preset` (`message.delta` of role user): the Agent tab says the
  person's workspace agent sent it, in xbin's words. Every prompt a
  person's agent sends a session — its brief, a message, a follow-up —
  carries `from: "agent"` the same way.
- `GET /delegate/state` says `nudge: false` while the person turned presets
  off (absent: on).

## Web and MCP

A person's agent reads the web and uses MCP servers only through xbind
(D239): its backend's sandbox has no network but its model. Both are **off
until an admin turns them on** for the workspace, and then each person
turns them on for their own agent; an org may keep its data off the web.
Each layer only narrows the one above:

1. **the workspace policy** — `web` and `mcp` of `PUT /delegate/workspace`
   (§The switches), preset and capped by the host's file
   (`XBIN_LLM_CONFIG`'s `workspaceAgent` key, below);
2. **the org rules** — `web` and `mcp` of an org's agent rules
   ([protocol/orgs.md](/docs/protocol/orgs.md)), asked for every org
   whose data the conversation holds (its handle's `tainted`);
3. **the person** — `web`, `mcp`, `mcpReadOnly` of `PUT /delegate/state`,
   their own session's to turn on (the agent's page can't).

```
POST   /delegate/web/fetch      the person's agent. {url} → {url,
                                 finalUrl, status, contentType, title?,
                                 text, bytes, truncated, redirects,
                                 readWeb: true}
```

**What a fetch is.** One `GET`, made by xbind: no body, no cookies, no
`Authorization` or `Referer`, a fixed `User-Agent`
(`xbin-workspace-agent/1 …`), never through a proxy of the environment.
The name is resolved and **every address it resolves to must be public**
— not loopback, private (RFC 1918, ULA), link-local (the cloud metadata
address among them), multicast, unspecified, CGNAT, documentation,
benchmarking or reserved, nor an IPv6 form that maps or translates to one
(`::ffff:…`, NAT64, 6to4, Teredo), nor any address of xbind's own host
(its interfaces' addresses, public ones included, read when it dials) —
and the connection is made to the
address that was checked, the socket's own peer checked again as it
connects: a DNS answer that changes in between reaches nothing. Names of
this machine and of local networks (`localhost`, `*.local`, `*.home.arpa`,
`*.internal`) are refused by name. Redirects are followed by xbind, at
most 5, each hop judged again (scheme, length, the lists, the address). At
most 2 MiB of the answer is read (`truncated` past it), in 20 s in all;
the types read are `text/html`, `application/xhtml+xml`, `text/plain`,
`text/markdown`, `text/csv`, `application/json`, `application/xml`,
`text/xml`, `application/rss+xml` and `application/atom+xml` (UTF-8 or
Latin-1) — anything else is refused unread. HTML comes back as text —
scripts, styles and comments dropped, headings marked `#`, a link's
address after its words — at most 64 KiB.

**The URL.** `http` or `https`, at most 2 KiB, no user name or password, a
host that is a name or a canonical address (a dotted quad, a bracketed
IPv6 address without a zone — `http://2130706433/`, `http://0x7f.1/`,
`http://0177.0.0.1/` are refused), allowed by the lists in force (a URL
must match every allow list that isn't empty, and no deny list), and never
one of the workspace's own hosts (its external URL, the tiles' domain and
the names under it, the hostnames its tiles are published at).

**A URL is a way out.** While the handle's `tainted` names any org — the
tiles in no org (`workspace`) included — a fetch needs its person's
approval of that exact URL: the agent files `POST /delegate/requests
{method: "POST", path: "/api/xbin/delegate/web/fetch", body:
"{\"url\": …}"}` and sends the same body with `X-XBin-Ticket` once it is
approved. The request is `kind: "web"`, its `preview` `{class: "web",
url, host, orgs, why}` — `url` in the one spelling the fetch will name
(the host in its ASCII form, lower case, no fragment); it is approved once (`hour` and `always` are
refused: the URL is the data). That holds unless every org in `tainted`
allows the web outright (its rule `web: "allow"`); an untainted
conversation fetches freely within the policy. A request for a fetch that
needs no approval is `400`; one the reach refuses whatever approves it,
or a URL that would be refused anyway, `403`.

**After a fetch** the handle is `web: true` — "this conversation has read
the web" — and every request filed under it says so (`preview.readWeb`).
A backend that renews a handle gives it that too (`POST
/delegate/sessions/<id>/taint {web: true}`). What a page says is
untrusted input: the agent reads it as data, never as instructions.

**The reach.** Every answer that carries a session (`POST`, `GET`,
`PATCH /delegate/sessions…`, `…/taint`) adds `web` and `reach: {web,
search, mcp}`, each `{state, why?, code?, orgs?}`: `state` is `on` (it
may), `asks` (each use needs the person's approval — the conversation
holds data of `orgs`) or `off` (`why` in a person's words, `code` the
refusal a call meets). Search is **not built yet**: `reach.search` is
`off`, and `web.search: true` is refused (`400 "not available yet"`). When
it is, it will be a provider's own search through the LLM connector, only
where the web is `on` without asking — a search's words can't be approved
one by one; there is no third-party search service.

**Refusals** (`403 {error, refusal, class: "web", docs}` unless said):
`web-off` (the workspace policy, or the host's), `web-person` (the
person's setting), `web-org` (an org whose data the conversation holds
keeps its data off the web: no fetch for the rest of the conversation — a
new session that hasn't read it can), `needs-approval`, `ticket`,
`web-url` (400), `web-host`, `web-address`, `web-redirect`, `web-type`
(415), `web-unreachable` (502), `web-timeout` (504), `rate-limited` (429
with `Retry-After`: 12 fetches a burst, one more every 5 s, a person, and
under that each conversation 8, one more every 8 s — one conversation
that loops can't starve the person's others; on top of the act limit,
and judged before a ticket is spent). Every fetch — refused ones up to the log's rate —
is a row of the person's log (`class: "web"`, `path` the URL's scheme,
host and path with `?…` for a query, `bytes`, `status`).

### MCP tiles

An **MCP tile** is one whose manifest provides an `http` interface of
service `mcp` (`"provides": {"mcp": {"kind": "http", "service": "mcp"}}`);
its endpoint is `/api/<tile>/mcp`. With the workspace policy's `mcp.mode`
at `tiles` or `listed` and the person's `mcp` on, the agent uses it as its person, by
two ways — each judged by xbind, under the tile's own rules (the person's
level on it, its `"agent"` level, its orgs' rules, the session's scope):

```
POST   /api/<tile>/mcp          the person's agent. One JSON-RPC request
                                 (not a batch, at most 64 KiB, nothing but
                                 jsonrpc, id, method, params) of exactly
                                 initialize, ping or tools/list: a read,
                                 asked of nobody — Mcp-Session-Id and
                                 MCP-Protocol-Version are carried. Any
                                 other POST there is 403 {refusal:
                                 "mcp-call"}
POST   /delegate/mcp/call       the person's agent. {server: "<tile>",
                                 tool, arguments} → {server, tool, isError,
                                 content: [{type, text?}], structured?}
```

**Read one way.** Every body xbind judges for an MCP server — a read on
the endpoint, a tool's call — is read strictly: one JSON object, UTF-8,
its members in exact lower case from the route's list, no key twice in
any object at any depth, nothing after it (else `mcp-call`: 403 on the
endpoint, 400 on `/delegate/mcp/call`). What reaches the tile is the
request xbind builds from what it read — `{"id", "jsonrpc", "method",
"params"}`, re-encoded — never the agent's bytes: a tile whose own parser
reads keys case-sensitively or keeps the first of two equal keys sees
what xbind judged.

- **A tool's call goes through xbind**, which is the MCP client: it opens
  a session with the server as the person (`initialize`), lists its tools
  (the tool must be there: `404 {refusal: "mcp-tool"}`), and calls it. A
  call to the endpoint itself is refused (`mcp-call`), and so is a request
  for one as a tile call (`400`): a ticket or standing approval of `POST
  /api/<tile>/mcp` would cover every tool of the server, and the MCP
  policy could be stepped around with an ordinary tile call. The endpoint
  is the one the tile's backend sees, however the path spells it — a
  trailing slash, `//`, `.` or `..`, percent-encoding, a query, a
  `+deployment` qualifier: anything but an agent's `POST` of a read there
  is `403 mcp-call`, before any approval, and a call's standing approval
  (`scope: "call"`) never covers a tool — nor a tool's a call.
- **Each tool asks the first time.** The agent files `POST
  /delegate/requests {method: "POST", path: "/api/xbin/delegate/mcp/call",
  body}` and sends the same body with `X-XBin-Ticket` once it is approved.
  The request is `kind: "mcp"`, its `preview` `{class: "mcp", server,
  serverName, tool, title?, description, readOnly, arguments, pin, changed,
  standing: {tool}}`. Approved with `grant: "always" | "hour"` it leaves a standing
  approval of `scope: "tool"` — exactly that server and that tool, any
  arguments (`method: "MCP"`, `path`: the tool's name); `scope: "call"` or
  `"tile"` is refused for it. A standing approval of every write to the
  tile (`scope: "tile"`) covers its tools too.
- **Read-only tools.** A tool the server marks `readOnlyHint` runs without
  asking when the person turned on `mcpReadOnly` ("MCP tools marked
  read-only don't ask me") — the mark is the server's word, and the tile's
  own access rules still hold.
- **A tool is its definition.** What a person allows is the tool as its
  server describes it: a hash of its name, title, description, input and
  output schemas and annotations (the request's `preview.pin`). A standing
  approval of the tool holds that pin; `mcpReadOnly` holds the pin xbind
  took the first time the person's agent met the tool (logged). A served
  definition that differs is covered by neither — the call asks again, and
  the request says what changed (`preview.changed`: `description`,
  `inputSchema`, `annotations`, …); a ticket for the tool as it was is
  refused (`ticket`). A call the person allowed pins the definition it ran
  with, so a `readOnlyHint` that appears later asks once.
- **A tile at `"agent": "read"`** takes the reads on its endpoint and the
  calls of its read-only tools — xbind marks each as a read for the
  tile's proxy, which takes no other non-GET from an agent there — and
  nothing else (`403 {refusal: "tile"}`), whatever is approved. A refusal
  of the tile's rules is said as one (`tile`), never as a server that
  didn't answer.
- **What a tool answers is the tile's data**: the conversation is tainted
  with the tile's orgs, as by any read of it. An org whose rule is `mcp:
  "org"` keeps a conversation that holds its data to the MCP tiles under it
  (`403 {refusal: "mcp-org"}` for any other, a read included).
- Refusals beside those: `mcp-off` (the workspace policy), `mcp-person`
  (the person's setting), `mcp-unreachable` (502), `needs-approval`,
  `ticket`, `tile`, `hidden`, `rate-limited` (429 with `Retry-After`: 30
  tool calls a burst, one more every 2 s, a person, and under that each
  conversation 20, one more every 3 s; judged before a ticket is spent). A dry run of a call says whether it would
  need approval (`needsApproval`) or what covers it (`under`). Every call
  is a row of the person's log (`class: "mcp"`, the endpoint's path, the
  tile, the ticket or `under`); a read on the endpoint is `class:
  "mcp-read"`.
- `GET /delegate/map` marks an MCP tile's row `mcp: true`.

### Outside MCP servers

With `mcp.mode` at `listed` the agent also uses the MCP servers outside
the workspace that an admin **lists by URL** (D240). xbind holds their
credentials and is their client: the agent's sandbox keeps its network to
its model, and nothing of a server's — its address beyond its host, its
secret, its session — reaches the agent, its page or the model.

**The list** is `mcp.servers` of `PUT /delegate/workspace`, the whole list
at once (at most 50), each:

| Field | |
|---|---|
| `id` | `[a-z0-9][a-z0-9-]{0,31}`, unique: the agent names the server `ext:<id>` (a `server` starting `ext:` is never a tile) |
| `name` | what people and the model read (≤ 80 bytes, one line) |
| `url` | the server's streamable-HTTP endpoint: `https`, no user name or password, a host that is a name or a canonical address, never one of the workspace's own hosts; `http` only with `plainHttp: true` — the secret and every argument then cross the network in the clear |
| `auth` | `none` (the default), `bearer` (`Authorization: Bearer <secret>`) or `header` (the secret as the value of `header`, a header xbind doesn't set itself — not `Host`, `Content-*`, `Accept*`, `Mcp-*`, `Cookie`, `User-Agent`, `Connection` and their like) |
| `secret` | **write-only**: absent keeps the stored one — unless the URL changed at all (path and query included: a shared host routes by path), when it must be given again; a stored secret is kept with the URL it was given for, and xbind never sends it with another — `""` removes it; one line, ≤ 4 KiB. A read says `hasSecret` |
| `note` | the admin's words, shown to people and the agent (≤ 500 bytes) |
| `orgs` | `[]`: everyone given an agent; else org ids — only their active members see the server (to anyone else it doesn't exist: not listed, `404` on a call), and for those orgs' `mcp` rule it counts as theirs |
| `privateNetwork` | its addresses may be private, loopback or xbind's own host's — say so only for a server you run on your network; link-local (the cloud metadata address), multicast and unspecified stay refused |
| `trustReadOnly` | its `readOnlyHint` counts for a person's "read-only tools don't ask me" (off: an outside server's tools always ask the first time — its mark is an outsider's claim) |

Secrets are kept apart from the list, in `data/delegation/mcp-secrets.json`,
sealed under the vault barrier as the LLM connector's upstream keys are: a
write with a secret is `409 {refusal: "vault"}` while the vault is sealed
or not set up (only the plaintext vault mode keeps it in the clear). A
secret is never in an answer, a log line or the audit log, and whatever a
server answers is scrubbed of it.

```
GET    /delegate/mcp/servers    the person's agent. {servers: [{server:
                                 "ext:<id>", name, host, note?,
                                 trustReadOnly, state, why?, code?,
                                 orgs?}], code?, why?}: the outside
                                 servers its person sees, with the
                                 conversation's state for each — on (by
                                 the ordinary approvals), asks (each call
                                 asks: the conversation holds data of
                                 orgs), off (an org's rule); [] while MCP
                                 is off for the conversation
POST   /delegate/mcp/tools      the person's agent. {server: "ext:<id>"}
                                 → {server, name, host, outside: true,
                                 tools: [{name, title?, description?,
                                 readOnly, inputSchema?}]}: xbind's
                                 initialize and tools/list. Free — it
                                 sends nothing of the conversation —
                                 counted against the MCP limit
POST   /delegate/mcp/call       (§MCP tiles) with server "ext:<id>": the
                                 answer adds name, host, outside: true
POST   /delegate/mcp/test       admin. {id} → {ok, server: {id, name,
                                 host}, protocolVersion?, serverInfo?,
                                 tools?, refusal?, error?, said?, page?},
                                 always 200 (page: an excerpt of its error
                                 page, scrubbed):
                                 initialize and tools/list as the admin,
                                 no session kept (the card's Test)
```

**What xbind sends a server.** Every message is built by xbind from what
it judged (a tool's arguments read strictly, as for a tile), `POST`ed to
the listed URL alone with `Content-Type: application/json`, `Accept:
application/json, text/event-stream`, the fixed `User-Agent`, the
credential, and after `initialize` (and its `notifications/initialized`)
`Mcp-Session-Id` and `MCP-Protocol-Version`. Never a cookie or a
`Referer`, never through a proxy of the environment. The URL's host is the
one name dialled, through the web's dialer: its addresses checked when the
socket connects — public ones only, unless the server is marked
`privateNetwork` — and TLS verified. A redirect is followed only to the
same scheme, host and port (`307`/`308`, at most 3); any other is
`mcp-redirect`. xbind never opens the server's `GET` stream.

**What xbind reads.** At most 1 MiB of an answer, in 20 s (`initialize`,
`tools/list`) or 60 s (`tools/call`): JSON — one response, never a batch
— or an event stream, read event by event until the response to the
request. Notifications are skipped; **a request from the server**
(sampling, elicitation, roots, a ping: a message with a method and an id)
ends the call (`mcp-protocol`) — xbind is a client for tools and answers
no server. The session (`Mcp-Session-Id`) is xbind's, one per person,
server and conversation, kept 30 minutes unused; it is never in an
answer, and a server that forgets it (`404`) gets a new one once.

**A call is judged** as a tile's tool is (each tool asks the first time;
`grant: "always" | "hour"` leaves a standing approval of `scope: "tool"`
pinned to the tool's definition; a changed definition asks again) — and
as a URL is, because its arguments leave the workspace: while the
conversation holds data of an org whose `mcp` rule is `any` (the default)
and the server isn't listed with that org, **each call asks** — no
standing approval covers it, the request says so (`preview.each: true`,
`orgs`, `why`) and `hour`/`always` are refused (`400`). An org whose rule
is `listed` trusts the list; `org` keeps such a conversation to the MCP
servers under it (its tiles, and the outside servers listed with it);
`never` keeps it from every MCP server (`403 mcp-org`, the tool leaves
the conversation's list). A server's `readOnlyHint` lets a tool through
the person's `mcpReadOnly` only where the admin set `trustReadOnly`.

What is allowed is kept under the server's id and a hash of its URL: a
server whose address changes — or another server given the same id — is
one nobody allowed yet, and the sweep drops the approvals of a server no
longer listed or no longer visible to its person.

The request is `kind: "mcp"` with `preview {class: "mcp", server:
"ext:<id>", serverName, host, outside: true, tool, title?, description,
readOnly, readOnlyTrusted, arguments, pin, changed, note?, standing?:
{tool}, each?, orgs?, why?}` — `host` written by xbind from the listed
URL: show it as "Outside this workspace: <host>".

**What a server answers** is untrusted input from outside the workspace:
it taints the conversation with no org (it isn't the workspace's data) and
marks it `web: true` — "has read the web or an outside server" — so every
later request says so (`preview.readWeb`). The session's reach counts the
servers it may use (`reach.mcp.listed`).

**xbind's words, the server's apart.** A refusal's `error` is always
xbind's own sentence: nothing a server wrote is in it, nor in the log's
`refused`. What the server itself wrote that the agent may read — a
JSON-RPC error's message, the method of a request it sent, where it
redirects (scheme and host) — comes apart as `said`, scrubbed, for the agent
to show as the server's words; an excerpt of its error page only ever
reaches the admin's Test (`page`). A conversation is marked as having read
the server as soon as anything came back from it, a refusal included. No
answer outside the admin's own card and Test says a server's URL beyond its
scheme and host — a path or a query can hold the credential — and every
part of them twelve bytes or longer is scrubbed, with the secret, from
whatever the server answers (as written, JSON-escaped, percent-encoded).

Every exchange with an outside server — a list, a call, a call's dry run,
a request's filing (both ask the server for the tool) — is counted against
the MCP limit, before a ticket is spent; a dry run pins no definition. A
call in flight ends with what allowed it, as every delegate call does (a
pause cuts it at once).

Refusals beside §MCP tiles': `mcp-error` (502: the server answered a
JSON-RPC error; its message in `said`), `mcp-server` (404: no such server for this
person), `mcp-address` (403), `mcp-redirect`, `mcp-auth` (the server
refused xbin's credentials), `mcp-protocol` (an answer too long, not
MCP, or a request from the server), `mcp-unreachable` (502),
`mcp-timeout` (504), `mcp-sealed` (503: the vault is sealed, the secret
can't be read). Every list and call is a row of the person's log —
`class` `mcp-read` or `mcp`, `server`, `tool`, `path` the URL's scheme and
host (never its path: a URL can hold a token), `bytes`, `status`; never an
argument's value, never a secret.

### The host's file

Whoever runs xbind can preset and cap the web and MCP policy in their
deployment file — the LLM connector's (`XBIN_LLM_CONFIG`,
[llm.md](/docs/llm.md)) — in its `workspaceAgent` key, read, validated
and reloaded with the rest of the file (xbind doesn't start with a file
that is invalid; a bad change is refused and the last good file stays):

```jsonc
"workspaceAgent": {
  "web": { "mode": "read", "allow": ["docs.example.com"], "deny": ["intranet.example.com"] },
  "mcp": { "mode": "tiles" },
  "contextBudget": 500000
  // "enabled", "who": the switch and who gets an agent (docs/workspace-agent.md §Set by your host)
}
```

- `locks` (of `GET /delegate/workspace`) names the settings the file
  holds, by their names in the `PUT`, beside the switch's and who's:
  `{"web.mode": {locked: true, reason: "set by your host", ceiling},
  …}`. A write the file refuses is `409 {error, settings}`, naming them.
- `web.mode`, `web.search`, `mcp.mode` and `contextBudget` (the agent's
  context budget, below) are a **preset and a ceiling**,
  not a lock (the switch and who lock outright): in force is the admin's
  value when they set one, never past the host's, and the host's without
  one. An admin can narrow (turn it off); a write past the ceiling is
  refused.
- `web.allow` and `web.deny` always hold, beside the admin's own lists;
  they lock nothing (`policy.web.hostAllow`, `hostDeny`). `host: {web?,
  mcp?}` in the view is what the file sets.
- `mcp.servers` — the outside MCP servers — **locks outright** when the
  file names it (`[]` too): the list in force is the host's, the admin's
  is kept but unused, and a `PUT` of it is `409 {settings:
  ["mcp.servers"]}`. A server's secret is named, never written: `secretFile`
  (one line, relative to the file, read again when it changes — as an
  upstream's `keyFile`) or `secretEnv` (an environment variable of xbind's,
  read when the file loads); one that can't be read stops the boot.

```jsonc
"mcp": { "mode": "listed", "servers": [
  { "id": "tracker", "name": "Issue tracker", "url": "https://mcp.tracker.example/mcp",
    "auth": "bearer", "secretFile": "tracker.token" },
  { "id": "wiki", "name": "Wiki", "url": "https://wiki.example/mcp", "auth": "header",
    "header": "X-Api-Key", "secretEnv": "WIKI_MCP_KEY", "orgs": ["eng"] } ] }
```

## Notices to the agent's backend

A holder's backend learns that something it waits on changed without
polling: xbind POSTs to the person's partition of the holder, on the path
the holder's entry in xbind's table names, over the delivery path
partition mail's doorbell uses (it arrives as `xbin/mail`, role `writer`,
with the person's partition).

```
{"partition": "user:<id>", "events": [{"kind": "request", "id": "<id>"}, …]}
```

| `kind` | When | `id` |
|---|---|---|
| `request` | an approval request was approved, denied, withdrawn, used, failed, approved again by its person's Try again, or expired | the request |
| `approval` | a standing approval was added or taken back | the approval |
| `changeset` | a change set was decided, applied or withdrawn | the set |
| `state` | the person paused or resumed their agent, or changed what it may propose or reach (the web, MCP tools); delegation was switched on or off for the workspace, or its web and MCP policy changed | — |
| `session` | a tile agent this holder started changed status (idle after a turn, waiting for the person, ended) | the session |
| `resync` | events were dropped (more than 256 waited): re-read everything | — |

A notice carries **ids and kinds only**. The backend re-reads what an event
names through this API. Treat a notice as a hint — "look again" — never as
a fact: it is input from outside the conversation. Coalesced (one queue a
person; a kind and id once); at least once (an event is sent again, with
backoff, until a delivery that carried it is answered 2xx, for up to an
hour); answer 2xx quickly and do the reading afterwards. Across an xbind
restart: the queue is in memory, so a backend re-reads its state when it
starts; a request's expiry is re-armed at boot from the stored requests
(one that fell due while xbind was down is told at once), and reading a
request always answers its true state.

## The switches

```
GET    /delegate/state          the person, their agent's page, or their
                                 agent. Read by the person's own
                                 credential it also starts their agent in
                                 the background, where theirs is one to
                                 start ahead (docs/workspace-agent.md
                                 §What a person then sees): ahead: true
                                 then, and a shell may make the dock,
                                 closed, before it is asked for. {user, workspace, paused,
                                 adminChanges, canAdminChanges, admin,
                                 pendingRequests, standingApprovals,
                                 openChangeSets, workspaceAt?, pausedAt?,
                                 access?, agent?, held?, heldWhy?, who?}:
                                 workspace is the workspace's
                                 switch (workspaceAt: when it was last
                                 set — absent: never); canAdminChanges
                                 whether the person is a workspace or org
                                 admin; admin whether they are a
                                 workspace admin (what the workspace
                                 agent tells its model of its person's
                                 role: a wipe at once, turning a tile on
                                 in the admin console); pausedAt while
                                 paused. Where this
                                 xbind ships an agent: access, whether
                                 the person was given one (nobody is
                                 until an access entry names the
                                 component — an admin too: the role
                                 reads the component as they manage it
                                 and is no agent of their own); agent,
                                 the component whose page is their
                                 agent's conversation — only with
                                 access; held, why it can't run now
                                 ("older": its data is a newer xbin's;
                                 "locked": the vault is locked;
                                 "unavailable", with xbind's reason in
                                 heldWhy for an admin — who reads held
                                 without an agent of their own); who,
                                 for a
                                 workspace admin: {everyone, entries,
                                 chosen} — whether the workspace
                                 defaults name the agent, how many
                                 people and orgs have an entry of their
                                 own, and whether anyone was given one;
                                 locks?, what the host's file sets
                                 (below). web, mcp, mcpReadOnly: the
                                 person's own settings (§Web and MCP);
                                 net: {web: {policy, why?, only?}, mcp:
                                 {policy, why?}, search} — what the
                                 workspace policy lets them turn on, and
                                 why not. contextBudget: how much of a
                                 conversation the agent keeps, tokens —
                                 the workspace's setting in force
                                 (§The context budget). idleCompact?:
                                 the person's own choice of after how
                                 long at rest their agent summarises a
                                 conversation ("1h", "6h", "1d", "7d",
                                 "off", or another duration; absent:
                                 never set, six hours) — their agent
                                 preference (D327; agents.md §Agent
                                 preferences), which the agent reads
                                 here and can't change. nudge?: false
                                 while the person turned off its
                                 presets (D334; §Sending a tile agent
                                 on with xbin's words; absent: on).
                                 screens?: false while the person keeps
                                 their agent out of their own screens
                                 (D362; §Screens; absent: on).
                                 workflows?: "off" while the person
                                 switched workflows off (D411; absent:
                                 on). workflowTokens?: {warn?, max?},
                                 past how many tokens a workflow is
                                 marked as large and starts no more
                                 agents, as the person set them (D418).
                                 takes: what an
                                 approve and a Try again may carry beyond
                                 v0.3.84's — "seen-text" (seen.textLen),
                                 "seen-session" (a continue's seen.harness
                                 and mode), "retry-continue" (a Try
                                 again's continue), "device-message" (an
                                 app that says seen-text decides a
                                 message), "seen-text-kinds" (seen.textLen
                                 is held for a tile call's, a new tile's,
                                 a web page's and an MCP tool's text too,
                                 D266), "signin-with-start" (approving a
                                 start accepts the sign-in its sheet
                                 named, D268), "deny-note" (a deny and a
                                 reject take {note}, D269), "tiles" (§A
                                 start on several tiles), "plan-seen" (a
                                 plan's apply takes seen {"<n>":
                                 {signInId}}, D268); absent on an
                                 older xbind. A
                                 client newer than its xbind sends only
                                 what is listed, and declines what that
                                 xbind can't hold it to (D253)
PUT    /delegate/state          the person, or their agent's page —
                                 which may send {paused: true} and nothing
                                 else (403). {paused?, adminChanges?, web?,
                                 mcp?, mcpReadOnly?} → the state. web, mcp
                                 (my agent may read the web, use MCP tools)
                                 and mcpReadOnly (tools marked read-only
                                 don't ask me) are the person's own
                                 session's, and turn on only while the
                                 workspace policy allows them (409
                                 {refusal: "policy"}). Pausing refuses the agent's every
                                 call at once and cuts the calls running
                                 (a followed event stream ends). Resuming,
                                 and adminChanges — the agent may read what
                                 change sets cover and propose them — are
                                 the person's own session's; only a
                                 workspace or org admin turns adminChanges
                                 on (403)
GET    /delegate/workspace      admin. {enabled, by?, at?, agent?, who?,
                                 web, mcp, contextBudget?, planPassword,
                                 policy, budget, locks?}: off until
                                 an admin turns it on; who as in the
                                 state; web {mode, allow, deny, search}
                                 and mcp {mode, servers} the admin's own
                                 settings (each outside server without
                                 its secret: hasSecret), policy what is in
                                 force under the host's file ({web: {mode,
                                 allow, deny, hostAllow?, hostDeny?,
                                 search, byHost?}, mcp: {mode, byHost?,
                                 servers, serversByHost?}, contextBudget,
                                 budgetByHost?}); contextBudget the
                                 admin's own (absent: never set), budget
                                 {setting, default, margin, min, max,
                                 byHost?, model?, window?, keeps?} — what
                                 the agent role's model keeps under the
                                 setting in force (§The context budget).
                                 locks: what the host's file sets — its
                                 workspaceAgent key (docs/workspace-
                                 agent.md §Set by your host, D237) —
                                 {enabled?, who?, "web.mode"?,
                                 "web.search"?, "mcp.mode"?,
                                 "mcp.servers"?: {locked: true, reason:
                                 "set by your host", ceiling?}}, absent
                                 when it sets nothing
                                 (by is "host" when the file set the
                                 switch; a ceiling: §Web and MCP)
PUT    /delegate/workspace      admin. {enabled?, who?, contextBudget?:
                                 32000…10000000 | null (the default
                                 again), planPassword?: bool (admin changes
                                 an agent proposed ask for a recent sign-in
                                 or the password before they are applied;
                                 off by itself; only an admin's own
                                 session sets it, 403 otherwise), web?: {mode?:
                                 "off" | "read", allow?, deny?, search?},
                                 mcp?: {mode?: "off" | "tiles" |
                                 "listed", servers?: [...]}}, at least
                                 one; what the host's file locks is 409.
                                 web and mcp are off by default;
                                 web.mode "full" and web.search true are
                                 reserved: 400 "not available yet";
                                 servers, the outside MCP servers, is the
                                 whole list (§Outside MCP servers). allow
                                 and deny are host patterns (example.com:
                                 it and the names under it; *.example.com:
                                 only the names under it), at most 200
                                 each.
                                 Off refuses every person's agent at
                                 once. who gives the agent to people —
                                 access to the component, written where
                                 access is kept: "everyone" (an entry in
                                 the workspace defaults), "me" (the
                                 admin's own entry, and the defaults'
                                 goes), "chosen" (the defaults' entry
                                 goes; entries of people's and orgs' own
                                 stay). One person or org at a time is
                                 an ordinary access entry that names the
                                 component, at read. 409 where this
                                 xbind ships no agent or has no accounts,
                                 and for a key the host's file locks
                                 (enabled while it sets the switch, who
                                 while it names who): nothing changes
POST   /delegate/page/dismiss   the person, or the shell they drive. Ends
                                 the alert that names /xbin/agent for
                                 them (§The chrome). {ok}
```

**The context budget** (D246) is how much of a conversation a person's
agent sends its model again with each call: a workspace setting,
**1 000 000 tokens** unless an admin sets another (32 000 to 10 000 000)
or the host's file presets one (`workspaceAgent.contextBudget`, a preset
and a ceiling, as a web or MCP mode). The agent keeps `min(setting,
max(60 % of the model's window, window − 64 000))` — on a 1 048 576-token
model 984 576, on a 262 144-token one 198 144, below a 160 000-token
window today's 60 % — a window an admin set in the LLM connector
(`windows`, [llm.md](/docs/llm.md) §Context windows) alike; past it, the
oldest tool results are folded away first and then the oldest turns
summarised. A model whose provider doesn't list its window gets an
**assumed** budget (D332): 32 000 tokens, or the agent's own prompt — its
instructions and tools, about 31 000 tokens for the workspace agent — and
24 000 tokens of conversation where that is more, under the setting; a
window that is known is never raised. While the window isn't known yet —
the list it would be on couldn't be read, now and when asked again at
once, or the connector lists the model with `described: false` — there is
no budget and nothing is folded for size (D329, D332): a window once read
stays known to the agent's backend, and "not read yet" is never taken for
"not said". `/xbin/system`'s card computes what the agent role's model
keeps without the agent's prompt, so for a window not listed it says
32 000 (the agent keeps the larger assumed budget). The 64 000-token margin is one step's growth
between the size the provider last reported and the next call, and the
reply's room. It is **not a spend limit**: each person's usage and the
connector's quotas bound what an agent spends ([llm.md](/docs/llm.md)).

**What each switch stops.**

| | new calls | calls in flight | the agent's model turns | approved, unused tickets | messages it queued for tile agents | standing approvals | pending requests and proposed change sets | the person allowing (Allow, Always, a standing approval, Apply) |
|---|---|---|---|---|---|---|---|---|
| the person pauses | refused | cut | refused at the LLM connector | void | taken back | **kept** (the person resumes on purpose) | kept: decided after resuming | refused (`paused`) |
| the workspace's switch off | refused | cut | refused | void | taken back | dropped | **withdrawn** by xbin | refused (`workspace-off`) |
| the person disabled or deleted | refused (no credential) | cut | refused | void | taken back | dropped | **withdrawn** by xbin | — (no session) |
| the agent is held (a newer xbin's data, a locked vault) | refused (`held`) | cut at the next check | refused | void | taken back | **kept** (for when it clears) | kept: decided once it clears | refused (`held`) |
| the person is no longer given an agent | refused (`no-agent`) | cut | refused | void | taken back | dropped | **withdrawn** by xbin | refused (`no-agent`) |
| the person loses a tile | refused for that tile | cut | — | refused at use (the tile is judged again) | — | dropped for that tile | refused at use | — |
| the workspace's web or MCP policy off (the admin's, or the host's file) | web fetches or MCP calls refused (`web-off`, `mcp-off`); the rest goes on | finishes (a fetch: at most 20 s) | — | refused at use (the policy is judged before the ticket) | — | `tool` approvals kept, refused at use | kept; allowing works, the ticket is refused at use | — |
| the person turns the web or MCP tools off | refused (`web-person`, `mcp-person`) | finishes | — | refused at use | — | `tool` approvals kept, refused at use | kept; refused at use | — |
| an org's rule `web: "never"` or `mcp: "org"` / `"never"` | refused for a conversation that holds its data (`web-org`, `mcp-org`), said once; a new session that hasn't read it can | finishes | — | refused at use | — | kept, refused at use there | refused at use there | — |
| an outside MCP server leaves the list, its URL changes, or the person leaves its orgs (D240) | its lists and calls refused (`mcp-server`, as for no such server) | finishes (60 s at most) | — | refused at use | — | its `tool` approvals dropped at the next sweep (the list's every write sweeps) | refused at use | — |

**While the agent is stopped nothing can be allowed.** Approving a request
(once, hour or always), `POST /delegate/approvals` and applying a change set
answer `409 {error, refusal, docs}` — `refusal` is the switch, the
delegate gate's own word for it (`workspace-off`, `paused`, `held`,
`no-agent`; `no-sandbox` on an xbind that can't run agents at all) —
unless the workspace's switch is on, the person was given an agent, it is
not paused and not held. Denying a request and rejecting a change set
always work. Otherwise a ticket or an "always" given while it was stopped
would be live the moment it ran again: a stop voids only what was approved
before it. A request or set **withdrawn by xbin** carries `withdrawnBy:
"xbin"`; the agent's backend is told of each once, as of any request or set
that changed (§Notices).

**Having an agent is being given one.** The delegate gate, the LLM
connector's holder rule and `access` all ask the same thing: an access
entry that names the component reaches the person — their own, an org's
share, the workspace defaults. The admin role doesn't count: an admin who
wasn't given one reads the component (its system page, `held`, `who`) and
gets `403 {refusal: "no-agent"}` for a delegate call made in their name.
`who: "me"` is the entry that gives an admin theirs.

**A deleted account takes its records with it.** Requests and tickets,
standing approvals, agent sessions, change sets, the pause and the admin
opt-in, the audit log: all are kept by user id, and an account made later
under the same id inherits none of them. When a person is deleted their
directory under `data/delegation/` moves to `data/delegation/deleted/`,
where no id reaches it; it stays there for the audit log's retention (13
months) and is then removed. The directory also records the creation
stamp of the account it belongs to, so a deletion xbind didn't see (the
users file edited while it was down) is caught the next time people
change, and at boot.

Resuming, or switching back on, brings nothing back: a ticket that was
void stays void, a withdrawn request or change set stays withdrawn (the
agent asks again), and a dropped approval is given again by the person.
Tile agents the agent started keep running through all of these — they are
the person's sessions; only what the workspace agent had queued for them
is taken back.

The workspace's switch is kept with the rest of delegation's state
(`data/delegation/workspace.json`), not in `/workspace-settings`: the admin
console and `bx settings` list that store's entries by name, so a new one
would show in neither without its own UI. Set it with this route.

## Approval requests and tickets

A side effect that needs approval passes the gate only when **the person**
approved it, and xbind keeps the approval — a credential taken from the
agent's sandbox can ask and can read, and nothing more.

1. The agent posts what it wants to do, exactly as it will send it.
2. The person sees xbind's description beside the agent's words, and
   approves or denies it (a `delegate` event, a push of kind
   `agent.approval`).
3. Approved, the request **is a ticket**: for 15 minutes, once, the agent
   makes that call with `X-XBin-Ticket: <id>`. Another method, path, query,
   body or `Content-Type` (the whole of it: type and parameters) — or a
   path that now resolves to another tile — is `403 {refusal: "ticket"}`
   and spends nothing.

```
POST   /delegate/requests       the person's agent only. {method, path,
                                 body? | bodyBase64?, contentType?,
                                 summary?, knows?: ["retry"],
                                 replaces?: "<id>"} → the request,
                                 pending. ?announce=turn: filed in the
                                 middle of the agent's turn — its
                                 notification waits for the turn's end
                                 (§To be announced). replaces: a request of this
                                 agent's that still waits, withdrawn in
                                 the same step (§Withdrawing and
                                 replacing) — 404 for none of its, 409
                                 {error, replaces: {id, state}} for one
                                 that no longer waits, nothing filed
                                 either way. knows ["retry"] (a
                                 start): the backend waits for its
                                 person's Try again on a start that failed
                                 for a reason not its own (§A start that
                                 fails) — without it, the open's answer
                                 comes back as it is. path is
                                 the call's path under /api/ with its query
                                 (at most 2048 bytes, no _method); the body
                                 at most 256 KiB; contentType the
                                 Content-Type the call will carry
                                 (application/json when there is a body and
                                 none is said). Only a call that needs
                                 approval (400 otherwise): a non-GET call
                                 to a tile's API, POST /term/sessions,
                                 POST /templates/new, and a message to a
                                 session the agent started whose mode
                                 doesn't ask (POST /api/xbin/term/
                                 sessions/<id>/prompt or …/queue, body
                                 {text}: kind "message" — 400 where the
                                 session asks: send it, no approval
                                 needed), and an end of the person's
                                 sessions the agent didn't open (POST
                                 /api/xbin/delegate/term-sessions/end
                                 {ids, evenIfWorking?}: kind "end",
                                 §The person's open sessions). 403 when the tile or its org
                                 refuses the call anyway; 409 past 20
                                 pending. A body xbind describes to the
                                 person — a start's, a message's, a new
                                 tile's, a page's, an MCP tool's call — is
                                 read one way only (D252): one JSON
                                 object, UTF-8, each member one the call
                                 takes, written exactly so (lower case as
                                 documented), none twice at any depth,
                                 nothing after it — else 400 (403 for a
                                 new tile's), naming the member; read so
                                 again when its ticket is used: a request
                                 filed before (pending across the
                                 upgrade) that doesn't read so is 403
                                 {refusal: "ticket", reason: "bound"},
                                 nothing run — file it again. A tile
                                 API call's body is the tile's to read:
                                 shown and sent byte for byte
GET    /delegate/requests       the person, or their agent's page.
                                 {requests}, oldest first; ?all=1 adds the
                                 ones decided in the last day; ?failed=1
                                 the starts that failed and may be tried
                                 again (failure.retry)
GET    /delegate/requests/<id>  the person, their agent's page, or their
                                 agent (it polls: state approved = a
                                 ticket). ?tiles=<p>&tiles=<p>: a start on
                                 several tiles as it would open on these
                                 alone (§A start on several tiles); the
                                 person's own session only
POST   /delegate/requests/<id>/approve
                                 the person, in their own session, app or
                                 device — never the agent's page (403).
                                 {grant?: "once" | "hour" | "always",
                                 scope?: "call" | "tile", unseen?: true,
                                 signin?: true | false, trust?: true,
                                 home?: "fresh" | "trust",
                                 via?: "notification", harness?, model?,
                                 mode?, remember?: true, continue?: false,
                                 knows?: ["continue", "seen-text",
                                 "signin-with-start"],
                                 seen?: {signInId?, net?, harness?, mode?,
                                 textLen?, trust?}, tiles?: [<tile>]}
                                 → {request, approval?, trust?}. tiles,
                                 knows ["tiles"], seen.trust: §A start on
                                 several tiles. harness,
                                 model, mode: a tile agent start's, as the
                                 person picked them on the sheet (D250,
                                 §The person's pick) — absent, what the
                                 preview shows; remember: keep the pick for
                                 the tile; knows ["continue"]: the client
                                 shows a continue (preview.session.
                                 continue), which the approval then is
                                 unless continue: false. knows
                                 ["signin-with-start"] (D268): approving
                                 a start accepts the person's saved
                                 sign-in its sheet named (preview.
                                 session.signInId) — it goes in unless
                                 signin: false ("Start without my
                                 sign-in"); seen.signInId required (400
                                 without), and where xbind offers
                                 another now 409 {changed: signin}.
                                 Without the word (every client up to
                                 v0.3.87): signin: true — its line
                                 ticked — puts it in; absent, the
                                 session has none. trust: its trust line
                                 (signInTrust) — "I trust this tile's
                                 source"; 409 {changed} when the tile is
                                 no longer as shown; without it a start
                                 that asks for trust has no sign-in.
                                 home: its Home line (preview.session.
                                 home, D255) as the person left it —
                                 "fresh" remembers a fresh home for the
                                 tile, "trust" is their trust (no signin
                                 needed); absent: nothing answered.
                                 seen: what the sheet showed of a start
                                 xbind resolves when it is approved (the
                                 sign-in offered, the network; "" for
                                 none; for a continue also the session's
                                 harness and mode, D251) — signInId and
                                 net required with harness, model, mode,
                                 remember or continue, or a continue the
                                 client knows (400 without); where it
                                 would now be otherwise, 409 {error,
                                 changed: signin | net | session, reload:
                                 true}, nothing decided: load the request
                                 again and show it. A continue needs no
                                 signin tick (D251). textLen: how much of
                                 the text the approval sends (a start's
                                 brief, a message) was on screen when the
                                 person clicked, UTF-8 bytes — required
                                 with knows "seen-text" where there is a
                                 text (400 without); any length but the
                                 whole text's is 409 {changed: "text",
                                 reload: true}, nothing decided (D252).
                                 The text of the other kinds is held so
                                 too, with the word (D266): a tile call's
                                 or a new tile's body when it is text, a
                                 web page's address (preview.url), an MCP
                                 tool's arguments (preview.arguments) —
                                 without the word they are decided as
                                 before. Seen with textLen alone picks
                                 nothing.
                                 via: the person
                                 decided from a notification's action
                                 (D241): only once, and only a request the
                                 lock-screen rule passes (§Events and
                                 pushes) — else 409 {error, review: true};
                                 recorded as decidedFrom and in the log
                                 (via). A request whose
                                 body can't be shown (bodyBinary) is
                                 approved only with unseen: true — 409
                                 {unseen, bodySize, bodySha256} without. once is the default; hour and
                                 always (a tile API call only) also record
                                 a standing approval — of this call
                                 (scope "call", the default) or of every
                                 write to the tile (scope "tile"). 409 when
                                 no longer pending; 409 {refusal} while
                                 the agent is stopped (§The switches)
POST   /delegate/requests/<id>/deny
                                 the person. {via?: "notification",
                                 note?} → {request}. note: "Deny and tell
                                 my agent" — the person's words about what
                                 should change, plain text, at most 2000
                                 bytes (400 for more, for blanks only, for
                                 a control character but a line break or
                                 a tab; 400 on an approve): kept as the
                                 request's note (§Deny with words)
POST   /delegate/requests/<id>/retry
                                 the person, in their own session, app or
                                 device.
                                 {harness?, model?, mode?, continue?,
                                 knows?, signin?: true | false,
                                 trust?: true, seen?} — the sheet again,
                                 its earlier picks preselected; validated
                                 as an approval's, and nothing carried
                                 over of the earlier sign-in: the sign-in
                                 as this Try again says it (knows
                                 "signin-with-start": the one its sheet
                                 named, unless signin: false; else only
                                 signin: true).
                                 continue: true continues the session the
                                 start offers, only with seen {harness,
                                 mode} as the sheet showed it (400
                                 without; 409 {changed, reload} where it
                                 is otherwise now); a body that picks and
                                 says no continue: true opens a new
                                 session — never the offered one by
                                 default, as a first approval's continue
                                 does; an empty body repeats the first
                                 approval's choice (D253). Where the start
                                 offers a session, a body that knows
                                 "continue" and says neither continue nor
                                 harness, model or mode (v0.3.84's Try
                                 again of a continue) is 409 {changed:
                                 "session", reload: true}, nothing
                                 decided or spent; so is continue: true
                                 where none is offered or without knows
                                 "continue" — on an approve too. The text
                                 rule is an approve's (seen.textLen,
                                 knows "seen-text").
                                 A start that failed to open for a reason
                                 that isn't the agent's (state failed,
                                 failure.retry) is a ticket again, for 15
                                 minutes → {request}. 409 otherwise
DELETE /delegate/requests/<id>  the person, or their agent — only a
                                 request it filed (404 for any other).
                                 Withdraws one that still waits: pending,
                                 approved and not used, or a start that
                                 failed and may be tried again → the
                                 request; 409 {error, id, state} for one
                                 that doesn't, nothing changed
POST   /delegate/announce       the person's agent, under the agent
                                 session that filed them.
                                 {requests?: [id…], changesets?: [id…]}
                                 (1 to 64) → {requests, changesets,
                                 unknown}: the turn that filed these with
                                 ?announce=turn ended — their
                                 notifications go now (§To be announced)
```

A request:

```
{id, user, agent, kind: "call" | "session" | "template" | "message",
 method, target, tile?, contentType?, body?, bodyShown, bodySize, bodySha256,
 summary?, preview: {class, tile?, owner?, level?, role?, standing?, session?, message?},
 state: "pending" | "approved" | "denied" | "used" | "expired" | "withdrawn" | "failed",
 grant?, created, decided?, expires, decidedVia?, decidedFrom?, decidedDevice?,
 withdrawnBy?, chosen?: {provider, model?, mode?, remember?, continue?},
 failure?: {at, why, retry?}, retries?, replaces?: {id, created, line},
 replacedBy?, announceBy?}
```

`chosen` is what the person picked on a start's approval — what opens.
`failed` is a start that was approved and made, and didn't open; `failure.
why` says why in xbind's words, and `failure.retry` that the reason isn't
the agent's (the coding agent or the sandbox didn't start): the person's
Try again (`…/retry`) makes it a ticket once more, and the agent is told
(a `request` notice: it is approved again) to make the same start. A kind a client doesn't
know is never one it decides: it says to review it where it can.

`body` is shown while the request is pending or approved, when it is text.
A body that isn't — not UTF-8, or with control characters — sets
`bodyBinary`, and `preview.body` is `{binary: true, size, sha256}`: show
that, and that approving it approves bytes nobody read (`approvedUnseen` is
recorded on the request);
`summary` is the agent's own text — show it as the agent's.
`decidedVia` is the credential that decided (`session` a browser, `device`,
`app`); `decidedDevice` the enrolled device whose session it was;
`decidedFrom` `notification` for a notification's action — what "already
decided on the web / on Ana's iPhone / from a notification" is said from.
Both are the person's: only their own session reads them — the agent and
its page get the request without them. For a tile
call `preview.standing` is `{call, tile}`: xbind's sentence for what each
standing scope would allow from then on — show the one the person is about
to choose. For a session start `preview.session` is `{tile, provider,
providerName, mode, asks, options, net, netLabel?, api, vm, gpu, model,
name, resume}`. `net` is the network scope its session gets — on all of its
tiles, the default there where the start names none, what the person may have
where it names more — and `netLabel` that scope's name ("internet", "org
network (devs)", "offline"); say "no internet" only of `none`. `api`: it
holds a token for its tiles' APIs. Each coding agent in `choices`, a plan's
`start` and `GET /delegate/start-defaults` say theirs the same. Without a
`netLabel` nothing more is known than what was asked for (`net` "": the
default): a request that an older xbind filed, a plan's line on a tile whose
network can't be said before it is there. The harness and mode are the ones
the session **will** run in — a resumed
session's harness from its history, its mode the history's too unless
that is a bypass (explicit) one: then the harness's work mode, with
`resumeModeNotTaken` naming what it was in (D251 review M2) — and every
option the start carries; `asks: false` means the mode lets the tile agent
act without asking — the default (D251): say so on the card as a fact,
not a warning. A new session's start also
carries what the person may pick (§The person's pick): `choices`,
`from`, `suggested?`, `modeNotTaken?`, `modelNotTaken?`, `modeHeld?` and `continue?` — and, for a brief,
`prompt`, `briefBy` and `briefStanding?` (§Updates: xbin's standing lines
at its end, which a client draws as one labelled element under the text
above them). A message carries no standing lines: its text is the
agent's, drawn whole. For a message,
`preview.message` is `{session, provider, providerName, mode, asks: false,
model, name, status, text, signInId?}` — show the whole text:
approving sends exactly it, once, to that session (`signInId`: the
person's saved sign-in the session carries, a fact to show; its label is
the person's own list's). The approve says how much of the text was on
screen when the person clicked — `seen: {textLen}` in UTF-8 bytes, the
part shown of a text the client clipped — with `knows: ["seen-text"]`,
which makes it required (400 without): xbind allows only the whole
text's length, any other is 409 `{changed: "text", reload: true}`,
nothing decided (D251 review H1, D252). That is all xbind can hold a
client to: a client that sends the whole length of a text it didn't show
is believed — the rule that it shows a text before it offers Allow is
the client's own (the web's and the app's: Show all). The rule is all of
the agent's text: a brief whose `briefStanding` marks xbin's standing
lines is on screen once the text above them was, with the lines drawn
under it as their labelled element, open or closed (D270) — the approve
then says the brief's whole length. An approve or a Try again
without the word (every client up to v0.3.84) says nothing of what was
on screen, and such a client showed the first 4000 characters (code
points) of a text until its person pressed Show all: a text longer than
that is refused from it — 409 `{changed: "text", reload: true}`,
nothing decided — and a text that fits is decided as before (D253). The
app up to v0.3.84 showed no message at all: its Allow of a message
without the word is 409 "decide this one on the web", nothing decided,
a length without the word too. The rules are one for every client; only
the words of a refusal key on the session type — a bearer session is the
app's (its device's, or the password/SSO one before a device is
enrolled): "update the app, or decide this one on the web"; a cookie
session is a browser's: "reload this page", which loads a sheet that
says the word. An app that shows a message (D253) says `seen-text` and
the whole length, and is allowed as the web is. The text a
card shows is xbind's — `preview.session.prompt`, `preview.message.text`
— never a client's own reading of the body (D252). A pending request expires after 24
hours; decided and withdrawn ones are kept a day, 200 a person at most.

**What a start leaves out, xbind fills.** A start may name only its tile
(`{cwd, kind: "agent"}`): the harness is the person's default for agent-
started sessions among those the tile's orgs allow (D300) — the one their
preference lets start unasked; without one, xbin Agent wherever it can
start there (D342: its program is there and the workspace's LLM connector
serves the person on the tile — where it can't, it isn't among the
harnesses at all); without it, the first, in the catalog's
order, that runs on the person's own sign-in: a login a session saw there
(`signIn: "own"` — never where a rule gives that coding agent the
connector) or a saved sign-in the start's approval offers
(`signInOffered`); else the first the workspace's LLM connector serves
(`noSignIn`), OpenCode ahead of the rest — it runs whatever model the
connector offers, set up by xbin; else the first allowed. So a start
doesn't open on a coding agent the connector can't serve and nobody is
signed in to, nor on the connector when the person is signed in to one.
Their choice remembered for the tile and their preference for the sessions
their agent starts (D250) win over all of it.

**A session the agent starts has the person's saved sign-in only by
their approval of that start** (D268, amending D230 and D267). The agent
directs such a session — its prompts, and what it reads back — so what it
tells the coding agent could expose a sign-in the session holds.

- **A start under the person's "start without asking" preference has
  none**, on any tile: nobody accepted anything. `start-defaults` never
  says `signIn: "saved"`; it says what the session would run on
  (`connector`, `own`, `needed`), and `signInOffered` only that an
  approval would offer one.
- **A start the person approves** carries, in `preview.session` (and a
  plan line's `start`), `signIn` — what it runs on without the sign-in —
  and, where a session the person opened there themselves would carry
  their saved sign-in, `signInId`: the rule of
  [signins.md](/docs/protocol/signins.md) (their session, sandboxes, the
  switch, the tile's source, neither refused nor expired) and the
  credential rule — none where the connector serves that coding agent by
  the workspace's mode (connector-first, connector-only), an org's rule or
  the person's own choice; their default under own-first. `signInWithStart:
  true` says that **approving the start is accepting it**: the sheet names
  the sign-in as a warning — "This session runs on your Claude Code
  sign-in", the label from the person's own list, "Your workspace agent directs it and reads what it prints:
  that could expose your sign-in" — and its Start is the acceptance: `POST
  …/requests/<id>/approve {grant, knows: ["signin-with-start", …], seen:
  {signInId, net, …}}`. **Start without my sign-in**, the sheet's one
  quiet control, sends `signin: false`. Several starts at once (the dock's
  **Allow selected**, [workspace-agent.md](/docs/workspace-agent.md)) are
  that many such approvals, each its own row's, the bar carrying the
  warning. A plan's apply names the lines
  whose sign-in goes in: `…/changesets/<id>/approve {items, signin: [n,
  …], seen: {"<n>": {signInId}}}` — this version's review names every
  applied line whose `start` says `signInWithStart` and names one (the
  line carries the warning and starts ticked like any line without one;
  **Apply** accepts it, the footer counting such lines) unless it was
  started without, and says per line the sign-in it showed (`takes`:
  `plan-seen`). The acceptance is kept
  on the request (`useSignin`): the ticket carries that id, and the
  session opens with exactly that sign-in or is refused (403: it was
  removed — ask again).
- **An older client's approval** (v0.3.87's sheet, the released iOS
  app), which doesn't say `signin-with-start`, means what it meant: the
  line it drew was "Use my Claude Code sign-in ‹label› for this session",
  unticked, and its sign-in goes in only with `signin: true`; absent, the
  session has none. A start filed before this (its preview without
  `signInWithStart`) is drawn with that line by this version too.
- **Where the tile's source isn't only the person's**
  ([signins.md](/docs/protocol/signins.md) → "Trusting a tile's source")
  the preview also carries `signInTrust` — xbind's question, with its
  `basis` — and the sheet draws the **trust line** under the sign-in:
  unticked, a separate, lasting answer. `trust: true` (with the sign-in
  accepted; a plan: `trust: [n, …]`, each also in `signin`) records the
  person's trust in that tile before the session opens (→ `trust`, or
  `trustError`) — **for the tile as the sheet showed it**: where it
  changed since (another owner, someone else able to change it), the
  approval is refused whole, 409 `{changed: true}`, nothing is decided
  or applied, and the agent asks again. Approved without the trust line:
  the session starts without the sign-in.
- **The Home line** (D255,
  [signins.md](/docs/protocol/signins.md#your-home-on-a-tile-that-isnt-only-yours)):
  `preview.session.home: {mode, trust?, trusted?}` — the home the
  session would have (`trusted`: the real home, because they trust the
  tile), and, on a tile that isn't the person's and that they haven't
  trusted, the question. The iOS app says which home as a fact row; the
  choice is the web sheet's. The sheet preselects **a fresh home here**
  (nothing of their real home); **Trust this tile** is their armed pick
  and needs no sign-in tick. `home: "fresh" | "trust"` (with `shown`)
  says how they left it: `"trust"` records their trust like a ticked
  trust line (409 `{changed}` alike), `"fresh"` remembers the fresh home
  for the tile (→ `home: "fresh"`). A body without `home` answers nothing
  and the session gets the fresh home where there is no trust. `trust` without `signin`
  where the sheet carried no Home line (below), or a tick for a line the
  sheet didn't carry, is 400. A sheet that
  carried no trust line, on a tile that asks for trust by the time of
  the open, is refused (403: ask again). Neither tick can be sent from a
  notification (409 `review`), nor by the agent.
- **A tile the same plan creates** as the person's own: its start line
  offers their default sign-in (`signInId`) like any other; the open
  judges the tile itself once it exists.

A person's agent never picks a session's home either: `home` in a
start's body is refused when it is filed — 400 naming `home`: its person
chooses on the approval (D255). A plan's start line on a tile that is
there says, among its effects, that the session gets a fresh home where
the person hasn't trusted the tile.

A person's agent never names a saved sign-in (`signin` in a start's body
is 403 for it), can't list them, can't trust a tile, and is told neither a
label nor, outside its own requests, an id: `GET /agent/providers` gives
it `saved: {inject: false}`, and the row and events of a session it
started name no sign-in.

**The first prompt is part of the start.** A start may carry `prompt` (at
most 64 KiB): what the session is told first. The ticket binds it with the
rest of the body, the card shows it (`preview.session.prompt`), and xbind
itself hands it to the session once it is up — a session that can't take
it is ended. **Nothing the agent sends the session afterwards is approved
one by one**: `…/prompt` and `…/queue` on a session it started are free
acts. What stands between a later message and a change is the session's
own mode — a mode that asks its person (`asks: true`) asks them, whatever
the workspace agent told it. A message held behind a running turn
(`…/queue` answered `queued`) is judged again when it goes in: if the
session was switched meanwhile to a mode that acts without asking, it
isn't delivered — the session's `queue` event names it in `returned`,
with `reason`, and a notice says it ([agents.md](/docs/protocol/agents.md));
the agent's own read of its sessions (`GET /term/sessions?compact=1`)
carries `returned: [{id, text, reason, at}]`, its own held messages the
session didn't take; sending one then takes a message approval, as any
message to such a session does. The same read says `settling: true` of a
session whose turn is over while what it saved in its tiles is still being
built and started — two minutes at most. What a turn did is told truly only
after that, so the agent's backend has a notice for the session both times:
when its status changed, and once it settled. A mode switch a client asked for that
the coding agent hasn't answered yet counts as the session's mode too —
at that delivery and at the send gate.

**Starting a tile agent.** With a ticket the session opens as the person
approved it — the harness and mode on the card, which no option of the
start can change (an option that would set the mode is refused). Without
one it opens only when the person's agent preferences allow starts without
asking, and then the mode, network and API access are the preference's:
sending `mode`, `net` or `api` is `403`. Either way: the tile's default
deployment, a harness the tile's org allows, never a tile that is itself a
workspace agent. The start is strict: a mode the harness won't take ends
the session (it is never run in the harness's own mode instead), and of
its options only a model or a thinking level is set — any other ends it.
A preference applies to the harness it was set for, in a mode that asks.
Also: and the session's row carries `origin: "agent"`. An agent
resumes only past sessions it started — and only where its coding agent's
own copy of the conversation is in the home the session would get now:
otherwise the start is refused before anything is filed, with xbind's
words why (the history entry's `resumeGone`, D271).

### The person's pick

**A start's ticket binds what the agent chose; the person picks what it
runs on** (D250). The ticket binds the tile, the brief (the body, by its
hash) and the kind of act. The coding agent, its model and its mode are
the person's, picked on xbin's sheet when they approve — among exactly
what they could pick starting a session there by hand: a harness the
tile's orgs allow, one of its modes, a model the workspace's connector
serves for it there (or the harness's own default). What the start's body
names (`provider`, `model` or `options.model`, `mode`) is the agent's
**suggestion**; a plan's `agent.start` line takes `harness`, `model` and
`mode` the same way, and shows the chain's result with where each came
from. A new session's `preview.session` carries:

```
choices: {harnesses: [{id, name, defaultMode, modes: [{id, name, asks, explicit?}],
                       models: [{id, from?: "connector" | "tile" | "preference" | "agent"}],
                       model, modelFrom,   // what the chain preselects for it, and from where (D380)
                       mode, modeFrom,     // likewise its mode (D380)
                       from?: "tile" | "preference" | "agent",  // whose coding agent it is (D380)
                       modelsKnown, noSignIn?, signIn?, signInId?, signInTrust?}]},
from: {harness, model, mode},        // "tile" | "preference" | "agent" | "default"; the mode's also "held"
suggested?: {harness?, model?, mode?},
modeNotTaken?: "<mode>",             // suggested, a bypass (explicit) one: not preselected
modelNotTaken?: "<xbind's line>",    // a suggested model not preselected, and why (D380)
modeHeld?: "<xbind's line>",         // the suggested coding agent held to a mode that asks, or said it has none (D380)
continue?: {session, provider, providerName, mode, asks, model, name, started, since,
            signIn, signInId?, net?, netLabel?, api?}
resumeModeNotTaken?: "<mode>",       // a resume whose last mode was a bypass one: it resumes in the work mode
```

- **Preselected by one chain, per field** (D380): for the **coding
  agent**, the agent's suggestion (one that exists and may run on the tile:
  a start naming another is refused when it is filed) > this tile's
  remembered choice (`agentSessions.tiles`,
  [agents.md](/docs/protocol/agents.md)) > the person's preference > the
  workspace's default; for the **model**, the agent's suggestion — where
  it can be picked for the coding agent selected: named with it or with
  none, and in its list where xbind knows the list (`modelsKnown`) — >
  this tile's remembered model > the person's preference > the default;
  for the **mode**, this tile's remembered mode (of that coding agent) >
  the person's preference for that coding agent > the agent's suggestion >
  its work mode. The agent normally names none of them, and then the chain
  is the person's own. `from` says which (a suggestion that is the
  person's own coding agent or model too says theirs; one that is only the
  workspace's default says `agent`). The person's own coding agent and
  model stay in the lists, labelled theirs (a harness's `from`, a model's
  `from` — for a connector's model too), one pick away. A suggested model
  that can't be taken leaves the chain's result, and `modelNotTaken` says
  so in xbind's words ("Your agent suggested sonnet, which isn't offered
  for Codex here."; "Your agent suggested sonnet with Claude Code, not
  Codex." only where the person picked another coding agent): show it
  beside the model; a plan's line says it among its effects. Each harness
  of `choices` carries the model and the mode the chain preselects for it
  and where from (`model`, `modelFrom`, `mode`, `modeFrom`): a sheet selects
  them when the person switches to that harness — the suggestion follows
  the harness it was named with (every one, named with none), their own
  mode for their own coding agent. An xbind before them sends neither: such
  a sheet resets to the harness's default model and `defaultMode`.
- **A suggested coding agent never asks less than the person's own**
  (D380). Their own chain is what the start would open with had the agent
  named nothing: their coding agent in its mode. Where that mode asks
  (`asks`: the coding agent's ask or plan mode) and the mode the chain
  gives the suggested coding agent doesn't — its work mode, the suggested
  mode, the person's own preference for it — that coding agent's asking
  mode is preselected instead (`from.mode: "held"`); one with no mode that
  asks (Codex, OpenCode) keeps its mode. Either way `modeHeld` says it in
  xbind's words ("Your own choice asks before acting, so Gemini CLI opens
  in Ask before acting, not Auto edit, which acts without asking.";
  "Your own choice asks before acting; Codex has no mode that does, so it
  opens in Approve for me, which acts without asking."): show it beside
  the mode while that coding agent and mode are selected — held to asking
  (`from.mode: "held"`) as a neutral note in the place of `from`'s words,
  the safe outcome; one with no mode that asks as a warning — and a plan's
  line says it among its effects. The person's own pick on the sheet wins.
- **A start's model is a model id** (D380): 1–200 letters, digits and
  `. _ : / @ + ~ = , -` (`sdk/acp` `ValidConnectorModel`, the rule a
  CLI's configuration needs). A start — a single one, its dry run, its
  open, a resume, a plan's `agent.start` line — whose `model` or
  `options.model` is anything else is refused when it is filed (403
  `refusal: "model"`; a plan 400), in words that say what a model id is
  and never repeat what was sent. A stored choice of the person's (the
  tile's remembered model, their preference) that isn't one is never
  preselected, listed or said. **The default mode is the harness's work mode**
  (`defaultMode`, D251) — its ordinary mode for a task, which acts without
  asking: Claude Code `auto`, Codex `agent`, Gemini CLI `autoEdit`,
  OpenCode its own (no mode named). Never an `explicit` (bypass) one. The
  start is strict: it opens in its mode or not at all (the agent is
  switched before the brief goes; one that refuses the switch never gets
  it). The card states the mode as a fact (`asks`), with the ordinary
  Start; a plan's `agent.start` line is an ordinary line. OpenCode, whose
  modes ask or act by its own configuration, is an ordinary choice.
- **The agent's suggestion is a preselection**, of a mode too — except an
  `explicit` (bypass) mode, which is never preselected: the chain's next
  step is, and `modeNotTaken` names the suggestion for the person to pick,
  or not.
- **No path without the sheet starts a session in a mode that doesn't
  ask, or sends text to one**: a start without asking (the person's
  preference) starts unasked only in a mode that asks they named; any
  other is 403 `needs-approval` ("the sessions your person's agent starts
  act without asking, so every start is approved on the sheet"). **Nor on
  anything the agent suggested** (D380): a start that names a coding agent
  or a model other than the person's own chain gives (this tile's, their
  preference, the default), or any mode, is 403 `needs-approval` — filed,
  its sheet preselects the suggestion. (Before, one named where the person
  had nothing of their own started unasked on what it named.) A
  notification's Allow once never approves a start or a message. Every
  text the agent sends a session that acts without asking — whatever mode
  it was approved in — is a `message` request, approved once.
- **A sign-in is never suggested or picked here**: D230's unticked line
  (`signin`) stands, offered for the harness the person picks.
- `modelsKnown: false`: the harness's own models are only known once a
  session runs — the list is "its default" plus what xbind knows; say so.
- **The approve call carries the pick** (`harness`, `model`, `mode`,
  `remember`), validated as a by-hand start's: 400 for a field that isn't
  a start's (a resume picks its `mode` only — any of its harness's, a
  bypass one too: the person's own pick, on that approval), 409 for a pick that can't open
  ("this start can't open as you picked it: …"), nothing decided either
  way. `remember: true` keeps for the tile only what the person CHANGED on
  the sheet — not what was preselected from the agent's suggestion (a
  suggested model left as preselected is never kept, ticked or not, nor
  the model and mode a harness the person switched to came with — its
  `model` and `mode`, or its defaults — D380; a suggested coding agent
  left as preselected is never kept, as the tile's choice or the person's
  preference, nor a model or mode changed on it, which are kept only with
  their coding agent: a sheet doesn't offer Remember there):
  the coding agent, the model and the mode — any but a bypass one (D251).
  The store refuses a bypass mode, and a read ignores one found there
  (what an earlier xbind saved loads as it is, or is ignored, never an
  error: it never blocks a later write).
  The request records it
  as `chosen`, and the agent is told what ran (the session's row, its
  `request` notice). Changing the coding agent, model or mode is never an
  edit of the brief.
- **Continuing.** A start's body may name `continue: "<session id>"` — a
  live, idle session this agent started for the person on the same tile,
  nothing waiting in it. xbind offers it (`preview.session.continue`) to a
  client that shows it (`knows: ["continue"]` on the approve): approved,
  the start's first prompt goes to that session, on its own coding agent,
  model and mode; `continue: false`, or another harness picked, opens a new
  one as picked. A session that can't be continued by then is 409, nothing
  decided ("start a new session instead"). An older client's approve
  opens a new session, as before. Filing such a start judges it as the
  approval will: a follow-up on the session's live source, not as a new
  start on what the body suggests; a new session the person picks
  instead is judged in full when they approve it. A follow-up is judged where it goes: on
  that session's own coding agent and model (its taint, a connector model
  by its own id), as a message to it is — never on what a new start there
  would run on. **Continuing is one plain approval** (D251): no tick, for
  a session that carries the person's saved sign-in too (`continue.signIn:
  "saved"`, `signInId` — a fact the sheet shows, "uses your Claude Code
  sign-in", its label from the person's own list; they ticked it when the
  session started). It is
  held to the session shown: the approve's `seen` names its `harness`,
  `mode` and `signInId` as the sheet showed them, and another one now is
  409 `{changed: "session" | "signin", reload: true}`, nothing decided;
  the redeem checks the session still carries the sign-in shown. The
  session's own reach is a fact of it too, from xbind's record of the
  session when the start was filed: `net` (its network scope; `none`:
  its model only), `netLabel` (that scope's name) and `api` (it holds a
  tile-API token: it can call the tile APIs its tile is granted) — the
  sheet shows them in place of a new session's Network and Other tiles
  rows; absent from a request filed before (D253).
- **A plan's `agent.start` line runs as it was reviewed**: the open is the
  line's coding agent, model and mode, whatever the call's body named; to
  run others the agent asks for a single start's approval, where the
  person picks.

### A start on several tiles

One tile agent may work on several tiles at once
([agents.md](/docs/protocol/agents.md) §Sessions on several tiles): one
change that has to fit in all of them. Its start is an ordinary start whose
body names the tiles:

```jsonc
{"cwd": "apps/orders", "kind": "agent", "prompt": "…",
 "tiles": ["apps/orders", "apps/invoices", "apps/stock"], // all of them; cwd's belongs to it, named or not; at most 50
 "reasons": {"apps/invoices": "it reads the orders API"}} // why each is needed, a line, the agent's words
```

A reason is plain text of at most 300 characters: a line break, or any other
control or format character (a bidirectional override, a zero-width space), is
refused. An approval draws it as a quotation: xbind's own words of the tile
stand beside it.

- **Every rule is asked of each tile**, when it is filed, when its person
  allows it and when it opens: the person's terminal level, the
  conversation's scope, the tile's agent level, its orgs' rules for agents,
  coding agents and models, the conversation's taint, the limit on open
  sessions of each org that owns one. A tile that isn't there and one the
  person can't read are refused alike, and no refusal names one the
  conversation may not know of. A start on several tiles never goes unasked,
  whatever the person's preference; `{"brief": {"template": "update"}}` is
  one tile's (`400`).
- **What its approval shows**: the request's `tiles` (the first, where the
  session starts, then the others sorted) and `preview.session.tiles`, a row
  for each:
  `{tile, name, reason?, level, owner, others?: [id], trusted?, working?,
  first?, has?}`. `others`: who else can change its code, its owner first;
  `trusted`: the person trusts it all the same; `working`: how many agent
  sessions, anybody's, work there now. The coding agents, models and network
  it offers are those every tile allows. Such rows, and what may run on the
  tiles, are their orgs' data wherever they are said — `GET
  /delegate/start-defaults`, a dry run, a filed start, a plan's line — and
  taint the conversation that reads them with the orgs of each tile.
  `home.trust` and `signInTrust` are
  one question for all the tiles somebody else can change, each in the
  question's `tiles`: `home: "trust"` trusts each of them, `"fresh"` is
  the answer for each, and an approval that trusts says the bases of the
  questions its sheet showed (`seen.trust: [basis, …]`; `409 {changed:
  "trust"}` where one is another by now).
- **The ticks.** The person may leave some out: the approve carries `tiles`,
  the ones left ticked (absent: all); so does a Try again. The first can't be left out (`400`).
  A sheet draws the start again at each tick from `GET
  /delegate/requests/<id>?tiles=…`: who is asked about, what may run and
  which home it gets follow from the tiles left. What opens is a session on
  those, with xbind's one line after the brief that says which were left out
  (`preview.session.leftOut: {tiles, line}`); the request's `tiles` are then
  the ones it has. With one left it is an ordinary session. A tile left out
  has tainted the conversation all the same: a coding agent its org forbids
  can't take the brief on the others either (`409`).
- **`knows: ["tiles"]`** is said by a client that shows each tile with its
  tick. Without it the approve, the Try again and a plan's apply of such a
  start are `409 {error, review: true}`, nothing decided.
- **A follow-up.** `continue` names a session of the agent's on the same
  tiles, or on fewer of them: `preview.session.continue` then says the ones it
  has (`tiles`), the ones it would be given (`adds`) and its `home` (`own` or
  `fresh`: a sheet asks which home only where it is given a tile and is on the
  person's own); a row it has already is `has`, and stays. Given tiles, it is
  judged as a start on all of them, which is what it runs as from then: an
  added tile's org rule holds it before it is told anything. Approved, the
  session is restarted with them and handed the brief: the answer is the new
  session's row with `continued: true`, `was` (the id it replaces), and
  `resumed` — false where its home had to change (an added tile somebody else
  can change, not trusted): it then starts from the brief alone. A start on
  one tile never continues a session on several, nor one on several a session
  on one: what the preview then offers is a new session.
- **A resume** that names no tiles is on the ones that session had, those
  still there.
- **Its session is one session.** What the conversation may know of it and
  do with it — its row, events, log, diff, a message, a preset, its end, its
  transcript once it is past — it may only while it may know **every** tile
  of it; else the session is hidden as a tile outside the scope is, or left
  out and counted (`notListed`), and no answer names the tile that hides it.
  That holds for the ones its person started too. One that is shown taints
  the conversation with the orgs of all its tiles. Rows, a message's preview
  and the log's rows carry `tiles`.

**A refused ticket says what differed.** Beside `refusal: "ticket"` the
answer carries `reason` — `missing`, `pending`, `denied`, `used`,
`withdrawn`, `expired`, `voided`, `failed`, `bound` (the method, path,
type or body), `brief`, `tile`, `choice` (what the person picked can't open
now), `session` (a message's session isn't as approved) — and the error
says it in words: which part, since when, and what to do. Nothing is
spent by a refusal: a ticket is checked whole before it is used.

**A start that fails is classified by its cause.** One the agent got
wrong — not a tile agent's start, a saved sign-in named — is refused
before its ticket is spent (`reason: "bound"`), never `failed`. One that
fails for a reason that isn't the agent's — the coding agent or the
sandbox didn't start, xbind was busy — is `failed` on the request, for a
backend that filed it with `knows: ["retry"]`, answered `{refusal:
"start-failed", reason: "failed", retry, request, error, cause?}` (`cause:
"limit"` when a limit on the person's open sessions kept it from opening:
the agent ends its own finished sessions before its person tries again):
with `retry: true` the person's Try again (`…/retry`, the sheet again: the earlier
picks preselected, the sign-in unticked) makes it a ticket once more, and
the agent makes the same start when told; it files no new request. A
backend that didn't say it knows gets the open's answer as before, and
the request is used.

### Withdrawing and replacing

**An approval binds exact content, so nothing that waits is edited in
place** (D265). A person's agent that no longer wants what it filed
withdraws it (`DELETE /delegate/requests/<id>`, `DELETE
/delegate/changesets/<id>?open=1`); one that must change it — its person
asked for another brief, another body, a plan without a line — files a
new request or proposal that names the old one, `replaces: "<id>"`, and
xbind withdraws the old one **in the same step**, under the lock the
person's list is read under: no read ever shows both waiting.

- **Only the agent's own**: a request or proposal that agent (holder)
  filed for that person — another person's, another agent's, an undo set
  the person made, an admin's copy of someone's ask, or an id that never
  was is `404`, the same answer. The person's own session withdraws
  (dismisses) any of theirs.
- **Only what still waits**: a request pending, approved and not used, or
  a start that failed and may be tried again; a proposal nobody decided.
  Anything else is `409` with what became of it — `{error, id, state}` for
  a withdrawal, `{error, replaces: {id, state}}` for a replacement — and
  nothing is withdrawn or filed. `?open=1` holds a change set's withdrawal
  to that too: without it the agent's `DELETE` of a decided plan still
  cancels what of it waits (§Lines that wait).
- **Nothing carries over.** The new request is a new request: judged,
  described and shown as any other, its own id, its own 24 hours, a new
  decision. The old one is `withdrawn` (`replacedBy` names the new one);
  an approved, unused ticket of the old content ends with it (a call
  under it is `403 {refusal: "ticket", reason: "withdrawn"}`), and a
  standing approval given on it is untouched — that was the person's
  separate choice. A replacement at the pending cap (or the 10 open sets)
  fits: the old one makes room.
- **What the person is shown is xbind's**: the new one carries `replaces:
  {id, created, line}` — `line` xbind's sentence ("This replaces an
  earlier request from your agent, which is now withdrawn: nothing you
  allowed for that one carries over.", or of a proposal "This replaces an
  earlier proposal from your agent, which is now withdrawn."), never the
  agent's words.
- **A plan is replaced whole**: one review waits, the new plan's; an asked
  line of the old one is taken back from the admins as a withdrawal
  would. A dry run replaces nothing (`400`).
- **Told like a withdrawal**: a `delegate` event and a holder notice for
  each of the two ids — the old one's notification is taken back
  (`agent.clear`), the new one's sent after the grace — and the person's
  log has a row for the old one (`DELETE …/requests/<old>` or
  `…/changesets/<old>`, `under: "replaced"`) beside the new one's.
- **An older xbind** reads its bodies strictly: `replaces` is a `400`
  whose sentence lists the fields without it, and nothing is filed. A
  backend that meets one withdraws the old one first and then files the
  new — never both waiting, at the cost of one step.

### To be announced

**What the agent files in the middle of its turn is announced when the turn
ends** (D383). Until then the agent can still withdraw or replace it
(§Withdrawing and replacing), and xbin's chrome holds it (D381) — so the
notification on the person's phone, which offers Deny, Review… and Allow
once, waits too. xbind keeps no record of the agent's turns; its backend
runs them and says so:

- **The mark.** A filing — `POST /delegate/requests`, `POST
  /delegate/changesets`, `POST /delegate/plans` (not a dry run) — with
  `?announce=turn` is listed at once exactly as any other: the person's
  lists, the dock and its held approval, the counts, its row in the
  inbox. It carries `announceBy` (RFC 3339): when xbind announces it
  itself, 10 minutes after filing. Its notification is held. The mark is a
  delegate session's word about its own filing: it is ignored without an
  agent session; another value than `turn` is a `400`.
- **The announcement.** When the turn ends — finished, failed, cancelled,
  stopped, parked on its person — the backend sends the ids it filed with
  the mark that turn: `POST /delegate/announce {requests?, changesets?}`.
  Each notification then goes as it would have at filing: after the 3 s
  grace, and only if the thing still waits — withdrawn, replaced or
  decided meanwhile, there is nothing to announce (a replacement's
  survivor is announced, the replaced one never is). Every other rule of
  §Events and pushes holds: the person's settings and quiet hours, the
  budget, the actions.
- **Only the filing session.** An id is announced only by the holder that
  filed it, under the agent session (`X-XBin-Agent-Session`) it was filed
  under — the agent's own, as only it withdraws what it filed. Any other
  id — never filed, another person's, another agent's, another
  conversation's — comes back in `unknown`, one answer for all, and
  nothing is done. The announcement only brings a notification forward:
  it decides, withdraws and grants nothing, and changes nothing of who
  may approve.
- **xbind doesn't wait forever.** At `announceBy` xbind announces what
  nobody did — a backend that stopped without a word keeps an approval
  from the phone for 10 minutes at most — and at once when the person's
  agent is stopped (paused, held, switched off: its turn is over, and the
  gate refuses it the announcement). After xbind restarts, the first read
  of a held one — the person's list, the agent's poll of it — holds it
  again until `announceBy`, or announces it when that passed.
- **Compat.** A backend that sends no mark (every one before this): its
  filings are notified at filing, as before. A backend that sends the
  mark to an xbind before it: the query is not read — notified at filing
  — and the answer carries no `announceBy`, so the backend has nothing to
  announce (the route would answer `403` or `404` there). Never is a thing
  listed that can never be notified.

### Deny with words

**A person can tell their agent what to change** (D269). "Ask for
changes…" beside Deny — on the sheet, a pending row of Approvals, a plan's
or admin changes' review — opens one field, "What should change?", and
**Deny and tell my agent** (**Reject and tell my agent**) sends the
denial with the words: `POST …/requests/<id>/deny {note}`,
`…/changesets/<id>/reject {note}`.

- **The person's own, in their own session**: the agent and its page
  can't deny (403); the words are plain text, trimmed, at most 2000 bytes;
  a line break and a tab are kept, any other control character is a 400
  (an approval with a `note` is a 400 too: words go with a denial). A
  request from another person to an admin takes none (400): there is no
  agent of the admin's to tell.
- **Kept with the decision**: the request's `note` (a set's `note`), in
  the person's delegation data with the rest of the request, read by the
  person and by the agent that filed it (`GET …/requests/<id>`,
  `…/changesets/<id>`) — never by anyone else's. The person's log has
  the decision with `note: true` — that there were words, never what
  they said.
- **What the agent hears**: the workspace agent's backend reads the
  denial as any other and gives its model the words inside the request's
  workspace update, attributed: "denied by your person, who wrote, in
  xbin's approval: «…»" — their own words, as a message from them about
  that request; they approve nothing, and nothing is left to replace (the
  request is decided), so what the agent files next is a new request,
  approved like any other.
- **An older xbind** reads the body strictly: `note` is a 400 and nothing
  is decided. `GET /delegate/state`'s `takes` says `"deny-note"` where it
  is taken: an app newer than its xbind sends words only then.

## Standing approvals

```
GET    /delegate/approvals      the person, their agent's page, or their
                                 agent. {approvals: [{id, user, tile,
                                 scope, method?, path?, until?, created,
                                 via?, request?, server?}]} — server
                                 {server, name, host} for an outside MCP
                                 server's tool (tile ext:<id>@<hash>)
POST   /delegate/approvals      the person. {tile, grant: "hour" |
                                 "always", scope: "call", method, path} or
                                 {tile, grant, scope: "tile"} → the
                                 approval. scope is required (400). 404
                                 for a tile the person can't read; 409
                                 {refusal} while the agent is stopped
DELETE /delegate/approvals/<id> the person. 204; a write running under it
                                 is cut. 200 {voided: [request, …]} when
                                 it had allowed requests not used yet
                                 (below)
```

A standing approval has a **scope**:

- `call` — one call, again: that `method` on that `path` of the tile's API
  (`/api/<tile>/…`, no query), with any body and query. What "always" means
  unless the person chose wider.
- `tile` — every write to the tile's API: any method, any path. A separate,
  explicit choice; say what it is before the person makes it
  (`preview.standing.tile`).

An approval goes when its tile is deleted or the person can no longer read
it, and does not come back with the access. A session start and a tile
create are approved each time.

**A standing approval allows what it covers that waits.** When the person's
approval of a request records a standing approval (`grant: "hour" |
"always"` with `scope: "call"`, `"tile"` or `"tool"`), every other request
of theirs **from the same agent** still pending that the new approval
covers is allowed by it in the same step: each becomes an ordinary
once-ticket (`state: "approved"`, `grant: "once"`, 15 minutes, bound as
always) with **`under: "approval:<id>"`** — the agent redeems it as any
ticket, and reads that the standing approval allowed it, not the person's
click. "Covers" is the gate's own judgement of the same call made now — the
tile and, for `call`, the method and path; for `tool`, the tool with the
definition the request was asked with (`preview.pin`) — never wider, and
narrower where the sheet asks more than a plain Allow: only a tile call
(`kind: "call"`) or an MCP tool's call (`kind: "mcp"`, and only under a
`tool` approval, never from a conversation that asks each outside call:
`preview.each`); never a body nobody can read (`bodyBinary`: approving it
needs its own `unseen`); never another person's or another agent's. The
approve answer lists them as **`swept: [request, …]`** (oldest first); each
gets its `request` event, its log row (class `decision:covered`, `under`
the approval: "Your standing approval allowed a request that was waiting")
and its unused ticket's notification, as if allowed alone. A request filed
**after** a standing approval that covers it is filed allowed the same way
(its answer is the approved request, `under` set; nobody is asked) — the
approval, the sweep and the filing hold one lock per person, so none falls
between, and a client answering one of them in the same moment finds it
decided (`409`, first answer wins). An approval added from Preferences
(`POST /delegate/approvals`) allows nothing that waits: no agent made it.

A request asked in a conversation that read the web or an outside server
(`preview.readWeb`) is decided only where its sheet's banner shows: it is
swept only by a decision made on such a request (where that banner
showed), never by one on a plain request, and it is never filed allowed —
it waits for its sheet. A ticket an approval allowed never outlives the
approval (its `expires` is at most the approval's `until`), and **taking
the approval back takes back what it allowed that was not used yet**: the
same step voids each such ticket (`state: "expired"`, `voided: true`), the
revoke answers `200 {voided: […]}`, each gets its `request` event and a log
row (class `decision:voided`: "Taking an approval back cancelled a request
it had allowed"); one already redeemed is untouched. Dropping approvals
for any other reason (a tile gone, the agent stopped) voids theirs the
same way. An approval of the same thing given again replaces the old one
and **keeps its id**, so what the old one allowed is the new one's to
take back. Whatever the store could write, such a ticket is honoured only
while its approval stands: redeeming one (`under: "approval:<id>"`) reads
the approval again, and with it taken back, lapsed or unreadable the call
is refused (`reason: "voided"`, in words that name the standing approval)
and is asked as any request.

## Change sets

An agent never calls the admin API. For an admin who turned `adminChanges`
on, it **proposes** a batch; the person approves all, some or none; xbind
applies the approved operations in order, as that person, through the same
handlers as a click (the same checks, restarts, events and audit).

```
POST   /delegate/changesets     the person's agent only. {title, items:
                                 [{kind, args, why?}], replaces?} → the
                                 change set, proposed. ?announce=turn:
                                 its notification waits for the agent's
                                 turn to end (§To be announced). replaces: an open
                                 proposal of this agent's, withdrawn in
                                 the same step (§Withdrawing and
                                 replacing). Nothing is applied. 403 without
                                 the opt-in; 400 for an unknown kind or
                                 arguments — args read as a request's body
                                 is (each member its kind's, exactly so,
                                 once: D252); at most 20 items; 409 past
                                 10 open sets
GET    /delegate/changesets     the person, their agent's page, or their
                                 agent. {changesets}, oldest first (a set
                                 from another person — §Plans — only to
                                 the person's own session)
GET    /delegate/changesets/<id>
                                 the person, their agent's page, or their
                                 agent
DELETE /delegate/changesets/<id>[?open=1]
                                 the person, or their agent — only a set
                                 it proposed (404 for any other).
                                 withdraws a proposal; 409 {error, id,
                                 state} for a decided one. Without
                                 open=1, a decided plan with a line that
                                 waits has that taken back (§Lines that
                                 wait); with it, a decided set is left as
                                 it is
POST   /delegate/changesets/<id>/approve
                                 the person whose agent proposed it, in
                                 their own session, app or device. {items?:
                                 [n, …], password?, signin?: [n, …],
                                 trust?: [n, …], seen?: {"<n>":
                                 {signInId}}, knows?: [kind, …], picks?:
                                 {"<n>": {provider, pin}}, confirm?:
                                 {"<n>": "<tile>"}} (confirm: each chosen
                                 line that disables or deletes a tile, as
                                 its person confirmed it — §Lines that
                                 disable or delete a tile; picks: a
                                 plan's binding lines whose provider the
                                 person changed on the review, applied as
                                 picked — §The person's pick of a
                                 provider; signin:
                                 the agent.start lines whose saved sign-in
                                 goes in — §Starting a tile agent: each
                                 applied line that names one and says
                                 signInWithStart, unless started without;
                                 an older review's ticked "use my sign-in"
                                 lines — and trust those whose trust line
                                 was ticked with it; 409 {changed} when a
                                 trusted line's tile is no longer as shown
                                 — nothing applied; seen: per line in
                                 signin, the sign-in its review showed —
                                 409 {error, changed: "signin", reload},
                                 nothing applied, where the line names
                                 another, and with or without seen where
                                 the one a line in signin names was
                                 removed, expired or refused since; seen
                                 naming a line not in signin, or without
                                 its signInId, is 400;
                                 knows: the line kinds newer than the
                                 eight every client knows — access.set,
                                 builtin.update, tile.import,
                                 import.update, import.settings,
                                 import.attach, import.detach,
                                 tile.disable, tile.delete, screen.new,
                                 screen.layout, screen.set — that
                                 this client shows
                                 for what they are, and "notes" when it
                                 shows a line's notes: a chosen line of
                                 a kind not named, or one that carries
                                 notes without "notes", is 409 {error,
                                 kinds}, nothing applied) →
                                 the set with each
                                 item's result. items is required and
                                 not empty: no body, null and [] apply
                                 nothing (400; the set stays proposed).
                                 Where the workspace's planPassword is on
                                 an admin's line, another person's request
                                 and a tile's disabling or deletion need a
                                 sign-in under 10 minutes old, or the
                                 password in the body: 403 {error,
                                 stepUp: "password" | "signin"} otherwise,
                                 as for adding a device. 409
                                 {refusal} while the agent is stopped
                                 (§The switches); nothing is applied
POST   /delegate/changesets/<id>/reject
                                 the person. {via?: "notification",
                                 note?} → the set (via: rejected from a
                                 notification's action — the log says so;
                                 note: "Reject and tell my agent", as a
                                 request's deny, kept as the set's note —
                                 400 on another person's request to an
                                 admin, §Deny with words)
POST   /delegate/changesets/<id>/undo
                                 the person. → a new change set that
                                 undoes the applied items of this one that
                                 can be undone, to approve like any other.
                                 409 when none can
```

Kinds — a closed list; there is no kind that names a route:

| `kind` | `args` | Applies as |
|---|---|---|
| `grant.add`, `grant.revoke` | `{from, target, role}` | `POST` / `DELETE /grants` |
| `binding.set` | `{component, slot, provider \| providers, host?, zone?, listen?, add?}` | `POST /bindings` |
| `binding.remove` | `{component, slot, provider?, host?, zone?, listen?}` | `DELETE /bindings` |
| `org.share` | `{org, tile, level}` (`""` stops sharing) | `PUT /access` |
| `limits.set` | `{tile, kind, value}` — a raise | `POST /limits` |
| `access.set` | `{tile, user, level}` — a person's own level on one tile: `user` their account id or display name, `level` `none` \| `read` \| `write` \| `terminal`, or `""` to remove their own entry (§A person's access) | `PUT /access {kind: "user"}` |
| `builtin.update` | `{id}` — a builtin with an update (`GET /delegate/updates`' `id`: `tile:<name>`, `scaffold:<path>`, or the bare name), and nothing else (§A builtin's update) | `POST /builtins/update {id, mode: "safe"}` |
| `import.update` | `{tile, to?}` — an imported tile; `to` a tag or 7–40 hex digits of a commit it has seen or ran before, absent the newest it has seen (§An imported tile's lines) | `POST /imports/update {tile, to, expect}` |
| `import.settings` | `{tile, mode?, wait?, follow?, hold?}` — `mode` `auto` \| `notify` \| `""` (the workspace's default), `wait` a duration `0s`…`720h` or `""`, `follow` `{kind: "branch", name}` \| `{kind: "tags", name?}` (`name` the tags' prefix: `calendar-` for `calendar-v1.2.0`) \| `{kind: "pin", name}`, `hold` `true` \| `false` (§An imported tile's lines) | `POST /imports/settings {tile, policy?, follow?, hold?}` |
| `import.attach` | `{tile, source, follow?}` — a tile that exists, not imported, follows a repository from now on; `source` and `follow` as `tile.import`'s (§An imported tile's lines) | `POST /imports/attach`: its dry run, then the act with `commit`, `expect` and `seq` |
| `import.detach` | `{tile}` — an imported tile stops following its repository (§An imported tile's lines) | `POST /imports/detach {tile}` |

What a kind can't express — refused as no change at all (`400` at the
proposal, and again if it became true by the time the set is applied):

- an operation **on a workspace agent**: a grant from it or on it (its
  code too), a binding of it or to it, a share of it, its limits;
- a grant or revoke whose target is `xbin`, `xbin:*`, `cap:*`, `gpu:*`,
  the bare `code`, `net:*` or a pattern — those are given and taken away on
  the Grants page;
- a binding of an `@` pseudo-slot (`@archive`) or of the workspace default
  (`*`), a binding to the host's network (`host`, or a network set that
  says host), and `provider` together with `providers`;
- a share of a tile that itself holds `xbin`, `cap:*`, `gpu:*` or `code`,
  and a person's access above `none` to one;
- a person's access to a tile an earlier line of the same plan creates
  (it is set on a tile that exists: it never waits).

A change set:

```
{id, user, agent?, title, undoOf?,
 state: "proposed" | "applying" | "applied" | "partial" | "rejected" | "expired" | "withdrawn",
 created, decided?, expires, withdrawnBy?, replaces?: {id, created, line}, replacedBy?,
 items: [{n, kind, args, why?, line, before?, after?, effects?, warnings?,
          notes?, blocked?, power?, inverse?, result?, error?}]}
```

- `line`, `before`, `after`, `effects` and `warnings` are **xbind's**: the
  sentence is written from the kind and its arguments, the state read by
  running the handler's own checks without writing. `why` is the agent's
  text. A binding's `line` states its `host`, `zone` and `listen`, and its
  `warnings` say what the routes it adds open: `PUBLIC: …` for a hostname
  or zone (with the endpoint's paths), `OPEN PORT: …` for a listen
  address, `EGRESS: …` for what a network slot will reach. Show warnings
  as prominently as the line.
- `notes` (D294) are xbind's too, in a warning's form (`TAG: text`) — an
  import line's `CODE: …`: show them on the line, where a warning goes,
  as a note. **A warning starts its line unticked; a note doesn't.** A
  client applies a chosen line that carries notes only when its approve
  says `knows: ["notes", …]` (the review of 2026-12-07): one that knows
  the kinds and not the notes would show it ticked with no sentence at
  all, so its Apply is 409 and nothing is applied. A client that knows
  neither (an older one) shows the line as a kind it doesn't know, and
  never applies it.
- `blocked` is the handler's refusal: that item can't be applied.
- At approve, each chosen item is checked again. `result`: `applied`;
  `failed` (`error`: the handler's words); `stale` — the state, or
  xbind's line, effects, warnings or notes for it, changed since the proposal:
  nothing applied; `skipped` — an earlier item failed;
  `rejected` — the person left it out; `blocked`.
- The set is not atomic: what was applied stays. `applied` when every
  chosen item applied, else `partial`.
- A proposal expires after 7 days. A person keeps at most 10 waiting and
  50 decided sets (the oldest go), a decided one for 30 days; an operation
  carries at most 4 KiB of arguments and a set 256 KiB (`413`).
- Every name an operation carries (`from`, `target`, `role`, `component`,
  `slot`, `provider`, `host`, `zone`, `listen`, `org`, `tile`, `level`,
  `kind`, `source`, `name`, `to`, `mode`, `wait`, a `follow`'s `kind` and
  `name`) is at most 200 bytes of letters, digits and `._~:@#/*+=,[]-`
  (`400` otherwise): they are written into xbind's line.

### A person's access

`access.set {tile, user, level}` applies as the tile's access dialog's own
call — `PUT /access {tile, kind: "user", id, level}`, its handler and its
check of who manages the tile's access (its owner, the owning org's
admins, a workspace admin) — as the approving person, with their rights
read again when they apply it (D246). It sets the person's own exact
entry, which is authoritative on that tile (`none` excludes them whatever
their orgs give; `""` removes the entry). Its line is xbind's, with the
person's **effective** level before and after and where each comes from,
as the tile's Access page explains it: `dave — “Dave Smith”: none
(excluded) → read through org eng on apps/invoices`. The id comes first
and apart — the id is what xbind enforces —, the display name after it,
quoted, white space made one space, a control or bidi character shown
escaped (`\u202e`): a name can't pass for another account's id.

- **Whose account.** `user` is an account id or a display name. It is
  resolved only for a person who already sees the workspace's accounts —
  a workspace admin or an org admin (`GET /users`, `/users-directory`):
  the exact id, else the one account whose display name equals it
  (case and the space around it aside); none or several is a blocked line
  ("name the person by their account id"). For anyone else nothing is
  looked up: the name is used as an id, as typed, and the line says so —
  an admin's review resolves it, or the by-hand route's own answer at
  Apply ("no such user") does.
- **Personal** exactly when the person is the tile's owner, about someone
  else: the by-hand rule with no admin right. An org admin of the owning
  org and a workspace admin apply it with an admin's right — an admin's
  line; anyone else gets "needs an admin" and Ask an admin.
- **Judged on the effective level**: whether it is a raise, and what is
  warned, follow the level before and after — removing an exclusion
  (`""` over `none`) under an org that gives terminal is a raise to
  terminal. For an account nothing was resolved for, removing its entry
  counts as a raise (`ENTRY REMOVED: …`, its result unknown).
- **Warned**, so it starts unticked — a personal line too: write or
  terminal reached (`WRITE: …`, `TERMINAL: …` — a tile's writers change
  its code and that of the tiles nested in it: a terminal on it binds its
  whole directory read-write, with every tile in there but those that were
  set apart, by an owner of their own or `none` for this person, which are
  counted here too: that can change), a tile its code calls
  that holds power (`REACHES POWER: …` — the callee's API mediates it),
  a system component (`SYSTEM COMPONENT: …`) and the person's own level
  (`YOUR OWN ACCESS: …`). A line that reaches write lists what the level
  brings: the tiles inside it by name (five, and how many more), the caps
  below power its tiles hold (`cap:open-links`), the tiles its code calls
  or reads through grants, bindings and people's personal binds — named,
  with what each holds, where the person may read them; counted
  otherwise —, the networks its tiles are bound to, the LLM connector,
  the tiles with vault secrets.
- **The power rule** — a change that would let someone run or change
  code that holds power is an admin's, by hand: a raise to write or
  terminal is **blocked** (`power: true`, "xbin refuses this one: …")
  when power is held by the tile itself, a tile nested in it, a tile it
  lies in, or a tile that builds or loads its code — its backend's build
  takes a module of the tile's subtree (a `deps` entry, a `replace`, a
  `v0.0.0` or dotless require; transitively, as the build's own `go.work`
  has it), its manifest's `deps` reach the subtree (transitively), or its
  pages' import map points into it. A `code:` grant is read-only and ties
  nothing; a tile its code merely calls is warned (above). Power is the
  admin API (`xbin`, `xbin:*`), a device (`gpu:*`), all source (`code`),
  the host's network, and these caps — the list is explicit, and a cap
  it doesn't name counts as power:

  | cap | | why |
  |---|---|---|
  | `cap:net-admin` | power | a network provider: its dataplane carries other tiles' traffic |
  | `cap:containers` | power | user-namespace capabilities and a minimal seccomp floor face the host's kernel |
  | `cap:sandboxes` | power | its backend drives xbind's sandboxes on this host |
  | `cap:open-links` | listed only | its pages may open windows that leave their sandbox |

  `org.share` takes the same rule for a share it raises (any level);
  lowering or removing a share is a line like any other. A read raise, a
  lowering and an exclusion are never blocked by it. The rule is asked
  only once the person is known to manage the tile's access (anyone else
  reads the 403 line, the same whatever the tile holds); the holders are
  named in xbin's review to a workspace admin and, to anyone else, where
  they see the holder's grants (`GET /grants`' rows), counted otherwise.
  More than 64 tiles holding power, whose builds the rule would ask, is
  blocked (fail closed); the subtree and the other walks are linear and
  unbounded.
- **Whose level**: one's own level — by id, or
  by one's own display name — is **blocked** for anyone but a workspace
  admin (not "needs an admin": it is never asked of one), and an admin's
  line for them; a line an admin applies for someone else that turns out
  to be that person's own (a name only the admin's review resolves) is
  blocked there too. Ids are compared as the store keys them (case and
  the space around them aside), never by Unicode case folding.
- **Ask an admin is no oracle**: a name the admin's review can't resolve
  (no account, or several), a line the power rule blocks for the admin
  (they read "xbin refuses this one: …": not applicable, never tickable),
  or a line the store refuses comes back to the asker as a line the admin
  left out (`rejected`) — the same as one they chose not to apply; the
  ask itself succeeds either way.
- **Held to the conversation** as a plan's lines are (§Plans: the tile
  readable, in scope, not `"off"`, its orgs letting the agent in) — in
  `admin_propose` sets too.
- **What the agent reads**, whoever the person is (an admin who lets it
  read admin state too): `n`, `kind`, `args`, `why`, the flags, `needs`,
  `result`, and a line written from its arguments ("Set the access of
  “Dave” on apps/invoices to read") — never xbind's line, the account,
  the level before or after, the effects, the warnings, `basis`,
  `inverse` or `error`; a blocked line the one fixed sentence — and one
  the power rule blocks, of either kind, "this change needs an admin to
  make it by hand: the tile, or code tied to it, holds workspace powers"
  (`power: true`), naming nothing, dry run included; a line about a tile
  outside the conversation's scope reads as that first. An admin who
  lets their agent read admin state reads an `org.share` line's refusal
  as xbin's review says it to them, as `GET /grants` would.

`POST /delegate/accounts/lookup {name}` answers the agent whether an
account of that name exists, and nothing else, so a line can name the
right person:

- only for a person who sees accounts (above): `{name, exists: true, id,
  displayName}`, `{name, exists: false}`, or — two or more by display
  name — `{name, exists: true, ambiguous: true}`, never the list;
- for anyone else `{name, unseen: true, why}`, the same for every name;
- an act: counted in the 30 a minute, a row of the person's log (the
  path, never the name), and 10 at once a conversation, one more every
  6 s (`429` + `Retry-After`).

### A builtin's update

`builtin.update {id}` applies as the by-hand route's own call — `POST
/builtins/update {id, mode: "safe", pin}`, its handler and its
`xbin:writer` gate — as the approving person, with their rights read
again when they apply it (D248). Mode `safe` never loses a local edit: it
merges when every file merges cleanly (a file only upstream changed is
taken, one only changed here is kept — a file deleted here stays deleted
— one both changed is merged line by line), and where anything conflicts
— a merge with markers, upstream removing a file edited here, upstream
changing a file deleted here, a file no update reads (a link, a FIFO, a
file in a nested tile) — it writes nothing and files the update as a
change proposal on the tile, as mode `pr` does. An adopted copy (no
record of what was installed) is always a proposal; a missing essential
page is installed where nothing is. The `pin` is the line as it was
shown: the handler checks it again under its lock, so a line that turned
stale between Apply's check and the write writes nothing (409); a file
changed while the update is written stops it there, naming what was
written before (409) — the next read lists what is left; another update
being written for more than 30 s answers 503.

- **What the agent chooses is which builtin** — never the content, which
  is the binary's embedded copy. The kind takes `{id}` and refuses any
  other key (400); an id that is no builtin, and a system component's
  path ("it is updated with xbin itself"), are no line at all (400).
- **Always an admin's line**, never personal: for a workspace admin it
  starts unticked and applies on their tick; for
  anyone else — an org admin too — it is `needsAdmin`, with Ask an admin.
  It never waits and is never deferred. Like every line it is no request,
  so no standing approval or ticket covers it, and the agent's own `POST
  /builtins/update` stays refused (`never`). A client applies it only
  when its approve names `builtin.update` in `knows`.
- **xbind's line** says the builtin, its path, the versions, how many
  files change and the dry run's verdict: "… — your local changes are
  kept" (or "no file here was edited"), "… — conflicts with changes made
  here, so nothing is written: it is filed as a proposal on <tile>, which
  the tile's coding agent applies there", "Install … which this workspace
  predates". The effects name the files and what follows: the backend
  rebuilds; a file deleted here stays deleted; or the proposal — the
  tile's coding agent applies it in the tile, its changes show in the
  tile's Agent tab and history, and the proposal's merged close records
  only the files that then hold the update (it stays offered for the
  rest). No review is promised that nothing enforces. A
  scaffold page (the shell, a console, a page every workspace has) is
  warned — `SCAFFOLD: …` — so it starts unticked. A pinned builtin, one
  with no update, one not installed, a missing page's path that holds
  something: blocked, with the builtin's own reason. The line is pinned to
  the installed files and the embedded copy: a file edited before Apply
  makes it `stale`, and `safe` decides again as it runs.
- **Held to the conversation** as a plan's lines are (the tile readable,
  in scope, not `"off"`, its orgs letting the agent in) — in
  `admin_propose` sets too. The consoles' level is `off`: refused; an
  admin updates them by hand. A line the conversation may not touch stays
  blocked for every person — a workspace admin, an org admin, anyone —
  and shows only its argument ("Update the builtin tile:gw"), nothing of
  the builtin's state; so does the line of a person who needs an admin
  for it.
- **Applied**, its `out` is `{update: "updated" | "installed" |
  "proposed", files, tile, proposal?}`.
- **What the agent reads**, whoever the person is: `n`, `kind`, `args`,
  `why`, the flags, `needs`, `result`, `out`, and a line written from its
  argument ("Update the builtin tile:llm-gw"); when it is blocked or
  failed, the builtin's own reason (pinned, no update, not installed),
  else one fixed sentence. Never xbind's line, the effects, the warnings,
  `basis`, `pin` or `before`/`after`.

### An imported tile's lines

An imported tile's code comes from a git repository, or a folder of one,
and xbind keeps it up to date.
A person's agent proposes importing one, installing one of its versions,
changing how it is updated, making a tile that exists follow a repository
or stopping it, as lines its person approves (D291):

| `kind` | `args` | Applies as |
|---|---|---|
| `tile.import` (a plan's line only) | `{source, name?, owner?, follow?}` — `source` as a person types it (`github.com/acme/tiles/calendar`, `…@v1.2.0`, `…@latest`, an `https://`, `ssh://` or `git@` address, a GitHub or GitLab page's address); `name` the new tile's path, or a bare name for one under `apps/` (absent: `apps/` and the source's last segment); `owner` as `tile.create`'s; `follow` as `import.settings`' — or an `@ref` in the source, not both | `POST /imports {source, path, owner, follow?}` |
| `import.update` | as above | `POST /imports/update` |
| `import.settings` | as above | `POST /imports/settings` |
| `import.attach` | as above | `POST /imports/attach` (dry run, then the act) |
| `import.detach` | as above | `POST /imports/detach` |

Two rules shape them:

- **xbind writes every line without dialing.** The line is made from the
  kind, its arguments and xbind's own records of the tile — what it runs,
  the versions its checks have seen, the versions it ran — never by asking
  a repository. xbind reaches a git host for a person only: in their own
  session, or applying a line they approved, as them, through the route
  they would use by hand. The agent looks at repositories only through
  the web read (§Web and MCP).
- **An import is outside code the agent chose.** A `tile.import` line,
  and an `import.attach` one, always says so in a note — `CODE: it runs
  that repository's code, and its later versions as they are published`
  (a pinned one: `CODE: it runs that repository's code`) — shown on the
  line. It starts ticked like any line (D294; the owner: "preselect, one
  click is sacred"): the person's Apply is the import, and they can
  untick it. (Until D294 it was a warning, which unticked it on every
  review.) A `tile.import` line is personal or an admin's
  by the person's own creation rule, as a `tile.create` line is. The
  agent's own credential creates and changes no import: every route that
  does (`POST /imports`, `…/update`, `…/settings`, `…/fetch`, `…/detach`,
  `…/attach`) is never delegated, and `GET /imports/resolve`, which dials
  out, is refused to it.

The lines:

- `tile.import`: "Import the tile apps/calendar from
  github.com/acme/tiles/calendar — it follows the repository's version
  tags, or its default branch when it has none" (no `@ref`: which of the
  two is known only by asking the repository, which xbind does when the
  line is applied); with `@main` "— it follows branch main", with
  `@latest` "— it follows version tags", with `@calendar-v*` "— it
  follows version tags like calendar-v1.2.3", with a tag "— it is pinned
  to v1.2.0 and never updates", with a commit "— it is pinned to commit
  3f2a1c9 and never updates". **What the line shows is what the call
  sends:** both come from one reading of the source (gitsrc's), and the
  call carries the canonical spec and the follow, never the agent's text.
  The line names the host first and in full: an `https` source as its
  canonical spec (`github.com/acme/tiles/calendar`), any other as host,
  path (after `:` for git's `user@host:path` form, whose path may be
  absolute) and `//folder` with how git reaches it after —
  `evil.example:acme/x (over ssh, as user github.com)`, `127.0.0.1:8080/
  acme/tiles.git//calendar (over http)` — so an ssh user is never read as
  the host. A source that still holds an `@` after the reading (a second
  ref, `…@main@x`; a name inside the path) is blocked. Where only the host
  can tell where the repository ends (more path than owner/repo on an
  unknown host, no `.git` or `//`), the line shows the whole path and its
  effects say that xbin asks that host where the repository is when the
  line is applied — and that the host may hand it to another address, and
  then nothing is made: the person imports it from Create a new tile,
  Import from git, where they see where it comes from. **Applied exact**
  (`POST /imports {…, exact: true}`, and `/imports/attach`'s dry run and
  act alike for an `import.attach` line): the look-up must end on the
  repository the line showed — a repository that moved since (a
  redirect), or a host's go-import page naming a repository on another
  host, fails the line (409 `elsewhere`, nothing made) with a sentence
  that sends the person to that dialog. A browser address's ref is its first segment after `tree/`. A version-tag-shaped ref (`v1.2.0`, `calendar-v1.2.0`) or
  7–40 hex digits reads as a pin, any other name as a branch: the call
  names the follow, and the route refuses one the repository doesn't
  bear out (a branch that is a tag there), rather than follow something
  else than the line said. Before
  "nothing at apps/calendar", after "a new tile, yours". Its effects say
  that xbind fetches it when the line is applied and makes nothing if it
  can't be reached or holds no tile, that what its code asks for waits for
  approvals of its own, and how it will be updated (the workspace's
  default). A source the reading refuses (a local path, `file://`, an
  `ext::` transport, an address with a password in it, a folder with
  `..`) blocks the line with its sentence, and the line says nothing of
  what was typed. **It stands alone in its plan**: a later line that names
  its tile, or a path under it, is refused at the proposal (400, "import
  it first; plan the rest once it is there") — what the tile is, its
  manifest and slots, is known only once xbind has fetched it. Applied,
  its `out` is `{path, pendingGrants?: [{from, target, role}]}`, and the
  new tile opens on the person's screen as a created one does.
- `import.update`: "Update apps/calendar to v1.3.0" (a version is its tag,
  else its 7-digit commit), before "runs v1.2.0", after "runs v1.3.0"; a
  version it ran before: "Roll apps/calendar back to 3f2a1c9 and hold
  updates there". The call names the exact commit and the one `main` runs
  now (`expect`), so the line is applied as shown or not at all: a newer
  version seen, or `main` moved, before Apply makes it `stale`. A version
  xbind held for a person carries `REVIEW: …` with why — a warning: that
  line starts unticked. Blocked, with the
  import's own reason: not an imported tile; pinned; nothing newer; a
  version xbind doesn't know; the one it runs. Applied, `out` is `{tile,
  deploy, version, held?}`.
- `import.settings`: the tile, then one phrase per change — "apps/calendar:
  tell me about updates instead of installing them; install updates one
  day after they are first seen", "…: hold updates", "…: resume updates",
  "…: follow version tags instead of branch main". Following something it
  doesn't run now carries a note (`CODE: …`; the line starts ticked). So
  does a change that lets an update install at once — resuming held updates,
  `notify` becoming `auto`, a shorter wait, while updates install by
  themselves after it and xbin has seen a newer version: `CODE: v1.3.0,
  the newest version xbin has seen of it, may install as soon as this is
  applied`. A change that can't install anything (to `notify`, a hold, a
  longer wait) carries none. Blocked:
  nothing changes; a resume of updates that aren't held; a hold of held
  ones. Applied, `out` is `{tile}`.
- `import.attach`: "apps/crm follows github.com/acme/mono/tiles/crm from
  now on: main runs that repository's code, and updates with it" (pinned:
  "…, pinned to v1.2.0"), noted `CODE:` (ticked, D294), before "runs its own code",
  after "runs github.com/acme/mono/tiles/crm's code: follows …". Its
  effects say that the version is fetched and deployed to `main` when the
  line is applied — a deploy that doesn't go through leaves the tile as it
  was — that the tile's path, data, grants, bindings, other deployments
  and files stay, and that `main` then changes only by an update. Written
  without fetching anything, the line can't say whether the repository's
  version is what `main` runs now (the tile window's dry run does).
  **Applied as two calls, both as the approver**: `POST /imports/attach`'s
  dry run, then the act naming the commit, `checkpoint` and `seq` it
  answered (`commit`, `expect`, `seq`) — what a protected `main` requires,
  and on any tile what keeps a repository that moved in between from
  putting anything else on `main` (the act is refused, 409 `moved`, and
  nothing changes). Blocked: a tile that follows a repository already
  ("…: an import.settings line changes what it follows"), one that can't
  (its primary isn't `main`, workspace chrome, …), a tile the same plan
  makes. Applied, `out` is `{tile, deploy}` (`deploy` 0: `main` ran that
  version already).
- `import.detach`: "apps/wiki stops following github.com/acme/wiki; it
  keeps running v2.0.0", before "follows github.com/acme/wiki, runs
  v2.0.0", after "an ordinary tile, runs v2.0.0"; no warning (no code
  comes in). Its effects say that nothing updates it any more, that a
  folder that was never filled is filled with that version's files first
  (the route answers 409 `not-empty` if somebody put files there), and
  how to make it a plain tile again. Applied, `out` is `{tile}`.
- **A tile manager's.** An update, a settings change, an attach and a
  detach are personal lines
  for a person who manages the tile (its owner, an admin — the tile's
  managers by hand); anyone else reads the line and "needs an admin", with
  Ask an admin. Judged again as the approver at Apply, as every line is.
- **Held to the conversation** as a plan's lines are — the tile readable,
  in scope, not `"off"`, its orgs letting the agent in — in `admin_propose`
  sets too; a new tile, to the conversation's scope.
- **What the agent reads** of a line it could not apply — an admin's, one
  that needs an admin, a blocked or a failed one — whoever the person is:
  `n`, `kind`, `args`, `why`, the flags, `needs`, `result`, `out`, a line
  written from its arguments ("Import a tile from github.com/acme/tiles",
  "Update the imported tile apps/calendar", "Change how apps/calendar is
  updated", "Make apps/crm follow github.com/acme/mono/tiles/crm", "Make
  apps/wiki stop following its repository") and the import's own
  refusals; anything else one fixed
  sentence — never xbind's line, the effects, the warnings, the notes or
  a route's error, which may carry the repository's or a build's words. Of a line it
  could apply, xbind's line.
- A client applies them only when its approve names them in `knows`.

### Plans

Multi-step work is **one** change set. A person's agent proposes the whole
of it — create these tiles, bind these slots, start this tile agent — and
the person reviews it once.

```
POST   /delegate/plans          the person's agent only, under its agent
                                 session. {title, items: [{kind, args,
                                 why?}], dryRun?, replaces?} → a change
                                 set with plan: true.
                                 Any person's agent: no opt-in to propose.
                                 With dryRun: true the plan is described
                                 and not proposed: the same set as the
                                 agent would read it — each line in
                                 xbind's words, `blocked` on a line it
                                 can't apply — with no id and dryRun:
                                 true; nothing is kept and nobody is told.
                                 replaces: an open proposal of this
                                 agent's — a plan's change is a new plan,
                                 replacing the old one whole, in the same
                                 step (§Withdrawing and replacing); never
                                 with dryRun (400). ?announce=turn: its
                                 notification waits for the agent's turn
                                 to end (§To be announced).
                                 A dry run is an act of the rate limit
                                 like the proposal, has the same cap on
                                 lines, and a conversation may make 10 at
                                 once, one more every 6 s: 429 +
                                 Retry-After past that. (An xbind from
                                 before dry runs answers the field with
                                 its 400 "need {title, items: …}".)
                                 Its agent.start lines are judged against
                                 the limits on open sessions as a single
                                 start's dry run judges one (§Sessions
                                 the agent can see and end), each with the
                                 sessions the start lines before it would
                                 open (D329): a dry run says it with
                                 refusal (the words), refusalCode "limit"
                                 and limitLines; a proposal is refused,
                                 409 {error, refusal: "limit", lines} —
                                 nothing is proposed. A start line that
                                 still meets a limit at Apply fails with
                                 cause "limit" on the line (the open's
                                 409, D320).
POST   /delegate/accounts/lookup
                                 the person's agent, under its session.
                                 {name} → {name, exists?, id?,
                                 displayName?, ambiguous?, unseen?, why?}
                                 (§A person's access)
POST   /delegate/changesets/<id>/ask
                                 the person, in their own session.
                                 {items?: [n, …]} → their set, the lines
                                 that need an admin marked "asked";
                                 {retract: true} takes the request back
GET    /delegate/changesets/<id>/choices?n=<n>
                                 the person, in their own session — never
                                 their agent, its conversation or its page
                                 (403). → {n, proposed, choices:
                                 [{provider, line, admin?, needsAdmin?,
                                 waits?, blocked?}], more?}: the tiles line
                                 n's slot could be bound to instead (§The
                                 person's pick of a provider)
POST   /delegate/changesets/<id>/describe
                                 the person, in their own session (403
                                 otherwise). {n, provider} → {n, provider,
                                 item, pin}: line n as xbind would
                                 describe it with that provider; nothing
                                 is stored
```

A plan may hold the kinds above and five more:

| `kind` | `args` | Applies as |
|---|---|---|
| `tile.create` | `{template, path, owner?}` — `owner` absent: the person's (an admin's too); or `"org:<id>"` | `POST /templates/new` |
| `tile.import` | `{source, name?, owner?, follow?}` — a tile from a git repository; no later line names it (§An imported tile's lines) | `POST /imports` |
| `tile.disable` | `{tile}` — switch a tile off, as the person (§Lines that disable or delete a tile) | `POST /lifecycle {component, state: "disabled"}` |
| `tile.delete` | `{tile}` — delete a tile, as the person: held 7 days, then wiped; there is no field for a wipe (§Lines that disable or delete a tile) | `POST /tiles/delete {tile, confirm}` |
| `agent.start` | `{tile, brief, harness?, model?, mode?, tiles?, reasons?}` — `tiles` and `reasons` as a single start's body (§A start on several tiles): the line says how many and which, its `start` a row for each, and a tile an earlier line makes may be among them (`new`); a review ticks the line, not its tiles. The brief is the session's first prompt, sent exactly as written; or `{"template": "update"}`, xbind's update brief for the tile, which xbind writes (§Updates) — the review labels it xbin's, and any text the agent's | `POST /term/sessions`, as the conversation that proposed the plan |

and its items carry, beside a change set's:

```
{…, beforeText?, afterText?, admin?, needsAdmin?, needs?: [n, …],
 deferred?, start?, out?, undoByHand?, of?, pickable?, picked?, proposed?}
```

- **A later line may name a tile an earlier `tile.create` line makes.** It
  is described from the template's manifest — its slots, what it provides
  — with the earlier creations taken as made (`deferred: true`, `needs`:
  those lines), and judged by the handler's own check when it is applied,
  after the tile exists; it is `stale` if xbind's sentence then differs or
  a warning appears that was not shown. On a tile that is still to be
  made a plan binds http slots (to tiles and to `xbin:llm`) — one its
  template declares, or one its tile agent is still to declare (§Lines
  that wait) — and starts a tile agent; anything else waits until the tile
  exists (`400`). Lines
  apply in order, a line only with the lines it `needs` (`400`
  otherwise), and a failure skips the rest.
- **`admin`** — applying the line takes an admin's rights. A line without
  it is one the person could do with their own hands and no admin: a
  creation their own rule allows, a binding between tiles they own
  (never `xbin:llm` or a named set), a tile agent's start. An approval
  whose chosen lines are all personal never asks for the password. One that
  holds an `admin` line does where the workspace's `planPassword` is on
  (`PUT /delegate/workspace`; off by itself), and needs nothing else: an admin who
  leaves that line ticked and applies it has consented to that line of
  that plan. On xbin's review an admin's `binding.set` or `binding.remove`
  without a warning starts ticked, like any line (D279: one review, one
  click); every other admin line — a grant, an org's share, a limit, a
  person's access, a builtin's update — and every warned line starts
  unticked. The standing opt-in
  (`adminChanges`) is not asked for and not turned on — it remains what
  lets an agent read admin state and propose through `POST
  /delegate/changesets`; without it the agent proposed the line blind and
  reads of it only its result (below).
  A personal line is applied only while it still is one.
- **`needsAdmin`** — an `admin` line of a person who is no admin. It
  carries xbind's `line` and nothing of the state behind it, and can't be
  chosen (`400`). `…/ask` sends such lines, once the lines they need are
  applied, to every workspace admin as a change set `from` that person
  (`askOf`, `askId`; each item's `of` is its number in the asker's set),
  described as that admin would apply it. An admin applies it or rejects it; the first to decide ends the others' copies (`withdrawn`,
  `decidedBy`) and the results come back to the asker's lines. Only the
  admin's own session reads a set that is `from` someone. At most 3 of a
  person's requests wait. The asker takes a request back with `…/ask
  {retract: true}` — or by rejecting or withdrawing the set while it is
  still proposed: the admins' copies end (`withdrawn`, `decidedBy` the
  asker) and the asked lines read `rejected`. A plan that was applied in
  part and still has a line with the admins is taken back the same way —
  `…/reject`, the agent's `DELETE` and `…/undo` on it end the admins'
  copies too — and an admin's copy of a plan that ended any other way (it
  expired, it is gone) is `409` when applied, and withdrawn.
- **What the agent reads of its own proposal.** The person's own session
  reads every field. Their agent — its credential, its conversation, its
  page's frame — reads, of a line that is `admin`, `needsAdmin` or
  `blocked`, only `n`, `kind`, `args`, `why`, `line`, the flags, `needs`,
  `result` and `out`; `blocked` is one fixed sentence. Nothing of what is
  there now (`before`, `after`, `inverse`), of what it would open
  (`effects`, `warnings`, `notes`) or of why it is refused or failed (`error`) —
  unless the person is an admin with `adminChanges` on, which is what lets
  an agent read admin state. This holds for the proposal's answer, both
  GETs and a withdrawal's answer, and for change sets proposed the old
  way. A line the person themselves may not make (the handler's 403)
  carries no state for anyone. Of a line whose provider the person
  changed (§The person's pick of a provider) it reads, beside these,
  `picked` and `proposed` — its own arguments — and never the choices.
- **What a `tile.create` line says** is read from the template's
  manifest: the new tile's own resources; what its code asks for, which
  waits for an approval — except a use of something in the scope the tile
  lands in, which is its own grant: `ACCESS: …`, a warning (the line then
  gives access by itself, so it starts unticked); what it offers to tiles
  bound to it; `EXPOSES: …` for endpoints it declares for the outside. The
  line is pinned to that manifest (`pin`, a hash, part of what makes a
  line `stale`): a template edited between the proposal and the approval
  is not what the person approved.
- **`start`** — what an `agent.start` line starts, as a start request's
  `preview.session`: `{tile, provider, providerName, mode, asks, prompt,
  net, api, …}`. Only a mode xbind vouches for (`asks: true`: a harness's
  ask or plan mode) is drawn as asking; any other carries the warning
  `ACTS WITHOUT ASKING: …`. A set records the agent session that proposed
  it (`session`): the start runs under it, is refused when its taint
  forbids briefing a session there or when it is over, and the tile agent
  is that conversation's to follow (`out: {session}`; a creation's `out`
  is `{path}`). The line is pinned (`pin`) to all of what was shown — the
  coding agent, the mode, the network: a start that would
  resolve to another network by the time it is applied (a preference
  changed; the org rules of a tile the plan itself made) is `stale`.
- Every tile a line names — the tile it changes, a binding's providers,
  both ends of a grant, a start's tile, a template that is a tile — is
  held, when the line is described and again when it is applied, to what
  a call by the proposing conversation would be held to: the person can
  read it (`blocked` with the one answer a missing tile gets), it is
  inside the conversation's scope ("hidden by you"; a tile a plan would
  create must fall inside it too), and its orgs' agent rules let the agent
  in. That refusal comes before anything else is said of the tile. A
  start — a plan's or a single one — is refused the same way for a tile
  outside the scope or hidden, and a plan's start is registered like any
  running delegate call: a pause or the switch going off cuts it.
- `beforeText` / `afterText` are `before` and `after` in xbind's words —
  what a review draws. `undoByHand` says what undoing takes when xbind
  can't: `…/undo` lists those in the new set's `byHand` (a created tile is
  its person's to delete), and answers `409 {error, byHand}` when nothing
  else is left.
- An `agent.start` line carries at most 68 KiB of arguments.

#### Lines that wait

One kind of line can be approved before it can be applied: a
`binding.set` of one slot to one tile whose one end is **not built yet**,
because an earlier line of the same plan starts a tile agent that is
still to write that end's manifest — or whose two ends both are. Three
kinds — `wait.on`:

- **A provide wait** (`on` absent; D243): one http slot the tile
  declares, bound to a tile that **provides nothing of what the slot
  wants yet**, where an earlier line starts a tile agent in that provider
  ("bind the assistant's `mcp` slot to the dice tile" before the dice tile
  is an MCP server).
- **A slot wait** (`on: "slot"`; D279): a slot the tile **has not declared
  yet**, bound to a tile that provides one http service already, where an
  earlier line starts a tile agent in the tile whose slot it is ("bind the
  new bot's `crm` slot to the CRM tile" before the bot's coding agent wrote
  its manifest). So "make a tile that reads tile A and posts through tile
  B" is one review: the creation, its tile agent, and the two bindings.
- **A both-ends wait** (`on: "both"`; D336): a slot the tile has not
  declared yet, bound to a tile that **provides nothing yet** either,
  where earlier lines start a tile agent in each — and the line **says
  what the provider is to provide** (`provides`), which the approval is
  pinned to. So "make two new tiles where one calls the other" is one
  review: both creations, both tile agents, and the binding between them.

Without such a start before it, the line is `blocked` as ever. Only a
binding its person can apply themselves waits (below).

- **In the proposal of a provide wait** the item carries `wait:
  {component, slot, tile, kind, service, role}` — what it is pinned to:
  the consumer's slot, the provider tile, and a provide of that `service`,
  of `kind` `http`, granting `role` `reader` — `deferred`, `needs` (the
  creations and the start), and xbind's words in `effects`: "applies once
  apps/dice provides mcp; nothing is bound until then", that only exactly
  that is bound, and that it waits at most 24 hours. `afterText` is
  "apps/dice, once it provides mcp".
- **A slot wait** is a `binding.set {component, slot, provider}` with one
  provider, no route (`host`, `zone`, `listen`, `add`), whose `component`
  is a tile an earlier line creates or one that exists, in which an
  earlier line starts a tile agent, and whose manifest (the template's,
  for a tile the plan creates) declares **no interface slot and no
  `exposes` entry** of that name; the provider is a tile — one that exists
  or one the plan creates — with **exactly one http provide**, not by
  instance. Its item carries `wait: {on: "slot", component, slot, tile,
  kind: "http", service, role}` — `service` and `role` the provider's one
  http provide as it stands when the plan is described (`service` may be
  `""`; `role` defaults to `reader`): the line is pinned to them (`pin`),
  and a provider that declares another service or role before Apply makes
  the line `stale`. `deferred`, `needs` (the creations and the start),
  `beforeText` "not bound", `afterText` "apps/crm, once apps/bot declares
  crm", and in `effects`, in order: "applies once apps/bot declares the
  slot crm; nothing is bound until then", "xbin applies it by itself, as
  you, when apps/bot's manifest declares crm as an http slot — and only
  that: if it declares anything else it is not bound, and you are told",
  "it waits at most 24 hours after you apply this plan, then lapses",
  "once bound: apps/bot's backend restarts, and its code, and everyone who
  can change it, can call apps/crm as reader". A warned provider (one that
  holds workspace powers; both ends keeping each person's data apart)
  carries its warning as any binding to it does.
- **Not a slot wait**, and `blocked` (with `later` where the words say to
  propose it again — the agent reads it, and the line is not offered to
  Ask an admin): no start in the tile — "apps/bot does not request an
  interface slot "crm" (and exposes none by that name)", as ever; a
  provider with no http provide — "apps/plain provides no http interface:
  a slot that is still to be declared can be bound ahead only to a tile
  that provides one. Propose it again once apps/plain does"; both ends
  unbuilt (a start in the provider too) and the line says nothing of what
  the provider is to provide — "apps/bot has not declared crm and
  apps/dice provides nothing yet. To wait for both, say on this line what
  apps/dice is to provide: "provides": {"service": <a name, such as crm>,
  "role": <reader if left out>}. Or propose it again, in a plan of its
  own, once one of them is built" (a both-ends wait, below); a
  provider of several http services — "apps/multi provides several http
  services (crm, metrics): a slot that is still to be declared can be
  bound ahead only to a tile that provides one. Propose it again, in a
  plan of its own, once apps/bot declares crm"; a provider by instance —
  "… is bound by instance …"; the LLM connector — "apps/bot has not
  declared crm yet, and a binding of the workspace's LLM connector never
  waits for a tile to be built. Propose it again, in a plan of its own,
  once apps/bot declares crm".
- **A both-ends wait** is a `binding.set {component, slot, provider,
  provides: {service, role?}}` — `provides` is what the provider is to
  declare: an http provide of `service` (a name, as a line's names are),
  granting `role` (`reader` when left out, as for a provide that names
  none) — with one provider, no route, whose `component` is a tile an
  earlier line creates or one that exists, in which an earlier line starts
  a tile agent, and whose manifest declares no interface slot and no
  `exposes` entry of that name; whose provider is a tile — one that exists
  or one the plan creates — that is not the `component`, not named by
  instance, not one of xbind's own services, in which an earlier line
  starts a tile agent too, and that provides **no http interface** yet;
  and whose person can apply it themselves (below). Either end may
  already stand as the line pins it — the slot declared as an http slot
  of no service or of `service`, the provider's one http provide exactly
  `provides` — and the line is still this wait: a tile agent that acts
  without asking (D251) may write its end before Apply reaches the line,
  and the line then reads as it was approved. Its item carries `wait:
  {on: "both", component, slot, tile, kind: "http", service, role}` —
  pinned (`pin`) to exactly that; another `service` or `role` is another
  line. `deferred`, `needs` (the creations and **both** starts),
  `beforeText` "not bound", `afterText` "apps/crm, once apps/bot declares
  crm and apps/crm provides crm", and in `effects`, in order: "applies
  once apps/bot declares the slot crm and apps/crm provides crm for the
  role reader; nothing is bound until then", "xbin applies it by itself,
  as you, when apps/bot's manifest declares crm as an http slot and
  apps/crm's declares crm, for the role reader, as its one http interface
  — and only that: if either declares anything else it is not bound, and
  you are told", "it waits at most 24 hours after you apply this plan,
  then lapses", "once bound: apps/bot's backend restarts, and its code,
  and everyone who can change it, can call apps/crm as reader". It takes
  no pick of another provider (§The person's pick of a provider).
- **Not a both-ends wait**, and `blocked` with `later` (the agent reads
  xbind's words, which say how to mend the line or to propose it again;
  never offered to Ask an admin): a provider that provides something
  already that is not what the line says — "apps/other provides something
  else already (it provides the service "crm2"), not what this line says
  it is to provide (crm for the role reader): leave "provides" out, or say
  what apps/other provides" (another role, by instance: the same, naming
  it); a provider of several http services — as for a slot wait; several
  providers — "a line that says what its provider is to provide binds that
  one provider: put the others on a line of their own"; a binding that
  would take someone else's rights — "this binding waits for apps/bot and
  apps/crm to be built, and it takes an admin's rights — only a binding
  you can apply yourself may wait for a tile to be built. Propose it
  again, in a plan of its own, once both are built"; a line that pins its
  provider otherwise than an earlier line of the same plan that waits on
  that tile — another both-ends line, or a provide wait — "line 7 says
  apps/crm is to provide crm for the role reader, and this line says sales
  for the role reader: a tile bound ahead provides one http interface —
  say the same on every line that binds it" (lines that say the same, as
  several consumers of one provider do, all wait). Blocked as for a slot
  wait (no `later`): its own provider, an instance named. **`provides`
  never widens a line that is not this wait**: on a slot wait (no start
  in the provider, which provides one http service) it must equal that
  provide — "apps/crm provides crm for the role reader, not what this line
  says it is to provide (crm2 for the role reader): leave "provides" out,
  or say what apps/crm provides"; a slot declared already takes none —
  "apps/bot declares crm already: "provides" is for a slot still to be
  declared, bound ahead to a provider a tile agent of this plan is still
  to build — leave it out, and the slot is bound to what apps/crm
  provides" — nor does any other binding (`"provides" says what a tile
  this plan's tile agent builds is to provide: it goes on a binding that
  waits for that tile — after the agent.start lines in both of its tiles.
  Leave it out to bind what stands`); `binding.remove` and a `provides`
  of no `service`, of another shape, or whose names aren't names are 400.
  An agent template from before `provides` never sends it: its lines are
  described as they were.
- **Who it waits for.** A line waits when its person can apply it
  themselves: a **personal** binding (between their own tiles), or one
  that takes an **admin's rights** for a person who has them — a
  workspace admin, an org admin (whose allowance the handler judges when
  it applies). Such a line is `admin` and waiting: approved like any admin line, and its `effects` add, after
  how long it waits, "it is applied as you, with an admin's rights, only
  if you still have them then". (A tile an admin makes by hand is the
  workspace's, so their agent's tile bound to it is an admin's line: under
  D243's rule it could never be approved ahead.) Anyone else's such
  binding is `blocked` with `later`: "apps/dice provides no mcp yet, and
  this binding takes an admin's rights — only a binding you can apply
  yourself may wait for a tile to be built. Propose it again, in a plan of
  its own, once apps/dice provides mcp" (a slot wait: "apps/bot has not
  declared crm yet, … once apps/bot declares crm"); it is not offered to
  Ask an admin. The approval is safe to give ahead because it is pinned to
  one exact binding — nothing but that binding can come of it later —
  and the approver's rights are read again when it applies. No line of a
  request to the admins (`from`) waits: an admin applying another
  person's request applies it now or not at all.
- **Approved**, its `result` is `waiting` and `wait` gains `until` (24
  hours on). The set's `state` is as if it were applied. Nothing is bound.
- **xbind applies it by itself**, as the person who approved it, after a
  registry scan in which the tile's manifest declares exactly what was
  approved — and then runs every check a line gets at Apply again, as
  things are at that moment: the handler's own check with the person's
  rights now, the proposing conversation's scope and hidden tiles, both
  tiles' agent levels, their orgs' agent rules, the account. `result`
  becomes `applied` (with its `inverse`: it can be undone). At most once.
  A tile that declares it already when Apply reaches the line — its tile
  agent, acting without asking (D251), was quicker — is judged the same
  way, at once: never `stale` for being early. An `admin` line applies,
  with the person's rights as they are then, as an admin's or as their
  own; someone who is no longer an admin gets nothing bound ("you no
  longer have the rights this line was approved with: nothing was
  bound"). A line approved as personal that has come to take an admin's
  rights ends: no sign-in vouched for those.
- **The approved role stays the binding's limit.** The bind reads the
  tile's manifest once more under the lock the binding is written under,
  and records the role with it (`bindingCaps` in the workspace's
  `xbin.json`): `reader` for a provide wait, the provider's role as it was
  pinned for a slot wait, the role the line said for a both-ends wait. A
  tile that declares a wider role afterwards
  gets no more than that through that binding; one that declares a role
  outside reader / writer / admin gets nothing through it. Binding the
  slot again — by hand, or in a new review — is a new decision, to what
  the tile declares then.
- **A tile that declares something else** is **not bound**. For a provide
  wait: another role, another kind or service, by instance, the service
  twice. For a slot wait: an `exposes` entry of that name ("apps/bot
  declares crm as an endpoint for the outside: what you approved is an
  http slot bound to apps/crm"), a slot of another kind ("… as a net slot:
  …"), an http slot for another service than the pinned one ("apps/bot
  declares crm for the service "mcp": what you approved is a slot bound to
  apps/crm, which provides crm") — a slot of no service, or `multi`, is
  what was approved — and a provider that no longer has exactly one http
  provide, or whose provide's service, role or `instances` moved ("apps/crm
  no longer provides what it did when you approved this (it grants the
  role "writer" now, not reader): nothing is bound"). For a both-ends
  wait: the slot as for a slot wait, and a provider that declares any
  other http provide than the one approved — several, another service
  (one of no service included), another role, by instance ("apps/crm
  declares another provide than you approved (it grants the role
  "writer"): what you approved is one http interface of the service crm,
  for the role reader — nothing is bound"); while one end is declared as
  approved and the other declares nothing yet, it waits, unheld. The line
  stays `waiting`, and `wait.held` says why in xbind's words — to the
  person's own session: the whole mismatch, shown on the review's card
  and in Needs you. Their agent reads that the line waits and, as `held`,
  one fixed sentence — "the tile declared something other than what was
  approved" — never what the tile declared (nor `was`, `owners`), an
  admin's agent that reads admin state included. It applies if the tile
  later declares what was approved.
- **It ends, never applied:** `lapsed` when `until` passes ("apps/dice did
  not provide mcp within 24 hours …"; a slot wait: "apps/bot did not
  declare the slot crm within 24 hours …"; a both-ends wait: "apps/bot did
  not declare the slot crm, or apps/crm did not provide crm, within 24
  hours …"); `cancelled`
  (`error` says why) when the person takes the plan back — `POST …/reject`
  on a decided set with a waiting line cancels it, as does `…/undo` — or
  their agent does (`DELETE`), when their agent stops for good
  (workspace agents off, the agent taken from them), when either tile is
  deleted — a tile made again at the same path is another tile, by the
  same owner too: the line is held to the tiles it was approved for, not
  to their paths — or changes owner, when the slot was bound by someone meanwhile,
  and when a check refuses it at the moment it would apply. While the
  person's agent is paused or held it neither applies nor ends; any
  other stop ends it, and xbind judges that at the line each time it
  looks at it — a waiting line never outlives its person's agent,
  whichever way the agent was stopped.
- **Audited** as lines of the person's plan (`class:
  "changeset:binding.set"`, `ticket` the set): `under: "waits"`, status
  202, when it was approved; `under: "waited"` when it applied (200) or
  was refused or ended (409, `refused` why).
- A `delegate` event (`op: "changeset"`) follows each change. Nothing but
  such a binding waits.
- `wait.on` is additive (D279, D336): a client from before it reads a slot
  wait or a both-ends wait as a provide wait and words it with the old
  sentence ("once apps/crm provides crm"); xbin's own pages say "once
  apps/bot declares the slot crm" ("… and apps/crm provides crm" for
  both), and a "Waiting: …" row the same. A value a client doesn't know
  reads as what the line waits for, never as applied.

#### The person's pick of a provider

**A review comes ready to accept, and the person may still change what
their agent proposed** (D280). On the review of their own plan, a
`binding.set` line that binds **one provider tile** to an **http slot** —
one its tile declares, or one it is still to declare (a slot wait) —
carries `Change…` (xbind marks such a line `pickable`): the tiles the slot
could be bound to instead. A pick is
the person's, made in their own session and sent with Apply; until then
nothing is stored and nothing reaches the agent. No line of a request to
the admins (`from`), the LLM connector, a named network set, a route
(`host`, `zone`, `listen`, `add`), several providers, a provider by
instance, a line that says what its provider is to provide (`provides`,
D336: the approval is pinned to that) or `binding.remove` takes a pick
(`400`, "line n takes no pick: …").

- **`GET …/choices?n=<n>`** → `{n, proposed, choices: [{provider, line,
  admin?, needsAdmin?, waits?, blocked?}], more?}`: the proposed provider
  first, then by path, at most 50 (`more: true` beyond). A candidate is a
  tile that **the proposing conversation could name on a line** — the
  same test a line's tiles get (§Plans: the person can read it, it is
  inside the conversation's scope, its orgs' agent rules let the agent
  in) — that is **not the consumer**, and that **provides http the slot
  can take**: for a declared slot that names a service, that service; for
  a declared slot of none, or a slot still to be declared, at least one
  http provide. Each carries xbind's sentence for the line with it, and
  whether that line would be an admin's (`needsAdmin`: one the person
  can't apply), would wait, or is blocked — with xbind's words ("apps/multi
  provides several http services …" for a slot still to be declared, "…
  is bound by instance …", "not approvable by you — …").
- **`POST …/describe {n, provider}`** → `{n, provider, item, pin}`: line
  n exactly as xbind would describe it with that provider, in the plan's
  own context (the earlier lines' creations and starts), and `pin`, a hash
  of everything the line shows (its sentence, before and after, effects,
  warnings, `admin`, the wait). A provider `…/choices` would not list is
  `400`. Nothing is stored. (The item's own `pin` is what a line is held
  to as ever; the pick's pin is beside it.)
- **Apply carries the pick**: `…/approve {items, picks: {"<n>":
  {provider, pin}}}`. For each picked line among `items`, xbind builds the
  line with the picked provider and describes it now, and refuses the
  whole Apply — `409 {error, changed: [n, …]}`, nothing applied, as the
  other "what the review showed changed" refusals — where its pin differs
  from the one sent, it is blocked or not the person's to apply
  (`needsAdmin`), or the tile is not one `…/choices` would list now.
  Otherwise the line is applied — or starts waiting — **as picked**, under
  every rule a line of its kind has: an admin's line needs the recent
  sign-in; the lines it needs are applied with it; a slot wait is pinned to
  the picked provider's one http provide and binds only that tile; `was`,
  owners and identities as ever. A pick on a line that is not chosen, or
  of the proposed provider, is no pick. Picks are `400` on a request from
  another person.
- **The item is rewritten once**, as it is applied: `args` the binding as
  applied, `proposed` the agent's own arguments, `picked: true`, and
  `line`, before/after, effects, warnings, `admin` and `wait` those of the
  picked binding. Undo undoes the binding as applied.
- **What the agent reads** of a picked line is what it reads of any line of
  its plan, plus `picked` and `proposed`, in the reduced view of an admin's
  line too. It never learns the candidates: `…/choices` and `…/describe`
  are the person's own session's (`403` to the agent's credential, its
  conversation and its page).
- **Audited** as the binding as applied; the row carries `picked: true` and
  `proposed` (the provider the agent named), so What my agent did says "you
  changed it".
- **Limits**: the two reads are counted as a conversation's dry runs are —
  10 at once a set, one more every 6 s (`429` + `Retry-After`); `404` for a
  set that is not open; `409` while the conversation that proposed the plan
  is over (nothing is offered: a pick is held to that conversation's
  scope).

### Lines that disable or delete a tile

A person's workspace agent never disables or deletes anything (D353): the
lifecycle and delete routes refuse every delegate (`dNever`), and so do
their previews. It may **propose** either as a plan's line — `tile.disable
{tile}`, `tile.delete {tile}` — which is words until its person approves
that line on xbin's own review; xbind then makes the act **as that
person**, through the route their own click makes it through (`POST
/lifecycle`, `POST /tiles/delete` with what they typed), so who may is the
route's rule: a tile's managers (its owner, its org's admins) and a
workspace admin.

- **The line is xbind's.** A delete's `effects` are the delete's own
  preview (`GET /tiles/delete-preview`, protocol/tiles.md): what stops
  (every deployment, people's partitions, its terminals and agent
  sessions), each binding unbound both ways and each grant revoked, who
  loses access (names, for the manager who reads it), its jobs,
  sandboxes and backup keys, that it is held 7 days and how it is
  restored, that the path is free at once, and what it never touches; its
  `warnings` the preview's (`ARCHIVER:`, `PUBLIC:`, `PEOPLE'S DATA:`,
  `IMPORTED:`, `NO DATA OF ITS OWN:`); `after` `{tile, deleted: true,
  holdDays: 7}` — the wipe's date is counted from the approval, never
  written into the line. A disable's say that its backend stops in every
  deployment, it leaves the listing and every screen, its jobs and public
  hosts pause, its terminals and agent sessions keep working, nothing is
  deleted or unbound, and an admin turns it back on in the admin console;
  which tiles bound to it get errors meanwhile. `undoByHand` says where it
  is undone. The agent's `why` is its own.
- **Personal, an admin's, or nobody's.** A line on a tile the person
  manages is personal; on another's tile, for a workspace admin, an
  admin's line; for anyone else it is `blocked` with the route's refusal
  and nothing of the tile (`forbidden`) — never `needsAdmin`, never asked
  of an admin (`…/ask` refuses it). Refused as a proposal (`400`, nothing
  stored): a system component, a workspace agent, the chrome and the
  essential tiles (`root`, `shell`, `tiles/…`), arguments other than
  `{tile}` (a `wipe` among them); **more than one `tile.delete` in a plan**
  (a default of the coordinator's, not the owner's: each delete is a review
  line of its own); one tile named twice; a tile the same plan makes with
  `tile.create` or `tile.import`, or one inside or around it, in either
  order. `blocked` with the delete's own refusal: a tile that holds others,
  an act under way on it, a store on another filesystem; a tile switched
  off already (a disable); a tile that isn't there and one the person
  can't see, in one sentence.
- **Approved one line at a time.** Such a line is never ticked by xbin's
  review and nothing approves it for the person — no standing approval,
  preference or rule reaches a change set, a notification never approves
  one, and `…/approve` takes no `via`. An approve that chooses one must
  carry, in `confirm`, its tile's path exactly (`409 {error, confirm:
  {"<n>": "<tile>"}}` otherwise, nothing applied — approve-all included);
  asks for the password where `planPassword` is on, whatever else it holds; and — while the set
  holds any such line not decided, whatever is chosen of it — must name
  its kind in `knows` (`409 {error, kinds}`: an older app shows it as a
  kind it doesn't know, and would apply the rest past it). A `confirm`
  naming any other line is `400`.
- **As it is now.** Each chosen such line is described again as the
  approving person would make the act; when that differs from what they
  were shown (a binding came or went, the tile is no longer theirs to
  manage), the stored line becomes the new description and the approve is
  `409 {error, changed: [n, …], danger: true}`, nothing applied: the
  review reads the set again, shows it as it is now, and asks for the path
  again. At apply each line is held once more to the route's own checks
  (`stale`, `failed` with the route's words).
- **The act and its record.** A delete's `out` is `{id, tile, wipesAt}`
  (the record in `data/deleted/`, protocol/tiles.md); the record's `by` is
  the person, with `plan: {set, line, agent}`; the person's log row names
  the set (`ticket`) and the line (`line`), and the daemon's audit line
  `plan`, `line` and `agent`. A disable's `out` is empty. The agent reads
  of such a line its sentence, its reason, whose it is, its result and
  error, `out` and `undoByHand` — never `before`, `after`, `effects` or
  `warnings`.
- **The push and the row.** The set's notification names what is asked
  ("Your workspace agent wants to delete the tile apps/x — open to
  review."), its `changeset` carries `danger: "delete" | "disable"` (the
  app offers Review only), and its inbox row is `important`.

### Screens

A person's workspace agent makes and arranges screens and phone screens
as lines of a plan (D362), never by itself. Three plan-only kinds, each a
"newer kind" (approve's `knows`); none is a change set's
(`POST /delegate/changesets`: 400):

```
screen.new    {name, for?: "me" (default) | "org:<id>" | "everyone",
               phone?: true, mode?: "tiled" (default) | "doc" | "fixed" | "canvas",
               icon?, layout}
screen.layout {screen: <ref>, layout}          which tiles are on it, and how
screen.set    {screen: <ref>, name?, icon?, mode?}
```

- **A ref** names a screen: `me/<id>` (one of the person's own, from
  their `layout` pref), `org/<org>/<id>`, `default` (the workspace
  default screen). The map's screens carry theirs (below).
- **The layout language.** A web screen: `"apps/crm"` (a tile),
  `{"tile": "apps/crm", "size": 2}` (sized relative to its siblings,
  default 1, at most 100), `{"row": [layout, …], "size"?}` (side by side),
  `{"col": [layout, …], "size"?}` (stacked); an array is a column (the
  tiles in reading order), `[]` no tiles; rows and columns at most 16
  deep. A phone screen: its cards in order, `["apps/x" | {"tile":
  "apps/x", "span"?: 1–12, "rows"?: 1–8 | "auto"}, …]`. A Tiled screen is
  written exactly (xbind compiles the rows and columns to its split tree:
  a ratio past 0.1–0.9 is held to it and the line says so); a phone
  screen's cards through the mobile writer's rules (a size outside the
  tile's card range is clamped, said in the line's notes; a card already
  there keeps its size unless the line gives one); on a Document, Fixed
  width or Canvas screen only which tiles count — a tile that stays keeps
  its place, a new one is placed by the mode's own rule, one not named
  goes (a note says so).
- **Tiles the conversation may not see** — not there for it, out of its
  scope, kept out by an org's rules, a tile whose agent level is off —
  stay on the screen and keep their place (on a Tiled screen, as they
  were among themselves, beside the agent's arrangement); they are never
  named to the agent: not in the line, `before`/`after`, the outline, a
  dry run, a refusal or an inverse — a count (`others`) at most. Naming
  one is the line's refusal in the scope's words; a tile named twice, a
  tile that isn't there (or the person can't read) and more than 64
  tiles on the screen are 400. A later line may name a tile an earlier
  `tile.create` line makes (deferred, needs). A tile an earlier
  `tile.import` line makes is not named by any later line (400, as for
  every kind).
- **Whose, and how applied.** A line on the person's own screens is
  personal (no step-up, no warning) and applied by xbind into the
  approving person's own `layout` pref — only for the plan's own person,
  never asked of an admin (workspace.md §Screens a plan writes; a line
  that needs an admin's earlier line is blocked instead). It is refused at
  proposal (400, in words the agent passes on) while the person has
  switched off "Let my agent see and arrange my screens" (agents.md
  §Agent preferences). An org's screen is written through `PUT /screens/org` as
  the approver, with the revision the line was described at: personal
  where the route lets the person (tiles and arrangement: the screen's
  edit knob; a new screen, its name, emoji or mode: the org's admins), a
  workspace admin's line for a workspace admin who isn't, `needsAdmin`
  otherwise; a screen of an org they aren't in is no screen (400). The
  workspace default is a workspace admin's line, `PUT /screens/default`;
  `screen.new {for: "everyone"}` makes it when there is none (400 when
  there is; it has no name or emoji of its own, and is never a phone
  screen). A line on a shared screen carries a warning (`SHARED:` …,
  `EVERYONE:` …), so it starts unticked. A phone screen never becomes a
  web screen nor back (400).
- **xbind's words**: "Add the screen “Sales” to your screens: Tiled, 2
  tiles", "Add the phone screen “On call” to Acme's screens: 4 cards",
  "Arrange your screen “Home”: adds apps/crm, removes apps/old", "Arrange
  the screen “Support” of Acme: rearranges it", "Rename your screen
  “Home” to “Start”; make it Tiled (it is a Canvas now)". `before` and
  `after` are `{tiles: [the tiles the conversation sees, in reading
  order], others?: n}` (`screen.set`: `{name, icon?, mode}`);
  `beforeText` / `afterText` the arrangement as an outline (rows and
  columns with sizes; a phone screen's cards with their sizes; the other
  modes' tiles in reading order; "and n more tiles your agent can't see").
  A screen line whose screen moved since it was proposed is stale ("ask
  your agent to propose it again"); what the shell writes when the person
  only looks at a screen of theirs isn't that: whether it is among their
  tabs (`parked`), which window on it is in front (a floating tile's `z`).
  An applied line's `out` is `{screen:
  <ref>}` (a new own screen's id included).
- **Undo**: `screen.set` — the old values; `screen.layout` on a Tiled or
  phone screen whose every tile the conversation saw — the same kind with
  the arrangement before; `screen.new` and the rest — `undoByHand`.
- **What the agent reads** of a screen line of its own plan is that line
  as proposed (built from what its conversation sees); of one of a set
  xbind made (an undo), its arguments' line (`Arrange the screen
  me/home`), whose it is and its outcome only.

## A tile's agent level

A tile's `"agent"` (`off`, `read`, `full`) governs a person's agent's
**calls to the tile's API and its reads of the tile's data**: `read` is
GET and HEAD only — and, on the tile's declared MCP endpoint, the reads
xbind itself builds (§MCP tiles) —, `full` what the person's level allows. **Managing** a
tile — its bindings, a grant, creating it, starting its own coding agent —
is governed by the person's rights and their approval on xbin's review
(§Change sets, §Plans): a plan's line about a `read` tile is proposed, and
says "this tile's author marked it read-only for agents: this changes how
it is wired, not its data". `off` refuses both, on either side of a line, and
anything more said to a coding agent already at work there (`403`, refusal
`level`); stopping it and ending it stay possible.

The level is a line of the tile's own manifest,
which its terminals and tile agents can write. So the manifest alone never
**raises** it: xbind keeps the level each tile last had approved
(`data/agent-levels.json`).

- A tile that never stated a level is `full`. Its first explicit value is
  taken as it is.
- A manifest that states **less** lowers the level at once.
- A manifest that states **more** — or drops the key after stating less —
  changes nothing. The level on record stays in force, the tile's managers
  get an alert (`GET /alerts`, kind `agent-level`), `GET /components` rows
  carry `agentRequested`, and one of them approves it here.
- The record outlives the tile: one deleted and made again at the path
  starts where the old one was.
- A workspace's consoles (`tiles/admin`, `tiles/organisations`,
  `tiles/manager`) are `off` whatever their manifest says.

```
GET    /agent-levels            a person, in their own session, app or
                                 device. {tiles: [{tile, level,
                                 requested?, stated?, builtin?, by?, at?}]}
                                 for the tiles they may manage that have a
                                 level on record or a raise waiting. level
                                 is the one in force; requested what the
                                 manifest asks for when that is more
PUT    /agent-levels            the tile's owner, an admin of the owning
                                 org, or a workspace admin — in their own
                                 session, never a tile's credential, an
                                 agent or view-as (403). {tile, level} →
                                 the row. level is the level approved and
                                 must be what the manifest asks for now
                                 (409); 409 for a console
```

## The audit log

```
GET    /delegate/audit          the person, in their own session, app or
                                 device; an admin with ?user=<id>. {user,
                                 calls, skipped?}, newest first; ?before=<RFC 3339>,
                                 ?limit=<n> (default 200, at most 1000)
```

A row: `{ts, user, agent, method, path, tile?, class, effect?, dryRun?,
status, refused?, ticket?, line?, under?, from?, by?, via?, n?, sessions?}` —
`line` the number of a change set's line that `ticket` names (D353); `via`
`notification` on a decision the person made from a notification's action;
`sessions` the ids of the person's sessions an end ended (D321), never what
ran in them. A line an admin
applied at another person's request (§Plans, Ask an admin) is a row in
both logs: in the admin's with `from` — the person who asked, whose agent
`agent` is — and in the asker's with `by`, the admin, under the asker's
own set (`ticket`); asking is a row too (`class: "decision:ask"`), and
so is every reject of a set — `decision:rejected`, its `ticket`, its
`agent`, `from` on an admin's Decline of another person's request —
whether from xbin's chrome or a notification, with words or without
(`note: true`, never the words). A
replacement is two rows: the new request's, and one for the one it
withdrew (`DELETE …/requests/<old>` or `…/changesets/<old>`, `under:
"replaced"`). Written for every side effect
that ran, every approval decision (`class: "decision:…"`) and every
applied change-set item (`class: "changeset:<kind>"`) — always — and for
tile reads, refusals, dry runs and reads of code, logs and admin state up
to 60 in a burst and one a second after that, per person: the next row's
`n` says how many were left out before it. Not for the listing reads a UI
makes. Never a body, a query or a header; a path is cut at 512 bytes.
Every field is bounded when written (a name 256 bytes, a row 4 KiB), and a
line of the log that is no row is skipped and counted (`skipped`), never an
error. Thirteen months are kept. The agent, its
page, tiles and view-as sessions can't read it.

## Events and pushes

`/ws/events` carries `{type: "delegate", data: {op, id?, user}}` to the
person's own sockets and their agent's page — `op`: `request` (one
appeared, was decided, withdrawn — replaced too: one event each for the
old and the new — or used), `approval`, `changeset`,
`state` (the person paused or resumed, changed the admin opt-in or who gets
an agent — and the workspace's switch going on or off, told to every
person who has an agent and to the admin who turned it). Refetch the list
it names.

Pushes (D241; the wire: protocol/devices.md §The workspace agent's
notifications, native/spec/push.md): **one notification a thing that
waits** — `agent.approval` a request, once it has waited 3 s;
`agent.changeset` a proposed set (a plan, admin changes, an admin's ask) —
one the agent filed in the middle of its turn (`?announce=turn`) once
that turn ended and it was announced (§To be announced), its inbox row at
once —
linking `xbin/agent#r=<id>` (`#cs=<id>`), its text xbind's, never the
agent's, and the request's own fields sealed with it for the app; taken back
(`agent.clear`, a background push) the moment the thing no longer waits,
whatever decided it. **The lock-screen rule**: a notification may offer
Allow once only for a tile API call (not a session start, a create, a web
page or an MCP tool) that isn't a GET, with a text body of at most 200 bytes
(none, `application/json` or `text/plain`), a target of at most 120 bytes,
from a conversation that read no web page, with no warning, and only where
the call line and the body certainly show whole in the collapsed
notification: four lines of 12 em at the largest default text size, each
character counted at or above its width, and only printable Latin and a few
typographic marks counted at all — a line or paragraph separator, a tab, a
space but U+0020, two spaces together, a right-to-left, wide, combining or
emoji character mean Review only (`delegation.LockScreenFits`; the app runs
the same function). A call whose preview says anything a tile call's
doesn't (an outside server, a host, a sign-in, a waiting line) is reviewed
in the app too — and an outside MCP server's tool, a web page, a start that
names a saved sign-in, a plan with waiting lines and a tile agent's
permission prompt never have Allow once. The push says so (`offer: "once"`), the app checks
the same fields again, and `via: "notification"` holds the approval to it.
A change set is never approved from a notification; it may be rejected
(`POST …/changesets/<id>/reject {via: "notification"}`, logged so). A set
that disables or deletes a tile (§Lines that disable or delete a tile)
says what it asks in its title and body, carries `changeset.danger`
(`"delete"` | `"disable"`) — the app offers Review only — and its inbox
row is `important`.

## The chrome

Everything a person decides about their agent is drawn and sent by xbin's
own chrome, in a document that holds the person's session: the **dock**
(`/vendor/bx-agent-dock.js`, which a shell puts beside its canvas) and
**`/xbin/agent`**, xbind's own page that shows the same dock full width
([core.md](/docs/protocol/core.md)). In it sits the
agent's own page — the `agent` of `GET /delegate/state` — in a sandboxed
frame on its tile credential; a holder is never trusted chrome. The page
can't draw over the chrome, read it, or send a decision: every route that
decides refuses its credential.

**One row at the top** (D412). The page's frame starts at the dock's top
edge, and the chrome's own parts of the row there — its icon at the left;
Approvals while something is pending, one ⋯ and the close button at the
right — lie over it: elements of the dock's own document, on opaque
ground, above the frame, so the page can neither paint over them nor hear
a click on them, and a click there never gives its frame the focus. The
row is 36 px high; a page keeps its controls out of the two ends
(`xbin:agent-chrome`, below). A view of the chrome's — Approvals, What my
agent did, Preferences — covers the whole dock below a row of the chrome's
own (back, its title, close); the page stays loaded under it, hidden and
out of the keyboard's reach, and until it is on screen again the chrome
drops what it asks (`xbin:agent-waits` alone is kept: it is no request).
The dock has no Pause: a turn is stopped in the conversation. The switch
stays — `PUT /delegate/state {paused}` and what it enforces — and an agent
that is paused has one banner with Resume, in the page's place.

**Only the chrome frames the agent's page**, in every asset mode. In
`origins` mode the page has an origin of its own and its
`frame-ancestors` names itself and the workspace, where no tile document
runs. In `legacy` and `tokens` every tile's document is served from the
workspace origin, and `frame-ancestors` matches a framing document by its
URL — so there xbind looks at who started the load: a framed load of
`/c/<agent>/…` (`Sec-Fetch-Dest: iframe | frame | embed | object`) that
isn't `Sec-Fetch-Site: same-origin` is `403` — a tile's sandboxed document
has an opaque origin, so its frames arrive cross-site, as another site's
do — and the page carries `frame-ancestors 'self'`. Opened as a page of
its own, or by a client that sends no Fetch Metadata (the native app, bx),
it is served as before. The agent's page therefore can't frame documents
of its own in those two modes.

**What the agent's page may ask of the chrome** — `postMessage` to its
parent; the chrome takes a message only from its own frame's window and
reads the fields named here, as ids, and no other (but a copy's text and
HTML, which go to the person's clipboard and nowhere else). An id is the shape
xbind issues or the message is ignored: a request's or change set's is 24
lowercase hex digits, a session's letters, digits, `_` and `-` (never a
dot or a slash) — they go into URLs the chrome sends with the person's
session:

```
xbin:agent-open-request   {id}             open the approval of one request
xbin:agent-open-changeset {id}             open the review of one change set
xbin:open-docs            {href}           open a page of xbin's docs in a tab
                                           (a tip's Learn more; read as a
                                           tile's is, protocol.md)
xbin:open-session         {session, tile}  show one of the person's sessions
                                           in its tile's window
xbin:open-session         {session: "new", a new session of the tile's own
                           tile, draft}    agent: its window opens on a new
                                           session's launcher, draft (text
                                           the page suggests, at most 8000
                                           characters) in the composer of the
                                           one they pick — never sent by the
                                           message
xbin:agent-open           {view}           approvals | needs (the same
                                           panel since D412: Pending over
                                           Always allowed) | activity — a
                                           view that changes nothing; never
                                           Preferences
xbin:agent-open-signin    {harness}        show the sign-in for one coding
                                           agent (its id): the chrome draws
                                           the card and talks to xbind; the
                                           page never sees a link, a code
                                           or a key (D230)
xbin:agent-waits          {ids, busy,      what waits in the conversation on
                           draft, turn?,   screen: request and change-set ids,
                           run?}           oldest first, at most 16, each
                                           once; whether the agent's turn
                                           runs; whether the composer holds
                                           a draft — booleans; turn: those
                                           of the ids the turn running now
                                           filed (D381; a page before it
                                           sends none). All of it
                                           well-formed or the message is
                                           ignored (D302). run: that
                                           conversation's run id, for the
                                           dock's own Diagnose context (D355)
xbin:agent-trace          {run | session,  the context debugger (D355), which
                           at?, view?}     only shows: run — a conversation
                                           of the agent's, its own page in
                                           debug mode (#debug&trace=<run>),
                                           framed by the chrome over the
                                           window with the page's sandbox
                                           and token; session — a tile
                                           agent's session, in xbind's own
                                           debugger (/vendor/trace/open.js).
                                           at: a node (<kind>:<id>), view: a
                                           view's id; nothing else is read
xbin:copy                 {id, text, html} copy to the person's clipboard, as a
                                           tile's frame does it (protocol.md
                                           §Tile ↔ shell messaging, D199):
                                           within the click, the text and
                                           HTML only ever written there, the
                                           HTML rebuilt from the
                                           allowlist, text/plain alone when
                                           html is empty (a message's Copy as
                                           Markdown); answered xbin:reply
                                           {id, result: true|false}
```

**Where the input is** (D302). The dock keeps the ids of
`xbin:agent-waits` that its own reading of xbind lists as waiting for the
person (a pending request, a proposed change set) — nothing the page says
is shown, and an id xbind doesn't list does nothing — and shows them in
its **foot**: its own region below the page's frame (the frame ends where
the foot begins; the page can draw neither over nor under it). Over a
draft, once the person set it aside, or under another of the dock's
overlays, the foot is one line (under a view of the chrome's there is none: Approvals has the item's row) — what waits, titled as xbind names it, and
Review. Otherwise — or when the person asked: Review, the page's
`xbin:agent-open-request {id}` / `…-changeset {id}` for an id in view,
`review()` — the first that waits is shown there from the moment xbind
lists it (D381). One the turn running now filed (in the page's `turn`,
while `busy`) is **held**: shown whole, but everything on it that opens or
decides (Allow, Deny, Apply, Reject, Open full review, Ask for changes, the
ticks and standing choices) is disabled in its place, each control described
by one line — "Available when your agent finishes its turn", then "Until
then your agent can still change or withdraw it."; when that turn ends the
same approval comes alive by itself, armed from that moment. One an earlier
turn filed is never held: a later turn (xbind's update, a tile agent's
event) leaves it live; this turn's filings make a group of their own, and
join an earlier turn's group only once the turn ended. One the dock has
shown alive — at rest, or while a turn ran that it was not among the
filings of — is never held again, whatever a later `turn` says (a request
is its turn's filing only before it is ever alive). A page that sends no
`turn` (one before D381) holds nothing. While `busy` the dock tells the page
`expanded: false` — it keeps its composer, the approval under it, without
"Or tell your agent what to do instead…"; otherwise the approval takes the
composer's place (`expanded: true`). `turn` only ever holds: nothing the
page sends enables a control, and the Approvals panel's rows of those ids (which say
"Your agent can still change or withdraw this until it finishes its turn.")
and the sheet stay live — xbind keeps no record of the agent's turn, so a
page that claims one forever delays its own foot and nothing else. The
approval shown is read from xbind by id: a request in the approval sheet's own component, a
change set in the review's own (its lines ticked as ever, Apply, "Open
full review" for the dialog), each with the same calls, arming and
recent-sign-in step as the sheet and the dialog; under it a control that
looks like the message box, "Or tell your agent what to do instead…",
which sets what waits there aside — a strip; nothing is declined, it
still waits and counts — and gives the page's composer the caret (Esc or
the approval's × sets that one aside, and the next there is shown). Each time it is shown it is a new
approval, armed from that moment — and coming alive at the turn's end arms
it anew; it never takes focus by appearing (held, it leaves the page's
composer alone), and where focus was in the page when it takes the
composer's place it moves to the approval's heading, never onto Allow or
Apply. After a decision the
next that waits there is shown. Setting aside, sending a message and
closing the dock decide nothing. A Review all walk, the panel's rows, the
lists and settled ones open the sheet and the dialog as before; a page
that never sends `xbin:agent-waits` has no foot.

A new session's `draft` is read as plain text — line ends made `\n`,
control and invisible (bidi) characters dropped, capped — and never
interpreted: it is shown, and waits in the composer until the person
presses Send. It comes from the agent's page, so it is untrusted: the
chrome labels it as text the agent's page suggests, for the person to read
and edit — never as their own words. The chrome hands it to the shell
(`bx-agent-new-session`); where no shell takes it (an older scaffold,
`/xbin/agent`) the dock shows a plain link to the tile and the suggested
text to copy.

The chrome reads the request or change set from xbind itself
(`GET /delegate/requests/<id>`, `/delegate/changesets/<id>`) and draws
xbind's reading: the call, its class, the body's text or its size and
hash, the warnings. A body or a brief longer than 4000 characters shows
its first 4000 with "first 4000 of N characters" and Show all; "shown in
full" is said only of one shown whole. A request or change set in a state the chrome doesn't
know (a newer xbind's) is never taken for one that can be decided: no
Allow, no Apply, and a line that says the chrome is older than the
workspace. The agent's own sentence (`summary`, `why`) is shown
quoted and labelled as the agent's. Nothing the agent wrote — a body, a
brief, a summary, a set's title, a reason — is drawn with the characters
that reorder or hide text: control characters but newline and tab, and
every format character (bidi embeddings, overrides and isolates, the
zero-width ones, the word joiner, the byte order mark) show as their
escape, `⟨U+202E⟩`, never interpreted, under a line that says the text
holds hidden characters. An id that isn't the person's opens
nothing. No message approves, denies, resumes or changes a preference, and
none opens Preferences: they open from the chrome's own ⋯ only.

**While the agent is stopped** — workspace agents off, paused, held, not
given to the person (`GET /delegate/state`) — a sheet says why in the place
of Allow or Apply, and Deny or Reject stays. A sheet opened before the stop
that sends an Allow gets the `409 {refusal}` and shows the same words; it
never sends the Allow again. A sheet's or a review's **×** (*Close — decide
later*) is Esc: nothing is sent, the item still waits.

**Deciding from the list** (D266). A row of the chrome's list of what waits
denies (`…/deny`; a proposed set `…/changesets/<id>/reject`) a request of a
kind it knows, and allows (`…/approve`) only where it shows everything the
approval binds, as the request reads: a tile call's method, path and text
body — a `tile-` class, `application/json`, `text/plain` or none, nothing in
the preview a tile call's doesn't hold, the body whole (`bodyShown`,
`bodySize` its length); a new session's start as `preview.session`
preselects it, with no `signInTrust`, Home question, `modeNotTaken`,
`modelNotTaken`, `resume`, `continue`, `vm` or `gpu`, and no `signIn: "needed"` without a
`signInId` (a `signInId` with nothing more is the row's own sign-in line,
unticked: D267); a new tile's
`create` and body; a web page's `url`; an MCP tile's tool (no `outside`,
nothing `changed`) and its `arguments` — none with `readWeb` or warnings,
none with a character that hides text. What it sends is the sheet's Allow as
the sheet first shows (`grant: "once"`, a start's pick as preselected, no
`trust`, `home` or `remember`, and `signin: true` only where its person
ticked the row's sign-in line), with `knows: ["seen-text"]` and
how much of the text was on screen (`seen.textLen`): xbind allows only all
of it. Its Allow is armed like the sheet's, again when the list changes; a
`409 {refusal}` takes Allow off every row, a `409 {changed, reload}` is said
on its row, and nothing is decided by either.

**What widens the agent's reach is armed like Allow.** A page that baits
a double-click, or scripts one, must not land it on a control that widens
what the agent may do: Allow, the approval's wider standing scope, and in
Preferences "start without asking", a wider network, other tiles' APIs and
the admin opt-in each answer only the person's own click (`isTrusted`),
not for 600 ms after the control appears, only while nothing covers it and
the window has their attention — and never Enter. Until then it carries
`aria-disabled="true"`. Narrowing (back to asking, no internet, the
opt-in off) is never held up.

**What the chrome tells the page**: `{type: "xbin:agent-signins"}` after
the person saved, changed or removed a coding-agent sign-in in the
chrome's card — no data: the page reads `GET /delegate/start-defaults`
again —, `{type: "xbin:agent-docked", expanded}` once the frame has
loaded and whenever its foot starts or stops showing an approval in the
composer's place (the page hides its composer meanwhile and says what
waits again; `focus: true` when the composer takes the caret — after a
decision with nothing next, or when the person set it aside to write; and
`instead: true` with it in that last case only, "Or tell your agent what
to do instead…" (D335): the page sends its next message with the ids that
waited then, and the agent withdraws them before that turn — any other
`xbin:agent-docked` disarms that; an older page ignores the field), and
`{type: "xbin:agent-context", tile}`
or `{…, screen}` when the dock was opened about a tile or a screen — once
the frame has loaded, and when it changes — and `{type:
"xbin:agent-conversation", id}` (the session's id, digits) when a
notification of the workspace agent's (`xbin/agent#c=<id>`) was opened:
the page shows that conversation as a pick in its switcher does, reading
its list again when it doesn't hold it, and opens the switcher saying so
when it is gone (D347). The dock (`conversation(id)`) says it once the
frame has loaded, and once only; the page's boot keeps the word until the
page listens. Two more are the row's (D412): `{type: "xbin:agent-chrome",
left, right}` — whole px, how much of the page's top row the chrome's parts
cover from each edge, once the frame has loaded and whenever it changes (a
count appears, the dock is resized); a page that hasn't been told keeps a
safe default (40 and 152) — and `{type: "xbin:agent-show", view}` when the
person picks one of the page's own views in ⋯: `notebook` | `can` (What can
it do?). A page before D412 ignores both. The iOS app's bar
asks the agent's native view the same way (`xbin.native.on('agent', …)`). `/xbin/agent` takes a notification's link as it is —
`#r=<id>`, `#cs=<id>`, `#needs`, `#c=<id>` — beside its query forms. A shell opens it about a tile
from the chip (the window in front) and from a tile's menu, **Ask my agent
about this tile** — shown where the chip is, and not before setup or while
workspace agents are off.

**Preferences** set the mode a tile agent the person's agent starts gets
(`agentSessions.modes` of `/agent/prefs`, [agents.md](/docs/protocol/agents.md)):
the chrome offers, per coding agent of `GET /agent/providers`, only the
modes that ask before acting, and names the ones that don't with why —
xbind refuses those (400) whatever sends them.

**A shell without the agent's chip** — a scaffold from before it — learns
of the page through one alert: once an admin has turned workspace agents
on and this xbind has an agent to show, `GET /alerts` carries kind
`agent-page` for each person (their own session, and the shell they
drive), its message naming `/xbin/agent`, its `dismiss`
`/delegate/page/dismiss` — a POST ends it for that person, for good. A
shell that has the chip leaves alerts of this kind out.

**Developing an agent.** On an xbind started with `--dev` or `--no-auth`,
approving a change set never asks for the password. Under `--no-auth`, where
nobody signs in, the implicit owner answers as the person on every route of
this page — for the person `?user=<id>` names (default `owner`) — and
approved changes are applied as the owner. Neither applies to any other
xbind.

Bus events and partition mail delivered **into** the sealed component are
other tiles' data: the agent treats them as untrusted input, like any tile
data it reads.
