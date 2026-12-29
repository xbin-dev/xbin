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
 *   wentOn(a)            a past session that was opened again (on more tiles,
 *                        with another sign-in): its conversation is in a later
 *                        one, and the press to that; null for any other
 *
 * Which tile a card is about is several-place.js's.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-session-tiles.js';
import { blockOf } from '/vendor/agent-fold.js';
import { between, takeBackRestart } from '/vendor/agent-goes-on.js';
import { isSeveral, setName } from '/vendor/several.js';

const live = (a) => a.session && !a.history && !between(a);

export function tilesChip(a, busy) {
  if (!live(a) && !isSeveral(a)) return nothing;
  // (a tile added while a turn runs waits for its end, which xbind sees to: idle; "Restart now" doesn't)
  return html`<bx-session-tiles agent cwd=${a.component || ''} .tiles=${a.tiles} session=${a.session || a.history || ''} ?busy=${busy} ?ended=${!!a.ended || !live(a)} .waits=${a._tx.st.restart}
    .blocks=${() => a._blocks().map(blockOf)} .ctx=${a.chatCtx} .at=${{}} @bx-restart-cancel=${() => takeBackRestart(a)}
    @bx-session-tiles=${(e) => { e.stopPropagation(); a.dispatchEvent(new CustomEvent('bx-agent-restart', { bubbles: true, detail: { quiet: true, ...e.detail } })); }}></bx-session-tiles>`;
}

export const addTiles = (a, anchor = null) => a.renderRoot?.querySelector('bx-session-tiles')?.add(anchor);

export function wentOn(a) {
  const to = a.history && a._tx.st.to;
  return to ? html`<span>This conversation went on in a later session</span>
    <button data-went-on @click=${() => a.dispatchEvent(new CustomEvent('bx-agent-open', { bubbles: true, detail: { id: to } }))}>Open that session</button>` : null;
}

export const whereWords = (a) => (isSeveral(a) ? setName(a.tiles) : a.component || '');
