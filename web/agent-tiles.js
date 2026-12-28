/**
 * agent-tiles.js — an agent session on several tiles, in the Agent tab
 * (<bx-agent>): the "6 tiles" of its status row, and the tile each of its
 * cards is about.
 *
 *   tilesChip(a, busy)   the status row's part: the chip and its list, and
 *                        what waits for the turn (bx-session-tiles.js); also
 *                        on a session of one tile, where it draws nothing
 *                        until a tile is added
 *   addTiles(a, anchor)  the list of tiles to add (the tab's menu asks)
 *   whereWords(a)        what a request for several approvals is headed with
 *
 * Which tile a card is about is several-place.js's.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-session-tiles.js';
import { blockOf } from '/vendor/agent-fold.js';
import { isSeveral, setName } from '/vendor/several.js';

const live = (a) => a.session && !a.history && !a.restarting;

export function tilesChip(a, busy) {
  if (!live(a) && !isSeveral(a)) return nothing;
  return html`<bx-session-tiles agent cwd=${a.component || ''} .tiles=${a.tiles} session=${a.session || a.history || ''} ?busy=${busy} ?ended=${!!a.ended || !live(a)}
    .blocks=${() => a._blocks().map(blockOf)} .ctx=${a.chatCtx} .at=${{}}
    @bx-session-tiles=${(e) => { e.stopPropagation(); a.dispatchEvent(new CustomEvent('bx-agent-restart', { bubbles: true, detail: { quiet: true, what: e.detail.what, tiles: e.detail.tiles } })); }}></bx-session-tiles>`;
}

export const addTiles = (a, anchor = null) => a.renderRoot?.querySelector('bx-session-tiles')?.add(anchor);

export const whereWords = (a) => (isSeveral(a) ? setName(a.tiles) : a.component || '');
