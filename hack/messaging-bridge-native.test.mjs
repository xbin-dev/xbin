// hack/messaging-bridge-native.test.mjs — the agent-messaging-bridge
// template in the app: what it says (model/bridge.js: pure), and its view
// (native.js, native/) rendered with hack/xbn against the template's own
// played backend (test/stub.mjs). The real backend's side of it is Go
// (_backend/history_test.go). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { runNative } from './xbn/node.mjs';
import { fullCaps } from '../web/xb/vocab.js';

const TPL = new URL('../builtin-templates/agent-messaging-bridge/', import.meta.url).pathname;
const B = await import(TPL + 'model/bridge.js');
const { demo, playing } = await import(TPL + 'test/stub.mjs');
const NOW = Date.UTC(2026, 11, 26, 10, 12);

test('a conversation as a row: who, the last thing said, what went wrong', () => {
  const c = (last, o = {}) => ({ account: 'T1', conversation: { id: 'C1', type: 'channel', name: 'ops' }, last: { id: 'm', at: 5, dir: 'in', state: 'ok', ...last }, count: 1, failed: 0, ignored: 0, ...o });
  assert.deepEqual([B.row(c({ who: 'Bo', text: 'Deploy\nit?' })).line, B.row(c({ who: 'Bo', text: 'Deploy\nit?' })).icon], ['Bo: Deploy it?', 'hash']);
  assert.equal(B.row(c({ dir: 'out', text: '**Done** in `4f1c`, see [the log](https://x.test)' })).line, 'Agent: Done in 4f1c, see the log');
  const failed = B.row(c({ dir: 'out', text: 'Yes', state: 'failed', why: 'not_in_channel', retry: true }, { failed: 3 }));
  assert.deepEqual([failed.line, failed.text, failed.failed, failed.older, failed.retry], ['Not sent: not_in_channel', 'Agent: Yes', true, 2, true]);
  assert.equal(B.row(c({ state: 'ignored', why: 'mention-required', who: 'Bo', text: 'hi' })).line, 'Ignored: it does not mention the bot');
  const dm = B.row({ account: 'T1', conversation: { id: 'D1', type: 'dm' }, peer: 'Uma', last: { at: 1, dir: 'in', state: 'ok', hidden: true }, count: 1, failed: 0 });
  assert.deepEqual([dm.title, dm.line, dm.dm], ['Uma', 'Wrote to the agent', true]);
  assert.equal(B.row(c({ who: 'Bo', files: [{ name: 'a.pdf' }] })).line, 'Bo: a.pdf');
  const list = [c({ who: 'Bo', text: 'x' }), c({ state: 'failed', why: 'gone', dir: 'out' }, { failed: 1, account: 'T2' })];
  assert.deepEqual(B.filters(list, [{ id: 'T1', name: 'A' }, { id: 'T2' }]).map((f) => f.value), ['all', 'failed', 'T1', 'T2']);
  assert.deepEqual(B.filters([list[0]], [{ id: 'T1' }]), []);
  assert.deepEqual([B.shown(list, { filter: 'failed' }).length, B.shown(list, { filter: 'T1' }).length, B.shown(list, { query: 'bo' }).length], [1, 1, 1]);
});

test('what it needs to work: the first thing missing, with the button that helps', () => {
  const st = demo(NOW).status;
  assert.equal(B.next(st, 'apps/b'), null);
  assert.ok(B.steps(st, 'apps/b').every((x) => x.done));
  const bare = { ...playing(NOW).status, agent: false, state: { platform: 'console', phase: 'needs-agent', accounts: [] } };
  assert.deepEqual([B.next(bare, 'apps/b').copy, B.next(bare, 'apps/b').do], ['bx bind apps/b agent=apps/agent', 'Copy the command']);
  assert.equal(B.next(playing(NOW).status, 'apps/b'), null, 'no platform yet is no fault: the console works');
  const no = { ...st, secretsSet: { 'app-token': true }, state: { platform: 'slack', phase: 'needs-secrets', accounts: [] } };
  assert.deepEqual([B.next(no).title, B.next(no).text], ['Credentials missing', 'Bot token']);
  const err = (detail) => B.next({ ...st, state: { ...st.state, phase: 'error', detail } }, 'apps/b');
  assert.equal(err('slack: invalid_auth').do, 'Change the credentials');
  assert.deepEqual([err('no such host').do, err('no such host').net], ['Reconnect', 'bx bind apps/b net=internet:*.slack.com:443']);
  assert.equal(B.next({ ...st, state: { ...st.state, phase: 'connecting' } }), null, 'on its way');
  const claim = B.next({ ...st, state: { ...st.state, accounts: [{ id: 'T2', name: 'Labs', claimed: 'unclaimed' }] } });
  assert.deepEqual([claim.title, claim.do], ['Labs', '']);
  assert.equal(B.secretError({ prefix: 'xoxb-' }, 'xapp-1'), 'It starts with xoxb-');
  assert.equal(B.secretError({ prefix: 'xoxb-' }, ' xoxb-1'), '');
  assert.match(B.addPrompt('Microsoft Teams'), /platform_microsoftteams\.go/);
});

test('a conversation as a chat: days, a speaker once, why one went wrong', () => {
  const m = (at, o) => ({ id: `m${at}`, at, dir: 'in', state: 'ok', who: 'Bo', text: 't', ...o });
  const day = 86400e3;
  const t = B.thread([m(NOW - day), m(NOW - day + 1), m(NOW, { dir: 'out', state: 'failed', why: 'gone', retry: true }), m(NOW + 1, { hidden: true })]);
  assert.deepEqual(t.map((x) => (x.day ? 'day' : `${x.out ? 'out' : x.by}${x.first ? ' first' : ''}`)), ['day', 'Bo first', 'Bo', 'day', 'out first', 'Bo first']);
  assert.deepEqual([t[4].status, t[4].why, t[4].bad, t[5].text], ['failed', 'Why: gone', true, 'Its words are not kept']);
});

// --- the view ---------------------------------------------------------------------------

async function run(seed, steps = [], more = {}) {
  const dir = mkdtempSync(join(tmpdir(), 'bridge-native-'));
  try {
    writeFileSync(join(dir, 'setup.js'), `import { stub } from ${JSON.stringify(TPL + 'test/stub.mjs')};\nexport default ({ data }) => stub(data.seed);\nexport const result = () => ({ calls: globalThis.__calls });\n`);
    const r = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/bridge', setup: join(dir, 'setup.js'), seed, ...more.data }, steps, store: true, caps: more.caps });
    assert.deepEqual(r.errors, []);
    assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []);
    r.sent = r.extra.calls;
    return r;
  } finally { rmSync(dir, { recursive: true, force: true }); }
}
const all = (n, q, out = []) => { if (n) { if ((!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => (n.p || {})[k] === v)) out.push(n); for (const c of n.c || []) all(c, q, out); } return out; };
const find = (tree, q) => all(tree.root || tree, q)[0] || null;
const row = (title) => ({ t: 'row', p: { title } });
const btn = (label, inside) => ({ tap: { t: 'button', p: { label }, ...(inside ? { in: inside } : {}) } });
const top = (tree) => find(tree, { t: 'nav' }).c.at(-1);

test('the view: the conversations, one that failed tried again by a swipe, one opened', async () => {
  const r = await run(demo(NOW), [
    { snapshot: 'list' }, btn('Try again', row('ops')), { snapshot: 'going' }, { wait: 1000 }, { snapshot: 'sent' },
    { tap: row('support') }, { wait: 20 }, { snapshot: 'talk' }, { event: [{ t: 'nav' }, 'pop', { depth: 1 }] }, { tap: row('Uma Lind') }, { wait: 20 }, { snapshot: 'dm' }, btn('Post a test'), { wait: 20 },
  ]);
  const list = r.snapshots.list;
  assert.deepEqual(all(list.root, { t: 'row' }).map((n) => n.p.title), ['support', 'ops', 'Uma Lind', 'lab-notes', 'Cyril Moreau', 'Lena, Bo and the bot']);
  assert.equal(find(list, row('ops')).p.subtitle, 'Not sent: not_in_channel');
  assert.equal(r.sent.filter((c) => /\/retry$/.test(c.url)).length, 1);
  assert.equal(find(r.snapshots.going, row('ops')).p.live, 'work');
  assert.match(find(r.snapshots.sent, row('ops')).p.subtitle, /^Agent: Staging is at 4f1c2e9/);
  const talk = top(r.snapshots.talk);
  assert.equal(talk.p.title, 'support');
  const msgs = all(talk, { t: 'message' });
  assert.deepEqual(msgs.map((m) => m.p.role), ['assistant', 'user', 'assistant', 'assistant', 'assistant', 'user']);
  assert.deepEqual(msgs.map((m) => m.p.sender), ['Bo Tanaka', undefined, 'Bo Tanaka', 'Lena Ortiz', undefined, undefined], 'a speaker is named once');
  assert.equal(all(talk, { t: 'separator' }).length, 2);
  assert.deepEqual(all(top(r.snapshots.dm), { t: 'message' }).map((m) => m.p.text), ['Its words are not kept', 'The answer is not kept']);
  assert.deepEqual(r.sent.find((c) => /\/test$/.test(c.url)).body, { account: 'T1', conversation: 'D1' });
});

test('the view: credentials from the banner to connected, a wrong one said before it is sent', async () => {
  const d = demo(NOW);
  const seed = { ...d, messages: [], accounts: d.status.state.accounts, status: { ...d.status, secretsSet: {}, state: { platform: 'slack', phase: 'needs-secrets', detail: 'App token', accounts: [] } } };
  const field = (label) => ({ t: 'field', p: { label } });
  const r = await run(seed, [
    btn('Add them'), { input: [field('App token'), 'xoxb-1'] }, { snapshot: 'wrong' }, { input: [field('App token'), 'xapp-1'] }, { input: [field('Bot token'), 'xoxb-2'] }, { snapshot: 'right' },
    btn('Connect'), { wait: 20 }, { snapshot: 'done' },
  ]);
  const save = (t) => all(find(t, { t: 'sheet' }), { t: 'button' }).at(-1).p;
  assert.deepEqual([find(r.snapshots.wrong, field('App token')).p.error, save(r.snapshots.wrong).disabled], ['It starts with xapp-', true]);
  assert.deepEqual([save(r.snapshots.right).label, save(r.snapshots.right).disabled], ['Connect', false]);
  assert.ok(all(r.snapshots.right.root, { t: 'field' }).every((f) => f.p.kind === 'secure'));
  assert.deepEqual(r.sent.find((c) => c.method === 'PUT').body, { 'app-token': 'xapp-1', 'bot-token': 'xoxb-2' });
  assert.deepEqual([top(r.snapshots.done).p.title, top(r.snapshots.done).p.subtitle], ['Slack', 'Connected'], 'back on the list it was asked from, and connected');
  assert.ok(!JSON.stringify(r.store).includes('xoxb-2') && !JSON.stringify(r.messages.filter((m) => m.op === 'state')).includes('xoxb-2'), 'never kept on the phone');
});

test('the view: the console is a chat with the agent; your account linked with a code; what is kept', async () => {
  const r = await run(playing(NOW), [btn('Say something'), { event: [{ t: 'composer' }, 'send', { value: 'Hello' }] }, { wait: 3000 }, { snapshot: 'said' }]);
  assert.deepEqual(all(r.snapshots.said.root, { t: 'message' }).map((m) => m.p.text), ['Hello', 'You said: **Hello**']);
  assert.deepEqual(r.sent.find((c) => /console\/send/.test(c.url)).body.conversation, { id: 'D1', type: 'dm' });
  const l = await run(demo(NOW), [
    { wait: 20 }, { event: [{ t: 'toggle' }, 'change', { value: true }] }, { wait: 20 }, { input: [{ t: 'field', p: { label: 'Code' } }, 'ABCD2345'] }, btn('Link', { t: 'sheet' }), { wait: 20 }, { snapshot: 'linked' },
  ], { data: { hash: '#link' } });
  assert.deepEqual(l.sent.find((c) => c.method === 'PUT').body, { keep: true });
  assert.deepEqual(l.sent.find((c) => /adapter\/link$/.test(c.url)).body, { code: 'ABCD2345' });
  assert.ok(find(top(l.snapshots.linked), row('Ada (phone)')));
});

test('the view: grey shapes, a reader, an iPad, an older app', async () => {
  const waiting = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/bridge', routes: Object.fromEntries(['status', 'conversations', 'card'].map((p) => [`GET /api/apps/bridge/${p}`, { json: {}, delay: 60000 }])) } });
  assert.ok(find(waiting.tree, { t: 'skeleton' }) && !find(waiting.tree, { t: 'progress' }));
  const down = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/bridge', routes: Object.fromEntries(['status', 'conversations', 'card'].map((p) => [`GET /api/apps/bridge/${p}`, { status: 502, json: { error: 'its backend does not build' } }])) } });
  assert.deepEqual([find(down.tree, { t: 'notice' }).p.text, all(down.tree.root, { t: 'button', p: { label: 'Try again' } }).length], ['its backend does not build', 1]);
  const d = demo(NOW);
  const reader = await run({ ...d, status: { ...d.status, write: false } }, [btn('Connection'), { snapshot: 'c' }]);
  assert.equal(find(reader.snapshots.c, { t: 'button', p: { label: 'Change the credentials' } }), null);
  assert.equal(find(reader.snapshots.c, { t: 'toggle' }).p.disabled, true);
  const pad = await run(d, [{ tap: row('support') }, { wait: 20 }], { caps: { ...fullCaps(), width: 'regular' } });
  assert.deepEqual(find(pad.tree, { t: 'split' }).c.map((x) => (x.p?.title ?? x.c[0].p.title)), ['Slack', 'support']);
  const caps = fullCaps();
  Object.assign(caps.prims, { picker: 3, sheet: 2, row: 4, message: 3, transcript: 3, actions: 2, list: 2, notice: 1, empty: 1, composer: 3, section: 2, toggle: 2, field: 2, screen: 3 });
  delete caps.prims.separator;
  const old = await run(d, [{ tap: row('support') }, { wait: 20 }], { caps });
  assert.ok(find(old.tree, { t: 'message' }), 'no part of it is unsupported');
});
