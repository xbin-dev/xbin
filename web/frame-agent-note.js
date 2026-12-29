/**
 * frame-agent-note.js — what a coding agent is doing on a tile, said on the
 * tile (D301), and the tile's loading bar. Split from bx-frame (its size
 * budget); `f` is the BxFrame, which calls these from a few hook lines.
 *
 * The note is a slim strip of xbin's chrome along the bottom of the frame
 * (inside .frame-wrap, under the iframe, never over it: the iframe is that
 * much shorter while it shows, and the tile can't draw in it). It speaks of
 * the person's OWN agent sessions on the tile — GET /term/sessions?cwd=
 * <tile>&compact=1, the caller's sessions only, kind "agent" (a guided
 * sign-in's shell never is one); with several=1, so also those of another
 * tile that work on this one too: they say on how many more they work, and
 * their button goes to their tab, in that tile's window — seeded when the
 * frame mounts on a tile that has one, patched in place by `term` op `status` events, listed again
 * on the directory's other ops, and asked again for the session's last line
 * when a status arrives that it doesn't hold already (a listing read after
 * the change said it: nothing to ask) and every few seconds while one works
 * and the tile is on screen (never while the browser tab is hidden). One
 * state a session:
 *
 *   needs you  waiting_permission, a permission or question unanswered
 *              (pending, questions > 0) — "needs your answer", Answer — or
 *              needsSignin — "needs you to sign in", Sign in;
 *   failed     error, after it worked while this page watched;
 *   working    running | starting | cancelling — "is working on this tile";
 *   finished   idle after it worked while this page watched (seen busy, or
 *              its turn count moved): it leaves when the person opens it,
 *              dismisses it, or after a minute.
 *
 * The strip shows the most urgent session (needs you, failed, working,
 * finished; the listing's order within one), "N agents" when several have
 * something to say, and a button that opens the tile window on it
 * (open({session})). It hides while the window is open on that session
 * (the window says it), and × hides it for the session's current state.
 * Two frames of one tile share the store: what one acknowledges, both do.
 *
 * The loading bar: while the iframe's document has not fired `load` (the
 * first load, every reload or re-navigation), a thin indeterminate bar at
 * the top edge, shown only past ~300 ms (a CSS animation delay).
 */
import { html, css, nothing, keyed, unsafeCSS } from 'lit';
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js'; // the workspace's live marks (D313): the strip wears them
import { agentProviders } from '/vendor/frame-launcher.js';
import { onReconnect } from '/vendor/events-socket.js';
import { revealed } from '/vendor/agent-chrome-words.js'; // (hidden characters in text that isn't xbin's, shown)
import { isSeveral, isGuest, eventHere, worksOn, tilesWord, listWords } from '/vendor/several.js';
import { goTo } from '/vendor/frame-several.js';

const POLL_MS = 4000;      // the last line, at most this often, while a session works and its tile is seen
const FINISHED_MS = 60000; // "finished" leaves by itself after a minute
const BUSY = new Set(['running', 'starting', 'cancelling']);
const WORKED = new Set(['running', 'cancelling', 'waiting_permission']); // a turn ran: what makes a later idle "finished"
const RANK = { answer: 4, signin: 4, error: 3, working: 2, finished: 1 };

// What the strip says of each state — the words the app is to use too
// (D301 states the contract: which fields decide each state) — and the
// workspace's live mark it wears (D313: the same line and the same rule as
// every card that works or waits for the person).
const WORDS = {
  working: { word: 'is working on this tile', short: 'working', tone: 'work', mark: 'bx-working agent', button: 'Open', verb: 'Open' },
  answer: { word: 'needs your answer', short: 'needs you', tone: 'warn', mark: 'bx-needs-you', icon: 'bell', button: 'Answer', verb: 'Answer' },
  signin: { word: 'needs you to sign in', short: 'sign in', tone: 'warn', mark: 'bx-needs-you', icon: 'bell', button: 'Sign in', verb: 'Sign in to' },
  error: { word: 'failed', short: 'failed', tone: 'danger', icon: 'error', button: 'Open', verb: 'Open' },
  finished: { word: 'finished', short: 'finished', tone: 'ok', icon: 'check', button: 'Open', verb: 'Open' },
};
export const ORIGIN_WORDS = 'started by your workspace agent';

// ---- the store: one per tile on the page, shared by its frames ----

const stores = new Map(); // tile → {cwd, frames, rows: Map<id, entry>, …}
const storeOf = (cwd) => {
  let s = stores.get(cwd);
  if (!s) stores.set(cwd, (s = { cwd, frames: new Set(), rows: new Map(), unknown: new Map(), notMine: new Set(), asking: null, again: false, poll: 0, fin: 0, lastEv: null }));
  return s;
};
const attached = new WeakMap(); // frame → its store
function storeFor(f) {
  const s = attached.get(f);
  if (s && s.cwd === f.src) return s;
  s?.frames.delete(f); // a frame whose src changed: the new tile's store
  const n = storeOf(f.src);
  n.frames.add(f);
  attached.set(f, n);
  return n;
}

const glance = (cwd) => fetch(`/api/xbin/term/sessions?cwd=${encodeURIComponent(cwd)}&compact=1&several=1`)
  .then((r) => (r.ok ? r.json() : null)).catch(() => null);

// refresh(s): the listing again — one at a time; asked while one is out, it
// runs once more after it (that one may predate what was asked about)
function refresh(s) {
  if (s.asking) { s.again = true; return s.asking; }
  const asked = performance.now();
  s.asking = glance(s.cwd).then((rows) => {
    s.asking = null;
    if (Array.isArray(rows)) apply(s, rows, asked);
    if (s.again) { s.again = false; return refresh(s); }
    schedulePoll(s);
  });
  return s.asking;
}

function apply(s, rows, asked) {
  const listed = new Set();
  for (const r of rows) {
    if (r?.kind !== 'agent' || typeof r.id !== 'string') continue;
    listed.add(r.id);
    let e = s.rows.get(r.id);
    if (!e) s.rows.set(r.id, (e = { id: r.id, ackTurn: Number(r.turn) || 0, turn: Number(r.turn) || 0, seenBusy: false, state: '', hidden: '', at: 0, last: '' }));
    e.provider = r.provider || '';
    e.origin = r.origin || '';
    e.tiles = isSeveral(r) ? r.tiles : null; // all of them, the one whose window has its tab first
    e.parent = r.parent || ''; // a sub-agent of that session (D345): its parent's tab says it needs you too
    if (typeof r.last === 'string') e.last = r.last;
    if (!(e.at > asked)) patch(e, r); // a status event newer than this listing keeps its word
    const early = s.unknown.get(r.id); // its status came before this listing knew it
    if (early) { s.unknown.delete(r.id); if (early.at > asked) { patch(e, early.d); e.at = early.at; } }
  }
  for (const id of s.rows.keys()) if (!listed.has(id)) s.rows.delete(id);
  // a status this listing should have known and doesn't: another person's session (an admin hears everyone's)
  for (const [id, u] of s.unknown) if (u.at < asked) { s.unknown.delete(id); s.notMine.add(id); }
  changed(s);
}

function patch(e, d) {
  e.status = String(d.status || '');
  e.pending = Number(d.pending) || 0;
  e.questions = Number(d.questions) || 0;
  e.needsSignin = d.needsSignin === true;
  if (d.turn != null) e.turn = Number(d.turn) || 0;
  if (WORKED.has(e.status) || e.pending + e.questions > 0) e.seenBusy = true;
}

// whether status event data d says what entry e holds: the status, the unanswered counts, the sign-in wait, the turn
const sameStatus = (e, d) => e.status === String(d.status || '') && e.pending === (Number(d.pending) || 0)
  && e.questions === (Number(d.questions) || 0) && e.needsSignin === (d.needsSignin === true)
  && (d.turn == null || e.turn === (Number(d.turn) || 0));

function stateOf(e) {
  if (e.status === 'exited') return '';
  if (e.needsSignin) return 'signin';
  if (e.status === 'waiting_permission' || e.pending + e.questions > 0) return 'answer';
  if (BUSY.has(e.status)) return 'working';
  const worked = e.seenBusy || e.turn > e.ackTurn;
  if (e.status === 'error' && worked) return 'error';
  if (e.status === 'idle' && worked) return 'finished';
  return '';
}

// ack(e): the person has seen it finish — it says nothing until a new turn
function ack(e) { e.ackTurn = e.turn; e.seenBusy = false; e.state = stateOf(e); e.hidden = ''; }

function changed(s) {
  for (const e of s.rows.values()) {
    const st = stateOf(e);
    if (st === e.state) continue;
    e.state = st;
    e.hidden = ''; // a new state shows again, whatever was dismissed before
    if (st === 'finished') e.finAt = Date.now();
  }
  armFinished(s);
  schedulePoll(s);
  if (s.rows.size) names();
  for (const f of s.frames) f.requestUpdate();
}

// one timer a tile: the next "finished" to leave
function armFinished(s) {
  clearTimeout(s.fin); s.fin = 0;
  let next = Infinity;
  for (const e of s.rows.values()) if (e.state === 'finished' && e.hidden !== 'finished') next = Math.min(next, e.finAt + FINISHED_MS);
  if (next === Infinity || !s.frames.size) return;
  s.fin = setTimeout(() => {
    s.fin = 0;
    const now = Date.now();
    for (const e of s.rows.values()) if (e.state === 'finished' && e.finAt + FINISHED_MS <= now) ack(e);
    changed(s);
  }, Math.max(0, next - Date.now()) + 50);
}

// ---- the last line: asked again while a session works and the tile is seen ----

const seen = new WeakMap(); // frame → on screen (IntersectionObserver)
const io = typeof IntersectionObserver === 'function'
  ? new IntersectionObserver((entries) => {
    for (const x of entries) {
      seen.set(x.target, x.isIntersecting);
      const s = attached.get(x.target);
      if (s && x.isIntersecting) schedulePoll(s);
    }
  }) : null;
const watching = (s) => document.visibilityState === 'visible' && [...s.frames].some((f) => seen.get(f) !== false)
  && [...s.rows.values()].some((e) => e.state === 'working' && e.hidden !== 'working');
function schedulePoll(s) {
  if (s.poll || s.asking || !s.frames.size || !watching(s)) return;
  s.poll = setTimeout(() => { s.poll = 0; if (watching(s)) refresh(s); }, POLL_MS);
}
const everyStore = (fn) => { for (const s of stores.values()) if (s.frames.size) fn(s); };
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') everyStore((s) => { if (s.rows.size) refresh(s); }); });
onReconnect(() => everyStore(refresh)); // events sent while the socket was down are lost

// the coding agents' names as the catalog says them ("Claude Code", "opencode"…)
let catalog = null;
function names() {
  if (catalog) return;
  catalog = new Map();
  agentProviders().then((rows) => {
    for (const p of rows || []) if (p?.id) catalog.set(p.id, p.name || p.id);
    everyStore((s) => { for (const f of s.frames) f.requestUpdate(); });
  });
}
const nameOf = (id) => catalog?.get(id) || id || 'A coding agent';

// tabNeeds(f, id): whether the session's tab says "needs you" (D345) — 'self'
// when it waits for its person, 'child' when a sub-agent of it does, ''
// otherwise — from what the note knows (the person's own sessions here).
export function tabNeeds(f, id) {
  const s = storeFor(f), waits = (e) => e && (e.state === 'answer' || e.state === 'signin');
  if (waits(s.rows.get(id))) return 'self';
  for (const e of s.rows.values()) if (e.parent === id && waits(e)) return 'child';
  return '';
}

// noteState(f, id): what the strip would say of a session that works here — 'answer' | 'signin' | 'working' | 'error' |
// 'finished' | '' (idle, or not known here) — for the rows of the start screen and the + menu (frame-several.js).
export const noteState = (f, id) => storeFor(f).rows.get(id)?.state || '';

// noteSet(f): the tiles of the person's session on several that works here now, or null (the "Reload held" chip's words).
export function noteSet(f) {
  for (const e of storeFor(f).rows.values()) if (e.tiles && (e.state === 'working' || e.state === 'answer')) return e.tiles;
  return null;
}

// ---- the hooks bx-frame calls ----

// noteMount(f): from connectedCallback, after the window's restore started
export function noteMount(f) {
  const s = storeFor(f);
  io?.observe(f);
  Promise.resolve(f._restoring).catch(() => { }).then(() => {
    if (!f.isConnected) return;
    const s2 = storeFor(f);
    if (s2.rows.size || f._sessions.some((t) => t.kind === 'agent' && t.id && !t.ended && !t.history) || (f._guests || []).some((r) => r.kind === 'agent')) refresh(s2);
  });
  return s;
}

// noteUnmount(f): from disconnectedCallback — the tile's timers stop with its last frame
export function noteUnmount(f) {
  io?.unobserve(f);
  const s = attached.get(f);
  attached.delete(f);
  if (!s) return;
  s.frames.delete(f);
  if (!s.frames.size) { clearTimeout(s.fin); clearTimeout(s.poll); s.fin = s.poll = 0; }
}

// noteEvent(f, e): every `term` event of the frame's tile — a status op
// patches its session in place (and asks for its last line, unless the note
// holds that status already); any other op lists again. One event reaches
// each frame of the tile: handled once.
export function noteEvent(f, e) {
  if (e?.type !== 'term' || (e.component !== f.src && !eventHere(e, f.src))) return;
  const s = storeFor(f), d = e.data || {};
  if (s.lastEv === e) return;
  s.lastEv = e;
  if (d.op !== 'status') { refresh(s); return; }
  const r = s.rows.get(d.id);
  if (r) {
    // a status that says what the note holds, no listing out: a listing read after the change said it first, last
    // line and all — nothing to ask. (xbind says a summary once, when it changes, after a burst's 40 ms; a listing
    // the change's other op asked for — the agent's title is a rename — reads the session at once.)
    const known = !s.asking && sameStatus(r, d);
    r.at = performance.now(); patch(r, d); changed(s);
    if (!known) refresh(s);
    return;
  }
  if (typeof d.id === 'string' && !s.notMine.has(d.id)) { s.unknown.set(d.id, { d, at: performance.now() }); refresh(s); } // a session not listed here yet
}

// what the strip shows now: {e, count} or null
function noteView(f) {
  const s = storeFor(f);
  const inView = f._termOpen ? f._sessions[f._active]?.id ?? null : null;
  const list = [];
  for (const e of s.rows.values()) {
    if (!e.state) continue;
    if (e.id === inView) { // the window says it; a finished one is seen now
      if (e.state === 'finished') { ack(e); for (const x of s.frames) if (x !== f) x.requestUpdate(); }
      continue;
    }
    if (e.hidden !== e.state) list.push(e);
  }
  if (!list.length) return null;
  list.sort((a, b) => RANK[b.state] - RANK[a.state]); // stable: the listing's order within a state
  return { e: list[0], count: list.length };
}

function dismiss(f, e) {
  e.hidden = e.state;
  const s = storeFor(f);
  armFinished(s);
  if (e.state === 'working') { clearTimeout(s.poll); s.poll = 0; schedulePoll(s); } // its line isn't shown: not asked for (another's may be)
  for (const x of s.frames) x.requestUpdate();
}

function openOn(f, e) {
  const there = isGuest(e, f.src); // its tab is in its first tile's window
  Promise.resolve(there ? goTo(f, e) : f.open({ session: e.id })).then((ok) => {
    if (ok === false) return;
    if (e.state === 'finished') ack(e);
    changed(storeFor(f));
  });
}

// agentNote(f): the strip (inside .frame-wrap, after the iframe). The live
// region is always there, empty and 0 px tall while there is nothing to say,
// so a screen reader hears the note when it comes (one inserted with its
// words is often not read).
export function agentNote(f) {
  const v = noteView(f);
  return html`<div class=${'agent-note ' + (v ? `${WORDS[v.e.state].tone} ${WORDS[v.e.state].mark || ''}` : 'none')} role="status" aria-live="polite" aria-atomic="false"
      data-state=${v?.e.state ?? nothing} data-session=${v?.e.id ?? nothing}>${v ? strip(f, v) : nothing}</div>`;
}
// what it says of the session's state, and in a narrow frame: one on several tiles says on how many it works
const wordsOf = (e) => (e.tiles && e.state === 'working' ? { long: worksOn(e.tiles.length), short: `on ${tilesWord(e.tiles.length)}` } : { long: WORDS[e.state].word, short: WORDS[e.state].short });
function strip(f, { e, count }) {
  const w = WORDS[e.state], name = nameOf(e.provider), say = wordsOf(e);
  return html`<div class=${`an-row${e.tiles ? ' several' : ''}`}>
      <span class="an-mark" aria-hidden="true">${w.icon ? html`<bx-icon name=${w.icon}></bx-icon>` : html`<span class="an-pulse"></span>`}</span>
      <span class="an-name" title=${name}>${name}</span>
      <span class="an-state" title=${e.tiles ? listWords(e.tiles) : nothing}><span class="long">${say.long}</span><span class="short">${say.short}</span></span>
      ${e.origin === 'agent' ? html`<span class="an-origin" title=${ORIGIN_WORDS}>${ORIGIN_WORDS}</span>` : nothing}
      ${e.last ? html`<span class="an-last" data-own-words title=${`The coding agent's own last line, not checked by xbin: ${revealed(e.last)}`} aria-hidden="true">“${revealed(e.last)}”</span>` : nothing}
      <span class="an-grow"></span>
      ${count > 1 ? html`<span class="an-count">${count} agents</span>` : nothing}
      <button class="an-open" aria-label=${`${w.verb} ${name} on ${f.src}`} @click=${() => openOn(f, e)}>${w.button}</button>
      <button class="an-x" title="Dismiss" aria-label=${`Dismiss the note about ${name} on ${f.src}`} @click=${() => dismiss(f, e)}><bx-icon name="xmark"></bx-icon></button>
    </div>`;
}

// wrapClass(f): .frame-wrap's classes while the strip shows — a column the
// iframe shrinks in (fixed height), or grows by (auto-height)
export const wrapClass = (f) => (noteView(f) ? (f._autoHeight ? 'noted' : 'noted fixed') : '');

// ---- the loading bar ----

const loads = new WeakMap(); // frame → {n: reloads begun, done: the load key that fired load}
const loadOf = (f) => { let l = loads.get(f); if (!l) loads.set(f, (l = { n: 0, done: '' })); return l; };
const loadKey = (f) => `${f._frameKey ?? 0}|${f._frame?.url ?? ''}|${loadOf(f).n}`;
// the bar's own key leaves the URL out: the first load is one bar from the
// frame's first render, through its URL's resolving, to load
const barKey = (f) => `${f._frameKey ?? 0}|${loadOf(f).n}`;
// from _beginReload: a reload or re-navigation starts
export function loadBegan(f) { loadOf(f).n++; f.requestUpdate(); }
// from _onFrameLoad: the document in the iframe now fired load
export function frameLoaded(f) { loadOf(f).done = loadKey(f); f.requestUpdate(); }
export const isLoading = (f) => !f._frame || loadOf(f).done !== loadKey(f);
// a fresh element for each load: its animation delay starts again
export const loadBar = (f) => (isLoading(f) ? keyed(barKey(f), html`<div class="loadbar" aria-hidden="true"></div>`) : nothing);

// ---- the test surface (frame-testapi.js) ----

export function noteTestApi(f) {
  const v = noteView(f);
  const el = f.renderRoot?.querySelector('.agent-note:not(.none)');
  return {
    shown: !!(v && el),
    state: v?.e.state ?? '',
    session: v?.e.id ?? null,
    name: v ? nameOf(v.e.provider) : '',
    words: v ? wordsOf(v.e).long : '',
    origin: v?.e.origin === 'agent' ? ORIGIN_WORDS : '',
    last: v?.e.last ?? '',
    count: v?.count ?? 0,
    button: v ? WORDS[v.e.state].button : '',
    asking: !!storeFor(f).asking, // a listing is out
    // every session the note knows of: {id, state, status, hidden}
    sessions: [...storeFor(f).rows.values()].map((e) => ({ id: e.id, state: e.state, status: e.status, hidden: e.hidden, turn: e.turn })),
  };
}

// ---- styles (adopted by bx-frame) ----

export const noteCss = css`
  .frame-wrap.noted { display: flex; flex-direction: column; }
  .frame-wrap.noted.fixed { height: var(--bx-frame-height, 100%); }
  .frame-wrap.noted > iframe { flex: 1 1 auto; min-height: 0; }
  /* the agent note (D301): chrome under the page, above a failed build's overlay */
  .agent-note {
    container: bx-agent-note / inline-size;
    flex: none; position: relative; z-index: 10; box-sizing: border-box;
    height: var(--bx-titlebar-h, 28px); overflow: hidden;
    border-top: 1px solid var(--bx-border, #33353F);
    background: var(--bx-titlebar, #181921); color: var(--bx-text, #E9EAF0);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);
  }
  .agent-note.none { height: 0; border: 0; }
  /* (the right 14 px stay clear for an embedder's resize corner: the shell's card has one there) */
  .agent-note .an-row { display: flex; align-items: center; gap: 8px; height: 100%; min-width: 0; padding: 0 14px 0 10px; white-space: nowrap; }
  .agent-note .an-mark { flex: none; display: inline-flex; align-items: center; justify-content: center; width: 16px; height: 16px; }
  /* working: a still square in the agent field — the live line along the strip's top edge (bx-working agent, the
     workspace's one loop, D313) is what moves: the one thing on a tile whose page hasn't changed yet (a starter page)
     that says something is being done to it */
  .agent-note .an-pulse {
    width: 8px; height: 8px; box-sizing: border-box; border-radius: var(--bx-radius, 2px);
    background: var(--bx-part-tab-agent, #DB0072);
  }
  .agent-note .an-name { flex: none; min-width: 4ch; overflow: hidden; text-overflow: ellipsis; font-weight: 600; }
  .agent-note .an-state { flex: none; color: var(--bx-muted, #A3A6B6); }
  .agent-note .an-state .short { display: none; }
  .agent-note .an-origin { flex: 0 100 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; color: var(--bx-subtle, #8E91A2); }
  /* the session's last line is the coding agent's own words, never xbin's: quoted and slanted, as the chrome sets off an agent's words elsewhere */
  .agent-note .an-last { flex: 0 1000 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; color: var(--bx-muted, #A3A6B6); font-style: italic; }
  .agent-note .an-grow { flex: 1 1 0; min-width: 0; margin-left: -8px; }
  .agent-note .an-count {
    flex: none; box-sizing: border-box; height: 20px; padding: 1px 6px; color: var(--bx-muted, #A3A6B6);
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px);
  }
  .agent-note button {
    display: inline-flex; align-items: center; justify-content: center; flex: none; box-sizing: border-box;
    height: 22px; padding: 0 10px; cursor: pointer; white-space: nowrap;
    color: var(--bx-text, #E9EAF0); background: transparent;
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
  }
  .agent-note button:hover { background: var(--bx-control-hover, #33353F); }
  .agent-note button.an-x { width: 24px; height: 24px; padding: 0; border: 0; color: var(--bx-muted, #A3A6B6); }
  .agent-note button.an-x:hover { color: var(--bx-text, #E9EAF0); }
  .agent-note button:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
  /* it waits for the person: the waiting mark on the warning's tint (bx-needs-you), the warning tone the chrome gives what
     waits, and the button is the act */
  .agent-note.warn .an-mark, .agent-note.warn .an-state { color: var(--bx-warn, #F2994A); }
  .agent-note.warn .an-origin { color: var(--bx-muted, #A3A6B6); } /* (subtle on the warning's tint is under 4.5:1 at night) */
  .agent-note.warn button.an-open { border-color: transparent; font-weight: 600; color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); }
  .agent-note.warn button.an-open:hover { background: var(--bx-accent-hover, #A9B4FF); }
  .agent-note.ok .an-mark { color: var(--bx-ok, #A3CF5E); }
  .agent-note.danger .an-mark, .agent-note.danger .an-state { color: var(--bx-danger, #FF7A7A); }
  /* narrower: the last line goes, then who started it; the name, the state and the button stay */
  @container bx-agent-note (max-width: 720px) { .agent-note .an-last { display: none; } }
  @container bx-agent-note (max-width: 600px) { .agent-note .an-origin { display: none; } }
  @container bx-agent-note (max-width: 480px) { .agent-note .several .long { display: none; } .agent-note .several .short { display: inline; } }
  @container bx-agent-note (max-width: 440px) { .agent-note .an-count { display: none; } }
  @container bx-agent-note (max-width: 400px) { .agent-note .an-state .long { display: none; } .agent-note .an-state .short { display: inline; } .agent-note .an-name { flex-shrink: 1; } }
  /* the live marks (the line, the waiting rule and tint), the rules theme.css carries */
  ${unsafeCSS(liveCssText)}

  /* the loading bar: the document hasn't loaded; shown only past 300 ms, and
     still — what moves on a tile's edge is work going on (the live line) */
  .loadbar {
    position: absolute; top: 0; left: 0; right: 0; height: 2px; z-index: 8; overflow: hidden; pointer-events: none;
    opacity: 0; animation: bx-loadbar-in 1ms linear 300ms forwards;
  }
  .loadbar::before { content: ''; position: absolute; inset: 0; background: var(--bx-accent, #8C9BFF); opacity: 0.6; }
  @keyframes bx-loadbar-in { to { opacity: 1; } }
`;
