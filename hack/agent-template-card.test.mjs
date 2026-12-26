// hack/agent-template-card.test.mjs — the agent template's card on the xbin
// app's mobile screens (builtin-templates/agent/native/card.js, D350) at its
// edges, in node with hack/xbn/node.mjs: an app without the kit's cards gets
// no widget and no request (it shows its standard card); the sealed
// workspace agent draws none; a failed first read is the app's error look; an
// empty card offers New chat; a halted agent says so; and a runtime opened
// for the whole tile (native.js) draws the card too. The card's trees at
// their sizes are fixtures (native/fixtures/tile-agent-card*). Run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { fullCaps } from '../web/xb/vocab.js';
import { cardBox } from '../web/xb/kit-format.js';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const CARD = TPL + 'native/card.js';
const NOW = Date.UTC(2026, 8, 21, 12);
const EMPTY = { needs: 0, needsTop: [], running: 0, runningTop: [], last: null, halted: false };
const ONE = {
  needs: 1, needsTop: [{ run: 7, open: 'c=7', title: 'Release notes', reason: 'question', text: 'Which branch?', at: NOW - 60000 }],
  running: 0, runningTop: [], last: null, halted: false,
};

const card = (spec) => cardBox(spec, 390);
const route = (json, status = 200) => ({ 'GET /api/apps/agent/card': status === 200 ? { json, headers: { ETag: '"e1"' } } : { status, json } });
const all = (n, t, out = []) => { if (!n) return out; if (n.t === t) out.push(n); for (const c of n.c || []) all(c, t, out); return out; };

async function run({ entry = CARD, self = 'apps/agent', routes = route(ONE), box = '4x4', caps, widget } = {}) {
  const r = await runNative({ entry, data: { now: NOW, self, routes }, card: box ? card(box) : null, caps, widget });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  return r;
}

test('an app without the kit\'s cards: no widget, no request — its standard card', async () => {
  const c = fullCaps();
  const r = await run({ box: null, widget: 'small', caps: { ...c, features: (c.features || []).filter((f) => f !== 'cards') } });
  assert.equal(r.widget, null);
  assert.deepEqual(r.requests, []);
  assert.ok(!r.messages.some((m) => m.op === 'cardState'));
});

test('the sealed workspace agent is no tile on a screen: nothing', async () => {
  const r = await run({ self: 'xbin/wsagent', routes: {} });
  assert.equal(r.widget, null);
  assert.deepEqual(r.requests, []);
});

test('a first read that fails is the app\'s error look, the loading look before it; no ready()', async () => {
  const r = await run({ routes: route({ error: 'the agent is starting' }, 503) });
  const st = r.messages.filter((m) => m.op === 'cardState');
  assert.deepEqual(st.map((m) => m.state), ['loading', 'error']);
  assert.match(st[1].text, /the agent is starting/);
  assert.equal(r.ready, false, 'no ready() without real data');
});

test('nothing yet: says so and offers New chat (an inner screen); no live mark', async () => {
  const r = await run({ routes: route(EMPTY) });
  const b = all(r.widget.root, 'button');
  assert.equal(b.length, 1);
  assert.equal(b[0].p.label, 'New chat');
  assert.deepEqual(b[0].p.action, { open: 'new' });
  assert.ok(all(r.widget.root, 'text').some((t) => /No conversations yet/.test(t.p.text)));
  assert.ok(!r.messages.some((m) => m.op === 'meta' && m.live), 'no live mark for an idle agent');
  assert.equal(r.ready, true);
});

test('halted: the card says so above what it shows', async () => {
  const r = await run({ routes: route({ ...ONE, halted: true }) });
  const n = all(r.widget.root, 'notice');
  assert.equal(n.length, 1);
  assert.match(n[0].p.text, /^Stopped/);
  assert.ok(r.messages.some((m) => m.op === 'meta' && m.live === 'needs'), 'something waits: the needs-you mark');
});

test('an approval whose words say all of it is answered on the card, by the page\'s own call naming what it answers; one that doesn\'t is opened', async () => {
  const need = (o) => ({ ...ONE, needs: 2, needsTop: [{ run: 7, open: 'c=9', title: 'Deploy', reason: 'approval', text: 'Wants to run bash', at: NOW, ...o }, { run: 8, open: 'c=8', title: 'Write', reason: 'approval', text: 'Wants to run write', at: NOW, approve: null }] });
  const r = await run({ routes: route(need({ approve: { run: 9, park: 'p1', title: 'Put it live', says: '$ make deploy' } })), box: '4xauto' });
  const row = (title) => all(r.widget.root, 'row').find((x) => x.p.title === title);
  assert.equal(row('Deploy').p.subtitle, 'Put it live\n$ make deploy');
  assert.equal(row('Deploy').p.subtitleLines, undefined, 'read to its end');
  assert.deepEqual(all(r.widget.root, 'button').filter((b) => b.p.action.call).map((b) => [b.p.label, b.p.action.call]),
    [['Approve', { path: 'runs/9/approve', body: { approve: true, park: 'p1' } }], ['Deny', { path: 'runs/9/approve', body: { approve: false, park: 'p1' } }]]);
  assert.equal(row('Write').p.subtitleLines, 1);
  // no room to read it whole: no button either
  const long = await run({ routes: route(need({ approve: { run: 9, park: 'p1', says: `bash: ${'x'.repeat(230)}` } })), box: '4x4' });
  assert.deepEqual(all(long.widget.root, 'button').filter((b) => b.p.action.call), []);
  assert.ok(all(long.widget.root, 'row').some((x) => x.p.title === 'Deploy' && x.p.subtitleLines === 1));
});

test('with nothing waiting, the last answers, as many as fit; a small card the same, a line each', async () => {
  const said = (n) => ({ run: n, open: `c=${n}`, title: `chat ${n}`, text: 'Done.', at: NOW - n * 1000 });
  const DONE = { ...EMPTY, last: said(1), answers: [said(1), said(2), said(3), said(4)] };
  const wide = await run({ routes: route(DONE), box: '4xauto' });
  assert.deepEqual(all(wide.widget.root, 'row').map((x) => x.p.title), ['chat 1', 'chat 2', 'chat 3', 'chat 4']);
  const small = await run({ routes: route(DONE), box: '2x4' });
  assert.deepEqual(all(small.widget.root, 'row').map((x) => [x.p.title, x.p.subtitle]), [['chat 1', undefined], ['chat 2', undefined]]);
  const before = await run({ routes: route({ ...EMPTY, last: said(1) }), box: '4xauto' });
  assert.deepEqual(all(before.widget.root, 'row').map((x) => x.p.title), ['chat 1'], 'a backend from before them');
});

test('a runtime opened for the whole tile (native.js) draws the card too', async () => {
  // the full view reads its own routes too (the stub of the web tests answers them); GET /card is the seed's
  const r = await runNative({
    entry: TPL + 'native.js', card: card('2x3'),
    data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs',
      seed: { me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 }, runs: [], routes: [['GET', '/card$', ONE]] } },
  });
  assert.equal(r.fatal, null);
  assert.ok(r.widget && all(r.widget.root, 'stat').length === 2, 'the card: the counts');
  assert.ok(r.tree, 'and the full view');
});

test('the card\'s inner screens are the native view\'s deep links: #new, #list, #auto', async () => {
  const { PHONE } = await import('./agent-template-native-caps.mjs');
  const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };
  const go = async (hash, steps = []) => {
    const r = await runNative({ caps: PHONE, entry: TPL + 'native.js', steps,
      data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: { me: ME, runs: [{ id: 3, title: 'plan', status: 'idle', parentId: 0, rootId: 3 }] }, ...(hash ? { hash } : {}) } });
    assert.equal(r.fatal, null);
    assert.deepEqual(r.errors, []);
    const nav = all(r.tree.root, 'nav')[0];
    return nav.c.map((s) => s.p.title);
  };
  assert.deepEqual((await go('#new')).slice(1), ['New chat'], 'opened at #new: the new chat screen over the list');
  assert.deepEqual((await go('', [{ navigate: '#new' }])).slice(1), ['New chat'], 'a live runtime told #new');
  assert.equal((await go('#list')).length, 1, '#list: the conversation list alone');
  assert.deepEqual(await go('#auto'), ['Automations'], 'a place of its own (D424)');
});
