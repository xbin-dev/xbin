// hack/agent-prefs.test.mjs — unit tests for the browser side of a person's
// agent preferences (web/agent-prefs.js, D229), run by `make js-test`: what
// the launcher reads and writes, the one-time move of this browser's last
// choice to the server, and the fallback to it when the server can't answer.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { makeAgentPrefs, kindOf, startWith, optionPatch, credentialsChoice, credentialsPatch, LAST_KIND } from '../web/agent-prefs.js';

const URL_ = '/api/xbin/agent/prefs';
const empty = () => ({ harness: '', lastKind: '', harnesses: {}, agentSessions: { start: 'ask' } });

// a server that keeps prefs like xbind: GET, and PUT as a merge patch
function fakeServer(prefs, { status = 200 } = {}) {
  const calls = [];
  const merge = (t, p) => {
    const out = { ...(t || {}) };
    for (const [k, v] of Object.entries(p)) {
      if (v === null) delete out[k];
      else if (typeof v === 'object') out[k] = merge(out[k], v);
      else out[k] = v;
    }
    return out;
  };
  const f = async (url, init = {}) => {
    calls.push({ url, method: init.method || 'GET', body: init.body ? JSON.parse(init.body) : undefined });
    if (url !== URL_ || status !== 200) return { ok: false, status: status === 200 ? 404 : status, json: async () => ({ error: 'nope' }) };
    if (init.method === 'PUT') prefs = merge(prefs, JSON.parse(init.body));
    return { ok: true, status: 200, json: async () => JSON.parse(JSON.stringify(prefs)) };
  };
  return { f, calls, get prefs() { return prefs; } };
}
function fakeStorage(init = {}) {
  const m = new Map(Object.entries(init));
  return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) };
}
const claude = { id: 'claude', modes: [{ id: 'default' }, { id: 'acceptEdits' }, { id: 'bypassPermissions', explicit: true }], defaultMode: 'default' };
const opencode = { id: 'opencode', modes: null, defaultMode: '' };
const tick = () => new Promise((r) => setTimeout(r, 0));

test('kindOf: the launcher\'s last choice from the preferences', () => {
  assert.deepEqual(kindOf({ lastKind: 'shell', harness: 'claude' }), { kind: 'shell' });
  assert.deepEqual(kindOf({ lastKind: 'agent', harness: 'codex' }), { kind: 'agent', provider: 'codex' });
  assert.equal(kindOf({ lastKind: 'agent', harness: '' }), null);
  assert.equal(kindOf(empty()), null);
  assert.equal(kindOf(null), null);
});

test('startWith: a saved mode only while the provider lists it, never an explicit one', () => {
  const p = { harnesses: { claude: { mode: 'acceptEdits', model: 'opus', options: { effort: 'high' } }, opencode: { mode: 'plan' } } };
  assert.deepEqual(startWith(p, claude), { mode: 'acceptEdits', model: 'opus', options: { effort: 'high' } });
  assert.deepEqual(startWith({ harnesses: { claude: { mode: 'bypassPermissions', model: 'opus' } } }, claude), { model: 'opus' });
  assert.deepEqual(startWith({ harnesses: { claude: { mode: 'gone' } } }, claude), {});
  assert.deepEqual(startWith(p, opencode), { mode: 'plan' }, 'a provider with no mode table takes the saved one');
  assert.deepEqual(startWith(p, { id: 'codex', modes: [] }), {});
  assert.deepEqual(startWith(null, claude), {});
});

test('optionPatch: mode, model and other settings; a bypass mode is never remembered', () => {
  assert.deepEqual(optionPatch(claude, { id: 'mode' }, 'acceptEdits'), { harnesses: { claude: { mode: 'acceptEdits' } } });
  assert.equal(optionPatch(claude, { id: 'mode' }, 'bypassPermissions'), null);
  assert.equal(optionPatch(claude, { id: 'mode' }, 'unknown'), null);
  assert.deepEqual(optionPatch(opencode, { id: 'agent', category: 'mode' }, 'plan'), { harnesses: { opencode: { mode: 'plan' } } });
  assert.deepEqual(optionPatch(claude, { id: 'model' }, 'opus'), { harnesses: { claude: { model: 'opus' } } });
  assert.deepEqual(optionPatch(claude, { id: 'm', category: 'model' }, 'opus'), { harnesses: { claude: { model: 'opus' } } });
  assert.deepEqual(optionPatch(claude, { id: 'effort' }, 'high'), { harnesses: { claude: { options: { effort: 'high' } } } });
  assert.equal(optionPatch(claude, { id: 'effort' }, ''), null);
  assert.equal(optionPatch(null, { id: 'effort' }, 'x'), null);
});

test('the server\'s preferences win; this browser\'s record is left in place', async () => {
  const srv = fakeServer({ ...empty(), lastKind: 'agent', harness: 'codex' });
  const storage = fakeStorage({ [LAST_KIND]: JSON.stringify({ kind: 'shell' }) });
  const p = makeAgentPrefs({ fetch: srv.f, storage });
  assert.deepEqual(p.lastKind(), { kind: 'shell' }, 'before the load: this browser\'s');
  await p.load();
  assert.deepEqual(p.lastKind(), { kind: 'agent', provider: 'codex' });
  assert.equal(p.harness, 'codex');
  assert.equal(srv.calls.length, 1, 'nothing to move: the server already has a choice');
  assert.ok(storage.getItem(LAST_KIND), 'the browser record stays, for an older xbind');
});

test('the first load moves this browser\'s last choice to a server that has none', async () => {
  const srv = fakeServer(empty());
  const p = makeAgentPrefs({ fetch: srv.f, storage: fakeStorage({ [LAST_KIND]: JSON.stringify({ kind: 'agent', provider: 'claude' }) }) });
  await p.load();
  assert.deepEqual(srv.calls.map((c) => c.method), ['GET', 'PUT']);
  assert.deepEqual(srv.calls[1].body, { lastKind: 'agent', harness: 'claude' });
  assert.deepEqual(p.lastKind(), { kind: 'agent', provider: 'claude' });
  await p.load();
  assert.equal(srv.calls.length, 2, 'load is cached');
  // a second browser signs in later: nothing left to move
  const q = makeAgentPrefs({ fetch: srv.f, storage: fakeStorage({ [LAST_KIND]: JSON.stringify({ kind: 'shell' }) }) });
  await q.load();
  assert.deepEqual(q.lastKind(), { kind: 'agent', provider: 'claude' });
  assert.equal(srv.calls.filter((c) => c.method === 'PUT').length, 1);
});

test('remembering: at once here, in the browser record, and on the server', async () => {
  const srv = fakeServer(empty());
  const storage = fakeStorage();
  const p = makeAgentPrefs({ fetch: srv.f, storage });
  await p.load();
  p.rememberKind({ kind: 'agent', provider: 'claude' });
  assert.deepEqual(p.lastKind(), { kind: 'agent', provider: 'claude' }, 'synchronously: the menu reads it right after');
  assert.deepEqual(JSON.parse(storage.getItem(LAST_KIND)), { kind: 'agent', provider: 'claude' });
  p.rememberKind({ kind: 'shell' });
  p.rememberOption(claude, { id: 'mode' }, 'acceptEdits');
  p.rememberOption(claude, { id: 'model' }, 'opus');
  p.rememberOption(claude, { id: 'effort' }, 'high');
  p.rememberOption(claude, { id: 'mode' }, 'bypassPermissions');
  assert.deepEqual(p.startWith(claude), { mode: 'acceptEdits', model: 'opus', options: { effort: 'high' } });
  await tick(); await tick();
  assert.deepEqual(srv.prefs.harnesses, { claude: { mode: 'acceptEdits', model: 'opus', options: { effort: 'high' } } });
  assert.equal(srv.prefs.lastKind, 'shell');
  assert.equal(srv.prefs.harness, 'claude', 'the harness stays the default for the next agent session');
  assert.deepEqual(p.lastKind(), { kind: 'shell' });
  p.rememberKind({ kind: 'agent' });
  p.rememberKind(null);
  assert.deepEqual(p.lastKind(), { kind: 'shell' }, 'a choice that names nothing changes nothing');
});

test('the credentials choice: only where both can serve and nothing forces one; saved per harness', async () => {
  const both = { id: 'opencode', llm: { use: 'own-first', connector: true } };
  const names = (c) => c && c.options.map((o) => o.value);
  assert.deepEqual(names(credentialsChoice(empty(), both)), ['', 'own', 'connector']);
  assert.equal(credentialsChoice(empty(), both).value, '', 'nothing saved: the workspace default');
  assert.equal(credentialsChoice({ harnesses: { opencode: { credentials: 'connector' } } }, both).value, 'connector');
  assert.equal(credentialsChoice({ harnesses: { opencode: { credentials: 'bogus' } } }, both).value, '');
  for (const [why, row] of [
    ['no connector here', { id: 'opencode' }],
    ['the connector can\'t serve it', { id: 'claude', llm: { use: 'own', connector: false, note: 'a wire the connector doesn\'t serve' } }],
    ['a rule forces the connector', { id: 'opencode', llm: { use: 'connector', connector: true, forced: true, reason: 'Finance allows private models only' } }],
    ['it can\'t run here at all', { id: 'gemini', llm: { use: 'unavailable', connector: false, forced: true } }],
  ]) assert.equal(credentialsChoice(empty(), row), null, why);
  assert.equal(credentialsChoice(null, both), null, 'a server that keeps no preferences: nothing to save a choice in');
  assert.deepEqual(credentialsPatch(both, 'connector'), { harnesses: { opencode: { credentials: 'connector' } } });
  assert.deepEqual(credentialsPatch(both, ''), { harnesses: { opencode: { credentials: null } } }, 'taking it back removes the member');
  assert.equal(credentialsPatch(both, 'vendor'), null);
  assert.equal(credentialsPatch({}, 'own'), null);

  const srv = fakeServer(empty());
  const p = makeAgentPrefs({ fetch: srv.f, storage: fakeStorage() });
  assert.equal(p.credentialsChoice(both), null, 'before the preferences are read');
  await p.load();
  await p.rememberCredentials(both, 'connector');
  assert.equal(srv.prefs.harnesses.opencode.credentials, 'connector', 'on the server by the time the promise resolves');
  assert.equal(p.credentialsChoice(both).value, 'connector');
  p.rememberOption(both, { id: 'model' }, 'xbin/m1');
  await p.rememberCredentials(both, '');
  assert.deepEqual(srv.prefs.harnesses.opencode, { model: 'xbin/m1' }, 'the choice taken back, the harness\'s other settings kept');
  await p.rememberCredentials(both, 'vendor');
  assert.equal(srv.calls.filter((c) => c.method === 'PUT').length, 3, 'a word that is no choice is never sent');
});

for (const [name, status] of [['an xbind without the route', 404], ['a credential the route refuses', 403]]) {
  test(`${name}: this browser's record answers, as before`, async () => {
    const srv = fakeServer(empty(), { status });
    const storage = fakeStorage({ [LAST_KIND]: JSON.stringify({ kind: 'agent', provider: 'codex' }) });
    const p = makeAgentPrefs({ fetch: srv.f, storage });
    assert.equal(await p.load(), null);
    assert.deepEqual(p.lastKind(), { kind: 'agent', provider: 'codex' });
    assert.equal(p.harness, 'codex');
    p.rememberKind({ kind: 'shell' });
    assert.deepEqual(p.lastKind(), { kind: 'shell' });
    assert.deepEqual(p.startWith(claude), {});
    p.rememberOption(claude, { id: 'model' }, 'opus');
    await tick();
    assert.deepEqual(p.startWith(claude), {}, 'nowhere to keep it: nothing is pretended');
    assert.ok(srv.calls.every((c) => c.method !== 'PUT' || c.body.lastKind), 'only the last choice is offered to the server');
  });
}

test('nothing throws: storage off, the network down, a broken record', async () => {
  const p = makeAgentPrefs({ fetch: async () => { throw new Error('offline'); }, storage: { getItem() { throw new Error('denied'); }, setItem() { throw new Error('denied'); } } });
  assert.equal(await p.load(), null);
  assert.equal(p.lastKind(), null);
  p.rememberKind({ kind: 'shell' });
  p.rememberOption(claude, { id: 'model' }, 'opus');
  assert.equal(p.harness, '');
  const q = makeAgentPrefs({ fetch: async () => ({ ok: false, status: 500 }), storage: fakeStorage({ [LAST_KIND]: '{not json' }) });
  await q.load();
  assert.equal(q.lastKind(), null);
});

// ---- when the workspace agent summarises a conversation that has rested (D327) ----

test('idle: the choices, in their order, the default marked; an unset preference is six hours', async () => {
  const { IDLE, idleChoice } = await import('../web/agent-prefs.js');
  assert.equal(IDLE.title, 'Summarise a conversation after it has rested');
  assert.deepEqual(IDLE.choices.map((c) => c.name), ['1 hour', '6 hours (default)', '1 day', '1 week', 'Never']);
  assert.ok(!/·/.test(JSON.stringify(IDLE)) && !/!/.test(JSON.stringify(IDLE)), 'no middot, no exclamation');
  for (const p of [null, {}, { idleCompact: '' }, empty()]) {
    const c = idleChoice(p);
    assert.equal(c.value, '6h');
    assert.equal(c.custom, false);
    assert.deepEqual(c.options.map((o) => o.value), ['1h', '6h', '1d', '7d', 'off']);
  }
});

test('idle: what the engine accepts, in milliseconds — the same table as internal/agentprefs and the backend', async () => {
  const { idleMs } = await import('../web/agent-prefs.js');
  const H = 3600000;
  for (const [v, ms] of [['1h', H], ['6h', 6 * H], ['1d', 24 * H], ['7d', 168 * H], ['off', 0], ['0', 0], ['never', 0], [' 90M ', 1.5 * H],
    ['1h30m', 1.5 * H], ['1.5d', 36 * H], ['1m', 60000], ['366d', 366 * 24 * H], ['30s', null], ['367d', null], ['1w', null], ['soon', null],
    ['-1h', null], ['d', null], ['', null]]) {
    assert.equal(idleMs(v), ms, v);
  }
});

test('idle: a value of the API is shown as it is, in its place by length, and kept until another is picked', async () => {
  const { idleChoice, idlePatch, idleSpan } = await import('../web/agent-prefs.js');
  const c = idleChoice({ idleCompact: '90m' });
  assert.equal(c.value, '90m');
  assert.equal(c.custom, true);
  assert.deepEqual(c.options.map((o) => o.name), ['1 hour', '90 minutes — set through the API', '6 hours (default)', '1 day', '1 week', 'Never']);
  assert.equal(idlePatch({ idleCompact: '90m' }, '90m'), null, 'the same pick saves nothing');
  assert.deepEqual(idlePatch({ idleCompact: '90m' }, '1d'), { idleCompact: '1d' });
  assert.equal(idleChoice({ idleCompact: '24h' }).value, '1d', 'the same length as a choice is that choice');
  assert.equal(idleChoice({ idleCompact: 'never' }).value, 'off');
  assert.equal(idlePatch({}, '6h'), null, 'the default as shown');
  assert.deepEqual(idlePatch({}, 'off'), { idleCompact: 'off' });
  assert.equal(idlePatch({}, '5h'), null, 'not an option of the control');
  assert.deepEqual(['14d', '36h', '45m'].map((v) => idleChoice({ idleCompact: v }).options.find((o) => o.custom).name),
    ['14 days — set through the API', '36 hours — set through the API', '45 minutes — set through the API']);
  assert.equal(idleSpan(60000), '1 minute');
});

test('idle: the Swift port\'s vectors are what agent-prefs.js says now', async () => {
  const fs = await import('node:fs');
  const { idleWords } = await import('../native/tools/idle-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/idle-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(idleWords)),
    'run: node native/tools/idle-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/idle-words.json');
});

// D334: the Preferences switch — on unless set to false; its patch keeps off as false and on as never set
test('nudge: on by default, off kept as false, on as never set', async () => {
  const { NUDGE, nudgeOn, nudgePatch } = await import('../web/agent-prefs.js');
  assert.ok(nudgeOn({}) && nudgeOn({ nudge: true }) && nudgeOn(null) && !nudgeOn({ nudge: false }));
  assert.deepEqual(nudgePatch({}, false), { nudge: false });
  assert.deepEqual(nudgePatch({ nudge: false }, true), { nudge: null });
  assert.equal(nudgePatch({}, true), null);
  assert.equal(nudgePatch({ nudge: false }, false), null);
  for (const w of [NUDGE.title, NUDGE.label, NUDGE.line]) assert.ok(!w.includes('·'), w);
});

test('screens (D362): on by default, off kept as false, on as never set; the switch in Preferences', async () => {
  const { SCREENS, screensOn, screensPatch } = await import('../web/agent-prefs.js');
  assert.ok(screensOn({}) && screensOn({ screens: true }) && screensOn(null) && !screensOn({ screens: false }));
  assert.deepEqual(screensPatch({}, false), { screens: false });
  assert.deepEqual(screensPatch({ screens: false }, true), { screens: null });
  assert.equal(screensPatch({}, true), null);
  assert.equal(screensPatch({ screens: false }, false), null);
  assert.equal(SCREENS.label, 'Let my agent see and arrange my screens');
  assert.ok(!/·/.test(SCREENS.line) && SCREENS.line.split(/(?<=\.) /).length <= 2, 'one line of explanation, no middots');
  const { readFile } = await import('node:fs/promises');
  const src = await readFile(new URL('../web/bx-agent-panels.js', import.meta.url), 'utf8');
  assert.match(src, /data-screens-pref data-widen="on"/, 'turning it on widens what the agent reads: a deliberate click, as the other switches that widen');
  assert.match(src, /\$\{this\._screens\(\)\}/, 'drawn in Preferences');
});

test('nudge: the Swift port\'s vectors are what the web\'s modules say now', async () => {
  const fs = await import('node:fs');
  const { nudgeWords } = await import('../native/tools/nudge-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/nudge-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(nudgeWords)),
    'run: node native/tools/nudge-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/nudge-words.json');
});
