/**
 * inbox-marks.js (/vendor/inbox-marks.js) — whose a notification is, as its
 * pop-up and its row in the list draw it (D438; docs/elements.md §The
 * notification inbox):
 *
 *   tileMark(row)     the icon of the tile it is about; the workspace agent's
 *                     pointer; a bell for what is the workspace's
 *   pictureMark(row)  the picture its tile sent with it: from xbind's own
 *                     route, as an image, its place kept while it loads and
 *                     if it never does; round where it shows a person
 *   marksCssText      their styles (--pic: the picture's size, 20px)
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // a tile's icon before its name (D369)

export const tileMark = (r) => (r.tile ? html`<bx-tile-icon class="tm" tile=${r.tile} size="16"><bx-icon name="window"></bx-icon></bx-tile-icon>`
  : html`<bx-icon class="tm" name=${r.sender === 'wsagent' ? 'agent' : 'bell'}></bx-icon>`);

export const pictureMark = (r) => (r.picture ? html`<span class=${`pic ${r.person ? 'who' : ''}`} title=${r.person || nothing}><img src=${r.picture} alt=${r.person} decoding="async"
  @load=${(e) => { e.target.hidden = false; }} @error=${(e) => { e.target.hidden = true; }}></span>` : nothing);

export const marksCssText = `
.tm { flex: none; width: 16px; height: 16px; }
bx-icon.tm { color: var(--bx-muted, #A3A6B6); }
.pic { flex: none; display: inline-block; box-sizing: border-box; width: var(--pic, 20px); height: var(--pic, 20px); overflow: hidden;
  background: var(--bx-panel-2, #262730); border-radius: var(--bx-radius, 2px); }
.pic.who { border-radius: 50%; } /* theme-ok: whom it is from is round, as a phone draws them (docs/design.md rule 4) */
.pic img { display: block; width: 100%; height: 100%; object-fit: cover; }
.pic img[hidden] { display: none; }
`;
