# 2026-12-31: update the Public HTTPS (Traefik) tile

**If you publish tiles through the Public HTTPS (Traefik) tile, update it:**

1. Upgrade xbin.
2. Run `bx builtin update traefik --safe`, at a quiet moment: connections that are open end.
3. Check: `openssl s_client -connect <your host>:443 -servername <your host> </dev/null 2>/dev/null |
   grep 'TLS1.3 group'` (OpenSSL 3.5 or later) answers `Negotiated TLS1.3 group: X25519MLKEM768`.

Certificates stay. Nothing breaks if you don't, but until then what your visitors send can be
recorded now and read once there is a quantum computer.

## Who's affected

Workspaces that have imported the tile (`bx ls` shows it, `apps/traefik` unless somebody named it
otherwise). It is a copy in your workspace, so an upgrade of xbin doesn't change it.

If something else ends TLS in front of your workspace, see
[what each front needs](/docs/install.md#key-exchange).

## What changed

The tile's version 13 has Traefik 3.8.3. The one before had 3.1.7, of October 2024, which knows
only key exchanges that a quantum computer breaks (X25519 and the NIST curves). With 3.8.3 a
visitor's browser gets **X25519MLKEM768**, which adds ML-KEM to X25519. Chrome and Edge ask for it
since version 131, Firefox since 132, Safari since 26. An older browser gets what it got before.

The setup also checks the SHA-256 of what it downloads, against the release's own, before it
unpacks it. And Traefik no longer asks its makers for newer versions.

## How to migrate

**If you have changed the tile's files**, `--safe` keeps your changes. Where they conflict with the
update it writes nothing and files it as a change proposal, which the tile's agent can work in.
Don't use `--merge` then: it writes conflict markers into the files, and with those in `xbin.json`
your sites are down until they are resolved. In the Tile Manager, under **Updates**, that is
**Propose as PR**; **Replace** discards your changes.

**If the download fails**, or isn't what it should be, your sites go on with the Traefik that was
there, also when xbind is restarted. It is tried again by itself, at least once an hour, and the
tile's page and its log say so. The server downloads 60 MB from github.com.

What you will notice:

- **Connections that are open at that moment end**, as with every change to the tile: a WebSocket,
  a download, an upload. Pages that reconnect by themselves do so. In our try the change took three
  seconds, and none of 1,350 requests during it and after failed.
- **Certificates stay.** The new Traefik takes over the tile's certificates and its account with
  Let's Encrypt, and orders nothing. The old one can read them again, should you go back.
- **More lines in the tile's log**: Traefik now warns that old key exchanges are still allowed, and
  that it passes on headers with an underscore in their name. Both are as intended.

Few tiles or visitors will see a difference:

- The headers `X-Forwarded-Prefix`, `X-Forwarded-Scheme`, `X-Scheme` and `X_Forwarded_For` don't
  reach a tile any more when a visitor, or a proxy in front of the tile, sends them.
- A path with `/..;` or `/.;` in it (`/x/..;y/z`) arrives as `/z`, where it came unchanged.
- `CONNECT` is answered with 501, where it was 502, and an `Upgrade: h2c` isn't passed on.
- A client of TLS 1.2 that knows no signatures but those with SHA-1 is refused. No browser is one; an
  old device may be.

**Going back.** An older xbin runs the updated tile as it is. To have the old Traefik again, run
`git checkout -- .` in the tile's terminal, as long as the update isn't committed there (it takes
back all that isn't, your own changes as well). It takes the certificates back as they are. The
update isn't listed any more then. `bx builtin update traefik` installs it again, and overwrites
changes of your own.

## Why

What is recorded today can still be read in ten years. On 2026-12-30 the US government advised
moving off elliptic curves of this size without delay, first where something has to stay secret
for long. What passes through your public address is everything that your visitors do there, with
their session cookies.
