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
 */

/** @type {import('./kit.js').TraceExt[]} */
export const EXTENSIONS = [];

/** @returns {Promise<{defs: object[], run: function} | null>} */
export async function detectors() {
  const m = await import('./detect/index.js');
  return { defs: m.DETECTORS, run: m.runDetectors };
}

/** @returns {Promise<{verifyCites: function, partReader: function} | null>} */
export async function citeCheck() {
  const m = await import('./model/cite.js');
  return { verifyCites: m.verifyCites, partReader: m.partReader };
}
