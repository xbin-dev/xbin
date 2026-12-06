// hack/assist-loop.test.mjs — the editor assistant's loop (D287), run by
// `make js-test`: web/assist/loop.js against a scripted model and a fake
// host (tool calls run and fed back until it answers without one; several
// calls in one answer; a tool's error is not the turn's end; the step
// limit; a stop that cancels the call and leaves the conversation whole; a
// refusal in words; a reader offered the reading tools only),
// web/assist/prompt.js (the editor context; the budget
// cuts old contexts, then old tool results, then old exchanges, never the
// latest; reasoning back only to its model), web/assist/fold.js (the
// events as the chat kit's blocks, the proposed files and their
// decisions, a kept view restored) and web/assist/store.js (sessionStorage,
// its cap, a full storage).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Assistant, LOOP_LIMITS, proposedWords } from '../web/assist/loop.js';
import { SYSTEM_PROMPT, editorContext, wireMessages, budgetFor, BUDGET, CONTEXT_LIMITS, estimate, READ_ONLY } from '../web/assist/prompt.js';
import { AssistView, FILE_WORDS } from '../web/assist/fold.js';
import { load, save, drop, shrink, KEEP, PREFIX } from '../web/assist/store.js';
import { LLMError } from '../web/assist/stream.js';
import { fakeHost, scriptedChat, memStorage } from './assist-fake.mjs';

const GO = 'package main\n\nfunc main() {\n\tprintln("Hello")\n}\n';
const run = (opts) => {
  const events = [];
  const a = new Assistant({ tile: 'apps/x', onEvent: (e) => events.push(e), ...opts });
  return { a, events, types: () => events.map((e) => e.type) };
};

test('a turn: read, edit, then an answer — each result goes back with its call, the proposal staged, usage summed', async () => {
  const host = fakeHost({ 'main.go': GO }, { active: { path: 'main.go', selection: { from: 0, to: 0, text: '' }, cursor: { offset: 30, line: 4, col: 2 } } });
  const chat = scriptedChat([
    { calls: [['read_file', { path: 'main.go' }]] },
    { text: 'Changing it.', calls: [['edit_file', { path: 'main.go', old_text: 'println("Hello")', new_text: 'println("Hi")' }]] },
    { text: 'I proposed the change in main.go.' },
  ]);
  const { a, events, types } = run({ host, chat, model: 'up/m' });
  const res = await a.send('say hi instead');
  assert.equal(chat.bodies.length, 3);
  assert.deepEqual(res.usage, { prompt: 300, completion: 60, total: 360, last: { prompt_tokens: 100, completion_tokens: 20, total_tokens: 120 }, steps: 3 });
  // the first request: the system prompt, the editor context with the person's words, the tools, the model
  const b0 = chat.bodies[0];
  assert.equal(b0.model, 'up/m');
  assert.deepEqual(b0.tools.map((t) => t.function.name), ['list_files', 'read_file', 'edit_file', 'create_file']);
  assert.equal(b0.messages[0].role, 'system');
  assert.equal(b0.messages[0].content, SYSTEM_PROMPT);
  assert.match(b0.messages[1].content, /^<editor>\nTile: apps\/x\n\nFiles \(1\):\nmain\.go\n\nOpen file: main\.go, the cursor on line 4, column 2\n\n<file path="main\.go" lines="1-5 of 5">/);
  assert.ok(b0.messages[1].content.endsWith('</editor>\n\nsay hi instead'));
  // the second: the call and its result, matched by id
  const b1 = chat.bodies[1].messages;
  assert.equal(b1[2].role, 'assistant');
  assert.equal(b1[2].content, null);
  assert.deepEqual(b1[2].tool_calls, [{ id: 'call_read_file_0', type: 'function', function: { name: 'read_file', arguments: '{"path":"main.go"}' } }]);
  assert.equal(b1[3].role, 'tool');
  assert.equal(b1[3].tool_call_id, 'call_read_file_0');
  assert.match(b1[3].content, /^<file path="main\.go" lines="1-5">/);
  const b2 = chat.bodies[2].messages;
  assert.equal(b2[4].content, 'Changing it.');
  assert.match(b2[5].content, /^Proposed an edit to main\.go \(\+1 −1\)/);
  assert.deepEqual(host.proposals.map((p) => p.text), [GO.replace('Hello', 'Hi')]);
  assert.deepEqual(types(), ['turn', 'call', 'tool-start', 'tool-done', 'text', 'text', 'call', 'tool-start', 'tool-done', 'proposal', 'text', 'text', 'done']);
  const prop = events.find((e) => e.type === 'proposal');
  assert.equal(prop.path, 'main.go');
  host.decide('main.go', 'all');
  assert.deepEqual(await prop.decided, { accepted: 'all' });
  assert.equal(a.running, false);
});

test('a turn that ends without a word says where its changes are; one with nothing to show says so', async () => {
  // seen with a real model: the edits, then an answer of blank lines only
  const notices = async (host, script) => {
    const events = [];
    await new Assistant({ tile: 'apps/x', host, chat: scriptedChat(script), onEvent: (e) => events.push(e) }).send('go');
    return events.filter((e) => e.type === 'notice').map((e) => e.text);
  };
  assert.deepEqual(await notices(fakeHost({ 'main.go': GO, 'b.go': 'package main\n\nvar b = 1\n' }), [
    { calls: [['edit_file', { path: 'main.go', old_text: 'println("Hello")', new_text: 'println("Hi")' }], ['edit_file', { path: 'b.go', old_text: 'var b = 1', new_text: 'var b = 2' }]] },
    { text: '\n\n\n' },
  ]), ['Proposed changes to main.go and b.go. Accept or reject them in the editor.']);
  assert.equal(proposedWords(['a.go']), 'Proposed changes to a.go. Accept or reject them in the editor.');
  assert.equal(proposedWords(['a', 'b', 'c', 'd']), 'Proposed changes to 4 files. Accept or reject them in the editor.');
  // reading only, then silence: nothing was proposed, and that is said too (it was said only for a first answer)
  assert.deepEqual(await notices(fakeHost({ 'a.txt': 'one\n' }), [{ calls: [['read_file', { path: 'a.txt' }]] }, { text: '' }]), ['The model answered nothing.']);
  // words after the edits: no notice
  assert.deepEqual(await notices(fakeHost({ 'main.go': GO }), [
    { calls: [['edit_file', { path: 'main.go', old_text: 'println("Hello")', new_text: 'println("Hi")' }]] }, { text: 'Proposed.' },
  ]), []);
});

test('several calls in one answer run in order; one tool’s error goes back as a result and the turn goes on', async () => {
  const host = fakeHost({ 'a.txt': 'one\n', 'b.txt': 'two\n' });
  const chat = scriptedChat([
    { calls: [['read_file', { path: 'a.txt' }], ['read_file', { path: 'missing.txt' }], ['edit_file', { path: 'b.txt', old_text: 'zzz', new_text: 'x' }]] },
    { calls: [['edit_file', { path: 'b.txt', old_text: 'two', new_text: 'TWO' }]] },
    { text: 'Done.' },
  ]);
  const { a, events } = run({ host, chat });
  const res = await a.send('go');
  assert.ok(!res.error);
  const tools = chat.bodies[1].messages.filter((m) => m.role === 'tool');
  assert.deepEqual(tools.map((m) => m.tool_call_id), ['call_read_file_0', 'call_read_file_1', 'call_edit_file_2']);
  assert.match(tools[0].content, /one/);
  assert.match(tools[1].content, /^Error: missing\.txt does not exist/);
  assert.match(tools[2].content, /^Error: old_text was not found in b\.txt/);
  assert.equal(host.proposals[0].text, 'TWO\n');
  assert.deepEqual(events.filter((e) => e.type === 'tool-done').map((e) => e.result.ok), [true, false, false, true]);
});

test('the step limit: a model that never stops calling ends the turn with a notice', async () => {
  const chat = scriptedChat(() => ({ calls: [['list_files', {}]] }));
  const { a, events } = run({ host: fakeHost({ 'a': '' }), chat });
  const res = await a.send('loop');
  assert.equal(res.limit, true);
  assert.equal(chat.bodies.length, LOOP_LIMITS.steps);
  assert.equal(LOOP_LIMITS.steps, 20);
  assert.match(events.find((e) => e.type === 'notice').text, /^Stopped after 20 steps\./);
  const last = chat.bodies[chat.bodies.length - 1].messages;
  assert.equal(last.filter((m) => m.role === 'tool').length, 19, 'every call answered');
});

test('a stop cancels the network call: the turn ends, nothing more is asked, the next turn starts clean', async () => {
  let n = 0;
  const chat = scriptedChat(() => (n++ === 0 ? 'hang' : { text: 'fresh' }));
  const { a, events } = run({ host: fakeHost({}), chat });
  const p = a.send('slow one');
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(a.running, true);
  a.stop();
  const res = await p;
  assert.equal(res.stopped, true);
  assert.equal(events[events.length - 1].type, 'done');
  assert.equal(chat.bodies.length, 1);
  await a.send('again');
  assert.equal(chat.bodies.length, 2);
  assert.deepEqual(chat.bodies[1].messages.slice(1).map((m) => m.role), ['user', 'user'], 'the stopped turn left only its message');
});

test('a stop while tools run: the calls not yet run are answered "not run", so the conversation stays whole', async () => {
  const host = fakeHost({ 'a.txt': 'a\n' });
  let release;
  const slow = host.read;
  host.read = async (...args) => { await new Promise((r) => { release = r; }); return slow(...args); };
  const chat = scriptedChat([{ calls: [['read_file', { path: 'a.txt' }], ['read_file', { path: 'a.txt' }]] }, { text: 'next' }]);
  const { a } = run({ host, chat });
  const p = a.send('read twice');
  await new Promise((r) => setTimeout(r, 10));
  a.stop();
  release();
  const res = await p;
  assert.equal(res.stopped, true);
  const tools = a.history.filter((m) => m.role === 'tool');
  assert.equal(tools.length, 2);
  assert.match(tools[1].content, /^Not run: the person stopped the assistant\./);
  host.read = slow;
  await a.send('go on');
  const wire = chat.bodies[1].messages;
  const calls = wire.find((m) => m.tool_calls).tool_calls.map((c) => c.id);
  assert.deepEqual(wire.filter((m) => m.role === 'tool').map((m) => m.tool_call_id), calls);
});

test('a refusal ends the turn with its words; what streamed before it is kept', async () => {
  const chat = scriptedChat([new LLMError('xbin_llm_people_off', 'People may not call the connector', { status: 403 })]);
  const { a, events } = run({ host: fakeHost({}), chat });
  const res = await a.send('hi');
  assert.equal(res.error.code, 'xbin_llm_people_off');
  const err = events.find((e) => e.type === 'error');
  assert.match(err.words.text, /can’t use the workspace’s language model/);
  assert.equal(a.history.length, 1);
});

test('calls without ids, or with one id twice, get ids of their own', async () => {
  const chat = scriptedChat([{ calls: [['list_files', {}, null], ['list_files', {}, 'same'], ['list_files', {}, 'same']] }, { text: 'ok' }]);
  const { a } = run({ host: fakeHost({}), chat });
  await a.send('x');
  const ids = chat.bodies[1].messages.find((m) => m.tool_calls).tool_calls.map((c) => c.id);
  assert.equal(new Set(ids).size, 3);
  assert.deepEqual(chat.bodies[1].messages.filter((m) => m.role === 'tool').map((m) => m.tool_call_id), ids);
});

test('reasoning goes back in its own field, and only to the model that wrote it', async () => {
  const chat = scriptedChat([{ reasoning: 'hmm', calls: [['list_files', {}]] }, { text: 'ok' }, { text: 'ok2' }]);
  const { a } = run({ host: fakeHost({}), chat, model: 'think/fake-think' });
  await a.send('x');
  const asst = chat.bodies[1].messages.find((m) => m.role === 'assistant');
  assert.equal(asst.reasoning_content, 'hmm');
  a.model = 'think/other';
  await a.send('y');
  assert.ok(!chat.bodies[2].messages.some((m) => 'reasoning_content' in m), 'another model gets none');
});

test('the budget: earlier editor contexts go first, then old tool results, then old exchanges — never the latest', () => {
  const big = 'x'.repeat(7000);
  const history = [
    { role: 'user', text: 'first', ctx: `<editor>${big}</editor>` },
    { role: 'assistant', text: '', calls: [{ id: 'a', name: 'read_file', args: '{}' }] },
    { role: 'tool', id: 'a', name: 'read_file', content: big, summary: 'a.go: lines 1–9' },
    { role: 'assistant', text: 'ok' },
    { role: 'user', text: 'second', ctx: `<editor>${big}</editor>` },
    { role: 'assistant', text: '', calls: [{ id: 'b', name: 'read_file', args: '{}' }] },
    { role: 'tool', id: 'b', name: 'read_file', content: big, summary: 'b.go' },
  ];
  const full = wireMessages(history, { budget: 100000 });
  assert.deepEqual(full.cut, { contexts: 0, results: 0, exchanges: 0 });
  const one = wireMessages(history, { budget: full.tokens - 100 });
  assert.deepEqual(one.cut, { contexts: 1, results: 0, exchanges: 0 });
  assert.match(one.messages[1].content, /^<editor>\(the editor context of this earlier message was left out\)<\/editor>\n\nfirst$/);
  const two = wireMessages(history, { budget: full.tokens - 2500 });
  assert.deepEqual(two.cut, { contexts: 1, results: 1, exchanges: 0 });
  assert.match(two.messages[3].content, /^\(Left out to save room: a\.go: lines 1–9\. Call the tool again if you need it\.\)$/);
  assert.equal(two.messages[7].content, big, 'the latest exchange’s result stays');
  // just under what is left once the old context and result are cut: the first exchange goes whole
  const three = wireMessages(history, { budget: two.tokens - 10 });
  assert.deepEqual(three.cut, { contexts: 1, results: 1, exchanges: 1 });
  assert.ok(three.tokens <= two.tokens - 10);
  assert.equal(three.messages[1].role, 'user');
  assert.match(three.messages[1].content, /^\(1 earlier exchange was left out to fit the model's context\.\)\n\n<editor>/);
  assert.ok(three.messages[1].content.endsWith('second'));
  assert.equal(budgetFor(0), BUDGET.unknown);
  assert.equal(budgetFor(32000), 16000);
  assert.equal(budgetFor(1000000), BUDGET.max);
  assert.equal(budgetFor(4000), BUDGET.min);
  assert.equal(estimate('x'.repeat(35)), 10);
});

test('the editor context: a small file whole, a large one around the cursor, the selection with its lines, a capped list, parts added', async () => {
  const small = fakeHost({ 'a.go': 'l1\nl2\nl3\n' }, { active: { path: 'a.go', selection: { from: 3, to: 5, text: 'l2' }, cursor: { offset: 3, line: 2, col: 1 } } });
  const c1 = await editorContext(small, { tile: 'apps/x' });
  assert.match(c1, /<file path="a\.go" lines="1-3 of 3">\n {3}1\tl1\n {3}2\tl2\n {3}3\tl3\n<\/file>/);
  assert.match(c1, /Selected:\n<selection path="a\.go" lines="2-2">\n {3}2\tl2\n<\/selection>/);
  const lines = Array.from({ length: 2000 }, (_, i) => `row ${i + 1}`).join('\n');
  const files = { 'big.txt': lines };
  for (let i = 0; i < 300; i++) files[`f/${String(i).padStart(3, '0')}.txt`] = '';
  const large = fakeHost(files, { active: { path: 'big.txt', selection: null, cursor: { offset: 0, line: 1000, col: 1 } } });
  const c2 = await editorContext(large, { tile: 'apps/x', attached: [{ path: 'f/000.txt', selection: { from: 0, to: 0, text: '' } }, { path: 'big.txt', selection: { from: lines.indexOf('row 5\n'), to: lines.indexOf('row 7\n'), text: 'row 5\nrow 6\n' } }] });
  assert.match(c2, new RegExp(`Files \\(301; the first ${CONTEXT_LIMITS.files} shown, list_files has the rest\\):`));
  assert.match(c2, /Part of it, around the cursor \(read_file has the rest\):\n<file path="big\.txt" lines="940-1100 of 2000">\n 940\trow 940/);
  assert.match(c2, /The person added this part of big\.txt:\n<part path="big\.txt" lines="5-6">\n {3}5\trow 5\n {3}6\trow 6\n<\/part>/);
  assert.doesNotMatch(c2, /f\/000\.txt:/, 'an empty part is left out');
  const broken = { list: () => { throw new Error('x'); }, read: async () => { throw new Error('y'); }, active: () => ({ path: 'z.go' }) };
  assert.equal(await editorContext(broken, { tile: 't' }), '<editor>\nTile: t\n\nOpen file: z.go\n</editor>');
});

test('the view: the events as the kit’s blocks — the message, a tool card with its words and diff, the answer, the files and their decisions', async () => {
  const host = fakeHost({ 'main.go': GO });
  const chat = scriptedChat([{ reasoning: 'thinking', calls: [['edit_file', { path: 'main.go', old_text: 'Hello', new_text: 'Hi' }]] }, { text: 'Proposed.' }]);
  const v = new AssistView();
  const a = new Assistant({ tile: 'apps/x', host, chat, onEvent: (e) => { v.apply(e); if (e.type === 'proposal') e.decided.then((r) => v.decide(e.path, e.seq, r)); } });
  await a.send('hi please', { attached: [{ path: 'main.go', lines: 'lines 4–4', selection: { from: 0, to: 1, text: 'p' } }] });
  assert.deepEqual(v.blocks.map((b) => b.kind), ['user', 'thought', 'tool', 'assistant']);
  assert.equal(v.blocks[0].text, 'hi please');
  assert.deepEqual(v.blocks[0].files[0], { name: 'main.go', path: 'main.go', mime: 'text/plain', size: null, sizeText: 'lines 4–4' });
  assert.equal(v.blocks[1].live, false);
  const tool = v.blocks[2];
  assert.equal(tool.rec.label, 'Edit main.go');
  assert.equal(tool.rec.status, 'completed');
  assert.equal(tool.state, 'done');
  assert.equal(tool.icon, 'pencil');
  assert.deepEqual(tool.outcome, { text: '+1 −1', tone: '' });
  assert.equal(tool.rec.diffs[0].newText, GO.replace('Hello', 'Hi'));
  assert.equal(v.blocks[3].text, 'Proposed.');
  assert.equal(v.running, false);
  assert.deepEqual(v.usage, { used: 120, size: 0 });
  assert.deepEqual(v.files.map((f) => [f.path, f.state, f.add, f.del]), [['main.go', 'pending', 1, 1]]);
  host.decide('main.go', 'some');
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(v.files[0].state, 'some');
  assert.equal(FILE_WORDS.some, 'Partly accepted');
  // kept and restored: same blocks; a proposal still waiting is "not decided" after a reload
  v.files[0].state = 'pending';
  const back = AssistView.from(JSON.parse(JSON.stringify(v.toJSON())));
  assert.deepEqual(back.blocks.map((b) => b.k), v.blocks.map((b) => b.k));
  assert.equal(back.files[0].state, 'lost');
  assert.ok(back.blocks[2].v > 0);
});

test('a person who may only read the tile: the reading tools only, and the context says why', async () => {
  const host = fakeHost({ 'main.go': GO });
  host.canEdit = async () => false;
  const chat = scriptedChat([{ text: 'It prints a greeting.' }]);
  const { a } = run({ host, chat });
  await a.send('explain main.go');
  assert.deepEqual(chat.bodies[0].tools.map((t) => t.function.name), ['list_files', 'read_file']);
  assert.ok(chat.bodies[0].messages[1].content.includes(READ_ONLY));
  host.canEdit = async () => true;
  const chat2 = scriptedChat([{ text: 'ok' }]);
  a.chat = chat2;
  await a.send('and now?');
  assert.equal(chat2.bodies[0].tools.length, 4, 'may write again: every tool');
});

test('the view: a replaced proposal leaves its row to the newer; one whose tab closed undecided is "Not decided"', () => {
  const v = new AssistView();
  v.apply({ type: 'proposal', path: 'a.go', seq: 1, add: 1, del: 1 });
  v.apply({ type: 'proposal', path: 'a.go', seq: 2, add: 2, del: 2 });
  assert.equal(v.decide('a.go', 1, { accepted: 'none', replaced: true }), false);
  assert.equal(v.decide('a.go', 2, { accepted: 'none', replaced: true }), false, 'replaced: the next proposal\'s row takes over');
  assert.equal(v.files[0].state, 'pending');
  v.decide('a.go', 2, { accepted: 'none', closed: true });
  assert.deepEqual([v.files[0].state, FILE_WORDS[v.files[0].state]], ['lost', 'Not decided']);
  v.apply({ type: 'proposal', path: 'b.go', seq: 3, add: 1, del: 0 });
  v.decide('b.go', 3, { accepted: 'some', closed: true });
  assert.equal(v.files[0].state, 'some', 'part of it taken before it closed: partly accepted');
});

test('the view: a failed tool says why; a stop marks what ran as stopped; an error is a notice in words', () => {
  const v = new AssistView();
  v.apply({ type: 'turn', turn: 1, text: 'x' });
  v.apply({ type: 'call', turn: 1, step: 1, key: 'c1', name: 'read_file' });
  assert.equal(v.blocks[1].state, 'writing');
  assert.equal(v.blocks[1].rec.label, 'Read a file');
  v.apply({ type: 'tool-done', turn: 1, step: 1, key: 'c1', name: 'read_file', result: { ok: false, label: 'Read a.go', summary: 'a.go does not exist.', content: 'Error: a.go does not exist.' } });
  assert.equal(v.blocks[1].state, 'error');
  assert.equal(v.blocks[1].result, 'a.go does not exist.');
  v.apply({ type: 'call', turn: 1, step: 2, key: 'c2', name: 'edit_file' });
  v.apply({ type: 'error', turn: 1, step: 2, error: new Error('x'), words: { text: 'The answer broke off.', admin: '' } });
  v.apply({ type: 'done', turn: 1, stopped: true });
  assert.equal(v.blocks[2].state, 'stopped');
  assert.deepEqual(v.blocks.slice(3).map((b) => [b.kind, b.text]), [['notice', 'The answer broke off.'], ['notice', 'Stopped.']]);
  assert.equal(v.blocks[3].tone, 'bad');
});

test('the store: kept per tile in the tab, cut to its cap, and a full storage makes room from the tiles kept longest ago', () => {
  const s = memStorage();
  const conv = { model: 'm', turns: 1, seq: 0, history: [{ role: 'user', text: 'hi', ctx: '' }] };
  assert.equal(save(s, 'apps/x', { model: 'm', conv, view: { blocks: [], files: [] } }), true);
  const got = load(s, 'apps/x');
  assert.equal(got.model, 'm');
  assert.deepEqual(got.conv.history, conv.history);
  assert.ok(s.map.has(PREFIX + 'apps/x'));
  drop(s, 'apps/x');
  assert.equal(load(s, 'apps/x'), null);
  // over the cap: tool results and contexts first, then the oldest exchanges
  const big = 'y'.repeat(KEEP.chars);
  const h = [{ role: 'user', text: 'a', ctx: big }, { role: 'tool', id: '1', name: 'read_file', content: big, summary: 's' }, { role: 'user', text: 'b', ctx: '' }];
  const cut = shrink(h, 2000);
  assert.deepEqual(cut.map((m) => m.role), ['user', 'tool', 'user']);
  assert.equal(cut[0].ctx, '');
  assert.match(cut[1].content, /^\(Left out to save room: s\./);
  assert.deepEqual(shrink([{ role: 'user', text: big }, { role: 'user', text: 'b' }], 2000).map((m) => m.text), ['b']);
  // full: the oldest other tile goes
  const tight = memStorage(3000);
  const small = (t) => ({ model: '', conv: { history: [{ role: 'user', text: t.repeat(900), ctx: '' }] }, view: null });
  assert.equal(save(tight, 'apps/a', small('a')), true);
  assert.equal(save(tight, 'apps/b', small('b')), true);
  assert.equal(save(tight, 'apps/c', small('c')), true);
  assert.equal(load(tight, 'apps/a'), null, 'the oldest made room');
  assert.ok(load(tight, 'apps/c'));
  // nothing fits: not kept, and nothing left half-written
  assert.equal(save(memStorage(10), 'apps/z', small('z')), false);
  assert.equal(load(null, 'x'), null);
});
