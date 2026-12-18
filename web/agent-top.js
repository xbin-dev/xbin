/**
 * agent-top.js — the top of the Agent tab's transcript (<bx-agent>): what
 * lies above the first row drawn.
 *
 *   topRows(a, from)   the line that says why nothing lies before the first
 *                      page (the oldest page is truncated: KEPT_WORDS by
 *                      its truncatedBy), and the "… N earlier entries  load
 *                      earlier  load all" row — drawn in the house's grey
 *                      loading layout, at the same height, while an older
 *                      page from the session's kept log is on its way, so
 *                      nothing under it moves when it lands
 *
 * A page older than the session's ring comes from its kept log on disk
 * (docs/protocol/agents.md §The kept log): scrolling up reaches the first
 * message; the line is only for what is really not there.
 */
import { html, nothing, css } from '/vendor/lit-all.min.js';

/** KEPT_WORDS: the line above the oldest page, by why it is the oldest (the page's truncatedBy). */
export const KEPT_WORDS = Object.freeze({
  ring: '… earlier events dropped (log limit)',
  cap: '… earlier messages are not kept: this conversation passed its 64 MiB limit',
  reader: '… earlier messages are kept for this session’s person alone',
  disk: '… earlier messages are not kept: the disk refused them',
  loading: 'loading earlier messages…',
});

/** keptLine(by): the words for a truncatedBy (an unknown one: the ring's). */
export const keptLine = (by) => KEPT_WORDS[by] && by !== 'loading' ? KEPT_WORDS[by] : KEPT_WORDS.ring;

/** topRows(a, from): above the window's first row (from: its index among the blocks held). */
export function topRows(a, from) {
  const tx = a._tx;
  const earlier = from || tx.hasOlder;
  return html`
    ${tx.truncated && !from ? html`<div class="bxc-gap" data-gap=${tx.truncatedBy || 'ring'}>${keptLine(tx.truncatedBy)}</div>` : nothing}
    ${earlier && tx.loadingOlder ? html`<div class="bxc-gap bxc-earlier bxc-loading-older" data-loading aria-busy="true" role="status">
        <i aria-hidden="true"></i><span>${KEPT_WORDS.loading}</span><i aria-hidden="true"></i></div>`
    : earlier ? html`<div class="bxc-gap bxc-earlier">… ${from ? `${from}${tx.hasOlder ? '+' : ''} ` : ''}earlier ${from === 1 && !tx.hasOlder ? 'entry' : 'entries'}
        <button @click=${() => a._older()}>load earlier</button><button @click=${() => a._loadAll()}>load all</button></div>` : nothing}`;
}

/** topCss: the loading row — grey bars around its words (no working mark: it is loading, not work). */
export const topCss = css`
  .bxc-loading-older { align-items: center; }
  .bxc-loading-older i { display: block; flex: 0 1 72px; height: 8px; border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
`;
