/**
 * chat/media.js — the images an agent read, drawn (/vendor/chat/media.js,
 * chat kit revision 12, D398): what a call's card says of them, the
 * element that draws one, and the way to the pop-ups.
 *
 *   <bx-chat-image>       one picture, scaled into the box its CSS gives it.
 *                         .show = {img, load}: a ToolImage, and where it has
 *                         no data, load(img, {w}) → the bytes of a copy about
 *                         that wide (previews.js)
 *   thumbView(b, ctx)     a call's line end: the picture, small, and its size
 *   imagesView(b, ctx)    an opened call's pictures with their facts; a
 *                         click opens one large
 *   openMedia(src, opts)  the gallery, or one image large (media-view.js,
 *                         loaded when first asked for)
 *   readImage(img, load, want)  the picture itself, with its data
 *
 * What a long session of screenshots costs a page: its images are megabytes
 * each. Where the host keeps them (`ref`, `path`) <bx-chat-image> asks for a
 * copy as wide as it is drawn, three at a time, once it is near the view, and
 * the picture itself is read only by the large view. Where the events hold
 * them in base64 it decodes nothing until it is near the view, two at a time,
 * off the main thread (createImageBitmap), straight to the size it is drawn
 * at, and lets a big one go once it is far from the view again: a 2 MB
 * screenshot costs its 36×20 thumbnail's pixels, not its own.
 *
 * Nothing moves when a picture comes: its box is made before, from w and h,
 * or it is a box of one size the picture is fitted into, and stays one.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { cached } from '/vendor/chat/blocks.js';
import { MEDIA_WORDS as W, imageOf, sizeOf, factsOf, callMedia } from '/vendor/chat/media-model.js';
import { checked, copyOf, drawnAt, fetched, lane, widthFor } from '/vendor/chat/previews.js';

export { MEDIA_WORDS } from '/vendor/chat/media-model.js';

// ---- bytes ----------------------------------------------------------------------------------------

function bytesOf(data) {
  if (typeof Uint8Array.fromBase64 === 'function') return Uint8Array.fromBase64(data);
  const s = atob(data), out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
}

/** urlOf(blob): a data: URL of it — the pages' CSP blocks blob:. */
export const urlOf = (blob) => new Promise((ok, no) => { const r = new FileReader(); r.onload = () => ok(String(r.result)); r.onerror = () => no(r.error); r.readAsDataURL(blob); });

/** readImage(img, load, want): the picture with its data — itself when it has it — as a new ToolImage; it keeps img's own fields. */
export async function readImage(img, load, want = {}) {
  if (img.data) return img;
  const { blob, facts } = await fetched(img, load, want);
  const url = await urlOf(blob);
  return { ...img, ...facts, data: url.slice(url.indexOf(',') + 1) };
}

/** imageFrom(blob, more): a fetched file as a ToolImage with its data, or null when its bytes are not an image's. */
export async function imageFrom(blob, more = {}) {
  try { const i = await readImage({ mime: '', bytes: 0, w: 0, h: 0 }, () => blob); return imageOf(i.data) ? { ...i, ...more } : null; } catch { return null; }
}

// ---- <bx-chat-image> --------------------------------------------------------------------------------

const decodes = lane(2), copies = lane(3); // pictures the page holds whole; copies asked of the host
const AGAIN = 4000, TRIES = 3; // ms until a copy the network lost is asked for again, while it is in view; how often
/** What the pictures cost so far (the harness reads it): decodes done, the pixels drawn now. */
export const mediaStats = { decodes: 0, drawn: new Set() };

// near the view: 200px off, in a scroller of its own too (scrollMargin; where a browser lacks it, once it is in view)
const near = typeof IntersectionObserver === 'function' ? new IntersectionObserver((es) => { for (const e of es) e.target.seen(e.isIntersecting); }, { rootMargin: '200px', scrollMargin: '200px' }) : null;

const Base = globalThis.HTMLElement || class {};
class ChatImage extends Base {
  constructor() { super(); this.wanted = false; this.asked = false; this.what = null; this.epoch = 0; this.tries = 0; this.later = 0; }

  get show() { return this.what; }
  set show(v) {
    if (this.what && v && this.what.img === v.img) { this.what = v; return; }
    this.what = v;
    this.epoch++;
    this.tries = 0;
    this.clear();
    if (this.wanted) this.ask();
  }

  connectedCallback() { near?.observe(this); if (!near) this.seen(true); }
  disconnectedCallback() { near?.unobserve(this); this.wanted = false; this.clear(); }

  seen(on) {
    this.wanted = on;
    if (on) this.ask();
    else if (this.clientWidth > 96) this.clear(); // a big one goes; a line's thumbnail is a few KB
  }

  clear() { clearTimeout(this.later); this.canvas?.remove(); if (this.canvas) this.canvas.width = 0; this.canvas = null; mediaStats.drawn.delete(this); delete this.dataset.state; }

  ask() {
    if (this.asked || this.canvas || !this.what || !this.what.img || this.dataset.state) return;
    this.asked = true;
    (this.what.img.data ? decodes : copies).run({ wanted: () => this.wanted, dropped: () => { this.asked = false; }, run: () => this.draw() }); // (scrolled away before its turn: never asked for)
  }

  async draw() {
    const epoch = this.epoch, { img, load } = this.what;
    try {
      const dpr = Math.min(3, globalThis.devicePixelRatio || 1);
      const bw = Math.max(1, this.clientWidth), bh = Math.max(1, this.clientHeight);
      const { blob, facts, step } = img.data ? checked(bytesOf(img.data)) : await copyOf(img, load, widthFor(img, bw, bh, dpr));
      const at = drawnAt(img, bw, bh, facts, step);
      const k = facts.w ? Math.min(1, (at.w * dpr) / facts.w) : 1;
      const bmp = await createImageBitmap(blob, k < 1 ? { resizeWidth: Math.max(1, Math.round(facts.w * k)), resizeHeight: Math.max(1, Math.round(facts.h * k)), resizeQuality: 'medium' } : {});
      mediaStats.decodes++;
      if (epoch !== this.epoch || !this.wanted) { bmp.close(); return; }
      const c = document.createElement('canvas');
      c.width = bmp.width; c.height = bmp.height;
      c.style.width = `${at.w}px`; c.style.height = `${at.h}px`;
      c.getContext('2d').drawImage(bmp, 0, 0);
      bmp.close();
      this.canvas = c;
      this.replaceChildren(c);
      this.dataset.state = 'ok';
      mediaStats.drawn.add(this);
    } catch (e) {
      if (epoch !== this.epoch) return;
      if (e && e.plate) { this.dataset.state = 'plate'; return; } // no smaller copy can be had: the box stays as it is, the large view reads the picture
      if (e && e.again && ++this.tries < TRIES) { this.later = setTimeout(() => { if (this.wanted) this.ask(); }, AGAIN); return; }
      this.dataset.state = 'bad';
      this.dataset.word = (e && e.word) || W.bad; // (a host's own reason: an Error with `word`)
    } finally { this.asked = false; if (epoch !== this.epoch && this.wanted) this.ask(); }
  }
}
if (globalThis.customElements && !customElements.get('bx-chat-image')) customElements.define('bx-chat-image', ChatImage);

// ---- a call's card -------------------------------------------------------------------------------------

/** showsImages(rec): the call showed the agent a picture (one drawn here or not), or named an image file it read. */
export const showsImages = (rec) => !!rec && (callMedia(rec).length > 0 || rec.otherImages > 0);

const loader = (b, ctx) => (ctx.loadImage ? (img, want) => ctx.loadImage(img, b, want) : null);
// (one object per picture while the block stands, so the element is not told of a new one at every draw)
const shown = (b, ctx, img, i) => cached(b, 'image' + i, () => ({ img, load: loader(b, ctx) }));

/** thumbView(b, ctx): what a call's line ends with when it showed a picture: the first one, small, and its size (more: how many). */
export function thumbView(b, ctx) {
  const list = b.rec.images || [];
  if (!list.length) return nothing;
  const s = list.length > 1 ? `${list.length} images` : sizeOf(list[0]);
  return html`<bx-chat-image class="bxc-thumb" role="img" aria-label=${s || 'image'} .show=${shown(b, ctx, list[0], 0)}></bx-chat-image>${s ? html`<span class="bxc-imsize">${s}</span>` : nothing}`;
}

/** standingView(standing): whether the picture is what the agent saw, in a word and a glyph. */
export const standingView = (standing) => (standing === 'seen' ? html`<span class="bxc-seen" data-standing="seen"><bx-icon name="eye"></bx-icon>${W.seen}</span>`
  : html`<span data-standing=${standing}><bx-icon name="info"></bx-icon>${W[standing] || W.path}</span>`);

const TALL = 260; // px: the opened call's picture is at most this tall
// a picture's box: its own shape, never enlarged, at most TALL; its size not known: one box, which stays when the picture is there
const boxOf = (img) => { const w = img.w || 462, h = img.h || TALL, k = Math.min(1, TALL / h); return `width:${Math.max(24, Math.round(w * k)) + 2}px;aspect-ratio:${w} / ${h}`; };

function shotView(b, ctx, img, i, standing) {
  const open = () => (ctx.openImage ? ctx.openImage(b, img) : openMedia({ items: () => callMedia(b.rec).filter((x) => x.img).map((x) => ({ ...x, key: String(x.i), k: b.k, who: ctx.agentName || '', at: b.at || 0 })).reverse(), loadImage: loader(b, ctx) }, { large: true, key: String(i) }));
  return html`<div class="bxc-shot" data-standing=${standing}>
    <button type="button" class="bxc-shotb" style=${boxOf(img)} title=${W.show} aria-label=${W.show} @click=${open}><bx-chat-image .show=${shown(b, ctx, img, i)}></bx-chat-image></button>
    <span class="bxc-imfacts bxc-facts bxc-wrap">${factsOf(img).map((x) => html`<span>${x}</span>`)}${standingView(standing)}</span>
  </div>`;
}

/** imagesView(b, ctx): an opened call's pictures; for a read that reported a path alone, that — and the file as it is now, where the host has a way to it. */
export function imagesView(b, ctx) {
  const list = callMedia(b.rec);
  if (!list.length) return b.rec.otherImages ? html`<div class="bxc-imfacts bxc-facts bxc-wrap" data-standing="other"><span><bx-icon name="info"></bx-icon>${W.other}</span></div>` : nothing;
  if (list[0].img) return html`${list.map((x) => shotView(b, ctx, x.img, x.i, x.standing))}`;
  const now = ctx.imageNow ? ctx.imageNow(b, list[0].path) : null;
  if (now && now.state === 'ok' && now.img) return shotView(b, ctx, now.img, 'now', 'now');
  if (now && now.state === 'none') return html`<div class="bxc-imfacts bxc-facts bxc-wrap" data-standing="path"><span><bx-icon name="info"></bx-icon>${now.note}</span></div>`;
  return html`<div class="bxc-imfacts bxc-facts bxc-wrap" data-standing="path"><span><bx-icon name="info"></bx-icon>${W.pathLong}</span>${!now ? nothing
    : now.state === 'gone' ? html`<span>${now.note || W.gone}</span>` : html`<span>${now.state === 'loading' ? W.loading : html`<button type="button" class="bxc-more" data-now @click=${() => now.open()}>${W.open}</button>`}</span>`}</div>`;
}

// ---- the pop-ups ----------------------------------------------------------------------------------------

let view = null;
/**
 * openMedia(src, opts): the pop-up — Recent media, or (opts.large) the
 * image opts.key large, the others beside it. → a handle at once: {close(),
 * update()} (update: src's items changed). src: media-view.js.
 */
export function openMedia(src, opts = {}) {
  let handle = null, closed = false;
  (view ||= import('/vendor/chat/media-view.js')).then((m) => { if (!closed) handle = m.openMediaView(src, opts); }, () => { view = null; });
  return { close() { closed = true; handle?.close(); }, update() { handle?.update(); }, get open() { return !closed && (!handle || handle.open); } };
}
