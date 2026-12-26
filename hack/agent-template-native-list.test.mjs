// hack/agent-template-native-list.test.mjs — the app's view of the agent
// template at its root (D424, D427): the four places as a phone's bar of tabs
// and a wide screen's chips, Chats (what waits answered from its row, the
// filters, swipes with Undo, several at once, the search's tokens, what is
// kept on the device), the new chat and its options, the Agents place —
// builtin-templates/agent/native.js in node against the web tests' fake
// backend, over an agent with forty conversations (test/list-seed.mjs). What
// a row says is hack/agent-template-conv-row.test.mjs's. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE, WIDE, place } from './agent-template-native-caps.mjs';
import { listSeed, AGENTS } from '../builtin-templates/agent/test/list-seed.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);

async function run(steps, { seed = listSeed(NOW), state = null, caps = PHONE, store = true } = {}) {
  const does = { ...caps, features: [...caps.features, 'toast', 'undo', 'haptic'] }; // what the app does when asked
  const r = await runNative({ caps: does, store, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed }, steps: [{ wait: 60 }, ...steps], state });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
function all(n, m, out = [], inside = !m.in) {
  if (!n) return out;
  const hit = (x, q) => (!q.t || x.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((x.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(n, m)) out.push(n);
  const deeper = inside || hit(n, m.in);
  for (const c of n.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const LIST = { t: 'screen', p: { title: 'Chats' } };
const row = (title) => ({ t: 'row', p: { title } });
const btn = (label, title) => ({ t: 'button', p: { label }, ...(title ? { in: row(title) } : {}) });
const NEEDS = { t: 'section', p: { title: 'Needs you' } };
const rowsIn = (tree, m) => all(find(tree, m), { t: 'row' }).map((x) => x.p.title);
const chip = (value) => ({ event: [{ t: 'picker', p: { style: 'chips' }, in: LIST }, 'change', { value }] });
const chipsOf = (tree) => { const p = find(tree, { t: 'picker', p: { style: 'chips' }, in: LIST }); return p && p.p.options.map((o) => [o.label, ...(o.badge ? [o.badge] : [])].join(' ')); };
const sent = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url)).map((c) => (c.body ? JSON.parse(c.body) : {}));
const titles = (tree) => find(tree, { t: 'nav' }).c.map((s) => s.p.title);

test('a phone: the places are a bar of tabs with their counts; what is pushed is in the one in front; a restart comes back to it', async () => {
  const r = await run([
    { snapshot: 'root' },
    { tap: row('Summary of the offsite') }, { wait: 30 }, { snapshot: 'chat' },
    { event: [{ t: 'nav' }, 'pop', { depth: 1 }] },
    place('auto'), { wait: 30 }, { snapshot: 'auto' },
  ]);
  const tabs = find(r.snapshots.root, { t: 'tabs' });
  assert.equal(tabs.p.style, 'bar');
  assert.deepEqual(tabs.c.map((t) => [t.p.title, t.p.icon, t.p.badge || '']), [['Chats', 'chat', '4'], ['Projects', 'folder', ''], ['Automations', 'clock', '1'], ['Agents', 'terminal', '']]);
  assert.deepEqual(tabs.c.map((t) => (t.c || []).length), [1, 0, 0, 0], 'the one in front alone is built');
  assert.deepEqual(titles(r.snapshots.chat), ['Chats', 'Summary of the offsite'], 'pushed in its tab: it covers the bar');
  assert.deepEqual(titles(r.snapshots.auto), ['Automations']);
  const st = r.messages.filter((m) => m.op === 'state').pop().state;
  assert.equal(st.tab, 'auto');
  const back = await run([{ snapshot: 'back' }], { state: st });
  assert.equal(find(back.snapshots.back, { t: 'tabs' }).p.selected, 'auto');
  // a stack saved by the view before the places: the projects under the list are their place now
  const old = await run([{ snapshot: 'back' }], { state: { hash: 'proj', nav: [{ kind: 'projects' }] } });
  assert.equal(find(old.snapshots.back, { t: 'tabs' }).p.selected, 'projects');
  assert.deepEqual(titles(old.snapshots.back), ['Projects']);
});

test('a wide screen: the places are chips atop the first column; each keeps what it had open', async () => {
  const go = (key) => ({ event: [{ t: 'picker', p: { style: 'chips' }, in: { t: 'split' } }, 'change', { value: key }] });
  const r = await run([
    { snapshot: 'root' },
    { tap: row('Summary of the offsite') }, { wait: 30 }, { snapshot: 'chat' },
    go('projects'), { wait: 30 }, { snapshot: 'projects' },
    go('chats'), { wait: 30 }, { snapshot: 'back' },
  ], { caps: WIDE });
  const sp = (s) => find(r.snapshots[s], { t: 'split' });
  assert.equal(find(r.snapshots.root, { t: 'tabs' }), null);
  assert.deepEqual(all(sp('root').c[0], { t: 'picker', p: { style: 'chips' } })[0].p.options.map((o) => o.label), ['Chats', 'Projects', 'Automations', 'Agents']);
  assert.deepEqual(sp('root').c[1].c.map((s) => s.p.title), ['New chat']);
  assert.equal(find(sp('chat').c[0], row('Summary of the offsite')).p.selected, true);
  assert.equal(sp('projects').c[0].p.title, 'Projects');
  assert.equal(find(sp('projects').c[1], { t: 'empty' }).p.title, 'No project open');
  assert.deepEqual(sp('back').c[1].c.map((s) => s.p.title), ['Summary of the offsite'], 'the chat is still open beside the chats');
});

test('what waits is first, each once, and answered from its row: the park it was read with goes along', async () => {
  const r = await run([
    { snapshot: 's' },
    { tap: btn('Approve', 'Release 2.4 to staging') }, { wait: 30 },
    { event: [NEEDS, 'more', {}] }, { wait: 20 },
    { tap: btn('Go on', 'Move the billing tests to the new fixtures') }, { wait: 30 },
  ]);
  const t = r.snapshots.s;
  assert.deepEqual(rowsIn(t, NEEDS), ['Release 2.4 to staging', 'Send the three open invoices', 'Pick a vendor for support'], 'three of them: a phone keeps room for the rest');
  assert.equal(find(t, NEEDS).p.more, 'All 4');
  assert.ok(all(find(t, LIST), row('Move the billing tests to the new fixtures')).length === 1, 'the fourth where it stands in the list');
  const a = find(t, { ...row('Release 2.4 to staging') });
  assert.deepEqual([a.p.live, a.p.subtitle, a.p.subtitleLines], ['needs', 'Put it on staging\n$ deploy --env staging --tag v2.4.0', undefined], 'all of what would run, to its end');
  assert.deepEqual(all(a, { t: 'button' }).filter((b) => b.p.place !== 'menu').map((b) => b.p.label), ['Approve', 'Deny', 'Approve', 'Deny'], 'a swipe from each edge, and two buttons');
  assert.ok(all(a, { t: 'button', p: { place: 'menu' } }).some((b) => b.p.label === 'Archive'), 'the rest by a long press');
  assert.equal(all(find(t, row('Send the three open invoices')), { t: 'button' }).some((b) => b.p.label === 'Approve'), false, 'several calls: read in the conversation');
  assert.equal(all(find(t, LIST), row('Release 2.4 to staging')).length, 1, 'not again among the rest');
  assert.deepEqual(sent(r, 'POST', /\/runs\/200\/approve$/), [{ approve: true, park: 'p1' }]);
  assert.deepEqual(sent(r, 'POST', /\/runs\/197\/unfinished\/continue$/), [{ at: NOW - 50 * 60000 }], 'the mark it answers goes along');
});

test('six wait: three, and all of them behind All 6', async () => {
  const s = listSeed(NOW);
  const more = s.runs.slice(14, 16).map((x) => ({ reason: 'question', subRun: x.id, run: x, text: 'Which one?' }));
  const r = await run([{ snapshot: 'all' }, { event: [NEEDS, 'more', {}] }, { wait: 20 }, { snapshot: 'waiting' }], { seed: { ...s, needs: [...s.needs, ...more] } });
  assert.equal(rowsIn(r.snapshots.all, NEEDS).length, 3);
  assert.equal(find(r.snapshots.all, NEEDS).p.more, 'All 6');
  assert.equal(rowsIn(r.snapshots.waiting, NEEDS).length, 6);
  assert.equal(all(find(r.snapshots.waiting, LIST), { t: 'section' }).length, 1, 'the Waiting filter: nothing else');
});

test('the filters: those with something behind them, by the backend\'s count; a choice is shown at once and read in full', async () => {
  const r = await run([
    { snapshot: 'all' }, chip('unread'), { snapshot: 'now' }, { wait: 30 }, { snapshot: 'unread' },
    chip('archived'), { snapshot: 'turning' }, { wait: 30 }, { snapshot: 'archived' }, chip('all'), { wait: 30 }, { snapshot: 'back' },
  ]);
  assert.deepEqual(chipsOf(r.snapshots.all), ['All', 'Unread 2', 'Working 2', 'Waiting 4', 'Shared', 'Archived']);
  const rest = (s) => all(find(r.snapshots[s], LIST), { t: 'section' }).filter((x) => x.p.title !== 'Needs you').flatMap((x) => all(x, { t: 'row' }).map((y) => y.p.title));
  assert.deepEqual(rest('unread').sort(), ['Summary of the offsite', 'Why was the invoice import empty last night?']);
  assert.ok(r.calls.some((c) => /\/conversations\?scope=mine&filter=unread&counts=1$/.test(c.url)));
  assert.deepEqual(rest('archived'), ['Old price list', 'Test of the webhook']);
  assert.equal(all(find(r.snapshots.archived, LIST), { t: 'section' })[1].p.title, 'Archived');
  assert.ok(rest('back').length > 30);
  // one conversation has nothing to filter; none at all says so, with the one thing to do
  const s = listSeed(NOW);
  const one = await run([{ snapshot: 's' }], { seed: { ...s, runs: s.runs.filter((x) => x.id === 194), needs: [] } });
  assert.equal(chipsOf(one.snapshots.s), null);
  const none = await run([{ snapshot: 's' }], { seed: { ...s, runs: [], needs: [] } });
  assert.deepEqual([find(none.snapshots.s, { t: 'empty' }).p.title, find(none.snapshots.s, { t: 'button', in: { t: 'empty' } }).p.label], ['No conversations yet', 'New chat']);
  const bare = await run([{ snapshot: 's' }], { seed: { ...s, runs: [], needs: [], models: { data: [], providers: [] } } });
  assert.equal(find(bare.snapshots.s, { t: 'empty' }).p.title, 'No model connected', 'nobody could answer yet');
});

test('swipes: Read or Unread and Pin, Archive and Delete; archived at once, with an Undo; the long press has the rest, no ⋯', async () => {
  const T = 'Summary of the offsite';
  const r = await run([
    { snapshot: 's' },
    { tap: btn('Archive', T) }, { wait: 30 }, { snapshot: 'gone' }, { undo: 'Archived' }, { wait: 30 }, { snapshot: 'undone' },
    { tap: btn('Unread', 'Team roadmap') }, { wait: 20 }, { snapshot: 'unread' },
  ]);
  const x = find(r.snapshots.s, row(T));
  assert.deepEqual(x.c.filter((c) => c.t === 'actions').map((a) => [a.p.edge || 'trailing', a.p.full, a.p.menu, all(a, { t: 'button' }).filter((b) => b.p.place !== 'menu').map((b) => b.p.label)]),
    [['leading', true, 'press', ['Read', 'Pin']], ['trailing', true, 'press', ['Archive', 'Delete']]]);
  assert.deepEqual(all(x, { t: 'button', p: { place: 'menu' } }).map((b) => b.p.label), ['Rename', 'Share…', 'Diagnose context', 'Delete']);
  assert.equal(all(x, { t: 'button', p: { label: 'Delete' } })[0].p.confirm.title, `Delete "${T}" and its history?`);
  assert.equal(find(r.snapshots.gone, row(T)), null);
  assert.deepEqual(sent(r, 'PATCH', /\/runs\/194$/), [{ archived: true }, { archived: false }], '…and back');
  assert.ok(find(r.snapshots.undone, row(T)));
  assert.equal(find(r.snapshots.unread, row('Team roadmap')).p.unread, true);
  assert.deepEqual(sent(r, 'PATCH', /\/runs\/192$/), [{ unread: true }]);
});

test('several at once: picked, archived together, and Done', async () => {
  const pick = (keys) => ({ event: [{ t: 'list', p: { style: 'plain' } }, 'select', { keys }] });
  const r = await run([
    { tap: btn('Select chats') }, { snapshot: 'select' }, pick(['194', '192']), { snapshot: 'two' },
    { tap: { t: 'button', p: { label: 'Archive' }, in: { t: 'toolbar', p: { place: 'bottom' } } } }, { wait: 40 }, { snapshot: 'done' },
    { event: [{ t: 'list', p: { style: 'plain' } }, 'selecting', { value: true }] }, pick(['191']), { snapshot: 'theirs' }, { tap: btn('Done') }, { snapshot: 'end' },
  ]);
  assert.equal(find(r.snapshots.select, { t: 'screen' }).p.title, 'Select');
  assert.equal(find(r.snapshots.select, NEEDS), null, 'while picking, one list');
  assert.equal(find(r.snapshots.two, { t: 'screen' }).p.title, '2 selected');
  const bar = all(find(r.snapshots.two, { t: 'toolbar', p: { place: 'bottom' } }), { t: 'button' });
  assert.deepEqual(bar.map((b) => [b.p.label, !!b.p.disabled]), [['Archive', false], ['Mark as read', false], ['Delete', false]]);
  assert.equal(bar[2].p.confirm.title, 'Delete 2 conversations and their history?');
  assert.deepEqual([sent(r, 'PATCH', /\/runs\/194$/), sent(r, 'PATCH', /\/runs\/192$/)], [[{ archived: true }], [{ archived: true }]]);
  assert.equal(find(r.snapshots.done, { t: 'screen' }).p.title, 'Chats');
  assert.equal(all(find(r.snapshots.theirs, { t: 'toolbar', p: { place: 'bottom' } }), { t: 'button' })[2].p.disabled, true, 'another\'s conversation isn\'t yours to delete');
  assert.ok(!find(r.snapshots.end, { t: 'list', p: { selecting: true } }));
});

test('the search: a hit says where it is with it marked; a suggestion becomes a token; a pasted invite link joins', async () => {
  const type = (value) => ({ event: [LIST, 'search', { value }] });
  const r = await run([
    type('bracket'), { wait: 250 }, { snapshot: 'hits' },
    type('car'), { snapshot: 'typing' },
    { event: [LIST, 'submit', { value: 'from:carol' }] }, { wait: 30 }, { snapshot: 'token' },
    { event: [LIST, 'remove-token', { id: 'from:carol' }] }, { wait: 30 }, { snapshot: 'cleared' },
    type('https://x/c/apps/agent/#join=TOK'), { wait: 30 },
  ], { seed: listSeed(NOW, { routes: [['POST', '/join$', { runId: 194 }]] }) });
  const hits = all(find(r.snapshots.hits, LIST), { t: 'row' });
  assert.deepEqual(hits.map((x) => x.p.title.slice(0, 20)), ['Draft the answer to ', 'Convert the CAD file']);
  assert.match(JSON.stringify(find(hits[0], { t: 'markdown' }).p.tokens), /"strong"/, 'the word itself stands out');
  assert.equal(chipsOf(r.snapshots.hits), null, 'no filters over a search');
  assert.deepEqual(find(r.snapshots.typing, LIST).p.suggestions, [{ value: 'from:carol', label: 'From carol', icon: 'person' }]);
  const t = find(r.snapshots.token, LIST);
  assert.deepEqual([t.p.search, t.p.searchTokens], ['', [{ id: 'from:carol', label: 'From carol', icon: 'person' }]]);
  assert.deepEqual(all(t, { t: 'row' }).map((x) => x.p.title), ['Team roadmap']);
  assert.ok(r.calls.some((c) => /\/conversations\?q=&from=carol$/.test(c.url)));
  assert.ok(find(r.snapshots.cleared, NEEDS), 'the list again');
  assert.deepEqual(sent(r, 'POST', /\/join$/), [{ token: 'TOK' }]);
});

test('the list is painted from what was kept before anything is read; and what is typed is kept', async () => {
  const first = await run([
    { tap: { t: 'button', p: { label: 'New chat' } } }, { input: [{ t: 'composer' }, 'half a thought'] }, { wait: 3000 },
  ]);
  assert.equal(first.store.chats.items.length + first.store.chats.pinned.length, 40);
  assert.deepEqual(first.store.drafts, { new: 'half a thought' });
  const seed = listSeed(NOW, { hang: ['/conversations\\?', '/me$', '/needs$'] });
  const r = await run([{ snapshot: 's' }, { tap: { t: 'button', p: { label: 'New chat' } } }, { snapshot: 'new' }], { seed, store: first.store });
  assert.equal(rowsIn(r.snapshots.s, NEEDS).length, 3);
  assert.ok(find(r.snapshots.s, row('Trip to Trieste in January')));
  assert.equal(find(r.snapshots.new, { t: 'composer' }).p.value, 'half a thought');
  // nothing kept: grey rows, and no word that there is none
  const cold = await run([{ snapshot: 's' }], { seed: { ...seed, needs: [] } });
  assert.ok(find(cold.snapshots.s, { t: 'skeleton' }));
  assert.equal(find(cold.snapshots.s, { t: 'empty' }), null);
  // not read: why, and Try again
  const down = await run([{ snapshot: 's' }], { seed: listSeed(NOW, { runs: [], needs: [], routes: [['GET', '/conversations\\?', { error: 'the agent is restarting' }, 503]] }) });
  assert.deepEqual([find(down.snapshots.s, { t: 'empty' }).p.text, find(down.snapshots.s, { t: 'button', in: { t: 'empty' } }).p.label], ['The agent is restarting', 'Try again']);
});

test('a new chat: the caret in the box, who answers as chips, what was asked before; its options go with the message, once', async () => {
  const seed = listSeed(NOW, { routes: [AGENTS, ['POST', '/ask$', { id: 300, title: 'x', status: 'running', rootId: 300, parentId: 0 }]] });
  const OPT = { t: 'button', p: { icon: 'sliders' } };
  const r = await run([
    { tap: { t: 'button', p: { label: 'New chat' } } }, { wait: 60 }, { snapshot: 'new' },
    { tap: { t: 'row', p: { title: 'What changed on the relay since Monday?' } } }, { snapshot: 'filled' },
    { tap: OPT }, { snapshot: 'options' },
    { event: [{ t: 'picker', p: { label: 'Class' } }, 'change', { value: 'web' }] },
    { input: [{ t: 'field', p: { label: 'Title' } }, 'Relay'] },
    { input: [{ t: 'field', p: { label: 'Instructions' } }, 'Be brief.'] },
    { tap: btn('Done') }, { snapshot: 'set' },
    { event: [{ t: 'composer' }, 'send', { value: 'What changed on the relay since Monday?' }] }, { wait: 40 },
    { event: [{ t: 'nav' }, 'pop', { depth: 1 }] }, { wait: 20 },
    { tap: { t: 'button', p: { label: 'New chat' } } }, { wait: 20 }, { snapshot: 'next' },
  ], { seed });
  const scr = find(r.snapshots.new, { t: 'screen', p: { title: 'New chat' } });
  const box = find(scr, { t: 'composer' });
  assert.ok(box.p.focus, 'the caret');
  assert.deepEqual(find(scr, { t: 'picker', p: { style: 'chips' } }).p.options.map((o) => o.label), ['Agent', 'Claude Code', 'Codex']);
  assert.deepEqual(all(scr, { t: 'row', in: { t: 'section', p: { title: 'Asked before' } } }).length, 3);
  const f = find(r.snapshots.filled, { t: 'composer' });
  assert.equal(f.p.value, 'What changed on the relay since Monday?');
  assert.notEqual(f.p.focus, box.p.focus, 'the caret goes on after what was filled in');
  assert.equal(find(r.snapshots.options, { t: 'sheet' }).p.detents, 'fit');
  assert.equal(find(r.snapshots.set, { t: 'sheet' }), null);
  assert.deepEqual([find(r.snapshots.set, OPT).p.label, find(r.snapshots.set, OPT).p.tone], ['Web', 'accent'], 'what it may reach, and that something is set');
  const [ask] = sent(r, 'POST', /\/ask$/);
  assert.deepEqual([ask.text, ask.title, ask.system, ask.class], ['What changed on the relay since Monday?', 'Relay', 'Be brief.', 'web']);
  assert.equal(find(r.snapshots.next, OPT).p.tone, undefined, 'the next one is plain again');
  assert.equal(find(r.snapshots.next, { t: 'composer' }).p.value, '');
});

test('the Agents place: what needs you, what works, then the coding agents\' chats at rest; New chat with one of them', async () => {
  const { kidsSeed } = await import(TPL + 'test/harness-fixtures.mjs');
  const r = await run([
    place('agents'), { wait: 60 }, { snapshot: 's' },
    { tap: btn('Approve', 'Plan the users migration') }, { wait: 40 },
    { tap: { t: 'row', p: { title: 'Split the router' } } }, { wait: 40 }, { snapshot: 'chat' },
  ], { seed: kidsSeed() });
  const s = find(r.snapshots.s, { t: 'screen', p: { title: 'Agents' } });
  assert.deepEqual(all(s, { t: 'section' }).map((x) => x.p.title), ['Needs you', 'Working', 'Recent']);
  const w = find(s, row('Split the router'));
  assert.deepEqual([w.p.live, w.p.subtitle, w.p.text], ['agent', 'Run go vet ./...', 'Claude Code, in Refactor the API']);
  assert.deepEqual(all(w, { t: 'button' }).map((b) => b.p.label), ['Stop', 'Message', 'Cancel task']);
  assert.deepEqual(sent(r, 'POST', /\/runs\/27\/approve$/), [{ park: 'Xq3kid', option: 'approved' }], 'on the run that waits, its own option');
  assert.deepEqual(titles(r.snapshots.chat), ['Agents', 'Split the router'], 'back returns to the board');
  assert.deepEqual(all(find(s, { t: 'menu', p: { label: 'New chat with' } }), { t: 'button' }).map((b) => b.p.label), ['Claude Code', 'Codex']);
});

test('a conversation\'s own coding agents, from its details: they go as the board comes, and Back is the conversation', async () => {
  const { harnessSeed } = await import(TPL + 'test/harness-fixtures.mjs');
  // (none waits: while one does, the way to them is a button of the bar)
  const seed = harnessSeed(), one = seed.runs.find((x) => x.id === 27);
  Object.assign(one, { status: 'idle', pendingState: null, harness: { ...one.harness, pending: null, state: 'idle' } });
  const DETAILS = { t: 'sheet', p: { title: 'Details' } };
  const r = await run([
    { event: [{ t: 'screen', p: { title: 'Refactor the API' } }, 'title', {}] }, { wait: 20 }, { snapshot: 'details' },
    { tap: { t: 'button', has: 'Coding agents', in: DETAILS } }, { wait: 40 }, { snapshot: 'board' },
    { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 20 }, { snapshot: 'back' },
  ], { seed, state: { hash: 'c=25' } });
  assert.ok(find(r.snapshots.details, DETAILS));
  assert.deepEqual(titles(r.snapshots.board), ['Chats', 'Refactor the API', 'Coding agents']);
  assert.deepEqual([titles(r.snapshots.back), find(r.snapshots.back, DETAILS)], [['Chats', 'Refactor the API'], null]);
});

test('a filter whose rows are on their way: grey ones in the same list — another list would take the bar\'s title with it', async () => {
  const steps = [{ snapshot: 'all' }, chip('archived'), { wait: 40 }, { snapshot: 'then' }];
  const [slow, read] = await Promise.all([listSeed(NOW, { hang: ['archived=1'] }), listSeed(NOW)].map((seed) => run(steps, { seed: { ...seed, needs: [] } })));
  const list = (r, s) => find(find(r.snapshots[s], LIST), { t: 'list' });
  assert.equal(all(list(slow, 'then'), { t: 'skeleton' }).length, 7);
  assert.deepEqual(all(list(read, 'then'), { t: 'row' }).map((x) => x.p.title), ['Old price list', 'Test of the webhook']);
  assert.equal(all(list(read, 'then'), { t: 'skeleton' }).length, 0);
  for (const r of [slow, read]) assert.equal(list(r, 'then').k, list(r, 'all').k);
});

test('a restart comes back to where one was, however fast the kept list is there and however slow the drafts', async () => {
  const first = await run([{ wait: 1700 }]); // (a moment later the list is kept)
  const kept = first.store;
  assert.ok(kept && Object.keys(kept).length, 'the list is kept on the device');
  for (const drafts of [0, 60, 75, 200]) {
    const does = { ...PHONE, features: [...PHONE.features, 'toast', 'undo', 'haptic'] };
    const r = await runNative({ caps: does, store: kept, entry: TPL + 'native.js', state: { hash: 'proj', nav: [], tab: 'projects' }, steps: [{ wait: 260 }],
      data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: listSeed(NOW), storeSlow: { drafts } } });
    assert.equal(find(r.tree, { t: 'tabs' }).p.selected, 'projects', `drafts after ${drafts} ms`);
    const saved = r.messages.filter((m) => m.op === 'state').map((m) => m.state.tab);
    assert.deepEqual([...new Set(saved)], ['projects'], `no other place is saved meanwhile (${drafts} ms)`);
  }
});
