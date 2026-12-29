// sheet-keys.js — getting about in a sheet (sheet-view.js, D442): the keys a
// spreadsheet has, the pointer and a finger. ↑ ↓ ← →, Page Up and Down, Home
// and End go from cell to cell, with Ctrl/⌘ to the first and the last; Shift,
// or a drag, makes a range, a letter takes its column, a number its row.
//
//   makeKeys(v) → {key, hold, down, move, up, stop()}   the grid's handlers
//
// What is under the pointer is told by where it is, not by what is drawn there:
// a text that runs on over its neighbours isn't them, and a drag goes on past
// the grid's edges, which scrolls it.
import { leap, over, step } from './model/sheet.js';
import { HEAD, MORE, sight } from './sheet-draw.js';

export function makeKeys(v) {
  // lid: how much of row r's own part of the grid what stays under the letters lies over: a row of headings that stays once
  // it is reached does so for the rows after it, not for those before
  const lid = (s, r) => (s.head ? (r > s.head ? v.cur().rows.size(s.head) : 0) : s.froze);

  // reveal: scrolled just as far as it takes to see the cell; one larger than the grid from its beginning. What is
  // frozen is in sight wherever the rest is: that goes to its own beginning when one goes there (was: where one was).
  // With the last one comes what is said after it, that there are more
  function reveal(r, c, was) {
    const b = v.cur(), s = b.view, near = (ax, i, i0, at, still, all, more) => {
      const from = ax.start(i), to = from + ax.size(i) + (more && i === step(ax, ax.n + 1, -1) ? MORE : 0);
      if (from < still) return i === i0 ? at : 0;
      return from < at + still ? from - still : to > at + all ? Math.min(from - still, to - all) : at;
    };
    let x = near(b.cols, c, was.c, s.x, s.fixed, s.W - b.num, b.more.cols);
    const first = b.cols.at(x + s.fixed);
    // (going right, the first column in sight is a whole one, as in a spreadsheet)
    if (x > s.x && b.cols.start(first) < x + s.fixed) x = b.cols.start(step(b.cols, first, 1)) - s.fixed;
    v.scrollTo(x, r === s.head && s.froze ? s.y : near(b.rows, r, was.r, s.y, lid(s, r), s.H - HEAD, b.more.rows));
  }

  function select(r, c, more) {
    const b = v.cur(), m = !more && over(b.merges, r, c);
    if (m) { r = m[1]; c = m[0]; }
    v.pick(more ? { ...b.sel, r2: r, c2: c } : { r, c, r2: r, c2: c });
  }

  function key(e) {
    const b = v.cur();
    if (!b || b.ghost || !b.layout.rows || e.altKey) return;
    const { rows, cols, sel } = b, view = sight(b, v.grid()), ctrl = e.ctrlKey || e.metaKey, r = e.shiftKey ? sel.r2 : sel.r, c = e.shiftKey ? sel.c2 : sel.c;
    const m = !e.shiftKey && over(b.merges, r, c); // (past a merged cell, not into it)
    const first = (ax, i) => step(ax, 0, 1) || i, last = (ax, i) => step(ax, ax.n + 1, -1) || i;
    // a page on or back: a row taller than the grid is gone through before the next one
    const page = (d) => {
      const H = view.H - HEAD - Math.max(view.froze, lid(view, view.head + 1)), from = rows.start(r), to = from + rows.size(r), top = view.y + view.froze;
      if (rows.size(r) > H && from < top + H && to > top && (d > 0 ? to > top + H + 1 : from < top - 1)) { v.scrollTo(view.x, view.y + d * Math.min(H, d > 0 ? to - top - H : top - from)); return null; }
      return [leap(rows, r, H, d), c];
    };
    const go = {
      ArrowDown: () => [ctrl ? last(rows, r) : step(rows, m ? m[3] : r, 1), c], ArrowUp: () => [ctrl ? first(rows, r) : step(rows, r, -1), c],
      ArrowRight: () => [r, ctrl ? last(cols, c) : step(cols, m ? m[2] : c, 1)], ArrowLeft: () => [r, ctrl ? first(cols, c) : step(cols, c, -1)],
      PageDown: () => page(1), PageUp: () => page(-1),
      Home: () => [ctrl ? first(rows, r) : r, first(cols, c)], End: () => [ctrl ? last(rows, r) : r, last(cols, c)],
    }[e.key];
    if (go) {
      e.preventDefault();
      const to = go();
      if (to) {
        select(to[0], to[1], e.shiftKey);
        const at = v.cur().sel, home = e.key === 'Home';
        reveal(e.shiftKey ? at.r2 : at.r, e.shiftKey ? at.c2 : at.c, { r: home && ctrl ? 0 : r, c: home ? 0 : c });
      }
      v.draw();
    } else if (ctrl && e.key.toLowerCase() === 'a') {
      e.preventDefault();
      v.pick({ r: 1, c: 1, r2: b.layout.rows, c2: b.layout.cols });
      v.draw();
    }
  }

  // --- the pointer ----------------------------------------------------------------------------

  let drag = null, tap = null, creep = 0; // drag: {of: what it began on, x, y: where the pointer is, held}
  const loose = (s, r) => r > s.fr && r !== s.head; // is row r one that is scrolled?

  // spot: the cell at a point of the window; of: what is there. In a drag past an edge: the one at that edge
  function spot(e, held) {
    const b = v.cur(), s = sight(b, v.grid()), box = v.grid().getBoundingClientRect(); // (as it is scrolled now: it may not have been drawn since)
    let px = Math.min(e.clientX - box.left, s.W - 1), py = Math.min(e.clientY - box.top - 1, s.H - 1); // (1: the line over the letters)
    if (held && b.sel.c > s.fc) px = Math.max(px, b.num + s.fixed);
    if (held && loose(s, b.sel.r)) py = Math.max(py, HEAD + s.froze);
    const x = px - b.num + (px < b.num + s.fixed ? 0 : s.x), r = b.rows.at(py - HEAD + (py < HEAD + s.froze ? s.from : s.y));
    // (on the paper beside the sheet there is no cell, but a text of one may run on over it)
    const c = (!held && x >= b.cols.total && +e.target.closest('.shc')?.dataset.c) || b.cols.at(x);
    return { r, c, of: held || (py < HEAD ? (px < b.num ? 'all' : 'column') : px < b.num ? 'row' : 'cell') };
  }

  function pick({ r, c, of }, more) {
    const b = v.cur(), { rows, cols } = b.layout;
    if (of === 'cell') select(r, c, more);
    else v.pick({ r: of === 'row' ? (more ? b.sel.r : r) : 1, r2: of === 'row' ? r : rows, c: of === 'column' ? (more ? b.sel.c : c) : 1, c2: of === 'column' ? c : cols });
  }

  // past: while the pointer is held past an edge the grid goes on that way, the faster the farther it is
  function past() {
    creep = 0;
    if (!drag || !v.cur()) return;
    const b = v.cur(), s = b.view, box = v.grid().getBoundingClientRect(), x = drag.x - box.left, y = drag.y - box.top;
    const by = (at, from, to) => { const d = at < from ? at - from : at > to ? at - to : 0; return d && Math.sign(d) * Math.min(120, 6 + Math.abs(d) / 3); };
    const dx = drag.of === 'row' ? 0 : by(x, b.num + (b.sel.c > s.fc ? s.fixed : 0), s.W), dy = drag.of === 'column' ? 0 : by(y, HEAD + (loose(s, b.sel.r) ? s.froze : 0), s.H);
    if (!dx && !dy) return;
    v.scrollTo(s.x + dx, s.y + dy);
    pick(spot({ clientX: drag.x, clientY: drag.y }, drag.of), true);
    v.redraw();
    creep = requestAnimationFrame(past);
  }

  const stop = () => { drag = null; cancelAnimationFrame(creep); creep = 0; };

  return {
    key, stop,
    // (what is selected elsewhere on the page would be what Ctrl+C copies)
    hold(e) { if (e.target === e.currentTarget) return; e.preventDefault(); getSelection()?.removeAllRanges(); e.currentTarget.focus({ preventScroll: true }); },
    down(e) {
      if (e.button || !v.cur() || v.cur().ghost || !e.target.closest('.shc, .shn, .shl') || e.target.closest('.shrest')) return; // (the bars, and what is beside a small sheet, are the grid's own)
      if (e.pointerType !== 'mouse') { tap = { x: e.clientX, y: e.clientY }; return; } // (a finger may be about to scroll)
      const at = spot(e);
      drag = { of: at.of, x: e.clientX, y: e.clientY };
      pick(at, e.shiftKey);
      v.draw();
    },
    move(e) {
      if (!drag) return;
      if (!(e.buttons & 1)) { stop(); return; }
      if (!drag.held) { drag.held = true; e.currentTarget.setPointerCapture?.(e.pointerId); } // (from the first move on: the press itself is the cell's)
      drag.x = e.clientX; drag.y = e.clientY;
      if (drag.of !== 'all') { pick(spot(e, drag.of), true); v.redraw(); }
      if (!creep) past();
    },
    up(e) {
      stop();
      if (tap && e.type === 'pointerup' && Math.hypot(e.clientX - tap.x, e.clientY - tap.y) < 8) { pick(spot(e), false); v.draw(); }
      tap = null;
    },
  };
}
