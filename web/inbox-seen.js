/**
 * inbox-seen.js (/vendor/inbox-seen.js) — "the person is looking at this
 * place" (D347, docs/protocol/notifications.md §Watching): xbind's chrome
 * that shows a notification's source tells the person's inbox, which can't
 * know what a page shows. While a registered element is on screen (in the
 * page, drawn — not display:none — and the page visible), the rows of its
 * place are read: POST /api/xbin/notifications/read with its selector,
 * once when it comes on screen, and again when rows arrive while it is.
 *
 *   seenWhile(el, () => selector | [selectors] | null) → stop
 *       a place: {source?, tile?, group?} as the read route takes it —
 *       the Agent tab: {source: 'xbin', group: 'agent/<session>'}; the
 *       workspace agent's dock: {source: 'wsagent'}; a tile's Scheduled
 *       tab: one {source: 'xbin', tile, group: 'agent-jobs/<job>'} a job;
 *       /xbin/partitions: {source: 'xbin', group: 'xbin/partitions'} — or
 *       {link}: the rows that link here (a scheduled run's, whose group is
 *       its job's, links its session), read by id where the page's inbox
 *       holds the rows, and not at all where it doesn't
 *   seenCheck()        look again now (an element that just came on screen)
 *   isShown(row)       a place on screen is this row's: a popup for it
 *                      would be read at once, so none is raised
 *   setOracle(fn)      the page's inbox, when it holds the rows: fn(selector)
 *                      → the ids of the unread rows it names ([]: no call),
 *                      or undefined (it doesn't know: the selector is sent);
 *                      refresh() after it read new rows
 *
 * A page whose person can't use the inbox (an xbind without it answers
 * 404, view-as 403, a store that couldn't open 503) stops calling for the
 * page's life. Dependency-free but for the page's event socket.
 */
import { onEvent } from '/vendor/events-socket.js';

const places = new Map(); // element → () => selector | selector[] | null
const sent = new Map();   // selector key → when it was last read (ms)
let oracle = null;
let off = false;
let timer = 0;
let tick = 0;
let dirty = false;        // rows arrived since the last look: read the places on screen again
let unEvents = null;

const keyOf = (s) => JSON.stringify([s.source || '', s.tile || '', s.group || '', s.link || '']);
const onScreen = (el) => !!el && el.isConnected && el.getClientRects().length > 0 && document.visibilityState === 'visible';
const list = (v) => (Array.isArray(v) ? v : v ? [v] : []).filter((s) => s && typeof s === 'object' && (s.source || s.tile || s.group || s.link));
const matches = (s, r) => (!s.source || r.source === s.source) && (!s.tile || r.tile === s.tile) && (!s.group || (r.group && r.group.key === s.group)) && (!s.link || r.link === s.link);

function shown() {
  const out = [];
  for (const [el, fn] of places) {
    if (!onScreen(el)) continue;
    try { out.push(...list(fn())); } catch { /* a place that can't say: none */ }
  }
  return out;
}

async function read(body) {
  try {
    const r = await fetch('/api/xbin/notifications/read', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    });
    if (r.status === 404 || r.status === 403 || r.status === 503) off = true; // no inbox for this page's person
  } catch { /* offline: the next look tries again */ }
}

function look() {
  timer = 0;
  if (off || !places.size) return;
  const now = Date.now(), again = dirty;
  dirty = false;
  const on = new Set();
  for (const s of shown()) {
    const k = keyOf(s);
    if (on.has(k)) continue;
    on.add(k);
    const last = sent.get(k);
    if (last && !again) continue; // still on screen and nothing new since
    sent.set(k, now);
    let ids;
    try { ids = oracle ? oracle(s) : undefined; } catch { ids = undefined; }
    if (Array.isArray(ids)) { if (ids.length) read({ ids: ids.slice(0, 500) }); continue; }
    if (s.link) continue; // only the page's inbox can name the rows that link here
    read({ ...(s.source ? { source: s.source } : {}), ...(s.tile ? { tile: s.tile } : {}), ...(s.group ? { group: s.group } : {}) });
  }
  for (const k of [...sent.keys()]) if (!on.has(k)) sent.delete(k); // off screen: coming back reads again
}

/** seenCheck(): look at the places now (debounced to the next quarter second). */
export function seenCheck() {
  if (!timer) timer = setTimeout(look, 250);
}

/** refresh(): the page's inbox read new rows — read the places on screen again. */
export function refresh() { dirty = true; seenCheck(); }

/** seenWhile(el, fn): el's place is seen while it is on screen. → stop. */
export function seenWhile(el, fn) {
  places.set(el, fn);
  if (!tick) {
    // what can't be observed cheaply (a tab shown, a window opened, the page back in view): looked at twice a second
    tick = setInterval(() => { if (places.size) seenCheck(); }, 500);
    document.addEventListener('visibilitychange', seenCheck);
  }
  // rows arriving while a place is on screen: the page's inbox says so through refresh() when it holds the rows;
  // a page without one (an older shell, an /xbin/ page) reads again on the event itself
  unEvents ??= onEvent((e) => { if (!oracle && e && e.type === 'notifications' && e.data && (e.data.op === 'add' || e.data.op === 'update')) refresh(); });
  seenCheck();
  return () => {
    places.delete(el);
    if (!places.size && tick) { clearInterval(tick); tick = 0; document.removeEventListener('visibilitychange', seenCheck); }
  };
}

/** isShown(row): a place on screen is this row's. */
export function isShown(row) {
  if (!row) return false;
  return shown().some((s) => matches(s, row));
}

/** setOracle(fn): fn(selector) → the ids of the unread rows it names, from the page's inbox (undefined: it doesn't know). */
export function setOracle(fn) { oracle = typeof fn === 'function' ? fn : null; }

/** seenState(): what is on screen now and whether this page stopped (the harness). */
export function seenState() { return { places: places.size, shown: shown(), off }; }
