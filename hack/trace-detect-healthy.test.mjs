// hack/trace-detect-healthy.test.mjs — false positives make the debugger
// useless: on a healthy long run (synth with no scenario planted, 5,000
// calls) the detectors (web/trace/detect/) find nothing bad, in every
// flavor, for three seeds — each seed on a worker thread of its own, so the
// nine runs take the time of three. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Worker, isMainThread, parentPort, workerData } from 'node:worker_threads';
import { synth } from '../web/trace/model/synth.js';
import { runDetectors } from '../web/trace/detect/index.js';

const SEEDS = [1, 2, 3];
const CALLS = 5000;

if (!isMainThread) {
  const out = [];
  for (const flavor of ['engine', 'connector', 'acp']) {
    const s = synth({ seed: workerData.seed, calls: CALLS, flavor, scenarios: [] });
    const r = await runDetectors(s, undefined, () => {}, { yield: async () => {} });
    out.push({ flavor, calls: s.sync.head().totals.calls, errors: r.errors, findings: r.findings.map((f) => ({ detector: f.detector, severity: f.severity, title: f.title, calls: f.calls, data: f.data })) });
  }
  parentPort.postMessage(out);
} else {
  test('a healthy long run has no bad finding, in any flavor', async () => {
    const runs = await Promise.all(SEEDS.map((seed) => new Promise((resolve, reject) => {
      const w = new Worker(new URL(import.meta.url), { workerData: { seed } });
      w.once('message', (m) => resolve(m.map((x) => ({ ...x, seed }))));
      w.once('error', reject);
    })));
    const seen = [];
    for (const r of runs.flat()) {
      const what = `${r.flavor} seed ${r.seed}`;
      if (r.flavor !== 'acp') assert.ok(r.calls >= CALLS, `${what}: ${r.calls} calls`);
      assert.deepEqual(r.errors, [], what);
      assert.deepEqual(r.findings.filter((f) => f.severity === 'bad').map((f) => f.title), [], `${what}: no bad finding`);
      // what does fire on random filler: the same directory listed with the same answer three times within six calls
      for (const f of r.findings) {
        assert.ok(f.detector === 'tool-loop' && f.data.tool === 'list_dir' && f.data.count === 3 && f.severity === 'warn', `${what}: ${f.title}`);
        seen.push(`${what}: ${f.title} (calls ${f.calls})`);
      }
    }
    console.log(`# healthy ${CALLS}-call runs, ${runs.flat().length} of them: ${seen.length} findings, none bad${seen.length ? `:\n#   ${seen.join('\n#   ')}` : ''}`);
  });
}
