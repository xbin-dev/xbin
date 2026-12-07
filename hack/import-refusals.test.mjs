// hack/import-refusals.test.mjs — unit tests for what web/import-model.js
// makes of the imports routes' refusals since D293, run by `make js-test`:
// the look-up of a dialog's Repository field kept well inside what xbind
// lets a person ask (a paste at once, typing after a pause and within half
// the budget, a 429 or a 503 said and asked again by itself), the line a
// workspace admin reads under a refusal of a private host, the Source
// section's row while fetching fails, and Follow's line after the
// repository moved on.
process.env.TZ = 'UTC';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as M from '../web/import-model.js';
import { NOW, at, C, item, resolveFolder } from './import-fixtures.mjs';

const H = 60;
const settle = () => new Promise((r) => setImmediate(r));

// a fake clock: timers and now() move together
function clock() {
  let t = 1_000_000, id = 0;
  const q = new Map();
  return {
    now: () => t,
    setTimeout: (fn, ms) => { q.set(++id, { at: t + ms, fn }); return id; },
    clearTimeout: (i) => q.delete(i),
    async tick(ms) {
      const end = t + ms;
      for (;;) {
        const due = [...q].filter(([, x]) => x.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!due) break;
        q.delete(due[0]);
        t = due[1].at;
        due[1].fn();
        await settle();
      }
      t = end;
      await settle();
    },
  };
}
const lookup = (c, get, states = []) => new M.Lookup({ timers: c, now: c.now, get, onState: (s) => states.push(s) });

test('a paste asks at once; typing asks after 700 ms of quiet, never per keystroke', async () => {
  const c = clock(), asked = [];
  const L = lookup(c, async (t) => { asked.push(t); return { status: 200, body: resolveFolder() }; });
  L.input('github.com/acme/tiles/calendar', { paste: true });
  await c.tick(0);
  assert.deepEqual(asked, ['github.com/acme/tiles/calendar'], 'the paste');
  // typed a key at a time, 300 ms apart: one look-up, 700 ms after the last key
  const text = 'github.com/acme/notes';
  for (let i = 'github.com/a'.length; i <= text.length; i++) { L.input(text.slice(0, i)); await c.tick(300); }
  assert.equal(asked.length, 1, 'no look-up while the keys come');
  await c.tick(400);
  assert.deepEqual(asked, ['github.com/acme/tiles/calendar', text]);
});

test('typing spends at most 6 look-ups at once, one more every 5 s; Enter and a paste still go at once', async () => {
  const c = clock(), asked = [];
  const L = lookup(c, async (t) => { asked.push(t); return { status: 422, body: { error: 'no' } }; });
  // a person who pauses after every key (a look-up each time)
  for (let i = 0; i < 6; i++) { L.input(`github.com/acme/t${i}`); await c.tick(700); }
  assert.equal(asked.length, 6);
  L.input('github.com/acme/t6');
  await c.tick(700);
  assert.equal(asked.length, 6, 'the seventh typed look-up waits its turn');
  await c.tick(5000);
  assert.equal(asked.at(-1), 'github.com/acme/t6', 'then it asks');
  await L.now('github.com/acme/enter');
  assert.equal(asked.at(-1), 'github.com/acme/enter', 'Enter is a person\'s own ask');
  L.input('github.com/acme/pasted', { paste: true });
  await c.tick(0);
  assert.equal(asked.at(-1), 'github.com/acme/pasted', 'and so is a paste');
  // a minute of a person typing as slowly as they like asks at most 6 + 60/5 times
  const c2 = clock(), asked2 = [];
  const L2 = lookup(c2, async (t) => { asked2.push(t); return { status: 422, body: { error: 'no' } }; });
  for (let i = 0; i < 60; i++) { L2.input(`github.com/acme/x${i}`); await c2.tick(1000); }
  assert.ok(asked2.length <= 6 + 12, `${asked2.length} look-ups in a minute of typing`);
});

test('a 429 is said, counted down, and asked again by itself once its time has passed', async () => {
  const c = clock(), asked = [], states = [];
  const said = 'You have asked xbind to look at repositories 12 times in a row, and it looks at one more every 5 seconds: try again in 3 s.';
  const L = lookup(c, async (t) => { asked.push(t); return asked.length === 1 ? { status: 429, retryAfter: '3', body: { error: said, refusal: 'rate-limited', retryAfter: 3 } }
    : { status: 200, body: resolveFolder() }; }, states);
  L.input('github.com/acme/tiles/calendar', { paste: true });
  await c.tick(0);
  assert.equal(states.at(-1).state, 'error');
  assert.equal(states.at(-1).error, said, 'xbind\'s own sentence');
  assert.equal(states.at(-1).retryIn, 3);
  assert.equal(M.retryLine(states.at(-1).retryIn), 'xbind looks again in 3 s.');
  await c.tick(1000);
  assert.equal(states.at(-1).retryIn, 2, 'counted down');
  await c.tick(1000);
  assert.equal(states.at(-1).retryIn, 1);
  assert.equal(asked.length, 1);
  await c.tick(1000);
  assert.equal(asked.length, 2, 'asked again by itself');
  assert.equal(states.at(-1).state, 'found');
  assert.equal(states.at(-1).retryIn, undefined);
});

test('a 429 the field moved on from is not asked again; typing waits for its time', async () => {
  const c = clock(), asked = [];
  const L = lookup(c, async (t) => { asked.push(t); return asked.length === 1 ? { status: 429, retryAfter: '10', body: { error: 'later' } } : { status: 200, body: resolveFolder() }; });
  await L.now('github.com/acme/tiles/calendar');
  L.input('github.com/acme/tiles/calendar2');
  await c.tick(9000);
  assert.deepEqual(asked, ['github.com/acme/tiles/calendar'], 'neither the old text nor the new one before the time xbind named');
  await c.tick(1000);
  assert.deepEqual(asked, ['github.com/acme/tiles/calendar', 'github.com/acme/tiles/calendar2'], 'then the new text, once');
});

test('a 503 (xbind talks to as many repositories as it does at once) waits its retryAfter; a Follows change asks again with its ref', async () => {
  const c = clock(), asked = [], states = [];
  const L = lookup(c, async (t, ref) => { asked.push([t, ref]); return asked.length === 1
    ? { status: 503, body: { error: 'xbind is talking to as many repositories as it does at once: try again in a moment.', refusal: 'busy', retryAfter: 10 } }
    : { status: 200, body: resolveFolder() }; }, states);
  await L.now('github.com/acme/tiles/calendar', 'v1.2.0');
  assert.equal(states.at(-1).retryIn, 10, 'the body\'s retryAfter when the header isn\'t read');
  await c.tick(10000);
  assert.deepEqual(asked.at(-1), ['github.com/acme/tiles/calendar', 'v1.2.0'], 'asked again with the same ref');
  assert.equal(M.waitOf({ status: 429 }), 60, 'a 429 without a time: a minute');
  assert.equal(M.waitOf({ status: 503 }), 10);
  assert.equal(M.waitOf({ status: 502, body: { retryAfter: 4 } }), 0, 'no other answer waits');
});

test('a refusal of a private host: one line for a workspace admin, none for anyone else', () => {
  const loop = '127.0.0.1 is this server itself. Imports are fetched from public hosts: a workspace admin can allow private hosts for imports (the workspace setting imports.privateHosts).';
  const lan = 'git.lan (10.0.0.4) is inside this server\'s own network. Imports are fetched from public hosts: a workspace admin can allow private hosts for imports (the workspace setting imports.privateHosts).';
  assert.ok(M.privateHost(loop) && M.privateHost(lan));
  assert.equal(M.privateHost('Couldn\'t reach github.com/acme/tiles: the repository\'s server answered with an error (its own words aren\'t shown).'), false);
  assert.equal(M.adminLine(loop, true), M.PRIVATE_HOSTS.line);
  assert.equal(M.adminLine(loop, false), '');
  assert.equal(M.adminLine('github.com/acme/tiles has no folder nowhere on main.', true), '');
  assert.ok(!M.PRIVATE_HOSTS.line.includes('·') && !M.PRIVATE_HOSTS.says.includes('·'), 'no middle dots');
  // the Source section: a check that failed for it, as an admin reads it
  const it = item({ state: { check: { last: at(-3 * H), next: at(H), error: loop, failures: 1 } } });
  assert.equal(M.sourceView(it, { now: NOW, admin: true }).box.hint, M.PRIVATE_HOSTS.line);
  assert.equal(M.sourceView(it, { now: NOW }).box.hint, undefined);
});

test('fetching fails: a row says why and when xbind tries again; the version waiting installs no sooner', () => {
  const fetch = { failures: 1, next: at(H), error: 'the repository\'s server answered with an error (its own words aren\'t shown)' };
  const it = item({ effective: { mode: 'auto', wait: '0s', every: '24h' },
    state: { seen: [{ commit: C.next, tag: 'v1.3.0', seen: at(-2), subject: 'Add recurring events' }], fetch,
      check: { last: at(-1), next: at(24 * H), error: 'couldn\'t fetch v1.3.0: the repository\'s server answered with an error (its own words aren\'t shown)', failures: 0 } },
    next: { commit: C.next, tag: 'v1.3.0', installsAt: at(-2) } });
  const v = M.sourceView(it, { now: NOW });
  const row = v.rows.find((r) => r.id === 'fetch');
  assert.equal(M.plain(row.parts), 'xbind couldn\'t fetch this repository: the repository\'s server answered with an error (its own words aren\'t shown).');
  assert.equal(row.sub, 'It tries again in 1 hour.');
  assert.equal(row.tone, 'warn');
  assert.equal(v.kind, 'available', 'not "Installing…" while xbind fetches nothing for the tile');
  assert.equal(M.plain(v.box.parts), 'First seen 2 minutes ago. It installs by itself in 1 hour.');
  assert.equal(M.adminState(it, NOW).text, 'Installs in 1 hour');
  // gone with the state's fetch (the imports event brings the item without it)
  const ok = { ...it, state: { ...it.state, fetch: undefined } };
  assert.ok(!M.sourceView(ok, { now: NOW }).rows.some((r) => r.id === 'fetch'));
  assert.equal(M.stateOf(ok, { now: NOW }), 'installing');
});

test('Follow after the repository moved on: one line naming both versions', () => {
  assert.equal(M.movedLine('calendar-v1.1.0', 'calendar-v1.2.0'),
    'The repository moved on since you looked: it names calendar-v1.2.0 now, not calendar-v1.1.0. What changes below is for calendar-v1.2.0.');
});

test('Stop following says how to follow again, not that it can\'t be undone', () => {
  const d = M.detachDialog(item());
  assert.equal(d.message, 'apps/calendar keeps running 3f2a1c9 and stops updating. It becomes a tile you edit here. You can make it follow the repository again later with Follow a git repository in its Deploy panel.');
});
