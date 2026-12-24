// hack/agent-first.test.mjs — which Agent tab of a page reads its
// conversation first (web/agent-first.js, D417): the one in view, before any
// hidden one, whichever was mounted first. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFirst, shownNow, leaveFirst, catalog, savable } from '../web/agent-first.js';

const turn = () => new Promise((r) => { setTimeout(r, 2); });
function reads() {
  const began = [], end = new Map();
  const read = (n) => () => { began.push(n); return new Promise((ok, no) => end.set(n, { ok, no })); };
  return { began, end, read };
}

test('the tab in view reads at once, the hidden ones after it, one at a time', async () => {
  const { began, end, read } = reads();
  const got = ['a', 'b', 'c'].map((n) => readFirst(n, n !== 'c', read(n))); // (the one in view is mounted last)
  assert.deepEqual(began, ['c'], 'at once: nothing is waited for');
  await turn();
  assert.deepEqual(began, ['c']);
  end.get('c').ok(3);
  assert.equal(await got[2], 3);
  await turn();
  assert.deepEqual(began, ['c', 'a']);
  end.get('a').no(new Error('404')); // a session that is gone holds up nobody
  await assert.rejects(got[0], /404/);
  await turn();
  assert.deepEqual(began, ['c', 'a', 'b']);
  end.get('b').ok();
  await got[1];
});

test('a hidden tab that is shown waits no longer; one that closed is not read', async () => {
  const { began, end, read } = reads();
  const seen = readFirst('v', false, read('v')), a = readFirst('a', true, read('a')), b = readFirst('b', true, read('b')), c = readFirst('c', true, read('c'));
  await turn();
  shownNow('b');
  await turn();
  assert.deepEqual(began, ['v', 'b']);
  leaveFirst('a');
  assert.equal(await a, undefined);
  end.get('v').ok();
  await seen;
  await turn();
  assert.deepEqual(began, ['v', 'b'], 'one in view still reads');
  end.get('b').ok();
  await b;
  await turn();
  assert.deepEqual(began, ['v', 'b', 'c']);
  end.get('c').ok();
  await c;
  shownNow('c'); leaveFirst('c'); // no one waits: nothing
});

test('no tab in view reads: a hidden one starts by itself', async () => {
  const { began, end, read } = reads();
  const a = readFirst('a', true, read('a'));
  await turn();
  assert.deepEqual(began, ['a']);
  end.get('a').ok();
  await a;
});

test('the catalog is asked once by the tabs that mount together', async () => {
  const asked = [], was = globalThis.fetch;
  let ok = true;
  globalThis.fetch = async (u) => { asked.push(u); return { ok, json: async () => [{ id: 'claude' }] }; };
  try {
    const [a, b] = await Promise.all([catalog('/p'), catalog('/p')]);
    assert.deepEqual([a, b, asked.length], [[{ id: 'claude' }], [{ id: 'claude' }], 1]);
    await catalog('/p');
    assert.equal(asked.length, 2, 'later: as it is then');
    ok = false;
    assert.equal(await catalog('/p'), null);
  } finally { globalThis.fetch = was; }
});

test('whether a coding agent has saved sign-ins: as last time, until the catalog is here', () => {
  const kept = {}, had = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: (k) => kept[k] ?? null, setItem: (k, v) => { kept[k] = String(v); } } });
  try {
    assert.equal(savable(null, 'xbin'), true, 'never seen in this browser: most have them');
    assert.equal(savable([{ id: 'xbin' }, { id: 'claude', savable: true }], 'xbin'), false);
    assert.equal(savable(null, 'xbin'), false);
    assert.equal(savable([{ id: 'claude', savable: true }], 'claude'), true);
    assert.equal(savable([{ id: 'claude', savable: true }], 'gone'), false, 'the catalog is here and has no such one');
    assert.equal(savable(null, ''), false, 'none chosen yet');
  } finally { if (had) Object.defineProperty(globalThis, 'localStorage', had); else delete globalThis.localStorage; }
});
