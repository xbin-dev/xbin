// hack/agent-goes-on.test.mjs — covers web/agent-goes-on.js: a session is opened again as another and its tab goes on:
// the window is told once, what was said stays until the new session's agent is up, and only then is its log read.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { heard, gone, goesOn, between, takeBackRestart } from '../web/agent-goes-on.js';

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
