/**
 * harness-hidden-line.js — the Agent tab's "Hidden by you" line (D340): the
 * coding agents the person hid from what they are offered, left out of the
 * tab's coding-agent picker and named here instead — each a button that
 * still picks it for this tab — with the way to the setting. Drawn only
 * before a session starts (harness-hidden.js has the rule).
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { HIDDEN, openHarnessSettings } from '/vendor/harness-hidden.js';

const CSS = `
.bx-hidden-line { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; margin: 0 0 6px; color: var(--bx-muted, #A3A6B6);
  font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
.bx-hidden-line button { box-sizing: border-box; min-height: 24px; padding: 0 8px; display: inline-flex; align-items: center; gap: 4px; cursor: pointer;
  font: inherit; letter-spacing: inherit; font-weight: 600; color: var(--bx-text, #E9EAF0); background: none;
  border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
.bx-hidden-line button:hover { background: var(--bx-hover, #2A2B34); }
.bx-hidden-line button.set { border-color: transparent; font-weight: 450; color: var(--bx-link, #8C9BFF); }
.bx-hidden-line button:focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); }`;

/** hiddenLine(hidden, pick): the line, or nothing — `pick(row)` picks that coding agent for this tab. */
export function hiddenLine(hidden, pick) {
  if (!hidden || !hidden.length) return nothing;
  return html`<div class="bx-hidden-line" role="group" aria-label=${HIDDEN.fold} data-hidden-by-you data-tip=${HIDDEN.tip}><style>${CSS}</style>
    <bx-icon name="eye-slash"></bx-icon><span>${HIDDEN.fold}</span>
    ${hidden.map((p) => html`<button type="button" data-provider=${p.id} data-tip=${`Start ${p.name} in this tab anyway`} @click=${() => pick(p)}>${p.name}</button>`)}
    <button type="button" class="set" data-hidden-settings @click=${() => openHarnessSettings()}><bx-icon name="settings"></bx-icon>${HIDDEN.settings}</button></div>`;
}
