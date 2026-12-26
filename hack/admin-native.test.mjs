// The admin console's view in the xbin app (workspace-template/tiles/admin/native.js): what each act sends, what is
// never done by a swipe, and what it says (native/model.js). What it draws is native/fixtures/tile-admin*.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { runNative } from './xbn/node.mjs';

const DIR = join(new URL('..', import.meta.url).pathname, 'workspace-template/tiles/admin');
const m = await import(join(DIR, 'native/model.js'));
const X = (k) => k.replace(' ', ' /api/xbin');
const base = { 'GET /auth-overview': { pending: [{ from: 'apps/email', target: 'apps/calendar', role: 'reader' }, { from: 'apps/orders', target: 'xbin', role: 'admin' }] },
  'GET /components': [{ path: 'apps/crm', runtime: 'go' }, { path: 'apps/old', state: 'hidden' }], 'GET /runtime': { backends: [{ path: 'apps/crm', state: 'failed', error: 'build failed:\n# crm\nmain.go:4:2: undefined: x\n' }] },
  'GET /access-requests': { requests: [{ user: 'chiara', tile: 'apps/orders', level: 'write', created: 1790000000, manage: true }, { user: 'me', tile: 'apps/x', level: 'read', mine: true }] },
  'GET /alerts': { alerts: [] }, 'GET /users': { users: [{ id: 'bram', role: 'user' }] },
  'GET /builtins/updates': [{ id: 'tile:chat', installPath: 'apps/chat', toVersion: '9', clean: true, files: [{}] }] };
const run = (steps, { hash, calls, more = {} } = {}) => runNative({ entry: join(DIR, 'native.js'), store: true, steps: [{ wait: 20 }, ...steps, { wait: 20 }],
  data: { self: 'tiles/admin', hash, calls: { toast: 'gone', ...calls }, routes: Object.fromEntries([...Object.entries(base).map(([k, json]) => [X(k), { json }]),
    ...Object.entries({ 'POST /grants': {}, 'DELETE /grants': {}, 'POST /access-requests/approve': {}, 'POST /lifecycle': {}, 'POST /builtins/update': {}, 'PATCH /users/bram': {}, 'GET /logs': '', ...more }).map(([k, json]) => [X(k), { json }])]) } });
const sent = (r) => { assert.deepEqual(r.errors, []); return r.requests.filter((q) => q.method !== 'GET').map((q) => [q.method, q.url.replace('/api/xbin', ''), q.body ?? null]); };
const nodes = (n, t, out = []) => { if (n.t === t) out.push(n); for (const c of n.c ?? []) nodes(c, t, out); return out; };
const button = (label, inside) => ({ t: 'button', p: { label }, ...(inside ? { in: inside } : {}) });
const rowOf = (title) => ({ t: 'row', p: { title } });

test('a grant approved by its swipe is taken back by Undo', async () => {
  const r = await run([{ tap: button('Approve', rowOf('apps/email')) }], { calls: { toast: 'action' } });
  const g = { from: 'apps/email', target: 'apps/calendar', role: 'reader' };
  assert.deepEqual(sent(r), [['POST', '/grants', g], ['DELETE', '/grants', g]]);
});
test('a grant over the workspace has no swipe, and its Approve asks once more', async () => {
  const r = await run([{ tap: rowOf('apps/orders') }]);
  const row = nodes(r.tree.root, 'row').find((x) => x.p.title === 'apps/orders');
  assert.deepEqual(nodes(row, 'button'), []);
  const [approve] = nodes(r.tree.root, 'button').filter((b) => b.p.label === 'Approve' && b.p.style === 'filled');
  assert.equal(approve.p.confirm.message, 'Administer this workspace');
  assert.deepEqual(sent(r), []);
});
test('a person\'s request is approved at the level chosen, which starts at what they asked for', async () => {
  const r = await run([{ tap: rowOf('chiara') }, { snapshot: 'asked' }, { event: [{ t: 'picker', p: { style: 'inline' } }, 'change', { value: 'read' }] }, { tap: button('Approve', { t: 'toolbar' }) }]);
  assert.equal(nodes(r.snapshots.asked.root, 'picker').find((p) => p.p.style === 'inline').p.value, 'write');
  assert.deepEqual(sent(r), [['POST', '/access-requests/approve', { user: 'chiara', tile: 'apps/orders', level: 'read' }]]);
});
test('a tile is switched on from hidden, and Undo hides it again', async () => {
  const r = await run([{ tap: button('Switch on', { t: 'toolbar' }) }], { hash: '#tiles=apps/old', calls: { toast: 'action' } });
  assert.deepEqual(sent(r), [['POST', '/lifecycle', { component: 'apps/old', state: 'enabled' }], ['POST', '/lifecycle', { component: 'apps/old', state: 'hidden' }]]);
});
test('an update is asked for in the way that loses nothing local', async () => {
  const r = await run([{ tap: button('Update') }], { hash: '#updates' });
  assert.deepEqual(sent(r), [['POST', '/builtins/update', { id: 'tile:chat', mode: 'safe' }]]);
});
test('an invitation: the account, then its link handed to the share sheet', async () => {
  const r = await run([{ tap: button('Invite someone') }, { input: [{ t: 'field', p: { label: 'Name' } }, 'Elena Marsh'] }, { tap: button('Invite') }],
    { hash: '#people', more: { 'POST /users': { user: { id: 'elena' } }, 'POST /users/elena/invite': { inviteLink: 'https://ws.example/login?invite=abc' } } });
  assert.deepEqual(sent(r), [['POST', '/users', { id: 'elena', name: 'Elena Marsh' }], ['POST', '/users/elena/invite', null]]);
  assert.equal(r.calls.find((c) => c.what === 'share').args.text, 'https://ws.example/login?invite=abc');
  assert.equal(nodes(r.tree.root, 'sheet')[0].p.open, false);
});
test('a link to a tab that has no screen here offers the page', async () => {
  const r = await run([], { hash: '#orgs/acme' });
  const [n] = nodes(r.tree.root, 'notice');
  assert.equal(n.p.title, 'Organisations is on the console\'s page');
  assert.deepEqual(n.c[0].p.action, { web: '#orgs' });
});
test('what a tile and an error say', () => {
  const [crm, old] = m.tiles(base['GET /components'], base['GET /runtime'].backends);
  assert.deepEqual([crm.down, crm.words, crm.error], [true, 'Does not start', 'main.go:4:2: undefined: x']);
  assert.deepEqual([old.off, old.down], [true, false]);
  assert.equal(m.grantWords({ target: 'res:apps/calendar/bus', role: 'reader' }), 'Read apps/calendar/bus');
  assert.equal(m.grantWords({ target: 'cap:something-new', role: 'writer' }), 'Something-new');
  assert.deepEqual(m.waiting({ requests: base['GET /access-requests'].requests, pending: [] }).map((w) => w.user), ['chiara'], 'only what this admin may decide');
});
