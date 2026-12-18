// hack/agent-template-harness-usage.test.mjs — the agent template's harness
// account line (D360): model/harness-signins.js usageLine over what
// GET /prefs/harness-usage answers — the snapshot of what the conversation
// runs on (its saved sign-in, else the sandbox's own login), the binding
// meter, a used-up plan, a setup-token's and a key's honest words, and the
// same words as xbind's (web/agent-usage-words.js). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url);
installHooks();
const M = await import(new URL('model/harness-signins.js', TPL));
const W = await import('../web/agent-usage-words.js');

const NOW = Date.parse('2026-12-17T12:00:00Z');
const at = (min) => new Date(NOW + min * 60000).toISOString().replace('.000Z', 'Z');
const usage = [
  { key: 'sandbox:codex', harness: 'codex', source: 'sandbox', account: { label: 'ChatGPT Plus', email: 'ada@example.test' }, quotaAt: NOW,
    quota: { pools: [{ poolId: 'codex', meters: [{ meterId: 'primary', label: '5h limit', usedPercent: 62, resetsAt: at(90) }, { meterId: 'secondary', label: 'Weekly limit', usedPercent: 81, resetsAt: at(2880) }] }] } },
  { key: 'saved:hs_1', harness: 'claude', source: 'saved', signin: 'hs_1', account: { label: 'Claude subscription', description: 'OAuth token' }, quota: { pools: [] } },
  { key: 'saved:hs_2', harness: 'claude', source: 'saved', signin: 'hs_2', account: { label: 'Anthropic API key', kind: 'api_key' } },
  { key: 'sandbox:claude', harness: 'claude', source: 'sandbox', account: { label: 'Claude Max', email: 'ada@example.test' },
    quota: { pools: [{ poolId: 'plan', state: 'exhausted', meters: [{ meterId: 'five_hour', label: '5-hour limit', usedPercent: 100, status: 'exceeded', resetsAt: at(45) }] }] },
    exceeded: { poolId: 'plan', meterId: 'five_hour', resetsAt: at(45) } },
];

test('the sandbox\'s own login: the plan, the email, the meter that binds', () => {
  const u = M.usageLine({ provider: 'codex', signin: {} }, usage, NOW);
  assert.deepEqual([u.plan, u.account, u.meter.label, u.meter.amount, u.meter.tone, u.meter.reset], ['ChatGPT Plus', 'ada@example.test', 'Weekly limit', '81%', 'warn', 'resets in 2 days']);
  // xbind's words for the same snapshot
  const x = W.headerView(usage[0], NOW);
  assert.deepEqual([x.plan, x.meter.label, x.meter.amount, x.meter.reset], [u.plan, u.meter.label, u.meter.amount, u.meter.reset]);
});

test('a saved setup-token, a key: honest words', () => {
  assert.equal(M.usageLine({ provider: 'claude', signin: { using: { id: 'hs_1', name: 'Work' } } }, usage, NOW).note, 'usage appears after the first turn');
  const k = M.usageLine({ provider: 'claude', signin: { using: { id: 'hs_2', name: 'Key' } } }, usage, NOW);
  assert.equal(k.note, 'an API key has no plan usage');
  assert.equal(k.meter, null);
});

test('after a switch (D361): the usage of what the next start takes, never the old account\'s under the new name', () => {
  const st = M.signinsOf({ available: true, signins: [{ id: 'hs_1', harness: 'claude', name: 'Work', isDefault: true }, { id: 'hs_2', harness: 'claude', name: 'Key' }] });
  // the adapter stopped for the switch from Work to the key: its summary still names Work as what it started with
  const switched = { provider: 'claude', state: 'stopped', signin: { pick: 'hs_2', using: { id: 'hs_1', name: 'Work' } } };
  assert.equal(M.usageLine(switched, usage, NOW, st).note, 'an API key has no plan usage', 'the key\'s words, not Work\'s');
  const toSandbox = { ...switched, signin: { pick: 'sandbox', using: { id: 'hs_1', name: 'Work' } } };
  assert.deepEqual(M.usageLine(toSandbox, usage, NOW, st).exceeded, { text: 'Plan limit reached', reset: 'resets in 45 min' }, 'the sandbox\'s own login\'s');
  // running again: what it started with
  assert.equal(M.usageLine({ ...switched, state: 'ready', signin: { pick: 'hs_2', using: { id: 'hs_2', name: 'Key' } } }, usage, NOW, st).note, 'an API key has no plan usage');
  // the saved sign-ins not read yet: as before (what it started with)
  assert.equal(M.usageLine(switched, usage, NOW).note, 'usage appears after the first turn');
});

test('a used-up plan says so and when it resets; nothing said, nothing shown', () => {
  const u = M.usageLine({ provider: 'claude', signin: {} }, usage, NOW);
  assert.deepEqual(u.exceeded, { text: 'Plan limit reached', reset: 'resets in 45 min' });
  assert.equal(M.usageLine({ provider: 'gemini', signin: {} }, usage, NOW).shown, false);
  assert.equal(M.usageLine({ provider: 'claude', signin: {} }, null, NOW).shown, false);
  assert.ok(!JSON.stringify(M.usageLine({ provider: 'codex', signin: {} }, usage, NOW)).includes('·'));
});
