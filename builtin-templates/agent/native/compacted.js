// native/compacted.js — under a compaction's line in the app, in both native
// views: what the context came to ("41.2k tokens → 14.1k tokens") and Undo
// on the one that can be undone (model/compacted.js; the web's is
// compacted-line.js). An app without a button in a notice has the figures.
import { html, nothing } from '/vendor/xb-native.js';
import { rev } from './caps.js';
import { UNDO, tokensOf, undoOf } from '../model/compacted.js';

/**
 * didOf(session, b): b a compaction's block — {said, bar}: bar the notice
 * with the figures and Undo (nothing: no undo is on offer), said the figures
 * for the line itself when no bar has them ('' none; an undo that waits for
 * the turn's end says so there).
 */
export function didOf(session, b) {
  const d = b.detail || {}, step = String(b.id).replace(/^s/, ''), t = tokensOf(d), figs = t ? t.text : '';
  const u = undoOf(session, b.run, step, d);
  if (!u || u.state === 'queued' || !rev('notice', 2)) return { said: u && u.state === 'queued' ? [figs, UNDO.queued.toLowerCase()].filter(Boolean).join(', ') : figs, bar: nothing };
  // (no tips here: why it can't be undone stands under the figures)
  const words = u.state === 'cannot' ? u.tip : u.err, small = rev('button', 3);
  return { said: '', bar: html`<notice tone=${u.err ? 'danger' : 'muted'} title=${figs && words ? figs : nothing} text=${words || figs}>
    <button icon="undo" size=${small ? 's' : nothing} style=${small ? 'bordered' : nothing} ?disabled=${u.state === 'cannot'} ?busy=${u.state === 'busy'} @tap=${() => session.undoCompaction(b.run, step)}>${UNDO.label}</button></notice>` };
}
