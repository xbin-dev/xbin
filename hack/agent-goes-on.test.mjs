// hack/agent-goes-on.test.mjs — covers web/agent-goes-on.js: a session is opened again as another and its tab goes on:
// the window is told once, what was said stays until the new session's agent is up, and only then is its log read.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { heard, gone, goesOn, between, keyboard, takeBackRestart } from '../web/agent-goes-on.js';

globalThis.CustomEvent ??= class { constructor(type, o) { this.type = type; Object.assign(this, o); } };
const tab = (o = {}) => ({ told: [], opened: 0, forgot: 0, isConnected: true, session: 's1', _tx: { st: { to: '' } }, dispatchEvent(e) { this.told.push(e.detail.to); },
  requestUpdate() {}, _syncDraft() { this.synced = this._draftOwn; }, _forget() { this.forgot++; }, _refetch() { this.read = (this.read || 0) + 1; }, _gone() { this.went = true; },
  async _open() { this.opened++; if (this.opens !== false) this._tx.st = { to: '' }; }, ...o });

test('the window is told which session takes its place, once, and when none could', () => {
  const a = tab();
  heard(a); a._tx.st.to = 's2'; heard(a); heard(a); a._tx.st.to = ''; heard(a);
  assert.deepEqual(a.told, ['s2', '']);
  assert.equal(gone(tab(), {}), false, 'a session that is gone is gone');
  const b = tab();
  assert.equal(gone(b, { to: 's3' }) && gone(b, { to: 's3' }), true, 'one that is another now isn\'t');
  assert.deepEqual(b.told, ['s3']);
  assert.equal(gone(tab({ restarting: true }), {}), true, 'nor one on its way');
  const st = (x, o) => between(tab({ _tx: { st: { to: '', status: 'idle', restart: null, ...x } }, ...o }));
  assert.deepEqual([st({}), st({ to: 's2' }), st({ status: 'exited' }), st({ status: 'exited', restart: { tiles: ['a'] } }), st({ to: 's2' }, { history: 's1' })], [false, true, false, true, false],
    'on its way from the moment its log says so, and a past session never');
});

test('what was said stays until the new one is up', async () => {
  const seen = [];
  const answers = [{ session: { status: 'starting' } }, null, { session: { status: 'idle' } }];
  const a = tab({ session: 's2', ended: true, _error: 'x' });
  globalThis.fetch = async (u) => { seen.push(u); const j = answers.shift(); setTimeout(() => a._moved?.()); return j ? { ok: true, json: async () => j } : { ok: false, status: 502 }; };
  const p = goesOn(a);
  assert.deepEqual([between(a), a.ended, a.synced, a.opened], [true, false, true, 0]);
  await p;
  assert.deepEqual([seen.length, a.opened, a.forgot, a.read, between(a), a._error], [3, 1, 1, 1, false, '']);
  assert.ok(seen.every((u) => u === '/api/xbin/term/sessions/s2'));
});

test('one that is another again meanwhile is left to that one; one that went is gone', async () => {
  const a = tab({ session: 's2' });
  globalThis.fetch = async () => { a.session = 's3'; return { ok: true, json: async () => ({ session: { status: 'idle' } }) }; };
  await goesOn(a);
  assert.equal(a.opened, 0);
  const b = tab({ session: 's2' });
  globalThis.fetch = async () => ({ ok: false, status: 404 });
  await goesOn(b);
  assert.deepEqual([b.went, between(b), b.opened], [true, false, 0]);
});

test('Cancel takes the restart that waits back; one that is gone by then is no error', async () => {
  const calls = [];
  for (const [status, said] of [[200, undefined], [404, undefined], [403, 'no']]) {
    const a = tab();
    globalThis.fetch = async (u, o) => { calls.push([o.method, u]); return { ok: status === 200, status, json: async () => ({ error: 'no' }) }; };
    await takeBackRestart(a);
    assert.equal(a._error, said);
  }
  assert.deepEqual(calls[0], ['DELETE', '/api/xbin/term/sessions/s1/restart']);
});

test('the message line had the keyboard, or had it until the person went to what opens the session again', () => {
  const heard = {}, root = (name) => ({ name, addEventListener: (t, f) => { (heard[name] ??= {})[t] = f; }, removeEventListener: (t) => { delete heard[name][t]; } });
  const own = root('own'), frame = root('frame'); globalThis.document = root('document');
  const a = { renderRoot: own, getRootNode: () => frame }, stop = keyboard(a);
  const el = (localName, field = false) => ({ localName, matches: () => field }), line = [el('textarea', true), el('bx-chat-composer'), own];
  // (what a listener is given: the path as far as the event goes, and that is where its last root is)
  const at = (type, ...path) => { heard[path.at(-1).name][type]({ type, composedPath: () => path }); return !!a.hadLine; };
  assert.equal(at('focusin', ...line), true);
  assert.equal(at('pointerdown', el('button'), el('bx-session-tiles'), own, frame, document), true, 'a press on "6 tiles"');
  assert.equal(at('focusin', el('input', true), el('bx-tile-picker'), el('bx-session-tiles'), own), true, 'the list\'s own search');
  assert.equal(at('focusin', el('button'), el('bx-dialog'), frame), true, 'a question of the window');
  assert.equal(at('focusin', el('textarea', true), el('bx-terminal'), frame), false, 'the shell beside it');
  for (const [what, ...path] of [['the conversation', el('div'), own, frame, document], ['another tile', el('bx-frame'), document], ['Send', el('button'), el('bx-chat-composer'), own]]) {
    at('focusin', ...line);
    assert.equal(at(what === 'Send' ? 'focusin' : 'pointerdown', ...path), false, what);
  }
  stop();
  assert.deepEqual(Object.values(heard), [{}, {}, {}]);
  delete globalThis.document;
});
