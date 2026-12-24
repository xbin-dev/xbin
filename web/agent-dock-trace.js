/**
 * agent-dock-trace.js — "Diagnose context" in the workspace agent's dock
 * (D355, host H3). The workspace agent is a sealed component (an instance
 * of the agent template): its context debugger is that page's own debug/,
 * which the dock frames over the whole window as it frames the page — the
 * component's document, with its own identity, never code in chrome. A
 * tile agent's session the workspace agent started opens in xbind's own
 * debugger instead (/vendor/trace/open.js, host H1).
 *
 *   dockTrace(dock, m)     m: {run, at, view} — this agent's conversation; {session, …} — a tile agent's session
 *                          (the page's xbin:agent-trace, agent-page-words.js pageMessage; the dock's own ⋯)
 *   traceOver(dock)        the overlay while it is open: a header (what it is, close) and the frame
 *   traceItem(dock)        the dock's ⋯ item for the conversation on screen, or null (the page didn't say one)
 *   dockTraceKey(dock, e)  Ctrl/⌘+Shift+D in the dock's own chrome
 *   debugUrl(url, st)      the page's own URL in debug mode (its frame URL: its token, its origin)
 *
 * The dock reads nothing of the debugger: it frames a page, as it frames
 * the agent's.
 */
import { html, nothing, css } from '/vendor/lit-all.min.js';
import { deepActive } from '/vendor/bx-kit.js';
import { openTrace, WORDS, isTraceKey } from '/vendor/trace/open.js';

/** debugUrl(url, {run, at, view}): the agent's own page in debug mode — its frame URL (its token, its origin) at #debug&trace=<run>&… */
export function debugUrl(url, st) {
  const u = new URL(url, 'http://x.invalid');
  u.hash = ['debug', `trace=${st.run}`, st.at ? `at=${encodeURIComponent(st.at)}` : '', st.view ? `view=${encodeURIComponent(st.view)}` : ''].filter(Boolean).join('&');
  return /^[a-z]+:\/\//i.test(url) ? u.href : u.pathname + u.search + u.hash;
}

/** dockTrace(d, m): the debugger the page (or the dock's ⋯) asked for */
export function dockTrace(d, m) {
  if (m.session) { openTrace({ kind: 'session', id: m.session, at: m.at || '', view: m.view || '' }); return; }
  if (!m.run || !d._frame) return;
  // the focus goes back where it was — to ⋯ when the dock's own menu item opened it (the menu is gone by then)
  let from = deepActive();
  if (from && from.closest && from.closest('.menu')) from = d.renderRoot.querySelector('[data-menu]');
  d._traceOver = { run: m.run, at: m.at || '', view: m.view || '', from, url: debugUrl(d._frame.url, m) };
  d._menu = false;
  d.requestUpdate();
  d.updateComplete.then(() => d.renderRoot.querySelector('.trace-over [data-close]')?.focus());
}

function closeOver(d) {
  const from = d._traceOver && d._traceOver.from;
  d._traceOver = null;
  d.requestUpdate();
  if (from && from.isConnected) { try { from.focus({ preventScroll: true }); } catch { /* fine */ } }
}

/** traceOver(d): the overlay — the agent's own debug page, over the whole window */
export function traceOver(d) {
  const t = d._traceOver, f = d._frame;
  if (!t || !f) return nothing;
  const key = (e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeOver(d); } };
  return html`<div class="trace-over" role="dialog" aria-modal="true" aria-label=${WORDS.item} data-run=${t.run} @keydown=${key}>
    <div class="trace-head"><b>${WORDS.item}</b><span class="trace-t">your workspace agent</span>
      <button class="quiet" data-close aria-label=${WORDS.close} data-tip=${`${WORDS.close} (Esc)`} @click=${() => closeOver(d)}><bx-icon name="xmark"></bx-icon></button></div>
    <iframe src=${t.url} title=${WORDS.item} sandbox=${f.sandbox} credentialless=${f.credentialless ? '' : nothing}></iframe>
  </div>`;
}

/** traceItem(d): the ⋯ item — [view, label] — for the conversation the page says is on screen */
export const traceItem = (d) => (d._waits && d._waits.run && d._frame ? ['trace', WORDS.item] : null);

/** dockTraceKey(d, e): Ctrl/⌘+Shift+D in the dock's chrome (in the page, the page binds it and asks) */
export function dockTraceKey(d, e) {
  if (!isTraceKey(e) || !(d._waits && d._waits.run)) return false;
  e.preventDefault();
  dockTrace(d, { run: d._waits.run });
  return true;
}

export const traceCss = css`
  .trace-over { position: fixed; inset: 0; z-index: 3900; display: flex; flex-direction: column; background: var(--bx-bg, #0B0C12); }
  .trace-head { flex: none; display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 4px 0 12px; box-sizing: border-box;
    border-bottom: 1px solid var(--bx-border, #33353F); background: var(--bx-panel-2, #262730); }
  .trace-head b { font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
  .trace-head .trace-t { flex: 1; min-width: 0; color: var(--bx-muted, #A3A6B6); }
  .trace-over iframe { flex: 1; min-height: 0; width: 100%; border: 0; display: block; background: var(--bx-bg, #0B0C12); }
`;
