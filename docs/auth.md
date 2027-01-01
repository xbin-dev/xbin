# Auth: identities, roles, grants, vault

xbin has two planes with different rules:

- **Editing plane** — terminals, `bx`, git. Full *filesystem* access to the
  component being edited; the shell's API token, though, is **scoped to the
  tile the terminal is opened on** (docs/overview/09-terminals.md). Owner-
  privileged automation lives on the host (`.xbin/token`).
- **Runtime plane** — running elements (backends and their frontends).
  Default-deny: an element can call exactly its own API plus whatever it was
  granted. Terminals follow the same identity model, so this page covers all
  of it.

## Who is calling? (principals)

| Principal | How it authenticates | Typical `X-XBin-From` |
|---|---|---|
| Owner (you) | login cookie, or `Authorization: Bearer` with the owner token | `owner` |
| A user, in the native app | an app session as `Authorization: Bearer` — device-key login, or the app's password / SSO sign-in (§Device login) | the same as their browser session |
| Element backend | per-generation instance token over the gateway socket (`XBIN_GATEWAY` + `XBIN_TOKEN` env — the SDK's `xbin.Client()` handles it) | `apps/email` |
| Element frontend | **frame token alone** (`xbin.fetch`/`xbin.ws` attach it; tile frames are sandboxed — no cookie reaches them) | `apps/email` |
| Terminal shell | per-session terminal token (`$XBIN_TOKEN` in the shell) | `apps/email` — the tile the terminal is opened on, **not** the human driving it |
| A person's workspace agent | **delegation**: the instance token of that person's partition of a sealed xbind component, sent as `Authorization: XBin-Delegate …` on the gateway socket (§Delegation) | `user:<id>`, with `X-XBin-Agent` |
| Scheduler | internal | `xbin/cron` |
| Bus push delivery | internal | `xbin/bus` (docs/resources.md §bus) |
| Public visitor | none — anonymous traffic through a **published endpoint** (docs/ingress.md) | `ingress` |
| An LLM key's holder | `Authorization: Bearer xbl_…`, on the LLM connector's routes only (§The LLM connector) | — (it calls no tile) |

Callees never verify any of this themselves: xbind strips inbound
`X-XBin-*` headers, `X_XBin_*` and any other spelling too, and injects the
verified `X-XBin-From` and `X-XBin-Role`. If those headers are present, they're true.

A tile's backend, frontend and terminal/agent credentials each act in one
**deployment** of the tile (§Tile deployments below): the backend
generation's, the document's, the session's target (or the primary, for a
session that follows it). What other tiles and grants see stays the tile
path; a call from a deployment that isn't the tile's primary also carries
`X-XBin-Deployment: <name>`, stripped inbound like every `X-XBin-*`.

**The driving human is attributed too (D29).** When a signed-in user is
behind a call — directly, or riding the tile's own frontend (frame token) or
terminal — xbind additionally injects `X-XBin-User: <id>` and
`X-XBin-User-Level: read|write|terminal` (the user's level on the *target*
tile). Absent for automation, cron, and the bootstrap owner token. This is
how a backend tells *who clicked*: a frame call from the tile's own UI runs
at the tile's full self-role, so an app with mixed-trust viewers should gate
mutating endpoints on the attributed level — the SDK's
`xbin.Caller(r).UserCanWrite()` does exactly that. One exception, on
partitioned tiles only ([partitions.md](/docs/partitions.md)): a call from
one of a person's partition's credentials to the tile's own global instance
(`?xbin-partition=global`) carries that person — the partition's backend's
calls included — and its `X-XBin-Role` is clamped to their level (`reader`
or `writer`), never the self-role. A credential the tile
keeps past the call (an SSH key a person registered on its page) is checked
again at each use: the tile's backend asks `GET /api/xbin/access/<user>`
(`xbin.AccessOf`) for that person's level on **itself** now — none once
they were removed or disabled. It answers about the calling tile only, and
only its backend asks.

**The `ingress` principal** is structural, not a credential: it enters only
on the separate ingress listeners (never the authenticated routes), reaches
exactly ONE tile — the one whose owner-approved binding published the
hostname — and only the paths that tile's manifest declared public
(`exposes.…paths`, default-deny; traversal resolved before matching). It
carries no role, can't call `/api/xbin/*` or any sibling tile, and the
workspace session cookie is stripped before it reaches the backend. The tile
owns any app-level auth on its public routes; a workspace/org policy row can
deny `ingress` for a set of tiles outright (see policy ceiling below).
`ingress` is a reserved name — no component can produce that `From`.

**Frame tokens** are a tile frontend's *only* credential. Tile frames run in
a **sandboxed opaque origin** (iframe `sandbox` + a CSP `sandbox` header, so
direct-tab opens are confined too): no parent/sibling DOM access, no
localStorage/IDB/cookies, no ambient session cookie on requests — and where
the browser supports it the frame is additionally `credentialless`. The
injected short-lived token therefore both attributes and authenticates the
request, cookie not required (renewal at `/api/xbin/frame-token` works
cookie-less for the tile's own component). **A frame token is bound to the
login that opened the tile** (D93): it names that session's credential
generation, renewals keep it, and it stops working the moment that login
ends — sign-out, expiry, revoking the device, "sign out everywhere",
disabling the user, or (for frames the bootstrap token opened) rotating the
owner token. A tile in use keeps its login alive: its renewals and requests
count as the session's activity (the 12 h idle window slides; the 30-day cap
since sign-in still ends it). An **xbind restart** still signs everyone out,
but tiles already open keep working until their login would have expired —
xbind remembers which logins were live (never their credentials,
`.xbin/frame-gens.json`). A tile open in an admin's view-as session stays
read-only with it. Tokens minted by an older xbind verify until they expire
and renew into bound ones, so pages left open across the upgrade keep
working. Frontends never parse the token; a renewal that 401s means the
login ended — reload the page (it signs in again). **Every renewal asks the
person's level on the tile at that moment**: a page somebody left open after
they lost the tile renews nothing (403), and its token ends within 15
minutes. (Not the shell's: it is every signed-in person's page, whatever
their levels.) What a terminal or agent session's token mints for its own
tile (a page `bx` or the agent's browser opens) ends with that session.
**What stays open is asked again every minute**: a WebSocket to a tile, the
event socket, a terminal's, a call that runs on. It ends when the sign-in,
the session or the account it was opened with is over, or its person may no
longer open the tile (sit at the terminal, for `/ws/term`). A frame token also names
the tile deployment its document belongs to: a person gets one only for a
deployment they may open (read for the primary, write for any other), a
tile's own credential only for the deployment it is bound to, and the
one-tree navigation rule below holds only between primaries. Server-side, a **Fetch-Metadata
gate** drops the session cookie from any request showing the opaque-origin
fingerprint (`Sec-Fetch-Site: cross-site` on a non-navigation, or a non-GET
navigation to `/api/*`/`/ws/*`), so a tile that omits its token and
raw-fetches does **not** become the human — it 401s. Consequence for your
frontend code: **use `xbin.fetch()` for anything beyond your own API.** A raw
`fetch` to another element 403s, and it can't ride the cookie either.
Per-tile READ gates (the `/c/` static plane) follow the DRIVING USER's access
on element principals — an element reaches its own tile's files always, but
one tile's frame token cannot read another tile's source past its user's
RBAC, and an unattributed backend token is self-only. A tile document's
injection mints the frame token only for a human or for that tile itself
(its own frame token, including an `xbin.window` sub-path's) — never for
another tile's principal fetching the document, which could otherwise lift
the other tile's token (and its grants) out of the HTML. The one exception
is a **navigation** within one tile tree — a multi-page tile moving its
frame between its own pages when a sub-page directory holding `index.html`
is registered as a nested component: the initiator can't read the document
it navigates to. Because a non-browser client can replay a page's token
with navigation headers, it also needs everyone who can write the page
navigating to be able to write the target (a parent's writers write its
whole tree): someone granted write on a nested page *alone* doesn't make
that page able to reach its parent's or a sibling's token. Another tree's
page opened or framed with `xbin.url()` gets none. Tile subresource loads
(JS/CSS/images — `Sec-Fetch-Dest` script/style/image/font/media/worker,
never documents or fetch) are authorized credential-less by the opaque-origin
Fetch-Metadata fingerprint — sandboxed frames strip cookies *and* the
Referer, so that's the only signal — **plus a recently-authenticated source
IP**: the fingerprint is spoofable by any non-browser client, so xbind also
requires a successful auth from that IP within the last hour (browsers are
unaffected — a tile's subresource loads always follow its authenticated
document load from the same IP; drive-by scanners with no login get 401).
Source is still no place for secrets. That credential-less rule is the
**legacy** mode; the strict modes that replace it are below (*Tile asset
gating*).

**Path tickets** (D135) are a tile page's credential for a document it
frames from its own backend in an opaque-origin sandbox — the agent
template's live preview of a server in a coding sandbox, and the file
downloads a report's links make in its static preview (D207) — whose relative
loads carry neither the frame token nor a cookie. The page mints one with
its frame token (`POST /api/xbin/path-tickets {path}`) for a **prefix of its
own tile's API**, and `/api/~<ticket>/<p>` reaches `/api/<tile>/<prefix>/<p>`
as the page's frame principal — and nothing else: no other route of the
tile, no other tile, no `/api/xbin`, no `/ws` (a `.`/`..` segment is 400).
The framed content may read the ticket from its URL; all it holds then is
the prefix it already is. A ticket is an HMAC under the workspace secret
with a purpose tag of its own (it never verifies as a frame, asset or
tile-origin credential, nor they as it), binds the tile, the person, the
login's generation (it dies with the login), the deployment and a view-as
session (it stays read-only), expires after 12 hours, needs the person to
still read the tile at every use, and works only from an address that
signed in within the last hour — as the `/c/` subresource rule — so a
ticket the page sends elsewhere is no use there. On a tile origin only that
tile's tickets are served, and whatever a ticket reaches answers with
`Content-Security-Policy: sandbox allow-scripts allow-forms` (xbind's,
whatever the backend sets).

**Chrome is the exception.** Components that must act as the signed-in human
run unsandboxed and keep the cookie: the shell itself (root, shell), the
shipped `tiles/organisations` (it raw-fetches as the user by design), and
components with `"chrome": true` in xbin.json **that a workspace admin
approved** (D118). The flag alone is only a request: a tile's xbin.json lives
in its own directory, which its terminal users and their coding agents can
write, and an unsandboxed tile acts as whoever opens it — admins included. A
tile that asks without an approval runs sandboxed like any other;
`/components` marks it `chromeRequested` and `bx doctor` lists it. An admin
approves with `bx chrome approve <tile>` (or `PUT /api/xbin/chrome`),
withdraws with `bx chrome revoke <tile>`, and sees requests and approvals with
`bx chrome`. Approvals live in `data/users.json`, never grantable. Approve
only a tile whose every writer you would trust with your own session.

### Tile asset gating (`--tile-assets`)

Decision: D95. The rule the strict modes enforce: **a user loads a tile's files — HTML,
JS, CSS, images, fonts, data, anything under `/c/<tile>/` — only if that
user can read that tile.** Every request carries a credential proving
(user, tile), is checked against **live** access (the user exists and is
enabled, their access to that tile stands) on every request, and is refused
otherwise — no IP or Fetch-Metadata heuristic. The daemon flag
`--tile-assets` (env `XBIN_TILE_ASSETS`, [config.md](/docs/config.md))
picks how browsers carry that credential:

| Mode | How a tile's files are credentialed | Needs |
|---|---|---|
| `legacy` (default **this release**) | the credential-less rule above: a sandboxed frame's subresource loads pass on the Fetch-Metadata fingerprint + a recently signed-in source IP | nothing |
| `tokens` | the injection adds `<base href="/c/~<asset-token>/<tile>/<dir>/">` and remaps `/c/<tile>/` in the import map: **relative** URLs (and everything they load in turn) carry a path-scoped *asset token* | relative asset URLs ([elements.md §Asset URLs](/docs/elements.md)) |
| `origins` | each tile's frontend runs on **its own origin** `t-<id>.<tiles-domain>`; a cookie set there (in exchange for a one-time ticket, on the first navigation) carries every load — relative *and* absolute | `--tiles-domain` (same-site with `--external-url`), wildcard DNS + a wildcard TLS certificate, HTTPS |

**The asset token** (tokens mode) is an HMAC distinct from frame tokens,
bound to (user, the tile whose document minted it, credential generation,
7-day expiry). It authorizes **only non-document static files** of tiles its
user can read — checked live for the minting tile *and* the tile loaded, so
a tile tag-loading another tile's asset works exactly when the user can read
that tile. It never serves HTML, directories, workspace chrome or anything
navigated to as a document, never authenticates `/api`, and never yields a
frame token. It is visible to the tile's own JS (in `document.baseURI`) —
which already holds its frame token, a strictly stronger credential; a
copied token reads at most static files the user may read. **An asset
token is bound to the same login as the document's frame token** (its
credential generation): it ends with that login — sign-out, expiry,
revoking the device, *sign out everywhere*, disabling the user, rotating
the owner token for documents the bootstrap token opened — and also when
the user loses read on the tile, or after 7 days.

**Tile origins** (origins mode): `<id>` is a keyed hash of the tile path —
stable per workspace, non-reversible, so tile names never reach DNS, SNI or
certificate logs; `/components` reports each tile's `origin`. The shell
frames the tile's workspace URL; the workspace answers the navigation with a
redirect to the same path on `https://t-<id>…`, the tile origin keeps an
exchange state in a cookie of its own (`__Host-xbin_tstate`) and sends the
browser back to the workspace with it, and the workspace redirects to the
tile origin with `?xbin_ticket=<ticket>` — a one-time, two-minute ticket
**bound to the browser session and to that state**. The tile origin redeems
it (the state must be this browser's — a ticket minted from someone else's
session, planted by a sibling tile's page, is refused; its tile must be
that origin's, the session still live, the user still able to read the
tile), sets the tile cookie `__Host-xbin_tile` (`HttpOnly; Secure;
SameSite=Strict`, host-only, `Path=/`) and redirects to the same URL
without the ticket. When the tile origin's cookie is already bound to the
browser's session, the round trip ends at the first hop. The cookie lives exactly as long as that
browser session: sign-out, *sign out everywhere* or the session expiring
end it on the next request, and it never outlasts the session's own
lifetime (it slides 12 h while in use). (Changing a password ends no
session — use *sign out everywhere* for that.) The frame token the tile's
document gets on its origin, and every renewal of it there, is bound to the
same browser login, so it stops with the cookie; a request that carries a
live token next to a dead tile cookie is refused. A view-as session's tile
stays read-only on its origin, cookie or token. On that origin `/c/` is authorized per
request for the cookie's user (another tile's files load when the user can
read that tile — as sandboxed non-documents, never as a page running on
this origin), and `/api` and `/ws/events` act as the tile's frame principal;
the tile cookie is stripped before a request reaches a backend, and nothing
on the origin's `/api` may set cookies. Sibling tile origins are
*same-site*, so the cookie alone is honoured only for requests from the
origin itself (a sibling may navigate to the tile's pages, never fetch, post
to or open a socket on its API), and the tile's pages carry `frame-ancestors
'self' <workspace>`: only the shell (and the tile itself) may frame them.

Each **tile deployment** has an origin of its own: `main`'s is the tile's
`t-<id>`, any other deployment's another `t-<id>` derived from the tile and
the deployment's name, so its localStorage and IndexedDB are its own
whichever deployment is primary. The bare `/c/<tile>/` goes to the primary's
origin, `/c/<tile>+<name>/` to that deployment's; on a deployment's origin
both `/c/<tile>/…` and `/c/<tile>+<name>/…` serve it and `/api/<tile>/…`
acts as that deployment's tile principal. A non-primary deployment's origin
needs write access on the tile, checked on every request; its ticket and
cookie are the `x2`/`c2` forms, which an older xbind refuses.

Who starts a navigation to a tile page on the workspace decides how it
continues: the shell, a chrome page or the user (typed, a bookmark) get the
redirect; a link from another site (chat, mail) or a top-level open from
another tile gets a one-line same-origin page that continues there (it
can't be framed) — and no tile document is ever served on the workspace
origin to a browser. Because tile origins are same-site with the workspace,
the workspace **ignores its session cookie on requests a tile origin
starts** — any same-site request except a top-level navigation, a request
whose `Origin` is on the tiles domain, one whose `Referer` is and isn't a
navigation — just as `SameSite=Lax` kept it from legacy's cross-site tile
frames; so one tile can't frame another tile, the shell or `/logout`
authenticated. (One exception: a tile moving its own frame to one of its
nested components' pages — which live on their own origins — is recognised
by its `Referer`.) Chrome documents are framed only by the workspace itself
(`frame-ancestors 'self'`). The session cookie becomes `__Host-xbin_session`
in origins mode (browsers refuse that name from a tile origin's
`Domain=`-scoped `Set-Cookie`), so **switching to origins mode signs every
browser out once**; serve the workspace and the tiles domain over HTTPS —
on plain HTTP (other than `*.localhost`) neither prefix is available.

The frame stays sandboxed but gains `allow-same-origin` — the separate
origin is now the isolation boundary — so each tile gets **its own**
`localStorage`/IndexedDB (none of it shared with other tiles or the shell),
and browsers can give each tile origin its own process. A navigation on a
tile origin to anything that isn't that tile's — `/login`, `/docs/`,
another tile's page — goes to the workspace origin (so links a tile builds
from `location.origin`, which is now its own origin, still land); a
top-level tile page whose cookie expired refreshes it once through the
workspace, a framed one asks for a reload from the workspace. Chrome stays
on the workspace origin with the session cookie. Dev: run the shell at
`http://xbin.localhost:PORT` with `--external-url http://xbin.localhost:PORT
--tiles-domain xbin.localhost` (browsers resolve `*.localhost` to loopback
and treat it as secure) — plain `localhost` has no parent domain, so its
subdomains are other sites and the cookie would be third-party.

**Every mode** serves a sandboxed tile's non-document files (anything but
`.html`/`.htm`, in any letter case) with `Content-Security-Policy: sandbox`
— inert as a subresource, scriptless if opened directly or framed (an
`<iframe>`/`<object>` of it), so an SVG, an
`.xhtml` page or an extensionless HTML file can't run tile-written script as
the workspace origin (PDFs excepted: browsers won't render them sandboxed).
And no mode follows a tile's symlink to xbind's own files: in `legacy` a
symlink may still point at another tile — and what it reaches is served
only to who may read *that* tile, by that tile's own gate, as its own URL
is — but one resolving outside the
workspace or into `.xbin/`, `data/` or `homes/` answers 404 (checked on the
very file served, so a symlink swapped in mid-request can't win); a FIFO or
device answers 404 without blocking.

**Both strict modes** also re-check a tile's own frame token against its
user's live access, and open files beneath their tile only — a symlink
leaving the tile answers 404, and the tile's directory is itself reached
without any symlink (a nested component swapped for a link answers 404
before a rescan notices).

**Rollout.** This release ships both mechanisms, the detection (`GET
/api/xbin/tile-assets`, `bx doctor`), the codemod (`bx fix assets <tile>`)
and xbin-client's diagnostics, with `legacy` still the default. The **next
release removes the credential-less rule** (the default becomes strict; an
absolute `/c/` URL in markup or CSS, and `inject: false`, stop working under
tokens mode) — see [compat.md](/docs/compat.md). The native app never used
the credential-less path (it attaches the frame token to every request).

## The LLM connector

xbind's built-in LLM connector ([llm.md](/docs/llm.md), D226) serves
OpenAI-compatible routes under `/api/xbin/llm/v1/`. Who may call them, and
who a call is metered to, comes from the credential xbind verified — never
from a header or the request body:

- **A person** (session, app or device bearer, the owner token) is admitted
  by the workspace's people switch: `admins` (the default), `everyone`,
  `nobody`. Their calls are metered to them. A person's call that names a
  tile (`X-XBin-LLM-Tile`, the tile window's assistant, D287) is admitted
  instead when they have **terminal** level on that tile and agent
  sessions are offered the connector — what their agent session there
  could do — and is then the tile's call for them: metered to both, held
  to the tile's orgs' model rules. The header is a request xbind answers
  from the person's own levels, never an identity: one that doesn't
  admit changes nothing, and the call is never metered to that tile.
- **An element principal** — a tile's backend, frame, terminal or agent
  session — is default-deny, as everywhere: it is admitted only when one
  of the tile's `openai` slots is **bound to `xbin:llm`**, the connector's
  binding ref. The binding is the authorization and is asked on every
  call; only a workspace admin makes it (an org admin or a personal tile's
  owner can't: the calls spend the workspace's quota). No grant, role or
  `xbin:` capability stands in for it, and a tile driven by an admin gets
  nothing extra. The call is metered to the tile and to the person acting:
  a partition's person, the person driving the frame or session, nobody
  for a backend that isn't a person's partition. The binding is the tile's
  primary's: a credential bound to a non-primary deployment uses it by the
  tile's edge policy (§Tile deployments, the edge policy) — read-clamped
  by default: the model list and status, no calls.
- **The settings** (`/api/xbin/llm/config`, `/upstreams`, `/quotas`) are a
  workspace admin's — their own sign-in, the owner token, or the admin
  console (`xbin:admin`); usage is read by the person it is about or an
  admin, never by a tile's credentials. Changes are in the audit log;
  model calls are metered, not audited.

### LLM keys

An **LLM key** (`xbl_…`) is a narrow credential for those routes and
nothing else, made so a coding CLI in a terminal, an agent session or a
sandbox can reach the workspace's models without holding the tile's API
token: such tools keep their environment on disk, and some send whatever
key they hold to their vendor. A key names the person its calls are metered
to and the tile it was made for, expires, and can be revoked; xbind keeps
only its hash, in memory (keys don't outlive xbind, like the sessions they
are for).

- It rides `Authorization: Bearer`, where OpenAI clients put theirs.
- On `/api/xbin/llm/v1/…` a live key admits the call; a dead one is `401`
  in OpenAI's error shape.
- Anywhere else a request presenting one is `401`, whatever other
  credential it carries. A key can't read the connector's settings or
  usage, mint anything, or reach a tile.
- A key stands only as long as what it was minted under, asked on every
  call: its person exists, is enabled and can still open the tile it was
  made for; a key minted under a tile's binding to the connector also
  needs the tile still bound. Signing a person out everywhere, disabling or
  deleting them, and removing such a binding end the keys as well.
- The worst a leaked key does is spend its person's LLM quota until it
  expires or is revoked.

Who gets one ([llm.md](/docs/llm.md) §Coding agents and terminals):

- **A terminal or an agent session**, from xbind, when the workspace's
  connector is offered to it: minted as the session opens, for the person
  who opened it and its tile, revoked when the session ends (a restarted or
  resumed session has a new one). It is never the session's terminal
  token, and an agent session's is in the agent's own environment only. A
  session that targets a deployment other than the tile's primary gets a
  key that names it; the key is the person's, not held to the edge policy
  the deployment's own backend is.
- **The backend of a tile bound to `xbin:llm`**, for a coding tool it runs
  in a sandbox: `POST /api/xbin/llm/keys` with its own credential (an
  instance or partition token; the SDK's `xbin.LLMKeyFor`). The key is for
  the person that credential acts for — a partition's person, nobody for a
  backend that serves everyone — exactly who the backend's own calls are
  metered to; naming anyone else is `403`. It lives a day at most (its
  backend renews a longer run's), names the backend's deployment and is
  held to the tile's edge policy for it on every call. A person's sign-in,
  an LLM key, an unbound tile — and the tile's **frame, terminals and agent
  sessions** — mint none: a token a browser or a shell holds must not
  become a key that outlives it. A tile holds at most 64 live keys for one
  person and 512 in all.

A sandbox made by a sandbox manager has no route to xbind. One created
with the connector asked for (`net.llm`,
[sandbox-manager.md](/docs/sandbox-manager.md)) reaches **the LLM-only
listener** at its gateway: the three model routes for an LLM key, and
nothing else of xbind — no other route exists there and no other
credential is read.

## Roles and grants

The callee declares roles (manifest `expose.roles`, descriptions mandatory);
the caller requests them (`uses`); the owner approves cross-scope requests
once; xbind enforces at every call.

```jsonc
// callee: apps/calendar/xbin.json
{ "expose": { "roles": {
    "reader": "Read events and calendars",
    "writer": "Create and modify events" } } }

// caller: apps/email/xbin.json
{ "uses": [ { "target": "apps/calendar", "role": "reader" } ] }
```

- **Same scope → auto-approved.** A scope is one app; its parts trust each
  other. The `uses` entry itself is the grant.
- **Cross-scope → pending** until approved in the root page's grants panel
  or `bx grant apps/email apps/calendar:reader`. Grants live in the
  workspace `xbin.json` — a visible, git-diffable capability table. Revoke:
  panel, or `bx grant --revoke …`. Approving a grant reloads the affected
  caller's frame automatically, so a frontend that was 403'ing retries
  against the new permission without a manual refresh.
- **Automated agents cannot self-approve cross-scope grants — enforced.**
  Approval is the owner's human-in-the-loop decision. An agent's terminal
  token is scoped to its tile, so `bx grant` (like every admin endpoint)
  403s from inside a tile terminal. Agents declare `uses` and leave
  cross-scope (and `xbin:*`) grants pending for the owner to approve in the
  grants panel. (AGENTS.md restates this for in-workspace agents.)
- **Role names**: `reader` / `writer` / `admin` are the convention and imply
  each other downward (`admin ⊃ writer ⊃ reader`). Custom names are
  exact-match unless the callee's manifest declares `implies`. On a `bus`
  resource, `subscriber`/`publisher` are aliases for reader/writer.
- The **owner passes every check as `admin`** — the root UI, and curl with
  the host-side owner token, are never blocked. (A *terminal's* `$XBIN_TOKEN`
  is not the owner — it's scoped to the terminal's tile.)
- **Sandbox capability targets** (under `--isolate`): besides components and
  `res:*`, `uses` can request `net:*` egress (`docs/isolation.md`) and `gpu:*`
  GPUs — `gpu:all` / `gpu:<index>` / `gpu:<uuid>` (`docs/overview/06-authorization.md` §Reserved capability targets). Same
  owner-approval flow; ungranted means the sandbox gets no egress / no GPU.
- **`code:<component>`** (one component) / **`code`** (all components) —
  read-only access to another component's **source**: its files + git
  log/diff via `/api/xbin/code/*`, `/api/xbin/git/{log,diff}`, and plain
  file reads over the static plane (`/c/<comp>/<file>` — element principals
  only; served HTML never carries the target's frame token). The runtime
  equivalent of what a workspace terminal sees read-only. Request
  `uses {target:"code:apps/x", role:"reader"}` for one, or
  `{target:"code", role:"reader"}` for **every** component (tooling — linters,
  stats, search — that must scan the whole workspace without re-granting per
  component). Owner-approved like any grant; a component always reads its own
  source, admin reads any, and a person reads the source of any tile they
  have read on (the tile window's Files and Changes; their terminal shows
  them the same). Powerful — it exposes everything in the
  target's tree except `.git` internals / `node_modules` / `data`; `code`
  (all) even more so. Grant deliberately.
- **`cap:net-admin`** — a **net-provider** tile (a router/firewall/VPN that
  splices other tiles' egress; `docs/overview/11-interfaces.md`) builds its own dataplane
  — routing tables, `ip_forward`, `AF_PACKET` sockets — which needs the
  network-admin capabilities (CAP_NET_ADMIN, CAP_NET_RAW, CAP_NET_BIND_SERVICE)
  the sandbox otherwise drops from every backend. Request
  `uses {target:"cap:net-admin", role:"writer"}`; **admin-only to approve**
  and it lands pending on import. Without it the provider's gate setup fails
  with "operation not permitted". A workspace/org policy `net` deny
  (`docs/overview/07-users-orgs.md`) strips it, and it stays confined to the tile's own network
  namespace (the caps don't reach the host). Grant deliberately.
- **`cap:containers`** — a **container-host** tile (rootless podman/docker
  inside the tile; `docs/changes/2026-07-14-container-tiles.md`) keeps its user-namespace
  capabilities and gets only a minimal seccomp floor. Request
  `uses {target:"cap:containers", role:"writer"}`; **admin-only to approve**,
  lands pending on import; a policy `xbin-caps` deny strips it. Still
  rootless — no host reach, no other-tile reach.
- **`cap:open-links`** — the one **frontend** capability (ND11): the tile's
  document may open new tabs/windows that **leave its sandbox** —
  `<a target="_blank">`, `window.open` — because its iframe `sandbox`
  attribute and its CSP `sandbox` header gain
  `allow-popups allow-popups-to-escape-sandbox`, framed and when the tile is
  opened full-page. Without it such links are silently dropped (the browser
  console says why, naming this grant). Request
  `uses {target:"cap:open-links", role:"writer"}`; **admin-only to approve**
  (or an org admin whose allowance covers `cap:open-links`), lands pending;
  a policy `xbin-caps` deny strips it; no backend restart — the frame
  reloads on approval. Why a grant and not a default like downloads
  (ND10): the opened window is a full-origin, cookie-bearing page at a URL
  the tile chose — a hostile tile could open a look-alike page. The
  workspace's own pages sever the opener (COOP), so add `rel="noopener"` on
  your links too; `window.open()` returns `null` in a credentialless frame
  (the tab still opens). Top navigation is never allowed.
- **`cap:sandboxes`** — a **sandbox-manager** tile (one that serves
  coding sandboxes to other tiles, [sandbox-manager.md](sandbox-manager.md))
  may drive xbind's own tile sandboxes: its backend, with its instance token,
  creates, runs and deletes sandboxes on this host, within the workspace's
  sandbox quotas and reaching only the resources and networks the tile
  itself was given (D120). Only the backend: the tile's frames, terminals
  and signed-in users get nothing from it. Request
  `uses {target:"cap:sandboxes", role:"writer"}`; it lands pending and
  **only a workspace admin approves it** — no org or personal allowance
  delegates it, not even `cap:*` (an allowance that names it is refused at
  write, like the `xbin` family). A policy `xbin-caps` deny strips it.
  Approving restarts nothing; revoking it (or a ceiling change that strips
  it) stops the tile's sandboxes and keeps their state.

Enforcing in the callee is one middleware:

```go
mux.HandleFunc("GET /events", list)                       // any granted role
mux.Handle("POST /events", xbin.RoleFunc("writer", add)) // writer or better
who := xbin.Caller(r)  // {From: "apps/email", Role: "reader", Owner: false}
```

Design guidance: prefer **service APIs over shared state**. "Email reads the
calendar" should be a `reader` grant on `apps/calendar`'s API — not a shared
database file. The owning app keeps its schema private and can change it.

## Vault: per-element secrets

Each element has a private key-value vault for third-party credentials
(IMAP passwords, API keys). Secrets stop living in source or env files.

```sh
bx vault set apps/email imap-pass          # reads value from stdin
bx vault ls  apps/email
```

```go
pass, err := xbin.Secret("imap-pass")     // own vault only
```

Rules, all deliberate:

- An element reads **only its own vault**. There are no cross-element vault
  grants. If two apps need the same secret, either store it twice or — the
  right pattern — the owning app exposes a role-guarded API that *uses* the
  secret without revealing it.
- Secrets are fetched at runtime, never injected into env (env leaks via
  `/proc`, logs, and child processes).
- Storage: `data/vault/`, xbind-owned, mode 0600, gitignored always,
  excluded from `bx backup` unless `--with-vault`.
- **A secret's value is readable only by the element's BACKEND** (its
  instance token) — not the owner, not an `xbin:admin` tile, and **not the
  tile's own terminals or frontend** either (D30). Admins and tile terminals
  can **list keys** and **set / rotate / delete** (write-only management —
  the password-manager function); the tile's frontend (frame token) can't
  reach the vault API at all — anyone who can merely *open* a tile must not
  see or edit its secrets. So: a compromised admin tile can rotate secrets
  but can't exfiltrate them, and org membership that confers `terminal` on a
  credential-bearing tile doesn't leak its keys. (The human with host access
  can still read `data/vault/` on disk with the passphrase — this locks down
  the *API*, the exfiltration surface.)
- **Each tile deployment has its own vault.** A tile's own credentials reach
  their bound deployment's vault (a backend its deployment's, a terminal or
  agent session its target's), and naming another deployment is 403; admins
  and tile managers, in their own session, name any deployment with
  `?deployment=<name>`, except that a tile manager who isn't an admin
  reaches only non-primary deployments' vaults (the primary's stays
  admins-only, as before); other tiles' admin credentials reach only the
  primary's. Values stay readable only by the backend of the deployment
  whose vault it is. A new deployment's vault starts empty: the primary's key
  names show as **placeholders**, and reading one answers 404 (`vault key
  "<k>" has no value in deployment <d>; a tile manager can copy it from the
  primary`). **Vault copy** (`bx deployment vault-copy`) is a tile manager's
  act that copies the primary's values in, never the other way; the audit
  names keys, never values. While the primary is protected its vault is
  written only by its own backend and by tile managers in their own session:
  terminal and agent sessions never reach it.

### Encryption at rest (the barrier)

Secrets are encrypted on disk with an AES-256-GCM barrier whose key never
lives in the at-rest data — the property that makes HashiCorp Vault's
at-rest story meaningful. The key hierarchy:

```
passphrase --Argon2id(salt)--> KEK  (in memory only)
KEK --AES-256-GCM--> wraps -->  DEK  (random data key)
DEK --AES-256-GCM--> encrypts each vault file (key names included)
```

Only the **wrapped** DEK and the KDF salt sit on disk (`data/vault/.barrier.json`);
without the passphrase they yield nothing. So a stolen workspace dir, backup,
or disk snapshot is just ciphertext.

**Backups** are sealed under the same hierarchy: the DEK wraps a random
**backup key** per subject (a tile's source, a namespace's data) in
`data/vault/.backup-keys/`, and each archive is AES-256-GCM-sealed under a
key derived from one — archivers see only the key's opaque id. Deleting a
backup key crypto-erases that data in every archive (`bx backup erase`).
The keys never leave the workspace except in an exported **key bundle**
(`bx backup keys export`: the barrier descriptor plus the wrapped keys),
which a new machine needs to restore sealed backups (`bx backup keys
import`, prompting for the old passphrase; the new vault keeps its own).
A bundle opens nothing without the passphrase — but **a bundle plus the
passphrase in force when it was exported opens the DEK itself**: every
vault secret and all resource data at rest, wherever a copy of them is
found, not only the backups. Changing the passphrase doesn't take that back
(the DEK never rotates), so after a rekey — above all one after a suspected
passphrase leak — destroy every earlier bundle and export a fresh one (the
admin alert and `bx doctor` ask for it), as after an erase. Exporting,
importing and erasing are a person's acts: an admin in their own session
(or the admin tile's frame under their login), never a tile's backend,
terminal or agent on its tile's `xbin` admin grant. See
[14-lifecycle.md](/docs/overview/14-lifecycle.md) §Sealed archives.

**Seal / unseal**, like Vault:

- Sealed → the DEK isn't in memory; vault reads/writes return `503 sealed`.
- Unseal supplies the passphrase, which is never persisted; the DEK is held
  in memory (mlock'd best-effort) until seal or restart.
- The barrier also encrypts **resource data** (kv/filesystem/sqlite/blob) at
  rest, not just secrets ([resources.md](/docs/resources.md),
  `docs/resources.md` §Encryption at rest). So while sealed, components that use those resources
  are **held** (won't spawn) and come alive on unseal — sealing a configured
  vault takes the stateful workspace offline until an admin unseals.

```sh
bx vault status                 # unsealed | sealed | unconfigured | plaintext
bx vault unseal                 # prompts (no echo); creates the barrier on
                                # first use and encrypts existing plaintext
                                # (people's unencrypted homes: replaced by new,
                                # empty encrypted ones at their next session,
                                # the old ones kept — isolation.md)
bx vault seal                   # drop the key from memory
bx vault rekey                  # change the passphrase (re-wraps the data
                                # key; nothing is re-encrypted)
```

The admin console's **vault tab** is the UI for the same lifecycle: it shows
the seal state and has forms to set the first passphrase (unconfigured →
creates the barrier), unseal after a restart, change the passphrase, and
seal on demand.

**First setup (manual mode).** A fresh install without
`XBIN_VAULT_PASSPHRASE` boots **unconfigured**: the UI works but secret and
resource storage is refused until a passphrase exists. Log in, open the admin
tile → vault, and set the passphrase once (or run `bx vault unseal` in a
terminal) — that creates the barrier and encrypts anything already written.
Pick the passphrase carefully: **it cannot be recovered**, and after every
daemon restart an admin must enter it again to unseal (that's the point of
manual mode — it's never stored). For hands-off restarts instead, put
`XBIN_VAULT_PASSPHRASE=…` in `/etc/xbin/xbin.env` (mode 600).

Boot modes (production never persists secrets in the clear — the broker
refuses plaintext writes unless explicitly allowed):

- `XBIN_VAULT_PASSPHRASE=…` → **auto-unseal** at startup (convenient; the
  passphrase lives in the process env, readable by root — the weaker mode,
  same tradeoff as Vault's env unseal).
- Unset, barrier already set up → boots **sealed**; an admin unseals after
  login via `bx vault unseal` / `POST /api/xbin/vault-unseal` (**strongest**:
  the passphrase never touches the process env or the data dir). Re-unseal
  after every restart, like Vault.
- Unset, no barrier yet → boots **locked** (unconfigured): the daemon runs
  and you can reach the UI, but secret storage is refused (503) until an admin
  runs `bx vault unseal` once — which **creates** the barrier with the
  passphrase they type and encrypts any existing plaintext. Also the
  passphrase-never-in-env mode.
- `--dev` / `--no-auth` / `--insecure-vault` → **plaintext at rest** permitted
  (for local/dev; a loud warning). Only these modes ever write plaintext.
- `XBIN_TEMP_DEMO=on`, no `XBIN_VAULT_PASSPHRASE` → xbind makes a passphrase
  itself, keeps it in `.xbin/demo.json` and opens the vault with it at every
  start: encrypted, with the key in the workspace directory beside the data —
  for throwaway workspaces only (§Temporary demo workspaces).

So: set the env for hands-off convenience, or leave it unset and unseal
manually after login for the stronger posture where the passphrase is never
stored anywhere. `bx vault status` reports which mode you're in
(unsealed / sealed / plaintext / unconfigured).

**Honest limits.** Go's GC gives no guaranteed memory zeroing, so while
unsealed the DEK/plaintext may be copied on the heap or appear in a core
dump — the same fundamental constraint Vault (also Go) has. The barrier
defends **data at rest**; it does not defend against a root-compromised
host while unsealed. There is no Shamir key splitting, transit engine,
dynamic secrets, or leasing — this is at-rest encryption with seal/unseal,
not full Vault parity. Losing the passphrase means losing the secrets: the
DEK is unrecoverable without it. `bx vault status` on a running workspace
tells you which mode you're in.

## Workspace-management capabilities (the `xbin` target)

Some actions manage the workspace itself rather than another element. They're
granted as roles on the reserved target `xbin`:

| grant | lets an element… |
|-------|------------------|
| `xbin:writer` | create components (`POST /api/xbin/create`) — held by `tiles/manager` |
| `xbin:admin`  | administer everything: read/write **any** vault, view/approve/revoke **any** grant, manage all cron jobs, read system state — held by `tiles/admin` |

`admin ⊃ writer`. The owner always has both implicitly. These make
otherwise owner-only endpoints reachable by a trusted tile.

**`xbin:admin` is the heaviest grant in the system.** It can read every
secret and rewrite the grant table — granting it to an element is trusting
that element as yourself for administration. It ships pre-granted only to
`tiles/admin`; treat any new grant of it like handing out a root shell.
Revoke it (`bx grant --revoke tiles/admin xbin:admin`) and the admin tile
goes dark. Unprivileged elements gain nothing: every management endpoint
still denies principals without the grant.

## Tile deployments: principals, edges and managers

A tile can run several deployments of its code
([tile-deployments.md](/docs/tile-deployments.md)): its **primary**, which
the bare URLs, grants, bindings and ingress reach, and
others (`dev`, …) its developers open at `/c/<tile>+<name>/`. Nothing below
changes a tile that has only its primary. The wire is
[protocol/deployments.md](/docs/protocol/deployments.md).

**Every tile credential acts in one deployment.** A backend's
instance token acts in the deployment its generation runs, a frame token (or
tile-origin cookie) in its document's, a terminal or agent session's token
in the session's target — a named deployment, or the current primary for a
session that follows it. The principal other tiles and grants see stays the
tile path. A call to the tile's own API (`/api/<self>/…`) reaches the
caller's own deployment, at `admin`, and so do the self-scoped routes (vault,
kv, blob, bus, cron, bus subscriptions, interface instances, ingress hosts,
status, notify, prefs). A tile credential that names another deployment of
its own tile is refused:

```
apps/crm's deployment "dev" can only call itself: this credential belongs to "dev", not "main". A tile's code never reaches another deployment of its own tile; a person switches deployments by URL, a terminal by changing its target.
```

**Who reaches a non-primary deployment.** People with write on the tile
(checked on every request, terminal level and admins included), and the
tile's own credentials bound to it. Readers get 403 `deployment URLs need
write access on <tile>` whether or not the name exists, and other tiles never
reach one: they use the bare URL, which is always the primary, even for the
primary's own qualified name. A non-primary deployment receives no other
tile's calls, no ingress and no deliveries but its own.

**Default-deny on xbind's API.** Beside element default-deny, a credential
bound to a deployment that isn't the primary is refused on every
`/api/xbin/*` route that isn't classed for it. Each route is
deployment-scoped (it acts on the caller's own deployment), primary-only or
neutral (no deployment in it). Governance and administration are
primary-only, reads included: tile creation, lifecycle, grant and binding
writes, ownership, access, users, orgs, sets, policy, defaults, screens and
every admin API. So a non-primary deployment's code can't create a tile,
grant, bind or read the workspace's admin state with the tile's credentials,
whatever the tile holds; a non-primary backend can't decide a code PR either.
The audit line of a tile credential acting in a deployment other than `main`
carries `deployment=<name>`.

**The edge policy.** The primary uses the tile's grants and bindings exactly
as before. Each non-primary deployment uses each outbound edge — an interface
binding, the net slot, a call, resource, code or capability grant — by the
tile's policy for it, set by a tile manager:
- **`read`**, the default wherever the role can be read-clamped: the call
  reaches the provider's primary with `X-XBin-Role` clamped to `reader`, so
  a non-primary deployment never writes into another tile. Providers must
  treat `reader` as read-only; `X-XBin-Deployment` tells them the call is test
  traffic. A write to another scope's resource, or the workspace's, is
  refused (`<tile>+<name> may not write <res>: non-primary deployments reach
  other scopes read-only (edge policy "read")`).
- **`inherit`**, for the net slot and capability grants: the tile's own
  authority. The net slot inherits the tile's relay policy, never host
  networking or a provider splice: a tile whose network shares the host's
  gives its non-primary deployments no egress. `gpu:*` grants are withheld
  by default; other capabilities are inherited.
- **`block`**: the call is refused, and the refusal names the deployment,
  the edge, its target and the policy.
- **Edges that can't be clamped are blocked, with no override:** a custom
  role whose `implies` don't reach `reader`, stream and lan-ingress
  bindings, a net slot bound to a provider tile, and a workspace-level
  filesystem or sqlite resource on a workspace-scope tile. A provider makes a
  custom role clampable by declaring `implies: {"<role>": ["reader"]}`.
- An unknown stored value reads as `block`, and when several edges authorize
  one call, any `block` among them wins.

**What the read clamp costs.** llm-gw guards its completions with `writer`,
so an LLM-using tile's non-primary deployments can list models but can't run
a turn. An interface slot bound to xbind's own LLM connector (`xbin:llm`,
§The LLM connector) is an edge like one bound to a provider tile, standing
for `writer`: under `read` the connector serves a non-primary deployment
its model list and status and refuses its calls (403 `xbin_llm_edge`,
naming the deployment, the edge and the policy), under `block` it refuses
everything, and a tile manager chooses between the two in the Deployments
panel. The agent template reaches its sandbox managers through the custom
role `consumer`, which implies no `reader`, so its non-primary deployments
can't use them at all. Test such work from the primary, or from a tile of
its own.

**Tile managers act in a person's own session.** Reassigning or protecting
the primary, edge policies, deliveries, alwaysOn, limits, seeding data,
copying vault values and purging a checkpoint are a **tile manager's** acts:
the tile's owner, its org's admins, or a workspace admin (D24/D33), and only
in their own browser or app session — or with the root token, which is a
person's credential: `bx deployment protect|primary|set|…` on the host
with the owner token passes. No terminal, agent, backend, cron or bus
credential passes, whatever grants its tile holds (`xbin`, `xbin:users`
included), and a terminal session is refused even when the person driving it
is a manager, because agents share its token.

**Who manages protection, and the admin tile.** Protecting and unprotecting
the primary, reassigning it, and switching deliveries and alwaysOn of a
non-primary deployment can also be done from the admin console's
runtime → deployments tab (`tiles/admin`). This is the one narrow exception
to "no tile credential": a **frame** of a tile holding the `xbin` admin
capability stands in for the person who opened it — its token must have been
minted under that person's own login (a session or the root token; never a
view-as session, never a token a terminal or agent session minted for the
tile) — and the server then judges the **person** as a tile manager, never the
tile. So an admin manages every tile's protection from the admin tile, an org
admin who can open it manages their org's tiles, and anyone else is refused
through it exactly as in their own session. Every other manager act (edge
policies, limits, seeding, vault copy, purge) and every code move stay a
person's own session's; the admin tile's terminal and agent tokens are
refused like any other tile's, and so is a frame token they mint. Moves onto
a protected primary still name the reviewed checkpoint (`expect`,
`checkpoint`). Per-deployment backups and
restores are a workspace admin's, in their own session. Adding, removing,
deploying, promoting, resetting data and running a job now take terminal
level on the tile. A tile that holds an `xbin` or `xbin:*` grant can't have
non-primary deployments, and granting one to a tile that has them answers
409: governance never has a deployment in it.

**A protected primary is a boundary.** Once a tile manager protects it,
only tile managers change its code, each naming the checkpoint they
reviewed, and no terminal or agent session ever targets it: the terminal's
API select doesn't offer it, the server refuses a request for it, and
sessions that followed it restart onto another target. So a prompt-injected
agent can't reach a protected primary's API, data, vault, registrations or
frame token.

**A non-primary deployment is an accident boundary, not a trust boundary.**
It keeps a developer's test data, notifications, cron jobs and writes away
from what everyone else uses. Its backend and frontend code can't reach the
primary with the tile's credentials — for them the refusal above is a real
wall. But terminal and agent sessions change their target by restarting,
which anyone with terminal level on the tile may do, so between deployments
that aren't a protected primary the refusal catches mistakes (a stale URL, a
wrong target), not a hostile writer. Code in any deployment is code its
tile's writers wrote; protect the primary when that matters.

## Honesty: enforcement tiers

The *model* above is always enforced by xbind. How hard it is to cheat
depends on the tier:

| Tier | When | What a hostile element could still do |
|---|---|---|
| 1 (no `--isolate`; dev/local) | all backends run as one uid | read a sibling's env via `/proc` (steal its instance token), open sibling sockets directly, write any workspace file |
| 2 (`--scope-uids`, xbind runs as root) | each scope's backends get their own uid | abuse only what it was granted. Also: **elements can't write source, even their own** — editing is terminal-only; vault/data enforced by file perms |
| 3 (`--isolate`, rootless — production) | each backend in its own user+mount+pid+ipc+uts+net namespaces over an overlay rootfs; **all Linux capabilities dropped** + a **seccomp block-list** (a net-provider tile keeps net-admin caps in its own netns, D18a); **default-deny egress** via the `net:*` relay; **enforced cgroup limits** (memory/pids/CPU) | almost nothing at the OS layer: no sibling `/proc` or env, no sibling sockets, only granted files are mounted, no network beyond its `net:*` grants, and it can't exceed its memory/pids budget |

Tier 3 is the OS-level sandbox (`docs/isolation.md`, `docs/overview/08-sandbox.md`) and the
production model: rootless (unprivileged user namespaces), run on a VM/host
xbind controls ([install.md](/docs/install.md)). Backends already drop all capabilities,
carry a seccomp block-list, and run under enforced cgroup v2 limits
(memory.max/high, pids.max, cpu.weight). Still roadmap: `wasm`/wazero backends
and per-scope **origin** isolation.

Browser side, tile frames are **sandboxed opaque origins** (see *Frame
tokens* above): a tile's JS can't read the shell's or a sibling tile's DOM,
can't touch origin storage, and can't spend the ambient session cookie — the
Fetch-Metadata gate drops it even where the browser would still send it.
That's enforced isolation for tile JS, in every engine since ~2023 (Safari
16.4+ for Fetch Metadata). The residual hole is narrower: same-origin frames
share a renderer *process*, so a browser exploit — not tile JS — could still
cross. Closing that means separate origins — `--tile-assets=origins` gives
every tile its own (*Tile asset gating* above);
the VM/host stays the real outer boundary.

## Audit log

Every state-changing call to the core API (`POST`/`PUT`/`PATCH`/`DELETE` on
`/api/xbin/…`) is logged at `INFO` as an `audit` line — actor (`X-XBin-From`:
`owner`, `user:<id>`, or a component), method, path, and resulting status — so
there's a who-changed-what trail for user/grant/lifecycle/vault/token changes.
A tile credential acting in a tile deployment other than `main` adds
`deployment=<name>`.
High-frequency data-plane writes (`prefs`, `kv`, `blob`, `bus`) are excluded as noise. This is
a log stream, not a queryable store; ship xbind's stderr somewhere durable if
you need retention. A person's workspace agent's acts and refusals appear
there too, with `agent=<component>` beside `who=user:<id>` — and, unlike the
rest, are also kept per person (§Delegation, *The log*).

## Viewing the workspace as a user

A workspace admin can see **exactly what one user sees** — their screens,
tiles, menus, what each tile's grants let it do — by viewing the workspace
*as* them (D64). Admin console → **users** → a user's `more ▾` menu →
**view as user…**: it opens a new tab that is signed in as that user, with
a banner across the top of the shell naming who you are viewing and an
**exit** button.

- **Read-only.** The view is a real session as the user — the same shell,
  the same tiles, no special mode — but the server refuses every write
  (403 with a "read-only" message): tile saves, prefs, layout changes,
  grants, terminals — and the tiles' own writes, since their frame tokens
  are bound to the view. You see what they can do; you do it as yourself.
- **Bound to you.** The link (`/login?impersonate=…`) is a one-shot ticket
  that only works in the browser that is signed in as the admin who minted
  it, for two minutes. Pasting it elsewhere does nothing.
- **Every tab.** A cookie is per browser, so until you exit, every tab of
  this workspace is the user — the banner is there in each. **Exit** (or
  **sign out** while viewing) hands the browser back to your own session.
- **Visible.** `/whoami` reports `impersonatedBy` and `readOnly:true`, the
  sessions tab marks the row, and audit lines carry `impersonator=`.
  Backends see it too: calls carry `X-XBin-Viewed-By: <admin>` next to
  `X-XBin-User` (SDK `xbin.Caller(r).ViewedBy`), so a tile that keeps
  per-user private data — the agent template's conversations — can refuse
  it to someone looking through the user's eyes.
- **Limits.** Not a disabled account, not yourself, and not while already
  viewing as someone. Any admin may view any account, admins included —
  it never grants more than reading as them.

API: `POST /api/xbin/impersonate {user}` → `{url}`; `POST
/api/xbin/impersonate/stop` ends it ([protocol/users.md](/docs/protocol/users.md)).

## Previews: xbind looking as you

A person can ask xbind for a picture of a tile or a screen **as they see
it** (D234; [protocol/preview.md](/docs/protocol/preview.md), `bx
preview`). xbind opens the page in a headless browser of its own, through a
session kind of its own:

- **Yours, reduced to read.** A preview session authenticates as you — your
  tiles, your screens, your levels — and the server refuses every write
  while it does, exactly as it does for view-as: the same gate, and the
  frame tokens, tile-origin cookies, asset tokens and path tickets minted
  under it carry the same mark. Unlike view-as, **nobody else is looking**:
  `/whoami` says `readOnly: true` and no `impersonatedBy`, backends see
  `X-XBin-Preview: 1`, role `reader` and user level `read` on every call
  and no `X-XBin-Viewed-By`, and the tiles
  that keep each person's data apart open **your own** partition (an
  admin's view-as opens none). A partition you never opened is not made by
  a preview.
- **Nobody holds it.** The session is created for one render and dropped
  when it ends; its id never leaves xbind. The browser runs in a sandbox
  with no network but one socket, and xbind sets the session on that
  socket's requests itself — and only where a browser's cookie jar would
  send it: never to a tile origin, never on a request a sandboxed tile frame
  starts. The socket refuses everything but `GET`/`HEAD`/`OPTIONS`,
  terminals and the sign-in routes whatever a request carries, so a page
  that holds some other credential gains nothing by sending it there.
- **Scoped to what it shows.** The socket honours only credentials minted
  under the render's own session. A tile's render admits that tile's files
  and its frame's calls; a screen's, the tiles on that screen and a fixed
  list of the shell's own reads — for an admin, without the workspace-wide
  ones ([protocol/preview.md](/docs/protocol/preview.md) has the list).
- **Who may ask.** You, for yourself: a browser session or the app's
  bearer. A tile's terminal, for its own tile — its token is scoped to the
  tile, and a picture of another would be a read of it. Not the root token
  (it is nobody's view), not a tile or its frame, not a view-as session:
  an admin who wants to see what someone sees uses view-as, above.
- **Not a sign-in.** It is not in the sessions list, not saved across a
  restart, can't mint a view-as link, and audit lines made under it carry
  `impersonator=~preview` — a reserved word no account can take as its id.

## Delegation: a person's workspace agent

A **workspace agent** is one agent per person that works across the
workspace for them. It runs as a *sealed system component* — code that
ships inside xbind and is never a workspace's to edit — partitioned per
person, and it reaches xbind and tiles **as its person** through one
narrow primitive, *delegation* (D228). Everything else on this page still
holds: inbound `X-XBin-*` is stripped, element principals are default-deny,
the owner is admin. API: [protocol/delegation.md](/docs/protocol/delegation.md).

**Who can delegate.** Only a component in xbind's own sealed-component
table that is marked for it. No `xbin.json`, grant, binding, policy row or
approval gives a tile delegation, and no request names it. An xbind that
ships no such component has no delegation at all.

**The credential.** The instance token of the person's partition, under its
own scheme (`Authorization: XBin-Delegate <token>`), honoured only on the
gateway socket and only on `/api/…`. As `Bearer` the same token is the
component; under the scheme it is the person whose partition it is —
nothing the caller sends says who. It stops working when the person is
disabled, deleted or loses read on the component, like every credential of
a person's partition ([partitions.md](/docs/partitions.md)).

**What it is.** The person's principal — their tile levels, their
sessions, their partitions — with three differences:

- it is **never an admin**, whoever the person is. An admin's agent holds
  the admin's level on every tile and nothing of the admin API;
- it reaches only **the delegation cap**: a closed list of routes, kept in
  one table that names every route xbind serves (a new route is refused
  until someone decides it). Reads the person's UI makes; tile APIs where
  the person can read the tile; tile agent sessions; code reads; creating
  a tile from a template. **Never**: answering a tile agent's permission
  request or question, changing a session's mode or settings, terminals,
  deleting or disabling tiles, code writes and pull requests, passwords,
  devices, enrolment and sign-in tickets, frame tokens, path tickets,
  view-as, the person's consents, a tile's stores, and the admin API;
- every **side effect needs the person's approval, and xbind keeps the
  approval**. A non-GET call to a tile's API, starting a tile agent and
  creating a tile pass only with a one-shot *ticket* — a request the
  person approved in their own session, bound to exactly that method,
  path, query, body and content type — or, for a tile's API, under a
  *standing approval* the person gave and can list and revoke: of **that
  call** (the method and path — "this call, always") unless they chose the
  separate, wider "every write to this tile". An approval goes with the
  tile, and with the person's access to it. Only the person's own
  top-level session, app or device grants:
  the agent's own page shows the request and renders what the agent wrote,
  so it may read and may pause the agent, and can approve nothing. So a credential taken from the agent's sandbox can read what the
  person reads, and change nothing.

**Tile agents it starts.** A session the agent opens is the person's own
(their directory, their `$HOME`, their terminal level on the tile is
required) and is marked `origin: "agent"`. Its mode, network and API
access are what the person approved for that start, or — when they allowed
starts without asking — their agent preferences; never the agent's choice.
It targets the tile's default deployment; the approval card shows the
harness and mode the session will really run in (a resumed session's
included), and the agent resumes only sessions it started. The agent
prompts, cancels and ends only sessions it started — any other session of
the person's ends only under their approval of one request that names it,
and it sees those as metadata alone (D321, [protocol/delegation.md §The
person's open sessions](/docs/protocol/delegation.md#the-persons-open-sessions));
whatever any session asks, the person answers. An admin's agent opens sessions in the sandbox tier of an ordinary
user. What it sends such a session is bounded three ways
([protocol/delegation.md §Agent sessions](/docs/protocol/delegation.md#agent-sessions)):
never text that begins with `/` (a harness command is the person's to
give); nothing unapproved to a session whose current mode doesn't ask
before it acts — the default of the sessions it starts — whatever mode
the person approved it in: each such text is a message request, sent
once they allow exactly it;
and nothing — a start's first prompt included — to a session whose model
source doesn't satisfy the model rule of every org whose data the
conversation holds.

**What a tile sees.** `X-XBin-From: user:<id>`, `X-XBin-User` and
`X-XBin-User-Level` as for the person, `X-XBin-Role` their level on the
tile — `reader`, or `writer` for write and terminal, never `admin` — and
**`X-XBin-Agent: <the component>`**, which says the call is the person's
agent's and not their own hand (SDK: `xbin.Caller(r).Agent`, `.ByAgent()`).
On a partitioned tile it reaches the person's own partition, and with the
workspace's `partitionConsent` on it needs their consent for
*agent → tile* like any tile's code (they are asked).

> **`From: user:<id>` no longer implies an admin.** Until workspace agents,
> only an admin could call a tile's API in person, so a backend saw
> `user:<id>` only with role `admin`. A person's agent now arrives as
> `user:<id>` at role `reader` or `writer`. Judge a caller by
> `X-XBin-Role` or `X-XBin-User-Level`, never by the `user:` prefix.

**The agent's page is never the person.** A component that holds
delegation is never trusted chrome: its page is sandboxed and holds a frame
token, not the person's session — so it can show a request and pause the
agent, and approve nothing. xbind refuses to approve such a component as
chrome and refuses to start if one is.

A tile says how much of its API agents may use with **`"agent"`** in its
manifest: `"full"` (the default: everything the person's level allows —
writes still need the person's approval), `"read"` (`GET` and `HEAD`
only) or `"off"`. The manifest can **lower** the level at once; it can't
raise it: a manifest that states more than the level xbind has on record —
or drops the key after stating less — waits for someone who manages the
tile (its owner, the owning org's admins, a workspace admin) to approve it
in their own session (`PUT /api/xbin/agent-levels`; they get an alert). The
manifest is the tile's own file, and a tile agent can write it. xbind's
approval is of a *call*; what the call means is
the tile's to know. A tile whose API answers its own approvals, questions
or sign-ins, or hands out secrets, must refuse those routes to a caller
with `X-XBin-Agent` itself, or say `"read"` or `"off"`:
[elements.md → A person's agent](/docs/elements.md). The infrastructure
that ships with xbind says one: `off` for the gateways, sandboxes, ingress
and consoles, `read` for the metrics viewer and the agent template. Apps —
the chat tile, the starter template, what you build — say nothing, and are
an agent's to use under its person's tickets.

> **Tiles written before workspace agents can't tell the agent from the
> person.** A backend that doesn't look at `X-XBin-Agent` treats an agent's
> call as its person's at role `reader` or `writer`. That includes
> **instances of the agent template made before this release**: their
> routes all ask for the `admin` role, which an agent's call never carries,
> so an unmodified one refuses the agent outright — but one whose routes
> were opened to `writer` would let a person's agent answer a coding
> agent's permission requests as the person. Merge the template's update
> (`git merge template/main`: it brings `"agent": "read"` and the backend's
> own rule), or add `"agent": "off"` to the instance's `xbin.json`.

**Who else decides.** In order, on every call: the workspace's switch (off
until an admin turns it on); that the person was GIVEN an agent — an
access entry that names the component reaches them; the admin role reads
the component and is no agent acting as the admin; the person's pause,
which stops their agent at once, calls in flight included; the tile's manifest; the workspace
policy ceiling — a `mayCall` row on the component's path narrows every
agent; and the rules of the **org that owns the tile** (agents on or off
there, which models, which harnesses), asked with the model the agent says
it is on. Delegation also refuses to run on an xbind without sandboxes
(`--isolate` off, outside `--dev` / `--no-auth`): there a sibling tile
could read the credential.

**Nothing calls the agent.** No tile's grant or binding may target a
sealed component that holds delegation (`409`), and a call to one from
another tile is refused whatever `xbin.json` says. Bus events and partition
mail delivered to it are other tiles' data: untrusted input.

**Admin changes.** An admin may let their agent *propose* admin changes
(off by default; set in their own session). The agent then reads grants,
bindings, orgs and limits as the person sees them, and submits **change
sets**: batches of operations from a closed list (grants, bindings, org
shares, limits, one person's access to a tile — applied as `PUT /access`,
the tile's own access dialog's call, and never the proposing person's own
unless they are a workspace admin: D246), each closed to wiring tiles: nothing on a workspace agent
itself, no grant of `xbin`, `cap:*`, `gpu:*` or all `code`, no host
network, no backup destination, no share of a tile that holds such power.
xbind writes each operation's line and its before/after itself, and says
in its own words what a binding opens to the internet, the host's ports or
the network. Only the person whose agent proposed a set approves it — all, some
or none, in their own session — and xbind applies the approved operations in order as
that person, through the ordinary handlers. An admin can have such an
approval ask for a recent sign-in or the password first, as adding a device
does (`planPassword`, on `/xbin/system`; off by itself: who is signed in can
make the same changes by hand). Passwords, devices, SSO, the vault, policy rows, ownership and view-as are not operations: they can't be
in a change set.

**The log.** Every side effect, approval and applied change — and tile
reads, refusals and reads of code, logs or admin state, up to a rate, with
a count of what was left out — is a row of the person's own log
(`GET /api/xbin/delegate/audit`: method and path, never a query or a body;
13 months). The person reads theirs; an admin anyone's; the agent and its
page never.

## Multi-user (users, roles, tile access)

xbin can have **human users** on top of the root token (D16–D17).

- **Root token** (`XBIN_TOKEN`) — the admin/bootstrap service credential.
  Full admin; used by `bx`, terminals, automation. Always valid.
- **Admin user** — logs in with username+password; full access (all tiles,
  terminals, user management).
- **Regular user** — logs in; access is scoped per tile by an access level
  (below); no admin, and no terminal beyond what's granted. Creates tiles
  they own (§Creating tiles).

No users configured ⇒ single-user mode (the root token is the only
principal), exactly as before. The first user is created by an admin.

**User ids are permanent keys.** An id is the durable key for the terminal
home (`homes/<user>`), the per-user prefs bucket, and `user:<id>` attribution
in `X-XBin-From`/logs — so it is validated at creation and **never renamable**
(to "rename", create a new user and delete the old; their `homes/<old>` stays
on disk for you to move). Rules: 1–32 chars of `a–z 0–9 . _ -`, starting
alphanumeric; `owner` is reserved (it is the root-token principal's home).
Passwords set through the API must be **at least 8 characters** (Argon2id
hashed; the dev-seeded admin and tests bypass this by writing the store
directly).

**Tile-level RBAC — access levels.** A user's `tiles` maps component paths —
or `prefix/*` (a scope/subtree; `*` = all) — to an **access level**, monotone
`read < write < terminal`:

| Level | Grants |
|-------|--------|
| `read` | see the tile: load `/c/<tile>/`, get a frame token, see it in the shell, read its source in a terminal |
| `write` | everything read grants, plus edit/drive the tile (the old allow-list power) |
| `terminal` | everything write grants, plus a **root shell** in the tile's directory (`/ws/term`, and resetting its dev layer), and **editing its files** in the tile window's editor (`PUT /api/xbin/code/file`, D285 — a person's own session, app or device, or the owner token; never a tile's credential, a terminal's or agent session's token, view-as or a workspace agent) |

Levels union: the highest matching entry wins, so patterns widen access and
can never narrow it (`{"apps/*": "read", "apps/chat": "terminal"}` gives a
shell on chat and read on the rest). A tile a user may use runs with its
*own* grants — allowing a user a tile lets them use that tile's capabilities,
like app permissions on a phone. A tile never inherits the driving user's
admin: opening the admin tile only grants admin because the tile itself holds
`xbin:admin` — so **don't add admin/privileged tiles to a non-admin user's
allow-list**.

**Creating tiles (D82).** Creation follows **ownership**, not path
patterns. A non-admin may create a tile they will own — personally
(`user:<self>`), or as an org where they hold Create — at **any free path**,
through every way a tile can appear: `POST /api/xbin/create`, clone, git
import, builtin tile import, and template instantiate (`bx new`, the manager
tile, the shell's *New tile*). The owner holds `terminal` on it. Copy-shaped
creation (clone, workspace-template instantiate) additionally requires
**read on the source** — copying is reading. A path is refused when it is:

- **reserved** — under `tiles/` (the built-in tiles: the shell, the default
  screen and boot backfill point at fixed paths there), the chrome names
  `root` / `shell`, or any segment containing `:` (the grant-target and
  identity separator: `code`, `cap:x`, `user:bob`);
- **inside someone else's scope** — a new tile under a scope root
  (`scope.json`) joins that scope and its auto-approved same-scope grants,
  so the scope must belong to the new tile's owner: the scope root's owner
  entry (an admin sets one with `POST /owner`), or — with none — every tile
  already in it. Not inside any scope = "top level", always fine;
- **carrying leftovers** from a removed tile — a path is a durable key, and
  nothing prunes these when a tile's directory disappears: workspace grant
  rows naming the path on either side, interface bindings / instances /
  ingress hosts, its vault, another owner's entry, other users' exact
  per-tile entries, org shares, an exact `defaultTiles` entry, or its
  deployment state (a deployment record, a checkpoint store:
  [tile-deployments.md](/docs/tile-deployments.md)) — and, at the path and under
  it, what its deployments beyond `main` left: their vaults,
  registrations and data, and a partitioned tile's recorded partition mode
  and its people's partition data ([partitions.md](/docs/partitions.md)).
  The refusal lists them; pick another path or have an admin clear them.
  Re-creating a path you already own is fine (the
  path's owner is exempt — you yourself, or as an org you administer; an
  org member with Create who isn't its admin takes nothing of the org's
  removed tile). Whoever creates the tile, admins included, the
  path's deployment record is dropped first, so the new tile starts with
  plain live reload; a checkpoint store left there stays on disk, unread;
- **holding `+`** — in any segment: refused for everyone, admins included,
  on every creation path (`can't create <path>: '+' isn't allowed in tile
  names (it names a tile deployment in URLs, /c/<tile>+<name>/) — pick
  another path`). A directory named so before 2026-09-28 keeps resolving,
  but can't get deployments
  ([changes/2026-09-28-plus-in-tile-names.md](/docs/changes/2026-09-28-plus-in-tile-names.md));
- **holding `~`**, or **whose storage name another path owns or several
  contest** (a tile's, a removed tile's) — refused for everyone, admins
  included, on every creation path: "/" and "~" map to one scope data key,
  and the storage name (the path's first 24 bytes and a 32-bit hash) names
  the vault, build and terminal layer. The other path is named only to
  whoever may read it; the route claims the name before it writes, so a
  create racing for the same name gets 409. For anyone but the person the
  path's owner entry names, a removed tile's runtime state there (terminal
  layers, env layers, build, Go caches, log) is moved aside before the
  tile is written; the leftovers above still refuse a member, and resource
  data left there now counts among them
  ([elements.md](/docs/elements.md) §Tile paths and the names xbind keeps;
  [changes/2026-11-27-tile-names.md](/docs/changes/2026-11-27-tile-names.md)).
- **a directory with files in it that isn't a tile** (an admin's, a removed
  tile's whose `xbin.json` went): its files would become the new owner's to
  read, which nothing decided. `create`, template instantiate and builtin
  import refuse it with 409 (`a directory with files in it is there, and it
  isn't a tile — only a workspace admin can make a tile of a directory's
  files`); an empty directory is fine, and so is one at a path you own —
  yourself, or as the admin of the org that owns it (an org member with
  Create who isn't its admin is refused like anyone).
  Clone and git import never take an existing directory, anyone's.

The new tile's directory, and every file a creation writes, is made
beneath the workspace following no symbolic link (since 2026-11-27): a
link on the way to the path refuses the creation, for everyone, and a link
at a file's name is never written through.

Nesting is refused for everyone (not inside an existing tile, not above
one). Workspace admins bypass the rule — workspace-owned creation is an
admin act. The old per-user `canCreate` patterns (D16) are **deprecated and
ignored**: still accepted by the API and `bx`, kept in `users.json`, but
they neither grant nor restrict anything
([migration note](changes/2026-09-25-ownership-based-creation.md)). To keep
non-admins from creating personal tiles, use the tile-creation policy below
(everyone), or one account's `noPersonalTiles` switch (§Personal tiles):

**Tile-creation policy (D52).** By default (`any`) a non-admin's new tile is
*theirs* (`user:<id>`-owned) unless they create it as an org where they hold
Create. The workspace-wide `tileCreation: org-only` setting (admin console →
orgs → *tile creation*, `bx defaults set --tile-creation org-only`, `PUT
/defaults`) forbids personal ownership for non-admins: every one of the five
creation paths refuses a `user:` owner, and an unspecified owner resolves to
the **single** org where the user holds Create (several → they must name one
via `owner`; none → refused with "ask an org admin"). Workspace admins are
unaffected — workspace-owned creation was always an admin act. `GET /whoami`
reports the policy, and `personalTiles` — may *this* caller own tiles
personally, the policy and their account's switch folded in — so owner
pickers adapt (the shell and the manager tile drop "me"). Receiving a tile
into `user:<self>` by transfer is refused the same way (D39's bound).

**The confused-deputy clamp.** An element holding the workspace-management
grant (`xbin:writer` — the manager tile ships with it) may create tiles, but
when a signed-in human is attributed on the call (frame/terminal
principals), the path rule above applies to that human too.
Granting a user the manager tile never extends what they may create;
unattributed automation (instance tokens, the bootstrap owner) keeps plain
capability semantics.

**Terminal-plane grants.** A non-admin's terminals run restricted
(docs/isolation.md): beyond the kernel lockdown, they get **no live tile-API
token** unless the user has `termApi`, and — on workspace tiles and
personal ones whose owner has no personal network — **no internet egress**
unless `termNet`. Terminals opened on an **org-owned** tile take that org's
*network sets* instead (§Network sets, D54): members get the org network
without `termNet`, and a set may even grant host networking; otherwise host
networking stays admin-only. On a **personal** tile whose owner has network
sets, the owner's *personal network* is added (§Personal tiles, D88). An
account with `noTerminal` gets no terminal anywhere. Grant `terminal` levels
only if you mean root in that directory.

**A session inside a tile is that tile's.** A terminal or agent session
(`/ws/term?cwd=`, `POST /api/xbin/term/sessions`, a resume, a restart, a
person's workspace agent's start) may open in a directory *inside* a tile —
`cwd=apps/crm/src` — and it is decided on the **registered tile that
directory lies in**, exactly as a session on the tile itself: the person's
level there (its exact entries, its owner, its org, §Ownership — D31), the
org's network sets and harness rules, the deployment target, the
partition, the terminal token and `XBIN_COMPONENT`, who may reattach, drive,
list or restart it, and its past sessions in the history. The directory's
own path never decides: an exact `apps/crm: none` (or `read`) beside
`apps/*: terminal` gives no shell anywhere in apps/crm, and a personal
pattern gives none inside an org's tile. The directory is only where the
session starts and what it may write: it alone is bound read-write, the
rest of the tile read-only, as before. It must be a real directory of the
tile — one reached through a link (`apps/a/sub -> ../b`) is refused. The
source reads (`/code/*`, `/git/*`) and `/ws/term/env` decide a directory
inside a tile on its tile the same way.

**User management API** — gated by `xbin:users` (distinct from
`xbin:admin`, so a dedicated user-admin tile can hold just this; admin
implies it):

```
GET    /api/xbin/whoami            caller identity + permissions (any principal)
GET    /api/xbin/users             list (no hashes)
POST   /api/xbin/users             create {id,name,role,email?,tiles:{path:level},
                                   termApi?,termNet?,password?|sso,
                                   noPersonalTiles?,noTerminal?,sets?,netSets?}
                                   (canCreate? still accepted — deprecated, ignored)
PATCH  /api/xbin/users/<id>        update (fields overlay; +password reset;
                                   the personal plane by presence, D88)
DELETE /api/xbin/users/<id>        remove (revokes their sessions)
DELETE /api/xbin/users/<id>/sessions  sign out everywhere (D53)
GET    /api/xbin/defaults          provisioning defaults: defaultTiles,
PUT    /api/xbin/defaults          newUsers (the new-account seed), tileCreation,
                                   personalDefaults (the live personal plane, D88)
GET    /api/xbin/auth-settings     sign-in policy: token login, SSO config +
PATCH  /api/xbin/auth-settings     group sync, SSO-only mode
POST   /api/xbin/auth-settings/sso/test   probe the provider (D53)
GET    /api/xbin/net-sets          network sets (D54): {sets, attachedTo, heldBy}
PUT    /api/xbin/net-sets/<name>   {rules} — create/replace; restarts attached
                                   orgs' and holding users' net-declaring tiles
DELETE /api/xbin/net-sets/<name>   refused (409) while an org, a user, the
                                   personal defaults or the seed holds it
```

(The pre-tiers body — `tiles` as an array + a global `terminal` bool — is
still accepted: array entries load as `write`, or `terminal` when the flag is
set; `users.json` migrates the same way on load. See
changes/2026-07-11-tile-access-tiers.md.)

The admin console's **Users** tab and `bx user ls|add|set|rm` drive these.
Passwords are Argon2id-hashed in `data/users.json` (0600); sessions are
server-side (delete/edit revokes immediately) and drop on restart.

## Accounts, invites — and no self-signup (D22)

Accounts are **only ever created by an admin** (`POST /users`, `bx user add`,
the admin tile) — there is no self-registration surface at all. Credential
delivery has two shapes:

- **Admin-set password** — as before; tell the person out of band.
- **Invite link** — create the user *without* a password and the API returns a
  **single-use, 72h** link (`/login?invite=…`; token hashed at rest). The
  invitee opens it, sets their own password, and is signed in. Re-minting
  (`POST /users/<id>/invite`, `bx user invite`) invalidates the previous link
  and doubles as reset-by-link; redemption is login-throttled. The xbin app
  redeems the same link (*Join with an invite*) through `POST
  /api/xbin/invite/check` and `/invite/redeem` — same single use, same
  throttle, a password under 8 characters refused without spending it
  (§Device login).

The account row is deliberately **credential-agnostic**: a user is an ID plus
however their credential arrives — an admin-set password, an invite-redeemed
one, or an **SSO identity** (below) bound to the same row via the same
no-self-signup rule (the IdP asserts identity; a workspace admin — or a
domain allow-rule they configure — still decides who gets an account).

## SSO sign-in (D51)

One provider per workspace, configured in the admin console's sign-in
security panel (or `PATCH /auth-settings {sso:{…}}`): **generic OIDC** —
authorization code + PKCE, ID token verified against the issuer's JWKS —
with presets for **Google Workspace**, **Keycloak**, **Okta**, **Microsoft
Entra**, and **authentik** (on-prem presets take your issuer URL), plus a
**GitHub** OAuth2 path (GitHub has no OIDC; identity is the account's
verified primary email from its API). *Apple is deliberately unsupported*:
it has no static client secret (an ES256 JWT minted from a downloaded `.p8`
key) and private-relay emails defeat the domain rule.

Who gets in stays yours to decide, two ways (both may be active):

- **Email binding** — set `email` on a user row (`bx user set <id>
  --email a@corp.com`, the users table, or `PATCH /users/<id>`). A verified
  IdP sign-in for that email lands on that account — including admins.
- **Domain allow-rule (JIT provisioning)** — list allowed domains in the SSO
  config; a first sign-in with a verified email under one auto-creates a
  `user`-role account (id derived from the email local-part, credential-less
  — SSO *is* the credential) carrying the **new-account defaults** below.
  The Google preset additionally requires the Workspace `hd` claim to match,
  so a consumer Google account can't slip through. No domains configured =
  binding-only.

**Pre-provisioning (D52).** An SSO-only account can be created ahead of the
first sign-in without a password *or* an invite: the add-user form's
*sign-in: SSO* mode, `bx user add <id> --sso --email a@corp.com`, or `POST
/users {sso:true, email}`. It is the same credential-less row the invite flow
makes, minus the link — the email is what the IdP sign-in resolves to. Use it
to hand out tiles/org roles before people arrive, or to admit a single
outside address without opening its whole domain.

**New-account defaults (D52).** Admin console → orgs → *new accounts* (`bx
defaults`, `PUT /defaults {newUsers}`) is the seed **every** new account
receives at creation — admin-added, invited, or JIT-provisioned: tiles
(pattern → level), `termApi`/`termNet`, **org memberships** (org +
level + Create knob), and the personal plane (D88): the `noPersonalTiles` /
`noTerminal` switches — OR'd in, so a seed can only *restrict* a fresh
account ("new SSO users get no terminal until someone vouches for them") —
and permission / network sets, unioned. (Its `canCreate` list is deprecated
and inert, D82.) It is copied onto the row as a
*union* with whatever the creator specified (the request wins per tile
path), after which the row is edited like any other; changing the defaults
later never touches existing accounts. It never grants `admin` — workspace
or org — so an allow-listed domain can't mint administrators; promote by
hand. This is the "everyone from corp.com lands in org *corp* as a
developer" setting. (Contrast `defaultTiles`, the *live* visibility baseline
evaluated on every check, D27.)

**Group sync (D53).** Each org can carry **IdP-group rules** (admin console
→ organisations → *IdP groups → members*; `PUT /orgs/<org>/sso-groups`;
`bx org sso-groups`): *group X → level, create, org-admin*. At **every SSO
sign-in** the provider's groups for the user are reconciled against the
rules: memberships the rules want are created (or re-set to the rule's
knobs) with provenance **`via: "sso"`** — shown as ⟳ *synced* in the
console — and a synced membership whose group **or rule** has disappeared
is **removed**. Several rules on one org union (highest level, create OR,
admin OR). Manual memberships are **never touched**: when a manual row and
a matching rule coexist the manual row wins (delete it to let sync take
over); an admin can *detach* a synced row (`via: ""`) to make it manual.
Suspension survives a re-sync. If the provider **fails** to return groups —
API error, scope not consented, claim absent — **nothing is removed**
(unknown ≠ empty): the failure is recorded on the user and shown in the
console's sign-in tab, and the sign-in still succeeds. Rule edits apply at
each member's next sign-in. The groups each user's last sign-in carried are
kept (`ssoGroups`) so the console offers real group names when you write
rules. Default-org seeds (§New-account defaults) are manual rows.

**Workspace admins by group (D53).** `adminGroups` in the SSO config lists
provider groups whose members are **workspace admins** (`roleVia: "sso"`).
Guards: only an admin role granted by a rule is ever revoked by sync (a
hand-promoted admin is never demoted by the IdP), the **last enabled admin
is never demoted** (the revoke is retried at the next sign-in once another
admin exists), and every role change is audited. Use a group only IdP
admins can edit — never one people can join themselves.

**Provider notes.** *Generic OIDC*: the claim named by `groupsClaim`
(default `groups`) is read from the ID token, then from UserInfo; some IdPs
need an extra scope to emit it (`groupsScope`, e.g. Okta's `groups`). Okta:
add a Groups claim to the app (filter *matches regex* `.*`). Keycloak: a
*Group Membership* mapper (values are paths like `/sales`). Entra: enable
the groups claim on the app registration (values are object IDs unless the
app emits names; >200 groups overflows to an absent claim = recorded
failure). *GitHub*: groups are the account's teams as `org/team-slug` plus
its orgs as `org`; needs the `read:org` scope (an existing authorization
re-consents once). *Google Workspace*: the ID token never carries groups —
sign-ins query the **Cloud Identity API** (`searchDirectGroups`) with the
`cloud-identity.groups.readonly` scope; enable that API on the OAuth
client's GCP project; groups are named by their **email**
(`sales@corp.com`); only direct memberships count. Extra scopes are
requested only while rules exist. All group calls are bounded (8 s) and a
timeout is just a recorded failure.

**Connection test.** *Test connection* in the console (`POST
/auth-settings/sso/test`) runs OIDC discovery + a JWKS fetch (or checks the
GitHub API) for the stored config or the unsaved form — a typo'd issuer is
caught before the first user clicks the button. It makes its requests the
way a sign-in does (§Where SSO requests go), so what it reports is what a
sign-in will meet. A failure is said in xbind's words: the status the
provider answered (`answered 404 Not Found`), a refusal, or a fixed
sentence (`the answer isn't JSON`) — never the provider's own text.

**Where SSO requests go.** Every request xbind makes for SSO — discovery,
the JWKS, the token exchange, UserInfo, GitHub's and Google's group APIs,
and the connection test's — goes through one client:

- **Addresses.** A provider on **loopback or a private network** (a
  Keycloak beside xbind, an IdP on the LAN or a tailnet) is reached as
  before. Refused: **link-local** addresses (`169.254.0.0/16`,
  `fe80::/10` — where the clouds' metadata service sits), the clouds'
  **metadata** addresses off link-local (`fd00:ec2::254`, `fd20:ce::254`,
  `fd00:c1::a9fe:a9fe`, `100.100.100.200`, `168.63.129.16`), unspecified
  and "this network" (`0.0.0.0/8`, `::`), multicast and broadcast —
  including those addresses inside IPv4-mapped and NAT64 forms. The
  address is judged as the connection is made, on the address actually
  connected to, so a name that resolves elsewhere a moment later reaches
  nothing; and it is judged for every URL the discovery document names
  (`jwks_uri`, the token and UserInfo endpoints) as for the issuer.
- **Redirects**: at most 3, and only on the request's own scheme and host
  (`https://idp.corp/a` → `https://idp.corp/b`, never to another host).
- **http and https** only; 20 s per request; an answer larger than 1 MiB
  is refused. A discovery document without an http(s)
  `authorization_endpoint`, `token_endpoint` and `jwks_uri` is refused.
- **Failures in xbind's words.** An answer other than 200 becomes its
  status code — and, from a token endpoint, its error code when it is a
  standard one, RFC 6749's or GitHub's (`answered 401 Unauthorized
  (invalid_client)`). No
  response body, reason phrase or banner of the far end reaches the
  connection test, the server's log, or a user's group-sync error.
- **`HTTPS_PROXY`** is honoured as before. Through a proxy xbind judges a
  URL that names an address, and the proxy's own address; the proxy
  resolves names, so a name is the proxy's to judge.

**SSO-only mode (D53).** `passwordLoginDisabled` (sign-in tab → *SSO-only
sign-in*; `PATCH /auth-settings`) refuses password sign-in and invite links
for **non-admin** accounts — they use the IdP only. **Admins keep password
sign-in** as the break-glass path, so a broken IdP config can't lock the
workspace; enabling needs a ready provider, and removing SSO clears the
mode. The login form stays (the page can't know who is typing) with a note.

**Last sign-in.** Every successful sign-in stamps `lastLogin`/`lastLoginVia`
(password | invite | sso | device) on the account — an SSO one also
`lastSSO`, what bounds device logins under SSO-only mode (§Device login).
The console's *never signed in* and *stale 30d+* filters and its offboarding
bulk-disable run on them.

Requirements and mechanics: the daemon needs **`--external-url`**
(`XBIN_EXTERNAL_URL`) — the stable public console URL the redirect URI
`<external-url>/login/sso/callback` is registered under at the IdP; an
explicitly-unverified email always refuses; a disabled account refuses (and
its sessions die, as everywhere); logins and JIT provisioning emit audit
lines. The client secret is stored in `data/users.json` (0600, masked from
every terminal mount — the vault can't hold it: it's sealed at boot, and
login must work before an admin can unseal) and is write-only through the
API. SSO's requests go where §Where SSO requests go says (`HTTPS_PROXY`
honoured). Password login stays available alongside SSO;
sessions, TTLs, throttling, and the sessions tab treat SSO logins exactly
like password ones.

## Device login (the native app)

Decision: D93. The xbin app (iOS first) signs in to a workspace with a
**device key**: a P-256 key generated in the phone's Secure Enclave, unlocked
with Face ID / Touch ID, one per workspace. It never leaves the device; the
server keeps only its public key, on your user row. Beside it the app keeps a
second key of the same kind, **ML-DSA-65**, made for when P-256 is no longer
safe enough: it makes that key by itself, signs with both in one Face ID
prompt, and `GET /api/xbin/devices` says `mldsa65` for a device that does.
Today the P-256 signature is what counts, so a phone without the second key,
or with an app from before it, signs in as ever, and sign-in is no safer for
the second key yet: it is there so that P-256 alone can be refused one day.
The P-256 key signs for the second one, so nobody else can name a second key
for your phone. Device login needs a user
account — the bootstrap owner token has none.

- **Adding a device.** The shell's top bar → its last button → **Settings** → **Devices** →
  **Add a device** (the settings window, D341; a shell on an xbind from
  before it: the small menu's **add a device**) shows a QR code and the raw
  `xbin://enroll?u=<address>&c=<code>` link: a one-time code, valid 5
  minutes, that enrolls one device *for you*. Scan it with the app (*Log
  in* → *Scan QR code*), or open the link on the phone — on a phone's
  browser (a touch screen) the panel offers it as **Open the xbin app on
  this phone**, one tap into the app with the code (D276). Alternatively sign
  in inside the app with your password or SSO — it asks the workspace which
  sign-in methods it offers (`GET /api/xbin/login/methods`), then enrolls
  itself the same way.
- **The address your phone uses.** The panel's QR code carries the address
  the app will connect to — the workspace's own address by default (below,
  *Which address*). When this browser reaches xbin through something the
  phone can't use — an SSH tunnel to `localhost`, a proxy on your laptop —
  type the address the phone *can* reach (an `http(s)://host[:port]`
  origin, nothing after it) in **address your phone uses**: the link and
  the QR code are rebuilt with it, and this browser remembers it for next
  time (empty it to go back). It only changes where the app connects; the
  device still signs the workspace origin the enrollment records.
- **Invites in the app.** An invite link (`<origin>/login?invite=…`) can
  also be opened in the app (*Join with an invite*): it shows whom the
  invite is for, asks for the new password and signs in — the same
  single-use redemption as the web page (`POST /api/xbin/invite/check`,
  `/invite/redeem`), under the login throttle.
- **Adding one proves it's you (step-up).** A device keeps signing in long
  after the session that added it, so a code is minted only for a sign-in
  from the **last 10 minutes** — otherwise the panel asks for your password
  again (or, for an account without password sign-in, to sign in again). A
  stolen browser session alone can't enroll a device. Wrong passwords count
  against the login throttle. **A device login counts as a sign-in here**:
  it is a fresh signature with the device key, behind Face ID — so the app
  can add another device (show a code for a second phone or tablet) within
  10 minutes of signing in with its key, without a password; past that, a
  device session needs the password like any other. The app's password or
  SSO sign-in counts the same way.
- **Signing in.** The app asks for a challenge, signs it with the key (one
  Face ID prompt) and gets a **session** — the same human session a browser
  login gets (12 h idle / 30 days max, `XBIN_SESSION_*_TTL`), carried as
  `Authorization: Bearer`, reaching exactly what your browser session
  reaches. Sessions live in memory: after an xbind restart the app simply
  signs in again. The admin sessions tab lists them (`via: device` / `app`).
- **Only the app holds it.** The session is used by the app's own code — the
  tile list, terminals, agent sessions, minting frame tokens. Tiles in the app
  run exactly as in a browser: sandboxed, with their own frame token, never
  your credential.
- **Opening a chrome tile, signed in** (D100). The app opens
  a chrome tile — one that acts as you, so never under a frame token — in a
  web view of its own, signed in (D125; Safari before): it asks for a
  one-shot link (`POST /api/xbin/web-ticket`, only from a device-key
  session), valid **60 seconds**, and opens it; the browser gets an
  ordinary session of the same account and lands on the page asked for —
  a path on this workspace, never another site. That browser session is
  tied to the device: it ends when the device is removed or the app signs
  out of the workspace, it lives no longer than the device sign-in it came
  from (and, for an SSO-bound account, the IdP's window below), and it
  keeps that sign-in's time — so it is only as "recent" for the step-up
  above as the device login was. The link works once. Opening it never
  signs a browser in by itself: a browser already signed in as you just
  lands on the page, one signed in as someone else is refused, and a
  signed-out one shows **"Continue as <your name>"** — the account the link
  belongs to — and signs in only when that button is pressed on that page.
  Anyone can make such a link for *their own* account and send it to you
  (a chat message, an email, a QR code); opened from another app it looks
  exactly like the xbin app's own open, so the page is what protects you:
  **only press Continue if you just opened the link from your own app**,
  and check the name. (A link followed from a web page — this workspace's
  included — is refused outright.) Failed attempts count against the login
  throttle, and each browser sign-in is in the audit log.
- **Over the app tunnel** (D204, [app-tunnel.md](/docs/app-tunnel.md)). With
  the workspace's iroh tunnel on, the QR code also carries how to reach the
  tunnel, and pairing ends with a six-digit code shown on both the phone and
  the computer that showed the QR: confirm only if they match. Over the
  tunnel the app signs in with its device key as always; a session opened
  there works only there. A workspace can refuse the app anywhere else
  (iroh-only).
- **How many devices** (D204). A person may have **one** app device paired
  unless the workspace says otherwise: admins set the workspace default
  (1–32; admin console, `bx app limit <n>`, `PUT /api/xbin/devices/limits`)
  and a per-person override (0–32, the Users tab's devices…, `bx user set
  <id> --max-devices n|default`, `PATCH /api/xbin/users/<id>
  {maxDevices}`). It is checked when a device is added: at the limit the
  enrollment is refused with "you have N devices; this workspace allows M
  per person — remove one first (an admin can raise your limit)". Lowering
  it removes nobody's device — devices already paired stay until removed.
- **Managing devices.** The same *devices* panel lists your devices (name,
  platform, last sign-in and its IP) with **remove**, and under each one its
  **push registration** (what it is notified about, when it was last sent
  one, and whether the relay wants a new handle) with its own **remove** —
  it stops notifications to that device and ends its Live Activities
  without signing it out, but only until the app is next opened: the app
  registers again then (to stop them for good, turn the app's
  notifications off in the device's Settings, or remove the device);
  registrations made before a device was enrolled are listed on their own.
  While phone notifications are off for the workspace the panel says so
  first — under *Add a device*, or the dialog's opening line (the dialog
  keeps it away while a code is on screen for a phone to scan, and shows it
  again once the phone is added or the flow ends) — in xbind's words (`GET /push/status`), with or without a registration, and a
  workspace admin gets **Turn on** beside them (one click, no confirmation:
  `PUT /push/config {}`; D396); on an xbind without that route it keeps
  its older sentence while a registration waits. Admins see and remove any
  user's devices in the admin console's Users
  tab. Removing a device ends
  every session it opened at once — and the frame and asset tokens those
  sessions minted — and drops its push registration. The app signing out
  of the workspace does the same short of removing it: every session
  opened with that device's key ends (earlier ones the app replaced, and
  the web sessions any of them opened) and its push registration goes
  (a device registers push only under its own id, and a registration any
  other sign-in made ends with that sign-in).
  Changing your password can remove your other devices in the same
  step (*and remove my app devices* in the password form; the phone making
  the change keeps its own).
- **Phone notifications** (D393). xbind's own page `/xbin/devices` (so
  every workspace has it with its xbind) shows, under the devices, where
  notifications go — `/xbin/devices#push`, from the routes of
  [protocol/devices.md](/docs/protocol/devices.md) §Push notifications. Its
  first line is xbind's sentence: whether push is on for the workspace and,
  if not, why. A workspace admin also gets **Turn on** (push is off until
  an admin turns it on; one click: the relay and key kept from before, else
  the default relay) or **Turn off…** (asked once; the key and every
  registration stay), the relay's host, the key's last check, the counts,
  and the last errors — when, who, which phone, what happened; when the
  environment sets the relay (`XBIN_PUSH_RELAY` with
  `XBIN_PUSH_RELAY_KEY`) it says so and offers no button. Everyone gets a
  table of their own registered phones — each by its device's name, what
  it takes, its last try and result in xbind's words, sent, failed, and
  *needs a new handle* when the app must register again —, **Send a test
  notification** with each phone's answer (or why xbind refused to send
  one), and their log: their last notifications, when, from (a tile,
  xbin, their workspace agent) and what happened, an alert taken back
  from the phone since on the same row. An admin sees registrations and
  errors, never another person's notifications. `bx push` says the same
  in a terminal ([bx.md](/docs/bx.md)). Wherever the off state is said to
  someone who may turn push on, the switch is beside it (D396): Settings ›
  Notifications' first row ([elements.md](/docs/elements.md) §The
  notification inbox) and Settings › Devices (both **Turn on**, one click),
  and the setting's home, the admin console's workspace → **xbin app** →
  **Phone notifications**: *Send notifications to phones*, on (`PUT
  /push/config {}`) and off (`DELETE`; the relay key and every registration
  stay, so on again needs nothing in the apps) with no confirmation —
  checked and greyed, said so, where the environment sets the relay —, and
  under it the relay's host, who turned it on or off and when (the person,
  "via tiles/admin" when it was the console's switch), the relay key's last
  check, the registrations and how many wait
  for a new handle, the counts since xbind started and the last errors
  (when, who, which phone, xbind's words). While push is off and a phone
  is registered, admins also get a banner in their shell saying so, with
  **Turn on** beside it (one click), and a row in the admin console with
  "turn on…" to its xbin app tab
  ([protocol/devices.md](/docs/protocol/devices.md) §Push notifications).
- **Rules kept.** Enrollment codes, challenges and sign-ins count against
  the login throttle; a disabled account can't sign in (and its app
  sessions die). "Sign out everywhere" ends app sessions too and voids
  pending enrollment codes; enrolled devices stay unless the admin removes
  them as well (the console asks; `?devices=1`, `bx user signout --devices`)
  — a device signs in again without a password, so remove them when
  handling a compromise.
- **The IdP stays in charge** (D93) of every account whose only way in is
  SSO: in **SSO-only mode** (D53, which also refuses the app's *password*
  sign-in for non-admins, like the sign-in form) every non-admin, and — in
  any mode, once SSO is configured — every account **without a password**
  (provisioned by SSO, or made admin by an SSO group). Such a device signs
  in only while the user's **last SSO sign-in** (web or app) is within the
  session max TTL (30 days by default), and the session it opens ends when
  that window does. Past it the app gets `403` with `"reauth": "sso"` and
  runs the SSO sign-in again — the device stays enrolled. So removing
  someone at the IdP still ends their access within the session TTL,
  devices included. An account that can still sign in with its password —
  outside SSO-only mode, or an admin in it — has devices that aren't bound
  (the IdP is not its only way in), and nobody's are once SSO is removed.
- **Which address.** A device signs the server origin it enrolled with: the
  `--external-url` origin when set, otherwise the address your browser used
  when you minted the code. If you reach xbind under several names, set
  `--external-url` before enrolling devices. An *address your phone uses*
  changes only where the app connects: the enrollment answer still names
  the recorded origin, and that is what the device signs — which is why the
  server checks the signature against the recorded origin, not the
  address a login arrives on.

Routes: `GET /api/xbin/login/methods`, `POST /api/xbin/invite/check`,
`POST /api/xbin/invite/redeem`, `POST /api/xbin/devices/enroll-code`,
`POST /api/xbin/devices/enroll`, `POST /login/device/challenge`,
`POST /login/device`, `POST /api/xbin/login`,
`GET /login/sso?app=1`, `POST /login/ticket`, `POST /api/xbin/web-ticket`,
`GET /login?ticket=`, `POST /login/web-ticket`, `GET|DELETE /api/xbin/devices`,
`GET /api/xbin/users/<id>/devices`, `GET|PUT /api/xbin/devices/limits`
([protocol/core.md](/docs/protocol/core.md),
[protocol/devices.md](/docs/protocol/devices.md)). The
exact signed message and a test vector for client implementers:
`native/spec/device-login.md` in the source tree.

## Disable, suspend, and asking for access (D34/D36)

Two pause switches, scoped to who holds them: a **workspace admin disables
an account** (`PATCH /users/<id> {disabled:true}`, `bx user set --disable`)
— login, sessions, frame/terminal tokens and invite redemption all refuse,
but every row, membership and owned tile stays, so re-enabling restores the
user exactly. Guarded against lockout (not yourself, not the last enabled
admin). An **org admin suspends a member** (the member row's `suspended`
knob): that one membership confers nothing while set — org-tile level,
org shares, create, adminship, set-conferred term flags — and reinstating
is unchecking the box. Org-level moderation without touching the account.
A third, lighter switch: **sign out everywhere** (`DELETE
/users/<id>/sessions`, `bx user signout`, the users table's row menu) ends
every browser and app session, terminal token and frame token of one user
and voids their pending device-enrollment codes, without changing the
account — they can sign in again. Their enrolled app devices can too,
unless removed with it: `?devices=1` / `bx user signout --devices`, and the
console asks when there are any.

**Self-service credentials (D38).** Signed-in users rotate their own
password (`POST /account/password`, the shell's my-account section) after
proving the current one — optionally removing their app devices in the same
step (`removeDevices`). Org admins may re-mint invite links for NON-ADMIN
members of their orgs — delegated reset-by-link; admin accounts stay
ws-admin-only to reset.

**Shared screens and folders (D37/D55).** A ws-admin-curated default screen
seeds every new user's first screen; org screens are member-visible layouts
with an `edit` knob (admins | write | members) governing who may rearrange
— server-enforced on save. Editing is explicit, dashboard-style: the shell
shows an org screen read-only, an editor opens a local **draft**, and only
*Save and update for everyone* publishes it. Every save names the
**revision** it was based on; a stale save is refused with the current
screen so the editor can reload theirs or overwrite — nobody clobbers
anybody silently. Drafts are personal (they live in the editor's own
layout pref and survive a reload); rename/knob changes are org-admin acts
that never bump the revision. The same store and rules cover **shared
sidebar folders**: the curated tree under an owner section — `ws` for
workspace-owned tiles (ws-admins curate) and `org:<id>` for an org's tiles
(its admins curate) — which members see read-only. Creation, rename, knob
and delete stay org-admin acts; suspended members see nothing; ws-admins
see and may edit everything.

And the people-plane request loop: any signed-in user can **ask for access**
(`POST /access-requests`, `bx access <tile> request`, or simply navigating
to a tile they can't read — the 403 is a request-access page naming the
owner). Whoever manages the tile (its user-owner, the owning org's admins,
or a ws-admin — the same set that shares it) sees the queue in the
organisations tile and approves into an exact ACL entry or dismisses;
requesters can withdraw. No more out-of-band "can someone give me…" pings —
and no more over-granting because asking was harder than widening.

### Hostname-granular egress (D35)

The `net` binding vocabulary has a FILTERED internet form:

```
bx bind apps/scraper net=internet:api.stripe.com:443,files.stripe.com
```

Egress is then restricted to the named destinations — hostnames are
enforced by the relay's **DNS pinning** (the relay terminates the sandbox's
DNS; it pins the addresses that allowed names resolve to and admits only
those flows; a name resolving into the LAN pins nothing, so DNS rebinding
can't cross `net:internet`'s public-only line). IPs/CIDRs with optional
ports work too. On the delegation side, allowance entries grant with globs
and CIDR containment: `net:internet:*.stripe.com` lets an org admin approve
any stripe host, and `net:lan:10.0.0.0/8` covers every narrower
`lan:10.x/nn` binding — org admins carve subnets out of the grant they were
given. For richer filtering (L7 rules, rotating CDN sets) run a filtering
net-provider tile and bind through it.

## Ownership, organizations & delegated approval

The multi-user grouping model (D24–D28).
Everything lives in the identity store (`data/users.json`) — outside the
workspace, so no terminal or tile can edit it.

**Ownership (D24).** Every component may have an owner: `user:<id>` or
`org:<id>` (absent = workspace-owned, admin-managed). Ownership is assigned
at creation (a human creator becomes the user-owner; `owner: "org:<id>"`
creates an org-owned tile) and is transferable (`POST /owner`). A user-owner
holds implicit `terminal` on their tile and manages its ACL — **sharing is an
ownership right**: the ws-admin, the user-owner, and the owning org's admins
may edit a tile's exact `user:`/`org:` ACL entries (`PUT /access`).

**Orgs (D25).** An org is a flat member list — no teams. Each member carries
`{level: read|write|terminal, create, admin}`: `level` applies org-wide to
every tile the org **owns** (org admins get terminal implicitly); `create`
gates creating new org-owned tiles; `admin` is org management (members,
org-tile ACLs, transfers, exercising allowances). UI presets: **Admin**
(terminal+create+admin), **Developer** (terminal+create), **Viewer** (read).
Tiles can also be **shared to an org** (an `org.Tiles` entry — all members
get that level, wherever the tile lives). New accounts can auto-join orgs
through the new-account defaults (§SSO sign-in, D52) or at creation
(`POST /users {orgs}`); IdP-group rules keep memberships in step with the
directory (§Group sync, D53 — such rows carry `via: "sso"`); the org-only
tile-creation policy (§Create permission) makes org membership the only way
a non-admin gets to create tiles at all. Single memberships are edited with
`PUT`/`DELETE /orgs/<org>/members/<user>` (org admins included) — the
whole-list `PATCH /orgs/<org> {members}` remains for bulk edits and never
changes provenance.

**Effective access (D31 — "your perms on an org tile are your perms in the
org").** Resolution order:

1. workspace-admin / the tile's user-owner / an org admin of the owning org
   → terminal;
2. an **exact per-user entry is authoritative** — it sets the level outright,
   *down as well as up*, and `none` is an explicit exclusion (this is the
   per-tile override/share device, written via `PUT /access`, owner-gated);
3. otherwise levels union — but an **org-owned tile is governed by the org**:
   member level + shares its owners sanctioned. The user's own pattern
   entries (D16) and workspace `defaultTiles` (D27) apply to workspace/user-
   owned tiles only — they never leak access into org tiles, and adding a
   broad workspace pattern can't cross an org boundary.

`defaultTiles` remains the baseline visibility every user gets on the
workspace plane (the scaffold seeds welcome/apidocs/organisations read).

**Policy ceilings (D20, re-keyed).** Deny/mayCall rows still cap what any
tile may be *granted* — workspace rows plus, for org-owned tiles, the owning
org's rows and every attached permission set's rows (restrictive union; any
deny wins; humans are never subject to ceilings).

**Delegated approval (D26/D32).** A ws-admin can give an org an
**allowance** — target patterns its **admins** may approve on org-owned
tiles themselves:

```
res:<glob>[@<role>]   gpu:<glob>   cap:<glob>
net:internet | net:host | net:lan:<glob> | net:provider:<tile-glob>
iface:<service>[@<tile-glob>[#<instance-glob>]]
ingress:host:<glob> | ingress:zone:<glob> | ingress:listen:<port|lo-hi>
tile:<pattern>[@<role>]
```

Entries validate per class at write time — a typo can't silently over- OR
under-delegate. (Organisation *network-set* rules, D54 below, are exactly the
`net:` forms without the prefix — `internet`, `internet:<host|glob|ip|cidr>
[:port]`, `lan:<ip|cidr>[:port]`, `host`, `provider:<tile-glob>` — and an
org's attached sets fold into its allowance automatically; an `org.allow`
`net:` entry wider than the sets passes the allowance check and is then
refused by the ceiling, so put reach in sets, not in extras.) The D32
qualifiers scope delegation precisely: `@<role>`
caps the delegable role (`tile:apps/warehouse@reader` delegates *consuming*
the warehouse, never admin on it; bare entries delegate any role — prefer
the cap), and `iface:api@apps/warehouse#dev` pins an interface allowance to
one provider tile and one *instance* — "the dev instance of the api, only"
is expressible. Anything is delegable — a high-trust org can get
`cap:containers`, `cap:open-links` or publication rights — **except
`xbin`/`xbin:*`**: an
element granted `xbin@admin` *is* a workspace admin, so delegating it would
make org admins ws-admins transitively (rejected at write, ignored at
evaluation). **`cap:sandboxes`** has the same floor (D120): a workspace
admin chooses the sandbox managers, so no entry covers it — `cap:*`
included — and an entry naming it is refused. Grants wholly inside one
org's owned tiles (intra-org wiring) need no allowance. Every approval still runs the ceiling check and is
recorded with the actual approver (`approvedBy`/`approvedAt` on the grant
row + the audit log); revokes/unbinds are always allowed for the owning
org's admins. Element principals never approve — tiles request, humans
decide.

**Provider-side consent & visibility (D33).** Approval rights run on BOTH
edges of a grant. The consumer side is D26 above (the requesting tile's org,
within its allowance). Independently, **admins of the org that OWNS the
TARGET property** — the target tile, a `res:` scope's tile, a provider being
bound — may approve the request (consenting to share their own property
needs no allowance: sharing is an ownership right, the same D24 rule that
lets a user-owner share their tile) and may revoke/withdraw at any time.
They also *see* their consumption: the org-scoped `/grants` and `/bindings`
views include rows targeting their property, marked `direction: provider`.
Terminator tiles follow the same logic (D41): hosts/zones routed through an
org-owned terminator are consented by that org's admins — never host ports
or the builtin listener.
And requesters are never blind: any signed-in user sees their own writable
tiles' grants and pending requests (`direction: mine`) with
who-can-approve hints — a tile waiting on an approval isn't a silent dead
tile.

**Transfers (D39).** Moving a tile between owners changes which ceilings,
allowances and org levels govern it — so every transfer surface previews
the impact first (`GET /owner/preview`): your own access can DROP
(owner-terminal → your org level), and bindings whose targets the new
owner's ceilings deny are unbound on transfer with backends restarted so
enforcement bites immediately. Receiving a tile into an org requires that
org's Create knob — transferring in is creating, capability-wise.

**Everyday ownership rights.** The same owner set (user-owner / owning-org
admins / ws-admin) also controls a tile's **lifecycle** (`POST /lifecycle` —
disable your own runaway tile at 2am) and reads the org's **policy rows**
(`GET /orgs/<org>/policy` — the ceilings your approvals can trip on; writes
stay ws-admin).

**Resource ceilings (D203).** A tile that asks for more memory, disk or
sandbox/VM room than the workspace default (the manifest's `limits` and
`vm` keys, elements.md), or meets its cap, is decided by a human: a
workspace admin, always; or an admin of the org that owns the tile, up to
the org's **per-tile ceiling** for that kind — `PUT /orgs/<org>/limits`
(workspace admins only; `GET /orgs` shows it to org admins). A kind with no
ceiling leaves org admins nothing to approve above the default. A value
must also fit the workspace (isolation.md §Resource limits); only a
workspace admin may override that (`force`). The owner set above — and the
tile's managers — may revert a raise, since narrowing is always safe. The
tile's own credentials (its frame, backend, terminals, agents) never
decide, and the admin console decides only under an admin driver. Every
decision is recorded with its approver in `data/tile-limits.json` and the
audit log.

**Session limits (D320).** How many terminals and agent sessions a person
may have open: the workspace's limits (for each person, a named person's
own, the total) are a workspace admin's; an org's (for each person on its
tiles, a named person's own there) are its admins' and a workspace
admin's — an org only narrows what the workspace allows. Set as a person's
own act (`PUT /api/xbin/limits/sessions…`, the same actors as above),
never by a tile's credentials, view-as or a person's workspace agent; read
by anyone for themselves (isolation.md §Sessions per person).

**Agent constraints (D229).** An org says what agents may do on its tiles:

| Rule | Values | Governs |
|---|---|---|
| `workspaceAgent` | `on` (default) · `off` | whether people's workspace agents may work on the org's tiles at all |
| `harnesses` | `any` (default) · a list of harness ids (`xbin`, `claude`, `codex`, …) | which coding agents an agent session on its tiles may run — for the person who opens one themselves and for a workspace agent alike. A list written before a coding agent existed allows it: xbind adds a coding agent its catalog didn't have when a list was stored (xbin Agent, D342) to every list that allows anything, and once that list is written again leaving it out is a choice; an empty list stays empty |
| `models` | `any` (default) · `private` · a list of LLM connector ids (an upstream, or `upstream/model`) | which models may see its tiles' data: a workspace agent's current model must satisfy it |
| `web` | `ask` (default) · `allow` · `never` | what a workspace agent's conversation that holds the org's data may do on the web (D239): read only URLs its person approves one by one, read freely within the workspace's policy, or not read the web at all for the rest of that conversation |
| `mcp` | `any` (default) · `org` | which MCP servers such a conversation may use: any the workspace's policy allows, or only the MCP tiles under the org |

The workspace has the same rules as **outer bounds**, plus the
mode for whose credentials serve a coding agent's model calls: `own-first`
(the default: the person's own sign-in when they have one, else the LLM
connector), `connector-first` (the connector, unless the person chose
their own sign-in for that harness or session) or `connector-only` (own
sign-ins are not used).

- **Filtering follows the tile's org, on every call.** A tile falls under
  the org that owns it and every org it is shared into, and under the
  workspace's bounds. Every one of them must allow the call, so a tile
  shared into several orgs gets the strictest, and a tile in no org
  (personal, or workspace-owned) follows the bounds alone. The refusal
  names the org and the rule: "Finance allows private models only".
- **Who sets what.** Workspace admins (and the `xbin:users` capability):
  the bounds (`PUT /agents/policy`), any org's rules
  (`PUT /orgs/<org>/agents`) and any org's **pin**
  (`PUT /orgs/<org>/agents/pin`). An admin of an org: their own org's
  rules — in their own session only (the organisations tile, or the API).
  A tile driven by them, a terminal's token and an agent session's token
  are refused, so a coding agent can't widen the rules it runs under;
  viewing as someone sets nothing. Members read the rules where they apply
  (the connection view, the refusal's reason).
- **A pin is the workspace admin's hold on one org.** It has the shape of
  the org's own rules and is asked beside them on every call, so the org's
  admins can narrow below it and never loosen it; a write of the org's own
  rules past the pin is refused. A refusal by a pinned rule says
  "(pinned by a workspace admin)".
- **An org only narrows.** A list entry the bounds or the pin don't cover
  is refused when it is written, for a workspace admin too. Bounds
  tightened later need no rewrite of the orgs: each call is asked against
  all of them.
- **A share brings a tile under the org's rules** — an exact share or a
  pattern: `*` shared into an org puts every tile under its rules, and the
  strictest wins. The refusal names the share ("this tile is under Finance
  by its share apps/*").
- **The model rule binds agent sessions.** Where a `models` rule other
  than `any` applies to a tile, an agent session there runs on the LLM
  connector only, whatever the workspace's mode or the person's choice —
  a harness on someone's own subscription would send the tile's code to a
  model xbind can't verify — and the connector serves it only the models
  the rule allows. A harness that can't run on the connector isn't offered
  on that tile, and says why.
- **A rule decides what starts next.** A session already running is never
  ended; it can't be restarted or, once ended, resumed while its harness is
  disallowed (the refusal says why, and the transcript stays readable).
  `GET /agent/providers?cwd=<tile>` lists what may start there.
- **The web and MCP rules follow the data, not the tile.** They are asked
  for every org whose data a workspace agent's conversation holds (its
  session's taint), whatever tile it calls next: a conversation that read
  Finance's tiles takes Finance's `web` rule to every page it would read.
  The strictest of the bounds, the pin and the org's own wins (`never`,
  then `ask`, then `allow`); the tiles in no org follow the bounds.
  ([protocol/delegation.md](/docs/protocol/delegation.md) §Web and MCP.)
- **`private` is the connector's word.** Whether a model's upstream is
  private is the LLM connector's configuration; no caller can claim it.
- **What it is not.** The harness list and the model rule govern the agent
  sessions xbind starts — not what a person types in a plain terminal.
  Someone with a terminal on the tile can still run any CLI they install
  there, signed in as themselves: a terminal's reach is governed by access
  levels and network sets, as before.

Each person also keeps **agent preferences** (`GET`/`PUT /agent/prefs`):
what their sessions start with, and whether their workspace agent may start
a tile agent session without asking (default: it asks) and with which mode,
network and tile-API access, and after how long at rest their workspace
agent summarises a conversation (D327). Only the person's own session reads
or writes them — never a tile, a terminal, an agent session, the root token
or view-as — and the workspace agent is handed them by xbind and can't
change them. `bx org agents`, the admin console's organisations tab and
[protocol/orgs.md](/docs/protocol/orgs.md) §Agent constraints have the
detail.

**Permission sets (D28).** Named, reusable `{allow, policy, termApi,
termNet}` bundles attached to orgs *by reference* (`sets: […]`, multiple per
org): effective allowance = union(sets)∪extras; set ceiling rows join the
restrictive union; term flags confer to members of attached orgs (`termNet`
governs terminals on personal/workspace tiles only — org tiles follow the
org's network sets, next section). Ws-admin only; deleting an attached set is
refused. Managing ten orgs = editing one set. Permission sets answer *who may
approve what*; **network sets** answer *what may this org reach* — two tabs
on purpose. The admin console builds a set from **typed rows** (D57) — *use
a tile* + role cap, *bind an interface* + provider/instance, resource,
capability, GPU, ingress hostname/zone/port, network reach — each shown in
words next to the exact entry, a bad field flagged before the round trip,
and one save that also attaches the set to the chosen orgs; the same rows
edit an org's extra entries. `bx permset set <name> --allow …` and
`PUT /permission-sets/<name>` take the raw grammar above.

## Network sets (D54)

The startup shape: `devs` should reach the office LAN `10.42.0.0/16` and the
internet, `infra` all of `10.0.0.0/8` plus the host's own network, `sales`
just the internet. Before D54 egress was per-tile only: any org admin with a
`net:internet` allowance bound the internet, `host` was admin-only, the only
org-level knob was the all-or-nothing `deny net` ceiling row, and the
CIDR/hostname forms had no UI. A **network set** is a named list of reach
rules a workspace admin attaches to orgs *by reference* (like permission
sets); for an org's **own tiles** the union of its attached sets is, at once:

1. **The ceiling on `net` bindings.** An explicit ref outside the sets is
   refused at write time — for org admins *and* workspace admins — with the
   set named (`… is not covered by org:devs's network sets (devs-net) —
   widen a set (PUT /net-sets/<name>) or bind org/none`). A binding that
   *later* falls outside (a set narrowed, a tile transferred into an org
   whose sets don't cover it) goes **inert** with the reason shown in
   `bx iface`/`bx status`, the admin binding tab and the organisations tile.
2. **The org admins' allowance.** Sets fold into `resolvedAllow` as `net:`
   entries: an org admin binds anything inside them without asking.
3. **The default egress.** An org-owned tile that declares a `net` slot and
   has no binding is bound to the builtin **`org`** — the *live* union of the
   sets (`GET /bindings` lists the slot as pending with `default: "org"`,
   i.e. satisfied). `org` may also be bound explicitly; **`none`** pins a
   tile offline on any owner. `org` on a personal/workspace tile is refused
   (bind a concrete provider — or `personal` on a personal tile, D88). A **workspace admin** may also bind any
   tile's slot to one named set — `set:<name>` (D65): on an org-owned tile
   with sets it must still sit inside the union (attach the set to the org
   first; the 400 names the rule), provider-only sets are refused, and org
   admins bind `org` instead (403).
4. **Terminal egress on org tiles.** A terminal opened on an org-owned tile
   gets the scope `org` by default with exactly the sets' reach — members
   need no `termNet`. Admins may still pick `internet`/`host`; a non-admin
   asking for a scope the sets don't cover is clamped to `org` (the session
   frame says why). Workspace tiles are unchanged: `termNet` and the D17
   clamps govern them alone; personal tiles get their owner's *personal*
   network, added to `termNet` rather than replacing it (§Personal tiles). The scope menu also lists the org's
   attached sets by name — 🔗 `set:<name>` (D65) — for whoever may open a
   terminal there, each a narrowing of `org`; a workspace admin sees every
   workspace set on every tile (they may already pick `host` anywhere).
   Defaults never move: `org` here, `internet`/`none` elsewhere. That is
   deliberately wider than what an admin may *bind*: opening a terminal
   under a set is a human act outside the tile ceiling; binding a tile to
   an uncovered set is refused.

**Rules.** `internet` · `internet:<host|host-glob|ip|cidr>[:port]` (public
destinations; hostnames are DNS-pinned by the relay, one `*` per glob, e.g.
`*.github.com` also covers `github.com`) · `lan:<ip|cidr>[:port]` (private
ranges; no names or globs) · `host` (host networking) · `provider:<tile-glob>`
(a net-provider tile may be bound; same-org providers need no rule). The
union is a plain union — a set holding only `provider:` rules gives `org`
**no relay egress at all** (airgapped incl. DNS) until a provider is bound;
the option label says so; such a set is neither bindable as `set:<name>`
nor a terminal scope (`none` says offline honestly). A set carrying **`host`** makes every `org`-bound
tile *and* terminal in attached orgs share the host's network stack — no
relay, no filtering, no metering, no ingress splicing: the console warns
loudly; prefer a LAN range and keep `host` for a dedicated infra org.
Hostname globs are allowed in set rules and refused in per-tile bindings
(D35 unchanged). A workspace or org **`deny net`** ceiling row still beats
everything.

**Edits take effect immediately** for tiles: changing a set's rules or an
org's attachments restarts the affected org tiles' backends (and their stored
provider tiles) and every tile bound to `set:<name>`, org-owned or not;
terminals pick the new reach up when reopened. Deleting an attached set, or
one a tile is bound to, is refused; deleting an org leaves its sets unattached. Older
xbind binaries resolve `org`/`none` to no egress and drop `netSets` on their
next persist (fail closed).

**Surfaces.** Admin console → user management → **network sets** (typed-row
editor with inline shape hints, reach preview, host warning) and the org
card's **network** block (attach sets, see the reach); the binding tab and
the tile popover offer `org`/`none`/`custom…`, grey out refused options
("not covered" — a pick never reaches the server) and snap the picker back
with the reason inside the section when a typed `custom…` ref is refused;
a tile whose wiring you may not change (someone else's personal tile, say —
the org's sets do not govern personal tiles) shows its wiring read-only;
your own personal tile is yours to wire within your allowance (§Personal
tiles); the organisations tile shows org admins
their reach and wiring picker with the default preselected; the pickers list a 🔗 `set:<name>` row per set (greyed for
org admins, for provider-only sets, and where the org's sets don't cover
it — `GET /bindings` `netOptions`); the terminal's scope menu lists
🏢 *org network (devs-net)* and 🔗 *net set: devs-net* for each attached
set (every set, for workspace admins). `bx netset ls|set|rm`, `bx org set --net`,
`bx org ls` (`net:`/`reach:`), `bx bind <tile> net=org|none|set:<name>|lan:…`,
`bx iface` (`default:org`, inert), `bx status` (`net org → …`), `bx doctor`.
Protocol: `/net-sets`, `PATCH /orgs {netSets}`, `orgs[].resolvedNet/netHost`,
`/bindings` `pending[].default` + `inert`, `/term-net`, the terminal session
frame's `scopes`/`netNote`.

## Personal tiles (D88)

Everything above governs **org-owned** tiles. A tile a user owns
personally (`user:<id>`, D24/D82) has its own, smaller plane — configured
by a workspace admin per account and for everyone at once:

- **Two switches per account**, both off by default (admin console → users
  → a row's *personal…*, `bx user set <id> --no-personal-tiles
  --no-terminal`, `PATCH /users/<id>`):
  - `noPersonalTiles` — the account may not own tiles personally: it is
    `tileCreation: org-only` for this one user (every creation path, and a
    transfer into `user:<self>`). They still create org-owned tiles where
    they hold Create.
  - `noTerminal` — the account is capped at **write** on every tile,
    whatever gave it terminal (ownership, org admin, org level, a share, an
    exact entry, a default): no shells, no agent sessions, no backend logs
    (logs follow terminal level), no editing in the tile window's editor
    and no assistant calls for a tile (both follow terminal level, D285,
    D287). Switching it on ends their open sessions.
- **Permission and network sets on a user** (`sets`, `netSets` — the same
  sets orgs attach, D28/D54), for the tiles that user owns. The workspace
  **personal defaults** (admin console → organisations → *personal tiles*,
  `bx defaults set --personal-sets/--personal-net-sets`, `PUT /defaults
  {personalDefaults}`) are a *live* layer every non-admin gets on top of
  their own — a union, never a narrowing. Together they are the user's
  **personal plane** (`GET /users` `personal`, `GET /whoami` `personal`):
  - a permission set's **allow** entries are what the owner may approve on
    their own tiles themselves; its **policy** rows cap those tiles (the
    ceiling, as for an org's tiles); its `termApi`/`termNet` reach the user;
  - the network sets' union is the **personal network**: the default egress
    of the owner's tiles — an unbound `net` slot resolves to the builtin
    **`personal`** (relay under the rules, host netns for a `host` rule) —
    and `net:<rule>` allowance entries. Unlike an org's sets it is **not a
    ceiling**: a binding a workspace admin made on a personal tile stays
    when a narrower personal default is switched on (cap personal tiles
    with a `deny net` policy row, e.g. in a personal-default permission
    set). `personal` binds only on user-owned tiles and goes inert, never
    wider, when the owner has no network sets.
- **The owner approves** grants and bindings on their personal tiles (the
  D26 edge, for the owner — ownership-ux-review #8): anything their
  allowance covers, and wiring to tiles or scopes they own themselves.
  Revoke, unbind, `none` and `personal` always pass. Never: `xbin:*`, and a
  named `set:` binding (a workspace-admin act). `GET /grants` marks their
  pending rows approvable (`approvers` hints `owner`), `GET /bindings`
  marks their tiles approvable and greys out net options outside their
  allowance (*outside your network allowance*).
- **Terminals on a personal tile** whose owner has network sets get the
  scope 👤 `personal` (the default) with the personal network's reach, each
  of the owner's sets as a 🔗 `set:<name>` scope to narrow to, plain
  `internet` when the user has `termNet` or the sets hold full internet,
  and offline — a *union*, unlike an org tile, so a person can always pick
  just internet or nothing. The network is the tile's (D54): someone else's
  terminal on your personal tile rides your personal network.

Edits apply at once: a user's network sets, the personal defaults, or an
edit to a set they hold restart the affected personal tiles' backends;
terminals pick the change up when reopened. A set held by a user, the
personal defaults or the new-account seed can't be deleted
(`GET /net-sets`/`/permission-sets` `heldBy`). With no personal defaults and
no user sets — every workspace until an admin sets one — personal tiles
behave exactly as before.

## Owner login mechanics

- First boot generates a token (`.xbin/token`); xbind prints
  `…/login?token=…` — opening it sets an HttpOnly SameSite=Lax cookie.
- **First run** (D237, D276). While the workspace has no accounts at all,
  the shell opens on the token's browser session with a sheet of xbin's
  own chrome. **Page 1, "Welcome to your workspace"**: a username (it
  starts as `admin`, selected, so typing replaces it; it is the account's
  sign-in id and, until changed, its name — the rule `[a-z0-9][a-z0-9._-]`,
  up to 32, not `owner` or `root`, is said only when what is typed breaks
  it), a password, and — when the vault is unconfigured — the vault's
  passphrase twice, which **Generate** fills with a new one (five groups
  of four letters and digits, nothing that reads two ways: about 99 bits)
  shown in clear text with **Copy** beside it (none when the host unseals
  the vault with `XBIN_VAULT_PASSPHRASE`; once, to unlock it, when it is
  set up and sealed; none with `--insecure-vault`), and **Create my
  account**. It makes an ordinary admin account through
  `POST /api/xbin/users` (its password rules, its audit line), signs this
  browser in as it in one step (`POST /api/xbin/first-run/session`: the
  token's browser session only, the bootstrap account only — the
  workspace's only account, an enabled admin that never signed in, made in
  the last 15 minutes — its own password, same origin, throttled with
  `/login`, audited; docs/protocol/users.md §First run) and sets up the
  vault as that account. **Page 2, "Connect a language model"**, follows
  only when no model is in force — no admin's provider and none from the
  host's file (`XBIN_LLM_CONFIG`, docs/llm.md: a hosted workspace starts
  with one, and never sees this page) — and the host's file doesn't hold
  the connector's settings. It has no skip: a provider (OpenAI,
  OpenRouter, or Other — any OpenAI-compatible base URL), its API key
  (kept in the vault, which this page sets up or opens first when it
  can't hold the key yet), **Connect** — the key stored, the provider's
  models listed (a refused key, an address that answers nothing or an
  empty list is said in place, and nothing of it is kept) — then the
  default model, one preselected, and **Continue**, which makes one call
  with it and sets it (`docs/protocol/llm.md`). Last, where a model is in
  force, the person gets their workspace agent — `who: "me"`, never
  everyone: it turns workspace agents on when they were never switched
  (`{enabled: true, who: "me"}`), or, when they are on already (an
  admin's switch, or the host's file leaving who to admins) and nobody has
  been given one, gives the person theirs (`{who: "me"}`); where the
  host's file gives admins or everyone one there is nothing to send, and
  where an admin has set them up already, or the host's file turns them
  off, they are left as they are (page 1 says which). The shell then
  reloads as the account; nothing opens by itself — the welcome tile
  shows where the agent is. A step after the account that fails is said
  as what is left — the person is signed in by then. Page 2 is owed from
  the moment the browser is the account's until a default model is set:
  this browser remembers it (`localStorage`), so a reload brings page 2
  back for that account — it is no gate of xbind's, and a workspace
  without a model stays usable (its setup steps and the admin alert say
  what is missing). There is no "Not now". A workspace with any account
  (an invited one included) never sees the sheet (a temporary demo
  excepted: a browser there that is still on the token is taken to the
  demo's account by it, §Temporary demo workspaces), nor does `--dev` (its
  seeded admin) or `--no-auth`; a shell from before D237 has no hook and
  keeps the old path, and one from before D276 shows page 1 and page 2
  but doesn't bring page 2 back after a reload. The token stays the
  bootstrap credential: its browser sign-in until you turn token sign-in
  off (admin console, user management → sign-in), the token itself (bx's
  bearer) until you rotate it (both below).
- **A temporary demo** (`XBIN_TEMP_DEMO=on`) has no first page: nobody is
  asked for an account or a passphrase, and the link signs in as the
  account xbind made (§Temporary demo workspaces).
- CLI/scripts use `Authorization: Bearer`. **Inside a terminal**, `$XBIN_TOKEN`
  is a per-session token scoped to that tile (the tile's element principal —
  self-admin + its approved grants, never the owner; docs/overview/09-terminals.md);
  it dies with the session, and deleting the user kills it immediately. The
  root terminal is disabled. The *owner* token lives only on the host
  (`.xbin/token`) for host-side `bx`/automation — and under `--isolate` a
  terminal can't read it, because `.xbin/`, `data/`, and other users' `homes/`
  are masked out of the workspace mount (docs/isolation.md §terminal). A
  terminal's status bar can also set **no-API** mode: the session gets no token at
  all, so the shell sees code but every API call is unauthorized.
- **Disabling token login.** Once you've created an admin *user*, an admin can
  turn off the bootstrap token's *browser* login from the admin console's
  **user management → sign-in** toggle (`PATCH /api/xbin/auth-settings`
  `{tokenLoginDisabled:true}`). Then the `…/login?token=` URL is refused **and**
  an owner-token cookie no longer authenticates (a leaked token can't be pasted
  into a cookie) — everyone signs in with an account (in a temporary demo the
  sessions the link opened as the demo's account end too). Guarded against lockout:
  it needs an existing admin user and a signed-in admin-*user* caller (not the
  bootstrap token itself). The **Bearer** owner token is deliberately
  unaffected, so `bx`/terminals keep working; to revoke that too, rotate
  `.xbin/token`.
- **Rotating the owner token.** `POST /api/xbin/auth-rotate-token` (admin; a
  button in the admin console's Users tab) writes a fresh `.xbin/token` and
  swaps it live — the old token stops authenticating *immediately*, for bearer
  calls and owner-token cookies alike (and, in a temporary demo, for the
  sessions its link opened as the demo's account). Host-side `bx`/automation must re-read
  the file. **Rotate once after upgrading to terminal-scoped tokens
  (2026-07-09):** before that change every terminal carried the owner token,
  so agent session transcripts under `homes/*/.claude` (and shell histories)
  may hold the old one. (Terminal tokens themselves need no rotation — each
  dies with its session, and deleting a user revokes theirs instantly.)
- **Session lifetime.** A browser login is a server-side session (the cookie
  holds only a random id). It expires after **12 h of inactivity** (sliding —
  each request renews it) or **30 days** since login (a hard cap regardless of
  activity), whichever comes first, so a stolen cookie can't authenticate
  forever. The server is authoritative; override the windows with
  `XBIN_SESSION_IDLE_TTL` / `XBIN_SESSION_MAX_TTL` (Go durations, e.g. `8h`).
  Deleting a user, logout, and an xbind restart all end their sessions
  immediately. Logout and deletion also end the frame tokens of the tiles
  those sessions opened; after a restart, tiles already open keep renewing
  until their login would have expired (§Who is calling), and a tile in
  use counts as activity on its login. The native app's sessions (§Device
  login) are the same sessions, carried as a bearer. (Other bearer tokens have no session — the owner token is valid
  until rotated; element/terminal tokens die with their generation/shell.)
- Behind an https proxy the cookie turns `Secure` automatically
  (`X-Forwarded-Proto`). xbind itself never does TLS; put Tailscale or
  Caddy in front.
- `--dev` / `--no-auth` disables owner auth (never expose such an instance),
  but element identity and grants still apply — dev and prod run the same
  RBAC.

## Temporary demo workspaces

`XBIN_TEMP_DEMO=on` (D304) is for a workspace that is made to be tried and
thrown away: a hosted "try it" instance, a workshop machine, a preview.
Its first visit asks nothing — no account form, no vault passphrase. It
is meant to be set together with a model from the host's file
(`XBIN_LLM_CONFIG`, [llm.md](/docs/llm.md)), so that the language-model
page doesn't show either; the knob brings no model, so without one that
page still follows. A demo is a new workspace: the first-run sheet makes
the one call below, and a workspace whose shell predates that sheet has
nothing to make it.

What xbind does differently with it:

- **The vault.** At its first start, in a workspace nobody has an account
  in, xbind makes the vault's passphrase itself (32 random bytes), keeps
  it in `.xbin/demo.json` (mode 600, beside the owner token, masked out of
  every sandbox) and creates the vault with it; at every later start it
  opens the vault with it. Secrets, resource data and homes are encrypted
  as in any workspace, but **the passphrase lies in the workspace
  directory beside the data it protects: a copy of the directory opens
  everything**. Where the host gives a passphrase
  (`XBIN_VAULT_PASSPHRASE`) that one is used and xbind makes none; with
  `--insecure-vault` there is no vault; a vault that was set up before
  the workspace was a demo keeps its own passphrase and starts sealed, as
  before; and a workspace that has accounts but no vault yet is left for
  its admin to set up.
- **The account.** The first-run sheet shows "Setting up your demo
  workspace" and makes one call (`POST /api/xbin/first-run/demo`,
  [protocol/users.md](/docs/protocol/users.md) §First run): xbind makes
  the admin account `admin`, with a random password that nobody is told
  and that is kept nowhere, and the browser is signed in as it. The
  workspace agent is turned on for that account as at any first run.
- **The link.** From then on the sign-in link (`…/login?token=…`) signs a
  browser in as that account: any browser, after a session ended, after a
  restart. **Whoever has the link is the demo's admin.** That is no more
  than the link gives in any workspace (the owner token outranks an
  admin); what differs is who its browser sessions are — one account,
  with its home, its workspace agent and its tiles, not the token.

Only the account the demo itself made is signed in to this way: it is
known by its id and its uid (`.xbin/demo.json`), so an `admin` that a
person makes after the demo's was removed is theirs, never the link's.
The knob does nothing to a workspace whose accounts were made by people:
its link stays the token's, nobody is signed in as them, and no vault is
made for it. When the demo's account is removed, disabled or demoted, the
link is the token's again — and when no account is left at all, the next
visit makes a new demo account, as the first did.

**The sessions the link opens end with the link.** Rotating the owner
token, or turning token sign-in off, ends every browser the link signed
in, at once, with the tiles it had open — as either ends the token's own
cookie in any workspace. So a leaked link is answered the usual way:
rotate the token, hand out the new link. Neither switch is thrown from a
browser that is itself signed in through the link (409: it would sign
that browser out under its own hands). The host rotates with the token
itself (`POST /api/xbin/auth-rotate-token` as a bearer); the account's
person first gives the account a password — admin console, user
management, the account's row → more → set password… — signs in with it
at `/login`, and does it from there. A session opened with the account's
own password is an ordinary one and outlives both. Someone whose session
ended lands on the sign-in page, which in a demo says to open the sign-in
link again (they have no password to type there).

**The vault's passphrase is nobody's but the host's.** An admin who seals
a demo's vault has no passphrase to open it with: it opens again at
xbind's next start. `bx vault rekey` (with the passphrase from
`.xbin/demo.json`) makes the kept one stale, and the vault then starts
sealed until its admin opens it; put the new passphrase into the file to
keep the demo opening by itself. Deleting `.xbin/demo.json` while the
vault exists loses the passphrase, and the vault's data with it.

**Keeping a demo.** Give the account a password; read `vaultPassphrase`
from `.xbin/demo.json` and either change the passphrase (`bx vault rekey`)
or give it as `XBIN_VAULT_PASSPHRASE`; then start xbind without
`XBIN_TEMP_DEMO` and delete `.xbin/demo.json`. Without the knob the file
is not read: the vault starts sealed and the link is the token's.

`--dev` and `--no-auth` ignore the knob (neither has a first run), and
xbind logs a warning at every start with it.
