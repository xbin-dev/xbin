/**
 * assist/store.js — where the editor assistant keeps a tile's conversation
 * for the page's life (D287): the tab's sessionStorage, one key per tile
 * (`xbin-assist:<tile>`). It survives a reload of the tab and goes with it;
 * another tab has its own. Nothing of it reaches xbind.
 *
 *   load(storage, tile)          → {v, at, model, conv, view} | null
 *   save(storage, tile, data)    → true when kept
 *   drop(storage, tile)
 *
 * A conversation is kept at most KEEP.chars characters: past that, the
 * results of its tool calls and the editor contexts are cut first, then its
 * oldest exchanges (the view is kept whole up to the same bound). When the
 * storage is full, the conversations of other tiles kept longest ago make
 * room, then this one is kept smaller, then not at all — the page goes on
 * without it. Pure (the storage is handed in): hack/assist-loop.test.mjs.
 */
export const PREFIX = 'xbin-assist:';
export const KEEP = Object.freeze({
  chars: 256 * 1024, // one tile's conversation, as JSON (≈ 512 KiB of the browser's storage)
  tiles: 12,         // conversations kept in the tab; the oldest go first
});

const keyOf = (tile) => PREFIX + String(tile || '');

// the model last picked in this browser (localStorage: a convenience of the viewer's; a new chat starts on it)
export const LAST_MODEL = 'xbin-assist-model';

/** modelFor(tile, {session, local}): the model the tile's conversation uses — its own pick, else the last picked here ('' the workspace's default). */
export function modelFor(tile, { session = null, local = null } = {}) {
  const kept = load(session, tile);
  if (kept && typeof kept.model === 'string' && kept.model) return kept.model;
  try { return (local && local.getItem(LAST_MODEL)) || ''; } catch { return ''; }
}

/** rememberModel(local, model): the pick, for the next new chat. */
export function rememberModel(local, model) {
  try { if (local) { if (model) local.setItem(LAST_MODEL, model); else local.removeItem(LAST_MODEL); } } catch { /* not kept */ }
}

/** load(storage, tile): the kept conversation, or null. */
export function load(storage, tile) {
  try {
    const raw = storage && storage.getItem(keyOf(tile));
    const d = raw ? JSON.parse(raw) : null;
    return d && d.v === 1 ? d : null;
  } catch { return null; }
}

/** drop(storage, tile): forget it. */
export function drop(storage, tile) {
  try { if (storage) storage.removeItem(keyOf(tile)); } catch { /* nothing kept */ }
}

// history cut to fit `max` characters: tool results and contexts first, then the oldest exchanges
export function shrink(history, max) {
  let h = (history || []).map((m) => ({ ...m }));
  const len = () => JSON.stringify(h).length;
  if (len() <= max) return h;
  for (const m of h) {
    if (m.role === 'tool' && m.content && m.content.length > 200) m.content = `(Left out to save room: ${m.summary || m.name || 'a result'}. Call the tool again if you need it.)`;
    if (m.role === 'user' && m.ctx) m.ctx = '';
    if (m.role === 'assistant' && m.reasoning) { delete m.reasoning; delete m.field; }
  }
  while (len() > max) {
    const next = h.findIndex((m, i) => i > 0 && m.role === 'user');
    if (next < 0) { h = []; break; }
    h = h.slice(next);
  }
  return h;
}

// the view's blocks cut from the oldest to fit `max` characters
function shrinkView(view, max) {
  if (!view || JSON.stringify(view).length <= max) return view;
  const blocks = [...(view.blocks || [])];
  while (blocks.length && JSON.stringify({ ...view, blocks }).length > max) blocks.shift();
  return { ...view, blocks };
}

function others(storage, tile) {
  const out = [];
  try {
    for (let i = 0; i < storage.length; i++) {
      const k = storage.key(i);
      if (!k || !k.startsWith(PREFIX) || k === keyOf(tile)) continue;
      let at = 0;
      try { at = Number(JSON.parse(storage.getItem(k)).at) || 0; } catch { at = 0; }
      out.push({ k, at });
    }
  } catch { /* none */ }
  return out.sort((a, b) => a.at - b.at);
}

/** save(storage, tile, {model, conv, view}): keep it (cut to KEEP.chars); false when the storage would not take it. */
export function save(storage, tile, { model = '', conv = null, view = null } = {}) {
  if (!storage) return false;
  const old = others(storage, tile);
  while (old.length >= KEEP.tiles) { try { storage.removeItem(old.shift().k); } catch { break; } }
  for (const max of [KEEP.chars, KEEP.chars / 4]) {
    const c = conv ? { ...conv, history: shrink(conv.history, max / 2) } : null;
    const data = { v: 1, at: Date.now(), model, conv: c, view: shrinkView(view, max / 2) };
    const text = JSON.stringify(data);
    for (;;) {
      try { storage.setItem(keyOf(tile), text); return true; } catch {
        const o = old.shift(); // full: the tile kept longest ago makes room
        if (!o) break;
        try { storage.removeItem(o.k); } catch { break; }
      }
    }
  }
  drop(storage, tile);
  return false;
}
