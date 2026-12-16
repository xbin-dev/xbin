// native/card.js — the agent's card on the xbin app's mobile screens
// (xbin.json "mobile": {"screen": "./native/card.js"}; docs/native.md §The
// control kit, D350). The app boots this module ALONE for a card — the full
// native view is 115 files, this is one, with the model's words — and
// native.js imports it, so a runtime opened for the whole tile draws the card
// too. What it shows is the person's own (GET /card, _backend/card.go): what
// waits for them, what is at work for them now, their last answer; a
// partitioned instance answers from their partition.
//
//   2 columns    the counts (Needs you, Running) and the top need
//   3+ columns   the counts and New chat; what needs you, then what runs, as
//                rows that open that conversation; the last answer when
//                there is room
//   auto         all of that, as tall as it needs (up to 8 rows)
//
// Every row and button is an action THE APP runs (an inner screen of the
// native view: #c=<id>, #new, #auto — native/nav.js link()), so a card drawn
// from the app's kept copy works without this runtime. The title bar's live
// mark says what the counts say: `needs` while something waits for the
// person, else `work` while something runs. It paints from the kept copy at
// once (peekCached), revalidates under the backend's ETag (cachedApi: an
// unchanged card is a 304), says ready() once it shows real data, and reads
// again only when the backend says the card changed (on('changed'): its
// TileChanged) or the screen is pulled — never on a timer. An app without
// the kit's cards gets no widget from it: that app shows its standard card.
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
// the content's height in points: an auto card's is up to 8 rows (8·44 + 7·8, less the title bar and the inset)
const roomOf = (b) => (b.rows === 'auto' ? 364 : Number(b.height) || 104);

// What each part costs, in points (a row with a second line, one without,
// the counts' line, the gap between parts): a card is clipped, never
// scrolled, so it draws only what fits — the rest is a tap away.
const H = { row2: 62, row1: 44, head: 44, gap: 8, notice: 48 };

// one line of words, at most n characters: a row's lines are clipped here,
// so a row is one line tall or two, never three (the kit's row has no line
// limit of its own); n follows the card's width (about 7.6 points a character)
let fit = 40;
const line = (s, n = fit) => { const t = String(s ?? '').replace(/\s+/g, ' ').trim(); return t.length > n ? `${t.slice(0, n - 1).trimEnd()}…` : t; };

// short: a small card's one line — the title alone, no glyph or tone mark (the width is the title's)
const needRow = (n, short) => {
  const [words, icon, tone] = needOf(n);
  const sub = n.text || (n.agent ? `${n.agent}: ${words.toLowerCase()}` : words);
  return short ? html`<row title=${line(n.title)} action=${{ open: n.open }}/>`
    : html`<row title=${line(n.title)} subtitle=${line(sub)} icon=${icon} tone=${tone} action=${{ open: n.open }}/>`;
};
// what runs: its title, and the coding agent at work on it when one is (the glyph says it runs)
const runRow = (r, short) => (short ? html`<row title=${line(r.title)} action=${{ open: r.open }}/>`
  : html`<row title=${line(r.title, fit - (r.agent ? Math.ceil(r.agent.length * 1.2) + 3 : 0))} detail=${r.agent || nothing} icon="bolt" action=${{ open: r.open }}/>`);
const lastRow = (l, short) => (short ? html`<row title=${line(l.title)} action=${{ open: l.open }}/>`
  : html`<row title=${line(l.title)} subtitle=${line(l.text)} icon="check" tone="ok" action=${{ open: l.open }}/>`);

const counts = (c) => html`
  <stat label="Needs you" value=${String(c.needs)} action=${{ open: c.needsTop[0]?.open ?? 'list' }}/>
  <stat label="Running" value=${String(c.running)} action=${{ open: c.runningTop[0]?.open ?? 'list' }}/>`;

const newChat = (style = 'bordered') => html`<button style=${style} size="s" icon="pencil" action=${{ open: 'new' }}>New chat</button>`;

function paint() {
  if (sealed || !native.supports('cards')) return; // an app before the kit: its standard card
  if (!card) {
    widget(html`<stack gap="s"><grid columns="2"><skeleton kind="stat"/><skeleton kind="stat"/></grid><skeleton kind="row"/></stack>`);
    return;
  }
  const c = card;
  const b = box();
  // the characters a row's line holds: the content's width less the row's insets (and its glyph, on a wide card)
  fit = Math.max(12, Math.floor(((Number(b.width) || (b.span <= 2 ? 167 : 358)) - (b.span <= 2 ? 36 : 64)) / 7.6));
  const live = c.needs ? 'needs' : c.running ? 'work' : null;
  if (live !== shownLive) { shownLive = live; try { native.meta({ live }); } catch { /* an app before live marks */ } }
  const halted = c.halted ? html`<notice tone="warn" text="Halted: every run of this agent is stopped."/>` : nothing;
  let room = roomOf(b) - (c.halted ? H.notice + H.gap : 0);
  // nothing at all yet: say so, and offer the one thing to do
  if (!c.needs && !c.running && !c.last) {
    widget(html`<stack gap="s">${halted}
      <text style="subheadline" tone="muted" lines="2">No conversations yet.</text>
      ${newChat('filled')}</stack>`);
    return;
  }
  if (b.span <= 2) {
    // small: the counts and the top need (else what runs, else the last answer), one line each
    room -= H.head + H.gap;
    const top = c.needsTop[0] ? needRow(c.needsTop[0], true) : c.runningTop[0] ? runRow(c.runningTop[0], true) : lastRow(c.last, true);
    widget(html`<stack gap="s">${halted}<grid columns="2" gap="s">${counts(c)}</grid>${room >= H.row1 ? top : nothing}</stack>`);
    return;
  }
  // wide: the counts beside New chat, then what fits — what needs you first
  // (with what it asks), then what runs, then the last answer
  room -= H.head + H.gap;
  const needs = [], runs = [];
  for (const n of c.needsTop) { if (room < H.row2) break; needs.push(n); room -= H.row2; }
  for (const r of c.runningTop) { if (room < H.row1) break; runs.push(r); room -= H.row1; }
  const more = c.needs - needs.length + c.running - runs.length;
  const moreBtn = more > 0 && room >= H.row1 + H.row1 / 2;
  if (moreBtn) room -= 32;
  const last = c.last && room >= H.row2 ? c.last : null;
  widget(html`<stack gap="s">
    ${halted}
    <stack axis="h" gap="m" align="center">${counts(c)}<spacer/>${newChat(c.needs ? 'bordered' : 'filled')}</stack>
    ${needs.length || runs.length || last ? html`<stack gap="none">
      ${repeat(needs, runKey, (n) => needRow(n, false))}
      ${repeat(runs, runKey, (r) => runRow(r, false))}
      ${last ? lastRow(last, false) : nothing}
    </stack>` : nothing}
    ${moreBtn ? html`<button style="plain" size="s" icon="list" action=${{ open: 'list' }}>${`${more} more in Conversations`}</button>` : nothing}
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
