/**
 * trace/views/text.js — a part's text as the views show it: the words, with
 * what points at them marked — a citation of an analysis (verified, or
 * not: rejected), the range selected (a deep link's, a sentence asked
 * about), the search's hits — and a person's selection read back as a
 * range of the part's text (UTF-16 units), for "Why?". And "Show Pretty"
 * on a block of it (D364): the chat kit's viewer, /vendor/chat/pretty.js.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { openPretty, PRETTY_WORDS } from '/vendor/chat/pretty.js';
import { findText } from '../model/search.js';

/** The host's copy, for the pop-up's Copy (the kit's own when the host has none). */
const copyOf = (api) => (api?.ctx?.copy ? (t) => api.ctx.copy(t) : undefined);

/**
 * prettyBtn(api, get, title, label): the "Show Pretty" button of a block — get() the
 * value or text (or a Promise of it: a part read whole), title the pop-up's.
 */
export function prettyBtn(api, get, title, label = '') {
  return html`<button class="ib" data-pretty title=${label ? `${label}: ${PRETTY_WORDS.buttonTitle}` : PRETTY_WORDS.buttonTitle} aria-label=${label ? `${PRETTY_WORDS.button}: ${label}` : nothing}
    @click=${(ev) => openPretty(get, { title, from: ev.currentTarget, copy: copyOf(api) })}>${PRETTY_WORDS.button}</button>`;
}

/** diffSides(api, a, b): Show Pretty on each side of a version diff — the earlier version and this one. */
export function diffSides(api, a, b) {
  return html`<div class="vl" style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;margin:6px 0"><span class="m">The earlier version</span>${prettyBtn(api, () => api.parts.more(a, Infinity), 'The earlier version', 'the earlier version')}
    <span class="m">This version</span>${prettyBtn(api, () => api.parts.more(b, Infinity), 'This version', 'this version')}</div>`;
}

/**
 * Marks on a text, as one sorted list of non-overlapping spans.
 * @param {string} text
 * @param {{cites?: object[], range?: {start: number, end: number}|null, q?: string}} o
 */
export function marksOf(text, o = {}) {
  const raw = [];
  for (const c of o.cites || []) raw.push({ start: c.start, end: c.end, cls: c.ok ? 'cite' : 'cite no', title: c.text ? `${c.ok ? 'Cited' : 'Cited, not verified'}: ${c.text}` : '' });
  if (o.range) raw.push({ start: o.range.start, end: o.range.end, cls: 'sel', title: 'the range selected' });
  if (o.q) for (const [s, e] of findText(text, o.q, 400)) raw.push({ start: s, end: e, cls: 'hit', title: '' });
  raw.sort((a, b) => a.start - b.start || b.end - a.end);
  const out = [];
  for (const m of raw) {
    if (m.end <= m.start || m.start >= text.length) continue;
    const last = out[out.length - 1];
    if (last && m.start < last.end) continue; // the first (the outer) wins
    out.push({ ...m, end: Math.min(m.end, text.length) });
  }
  return out;
}

/** The text with its marks, up to `max` units (the rest: "…"). */
export function markedText(text, marks, max = Infinity) {
  const t = text.length > max ? text.slice(0, max) : text;
  const parts = [];
  let at = 0;
  for (const m of marks) {
    if (m.start >= t.length) break;
    if (m.start > at) parts.push(t.slice(at, m.start));
    parts.push(html`<mark class=${m.cls === 'sel' ? nothing : m.cls} data-at=${m.start} title=${m.title || nothing}>${t.slice(m.start, Math.min(m.end, t.length))}</mark>`);
    at = Math.min(m.end, t.length);
  }
  if (at < t.length) parts.push(t.slice(at));
  return parts;
}

/**
 * The person's selection inside `el` (a <pre> holding the part's text from
 * unit 0) as [start, end), or null when it is empty or outside.
 */
export function selectionIn(el) {
  const root = el.getRootNode();
  const sel = root.getSelection ? root.getSelection() : el.ownerDocument.getSelection();
  if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return null;
  const r = sel.getRangeAt(0);
  if (!el.contains(r.startContainer) || !el.contains(r.endContainer)) return null;
  const pre = el.ownerDocument.createRange();
  pre.selectNodeContents(el);
  pre.setEnd(r.startContainer, r.startOffset);
  const start = pre.toString().length;
  const len = r.toString().length;
  return len ? [start, start + len] : null;
}
