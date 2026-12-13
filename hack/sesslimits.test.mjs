// hack/sesslimits.test.mjs — the limits on open sessions per person in the
// browser (D320), run by `make js-test`: web/sesslimits-kit.js — the
// bounds and defaults as internal/sesslimits has them, what a governor
// types, where a limit comes from, who is at their limit, the notes, the
// request bodies, the members' own lines, and the words a refused terminal
// asks for.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  BOUNDS, DEFAULTS, parseLimit, settingText, settingFrom, source, applies, atLimit, use, orgName, scopeTitle, personName, totalWarning, ownWarning,
  scopeBody, personBody, personPath, errorText, sessCall, scopesOf, mineLines, refusalPath, refusalOf, who, ago,
} from '../web/sesslimits-kit.js';

const NOW = Date.parse('2026-12-13T14:30:00Z');

test('the bounds and defaults are internal/sesslimits\'s', () => {
  const src = readFileSync(new URL('../internal/sesslimits/sesslimits.go', import.meta.url), 'utf8');
  const num = (name) => Number(new RegExp(`\\b${name}\\s*=\\s*(\\d+)`).exec(src)[1]);
  assert.deepEqual({ ...BOUNDS }, { min: num('MinLimit'), max: num('MaxLimit') });
  assert.deepEqual({ ...DEFAULTS }, { perPerson: num('DefaultPerPerson'), total: num('DefaultTotal') });
});

test('what a governor types', () => {
  assert.deepEqual(parseLimit('8'), { value: 8 });
  assert.deepEqual(parseLimit(' 1024 '), { value: 1024 });
  assert.deepEqual(parseLimit(''), { clear: true });
  for (const bad of ['0', '1025', '2.5', '-3', 'eight', '8 sessions']) assert.ok(parseLimit(bad).error, bad);
  assert.ok(parseLimit('40', { min: 1, max: 32 }).error, 'the server\'s bounds');
});

test('where a limit comes from, and who set it', () => {
  assert.deepEqual(source({ value: 32, source: 'default' }, NOW), { word: 'default', detail: '' });
  assert.equal(settingFrom({ value: 32, source: 'default' }, false, NOW), 'xbin’s default');
  assert.equal(settingFrom({ value: 40, source: 'default', set: true, by: 'user:root2', at: '2026-12-13T12:30:00Z' }, false, NOW), 'set by root2, 2 h ago');
  assert.equal(settingFrom({ value: 0 }, true, NOW), 'no limit here: the workspace’s holds');
  assert.equal(settingFrom({ value: 8, source: 'org', by: 'user:carol' }, true, NOW), 'set by carol');
  assert.deepEqual(source({ value: 40, source: 'default', set: true, by: 'user:root2', at: '2026-12-13T12:30:00Z' }, NOW), { word: 'default', detail: 'set by root2, 2 h ago' });
  assert.deepEqual(source({ value: 50, source: 'own', by: 'root', at: '2026-12-13T14:29:30Z' }, NOW), { word: 'own', detail: 'set by root, just now' });
  assert.deepEqual(source({ value: 8, source: 'org', by: 'user:carol' }, NOW), { word: 'org', detail: 'set by carol' });
  assert.deepEqual(source({ value: 0 }, NOW), { word: 'none', detail: '' });
  assert.equal(settingText({ value: 0 }), 'none');
  assert.equal(settingText({ value: 12 }), '12');
  assert.equal(who('user:bob'), 'bob');
  assert.equal(ago('0001-01-01T00:00:00Z', NOW), '');
});

test('the limit that applies in a row, and who is at it', () => {
  const ws = { user: 'bob', open: 32, limit: { value: 32, source: 'default' } };
  assert.equal(applies(ws), 32);
  assert.ok(atLimit(ws));
  assert.ok(!atLimit({ ...ws, open: 31 }));
  // an org that sets none: the person's workspace limit holds there too
  const org = { user: 'bob', open: 3, limit: { value: 0 }, workspace: { value: 3, source: 'own' } };
  assert.equal(applies(org), 3);
  assert.ok(atLimit(org));
  assert.ok(atLimit({ user: 'a', open: 9, limit: { value: 4, source: 'org' }, workspace: { value: 32 } }), 'past a lowered limit');
  assert.equal(use(3), '3 open');
});

test('names and titles', () => {
  assert.equal(scopeTitle({ scope: 'workspace' }), 'In the workspace');
  assert.equal(scopeTitle({ scope: 'org', org: 'sales', name: 'Sales' }), 'On Sales’s tiles');
  assert.equal(orgName({ org: 'ops' }), 'ops');
  assert.equal(personName({ user: '' }), 'the root token');
  assert.equal(personName({ user: 'alice' }), 'alice');
  for (const t of [scopeTitle({ scope: 'org', org: 'x' }), totalWarning({ perPerson: { value: 100 }, total: { value: 64 } })]) {
    assert.ok(!t.includes('·') && !t.includes('!'), t);
  }
});

test('a default above the total is allowed, and said', () => {
  assert.equal(totalWarning({ perPerson: { value: 32 }, total: { value: 64 } }), '');
  assert.match(totalWarning({ perPerson: { value: 100 }, total: { value: 64 } }), /\(100\) is above the total for everyone together \(64\): the total holds first/);
  assert.equal(ownWarning(50, { total: { value: 64 } }), '');
  assert.match(ownWarning(80, { total: { value: 64 } }), /above the total/);
});

test('the request bodies', () => {
  const ws = { scope: 'workspace' }, sales = { scope: 'org', org: 'sales' };
  assert.deepEqual(scopeBody(ws, 'perPerson', 40), { perPerson: 40 });
  assert.deepEqual(scopeBody(ws, 'total', null), { total: null });
  assert.deepEqual(scopeBody(sales, 'perPerson', 8), { perPerson: 8, org: 'sales' });
  assert.deepEqual(personBody(ws, 50), { limit: 50 });
  assert.deepEqual(personBody(sales, null), { limit: null, org: 'sales' });
  assert.equal(personPath('a.b'), '/limits/sessions/people/a.b');
  assert.equal(personPath('x/y'), '/limits/sessions/people/x%2Fy');
});

test('the calls: the server\'s words, never a throw', async () => {
  const calls = [];
  const fake = (status, body) => async (url, opts) => { calls.push([url, opts]); return { ok: status < 400, status, text: async () => (body == null ? '' : JSON.stringify(body)) }; };
  let r = await sessCall(fake(200, { orgs: [] }), 'PUT', '/limits/sessions', { perPerson: 4 });
  assert.ok(r.ok);
  assert.equal(calls[0][0], '/api/xbin/limits/sessions');
  assert.equal(calls[0][1].body, '{"perPerson":4}');
  r = await sessCall(fake(403, { error: 'the workspace\'s session limits are set by a workspace admin' }), 'PUT', '/limits/sessions', {});
  assert.equal(r.error, 'the workspace\'s session limits are set by a workspace admin');
  assert.equal(errorText(404, null), 'this xbind has no session limits (it predates them)');
  r = await sessCall(async () => { throw new Error('offline'); }, 'GET', '/limits/sessions');
  assert.ok(!r.ok && r.error.includes('offline'));
});

test('the scopes to show, and a member\'s own lines', () => {
  assert.deepEqual(scopesOf({ workspace: { scope: 'workspace' }, orgs: [{ scope: 'org', org: 'a' }] }).map((s) => s.scope), ['workspace', 'org']);
  assert.deepEqual(scopesOf({ orgs: [] }), []);
  const lines = mineLines({ open: 3, limit: { value: 50, source: 'own', by: 'user:root2' }, total: { value: 64, open: 9 },
    orgs: [{ org: 'sales', name: 'Sales', open: 2, limit: { value: 8, source: 'org' } }] }, NOW);
  assert.deepEqual(lines.map((l) => [l.label, l.open, l.limit, l.from]), [
    ['Your sessions', 3, 50, 'your own limit'], ['On Sales’s tiles', 2, 8, 'Sales’s limit for each person'], ['Everyone together', 9, 64, 'the workspace’s total']]);
});

test('a refused terminal asks for the words, and says them only when there are some', () => {
  assert.equal(refusalPath('apps/my app'), '/api/xbin/limits/sessions/mine?tile=apps%2Fmy%20app');
  assert.equal(refusalOf({ tile: { tile: 'apps/x', refusal: 'you have 32 terminals and agent sessions open, …' } }), 'you have 32 terminals and agent sessions open, …');
  assert.equal(refusalOf({ tile: { tile: 'apps/x' } }), '');
  assert.equal(refusalOf(null), '');
});
