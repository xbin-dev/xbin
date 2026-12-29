// hack/term-sessions.test.mjs — unit tests for the browser side of the
// terminal session directory (web/term-sessions.js, D73), run by
// `make js-test`: what the frame asks the server, how a listing becomes the
// tab list, and how the legacy browser record is adopted once.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { standsFor, makeStore, tabsFrom, claimTab, clampActive, activeIndex, legacyKey, prefKey, vmPrefKey, layoutFromPref, layoutToPref, windowPref, visibleRows, newest, SIGNIN_PURPOSE } from '../web/term-sessions.js';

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
  assert.equal(calls[0].url, '/api/xbin/term/sessions?cwd=apps%2Fx&several=1');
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

// A session opened again as another keeps its tab, whoever asked for it and whatever is listed in between.
test('tabsFrom: a session opened again as another goes on in the tab it had', () => {
  const tab = { key: 'k', ref: 'r', id: 'a', kind: 'agent', name: 'orders', net: 'org', tiles: undefined };
  const spawning = { key: 'n', ref: 'rn', id: null, kind: 'agent' };
  const next = { id: 'c', kind: 'agent', status: 'starting', net: 'none', name: 'orders', tiles: ['x', 'y'], was: ['b', 'a'] };
  const at = (rows, local) => tabsFrom(rows, local).map((t) => [t.key, t.ref, t.id, !!t.ended, !!t.restarting]);
  assert.deepEqual(at([], [{ ...tab, restarting: true }]), [['k', 'r', 'a', false, true]], 'between the two it is restarting, not ended');
  const [got] = tabsFrom([next], [{ ...tab, restarting: true }]);
  assert.deepEqual([got.key, got.ref, got.id, !!got.restarting, got.net, got.tiles, got.was], ['k', 'r', 'c', false, 'none', ['x', 'y'], ['b', 'a']]);
  assert.deepEqual(at([next], [{ ...tab, ended: true }]), [['k', 'r', 'c', false, false]], 'one whose end was heard first, too');
  assert.deepEqual(at([next], [tab, spawning]).map((t) => [t[0], t[2]]), [['k', 'c'], ['n', null]], 'never a tab that is starting its own');
  assert.deepEqual(at([next], [{ ...tab, ended: true }, { ...tab, key: 'k2', ref: 'r2', id: 'c' }]), [['k2', 'r2', 'c', false, false]], 'a tab of its own already: the old one goes');
  assert.deepEqual([standsFor(got, 'a'), standsFor(got, 'c'), standsFor(got, 'z'), standsFor({ id: null }, null)], [true, true, false, false]);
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

// covers the order that lost a tab (tabStrip, 237 runs at once, 2026-12-17):
// two tabs spawning, the second's session listed before its terminal's
// session frame. The row went to the FIRST spawning tab, and when the second
// tab's terminal said the session was its own, the dedupe removed the first.
const spawning = (key, kind = 'shell', more = {}) => ({ key, ref: `r-${key}`, id: null, kind, gpu: 'none', name: '', ...more });
const ident = (tabs) => tabs.map((t) => [t.key, t.ref, t.id]);
const once = (tabs) => { const ids = tabs.map((t) => t.id).filter(Boolean); return ids.length === new Set(ids).size; };

test('tabsFrom + claimTab: several tabs spawning — no guess, no tab lost, the strip\'s refs kept', () => {
  const local = [spawning('a'), spawning('b')];
  // b's session listed before b's session frame: two tabs could own it — it waits, shown by neither
  const l1 = tabsFrom([{ id: 'x', kind: 'shell', name: '' }], local);
  assert.deepEqual(ident(l1), [['a', 'r-a', null], ['b', 'r-b', null]], 'neither spawning tab is given the row');
  // b's terminal says it is its own
  const c1 = claimTab(l1, 'b', 'x');
  assert.deepEqual(ident(c1), [['a', 'r-a', null], ['b', 'r-b', 'x']], 'a stays, spawning, with its key and ref');
  const l2 = tabsFrom([{ id: 'x', kind: 'shell' }], c1);
  assert.deepEqual(ident(l2), [['b', 'r-b', 'x'], ['a', 'r-a', null]], 'the listed session leads, the spawning tab trails (the strip keeps its refs)');
  // a's own session comes later, its listing first again: now the only pairing there is
  const l3 = tabsFrom([{ id: 'x', kind: 'shell' }, { id: 'y', kind: 'shell', name: 'build' }], l2);
  assert.deepEqual(ident(l3), [['b', 'r-b', 'x'], ['a', 'r-a', 'y']]);
  assert.ok(l3[1].guess && !l3[0].guess, 'a has y by a guess, b for real');
  const c2 = claimTab(l3, 'a', 'y');
  assert.deepEqual(ident(c2), [['b', 'r-b', 'x'], ['a', 'r-a', 'y']]);
  assert.ok(!c2[1].guess, 'confirmed by its element: no guess');
  for (const s of [l1, c1, l2, l3, c2]) assert.ok(once(s), 'no session in two tabs at any step');
  // three spawning, two rows unknown: still nobody's until said
  assert.deepEqual(tabsFrom([{ id: 'p' }, { id: 'q' }], [spawning('a'), spawning('b'), spawning('c')]).map((t) => t.id), [null, null, null]);
  // one spawning, two unknown rows of its kind (one another browser's): which is its own is unknown — both wait
  assert.deepEqual(tabsFrom([{ id: 'p' }, { id: 'q' }], [spawning('a')]).map((t) => t.id), [null]);
});

test('claimTab: a tab that only guessed a session goes back to spawning; a real duplicate goes', () => {
  // the old order, should a guess ever name another tab's session: a took x by a guess, b's terminal says x
  const a = spawning('a', 'shell', { run: 'claude /login', deployment: 'dev', homeAsk: true });
  const tabs = [{ ...a, id: 'x', name: 'Bash 2', label: 'org', status: 'idle', guess: a }, spawning('b')];
  const out = claimTab(tabs, 'b', 'x', (t) => ({ ...t, name: t.name || 'from the frame' }));
  assert.deepEqual(ident(out), [['a', 'r-a', null], ['b', 'r-b', 'x']], 'the guessing tab stays, in place, spawning');
  assert.deepEqual(out[0], a, 'exactly as it was before the guess: its run, its target, its home question');
  assert.equal(out[1].name, 'from the frame', "the claiming tab gets what its element said (fields)");
  // a tab that holds the id for real (a listing's tab of the same session): one tab per session, the element's own wins
  const dup = claimTab([{ key: 'l', ref: 'r-l', id: 'x', kind: 'shell' }, spawning('b')], 'b', 'x');
  assert.deepEqual(ident(dup), [['b', 'r-b', 'x']]);
  // the claimer's own guess named another session: it takes its own from what it was, the guessed row is in no tab
  const own = claimTab([{ ...a, id: 'x', name: 'deploy', label: 'org', guess: a }], 'a', 'y');
  assert.deepEqual([own[0].id, own[0].name, own[0].label, own[0].run, 'guess' in own[0]], ['y', '', undefined, 'claude /login', false]);
  // its own guess was right
  assert.equal(claimTab([{ ...a, id: 'x', name: 'deploy', guess: a }], 'a', 'x')[0].name, 'deploy');
  const same = [spawning('b')];
  assert.equal(claimTab(same, 'gone', 'x'), same, 'a key no tab has changes nothing');
});

test('tabsFrom: a guessed tab keeps what its element asked for and starts with', () => {
  const own = spawning('a', 'agent', { provider: 'claude', restarting: true, vm: true, resume: 'old-1', homeAsk: true, net: 'org', api: false, draft: 'hi' });
  const row = { id: 'z', kind: 'agent', provider: 'codex', status: 'starting', name: 'Codex', label: 'lbl', vm: false, net: 'internet', scopes: [{ id: 'org' }], parent: 'p1', origin: 'agent' };
  const [g] = tabsFrom([row], [own]);
  assert.deepEqual([g.key, g.ref, g.id, g.provider, g.restarting, g.vm, g.resume, g.homeAsk, g.net, g.api, g.draft],
    ['a', 'r-a', 'z', 'claude', true, true, 'old-1', true, 'org', false, 'hi'], "its own: a changed attribute would restart or re-create it mid-start");
  assert.deepEqual([g.name, g.label, g.status, g.scopes, g.parent, g.origin], ['Codex', 'lbl', 'starting', [{ id: 'org' }], undefined, undefined], "the row's for the strip; nothing that moves it");
  assert.deepEqual(g.guess, own, 'the tab as it was, to go back to');
  // a later listing: still a guess, the row's status followed
  const [g2] = tabsFrom([{ ...row, status: 'idle' }], [g]);
  assert.deepEqual([g2.key, g2.id, g2.status, g2.restarting], ['a', 'z', 'idle', true]);
  assert.deepEqual(g2.guess, own);
  // its row gone (that session ended): spawning again — never dropped as a vanished shell, never an ended agent tab
  assert.deepEqual(tabsFrom([], [g2]), [own]);
  const sh = spawning('s');
  const [gs] = tabsFrom([{ id: 'y', kind: 'shell' }], [sh]);
  assert.deepEqual(tabsFrom([], [gs]), [sh]);
  // an id-less tab with a guess left from before (a restart, a reset) is just spawning
  const [left] = tabsFrom([], [{ ...sh, guess: { stale: true } }]);
  assert.ok(!('guess' in left));
});

test('tabsFrom + claimTab: a listing that lands before the terminal says its session gives the tab its home (D255)', () => {
  // the order a loaded machine gave (termHome): the directory's listing — the term "open" event's — before the new
  // terminal's own session frame. The tab was paired by a guess without the row's home, the claim kept the guess, and
  // no listing follows a claim the last listing already placed: the status bar never said which home it has
  const own = spawning('a');
  const home = { mode: 'own', trusted: true };
  const [g] = tabsFrom([{ id: 'z', kind: 'shell', home }], [own]);
  assert.deepEqual([g.id, g.home], ['z', home], "the guessed tab has its row's home, for the status bar");
  const [c] = claimTab([g], 'a', 'z');
  assert.deepEqual([c.id, c.home, 'guess' in c], ['z', home, false], 'confirmed by its element, the home stays');
  // a wrong guess goes back to spawning as it was: no home of another session's
  assert.ok(!('home' in claimTab([g], 'a', 'y')[0]));
});

test('tabsFrom: two browsers spawning at once — the other\'s session is never shown twice, nor kept by the wrong tab', () => {
  // this browser's a spawns; another browser's x is listed first: the only pairing there is, a guess (a wrong one)
  const a = spawning('a');
  const l1 = tabsFrom([{ id: 'x', name: 'theirs' }], [a]);
  assert.deepEqual(ident(l1), [['a', 'r-a', 'x']]);
  // a's own y is listed before a's session frame: no tab is spawning, so y is a tab of its own
  const l2 = tabsFrom([{ id: 'x', name: 'theirs' }, { id: 'y' }], l1);
  assert.equal(l2.length, 2);
  assert.deepEqual(l2.map((t) => t.id), ['x', 'y']);
  // a's terminal says y: a has it, as the tab it was (not "theirs"); y's listing tab goes; x is in no tab — the frame lists again
  const c = claimTab(l2, 'a', 'y');
  assert.deepEqual(ident(c), [['a', 'r-a', 'y']]);
  assert.equal(c[0].name, '');
  const l3 = tabsFrom([{ id: 'x', name: 'theirs' }, { id: 'y' }], c);
  assert.deepEqual(l3.map((t) => [t.key === 'a' ? 'a' : 'new', t.id, t.name]), [['new', 'x', 'theirs'], ['a', 'y', '']]);
  for (const s of [l1, l2, c, l3]) assert.ok(once(s), 'no session in two tabs at any step');
  // the other order: a's frame first — a claims y while it still guesses x
  const d = claimTab(l1, 'a', 'y');
  assert.deepEqual(ident(d), [['a', 'r-a', 'y']]);
  assert.deepEqual(tabsFrom([{ id: 'x' }, { id: 'y' }], d).map((t) => [t.key === 'a' ? 'a' : 'new', t.id]), [['new', 'x'], ['a', 'y']]);
});

test('tabsFrom: a row pairs only with a spawning tab of its kind; history tabs never pair', () => {
  const local = [spawning('s'), spawning('g', 'agent', { provider: 'claude' })];
  const l1 = tabsFrom([{ id: 'z', kind: 'agent' }], local);
  assert.deepEqual(ident(l1), [['g', 'r-g', 'z'], ['s', 'r-s', null]], 'the agent row to the spawning agent tab, not the shell');
  const l2 = tabsFrom([{ id: 'z', kind: 'agent' }, { id: 'y', kind: 'shell' }], l1);
  assert.deepEqual(ident(l2), [['g', 'r-g', 'z'], ['s', 'r-s', 'y']]);
  // a shell row while only an agent tab spawns (another browser's shell): a tab of its own — the agent tab untouched
  const l3 = tabsFrom([{ id: 'y', kind: 'shell' }], [local[1]]);
  assert.deepEqual(l3.map((t) => [t.key === 'g' ? 'g' : 'new', t.id, t.kind]), [['new', 'y', 'shell'], ['g', null, 'agent']]);
  // a sub-agent's row while one agent tab spawns and a past-session tab is open: the sub-agent is unknown, and so is the
  // tab's own start — the only agent row pairs with the only spawning agent tab, the history tab is kept as it is
  const h = { key: 'h', ref: 'r-h', id: null, kind: 'agent', history: 'old-1', ended: true };
  const l4 = tabsFrom([{ id: 'z', kind: 'agent' }], [h, local[1]]);
  assert.deepEqual(ident(l4), [['g', 'r-g', 'z'], ['h', 'r-h', null]]);
  assert.equal(l4[1].history, 'old-1');
  assert.deepEqual(ident(tabsFrom([{ id: 'z', kind: 'agent' }, { id: 'w', kind: 'agent', parent: 'z' }], [h, local[1]])), [['h', 'r-h', null], ['g', 'r-g', null]],
    'two agent rows unknown and one tab spawning: both wait');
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
