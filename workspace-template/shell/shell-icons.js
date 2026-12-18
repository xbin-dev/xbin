// shell-icons.js — tiles named with their icon (D369, /docs/tile-icons.md):
// xbind's <bx-tile-icon> (/vendor/bx-tile-icon.js), fed this shell's own
// /components listing, so the page reads it once (bx-shell.js _load).
//
// The module is imported dynamically, before the shell first draws (a
// top-level await: bx-frame.js has it in the page already, so it costs
// nothing): a current shell on an older xbind (a downgrade) finds none, and
// every place shows what it showed before — the element's child, today's
// glyph, or nothing (iconCss keeps an undefined element out of the layout).
import { html, css, nothing } from 'lit';

const mod = await import('/vendor/bx-tile-icon.js').catch(() => null);

/** whether this xbind draws tile icons at all (false on an xbind before them) */
export const iconsOn = !!mod;

/** feedIcons(rows | promise): the shell's /components listing, each time it reads it */
export function feedIcons(rows) { mod?.feedTileIcons(rows); }

/** tileIcon(path, size, glyph?, label?) → the tile's icon at `size` px, today's glyph as its fallback child */
export const tileIcon = (path, size = 16, glyph = nothing, label = '') =>
  html`<bx-tile-icon tile=${path} size=${size} label=${label || nothing}>${glyph}</bx-tile-icon>`;

/** for every shadow root that draws tileIcon: an element not defined (no module) is its child alone */
export const iconCss = css`bx-tile-icon:not(:defined) { display: contents; }`;
