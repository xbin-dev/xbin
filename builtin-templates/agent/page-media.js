// page-media.js — Recent media: the images this conversation's agent and its
// subagents looked at (D398), in the head's ⋯, and what the chat kit asks of
// its host for a picture (chat-kit.js).
//
// The kit's own (/vendor/chat/media.js, revision 12) draws them; this page
// is an instance's copy and may run on an older xbind, so it asks first —
// the kit's revision, then the modules — and until they are here, on an
// older xbind for good, the ⋯ has no such item and a call's card is as before.
//
// Pictures are session files: a run's own routes serve the version the call
// showed (model/shown.js), with this conversation's own access — a preview as
// wide as its box while it is small, the file itself once it is opened large
// (D417). A coding
// agent's pictures are session files of its own run (_backend/
// harness_images.go); one that reports a path alone keeps the path.
import { blockOf } from './model/fold.js';
import { imagePath, previewWidth, autoPreviews, PLAIN_MAX } from './model/shown.js';
import { fold } from './model/fold.js';
import { nameOf } from './model/harness.js';
import { PATH_ONLY } from './model/media.js';
import { homeFetch, runApi } from './model/home-api.js';

export const NEEDS_MEDIA = 12;

let kit = null; // {openMedia, MEDIA_WORDS, Shelf, mediaOf, KIT: its revision} once here; false: this xbind has none
let asked = null;

/** loadMedia(rev, mods): ask once — the kit's revision, then its modules (each a function returning a promise, for tests). */
export function loadMedia(rev = () => import('/vendor/chat/rev.js'), mods = () => Promise.all([import('/vendor/chat/media.js'), import('/vendor/chat/media-model.js')])) {
  return (asked ||= rev().then(async (m) => { const n = Number(m && m.KIT), x = n >= NEEDS_MEDIA ? await mods() : null; return x ? { ...x[1], ...x[0], KIT: n } : false; }).catch(() => false).then((k) => (kit = k)));
}

// a refusal in the kit's words; more: `plate` (no copy that small can be had: the box alone), `again` (worth asking once more)
const refuse = (word = 'This image could not be drawn', more = {}) => Object.assign(new Error(word), { word }, more);

// the copies read lately, by their route (a picture's version and width): one scrolled away and back costs nothing
// (the kit keeps its own from revision 15 on; the files' panel and an older kit have these)
const copies = new Map(); // path → a promise of its Blob
const COPIES = 60;

/**
 * loadImage(img, want): a picture's bytes — the version the call showed.
 * want.w: a copy that wide; a picture that has none (a WebP, one too large
 * to scale) comes as it is while it is light, else the Error says `plate`.
 * Without w: the file itself, for the large view (want.signal: until it is
 * closed).
 */
export function loadImage(img, want = {}) {
  if (!want.w) return read(img, 0, want.signal);
  // (a kit before revision 15 asks for the pixels of its box, however many)
  const w = kit && kit.KIT >= 15 ? want.w : previewWidth(want.w), key = imagePath(img, w);
  let p = copies.get(key);
  if (p) copies.delete(key); // (most recently used last)
  else {
    p = read(img, w);
    p.catch(() => { if (copies.get(key) === p) copies.delete(key); });
    if (copies.size >= COPIES) copies.delete(copies.keys().next().value);
  }
  copies.set(key, p);
  return p;
}

async function read(img, w, signal) {
  const base = `/api/${globalThis.xbin.self}`, words = (kit && kit.MEDIA_WORDS) || {};
  const ask = async (at) => { try { return await homeFetch(base + imagePath(img, at), signal ? { signal } : {}); } catch { throw refuse(words.bad, { again: true }); } };
  let r = await ask(w);
  if (w && (r.status === 415 || r.status === 422)) {
    // (fmt=auto answers a light one itself; a backend from before it scales or refuses)
    if (autoPreviews() || !(img.bytes <= PLAIN_MAX)) throw refuse(words.show || 'Show it large', { plate: true });
    r = await ask(0);
  }
  if (r.ok) return r.blob();
  throw refuse(r.status === 410 ? words.goneVersion : r.status === 404 ? words.gone : words.bad, r.status >= 500 ? { again: true } : {});
}

/** imageNow(b): a coding agent's read of an image with no picture on its row: only a path was reported, or it could not be kept. */
export const imageNow = (b) => (b.$src && b.$src.acp ? { state: 'none', note: PATH_ONLY } : null);

/**
 * makeMedia({session, win, paint}) → {item(v), sync(v), openImage(b, img)}:
 * session: model/session.js's; win: chat-window.js's (Go to the call).
 */
export function makeMedia({ session, win, paint }) {
  let run = 0, shelf = null, last = null, view = null;
  let back = null, more = false, busy = false; // "Load older": the page read back to, whether more lies before it
  const memo = new WeakMap();
  loadMedia().then((k) => { if (k) paint(); });

  const itemsOf = (blocks, who) => {
    const out = [];
    for (const b of blocks || []) {
      if (b.k !== 'tool' && b.k !== 'agent') continue;
      let x = memo.get(b);
      if (!x) memo.set(b, (x = kit.mediaOf([blockOf(b)], { who })));
      out.push(...x);
    }
    return out;
  };
  const whoOf = (v) => (v.run.engine === 'harness' ? nameOf(v.run.harness) : v.run.kind === 'subagent' || v.run.parentId ? v.run.title || 'The agent' : 'The agent');

  // what is held now, on the shelf (once per change of the blocks)
  function sync(v) {
    if (run !== v.run.id) { run = v.run.id; shelf = new kit.Shelf(); last = null; back = null; more = false; view?.close(); }
    const blocks = session.blocks(run);
    if (blocks === last) return;
    last = blocks;
    if (shelf.put(itemsOf(blocks, whoOf(v)), true)) view?.update();
  }

  const canOlder = () => { const v = session.current(); return !!v && (back !== null && back < (v.nextBefore || Infinity) ? more : !!v.hasOlder); };
  async function older() {
    const v = session.current();
    if (busy || !v || !canOlder()) return;
    busy = true; view?.update();
    const id = v.run.id;
    try {
      const before = back === null ? v.nextBefore : Math.min(back, v.nextBefore || back);
      const p = await runApi(`/runs/${id}/view${session.pq(session.pageSize || 200, before)}`);
      if (run === id) {
        shelf.put(itemsOf(fold({ ...p, run: p.run || v.run }), whoOf(v)));
        more = !!p.hasOlder && p.nextBefore < before;
        back = more ? p.nextBefore : 0;
      }
    } catch { /* the button stays: asked again */ }
    busy = false; view?.update(); paint();
  }

  // the call of an item, in the chat, opened: older pages read until it is held
  async function goTo(it) {
    // (nothing is let go meanwhile; what the window indexes is what is held now, not what it last drew)
    const held = () => { win.kit.blocks = session.blocks(run) || []; return win.reveal(it.row); };
    win.kit.all = true;
    try { for (let i = 0; i < 200 && !held() && session.current()?.hasOlder; i++) await session.loadOlder(); } finally { win.kit.all = false; }
    const ui = session.ui;
    for (const id of new Set([it.row, it.k])) if (!ui.isOpen(id, false)) ui.toggle(id, false);
    held();
    paint();
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    const esc = (s) => CSS.escape(String(s));
    const el = document.querySelector(`#timeline [data-k="${esc(it.k)}"]`) || document.querySelector(`#timeline [data-k="${esc(it.row)}"]`);
    if (!el) return;
    win.sw.atBottom = false;
    el.scrollIntoView({ block: 'center' });
    el.querySelector('summary')?.focus({ preventScroll: true });
  }

  function open(from = null, key = '') {
    view = kit.openMedia({ items: () => shelf.items(), loadImage, now: (it) => imageNow({ $src: it.rec && it.standing === 'path' ? { acp: true } : null }), goTo,
      older: () => ({ can: canOlder(), busy, load: older }) }, { from, large: !!key, key, onClose: () => { view = null; } });
    if (key) return;
    session.loadChildren(last);
  }

  return {
    /** sync(v): what the conversation holds now is on the shelf (agent.js paint). */
    sync(v) { if (kit && v) sync(v); },
    /** item(v): Recent media and how many, for the head's ⋯ (menu.js); null while there is none, or on an older xbind. */
    item(v) {
      if (!kit || !v) return null;
      sync(v);
      const n = shelf.items().length;
      // (a subagent whose steps are not held yet: what it read is known once the gallery opens and reads them)
      const maybe = !n && (last || []).some((b) => b.k === 'agent' && b.childId && !b.blocks);
      return n || maybe ? { label: kit.MEDIA_WORDS.button, icon: 'photo', action: 'media', count: n || '', run: (el) => open(el) } : null;
    },
    /** openFile(img): a session file's picture by itself, large (conv-files.js); false: this xbind draws none. */
    openFile(img) {
      if (!kit) return false;
      const it = { key: 'file', k: '', row: '', rec: null, img, path: img.path, name: img.path, standing: 'now', who: '', at: 0 };
      kit.openMedia({ items: () => [it], loadImage }, { large: true, key: it.key });
      return true;
    },
    /** openImage(b, img): a card's picture large, the conversation's others beside it. */
    openImage(b, img) {
      const it = shelf && (shelf.items().find((x) => x.k === b.k && x.img === img) || shelf.items().find((x) => x.k === b.k));
      if (it) open(null, it.key);
      else kit.openMedia({ items: () => [{ key: b.k, k: b.k, row: b.k, rec: b.rec, img, path: img.path, name: img.path, standing: img.standing, who: '', at: b.at || 0 }], loadImage }, { large: true, key: b.k }); // (one it was not shown is no item of the gallery)
    },
  };
}
