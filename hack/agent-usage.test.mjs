// hack/agent-usage.test.mjs — the words of a person's coding agents' account
// and plan usage (web/agent-usage-words.js, D360), run by `make js-test`:
// the honest rows (a setup-token, a key, nothing yet), the binding meter,
// the email hidden, a used-up plan — and the Swift port's vectors are fresh.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { USAGE, usageView, headerView, binding, resetWords, seenWords, windowWords } from '../web/agent-usage-words.js';
import usageWords, { SNAPS } from '../native/tools/usage-words.mjs';

const NOW = usageWords.now;

test('a saved Claude token says what it is and when usage comes', () => {
  const v = usageView(null, { kind: 'setup-token', now: NOW });
  assert.equal(v.plan, 'Claude subscription');
  assert.equal(v.note, 'usage appears after the first turn');
  assert.equal(v.account, '', 'a setup-token names no email');
  const after = usageView(SNAPS.claudeTokenTurned, { kind: 'setup-token', now: NOW });
  assert.equal(after.note, '');
  assert.deepEqual(after.meters.map((m) => [m.label, m.amount, m.tone, m.reset]), [['5-hour limit', '87%', 'warn', 'resets in 45 min'], ['Weekly limit', '12%', 'ok', 'resets in 6 days']]);
  assert.equal(after.seen, 'seen 3 h ago');
});

test('an API key has no plan usage, whoever names it', () => {
  for (const [snap, kind] of [[null, 'api-key'], [SNAPS.claudeKey, 'api-key'], [SNAPS.codexKey, '']]) {
    const v = usageView(snap, { kind, now: NOW });
    assert.equal(v.note, USAGE.keyNoUsage);
    assert.deepEqual(v.meters, []);
  }
});

test('the email shows unless this device hides it; a name stands in', () => {
  assert.equal(usageView(SNAPS.claudeMax, { now: NOW }).account, 'ada@example.com');
  assert.equal(usageView(SNAPS.claudeMax, { showEmail: false, now: NOW }).account, '');
  assert.equal(usageView(SNAPS.nameOnly, { showEmail: false, now: NOW }).account, 'Ada L.');
});

test('the header: the plan and the meter that binds, or the limit reached', () => {
  assert.equal(binding(SNAPS.claudeMax, NOW).id, 'seven_day', 'the fuller window binds');
  const h = headerView(SNAPS.codexPlus, NOW);
  assert.deepEqual(h.exceeded, { text: 'Plan limit reached', reset: 'resets in 2 days' });
  assert.equal(headerView(SNAPS.pastReset, NOW).exceeded, null, 'a reset that passed no longer binds');
  assert.equal(headerView(null, NOW), null);
});

test('times and windows', () => {
  assert.equal(resetWords('2026-12-17T14:14:00Z', NOW), 'resets in 2 h 14 min');
  assert.equal(resetWords('', NOW), '');
  assert.equal(seenWords(NOW - 12 * 60000, NOW), 'seen 12 min ago');
  assert.equal(windowWords('PT5H'), '5h');
  assert.equal(windowWords('P7D'), 'weekly');
});

test('no word is joined by a middle dot', () => {
  const all = JSON.stringify(usageWords);
  assert.ok(!all.includes('·'));
});

test('the Swift port\'s vectors are fresh (node native/tools/usage-words.mjs)', () => {
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/usage-words.json', import.meta.url);
  assert.equal(readFileSync(file, 'utf8'), `${JSON.stringify(usageWords, null, 1)}\n`);
});
