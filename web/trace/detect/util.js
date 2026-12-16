/**
 * trace/detect/util.js — small helpers the detectors share
 * (/vendor/trace/detect/util.js): how a duration and a count are said,
 * where a step falls among the calls, tool calls by run.
 */

/** "14 minutes", "75 s", "2 h 5 min". */
export function dur(ms) {
  const s = Math.round(ms / 1000);
  if (s < 120) return `${s} s`;
  const m = Math.round(s / 60);
  if (m < 120) return `${m} minutes`;
  return `${Math.floor(m / 60)} h ${m % 60} min`;
}

/** "1 call", "3 calls". */
export const count = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** The model call a step is about: its own `call` when it names one, else where it falls in time (0: not known). */
export function callOf(m, s) {
  if (s.call > 0) return s.call;
  return m.calls ? m.callAt(s.at) : 0;
}

/** [n, n] for a known call, else null (a finding over an event log names no call). */
export const span = (a, b = a) => (a > 0 && b > 0 ? [a, b] : null);

/** The tool calls of each run, in seq order. */
export function toolsByRun(m) {
  const by = new Map();
  for (const s of m.tools) {
    let l = by.get(s.run);
    if (!l) by.set(s.run, (l = []));
    l.push(s);
  }
  return by;
}

/**
 * Where each tool call of a run stands, for "within N calls": the model
 * call that asked for it when every call of the run names one (our engine,
 * the connector), else its place among the run's tool calls (an event log
 * knows no model calls: "within 6 calls" becomes "within 6 tool calls").
 * @returns {{pos: number[], byCall: boolean}}
 */
export function positions(list) {
  const byCall = list.length > 0 && list.every((s) => s.call > 0);
  return { pos: list.map((s, i) => (byCall ? s.call : i + 1)), byCall };
}

/** Group items by a key, keeping first-seen order. */
export function groupBy(items, key) {
  const m = new Map();
  for (const x of items) {
    const k = key(x);
    if (k == null) continue;
    let l = m.get(k);
    if (!l) m.set(k, (l = []));
    l.push(x);
  }
  return m;
}
