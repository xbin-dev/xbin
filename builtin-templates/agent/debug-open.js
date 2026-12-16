// debug-open.js — what opens this agent's context debugger from its page
// ("Diagnose context", D355): the debugger is the instance's own page in
// debug mode (index.html at #debug&trace=<run>&…: debug/boot.js), opened as
// a window of its own (xbin.window {src: this tile, hash}) — the tile's own
// document with the tile's own identity, never code in xbin's chrome. Nothing of the
// debugger loads here: only xbind's tiny /vendor/trace/rev.js, once, to
// know whether this xbind serves the kit debug/ needs (NEEDS_TRACE), and
// debug/ext.js (data) to know the page is there; until both are, no entry
// shows.
//
//   traceReady()              the debugger can open here (false until known, and on an older xbind)
//   onTraceReady(paint)       paint again once that is known
//   openDebug({run, ...})     the window, on that conversation (call, part, range, at, view: where to start)
//   debugKey(e, run, title)   Ctrl/⌘+Shift+D: the conversation on screen
//   debugMenu(e, run, title)  a right-click's menu of one item (the top bar's title, a project's row): Diagnose context
//   followTrace(address, sel) a deep link #trace=<run>&… shows that conversation and opens the window there
//
// Where the entries are, and their words, are model/debug-menu.js's.
import { NEEDS_TRACE, ENTRIES, DEBUG_WORDS, isDebugKey, windowTitle, traceRevision as askTrace } from './model/debug-menu.js';
import { parse, traceHash } from './model/router.js';

export { ENTRIES, DEBUG_WORDS };

let rev = null; // the debugger kit's revision this xbind serves (0: none), once known
let here = false; // this instance has its debugger's code, debug/ (a builder may have taken it out: then no entry leads to a 404)
let asked = null;
const waiting = new Set();

/** traceRevision(): TRACE of /vendor/trace/rev.js, 0 when this xbind has no debugger kit (a 404) — asked once a page */
export function traceRevision(load) {
  return (asked ||= Promise.all([askTrace(load), import('./debug/ext.js').then(() => true, () => false)])
    .then(([n, has]) => { rev = n; here = has; for (const p of waiting) p(); waiting.clear(); return n; }));
}

/** traceReady(): the debugger can open here — this xbind serves the kit debug/ is written for, this instance has debug/, and xbin.window */
export const traceReady = () => rev != null && rev >= NEEDS_TRACE && here && typeof globalThis.xbin?.window === 'function';

/** onTraceReady(paint): paint once it is known whether the debugger can open */
export function onTraceReady(paint) {
  if (rev != null) return;
  waiting.add(paint);
  traceRevision();
}

let win = null; // the debugger's window: one at a time, a new one takes its place

/** openDebug(t): the debugger's window on conversation t.run (t: {run, call, part, range, at, view, title}) */
export function openDebug(t) {
  if (!t || !t.run || typeof globalThis.xbin?.window !== 'function') return null;
  try { win?.close(); } catch { /* gone already */ }
  // as large as the workspace's window lets it be (the shell clamps it to the viewport less a margin)
  // the tile's own page in debug mode (debug/boot.js): its own document, its own identity
  win = globalThis.xbin.window({ src: globalThis.xbin.self, hash: `debug&${traceHash(t)}`, title: windowTitle(t.title || ''), width: 100000, height: 100000 });
  return win;
}

/** debugKey(e, run, title): Ctrl/⌘+Shift+D opens the debugger on run (the conversation on screen) */
export function debugKey(e, run, title = '') {
  if (!ENTRIES.shortcut || !isDebugKey(e) || !run || !traceReady()) return false;
  e.preventDefault();
  openDebug({ run, title });
  return true;
}

// ---- a one-item menu at the pointer (the top bar's title) ------------------------------------

let menuEl = null;
const closeMenu = () => { menuEl?.remove(); menuEl = null; };

/**
 * debugMenu(e, run, title, place): a right-click's menu — Diagnose context —
 * in the row menu's look (index.html .rowmenu). run: the conversation, or a
 * function that finds it when the item is chosen (a project's coordinator:
 * null when it has none yet, which the item then says).
 */
export function debugMenu(e, run, title = '', place = 'title') {
  if (!ENTRIES[place] || !run || !traceReady()) return; // the browser's own menu, as before
  e.preventDefault();
  closeMenu();
  const doc = document;
  const back = doc.createElement('div');
  back.className = 'mback';
  back.addEventListener('click', closeMenu);
  back.addEventListener('contextmenu', (ev) => { ev.preventDefault(); closeMenu(); });
  const m = doc.createElement('div');
  m.className = 'rowmenu';
  m.setAttribute('role', 'menu');
  m.style.left = `${Math.min(e.clientX, innerWidth - 180)}px`;
  m.style.top = `${Math.min(e.clientY, innerHeight - 60)}px`;
  const it = doc.createElement('div');
  it.className = 'mi';
  it.setAttribute('role', 'menuitem');
  it.tabIndex = 0;
  it.dataset.action = 'diagnose';
  it.title = DEBUG_WORDS.itemTitle;
  it.textContent = DEBUG_WORDS.item;
  const go = async () => {
    const id = typeof run === 'function' ? await run() : run;
    if (!id) { it.textContent = DEBUG_WORDS.none; it.setAttribute('aria-disabled', 'true'); return; }
    closeMenu();
    openDebug({ run: id, title });
  };
  it.addEventListener('click', go);
  it.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); go(); } if (ev.key === 'Escape') closeMenu(); });
  m.append(it);
  menuEl = doc.createElement('div');
  menuEl.dataset.debugMenu = '';
  menuEl.append(back, m);
  doc.body.append(menuEl);
  it.focus();
}

/** followTrace(address, select): a link to a conversation's debugger (#trace=<run>&…) shows the conversation (select(run)) and opens the window there; true when it named one */
export function followTrace(address, select) {
  const t = parse(address).trace;
  if (!t) return false;
  if (select) select(t.run);
  const go = () => { if (traceReady()) openDebug(t); };
  if (rev == null) traceRevision().then(go); else go();
  return true;
}
