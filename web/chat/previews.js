/**
 * chat/previews.js — small copies of pictures a host keeps
 * (/vendor/chat/previews.js, chat kit revision 15, D417). A transcript, a
 * gallery and the first moment of the large view draw a picture far smaller
 * than it is: what they ask the host for (ChatCtx.loadImage, `want.w`) is a
 * copy that wide, never the picture. On a phone's link a screenshot is
 * megabytes and its copy ten to forty KB.
 *
 *   widthFor(img, bw, bh, scale, max)  how wide a copy to ask for, to draw
 *                       img in a box of bw × bh CSS pixels: one of STEPS (the
 *                       widths xbind scales to, so one copy serves every box
 *                       of about its size)
 *   drawnAt(img, bw, bh, facts, asked)  where a picture is drawn in its box
 *   copyOf(img, load, w)   → Promise<{blob, facts}>: that copy, held or
 *                       asked for — once, however many ask at a time
 *   heldCopy(img)       the widest copy held of it, or null: at once
 *   fetched(img, load, want)  the bytes a host answered, checked: they are
 *                       a picture's, and of the type they say
 *   lane(n)             work n at a time; what is not wanted any more when
 *                       its turn comes is dropped
 *   copies              the cache: HELD bytes in memory, the ones looked at
 *                       last; by the picture's name (nameOfPicture), so a
 *                       page of a log let go and read again finds them
 *
 * No lit, no DOM.
 */
import { MEDIA_WORDS as W, HEAD_BYTES, sniff } from './media-model.js';

/** The widths copies come in (GET …/image?w=: xbind scales to the next of these). */
export const STEPS = Object.freeze([64, 128, 256, 512, 1024, 2048]);
/** The widest copy drawn anywhere but in the large view: past it a screenshot's copy is over 100 KB. */
export const PREVIEW = 512;
/** Bytes of copies kept in memory. */
export const HELD = 8 << 20;
const NEAR = 0.7; // a step this near under the pixels there are will do: the next one weighs three times as much

/** stepFor(px, max): the step a copy drawn px pixels wide is asked at, never past max. */
export const stepFor = (px, max = PREVIEW) => STEPS.find((s) => s >= max || s >= px * NEAR) || STEPS[STEPS.length - 1];

/** widthFor(img, bw, bh, scale, max): the step for img, fitted into bw × bh CSS pixels on a display of this scale (at most 2 counts). */
export function widthFor(img, bw, bh, scale = 1, max = PREVIEW) {
  const w = img.w && img.h ? Math.min(img.w, bw, (bh * img.w) / img.h) : bw;
  if (w === img.w && w <= max) return STEPS.find((s) => s >= w); // a small picture at its own size: all of it
  return stepFor(Math.max(1, w * Math.min(2, scale || 1)), max);
}

/** drawnAt(img, bw, bh, facts, asked): the CSS pixels a picture takes in a box: its shape, never enlarged past its own size (a copy as wide as it was asked for says nothing of that size: it fills the box). */
export function drawnAt(img, bw, bh, facts, asked = 0) {
  const own = img.w && img.h ? img : facts;
  if (!own.w || !own.h) return { w: bw, h: bh };
  const k = Math.min(bw / own.w, bh / own.h, own === img || facts.w < asked || !asked ? 1 : Infinity);
  return { w: own.w * k, h: own.h * k };
}

let made = 0;
const ids = new WeakMap();
/** nameOfPicture(img): what a copy of it is kept under: its place in a session's log, or its file's version; one without either is known while its object stands. */
export function nameOfPicture(img) {
  if (img.ref) return `${img.from || ''}/${img.ref}`;
  if (img.path && img.version > 0 && img.run) return `${img.run}:${img.path}@${img.version}${img.sha || ''}`;
  if (!ids.has(img)) ids.set(img, `#${++made}`);
  return ids.get(img);
}

/** Copies held, the ones asked for longest ago let go past `max` bytes. */
export class Copies {
  constructor(max = HELD) { this.max = max; this.size = 0; this.map = new Map(); } // 'name|step' → {blob, facts}, oldest first

  put(img, step, copy) {
    const k = `${nameOfPicture(img)}|${step}`;
    this.drop(k);
    this.map.set(k, copy);
    this.size += copy.blob.size;
    for (const old of this.map.keys()) { if (this.size <= this.max || old === k) break; this.drop(old); }
  }

  drop(k) { const c = this.map.get(k); if (c) { this.map.delete(k); this.size -= c.blob.size; } }

  // the copy held at this step or, of the steps `steps`, the first there is
  at(img, steps) {
    const name = nameOfPicture(img);
    for (const s of steps) {
      const k = `${name}|${s}`, c = this.map.get(k);
      if (c) { this.map.delete(k); this.map.set(k, c); return { ...c, step: s }; }
    }
    return null;
  }

  clear() { this.map.clear(); this.size = 0; }
}
export const copies = new Copies();

/** heldCopy(img): the widest copy of it held ({blob, facts, step}), or null. */
export const heldCopy = (img) => copies.at(img, [...STEPS].reverse());

const flying = new Map(); // 'name|step' → the copy on its way
/** copyOf(img, load, step): a copy at least that wide, held or asked for; of a picture that can't be had any more, a narrower one held. */
export function copyOf(img, load, step) {
  const held = copies.at(img, STEPS.filter((s) => s >= step));
  if (held) return Promise.resolve(held);
  const k = `${nameOfPicture(img)}|${step}`;
  let p = flying.get(k);
  if (!p) flying.set(k, (p = fetched(img, load, { w: step }).then((c) => { copies.put(img, step, c); return { ...c, step }; }, (e) => { const less = heldCopy(img); if (less && !e?.again) return less; throw e; }).finally(() => flying.delete(k))));
  return p;
}

/** fetched(img, load, want): what the host's loader answered as {blob, facts: {mime, w, h, bytes}}; it fails for what is not one of the four types. */
export async function fetched(img, load, want = {}) {
  if (typeof load !== 'function') throw new Error(W.bad);
  const got = await load(img, want);
  return checked(new Uint8Array(got && typeof got.arrayBuffer === 'function' ? await got.arrayBuffer() : got));
}

/** checked(bytes): bytes as a Blob of the type they are, and their facts. */
export function checked(bytes) {
  const t = sniff(bytes.subarray(0, HEAD_BYTES));
  if (!t) throw new Error(W.bad);
  return { blob: new Blob([bytes], { type: t.mime }), facts: { mime: t.mime, w: t.w, h: t.h, bytes: bytes.length } };
}

/** lane(n): run(job) starts job.run() when one of n places is free — unless job.wanted() says no by then, and job.dropped() is called instead. */
export function lane(n) {
  const queue = [];
  let running = 0;
  const next = () => {
    while (running < n && queue.length) {
      const job = queue.shift();
      if (!job.wanted()) { job.dropped?.(); continue; }
      running++;
      Promise.resolve().then(() => job.run()).catch(() => {}).finally(() => { running--; next(); });
    }
  };
  return { run(job) { queue.push(job); next(); }, get waiting() { return queue.length; } };
}
