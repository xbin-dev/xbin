/**
 * agent-danger.js — how xbin's review draws a plan's line that disables or
 * deletes a tile (/vendor/agent-danger.js; D353; the owner: "very red,
 * danger danger danger wrapped around approval dialog"). The rules and
 * words are agent-danger-words.js's; this is their drawing, for the review
 * (bx-agent-changes.js) — in the dialog, docked in the dock's foot, on
 * /xbin/agent and at a phone's width.
 *
 *   - the frame: the whole approval inside a red border, a hazard-striped
 *     band at its top and its bottom that says DANGER again and again —
 *     still, never moving (no animation at all, whatever the person's
 *     motion setting);
 *   - the headline in plain words, xbind's facts as a list, the agent's
 *     reason marked as the agent's;
 *   - the confirmation, on the line: the tile's path typed (a delete) or a
 *     tick that names the tile (a disable); and the red button beside it,
 *     disabled — out of the Tab order — until it is confirmed, then armed
 *     after the chrome's moment, never the default, never Enter's, and away
 *     from where Apply stands (the foot's end, which holds Decline).
 */
import { html, css, nothing } from '/vendor/lit-all.min.js';
import { warning } from '/vendor/agent-chrome-words.js';
import { DANGER, dangerTile, dangerConfirmed } from '/vendor/agent-danger-words.js';
import { shown, hiddenLine } from '/vendor/bx-agent-approve.js';

const BAND = 14; // how many times a band says DANGER: wider than any dock or screen holds, clipped

export const dangerCss = css`
  .dlg.danger { border: 3px solid var(--bx-danger, #FF7A7A); }
  @media (max-width: 640px) { .dlg.danger { border-width: 3px; } }
  :host([docked]) .dlg.danger { border-width: 3px; } /* (docked, the review has a top rule only: this one is framed all round) */
  .hazard { flex: none; display: flex; gap: 0; overflow: hidden; white-space: nowrap; height: 26px; align-items: center; user-select: none;
    background: repeating-linear-gradient(-45deg, var(--bx-danger, #FF7A7A) 0 10px, var(--bx-hazard-dark, #1C0D10) 10px 20px); }
  .hazard > span { flex: none; margin: 0 14px; padding: 2px 8px; background: var(--bx-hazard-dark, #1C0D10); color: var(--bx-hazard-ink, #FF9A9A);
    font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); }
  h2.dh { display: flex; gap: 8px; align-items: flex-start; color: var(--bx-danger, #FF7A7A); }
  h2.dh bx-icon { flex: none; margin-top: 2px; }
  h2.dh b { font-weight: inherit; text-decoration: underline; text-decoration-thickness: 2px; text-underline-offset: 3px; }
  .dcard { display: flex; flex-direction: column; gap: 8px; padding: 10px 12px; border: 2px solid var(--bx-danger, #FF7A7A); border-radius: var(--bx-radius, 2px);
    background: var(--bx-danger-bg, #3A2B32); }
  .dcard .dline { display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; font-weight: 600; }
  .dcard .facts { margin: 0; padding-left: 18px; display: flex; flex-direction: column; gap: 2px; }
  .dcard .facts li { overflow-wrap: anywhere; }
  .dcard .stays { color: var(--bx-text, #E9EAF0); }
  .dcard .confirm { display: flex; flex-direction: column; gap: 8px; align-items: stretch; padding-top: 8px; border-top: 1px solid var(--bx-danger, #FF7A7A); }
  .dcard .confirm label.typed { display: flex; flex-direction: column; gap: 4px; min-width: 0; max-width: 520px; }
  .dcard .confirm label.typed input { width: 100%; }
  .dcard .confirm label.typed input.ok { border-color: var(--bx-danger, #FF7A7A); }
  .dcard .confirm label.ticked { display: flex; gap: 8px; align-items: center; cursor: pointer; font-weight: 600; }
  .dcard .confirm label.ticked input { accent-color: var(--bx-danger, #FF7A7A); }
  /* the red button: a danger fill, under the confirmation at the left — far from the foot's end, where Decline is */
  .dcard .confirm button.go { align-self: flex-start; background: var(--bx-danger, #FF7A7A); border-color: var(--bx-danger, #FF7A7A); color: var(--bx-danger-ink, #0B0C12); }
  .dcard .confirm button.go:hover:not(:disabled) { background: var(--bx-danger, #FF7A7A); filter: brightness(1.08); }
  .dcard .confirm button.go:disabled { background: none; color: var(--bx-danger, #FF7A7A); opacity: .6; }
  .others-h { margin-top: 4px; }
  .foot .decline { order: 9; margin-left: auto; } /* the foot's end, where Apply stands — on its own line too, when the foot wraps */
  @media (prefers-reduced-motion: reduce) { .hazard, .dcard, .dlg.danger { animation: none; transition: none; } }
`;

/** band(): a hazard band — stripes, the word DANGER said again and again (read once by assistive technology: the heading says it). */
export const band = (where) => html`<div class="hazard ${where}" aria-hidden="true" data-hazard=${where}>${Array.from({ length: BAND }, () => html`<span>${DANGER.band}</span>`)}</div>`;

/** heading(cs): the plain headline, the verb and the tile as elements of their own. */
export function heading(cs, lines) {
  const first = lines[0], more = lines.length - 1;
  return html`<h2 id="h" tabindex="-1" class="dh" data-danger-heading><bx-icon name="warning"></bx-icon><span>The workspace agent wants to
    <b data-verb>${DANGER.verb(first)}</b> the tile <span class="mono">${dangerTile(first)}</span>${more ? ` — and ${more} more ${more === 1 ? 'tile' : 'tiles'}` : ''}</span></h2>`;
}

/**
 * card(it, o): one line that disables or deletes a tile — xbind's facts, the
 * agent's reason, its confirmation; and, on the last such line, the red
 * button for all of them. o: {given, set(n, value), review, busy, adminTag,
 * result?: {word, tone, text}; button: {label, ready, armed, go(e)} | null;
 * by: the id of the line that says why its controls wait (D381), or none}.
 */
export function card(it, o) {
  const tile = dangerTile(it), del = it.kind === 'tile.delete';
  const given = o.given[it.n];
  const ok = dangerConfirmed(it, given);
  const typedWrong = del && typeof given === 'string' && given !== '' && !ok;
  const ba = it.beforeText || it.afterText;
  return html`<section class="dcard" data-danger=${it.n} data-kind=${it.kind} role="group" aria-label=${`${DANGER.verb(it)} ${tile}`}>
    <div class="dline"><span class="tag bad"><bx-icon name=${del ? 'trash' : 'power'}></bx-icon>${DANGER.verb(it)}</span><span class="mono">${tile}</span>
      ${o.adminTag ? html`<span class="tag warn" data-admin=${o.adminTag}>${o.adminTag}</span>` : nothing}</div>
    ${(it.warnings || []).map((w) => { const x = warning(w); return html`<div class="warning" data-warning=${x.tag}><span class="tag bad"><bx-icon name=${x.icon}></bx-icon>${x.tag}</span><span>${x.text}</span></div>`; })}
    ${it.blocked ? html`<div class="banner warn" data-blocked><bx-icon name="lock"></bx-icon><span><b>Can't be applied.</b> ${it.blocked}</span></div>` : nothing}
    ${(it.effects || []).length ? html`<h3>${DANGER.facts}</h3><ul class="facts small" data-facts>${it.effects.map((f) => html`<li>${f}</li>`)}</ul>` : nothing}
    ${ba ? html`<div class="parts small" data-ba><span><span class="muted">Now</span> ${it.beforeText || '—'}</span><span><span class="muted">After</span> ${it.afterText || '—'}</span></div>` : nothing}
    ${it.blocked || (it.effects || []).length ? nothing : html`<p class="small stays" data-stays>${DANGER.stays(it)}</p>`}
    ${o.result ? html`<div class="small" data-result=${it.result || ''}><span class="res ${o.result.tone}">${o.result.word}</span> ${o.result.text || ''}</div>` : nothing}
    ${it.why ? html`<div class="quote"><span class="ql">${DANGER.reason}</span>${hiddenLine(it.why)}<span class="qt">${shown(it.why)}</span></div>` : nothing}
    ${o.review && !it.blocked ? html`<div class="confirm">
      ${del ? html`<label class="typed small"><span>${DANGER.type(it)}</span>
          <input class="mono ${ok ? 'ok' : ''}" data-danger-type=${it.n} autocomplete="off" autocapitalize="off" spellcheck="false" aria-invalid=${typedWrong ? 'true' : 'false'}
            .value=${typeof given === 'string' ? given : ''} ?disabled=${o.busy} aria-describedby=${o.by || nothing} @input=${(e) => o.set(it.n, e.target.value)}
            @keydown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); } }}></label>`
    : html`<label class="ticked"><input type="checkbox" data-danger-tick=${it.n} .checked=${ok} ?disabled=${o.busy} aria-describedby=${o.by || nothing}
          @change=${(e) => o.set(it.n, e.target.checked ? tile : '')}><span>${DANGER.tick(it)}</span></label>`}
      ${o.button ? html`<button class="go" data-danger-go ?disabled=${!o.button.ready || o.busy} aria-describedby=${o.by || nothing} aria-disabled=${o.button.ready && o.button.armed && !o.busy ? 'false' : 'true'}
        @click=${o.button.go} @keydown=${(e) => { if (e.key === 'Enter') e.preventDefault(); }}><bx-icon name=${del ? 'trash' : 'power'}></bx-icon>${o.button.label}</button>` : nothing}
    </div>` : nothing}
  </section>`;
}
