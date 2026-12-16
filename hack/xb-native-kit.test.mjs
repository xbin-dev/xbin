// The control kit (D350, native/spec/tree.md §14–§17): the shared vectors
// (kit-vectors.json, action-vectors.json, store-vectors.json — the Swift
// side answers the same ones), and the runtime's half of cards, actions,
// ready(), the store, on('changed') and on('refresh'). An app without the
// new wire features sees what it saw before.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';
import { runNative } from './xbn/node.mjs';

installHooks();
const XB = new URL('../web/xb-native.js', import.meta.url).href;
const { html, createRuntime } = await import(XB);
const { VOCAB, fullCaps } = await import('/vendor/xb/vocab.js');
const K = await import('/vendor/xb/kit-format.js');
const A = await import('/vendor/xb/actions.js');
const { createMemoryStore } = await import('/vendor/xb/store-memory.js');

const spec = (f) => JSON.parse(readFileSync(new URL(`../native/spec/${f}`, import.meta.url), 'utf8'));
const withFeatures = (fs, extra = {}) => ({ ...fullCaps(), features: [...fullCaps().features, ...fs], ...extra });
const BOX = { span: 2, rows: 3, cols: 4, width: 167, height: 104 };
function mk(caps, opts = {}) {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false, caps, ...opts });
  return { rt, msgs };
}

test('kit vectors: relative words, initials, meter fill, stepper, slider, figures', () => {
  const v = spec('kit-vectors.json');
  for (const x of v.relative) assert.equal(K.relativeWords(x.at, x.now), x.words, JSON.stringify(x));
  for (const x of v.initials) assert.equal(K.initials(x.name), x.initials, x.name);
  for (const x of v.fraction) {
    const f = K.fraction(x.value ?? undefined, x.max ?? undefined);
    assert.equal(f, x.fraction);
    assert.equal(K.percent(f), x.percent);
  }
  for (const x of v.step) {
    const o = { min: x.min, max: x.max, step: x.step };
    assert.equal(K.stepTo(x.value ?? undefined, x.dir, o), x.next, JSON.stringify(x));
    assert.equal(K.canStep(x.value ?? undefined, x.dir, o), x.can, JSON.stringify(x));
  }
  for (const x of v.snap) assert.equal(K.snap(x.value, { min: x.min, max: x.max, step: x.step }), x.snapped, JSON.stringify(x));
  for (const x of v.figure) assert.equal(K.figure(x.value, x.unit), x.figure);
});

test('action vectors: what the app runs and what it refuses', () => {
  const v = spec('action-vectors.json');
  for (const x of v.actions) {
    const r = A.checkAction(x.action, { self: v.self, known: x.known ?? [], valued: !!x.valued });
    if (x.refused) assert.ok(r.error, `${x.about}: refused`);
    else assert.deepEqual(r.ok, x.ok, x.about);
  }
  for (const x of v.bodies) assert.deepEqual(A.callBody(x.body, x.value) ?? null, x.sends);
});

test('store vectors: get, set, delete, keys under the limits', async () => {
  const v = spec('store-vectors.json');
  const s = createMemoryStore({ limits: v.limits });
  for (const st of v.steps) {
    let got;
    try { got = { result: await s.handle(st.req) }; } catch (e) { got = { error: e.code }; }
    if ('error' in st) assert.equal(got.error, st.error, JSON.stringify(st.req));
    else assert.deepEqual(got.result, st.result, JSON.stringify(st.req));
    assert.equal(s.used, st.used, `used after ${JSON.stringify(st.req)}`);
  }
});

test('a call action never reaches xbind or another tile: the runner refuses it before any request', async () => {
  const fetched = [];
  const fetch = async (p) => { fetched.push(p); return new Response('{}', { status: 200 }); };
  for (const path of ['/api/xbin/delegate/requests/r1/approve', '/api/xbin/delegate/changesets/c1/approve', '/api/apps/other/x', '../x', 'https://evil.example/']) {
    const r = await A.runAction({ call: { path } }, { self: 'apps/counter', fetch });
    assert.equal(r.refused, true, path);
  }
  assert.deepEqual(fetched, []);
  const r = await A.runAction({ call: { method: 'PUT', path: 'limit', then: 'refresh' } }, { self: 'apps/counter', value: 7, valued: true, fetch, refresh: () => fetched.push('refresh') });
  assert.equal(r.ok, true);
  assert.deepEqual(fetched, ['/api/apps/counter/limit', 'refresh']);
});

test('cards: with `card` the widget may use the kit and knows its box; on(card) and the size class follow xbn.card', () => {
  const { rt, msgs } = mk(withFeatures(['widget', 'cards'], { card: BOX }));
  assert.equal(rt.native.supports('cards'), true);
  assert.deepEqual(rt.native.card, BOX);
  assert.equal(rt.native.widgetSize, 'small');
  const heard = [];
  rt.native.on('card', (b) => heard.push(['card', b.span]));
  rt.native.on('widgetsize', (s) => heard.push(['size', s]));
  rt.widget(html`<grid columns="2"><stat label="Open" value=${3}/><meter value=${0.4}/></grid>`);
  rt.flush();
  const w = msgs.find((m) => m.target === 'widget');
  assert.equal(w.root.t, 'grid');
  assert.deepEqual(w.root.c.map((c) => c.t), ['stat', 'meter']);
  assert.ok(!msgs.some((m) => m.op === 'diag' || m.op === 'error'), JSON.stringify(msgs));
  assert.equal(rt.xbn.card({ span: 4, rows: 3, cols: 4, width: 358, height: 104 }), true);
  assert.equal(rt.xbn.card({ span: 4, rows: 3, cols: 4, width: 358, height: 104 }), false, 'the same box again: nothing');
  assert.equal(rt.xbn.card({ span: 99, rows: 3 }), false, 'not a box');
  assert.deepEqual(heard, [['card', 4], ['size', 'wide']]);
  assert.equal(rt.native.card.span, 4);
});

test('an app before cards: a kit primitive in the widget is unsupported (its standard card); an old one outside rev 1\'s list is dropped as before', () => {
  const { rt, msgs } = mk(withFeatures(['widget'], { prims: Object.fromEntries(Object.entries(fullCaps().prims).filter(([k]) => !['grid', 'stat', 'meter', 'kv', 'group', 'time', 'avatar', 'stepper', 'slider', 'skeleton'].includes(k))) }));
  assert.equal(rt.native.card, null);
  assert.equal(rt.native.supports('cards'), false);
  rt.widget(html`<stack><stat label="Open" value=${3}/><toggle label="On" value=${true}/><text>ok</text></stack>`);
  rt.flush();
  const errs = msgs.filter((m) => m.op === 'error');
  assert.deepEqual(errs.map((m) => [m.kind, m.target, m.message]), [['unsupported', 'widget', 'the app does not support <stat>']]);
  const d = msgs.filter((m) => m.op === 'diag').map((m) => m.code);
  assert.deepEqual(d, ['widget-tag'], 'toggle: dropped with widget-tag, as before D350');
  const w = msgs.find((m) => m.target === 'widget' && m.op === 'mount');
  assert.deepEqual(w.root.c.map((c) => c.t), ['text']);
  // cardState says nothing to such an app
  rt.native.cardState({ state: 'loading' });
  assert.ok(!msgs.some((m) => m.op === 'cardState'));
});

test('a new kit prop on an older kit app is unsupported, so the app can say "update the app" over its kept card', () => {
  const caps = withFeatures(['widget', 'cards'], { card: BOX, prims: { ...fullCaps().prims, button: 2 } });
  const { rt, msgs } = mk(caps);
  rt.widget(html`<button style="tinted" size="s">Go</button>`);
  rt.flush();
  assert.deepEqual(msgs.filter((m) => m.op === 'error').map((m) => [m.target, m.message]),
    [['widget', 'the app does not support <button> style (rev 3)'], ['widget', 'the app does not support <button> size (rev 3)']]);
});

test('actions: a broken one is dropped with bad-action; a good one rides the wire as the tile wrote it', () => {
  const { rt, msgs } = mk(fullCaps(), { self: 'apps/shop' });
  rt.render(html`<screen><section>
    <button action=${{ call: { path: '/api/apps/other/x' } }}>A</button>
    <button action=${{ call: { method: 'PUT', path: 'limit', body: { n: 1 } } }}>B</button>
    <stepper value=${2} action=${{ open: 'x' }}/>
    <kv rows=${[{ label: 'a', value: '1', action: { copy: 'x', web: 'y' } }, { label: 'b', value: 2, action: { open: 'orders' } }]}/>
  </section></screen>`);
  rt.flush();
  const d = msgs.filter((m) => m.op === 'diag');
  assert.deepEqual(d.map((m) => m.code), ['bad-action', 'bad-value', 'bad-action', 'bad-action'], "the stepper's open: an unknown field of its action (bad-value), then refused");
  const tree = rt.tree.root.c[0].c;
  assert.equal(tree[0].p.action, undefined);
  assert.deepEqual(tree[1].p.action, { call: { method: 'PUT', path: 'limit', body: { n: 1 } } });
  assert.equal(tree[2].p.action, undefined);
  assert.deepEqual(tree[3].p.rows, [{ label: 'a', value: '1' }, { label: 'b', value: '2', action: { open: 'orders' } }]);
});

test('ready(): once, after the trees rendered so far; meta carries the live mark', () => {
  const { rt, msgs } = mk(withFeatures(['widget', 'cards'], { card: BOX }));
  rt.render(html`<screen title="A"/>`);
  rt.widget(html`<skeleton kind="stat"/>`);
  rt.native.ready();
  rt.native.ready();
  assert.deepEqual(msgs.map((m) => [m.op, m.target]), [['mount', undefined], ['mount', 'widget'], ['ready', undefined]]);
  assert.equal(rt.readySent, true);
  rt.native.meta({ live: 'needs', badge: 2 });
  rt.native.meta({ live: 'sideways' });
  assert.deepEqual(msgs.slice(-2), [{ op: 'meta', badge: '2', live: 'needs' }, { op: 'meta', live: null }]);
  rt.native.cardState({ state: 'error', text: 'The backend is down' });
  rt.native.cardState(null);
  assert.deepEqual(msgs.slice(-2), [{ op: 'cardState', state: 'error', text: 'The backend is down' }, { op: 'cardState', state: null }]);
});

test('the store: the app\'s through calls with `store`, else this runtime\'s memory; bad keys and values reject at once', async () => {
  const { rt, msgs } = mk(withFeatures(['store']));
  const p = rt.native.store.set('api:/x', { a: 1 });
  const call = msgs.find((m) => m.op === 'call');
  assert.deepEqual(call, { op: 'call', id: call.id, what: 'store', args: { op: 'set', key: 'api:/x', value: { a: 1 } } });
  rt.xbn.resolve(call.id, true);
  assert.equal(await p, undefined);
  const g = rt.native.store.get('api:/x');
  rt.xbn.resolve(msgs.at(-1).id, { a: 1 });
  assert.deepEqual(await g, { a: 1 });
  const f = rt.native.store.set('big', 'x');
  rt.xbn.resolve(msgs.at(-1).id, null, 'full: the tile\'s store is full (5 MiB)');
  await assert.rejects(f, /^Error: full:/);
  await assert.rejects(rt.native.store.set('', 1), /bad-key/);
  await assert.rejects(rt.native.store.set('k', NaN), /bad-value/);
  const n = msgs.length;
  await assert.rejects(rt.native.store.get(42), /bad-key/);
  assert.equal(msgs.length, n, 'refused before the bridge');

  const mem = mk(fullCaps());
  await mem.rt.native.store.set('draft', 'hi');
  assert.deepEqual(await mem.rt.native.store.keys(), ['draft']);
  assert.equal(await mem.rt.native.store.delete('draft'), true);
  assert.equal(await mem.rt.native.store.get('draft'), null);
  assert.ok(!mem.msgs.length, 'memory: no message');
});

test('on(changed): from the app with `changed`, else the document\'s own event stream (its own tile only)', () => {
  let sub = null;
  const events = (cb) => { sub = cb; return () => { sub = null; }; };
  const a = mk(fullCaps(), { self: 'apps/shop', events });
  const heard = [];
  const off = a.rt.native.on('changed', (d) => heard.push(d.keys));
  assert.ok(sub, 'subscribed');
  sub({ type: 'tile-changed', component: 'apps/shop', data: { keys: ['orders'] } });
  sub({ type: 'tile-changed', component: 'apps/other', data: { keys: ['x'] } });
  sub({ type: 'reload', component: 'apps/shop' });
  off();
  assert.equal(sub, null, 'the last listener gone: unsubscribed');
  assert.deepEqual(heard, [['orders']]);

  let subscribed = false;
  const b = mk(withFeatures(['changed']), { self: 'apps/shop', events: () => { subscribed = true; return () => {}; } });
  const got = [];
  b.rt.native.on('changed', (d) => got.push(d));
  assert.equal(subscribed, false, 'the app delivers it: no socket of its own');
  assert.equal(b.rt.xbn.changed({ keys: ['a', 7, 'b'] }), true);
  assert.equal(b.rt.xbn.changed(null), true);
  assert.deepEqual(got, [{ keys: ['a', 'b'] }, { keys: [] }]);
});

test('on(refresh): a pull or an action\'s then', () => {
  const { rt } = mk(fullCaps());
  assert.equal(rt.xbn.refresh('pull'), false, 'nobody listens');
  const got = [];
  rt.native.on('refresh', (r) => got.push(r.reason));
  rt.xbn.refresh('pull'); rt.xbn.refresh('action'); rt.xbn.refresh('nonsense');
  assert.deepEqual(got, ['pull', 'action', 'pull']);
  assert.throws(() => rt.native.on('nope', () => {}), /unknown event/);
});

test('the node runner plays the app: a card with a stepper whose call reaches the backend, then a refresh', async () => {
  const entry = new URL('../native/fixtures/card-stepper/native.js', import.meta.url).pathname;
  const data = {
    self: 'apps/heat', now: Date.parse('2026-09-21T14:13:20Z'),
    routes: { 'GET /api/apps/heat/target': [{ json: { target: 21 } }, { json: { target: 22 } }], 'PUT /api/apps/heat/target': { json: { ok: true } } },
  };
  const r = await runNative({ entry, data, card: { span: 2, rows: 2, cols: 4, width: 167, height: 52 }, store: true,
    steps: [{ event: { k: 'r.1', type: 'change', payload: { value: 22 }, target: 'widget' } }] });
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.requests.map((q) => `${q.method} ${q.url}`), ['GET /api/apps/heat/target', 'PUT /api/apps/heat/target', 'GET /api/apps/heat/target']);
  assert.deepEqual(r.requests[1].body, { value: 22 });
  assert.deepEqual(r.actions.map((x) => [x.kind, x.ok, x.refresh]), [['call', true, true]]);
  assert.equal(r.widget.root.c[1].p.value, 22);
  assert.equal(r.ready, true);
  assert.deepEqual(r.store, { 'api:/target': { etag: null, body: { target: 22 } } });
});
