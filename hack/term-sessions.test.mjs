// hack/term-sessions.test.mjs — unit tests for the browser side of the
// terminal session directory (web/term-sessions.js, D73), run by
// `make js-test`: what the frame asks the server, how a listing becomes the
// tab list, and how the legacy browser record is adopted once.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { makeStore, tabsFrom, clampActive, activeIndex, legacyKey, prefKey, vmPrefKey, layoutFromPref, layoutToPref, windowPref, visibleRows, newest, SIGNIN_PURPOSE } from '../web/term-sessions.js';

// a fetch that records calls and answers from a table
function fakeFetch(answers = {}) {
  const calls = [];
  const f = async (url, init = {}) => {
    calls.push({ url, method: init.method || 'GET', body: init.body });
    const a = answers[url] ?? answers[url.split('?')[0]];
    if (a === undefined) return { ok: false, status: 404, text: async () => '{"error":"nope"}' };
    return { ok: true, status: 200, text: async () => (a === null ? '' : JSON.stringify(a)) };
  };
  return { f, calls };
}
function fakeStorage(init = {}) {
  const m = new Map(Object.entries(init));
  return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k), has: (k) => m.has(k) };
}

test('keys', () => {
  assert.equal(legacyKey('apps/x'), 'bx-term:apps/x');
  assert.equal(prefKey('apps/x'), 'term:apps:x');
  assert.equal(prefKey('apps/deep/one'), 'term:apps:deep:one', 'no slash: the key is one URL segment');
  assert.equal(vmPrefKey('apps/deep/one'), 'termvm:apps:deep:one', 'the VM choice: its own key, one segment');
});

test('the tile\'s VM choice: its own pref, true or absent', async () => {
  const { f, calls } = fakeFetch({ '/api/xbin/prefs/termvm%3Aapps%3Ax': true });
  const st = makeStore({ fetch: f });
  assert.equal(await st.loadVM('apps/x'), true);
  await st.saveVM('apps/x', true);
  assert.equal(calls[1].method, 'PUT');
  assert.equal(calls[1].url, '/api/xbin/prefs/termvm%3Aapps%3Ax');
  assert.equal(calls[1].body, 'true');
  await st.saveVM('apps/x', false);
  assert.equal(calls[2].method, 'DELETE', 'off → no pref at all');
  assert.equal(await makeStore({ fetch: fakeFetch({}).f }).loadVM('apps/x'), false, 'never chosen → off');
  assert.equal(await makeStore({ fetch: fakeFetch({ '/api/xbin/prefs/termvm%3Aapps%3Ax': { vm: 1 } }).f }).loadVM('apps/x'), false, 'anything but true → off');
  assert.equal(await makeStore({ fetch: async () => { throw new Error('offline'); } }).loadVM('apps/x'), false, 'offline → off, never a throw');
});

test('list asks the directory for this tile and tolerates failure', async () => {
  const rows = [{ id: 'a', cwd: 'apps/x', net: 'org', gpu: 'none', api: true, name: 'build' }];
  const { f, calls } = fakeFetch({ '/api/xbin/term/sessions': rows });
  const st = makeStore({ fetch: f });
  assert.deepEqual(await st.list('apps/x'), rows);
  assert.equal(calls[0].url, '/api/xbin/term/sessions?cwd=apps%2Fx');
  const bad = makeStore({ fetch: async () => { throw new Error('offline'); } });
  assert.deepEqual(await bad.list('apps/x'), [], 'no listing → no tabs, never a throw');
  const old = makeStore({ fetch: fakeFetch({}).f });
  assert.deepEqual(await old.list('apps/x'), [], 'an xbind without the route → []');
});

test('a listing answered after a newer one started says nothing: it would bring back a session that ended', async () => {
  // the harness's tileIde pass on a loaded machine: an agent tab's session was ended right after it started; the
  // listing after its close event marked the tab ended, then a listing asked before the end answered last and
  // made it live again (bx-frame _relist reads through newest())
  let answer;
  const late = new Promise((r) => { answer = r; });
  const shell = { id: 's1', kind: 'shell' }, agent = { id: 'a1', kind: 'agent', provider: 'fake' };
  const replies = [late.then(() => [shell, agent]), Promise.resolve([shell])];
  const st = makeStore({ fetch: async () => { const rows = await replies.shift(); return { ok: true, status: 200, text: async () => JSON.stringify(rows) }; } });
  const list = newest((cwd) => st.list(cwd));
  let tabs = [{ key: 'k1', ref: 'r1', id: 's1', kind: 'shell' }, { key: 'k2', ref: 'r2', id: 'a1', kind: 'agent', provider: 'fake' }];
  const relist = async () => { const rows = await list('apps/x'); if (rows) tabs = tabsFrom(rows, tabs); };
  const before = relist(); // asked while the session still ran
  await relist();          // asked after its close event
  assert.equal(tabs.find((t) => t.id === 'a1').ended, true, 'the agent tab ended');
  answer();
  await before;
  assert.equal(tabs.find((t) => t.id === 'a1').ended, true, 'the older listing, answered last, does not bring it back');
});

test('rename and the window pref go where the server expects', async () => {
  const { f, calls } = fakeFetch({ '/api/xbin/prefs/term%3Aapps%3Ax': { open: true, active: 1, pop: { dx: 1, dy: 2, w: 3, h: 4 } } });
  const st = makeStore({ fetch: f });
  await st.rename('a', 'deploy');
  assert.equal(calls[0].method, 'PATCH');
  assert.equal(calls[0].url, '/api/xbin/term/sessions/a');
  assert.deepEqual(JSON.parse(calls[0].body), { name: 'deploy' });
  assert.deepEqual(await st.loadWindow('apps/x'), { open: true, active: 1, pop: { dx: 1, dy: 2, w: 3, h: 4 } });
  await st.saveWindow('apps/x', { open: false, active: 0, pop: null });
  assert.equal(calls[2].method, 'PUT');
  assert.equal(calls[2].url, '/api/xbin/prefs/term%3Aapps%3Ax');
  await st.saveWindow('apps/x', null);
  assert.equal(calls[3].method, 'DELETE', 'no window state → the pref goes');
  const none = makeStore({ fetch: fakeFetch({}).f });
  assert.equal(await none.loadWindow('apps/x'), null, 'never saved → null');
});

test('tabsFrom: server order, keys kept, spawning tabs kept, closed-elsewhere dropped', () => {
  const local = [
    { key: 'k1', id: 'a', net: 'org', gpu: 'none', api: true, name: 'old', baseOutdated: true },
    { key: 'k2', id: 'gone', net: null, gpu: 'none', api: true, name: '' },
    { key: 'k3', id: null, net: null, gpu: 'all', api: true, name: '' },
  ];
  const server = [
    { id: 'b', net: 'internet', gpu: 'none', api: false, name: 'other browser', scopes: [{ id: 'internet' }], label: 'public' },
    { id: 'a', net: 'org', gpu: 'none', api: true, name: 'build', scopes: [{ id: 'org' }], label: 'devs-net' },
  ];
  const tabs = tabsFrom(server, local);
  assert.deepEqual(tabs.map((t) => [t.key, t.id, t.name]), [['k3', 'b', 'other browser'], ['k1', 'a', 'build']],
    'a row this browser never saw is absorbed into the spawning tab; a known id keeps its key and takes the server name');
  assert.equal(tabs[1].baseOutdated, true, 'what the session frame told the tab survives a listing');
  assert.deepEqual([tabs[0].api, tabs[0].gpu, tabs[0].net], [true, 'all', null], 'the absorbing tab keeps what it ASKED for: the server reports the clamped values, and a changed picker would restart the terminal');
  assert.deepEqual(tabs[0].scopes, [{ id: 'internet' }]);
  // the layout's ref (D202) is the local tab's, or a new one for a row first seen here
  const withRef = tabsFrom(server, local.map((t) => ({ ...t, ref: `r-${t.key}` })));
  assert.deepEqual(withRef.map((t) => t.ref), ['r-k3', 'r-k1']);
  assert.ok(tabs.every((t) => typeof t.ref === 'string' && t.ref.length > 0), 'every listed tab has a ref');
  assert.deepEqual([tabs[1].api, tabs[1].net], [true, 'org'], 'a known tab keeps its pickers too');
  // no spawning tab: the unknown row becomes a new tab with the server's (effective) pickers; spawning tabs trail
  const t2 = tabsFrom(server, [local[0], { key: 'k4', id: null, gpu: 'none' }]);
  assert.deepEqual(t2.map((t) => [t.key === 'k1' || t.key === 'k4' ? t.key : 'new', t.id]), [['k4', 'b'], ['k1', 'a']], 'one spawning tab absorbs the unknown row');
  const t3 = tabsFrom(server, [local[0]]);
  assert.deepEqual(t3.map((t) => t.id), ['b', 'a']);
  assert.deepEqual([t3[0].api, t3[0].net, t3[0].gpu], [false, 'internet', 'none'], 'a tab first seen from the server shows the effective values');
  assert.deepEqual(tabsFrom([], local).map((t) => t.id), [null], 'nothing on the server: only the spawning tab remains');
  assert.equal(clampActive(5, 2), 1); assert.equal(clampActive(-1, 2), 0); assert.equal(clampActive(1, 0), 0);
});

test('the legacy browser record is adopted once and removed', () => {
  const storage = fakeStorage({
    'bx-term:apps/x': JSON.stringify({ open: true, active: 1, pop: { dx: -10, dy: 5, w: 600, h: 300 },
      sessions: [{ id: 'a', name: 'build' }, { id: 'b', name: '' }, { id: null, name: 'pending' }] }),
    'bx-term:apps/old': JSON.stringify({ open: false, sessions: [{ id: 'z', name: 'x' }], pop: { x: 1, y: 2 } }),
  });
  const st = makeStore({ fetch: fakeFetch({}).f, storage });
  const got = st.migrateLegacy('apps/x');
  assert.deepEqual(got, { window: { open: true, active: 1, pop: { dx: -10, dy: 5, w: 600, h: 300 } }, names: { a: 'build' } });
  assert.equal(storage.has('bx-term:apps/x'), false, 'removed');
  assert.equal(st.migrateLegacy('apps/x'), null, 'second time: nothing');
  const old = st.migrateLegacy('apps/old');
  assert.equal(old.window.pop, null, 'a pre-D66 viewport-fixed {x,y} is not a pop');
  assert.equal(old.window.open, false);
  storage.setItem('bx-term:apps/bad', '{not json');
  assert.equal(st.migrateLegacy('apps/bad'), null);
  assert.equal(storage.has('bx-term:apps/bad'), false, 'garbage is removed too');
  assert.equal(makeStore({ fetch: fakeFetch({}).f, storage: undefined }).migrateLegacy('apps/x'), null, 'no storage: fine');
});

test('tabsFrom: an ended agent tab is kept (marked), a vanished shell tab is dropped, kinds carry', () => {
  const local = [
    { key: 'sh', id: 'shell-gone', kind: 'shell' },
    { key: 'ag', id: 'agent-gone', kind: 'agent', name: 'Claude' },
    { key: 'ag2', id: 'agent-live', kind: 'agent' },
  ];
  const server = [{ id: 'agent-live', kind: 'agent', provider: 'claude', status: 'idle' }];
  const tabs = tabsFrom(server, local);
  assert.deepEqual(tabs.map((t) => [t.key, t.id, !!t.ended]), [['ag2', 'agent-live', false], ['ag', 'agent-gone', true]],
    'the live agent leads (server order), the ended agent trails marked, the vanished shell is gone');
  assert.equal(tabs[0].provider, 'claude', 'provider rides the tab');
  assert.equal(tabs[1].name, 'Claude', 'an ended tab keeps its name');
  // idempotent: a second listing keeps the ended tab ended, once
  const again = tabsFrom(server, tabs);
  assert.deepEqual(again.map((t) => [t.key, !!t.ended]), [['ag2', false], ['ag', true]]);
});

test('tabsFrom: a session the person\'s workspace agent started says so (D229)', () => {
  const tabs = tabsFrom([{ id: 'a1', kind: 'agent', provider: 'claude', origin: 'agent' }, { id: 'a2', kind: 'agent', provider: 'claude' }], []);
  assert.equal(tabs[0].origin, 'agent');
  assert.ok(!('origin' in tabs[1]), 'a session its person opened carries none');
  // the mark is the server's: a later listing without it clears it
  assert.ok(!('origin' in tabsFrom([{ id: 'a1', kind: 'agent' }], tabs)[0]));
});

test('tabsFrom: a spawning tab keeps its one-shot run command when a listing absorbs it', () => {
  // the "open" event's listing can land before the terminal's session frame
  // — when bx-terminal types the command (the agent tab's one-click sign-in)
  const local = [{ key: 'k', id: null, kind: 'shell', gpu: 'none', run: 'claude /login' }];
  const tabs = tabsFrom([{ id: 's1', kind: 'shell' }], local);
  assert.deepEqual(tabs.map((t) => [t.key, t.id, t.run]), [['k', 's1', 'claude /login']]);
  assert.equal(tabsFrom([{ id: 's1', kind: 'shell' }], tabs)[0].run, 'claude /login', 'and on the next listing');
  assert.equal('run' in tabsFrom([{ id: 's2', kind: 'shell' }], [])[0], false, 'a tab first seen in a listing has none');
});

test('activeIndex: by identity, falling back to a clamped index', () => {
  const tabs = [{ key: 'a' }, { key: 'b' }, { key: 'c' }];
  assert.equal(activeIndex(tabs, 'c', 0), 2, 'found by key');
  assert.equal(activeIndex(tabs, 'zz', 1), 1, 'unknown key: the fallback index');
  assert.equal(activeIndex(tabs, 'zz', 9), 2, 'the fallback is clamped');
  assert.equal(activeIndex([], 'a', 3), 0, 'no tabs: 0');
  // the case that used to select the wrong shell: tab 0 of three dies
  const after = tabs.filter((t) => t.key !== 'a');
  assert.equal(activeIndex(after, 'b', 1), 0, 'b stays selected although its index moved');
});

test('tabsFrom: a past-session (history) tab is kept and never absorbs a server row', () => {
  const local = [{ key: 'h', id: null, kind: 'agent', history: 'old-1', name: 'old', ended: true }];
  const server = [{ id: 'agent-new', kind: 'agent', provider: 'claude', status: 'idle' }];
  const tabs = tabsFrom(server, local);
  assert.deepEqual(tabs.map((t) => [t.key === 'h' ? 'h' : 'new', t.id, t.history || null]), [['new', 'agent-new', null], ['h', null, 'old-1']],
    'the server row gets its own tab; the history tab stays, id-less, after it');
  assert.equal(tabs[1].ended, true, 'a history tab stays ended (read-only)');
  assert.deepEqual(tabsFrom([], local).map((t) => t.history), ['old-1'], 'nothing on the server: the history tab remains');
});

// covers D129 — the window pref's layout: any panel full width or beside the
// terminal, one width. Older prefs restore as they did ('split' is code
// beside the terminal, `codeW` its width); what is saved restores the same
// window in an older frame wherever it can ('split'), and the panel alone
// otherwise; the Deployments layout is never saved or restored (NP-10-2).
test('the window pref: layouts, beside the terminal, the width', () => {
  assert.deepEqual(layoutFromPref({ open: true, layout: 'split', codeW: 40 }), { layout: 'code', beside: true, paneW: 40 }, "an older frame's split");
  assert.deepEqual(layoutFromPref({ layout: 'code', codeW: 70 }), { layout: 'code', beside: false, paneW: 70 });
  assert.deepEqual(layoutFromPref({ layout: 'logs', beside: true, paneW: 33.5, codeW: 60 }), { layout: 'logs', beside: true, paneW: 33.5 }, 'paneW wins over codeW');
  assert.deepEqual(layoutFromPref({ layout: 'term', beside: true }), { layout: 'term', beside: false });
  assert.deepEqual(layoutFromPref({ layout: 'deployments', beside: true, paneW: 50 }), { paneW: 50 }, 'never restored onto Deployments');
  assert.deepEqual(layoutFromPref({ layout: 'future-panel', paneW: 0 }), {}, "a newer frame's layout: the terminal stays");
  assert.deepEqual([layoutFromPref({ paneW: 99 }).paneW, layoutFromPref({ codeW: 3 }).paneW, layoutFromPref({ paneW: 'x' }).paneW], [90, 10, undefined]);
  assert.deepEqual(layoutFromPref(null), {});

  assert.deepEqual(layoutToPref({ layout: 'code', beside: true, paneW: 40 }), { layout: 'split', paneW: 40 }, 'what an older frame restores as its split');
  assert.deepEqual(layoutToPref({ layout: 'code', beside: false, paneW: 55 }), { layout: 'code', paneW: 55 });
  assert.deepEqual(layoutToPref({ layout: 'prs', beside: true, paneW: 60 }), { layout: 'prs', beside: true, paneW: 60 });
  assert.deepEqual(layoutToPref({ layout: 'deployments', beside: true, paneW: 60 }), { layout: 'term', paneW: 60 });
  assert.deepEqual(layoutToPref({ layout: 'term', beside: true, paneW: 55 }), { layout: 'term', paneW: 55 });
  for (const w of [{ layout: 'code', beside: true, paneW: 40 }, { layout: 'logs', beside: true, paneW: 25 }, { layout: 'prs', beside: false, paneW: 55 }, { layout: 'term', beside: false, paneW: 55 }]) {
    assert.deepEqual(layoutFromPref(layoutToPref(w)), w, `${w.layout}${w.beside ? ' beside' : ''} round-trips`);
  }
  assert.deepEqual(windowPref({ open: true, layout: 'deployments', beside: true, paneW: 50 }), { open: true, layout: 'term', paneW: 50 }, 'the pref never records Deployments, alone or beside');
});

// xbind marks the sign-in's shell (purpose "signin", which only it sets);
// a name hides nothing — anyone who may rename a session could give it —
// and an agent session is always a tab (the security review of D178, L11)
test('a guided sign-in\'s session is never a tab (D178)', () => {
  const ids = (rows) => rows.map((r) => r.id);
  const rows = [
    { id: 'a', kind: 'shell' },
    { id: 'g', kind: 'agent' },
    { id: 's', kind: 'shell', name: 'xbin:sign-in', purpose: SIGNIN_PURPOSE },
    { id: 'p', purpose: 'signin' }, // no kind: a shell
    { id: 'n', kind: 'shell', name: 'xbin:sign-in' },
    { id: 'q', kind: 'agent', purpose: 'signin' },
  ];
  assert.equal(SIGNIN_PURPOSE, 'signin');
  assert.deepEqual(ids(visibleRows(rows)), ['a', 'g', 'n', 'q']);
});
