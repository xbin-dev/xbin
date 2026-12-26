// native/ws-rows.js — a workspace agent's conversation in an app that folds
// (D425): the turns of native/rows.js with the agent's own cards set where
// the conversation made them (ws/place.js compose). A card in place of its
// call (a question, the plan) stands outside the fold as an answer does; one
// that follows a call or a turn stands under the group that made it, so a
// turn's work stays one line. What xbin and the tile agents reported is a
// step. The cards are native/ws-chat.js's.
import { html, nothing } from '/vendor/xb-native.js';
import { isOpen, setOpen, copyTpl } from './blocks.js';
import { rowsOf, rowTpl } from './rows.js';
import { drawsRows } from './win.js';
import { UPDATES } from '../ws/place.js';
import { W, updateMarks, updateMark } from '../ws/words.js';

// a block as this conversation folds it: hidden (its card says it), its card in its place, xbin's report a notice of the engine's
const made = new WeakMap(); // block → {as, b}
function as(b, kind) {
  let m = made.get(b);
  if (!m || m.as !== kind) made.set(b, (m = { as: kind, b: kind === 'card' ? { k: 'card', id: b.id, created: b.created, summarised: b.summarised, of: b } : { ...b, k: 'notice' } }));
  return m.b;
}
function foldable(blocks, layout) {
  const out = [];
  for (const b of blocks) {
    const e = layout.at.get(b.id);
    if (e && e.hide && !e.replace) { if (!e.after.length) continue; out.push(as(b, 'card')); continue; } // (what follows it keeps its place)
    if (e && e.replace) { out.push(as(b, 'card')); continue; }
    if (b.k === 'step' && b.kind === 'ask') continue; // (its question is a card)
    out.push(b.k === 'user' && String(b.text || '').startsWith(UPDATES) ? as(b, 'report') : b);
  }
  return out;
}

const idsOf = (r) => (r.k === 'steps' ? r.items.flatMap((x) => (x.k === 'crowd' ? x.items : [x])).map((x) => x.b.id) : r.k === 'made' ? r.items.map((x) => x.b.id) : [r.id]);
let kept = { blocks: null, layout: null, rows: [], after: new Map() };

/** foldRows(store, shown, layout): the rows, and what stands under each. */
export function foldRows(store, s, layout) {
  drawsRows((v) => (kept.shown === v.blocks ? kept.rows : foldRows(store, v, store.place().layout).rows));
  const run = store.session.current().run;
  const rows = rowsOf(store.S.sel, foldable(s.blocks, layout), run, { cut: !!s.hasOlder, apart: true });
  const after = new Map();
  for (const r of rows) { const l = idsOf(r).flatMap((id) => { const e = layout.at.get(id); return e ? e.after : []; }); if (l.length) after.set(r.id, l); }
  kept = { shown: s.blocks, rows, after };
  return kept;
}

/**
 * drawRow(r, after, h): a row and its cards. h: the host's drawing:
 * {placed(card, past), replaced(id, past), step(b), about(b), muted(on), cards()}.
 */
export function drawRow(r, after, h) {
  const past = r.k === 'steps' ? r.items.length > 0 && r.items.every((x) => (x.k === 'crowd' ? x.items : [x]).every((y) => y.b.summarised)) : !!(r.b && r.b.summarised);
  const o = { talk: true, why: undefined, status: h.status, muted: () => h.muted(past) === true, own: (b) => ownItem(b, h, past), waits: h.waits };
  const own = r.k === 'card' ? h.replaced(r.id, past) : r.k === 'step' ? h.step(r.b) : r.k === 'user' ? userTpl(r.b, h, past) : rowTpl(r, o);
  return html`${own}${(after || []).map((x) => h.placed(x, past))}`;
}

function userTpl(b, h, past) {
  const text = String(b.text || '');
  return html`<message role="user" text=${text} links sender=${h.about(b) || nothing} muted=${h.muted(past)}><actions menu="press">${text ? copyTpl(text) : nothing}</actions></message>`;
}

// what is this conversation's own among the steps: a report of xbin's, wearing the mark of a tile agent's failure it told of
function ownItem(b, h, past) {
  if (b.k === 'step' && b.kind === 'compaction') return h.step(b);
  if (b.k !== 'notice' || !String(b.text || '').startsWith(UPDATES)) return null;
  const nl = b.text.indexOf('\n'), open = isOpen(b.id, false), marks = updateMarks(h.agents()).get(b.msgId) || [], mk = updateMark(marks);
  return html`<toolcard style="line" title=${W.updates} icon="info" family="notice" state=${mk && mk.tone === 'bad' ? 'error' : 'ok'} detail=${mk ? mk.word : nothing} open=${open} @toggle=${setOpen(b.id)} muted=${h.muted(past)}>
    <text selectable>${nl >= 0 ? b.text.slice(nl + 1) : W.updates}</text>
    ${open ? marks.map((m) => html`<notice tone=${m.mark.tone === 'bad' ? 'danger' : m.mark.tone === 'warn' ? 'warn' : 'info'} title=${m.mark.word} text=${[`tile agent #${m.agent}`, m.mark.at, m.mark.how].filter(Boolean).join(', ')}/>`) : nothing}</toolcard>`;
}
