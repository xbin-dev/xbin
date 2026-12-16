/**
 * trace/views3d/state-model.js — each call's state as MinHash signatures
 * (pure), for the state path and its recurrence plot.
 *
 * A state has two halves, k slots each:
 *   context  the set of the last W parts the call's conversation took in —
 *            messages, tool results (or their stubs once masked), the
 *            compaction summary, the notes — rebuilt from the timeline
 *            (steps), every call alike. A window, not the whole: a growing
 *            set changes less with each call, which would make every late
 *            stretch look like it stood still;
 *   actions  what the run had just done: each tool call of the call before
 *            (K calls before, if asked; the tool with its arguments' hash, and its result's
 *            hash).
 * A loop (the same tool, the same arguments, the same result) adds nothing
 * new to the window and repeats its actions: both halves stand still.
 * A compaction rewrites the context: a jump. An event log with no calls
 * (ACP) gives a state per tool call instead.
 */
import { hashStr, addHash, emptySig, seedsOf, jaccard, bitsOf } from './minhash.js';
import { pca } from './pca.js';
import { lanesOf } from './data.js';

export const MODES = Object.freeze(['both', 'context', 'actions']);

/**
 * @param {object} a
 * @param {object} a.index     data.js loadIndex() (count 0: the event log only)
 * @param {object[]} a.steps
 * @param {number} a.t0        Head.t0
 * @param {number} [a.window]  K: the calls before a call whose actions are its state (default 1: the tool calls it answers)
 * @param {number} [a.recent]  W: the parts of the conversation a state holds (default 120)
 * @param {number} [a.k]       slots per half (default 64)
 */
export function stateModel({ index, steps, t0 = 0, window: K = 1, recent: W = 120, k = 64, seed = 7 }) {
  const seeds = seedsOf(k, seed), seedsA = seedsOf(k, seed + 1);
  const items = [];
  if (index.count) {
    const rows = [];
    for (const lane of lanesOf(index).values()) rows.push(...lane);
    rows.sort((a, b) => index.n[a] - index.n[b]);
    for (const r of rows) items.push({ n: index.n[r], row: r, run: (index.dict.run || [])[index.col.run[r]] ?? '', at: index.col.at[r] + t0 });
  } else {
    for (const s of steps) if (s.kind === 'tool') items.push({ n: s.seq, row: -1, run: s.run, at: s.at, tool: s });
  }
  const N = items.length;
  const sigCtx = new Uint32Array(N * k), sigAct = new Uint32Array(N * k);
  const runs = [...new Set(items.map((x) => x.run))];
  const runOf = new Uint16Array(N);
  const after = new Uint8Array(N); // 1: the first state of its run after a compaction
  const state = new Map(), acts = new Map(), seen = new Map();
  const runState = (r) => {
    let s = state.get(r);
    if (!s) state.set(r, (s = { entries: [], compacted: false }));
    return s;
  };
  const add = (st, e) => { e.h = hashStr(e.f); st.entries.push(e); };
  const apply = (s) => {
    const st = runState(s.run);
    switch (s.kind) {
      case 'msg': case 'steer':
        if (s.part) add(st, { f: `p:${s.part}`, msg: s.msg || null, kind: 'msg' });
        break;
      case 'tool': {
        if (s.result) add(st, { f: `p:${s.result}`, kind: 'result' });
        let list = acts.get(s.run);
        if (!list) acts.set(s.run, (list = []));
        list.push({ at: s.at, f: [`t:${s.name}:${s.argsHash}`, `r:${s.result || ''}`] });
        break;
      }
      case 'compaction': {
        const folded = new Set(s.folded || []);
        let cut = -1;
        st.entries.forEach((e, i) => { if (e.msg && folded.has(e.msg)) cut = i; });
        if (cut >= 0) st.entries = st.entries.slice(cut + 1);
        const stubs = (s.masked || []).map((id, i) => (folded.has(id) ? null : (s.stubs || [])[i])).filter((h) => h !== null);
        let m = 0;
        for (const e of st.entries) if (e.kind === 'result' && m < stubs.length) { e.f = `p:${stubs[m] || `stub${m}`}`; e.kind = 'stub'; m++; }
        for (const e of st.entries) e.h = hashStr(e.f);
        if (s.summary) { st.entries = st.entries.filter((e) => e.kind !== 'summary'); st.entries.unshift({ f: `p:${s.summary}`, h: hashStr(`p:${s.summary}`), kind: 'summary' }); }
        st.compacted = true;
        break;
      }
      case 'memory':
        if (s.part) add(st, { f: `p:${s.part}`, kind: 'notes' }); // a note written is news in the conversation
        break;
      default:
    }
  };
  const ordered = steps.slice().sort((a, b) => a.seq - b.seq);
  let si = 0;
  for (let i = 0; i < N; i++) {
    const it = items[i];
    runOf[i] = runs.indexOf(it.run);
    if (it.tool) { while (si < ordered.length && ordered[si].seq < it.tool.seq) apply(ordered[si++]); } else {
      while (si < ordered.length && ordered[si].at < it.at) apply(ordered[si++]);
    }
    const st = runState(it.run);
    if (st.compacted) { after[i] = 1; st.compacted = false; }
    emptySig(k, sigCtx, i * k);
    for (let j = Math.max(0, st.entries.length - W); j < st.entries.length; j++) addHash(sigCtx, st.entries[j].h, seeds, i * k);
    // the actions of the run's K items before this one
    const mine = seen.get(it.run) || [];
    const from = mine.length >= K ? mine[mine.length - K] : -Infinity;
    emptySig(k, sigAct, i * k);
    const list = acts.get(it.run) || [];
    for (let j = list.length - 1; j >= 0 && list[j].at >= from; j--) {
      if (list[j].at >= it.at && !it.tool) continue;
      for (const f of list[j].f) addHash(sigAct, hashStr(f), seedsA, i * k);
    }
    if (it.tool) { // the event log: this tool call is the state's newest action
      for (const f of [`t:${it.tool.name}:${it.tool.argsHash}`, `r:${it.tool.result || ''}`]) addHash(sigAct, hashStr(f), seedsA, i * k);
    }
    mine.push(it.at);
    seen.set(it.run, mine);
  }
  return { kind: index.count ? 'calls' : 'tools', N, k, K, W, items, runs, runOf, after, sigCtx, sigAct };
}

/** The similarity of states i and j: the mean of the halves' Jaccard estimates the mode uses (an empty half is like nothing). */
export function simOf(m, i, j, mode = 'both') {
  const k = m.k;
  const c = mode === 'actions' ? 0 : jaccard(m.sigCtx, m.sigCtx, k, i * k, j * k);
  const a = mode === 'context' ? 0 : jaccard(m.sigAct, m.sigAct, k, i * k, j * k);
  return mode === 'both' ? (c + a) / 2 : mode === 'context' ? c : a;
}

/**
 * The recurrence matrix of items [a, b) in B × B cells: each cell the
 * similarity of the middle items of its row's and its column's bins.
 * @returns {{B: number, a: number, b: number, cells: Float32Array}}
 */
export function recurrence(m, mode, a = 0, b = m.N, B = Math.min(b - a, 800)) {
  B = Math.max(1, Math.min(B, b - a));
  const mid = new Int32Array(B);
  for (let i = 0; i < B; i++) mid[i] = a + Math.floor(((i + 0.5) * (b - a)) / B);
  const cells = new Float32Array(B * B);
  for (let i = 0; i < B; i++) {
    cells[i * B + i] = 1;
    for (let j = i + 1; j < B; j++) { const v = simOf(m, mid[i], mid[j], mode); cells[i * B + j] = v; cells[j * B + i] = v; }
  }
  return { B, a, b, cells };
}

/** The states projected on their first `dims` principal components: Float32Array(N × dims), each axis scaled to [-1, 1]. */
export function embed(m, mode = 'both', dims = 3) {
  const halves = mode === 'both' ? [m.sigCtx, m.sigAct] : [mode === 'context' ? m.sigCtx : m.sigAct];
  const d = m.k * halves.length;
  const X = new Float32Array(m.N * d);
  for (let i = 0; i < m.N; i++) halves.forEach((sig, h) => bitsOf(sig, m.k, i * m.k, X, i * d + h * m.k));
  const { proj, vals } = pca(X, m.N, d, dims);
  for (let c = 0; c < dims; c++) {
    let mx = 1e-9;
    for (let i = 0; i < m.N; i++) mx = Math.max(mx, Math.abs(proj[i * dims + c]));
    for (let i = 0; i < m.N; i++) proj[i * dims + c] /= mx;
  }
  return { xyz: proj, dims, vals: Array.from(vals) };
}

/** The states most like state i (other than its neighbours): [{j, sim}], best first. */
export function likest(m, i, mode = 'both', count = 3, skip = 2) {
  const out = [];
  for (let j = 0; j < m.N; j++) if (Math.abs(j - i) > skip) out.push({ j, sim: simOf(m, i, j, mode) });
  return out.sort((x, y) => y.sim - x.sim).slice(0, count);
}

/**
 * What stands out, with no model: stretches of three or more states that
 * repeat the same actions (a loop), compactions, and runs apart (a sub-run).
 * [{kind: 'repeat' | 'compaction' | 'run', a, b, text}] in order.
 */
export function standouts(m) {
  const out = [];
  let i = 1;
  while (i < m.N) {
    if (m.runOf[i] === m.runOf[i - 1] && simOf(m, i - 1, i, 'actions') > 0.98) {
      let j = i;
      while (j + 1 < m.N && m.runOf[j + 1] === m.runOf[j] && simOf(m, j, j + 1, 'actions') > 0.98) j++;
      if (j - i + 2 >= 3) out.push({ kind: 'repeat', a: i - 1, b: j, text: `the same actions ${j - i + 2} times in a row` });
      i = j + 1;
    } else i++;
  }
  for (let x = 0; x < m.N; x++) if (m.after[x]) out.push({ kind: 'compaction', a: x, b: x, text: 'a compaction rewrote the conversation' });
  let x = 0;
  while (x < m.N) {
    let y = x;
    while (y + 1 < m.N && m.runOf[y + 1] === m.runOf[x]) y++;
    if (m.runOf[x] !== 0) out.push({ kind: 'run', a: x, b: y, text: `run ${m.runs[m.runOf[x]]} (another context)` });
    x = y + 1;
  }
  return out.sort((p, q) => p.a - q.a);
}
