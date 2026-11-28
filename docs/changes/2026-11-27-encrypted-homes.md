# New homes are created encrypted

**BREAKING only for what this note lists** — four things an upgrade from
v0.3.79 can surprise you with. Nothing existing changes: every home that
is there before the upgrade stays where it is, unencrypted and untouched.

## What changed

A person's home (`~` in their terminals and coding-agent sessions) made
from this release on is, where it can be, an **encrypted volume**:
gocryptfs, keyed from the workspace's vault as encrypted tile data is,
kept at `homes/.enc/<user>.<instance>/` and mounted only inside that
person's sessions (D254, [isolation.md](../isolation.md#your-home-and-what-the-host-sees)).
Inside a session nothing changes — `$HOME` is the same path, read-write and
persistent, coding agents keep their history and databases there, saved
sign-ins work as before. On the host it is ciphertext, mounted nowhere the
host's mount table shows.

"Where it can be": the workspace runs with `--isolate`, has a vault
passphrase, this host can mount an encrypted home (xbind tries at boot),
and the operator has not set `--homes-encrypt=off`. Otherwise new homes are
created unencrypted, as before, and labelled "not encrypted yet" with why.

## Who's affected

1. **Workspaces with a vault passphrase**: an account that has no home yet
   — every account created after the upgrade, and an existing one that
   never opened a session — gets an encrypted home at its first session.
2. **Installs that unseal the vault by hand**: such a person gets **no
   terminal and no agent session while the vault is sealed** — after every
   restart until an admin unseals, and sealing ends their open sessions.
   The session is refused with "the vault is sealed — an admin has to
   unseal it …". People whose home is unencrypted (everyone who had a home
   before the upgrade) are not affected; nor is the root token's own home.
3. **Anyone who copies files into a home from a host shell**
   (`cp ~/.zshrc $XBIN_WORKSPACE/homes/<you>/`): for an encrypted home that
   no longer reaches it — the home is not at `homes/<user>` on the host,
   and writing there creates a directory nobody's session sees. Copy files
   in through a session instead. Unencrypted homes are unchanged.
4. **A downgrade below this release** shows a person whose home was
   created encrypted an **empty home** (the older xbind knows nothing of
   `homes/.enc/` and makes a fresh `homes/<user>`). Their data is safe in
   the volume, which the older xbind neither reads nor touches. A home an
   admin **moved** into its volume (`bx homes migrate`, D256) shows, on an
   older xbind, its kept original: the home **as it was at the move** —
   what was written since is in the volume, safe and unread, until the
   upgrade is redone.

5. **Anyone who reads xbind's log for a session that died at its start:**
   xbind no longer writes the last of what such a session printed into
   its log ("terminal died at start; last output") or into the sandbox
   failure record. It says when, how and how fast; the output — where the
   sandbox's own error goes — is the session's person's, on their screen.

What is NOT encrypted, so nobody is surprised later: a coding agent's
transcripts (`data/agent-history/`), and everything a session writes
outside `$HOME` (the tile's dev layer, `.xbin/term/<tile>/upper`). Under
`--dev` the vault's key is xbin's built-in development key, which anybody
can read: homes encrypted with it are labelled so.

## How to migrate

Nothing to do for existing homes and workspaces without a vault.

- To keep new homes unencrypted (as before), start xbind with
  `--homes-encrypt=off` or set `XBIN_HOMES_ENCRYPT=off`. Homes already
  encrypted stay encrypted and keep opening.
- Manual-unseal installs: decide who unseals after a restart; until then
  only people with unencrypted homes can open sessions.
- **Back up the vault with the homes**: `homes/.enc/`,
  `data/homestore/homes.json` and `data/vault/.barrier.json` together, and
  keep the passphrase — losing it, or the key file, loses the encrypted
  homes ([install.md](../install.md#backups)).
- After a downgrade, to get an encrypted home back: **upgrade again** — the
  volume is found and opened as it was left. (Anything the person wrote in
  the older release's fresh `homes/<user>` meanwhile stays there,
  unencrypted, beside it.)
- `bx homes status` (or `GET /api/xbin/homes`) shows, per person, whether
  their home is encrypted and, if not, why; `GET /alerts` says why new
  homes are not created encrypted while that holds.
- A person's **fresh homes on tiles they have not trusted**
  ([2026-11-27-fresh-home-on-untrusted-tiles.md](2026-11-27-fresh-home-on-untrusted-tiles.md))
  are kept where their home is: inside the volume of an encrypted home
  (D258). An admin's move of an existing home takes the home alone: the
  person's tile homes stay under `data/home-copies/`, unencrypted, listed
  as kept (xbind removes none), and their next session on such a tile
  gets a new fresh home in the volume. What a downgrade does depends on
  the target ([compat.md](../compat.md)): v0.3.86 is the security series
  alone, with D245's copy — a migrated person's session on an untrusted
  tile there gets a copy-on-write view over their kept original; a
  release with D255 binds a kept tile home read-write again. **What a
  migrated person writes while downgraded is not in their home after the
  upgrade back** (it is in the kept original `homes/<id>`, a tile's
  `upper/`, or a kept tile home): nothing flags it yet; move such files
  by hand.

## Why

So that the host xbind runs on sees only ciphertext of people's homes —
backups, snapshots, a copied disk or the workspace directory alone give
nothing of them without the vault's passphrase, and no host tool that
walks the disk finds a decrypted file. What it does not protect: while a
person has a session open, root on the host and any process of xbind's
own user can read that open home ([isolation.md](../isolation.md#your-home-and-what-the-host-sees)).
Existing homes are moved into volumes by a later release, which keeps the
originals (xbind never deletes a home).
