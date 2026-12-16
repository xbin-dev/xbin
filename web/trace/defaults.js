/**
 * trace/defaults.js — what the kit adds to every debugger by default
 * (/vendor/trace/defaults.js, D355; kit revision 2): the one place that
 * names the pieces other modules of the kit build — the 3D views, the
 * built-in detectors and their runner, the citation verifier. Wired at
 * their merge; until then it is empty and the debugger runs without them.
 *
 * Nothing here is imported until the debugger opens, and each piece is
 * behind a function so its module loads only when it is first wanted:
 *
 *   EXTENSIONS        TraceExt[] added before the host's own (checked like
 *                     theirs: checkExt). A view's `load()` is its lazy import.
 *   detectors()       → Promise<{defs: DetectorDef[], run: function(source, defs, emit)} | null>
 *                     the built-in detectors (ids without `x.`) and the
 *                     runner the kit calls with them and every extension's.
 *   verifyCites()     → Promise<function(Analysis, source): Promise<Analysis>> | null>
 *                     checks an analysis's citations again on display.
 */

/** @type {import('./kit.js').TraceExt[]} */
export const EXTENSIONS = [];

/** @returns {Promise<{defs: object[], run: function} | null>} */
export async function detectors() { return null; }

/** @returns {Promise<function | null>} */
export async function verifyCites() { return null; }
