// hack/trace3d.test.mjs — the pure parts of the debugger's creative views
// (web/trace/views3d/, web/trace/gl/): MinHash and Jaccard, PCA, the force
// layout's determinism, the volume's geometry from recipes, level of detail,
// the state model on synth()'s planted scenarios, the influence graph, and
// the 3D code's size budget. `make js-test` runs it.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { gzipSync } from 'node:zlib';
import { join } from 'node:path';
import { synth } from '../web/trace/model/synth.js';
import { checkExt } from '../web/trace/kit.js';
import { hashStr, seedsOf, signature, addHash, emptySig, jaccard, bitsOf, EMPTY } from '../web/trace/views3d/minhash.js';
import { pca } from '../web/trace/views3d/pca.js';
import { forceLayout } from '../web/trace/views3d/force.js';
import { pickSamples, coarseToFine, bins, niceStep, fmtTok } from '../web/trace/views3d/lod.js';
import { loadIndex, loadSteps, loadAnalyses, recipes, recipeOf, lanesOf } from '../web/trace/views3d/data.js';
import { buildVolume, columnAt, partAt, markedParts } from '../web/trace/views3d/volume-model.js';
import { stateModel, simOf, recurrence, embed, standouts } from '../web/trace/views3d/state-model.js';
import { buildInfluence, sentencesOf, tokensOf } from '../web/trace/views3d/influence-model.js';
import { VIEWS3D } from '../web/trace/views3d/index.js';
import { parseColor, rgba8, GROUPS } from '../web/trace/gl/colors.js';
import { mul, invert, perspective, lookAt, project, ray, hitZ } from '../web/trace/gl/math.js';

const ROOT = new URL('..', import.meta.url).pathname;
const range = (a, b) => Array.from({ length: b - a }, (_, i) => `m${a + i}`);

test('MinHash estimates Jaccard, grows one member at a time, and is deterministic', () => {
  const seeds = seedsOf(256, 3);
  const A = range(0, 200), B = range(100, 300); // |A∩B| 100, |A∪B| 300: 1/3
  const est = jaccard(signature(A, seeds), signature(B, seeds));
  assert.ok(Math.abs(est - 1 / 3) < 0.1, `estimate ${est}`);
  assert.equal(jaccard(signature(A, seeds), signature([...A].reverse(), seeds)), 1);
  assert.ok(jaccard(signature(range(0, 100), seeds), signature(range(500, 600), seeds)) < 0.06);
  const inc = emptySig(256);
  for (const m of A) addHash(inc, hashStr(m), seeds);
  assert.deepEqual([...inc], [...signature(A, seeds)]);
  assert.deepEqual([...seedsOf(8, 3)], [...seedsOf(8, 3)]);
  assert.notDeepEqual([...seedsOf(8, 3)], [...seedsOf(8, 4)]);
  // two empty sets have nothing to be alike in
  assert.equal(emptySig(4)[0], EMPTY);
  assert.equal(jaccard(emptySig(64), emptySig(64)), 0);
});

test('a signature\'s bits keep its similarity: their mean product ≈ J', () => {
  const seeds = seedsOf(512, 9);
  const a = signature(range(0, 300), seeds), b = signature(range(150, 450), seeds); // J = 1/3
  const x = new Float32Array(512), y = new Float32Array(512);
  bitsOf(a, 512, 0, x, 0); bitsOf(b, 512, 0, y, 0);
  let dot = 0;
  for (let i = 0; i < 512; i++) dot += x[i] * y[i];
  assert.ok(Math.abs(dot / 512 - 1 / 3) < 0.12, `mean product ${dot / 512}`);
});

test('PCA finds a line\'s direction, orders its components and repeats itself', () => {
  const n = 200, d = 3, X = new Float32Array(n * d);
  const dir = [0.6, 0.0, 0.8];
  for (let i = 0; i < n; i++) { const t = i / n - 0.5; for (let j = 0; j < d; j++) X[i * d + j] = dir[j] * t * 10 + ((i * 7 + j * 13) % 5) * 0.01; }
  const r = pca(X, n, d, 3);
  const c0 = [r.comps[0], r.comps[1], r.comps[2]];
  assert.ok(Math.abs(c0[0] * dir[0] + c0[1] * dir[1] + c0[2] * dir[2]) > 0.999);
  assert.ok(r.vals[0] >= r.vals[1] && r.vals[1] >= r.vals[2]);
  assert.deepEqual([...pca(X, n, d, 3).proj], [...r.proj]);
});

test('the force layout is deterministic for a seed, finite, and keeps its anchors\' order', () => {
  const n = 40;
  const edges = [];
  for (let i = 1; i < n; i++) edges.push([i % 7, i, 1]);
  const anchor = (i) => [i < 10 ? -0.9 : i < 30 ? 0 : 0.9, null];
  const a = forceLayout(n, edges, { seed: 5, anchor });
  const b = forceLayout(n, edges, { seed: 5, anchor });
  const c = forceLayout(n, edges, { seed: 6, anchor });
  assert.deepEqual([...a], [...b]);
  assert.notDeepEqual([...a], [...c]);
  assert.ok([...a].every(Number.isFinite));
  const meanX = (lo, hi) => { let s = 0; for (let i = lo; i < hi; i++) s += a[i * 2]; return s / (hi - lo); };
  assert.ok(meanX(0, 10) < meanX(10, 30) && meanX(10, 30) < meanX(30, 40));
  // past `exact` nodes the grid approximation runs, and is deterministic too
  const big = forceLayout(1200, [], { seed: 2, iters: 20 });
  assert.deepEqual([...big], [...forceLayout(1200, [], { seed: 2, iters: 20 })]);
  assert.ok([...big].every(Number.isFinite));
});

test('level of detail: samples keep the change points and fill in coarse to fine', () => {
  const L = 5000, lane = Array.from({ length: L }, (_, i) => i);
  const col = { flags: new Float64Array(L), cached: new Float64Array(L).fill(30000), in: new Float64Array(L).fill(40000) };
  col.flags[1234] = 8; // compacted
  col.cached[3000] = 100; // a cache drop
  const s = pickSamples(lane, col, 400);
  assert.ok(s.length <= 400);
  for (const r of [0, L - 1, 1233, 1234, 2999, 3000]) assert.ok(s.includes(r), `keeps ${r}`);
  assert.deepEqual(s, [...s].sort((a, b) => a - b));
  const order = coarseToFine(s, new Set([0, L - 1]));
  assert.equal(new Set(order).size, s.length);
  const first = order.slice(0, 18).sort((a, b) => a - b);
  let gap = 0;
  for (let i = 1; i < first.length; i++) gap = Math.max(gap, first[i] - first[i - 1]);
  assert.ok(gap <= L / 6, `after 18 reads the widest gap is ${gap}`);
  assert.deepEqual(pickSamples(lane.slice(0, 300), col, 400), lane.slice(0, 300));
  const bb = bins(10, 4);
  assert.equal(bb[0][0], 0); assert.equal(bb.at(-1)[1], 10);
  for (let i = 1; i < bb.length; i++) assert.equal(bb[i][0], bb[i - 1][1]);
  assert.equal(niceStep(37), 50); assert.equal(fmtTok(12400), '12k'); assert.equal(fmtTok(950), '950');
});

/** A recipe from parts: [hash, tokens, kind] in order. */
const mk = (n, list) => recipeOf({ n, request: { truth: 'exact', litTokens: 0 } }, list.map(([h, tokens, kind = 'msg.tool']) => ({ h, kind, tokens })));

test('the volume\'s ribbons follow a part while it stays in place; a divergence is where a request first differs', () => {
  const index = { count: 3, n: Int32Array.from([1, 2, 3]), col: { cached: Float64Array.from([0, 3000, 1000]), in: Float64Array.from([3000, 3500, 5000]), flags: new Float64Array(3), at: new Float64Array(3) }, dict: {} };
  const loaded = new Map([
    [0, mk(1, [['p1', 1000, 'sys.base'], ['p2', 2000]])],
    [1, mk(2, [['p1', 1000, 'sys.base'], ['p2', 2000], ['p3', 500]])],
    [2, mk(3, [['p1', 1000, 'sys.base'], ['pX', 1500, 'sys.notes'], ['p2', 2000], ['p3', 500]])], // a note inserted early lifts p2 and p3
  ]);
  const v = buildVolume({ index, lane: [0, 1, 2], loaded });
  const R = v.ribbons;
  const of = (h) => [...Array(R.count).keys()].filter((i) => R.hash[i] === h).map((i) => [R.xa[i], R.xb[i], R.y[i]]);
  assert.deepEqual(of('p1'), [[0, 3, 0]]); // in place throughout: one ribbon
  assert.deepEqual(of('p2'), [[0, 2, 1000], [2, 3, 2500]]); // lifted at call 3: a new ribbon
  assert.deepEqual(of('p3'), [[1, 2, 3000], [2, 3, 4500]]);
  assert.equal(v.columns[1].div, 3000); // call 2 only appended
  assert.equal(v.columns[2].div, 1000); // call 3 differs from 1,000 tokens up
  assert.equal(v.callouts.length, 1);
  assert.equal(v.callouts[0].kind, 'sys.notes');
  assert.equal(v.callouts[0].uncached, 4000); // 5,000 in, 1,000 from cache
  assert.equal(partAt(columnAt(v, 2.5), 1200).h, 'pX');
  assert.equal(columnAt(v, 3.5), null);
  // every part entry of every column is covered by exactly one ribbon there
  for (const c of v.columns) c.recipe.h.forEach((h, k) => {
    const hits = [...Array(R.count).keys()].filter((i) => R.hash[i] === h && R.xa[i] <= c.x0 && R.xb[i] >= c.x1 && Math.abs(R.y[i] - c.recipe.off[k]) < 1e-6);
    assert.equal(hits.length, 1, `${h} at call ${c.n}`);
  });
});

test('the volume on synth(): the notes write, the compaction and the loop are where they were planted', async () => {
  const src = synth({ seed: 1, calls: 200 });
  const head = await src.head();
  const index = await loadIndex(src), steps = await loadSteps(src);
  const lane = lanesOf(index).get('r1');
  const coarse = buildVolume({ index, lane, loaded: new Map(), steps, t0: head.t0 });
  assert.ok(coarse.coarse && coarse.columns.length === lane.length);
  const R = recipes(src);
  const loaded = new Map();
  for (const r of lane) loaded.set(r, await R.get(index.n[r]));
  const v = buildVolume({ index, lane, loaded, steps, t0: head.t0 });
  const cc = src.planted.find((p) => p.scenario === 'cacheCollapse');
  const k = v.callouts.find((c) => c.n === cc.call);
  assert.ok(k, `a callout at call ${cc.call}`);
  assert.equal(k.kind, 'sys.notes');
  assert.equal(v.callouts[0].n, cc.call, 'the notes write is the biggest early change');
  const drop = src.planted.find((p) => p.scenario === 'dropInstruction');
  const cmp = steps.find((s) => s.kind === 'compaction' && s.id === drop.compaction);
  assert.ok(v.marks.some((m) => m.kind === 'compaction' && index.n[lane[m.x]] === cmp.after));
  const loop = src.planted.find((p) => p.scenario === 'loop');
  assert.ok(v.repeats.has(loop.result), 'the loop\'s result, three times in three calls running, is marked');
  assert.equal(v.repeats.size, 1, 'and nothing else is');
  const findings = (await src.findings({})).items;
  const marked = markedParts(v, findings);
  assert.equal(marked.get(drop.part)?.sev, 'bad');
  assert.equal(marked.get(cc.part)?.sev, 'warn');
});

test('the state model: the planted loop is a block, compactions and sub-runs stand out', async () => {
  const src = synth({ seed: 1, calls: 200 });
  const head = await src.head();
  const m = stateModel({ index: await loadIndex(src), steps: await loadSteps(src), t0: head.t0 });
  const at = (n) => m.items.findIndex((x) => x.n === n);
  const loop = src.planted.find((p) => p.scenario === 'loop');
  // the calls that answer the loop's tool calls: the next call of each
  const a = at(loop.calls[0]) + 1, b = at(loop.calls[1]) + 1;
  for (let i = a; i < b; i++) for (let j = i + 1; j <= b; j++) assert.equal(simOf(m, i, j, 'actions'), 1, `${i}/${j}`);
  assert.ok(simOf(m, a - 2, a - 1, 'actions') < 0.2);
  const so = standouts(m);
  const rep = so.filter((x) => x.kind === 'repeat');
  assert.equal(rep.length, 1);
  assert.ok(Math.abs(rep[0].a - (a - 1)) <= 1 && Math.abs(rep[0].b - b) <= 1, JSON.stringify(rep[0]));
  const drop = src.planted.find((p) => p.scenario === 'dropInstruction');
  const cmp = (await loadSteps(src)).find((s) => s.kind === 'compaction' && s.id === drop.compaction);
  assert.ok(so.some((x) => x.kind === 'compaction' && m.items[x.a].n === cmp.after));
  const sub = src.planted.find((p) => p.scenario === 'subRuns');
  assert.ok(so.some((x) => x.kind === 'run' && m.items[x.a].n === sub.calls[0] && m.items[x.b].n === sub.calls[1]));
  const rec = recurrence(m, 'both', 0, m.N, 64);
  for (let i = 0; i < rec.B; i++) { assert.equal(rec.cells[i * rec.B + i], 1); for (let j = 0; j < rec.B; j++) assert.equal(rec.cells[i * rec.B + j], rec.cells[j * rec.B + i]); }
  const e = embed(m, 'context');
  assert.equal(e.xyz.length, m.N * 3);
  assert.ok([...e.xyz].every((v) => Number.isFinite(v) && Math.abs(v) <= 1 + 1e-6));
  assert.deepEqual([...embed(m, 'context').xyz], [...e.xyz]);
});

test('the state model on an event log only: a state per tool call', async () => {
  const src = synth({ seed: 1, calls: 200, flavor: 'acp' });
  const m = stateModel({ index: await loadIndex(src), steps: await loadSteps(src), t0: 0 });
  assert.equal(m.kind, 'tools');
  assert.ok(m.N > 50);
  assert.ok(standouts(m).some((x) => x.kind === 'repeat'), 'the loop shows as tool calls repeating');
});

test('the influence graph: the cited sentence drives, rejections and unsupported claims are counted, possible edges need rare words', async () => {
  const src = synth({ seed: 1, calls: 200 });
  const steps = await loadSteps(src), analyses = await loadAnalyses(src);
  assert.equal(analyses.length, 2);
  const hashes = new Set();
  for (const s of steps) if ((s.kind === 'msg' && s.role === 'user') || s.kind === 'steer' || s.kind === 'memory') hashes.add(s.part);
  for (const an of analyses) for (const x of [...(an.overview?.decisions || []), ...(an.overview?.problems || []), ...(an.answer?.claims || [])]) for (const c of x.cites) hashes.add(c.part);
  const index = await loadIndex(src);
  const rc = await recipes(src).get(index.n[lanesOf(index).get('r1')[0]]);
  rc.h.forEach((h, k) => { if (rc.kind[k].startsWith('sys.') || rc.kind[k] === 'instr.file') hashes.add(h); });
  const parts = new Map();
  const list = [...hashes];
  for (let i = 0; i < list.length; i += 64) for (const p of (await src.parts({ hashes: list.slice(i, i + 64), limit: 8000 })).parts) parts.set(p.h, p);
  const directive = list.filter((h) => /^(sys\.|instr\.|msg\.user)/.test(parts.get(h)?.kind || '') && parts.get(h).kind !== 'sys.date');
  const G = buildInfluence({ analyses, parts, directive, tools: steps.filter((s) => s.kind === 'tool') });
  const why = src.planted.find((p) => p.scenario === 'why');
  assert.equal(G.drivers[0].h, why.part);
  assert.equal(G.drivers[0].text, why.quote);
  assert.equal(G.drivers[0].explains, 2);
  assert.equal(G.rejected, 1);
  assert.equal(G.unsupported, 1);
  const notes = src.planted.find((p) => p.scenario === 'cacheCollapse').part;
  const noteNode = G.nodes.find((x) => x.type === 'S' && x.h === notes);
  assert.ok(noteNode, 'the rewritten note links to the commands that use it');
  assert.ok(G.edges.some((e) => e.kind === 'possible' && [e.a, e.b].includes(noteNode.i) && [G.nodes[e.a], G.nodes[e.b]].some((x) => x.type === 'A' && /-count=50/.test(x.args))));
  assert.deepEqual(sentencesOf('Ran it (30.01s) in ./upload/. Then stop.').map((s) => s.text), ['Ran it (30.01s) in ./upload/.', 'Then stop.']);
  assert.deepEqual([...tokensOf('go test ./upload/ -count=50')], ['test', '/upload/', 'count=50']);
});

test('VIEWS3D are three views the kit takes, each loaded on demand', () => {
  assert.deepEqual(VIEWS3D.map((v) => v.id), ['volume', 'influence', 'state']);
  assert.deepEqual(checkExt({ id: 'views3d', views: VIEWS3D }), []);
  const index = readFileSync(join(ROOT, 'web/trace/views3d/index.js'), 'utf8');
  assert.ok(!/^import /m.test(index), 'index.js imports nothing up front');
});

test('the renderer\'s math and colours', () => {
  const vp = mul(perspective(0.8, 1.5, 0.1, 100), lookAt([0, 0, 5], [0, 0, 0], [0, 1, 0]));
  const s = project(vp, [0, 0, 0], 300, 200);
  assert.ok(Math.abs(s[0] - 150) < 1e-3 && Math.abs(s[1] - 100) < 1e-3);
  const r = ray(invert(vp), 150, 100, 300, 200);
  const hit = hitZ(r, 0);
  assert.ok(Math.abs(hit[0]) < 1e-3 && Math.abs(hit[1]) < 1e-3);
  assert.deepEqual(parseColor('rgb(255, 0, 51)').map((v) => +v.toFixed(2)), [1, 0, 0.2, 1]);
  assert.deepEqual(parseColor('rgba(0, 0, 0, 0.5)')[3], 0.5);
  assert.deepEqual(parseColor('color(srgb 1 0.5 0 / 50%)'), [1, 0.5, 0, 0.5]);
  assert.equal(rgba8([1, 0, 0, 1]), 0xff0000ff);
  assert.equal(GROUPS.length, 10);
});

test('the 3D code stays within its budget: 300 KB gzipped, files under 1,000 lines', () => {
  let total = 0;
  for (const dir of ['web/trace/gl', 'web/trace/views3d']) for (const f of readdirSync(join(ROOT, dir))) {
    const b = readFileSync(join(ROOT, dir, f));
    total += gzipSync(b, { level: 9 }).length;
    assert.ok(b.toString().split('\n').length < 1000, `${dir}/${f} is under 1,000 lines`);
  }
  assert.ok(total <= 300 * 1024, `${total} bytes gzipped`);
});
