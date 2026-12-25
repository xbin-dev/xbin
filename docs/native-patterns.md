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

<!-- C -->

## Files, sound and places

<!-- M -->

## Text, letters and suggested edits

<!-- T -->

## A chat between people

A `message` with an `avatar` is another person's: a bubble with the round
picture beside it, or the initials where there is none. Several messages of
one sender in a row show it once, by the last, and stand in one line; give
`sender` and `time` on the first of them only. The person's own messages have
`role="user"` and no avatar.

```js
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';

let messages = [], draft = '', caret = 0, jump = '', answering = null;

const message = (m) => html`
  <message role=${m.mine ? 'user' : 'assistant'} text=${m.text} status=${m.status ?? nothing}
           avatar=${m.mine ? nothing : { name: m.by, src: m.picture }} sender=${m.first ? m.by : nothing}
           quote=${m.answers ? { sender: m.answers.by, text: m.answers.text } : nothing} @quote=${() => { jump = m.answers.id; paint(); }}
           reactions=${m.reactions} emojis=${['👍', '❤️', '😂', '😮', '🙏']} @react=${(e) => react(m, e.emoji)}
           @reply=${() => { answering = m; caret++; paint(); }} @retry=${() => send(m)}>
    <actions menu="press">
      <button icon="copy" copy=${m.text}>Copy</button>
      ${native.supports('actions', 3) ? html`<menu label="Remind me" icon="clock">
        <button @tap=${() => remind(m, 'tonight')}>Tonight</button>
        <button @tap=${() => remind(m, 'tomorrow')}>Tomorrow</button>
      </menu>` : nothing}
    </actions>
  </message>`;

const between = (m) => (native.supports('transcript', 4)
  ? html`<separator at=${m.day}/>` : html`<text style="caption" tone="muted">${m.dayName}</text>`);

const paint = () => render(html`<screen title="Allotment" style="scroll">
  <transcript follow scrollTo=${jump || nothing}>${repeat(messages, (m) => m.id, (m) => (m.day ? between(m) : message(m)))}</transcript>
  <composer value=${draft} focus=${caret ? String(caret) : nothing}
            context=${answering ? [{ id: 'answer', label: `To ${answering.by}`, icon: 'reply' }] : nothing}
            @remove-context=${() => { answering = null; paint(); }}
            @input=${(e) => { draft = e.value; paint(); }} @send=${(e) => say(e.value)}/>
</screen>`);
```

- **The long press.** `actions menu="press"` leaves nothing beside a message:
  no ⋯, no copy button. A long press on the bubble opens its menu: the
  `emojis` in a row, Reply where you listen for `reply`, your buttons,
  dividers and submenus, and Select text. A long press on the words can't
  select them and open a menu at once, so Select text shows them by themselves,
  any part to select and copy. `emojis` and `@reply` make the menu too where
  `menu` isn't set; the ⋯ then stays. VoiceOver has every item as an action.
- **Reply.** A swipe to the right on the message. It isn't yours to tell from
  scrolling, the swipe back or a wide code block: the app does. Answer it by
  saying in the composer whom (`context`) and changing `focus`: the caret is in
  the box and the keyboard up. Any new value does that, a first one too.
- **What it answers.** `quote` is who and one line; on `quote` give the
  message's key to the transcript's `scrollTo`.
- **Reactions.** You hold them: on `react` add or take away the person's own,
  and render. `mine` outlines a chip; `label` says who, for VoiceOver.
- **What became of it.** `status` is a word under the person's own message.
  Put it on the last one, and on each that is `sending` or `failed`; on every
  message it is noise. `failed` says Not sent, with Try again (`retry`).
- **Files.** A tap on a file with a `src` opens it, a swipe goes to the
  message's next one. Listen for `file` to answer the tap yourself.
- **Between messages**: `separator` (a day, "New"), `files`, `player`, `edits`.
  A separator has a key as a message does: with `anchor` a room opens at "New",
  with `scrollTo` it goes there.

**An older app** leaves out the picture, the quote, reactions, status, the
swipe and the caret, and shows the ⋯: keep `sender`, so it is plain whom a
message is from, and give it a Reply button there (`native.supports('message',
4)` tells). It has no place for a `separator`, `files`, a `player` or `edits`
in a transcript, nor for a submenu or a divider among a message's actions: ask
`native.supports('transcript', 4)` and `native.supports('actions', 3)`, as
above, or it shows your web page.

## Notifications with buttons

<!-- N -->
