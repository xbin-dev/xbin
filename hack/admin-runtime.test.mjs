// hack/admin-runtime.test.mjs — unit tests for the admin console's runtime
// list logic (workspace-template/tiles/admin/tabs/runtime-model.js) and the
// vault page's search (tabs/vault-model.js), D323, run by `make js-test`:
// the hash state round-trip, a state's words (a pending retry said in
// words, never with a middle dot), the components' facets and orders (a
// time an xbind didn't send last), what a component uses and what uses it,
// the resources table's order (numbers as numbers) and the vault search
// (names only — a value is never there to match).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  readState, writeState, durWords, retryWords, stateTitle, compState, compSbx, ownerOf, facets, sortComponents, hasTimes,
  usedByIndex, usesOf, ago, resCols, resKey, sortResources, nextSort,
  compLife, LIFE_WORDS,
} from '../workspace-template/tiles/admin/tabs/runtime-model.js';
import { filterVaults } from '../workspace-template/tiles/admin/tabs/vault-model.js';

test('the view state round-trips through the hash', () => {
  const D = { q: '', org: '', state: '', sort: '' };
  const s = { q: 'apps/x y', org: 'org:sales', state: '', sort: '-changed' };
  const q = writeState(s, D);
  assert.equal(q, 'q=apps%2Fx+y&org=org%3Asales&sort=-changed');
  assert.deepEqual(readState(q, D), s);
  assert.equal(writeState(D, D), '');
  assert.deepEqual(readState('', D), D);
  assert.deepEqual(readState('bogus=1&org=a', D), { ...D, org: 'a' }, 'unknown keys are ignored');
  assert.deepEqual(readState(undefined, D), D);
});

test("a state's words", () => {
  assert.equal(durWords(6), '6 s');
  assert.equal(durWords(90), '1 min 30 s');
  assert.equal(durWords(120), '2 min');
  assert.equal(durWords(3720), '1 h 2 min');
  assert.deepEqual(retryWords({ inSec: 6, attempt: 3, of: 3 }), ['retrying in 6 s', 'try 3 of 3']);
  assert.deepEqual(retryWords(null), []);
  assert.equal(stateTitle('failed', { inSec: 6, attempt: 3, of: 3 }), 'failed, retrying in 6 s, try 3 of 3');
  assert.equal(stateTitle('healthy', { inSec: 6, attempt: 3, of: 3 }), 'healthy');
  assert.ok(!/·/.test(stateTitle('failed', { inSec: 6, attempt: 1, of: 3 })), 'no middle dot');
  assert.equal(compState({ runtime: 'go' }, { state: 'failed' }), 'failed');
  assert.equal(compState({ runtime: 'go' }, null), 'idle');
  assert.equal(compState({}, null), 'static');
  assert.equal(compSbx({ runtime: 'go' }, null, true), 'namespace');
  assert.equal(compSbx({ runtime: 'go', vm: {} }, null, true), 'vm');
  assert.equal(compSbx({ runtime: 'go' }, null, false), 'host');
  assert.equal(compSbx({ runtime: 'go' }, { sandbox: 'vm' }, false), 'vm');
  assert.equal(compSbx({}, null, true), '');
});

const comps = [
  { path: 'apps/b', runtime: 'go', owner: 'org:sales', createdAt: '2026-01-02T00:00:00Z', changedAt: '2026-12-10T00:00:00Z',
    uses: [{ target: 'apps/a', role: 'reader' }, { target: 'res:apps/a/bus', role: 'publisher' }, { target: 'xbin', role: 'admin' }] },
  { path: 'apps/a', runtime: 'node', owner: '', createdAt: '2026-05-01T00:00:00Z', changedAt: '2026-12-12T00:00:00Z' },
  { path: 'apps/c', owner: 'org:sales', changedAt: '2026-11-01T00:00:00Z', uses: [{ target: 'apps/a', role: 'writer' }, { target: 'apps/gone', role: 'reader' }] },
  { path: 'apps/d', runtime: 'go', owner: 'user:bob' },
];

test('facets and owners', () => {
  assert.equal(ownerOf({ owner: '' }), 'workspace');
  assert.equal(ownerOf({ owner: 'org:x' }), 'org:x');
  assert.equal(ownerOf({ path: 'o/acme/x' }, (p) => `cat:${p}`), 'cat:o/acme/x', "an older xbind's path category");
  assert.deepEqual(facets(comps, (k) => ownerOf(k)), [['org:sales', 2], ['user:bob', 1], ['workspace', 1]]);
});

test('the orders, with a time an xbind did not send last', () => {
  const val = (k) => ({ state: { 'apps/a': 'healthy', 'apps/b': 'failed', 'apps/c': 'static', 'apps/d': 'idle' }[k.path], runtime: k.runtime || 'static', org: ownerOf(k) });
  const order = (s) => sortComponents(comps, s, val).map((k) => k.path).join(' ');
  assert.equal(order(''), 'apps/a apps/b apps/c apps/d');
  assert.equal(order('-name'), 'apps/d apps/c apps/b apps/a');
  assert.equal(order('state'), 'apps/b apps/a apps/d apps/c', 'failed first');
  assert.equal(order('runtime'), 'apps/b apps/d apps/a apps/c');
  assert.equal(order('org'), 'apps/b apps/c apps/d apps/a');
  assert.equal(order('-changed'), 'apps/a apps/b apps/c apps/d', 'newest first, none last');
  assert.equal(order('changed'), 'apps/c apps/b apps/a apps/d', 'oldest first, none still last');
  assert.equal(order('-created'), 'apps/a apps/b apps/c apps/d');
  assert.deepEqual(hasTimes(comps), { created: true, changed: true });
  assert.deepEqual(hasTimes([{ path: 'x' }]), { created: false, changed: false });
  assert.equal(nextSort('', 'mem', true), '-mem');
  assert.equal(nextSort('-mem', 'mem', true), 'mem');
  assert.equal(nextSort('mem', 'mem', true), '-mem');
  assert.equal(nextSort('name', 'name', false), '-name');
});

test('what a component uses, and what uses it — one index for the list', () => {
  const by = usedByIndex(comps);
  assert.deepEqual(by.get('apps/a'), [{ from: 'apps/b', role: 'reader' }, { from: 'apps/c', role: 'writer' }]);
  assert.deepEqual(by.get('apps/gone'), [{ from: 'apps/c', role: 'reader' }]);
  assert.equal(by.get('apps/d'), undefined);
  const known = new Set(comps.map((k) => k.path));
  assert.deepEqual(usesOf(comps[0], known), [
    { target: 'apps/a', role: 'reader', comp: 'apps/a' },
    { target: 'res:apps/a/bus', role: 'publisher', comp: 'apps/a' },
    { target: 'xbin', role: 'admin', comp: '' },
  ]);
  assert.deepEqual(usesOf(comps[2], known)[1], { target: 'apps/gone', role: 'reader', comp: '' });
  assert.deepEqual(usesOf({ path: 'x' }, known), []);
  // thousands of components: the index is one pass
  const many = Array.from({ length: 5000 }, (_, i) => ({ path: `t/${i}`, uses: [{ target: `t/${(i + 1) % 5000}`, role: 'reader' }] }));
  const idx = usedByIndex(many);
  assert.deepEqual(idx.get('t/0'), [{ from: 't/4999', role: 'reader' }]);
});

test('ages', () => {
  const now = Date.parse('2026-12-13T12:00:00Z');
  assert.equal(ago('2026-12-13T11:59:30Z', now), '30 s');
  assert.equal(ago('2026-12-13T11:00:00Z', now), '1 h');
  assert.equal(ago('2026-12-10T12:00:00Z', now), '3 d');
  assert.equal(ago('2026-06-13T12:00:00Z', now), '6 mo');
  assert.equal(ago('', now), '');
  assert.equal(ago('nonsense', now), '');
});

test('the resources table sorts every column, numbers as numbers', () => {
  assert.deepEqual(resCols('kv'), ['id', 'size', 'keys']);
  assert.deepEqual(resCols('sqlite'), ['id', 'size', 'detail']);
  const rows = [
    { id: 'apps/a/kv', size: 900, detail: '12 keys' },
    { id: 'apps/b/kv', size: 10000, detail: '3 keys' },
    { id: 'apps/c/kv', size: 0, detail: '120 keys' },
  ];
  const ids = (s) => sortResources(rows, s).map((r) => r.id).join(' ');
  assert.equal(ids(''), 'apps/a/kv apps/b/kv apps/c/kv', "the API's order by default");
  assert.equal(ids('-size'), 'apps/b/kv apps/a/kv apps/c/kv');
  assert.equal(ids('size'), 'apps/c/kv apps/a/kv apps/b/kv');
  assert.equal(ids('-keys'), 'apps/c/kv apps/a/kv apps/b/kv', '120 > 12 > 3, not as text');
  assert.equal(ids('-id'), 'apps/c/kv apps/b/kv apps/a/kv');
  const bus = [{ id: 'x', events: 5 }, { id: 'y', events: 50 }, { id: 'z', events: 7 }];
  assert.equal(sortResources(bus, '-events total').map((r) => r.id).join(' '), 'y z x');
  const rate = (id) => ({ x: 3, y: null, z: 10 }[id]);
  assert.equal(sortResources(bus, '-events/min', rate).map((r) => r.id).join(' '), 'z x y', 'no rate yet sorts last');
  assert.equal(resKey({ detail: 'n/a' }, 'detail'), 'n/a');
});

test('the vault search: tile, org or key name, never a value', () => {
  const vaults = [{ component: 'apps/mail', keys: ['SMTP_PASSWORD', 'API_TOKEN'] }, { component: 'apps/crm', keys: ['DB_URL', 'API_TOKEN'] },
    { component: 'apps/empty', keys: [] }];
  const owners = new Map([['apps/crm', 'org:sales']]);
  const v = (q) => filterVaults(vaults, q, owners);
  assert.equal(v('').count, 4);
  assert.equal(v('').total, 4);
  assert.equal(v('').vaults.length, 3);
  assert.deepEqual(v('mail').vaults.map((x) => [x.component, x.keys.length, x.all]), [['apps/mail', 2, true]]);
  assert.deepEqual(v('api_token').vaults.map((x) => [x.component, x.keys]), [['apps/mail', ['API_TOKEN']], ['apps/crm', ['API_TOKEN']]]);
  assert.deepEqual(v('SALES').vaults.map((x) => [x.component, x.keys.length, x.owner]), [['apps/crm', 2, 'org:sales']]);
  assert.equal(v('nothing-like-it').vaults.length, 0);
  assert.equal(v('nothing-like-it').count, 0);
  assert.equal(v('  smtp ').count, 1, 'trimmed');
  assert.equal(filterVaults(null, 'x').total, 0);
});

// covers D351 (phase 3) — the components list's lifecycle facet: a
// switched-off tile (disabled or hidden) is "off" — the shell lists none of
// them any more, and this list is where an admin finds one to enable it;
// offloaded ones keep their own section.
test('the lifecycle facet: switched off, offloaded, on', () => {
  assert.deepEqual(['disabled', 'hidden', 'offloaded', 'offloaded-full', 'enabled', undefined].map((state) => compLife({ state })),
    ['off', 'off', 'offloaded', 'offloaded', 'on', 'on']);
  assert.equal(LIFE_WORDS.off, 'switched off');
  const rows = [{ path: 'a', state: 'disabled' }, { path: 'b', state: 'hidden' }, { path: 'c' }];
  assert.deepEqual(facets(rows, compLife), [['off', 2], ['on', 1]], 'a facet like the others');
});
