// hack/subagent-words.test.mjs — a person's sub-agent settings as
// Settings, Coding agents draws them (web/subagent-words.js, D345), run by
// `make js-test`: the defaults, what each coding agent's sub-agents run on,
// which rows show, and what is said beside a choice.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { subPrefsOf, subRows, savedOf, SUB } from '../web/subagent-words.js';

const row = (id, extra = {}) => ({ id, name: id, row: { id, ...extra }, hidden: false, off: false });

test('defaults: off, the workspace\'s models, the first that can run', () => {
  assert.deepEqual(subPrefsOf(null), { on: false, harness: '', use: {} });
  assert.deepEqual(subPrefsOf({}), { on: false, harness: '', use: {} });
  assert.deepEqual(subPrefsOf({ subagents: { on: true, harness: 'codex', use: { claude: 'signin' } } }), { on: true, harness: 'codex', use: { claude: 'signin' } });
  assert.equal(SUB.name, 'Let xbin Agent start other coding agents');
  for (const w of Object.values(SUB)) assert.ok(!w.includes('·'), 'no middot in UI words');
});

test('rows: per coding agent, never one switched off or hidden; xbin Agent has no choice', () => {
  const rows = [row('xbin', { connectorOnly: true, hostProgram: true }), row('claude'), row('codex', { llm: { connector: false } }), { ...row('gemini'), hidden: true }, { ...row('opencode'), off: true }];
  const signins = { harnesses: [{ id: 'claude', signins: [{ id: 's1' }] }, { id: 'codex', signins: [{ id: 's2', refusedAt: 5 }] }] };
  const out = subRows({ rows, prefs: { subagents: { on: true, harness: 'claude', use: { claude: 'signin', codex: 'signin', xbin: 'signin' } } }, signins });
  assert.deepEqual(out.map((r) => r.id), ['xbin', 'claude', 'codex']);
  const [x, c, k] = out;
  assert.deepEqual([x.fixed, x.use, x.note], [true, 'connector', 'Runs on the workspace\'s models only.']);
  assert.deepEqual([c.use, c.isDefault, c.note], ['signin', true, '']);
  assert.equal(k.use, 'signin');
  assert.match(k.note, /No saved sign-in, and the workspace's models can't serve it/);
  const none = subRows({ rows: [row('codex', { llm: { connector: false } })], prefs: {}, signins: null });
  assert.deepEqual([none[0].use, none[0].isDefault], ['connector', false]);
  assert.match(none[0].note, /starts only on your sign-in/);
});

test('a saved sign-in serves unless refused or expired', () => {
  const now = 1000;
  assert.equal(savedOf({ harnesses: [{ id: 'a', signins: [{ expiresAt: 999 }] }] }, 'a', now), false);
  assert.equal(savedOf({ harnesses: [{ id: 'a', signins: [{ expiresAt: 999 }, { expiresAt: 2000 }] }] }, 'a', now), true);
  assert.equal(savedOf(null, 'a', now), false);
});
