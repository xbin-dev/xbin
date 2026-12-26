# webhooks — public webhook URLs for agents

Each **hook** is a public URL, `/hook/<id>`, checked by its secret. Each
delivery is pushed to the agents this tile is bound to as an event, and runs
their matching **triggers** (the agent template, D87). Anything that can POST
can use a hook: GitHub, a CI, a monitor. The data comes from outside, so it
is marked `public`, and only triggers allowed to take outside data run on it.

## Setting it up

1. **Bind it to the agents** it feeds (their `inbox` provide):
   `bx bind apps/webhooks agents=apps/agent` (more agents: `--add`).
2. **Publish the hooks.** Only `/hook/*` is public:
   `bx expose apps/webhooks hooks=apps/traefik --host hooks.example.com`
   (or `hooks=runtime` behind your own TLS).
3. **Make a hook** on the tile's page. Its name is the topic its events
   carry; with *topic from* set, the topic becomes `<name>/<value>`.
   Choose token or HMAC; the secret is shown once.
4. **On the agent**, make a trigger: *a tile bound to this agent pushes*,
   `apps/webhooks`, topics starting with the hook's name, data class
   *public*. A push nothing takes shows on the agent's Automations page
   with *Create a trigger*.

## The hook endpoint (public)

`POST /hook/{id}` takes a body of at most 256 KB and one of:

- **token:** `?token=<secret>` or `Authorization: Bearer <secret>`;
- **hmac:** `X-Hub-Signature-256: sha256=<hex HMAC-SHA256 of the raw body>`,
  as GitHub sends it. The header and prefix are the hook's.

| Status | Meaning |
|---|---|
| 202 | An agent took it. |
| 401 | Bad token or signature. |
| 404 | No such hook, or no agent has a trigger for it. |
| 413 | The body is too large. |
| 503 | An agent is halted or unreachable, or none is bound: retry later. |

The event sent to each agent (`POST /adapter/event`, docs/agent-inbox.md):

- `eventId` is `<hook>:<the id the hook reads>`: from a header
  (`header:X-GitHub-Delivery`) or a JSON key (`json:id`), else a hash of the
  body. The same delivery never runs a trigger twice.
- `topic` is the name, plus `/<value>` from `topicFrom`
  (`header:X-GitHub-Event`, `json:action`).
- `data` is the JSON body (or `text`, for other bodies).
- `dataClass` is `public`.

## A partitioned agent

An agent may be partitioned — one instance per person, plus a global one;
new copies of the agent template are, by default
([/docs/partitions.md](/docs/partitions.md)). This tile isn't: it holds the
hooks, their secrets and one public URL for everyone. Nothing changes here:

- **Deliveries reach the agent's global instance** (every call from a tile
  that isn't partitioned does). Its **team** triggers run there, as without
  partitions. A person's **private** push trigger is registered there too
  (name, source, match — never its instructions), and a delivery it takes
  is handed to that person's partition by partition mail, which runs it.
- **The answer means "taken", not "run".** The agent answers once the event
  is stored or handed on, so a hook's `202` may come before the person's
  partition has run it (their partition starts when they use the agent; a
  hand-off waits for it). `404` (no trigger, team or private, takes the
  topic) and `503` (the agent is halted or unreachable: retry) mean what
  they meant; the same delivery sent again still runs nothing twice.
- **A private push trigger needs a `match`** (400 without one), and one
  that doesn't overlap anyone else's on the same source — neither a prefix
  of the other (409): nobody can quietly take every hook's deliveries. Team
  triggers are made by the agent's managers, as before.
- **Binding** it to an agent is an ordinary (global) bind, made by whoever
  may bind today — an admin, an org admin within their org, a personal
  tile's owner to what they own. A personal bind doesn't apply: this tile
  isn't partitioned, so it has one wiring for everyone. A partitioned agent
  without a global instance can't be bound (409).
- **Who sees a delivery.** A hook's body is public data from outside; it
  passes through this tile, which keeps it for a while where someone switched
  that on (*What is kept*, below), and the agent's global instance on its way to a person's
  partition. This tile's writers and the agent's are in the trust base of
  whoever's trigger takes it.

## What is kept of a delivery

Deliveries come while nobody looks, and the backend stops between them. So
the tile lists the last 50, for 7 days, in its kv
(`res:apps/webhooks/state`): when, at which endpoint, what came of it, the
sender's `User-Agent` and the size.

**What a sender sends is written down only where someone switched it on**:
`PUT /config {"keep": true}`, *Keep what comes in* in the app; off until then,
for a tile that was there before the switch too. While it is off:

- nothing of a body, a header (`User-Agent` apart) or a query reaches the kv,
  nor what an endpoint reads out of them: the topic's second half, the event
  id, the body's hash. The list has those until the backend stops, as before;
- a delivery is listed with `kept: false`, can't be looked into and can't be
  sent again. *Send a test* works.

Once it is on, for what comes from then on:

- its headers, its query and its body are kept (a body up to 64 KB; a larger
  one isn't), with a line out of it in the list;
- **never a credential**: not the token, the signature, `Authorization`,
  cookies, nor any header or query key whose name says it is one;
- **a refused delivery's body is never kept** (a wrong token or signature),
  and an endpoint's refusals in a row are one line that counts them: anyone on
  the internet can make those;
- **it is for people with write access to this tile**, who could read it in
  its code as well. Anyone else who opens the page gets the list without it;
- past its time or its number it is erased, when the tile next runs.

**Switched off, all of it is erased at once**, before the call answers; an
erasing cut short is finished when the backend next starts.

## Routes (the tile's own page; admin, changes need write access)

| Method & path | Body | Purpose |
|---|---|---|
| `GET /hooks` | — | `{hooks, deliveries: [last 50, oldest first], agents: [bound], host: the public host last seen, keep, mayChange}`, under an ETag. A delivery is `{id, at, hook, topic?, eventId?, status, result, from?, size?, summary?, kept, test?, again?, count?}`: `summary` is a line out of the body and `kept` says its content is here (both only while `keep` is on, for who may read it), `count` how often a hook refused in a row. |
| `POST /hooks` | `{name, id?, agent?, auth: token\|hmac, sigHeader?, sigPrefix?, eventIdFrom?, topicFrom?}` | Make a hook. Answers `{hook, secret}`; the secret is shown this once. |
| `PUT /hooks/{id}` | `{enabled?, name?, agent?, eventIdFrom?, topicFrom?}` | Change a hook. |
| `POST /hooks/{id}/rotate` | — | A new secret, shown once. The old one stops working. |
| `DELETE /hooks/{id}` | — | Remove a hook and its secret. |
| `POST /hooks/{id}/test` | `{event?}` | A delivery made here, marked `test`: the hook's topic (with `/<event>`) and `{"test": true, …}`. It goes where a real one goes. Answers `{delivery}`. |
| `PUT /config` | `{keep}` | Whether what senders send is written down (*What is kept*): on for what comes from now on, off erases what is there. Answers `{keep}`. |
| `GET /deliveries/{id}` | — | `{delivery, headers: [{name, value}], query, data \| text}`: what was sent; only `delivery`, with `kept: false`, where it isn't kept. 403 without write access. |
| `POST /deliveries/{id}/again` | — | The same event once more. One an agent took gets an event id of its own, so it runs again; one that failed keeps its id, so an agent that did take it doesn't run it twice. Answers `{delivery}`; 409 when its hook is gone or its content isn't kept. |
| `GET /agent-triggers` | — | Each bound agent's push triggers for this tile. |

## In the app

`native.js` shows the endpoints, then the deliveries as an inbox: what came
and from which endpoint, a mark and a word where it wasn't delivered. One
opens with its body, its headers and **Send again**, or says that they aren't
kept, with the button that has them kept from now on (the menu on the list
switches it off again); an endpoint with its
address, the triggers that take what comes, and **Send a test**. `card.js` is
its card. The backend says when something came in (`xbin.TileChanged`).
