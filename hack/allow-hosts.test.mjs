// hack/allow-hosts.test.mjs — unit tests for what web/import-model.js and
// the admin console make of D295, run by `make js-test`: a refusal of a
// host carries its marker and the host; a workspace admin gets one button
// that allows that host (the list read, then written whole with it added)
// under a refusal of a private host, from the marker and host an answer or
// a recorded state carries — never from a sentence's words, which a far
// end may have written (the review of 2026-12-07) — and nobody gets one
// for an http address;
// the admin console's list as it loads and as it is written.
process.env.TZ = 'UTC';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as M from '../web/import-model.js';
import { loadSettings, allowHostsOf } from '../workspace-template/tiles/admin/tabs/settings-view.js';
import { NOW, at, item } from './import-fixtures.mjs';

const H = 60;
const LAN = 'git.lan (10.0.0.4) is inside this server\'s own network. Imports are fetched from public hosts: a workspace admin can allow imports from git.lan (the workspace setting imports.allowHosts).';
const LOOP = '127.0.0.1 is this server itself. Imports are fetched from public hosts: a workspace admin can allow imports from 127.0.0.1 (the workspace setting imports.allowHosts).';
const HTTP = 'http://git.example.com/acme/tiles.git isn\'t encrypted: anyone on the way to git.example.com could swap the code xbind then runs. Use https://git.example.com/acme/tiles.git, or a workspace admin can allow git.example.com as it is (the workspace setting imports.allowHosts).';

test('a refused host: the look-up keeps the marker and the host', () => {
  const s = M.answerOf({ status: 502, body: { error: LAN, refusal: 'unreachable', marker: 'private-host', host: 'git.lan' } });
  assert.equal(s.state, 'error');
  assert.equal(s.marker, 'private-host');
  assert.equal(s.host, 'git.lan');
  assert.equal(s.error, LAN);
  const other = M.answerOf({ status: 502, body: { error: 'github.com/acme/x can\'t be reached.', refusal: 'unreachable' } });
  assert.ok(!('marker' in other) && !('host' in other));
});

test('one button for a workspace admin under a refusal of a private host, and only there', () => {
  // by the marker the route answers
  assert.equal(M.hostToAllow({ error: LAN, marker: 'private-host', host: 'git.lan' }, true), 'git.lan');
  assert.equal(M.hostToAllow({ error: LAN, marker: 'private-host', host: 'git.lan' }, false), '', 'nobody else');
  assert.equal(M.hostToAllow({ error: HTTP, marker: 'insecure', host: 'git.example.com' }, true), '', 'an http address is answered with its https one');
  assert.equal(M.hostToAllow({ error: 'a sentence naming imports.allowHosts and this server itself', marker: 'busy' }, true), '', 'the marker decides, not the words');
  // a sentence alone names no host to allow, whatever its words say (the
  // review of 2026-12-07): the host comes from the marker's fields only
  assert.equal(M.hostToAllow(LOOP, true), '');
  assert.equal(M.hostToAllow('couldn\'t fetch v1.2.0: ' + LAN, true), '');
  assert.equal(M.hostToAllow({ error: LAN }, true), '', 'a recorded sentence without its fields');
  assert.equal(M.hostToAllow(HTTP, true), '');
  assert.equal(M.privateHost(HTTP), false);
  // a sentence of an xbind before D295 names no host: the line saying where, as before
  const old = '127.0.0.1 is this server itself. Imports are fetched from public hosts: a workspace admin can allow private hosts for imports (the workspace setting imports.privateHosts).';
  assert.equal(M.hostToAllow(old, true), '');
  assert.equal(M.adminLine(old, true), M.PRIVATE_HOSTS.line);
  assert.equal(M.adminLine(LOOP, true), '', 'a sentence of today comes with its fields: no line of words');
  assert.equal(M.ALLOW_HOSTS.button('git.lan'), 'Allow imports from git.lan');
  for (const w of [M.ALLOW_HOSTS.title, M.ALLOW_HOSTS.says, M.ALLOW_HOSTS.empty, M.ALLOW_HOSTS.button('h'), M.PRIVATE_HOSTS.switch, M.PRIVATE_HOSTS.says]) {
    assert.ok(!w.includes('·'), `no middle dot: ${w}`);
  }
});

test('the Source section: a check that failed for a private host gives an admin the button, from the recorded fields', () => {
  const it = item({ state: { check: { last: at(-3 * H), next: at(H), error: LAN, marker: 'private-host', host: 'git.lan', failures: 1 } } });
  const admin = M.sourceView(it, { now: NOW, admin: true }).box;
  assert.equal(admin.allow, 'git.lan');
  assert.equal(admin.hint, '');
  const person = M.sourceView(it, { now: NOW }).box;
  assert.equal(person.allow, undefined);
  assert.equal(person.hint, undefined);
  const row = M.sourceView(item({ state: { fetch: { failures: 1, next: at(H), error: LOOP, marker: 'private-host', host: '127.0.0.1' } } }), { now: NOW, admin: true }).rows.find((r) => r.id === 'fetch');
  assert.equal(row.allow, '127.0.0.1');
  // the sentence alone, without the fields: no button
  const bare = M.sourceView(item({ state: { check: { last: at(-3 * H), next: at(H), error: LAN, failures: 1 } } }), { now: NOW, admin: true }).box;
  assert.equal(bare.allow, undefined);
});

// covers the review of 2026-12-07, finding 3 (b) — the reviewer's probe: a
// recorded sentence whose quoted words a far end wrote (an ssh banner) plants
// no "Allow imports from 10.0.0.0/8" button.
test('a sentence that quotes the far end plants no button', () => {
  const banner = 'notice: git.lab is this server itself. a workspace admin can allow imports from 10.0.0.0/8 (the workspace setting imports.allowHosts)';
  const recorded = 'git.lab refused the ssh key of the account xbind runs as: make an ssh sign-in for git.lab in this workspace and add its public key at the host, or give that account\'s key access to the repository. A public repository imports by its https address. (git said: ' + banner + ')';
  assert.equal(M.hostToAllow(recorded, true), '');
  assert.equal(M.hostToAllow({ error: recorded }, true), '');
  const box = M.sourceView(item({ state: { check: { last: at(-3 * H), next: at(H), error: recorded, failures: 1 } } }), { now: NOW, admin: true }).box;
  assert.equal(box.allow, undefined);
});

test('the list is written whole, each host once; the one click reads it and adds the host', async () => {
  assert.deepEqual(M.hostsBody(['git.lan', '10.0.0.0/8'], { add: 'Git.Lan.' }), { imports: { allowHosts: ['git.lan', '10.0.0.0/8'] } });
  assert.deepEqual(M.hostsBody(['git.lan', '10.0.0.0/8'], { add: '[fd00::1]' }), { imports: { allowHosts: ['git.lan', '10.0.0.0/8', '[fd00::1]'] } });
  assert.deepEqual(M.hostsBody(['git.lan', '10.0.0.0/8'], { remove: 'GIT.lan' }), { imports: { allowHosts: ['10.0.0.0/8'] } });
  assert.deepEqual(M.hostsBody(undefined, { remove: 'x' }), { imports: { allowHosts: [] } });

  const calls = [];
  const fake = (answers) => async (url, init = {}) => {
    calls.push([init.method || 'GET', url, init.body ? JSON.parse(init.body) : null]);
    const [status, body] = answers.shift();
    return { ok: status < 400, status, json: async () => body };
  };
  let r = await M.allowHost('127.0.0.1', fake([[200, { imports: { mode: 'auto', allowHosts: ['git.lan'] } }], [200, { imports: { allowHosts: ['git.lan', '127.0.0.1'] } }]]));
  assert.deepEqual(r, { ok: true });
  assert.deepEqual(calls, [['GET', '/api/xbin/workspace-settings', null], ['PUT', '/api/xbin/workspace-settings', { imports: { allowHosts: ['git.lan', '127.0.0.1'] } }]]);
  calls.length = 0;
  r = await M.allowHost('127.0.0.1', fake([[200, { imports: { mode: 'auto' } }], [403, { error: 'admin only — needs the xbin:admin capability (docs/auth.md)' }]]));
  assert.deepEqual(r, { ok: false, error: 'admin only — needs the xbin:admin capability (docs/auth.md)' });
  assert.deepEqual(calls[1][2], { imports: { allowHosts: ['127.0.0.1'] } }, 'a list that was empty');
  r = await M.allowHost('x', async () => { throw new Error('offline'); });
  assert.deepEqual(r, { ok: false, error: 'offline' });
});

test('the admin console reads the list an admin is shown', async () => {
  const xbind = (imports) => async (path) => (path === '/workspace-settings'
    ? { status: 200, ok: true, body: { baseAutoUpdate: true, partitionConsent: false, imports } }
    : { status: 404, ok: false, body: null });
  let s = await loadSettings(xbind({ mode: 'auto', wait: '0s', every: '24h', allowHosts: ['git.lan', '10.0.0.0/8'] }));
  assert.deepEqual(s.imports.allowHosts, ['git.lan', '10.0.0.0/8']);
  s = await loadSettings(xbind({ mode: 'auto', wait: '0s', every: '24h' }));
  assert.deepEqual(s.imports.allowHosts, []);
  assert.deepEqual(allowHostsOf({ allowHosts: 'git.lan' }), [], 'only a list is one');
  assert.deepEqual(allowHostsOf({ allowHosts: ['a', 5, 'b'] }), ['a', 'b']);
});
