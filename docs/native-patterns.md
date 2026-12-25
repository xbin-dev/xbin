# Native patterns: lists, letters, files, undo

How to build the things a phone app is made of with [native.md](/docs/native.md)'s
vocabulary: an inbox's rows, a screen to write on, files, undo, a chat between
people. Every prop and event is in native.md's tables; here is how they go
together. Most of it is **soft** (an app before it draws the rest); where a
branch is needed, the section says which `supports()`.

## Rows and lists

<!-- L -->

## Fields and writing

A letter is a screen with no boxes: whom it goes to as tokens, the subject
right after its label, and a page that grows with the text. When it opens, the
caret is above the quoted text and the keyboard is up. In a sheet, put this
`screen` in the `sheet`, alone: a sheet's own children are a form's rows.

```js
<screen title="Reply">
  <tokenfield label="To" kind="email" contacts="email" value=${to} query=${typed}
    suggestions=${found.map((p) => ({ value: p.address, label: p.name, detail: p.address }))}
    @input=${(e) => { typed = e.value; look(typed); paint(); }}
    @add=${(e) => { to = [...to, person(e.value || e.text, e.name)]; paint(); }}
    @remove=${(e) => { to = to.filter((t) => t.id !== e.id); paint(); }}/>
  <divider/>
  <field label="Subject" inline align="start" plain value=${subject} @input=${…}/>
  <divider/>
  <field kind="multiline" plain maxLines="0" minLines="8" format="markdown"
    focus=${`reply-${letter.id}`} caret="start" value=${body} @input=${…}/>
</screen>
```

**The caret.** `focus` is a word of your choice. The caret goes into the field
when it first appears with one, and again each time the word changes; `""` or
none asks nothing. So give each opening its own word (`reply-42`, a count) and
leave it as it is while the person writes. It works in a sheet and on a pushed
screen that are still coming in. A field that scrolls away and back does not
take the caret again.

**Recipients and labels** (`tokenfield`). The tokens are yours: the app says
`add` and `remove`, and shows what your next render holds.

- `add` comes once for each thing: typed and ended with a comma, a semicolon
  or return, or left standing when it looks whole for its `kind`; pasted
  ("Ada <ada@x.org>, bob@y.org" is two); chosen from `suggestions` (`value` is
  the suggestion's); chosen from the person's contacts. With `kind="email"`
  and `"tel"`, `text` is the address or the number and `name` the name beside
  it, when there was one.
- An address you refuse stays, with `tone="danger"`: the person sees which one
  and corrects it. Don't drop it silently.
- `suggestions` are what you found for `query`; the first eight are shown.
  Keep them until the next answer, so the list doesn't blink.
- A backspace before the first letter selects the last token and shows its
  `detail`; another removes it. A tap selects one and reports `tap`.
- `contacts` opens the system's own list. The app never reads the contacts:
  you get the people chosen, and nothing else.

**Writing.** `format="markdown"` puts bold, italic, strikethrough, link, lists,
quote and code over the keyboard; the marks are typed into the text, and the
value is markdown. Return goes on with a list and ends it on an empty item. A
`toolbar` in the field puts your own buttons there too, before the marks:

```js
<field kind="multiline" plain maxLines="0" value=${body} insert=${snippet} @input=${…}>
  <toolbar>
    <menu icon="doc" label="Templates">
      <button label="Thank you" @tap=${() => { snippet = { id: String(++n), text: 'Thank you.\n' }; paint(); }}/>
    </menu>
  </toolbar>
</field>
```

`insert` puts its text in at the caret whenever its `id` changes, and comes back
as `input`. One that is there when the field first appears counts as done.

**What the keyboard knows.** `autofill` says what a field is (a name, an
address, a new password, a one-time code) and the keyboard offers it;
`capitalize` and `correct` say how it helps. `kind="code"` is a field for
digits. `max` stops at so many characters as a person counts them: a paste is
cut there, and the count shows from four fifths of it on.

**Days, times, colours.** `kind="datetime"` holds `2026-12-25T14:30`, with no
zone: the time on the person's clock. `from` and `to` are its bounds, in the
value's form. `calendar` draws the month in place, for a screen that is about
choosing a day. `kind="color"` holds `#1f3dff`.

**An older app** draws a `field` without what is new: its box, three to eight
lines, no bar, no suggestions. Two things need a branch. A `toolbar` inside a
field: ask `native.supports('field', 3)`. A `tokenfield`: ask
`native.supports('tokenfield')` and give the older app a `field` with the
addresses and commas between them.

## Screens, menus and pickers

<!-- S -->

## What the app does when you ask

<!-- C -->

## Files, sound and places

<!-- M -->

## Text, letters and suggested edits

<!-- T -->

## A chat between people

<!-- H -->

## Notifications with buttons

<!-- N -->
