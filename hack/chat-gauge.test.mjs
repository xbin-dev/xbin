// hack/chat-gauge.test.mjs — the chat kit's gauge figures and a model's
// short name (web/chat/gauge-model.js, model-name.js; revision 14, D414).
// The tip and the drawn gauges are the browser's: hack/ui-harness/passes/tips.js.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { amount, figures, share, toneOf } from '../web/chat/gauge-model.js';
import { modelName } from '../web/chat/model-name.js';

test('a gauge in figures: short, and only what is known', () => {
  assert.deepEqual([0, 999, 1000, 1240, 9949, 9950, 16400, 985000, 999500, 1048576, 12e6].map(amount), ['0', '999', '1k', '1.2k', '9.9k', '10k', '16k', '985k', '1M', '1.05M', '12M']);
  assert.equal(figures({ used: 16400, of: 985000 }), '16k / 985k');
  assert.equal(figures({ used: 16400, of: 0 }), '16k');
  assert.equal(figures(null), '0');
});

test('its share and tone: warn from 70 %, bad from 90 %, the caller may say', () => {
  assert.equal(share({ used: 5, of: 10 }), 0.5);
  assert.equal(share({ used: 50, of: 10 }), 1);
  assert.equal(share({ used: 5 }), 0);
  assert.deepEqual([0.69, 0.7, 0.89, 0.9, 2].map((used) => toneOf({ used, of: 1 })), ['', 'warn', 'warn', 'bad', 'bad']);
  assert.equal(toneOf({ used: 1, of: 1, tone: '' }), '');
});

test('the app\'s gauge answers the same (native/spec/gauge-vectors.json, GaugeTests)', () => {
  const v = JSON.parse(readFileSync(new URL('../native/spec/gauge-vectors.json', import.meta.url), 'utf8'));
  for (const [n, said] of v.amounts) assert.equal(amount(n), said);
  for (const [used, of, said] of v.figures) assert.equal(figures({ used, of }), said);
  for (const [used, of, tone] of v.tones) assert.equal(toneOf({ used, of }), tone, `${used} of ${of}`);
});

test('a model by its short name, and told from its neighbours', () => {
  assert.equal(modelName('default/deepseek/deepseek-v4.1-flash-1214'), 'deepseek-v4.1-flash');
  assert.equal(modelName('hosted/claude-sonnet-4-20250514'), 'claude-sonnet-4');
  assert.equal(modelName('gpt-5-2025-08-07'), 'gpt-5');
  assert.equal(modelName('claude-3-5-sonnet@20240620'), 'claude-3-5-sonnet');
  for (const same of ['kimi-k3', 'glm-5.2', 'gpt-4o', 'qwen3-32b', 'opus']) assert.equal(modelName(same), same);
  assert.equal(modelName('1214'), '1214');
  assert.equal(modelName(''), '');
  assert.equal(modelName(undefined), '');
  const offered = ['a/flash-1214', 'a/flash-1301', 'b/big', 'c/big', 'c/kimi-k3'];
  assert.deepEqual(offered.map((m) => modelName(m, offered)), ['flash-1214', 'flash-1301', 'b/big', 'c/big', 'kimi-k3']);
});
