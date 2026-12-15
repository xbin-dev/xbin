/**
 * agent-foot-words.js — the dock's foot (/vendor/agent-foot-words.js, D302):
 * what waits for the person's approval in the conversation on screen,
 * shown by xbin's own chrome where the input is — its words, and the pure
 * rule that says what the foot shows. The agent's page tells the dock which
 * ids wait there, whether its turn runs and whether its composer holds a
 * draft (agent-page-words.js pageMessage: xbin:agent-waits); everything
 * the foot SHOWS is xbind's: the ids are kept only where xbind lists them
 * as waiting for this person, titled as xbind names them (the batch's rows,
 * agent-start-words.js), and the approval itself is read from xbind by id.
 * Pure: no DOM, no lit (hack/agent-foot.test.mjs).
 */
import { batch } from './agent-start-words.js';

/** FOOT: the foot's own words. */
export const FOOT = Object.freeze({
  label: 'Waiting for your approval in this conversation',
  review: 'Review',
  // looks like the message box: what the person does instead of deciding now — it decides nothing by itself (D302);
  // the message they then send takes the place of what waited: the agent withdraws it before that turn (D335)
  tell: 'Or tell your agent what to do instead…',
  of: (i, n) => `${i} of ${n}`,
  loading: 'Reading it from xbin…',
});

/**
 * footItems(ids, store, gone): the page's ids that xbind lists as waiting
 * for this person — a pending request, a proposed change set — in the
 * page's order (oldest first), each once: [{kind: 'request' | 'changeset',
 * id, title, parts}] with xbind's title and facts (the batch's row). An id
 * xbind does not list is dropped: what the page says is never shown, and an
 * id of something that isn't waiting does nothing. gone: ids decided here,
 * kept out until xbind's lists say so too.
 */
export function footItems(ids, store, gone = null) {
  if (!Array.isArray(ids) || !ids.length || !store) return [];
  const rows = new Map(batch(store).filter((r) => r.review && (r.kind === 'request' || r.kind === 'changeset')).map((r) => [r.id, r]));
  const out = [];
  for (const id of new Set(ids)) {
    const r = rows.get(id);
    if (r && !(gone && gone.has(id))) out.push({ kind: r.kind, id, title: r.title, parts: r.parts || [] });
  }
  return out;
}

/**
 * footState(o) → {state: 'none' | 'strip' | 'expanded', item, index}: what
 * the foot shows. o: {items (footItems), busy (the turn runs), draft (the
 * composer holds one), aside (ids the person set aside), asked (the id the
 * person asked to see: the marker, Review, the next after a decision),
 * overlay (another of the dock's overlays is open: the sheet, the tray, the
 * menu, a plan's dialog), held (the item whose decision is under way here:
 * it stays until it says it is done)}.
 *
 * none: nothing waits here. strip: one line and Review — while the turn
 * runs, over a draft, after the person set it aside, under an overlay.
 * expanded: the approval itself, in the input's place — when the person
 * asked for it, or when nothing of the above holds.
 */
export function footState({ items = [], busy = false, draft = false, aside = null, asked = '', overlay = false, held = null } = {}) {
  if (held) return { state: 'expanded', item: held, index: Math.max(0, items.findIndex((x) => x.id === held.id)) };
  if (!items.length) return { state: 'none', item: null, index: -1 };
  const set = (id) => !!(aside && aside.has(id));
  const wanted = asked ? items.find((x) => x.id === asked) : null;
  const item = wanted || items.find((x) => !set(x.id)) || items[0];
  const open = !overlay && (wanted ? true : !set(item.id) && !busy && !draft);
  return { state: open ? 'expanded' : 'strip', item, index: items.indexOf(item) };
}
