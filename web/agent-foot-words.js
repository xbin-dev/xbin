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
 * HOLD: what an approval says while the agent's turn that filed it still
 * runs (D381) — shown from the moment it is filed, everything on it that
 * opens or decides waiting, keeping its label and place. line: why and when
 * (the disabled controls' aria-describedby); sub: smaller, that the agent
 * may still change it — true of every kind (a plan, a call, several).
 * row: the tray's line on a row of those ids, whose buttons stay live (the
 * way out: xbind keeps no record of the turn, so the page's word holds the
 * foot and nothing else). The app says the same (AgentBridge.holdLine,
 * holdSub, holdRow; hack/agent-foot.test.mjs holds them equal).
 */
export const HOLD = Object.freeze({
  line: 'Available when your agent finishes its turn',
  sub: 'Until then your agent can still change or withdraw it.',
  row: 'Your agent can still change or withdraw this until it finishes its turn.',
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
 * restedNow(prev, waits): the ids the dock has shown alive — listed while
 * no turn ran, or not among what the running turn filed — prev and those of
 * this xbin:agent-waits ({ids, busy, turn}). Only ever added to: a request
 * is its running turn's filing before it is ever alive, never after, so a
 * page that names one again (its "running" painted before the person's
 * next message arrived, under load) holds nothing that was live (D381).
 */
export function restedNow(prev, w) {
  const out = new Set(prev || []);
  if (!w || !Array.isArray(w.ids)) return out;
  const now = new Set(w.busy && Array.isArray(w.turn) ? w.turn : []);
  for (const id of w.ids) if (!now.has(id)) out.add(id);
  return out;
}

/**
 * footState(o) → {state: 'none' | 'strip' | 'expanded', item, index, hold}:
 * what the foot shows. o: {items (footItems), busy (the turn runs), turn (the
 * ids the turn running now filed, as the page says them — a Set or array;
 * null: a page from before D381 said none), rested (restedNow: what was
 * shown alive — never held again), draft (the
 * composer holds one), aside (ids the person set aside), asked (the id the
 * person asked to see: the marker, Review, the next after a decision),
 * overlay (another of the dock's overlays is open: the sheet, the tray, the
 * menu, a plan's dialog), held (the item whose decision is under way here:
 * it stays until it says it is done)}.
 *
 * none: nothing waits here. strip: one line and Review — over a draft,
 * after the person set it aside, under an overlay. expanded: the approval
 * itself — when the person asked for it, or when nothing of the above
 * holds: from the moment it is filed (D381). hold: the turn running now
 * filed it — shown, but everything on it that opens or decides waits (HOLD
 * says why); at that turn's end it comes alive by itself, armed anew. One
 * an earlier turn filed is never held: a later turn (a tile agent's event,
 * xbin's update) leaves it as it is, live. A decision already under way
 * (held) is never held back, and a page that says no `turn` holds nothing.
 * The page's word only ever delays: it can keep this turn's filing waiting
 * in its own conversation's foot, never enable anything, and the tray stays
 * the way to it.
 */
export function footState({ items = [], busy = false, turn = null, rested = null, draft = false, aside = null, asked = '', overlay = false, held = null } = {}) {
  if (held) return { state: 'expanded', item: held, index: Math.max(0, items.findIndex((x) => x.id === held.id)), hold: false };
  if (!items.length) return { state: 'none', item: null, index: -1, hold: false };
  const set = (id) => !!(aside && aside.has(id));
  const wanted = asked ? items.find((x) => x.id === asked) : null;
  const item = wanted || items.find((x) => !set(x.id)) || items[0];
  const open = !overlay && (wanted ? true : !set(item.id) && !draft);
  const now = turn ? new Set(turn) : null;
  return { state: open ? 'expanded' : 'strip', item, index: items.indexOf(item), hold: !!busy && !!now && now.has(item.id) && !(rested && rested.has(item.id)) };
}
