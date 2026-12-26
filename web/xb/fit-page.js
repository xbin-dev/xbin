/**
 * xb/fit-page.js — a `canvas` with `fit` (rev 3, D419): how tall its page is,
 * and how much a page wider than the island is scaled down.
 *
 * The one function both renderers run: the app from a content world of its
 * own inside the island (XbinCore's CanvasFit.source is this function's text,
 * held equal by native/tools/canvas-parity.test.mjs), the reference from
 * outside into its same-origin frame. The page's own scripts stay off.
 *
 * The page is laid out at the island's width. What is wider (a table of 600)
 * is scaled down whole, to a third at most, without laying it out again — so
 * `width:100%` and a padding can't chase each other. The height never follows
 * the island's own: `height:100%` on the page's root goes, 100vh is `unit`
 * (the canvas's `height`) and nothing as a least height, and what still grows because the island did (a
 * media query on the height) is followed three times and then left, with
 * `scroll` true. A height that keeps changing by itself (an animation) stays
 * at its tallest after a few turns.
 */
// fit-page:begin
export function fitPage(win, unit, report) {
  const d = win.document, root = d.documentElement;
  const VH = /(-?\d*\.?\d+)[sld]?v(h|b|min|max)\b/gi, SKIP = /url\([^)]*\)|"[^"]*"|'[^']*'/gi;
  let shown = 0, scale = 1, scrolls = false, w0 = 0, h0 = 0, was = '', cause = true, echoes = 0, tired = 0, shrinks = 0, held = false, due = 0, wait = 0, waited = 0, zoom = 0;
  const size = (all, n, u) => {
    const w = win.innerWidth, of = { h: unit, b: unit, min: Math.min(w, unit), max: Math.max(w, unit) }[u.toLowerCase()];
    return Math.round(n * of) / 100 + 'px';
  };
  const pinned = (css) => {
    const kept = [];
    return css.replace(SKIP, (s) => '\u0001' + (kept.push(s) - 1) + '\u0002').replace(VH, size)
      .replace(/\u0001(\d+)\u0002/g, (s, i) => kept[i]);
  };
  const pinStyle = (style) => {
    if (style.minHeight.search(VH) >= 0) style.setProperty('min-height', '0', style.getPropertyPriority('min-height'));
    const css = style.cssText, to = css.search(VH) < 0 ? css : pinned(css);
    if (to !== css) style.cssText = to;
  };
  const pinRules = (rules) => {
    for (const r of rules) {
      if (r.style) pinStyle(r.style);
      if (r.cssRules) pinRules(r.cssRules);
    }
  };
  const pin = () => {
    for (const s of d.styleSheets) { try { pinRules(s.cssRules); } catch (e) { /* another origin's */ } }
    for (const e of d.querySelectorAll('[style*="v"]')) pinStyle(e.style);
    for (const e of [root, d.body]) {
      if (!e) continue;
      e.style.setProperty('height', 'auto', 'important');
      e.style.setProperty('min-height', '0', 'important');
      e.style.setProperty('max-height', 'none', 'important');
    }
  };
  const scaled = (z) => {
    if (z >= 1) return;
    root.style.setProperty('transform-origin', win.getComputedStyle(d.body).direction === 'rtl' ? '100% 0' : '0 0', 'important');
    root.style.setProperty('transform', 'scale(' + z + ')', 'important');
  };
  // As the island takes another size (a phone is turned) an engine says the window's numbers of one moment and the page's of
  // another. Such a reading is of no page there ever was and is not taken. Another width is a reason to look again (`cause`),
  // another height alone is not. Where they never agree (a scroll bar that takes room) they are taken after half a second.
  const mixed = (w, h, across) => {
    const cw = root.clientWidth || w, z = w / cw, wide = Math.min(Math.abs(across - w), Math.abs(across - cw)) > z + 1;
    if (d.compatMode === 'BackCompat' || (!wide && Math.abs(root.clientHeight * z - h) <= z + 1)) { waited = 0; zoom = z; return false; }
    if (waited > 30) return false;
    if (wide || Math.abs(cw * zoom - w) > zoom + 1) cause = true;
    if (!wait) wait = setTimeout(() => { wait = 0; waited++; measure(); }, 16);
    return true;
  };
  const measure = () => {
    due = 0;
    const body = d.body, w = win.innerWidth, h = win.innerHeight;
    if (!body || w < 1) return;
    if (w !== w0) { cause = true; tired = 0; waited = 0; w0 = w; }
    root.style.removeProperty('transform');
    // (a zoom on the page: some engines give its boxes in the page's units, some in the island's)
    const probe = d.createElement('div');
    probe.setAttribute('style', 'all:initial;position:fixed;left:0;right:0;top:0;height:0;visibility:hidden');
    root.appendChild(probe);
    const across = probe.getBoundingClientRect().width || w, k = w / across;
    probe.remove();
    if (mixed(w, h, across)) { scaled(scale); return; }
    const need = Math.max(root.scrollWidth / (root.clientWidth || w), 1) * w;
    const z = need > w + 1 ? Math.max(1 / 3, w / need) : 1;
    const own = (root.getBoundingClientRect().bottom + win.scrollY) * k;
    const over = root.scrollHeight > root.clientHeight + 1 ? root.scrollHeight / (root.clientHeight || 1) * h : 0;
    scaled(z);
    const natural = Math.ceil(Math.max(own, over) - 0.05), now = natural + ' ' + Math.round(need) + ' ' + w;
    // (nothing new; but what was held back may stand once something came: a picture is laid out before it says so.
    // A page held back three times waits for the last of it, the window's own load.)
    if (cause) { shrinks = 0; if (tired < 3) echoes = 0; }
    if (now === was && !(cause && held && tired < 3)) { cause = false; return; }
    // The page is of another height at another height of the island, and nothing came: the island's own doing. The
    // island's height is noted with the page's, not whenever it is looked at: an engine lays out for the new one later.
    const echo = !cause && h !== h0;
    h0 = h;
    was = now;
    let tall = Math.max(1, Math.ceil(natural * z - 0.05)), cut = false;
    held = false;
    if (echo && tall !== shown) {
      cut = tall > shown && ++echoes > 3;
      if (cut) tired++;
      if (cut || tall < shown) { tall = shown; held = true; }
    } else if (!cause && tall < shown && ++shrinks > 6) { tall = shown; held = true; }
    cause = false;
    const scroll = cut || (scrolls && echo) || need * z > w + 1;
    if (tall === shown && z === scale && scroll === scrolls) return;
    shown = tall; scale = z; scrolls = scroll;
    report({ height: tall, width: w, scale: z, scroll });
  };
  const soon = () => { if (!due) due = setTimeout(measure, 0); };
  const changed = () => { cause = true; soon(); };
  pin();
  measure();
  const ro = new ResizeObserver(measure);
  ro.observe(root);
  if (d.body) {
    ro.observe(d.body);
    // a page's own scripts at work (the probe above is outside of the body)
    new MutationObserver(changed).observe(d.body, { childList: true, subtree: true, characterData: true, attributes: true });
  }
  win.addEventListener('resize', soon);
  // (a style sheet of the page says it loaded, at any moment, and brings nothing: it was there as the page was read)
  const came = (e) => { if (e?.target?.nodeName !== 'STYLE') changed(); };
  for (const t of ['load', 'error', 'click', 'toggle']) d.addEventListener(t, came, true);
  win.addEventListener('load', () => { pin(); tired = 0; changed(); });
  return { measure, stop: () => ro.disconnect() };
}
// fit-page:end
