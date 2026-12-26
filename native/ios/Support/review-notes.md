# App Review Notes — draft

What to paste into App Store Connect → the version → App Review Information →
Notes, for the first submission with app tunnels (D204). The owner fills the
`<…>` placeholders and sets up the demo workspace before submitting; keep this
file in step with the app (native/AGENTS.md → "App Store").

---

xbin is a client for self-hosted workspaces. People run the xbin server on
their own machine or a server they control, and use this app to reach their
own workspace: its apps ("tiles"), terminals and agent sessions. The app
talks only to workspaces its user adds; it has no accounts of ours and no
content of its own.

**Demo workspace.** `<https://demo.example.com>`, account `<reviewer>`,
password `<password>`. Log in → Enter workspace address → the address →
Continue → the account. The device then gets a key in its Secure Enclave;
later sign-ins are a Face ID prompt.

**What runs in the app.** Everything comes from the user's own server. A
tile is a web app it hosts, shown in a WKWebView. A tile may also ship
native.js: its own JavaScript modules, which the app downloads from that
server and runs in WebKit (a hidden WKWebView). The script returns a screen,
or a small card, in a fixed vocabulary (lists, fields, buttons, charts),
drawn by the app's own SwiftUI views. The app keeps
these files by SHA-256, checked against the hash the server names, and
fetches ahead only those of the tiles on the screen shown (Settings →
Preload code). It is interpreted JavaScript in WebKit, never native code:
nothing is compiled or installed, and it changes what a tile shows, not what
the app does. Tile code gets no native APIs (only the screen, dialogs, the
tile's title, copy, share, links the user taps and the small store below);
files reach it only when the user picks them. Settings → Native views, or
the app's remote switch for a faulty build, turns native screens off.

**Cards.** A screen shows each tile as a card. A card's buttons may carry
an action the app runs itself, also from its kept copy of the card: a
request to that tile's own API (never another tile's or the server's own), opening the tile's page, copy, share, and an https
link, which opens in Safari only when the user's server gave the tile the
"open links" permission. A tile's script may keep small values on the
device for its card, out of backups, removed with the tile, at sign-out and
with the workspace. Example: the demo's <Counter> tile and its card's +1.

**App tunnels (pairing).** An administrator can require that the app
connects only through an encrypted tunnel. To test: sign in to the demo in a
computer's browser, click **settings** → **add a device**; in the
app, Log in → Scan QR code → **Pair**; click **Codes match** on the computer
when both show the same six digits.

**Workspace agent.** Where the administrator turned it on, each person has
an assistant that runs on their own server, never in the app: the last
button of every top bar and a row on Home open it. When it
asks to change one of the person's apps or start a coding session, the app
shows its own approval sheet with the exact request as the server reports
it; nothing happens until the person taps Allow or Deny. Wider grants and
administrator changes ask for Face ID first; Pause stops it at once. The
app runs no model. The demo account has an agent.

**Dictation** starts by a tap on a message box's mic, recognized on the device.

**Not a VPN.** The tunnel carries only this app's own traffic to the user's
own workspace: no NetworkExtension, no VPN configuration, nothing routed for
the system or other apps. In the foreground the app forwards its own
requests (its web views' too) from 127.0.0.1 through it. Background modes
only clear decided notifications and the badge. Local Network: the tunnel
looks for a direct path on the same network; declined, it uses the
workspace's relay.

**Encryption.** Noise (X25519, ChaChaPoly, SHA-256 through CryptoKit) end to
end with the workspace, inside iroh's QUIC/TLS (rustls, open-source
IrohLib). Standard algorithms, none proprietary.

**Plain http.** Users enter their own server's address, often http on a
private network or VPN (the app warns), hence `NSAllowsArbitraryLoads`.

**Privacy.** The app collects nothing for us: https://xbin.dev/privacy.html.
Open-source licences: Settings → About.
