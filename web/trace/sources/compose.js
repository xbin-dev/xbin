/**
 * trace/sources/compose.js — a trajectory from two places
 * (/vendor/trace/sources/compose.js, D355; kit revision 2): the trace
 * routes first, and under them the session's event log — for a tile agent
 * session whose routes answer `unsupported` (a coding agent on its own
 * sign-in: no capture, no connector), or a read they do not serve (`body`
 * of a trajectory known from its log).
 *
 *   const src = composeSource({
 *     trace: HttpSource(`/api/xbin/term/sessions/${id}/trace`, fetch),
 *     log: () => readEventLog(id),         // whatever fromLog takes, resolved
 *     fromLog,                              // the model's reducer: log → TraceSource
 *   });
 *
 * `fromLog(log)` makes a trajectory of the log — a TraceSource whose reads
 * may answer at once or resolve — and is called once, when a read first
 * needs it (again after `invalidate()`, which a host calls when the log
 * grew). The kit does not reduce logs itself: the host hands it the
 * reducer (the model's `fromAcpLog`, /vendor/trace/model/from-acp.js).
 * A read falls to the log when the routes refuse it as `unsupported`, or
 * when they are not there at all (`old`: a backend from before them).
 */
import { READS } from '../model/shapes.js';

const FALL = new Set(['unsupported', 'old']);
const ANALYSIS = new Set(['analyses', 'analyse', 'analysis']);
const codeOf = (e) => e?.body?.code || e?.code || '';

/**
 * @param {{trace: object, log: function(): *, fromLog: function(*): object}} o
 */
export function composeSource({ trace, log, fromLog }) {
  if (!trace || typeof log !== 'function' || typeof fromLog !== 'function') throw new Error('composeSource: {trace, log, fromLog}');
  let derived = null;
  let headFrom = 'trace';
  const fromLogSrc = () => (derived ||= Promise.resolve(log()).then((l) => fromLog(l)));
  const out = {
    caps: trace.caps,
    /** Which served the head: 'trace' or 'log'. */
    get servedBy() { return headFrom; },
    /** The log grew: make the log's trajectory again on the next read that needs it. */
    invalidate() { derived = null; },
  };
  for (const [name] of READS) {
    out[name] = async (req) => {
      // once the routes said the whole trajectory is the log's, only analyses (xbind's own) go to them
      if (headFrom !== 'log' || ANALYSIS.has(name)) {
        try {
          const a = await trace[name](req);
          if (name === 'head') { headFrom = 'trace'; out.caps = a.caps || trace.caps; }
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
  if (typeof trace.watch === 'function') out.watch = (cb) => trace.watch((h) => { derived = null; cb(h); });
  return out;
}
