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
 *   loadImage(img, {w?}) a picture's bytes, where it has no data (w: a copy at
 *                  least this wide will do)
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
 */
import { html, render, nothing, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { mediaViewCssText } from '/vendor/chat/media-css.js';
import { MEDIA_WORDS as W, counts, factsOf, timeText, dataURL } from '/vendor/chat/media-model.js';
import { readImage, standingView } from '/vendor/chat/media.js';

let current = null;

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
  let pic = null; // the large picture: {item, img} once read, or {item, bad}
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
    cur = it;
    const img = imgOf(it);
    pic = img && img.data ? { item: it, img } : { item: it, img: null };
    drawLarge();
    if (!pic.img && img) {
      const mine = pic;
      readImage(img, src.loadImage).then((x) => { mine.img = x; }, (e) => { mine.bad = (e && e.word) || W.bad; }).then(() => { if (!closed && pic === mine) drawLarge(); });
    }
  }
  const go = (d) => { const { list, i } = place(); const to = list[i + d]; if (to) { actual = false; turn(to); } };
  function drawLarge() {
    const { list, i } = place();
    const it = cur, img = pic.img;
    render(html`<div class="hd"><b class="ti" title=${it.path}>${it.name}</b>${i >= 0 && list.length > 1 ? html`<span class="meta" data-place>${W.of(i + 1, list.length)}</span>` : nothing}
        <span class="sp"></span><button type="button" class="x" aria-label=${W.close} title=${W.close} @click=${() => shut(big)}><bx-icon name="xmark"></bx-icon></button></div>
      <div class="bd ${actual ? 'act' : ''}" tabindex="0"><div class="stage">${img ? html`<img alt=${it.name} decoding="async" .src=${dataURL(img)} width=${img.w || nothing} height=${img.h || nothing} style="height:${actual ? '' : 'auto'};width:${actual ? '' : 'auto'}">`
        : html`<span class="wait">${pic.bad || W.loading}</span>`}</div></div>
      <div class="ft">${list.length > 1 ? html`<button type="button" data-newer ?disabled=${i <= 0} @click=${() => go(-1)}><bx-icon name="chevron-left"></bx-icon>${W.newerImage}</button>
          <button type="button" data-elder ?disabled=${i < 0 || i >= list.length - 1} @click=${() => go(1)}>${W.olderImage}<bx-icon name="chevron-right"></bx-icon></button>` : nothing}
        ${facts([...factsOf(img || imgOf(it)), W.readBy(timeText(it.at), it.who), pic.bad ? '' : standingView(standingOf(it))])}
        <span class="sp"></span>
        <button type="button" data-actual aria-pressed=${String(actual)} ?disabled=${!img} @click=${() => { actual = !actual; drawLarge(); }}>${actual ? W.fit : W.actual}</button>
        ${src.goTo ? html`<button type="button" data-goto @click=${() => { close(false); src.goTo(it); }}>${W.goTo}</button>` : nothing}</div>`, big);
  }
  big.addEventListener('keydown', (e) => {
    if (actual || e.metaKey || e.ctrlKey || e.altKey) return; // (at its actual size the arrows scroll)
    if (e.key === 'ArrowLeft') { e.preventDefault(); go(-1); } else if (e.key === 'ArrowRight') { e.preventDefault(); go(1); }
  });

  // ---- open and close ----
  function shut(d) {
    if (d === big && gal.open) { big.close(); cur = pic = null; render(nothing, big); if (back && back.isConnected) back.focus({ preventScroll: true }); return; }
    close();
  }
  function close(refocus = true) {
    if (closed) return;
    closed = true;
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
    update() { if (closed) return; if (gal.open) drawGallery(); if (big.open && cur) { if (!imgOf(cur)) turn(cur); else drawLarge(); } },
    get open() { return !closed; },
    el: root,
  };
  current = handle;
  if (o.large) openLarge(items().find((x) => x.key === o.key) || items()[0]);
  else { drawGallery(); gal.showModal(); (gal.querySelector('.it button') || gal.querySelector('.bd')).focus({ preventScroll: true }); }
  return handle;
}
