# Native views: what an inbox needs, and what a phone app has

> Status: implemented (2026-12-25), D419–D423; §5 says what no simulator could show. Left out, and waiting on the owner:
> the end of §2.

The owner, 2026-12-25, with a list from the agent that builds an email inbox as a native view: "get a list of things to
build to cover that list plus also do a pass to understand what other native mobile ux elements we may be missing, also
implement those". The contract is `web/xb/vocab.js` (each prop's `doc` is the rule); this page says what covers which
wish, what the pass over the platform found, who builds what, and what is left out and why.

## 1. The list

| Wish | What is built | Pkg |
|---|---|---|
| no avatar, no bold title for unread | `row` rev 5 `avatar` {name, src, tone}, `unread` (bold, a dot, read out) | L |
| one badge, in the icon's colour | `badgeTone`; `marks` (glyphs at the title's end), `chips` (labels under the words), each in its own tone | L |
| the time squeezes the name | `detailPlace="title"`: small, at the end of the title's line | L |
| the ⋯ on every row costs width | `actions` rev 3 `menu="press"`: a long press alone | L |
| a third line; line breaks in a subtitle are lost | `text` + `textLines`; line breaks kept in `subtitle` and `text` | L |
| `mailto:` | `native.open` and a `link` action take `mailto:`, `tel:`, `sms:`; `native.open` also `http:` (feature `open.schemes`, grant `cap:open-links` as before) | C |
| HTML that sets its own height | `canvas` rev 3 `fit`: as tall as its page, a wide page scaled down | T |
| a static canvas can't load web pictures | `images="web"`: https pictures, no cookies, no referrer | T |
| every action becomes a swipe | `button` rev 6 `place` swipe·menu·both | L |
| submenus (snooze times) | a `menu` (and `divider`) among `actions`; swiped, its choices open as a sheet of actions | L |
| a colour per swipe | `button` `tone` | L |
| focus a field | `focus` on `field`, `tokenfield`, `composer`; `caret` start·end·all; `searchFocus` on `screen` | F |
| inline labels | `field` `inline` (rev 2, v0.3.107) + `align="start"` (a letter's "Subject") | F |
| a minimum height | `minLines`, `maxLines` (0: grows) | F |
| a recipient field | `tokenfield`: tokens, suggestions, pasted lists, the person's contacts | F |
| selection mode | `list` rev 3 `selecting`, `selected`, `@select` (tap, drag down the circles, two fingers) | L |
| undo | `native.toast({text, undo})`, `native.undo(label, fn)`: a toast with a button; shake, three fingers, ⌘Z | C |
| Quick Look for anything | `native.preview(files)`, `files` (list, chips, grid), a tap on a message's file | M, C |
| tappable links in plain text | `text` and `message` `links` | T, H |
| markdown can't be selected | `markdown` rev 2 `selectable`, across paragraphs; `selectionMenu` (the tile's own items: Quote) | T |
| suggested edits | `edits`: word by word, Previous, Next, Reject, Accept | T |
| day and "New" separators | `separator` (`at`: Today, Yesterday…; `text`; `tone`) in transcripts and lists | L |
| message actions on a long press | `actions menu="press"` under a `message` | H |
| haptics | `native.haptic(kind)`; the app's own at a selection, a full swipe, an undo | C |
| missing icons | 68 more (`inbox`, `reply`, `reply-all`, `undo`, `waiting`, `bell-off`, …) | done |
| the preview's sidebar button | drawn with `sidebar`, not `list` | S |

## 2. The pass over the platform

Apple's Human Interface Guidelines, component by component, and SwiftUI's views, against the vocabulary. "Has" is left
out where nothing was missing (tabs, split, drawer, toggle, stepper, slider, gauge, charts, code, terminal, cards).

**Built now**, besides §1:

| Where | What was missing | Built | Pkg |
|---|---|---|---|
| Lists | rows can't be reordered; no strip of letters; no header button; changes jump | `reorder`/`@move`, `section` `index`, `more`; rows come, go and move with an animation; `density` | L |
| Buttons | one that also holds a menu; keys on a hardware keyboard | `menu` rev 3 `@tap` (Send, held: Send later); `shortcut` | S |
| Menus | a check mark, a choice in a menu | `picker` and `toggle` inside a `menu` | S |
| Pickers | filter chips; many options with a search; several at once; a drum | `picker` rev 4 `chips`, `sheet`, `wheel`; `multiple` | S |
| Action sheets | a choice among several, asked by code | `native.choose({title, options})` | C |
| Sheets | one that asks before it throws a draft away; one as tall as its content | `sheet` rev 3 `hold`/`@attempt`, `detents="fit"` | S |
| Paging | pictures or steps swiped sideways | `pager` | S |
| Scrolling | a row that scrolls sideways | `stack` `scroll` | S |
| Bars | a word in the bottom bar ("Updated just now"); one button that stands out | `text` in a `toolbar`; `style="filled"` there | S |
| Search | tokens, the field's words, opened by code | `searchTokens`, `searchPlaceholder`, `searchFocus` | S |
| Banners, empty states | no button, no way to close | `notice` and `empty` rev 2: buttons, `@dismiss` | S |
| Text entry | autocomplete, day with time, one-time codes, phone, colour, limits, autofill, a clear button, a counter | `field` rev 3 | F |
| Writing | bold, lists and links while writing; the tile's own keys over the keyboard | `format="markdown"`, a `toolbar` in a `field`, `insert` | F |
| Pickers of the system | contacts, a code or paper through the camera | `contacts`, `native.contact`, `native.scan`, `attach` `from` `scan` | F, C, M |
| Files | attach anywhere (only a composer could); paste and drop; share, save, drag out | `button` `attach`; pictures pasted or dropped into a composer or a field beside an `attach` | M |
| Sound and film | nothing plays | `player` | M |
| Places | no map | `map` | M |
| Calendar | an invitation can't be added | `native.addEvent` (the system's own sheet) | C |
| Time | a countdown | `time` `format="timer"` | S |
| Chat | who it is from, what became of it, answers, reactions | `message` rev 4 `avatar`, `status`, `quote`, `reactions`, `@reply` by a swipe | H |
| Notifications | a tile's have no buttons | `POST /notify` `actions`: up to 4, one may take words; they call the tile's own API | N |

**Left out**, with the reason:

- A popover on an iPad: a `sheet` says the same, and lies over the list only.
- Three columns: a drawer and `split` cover mailboxes, list and letter; a third column needs `split` rebuilt (Duo too).
- Location, motion, Bluetooth, health: a tile has no device APIs (docs/native.md §Security rules). What is added here is
  the system's own picker each time: the person chooses, the tile gets the choice.
- Drawing with a pencil: the share sheet's Markup does it on a file; a `canvas` page does the rest.
- Rating stars, a tip that points at a button, activity rings: rows of icons, a label, `meter` do.
- **Needs the owner** (a new target in the app, an App Group, new provisioning at Apple): sharing INTO a tile from another
  app, a tile's card as a Home Screen widget, search from Spotlight, Siri and Shortcuts.

## 3. Rules

- **Additive.** What exists draws as it did. Nearly everything is soft: an app below the revision does without it. Soft
  events are new: that app never sends them.
- **The person picks.** Contacts, scans, photos, files, a calendar entry: the system's own screen, out of the tile's
  reach; the tile gets what was chosen.
- **The tile's own paths**: files, pictures, sound, uploads go by `TileResource`, with the frame token, as an image does.
- **VoiceOver and large text** are part of each item: an action hidden behind a press or a swipe is an accessibility
  action too; nothing is told by colour alone.
- **Quiet, dense, no sentences.** Labels, values, states. No `·` as a separator. Base Two's corners and colours.
- One thing at a time in both renderers: the app draws it, the reference draws the same, a fixture holds both.

## 4. Packages

| Pkg | Owns (new files are its own; in shared files only its primitives) |
|---|---|
| L rows and lists | `Rows.swift`, `Structure.swift` (section, list), `Separator.swift`, new `ListSelection.swift`; `render-lists.js`, `row`/`actions`/`list`/`section` in `render-structure.js` |
| F fields and writing | `Field.swift`, `TextInput.swift`, `TokenField.swift`, new `MarkdownBar.swift`; `render-fields.js`, `field` in `render-controls.js`; the contacts service in the app |
| S screens, menus, pickers | `Screen.swift`, `Navigation.swift` (sheet), `Controls.swift` (menu, picker, `shortcut`), `Pager.swift`, notice/empty in `Content.swift`, `time` in `KitViews.swift`; `render-pager.js`, the same primitives in the reference |
| C the app's calls | `rt-runtime.js`, `actions.js`, `preview-host.js`/`preview-kit.js`; `XbinCore` `Client/NativeTile.swift` and the action check; `App/Tiles/NativeTile.swift`, new `App/Tiles/TileCalls.swift`; `native/spec/tree.md` §5, §9, §14 |
| M files and media | `Files.swift`, `Player.swift`, `MapNode.swift`, `Images.swift`, `TileAttach.swift`; `render-media.js`; `attach` on `button` |
| T text, letters, edits | `Content.swift` (text), `MarkdownView.swift`, `Edits.swift`, `TileCanvas.swift`, new `SelectableText.swift`; `rt-edits.js`, `render-edits.js`, text/markdown/canvas in `render-content.js` |
| H chat | `Chat/ChatNodes.swift`, `Chat/Transcript.swift`, `Chat/Composer.swift`; `render-chat.js` |
| N notification actions | xbind's notify, `native/spec/push.md`, the app's push and inbox, the web inbox |
| Z the proof | `native/ios/scripts/testdata/e2e-tiles/mail`: an inbox with everything of §1, fixtures from it, UI tests on a simulator |

Docs: `docs/native-patterns.md`, a section each; the generated tables of `docs/native.md` come from the vocabulary.

## 5. What is not proven

Checked by unit tests, fixtures in both renderers and UI tests on an iPhone and an iPad simulator. Not by hand on a
device: how the haptics feel, VoiceOver by ear, undo with three fingers, the camera and the paper scanner, `mailto:` and
`tel:` (a simulator has neither app), delete, escape, home, end and page keys on a real keyboard, drag and drop on an
iPad, a notification's buttons on a locked phone and through the real extension, input methods.

Known limits: the file viewer has no search or markup in a PDF; a contact or calendar file shows its name and Share;
HTML and SVG files are shown as text; the system's action sheet draws no icons for `native.choose`.
