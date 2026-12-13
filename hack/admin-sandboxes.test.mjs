// hack/admin-sandboxes.test.mjs — unit tests for the admin console's
// sandbox counting and listing logic (workspace-template/tiles/admin/tabs/
// sbx-model.js, D323), run by `make js-test`: every kind in one class (as
// xbind's sbx.ClassOf), the class xbind names winning, the aggregate figures
// (states, isolation, orgs most first, memory with each cgroup leaf once,
// the oldest, failures), the composed filters, the grouping and the groups'
// orders, over a handful of rows and over thousands (the harness's
// adminRuntime pass measures the paint).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  CLASSES, classOf, countClasses, activeOf, total, currentGens, stateOf, statRows, aggregate, filterRows, groupRows, groupStats, sortGroups, GROUP_AT,
} from '../workspace-template/tiles/admin/tabs/sbx-model.js';

test('every kind has one class, as xbind maps it', () => {
  assert.deepEqual(CLASSES.map((c) => c.id), ['apps', 'terminals', 'sub']);
  assert.equal(classOf({ kind: 'backend' }), 'apps');
  assert.equal(classOf({ kind: 'backend', deployment: 'dev' }), 'apps');
  assert.equal(classOf({ kind: 'backend', partition: 'user:a' }), 'apps');
  assert.equal(classOf({ kind: 'terminal' }), 'terminals');
  assert.equal(classOf({ kind: 'agent' }), 'terminals');
  assert.equal(classOf({ kind: 'tile' }), 'sub');
  assert.equal(classOf({ kind: 'preview', parent: 'backend:x:g1' }), 'sub'); // unknown kind, nested
  assert.equal(classOf({ kind: 'something-new' }), 'apps'); // unknown kind, at the top
  assert.equal(classOf({ kind: 'terminal', class: 'sub' }), 'sub', "xbind's class wins");
  assert.equal(classOf({ kind: 'tile', class: 'bogus' }), 'sub', 'an unknown class falls back to the kind');
  assert.deepEqual(countClasses([{ kind: 'backend' }, { kind: 'agent' }, { kind: 'terminal' }, { kind: 'tile' }]), { apps: 1, terminals: 2, sub: 1 });
});

test('the chart data: xbind\'s history, or the count now from an older xbind', () => {
  const a = { cur: { t: 5, apps: 1, terminals: 2, sub: 0 }, series: [{ t: 1, apps: 1, terminals: 1, sub: 0 }], intervalSec: 2 };
  assert.equal(activeOf(a).history, true);
  assert.equal(activeOf(a).series.length, 1);
  const old = activeOf(undefined, [{ kind: 'backend' }, { kind: 'tile' }]);
  assert.equal(old.history, false);
  assert.deepEqual([old.cur.apps, old.cur.terminals, old.cur.sub], [1, 0, 1]);
  assert.equal(activeOf(undefined, null), null);
  assert.equal(total({ apps: 1, terminals: 2, sub: 3 }), 6);
  assert.equal(total(null), 0);
});

const MiB = 1 << 20;
function fixture() {
  return [
    { id: 'b3', kind: 'backend', tile: 'apps/web', gen: 3, mode: 'vm', memMiB: 1024, owner: 'org:dev', uptimeSec: 600, leaf: 'web', stats: { cpu: 1, mem: 100 * MiB, pids: 9, scope: 'tile' } },
    { id: 'b4', kind: 'backend', tile: 'apps/web', gen: 4, mode: 'vm', memMiB: 1024, owner: 'org:dev', uptimeSec: 5, leaf: 'web', stats: { cpu: 1, mem: 100 * MiB, pids: 9, scope: 'tile' } },
    { id: 'd7', kind: 'backend', tile: 'apps/api', deployment: 'dev', gen: 7, mode: 'namespace', owner: 'org:dev', uptimeSec: 20, leaf: 'dl', stats: { cpu: 2, mem: 50 * MiB, pids: 6, scope: 'deployment' } },
    { id: 'd8', kind: 'backend', tile: 'apps/api', deployment: 'dev', gen: 8, mode: 'namespace', owner: 'org:dev', uptimeSec: 3, leaf: 'dl', stats: { cpu: 2, mem: 50 * MiB, pids: 6, scope: 'deployment' } },
    { id: 'm2', kind: 'backend', tile: 'apps/api', gen: 2, mode: 'namespace', owner: 'org:dev', uptimeSec: 900 },
    { id: 't1', kind: 'terminal', tile: 'apps/dev', user: 'alice', mode: 'vm', memMiB: 2048, owner: 'user:alice', uptimeSec: 120, stats: { cpu: 3, mem: 700 * MiB, pids: 14, scope: 'sandbox' } },
    { id: 'a1', kind: 'agent', tile: 'apps/dev', user: 'bob', label: 'claude', mode: 'namespace', owner: 'user:alice', uptimeSec: 60 },
    { id: 's1', kind: 'tile', tile: 'apps/web', name: 'box', mode: 'namespace', owner: 'org:dev', uptimeSec: 4000, stats: { cpu: 0, mem: 20 * MiB, pids: 2, scope: 'sandbox' } },
    { id: 'h1', kind: 'terminal', tile: 'apps/x', mode: 'host', uptimeSec: 1 },
  ];
}

test('states: a backend generation a newer one replaced is draining, per deployment and partition', () => {
  const rows = fixture();
  const g = currentGens(rows);
  const st = Object.fromEntries(rows.map((e) => [e.id, stateOf(e, g)]));
  assert.equal(st.b3, 'draining');
  assert.equal(st.b4, 'running');
  assert.equal(st.d7, 'draining');
  assert.equal(st.d8, 'running');
  assert.equal(st.m2, 'running', "main's current generation beside dev's");
  assert.equal(st.t1, 'running');
  const parts = [{ id: 'p1', kind: 'backend', tile: 't', gen: 1, partition: 'user:a' }, { id: 'p2', kind: 'backend', tile: 't', gen: 5 }];
  const pg = currentGens(parts);
  assert.equal(stateOf(parts[0], pg), 'running', "a person's partition counts its own generations");
});

test('the aggregate figures', () => {
  const a = aggregate(fixture(), { refused: 4, exit: 1 });
  assert.equal(a.total, 9);
  assert.deepEqual(a.classes, { apps: 5, terminals: 3, sub: 1 });
  assert.deepEqual(a.states, { running: 7, draining: 2 });
  assert.deepEqual(a.modes, { vm: 3, namespace: 5, host: 1 });
  assert.deepEqual(a.orgs, [['org:dev', 6], ['user:alice', 2], ['workspace', 1]]);
  // each leaf once: web 100M (two generations), dev 50M (two), t1 700M, s1 20M
  assert.equal(a.memBytes, 870 * MiB);
  assert.equal(a.measured, true);
  assert.equal(a.reservedMiB, 4096);
  assert.equal(a.oldest.id, 's1');
  assert.equal(a.failed, 5);
  const none = aggregate([], undefined);
  assert.equal(none.measured, false);
  assert.equal(none.oldest, null);
  assert.equal(statRows(fixture()).length, 4);
});

test('the filters compose', () => {
  const rows = fixture();
  const ids = (f) => filterRows(rows, f).map((e) => e.id).join(' ');
  assert.equal(ids({ cls: 'terminals' }), 't1 a1 h1');
  assert.equal(ids({ cls: 'terminals', mode: 'vm' }), 't1');
  assert.equal(ids({ state: 'draining' }), 'b3 d7');
  assert.equal(ids({ org: 'workspace' }), 'h1');
  assert.equal(ids({ org: 'org:dev', cls: 'sub' }), 's1');
  assert.equal(ids({ q: 'ALICE' }), 't1 a1', 'the user, the owner');
  assert.equal(ids({ q: 'claude' }), 'a1', "an agent's provider");
  assert.equal(ids({}), rows.map((e) => e.id).join(' '));
});

test('groups and their orders', () => {
  const rows = fixture();
  const byTile = groupRows(rows, 'tile');
  assert.deepEqual(byTile.map((g) => g.key), ['apps/web', 'apps/api', 'apps/dev', 'apps/x']);
  assert.deepEqual(groupRows(rows, 'org').map((g) => [g.key, g.rows.length]), [['org:dev', 6], ['user:alice', 2], ['workspace', 1]]);
  const web = groupStats(byTile[0].rows);
  assert.deepEqual([web.n, web.mem, web.cpu, web.pids, web.up, web.reservedMiB], [3, 120 * MiB, 1, 11, 4000, 2048]);
  const keys = (s) => sortGroups(byTile, s).map((g) => g.key).join(' ');
  assert.equal(keys(''), 'apps/api apps/dev apps/web apps/x');
  assert.equal(keys('-name'), 'apps/x apps/web apps/dev apps/api');
  assert.equal(keys('-mem'), 'apps/dev apps/web apps/api apps/x');
  assert.equal(keys('-n'), 'apps/api apps/web apps/dev apps/x');
  assert.equal(keys('-up'), 'apps/web apps/api apps/dev apps/x');
  assert.equal(keys('pids'), 'apps/x apps/api apps/web apps/dev');
  assert.equal(sortGroups(byTile, 'bogus'), byTile);
});

test('a few thousand rows: every figure, filter, group and order', () => {
  const rows = [];
  for (let i = 0; i < 5000; i++) {
    rows.push({ id: `b${i}`, kind: ['backend', 'terminal', 'agent', 'tile'][i % 4], tile: `apps/t${i % 900}`, gen: 1 + (i % 3), mode: ['vm', 'namespace', 'host'][i % 3],
      owner: `org:o${i % 40}`, uptimeSec: i, leaf: `l${i}`, stats: { cpu: 1, mem: MiB, pids: 1, scope: 'sandbox' } });
  }
  const a = aggregate(rows, {});
  const f = filterRows(rows, { cls: 'apps', mode: 'vm', q: 't1' });
  const g = sortGroups(groupRows(rows, 'tile'), '-mem');
  assert.equal(a.total, 5000);
  assert.ok(f.length > 0 && g.length === 900);
  assert.ok(rows.length > GROUP_AT);
});
