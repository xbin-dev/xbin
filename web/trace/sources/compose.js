/**
 * trace/sources/compose.js — a trajectory from two places
 * (/vendor/trace/sources/compose.js, D355; kit revision 2): the trace
 * routes first, and the session's event log beside or under them.
 *
 *   const src = composeSource({
 *     trace: HttpSource(`/api/xbin/term/sessions/${id}/trace`, fetch),
 *     log: () => readEventLog(id),         // whatever fromLog takes, resolved
 *     fromLog,                              // the model's reducer: log → TraceSource
 *     merge: 'auto',                        // the log's steps beside a capture's (below)
 *   });
 *
 * `fromLog(log)` makes a trajectory of the log — a TraceSource whose reads
 * may answer at once or resolve — and is called once, when a read first
 * needs it (again after `invalidate()`, which a host calls when the log
 * grew, and when `watch` says the routes moved). The kit does not reduce
 * logs itself: the host hands it the reducer (the model's `fromAcpLog`,
 * /vendor/trace/model/from-acp.js).
 *
 * Under: a read falls to the log when the routes refuse it as
 * `unsupported`, or when they are not there at all (`old`: a backend from
 * before them); once `head` came from the log, every read but the
 * analyses (xbind's own) does.
 *
 * Beside (`merge`: true, or 'auto' — when the routes' head says its source
 * is the LLM connector's capture): a capture's steps are what reached the
 * model (the person's messages, answers, tool calls with their results,
 * errors, spawns); the approvals, questions, plans, steers, mode changes
 * and turn ends are the event log's. `steps` then serves both: the
 * capture's as they are, and the log's of the kinds the capture has not
 * (a tool call the capture holds — matched by its id — stays the
 * capture's, and takes the log's approval), numbered 1,000,000 + their
 * own seq so a ref stays one step's. Its pages are then by position:
 * `from` and `next` count steps of the merged list, 1 first.
 */
import { READS, LIMITS } from '../model/shapes.js';

const FALL = new Set(['unsupported', 'old']);
const ANALYSIS = new Set(['analyses', 'analyse', 'analysis']);
const CAPTURED = new Set(['msg', 'tool', 'error', 'spawn', 'compaction']); // what a capture's steps already tell
export const LOG_SEQ = 1000000;
const codeOf = (e) => e?.body?.code || e?.code || '';

async function allSteps(src) {
  const out = [];
  let from = 1;
  for (let guard = 0; from !== null && from !== undefined && guard < 10000; guard++) {
    const p = await src.steps({ from, limit: LIMITS.steps });
    out.push(...(p.items || []));
    if (p.next === from) break;
    from = p.next;
  }
  return out;
}

/**
 * The capture's steps and the event log's, beside each other (see the head of this file).
 * @param {object[]} cap  the capture's steps
 * @param {object[]} log  the event log's
 */
export function mergeSteps(cap, log) {
  const tools = new Set(cap.filter((s) => s.kind === 'tool').map((s) => s.id));
  const extra = log
    .filter((s) => (s.kind === 'tool' ? !tools.has(s.id) : !CAPTURED.has(s.kind)))
    .map((s) => ({ ...s, seq: LOG_SEQ + s.seq, truth: s.truth || 'acp', ...(s.kind === 'tool' && s.approval ? { approval: LOG_SEQ + s.approval } : {}) }));
  const approvals = new Map(extra.filter((s) => s.kind === 'approval' && s.tool).map((s) => [s.tool, s.seq]));
  const mine = cap.map((s) => (s.kind === 'tool' && approvals.has(s.id) ? { ...s, approval: approvals.get(s.id) } : s));
  return [...mine, ...extra].sort((a, b) => a.at - b.at || a.seq - b.seq);
}

/**
 * @param {{trace: object, log: function(): *, fromLog: function(*): object, merge?: (boolean|'auto')}} o
 */
export function composeSource({ trace, log, fromLog, merge = 'auto' }) {
  if (!trace || typeof log !== 'function' || typeof fromLog !== 'function') throw new Error('composeSource: {trace, log, fromLog}');
  let derived = null;
  let headFrom = 'trace';
  let traceHead = null;
  let merged = null; // Promise of the merged steps
  const fromLogSrc = () => (derived ||= Promise.resolve(log()).then((l) => fromLog(l)));
  const merging = () => headFrom === 'trace' && (merge === true || (merge === 'auto' && traceHead?.source === 'connector'));
  const out = {
    caps: trace.caps,
    /** Which served the head: 'trace' or 'log'. */
    get servedBy() { return headFrom; },
    /** Whether `steps` lays the log's beside the capture's. */
    get merged() { return merging(); },
    /** The log grew: make the log's trajectory again on the next read that needs it. */
    invalidate() { derived = null; merged = null; },
  };
  for (const [name] of READS) {
    out[name] = async (req) => {
      if (name === 'steps' && merging()) return mergedPage(req || {});
      // once the routes said the whole trajectory is the log's, only analyses (xbind's own) go to them
      if (headFrom !== 'log' || ANALYSIS.has(name)) {
        try {
          const a = await trace[name](req);
          if (name === 'head') { headFrom = 'trace'; traceHead = a; out.caps = a.caps || trace.caps; }
          return a;
        } catch (e) {
          if (!FALL.has(codeOf(e))) throw e;
        }
      }
      const d = await fromLogSrc();
      if (typeof d[name] !== 'function') {
        const err = new Error(`${name}: not served for a trajectory read from its event log`);
        err.body = { error: err.message, code: 'unsupported' };
        throw err;
      }
      const a = await d[name](req);
      if (name === 'head') { headFrom = 'log'; out.caps = a.caps || d.caps || out.caps; }
      return a;
    };
  }
  async function mergedPage(req) {
    merged ||= (async () => {
      const cap = await allSteps(trace);
      let lg = [];
      try { lg = await allSteps(await fromLogSrc()); } catch { /* the capture alone */ }
      return mergeSteps(cap, lg);
    })();
    let list = await merged;
    if (req.kinds) { const k = new Set(req.kinds); list = list.filter((s) => k.has(s.kind)); }
    const from = Math.max(1, req.from ?? 1);
    const limit = Math.min(req.limit ?? 1000, LIMITS.steps);
    const items = list.slice(from - 1, from - 1 + limit);
    const end = from - 1 + items.length;
    return { from, next: end < list.length ? end + 1 : null, total: list.length, items };
  }
  if (typeof trace.stopAnalysis === 'function') out.stopAnalysis = (req) => trace.stopAnalysis(req); // rev. 3: the routes' own
  if (typeof trace.watch === 'function') out.watch = (cb) => trace.watch((h) => { derived = null; merged = null; cb(h); });
  return out;
}
