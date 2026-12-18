/**
 * trace/detect/index.js — the deterministic detectors and their runner
 * ("Diagnose context", D354; the study's §2.3(e)): /vendor/trace/detect/.
 *
 *   import { DETECTORS, runDetectors } from '/vendor/trace/detect/index.js';
 *   const { findings, skipped } = await runDetectors(source, DETECTORS, (f) => panel.add(f), { progress });
 *
 * Each detector is a DetectorDef (kit.js): pure, judging by the numbers of
 * thresholds.js, reading only what its `needs` names, and emitting
 * FindingDrafts that link the exact nodes — a title a person understands
 * and a `data` payload a view can draw. The runner makes each a Finding
 * (its id stable across revs, its severity, its refs checked), so an
 * instance's own detectors (`x.<name>`) run beside the kit's the same way.
 *
 * Truth: a detector that cannot know says nothing. Its `needs` names the
 * reads it requires; on a source that cannot serve one (an event-log-only
 * trajectory has no calls) the runner skips it and says why
 * (`skipped`), and a detector that runs on less truth than it would like
 * (an inferred compaction) says so in its finding (`possible`). Beside
 * `needs` a def of this kit may name `wants` (reads it uses when the
 * source has them: the call index, for a detector that also judges by the
 * timeline alone) and `cols` (the call index's columns beyond the default
 * ones); an instance's own detector may too.
 *
 * The runner pages through the trajectory (5,000 calls a page, the
 * timeline 2,000 steps a page), never holds a part a detector did not ask
 * for, yields between pages and detectors (opts.yield, or a macrotask) so
 * a page stays responsive, and reports its progress. A detector that
 * throws is reported in `errors`; the others run on.
 *
 * Pure ES module: no DOM, no clock, no crypto.subtle — it runs in a page,
 * in a worker, in the app's WebKit runtime and in node alike.
 */
import { TrajModel } from './traj.js';
import { T } from './thresholds.js';
import { toolLoop } from './tool-loop.js';
import { resultCut } from './result-cut.js';
import { compactionLost } from './compaction-lost.js';
import { contradicted } from './contradicted.js';
import { retryStorm } from './retry-storm.js';
import { growthNoProgress } from './growth-no-progress.js';
import { stepCap } from './step-cap.js';
import { waited } from './waited.js';
import { tightCompaction } from './tight-compaction.js';
import { windowUnknown } from './window-unknown.js';
import { cacheCollapse } from './cache-collapse.js';
import { cacheMiss } from './cache-miss.js';
import { cacheBreakRepeat } from './cache-break-repeat.js';
import { bigPart } from './big-part.js';
import { stubReread } from './stub-reread.js';
import { toolErrorRepeat } from './tool-error-repeat.js';
import { switches } from './switch.js';
import { subRun } from './sub-run.js';

export { T, TrajModel };

/**
 * The kit's detectors, in the study's order (shapes.js DETECTORS holds
 * their ids and what each finds, for the protocol page).
 * @type {ReadonlyArray<import('../kit.js').DetectorDef>}
 */
export const DETECTORS = Object.freeze([toolLoop, resultCut, compactionLost, contradicted, retryStorm, growthNoProgress, stepCap,
  waited, tightCompaction, windowUnknown, cacheCollapse, cacheMiss, cacheBreakRepeat, bigPart, stubReread, toolErrorRepeat, switches, subRun]);

/**
 * @typedef {object} RunOpts
 * @property {function(): Promise<void>} [yield]       let the page breathe (default: a macrotask)
 * @property {function({phase: string, done: number, total: number, detector?: string}): void} [progress]
 * @property {object} [thresholds]                      T, or a copy with other numbers
 * @property {TrajModel} [model]                        one already read (a rerun after a detector was added)
 */

/**
 * @typedef {object} RunResult
 * @property {number} rev                               the Head.rev the findings are of
 * @property {object[]} findings                        Findings, in the order of the calls they are about
 * @property {{id: string, why: string}[]} skipped      detectors that could not know, and why
 * @property {{id: string, error: string}[]} errors     detectors that failed
 * @property {TrajModel} model                          what was read (pass it back as opts.model)
 */

const macrotask = () => new Promise((resolve) => setTimeout(resolve, 0));

/**
 * Run detectors over a trajectory.
 * @param {object} source  a TraceSource (synth, an HTTP source, fromAcpLog's) — or a TrajModel
 * @param {ReadonlyArray<object>} [defs]  DETECTORS, an instance's own beside them
 * @param {function(object): void} [emit]  each Finding as it is made
 * @param {RunOpts} [opts]
 * @returns {Promise<RunResult>}
 */
export async function runDetectors(source, defs = DETECTORS, emit = () => {}, opts = {}) {
  const tick = opts.yield || macrotask;
  const progress = opts.progress || (() => {});
  const t = opts.thresholds || T;
  let model = opts.model || (source instanceof TrajModel ? source : null);
  if (!model) model = new TrajModel(source, await source.head(), { tick, progress });
  const needs = [...new Set(defs.flatMap((d) => [...(d.needs || []), ...(d.wants || [])]))];
  const cols = [...new Set(defs.flatMap((d) => d.cols || []))];
  await model.load(needs, cols);
  const findings = [], skipped = [], errors = [];
  const ids = new Set();
  let done = 0;
  for (const def of defs) {
    const why = model.lacks(def.needs || []);
    if (why) skipped.push({ id: def.id, why });
    else {
      try {
        await def.run(model, (draft) => {
          const f = findingOf(def, draft, ids);
          findings.push(f);
          emit(f);
        }, t);
      } catch (e) {
        errors.push({ id: def.id, error: String(e?.message || e) });
      }
    }
    progress({ phase: 'detect', done: ++done, total: defs.length, detector: def.id });
    await tick();
  }
  const order = new Map(defs.map((d, i) => [d.id, i]));
  findings.sort((a, b) => (a.calls?.[0] ?? Infinity) - (b.calls?.[0] ?? Infinity) || order.get(a.detector) - order.get(b.detector));
  return { rev: model.head.rev, findings, skipped, errors, model };
}

const REF = /^(call|part|msg|tool|cmp|run|session|step|analysis|finding):\S+$/;

/**
 * A detector's draft as a Finding: its id (the detector and the draft's
 * `key`, else its first ref: the same finding keeps its id at a later
 * rev), its severity, refs that are refs, calls as [from, to] or null.
 * @param {object} def
 * @param {object} d  a FindingDraft (plus an optional `key`)
 * @param {Set<string>} ids  the ids made so far (a second finding of one key gets -2, -3, …)
 */
export function findingOf(def, d, ids = new Set()) {
  const refs = [...new Set((d.refs || []).filter((r) => typeof r === 'string' && REF.test(r)))];
  const base = `f-${def.id}-${String(d.key ?? refs[0] ?? d.calls?.[0] ?? 'all').replace(/[^\w.:-]+/g, '_').slice(0, 120)}`;
  let id = base;
  for (let i = 2; ids.has(id); i++) id = `${base}-${i}`;
  ids.add(id);
  const calls = Array.isArray(d.calls) && d.calls.length === 2 && d.calls.every((n) => Number.isSafeInteger(n) && n > 0)
    ? [Math.min(d.calls[0], d.calls[1]), Math.max(d.calls[0], d.calls[1])] : null;
  return {
    id, detector: def.id, severity: d.severity || def.severity, title: d.title || def.title, text: d.text || '',
    refs, calls, possible: !!d.possible, data: d.data && typeof d.data === 'object' && !Array.isArray(d.data) ? d.data : {},
  };
}
