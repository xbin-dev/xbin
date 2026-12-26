# Working on this tile

A copy of the **starter** template: a static page (`index.html`), a
manifest (`xbin.json`) and its card on the xbin app's mobile screens
(`card.js`; the app opens the page itself when the tile is opened). The
workspace's own `AGENTS.md` (at its root) and `/docs/elements.md` say how a
tile is built — a backend, grants, resources, views. This file is about
three things that are easy to miss.

## Its icon

This tile has no icon yet, on purpose: it is yours to draw for what you
build here. The shell shows a grey plate with the tile's letter until
then, which reads as not finished.

**Every tile has an icon.** A tile is not finished without `icon.svg` at
its root. When the tile has none, start with it, before you build: start a
sub-agent of your own in the background, which draws while you work — hand
it the text of `/docs/tile-icon-brief.md`, the tile's title and one line on
what the tile does. Then check its work with `bx icon <tile>` until it exits
0, and look at the picture it writes (`look-16.png`). Only when you have no
tool that starts a sub-agent, say so and do the brief yourself as a
separate, focused step, first. A sub-agent given another job leaves the icon
alone.

The design system — the plates and what their colours mean, the grid,
what never goes in — is `/docs/tile-icons.md`; the brief is all a
sub-agent needs.

## Its card on a phone

The xbin app's mobile screens show each tile as a card; `card.js` draws
this one, and its comments are the outline of `/docs/native.md` "Build a
card". When the tile has something worth seeing at a glance — a count, a
state, the newest few items — or doing in one tap, make the card show it:
one small read of your backend, an action or two. Look at it without a
phone:

```sh
bx preview --native <this tile> --card 2x3 --out /tmp/card.png   # then 4x3, 4xauto, --dark
bx lint --native <this tile>
```

The app shows the page (`index.html`) when the tile is opened: the card
needs no native view (`"mobile"` names the card entry alone).

## Its view on a phone

When people use the tile on a phone and it is a list, a form or a chat, give
it a **native view**: screens the app draws with its own controls.
`native.example.js` is the start of one, about 70 lines: a list, a swipe with
Undo, a form with one button, what stands there while nothing has loaded.
Nothing loads it under that name. Build your tile's screens in it, name it
`native.js`, and look:

```sh
mv native.example.js native.js
bx preview --native <this tile> --out /tmp/view.png    # and --dark
bx lint --native <this tile>
```

The page stays the tile's UI in the browser: keep both true. No native view?
Delete `native.example.js`. `/docs/native.md` is the reference,
`/docs/native-patterns.md` how lists, letters, files and undo are built.

## A person's workspace agent

People here can have a **workspace agent**: software a model drives, which
xbind lets call a tile's API *as that person* (`/docs/auth.md` §Delegation).
This tile says nothing about it, so the default holds: once the tile has a
backend, a person's agent may call `/api/<this tile>/…` wherever that person
can read the tile — reads freely, and every write only after the person
approved that call (xbind checks). That is the point of a workspace agent,
and for an ordinary app it is what you want. Leave it.

Narrow it in `xbin.json` when the tile is not an ordinary app:

```jsonc
"agent": "read"   // agents see what the person sees and change nothing:
                  // GET and HEAD only. For a dashboard, or while you decide.
"agent": "off"    // agents get nothing. For a tile whose API hands out
                  // secrets or is a control surface: tokens, firewall or
                  // routing rules, terminals, other people's data.
```

Say why in a comment beside it. Absent means `"full"`.

**Routes that must stay a person's.** xbind approves a *call*; only the tile
knows what the call means. If a route *answers* something a person was
asked — an approval, a confirmation, a permission, a sign-in — or changes
what this tile's own automations may do, an agent must not be the one to
call it, or it approves its own way through. Such a call carries
`X-XBin-Agent`; refuse it in the handler:

```go
func approve(w http.ResponseWriter, r *http.Request) {
	if xbin.Caller(r).ByAgent() { // the person's workspace agent, not the person
		xbin.WriteError(w, http.StatusForbidden, "this is for the person themselves")
		return
	}
	// …
}
```

In another runtime, read the header: xbind strips inbound `X-XBin-*`, so
`X-XBin-Agent` on a request is its word. Three more rules of thumb:

- judge a caller by `X-XBin-Role` or `X-XBin-User-Level`, never by
  `X-XBin-From` starting with `user:` — an agent's call has that too, at
  role `reader` or `writer`, never `admin`;
- when an agent's call changes something, store `Caller(r).Agent` beside the
  user, so the history says "Ada's agent" and not "Ada";
- say in `API.md` which routes an agent may not use.
