// hack/trace-detect.test.mjs — the deterministic detectors
// (web/trace/detect/, D354; the study's §2.3(e)) on the synthetic
// trajectory (web/trace/model/synth.js) and the runner, run by `make
// js-test`:
//   - the registry is the contract's (shapes.js DETECTORS, in its order),
//     every def has its shape, every threshold says why;
//   - the planted scenarios are found where `planted` says, in every flavor
//     that can know them, and nothing else is found on that trajectory;
//   - the runner pages, yields, reports progress, skips what a source
//     cannot serve (and says why), survives a detector that throws, keeps a
//     finding's id across runs, and reads only the parts asked for.
// The hand-built positives and negatives are hack/trace-detect-mini.test.mjs;
// a healthy long run (no false positive that is bad) is
// hack/trace-detect-healthy.test.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { gzipSync } from 'node:zlib';
import { synth } from '../web/trace/model/synth.js';
import { validate } from '../web/trace/model/validate.js';
import { DETECTORS as IDS, READS } from '../web/trace/model/shapes.js';
import { DETECTORS, runDetectors, findingOf, T } from '../web/trace/detect/index.js';
import { checkExt } from '../web/trace/kit.js';

const quick = { yield: async () => {} };
const run = (src, defs = DETECTORS, opts = {}) => runDetectors(src, defs, () => {}, { ...quick, ...opts });
const by = (s) => Object.fromEntries(s.planted.map((p) => [p.scenario, p]));
const has = (f, refs) => refs.every((r) => f.refs.includes(r));

test('the registry is the contract\'s, every def has its shape, every number says why', () => {
  assert.deepEqual(DETECTORS.map((d) => d.id), Object.keys(IDS), 'DETECTORS, in shapes.js\'s order');
  const reads = READS.map((r) => r[0]);
  for (const d of DETECTORS) {
    assert.ok(d.title && ['info', 'warn', 'bad'].includes(d.severity) && typeof d.run === 'function', d.id);
    assert.ok(d.needs.length && [...d.needs, ...(d.wants || [])].every((n) => reads.includes(n)), `${d.id} needs reads: ${d.needs}`);
    // the same def as an extension (x.<id>) passes the kit's check
    assert.deepEqual(checkExt({ id: 'e', detectors: [{ ...d, id: `x.${d.id}` }] }), [], d.id);
  }
  const src = readFileSync(new URL('../web/trace/detect/thresholds.js', import.meta.url), 'utf8');
  for (const k of Object.keys(T)) assert.match(src, new RegExp(`/\\*\\*[^*]*(?:\\*(?!/)[^*]*)*\\*/\\n\\s+${k}:`), `T.${k} has its reason in a comment`);
});

test('the detectors are pure and small: relative imports only, no DOM, no clock, no crypto.subtle; 60 KB gzipped', () => {
  const dir = new URL('../web/trace/detect/', import.meta.url);
  const files = readdirSync(dir).filter((f) => f.endsWith('.js'));
  assert.ok(files.length >= 20);
  let gz = 0;
  for (const f of [...files.map((x) => `detect/${x}`), 'model/cite.js', 'model/from-acp.js', 'model/acp-fold.js', 'model/infer.js']) {
    const src = readFileSync(new URL(`../web/trace/${f}`, import.meta.url), 'utf8');
    gz += gzipSync(src).length;
    for (const m of src.matchAll(/^\s*(?:import|export)\b[^'"]*?from\s+'([^']+)'/gm)) assert.match(m[1], /^\.\.?\//, `${f} imports ${m[1]}: relative only`);
    const code = src.replace(/\/\*[\s\S]*?\*\/|\/\/.*$/gm, '');
    const hit = /\b(?:document|window|customElements|localStorage|sessionStorage)\s*\.|\bMath\.random\s*\(|\bDate\.now\s*\(|\bnew Date\(\s*\)|crypto\.subtle|lit-all/.exec(code);
    assert.ok(!hit, `${f} stays pure: ${hit?.[0]}`);
    assert.ok(src.split('\n').length < 1000, `${f} under 1,000 lines`);
  }
  // they load with the findings view (and fromAcpLog with an event-log source), never on first paint
  assert.ok(gz <= 60 * 1024, `the analysis modules are ${gz} bytes gzipped, over 60 KB`);
  console.log(`# the analysis modules: ${gz} bytes gzipped (file by file)`);
});

test('the planted scenarios are found, with their nodes, and nothing else (engine)', async () => {
  const s = synth({ seed: 17, calls: 220 });
  const p = by(s);
  const r = await run(s);
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.skipped, []);
  for (const f of r.findings) assert.deepEqual(validate('Finding', f), [], f.id);
  const of = (d) => r.findings.filter((f) => f.detector === d);
  const loop = of('tool-loop');
  assert.equal(loop.length, 1);
  assert.ok(has(loop[0], p.loop.tools.map((t) => `tool:${t}`)) && loop[0].severity === 'warn');
  assert.deepEqual(loop[0].calls, p.loop.calls);
  assert.equal(loop[0].data.argsHash, p.loop.argsHash);
  const cut = of('result-cut');
  assert.ok(cut.length === 1 && has(cut[0], [`tool:${p.cut.tool}`, `part:${p.cut.part}`]) && cut[0].data.marker === p.cut.marker);
  const lost = of('compaction-lost');
  assert.ok(lost.length === 1 && lost[0].severity === 'bad', lost.map((f) => f.text).join('\n'));
  assert.ok(has(lost[0], [`cmp:${p.dropInstruction.compaction}`, `msg:${p.dropInstruction.msg}`, `part:${p.dropInstruction.part}`]));
  assert.equal(lost[0].data.sentences[0].sentence, `Also: ${p.dropInstruction.sentence}`);
  const wait = of('waited');
  assert.ok(wait.length === 1 && has(wait[0], [`tool:${p.approvalWait.tool}`, `step:${p.approvalWait.step}`]) && wait[0].data.ms === p.approvalWait.ms);
  const storm = of('retry-storm');
  assert.ok(storm.length === 1 && has(storm[0], [`call:${p.retryStorm.call}`, `call:${p.retryStorm.failed}`, `call:${p.retryStorm.resend}`]));
  const cc = of('cache-collapse');
  assert.ok(cc.length === 1 && has(cc[0], [`call:${p.cacheCollapse.call}`, `part:${p.cacheCollapse.part}`, `part:${p.cacheCollapse.prev}`]), 'names the notes that changed, and what they were');
  assert.equal(cc[0].data.cachedAfter, p.cacheCollapse.cachedAfter);
  // the misses: the prefix unchanged, the provider read much less; their likely causes (not the collapse: that is a break)
  const cm = of('cache-miss'), misses = s.planted.filter((x) => x.scenario === 'cacheMiss');
  assert.deepEqual(cm.map((f) => [f.data.call, f.data.cause]), misses.map((x) => [x.call, x.cause]), 'each planted miss, with its cause, and nothing else');
  for (const f of cm) assert.ok(has(f, [`call:${f.data.call}`, `call:${f.data.prev}`]) && f.data.missed >= T.cacheSlack && f.data.cached === misses.find((x) => x.call === f.data.call).cached);
  const sw = of('switch');
  assert.ok(sw.some((f) => f.data.reason === 'model' && f.data.from === p.modelSwitch.from && f.data.to === p.modelSwitch.to && f.calls[0] === p.modelSwitch.call));
  assert.ok(sw.some((f) => f.data.reason === 'replay' && f.severity === 'warn' && f.calls[0] === p.retryStorm.resend), 'the refused replay');
  const cap = of('step-cap');
  assert.ok(cap.length === 1 && has(cap[0], [`call:${p.stepCap.call}`, `step:${p.stepCap.step}`]));
  // precision: exactly these, the sub-run (delivered) and its session (answered) are healthy
  assert.deepEqual([...new Set(r.findings.map((f) => f.detector))].sort(),
    ['cache-collapse', 'cache-miss', 'compaction-lost', 'result-cut', 'retry-storm', 'step-cap', 'switch', 'tool-loop', 'waited']);
  assert.equal(r.findings.length, 9 + misses.length, "the nine of before and one a planted miss");
  // in the order of the calls they are about
  const firsts = r.findings.map((f) => f.calls?.[0] ?? Infinity);
  assert.deepEqual(firsts, [...firsts].sort((a, b) => a - b));
});

test('with less truth they degrade: a connector capture, an event log', async () => {
  const c = synth({ seed: 17, calls: 220, flavor: 'connector' });
  const rc = await run(c);
  assert.deepEqual(rc.errors, []);
  const pc = by(c);
  const dc = new Set(rc.findings.map((f) => f.detector));
  // whole-message results: the loop is found by the results' text, not their parts
  const loop = rc.findings.find((f) => f.detector === 'tool-loop');
  assert.ok(loop && has(loop, pc.loop.tools.map((t) => `tool:${t}`)), 'the loop, through the connector');
  for (const d of ['result-cut', 'compaction-lost', 'waited', 'retry-storm', 'cache-collapse', 'switch', 'step-cap']) assert.ok(dc.has(d), `connector: ${d}`);
  const lost = rc.findings.find((f) => f.detector === 'compaction-lost');
  assert.ok(lost.possible, 'a fold read from an inferred compaction is said as possible');
  // no retry or hold events through the connector: the attempts say it
  const storm = rc.findings.find((f) => f.detector === 'retry-storm');
  assert.ok(has(storm, [`call:${pc.retryStorm.call}`]) && storm.data.attempts === pc.retryStorm.attempts);
  // no switch events: the call index says it, and the sub-run's calls on the small model are no switch
  const sw = rc.findings.filter((f) => f.detector === 'switch');
  assert.deepEqual(sw.map((f) => f.calls[0]), [pc.modelSwitch.call]);
  for (const f of rc.findings) assert.deepEqual(validate('Finding', f), [], f.id);

  const a = synth({ seed: 17, calls: 220, flavor: 'acp' });
  const ra = await run(a);
  assert.deepEqual(ra.errors, []);
  assert.deepEqual(ra.skipped.map((x) => x.id).sort(), ['big-part', 'cache-break-repeat', 'cache-collapse', 'cache-miss', 'compaction-lost', 'growth-no-progress']);
  for (const x of ra.skipped) assert.match(x.why, /no model calls/);
  const pa = by(a);
  assert.deepEqual(ra.findings.map((f) => f.detector).sort(), ['result-cut', 'step-cap', 'tool-loop', 'waited']);
  for (const f of ra.findings) assert.equal(f.calls, null, `${f.id}: an event log names no call`);
  assert.ok(has(ra.findings.find((f) => f.detector === 'tool-loop'), pa.loop.tools.map((t) => `tool:${t}`)));
});

test('the runner: pages, yields, progress, skipped and failed detectors, stable ids, extension detectors', async () => {
  const s = synth({ seed: 5, calls: 6000 });
  const asked = { calls: [], steps: 0, parts: 0, call: 0 };
  const src = {
    ...s,
    calls: async (q) => { asked.calls.push(q); return s.sync.calls(q); },
    steps: async (q) => { asked.steps++; return s.sync.steps(q); },
    parts: async (q) => { asked.parts += q.hashes.length; return s.sync.parts(q); },
    call: async (q) => { asked.call++; return s.sync.call(q); },
  };
  let yields = 0;
  const progress = [];
  const emitted = [];
  const boom = { id: 'x.boom', title: 'Boom', severity: 'bad', needs: ['steps'], run() { throw new Error('kaput'); } };
  const mine = { id: 'x.slow-tools', title: 'Slow tools', severity: 'info', needs: ['steps'], run(m, emit) {
    const slow = m.tools.filter((t) => t.ms > 60000);
    if (slow.length) emit({ refs: slow.map((t) => `tool:${t.id}`), text: `${slow.length} tool calls ran over a minute`, data: { n: slow.length } });
  } };
  const r = await runDetectors(src, [...DETECTORS, boom, mine], (f) => emitted.push(f), { yield: async () => { yields++; }, progress: (p) => progress.push(p) });
  assert.equal(asked.calls.length, 2, 'two pages of the call index for 6,000 calls');
  assert.deepEqual(asked.calls.map((q) => q.from), [1, 5001]);
  assert.ok(asked.calls.every((q) => q.fields.includes('attempts') && q.fields.includes('wire')), 'the columns the detectors ask for');
  assert.ok(asked.steps >= 2, 'the timeline in pages');
  const total = s.sync.head().totals.parts;
  assert.ok(asked.parts < total / 10, `parts read: ${asked.parts} of ${total} — only what a detector asked for`);
  assert.ok(yields >= DETECTORS.length + 2, 'yields between pages and detectors');
  assert.ok(progress.some((p) => p.phase === 'calls' && p.done === 6000 && p.total === 6000));
  assert.deepEqual(progress.filter((p) => p.phase === 'detect').map((p) => p.detector), [...DETECTORS.map((d) => d.id), 'x.boom', 'x.slow-tools']);
  assert.deepEqual(r.errors, [{ id: 'x.boom', error: 'kaput' }]);
  assert.ok(r.findings.some((f) => f.detector === 'x.slow-tools' && f.severity === 'info'), 'an instance\'s own detector runs beside the kit\'s');
  assert.equal(emitted.length, r.findings.length);
  assert.equal(new Set(r.findings.map((f) => f.id)).size, r.findings.length, 'ids are unique');
  for (const f of r.findings) assert.deepEqual(validate('Finding', f), [], f.id);
  // the same trajectory read again: the same ids
  const again = await run(s, [...DETECTORS, mine]);
  assert.deepEqual(again.findings.map((f) => f.id), r.findings.map((f) => f.id));
  // a model already read runs again without reading
  const before = asked.calls.length;
  await runDetectors(src, DETECTORS, () => {}, { ...quick, model: r.model });
  assert.equal(asked.calls.length, before, 'opts.model: nothing read again');
});

test('findingOf: ids from the key or the first ref, refs checked, calls ordered', () => {
  const def = { id: 'tool-loop', severity: 'warn', title: 'A tool loop' };
  const ids = new Set();
  const a = findingOf(def, { refs: ['tool:a', 'not a ref', 'call:3'], calls: [9, 4], text: 't' }, ids);
  assert.equal(a.id, 'f-tool-loop-tool:a');
  assert.deepEqual(a.refs, ['tool:a', 'call:3']);
  assert.deepEqual(a.calls, [4, 9]);
  const b = findingOf(def, { refs: ['tool:a'], text: 't', calls: [0, 3] }, ids);
  assert.equal(b.id, 'f-tool-loop-tool:a-2');
  assert.equal(b.calls, null);
  assert.equal(findingOf(def, { key: 'x y', refs: [], text: '' }, ids).id, 'f-tool-loop-x_y');
  for (const f of [a, b]) assert.deepEqual(validate('Finding', f), []);
});
