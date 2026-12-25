// hack/workflow-words.test.mjs — a person's switch for workflows as
// Settings, Coding agents draws it (web/workflow-words.js, D411), run by
// `make js-test`: on by default, the patch that moves it, a sentence that says
// what it is, and the two figures for its tokens (D418).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { WORKFLOWS, workflowsOn, workflowsPatch, tokensSet, tokensRead, tokensPatch } from '../web/workflow-words.js';

test('on unless the person turned it off', () => {
  for (const p of [null, undefined, {}, { workflows: 'on' }, { workflows: null }]) assert.equal(workflowsOn(p), true, JSON.stringify(p));
  for (const p of [{ workflows: 'off' }, { workflows: false }]) assert.equal(workflowsOn(p), false, JSON.stringify(p));
});

test('the patch says the word, and nothing when nothing moves', () => {
  assert.deepEqual(workflowsPatch({}, false), { workflows: 'off' });
  assert.deepEqual(workflowsPatch({ workflows: 'off' }, true), { workflows: null }, 'on is the default: never set');
  assert.equal(workflowsPatch({}, true), null);
  assert.equal(workflowsPatch({ workflows: 'off' }, false), null);
});

test('the words: what it is, its limits as the engine has them, its tip', async () => {
  assert.equal(WORKFLOWS.about, 'Up to 200 agents a workflow');
  assert.match(WORKFLOWS.tip, /many agents, 8 at a time/);
  for (const w of Object.values(WORKFLOWS)) assert.doesNotMatch(w, /[·!—]/, w);
  // the limits said are the ones the template's settings name as defaults
  const { FIELDS } = await import('../builtin-templates/agent/model/settings.js');
  for (const [k, n] of [['maxWorkflowAgents', 200], ['maxWorkflowParallel', 8], ['workflowWarnTokens', 3000000], ['maxWorkflowTokens', 'no limit']]) assert.equal(FIELDS[k].def, n, k);
  assert.deepEqual([WORKFLOWS.warnNone, WORKFLOWS.maxNone], ['3,000,000', 'no limit']);
  assert.deepEqual([FIELDS.workflowWarnTokens.tip, FIELDS.maxWorkflowTokens.tip], [WORKFLOWS.warnTip, WORKFLOWS.maxTip], 'the same words in both settings');
});

test('the two figures for its tokens: read, shown, saved', () => {
  for (const [text, n] of [['', 0], ['  ', 0], ['5000000', 5e6], ['5,000,000', 5e6], ['5 000 000', 5e6], ['5M', 5e6], ['1.5m', 1.5e6], ['500k', 5e5], ['1.234K', 1234], ['1000', 1000], ['1000000000', 1e9],
    ['999', null], ['0', null], ['1000000001', null], ['2.5', null], ['-5000', null], ['1.2345M', null], ['many', null], ['5G', null], ['3M tokens', null]]) assert.equal(tokensRead(text), n, text);
  const p = { workflowTokens: { warn: 5e6 } };
  assert.deepEqual([tokensSet(p, 'warn'), tokensSet(p, 'max'), tokensSet({}, 'warn'), tokensSet(null, 'max'), tokensSet({ workflowTokens: { max: '7' } }, 'max')], ['5,000,000', '', '', '', '']);
  assert.deepEqual(tokensPatch(p, 'warn', 0), { workflowTokens: { warn: null } }, 'emptied: never set');
  assert.deepEqual(tokensPatch(p, 'max', 2e7), { workflowTokens: { max: 2e7 } });
  assert.deepEqual([tokensPatch(p, 'warn', 5e6), tokensPatch(p, 'max', 0), tokensPatch({}, 'max', 0)], [null, null, null], 'nothing moves');
});

test('the Swift port\'s vectors are what the web\'s module says now', async () => {
  const { workflowWords } = await import('../native/tools/workflow-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/workflow-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(workflowWords)),
    'run: node native/tools/workflow-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/workflow-words.json');
});
