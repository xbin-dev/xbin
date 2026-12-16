// model/debug-menu.js — "Diagnose context" in this agent (D355): where its
// entries are, what they say and what they open. The debugger itself is the
// instance's own page in debug mode (#debug&trace=<run>: debug/boot.js,
// its source and your extensions in debug/ — API.md §Diagnose context says
// how to change it), in a window of its own; the kit it draws with is
// xbind's (/vendor/trace/…).
//
// This file is yours to change, like the rest of the instance: drop an
// entry by setting its place false in ENTRIES, reword it in DEBUG_WORDS.
// The web page (debug-open.js and the places below) and the native view
// (native/debug.js, native/convs.js) read it; it is pure — no DOM, no lit,
// and no network but traceRevision's when asked.
//
// Where the entries are (each opens the debugger on that conversation):
//   row       a conversation's row menu (right-click, its ⋯; the app's
//             context menu and swipe actions: rowMenu, model/rules.js)
//   title     a right-click on the conversation's title in the top bar
//   top       the top bar's Diagnose button (folded under ⋯ when narrow)
//   project   a project's row and card: the coordinator's conversation
//   workflow  a workflow tree's rows: that run
//   child     a coding agent's card under its parent: that agent's run
//   card      a sub-agent's card in the chat (the chat kit's Diagnose)
//   message   an agent message's Inspect request and Why? (the chat kit's)
//   shortcut  Ctrl/⌘+Shift+D: the conversation on screen
//
// Shown only where the debugger can open: this xbind serves the debugger
// kit at the revision debug/ is written for (NEEDS_TRACE: /vendor/trace/
// rev.js TRACE, asked once a page — debug-open.js traceReady), and to
// whoever sees the conversation — the backend's trace routes answer the
// conversation's own readers (API.md §Diagnose context).

/** The debugger kit's revision debug/ is written for (/vendor/trace/rev.js TRACE ≥ this). */
export const NEEDS_TRACE = 2;

/** Where the entries are: false drops that one. */
export const ENTRIES = Object.freeze({ row: true, title: true, top: true, project: true, workflow: true, child: true, card: true, message: true, shortcut: true });

/** The entries' words. */
export const DEBUG_WORDS = Object.freeze({
  item: 'Diagnose context',
  itemTitle: 'Open the context debugger on this conversation: every model request, what each held, compactions, findings',
  top: 'Diagnose',
  none: 'No coordinator conversation yet',
  window: 'Diagnose context',
  mac: '⌘⇧D',
  pc: 'Ctrl+Shift+D',
});

/** shortcutWord(mac): the shortcut as a person reads it */
export const shortcutWord = (mac) => (mac ? DEBUG_WORDS.mac : DEBUG_WORDS.pc);

/** isDebugKey(e): Ctrl/⌘+Shift+D, and nothing else held */
export const isDebugKey = (e) => !!e && (e.key === 'D' || e.key === 'd' || e.code === 'KeyD') && e.shiftKey && (e.ctrlKey || e.metaKey) && !e.altKey;

/**
 * debugItem(place, ready): the menu item of an entry, or null where it is
 * off (ENTRIES) or the debugger can't open here (ready: debug-open.js
 * traceReady(); the native view: whether the app can show the page).
 */
export function debugItem(place, ready) {
  if (!ready || !ENTRIES[place]) return null;
  return { label: DEBUG_WORDS.item, action: 'diagnose', title: DEBUG_WORDS.itemTitle };
}

/**
 * traceRevision(load): the debugger kit's revision this xbind serves
 * (/vendor/trace/rev.js TRACE; 0 when there is none — a 404). The one
 * network touch of this file, and only when asked.
 */
export async function traceRevision(load = () => import('/vendor/trace/rev.js')) {
  try { const n = Number((await load()).TRACE); return Number.isFinite(n) && n > 0 ? n : 0; } catch { return 0; }
}

/** windowTitle(title): the debugger window's title */
export const windowTitle = (title) => (title ? `${DEBUG_WORDS.window}: ${title}` : DEBUG_WORDS.window);
