// hack/code-lines.test.mjs — web/code-lines.js, the editor's line diffs
// (D286), run by `make js-test`: the hunks are a shortest script that turns
// one text into the other, the gutter's marks, the character edits (a
// proposal's chunks, a re-read's minimal change) that reproduce the new text
// exactly — CRLF files and files without a final newline included — and the
// unified diff the conflict view draws.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { diffLines, lineMarks, hunkAt, edits, lineEdits, editOf, applyEdits, patchOf, lineSep, MAX_D } from '../web/code-lines.js';

// a deterministic random source
function rng(seed) { let s = seed >>> 0; return () => { s = (s * 1664525 + 1013904223) >>> 0; return s / 2 ** 32; }; }

// the number of lines an LCS leaves out on both sides: what a shortest script costs
function lcsCost(a, b) {
  const dp = Array.from({ length: a.length + 1 }, () => new Array(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  return a.length + b.length - 2 * dp[0][0];
}

// replay hunks on a: b, if they are right
function replay(a, hunks, b) {
  const out = [];
  let x = 0;
  for (const h of hunks) {
    while (x < h.a0) out.push(a[x++]);
    out.push(...b.slice(h.b0, h.b1));
    x = h.a1;
  }
  while (x < a.length) out.push(a[x++]);
  return out;
}

test('one changed, added or removed line is one hunk; equal texts have none', () => {
  assert.deepEqual(diffLines(['a', 'b', 'c'], ['a', 'b', 'c']), []);
  assert.deepEqual(diffLines(['a', 'b', 'c'], ['a', 'B', 'c']), [{ a0: 1, a1: 2, b0: 1, b1: 2 }]);
  assert.deepEqual(diffLines(['a', 'c'], ['a', 'b', 'c']), [{ a0: 1, a1: 1, b0: 1, b1: 2 }]);
  assert.deepEqual(diffLines(['a', 'b', 'c'], ['a', 'c']), [{ a0: 1, a1: 2, b0: 1, b1: 1 }]);
  assert.deepEqual(diffLines([], ['x']), [{ a0: 0, a1: 0, b0: 0, b1: 1 }]);
});

test('hunks are a shortest edit script, ascending and apart, that turns a into b', () => {
  const r = rng(7);
  const words = ['a', 'b', 'c', 'd', 'e', 'f'];
  for (let i = 0; i < 400; i++) {
    const a = Array.from({ length: Math.floor(r() * 14) }, () => words[Math.floor(r() * words.length)]);
    const b = Array.from({ length: Math.floor(r() * 14) }, () => words[Math.floor(r() * words.length)]);
    const h = diffLines(a, b);
    assert.deepEqual(replay(a, h, b), b, `replay ${JSON.stringify([a, b, h])}`);
    const cost = h.reduce((s, x) => s + (x.a1 - x.a0) + (x.b1 - x.b0), 0);
    assert.equal(cost, lcsCost(a, b), `shortest ${JSON.stringify([a, b, h])}`);
    for (let k = 1; k < h.length; k++) assert.ok(h[k].a0 > h[k - 1].a1 || h[k].b0 > h[k - 1].b1, 'hunks never touch');
  }
});

test('past MAX_D edits the middle is one hunk, quickly', () => {
  const n = 6000;
  const a = Array.from({ length: n }, (_, i) => `line ${i}`);
  const b = a.map((l, i) => (i % 2 ? l + ' changed' : l));
  const t = Date.now();
  const h = diffLines(a, b);
  assert.ok(Date.now() - t < 2000, `took ${Date.now() - t} ms`);
  assert.equal(h.length, 1);
  assert.deepEqual(replay(a, h, b), b);
  // just under the cap, still exact
  const c = a.slice(), d = a.slice();
  for (let i = 0; i < 400; i++) d[i * 10] += ' x';
  const hd = diffLines(c, d);
  assert.equal(hd.length, 400);
  assert.ok(MAX_D >= 800);
});

test('a keystroke in a long file costs one line', () => {
  const a = Array.from({ length: 20000 }, (_, i) => `const v${i} = ${i};`);
  const b = a.slice(); b[12345] += ' // typed';
  const t = Date.now();
  assert.deepEqual(diffLines(a, b), [{ a0: 12345, a1: 12346, b0: 12345, b1: 12346 }]);
  assert.ok(Date.now() - t < 200, `took ${Date.now() - t} ms`);
});

test('the gutter marks added, changed and deleted lines; a click finds the hunk', () => {
  const head = ['package main', 'import "os"', 'func a() {}', 'func b() {}', 'func c() {}'];
  const now = ['package main', 'func a() { return }', 'func b() {}', 'func b2() {}', 'func c() {}'];
  const h = diffLines(head, now);
  const marks = lineMarks(h, now.length);
  // two old lines became one (changed), one line is new
  assert.deepEqual(marks, [{ line: 1, kind: 'mod' }, { line: 3, kind: 'add' }]);
  assert.equal(hunkAt(h, 3, now.length).b0, 3);
  assert.equal(hunkAt(h, 0, now.length), null);
  // deleted at the end: on the last line, below it
  const h2 = diffLines(['a', 'b', 'c'], ['a']);
  assert.deepEqual(lineMarks(h2, 1), [{ line: 0, kind: 'del', below: true }]);
  assert.equal(hunkAt(h2, 0, 1), h2[0]);
  // a new, untracked file: every line added (the editor's hunk for "no HEAD")
  assert.deepEqual(lineMarks([{ a0: 0, a1: 0, b0: 0, b1: 3 }], 3).map((m) => m.kind), ['add', 'add', 'add']);
});

test('edits reproduce the new text exactly: LF, CRLF, no final newline, empty files', () => {
  const cases = [
    ['', 'x'], ['x', ''], ['', ''], ['a\nb\nc', 'a\nc'], ['a\nb\nc', 'b'], ['a\nb\nc\n', 'a\nb\nc'], ['a\nb\nc', 'a\nb\nc\n'],
    ['a\r\nb\r\nc\r\n', 'a\r\nB\r\nc\r\nd\r\n'], ['one\ntwo', 'zero\none\ntwo\nthree'], ['x\ny\nz', 'q'],
  ];
  for (const [a, b] of cases) {
    const sep = lineSep(a + b);
    assert.equal(applyEdits(a, edits(a, b, sep)), b, JSON.stringify([a, b]));
  }
  const r = rng(11);
  const pick = () => ['foo', 'bar', '', 'baz', 'qux'][Math.floor(r() * 5)];
  for (let i = 0; i < 500; i++) {
    const sep = r() < 0.3 ? '\r\n' : '\n';
    const a = Array.from({ length: Math.floor(r() * 9) }, pick).join(sep);
    const b = Array.from({ length: Math.floor(r() * 9) }, pick).join(sep);
    const e = edits(a, b, sep);
    assert.equal(applyEdits(a, e), b, JSON.stringify([a, b, e]));
    for (let k = 1; k < e.length; k++) assert.ok(e[k].from >= e[k - 1].to, 'edits ascend and never overlap');
  }
});

test('one hunk at a time: a subset of edits applies cleanly (accept some, reject others)', () => {
  const a = 'a\nb\nc\nd\ne\nf\ng', b = 'a\nB\nc\nd\nE\nf\ng\nh';
  const e = edits(a, b);
  assert.equal(e.length, 3);
  assert.equal(applyEdits(a, [e[0], e[2]]), 'a\nB\nc\nd\ne\nf\ng\nh');
  assert.equal(applyEdits(a, [e[1]]), 'a\nb\nc\nd\nE\nf\ng');
  // a reverted hunk: the edit from the new lines back to the old
  const al = a.split('\n'), bl = b.split('\n');
  const h = diffLines(al, bl)[1];
  const back = editOf(bl, al, { a0: h.b0, a1: h.b1, b0: h.a0, b1: h.a1 }, '\n');
  assert.equal(applyEdits(b, [back]), 'a\nB\nc\nd\ne\nf\ng\nh');
});

test('CodeMirror\'s offsets: one position per line break, inserts in the file\'s own line ends; the kinds', () => {
  const a = 'one\r\ntwo\r\nthree', b = 'one\r\n2\r\nthree\r\nfour';
  const al = a.split('\r\n'), bl = b.split('\r\n');
  const e = lineEdits(al, bl, '\r\n', 1);
  assert.deepEqual(e.map((x) => [x.kind, x.from, x.to, x.insert]), [['rep', 4, 7, '2'], ['insEnd', 13, 13, '\r\nfour']]);
  // the same edits on the text CodeMirror would hold ('\n' standing for each break)
  const lf = applyEdits(al.join('\n'), e.map((x) => ({ ...x, insert: x.insert.replaceAll('\r\n', '\n') })));
  assert.equal(lf, bl.join('\n'));
  const kinds = (x, y) => edits(x, y).map((k) => k.kind);
  assert.deepEqual(kinds('a\nb', 'x\na\nb'), ['ins']);
  assert.deepEqual(kinds('a\nb\nc', 'a\nc'), ['del']);
  assert.deepEqual(kinds('a\nb\nc', 'a'), ['delEnd']);
});

test('lineSep: the kind most line breaks are; the text round-trips either way', () => {
  assert.equal(lineSep('a\nb\n'), '\n');
  assert.equal(lineSep('a\r\nb\r\n'), '\r\n');
  assert.equal(lineSep('a\r\nb\nc\nd\n'), '\n', 'one CRLF in an LF file stays a character');
  assert.equal(lineSep(''), '\n');
  for (const x of ['a\r\nb\nc', 'x\r\ny\r\nz\n']) assert.equal(x.split(lineSep(x)).join(lineSep(x)), x);
});

test('patchOf: a unified diff with headers, context and joined hunks', () => {
  assert.equal(patchOf('x.go', 'same', 'same'), '');
  const p = patchOf('x.go', 'a\nb\nc\nd\ne\nf\ng\nh\ni\nj', 'a\nB\nc\nd\ne\nf\ng\nH\ni\nj');
  assert.ok(p.startsWith('diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1,10 +1,10 @@\n a\n-b\n+B\n'), p);
  assert.ok(p.endsWith('-h\n+H\n i\n j\n'), p);
  const far = patchOf('y', Array.from({ length: 30 }, (_, i) => `l${i}`).join('\n'), Array.from({ length: 30 }, (_, i) => (i === 2 || i === 25 ? `L${i}` : `l${i}`)).join('\n'));
  assert.equal(far.match(/^@@/gm).length, 2, far);
});
