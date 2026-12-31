# 2026-12-31: update the Public HTTPS (Traefik) tile

**Whoever runs the Public HTTPS (Traefik) tile should update it.** Nothing breaks for those who
don't, but until then what their visitors send can be recorded now and read later.

## What changed

The tile's version 13 has Traefik 3.8.3. The one before had 3.1.7, of October 2024, which knows
only key exchanges that a quantum computer breaks (X25519 and the NIST curves). With 3.8.3 a
visitor's browser gets **X25519MLKEM768**, which adds ML-KEM to X25519. Chrome and Edge ask for it
since version 131, Firefox since 132, Safari since 26. An older browser gets what it got before.

The setup also checks the SHA-256 of what it downloads, against the release's own, before it
unpacks it. And Traefik no longer asks its makers for newer versions.

## Who's affected

Workspaces that have imported the tile (`bx ls` shows it, `apps/traefik` unless somebody named it
otherwise). It is a copy in your workspace, so an upgrade of xbin doesn't change it.

If something else ends TLS in front of your workspace, see
[what each front needs](/docs/install.md#key-exchange).

## How to migrate

1. Upgrade xbin.
2. `bx builtin update traefik`, or **Replace** in the Tile Manager under **Updates**. If you have
   changed the tile's files, `bx builtin update traefik --merge` keeps your changes.

The server downloads 60 MB from github.com for it. The old Traefik goes on until the new one is
there. It also goes on if the download fails or its sum is wrong (the tile's log says so): repeat
that before xbind is restarted, since nothing is left to serve with then. In our try the change
took three seconds, and of 1,350 requests during it and after none failed.

What you will notice:

- **Connections that are open at that moment end**, as with every change to the tile: a WebSocket,
  a download, an upload. Pages that reconnect by themselves do so. Choose a quiet moment.
- **Certificates stay.** The new Traefik takes over the tile's certificates and its account with
  Let's Encrypt, and orders nothing. The old one can read them again, should you go back.
- **More lines in the tile's log**: Traefik now warns that old key exchanges are still allowed, and
  that it passes on headers with an underscore in their name. Both are as intended.

Few tiles will see a difference in what reaches them:

- The headers `X-Forwarded-Prefix`, `X-Forwarded-Scheme`, `X-Scheme` and `X_Forwarded_For` don't
  reach a tile any more when a visitor, or a proxy in front of the tile, sends them.
- A path with `/..;` or `/.;` in it (`/x/..;y/z`) arrives as `/z`, where it came unchanged.
- `CONNECT` is answered with 501, where it was 502, and an `Upgrade: h2c` isn't passed on.

To check: `openssl s_client -connect <your host>:443 -servername <your host> </dev/null 2>/dev/null |
grep 'TLS1.3 group'` (OpenSSL 3.5 or later) answers `Negotiated TLS1.3 group: X25519MLKEM768`.

**Going back.** An older xbin runs the updated tile as it is. To have the old Traefik again, run
`git checkout -- .` in the tile's terminal, as long as the update isn't committed there. It takes
the certificates back as they are. The update isn't listed any more then, and
`bx builtin update traefik` installs it again.

## Why

What is recorded today can still be read in ten years. On 2026-12-30 the US government advised
moving off elliptic curves of this size without delay, first where something has to stay secret
for long. What passes through your public address is everything that your visitors do there, with
their session cookies.
