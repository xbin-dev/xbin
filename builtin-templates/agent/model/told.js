// model/told.js — what the agent told its person and stays in front of them
// until it is done (notify_user; API-notifications.md "Telling a person"): how it stands,
// and "it is done", as every view says it. A call's result carries it as
// `notice` {id, state: open | done | again, level, needs, by?, at?}, on its
// block too; one that is quiet, or wasn't sent, has none: it is over once it
// was looked at. Pure and import-free.

export const TOLD = Object.freeze({
  open: 'Not done yet',
  know: 'Still open', // (nothing to do about it but to know it)
  done: 'Done',
  again: 'Told again since',
  act: 'Mark as done',
  tip: 'It goes from everyone\'s notifications',
  busy: 'Marking it as done',
});

/**
 * toldOf(session, b): what the card of the call b shows — null: nothing —
 * else {state: 'open' | 'busy' | 'done' | 'again', id, words, who: who marked
 * it ('' the agent, or it isn't), needs, can: the reader may mark it, err}.
 * session: a Session (its views, and notices: what was asked here).
 */
export function toldOf(session, b) {
  const n = b && b.notice;
  if (!n) return null;
  const mine = session.notices.get(String(n.id)) || {}, v = session.current();
  const state = n.state === 'open' && mine.done ? 'done' : n.state;
  const me = session.ui && session.ui.me ? session.ui.me() : '';
  const by = state === 'done' && n.state !== 'done' ? me : n.by || '';
  const who = state !== 'done' || !by || by === 'agent' ? '' : by === me ? 'you' : by;
  const can = state === 'open' && !!v && v.access !== 'viewer' && String(b.run || v.run.id) === String(v.run.id);
  return { state: state === 'open' && mine.busy ? 'busy' : state, id: n.id, words: state === 'done' && who ? `${TOLD.done}, by ${who}` : state === 'open' && !n.needs ? TOLD.know : TOLD[state] || '', who, needs: !!n.needs, can, err: state === 'open' ? mine.err || '' : '' };
}

/** toldKey(session, b): moves whenever toldOf's answer may, for a view that keeps a drawn row. */
export function toldKey(session, b) {
  const m = session.notices.get(String((b.notice || {}).id));
  return m ? `${!!m.busy}${!!m.done}${m.err || ''}` : '';
}
