// page-media.js — Recent media: the images this conversation's agent and its
// subagents looked at (D398), beside Diagnose in the top bar, and what the
// chat kit asks of its host for a picture (chat-kit.js).
//
// The kit's own (/vendor/chat/media.js, revision 12) draws them; this page
// is an instance's copy and may run on an older xbind, so it asks first —
// the kit's revision, then the modules — and until they are here, on an
// older xbind for good, no button is drawn and a call's card is as before.
//
// Pictures are session files: a run's own routes serve the version the call
// showed (model/shown.js), with this conversation's own access. A coding
// agent's pictures are session files of its own run (_backend/
// harness_images.go); one that reports a path alone keeps the path.
import { html, nothing } from '/vendor/lit-all.min.js';
import { blockOf } from './model/fold.js';
import { imagePath } from './model/shown.js';
import { fold } from './model/fold.js';
import { nameOf } from './model/harness.js';
import { homeFetch, runApi } from './model/home-api.js';

export const NEEDS_MEDIA = 12;

let kit = null; // {openMedia, MEDIA_WORDS, Shelf, mediaOf} once here; false: this xbind has none
let asked = null;

/** loadMedia(rev, mods): ask once — the kit's revision, then its modules (each a function returning a promise, for tests). */
export function loadMedia(rev = () => import('/vendor/chat/rev.js'), mods = () => Promise.all([import('/vendor/chat/media.js'), import('/vendor/chat/media-model.js')])) {
  return (asked ||= rev().then((m) => (Number(m && m.KIT) >= NEEDS_MEDIA ? mods() : null)).then((m) => (m ? { ...m[1], ...m[0] } : false), () => false).then((k) => (kit = k)));
}

// a refusal in the kit's words
const refuse = (word) => Object.assign(new Error(word), { word });

/** loadImage(img, want): a picture's bytes — the version the call showed, a smaller copy where that will do. */
export async function loadImage(img, want = {}) {
  const base = `/api/${globalThis.xbin.self}`;
  let r = want.w ? await homeFetch(base + imagePath(img, want.w)) : null;
  if (!r || r.status === 415 || r.status === 422) r = await homeFetch(base + imagePath(img)); // (a WebP is not scaled there; nor one too large to)
  if (r.ok) return r.blob();
  const w = (kit && kit.MEDIA_WORDS) || {};
  throw refuse(r.status === 410 ? w.goneVersion : r.status === 404 ? w.gone : w.bad);
}

/** imageNow(b): a coding agent's read of an image with no picture on its row: only a path was reported, or it could not be kept. */
export const imageNow = (b) => (b.$src && b.$src.acp ? { state: 'none', note: 'No picture came with this read, or none was kept: only its path.' } : null);

/**
 * makeMedia({session, win, paint}) → {button(v), open(key), openImage(b, img)}:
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
      const p = await runApi(`/runs/${id}/view?limit=${session.pageSize || 200}&before=${before}`);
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
    // the subagents whose steps are not held yet: read, as opening their cards reads them
    for (const b of (last || []).filter((x) => x.k === 'agent' && x.childId && !x.blocks).slice(-20)) session.loadChild(b.childId);
  }

  return {
    /** button(v): Recent media and how many, for the top bar; nothing while there is none, or on an older xbind. */
    button(v) {
      if (!kit || !v) return nothing;
      sync(v);
      const n = shelf.items().length;
      // (a subagent whose steps are not held yet: what it read is known once the gallery opens and reads them)
      const maybe = !n && (last || []).some((b) => b.k === 'agent' && b.childId && !b.blocks);
      return n || maybe ? html`<button class="btn ghost btnsm tmore" data-media title=${kit.MEDIA_WORDS.buttonTitle} @click=${(e) => open(e.currentTarget)}>${kit.MEDIA_WORDS.button}${n ? ` (${n})` : ''}</button>` : nothing;
    },
    /** openImage(b, img): a card's picture large, the conversation's others beside it. */
    openImage(b, img) {
      const it = shelf && (shelf.items().find((x) => x.k === b.k && x.img === img) || shelf.items().find((x) => x.k === b.k));
      if (it) open(null, it.key);
      else kit.openMedia({ items: () => [{ key: b.k, k: b.k, row: b.k, rec: b.rec, img, path: img.path, name: img.path, standing: img.standing, who: '', at: b.at || 0 }], loadImage }, { large: true, key: b.k }); // (one it was not shown is no item of the gallery)
    },
  };
}
