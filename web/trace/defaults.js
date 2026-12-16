/**
 * trace/defaults.js — what the kit adds to every debugger by default
 * (/vendor/trace/defaults.js, D355; kit revision 2): the one place that
 * names the pieces other modules of the kit build — the built-in
 * detectors and their runner, the citation check, and (wired at their
 * merge) the 3D views.
 *
 * Nothing here is imported until the debugger opens, and each piece is
 * behind a function so its module loads only when it is first wanted:
 *
 *   EXTENSIONS        TraceExt[] added before the host's own (checked like
 *                     theirs: checkExt). A view's `load()` is its lazy import.
 *   detectors()       → Promise<{defs, run} | null>: the built-in detectors
 *                     (/vendor/trace/detect/index.js DETECTORS) and the runner
 *                     the kit calls with them and every extension's
 *                     (runDetectors(source, defs, emit, opts) → {findings,
 *                     skipped, errors, …}). The kit runs the built-in ones
 *                     only for a source that runs none itself.
 *   citeCheck()       → Promise<{verifyCites, partReader} | null>: an
 *                     analysis's citations checked again on display
 *                     (/vendor/trace/model/cite.js, D356).
 *   compactionInference() → Promise<inferCompaction | null>: a connector's
 *                     capture holds no compaction of the harness's own — the
 *                     kit reads them from successive requests where the
 *                     prompt shrank (/vendor/trace/model/infer.js) and draws
 *                     them as folds marked inferred.
 *   views3d()         → Promise<ViewDef[]>: the 3D views
 *                     (/vendor/trace/views3d/index.js VIEWS3D) — [] on an
 *                     xbind that has none (the import fails: tolerated).
 */

/** @type {import('./kit.js').TraceExt[]} */
export const EXTENSIONS = [];

/** @returns {Promise<{defs: object[], run: function} | null>} */
export async function detectors() {
  const m = await import('./detect/index.js');
  return { defs: m.DETECTORS, run: m.runDetectors };
}

/** @returns {Promise<function | null>} model/infer.js's inferCompaction */
export async function compactionInference() {
  const m = await import('./model/infer.js');
  return m.inferCompaction;
}

/** @returns {Promise<object[]>} the 3D views' ViewDefs, or none */
export async function views3d() {
  try {
    const m = await import('./views3d/index.js');
    return Array.isArray(m.VIEWS3D) ? m.VIEWS3D : [];
  } catch { return []; }
}

/** @returns {Promise<{verifyCites: function, partReader: function} | null>} */
export async function citeCheck() {
  const m = await import('./model/cite.js');
  return { verifyCites: m.verifyCites, partReader: m.partReader };
}
