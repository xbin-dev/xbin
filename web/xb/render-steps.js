/**
 * xb/render-steps.js — `steps` in the reference renderer (D425;
 * docs/native-patterns.md "The work behind an answer"), and what it shares
 * with a toolcard's `line` and a row's `live`: the live mark where there is
 * no frame to put it on, a line of work, a title cut where a path is best
 * cut. The rules are xb/steps-rules.js.
 *
 * The mark (D313) without a frame: the card's line and rule stood upright in
 * the margin before the words. `work` and `agent` keep something moving
 * along it, `needs` is the warning rule, still.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, icon, kids, markTpl, spinner, str } from '/vendor/xb/render-base.js';
import { atMs } from '/vendor/xb/kit-format.js';
import { cutOf, lineOf, liveOf, peeked, peekCount, thinkingWords } from '/vendor/xb/steps-rules.js';
import '/vendor/xb/render-kit.js'; // (xb-ticker)

/** titleTpl(title, c): a line's title on one line, a path's end kept. */
export function titleTpl(title, c = '') {
  const t = str(title);
  if (cutOf(t) !== 'middle' || t.length < 24) return html`<span class=${cls('ln-title', c)}>${t}</span>`;
  const tail = Math.min(18, Math.floor(t.length / 2));
  return html`<span class=${cls('ln-title', 'cut', c)} title=${t}><span class="ln-a">${t.slice(0, -tail)}</span><span class="ln-b">${t.slice(-tail)}</span></span>`;
}

const GLYPH = {
  writing: () => spinner('st'), running: () => spinner('st'),
  error: () => html`<span class="st st-err" role="img" aria-label="failed">${icon('xmark')}</span>`,
  canceled: () => html`<span class="st st-can" role="img" aria-label="stopped">${icon('ui-ban')}</span>`,
};
/** stateGlyph(state): the state of a line as a glyph, only where it runs, failed or was stopped. */
export const stateGlyph = (state) => GLYPH[state]?.() ?? nothing;

/** lineTpl(o): one line of work, {icon, glyph, title, detail, state, live, more: it opens}. */
export const lineTpl = (o) => html`${markTpl(o.live)}<span class="ln-ic">${o.glyph ? html`<span class="ln-glyph">${o.glyph}</span>` : icon(o.icon)}</span>${titleTpl(o.title)}${endTpl(o.detail, stateGlyph(o.state), o.more)}`;
// what stands at a line's end: a quiet word, a glyph, the chevron of one that opens
const endTpl = (detail, glyph, more) => html`<span class="ln-end">${detail ? html`<span class="ln-detail">${detail}</span>` : nothing}${glyph}${more ? icon('forward', 'ln-chev') : nothing}</span>`;

const TONE = { danger: ['error', 'failed'], warn: ['ui-ban', 'stopped'], ok: ['check', 'done'] };

function steps(n, cx) {
  const p = P(n);
  const live = liveOf(p.live), c = kids(n);
  const open = c.length > 0 && !!cx.val(n, 'open', false);
  const at = live ? atMs(p.at) : null;
  const t = TONE[p.tone];
  const show = live && !open ? peeked(n) : [];
  // (its place is held while there is less to show, so the first step moves nothing)
  const room = live && !open ? Math.min(peekCount(p), Math.max(show.length, 1)) : 0;
  const toggle = () => { if (c.length) cx.emit(n, 'toggle', { open: !open }); };
  return html`<xb-steps data-k=${n.k} class=${cls('steps', live && `is-${live}`, open && 'open', p.muted && 'muted', p.tone && `s-${p.tone}`)} data-live=${live || nothing}>
    <button class="ln ss-head" aria-expanded=${c.length ? String(open) : nothing} @click=${toggle}>
      ${markTpl(live)}${titleTpl(p.title, 'ss-title')}
      ${t ? html`<span class=${`st ss-tone tone-${p.tone}`} role="img" aria-label=${t[1]}>${icon(t[0])}</span>` : nothing}
      ${endTpl(str(p.detail), at !== null ? html`<span class="ln-detail ss-time" role="timer"><xb-ticker .spec=${{ at, now: Number.isFinite(cx.v.now) ? cx.v.now : null }}></xb-ticker></span>` : nothing, c.length > 0)}
    </button>
    ${room ? html`<div class="ss-peek" style=${`--room:${room}`} @click=${toggle}>${show.map((x) => html`<div class="ln ss-p" data-peek=${x.k}>${lineTpl(lineOf(x))}</div>`)}</div>` : nothing}
    ${open ? html`<div class="ln-body">${cx.in('steps').kids(n)}</div>` : nothing}
  </xb-steps>`;
}

/** toolLine(n, cx, {open, toggle}): a toolcard with style="line". */
export function toolLine(n, cx, { open, toggle }) {
  const p = P(n), has = kids(n).length > 0;
  const goes = cx.on(n, 'open'), go = () => cx.emit(n, 'open', {}); // (with nothing in it, the whole line goes there)
  const chips = open && Array.isArray(p.chips) ? p.chips.filter((x) => x && x.text != null) : [];
  return html`<xb-toolcard data-k=${n.k} class=${cls('tline', `s-${p.state || 'none'}`, open && 'open', p.muted && p.live !== 'needs' && 'muted', liveOf(p.live) && `is-${p.live}`)} data-live=${liveOf(p.live) || nothing}>
    <div class="tl-row"><button class="ln tl-main" aria-expanded=${has ? String(open) : nothing} ?disabled=${!has && !goes} @click=${has ? toggle : go}>${lineTpl({ ...lineOf(n), detail: str(p.detail), more: has })}</button>
      ${goes && has ? html`<button class="tl-open" aria-label="Open" @click=${go}>${icon('external')}</button>` : nothing}</div>
    ${open ? html`<div class="ln-body">${chips.length ? html`<span class="tc-chips">${chips.map((x) => html`<span class=${cls('chip', x.tone && `pill-${x.tone}`)}>${str(x.text)}</span>`)}</span>` : nothing}${
      cx.in('steps').kids(n)}</div>` : nothing}
  </xb-toolcard>`;
}

/** thinkingLine(n, cx): a `thinking` among the steps, a line as they are. */
export function thinkingLine(n, cx) {
  const p = P(n), has = !!p.text, open = has && !!cx.val(n, 'open', false);
  return html`<xb-thinking data-k=${n.k} class=${cls('tline', open && 'open', p.muted && 'muted')}>
    <button class="ln tl-main" aria-expanded=${has ? String(open) : nothing} @click=${() => { if (has) cx.emit(n, 'toggle', { open: !open }); }}>${lineTpl({ icon: 'bulb', title: thinkingWords(p), more: has })}</button>
    ${open ? html`<div class="ln-body th-words">${p.text}</div>` : nothing}
  </xb-thinking>`;
}

export const STEPS = { steps };

export const STEPS_CSS = css`
  /* the live mark without a frame (D313): 3 by 16, in the margin before the words */
  .mark { position: absolute; left: -12px; top: 50%; width: 3px; height: 16px; margin-top: -8px; overflow: hidden; pointer-events: none; }
  .mk-work { --mk: var(--xb-accent); } .mk-agent { --mk: var(--xb-agent); }
  .mk-needs { background: var(--xb-warn); }
  .mk-work, .mk-agent { background: color-mix(in srgb, var(--mk) 28%, transparent); }
  .mk-work::before, .mk-agent::before { content: ''; position: absolute; left: 0; right: 0; top: 0; height: 45%; background: var(--mk); animation: xb-mark-go 2.2s cubic-bezier(0.65, 0, 0.35, 1) infinite; }
  @keyframes xb-mark-go { from { transform: translateY(-100%); } to { transform: translateY(223%); } }
  @media (prefers-reduced-motion: reduce) {
    .mk-work::before, .mk-agent::before { animation: none; height: 100%; opacity: 0.6; }
  }

  /* a line of work: an icon, its title on one line, a quiet word and a glyph at its end; the tap reaches 44 */
  xb-steps { display: block; min-width: 0; }
  xb-transcript > xb-steps, xb-transcript > .tline { margin: -8px 0; } /* (the line has room of its own above and under its words) */
  .ln { position: relative; display: flex; align-items: center; gap: 8px; width: 100%; min-width: 0; min-height: 34px; text-align: left; font: var(--xb-font-subheadline); color: var(--xb-muted); }
  button.ln::after { content: ''; position: absolute; inset: -5px 0; }
  .ln-ic { flex: none; width: 20px; display: flex; justify-content: center; }
  .ln-ic .ic { width: 1.1em; height: 1.1em; }
  .ln-glyph { font: var(--xb-font-footnote); font-weight: 700; }
  .ln-title { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ln-title.cut { display: flex; } .ln-a { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: pre; } .ln-b { flex: none; white-space: pre; }
  .ln-end { flex: none; margin-left: auto; display: flex; align-items: center; gap: 8px; }
  .ln-detail { font: var(--xb-font-footnote); font-variant-numeric: tabular-nums; color: var(--xb-subtle); white-space: nowrap; }
  .ln .st { flex: none; } .ln .st .ic, .ln .spin.st { width: 13px; height: 13px; }
  .ln-chev { width: 11px; height: 11px; stroke-width: 2.6; color: var(--xb-subtle); transition: transform 0.15s; }
  .open > .ln .ln-chev, .open > .tl-row .ln-chev { transform: rotate(90deg); }

  .is-work > .ss-head, .is-agent > .ss-head, .is-needs > .ss-head { color: var(--xb-text); }
  .is-work > .ss-head .ss-title, .is-agent > .ss-head .ss-title, .is-needs > .ss-head .ss-title { font-weight: 600; }
  .steps.open > .ss-head { color: var(--xb-text); }
  .ss-peek { height: calc(var(--room) * 28px); overflow: hidden; display: flex; flex-direction: column; justify-content: flex-end; cursor: pointer; }
  .ss-p { min-height: 28px; height: 28px; font: var(--xb-font-footnote); animation: xb-peek-in 0.2s ease-out; }
  .ss-p > .mark { display: none; }
  @keyframes xb-peek-in { from { opacity: 0; } }

  /* opened: stepped in under a hairline, so what belongs to it is seen at three levels */
  .ln-body { position: relative; margin: 0 0 6px; padding-left: 12px; display: flex; flex-direction: column; gap: 0; min-width: 0; }
  .ln-body::before { content: ''; position: absolute; left: 1px; top: 2px; bottom: 2px; width: 1px; background: var(--xb-separator); }
  .ln-body > :not(xb-toolcard.tline, xb-thinking.tline, xb-steps, xb-step) { margin: 6px 0; }
  .ln-body xb-step { min-height: 34px; align-items: center; }
  .ln-body > xb-message .m-words, .ln-body > xb-markdown, .ln-body > xb-text { font: var(--xb-font-subheadline); }
  .th-words { font: var(--xb-font-subheadline); color: var(--xb-muted); white-space: pre-wrap; overflow-wrap: anywhere; padding-top: 2px; padding-bottom: 4px; }

  xb-toolcard.tline, xb-thinking.tline { display: block; min-width: 0; }
  .tl-row { position: relative; display: flex; align-items: stretch; }
  .tl-main { flex: 1 1 0; }
  .tline.open > .tl-row > .tl-main, .tline.open > .tl-main { color: var(--xb-text); }
  .tline.s-error > .tl-row .ln-title { color: var(--xb-text); }
  .tl-open { flex: none; position: relative; width: 36px; display: flex; align-items: center; justify-content: flex-end; color: var(--xb-accent-text); }
  .tl-open::after { content: ''; position: absolute; inset: -5px -8px -5px 0; }
  .tl-open .ic { width: 15px; height: 15px; }
  .muted > .ln, .muted > .tl-row > .ln { color: var(--xb-subtle); }
  .is-needs > .tl-row > .ln { color: var(--xb-text); }
`;
