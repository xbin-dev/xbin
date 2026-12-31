# The app tunnel (iroh)

Decision: D204. The xbin app can reach your workspace through an **iroh
tunnel** instead of over the workspace's web address: the phone and xbind
find each other through a relay (n0's public relays, or one you run) and
talk directly when the network allows. A workspace that sits behind NAT, on
a home connection or a VPN-only network needs no public address for its
apps, and a workspace that does have one can refuse the app anywhere else
("iroh-only"), so an app session can't leak off a phone that left the VPN.

The UI calls it **Iroh tunneling** (admin console → workspace → app).

## What protects the traffic

Two layers, one inside the other, both end to end between the phone and the
server:

- **Outside: iroh** (QUIC + TLS 1.3). It keeps the traffic from the relay and
  from everybody on the way. Its keys are made with X25519 and ML-KEM-768
  together (`X25519MLKEM768`, RFC 10024), so the exchange is post-quantum:
  somebody who records the traffic today and has a quantum computer one day
  still can't read it. Each side is known by its Ed25519 identity, its
  *EndpointId*.
- **Inside: xbin's own layer, Noise.** It keeps the traffic from the process
  iroh runs in, and ties a phone to *this* xbind: xbind holds a Noise static
  key whose public half is in the pairing QR code. Every connection runs a
  fresh handshake (`Noise_IK_25519_ChaChaPoly_SHA256`: forward secret,
  mutually authenticated), bound to both iroh identities, and rekeys as it
  goes. The iroh endpoint is a separate, sandboxed process (`xbin-iroh`); the
  Noise keys and handshakes stay in xbind, so that process sees only
  ciphertext. This layer has X25519 alone. It never travels without iroh's
  around it.

The post-quantum exchange needs both ends to know it. An app built before
2026-12-31 has X25519 in iroh's layer, too. It goes on working, and updating
it is all there is to do: nobody pairs again. `bx app tunnel` says how many of
the connections that are open have which, and xbind's log names the endpoint of
a device that comes without, once a day (`without the post-quantum key
exchange`).

Inside, it is plain HTTP — the same API, the same sign-in: the app still
signs in with its device key (Face ID), and its sessions work only through
the tunnel they were made on.

## Turning it on

1. Admin console → **workspace → app** → **Iroh tunneling** → on (or
   `bx app tunnel on`; `PUT /api/xbin/app-tunnel {"enabled":true}`).
2. Pick the relay: **n0's public relays** (the default — no setup; n0 runs
   them for hobby-scale use, and xbind publishes its endpoint and addresses
   to n0's discovery service) or **your own** (below).
3. **Test** checks that a throwaway endpoint reaches this one through the
   relay (`bx app tunnel test`).

Add a device as before (settings → **Devices** → **Add a device**): with the tunnel on,
the QR code is larger — it also carries how to reach the tunnel. Scan it
with the app, then **compare the codes**: the phone shows six digits, and
your computer shows the same six and the phone's name. Press **Codes match**
only if they do — **They don't** cancels, and nothing is paired. The page
`/xbin/devices` does the same from any browser (an older shell can't show
the code step; use it there).

Phones paired before the tunnel was on keep working over the web address;
an app that supports it moves itself onto the tunnel (the device registers
its tunnel keys at its next sign-in). An older app scanning a tunnel QR code
is told the code is invalid: while iroh-only is off, the dialog offers a
classic code for it.

The app keeps the tunnel only while it is on screen: in the background it
closes it, and coming back it opens a fresh one and checks it with a quick
request before anything uses it; the open screen carries on where it was.
To everything above it the tunnel is just the way to the workspace: while
it is down, requests fail exactly as they do when the phone's network drops
(a tile page sees a lost connection, never a page about the tunnel), and
when it is back, pages that failed load again and the others get the
browser's `online` event — the same as for a workspace the app reaches
directly once its connection returns.
While the app connects and loads, the mark in Home's header says the step
(Connecting, Signing in, Loading tiles, Loading the rest) under the
workspace's name, and beside Connecting what the tunnel does: through its
relay (one step: the app can't tell the relay from the workspace there),
then waiting for its answer. On n0's public relays the workspace can move
from one relay to another while the phone is away; when nothing answers at
the relay the phone knows for 2 seconds, the app looks for the workspace on
n0's other relays as well, and remembers where it found it. Signing in begins only when the workspace has
answered, so a tunnel that is down never reads as a problem with the
device's key. When it fails, it says so and when it tries again, and
Home's error row gives the reason in the tunnel's own words. **Settings → Connection** (the mark opens it too)
shows the tunnel's path, relay and round trip, what it does now and its
attempt, a **Reconnect** button, the last refresh's steps, live updates, and
**Diagnostics** — what the tunnel and the app did lately (connects, drops,
retries, refreshes, sign-ins, the app going away and back). **Copy
diagnostics** copies that with the app's version, for a bug report: it holds
no keys, tickets or tokens, and ids are cut short. A workspace reached
directly has the same screen, without the tunnel's rows.

## Refusing the app outside the tunnel (iroh-only)

**Refuse app connections outside the iroh tunnel** (needs the tunnel on;
turning the tunnel off turns it off). Then:

- a device's sessions, the browser sessions a device opened, and the app's
  password, invite and SSO-ticket sign-ins are refused off the tunnel with
  `403 {"tunnel":"required"}` (an old app shows the message; it never loops
  re-signing in);
- adding a device works only through the tunnel's QR code (an older shell's
  dialog is refused and names `/xbin/devices`);
- browsers are not affected, and the app's SSO browser step still runs at
  the web address (the device then signs in over the tunnel).

The switch says how many devices aren't paired with the tunnel yet — they
are locked out until they pair again (or update and move themselves over
first). If the tunnel itself is down while iroh-only is on, every app is
locked out: the admin console raises a critical alert.

## How many devices

Each person may have **one** app device paired unless you say otherwise:
the workspace default (`bx app limit <n>`, 1–32) and per-person overrides
(`bx user set <id> --max-devices n|default`, 0–32). At the limit, pairing a
new phone over the tunnel offers to **replace** one of the person's devices
in the same step; a classic code is refused until one is removed. Lowering a
limit removes nobody's device.

## Running your own relay

A self-hosted `iroh-relay` keeps the workspace's endpoint off n0's
discovery service and lets you control who uses the relay. It needs a
public host name, TCP 80 and 443 and UDP 7842. Give the host name both an A
and an AAAA record and listen on both: a phone on an IPv6-only network
(several mobile carriers; Apple's App Review tests on one) reaches the
workspace only through the relay, because iroh can't yet cross NAT64 to an
IPv4-only server directly. Get the binary from iroh's GitHub releases
(`iroh-relay-v<version>-x86_64-unknown-linux-musl`) or the `n0computer/iroh-relay`
image, version 1.7.0 or later: the TLS that phones and xbind reach it over has
the post-quantum key exchange, too. An older relay works, with the same
configuration, and the content is as safe with it; but its access token and
who talks to whom travel under X25519 alone.

Is there a proxy in front of the relay that ends the TLS and speaks TLS to the
relay again? Since 1.6 the relay checks which address xbind and the phones
came to, and takes it from `hostname` and its own https port. If that isn't
the address you enter in the console, name the one you do, at the top of the
file (`relay_urls = ["https://relay.example.org"]`), or the relay refuses
everybody with `signature invalid`.

```toml
# iroh-relay.toml — top-level keys before any [table]
enable_quic_addr_discovery = true
metrics_bind_addr = "127.0.0.1:9090"     # metrics are public by default: keep them local
access.shared_token = ["<token>"]        # a list: add the next token before rotating

[tls]
cert_mode = "LetsEncrypt"
hostname = "relay.example.org"
contact = "admin@example.org"            # required for LetsEncrypt
cert_dir = "/var/lib/iroh-relay/certs"

[limits.client.rx]
bytes_per_second = 2097152
max_burst_bytes = 4194304
```

Run it under systemd (`DynamicUser=yes`, `AmbientCapabilities=CAP_NET_BIND_SERVICE`)
or in a container, and keep it patched. In the admin console pick **custom
relay**, enter `https://relay.example.org`, and **generate** a token: it is
shown once — put it in `access.shared_token` and restart the relay, then
**promote** it. The token travels in pairing QR codes (anyone holding one can
use the relay's bandwidth), so rotate it from time to time:

1. **generate next** (or set one), add it to the relay's `access.shared_token`
   list, restart the relay;
2. wait until the console shows every device **synced** (devices fetch the
   staged token whenever they connect);
3. **promote** — xbind switches to it;
4. drop the old token from the relay's list.

`XBIN_IROH_RELAY` overrides the console's relay for one xbind (`n0`, a URL,
or `disabled` — direct addresses only, for tests); see
[config.md](/docs/config.md).

## Threat model, briefly

- **The relay operator (n0's included)** sees endpoint ids, network addresses
  and timing, never content. n0's preset also publishes this xbind's endpoint
  and addresses to n0's discovery; a custom relay doesn't.
- **Somebody who records the traffic** and has a quantum computer years later
  reads none of it, unless the app was built before 2026-12-31: both layers
  have X25519 alone then.
- **Somebody who has a quantum computer while you connect** could work out the
  key behind an endpoint id (Ed25519) and pose as that endpoint to iroh. That
  alone opens nothing: Noise asks for a second key, and to work that one out,
  too, they need its public half. xbind's is in every pairing QR code: with
  one, leaked or made with an account here, such a person could pose as this
  xbind. iroh has announced post-quantum identities for its version 2.
- **A leaked QR code** lets someone try to pair — only with you confirming
  matching codes on your own screen, within minutes; its code never works
  over the web address. It also leaks the relay token until you rotate it.
- **Another app on the phone** can reach the app's local tunnel port; the
  tunnel serves only its own device's signed-in requests and sign-in steps.
- **A stolen phone** can open the tunnel but still needs Face ID to sign
  in; removing the device closes its tunnel and ends its sessions.
- **A leaked app session** is useless off the tunnel it was made on.
- **The sidecar process** holds the iroh key and runs on the host network
  (sandboxed, no capabilities): it could impersonate the endpoint or drop
  traffic, but not read or forge what travels inside Noise. (What it could
  keep of that for a quantum computer has X25519 alone.)
- **The server's keys** (`data/app-tunnel/keys.json`, outside the vault so a
  sealed workspace's apps still sign in) let whoever steals them impersonate
  this xbind to its phones; recovery is new keys and pairing every device
  again.

## API

`GET|PUT /api/xbin/app-tunnel`, `POST /api/xbin/app-tunnel/relay-tokens`,
`POST /api/xbin/app-tunnel/test`, `GET /api/xbin/app-tunnel/client`,
`POST /api/xbin/devices/enroll-code {"tunnel":true}`,
`GET /api/xbin/devices/pairing/<id>`, `POST /api/xbin/devices/pairing/<id>/confirm`,
`POST /api/xbin/devices/<id>/tunnel`, `GET|PUT /api/xbin/devices/limits`, the
page `/xbin/devices` ([protocol/devices.md](/docs/protocol/devices.md), [protocol/core.md](/docs/protocol/core.md)); the wire contract
the app implements is `native/spec/tunnel.md` in the source tree.
