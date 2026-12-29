# Homes are encrypted: every person starts a new, empty home

**BREAKING.** Where a home can be encrypted, every person's next session
after the upgrade starts a **new, empty, encrypted home**. Nothing of their
old home is carried over. The old home is kept on the host, exactly as it
was, until an admin removes it.

## What changed

A person's home (`~` in their terminals and coding-agent sessions) is,
where it can be, an **encrypted volume**: gocryptfs, keyed from the
workspace's vault as encrypted tile data is, kept at
`homes/.enc/<user>.<instance>/` and mounted only inside that person's
sessions (D254, [isolation.md](../isolation.md#your-home-and-what-the-host-sees)).
Inside a session `$HOME` is the same path, read-write and persistent. On
the host it is ciphertext, mounted nowhere the host's mount table shows.

It is served by a process of its own, and when that ends — xbind
stopping, a crash, an out-of-memory kill — the home keeps every `write`
that returned (it has no write cache), but not a write still under way
(`echo x > file` empties the file before it writes it), nor a change made
through a shared memory mapping that was not `msync`'d: an unencrypted
home's kernel cache outlived xbind and wrote such a change later, an
encrypted home's does not. Programs that `fsync`/`msync` what they need
kept — as they must to survive a host crash anyway — lose nothing. When
xbind stops, terminals on encrypted homes are hung up before the homes
end, so a shell writes its history as it did in the old home (from the
release after v0.3.88: in v0.3.86–v0.3.88 the home ended at the service
manager's stop signal, first, and that history was lost).

"Where it can be": the workspace runs with `--isolate`, has a vault
passphrase, this host can mount an encrypted home (xbind tries at boot),
and the operator has not switched it off (`XBIN_HOMES_ENCRYPT=off`).
Otherwise homes stay unencrypted, as before, labelled "not encrypted yet"
with why.

A person who already has a home (`homes/<user>`, unencrypted) gets the new
one at their first session after the upgrade (D262) — once none of their
sessions is open on the old one; xbind's restart for the upgrade ends
them all. That session says so in its first lines. The old home is **not
moved and not copied**: it stays at `homes/<user>`, never shown to a
session or written again, never removed by xbind. Admins are shown each such home —
person, path, size, since when — in `bx homes status`, and `GET /alerts`
says how many there are while any is there.

**Not only at the upgrade.** The rule is "whenever a home can be
encrypted": giving a workspace a vault passphrase later (one that ran with
`--insecure-vault`, or whose vault was never set up), turning `--isolate`
on, or a host becoming able to mount an encrypted home (a newer kernel,
FUSE allowed, xbin's gocryptfs installed) replaces every existing
unencrypted home with a new, empty encrypted one at each person's next
session — exactly as the upgrade does — and the old ones are kept and
listed the same way. So does switching `XBIN_HOMES_ENCRYPT` back to
`auto`, for people who never had an encrypted home. A home that is a link
an operator made (to another disk) is never replaced.

## Who's affected

1. **Every person with an existing home**: their new home is empty but for
   the usual skeleton. **Not in it**: coding-agent logins that were kept in
   the home (a `claude login`, a Codex or Gemini subscription login), SSH
   keys, git config, shell history, anything else they kept in `~`. **Still
   there**: saved sign-ins (sign-in settings, kept in the vault), coding
   agents' transcripts (`data/agent-history/`), everything in tiles. A past
   session can be read and not resumed: its agent kept the conversation in the
   old home. Its row says so.
2. **Installs that unseal the vault by hand**: while the vault is sealed —
   after every restart, until an admin unseals it — **no terminal and no
   agent session starts** for anyone whose home is encrypted or is about to
   be ("the vault is sealed — ask an admin to unseal it"), and sealing ends
   the open ones. Before this release a person with an unencrypted home was
   not affected; now that is everyone but the root token's own home.
   Installs that unseal by themselves (`XBIN_VAULT_PASSPHRASE` in
   `/etc/xbin/xbin.env`) are not affected.
3. **Anyone who copies files into a home from a host shell**
   (`cp ~/.zshrc $XBIN_WORKSPACE/homes/<you>/`): that no longer reaches it —
   the home is not at `homes/<user>` on the host any more. Copy files in
   through a session.
4. **Anyone who reads xbind's log for a session that died at its start:**
   xbind no longer writes the last of what such a session printed into its
   log ("terminal died at start; last output") or into the sandbox failure
   record. It says when, how and how fast; the output is the session's
   person's, on their screen.

## How to migrate

- **To stay unencrypted**, put `XBIN_HOMES_ENCRYPT=off` in
  `/etc/xbin/xbin.env` (or the environment xbind starts with) **before**
  upgrading. Use the environment variable, not the flag: the older xbind
  ignores the variable, and refuses to start with a flag it does not know.
- **To roll back after the upgrade**, set `XBIN_HOMES_ENCRYPT=off` and
  restart xbind: everyone whose old home is still there uses it again (the
  new encrypted home is kept, unmounted); set it back to `auto` and they
  are in the encrypted home again. Each side keeps what was written in
  it; nothing is copied either way. A person whose home was only ever
  encrypted keeps it. An old home restored from a backup is "not
  recognised" (a new identity) and is not used.
- **To give a person a file from their old home**: copy it on the host
  into a directory of a tile only they can read, as that tile's files are
  owned, and tell them where it is — or switch encryption off for a while
  (above), let them copy what they need into a tile of theirs, and copy it
  from there into the new home once it is back on.
- **To clean up**: the old homes are readable by anyone with access to the
  host until they are removed. Once nobody needs one, remove it on the
  host — `sudo rm -rf --one-file-system -- '<path>'`, the path as
  `bx homes status` prints it. xbind never removes one and has no button
  that does; its row and the admins' notice go once the directory is gone.
- **To downgrade** to v0.3.85 or older: each old home is where it was and
  is the person's home again; the encrypted homes are not opened (nor
  touched) by the older xbind. What a person writes while downgraded is in
  the old home — not in their encrypted home after the upgrade back.
- Manual-unseal installs: decide who unseals after a restart.
- **Back up the vault with the homes**: `homes/.enc/`,
  `data/homestore/homes.json` and `data/vault/.barrier.json` together, and
  keep the passphrase — losing it, or the key file, loses the encrypted
  homes ([install.md](../install.md#backups)).
- A person's **fresh homes on tiles they have not trusted**
  ([2026-11-27-fresh-home-on-untrusted-tiles.md](2026-11-27-fresh-home-on-untrusted-tiles.md))
  are kept where their home is: inside the volume of an encrypted home
  (D258). The unencrypted ones from before stay under `data/home-copies/`,
  listed to the person as kept until they forget them; their next session
  on such a tile gets a new fresh home in the volume.

What is NOT encrypted, so nobody is surprised later: a coding agent's
transcripts (`data/agent-history/`), and everything a session writes
outside `$HOME` (the tile's dev layer, `.xbin/term/<tile>/upper`). Under
`--dev` the vault's key is xbin's built-in development key, which anybody
can read: homes encrypted with it are labelled so.

## Why

So that the host xbind runs on sees only ciphertext of people's homes —
backups, snapshots, a copied disk or the workspace directory alone give
nothing of them without the vault's passphrase, and no host tool that
walks the disk finds a decrypted file. What it does not protect: while a
person has a session open, root on the host and any process of xbind's
own user can read that open home ([isolation.md](../isolation.md#your-home-and-what-the-host-sees)).
A fresh home rather than a moved one (the owner's decision, 2026-11-29):
moving a home byte for byte into a volume was a large piece of machinery
for what an admin can do by hand for the few files that matter, and the
old home stays to fall back on.
