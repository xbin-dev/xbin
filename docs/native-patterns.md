# Native patterns: lists, letters, files, undo

How to build the things a phone app is made of with [native.md](/docs/native.md)'s
vocabulary: an inbox's rows, a screen to write on, files, undo, a chat between
people. Every prop and event is in native.md's tables; here is how they go
together. Most of it is **soft** (an app before it draws the rest); where a
branch is needed, the section says which `supports()`.

## Rows and lists

**An inbox's row.** A `plain` list in a `screen style="list"` lies edge to edge,
and its sections' headers stay at the top while their rows pass under them. What
stands beside the list in the screen (a notice, filter chips) is a row of it.

```js
const letter = (m) => html`
  <row avatar=${{ name: m.from, src: m.picture }} title=${m.from} titleLines=${1} ?unread=${m.unread}
       detailAt=${m.at} detailPlace="title" subtitle=${m.subject} subtitleLines=${1} text=${m.preview}
       marks=${m.files ? [{ icon: 'paperclip', label: 'has a file' }] : nothing}
       chips=${m.labels.map((l) => ({ text: l.name, tone: l.tone }))} nav @tap=${() => open(m)}>
    <actions edge="leading" full menu="press">
      <button icon="mail-open" tone="accent" @tap=${() => read(m)}>Read</button>
    </actions>
    <actions full menu="press">
      <button icon="archive" tone="ok" @tap=${() => archive(m)}>Archive</button>
      <menu icon="snooze" label="Snooze">
        ${TIMES.map((t) => html`<button @tap=${() => snooze(m, t)}>${t.label}</button>`)}
      </menu>
      <divider/>
      <button icon="spam" place="menu" @tap=${() => junk(m)}>Junk</button>
    </actions>
  </row>`;
render(html`<screen title="Inbox" style="list"><list style="plain">
  <section title="Today">${repeat(today, (m) => m.id, letter)}</section></list></screen>`);
```

- `unread` is the bold title and a dot in the margin, read out as "Unread".
  `detailPlace="title"` puts the time (and the chevron) at the end of the title's
  line and a `badge` at the end of the subtitle's; the title gives way, the time
  doesn't. `text` is the third line: two lines of it unless `textLines` says so.
  Line breaks in `subtitle` and `text` are kept, and a line limit counts them.
- Each `mark` needs a `label`: it is what VoiceOver says for the glyph.
- `menu="press"` leaves the ⋯ out; the menu opens by a long press, and VoiceOver
  has every action, a submenu's as "Snooze: Tomorrow". Say it on each `actions`
  of the row. `place="swipe"` or `"menu"` keeps a button to one of the two.
- A swipe's colour is its button's `tone`. With `full`, a swipe all the way runs
  the first button. A `menu` among them swipes too: its tap opens the choices as a
  sheet of actions. That is not soft: ask `supports('actions', 3)`, and without it
  give one button (Snooze: until tomorrow).

**Picking rows.** Bind `selecting` and `selected`, and answer both events; the rows
are named by your own keys (`key=`, else the key of their `repeat` item), as
strings. A `selecting` you bind also starts when two fingers are drawn down the rows.

```js
<list selecting=${picking} selected=${picked}
      @selecting=${(e) => { picking = e.value; picked = []; paint(); }}
      @select=${(e) => { picked = e.keys; paint(); }}>…</list>
```

While it is on, a tap picks and sends no `tap`, and no swipe or menu opens. Put what
can be done in a bottom `toolbar`, and Done in the bar. A picked row that leaves the
list (a filter) stays in `selected` until you take it out.

**Dragging rows.** `reorder` and `@move`: the row is held, then dragged; while
`selecting`, by a handle. `before` is the key of the row it now stands before, `null`
at the end. A row of a section moves within that section.

```js
const move = ({ key, before }) => {
  const it = tasks.find((t) => t.id === key), rest = tasks.filter((t) => t !== it);
  rest.splice(before === null ? rest.length : rest.findIndex((t) => t.id === before), 0, it);
  tasks = rest; paint();
};
```

The row stays where it was dropped until your next render; render the old order to
refuse it. Picking and dragging want the list to be the screen's own: a list screen,
or a `scroll` screen with the list alone in it.

**A long list.** `density="compact"` for more rows on a screen. A section's `index`
(one letter) gives the list a strip along its edge; `more` puts a button at the end
of a header ("See all") and reports `more`. Rows that come, go or move are animated
by themselves: give each a stable key.

**Days and "New".** `<separator at=${ms}/>` between rows or messages says Today,
Yesterday, the weekday within the last week, else the date, in the reader's time zone,
and changes at midnight without you. `at="2026-12-25"` is that day wherever they are.
`<separator text="New" tone="accent"/>` says words instead. An app without it shows the
tile's web page: ask `supports('separator')`.

**An older app** draws the row as it was: `icon`, title, subtitle, the time in the
middle, one ⋯, grey swipes; no picking, no dragging, no strip. Nothing needs a branch
but the menu among `actions` and `separator`, above.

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

<!-- H -->

## Notifications with buttons

<!-- N -->
