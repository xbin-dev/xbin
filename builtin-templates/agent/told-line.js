// told-line.js — under a notify_user call's card, on the web page: whether what
// it told its person is done, and the way to say it is (model/told.js; the
// app's is native/told.js).
import { html, nothing } from '/vendor/lit-all.min.js';
import { TOLD, toldOf } from './model/told.js';

export const TOLD_CSS = `
.told { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; margin: 2px 0 6px; padding: 0 10px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.told bx-icon { flex: none; }
.told-is { display: inline-flex; align-items: center; gap: 6px; }
.told.open .told-is > bx-icon { color: var(--bx-warn); }
.told.done .told-is > bx-icon { color: var(--bx-ok); }
.bx .told-do { display: inline-flex; align-items: center; gap: 4px; padding: 0 8px; min-height: 0; height: 22px; font: inherit; letter-spacing: inherit; }
.told-err { color: var(--bx-danger); }
`;

/** toldView(session, b): the line, or nothing. */
export function toldView(session, b) {
  const t = toldOf(session, b);
  if (!t) return nothing;
  const busy = t.state === 'busy';
  return html`<div class="told ${busy ? 'open' : t.state}" data-notice=${t.id} data-state=${t.state}>
    <span class="told-is" role="status"><bx-icon name=${t.state === 'done' ? 'check' : t.state === 'again' ? 'refresh' : 'bell'} aria-hidden="true"></bx-icon>${busy ? TOLD.open : t.words}</span>
    ${t.can || busy ? html`<button class="told-do" data-tip=${TOLD.tip} ?disabled=${busy} aria-label=${busy ? TOLD.busy : TOLD.act} @click=${() => session.noticeDone(t.id)}><bx-icon name="check" aria-hidden="true"></bx-icon>${TOLD.act}</button>` : nothing}
    ${t.err ? html`<span class="told-err" role="alert">${t.err}</span>` : nothing}</div>`;
}
