/**
 * trace/views/text.js — a part's text as the views show it: the words, with
 * what points at them marked — a citation of an analysis (verified, or
 * not: rejected), the range selected (a deep link's, a sentence asked
 * about), the search's hits — and a person's selection read back as a
 * range of the part's text (UTF-16 units), for "Why?".
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { findText } from '../model/search.js';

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
