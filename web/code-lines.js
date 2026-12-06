/**
 * code-lines.js — the tile window's editor's line diffs (D286), pure: no
 * DOM, no imports, so hack/code-lines.test.mjs runs it under node.
 *
 * Texts are compared a line at a time, split on the editor's own line
 * separator (`sep`: '\n', or '\r\n' for a file that has one — the editor
 * keeps a file's line ends, so both sides split the same way and an index
 * here is the editor's line number minus one).
 *
 *   diffLines(a, b)            → hunks [{a0, a1, b0, b1}]: lines a[a0..a1)
 *                                became b[b0..b1) (half-open, 0-based,
 *                                ascending, never touching)
 *   lineMarks(hunks, bLen)     → the changed-lines gutter: [{line, kind}],
 *                                kind 'add' | 'mod' | 'del' (a 'del' sits on
 *                                the line after the lines that went, or on
 *                                the last line with `below` when they were
 *                                at the end)
 *   hunkAt(hunks, line)        → the hunk a gutter mark at `line` stands for
 *   edits(aText, bText, sep)   → the character edits that turn aText into
 *                                bText, one per hunk: [{from, to, insert,
 *                                kind, a0, a1, b0, b1}] (offsets into aText)
 *                                — a proposal's chunks, a re-read's minimal
 *                                change (the cursor maps through it)
 *   lineEdits(aLines, bLines, sep, brk)  the same from lines, offsets
 *                                counting `brk` per line break: CodeMirror
 *                                counts 1 whatever the separator, so its
 *                                callers pass 1 (inserts still join with sep)
 *   editOf(aLines, bLines, h, sep, st) → one hunk's edit; its kind says
 *                                where it sits: 'rep' (lines replaced: from
 *                                a line's start to a line's end), 'ins'
 *                                (lines before line a0), 'insEnd' (after the
 *                                last line), 'del' (lines and the break after
 *                                them), 'delEnd' (the break before them, at
 *                                the end), 'delAll'
 *   applyEdits(text, edits)    → the text with those edits made
 *   patchOf(path, a, b, sep)   → a unified diff (3 lines of context) with
 *                                git's headers, for bx-code.js diffHTML
 *
 * The diff is Myers' O(ND) on lines, after the common head and tail are
 * set aside (a keystroke changes one line of a long file: D is 1). A
 * difference longer than MAX_D edits is one hunk for the whole middle —
 * never a stall while typing.
 */

export const MAX_D = 1500;

/** diffLines(a, b, maxD): the hunks that turn lines a into lines b. */
export function diffLines(a, b, maxD = MAX_D) {
  const n = a.length, m = b.length;
  let lo = 0;
  while (lo < n && lo < m && a[lo] === b[lo]) lo++;
  let hiA = n, hiB = m;
  while (hiA > lo && hiB > lo && a[hiA - 1] === b[hiB - 1]) { hiA--; hiB--; }
  if (lo === hiA && lo === hiB) return [];
  if (lo === hiA || lo === hiB) return [{ a0: lo, a1: hiA, b0: lo, b1: hiB }];
  // lines as small integers, so the inner loop compares numbers
  const ids = new Map();
  const idOf = (s) => { let v = ids.get(s); if (v === undefined) { v = ids.size; ids.set(s, v); } return v; };
  const A = new Int32Array(hiA - lo), B = new Int32Array(hiB - lo);
  for (let i = lo; i < hiA; i++) A[i - lo] = idOf(a[i]);
  for (let j = lo; j < hiB; j++) B[j - lo] = idOf(b[j]);
  const script = myers(A, B, maxD);
  if (!script) return [{ a0: lo, a1: hiA, b0: lo, b1: hiB }];
  return script.map((h) => ({ a0: h.a0 + lo, a1: h.a1 + lo, b0: h.b0 + lo, b1: h.b1 + lo }));
}

// myers(A, B, maxD): the shortest edit script as hunks, or null past maxD.
// The trace keeps, for each d, the diagonals -d..d of V (O(D²) memory).
function myers(A, B, maxD) {
  const n = A.length, m = B.length, max = n + m, off = max + 1;
  const v = new Int32Array(2 * max + 3);
  const trace = [];
  let found = -1;
  for (let d = 0; d <= Math.min(max, maxD); d++) {
    trace.push(v.slice(off - d, off + d + 1));
    for (let k = -d; k <= d; k += 2) {
      let x = (k === -d || (k !== d && v[off + k - 1] < v[off + k + 1])) ? v[off + k + 1] : v[off + k - 1] + 1;
      let y = x - k;
      while (x < n && y < m && A[x] === B[y]) { x++; y++; }
      v[off + k] = x;
      if (x >= n && y >= m) { found = d; break; }
    }
    if (found >= 0) break;
  }
  if (found < 0) return null;
  // walk back from (n, m): step d left (px, py) — an insertion of B[py]
  // (down) or a deletion of A[px] (right) — then ran a diagonal to (x, y)
  const ops = [];
  let x = n, y = m;
  for (let d = found; d > 0; d--) {
    const t = trace[d], at = (k) => t[k + d]; // t: diagonals -d..d of V before step d
    const k = x - y;
    const down = k === -d || (k !== d && at(k - 1) < at(k + 1));
    const pk = down ? k + 1 : k - 1;
    const px = at(pk), py = px - pk;
    ops.push({ ins: down, x: px, y: py });
    x = px; y = py;
  }
  ops.reverse();
  // join adjacent steps into hunks
  const hunks = [];
  for (const op of ops) {
    const a0 = op.x, b0 = op.y, a1 = op.ins ? op.x : op.x + 1, b1 = op.ins ? op.y + 1 : op.y;
    const last = hunks[hunks.length - 1];
    if (last && last.a1 === a0 && last.b1 === b0) { last.a1 = a1; last.b1 = b1; } else hunks.push({ a0, a1, b0, b1 });
  }
  return hunks;
}

/** lineMarks(hunks, bLen): the gutter's marks on the new text's lines. */
export function lineMarks(hunks, bLen) {
  const out = [];
  for (const h of hunks) {
    if (h.b1 > h.b0) {
      const kind = h.a1 > h.a0 ? 'mod' : 'add';
      for (let l = h.b0; l < h.b1; l++) out.push({ line: l, kind });
    } else if (h.b0 < bLen) out.push({ line: h.b0, kind: 'del' });
    else out.push({ line: Math.max(0, bLen - 1), kind: 'del', below: true });
  }
  return out;
}

/** hunkAt(hunks, line, bLen): the hunk whose mark is on `line`, or null. */
export function hunkAt(hunks, line, bLen = Infinity) {
  for (const h of hunks) {
    if (h.b1 > h.b0 ? line >= h.b0 && line < h.b1 : (h.b0 < bLen ? line === h.b0 : line === Math.max(0, bLen - 1))) return h;
  }
  return null;
}

// offsets of each line's start, `brk` counted per line break, and the end
function starts(lines, brk) {
  const s = new Array(lines.length + 1);
  let at = 0;
  for (let i = 0; i < lines.length; i++) { s[i] = at; at += lines[i].length + (i < lines.length - 1 ? brk : 0); }
  s[lines.length] = at;
  return s;
}

/** editOf(aLines, bLines, h, sep, st?): the character edit of one hunk in aLines (st: starts(aLines, brk)). */
export function editOf(aLines, bLines, h, sep, st = starts(aLines, sep.length)) {
  const n = aLines.length;
  const endOf = (i) => st[i] + aLines[i].length; // the end of line i's own text
  const ins = bLines.slice(h.b0, h.b1).join(sep);
  const base = { a0: h.a0, a1: h.a1, b0: h.b0, b1: h.b1 };
  if (h.a1 > h.a0 && h.b1 > h.b0) return { ...base, kind: 'rep', from: st[h.a0], to: endOf(h.a1 - 1), insert: ins };
  if (h.b1 > h.b0) { // lines inserted before a0 (or after the last line)
    if (h.a0 < n) return { ...base, kind: 'ins', from: st[h.a0], to: st[h.a0], insert: ins + sep };
    return { ...base, kind: 'insEnd', from: endOf(n - 1), to: endOf(n - 1), insert: sep + ins };
  }
  // lines a0..a1 removed, with one line break
  if (h.a1 < n) return { ...base, kind: 'del', from: st[h.a0], to: st[h.a1], insert: '' };
  if (h.a0 > 0) return { ...base, kind: 'delEnd', from: endOf(h.a0 - 1), to: endOf(n - 1), insert: '' };
  return { ...base, kind: 'delAll', from: 0, to: endOf(n - 1), insert: '' };
}

/** lineEdits(aLines, bLines, sep, brk): the edits that turn aLines into bLines; offsets count brk per break. */
export function lineEdits(aLines, bLines, sep = '\n', brk = sep.length) {
  const st = starts(aLines, brk);
  return diffLines(aLines, bLines).map((h) => editOf(aLines, bLines, h, sep, st));
}

/** edits(aText, bText, sep): the edits that turn aText into bText, one per hunk. */
export function edits(aText, bText, sep = '\n') {
  return lineEdits(aText.split(sep), bText.split(sep), sep);
}

/** applyEdits(text, edits): the edits (offsets into text, in document order, none overlapping) made. */
export function applyEdits(text, list) {
  let out = text;
  // from the end, so each offset still holds; two at one offset in their order
  const order = list.map((e, i) => [e, i]).sort((x, y) => y[0].from - x[0].from || y[1] - x[1]);
  for (const [e] of order) out = out.slice(0, e.from) + e.insert + out.slice(e.to);
  return out;
}

/** patchOf(path, aText, bText, sep, ctx): a unified diff of two texts ('' when equal). */
export function patchOf(path, aText, bText, sep = '\n', ctx = 3) {
  if (aText === bText) return '';
  const a = aText.split(sep), b = bText.split(sep);
  const hunks = diffLines(a, b);
  const out = [`diff --git a/${path} b/${path}`, `--- a/${path}`, `+++ b/${path}`];
  let i = 0;
  while (i < hunks.length) {
    // hunks closer than 2·ctx lines share one @@ block
    let j = i;
    while (j + 1 < hunks.length && hunks[j + 1].a0 - hunks[j].a1 <= 2 * ctx) j++;
    const a0 = Math.max(0, hunks[i].a0 - ctx), a1 = Math.min(a.length, hunks[j].a1 + ctx);
    const b0 = Math.max(0, hunks[i].b0 - ctx), b1 = Math.min(b.length, hunks[j].b1 + ctx);
    out.push(`@@ -${a0 + 1},${a1 - a0} +${b0 + 1},${b1 - b0} @@`);
    let x = a0;
    for (let k = i; k <= j; k++) {
      const h = hunks[k];
      for (; x < h.a0; x++) out.push(' ' + a[x]);
      for (let y = h.a0; y < h.a1; y++) out.push('-' + a[y]);
      for (let y = h.b0; y < h.b1; y++) out.push('+' + b[y]);
      x = h.a1;
    }
    for (; x < a1; x++) out.push(' ' + a[x]);
    i = j + 1;
  }
  return out.join('\n') + '\n';
}

/**
 * lineSep(text): the separator the editor keeps for a file — '\r\n' when
 * most of its line breaks are, else '\n'. Either way the text goes back
 * byte for byte: a break of the other kind stays a character in its line.
 */
export function lineSep(text) {
  const s = String(text);
  let crlf = 0, lf = 0;
  for (let i = s.indexOf('\n'); i >= 0; i = s.indexOf('\n', i + 1)) { if (i > 0 && s[i - 1] === '\r') crlf++; else lf++; }
  return crlf > lf ? '\r\n' : '\n';
}
