// hack/tile-runtime-model.test.mjs — the Runtime tool's arithmetic
// (web/tile-runtime-model.js, D388), run by `make js-test`: the routes'
// JSON (hack/fixtures/tile-runtime/, shaped as plans/tile-runtime.md has
// them) into the charts' series, the active bands, the marks, the requests
// unit and its boundaries, the average duration, a missing series, the
// sandbox and process tree, the peers' bars; null stays null.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  RANGES, UNITS, HIST_MS, PROCS_MS, PEERS_MS, avgPerSecond, unitFor, activeBand, marksOf, durAvg, okOf, chartsOf, sumOf,
  tree, procTree, procKey, uptimeOf, memShare, killBody, backendBody, stopBody, canRestart, weightOf, peerBars,
} from '../web/tile-runtime-model.js';

const fx = (name) => JSON.parse(readFileSync(new URL(`./fixtures/tile-runtime/${name}.json`, import.meta.url), 'utf8'));
const H1 = fx('hist-1h'), H24 = fx('hist-24h'), H30 = fx('hist-30d');
const ADMIN = fx('procs-admin'), USER = fx('procs-user');
// a history of n buckets of `step` seconds with the series given
const hist = (step, series, extra = {}) => ({ tile: 'apps/x', range: '1h', step, t0: 1000, n: Object.values(series)[0]?.length ?? 0, now: 5000, series, ...extra });

test('the ranges and the refresh periods are the contract\'s', () => {
  assert.deepEqual(RANGES, ['1h', '24h', '30d']);
  assert.deepEqual(UNITS, ['per-s', 'per-min', 'per-h']);
  assert.deepEqual(HIST_MS, { '1h': 10000, '24h': 60000, '30d': 300000 });
  assert.equal(PROCS_MS, 3000);
  assert.equal(PEERS_MS, 30000);
});

test('the requests unit: the person\'s pick, else the rate whose average is nearest 10', () => {
  // the fixtures: a busy hour, a quiet day, a month
  assert.ok(Math.abs(avgPerSecond(H1) - 13.11) < 0.01, `1h ${avgPerSecond(H1)}`);
  assert.ok(Math.abs(avgPerSecond(H24) - 0.0149) < 0.0001, `24h ${avgPerSecond(H24)}`);
  assert.ok(Math.abs(avgPerSecond(H30) - 0.1776) < 0.0001, `30d ${avgPerSecond(H30)}`);
  assert.equal(unitFor(H1), 'per-s');
  assert.equal(unitFor(H24), 'per-h');
  assert.equal(unitFor(H30), 'per-min');
  assert.equal(unitFor(H1, 'per-h'), 'per-h', 'a pick wins');
  assert.equal(unitFor(H1, 'per-day'), 'per-s', 'a pick that is no unit is none');
  // a null bucket counts in neither sum: 20 requests in two seen 10 s buckets
  assert.equal(avgPerSecond(hist(10, { req: [10, null, 10] })), 1);
  // the boundaries: per hour below √(100/216000) a second, per second above √(100/60)
  const at = (perS) => unitFor(hist(10, { req: [perS * 10] }));
  assert.equal(at(0.0214), 'per-h');
  assert.equal(at(0.0216), 'per-min');
  assert.equal(at(1.29), 'per-min');
  assert.equal(at(1.292), 'per-s');
  assert.equal(at(0), 'per-s', 'nothing at all: per second');
  assert.equal(unitFor(hist(10, {})), 'per-s', 'no req series: per second');
  assert.equal(unitFor(hist(10, { req: [null, null] })), 'per-s', 'nothing seen: per second');
});

test('the active band: active seconds over the step, clamped; null stays null', () => {
  assert.deepEqual(activeBand(hist(10, { active: [10, 5, 0, null, 12, -1] })), [1, 0.5, 0, null, 1, 0]);
  assert.equal(activeBand(hist(10, { req: [1] })), null, 'missing series');
  const b = activeBand(H24);
  assert.equal(b.length, 288);
  assert.equal(b[14], 0.85, 'a wake-up\'s bucket: running for part of it');
  assert.equal(b[0], 0, 'stopped: an idle zero, not a gap');
  assert.equal(b[50], null, 'xbind down: a gap');
});

test('the marks: in range, oldest first, worded; a start, a stop and a wake-up', () => {
  const h = hist(10, { req: [1, 1, 1] }, { marks: [
    { t: 1020, kind: 'stop', cause: 'idle' }, { t: 1005, kind: 'wake', cause: 'request', by: 'apps/crm' },
    { t: 999, kind: 'start', cause: 'cron' }, { t: 1031, kind: 'start', cause: 'deploy' }, { t: 'x', kind: 'stop' }, { t: 1010, kind: 'odd' },
  ] });
  assert.deepEqual(marksOf(h, (m) => `${m.kind}:${m.cause ?? ''}`), [
    { t: 1005, kind: 'wake', label: 'wake:request' }, { t: 1010, kind: 'start', label: 'odd:' }, { t: 1020, kind: 'stop', label: 'stop:idle' },
  ]);
  assert.deepEqual(marksOf(hist(10, { req: [1] }), () => ''), [], 'no marks');
  const m = marksOf(H1, () => '');
  assert.deepEqual(m.map((x) => x.kind), ['stop', 'start', 'wake']);
});

test('the average duration: ms over requests; null where there was no request', () => {
  assert.deepEqual(durAvg([100, 0, 50, null, 30], [4, 0, null, 2, 3]), [25, null, null, null, 10]);
  assert.equal(durAvg(null, [1]), null);
  assert.equal(durAvg([1], null), null);
  assert.deepEqual(okOf([10, null, 5, 3], [2, 1, null, 9]), [8, null, 5, 0], 'ok and errors stack to the total');
});

test('the charts: their order, their series and units, the requests in the unit, the ceilings', () => {
  const c = chartsOf(H1, 'per-s');
  assert.deepEqual(c.map((x) => x.id), ['cpu', 'mem', 'req', 'dur', 'io', 'net', 'procs']);
  assert.deepEqual(c.map((x) => x.heading), ['CPU', 'Memory', 'Requests', 'Duration', 'I/O', 'Network', 'Processes']);
  const by = Object.fromEntries(c.map((x) => [x.id, x]));
  assert.deepEqual(by.cpu.series.map((s) => [s.id, s.label, s.unit, s.kind, s.tone]), [['avg', 'avg', 'cores', 'area', 0], ['max', 'max', 'cores', 'line', 1]]);
  assert.deepEqual(by.cpu.ceiling, { value: 2, label: 'limit' });
  assert.deepEqual(by.mem.ceiling, { value: 512 * 1048576, label: 'limit' });
  assert.deepEqual(by.procs.ceiling, { value: 256, label: 'limit' });
  assert.equal(by.req.ceiling, null);
  assert.deepEqual(by.req.series.map((s) => [s.id, s.label, s.unit, s.kind, s.stack, s.tone]), [['ok', 'ok', 'per-s', 'bars', 'r', 0], ['err', 'errors', 'per-s', 'bars', 'r', 5]]);
  const i = 186; // the burst of errors
  const req = H1.series.req[i], err = H1.series.err[i];
  assert.equal(by.req.series[0].values[i], (req - err) / 10);
  assert.equal(by.req.series[1].values[i], err / 10);
  assert.equal(by.req.series[0].values[245], null, 'the gap');
  const pm = chartsOf(H1, 'per-min').find((x) => x.id === 'req');
  assert.equal(pm.series[1].values[i], (err * 60) / 10, 'per minute');
  assert.equal(by.dur.series[0].unit, 'ms');
  assert.equal(by.dur.series[0].values[i], H1.series.durMs[i] / req);
  assert.deepEqual(by.io.series.map((s) => [s.label, s.unit]), [['read', 'bytes-per-s'], ['write', 'bytes-per-s']]);
  assert.equal(by.io.series[0].values[3], H1.series.ioRead[3] / 10, 'bytes a bucket as bytes a second');
  assert.deepEqual(by.net.series.map((s) => s.label), ['sent', 'received']);
  assert.equal(by.net.series[1].values[245], null);
  // the cpu and memory values are the answer's own
  assert.equal(by.cpu.series[0].values, H1.series.cpuAvg);
});

test('a missing series: its chart keeps the others; a chart with none is left out', () => {
  const only = chartsOf(hist(10, { cpuAvg: [0.1, null], req: [4, 0] }), 'per-s');
  assert.deepEqual(only.map((c) => [c.id, c.series.map((s) => s.id)]), [['cpu', ['avg']], ['req', ['ok']]], 'no err: the requests alone; no durMs: no Duration');
  assert.deepEqual(only[1].series[0].values, [0.4, 0]);
  assert.deepEqual(chartsOf(hist(10, {}), 'per-s'), [], 'nothing: no chart');
  assert.deepEqual(chartsOf({ step: 10 }, 'per-s'), []);
  assert.deepEqual(chartsOf(hist(10, { cpuAvg: [1] }, { limits: { cpu: 0, memBytes: -1 } }), 'per-s')[0].ceiling, null, 'no limit: no ceiling');
  assert.equal(chartsOf(hist(10, { cpuAvg: [1] }, { limits: undefined }), 'per-s')[0].ceiling, null);
  assert.equal(sumOf(H24, 'wakes'), 19);
  assert.equal(sumOf(hist(10, { req: [1] }), 'wakes'), null);
  assert.equal(sumOf(hist(10, { wakes: [1, null, 2] }), 'wakes'), 3);
});

test('the tree: sandboxes under their parent, processes by parentage, the first process', () => {
  const t = tree(ADMIN);
  assert.deepEqual(t.map((n) => [n.sb.id, n.depth]), [['sb-b1', 0], ['sb-b2', 0], ['sb-b3', 0], ['sb-t1', 0], ['sb-a1', 1], ['sb-t2', 0], ['sb-a2', 0], ['sb-x1', 0]]);
  const b1 = t[0];
  assert.deepEqual(b1.rows.map((r) => [r.p.pid, r.depth]), [[1, 0], [2, 1], [9, 2], [12, 2], [13, 3], [15, 1]]);
  assert.equal(b1.first, 1);
  assert.deepEqual(t[4].rows.map((r) => [r.p.pid, r.p.name]), [[52311, 'firecracker']], 'a VM: the host\'s side of it, the VM itself');
  assert.equal(t[4].first, 52311, 'marked first: true');
  // the mark wins over the shape: a first process that isn't the tree's one root
  const q = (pid, ppid, first) => ({ pid, ppid, start: pid, ...(first ? { first: true } : {}) });
  assert.equal(procTree([q(1, 0), q(5, 1, true), q(6, 5)]).first, 5);
  assert.equal(procTree([q(1, 0), q(2, 1)]).first, 1, 'no mark (an older listing): the one root');
  assert.equal(procTree([q(3, 0), q(4, 0)]).first, null, 'no mark and two roots: none');
  // from flat lists: orphans are roots, a pid seen twice once, a cycle each once
  const p = (pid, ppid) => ({ pid, ppid, start: pid });
  const f = procTree([p(7, 3), p(3, 1), p(5, 99), p(3, 1), p(8, 7), p(1, 0)]);
  assert.deepEqual(f.rows.map((r) => [r.p.pid, r.depth]), [[1, 0], [3, 1], [7, 2], [8, 3], [5, 0]]);
  assert.equal(f.first, null, 'two roots: no first');
  const cyc = procTree([p(4, 6), p(6, 4)]);
  assert.deepEqual(cyc.rows.map((r) => r.p.pid).sort(), [4, 6]);
  const sbCycle = tree({ sandboxes: [{ id: 'a', parent: 'b' }, { id: 'b', parent: 'a' }, { id: 'c', parent: 'c' }] });
  assert.deepEqual(sbCycle.map((n) => n.sb.id).sort(), ['a', 'b', 'c'], 'a cycle of parents: each once');
  assert.deepEqual(tree(null), []);
  assert.deepEqual(tree({ sandboxes: [null, { kind: 'x' }] }), [], 'no id: not drawn');
  assert.deepEqual(tree(USER).map((n) => n.sb.id), ['sb-b1', 'sb-b2', 'sb-t1', 'sb-a1']);
});

test('a process\'s identity, a sandbox\'s uptime and memory share, null as null', () => {
  const sb = ADMIN.sandboxes[0], pr = sb.procs[1];
  assert.equal(procKey(sb, pr), `sb-b1:2:${pr.start}`);
  assert.notEqual(procKey(sb, { ...pr, start: pr.start + 1 }), procKey(sb, pr), 'a recycled pid is another process');
  assert.equal(uptimeOf(sb, ADMIN.at), ADMIN.at - sb.started);
  assert.equal(uptimeOf({}, 5), null);
  assert.equal(memShare(sb), 233 / 512);
  assert.equal(memShare({ usage: { mem: 5 }, limit: {} }), null, 'no limit: no bar');
  assert.equal(memShare({ usage: { mem: 9 }, limit: { mem: 4 } }), 1);
  assert.equal(memShare({ usage: { mem: null }, limit: { mem: 4 } }), null);
  assert.equal(ADMIN.sandboxes[0].procs.find((x) => x.pid === 13).fds, null, 'the fixture holds an unknown fds');
});

test('the bodies the routes take, exactly', () => {
  const sb = ADMIN.sandboxes[0], pr = sb.procs[1];
  assert.deepEqual(killBody('apps/shop', sb, pr, 'TERM'), { tile: 'apps/shop', sandbox: 'sb-b1', pid: pr.hostPid, start: pr.start, signal: 'TERM' }, 'the host\'s pid');
  assert.equal(pr.hostPid, 40014);
  assert.deepEqual(killBody('apps/shop', sb, { pid: 7, start: 9 }, 'KILL'), { tile: 'apps/shop', sandbox: 'sb-b1', pid: 7, start: 9, signal: 'KILL' }, 'no hostPid: its pid');
  assert.deepEqual(stopBody('apps/shop', { sandbox: 'sb-t1', pid: 40007, start: 881213 }), { tile: 'apps/shop', sandbox: 'sb-t1', pid: 40007, start: 881213, signal: 'TERM' }, 'the stop a refusal offers');
  assert.ok(canRestart(sb) && !canRestart({ kind: 'backend', partition: 'user:ana' }) && !canRestart({ kind: 'terminal' }), 'a partition takes stop only');
  assert.deepEqual(backendBody('apps/shop', sb, 'restart'), { tile: 'apps/shop', action: 'restart' });
  assert.deepEqual(backendBody('apps/shop', ADMIN.sandboxes[1], 'stop'), { tile: 'apps/shop', deployment: 'dev', action: 'stop' });
  assert.deepEqual(backendBody('apps/shop', { partition: 'user:ana' }, 'stop'), { tile: 'apps/shop', partition: 'user:ana', action: 'stop' });
});

test('the peers\' bars: each over its list\'s largest; egress by its connections', () => {
  const P = fx('peers-1h');
  const out = peerBars(P.out);
  assert.equal(out[0].share, 1, 'the largest');
  assert.equal(weightOf(P.out[1]), 1830, 'egress: connections');
  assert.equal(out[1].share, 1830 / 51200);
  assert.equal(out.length, P.out.length, 'every row, in its order');
  assert.ok(out.every((r) => r.share >= 0 && r.share <= 1));
  assert.deepEqual(peerBars([{ peer: 'a', req: 0 }, { peer: 'b', req: null }]).map((r) => r.share), [0, 0], 'nothing counted: no bar');
  assert.deepEqual(peerBars(null), []);
  assert.deepEqual(peerBars([null, { peer: 'a', req: 2 }]).map((r) => r.peer), ['a']);
  assert.equal(weightOf({ kind: 'egress', req: 4 }), 4, 'egress without conns: its count');
});
