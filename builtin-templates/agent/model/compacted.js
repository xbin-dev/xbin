// model/compacted.js — what a compaction did to the context, in figures, and
// its undo (API.md "Undoing a compaction"): the part of a compaction's line
// that every view says the same way. Why it ran is each view's own words
// (rules.js compactionWords, ws/words.js compactedLine). Pure and import-free.
//
// The step's detail: promptTokens → afterTokens (a step from before has no
// afterTokens: no figures), and once it is undone `undone` {promptTokens,
// afterTokens}, the figures the other way. Which one can be undone now is
// the view's `undo` {step, ok, why?, tokens, limit?, queued?}, one for a run,
// kept current by its `undo` events.

export const UNDO = Object.freeze({
  label: 'Undo',
  tip: 'The agent works from the whole conversation again',
  queued: 'Will be undone when the turn ends',
  undone: 'The summary of earlier turns was undone',
});

/** amount(n): a figure in short, as the backend's words have it (undo_compact.go amountWords): 980, 41.2k, 985k, 1.05M. */
export function amount(n) {
  const v = Math.max(0, Number(n) || 0), short = (x, per) => String(Math.round(x * per) / per);
  if (v < 1000) return String(Math.round(v));
  if (v < 99950) return `${short(v / 1000, 10)}k`;
  if (v < 999500) return `${short(v / 1000, 1)}k`;
  return `${short(v / 1e6, 100)}M`;
}
const exact = (n) => Math.round(Number(n) || 0).toLocaleString('en-GB');

/** isUndone(detail): the compaction was undone. */
export const isUndone = (d) => !!(d && d.undone);

/** tokensOf(detail): {text: "41.2k tokens → 14.1k tokens", tip: the exact figures}, or null when the step doesn't say, or folded nothing. */
export function tokensOf(d) {
  const f = (d && d.undone) || d;
  if (!d || !(d.messages > 0) || !(Number(f.promptTokens) > 0) || !(Number(f.afterTokens) > 0)) return null;
  return { text: `${amount(f.promptTokens)} tokens → ${amount(f.afterTokens)} tokens`,
    tip: `The context: ${exact(f.promptTokens)} tokens before, ${exact(f.afterTokens)} after` };
}

/**
 * undoOf(session, run, step, detail): what the line of the compaction step
 * offers — null: nothing (undone, not the newest, nothing to put back, or
 * who reads may not) — else {state: 'can' | 'cannot' | 'busy' | 'queued',
 * tip, err}. session: a Session (its views, and undos: what was asked here).
 */
export function undoOf(session, run, step, d) {
  const v = session.views.get(run), u = v && v.undo;
  if (!u || isUndone(d) || String(u.step) !== String(step) || v.access === 'viewer' || String(run) !== String(session.sel)) return null;
  const mine = session.undos.get(run), own = mine && String(mine.step) === String(step) ? mine : {};
  if (own.busy) return { state: 'busy', tip: '', err: '' };
  if (u.queued || own.queued) return { state: 'queued', tip: '', err: '' };
  return u.ok ? { state: 'can', tip: `${UNDO.tip} (${amount(u.tokens)} tokens)`, err: own.err || '' } : { state: 'cannot', tip: u.why || '', err: '' };
}

/** undoKey(session, run): moves whenever undoOf's answer for a step of run may: a view that keeps a drawn row redraws it then. */
export function undoKey(session, run) {
  const v = session.views.get(run), u = v && v.undo, m = session.undos.get(run);
  return `${u ? `${u.step}${u.ok}${u.why || ''}${u.tokens}${!!u.queued}` : ''}|${m ? `${m.step}${!!m.busy}${!!m.queued}${m.err || ''}` : ''}|${String(session.sel) === String(run)}`;
}
