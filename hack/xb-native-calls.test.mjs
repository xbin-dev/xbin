// What a tile's code may ask the app to do (D420–D422): the shared vectors of
// native/spec/action-vectors.json (`opens`, `calls` — XbinCore's NativeCallsTests
// answer the same), and the runtime's half: a call per wire feature, its plain
// refusal without one, an undo that runs once whichever way it is asked, and
// ids that mean nothing to the runtime after a reload.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const XB = new URL('../web/xb-native.js', import.meta.url).href;
const { html, createRuntime } = await import(XB);
const { fullCaps } = await import('/vendor/xb/vocab.js');
const A = await import('/vendor/xb/actions.js');
const C = await import('/vendor/xb/calls.js');

const V = JSON.parse(readFileSync(new URL('../native/spec/action-vectors.json', import.meta.url), 'utf8'));
const withCalls = (over = {}) => { const c = fullCaps(); return { ...c, features: [...c.features, ...C.CALLS], ...over }; };
function mk(caps = withCalls(), opts = {}) {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false, caps, self: 'apps/counter', ...opts });
  return { rt, nat: rt.native, msgs, calls: (what) => msgs.filter((m) => m.op === 'call' && (!what || m.what === what)) };
}
const tick = () => new Promise((r) => setImmediate(r));

test('open vectors: what leaves for the system, and what the control says', () => {
  assert.ok(V.opens.length >= 60);
  for (const x of V.opens) {
    const r = A.checkOpen(x.url);
    if (x.refused) { assert.ok(r.error, `${x.about}: refused, got ${JSON.stringify(r)}`); continue; }
    assert.deepEqual(r, x.ok, x.about);
    assert.equal(A.openWords(r), x.says, x.about);
  }
  for (const v of [undefined, null, 3, {}, ['https://example.com/']]) assert.ok(A.checkOpen(v).error);
});

test('call vectors: a tile\'s arguments as the app reads them', () => {
  assert.ok(V.calls.length >= 45);
  for (const x of V.calls) {
    const r = C.checkCall(x.what, x.args, { self: V.self });
    if (x.refused) assert.ok(r.error, `${x.about}: refused, got ${JSON.stringify(r)}`);
    else assert.deepEqual(r.ok, x.ok, `${x.about}: ${r.error ?? ''}`);
  }
  for (const w of C.CALLS) assert.ok(V.calls.some((x) => x.what === w && x.ok), `${w} is in the vectors`);
  assert.ok(C.checkCall('toString', {}).error && C.checkCall('constructor', {}).error, 'no call by an object\'s own names');
});

test('open: with open.schemes a draft, a number, a message and an http page; without it https alone', async () => {
  const { nat, rt, calls } = mk();
  const done = nat.open('MAILTO:ada@example.com?subject=Hi');
  nat.open('http://example.com/');
  assert.deepEqual(calls('open').map((c) => c.args.url), ['mailto:ada@example.com?subject=Hi', 'http://example.com/']);
  rt.xbn.resolve(calls('open')[0].id, true);
  assert.equal(await done, true);
  for (const url of ['javascript:alert(1)', ' https://example.com/', 'mailto:a@b.c?attach=/etc/passwd', 'tel:*21*0900#', undefined]) {
    await assert.rejects(nat.open(url), /^Error: xbin\.native\.open: /, String(url));
  }
  assert.equal(calls('open').length, 2, 'nothing refused was sent');

  const c = withCalls(); c.features = c.features.filter((f) => f !== 'open.schemes');
  const old = mk(c);
  await assert.rejects(old.nat.open('mailto:ada@example.com'), /https URLs only/);
  await assert.rejects(old.nat.open('https://ada:pw@example.com/'), /no user or password/);
  old.nat.open('https://example.com/');
  assert.equal(old.calls('open').length, 1);
});

test('a link action to Mail, the phone or Messages needs open.schemes; http never is one', () => {
  const draw = (caps, link) => { const m = mk(caps); m.rt.render(html`<screen title="x"><section><button action=${{ link }}>Write</button></section></screen>`); m.rt.flush(); return m.msgs; };
  const c = withCalls(); c.features = c.features.filter((f) => f !== 'open.schemes');
  assert.deepEqual(draw(withCalls(), 'mailto:ada@example.com').filter((m) => m.op !== 'mount'), []);
  assert.deepEqual(draw(c, 'mailto:ada@example.com').filter((m) => m.op === 'error').map((m) => m.message), ['the app does not support <button> action link mailto: (open.schemes)']);
  assert.deepEqual(draw(c, 'https://example.com/').filter((m) => m.op === 'error'), []);
  assert.deepEqual(draw(withCalls(), 'http://example.com/').filter((m) => m.op === 'diag').map((m) => m.code), ['bad-action']);
});

test('an app without a call: it rejects at once in a plain sentence; haptic does nothing', async () => {
  const { nat, calls } = mk(fullCaps());
  for (const [name, args] of [['toast', [{ text: 'x' }]], ['choose', [{ options: [{ id: 'a', label: 'A' }] }]], ['preview', ['a.png']], ['contact', [{}]], ['scan', []],
    ['addEvent', [{ title: 'x', start: 0 }]]]) {
    assert.equal(nat.supports(name), false);
    await assert.rejects(nat[name](...args), new RegExp(`^Error: xbin\\.native\\.${name}: this version of the app can't do it`));
  }
  assert.throws(() => nat.undo('Archive', () => {}), /xbin\.native\.undo: this version of the app/);
  assert.equal(nat.haptic('success'), undefined);
  assert.equal(calls().length, 0);
});

test('a toast: its undo runs once, by the button or by a shake, and the promise says so', async () => {
  const { rt, nat, calls } = mk();
  let ran = 0;
  const p = nat.toast({ text: 'Archived', icon: 'archive', undo: () => { ran++; } });
  const c = calls('toast')[0];
  assert.deepEqual({ ...c.args, undo: typeof c.args.undo }, { text: 'Archived', icon: 'archive', action: 'Undo', undo: 'string' });
  // the app's way: it asks for the undo, then answers
  assert.equal(rt.xbn.undo(c.args.undo), true);
  assert.equal(rt.xbn.undo(c.args.undo), false, 'a second time does nothing');
  rt.xbn.resolve(c.id, 'action');
  assert.equal(await p, 'action');
  assert.equal(ran, 1);
  // an app that only answers: the runtime runs it
  const q = nat.toast({ text: 'Deleted', undo: async () => { ran++; } });
  rt.xbn.resolve(calls('toast')[1].id, 'action');
  assert.equal(await q, 'action');
  assert.equal(ran, 2);
  // gone, replaced, and what an app of another day may answer; a toast's undo outlives it
  const g = nat.toast({ text: 'Moved', undo: () => { ran++; } });
  rt.xbn.resolve(calls('toast')[2].id, 'gone');
  assert.equal(await g, 'gone');
  assert.equal(rt.xbn.undo(calls('toast')[2].args.undo), true, 'a shake after the toast went');
  assert.equal(ran, 3);
  const r = nat.toast({ text: 'x' }); rt.xbn.resolve(calls('toast')[3].id, 'replaced'); assert.equal(await r, 'replaced');
  const w = nat.toast({ text: 'x' }); rt.xbn.resolve(calls('toast')[4].id, { odd: 1 }); assert.equal(await w, 'gone');
  await assert.rejects(nat.toast({ text: '' }), /xbin\.native\.toast: no text/);
  await assert.rejects(nat.toast(), /no text/);
});

test('undo: a function that withdraws it; an undo that throws is reported; the app\'s refusal drops it', async () => {
  const { rt, nat, calls, msgs } = mk();
  let ran = [];
  const back = nat.undo('Archive', () => ran.push('a'));
  const a = calls('undo')[0];
  assert.equal(a.args.label, 'Archive');
  back(); back();
  assert.deepEqual(calls('undo')[1].args, { id: a.args.id, drop: true });
  assert.equal(calls('undo').length, 2, 'taken back once');
  assert.equal(rt.xbn.undo(a.args.id), false);
  nat.undo('Move', () => { throw new Error('offline'); });
  assert.equal(rt.xbn.undo(calls('undo')[2].args.id), true);
  nat.undo('Label', async () => { throw new Error('offline too'); });
  assert.equal(rt.xbn.undo(calls('undo')[3].args.id), true);
  await tick();
  assert.deepEqual(msgs.filter((m) => m.op === 'error').map((m) => [m.kind, m.where]), [['uncaught', 'undo'], ['uncaught', 'undo']]);
  nat.undo('Hide', () => ran.push('h'));
  const h = calls('undo').at(-1);
  rt.xbn.resolve(h.id, null, 'not in front');
  await tick();
  assert.equal(rt.xbn.undo(h.args.id), false);
  assert.deepEqual(ran, []);
  assert.throws(() => nat.undo('x'), /fn a function/);
  assert.throws(() => nat.undo('', () => {}), /no label/);
});

test('at most twenty undos wait: the oldest goes', () => {
  const { rt, nat, calls } = mk();
  const ran = [];
  for (let i = 0; i < 25; i++) nat.undo(`Step ${i}`, () => ran.push(i));
  const ids = calls('undo').map((c) => c.args.id);
  assert.deepEqual(ids.map((id) => rt.xbn.undo(id)), ids.map((_, i) => i >= 5));
  assert.deepEqual(ran, Array.from({ length: 20 }, (_, i) => i + 5));
});

test('after a reload the ids of the runtime before mean nothing', () => {
  const before = mk(), after = mk();
  let ran = 0;
  before.nat.undo('Archive', () => { ran++; });
  after.nat.undo('Delete everything', () => { ran++; });
  const old = before.calls('undo')[0].args.id;
  assert.notEqual(old, after.calls('undo')[0].args.id);
  assert.equal(after.rt.xbn.undo(old), false);
  for (const id of [undefined, null, '', 'constructor', '__proto__', { toString: () => old }]) assert.equal(after.rt.xbn.undo(id), false);
  assert.equal(ran, 0);
});

test('haptic is fire and forget; choose, preview, contact, scan and addEvent answer what the app answers', async () => {
  const { rt, nat, calls, msgs } = mk();
  assert.equal(nat.haptic('success'), undefined);
  assert.deepEqual(calls('haptic')[0].args, { kind: 'success' });
  assert.equal(rt.xbn.resolve(calls('haptic')[0].id, true), false, 'nobody waits for it');
  nat.haptic('buzz');
  assert.equal(calls('haptic').length, 1);
  assert.deepEqual(msgs.filter((m) => m.op === 'diag').map((m) => m.code), ['bad-value']);

  const answers = { choose: 'b', preview: true, contact: [{ name: 'Ada', value: 'ada@example.com' }], scan: { text: 'x', format: 'qr' }, addEvent: 'saved' };
  const asked = {
    choose: nat.choose({ title: 'Move to', options: [{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }] }),
    preview: nat.preview(['a.pdf', { src: 'b.pdf', name: 'B' }], 1),
    contact: nat.contact({ kind: 'email', multiple: true }),
    scan: nat.scan(),
    addEvent: nat.addEvent({ title: 'Lunch', start: new Date(Date.UTC(2026, 11, 27, 11)), end: '2026-12-27T12:00:00Z' }),
  };
  assert.deepEqual(calls('preview')[0].args, { files: [{ src: '/c/apps/counter/a.pdf' }, { src: '/c/apps/counter/b.pdf', name: 'B' }], index: 1 });
  assert.deepEqual(calls('addEvent')[0].args, { title: 'Lunch', start: Date.UTC(2026, 11, 27, 11), end: Date.UTC(2026, 11, 27, 12), allDay: false });
  for (const [what, v] of Object.entries(answers)) { rt.xbn.resolve(calls(what)[0].id, v); assert.deepEqual(await asked[what], v, what); }
  await assert.rejects(nat.preview('/c/apps/other/a.pdf'), /xbin\.native\.preview: "\/c\/apps\/other\/a\.pdf" is not a file of this tile/);
  await assert.rejects(nat.choose({ options: [] }), /xbin\.native\.choose: no options/);
  const no = nat.scan();
  rt.xbn.resolve(calls('scan')[1].id, null, 'scan: only while the tile is in front');
  await assert.rejects(no, /only while the tile is in front/);
});
