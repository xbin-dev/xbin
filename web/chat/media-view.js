/**
 * chat/media-view.js — the pop-ups of the images an agent read
 * (/vendor/chat/media-view.js, chat kit revision 12, D398): Recent media, a
 * gallery newest first, and one image large. /vendor/chat/media.js
 * openMedia loads it when it is first asked for.
 *
 *   openMediaView(src, {large, key, from, onClose, doc}) → {close(), update(), open}
 *
 * src is the host's, read again at every update():
 *   items()        the gallery's items, newest first (media-model.js mediaOf)
 *   loadImage(img, {w?, signal?}) a picture's bytes, where it has no data (w: a
 *                  copy about this wide will do; signal: the person went on to
 *                  another before it came)
 *   now(item)      a 'path' item's file as it is now, as ChatCtx.imageNow
 *                  answers it (null: no way to it)
 *   goTo(item)     show the call in the transcript (the pop-ups close first);
 *                  left out, no such button
 *   older()        {can, busy, load()}: older events not loaded, and their
 *                  loading (null: everything is here)
 *   note()         a line under the gallery ('' none)
 *
 * Each is a modal <dialog> in one shadow root on the document's body, as
 * Show Pretty's is: Esc, Close and a click outside close the top one; the
 * large view opened from the gallery goes back to it. ← is newer and → older
 * there, as its buttons lie. An item in view stays in view whatever the
 * host's list does meanwhile.
 *
 * The large view is the one place that reads a picture itself (D417). Its box
 * is there at once, from w and h; in it what the gallery or the card already
 * holds, enlarged; then the picture, in its place, the working mark over it
 * while it is on its way. Going on to the next one gives up the one before.
 */
import { html, render, nothing, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { mediaViewCssText } from '/vendor/chat/media-css.js';
import { MEDIA_WORDS as W, counts, factsOf, timeText, dataURL } from '/vendor/chat/media-model.js';
import { readImage, standingView, urlOf } from '/vendor/chat/media.js';
import { copyOf, heldCopy, widthFor } from '/vendor/chat/previews.js';

const SHARP = 1024; // the widest copy read before a large picture itself: on a slow link it is there seconds earlier
const HEAVY = 256 << 10, LIGHT = 32 << 10; // …and only before one this heavy; before a light one not even the first copy: it is there as soon itself

let current = null;
const BLANK = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw=='; // nothing drawn yet: the box is the picture's all the same

export function openMediaView(src, o = {}) {
  current?.close();
  const doc = o.doc || globalThis.document;
  const from = o.from || null;
  const host = doc.createElement('div');
  host.setAttribute('data-bx-media', '');
  const root = host.attachShadow({ mode: 'open' });
  const style = doc.createElement('style');
  style.textContent = mediaViewCssText;
  const bars = doc.createElement('style');
  import('/vendor/bx-scroll.js').then((m) => { bars.textContent = m.scrollCssText || ''; }, () => { });
  const gal = doc.createElement('dialog'), big = doc.createElement('dialog');
  gal.className = 'gallery'; big.className = 'large';
  gal.setAttribute('aria-label', W.button);
  root.append(style, bars, gal, big);
  doc.body.append(host);

  let filter = 'all', closed = false, cur = null, actual = false;
  let pic = null; // what the large view draws: {item, img: its size and facts, url: what is drawn of it ('' nothing yet), whole: that is the picture itself, bad}
  let leave = null; // gives up the picture on its way
  const items = () => src.items() || [];
  const shows = new WeakMap(); // an image → what its element is given (one object while it stands)
  const showOf = (img) => { let s = shows.get(img); if (!s) shows.set(img, (s = { img, load: src.loadImage || null })); return s; };
  // a path's item as its file is now, once the person asked for it
  const now = (it) => (it.standing === 'path' && src.now ? src.now(it) : null);
  const imgOf = (it) => it.img || (now(it)?.state === 'ok' ? now(it).img : null);
  const standingOf = (it) => (it.standing === 'path' && imgOf(it) ? 'now' : it.standing);

  const facts = (list, cls = '') => html`<span class="bx-facts wrap facts ${cls}">${list.filter((x) => x && x !== nothing).map((x) => (typeof x === 'string' ? html`<span>${x}</span>` : x))}</span>`;

  // ---- the gallery ----
  const nothingToShow = (it) => {
    const n = now(it);
    if (n && n.state === 'none') return html`<div class="pic none" data-standing="path"><span>${n.note}</span></div>`;
    return html`<div class="pic none" data-standing="path"><span>${W.path}</span>${!n ? nothing : n.state === 'gone' ? html`<span>${n.note || W.gone}</span>`
      : n.state === 'loading' ? html`<span>${W.loading}</span>` : html`<button type="button" class="link" data-now @click=${() => n.open()}>${W.open}</button>`}</div>`;
  };
  const tile = (it) => {
    const img = imgOf(it);
    return html`<div class="it" data-key=${it.key} data-standing=${standingOf(it)}>
      ${img ? html`<button type="button" class="pic" title=${it.path} aria-label=${it.name} @click=${(e) => openLarge(it, e.currentTarget)}><bx-chat-image .show=${showOf(img)}></bx-chat-image></button>` : nothingToShow(it)}
      <span class="nm" title=${it.path}>${it.name}</span>
      ${facts([it.who, timeText(it.at), standingOf(it) === 'now' ? standingView('now') : ''])}</div>`;
  };
  const drawGallery = () => {
    const all = items(), n = counts(all), both = n.own > 0 && n.sub > 0;
    if (!both) filter = 'all';
    const list = filter === 'own' ? all.filter((x) => !x.sub) : filter === 'sub' ? all.filter((x) => x.sub) : all;
    const seg = (id, word, c) => html`<button type="button" data-filter=${id} aria-pressed=${String(filter === id)} @click=${() => { filter = id; drawGallery(); }}>${word} ${c}</button>`;
    const old = src.older ? src.older() : null, note = src.note ? src.note() : '';
    render(html`<div class="hd"><b class="ti">${W.button}</b>
        ${both ? html`<div class="seg" role="group" aria-label="Whose">${seg('all', W.all, n.all)}${seg('own', W.own, n.own)}${seg('sub', W.sub, n.sub)}</div>` : html`<span class="meta" data-count>${n.all}</span>`}
        <span class="sp"></span><button type="button" class="x" aria-label=${W.close} title=${W.close} @click=${() => shut(gal)}><bx-icon name="xmark"></bx-icon></button></div>
      <div class="bd" tabindex="-1">${list.length ? html`<div class="grid">${repeat(list, (x) => x.key, tile)}</div>` : html`<div class="empty">${W.noneHere}</div>`}</div>
      <div class="ft">${old && (old.can || old.busy) ? html`<span class="meta">${W.notAll}</span><button type="button" data-older ?disabled=${old.busy} @click=${() => old.load()}>${old.busy ? W.loading : W.older}</button>` : nothing}${note ? html`<span class="meta">${note}</span>` : nothing}</div>`, gal);
  };
  // arrows walk the grid's pictures
  gal.addEventListener('keydown', (e) => {
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: 0, ArrowDown: 0 }[e.key];
    if (step === undefined) return;
    const all = [...gal.querySelectorAll('.it button')], at = all.indexOf(root.activeElement);
    if (at < 0) return;
    const cols = Math.max(1, getComputedStyle(gal.querySelector('.grid')).gridTemplateColumns.split(' ').length);
    const to = all[at + (step || (e.key === 'ArrowUp' ? -cols : cols))];
    if (to) { e.preventDefault(); to.focus(); to.scrollIntoView({ block: 'nearest' }); }
  });

  // ---- one, large ----
  const drawable = () => items().filter((x) => imgOf(x) || (cur && x.key === cur.key));
  const place = () => { const list = drawable(); return { list, i: list.findIndex((x) => x.key === cur.key) }; };
  let back = null; // what had the focus before the large view
  function openLarge(it, el = null) {
    if (!it) return;
    back = el;
    actual = false;
    turn(it);
    if (!big.open) { big.showModal(); big.querySelector('.bd').focus({ preventScroll: true }); }
  }
  function turn(it) {
    leave?.();
    cur = it;
    const img = imgOf(it);
    pic = { item: it, img, url: img && img.data ? dataURL(img) : '', whole: !!(img && img.data), bad: '' };
    drawLarge();
    if (img && !pic.whole) read(pic);
  }
  // what is held of it at once, a copy as sharp as the view where the picture is heavy, the picture itself
  async function read(mine) {
    const { img } = mine, load = src.loadImage, off = new AbortController();
    leave = () => off.abort();
    const on = () => !closed && pic === mine;
    const show = async (url, more) => { await decoded(url); if (on()) { Object.assign(mine, { url }, more); drawLarge(); } };
    const held = heldCopy(img), over = (n) => !img.bytes || img.bytes > n;
    await null; // (the view is up: it has a size)
    try {
      if (held) await show(await urlOf(held.blob));
      const bd = big.querySelector('.bd'), want = widthFor(img, bd.clientWidth, bd.clientHeight, globalThis.devicePixelRatio, SHARP);
      if (held ? held.step < want / 2 && over(HEAVY) : over(LIGHT)) await show(await urlOf((await copyOf(img, load, want)).blob));
    } catch { /* no copy of it: the picture itself says why, if it can't be had either */ }
    if (!on()) return;
    try {
      const whole = await patient(() => readImage(img, load, { signal: off.signal }), on);
      await show(dataURL(whole), { img: whole, whole: true });
    } catch (e) { if (on()) { mine.bad = (e && e.word) || W.bad; drawLarge(); } }
    if (on()) beside();
  }
  // asked twice more where the host says that is worth it
  async function patient(ask, on) {
    for (let n = 1; ; n++) {
      try { return await ask(); } catch (e) { if (!e?.again || n === 3 || !on()) throw e; }
      await new Promise((r) => { setTimeout(r, 1500); });
      if (!on()) throw new Error('left');
    }
  }
  // decoded before it takes the other's place: nothing blinks
  const decoded = async (url) => { const i = new Image(); i.src = url; try { await i.decode(); } catch { /* said by the element that draws it */ } };
  // the ones beside it, as copies: Newer and Older draw at once
  function beside() {
    const { list, i } = place();
    for (const it of [list[i + 1], list[i - 1]]) { const img = it && imgOf(it); if (img && !img.data && !heldCopy(img)) copyOf(img, src.loadImage, widthFor(img, 1e4, 1e4)).catch(() => { }); }
  }
  const go = (d) => { const { list, i } = place(); const to = list[i + d]; if (to) { actual = false; turn(to); } };
  function drawLarge() {
    const { list, i } = place();
    const it = cur, img = pic.img, sized = !!img && img.w > 0 && img.h > 0, busy = !!img && !pic.whole && !pic.bad;
    render(html`<div class="hd"><b class="ti" title=${it.path}>${it.name}</b>${i >= 0 && list.length > 1 ? html`<span class="meta" data-place>${W.of(i + 1, list.length)}</span>` : nothing}
        ${busy ? html`<span class="meta" role="status" data-loading>${W.loading}</span>` : nothing}
        <span class="sp"></span><button type="button" class="x" aria-label=${W.close} title=${W.close} @click=${() => shut(big)}><bx-icon name="xmark"></bx-icon></button></div>
      <div class="vw ${busy ? 'bx-working' : ''}" aria-busy=${String(busy)}><div class="bd ${actual ? 'act' : ''}" tabindex="0"><div class="stage" style=${sized ? `--iw:${img.w};--ih:${img.h}` : nothing}>
        ${img && (pic.url || !pic.bad) ? html`<img class=${sized ? '' : 'any'} data-whole=${String(pic.whole)} alt=${pic.url ? it.name : ''} decoding="sync" .src=${pic.url || BLANK}>` : html`<span class="wait">${pic.bad || W.loading}</span>`}</div></div></div>
      <div class="ft">${list.length > 1 ? html`<button type="button" data-newer ?disabled=${i <= 0} @click=${() => go(-1)}><bx-icon name="chevron-left"></bx-icon>${W.newerImage}</button>
          <button type="button" data-elder ?disabled=${i < 0 || i >= list.length - 1} @click=${() => go(1)}>${W.olderImage}<bx-icon name="chevron-right"></bx-icon></button>` : nothing}
        ${facts([...factsOf(img), W.readBy(timeText(it.at), it.who), pic.bad ? (pic.url ? html`<span class="err" data-bad>${pic.bad}</span>` : '') : standingView(standingOf(it))])}
        <span class="sp"></span>
        <button type="button" data-actual aria-pressed=${String(actual)} ?disabled=${!sized} @click=${() => { actual = !actual; drawLarge(); }}>${actual ? W.fit : W.actual}</button>
        ${src.goTo ? html`<button type="button" data-goto @click=${() => { close(false); src.goTo(it); }}>${W.goTo}</button>` : nothing}</div>`, big);
  }
  big.addEventListener('keydown', (e) => {
    if (actual || e.metaKey || e.ctrlKey || e.altKey) return; // (at its actual size the arrows scroll)
    if (e.key === 'ArrowLeft') { e.preventDefault(); go(-1); } else if (e.key === 'ArrowRight') { e.preventDefault(); go(1); }
  });

  // ---- open and close ----
  function shut(d) {
    if (d === big && gal.open) { leave?.(); big.close(); cur = pic = null; render(nothing, big); if (back && back.isConnected) back.focus({ preventScroll: true }); return; }
    close();
  }
  function close(refocus = true) {
    if (closed) return;
    closed = true;
    leave?.();
    for (const d of [big, gal]) { try { if (d.open) d.close(); } catch { /* gone */ } render(nothing, d); }
    host.remove();
    if (current === handle) current = null;
    if (refocus && from && from.isConnected && typeof from.focus === 'function') from.focus({ preventScroll: true });
    o.onClose?.();
  }
  for (const d of [gal, big]) {
    d.addEventListener('cancel', (e) => { e.preventDefault(); shut(d); });
    d.addEventListener('keydown', (e) => { e.stopPropagation(); if (e.key === 'Escape') { e.preventDefault(); shut(d); } }); // the host's own keys are not for while it is up
    d.addEventListener('click', (e) => { if (e.target !== d) return; const r = d.getBoundingClientRect(); if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) shut(d); });
  }
  const handle = {
    close: () => close(),
    update() { if (closed) return; if (gal.open) drawGallery(); if (big.open && cur) { if (!pic.img) turn(cur); else drawLarge(); } },
    get open() { return !closed; },
    el: root,
  };
  current = handle;
  if (o.large) openLarge(items().find((x) => x.key === o.key) || items()[0]);
  else { drawGallery(); gal.showModal(); (gal.querySelector('.it button') || gal.querySelector('.bd')).focus({ preventScroll: true }); }
  return handle;
}
