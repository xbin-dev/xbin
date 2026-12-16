/**
 * trace/gl/overlay.js — labels over a drawing (/vendor/trace/gl/overlay.js):
 * DOM text in the UI's own fonts and tokens, placed where world points land
 * on screen, the most important first and none on top of another. A view
 * gives it items; each frame it is given a projection.
 *
 *   const labels = createLabels(stage);
 *   labels.set([{ p: [x, y, z], text: 'call 12', cls: 'tick', prio: 1, anchor: 'c' }]);
 *   labels.place((p) => renderer.project(p), w, h);
 *
 * An item: `p` a world point (or a screen point when the projection is the
 * identity), `text`, `cls` (a class of the view's stylesheet: what it looks
 * like), `prio` (higher wins a place), `anchor` l | c | r (which side of the
 * point the text sits on), `dx`/`dy` an offset in CSS px, `always` (placed
 * even when it overlaps).
 */

export function createLabels(host) {
  const doc = host.ownerDocument;
  const layer = doc.createElement('div');
  layer.className = 'tgl-labels';
  layer.setAttribute('aria-hidden', 'true'); // the view says what matters in words elsewhere
  host.appendChild(layer);
  const pool = [];
  const widths = new Map();
  let items = [];

  /** The width of one character of a class, measured once. */
  function charW(cls) {
    let w = widths.get(cls);
    if (w) return w;
    const s = doc.createElement('span');
    s.className = cls;
    s.textContent = 'abcdefghij0123456789';
    layer.appendChild(s);
    w = Math.max(4, s.getBoundingClientRect().width / 20 || 7);
    s.remove();
    widths.set(cls, w);
    return w;
  }

  return {
    el: layer,
    set(list) { items = list.slice().sort((a, b) => (b.prio || 0) - (a.prio || 0)); },
    /** Place the items for a projection p → [x, y, depth] | null on a w × h stage. */
    place(project, w, h) {
      const boxes = [];
      let used = 0;
      for (const it of items) {
        const s = project(it.p);
        if (!s || s[2] < 0 || s[2] > 1) continue;
        const cls = it.cls || 'tick';
        const tw = it.text.length * charW(cls) + 4, th = 16;
        let x = s[0] + (it.dx || 0), y = s[1] + (it.dy || 0) - th / 2;
        if (it.anchor === 'c') x -= tw / 2; else if (it.anchor === 'r') x -= tw;
        if (x + tw < 0 || y + th < 0 || x > w || y > h) continue;
        x = Math.max(2, Math.min(w - tw - 2, x)); // a label near an edge slides inside rather than being cut
        if (!it.always && boxes.some((b) => x < b[2] && x + tw > b[0] && y < b[3] && y + th > b[1])) continue;
        boxes.push([x - 2, y, x + tw + 2, y + th]);
        let span = pool[used];
        if (!span) { span = doc.createElement('span'); layer.appendChild(span); pool.push(span); }
        if (span.textContent !== it.text) span.textContent = it.text;
        if (span.className !== cls) { span.className = cls; }
        span.hidden = false;
        span.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px)`;
        used++;
      }
      for (let i = used; i < pool.length; i++) pool[i].hidden = true;
      return used;
    },
    clear() { items = []; for (const s of pool) s.hidden = true; },
    destroy() { layer.remove(); },
  };
}
