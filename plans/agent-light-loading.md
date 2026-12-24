# Conversations and their pictures on a slow link

> Status: implemented (2026-12-24), D416–D417. Measured after: §8.

The owner, 2026-12-24: "Agent gallery, agent backlog load - images should load waay downscaled/compressed given they
initially display super small, only load full images when opening a full image. On mobile loading long tile agent (and
presumably other agents) conversations is extremely slow (presumably because 1-2 mbps internet and loading full images
don't mix). Ideally load conversations paginated, as before, starting at the end so it can be picked up instantly, also
prefill images with their sizes so that things don't jump around as they load".

## 1. What it costs today

The scripted agent's `workday 40` (sdk/acp/acptest/workday.go: 40 steps, a 1.4 MB screenshot every fourth) through
`hack/demo/latency -delay 60ms -kbit 1500`, a phone on 1.5 Mbit/s:

| the tail page | sent (gzip) | time |
|---|---|---|
| `limit=200`, as every client asks (198 events, 3 screenshots) | 5.4 MB | 28.8 s |
| the same without the pictures' bytes | 142 KB | ≈0.9 s |
| `limit=50` without them (39 events) | 18 KB | ≈0.2 s |

| # | Fault | Where |
|---|---|---|
| 1 | A picture's base64 is part of the event, so a page carries every picture in it, before a word is drawn | `/term/sessions/<id>/events`, `/agent/history/<id>/events` |
| 2 | A page is bounded by events, not by weight; past 8 MiB it isn't compressed either (D303's limit) | the same |
| 3 | A live picture reaches the app twice (the follow stream and `/ws/events`), other conversations' pictures too | `/ws/events`, the app's Feed.swift |
| 4 | "Load older" of Recent media, and a sub-agent's newest page, read whole pictures | `web/agent-media.js`, the app's AgentMedia.swift |
| 5 | The agent template's previews are PNG for PNG and up to 1024 px wide: hundreds of KB each | `_backend/thumb.go`, `native/media.js` |
| 6 | The agent template's answers aren't compressed: a backend's go out as they come (D303) | the template's backend |
| 7 | The app's `image` keeps a 4:3 box and takes the picture's shape when it is there: the page jumps | XbinRenderer Images.swift |

## 2. Targets, on that link

- Opening a conversation, its page already loaded: the last messages can be read within **1 s**, for at most **120 KB**
  sent, whatever pictures it holds. The composer can be typed in at once.
- No picture costs more than **40 KB** until somebody opens it large. A gallery of forty: at most 600 KB, and only what
  is near the view.
- **Nothing moves** when a picture arrives: its box is right before its first byte.
- Opened large, the preview is there at once and the picture itself replaces it in place.

## 3. The contract (xbind)

**Pictures by reference.** `images=ref` on `GET /term/sessions/<id>/events` (a page, `since=`, `follow=1`), on
`GET /agent/history/<id>/events` and on `/ws/events` (its `session` events). Without it every answer is byte for byte
what it is today. With it an image item of a call's `content` is

```
{type: "content", content: {type: "image", mimeType, ref: "<seq>.<i>", bytes, w, h}}
```

with no `data`: `mimeType`, `w`, `h` read from the bytes by the rules of `web/chat/media-model.js` `sniff` (an EXIF
turn applied; 0 not known), `bytes` the decoded size, `i` the item's place among the event's image items from 0. One
that is none of PNG, JPEG, GIF, WebP is `{type: "image", mimeType: "", other: true}`. A run of base64 over 16 KiB left
in `rawOutput` or `rawInput` is replaced by `(<n> bytes not sent)`. The stored log doesn't change.

**A picture.** `GET /term/sessions/<id>/image?ref=<seq>.<i>[&w=<px>]` and `GET /agent/history/<id>/image?ref=…[&w=…]`:
whoever may read that event through that session's or entry's `events` may read its picture, nobody else. Without `w`
its bytes. With `w` a copy at most that wide (never enlarged; `w` goes up to the next of 64, 128, 256, 512, 1024,
2048): JPEG at quality 70 where every pixel is opaque, else PNG; a picture already that narrow and at most 32 KiB as it
is. One that can't be scaled (WebP, too many pixels, broken): as it is up to 256 KiB, else **422** `{error}`. **404** no
such event or item, **410** it was there and isn't kept any more. `Content-Type` from the bytes, `nosniff`, a CSP that
runs nothing, `ETag`, `Cache-Control: private, no-cache`.

**A page by weight.** `bytes=<n>` (16 KiB to 8 MiB) beside `limit` and `before`: the page is as long as `limit` says or
until its events, as they are sent, weigh `n`, whichever is first, cut at a safe cut (D130); one card heavier than `n`
is sent whole. An xbind before this ignores all three parameters: a client then has the pictures in `data`, as ever.

**Fewer live events.** `/ws/events?skip=<type,type>`: events of those types aren't sent.

## 4. What every client does

- It asks `images=ref` always, and reads both forms of an item: with `data`, or with `ref`.
- **First page small:** `limit=60&bytes=131072`. Drawn as soon as it is there, scrolled to its end. The page before it
  is asked for once that is drawn (when what is loaded is less than two screens), then as the reader nears the top.
- **Boxes first.** A picture's box is made from `w` and `h`; a plate of the box's shade until it is there. Not known
  (0): a fixed box that stays, the picture fitted into it.
- **Previews.** `w` = the box's width in CSS pixels × min(2, the display's scale), 512 at most (a large screenshot is
  35 KB there, 110 KB at 1024). Asked for only near the view, two or three at a time, dropped from the queue when scrolled away. Kept in memory by session, ref and width.
- **The picture itself** only when it is opened large (or saved, shared): the preview first, enlarged, then the picture
  in its place, with a mark while it is on its way. Newer and older: that one's preview at once, its picture after.
- 422: the box keeps its plate and facts; opened large, the picture itself is read.

## 5. The agent template

- `GET /runs/{id}/thumb` takes `fmt=auto` (JPEG at quality 70 where opaque, else PNG); the pages ask for it, at the
  widths of §4. `/raw` only in the large view.
- Its backend compresses its own whole JSON answers over 1 KiB when the request says gzip, by D303's rules (whole
  answers only, never a stream, the filler); xbind passes a backend's own `Content-Encoding` through.
- `GET /runs/{id}/view` takes `bytes=` as §3; its first page is small as in §4. What else a page repeats (files,
  config, memory, chain) is measured, and what weighs is asked for once.
- Files a person attached, pictures a card shows (docs, browser_check): previews and boxes by the same rules.

## 6. The app's vocabulary

`image` revision 2: `w`, `h` (the picture's own size in pixels), its box made from them before it loads; without them the
box it has while loading stays, the picture fitted into it. And `low`, a small copy's `src` under the same rules: drawn
enlarged in the box until `src` is there. `message` revision 3: an item of `files` takes `w` and `h`. All soft: an app
below the revision does without them.

## 7. Order

L1 xbind (§3); L2 the web's chat kit, the Agent tab and Recent media (§4); L3 the agent template, its web and its app
pages (§5); L4 the app: conversations, Recent media, the renderer (§4, §6). At once, each against this contract; L2 and
L4 merge L1's branch as soon as it stands. Then: one measured run of all three on the slow link, light and dark
pictures, the full check.

## 8. Measured after

`workday 40`, 1.5 Mbit/s, 120 ms round trip, until the last message can be read:

| | before | after |
|---|---|---|
| Agent tab, 390 and 1600 px | 29.2 s, 5.4 MB | 0.3 s, 23 KB |
| the app, iPhone (simulator) | 29.5 s | 0.6–0.9 s, 18.5 KB |
| agent template, web (231 messages, 40 pictures) | 1.4 s; all of it 9.4 s, 1.6 MB | 0.5 s; 1 s, 61 KB |
| agent template, in the app | 1.2 s, 188 KB | 0.3 s, 38 KB |
| workspace agent, web | 3.8 s | 2.8 s |

Nothing moves when a picture comes, on the web or in the app. Left as it is: the workspace agent's page asks for about a
hundred modules again (46 KB, 2 s on this link) before its first answer; an iPad's gallery cells need the 512 px copy,
so forty of them are 1.4 MB; a WebP has no copy; a picture past a session's 64 MiB kept log is only the copy drawn.
