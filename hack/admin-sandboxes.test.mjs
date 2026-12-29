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
  RANGES, rangeOf, windowOf, peakOf, captionOf, everyWords, LongCache,
  SEVERAL, isSeveral, isSession, placeOf, stopAsk, sortRows,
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

// a session on several tiles (D441): one sandbox, in a group of its own
const SIX = ['apps/web', 'apps/api', 'apps/dev', 'apps/x', 'lib/a', 'lib/b'];
const several = () => [...fixture(),
  { id: 'm1', kind: 'agent', class: 'terminals', tile: 'apps/web', tiles: SIX, owners: ['org:dev', 'user:alice', 'workspace'], owner: 'org:dev', user: 'bob', label: 'claude', mode: 'vm', memMiB: 2048, uptimeSec: 50, personal: true, memMax: 8 << 30,
    stats: { cpu: 90, mem: 300 * MiB, pids: 7, scope: 'sandbox' } },
  { id: 'm2', kind: 'terminal', tile: 'apps/x', tiles: ['apps/x', 'crm/leads'], owners: ['workspace'], user: 'cy', mode: 'namespace', uptimeSec: 9000, stats: { cpu: 1, mem: 10 * MiB, pids: 1, scope: 'sandbox' } }];

test('a session on several tiles: one row, in its own group whatever the grouping, first in every order', () => {
  const rows = several();
  for (const by of ['tile', 'org']) {
    const gs = groupRows(rows, by);
    assert.deepEqual(gs.filter((g) => g.rows.some(isSeveral)).map((g) => [g.key, g.rows.map((e) => e.id).join(' ')]), [[SEVERAL, 'm1 m2']], by);
    assert.equal(gs.reduce((n, g) => n + g.rows.length, 0), rows.length, `${by}: each row once`);
    for (const s of ['', '-name', '-mem', 'mem', '-up', 'up', 'n']) assert.equal(sortGroups(gs, s)[0].key, SEVERAL, `${by} ${s}`);
  }
  assert.equal(groupStats(groupRows(rows, 'tile').find((g) => g.key === 'apps/web').rows).mem, 120 * MiB, "none of its use is its first tile's");
  assert.equal(groupStats(groupRows(rows, 'tile').find((g) => g.key === SEVERAL).rows).mem, 310 * MiB);
  const order = (s) => sortRows(rows.filter(isSeveral), s).map((e) => e.id).join(' ');
  assert.deepEqual([order(''), order('-name'), order('-mem'), order('mem'), order('-up'), order('n')], ['m1 m2', 'm2 m1', 'm1 m2', 'm2 m1', 'm2 m1', 'm1 m2']);
});

test('a session on several tiles is counted once in every total, and in no org\'s', () => {
  const before = aggregate(fixture(), {}), a = aggregate(several(), {});
  assert.equal(a.total, before.total + 2);
  assert.equal(a.classes.terminals, before.classes.terminals + 2);
  assert.equal(a.states.running, before.states.running + 2);
  assert.equal(a.memBytes, before.memBytes + 310 * MiB);
  assert.equal(a.reservedMiB, before.reservedMiB + 2048);
  assert.deepEqual(a.orgs, before.orgs);
  assert.equal(a.several, 2);
  assert.equal(a.orgs.reduce((n, [, k]) => n + k, 0) + a.several, a.total, "the orgs' figures and theirs are every row");
  assert.equal(placeOf(a.oldest), 'x and 1 more');
});

test('the search finds a session by each of its tiles, and by who owns them', () => {
  const rows = several(), ids = (q, f = {}) => filterRows(rows, { q, ...f }).filter(isSeveral).map((e) => e.id).join(' ');
  for (const t of SIX) assert.match(ids(t), /m1/, t);
  assert.equal(ids('crm/'), 'm2');
  assert.equal(ids('user:alice'), 'm1');
  assert.equal(ids('multi-tile'), 'm1 m2');
  assert.equal(ids('bob'), 'm1');
  assert.equal(filterRows(rows, { org: SEVERAL }).map((e) => e.id).join(' '), 'm1 m2', 'their figure is a filter as an org\'s is');
  assert.equal(filterRows(rows, { org: 'org:dev' }).some(isSeveral), false, 'and an org\'s figure counts what it filters to');
});

test('Stop: on a person\'s sessions, and it says whose it is', () => {
  assert.equal(several().filter(isSession).map((e) => e.id).join(' '), 't1 a1 h1 m1 m2');
  assert.equal(stopAsk({ kind: 'terminal', tile: 'apps/x', user: 'alice' }), "Stop alice's terminal on apps/x? It ends now, with whatever runs in it. What it has written stays.");
  assert.match(stopAsk({ kind: 'agent', tile: 'apps/x', user: 'bob', label: 'claude' }), /^Stop bob's agent session \(claude\) on apps\/x\? /);
  const ask = stopAsk(several().find((e) => e.id === 'm1'));
  assert.match(ask, /^Stop bob's agent session \(claude\) on apps\/web and 5 more tiles\? /);
  for (const t of SIX) assert.ok(ask.includes(`\n${t}`), `it names ${t}`);
  assert.match(stopAsk({ kind: 'agent', tile: 'a', tiles: Array.from({ length: 50 }, (_, i) => `t/${i}`), user: 'bob' }), /t\/11\nand 38 more$/);
  assert.match(stopAsk({ kind: 'terminal', tile: 'a', tiles: ['a', 'b'], user: 'bob' }), /on a and 1 more tile\?/);
  assert.doesNotMatch(ask, /\u00b7/);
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

// the chart's ranges (the follow-up to D323): the minute series xbind keeps
// from its start, an hour or a day of it, or 3 minutes of the 2-second one
const MIN = 60e3;
const pt = (t, apps, terminals = 0, sub = 0) => ({ t, apps, terminals, sub });
function dayLong(now, minutes, sinceMinutesAgo = minutes) {
  const series = [];
  for (let i = minutes - 1; i >= 0; i--) series.push(pt(now - (i + 1) * MIN, 2 + (i % 5), i % 3, i === 70 ? 9 : 0));
  return { intervalSec: 60, since: now - sinceMinutesAgo * MIN, points: series.length, series };
}

test('ranges: the default is an hour with the long series, 3 minutes without', () => {
  assert.deepEqual(RANGES.map((r) => [r.id, r.word]), [['3m', '3 min'], ['1h', '1 h'], ['24h', '24 h']]);
  const withLong = { cur: pt(1, 1), series: [], long: { intervalSec: 60, since: 0, points: 0 } };
  const old = { cur: pt(1, 1), series: [] };
  assert.equal(rangeOf('', withLong).id, '1h');
  assert.equal(rangeOf('', old).id, '3m');
  assert.equal(rangeOf('24h', withLong).id, '24h');
  assert.equal(rangeOf('24h', old).id, '3m', 'a long range from an older xbind falls back');
  assert.equal(rangeOf('3m', withLong).id, '3m');
  assert.equal(rangeOf('bogus', withLong).id, '1h');
  assert.equal(everyWords(RANGES[0], { intervalSec: 2 }), 'a point every 2 s');
  assert.equal(everyWords(RANGES[1], {}), 'a point a minute');
});

test('windows: an hour of a day, the count now last; a range xbind is younger than starts at its start', () => {
  const now = Date.parse('2026-12-13T23:00:00Z');
  const a = { cur: pt(now, 5, 1, 0), intervalSec: 2, series: [pt(now - 4000, 4), pt(now - 2000, 5)], long: dayLong(now, 1440) };
  const hour = windowOf(a, RANGES[1]);
  assert.equal(hour.pts.length, 61, 'sixty minute points and the count now');
  assert.equal(hour.pts[hour.pts.length - 1].t, now);
  assert.equal(hour.start, now - 60 * MIN);
  assert.equal(hour.partial, false);
  const day = windowOf(a, RANGES[2]);
  assert.equal(day.pts.length, 1441, 'the 1440 minute points (the oldest exactly a day old) and the count now');
  assert.equal(day.partial, false);
  const short = windowOf(a, RANGES[0]);
  assert.equal(short.pts.length, 2);
  assert.equal(short.partial, true, 'the 2-second sampler started 4 s ago');
  assert.equal(short.span, 4000, 'drawn over what there is, from its first point');
  const seconds = windowOf({ cur: pt(now, 6), intervalSec: 2, series: [], long: { intervalSec: 60, since: now - 12000, points: 1, series: [pt(now - 12000, 0)] } }, RANGES[1]);
  assert.deepEqual([seconds.pts.length, seconds.start, seconds.span, seconds.fromStart], [2, now - 12000, 12000, true], 'xbind 12 s old: its first point to now, the whole width');
  // xbind started 10 minutes ago: the hour and the day start at its first point
  const young = { cur: pt(now, 3), intervalSec: 2, series: [], long: dayLong(now, 10) };
  for (const r of [RANGES[1], RANGES[2]]) {
    const w = windowOf(young, r);
    assert.equal(w.partial, true);
    assert.equal(w.fromStart, true);
    assert.equal(w.start, now - 10 * MIN);
    assert.equal(w.since, now - 10 * MIN);
    assert.equal(w.span, 10 * MIN);
    assert.equal(w.pts.length, 11);
  }
  const at = (t) => new Date(t).toISOString().slice(11, 16);
  assert.equal(captionOf(RANGES[1], hour, a, at), 'last hour, a point a minute');
  assert.equal(captionOf(RANGES[2], day, a, at), 'last 24 hours, a point a minute');
  assert.equal(captionOf(RANGES[1], windowOf(young, RANGES[1]), young, at), 'since 22:50, when this xbind started, a point a minute');
  assert.equal(captionOf(RANGES[0], short, a, at), 'since 22:59, a point every 2 s');
  const full = { cur: pt(now, 1), intervalSec: 2, series: Array.from({ length: 90 }, (_, i) => pt(now - (89 - i) * 2000, 1)) };
  assert.equal(captionOf(RANGES[0], windowOf(full, RANGES[0]), full, at), 'last 3 minutes, a point every 2 s');
  assert.deepEqual(windowOf(null, RANGES[1]).pts, []);
});

test('the peak: the most at once in the range, at the latest time it was reached', () => {
  assert.equal(peakOf([]), null);
  assert.deepEqual(peakOf([pt(1, 2), pt(2, 5, 1), pt(3, 1), pt(4, 4, 2), pt(5, 0)]), { n: 6, t: 4 });
  const now = Date.parse('2026-12-13T23:00:00Z');
  const a = { cur: pt(now, 2), intervalSec: 2, series: [], long: dayLong(now, 1440) };
  // the spike (9 sub-sandboxes, 71 minutes ago) is in the day, not in the hour
  const dayPeak = peakOf(windowOf(a, RANGES[2]).pts), hourPeak = peakOf(windowOf(a, RANGES[1]).pts);
  assert.equal(dayPeak.t, now - 71 * MIN);
  assert.ok(dayPeak.n > hourPeak.n);
  assert.ok(hourPeak.t >= now - 60 * MIN);
});

test('the day\'s points: asked once a long range is drawn and xbind keeps them, then at most once a minute', () => {
  let clock = 1000;
  const c = new LongCache(() => clock);
  assert.equal(c.need('', undefined), false, 'nothing to go by: nothing asked');
  assert.equal(c.need('', { cur: pt(1, 1), series: [], long: { intervalSec: 60, since: 7, points: 2 } }), true, "the poll's summary says xbind keeps them: asked");
  const withPoints = { cur: pt(5, 1), series: [], long: { intervalSec: 60, since: 7, points: 2, series: [pt(1, 1), pt(2, 2)] } };
  const got = c.take(withPoints);
  assert.equal(got.long.series.length, 2);
  const bare = { cur: pt(6, 1), series: [], long: { intervalSec: 60, since: 7, points: 2 } };
  assert.equal(c.need('', bare), false, 'kept for a minute');
  assert.equal(c.take(bare).long.series.length, 2, 'an answer without them is merged with the last ones');
  assert.equal(c.need('3m', bare), false, 'not for the short range');
  clock += 55000;
  assert.equal(c.need('1h', bare), true, 'a minute on: asked again');
  clock -= 50000;
  const restarted = { cur: pt(9, 1), series: [], long: { intervalSec: 60, since: 99, points: 1 } };
  assert.equal(c.need('1h', restarted), true, 'a new since: xbind restarted');
  assert.equal(c.merge(restarted).long.series, undefined, "another start's points are never merged in");
  const old = { cur: pt(9, 1), series: [] };
  assert.equal(c.need('1h', old), false, 'an older xbind has none to ask for');
  assert.equal(c.take(old), old);
});
