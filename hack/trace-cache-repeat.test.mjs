// hack/trace-cache-repeat.test.mjs — cache-break-repeat
// (web/trace/detect/cache-break-repeat.js, D373): one part that keeps
// breaking the prompt cache, run by `make js-test`:
//   - on the real conversation's numbers (sdk/acp/testdata/trace/cache-s37.json,
//     part kinds only) it names the coordination section: 2 breaks, ~31k
//     tokens, bad (37% of the conversation's input), placed at the first;
//   - on the synthetic world's planted pattern (cacheChurn, opt-in) it names
//     the live coordination section by its provenance;
//   - quiet for one break, for the conversation's tail, for a compaction,
//     for two different parts; the healthy runs are trace-detect-healthy's.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { mini } from './trace-mini.mjs';
import { synth, EXTRA_SCENARIOS } from '../web/trace/model/synth.js';
import { DETECTORS, runDetectors } from '../web/trace/detect/index.js';
import { validate } from '../web/trace/model/validate.js';

const def = DETECTORS.find((d) => d.id === 'cache-break-repeat');
async function find(src) {
  const r = await runDetectors(src, [def], () => {}, { yield: async () => {} });
  assert.deepEqual(r.errors, []);
  for (const f of r.findings) assert.deepEqual(validate('Finding', f), [], f.id);
  return r.findings;
}

/** The s37 fixture as a mini trajectory: its parts by their placeholder ids (no text of the conversation), its numbers. */
function s37() {
  const FX = JSON.parse(readFileSync(new URL('../sdk/acp/testdata/trace/cache-s37.json', import.meta.url), 'utf8'));
  const parts = {};
  for (const c of FX.calls) for (const e of c.recipe) if (Array.isArray(e)) parts[e[0]] = { kind: e[1], text: e[0] };
  return mini({ parts, calls: FX.calls.map((c) => ({ run: c.run, at: c.at, ms: c.ms, model: c.model, in: c.usage.in, cached: c.usage.cached,
    recipe: c.recipe.filter(Array.isArray).map((e) => [`@${e[0]}`, e[2]]) })) });
}

test('on the real conversation\'s numbers it names the coordination section: 2 breaks, ~31k tokens, bad', async () => {
  const f = await find(s37());
  assert.equal(f.length, 1, JSON.stringify(f.map((x) => x.title)));
  assert.equal(f[0].title, 'Coordination broke the prompt cache on 2 calls');
  assert.deepEqual([f[0].severity, f[0].calls, f[0].data.calls, f[0].data.kind], ['bad', [2, 2], [2, 3], 'sys.coord']);
  assert.ok(Math.abs(f[0].data.lost - 31424) < 800 && f[0].data.share > 0.3, `${f[0].data.lost} tokens, ${f[0].data.share} of the conversation's input`);
  assert.match(f[0].text, /changed on 2 calls \(2, 3\)/);
  assert.ok(f[0].refs.includes('call:2') && f[0].refs.includes('call:3'));
});

test('on the synthetic world\'s planted pattern it names the live coordination section by its provenance', async () => {
  assert.ok(EXTRA_SCENARIOS.includes('cacheChurn'));
  const s = synth({ seed: 7, calls: 600, scenarios: ['cacheChurn'] });
  const p = s.planted.find((x) => x.scenario === 'cacheChurn');
  assert.ok(p && p.calls.length === 4, 'planted on four calls in a row');
  const f = await find(s);
  assert.equal(f.length, 1, JSON.stringify(f.map((x) => x.title)));
  assert.deepEqual(f[0].data.calls, p.calls, 'the four calls whose coordination changed');
  assert.match(f[0].data.from, /coordination \(live: coordination\)/);
  assert.deepEqual(f[0].calls, [p.calls[0], p.calls[0]], 'its place: the first break');
  assert.ok(f[0].refs.includes(`part:${p.parts[1]}`), 'the new versions are its parts');
  assert.equal(f[0].severity, 'info', `a few calls of a long conversation: ${f[0].data.share}`);
  // the default trajectories don't hold it
  assert.equal(synth({ seed: 7, calls: 600 }).planted.some((x) => x.scenario === 'cacheChurn'), false);
});

test('quiet for one break, for the conversation\'s tail, for a compaction, for two different parts', async () => {
  const parts = { sys: { kind: 'sys.base', text: 'base' }, tools: { kind: 'tool.def', text: 'tools' },
    ...Object.fromEntries(Array.from({ length: 6 }, (_, i) => [`c${i}`, { kind: 'sys.coord', text: `coordination ${i}` }])),
    n2: { kind: 'sys.notes', text: 'notes 2' }, n3: { kind: 'sys.notes', text: 'notes 3' },
    ...Object.fromEntries(Array.from({ length: 6 }, (_, i) => [`m${i}`, { kind: 'msg.user', text: `message ${i}` }])),
    r1: { kind: 'msg.tool', text: 'result one' }, r2: { kind: 'msg.tool', text: 'result two' } };
  // calls 2..4 each change their coordination section (2,000 tokens in) while 10,000 of tools and messages follow it
  const conv = (n) => Array.from({ length: n }, (_, i) => [`@m${i}`, 2000]);
  const call = (n, coord, f = {}) => ({ in: 2000 + 200 + 8000 + n * 2000, cached: 2048, recipe: [['@sys', 2000], [`@${coord}`, 200], ['@tools', 8000], ...conv(n)], ...f });
  assert.equal((await find(mini({ parts, calls: [call(1, 'c0'), call(2, 'c1'), call(3, 'c2'), call(4, 'c3')] }))).length, 1, 'three breaks at coordination: it fires');
  assert.equal((await find(mini({ parts, calls: [call(1, 'c0'), call(2, 'c1'), call(3, 'c1', { cached: 10240 })] }))).length, 0, 'one break');
  assert.equal((await find(mini({ parts, calls: [call(1, 'c0'), call(2, 'c1', { flags: 8 }), call(3, 'c2', { flags: 8 })] }))).length, 0, 'right after a compaction');
  assert.equal((await find(mini({ parts, calls: [call(1, 'c0'), call(2, 'c1'), { ...call(3, 'c1'), recipe: [['@sys', 2000], ['@n2', 200], ['@tools', 8000], ...conv(3)] }] }))).length, 0, 'two different parts, one break each');
  assert.equal((await find(mini({ parts, calls: [call(1, 'c0'), call(2, 'c1'), call(1, 'c2', { run: 'r2' }), call(2, 'c3', { run: 'r2' })] }))).length, 0, 'one break in each of two conversations: no pattern in either');
  // the tail: the last message's text rewritten on every call (a big tool result) is the conversation's own
  const tail = (n, r) => ({ in: 2000 + 8000 + 4000 + 6000, cached: 10240, recipe: [['@sys', 2000], ['@tools', 8000], ['@m0', 4000], [`@${r}`, 6000]] });
  assert.equal((await find(mini({ parts, calls: [tail(1, 'r1'), tail(2, 'r2'), tail(3, 'r1')] }))).length, 0, 'the conversation\'s tail');
});
