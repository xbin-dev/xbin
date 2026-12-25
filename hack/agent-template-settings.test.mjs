// hack/agent-template-settings.test.mjs — the agent template's settings as
// data (model/settings.js) and the saving of each change as it is made
// (model/config-store.js, D413): the calls held and let go in a forced
// order, so what a quick second change, another window and a late read do to
// each other is the same on every run.
import test from 'node:test';
import assert from 'node:assert/strict';
import { register } from 'node:module';
import { existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const WEB = new URL('../web/', import.meta.url).href;
register('data:text/javascript,' + encodeURIComponent(`
  export async function resolve(s, c, n) { return s.startsWith('/vendor/') ? n(${JSON.stringify(WEB)} + s.slice(8), c) : n(s, c); }`));
globalThis.document = { querySelector: () => null };
globalThis.location = { search: '' };
const S = await import('../builtin-templates/agent/model/settings.js');
const { ConfigStore } = await import('../builtin-templates/agent/model/config-store.js');
const F = S.FIELDS;

// a backend whose answers wait to be let go: calls [{what, part, go(), fail(message)}] in the order they arrive
function backend(config) {
  const calls = [];
  let wake = () => {};
  const merge = (a, b) => { for (const [k, v] of Object.entries(b)) a[k] = v && typeof v === 'object' && !Array.isArray(v) ? merge({ ...(a[k] || {}) }, v) : v; return a; };
  const b = {
    config, calls,
    hold: (what, part) => new Promise((ok, no) => {
      calls.push({ what, part, go: () => { if (part) merge(b.config, part); ok(structuredClone(b.config)); }, fail: (m) => no(new Error(m)) });
      wake();
    }),
    getConfig: () => b.hold('get'),
    patchConfig: (part) => b.hold('patch', part),
    // the n-th call, once it has arrived
    call: async (n) => { while (calls.length <= n) await new Promise((r) => { wake = r; }); return calls[n]; },
  };
  return b;
}
const settle = () => new Promise((r) => setImmediate(r));
async function opened(config) {
  const b = backend(config);
  const st = new ConfigStore(() => {}, b);
  const p = st.load();
  (await b.call(0)).go();
  await p;
  return { b, st };
}

test('a change sends itself alone; what another window set meanwhile stays', async () => {
  const { b, st } = await opened({ models: { general: 'big', code: '' }, maxDepth: 3, features: { docs: true } });
  b.config.models.memory = 'small'; // another window's, since this one read
  b.config.features.vision = false;
  const p = st.set(F['models.code'], 'coder');
  assert.equal(st.value(F['models.code']), 'coder', 'shown as picked while it is on its way');
  assert.equal(st.mark(F['models.code']).state, 'saving');
  const c = await b.call(1);
  assert.deepEqual([c.what, c.part], ['patch', { models: { code: 'coder' } }]);
  c.go();
  assert.equal(await p, true);
  assert.deepEqual(b.config.models, { general: 'big', code: 'coder', memory: 'small' });
  assert.equal(st.value(F['models.memory']), 'small', 'the answer brings the other window’s');
  assert.equal(st.value(F['features.vision']), false);
  assert.equal(st.mark(F['models.code']).state, 'saved');
});

test('two quick changes: one after the other, the later one wins, neither undoes the other', async () => {
  const { b, st } = await opened({ maxDepth: 0, maxSpawn: 0 });
  const all = [st.set(F.maxDepth, '4'), st.set(F.maxDepth, '5'), st.set(F.maxSpawn, '64')];
  await b.call(1);
  await settle();
  assert.equal(b.calls.length, 2, 'the second waits for the first’s answer');
  assert.equal(st.value(F.maxDepth), '5');
  b.calls[1].go();
  await b.call(2);
  assert.equal(st.value(F.maxDepth), '5', 'the first’s answer doesn’t bring 4 back');
  assert.equal(st.mark(F.maxDepth).state, 'saving');
  b.calls[2].go();
  (await b.call(3)).go();
  assert.deepEqual(await Promise.all(all), [true, true, true]);
  assert.deepEqual([b.config.maxDepth, b.config.maxSpawn], [5, 64]);
  assert.equal(st.value(F.maxDepth), '5');
});

test('a read under way when something is changed doesn’t bring the old value back', async () => {
  const { b, st } = await opened({ reasoningEffort: '' });
  const read = st.load();
  const g = await b.call(1);
  const p = st.set(F.reasoningEffort, 'high');
  g.go(); // answers the old one
  await read;
  assert.equal(st.value(F.reasoningEffort), 'high');
  (await b.call(2)).go();
  await p;
  assert.equal(st.value(F.reasoningEffort), 'high');
});

test('a refused pick goes back to what is stored, a refused text stays as typed with why, and the next change still goes', async () => {
  const { b, st } = await opened({ models: { general: 'big' }, idleCompactAfter: '', approve: false });
  const told = [];
  st.refused = (f, m) => told.push([f.key, m]);
  const a = st.set(F['models.general'], 'gone'), i = st.set(F.idleCompactAfter, ' Soon '), s = st.set(F.approve, true);
  (await b.call(1)).fail('no such model');
  (await b.call(2)).fail('idleCompactAfter: a duration, like "6h"');
  (await b.call(3)).go();
  assert.deepEqual(await Promise.all([a, i, s]), [false, false, true]);
  assert.equal(st.value(F['models.general']), 'big');
  assert.deepEqual(st.mark(F['models.general']), { state: 'error', text: 'no such model' });
  assert.equal(st.value(F.idleCompactAfter), 'soon');
  assert.equal(st.mark(F.idleCompactAfter).text, 'a duration, like "6h"', 'the field’s name isn’t said again beside it');
  assert.equal(st.value(F.approve), true);
  assert.deepEqual(told.map((x) => x[0]), ['models.general', 'idleCompactAfter']);
  assert.equal(st.errors([F.idleCompactAfter]), true);
  // put right: emptied, which is what is stored
  assert.equal(await st.set(F.idleCompactAfter, ''), true);
  assert.equal(st.mark(F.idleCompactAfter), null);
  assert.equal(b.calls.length, 4, 'nothing to send');
});

test('a number out of range is refused here, and nothing is sent', async () => {
  const { b, st } = await opened({ maxDepth: 2 });
  for (const bad of ['9', '0', '-1', '2.5', 'many']) {
    assert.equal(await st.set(F.maxDepth, bad), false);
    assert.deepEqual([st.value(F.maxDepth), st.mark(F.maxDepth)], [bad, { state: 'error', text: '1 to 8' }]);
  }
  assert.equal(b.calls.length, 1);
});

test('undo takes a text back to what was stored before each save, another window’s included', async () => {
  const { b, st } = await opened({ system: 'one' });
  const save = async (text) => { const n = b.calls.length, p = st.set(F.system, text); (await b.call(n)).go(); (await b.call(n + 1)).go(); return p; };
  await save('two');
  b.config.system = 'theirs'; // another window's, which this one never read
  await save('three');
  assert.equal(b.config.system, 'three');
  const undo = async () => { const n = b.calls.length, p = st.undo(F.system); (await b.call(n)).go(); return p; };
  await undo();
  assert.deepEqual([b.config.system, st.value(F.system), st.undoable(F.system)], ['theirs', 'theirs', true]);
  await undo();
  assert.deepEqual([b.config.system, st.undoable(F.system)], ['one', false]);
  assert.equal(await st.undo(F.system), false);
});

test('what a field shows: empty for its default, and what was stored before D413 still counts', () => {
  const v = (cfg, k) => S.valueOf(cfg, F[k]);
  assert.equal(v({ tokenBudget: 0 }, 'tokenBudget'), '');
  assert.equal(v({ tokenBudget: 12000 }, 'tokenBudget'), '', 'the default every config before D133 stored');
  assert.equal(v({ tokenBudget: 90000 }, 'tokenBudget'), '90000');
  assert.equal(v({ toolTimeout: 120 }, 'toolTimeout'), '');
  assert.equal(v({ maxIters: 12 }, 'maxTurnSteps'), '', '12 iterations were 96 calls, the default');
  assert.equal(v({ maxIters: 5 }, 'maxTurnSteps'), '40');
  assert.equal(v({ maxIters: 200 }, 'maxTurnSteps'), '500', 'as the backend caps it');
  assert.equal(v({ maxIters: 5, maxTurnSteps: 64 }, 'maxTurnSteps'), '64');
  assert.deepEqual(S.patchOf(F.maxTurnSteps, 0), { maxTurnSteps: 0, maxIters: 0 }, 'emptied: the default, whatever maxIters said');
  assert.deepEqual([v({}, 'features.docs'), v({ features: { docs: false } }, 'features.docs'), v({}, 'approve')], [true, false, false], 'a feature that isn’t named is on');
  assert.deepEqual(S.checkField(F.maxWorkflowTokens, '3,000,000'), { value: 3000000 });
  for (const [t, n] of [['5M', 5e6], ['1.5m', 1.5e6], ['500k', 5e5], ['', 0]]) assert.deepEqual(S.checkField(F.maxWorkflowTokens, t), { value: n }, t); // (D418)
  for (const t of ['2.5', '5G', '2000M', '-1']) assert.ok(S.checkField(F.workflowWarnTokens, t).error, t);
  assert.ok(S.checkField(F.maxWorkflowAgents, '1k').error, 'only where a number may be that large');
  assert.deepEqual([S.placeholderOf(F.workflowWarnTokens), S.placeholderOf(F.maxWorkflowTokens), S.valueOf({ maxWorkflowTokens: 2e7 }, F.maxWorkflowTokens)], ['3,000,000', 'no limit', '20000000']);
  assert.deepEqual(S.checkField(F.tokenBudget, 'Auto'), { value: 0 });
});

test('the pages: every one for a manager, their own MCP servers for anyone else; an old name still opens', () => {
  const mgr = { manager: true }, me = { manager: false };
  assert.deepEqual(S.pagesFor(mgr).map((p) => p.id), ['models', 'instructions', 'limits', 'features', 'classes', 'harnesses', 'skills', 'mcp']);
  assert.deepEqual(S.pagesFor(me).map((p) => p.id), ['mcp']);
  assert.deepEqual([S.pageOf('harnesses', mgr), S.pageOf('config', mgr), S.pageOf('', mgr), S.pageOf('nope', mgr)], ['harnesses', 'models', 'models', 'models']);
  assert.deepEqual([S.pageOf('harnesses', me), S.pageOf('', me)], ['mcp', 'mcp']);
});

test('features: a newer backend’s switch shows by its key, one this backend lacks is left out', () => {
  const g = S.featureGroups(['docs', 'telepathy']);
  assert.deepEqual(g.at(-1), { title: 'Other', fields: [{ key: 'features.telepathy', kind: 'switch', label: 'telepathy', tip: '' }] });
  assert.deepEqual(g.flatMap((x) => x.fields.map((f) => f.key)), ['subagents', 'approve', 'features.docs', 'features.telepathy']);
});

test('every page and field: an icon the set has, a tip of at most two short sentences, a docs section', async () => {
  const { ICON_NAMES } = await import('../web/bx-icons.js').catch(() => ({ ICON_NAMES: null }));
  const { ICONS } = await import('../web/xb/vocab.js');
  const { readFileSync } = await import('node:fs');
  const icons = readFileSync(fileURLToPath(new URL('../web/bx-icons.js', import.meta.url)), 'utf8');
  for (const p of S.PAGES) {
    assert.ok(ICON_NAMES ? ICON_NAMES.includes(p.icon) : new RegExp(`^  '?${p.icon}'?: `, 'm').test(icons), `${p.id}: icon ${p.icon}`);
    assert.ok((p.native || p.icon) in ICONS, `${p.id}: the app has no icon ${p.native || p.icon}`);
  }
  const at = S.docOf('models').split('#')[0], docs = fileURLToPath(new URL('..' + at, import.meta.url)); // the page the tips lead to
  assert.ok(existsSync(docs), at);
  const heads = [...readFileSync(docs, 'utf8').matchAll(/^#+ (.+)$/gm)].map((m) => m[1].toLowerCase().replace(/[^\w\s-]/g, '').trim().replace(/\s/g, '-'));
  for (const p of S.PAGES) assert.ok(heads.includes(S.docOf(p.id).split('#')[1]), `${at} has no section ${S.docOf(p.id)}`);
  for (const f of Object.values(F)) {
    const said = f.tip.split(/[.?!](?:\s|$)/).filter(Boolean);
    assert.ok(f.tip && f.tip.length <= 170 && said.length <= 2, `${f.key}: ${said.length} sentences, ${f.tip.length} characters`);
    assert.doesNotMatch(f.tip + f.label, /[·—]/);
  }
});
