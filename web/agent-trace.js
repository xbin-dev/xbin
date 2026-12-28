/**
 * agent-trace.js — "Diagnose context" in a tile's window (D355, host H1):
 * every place there that opens the context debugger on a tile agent
 * session, and what it opens. The debugger itself is loaded only when one
 * is used (/vendor/trace/open.js, then its host wiring and the kit).
 *
 *   tabMenu(f, e, ref, acts)      the right-click (and the keyboard's menu key, Shift+F10) on a tab of the
 *                                 window: Rename…, Diagnose context, End session or Close — the window's own
 *                                 <bx-menu>, at the pointer or under the tab
 *   diagnoseTab(f, t, extra)      the debugger on a tab's session (an Agent tab, a sub-agent's, a past one's)
 *   recentItems(f, r, acts)       a Recent sessions row's menu (the launcher): Open, Resume, Diagnose context
 *   agentDiagnose(a, b, {at})     the Agent tab's ChatCtx.diagnose (chat kit revision 8): a sub-agent's card on
 *                                 its own session, a message's request and Why? on this one
 *   agentKey(a, e)                Ctrl/⌘+Shift+D in the Agent tab: the debugger on the conversation in view
 *   diagnoseButton(a)             the Agent tab's own entry, in its status row (where its session's state and
 *                                 actions are; AgTT's conversation bar says the same word): Diagnose — on a
 *                                 live, ended or past session, by mouse, keyboard or touch
 *   openSessionTrace(st, extra)   the debugger on a session ({kind: 'session' | 'history', id}); a ref it opens
 *                                 in the host (a sub-agent's session) shows that session's tab
 *
 * Who sees an entry: the window lists the person's own sessions (GET
 * /term/sessions answers the caller's; a past one is theirs) — exactly who
 * may read a session's trace (docs/protocol/trace.md §Transports) — so
 * every agent session there has one; a shell has none (it has no
 * conversation), nor a session not started yet.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { openTrace, WORDS, isTraceKey, shortcutWord, msgRef } from '/vendor/trace/open.js';

export { WORDS as TRACE_WORDS, isTraceKey };

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };

/** traceOf(t): what a tab's debugger opens on — {kind, id} — or null (a shell, a session not started yet). */
export function traceOf(t) {
  if (!t || t.kind !== 'agent') return null;
  if (t.history) return { kind: 'history', id: t.history };
  return t.id ? { kind: t.ended ? 'history' : 'session', id: t.id } : null;
}

/**
 * openSessionTrace(st, extra): the debugger on a session. extra: {at, view,
 * title, show(id) → bool}: show opens a session in the host (its tab) when
 * the debugger asks to (a sub-agent's session node).
 */
export function openSessionTrace(st, extra = {}) {
  const show = extra.show;
  return openTrace({ kind: st.kind, id: st.id, at: extra.at || '', view: extra.view || '', title: extra.title || '',
    ctx: show ? { openInHost: (ref) => { const m = /^session:(.+)$/.exec(ref || ''); return m ? !!show(m[1]) : false; } } : null });
}

// a window's way to show a session: its tab (open({session}) finds a live one, or the transcript of an ended one)
const showIn = (f) => (id) => { if (typeof f.open !== 'function') return false; f.open({ session: id }); return true; };

/** diagnoseTab(f, t, extra): the debugger on tab t's session. */
export function diagnoseTab(f, t, extra = {}) {
  const st = traceOf(t);
  if (!st) return null;
  return openSessionTrace(st, { title: extra.title || t.name || t.label || '', ...extra, show: showIn(f) });
}

/**
 * tabMenu(f, e, pane, ref, acts): a tab's menu. acts: {rename(i), close(ref),
 * addTiles(i, rect)} — the window's own actions (frame-ide-view.js). A session
 * tab: Rename…, for an agent's Diagnose context, for a live one Add tiles…;
 * then End session (a live one: as
 * its × does) or Close (an ended one, a past one, any other tab).
 */
export function tabMenu(f, e, ref, acts) {
  e.preventDefault();
  e.stopPropagation();
  const i = ref.startsWith('s:') ? f._sessions.findIndex((t) => `s:${t.ref}` === ref) : -1;
  const t = i >= 0 ? f._sessions[i] : null;
  const items = [];
  if (t) items.push({ label: 'Rename…', icon: 'pencil', action: () => acts.rename(i) });
  if (traceOf(t)) items.push({ label: WORDS.item, icon: 'chart', hint: shortcutWord(), action: () => diagnoseTab(f, t, { title: acts.label || '' }) });
  const live = t && t.id && !t.ended && !t.history, el = e.currentTarget;
  if (live && acts.addTiles) items.push({ label: 'Add tiles…', icon: 'grid', action: () => acts.addTiles(i, el.isConnected ? el.getBoundingClientRect() : null) });
  if (items.length) items.push({ kind: 'sep' });
  items.push(live ? { label: 'End session', icon: 'stop', danger: true, action: () => acts.close(ref) } : { label: 'Close', icon: 'xmark', action: () => acts.close(ref) });
  // a right-click opens at the pointer; the keyboard's menu key under the tab
  const at = e.type === 'contextmenu' && (e.clientX || e.clientY) ? { x: e.clientX, y: e.clientY } : { anchor: e.currentTarget.getBoundingClientRect() };
  f._menu = { items, ...at, sheet: SHEET.matches };
}

/** isMenuKey(e): the keyboard's way to a context menu — the menu key, Shift+F10 */
export const isMenuKey = (e) => e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey);

/**
 * recentItems(f, r, acts): a Recent sessions row's menu (frame-launcher.js):
 * Open the transcript, Resume where the agent can reopen it, Diagnose
 * context. acts: {open(r), resume(r)}.
 */
export function recentItems(f, r, acts) {
  const items = [{ label: 'Open the transcript', icon: 'doc', action: () => acts.open(r) }];
  if (r.loadable && !r.resumeGone) items.push({ label: 'Resume', icon: 'play', action: () => acts.resume(r) });
  items.push({ label: WORDS.item, icon: 'chart', action: () => openSessionTrace({ kind: 'history', id: r.id }, { title: r.name || '', show: showIn(f) }) });
  return items;
}

/** recentMenu(f, e, r, acts): that menu at the pointer (a right-click on the row). */
export function recentMenu(f, e, r, acts) {
  e.preventDefault();
  f._menu = { items: recentItems(f, r, acts), x: e.clientX, y: e.clientY, sheet: SHEET.matches };
}

// ---- the Agent tab (<bx-agent>) --------------------------------------------------------------

// the Agent tab's session, as the debugger reads it
const agentTrace = (a) => (a.history ? { kind: 'history', id: a.history } : a.session ? { kind: a.ended ? 'history' : 'session', id: a.session } : null);
// the Agent tab asks its window to show a session (bx-agent-open, as a sub-agent's card's open does)
const agentShow = (a) => (id) => { a.dispatchEvent(new CustomEvent('bx-agent-open', { detail: { id: String(id) }, bubbles: true, composed: true })); return true; };

/**
 * agentDiagnose(a, b, {at}): ChatCtx.diagnose of the Agent tab. A sub-agent's
 * card (an agent block, its ref the sub-agent's session): that session. A
 * subagent call (Claude's Task: a tool block with children): this session,
 * the call selected. A message: this session, the message selected — 'request'
 * in the request inspector, 'why' with "Ask why" (view 'why').
 */
export function agentDiagnose(a, b, o = {}) {
  const at = o.at || 'context';
  if (b.kind === 'agent' && b.ref) return openSessionTrace({ kind: 'session', id: String(b.ref) }, { title: b.title || '', show: agentShow(a) });
  const st = agentTrace(a);
  if (!st) return null;
  const title = a.chatCtx?.agentName || '';
  if (b.kind === 'tool') return openSessionTrace(st, { at: `tool:${b.rec?.id || ''}`, title, show: agentShow(a) });
  // a message is named as the debugger's sources name it (open.js msgRef)
  return openSessionTrace(st, { at: msgRef(b), view: at === 'why' ? 'why' : at === 'request' ? 'inspector' : '', title, show: agentShow(a) });
}

/** agentKey(a, e): Ctrl/⌘+Shift+D in the Agent tab — the debugger on its conversation (nothing before it started). */
export function agentKey(a, e) {
  if (!isTraceKey(e)) return;
  const st = agentTrace(a);
  if (!st) return;
  e.preventDefault();
  e.stopPropagation();
  openSessionTrace(st, { title: a.chatCtx?.agentName || '', show: agentShow(a) });
}

/** diagnoseButton(a): the Agent tab's status row's Diagnose (nothing before a session started: no conversation yet). */
export function diagnoseButton(a) {
  const st = agentTrace(a);
  if (!st) return nothing;
  return html`<button class="diagnose" data-diagnose aria-label=${WORDS.item} data-tip=${`${WORDS.itemTitle} (${shortcutWord()})`}
    @click=${() => openSessionTrace(st, { title: a.chatCtx?.agentName || '', show: agentShow(a) })}><bx-icon name="chart"></bx-icon>${WORDS.diagnose}</button>`;
}
