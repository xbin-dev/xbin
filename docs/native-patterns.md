# Native patterns: lists, letters, files, undo

How to build the things a phone app is made of with [native.md](/docs/native.md)'s
vocabulary: an inbox's rows, a screen to write on, files, undo, a chat between
people, an agent's conversation. Every prop and event is in native.md's tables;
here is how they go
together. The xbin repository's `examples/email` has most of it in one small
tile of 200 lines, to read top to bottom: a list with swipes, Undo, filters,
search and picking, a letter with its original HTML, a letter to write;
`examples/calendar` has days and moments.

Most of it is **soft** (an app before it draws the rest); where a branch is
needed, the section says which `supports()`.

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

**A small picture in a row.** `picture=${{ src, low }}` stands where the icon
does: a square as wide as the icon's column beside one line, larger beside two
or three.

```js
html`<row title=${f.name} subtitle=${size(f)} icon=${iconOf(f)}
  picture=${f.image ? { src: `api/files/${f.id}`, low: `api/files/${f.id}?w=170` } : {}} @tap=${() => open(f)}/>`
```

- Give `low`, a small copy (170 pixels do), wherever `src` is a photograph: a row
  loads that alone, and `src` only if it is gone.
- It is grey until it is there. Keep the `icon`: it stands in the square when the
  picture can't be loaded, and an older app draws it.
- In a list where only some rows have one, give the others `picture=${{}}`: their
  icon stands in the same square, and all titles line up.
- It works in a tree (`level`) too. A person is an `avatar`, not a `picture`: round,
  with initials. Pictures one looks at, not past, are `files style="grid"`.

**Picking rows.** Bind `selecting` and `selected`, and answer both events; the rows
are named by your own keys (`key=`, else the key of their `repeat` item), as
strings. A `selecting` you bind also starts when two fingers are drawn down the rows.

```js
<list selecting=${picking} selected=${picked}
      @selecting=${(e) => { picking = e.value; picked = []; paint(); }}
      @select=${(e) => { picked = e.keys; paint(); }}>…</list>
```

While it is on, a tap picks and sends no `tap`, and no swipe or menu opens. Put what
can be done in a bottom `toolbar`, with how many are picked as a `text` among the
buttons (a title that counted them is out of sight once the rows are scrolled),
and Done in the bar. A picked row that leaves the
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

**What is on in a month.** `days` puts one to three dots under the days of a
`calendar`, and `month` says when another month is turned to: fetch its days then.

```js
<field kind="date" calendar value=${day} days=${days}
  @month=${(e) => { load(e.value); }} @change=${(e) => { day = e.value; paint(); }}/>
// days: [{ day: '2026-12-24', count: 1, tone: 'danger', label: 'A holiday' }, { day: '2026-12-28', count: 3, label: '3 events' }]
```

- `label` is what VoiceOver says after the day: name what is counted.
- Give `days` an empty list while they load: the month keeps room for the dots, and
  nothing moves when they come. Keep the months you have; one turned back to has
  its dots at once.
- The first month is not reported: it is the value's, or this one. A `value` you set
  in another month turns there, and is reported. A Today button must
  turn there even when today is chosen already: bind `month` as well, keep what
  `@month` says in it, and set both.

**Code and expressions.** `mono` on a `text` or `multiline` field: fixed-width type,
nothing corrected or capitalized, quotes and dashes as typed; Return keeps the
line's indentation. What a phone's keyboard hides goes over it, in a `toolbar`:

```js
const KEYS = [['Tab', '\t'], ['(', '(', ')', 'Brackets'], ['{', '{', '}', 'Braces'], ['"', '"', '"', 'Quotes']];
const put = (text, after) => { snippet = { id: String(++n), text, after }; paint(); };
html`<field label="Script" kind="multiline" mono maxLines="0" value=${script} insert=${snippet} @input=${…}>
  <toolbar>${KEYS.map(([label, text, after, spoken]) => html`<button spoken=${spoken ?? label} @tap=${() => put(text, after)}>${label}</button>`)}</toolbar>
</field>`
```

`after` goes behind the caret, so a bracket comes with its other half, and behind
what is selected, so a selection is put in brackets. With several fields, give
`insert` to the one whose key was pressed. To show code, not edit it: `code`.

**An older app** draws a `field` without what is new: its box, three to eight
lines, no bar, no suggestions. Two things need a branch. A `toolbar` inside a
field: ask `native.supports('field', 3)`. A `tokenfield`: ask
`native.supports('tokenfield')` and give the older app a `field` with the
addresses and commas between them.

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
The app puts the search field into that toolbar while it holds buttons only; with
a `text` in it, or on a screen that sets `searchTokens` (an empty list too), the
field stands under the title.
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

On an iPad the system has a keyboard focus of its own: Tab and the arrows move it
from control to control, Space and Return press what has it. By themselves these
keys may go there instead of to your button, so use them only for what is on
screen to tap too, and give what matters a letter or a key with `cmd`: those
always arrive.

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
screen, or under a line of `chips` there (its days), it takes the rest of it and
each page scrolls by itself, a `list` as a list of the screen's own; elsewhere it is
as tall as the page in front, or its `height`. What scrolls sideways inside a
page — a wide table, code, a map — keeps its swipes: there a swipe never turns
the page. A row's own swipes are the exception: give the buttons of its
`actions` `place="menu"` on a page, where a swipe turns the page.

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

### A bar of tabs

A tile with a few places of equal weight is a bar of tabs, as its whole view: a
`nav` in each `tab`, whose pushes cover the bar.

```js
const PLACES = [['chats', 'Chats', 'chat'], ['tasks', 'Tasks', 'list-checks'], ['agents', 'Agents', 'terminal']];
let tab = native.state?.tab ?? 'chats', stacks = native.state?.stacks ?? { chats: [], tasks: [], agents: [] };
const go = (place, stack) => { tab = place; stacks = { ...stacks, [place]: stack }; keep(); };
const keep = () => { native.saveState({ tab, stacks }); paint(); };

const paint = () => render(html`<tabs style="bar" selected=${tab} @change=${(e) => { tab = e.key; keep(); }}>
  ${PLACES.map(([key, title, icon]) => html`<tab key=${key} title=${title} icon=${icon} badge=${waiting[key] || nothing}>
    <nav @pop=${(e) => go(key, stacks[key].slice(0, e.depth - 1))}>
      ${root(key)}
      ${repeat(stacks[key], (id) => `${key}/${id}`, (id) => screenOf(key, id))}
    </nav></tab>`)}
</tabs>`);
```

- Hold a stack for each tab, and the tab: a restart comes back to both, and a tab
  one returns to is as it was left. A deep link sets the two at once.
- Only the tab in front is built. The app keeps what the others showed, so a list
  is where the person left it, at once, and brings it up to date as you render.
- A `list` screen has its large title, and its `search` under it as the list's
  first row: a tap opens the field over the keyboard, where the tabs were (on an
  iPad it is a button of the bar). Its
  `place="bottom"` toolbar stands above the tabs.
- On a wide screen (`native.width === 'regular'`) a list beside its detail serves
  better: render a `split` as the whole view there, not one inside a tab.

### A change to read

A diff on a phone is one file a page, in a `pager`, and in each page one `diff`
a hunk under a quiet line that says where it stands: git's own lines (`diff`,
`index`, `---`, `@@`) say what the bar says already. Long lines wrap; offer to
scroll them instead.

```js
html`<pager selected=${file.path} dots=${false} @change=${(e) => open(e.key)}>${repeat(files, (f) => f.path, (f) => html`<stack>
  ${f.hunks.map((h) => html`<text style="footnote" tone="muted" lines=${1}>${h.where}</text>
    <diff patch=${h.patch} from=${h.from} to=${h.to} style="plain" wrap/>`)}</stack>`)}</pager>`
```

An app before `diff` rev 2 draws the same patch in a card, unnumbered, scrolled
sideways.

### Banners, empty states, a countdown

A `notice` and an `empty` take buttons; a `notice` with `@dismiss` has a close
button, with `@tap` its words are one. `<time at=${until} format="timer"/>` counts
down in minutes and seconds ("4:59"), and up once it is past; the app moves it,
you render it once.

An `empty` that is all a scroll screen holds stands in its middle: what is
beside a list on an iPad while nothing is chosen (`<empty icon="mail"
title="No letter open"/>`). A bottom bar over a list's column has room for
two things there: put a third, the one that makes something new, in the
`toolbar` over it where `native.width` is `regular`.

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
A tap opens the file in the app's viewer (PDF, office files, pictures, sound,
film, text), and a swipe there goes to the next one. A file it can't show says
what it is and can be shared; one that didn't come says why and can be tried
again. A long press shares it, saves it to Files, or copies a picture.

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
  it. Pasted words stay words; with a picture beside them, each goes where it
  belongs.

**Sound and film** are a `player`. Say how long it is (`duration`, in seconds)
and a film's size (`w`, `h`) and `poster`, so nothing moves when it loads. If
your backend answers range requests (Go's `http.ServeContent` does), a long
recording starts at once; otherwise the app fetches all of it first. One player
plays at a time. It goes on when it is scrolled away and stops when the person
leaves the tile. A film at its end shows its poster (or its last picture) and a
way to play it again.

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

### Words marked as with a highlighter

`highlights` on `text`, `markdown` and `message` marks parts of the words: what
a search found, a passage a check noted. It takes the words themselves, so
there is nothing to count and no canvas to draw:

```js
html`<text highlights=${[{ text: query }]}>${mail.body}</text>
  <markdown source=${report} @highlight=${(e) => open(notes[e.id])}
    highlights=${notes.map((n) => ({ text: n.quote, tone: n.tone, id: n.id, label: n.why }))}/>`;
```

- The words are found as they are read: capitals, blanks and line ends don't
  count, and in markdown a quote matches across **bold**, a link and the next
  paragraph. `exact` makes capitals count, `nth` takes one place of several. An
  empty `text` marks nothing, so a search field's value goes in as it is.
- In plain text a stretch does too: `{ start, end }`, counted as `slice` does.
  Markdown is not drawn as it is written: give it the words.
- Without a `tone` it is yellow. Where two overlap, the later is on top: put the
  search after the notes.
- With an `id` and a `@highlight` listener the words are underlined and answer a
  tap. Say what the mark means in `label`: a colour alone says it to nobody
  who listens.
- An older app draws the words without marks (soft).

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

## An agent's conversation

A turn is the person's words, one line for the work, the answer. What waits for
the person stands where the thumb is, not where the transcript has scrolled to,
and one box holds all there is to write with.

```js
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';

const docks = native.supports('dock');

const ask = (a) => html`<approval key=${a.id} title=${a.title} icon="terminal" code=${a.command} text=${a.why ?? nothing}
  options=${[{ id: 'yes', label: 'Approve', kind: 'allow_once' }, { id: 'no', label: 'Deny', kind: 'reject_once' }]}
  @choose=${(e) => answer(a, e.id, e.feedback)}/>`;

const paint = () => render(html`<screen title=${title} subtitle=${state} style="scroll">
  <transcript follow>${repeat(turns, (t) => t.id, turn)}${waits && !docks ? ask(waits) : nothing}</transcript>
  ${waits && docks ? html`<dock tone="warn">${ask(waits)}</dock>` : nothing}
  <composer style="box" dictate ?busy=${working} value=${draft} placeholder="Follow up" upload=${{ path: 'upload?name={name}' }}
            context=${about} attachments=${files} @input=${(e) => { draft = e.value; paint(); }}
            @send=${(e) => (working ? queue(e.value) : send(e.value))} @stop=${stop}>
    <toolbar>
      <picker label="Model" value=${model} options=${models} @change=${(e) => { model = e.value; paint(); }}/>
      <button gauge=${{ value: used / size }} @tap=${openContext}>Context</button>
    </toolbar>
    ${queued.map((q) => html`<button icon="clock" @tap=${() => unqueue(q)}>${q.text}</button>`)}
  </composer>
</screen>`);
```

### The work behind an answer

```js
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';

const open = new Set(); // what the person unfolded, by its id: it stays as they left it
const fold = (id) => (e) => { if (e.open) open.add(id); else open.delete(id); paint(); };

const tool = (s) => html`
  <toolcard style="line" icon=${s.icon} title=${s.title} detail=${s.took ?? nothing} state=${s.state}
            live=${s.agent && s.state === 'running' ? 'agent' : nothing} open=${open.has(s.id)} @toggle=${fold(s.id)}
            @open=${s.agent ? () => visit(s.agent) : nothing}>
    ${s.output ? html`<code wrap>${s.output}</code>` : nothing}
    ${s.steps ? work(s) : nothing}
  </toolcard>`;

const work = (t) => html`
  <steps title=${t.live ? t.now : `Worked for ${t.took}`} detail=${`${t.steps.length} steps`}
         live=${t.live ? 'work' : nothing} at=${t.live ? t.began : nothing} tone=${t.failed ? 'danger' : nothing}
         open=${open.has(`${t.id}/work`)} @toggle=${fold(`${t.id}/work`)}>
    ${repeat(t.steps, (s) => s.id, (s) => (s.thought ? html`<thinking text=${s.thought} seconds=${s.seconds}/>` : tool(s)))}
  </steps>`;
```

- **While it goes on**: `live`, `title` in the present ("Reading 4 files"), and
  `at`, when it began: the app counts the time. Change the title as often as
  you like, the line stays where it is. The newest step shows under it, or as
  many as `peek` says (0 to 3); you render all of them.
- **Afterwards**: leave out `live` and `at`, and say how long and how many. It is a
  quiet line then. `tone="danger"` where a step failed for good, `warn` where the
  person stopped it: a glyph says so on the folded line.
- **Opened** it is a line for each step, in the transcript itself: sixty of them
  scroll as sixty messages do, and what was tapped stays under the finger. Hold
  `open` yourself, as above, so a new step doesn't fold it.
- **A step** is a `toolcard style="line"`: what was done in words, `detail` how
  long it took or how much came back, `state` a glyph where it runs or failed. A
  title that names a file is cut in its middle, so its end can be read. `chips`
  show once it is open. `thinking` is a line among them; a `message` is a remark
  said on the way. Text that answers the person belongs outside, after the
  `steps`.
- **A sub-agent** is a line with `live="agent"`, its own `steps` inside, and
  `@open` to go to it. Three levels still leave the words their room.
- What belongs in the fold is yours to decide, once for each step: one that
  moves in or out of it later moves the page under the reader.

An app without them: ask `native.supports('steps')` and show the cards as you
did. `style` and `detail` alone are soft: an older app draws the framed card.

### The line under an answer

```js
html`<message role="assistant" markdown text=${t.answer} meta=${t.took}>
  <actions menu="foot">
    <button icon="copy" copy=${t.answer}>Copy</button>
    <button icon="share" @tap=${() => native.share({ text: t.answer })}>Share</button>
    <button icon="quote" @tap=${() => quote(t)}>Quote</button>
    <button icon="question" place="menu" @tap=${() => why(t)}>Why this answer</button>
  </actions>
</message>`
```

`meta` is a quiet word under the message, then come the first buttons of its
`actions` as glyphs, four at most, each with an `icon`; a copy says "Copied" where
it was tapped. A long press opens all of them, with Select text;
`place="menu"` keeps one for there. Give `foot` to the last answer of a turn alone
and `menu="press"` to the other messages. An older app shows the ⋯.

### Back to the end

A `follow` transcript has a round button over its end as soon as the reader is
well away from it, with how many messages came since. A tile that holds a window
of its rows, not all of them, gives its own: `latest`, while there is more below,
and on `@latest` load the end and send the transcript there.

```js
html`<transcript follow scrollTo=${jump || nothing} latest=${away ? { count: came } : nothing}
    @scrolled=${(e) => { away = !e.atBottom; if (e.atBottom) came = 0; paint(); }}
    @latest=${async () => { await loadEnd(); jump = `end#${++n}`; came = 0; paint(); }}>${rows}</transcript>`
```

### Conversations that work, wait or are new

`row` `live` is the same mark as a line's, in the margin before the row, where the
unread dot is otherwise: `work` something works on it, `agent` a coding agent
does, `needs` it waits for the person. Say it in words too, on the second line,
and what was said last on the third.

```js
html`<row title=${c.title} unread=${c.unread} live=${c.waits ? 'needs' : c.works ? 'work' : nothing}
    subtitle=${c.waits ? 'Needs your approval' : c.works ? `Working: ${c.now}` : c.last} text=${c.waits || c.works ? c.last : nothing}
    detailAt=${c.at} detailPlace="title" titleLines=${1} subtitleLines=${1} textLines=${1} @tap=${() => open(c)}/>`
```

### The box

`composer style="box"` floats over the transcript's end; the rows run on under
it and end above it.

- While nobody writes and the draft is empty it is **one line**: +, your
  placeholder, the `toolbar`'s items, the mic or Send. Keep the placeholder to a
  word or two, or the items get a row of their own. The caret in the box, or a
  draft, gives the text its lines (six, then it scrolls) and the items the row
  under them.
- Put in the `toolbar` what the next message goes to and people do change: the
  model by its short name, the effort, a mode. What they look at once a day
  belongs behind the title.
- `context`, `attachments`, the `hint` and child buttons (what is queued) stand
  in the box over the words; `replies` and the commands of `slash` over the box.
- While `busy`, Stop stands before Send, and **Send still sends**: queue what
  comes, or pass it to the turn that runs. A bar's Send becomes Stop.
- An older app draws the bar: `style` and `dictate` are soft.

### The mic

`dictate` puts a mic where Send is while the draft is empty. The person taps it,
the words come in the box as they are said, ✓ puts them into the draft, ✕ drops
them. Your view has nothing to do: it hears one `input`, as if they had been
typed, and hears nothing of what was cancelled. Speech becomes text on the
device; where it can't, or the person refused the permission, Send is there
instead. The mic goes off when your screen leaves, and the words with it. When the
person leaves the app, or taps another tile's, it goes off as well and the words
wait in the box.

### The dock

A `dock` is a child of the `screen`, before its `composer`; without one it stands
at the screen's foot, in a tab above the tabs, in a sheet, in a split's column.

- It is for what **waits for the person**: an `approval`, a `question`, a sign-in,
  "Stopped before the end" with its button. One thing at a time, the newest; say
  in the screen's subtitle or a `text` over it how many more there are. Take the
  dock away when nothing waits.
- `tone="warn"` rules its top edge and has VoiceOver say "Waits for you" with the
  title as it goes there.
- It is as tall as what it holds, up to half of the screen, less while the
  keyboard is up; past that it scrolls. An approval or a question that is the
  last thing in it keeps its buttons at the dock's foot: put what else there is
  before it.
- What stands in it has no frame of its own: no `card` around an `approval`.
- It isn't soft: ask `supports('dock')`, and put its children at the transcript's
  end without it.

### An approval

What it asks, what would run, the answers. `icon` says what kind of thing it is
(`terminal`, `pencil`, `globe`), `title` what happens in the words of the person
("Run a command"), `code` exactly what would run or be written — all of it: eight
lines show, and "Show all 23 lines" the rest. `text` is why, `note` where.

The likely answer is filled: the first of `options` that allows and isn't an
"always". Side by side it stands at the end, under the thumb, with the refusal
before it; answers too long for that are rows, in your order. With `feedback` a
word of why comes with either answer. An older app draws the card without `icon`
and `code`: say in `text` what it can't show, or leave the asking to your page
where that matters (`supports('approval', 2)`).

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

A notification can be answered where it stands: from the lock screen, in the
app's inbox and in the web's. The buttons go with the notification, from your
backend; the view has no part in it, and needn't be open.

```go
xbin.NotifyUserWith(ctx, xbin.UserNotification{User: owner, Title: m.From + ": " + m.Subject, Body: m.Preview,
	Link: "#m=" + m.ID, CollapseID: "m-" + m.ID, Group: "inbox", Actions: []xbin.NotificationAction{
		{ID: "archive", Label: "Archive", Icon: "archive", Path: "/messages/" + m.ID + "/archive"},
		{ID: "reply", Label: "Reply…", Icon: "reply", Path: "/messages/" + m.ID + "/reply",
			Input: &xbin.NotificationInput{Placeholder: "Your reply", Button: "Send"}},
		{ID: "snooze", Label: "Tomorrow", Icon: "clock", Path: "/messages/" + m.ID + "/snooze", Body: map[string]string{"until": "tomorrow"}},
	}})
```

The same three as a row's own actions, over the same routes: write the handler
once.

- A press is a request to your own API as the person who pressed it, as a tap
  in your view is; a reply's words are the body's `text`. Answer when the work
  is done: the phone waits up to 20 s, and says so when you answered an error.
- A 2xx takes the notification back on every device. Don't notify about what
  the person just did there.
- Put the likeliest first: a banner shows few until it is held.
  `Destructive` and a reply ask for the phone to be unlocked; `Unlock` does
  for whatever else isn't a passer-by's to press.
- An approval belongs on a button only where the notification says all of
  what is approved: a short command, a named call with everything it is given.
  Where it doesn't, leave the button out: a tap opens the tile.
- Name what the button answers in its body, and answer 409 when that is
  settled: the person reads "already decided, or has changed since".
- An act that needs a choice or a look (a date to pick, a person to forward to)
  is an action with `Open`: "#m=42&forward".
- Say it is done yourself (`xbin.NotifyDone`, with the `CollapseID`) when the
  same thing is done in your view: until then it stands on their phone and on
  the web. `xbin.NotifyWaiting`'s things take the same buttons, and end by
  themselves once they are off the list.
- A `Picture` and the `Person` it shows make a mail or a chat message look like
  one: the sender's face, with your tile's icon on its corner.

An older app shows the notification without the buttons, and so does a push
whose text left no room for them: every button must be in your view too. The
wire and the limits: [protocol/notifications.md](/docs/protocol/notifications.md)
§Buttons; the fields: [sdk.md](/docs/sdk.md) §Notifying a person.
