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

### A list's filters and its search

`picker style="chips"` as the first child of a list screen is a line above the
rows with no card round it; it scrolls sideways to the screen's edges and leaves
with the rows. The chosen chip is filled and marked as selected. With
`multiple` it holds any number, in `values`, and reports `select`.

```js
html`<screen title="Inbox" style="list" search=${query} searchPlaceholder="Search mail"
    .searchTokens=${tokens} searchFocus=${focus}
    @search=${(e) => { query = e.value; paint(); }}
    @remove-token=${(e) => { tokens = tokens.filter((t) => t.id !== e.id); paint(); }}>
  <toolbar place="bottom">
    <button icon="filter" @tap=${openFilters}>Filter</button>
    <text>Updated just now</text>
    <button icon="compose" style="filled" shortcut="cmd+n" @tap=${compose}>New message</button>
  </toolbar>
  <picker style="chips" value=${box} .options=${[{ value: 'all', label: 'All' },
    { value: 'unread', label: 'Unread', badge: '12' },
    { value: 'flagged', label: 'Flagged', icon: 'flag', tone: 'warn' }]}
    @change=${(e) => { box = e.value; load(); }}/>
  <list>${repeat(mails, (m) => m.id, row)}</list>
</screen>`
```

`searchTokens` are filters that stand in the search field before the query
("from Ada"); one deleted there is gone at once, and you take it out on
`remove-token`. `searchFocus` opens the search with the keyboard up each time it
is a new text: set it to `f${++n}` from a button. In the bottom toolbar a `text`
stands between the buttons, and `style="filled"` makes one of them stand out.
On a `scroll` screen the chips and one `list` after them work the same, with the
list's own `style` (`plain` for an inbox).

### A choice

| | |
|---|---|
| two to four short words | `style="segmented"` |
| a list's filters, a few labels | `style="chips"` |
| a handful in a form | the default (`menu`), or `inline` with a `detail` under each |
| many, or several at once | `style="sheet"`: a row that says the choice; past 12 options its sheet has a search |
| an hour, a number | `style="wheel"` |

An option may have an `icon`, a `tone`, a `detail` (a quiet line: `sheet`,
`inline`), a `badge` (a count: `chips`) and a `section` (its heading: `sheet`,
`menu`). A `sheet` of several reports `select` once, when it closes; chips and
`inline` at each tap.

```js
html`<picker label="Labels" style="sheet" multiple .values=${mail.labels} .options=${labels}
  @select=${(e) => setLabels(mail, e.values)}/>`
```

### A menu behind a button

A `menu` you listen to with `@tap` is a button; held, it opens. VoiceOver has
what is in it as the button's actions. Without `@tap` a tap opens it. `picker`
and `toggle` inside a menu are its ticked items (a picker with `style="menu"` is
a submenu that says the choice).

```js
html`<menu label="Send" icon="arrow-up" style="filled" @tap=${send}>
  <button icon="moon" @tap=${() => sendAt(tonight)}>Tonight, 21:00</button>
  <button icon="calendar" @tap=${pickTime}>Pick a time</button>
</menu>`
```

### Keys on a hardware keyboard

`button shortcut="cmd+shift+d"`: any of `cmd`, `shift`, `alt`, `ctrl` and one key
— a character, or `return`, `escape`, `delete`, `tab`, `space`, `up`, `down`,
`left`, `right`, `home`, `end`, `pageup`, `pagedown`. They work while the button
is on screen and not disabled; of two buttons with the same keys the first one
has them; in a text field the text's own keys (⌘C, a letter, delete) stay the
text's. Keys the system or the app keeps for itself (⌘H, ⌘Tab, ⌘Space, ⌘1 to ⌘9)
and keys nobody has are left out, with a `bad-value` in the preview's list of
diagnostics.

### A sheet that fits, a sheet that holds

`detents="fit"` is as tall as what the sheet holds, follows it when it changes,
and scrolls once it is as tall as the screen allows. `hold` is for something
unsaved: a swipe down, a tap outside and the sheet's own × don't close it but
report `attempt`. Ask, then close it yourself.

```js
html`<sheet open=${writing} title="Note" detents="fit" ?hold=${text !== saved}
    @attempt=${askToDiscard} @dismiss=${() => { writing = false; paint(); }}>…</sheet>`
```

An app before it lets the sheet go and reports `dismiss`: keep the draft there.

### Pages side by side

`pager` shows one child at a time and turns with a swipe. Give each child a
`key` and bind `selected`; `change` says which is in front. It builds only that
one and its neighbours, so two hundred letters are fine. Alone in a `scroll`
screen it takes the whole of it and each page scrolls by itself; elsewhere it is
as tall as the page in front, or its `height`. What scrolls sideways inside a
page — a wide table, code, a map — keeps its swipes: there a swipe never turns
the page.

```js
html`<screen title=${mail.subject}>
  <pager selected=${mail.id} @change=${(e) => open(e.key)}>
    ${repeat(mails, (m) => m.id, (m) => html`<stack><text style="title2">${m.subject}</text>
      <markdown source=${m.body}/></stack>`)}
  </pager>
</screen>`
```

`style="cards"` shows the next one at the edge. Dots stand under up to ten pages
(`dots` false: none; true past ten: "3 of 40"). For a row of things that are not
pages, `<stack axis="h" scroll>`: its children keep their size and run over the
screen's edge.

### Banners, empty states, a countdown

A `notice` and an `empty` take buttons; a `notice` with `@dismiss` has a close
button, with `@tap` its words are one. `<time at=${until} format="timer"/>` counts
down in minutes and seconds ("4:59"), and up once it is past; the app moves it,
you render it once.

### An older app

An app without one of these shows your web page instead of the native view, so
branch: a pager (`supports('pager')`), the picker styles `chips`, `sheet` and
`wheel` and `multiple` (`supports('picker', 4)`), a menu whose tap is a button's
or that holds a picker or a toggle (`supports('menu', 3)`), `detents="fit"`
(`supports('sheet', 3)`), `format="timer"` (`supports('time', 3)`), words in a
toolbar (`supports('toolbar', 3)`), buttons in a `notice` (`supports('notice', 2)`)
or an `empty` (`supports('empty', 2)`). The rest is soft: an older app leaves it
out — it shows its own "Search", no tokens, a sheet that closes when it is
swiped, no keys, no close button on a notice.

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
