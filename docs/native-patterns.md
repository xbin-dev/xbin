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

### Words to tap and select

`<text links>` makes the web addresses, mail addresses and phone numbers in
plain text links; `message` has it too, for text that isn't markdown. The app
finds them: `https://…`, `www.…` and `example.com/…`, `ada@example.com`,
`+420 777 123 456`. File names, paths, order numbers and dates stay text. A tap
reports `link {href}` (`mailto:` and `tel:` for the last two) and opens as a
link in markdown does.

`<markdown selectable>` lets a person select across paragraphs, headings, lists
and quotes. Code and tables between them are selected by themselves. While
`streaming` is set it draws as always; set it to false when the text is whole.

`selectionMenu` puts your own items in the menu over selected words, before
Copy: at most four, on `text`, `markdown`, `message` and `canvas`. A choice
reports `selection` with its id and the words. VoiceOver offers the same items
on each paragraph.

```js
const MENU = [{ id: 'quote', label: 'Quote', icon: 'quote' }, { id: 'task', label: 'Make a task' }];
const chosen = (e) => (e.id === 'quote' ? quote(e.text) : addTask(e.text)); // e.text: plain text, at most 20,000 characters
html`<markdown source=${note.body} selectable selectionMenu=${MENU} @selection=${chosen}/>
  <text links @link=${(e) => log(e.href)}>${note.contact}</text>`;
```

An older app draws the same words without links, a selection across paragraphs
or your items. Keep a button for anything a person must be able to do.

### A letter in HTML

An original letter lies among native rows with `<canvas html=${letter} fit>`:
the island is as tall as its page and the screen scrolls, not the letter. A page
wider than the screen (a table of 600) is scaled down to it, to a third at most;
what is wider still scrolls sideways. The height follows when pictures come in,
the phone turns or the text size changes. A page past 20,000 points scrolls in
its island.

- `height` is what an older app draws, and what stands until the page is
  measured (a moment). In the page `100vh` is that height, and a least height
  of `100vh` counts for nothing.
- `images="web"` loads its pictures from https addresses, without cookies or a
  referrer. The sender's server still sees that the letter was opened, when, and
  from which network. Ask first, and remember the answer by sender:

```js
const letter = (m) => html`
  <section>
    <row title=${m.from} detail=${m.time}/>
    ${m.hasPictures && !allowed.has(m.from) ? html`<button icon="photo" @tap=${() => { allowed.add(m.from); paint(); }}>Load pictures</button>` : nothing}
    <canvas html=${m.html} fit height="l" images=${allowed.has(m.from) ? 'web' : 'none'}
      selectionMenu=${[{ id: 'quote', label: 'Quote' }]} @selection=${(e) => quote(e.text)}
      @link=${(e) => native.open(e.href)}/>
  </section>`;
```

- No script of the letter runs, whatever it holds, and nothing else of it loads:
  no fonts, styles, frames, films or forms. Links go nowhere by themselves: a tap
  reports `link`.
- The page is transparent, in the light or dark default colours. Letters are
  written for white paper: give one with colours of its own a white ground
  (`<div style="background:#fff;color:#000">…</div>` around it).
- `fit` works for a page of your own too (`src`): it follows what your scripts
  add or take away. `bx preview --native` can't look into that page: there it
  keeps `height`.

In an app before rev 3 the letter has the height you gave it and scrolls; use
`height="xl"` there, or a screen of its own with `fill`.

### Suggested edits

`<edits before=${text} after=${suggestion}>` shows a rewrite word by word: what
goes is struck out, what comes is underlined. The person steps through the
changes and accepts or rejects each. You get the text as it stands after every
decision:

```js
let state = { decisions: [], text: draft, open: null };
html`<edits before=${draft} after=${suggestion} decisions=${state.decisions}
    @decide=${(e) => { state = e; paint(); }}/>
  <button role="primary" ?disabled=${state.open !== 0} @tap=${() => save(state.text)}>Apply</button>`;
```

- `text` is the whole text by the decisions so far. A change still open counts
  as it was before. `open` is how many are left.
- To take the whole suggestion at once, save `suggestion`; to take none of it,
  keep `before`. No decision is needed for either.
- The runtime compares the texts, once, at most 20,000 characters a side (a
  longer text is one change). A new `before` or `after` starts again: clear
  `decisions` with it.
- `disabled` while you save.

`edits` is a new primitive: an app without it shows your web page. Ask
`xbin.native.supports('edits')`, and show the suggestion as `markdown` with an
Accept button where it is missing.

## A chat between people

<!-- H -->

## Notifications with buttons

<!-- N -->
