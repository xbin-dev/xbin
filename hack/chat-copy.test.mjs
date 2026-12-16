// hack/chat-copy.test.mjs — a message's Copy as Markdown: what it puts on the
// clipboard, from each of the chat kit's two reducers (the Agent tab's fold
// of ACP events, web/agent-fold.js; the agent template's fold of its rows,
// builtin-templates/agent/model/fold.js, which the workspace agent's page
// reads too), and the kit's own helpers (web/chat/copy.js). Run by `make
// js-test`. What reaches the clipboard in a browser — text/plain alone, in
// the shell and through a tile's frame — is driven by hack/ui-harness
// (copyMarkdown) and builtin-templates/agent/test/copy.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';
import { messageMarkdown, joinParts, copyMarkdown, COPY_WORDS } from '../web/chat/copy.js';
import { Fold, blockOf as tabBlockOf, messageText } from '../web/agent-fold.js';

installHooks(); // /vendor/<name> as xbind serves it: the kit the template's models import
const agtt = await import('../builtin-templates/agent/model/fold.js');

// markdown a byte out of place would show: a fence holding markdown-looking lines and trailing blanks, a table with
// an escaped pipe and alignment, lists nested three deep (spaces and a tab), a hard break, CRLF, a trailing newline
const RICH = [
  '# Plan', '', 'Two *steps*  ', 'then **done**.', '',
  '```js', 'const s = "| not | a | table |";', '- not a list', '', '  indented', '```', '',
  '| a | b \\| c |', '|:--|--:|', '| 1 | `x` |', '',
  '1. first', '   - nested', '     - deeper', '\t- tabbed', '2. second', '',
  '> quoted\r\n> more', '',
].join('\n');

// ---- the kit's helpers ---------------------------------------------------------------------------

test('messageMarkdown: a message block\'s source as it stands, byte for byte; nothing for any other kind', () => {
  for (const kind of ['user', 'assistant', 'draft']) assert.equal(messageMarkdown({ kind, text: RICH }), RICH, kind);
  for (const kind of ['thought', 'tool', 'notice', 'turn', 'plan', 'perm', 'ask', 'agent', 'host']) assert.equal(messageMarkdown({ kind, text: 'x' }), '', kind);
  assert.equal(messageMarkdown(null), '');
  assert.equal(messageMarkdown({ kind: 'assistant' }), '');
});

test('joinParts: one message\'s parts in order, a blank line between, none doubled; one part as it is', () => {
  assert.equal(joinParts([RICH]), RICH);
  assert.equal(joinParts(['a', 'b']), 'a\n\nb');
  assert.equal(joinParts(['a\n', '', 'b\n\n', 'c\n']), 'a\n\nb\n\nc\n', 'an earlier part\'s trailing newlines give way to the blank line; the last keeps its own');
  assert.equal(joinParts([]), '');
});

test('the words of the button', () => {
  assert.equal(COPY_WORDS.label, 'Copy as Markdown');
  assert.equal(COPY_WORDS.done, 'Copied');
  assert.ok(!Object.values(COPY_WORDS).some((w) => w.includes('·')), 'no middot');
});

test('copyMarkdown: in a tile\'s frame xbin.copy gets the text and no HTML; elsewhere the document\'s clipboard; empty is no copy', async () => {
  const saved = { window: globalThis.window, xbin: globalThis.xbin, nav: Object.getOwnPropertyDescriptor(globalThis, 'navigator') };
  const sent = [], written = [];
  try {
    globalThis.window = { parent: {} }; // a frame: its parent is another window
    globalThis.xbin = { copy: async (d) => { sent.push(d); return true; } };
    assert.equal(await copyMarkdown(RICH), true);
    assert.deepEqual(sent, [{ text: RICH }], 'one message: the text, nothing else (no html field)');
    // the embedding page refused: the frame's own clipboard
    Object.defineProperty(globalThis, 'navigator', { value: { clipboard: { writeText: async (t) => { written.push(t); } } }, configurable: true });
    globalThis.xbin = { copy: async () => false };
    assert.equal(await copyMarkdown('a'), true);
    assert.deepEqual(written, ['a']);
    // xbind's own chrome (a page of its own): the document's clipboard, xbin.copy not asked
    globalThis.window = {}; globalThis.window.parent = globalThis.window;
    globalThis.xbin = { copy: async () => { throw new Error('not asked'); } };
    assert.equal(await copyMarkdown('b'), true);
    assert.deepEqual(written, ['a', 'b']);
    assert.equal(await copyMarkdown(''), false);
  } finally {
    globalThis.window = saved.window; globalThis.xbin = saved.xbin;
    if (saved.nav) Object.defineProperty(globalThis, 'navigator', saved.nav);
  }
});

// ---- the Agent tab's reducer: ACP events (web/agent-fold.js) ----------------------------------------

let seq = 0;
const ev = (type, data) => ({ seq: ++seq, ts: seq * 100, type, data });
const say = (text, extra = {}) => ev('message.delta', { role: 'agent', text, ...extra });
const think = (text) => ev('thought.delta', { text });
const call = (id, extra = {}) => ev('tool.call', { id, title: 'Read a.go', kind: 'read', status: 'completed', content: [{ type: 'content', content: { type: 'text', text: 'TOOL OUTPUT' } }], ...extra });
const msgs = (f) => f.blocks.filter((b) => b.kind === 'msg');

test('Agent tab: a person\'s message is their words as sent; the agent\'s deltas in order, byte for byte', () => {
  const f = new Fold();
  f.push(ev('message.delta', { role: 'user', text: 'Fix the\n  tests, please ' }));
  const parts = RICH.match(/[\s\S]{1,7}/g); // streamed in small pieces
  for (const p of parts) f.push(say(p));
  f.push(ev('turn.end', { turn: 1, stopReason: 'end_turn' }));
  const [u, a] = msgs(f);
  assert.equal(messageText(f.blocks, u.key), 'Fix the\n  tests, please ');
  assert.equal(messageText(f.blocks, a.key), RICH, 'a fence, a table, nested lists: as the model wrote them');
  // …and the kit's block of the same says the same (what the button reads where the host says nothing more)
  assert.equal(messageMarkdown(tabBlockOf(a)), RICH);
  assert.equal(messageMarkdown(tabBlockOf(u)), 'Fix the\n  tests, please ');
});

test('Agent tab: one message a thought and a call split is its text parts joined in order — without the thought, the call or a notice', () => {
  const f = new Fold();
  f.push(ev('message.delta', { role: 'user', text: 'go' }));
  f.push(say('First I will ', { messageId: 'm1' }));
  f.push(say('look.', { messageId: 'm1' }));
  f.push(call('t1'));
  f.push(think('THINKING'));
  f.push(ev('notice', { text: 'NOTICE' }));
  f.push(say('Found it:\n\n```go\nx := 1\n```\n', { messageId: 'm1' }));
  f.push(say('A new message.', { messageId: 'm2' }));
  f.push(ev('turn.end', { turn: 1 }));
  const [, a1, a2, b] = msgs(f);
  const whole = 'First I will look.\n\nFound it:\n\n```go\nx := 1\n```\n';
  assert.equal(messageText(f.blocks, a1.key), whole, 'from its first bubble');
  assert.equal(messageText(f.blocks, a2.key), whole, '…and from its second: the same message');
  assert.ok(!/THINKING|TOOL OUTPUT|NOTICE|A new message/.test(whole));
  assert.equal(messageText(f.blocks, b.key), 'A new message.', 'another messageId is another message');
});

test('Agent tab: without a messageId each bubble is a message; a turn\'s end and a person\'s message end one', () => {
  const f = new Fold();
  f.push(say('one'));
  f.push(call('t1'));
  f.push(say('two'));
  f.push(say('same id', { messageId: 'm' }));
  f.push(ev('turn.end', { turn: 1 }));
  f.push(say('next turn, same id', { messageId: 'm' }));
  f.push(ev('message.delta', { role: 'user', text: 'hm?' }));
  f.push(say('after the person, same id', { messageId: 'm' }));
  const [one, two, same, next, , after] = msgs(f);
  assert.equal(messageText(f.blocks, one.key), 'one');
  assert.equal(messageText(f.blocks, two.key), 'two');
  assert.equal(messageText(f.blocks, same.key), 'same id', 'a turn\'s end ends a message');
  assert.equal(messageText(f.blocks, next.key), 'next turn, same id', 'a person\'s message ends one');
  assert.equal(messageText(f.blocks, after.key), 'after the person, same id');
  assert.equal(messageText(f.blocks, 99999), '', 'no message with the key');
  assert.equal(messageText(f.blocks, f.blocks.find((x) => x.kind === 'tool').key), '', 'a call is no message');
});

test('Agent tab: a message still streaming is what has arrived; a subagent\'s text is found in its call\'s card', () => {
  const f = new Fold();
  f.push(say('Half a sen', { messageId: 'm' }));
  assert.equal(messageText(f.blocks, msgs(f)[0].key), 'Half a sen');
  f.push(say('tence.', { messageId: 'm' }));
  assert.equal(messageText(f.blocks, msgs(f)[0].key), 'Half a sentence.');
  // a subagent (Claude's Task): its call holds its steps; its text is a message there
  f.push(ev('tool.call', { id: 'task', title: 'Task', kind: 'think', status: 'in_progress', subagent: true, rawInput: { prompt: 'look around' } }));
  const task = f.blocks.find((x) => x.kind === 'tool');
  assert.ok(Array.isArray(task.children), 'a subagent\'s call keeps its steps');
  f.push(say('sub ', { parent: 'task', messageId: 's' }));
  f.push(ev('tool.call', { id: 'r1', parent: 'task', title: 'Read', kind: 'read', status: 'completed' }));
  f.push(say('found', { parent: 'task', messageId: 's' }));
  const inner = task.children.filter((x) => x.kind === 'msg');
  assert.equal(inner.length, 2);
  assert.equal(messageText(f.blocks, inner[0].key), 'sub \n\nfound');
});

// ---- the agent template's reducer: its rows (model/fold.js), the workspace agent's page too ------------

const row = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: 100 + id, ...extra });
const tcall = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const kitBlocks = (v) => agtt.fold(v).map((b) => agtt.blockOf(b));

test('agent template: a message is its row\'s text — byte for byte; its thinking and its calls are blocks of their own, no message', () => {
  const v = { run: { id: 1, status: 'idle' }, steps: [], links: [], messages: [
    row(1, 'user', 'opening'),
    row(2, 'user', 'Make a\n  plan\n\n[attached: a.png (image/png, 12 B)]'),
    row(3, 'assistant', RICH, { reasoning: 'THINKING', toolCalls: [tcall('c1', 'xbin_call', { method: 'GET', path: '/api/x' })] }),
    row(4, 'tool', 'TOOL OUTPUT', { toolCallId: 'c1', name: 'xbin_call' }),
    row(5, 'assistant', 'After the call.'),
  ] };
  const bs = kitBlocks(v);
  const by = (kind) => bs.filter((b) => b.kind === kind);
  assert.deepEqual(by('user').map(messageMarkdown), ['opening', 'Make a\n  plan'], 'the person\'s words, without xbin\'s note of the files');
  assert.deepEqual(by('assistant').map(messageMarkdown), [RICH, 'After the call.'], 'each row as the model wrote it');
  assert.equal(messageMarkdown(by('thought')[0]), '', 'thinking: no message');
  assert.equal(messageMarkdown(by('tool')[0]), '', 'a call: no message');
  assert.ok(!bs.filter((b) => messageMarkdown(b)).some((b) => /THINKING|TOOL OUTPUT/.test(messageMarkdown(b))));
});

test('agent template: the answer still being written is what has arrived; an automation\'s prompt and xbin\'s notes are no message', () => {
  const v = { run: { id: 1, status: 'running' }, steps: [], links: [], messages: [
    row(1, 'user', 'opening'),
    row(2, 'user', 'daily digest', { origin: 'schedule', label: 'morning' }),
    row(3, 'user', '[subagent results]\n#2 done'),
  ], draft: { text: 'Half of `a`\n\n| x |', thinking: 'still thinking', thinkStart: 1, thinkEnd: 2 } };
  const bs = kitBlocks(v);
  const draft = bs.find((b) => b.kind === 'draft');
  assert.equal(messageMarkdown(draft), 'Half of `a`\n\n| x |');
  assert.deepEqual(bs.filter((b) => b.kind === 'notice').map(messageMarkdown), ['', ''], 'what xbin and an automation said: notices, no Copy');
});
