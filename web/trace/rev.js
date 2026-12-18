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
 *      extensions, the detectors, the citation check, the compaction
 *      inference, the 3D views where this xbind has them);
 *      the views (views/: graph, inspector, prompts, findings, analyses);
 *      ViewApi's rev. 2 members, DbgCtx.onState and .poll,
 *      DebuggerOpts.state and .range, Debugger.refresh, .el, .ready;
 *      sources/compose.js mergeSteps, LOG_SEQ (a capture's steps and its
 *      event log's beside each other); DetectorDef.wants, .cols and an async
 *      run, FindingDraft.key. With them, the pure analysis modules:
 *      detect/index.js (DETECTORS, runDetectors, findingOf, T, TrajModel),
 *      detect/thresholds.js (T, CUT_MARKERS, READ_ON, STUB_READ_TOOLS),
 *      detect/traj.js (TrajModel), model/cite.js (verifyCites, partReader,
 *      checkCite, findQuote, normWs, repairText, WHY, WS), model/from-acp.js
 *      (fromAcpLog), model/acp-fold.js (AcpFold, ACP_COMPACT_DROP),
 *      model/infer.js (inferCompaction, align); and what opens the
 *      debugger: open.js (openTrace, openTraceOn, parseLink, linkHash,
 *      linkFor, atOf, isTraceKey, shortcutWord, WORDS) and hosts/xbind.js
 *      (mount, sessionSource, httpSource, loadKit, refusal, …: xbind's own
 *      chrome)
 *   3  analyses made real (D356): TraceSource.stopAnalysis (optional; HttpSource,
 *      cachedSource, composeSource and hosts/xbind.js httpSource carry it);
 *      the Analyses view reads AnalysesPage.offer (the models an analysis may
 *      use, its budgets), hands the browser's findings as AnalyseReq.findings,
 *      shows AnalysisSummary.progress and .used while one runs, stops one
 *   4  the prompt cache, call by call (D366), read in the order a provider
 *      reads a request — model/order.js (promptOrder, promptCum,
 *      promptChange, regionOf, REGIONS, ORDER_RULES; attribute()'s mask,
 *      order, pos, cachedCount) — and bounded by its count: model/cache.js (CacheLedger,
 *      cacheVerdict, ledgerOf, firstChange — detect/cache-collapse.js still
 *      re-exports it — cumTokens, entryAt, CACHE_KINDS, CACHE_PURPOSES), the
 *      detector detect/cache-miss.js (cacheMiss, in DETECTORS as
 *      `cache-miss`), its numbers in detect/thresholds.js (cacheSlack,
 *      missShare, breakShare, cacheOffShare, cacheOffCalls, cacheReads),
 *      words.js CACHE_WORDS and cacheCause, the ViewApi event 'cache'; the
 *      graph draws the cache over every column and its token axis has a
 *      scale of its own (views/graph-main.js, split from graph-draw.js);
 *      the Analyses view shows the element a Why is about; the detector
 *      detect/cache-break-repeat.js (cacheBreakRepeat, `cache-break-repeat`:
 *      a part that keeps breaking the cache, D373; T.breakRepeat,
 *      breakRepeatWarn, breakRepeatBad; detect/cache-miss.js ledgerFor) and
 *      synth's opt-in EXTRA_SCENARIOS (cacheChurn)
 */
export const TRACE = 4;
