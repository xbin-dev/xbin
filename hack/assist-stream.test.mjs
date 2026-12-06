// hack/assist-stream.test.mjs — the editor assistant's reading of the LLM
// connector (D287), run by `make js-test`: web/assist/stream.js (server-sent
// events split anywhere — mid-line, mid-CRLF, mid-character — comments,
// [DONE], empty choices; text, reasoning and several tool calls assembled
// from pieces; usage; the connector's JSON errors before the stream and an
// upstream's during it; a stream that drops; a stop) and
// web/assist/connector.js (the tile header and the cookie on every call,
// the model picker's default, the words of every refusal).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SSEParser, ChatAnswer, readChat, errorOf, LLMError } from '../web/assist/stream.js';
import { connector, modelChoices, refusal, toolsRefused, TILE_HEADER } from '../web/assist/connector.js';

const enc = new TextEncoder();
const sse = (...objs) => objs.map((o) => `data: ${typeof o === 'string' ? o : JSON.stringify(o)}\n\n`).join('');
const delta = (d, fin = null) => ({ id: 'x', object: 'chat.completion.chunk', model: 'fake-chat', choices: [{ index: 0, delta: d, finish_reason: fin }] });

// a streamed Response whose body arrives as these byte pieces (each a string's bytes, or raw bytes)
function streamed(pieces, { status = 200, ctype = 'text/event-stream', fail = null, hang = false } = {}) {
  let i = 0;
  const body = new ReadableStream({
    pull(c) {
      if (i < pieces.length) { const p = pieces[i++]; c.enqueue(typeof p === 'string' ? enc.encode(p) : p); return undefined; }
      if (fail) { c.error(fail); return undefined; }
      if (hang) return new Promise(() => {});
      c.close();
      return undefined;
    },
  });
  return new Response(body, { status, headers: { 'Content-Type': ctype } });
}

// bytes cut into pieces of n bytes (a cut inside a UTF-8 character included)
const bytesBy = (s, n) => { const b = enc.encode(s), out = []; for (let i = 0; i < b.length; i += n) out.push(b.slice(i, i + n)); return out; };

const FULL = sse(
  delta({ role: 'assistant', content: '' }),
  delta({ reasoning_content: 'Let me ' }),
  delta({ reasoning_content: 'look.' }),
  delta({ content: 'Héllo 日本 ' }),
  delta({ content: '👋 there.' }),
  delta({ tool_calls: [{ index: 0, id: 'call_a', type: 'function', function: { name: 'read_file', arguments: '{"pa' } }] }),
  delta({ tool_calls: [{ index: 1, id: 'call_b', type: 'function', function: { name: 'list_files', arguments: '' } }] }),
  delta({ tool_calls: [{ index: 0, function: { arguments: 'th":"a.go"' } }] }),
  delta({ tool_calls: [{ index: 1, function: { arguments: '{}' } }] }),
  delta({ tool_calls: [{ index: 0, function: { arguments: '}' } }] }),
  delta({}, 'tool_calls'),
  { id: 'x', object: 'chat.completion.chunk', choices: [], usage: { prompt_tokens: 100, completion_tokens: 20, total_tokens: 120 } },
  '[DONE]',
);

function check(ans) {
  assert.equal(ans.text, 'Héllo 日本 👋 there.');
  assert.equal(ans.reasoning, 'Let me look.');
  assert.equal(ans.reasoningField, 'reasoning_content');
  assert.deepEqual(ans.toolCalls, [{ id: 'call_a', name: 'read_file', args: '{"path":"a.go"}' }, { id: 'call_b', name: 'list_files', args: '{}' }]);
  assert.equal(ans.finish, 'tool_calls');
  assert.deepEqual(ans.usage, { prompt_tokens: 100, completion_tokens: 20, total_tokens: 120 });
  assert.equal(ans.done, true);
  assert.equal(ans.model, 'fake-chat');
}

test('a whole answer read in one piece: text, reasoning, two calls built from pieces, usage, finish', async () => {
  const events = [];
  const ans = await readChat(streamed([FULL]), { onEvent: (e) => events.push(e) });
  check(ans);
  assert.deepEqual(events.filter((e) => e.type === 'call'), [{ type: 'call', index: 0, id: 'call_a', name: 'read_file' }, { type: 'call', index: 1, id: 'call_b', name: 'list_files' }]);
  assert.equal(events.filter((e) => e.type === 'text').map((e) => e.delta).join(''), 'Héllo 日本 👋 there.');
  assert.equal(events.filter((e) => e.type === 'thinking').map((e) => e.delta).join(''), 'Let me look.');
});

test('the same bytes cut anywhere — mid-line, mid-character — read the same', async () => {
  for (const n of [1, 2, 3, 5, 7, 13, 64]) check(await readChat(streamed(bytesBy(FULL, n))));
});

test('CRLF and CR line ends, a CRLF cut between reads, comments, data without its space', async () => {
  const text = FULL.replace(/\n/g, '\r\n');
  for (const n of [1, 3, 11]) check(await readChat(streamed(bytesBy(text, n))));
  const crOnly = FULL.replace(/\n/g, '\r');
  check(await readChat(streamed(bytesBy(crOnly, 4))));
  const noisy = ': keep-alive\n\n' + FULL.replace(/data: /g, 'data:').replace(/\n\n/g, '\n\n: ping\n\n');
  check(await readChat(streamed(bytesBy(noisy, 9))));
});

test('SSEParser: multi-line data joins with a newline; an event name; the last event without its blank line', () => {
  const p = new SSEParser();
  const a = p.feed('event: error\ndata: {"a":\ndata: 1}\n\ndata: x');
  assert.deepEqual(a, [{ event: 'error', data: '{"a":\n1}' }]);
  assert.deepEqual(p.end(), [{ event: 'message', data: 'x' }]);
  const q = new SSEParser();
  assert.deepEqual(q.feed('data: a\r'), []); // a lone CR at the end waits: it may be CRLF
  assert.deepEqual(q.feed('\n\r\n'), [{ event: 'message', data: 'a' }]);
});

test('an empty choices chunk, a chunk of another choice, a non-JSON data line are passed over', async () => {
  const s = sse({ choices: [] }, { choices: [{ index: 1, delta: { content: 'other' } }] }) + 'data: ping\n\n' + sse(delta({ content: 'ok' }, 'stop'), '[DONE]');
  const ans = await readChat(streamed([s]));
  assert.equal(ans.text, 'ok');
  assert.equal(ans.finish, 'stop');
});

test('tool calls without an index: a new id starts a new call; the name repeated in every piece is kept once', async () => {
  const s = sse(
    delta({ tool_calls: [{ id: 'c1', function: { name: 'read_file', arguments: '{"path":' } }] }),
    delta({ tool_calls: [{ function: { name: 'read_file', arguments: '"x"}' } }] }),
    delta({ tool_calls: [{ id: 'c2', function: { name: 'list_', arguments: '' } }] }),
    delta({ tool_calls: [{ function: { name: 'files', arguments: '{}' } }] }),
    delta({}, 'tool_calls'), '[DONE]');
  const ans = await readChat(streamed([s]));
  assert.deepEqual(ans.toolCalls, [{ id: 'c1', name: 'read_file', args: '{"path":"x"}' }, { id: 'c2', name: 'list_files', args: '{}' }]);
});

test('an answer that is not streamed (application/json) is read whole', async () => {
  const body = { choices: [{ index: 0, message: { role: 'assistant', content: 'whole', tool_calls: [{ id: 'a', type: 'function', function: { name: 'read_file', arguments: '{"path":"a"}' } }, { id: 'b', type: 'function', function: { name: 'list_files', arguments: '{}' } }] }, finish_reason: 'tool_calls' }], usage: { prompt_tokens: 5, completion_tokens: 1, total_tokens: 6 } };
  const ans = await readChat(new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } }));
  assert.equal(ans.text, 'whole');
  assert.equal(ans.toolCalls.length, 2);
  assert.equal(ans.finish, 'tool_calls');
});

test("an upstream's error during the stream: an LLMError with its code, and the answer so far", async () => {
  const s = sse(delta({ content: 'part' }), { error: { message: 'overloaded', type: 'server_error', code: 'overloaded_error' } });
  await assert.rejects(readChat(streamed([s])), (e) => e instanceof LLMError && e.code === 'overloaded_error' && e.phase === 'during' && e.partial.text === 'part' && e.detail === 'overloaded');
  const named = 'event: error\ndata: {"message":"bad thing"}\n\n';
  await assert.rejects(readChat(streamed([named])), (e) => e.detail === 'bad thing' && e.phase === 'during');
});

test('a stream that ends before the answer did, or breaks, is assist_dropped — with what came', async () => {
  const s = sse(delta({ content: 'half an ' }));
  await assert.rejects(readChat(streamed([s])), (e) => e.code === 'assist_dropped' && e.partial.text === 'half an ');
  await assert.rejects(readChat(streamed([s], { fail: new Error('socket hang up') })), (e) => e.code === 'assist_dropped' && /socket hang up/.test(e.detail));
  // finish_reason without [DONE]: complete
  const ok = await readChat(streamed([sse(delta({ content: 'x' }, 'stop'))]));
  assert.equal(ok.text, 'x');
});

test('a stop: the read ends at once with assist_stopped and the text so far', async () => {
  const ac = new AbortController();
  const p = readChat(streamed([sse(delta({ content: 'first ' }))], { hang: true }), { signal: ac.signal, onEvent: (e) => { if (e.type === 'text') setTimeout(() => ac.abort(), 5); } });
  await assert.rejects(p, (e) => e.code === 'assist_stopped' && e.partial.text === 'first ');
});

test("errorOf: the connector's JSON error (code, type, Retry-After, a quota's fields), xbind's own shape, a bare text", async () => {
  const q = await errorOf(new Response(JSON.stringify({ error: { message: 'quota', type: 'insufficient_quota', code: 'xbin_llm_quota_exceeded', quota: 'user.tokensPerDay', resets: '2026-12-07T00:00:00Z', limit: 1000, used: 1200 } }), { status: 429, headers: { 'Retry-After': '30' } }));
  assert.equal(q.code, 'xbin_llm_quota_exceeded');
  assert.equal(q.status, 429);
  assert.equal(q.retryAfter, 30);
  assert.deepEqual(q.quota, { quota: 'user.tokensPerDay', resets: '2026-12-07T00:00:00Z', limit: 1000, used: 1200 });
  const own = await errorOf(new Response(JSON.stringify({ error: 'nope', docs: '/docs' }), { status: 403 }));
  assert.equal(own.detail, 'nope');
  assert.equal(own.code, 'assist_http_403');
  const bare = await errorOf(new Response('Bad Gateway', { status: 502 }));
  assert.equal(bare.code, 'assist_http_502');
  assert.equal(bare.detail, 'Bad Gateway');
});

test('connector: every call names the tile and goes with the cookie; the stream is asked with its usage', async () => {
  const seen = [];
  const fake = async (url, init) => {
    seen.push({ url, init });
    if (url.endsWith('/chat/completions')) return streamed([sse(delta({ content: 'hi' }, 'stop'), '[DONE]')]);
    if (url.endsWith('/v1/models')) return new Response(JSON.stringify({ object: 'list', data: [{ id: 'up/m' }] }), { headers: { 'Content-Type': 'application/json' } });
    return new Response(JSON.stringify({ error: { message: 'People may not call the connector', code: 'xbin_llm_people_off' } }), { status: 403 });
  };
  const c = connector({ tile: 'apps/x', fetch: fake });
  const ans = await c.chat({ model: 'up/m', messages: [{ role: 'user', content: 'hi' }] });
  assert.equal(ans.text, 'hi');
  const chat = seen[0];
  assert.equal(chat.url, '/api/xbin/llm/v1/chat/completions');
  assert.equal(chat.init.method, 'POST');
  assert.equal(chat.init.credentials, 'same-origin');
  assert.equal(chat.init.headers[TILE_HEADER], 'apps/x');
  assert.equal(TILE_HEADER, 'X-XBin-LLM-Tile');
  const body = JSON.parse(chat.init.body);
  assert.equal(body.stream, true);
  assert.equal(body.stream_options.include_usage, true);
  assert.ok(!('Authorization' in chat.init.headers), 'no key in the browser');
  const m = await c.models();
  assert.ok(m.ok && m.data.data[0].id === 'up/m');
  assert.equal(seen[1].init.headers[TILE_HEADER], 'apps/x');
  const st = await c.status();
  assert.equal(st.ok, false);
  assert.equal(st.error.code, 'xbin_llm_people_off');
  // a refusal before the stream
  const refuse = connector({ tile: 'apps/x', fetch: async () => new Response(JSON.stringify({ error: { message: 'busy', code: 'xbin_llm_busy' } }), { status: 429, headers: { 'Retry-After': '1' } }) });
  await assert.rejects(refuse.chat({ messages: [] }), (e) => e.code === 'xbin_llm_busy' && e.phase === 'before' && e.retryAfter === 1);
  // a tile path no header can carry is left out rather than throwing
  const odd = [];
  await connector({ tile: 'apps/ünï', fetch: async (u, i) => { odd.push(i); return streamed([sse(delta({ content: 'k' }, 'stop'))]); } }).chat({ messages: [] });
  assert.ok(!(TILE_HEADER in odd[0].headers));
});

test('modelChoices: the workspace default first and preselected, a saved pick kept while listed, a window through an alias', () => {
  const list = [{ id: 'think/fake-chat', context_length: 128000 }, { id: 'think/gpt-5-fake' }, { id: 'xbin/default', owned_by: 'alias', alias_of: 'think/fake-chat' }, { id: 'fast', owned_by: 'alias', alias_of: 'think/gpt-5-fake' }];
  const c = modelChoices(list);
  assert.equal(c.value, 'xbin/default');
  assert.equal(c.options[0].value, 'xbin/default');
  assert.equal(c.options[0].name, 'Default (think/fake-chat)');
  assert.equal(c.windowOf('xbin/default'), 128000);
  assert.equal(c.windowOf('think/gpt-5-fake'), 0);
  assert.equal(modelChoices(list, 'think/gpt-5-fake').value, 'think/gpt-5-fake');
  assert.equal(modelChoices(list, 'gone/model').value, 'xbin/default');
  assert.equal(modelChoices([{ id: 'a/b' }]).value, 'a/b', 'no default: the first model');
  assert.equal(modelChoices([]).value, '');
});

test('refusal: plain words for every code the connector answers, and what an admin changes', () => {
  const words = (code, o = {}) => refusal(new LLMError(code, 'detail', o));
  for (const code of ['xbin_llm_people_off', 'xbin_llm_disabled', 'xbin_llm_not_configured', 'xbin_llm_busy', 'xbin_llm_quota_exceeded', 'xbin_llm_upstream_auth', 'xbin_vault_sealed', 'xbin_llm_upstream_key', 'xbin_llm_no_default']) {
    const w = words(code, { status: 403 });
    assert.ok(w.text && w.admin && w.link === '/xbin/llm', `${code}: ${JSON.stringify(w)}`);
    assert.ok(!/\bxbin_llm/.test(w.text + w.admin), 'no codes in the words');
  }
  assert.match(words('xbin_llm_people_off').admin, /coding agents/);
  // the connector's own words say why a tile didn't admit the call (D287): said plainly
  const tile = (why) => refusal(new LLMError('xbin_llm_people_off', `calling this workspace's LLM connector directly is for workspace admins (its people switch is "admins"): an admin opens it to everyone, or you use a tile bound to it — and not as a call for a tile: ${why}`, { status: 403 }));
  const noTerm = tile('calls for apps/x need terminal level on it, as an agent session there does');
  assert.equal(noTerm.text, 'The assistant needs terminal access to this tile, and you don’t have it.');
  assert.match(noTerm.admin, /give you terminal access to the tile, or let everyone use the model on the LLM page/);
  assert.match(tile("this workspace doesn't offer its LLM connector to coding agents (a workspace admin turns it on: bx llm sessions agents=on)").text, /off for coding agents, and so for the assistant/);
  assert.match(words('xbin_llm_busy').text, /Wait/);
  assert.equal(words('xbin_llm_busy').retry, true);
  const q = refusal(new LLMError('xbin_llm_quota_exceeded', 'x', { status: 429, quota: { quota: 'user.tokensPerDay', resets: '2026-12-07T00:00:00Z' } }));
  assert.match(q.text, /your tokens per day\. It resets /);
  assert.match(refusal(new LLMError('xbin_llm_quota_exceeded', 'x', { quota: { quota: 'workspace.costPerMonth' } })).text, /the workspace’s spending per month/);
  assert.equal(words('model_not_found').pick, true);
  assert.equal(words('assist_dropped').retry, true);
  assert.equal(words('assist_stopped').text, 'Stopped.');
  assert.match(refusal(new LLMError('assist_http_502', 'upstream said no', { status: 502 })).text, /upstream said no/);
});

test('toolsRefused: an upstream that refuses tools before the stream — never a connector refusal, never mid-stream', () => {
  const ollama = new LLMError('assist_http_400', 'registry.ollama.ai/library/gemma2:latest does not support tools', { status: 400 });
  assert.equal(toolsRefused(ollama), true);
  assert.match(refusal(ollama).text, /can’t use tools/);
  assert.equal(refusal(ollama).pick, true);
  assert.equal(toolsRefused(new LLMError('invalid_request_error', '"auto" tool choice requires --enable-auto-tool-choice and --tool-call-parser to be set', { status: 400 })), true);
  assert.equal(toolsRefused(new LLMError('xbin_llm_body', 'tools is not supported', { status: 400 })), false);
  assert.equal(toolsRefused(new LLMError('x', 'does not support tools', { status: 400, phase: 'during' })), false);
  assert.equal(toolsRefused(new LLMError('x', 'context length exceeded', { status: 400 })), false);
});

test('ChatAnswer.apply on a chunk that is no object, or a choice without a delta', () => {
  const a = new ChatAnswer();
  assert.deepEqual(a.apply(null), []);
  assert.deepEqual(a.apply({ choices: [{ index: 0 }] }), []);
  assert.equal(a.text, '');
});
