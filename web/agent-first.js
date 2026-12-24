/**
 * agent-first.js — what the Agent tabs of a page ask for as they open, and
 * in which order (D417). A tile's window mounts an element for every session it has,
 * and each read its log at once: on a slow link the one the person opened
 * then waited for its share of all of them. A tab in view reads at once; a
 * hidden one once no tab in view is reading, one at a time — or the moment
 * it is shown.
 *
 *   readFirst(el, hidden, read) → read()'s promise, when it is el's turn
 *   shownNow(el)                el came into view: it waits no longer
 *   leaveFirst(el)              el closed: it isn't read
 *
 *   catalog(url)                GET /agent/providers, asked once by the tabs
 *                               that mount together (null: not answered)
 *   savable(rows, id)           whether xbind keeps sign-ins for this coding
 *                               agent: by the catalog, and before it is here
 *                               as it was last time in this browser. The
 *                               status line has a menu and a button for it,
 *                               and one that got them a moment after the
 *                               conversation was drawn moved all of it.
 *
 * No DOM: el is only a key. Node-tested in hack/agent-first.test.mjs.
 */
const inView = new Set(); // the tabs in view that are reading
const waiting = new Map(); // a hidden tab → starts it: 'turn', 'shown', or 'gone'
let turn = null; // the hidden tab whose turn it is

function next() {
  if (inView.size || turn || !waiting.size) return;
  const [el, go] = waiting.entries().next().value;
  waiting.delete(el);
  turn = el;
  go('turn');
}

export async function readFirst(el, hidden, read) {
  // (next: after whoever mounts beside it, for the one in view may come last)
  const how = hidden ? await new Promise((go) => { waiting.set(el, go); setTimeout(next); }) : 'shown';
  if (how === 'gone') return undefined;
  if (how === 'shown') inView.add(el);
  try { return await read(); } finally { if (how === 'turn') turn = null; else inView.delete(el); next(); }
}

const end = (el, how) => { const go = waiting.get(el); if (go) { waiting.delete(el); go(how); } };
export const shownNow = (el) => end(el, 'shown');
export const leaveFirst = (el) => end(el, 'gone');

// ---- the catalog ----

const asked = new Map(); // a url → its answer on the way
export function catalog(url) {
  let p = asked.get(url);
  if (!p) asked.set(url, (p = fetch(url).then((r) => (r.ok ? r.json() : null)).finally(() => asked.delete(url))));
  return p;
}

const KEPT = 'xbin-agent-savable'; // localStorage: {harness: true | false}
const kept = () => { try { return JSON.parse(localStorage.getItem(KEPT)) || {}; } catch { return {}; } };
export function savable(rows, id) {
  const row = (rows || []).find((p) => p.id === id), was = kept();
  if (!row) return !rows && !!id && was[id] !== false; // (never seen here: most have one)
  if (was[id] !== !!row.savable) try { localStorage.setItem(KEPT, JSON.stringify({ ...was, [id]: !!row.savable })); } catch { /* asked again next time */ }
  return !!row.savable;
}
