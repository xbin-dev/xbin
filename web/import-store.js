// web/import-store.js — imported tiles on this page (D290): each imported
// tile's item of GET /api/xbin/imports?tile= (docs/protocol/imports.md),
// asked once for a tile whose /components row says it is imported, and kept
// current from the tile's `imports` events (250 ms debounce) and after the
// events socket reconnects (it may be another binary now). The tile window's
// chip, the Deploy panel's Source section and the code tools read it here,
// so one window costs one request.
//
// An xbind without imports answers the route with a plain 404 or 405: the
// page never asks again and every reader gets null, today's window. A tile
// whose row carries no `import` costs nothing.
import { onEvent, onReconnect } from '/vendor/events-socket.js';
import { infoFor, refreshFrameInfo } from '/vendor/frame-info.js';

const items = new Map();      // tile → item | null
const inflight = new Map();   // tile → the load in flight
const subs = new Map();       // tile → Set<fn>
const installing = new Map(); // tile → {commit, tag?, phase?}: an update xbind is installing, from the events
let missing = false;          // this xbind has no imports
let defaults = null;          // the workspace's defaults, from the last answer
let following = false;

// importItem(tile): the item as last loaded (null: none, or not loaded yet)
export const importItem = (tile) => items.get(tile) ?? null;
export const importDefaults = () => defaults;
export const importInstalling = (tile) => installing.get(tile) ?? null;
export const importsMissing = () => missing;

// viewerAdmin() → Promise<bool>: whether the person on this page is a
// workspace admin (GET /whoami, asked once): a refusal of a private host
// tells an admin where they allow them (D293)
let admin = null;
export const viewerAdmin = () => (admin ??= fetch('/api/xbin/whoami', { cache: 'no-store' })
  .then((r) => (r.ok ? r.json() : null)).then((w) => !!(w && (w.admin || w.owner)) && !w.readOnly, () => { admin = null; return false; }));

// importRow(tile): the /components row's `import` ({spec, version, update?, held?}) or null.
// A tile the page's list predates (one just imported) is asked for once by itself.
export async function importRow(tile) {
  if (!tile || String(tile).includes('+')) return null;
  let i = await infoFor(tile).catch(() => null);
  if (i?.path !== tile) {
    await refreshFrameInfo(tile).catch(() => { });
    i = await infoFor(tile).catch(() => null);
  }
  return i?.path === tile ? i.import || null : null;
}

function notify(tile) {
  for (const fn of [...(subs.get(tile) || [])]) { try { fn(items.get(tile) ?? null); } catch { /* a reader's own trouble */ } }
}

// setImportItem(tile, item): an answer that carries the item (a check,
// settings) is the newest word: kept and told, without another request
export function setImportItem(tile, it) {
  if (!tile) return;
  items.set(tile, it && it.import ? it : null);
  // an install is over once the item no longer waits on that version: it runs now, it failed, or another replaced it
  const inst = installing.get(tile);
  if (inst && (!it?.import || it.import.current?.commit === inst.commit || it.state?.failed?.commit === inst.commit || (it.next?.commit || '') !== inst.commit)) installing.delete(tile);
  notify(tile);
}
export function setInstalling(tile, v) { if (v) installing.set(tile, v); else installing.delete(tile); notify(tile); }

// loadImport(tile, {force}) → the item, or null; one request at a time a tile
export function loadImport(tile, { force = false } = {}) {
  if (!tile || missing) return Promise.resolve(null);
  if (!force && inflight.has(tile)) return inflight.get(tile);
  const p = (async () => {
    let it = null, known = true;
    try {
      const r = await fetch(`/api/xbin/imports?tile=${encodeURIComponent(tile)}`, { cache: 'no-store' });
      const b = await r.json().catch(() => null);
      if ((r.status === 404 || r.status === 405) && !b?.error) missing = true;
      else if (r.ok) {
        it = (b?.items || []).find((x) => x?.tile === tile) || null;
        if (b?.defaults) defaults = b.defaults;
      } else known = false;
    } catch { known = false; }
    if (inflight.get(tile) === p) inflight.delete(tile);
    if (known || !items.has(tile)) setImportItem(tile, it);
    return items.get(tile) ?? null;
  })();
  inflight.set(tile, p);
  follow();
  return p;
}

// ensureImport(tile) → the item when the tile is imported (its row says so), else null
export async function ensureImport(tile) {
  if (items.get(tile)) return items.get(tile);
  return (await importRow(tile)) ? loadImport(tile) : null;
}

// watchImport(tile, fn) → off: fn(item) after every load or event of the tile
export function watchImport(tile, fn) {
  if (!subs.has(tile)) subs.set(tile, new Set());
  subs.get(tile).add(fn);
  follow();
  return () => subs.get(tile)?.delete(fn);
}

// codeLivesUpstream(tile) → whether the tile is imported and its work tree
// was never filled: its Changes and PRs have nothing of their own
export async function codeLivesUpstream(tile) {
  const row = await importRow(tile);
  if (!row) return false;
  const it = items.get(tile) ?? await loadImport(tile);
  return !it?.import?.seeded;
}

const timers = new Map();
function follow() {
  if (following || typeof document === 'undefined') return;
  following = true;
  onEvent((e) => {
    // a deployment added beside an import whose work tree was never filled may have filled it (`seeded`)
    if (e?.type === 'deployments' && e.data?.op === 'record' && items.get(e.component)?.import && !items.get(e.component).import.seeded) {
      clearTimeout(timers.get(e.component));
      timers.set(e.component, setTimeout(() => { timers.delete(e.component); loadImport(e.component, { force: true }); }, 250));
      return;
    }
    // a filled work tree moved (a save, a deploy, a record change): how it
    // stands to the import (workTree: ahead, behind, dirty) is asked again,
    // once the saves of a burst are over
    if (e?.type === 'deployments' && items.get(e.component)?.import?.seeded) {
      clearTimeout(timers.get(e.component));
      timers.set(e.component, setTimeout(() => { timers.delete(e.component); loadImport(e.component, { force: true }); }, 1000));
      return;
    }
    if (e?.type !== 'imports' || !e.component) return;
    const tile = e.component, d = e.data || {};
    if (d.op === 'installing') installing.set(tile, { commit: d.commit || '', tag: d.tag || '', phase: d.phase || '' });
    else if (['updated', 'failed', 'held', 'resumed', 'detached', 'review'].includes(d.op)) installing.delete(tile);
    if (!items.has(tile) && !subs.has(tile)) return;
    clearTimeout(timers.get(tile));
    timers.set(tile, setTimeout(async () => {
      timers.delete(tile);
      // the tile became, or stopped being, an imported one: its row first
      if (d.op === 'imported' || d.op === 'detached' || d.op === 'updated') await refreshFrameInfo(tile).catch(() => { });
      loadImport(tile, { force: true });
    }, 250));
  });
  onReconnect?.(() => { missing = false; for (const t of new Set([...items.keys(), ...subs.keys()])) loadImport(t, { force: true }); });
}
