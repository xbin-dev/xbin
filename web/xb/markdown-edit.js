/**
 * xb/markdown-edit.js — what the bar of a `field format="markdown"` does to
 * the text (D419), as pure functions: (text, selection, command) → (text,
 * selection). The app has the same rules in Swift (XbinRendererModel's
 * MarkdownEdit); native/spec/markdown-edit-vectors.json holds both.
 *
 * A selection is [start, end] in UTF-16 units, as a textarea and a
 * UITextView count. The value stays what is typed: marks are text.
 *
 *   applyMark(text, sel, command)  bold · italic · strike · code · link ·
 *                                  list · numbers · quote; again takes it off
 *   newline(text, sel)             return in a list or a quote: the next item,
 *                                  or the end of the list on an empty one;
 *                                  null: an ordinary line break
 *   activeMarks(text, sel)         the commands that are on at the selection
 */
export const MARKS = ['bold', 'italic', 'strike', 'link', 'list', 'numbers', 'quote', 'code'];

const INLINE = { bold: { chars: '*_', len: 2, add: '**' }, italic: { chars: '*_', len: 1, add: '*' }, strike: { chars: '~', len: 2, add: '~~' }, code: { chars: '`', len: 1, add: '`' } };
const space = (c) => c === undefined || /\s/.test(c);
// A letter of a script that puts spaces between its words: only there is "the
// word the caret is in" a word (a run of kana and kanji is a sentence).
function wordAt(text, i) {
  if (i < 0 || i >= text.length) return false;
  const u = text.charCodeAt(i);
  const cp = u >= 0xdc00 && u < 0xe000 ? text.codePointAt(i - 1) : text.codePointAt(i);
  if (cp >= 0x2e80 || (cp >= 0x0e00 && cp < 0x0f00) || (cp >= 0x1000 && cp < 0x10a0) || (cp >= 0x1780 && cp < 0x1800)) return false;
  return /[\p{L}\p{N}\p{M}]/u.test(String.fromCodePoint(cp));
}

const lineStart = (text, i) => text.lastIndexOf('\n', i - 1) + 1;
const lineEnd = (text, i) => { const e = text.indexOf('\n', i); return e < 0 ? text.length : e; };

// a run of n of a mark's characters holds the mark: `*` 1, `**` 2, `***` both
const fits = (kind, n) => (kind === 'italic' ? n % 2 === 1 : kind === 'code' ? n === 1 : n >= 2);

// spans(text, a, b, kind): the marked stretches of a line [a, b): the opening
// mark at [open, from), the words [from, to), the closing mark at [to, close).
function spans(text, a, b, kind) {
  const { chars, len } = INLINE[kind];
  const out = [];
  for (const c of chars) {
    let open = null;
    for (let i = a; i < b;) {
      if (text[i] !== c) { i++; continue; }
      let j = i;
      while (j < b && text[j] === c) j++;
      const n = j - i;
      if (fits(kind, n)) {
        const before = i > a ? text[i - 1] : undefined, after = j < b ? text[j] : undefined;
        const canClose = !space(before) && !(c === '_' && wordAt(text, j));
        const canOpen = !space(after) && !(c === '_' && i > a && wordAt(text, i - 1));
        if (open && canClose) { out.push({ open: open.end - len, from: open.end, to: i, close: i + len }); open = null; } else if (canOpen) open = { end: j };
      }
      i = j;
    }
  }
  return out;
}

// all of [s, e) is marked by k (its marks may be selected with it; the caret is between them)
const within = (k, s, e) => (e > s ? s >= k.open && e <= k.close && Math.max(s, k.from) < Math.min(e, k.to) : s >= k.from && s <= k.to);

// `**|**`: the mark's own empty pair round the caret
function emptyPair(text, a, b, s, kind) {
  for (const c of INLINE[kind].chars) {
    let l = 0, r = 0;
    while (s - l > a && text[s - l - 1] === c) l++;
    while (s + r < b && text[s + r] === c) r++;
    if (l === r && l > 0 && fits(kind, l)) return true;
  }
  return false;
}

// `**words |**`: a space typed last would keep the mark from closing (it is
// no mark after a space), so it goes behind the mark, and the caret with it.
function pastSpace(text, a, s, kind) {
  let t = s;
  while (t > a && (text[t - 1] === ' ' || text[t - 1] === '\t')) t--;
  const { len } = INLINE[kind];
  const mark = text.slice(s, s + len);
  if (t === s || t === a || mark.length < len || !INLINE[kind].chars.includes(mark[0]) || mark !== mark[0].repeat(len)) return null;
  const moved = text.slice(0, t) + mark + text.slice(t, s) + text.slice(s + len);
  return spans(moved, a, lineEnd(moved, a), kind).some((k) => k.to === t) ? { text: moved, sel: [s + len, s + len] } : null;
}

// An edit list against the text: {at, del, ins}. A start moves past what is
// put in at it, an end stays before it, so the marks stay outside.
function run(text, edits, sel) {
  const es = edits.slice().sort((x, y) => x.at - y.at || (x.del ? 1 : 0) - (y.del ? 1 : 0));
  let out = '', i = 0;
  for (const e of es) { out += text.slice(i, e.at) + e.ins; i = e.at + e.del; }
  out += text.slice(i);
  const move = (p, start) => {
    let q = p;
    for (const e of es) {
      if (e.at + e.del < p || (e.at + e.del === p && (e.del > 0 || start))) q += e.ins.length - e.del;
      else if (e.at < p) q += e.at - p + (start ? e.ins.length : 0);
    }
    return q;
  };
  const s = move(sel[0], true), e = sel[1] > sel[0] ? move(sel[1], false) : s;
  return { text: out, sel: [s, Math.max(s, e)] };
}

// ── words ───────────────────────────────────────────────────────────────────

// the edits that take the mark off [s, e) inside its span: the whole span's,
// or the span split round the words
function unmark(text, sp, s, e, kind) {
  const { len } = INLINE[kind];
  const mark = text.slice(sp.to, sp.close);
  let a = s, b = e;
  while (a > sp.from && space(text[a - 1])) a--;
  while (b < sp.to && space(text[b])) b++;
  const head = { at: sp.open, del: len, ins: '' }, tail = { at: sp.to, del: len, ins: '' };
  return [a > sp.from ? { at: a, del: 0, ins: mark } : head, b < sp.to ? { at: b, del: 0, ins: mark } : tail];
}

function inline(text, sel, kind) {
  const { add, len } = INLINE[kind];
  const [s, e] = sel;
  const a = lineStart(text, s);
  if (s === e) {
    const b = lineEnd(text, s);
    // an empty pair round the caret: taken away again
    if (emptyPair(text, a, b, s, kind)) return run(text, [{ at: s - len, del: 2 * len, ins: '' }], sel);
    const out = pastSpace(text, a, s, kind);
    if (out) return out;
    const sp = spans(text, a, b, kind).find((x) => s >= x.from && s <= x.to);
    if (sp && s === sp.to) return { text, sel: [sp.close, sp.close] }; // at its end: out of it
    if (sp) return run(text, [{ at: sp.open, del: len, ins: '' }, { at: sp.to, del: len, ins: '' }], sel);
    if (wordAt(text, s - 1) && wordAt(text, s)) {
      let x = s, y = s;
      while (wordAt(text, x - 1)) x--;
      while (wordAt(text, y)) y++;
      return run(text, [{ at: x, del: 0, ins: add }, { at: y, del: 0, ins: add }], sel);
    }
    return { text: text.slice(0, s) + add + add + text.slice(s), sel: [s + add.length, s + add.length] };
  }
  // line by line: a mark doesn't reach over a line that is a paragraph or an item of its own
  const parts = [];
  for (const L of touched(text, s, e)) {
    const p = parse(text, L);
    let x = Math.max(s, p.content), y = Math.min(e, L.end); // (never round an item's own mark)
    while (x < y && space(text[x])) x++;
    while (y > x && space(text[y - 1])) y--;
    if (x < y) parts.push({ x, y, sps: spans(text, L.start, L.end, kind) });
  }
  if (!parts.length) return { text, sel };
  for (const p of parts) {
    p.on = p.sps.find((k) => within(k, p.x, p.y));
  }
  const edits = [];
  if (parts.every((p) => p.on)) {
    for (const p of parts) edits.push(...unmark(text, p.on, Math.max(p.x, p.on.from), Math.min(p.y, p.on.to), kind));
  } else {
    for (const p of parts) {
      if (p.on) continue;
      for (const k of p.sps) if (k.open < p.y && k.close > p.x) { // reaches into one: that one becomes part of it
        p.x = Math.min(p.x, k.open); p.y = Math.max(p.y, k.close);
        edits.push({ at: k.open, del: len, ins: '' }, { at: k.to, del: len, ins: '' });
      }
      edits.push({ at: p.x, del: 0, ins: add }, { at: p.y, del: 0, ins: add });
    }
  }
  return run(text, edits, [parts[0].x, parts[parts.length - 1].y]);
}

// ── lines ───────────────────────────────────────────────────────────────────

// parse(text, line): what a line begins with — the quote's marks, the indent,
// an item's mark (with its tick box), and where its words begin.
function parse(text, { start, end }) {
  const line = text.slice(start, end);
  const m = /^((?:[ \t]{0,3}>[ \t]?)*)([ \t]*)(?:([-*+])([ \t]+)|(\d{1,9})([.)])([ \t]+))?(\[[ xX]\][ \t]+)?/.exec(line);
  const item = m[3] ? { bullet: m[3], gap: m[4] } : m[5] ? { num: Number(m[5]), delim: m[6], gap: m[7] } : null;
  const task = item && m[8] ? m[8] : '';
  const at = start + m[1].length + m[2].length; // where an item's mark is, or would be
  const content = item ? at + (m[3] ? 1 + m[4].length : m[5].length + 1 + m[7].length) + task.length : at;
  return { start, end, quote: m[1], indent: m[2], item, task, at, content, blank: !text.slice(content, end).trim() };
}

function lineAt(text, i) { return { start: lineStart(text, i), end: lineEnd(text, i) }; }

// the lines the selection touches (one that ends at a line's start doesn't touch it)
function touched(text, s, e) {
  const out = [];
  for (let i = lineStart(text, s); ;) {
    const end = lineEnd(text, i);
    out.push({ start: i, end });
    i = end + 1;
    if (i > text.length || i > e || (i === e && e > s)) return out;
  }
}

const fence = (text, L) => /^[ \t]{0,3}(```|~~~)/.test(text.slice(L.start, L.end));
function inFence(text, start) {
  let on = false;
  for (let i = 0; i < start;) { const L = lineAt(text, i); if (fence(text, L)) on = !on; i = L.end + 1; }
  return on;
}

function blocks(text, sel, kind) {
  const lines = touched(text, sel[0], sel[1]).map((L) => parse(text, L));
  const one = lines.length === 1;
  const full = lines.filter((p) => one || p.item || !p.blank);
  const has = (p) => (kind === 'quote' ? !!p.quote : kind === 'list' ? !!p.item?.bullet : p.item?.num !== undefined);
  const edits = [];
  if (full.length && full.every(has)) {
    for (const p of lines.filter(has)) {
      if (kind === 'quote') edits.push({ at: p.start, del: /^[ \t]{0,3}>[ \t]?/.exec(p.quote)[0].length, ins: '' });
      else edits.push({ at: p.at, del: p.content - p.at, ins: '' });
    }
  } else if (kind === 'quote') {
    for (const p of lines) if (!p.quote) edits.push({ at: p.start, del: 0, ins: p.blank && !one ? '>' : '> ' });
  } else {
    const next = new Map(); // indent → the number that comes
    const above = lines[0].start > 0 ? parse(text, lineAt(text, lines[0].start - 1)) : null;
    if (above?.item?.num !== undefined && above.indent === lines[0].indent && above.quote === lines[0].quote) next.set(above.indent.length, above.item.num + 1);
    for (const p of full) {
      const depth = p.indent.length;
      for (const d of next.keys()) if (d > depth) next.delete(d);
      const n = next.get(depth) ?? 1;
      next.set(depth, n + 1);
      edits.push({ at: p.at, del: p.item ? p.content - p.at - p.task.length : 0, ins: kind === 'list' ? '- ' : `${n}. ` });
    }
  }
  return run(text, edits, sel);
}

function codeBlock(text, sel) {
  const lines = touched(text, sel[0], sel[1]);
  const first = lines[0], last = lines[lines.length - 1];
  const above = first.start > 0 ? lineAt(text, first.start - 1) : null;
  const below = last.end < text.length ? lineAt(text, last.end + 1) : null;
  if (above && below && fence(text, above) && fence(text, below)) {
    return run(text, [{ at: above.start, del: first.start - above.start, ins: '' }, { at: last.end, del: below.end - last.end, ins: '' }], [first.start, last.end]);
  }
  if (lines.length > 2 && fence(text, first) && fence(text, last)) {
    return run(text, [{ at: first.start, del: first.end + 1 - first.start, ins: '' }, { at: last.start - 1, del: last.end - last.start + 1, ins: '' }], [first.end + 1, last.start - 1]);
  }
  return run(text, [{ at: first.start, del: 0, ins: '```\n' }, { at: last.end, del: 0, ins: '\n```' }], [first.start, last.end]);
}

const LINK = /(!?)\[([^\]\n]*)\]\(([^()\n]*)\)/g;
function linkAt(text, s, e) {
  const a = lineStart(text, s);
  for (const m of text.slice(a, lineEnd(text, s)).matchAll(LINK)) {
    const open = a + m.index, close = open + m[0].length;
    if (!m[1] && s >= open && e <= close && !(s === e && (s === open || s === close))) return { open, close, words: m[2] };
  }
  return null;
}

function link(text, sel) {
  let [s, e] = sel;
  const at = linkAt(text, s, e);
  if (at) return { text: text.slice(0, at.open) + at.words + text.slice(at.close), sel: [at.open, at.open + at.words.length] };
  if (s === e && wordAt(text, s - 1) && wordAt(text, s)) {
    while (wordAt(text, s - 1)) s--;
    while (wordAt(text, e)) e++;
  }
  while (s < e && space(text[s])) s++;
  while (e > s && space(text[e - 1])) e--;
  const words = text.slice(s, e);
  const address = /^(https?:\/\/|mailto:|www\.)\S+$/i.test(words);
  const put = address ? `[](${words})` : `[${words}]()`;
  const caret = s + (address || !words ? 1 : put.length - 1);
  return { text: text.slice(0, s) + put + text.slice(e), sel: [caret, caret] };
}

// ── what a field calls ──────────────────────────────────────────────────────

export function applyMark(text, sel, command) {
  const s = Math.max(0, Math.min(sel[0], text.length)), e = Math.max(s, Math.min(sel[1], text.length));
  if (command === 'link') return link(text, [s, e]);
  if (command === 'list' || command === 'numbers' || command === 'quote') return blocks(text, [s, e], command);
  if (command === 'code' && touched(text, s, e).length > 1) return codeBlock(text, [s, e]);
  return INLINE[command] ? inline(text, [s, e], command) : { text, sel: [s, e] };
}

export function newline(text, sel) {
  const [s, e] = sel;
  const p = parse(text, lineAt(text, s));
  if ((!p.item && !p.quote) || s < p.content || inFence(text, p.start)) return null;
  if (s === e && p.blank) { // an empty item: the list ends here (an item of a quote: the quote goes on)
    const from = p.item ? p.start + p.quote.length : p.start;
    return { text: text.slice(0, from) + text.slice(p.end), sel: [from, from] };
  }
  const n = p.item?.num;
  const mark = !p.item ? '' : n !== undefined ? `${n + 1}${p.item.delim}${p.item.gap}` : p.item.bullet + p.item.gap;
  const put = `\n${p.quote}${p.indent}${mark}${p.task ? '[ ] ' : ''}`;
  const edits = [{ at: s, del: e - s, ins: put }];
  if (n !== undefined) { // the items below move on by one, as long as they counted on
    let want = n + 1, empty = false;
    for (let i = lineEnd(text, e) + 1; i <= text.length;) {
      const q = parse(text, lineAt(text, i));
      if (q.blank && !q.item) { if (empty) break; empty = true; } else {
        empty = false;
        const deeper = q.quote === p.quote && q.indent.length > p.indent.length;
        if (!deeper) {
          if (q.quote !== p.quote || q.indent !== p.indent || q.item?.num !== want) break;
          edits.push({ at: q.at, del: String(want).length, ins: String(want + 1) });
          want++;
        }
      }
      i = q.end + 1;
    }
  }
  const caret = s + put.length;
  return { text: run(text, edits, [0, 0]).text, sel: [caret, caret] };
}

export function activeMarks(text, sel) {
  const [s, e] = sel;
  const on = new Set();
  const a = lineStart(text, s), b = lineEnd(text, s);
  if (e <= b) {
    for (const kind of Object.keys(INLINE)) {
      if (spans(text, a, b, kind).some((k) => within(k, s, e))
        || (s === e && (emptyPair(text, a, b, s, kind) || pastSpace(text, a, s, kind)))) on.add(kind);
    }
    if (linkAt(text, s, e)) on.add('link');
  }
  const lines = touched(text, s, e).map((L) => parse(text, L));
  const full = lines.filter((p) => lines.length === 1 || p.item || !p.blank);
  if (full.length) {
    if (full.every((p) => p.quote)) on.add('quote');
    if (full.every((p) => p.item?.bullet)) on.add('list');
    if (full.every((p) => p.item?.num !== undefined)) on.add('numbers');
  }
  if (inFence(text, a)) on.add('code');
  return MARKS.filter((m) => on.has(m));
}
