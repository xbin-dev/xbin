// native/compacted.js — under a compaction's line in the app, in both native
// views, a line of its own: what the context came to ("41.2k tokens → 14.1k
// tokens") with Undo right after it on the one that can be undone (model/
// compacted.js; the web's is compacted-line.js). Every compaction's figures
// stand there, so nothing moves when Undo goes from one to another.
import { html, nothing } from '/vendor/xb-native.js';
import { rev } from './caps.js';
import { UNDO, tokensOf, undoOf } from '../model/compacted.js';

const small = (words, tone = 'muted') => html`<text style="footnote" tone=${tone}>${words}</text>`;

/**
 * didOf(session, b): b a compaction's block — {said, row}: row the figures,
 * Undo, and under them why it can't be undone now, that it waits for the
 * turn's end, or why it was refused; said the figures for the compaction's
 * own line in an app without a small plain button, which has no row ('' in
 * any other, and for a step that doesn't say them).
 */
export function didOf(session, b) {
  const d = b.detail || {}, step = String(b.id).replace(/^s/, ''), t = tokensOf(d), figs = t ? t.text : '';
  if (!rev('button', 3)) return { said: figs, row: nothing };
  const u = undoOf(session, b.run, step, d);
  if (!figs && !u) return { said: '', row: nothing };
  const words = !u ? '' : u.state === 'queued' ? UNDO.queued : u.state === 'cannot' ? u.tip : u.err;
  return { said: '', row: html`<stack axis="h" gap="s" align="center">${figs ? small(figs) : nothing}${u && u.state !== 'queued'
    ? html`<button icon="undo" size="s" style="plain" ?disabled=${u.state === 'cannot'} ?busy=${u.state === 'busy'} @tap=${() => session.undoCompaction(b.run, step)}>${UNDO.label}</button>` : nothing}</stack>${words ? small(words, u.err ? 'danger' : 'muted') : nothing}` };
}
