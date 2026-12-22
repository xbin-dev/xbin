// shell/win-state.js — the pure half of the maximized window (D397): which
// window of a screen takes the whole canvas and which floating ones wait
// minimized, kept in this browser tab; the switcher's keys; which controls a
// narrow title bar moves into its menu. No imports, no DOM:
// hack/win-state.test.mjs. win-max.js draws it.
//
// A window's key is zorder.js's: 'tile:<path>' or 'spawn:<id>' (a pop-out a
// tile opened). A screen's view is {max: key | '', min: [tile key…]}. It is
// never the layout: a reader of a shared screen may maximize, and nobody
// else's screen moves. A pop-out's own state lives on it (bx-shell _spawnWins:
// min, over) and dies with it.

export const STORE = 'xbin.windows';
const KEEP = 100; // screens remembered
export const NONE = Object.freeze({ max: '', min: Object.freeze([]) });
export const tileKey = (path) => `tile:${path}`;
export const pathOfKey = (key) => (key?.startsWith('tile:') ? key.slice(5) : '');
export const spawnOfKey = (key) => (key?.startsWith('spawn:') ? key.slice(6) : '');

// parseStore(text) → {screen id: view}; anything malformed is left out.
export function parseStore(text) {
  let o = null;
  try { o = JSON.parse(text || '{}'); } catch { /* not ours */ }
  const out = {};
  if (!o || typeof o !== 'object' || Array.isArray(o)) return out;
  for (const [id, v] of Object.entries(o)) {
    const max = typeof v?.max === 'string' && pathOfKey(v.max) ? v.max : '';
    const min = (Array.isArray(v?.min) ? v.min : []).filter((k) => typeof k === 'string' && pathOfKey(k));
    if (max || min.length) out[id] = { max, min };
  }
  return out;
}
// storeText(all): what is written: tiles only (a pop-out doesn't outlive the page).
export function storeText(all) {
  const keep = Object.entries(parseStore(JSON.stringify(all ?? {}))).slice(-KEEP);
  return JSON.stringify(Object.fromEntries(keep));
}

export const maximize = (v, key) => ({ max: key, min: v.min.filter((k) => k !== key) });
export const restore = (v) => ({ ...v, max: '' });
export const minimize = (v, key) => ({ max: v.max === key ? '' : v.max, min: [...v.min.filter((k) => k !== key), key] });
export const bringBack = (v, key) => ({ ...v, min: v.min.filter((k) => k !== key) });

// prune(v, tiles, spawns) → v without what is gone: a maximized window that
// closed leaves the screen as it was (and opens as any other next time), a
// minimized tile that is no float any more isn't minimized. The same object
// when nothing changed.
export function prune(v, tiles, spawns) {
  const has = (key) => (spawnOfKey(key) ? (spawns ?? []).some((w) => `spawn:${w.id}` === key) : (tiles ?? []).some((o) => tileKey(o.path) === key));
  const max = v.max && has(v.max) ? v.max : '';
  const min = v.min.filter((k) => (tiles ?? []).some((o) => o.float && tileKey(o.path) === k));
  return max === v.max && min.length === v.min.length ? v : { max, min };
}

// spawnShown(w, max): whether pop-out w is drawn: not minimized, and, while a
// window is maximized, only that window itself or one opened over it.
export const spawnShown = (w, max) => !w.min && (!max || max === `spawn:${w.id}` || w.over === max);

// stepTab(keys, at, key) → the switcher tab a key press moves to, or null.
export function stepTab(keys, at, key) {
  const i = keys.indexOf(at), n = keys.length;
  if (n < 2 || i < 0) return null;
  const to = key === 'ArrowRight' ? (i + 1) % n : key === 'ArrowLeft' ? (i - 1 + n) % n : key === 'Home' ? 0 : key === 'End' ? n - 1 : -1;
  return to < 0 || to === i ? null : keys[to];
}

// The controls a narrow title bar gives up, first to last: each is in the
// tile's ⋯ menu too. Maximize, ⋯ and close stay.
export const FOLD = Object.freeze(['term', 'adm', 'pin', 'min']);
// folded(avail, have, each) → the controls to fold: avail, the px the
// controls may take; have, every control the bar holds (FOLD's names and
// others); each, one control's px.
export function folded(avail, have, each = 28) {
  const out = [];
  let left = have.length;
  for (const f of FOLD) {
    if (left * each <= avail) break;
    if (have.includes(f)) { out.push(f); left--; }
  }
  return out;
}

// doublePress(last, now) → whether two presses are a double click. Told from
// the presses, not by dblclick: the first press starts a drag, whose shield
// takes its click (bx-kit dragPointer).
export const doublePress = (last, now) => !!last && last.key === now.key && now.t - last.t < 450 && Math.hypot(now.x - last.x, now.y - last.y) < 5;
