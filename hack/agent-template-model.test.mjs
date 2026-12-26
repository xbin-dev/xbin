// hack/agent-template-model.test.mjs — the agent template's shared model
// (builtin-templates/agent/model/) runs with no DOM and no lit: the web view
// (agent.js) and a native view both drive it. This loads it in node against a
// scripted backend (the kit's api() over a fake fetch, the live stream over a
// fake SSE body) and walks what a view does: start, open a conversation,
// stream, send, stop, go home, follow addresses, join, ask with attachments.
// Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';
import { readFileSync, readdirSync } from 'node:fs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url);
const MODEL = new URL('model/', TPL);
// The model imports the frontend kit by its served URL; here it is the file.
installHooks(); // /vendor/<name> as xbind serves it: the kit the template's modules import (web/<name>)

// --- a scripted backend ---------------------------------------------------------

const calls = [];
const streams = new Set();
let seq = 100;
const json = (v, status = 200) => new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } });
const push = (ev) => {
  ev.seq = ev.seq || ++seq;
  ev.ts = ev.ts || Date.now();
  const line = `id: g.${ev.seq}\ndata: ${JSON.stringify(ev)}\n\n`;
  for (const c of streams) { try { c.enqueue(new TextEncoder().encode(line)); } catch { streams.delete(c); } }
};
const view = (id, extra = {}) => ({ cursor: 'g.' + seq, run: { id, title: 'run ' + id, status: 'idle', rootId: id, pendingState: {} },
  messages: [], steps: [], links: [], queued: [], drafts: [], chain: [], files: [], memory: {}, config: {}, messageFiles: {}, ...extra });
const state = { uploadFails: false, draftGone: false };
const run8 = { messages: [{ id: 81, seq: 1, created: 1, role: 'user', content: 'restart me', runId: 8 }], gate: null };
// run 6: 40 messages — a user turn, then an answer with a call and its result, per three seqs — and a step at seq 16's time
const long6 = { status: 'idle', messages: [], steps: [{ id: 1, kind: 'note', detail: '{"text":"a note"}', created: 1016 }] };
for (let s = 1; s <= 40; s++) {
  const k = s % 3;
  long6.messages.push({ id: s, seq: s, created: 1000 + s, role: k === 1 ? 'user' : k === 2 ? 'assistant' : 'tool', content: 'm' + s,
    ...(k === 2 ? { toolCalls: [{ id: 'c' + s, type: 'function', function: { name: 'note', arguments: '{"text":"x"}' } }] } : {}),
    ...(k === 0 ? { toolCallId: 'c' + (s - 1), name: 'note' } : {}) });
}
// run 7: a conversation of 16 messages (a user turn, an answer that calls a tool, its result, an answer — per four seqs),
// the first `run7.cut` of them compacted, one compaction step with its summary — paged as view_page.go pages one,
// with &compacted=1 the compacted ones too (D322)
const run7 = { cut: 8, messages: [], steps: [], summaries: [] };
for (let s = 1; s <= 16; s++) {
  const k = s % 4;
  run7.messages.push({ id: 700 + s, seq: s, created: 2000 + s, runId: 7, role: k === 1 ? 'user' : k === 3 ? 'tool' : 'assistant', content: 'r' + s,
    ...(k === 2 ? { toolCalls: [{ id: 'k' + s, type: 'function', function: { name: 'note', arguments: '{"text":"x"}' } }] } : {}),
    ...(k === 3 ? { toolCallId: 'k' + (s - 1), name: 'note' } : {}), ...(k === 0 ? { reasoning: 'hm', reasoningMs: 1000 } : {}) });
}
const compact7 = (n, stepId, at) => {
  run7.cut = n;
  run7.messages = run7.messages.map((m) => (m.seq <= n ? { ...m, compacted: true } : m));
  run7.steps.push({ id: stepId, runId: 7, kind: 'compaction', detail: JSON.stringify({ messages: n, reason: 'idle', idleMs: 7 * 3600e3 }), created: at });
  run7.summaries.push({ step: stepId, id: stepId, uptoSeq: n, messages: n, at, text: `SUMMARY of ${n}` });
};
compact7(8, 71, 2008);
const page7 = (limit, before, keep) => {
  const all = run7.messages.filter((x) => keep || !x.compacted);
  const older = all.filter((x) => x.seq < before);
  let i = Math.max(0, older.length - limit);
  while (i > 0 && older[i].role === 'tool') i--;
  const page = older.slice(i);
  const hasOlder = older.length > page.length;
  const lo = hasOlder && page.length ? page[0].created : -Infinity;
  const next = all.find((x) => x.seq >= before);
  const hi = next ? next.created : Infinity;
  const steps = run7.steps.filter((st) => st.created >= lo && st.created < hi);
  return view(7, { messages: page, hasOlder, ...(hasOlder ? { nextBefore: page[0].seq } : {}), compacted: run7.messages.filter((x) => x.compacted).length, linkCount: 0, steps,
    ...(keep ? { summaries: run7.summaries.filter((x) => steps.some((st) => st.id === x.step)) } : {}) });
};
let haltSays = () => ({ on: false }); // GET /halt (the halt tests change it)
const routes = [
  ['GET', /\/runs\/7\/view\?limit=(\d+)(?:&before=(\d+)&part=transcript)?(&compacted=1)?$/, (m) => json(page7(+m[1], m[2] ? +m[2] : Infinity, !!m[3]))],
  // no class picked yet: the lane picked before classes (D116) says which
  ['GET', /\/api\/xbin\/prefs\/toolset$/, () => json('web')],
  ['GET', /\/api\/xbin\/prefs\/class$/, () => json({}, 404)],
  ['GET', /\/classes$/, () => json({ default: 'internal', classes: [
    { id: 'internal', name: 'Internal', icon: '🔒', toolsets: ['internal'], lane: 'private' },
    { id: 'web', name: 'Web', icon: '🌐', toolsets: ['web'], lane: 'web', egress: true },
    { id: 'coding', name: 'Coding', icon: '▣', toolsets: ['sandbox', 'web'], lane: 'web', egress: true }] })],
  ['GET', /\/me$/, () => json({ kind: 'user', user: 'alice', manager: true, epochMs: 0 })],
  ['GET', /\/halt$/, () => json(haltSays())],
  ['GET', /\/needs$/, () => json({ items: [{ reason: 'question', run: { id: 2, title: 'q' } }] })],
  ['GET', /\/automations\?summary=1$/, () => json({ count: 1, unread: 2, attention: 1, failing: 0 })],
  ['GET', /\/automations$/, () => json({ items: [{ kind: 'schedule', id: 3, name: 'digest', access: 'owner', enabled: true, config: { cron: '0 9 * * *', goal: 'g' } }] })],
  ['GET', /\/automations\/schedule\/3\/runs/, () => json({ items: [{ id: 20, title: 'a digest' }], next: '' })],
  ['POST', /\/automations\/schedule\/3\/read$/, () => json({ ok: 'true' })],
  ['GET', /\/triggers\/unmatched$/, () => json({ items: [] })],
  ['GET', /\/conversations\?/, () => json({ pinned: [], next: '', items: [
    { id: 1, title: 'plan', status: 'idle', access: 'owner', mine: true, activityMs: 2000, readMs: 1000 },
    { id: 2, title: 'q', status: 'waiting_input', access: 'owner', mine: true, activityMs: 1000, readMs: 1000 }] })],
  // run 5 in pages of two (the native view's paged reads, API.md "Paging the view")
  ['GET', /\/runs\/5\/view\?limit=2(?:&before=(\d+)&part=transcript)?$/, (m) => {
    const all = [1, 2, 3, 4, 5, 6].map((i) => ({ id: i, seq: i, role: i % 2 ? 'user' : 'assistant', content: 'm' + i, created: 100 + i }));
    const before = m[1] ? +m[1] : 99;
    const older = all.filter((x) => x.seq < before);
    const page = older.slice(-2);
    const hasOlder = older.length > 2;
    return json(view(5, { messages: page, hasOlder, ...(hasOlder ? { nextBefore: page[0].seq } : {}), compacted: 0, linkCount: 0,
      steps: before === 99 ? [{ id: 1, kind: 'note', detail: '{"text":"n"}', created: 106 }] : [] }));
  }],
  // run 6: a long conversation paged as the backend does (view_page.go): the
  // newest `limit` messages below `before`, the steps of the page's span
  ['GET', /\/runs\/6\/view\?limit=(\d+)(?:&before=(\d+)&part=transcript)?$/, (m) => {
    const limit = +m[1], before = m[2] ? +m[2] : Infinity;
    const all = long6.messages.filter((x) => !x.compacted);
    const older = all.filter((x) => x.seq < before);
    let i = Math.max(0, older.length - limit);
    while (i > 0 && older[i].role === 'tool') i--; // a page reaches back to the call a result answers
    const page = older.slice(i);
    const hasOlder = older.length > page.length;
    const lo = hasOlder && page.length ? page[0].created : -Infinity;
    const next = all.find((x) => x.seq >= before);
    const hi = next ? next.created : Infinity;
    return json(view(6, { messages: page, hasOlder, ...(hasOlder ? { nextBefore: page[0].seq } : {}), compacted: 0, linkCount: 0,
      steps: long6.steps.filter((s) => s.created >= lo && s.created < hi), run: { id: 6, title: 'long', status: long6.status, rootId: 6, pendingState: {} } }));
  }],
  // run 8: its view is what it held when the read came in, answered once run8.gate lets it (a read still on its way)
  ['GET', /\/runs\/8\/view/, async () => {
    const snap = view(8, { messages: run8.messages.map((m) => ({ ...m })), hasOlder: false });
    await run8.gate;
    return json(snap);
  }],
  ['GET', /\/runs\/1\/view$/, () => json(view(1, { access: 'owner', queued: [{ id: 7, text: 'queued one' }] }))],
  ['GET', /\/runs\/2\/view$/, () => json(view(2, { run: { id: 2, title: 'q', status: 'waiting_input', rootId: 2, pendingState: { kind: 'question' }, result: 'which?' } }))],
  ['GET', /\/runs\/(\d+)\/view$/, (m) => json(view(+m[1]))],
  ['POST', /\/runs\/(\d+)\/read$/, () => json({ readMs: Date.now() })],
  ['POST', /\/runs\/(\d+)\/message$/, () => json({ ok: 'true', inboxId: 1, queued: false })],
  ['POST', /\/runs\/(\d+)\/interrupt$/, () => json({ ok: 'true', returned: [{ text: 'first' }, { text: '' }, { text: 'second' }] })],
  ['PUT', /\/runs\/(\d+)\/upload\?name=(.*)$/, (m) => (state.uploadFails ? json({ error: 'disk full' }, 507) : json({ path: decodeURIComponent(m[2]) }))],
  ['DELETE', /\/runs\/(\d+)$/, () => json({ ok: 'true' })],
  ['POST', /\/ask$/, () => (state.draftGone ? json({ error: 'those attachments are gone (the draft was sent or expired) — remove them and attach them again' }, 409)
    : json({ id: 9, title: 'new one', status: 'running', rootId: 9 }))],
  ['POST', /\/join$/, () => json({ runId: 2 })],
  ['GET', /\/stream\b/, (m, o) => new Response(new ReadableStream({
    start(c) {
      streams.add(c);
      c.enqueue(new TextEncoder().encode(`data: ${JSON.stringify({ type: 'hello', data: { cursor: 'g.' + seq } })}\n\n`));
      o.signal?.addEventListener('abort', () => { streams.delete(c); try { c.close(); } catch { /* closed */ } });
    },
  }), { headers: { 'Content-Type': 'text/event-stream' } })],
];
async function fake(url, opt = {}) {
  const method = opt.method || 'GET';
  calls.push({ method, url: String(url), body: typeof opt.body === 'string' ? opt.body : undefined });
  for (const [meth, re, fn] of routes) {
    const m = meth === method && String(url).match(re);
    if (m) return fn(m, opt);
  }
  return json({});
}
// What a tile frame gives the model: the xbin client (no document, no window
// beyond the global the kit reads), and fetch.
globalThis.fetch = fake;
globalThis.window = globalThis;
const notes = [];
globalThis.xbin = { self: 'apps/agent', fetch: fake, notify: (kind, text) => notes.push(text) };

const { createApp } = await import(new URL('app.js', MODEL).href);
const rules = await import(new URL('rules.js', MODEL).href);
const { HOME } = await import(new URL('home.js', MODEL).href);

const until = async (cond, ms = 3000) => {
  const t0 = Date.now();
  while (!cond()) {
    if (Date.now() - t0 > ms) throw new Error('timed out waiting for ' + cond);
    await new Promise((r) => setTimeout(r, 5));
  }
};
const called = (method, tail) => calls.filter((c) => c.method === method && c.url.split('?')[0].endsWith(tail));

// --- the model, no DOM ----------------------------------------------------------------

test('model modules import no lit and touch no DOM', () => {
  for (const f of readdirSync(MODEL).filter((n) => n.endsWith('.js'))) {
    const src = readFileSync(new URL(f, MODEL), 'utf8')
      .replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:'"`\\])\/\/.*$/gm, '$1'); // code, not comments
    assert.doesNotMatch(src, /lit-all|from '\.\.\//, `${f}: the model imports only itself and the kit`);
    assert.doesNotMatch(src, /\b(document|window|history|location)\.|\b(alert|confirm|prompt)\(|localStorage|sessionStorage|innerHTML|querySelector|customElements/,
      `${f}: no DOM in the model`);
  }
});

test('the old module paths re-export the model', async () => {
  const pairs = [['chat-fold.js', 'fold.js'], ['tool-heads.js', 'tool-heads.js'], ['conv-groups.js', 'conv-groups.js'],
    ['stream.js', 'stream.js'], ['conv-list.js', 'conv-list.js']];
  for (const [old, now] of pairs) {
    const a = await import(new URL(old, TPL).href);
    const b = await import(new URL(now, MODEL).href);
    assert.deepEqual(Object.keys(a).sort(), Object.keys(b).sort(), `${old} re-exports all of model/${now}`);
    for (const k of Object.keys(b)) assert.equal(a[k], b[k], `${old}: ${k}`);
  }
});

test('the app: start, a conversation, the stream, send, stop, home, addresses', async () => {
  const routed = [];
  const seen = [];
  const app = createApp({ route: (h) => routed.push(h) });
  const heard = new Set();
  const off = app.on('*', (type) => heard.add(type));
  for (const t of ['me', 'list', 'needs', 'halt', 'toolset', 'autos', 'select', 'selected', 'home', 'page', 'sending', 'change', 'error']) {
    app.on(t, (x) => seen.push(x === undefined ? t : `${t}:${x instanceof Error ? x.message : x}`));
  }
  assert.equal(app.base, '/api/apps/agent');
  assert.equal(typeof off, 'function');

  app.start();
  await until(() => app.convs.items.length === 2 && seen.includes('me') && seen.includes('needs') && seen.includes('toolset'));
  assert.ok(['me', 'needs', 'toolset', 'list'].every((t) => heard.has(t)), `'*' hears every event with its type (${[...heard]})`);
  assert.equal(app.classId, 'web', 'with no class picked, the lane picked before classes names the class');
  assert.equal(app.toolset, 'web', '…and the lane follows it');
  assert.equal(app.me.user, 'alice');
  assert.equal(app.needs.length, 1);
  assert.equal(app.autos.summary.unread, 2);
  assert.deepEqual(calls.slice(0, 2).map((c) => c.url).sort(), ['/api/apps/agent/classes', '/api/xbin/prefs/class'],
    'the classes and your pick are read first, as the lane always was');
  assert.ok(calls.some((c) => c.url.endsWith('/api/xbin/prefs/toolset')), 'no pick yet: the old lane is read');
  await until(() => streams.size === 1);

  // a conversation
  await app.select(1);
  assert.equal(app.sel, 1);
  assert.deepEqual(routed.slice(-1), ['c=1']);
  assert.ok(seen.includes('select:1') && seen.includes('selected:1'));
  assert.equal(called('POST', '/runs/1/read').length, 1, 'an unread conversation you open is read');
  const v = app.session.current();
  assert.equal(app.root, 1);
  assert.deepEqual(app.session.queued().map((q) => q.text), ['queued one']);
  assert.equal(rules.composer(v, HOME).placeholder, 'Follow up…');
  assert.equal(rules.topBar(v).share.label, 'private');

  // the stream: a draft streams into the blocks, a status change reaches the list
  await until(() => streams.size === 1);
  push({ type: 'thinking', run: 1, root: 1, data: { text: 'hmm' } });
  push({ type: 'text', run: 1, root: 1, data: { text: 'Hello' } });
  push({ type: 'run', run: 1, root: 1, data: { status: 'running' } });
  await until(() => app.session.shown().blocks.some((b) => b.k === 'draft' && b.text === 'Hello'));
  const shown = app.session.shown();
  assert.deepEqual(shown.blocks.map((b) => b.k), ['think', 'draft']);
  assert.equal(shown.activity, 'Writing…');
  assert.equal(app.convs.find(1).status, 'running');
  // a user message that arrives live carries its attachments linked: its chips aren't drawn as deleted
  push({ type: 'message', run: 1, root: 1, data: { id: 901, seq: 901, role: 'user', created: 1,
    content: 'see this\n\n[attached: a.pdf (application/pdf, 1.0 KB) — doc_read reads it]' } });
  await until(() => app.session.current().messages.some((m) => m.id === 901));
  assert.equal(app.session.fileState(901, { path: 'a.pdf', mime: 'application/pdf' }).linked, true, 'a live message\'s attachment is linked');
  await until(() => seen.includes('change'));
  const busy = app.session.current();
  assert.equal(rules.composer(busy, HOME).placeholder, 'Steer it…');
  assert.equal(rules.composer(busy, HOME).stop, true);

  // send (queued while it works), stop gives the queue back
  await app.send('  steer this  ', () => seen.push('cleared'));
  const msg = called('POST', '/runs/1/message').pop();
  assert.equal(JSON.parse(msg.body).text, 'steer this');
  assert.ok(seen.includes('cleared'));
  assert.equal(seen.filter((s) => s === 'sending').length, 2, 'sending starts and settles');
  assert.equal(await app.stop(), 'first\n\nsecond');

  // home
  app.home();
  assert.equal(app.sel, null);
  assert.equal(routed.at(-1), '');
  assert.ok(seen.includes('home'));

  // addresses: the Automations page, one automation; a join link
  await app.follow('#auto=schedule:3');
  assert.equal(app.page, 'automations');
  assert.deepEqual(app.autos.open, { kind: 'schedule', id: 3 });
  assert.equal(app.autos.runs.length, 1);
  assert.equal(routed.at(-1), 'auto=schedule:3');
  assert.ok(seen.includes('page'));
  // the Automations page is drawn before its list is read: a form opened meanwhile is still there when the read lands
  const opening = app.openAutomations();
  assert.equal(app.page, 'automations');
  assert.equal(app.autos.open, null, 'the list, at once');
  app.autos.newSchedule(false);
  await opening;
  assert.ok(app.autos.form && app.autos.form.name === '', 'the form a person opened while the list was read stays open');
  app.autos.closeForm();
  await app.follow('#join=TOKEN_1');
  await until(() => app.session.current()?.run.id === 2);
  assert.equal(JSON.parse(called('POST', '/join').pop().body).token, 'TOKEN_1');
  assert.equal(rules.composer(app.session.current(), HOME).placeholder, 'Answer the question…');
  await app.follow('#c=1');
  assert.equal(app.sel, 1);

  // a revoked conversation you look at sends you home, and says so
  push({ type: 'revoked', run: 1, root: 1, data: { id: 1 } });
  await until(() => app.sel === null);
  assert.deepEqual(notes, ['That conversation is no longer shared with you.']);
  assert.equal(app.convs.find(1), undefined);

  // a new ask with attachments: created held, uploaded into, then sent
  app.attach.add([new File(['hi'], 'a.txt', { type: 'text/plain' })]);
  const cleared = [];
  await app.send('see attached', () => cleared.push(1));
  const ask = JSON.parse(called('POST', '/ask').pop().body);
  assert.deepEqual(ask, { text: 'see attached', class: 'web', toolset: 'web', hold: true });
  assert.equal(called('PUT', '/runs/9/upload').length, 1);
  assert.deepEqual(JSON.parse(called('POST', '/runs/9/message').pop().body), { text: 'see attached', files: ['a.txt'] });
  assert.equal(app.attach.items.length, 0);
  assert.equal(cleared.length, 1);
  assert.equal(app.sel, 9);

  // …and when the upload fails: the empty run goes, the chips stay, the person hears why
  app.home();
  state.uploadFails = true;
  app.attach.add([new File(['x'], 'b.txt', { type: 'text/plain' })]);
  await app.send('again', () => cleared.push(2));
  assert.equal(called('DELETE', '/runs/9').length, 1, 'the held run is deleted');
  assert.equal(app.attach.items.length, 1);
  assert.equal(app.attach.items[0].state, 'bad');
  assert.ok(seen.includes('error:b.txt: disk full'));
  assert.equal(cleared.length, 1, 'the text stays in the composer');
  state.uploadFails = false;

  app.session.live.close();
});

test('the native view\'s options: drafts as deltas, the open conversation in pages', async () => {
  const app = createApp({ deltas: true, page: 2 });
  const before = streams.size;
  app.start();
  await until(() => streams.size === before + 1);
  assert.ok(calls.filter((c) => c.url.includes('/stream?')).pop().url.includes('deltas=1'), 'the stream asks for deltas');
  await app.select(5);
  assert.ok(called('GET', '/runs/5/view').pop().url.endsWith('/runs/5/view?limit=2'), 'the open conversation is read from its newest page');
  let s = app.session.shown();
  assert.equal(s.hasOlder, true);
  assert.equal(s.olderHidden, false, 'a page counts compacted messages instead of holding them');
  assert.deepEqual(s.blocks.map((b) => b.k + ':' + (b.text || b.kind)), ['user:m5', 'assistant:m6', 'step:note'],
    'a page with older ones holds no opening message: its first user message is shown');
  await app.session.loadOlder();
  assert.ok(called('GET', '/runs/5/view').pop().url.endsWith('?limit=2&before=5&part=transcript'), 'an older page: its transcript alone');
  await app.session.loadOlder();
  s = app.session.shown();
  assert.equal(s.hasOlder, false);
  assert.deepEqual(s.blocks.filter((b) => b.k !== 'step').map((b) => b.text), ['m1', 'm2', 'm3', 'm4', 'm5', 'm6'], 'the pages merge into the whole transcript');
  await app.session.loadOlder(); // nothing older: no request
  assert.equal(called('GET', '/runs/5/view').length, 3);

  // the open conversation folds through a per-block cache: nothing changed, nothing new
  const held = app.session.shown().blocks;
  assert.equal(app.session.shown().blocks, held, 'the same blocks, the same list');
  assert.ok(app.session.folds.get(5).stats.reused > 0);

  // deltas append; one that does not fit what is held reconnects the stream
  await until(() => streams.size === before + 1);
  push({ type: 'thinking', run: 5, root: 5, ts: 1000, data: { text: 'hm' } });
  push({ type: 'thinking.delta', run: 5, root: 5, ts: 1001, data: { delta: 'm…', at: 2 } });
  push({ type: 'text', run: 5, root: 5, ts: 1002, data: { text: 'He' } });
  push({ type: 'text.delta', run: 5, root: 5, ts: 1003, data: { delta: 'llo', at: 2 } });
  await until(() => app.session.shown().blocks.some((b) => b.k === 'draft' && b.text === 'Hello'));
  const think = app.session.shown().blocks.find((b) => b.k === 'think');
  assert.ok(held.every((b) => app.session.shown().blocks.includes(b)), 'a streamed draft leaves every other block the same object');
  assert.equal(think.text, 'hmm…');
  assert.equal(think.live, false, 'text after thinking ends it');
  const streamsAsked = calls.filter((c) => c.url.includes('/stream?')).length;
  push({ type: 'text.delta', run: 5, root: 5, data: { delta: '!', at: 99 } });
  await until(() => calls.filter((c) => c.url.includes('/stream?')).length === streamsAsked + 1);
  const again = calls.filter((c) => c.url.includes('/stream?')).pop().url;
  assert.match(again, /run=5&since=g\.\d+&deltas=1/, 'it reconnects from its cursor');
  assert.equal(app.session.shown().blocks.find((b) => b.k === 'draft').text, 'Hello', 'the misfit is not appended');

  // a tool call's arguments stream as tool.delta, per call index
  await until(() => streams.size === before + 1);
  push({ type: 'tool', run: 5, root: 5, ts: 1004, data: { index: 0, id: 'c1', name: 'file_write', args: '{"path":' } });
  push({ type: 'tool.delta', run: 5, root: 5, ts: 1005, data: { index: 0, delta: '"a.txt"', at: 8 } });
  push({ type: 'tool', run: 5, root: 5, ts: 1006, data: { index: 1, id: 'c2', name: 'shell', args: '' } });
  push({ type: 'tool.delta', run: 5, root: 5, ts: 1007, data: { index: 1, delta: '{"cmd":"ls"}', at: 0 } });
  push({ type: 'tool.delta', run: 5, root: 5, ts: 1008, data: { index: 0, delta: '}', at: 15 } });
  await until(() => app.session.shown().blocks.filter((b) => b.k === 'tool' && b.state === 'writing').map((b) => b.args).join(' ') === '{"path":"a.txt"} {"cmd":"ls"}');
  const tools = app.session.shown().blocks.filter((b) => b.k === 'tool');
  assert.deepEqual(tools.map((b) => [b.name, b.callId]), [['file_write', 'c1'], ['shell', 'c2']], 'the calls keep their id and name');
  const asked = calls.filter((c) => c.url.includes('/stream?')).length;
  push({ type: 'tool.delta', run: 5, root: 5, data: { index: 0, delta: 'x', at: 3 } }); // does not fit
  push({ type: 'tool.delta', run: 5, root: 5, data: { index: 7, delta: 'x', at: 0 } }); // a call it never saw
  await until(() => calls.filter((c) => c.url.includes('/stream?')).length >= asked + 1);
  assert.equal(app.session.shown().blocks.find((b) => b.callId === 'c1').args, '{"path":"a.txt"}', 'the misfit is not appended');
  assert.ok(!app.session.shown().blocks.some((b) => b.id === 'draft-tool-7'), 'nor is a delta for a call it never saw');
  app.session.live.close();
});

test('a window of a long conversation: let go above and below, read back page by page, a reset keeps it', async () => {
  const app = createApp({ deltas: true, page: 6 });
  const before = streams.size;
  app.start();
  await until(() => streams.size === before + 1);
  await app.select(6);
  const s = app.session;
  const seqs = () => s.views.get(6).messages.map((m) => m.seq);
  const range = (a, b) => Array.from({ length: b - a + 1 }, (_, i) => a + i);
  assert.deepEqual(seqs(), range(35, 40), 'the newest page');
  for (let i = 0; i < 3; i++) await s.loadOlder();
  assert.deepEqual(seqs(), range(17, 40), 'three older pages joined, in order');

  // nothing goes while less than a page lies outside the window
  let blocks = s.shown().blocks;
  assert.equal(s.keep(2, blocks.length, false), false);
  // above: the cut falls at a message; its page is what before=<cut> reads again
  const at28 = () => s.shown().blocks.findIndex((b) => b.id === 'm28');
  assert.equal(s.keep(at28(), blocks.length, false), true);
  let v = s.views.get(6);
  assert.deepEqual(seqs(), range(28, 40));
  assert.equal(v.hasOlder, true);
  assert.equal(v.nextBefore, 28);
  assert.equal(s.shown().blocks[0].id, 'm28', 'the window\'s first block is held still');
  await s.loadOlder();
  await s.loadOlder();
  v = s.views.get(6);
  assert.deepEqual(seqs(), range(16, 40), 'read back page by page');
  assert.deepEqual(v.steps.map((x) => x.id), [1], 'a step comes back with its page');

  // below, while the reader is far up: the live tail goes too
  blocks = s.shown().blocks;
  assert.equal(s.keep(0, at28(), false), false, 'not while following the bottom');
  assert.equal(s.keep(0, at28(), true), true);
  assert.deepEqual(seqs(), range(16, 27));
  assert.equal(v.detached, true);
  assert.deepEqual(v.below.map((p) => [p.from, p.n]), [[28, 6], [34, 6], [40, 1]], 'noted as pages, each starting at a message');
  assert.equal(s.shown().hasNewer, true);
  // live, meanwhile: counted, not held — and a draft is not drawn after what is held
  const m41 = { id: 41, seq: 41, created: 1041, role: 'assistant', content: 'm41', runId: 6 };
  long6.messages.push(m41);
  push({ type: 'message', run: 6, root: 6, data: m41 });
  push({ type: 'text', run: 6, root: 6, data: { text: 'writing' } });
  await until(() => s.shown().fresh === 1 && s.drafts.has(6));
  assert.ok(!seqs().includes(41));
  assert.ok(!s.shown().blocks.some((b) => b.k === 'draft'));
  assert.equal(s.shown().activity, '');
  // read back a page at a time; the last one is the live tail again
  assert.equal(await s.loadNewer(), true);
  assert.deepEqual(seqs(), range(16, 33));
  assert.ok(called('GET', '/runs/6/view').pop().url.endsWith('?limit=6&before=34&part=transcript'));
  await s.loadNewer();
  assert.equal(v.detached, true);
  await s.loadNewer();
  assert.deepEqual(seqs(), range(16, 41), 'contiguous again, the message that came meanwhile with it');
  assert.equal(v.detached, false);
  assert.equal(s.shown().fresh, 0);
  assert.ok(s.shown().blocks.some((b) => b.k === 'draft'), 'the draft shows again');
  assert.equal(await s.loadNewer(), false, 'nothing more below');

  // a reset (the stream cannot replay): what is held is read again, the same range
  const held = s.shown().blocks.map((b) => b.id);
  s.reload();
  await until(() => s.views.get(6) !== v);
  assert.deepEqual(seqs(), range(16, 41));
  assert.equal(s.views.get(6).hasOlder, true);
  assert.equal(s.views.get(6).nextBefore, 16);
  assert.deepEqual(s.shown().blocks.filter((b) => b.k !== 'draft').map((b) => b.id), held.filter((id) => !id.startsWith('draft')), 'the same blocks, by key');
  // …and held while scrolled up: the pages below stay let go
  v = s.views.get(6);
  assert.ok(s.keep(0, s.shown().blocks.findIndex((b) => b.id === 'm34'), true));
  s.reload();
  await until(() => s.views.get(6) !== v);
  assert.deepEqual(seqs(), range(16, 33));
  assert.equal(s.views.get(6).detached, true);
  assert.ok(called('GET', '/runs/6/view').slice(-3).some((c) => c.url.endsWith('before=34&part=transcript')), 'read from where the pages let go start');
  // jump to latest: the newest page, followed
  await s.latest();
  assert.deepEqual(seqs(), range(35, 41));
  assert.equal(s.views.get(6).detached, false);
  long6.messages.pop();
  app.session.live.close();
});

// what a search found, far above the newest page: the messages around it are read, what lies between is known by its
// numbers and comes a page at a time, and nothing is lost or drawn as running where a page was cut
test('reach: the place of a message far above what is held, without what lies between', async () => {
  const { Session } = await import(new URL('session.js', MODEL).href);
  const keep = [...long6.messages], steps = [...long6.steps];
  long6.messages.length = 0; long6.steps.length = 0;
  for (let i = 1, q = 0; i <= 60; i++) { // a question, a call and its result, an answer: 240 messages
    const t = 100 + i * 10;
    long6.messages.push({ id: 6000 + ++q, seq: q, role: 'user', content: `q${i}`, created: t },
      { id: 6000 + ++q, seq: q, role: 'assistant', content: '', toolCalls: [{ id: 'c' + i, type: 'function', function: { name: 'bash', arguments: '{}' } }], created: t + 1 },
      { id: 6000 + ++q, seq: q, role: 'tool', toolCallId: 'c' + i, name: 'bash', content: 'ok', created: t + 2 }, { id: 6000 + ++q, seq: q, role: 'assistant', content: `a${i}`, created: t + 3 });
    long6.steps.push({ id: 600 + i, kind: 'note', detail: '{"text":"n"}', created: t + 2 });
  }
  const s = new Session('/api/apps/agent', { change() {} }, { deltas: true, page: 20 });
  await s.start();
  await s.select(6);
  const v = () => s.views.get(6), seqs = () => v().messages.map((m) => m.seq), reads = () => called('GET', '/runs/6/view').length;
  assert.deepEqual([seqs()[0], seqs().at(-1)], [221, 240]);
  // held, or not a place: nothing is read
  let n = reads();
  assert.deepEqual([await s.reach(230), await s.reach(0), reads() - n], [true, false, 0]);
  // 83 with fifteen after it: 98 is a call whose result is 99, so what is held ends before it
  assert.equal(await s.reach(83), true);
  assert.equal(reads() - n, 1);
  assert.deepEqual([seqs()[0], seqs().at(-1), v().detached, v().hasOlder], [66, 97, true, true]);
  assert.ok(!s.blocks(6).some((b) => b.k === 'tool' && !b.result), 'no call without its result');
  assert.ok(v().steps.every((x) => x.created < 100 + 25 * 10 + 1), 'nor a step of what comes after');
  // what is written meanwhile is counted, not held
  const later = { id: 6241, seq: 241, runId: 6, role: 'user', content: 'and?', created: 900 };
  long6.messages.push(later);
  push({ type: 'message', run: 6, root: 6, data: later });
  await until(() => v().fresh === 1);
  assert.equal(seqs().at(-1), 97);
  // down: page after page, each once, in order, and the live end is held again
  while (v().below.length) { const had = seqs().length; assert.equal(await s.loadNewer(), true); assert.ok(seqs().length - had <= 40); assert.ok(!s.blocks(6).some((b) => b.k === 'tool' && !b.result)); }
  assert.deepEqual(seqs(), Array.from({ length: 176 }, (_, i) => i + 66));
  assert.deepEqual([v().detached, v().fresh], [false, 0]);
  await s.loadOlder();
  assert.ok(seqs()[0] < 66);
  // back to the end; and one just above what is held is joined to it, with nothing between
  await s.latest();
  assert.equal(await s.reach(214), true);
  assert.deepEqual([seqs()[0], seqs().at(-1), v().below.length, v().detached], [190, 241, 0, false]);
  s.select(null);
  long6.messages.splice(0, Infinity, ...keep); long6.steps.splice(0, Infinity, ...steps);
});

test('a reset re-reads a view: what the stream brought meanwhile stays, though the read answers older', async () => {
  // the harness's agentTemplate pass on a loaded machine: a swap of the backend mid-call (the stream says reset),
  // the re-issued call's tool call reached the page while its re-read was on its way, and the re-read — read
  // before it — replaced the view: the answer after it showed, the call's card never did
  for (const opts of [{ deltas: true, page: 6 }, {}]) {
    run8.messages.length = 1;
    const app = createApp(opts);
    app.start();
    await app.select(8);
    const v = app.session.views.get(8);
    let open;
    run8.gate = new Promise((r) => { open = r; });
    const reads = called('GET', '/runs/8/view').length;
    push({ type: 'reset' });
    await until(() => called('GET', '/runs/8/view').length > reads);
    const call = { id: 82, seq: 2, created: 2, role: 'assistant', content: '', runId: 8,
      toolCalls: [{ id: 'c82', type: 'function', function: { name: 'note', arguments: '{"summary":"Survive a restart"}' } }] };
    run8.messages.push(call);
    push({ type: 'message', run: 8, root: 8, data: call });
    await until(() => v.messages.some((m) => m.id === 82));
    open();
    await until(() => app.session.views.get(8) !== v);
    run8.gate = null;
    assert.deepEqual(app.session.views.get(8).messages.map((m) => m.id), [81, 82], `the tool call stays (${JSON.stringify(opts)})`);
    app.home();
    app.session.live.close();
  }
});

test('a native app\'s uploads: chips stay where they were picked; at home Send sends the draft', async () => {
  const app = createApp();
  const seen = [];
  app.on('*', (type, e) => seen.push(type === 'error' ? 'error:' + e.message : type));
  const home = app.uploadTarget();
  assert.equal(home.method, 'PUT');
  assert.match(home.path, /^\/api\/apps\/agent\/ask\/upload\?draft=[\w-]{8,64}&name=\{name\}$/, 'at home: into the new ask\'s draft');
  const key = app.draft;
  app.attach.uploaded({ name: 'a.png', size: 3, type: 'image/png', path: 'a.png', at: 'home' });
  await app.select(1);
  assert.deepEqual(app.uploadTarget(), { method: 'PUT', path: '/api/apps/agent/runs/1/upload?name={name}' });
  assert.deepEqual(app.attach.here(app.place), [], 'not in a conversation');
  app.attach.uploaded({ name: 'b.txt', size: 1, type: 'text/plain', path: 'b.txt', at: 1 });
  await app.send('with b');
  const msg = called('POST', '/runs/1/message').pop();
  assert.deepEqual(JSON.parse(msg.body).files, ['b.txt'], 'a conversation sends its own chips only');
  app.home();
  assert.deepEqual(app.attach.here(app.place).map((a) => a.name), ['a.png'], 'home kept its chip');

  state.draftGone = true;
  await app.send('look');
  assert.ok(seen.includes('error:those attachments are gone (the draft was sent or expired) — remove them and attach them again'));
  assert.deepEqual(app.attach.items, [], 'a draft that is gone takes its chips with it');
  assert.notEqual(app.draft, key, 'and the next ask starts a draft of its own');
  state.draftGone = false;

  app.attach.uploaded({ name: 'c.png', size: 3, type: 'image/png', path: 'c.png', at: 'home' });
  const draft = app.draft;
  await app.send('what is this?');
  const ask = called('POST', '/ask').pop();
  // no classes read in this app (it never started): no class — the backend gives the caller's default
  assert.deepEqual(JSON.parse(ask.body), { text: 'what is this?', draft, files: ['c.png'] });
  assert.equal(app.sel, 9, 'the new conversation opens');
  assert.deepEqual(app.attach.items, []);
  assert.notEqual(app.draft, draft);
  app.session.live.close();
});

// D111: a grant is its owner's to allow; the chips show what is in force
// until it expires (read at render time — nothing ticks).
test('rules: a grant asked for, and the grants in force', () => {
  const run = (extra) => ({ id: 4, rootId: 4, owner: 'alice', status: 'waiting_input',
    pendingState: { kind: 'approval', grant: 'threads', toolCalls: [] }, ...extra });
  const alice = { kind: 'user', user: 'alice' };
  assert.equal(rules.grantAsk(run({ pendingState: { kind: 'approval', toolCalls: [] } }), alice), null, 'a plain approval asks no grant');
  const mine = rules.grantAsk(run(), alice);
  assert.equal(mine.lead, 'The agent asks to read your other conversations and automations');
  assert.equal(mine.canAllow, true);
  assert.equal(rules.grantAsk(run(), { kind: 'user', user: 'bob' }).canAllow, false, 'not your threads');
  assert.equal(rules.grantAsk(run(), { kind: 'user', user: 'alice', viewedBy: 'mgr' }).canAllow, false, 'an admin viewing as alice');
  assert.equal(rules.grantAsk(run(), { kind: 'system' }).canAllow, false);
  assert.match(rules.grantAsk(run(), { kind: 'user', user: 'bob' }).note, /Only alice can allow/);

  const now = Date.UTC(2026, 8, 27, 10);
  const v = (access, grants) => ({ access, run: { id: 4, rootId: 4, owner: 'alice', grants }, config: {} });
  const g = [{ cap: 'threads', grantedBy: 'alice', expiresMs: now + 60e3 }, { cap: 'threads', grantedBy: 'alice', expiresMs: now - 1 }];
  const chips = rules.grantChips(v('owner', g), alice, now);
  assert.equal(chips.length, 1, 'expired ones are gone');
  assert.match(chips[0].label, /^reads your threads until \d\d:\d\d$/);
  assert.equal(chips[0].icon, 'unlock', 'the web draws the unlock glyph before it (D184)');
  assert.deepEqual([chips[0].revoke, chips[0].run, chips[0].cap], [true, 4, 'threads']);
  assert.equal(rules.grantChips(v('participant', g), alice, now)[0].revoke, false, 'only the owner revokes');
  assert.deepEqual(rules.grantChips(v('owner', undefined), alice, now), []);
  assert.equal(rules.topBar(v('owner', g), null, alice).grants.length, rules.grantChips(v('owner', g), alice).length);
  // a capability this table doesn't know takes the backend registry's words
  const sent = rules.grantAsk(run({ pendingState: { kind: 'approval', grant: 'widgets', grantAsk: 'turn the widgets', toolCalls: [] } }), alice);
  assert.equal(sent.lead, 'The agent asks to turn the widgets');
  const sc = rules.grantChips(v('owner', [{ cap: 'widgets', ask: 'turn the widgets', chip: 'turns widgets', expiresMs: now + 60e3 }]), alice, now);
  assert.match(sc[0].label, /^turns widgets until/);
  assert.match(sc[0].title, /let the agent turn the widgets in this conversation/);
});

test('rules: who may do what', () => {
  const v = (access, run = {}) => ({ access, run: { id: 4, title: 't', status: 'idle', ...run }, config: {}, memory: { a: 1 }, files: [], links: [] });
  const viewer = rules.topBar(v('viewer', { status: 'error' }));
  assert.equal(viewer.viewOnly, true);
  assert.equal(viewer.retry, false);
  assert.equal(viewer.share.label, 'from the team', 'someone else\'s says whose');
  // who can see it, said plainly: private, the team (read/write), people — the list row counts them
  const mine = (run, row) => rules.topBar(v('owner', run), row).share.label;
  assert.equal(mine({ visibility: 'private' }), 'private');
  assert.equal(mine({ visibility: 'team', teamRole: 'viewer' }), 'team can read');
  assert.equal(mine({ visibility: 'team', teamRole: 'participant' }, { members: 2 }), 'team can write, 2 people');
  assert.equal(mine({ visibility: 'private' }, { members: 1 }), 'shared with 1 person');
  assert.equal(rules.topBar(v('viewer', { owner: 'bob' })).share.label, 'from bob');
  // …and as its control says it (D413): a click's word, never the state, and a tip that says who sees it now
  const says = (x) => [x.action, x.title];
  assert.deepEqual(says(rules.topBar(v('owner', { visibility: 'team', teamRole: 'participant' }), { members: 2 }).share), ['Share', 'Everyone who can open this agent can read and write it. Also shared with 2 people.']);
  assert.deepEqual(says(rules.topBar(v('owner'), { members: 1 }).share), ['Share', 'Shared with 1 person.']);
  assert.deepEqual(says(rules.topBar(v('viewer', { owner: 'bob' })).share), ['People', 'Shared by bob. You can read.']);
  // a shared row's chips
  assert.equal(rules.rowShared({ visibility: 'private', members: 0 }), null);
  assert.deepEqual(rules.rowShared({ access: 'owner', visibility: 'team', teamRole: 'viewer', members: 3 }).chips.map((c) => c.label), ['team can read', '3 people']);
  assert.deepEqual(rules.rowShared({ access: 'viewer', owner: 'bob', visibility: 'private', members: 2 }).chips.map((c) => c.label), ['from bob', '2 people']);
  assert.equal(viewer.del, false);
  const owner = rules.topBar(v('owner', { status: 'error', origin: 'schedule', originId: 3, parentId: 1, rootId: 1 }));
  assert.deepEqual(owner.crumb, { kind: 'schedule', id: 3 });
  assert.equal(owner.retry, true);
  assert.equal(owner.tree, true);
  assert.deepEqual(owner.shareRun, { id: 1, title: 't' });
  assert.equal(owner.memory, 1);
  assert.equal(rules.composer(v('viewer'), HOME).disabled, true);
  assert.equal(rules.composer(null, HOME).placeholder, HOME.placeholder);

  assert.deepEqual(rules.rowMenu({ access: 'owner' }).map((i) => i.label), ['Rename', 'Pin', 'Share…', 'Archive', 'Delete']);
  assert.deepEqual(rules.rowMenu({ access: 'viewer', mine: true, pinnedAt: 1, archivedAt: 1 }).map((i) => i.label), ['Unpin', 'Unarchive', 'Leave']);
  assert.deepEqual(rules.rowMenu({ access: 'participant', mine: false }).map((i) => i.label), ['Pin', 'Archive']);
  assert.equal(rules.rowGlyph({ status: 'waiting_input' }), 'ask');
  assert.equal(rules.rowGlyph({ status: 'sleeping' }), 'spin');
  // the judge's "not finished" (D198): below waiting, failed and working; who may talk to it takes it down
  const unf = { status: 'idle', unfinished: { reason: 'it only made a plan', at: 1 } };
  assert.equal(rules.rowGlyph(unf), 'unfinished');
  assert.equal(rules.rowGlyph({ ...unf, waiting: true }), 'ask');
  assert.equal(rules.rowGlyph({ ...unf, status: 'running' }), 'spin');
  assert.equal(rules.rowGlyph({ status: 'idle', unfinished: null }), '');
  assert.equal(rules.unfinishedWords(unf), 'not finished: it only made a plan');
  assert.deepEqual(rules.rowMenu({ ...unf, access: 'participant' }).map((i) => i.label), ['Pin', 'Archive', 'Mark as finished']);
  assert.deepEqual(rules.rowMenu({ ...unf, access: 'viewer' }).map((i) => i.label), ['Pin', 'Archive']);
  assert.equal(rules.rowShared({ visibility: 'team', owner: 'bob' }).title, 'shared with you by bob');

  assert.equal(rules.halt({ manager: false }, true, []).shown, false);
  assert.equal(rules.halt({ manager: true }, false, [{ status: 'waiting_input' }]).shown, false, 'waiting for a person is not running');
  assert.equal(rules.halt({ manager: true }, false, [{ status: 'running' }]).shown, true);
  assert.deepEqual([rules.halt({ manager: true }, true, []).label, rules.halt({ manager: true }, true, []).icon], ['Halted: resume', 'power']);

  const d = { owner: 'bob', visibility: 'team', teamRole: 'viewer', members: [{ user: 'alice', role: 'viewer' }] };
  assert.deepEqual(rules.share(d, { user: 'alice' }), { own: false, vis: 'team-viewer', leave: true });
  assert.equal(rules.share({ ...d, owner: '' }, { user: 'carol', manager: true }).own, true);
});

test('router: addresses', async () => {
  const router = await import(new URL('router.js', MODEL).href);
  assert.deepEqual(router.parse('#c=12'), { conv: 12, join: '', auto: null });
  assert.deepEqual(router.parse('#auto=trigger:4'), { conv: null, join: '', auto: { kind: 'trigger', id: '4' } });
  assert.deepEqual(router.parse('#auto').auto, { kind: undefined, id: undefined });
  assert.equal(router.parse('#join=abc').join, '#join=abc');
  assert.equal(router.autoHash('channel', 7), 'auto=channel:7');
  assert.equal(router.autoHash(), 'auto');
  assert.equal(router.convHash(3), 'c=3');
});

// The model (D111): the bound providers' models, grouped; your last pick is
// your default for new chats; in a conversation a pick switches it (PATCH)
// from its next turn — and a viewer gets no picker.
test('the model: the picker, a pick per conversation, your default for new chats', async () => {
  routes.unshift(
    ['GET', /\/models$/, () => json({ data: [{ id: 'm1', provider: 'apps/a', ref: 'apps/a|m1' }, { id: 'm2', provider: 'apps/b', ref: 'apps/b|m2' }],
      providers: [{ path: 'apps/a', ok: true }, { path: 'apps/b', ok: true }] })],
    ['GET', /\/api\/xbin\/prefs\/model$/, () => json('apps/b|m2')],
    ['PUT', /\/api\/xbin\/prefs\/model$/, () => json({})],
    ['PATCH', /\/runs\/1$/, () => json({ id: 1 })],
  );
  const app = createApp({ route: () => {} });
  app.start();
  await until(() => app.catalog && (app.catalog.data || []).length === 2 && app.model === 'apps/b|m2');
  const home = rules.modelPicker(null, app.model, app.catalog);
  assert.equal(home.value, 'apps/b|m2', 'at home: your last pick');
  assert.deepEqual(home.groups.map((g) => g.label), ['a', 'b'], 'several providers: grouped');
  assert.deepEqual(home.options.map((o) => o.value), ['', 'apps/a|m1', 'apps/b|m2'], 'the agent\'s default first');
  assert.equal(rules.modelPicker(null, 'apps/gone|x', app.catalog).options.at(-1).label, 'x (not listed now)');
  assert.equal(rules.modelPicker(null, '', { data: [] }).shown, false, 'no models, no pick: no picker');

  // a new chat carries your pick
  const asks = called('POST', '/ask').length;
  await app.send('hello model', () => {});
  const ask = JSON.parse(called('POST', '/ask')[asks].body);
  assert.equal(ask.model, 'apps/b|m2', 'the new ask asks for it');

  // in a conversation: its pick, switched with PATCH, and your default follows
  await app.select(1);
  let v = app.session.current();
  assert.equal(rules.modelPicker(v, app.model, app.catalog).value, '', 'a conversation without a pick: the default');
  await app.pickModel('apps/a|m1');
  const patch = called('PATCH', '/runs/1').at(-1);
  assert.deepEqual(JSON.parse(patch.body), { model: 'apps/a|m1' });
  v = app.session.current();
  assert.equal(rules.modelPicker(v, app.model, app.catalog).value, 'apps/a|m1', 'the picker shows the switch');
  assert.equal(rules.topBar(v).model, 'm1', 'and the top bar names it');
  assert.equal(app.model, 'apps/a|m1', 'your default for new chats follows your last pick');
  assert.equal(JSON.parse(called('PUT', '/api/xbin/prefs/model').at(-1).body), 'apps/a|m1');
  assert.equal(rules.modelPicker({ ...v, access: 'viewer' }, app.model, app.catalog).disabled, true, 'a viewer can\'t switch it');
  app.home();
});

// D322: a Session made with `compacted` holds the compacted messages as shown ones, flagged — the pages ask for them,
// they count where a page's size is counted, the fold marks every block of one `summarised`, and a compaction the
// stream reports reads the held pages again so the flags arrive; without it, as ever
test('compacted messages kept (D322): paged in with the rest, counted, folded as summarised; a compaction over the stream flags them', async () => {
  const { Session } = await import(new URL('session.js', MODEL).href);
  const changes = { n: 0 };
  const before = streams.size;
  const s = new Session('/api/apps/agent', { change: () => changes.n++ }, { deltas: true, page: 4, compacted: true });
  await s.start();
  await until(() => streams.size === before + 1);
  await s.select(7);
  const reads = () => called('GET', '/runs/7/view').map((c) => c.url.split('/runs/7/view')[1]);
  assert.equal(reads().at(-1), '?limit=4&compacted=1', 'the newest page, with the compacted messages asked for');
  const v = () => s.views.get(7);
  const seqs = () => v().messages.map((m) => m.seq);
  assert.deepEqual(seqs(), [13, 14, 15, 16]);
  while (s.shown().hasOlder) await s.loadOlder();
  assert.ok(reads().slice(1).every((q) => /^\?limit=4&before=\d+&part=transcript&compacted=1$/.test(q)), `older pages too: ${reads()}`);
  assert.deepEqual(seqs(), Array.from({ length: 16 }, (_, i) => i + 1), 'every message but none twice: the compacted ones are reached page by page');
  let sh = s.shown();
  assert.equal(sh.olderHidden, false, 'nothing is hidden');
  const flag = (id) => sh.blocks.find((b) => b.id === id)?.summarised === true;
  assert.ok(['m701', 'm702', 'ck2', 'm704', 'r704', 'm705', 'ck6', 'm708'].every(flag), `the blocks of compacted messages say summarised: ${sh.blocks.filter((b) => b.summarised).map((b) => b.id)}`);
  assert.ok(!['m709', 'ck10', 'm712', 'r712', 'm716'].some(flag), 'the rest do not');
  assert.ok(sh.blocks.some((b) => b.k === 'step' && b.kind === 'compaction'), 'the compaction\'s step is there');
  assert.deepEqual(v().summaries.map((x) => [x.step, x.text]), [[71, 'SUMMARY of 8']], 'its summary came with its page');
  const userBlocks = sh.blocks.filter((b) => b.k === 'user').map((b) => b.id);
  assert.deepEqual(userBlocks, ['m701', 'm705', 'm709', 'm713'], 'the person\'s first message is back: the opening, summarised');
  // counts: a page of compacted messages is a page — keep() lets one go above, and loadOlder reads it back
  const at = sh.blocks.findIndex((b) => b.id === 'm709');
  assert.equal(s.keep(at, sh.blocks.length, false), true, 'four compacted messages above the window are a page to let go');
  assert.deepEqual(seqs().slice(0, 1), [9]);
  assert.equal(v().nextBefore, 9);
  await s.loadOlder();
  assert.equal(seqs()[0], 5, 'read back, the compacted ones with it');
  await s.loadOlder();
  assert.equal(seqs()[0], 1);
  // below, while the reader is far up: the pages let go count compacted messages as messages
  sh = s.shown();
  assert.equal(s.keep(0, sh.blocks.findIndex((b) => b.id === 'm705'), true), true);
  assert.deepEqual(v().below.map((p) => [p.from, p.n]), [[5, 4], [9, 4], [13, 4]], 'noted as pages of four, compacted ones counted');
  assert.equal(await s.loadNewer(), true);
  await s.loadNewer();
  await s.loadNewer();
  assert.deepEqual(seqs(), Array.from({ length: 16 }, (_, i) => i + 1));
  assert.equal(v().detached, false);

  // a compaction while the page is open: the next eight compacted; the stream says so with its step — the held pages are
  // read again (compacted=1) and the messages they hold arrive flagged, with the new summary; nothing goes from the page
  const n0 = reads().length;
  compact7(12, 72, 2016);
  push({ type: 'step', run: 7, root: 7, data: run7.steps.at(-1) });
  await until(() => reads().length > n0 && s.views.get(7).messages.filter((m) => m.compacted).length === 12);
  sh = s.shown();
  assert.deepEqual(seqs(), Array.from({ length: 16 }, (_, i) => i + 1), 'every message still held');
  assert.ok(['m709', 'ck10', 'm712'].every((id) => sh.blocks.find((b) => b.id === id)?.summarised), 'the newly compacted are flagged without a reload');
  assert.ok(!sh.blocks.find((b) => b.id === 'm716').summarised, 'the newest not');
  assert.ok(reads().slice(n0).every((q) => /compacted=1/.test(q)), 'read again with the option');
  assert.deepEqual(s.views.get(7).summaries.map((x) => x.step).sort(), [71, 72], 'both summaries held');
  // a step of another kind, or a masking-only compaction, reads nothing again
  const n1 = reads().length;
  push({ type: 'step', run: 7, root: 7, data: { id: 73, runId: 7, kind: 'compaction', detail: JSON.stringify({ masked: 2 }), created: 2017 } });
  push({ type: 'step', run: 7, root: 7, data: { id: 74, runId: 7, kind: 'note', detail: '{"text":"n"}', created: 2017 } });
  await until(() => s.views.get(7).steps.some((x) => x.id === 74));
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(reads().length, n1, 'no read for a step that folded nothing');
  s.live.close();

  // without the option (the template's page, its native view): as ever — no compacted=1, the compacted ones out, counted
  const t = new Session('/api/apps/agent', { change: () => {} }, { deltas: true, page: 4 });
  await t.start();
  await t.select(7);
  assert.equal(reads().at(-1), '?limit=4');
  while (t.shown().hasOlder) await t.loadOlder();
  assert.deepEqual(t.views.get(7).messages.map((m) => m.seq), [13, 14, 15, 16], 'the compacted ones are not paged in');
  assert.equal(t.shown().olderHidden, true, 'and said hidden');
  assert.ok(!t.shown().blocks.some((b) => b.summarised), 'nothing summarised');
  const n2 = reads().length;
  push({ type: 'step', run: 7, root: 7, data: { id: 75, runId: 7, kind: 'compaction', detail: JSON.stringify({ messages: 3 }), created: 2018 } });
  await until(() => t.views.get(7).steps.some((x) => x.id === 75));
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(reads().length, n2, 'a compaction reads nothing again, as before');
  t.live.close();
});

// D330: a person's partition that hasn't read the shared settings yet reads
// the brake as on (it fails closed), and the page showed "HALTED" on a new
// assistant for it — for good, since it asked once.
test('the halt switch: pending is not halted, and a run that moves under HALTED asks again', async () => {
  const was = haltSays;
  try {
    // pending: not HALTED, asked again until it is read
    let n = 0;
    haltSays = () => (++n < 3 ? { on: true, pending: true } : { on: false });
    const app = createApp({ haltAgain: 5, haltGap: 20 });
    const heard = [];
    app.on('halt', () => heard.push([app.halted, app.haltPending]));
    await app.loadHalt();
    assert.deepEqual([app.halted, app.haltPending], [false, true], 'settings not read yet: the switch is not HALTED');
    assert.equal(rules.halt(app.me, app.halted, []).shown, false, '…and is not shown');
    await until(() => !app.haltPending);
    assert.deepEqual([app.halted, n], [false, 3], 'asked again until the settings were read');
    assert.deepEqual(heard.at(-1), [false, false]);

    // pending for good: after its tries the switch says what the backend says
    haltSays = () => ({ on: true, pending: true });
    const stuck = createApp({ haltAgain: 1, haltTries: 3, haltGap: 20 });
    await stuck.loadHalt();
    await until(() => stuck.halted);
    assert.equal(stuck.haltPending, false, 'never read: shown as halted, as the backend answers');

    // a manager's halt is HALTED at once
    haltSays = () => ({ on: true });
    await app.loadHalt();
    assert.deepEqual([app.halted, app.haltPending], [true, false]);

    // …and a run that moves while it reads HALTED asks again: a message took the brake off at the backend
    let asked = 0;
    haltSays = () => (asked++, { on: false });
    app.event({ type: 'run', run: 1, root: 1, data: { id: 1, status: 'running' } });
    app.event({ type: 'step', run: 1, root: 1, data: { id: 9 } });
    app.event({ type: 'message', run: 1, root: 1, data: { id: 10, role: 'assistant' } });
    await until(() => !app.halted);
    await new Promise((r) => setTimeout(r, 60));
    assert.ok(asked >= 1 && asked <= 2, `a burst of events is one read, the last ask still answered (${asked})`);
    // off: events ask nothing
    asked = 0;
    app.event({ type: 'run', run: 1, root: 1, data: { id: 1, status: 'idle' } });
    await new Promise((r) => setTimeout(r, 40));
    assert.equal(asked, 0, 'while the switch is off a run asks nothing');

    // the person's own switch settles it
    haltSays = () => ({ on: true, pending: true });
    await app.loadHalt();
    await app.setHalt(true);
    assert.deepEqual([app.halted, app.haltPending], [true, false]);
  } finally { haltSays = was; }
});

