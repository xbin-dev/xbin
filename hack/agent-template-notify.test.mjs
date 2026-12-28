// hack/agent-template-notify.test.mjs — the agent template's notify_user
// card (D347): its family and glyph, its reading, and the outcome chip read
// from the backend's answer (_backend/notify.go notifyAnswer, whose words
// are pinned in notify_test.go TestNotifyUserAnswers — the strings below
// are those answers). One model module draws it in the web page and the
// native view (model/fold.js → model/tool-heads.js). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const TPL = new URL('../builtin-templates/agent/', import.meta.url);
const T = await import(new URL('model/tool-heads.js', TPL).href);
const UI = (await import('node:fs')).readFileSync(new URL('native/ui.js', TPL), 'utf8');

const a = (o) => JSON.stringify(o);

test('notify_user is a card of its own: a bell, what it sent, and at what level', () => {
  assert.equal(T.family('notify_user'), 'notify');
  assert.equal(T.ICON.notify, 'bell', 'the web glyph');
  assert.match(UI, /notify: 'bell'/, 'the native view\'s glyph (native/ui.js FAMILY_ICON)');
  assert.equal(T.headline('notify_user', a({ title: 'ACME is below 100' })), 'Notify: ACME is below 100');
  assert.equal(T.headline('notify_user', a({ title: 'ACME is below 100', level: 'important' })), 'Notify (important): ACME is below 100');
  assert.equal(T.headline('notify_user', a({ title: 'x', summary: 'Tell Ada the price dropped' })), 'Tell Ada the price dropped', 'the summary heads it');
  assert.deepEqual(T.argsShown(a({ title: 'x', level: 'quiet', summary: 's' })), { title: 'x', level: 'quiet' }, 'the card lists what it sent');
});

test('its outcome says what was sent, to whom and at what level — the backend\'s every answer', () => {
  const cases = [
    ['Listed in alice\'s notifications as important. Opening it opens this conversation.', { text: 'important → alice', tone: 'ok' }],
    ['Listed in alice\'s notifications as normal. You asked important: their settings hold this agent\'s notifications to normal. Opening it opens this conversation.',
      { text: 'normal → alice', tone: '' }],
    ['Handed to xbin for alice: this xbind keeps no notification inbox and no levels. Opening it opens this conversation.',
      { text: 'push → alice', tone: 'ok' }],
    // a conversation kept from before D391 says "Sent to"
    ['Sent to alice as important. Opening it opens this conversation.', { text: 'important → alice', tone: 'ok' }],
    ['Sent to alice as normal. You asked important: their settings hold this agent\'s notifications to normal. Opening it opens this conversation.',
      { text: 'normal → alice', tone: '' }],
    ['Sent to alice as normal. You asked important: this conversation already sent 2 important notifications in the last hour (at most 2 an hour). Opening it opens this conversation.',
      { text: 'normal → alice', tone: '' }],
    ['Kept in alice\'s inbox as quiet: not pushed, not counted. You asked normal: you already sent 3 notifications this turn (at most 3 a turn). Opening it opens this conversation.',
      { text: 'quiet → alice', tone: '' }],
    ['Kept in alice\'s inbox as quiet: not pushed, not counted. Opening it opens this project.', { text: 'quiet → alice', tone: '' }],
    ['Sent to alice as a push to their phone: this xbind keeps no notification inbox and no levels. Opening it opens this conversation.',
      { text: 'push → alice', tone: 'ok' }],
    ['Not sent: alice has turned this agent\'s notifications off. Your answer stays in this conversation.', { text: 'not sent', tone: 'bad' }],
    ['Not sent: this xbind keeps no notification inbox, so a quiet notification has nowhere to go. Your answer stays in this conversation.',
      { text: 'not sent', tone: 'bad' }],
  ];
  for (const [answer, want] of cases) assert.deepEqual(T.outcome('notify_user', answer), want, answer);
  assert.equal(T.outcome('notify_user', '(running…)'), null, 'nothing while it goes out');
  assert.equal(T.outcome('notify_user', 'error: level is quiet, normal or important (not "urgent")'), null, 'an error is the card\'s error state');
});

// ---- the two kinds (D438): how what it told stands, and its end -----------------------------------------

globalThis.xbin = { self: 'apps/agent', fetch: () => Promise.reject(new Error('no backend here')) };
const { Session } = await import(new URL('model/session.js', TPL).href);
const { turnsOf } = await import(new URL('model/turns.js', TPL).href);
const { TOLD, toldOf, toldKey } = await import(new URL('model/told.js', TPL).href);
const { runNative } = await import('./xbn/node.mjs');
const { PHONE, BEFORE, OLD } = await import('./agent-template-native-caps.mjs');
const { chatScenes } = await import(new URL('test/native-shots-chat.mjs', TPL).href);

test('today\'s answers: one that isn\'t quiet says how it ends, and that it ended is a chip', () => {
  const cases = [
    ['Listed in alice\'s notifications as important. Opening it opens this conversation. It stays in front of them until it is done: when you find it settled, or they say so, end it with notify_user {"key": "k", "done": true}.',
      { text: 'important → alice', tone: 'ok' }],
    ['Kept in alice\'s inbox as quiet: no sound, not counted, and gone once they looked at it. Opening it opens this conversation.', { text: 'quiet → alice', tone: '' }],
    ['Ended invoice-17: it is off their screens.', { text: 'done', tone: 'ok' }],
    ['Nothing stands under the key invoice-71: it was ended already, went quiet, or was never sent.', { text: 'nothing stood', tone: '' }],
  ];
  for (const [answer, want] of cases) assert.deepEqual(T.outcome('notify_user', answer), want, answer);
  assert.equal(T.headline('notify_user', a({ key: 'invoice-17', done: true })), 'Settled: invoice-17');
});

test('the one rule is said in the same words by the template and by xbind\'s own agents', async () => {
  const { readFileSync } = await import('node:fs');
  const rule = (path, name) => new RegExp(`const ${name} = ("[^"]*") \\+\\s*("[^"]*")`).exec(readFileSync(new URL(path, import.meta.url), 'utf8')).slice(1, 3).map((x) => JSON.parse(x)).join('');
  assert.equal(rule('../builtin-templates/agent/_backend/notify.go', 'notifyRule'), rule('../internal/push/door.go', 'NotifyRule'));
});

const NOTICE = { id: 9, state: 'open', level: 'important', needs: true };
// a session with one conversation: the person asked, the agent told them
function told(notice, view = {}) {
  const s = new Session('/api/apps/agent', { change() {}, frame() {} }, {});
  s.ui.me = () => 'alice';
  const m = (id, role, content, x = {}) => ({ id, runId: 1, seq: id, role, content, created: 100 + id, ...x });
  s.views.set(1, { access: 'owner', run: { id: 1, rootId: 1, parentId: 0, status: 'idle' }, messages: [m(1, 'user', 'look'), m(2, 'assistant', '', { toolCalls: [{ id: 'n1', function: { name: 'notify_user', arguments: a({ title: 'Pay it', key: 'k' }) } }] }),
    m(3, 'tool', 'Listed in alice\'s notifications as important.', { toolCallId: 'n1', name: 'notify_user', ...(notice ? { notice } : {}) }), m(4, 'assistant', 'It is late.')], steps: [], links: [], messageFiles: {}, queued: [], ...view });
  s.sel = 1;
  const block = () => s.blocks(1).find((b) => b.k === 'tool');
  return { s, block, of: () => toldOf(s, block()) };
}

test('how it stands, for who reads: open with its button, done and by whom, told again since; nothing for a quiet one', () => {
  assert.equal(told(null).of(), null);
  const t = told(NOTICE).of();
  assert.deepEqual([t.state, t.words, t.can, t.needs], ['open', TOLD.open, true, true]);
  assert.equal(told({ ...NOTICE, needs: false }).of().words, 'Still open', 'to know, not to do');
  assert.equal(told(NOTICE, { access: 'viewer' }).of().can, false);
  assert.deepEqual([['agent', 'Done'], ['alice', 'Done, by you'], ['carol', 'Done, by carol'], ['', 'Done']].map(([by]) => told({ ...NOTICE, state: 'done', by }).of().words), ['Done', 'Done, by you', 'Done, by carol', 'Done']);
  assert.deepEqual([told({ ...NOTICE, state: 'again' }).of().words, told({ ...NOTICE, state: 'again' }).of().can], [TOLD.again, false]);
});

test('Mark as done: asked once, shown at once, a refusal kept on its line; a drawn row knows to be drawn again', async () => {
  const x = told(NOTICE), calls = [];
  let answer = () => new Response('{"ok":true}');
  globalThis.window = globalThis;
  globalThis.fetch = globalThis.xbin.fetch = async (u, o = {}) => { calls.push(`${o.method || 'GET'} ${u.replace(/^.*\/apps\/agent/, '')}`); return answer(); };
  const keys = [toldKey(x.s, x.block())];
  const p = x.s.noticeDone(9);
  keys.push(toldKey(x.s, x.block()));
  assert.equal(x.of().state, 'busy');
  await Promise.all([p, x.s.noticeDone(9)]);
  keys.push(toldKey(x.s, x.block()));
  assert.deepEqual([x.of().state, x.of().words], ['done', 'Done, by you']);
  assert.deepEqual(calls, ['POST /runs/1/notices/9/done']);
  assert.equal(new Set(keys).size, 3, keys.join(' | '));
  const y = told(NOTICE);
  y.s.refresh = async () => {};
  answer = () => new Response('{"error":"it was sent again since"}', { status: 409 });
  await y.s.noticeDone(9);
  assert.deepEqual([y.of().state, y.of().can], ['open', true]);
  assert.match(y.of().err, /sent again since/);
});

test('on a phone what it told stands outside the folded work, the call a step in it', () => {
  const rows = (n) => { const x = told(n); return turnsOf(x.s.blocks(1), { status: 'idle' }).map((r) => (r.k === 'steps' || r.k === 'made' ? `${r.k}:${r.items.map((i) => i.k).join('+')}` : r.k)); };
  assert.deepEqual(rows(NOTICE), ['user', 'steps:tool', 'made:told', 'say']);
  assert.deepEqual(rows(null), ['user', 'steps:tool', 'say']);
  const x = told(NOTICE), one = turnsOf(x.s.blocks(1), {})[2];
  assert.equal(turnsOf(x.s.blocks(1), {})[2].items[0], one.items[0], 'the same item while its block is');
});

const all = (n, t, out = []) => { if (n.t === t) out.push(n); for (const c of n.c || []) all(c, t, out); return out; };
const NOW = Date.UTC(2026, 8, 21, 14, 13, 20);
async function scene(name, steps = [], caps = PHONE) {
  const [state, first, change] = chatScenes({ NOW })[name];
  const seed = change({ me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 }, runs: [], views: {}, routes: [] });
  const dir = new URL('.', TPL).pathname;
  const r = await runNative({ caps, entry: dir + 'native.js', state, data: { now: NOW, self: 'apps/agent', setup: dir + 'test/native-stub.mjs', seed: { ...seed, routes: [...seed.routes, ['POST', '/notices/9/done$', { ok: true }]] } }, steps: [...first, { wait: 60 }, ...steps] });
  assert.deepEqual([r.fatal, r.errors, r.diagnostics.filter((d) => d.level !== 'info')], [null, [], []], name);
  return { r, posts: ((r.extra && r.extra.calls) || []).filter((c) => c.method === 'POST' && /notices/.test(c.url)).map((c) => c.url.replace(/^.*\/runs/, '/runs')) };
}
const banner = (r) => all(r.tree.root || r.tree, 'notice')[0];

test('in the app: a banner with what it told and Mark as done; then that it is done', async () => {
  const { r } = await scene('told');
  const n = banner(r);
  assert.deepEqual([n.p.tone, n.p.title, n.p.text, n.c.map((b) => b.p.label)], ['warn', 'Pay invoice 17 by Friday', '4 200 € to Acme, 31 days late.', ['Mark as done']]);
  assert.equal(banner((await scene('told-know')).r).p.tone, 'info', 'nothing to do but to know it');
  const end = await scene('told', [{ tap: { t: 'button', p: { label: 'Mark as done' } } }, { wait: 60 }]);
  assert.deepEqual(end.posts, ['/runs/54/notices/9/done']);
  assert.deepEqual([banner(end.r).p.tone, banner(end.r).p.text, banner(end.r).c || []], ['ok', 'Done, by you', []]);
});

test('an app from before the folded turn has it under the call\'s card, and one whose banner takes no button under the banner', async () => {
  for (const caps of [BEFORE, OLD]) {
    const { r, posts } = await scene('told', [{ snapshot: 'open' }, { tap: { t: 'button', p: { label: 'Mark as done' } } }, { wait: 60 }], caps);
    const buttons = all(r.snapshots.open.root || r.snapshots.open, 'button').filter((b) => b.p.label === 'Mark as done');
    assert.equal(buttons.length, 1);
    assert.deepEqual(posts, ['/runs/54/notices/9/done']);
    assert.equal(banner(r).p.text, 'Done, by you');
  }
});
