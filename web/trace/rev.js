/**
 * trace/rev.js — the revision of the debugger kit this xbind serves
 * ("Diagnose context", D355): the modules under /vendor/trace/.
 *
 * TRACE goes up by one whenever the kit gains something a page can import —
 * a module, an export, a shape, an extension point, a behaviour a caller has
 * to be written for. It never goes down and nothing is ever taken away
 * (docs/compat.md rule 3), so "TRACE is at least N" means "everything a page
 * written for revision N imports is here".
 *
 * A page that ships apart from xbind — an agent template instance's own
 * debugger (its debug/ page) — imports this module first, guarded, and
 * compares TRACE with the revision it was written for (its NEEDS.trace)
 * before it loads anything else from the kit: on an xbind from before the
 * kit this URL is a 404, and the page says which xbind it needs instead of
 * failing on a missing export. The protocol's own version is separate:
 * Head.v (model/shapes.js PROTOCOL), what a source serves.
 *
 *   1  the contract: /vendor/trace/model/shapes.js (the table of every
 *      shape of docs/protocol/trace.md, the enumerations, the call index's
 *      columns, the bounds), model/schema.js (their typedefs), validate.js
 *      (validate, parseType, fieldsOf, checkTable), sha256.js (Sha256,
 *      sha256Hex, utf8, utf8Len), synth.js (synth: a synthetic source that
 *      serves the whole read interface; SCENARIOS, SYNTH_DEFAULTS,
 *      TraceError — its synth-*.js modules are its own, not the kit's);
 *      /vendor/trace/kit.js: the extension points' typedefs (TraceSource,
 *      TraceExt, ViewDef, DetectorDef, KindDef, ProvDef, MenuDef, DbgCtx),
 *      HOSTS, MENU_WHERE, checkExt, and createDebugger — which throws
 *      (NOT_BUILT) until the kit's views are built
 *   2  the debugger: createDebugger mounts `<bx-trace>` (app.js; mount.js
 *      paints its grey layout first and loads the app), VIEW_IDS; the
 *      sources — sources/http.js (HttpSource, TraceFail, queryOf),
 *      sources/synth.js (SynthSource), sources/compose.js (composeSource),
 *      sources/cache.js (cachedSource, PartStore), sources/watch.js
 *      (pollWatch), sources/index.js (all of them); the model layer's
 *      model/index.js (CallIndex, StepIndex, GROUPS, FLAG, groupOf,
 *      INDEX_FIELDS), model/lod.js (XScale, representatives, clusterTools,
 *      callTicks, timeTicks), model/diff.js (diffCalls, commonPrefix,
 *      compactionsBetween, partEntries), model/attribution.js (attribute,
 *      groupColumns), model/search.js (callMask, filterCalls, findText);
 *      link.js (encodeState, decodeState, refOfState: the deep-link state),
 *      words.js, nav.js, store.js (Dbg), defaults.js (the default
 *      extensions, detectors and citation check, wired at the merge);
 *      the views (views/: graph, inspector, prompts, findings, analyses);
 *      ViewApi's rev. 2 members, DbgCtx.onState and .poll,
 *      DebuggerOpts.state, Debugger.refresh, .el, .ready
 */
export const TRACE = 2;
