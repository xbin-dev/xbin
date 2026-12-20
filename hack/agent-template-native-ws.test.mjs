// hack/agent-template-native-ws.test.mjs — a workspace agent's native view
// (builtin-templates/agent/native.js → native/ws.js, D233) rendered in node
// against the web page's own fake backend (test/ws-stub.mjs WS_STUB, through
// test/ws-native-stub.mjs), with hack/xbn/node.mjs — xb-native's JSON target.
// The tests assert what a person gets: the agent's cards where the
// conversation made them, a request and a tile agent as nodes THE APP draws
// by xbind's id (never an Allow of the tile's own), the scope panel's staged
// ticks and what-if, a refused model change, the states that stop it, and
// what the view asks of the app's chrome. Every run must end with no runtime
// error and no warning diagnostic. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { fullCaps } from '../web/xb/vocab.js';
import { SESSIONS, FULL, EMPTY, CONVERSATION, CARDS, msg, call, fresh, now as NOW } from '../builtin-templates/agent/test/ws-stub.mjs';
import { W, refusalCard, summarisedLine, compactedFrom } from '../builtin-templates/agent/ws/words.js';
import { VIEWS, openView } from '../builtin-templates/agent/ws/dock.js';
import { PAGE_VIEWS } from '../web/agent-chrome-words.js';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;

// The apps played: one that shows the tile as the person's agent (the wire
// feature `agent`) on a phone or an iPad; one without the feature; and one
// from before vocabulary D233 (no card, connection, request or session, the
// chat family at its old revisions).
const app = (width = 'compact', agent = true) => { const c = fullCaps(); if (agent) c.features.push('agent'); c.width = width; return c; };
const PHONE = app();
const PAD = app('regular');
const BEFORE = (() => {
  const c = app('compact', false);
  for (const p of ['card', 'connection', 'request', 'session']) delete c.prims[p];
  Object.assign(c.prims, { transcript: 2, question: 1, plan: 1, composer: 1 });
  return c;
})();

const seedOf = (over = {}) => ({ sessions: fresh(SESSIONS), full: fresh(FULL), empty: fresh(EMPTY), ...over });
const talking = (over = {}) => seedOf({ cards: { 1: fresh(CARDS) }, views: { 1: fresh(CONVERSATION) }, ...over });

async function run(seed, steps = [], { caps = PHONE, data = {}, calls } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', steps: [{ wait: 300 }, ...steps],
    data: { now: NOW, self: 'xbin/wsagent', setup: TPL + 'test/ws-native-stub.mjs', seed, ...(calls !== undefined ? { calls } : {}), ...data } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  r.asked = r.messages.filter((m) => m.op === 'call' && m.what === 'agent').map((m) => m.args.msg);
  return r;
}

function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v))
    && (q.has == null || JSON.stringify(n.p || {}).includes(q.has));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const json = (tree) => JSON.stringify(tree);
const sent = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const labels = (tree, q) => all(tree.root, q).map((n) => n.p.label);

test('the conversation: the agent\'s cards where it made them, a request and a tile agent as the app\'s own nodes', async () => {
  const r = await run(talking());
  const t = r.tree;
  assert.equal(find(t, { t: 'screen' }).p.title, 'Main', 'the session in view names the screen');
  // the plan, in place of its call: numbered, each step tagged, and the line that says what go ahead does not approve
  const plan = find(t, { t: 'plan' });
  assert.equal(plan.p.numbered, true);
  assert.deepEqual(plan.p.entries.map((e) => e.status), ['completed', 'in_progress', 'in_progress', 'pending']);
  assert.deepEqual(plan.p.tags.map((x) => x.text), ['done', 'working', 'needs your OK', 'reads only']);
  assert.match(plan.p.meta, /you said go ahead/);
  // a request xbind holds is named by xbind's id and nothing else: the app draws it
  const reqs = all(t.root, { t: 'request', in: { t: 'transcript' } });
  // (a brief's start is its brief's card — one item a pending act, D250 — never a request node beside it)
  // (the one docked below is a quiet line in the transcript, D302: `docked`)
  assert.deepEqual(reqs.map((n) => n.p), [{ id: 'rq-12', kind: 'call', docked: true }]);
  // …and the one that waits, docked by the app above the composer where the input is (request rev 2, D302): its id, nothing else of it
  const at = kids(t);
  const docked = at.filter((n) => n.t === 'request');
  assert.deepEqual(docked.map((n) => n.p), [{ id: 'rq-12', kind: 'call', dock: true }]);
  assert.equal(at.indexOf(docked[0]) + 1, at.findIndex((n) => n.t === 'composer'), 'right before the composer');
  assert.deepEqual([...reqs, ...docked].map((n) => n.e || []), [[], []], 'a request node takes no event of the tile\'s');
  // a tile agent is xbind's session, by id — #8 (of no request or brief) where it started in time, #7 after the brief
  // whose start started it, which sits at the end of the turn that wrote it (D302: ws/place.js, the web's placing)
  assert.deepEqual(all(t.root, { t: 'session' }).map((n) => n.p), [{ id: 'ts-8', tile: 'sales/invoices' }, { id: 'ts-7', tile: 'sales/orders' }]);
  // the brief that started one, and xbin's refusal with the ways forward
  const brief = find(t, { t: 'card', p: { title: 'Brief for Orders’ agent' } });
  assert.equal(brief.p.badge, 'Started');
  assert.ok(all(brief, { t: 'text' }).some((x) => /^Its start: allowed once by you/.test(x.p.text || '')), 'the brief carries what came of its start');
  assert.equal(all(brief, { t: 'button' }).length, 0, 'a started brief has nothing left to press');
  const refusal = find(t, { t: 'card', p: { title: 'Ledger is blocked by a rule' } });
  assert.deepEqual(all(refusal, { t: 'button' }).map((b) => b.p.label), ['Change the model…', 'Open scope']);
  // the question: its choices as rows, "Something else" riding on them, a skip that is not an answer
  const q = find(t, { t: 'question' });
  assert.equal(q.p.style, 'rows');
  assert.deepEqual(q.p.other, { answer: 'other' });
  assert.deepEqual(q.p.schema.properties.answer.enum, ['The three with overdue invoices', 'Everyone with an open order']);
  assert.equal(q.p.schema.properties.other.title, W.somethingElse);
  assert.equal(q.p.skipLabel, W.skip);
  assert.equal(q.p.submitLabel, W.answer);
  // the message's "About …" chip, from what the backend resolved
  assert.equal(find(t, { t: 'message', p: { role: 'user' } }).p.sender, 'About Orders');
  // the composer: the question's choices as quick replies; the placeholder says what it waits on
  const c = find(t, { t: 'composer' });
  assert.equal(c.p.placeholder, W.placeholderQuestion);
  assert.deepEqual(c.p.replies.map((x) => x.label), ['The three with overdue invoices', 'Everyone with an open order']);
  assert.equal(find(t, { t: 'activity' }).p.text, '2 tile agents working');
  // nothing in the tree grants: no Allow, no Deny, no Resume, and never the vocabulary's own approval card
  assert.equal(find(t, { t: 'approval' }), null);
  for (const word of ['"Allow', '"Deny"', '"Resume"', '"Approve"']) assert.ok(!json(t).includes(word), `the view draws no ${word}`);
  // the app's button counts what waits: a request, a tile agent that asks, the agent's question
  assert.deepEqual(r.messages.filter((m) => m.op === 'meta').pop(), { op: 'meta', title: 'Workspace agent', badge: '3' });
});

test('a quick reply is the agent\'s suggestion: a tap fills the composer, and only Send sends it (D241)', async () => {
  const r = await run(talking(), [{ event: { k: { t: 'composer' }, type: 'reply', payload: { id: 'ask:1' } } }, { snapshot: 'filled' }]);
  assert.equal(sent(r, 'POST', /\/runs\/1\/message$/).length, 0, 'a tap sends nothing');
  assert.equal(find(r.snapshots.filled, { t: 'composer' }).p.value, 'Everyone with an open order', 'the composer holds it, to edit or send');
  const rs = await run(talking(), [{ event: { k: { t: 'composer' }, type: 'reply', payload: { id: 'ask:1' } } },
    { event: { k: { t: 'composer' }, type: 'send', payload: { value: 'Everyone with an open order, please' } } }]);
  const [m] = sent(rs, 'POST', /\/runs\/1\/message$/);
  assert.equal(JSON.parse(m.body).text, 'Everyone with an open order, please');
  const r2 = await run(talking(), [{ event: { k: { t: 'question' }, type: 'submit', payload: { content: { other: 'Only Acme' } } } }]);
  assert.equal(JSON.parse(sent(r2, 'POST', /\/message$/)[0].body).text, 'Only Acme');
  const r3 = await run(talking(), [{ event: { k: { t: 'question' }, type: 'skip', payload: {} } }]);
  assert.equal(JSON.parse(sent(r3, 'POST', /\/message$/)[0].body).text, W.skipSent, 'a skip says it is a skip, never a choice');
});

test('the empty state: what it can and can\'t do in three lines, starters that fill the composer', async () => {
  const r = await run(seedOf(), [{ snapshot: 'empty' }, { event: { k: { t: 'transcript' }, type: 'suggestion', payload: { id: '2' } } }]);
  const e = find(r.snapshots.empty, { t: 'transcript' }).p.empty;
  assert.equal(e.title, 'Ask for an outcome');
  assert.deepEqual(e.lists.map((l) => [l.title, l.items.length]), [['It can', 3], ['It can’t', 3]], 'three lines each on a phone');
  assert.deepEqual(e.suggestions.map((s) => s.kind), ['Fix', 'Ask', 'Change'], 'three starters on a phone');
  assert.equal((find(r.snapshots.empty, { t: 'transcript' }).c || []).length, 0, 'the slot shows only in a transcript with no rows');
  const c0 = find(r.snapshots.empty, { t: 'composer' });
  assert.equal(c0.p.placeholder, W.placeholder);
  assert.equal(c0.p.hint, EMPTY.hint, 'the standing hint, until the first message');
  // a starter fills; nothing is sent
  assert.equal(find(r.tree, { t: 'composer' }).p.value, 'Add ___ to Invoices');
  assert.equal(sent(r, 'POST', /\/message$/).length, 0);
  const pad = await run(seedOf(), [], { caps: PAD });
  const e2 = find(pad.tree, { t: 'transcript' }).p.empty;
  assert.equal(e2.suggestions.length, 4, 'four beside the work');
  assert.equal(e2.lists[0].items.length, 5, 'its four, and the web its person approves page by page (D239)');
  assert.equal(find(pad.tree, { t: 'connection' }).p.connected, '3 tiles in 2 orgs, web', 'the whole line where there is room, the web on it (D239)');
});

test('paused: no banner of its own (the app\'s bar says it, with Resume), the draft kept in a read-only composer', async () => {
  const state = { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: false }, models: { default: 'hosted/big', models: [] } };
  const t = talking({ state });
  const paused = { ...state, delegation: { workspace: true, paused: true, pausedAt: new Date(NOW - 60e3).toISOString() } };
  const r = await run(t, [{ input: [{ t: 'composer' }, 'tell me what changed'] }, { call: ['seed', { state: paused }] },
    { call: ['event', { type: 'delegate', data: { op: 'state', user: 'ana' } }] }, { wait: 400 }]);
  assert.equal(find(r.tree, { t: 'notice', has: 'Paused by you' }), null, 'one place says it is paused: the app\'s bar');
  const c = find(r.tree, { t: 'composer' });
  assert.ok(c, 'the composer stays, with the words in it');
  assert.equal(c.p.value, 'tell me what changed');
  assert.equal(c.p.disabled, true, 'read-only: nothing can be sent while paused');
  assert.equal(c.p.placeholder, W.paused);
  assert.ok(!labels(r.tree, { t: 'button' }).some((l) => /resume/i.test(l)), 'no Resume of the tile\'s own');
});

test('a used-up quota and a turned-off workspace hold the composer, in words', async () => {
  const resets = new Date(NOW + 3600e3).toISOString();
  const quota = { stopped: true, quota: 'user.tokensPerDay', limitWords: 'your 2M tokens for today', resets, raise: 'a workspace admin' };
  const r = await run(talking({ state: { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: false }, models: { models: [] }, quota } }));
  assert.ok(find(r.tree, { t: 'notice', p: { title: 'Today’s limit is used up.' } }));
  const c = find(r.tree, { t: 'composer' });
  assert.equal(c.p.disabled, true);
  assert.match(c.p.placeholder, /^Sending resumes at \d\d:\d\d$/);
  const off = await run(talking({ state: { user: 'ana', mode: 'workspace', delegation: { workspace: false, paused: false }, models: { models: [] } } }));
  assert.ok(find(off.tree, { t: 'notice', p: { title: 'Turned off for this workspace.' } }));
  assert.equal(find(off.tree, { t: 'composer' }).p.disabled, true);
});

test('no connection: the banner after a while, the draft kept and not sent', async () => {
  const r = await run(talking(), [{ call: ['drop', true] }, { call: ['push', { type: 'ping' }] }, { wait: 9000 },
    { input: [{ t: 'composer' }, 'while offline'] }, { event: { k: { t: 'composer' }, type: 'send', payload: { value: 'while offline' } } }, { wait: 100 }]);
  assert.ok(find(r.tree, { t: 'notice', p: { title: 'Can’t reach the workspace.' } }), 'the banner');
  const c = find(r.tree, { t: 'composer' });
  assert.equal(c.p.hint, W.keptOffline);
  assert.equal(c.p.disabled, false, 'the draft can still be written');
  assert.equal(sent(r, 'POST', /\/message$/).length, 0, 'nothing is queued behind the person\'s back');
  assert.ok(labels(r.tree, { t: 'button' }).includes('Try now'));
});

test('the scope panel: totals, orgs unfolding to tiles in their four states, ticks staged until Apply', async () => {
  const r = await run(talking(), [{ event: { k: { t: 'connection' }, type: 'tap' } }, { snapshot: 'open' },
    { tap: { t: 'row', p: { title: 'Price list' } } }, { snapshot: 'staged' }, { tap: { t: 'button', p: { label: 'Apply' } } }, { wait: 200 }]);
  const sheet = find(r.snapshots.open, { t: 'sheet' });
  assert.equal(sheet.p.open, true);
  const rows = (title) => find(sheet, { t: 'row', p: { title } });
  assert.deepEqual(['Connected', 'Hidden by you', 'Blocked', 'No access'].map((x) => rows(x).p.detail), ['3', '1', '2', '0']);
  assert.equal(rows('big').p.detail, 'Change…');
  const sales = find(sheet, { t: 'section', p: { title: 'Sales' } });
  assert.equal(sales.p.badge, '2 of 3');
  assert.equal(find(sales, { t: 'row', p: { title: 'All of Sales' } }).p.icon, 'minus-square', 'a mixed box: some of its tiles');
  assert.equal(rows('Orders').p.icon, 'check-square');
  assert.deepEqual([rows('Price list').p.icon, rows('Price list').p.detail], ['square', 'hidden by you']);
  // blocked stays blocked whatever is ticked: its row is disabled, the org's sentence is said once
  assert.deepEqual([rows('Ledger').p.detail, rows('Ledger').p.disabled, rows('Ledger').p.icon], ['blocked', true, 'lock']);
  const finance = find(sheet, { t: 'section', p: { title: 'Finance' } });
  assert.equal(all(finance, { t: 'notice' }).length, 1);
  assert.match(find(finance, { t: 'notice' }).p.text, /^Finance allows private models only \(pinned by a workspace admin\)\.$/);
  assert.match(rows('Supplier portal').p.subtitle, /by its share apps\/\*/);
  assert.equal(find(sheet, { t: 'text', has: 'not a permission' }).p.text, W.scopeFoot);
  assert.equal(find(sheet, { t: 'button', p: { label: 'Apply' } }).p.disabled, true, 'nothing staged yet');
  assert.equal(find(sheet, { t: 'toolbar' }).p.place, 'bottom', 'Apply and Cancel where the thumb is');
  // a tick is staged…
  const st = find(r.snapshots.staged, { t: 'sheet' });
  assert.equal(find(st, { t: 'row', p: { title: 'Price list' } }).p.icon, 'check-square');
  assert.equal(find(st, { t: 'button', p: { label: 'Apply' } }).p.disabled, false);
  assert.equal(sent(r, 'PATCH', /\/ws\/sessions\/1$/).length, 1, '…and sent only by Apply');
  // every allowed tile ticked is "everything the rules allow": null
  assert.deepEqual(JSON.parse(sent(r, 'PATCH', /\/ws\/sessions\/1$/)[0].body), { scope: null });
  assert.equal(find(r.tree, { t: 'sheet' }), null, 'applied: the panel closes');
});

test('a model change: the what-if first, then the switch; one the conversation\'s data refuses offers a new session', async () => {
  const state = { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: false }, models: { default: 'hosted/big',
    models: [{ id: 'hosted/big', name: 'big', where: 'hosted' }, { id: 'local/llama', name: 'local-llama', private: true, where: 'your organisation’s own server' }] } };
  const whatIf = { 'local/llama': { backend: { model: 'local/llama', connects: 2, disconnects: 0, allowed: true, counts: { summary: '5 tiles in 3 orgs connected, 1 not connected' } },
    full: { model: { upstream: 'local', model: 'llama', private: true }, connect: [{ tile: 'finance/ledger', name: 'Ledger' }, { tile: 'apps/supplier', name: 'Supplier portal' }], disconnect: [] } } };
  const steps = [{ event: { k: { t: 'connection' }, type: 'model' } }, { tap: { t: 'row', p: { title: 'local-llama' } } }, { wait: 100 }, { snapshot: 'whatif' },
    { tap: { t: 'button', p: { label: 'Switch model' } } }, { wait: 200 }];
  const r = await run(talking({ state, whatIf }), steps);
  const w = find(r.snapshots.whatif, { t: 'sheet' });
  assert.ok(find(w, { t: 'section', p: { title: 'If you switch to llama (private)' } }));
  assert.deepEqual([find(w, { t: 'row', p: { title: 'Connects 2 tiles' } }).p.subtitle, !!find(w, { t: 'row', p: { title: 'Disconnects none' } })], ['Ledger, Supplier portal', true]);
  assert.ok(find(w, { t: 'text', p: { text: '5 tiles in 3 orgs connected, 1 not connected' } }));
  assert.equal(sent(r, 'PATCH', /\/ws\/sessions\/1$/).filter((c) => JSON.parse(c.body).model === 'local/llama').length, 1);
  // refused: the conversation holds data the model may not see
  const no = await run(talking({ state, whatIf, taint: ['local/llama'] }), [...steps, { snapshot: 'refused' }, { tap: { t: 'button', p: { label: 'Start a new session on llama' } } }, { wait: 200 }]);
  const x = find(no.snapshots.refused, { t: 'sheet' });
  assert.equal(find(x, { t: 'screen' }).p.title, 'This session can’t move to llama');
  assert.deepEqual(all(x, { t: 'button' }).map((b) => [b.p.label, b.p.role]), [['Start a new session on llama', 'primary'], ['Stay on big', undefined]]);
  assert.deepEqual(JSON.parse(sent(no, 'POST', /\/ws\/sessions$/).pop().body), { from: 1, model: 'local/llama' });
});

test('the context chip: what the app says the view was opened about, sent with the next message only', async () => {
  const about = { type: 'xbin:agent-context', tile: 'sales/orders' };
  const r = await run(talking(), [{ call: ['agent', about] }, { snapshot: 'chip' }, { event: { k: { t: 'composer' }, type: 'send', payload: { value: 'why is it slow?' } } }, { wait: 100 }]);
  assert.deepEqual(find(r.snapshots.chip, { t: 'composer' }).p.context, [{ id: 'about', label: 'About Orders', icon: 'box' }]);
  assert.deepEqual(JSON.parse(sent(r, 'POST', /\/runs\/1\/message$/)[0].body).context, { tile: 'sales/orders' });
  assert.equal(find(r.tree, { t: 'composer' }).p.context, undefined, 'the next message only');
  // a tile this session isn't connected to says so, and its tap opens the scope panel
  const not = await run(talking(), [{ call: ['agent', { type: 'xbin:agent-context', tile: 'finance/ledger' }] }, { snapshot: 'chip' },
    { event: { k: { t: 'composer' }, type: 'context', payload: { id: 'about' } } }, { snapshot: 'scope' }, { event: { k: { t: 'sheet' }, type: 'dismiss' } },
    { event: { k: { t: 'composer' }, type: 'remove-context', payload: { id: 'about' } } }]);
  assert.deepEqual(find(not.snapshots.chip, { t: 'composer' }).p.context, [{ id: 'about', label: 'About Ledger — not connected', icon: 'box', tone: 'warn' }]);
  assert.ok(find(not.snapshots.scope, { t: 'sheet' }));
  assert.equal(find(not.tree, { t: 'composer' }).p.context, undefined, 'one tap removes it');
  // the address the app opens the view with says the same
  const linked = await run(talking(), [], { data: { hash: 'about=people/calendar' } });
  assert.equal(find(linked.tree, { t: 'composer' }).p.context[0].label, 'About Team calendar');
  // anything else from the chrome is not a context
  const junk = await run(talking(), [{ call: ['agent', { type: 'xbin:agent-open-request', id: 'rq-12' }] }, { call: ['agent', { type: 'xbin:agent-context', tile: '../etc' }] }]);
  assert.equal(find(junk.tree, { t: 'composer' }).p.context, undefined);
});

test('a notification\'s conversation (D347): the address c=<id> opens the view on it, the app\'s word switches to it, one that is gone opens the sessions', async () => {
  const views = (r) => sent(r, 'GET', /\/runs\/\d+\/view/).map((c) => +/\/runs\/(\d+)\//.exec(c.url)[1]);
  const prefs = (r) => sent(r, 'PUT', /\/ws\/prefs$/).map((c) => JSON.parse(c.body).lastSession);
  // opened on it (the push link's own fragment): the first session shown, the last one never read
  const opened = await run(talking(), [], { data: { hash: 'c=2' } });
  assert.ok(views(opened).length > 0 && views(opened).every((id) => id === 2), JSON.stringify(views(opened)));
  assert.deepEqual(prefs(opened), [2]);
  // the app's word while the view is up: as a pick does
  const said = await run(talking(), [{ call: ['agent', { type: 'xbin:agent-conversation', id: '2' }] }, { wait: 200 }]);
  assert.deepEqual(prefs(said), [1, 2]);
  // gone: the list read again, nothing switched, the sessions shown with the reason
  const gone = await run(talking(), [{ call: ['agent', { type: 'xbin:agent-conversation', id: '99' }] }, { wait: 200 }]);
  assert.deepEqual(prefs(gone), [1]);
  assert.equal(sent(gone, 'GET', /\/ws\/sessions$/).length, 2, 'read again before it is called gone');
  assert.ok(json(gone.tree).includes('The conversation that notification was about is gone'), 'the reason, where the sessions are');
});

// a brief that waits, a redirect that waits
const briefSeed = () => {
  const cards = fresh(CARDS);
  cards.briefs[0].state = 'draft';
  cards.requests = []; cards.agents = []; cards.ask = null;
  const view = { messages: [msg(1, 'user', 'Add a CSV export to Orders.'), msg(2, 'assistant', '', { toolCalls: [call('b1', 'tile_agent_brief', { tile: 'sales/orders' })] }),
    msg(3, 'tool', 'Brief 4 is in front of your person.', { toolCallId: 'b1', name: 'tile_agent_brief' })] };
  return seedOf({ cards: { 1: cards }, views: { 1: view } });
};

// the view tells the app the conversation on screen (xbin:agent-waits' run, D355): kept apart where a test counts asks
const notWaits = (m) => m.type !== 'xbin:agent-waits';

test('the brief: editable, and its one button files the start and asks the app to show it — never an Allow', async () => {
  const r = await run(briefSeed(), [{ snapshot: 'brief' }, { tap: { t: 'button', p: { label: 'Edit' } } }, { snapshot: 'editing' },
    { input: [{ t: 'field', p: { label: 'Goal' } }, 'Export as CSV and XLSX'] }, { tap: { t: 'button', p: { label: 'Save' } } }, { wait: 100 },
    { tap: { t: 'button', p: { label: 'Review and start…' } } }, { wait: 100 }]);
  const card = find(r.snapshots.brief, { t: 'card', p: { title: 'Brief for Orders’ agent' } });
  assert.deepEqual(all(card, { t: 'button' }).map((b) => [b.p.label, b.p.role]), [['Review and start…', 'primary'], ['Edit', 'plain']]);
  assert.match(card.p.note, /It asks you before it acts, so what your agent sends it later goes straight to it/);
  // what it will run on, from xbind: each fact its own element (D250), never one line joined with "·"
  assert.ok(find(card, { t: 'text', p: { text: 'Claude Code' } }) && find(card, { t: 'text', p: { text: 'asks before acting' } }), 'what it will run on, from xbind');
  assert.ok(!JSON.stringify(card).includes('·'), 'no "·" on the brief');
  assert.deepEqual(all(find(r.snapshots.editing, { t: 'card', p: { title: 'Brief for Orders’ agent' } }), { t: 'field' }).map((f) => [f.p.label, f.p.kind]), [['Goal', 'multiline'], ['Done when', 'multiline'], ['Leave alone', 'multiline'], ['Check by', 'multiline']]);
  assert.equal(JSON.parse(sent(r, 'PUT', /\/briefs\/4$/)[0].body).goal, 'Export as CSV and XLSX');
  assert.equal(sent(r, 'POST', /\/briefs\/4\/start$/).length, 1);
  assert.deepEqual(r.asked.filter(notWaits), [{ type: 'xbin:agent-open-request', id: 'rq-brief-4' }], 'the app opens xbind\'s request by its id');
  // the conversation on screen, told once (D355: the shield's Diagnose context opens on it) — nothing else of the view
  assert.deepEqual(r.asked.filter((m) => !notWaits(m)), [{ type: 'xbin:agent-waits', ids: [], busy: false, draft: false, turn: [], run: 1 }]);
  assert.equal(find(r.snapshots.brief, { t: 'composer' }).p.placeholder, W.placeholderBrief);
});

test('what the view asks of the app\'s chrome: its panels, a redirect\'s hand-off — and says so where the app has none', async () => {
  const cards = { requests: [], agents: [], briefs: [], plan: [], refusals: [], ask: { callId: 'a1', kind: 'redirect', question: 'That is a change to code.', tile: 'sales/orders' } };
  const view = { messages: [msg(1, 'user', 'change line 40 in export.go'), msg(2, 'assistant', '', { toolCalls: [call('a1', 'ask_user', { question: 'That is a change to code.', kind: 'redirect', tile: 'sales/orders' })] }),
    msg(3, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'a1', name: 'ask_user' })] };
  const seed = () => seedOf({ cards: { 1: fresh(cards) }, views: { 1: fresh(view) } });
  const steps = [{ tap: { t: 'button', p: { label: 'Approvals' } } }, { tap: { t: 'button', p: { label: 'What my agent did' } } }, { tap: { t: 'button', p: { label: W.needsYou } } },
    { tap: { t: 'button', p: { label: 'Hand this to Orders’ own agent' } } }];
  const r = await run(seed(), steps);
  assert.deepEqual(r.asked.filter(notWaits), [{ type: 'xbin:agent-open', view: 'approvals' }, { type: 'xbin:agent-open', view: 'activity' }, { type: 'xbin:agent-open', view: 'needs' },
    { type: 'xbin:open-session', session: 'new', tile: 'sales/orders', draft: 'change line 40 in export.go' }]);
  // the views the chrome takes (web/agent-chrome-words.js PAGE_VIEWS): never Preferences — those are the app's own
  assert.deepEqual([...VIEWS].sort(), [...PAGE_VIEWS].sort());
  assert.equal(openView('prefs'), null);
  const card = find(r.tree, { t: 'card', has: 'doesn’t open or edit code' });
  assert.deepEqual(all(card, { t: 'button' }).map((b) => b.p.label), ['Hand this to Orders’ own agent', 'Tell me the outcome instead']);
  // the ⋯ menu never pauses or resumes: those are the app's
  const menu = labels(r.tree, { t: 'button', in: { t: 'menu' } });
  assert.deepEqual(menu, ['Sessions', 'New session…', 'Scope…', 'Notebook', W.whatCanItDo, W.needsYou, 'Approvals', 'What my agent did']);
  assert.ok(!json(r.tree).includes('Preferences'), 'Preferences live in the app\'s own shield menu');
  // an app that doesn't show the tile as an agent has no chrome to ask: nothing is sent, and the view says why
  const no = await run(seed(), [steps[0]], { caps: app('compact', false) });
  assert.deepEqual(no.asked, []);
  assert.ok(find(no.tree, { t: 'notice', p: { text: W.needsApp } }));
});

test('sessions: Main first, the others with their scope and status; New session…, a switch, Older folded', async () => {
  const r = await run(talking(), [{ tap: { t: 'button', p: { label: 'Sessions' } } }, { snapshot: 'list' }, { tap: { t: 'row', p: { title: 'Month-end' } } }, { wait: 200 }, { snapshot: 'switched' },
    { tap: { t: 'button', p: { label: 'New session…' }, in: { t: 'menu' } } }, { wait: 200 }]);
  const sheet = find(r.snapshots.list, { t: 'sheet' });
  const rows = all(find(sheet, { t: 'section' }), { t: 'row' });
  assert.deepEqual(rows.map((x) => x.p.title), ['Main', 'Month-end']);
  assert.deepEqual(all(find(sheet, { t: 'section', p: { title: 'Older (1)' } }), { t: 'row' }).map((x) => x.p.title), ['Leave tracker idea']);
  assert.deepEqual([rows[0].p.subtitle, rows[0].p.selected, rows[0].p.badge], ['waiting for you, 3 tiles, 2 orgs, big', true, 'always here']);
  assert.deepEqual(all(rows[0], { t: 'button', in: { t: 'actions' } }).map((b) => b.p.label), ['Rename'], 'Main is renamed, never archived');
  assert.deepEqual(all(rows[1], { t: 'button', in: { t: 'actions' } }).map((b) => b.p.label), ['Rename', 'Archive']);
  assert.deepEqual([find(sheet, { t: 'section', p: { title: 'Older (1)' } }).p.collapsed, find(sheet, { t: 'text', has: 'starts empty' }).p.text], [true, W.sessionsFoot]);
  assert.equal(find(r.snapshots.switched, { t: 'screen' }).p.title, 'Month-end');
  assert.equal(find(r.snapshots.switched, { t: 'sheet' }), null);
  assert.deepEqual(JSON.parse(sent(r, 'POST', /\/ws\/sessions$/).pop().body), { from: 2 }, 'a new session copies the scope and model of the one in view');
});

test('the notebook: every page listed, one a session may not read closed with the reason; read, edit, add', async () => {
  const pages = [{ slug: 'preferences', title: 'How Ana likes things done', summary: 'Reports in bullet points', body: '- bullets\n- no email without asking', version: 2, updatedBy: 'agent', updatedMs: NOW - 86400e3, orgs: [] },
    { slug: 'ledger', title: 'Ledger notes', version: 1, orgs: ['Finance'], locked: true, lockedWhy: 'Not available in this session: Finance isn’t connected.' }];
  const r = await run(talking({ pages }), [{ tap: { t: 'button', p: { label: 'Notebook' } } }, { wait: 100 }, { snapshot: 'list' },
    { tap: { t: 'row', p: { title: 'How Ana likes things done' } } }, { wait: 100 }, { snapshot: 'page' }, { tap: { t: 'button', p: { label: 'Edit' } } },
    { input: [{ t: 'field', p: { label: 'Text' } }, '- bullets only'] }, { tap: { t: 'button', p: { label: 'Save' } } }, { wait: 100 },
    { event: { k: { t: 'nav' }, type: 'pop', payload: { depth: 1 } } }, { wait: 100 }]);
  const list = find(r.snapshots.list, { t: 'nav' }).c[1];
  assert.equal(list.p.title, 'Notebook');
  const [mine, closed] = all(list, { t: 'row' });
  assert.deepEqual([mine.p.badge, mine.p.nav, closed.p.badge, closed.p.disabled, closed.p.icon, closed.p.subtitle], ['yours', true, 'Finance', true, 'lock', 'Not available in this session: Finance isn’t connected.']);
  assert.equal(find(list, { t: 'text', has: 'forget' }).p.text, W.notebookFoot);
  const page = find(r.snapshots.page, { t: 'nav' }).c[2];
  assert.equal(page.p.title, 'How Ana likes things done');
  assert.ok(find(page, { t: 'markdown' }));
  assert.deepEqual(find(page, { t: 'button', p: { label: 'Delete' } }).p.confirm, { title: 'Delete this page?', message: 'The agent forgets it; its history is kept.', label: 'Delete', destructive: true });
  assert.deepEqual(JSON.parse(sent(r, 'PUT', /\/ws\/notebook\/preferences$/)[0].body), { title: 'How Ana likes things done', body: '- bullets only', base: 2 });
  assert.equal(find(r.tree, { t: 'nav' }).c.length, 1, 'back to the conversation');
});

test('"What can it do?" shows the lists again; a starter there fills the composer and closes it', async () => {
  const r = await run(talking(), [{ tap: { t: 'button', p: { label: W.whatCanItDo }, in: { t: 'menu' } } }, { wait: 100 }, { snapshot: 'can' },
    { tap: { t: 'row', p: { title: 'What does Orders do, and who can use it?' } } }]);
  const sheet = find(r.snapshots.can, { t: 'sheet' });
  assert.equal(all(find(sheet, { t: 'section', p: { title: 'It can’t' } }), { t: 'row' }).length, 4);
  assert.equal(find(r.tree, { t: 'sheet' }), null);
  assert.equal(find(r.tree, { t: 'composer' }).p.value, 'What does Orders do, and who can use it?');
});

test('an app from before these nodes still gets a native view: every addition has a fallback it can draw', async () => {
  const r = await run(talking(), [], { caps: BEFORE });
  const t = r.tree;
  for (const prim of ['card', 'connection', 'request', 'session']) assert.equal(find(t, { t: prim }), null, `no ${prim}`);
  // a request it can't review says so; a decided one is words; a tile agent is named
  assert.deepEqual(find(t, { t: 'notice', p: { title: W.updateToReview } }).p.text, 'Rebuild the order links on the 38 open invoices');
  assert.ok(find(t, { t: 'markdown', has: 'Its start: allowed once by you' }), 'what came of the brief\'s start, on its card');
  assert.ok(find(t, { t: 'notice', has: 'Orders (Claude Code) — working' }));
  assert.ok(find(t, { t: 'notice', has: 'Invoices (Claude Code) — waiting for you' }));
  // the plan's tags ride in its lines; the question is the rev-1 form; cards are words
  assert.equal(find(t, { t: 'plan' }).p.entries[3].text, '4. Check both and report back — reads only');
  assert.equal(find(t, { t: 'plan' }).p.tags, undefined);
  assert.deepEqual([find(t, { t: 'question' }).p.style, find(t, { t: 'question' }).p.schema.properties.answer.title], [undefined, 'Choose']);
  assert.ok(find(t, { t: 'markdown', has: 'Ledger is blocked by a rule' }));
  // the connection line is a badge in the bar, the web its own beside it; replies and the cards' buttons are the composer's chips
  assert.deepEqual(all(t.root || t, { t: 'badge', in: { t: 'toolbar' } }).map((b) => b.p.text), ['3 tiles in 2 orgs connected, 3 not connected', 'web']);
  const c = find(t, { t: 'composer' });
  assert.deepEqual([c.p.replies, c.p.context, c.p.hint], [undefined, undefined, undefined]);
  const chips = all(c, { t: 'button' }).map((b) => b.p.label);
  for (const x of ['Everyone with an open order', 'Change the model…', 'Open scope']) assert.ok(chips.includes(x), `${x} is a chip`);
  // the empty state without the slot: its words, the starters as chips
  const e = await run(seedOf(), [], { caps: BEFORE });
  assert.ok(find(e.tree, { t: 'text', p: { text: 'Ask for an outcome' } }));
  assert.ok(find(e.tree, { t: 'markdown', has: 'It can' }));
  assert.ok(all(find(e.tree, { t: 'composer' }), { t: 'button' }).map((b) => b.p.label).includes('Add ___ to Invoices'));
});

test('xbind\'s own events read the cards again: a request decided elsewhere settles here', async () => {
  const cards = fresh(CARDS);
  const decided = fresh(CARDS);
  decided.requests[0] = { ...decided.requests[0], state: 'denied', by: 'person', decidedMs: NOW };
  const r = await run(talking({ cards: { 1: cards } }), [{ call: ['seed', { cards: { 1: decided } }] }, { call: ['event', { type: 'delegate', data: { op: 'request', id: 'rq-12' } }] }, { wait: 400 }]);
  assert.equal(sent(r, 'GET', /\/ws\/sessions\/1\/cards$/).length, 2, 'read again');
  assert.deepEqual(r.messages.filter((m) => m.op === 'meta').pop().badge, '2', 'one thing less waits');
});

test('a normal instance is asked nothing and loads the template\'s own view', async () => {
  const r = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: {} } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  const calls = (r.extra && r.extra.calls) || [];
  assert.equal(calls.filter((c) => /\/ws\//.test(c.url)).length, 0, 'no /ws/ route is asked of a tile');
  assert.ok(find(r.tree, { t: 'button', p: { label: 'New chat' } }));
});

// ---- the agent's switch, a held session, the notebook's marks, xbin's refusals, a call no card replaces --------------

const NO_AGENT = 'You haven’t been given a workspace agent. An admin chooses who has one: Admin → People → access, or the workspace agent’s set-up in the dock.';
const HELD_AGENT = 'Your agent is held on this xbin, and does nothing until that is cleared. An admin can see why and clear it: Admin → Runtime, or the workspace agent’s dock.';
const OFF_SEND = `${NO_AGENT} Nothing was sent to the agent or its model. Your message is still in the message box: send it again once it runs.`;
const offSeed = (over = {}) => talking({ offAnswer: { error: OFF_SEND, code: 'agent-off', refusal: 'no-agent', kept: true }, ...over });
const kids = (tree) => find(tree, { t: 'screen' }).c || [];

test('a switched-off agent: the refused message stays in the box, unsent, the reason at the composer, the switch\'s line in the transcript', async () => {
  const words = 'Which invoices are overdue?';
  // the app reports the send alone (no keystrokes before it): the box is controlled, so what stays is the tile's value
  const r = await run(offSeed(), [{ event: { k: { t: 'composer' }, type: 'send', payload: { value: words } } }, { wait: 300 }]);
  assert.equal(sent(r, 'POST', /\/runs\/1\/message$/).length, 1);
  const c = find(r.tree, { t: 'composer' });
  assert.equal(c.p.value, words, 'the words are still the composer\'s value after @send');
  assert.equal(c.p.disabled, false, 'and can be sent again');
  // the backend's sentence right at the composer, as a warning
  const at = kids(r.tree).filter((n) => !(n.t === 'request' && n.p.dock)); // (what waits docks between them, D302)
  const i = at.findIndex((n) => n.t === 'composer');
  assert.deepEqual([at[i - 1].t, at[i - 1].p.tone, at[i - 1].p.text], ['notice', 'warn', OFF_SEND]);
  // the step of kind off: which switch, who changes it and where — drawn, warn, with the pause glyph
  const step = find(r.tree, { t: 'step', in: { t: 'transcript' }, p: { text: OFF_SEND } });
  assert.deepEqual([step.p.glyph, step.p.tone], ['‖', 'warn']);
  assert.ok(sent(r, 'GET', /\/ws\/state$/).length >= 2 && sent(r, 'GET', /\/ws\/empty/).length >= 2, 'the state and the empty state read again');
  // typed first, then sent: the same
  const typed = await run(offSeed(), [{ input: [{ t: 'composer' }, words] }, { event: { k: { t: 'composer' }, type: 'send', payload: { value: words } } }, { wait: 300 }]);
  assert.equal(find(typed.tree, { t: 'composer' }).p.value, words);
  // a message the backend took clears the box
  const ok = await run(talking(), [{ event: { k: { t: 'composer' }, type: 'send', payload: { value: words } } }, { wait: 300 }]);
  assert.equal(find(ok.tree, { t: 'composer' }).p.value, '');
});

test('the empty state of an agent that can\'t act: the switch\'s sentence, nothing it could do, no starters', async () => {
  const empty = { ...fresh(EMPTY), off: 'no-agent', line: NO_AGENT, can: [], starters: [] };
  const r = await run(seedOf({ empty }));
  assert.deepEqual(find(r.tree, { t: 'transcript' }).p.empty, { title: 'Ask for an outcome', text: NO_AGENT });
  assert.equal(find(r.tree, { t: 'notice', p: { title: W.offTitle['no-agent'] } }), null, 'the empty state says it: no banner as well');
  const old = await run(seedOf({ empty }), [], { caps: BEFORE });
  assert.ok(find(old.tree, { t: 'text', p: { text: NO_AGENT } }));
  assert.equal(find(old.tree, { t: 'markdown', has: 'It can' }), null);
  assert.deepEqual(all(find(old.tree, { t: 'composer' }), { t: 'button' }), [], 'no starters as chips');
  // "What can it do?" says the same
  const can = await run(seedOf({ empty }), [{ tap: { t: 'button', p: { label: W.whatCanItDo }, in: { t: 'menu' } } }, { wait: 100 }]);
  const sheet = find(can.tree, { t: 'sheet' });
  assert.equal(find(sheet, { t: 'section' }).p.footer, NO_AGENT);
  assert.equal(find(sheet, { t: 'row' }), null);
  // a conversation with rows: the switch as a banner, in the backend's words — no agent given, or the agent held here
  for (const [off, line] of [['no-agent', NO_AGENT], ['held', HELD_AGENT]]) {
    const t = await run(talking({ empty: { ...fresh(EMPTY), off, line, can: [], starters: [] } }));
    assert.equal(find(t.tree, { t: 'notice', p: { title: W.offTitle[off] } }).p.text, line, off);
  }
});

test('a held session: why, its two ways forward, and the list marks it', async () => {
  const held = () => { const s = fresh(SESSIONS); s[0].held = { code: 'model_taint', model: 'hosted/big', orgs: ['Sales'], reason: 'Sales allows private models only', offer: { model: 'hosted/big-1', newSession: { model: 'hosted/big' } } }; return s; };
  const r = await run(talking({ sessions: held() }), [{ snapshot: 'held' }, { tap: { t: 'button', p: { label: 'Move back to big-1' } } }, { wait: 200 }]);
  const n = find(r.snapshots.held, { t: 'notice', p: { title: 'This session can’t go on on big.' } });
  assert.equal(n.p.tone, 'danger');
  assert.equal(n.p.text, 'It holds data from Sales, and Sales allows private models only. Nothing is read, changed or sent to a model in it until it moves.');
  const at = kids(r.snapshots.held);
  const row = at[at.indexOf(at.find((x) => x.p && x.p.title === 'This session can’t go on on big.')) + 1];
  assert.deepEqual([row.t, ...all(row, { t: 'button' }).map((b) => [b.p.label, b.p.role])], ['stack', ['Move back to big-1', 'primary'], ['New session on big', 'plain']]);
  assert.deepEqual(JSON.parse(sent(r, 'PATCH', /\/ws\/sessions\/1$/)[0].body), { model: 'hosted/big-1' });
  assert.equal(find(r.tree, { t: 'notice', has: 'can’t go on' }), null, 'moved: the banner goes');
  const fresh2 = await run(talking({ sessions: held() }), [{ tap: { t: 'button', p: { label: 'New session on big' } } }, { wait: 200 }]);
  assert.deepEqual(JSON.parse(sent(fresh2, 'POST', /\/ws\/sessions$/).pop().body), { from: 1, model: 'hosted/big' });
  // a move xbin refuses: its words in the banner
  const no = await run(talking({ sessions: held(), taint: ['hosted/big-1'] }), [{ tap: { t: 'button', p: { label: 'Move back to big-1' } } }, { wait: 200 }]);
  assert.match(find(no.tree, { t: 'notice', p: { title: 'This session can’t go on on big.' } }).p.text, /until it moves\. refused$/);
  // the sessions list marks it
  const list = await run(talking({ sessions: held() }), [{ tap: { t: 'button', p: { label: 'Sessions' } } }]);
  const main = find(find(list.tree, { t: 'sheet' }), { t: 'row', p: { title: 'Main' } });
  assert.deepEqual([main.p.subtitle.split(', ')[0], main.p.icon, main.p.tone], ['held: can’t go on on big', 'lock', 'danger']);
});

test('the notebook: a marked page says what its marks mean; nothing clears them', async () => {
  const pages = [{ slug: 'q3', title: 'Q3 numbers', body: 'From the ledger', version: 1, orgs: ['Finance'], updatedBy: 'agent', updatedMs: NOW }];
  const r = await run(talking({ pages }), [{ tap: { t: 'button', p: { label: 'Notebook' } } }, { wait: 100 }, { tap: { t: 'row', p: { title: 'Q3 numbers' } } }, { wait: 100 }]);
  const page = find(r.tree, { t: 'nav' }).c[2];
  assert.ok(find(page, { t: 'text', p: { text: W.marksNote(['Finance']) } }));
  assert.deepEqual(all(page, { t: 'button', in: { t: 'menu' } }).map((b) => b.p.label), ['Delete']);
  assert.ok(!json(r.tree).includes('Clear'), 'no way to clear the marks');
});

// xbin's refusals of the review's round: each card in refusalCard's own words (the web's module)
const REFUSALS = [
  { id: 1, callId: 'r1', tool: 'tile_agent_message', kind: 'brief-taint', reason: 'Sales allows private models only', tile: 'sales/orders' },
  { id: 2, callId: 'r2', tool: 'tile_agent_message', kind: 'mode', reason: 'Ana switched it to a mode that acts without asking', tile: 'sales/orders' },
  { id: 3, callId: 'r3', tool: 'tile_agent_message', kind: 'command', reason: '', tile: 'sales/orders' },
  { id: 4, callId: 'r4', tool: 'workspace_map', kind: 'no-agent', reason: '', tile: '' },
  { id: 5, callId: 'r5', tool: 'workspace_map', kind: 'held', reason: '', tile: '' },
];
const refusedSeed = () => {
  const cards = { requests: [], agents: [], briefs: [], plan: [], refusals: fresh(REFUSALS).reverse() };
  const view = { messages: [msg(1, 'user', 'Tell the Orders agent to go on.'), msg(2, 'assistant', '', { toolCalls: REFUSALS.map((f) => call(f.callId, f.tool, { agent: '3', text: 'go on' })) }),
    ...REFUSALS.map((f, i) => msg(3 + i, 'tool', `Refused: ${f.kind}`, { toolCallId: f.callId, name: f.tool }))] };
  return seedOf({ cards: { 1: cards }, views: { 1: view } });
};
const nameOf = (p) => (FULL.tiles.find((t) => t.tile === p) || {}).name || p;

test('xbin\'s refusals: brief-taint, mode and command as cards in refusalCard\'s words; no-agent and held a quiet line', async () => {
  const r = await run(refusedSeed());
  for (const f of REFUSALS) {
    const w = refusalCard(f, nameOf);
    if (w.quiet) {
      assert.deepEqual(find(r.tree, { t: 'step', p: { text: w.text } }).p.tone, 'muted', f.kind);
      assert.equal(find(r.tree, { t: 'card', has: w.text }), null, `${f.kind}: no card`);
      continue;
    }
    const card = find(r.tree, { t: 'card', p: { title: w.title } });
    assert.ok(card, f.kind);
    assert.equal(card.p.note, w.note || undefined, `${f.kind}: its note`);
    assert.deepEqual(all(card, { t: 'text' }).map((x) => x.p.text), [w.text], `${f.kind}: its text`);
    assert.deepEqual(all(card, { t: 'button' }), [], `${f.kind}: no way forward the page could offer`);
  }
  assert.equal(find(r.tree, { t: 'card', p: { title: 'Orders’ agent can’t be told this' } }).p.title, refusalCard(REFUSALS[0], nameOf).title);
  // an app without cards: the same words as markdown
  const old = await run(refusedSeed(), [], { caps: BEFORE });
  for (const f of REFUSALS.slice(0, 3)) {
    const w = refusalCard(f, nameOf);
    const md = find(old.tree, { t: 'markdown', has: w.title });
    assert.ok(md && (!w.note || json(md).includes(w.note)) && json(md).includes(w.text), `${f.kind}: ${json(md)}`);
  }
});

test('a brief whose mode xbin hasn\'t named: it says so, and nothing says "asks before acting"', async () => {
  const seed = briefSeed();
  seed.startDefaults = { harness: 'claude', harnessName: 'Claude Code', ticket: true, line: 'Claude Code', defaults: { harness: 'claude', harnesses: [{ id: 'claude', name: 'Claude Code', needsTicket: true }] } };
  const r = await run(seed, [{ wait: 100 }]);
  const card = find(r.tree, { t: 'card', p: { title: 'Brief for Orders’ agent' } });
  assert.equal(card.p.note, 'This is what the tile agent is told first. Whether it asks you before it acts shows once xbin says what it runs on.');
  assert.ok(!/asks? (you )?before (it )?act/.test(json(r.tree).replace('Whether it asks you before it acts', '')), 'no promise that it asks');
});

test('a tool call no card replaces is the kit\'s tool card — its arguments and result folded, never raw JSON in the conversation', async () => {
  const MAP = 'This session: 3 tiles in 2 orgs connected, 3 not connected (model hosted/big).\nTiles (3):\n- sales/orders — Orders';
  const view = { messages: [msg(1, 'user', 'What tiles do I have?'), msg(2, 'assistant', '', { toolCalls: [call('m1', 'workspace_map', { filter: 'sales' })] }),
    msg(3, 'tool', MAP, { toolCallId: 'm1', name: 'workspace_map' }), msg(4, 'assistant', 'You have 3 tiles connected in this session: Orders, Invoices and Team calendar.')] };
  const r = await run(seedOf({ cards: { 1: { requests: [], agents: [], briefs: [], plan: [], refusals: [] } }, views: { 1: view } }));
  const tc = find(r.tree, { t: 'toolcard', in: { t: 'transcript' } });
  assert.ok(tc && tc.p.title, 'a tool card with its headline');
  assert.deepEqual([tc.p.state, tc.p.open], ['ok', false]);
  assert.ok(find(tc, { t: 'text', p: { text: 'workspace_map' } }), 'its name inside');
  assert.ok(find(tc, { t: 'text', p: { text: 'filter: sales' } }), 'its arguments inside, as key: value');
  assert.equal(find(tc, { t: 'code' }).p.text, MAP, 'its result inside');
  // outside the card: the person's words and the answer — no arguments, no result
  const rows = find(r.tree, { t: 'transcript' }).c.filter((x) => x.t !== 'toolcard');
  assert.ok(!JSON.stringify(rows).includes('"filter"') && !JSON.stringify(rows).includes('This session:'), JSON.stringify(rows));
  assert.deepEqual(all(r.tree.root, { t: 'message' }).map((m) => m.p.text), ['What tiles do I have?', 'You have 3 tiles connected in this session: Orders, Invoices and Team calendar.']);
});

test('an app from before these nodes draws every state of this round without an unsupported node', async () => {
  const held = fresh(SESSIONS);
  held[0].held = { code: 'model_taint', model: 'hosted/big', orgs: ['Sales'], reason: 'Sales allows private models only', offer: { newSession: { model: 'hosted/big' } } };
  const old = app('compact', false);
  for (const p of ['card', 'connection', 'request', 'session']) delete old.prims[p];
  Object.assign(old.prims, { transcript: 1, question: 1, plan: 1, composer: 1, toolbar: 1, menu: 1 });
  for (const [name, seed, steps] of [
    ['off', offSeed(), [{ event: { k: { t: 'composer' }, type: 'send', payload: { value: 'hi' } } }, { wait: 300 }]],
    ['held', talking({ sessions: held }), []],
    ['refusals', refusedSeed(), []],
    ['empty off', seedOf({ empty: { ...fresh(EMPTY), off: 'held', line: HELD_AGENT, can: [], starters: [] } }), []],
  ]) {
    for (const caps of [BEFORE, old]) {
      const r = await run(seed, steps, { caps }); // run() fails on any error or warning diagnostic (an unsupported node is one)
      assert.ok(find(r.tree, { t: 'screen' }), name);
    }
  }
});

// ---- D302: the approval that waits, docked by the app above the composer (request rev 2) -------------------

test('what waits docks above the composer: the oldest by xbind\'s id, how many more, quiet while the turn runs; an older app keeps the card', async () => {
  // no question waits (the conversation before the agent asked), and a second request filed after the first
  const views = { 1: { ...fresh(CONVERSATION), messages: fresh(CONVERSATION).messages.slice(0, 8), steps: [] } };
  const cards = { ...fresh(CARDS), ask: null };
  cards.requests = [...cards.requests, { id: 13, kind: 'template', ref: 'rq-13', tile: 'sales/leads', title: 'create sales/leads', state: 'pending', createdMs: NOW - 60e3, expiresMs: NOW + 86400e3 }];
  const r = await run(talking({ views, cards: { 1: cards } }));
  const at = kids(r.tree);
  const docked = at.filter((n) => n.t === 'request');
  assert.deepEqual(docked.map((n) => n.p), [{ id: 'rq-12', kind: 'call', dock: true, more: 1 }], 'the oldest that waits, and one more');
  assert.equal(at[at.indexOf(docked[0]) + 1].t, 'composer', 'right above the composer');
  // the cards stay in the transcript: the docked one a quiet line (no Review… of its own: the dock is where it is reviewed),
  // the one that waits after it in full
  assert.deepEqual(all(r.tree.root, { t: 'request', in: { t: 'transcript' } }).map((n) => [n.p.id, n.p.docked ?? false]), [['rq-12', true], ['rq-13', false]]);
  assert.equal(find(r.tree, { t: 'composer' }).p.placeholder, W.placeholderWaits, 'the box says the other way forward');
  assert.ok(!json(docked).includes('Allow') && !json(docked).includes('title'), 'the page names the id; the app draws the rest');

  // the agent's turn runs: the app shows it in its quiet form
  const busy = await run(talking({ views: { 1: { ...views[1], run: { status: 'running' } } }, cards: { 1: cards } }));
  assert.equal(kids(busy.tree).find((n) => n.t === 'request').p.busy, true);

  // decided elsewhere: the next one docks, and nothing more
  const left = { ...cards, requests: cards.requests.map((q) => (q.ref === 'rq-12' ? { ...q, state: 'used', decidedMs: NOW - 5e3 } : q)) };
  const next = await run(talking({ views, cards: { 1: left } }));
  assert.deepEqual(kids(next.tree).filter((n) => n.t === 'request').map((n) => n.p), [{ id: 'rq-13', kind: 'template', dock: true }]);
  assert.deepEqual(all(next.tree.root, { t: 'request', in: { t: 'transcript' } }).map((n) => [n.p.id, n.p.docked ?? false]), [['rq-12', false], ['rq-13', true]],
    'the decided one in full (what came of it), the next a quiet line');

  // paused: the app's bar says it, nothing docks
  const state = { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: true, pausedAt: new Date(NOW - 60e3).toISOString() }, models: { default: 'hosted/big', models: [] } };
  const paused = await run(talking({ views, cards: { 1: cards }, state }));
  assert.equal(kids(paused.tree).filter((n) => n.t === 'request').length, 0);
  assert.ok(all(paused.tree.root, { t: 'request', in: { t: 'transcript' } }).every((n) => n.p.docked === undefined), 'nothing docked: every card in full');

  // a start that waits, behind its brief (D250: one item): the brief's card says it waits, and "Show it" — no arrow (the card
  // is at the end of its turn, nothing above it to point at); the start docks too, the oldest that waits
  const asked = { ...cards, briefs: cards.briefs.map((b) => ({ ...b, state: 'asked' })),
    requests: cards.requests.map((q) => (q.ref === 'rq-11' ? { ...q, state: 'pending', outcome: '', decidedMs: 0, result: '' } : q)) };
  const start = await run(talking({ views, cards: { 1: asked } }));
  const brief = find(start.tree, { t: 'card', p: { title: 'Brief for Orders’ agent' } });
  assert.ok(all(brief, { t: 'text', p: { text: W.marker } }).length === 1, 'the card says that it waits');
  assert.deepEqual(all(brief, { t: 'button' }).map((b) => b.p.label), [W.markerShow, 'Edit'], '"Show it" opens the app\'s approval; no Allow of the view\'s');
  assert.ok(!json(start.tree).includes('↑'), 'no arrow anywhere');
  assert.deepEqual(kids(start.tree).filter((n) => n.t === 'request').map((n) => n.p), [{ id: 'rq-11', kind: 'session', dock: true, more: 2 }]);

  // an app with request rev 1: no docked node (its tree would not validate), the card in the transcript is the way there
  const old = app();
  old.prims.request = 1;
  const r1 = await run(talking({ views, cards: { 1: cards } }), [], { caps: old });
  assert.equal(kids(r1.tree).filter((n) => n.t === 'request').length, 0, 'nothing docked');
  assert.deepEqual(all(r1.tree.root, { t: 'request', in: { t: 'transcript' } }).map((n) => n.p.docked), [undefined, undefined], 'both cards in full');
  assert.notEqual(find(r1.tree, { t: 'composer' }).p.placeholder, W.placeholderWaits, 'nor the docked placeholder');
});

// ---- D335: written instead of deciding — the app's control beside its docked approval says it, the view sends the ids -----

test('"tell your agent what to do instead" from the app: the box says what sending does, the next message takes what waits\' place', async () => {
  const views = { 1: { ...fresh(CONVERSATION), messages: fresh(CONVERSATION).messages.slice(0, 8), steps: [] } };
  const cards = { ...fresh(CARDS), ask: null };
  cards.requests = [...cards.requests, { id: 13, kind: 'template', ref: 'rq-13', tile: 'sales/leads', title: 'create sales/leads', state: 'pending', createdMs: NOW - 60e3, expiresMs: NOW + 86400e3 }];
  const instead = { type: 'xbin:agent-docked', expanded: false, focus: true, instead: true };
  const send = { event: { k: { t: 'composer' }, type: 'send', payload: { value: 'Leave the leads alone.' } } };
  const r = await run(talking({ views, cards: { 1: cards } }), [{ call: ['agent', instead] }, { snapshot: 'armed' }, send, { wait: 100 }]);
  assert.equal(find(r.snapshots.armed, { t: 'composer' }).p.placeholder, W.placeholderInstead, 'the box says what sending does');
  const body = JSON.parse(sent(r, 'POST', /\/runs\/1\/message$/)[0].body);
  assert.deepEqual([body.text, body.instead], ['Leave the leads alone.', ['rq-12', 'rq-13']], 'what waited then, oldest first, with the words');
  assert.notEqual(find(r.tree, { t: 'composer' }).p.placeholder, W.placeholderInstead, 'sent: disarmed');
  // the review opened again (the app says expanded), a plain hand-over of the caret, or nothing said: the message goes alone
  for (const steps of [[{ call: ['agent', instead] }, { call: ['agent', { type: 'xbin:agent-docked', expanded: true }] }],
    [{ call: ['agent', { type: 'xbin:agent-docked', expanded: false, focus: true }] }], []]) {
    const x = await run(talking({ views, cards: { 1: cards } }), [...steps, send, { wait: 100 }]);
    assert.equal(JSON.parse(sent(x, 'POST', /\/runs\/1\/message$/)[0].body).instead, undefined, JSON.stringify(steps));
  }
  // what came of it: a request withdrawn because its person wrote instead is the view's own card — xbind's reading, which
  // the app draws a `request` from, says only that the agent withdrew it
  const gone = { ...cards, requests: cards.requests.map((q) => (q.ref === 'rq-12' ? { ...q, state: 'withdrawn', by: 'person', decidedMs: NOW - 5e3 } : q)) };
  const after = await run(talking({ views, cards: { 1: gone } }));
  assert.ok(find(after.tree, { t: 'card', p: { title: W.insteadWithdrawn } }), 'its card says why');
  assert.ok(!all(after.tree.root, { t: 'request' }).some((n) => n.p.id === 'rq-12'), 'no app-drawn node for it');
  // the agent's own withdrawal stays the app's to draw (D265)
  const own = { ...cards, requests: cards.requests.map((q) => (q.ref === 'rq-12' ? { ...q, state: 'withdrawn', by: 'agent', decidedMs: NOW - 5e3 } : q)) };
  assert.ok(all((await run(talking({ views, cards: { 1: own } }))).tree.root, { t: 'request' }).some((n) => n.p.id === 'rq-12'));
});

// ---- D324: the native view level with the page of v0.3.95 ------------------------------------------------------------

// a session compacted for idleness (the page's own D322 seed, test/ws-page.mjs): the first turns summarised (a plan, a
// tile agent's start and its agent, a call that still waits, a question answered), ~60 messages kept, the compaction's
// line and the person's return
function compactedSeed({ unanswered = false, detail = null } = {}) {
  const sec0 = Math.floor(NOW / 1000) - 40000;
  const m = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: sec0 + id * 10, ...extra });
  const ms = (id) => (sec0 + id * 10) * 1000 + 500;
  const summarised = [
    m(1, 'user', 'Make me a bookkeeping tile, and set the company name.', { context: { tile: 'apps/books', name: 'Books', connected: true } }),
    m(2, 'assistant', 'Here is the plan.', { toolCalls: [call('p1', 'plan', { steps: [] })] }),
    m(3, 'tool', 'The plan is in front of your person.', { toolCallId: 'p1', name: 'plan' }),
    m(4, 'user', 'Go ahead'),
    m(5, 'assistant', 'Starting the tile’s own agent to build it.', { toolCalls: [call('ts1', 'tile_agent_start', { tile: 'apps/books' })] }),
    m(6, 'tool', 'Pending — request 1 waits for your person.', { toolCallId: 'ts1', name: 'tile_agent_start' }),
    m(7, 'assistant', '', { toolCalls: [call('c9', 'tile_call', { tile: 'apps/books', method: 'PUT', path: '/settings' })] }),
    m(8, 'tool', 'Pending — request 3 waits for your person\'s decision in xbin. Nothing has run.', { toolCallId: 'c9', name: 'tile_call' }),
    m(9, 'assistant', 'Which name should the books show?', { reasoning: 'The person named no legal form.', reasoningMs: 2000, toolCalls: [call('a1', 'ask_user', { question: 'Which name should the books show?', choices: ['Acme Ltd', 'Acme Sp. z o.o.'] })] }),
    m(10, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'a1', name: 'ask_user' }),
    ...(unanswered ? [] : [m(11, 'user', 'Acme Ltd')]),
    m(12, 'assistant', 'Noted. The tile’s settings take a company name, a currency and the first month of the books.', { toolCalls: [call('s1', 'tile_status', { tile: 'apps/books' })] }),
    m(13, 'tool', 'apps/books: running, version 3, no errors in the last hour', { toolCallId: 's1', name: 'tile_status' }),
    m(14, 'user', '[workspace updates — 20:05 — xbin and tile agents reporting, not your person]\ntile agent #7 finished: the tile is built'),
  ].map((x) => ({ ...x, compacted: true }));
  const kept = [m(15, 'user', 'status?')];
  for (let i = 0; i < 30; i++) kept.push(m(16 + 2 * i, 'assistant', `Looking at the bookkeeping tile, step ${i + 1}.`, { toolCalls: [call('t' + i, 'tile_agents', {})] }),
    m(17 + 2 * i, 'tool', `Bookkeeping: idle (${i})`, { toolCallId: 't' + i, name: 'tile_agents' }));
  kept.push(m(76, 'assistant', 'It is built, and its page looks right.'));
  const back = Math.floor(NOW / 1000) - 60;
  const newest = [m(78, 'user', 'where were we?', { created: back }), m(79, 'assistant', 'On the bookkeeping tile: it is built; the company name waits for your approval.', { created: back + 5 })];
  const step = { id: 5, runId: 1, seq: 4, kind: 'compaction', detail: JSON.stringify(detail || { messages: 14, reason: 'idle', idleMs: 9 * 3600e3 + 20 * 60e3, seq: 76 }), created: back - 2 };
  const summary = { step: 5, id: 1, uptoSeq: 14, messages: 14, at: back - 2, text: '**What was asked.** A bookkeeping tile, and its company name set (#1).\n\n- The plan was shown and the person said go ahead (#4).' };
  const cards = { refusals: [], briefs: [],
    plan: [{ text: 'Create the bookkeeping tile', kind: 'asks', state: 'done' }, { text: 'Set the company name', kind: 'asks', state: 'done' }],
    requests: [
      { id: 1, kind: 'session', ref: 'rq-1', callId: 'ts1', tile: 'apps/books', title: 'start a tile agent in apps/books', state: 'used', outcome: 'approved', createdMs: ms(5), decidedMs: ms(6), by: 'person', via: 'session', grant: 'once', result: 'tile agent #7 started in apps/books (Codex)' },
      { id: 3, kind: 'call', ref: 'rq-3', callId: 'c9', tile: 'apps/books', title: 'Set the company name', method: 'PUT', path: '/settings', state: 'pending', createdMs: ms(7), expiresMs: NOW + 80000e3 }],
    agents: [{ id: 7, session: 'ts-7', tile: 'apps/books', harness: 'codex', request: 1, callId: 'ts1', status: 'idle', waits: false, last: 'Built and verified the bookkeeping tile', startedMs: ms(6) }] };
  return seedOf({ sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 1 })),
    views: { 1: { messages: [...summarised, ...kept, ...newest], steps: [step], summaries: [summary] } }, cards: { 1: cards } });
}
const LINE = 'Earlier turns were summarised after 9 hours without activity. Set when this happens in Preferences: Summarise a conversation after it has rested. Your agent now works from a summary of the dimmed turns above.';
// the transcript's loader, fired until the person's first message is held (as a reader scrolling up)
const upTo = (text, n = 6) => Array.from({ length: n }, () => [{ event: { k: { t: 'transcript' }, type: 'more', payload: {} } }, { wait: 200 }]).flat();

test('D324: the summarised turns stay readable, muted; the line says the web\'s two sentences and folds the summary; what waits keeps the tail', async () => {
  const r = await run(compactedSeed(), [{ snapshot: 'opened' }, { event: { k: { t: 'toolcard', p: { title: W.showSummary } }, type: 'toggle', payload: { open: true } } },
    { snapshot: 'summary' }, ...upTo('Make me')]);
  const reads = sent(r, 'GET', /\/runs\/1\/view/);
  assert.ok(reads.length >= 2 && reads.every((c) => /[?&]compacted=1/.test(c.url)), 'the view asks for the summarised turns too (compacted=1), a page at a time');
  const t0 = r.snapshots.opened;
  assert.equal(find(t0, { t: 'step', p: { text: LINE } })?.p.glyph, '≡', 'the compaction\'s line: after how long, and what it means for the reader');
  const fold = find(t0, { t: 'toolcard', p: { title: W.showSummary } });
  assert.ok(fold && fold.p.open === false, '…with the summary folded under it, "Show the summary"');
  assert.match(find(r.snapshots.summary, { t: 'toolcard', p: { title: W.hideSummary } }).c[0].p.tokens ? JSON.stringify(find(r.snapshots.summary, { t: 'toolcard', p: { title: W.hideSummary } }).c[0].p.tokens) : '', /What was asked/,
    'opened: the summary the agent works from, as markdown — and the fold says Hide the summary');
  assert.ok(!all(t0.root, { t: 'message' }).some((n) => n.p.muted), 'nothing muted while only the kept turns are in view');
  // the request that still waits — filed in a summarised turn — at the end, never muted, docked
  const tr = find(t0, { t: 'transcript' });
  const last = (tr.c || []).filter((n) => n.t === 'request').pop();
  assert.deepEqual(last && last.p, { id: 'rq-3', kind: 'call', docked: true }, 'what waits keeps the tail, in full');
  // read up: the summarised turns, muted row by row; the newest not
  const t = r.tree;
  const msgs = all(t.root, { t: 'message' });
  const first = msgs.find((n) => /bookkeeping tile, and set/.test(n.p.text || ''));
  assert.equal(first?.p.muted, true, 'the person\'s first message is back, muted');
  assert.equal(msgs.find((n) => /Here is the plan/.test(n.p.text || ''))?.p.muted, true, 'the agent\'s words in a summarised turn: muted');
  assert.equal(msgs.find((n) => /where were we/.test(n.p.text || ''))?.p.muted, undefined, 'the newest turn is not');
  assert.equal(find(t, { t: 'thinking' })?.p.muted, true, 'its thinking too');
  assert.equal(find(t, { t: 'toolcard', has: 'Updates from xbin' })?.p.muted, true, 'xbin\'s updates folded in a summarised turn: muted');
  const tool = all(t.root, { t: 'toolcard' }).find((n) => /status/i.test(n.p.title || '') && n.p.muted);
  assert.ok(tool, 'a tool call of a summarised turn: muted');
  // the decided start and its tile agent at the end of their turn — the app's own nodes, by id; the answered question there
  // is a quiet card that says what was answered, nothing to tap
  assert.deepEqual(all(t.root, { t: 'session' }).map((n) => n.p.id), ['ts-7']);
  // …as quiet as the rows around them (request rev 3, session rev 2): the decided start and its finished tile agent
  assert.equal(find(t, { t: 'session', p: { id: 'ts-7' } }).p.muted, true, 'the tile agent\'s card of a summarised turn: muted');
  assert.equal(find(t, { t: 'request', p: { id: 'rq-1' } })?.p.muted, true, 'the decided request of a summarised turn: muted');
  assert.equal(find(t, { t: 'request', p: { id: 'rq-3', docked: true } }).p.muted, undefined, 'what waits is never muted');
  const q = find(t, { t: 'card', p: { title: 'Which name should the books show?' } });
  assert.ok(q && q.p.muted === true && all(q, { t: 'button' }).length === 0, 'the answered question: muted, nothing to answer');
  assert.ok(all(q, { t: 'text' }).some((x) => x.p.text === 'You answered: Acme Ltd'));
  assert.equal(find(t, { t: 'question' }), null, 'no live question node for it');
  for (const word of ['"Allow', '"Deny"', '"Approve"']) assert.ok(!json(t).includes(word), `the view draws no ${word}`);
});

// a question asked in a turn a compaction summarised, and since then only xbin's updates and the agent's own lines: nobody
// answered it
function staleSeed() {
  const sec0 = Math.floor(NOW / 1000) - 40000;
  const m = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: sec0 + id * 10, ...extra });
  const summarised = [
    m(1, 'user', 'Make me a bookkeeping tile, and set the company name.'),
    m(2, 'assistant', 'Which name should the books show?', { toolCalls: [call('a1', 'ask_user', { question: 'Which name should the books show?', choices: ['Acme Ltd', 'Acme Sp. z o.o.'] })] }),
    m(3, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'a1', name: 'ask_user' }),
    m(4, 'user', '[workspace updates — 20:05 — xbin and tile agents reporting, not your person]\ntile agent #7 finished: the tile is built'),
  ].map((x) => ({ ...x, compacted: true }));
  const kept = [m(5, 'assistant', 'The tile is built.')];
  const step = { id: 5, runId: 1, seq: 4, kind: 'compaction', detail: JSON.stringify({ messages: 4, reason: 'idle', idleMs: 9 * 3600e3, seq: 5 }), created: sec0 + 60 };
  return seedOf({ sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })),
    views: { 1: { messages: [...summarised, ...kept], steps: [step], summaries: [] } }, cards: { 1: { requests: [], agents: [], briefs: [], plan: [] } } });
}

test('D324: a question asked in a summarised turn and never answered takes no answer — its choices as words, why it waits for nothing', async () => {
  const r = await run(staleSeed());
  const q = find(r.tree, { t: 'card', p: { title: 'Which name should the books show?' } });
  assert.ok(q, 'drawn as asked');
  assert.equal(q.p.muted, true);
  assert.equal(q.p.note, W.staleQuestion);
  assert.deepEqual(all(q, { t: 'text' }).map((x) => x.p.text), ['Acme Ltd', 'Acme Sp. z o.o.'], 'its choices, as words');
  assert.equal(all(q, { t: 'button' }).length, 0, 'nothing to tap');
  assert.equal(find(r.tree, { t: 'question' }), null);
  assert.equal(find(r.tree, { t: 'composer' }).p.replies, undefined, 'no quick replies for it: the composer takes no answer to it');
});

test('D324: an app that draws muted rows but not its own cards quiet (request rev 2, session rev 1) gets no muted on them', async () => {
  const older = app();
  Object.assign(older.prims, { request: 2, session: 1 });
  const r = await run(compactedSeed(), upTo('Make me'), { caps: older });
  const t = r.tree;
  assert.equal(all(t.root, { t: 'message' }).find((n) => /bookkeeping tile, and set/.test(n.p.text || ''))?.p.muted, true, 'the rows are muted');
  assert.deepEqual(all(t.root, { t: 'session' }).map((n) => n.p), [{ id: 'ts-7', tile: 'apps/books' }], 'the session as before: no muted');
  assert.ok(all(t.root, { t: 'request' }).every((n) => !('muted' in n.p)), 'no request carries muted: its tree validates');
});

// D332: the line says why, in the web's words (ws/words.js) — the budget with its figures written into the line (the
// step draws text alone), the budget's sentence folded with the summary; a budget that leaves no room; a person's
// request; and an app that draws no muted row says the same first sentences, the budget behind a fold of its own
test('D332: the compaction\'s line says why, as the web says it', async () => {
  const budget = { messages: 14, reason: 'budget', budget: 26214, promptTokens: 33027, budgetFrom: 'the workspace\'s setting (1000000), under flash\'s 32768-token window less 64000', window: 32768, windowFrom: 'listed', overheadTokens: 31000, tight: true, seq: 76 };
  const r = await run(compactedSeed({ detail: budget }), [{ snapshot: 'opened' }, { event: { k: { t: 'toolcard', p: { title: W.showSummary } }, type: 'toggle', payload: { open: true } } }, { snapshot: 'summary' }]);
  const line = summarisedLine(budget, { figures: true });
  assert.equal(line, 'Earlier turns were summarised: this model’s window leaves no room beyond your agent’s own instructions, so nearly every turn is (33k in use, budget 26k). Switch this session to a model with a larger window. Your agent now works from a summary of the dimmed turns above.');
  assert.ok(find(r.snapshots.opened, { t: 'step', p: { text: line } }), 'the line: why, the figures, what to do, what it means for the reader');
  const open = json(find(r.snapshots.summary, { t: 'toolcard', p: { title: W.hideSummary } }));
  assert.ok(open.includes(compactedFrom(budget)) && open.includes('What was asked'), 'the fold: the budget\'s sentence, then the summary');
  const asked = { messages: 14, reason: 'asked', budget: 0, seq: 76 };
  const r2 = await run(compactedSeed({ detail: asked }), [{ snapshot: 'opened' }]);
  assert.ok(find(r2.snapshots.opened, { t: 'step', p: { text: 'Earlier turns were summarised because you asked. Your agent now works from a summary of the dimmed turns above.' } }), 'a person\'s request');
  const old = app();
  Object.assign(old.prims, { message: 1, thinking: 1, toolcard: 1, card: 1 });
  const r3 = await run(compactedSeed({ detail: { ...budget, tight: false } }), upTo('Make me'), { caps: old });
  assert.ok(find(r3.tree, { t: 'step', p: { text: 'Earlier turns were summarised when the conversation reached its context budget (33k in use, budget 26k)' } }), 'an older app: why and the figures');
  assert.ok(find(r3.tree, { t: 'toolcard', p: { title: W.showBudget } }), '…and the budget\'s sentence behind a fold of its own');
  const pre = { messages: 14, budget: 32000, budgetFrom: 'default', promptTokens: 40000, seq: 76 }; // a step from before D332
  const r4 = await run(compactedSeed({ detail: pre }), [{ snapshot: 'opened' }]);
  assert.ok(find(r4.snapshots.opened, { t: 'step', p: { text: 'Earlier turns were summarised. Your agent now works from a summary of the dimmed turns above.' } }), 'an old step: the words it had');
  assert.equal(find(r4.snapshots.opened, { t: 'toolcard', p: { title: W.showBudget } }), null, '…and no fold of a budget it never said');
});

test('D324: an app that draws no muted row gets today\'s view — the summarised turns not kept, the line as before', async () => {
  const old = app();
  Object.assign(old.prims, { message: 1, thinking: 1, toolcard: 1, card: 1 });
  const r = await run(compactedSeed(), upTo('Make me'), { caps: old });
  assert.ok(sent(r, 'GET', /\/runs\/1\/view/).every((c) => !/compacted=1/.test(c.url)), 'not asked for');
  assert.ok(!json(r.tree).includes('"muted":'), 'no muted prop anywhere: its tree validates');
  assert.ok(!json(r.tree).includes('"live":"'), 'no live mark either');
  assert.ok(find(r.tree, { t: 'step', p: { text: 'Earlier turns were summarised after 9 hours without activity. Set when this happens in Preferences: Summarise a conversation after it has rested' } }), 'the line as it was, and where its time is set (D332)');
  assert.equal(find(r.tree, { t: 'toolcard', p: { title: W.showSummary } }), null);
  assert.ok(!all(r.tree.root, { t: 'message' }).some((n) => /bookkeeping tile, and set/.test(n.p.text || '')), 'the summarised turns are not shown, as before');
});

test('D324: the live marks where the web page marks its cards — a tile agent at work, what waits for the person', async () => {
  // a brief in draft (it waits for its person), a tile agent starting with no session yet (at work), one that waits
  const cards = fresh(CARDS);
  cards.briefs = [{ ...cards.briefs[0], state: 'draft' }];
  cards.requests = cards.requests.filter((q) => q.id !== 11);
  cards.agents = [{ id: 9, tile: 'people/calendar', harness: 'claude', status: 'starting', waits: false, startedMs: NOW - 5e3 }, cards.agents[1]];
  const r = await run(talking({ cards: { 1: cards } }));
  const brief = find(r.tree, { t: 'card', p: { title: 'Brief for Orders’ agent' } });
  assert.equal(brief.p.live, 'needs', 'a brief in draft waits for the person');
  const starting = find(r.tree, { t: 'card', p: { title: 'Team calendar' } });
  assert.equal(starting.p.live, 'agent', 'a tile agent starting: work goes on for it (the agents\' colour)');
  assert.equal(starting.p.subtitle, 'Claude Code', 'its tile and its coding agent apart');
  assert.equal(find(r.tree, { t: 'card', p: { title: 'Ledger is blocked by a rule' } }).p.live, undefined, 'a refusal waits for nothing');
  // an app before the mark: the words alone
  const old = app();
  old.prims.card = 1;
  const r1 = await run(talking({ cards: { 1: cards } }), [], { caps: old });
  assert.equal(find(r1.tree, { t: 'card', p: { title: 'Brief for Orders’ agent' } }).p.live, undefined);
});

test('D324: the bar\'s control for the session\'s tile agents — what waits first, their sheet, Open and Show in conversation', async () => {
  const r = await run(talking(), [{ snapshot: 'bar' }, { event: { k: { t: 'button', p: { label: '1 needs you, 1 working' } }, type: 'tap' } }, { snapshot: 'sheet' },
    { event: { k: { t: 'button', p: { label: W.answer } }, type: 'tap' } }, { snapshot: 'answered' },
    { event: { k: { t: 'button', p: { label: '1 needs you, 1 working' } }, type: 'tap' } },
    { event: { k: { t: 'button', p: { label: W.showInConversation }, in: { t: 'card', p: { title: 'Orders' } } }, type: 'tap' } }, { wait: 300 }, { snapshot: 'shown' }]);
  const bar = find(r.snapshots.bar, { t: 'toolbar' });
  const ctl = all(bar, { t: 'button' }).find((b) => /needs you/.test(b.p.label));
  assert.deepEqual([ctl.p.label, ctl.p.icon, ctl.p.role], ['1 needs you, 1 working', undefined, 'primary'], 'what waits first, then what works — in words (a bar shows an icon alone)');
  const sheet = find(r.snapshots.sheet, { t: 'sheet', p: { title: W.agentsTitle } });
  assert.ok(sheet, 'its sheet');
  const cs = all(sheet, { t: 'card' });
  assert.deepEqual(cs.map((c) => [c.p.title, c.p.live]), [['Invoices', 'needs'], ['Orders', 'agent']], 'those that wait first, each with its mark');
  assert.match(cs[1].p.badge, /^working \d+:\d\d$/, 'the status words with the running time');
  assert.deepEqual(all(cs[0], { t: 'button' }).map((b) => b.p.label), [W.answer, W.showInConversation], 'Answer when it waits');
  assert.deepEqual(all(cs[1], { t: 'button' }).map((b) => b.p.label), [W.open, W.showInConversation]);
  assert.ok(all(cs[1], { t: 'text' }).some((x) => /3 of 5 cases pass/.test(x.p.text)), 'its last line');
  assert.deepEqual(r.asked.find((m) => m.type === 'xbin:open-session'), { type: 'xbin:open-session', session: 'ts-8', tile: 'sales/invoices' }, 'Answer: the app\'s own agent screen for its session');
  assert.equal(find(r.snapshots.answered, { t: 'sheet', p: { title: W.agentsTitle } }), null, '…and the sheet goes');
  // Show in conversation: the sheet goes and the transcript scrolls to the card, by its key
  assert.equal(find(r.snapshots.shown, { t: 'sheet', p: { title: W.agentsTitle } }), null);
  const tr = find(r.snapshots.shown, { t: 'transcript' });
  assert.match(tr.p.scrollTo, /^agent-7#\d+$/, 'scrolled to its card');
  assert.ok((tr.c || []).some((n) => n.t === 'session' && n.k.endsWith(':agent-7')), 'the card the transcript scrolls to is there, keyed so');
  // none active: no control
  const idle = fresh(CARDS);
  idle.agents = idle.agents.map((a) => ({ ...a, status: 'idle', waits: false }));
  const none = await run(talking({ cards: { 1: idle } }));
  assert.ok(!all(find(none.tree, { t: 'toolbar' }), { t: 'button' }).some((b) => /working|need/.test(b.p.label)), 'nothing when none is active');
});

test('D324: Show in conversation reaches a card on an earlier page by reading the earlier messages up to it', async () => {
  const cards = fresh(CARDS);
  const v = fresh(CONVERSATION);
  // sixty more lines after the brief's turn: the card's line is on an earlier page than the newest 50
  for (let i = 0; i < 60; i++) v.messages.push(msg(20 + 2 * i, 'user', `more ${i}`), msg(21 + 2 * i, 'assistant', `ok ${i}`));
  v.messages = v.messages.filter((x) => !['a1'].includes((x.toolCalls || [])[0]?.id) && x.toolCallId !== 'a1');
  delete cards.ask;
  const r = await run(talking({ views: { 1: v }, cards: { 1: cards } }), [{ snapshot: 'before' },
    { event: { k: { t: 'button', p: { label: '1 needs you, 1 working' } }, type: 'tap' } },
    { event: { k: { t: 'button', p: { label: W.showInConversation }, in: { t: 'card', p: { title: 'Orders' } } }, type: 'tap' } }, { wait: 600 }]);
  assert.ok(!find(r.snapshots.before, { t: 'session', p: { id: 'ts-7' } }), 'not held at first');
  assert.ok(sent(r, 'GET', /\/runs\/1\/view\?.*before=/).length >= 1, 'the earlier messages were read');
  const tr = find(r.tree, { t: 'transcript' });
  assert.match(tr.p.scrollTo, /^agent-7#\d+$/);
  assert.ok((tr.c || []).some((n) => n.t === 'session' && n.k.endsWith(':agent-7')), 'its card is in the window now');
});

test('D324: slash commands in the composer — xbin\'s own, run by the view, never sent; a disabled one says why; // sends as it is', async () => {
  const cmd = (value) => [{ event: { k: { t: 'composer' }, type: 'input', payload: { value } } }, { event: { k: { t: 'composer' }, type: 'send', payload: { value } } }, { wait: 200 }];
  const r = await run(talking(), [{ snapshot: 'menu' }, ...cmd('/help'), { snapshot: 'help' }, ...cmd('/compact'), { snapshot: 'compact' },
    ...cmd('/model'), { snapshot: 'model' }]);
  const slash = find(r.snapshots.menu, { t: 'composer' }).p.slash;
  assert.deepEqual(slash.map((s) => s.name), ['compact', 'clear', 'stop', 'model', 'help'], 'xbin\'s commands for this surface');
  assert.ok(slash.every((s) => s.description.startsWith('xbin: ')), 'each says it is xbin\'s (the primitive has no chip)');
  assert.ok(!slash.some((s) => s.description.includes('·')));
  const help = find(r.snapshots.help, { t: 'notice', p: { title: 'Commands here' } });
  const jumps = (t) => Number(String(find(t, { t: 'transcript' }).p.scrollTo || '').split('#')[1] || 0);
  assert.ok(jumps(r.snapshots.help) > jumps(r.snapshots.menu), 'the conversation goes to its end, where what a command said is');
  assert.ok(help && /\/clear \(or \/new\)/.test(help.p.text) && /sent as it is/.test(help.p.text), '/help drawn here, a line each, with how to send a line as it is');
  assert.equal(find(r.snapshots.help, { t: 'composer' }).p.value, '', 'the box is emptied');
  assert.equal(sent(r, 'POST', /\/runs\/1\/message$/).length, 0, 'nothing went to the model');
  assert.equal(sent(r, 'POST', /\/runs\/1\/compact$/).length, 1, '/compact: earlier turns summarised now');
  assert.ok(find(r.snapshots.model, { t: 'sheet', p: { title: 'Connected to' } }), '/model: the model picker');
  // nothing runs: /stop says why and keeps the text; //help and " /help" are messages
  const idle = fresh(SESSIONS).map((s) => ({ ...s, status: 'idle' }));
  const r2 = await run(seedOf({ sessions: idle, views: { 1: { messages: [msg(1, 'user', 'hi'), msg(2, 'assistant', 'hello')] } }, cards: { 1: { requests: [], agents: [], briefs: [], plan: [] } } }),
    [...cmd('/stop'), { snapshot: 'stop' }, ...cmd('//help'), ...cmd(' /help')]);
  const why = find(r2.snapshots.stop, { t: 'notice', p: { text: '/stop: nothing is running' } });
  assert.ok(why, 'a disabled one says why');
  assert.equal(find(r2.snapshots.stop, { t: 'composer' }).p.value, '/stop', '…and keeps the text in the box');
  assert.deepEqual(sent(r2, 'POST', /\/runs\/1\/message$/).map((c) => JSON.parse(c.body).text), ['//help', '/help'], '// or a leading space: sent as it is (trimmed as every message is)');
  assert.equal(sent(r2, 'POST', /\/runs\/1\/interrupt$/).length, 0);
});

test('D324: the "opened" signal — the app shows the view again: the backend hears it as a pick, once per opening', async () => {
  const r = await run(talking(), [{ visibility: 'hidden' }, { wait: 100 }, { visibility: 'visible' }, { wait: 100 }, { visibility: 'visible' }, { wait: 100 },
    { visibility: 'hidden' }, { visibility: 'visible' }, { wait: 100 }]);
  const puts = sent(r, 'PUT', /\/ws\/prefs$/).map((c) => JSON.parse(c.body));
  assert.deepEqual(puts, [{ lastSession: 1 }, { lastSession: 1 }, { lastSession: 1 }], 'the first opening (its boot), then each time it is shown again — not twice for one');
});

test('D324: starting — the agent\'s own screen while xbind holds the first read, never the normal view; a message box whose text the view takes over', async () => {
  // xbind holds the first read 25 s (it builds the backend), then refuses it; then a 502, no connection, two 503s; then it answers
  const fails = [{ hold: 25000, status: 503, error: 'the backend is starting' }, { status: 502 }, { offline: true }, { status: 503 }, { status: 503 }];
  const steps = [{ wait: 50 }, { snapshot: 'starting' },
    { event: { k: { t: 'composer' }, type: 'input', payload: { value: 'Set the note to Shopping' } } },
    { wait: 21000 }, { snapshot: 'slow' }, { wait: 4000 }, { snapshot: 'refused' }, { wait: 30000 }];
  const r = await runNative({ caps: PHONE, entry: TPL + 'native.js', steps,
    data: { now: NOW, self: 'xbin/wsagent', setup: TPL + 'test/ws-native-stub.mjs', seed: talking({ stateFails: fails }) } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []);
  r.calls = (r.extra && r.extra.calls) || [];
  const s0 = r.snapshots.starting;
  assert.equal(find(s0, { t: 'screen' }).p.title, 'Workspace agent');
  assert.equal(find(s0, { t: 'card' })?.p.live, 'work', 'its status under the live mark while it starts');
  assert.ok(all(s0.root, { t: 'text' }).some((x) => x.p.text === 'Starting your workspace agent…'), 'the web\'s words');
  assert.equal(find(s0, { t: 'composer' }).p.hint, 'Your message stays here while the agent starts.');
  assert.ok(all(r.snapshots.slow.root, { t: 'text' }).some((x) => /^Still starting your workspace agent\. Its first start sets it up/.test(x.p.text)), 'after 20 s: that it takes longer, and why');
  assert.equal(find(r.snapshots.slow, { t: 'composer' }).p.value, 'Set the note to Shopping', 'what was typed stays');
  const refused = r.snapshots.refused;
  assert.equal(find(refused, { t: 'notice' })?.p.text, 'xbind could not start your workspace agent: the backend is starting. What you type stays here; this page keeps trying.', 'a refusal says xbind\'s words');
  assert.ok(find(refused, { t: 'button', p: { label: 'Try again' } }), '…with Try again');
  assert.equal(find(refused, { t: 'screen' }).p.title, 'Workspace agent', 'still the agent\'s screen, not the template\'s');
  // in the end the workspace agent's view — never the template's — with what was typed in its composer
  const t = r.tree;
  assert.equal(find(t, { t: 'screen' }).p.title, 'Main');
  assert.equal(find(t, { t: 'composer' }).p.value, 'Set the note to Shopping', 'what was typed while it started is the session\'s draft');
  assert.ok(sent(r, 'GET', /\/ws\/state$/).length >= 6, 'asked more than the old four times');
  // one tree from the first paint on: the view took over by a patch, the message box the same node
  const mounts = r.messages.filter((m) => m.op === 'mount');
  assert.equal(mounts.length, 1, 'never a second mount: the box the person types in stays');
  const keyOf = (tree) => all(tree.root, { t: 'composer' })[0].k;
  assert.equal(keyOf(s0), keyOf(t), 'the composer keeps its key');
  assert.equal(sent(r, 'POST', /\/runs\/1\/message$/).length, 0, 'nothing was sent');
});

test('D324: a tile agent the workspace agent ended says so on its card (D321), with Open — the app\'s session directory says only "finished"', async () => {
  const cards = fresh(CARDS);
  cards.agents = [{ ...cards.agents[0], status: 'ended', endedBy: 'agent', endedMs: NOW - 60e3, waits: false }, cards.agents[1]];
  const r = await run(talking({ cards: { 1: cards } }), [{ event: { k: { t: 'button', p: { label: W.open }, in: { t: 'card', p: { title: 'Orders' } } }, type: 'tap' } }]);
  const c = find(r.tree, { t: 'card', p: { title: 'Orders' } });
  assert.match(c.p.badge, /^ended by your agent at \d\d:\d\d$/);
  assert.equal(c.p.subtitle, 'Claude Code');
  assert.ok(c.k.endsWith(':agent-7'), 'keyed as its session node is');
  assert.deepEqual(all(r.tree.root, { t: 'session' }).map((n) => n.p.id), ['ts-8'], 'the other still the app\'s own node');
  assert.deepEqual(r.asked.find((m) => m.type === 'xbin:open-session'), { type: 'xbin:open-session', session: 'ts-7', tile: 'sales/orders' }, 'Open: the app\'s agent screen');
});
