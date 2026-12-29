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
 *   keyboard(a) → stop()  follows a.hadLine: its message line has the keyboard,
 *                    or had it until the person went to what opens the session
 *                    again (its tiles' list, its tab's menu, a question of the
 *                    window). What was pressed there is gone afterwards and the
 *                    keyboard with it: the window gives it back then
 *                    (frame-start.js messageAgain)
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

const typed = (el) => !!el?.matches?.('textarea, select, iframe, [contenteditable], input:not([type="radio"], [type="checkbox"])');

export function keyboard(a) {
  // (a move of the keyboard inside one shadow root is not heard outside it)
  const own = a.renderRoot, frame = a.getRootNode(), roots = [...new Set([own, frame, document])];
  const on = (e) => {
    const path = e.composedPath(), at = path[0], inside = (...names) => path.some((n) => names.includes(n.localName));
    if (path.includes(own)) {
      if (inside('bx-chat-composer')) { if (e.type === 'focusin') a.hadLine = at.localName === 'textarea'; } else if (!inside('bx-session-tiles', 'bx-agent-switch')) a.hadLine = false;
    } else if (!path.includes(frame) || (e.type === 'focusin' && typed(at))) a.hadLine = false; // (elsewhere on the page, or typing somewhere else in this window; not a tab, a menu or a question)
  };
  for (const r of roots) for (const t of ['focusin', 'pointerdown']) r.addEventListener(t, on, true);
  return () => { for (const r of roots) for (const t of ['focusin', 'pointerdown']) r.removeEventListener(t, on, true); };
}

export async function takeBackRestart(a) {
  const r = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(a.session)}/restart`, { method: 'DELETE' }).catch(() => null);
  if (r && !r.ok && r.status !== 404) a._error = (await r.json().catch(() => ({}))).error || `could not take it back (${r.status})`; // (404: it happened, or somebody else did)
  a._refetch();
}
