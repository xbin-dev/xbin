/**
 * xb/rt-edits.js — the word diff behind `edits` (native/spec/tree.md "Edits").
 *
 * Made once, by the runtime: `before` and `after` become `parts`, and the
 * app, the reference renderer and the tile agree on which change is number 3.
 *
 *   editParts(before, after) → [{same}|{old, new}…]
 *   decide(parts, decisions) → {decisions, text, open}
 *
 * What a change is: words, numbers, punctuation marks and line breaks are
 * compared, blanks go with them. Script written without spaces is cut into
 * words where the engine knows them (Intl.Segmenter), else into characters.
 * A deletion and an insertion at one place are one change, and so are two
 * changes with only blanks between them; a line break both texts have parts
 * them. Then what a reader would rather see: an inserted sentence starts at
 * its start, a "to" left between two rewritten phrases goes with them, and a
 * sentence with little left of it is one change instead of ten.
 */

// The longest text compared word by word, in UTF-16 units; past it what
// differs between the first and the last common line is one change.
export const EDITS_MAX = 20000;

// ── words ────────────────────────────────────────────────────────────────
const WORD = 1, MARK = 2, BREAK = 3;
const UNSPACED = '\\p{Script=Han}\\p{Script=Hiragana}\\p{Script=Katakana}\\p{Script=Thai}\\p{Script=Lao}\\p{Script=Khmer}\\p{Script=Myanmar}\\u30FC\\u3005';
const PICTURE = '\\p{RI}\\p{RI}|[0-9#*]\\uFE0F?\\u20E3|\\p{Extended_Pictographic}(?:[\\p{EMod}\\uFE0F]|\\u200D\\p{Extended_Pictographic}|[\\u{E0020}-\\u{E007F}])*';
// a line break | blanks | a run without spaces | a picture | a number | a word | any other character
const TOKEN = new RegExp(`(\\n)|([^\\S\\n]+)|([${UNSPACED}][${UNSPACED}\\p{M}]*)|(${PICTURE})|(\\p{Nd}+(?:[.,:]\\p{Nd}+)*(?![\\p{L}_])|(?:(?![${UNSPACED}])[\\p{L}\\p{M}\\p{N}_])+(?:['’](?:(?![${UNSPACED}])[\\p{L}\\p{M}])+)*)|([^]\\p{M}*)`, 'uy');
const CHARACTER = /[^]\p{M}*/uy;

let segmenter;
function wordsOf(run) {
  if (segmenter === undefined) {
    try { segmenter = new Intl.Segmenter(undefined, { granularity: 'word' }); } catch { segmenter = null; }
  }
  if (segmenter) return Array.from(segmenter.segment(run), (s) => s.segment);
  return run.match(new RegExp(CHARACTER.source, 'gu')) || [];
}

// tokens(text) → {w: words, gap: the blanks before each (and, last, after
// all of them), kind, n}
function tokens(text) {
  const w = [], gap = [], kind = [];
  let blank = '';
  const push = (s, k) => { w.push(s); kind.push(k); gap.push(blank); blank = ''; };
  TOKEN.lastIndex = 0;
  for (let m; TOKEN.lastIndex < text.length && (m = TOKEN.exec(text));) {
    if (m[2] !== undefined) blank += m[2];
    else if (m[1] !== undefined) push(m[1], BREAK);
    else if (m[3] !== undefined) for (const s of wordsOf(m[3])) push(s, WORD);
    else if (m[5] !== undefined) push(m[5], WORD);
    else push(m[0], MARK);
  }
  gap.push(blank);
  return { w, gap, kind, n: w.length };
}

// ── the longest common run of words ──────────────────────────────────────
const BIG = 3000; // words in both: more are first tied at the words each has once
const DEEP = 2500; // the most differences followed in one piece; more: nothing in common

// matches(a, b, na, nb, rare) → Int32Array: for each a[i] the j of its word in b, or -1
function matches(a, b, rare) {
  const out = new Int32Array(a.length).fill(-1);
  const size = a.length + b.length + 3;
  const fwd = new Int32Array(2 * size + 1), rev = new Int32Array(2 * size + 1);
  const todo = [[0, a.length, 0, b.length]];
  while (todo.length) {
    let [i0, i1, j0, j1] = todo.pop();
    while (i0 < i1 && j0 < j1 && a[i0] === b[j0]) out[i0++] = j0++;
    while (i0 < i1 && j0 < j1 && a[i1 - 1] === b[j1 - 1]) out[--i1] = --j1;
    if (i0 === i1 || j0 === j1) continue;
    if (i1 - i0 + j1 - j0 > BIG) {
      const ties = anchors(a, b, i0, i1, j0, j1, rare);
      if (ties.length) {
        let i = i0, j = j0;
        for (const [x, y] of ties) { todo.push([i, x, j, y]); out[x] = y; i = x + 1; j = y + 1; }
        todo.push([i, i1, j, j1]);
        continue;
      }
    }
    const mid = middle(a, b, i0, i1, j0, j1, fwd, rev, size);
    if (!mid) continue;
    todo.push([i0, mid[0], j0, mid[1]], [mid[0], i1, mid[1], j1]);
  }
  return out;
}

// middle(…) → [i, j]: a point the shortest way from corner to corner goes
// through (Myers, linear space), or null (too different).
function middle(a, b, i0, i1, j0, j1, fwd, rev, size) {
  const n = i1 - i0, m = j1 - j0, delta = n - m, odd = (delta & 1) !== 0, half = Math.min(DEEP, (n + m + 1) >> 1);
  fwd[size + 1] = 0; rev[size + 1] = 0;
  for (let d = 0; d <= half; d++) {
    for (let k = -d; k <= d; k += 2) {
      if (k < -m || k > n) continue;
      let x = step(fwd, size + k, k === -d || k - 1 < -m, k === d || k + 1 > n), y = x - k;
      while (x < n && y < m && a[i0 + x] === b[j0 + y]) { x++; y++; }
      fwd[size + k] = x;
      if (odd && delta - k >= -(d - 1) && delta - k <= d - 1 && x + rev[size + delta - k] >= n) return split(x, y, n, m, i0, j0);
    }
    for (let k = -d; k <= d; k += 2) {
      if (k < -m || k > n) continue;
      let x = step(rev, size + k, k === -d || k - 1 < -m, k === d || k + 1 > n), y = x - k;
      while (x < n && y < m && a[i1 - 1 - x] === b[j1 - 1 - y]) { x++; y++; }
      rev[size + k] = x;
      if (!odd && delta - k >= -d && delta - k <= d && x + fwd[size + delta - k] >= n) return split(n - x, m - y, n, m, i0, j0);
    }
  }
  return null;
}
// how far along a diagonal one more difference gets: from the one above or the one below it
const step = (v, at, above, below) => (above || (!below && v[at - 1] < v[at + 1]) ? v[at + 1] : v[at - 1] + 1);
// a point at a corner would leave the whole piece to do again
const split = (x, y, n, m, i0, j0) => ((x === 0 && y === 0) || (x === n && y === m) ? null : [i0 + x, j0 + y]);

// anchors(…) → [[i, j]…]: the words each side has exactly once, the longest
// chain of them in the order of both.
function anchors(a, b, i0, i1, j0, j1, rare) {
  const at = new Map();
  for (let i = i0; i < i1; i++) if (rare[a[i]]) at.set(a[i], at.has(a[i]) ? null : [i, -1]);
  for (let j = j0; j < j1; j++) { const p = at.get(b[j]); if (p) { if (p[1] >= 0) at.set(b[j], null); else p[1] = j; } }
  const pairs = [...at.values()].filter((p) => p && p[1] >= 0); // in a's order
  const tails = [], prev = new Array(pairs.length);
  pairs.forEach((p, x) => {
    let lo = 0, hi = tails.length;
    while (lo < hi) { const c = (lo + hi) >> 1; if (pairs[tails[c]][1] < p[1]) lo = c + 1; else hi = c; }
    prev[x] = lo ? tails[lo - 1] : -1;
    tails[lo] = x;
  });
  const chain = [];
  for (let x = tails.length ? tails[tails.length - 1] : -1; x >= 0; x = prev[x]) chain.push(pairs[x]);
  return chain.reverse();
}

// ── from words to changes ────────────────────────────────────────────────
// regions(A, B, m) → [[i0, i1, j0, j1]…]: where the texts differ, in words
function regions(A, B, m) {
  const out = [];
  let i = 0, j = 0;
  while (i < A.n || j < B.n) {
    if (i < A.n && m[i] === j) { i++; j++; continue; }
    const i0 = i, j0 = j;
    while (i < A.n && m[i] < 0) i++;
    j = i < A.n ? m[i] : B.n;
    out.push([i0, i, j0, j]);
  }
  return out;
}

const letters = (T, x0, x1) => { let c = 0; for (let x = x0; x < x1; x++) if (T.kind[x] === WORD) c += T.w[x].length; return c; };
const count = (T, x0, x1) => { let c = 0; for (let x = x0; x < x1; x++) if (T.kind[x] === WORD) c++; return c; };
const unmatch = (m, i0, i1) => { for (let i = i0; i < i1; i++) m[i] = -1; };

const ENDS = /^[.!?…。．！？]$/, CLOSES = /^["'”’»)\]」』）]$/;
// starts[x]: a sentence (or a line) begins at word x
function sentenceStarts(T) {
  const s = new Uint8Array(T.n + 1);
  s[0] = 1; s[T.n] = 1;
  for (let x = 0; x < T.n; x++) {
    if (T.kind[x] === BREAK) { s[x] = 1; s[x + 1] = 1; continue; }
    if (!ENDS.test(T.w[x])) continue;
    let y = x + 1;
    while (y < T.n && T.gap[y] === '' && (ENDS.test(T.w[y]) || CLOSES.test(T.w[y]))) y++;
    if (y === T.n || T.gap[y] !== '' || /[。．！？]/.test(T.w[x])) s[y] = 1;
    x = y - 1;
  }
  return s;
}

// slide(T, starts, x0, x1): words only one text has, that could as well be
// said to be a little earlier or later ("[went. I] saw", "I [went. I] saw"):
// how far to move them (−, +) so that they begin and end where a sentence does.
function slide(T, starts, x0, x1, lo, hi) {
  const same = (x, y) => T.w[x] === T.w[y] && T.gap[x] === T.gap[y];
  const line = (x) => x === 0 || x === T.n || T.kind[x - 1] === BREAK;
  const score = (d) => {
    const s = x0 + d, e = x1 + d;
    return (line(s) ? 4 : starts[s] ? 3 : T.kind[s - 1] === MARK ? 1 : 0) + (line(e) ? 4 : starts[e] ? 3 : 0);
  };
  let best = 0, top = score(0);
  for (let d = 1; x1 + d <= hi && same(x0 + d - 1, x1 + d - 1); d++) { const v = score(d); if (v > top) { top = v; best = d; } }
  for (let d = -1; x0 + d >= lo && same(x0 + d, x1 + d); d--) { const v = score(d); if (v > top) { top = v; best = d; } }
  return best;
}

function tidy(A, B, m) {
  const sa = sentenceStarts(A), sb = sentenceStarts(B);
  // 1. begin and end where a sentence does
  let rs = regions(A, B, m);
  rs.forEach(([i0, i1, j0, j1], x) => {
    const lo = x ? rs[x - 1] : null, hi = rs[x + 1];
    if (i0 === i1) {
      const from = lo ? lo[3] : 0;
      const d = slide(B, sb, j0, j1, from, hi ? hi[2] : B.n);
      if (d > 0) for (let e = 0; e < d; e++) m[i0 + e] = j0 + e;
      if (d < 0) for (let e = 1; e <= -d; e++) m[i0 - e] = j1 - e;
      if (d) rs[x] = [i0 + d, i1 + d, j0 + d, j1 + d];
    } else if (j0 === j1) {
      const d = slide(A, sa, i0, i1, lo ? lo[1] : 0, hi ? hi[0] : A.n);
      if (d > 0) for (let e = 0; e < d; e++) { m[i0 + e] = j0 + e; m[i1 + e] = -1; }
      if (d < 0) for (let e = 1; e <= -d; e++) { m[i1 - e] = j0 - e; m[i0 - e] = -1; }
      if (d) rs[x] = [i0 + d, i1 + d, j0 + d, j1 + d];
    }
  });
  // 2. a small word left alone between two rewritten phrases goes with them
  for (let again = true; again;) {
    again = false;
    rs = regions(A, B, m);
    for (let x = 1; x < rs.length; x++) {
      const [p, q] = [rs[x - 1], rs[x]];
      const size = (r) => Math.max(letters(A, r[0], r[1]), letters(B, r[2], r[3]));
      const words = (r) => Math.max(count(A, r[0], r[1]), count(B, r[2], r[3]));
      let across = false;
      for (let i = p[1]; i < q[0]; i++) if (A.kind[i] === BREAK) across = true;
      if (across || words(p) < 2 || words(q) < 2) continue;
      if (Math.max(1, letters(A, p[1], q[0])) * 4 <= Math.min(size(p), size(q))) {
        unmatch(m, p[1], q[0]);
        rs[x] = [p[0], q[1], p[2], q[3]];
        again = true;
      }
    }
  }
  // 3. a sentence with little left of it is one change
  rs = regions(A, B, m);
  let from = [0, 0], changes = 0, x = 0;
  const close = (i, j) => {
    if (changes > 1) {
      let kept = 0;
      for (let k = from[0]; k < i; k++) if (m[k] >= 0 && A.kind[k] === WORD) kept += A.w[k].length;
      if (6 * kept < letters(A, from[0], i) + letters(B, from[1], j)) unmatch(m, from[0], i);
    }
    from = [i, j]; changes = 0;
  };
  for (let i = 0, j = 0; i <= A.n && j <= B.n;) {
    if (sa[i] && sb[j]) close(i, j);
    if (x < rs.length && rs[x][0] === i && rs[x][2] === j) { changes++; i = rs[x][1]; j = rs[x][3]; x++; if (sa[i] && sb[j]) close(i, j); if (i === A.n && j === B.n) break; }
    i++; j++;
  }
}

// ── parts ────────────────────────────────────────────────────────────────
function push(parts, old, now) {
  if (old === now) {
    if (!old) return;
    const last = parts[parts.length - 1];
    if (last && last.same !== undefined) last.same += old; else parts.push({ same: old });
    return;
  }
  // the blanks both sides begin or end with stay outside of the change
  let s = 0, e = 0;
  const most = Math.min(old.length, now.length);
  while (s < most && old[s] === now[s] && /\s/.test(old[s])) s++;
  while (e < most - s && old[old.length - 1 - e] === now[now.length - 1 - e] && /\s/.test(old[old.length - 1 - e])) e++;
  if (s) push(parts, old.slice(0, s), old.slice(0, s));
  const x = old.slice(s, old.length - e), y = now.slice(s, now.length - e);
  const last = parts[parts.length - 1];
  if (last && last.same === undefined) { last.old += x; last.new += y; } else parts.push({ old: x, new: y });
  if (e) { const t = old.slice(old.length - e); push(parts, t, t); }
}

function compare(before, after) {
  const A = tokens(before), B = tokens(after);
  const ids = new Map(), rare = [];
  const number = (T) => Int32Array.from(T.w, (w, x) => {
    let id = ids.get(w);
    if (id === undefined) { id = ids.size; ids.set(w, id); rare.push(T.kind[x] === WORD ? 1 : 0); }
    return id;
  });
  const m = matches(number(A), number(B), rare);
  tidy(A, B, m);
  const parts = [];
  let i = 0, j = 0;
  const text = (T, x0, x1) => { let s = T.gap[x0]; for (let x = x0; x < x1; x++) s += T.w[x] + T.gap[x + 1]; return s; };
  while (i <= A.n || j <= B.n) {
    // what stands before the next word both have: blanks, or a change
    let i1 = i;
    while (i1 < A.n && m[i1] < 0) i1++;
    const j1 = i1 < A.n ? m[i1] : B.n;
    push(parts, text(A, i, i1), text(B, j, j1));
    if (i1 >= A.n) break;
    push(parts, A.w[i1], A.w[i1]);
    i = i1 + 1; j = j1 + 1;
  }
  return parts;
}

// Too long to compare word by word: the common lines at both ends stay, what
// is between them is one change.
function rough(before, after) {
  const a = before.split('\n'), b = after.split('\n');
  let s = 0, e = 0;
  const most = Math.min(a.length, b.length);
  while (s < most && a[s] === b[s]) s++;
  while (e < most - s && a[a.length - 1 - e] === b[b.length - 1 - e]) e++;
  const head = s ? `${a.slice(0, s).join('\n')}${s < a.length && s < b.length ? '\n' : ''}` : '';
  const tail = e ? `${s + e < a.length && s + e < b.length ? '\n' : ''}${a.slice(a.length - e).join('\n')}` : '';
  const parts = [];
  if (head) parts.push({ same: head });
  if (before.length + after.length > 2 * (head.length + tail.length)) parts.push({ old: before.slice(head.length, before.length - tail.length), new: after.slice(head.length, after.length - tail.length) });
  if (tail) parts.push({ same: tail });
  return parts;
}

const memo = new Map(); // the last few pairs: a tile renders again at every key it takes
/**
 * editParts(before, after): the parts of a suggested rewrite. All `same` and
 * `old` in their order are `before`, all `same` and `new` are `after` (line
 * endings as `\n`).
 */
export function editParts(before, after) {
  const a = String(before ?? '').replace(/\r\n?/g, '\n'), b = String(after ?? '').replace(/\r\n?/g, '\n');
  const key = `${a.length}:${a}${b}`;
  let parts = memo.get(key);
  if (!parts) {
    parts = a === b ? (a ? [{ same: a }] : []) : a.length > EDITS_MAX || b.length > EDITS_MAX ? rough(a, b) : compare(a, b);
    if (memo.size >= 8) memo.delete(memo.keys().next().value);
    memo.set(key, parts);
  }
  return parts;
}

/**
 * decide(parts, decisions): where a rewrite stands. `decisions` by change, in
 * reading order; one that is missing (or no such word) is open. → the
 * decisions, one per change; `text`, the whole text by them, a change still
 * open left as it was; `open`, how many are.
 */
export function decide(parts, decisions) {
  const given = Array.isArray(decisions) ? decisions : [];
  const out = [];
  let text = '', open = 0;
  for (const p of Array.isArray(parts) ? parts : []) {
    if (p?.same !== undefined) { text += p.same; continue; }
    const d = given[out.length] === 'accept' || given[out.length] === 'reject' ? given[out.length] : 'open';
    out.push(d);
    if (d === 'open') open++;
    text += (d === 'accept' ? p?.new : p?.old) ?? '';
  }
  return { decisions: out, text, open };
}

const named = (s) => (/\S/.test(s) ? `“${s.trim().replace(/\s+/g, ' ')}”` : s.includes('\n') ? 'a line break' : 'a space');
/** editWords({old, new}, decision): a change as it is read out. */
export function editWords(p, decision = 'open') {
  const what = p?.old && p?.new ? `replaces ${named(p.old)} with ${named(p.new)}` : p?.old ? `removes ${named(p.old)}` : `adds ${named(p?.new ?? '')}`;
  return what + ({ accept: ', accepted', reject: ', rejected' }[decision] ?? '');
}

/** nextOpen(decisions, from): the change to go to after `from` was decided: the next one open, else the first, else it stays. */
export function nextOpen(decisions, from) {
  const after = decisions.indexOf('open', from + 1), first = decisions.indexOf('open');
  return after >= 0 ? after : first >= 0 ? first : from;
}
