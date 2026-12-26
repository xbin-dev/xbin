// model/patch.js — two texts as the unified diff between them: hunks with
// three lines around each change, for the app's `diff` (a file's version
// against another, an edit a tool call made). Pure.
//
//   patchOf(before, after) → {patch, add, del} ('' and zeros when they are the same): hunks alone, for a `diff` whose
//                            `files` names the file

const AROUND = 3;
const CELLS = 1 << 20; // the longest-common-subsequence table's size: past it, all of the middle out and in

const linesOf = (s) => { const t = String(s ?? ''); return t === '' ? [] : t.replace(/\n$/, '').split('\n'); };

function opsOf(a, b) {
  let p = 0, s = 0;
  while (p < a.length && p < b.length && a[p] === b[p]) p++;
  while (s < a.length - p && s < b.length - p && a[a.length - 1 - s] === b[b.length - 1 - s]) s++;
  const x = a.slice(p, a.length - s), y = b.slice(p, b.length - s), n = x.length, m = y.length;
  const ops = a.slice(0, p).map((t) => [' ', t]);
  let i = 0, j = 0;
  if (n && m && n * m <= CELLS) {
    const w = m + 1, dp = new Uint32Array((n + 1) * w);
    for (let r = n - 1; r >= 0; r--) for (let c = m - 1; c >= 0; c--) dp[r * w + c] = x[r] === y[c] ? dp[(r + 1) * w + c + 1] + 1 : Math.max(dp[(r + 1) * w + c], dp[r * w + c + 1]);
    while (i < n && j < m) {
      if (x[i] === y[j]) { ops.push([' ', x[i]]); i++; j++; } else if (dp[(i + 1) * w + j] >= dp[i * w + j + 1]) ops.push(['-', x[i++]]); else ops.push(['+', y[j++]]);
    }
  }
  while (i < n) ops.push(['-', x[i++]]);
  while (j < m) ops.push(['+', y[j++]]);
  for (const t of a.slice(a.length - s)) ops.push([' ', t]);
  return ops;
}

export function patchOf(before, after) {
  const ops = opsOf(linesOf(before), linesOf(after));
  let add = 0, del = 0;
  for (const [k] of ops) { if (k === '+') add++; else if (k === '-') del++; }
  if (!add && !del) return { patch: '', add: 0, del: 0 };
  const out = [];
  for (let i = 0; i < ops.length;) {
    if (ops[i][0] === ' ') { i++; continue; }
    const from = Math.max(0, i - AROUND);
    let to = i;
    for (let quiet = 0, k = i; k < ops.length && quiet <= 2 * AROUND; k++) { if (ops[k][0] === ' ') quiet++; else { quiet = 0; to = k; } }
    to = Math.min(ops.length, to + 1 + AROUND);
    const count = (list, not) => list.filter(([k]) => k !== not).length;
    const head = ops.slice(0, from), hunk = ops.slice(from, to);
    const na = count(hunk, '+'), nb = count(hunk, '-');
    out.push(`@@ -${count(head, '+') + (na ? 1 : 0)},${na} +${count(head, '-') + (nb ? 1 : 0)},${nb} @@`, ...hunk.map(([k, t]) => k + t));
    i = to;
  }
  return { patch: out.join('\n') + '\n', add, del };
}
