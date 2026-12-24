/**
 * agent-first.js — in which order the Agent tabs of a page read their first
 * page (D417). A tile's window mounts an element for every session it has,
 * and each read its log at once: on a slow link the one the person opened
 * then waited for its share of all of them. A tab in view reads at once; a
 * hidden one once no tab in view is reading, one at a time — or the moment
 * it is shown.
 *
 *   readFirst(el, hidden, read) → read()'s promise, when it is el's turn
 *   shownNow(el)                el came into view: it waits no longer
 *   leaveFirst(el)              el closed: it isn't read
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
