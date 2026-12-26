// hack/agent-template-waits.test.mjs — what waits for the person in an open
// conversation (builtin-templates/agent/model/waits.js) and what is taken
// from it into the next message (model/quote.js), as the app docks and draws
// them (D425, D428). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const { waitsOf, askOf, endOf, wasStopped } = await import('../builtin-templates/agent/model/waits.js');
const { withQuote, splitQuote, repliesOf, chipWords } = await import('../builtin-templates/agent/model/quote.js');

const call = (name, args) => ({ id: 'c', function: { name, arguments: JSON.stringify(args) } });
const waiting = (id, since, x = {}) => ({ id, status: 'waiting_input', pendingState: { kind: 'approval', park: 'p' + id, since, toolCalls: [call('bash', { command: 'make' })], ...x } });

test('what waits: the conversation\'s own and its subagents\', the newest first, each once, by what the stream said last', () => {
  const kid = (id, label, child, blocks = null) => ({ k: 'agent', childId: id, link: { label }, child, blocks });
  const blocks = [kid(2, 'mail', { status: 'running' }), kid(3, 'calendar', waiting(3, 30), [kid(4, 'inner', waiting(4, 50))]), kid(5, 'files', { status: 'idle' })];
  const held = new Map([[2, waiting(2, 40)], [5, { status: 'idle' }]]);
  const w = waitsOf({ run: waiting(1, 20) }, blocks, { held });
  assert.deepEqual(w.map((x) => [x.run, x.who, x.kind, x.park]), [[4, 'inner', 'approval', 'p4'], [2, 'mail', 'approval', 'p2'], [3, 'calendar', 'approval', 'p3'], [1, '', 'approval', 'p1']]);
  held.set(3, { status: 'running', pendingState: null });
  assert.deepEqual(waitsOf({ run: { id: 1, status: 'awaiting' } }, blocks, { held }).map((x) => x.run), [4, 2], 'answered elsewhere: gone');
  assert.deepEqual(waitsOf({ run: { id: 1, status: 'waiting_input', pendingState: { kind: 'ask' } } }, []), [], 'a question in words is answered in the composer');
  const h = { id: 1, status: 'waiting_input', pendingState: { kind: 'approval', park: 'x', harness: { pid: '1' } } };
  assert.equal(waitsOf({ run: h }, [])[0].kind, 'permission');
  assert.equal(waitsOf({ run: { ...h, pendingState: { kind: 'login', harness: {} } } }, [])[0].kind, 'login');
});

test('an approval says what would run, all of it, and where', () => {
  assert.deepEqual(askOf([call('xbin_call', { method: 'POST', path: '/api/apps/books/remind', body: { id: 17 }, summary: 'Send the reminder for invoice 17' })]),
    { title: 'Send the reminder for invoice 17', icon: 'network', text: '', code: 'POST /api/apps/books/remind\n{\n  "id": 17\n}' });
  assert.deepEqual(askOf([call('bash', { command: 'rm -rf build && make' })]), { title: 'Run a command', icon: 'terminal', text: '', code: '$ rm -rf build && make' });
  assert.deepEqual(askOf([call('mcp:mail:send_message', { to: 'ada@example.com', body: 'Hi\nAda' })]), { title: 'Send message with mail', icon: 'plug', text: '', code: 'to: ada@example.com\nbody: \nHi\nAda' });
  const two = askOf([call('bash', { command: 'make' }), call('xbin_call', { method: 'GET', path: '/api/apps/books/x' })]);
  assert.equal(two.title, '2 actions');
  assert.equal(two.text, 'Run a command\nCall apps/books');
  assert.equal(two.code, '$ make\n\nGET /api/apps/books/x', 'nothing left out');
});

test('what an approval is about, in the words its notification says too', () => {
  const cases = JSON.parse(readFileSync(new URL('../builtin-templates/agent/_backend/testdata/approval_words.json', import.meta.url), 'utf8'));
  assert.ok(cases.length > 5);
  for (const c of cases) assert.equal(askOf(c.calls.map((x) => call(x.name, x.args))).title, c.title, c.name);
});

test('a turn that ended before its end: what can be done now', () => {
  const v = (run) => ({ run });
  assert.deepEqual(endOf(v({ status: 'error' }), { retry: true }).acts, ['retry']);
  assert.equal(endOf(v({ status: 'running' }), { retry: true }), null);
  assert.equal(endOf(v({ status: 'idle', result: 'fine' })), null);
  assert.deepEqual(endOf(v({ status: 'idle' }), { unfinished: { reason: 'It planned and stopped.' } }), { key: 'unfinished', tone: 'warn', title: 'Stopped before the end', text: 'It planned and stopped.', acts: ['go-on', 'dismiss'] });
  assert.equal(endOf(v({ status: 'idle', result: 'stopped after 40 steps in one turn (maxTurnSteps) — send a message to continue' })).title, 'Stopped before the end');
  assert.equal(endOf(v({ status: 'idle', engine: 'harness', harness: { provider: 'claude', state: 'lost', error: 'the sandbox restarted' } }), { retry: true }).title, 'Claude Code was cut off');
  assert.equal(endOf(v({ status: 'error' }), { retry: true, talk: false }), null, 'a reader can do nothing about it');
  assert.equal(wasStopped(v({ status: 'idle', result: 'interrupted by the owner' })), true);
});

test('a quote rides at the head of the message and is found there again', () => {
  const m = withQuote('Two lines\nof it', 'Is that so?');
  assert.equal(m, '> Two lines\n> of it\n\nIs that so?');
  assert.deepEqual(splitQuote(m), { quote: 'Two lines\nof it', text: 'Is that so?' });
  assert.deepEqual(splitQuote('no quote'), { quote: '', text: 'no quote' });
  assert.deepEqual(splitQuote('> only a quote'), { quote: '', text: '> only a quote' });
  assert.equal(withQuote('', 'x'), 'x');
  assert.ok(withQuote('a'.repeat(9000), 'x').length < 2100);
  assert.equal(chipWords('The comparison is done on strings, so a token that expires', 20), 'The comparison is d…');
});

test('a plain question\'s answers, only where a tap can say them', () => {
  const at = (t) => repliesOf(t).map((r) => r.label);
  assert.deepEqual(at('It is ready.\n\nShould I send it?'), ['Yes', 'No']);
  assert.deepEqual(at('Do you want me to fix the other two as well?'), ['Yes', 'No']);
  assert.deepEqual(at('Which day suits you, Monday or Tuesday?'), ['Monday', 'Tuesday']);
  assert.deepEqual(at('What should the page be called?'), []);
  assert.deepEqual(at('Should I use the first or something else?'), []);
  assert.deepEqual(at('Done.'), []);
});
