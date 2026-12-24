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
 *
 * Schema (all plain JSON):
 *   prop:     {type: 'string'|'number'|'bool'|'json'|'array'|'object' | [types…],
 *              enum?: [...], token?: <tokens key>, of?: <prop>, shape?: {field: <prop>},
 *              since?: <rev>, soft?: true (a prop, or a field of a prop's shape:
 *              an app below `since` does without it), enumSince?: {<enum value>: <rev>},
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
export const FEATURES = ['chart.area', 'markdown.tables', 'chart.donut', 'chart.stackedBar', 'action.link'];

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
const MUTED_APP = (rev) => since(rev, { ...B, doc: 'drawn quieter, as `card`\'s `muted`: a decided card of a turn the agent now works from a summary of — no fill, its words in the secondary colours, its button and status colours as ever. One that still waits for the person is never quieted' });
const LIVE = since(2, { ...en('work', 'agent', 'needs'), doc: 'the live mark, beside the words that say the state and never instead of them: `work` a line that keeps moving along the top edge (work goes on for it), `agent` the same in the agents\' colour (a coding agent works on it), `needs` a warning rule down the leading edge on the warning tint (it waits for the person)' });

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
  link: { ...S, doc: 'an https page outside the workspace, opened in the system browser — https only, no user or password, at most 2048 characters; the app names its host before it leaves (needs the feature `action.link` and the grant `cap:open-links`)' },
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

const P = {
  // ── 8.1 structure and navigation ──────────────────────────────────────────
  fragment: { rev: 1, group: 'structure', runtime: true,
    doc: 'several top-level elements; no visual of its own (a nav with a sheet laid over it)',
    props: {}, events: {}, children: ANY },
  nav: { rev: 1, group: 'structure', doc: 'a navigation stack; the first screen is the root',
    props: {}, events: { pop: { payload: { depth: 'number' } } }, children: { only: ['screen'], min: 1 } },
  screen: { rev: 3, group: 'structure', doc: 'one screen: a list, a form or a scroll view with a title',
    props: { title: S, subtitle: S, style: en('list', 'form', 'scroll'), large: B, refreshable: B,
      search: { ...S, doc: 'the search query; present (even "") shows the search field' },
      refreshing: since(2, { ...B, doc: 'a refresh is under way: after `refresh` the app keeps its spinner until the tile sets this false (at most 60 s); without it the spinner ends after a moment' }),
      scopes: since(2, { ...arr(obj({ value: S, label: S })), doc: 'search scopes under the search field (shown while searching)' }),
      scope: since(2, { ...S, doc: 'the selected search scope (a `scopes` value)' }),
      suggestions: since(2, { ...arr(obj({ value: S, label: S, icon: tok('icon') })), doc: 'search suggestions under the field while it is focused; choosing one sets the query to its value and submits it' }) },
    events: { refresh: {}, search: { payload: { value: 'string' }, ...reports('search', 'value') }, appear: {},
      submit: since(2, { payload: { value: 'string' }, ...reports('search', 'value') }),
      scope: since(2, { payload: { value: 'string' }, ...reports('scope', 'value') }),
      title: since(3, { doc: 'the title is a control (it switches what the screen shows): a chevron after it, and a tap on it' }) },
    children: ANY },
  toolbar: { rev: 2, group: 'structure', doc: 'actions in the screen/sheet bar; a screen may have one per `place`',
    props: { place: since(2, { ...en('trailing', 'leading', 'bottom'), doc: 'where its items go: the bar\'s trailing end (the default), its leading end, or a bottom toolbar' }) },
    events: {}, children: only('button', 'menu', 'picker', 'badge') },
  section: { rev: 2, group: 'structure', doc: 'a titled group of rows, controls or content',
    props: { title: S, badge: S, footer: S, collapsible: B, collapsed: B, tip: TIP(2) },
    events: { toggle: { payload: { collapsed: 'bool' }, ...reports('collapsed') } }, children: ANY },
  stack: { rev: 1, group: 'structure', doc: 'a vertical or horizontal stack',
    props: { axis: en('v', 'h'), gap: tok('gap'), align: en('start', 'center', 'end'), wrap: B },
    events: {}, children: ANY },
  list: { rev: 2, group: 'structure', doc: 'a lazy list',
    props: { style: en('plain', 'inset', 'grouped'), ...SCROLL }, events: { more: {}, ...EDGE },
    children: only('row', 'section', 'empty', 'progress', 'notice') },
  row: { rev: 4, group: 'structure', doc: 'a list row; optional swipe/context actions and content',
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
      open: soft(4, { ...B, doc: 'a row of a tree that holds others: a caret before its icon, down while they show, and VoiceOver says expanded or collapsed. The tap is the tile\'s to answer: it adds or leaves out the rows' }) },
    events: { tap: {}, done: since(2, DONE) }, children: ANY },
  actions: { rev: 2, group: 'structure', doc: "a row's swipe actions and context menu; a row may have one per `edge`",
    props: { edge: since(2, { ...en('trailing', 'leading'), doc: 'the edge its swipe actions come from: trailing (the default) or leading' }),
      full: since(2, { ...B, doc: 'a full swipe runs the first button' }) },
    events: {}, children: only('button') },
  disclosure: { rev: 1, group: 'structure', doc: 'a collapsible group',
    props: { title: S, open: B }, events: { toggle: { payload: { open: 'bool' }, ...reports('open') } },
    children: ANY },
  tabs: { rev: 1, group: 'structure', doc: 'segmented tabs; only the selected tab is materialized',
    props: { selected: S, style: en('segmented', 'bar') },
    events: { change: { payload: { key: 'string' }, ...reports('selected', 'key') } },
    children: { only: ['tab'], lazy: 'selected' } },
  tab: { rev: 1, group: 'structure', doc: 'one tab of tabs; `key` is a prop here (it does not key the node)',
    props: { key: S, title: S, icon: tok('icon'), badge: S }, events: {}, children: ANY },
  sheet: { rev: 2, group: 'structure', doc: 'a modal sheet; a sheet among its children presents over it',
    props: { open: B, title: S,
      detents: { type: ['string', 'array'], enum: ['medium', 'large', 'full'], enumSince: { full: 2 },
        of: { ...en('medium', 'large', 'full'), enumSince: { full: 2 } },
        doc: '`full` covers the whole screen (no swipe to dismiss: give it a way out)' },
      edge: { ...en('bottom', 'leading'), doc: 'where it comes from: bottom (a sheet, the default) or leading (a drawer over the screen — a conversation list)' } },
    events: { dismiss: { reports: { prop: 'open', value: false } } }, children: ANY },
  split: { rev: 3, group: 'structure', doc: 'list/detail: exactly two children; two columns when regular, a list with the detail pushed over it when compact',
    props: { prefer: en('auto', 'single'),
      halves: since(3, { ...B, doc: 'regular width: the two columns share the width equally (a document beside its conversation) instead of a list column beside the detail — the second keeps at least 480 pt, so on a narrower regular width (an iPad in portrait) it gets more; on an open iPhone Duo one each side of the hinge; compact: as without' }),
      detail: since(2, { ...B, doc: 'compact width: the detail is pushed over the list (Back reports `close`); regular: both show' }),
      columns: since(2, { ...en('auto', 'all', 'detail'), doc: 'regular width: both columns (auto, all) or the detail alone (the list behind the bar\'s sidebar button)' }) },
    events: { close: since(2, { reports: { prop: 'detail', value: false } }),
      columns: since(2, { payload: { value: 'string' }, ...reports('columns', 'value') }) },
    children: { any: true, min: 2, max: 2 } },
  spacer: { rev: 1, group: 'structure', props: {}, events: {}, children: NONE },
  divider: { rev: 1, group: 'structure', props: {}, events: {}, children: NONE },

  // ── 8.2 content ───────────────────────────────────────────────────────────
  text: { rev: 1, group: 'content', doc: 'verbatim text (never parsed as markup)', text: 'text',
    props: { text: S, style: tok('type'), tone: tok('tone'), mono: B, selectable: B, lines: N },
    events: {}, children: NONE },
  markdown: { rev: 1, group: 'content', doc: 'markdown; the runtime lexes `source` into `tokens`',
    props: { source: { ...S, doc: 'lexed by the runtime; the wire carries tokens instead' },
      streaming: B, tokens: { type: 'array', runtime: true, doc: 'native/spec/tree.md "Markdown tokens"' } },
    events: { link: { payload: { href: 'string' } } }, children: NONE },
  image: { rev: 2, group: 'content', doc: 'a tile-relative or data: (≤ 256 KiB) image, loaded by the app',
    props: { src: S, alt: S, aspect: en('fit', 'fill'), height: tok('height'), preview: B,
      w: soft(2, { ...N, doc: 'the picture\'s own width in pixels, with `h`: without a `height` its box is of that shape before it loads, as wide as there is room and never wider than `w` points' }),
      h: soft(2, { ...N, doc: 'the picture\'s own height in pixels' }),
      low: soft(2, { ...S, doc: 'a small copy, by `src`\'s rules: drawn in the box, enlarged, until `src` is there and takes its place; it stays when `src` can\'t be loaded' }) },
    events: { tap: {} }, children: NONE },
  icon: { rev: 1, group: 'content', props: { name: tok('icon'), tone: tok('tone') }, events: {}, children: NONE },
  badge: { rev: 1, group: 'content', text: 'text',
    props: { text: S, tone: tok('tone'), pulse: B }, events: {}, children: NONE },
  notice: { rev: 1, group: 'content', doc: 'an inset banner',
    props: { tone: tok('noticeTone'), title: S, text: S }, events: {}, children: NONE },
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
  empty: { rev: 1, group: 'content', doc: 'an empty state',
    props: { icon: tok('icon'), title: S, text: S }, events: {}, children: NONE },

  // ── 8.3 controls ──────────────────────────────────────────────────────────
  button: { rev: 5, group: 'control', text: 'label',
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
      spoken: soft(5, { ...S, doc: 'what VoiceOver says in place of the label, where the label is a value beside an icon ("14" with a plug: "Scope: 14 tiles connected")' }) },
    events: { tap: {}, done: since(3, DONE) }, children: NONE },
  toggle: { rev: 3, group: 'control', props: { label: S, value: B, disabled: B, action: since(2, VALUE_ACTION), tip: TIP(3) },
    events: { change: { payload: { value: 'bool' }, ...reports('value') }, done: since(2, DONE) }, children: NONE },
  field: { rev: 2, group: 'control', doc: 'a text field; app-owned while focused',
    props: { label: S, value: S,
      kind: en('text', 'secure', 'number', 'email', 'url', 'multiline', 'search', 'date', 'time'),
      placeholder: S, hint: S, error: S, disabled: B,
      submit: { ...S, doc: 'the return-key label (go, send, done, search, next)' }, tip: TIP(2),
      inline: soft(2, { ...B, doc: 'the label and the value on one line, the value at its end (a number, a short word); at the largest text sizes one under the other. Not for `multiline`' }) },
    events: { input: { payload: { value: 'string' }, ...reports('value') },
      change: { payload: { value: 'string' }, ...reports('value') },
      submit: { payload: { value: 'string' }, ...reports('value') } },
    children: NONE },
  picker: { rev: 3, group: 'control',
    props: { label: S, value: scalar, options: arr(obj({ value: scalar, label: S, icon: tok('icon') })),
      style: en('menu', 'segmented', 'inline'), action: since(2, VALUE_ACTION), tip: TIP(3) },
    events: { change: { payload: { value: 'json' }, ...reports('value') }, done: since(2, DONE) }, children: NONE },
  menu: { rev: 2, group: 'control', doc: 'a pull-down; its buttons fire, a menu inside it is a submenu',
    props: { label: S, icon: tok('icon') }, events: {},
    children: { only: ['button', 'divider', 'menu'], since: { menu: 2 } } },

  // ── 8.4 the chat family ───────────────────────────────────────────────────
  transcript: { rev: 3, group: 'chat', doc: 'a chat transcript (stick to bottom with follow)',
    props: { follow: B, older: B, ...SCROLL,
      empty: since(3, { ...obj({ title: S, text: S, lists: arr(obj({ title: S, items: arr(S) })), suggestionsTitle: S,
        suggestions: arr(obj({ id: S, kind: S, text: S })) }),
      doc: 'what a transcript with no children shows: a heading, a sentence, short titled lists, and suggestions (each a kind in small caps and a line) that report `suggestion` — fill your composer with it' }) },
    events: { more: {}, scrolled: { payload: { atBottom: 'bool' } }, ...EDGE,
      suggestion: since(3, { payload: { id: 'string' } }) },
    children: { only: ['message', 'thinking', 'toolcard', 'approval', 'question', 'plan', 'diff',
      'activity', 'step', 'notice', 'text', 'markdown', 'image', 'progress', 'card', 'request', 'session'],
    since: { card: 3, request: 3, session: 3 } } },
  message: { rev: 3, group: 'chat',
    props: { role: en('user', 'assistant', 'system'), sender: S, text: S, markdown: B, streaming: B,
      time: { type: ['string', 'number'] }, queued: B,
      files: arr(obj({ name: S, mime: S, src: S, w: soft(3, { ...N, doc: 'an image\'s own width in pixels, with `h`: its thumbnail\'s box is made from them before it loads' }),
        h: soft(3, { ...N, doc: 'an image\'s own height in pixels' }) })),
      tokens: { type: 'array', runtime: true, doc: 'added by the runtime when markdown is set' }, muted: MUTED },
    events: { tap: {}, link: { payload: { href: 'string' } } }, children: only('actions') },
  thinking: { rev: 2, group: 'chat', props: { text: S, live: B, seconds: N, open: B, muted: MUTED },
    events: { toggle: { payload: { open: 'bool' }, ...reports('open') } }, children: NONE },
  toolcard: { rev: 2, group: 'chat',
    props: { title: S, icon: tok('icon'), family: S, state: en('writing', 'running', 'ok', 'error', 'canceled'),
      chips: arr(obj({ text: S, tone: tok('tone') })), open: B, muted: MUTED, live: LIVE },
    events: { toggle: { payload: { open: 'bool' }, ...reports('open') }, open: {} },
    children: only('code', 'text', 'diff', 'image', 'transcript', 'markdown', 'notice') },
  approval: { rev: 1, group: 'chat',
    props: { title: S, text: S, options: arr(obj({ id: S, label: S, kind: S })), note: S, feedback: B,
      settled: obj({ by: S, id: S }) },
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
  diff: { rev: 1, group: 'chat',
    props: { files: arr(obj({ path: S, status: S, add: N, del: N })), patch: S },
    events: { 'open-file': { payload: { path: 'string' } } }, children: NONE },
  activity: { rev: 1, group: 'chat', props: { text: S, live: B }, events: {}, children: NONE },
  step: { rev: 1, group: 'chat', props: { glyph: S, text: S, tone: tok('tone') }, events: {}, children: NONE },
  composer: { rev: 3, group: 'chat', doc: 'the message composer; attachments are uploaded by the app',
    props: { value: S, placeholder: S, busy: B, disabled: B,
      attachments: arr(obj({ id: S, name: S, mime: S, progress: N })), accept: S,
      upload: obj({ method: S, path: S }), slash: arr(obj({ name: S, hint: S, description: S })),
      context: since(2, { ...arr(obj({ id: S, label: S, icon: tok('icon'), tone: tok('tone') })), doc: 'what the next message is about, as chips in the box ("About Orders"): a tap reports `context`, its remove button `remove-context`' }),
      replies: since(2, { ...arr(obj({ id: S, label: S })), doc: 'quick replies in a row above the box (they scroll sideways and stay with the keyboard down): a tap reports `reply`' }),
      hint: since(2, { ...S, doc: 'a quiet line under the box' }) },
    events: { input: { payload: { value: 'string' }, ...reports('value') },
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
  time: { rev: 2, group: 'kit', doc: 'a moment, formatted by the app in the reader\'s locale and kept current by it ("3 min ago" ticks without a render)',
    props: { at: AT,
      format: { ...en(...FORMATS), doc: 'default relative' },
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
  terminal: { rev: 1, group: 'escape', doc: "a terminal on the tile's own pty WebSocket (tile-relative)",
    props: { src: S, title: S }, events: {}, children: NONE },
  canvas: { rev: 2, group: 'escape', doc: 'a WebView island: a tile page (src) or static no-script html',
    props: { src: S, html: S, height: tok('height'),
      fill: since(2, { ...B, doc: 'the island takes the rest of the screen (a document reader): its own page scrolls and pinch-zooms, and a `scroll` screen holding it no longer scrolls around it; `height` is ignored' }),
      zoom: since(2, { ...N, doc: 'the page\'s zoom, 1 = 100 % (0.5 to 3): its text and layout scale and reflow as a browser\'s zoom does; pinch zoom magnifies on top of it' }) },
    events: { link: since(2, { payload: { href: 'string' }, doc: 'a link in `html` was tapped (it never navigates): `href` as the page resolves it — a URL with a scheme as is, else relative to the page (`out/report.pdf`, `#top`)' }) },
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
