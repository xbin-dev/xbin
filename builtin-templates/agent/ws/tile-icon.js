// ws/tile-icon.js — a tile named with its icon (D369, /docs/frontend-kit.md
// §A tile's icon): xbind's <bx-tile-icon>. Imported, not required: this
// page is the workspace's copy of the template and may run on an older
// xbind, which has none — then the glyph it showed before stands (the
// element's child; css.js keeps an undefined element out of the layout).
// The element reads the page's /components once for all its icons.
import { html, nothing } from '/vendor/lit-all.min.js';

import('/vendor/bx-tile-icon.js').catch(() => {});

/** tileIcon(tile, glyph?, size?) → the tile's icon, its glyph the fallback; the glyph alone for no tile */
export const tileIcon = (tile, glyph = nothing, size = 16) => (tile ? html`<bx-tile-icon tile=${tile} size=${size}>${glyph}</bx-tile-icon>` : glyph);
