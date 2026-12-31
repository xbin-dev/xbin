# Native fixtures — the contract every renderer is tested against

Each directory here is a small, realistic tile UI written against
`/vendor/xb-native.js`, a scripted `xbin` for it to talk to, and the tree it
renders once the script has played. The runtime tests produce that tree from
the tile code; the renderers (the SwiftUI app, the Lit reference renderer)
draw it — light and dark, default and large Dynamic Type — for snapshots and
the web-vs-iOS contact sheet (plans/native.md §17, native/AGENTS.md).

```
native/fixtures/<name>/
  native.js       the tile code under test (it may import sibling modules)
  data.json       the scripted xbin: responses, streams, interface values, pinned clock/zone/locale, interactions
  expected.json   the rendered tree {"v":1,"root":…} after the interactions — the contract
```

## Running them

```sh
make native-check                               # xb-native's tests + every fixture (part of make check)
node native/tools/fixture.mjs                   # --check every fixture (the default)
node native/tools/fixture.mjs --check controls  # just one (or a few)
node native/tools/fixture.mjs --update controls # write expected.json, printing what changed
node native/tools/fixture.mjs --print controls  # the tree it renders now
node native/tools/fixture.mjs --messages controls  # every runtime → app message (mount, patch, diag, …)
node native/tools/fixture.mjs --coverage        # which fixture exercises which part of the vocabulary
node native/tools/fixture.mjs --list            # the fixtures and their `about`
```

A fixture fails when its run reports a runtime error, a `warn`/`error`
diagnostic (unknown props, bad tokens, child-rule violations — unless its
code is in `allowDiagnostics`), a request that no route answers, or a tree
that differs from `expected.json`. Differences are printed per node key:

```
FAIL controls
    ~ r.1.0 (picker) p.value: expected "weekly", got "daily"
    + r.2.6 (notice) unexpected in r.2: {"tone":"warn","text":"…"}
```

A full check (no names) also fails when the fixtures together leave any part
of the vocabulary (`web/xb/vocab.js`) unexercised — every primitive, event,
prop, object field, enum value, tone/type/gap token per prop, icon and height
token, restricted child (`list>notice`) and markdown token shape must appear
in some `expected.json` — or when this README's index misses a fixture.

## `data.json`

| Key | What |
|---|---|
| `about` | one line: what the fixture shows (`--list`, and the index below) |
| `self` | `xbin.self` (default `apps/tile`) |
| `now` | the pinned clock: an ISO time or ms since the epoch (default `2026-09-21T14:13:20Z`). `Date`, timers and `requestAnimationFrame` run on a virtual clock that moves only when an interaction waits |
| `tz`, `locale` | the time zone and default locale for `Date` and `Intl` (default `UTC`, `en-US`); the run gets a node process of its own when they differ from the runner's |
| `iface` | `{slot: value}` — what `xbin.iface(slot)` returns |
| `routes` | `xbin.fetch` answers: `{"METHOD /path?query" \| "METHOD /path" \| "/path": response \| [response, …]}` — the most specific key wins; an array answers successive calls in turn, the last one repeating |
| `calls` | how `xbin.native`'s calls resolve: `{"copy": true, "choose": "tomorrow", …}` — default `null`, a `toast` `"gone"`, a `preview` `true`, an `addEvent` `"cancelled"`. The app's own check comes first (`xb/calls.js`); `"toast": "action"` runs its undo, as its button does; `false`: nothing answers (`resolve` interactions do) |
| `expectCalls` | what the tile's code must have asked the app for (D421, tree.md §5): `[{what, args?}]`, each matched in order against the calls the app got, `args` by the keys given |
| `dialog` | what `xbin.dialog()` resolves to |
| `caps` | the app's caps (default: the full vocabulary) — to test an older app |
| `expectUnsupported` | with an older app's `caps`: the `unsupported` messages the run must report, exactly (the app then shows the web page, tree.md §8) — without it any runtime error fails the run |
| `hash` | the fragment the runtime document is loaded with — a deep link (`#t=t-2`) the tile reads from `location.hash` as it starts |
| `state` | the blob the app kept (`xbin.native.state`, default `null`) |
| `widget` | `"small"` / `"wide"`: the fixture is the tile's **widget** tree (native/spec/tree.md §13), rendered by an app that shows widgets at that size class — `expected.json` holds the widget tree, which renderers draw as a card of that size |
| `card` | `"<span>x<rows>"` (rows 1–8 or `auto`): the fixture is the tile's **card** on a mobile screen (D350, native/spec/tree.md §15), rendered by an app that shows the kit's cards (caps `widget` and `cards`, the box `xb/kit-format.js` `cardBox` gives a 390-point phone) — `expected.json` holds the card's tree, which renderers draw as that card's body (grown by whole rows at large text sizes) |
| `textScale` | with `card`: the reader's text size, 1 at the default (D350's second round) — the box the tile is told carries it and the box the card grows to (`textScale`, `grownRows`, `grownHeight`), as the app tells a card at a large text size; renderers draw the tree at each text size of their sheet, as for any fixture |
| `store` | `true` or a seed `{key: value}`: the app keeps `xbin.native.store` (caps `store`), answered from memory — the run's final store is kept in the result |
| `expectActions` | what the app must have run for the interactions (D350, tree.md §14): `[{kind, ok, status?, refresh?, copy?, open?, …}]`, each matched in order against the actions the runner ran — a user's event on a node with an `action` its own handler didn't take |
| `agent` | `true`: the app shows the tile as the person's **workspace agent** (D233) — its caps list the wire feature `agent`, so `xbin.native.agent(msg)` sends its call (answered from `calls.agent`) and an `agent` interaction reaches `xbin.native.on('agent')` |
| `interactions` | the script, below |
| `allowDiagnostics` | diagnostic codes this fixture expects (e.g. `["duplicate-key"]`) |

A response is `{status?, json? | text? | sse?, headers?, delay?, error?}`:
`json` sets `content-type: application/json`; `sse` is a list of frames
`{event?, id?, data, after?}` (`data` is JSON-encoded unless it is a string)
served as `text/event-stream` — a frame with `after` arrives that many virtual
ms after the previous one, and `open: true` leaves the stream open after the
last frame (a turn still streaming); `delay` holds the whole response back
(virtual ms — a request can still be in flight when the tree is taken);
`error` makes the fetch reject.

## Interactions

Played in order after the first render settles; the run settles after each
one (no timers due at the current virtual time, no pending work), and the
final tree is taken after the last.

```json
{"after": 1000, "select": "field[label=Name]", "type": "input", "payload": {"value": "nightly"}, "note": "optional"}
```

- `after` (ms, default 0) moves the virtual clock first — timers, polls and
  stream frames due by then run. An interaction with only `after` just waits.
- Then at most one action:
  - an **event** on a node: `k` (its key) or `select` (below), `type`, and
    `payload` (default `{}`), optionally `n` (native/spec/tree.md §6). The
    node must exist and take the event — listen to it, or the event reports
    one of its controlled props — or the run fails. What the app sends is
    the vocabulary's payload: `tap` `{}`, `input`/`change`/`submit`
    `{value}`, tabs `change` `{key}`, section `toggle` `{collapsed}`,
    `toggle` `{open}`, composer `uploaded` `{name, response}`, …
  - `bus`: `[topic, data]` (or `{topic, data}`) delivered to `xbin.bus.on`
    subscribers and `xbin.events.on` listeners, e.g.
    `["res:apps/mail/bus/inbox/new", {…}]`;
  - `visibility`: `"hidden"` / `"visible"` (`document.visibilityState`);
  - `resolve`: `[callId, value]` answers an `xbin.native` call by hand;
  - `widgetSize`: `"small"` / `"wide"` — the app shows the widget at another
    size class;
  - `navigate`: `"#t=t-3"` — the app opens a deep link into the running view
    (`xbn.navigate`: `location.hash` changes and `hashchange` fires);
  - `agent`: `{"type": "xbin:agent-context", "tile": "apps/orders"}` — the
    app's chrome tells the workspace agent's view something (`xbn.agent`;
    heard only with `"agent": true`).
  - `changed`: `{"keys": ["orders"]}` — the tile's backend said its data
    changed (`tile-changed`, D349): heard by `xbin.native.on('changed')`;
  - `refresh`: `"pull"` / `"action"` — the card is to refresh
    (`xbin.native.on('refresh')`);
  - `undo`: `true` / `"Archive"` — the person shakes the phone: the newest
    undo the tile offered runs, or the one with that label (`xbn.undo`);
  - `cardBox`: `"4x3"` — the app shows the card at another box
    (`xbn.card`: `xbin.native.on('card')`); `{"card": "4x3", "textScale":
    1.353}` — at a text size too (the reader changed theirs).

  An event on a node with an `action` (D350) that its handler doesn't take
  is run as the app runs it (`xb/actions.js`): a call through the scripted
  routes to the tile's own API, `done` to a listener, `then: "refresh"`.

  An event with `"target": "widget"` is on the widget tree (its `k`/`select`
  name a widget node).

**Selectors** name a node without its key, CSS-style:
`tag[prop=value][prop*=part]`, `*` for any tag, `[k=r.0.1]` for a key,
`[@tap]` for "listens to tap", quotes for values with spaces or brackets
(`button[label="+1"]`), and a space for "inside" (`sheet[title="New event"]
field[label=Title]`). A selector must match exactly one node — none or
several fails the run, naming what it matched.

## `expected.json`

Written by `--update`, one node per line with children indented (markdown
tokens get a line per block), keys in wire order — valid JSON, and a
reviewable diff. The shape is native/spec/tree.md: `{k, t, p?, e?, c?}`,
absent ≡ empty.

**Updating a fixture is a reviewed change, never a blind regenerate:** read
the whole `expected.json` of a new fixture and every line `--update` reports
for a changed one, and fix the tile code or the data — not the expectation —
when the tree is not what a user should see.

## Adding one

1. Pick a tile a user would plausibly have (a list/detail, a form, a
   dashboard, a chat) and the part of the vocabulary it shows off.
2. `native/fixtures/<name>/native.js`: plain tile code — `html`/`render`/
   `repeat`/`nothing` from `/vendor/xb-native.js`, the backend through the
   kit's `selfApi('/path')` (`/vendor/bx-kit.js`; js-check refuses a local
   `api()` helper) or `xbin.fetch`, state in module variables, a `paint()`
   after every change. Keep logic realistic (formatting with `Intl`, derived
   counts, optimistic updates) — the fixture also tests the runtime.
3. `data.json`: the responses the tile asks for, then the interactions that
   bring it to the state worth drawing. Renderers draw only the final tree:
   the top screen of a `nav`, the selected tab, an open sheet — make that
   state show what the fixture is about, with content that fits roughly one
   phone screen.
4. `node native/tools/fixture.mjs --update <name>`, then read
   `expected.json` line by line; `--coverage` shows what it exercises.
5. Add it to the index below; `make native-check`.

Rules: content is realistic and self-consistent (names, times, counts agree
with each other); nothing depends on the machine (no `Math.random`, no real
network — every request has a route; time only through the pinned clock;
`Intl` formats whose output ICU versions disagree on — AM/PM spacing,
abbreviated month names, time-zone names — are avoided, since CI's node may
not be yours); no real secrets or personal data; a vocabulary change updates
the fixtures, `expected.json` and the renderers in one change
(native/AGENTS.md).

## Index

| Fixture | Shows |
|---|---|
| `structure-nav` | `nav`: a list root (large title, refresh, search, a toolbar `menu` with a divider) and a pushed form screen (`appear`) with an open `disclosure`, `code` and confirm buttons |
| `sections-rows` | `section` (title, badge, footer, collapsible, collapsed) and `row` in every shape: icon, subtitle, detail, badge, each tone, each `mono`, `nav`, `selected`, `disabled`, swipe `actions`, content under a row |
| `controls` | a form: all nine `field` kinds (hint, error, disabled, return-key label, typed values), `toggle`s, `picker` in segmented, menu and inline styles with icons and number values |
| `file-tree` | a conversation's files as the tree of their directories (`row` rev 4 `level`, `open`): carets, a shut directory with how many it holds, a directory's own actions |
| `settings-form` | an agent's settings page (D414): labels and values on one line (`field` `inline`), what a number or a switch means behind an info button (`tip` on a section, a field, a toggle, a picker) with its page of the docs, a refused number, a saved mark |
| `settings-form-old-app` | the same page in an app released before it (`caps`): the soft props are left out, nothing is `unsupported` |
| `buttons` | `button` in every role, with icons, disabled, busy (a request in flight), `confirm`, `copy`; a `toolbar` holding a picker, a badge, a menu and a button; row actions |
| `text` | `text` in all twelve type roles and five tones, `mono`, `selectable`, `lines`; `Intl` times in a pinned zone and locale |
| `markdown` | a runbook through `markdown`: headings 1–6, emphasis, strikethrough, code spans, links, breaks, bullet/ordered (from 3)/loose/task lists, code with and without a language, a quote, an aligned table, a rule |
| `media` | `image` (tile-relative and `data:`, fill and fit, heights, a box of its own shape from `w` and `h`, a small copy standing in (`low`), preview, tap to switch) and `icon` in every tone |
| `icons` | every icon name of the vocabulary, grouped and captioned |
| `charts` | `chart`: line over time (percent) and numbers, area (bytes), bar (categories), sparklines in rows; every height; the source from `xbin.iface` |
| `notices-empty-progress` | `notice` in every tone, `progress` with a value and indeterminate, `badge` in every tone (one pulsing), a `list` mixing progress, notice, rows and a section with load-more, `empty` states |
| `chat-transcript` | an agent turn mid-stream: `message` roles (sender, time, files, actions, queued, streaming markdown over an open event stream), `thinking` (done and live), `step` in every tone, `activity`, a date divider, an image and markdown in the `transcript`, the `composer` (attachment, slash commands, chips) |
| `chat-people` | a chat between people (`message` rev 4): an `avatar` once per sender's messages in a row (a picture, initials, every tone), a day and "New" as `separator`s and `files`, a `player` and `edits` among the messages, what one answers (`quote`), `reactions`, every `status` with Try again, a tap on a file (`file`), `actions menu="press"` with a submenu and a divider, `emojis`, `reply` putting the caret in the `composer` (`focus`) |
| `chat-people-old-app` | the same kind of chat in an app from before `message` rev 4 (`caps`): what it lacks is left out, nothing is `unsupported`, a day is a `text`, Reply a button of the ⋯ |
| `composer-controls` | a chat whose composer holds its own controls (`composer` rev 3, a `toolbar` in it: pickers, a menu, a button), the context as a ring (`button` `gauge`) and as a bar; rings in every tone |
| `steps-live` | an agent at work: `steps` folded and quiet with a failed step's mark, `message` `meta` and `actions menu="foot"` under the answer, `steps` live with the time counted from `at` and its two newest children (`peek`), `transcript` `latest` with a count |
| `steps-open` | the work behind an answer, opened: `thinking`, `toolcard` `style="line"` in every state with `detail`, one open with its `chips`, a sub-agent's own `steps` inside (three levels), a remark, `step`, `muted`, a stopped turn and one that waits |
| `diff-pages` | a change to read (`diff` rev 2): a file a page of a `pager`, a hunk its own `diff` `style="plain"` numbered `from` and `to`, long lines wrapped (`wrap`); the last file's in its `card` |
| `steps-kinds` | everything `steps` may hold, opened: a remark, markdown, text, a notice, a picture, `files` alone and in a tool's line, a card, a framed `toolcard`, `steps` within it; every tone; three newest steps under a live line |
| `transcript-line` | a line of a transcript's own: a `stack` with quiet words and a small plain button after them, alone and among a turn's steps |
| `steps-old-app` | the same kind of conversation in an app from before `steps` (`caps`): its framed cards, the soft props left out, nothing `unsupported` |
| `rows-live` | an agent's conversations: `row` `live` in the margin in place of the unread dot (`work`, `agent`, `needs`), with a picture, an icon and neither |
| `rows-pictures` | `row` `picture`: files and products with a small picture where an icon stands, in rows of one, two and three lines and in a tree: there, on its way, gone, `{}` |
| `chat-tools` | `plan`, `toolcard` in every state with chips and each body (code, text, streaming markdown, notice, image, diff, a subagent's nested `transcript`), `diff` with a patch, a settled and a pending `approval`, a settled `question` and a pending one inside a subagent, a progress line, the composer disabled |
| `escape-hatches` | `terminal` on the tile's pty and `canvas` (a tile page, and static no-script html) inside a native screen |
| `sheet-open` | a `fragment` root: a `nav` plus two `sheet`s and a drawer — one open (`edge` bottom, medium and large detents, its own toolbar, a validating field), one closed, and a closed `edge="leading"` drawer |
| `drawer` | a `sheet edge="leading"` drawer open over a chat (a `fragment` of the chat screen and the drawer): a searchable conversation list by day, badges, the selected row, row `actions` folded behind ⋯ |
| `rows-index` | a long list by letter: the strip of the sections' `index` along the edge, headers that stay, a header's own button |
| `rows-layout` | every part of a row in every tone (avatar, unread, badge, marks, labels, the time in the middle or on the title's line, one to four lines of text, line breaks kept), separators with a day or a word, buttons in a colour |
| `rows-mail` | an inbox: a plain list on a list screen, rows with a person, coloured swipes, a snooze menu, a menu by long press |
| `rows-select` | picking rows (circles, the tile's own keys) and dragging them to another place, in a compact list |
| `separators-chat` | a chat's days between its messages, and where the new ones begin |
| `folded-actions` | a review's threads beside the open thread (`split`): every row and message carries several actions (a confirmed delete, a native copy), folded behind a ⋯ instead of a line of buttons |
| `message-files` | `message` `files`: image thumbnails from tile-relative sources (one with its size, `w` and `h`) and a `data:` image (tap for Quick Look), documents and a source-less image as chips |
| `files` | an insurance claim (D419): `files` as a list (kinds, sizes, one on its way, one that failed, `remove`), a `grid` from small copies (`open` answered by the tile) and `chips`; `button` `attach` with every source, with `scan` and one file at a time, with pictures alone (`uploaded`) |
| `sound-film-map` | a walking tour's stop (D419): `player` with sound (titled with a length, and neither) and film (its poster in a box of its own shape), `ended`; `map` standing still and `interactive`, markers in every tone, a `tap` |
| `chat-media` | a conversation with `files` and a `player` between its messages (`transcript` rev 4), and a picture pasted into the `composer` reported as `uploaded` |
| `ime-field` | a Japanese address form typed with an input method: committed text only, a full-width postal code normalized by the tile (a set back), an address filled from a lookup |
| `field-gallery` | `field` rev 3 besides a letter (D419): `datetime` with bounds and not set, `calendar`, `color`, `tel`, `code`; `suggestions` with an icon, a picture and neither, `focus` with `caret` all; `autofill`, `capitalize`, `correct`, `clear`; `minLines`, `maxLines`, `max` with its count |
| `field-days` | `field` rev 4 `days` and `month`: a month with dots under the days that have something on, two kinds on one day, the next month's fetched when it is turned to |
| `field-code` | `field` rev 4 `mono`: a condition on one line and a script over several, Tab and brackets over the keyboard (`insert` with `after`) |
| `mail-compose` | a reply (D419): `tokenfield`s with pictures, a long address and one that is none, `Subject` right after its label (`align="start"`, `plain`), a page that grows (`maxLines` 0) with `format="markdown"`, the caret above the quoted letter (`focus`, `caret="start"`), a `toolbar` over the keyboard, a template put in (`insert`) |
| `mail-compose-old-app` | the same letter in an app released before it: addresses with commas, a box to write in, nothing `unsupported` |
| `mail-recipients` | `tokenfield` (D419): tokens in every tone, with a picture, initials or an icon; `suggestions` while typing; a paste as one `add` each; phone numbers, labels, a disabled one; `contacts`, `error`, `hint` |
| `tabs` | segmented `tabs` with icons and badges; only the selected tab is materialized |
| `tabs-bar` | a tab bar (`tabs style="bar"`) at the root, a `nav` per tab, the last tab restored from `xbin.native.state` |
| `split` | `split prefer="auto"`: a plain lazy `list` (selected row, load more, a bus-delivered mail) beside the message detail |
| `split-collapse` | `split` rev 2: opened from a deep link (`hash`), Back (`close`) and `xbn.navigate` to another ticket, `columns`; the conversation's `anchor`, `scrollTo` and `edge` with a "1 new" button |
| `search-toolbars` | `screen` rev 2: search `scopes`, `suggestions`, `submit`; toolbars `place`d leading (a menu with a submenu), trailing and bottom; `refreshing` held through a reload; leading and trailing `full` swipe `actions`; a list `anchor`, `scrollTo`, `edge` |
| `sheet-stack` | `sheet` rev 2: a full-screen sheet (`detents="full"`) with a second sheet stacked over it |
| `search-tokens` | `screen` rev 4 (D419): `searchPlaceholder`, `searchTokens` (one deleted), `searchFocus`; a `picker style="chips"` as the list's filters; words and a filled button in a bottom `toolbar`; a `notice` with buttons, a tap and a close button |
| `search-tokens-plain` | a scroll screen of a line of chips (several chosen) and one plain `list`: the lazy list, the filters its first line |
| `picker-styles` | `picker` rev 4: `sheet` (sections, a line under an option, tones, a search over thirteen), several at once in a sheet, as chips and inline (`multiple`, `values`, `select`), `wheel` |
| `menu-choices` | `menu` rev 3: `tap` with the menu behind a long press, `style`, `role`, `disabled`, a `picker` and a `toggle` among its items; `time format="timer"` |
| `pager-cards` | `pager`: `cards` with the next at the edge, pictures in a `height`, `dots` on and off; a `stack` that scrolls sideways |
| `pager-letters` | a `pager` alone in a scroll screen: 24 letters, one with a wide table, each scrolling itself; `button` `shortcut` |
| `sheet-hold-fit` | `sheet` rev 3: `detents="fit"`, `hold` and `attempt`; an `empty` with buttons |
| `doc-reader` | `split` rev 3 and `canvas` rev 2 (D208): a report beside its conversation (`halves`, the report pushed on a phone), filling its screen (`fill`), − / + in a bottom toolbar setting its `zoom`, a tapped link (`link`) sharing the file it names |
| `words-selected` | words to tap and select (D419): `text` and `message` `links`, `markdown` `selectable`, the tile's own items over a selection (`selectionMenu`) — a quote and a task made of them |
| `highlights` | `highlights` (D433): a search and noted passages marked in `text` with links, `markdown` (across bold and paragraphs, in a list, a table, code) and `message`; every tone, `exact`, `nth`, `start`, a tap that says why |
| `mail-letter` | an original HTML letter among native rows (`canvas` rev 3): `fit`, a table of 600 scaled down to the screen, `images` from the web once the person said so, words quoted from it; a letter with `min-height:100vh` |
| `mail-edits` | a draft and its suggested rewrite word by word (`edits`) in an assistant's conversation: one change accepted, one rejected, the third in focus; one `disabled` while it is saved |
| `old-app` | an app at rev 1 (`caps`) and a tile written for rev 2: each rev-2 prop, event and nested menu is reported `unsupported` (`expectUnsupported`), so the app shows the web page |
| `workspace-agent` | a person's workspace agent mid-request (D233): `connection`, a numbered `plan` rev 2 with a tag a step, `card` in every tone with each child (the editable brief, a refusal, a redirect, a "can't", a report, a failure), `request` (all four kinds) and `session` by id — drawn by the app, never from the tile —, `question` rev 2 (a settled form; choice rows with "Something else" over two pages), `composer` rev 2 (`context`, `replies`, `hint`); the tile's own scope sheet opened from the line, a chip and the model, then dismissed |
| `workspace-agent-empty` | a new workspace agent session with no connection (D233): `transcript` rev 3's `empty` slot (heading, sentence, two lists, starters — one tapped fills the composer: `suggestion`), a private, disabled `connection`, context chips in the other tones, the draft kept |
| `workspace-agent-starting` | the workspace agent's native view while its backend starts (D319, D324): its own screen, the status in a `card` under the live mark (`live` work) — past 20 s, that it takes longer and why — and a message box typed into at once |
| `workspace-agent-summarised` | a workspace agent the morning after an idle compaction (D322, D324): the summarised turns kept and `muted` (`message` each way, `thinking`, `toolcard`, a decided `card`), the compaction's line with the summary folded under it (opened), the newest turn in full, the live marks (`live` work, agent, needs on `card` and `toolcard`), xbin's slash commands in the composer's palette |
| `workspace-agent-tile-agents` | the bar's control for a session's tile agents (D313, D324): what waits first, then what works, and the sheet it opens — a `card` a tile agent with its live mark (`live` needs, agent), its words, Answer or Open, Show in conversation |
| `old-app-agent` | an app released before D233 (`caps`) and the workspace agent's view written without `supports()`: the four new nodes, `transcript` rev 3, `question`, `plan` and `composer` rev 2 are each reported `unsupported` (`expectUnsupported`), so that app shows the web page |
| `split-single` | `split prefer="single"`: a sectioned list and the opened contact |
| `stack-layout` | `stack` vertical and horizontal, every gap, start/center/end, wrap; `spacer`, `divider` |
| `agent-box` | a conversation whose `composer` is one box (rev 5: `style="box"`, `dictate`), idle: one line over the transcript's end, its controls beside the words, the mic where Send is; words said and accepted arrive as an `input` |
| `agent-box-writing` | the box full: context chips, files (one on its way), a queued message, quick replies over it, a draft of several lines, Stop beside Send while a turn runs |
| `agent-dock` | a `dock` over the box: an `approval` (rev 2) that waits, its `icon` and what would run as `code`, longer than eight lines; the script denies the first with a word |
| `agent-dock-kinds` | a `dock` at the foot of a list screen without a composer, one of everything it may hold, past half of the screen |
| `agent-dock-places` | a `dock` in a tab over a composer that is a bar, in a split's second column over a box, in a sheet's screen; the tones ok, danger, muted |
| `approval-looks` | approvals in a transcript: rev 2 settled, with long answers and feedback, and one without the new props, drawn as before; a dock over a composer that is a bar |
| `calls` | what the app does when a tile's code asks (D420–D422): a letter archived with a toast whose Undo a shake runs too, a choice, files in the app's viewer, contacts, a scanned code, a calendar entry (`calls`, `expectCalls`, `undo`); `link` actions to Mail, the phone and Messages |
| `tile-counter-go` | the shipped `examples/counter-go/native.js`, the first native view a builder reads: the count and its goal, who counted last, +1 in the bottom bar, Reset with Undo in its toast, a form in a closed sheet |
| `tile-calendar` | the shipped `examples/calendar/native.js`: the month (`field` `calendar`), the day's events and what else is ahead; one deleted by its swipe and brought back by Undo |
| `tile-calendar-week` | its week: a section a day, Add in each header (`section` `more`) |
| `tile-calendar-day` | a day there: a `pager` of days under chips with a count, what is free as rows that take something new |
| `tile-calendar-new` | a new event there: a form in a sheet that holds, likely starts as chips, `datetime`, one Add in the bar |
| `tile-chat` | the shipped `builtin-tiles/chat/native.js`: one question answered with a tool: the model calls an MCP server's search, reads the result, thinks and streams its answer: the work one line of steps, the answer under it with its glyphs, one box to write in |
| `tile-chat-card` | the shipped `builtin-tiles/chat/card.js` at 4 × 4: New chat, and the last ones to go back to |
| `tile-chat-failed` | the same tile, a kept chat: an answer with its line of glyphs, a call that failed, the model over its limit with Try again |
| `tile-chat-list` | the same tile, a step back: the chats the phone keeps, the last thing said on each |
| `tile-egress-approver` | the shipped `builtin-tiles/egress-approver/native.js`: what asks for the internet first, each with Allow, For an hour and Block; one allowed at once and taken back by Undo; the rules after it |
| `tile-egress-approver-card` | the shipped `builtin-tiles/egress-approver/card.js` at 4 × 4: what asks, answered on the card (the app's own call, then a refresh) |
| `tile-egress-approver-one` | the same tile, one destination: how often it asked, what for, whose it is (RDAP), Block and Allow in the bottom bar |
| `tile-egress-approver-view-only` | the same tile for somebody who may open it and not edit it: what asks and the rules, no way to answer |
| `tile-llm-gw` | the shipped `builtin-tiles/llm-gw/native.js`: today's cost, requests and tokens, a bar for each of 14 days, the providers with how they are, what failed, the model each job gets, who uses it |
| `tile-llm-gw-card` | the shipped `builtin-tiles/llm-gw/card.js` at 4 × 4: today's figures, the week as a line, what is wrong |
| `tile-llm-gw-models` | the same tile's models: aliases first, then by provider, what each is used for, one that has no key |
| `tile-prometheus-viewer` | the shipped `builtin-tiles/prometheus-viewer/native.js` after nine scrapes: what is down first, the kept graphs side by side in a pager, every metric with its figure: a rate, a histogram's average, the highest of several |
| `tile-prometheus-viewer-card` | the shipped `builtin-tiles/prometheus-viewer/card.js` at 4 × 4: the kept metrics with a line each, and what is down |
| `tile-prometheus-viewer-metric` | the same tile, one metric: its graph large, per second or in total, each series with its rate and its total |
| `tile-s3-archiver` | the shipped `builtin-tiles/s3-archiver/native.js`: how much is kept, what failed in a few words, each tile with its newest backup and one that is late |
| `tile-s3-archiver-card` | the shipped `builtin-tiles/s3-archiver/card.js` at 4 × 4: what failed or is late, the last backup, sizes |
| `tile-s3-archiver-settings` | the same tile's settings: the bucket and its key, Save disabled until something changed, a test that says its network isn't connected and the command for it |
| `tile-s3-archiver-tile` | the same tile, one that fails: why, in the storage's words; how often its backups came; its versions with their sizes |
| `tile-sandbox-terminal` | the shipped `builtin-tiles/sandbox-terminal/native.js`: a sandbox: New terminal, the ones open in it, its ssh command, what is known of it |
| `tile-sandbox-terminal-card` | the shipped `builtin-tiles/sandbox-terminal/card.js` at 4 × 5: how many run, each one's state, one tap from its terminals |
| `tile-sandbox-terminal-keys` | the same tile's SSH keys as a manager of it sees them: theirs, who is connected, the address people use, the host keys |
| `tile-sandbox-terminal-screen` | the same tile, a terminal with the whole screen: the tile's own page in an island (canvas fill), End in the bar |
| `tile-traefik` | the shipped `builtin-tiles/traefik/native.js`: the public sites, what fails first and why in a few words, then by when their certificates end |
| `tile-traefik-card` | the shipped `builtin-tiles/traefik/card.js` at 4 × 4: how many sites aren't right, and which |
| `tile-traefik-site` | the same tile, a site without a certificate: the reason in words, what Let's Encrypt said, whose tile it is |
| `tile-webhooks` | the shipped `builtin-tiles/webhooks/native.js`: endpoints, then deliveries as an inbox: what came, its state as a mark and a word where it failed, days between them, refused calls counted on one line |
| `tile-webhooks-card` | the shipped `builtin-tiles/webhooks/card.js` at 4 × 5: how many came today and failed, then the last ones by when, each opening its delivery |
| `tile-webhooks-delivery` | the same tile, a delivery: what became of it, where from, its headers folded, its body as code, Send again; then sent again (a call, a toast) |
| `tile-webhooks-not-kept` | the same tile as it comes: nothing a sender sends is written down; a delivery says so, with the one button that has it kept from now on (a call, a toast) |
| `tile-webhooks-old-app` | the same tile in an app from before the lists of D419 (caps): the view it always drew (native/before.js), nothing unsupported |
| `tile-webhooks-secret` | the same tile: an endpoint made (the name checked, Create in the sheet's bar), its address with the token shown this once in a sheet that holds until it is copied |
| `tile-devbox` | a frozen copy of the retired devbox tile's `native.js` (§18.6): `tabs` with a lazily materialized keys tab, the toolbar's Add sheet, swipe actions with confirm, pull to refresh |
| `widget-counter` | a **widget** (`"widget": "small"`): the shipped counter's card (its `card.js`) in an app before the control kit (`caps`) — the card it always had: the count and a `+1` tapped on the card itself |
| `widget-wide` | a **widget** (`"widget": "wide"`): a deploy pipeline's card using every widget primitive — row, progress, icon, text, badge, a spark `chart` shown only when wide, a button — after Promote from the card |
| `card-stepper` | a thermostat's **card** (`"card": "2x2"`, D350): painted from the kept copy in the per-tile store (`store`, `cachedApi`, a 304), `ready()`; a stepper whose change is a declarative call the app sends to the tile's own API, then a refresh |
| `card-ops` | a service's health card, full width and rows `auto`: `stat`s in a `grid` (trends, delta tones, `open` and `web` actions), `meter` bar and ring, the on-call `avatar` and `time`, `kv` facts with actions (copy, a confirmed DELETE), `button` `style`s and `size` s — Restart confirmed and refreshed by the app, Version copied (`expectActions`) |
| `card-ops-medium` | the same card at full width, 3 rows: its stats and buttons |
| `card-ops-small` | the same card at one column, 3 rows: one stat (its `open` run by the app) and the CPU meter |
| `card-controls` | a home's card, full width, 6 rows: `toggle`, segmented `picker`, `slider`, `stepper` and buttons in place, each a declarative call (PUT, PATCH with its own body, POST then refresh), heard back with `@done`; one refused (409) |
| `card-controls-small` | the same card at one column, 4 rows: toggle, stepper, a small filled button |
| `card-people` | an on-call rota's card, full width, 6 rows: avatars (a picture, initials, three sizes), times (datetime, date, time), facts with actions (copied, a confirmed page heard back), `stat`s (a JS `@tap` that wins while live; a call heard back), a `row` that acknowledges and refreshes |
| `card-people-small` | the same card at one column, 3 rows; the phone copied from the card |
| `card-charts` | a cloud bill's card, full width, 6 rows: a stat beside a `chart` `donut` and a `stackedBar` (behind their feature flags), a file `share`d from the card |
| `card-loading` | a card whose backend is slow: `skeleton` in every kind — the house grey, never a spinner — and `cardState('loading')` |
| `kit-gallery` | the control kit on a full screen: every token of every kit prop (tones, type roles, gaps, sizes, kinds, styles), `@change` steppers and sliders, disabled ones, a `kv` row the tile answers (`@tap`) |
| `old-app-kit` | an app released before D350 (`caps`: no kit, `button` rev 2, `row`/`toggle`/`picker` rev 1, widgets but no `cards`) shows `card-ops`' card, written without `supports()`: each kit primitive, `action` and button `style`/`size` is reported `unsupported` for the widget — that app shows its standard card |
| `kit-moments` | the kit's second round on a full screen: rows with a trailing time the app keeps current (`detailAt`) and a time in the title (`titleAt`) in every format, on both clocks (`hour12`), held to a line or a few (`titleLines`, `subtitleLines`); `time` on both clocks; buttons with a time in the label (`labelAt`) in every format; a stat's value in every tone (`valueTone`); an `agenda` in every tone whose lines the tile answers (`@tap`) |
| `kit-moments-old-app` | a tile written for the kit's second round in an app with D350's kit but before it (`caps`: row rev 2, stat and time rev 1, button rev 3): the soft props are left out of its tree and the moments it can't format arrive as the runtime's words — nothing `unsupported`, the card it always drew |
| `card-schedule` | a team's schedule as a card, full width and `auto`: today as an `agenda` on a 12-hour clock (the next one in relative words, tones, a detail each), the next days with a word before the time (`label`) and an all-day line; a line that starts a meeting (a call heard back, `@done`, then a refresh), one opening its page outside the workspace (`link`), Hold with the next free slot in its label (`labelAt`) (`expectActions`) |
| `tile-counter-card` | the shipped `examples/counter-go/card.js` (D350) at its proposed size, full width and `auto`: the count with its sparkline, the goal as a ring, +1, the goal stepper and the step slider as calls, the last increment, earlier ones opening the tile, Reset confirmed |
| `tile-counter-card-small` | the same card made small (one column, 3 rows): the count and +1; its stat opens the tile |
| `tile-calendar-card` | the shipped `examples/calendar/card.js` (D350) at its proposed 4 × 4, painted from the kept week (a 304, `ready()`): the next event in a `group` — its time the app's (`time format="time"`) and how soon — later ones as a schedule (`agenda`) opening their day, New event (`open`) and Hold with the next free slot in its label (`labelAt`) — a call to `POST /events/quick` whose refresh shows the held slot next and the slot after it on the button; a later event opens `#day=…` |
| `tile-calendar-card-old-kit` | the same card in an app with D350's kit but before its second round (no `agenda`, `button` rev 3): the later events as `kv` facts with the backend's times, Hold's label filled in by the runtime — nothing `unsupported` |
| `tile-calendar-card-small` | the same card made small (2 × 3) in today's app (no kept store, tile-changed from the document's event stream): the next event and how soon, how many more today, Hold next slot; a tile-changed reloads it |
| `tile-email` | the shipped `examples/email/native.js`, an inbox to copy from: people, unread, filters as chips, a letter archived by its swipe and taken back by the toast's Undo |
| `tile-email-letter` | a newsletter there: the original HTML as tall as it is (`canvas` `fit`), its pictures asked for first, Reply filled in the bottom bar |
| `tile-email-compose` | an answer there: `tokenfield`, the subject after its label, the caret above the quoted letter, an address that is none in red |
| `tile-email-card` | the shipped `examples/email/card.js` (D350) at 4 × 4, from the kept copy (a 304): how many letters wait, the newest as an `agenda` (each opens in the tile), New, what apps/calendar has next |
| `tile-email-card-small` | the same card made small (2 × 3): how many wait, the newest letter, what is next today |
| `tile-email-card-refused` | the same card while its grant to read apps/calendar waits for the owner: the letters, and a line that says so |
| `tile-agent-card` | the agent template's card entry (`builtin-templates/agent/native/card.js`, D350) as the app boots it for a card, full width and `auto`, from the kept copy (a 304, `ready()`): Needs you (in `warn`, `valueTone`) and Running as `stat`s beside New chat, what needs the person (a question, an approval, a coding agent's sign-in) with what it asks, what runs (one by a coding agent), each a row held to a line (`titleLines`, `subtitleLines`) with how long it has waited or run (`detailAt`, kept current by the app) opening its conversation; New chat opens the inner new chat screen (`open`) |
| `tile-agent-card-small` | the same card made small (2 × 3) in today's app (no store; tile-changed on the document's event stream): the app's loading look, then the counts and the top need on one line; an answered question (tile-changed) reads it again; the row opens its conversation |
| `tile-agent-card-large` | the same card at 4 × 4 at the largest text size before the accessibility ones (`textScale` 1.353): it lays out in the box it grows to (`grownHeight`) with every line that much taller — the counts and the two needs that fit, none clipped |
| `tile-agent-card-old-kit` | the same card in an app before the kit's second round: the card clips its rows' words itself, the soft props (line limits, the rows' times, Needs you's tone) are left out — the card as it was |
| `tile-coding-sandbox` | the coding-sandbox template's list for an operator, everyone's sandboxes (the chip All): what needs a look first, then what runs with what works in it and its memory, a full one's meter, then the stopped |
| `tile-coding-sandbox-box` | one sandbox: what works in it now (a coding agent, a test run, a terminal), its processor, memory and disk with the last hour as a chart, Terminal filled at the foot |
| `tile-coding-sandbox-new` | a new sandbox: a sheet that fits, filled in so that Create is the one tap it needs |
| `tile-coding-sandbox-settings` | the operators' settings, a size on its sheet: steppers in GiB, Save on once something differs |
| `tile-coding-sandbox-card` | the coding-sandbox template's card (`native/card.js`, D350) at its proposed 4 × 4 for an operator, from the kept copy (a 304, `ready()`): yours running of all, the fleet, what needs a look; your sandboxes as `kv` facts opening their screens (`#mine=<id>`); Stop on the one used last — confirmed, a call to the tile's own `/sbx/` route, then a refresh; New opening `#new` |
| `tile-coding-sandbox-card-small` | the same card at one column, 3 rows, in today's app (no store; tile-changed on the document's event stream): yours running and the sandbox used last; a stop elsewhere reloads it |
| `tile-coding-sandbox-card-ungranted` | the same card at 4 × 4 while its `cap:sandboxes` grant waits for an admin (xbind refuses the backend): the refusal in the card's short words over two lines, no sandbox of yours yet, New |
| `tile-messaging-bridge` | the agent-messaging-bridge template's view: the conversations a Slack bridge carries, the last thing said in each, one reply that was not sent and why, one the agent ignored and why, a direct message without its words |
| `tile-messaging-bridge-talk` | one of them as a chat: people on the left, the agent's replies on the right, one not sent with Try again and the reason |
| `tile-messaging-bridge-connect` | the connection: connected since when, an account each, the platform and its credentials, your own linked chat account, what is kept |
| `tile-messaging-bridge-card` | the agent-messaging-bridge template's card (`card.js`, D350) at 4 × 4, from the kept copy (a 304): not connected and why, Reconnect — a call the app sends, then a refresh shows it connected: the messages either way, a channel to claim, the last message in by whom and when (`time`), never its words |
| `tile-messaging-bridge-card-small` | the same card at one column, 3 rows, in today's app: connected to Slack, the last message in, the counts; a message (tile-changed) reloads it |
| `tile-scm-github` | the scm-github template's inbox (its own files over testdata/e2e-tiles/gh/stub.js, a GitHub made up in memory): what waits for the person under its own header, then the rest, each with its mark and one line of what matters; filters, a search, the offer of notifications |
| `tile-scm-github-pull` | one pull request asked for a review: its checks folded because they are green, who reviewed it, its description, its files, what was said, and Approve filled in the bottom bar |
| `tile-scm-github-failing` | one of the person's own that failed: the failed check first, the green ones behind "6 more", Run again filled in the bar |
| `tile-scm-github-files` | the files of a pull request, one a page of a pager, with what was said on its lines; the title opens the list of them |
| `tile-scm-github-signin` | the sign-in: GitHub's code large, Copy and open GitHub in one tap, how long it still holds |
| `tile-scm-github-card` | the scm-github template's card (`card.js`, D350) at 4 × 4, signed in in the person's partition, from the kept copy (a 304): how many of their pull requests wait for them (All opens `#pulls`) and one `kv` line each, what waits first — its number, what it waits for, its title — opening it in the tile (`#pr=<owner>/<repo>/<n>`; `expectActions`) |
| `tile-scm-github-card-old-kit` | the same card in an app of the kit's first round (no `action.link`): the same lines, nothing unsupported |
| `tile-scm-github-card-unset` | the same card at its smallest (2 × 2) on the shared instance before the GitHub App is set up: the state in one line — its words and Set it up need a third row |
| `tile-scm-github-card-unset-signin` | the same card at 4 × 4 in a person's partition before the GitHub App is set up (a manager does it at the global instance): not signed in, and what shows once it is, in two lines |
| `tile-scm-github-card-small` | the same card at one column, 3 rows, in today's app: how many wait for the person, the first of them in a line; a webhook (tile-changed) reloads it |
| `tile-starter` | the starter template's `native.example.js`, the start of a native view: rows, a swipe with Undo, a form with one Save, a first load, an empty list |
| `tile-starter-card` | the starter template's card (`card.js`, D350): the smallest correct card a builder copies — drawn at once, `ready()`, a line of words and Open the page (`web`); no `native.js`: the card entry stands alone (D350's second round) |
| `tile-starter-card-wide` | the same card made wide and taller (4 × 4): the tile's path as a fact the app copies on a tap (a 4 × 3 card holds the words and the button alone) |
| `tile-admin` | the shipped `tiles/admin/native.js`: what waits for an admin (rows with `live` needs), what is down, the alerts; a grant approved by its swipe and taken back by Undo |
| `tile-admin-tile` | a tile there that does not start: why, and the end of its log |
| `tile-admin-grant` | a grant over the whole workspace there: a warning, and one more question before Approve |
| `tile-admin-card` | the workspace admin console's card (`tiles/admin/card.js`, D350) at 4 × 4: from the copy kept in the store, then xbind's own reads (the tile has no backend): the alerts worst first with the needs-you mark (`meta` `live: needs`), the tiles switched off, the deleted ones and the next wipe (`time`); Alerts opens the console's page (`web`) |
| `tile-admin-card-small` | the same card at one column, 3 rows, in today's app: all clear, then a pull (`refresh`) brings the low-disk alert in its words |
| `tile-mail` | the inbox of testdata/e2e-tiles/mail (D419): unread rows with pictures, marks and labels, the time on the title's line, swipes with colours, a long press alone, filter chips, a bottom bar with a word in it |
| `tile-mail-letter` | one letter of the mail tile: links in plain text, files, a voice note, Reply that also holds a menu |
| `tile-mail-html` | a letter as it was written: HTML as tall as its page, its web pictures held until they are asked for |
| `tile-mail-compose` | a reply in the mail tile: people as tokens, a subject after its label, a body that grows with the caret at its start, a sheet that asks before it closes |
| `tile-mail-select` | picking rows in the mail tile: the title counts them, the bottom bar acts on them |
| `tile-mail-assistant` | the mail tile's assistant: days between messages, New, a suggested rewrite with one change accepted |

The `tile-*` fixtures import the shipped tile's `native.js` instead of holding
a copy, so a change to one of those tiles shows up here as a fixture diff —
except `tile-devbox`, a copy of a tile that no longer ships (retired
2026-09-27), kept for what it exercises.
