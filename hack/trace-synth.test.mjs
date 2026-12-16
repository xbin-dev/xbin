// hack/trace-synth.test.mjs — the synthetic trajectory source
// (web/trace/model/synth.js, D354) against the contract, run by `make
// js-test`:
//   - seeded: the same options give the same answers, byte for byte;
//   - every answer of every read, in every flavor, has its shape (strict:
//     no field the protocol page does not list) and stays in its bounds;
//   - what holds by construction does: a part's hash is the SHA-256 of its
//     bytes, a call's body is its recipe concatenated (`body` serves the
//     same bytes, range by range), the recipe's tokens add up to usage.in;
//   - each scenario is planted where `planted` says, the findings name
//     nodes that exist, the analyses' citations verify;
//   - the call index for 5,000 calls stays within the study's budget;
//   - sdk/acp/testdata/trace/golden.json is what synth makes of GOLDEN —
//     the answers a Go source tests its shapes against. Regenerate it with
//       TRACE_GOLDEN_WRITE=1 node --test hack/trace-synth.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { synth, SCENARIOS } from '../web/trace/model/synth.js';
import { validate } from '../web/trace/model/validate.js';
import { sha256Hex, utf8Len } from '../web/trace/model/sha256.js';
import { LIMITS, CALL_COLS, INDEX_BUDGET, PROTOCOL } from '../web/trace/model/shapes.js';

const GOLDEN_FILE = new URL('../sdk/acp/testdata/trace/golden.json', import.meta.url);
const GOLDEN = Object.freeze({ seed: 7, calls: 64, scale: 0.1, budget: 6000 });
const ALL = CALL_COLS.map((c) => c[0]);
const ok = (shape, v, what = shape) => assert.deepEqual(validate(shape, v), [], `${what} has the shape ${shape}`);
const size = (v) => utf8Len(JSON.stringify(v));
const inBounds = (v, what) => assert.ok(size(v) <= LIMITS.answer, `${what}: ${size(v)} bytes, over the answer bound`);

/** Every hash a source serves, from its calls' recipes and its steps. */
function allHashes(s) {
  const out = new Set();
  const h = s.sync.head();
  for (let n = 1; n <= h.totals.calls; n++) {
    let from = 0;
    do {
      const c = s.sync.call({ n, from });
      for (const e of c.request.recipe) if (e.h) out.add(e.h);
      for (const x of [c.response.part, c.response.reasoning]) if (x) out.add(x);
      from = c.request.next;
    } while (from !== null);
  }
  for (const st of steps(s)) for (const k of ['part', 'result', 'summary']) if (st[k]) out.add(st[k]);
  return [...out];
}
function steps(s) {
  const out = [];
  for (let from = 1; from !== null;) { const p = s.sync.steps({ from }); out.push(...p.items); from = p.next; }
  return out;
}
function partsOf(s, hashes, opts = {}) {
  const out = [];
  for (let i = 0; i < hashes.length; i += LIMITS.hashes) {
    const a = s.sync.parts({ hashes: hashes.slice(i, i + LIMITS.hashes), ...opts });
    ok('PartsAnswer', a);
    inBounds(a, 'parts');
    assert.deepEqual(a.missing, []);
    out.push(...a.parts);
  }
  return out;
}

test('seeded: the same options make the same answers; another seed another trajectory', () => {
  const answers = (s) => JSON.stringify([s.sync.head(), s.sync.calls({ fields: ALL }), s.sync.call({ n: 9 }), steps(s), s.sync.findings(), s.sync.analyses(), s.sync.search({ q: 'chunk' }), s.planted]);
  const a = answers(synth({ seed: 3, calls: 120 }));
  assert.equal(answers(synth({ seed: 3, calls: 120 })), a);
  assert.notEqual(answers(synth({ seed: 4, calls: 120 })), a);
});

for (const [name, opts] of [['engine', {}], ['connector', { flavor: 'connector' }], ['acp', { flavor: 'acp' }], ['reconstructed', { captureFrom: 41 }]]) {
  test(`${name}: every answer has its shape and keeps its bounds`, () => {
    const s = synth({ seed: 11, calls: 90, ...opts });
    const h = s.sync.head();
    ok('Head', h);
    assert.equal(h.v, PROTOCOL);
    assert.deepEqual(s.caps, h.caps);
    const idx = s.sync.calls({ fields: ALL });
    ok('CallsPage', idx);
    assert.equal(idx.count, h.totals.calls);
    for (const f of ALL) assert.equal(idx.cols[f].length, idx.count, `column ${f}`);
    for (const [f, d] of Object.entries(idx.dict)) assert.ok(idx.cols[f].every((i) => i >= 0 && i < d.length), `dict ${f}`);
    for (let n = 1; n <= h.totals.calls; n++) {
      const c = s.sync.call({ n });
      ok('Call', c, `call ${n}`);
      inBounds(c, `call ${n}`);
    }
    if (h.totals.calls) {
      ok('BodyAnswer', s.sync.body({ n: 2, offset: 100, limit: 500 }));
      if (name === 'connector') ok('BodyAnswer', s.sync.body({ n: 2, wire: 'upstream' }));
    } else {
      assert.throws(() => s.sync.call({ n: 1 }), (e) => e.body?.code === 'unsupported' && validate('TraceError', e.body).length === 0);
      assert.throws(() => s.sync.body({ n: 1 }), (e) => e.body?.code === 'unsupported');
    }
    const all = steps(s);
    assert.equal(all.length, h.totals.steps);
    all.forEach((st, i) => { ok('Step', st, `step ${st.seq}`); assert.equal(st.seq, i + 1, 'seq counts from 1'); });
    ok('StepsPage', s.sync.steps({ from: 3, limit: 5, kinds: ['tool'] }));
    assert.ok(s.sync.steps({ kinds: ['tool'] }).items.every((x) => x.kind === 'tool'));
    for (const p of partsOf(s, allHashes(s))) ok('Part', p, `part ${p.h}`);
    const q = s.sync.search({ q: 'retry', limit: 7 });
    ok('SearchAnswer', q);
    assert.ok(q.hits.length <= 7 && q.total >= q.hits.length);
    ok('FindingsAnswer', s.sync.findings());
    const an = s.sync.analyses();
    ok('AnalysesPage', an);
    for (const a of an.items) ok('Analysis', s.sync.analysis({ id: a.id }));
    assert.throws(() => s.sync.call({ n: 10 ** 6 }), (e) => validate('TraceError', e.body).length === 0);
    assert.throws(() => s.sync.parts({ hashes: [] }), (e) => e.body.code === 'bad_request');
    if (h.caps.analyse) {
      const started = s.sync.analyse({ kind: 'overview', target: {} });
      ok('AnalysisStarted', started);
      ok('Analysis', s.sync.analysis({ id: started.id }));
    } else assert.throws(() => s.sync.analyse({ kind: 'overview', target: {} }), (e) => e.body.code === 'forbidden');
  });
}

test('a part is its bytes\' hash; a body is its recipe; the recipe\'s tokens are usage.in', () => {
  for (const flavor of ['engine', 'connector']) {
    const s = synth({ seed: 5, calls: 70, flavor, captureFrom: 20 });
    const h = s.sync.head();
    const bytesOf = new Map();
    for (let n = 1; n <= h.totals.calls; n++) {
      const c = s.sync.call({ n });
      assert.equal(c.request.next, null, 'small recipes come whole');
      for (const wire of c.upstream ? ['client', 'upstream'] : ['client']) {
        const r = wire === 'client' ? c.request : c.upstream;
        let body = '', at = 0, tokens = r.litTokens, parts = 0;
        const fresh = r.recipe.filter((e) => e.h && !bytesOf.has(e.h)).map((e) => e.h);
        for (let i = 0; i < fresh.length; i += 64) {
          for (const p of s.sync.parts({ hashes: fresh.slice(i, i + 64), limit: LIMITS.partRange }).parts) {
            if (p.enc === 'b64') { bytesOf.set(p.h, null); continue; }
            assert.equal(p.end - p.offset, p.units, 'whole');
            bytesOf.set(p.h, p.enc === 'str' ? JSON.stringify(p.text).slice(1, -1) : p.text);
          }
        }
        for (const e of r.recipe) {
          assert.equal(e.at, at, `call ${n}: entries tile the body`);
          const b = 'lit' in e ? e.lit : bytesOf.get(e.h);
          if (b === null) { // an image: its bytes are the body's own at [at, at+len)
            const raw = s.sync.body({ n, offset: e.at, limit: e.len, wire }).text;
            assert.equal(sha256Hex(raw), e.h, 'an image part is its base64\'s hash');
            body += raw; at += e.len; parts++; tokens += e.tokens; continue;
          }
          if (e.h) { assert.equal(sha256Hex(b), e.h, 'a part is the hash of its bytes'); assert.equal(utf8Len(b), e.len); parts++; tokens += e.tokens; }
          body += b;
          at += utf8Len(b);
        }
        assert.equal(at, r.bodyLen);
        assert.equal(parts, r.parts);
        assert.equal(sha256Hex(body), r.bodySha256, `call ${n} ${wire}: the recipe's bytes are the body`);
        if (wire === 'client') assert.equal(tokens, c.usage.in, `call ${n}: the recipe's tokens are usage.in`);
        assert.ok(c.usage.cached === null || c.usage.cached <= c.usage.in);
        if (n % 9 === 0) { // the body, range by range: each ends before a character, the next starts there
          let got = '', off = 0;
          for (let lim = 333; off < r.bodyLen; lim = lim === 333 ? 1001 : 333) {
            const b = s.sync.body({ n, offset: off, limit: lim, wire });
            assert.equal(b.sha256, r.bodySha256);
            assert.ok(b.offset === off && b.end > b.offset && b.end - b.offset <= lim && b.total === r.bodyLen);
            got += b.text;
            off = b.end;
          }
          assert.equal(got, body);
          const bytes = Buffer.from(body);
          const inside = bytes.findIndex((x) => (x & 0xc0) === 0x80); // a continuation byte
          if (inside > 0) {
            const b = s.sync.body({ n, offset: inside, limit: 50, wire });
            assert.ok(b.offset < inside && (bytes[b.offset] & 0xc0) !== 0x80, 'a range starts at its character\'s first byte');
          }
        }
      }
      if (n < 20) assert.equal(c.request.truth, 'reconstructed'); else assert.equal(c.request.truth, 'exact');
    }
  }
});

test('text ranges never split a character', () => {
  const s = synth({ seed: 2, calls: 40 });
  const task = s.sync.search({ q: 'café-grade' }).hits[0];
  assert.ok(task, 'the task mentions it');
  const full = s.sync.parts({ hashes: [task.h] }).parts[0];
  const astral = full.text.indexOf('\u{1D465}');
  assert.ok(astral > 0);
  const p = s.sync.parts({ hashes: [task.h], offset: astral + 1, limit: 1 }).parts[0];
  assert.equal(p.offset, astral, 'a range starting inside a pair starts at the pair');
  const q = s.sync.parts({ hashes: [task.h], offset: astral, limit: 1 }).parts[0];
  assert.equal(q.end, astral, 'a range ending inside a pair ends before it');
});

test('the scenarios are planted where planted says', () => {
  const s = synth({ seed: 13, calls: 260 });
  const by = Object.fromEntries(s.planted.map((p) => [p.scenario, p]));
  assert.deepEqual(Object.keys(by).sort(), [...SCENARIOS, 'why'].sort());
  const st = steps(s);
  const tool = (id) => st.find((x) => x.kind === 'tool' && x.id === id);
  const call = (n) => s.sync.call({ n });
  const text = (h) => s.sync.parts({ hashes: [h], limit: LIMITS.partRange }).parts[0].text;
  // a tool loop: the same tool, arguments and result, ≥3 times within 6 calls
  const loop = by.loop;
  assert.ok(loop.tools.length >= 3 && loop.calls[1] - loop.calls[0] < 6);
  assert.ok(loop.tools.every((id) => tool(id).argsHash === loop.argsHash && tool(id).result === loop.result));
  // a result cut by a cap, the rest never read
  assert.ok(tool(by.cut.tool).cut && text(by.cut.part).endsWith(by.cut.marker));
  assert.ok(!st.some((x) => x.kind === 'tool' && x.name === 'read_file' && x.argsPreview.includes('offset')));
  const idx = s.sync.calls({ fields: ['flags'] });
  assert.ok(idx.cols.flags[by.cut.call] & 64, 'the call after it holds a cut result');
  // a compaction that drops an instruction: folded, not in the summary, not in the task block
  const cmp = st.find((x) => x.kind === 'compaction' && x.id === by.dropInstruction.compaction);
  assert.ok(cmp.folded.includes(by.dropInstruction.msg) && cmp.reason === 'asked' && cmp.summaryCall > 0);
  assert.equal(call(cmp.summaryCall).purpose, 'compact');
  assert.ok(text(by.dropInstruction.part).includes(by.dropInstruction.sentence));
  assert.ok(!text(cmp.summary).includes(by.dropInstruction.sentence));
  const after = call(cmp.after);
  assert.ok(!after.request.recipe.some((e) => e.h === by.dropInstruction.part), 'the steer is gone from the next request');
  assert.ok(after.request.recipe.some((e) => e.h === cmp.summary), 'the summary is in it');
  const sysTask = after.request.recipe.find((e) => e.kind === 'sys.task');
  assert.ok(!text(sysTask.h).includes(by.dropInstruction.sentence), 'the task block does not pin it');
  // a cache collapse after an early part changed
  const cc = by.cacheCollapse;
  assert.ok(cc.cachedBefore > 10000 && cc.cachedAfter < cc.cachedBefore / 10);
  const notes = s.sync.parts({ hashes: [cc.part] }).parts[0];
  assert.equal(notes.versionOf, cc.prev);
  const r = call(cc.call).request.recipe;
  assert.ok(r.findIndex((e) => e.h === cc.part) < r.length / 4, 'the part that changed sits early in the prompt');
  // a retry storm with a rate-limit hold, and a resend with another body
  const held = call(by.retryStorm.call);
  assert.ok(held.attempts.length > 3 && held.held > 60000 && held.attempts.slice(0, -1).every((a) => a.status === 429 && a.retryAfter > 0));
  const holds = st.filter((x) => x.kind === 'hold' && x.call === held.n);
  assert.ok(holds.length >= 3 && holds.at(-1).at - holds[0].at < 5 * 60000);
  assert.equal(call(by.retryStorm.failed).status, 'error');
  assert.equal(call(by.retryStorm.resend).retryOf, by.retryStorm.failed);
  // sub-runs and a sub-agent session
  const h = s.sync.head();
  const r2 = h.runs.find((x) => x.id === by.subRuns.run);
  assert.ok(r2 && r2.parent === 'r1' && r2.calls === 3 && r2.first === by.subRuns.calls[0] && r2.spawnedBy === by.subRuns.spawn);
  assert.ok(h.sessions.some((x) => x.id === by.subRuns.session));
  assert.ok(st.some((x) => x.kind === 'spawn' && x.ref === `session:${by.subRuns.session}`) && st.some((x) => x.kind === 'deliver' && x.ref === 'run:r2'));
  // an approval that waited
  const ap = st.find((x) => x.seq === by.approvalWait.step);
  assert.ok(ap.kind === 'approval' && ap.ms >= 10 * 60000 && tool(by.approvalWait.tool).approval === ap.seq);
  // a step cap, a mid-run model switch
  assert.ok(st.some((x) => x.kind === 'cap' && x.call === by.stepCap.call) && st.at(-1).stopReason === 'max_turn_requests');
  const sw = call(by.modelSwitch.call);
  assert.equal(sw.model, by.modelSwitch.to);
  assert.ok(st.some((x) => x.kind === 'switch' && x.reason === 'model' && x.call === sw.n));
  assert.ok(s.sync.calls({ fields: ['flags'] }).cols.flags[sw.n - 1] & 32);
  // only the scenarios asked for
  const few = synth({ seed: 13, calls: 80, scenarios: ['loop'] });
  assert.deepEqual(few.planted.map((p) => p.scenario), ['loop']);
});

test('findings name nodes that exist; analyses\' citations verify', () => {
  for (const flavor of ['engine', 'connector', 'acp']) {
    const s = synth({ seed: 17, calls: 220, flavor });
    const h = s.sync.head();
    const st = steps(s);
    const exists = (ref) => {
      const [k, id] = [ref.slice(0, ref.indexOf(':')), ref.slice(ref.indexOf(':') + 1)];
      if (k === 'call') return Number(id) >= 1 && Number(id) <= h.totals.calls;
      if (k === 'part') return s.sync.parts({ hashes: [id] }).missing.length === 0;
      if (k === 'tool') return st.some((x) => x.kind === 'tool' && x.id === id);
      if (k === 'step') return st.some((x) => x.seq === Number(id));
      if (k === 'cmp') return st.some((x) => x.kind === 'compaction' && x.id === id);
      if (k === 'msg') return true; // a folded message's id: in its compaction
      return false;
    };
    const f = s.sync.findings().items;
    assert.ok(f.length >= (flavor === 'acp' ? 3 : 8), `${flavor}: ${f.map((x) => x.detector)}`);
    for (const x of f) for (const ref of x.refs) assert.ok(exists(ref), `${flavor} ${x.id}: ${ref}`);
    const norm = (t) => t.replace(/\s+/g, ' ');
    for (const a of s.sync.analyses().items.map((x) => s.sync.analysis({ id: x.id }))) {
      const cites = [...(a.overview?.decisions || []), ...(a.overview?.problems || []), ...(a.answer?.claims || [])].flatMap((x) => x.cites);
      assert.ok(cites.length >= (a.kind === 'why' ? 2 : 1));
      for (const c of [...cites, ...a.rejected]) {
        const p = s.sync.parts({ hashes: [c.part], limit: LIMITS.partRange }).parts[0];
        const at = norm(p.text.slice(c.start, c.end)) === norm(c.quote);
        assert.equal(at, c.ok, `${a.id}: "${c.quote}" ${c.ok ? 'verifies' : 'is rejected'}`);
        if (c.ok && c.bytes) {
          const raw = p.enc === 'str' ? JSON.stringify(p.text).slice(1, -1) : p.text;
          assert.equal(utf8Len(JSON.stringify(p.text.slice(0, c.start)).slice(1, -1)), c.bytes[0]);
          assert.ok(c.bytes[1] <= utf8Len(raw));
        }
      }
      if (a.answer) assert.ok(a.answer.claims.some((x) => !x.supported && !x.cites.length), 'a claim with no citation is unsupported');
    }
  }
});

test('the call index for 5,000 calls stays within the study\'s budget', () => {
  const s = synth({ seed: 1, calls: INDEX_BUDGET.calls });
  const h = s.sync.head();
  assert.ok(h.totals.calls >= INDEX_BUDGET.calls);
  const idx = s.sync.calls();
  assert.equal(idx.count, INDEX_BUDGET.calls, 'one page holds 5,000 calls');
  const bytes = size(idx);
  assert.ok(bytes <= INDEX_BUDGET.bytes, `the default index of 5,000 calls is ${bytes} bytes, over ${INDEX_BUDGET.bytes}`);
  assert.ok(size(h) < 16384, 'the head is small');
  const wide = s.sync.calls({ fields: ALL });
  inBounds(wide, 'every column');
  assert.ok(wide.count === INDEX_BUDGET.calls || wide.next !== null);
  console.log(`# index of ${idx.count} calls: ${bytes} bytes (budget ${INDEX_BUDGET.bytes}); every column: ${size(wide)} bytes`);
});

/** What golden.json holds: every read's answer for a small trajectory, in three flavors and reconstructed. */
function golden() {
  const s = synth(GOLDEN);
  const h = s.sync.head();
  const by = Object.fromEntries(s.planted.map((p) => [p.scenario, p]));
  const pick = [1, by.loop?.calls[0], by.cut?.call, by.retryStorm?.call, by.retryStorm?.resend,
    steps(s).find((x) => x.kind === 'compaction' && x.summaryCall)?.summaryCall, h.totals.calls].filter(Boolean);
  const calls = Object.fromEntries([...new Set(pick)].map((n) => [n, s.sync.call({ n })]));
  const last = calls[h.totals.calls];
  const hashes = [...new Set(last.request.recipe.filter((e) => e.h).map((e) => e.h))].slice(0, LIMITS.hashes);
  const analyses = s.sync.analyses();
  const conn = synth({ ...GOLDEN, flavor: 'connector' });
  const acp = synth({ ...GOLDEN, flavor: 'acp' });
  const recon = synth({ ...GOLDEN, captureFrom: GOLDEN.calls + 100 });
  return {
    comment: 'Generated by hack/trace-synth.test.mjs from web/trace/model/synth.js; the shapes are docs/protocol/trace.md\'s (shapes.json beside). Regenerate: TRACE_GOLDEN_WRITE=1 node --test hack/trace-synth.test.mjs',
    options: GOLDEN,
    planted: s.planted,
    engine: {
      head: h, calls: s.sync.calls({ fields: ALL }), call: calls, parts: s.sync.parts({ hashes }),
      body: { 1: s.sync.body({ n: 1, limit: LIMITS.bodyRange }) }, steps: s.sync.steps({ limit: LIMITS.steps }),
      search: s.sync.search({ q: 'retry', limit: 10 }), findings: s.sync.findings(), analyses,
      analysis: Object.fromEntries(analyses.items.map((a) => [a.id, s.sync.analysis({ id: a.id })])),
      errors: { call: errorOf(() => s.sync.call({ n: 9999 })), parts: errorOf(() => s.sync.parts({ hashes: [] })) },
    },
    connector: { head: conn.sync.head(), call: { 3: conn.sync.call({ n: 3 }) }, body: { 3: conn.sync.body({ n: 3, wire: 'upstream', limit: 2048 }) }, steps: conn.sync.steps({ limit: 40 }) },
    acp: { head: acp.sync.head(), steps: acp.sync.steps({ limit: 60 }), errors: { body: errorOf(() => acp.sync.body({ n: 1 })) } },
    reconstructed: { head: recon.sync.head(), call: { 2: recon.sync.call({ n: 2 }) } },
  };
}
function errorOf(fn) { try { fn(); } catch (e) { return e.body; } throw new Error('no refusal'); }

test('golden.json is what synth makes of GOLDEN, and every answer in it has its shape', () => {
  const g = golden();
  const text = JSON.stringify(g, null, 1) + '\n';
  if (process.env.TRACE_GOLDEN_WRITE) writeFileSync(GOLDEN_FILE, text);
  const have = readFileSync(GOLDEN_FILE, 'utf8');
  assert.ok(have === text, 'sdk/acp/testdata/trace/golden.json is stale: TRACE_GOLDEN_WRITE=1 node --test hack/trace-synth.test.mjs (and review the diff)');
  assert.ok(have.length < 400000, `golden.json is ${have.length} bytes: keep it small`);
  const e = g.engine;
  ok('Head', e.head); ok('CallsPage', e.calls); ok('PartsAnswer', e.parts); ok('StepsPage', e.steps); ok('SearchAnswer', e.search);
  ok('FindingsAnswer', e.findings); ok('AnalysesPage', e.analyses);
  for (const c of Object.values(e.call)) ok('Call', c);
  for (const b of Object.values(e.body)) ok('BodyAnswer', b);
  for (const a of Object.values(e.analysis)) ok('Analysis', a);
  for (const x of [...Object.values(e.errors), ...Object.values(g.acp.errors)]) ok('TraceError', x);
  ok('Head', g.connector.head); ok('Head', g.acp.head); ok('Head', g.reconstructed.head);
  for (const c of [...Object.values(g.connector.call), ...Object.values(g.reconstructed.call)]) ok('Call', c);
  ok('BodyAnswer', g.connector.body[3]); ok('StepsPage', g.connector.steps); ok('StepsPage', g.acp.steps);
  assert.ok(new Set(g.planted.map((p) => p.scenario)).size >= SCENARIOS.length, 'the small trajectory holds every scenario');
});
