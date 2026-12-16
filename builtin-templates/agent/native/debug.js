// native/debug.js — "Diagnose context" in the app (D355): this agent's own
// debug page (debug/: the same page the web opens as a window) shown full
// screen in a canvas — the one web view a native screen has, a page of this
// tile with its own identity — over the conversation it is about. The
// debugger is a desktop-sized tool; on an iPad it is usable as it is, on a
// phone it is what there is until the app's own compact sheet (iOS, D355).
//
//   traceTpl(s)          the screen of a stack entry {kind: 'trace', run, title, at?, view?}
//   openTrace(run, ...)  push it
//   nativeTraceReady()   the app can show it: a canvas that fills (vocabulary rev 2) and an xbind that
//                        serves the debugger kit debug/ is written for (asked once; a paint follows)
import { html, native } from '/vendor/xb-native.js';
import { ctx, push } from './ui.js';
import { NEEDS_TRACE, DEBUG_WORDS, traceRevision, windowTitle } from '../model/debug-menu.js';
import { traceHash } from '../model/router.js';

let rev = null;
const can = (name, n) => { try { return !!native.supports?.(name, n); } catch { return false; } };

/** nativeTraceReady(): the entries show (false until it is known) */
export function nativeTraceReady() {
  if (rev == null) { rev = 0; traceRevision().then((n) => { rev = n; if (n >= NEEDS_TRACE) ctx.paint(); }); return false; }
  return rev >= NEEDS_TRACE && can('canvas', 2);
}

/** openTrace(run, title, extra): the debugger's screen on a conversation */
export function openTrace(run, title = '', extra = {}) {
  push({ kind: 'trace', run, title, ...extra });
  ctx.paint();
}

/** traceTpl(s): the screen — the instance's debug page, its address the conversation's (model/router.js) */
export function traceTpl(s) {
  const src = `./#debug&${traceHash({ run: s.run, at: s.at || null, view: s.view || null })}`; // the tile's own page, in debug mode (debug/boot.js)
  return html`<screen title=${DEBUG_WORDS.window} subtitle=${s.title || `run ${s.run}`}>
    <canvas src=${src} fill/>
  </screen>`;
}

export const traceScreens = { trace: traceTpl };
void windowTitle;
