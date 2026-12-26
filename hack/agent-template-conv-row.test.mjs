// hack/agent-template-conv-row.test.mjs — a conversation as a row of the
// app's lists says it (D427; model/conv-row.js), the list's search beyond
// words (model/conv-search.js), what is kept of it on the device
// (model/conv-kept.js), the list's filters, counts and undo
// (model/conv-list.js) and the four places (model/places.js), in the agent
// template. Pure model code against fixtures. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url);
installHooks(); // /vendor/<name> as xbind serves it
globalThis.window = globalThis;
globalThis.xbin = { self: 'apps/agent', fetch: async () => { throw new Error('no backend'); } };
const R = await import(new URL('model/conv-row.js', TPL));
const S = await import(new URL('model/conv-search.js', TPL));
const K = await import(new URL('model/conv-kept.js', TPL));
const P = await import(new URL('model/places.js', TPL));
const { ConvList } = await import(new URL('model/conv-list.js', TPL));

const me = { user: 'nora' };
const row = (r, o = {}) => R.rowView({ id: 1, title: 'one', status: 'idle', activityMs: 5, access: 'owner', owner: 'nora', ...r }, { me, ...o });
const bash = (args, name = 'bash') => ({ id: 'c', function: { name, arguments: JSON.stringify(args) } });
const approval = (...toolCalls) => ({ kind: 'approval', park: 'p', toolCalls });

test('at rest a row says who said the last thing and how it starts', () => {
  const v = row({ last: { role: 'assistant', text: 'It is  done.\nTwo files changed.' } });
  assert.deepEqual([v.sub, v.text, v.live, v.state], ['It is done. Two files changed.', '', '', ''], 'the agent\'s words as they are, on one line');
  assert.equal(row({ last: { role: 'user', text: 'stop' } }).sub, 'You: stop');
  assert.equal(row({ last: { role: 'user', text: 'and the billing?', who: 'carol' } }).sub, 'carol: and the billing?');
  assert.equal(row({ last: { role: 'user', text: 'mine', who: 'nora' } }).sub, 'You: mine');
  assert.equal(row({ result: 'asked earlier' }).sub, 'asked earlier', 'a backend that says no last: what it came to');
  assert.equal(row({ title: '' }).title, 'New chat');
  assert.equal(row({ last: { role: 'assistant', text: 'a\u202eb' } }).sub, 'a b', 'no hidden characters');
});

test('while it works: what it is at, the last thing under it; a coding agent\'s mark is its own', () => {
  const v = row({ status: 'running', now: 'Reading auth.go', last: { role: 'user', text: 'fix it' } });
  assert.deepEqual([v.sub, v.text, v.live], ['Working: reading auth.go', 'You: fix it', 'work']);
  assert.equal(row({ status: 'awaiting', now: 'Globex: fetching prices' }).sub, 'Working: Globex: fetching prices', 'a name keeps its capital');
  assert.equal(row({ status: 'running' }).sub, 'Working');
  assert.equal(row({ status: 'queued', now: 'x' }).sub, 'Queued');
  assert.equal(row({ status: 'running', engine: 'harness', harness: { provider: 'claude' } }).live, 'agent');
  const kids = row({ status: 'awaiting', kids: { harness: 2, waiting: 0 } });
  assert.deepEqual([kids.sub, kids.live], ['Working: 2 coding agents', 'agent']);
  assert.equal(row({ status: 'idle', now: 'stale words' }).sub, '', 'at rest nothing is being done');
});

test('failed, stopped before the end, stopped by a person: a word and a mark', () => {
  const f = row({ status: 'error', result: 'llm-gw: 502 bad gateway', last: { role: 'user', text: 'import' } });
  assert.deepEqual([f.sub, f.text, f.tone, f.marks[0].icon, f.marks[0].label], ['Failed: llm-gw: 502 bad gateway', 'You: import', 'danger', 'warning', 'failed']);
  const u = row({ unfinished: { reason: 'asks which DB' } });
  assert.deepEqual([u.sub, u.text, u.marks[0].label], ['Stopped before the end', 'Asks which DB', 'stopped before the end']);
  const c = row({ status: 'canceled', last: { role: 'user', text: 'leave it' } });
  assert.deepEqual([c.sub, c.marks[0].label], ['You: leave it', 'stopped']);
});

test('what waits says what for; under a header that says it waits, what for alone', () => {
  const r = { status: 'waiting_input', pendingState: approval(bash({ command: 'go test ./...', summary: 'Run the tests' })), last: { role: 'assistant', text: 'May I?' } };
  assert.deepEqual([row(r).sub, row(r).text, row(r).live], ['Needs your approval: Run the tests\n$ go test ./...', '', 'needs']);
  const need = { reason: 'approval', subRun: 1, run: { id: 1 }, text: 'Wants to run bash', since: 9 };
  const b = row(r, { need, brief: true });
  assert.deepEqual([b.sub, b.text, b.at], ['Run the tests\n$ go test ./...', '', 9], 'what it is about, all of what would run, since when it waits');
  assert.equal(row({ status: 'waiting_input', pendingState: { kind: 'ask' }, result: 'Which one?' }).sub, 'Asks you');
  assert.equal(row({}, { need: { reason: 'question', run: {}, text: 'Which one?' }, brief: true }).sub, 'Which one?');
  assert.equal(row({}, { need: { reason: 'login', run: {}, harness: { name: 'Codex' }, text: '' } }).sub, 'Needs you to sign in to Codex');
  assert.equal(row({}, { need: { reason: 'unfinished', run: {} }, brief: true, }).sub, 'Stopped before the end');
  assert.equal(row({ waiting: true, status: 'awaiting' }).sub, 'Needs you', 'a run below it waits');
  const p = row({}, { need: { reason: 'handed', run: {}, by: 'coordinator', text: 'REST or RPC?', project: { id: 7, name: 'Web', n: 5 } }, brief: true });
  assert.deepEqual([p.sub, p.chips], ['Handed to you: REST or RPC?', [{ text: 'Web #5' }]]);
});

test('an approval is offered on a row only where the row says all of what would run', () => {
  const w = (ps) => R.wouldRun(ps);
  assert.deepEqual(w(approval(bash({ command: 'ls -la' }))), { title: 'Run a command', text: '$ ls -la', whole: true, allow: undefined });
  assert.equal(w(approval(bash({ command: 'ls', timeout: 60, summary: 'List' }))).whole, true, 'a time limit takes nothing away');
  assert.equal(w(approval(bash({ command: 'make', sandbox: 'prod' }))).whole, false, 'where it runs isn\'t said');
  assert.equal(w(approval(bash({ command: 'make', cwd: '/srv' }))).whole, false);
  assert.equal(w(approval(bash({ command: 'echo a\nrm -rf /tmp/x' }))).whole, false, 'a line break was taken out');
  assert.equal(w(approval(bash({ command: 'echo a\u202eb' }))).whole, false, 'a hidden character was taken out');
  assert.equal(w(approval(bash({ command: 'x'.repeat(161) }))).whole, false, 'too long to say');
  assert.ok(w(approval(bash({ command: 'x'.repeat(161) }))).text.endsWith('…'));
  assert.deepEqual(w(approval(bash({ method: 'post', path: '/api/apps/books/pay', body: { id: 7 } }, 'xbin_call'))), { title: 'Call apps/books', text: 'POST /api/apps/books/pay {"id":7}', whole: true, allow: undefined });
  assert.equal(w(approval(bash({ to: 'a@b', subject: 'x', summary: 'Send the invoice' }, 'mcp:mail:send'))).whole, false, 'the model\'s own word for it is not what runs');
  const two = w(approval(bash({ a: 1 }, 'mcp:mail:send'), bash({ a: 2 }, 'mcp:mail:send')));
  assert.deepEqual([two.title, two.text, two.whole], ['2 actions', 'Send with mail, 2 times', false]);
  assert.equal(w({ ...approval(bash({}, 'threads_list')), grant: 'threads' }), null, 'a grant is given in the conversation');
  const hs = (o) => ({ kind: 'approval', park: 'p', harness: { options: [{ optionId: 'raise', kind: 'allow_once', explicit: true }, { optionId: 'yes', kind: 'allow_once' }, { optionId: 'no', kind: 'reject_once' }], ...o } });
  assert.deepEqual(w(hs({ tool: { title: 'Run tests', command: 'npm test' } })), { title: 'Run tests', text: '$ npm test', whole: true, allow: 'yes' }, 'a coding agent\'s own option: once, never the one that raises its mode');
  assert.equal(w(hs({ tool: { title: 'Edit auth.go' } })).whole, false, 'an edit is read in the conversation');
  assert.equal(w(hs({ planApproval: true, tool: { command: 'x' } })), null);
  assert.equal(w({ kind: 'question' }), null);
  // an item of Needs you says it itself: the backend's rule is the one, both ways
  const need = (o) => row({ pendingState: approval(bash({ command: 'ls' })) }, { need: { reason: 'approval', subRun: 1, run: { id: 1 }, ...o }, brief: true });
  const said = need({ approve: { run: 1, park: 'q', title: 'List it', says: '$ ls\nin /srv' } });
  assert.deepEqual([said.run.park, said.sub, said.text], ['q', 'List it\n$ ls\nin /srv', '']);
  assert.equal(need({ approve: null }).run.whole, false, 'not from here');
  assert.deepEqual([need({ approve: null }).sub, need({ approve: null }).text], ['Run a command', '$ ls']);
  assert.equal(need({}).run.whole, true, 'one that says neither');
});

test('marks: each with its word', () => {
  const v = row({ pinnedAt: 1, engine: 'harness', harness: { provider: 'codex' }, visibility: 'team', hosted: { host: 'nora' } });
  assert.deepEqual(v.marks.map((m) => m.label), ['pinned', 'Codex', 'you shared it: team can read', 'not private']);
  assert.ok(v.marks.length <= 4);
});

test('a hit: what was searched for in bold, everything else as text; where it lives', () => {
  assert.equal(R.hitText('…the **second** batch of «brackets» left…'), '…the second batch of **brackets** left…');
  assert.equal(R.hitText('a [link](x) <b> «hit» 1. x'), 'a \\[link\\]\\(x\\) \\<b\\> **hit** 1\\. x');
  assert.deepEqual([R.placeOf({ origin: 'project' }), R.placeOf({ origin: 'schedule' }), R.placeOf({ origin: 'chat', archivedAt: 3 }), R.placeOf({ origin: 'chat' })], ['Project', 'Automation', 'Archived', '']);
});

test('the search\'s tokens: one of each, and what they ask the backend', () => {
  const t = S.tokenOf('from:carol');
  assert.deepEqual(t, { id: 'from:carol', label: 'From carol', icon: 'person' });
  assert.equal(S.tokenOf('carol'), null, 'words are words');
  const ts = S.withToken(S.withToken([t], S.tokenOf('has:files')), S.tokenOf('from:bob'));
  assert.deepEqual(S.byOf(ts), { has: 'files', from: 'bob' });
  assert.equal(S.byOf([]), null);
  assert.deepEqual(S.peopleOf([{ owner: 'nora' }, { owner: 'bob', last: { who: 'carol' } }, { owner: 'el:apps/x' }], 'nora'), ['bob', 'carol']);
  assert.deepEqual(S.suggest('', { people: ['bob'], agents: false }).map((x) => x.value), ['from:bob', 'has:files', 'kind:automations', 'kind:projects']);
  assert.deepEqual(S.suggest('ca', { people: ['bob', 'carol'] }).map((x) => x.value), ['from:carol']);
  assert.deepEqual(S.suggest('', { people: ['bob'], tokens: ts }).map((x) => x.value), ['kind:agents', 'kind:automations', 'kind:projects']);
});

// a list over a backend that keeps what it is sent
function listOver(pages, sent = []) {
  globalThis.fetch = async (url, o = {}) => {
    const u = new URL(url, 'http://x');
    if ((o.method || 'GET') !== 'GET') { sent.push([o.method, u.pathname, JSON.parse(o.body || '{}')]); if (/\/runs\/13$/.test(u.pathname)) return new Response('{"error":"no"}', { status: 403 }); return new Response(JSON.stringify({ id: +u.pathname.split('/').pop(), ...(pages.back || {}) })); }
    sent.push(['GET', u.search]);
    return new Response(JSON.stringify(pages[u.search] || pages['*']));
  };
  return new ConvList({ change() {}, epoch: () => 0 });
}
const conv = (id, r = {}) => ({ id, title: 't' + id, status: 'idle', activityMs: id * 10, readMs: 1e6, mine: true, owner: 'nora', access: 'owner', origin: 'chat', ...r });

test('the counts: the backend\'s for all of yours, with what changed since in the rows held', async () => {
  const l = listOver({ '*': { pinned: [], items: [conv(3, { readMs: 0 }), conv(2, { status: 'running' }), conv(1)], next: 'c', counts: { unread: 5, working: 1, shared: 2, archived: 9 } },
    '?scope=mine&cursor=c': { items: [conv(0, { readMs: -1, activityMs: 1 })], next: '' } });
  await l.load();
  assert.deepEqual(l.tally(), { shared: 2, archived: 9, unread: 5, working: 1 });
  l.apply({ type: 'run', run: 2, root: 2, data: { ...conv(2), status: 'idle', activityMs: 99, readMs: 0 } });
  assert.deepEqual([l.tally().unread, l.tally().working], [6, 0], 'one ended, with something new');
  await l.more();
  assert.equal(l.tally().unread, 6, 'an older page brings none that were not counted');
});

test('a filter is the backend\'s; a row that no longer matches stays until one looks again', async () => {
  const sent = [];
  const l = listOver({ '*': { pinned: [], items: [conv(3, { readMs: 0 })], next: '' } }, sent);
  await l.view('mine', false, 'unread');
  assert.equal(sent.pop()[1], '?scope=mine&filter=unread');
  l.apply({ type: 'ustate', data: { id: 3, readMs: 1e6 } });
  assert.deepEqual(l.items.map((r) => [r.id, r.unread]), [[3, false]], 'read, and still under the thumb');
  l.apply({ type: 'run', run: 8, root: 8, data: conv(8, { readMs: 1e6 }) });
  assert.deepEqual(l.items.map((r) => r.id), [3], 'a new one that is read is no news here');
  l.apply({ type: 'run', run: 9, root: 9, data: conv(9, { activityMs: 2e6 }) });
  assert.deepEqual(l.items.map((r) => r.id), [9, 3]);
});

test('archive: at once, sent after; Undo puts them back; one refused comes back by itself', async () => {
  const sent = [];
  const l = listOver({ '*': { pinned: [], items: [13, 12, 11].map((id) => conv(id)), next: '' }, back: {} }, sent);
  await l.load();
  sent.length = 0;
  const p = l.change([12, 11], { archived: true });
  assert.deepEqual(l.items.map((r) => r.id), [13], 'gone before the backend answers');
  const undo = await p;
  assert.deepEqual(sent.map((x) => [x[0], x[1], x[2]]), [['PATCH', '/api/apps/agent/runs/12', { archived: true }], ['PATCH', '/api/apps/agent/runs/11', { archived: true }]]);
  const seen = [];
  globalThis.fetch = async (url, o) => { seen.push([url, JSON.parse(o.body)]); return new Response(JSON.stringify(conv(+url.split('/').pop(), { archivedAt: 0 }))); };
  await undo();
  assert.deepEqual(seen.map((x) => x[1]), [{ archived: false }, { archived: false }]);
  assert.deepEqual(l.items.map((r) => r.id), [13, 12, 11], 'where they stood');
  // the stream says what one just did oneself, and what the conversation says next: it stays away
  const l3 = listOver({ '*': { pinned: [], items: [conv(12), conv(11)], next: '' } });
  await l3.load();
  await l3.change([12], { archived: true });
  l3.apply({ type: 'ustate', data: { id: 12, archivedAt: 5, readMs: 1e6 } });
  l3.apply({ type: 'run', run: 12, root: 12, data: { ...conv(12, { activityMs: 9e6 }), archivedAt: 5 } });
  assert.deepEqual(l3.items.map((r) => r.id), [11]);
  l3.apply({ type: 'run', run: 11, root: 11, data: { ...conv(11), archivedAt: 6 } });
  assert.deepEqual(l3.items, [], 'archived on another device, this row the first to say so');
  l3.apply({ type: 'run', run: 12, root: 12, data: conv(12) });
  assert.deepEqual(l3.items.map((r) => r.id), [12], 'moved back there');
  const l2 = listOver({ '*': { pinned: [], items: [conv(13)], next: '', counts: { archived: 0 } } });
  await l2.load();
  await assert.rejects(l2.change([13], { archived: true }), /no/);
  assert.deepEqual([l2.items.map((r) => r.id), l2.tally().archived], [[13], 0], 'refused: back in the list');
});

test('kept: the first rows as they were, nothing that was not on them, for the same view only', async () => {
  const l = listOver({ '*': { pinned: [conv(50, { pinnedAt: 9 })], items: Array.from({ length: 60 }, (_, i) => conv(60 - i, { last: { role: 'assistant', text: 'x' }, result: 'y'.repeat(400), promptTokens: 9, pendingState: { kind: 'ask', toolCalls: ['z'.repeat(9000)] } })), next: '', counts: { unread: 0, working: 0, shared: 0, archived: 3 } } });
  await l.load();
  const k = K.pack(l, [{ reason: 'question', run: conv(60), text: 'Which?' }], me);
  assert.equal(k.pinned.length + k.items.length, K.KEPT_ROWS);
  assert.ok(JSON.stringify(k).length < 64000, 'small');
  assert.deepEqual([k.items[0].promptTokens, k.items[0].pendingState, k.items[0].result], [undefined, undefined, undefined]);
  const back = K.unpack(JSON.parse(JSON.stringify(k)));
  const l2 = new ConvList({ change() {}, epoch: () => 0 });
  assert.equal(l2.keep(back), true);
  assert.equal(l2.items[0].title, l.items[0].title);
  assert.equal(l2.tally().archived, 3);
  assert.equal(l2.loaded, false, 'still to be read');
  assert.equal(K.unpack({ v: 99, items: [] }), null);
  l.archived = true;
  assert.equal(K.pack(l, [], me), null, 'the archive is not what one opens on');
});

test('the places: which there are, what their badges count', () => {
  const app = (o = {}) => ({ needs: [], autos: { summary: null }, projects: { supported: true }, harness: { catalog: { harnesses: [] } }, board: { chip: () => null }, ...o });
  const keys = (a, o) => P.placesOf(a, o).map((p) => p.key);
  assert.deepEqual(keys(app()), ['chats', 'projects', 'auto'], 'Agents only where one is set up');
  assert.deepEqual(keys(app({ harness: { catalog: { harnesses: [{ id: 'claude', available: true }] } } })), ['chats', 'projects', 'auto', 'agents']);
  assert.deepEqual(keys(app(), { agents: true }), ['chats', 'projects', 'auto', 'agents'], '…or was, until the catalog answers');
  assert.deepEqual(keys(app({ projects: { supported: false } })), ['chats', 'auto']);
  const n = [{ reason: 'approval', run: { id: 1 }, subRun: 1 }, { reason: 'approval', run: { id: 1 }, subRun: 1 }, { reason: 'failed', run: { id: 2, origin: 'schedule' } }, { reason: 'question', run: { id: 3 } }];
  const badges = Object.fromEntries(P.placesOf(app({ needs: n, autos: { summary: { unread: 2, attention: 1 } } })).map((p) => [p.key, p.badge]));
  assert.deepEqual(badges, { chats: '2', projects: '', auto: '3' }, 'each once; an automation\'s failure is counted by its own place');
});
