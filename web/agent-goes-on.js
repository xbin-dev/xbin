/**
 * agent-goes-on.js — an agent session is opened again as another (more
 * tiles, another sign-in, a picker; docs/protocol/agents.md, "A session
 * opened again"), and its tab goes on: the same <bx-agent>, its box with what
 * is typed there, the keyboard where it was.
 *
 *   heard(a)         the log says something: once it says which session takes
 *                    this one's place, the window is told (bx-agent-goes-on
 *                    {to}, '' when none could after all)
 *   gone(a, err)     a read answered 404: true when that session is another
 *                    now, which the window is told of too
 *   goesOn(a)        the window gave it the new session: what was said stays on
 *                    screen until the new one's agent is up (it replays the
 *                    conversation as it starts), then its log is read
 *   between(a)       it is on its way from one to the other
 *
 *   takeBackRestart(a)  the restart that waits for the turn's end is taken
 *                    back (DELETE …/restart): every client sees it go
 */
const tell = (a, to) => a.dispatchEvent(new CustomEvent('bx-agent-goes-on', { bubbles: true, detail: { to } }));

export function heard(a) {
  const to = a._tx.st.to;
  if (to === (a._to || '')) return;
  a._to = to;
  tell(a, to);
}

export function gone(a, err) {
  if (between(a)) return true;
  if (!err.to) return false;
  if (a._to !== err.to) { a._to = err.to; tell(a, err.to); }
  return true;
}

export function between(a) {
  if (a.restarting || a._going) return true;
  const st = a.history ? null : a._tx?.st;
  return !!st && (!!st.to || st.status === 'exited' && !!st.restart); // (its log says which one; or its agent is gone, and what waited has begun)
}

export async function goesOn(a) {
  const id = a.session, wait = (ms) => new Promise((next) => { a._moved = next; setTimeout(next, ms); }); // (an event of the new one says sooner)
  const mine = () => a.isConnected && a.session === id;
  a._draftOwn = true; a._syncDraft(); // the words in the box are this session's
  a._going = id; a._to = ''; a.ended = false;
  a._error = ''; a._authErr = false; a._signedNote = ''; a._signedSeq = null; a._signinTerm = false;
  a.requestUpdate();
  for (;;) {
    const s = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(id)}`).then((r) => (r.ok ? r.json() : r.status === 404 ? 'gone' : null), () => null);
    if (!mine()) return;
    if (s === 'gone') { a._going = ''; a._gone(); return; }
    if (s && s.session.status !== 'starting') break;
    await wait(1000);
  }
  a._forget();
  a._tx.st.to = id; // (still the other one's log: a read of the new one's makes the digest anew)
  while (mine() && a._tx.st.to === id) { await a._open(); if (a._tx.st.to === id) await wait(1000); }
  if (!mine()) return;
  a._going = '';
  a._refetch();
  a.requestUpdate();
}

export async function takeBackRestart(a) {
  const r = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(a.session)}/restart`, { method: 'DELETE' }).catch(() => null);
  if (r && !r.ok && r.status !== 404) a._error = (await r.json().catch(() => ({}))).error || `could not take it back (${r.status})`; // (404: it happened, or somebody else did)
  a._refetch();
}
