/**
 * inbox-seen.js (/vendor/inbox-seen.js) — "the person is looking at this
 * place" (D347, D438, docs/protocol/notifications.md §Watching): xbind's
 * chrome that shows a notification's source tells the person's inbox, which
 * can't know what a page shows. While a registered element is on screen, the
 * quiet rows of its place are read (POST /api/xbin/notifications/read, by
 * their ids: they said something finished, and here it is), once as it comes
 * on screen and again when rows arrive while it is. A row that isn't quiet is
 * never read for being looked at: its pop-up is held back meanwhile
 * (inbox-client.js asks shownOf), and that is all.
 *
 *   seenWhile(el, () => place | [places] | null) → stop
 *       {source?, tile?, group?}  what is quiet of a source, or of a place in
 *                it: the Agent tab {source: 'xbin', group: 'agent/<session>'};
 *                the workspace agent's dock {source: 'wsagent'}; a tile's
 *                Scheduled tab, one {source: 'xbin', tile, group:
 *                'agent-jobs/<job>'} a job; /xbin/partitions
 *       {link}   one exact place: the rows that link here (a scheduled run's
 *                session, a request on its card in the dock, a tile's page at
 *                a fragment), known only where the page holds the rows
 *       el       the part of the element that shows it (absent: all of it)
 *   shownOf(rows)      the ids of those whose own place is on screen: what the row leads to (inbox-model.js atPlace)
 *   seenCheck()        look again now (an element that just came on screen)
 *   setOracle(fn)      the page's inbox, where it holds the rows: fn(place) →
 *                      the quiet, unread rows it names, [{id, count}];
 *                      refresh() after it read new ones
 *   onLook(fn)         fn after each look: what is on screen may have changed
 *
 * On screen: in the page, drawn, and nothing opaque over it: most of the
 * points looked at reach it. A window that is minimized, hidden, scrolled away
 * or under another isn't; one under a dialog's scrim, a drag or the pop-ups
 * themselves is. Looked at twice a second, for what can't be observed cheaply
 * (a tab shown, a window over another), and only where it would matter.
 *
 * A page whose person can't use the inbox (an xbind without it answers 404,
 * view-as 403, a store that couldn't open 503) stops calling for the page's
 * life. Two imports: the page's event socket, the inbox's pure rules.
 */
import { onEvent } from '/vendor/events-socket.js';
import { atPlace } from '/vendor/inbox-model.js';

const API = '/api/xbin/notifications';
const places = new Map(); // element → () => place | place[] | null
const watchers = new Set();
let asked = new Set();    // "<id>:<count>" read and not yet said back, or (no oracle) the places read, while they are on screen
let oracle = null;
let off = false;
let timer = 0;
let tick = 0;
let dirty = false;        // rows arrived since the last look: read the places on screen again
let unEvents = null;

const list = (v) => (Array.isArray(v) ? v : v ? [v] : []).filter((s) => s && typeof s === 'object' && (s.source || s.tile || s.group || s.link));
const placesOf = (fn) => { try { return list(fn()); } catch { return []; /* a place that can't say: none */ } };
const matches = (s, r) => (!s.source || r.source === s.source) && (!s.tile || r.tile === s.tile) && (!s.group || (r.group && r.group.key === s.group)) && (!s.link || r.link === s.link);

// ---- on screen ----

const POINTS = [[0.5, 0.5], [0.2, 0.2], [0.8, 0.2], [0.2, 0.8], [0.8, 0.8]];
const SOLID = /^(iframe|img|canvas|video)$/;
const alpha = (c) => (c === 'transparent' ? 0 : Number((/^rgba\(.*,\s*([\d.]+)\)$/.exec(c) || /\/\s*([\d.]+)\)$/.exec(c) || [0, 1])[1]));
// opaque: what is under it can't be seen (a scrim, a drag's shield and an empty layer aren't)
function solid(el) {
  if (SOLID.test(el.localName)) return true;
  const c = getComputedStyle(el);
  return alpha(c.backgroundColor) > 0.95 || (/gradient\(/.test(c.backgroundImage) && !/rgba\(|transparent|\//.test(c.backgroundImage));
}
const within = (el, x) => { for (let n = x; n; n = n.parentNode || n.host) if (n === el) return true; return false; };
// reaches(el, x, y): going down from the top at this point, el before anything opaque
function reaches(el, x, y) {
  const down = (root) => {
    for (const at of root.elementsFromPoint(x, y)) {
      if (at.getRootNode() !== root || at.localName === 'bx-inbox-popups') continue; // (a shadow root's list ends with what is outside it)
      if (within(el, at)) return true;
      if (at.shadowRoot) { const v = down(at.shadowRoot); if (v !== null) return v; }
      if (within(at, el)) continue; // what holds el doesn't cover it
      if (solid(at)) return false;
    }
    return null;
  };
  return down(document) === true;
}
function onScreen(el) {
  if (!el?.isConnected || document.visibilityState !== 'visible') return false;
  const r = el.getBoundingClientRect();
  const l = Math.max(0, r.left), t = Math.max(0, r.top), w = Math.min(innerWidth, r.right) - l, h = Math.min(innerHeight, r.bottom) - t;
  if (w < 8 || h < 8) return false;
  return POINTS.filter(([x, y]) => reaches(el, l + w * x, t + h * y)).length >= 4;
}

/** shownOf(rows) → the ids of those whose own place, what the row leads to, is on screen. */
export function shownOf(rows) {
  const out = new Set(), seen = new Map(), all = [...places].flatMap(([el, fn]) => placesOf(fn).map((s) => [s, s.el || el]));
  const see = (el) => { if (!seen.has(el)) seen.set(el, onScreen(el)); return seen.get(el); };
  for (const r of rows) if (all.some(([s, el]) => atPlace(s, r) && see(el))) out.add(r.id);
  return out;
}

// ---- reading what is quiet ----

let after = 0;            // no call before (ms): one that failed is tried again, not twice a second
async function call(path, body) {
  try {
    const r = await fetch(API + path, { credentials: 'same-origin', ...(body ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {}) });
    if (r.status === 404 || r.status === 403 || r.status === 503) off = true; // no inbox for this page's person
    if (r.ok) return await r.json();
  } catch { /* offline */ }
  after = Date.now() + 10_000;
  return null;
}
async function read(rows, keys) {
  const ids = [...new Set(rows.map((r) => r.id))].slice(0, 500);
  if (!ids.length) return;
  if (!(await call('/read', { ids }))) for (const k of keys) asked.delete(k); // a later look tries again
}

// the page holds the rows: what is quiet of the places on screen
function readHeld() {
  const rows = [], still = new Set();
  for (const [el, fn] of places) {
    for (const s of placesOf(fn)) {
      const of = oracle(s);
      if (!of.length || !onScreen(s.el || el)) continue;
      for (const r of of) { const k = `${r.id}:${r.count}`; if (!asked.has(k) && !still.has(k)) rows.push(r); still.add(k); }
    }
  }
  asked = still;
  read(rows, rows.map((r) => `${r.id}:${r.count}`));
}

// a page without them (one of xbind's own, an older shell): asked for as a place comes on screen, and as rows arrive
async function readAsked(again) {
  const on = new Map(), was = asked;
  for (const [el, fn] of places) {
    for (const s of placesOf(fn)) if (!s.link && onScreen(s.el || el)) on.set(JSON.stringify([s.source, s.tile, s.group]), s);
  }
  asked = new Set(on.keys());
  if (!on.size || (!again && [...on.keys()].every((k) => was.has(k)))) return;
  const a = await call('?view=inbox&level=quiet&unread=1&limit=500');
  if (a) read((a.items || []).filter((r) => r.level === 'quiet' && [...on.values()].some((s) => matches(s, r))), [...on.keys()]); else asked = new Set();
}

function look() {
  timer = 0;
  if (document.visibilityState !== 'visible') return; // nobody looks: as it was
  if (!off && places.size && Date.now() >= after) { const again = dirty; dirty = false; if (oracle) readHeld(); else readAsked(again); }
  for (const fn of watchers) { try { fn(); } catch (e) { console.error('inbox-seen', e); } }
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
    tick = setInterval(seenCheck, 500);
    document.addEventListener('visibilitychange', seenCheck);
  }
  // rows arriving while a place is on screen: the page's inbox says so through refresh() when it holds the rows;
  // a page without one (an older shell, an /xbin/ page) asks again on the event itself
  unEvents ??= onEvent((e) => { if (!oracle && e && e.type === 'notifications' && e.data && (e.data.op === 'add' || e.data.op === 'update')) refresh(); });
  seenCheck();
  return () => {
    if (places.get(el) !== fn) return;
    places.delete(el);
    seenCheck(); // what was held back for it stands again
    if (!places.size && tick) { clearInterval(tick); tick = 0; document.removeEventListener('visibilitychange', seenCheck); }
  };
}

/** setOracle(fn): fn(place) → the quiet unread rows it names, from the page's inbox. */
export function setOracle(fn) { oracle = typeof fn === 'function' ? fn : null; asked = new Set(); }

/** onLook(fn): fn after each look. → stop. */
export function onLook(fn) { watchers.add(fn); return () => watchers.delete(fn); }

/** seenState(): what is on screen now and whether this page stopped (the harness). */
export function seenState() { return { places: places.size, shown: [...places].filter(([el]) => onScreen(el)).flatMap(([, fn]) => placesOf(fn)), off }; }
