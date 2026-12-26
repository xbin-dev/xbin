// native/card.js — the agent's card on the xbin app's mobile screens
// (xbin.json "mobile": {"screen": "./native/card.js"}; docs/native.md §The
// control kit, D350). The app boots this module ALONE for a card — the full
// native view is 115 files, this is one, with the model's words — and
// native.js imports it, so a runtime opened for the whole tile draws the card
// too. What it shows is the person's own (GET /card, _backend/card.go): what
// waits for them, what is at work for them now, their last answer; a
// partitioned instance answers from their partition.
//
//   2 columns    the counts (Needs you, Running), then what fits of what
//                waits, what runs and what was answered, a line each
//   3+ columns   the counts and New chat; what waits, with what it asks — an
//                approval whose words say all of what would run has Approve
//                and Deny under them —, what runs, the last answers
//   auto         all of that, as tall as it needs (up to 8 rows)
//
// Every row and button is an action THE APP runs (an inner screen of the
// native view: #c=<id>, #new, #auto — native/nav.js link() —, or for Approve
// and Deny the page's own call, POST /runs/<id>/approve, naming the request it
// answers: one decided meanwhile is refused), so a card drawn from the app's
// kept copy works without this runtime. The title bar's live
// mark says what the counts say: `needs` while something waits for the
// person, else `work` while something runs. It paints from the kept copy at
// once (peekCached), revalidates under the backend's ETag (cachedApi: an
// unchanged card is a 304), says ready() once it shows real data, and reads
// again only when the backend says the card changed (on('changed'): its
// TileChanged) or the screen is pulled — never on a timer. An app without
// the kit's cards gets no widget from it: that app shows its standard card.
//
// The kit's second round (D350): a row is held to one line each
// (titleLines, subtitleLines), its trailing time is the app's to keep
// current (detailAt: how long it has waited, how long it has run), "Needs
// you" is in the warning tone (valueTone), and at a large text size the
// card lays out in the box it grows to (grownHeight) with each line
// textScale taller — fewer rows, never clipped ones. An app before that
// round does without the soft props (the runtime leaves them out): there
// the words are clipped here, as before.
// The sealed workspace agent is no tile on a screen: nothing here runs for it.
import { html, widget, native, repeat, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import { REASON } from '../model/home.js';

const sealed = /^xbin\/[^/]+$/.test(globalThis.xbin?.self ?? '');
const PATH = '/card';

let card = null;   // GET /card's answer (kept or fresh)
let failed = '';   // the first load failed, and nothing was kept
let shownLive;     // the live mark last sent (meta): sent again only when it changes

// what a need is, in a word and a glyph (native/convs.js's Needs you, shorter)
const NEED = {
  question: ['Asks you', 'question', 'accent'], approval: ['Wants your approval', 'shield', 'accent'],
  action: ['Waits for your approval', 'shield', 'warn'], login: ['Needs you to sign in', 'key', 'accent'],
  unfinished: ['Stopped before finishing', 'pause', 'warn'], failed: ['Failed', 'warning', 'danger'],
  review: ['Ready for your review', 'check', 'ok'], handed: ['Handed to you', 'person', 'accent'], blocked: ['Blocked on you', 'warning', 'warn'],
};
const needOf = (n) => NEED[n.reason] || [REASON[n.reason] || 'Needs you', 'question', 'accent'];
const runKey = (r) => r.open;

// the box the app shows the card in; an app that says none: its size class
function box() {
  const b = native.card;
  if (b && b.span) return b;
  return native.widgetSize === 'wide' ? { span: 4, rows: 4, height: 156 } : { span: 2, rows: 3, height: 104 };
}
// the content's height in points: an auto card's is up to 8 rows (8·44 + 7·8, less the title bar and the inset);
// at a large text size the box the card grows to (grownHeight), where every line is `scale` taller
const roomOf = (b) => Number(b.grownHeight) || (b.rows === 'auto' ? 364 : Number(b.height) || 104);
const scaleOf = (b) => (Number(b.textScale) > 1 ? Number(b.textScale) : 1);

// What each part costs, in points at the default text size (a row with a
// second line, one without — the same in the app and the preview, held by
// native/spec/card-heights.json — the counts' line, the gap between parts):
// a card is clipped, never scrolled, so it draws only what fits — the rest
// is a tap away.
const ROW = { row2: 62, row1: 44, head: 52, gap: 8, notice: 48, line: 22, answer: 40 };

// one line of words: the app holds a row to one line (titleLines,
// subtitleLines: rev 3); an app before it gets the words clipped here, at
// about 8 points a character of the card's width, so a row is one line
// tall or two there too, never three
let fit = 40;
let limits = true; // the app holds a row's lines itself (row rev 3)
const line = (s, n = fit) => {
  const t = String(s ?? '').replace(/\s+/g, ' ').trim();
  return limits || t.length <= n ? t : `${t.slice(0, n - 1).trimEnd()}…`;
};
const at = (ms) => (Number(ms) > 0 ? Number(ms) : undefined); // a row's moment, or none

// short: a small card's one line — the title alone, no glyph or tone mark (the width is the title's)
const plainRow = (x) => html`<row title=${line(x.title)} titleLines=${1} action=${{ open: x.open }}/>`;
// what waits: what it asks, on one line — all of what would run where it can be approved from here
const needRow = (n, asks = false) => {
  const [words, icon, tone] = needOf(n);
  const sub = asks ? asked(n.approve) : line(n.text || (n.agent ? `${n.agent}: ${words.toLowerCase()}` : words));
  return html`<row title=${line(n.title)} subtitle=${sub} titleLines=${1} subtitleLines=${asks ? nothing : 1} detailAt=${limits ? at(n.at) : undefined} detailPlace="title"
      icon=${icon} tone=${tone} action=${{ open: n.open }}/>`;
};
// an approval as the notification says it: what it is about, and under it all of what would run
const asked = (a) => [a.title, a.says].filter(Boolean).join('\n');
// the answer to it, as the page gives it
const verdict = (a, yes) => ({ call: { path: `runs/${a.run}/approve`, body: { approve: yes, park: a.park } } });
const answerTpl = (a) => html`<stack axis="h" gap="s">
  <button size="s" style="filled" action=${verdict(a, true)}>Approve</button>
  <button size="s" style="bordered" action=${verdict(a, false)}>Deny</button></stack>`;
// what runs: its title, and the coding agent at work on it when one is, else how long the turn has run (a moment the app
// keeps current)
const runRow = (r) => html`<row title=${line(r.title, fit - (r.agent ? Math.ceil(r.agent.length * 1.2) + 3 : 0))} titleLines=${1}
      detail=${r.agent || nothing} detailAt=${r.agent || !limits ? undefined : at(r.at)} detailPlace="title" icon="bolt" action=${{ open: r.open }}/>`;
const lastRow = (l) => html`<row title=${line(l.title)} subtitle=${line(l.text)} titleLines=${1} subtitleLines=${1} detailAt=${limits ? at(l.at) : undefined}
      detailPlace="title" icon="check" tone="ok" action=${{ open: l.open }}/>`;

const counts = (c) => html`
  <stat label="Needs you" value=${String(c.needs)} valueTone=${c.needs ? 'warn' : undefined} action=${{ open: c.needsTop[0]?.open ?? 'list' }}/>
  <stat label="Running" value=${String(c.running)} action=${{ open: c.runningTop[0]?.open ?? 'list' }}/>`;

const newChat = (style = 'bordered') => html`<button style=${style} size="s" icon="compose" action=${{ open: 'new' }}>New chat</button>`;

function paint() {
  if (sealed || !native.supports('cards')) return; // an app before the kit: its standard card
  if (!card) {
    widget(html`<stack gap="s"><grid columns="2"><skeleton kind="stat"/><skeleton kind="stat"/></grid><skeleton kind="row"/></stack>`);
    return;
  }
  const c = card;
  const b = box();
  limits = native.supports('row', 3);
  // the characters a row's line holds: the content's width less the row's glyph (on a wide card) and its time
  const width = Number(b.width) || (b.span <= 2 ? 167 : 358);
  fit = Math.max(12, Math.floor((width - (b.span <= 2 ? 8 : 64)) / 8));
  // what each part costs at the reader's text size (the gap between parts stays)
  // (at the largest sizes a row with a second line puts its time under its title, a third line: from the accessibility
  // sizes on where the time stands on the title's line, row rev 5, before it from xxxLarge)
  const k = scaleOf(b);
  const H = { row2: Math.ceil((ROW.row2 + (k >= (native.supports('row', 5) ? 1.6 : 1.3) ? ROW.line : 0)) * k), row1: Math.ceil(ROW.row1 * k), head: Math.ceil(ROW.head * k),
    gap: ROW.gap, notice: Math.ceil(ROW.notice * k), line: Math.ceil(ROW.line * k), answer: Math.ceil(ROW.answer * k) };
  // an approval's words are read to their end before its buttons: as many lines as they may take, counted wide
  const says = (a) => asked(a).split('\n').reduce((n, l) => n + Math.ceil(l.length / Math.max(12, (width - 24) / (9 * k))), 0);
  const live = c.needs ? 'needs' : c.running ? 'work' : null;
  if (live !== shownLive) { shownLive = live; try { native.meta({ live }); } catch { /* an app before live marks */ } }
  const halted = c.halted ? html`<notice tone="warn" text="Stopped: nothing runs until a manager resumes it."/>` : nothing;
  let room = roomOf(b) - (c.halted ? H.notice + H.gap : 0);
  // nothing at all yet: say so, and offer the one thing to do
  if (!c.needs && !c.running && !c.last) {
    widget(html`<stack gap="s">${halted}
      <text style="subheadline" tone="muted" lines="1">No conversations yet</text>
      ${newChat('filled')}</stack>`);
    return;
  }
  const answers = c.answers || (c.last ? [c.last] : []); // a backend from before them: the last
  if (b.span <= 2) {
    // small: the counts, then a line each: what waits, else what runs, else the last answers — as many as fit
    room -= H.head + H.gap;
    const rows = [...c.needsTop, ...c.runningTop, ...answers].slice(0, Math.max(0, Math.floor(room / H.row1)));
    widget(html`<stack gap="s">${halted}<grid columns="2" gap="s">${counts(c)}</grid>
      ${rows.length ? html`<stack gap="none">${repeat(rows, runKey, plainRow)}</stack>` : nothing}</stack>`);
    return;
  }
  // wide: the counts beside New chat, then what fits: what waits first (with what it asks, and its answer), then what
  // runs, then the last answers
  room -= H.head + H.gap;
  const needs = [], runs = [], said = [];
  for (const n of c.needsTop) {
    if (room < H.row2) break;
    const whole = n.approve ? H.row2 + H.line * (says(n.approve) - 1) + H.answer : 0;
    const asks = whole > 0 && room >= whole;
    needs.push([n, asks]);
    room -= asks ? whole : H.row2;
  }
  for (const r of c.runningTop) { if (room < H.row1) break; runs.push(r); room -= H.row1; }
  const more = c.needs - needs.length + c.running - runs.length;
  const moreBtn = more > 0 && room >= H.row1 + H.row1 / 2;
  if (moreBtn) room -= Math.ceil(32 * k);
  for (const l of answers) { if (room < H.row2) break; said.push(l); room -= H.row2; }
  widget(html`<stack gap="s">
    ${halted}
    <stack axis="h" gap="m" align="center">${counts(c)}<spacer/>${newChat(c.needs ? 'bordered' : 'filled')}</stack>
    ${needs.length || runs.length || said.length ? html`<stack gap="none">
      ${repeat(needs, ([n]) => runKey(n), ([n, asks]) => html`${needRow(n, asks)}${asks ? answerTpl(n.approve) : nothing}`)}
      ${repeat(runs, runKey, runRow)}
      ${repeat(said, (l) => 'said:' + runKey(l), lastRow)}
    </stack>` : nothing}
    ${moreBtn ? html`<button style="plain" size="s" icon="list" action=${{ open: 'list' }}>${`${more} more`}</button>` : nothing}
  </stack>`);
}

let readyDone = false;
async function load() {
  if (sealed || !native.supports('cards')) return;
  try {
    card = (await cachedApi(PATH)).data;
    failed = '';
    native.cardState(null);
  } catch (e) {
    failed = String(e?.message ?? e);
    if (!card) native.cardState({ state: 'error', text: failed });
  }
  paint();
  if (card && !readyDone) { readyDone = true; native.ready(); }
}

// start: paint from the kept copy at once, then read — not awaited at the
// module's top level, so native.js (which imports this) draws its own view
// without waiting for the store
async function start() {
  const kept = await peekCached(PATH);   // the app's kept copy of the answer: paint it at once
  if (kept) card = kept.data;
  else native.cardState({ state: 'loading' });
  paint();
  await load();
}

// only an app that shows the kit's cards hears anything from here
if (!sealed && native.supports('cards')) {
  native.on('card', paint);       // the person made the card bigger or smaller
  native.on('widgetsize', paint);
  native.on('changed', load);     // the backend said the card changed (TileChanged)
  native.on('refresh', load);     // the screen was pulled, or an action asked for it
  start();
}
