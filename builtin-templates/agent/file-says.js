// file-says.js — why a file, or a part of it, isn't shown, and the way on
// (file-view.js, sheet-view.js, pages-view.js; D442): the version there is
// now, where the one asked for isn't kept any more, or the same question once
// more where it may be answered the next time.
import { html, nothing } from '/vendor/lit-all.min.js';
import { gone, lasts, said } from './model/file-views.js';

/** wayTpl(e, {again, current}, cls): the button for it, or none. */
export function wayTpl(e, { again, current } = {}, cls = '') {
  if (gone(e)) return current ? html`<button class="btn ghost btnsm ${cls}" data-way="current" @click=${current}>Show the current one</button>` : nothing;
  return again && !lasts(e) ? html`<button class="btn ghost btnsm ${cls}" data-way="again" @click=${again}>Try again</button>` : nothing;
}

/** staleWords(e): what is shown isn't the file as it is now, and why. */
export const staleWords = (e) => `A newer version didn’t load: ${said(e).replace(/^\p{Lu}(?!\p{Lu})/u, (s) => s.toLowerCase())}`;

/** saysTpl(e, {again, current}): why, and the way on, in place of the file. */
export const saysTpl = (e, way) => html`<div class="shsay" role="status"><span>${said(e)}</span>${wayTpl(e, way)}</div>`;
