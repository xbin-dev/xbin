// hack/ui-harness/trace-standin.js — the debugger kit stood in for (D355):
// the passes that drive what OPENS "Diagnose context" (traceTile, traceAgtt,
// traceWs) check what each host hands the kit, not the kit itself (its own
// pass is traceDebug). Every page of the context then gets, in place of
// xbind's modules:
//
//   /vendor/trace/kit.js            createDebugger records what it was given —
//                                   the source (its caps, and what its head
//                                   answered), the host's DbgCtx (its id, me,
//                                   role, which hooks it set), at, view,
//                                   range, the extensions (their ids, and the
//                                   real kit's checkExt problems) — in
//                                   window.__traceStandIn.calls, and draws a
//                                   line saying so ([data-standin]);
//   /vendor/trace/rev.js            TRACE 2 (the revision whose createDebugger
//                                   draws: an instance's debug page asks for it);
//   /vendor/trace/model/from-acp.js fromAcpLog(events, meta) records how many
//                                   events of which session it was given and
//                                   answers a source of one call.
//
// The real modules stay reachable with ?real (the stand-in's checkExt).
const KIT = `
const rec = (globalThis.__traceStandIn ||= { calls: [] });
export const NOT_BUILT = 'stand-in';
export const HOSTS = Object.freeze(['xbind', 'agtt', 'ws']);
export const MENU_WHERE = Object.freeze(['call', 'part', 'step', 'run', 'session', 'analysis']);
export { checkExt } from '/vendor/trace/kit.js?real';
import { checkExt as realCheck } from '/vendor/trace/kit.js?real';
export function createDebugger(opts) {
  const h = opts.host || {}, s = opts.source || {};
  const one = {
    t: performance.now(),
    host: { id: h.id, me: h.me, role: h.role, truth: h.truth || '', fns: Object.keys(h).filter((k) => typeof h[k] === 'function').sort() },
    source: { caps: s.caps || null, reads: Object.keys(s).filter((k) => typeof s[k] === 'function').sort() },
    at: opts.at || '', view: opts.view || '', range: opts.range || null,
    extensions: (opts.extensions || []).map((x) => ({ id: x.id, views: (x.views || []).map((v) => v.id), detectors: (x.detectors || []).map((d) => d.id),
      kinds: (x.kinds || []).map((k) => k.kind), menus: (x.menus || []).map((m) => m.id), problems: realCheck(x) })),
    head: null, headError: '',
    doc: location.pathname + location.hash,
  };
  rec.calls.push(one);
  Promise.resolve().then(() => s.head()).then((x) => { one.head = x; paint(); }, (e) => { one.headError = (e && (e.body && e.body.code)) || String(e && e.message || e); paint(); });
  const box = document.createElement('div');
  box.dataset.standin = '';
  box.style.cssText = 'padding: 16px; font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); color: var(--bx-text); white-space: pre-wrap';
  const paint = () => { box.textContent = 'stand-in debugger (hack/ui-harness/trace-standin.js)\\n' + JSON.stringify({ host: one.host, source: one.source, at: one.at, view: one.view, head: one.head, headError: one.headError, extensions: one.extensions }, null, 2); };
  paint();
  opts.el.replaceChildren(box);
  return { select(ref) { one.selected = ref; }, show(v) { one.shown = v; }, destroy() { one.destroyed = true; box.remove(); } };
}
`;

const FROM_ACP = `
const rec = (globalThis.__traceStandIn ||= { calls: [] });
export function fromAcpLog(events, meta) {
  rec.log = { events: events.length, seqs: events.slice(0, 3).map((e) => e.seq), meta };
  const head = { v: 1, id: meta.id, kind: meta.kind, title: 'from the event log', source: 'acp', truth: 'acp', events: events.length,
    caps: { exact: false, body: false, search: false, findings: false, analyse: false, watch: false } };
  return { caps: head.caps, head: () => head, calls: () => ({ from: 1, count: 0, total: 0, next: null, fields: [], cols: {}, dict: {} }) };
}
`;

const REV = 'export const TRACE = 2;\n';

/** standIn(ctx): every page of ctx gets the stand-ins (a context route: frames and windows too). */
async function standIn(ctx) {
  const js = (body) => ({ status: 200, contentType: 'text/javascript; charset=utf-8', headers: { 'cache-control': 'no-store' }, body });
  await ctx.route(/\/vendor\/trace\/kit\.js$/, (r) => r.fulfill(js(KIT)));
  await ctx.route(/\/vendor\/trace\/rev\.js$/, (r) => r.fulfill(js(REV)));
  await ctx.route(/\/vendor\/trace\/model\/from-acp\.js$/, (r) => r.fulfill(js(FROM_ACP)));
}

/** calls(frameOrPage): what the stand-in was given there */
const calls = (where) => where.evaluate(() => JSON.parse(JSON.stringify(globalThis.__traceStandIn || { calls: [] })));

module.exports = { standIn, calls };
