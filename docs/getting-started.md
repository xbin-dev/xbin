# Getting started

## Run it

xbin runs as a single binary on a Linux host it controls, with `--isolate`
turning on per-component OS sandboxing ([install.md](/docs/install.md) has
the installer and the host requirements — unprivileged user namespaces,
sub-id delegation, `/dev/fuse`, `/dev/net/tun`):

```sh
xbind --isolate --rootfs /var/lib/xbin/rootfs \
       --workspace ~/xbin-ws --listen 127.0.0.1:8642
# prints the one-time login URL
```

Open the login URL. It sets a cookie, and the first time the first-run
sheet makes your account (a username — `admin` to start — and a password),
sets up the vault and, when the server wasn't started with a model,
connects one ([install.md](/docs/install.md)); then the workspace opens on
its first screen: the welcome tile, Tiled (D277). The welcome tile shows one
thing at a time (D328): on your first visit its showcase alone, stopped
until you press **Start the N-second showcase** (N is the length of its
motion, about two and a half minutes), each step waiting for your **Next**;
once you have watched it to the end or skipped it, the working parts — a
board of notes, the workspace agent and the mental model first — with
**Watch the showcase again** in its bar. Which one you get is remembered
for you in the tile's own preferences, on every device; a link to a note
(`#rbac`) always opens the board. The Tile Manager, the API
docs and the admin console are in the sidebar and in a screen's **Open
tile** menu. Binding to `127.0.0.1` is deliberate: xbin is remote code execution by
design, so expose it via Tailscale/WireGuard or a TLS reverse proxy, never raw
to the internet.

The base rootfs (`make rootfs`) ships the toolchains (go, node, python, vim,
git, …) that terminals and backends use. For quick local hacking, `make dev`
runs xbind from source, isolated, against `./devws`.

**Host sysctl** (once, on the host): xbind watches every directory in the
workspace; the kernel default inotify budget is too small for big trees.

```sh
sudo sysctl -w fs.inotify.max_user_watches=524288   # persist in /etc/sysctl.d/
```

`bx doctor` (in any workspace terminal) checks this.

## First component

Every tile's **title bar carries a `>_` button** — the terminal. Click the one
on the welcome tile and a floating terminal window opens (drag it by the title
bar, resize from the corner, ctrl+scroll for font size; the settings menu in
its corner picks a palette — by default it follows the workspace's light or
dark theme — and the **predictive echo** mode — on a slow link what
you type appears at once, underlined until the server confirms it, the way
mosh does it, inside full-screen tools like Claude Code too; *auto* turns it
on when the round trip passes 100 ms) with a
shell *in that component's directory*. The window
belongs to its tile: it follows the card when you scroll or move it, and it
stays inside the canvas, so scrolling always reaches it. (Frames
embedded outside the shell keep the small 7×7 corner square for the same
thing.)

The window is laid out like an IDE (D202). Down its left is a **tool strip**
— each tool a glyph and one word: **Files** (the tile's file tree), **Changes**
(what isn't committed yet, then the history), **PRs** (change proposals from
other tiles' agents), **Assist** (the Assistant, below), **Deploy** (the
tile's deployments) and **Logs** (the backend's output, in a dock along the
bottom). Everything else is **panes of
tabs**: your terminal is a tab, and so is a file, a diff, a proposal or the
Deployments panel — a file opens in the pane you last clicked, in an editor
(D286): if you can open a terminal on the tile you can edit it there, and it
saves itself a second after you stop typing (anyone else reads it). The
gutter marks the lines you changed since the last commit. Once an admin has
set up the workspace's language model, the **Assistant** opens beside the
file (**Assistant** in its head, or Ctrl/Cmd+L with a selection): ask about
the code or for a change, and its changes show in the editor for you to
accept or reject — nothing is saved before you accept. Ctrl/Cmd+K rewrites
the selection from one instruction. Split a pane right or down,
or drag a tab onto another pane (its edge splits it), to see a diff beside the
shell that made it. Along the bottom, the **status bar** holds the settings of
the session in view.

A pane's **`+`** opens a new terminal tab there — or an
**agent session**: a coding agent (xbin Agent, Claude Code, Codex, Gemini or OpenCode)
running in this same tile sandbox, with a transcript, tool cards and a
permission prompt you answer inline. It uses the tile's vault keys when set,
otherwise the login in your `$HOME` (a `claude auth login` from a shell
terminal serves it too). `bx agent` drives the same sessions from a shell.

That terminal is **scoped to its component**: it can write its own directory and
`$HOME`, but the rest of the workspace is **read-only** (you can read other
tiles' source, but the platform's secrets — `.xbin/`, `data/`, other users'
`homes/` — are masked away entirely). So you don't `mkdir` a new app here — you
create components through xbind, which isn't bound by that scope: the **Tile
Manager** on the root page, or `bx new` from a host shell.

In the **Tile Manager**'s *create* tab, name it (e.g. `hello`) and hit
**Create** — it scaffolds a static `apps/hello` (equivalently:
`bx new apps/hello --runtime static`). It appears in the sidebar at once — click
it to open it as a card. Now open **its** terminal (the 7×7 button on that card,
where you *can* write) and make it yours:

```sh
cat > index.html <<'EOF'   # you start in apps/hello — your own, writable dir
<!doctype html>
<html><body style="color-scheme:dark; font-family:sans-serif">
  hello from a directory
</body></html>
EOF
```

Save and the card live-reloads. That's the whole loop: **create → edit → save →
see it** — no deploy step (unless you pause live reload on the tile to edit
without shipping each save: [tile-deployments.md](/docs/tile-deployments.md)).

Until it has an icon the card shows a grey plate with the letter H: give it
one ([tile-icons.md](/docs/tile-icons.md)).

**Every tile has an icon.** A tile is not finished without `icon.svg` at
its root. When the tile has none, start with it, before you build: start a
sub-agent of your own in the background, which draws while you work — hand
it the text of `/docs/tile-icon-brief.md`, the tile's title and one line on
what the tile does. Then check its work with `bx icon <tile>` until it exits
0, and look at the picture it writes (`look-16.png`). Only when you have no
tool that starts a sub-agent, say so and do the brief yourself as a
separate, focused step, first. A sub-agent given another job leaves the icon
alone.
The layout around everything is itself a component (`shell/`) with the
theme in `/vendor/theme.css` — edit either (from its own card's terminal) and
watch the whole workspace restyle. The workspace follows your system's light
or dark setting (Settings → Appearance → Theme overrides it for you, and Density makes it
roomier); a tile follows too once its page opts in with
`<html data-bx-theme="auto">` ([frontend-kit.md](/docs/frontend-kit.md)
§Theme). Drag any card by its title bar to rearrange
it — a card in the way is pushed aside (a dashed outline shows where it will
land; back off and it stays put; cover a neighbour squarely and it steps into
the space you left instead, swapping the two); organise work into named **screens** (the tabs at the top — add with `+`,
double-click to rename, *Icon…* in a tab's menu to mark one, a tab dropped on
another to group them);
**maximize** a window over the whole canvas (its square, or a double click on
its title bar: the screen's other windows become tabs there) and **minimize**
a floating one to the canvas's foot — both for this browser tab only; your whole layout is **saved per user** (server-side, so
it follows you across browsers and devices). **Settings**, in the menu of the top
bar's last button, has a **grid scale** slider for *this browser*: it changes how large the layout renders
on this device (a screen laid out on a 32-inch display runs at 0.7× on a
laptop) and leaves the layout itself, and everyone else's view, alone. Zoom the
browser instead and the shell points you at it once. The `<bx-frame>` pins in
`root/index.html` only seed the *first* screen a brand-new user sees. Screens
an organisation shares with its members show up as extra tabs; those are
read-only until you click *Edit layout*, and nothing changes for anyone else
until you *Save and update for everyone*. Right-click the canvas to reopen a
recent tile or create one, and it opens where you clicked; right-click a card (or press its ⋯) for its
terminal, logs, source and proposals, the same workspace lines (open, create, new screen — what they open
lands beside that tile) and, if you administer it, **Admin ▸** — Disable
(it leaves every screen; its terminals keep working; an admin enables it
again in the admin console) and **Delete…** (what it does, shown first;
its path typed; Undo for a week).

The xbin app on your phone has screens of its own, **mobile screens**:
build them in the sidebar's *Mobile* tab (`+`, or a screen's
*Layout ▸ Mobile copy*), each card the app's title bar over the tile's own
card or its status line, drag to reorder and resize, with an emoji for
the app's list ([elements.md](/docs/elements.md) §The mobile screen
editor; `/xbin/mobile` is the same editor for any shell).

## First backend

Create another one, this time with a real backend. The Tile Manager's *create*
tab makes static tiles only, so scaffold a backend from a *root* terminal:

```sh
bx new apps/counter --runtime go --expose
```

This scaffolds `xbin.json`, `index.html`, `backend/main.go`, `go.mod`, and an
`API.md`. Frame it, then edit `backend/main.go` (from the counter card's own
terminal) and save — xbind recompiles and swaps the running backend in about a
second (typically ~200 ms warm). Compile errors appear as an overlay on the frame
and clear on the next good save. Backend logs: `bx logs -f apps/counter`.

Try it from the counter's own terminal — `$XBIN_TOKEN` there is scoped to that
tile, so it can call its own backend:

```sh
curl -H "Authorization: Bearer $XBIN_TOKEN" $XBIN_URL/api/apps/counter/hello
```

## What's in a terminal

Terminals are the privileged **editing plane**: a real shell (your `$SHELL`)
with the workspace toolchains on PATH, `git`, `vim`, and:

| Env | Meaning |
|-----|---------|
| `XBIN_WORKSPACE` | workspace root path |
| `XBIN_COMPONENT` | the component this terminal was opened on |
| `XBIN_URL`, `XBIN_TOKEN` | how to call xbind **as this tile** — a per-session token scoped to the component (`bx` uses these) |
| `HOME` | `<workspace>/homes/<you>` — your own home; dotfiles persist across upgrades |
| `IN_SANDBOX=1`, `IS_SANDBOX=1` | set when the terminal runs in the rootfs sandbox (isolated mode) |
| `EMAIL` | `<you>@xbin.invalid` in a sandboxed terminal (and a tile agent's session) that has no `EMAIL` of its own — your account id, every character but letters, digits, `-` and `_` written as `=` and two hex digits (`ana.b` → `ana=2Eb`): git's last-resort address, so a commit or a merge works where git can't make one up. An identity you set (`git config user.email`) wins. `.invalid` never delivers — but a commit made without your own identity carries it, and so does every push of that commit, to an external remote too |

`homes/<you>` is deliberately **not** your host home: it's a contained,
persistent, **per-user** $HOME seeded with a minimal `.zshrc`/`.bashrc`
(component-aware prompt, history, aliases). Each signed-in user gets their own
(the root token uses `homes/owner`), so agent-CLI logins don't mix. Where the
workspace has a vault passphrase and runs sandboxed, a person's home is
encrypted and is mounted only inside their sessions — an existing unencrypted
one is replaced by a new, empty encrypted home at their next session, and kept
on the host for an admin ([isolation.md](isolation.md#your-home-and-what-the-host-sees)):
bring your own config in through a session (paste it, or fetch it from a
tile). An unencrypted home — the root token's, or any where homes are not
encrypted — is still the directory `homes/<you>` on the host: `cp ~/.zshrc
$XBIN_WORKSPACE/homes/<you>/` from a host shell works there, and it's
gitignored, so it stays local to this workspace. The status bar of a session
says which (`encrypted`, `not encrypted yet`).

A terminal opened on a component is **scoped to it**: that component's dir and
`$HOME` are writable, the rest of the workspace is read-only, and `git commit`
still works because each component is its own repo. There is **no root
terminal** — cross-component work and creating components happen in the browser
(Tile Manager) or from a host shell. Full model: [isolation.md](/docs/isolation.md).

Sessions survive browser disconnects (reattach happens automatically) and
follow you: sign in from another browser and the same tabs are there,
attached to the same shells; sign in as someone else on this browser and
only their tabs show. They do not survive xbind restarts — run `tmux`
inside if that matters to you.

The base rootfs is read-only, but each terminal stacks a **persistent
per-component overlay** on top (`.xbin/term/<component>/`). So an `apt install`,
an `/etc` tweak, or an extra toolchain **survives across sessions and xbind
restarts** — each component gets its own long-lived dev box. The ⟲ button in the
terminal window resets that layer back to a clean base. (Only one live session
may hold a component's layer at a time; a second concurrent terminal on the same
component gets an ephemeral layer.) This dev layer is the terminal's alone — the
**deployed backend never sees it**; a backend's system deps come from the
component's `setup` ([elements.md](/docs/elements.md)), so install there for
runtime, not just in the shell.

To land a tool in **every** terminal *and* every backend instead, extend the base
image (`docker/rootfs.Dockerfile`) and rebuild it (`make rootfs`). Terminals map a
full uid range, so `sudo`, `apt install`, `useradd`, and running as a non-root
in-container user all work: xbind mounts each sandbox with its own
**fuse-overlayfs** (built from source by `make`, shipped alongside xbind). If
it's ever missing, xbind falls back to kernel overlayfs — then `apt update` still
works but a full install fails with `Invalid cross-device link`.

The status bar has a **network scope** menu. By default a terminal has its own
network namespace with **internet-only** egress — the host's interfaces aren't
visible (`ip addr` shows just `lo` and `bx0`), but the public internet and
xbind (`$XBIN_URL`, so `bx`/`curl`) work. `ping` works too (real reachability);
`traceroute` needs host scope. Switch to **host net** to reach the LAN / services
on the host, **offline** for no network at all, or — where the workspace defines
network sets — one of them by name (🔗 *net set: …*; on an org's tile the menu
also offers 🏢 *org network*). Switching scope restarts the terminal (it can't
change live).

## Versioning

Git is the only history. **Each component is its own repo**, so from a
component's terminal you commit its own dir directly:

```sh
git add -A && git commit -m "counter app"   # in apps/counter — its own repo
```

The workspace root is *also* a repo (`.xbin/`, `data/`, `homes/` ignored) for
workspace-level files and layout — commit that from a **host shell** (terminals
are scoped to their component; the root terminal is disabled). Per-component repos are what make components
**installable**: the Tile Manager can import one straight from a git URL, and
`cp -r apps/counter apps/counter2` (from a root terminal) forks an app locally.
Paths are identities; there is no other registry.

## Where to next

- The component contract in full: [elements.md](/docs/elements.md)
- Letting apps call each other safely: [auth.md](/docs/auth.md)
- Shared state (kv, bus, cron, …): [resources.md](/docs/resources.md)
- Sandboxes, terminal scoping, the dev layer: [isolation.md](/docs/isolation.md)
