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

<!-- M -->

## Text, letters and suggested edits

<!-- T -->

## A chat between people

<!-- H -->

## Notifications with buttons

<!-- N -->
