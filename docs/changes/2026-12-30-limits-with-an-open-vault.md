# Tiles have their limits again where the vault opens by itself

**BREAKING for a tile that takes more than its limits (2 GiB of memory unless
it was raised), on a workspace whose vault opens by itself**
(`XBIN_VAULT_PASSPHRASE` in the settings, for example `/etc/xbin/xbin.env`).

## What changed

Up to v0.3.111 such a workspace gave its tiles no limits after a restart, as
soon as one of them had a sqlite, filesystem or blob resource. The documented
ones stand from this version's first start
([isolation.md](/docs/isolation.md), Resource limits):

- a tile's backend: 2 GiB of memory (`XBIN_LIMIT_MEM`), 512 processes or eight
  for each CPU, whichever is more, and a fair share of the CPU;
- a terminal or an agent session of somebody who isn't an admin: the same;
- a tile sandbox: what it was made with, inside the workspace's total;
- the installation of a coding agent's version: 1 GiB.

Previews ([preview.md](/docs/protocol/preview.md)) need such a limit, so they
become available there.

## Who's affected

Workspaces where `GET /api/xbin/sandboxes` says `health.isolation.cgroup:
false` before the upgrade, although xbind runs under the installer's unit. A
workspace that is unsealed by hand had its limits all along, and sees no
change.

## How to migrate

Most workspaces need nothing. If you know that a tile takes more:

- **before the upgrade**, put `XBIN_LIMIT_MEM=4G` into xbind's environment
  (`/etc/xbin/xbin.env` as the installer sets it up). It is the limit of every
  tile. One tile's alone can't be raised yet: where there are no limits, `bx
  limits` and the tile's settings refuse it.
- **after the upgrade**, raise that tile's own: under *Limits* in its settings,
  or with `bx limits set <tile> memory 4G`. Then the line in xbind's environment
  can go.

Otherwise the tile is stopped when it reaches its limit and starts again with
its next request; its log says `OOM-killed at memory.max`, and an alert asks the
people who approve to raise it.

## Why

One tile that leaks memory could take the machine down for everybody, which is
what the limits are for.
