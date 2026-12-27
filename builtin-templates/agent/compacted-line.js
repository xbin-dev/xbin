// compacted-line.js — beside a compaction's words, on both web pages (the
// template's: chat-kit.js; the workspace agent's: ws/page.js): what it did to
// the context — "41.2k tokens → 14.1k tokens" — and Undo, on the one that can
// be undone (model/compacted.js says which, and why not now).
import { html, nothing } from '/vendor/lit-all.min.js';
import { UNDO, tokensOf, undoOf } from './model/compacted.js';

export const COMPACTED_CSS = `
/* the words, the figures with Undo, what else the line has: beside each other, or under where there is no room */
.cmp-l { flex: 1; min-width: 0; white-space: normal; display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; }
.cmp-did { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; }
.cmp-fig { white-space: nowrap; font-variant-numeric: tabular-nums; color: var(--bx-text); }
.bx .cmp-undo { display: inline-flex; align-items: center; gap: 4px; padding: 0 6px; min-height: 0; height: 20px; font: inherit; letter-spacing: inherit; }
.cmp-undo bx-icon { flex: none; }
.cmp-err { color: var(--bx-danger); }
.cmp-line > .bxc-ng { align-self: flex-start; margin-top: 2px; }
`;

/** didView(session, run, step, detail): the figures and the undo of a compaction's line (nothing: the step says neither). */
export function didView(session, run, step, d) {
  const t = tokensOf(d), u = undoOf(session, run, step, d);
  if (!t && !u) return nothing;
  // (a disabled button takes no pointer: its tip is its wrapper's)
  return html`<span class="cmp-did" data-did>${t ? html`<span class="cmp-fig" data-tokens data-tip=${t.tip}>${t.text}</span>` : nothing}${u && u.state === 'queued' ? html`<span role="status" data-undo-queued>${UNDO.queued}</span>`
    : u ? html`<span data-tip=${u.tip || nothing}><button class="cmp-undo" data-undo=${step} ?disabled=${u.state !== 'can'} aria-label=${u.state === 'cannot' ? `${UNDO.label}. ${u.tip}` : UNDO.label}
      @click=${() => session.undoCompaction(run, step)}><bx-icon name="undo" aria-hidden="true"></bx-icon>${UNDO.label}</button></span>` : nothing}${u && u.err ? html`<span class="cmp-err" role="alert">${u.err}</span>` : nothing}</span>`;
}
