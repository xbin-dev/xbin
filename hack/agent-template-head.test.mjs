// hack/agent-template-head.test.mjs — what an open conversation's head says
// (D413; builtin-templates/agent/model/head.js) and a model's short name in
// the composer's picker (D414; model/model-name.js). The drawn head is
// checked in the browser: builtin-templates/agent/test/head.mjs. Run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks(); // /vendor/<name> as xbind serves it: the kit the template's modules import (web/<name>)
const M = new URL('../builtin-templates/agent/model/', import.meta.url);
const { headState, taskPinned, runsBelow, classTip } = await import(new URL('head.js', M));
const { pinnedTask, modelPicker, topBar } = await import(new URL('rules.js', M));
const { loadNames, shortModel } = await import(new URL('model-name.js', M));
const { modelName } = await import('../web/chat/model-name.js');

const st = (r) => { const s = headState(r); return s && [s.key, s.word, s.tone]; };

test('the state: nothing at rest, a word while there is one', () => {
  for (const status of ['idle', 'done', '', undefined]) assert.equal(headState({ status }), null, `${status}: says nothing`);
  assert.deepEqual(st({ status: 'running' }), ['working', 'working', 'run']);
  assert.deepEqual(st({ status: 'awaiting' }), ['working', 'working', 'run']);
  assert.deepEqual(st({ status: 'sleeping' }), ['working', 'sleeping', 'run']);
  assert.deepEqual(st({ status: 'error' }), ['failed', 'failed', 'bad']);
  assert.deepEqual(st({ status: 'canceled' }), ['stopped', 'stopped', 'idle']);
  assert.deepEqual(st({ status: 'waiting_input' }), ['waiting', 'waiting', 'warn']);
  assert.equal(headState({ status: 'waiting_input', pendingState: { kind: 'approval' } }).tip, 'Waiting for your approval.');
  assert.equal(headState({ status: 'waiting_input', pendingState: { kind: 'question' } }).tip, 'Waiting for your answer.');
});

test('the state of a coding agent: its own where the run says less', () => {
  const r = (status, state, more = {}) => ({ status, engine: 'harness', harness: { provider: 'claude', state, ...more } });
  assert.equal(headState(r('idle', 'ready')), null);
  assert.equal(headState(r('idle', 'stopped')), null);
  assert.deepEqual(st(r('running', 'starting')), ['working', 'starting', 'run']);
  assert.deepEqual(st(r('idle', 'login')), ['waiting', 'needs sign-in', 'warn']);
  assert.deepEqual(st(r('idle', 'lost', { error: 'the sandbox stopped' })), ['failed', 'cut off', 'bad']);
  assert.equal(headState(r('idle', 'lost', { error: 'the sandbox stopped' })).tip, 'the sandbox stopped', 'why, in its tip');
  assert.equal(headState(r('waiting_input', 'login')).key, 'waiting');
});

test('the task is pinned only when there is more than the request on screen', () => {
  const v = (task, more = {}) => ({ run: { id: 1, task }, ...more });
  const one = { first: { text: 'hello' }, count: 1 }, three = { first: { text: 'a' }, latest: { text: 'c' }, count: 3 };
  const shown = (x, more) => taskPinned(x, pinnedTask(x), more);
  assert.equal(shown(v(one)), false, 'one request, on screen');
  assert.equal(shown(v(three)), true, 'several');
  assert.equal(shown(v(one, { hasOlder: true })), true, 'the first is no longer in what is loaded');
  assert.equal(shown(v(one), ['a project task']), true, 'a module adds to it');
  assert.equal(shown(v(null)), false, 'none');
});

test('runs and the class, as the head says them', () => {
  assert.equal(runsBelow({ links: [{}, {}] }), 2);
  assert.equal(runsBelow({ links: [{}], linkCount: 9 }), 9, 'a paged view: its total');
  assert.equal(classTip({ class: { id: 'internal', name: 'Internal', description: 'No web.' } }, { name: 'Internal' }), 'Internal. No web.');
  assert.equal(classTip({}, { name: 'Internal' }), 'Internal');
  assert.equal(topBar({ run: { id: 1, status: 'done' }, links: [] }, null, {}).state, null);
});

const A = 'apps/llm-gw|default/deepseek/deepseek-v4.1-flash-1214', B = 'apps/llm-gw|default/qwen/qwen4-coder-20261101', C = 'apps/other|default/qwen/qwen4-coder-20261101';

test('a model by its short name; before xbind has the rule (chat kit 14), the end of its path', async () => {
  assert.equal(shortModel(A), 'deepseek-v4.1-flash-1214', 'an older xbind');
  await loadNames(async () => ({ modelName }));
  assert.equal(shortModel(A, [A, B]), 'deepseek-v4.1-flash');
  assert.equal(shortModel(B, [A, B]), 'qwen4-coder');
  assert.equal(shortModel(B, [A, B, C]), 'qwen4-coder (llm-gw)', 'two providers offer it: whose');
  assert.equal(shortModel('apps/x|m1', []), 'm1');
  const p = modelPicker(null, A, { data: [A, B].map((ref) => ({ id: ref.split('|')[1], ref, provider: 'apps/llm-gw' })) });
  assert.deepEqual(p.options.map((o) => o.short), ['Default model', 'deepseek-v4.1-flash', 'qwen4-coder']);
  assert.equal(p.tip, 'default/deepseek/deepseek-v4.1-flash-1214. Used from your next new chat.', 'the whole reference in the tip');
});
