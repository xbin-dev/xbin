// hack/assist-inline.test.mjs — Ctrl/Cmd+K's request (D287), run by `make
// js-test`: web/assist/inline.js — the request (one call, no tools, the
// parts capped at their nearest end, the tile header), the answer taken
// off its code fence and the sentences around it however the stream was
// cut, the line end at the selection's end, the provider's async iterable
// (pieces as they stream, a refusal in words, a stop).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { FenceStripper, firstIndent, inlineMessages, inlineProvider, INLINE_LIMITS, INLINE_PROMPT } from '../web/assist/inline.js';
import { TILE_HEADER } from '../web/assist/connector.js';

const strip = (answer, opts, cut) => {
  const s = new FenceStripper(opts);
  let out = '';
  if (!cut) out += s.push(answer);
  else for (let i = 0; i < answer.length; i += cut) out += s.push(answer.slice(i, i + cut));
  return out + s.end();
};
// the same result whatever the stream's pieces were
const stripAll = (answer, opts = {}) => {
  const want = strip(answer, opts, 0);
  for (const n of [1, 2, 3, 5, 8, 13, 50]) assert.equal(strip(answer, opts, n), want, `cut every ${n}: ${JSON.stringify(answer)}`);
  return want;
};

test('a fenced answer: the fence goes, with the sentence before it and whatever follows the closing fence', () => {
  assert.equal(stripAll('```go\nfmt.Println("Hi")\n```', { endNL: 0 }), 'fmt.Println("Hi")');
  assert.equal(stripAll('Here is the change:\n\n```js\nconst a = 1;\nconst b = 2;\n```\nThis renames it.', { endNL: 1 }), 'const a = 1;\nconst b = 2;\n');
  assert.equal(stripAll('~~~\nx\n~~~\n', { endNL: 0 }), 'x');
  assert.equal(stripAll('\n```python\ndef f():\n    return 1\n```\n', { endNL: 0 }), 'def f():\n    return 1');
  assert.equal(stripAll('```\nunclosed\nfence', { endNL: 0 }), 'unclosed\nfence', 'an unclosed fence: what came');
});

test('a plain answer passes as it is; a fence deep inside it is the code’s own', () => {
  assert.equal(stripAll('return a + b', { endNL: 0 }), 'return a + b');
  const md = 'one\ntwo\nthree\nfour\n```\nkept\n```';
  assert.equal(stripAll(md, { endNL: 0 }), md);
  const long = 'x'.repeat(INLINE_LIMITS.lead + 50) + '\n```\ny\n```';
  assert.equal(stripAll(long, { endNL: 0 }), long);
  assert.equal(stripAll('```\nkeep me\n```', { keepFences: true, endNL: 0 }), '```\nkeep me\n```', 'a markdown selection that starts with a fence: nothing stripped');
});

test('the line end follows the selection’s; an insertion keeps the model’s', () => {
  assert.equal(stripAll('foo\n\n', { endNL: 0 }), 'foo');
  assert.equal(stripAll('foo', { endNL: 1 }), 'foo\n');
  assert.equal(stripAll('foo\n', { endNL: 2 }), 'foo\n\n');
  assert.equal(stripAll('a\n\nb\n', { endNL: 1 }), 'a\n\nb\n', 'blank lines inside stay');
  assert.equal(stripAll('foo\n', { endNL: null }), 'foo\n');
  assert.equal(stripAll('', { endNL: 1 }), '', 'nothing answered: nothing added');
});

test('the request: one call without tools, the parts capped at the end nearest the selection, the instruction', () => {
  const before = 'B'.repeat(INLINE_LIMITS.before + 500) + '\nnear before\n';
  const after = 'near after\n' + 'A'.repeat(INLINE_LIMITS.after + 500);
  const [sys, user] = inlineMessages({ path: 'src/a.go', before, selected: 'x := 1\n', after, instruction: 'make it 2' });
  assert.equal(sys.role, 'system');
  assert.equal(sys.content, INLINE_PROMPT);
  assert.match(user.content, /^File: src\/a\.go\n<before>\n\(earlier text left out\)\n/);
  assert.match(user.content, /near before\n<\/before>\n<selection>\nx := 1\n<\/selection>\n<after>\nnear after\n/);
  assert.match(user.content, /\n\(later text left out\)<\/after>\n\nInstruction: make it 2$/);
  assert.ok(user.content.length < INLINE_LIMITS.before + INLINE_LIMITS.after + 200);
  const [, ins] = inlineMessages({ before: 'a', selected: '', after: 'b', instruction: 'add a comment' });
  assert.match(ins.content, /<cursor\/> \(nothing is selected: answer with the text to insert here\)/);
});

const enc = new TextEncoder();
const sseOf = (pieces, fin = 'stop') => pieces.map((p) => `data: ${JSON.stringify({ choices: [{ index: 0, delta: { content: p }, finish_reason: null }] })}\n\n`).join('')
  + `data: ${JSON.stringify({ choices: [{ index: 0, delta: {}, finish_reason: fin }] })}\n\ndata: [DONE]\n\n`;
const respond = (text) => new Response(new ReadableStream({ start(c) { c.enqueue(enc.encode(text)); c.close(); } }), { headers: { 'Content-Type': 'text/event-stream' } });

test('the provider: pieces as they stream, the fence off, the tile named, the tab’s model asked, no tools', async () => {
  const seen = [];
  const fetch = async (url, init) => { seen.push({ url, init }); return respond(sseOf(['Sure:\n```go\n', 'fmt.Println(', '"Hi")\n', '```\n', 'Done.'])); };
  const provide = inlineProvider({ model: (component) => (component === 'apps/x' ? 'up/m' : ''), fetch });
  let out = '';
  for await (const piece of provide({ component: 'apps/x', path: 'main.go', before: 'func main() {\n\t', selected: 'fmt.Println("Hello")', after: '\n}\n', instruction: 'say hi' })) out += piece;
  assert.equal(out, 'fmt.Println("Hi")');
  const body = JSON.parse(seen[0].init.body);
  assert.equal(body.model, 'up/m');
  assert.equal(body.stream, true);
  assert.ok(!('tools' in body));
  assert.equal(seen[0].init.headers[TILE_HEADER], 'apps/x');
  assert.equal(body.messages.length, 2);
});

test('the answer’s first line keeps the selection’s indentation when the model dropped it', async () => {
  // seen with a real model: "\tfoo()\n" selected, the answer "if x {\n\t\tfoo()\n\t}\n" — its later lines indented, its first at the margin
  const run = (sel, pieces) => { const f = firstIndent(sel); return pieces.map(f).join(''); };
  assert.equal(run('\tx := 1\n', ['if a {\n', '\t\tx := 1\n\t}\n']), '\tif a {\n\t\tx := 1\n\t}\n');
  assert.equal(run('    x = 1\n', ['    y = 2\n']), '    y = 2\n', 'kept by the model: as it is');
  assert.equal(run('x := 1\n', ['y := 2\n']), 'y := 2\n', 'a selection at the margin has none to keep');
  assert.equal(run('', ['func f() {}\n']), 'func f() {}\n', 'an insertion: as the model wrote it');
  assert.equal(run('\tx\n', ['', 'y\n', 'z\n']), '\ty\nz\n', 'the first piece that has text, once');
  assert.equal(run('   \n\tx\n', ['y\n']), 'y\n', 'a selection that starts with a blank line carries none');
  // through the provider, behind the fence filter
  const fetch = async () => respond(sseOf(['```go\n', 'if err := run(); err != nil {\n', '\t\tlog.Fatal(err)\n\t}\n', '```']));
  let out = '';
  for await (const piece of inlineProvider({ fetch })({ component: 'apps/x', path: 'main.go', before: 'func main() {\n', selected: '\trun()\n', after: '}\n', instruction: 'check the error' })) out += piece;
  assert.equal(out, '\tif err := run(); err != nil {\n\t\tlog.Fatal(err)\n\t}\n');
});

test('the provider: a refusal throws the person’s words; too long a selection is refused before any call; a stop is an AbortError', async () => {
  const refuse = inlineProvider({ fetch: async () => new Response(JSON.stringify({ error: { message: 'off', code: 'xbin_llm_disabled' } }), { status: 503 }) });
  await assert.rejects(async () => { for await (const _ of refuse({ component: 'apps/x', selected: 'a', instruction: 'x' })) { /* none */ } }, /switched off/);
  let called = false;
  const big = inlineProvider({ fetch: async () => { called = true; return respond(''); } });
  await assert.rejects(async () => { for await (const _ of big({ selected: 'x'.repeat(INLINE_LIMITS.selected + 1), instruction: 'x' })) { /* none */ } }, /too long for an inline edit/);
  await assert.rejects(async () => { for await (const _ of big({ selected: 'x', instruction: '  ' })) { /* none */ } }, /Say what to change/);
  assert.equal(called, false);
  // a stop: the editor's signal aborts the call
  const ac = new AbortController();
  const hang = inlineProvider({
    fetch: async (url, init) => new Response(new ReadableStream({
      start(c) { c.enqueue(enc.encode(sseOf(['partial']).split('\n\n')[0] + '\n\n')); init.signal.addEventListener('abort', () => c.error(new Error('aborted'))); },
    }), { headers: { 'Content-Type': 'text/event-stream' } }),
  });
  setTimeout(() => ac.abort(), 20);
  await assert.rejects(async () => {
    for await (const _ of hang({ component: 'apps/x', selected: '', instruction: 'write', signal: ac.signal })) { /* the start is held: no line yet */ }
  }, (e) => e.name === 'AbortError');
  // an empty answer to a selection says so
  const empty = inlineProvider({ fetch: async () => respond(sseOf([])) });
  await assert.rejects(async () => { for await (const _ of empty({ selected: 'a', instruction: 'x' })) { /* none */ } }, /answered nothing/);
});

test('the provider stops its call when the editor stops reading', async () => {
  let aborted = false;
  const p = inlineProvider({
    fetch: async (url, init) => {
      init.signal.addEventListener('abort', () => { aborted = true; });
      return new Response(new ReadableStream({ start(c) { c.enqueue(enc.encode(sseOf(['one\n', 'two\n', 'three\n', 'four\n', 'five\n']).replace(/data: \[DONE\]\n\n$/, ''))); } }), { headers: { 'Content-Type': 'text/event-stream' } });
    },
  });
  for await (const piece of p({ selected: 'x\n', instruction: 'go' })) { assert.ok(piece); break; }
  assert.equal(aborted, true);
});
