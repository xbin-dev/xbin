// hack/trace-kit.test.mjs — the debugger kit's model layer and sources
// (web/trace/, D355, kit revision 2), run by `make js-test`, against the
// synthetic trajectory (web/trace/model/synth.js) and the golden fixture
// (sdk/acp/testdata/trace/golden.json):
//   - the call index holds what `calls` served, across pages and dicts;
//     the timeline index anchors steps on calls and finds the turns;
//   - level of detail: the x scale (folds, idle gaps drawn short), one
//     representative a pixel, tool loops clustered (the planted loop);
//   - the diff between two calls says what entered, left, was masked,
//     summarised and replaced by a version, and its tokens add up;
//   - token attribution adds up to the provider's total, with the cached
//     prefix where the provider's count puts it;
//   - the sources: HttpSource's query form and refusals, the cache (a part
//     read once, batched), whole recipes over pages, the composed source,
//     polling; the store's loading, refs and refresh; deep links; keys;
//   - budgets the model layer owns: 5,000 calls indexed and laid out, a
//     diff of two 200k-token requests.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { synth } from '../web/trace/model/synth.js';
import { CALL_COLS, LIMITS } from '../web/trace/model/shapes.js';
import { CallIndex, StepIndex, INDEX_FIELDS, GROUPS, groupOf, FLAG } from '../web/trace/model/index.js';
import { XScale, representatives, clusterTools, callTicks, timeTicks } from '../web/trace/model/lod.js';
import { diffCalls, compactionsBetween, commonPrefix, partEntries } from '../web/trace/model/diff.js';
import { attribute } from '../web/trace/model/attribution.js';
import { callMask, filterCalls, findText } from '../web/trace/model/search.js';
import { HttpSource, TraceFail, queryOf } from '../web/trace/sources/http.js';
import { cachedSource } from '../web/trace/sources/cache.js';
import { SynthSource } from '../web/trace/sources/synth.js';
import { composeSource } from '../web/trace/sources/compose.js';
import { pollWatch } from '../web/trace/sources/watch.js';
import { Dbg } from '../web/trace/store.js';
import { encodeState, decodeState, refOfState } from '../web/trace/link.js';
import { navTarget } from '../web/trace/nav.js';
import { tok, dur, usd, truthOf, stamp } from '../web/trace/words.js';
import { buildModel, layoutLanes } from '../web/trace/views/graph-model.js';

const GOLDEN = JSON.parse(readFileSync(new URL('../sdk/acp/testdata/trace/golden.json', import.meta.url), 'utf8'));
const ALL = CALL_COLS.map((c) => c[0]);
const BIG = synth({ seed: 7, calls: 5000 });
// cost(fn): the ms of this thread's CPU that fn takes. Not the clock's: `make
// check` runs this beside everything else, and a budget is for the work, not
// for how long the machine kept it waiting.
const cpu = () => { const u = process.threadCpuUsage?.() ?? process.cpuUsage(); return (u.user + u.system) / 1000; };
const cost = (fn) => { const t = cpu(); fn(); return cpu() - t; };

function indexOf(s, fields = INDEX_FIELDS, limit) {
  const idx = new CallIndex();
  idx.t0 = s.sync.head().t0;
  let from = 1;
  while (from) { const p = s.sync.calls({ from, fields, limit }); idx.add(p); from = p.next; }
  return idx;
}
function stepsOf(s) {
  const st = new StepIndex();
  let from = 1;
  while (from) { const p = s.sync.steps({ from, limit: 2000 }); st.add(p); from = p.next; }
  return st;
}
function whole(s, n) {
  const c = s.sync.call({ n });
  const recipe = [...c.request.recipe];
  let next = c.request.next;
  while (next !== null) { const p = s.sync.call({ n, from: next }); recipe.push(...p.request.recipe); next = p.request.next; }
  return { ...c, request: { ...c.request, recipe, from: 0, next: null } };
}
const metaOf = (s) => { const m = new Map(); return (h) => { if (!m.has(h)) { const p = s.sync.parts({ hashes: [h], limit: 0 }); m.set(h, p.parts[0] || null); } return m.get(h); }; };

test('the call index holds what `calls` served, across pages and dicts', () => {
  const s = synth({ seed: 3, calls: 300 });
  const one = indexOf(s, ALL);
  const paged = indexOf(s, ALL, 37); // pages whose dicts number their words differently
  assert.equal(one.count, 300);
  assert.equal(paged.count, 300);
  for (const n of [1, 2, 37, 38, 150, 299, 300]) {
    const c = s.sync.call({ n });
    for (const idx of [one, paged]) {
      assert.equal(idx.num('in', n), c.usage.in, `in of ${n}`);
      assert.equal(idx.num('out', n), c.usage.out);
      assert.equal(idx.str('model', n), c.model);
      assert.equal(idx.str('run', n), c.run);
      assert.equal(idx.str('status', n), c.status);
      assert.equal(idx.num('at', n), c.at - s.sync.head().t0);
      assert.equal(GROUPS.reduce((a, g) => a + Math.max(0, idx.group(g, n)), 0) + c.request.litTokens, c.usage.in, `groups + literals = in, call ${n}`);
    }
  }
  assert.deepEqual(one.row(5), paged.row(5));
  assert.equal(one.maxIn, Math.max(...s.sync.calls({ fields: ['in'] }).cols.in));
  assert.equal(one.num('in', 0), -1);
  assert.equal(one.num('nope', 3), -1);
  assert.equal(one.str('model', 301), '');
  assert.ok(one.hasGroups);
  // runs, and moving through a run's own calls
  const runs = one.runCalls();
  assert.deepEqual([...runs.keys()].sort(), ['r1', 'r2']);
  const r2 = [...runs.get('r2')];
  assert.equal(one.stepInRun(r2[1], -1), r2[0]);
  assert.equal(one.stepInRun(r2[0], -1), 0);
  const before = r2[0] - 1;
  assert.equal(one.stepInRun(before, 1), r2[r2.length - 1] + 1, 'the root run steps over the sub-run\'s calls');
  // time
  const at = one.num('at', 200);
  assert.equal(one.atTime(at), 200);
  assert.equal(one.atTime(at - 1), 199);
  assert.equal(one.atTime(-5), 0);
  // a page given twice replaces, never duplicates
  one.add(s.sync.calls({ from: 10, limit: 5, fields: ['in'] }));
  assert.equal(one.count, 300);
  assert.throws(() => one.add({ from: 0, count: 1, fields: [], cols: {} }));
  assert.throws(() => one.add({ from: 1, count: 2, fields: ['in'], cols: { in: [1] } }));
});

test('the timeline index: pages in any order, anchors, turns', () => {
  const g = GOLDEN.engine;
  const st = new StepIndex();
  const items = g.steps.items;
  st.add({ items: items.slice(60), total: items.length });
  st.add({ items: items.slice(0, 60), total: items.length });
  assert.deepEqual(st.list.map((s) => s.seq), items.map((s) => s.seq));
  const idx = new CallIndex();
  idx.t0 = g.head.t0;
  idx.add(g.calls);
  const c1 = st.compactions.find((c) => c.id === 'c1');
  assert.deepEqual(st.anchor(c1, idx), { n: c1.after - 1, side: 'after', fold: true });
  const tool = st.tools.get('call_12');
  assert.deepEqual(st.anchor(tool, idx), { n: tool.call, side: 'on' });
  const appr = st.of('approval')[0];
  assert.equal(st.anchor(appr, idx).n, st.tools.get(appr.tool).call);
  const turns = st.turns(idx, 'r1');
  assert.ok(turns.length >= 5);
  for (let i = 1; i < turns.length; i++) assert.equal(turns[i].from, turns[i - 1].to + 1, 'turns tile the calls');
  assert.equal(turns[0].from, 1);
  assert.equal(turns.at(-1).to, idx.count);
  assert.ok(turns.some((t) => t.user), 'a turn knows the message that began it');
});

test('level of detail: the x scale, folds and idle gaps', () => {
  const s = synth({ seed: 7, calls: 600 });
  const idx = indexOf(s);
  const st = stepsOf(s);
  const x = new XScale(idx, st, { mode: 'calls' });
  assert.equal(x.folds.length, st.compactions.length);
  for (let n = 2; n <= idx.count; n++) assert.ok(x.u0(n) >= x.u1(n - 1), 'columns in order, never overlapping');
  for (const f of x.folds) if (f.cmp.after) assert.equal(f.u1, x.u0(f.cmp.after), 'a fold sits right before the first call after its compaction');
  for (const n of [1, 77, 600]) assert.equal(x.callAt(x.u0(n) + 0.5), n);
  assert.equal(x.total, idx.count + 3 * x.folds.length);
  const t = new XScale(idx, st, { mode: 'time' });
  for (let n = 2; n <= idx.count; n++) assert.ok(t.u0(n) >= t.u0(n - 1));
  const wait = s.planted.find((p) => p.scenario === 'approvalWait');
  assert.ok(t.breaks.some((b) => b.ms >= wait.ms), 'the approval\'s 14 minutes are an idle gap drawn short');
  assert.ok(t.total < (idx.num('at', idx.count) + idx.num('ms', idx.count)) / 1000, 'idle time compressed');
  const mid = idx.num('at', 300) + 10;
  assert.ok(Math.abs(t.timeAt(t.timeU(mid)) - mid) < 1, 'time maps back inside a call');
  // ticks
  const view = { u0: 0, k: 800 / x.total };
  const ticks = callTicks(x, view, 800);
  assert.ok(ticks.length >= 3 && ticks.length <= 14);
  assert.ok(timeTicks(t, { u0: 0, k: 800 / t.total }, 800).length >= 2);
});

test('level of detail: one representative a pixel, the largest prompt', () => {
  const idx = indexOf(BIG, ['in', 'run', 'at', 'ms']);
  const x = new XScale(idx, null, { mode: 'calls' });
  const width = 600;
  const view = { u0: 0, k: width / x.total };
  const reps = representatives(idx, x, view, width);
  assert.ok(reps.length <= width + 2 && reps.length > width / 2);
  const inn = idx.column('in');
  // each representative is the largest of its pixel
  let p = -1;
  for (const n of reps) {
    const px = Math.floor((x.u0(n) - view.u0) * view.k);
    assert.ok(px > p);
    p = px;
  }
  const max = Math.max(...Array.from(inn.subarray(0, idx.count)));
  assert.ok(reps.some((n) => inn[n - 1] === max), 'the peak survives binning');
  const close = representatives(idx, x, { u0: x.u0(100), k: 10 }, 400);
  assert.equal(close[0], 100);
  assert.equal(close.length, close[close.length - 1] - 100 + 1, 'wider than a pixel: every call');
});

test('tool loops are one glyph: the planted loop, alternations', () => {
  const st = stepsOf(BIG);
  const loop = BIG.planted.find((p) => p.scenario === 'loop');
  const cl = clusterTools(st.of('tool'));
  const hit = cl.find((c) => loop.tools.every((t) => c.tools.includes(t)));
  assert.ok(hit, 'the planted loop is a cluster');
  assert.equal(hit.kind, 'repeat');
  assert.ok(hit.count >= 4 && hit.from <= loop.calls[0] && hit.to >= loop.calls[1]);
  const seen = new Set();
  for (const c of cl) for (const t of c.tools) { assert.ok(!seen.has(t), 'a tool call is in one cluster'); seen.add(t); }
  const mk = (i, name, args) => ({ kind: 'tool', id: `t${i}`, seq: i, call: i, name, argsHash: args });
  const alt = clusterTools([mk(1, 'a', 'x'), mk(2, 'b', 'y'), mk(3, 'a', 'x2'), mk(4, 'b', 'y2'), mk(5, 'a', 'x3'), mk(6, 'c', 'z')]);
  assert.equal(alt.length, 0, 'other arguments each time: not a loop');
  const alt2 = clusterTools([mk(1, 'a', 'x'), mk(2, 'b', 'y'), mk(3, 'a', 'x'), mk(4, 'b', 'y'), mk(9, 'c', 'z')], { min: 3 });
  assert.equal(alt2.length, 1);
  assert.equal(alt2[0].kind, 'alternate');
  assert.equal(alt2[0].count, 4);
});

test('the diff across a compaction: masked, summarised, and the tokens add up', () => {
  const s = synth({ seed: 7, calls: 64, scale: 0.1, budget: 6000 });
  const st = stepsOf(s);
  const c1 = st.compactions.find((c) => c.id === 'c1');
  const a = whole(s, c1.before), b = whole(s, c1.after);
  const meta = metaOf(s);
  const check = (r) => {
    const t = r.tokens;
    assert.equal(t.b - t.a, t.entered - t.left + t.masked + t.summarised + t.changed + t.lit, 'every change is counted once');
  };
  const bare = diffCalls(a, b, { compactions: st.compactions });
  check(bare);
  assert.ok(bare.need.length > 0, 'without metadata it asks for the parts that would tell');
  assert.deepEqual(bare.cmps, ['c1']);
  const r = diffCalls(a, b, { meta, compactions: st.compactions });
  check(r);
  assert.equal(r.need.length, 0);
  assert.ok(r.masked.every((m) => c1.masked.includes(m.msg)));
  const sm = r.summarised.find((x) => x.cmp === 'c1');
  assert.ok(sm && sm.summary?.h === c1.summary, 'the summary that replaced the folded messages');
  assert.ok(sm.folded.length > 0 && sm.folded.every((e) => c1.folded.includes(meta(e.h).source.id)));
  const planted = s.planted.find((p) => p.scenario === 'dropInstruction');
  assert.ok(sm.folded.some((e) => e.h === planted.part), 'the dropped instruction is among the folded');
  // a compaction whose stubs stand in the request after it: masked, each stub paired with the message part it replaced
  const bst = stepsOf(BIG), bmeta = metaOf(BIG);
  const withStubs = bst.compactions.find((c) => c.after && c.stubs.length && whole(BIG, c.after).request.recipe.some((e) => c.stubs.includes(e.h)));
  assert.ok(withStubs, 'the synthetic trajectory masks some messages to stubs');
  const r2 = diffCalls(whole(BIG, withStubs.after - 1), whole(BIG, withStubs.after), { meta: bmeta, compactions: bst.compactions });
  check(r2);
  const paired = r2.masked.filter((m) => m.stub && m.part);
  assert.ok(paired.length > 0, 'a stub paired with the message it stands for');
  for (const m of paired) { assert.ok(withStubs.masked.includes(m.msg)); assert.equal(bmeta(m.part.h).source.id, m.msg); }
  assert.ok(paired.reduce((s, m) => s + m.stub.tokens, 0) < paired.reduce((s, m) => s + m.part.tokens, 0), 'masking saved tokens');
  assert.deepEqual(compactionsBetween(st.compactions, a.n, b.n).map((c) => c.id), ['c1']);
  assert.deepEqual(compactionsBetween(st.compactions, b.n, b.n + 3), []);
  // the same call: nothing changed
  const same = diffCalls(a, a, { meta, compactions: st.compactions });
  assert.equal(same.entered.length + same.left.length + same.masked.length + same.changed.length, 0);
  assert.equal(commonPrefix(a, a).entries, a.request.recipe.length);
  const cp = commonPrefix(a, b);
  assert.ok(cp.entries > 0 && cp.entries < b.request.recipe.length);
});

test('the diff finds a new version of a part (the notes that broke the cache)', () => {
  const cc = BIG.planted.find((p) => p.scenario === 'cacheCollapse');
  const st = stepsOf(BIG);
  const b = whole(BIG, cc.call);
  const a = whole(BIG, cc.call - 1);
  const r = diffCalls(a, b, { meta: metaOf(BIG), compactions: st.compactions });
  const ch = r.changed.find((c) => c.to.h === cc.part);
  assert.ok(ch, `the notes changed: ${JSON.stringify(r.changed)}`);
  assert.equal(ch.from.h, cc.prev);
  const cp = commonPrefix(a, b);
  assert.ok(cp.entries <= b.request.recipe.findIndex((e) => e.h === cc.part), 'the stable prefix ends at or before the changed part');
});

test('attribution adds up to the provider\'s count, with the cached prefix', () => {
  for (const n of [5, 40, 63]) {
    const c = whole(synth({ seed: 7, calls: 64, scale: 0.1, budget: 6000 }), n);
    const at = attribute(c);
    const sum = at.groups.reduce((s, g) => s + g.tokens, 0) + at.lit;
    assert.ok(Math.abs(sum - c.usage.in) < 1e-6 * Math.max(1, c.usage.in) + 0.01, `groups and literals = usage.in at call ${n}`);
    assert.equal(at.scale, 1, 'synth scales its estimates to the provider\'s total');
    assert.equal(at.partCount, new Set(partEntries(c).map((e) => e.h)).size);
    if (c.usage.cached > 0) {
      assert.ok(at.cachedUpTo > 0 && at.cachedUpTo <= c.request.recipe.length);
      const pre = c.request.recipe.slice(0, at.cachedUpTo).reduce((s, e) => s + (e.tokens || 0), 0);
      assert.ok(pre <= c.usage.cached + 1, 'the entries before the first uncached one fit in the cached count');
    }
    for (let i = 1; i < at.parts.length; i++) assert.ok(at.parts[i - 1].tokens >= at.parts[i].tokens);
  }
  const rc = synth({ seed: 7, calls: 64, scale: 0.1, budget: 6000, captureFrom: 30 });
  assert.equal(attribute(whole(rc, 5)).cachedUpTo, -1, 'cached not known: no prefix');
  // a source that estimated without scaling: attribute scales and says so
  const c = whole(synth({ seed: 7, calls: 64, scale: 0.1, budget: 6000 }), 40);
  const off = { ...c, usage: { ...c.usage, in: c.usage.in * 2 } };
  const at = attribute(off);
  assert.ok(Math.abs(at.scale - 2) < 0.01);
  assert.ok(Math.abs(at.groups.reduce((s, g) => s + g.tokens, 0) + at.lit - off.usage.in) < 0.5);
});

test('search helpers: the calls a hit is in, filters, text', () => {
  const m = callMask(10, [{ spans: [[2, 3], [7, 7]] }, { spans: [[9, 12]] }]);
  assert.deepEqual([...m], [0, 0, 1, 1, 0, 0, 0, 1, 0, 1, 1]);
  const idx = indexOf(synth({ seed: 3, calls: 120 }));
  const f = filterCalls(idx, { run: 'r2' });
  assert.equal(f.reduce((a, b) => a + b, 0), idx.runCalls().get('r2').length);
  assert.deepEqual(findText('Abc abc ABC', 'abc'), [[0, 3], [4, 7], [8, 11]]);
});

test('budgets the model layer owns: 5,000 calls indexed and laid out; a diff of 200k-token requests', () => {
  let page;
  const indexMs = cost(() => {
    page = BIG.sync.calls({ fields: INDEX_FIELDS });
    const idx = new CallIndex();
    idx.add(page);
    const st = stepsOf(BIG);
    const x = new XScale(idx, st, { mode: 'calls' });
    representatives(idx, x, { u0: 0, k: 2000 / x.total }, 2000);
  });
  assert.ok(indexMs < 120, `index, timeline and scale of 5,000 calls: ${indexMs.toFixed(1)} ms`);
  assert.ok(JSON.stringify(page).length < LIMITS.answer, 'the kit\'s columns fit one answer');
  const big = synth({ seed: 7, calls: 400, budget: 200000, scale: 4 });
  const bi = indexOf(big, ['in']);
  let n = 1;
  for (let i = 1; i <= bi.count; i++) if (bi.num('in', i) > bi.num('in', n)) n = i;
  assert.ok(bi.num('in', n) > 190000);
  const a = whole(big, n - 1), b = whole(big, n);
  const meta = metaOf(big);
  for (const e of [...partEntries(a), ...partEntries(b)]) meta(e.h); // read the metadata first: the diff itself is timed
  let r;
  const diffMs = cost(() => { r = diffCalls(a, b, { meta, compactions: stepsOf(big).compactions }); });
  assert.ok(diffMs < 25, `the diff of two ${bi.num('in', n)}-token requests: ${diffMs.toFixed(1)} ms`);
  assert.equal(r.need.length, 0);
  const attrMs = cost(() => attribute(b));
  assert.ok(attrMs < 25, `what fills it: ${attrMs.toFixed(1)} ms`);
});

test('the graph\'s model: lanes, sub-runs, sessions, events (no DOM)', () => {
  const idx = indexOf(BIG);
  const st = stepsOf(BIG);
  const head = BIG.sync.head();
  const api = { calls: idx, steps: st, head };
  let M;
  const buildMs = cost(() => { M = buildModel(api, { mode: 'calls' }); });
  assert.ok(buildMs < 100, `built for 5,000 calls: ${buildMs.toFixed(1)} ms`);
  assert.equal(M.root, 'r1');
  assert.deepEqual(M.subs.map((s) => s.id), ['r2']);
  const sub = BIG.planted.find((p) => p.scenario === 'subRuns');
  assert.ok(M.subs[0].spawnN > 0 && M.subs[0].spawnN < sub.calls[0], 'the sub-run hangs on the call that spawned it');
  assert.ok(M.subs[0].deliverN > sub.calls[1]);
  assert.equal(M.sessions.length, 1);
  assert.equal(M.sessions[0].id, sub.session);
  assert.ok(M.events.some((e) => e.s.kind === 'approval' && e.s.ms >= 600000));
  assert.ok(M.events.some((e) => e.s.kind === 'switch'));
  assert.ok(M.budget > 0);
  const lanes = layoutLanes(M, 900, { overview: true });
  assert.deepEqual(lanes.map((l) => l.id), ['phases', 'findings', 'main', 'run:r2', 'sessions', 'turns', 'tools', 'events', 'dim', 'axis', 'mini']);
  const main = lanes.find((l) => l.id === 'main');
  assert.ok(main.h >= 400, 'the context gets the room');
  const last = lanes.at(-1);
  assert.ok(last.y + last.h <= 900);
  // an event-log trajectory: no calls, the time axis
  const acp = synth({ seed: 7, calls: 200, flavor: 'acp' });
  const ai = new CallIndex();
  ai.t0 = acp.sync.head().t0;
  const M2 = buildModel({ calls: ai, steps: stepsOf(acp), head: acp.sync.head() }, { mode: 'calls' });
  assert.equal(M2.x.mode, 'time');
  assert.ok(M2.usage.length > 0, 'the context its agent reported');
});

// ---- sources ----------------------------------------------------------------------------

/** A fetch that serves a synth over the HTTP form, recording the URLs asked. */
function fakeFetch(s, log = []) {
  return async (url, init) => {
    log.push(`${init?.method || 'GET'} ${url}`);
    const u = new URL(url, 'http://x');
    const p = u.pathname.replace(/^\/t/, '');
    const q = Object.fromEntries(u.searchParams);
    const num = (k) => (q[k] === undefined ? undefined : Number(q[k]));
    const arr = (k) => (q[k] === undefined ? undefined : q[k].split(','));
    let read, req;
    if (p === '/head') [read, req] = ['head'];
    else if (p === '/calls') [read, req] = ['calls', { from: num('from'), limit: num('limit'), fields: arr('fields') }];
    else if (p.startsWith('/call/')) [read, req] = ['call', { n: Number(p.slice(6)), from: num('from') }];
    else if (p === '/parts') [read, req] = ['parts', { hashes: arr('h'), offset: num('offset'), limit: num('limit') }];
    else if (p.startsWith('/body/')) [read, req] = ['body', { n: Number(p.slice(6)), offset: num('offset'), limit: num('limit'), wire: q.wire }];
    else if (p === '/steps') [read, req] = ['steps', { from: num('from'), limit: num('limit'), kinds: arr('kinds') }];
    else if (p === '/search') [read, req] = ['search', { q: q.q, from: num('from'), limit: num('limit') }];
    else if (p === '/analyses' && init?.method === 'POST') [read, req] = ['analyse', JSON.parse(init.body)];
    else if (p.startsWith('/analyses/')) [read, req] = ['analysis', { id: decodeURIComponent(p.slice(10)) }];
    else if (p === '/analyses') [read, req] = ['analyses', {}];
    else if (p === '/findings') [read, req] = ['findings', {}];
    else return { ok: false, status: 404, json: async () => { throw new Error('not json'); } };
    for (const k of Object.keys(req || {})) if (req[k] === undefined) delete req[k];
    try {
      const a = s.sync[read](req);
      return { ok: true, status: 200, json: async () => JSON.parse(JSON.stringify(a)) };
    } catch (e) {
      const st = { bad_request: 400, not_found: 404, unsupported: 501, forbidden: 403 }[e.body?.code] || 500;
      return { ok: false, status: st, json: async () => e.body };
    }
  };
}

test('HttpSource: the query form, the reads, refusals as TraceFails', async () => {
  assert.equal(queryOf({ hashes: ['a', 'b'], offset: 0, limit: 9, skip: undefined }), '?h=a,b&offset=0&limit=9');
  assert.equal(queryOf({ fields: ['in', 'g.sys'], from: 3 }), '?fields=in,g.sys&from=3');
  assert.equal(queryOf({ n: 4, from: 2 }, ['n']), '?from=2');
  const s = synth({ seed: 7, calls: 64, scale: 0.1, budget: 6000 });
  const log = [];
  const src = HttpSource('/t', fakeFetch(s, log));
  const h = await src.head();
  assert.equal(h.id, 'r1');
  assert.deepEqual(src.caps, h.caps);
  assert.equal((await src.calls({ from: 1, fields: ['in'] })).cols.in.length, 64);
  const c = await src.call({ n: 12 });
  assert.equal(c.n, 12);
  const hs = c.request.recipe.filter((e) => e.h).slice(0, 3).map((e) => e.h);
  assert.equal((await src.parts({ hashes: hs, limit: 10 })).parts.length, 3);
  assert.equal((await src.body({ n: 12, offset: 0, limit: 100 })).end, 100);
  assert.ok((await src.steps({ from: 1 })).items.length > 0);
  assert.ok((await src.search({ q: 'upload' })).hits.length > 0);
  assert.equal((await src.analysis({ id: 'a1' })).kind, 'overview');
  assert.equal((await src.analyse({ kind: 'why', target: { call: 3 }, question: 'q' })).status, 'queued');
  assert.ok(log.includes(`GET /t/call/12`));
  assert.ok(log.some((l) => l.startsWith(`GET /t/parts?h=${hs.join(',')}&limit=10`)));
  assert.ok(log.includes('POST /t/analyses'));
  // refusals
  await assert.rejects(src.call({ n: 9999 }), (e) => e instanceof TraceFail && e.code === 'not_found' && e.status === 404);
  const old = HttpSource('/nope', fakeFetch(s));
  await assert.rejects(old.head(), (e) => e.code === 'old' && /predates the debugger/.test(e.message));
  const down = HttpSource('/t', async () => { throw new TypeError('Failed to fetch'); });
  await assert.rejects(down.head(), (e) => e.code === 'unreachable' && e.status === 0);
  const acp = HttpSource('/t', fakeFetch(synth({ seed: 7, calls: 30, flavor: 'acp' })));
  await assert.rejects(acp.body({ n: 1 }), (e) => e.code === 'unsupported' && e.status === 501);
  // an api-style fetch: resolves to the answer, throws with a status
  const api = HttpSource('/t', async (url) => { if (url.endsWith('/head')) return { v: 1, rev: 1, caps: { body: false } }; const e = new Error('no'); e.status = 403; e.body = { error: 'not yours', code: 'forbidden' }; throw e; });
  assert.equal((await api.head()).v, 1);
  await assert.rejects(api.steps({}), (e) => e.code === 'forbidden');
  // polling only when asked
  assert.equal(typeof src.watch, 'undefined');
  assert.equal(typeof HttpSource('/t', fakeFetch(s), { poll: 1000 }).watch, 'function');
});

test('the cache: a part read once, batched, its text read on in ranges; whole recipes over pages', async () => {
  const s = SynthSource({ src: BIG });
  const src = cachedSource(s);
  await src.head();
  const c = s.sync.call({ n: 1235 });
  const hs = [...new Set(c.request.recipe.filter((e) => e.h).map((e) => e.h))];
  assert.ok(hs.length > 64, 'more hashes than one request takes');
  await Promise.all([src.store.ensure(hs), src.store.ensure(hs.slice(0, 10))]);
  assert.equal(s.reads.parts, Math.ceil(hs.length / 64), 'batched, each hash asked once');
  await src.store.ensure(hs);
  assert.equal(s.reads.parts, Math.ceil(hs.length / 64), 'known: not asked again');
  for (const h of hs) assert.ok(src.store.meta(h) && src.store.meta(h).text === undefined);
  // read on: a long part, a range at a time
  const long = hs.map((h) => s.sync.parts({ hashes: [h], limit: 0 }).parts[0]).sort((a, b) => b.units - a.units)[0];
  src.store.limits.partRange = Math.ceil(long.units / 3);
  const before = s.reads.parts;
  const text = await src.store.more(long.h);
  assert.equal(text.length, long.units);
  assert.equal(text, s.sync.parts({ hashes: [long.h], limit: LIMITS.partRange }).parts[0].text);
  assert.ok(s.reads.parts - before >= 3, 'in ranges');
  assert.ok(src.store.done(long.h));
  await src.store.more(long.h);
  assert.ok(s.reads.parts - before <= 4, 'read once');
  // whole: a source that pages recipes
  const paging = { ...s, call: async (req) => { const full = s.sync.call({ n: req.n }); const from = req.from || 0; const recipe = full.request.recipe.slice(from, from + 50);
    return { ...full, request: { ...full.request, recipe, from, next: from + 50 < full.request.total ? from + 50 : null } }; } };
  const w = await cachedSource(paging).whole(1235);
  assert.equal(w.request.recipe.length, c.request.total);
  assert.deepEqual(w.request.recipe, c.request.recipe);
  assert.equal(w.request.next, null);
  assert.equal(await src.whole(1235), await src.whole(1235), 'kept');
});

test('the composed source: the trace routes first, the event log under them', async () => {
  const log = synth({ seed: 7, calls: 30, flavor: 'acp' });
  let made = 0;
  const fromLog = (events) => { made++; assert.equal(events, 'the log'); return log.sync; };
  const refused = (code) => async () => { throw new TraceFail({ error: 'no', code }, 501); };
  const trace = { caps: {}, head: refused('unsupported'), calls: refused('unsupported'), steps: refused('unsupported'), analyses: async () => ({ from: 0, next: null, items: [{ id: 'x' }] }) };
  const src = composeSource({ trace, log: async () => 'the log', fromLog });
  const h = await src.head();
  assert.equal(h.source, 'acp');
  assert.equal(src.servedBy, 'log');
  assert.ok((await src.steps({})).items.length > 0);
  assert.equal((await src.analyses({})).items[0].id, 'x', 'analyses stay the routes\' (xbind keeps them)');
  assert.equal(made, 1, 'the log is reduced once');
  src.invalidate();
  await src.steps({});
  assert.equal(made, 2);
  // the routes serve, but not `body`
  const eng = synth({ seed: 7, calls: 30 });
  const partial = { ...SynthSource({ src: eng }), body: refused('unsupported') };
  const both = composeSource({ trace: partial, log: async () => 'the log', fromLog: () => ({ body: () => ({ from: 'log' }) }) });
  assert.equal((await both.head()).source, 'engine');
  assert.equal((await both.body({ n: 1 })).from, 'log');
  const other = composeSource({ trace: { ...partial, call: refused('forbidden') }, log: async () => 'x', fromLog: () => ({}) });
  await assert.rejects(other.call({ n: 1 }), (e) => e.code === 'forbidden', 'other refusals are the routes\' answer');
  assert.throws(() => composeSource({ trace }), /trace, log, fromLog/);
});

test('polling: rev moves → the callback; an ended trajectory stops it', async () => {
  let rev = 1, ended = false, reads = 0;
  const seen = [];
  const stop = pollWatch(async () => { reads++; if (reads === 3) rev = 2; if (reads === 5) ended = true; return { rev, t1: ended ? 1 : null, status: ended ? 'done' : 'running' }; }, 5, (h) => seen.push(h.rev));
  for (let i = 0; i < 200 && !ended; i++) await new Promise((r) => setTimeout(r, 5));
  await new Promise((r) => setTimeout(r, 40));
  stop();
  assert.deepEqual(seen, [1, 2]);
  assert.equal(reads, 5, 'stopped after the end');
});

test('SynthSource: latency, refusals, watch', async () => {
  const s = SynthSource({ seed: 1, calls: 20, fail: { body: 'unsupported' }, watch: true });
  await assert.rejects(s.body({ n: 1 }), (e) => e.code === 'unsupported');
  await assert.rejects(s.call({ n: 99 }), (e) => e instanceof TraceFail && e.code === 'not_found');
  const got = [];
  const off = s.watch((h) => got.push(h.rev));
  s.bump();
  off();
  s.bump();
  assert.deepEqual(got, [2]);
  assert.equal((await s.head()).rev, 3);
  assert.equal((await s.head()).caps.watch, true);
});

// ---- the store, links, keys -------------------------------------------------------------

test('the store: loading in pages, refs to calls, search, refresh', async () => {
  const src = SynthSource({ seed: 7, calls: 400, watch: true });
  const d = new Dbg({ source: src, host: { close() {} } });
  const events = [];
  for (const e of ['phase', 'index', 'steps', 'findings', 'analyses']) d.on(e, () => events.push(e));
  await d.load();
  assert.equal(d.phase, 'ready');
  assert.equal(d.calls.count, 400);
  assert.equal(d.steps.list.length, d.head.totals.steps);
  assert.ok(events.indexOf('index') < events.lastIndexOf('steps') || events.includes('steps'));
  for (let i = 0; i < 50 && (!d.findings.length || !d.analysis.size); i++) await new Promise((r) => setTimeout(r, 10));
  assert.ok(d.findings.length > 0);
  assert.ok(d.overview()?.overview?.phases.length > 0);
  assert.ok(d.cites.size > 0, 'citations indexed by part');
  // refs → the call the inspector shows
  const loop = src.planted.find((p) => p.scenario === 'loop');
  assert.equal(d.callOf(`tool:${loop.tools[0]}`), d.steps.tools.get(loop.tools[0]).call);
  const cmp = d.steps.compactions[0];
  assert.equal(d.callOf(`cmp:${cmp.id}`), cmp.after);
  assert.equal(d.callOf('call:17'), 17);
  assert.equal(d.callOf('run:r2'), d.head.runs[1].first);
  d.select('call:30');
  assert.equal(d.cur, 30);
  const f = d.findings[0];
  d.select(`finding:${f.id}`);
  assert.ok(d.cur > 0, 'a finding selects a call');
  // search
  await d.find('TestUploadResume');
  assert.ok(d.search.hits.length > 0 && d.search.mask && d.search.mask.some((x) => x));
  await d.find('');
  assert.equal(d.search.mask, null);
  // refresh on a moved head
  const reads = src.reads.calls;
  src.bump();
  for (let i = 0; i < 50 && src.reads.calls === reads; i++) await new Promise((r) => setTimeout(r, 5));
  assert.ok(src.reads.calls > reads, 'the watch read on');
  d.destroy();
});

test('the store says what failed and where', async () => {
  const d = new Dbg({ source: SynthSource({ seed: 1, calls: 10, fail: { head: 'forbidden' } }), host: { close() {} } });
  await d.load();
  assert.equal(d.phase, 'error');
  assert.equal(d.error.code, 'forbidden');
  assert.equal(d.error.what, 'head');
  const e = new Dbg({ source: SynthSource({ seed: 1, calls: 10, fail: { calls: 'too_large' } }), host: { close() {} } });
  await e.load();
  assert.equal(e.phase, 'error');
  assert.equal(e.error.what, 'calls');
  const acp = new Dbg({ source: SynthSource({ seed: 7, calls: 100, flavor: 'acp' }), host: { close() {} } });
  await acp.load();
  assert.equal(acp.phase, 'ready', 'a trajectory with no calls is ready with its timeline');
  assert.equal(acp.calls.count, 0);
});

test('deep links: the state as text and back; keys over a trajectory', async () => {
  const h = 'a'.repeat(64);
  const st = { view: 'inspector', call: 12, part: h, range: [67, 117], sel: 'tool:call_12' };
  assert.equal(encodeState(st), `view=inspector&call=12&part=${h}&range=67-117&sel=tool%3Acall_12`);
  assert.deepEqual(decodeState(`#${encodeState(st)}`), st);
  assert.deepEqual(decodeState('view=<x>&call=-1&part=zz&range=9-3&sel=bad'), {});
  assert.equal(refOfState({ call: 3 }), 'call:3');
  assert.equal(refOfState({ call: 3, part: h }), `part:${h}`);
  assert.equal(refOfState(st), 'tool:call_12');
  assert.equal(encodeState({ call: 5, sel: 'call:5' }), 'call=5');
  const d = new Dbg({ source: SynthSource({ seed: 7, calls: 400 }), host: { close() {} } });
  await d.load();
  for (let i = 0; i < 50 && !d.findings.length; i++) await new Promise((r) => setTimeout(r, 10));
  d.select('call:10');
  assert.equal(navTarget(d, 'call', 1), 'call:11');
  assert.equal(navTarget(d, 'call', -1), 'call:9');
  assert.equal(navTarget(d, 'first'), 'call:1');
  assert.equal(navTarget(d, 'last'), 'call:400');
  const cmp = navTarget(d, 'cmp', 1);
  assert.match(cmp, /^cmp:/);
  d.select(cmp);
  const after = navTarget(d, 'cmp', 1);
  assert.notEqual(after, cmp);
  d.select(after);
  assert.equal(navTarget(d, 'cmp', -1), cmp);
  const t = navTarget(d, 'turn', 1);
  d.select('call:10');
  assert.ok(Number(navTarget(d, 'turn', 1).slice(5)) > 10);
  assert.match(t, /^call:/);
  const f1 = navTarget(d, 'finding', 1);
  d.select(f1);
  assert.notEqual(navTarget(d, 'finding', 1), f1);
  // a sub-run's calls are stepped over in the root run, taken in order with Alt
  const r2 = d.calls.runCalls().get('r2');
  d.select(`call:${r2[0] - 1}`);
  assert.equal(navTarget(d, 'call', 1), `call:${r2[r2.length - 1] + 1}`);
  assert.equal(navTarget(d, 'call', 1, { anyRun: true }), `call:${r2[0]}`);
  d.destroy();
});

test('words', () => {
  assert.equal(tok(1234), '1.2k');
  assert.equal(tok(40027), '40k');
  assert.equal(tok(-1), '–');
  assert.equal(dur(840000), '14 min');
  assert.equal(dur(4200), '4.2 s');
  assert.equal(usd(0.0123), '$0.0123');
  assert.equal(usd(null), '–');
  assert.equal(truthOf('reconstructed', [{ code: 'notes.now' }, { code: 'tools.now' }]).label, 'Reconstructed: may differ in 2 ways');
  assert.equal(truthOf('exact').tone, 'ok');
  assert.equal(groupOf('msg.tool'), 'result');
  assert.equal(groupOf('x.unknown-kind'), 'other');
  assert.equal(FLAG.compacted, 8);
});

// ---- the model stream's pieces, as the kit calls them (defaults.js) ---------------------

test('the built-in detectors run in the browser for a source that runs none; skipped and errors are kept', async () => {
  const { DETECTORS, runDetectors } = await import('../web/trace/detect/index.js');
  const s = SynthSource({ seed: 7, calls: 400 });
  const silent = { ...s, caps: { ...s.caps, findings: false }, head: async () => { const h = await s.head(); return { ...h, caps: { ...h.caps, findings: false } }; } };
  const bad = { id: 'x.boom', title: 'Boom', severity: 'warn', needs: ['calls'], run: async () => { throw new Error('boom'); } };
  const d = new Dbg({ source: silent, host: { close() {} }, detectors: [bad], extras: { builtins: DETECTORS, run: runDetectors } });
  await d.load();
  for (let i = 0; i < 400 && (d.detecting || !d.detectErrors.length); i++) await new Promise((r) => setTimeout(r, 10));
  assert.ok(d.findings.length > 0 && d.findings.every((f) => f.from === 'kit'), 'found in the browser');
  const loop = s.planted.find((p) => p.scenario === 'loop');
  assert.ok(d.findings.some((f) => f.detector === 'tool-loop' && f.refs.includes(`tool:${loop.tools[0]}`)), 'the planted loop');
  assert.deepEqual(d.detectErrors.map((e) => e.id), ['x.boom'], 'a detector that throws is named; the others ran');
  d.destroy();
  // a source with findings of its own: only an extension's detectors run here
  let ran = 0;
  const mine = { id: 'x.mine', title: 'Mine', severity: 'info', needs: ['calls'], run: (m, emit) => { ran++; emit({ refs: ['call:3'], text: 'three', calls: [3, 3], key: 'k' }); } };
  const e = new Dbg({ source: SynthSource({ seed: 7, calls: 200 }), host: { close() {} }, detectors: [mine], extras: { builtins: DETECTORS, run: runDetectors } });
  await e.load();
  for (let i = 0; i < 400 && (e.detecting || !ran); i++) await new Promise((r) => setTimeout(r, 10));
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(ran, 1);
  assert.ok(e.findings.some((f) => f.detector === 'x.mine' && f.from === 'kit'));
  assert.ok(e.findings.filter((f) => f.from === 'kit').every((f) => f.detector === 'x.mine'), 'the built-in ones are the source\'s');
  e.destroy();
  // the event log only: what cannot be known is skipped, and said
  const acp = SynthSource({ seed: 7, calls: 200, flavor: 'acp' });
  const a = new Dbg({ source: { ...acp, head: async () => { const h = await acp.head(); return { ...h, caps: { ...h.caps, findings: false } }; } }, host: { close() {} }, extras: { builtins: DETECTORS, run: runDetectors } });
  await a.load();
  for (let i = 0; i < 400 && (a.detecting || !a.skipped.length); i++) await new Promise((r) => setTimeout(r, 10));
  assert.ok(a.skipped.length > 0 && a.skipped.every((x) => x.id && x.why), `skipped, with why: ${JSON.stringify(a.skipped[0])}`);
  a.destroy();
});

test('an analysis\'s citations are checked again on display', async () => {
  const { verifyCites, partReader } = await import('../web/trace/model/cite.js');
  const s = SynthSource({ seed: 7, calls: 64, scale: 0.1, budget: 6000 });
  const d = new Dbg({ source: s, host: { close() {} }, extras: { builtins: [], run: null, cite: { verifyCites, partReader } } });
  await d.load();
  const why = await d.readAnalysis('a2');
  const cl = why.answer.claims;
  assert.ok(cl[0].supported && cl[0].cites[0].ok, 'a quote at its range: verified');
  assert.ok(cl[1].supported, 'a quote found once: moved there');
  assert.equal(cl[2].supported, false, 'a claim with no verified citation: not supported');
  assert.deepEqual(why.rejected.map((c) => c.quote), ['run every test twice'], 'the analysis\'s own rejections kept');
  const ov = await d.readAnalysis('a1');
  assert.ok(ov.overview.problems.every((p) => p.cites.every((c) => c.ok)));
  assert.ok(d.cites.get(cl[0].cites[0].part)?.some((c) => c.ok), 'its range is marked where the part is shown');
  d.destroy();
});

test('a tile session known from its event log: composeSource over fromAcpLog', async () => {
  const { fromAcpLog } = await import('../web/trace/model/from-acp.js');
  const dir = new URL('../sdk/acp/testdata/transcripts/', import.meta.url);
  const fx = JSON.parse(readFileSync(new URL('permission.json', dir), 'utf8'));
  const refused = async () => { throw new TraceFail({ error: 'no capture for this session', code: 'unsupported' }, 501); };
  const trace = { caps: {}, head: refused, calls: refused, call: refused, parts: refused, steps: refused, search: refused, findings: refused, analyses: async () => ({ from: 0, next: null, items: [] }) };
  const src = composeSource({ trace, log: async () => fx.events, fromLog: (ev) => fromAcpLog(ev, { provider: 'claude', ended: true }) });
  const d = new Dbg({ source: src, host: { close() {} } });
  await d.load();
  assert.equal(d.phase, 'ready');
  assert.equal(d.calls.count, 0);
  assert.ok(d.steps.list.length > 0, 'its timeline');
  assert.ok(d.steps.of('approval').length + d.steps.of('tool').length > 0, 'its tool calls and approvals');
  assert.equal(src.servedBy, 'log');
  d.destroy();
});

test('a sub-agent\'s wait for its person is drawn on its session\'s row', () => {
  const idx = indexOf(BIG);
  const st = stepsOf(BIG);
  const head = BIG.sync.head();
  const sess = head.sessions[0];
  const spawn = st.of('spawn').find((s) => s.ref === `session:${sess.id}`);
  st.add({ items: [{ seq: 99999, at: spawn.at + 5000, run: 'r1', kind: 'ask', truth: 'exact', ms: 900000, text: 'May I push?', ref: `session:${sess.id}` }] });
  const M = buildModel({ calls: idx, steps: st, head }, { mode: 'calls' });
  assert.equal(M.sessions[0].waits.length, 1);
  assert.ok(!M.events.some((e) => e.s.seq === 99999), 'not in the events lane: on the session\'s row');
});

// ---- the hosts' trunk: a connector's capture and its event log; inferred compactions; refusals ----

test('a connector capture\'s steps and its event log\'s, beside each other', async () => {
  const conn = SynthSource({ seed: 7, calls: 300, flavor: 'connector' });
  const capSteps = conn.sync.steps({ limit: 2000 }).items.filter((s) => ['msg', 'tool', 'error', 'spawn'].includes(s.kind));
  const capture = { ...conn, steps: async (req = {}) => { const from = req.from ?? 1; const items = capSteps.slice(from - 1, from - 1 + (req.limit ?? 1000)); return { from, next: from - 1 + items.length < capSteps.length ? from + items.length : null, total: capSteps.length, items }; } };
  const acp = synth({ seed: 7, calls: 300, flavor: 'acp' });
  const src = composeSource({ trace: capture, log: async () => 'the log', fromLog: () => acp.sync });
  const h = await src.head();
  assert.equal(h.source, 'connector');
  assert.ok(src.merged, 'auto: a connector\'s capture takes the log beside it');
  const d = new Dbg({ source: src, host: { close() {} } });
  await d.load();
  const st = d.steps;
  assert.ok(st.of('approval').length > 0 && st.of('turnEnd').length > 0, 'the log\'s approvals and turn ends');
  assert.ok(st.of('approval').every((s) => s.seq > 1000000), 'numbered apart from the capture\'s');
  const ap = st.of('approval')[0];
  assert.equal(st.tools.get(ap.tool)?.approval, ap.seq, 'the capture\'s tool call takes the log\'s approval');
  const ids = st.of('tool').map((s) => s.id);
  assert.equal(new Set(ids).size, ids.length, 'a tool call once: the capture\'s, matched by its id');
  assert.equal(st.of('msg').filter((s) => s.seq > 1000000).length, 0, 'the messages are the capture\'s');
  assert.ok(st.list.length === d.head.totals.steps || st.list.length > capSteps.length, 'more than the capture alone');
  d.destroy();
});

test('a connector capture\'s compactions are read from its requests, drawn inferred', async () => {
  const { inferCompaction } = await import('../web/trace/model/infer.js');
  const conn = SynthSource({ seed: 7, calls: 400, flavor: 'connector' });
  const noCmp = { ...conn, steps: async (req) => { const p = conn.sync.steps(req); return { ...p, items: p.items.filter((s) => s.kind !== 'compaction') }; } };
  const truth = conn.sync.steps({ limit: 2000 }).items.filter((s) => s.kind === 'compaction');
  assert.ok(truth.length > 0, 'synth compacts');
  const d = new Dbg({ source: noCmp, host: { close() {} }, extras: { builtins: [], run: null, infer: inferCompaction } });
  await d.load();
  for (let i = 0; i < 300 && !d.inferred; i++) await new Promise((r) => setTimeout(r, 10));
  const got = d.steps.compactions;
  assert.ok(got.length > 0 && got.every((c) => c.reason === 'inferred' && c.truth === 'inferred' && c.seq > 2000000), `inferred: ${got.length}`);
  const at = new Set(truth.map((c) => c.after));
  assert.ok(got.some((c) => at.has(c.after)), 'where the capture shrank');
  const M = buildModel({ calls: d.calls, steps: d.steps, head: d.head }, { mode: 'calls' });
  assert.equal(M.x.folds.length, got.length, 'each a fold');
  d.destroy();
});

test('a sealed vault is a refusal of its own', async () => {
  const src = HttpSource('/t', async () => ({ ok: false, status: 503, json: async () => { throw new Error('no body'); } }));
  await assert.rejects(src.head(), (e) => e.code === 'unavailable' && e.status === 503);
  const d = new Dbg({ source: { head: async () => { const e = new Error('sealed'); e.status = 503; e.body = null; throw e; } }, host: { close() {} } });
  await d.load();
  assert.equal(d.error.code, 'unavailable', 'a transport\'s 503 with no TraceError');
});

test('a source whose watch returns a promise of its unsubscribe (a host that made every read a promise)', async () => {
  const s = SynthSource({ seed: 1, calls: 20, watch: true });
  let off = 0;
  const src = { ...s, watch: (cb) => Promise.resolve(s.watch(cb)).then((f) => () => { off++; f(); }) };
  const d = new Dbg({ source: src, host: { close() {} } });
  await d.load();
  d.destroy();
  await new Promise((r) => setTimeout(r, 5));
  assert.equal(off, 1, 'unsubscribed');
});

// A stamp says it is UTC: the Analyses panel's "asked … on" read an hour off for a person in Warsaw (nx-real E).
test('stamp says UTC', () => {
  assert.equal(stamp(Date.UTC(2026, 11, 17, 7, 59)), '2026-12-17 07:59 UTC');
  assert.equal(stamp(NaN), '–');
});
