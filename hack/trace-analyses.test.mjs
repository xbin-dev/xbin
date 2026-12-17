// hack/trace-analyses.test.mjs — the kit's side of analyses (D356, kit
// revision 3): the findings handed as hints (store.js hintsOf) keep to the
// contract's bounds; HttpSource and the cached source stop an analysis
// (POST …/analyses/<id>/stop); a start hands the kit's findings, and a
// running one's progress and spend are followed until it ends.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { LIMITS } from '../web/trace/model/shapes.js';
import { hintsOf, Dbg } from '../web/trace/store.js';
import { HttpSource } from '../web/trace/sources/http.js';
import { cachedSource } from '../web/trace/sources/cache.js';
import { TRACE } from '../web/trace/rev.js';

const finding = (i, over = {}) => ({ id: `f${i}`, detector: 'tool-loop', severity: i % 3 ? 'info' : 'bad', title: `t${i}`, text: 'x'.repeat(50), refs: ['call:1'], calls: [1, 2], possible: false, data: { n: i }, ...over });

test('hints: the most severe first, at most LIMITS.hints, 64 KiB of JSON', () => {
  assert.equal(LIMITS.hints, 64);
  const h = hintsOf(Array.from({ length: 200 }, (_, i) => finding(i)));
  assert.equal(h.length, 64);
  assert.equal(h[0].severity, 'bad');
  const big = hintsOf(Array.from({ length: 64 }, (_, i) => finding(i, { data: { blob: 'y'.repeat(4000) } })));
  assert.ok(JSON.stringify(big).length <= 65536 && big.length === 64 && big.every((f) => Object.keys(f.data).length === 0), 'data dropped first');
  const huge = hintsOf(Array.from({ length: 64 }, (_, i) => finding(i, { text: 'z'.repeat(5000) })));
  assert.ok(JSON.stringify(huge).length <= 65536, 'rows past the bound go');
  for (const f of h) assert.deepEqual(Object.keys(f).sort(), ['calls', 'data', 'detector', 'id', 'possible', 'refs', 'severity', 'text', 'title']);
});

test('stopAnalysis: a POST to …/analyses/<id>/stop through HttpSource and the cached source (rev. 3)', async () => {
  assert.ok(TRACE >= 3);
  const seen = [];
  const fetchFn = async (url, init) => { seen.push([init.method, url]); return { ok: true, json: async () => ({ id: 'a1', status: 'stopped' }) }; };
  const src = cachedSource(HttpSource('/runs/7/trace', fetchFn));
  const a = await src.stopAnalysis({ id: 'a1' });
  assert.equal(a.status, 'stopped');
  assert.deepEqual(seen, [['POST', '/runs/7/trace/analyses/a1/stop']]);
  assert.equal(typeof cachedSource({ analyses() {} }).stopAnalysis, 'undefined', 'a source without it: none');
});

test('analyse: the kit\'s findings go as hints; progress and spend followed to the end', async () => {
  const states = ['running', 'running', 'done'];
  let sent = null, polls = 0;
  const source = {
    caps: { analyse: true },
    analyse: async (req) => { sent = req; return { id: 'a9', status: 'running', budget: { calls: 16, tokens: 600000, windows: 0 } }; },
    analysis: async () => { const s = states[Math.min(polls++, states.length - 1)]; return { id: 'a9', status: s, progress: s === 'running' ? 'reading call 2' : '', used: { calls: polls, tokens: 1000 * polls, windows: 0 }, kind: 'why', target: { call: 2 }, answer: s === 'done' ? { claims: [] } : null, rounds: 1, rejected: [] }; },
  };
  const d = new Dbg({ source, host: { me: 'alice' } });
  d.findings = [finding(1), finding(3)];
  const seenProgress = [];
  const a = await d.analyse({ kind: 'why', target: { call: 2 }, question: 'why?' }, { every: 1, onState: (x) => seenProgress.push(x.progress) });
  assert.equal(sent.findings.length, 2);
  assert.equal(sent.findings[0].severity, 'bad');
  assert.equal(a.status, 'done');
  assert.ok(seenProgress.includes('reading call 2'));
  assert.equal(d.analyses[0].status, 'done');
  assert.equal(d.analyses[0].used.calls >= 2, true);
});
