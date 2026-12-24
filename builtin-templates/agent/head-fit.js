// head-fit.js — a row that stays one row (D413). The head's row, and the
// second one under it, never wrap and never scroll: what doesn't fit is
// folded, step by step, until it does — data-fold on the row, whose meaning
// is index.html's (and head.js's menu, which lists what the last step took out):
//
//   the title shortens first, down to FLOOR[step]
//   1  the buttons are their icons and figures (.w goes)
//   2  the marks are their icons, the way back an arrow (.w2, .cw go)
//   3  a warning is its icon too (.w3 goes)
//   4  the row's own items are in the ⋯, the plain marks too
//
// It is what the row holds that decides, not the page's width alone: a page
// of 1400 px with a long title and every mark folds as one of 800 does. A
// phone's page (560 px and less) is at the last step always. Measured when the row
// or what it holds changes, before the frame is drawn, and at no other time:
// a streamed token measures nothing.
import { ref } from '/vendor/lit-all.min.js';

const FLOOR = [160, 128, 112, 96, 64]; // the title's least width at each step
const LAST = FLOOR.length - 1; // the head's own steps; the second row has fewer
const phone = globalThis.matchMedia ? matchMedia('(max-width: 560px)') : { matches: false, addEventListener() {} };

/** foldOf(row): the step a row is at (0 when there is none). */
export const foldOf = (row) => Number(row?.dataset.fold) || 0;

export function fit(row) {
  if (!row.isConnected || !row.clientWidth) return;
  const last = Number(row.dataset.steps) || LAST;
  const title = row.querySelector(':scope > .title');
  if (title) title.style.minWidth = '0';
  const whole = title ? title.scrollWidth : 0;
  for (let f = phone.matches && last === LAST ? LAST : 0; f <= last; f++) {
    row.dataset.fold = String(f);
    if (title) title.style.minWidth = Math.min(whole, FLOOR[f]) + 'px';
    if (row.scrollWidth <= row.clientWidth) break;
  }
  if (!title) return;
  // a title cut short has the whole of it in its tip
  if (title.scrollWidth > title.clientWidth) title.dataset.tip = title.textContent.trim(); else delete title.dataset.tip;
}

const watched = new WeakMap();
function watch(row, steps) {
  row.dataset.steps = String(steps);
  const again = () => fit(row);
  const size = new ResizeObserver(again);
  size.observe(row);
  const held = new MutationObserver(again); // (a microtask after the paint that changed it: before the frame)
  held.observe(row, { childList: true, characterData: true, subtree: true });
  phone.addEventListener('change', again);
  document.fonts?.ready.then(again);
  watched.set(row, () => { size.disconnect(); held.disconnect(); phone.removeEventListener('change', again); });
  again();
}

/** fitRow(steps): a ref (lit) that keeps the row it is on one row: its steps, at most. One per row, made once: its identity is what lit compares. */
export function fitRow(steps) {
  let el = null;
  return ref((x) => {
    if (el) { watched.get(el)?.(); watched.delete(el); el = null; }
    if (x) { el = x; watch(x, steps); }
  });
}
