# A fresh home on a tile you haven't trusted, and the question first

**BREAKING for anyone whose work on a tile that isn't only theirs used
their real home** — their git identity, SSH keys, a login kept in `~`,
dotfiles. A security fix: since v0.3.82 such a tile's code could still
read everything in your home.

## What changed

A person has one home directory (`homes/<user>`, `~` in every terminal and
coding-agent session). Since v0.3.82, on a tile whose source isn't only
yours and that you hadn't trusted, your sessions read that home and wrote
to a copy kept for the tile.

Now, **on such a tile, your sessions have a fresh home**: a home that
exists only for you on that tile, seeded with the shell skeleton a new
home gets (`.bashrc`, `.bash_profile`, `.zshrc`) and **nothing of your
real home** — it is neither read nor written there. What you set up in it
stays, from session to session, on that tile.

**xbin asks first.** Before your first session on such a tile, the tile's
window asks which home you want there:

- **Use a fresh home here** (the default): nothing from your home is
  visible to this tile; what you set up here stays here.
- **Trust this tile**: your real home, read and written, and your saved
  coding-agent sign-in used there — what trusting a tile already meant.
  Warned, and the button waits a moment for your own click.

Your answer is remembered for you and that tile, and shown as the
session's home chip in the status bar (`home: fresh here` or `home:
yours`), which changes it: to trust, with the same warning; back to a
fresh home, which ends your sessions there that have your real home. A
trust you gave before this release still holds — it means the same.
Your workspace agent's start approvals carry the same choice as a line,
the fresh home preselected.

A client that can't ask — an older page left open, the iOS app, `bx` from
a terminal, a script — starts the session on the fresh home and says so in
its first lines, with how to change it. It is never refused.

On your own tiles, and on tiles you trust, nothing changes.

What a tile's copy held under v0.3.82–v0.3.85 is **kept exactly as it
was, and never used**: the tile's fresh home is a new one beside it.
That copy may hold copies of files of your real home that a session
there changed — keys, logins, shell history — so your sign-in settings'
list shows it as **"Kept from before"**, with its size and its own
**Forget**. xbind deletes nothing of it on its own; "Forget this tile's
home" (the chip, or that list) forgets the fresh home, and the row's own
Forget the copy kept from before.

**Rotate what a tile you did not trust could have read.** Under
v0.3.82–v0.3.85 a tile's code could read your whole home in a session
there — and the copied files above. If you opened a terminal or a coding
agent on a tile that isn't only yours and that you did not trust, rotate
the SSH keys, tokens and coding-agent logins kept in your home then.

Wire: `GET`/`PUT /agent/signins/home`, `home: "ask"` / `home=ask` on a
start, 409 `{needsHome}`, `home.mode` `fresh` (was `copy`), the approve
body's `home`, a homes row's `before` (its id ends `.before`)
([protocol](../protocol/signins.md#your-home-on-a-tile-that-isnt-only-yours)).

## Who's affected

People who work in terminals or coding-agent sessions on tiles they don't
own alone (another person's, an org's, the workspace's when they aren't an
admin, or one someone else can change) and haven't trusted — and relied
on their real home there: `git commit` with their identity, `git push`
over SSH, a coding agent's own `login` kept in `~`, their dotfiles.

Not affected: a one-person install, your own tiles, tiles you trust.
Clients that read `home.mode` and test for `"copy"`.

## How to migrate

For each such tile, pick one:

- **You trust its source** (you know who can change its code): open a
  session on it in xbin's web window and choose **Trust this tile** — or
  click the home chip in its status bar and trust it there. New sessions
  then have your real home.
- **You don't**: keep the fresh home, and set up in it what the work needs
  — `git config --global user.name/user.email`, a deploy key for that
  repository rather than your personal SSH key, the coding agent's sign-in
  (or use your saved sign-in once you trust the tile). Don't copy
  credentials you wouldn't hand to the people who can change that tile.

A client that compared `home.mode` with `"copy"` should treat `"fresh"`
the same way (and keep `"copy"` for old rows).

**Where a fresh home is kept** follows the person's home (D258): with an
encrypted home ([2026-11-29-encrypted-homes.md](2026-11-29-encrypted-homes.md))
it is inside their volume, encrypted; with an unencrypted one it is under
`data/home-copies/<id>/<hc_…>/home/`. When an unencrypted home is replaced
by a new encrypted one, those are not carried over: they are kept as they
are, listed as kept (`<id>.kept`) until forgotten, and the next session on
such a tile gets a new fresh home in the volume. Rows gain `encrypted`, `bytesAt` and `kept`,
all additive. Nothing to do.

**Getting a file out of the copy kept from before.** xbin has no way to
bring it into a fresh home or your real one — on purpose: what is in it
may have been written by the tile's code. If you need a file from it
(your own notes, a project config you wrote there), ask a workspace
admin: it is kept on the host under
`data/home-copies/<your id>/<hc_…>/upper/` (the row's id, without
`.before`), and they can read it there and hand you the file — check it
before you use it, and never copy a dotfile that runs (`.bashrc`,
`.gitconfig`, `.ssh/config`, a coding agent's settings) without reading
it. Then forget the row.

## Why

A copy-on-write view stopped a tile's code from leaving a file in your
home that runs later on your own tiles, but it could still read your home
— `~/.claude/.credentials.json`, `~/.codex/auth.json`, `~/.ssh`,
`~/.netrc`, `~/.config/gh`, `~/.aws` — while the chip said the home was
safe. No list of paths to hide is ever complete; a home with nothing of
yours in it is. Asking first makes the trade a choice you see.
