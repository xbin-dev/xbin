// hack/ui-harness-needs.test.mjs — the UI harness's one table of what each
// pass needs (hack/ui-harness/needs.js) and the parallel runner's plan of
// runs (all.js), without a browser or an xbind: every pass shots.js
// registers is in the table and nothing else is, every run names a profile
// that exists and a need the runner knows how to meet, every expected SKIP
// is a pattern, and --changed maps a pass's own module to that pass, and
// anything else to every pass; and the scheduler runs the passes that
// assert a wall-clock budget (needs.js alone) last, alone, one at a time.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createRequire } from 'node:module';
import { test } from 'node:test';

const require = createRequire(import.meta.url);
const { PROFILES, PASSES } = require('./ui-harness/needs.js');
const all = require('./ui-harness/all.js');

// what shots.js registers (Playwright loads lazily: --list needs none)
const registered = execFileSync(process.execPath, ['shots.js', '--list'], { cwd: new URL('./ui-harness/', import.meta.url), encoding: 'utf8' })
  .trim().split('\n').sort();

test('needs.js lists exactly the passes shots.js registers', () => {
  assert.deepEqual(Object.keys(PASSES).sort(), registered);
});

test('every pass names profiles, needs and SKIP patterns the runner knows', () => {
  for (const [name, p] of Object.entries(PASSES)) {
    for (const prof of p.on || ['plain']) assert.ok(PROFILES[prof], `${name}: no profile ${prof}`);
    for (const [prof, res] of Object.entries(p.skips || {})) {
      assert.ok((p.on || ['plain']).includes(prof), `${name}: skips for ${prof}, which it doesn't run on`);
      for (const re of res) assert.ok(re instanceof RegExp, `${name}@${prof}: a SKIP pattern is a RegExp`);
    }
    if (p.all === false) assert.ok(p.why, `${name}: out of --all, and why`);
  }
  for (const r of all.runsOf([])) for (const k of r.needs) assert.ok(all.NEEDS[k], `${r.id}: unknown need ${k}`);
});

test('--all is one run per pass and profile, the excluded ones named', () => {
  const runs = all.runsOf([]);
  assert.equal(new Set(runs.map((r) => r.id)).size, runs.length);
  for (const n of Object.keys(PASSES).filter((k) => PASSES[k].all === false)) assert.ok(!runs.some((r) => r.pass === n), n);
  assert.throws(() => all.runsOf(['noSuchPass']), /unknown pass/);
  // a pass asked for by name runs, even one out of --all
  assert.ok(all.runsOf(['demoStills']).length === 1);
});

test('--changed: a pass module reaches its passes, a product file every pass, a plan none', () => {
  const m = all.mapChanged;
  assert.deepEqual(m(['hack/ui-harness/passes/users.js']).names, ['users']);
  // agentchrome-plan.js is required by agentchrome.js: agentChrome's — and
  // approvalHome's, agentSigninRows', approvalDock's, agentIdle's, settingsWindow's, traceWs', dockHead's and agentDanger's, which draw on agentchrome.js's fake
  assert.deepEqual(m(['hack/ui-harness/passes/agentchrome-plan.js']).names, ['agentChrome', 'agentDanger', 'agentDecide', 'agentIdle', 'agentSigninRows', 'approvalDock', 'approvalHome', 'approvalUnseen', 'dockHead', 'inbox', 'settingsWindow', 'severalTiles', 'traceWs']);
  assert.equal(m(['web/bx-frame.js']).every, true);
  assert.equal(m(['hack/ui-harness/lib.js']).every, true);
  assert.equal(m(['plans/DECISIONS.md', 'internal/broker/x_test.go']).none, true);
});

test('a pass that asserts a budget in ms is measured alone (needs.js alone); its alone parts are its own', () => {
  for (const [name, p] of Object.entries(PASSES)) {
    if (p.alone === undefined) continue;
    assert.ok(p.alone === true || (Array.isArray(p.alone) && p.alone.length > 0), `${name}: alone is true or a list of its parts`);
    if (Array.isArray(p.alone)) for (const part of p.alone) assert.ok(Object.values(p.parts || {}).some((ps) => ps.includes(part)), `${name}: its alone part ${part} is one of its parts`);
  }
  // every check that says "≤ … ms" (a first frame ≤ 400 ms, interactive … (≤ 1000)): its pass runs alone
  const dir = new URL('./ui-harness/passes/', import.meta.url);
  const timed = readdirSync(dir).filter((f) => f.endsWith('.js') && readFileSync(new URL(f, dir), 'utf8').split('\n').some((l) => /check\(/.test(l) && /≤/.test(l) && /\bms\b/.test(l)));
  assert.ok(timed.includes('trace3d.js') && timed.includes('tracedebug.js'), `the budgets are found (${timed})`);
  for (const f of timed) for (const name of all.mapChanged([`hack/ui-harness/passes/${f}`]).names) assert.ok(PASSES[name].alone, `${name} (${f}) asserts a budget in ms: needs.js alone`);
  const q = Object.fromEntries(all.runsOf(['trace3d', 'assistPanel', 'users']).map((r) => [r.id, r.alone]));
  assert.deepEqual(q, { 'trace3d[budget]@plain': true, 'trace3d[views]@plain': false, 'assistPanel@plain': true, 'assistPanel@light': true, 'users@plain': false });
});

// a fake run: its boot and its pass take ms of their own; ev records what is open when
const tick = (ms) => new Promise((r) => setTimeout(r, ms));
function fakeExec(ev, { fail = '' } = {}) {
  return async (r, g) => {
    if (r.alone) await g.boot();
    ev.push(['boot', r.id, 1]); await tick(r.boot); ev.push(['boot', r.id, -1]);
    if (r.alone) g.booted();
    if (r.alone && !(await g.turn())) return { id: r.id, verdict: 'NOT RUN' };
    ev.push(['run', r.id, 1]);
    if (r.id === fail) { ev.push(['run', r.id, -1]); throw new Error('its runner broke'); } // (its gate still held: the scheduler lets it go)
    await (typeof r.ms === 'number' ? tick(r.ms) : r.ms); ev.push(['run', r.id, -1]);
    if (r.alone) g.done();
    return { id: r.id, verdict: 'PASS' };
  };
}
const mk = (id, alone, boot, ms, iso = false) => ({ id, alone, boot, ms, P: { env: iso ? { HARNESS_ISOLATE: '1' } : {} } });

test('the scheduler: the others side by side; then each quiet run alone, one at a time, booted beforehand', async () => {
  const todo = [mk('a', false, 5, 60), mk('q1', true, 12, 15), mk('b', false, 3, 40), mk('c', false, 3, 30, true), mk('q2', true, 20, 15),
    mk('d', false, 2, 10), mk('e', false, 2, 10, true), mk('q3', true, 2, 15)];
  const ev = [], done = [];
  let said = -1;
  const s = all.scheduler([...todo], { n: 4, iso: 1, exec: fakeExec(ev), onDone: (r, res) => done.push(`${r.id}:${res.verdict}`), onAlone: (k) => { said = k; ev.push(['quiet', '', 0]); } });
  const ms = await s.run();
  assert.equal(done.length, todo.length);
  assert.ok(done.every((x) => x.endsWith(':PASS')), done.join(' '));
  assert.equal(said, 3);
  assert.ok(ms > 0, `the quiet phase took ${ms} ms`);
  const open = new Set();
  let loudAtOnce = 0, isoAtOnce = 0;
  const startOf = (kind, id) => ev.findIndex(([k, i, d]) => k === kind && i === id && d > 0);
  const endOf = (kind, id) => ev.findIndex(([k, i, d]) => k === kind && i === id && d < 0);
  for (const [kind, id, d] of ev) {
    if (kind === 'quiet') continue;
    if (kind === 'run' && d > 0 && id.startsWith('q')) assert.deepEqual([...open], [], `${id} measured while ${[...open].join(', ')} ran`);
    if (d > 0) open.add(`${kind}:${id}`); else open.delete(`${kind}:${id}`);
    loudAtOnce = Math.max(loudAtOnce, new Set([...open].filter((x) => !x.includes(':q')).map((x) => x.split(':')[1])).size);
    isoAtOnce = Math.max(isoAtOnce, new Set([...open].filter((x) => /:[ce]$/.test(x)).map((x) => x.split(':')[1])).size);
  }
  assert.ok(loudAtOnce >= 3, `the others ran side by side (${loudAtOnce} at once)`);
  assert.equal(isoAtOnce, 1, 'isolated ones at most iso at once');
  const lastLoudEnd = Math.max(...['a', 'b', 'c', 'd', 'e'].map((id) => endOf('run', id)));
  const lastLoudStart = Math.max(...['a', 'b', 'c', 'd', 'e'].map((id) => startOf('boot', id)));
  for (const q of ['q1', 'q2', 'q3']) {
    assert.ok(startOf('boot', q) > lastLoudStart, `${q} boots once every other run has started`);
    assert.ok(startOf('run', q) > lastLoudEnd, `${q} is measured once every other run is done`);
  }
  assert.ok(ev.findIndex(([k]) => k === 'quiet') < Math.min(...['q1', 'q2', 'q3'].map((q) => startOf('run', q))), 'the quiet phase is said as it begins');
});

test('the scheduler: a quiet run whose runner broke lets the next have its turn; stop() ends the waits', async () => {
  const ev = [], done = [];
  const s = all.scheduler([mk('a', false, 2, 20), mk('q1', true, 2, 10), mk('q2', true, 2, 10)], { n: 3, exec: fakeExec(ev, { fail: 'q1' }), onDone: (r, res) => done.push(`${r.id}:${res.verdict}`) });
  await s.run();
  assert.deepEqual(done.sort(), ['a:PASS', 'q1:FAIL', 'q2:PASS']);
  // stopped while a quiet run waits for its turn behind one that never ends
  const ev2 = [], done2 = [];
  let end;
  const s2 = all.scheduler([mk('slow', false, 1, new Promise((r) => { end = r; })), mk('q', true, 1, 10)], { n: 2, exec: fakeExec(ev2), onDone: (r, res) => done2.push(`${r.id}:${res.verdict}`) });
  const ran = s2.run();
  await tick(30);
  s2.stop();
  await tick(20);
  assert.deepEqual(done2, ['q:NOT RUN'], 'stopped: the quiet run waiting for its turn is not run');
  end(); // (the runner ends what is in flight by killing its group)
  await ran;
  assert.deepEqual(done2, ['q:NOT RUN', 'slow:PASS']);
});

test('the runner ends only once its lock holders have: none is alive after it', async () => {
  // holders as the port leases, the isolated slots and the build lock are: they hold until their stdin closes
  const alive = (pid) => { try { process.kill(pid, 0); return true; } catch { return false; } };
  const made = [];
  const dir = mkdtempSync(join(tmpdir(), 'holders-'));
  // (a lease's shape: one process; the build lock's: flock and the shell it runs)
  for (const cmd of [['bash', ['-c', 'echo held; exec cat >/dev/null']], ['flock', [join(dir, 'lock'), '-c', 'echo held; exec cat >/dev/null']]]) {
    const h = all.holder(spawn(cmd[0], cmd[1], { stdio: ['pipe', 'pipe', 'ignore'] }));
    await new Promise((res) => h.stdout.once('data', res));
    made.push(h);
  }
  assert.deepEqual(made.map((h) => alive(h.pid)), [true, true], 'they hold');
  all.letGo(made[0]); // one let go as a run's end lets its lease go; the other still held when the runner ends
  await all.holdersGone();
  assert.deepEqual(made.map((h) => alive(h.pid)), [false, false], 'a holder outlived the wait');
  await all.holdersGone(); // nothing left to wait for
  rmSync(dir, { recursive: true });
});
