// hack/workflow-words.test.mjs — a person's switch for workflows as
// Settings, Coding agents draws it (web/workflow-words.js, D411), run by
// `make js-test`: on by default, the patch that moves it, and a sentence that
// says what it is and what it costs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { WORKFLOWS, workflowsOn, workflowsPatch } from '../web/workflow-words.js';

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

test('the words: what it is, its limits as the engine has them, its tip', () => {
  assert.equal(WORKFLOWS.about, 'Up to 200 agents and 3M tokens a workflow', 'what the switch may cost, in the open');
  assert.match(WORKFLOWS.tip, /many agents, 8 at a time/);
  for (const w of Object.values(WORKFLOWS)) assert.doesNotMatch(w, /[·!—]/, w);
  // the limits said are the ones the template's settings name as defaults
  const limits = readFileSync(new URL('../builtin-templates/agent/model/actions.js', import.meta.url), 'utf8');
  for (const [k, n] of [['maxWorkflowAgents', 200], ['maxWorkflowParallel', 8], ['maxWorkflowTokens', 3000000]]) assert.match(limits, new RegExp(`\\['${k}', '[^']+', ${n},`), k);
});

test('the Swift port\'s vectors are what the web\'s module says now', async () => {
  const { workflowWords } = await import('../native/tools/workflow-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/workflow-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(workflowWords)),
    'run: node native/tools/workflow-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/workflow-words.json');
});
