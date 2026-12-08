# "Allow every private host" is changed from an admin's own session alone

**BREAKING for code that sets the workspace setting `imports.privateHosts`
with a tile's credential** (a script in a terminal, a coding agent, a
tile's frame or backend holding the xbin admin grant). D295, 2026-12-08.
[imported-tiles.md §Which hosts](/docs/imported-tiles.md#which-hosts) is
the reference.

## What changed

`PUT /api/xbin/workspace-settings` with `imports.privateHosts` (true or
false) is accepted only from a workspace admin in their own session — a
browser session, a device, the root token, not while viewing as someone —
or from the admin console's frame, for the person using it. Every other
caller the admin gate takes gets:

```
403 {"error": "the hosts imports may reach (imports.allowHosts, imports.privateHosts) are changed by a workspace admin in their own session — the admin console, or bx signed in as them — never with a tile's credential: a terminal, a coding agent, a tile's frame or backend, a workspace agent", "docs": "/docs/protocol/imports.md"}
```

`imports.allowHosts`, the list of single hosts, has had this rule since it
shipped in v0.3.91. The other workspace settings keep the admin gate, and
reading the settings is unchanged.

## Who's affected

A workspace on v0.3.91 where something other than a person turns
"Allow every private host" on or off: a script run in a tile's terminal
with that terminal's `XBIN_TOKEN`, a coding agent, a tile's own page or
backend. The admin console's checkbox (workspace → settings → Imported
tiles) is not affected. A workspace that never set the switch is not
affected, and a switch that is on stays on.

## How to migrate

Set it as yourself, once:

- in the admin console: workspace → settings → **Imported tiles** →
  **Allow every private host**; or
- with your own session's or the root token, from outside a tile:

```sh
curl -s -H "Authorization: Bearer $TOKEN" -X PUT "$XBIN_URL/api/xbin/workspace-settings" \
     -d '{"imports":{"privateHosts":true}}'
```

Prefer the list when one or a few hosts are meant: `bx import hosts add
git.corp.example` (as yourself) allows that host alone.

## Why

The switch lets every member's imports reach every host of the server's
own network, over http and git:// too. With a tile's credential allowed to
write it, code running in an admin's tile — a coding agent that read a
hostile page, a tile's own backend — could widen the whole workspace's
reach, although the same code was refused when it tried to add one host to
the list. Both now take a person.
