// hack/trace-cite.test.mjs — the citation check (web/trace/model/cite.js,
// D356; docs/protocol/trace.md "Citation checks"), run by `make js-test`:
//   - sdk/acp/testdata/trace/cites.json, the vectors every implementation
//     runs (the analyst's Go host too), is what VECTORS below makes, and
//     each case answers as it says — whatever the reads' range size;
//   - golden.json's two analyses: the citation the host moved, the one it
//     rejected (with the words the analyst gets for its repair round);
//   - a huge part is read in ranges only.
// Regenerate the vectors with TRACE_CITES_WRITE=1 node --test hack/trace-cite.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { sha256Hex } from '../web/trace/model/sha256.js';
import { synth } from '../web/trace/model/synth.js';
import { validate } from '../web/trace/model/validate.js';
import { LIMITS } from '../web/trace/model/shapes.js';
import { checkCite, verifyCites, partReader, normWs, WHY, repairText } from '../web/trace/model/cite.js';

const FILE = new URL('../sdk/acp/testdata/trace/cites.json', import.meta.url);
const GOLDEN_FILE = new URL('../sdk/acp/testdata/trace/golden.json', import.meta.url);
const GOLDEN = Object.freeze({ seed: 7, calls: 64, scale: 0.1, budget: 6000 });

// ---- the vectors -------------------------------------------------------------------------
const TEXTS = {
  agents: '# AGENTS.md\n\nAlways run the whole test suite before you report. Keep commits small.\n',
  task: '# Task\nFix it — the fix should hold under load (go test -count=50).\n',
  crlf: 'line one\r\nline   two\tthree four\u0085five\n',
  astral: 'x \u{1D465} marks the spot \u{1D465} again',
  combining: 'Café au lait — naïve',
  twice: 'go test ./... and then go test ./... again',
  overlap: 'aaa',
  edgeA: 'Always run the whole test',
  edgeB: ' suite before you report.',
  dup1: 'A shared sentence here.',
  dup2: 'And a shared sentence here.',
};
const GEN = { huge: { repeat: 'lorem ipsum dolor sit amet ', count: 12000, tail: 'the needle is here.' } };
const genText = (g) => g.repeat.repeat(g.count) + g.tail;
const text = (name) => TEXTS[name] ?? genText(GEN[name]);
const H = Object.fromEntries([...Object.keys(TEXTS), ...Object.keys(GEN)].map((n) => [n, sha256Hex(text(n))]));
const at = (name, quote, k = 0) => { let i = -1; for (let n = 0; n <= k; n++) i = text(name).indexOf(quote, i + 1); return [i, i + quote.length]; };
const cite = (name, quote, [start, end]) => ({ part: H[name] || name, start, end, quote });
const ok = (extra = {}) => ({ ok: true, ...extra });
const fixed = (name, range) => ({ ok: true, fixed: true, part: H[name], start: range[0], end: range[1] });
const no = (why) => ({ ok: false, why });
const NONE = '0'.repeat(64);

const VECTORS = [
  ['the range holds the quote', cite('agents', 'Always run the whole test suite before you report.', at('agents', 'Always run the whole test suite before you report.')), [], ok()],
  ['whitespace runs are one space: in the quote', cite('agents', 'Always  run the whole\ntest suite', at('agents', 'Always run the whole test suite')), [], ok()],
  ['whitespace runs are one space: the range\'s own, at its ends too', cite('agents', 'Keep commits small.', [at('agents', 'Keep commits small.')[0] - 1, at('agents', 'Keep commits small.')[1] + 1]), [], ok()],
  ['no-break space in the quote', cite('agents', 'Keep commits small.', at('agents', 'Keep commits small.')), [], ok()],
  ['CR LF, tabs, no-break space and U+0085 in the text', cite('crlf', 'one line two three four five', [5, text('crlf').length - 1]), [], ok()],
  ['the range is wrong, the quote once in the part: moved', cite('agents', 'Keep commits small.', [0, 19]), [], fixed('agents', at('agents', 'Keep commits small.'))],
  ['moved over whitespace that differs', cite('crlf', 'two three', [0, 9]), [], fixed('crlf', [text('crlf').indexOf('two'), text('crlf').indexOf('three') + 5])],
  ['the range past the part\'s end: moved', cite('agents', 'Keep commits small.', [100, 300]), [], fixed('agents', at('agents', 'Keep commits small.'))],
  ['twice in the part, the range on one: verified', cite('twice', 'go test ./...', at('twice', 'go test ./...', 1)), [], ok()],
  ['twice in the part, the range on neither: rejected', cite('twice', 'go test ./...', [3, 16]), [], no(WHY.twicePart)],
  ['occurrences overlap: each counts', cite('overlap', 'aa', [0, 1]), [], no(WHY.twicePart)],
  ['not in the part, once in the request: part and range moved', cite('agents', 'the fix should hold under load', [0, 30]), ['agents', 'task'], fixed('task', at('task', 'the fix should hold under load'))],
  ['an unknown part, the quote once in the request: moved', { part: NONE, start: 0, end: 18, quote: 'Keep commits small.' }, ['agents', 'task'], fixed('agents', at('agents', 'Keep commits small.'))],
  ['not in the part, twice in the request: rejected', cite('agents', 'shared sentence here.', [0, 21]), ['agents', 'dup1', 'dup2'], no(WHY.twiceRequest)],
  ['nowhere: rejected', cite('agents', 'run every test twice', [0, 20]), ['agents', 'task'], no(WHY.nowhere)],
  ['nowhere, no request to look in', cite('agents', 'run every test twice', [0, 20]), [], no(WHY.nowherePart)],
  ['an empty quote', cite('agents', ' \n\t ', [0, 2]), ['agents'], no(WHY.empty)],
  ['a quote across two parts is in neither', cite('edgeA', 'the whole test suite', [0, 20]), ['edgeA', 'edgeB'], no(WHY.nowhere)],
  ['offsets are UTF-16 units: an astral character is two', cite('astral', '\u{1D465} marks', [2, 10]), [], ok()],
  ['a range that splits a character is wrong: moved', cite('astral', '\u{1D465} marks', [3, 10]), [], fixed('astral', [2, 10])],
  ['an astral character twice', cite('astral', '\u{1D465}', [0, 1]), [], no(WHY.twicePart)],
  ['a combining mark is a unit of its own', cite('combining', 'Café au', [0, 8]), [], ok()],
  ['no Unicode normalisation: é precomposed is not e and U+0301', cite('combining', 'Café au lait', [0, 12]), [], no(WHY.nowherePart)],
  ['a huge part, the quote at its end: found in ranges', cite('huge', 'the needle is here.', [0, 19]), [], fixed('huge', [genText(GEN.huge).length - 19, genText(GEN.huge).length])],
];

function vectors() {
  return {
    comment: 'The citation check of docs/protocol/trace.md ("Citation checks"), as cases every implementation runs: a cite, the request\'s parts, and what the check answers. ' +
      'Parts are text parts (their hash is the SHA-256 of their text; `gen` builds a long one: `repeat` `count` times, then `tail`). Offsets are UTF-16 units. ' +
      'Generated by hack/trace-cite.test.mjs (TRACE_CITES_WRITE=1 node --test hack/trace-cite.test.mjs).',
    whitespace: 'U+0009-U+000D U+0020 U+0085 U+00A0 U+1680 U+2000-U+200A U+2028 U+2029 U+202F U+205F U+3000 U+FEFF',
    why: WHY,
    parts: Object.fromEntries([...Object.entries(TEXTS).map(([n, t]) => [H[n], { name: n, text: t }]), ...Object.entries(GEN).map(([n, g]) => [H[n], { name: n, gen: g }])]),
    cases: VECTORS.map(([name, c, request, want]) => ({ name, cite: c, request: request.map((n) => H[n]), want })),
  };
}

/** A ranged reader over the vectors' parts, counting what it serves. */
function reader(parts, log = []) {
  return async (h, offset, limit) => {
    const p = parts[h];
    if (!p) return null;
    const t = p.text ?? genText(p.gen);
    let a = Math.min(offset, t.length);
    if (a > 0 && a < t.length && (t.charCodeAt(a) & 0xfc00) === 0xdc00) a--;
    let b = Math.min(t.length, a + Math.min(limit, LIMITS.partRange));
    if (b < t.length && b > a && (t.charCodeAt(b) & 0xfc00) === 0xdc00) b--;
    log.push({ h, offset, limit, served: b - a });
    return { text: t.slice(a, b), offset: a, end: b, units: t.length, enc: 'text' };
  };
}

test('cites.json is what VECTORS makes, and every case answers as it says, whatever the range size', async () => {
  const v = vectors();
  const out = JSON.stringify(v, null, 1) + '\n';
  if (process.env.TRACE_CITES_WRITE) writeFileSync(FILE, out);
  assert.ok(readFileSync(FILE, 'utf8') === out, 'sdk/acp/testdata/trace/cites.json is stale: TRACE_CITES_WRITE=1 node --test hack/trace-cite.test.mjs');
  for (const window of [7, 64, 4096, LIMITS.partText]) {
    const read = reader(v.parts);
    for (const c of v.cases) {
      const got = await checkCite(c.cite, read, c.request, window);
      for (const [k, x] of Object.entries(c.want)) assert.deepEqual(got[k], x, `${c.name} (ranges of ${window}): ${k}`);
      if (!c.want.fixed) assert.equal(got.fixed, undefined, `${c.name}: not moved`);
      if (got.ok && !got.fixed) assert.deepEqual([got.part, got.start, got.end], [c.cite.part, c.cite.start, c.cite.end], `${c.name}: kept as cited`);
      if (got.fixed) assert.equal(got.bytes, undefined, `${c.name}: a moved range drops its bytes`);
      assert.deepEqual(validate('Cite', got), [], c.name);
    }
  }
});

test('normWs: the whitespace set, collapsed and trimmed', () => {
  assert.equal(normWs(' a\t\tb\r\nc d\u0085e f　g﻿h '), 'a b c d e f g h');
  assert.equal(normWs('​'), '​', 'a zero-width space is not whitespace');
  assert.equal(normWs(''), '');
});

test('a huge part is read in ranges only', async () => {
  const v = vectors();
  const log = [];
  const c = v.cases.find((x) => x.name.startsWith('a huge part'));
  const got = await checkCite(c.cite, reader(v.parts, log), [], 65536);
  assert.ok(got.fixed);
  const units = genText(GEN.huge).length;
  assert.ok(units > LIMITS.partRange, 'larger than one read may be');
  assert.ok(log.every((r) => r.limit <= 65536 && r.served <= 65536), 'no read over the range size');
  assert.ok(log.length >= Math.ceil(units / 65536), `${log.length} reads`);
});

test('golden.json\'s analyses: the citation the host moved, the one it rejected, the repair round\'s words', async () => {
  const g = JSON.parse(readFileSync(GOLDEN_FILE, 'utf8'));
  const s = synth(GOLDEN);
  const read = partReader(s);
  const why = g.engine.analysis.a2;
  const recipe = g.engine.call[String(why.target.call)].request.recipe.filter((e) => e.h).map((e) => e.h);
  // the answer as the analyst wrote it: the second claim's range off, the third citing words that are not there
  const [rej] = why.rejected;
  const written = structuredClone(why.answer);
  for (const cl of written.claims) for (const c of cl.cites) { delete c.ok; delete c.fixed; }
  written.claims[1].cites[0].start += 7;
  written.claims[1].cites[0].end += 7;
  written.claims[2].cites = [{ part: rej.part, start: rej.start, end: rej.end, quote: rej.quote }];
  const first = await verifyCites(written, read, { request: recipe });
  assert.deepEqual(first.rejected, why.rejected, 'rejected with the golden\'s words');
  assert.equal(first.repair.count, 1);
  assert.match(first.repair.text, /claims\[2\]\.cites\[0\]: part [0-9a-f]{64}, range \[0, 20\), quote "run every test twice": the quote occurs nowhere/);
  assert.equal(first.answer.claims[2].supported, false);
  assert.deepEqual(first.answer.claims[2].cites, [rej], 'kept, marked, for the repair round');
  // after the last round: the form golden.json keeps
  const last = await verifyCites(written, read, { request: recipe, drop: true });
  const want = structuredClone(why.answer);
  for (const cl of want.claims) for (const c of cl.cites) if (c.fixed) delete c.bytes;
  assert.deepEqual(last.answer, want);
  assert.deepEqual(validate('Answer', last.answer), []);
  // the whole Analysis: its rejected list said again
  const ana = structuredClone(why);
  ana.answer = written;
  const whole = await verifyCites(ana, read, { request: recipe, drop: true });
  assert.deepEqual(whole.answer.rejected, why.rejected);
  assert.deepEqual(validate('Analysis', whole.answer), []);
  // the overview: every citation verifies where it stands, per item's own request
  const ov = g.engine.analysis.a1;
  const asked = [];
  const again = await verifyCites(ov.overview, read, { request: (item, path) => { asked.push(path); return recipe; } });
  assert.deepEqual(again.answer, ov.overview, 'verified as they are: nothing moved, nothing rejected');
  assert.deepEqual(asked, ['decisions[0]', 'problems[0]', 'problems[1]']);
});

test('repairText: one line per rejection, nothing when none', () => {
  assert.equal(repairText([]), '');
  const t = repairText([{ where: 'claims[0].cites[1]', part: 'ab'.repeat(32), start: 3, end: 9, quote: 'say "hi"', why: WHY.nowhere }]);
  assert.match(t, /^One citation could not be verified/);
  assert.ok(t.includes('- claims[0].cites[1]: part abab') && t.includes('quote "say \\"hi\\""'));
});
