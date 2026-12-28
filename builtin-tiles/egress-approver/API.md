# Egress Approver — API

A default-deny **net provider** tile (see `docs/overview/11-interfaces.md`). Bind another
component's `net` interface to `apps/egress-approver` and its egress is routed
through here; every new destination IP is held for the owner to approve or deny.
This tile's own `net` interface must be bound to what provides its internet
(usually the `internet` builtin): `bx bind apps/egress-approver net=internet`.

The endpoints below are served on the component's own API and are only reachable
by the tile's own frontend (which is admin of itself) or an admin — there is no
exposed role for other components.

**Who answers.** `POST /approve`, `/deny` and `/forget` are for people with
**write access to this tile** (what is allowed is open to every tile bound
here); anyone else who may open it sees the lists, without buttons, and gets a
403. `mayDecide` in `GET /state` says which the caller is. A tile that was
granted a role here needs `writer` as well, whoever it acts for.

| Method | Path | Body / Query | Returns |
|--------|------|--------------|---------|
| GET  | `/state`  | — | `{pending, approved, denied, clients, egressReady, tell, mayDecide}`, under an ETag |
| POST | `/approve` | `{ip, seconds?, asking?}` | `{ok:true}` — allow egress to `ip` (route added); with `seconds` (up to 30 days) for so long, then it asks again |
| POST | `/deny`    | `{ip, asking?}` | `{ok:true}` — block `ip` and stop prompting |
| POST | `/forget`  | `{ip}` | `{ok:true}` — drop the decision (re-prompts if still active) |
| PUT  | `/tell` | `{on}` | `{ok, tell}` — whether the caller is told of new destinations (below) |
| GET  | `/detail` | `?ip=` | `{ip, rdns, rdap}` — reverse DNS + RDAP/whois |
| GET  | `/status` | — | `{clients, egress, approved}` |

`pending` / `approved` / `denied` are arrays of
`{ip, rdns, firstSeen, lastSeen, bytesIn, bytesOut}` (times are unix-ms; bytes
are since the last restart) and, where they are known: `name` (the name a
client looked the address up by, or it was known by when it was decided),
`ports` (`["tcp/443"]`: what was asked for), `tries` (connections tried),
`tiles` (how many of the clients asked), `until` (approved until then), `at`
and `by` (when it was decided, and by whom). `pending` is every observed
destination that is neither approved nor denied. With `asking: true` a
decision counts only while the address still waits: 409 otherwise.

**`name` and `rdns` are not the same.** `name` is read off the DNS answers
that pass through, from the well-known public resolvers (a client's sandbox
asks 1.1.1.1), so it is what a tile asked for. `rdns` is what the address's
owner wrote there: anyone can call an address `github.com`. A decision is
about the address, whatever it is called.

## How it works

- **Enforcement** is policy routing: client-sourced traffic (`10.42.0.0/16`) is
  diverted to a routing table whose default is a blackhole, so unapproved egress
  is dropped. Approving an IP adds a `/32` route for it out the tile's egress.
  The tile's *own* traffic (reverse DNS, RDAP) uses the main table and is never
  gated — that is what lets you look a destination up before deciding.
- **Observation** is an `AF_PACKET` tap on the client links, so a new
  destination shows up (and is metered) even though the gate drops it until you
  approve. TCP retries the connection, so approving mid-handshake just works.
- **Persistence**: approve/deny decisions live in the `approvals` kv resource
  and are re-applied on restart, with their name, who decided and when
  (`rules`). An approval for a while is kept apart (`temporary`), so a version
  of this tile that doesn't know of them asks again instead of letting it
  through for good. Byte counters are in-memory ("since restart").
- **Being told**: a person who may answer and turns it on (`PUT /tell`, the
  bell in the app) gets, for as long as they may, a notification for each new destination: *Allow api.example.com?*, the
  address and what it was asked for, with **Allow**, **Allow for an hour** and
  **Block** on it. The first two ask for the phone to be unlocked. More than three within a few seconds are one notification
  that opens the tile. It stands in front of them until it is answered, by whoever answers it, or they put it away; turning
  it off takes away what still waits.
- **In the app** (`native.js`, `card.js`): what asks is first, answered where
  it stands and taken back with Undo; the rules after it, to search and to
  remove.

Extend the same shape into a metering tile (bill per byte), a scheduled firewall
(time-boxed approvals), or a DPI tile (inspect, not just gate, the AF_PACKET
stream).
