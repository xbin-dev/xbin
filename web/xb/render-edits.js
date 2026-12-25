/**
 * xb/render-edits.js — `edits` in the reference renderer (D419;
 * docs/native-patterns.md): a suggested rewrite, accepted or rejected change
 * by change. The runtime made the parts (xb/rt-edits.js); what a decision
 * does to the text, how a change is read out and where the focus goes next
 * are its functions too, which the app's EditsModel answers the same
 * (native/spec/edits-vectors.json).
 *
 * The renderer's own: which change is in focus (the first open one until the
 * person goes elsewhere), begun again with another rewrite.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, icon } from '/vendor/xb/render-base.js';
import { decide, editWords, nextOpen } from '/vendor/xb/rt-edits.js';

// Blanks alone, as something to see: a struck or a new line break, a space.
const MARKS = { '\n': '\u23CE', '\t': '\u21E5' }; // theme-ok: a line break and a tab drawn as text among the words, struck out or underlined with them; not icons
const seen = (s, now) => (/\S/.test(s) || !s ? s : s.replace(/[^]/g, (c) => (MARKS[c] ?? '\u2423') + (now && c === '\n' ? c : '')));

function edits(n, cx) {
  const p = P(n);
  const parts = Array.isArray(p.parts) ? p.parts : [];
  const u = cx.ui(n.k);
  if (u.parts !== p.parts) { u.parts = p.parts; u.focus = undefined; delete u.decisions; }
  const { decisions, open } = decide(parts, cx.val(n, 'decisions', []));
  const total = decisions.length;
  const at = Math.min(total - 1, u.focus ?? Math.max(0, decisions.indexOf('open')));
  const go = (i) => { u.focus = i; cx.update(); };
  const say = (what) => {
    if (p.disabled) return;
    const next = decisions.slice();
    next[at] = decisions[at] === what ? 'open' : what; // again: it is open again
    const out = decide(parts, next);
    u.focus = next[at] === 'open' ? at : nextOpen(next, at);
    cx.emit(n, 'decide', out);
    cx.update();
  };
  let i = -1;
  const words = parts.map((x) => {
    if (x?.same !== undefined) return x.same;
    const k = ++i, d = decisions[k], old = x.old ?? '', now = x.new ?? '';
    const inner = d === 'open' ? html`${old ? html`<del>${seen(old)}</del>` : nothing}${now ? html`<ins>${seen(now, true)}</ins>` : nothing}`
      : (d === 'accept' ? now : old) || (k === at ? '\u2002' : '');
    return html`<span class=${cls('ed', `ed-${d}`, k === at && 'on')} role="button" tabindex="0" aria-label=${editWords(x, d)} aria-current=${k === at ? 'true' : nothing}
      @click=${() => go(k)} @keydown=${(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(k); } }}>${inner}</span>`;
  });
  const step = (label, glyph, to) => html`<button class="ed-step" aria-label=${label} ?disabled=${to < 0 || to >= total} @click=${() => go(to)}>${icon(glyph)}</button>`;
  const choice = (label, glyph, what) => html`<button class=${cls('ed-say', `ed-${what}`, decisions[at] === what && 'on')} aria-pressed=${decisions[at] === what ? 'true' : 'false'}
    ?disabled=${!!p.disabled} @click=${() => say(what)}>${icon(glyph)}<span>${label}</span></button>`;
  return html`<xb-edits data-k=${n.k} class=${cls(cx.place === 'group' && 'cell')} data-open=${open}><div class="ed-text">${words}</div>${total ? html`<div class="ed-bar">
    <span class="ed-nav">${step('Previous change', 'back', at - 1)}${step('Next change', 'forward', at + 1)}<span class="ed-at" aria-live="polite">${at + 1} of ${total}</span></span>
    <span class="ed-says">${choice('Reject', 'xmark', 'reject')}${choice('Accept', 'check', 'accept')}</span></div>` : nothing}</xb-edits>`;
}

export const EDITS = { edits };

export const EDITS_CSS = css`
  xb-edits { display: block; min-width: 0; }
  .ed-text { white-space: pre-wrap; overflow-wrap: anywhere; font: var(--xb-font-body); }
  .ed { cursor: pointer; -webkit-box-decoration-break: clone; box-decoration-break: clone; border-radius: var(--xb-radius); }
  .ed del { color: var(--xb-danger); text-decoration: line-through; }
  .ed ins { text-decoration: underline; background: color-mix(in srgb, var(--xb-ok) 18%, transparent); }
  .ed del + ins { margin-left: 0.15em; }
  .ed.on { outline: 2px solid var(--xb-accent); outline-offset: 1px; }
  .ed-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 4px 8px; margin-top: 8px; }
  .ed-nav, .ed-says { display: flex; align-items: center; }
  .ed-says { gap: 8px; }
  .ed-step { width: 44px; height: 44px; margin-right: -8px; display: flex; align-items: center; justify-content: center; color: var(--xb-accent-text); }
  .ed-step:first-child { margin-left: -12px; }
  .ed-step:disabled, .ed-say:disabled { opacity: 0.4; }
  .ed-at { font: var(--xb-font-subheadline); color: var(--xb-muted); font-variant-numeric: tabular-nums; white-space: nowrap; margin-left: 12px; }
  .ed-say { min-height: 44px; padding: 0 10px; display: flex; align-items: center; gap: 6px; border-radius: var(--xb-radius); font: var(--xb-font-subheadline); font-weight: 600; white-space: nowrap; }
  .ed-say .ic { width: 18px; height: 18px; }
  .ed-say.ed-reject { color: var(--xb-danger); box-shadow: inset 0 0 0 1px currentColor; }
  .ed-say.ed-accept { color: var(--xb-ok); box-shadow: inset 0 0 0 1px currentColor; }
  .ed-say.ed-reject.on { background: var(--xb-danger); color: var(--xb-surface); box-shadow: none; }
  .ed-say.ed-accept.on { background: var(--xb-ok); color: var(--xb-surface); box-shadow: none; }
`;
