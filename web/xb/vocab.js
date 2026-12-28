/**
 * xb/vocab.js — the native vocabulary (v0), the one canonical schema.
 *
 * Every primitive a tile's native.js may render, with its props (type, enum
 * or token set), events (payload + which prop an event reports for
 * controlled state), child rules and a revision. The runtime
 * (/vendor/xb-native.js) validates every rendered node against it; the app
 * advertises what it supports as `caps` (prims: {name: rev}) and a tile
 * whose tree needs more falls back to its web page.
 *
 * native/spec/vocab.json is the checked-in JSON export of VOCAB (a node test
 * keeps them equal); the Swift renderer and XbinCore read that file. The
 * wire format itself is native/spec/tree.md.
 *
 * ADDITIVE ONLY once shipped (docs/compat.md): a new prop or event bumps its
 * primitive's `rev` and carries `since: <rev>`; a new enum value carries it
 * in `enumSince`, a newly allowed child in its rule's `since`; a new
 * primitive starts at rev 1; a feature an app may lack within a primitive
 * names a `features` flag. Removing or re-meaning anything needs a new
 * major `v`. Rev 2 (D189) is the navigation revision: deep links, a split
 * that collapses to a stack, toolbar placement, leading/full swipes, nested
 * menus, refresh completion, search submit/scopes/suggestions, a full-screen
 * sheet, scroll anchors and edges; `button`'s rev 2 is `copyFormat` (a message's
 * Markdown, #34: its source as plain text since 2026-12-16). `canvas` rev 2 (D208) is the document reader:
 * `fill`, `zoom` and `link`; `split` rev 3 (D208) is `halves`. D233 (the
 * workspace agent in the app): `card`, `connection`, and `request` and
 * `session` — two nodes a tile places by id and THE APP draws from xbind's own
 * reading (a tile's tree can't describe a grant); `transcript` rev 3 (those as
 * children, the `empty` slot), `question` rev 2 (choices as rows, "Something
 * else", pages), `plan` rev 2 (tags, numbers, a note), `composer` rev 2
 * (context chips, quick replies, a hint). `request` rev 2 (D302): `dock`,
 * `more`, `busy` — the pending approval docked above the composer — and
 * `docked`, its card in the transcript, quiet meanwhile. D324 (the workspace
 * agent's native view level with its page): `muted` on `message`,
 * `thinking`, `toolcard` and `card` (rev 2) — a turn a compaction summarised,
 * drawn quieter but readable — and `live` on `card` and `toolcard` (rev 2) —
 * the workspace's live mark (D313): work going on for it, or it waits for
 * the person. `muted` on `request` (rev 3) and `session` (rev 2): the
 * app's own cards of a summarised turn drawn quieter as well.
 * D350 (the control kit, the cards of the app's mobile screens): the kit's
 * own primitives at rev 1 — `grid`, `group`, `stat`, `kv`, `meter`, `time`,
 * `avatar`, `stepper`, `slider`, `skeleton` (group `kit`) — and `action`,
 * what THE APP does on a tap without the tile's runtime (tree.md §14), on
 * `button` (rev 3, with `style` and `size`), `row`, `toggle` and `picker`
 * (rev 2) and the kit's tappable ones; `chart` kinds `donut` and
 * `stackedBar` behind feature flags; CARD, the vocabulary a card may use
 * (the widget's rev 2, the wire feature `card`).
 * D350's second round (the gaps real cards found): SOFT props — `soft: true`
 * beside `since` — that an app below that revision does without: the
 * runtime leaves them out of its tree (and fills a time slot's words in
 * itself) instead of reporting `unsupported`, so the card an older app
 * shows is the one it always showed. `row` rev 3 (`titleLines`,
 * `subtitleLines`, a live trailing time `detailAt`/`detailFormat`, a time in
 * the title `titleAt`/`titleFormat`, `hour12`), `stat` rev 2 (`valueTone`),
 * `time` rev 2 (`hour12`), `button` rev 4 (a time in the label
 * `labelAt`/`labelFormat`, `hour12`) — all soft; `agenda` (rev 1, a
 * schedule: a muted time, then a tappable title); the action kind `link`
 * (an https page outside the workspace) behind the feature `action.link`.
 * D419 (what an inbox needs, and what a phone app has that the vocabulary had
 * not): `separator`, `pager`, `edits`, `files`, `player`, `map`, `tokenfield`,
 * and revisions of most of the rest, nearly all soft — events too: an app
 * below a soft event's revision never sends it, and draws the tile all the
 * same. Not soft: what a tile can't do without (an `attach` button, a menu
 * whose tap is a button's, a picker of many, a menu among a row's actions).
 * D412-D414 (the agents' heads, settings and words; the app's half): what a
 * screen used to say in a sentence. `composer` rev 3: a `toolbar` among its
 * children — its own controls (the model, the effort, the sandbox, how full
 * the context is) in a row at its foot, where they were bar items or lines
 * above the transcript; an older app has no place for it, so a tile asks
 * `supports('composer', 3)` and keeps its bar. All soft: `button` rev 5
 * `gauge` (a ring in place of its icon) and `spoken` (its words for
 * VoiceOver where the label is a value beside an icon), `tip` on `field` (rev 2), `toggle`
 * and `picker` (rev 3) and `section` (rev 2) — an info button, for a meaning
 * that is needed to decide —, `field` `inline` (its label and its value on
 * one line), `row` rev 4 `level` and `open` (a tree: an agent's files),
 * `meter` rev 2 `marks` (a tick on the bar). And
 * `screen` rev 3's event `title`: the title is the switcher of what is shown.
 * D416 (pictures on a slow link), all soft: `image` rev 2 — `w`, `h`, the
 * picture's own size, from which its box is made before it loads, and `low`,
 * a small copy that stands in it meanwhile — and `message` rev 3, `w` and `h`
 * on an entry of `files`, which is a soft FIELD: `since` and `soft` on a
 * field of a shape mean there what they mean on a prop.
 * After D428 (what the builtin tiles still missed), all soft: `field` rev 4 —
 * `days`, marks under the days of a `calendar`, and its event `month`; `mono`,
 * a field for code — and `row` rev 7 `picture`, a small one in place of its icon.
 * D433, soft: `highlights` and its event on `text` and `markdown` (rev 3) and
 * `message` (rev 6) — words in them marked as with a highlighter.
 *
 * Schema (all plain JSON):
 *   prop:     {type: 'string'|'number'|'bool'|'json'|'array'|'object' | [types…],
 *              enum?: [...], token?: <tokens key>, of?: <prop>, shape?: {field: <prop>},
 *              since?: <rev>, soft?: true (a prop, or a field of a prop's shape:
 *              an app below `since` does without it), enumSince?: {<enum value>: <rev>} (on a
 *              soft prop: an app below it does without the prop),
 *              features?: {<enum value>: <feature flag>},
 *              runtime?: true (set by the runtime, never by a tile), doc?}
 *   event:    {payload?: {field: type}, reports?: {prop, from?, value?}, since?: <rev>}
 *             `reports`: the event carries the app-side value of a controlled
 *             prop — `from` names the payload field (default: the prop's own
 *             name), `value` is a constant instead of a payload field.
 *   children: {none: true} | {any: true} | {only: [prims], min?, max?, since?: {<prim>: <rev>}}
 *             (+ lazy: 'selected' for tabs — only the selected tab's content
 *             is materialized)
 *   text:     the prop a text-content element's content becomes
 */

const S = { type: 'string' };
const B = { type: 'bool' };
const N = { type: 'number' };
const J = { type: 'json' };
const en = (...values) => ({ type: 'string', enum: values });
const tok = (token) => ({ type: 'string', token });
const arr = (of) => ({ type: 'array', of });
const obj = (shape) => ({ type: 'object', shape });
const scalar = { type: ['string', 'number', 'bool'] };
const reports = (prop, from) => (from ? { reports: { prop, from } } : { reports: { prop } });
// since(2, x): x is new in revision 2 of its primitive (an app with rev 1
// gets the tile's web page instead, tree.md §8).
const since = (rev, x) => ({ ...x, since: rev });
// soft(3, x): new in revision 3, and an app below it does without it — the
// runtime leaves the prop out of that app's tree (a time slot's words it
// fills in itself, tree.md §8) instead of reporting `unsupported`.
const soft = (rev, x) => ({ ...x, since: rev, soft: true });
// An event may be soft too (D419): an app below the revision never sends it,
// and the tile that listens is drawn there all the same.
const NONE = { none: true };
const ANY = { any: true };
const only = (...prims) => ({ only: prims });

// Icon names → SF Symbols (the reference renderer ships an SVG per name).
// An unknown name is a diagnostic; renderers draw a neutral placeholder.
export const ICONS = {
  plus: 'plus', minus: 'minus', check: 'checkmark', xmark: 'xmark',
  copy: 'doc.on.doc', share: 'square.and.arrow.up', refresh: 'arrow.clockwise', gear: 'gearshape',
  terminal: 'apple.terminal', box: 'shippingbox', key: 'key', lock: 'lock',
  unlock: 'lock.open', globe: 'globe', shield: 'checkmark.shield', bolt: 'bolt',
  clock: 'clock', chart: 'chart.xyaxis.line', link: 'link', paperclip: 'paperclip',
  send: 'arrow.up.circle.fill', stop: 'stop.circle.fill', play: 'play.fill', pause: 'pause.fill',
  sparkles: 'sparkles', wrench: 'wrench.and.screwdriver', warning: 'exclamationmark.triangle', trash: 'trash',
  list: 'list.bullet', ellipsis: 'ellipsis', search: 'magnifyingglass', filter: 'line.3.horizontal.decrease',
  pencil: 'pencil', folder: 'folder', file: 'doc', doc: 'doc.text',
  photo: 'photo', bell: 'bell', person: 'person', people: 'person.2',
  star: 'star', heart: 'heart', pin: 'pin', archive: 'archivebox',
  tag: 'tag', calendar: 'calendar', mail: 'envelope', chat: 'bubble.left',
  info: 'info.circle', question: 'questionmark.circle', error: 'xmark.octagon', home: 'house',
  download: 'arrow.down.circle', upload: 'arrow.up.circle', cloud: 'cloud', server: 'server.rack',
  database: 'cylinder', cpu: 'cpu', network: 'network', code: 'chevron.left.forwardslash.chevron.right',
  branch: 'arrow.triangle.branch', eye: 'eye', 'eye-slash': 'eye.slash', external: 'arrow.up.right.square',
  back: 'chevron.left', forward: 'chevron.right', expand: 'chevron.down', collapse: 'chevron.up',
  power: 'power', sun: 'sun.max', moon: 'moon', agent: 'person.crop.circle.badge.checkmark',
  // D233: a tick box's three states, a connection, "waits for you"
  square: 'square', 'check-square': 'checkmark.square.fill', 'minus-square': 'minus.square.fill', plug: 'powerplug',
  hand: 'hand.raised',
  // D419: mail, media, writing and wayfinding
  inbox: 'tray', compose: 'square.and.pencil', reply: 'arrowshape.turn.up.left', 'reply-all': 'arrowshape.turn.up.left.2',
  'forward-mail': 'arrowshape.turn.up.right', undo: 'arrow.uturn.backward', redo: 'arrow.uturn.forward', waiting: 'hourglass',
  'bell-off': 'bell.slash', snooze: 'moon.zzz', 'mail-open': 'envelope.open', spam: 'xmark.bin',
  flag: 'flag', 'flag-fill': 'flag.fill', 'star-fill': 'star.fill', 'heart-fill': 'heart.fill',
  bookmark: 'bookmark', 'folder-plus': 'folder.badge.plus', 'person-plus': 'person.badge.plus', contact: 'person.crop.circle',
  at: 'at', hash: 'number', quote: 'text.quote', mic: 'mic',
  camera: 'camera', video: 'video', phone: 'phone', location: 'mappin.and.ellipse',
  map: 'map', print: 'printer', scan: 'doc.viewfinder', qr: 'qrcode',
  save: 'square.and.arrow.down', history: 'clock.arrow.circlepath', timer: 'timer', 'calendar-plus': 'calendar.badge.plus',
  sliders: 'slider.horizontal.3', sort: 'arrow.up.arrow.down', grid: 'square.grid.2x2', sidebar: 'sidebar.leading',
  maximize: 'arrow.up.left.and.arrow.down.right', 'arrow-up': 'arrow.up', 'arrow-down': 'arrow.down', 'arrow-left': 'arrow.left',
  'arrow-right': 'arrow.right', circle: 'circle', 'check-circle': 'checkmark.circle.fill', smile: 'face.smiling',
  'thumbs-up': 'hand.thumbsup', 'thumbs-down': 'hand.thumbsdown', sound: 'speaker.wave.2', 'sound-off': 'speaker.slash',
  music: 'music.note', book: 'book', cart: 'cart', card: 'creditcard',
  gift: 'gift', ticket: 'ticket', briefcase: 'briefcase', building: 'building.2',
  car: 'car', plane: 'airplane', bulb: 'lightbulb', flame: 'flame',
  bold: 'bold', italic: 'italic', 'list-numbers': 'list.number', 'list-checks': 'checklist',
};

export const TOKENS = {
  tone: ['muted', 'accent', 'ok', 'warn', 'danger'],
  noticeTone: ['info', 'muted', 'accent', 'ok', 'warn', 'danger'],
  type: ['largeTitle', 'title', 'title2', 'title3', 'headline', 'body', 'callout',
    'subheadline', 'footnote', 'caption', 'caption2', 'mono'],
  gap: ['none', 'xs', 's', 'm', 'l', 'xl', 'xxl'],
  // image/chart/canvas heights; renderers map them (reference: 48/96/160/240/360 pt)
  height: ['xs', 's', 'm', 'l', 'xl'],
  icon: Object.keys(ICONS),
};

// Feature flags an app may lack even when it knows the primitive.
export const FEATURES = ['chart.area', 'markdown.tables', 'chart.donut', 'chart.stackedBar', 'action.link', 'open.schemes'];

// Scrolling a long list or transcript (rev 2): which child stays put, a jump,
// and the edges reached or left.
const SCROLL = {
  anchor: since(2, { ...S, doc: 'the key of a child (its key=, or its wire key): the view opens at it, and it keeps its place on screen when children are inserted or trimmed around it (a transcript stops following its end meanwhile)' }),
  scrollTo: since(2, { ...S, doc: 'scroll to a child by key, or to `start`/`end`, whenever the value changes — the first value is where the view starts, not a jump (text after a # is ignored: `end#3` jumps again)' }),
};
const EDGE = { edge: since(2, { payload: { edge: 'string', at: 'bool' } }) };

// D324: a row of a turn a compaction summarised (the agent works from a
// summary of it; the person still reads it), and the live mark (D313).
const MUTED = since(2, { ...B, doc: 'drawn quieter: text in the secondary colours and a card without its fill, still readable (4.5:1) — a turn the agent now works from a summary of. A button keeps its own look' });
// …and on the two cards the app draws itself (a decided request, a tile agent's session), at their own revisions
const MUTED_NOW = { ...B, doc: 'drawn quieter, as `toolcard` `muted`' };
const MUTED_APP = (rev) => since(rev, { ...B, doc: 'drawn quieter, as `card`\'s `muted`: a decided card of a turn the agent now works from a summary of — no fill, its words in the secondary colours, its button and status colours as ever. One that still waits for the person is never quieted' });
const LIVE = since(2, { ...en('work', 'agent', 'needs'), doc: 'the live mark, beside the words that say the state and never instead of them: `work` a line that keeps moving along the top edge (work goes on for it), `agent` the same in the agents\' colour (a coding agent works on it), `needs` a warning rule down the leading edge on the warning tint (it waits for the person)' });

// D433: words marked as a highlighter marks them. The runtime finds the
// places (xb/rt-highlights.js) and sends them as `marks`, or as `mark` tokens.
const HIGHLIGHTS = (rev) => soft(rev, { ...arr(obj({
  text: { ...S, doc: 'the words, marked wherever they stand as shown (in markdown without its signs, across bold, links and paragraphs); capitals and the kind of blanks between them don\'t count' },
  exact: { ...B, doc: 'capitals count' }, nth: { ...N, doc: 'only the nth place the words stand in, from 1' },
  start: { ...N, doc: 'plain text: a stretch of it instead of words, with `end` (positions as `slice` counts them)' }, end: N,
  tone: { ...tok('tone'), doc: 'default: a highlighter\'s yellow' }, id: { ...S, doc: 'with a `highlight` listener a tap on it reports this' },
  label: { ...S, doc: 'what the mark means, read out with the words' } })),
  doc: 'parts of the text marked as with a highlighter: what a search found, a passage somebody noted. Where two overlap the later is on top; at most 1,000 places' });
const MARKS = { type: 'array', runtime: true, doc: 'native/spec/tree.md "Highlights"' };
const HIGHLIGHT = (rev) => soft(rev, { payload: { id: 'string' }, doc: 'a tap on a highlight that has an `id`' });

// D350: an action — what THE APP does on a tap (or a control's change), with
// or without the tile's runtime, so a card drawn from a kept copy still
// responds. Exactly one kind per action; the rules are tree.md §14 and
// /vendor/xb/actions.js (the reference). A JS handler for the same event
// wins while the runtime is live.
const CONFIRM = obj({ title: S, message: S, label: S, destructive: B });
const CALL = { ...obj({
  method: { ...en('POST', 'PUT', 'PATCH', 'DELETE'), doc: 'the HTTP method (default POST)' },
  path: { ...S, doc: 'the tile\'s OWN API only: relative to /api/<self>/ (`count`, `/count`) or /api/<self>/… itself — never another tile\'s, never xbind\'s; anything else is refused' },
  body: { ...J, doc: 'sent as JSON; a control\'s call carries its new value as the body\'s `value`' },
  confirm: { ...CONFIRM, doc: 'the app asks first' },
  then: { ...en('refresh'), doc: '`refresh`: after a 2xx the card refreshes (a live runtime hears `on(\'refresh\')`)' },
}), doc: 'a request the app sends with the tile\'s own credential' };
const ACTION = { ...obj({
  open: { ...S, doc: 'an inner screen of the tile: its route (the view\'s location.hash without #)' },
  web: { ...S, doc: 'the tile\'s web page at this path of the tile (`reports/q3.html`, `#billing`; "" its page)' },
  copy: { ...S, doc: 'this text to the clipboard' },
  share: { ...obj({ text: S, url: S, file: S }), doc: 'the share sheet; `file` a path of the tile, downloaded with its credential' },
  call: CALL,
  link: { ...S, doc: 'an https page outside the workspace, opened in the system browser — https only, no user or password, at most 2048 characters; the app names its host before it leaves (needs the feature `action.link` and the grant `cap:open-links`); with the feature `open.schemes` a `mailto:`, `tel:` or `sms:` address too' },
}), doc: 'what the app does on a tap, runtime or not (tree.md §14): exactly one of open, web, copy, share, call, link' };
const VALUE_ACTION = { ...obj({ call: CALL }), doc: 'what the app does when the value changes, runtime or not (tree.md §14): a call carrying the new value as the body\'s `value`' };
const DONE = { payload: { status: 'number', ok: 'bool', body: 'json' }, doc: 'a `call` action came back (a live runtime only)' };
// A moment the APP formats in the reader's locale and keeps current (D350's
// `time`), and the clock it is told on: `hour12` true or false — the kit's
// own "2:30 PM" or "14:30" (kit-format.js `clock`, kit-vectors.json) — absent,
// the locale's.
const AT = { type: ['number', 'string'], doc: 'ms since the epoch, or an ISO 8601 time' };
const FORMATS = ['relative', 'time', 'date', 'datetime'];
const H12 = (what) => ({ ...B, doc: `${what}: true a 12-hour clock ("2:30 PM"), false a 24-hour one ("14:30"); absent, the reader's locale's` });
const HOUR12 = (rev, what) => soft(rev, H12(what));
// D414: a word more, on demand — never what an approval allows, a refusal or an error, which stand in the open.
const TIP = (rev) => soft(rev, { ...obj({ text: { ...S, doc: 'at most two short sentences' },
  doc: { ...S, doc: 'a page of xbin\'s docs (`/docs/agent-settings.md#limits`): Learn more under the words' } }),
doc: 'what it means, behind an info button after its label: only where a person can\'t choose without it' });

// D419 (what an inbox needs, and what a phone app has that the vocabulary
// had not): shared shapes. The rules in words are docs/native-patterns.md.
const PERSON = (what) => ({ ...obj({ name: { ...S, doc: 'whose: its initials when there is no picture, and what VoiceOver reads' },
  src: { ...S, doc: 'a picture of the tile\'s own, as an image\'s src' }, tone: tok('tone') }), doc: what });
const FOCUS_TOKEN = { ...S, doc: 'puts the caret in it, the keyboard up, whenever the value changes; a first value does so when it appears ("" or absent: no)' };
const FOCUS = (rev) => soft(rev, FOCUS_TOKEN);
const FOCUSED = (rev) => soft(rev, { payload: { value: 'bool' }, doc: 'the caret came into it (true) or left it' });
const SUGGESTIONS = (what) => ({ ...arr(obj({ value: S, label: S, detail: S, icon: tok('icon'), avatar: PERSON('whom it is, in place of `icon`') })), doc: what });
const SELECTION_MENU = (rev) => soft(rev, { ...arr(obj({ id: S, label: S, icon: tok('icon') })), doc: 'the tile\'s own items in the menu over selected text, before Copy (at most 4): "Quote", "Make a task". A choice reports `selection` with the words' });
const SELECTION = (rev) => soft(rev, { payload: { id: 'string', text: 'string' }, doc: 'an item of `selectionMenu` was chosen for the selected words (at most 20,000 characters)' });

const P = {
  // ── 8.1 structure and navigation ──────────────────────────────────────────
  fragment: { rev: 1, group: 'structure', runtime: true,
    doc: 'several top-level elements; no visual of its own (a nav with a sheet laid over it)',
    props: {}, events: {}, children: ANY },
  nav: { rev: 1, group: 'structure', doc: 'a navigation stack; the first screen is the root',
    props: {}, events: { pop: { payload: { depth: 'number' } } }, children: { only: ['screen'], min: 1 } },
  screen: { rev: 4, group: 'structure', doc: 'one screen: a list, a form or a scroll view with a title',
    props: { title: S, subtitle: S, style: en('list', 'form', 'scroll'), large: B, refreshable: B,
      search: { ...S, doc: 'the search query; present (even "") shows the search field' },
      refreshing: since(2, { ...B, doc: 'a refresh is under way: after `refresh` the app keeps its spinner until the tile sets this false (at most 60 s); without it the spinner ends after a moment' }),
      scopes: since(2, { ...arr(obj({ value: S, label: S })), doc: 'search scopes under the search field (shown while searching)' }),
      scope: since(2, { ...S, doc: 'the selected search scope (a `scopes` value)' }),
      suggestions: since(2, { ...arr(obj({ value: S, label: S, icon: tok('icon') })), doc: 'search suggestions under the field while it is focused; choosing one sets the query to its value and submits it' }),
      searchPlaceholder: soft(4, { ...S, doc: 'the words in the empty search field (default: Search)' }),
      searchTokens: soft(4, { ...arr(obj({ id: S, label: S, icon: tok('icon') })), doc: 'filters already chosen, as tokens in the search field before the query ("from Ada"); deleting one reports `remove-token`' }),
      searchFocus: soft(4, { ...S, doc: 'opens the search with the keyboard up whenever the value changes (a first value too)' }) },
    events: { refresh: {}, search: { payload: { value: 'string' }, ...reports('search', 'value') }, appear: {},
      submit: since(2, { payload: { value: 'string' }, ...reports('search', 'value') }),
      scope: since(2, { payload: { value: 'string' }, ...reports('scope', 'value') }),
      'remove-token': soft(4, { payload: { id: 'string' }, doc: 'a search token was deleted: take it out of `searchTokens`' }),
      title: since(3, { doc: 'the title is a control (it switches what the screen shows): a chevron after it, and a tap on it' }) },
    children: ANY },
  toolbar: { rev: 3, group: 'structure', doc: 'actions in the screen/sheet bar; a screen may have one per `place`',
    props: { place: since(2, { ...en('trailing', 'leading', 'bottom'), doc: 'where its items go: the bar\'s trailing end (the default), its leading end, or a bottom toolbar' }) },
    events: {}, children: { ...only('button', 'menu', 'picker', 'badge', 'text'), since: { text: 3 } } },
  section: { rev: 4, group: 'structure', doc: 'a titled group of rows, controls or content',
    props: { title: S, badge: S, footer: S, collapsible: B, collapsed: B, tip: TIP(2),
      more: soft(3, { ...S, doc: 'a button at the end of the header, in these words ("See all"); a tap reports `more`' }),
      index: soft(3, { ...S, doc: 'its entry in the strip along a long list\'s edge (a letter); a list whose sections carry one shows the strip' }),
      reorder: soft(4, { ...B, doc: 'in a list with `reorder`: false where this section\'s rows stay where they are' }) },
    events: { toggle: { payload: { collapsed: 'bool' }, ...reports('collapsed') }, more: soft(3, { doc: 'the header\'s `more` button' }) }, children: ANY },
  stack: { rev: 2, group: 'structure', doc: 'a vertical or horizontal stack',
    props: { axis: en('v', 'h'), gap: tok('gap'), align: en('start', 'center', 'end'), wrap: B,
      scroll: soft(2, { ...B, doc: '`axis="h"`: its children keep their size and scroll sideways where they don\'t fit' }) },
    events: {}, children: ANY },
  list: { rev: 3, group: 'structure', doc: 'a lazy list',
    props: { style: en('plain', 'inset', 'grouped'), ...SCROLL,
      density: soft(3, { ...en('regular', 'compact'), doc: '`compact`: less room above and below each row (more of them on a screen; one to tap still has 44 pt, one that only says something is as high as its words)' }),
      selecting: soft(3, { ...B, doc: 'the person picks rows: a circle before each, a tap picks, a drag down the circles picks many, and no swipe or menu opens. Bind it: two fingers drawn down the rows start it too, reported by `selecting`' }),
      selected: soft(3, { ...arr(S), doc: 'the picked rows, by key (their key=); reported by `select`' }),
      reorder: soft(3, { ...B, doc: 'its rows can be dragged to another place (held first; while `selecting`, by a handle); the drop reports `move`' }) },
    events: { more: {}, ...EDGE,
      selecting: soft(3, { payload: { value: 'bool' }, ...reports('selecting', 'value') }),
      select: soft(3, { payload: { keys: 'json' }, ...reports('selected', 'keys') }),
      move: soft(3, { payload: { key: 'string', before: 'json' }, doc: 'a row was dropped: `key` now stands before the row with the key `before` (null: at the end). A row of a section moves within that section, and null is its end. The app keeps it there until your next render of the list' }) },
    children: { ...only('row', 'section', 'empty', 'progress', 'notice', 'separator'), since: { separator: 3 } } },
  separator: { rev: 1, group: 'structure', doc: 'a line with a word on it, between rows or messages: a day, "New", "Earlier"',
    props: { text: { ...S, doc: 'its words' }, at: { ...AT, doc: 'a day instead of words, in the app\'s: Today, Yesterday, a weekday in the last week, else the date (ms since the epoch, or an ISO 8601 time)' },
      tone: { ...tok('tone'), doc: 'the line and its words ("New" in accent); absent: quiet' } },
    events: {}, children: NONE },
  row: { rev: 7, group: 'structure', doc: 'a list row; optional swipe/context actions and content',
    props: { title: S, subtitle: S, detail: S, icon: tok('icon'), badge: S, tone: tok('tone'),
      mono: en('title', 'subtitle', 'detail', 'all'), nav: B, selected: B, disabled: B, action: since(2, ACTION),
      titleLines: soft(3, { ...N, doc: 'the title\'s lines at most, 1 to 4, the last ending in "…" (absent: it wraps)' }),
      subtitleLines: soft(3, { ...N, doc: 'the subtitle\'s lines at most, 1 to 4, the last ending in "…" (absent: it wraps)' }),
      detailAt: soft(3, { ...AT, doc: 'the trailing detail is this moment, formatted and kept current by the app as `time` is (in place of `detail`; an app before rev 3 shows the runtime\'s words for it, fixed when rendered)' }),
      detailFormat: soft(3, { ...en(...FORMATS), doc: 'how `detailAt` reads (default relative)' }),
      titleAt: soft(3, { ...AT, doc: 'the moment the title\'s `{time}` stands for, formatted by the app ("Standup at {time}")' }),
      titleFormat: soft(3, { ...en(...FORMATS), doc: 'how `titleAt` reads (default time)' }),
      hour12: HOUR12(3, 'the clock `detailAt` and `titleAt` read on'),
      level: soft(4, { ...N, doc: 'how deep it stands in a tree, 0 to 8: stepped in under the rows above it' }),
      open: soft(4, { ...B, doc: 'a row of a tree that holds others: a caret before its icon, down while they show, and VoiceOver says expanded or collapsed. The tap is the tile\'s to answer: it adds or leaves out the rows' }),
      avatar: soft(5, PERSON('whom it is from: a round picture, else initials, in place of `icon`')),
      unread: soft(5, { ...B, doc: 'not read yet: the title in bold and a dot before the row; VoiceOver says "unread"' }),
      text: soft(5, { ...S, doc: 'a third line under the subtitle, quieter (how a message starts); with it the subtitle stands in the text colour' }),
      textLines: soft(5, { ...N, doc: 'the text\'s lines at most, 1 to 4 (default 2)' }),
      detailPlace: soft(5, { ...en('center', 'title'), doc: '`title`: the detail stands small at the end of the title\'s own line, and the lines under it keep the row\'s whole width (a message\'s time); `center` (the default): beside them all' }),
      badgeTone: soft(5, { ...tok('tone'), doc: 'the badge\'s own colour (absent: `tone`)' }),
      marks: soft(5, { ...arr(obj({ icon: tok('icon'), tone: tok('tone'), label: S })), doc: 'small glyphs at the end of the title, at most 4 (has a file, starred, muted); each `label` is read out' }),
      chips: soft(5, { ...arr(obj({ text: S, tone: tok('tone') })), doc: 'labels in a line under the words, each in its own tone' }),
      live: soft(6, { ...en('work', 'agent', 'needs'), doc: 'the live mark in the margin before the row, in place of the unread dot: `work` something works on it, `agent` the same in the agents\' colour, `needs` it waits for the person. The words of the row say it too; VoiceOver says "working" or "needs you"' }),
      picture: soft(7, { ...obj({ src: { ...S, doc: 'a picture of the tile\'s own, as an image\'s src' }, low: { ...S, doc: 'a small copy, by `src`\'s rules: drawn instead of it (`src` only when `low` can\'t be loaded). Give one where `src` is a photograph' } }),
        doc: 'a small square picture in place of `icon` (a file, a product): as wide as an icon\'s column in a row of one line, larger in one of two or three; grey until it is there, `icon` in the square when it can\'t be loaded, or when it is `{}` (a row among others with pictures, so the titles line up). Not `avatar`, which is whom a row is from: round, and initials where it has no picture' }) },
    events: { tap: {}, done: since(2, DONE) }, children: ANY },
  actions: { rev: 4, group: 'structure', doc: "a row's swipe actions and context menu; a row may have one per `edge`",
    props: { edge: since(2, { ...en('trailing', 'leading'), doc: 'the edge its swipe actions come from: trailing (the default) or leading' }),
      full: since(2, { ...B, doc: 'a full swipe runs the first button' }),
      menu: soft(3, { ...en('button', 'press', 'foot'), enumSince: { foot: 4 }, doc: 'how the menu opens: `button` (the default) a button at the row\'s end, and a long press; `press` a long press alone, so the row (or the message) keeps the width; `foot`, under a message: its first buttons (4 at most) stand as quiet glyphs in a line under it, after its `meta`, and all of them open by a long press (`place="menu"` keeps one for the menu alone). VoiceOver has the actions either way' }) },
    events: {}, children: { ...only('button', 'menu', 'divider'), since: { menu: 3, divider: 3 } } },
  disclosure: { rev: 1, group: 'structure', doc: 'a collapsible group',
    props: { title: S, open: B }, events: { toggle: { payload: { open: 'bool' }, ...reports('open') } },
    children: ANY },
  tabs: { rev: 1, group: 'structure', doc: 'segmented tabs; only the selected tab is materialized',
    props: { selected: S, style: en('segmented', 'bar') },
    events: { change: { payload: { key: 'string' }, ...reports('selected', 'key') } },
    children: { only: ['tab'], lazy: 'selected' } },
  tab: { rev: 1, group: 'structure', doc: 'one tab of tabs; `key` is a prop here (it does not key the node)',
    props: { key: S, title: S, icon: tok('icon'), badge: S }, events: {}, children: ANY },
  sheet: { rev: 3, group: 'structure', doc: 'a modal sheet; a sheet among its children presents over it',
    props: { open: B, title: S,
      detents: { type: ['string', 'array'], enum: ['medium', 'large', 'full', 'fit'], enumSince: { full: 2, fit: 3 },
        of: { ...en('medium', 'large', 'full', 'fit'), enumSince: { full: 2, fit: 3 } },
        doc: '`full` covers the whole screen (no swipe to dismiss: give it a way out); `fit`: as tall as what it holds' },
      hold: soft(3, { ...B, doc: 'a swipe down (or a tap outside) doesn\'t close it but reports `attempt`: there is something unsaved. Ask with `xbin.native.choose`, then close it yourself' }),
      edge: { ...en('bottom', 'leading'), doc: 'where it comes from: bottom (a sheet, the default) or leading (a drawer over the screen — a conversation list)' } },
    events: { dismiss: { reports: { prop: 'open', value: false } }, attempt: soft(3, { doc: 'the person tried to close a sheet that holds' }) }, children: ANY },
  split: { rev: 3, group: 'structure', doc: 'list/detail: exactly two children; two columns when regular, a list with the detail pushed over it when compact',
    props: { prefer: en('auto', 'single'),
      halves: since(3, { ...B, doc: 'regular width: the two columns share the width equally (a document beside its conversation) instead of a list column beside the detail — the second keeps at least 480 pt, so on a narrower regular width (an iPad in portrait) it gets more; on an open iPhone Duo one each side of the hinge; compact: as without' }),
      detail: since(2, { ...B, doc: 'compact width: the detail is pushed over the list (Back reports `close`); regular: both show' }),
      columns: since(2, { ...en('auto', 'all', 'detail'), doc: 'regular width: both columns (auto, all) or the detail alone (the list behind the bar\'s sidebar button)' }) },
    events: { close: since(2, { reports: { prop: 'detail', value: false } }),
      columns: since(2, { payload: { value: 'string' }, ...reports('columns', 'value') }) },
    children: { any: true, min: 2, max: 2 } },
  pager: { rev: 1, group: 'structure', doc: 'its children side by side, one at a time, swiped (pictures, steps, one message after another)',
    props: { selected: { ...S, doc: 'the key of the child in front (its key=)' }, style: { ...en('page', 'cards'), doc: '`page` (the default): the whole width each; `cards`: the next one shows at the edge' },
      dots: { ...B, doc: 'dots under it, one for each child (default: up to 10 children)' }, height: { ...tok('height'), doc: 'its height; absent: as tall as the child in front, or the rest of a `scroll` screen it is alone in' } },
    events: { change: { payload: { key: 'string' }, ...reports('selected', 'key') } }, children: ANY },
  spacer: { rev: 1, group: 'structure', props: {}, events: {}, children: NONE },
  divider: { rev: 1, group: 'structure', props: {}, events: {}, children: NONE },

  // ── 8.2 content ───────────────────────────────────────────────────────────
  text: { rev: 3, group: 'content', doc: 'verbatim text (never parsed as markup)', text: 'text',
    props: { text: S, style: tok('type'), tone: tok('tone'), mono: B, selectable: B, lines: N,
      links: soft(2, { ...B, doc: 'web addresses, mail addresses and phone numbers in it are links, found by the app; a tap reports `link` and opens as a markdown link does' }),
      selectionMenu: SELECTION_MENU(2), highlights: HIGHLIGHTS(3), marks: MARKS },
    events: { link: soft(2, { payload: { href: 'string' } }), selection: SELECTION(2), highlight: HIGHLIGHT(3) }, children: NONE },
  markdown: { rev: 3, group: 'content', doc: 'markdown; the runtime lexes `source` into `tokens`',
    props: { source: { ...S, doc: 'lexed by the runtime; the wire carries tokens instead' },
      streaming: B, tokens: { type: 'array', runtime: true, doc: 'native/spec/tree.md "Markdown tokens"' },
      selectable: soft(2, { ...B, doc: 'its text can be selected, across paragraphs, and copied' }), selectionMenu: SELECTION_MENU(2), highlights: HIGHLIGHTS(3) },
    events: { link: { payload: { href: 'string' } }, selection: SELECTION(2), highlight: HIGHLIGHT(3) }, children: NONE },
  edits: { rev: 1, group: 'content', doc: 'a suggested rewrite, word by word: what goes is struck out, what comes is marked, and each change is accepted or rejected (Previous, Next, Reject, Accept under the text)',
    props: { before: { ...S, doc: 'the text as it is' }, after: { ...S, doc: 'the text as suggested' },
      parts: { type: 'array', runtime: true, doc: 'native/spec/tree.md "Edits"' },
      decisions: { ...arr(en('open', 'accept', 'reject')), doc: 'by change, in reading order (absent or short: open)' }, disabled: B },
    events: { decide: { payload: { decisions: 'json', text: 'string', open: 'number' }, ...reports('decisions'),
      doc: 'a change was decided: `text` is the whole text by the decisions so far, a change still open left as it was; `open` how many are' } }, children: NONE },
  image: { rev: 2, group: 'content', doc: 'a tile-relative or data: (≤ 256 KiB) image, loaded by the app',
    props: { src: S, alt: S, aspect: en('fit', 'fill'), height: tok('height'), preview: B,
      w: soft(2, { ...N, doc: 'the picture\'s own width in pixels, with `h`: without a `height` its box is of that shape before it loads, as wide as there is room and never wider than `w` points' }),
      h: soft(2, { ...N, doc: 'the picture\'s own height in pixels' }),
      low: soft(2, { ...S, doc: 'a small copy, by `src`\'s rules: drawn in the box, enlarged, until `src` is there and takes its place; it stays when `src` can\'t be loaded' }) },
    events: { tap: {} }, children: NONE },
  files: { rev: 1, group: 'content', doc: 'files of the tile\'s: name, kind, size. A tap opens one in the app\'s viewer (PDF, office files, pictures, sound, film, text), a swipe there goes to the next, a long press shares or saves',
    props: { files: { ...arr(obj({ id: S, name: S, mime: S, src: { ...S, doc: 'a file of the tile\'s own, as an image\'s src: loaded with its frame token when it is opened' },
      size: { ...N, doc: 'bytes; the app words them' }, w: { ...N, doc: 'a picture\'s own width in pixels' }, h: { ...N, doc: 'a picture\'s own height in pixels' },
      low: { ...S, doc: 'a small copy of a picture, drawn in the list' }, progress: { ...N, doc: '0 to 1 while it is uploaded' }, error: { ...S, doc: 'why it failed' } })), doc: 'in order' },
      style: { ...en('list', 'chips', 'grid'), doc: '`list` (the default) a row each; `chips` a line of them; `grid` square thumbnails' } },
    events: { open: { payload: { id: 'string' }, doc: 'with a listener a tap is the tile\'s to answer; without, the app opens the file' },
      remove: { payload: { id: 'string' }, doc: 'with a listener each file has a remove button' } }, children: NONE },
  player: { rev: 1, group: 'content', doc: 'sound or film of the tile\'s own: play and pause, where it is, how fast; film goes full screen',
    props: { src: { ...S, doc: 'a file of the tile\'s own, as an image\'s src' }, kind: { ...en('audio', 'video'), doc: 'default audio' }, title: S,
      poster: { ...S, doc: 'video: a picture until it plays' }, w: { ...N, doc: 'video: its width in pixels' }, h: { ...N, doc: 'video: its height in pixels' },
      duration: { ...N, doc: 'seconds, shown before it is loaded' } },
    events: { ended: {} }, children: NONE },
  map: { rev: 1, group: 'content', doc: 'places on a map (Apple Maps\' tiles: what is shown is asked of Apple)',
    props: { markers: { ...arr(obj({ id: S, lat: N, lon: N, title: S, icon: tok('icon'), tone: tok('tone') })), doc: 'the places; the map shows them all' },
      height: { ...tok('height'), doc: 'default m' }, interactive: { ...B, doc: 'it can be moved and zoomed (default: a still picture)' } },
    events: { tap: { payload: { id: 'string' }, doc: 'a place was tapped; without a listener its title offers directions' } }, children: NONE },
  icon: { rev: 1, group: 'content', props: { name: tok('icon'), tone: tok('tone') }, events: {}, children: NONE },
  badge: { rev: 1, group: 'content', text: 'text',
    props: { text: S, tone: tok('tone'), pulse: B }, events: {}, children: NONE },
  notice: { rev: 2, group: 'content', doc: 'an inset banner',
    props: { tone: tok('noticeTone'), title: S, text: S },
    events: { tap: soft(2, {}), dismiss: soft(2, { doc: 'with a listener it has a close button' }) }, children: { ...only('button'), since: { button: 2 } } },
  progress: { rev: 1, group: 'content', doc: 'value 0…1, or absent for indeterminate',
    props: { value: N, label: S }, events: {}, children: NONE },
  chart: { rev: 1, group: 'content',
    props: { kind: { ...en('line', 'bar', 'area', 'spark', 'donut', 'stackedBar'),
      features: { area: 'chart.area', donut: 'chart.donut', stackedBar: 'chart.stackedBar' },
      doc: '`donut`: the first series\' points are its slices, `[label, value]`; `stackedBar`: a bar per x (category), one segment per series' },
      series: arr(obj({ name: S, points: arr({ type: 'array', of: { type: ['number', 'string'] } }) })),
      x: en('time', 'number', 'category'), y: en('number', 'bytes', 'percent'), height: tok('height') },
    events: {}, children: NONE },
  code: { rev: 1, group: 'content', doc: 'monospaced text with horizontal scroll', text: 'text',
    props: { text: S, copy: B, wrap: B }, events: {}, children: NONE },
  empty: { rev: 2, group: 'content', doc: 'an empty state',
    props: { icon: tok('icon'), title: S, text: S }, events: {}, children: { ...only('button'), since: { button: 2 } } },

  // ── 8.3 controls ──────────────────────────────────────────────────────────
  button: { rev: 6, group: 'control', text: 'label',
    props: { label: S, icon: tok('icon'), role: en('primary', 'secondary', 'destructive', 'plain'),
      disabled: B, busy: B, confirm: obj({ title: S, message: S, label: S, destructive: B }),
      copy: { ...S, doc: 'copied natively on tap (no round trip)' },
      copyFormat: since(2, { ...en('text', 'markdown'), doc: '`markdown`: `copy` is a message\'s Markdown source, put on the pasteboard as it is, as plain text only, so a paste anywhere is the markdown (a message\'s Copy as Markdown; the app also draws a message\'s one copy action as a button by it, "Copied" after a tap); until 2026-12-16 it was put as rich text (HTML) beside its plain text; `text` (the default): as it is' }),
      style: since(3, { ...en('filled', 'tinted', 'bordered', 'plain'), doc: 'the button\'s look, whatever its place: `filled` the role\'s colour, `tinted` its tint, `bordered` a line round it, `plain` its words alone; absent: as its place draws it (rev 2)' }),
      size: since(3, { ...en('s', 'm'), doc: '`s` a compact button (a card\'s row of small actions); `m` (the default) the regular size' }),
      action: since(3, ACTION),
      labelAt: soft(4, { ...AT, doc: 'the moment the label\'s `{time}` stands for, formatted by the app in the reader\'s locale ("Hold {time}" → "Hold 14:30"; an app before rev 4 shows the runtime\'s words for it, fixed when rendered)' }),
      labelFormat: soft(4, { ...en(...FORMATS), doc: 'how `labelAt` reads (default time)' }),
      hour12: HOUR12(4, 'the clock `labelAt` reads on'),
      gauge: soft(5, { ...obj({ value: { ...N, doc: 'how full, 0 to 1' },
        tone: { ...tok('tone'), doc: 'its colour (absent: accent, warn from 0.7, danger from 0.9)' } }),
      doc: 'a ring in place of its icon, filled as far as what the button is about is used up (an agent\'s context); the label says what it measures and how much, and is read out: in a bar and a composer\'s row the ring stands alone' }),
      spoken: soft(5, { ...S, doc: 'what VoiceOver says in place of the label, where the label is a value beside an icon ("14" with a plug: "Scope: 14 tiles connected")' }),
      tone: soft(6, { ...tok('tone'), doc: 'its colour: a swipe\'s plate, a filled or tinted button, the words of the others (a `destructive` one stays danger)' }),
      place: soft(6, { ...en('both', 'swipe', 'menu'), doc: 'in a row\'s `actions`: `swipe` a swipe alone, `menu` the long-press menu alone, `both` (the default)' }),
      shortcut: soft(6, { ...S, doc: 'its keys on a hardware keyboard: `cmd`, `shift`, `alt`, `ctrl` and one key, joined by + (`cmd+r`, `cmd+shift+d`, `cmd+return`, `delete`, `escape`, `up`); shown while ⌘ is held. On an iPad `tab`, the arrows, `space` and `return` by themselves may go to the system\'s own keyboard focus instead' }),
      attach: since(6, { ...obj({ method: S, path: S, accept: S, multiple: { ...B, doc: 'more than one at a time (default true)' },
        from: { ...arr(en('photos', 'camera', 'files', 'scan')), doc: 'where from (default photos, camera, files); `scan`: paper, through the camera, as a PDF' } }),
      doc: 'a tap picks files and the app uploads each to this path of the tile\'s own, by the rules of a composer\'s `upload`; each reports `uploaded`' }) },
    events: { tap: {}, done: since(3, DONE), uploaded: since(6, { payload: { name: 'string', response: 'json' }, doc: 'a file of `attach` was uploaded: the backend\'s answer' }) }, children: NONE },
  toggle: { rev: 3, group: 'control', props: { label: S, value: B, disabled: B, action: since(2, VALUE_ACTION), tip: TIP(3) },
    events: { change: { payload: { value: 'bool' }, ...reports('value') }, done: since(2, DONE) }, children: NONE },
  field: { rev: 4, group: 'control', doc: 'a text field; app-owned while focused',
    props: { label: S, value: S,
      kind: { ...en('text', 'secure', 'number', 'email', 'url', 'multiline', 'search', 'date', 'time', 'datetime', 'tel', 'code', 'color'),
        enumSince: { datetime: 3, tel: 3, code: 3, color: 3 },
        doc: '`datetime` a day and a time (`2026-12-25T14:30`, no zone); `code` a one-time code, offered from Messages; `color` a colour as data, six hex digits after a hash' },
      placeholder: S, hint: S, error: S, disabled: B,
      submit: { ...S, doc: 'the return-key label (go, send, done, search, next)' }, tip: TIP(2),
      inline: soft(2, { ...B, doc: 'the label and the value on one line, the value at its end (a number, a short word); at the largest text sizes one under the other. Not for `multiline`' }),
      focus: FOCUS(3),
      caret: soft(3, { ...en('end', 'start', 'all'), doc: 'where `focus` puts the caret: at the end (the default), the start (a reply above the quoted text), or all of it selected' }),
      align: soft(3, { ...en('start', 'end'), doc: '`inline`: where the value stands: at the line\'s end (the default), or right after the label (a letter\'s "Subject")' }),
      plain: soft(3, { ...B, doc: 'no box round it (a page to write on)' }),
      minLines: soft(3, { ...N, doc: '`multiline`: as tall as this many lines at least (default 3)' }),
      maxLines: soft(3, { ...N, doc: '`multiline`: scrolls inside itself past this many (default 8); 0: grows with the text' }),
      format: soft(3, { ...en('plain', 'markdown'), doc: '`multiline`: `markdown` puts a bar over the keyboard (bold, italic, strike, link, list, numbers, quote, code) that writes the marks round what is selected; the value is markdown' }),
      insert: soft(3, { ...obj({ id: S, text: S, after: soft(4, { ...S, doc: 'put in behind the caret, or behind what is selected (a closing bracket: `text` "(", `after` ")")' }) }), doc: 'puts `text` in at the caret whenever `id` changes (a snippet, an emoji); reported as `input`' }),
      suggestions: soft(3, SUGGESTIONS('offered under it while it has the caret; a choice sets the value (`input`, `change`) and reports `suggestion`')),
      autofill: soft(3, { ...en('none', 'name', 'email', 'tel', 'address', 'organization', 'username', 'password', 'new-password', 'one-time-code', 'url'), doc: 'what the keyboard may fill in' }),
      capitalize: soft(3, { ...en('none', 'words', 'sentences', 'characters'), doc: 'default: sentences for `text` and `multiline`, else none' }),
      correct: soft(3, { ...B, doc: 'false: no autocorrection (names, codes)' }),
      clear: soft(3, { ...B, doc: 'a button in it empties it' }),
      max: soft(3, { ...N, doc: 'characters at most; the count shows from four fifths of it' }),
      from: soft(3, { ...S, doc: '`date`, `datetime`, `time`: the earliest, in the value\'s form' }),
      to: soft(3, { ...S, doc: 'the latest' }),
      calendar: soft(3, { ...B, doc: '`date`, `datetime`: the month drawn in place' }),
      month: soft(4, { ...S, doc: '`calendar`: the month shown (`2026-12`; default the value\'s, else this one). Set it to turn there; a `value` you set in another month turns there by itself' }),
      days: soft(4, { ...arr(obj({ day: { ...S, doc: '`2026-12-26`' }, count: { ...N, doc: 'how many (default 1; 0: no mark)' }, tone: { ...tok('tone'), doc: 'default accent' },
        label: { ...S, doc: 'read out after the day ("3 events"; absent: the count)' } })), doc: '`calendar`: what is on, as one to three dots under each day; a day named twice has the dots of both' }),
      mono: soft(4, { ...B, doc: '`text`, `multiline`: what is written is code or an expression: fixed-width type, no corrections, predictions or capitals, quotes and dashes as typed; in `multiline` Return keeps the line\'s indentation. Keys (Tab, brackets) go in its `toolbar`' }) },
    events: { input: { payload: { value: 'string' }, ...reports('value') },
      change: { payload: { value: 'string' }, ...reports('value') },
      submit: { payload: { value: 'string' }, ...reports('value') },
      focus: FOCUSED(3), suggestion: soft(3, { payload: { value: 'string' } }),
      month: soft(4, { payload: { value: 'string' }, ...reports('month', 'value'), doc: '`calendar`: another month is shown, turned to by the person or by your `value`: its `days` are wanted. Not said of the first one' }) },
    children: { ...only('toolbar'), since: { toolbar: 3 } } },
  tokenfield: { rev: 1, group: 'control', doc: 'a field that holds things, not words: the people a letter goes to, labels',
    props: { label: { ...S, doc: 'before them, on the same line ("To")' },
      value: { ...arr(obj({ id: S, text: S, detail: { ...S, doc: 'said when it is tapped, and read out (the address behind a name)' }, icon: tok('icon'),
        avatar: PERSON('whom it is'), tone: { ...tok('tone'), doc: '`danger`: it can\'t stand (not an address)' } })), doc: 'what it holds: yours to change on `add` and `remove`' },
      query: { ...S, doc: 'what is being typed' }, placeholder: S, kind: { ...en('text', 'email', 'tel'), doc: 'the keyboard, and what is taken apart in a paste (default text)' },
      suggestions: SUGGESTIONS('offered under it while something is typed; a choice reports `add` with its `value`'),
      contacts: { ...en('email', 'tel'), doc: 'a button opens the person\'s contacts (the system\'s own list: the tile gets who is chosen, and nothing else)' },
      hint: S, error: S, disabled: B, focus: FOCUS_TOKEN },
    events: { input: { payload: { value: 'string' }, ...reports('query', 'value') },
      add: { payload: { text: 'string', name: 'string', value: 'string' }, doc: 'one more: typed and ended (return, a comma, a semicolon, leaving the field), pasted (one event each), a suggestion (`value`), a contact (`name`)' },
      remove: { payload: { id: 'string' } }, tap: { payload: { id: 'string' } },
      focus: { payload: { value: 'bool' } } }, children: NONE },
  picker: { rev: 4, group: 'control',
    props: { label: S, value: scalar, options: arr(obj({ value: scalar, label: S, icon: tok('icon'),
      detail: soft(4, { ...S, doc: 'a quiet line under it (`sheet`, `inline`)' }), badge: soft(4, { ...S, doc: 'a count beside it (`chips`)' }),
      tone: soft(4, tok('tone')), section: soft(4, { ...S, doc: 'the heading it stands under (`sheet`, `menu`)' }) })),
      style: { ...en('menu', 'segmented', 'inline', 'chips', 'sheet', 'wheel'), enumSince: { chips: 4, sheet: 4, wheel: 4 },
        doc: '`chips` a line that scrolls sideways (a list\'s filters); `sheet` a row that opens a list with a search (many options); `wheel` a drum' },
      multiple: since(4, { ...B, doc: '`chips`, `sheet`, `inline`: any number of them, in `values`' }),
      values: since(4, { ...arr(scalar), doc: '`multiple`: the chosen ones' }),
      action: since(2, VALUE_ACTION), tip: TIP(3) },
    events: { change: { payload: { value: 'json' }, ...reports('value') }, done: since(2, DONE),
      select: since(4, { payload: { values: 'json' }, ...reports('values'), doc: '`multiple`: the chosen ones changed' }) }, children: NONE },
  menu: { rev: 3, group: 'control', doc: 'a pull-down; its buttons fire, a menu inside it is a submenu',
    props: { label: S, icon: tok('icon'),
      style: soft(3, { ...en('filled', 'tinted', 'bordered', 'plain'), doc: 'as a button\'s' }), role: soft(3, { ...en('primary', 'secondary'), doc: 'as a button\'s' }), disabled: soft(3, B) },
    events: { tap: since(3, { doc: 'with a listener a tap is a button\'s and the menu opens on a long press (Send; held: Send later)' }) },
    children: { only: ['button', 'divider', 'menu', 'picker', 'toggle'], since: { menu: 2, picker: 3, toggle: 3 } } },

  // ── 8.4 the chat family ───────────────────────────────────────────────────
  transcript: { rev: 5, group: 'chat', doc: 'a chat transcript (stick to bottom with follow)',
    props: { follow: B, older: B, ...SCROLL,
      empty: since(3, { ...obj({ title: S, text: S, lists: arr(obj({ title: S, items: arr(S) })), suggestionsTitle: S,
        suggestions: arr(obj({ id: S, kind: S, text: S })) }),
      doc: 'what a transcript with no children shows: a heading, a sentence, short titled lists, and suggestions (each a kind in small caps and a line) that report `suggestion` — fill your composer with it' }),
      latest: soft(5, { ...obj({ count: { ...N, doc: 'how many came since: on the button (absent or 0: the arrow alone)' } }), doc: 'the reader is away from the end: a round button over the transcript\'s end, whose tap reports `latest`. For a tile that keeps a window of its rows; a `follow` transcript that holds all of them has the app\'s own' }) },
    events: { more: {}, scrolled: { payload: { atBottom: 'bool' } }, ...EDGE,
      suggestion: since(3, { payload: { id: 'string' } }), latest: soft(5, {}) },
    // (`stack`: a line of words with a small button. No `since`: every app has drawn it here, a transcript's children being any node to it)
    children: { only: ['message', 'thinking', 'toolcard', 'approval', 'question', 'plan', 'diff',
      'activity', 'step', 'notice', 'text', 'markdown', 'image', 'progress', 'stack', 'card', 'request', 'session', 'separator', 'files', 'player', 'edits', 'steps'],
    since: { card: 3, request: 3, session: 3, separator: 4, files: 4, player: 4, edits: 4, steps: 5 } } },
  steps: { rev: 1, group: 'chat', doc: 'what was done on the way to an answer, folded to one line: while it goes on, the live mark, what it is at now and the newest of its steps; afterwards how long it took and how many there were. A tap opens it in place',
    props: { title: { ...S, doc: 'what it is at ("Reading 4 files"), afterwards what it was ("Worked for 2 min")' }, detail: { ...S, doc: 'at the line\'s end, quieter ("12 steps")' },
      at: { ...AT, doc: 'when it began: the app counts the time at the line\'s end while it is live' }, live: { ...en('work', 'agent', 'needs'), doc: 'as `row` `live`, at the line\'s start' },
      tone: { ...tok('tone'), doc: 'of the line when something went wrong (danger) or was stopped (warn)' }, open: B,
      peek: { ...N, doc: 'how many of its newest children show under the line while it is live and folded, 0 to 3 (default 1)' }, muted: MUTED_NOW },
    events: { toggle: { payload: { open: 'bool' }, ...reports('open') } },
    children: only('toolcard', 'thinking', 'step', 'message', 'markdown', 'text', 'notice', 'image', 'stack', 'files', 'card', 'steps') },
  message: { rev: 6, group: 'chat',
    props: { role: en('user', 'assistant', 'system'), sender: S, text: S, markdown: B, streaming: B,
      time: { type: ['string', 'number'] }, queued: B,
      files: arr(obj({ name: S, mime: S, src: S, w: soft(3, { ...N, doc: 'an image\'s own width in pixels, with `h`: its thumbnail\'s box is made from them before it loads' }),
        h: soft(3, { ...N, doc: 'an image\'s own height in pixels' }) })),
      tokens: { type: 'array', runtime: true, doc: 'added by the runtime when markdown is set' }, muted: MUTED,
      avatar: soft(4, PERSON('whom another\'s message (`assistant`) is from, beside its bubble — it is drawn in one then; a sender\'s messages in a row show it once, by the last')),
      status: soft(4, { ...en('sending', 'sent', 'delivered', 'read', 'failed'), doc: 'what became of the person\'s own message, a quiet word under it; `failed` offers Try again, which reports `retry`' }),
      quote: soft(4, { ...obj({ sender: S, text: S }), doc: 'what it answers, a line over its words; a tap reports `quote`' }),
      reactions: soft(4, { ...arr(obj({ emoji: S, count: N, mine: B, label: { ...S, doc: 'who, read out' } })), doc: 'under the bubble; a tap reports `react`' }),
      emojis: soft(4, { ...arr(S), doc: 'the reactions a long press offers, at most 6; a choice reports `react`' }),
      links: soft(4, { ...B, doc: 'plain text: as `text` `links`' }), selectionMenu: SELECTION_MENU(4), highlights: HIGHLIGHTS(6), marks: MARKS,
      meta: soft(5, { ...S, doc: 'a quiet word in the line under it, before the glyphs of `actions menu="foot"`: how long the answer took' }) },
    events: { tap: {}, link: { payload: { href: 'string' } }, quote: soft(4, {}), react: soft(4, { payload: { emoji: 'string' } }), retry: soft(4, {}),
      reply: soft(4, { doc: 'with a listener a swipe to the right answers it, and its menu has Reply first' }),
      file: soft(4, { payload: { index: 'number' }, doc: 'with a listener a tap on a file is the tile\'s to answer; without, the app opens it' }), selection: SELECTION(4), highlight: HIGHLIGHT(6) }, children: only('actions') },
  thinking: { rev: 2, group: 'chat', props: { text: S, live: B, seconds: N, open: B, muted: MUTED },
    events: { toggle: { payload: { open: 'bool' }, ...reports('open') } }, children: NONE },
  toolcard: { rev: 3, group: 'chat',
    props: { title: S, icon: tok('icon'), family: S, state: en('writing', 'running', 'ok', 'error', 'canceled'),
      chips: arr(obj({ text: S, tone: tok('tone') })), open: B, muted: MUTED, live: LIVE,
      style: soft(3, { ...en('card', 'line'), doc: '`line`: one line without a frame (its icon, its title on one line, `detail` at the end, its state as a glyph only where it runs or failed), as a step among `steps` is; it opens in place, its content stepped in under it. `chips` show once it is open' }),
      detail: soft(3, { ...S, doc: 'at the end of a `line`, quieter: how long it took, how much came back' }) },
    events: { toggle: { payload: { open: 'bool' }, ...reports('open') }, open: {} },
    children: { ...only('code', 'text', 'diff', 'image', 'transcript', 'markdown', 'notice', 'steps', 'files'), since: { steps: 3, files: 3 } } },
  approval: { rev: 2, group: 'chat',
    props: { title: S, text: S, options: arr(obj({ id: S, label: S, kind: S })), note: S, feedback: B,
      settled: obj({ by: S, id: S }),
      icon: soft(2, { ...tok('icon'), doc: 'before the title: what kind of thing it asks for' }),
      code: soft(2, { ...S, doc: 'what would be run or written, as code: eight lines at most, a tap shows all of it' }) },
    events: { choose: { payload: { id: 'string', feedback: 'string' } } }, children: NONE },
  question: { rev: 2, group: 'chat',
    props: { title: S, schema: J, settled: J,
      style: since(2, { ...en('form', 'rows'), doc: '`rows`: a property with choices (`enum`, `oneOf`) draws them as full-width rows, one tap each, instead of a menu; `form` (the default): as rev 1' }),
      other: since(2, { ...J, doc: '`{<choice property>: <string property>}`: that string property is the free text riding on the choices ("Something else": its `title` the label, its `description` the placeholder) — typing in it clears the choice, choosing clears it; it is not drawn as a field of its own' }),
      paged: since(2, { ...B, doc: 'several questions: one a page ("1 of 2"), Back and Next at the bottom, submit on the last' }),
      submitLabel: since(2, { ...S, doc: 'the submit button\'s words (default: Submit — Answer with `style="rows"`)' }),
      skipLabel: since(2, { ...S, doc: 'the skip button\'s words (default: Skip); skipping is never an answer' }) },
    events: { submit: { payload: { content: 'json' } }, skip: {} }, children: NONE },
  plan: { rev: 2, group: 'chat',
    props: { entries: arr(obj({ text: S, status: en('pending', 'in_progress', 'completed') })),
      title: since(2, S), numbered: since(2, { ...B, doc: 'the entries are numbered steps' }),
      tags: since(2, { ...arr(obj({ text: S, icon: tok('icon'), tone: tok('tone') })), doc: 'a tag per entry, by position (what the step does or where it stands: "reads only", "asks you"); an item without `text` is no tag' }),
      note: since(2, { ...S, doc: 'a sentence under the entries' }), meta: since(2, { ...S, doc: 'a quiet line beside the title' }) },
    events: {}, children: NONE },
  diff: { rev: 2, group: 'chat',
    props: { files: arr(obj({ path: S, status: S, add: N, del: N })), patch: S,
      style: soft(2, { ...en('card', 'plain'), doc: '`plain`: the patch alone on the screen itself, edge to edge, without a frame (a file of a change as a page to read)' }),
      wrap: soft(2, { ...B, doc: 'long lines go on under their own start; without it the patch scrolls sideways' }),
      from: soft(2, { ...N, doc: 'the number of the patch\'s first line in the old file, with `to`: each line is numbered (as it is now; a line that went, as it was). For a patch without its @@ line; one that has it is numbered by that' }),
      to: soft(2, { ...N, doc: 'the number of its first line in the new file' }) },
    events: { 'open-file': { payload: { path: 'string' } } }, children: NONE },
  activity: { rev: 1, group: 'chat', props: { text: S, live: B }, events: {}, children: NONE },
  step: { rev: 1, group: 'chat', props: { glyph: S, text: S, tone: tok('tone') }, events: {}, children: NONE },
  dock: { rev: 1, group: 'chat', doc: 'a screen\'s child, over its composer (or at the screen\'s foot): what waits for the person — an approval, a question, the plan under way. It stays while the transcript scrolls and gives way to nothing but the keyboard; it takes half of the screen at most and scrolls in itself past that. An app without it: put its children at the transcript\'s end',
    props: { tone: { ...tok('tone'), doc: 'a rule along its top edge in this tone (warn: it waits for the person)' } }, events: {},
    children: only('approval', 'question', 'plan', 'notice', 'card', 'row', 'text', 'button', 'steps', 'request') },
  composer: { rev: 5, group: 'chat', doc: 'the message composer; attachments are uploaded by the app',
    props: { value: S, placeholder: S, busy: B, disabled: B,
      attachments: arr(obj({ id: S, name: S, mime: S, progress: N })), accept: S,
      upload: obj({ method: S, path: S }), slash: arr(obj({ name: S, hint: S, description: S })),
      context: since(2, { ...arr(obj({ id: S, label: S, icon: tok('icon'), tone: tok('tone') })), doc: 'what the next message is about, as chips in the box ("About Orders"): a tap reports `context`, its remove button `remove-context`' }),
      replies: since(2, { ...arr(obj({ id: S, label: S })), doc: 'quick replies in a row above the box (they scroll sideways and stay with the keyboard down): a tap reports `reply`' }),
      hint: since(2, { ...S, doc: 'a quiet line under the box' }), focus: FOCUS(4),
      style: soft(5, { ...en('bar', 'box'), doc: '`box`: one box over the transcript\'s end, and everything in it: chips and files, the text, and at its foot the +, the `toolbar`\'s items (they scroll sideways), the mic and Send; nothing else under or beside it. While nobody writes in it and nothing is written it is one line, the controls beside the words. While `busy`, Stop stands before Send, which sends all the same: queue it, or pass it on. `bar` (the default): the parts beside and under the field' }),
      dictate: soft(5, { ...B, doc: 'a mic where Send is while the draft is empty: what is said becomes text on the device, by the app, and goes into the draft. The tile hears the words when the person has accepted them, as if typed, and never any sound' }) },
    events: { focus: FOCUSED(4), input: { payload: { value: 'string' }, ...reports('value') },
      send: { payload: { value: 'string' }, ...reports('value') }, stop: {},
      uploaded: { payload: { name: 'string', response: 'json' } }, remove: { payload: { id: 'string' } },
      context: since(2, { payload: { id: 'string' } }), 'remove-context': since(2, { payload: { id: 'string' } }),
      reply: since(2, { payload: { id: 'string' } }) },
    children: { only: ['button', 'toolbar'], since: { toolbar: 3 } } },
  // D233 — the workspace agent's conversation (docs/native.md §The workspace agent's nodes)
  card: { rev: 2, group: 'chat', doc: 'a card of the tile\'s own in a transcript: a title, then text, fields and rows, its buttons in a row at the bottom',
    props: { title: S, subtitle: S, icon: tok('icon'), tone: tok('noticeTone'), badge: S,
      note: { ...S, doc: 'a quiet sentence above the buttons' }, muted: MUTED, live: LIVE },
    events: {}, children: only('text', 'markdown', 'field', 'picker', 'toggle', 'button', 'notice', 'row', 'step', 'badge') },
  connection: { rev: 1, group: 'chat', doc: 'the line that says what a conversation is connected to, above its transcript; a tap is the tile\'s to answer (its scope panel)',
    props: { connected: { ...S, doc: 'what is connected ("14 tiles in 3 orgs")' },
      not: { ...S, doc: 'what is not ("6 not connected"); absent: nothing is left out' },
      model: S, private: { ...B, doc: 'the model is marked private' },
      label: { ...S, doc: 'the whole line as one sentence, for VoiceOver' }, disabled: B },
    events: { tap: {}, model: {} }, children: NONE },
  request: { rev: 3, group: 'chat', doc: 'an approval request of the person\'s workspace agent, by id. THE APP draws it — what waits, for which tile, what came of it, and Review… — from xbind\'s own reading of the request, and presents its own sheet; a tile names the id and nothing else',
    props: { id: S, kind: en('call', 'session', 'template', 'changeset'),
      dock: since(2, { ...B, doc: 'a screen\'s child, docked above its composer where the input is (D302): the app draws what waits there — compact, with Review… and a way to set it aside; while `busy`, shown the same with its Review… waiting (D381) — and it decides nothing by itself' }),
      more: since(2, { ...N, doc: 'docked: how many more wait in the conversation besides it' }),
      busy: since(2, { ...B, doc: 'docked: the turn that filed it is still running (an earlier turn\'s filing never carries it) — the app shows it with Review… disabled under xbin\'s line why and when ("Available when your agent finishes its turn", D381), alive once `busy` is gone, a moment later; an app from before D381 shows its quiet form' }),
      docked: since(2, { ...B, doc: 'in a transcript: this is the request docked above the composer — the app draws it as a quiet line with no button of its own (the dock is where it is reviewed)' }),
      muted: MUTED_APP(3) },
    events: {}, children: NONE },
  session: { rev: 2, group: 'chat', doc: 'a tile agent\'s session, by id. THE APP draws it — the tile, the coding agent, its status and last line — from xbind\'s session directory; Open (Answer when it waits for the person) goes to the app\'s own agent screen',
    props: { id: S, tile: { ...S, doc: 'the tile it runs in (named while the session is being looked up)' }, muted: MUTED_APP(2) },
    events: {}, children: NONE },

  // ── the control kit (D350): cards and dense screens ───────────────────────
  grid: { rev: 1, group: 'kit', doc: 'children in equal columns, row by row (stats side by side, a card\'s tiles)',
    props: { columns: { ...N, doc: '1 to 6 (default 2)' }, gap: { ...tok('gap'), doc: 'between cells, across and down (default s)' } },
    events: {}, children: ANY },
  group: { rev: 1, group: 'kit', doc: 'an inset panel: a quiet surface around related content inside a card or a screen',
    props: { title: { ...S, doc: 'a small heading inside the panel' }, tone: { ...tok('tone'), doc: 'a tinted panel (its tone\'s tint, a rule down the leading edge)' } },
    events: {}, children: ANY },
  stat: { rev: 2, group: 'kit', doc: 'a number that matters: its label, the value large with a unit, how it moved, a sparkline',
    props: { label: S, value: S, unit: S,
      valueTone: soft(2, { ...tok('tone'), doc: 'the value\'s colour ("Needs you 3" in warn); the words around it still say what it means' }),
      delta: { ...S, doc: 'how it moved, as the tile words it ("+12%", "−3")' },
      deltaTone: { ...tok('tone'), doc: 'the delta\'s colour (a rise is not always good: the tile says)' },
      trend: { ...en('up', 'down', 'flat'), doc: 'an arrow by the delta' },
      spark: { ...arr(N), doc: 'a few recent values: a sparkline under the value' },
      action: ACTION },
    events: { tap: {}, done: DONE }, children: NONE },
  kv: { rev: 1, group: 'kit', doc: 'label/value lines, aligned: a card\'s facts',
    props: { rows: arr(obj({ label: S, value: S, mono: B, tone: tok('tone'), action: ACTION })) },
    events: { tap: { payload: { index: 'number' } }, done: { payload: { index: 'number', status: 'number', ok: 'bool', body: 'json' } } },
    children: NONE },
  agenda: { rev: 1, group: 'kit', doc: 'a schedule: a line each — a muted time the app formats and keeps current, then the title, left-aligned, tappable',
    props: { rows: { ...arr(obj({ at: AT, format: { ...en(...FORMATS), doc: 'how `at` reads (default time)' },
      label: { ...S, doc: 'words before the time ("Tomorrow"), or instead of it without `at` ("All day")' },
      title: S, detail: { ...S, doc: 'a quiet line under the title (where, with whom)' }, tone: tok('tone'), action: ACTION })),
    doc: 'the lines: their times in one column as wide as the widest, the titles after it' },
      hour12: H12('the clock the times read on') },
    events: { tap: { payload: { index: 'number' } }, done: { payload: { index: 'number', status: 'number', ok: 'bool', body: 'json' } } },
    children: NONE },
  meter: { rev: 2, group: 'kit', doc: 'how full: a bar or a ring with its label and figure',
    props: { value: N, max: { ...N, doc: 'default 1' }, kind: { ...en('bar', 'ring'), doc: 'default bar' }, label: S,
      detail: { ...S, doc: 'the figure beside it (default: the percentage)' }, tone: { ...tok('tone'), doc: 'the fill (default accent)' },
      marks: soft(2, { ...arr(obj({ at: N, label: S })), doc: 'a tick on the bar at each value (`at`, of `max`), its label read out with the figure: a part of what is used, a limit' }) },
    events: {}, children: NONE },
  time: { rev: 3, group: 'kit', doc: 'a moment, formatted by the app in the reader\'s locale and kept current by it ("3 min ago" ticks without a render)',
    props: { at: AT,
      format: { ...en(...FORMATS, 'timer'), enumSince: { timer: 3 }, doc: 'default relative; `timer`: minutes and seconds to it, or since it ("4:59")' },
      style: tok('type'), tone: tok('tone'), hour12: HOUR12(2, 'the clock `time` and `datetime` read on') },
    events: {}, children: NONE },
  avatar: { rev: 1, group: 'kit', doc: 'a person or a thing: its picture, else its initials on its tint',
    props: { name: { ...S, doc: 'whose: its initials, and what VoiceOver reads' }, src: { ...S, doc: 'a picture of the tile\'s own, as an image\'s src' },
      size: { ...en('s', 'm', 'l'), doc: '24, 32 (the default) or 44 pt' }, tone: tok('tone') },
    events: {}, children: NONE },
  stepper: { rev: 1, group: 'kit', doc: 'a number set with − and + (a quantity, a limit)',
    props: { label: S, value: N, min: N, max: N, step: { ...N, doc: 'default 1' }, unit: { ...S, doc: 'after the value ("°C", "GB")' }, disabled: B, action: VALUE_ACTION },
    events: { change: { payload: { value: 'number' }, ...reports('value') }, done: DONE }, children: NONE },
  slider: { rev: 1, group: 'kit', doc: 'a number in a range, dragged; the change is reported when the finger lifts',
    props: { label: S, value: N, min: { ...N, doc: 'default 0' }, max: { ...N, doc: 'default 1' }, step: { ...N, doc: 'absent: any value' }, unit: S, disabled: B, action: VALUE_ACTION },
    events: { change: { payload: { value: 'number' }, ...reports('value') }, done: DONE }, children: NONE },
  skeleton: { rev: 1, group: 'kit', doc: 'the grey shape of content still loading — never a spinner (the house loading look, D313)',
    props: { kind: { ...en('text', 'row', 'stat', 'chart'), doc: 'default text' }, lines: { ...N, doc: 'text: how many lines (default 3)' } },
    events: {}, children: NONE },

  // ── 8.5 escape hatches ────────────────────────────────────────────────────
  terminal: { rev: 1, group: 'escape', doc: "a terminal on the tile's own pty WebSocket (tile-relative). Alone in a `scroll` screen (or under one line of `chips`: its tabs) it takes the whole of it and is typed into where it is, its keys over the keyboard; among other things it is a box that shows, and a tap opens it large",
    props: { src: S, title: S }, events: {}, children: NONE },
  canvas: { rev: 3, group: 'escape', doc: 'a WebView island: a tile page (src) or static no-script html',
    props: { src: S, html: S, height: tok('height'),
      fill: since(2, { ...B, doc: 'the island takes the rest of the screen (a document reader): its own page scrolls and pinch-zooms, and a `scroll` screen holding it no longer scrolls around it; `height` is ignored' }),
      zoom: since(2, { ...N, doc: 'the page\'s zoom, 1 = 100 % (0.5 to 3): its text and layout scale and reflow as a browser\'s zoom does; pinch zoom magnifies on top of it' }),
      fit: soft(3, { ...B, doc: 'the island is as tall as its page (up to 20,000 pt, then it scrolls) and a page wider than the screen is scaled down to it, so an original letter lies in the screen among the rest; `height` is what an older app draws, and what stands until the page is measured' }),
      images: soft(3, { ...en('none', 'web'), doc: '`html`: `web` loads pictures from https addresses too, without cookies or a referrer. Whoever serves one learns that it was opened, and from where: ask first' }),
      selectionMenu: SELECTION_MENU(3) },
    events: { selection: SELECTION(3), link: since(2, { payload: { href: 'string' }, doc: 'a link in `html` was tapped (it never navigates): `href` as the page resolves it — a URL with a scheme as is, else relative to the page (`out/report.pdf`, `#top`)' }) },
    children: NONE },
};

// Widgets (tree.md §13): a second, small tree a tile renders with widget()
// for a card on the app's screens — sent only to an app whose caps list the
// `feature` (a wire feature, not one of FEATURES: it is about the messages,
// not a primitive), drawn at a size class, from these primitives only.
export const WIDGET = {
  feature: 'widget',
  sizes: ['small', 'wide'],
  prims: ['stack', 'text', 'icon', 'badge', 'chart', 'progress', 'button', 'row'],
};

// Cards (D350, tree.md §15): the widget's rev 2 — a card of a mobile screen,
// drawn in its box ({span, rows, cols, width, height}) from a larger
// vocabulary: the widget's, the kit's and the controls that work in place.
// Only for an app whose caps list the wire feature `cards` (not `card`:
// supports('card') is the chat family's primitive); without it a
// widget keeps rev 1's list (another primitive of the old vocabulary is
// dropped with `widget-tag`, as before) and a kit primitive is `unsupported`
// (that app shows its standard card).
export const CARD = {
  feature: 'cards',
  prims: [...WIDGET.prims, 'grid', 'group', 'stat', 'kv', 'meter', 'time', 'avatar', 'stepper', 'slider', 'skeleton',
    'agenda',
    'toggle', 'picker', 'field', 'menu', 'divider', 'spacer', 'notice', 'image', 'empty', 'markdown'],
  rows: { min: 1, max: 8 },
  span: { min: 1, max: 12 },
};

export const VOCAB = { v: 1, tokens: TOKENS, icons: ICONS, features: FEATURES, prims: P, widget: WIDGET, card: CARD };

// The caps an app that supports everything in this vocabulary would send —
// the runtime's default when the app injected none (previews, node tests).
export function fullCaps() {
  const prims = {};
  for (const [name, p] of Object.entries(P)) prims[name] = p.rev;
  return { v: VOCAB.v, renderer: 'xb-native', app: null, prims, features: [...FEATURES] };
}
