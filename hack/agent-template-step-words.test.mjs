// hack/agent-template-step-words.test.mjs — what a step and a group of steps
// are called on a phone's line (builtin-templates/agent/model/step-words.js,
// D425). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const { titleOf, detailOf, went, inflect, spanWords, nowWords, doneWords, shortPath } = await import('../builtin-templates/agent/model/step-words.js');
const { headline, family } = await import('../builtin-templates/agent/model/tool-heads.js');

const tool = (name, args = {}, x = {}) => ({ k: 'tool', name, args: JSON.stringify(args), headline: headline(name, JSON.stringify(args)), fam: family(name), state: 'done', ...x });
const item = (b) => ({ id: 'x', k: b.k, b });

test('an order becomes what happens: present while it works, past once it did', () => {
  const at = (h) => [inflect(h, true), inflect(h, false)];
  assert.deepEqual(at('Run the tests'), ['Running the tests', 'Ran the tests']);
  assert.deepEqual(at('Look up open invoices'), ['Looking up open invoices', 'Looked up open invoices']);
  assert.deepEqual(at('Read auth.go'), ['Reading auth.go', 'Read auth.go']);
  assert.deepEqual(at('Retry the request'), ['Retrying the request', 'Retried the request']);
  assert.deepEqual(at('Create users.go'), ['Creating users.go', 'Created users.go']);
  assert.deepEqual(at('Fix the parser'), ['Fixing the parser', 'Fixed the parser']);
  assert.deepEqual(at('Pin the version'), ['Pinning the version', 'Pinned the version']);
  assert.deepEqual(at('Note: 17 is late'), ['Noting: 17 is late', 'Noted: 17 is late']);
  assert.deepEqual(at('Check'), ['Checking', 'Checked']);
  for (const h of ['Invoices of May', 'TodoWrite', '3 files', '', 'Router: split it']) assert.deepEqual(at(h), [h, h], 'no verb, no change');
});

test('a call without the model\'s own words is said in words, never as a command line or an address', () => {
  assert.equal(titleOf(tool('bash', { command: 'go test ./...' })), 'Ran go test ./...');
  assert.equal(titleOf(tool('bash', { command: 'go test ./...' }, { state: 'running' })), 'Running go test ./...');
  assert.equal(titleOf(tool('bash', { command: 'x', summary: 'Run the tests' })), 'Ran the tests');
  assert.equal(titleOf(tool('read', { path: '/work/api/internal/store.go' })), 'Read internal/store.go');
  assert.equal(titleOf(tool('edit', { path: '/work/api/store.go', old_string: 'return nil', new_string: 'return err' })), 'Edited api/store.go');
  assert.equal(titleOf(tool('xbin_call', { method: 'GET', path: '/api/apps/books/invoices?open=1' })), 'Called books');
  assert.equal(titleOf(tool('web_fetch', { url: 'https://www.acme.example/prices?x=1' }, { state: 'running' })), 'Reading acme.example/prices');
  assert.equal(titleOf(tool('mcp:mail:send_message', { to: 'a' })), 'Used mail: send message');
  assert.equal(titleOf(tool('subagent_wait', { ids: [2, 3] }, { state: 'waiting' })), 'Waiting for 2 subagents');
  assert.equal(titleOf(tool('workspace_map', { filter: 'sales' })), 'Looked over the workspace');
  assert.equal(titleOf(tool('tile_call', { tile: 'sales/orders', method: 'GET', path: '/late' }, { state: 'running' })), 'Asking orders');
  assert.equal(titleOf(tool('some_new_tool', {})), 'Some new tool');
  assert.equal(titleOf(tool('acp:execute', {}, { headline: 'Run the flaky test 20 times', acp: {} })), 'Ran the flaky test 20 times');
  assert.equal(titleOf(tool('acp:execute', {}, { headline: 'go vet ./...', acp: {}, state: 'running' })), 'Running go vet ./...', 'go is a program here, not a verb');
  assert.equal(titleOf({ k: 'agent', link: { label: 'vendor prices' }, state: 'running' }), 'vendor prices');
  assert.equal(titleOf({ k: 'step', kind: 'note', detail: { text: 'tool call(s) approved' } }), 'Approved');
  assert.equal(titleOf({ k: 'step', kind: 'compaction', detail: { messages: 12 } }), 'Summarised 12 earlier messages');
  assert.equal(shortPath('src/a.js'), 'src/a.js');
});

test('at the end of a line: how it ended when badly, else how long or how much', () => {
  const o = (text, tone = '') => tool('bash', { command: 'x' }, { outcome: { text, tone } });
  assert.equal(detailOf(o('exit 0, 14s, job 3', 'ok')), '14s');
  assert.equal(detailOf(o('exit 1, 14s, job 3', 'bad')), 'exit 1');
  assert.equal(detailOf(o('2 matches')), '2 matches');
  assert.equal(detailOf(o('exit 0', 'ok')), '');
  assert.equal(detailOf(tool('bash', {}, { state: 'approval' })), 'waits for you');
  assert.equal(went(o('exit 1', 'bad')), 'error');
  assert.equal(went(o('exit 0', 'ok')), 'done');
});

test('a live group says what it is at by kind: the line holds still while files are read, its newest step under it says which', () => {
  const g = (...bs) => ({ items: bs.map(item) });
  const read = (p, state = 'done') => tool('read', { path: p }, { state });
  const now = (x, o) => nowWords(x, o).title;
  assert.equal(now(g()), 'Thinking');
  assert.equal(now(g(read('a', 'running'))), 'Reading a file');
  assert.equal(now(g(read('a'), { k: 'think', text: 'hm' }, read('b'), read('c', 'running'))), 'Reading 3 files');
  assert.equal(now(g(read('a'), tool('bash', { command: 'make' }, { state: 'running' }))), 'Running a command');
  assert.equal(now(g(read('a'))), 'Thinking', 'between two calls the model is called');
  assert.equal(now(g(read('a')), { drafting: 'text' }), 'Writing');
  const kid = (label, state) => ({ k: 'agent', link: { label }, state });
  assert.equal(now(g(kid('mail', 'running')), { status: 'awaiting' }), 'Mail is working');
  assert.equal(now({ items: [{ id: 'w', k: 'crowd', items: [kid('mail', 'running'), kid('calendar', 'running'), kid('files', 'done')].map(item) }] }, { status: 'awaiting' }), '2 subagents are working');
  assert.equal(now(g(kid('mail', 'approval'), kid('books', 'running')), { status: 'awaiting' }), 'Mail needs your approval');
  assert.deepEqual(nowWords(g(read('a', 'running')), { plan: { now: 'Fix the parser', done: 2, total: 7 } }), { title: 'Fix the parser', detail: '3 of 7' });
});

test('a finished group: how long it took and how many; a lone step says itself; thinking alone is thought', () => {
  const read = tool('read', { path: 'a.go' }, { outcome: { text: '12 lines', tone: '' } });
  const g = (items, x = {}) => ({ items: items.map(item), calls: items.filter((b) => b.k === 'tool').length, failed: 0, ms: 0, from: 100, to: 234, state: 'done', ...x });
  assert.deepEqual(doneWords(g([read, read])), { title: 'Worked for 2 min 14 s', detail: '2 steps' });
  assert.deepEqual(doneWords(g([read, read], { failed: 1 })), { title: 'Worked for 2 min 14 s', detail: '2 steps, 1 failed' });
  assert.deepEqual(doneWords(g([read])), { title: 'Read a.go', detail: '12 lines' });
  assert.deepEqual(doneWords(g([{ k: 'think', text: 'x' }], { ms: 4200 })), { title: 'Thought for 4 s', detail: '' });
  assert.deepEqual(doneWords(g([read, read], { state: 'stopped' })), { title: 'Stopped after 2 min 14 s', detail: '2 steps' });
  assert.deepEqual(doneWords(g([read, read], { state: 'error', to: 100 })), { title: 'Failed', detail: '2 steps' });
  assert.deepEqual(doneWords(g([read, read], { cut: true })), { title: 'Worked', detail: '2 steps and more' });
  assert.deepEqual([0, 59, 60, 134, 3600, 3900].map(spanWords), ['1 s', '59 s', '1 min', '2 min 14 s', '1 h', '1 h 5 min']);
});
