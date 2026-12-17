// hack/ui-harness-needs.test.mjs — the UI harness's one table of what each
// pass needs (hack/ui-harness/needs.js) and the parallel runner's plan of
// runs (all.js), without a browser or an xbind: every pass shots.js
// registers is in the table and nothing else is, every run names a profile
// that exists and a need the runner knows how to meet, every expected SKIP
// is a pattern, and --changed maps a pass's own module to that pass, and
// anything else to every pass.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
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
  // approvalHome's, agentSigninRows', approvalDock's, agentIdle's, settingsWindow's, traceWs' and agentDanger's, which draw on agentchrome.js's fake
  assert.deepEqual(m(['hack/ui-harness/passes/agentchrome-plan.js']).names, ['agentChrome', 'agentDanger', 'agentDecide', 'agentIdle', 'agentSigninRows', 'approvalDock', 'approvalHome', 'approvalUnseen', 'inbox', 'settingsWindow', 'traceWs']);
  assert.equal(m(['web/bx-frame.js']).every, true);
  assert.equal(m(['hack/ui-harness/lib.js']).every, true);
  assert.equal(m(['plans/DECISIONS.md', 'internal/broker/x_test.go']).none, true);
});
