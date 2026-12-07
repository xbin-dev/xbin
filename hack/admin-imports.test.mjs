// hack/admin-imports.test.mjs — the admin console's Imported tiles section
// (D290; workspace-template/tiles/admin/tabs/settings-view.js), run by `make
// js-test`: the section exists only when GET /workspace-settings carries the
// `imports` key (an older xbind: nothing drawn, nothing else changes), the
// defaults it reads, and the one PUT a change sends — the whole object; the
// switch for imports from private hosts (D293): read when GET shows it,
// saved alone, never sent with the defaults.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { loadSettings, importDefaults, importsRequest, privateHostsRequest, privateHostsOf, IMPORT_DEFAULTS } from '../workspace-template/tiles/admin/tabs/settings-view.js';
import { choices, WAITS, EVERY, PRIVATE_HOSTS } from '../web/import-model.js';

const xbind = (routes) => async (path) => {
  const r = routes[path];
  return r ? { status: 200, ok: true, body: r } : { status: 404, ok: false, body: '404 page not found\n' };
};

test('an xbind with imported tiles: the defaults are read', async () => {
  const s = await loadSettings(xbind({ '/workspace-settings': { baseAutoUpdate: true, partitionConsent: false, credentialResetConfirm: false, imports: { mode: 'notify', wait: '72h', every: '12h' } } }));
  assert.deepEqual(s.imports, { mode: 'notify', wait: '72h', every: '12h', privateHosts: false, allowHosts: [] });
  assert.equal(s.groups.partitions.state, 'ok', 'the rest is read as before');
});

test('imports from private hosts: off unless GET says true; the switch saves that key alone', async () => {
  const on = await loadSettings(xbind({ '/workspace-settings': { baseAutoUpdate: true, imports: { mode: 'auto', wait: '0s', every: '24h', privateHosts: true } } }));
  assert.equal(on.imports.privateHosts, true);
  assert.equal(privateHostsOf({ privateHosts: 'yes' }), false, 'only a true is on');
  assert.deepEqual(privateHostsRequest(true), { path: '/workspace-settings', body: { imports: { privateHosts: true } } });
  assert.deepEqual(privateHostsRequest(false), { path: '/workspace-settings', body: { imports: { privateHosts: false } } });
  // a change of the defaults never carries it: an xbind from before D293 refuses a key it doesn't know
  assert.deepEqual(importsRequest(on, { mode: 'notify' }), { path: '/workspace-settings', body: { imports: { mode: 'notify', wait: '0s', every: '24h' } } });
  assert.equal(PRIVATE_HOSTS.switch, 'Allow every private host'); // under the list of hosts (D295)
  assert.ok(/off by default/.test(PRIVATE_HOSTS.says) && !PRIVATE_HOSTS.says.includes('·'));
});

test('an older xbind: no imports key, no section; the rest as before', async () => {
  const s = await loadSettings(xbind({ '/workspace-settings': { baseAutoUpdate: true, partitionConsent: true, credentialResetConfirm: false } }));
  assert.equal(s.imports, null);
  assert.deepEqual(s.values, { baseAutoUpdate: true, partitionConsent: true, credentialResetConfirm: false });
  const older = await loadSettings(xbind({}));
  assert.equal(older.imports, null);
});

test('what an answer leaves out is the default; a change sends the whole object', () => {
  assert.deepEqual(importDefaults({}), { ...IMPORT_DEFAULTS });
  assert.deepEqual(importDefaults({ mode: 'bogus', wait: '24h' }), { mode: 'auto', wait: '24h', every: '24h' });
  assert.deepEqual(importsRequest({ imports: { mode: 'auto', wait: '24h', every: '24h' } }, { every: '168h' }),
    { path: '/workspace-settings', body: { imports: { mode: 'auto', wait: '24h', every: '168h' } } });
});

test('the selects: the admin\'s choices, a value of the server\'s own kept', () => {
  assert.deepEqual(choices(EVERY, '24h').map((o) => [o.label, o.selected]), [['6 hours', false], ['12 hours', false], ['day', true], ['3 days', false], ['week', false]]);
  assert.deepEqual(choices(WAITS, '48h').at(-1), { value: '48h', label: '2 days', selected: true });
  assert.equal(choices(WAITS, '24h0m0s').find((o) => o.selected).label, '1 day');
});
