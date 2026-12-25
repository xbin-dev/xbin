# Native patterns: lists, letters, files, undo

How to build the things a phone app is made of with [native.md](/docs/native.md)'s
vocabulary: an inbox's rows, a screen to write on, files, undo, a chat between
people. Every prop and event is in native.md's tables; here is how they go
together. Most of it is **soft** (an app before it draws the rest); where a
branch is needed, the section says which `supports()`.

## Rows and lists

<!-- L -->

## Fields and writing

<!-- F -->

## Screens, menus and pickers

<!-- S -->

## What the app does when you ask

Some things are over in a moment and belong to no place in your tree: a word
that it worked, a way back, a question with three answers. Your code asks and
the app does them, with the system's own screens. Every one is a feature:
`supports('toast')`.

```js
import { native } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

async function archive(letter) {
  hide(letter);                                    // at once
  await selfApi(`/letters/${letter.id}`, { method: 'PATCH', json: { archived: true } });
  native.haptic('success');
  if (native.supports('toast')) native.toast({ text: 'Archived', icon: 'archive', undo: () => bringBack(letter) });
}

async function snooze(letter) {
  const until = await native.choose({
    title: 'Snooze until',
    options: [{ id: 'evening', label: 'This evening' }, { id: 'tomorrow', label: 'Tomorrow, 9:00' }],
  });
  if (!until) return;                              // Cancel
  await selfApi(`/letters/${letter.id}/snooze`, { method: 'POST', json: { until } });
  native.undo('Snooze', () => bringBack(letter));  // no toast: a shake, three fingers, ⌘Z
}
```

- **Undo rather than ask.** What can be taken back needs no confirmation: do
  it, say so, offer Undo. `undo` in a toast is the button and the shake both,
  and it runs once. Keep `confirm` for what can't be undone.
- **Say little.** One short line; the button is one word. A failure the person
  must act on is a `notice` in the screen, not a bar that goes away.
- **A choice** has 2 to 12 answers, the destructive one with `role`. In a row's
  swipe or a long press put them in a `menu` instead; a long list is a `picker`
  with `style="sheet"`.
- **Letters out.** `native.open('mailto:' + address + '?subject=' +
  encodeURIComponent(subject))` opens Mail with the draft, for the person to
  send; a row that does only that is an `action` `{link: 'mailto:…'}`, which
  works from a kept card too and says “opens Mail” to VoiceOver. Only `to`,
  `cc`, `bcc`, `subject`, `body` and `in-reply-to`. For the links of a letter
  itself, `native.open(e.href)`, which takes `http:` too. All of it needs the
  `cap:open-links` grant.
- **Files, people, codes, dates**: `native.preview(files, i)`,
  `native.contact({ kind: 'email', multiple: true })`, `native.scan()`,
  `native.addEvent(invite)`. The person picks on the system's screen; you get
  what was picked, or `null`. Ask right after a tap: a tile that isn't in front
  is refused.

An older app has none of these: `haptic` does nothing there, the others reject
with a sentence that names the call. Draw the old way without them — a
`confirm`, a screen of rows, an https link — and it still works.

## Files, sound and places

**Files** you have are `files`: rows, `chips` in a line, or a `grid` of square
thumbnails. Give each a `src` (a path of your own, as an image's), a `name`,
its `mime` and its `size` in bytes; the app picks the icon and words the rest.
A tap opens the file in the system's viewer (PDF, office files, pictures,
sound, film, text), and a swipe there goes to the next one. A long press
shares it, saves it to Files, or copies a picture.

```js
const files = [
  { id: '1', name: 'Offer.pdf', mime: 'application/pdf', size: 217088, src: `/api/${xbin.self}/files/1` },
  { id: '2', name: 'Roof.jpg', mime: 'image/jpeg', size: 3250586, src: `/api/${xbin.self}/files/2`, low: `/api/${xbin.self}/files/2?w=300` },
  { id: '3', name: 'walk.mov', progress: 0.4 },        // on its way: no src yet
  { id: '4', name: 'all.zip', error: 'Over 25 MB' },   // it failed: say why, briefly
];
html`<files files=${files} @remove=${(e) => drop(e.id)}/>`;
```

- A file is fetched when it is opened, not before, with your frame token. The
  app opens files up to 200 MB. Send `Content-Disposition` when the real name
  isn't the last part of the path: the viewer and Share use it.
- `low` is what a thumbnail is made from. Without it a picture up to 2 MB is its
  own thumbnail, and a larger one keeps its icon.
- HTML, SVG, XML and saved mails open as their source text, never as a page: no
  script runs and nothing is loaded from the web. To show a letter as it looks,
  use a `canvas`.
- With an `@open` listener a tap is yours to answer; the long press stays.

**Attaching** works from any button: `attach` names where the files go, the app
shows the system's own pickers and uploads each file there, by the same rules
as a composer's `upload` (`{name}` in the path, 64 MiB a file, photos as JPEG).
Each one reports `@uploaded` with your backend's answer.

```js
html`<button label="Add files" icon="paperclip" @uploaded=${(e) => add(e.name, e.response)}
  attach=${{ path: 'files?name={name}', from: ['photos', 'scan', 'files'] }}/>`;
```

- `from` says where from; several make the button a menu, one opens at once.
  `scan` is paper through the camera, all pages in one PDF. Where the phone has
  no scanner, or nothing in `from` can give what `accept` asks for, Files opens.
- `response` is `{error, status}` when a file wasn't sent. Check for it.
- A picture or a file **pasted or dropped** into a composer with `upload` is
  uploaded and reported the same way. So is one pasted into a multiline `field`
  that shares its screen or sheet with an `attach` button: that button reports
  it. Pasted words stay words.

**Sound and film** are a `player`. Say how long it is (`duration`, in seconds)
and a film's size (`w`, `h`) and `poster`, so nothing moves when it loads. If
your backend answers range requests (Go's `http.ServeContent` does), a long
recording starts at once; otherwise the app fetches all of it first. One player
plays at a time. It goes on when it is scrolled away and stops when the person
leaves the tile.

```js
html`<player title="Voicemail" src=${`/api/${xbin.self}/calls/7.m4a`} duration=${42} @ended=${heard}/>
  <player kind="video" src="tour.mp4" poster="tour.jpg" w=${1280} h=${720} duration=${74}/>`;
```

**Places** are a `map`, framed to hold all its `markers`. It stands still inside
a scrolling screen unless you say `interactive`. A tapped marker offers Apple
Maps; listen to `@tap` to answer it yourself. The map's pictures come from
Apple, so Apple learns which area is shown. Where the person is, the app
neither asks nor tells you.

```js
html`<map height="l" markers=${[{ id: 'hq', lat: 52.2297, lon: 21.0122, title: 'Office', icon: 'building', tone: 'accent' }]}/>`;
```

**An older app** knows none of these. Ask first and draw a list of names with
`row`s where `native.supports('files')`, `native.supports('player')` or
`native.supports('map')` is false, and leave the button out where
`native.supports('button', 6)` is.

## Text, letters and suggested edits

<!-- T -->

## A chat between people

<!-- H -->

## Notifications with buttons

<!-- N -->
