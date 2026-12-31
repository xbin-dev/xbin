# Public HTTPS (Traefik) — API

The terminator's own control surface (its frontend is admin of it; nothing
else needs to call this — publishing happens via xbind bindings).

- `GET /state` (reader) — `{routes, settings, running, restarts, error,
  acmeReady, certs, troubles, mayChange, version, wanted}`, under an ETag: the routes bound
  through this terminator (from xbind's `/api/xbin/ingress-routes`), the ACME
  settings, and the supervised traefik process state. `certs` are the
  certificates there are, `[{hosts, from, until, issuer, test?}]` (unix ms;
  `test`: Let's Encrypt's staging), read from traefik's store: names and dates,
  never a key. `troubles` are the last errors traefik logged, `[{at, host?,
  text, count}]`, the newest first; one about a host goes once its certificate
  comes. `version` is the Traefik that runs; `wanted` the one that the setup
  installs, where that is another: it couldn't be had yet and is tried again.
- `POST /settings` (writer) — `{email, staging, noTls}`: ACME account email
  (required for TLS), Let's Encrypt staging toggle, or plain-HTTP mode (when
  TLS is terminated in front of this tile).

How it works end to end: **docs/ingress.md**. Traffic: internet → host
:80/:443 (runtime L4 relay, this tile's `web`/`websecure` exposes) → traefik
(TLS ends here, ACME via its own `net=internet` egress) →
`$XBIN_INGRESS_FORWARD_URL` (xbind's ingress-forward door) → the target tile,
as the anonymous `ingress` principal, confined to its declared public paths.

**In the app** (`native.js`, `card.js`): the sites, what fails first and why in
a few words, then by when their certificates end; one with its certificate and
what Let's Encrypt said; the settings.
