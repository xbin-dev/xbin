# Protocol: the event stream

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
`/ws/events` — the event types, who receives which, and
the filters. An agent session's events are in
[agents.md](/docs/protocol/agents.md).

## `/ws/events` — event stream

```
GET    /ws/events?frame=<token>    WebSocket upgrade → the event stream (below;
                                   ?frame= only for elements — humans use the cookie)
                                   &images=ref &skip=<type,type>: lighter and
                                   fewer events (§Lighter and fewer events)
                                   &reloads=<mark>: the reloads a page missed
                                   while its socket was closed (§Missed reloads)
```

Auth: cookie (owner), a bearer session (`Authorization: Bearer` — the xbin
app's own socket, with its device session: the human's events, never handed
to a tile; D99) or `?frame=<frame-token>` (element; standalone — no cookie
required). A client is subscribed before its handshake is answered: open the
socket, then read what you show, and no change falls in between. JSON text
frames:

```jsonc
{"type":"reload","component":"apps/thing"}          // source changed
{"type":"build-start","component":"apps/thing"}     // the build; with text ("setting up environment…") its environment layer's setup first
{"type":"backend-starting","component":"apps/thing"} // D196: built (or cached), its backend spawned and waited for until healthy; build-ok or build-error follows
{"type":"build-error","component":"apps/thing","text":"compiler output"}
{"type":"backend-retry","component":"apps/thing",     // D242: after a build-error, xbind will start it again (the primary's;
 "data":{"attempt":2,"of":3,"at":"2026-11-16T10:42:13Z","inSec":60}} //   a deployment's is in its status row): build-start follows when it does.
                                                     //   Again, with no build-start before it, each time the newest version still
                                                     //   can't have its files mounted while an older one serves
{"type":"build-ok","component":"apps/thing"}
{"type":"hold","component":"apps/thing",             // D344: the tile's hold moved — a coding agent works on it (held), the files saved
 "data":{"held":true,"changed":3,"sessions":1}}      //   and not built since (changed), the sessions working, building: a build now runs,
                                                     //   tiles: how many the session has that holds it, when it has several (D441);
                                                     //   to the tile's readers, coalesced (protocol/runtime.md §Build now and the turn hold)
{"type":"grants"}                                    // grant table changed
{"type":"branding"}                                  // the workspace title/icon changed (D76): re-read GET /branding
{"type":"native"}                                    // the native-runtime switch changed (D101): re-read whoami (native.runtime)
{"type":"agent-jobs","component":"apps/crm","data":{"op":"changed","id":"3f2a…","tile":"apps/crm","owner":"alice","state":"on"}} // one of the person's scheduled jobs changed — created, edited, switched, a run started, waits for them, ended or was skipped — or (op removed) was removed (D346; its owner's sockets alone): re-read GET /agent/jobs/<id> (protocol/agent-jobs.md)
{"type":"harnesses","data":{}}                       // the coding agents' versions changed — a check, an install's step, a switch (D339; workspace admins' own sockets): re-read GET /agent/harnesses
{"type":"deleted-tiles","data":{"op":"deleted","id":"d…","tile":"apps/x"}} // a tile was deleted (op deleted) or restored (op restored) (D351; workspace admins' own sockets): re-read GET /tiles/deleted
{"type":"agent-usage","data":{"key":"home:claude", …}} // D360: a snapshot of the account and plan usage the person's coding agents reported changed — to that person's own session, app or device alone (never an admin, view-as, a tile, a session's token, their workspace agent): data is GET /agent/usage's row (protocol/signins.md)
{"type":"policies"}                                  // a partitioned tiles' switch changed (PD-55; kept for clients before D180, beside workspace-settings): re-read GET /workspace-policies
{"type":"limits","component":"apps/x"}               // a tile's limits changed — a decision, a cap hit, a new manifest ask (D203): re-read GET /limits (and /alerts); with no component: an org's ceilings, or the session limits (D320: re-read GET /limits/sessions)
{"type":"agents","data":{"org":"finance"}}           // an org's constraints on agents changed (D229; org "": the workspace's bounds): re-read GET /agent/providers?cwd=, GET /agents/connection
{"type":"partitions","component":"apps/x","partition":"user:<id>", // to that person's own sockets (never apps/x's frames,
 "data":{"op":"consent-needed","from":"apps/z","to":"apps/x"}}     //   terminals or instance): apps/z's call into their apps/x data was refused (partitionConsent on; once a day)
{"type":"partitions","component":"apps/x","partition":"user:<id>", // to that person's own sockets, likewise: their consent changed
 "data":{"op":"consent","from":"apps/z","to":"apps/x","allowed":true}} //   (POST/DELETE /partitions/consents)
{"type":"partitions","component":"apps/x","partition":"user:<id>", // to that person's sockets and apps/x's credentials acting in their partition:
 "data":{"op":"state","partition":"user:<id>","event":"build-ok"}} //   their instance's build-start|backend-starting|build-ok|build-error|reload (text?: the detail)
{"type":"partitions","component":"apps/x",                         // to apps/x's readers (and admins, and apps/x's own credentials):
 "data":{"op":"mode","tile":"apps/x","state":"pending","spec":{"user":false,"global":false},
         "request":{"spec":{"user":true,"global":true},"since":"…","declined":false}}} // its mode changed; re-read GET /partitions?tile=
{"type":"partitions","component":"apps/x",                         // to the person's own session, app or device only:
 "data":{"op":"notice","notice":{"id":"…","at":"…","kind":"partition-deleted|partition-reset|credential","tile":"apps/x","text":"…","hold":"…"}}}
{"type":"app-tunnel"}                                // the app tunnel's settings, its sidecar's state or a pairing changed (D204): an admin console re-reads GET /app-tunnel, a pairing dialog its GET /devices/pairing/<id>
{"type":"workspace-settings","data":{"agentJobs":true,"agentTurnHold":true,"baseAutoUpdate":false,"changed":["baseAutoUpdate"],"harnessAutoUpdate":false}} // an admin changed workspace settings (D175, D180, D339, D344, D346): base auto-update, the coding agents' auto-update, the turn hold and scheduled jobs as they apply, and the keys the write set (every socket hears it: no partitioned tiles' switch and no imports value rides it — re-read GET /workspace-settings); a terminal window re-reads GET /ws/term/env
{"type":"bus","topic":"res:<scope>/<name>/<topic>","data":…}
{"type":"status","component":"apps/thing",           // a tile reported its condition
 "data":{"level":"error","message":"…","ts":1785…,"transient":false}}
{"type":"tile-changed","component":"apps/thing",     // D349: the tile's own code said its data changed (POST /tile-changed);
 "data":{"keys":["orders"],"deployment":"dev"}}      //   keys absent: anything may have; deployment only for a non-primary one's.
                                                     //   Audience (explicit): who can read the tile (write, for a non-primary
                                                     //   deployment's) and the tile's own principals of that deployment, never
                                                     //   another tile's; with "partition" (a person's partition's) that person
                                                     //   alone. One a second per tile, deployment and partition (merged)
{"type":"term","component":"apps/thing",             // a terminal session of yours was
 "data":{"op":"open|close|rename","id":"…","user":"…"}} // opened/ended/renamed (D73): re-list
{"type":"term","component":"apps/thing",             // an agent session of yours changed state:
 "data":{"op":"status","id":"…","user":"…","status":"waiting_permission",
         "pending":1,"questions":0,"turn":3}}        // its summary, inline — no re-list needed
{"type":"session","topic":"session.<id>","component":"apps/thing", // an agent session event (D74):
 "data":{"seq":7,"ts":1789…,"type":"message.delta","data":{…},"user":"…","id":"<id>"}}
{"type":"deployments","component":"apps/thing",      // the tile's deployment record changed (paused,
 "data":{"op":"record","seq":19,"by":"user:ana",     //   resumed, …): what names the fields
         "what":["liveReload","deployments"]}}       //   ("import": an imported tile's import moved)
{"type":"imports","component":"apps/thing",          // an imported tile (protocol/imports.md): to its
 "data":{"op":"imported","by":"user:ana","deploy":1, //   write audience; the rest of its readers get
         "version":{"commit":"…","subject":"…"}}}    //   {op, source, version} alone, for imported,
                                                      //   updated, settings, detached; ops: imported,
                                                      //   checked, available, installing, updated,
                                                      //   failed, review, held, resumed, settings,
                                                      //   detached
{"type":"deployments","component":"apps/thing",      // a deploy attempt's result or phase
 "data":{"op":"deploy","id":43,"deployment":"main","how":"reload-now","checkpoint":"c:3f2a1c9",
         "result":"running","phase":"build","by":"user:ana","session":"<id>"}}
{"type":"deployments","component":"apps/thing",      // while live reload is paused: files the work
 "data":{"op":"work-tree","changed":3}}               //   tree differs in from the checkpoint
{"type":"deployments","component":"apps/thing",      // the work tree's branch left (or came back to)
 "data":{"op":"branch","deployment":"dev","assigned":"feature", //   the one deployment requires (D131):
         "workTree":"release","related":"qa","paused":true}} //   related is assigned workTree's
{"type":"deployments","component":"apps/thing",      // a non-primary deployment's frames reload once
 "data":{"op":"reload","deployment":"dev"}}
{"type":"deployments","component":"apps/thing",      // a non-primary build of the work tree or restart;
 "data":{"op":"build","deployment":"dev","phase":"error","text":"compiler output"}}  // phase: start | starting (D196: built, its backend starting) | error | ok
{"type":"deployments","component":"apps/thing",      // a seed, reset or restore moved
 "data":{"op":"data","deployment":"dev","busy":"","state":"seeded"}}
{"type":"deployments","component":"apps/thing",      // a non-primary deployment reported its condition
 "data":{"op":"status","deployment":"dev","level":"error","message":"…","ts":1790…,"transient":false}}
{"type":"deployments","component":"apps/thing",      // a notification it held instead of pushing
 "data":{"op":"notify","deployment":"dev","to":"user:bob","title":"…","at":"…"}}
{"type":"prefs","component":"root",                  // one of YOUR pref buckets changed:
 "data":{"key":"layout","writer":"…"}}               // re-read GET /prefs/<key> if you care
{"type":"notifications",                             // your notification inbox changed (D347) — to your own sockets alone
 "data":{"op":"add","ids":["n_…"],"counts":{"unread":3,"needs":1,"important":0,"badge":4},"seq":118}} //   (never a tile's, an admin's, view-as or your agent's): op add | update | state | prefs; protocol/notifications.md
{"type":"delegate",                                  // something about YOUR workspace agent changed — to your own
 "data":{"op":"request","id":"…","user":"<you>"}}    // sockets and your agent's page only (protocol/delegation.md):
                                                     // op request | approval | changeset | state; refetch that list
```

**A tile that doesn't build or start.** Its `reload` always comes before its
`build-error` (and op `reload` before op `build`'s phase `error`): a `reload`
after a failure means that the failure is over. A save's comes before the build.
A build that is asked for (`POST /tile-build`, `bx build`, the coding agent's
`tile_build`, the tile window's Reload now) reloads the pages once the new
version serves, or right before it says that there is none: `build-start`,
`reload`, `build-error`. Several tiles that go live together do the same
([runtime.md](/docs/protocol/runtime.md#several-tiles-go-live-together)). An xbind
from before that sent a failed build's `reload` last.

**Tile deployments** ([tile-deployments.md](/docs/tile-deployments.md)).
Today's types speak only of a tile's primary, whichever deployment it is,
with the bare path; no event ever carries a qualified `component`, and
everything about another deployment rides the `deployments` type, which
names it in `data.deployment`. A save in a tile whose live reload is paused
publishes no `reload` and rebuilds nothing; op `work-tree` reports, at most
once every 2 s per tile and only when the number changed, how many files the
work tree differs in from the checkpoint live reload was paused at (the
state's `workTree.changed`). A save while live reload follows a non-primary
deployment sends op `reload` and op `build` phases for it, and nothing of
today's types. A deploy of a checkpoint — reload now, deploy, promote, roll
back, and the pin that pausing, attaching elsewhere, protecting or
reassigning takes — rides op `deploy` on each phase (`checkpoint`,
`materialize`, `build`, `start`, `swap`) and result (`queued`, `running`,
`ok`, `failed`, `cancelled`), never `build-*`, and never carries compiler
output (op `build`'s `text` does, for a non-primary build, as `build-error`
does for the primary). After a swap that changed the code a deployment
serves, the primary gets one bare `reload`, another deployment op `reload`.
A resume or attach onto the primary builds the work tree with today's
`build-*`; a restart of a non-primary deployment's code sends op `build`. A
reassignment of the primary sends op `record` and one bare `reload`, since the
bare URL now serves other code; a lifecycle change sends the bare `reload` and
op `reload` for each non-primary deployment. `session` names the terminal or
agent session that acted, so its own window can skip the line it would
print. A tile's status also clears when a deploy swaps the code its primary
runs (a deploy emits no `build-start`); a failed deploy leaves it. A
non-primary deployment's tile-report and held notifications ride ops `status`
and `notify`, never `status` or a push. Op `branch` (`branches/1`): a tile
with an assigned branch saw the work tree's branch change — `deployment` is
the one live reload follows (or last followed), `assigned` its branch (`""`
for none), `workTree` the work tree's now (`""` for none), `related` the
deployment assigned `workTree` (`""` for none), and `paused` whether this
save paused live reload on `deployment` (it deployed nothing). A client
offers to follow: attach live reload to (or resume it on) `related`, resume
it on `deployment` once `workTree` is its branch again, or else keep
`deployment` on `workTree` this time (`confirm: "other-branch"`) or add a
deployment for it. Old clients ignore the unknown type.

`prefs` events are per-user and not even admins see another user's: the
bucket's owner's human sessions (browsers, the app) get the events of all
their buckets — `component` names the bucket (`root` = the shell's) — and a
tile principal (frame token, terminal, backend) only its own bucket's, the
reach `GET /prefs` gives it. `data.writer` is the `X-Prefs-Writer` header of
the write when it had one (absent otherwise). The shell skips its own writes
by that id and reloads its layout when another client (the app) wrote it.
A write to a tile deployment's bucket beyond `main` (protocol/workspace.md, `/prefs`) is heard only by
that deployment's own principals, those whose `GET /prefs` reads the bucket:
never by main's frames or the user's human sessions, since today's types
don't speak of another deployment. Main's bucket's events never reach
another deployment's principals. The event is the same, with the bare tile
path.

Non-bus events go to every subscriber, except `prefs` (above), `notifications` (the person's own sockets alone, as `prefs`) and `term` and `session` events
(D97), which reach the session's owner (`data.user`) — their signed-in browsers,
and a shell's terminal token for the sessions on its own tile — and admins
(a `session` event reaches an admin only where they have a pass into that
session: never one that has its person's real home, a home in their
encrypted volume or their saved sign-in — what the session's own routes
refuse an admin, the stream doesn't carry to them; `term` events, which say
that a session exists and its status, still do), nor, for the same reason,
an admin viewing as a person that person's `session` events of a session with
their saved sign-in or an encrypted home;
never a tile (its frame token names the user it runs for, its backend's
token no one: neither follows anybody's sessions). Of a session on several
tiles both carry `data.tiles` (`component` is its first), and both reach its
person and its own tokens alone: no admin, and no other terminal on one of its
tiles ([agents.md](/docs/protocol/agents.md) §Sessions on several tiles) — re-list `GET
/term/sessions` on a `term` one; the id and op are enough to update a tab
bar in place. An agent session also sends `term` op `status` whenever its
summary changes — `status` (starting \| idle \| running \|
waiting_permission \| cancelling \| error \| exited), `pending`
(unanswered permission requests), `questions` (unanswered elicitations),
`turn` (prompts taken, so a turn that ran and finished between two
summaries still shows as a change) — coalesced over a few tens of
milliseconds and never repeated; the last one precedes the `close`. It is
what an inbox follows ("waiting for you", "done") without following each
session's log; `GET /term/sessions/<id>` has the requests themselves. Older
clients that re-list on every `term` event keep working (one more re-list
per change). `bus` events
are delivered only to
the owner and to elements holding a reader grant on the resource.
A `bus` event of a deployment's data beyond `main` carries `deployment`
(`{"type":"bus","topic":…,"deployment":"dev","data":…}`) and reaches admins
and the credentials bound to that deployment's data only — never a
primary-bound principal of the same scope. `term` events (open, rename) of a
session with a named target carry `deployment` in `data`, and those of a
guided sign-in's shell carry `purpose: "signin"` (protocol/terminals.md).
`deployments` events are filtered by the tile and the deployment they name,
at your current level on each delivery. A fact about the tile's primary
reaches everyone who may read the tile: ops `record` and `deploy` (onto the
primary) in their full form only to its write audience (admins, people with
write, the tile's own terminal and agent sessions while their user has
write), and to a non-primary deployment's own frame and backend tokens when
the deploy came `from` it; in a reader form everyone else (`record` with only
the reader view's fields in `what`, sent only when one changed; `deploy`
without `id`, `how`, `from` and `session`). Ops `work-tree` and `branch`
reach the write audience. Anything naming another deployment — ops `deploy`, `reload`,
`build`, `data`, `status` and `notify` about it — reaches only the write
audience and that deployment's own frame and backend tokens: never the
primary's frame token (minted for readers too), never another tile. `status`
events broadcast like the build events (the shell renders each only for tiles
it shows; the `GET /tile-report` snapshot (protocol/tiles.md) is read-filtered per caller).
Slow consumers, 512 events behind, are disconnected; reconnect with backoff
(the bundled clients do).

**Missed reloads.** A page that shows tiles goes on with old pages against new
backends when a `reload` went out while its socket was closed. With `reloads` in
the upgrade's query (empty the first time) every reload, a bare `reload` or a
`deployments` op `reload`, carries `"mark":"<opaque>"` beside its other members,
and the socket begins with `{"type":"mark","mark":"<opaque>"}`. Keep the last
mark you were given and come back with `reloads=<that mark>`: before the `mark`
frame you get the reloads you missed, the last one of each tile (and of each of
its deployments you may hear of), each with its mark, as if they went out now. A tile that
didn't reload meanwhile has none, so nothing reloads for a connection that was
only lost for a moment. A mark lives as long as this xbind: one from before its
restart gets no reloads, only a new mark. Other events aren't kept: read again what
you hold from them. An xbind that doesn't know `reloads` ignores it and sends no
marks. `web/events-socket.js` does all of this for `<bx-frame>`, and the app for its
tiles, whose socket is closed whenever it is in the background.

**Lighter and fewer events** (D416). A subscriber says at the upgrade what it
is spared; without either parameter every frame is as it always was, and an
xbind before D416 ignores both.

- `images=ref`: `session` events come without the bytes of the pictures in
  them, each named by a reference instead, to be fetched when it is drawn
  ([agents.md](/docs/protocol/agents.md), "Images a call answered with"). One
  screenshot is otherwise a frame of about 2.8 MB.
- `skip=<type,type>`: events of those types aren't sent — `skip=session` for a
  client that follows its one session with `follow=1`, `skip=log,build-start`
  for one that shows no builds. A type xbind doesn't know is no error. What is
  skipped doesn't count towards falling behind either.

**Partitioned tiles** ([partitions.md](/docs/partitions.md)). An event that
belongs to a person's partition carries `"partition":"user:<id>"` — a `bus`
event in that partition's data, that partition's `status`, runner and
partitions events — and reaches only that partition: the person's own
sockets and the tile's credentials acting in it, never admins' (there is no
blanket admin pass for them), another person, another tile or view-as. A
`bus` one still needs the reader grant. A `bus` event on a partitioned
scope's own (not shared) bus that the global instance published carries
`"partition":"global"` and likewise reaches only subscribers acting in the
global instance there, with no admin pass. `term` and `session` events of
a partitioned tile reach only the session's person (their browsers, and
their terminal on the tile): admins don't receive them there. Events
without `partition` — every event of a tile that isn't partitioned, a
shared bus's, and the global instance's others — are delivered as above;
a partitioned scope's shared bus reaches another tile's credential acting
in a person's partition only while that person can read the scope.
