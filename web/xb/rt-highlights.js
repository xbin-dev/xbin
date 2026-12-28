/**
 * xb/rt-highlights.js — the places `highlights` marks in a `text`, a
 * `markdown` or a `message` (D433), found once by the runtime for every
 * renderer (native/spec/tree.md §11, "Highlights"):
 *
 *   textMarks(text, highlights, {ids})      → [{start, end, tone?, id?, label?}…] for `marks`, in order
 *   markTokens(tokens, highlights, {ids})   → markdown tokens with `mark` tokens in them
 *
 * A highlight is words (`text`) or a stretch (`start`, `end`, plain text
 * only). Words are found wherever they stand as shown, capitals aside unless
 * `exact`, and any run of blanks is as good as any other, so words match
 * across bold, a link, a line's end and the next paragraph. `nth` takes one
 * of the places. Where two overlap the later one in the list is on top.
 * Positions are UTF-16 units; a character is marked whole.
 */

// At most this many places in one element: a search for "e" in a long text.
export const PLACES_MAX = 1000;

const BLANK = /\s/;
const JOINS = /\p{M}/u; // an accent of its own belongs to the letter before it

// fold(s, exact) → {s, at}: s as it is compared — a run of blanks as one, in
// small letters — and where each unit of it came from.
function fold(s, exact) {
  let out = '';
  const at = [];
  let blank = false;
  for (let i = 0; i < s.length;) {
    const c = String.fromCodePoint(s.codePointAt(i));
    if (BLANK.test(c)) {
      if (!blank) { out += ' '; at.push(i); }
      blank = true;
    } else {
      const f = exact ? c : c.toLowerCase();
      for (let n = 0; n < f.length; n++) at.push(i);
      out += f;
      blank = false;
    }
    i += c.length;
  }
  return { s: out, at };
}

// whole(s, from, to): the stretch with the characters it begins and ends in
function whole(s, from, to) {
  const low = (i) => { const c = s.charCodeAt(i); return c >= 0xdc00 && c <= 0xdfff; };
  const inside = (i) => i > 0 && i < s.length && (low(i) || JOINS.test(String.fromCodePoint(s.codePointAt(i))));
  while (inside(from)) from--;
  while (inside(to)) to++;
  return [from, to];
}

// places(s, highlights, stretches) → which highlight each unit of s is of
// (its number from 1; 0: none), or null when there is none at all.
function places(s, highlights, stretches) {
  const folded = {};
  let of = null, left = PLACES_MAX;
  const mark = (from, to, n) => {
    [from, to] = whole(s, from, to);
    if (from < to) (of ??= new Uint32Array(s.length)).fill(n, from, to);
  };
  highlights.forEach((h, i) => {
    if (left <= 0) return;
    if (stretches && typeof h.start === 'number' && typeof h.end === 'number') {
      left--;
      mark(Math.max(0, Math.floor(h.start)), Math.min(s.length, Math.floor(h.end)), i + 1);
      return;
    }
    const words = typeof h.text === 'string' ? fold(h.text.trim(), h.exact).s : '';
    if (!words) return;
    const hay = folded[!!h.exact] ??= fold(s, h.exact);
    let nth = 0;
    for (let p = hay.s.indexOf(words); p >= 0 && left > 0; p = hay.s.indexOf(words, p + words.length)) {
      nth++;
      if (h.nth > 0 && nth < h.nth) continue;
      left--;
      const last = hay.at[p + words.length - 1];
      mark(hay.at[p], last + (s.codePointAt(last) > 0xffff ? 2 : 1), i + 1);
      if (h.nth > 0) break;
    }
  });
  return of;
}

// what a renderer needs of a highlight; its id only where a tap is listened for
const look = (h, ids) => ({ ...(h.tone ? { tone: h.tone } : {}), ...(ids && h.id ? { id: h.id } : {}), ...(h.label ? { label: h.label } : {}) });

// runs(of, from, to) → [{start, end, n}…]: the marked stretches of from…to, from 0
function runs(of, from, to) {
  const out = [];
  for (let i = from; i < to; i++) {
    const n = of[i], last = out[out.length - 1];
    if (!n) continue;
    if (last && last.n === n && last.end === i - from) last.end++;
    else out.push({ start: i - from, end: i - from + 1, n });
  }
  return out;
}

/** textMarks(text, highlights, {ids}): the marks of plain text (none: undefined). */
export function textMarks(text, highlights, { ids = false } = {}) {
  const s = String(text ?? '');
  const of = places(s, highlights, true);
  return of ? runs(of, 0, s.length).map((r) => ({ start: r.start, end: r.end, ...look(highlights[r.n - 1], ids) })) : undefined;
}

// keep(list, f): f over a list; the list itself when nothing changed (the
// diff passes over what is the same object). An array takes its item's place.
function keep(list, f) {
  let out = null;
  (list || []).forEach((x, i) => {
    const y = f(x);
    if (y !== x && !out) out = list.slice(0, i);
    if (out) { if (Array.isArray(y) && !Array.isArray(x)) out.push(...y); else out.push(y); }
  });
  return out ?? list;
}
const put = (o, f, v) => (v === o[f] ? o : { ...o, [f]: v });

// walk(blocks, leaf, gap): every text of the document in reading order —
// leaf(text) → its marked stretches or null —, gap() where one block, cell or
// line ends and the next begins.
function walk(blocks, leaf, gap) {
  const inline = (list) => keep(list, (t) => {
    if (t.t === 'br') { gap(); return t; }
    if (t.t !== 'text' && t.t !== 'codespan') return t.c ? put(t, 'c', inline(t.c)) : t;
    const marked = leaf(t.text);
    if (!marked) return t;
    const out = [];
    let at = 0;
    const piece = (from, to) => ({ t: t.t, text: t.text.slice(from, to) });
    for (const { start, end, ...as } of marked) {
      if (start > at) out.push(piece(at, start));
      out.push({ t: 'mark', ...as, c: [piece(start, end)] });
      at = end;
    }
    if (at < t.text.length) out.push(piece(at, t.text.length));
    return out;
  });
  const cells = (row) => keep(row, (c) => { gap(); return inline(c); });
  const each = (list) => keep(list, (b) => {
    gap();
    switch (b.t) {
      case 'heading': case 'paragraph': return put(b, 'c', inline(b.c));
      case 'blockquote': return put(b, 'c', each(b.c));
      case 'list': return put(b, 'items', keep(b.items, (it) => put(it, 'c', each(it.c))));
      case 'table': return put(put(b, 'header', cells(b.header)), 'rows', keep(b.rows, cells));
      case 'code': { const marks = leaf(b.text); return marks ? { ...b, marks } : b; }
      default: return b;
    }
  });
  return each(blocks);
}

const SEEN = new WeakMap(); // tokens → {key, out}: a document drawn again with the same highlights

/** markTokens(tokens, highlights, {ids}): the document with its marks. */
export function markTokens(tokens, highlights, { ids = false } = {}) {
  const key = `${ids}${JSON.stringify(highlights)}`;
  const was = SEEN.get(tokens);
  if (was?.key === key) return was.out;
  let s = '';
  const starts = [];
  walk(tokens, (text) => { starts.push(s.length); s += text; return null; }, () => { s += '\n'; });
  const of = places(s, highlights, false);
  let n = 0;
  const out = of ? walk(tokens, (text) => {
    const from = starts[n++], found = runs(of, from, from + text.length);
    return found.length ? found.map((r) => ({ start: r.start, end: r.end, ...look(highlights[r.n - 1], ids) })) : null;
  }, () => {}) : tokens;
  SEEN.set(tokens, { key, out });
  return out;
}
