// file-says.js — why a file, or a part of it, isn't shown, and the way on
// (file-view.js, sheet-view.js, pages-view.js, conv-files.js; D442): the
// version there is now, where the one asked for isn't kept any more, or the
// same question once more where it may be answered the next time. It is asked
// by itself too, later each time: a train comes out of the tunnel again.
import { html, nothing } from '/vendor/lit-all.min.js';
import { gone, lasts, pause, said } from './model/file-views.js';

/* In place of the file. The line over it is its own only where what it stands in has none: a sheet's view, a text in the panel. */
export const SAYS_CSS = `
.shsay { flex: 1; min-height: 0; display: flex; flex-wrap: wrap; align-content: center; align-items: center; justify-content: center; gap: 8px 12px; padding: 24px; color: var(--bx-muted); text-align: center; border-top: 1px solid var(--bx-border); }
.shsay > span { min-width: 0; overflow-wrap: anywhere; }
.fvw > .shsay, .pgv > .shsay, .cvbd > .shsay:first-child { border-top: 0; }
`;

/** failure(e, again, n): an answer that didn't come, for the nth time: {e, n, again, timer}. Where the next one may, again() asks for it by itself. */
export const failure = (e, again, n = 1) => ({ e, n, again, timer: lasts(e) ? 0 : setTimeout(again, pause(n)) });
/** ended(x): it doesn't ask any more (→ null). */
export const ended = (x) => { if (x) clearTimeout(x.timer); return null; };

/** wayTpl(e, {again, current}, cls): the button for it, or none. */
export function wayTpl(e, { again, current } = {}, cls = '') {
  if (gone(e)) return current ? html`<button class="btn ghost btnsm ${cls}" data-way="current" @click=${current}>Show the current one</button>` : nothing;
  return again && !lasts(e) ? html`<button class="btn ghost btnsm ${cls}" data-way="again" @click=${again}>Try again</button>` : nothing;
}

/** staleWords(e): what is shown isn't the file as it is now, and why. */
export const staleWords = (e) => `A newer version didn’t load: ${said(e).replace(/^\p{Lu}(?!\p{Lu})/u, (s) => s.toLowerCase())}`;

/** staleTpl(e, {again, current}): that, over what is shown (pages-view.js PAGES_CSS). */
export const staleTpl = (e, way) => html`<div class="pgn pgsays" role="status">${gone(e) ? said(e) : staleWords(e)}${wayTpl(e, way)}</div>`;

/** saysTpl(e, {again, current}): why, and the way on, in place of the file. */
export const saysTpl = (e, way) => html`<div class="shsay" role="status"><span>${said(e)}</span>${wayTpl(e, way)}</div>`;

/**
 * keeping(el, draw, keys): draw() draws in el, and who had the keys there has
 * them still: where what they were on is gone (the button that was pressed, a
 * grid that failed), keys() gives them to what took its place.
 */
export function keeping(el, draw, keys) {
  const had = el.contains(document.activeElement);
  draw();
  if (had && !el.contains(document.activeElement)) keys();
}
