/**
 * trace/views3d/state-worker.js — the state path's module worker
 * (/vendor/trace/views3d/state-worker.js, a same-origin module: allowed by
 * xbind's `script-src 'self'`): builds the states, the recurrence matrix and
 * the PCA projection off the page's thread. state.js runs the same functions
 * on its own thread when a worker cannot start.
 */
import { stateModel, recurrence, embed } from './state-model.js';

let m = null;
self.onmessage = (e) => {
  const { id, op, a } = e.data;
  try {
    let out, transfer = [];
    if (op === 'build') {
      m = stateModel(a);
      out = { N: m.N, kind: m.kind, k: m.k, runs: m.runs, runOf: m.runOf, after: m.after, items: m.items.map((x) => ({ n: x.n, run: x.run, at: x.at })), sigCtx: m.sigCtx, sigAct: m.sigAct };
    } else if (op === 'rec') {
      out = recurrence(m, a.mode, a.a, a.b, a.B);
      transfer = [out.cells.buffer];
    } else if (op === 'embed') {
      out = embed(m, a.mode, 3);
      transfer = [out.xyz.buffer];
    } else throw new Error(`no op ${op}`);
    self.postMessage({ id, out }, transfer);
  } catch (err) {
    self.postMessage({ id, error: String(err?.message || err) });
  }
};
