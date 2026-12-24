// ws/store.js — the workspace agent's page as a model: its state and
// everything it does that isn't drawing. Both views stand on it — the web
// page (ws/page.js, lit and the chat kit) and the app's native view
// (native/ws.js, /vendor/xb-native.js) — so a session switch, a staged
// scope, a model's what-if, a refused change, the notebook, the banners and
// what the composer takes are one behaviour, drawn twice (D233, D235;
// API.md §Workspace mode → The page).
//
// No lit, no DOM. A view gives it:
//   paint()        draw again
//   post(msg)      ask xbin's chrome (ws/dock.js builds the messages): the
//                  web posts to the dock that frames it, the native view
//                  asks the app (xbin.native.agent)
//   frame(fn)      the Session's repaint clock (optional)
//   summarised     keep the summarised turns readable (D322): the Session
//                  pages in the compacted messages too, flagged — both views
//                  draw them dimmed (the native view where the app draws
//                  `muted`, vocabulary D324; an older app leaves it off and
//                  shows them not, as before)
//   hooks          what only a view can do, each optional: reset() (a new
//                  session is in view: forget the scroll window),
//                  filled(text) (the composer was filled: put the cursor in
//                  it), context() (a context chip arrived), renaming(id),
//                  whatCan() (the "what can it do" lists are shown)
//
// It grants nothing: a request, a start, a change set are opened in the
// chrome by id; pausing and resuming are the chrome's.
import { Session } from '../model/session.js';
import { busy } from '../model/fold.js';
import { ws, call, state as readState } from './api.js';
import * as dock from './dock.js';
import { W, CHOICES, quotaOf, composerState, clock, slug as slugOf, agentCard, requestCard, possessive } from './words.js';
import { compose, reviewable } from './place.js';
import * as SM from './scope-model.js';

export const errOf = (r, dflt) => (r && r.data && r.data.error) || dflt || `error ${r ? r.status : ''}`;

/** A request the chrome can open: xbind's own id (`ref`), not one the brief's own button confirms (ws/place.js). */
export { reviewable };

export function createStore({ paint = () => {}, post = () => false, frame = null, hooks = {}, summarised = false } = {}) {
  const S = {
    state: null, sessions: [], sel: null, err: '',
    cards: null, conn: null, full: null, fullErr: '', empty: null, sd: new Map(),
    view: 'chat', pop: '', whatCan: false,
    scope: { view: 'tree', filter: 'all', ticks: new Set(), expanded: new Set(), pick: '', what: null, refused: null, busy: false, err: '', focus: '' },
    ses: { renaming: null, err: '' },
    nb: { pages: [], open: '', page: null, editing: false, draft: null, confirm: false, err: '', busy: false },
    context: null, drafts: new Map(), sending: false, sendErr: '', heldErr: '',
    conn0: 'live', lostAt: 0, updating: false, afterUpdate: null, loadedAt: 0,
    bags: new Map(), rev: 0, said: '',
    ctx: { busy: '', err: '' }, // the context's pop-over: a compaction asked for from it ('sending' | 'queued': it waits for the turn's end)
    // xbin's chrome docks what waits where the input is (D302): it said it can (dockAware), and whether it shows one now
    dockAware: false, docked: false, awaitTurn: false,
    // the person chose "Or tell your agent what to do instead…" on what waited (D335): {sel, ids} — xbind's ids of what
    // waited then, in the session in view; the message they send next takes its place (sent with it as `instead`)
    instead: null,
  };
  const hook = (name, ...a) => (typeof hooks[name] === 'function' ? hooks[name](...a) : undefined);
  let layout = { at: new Map(), head: [], tail: [], live: {}, plan: null, waits: [] };

  // a refresh asked for by several events in a row is one read
  const timers = {};
  function soon(what, ms = 120) {
    clearTimeout(timers[what]);
    timers[what] = setTimeout(() => (what === 'cards' ? loadCards() : what === 'sessions' ? loadSessions() : what === 'conn' ? loadBudget() : loadState()), ms);
  }

  const session = new Session(`/api/${globalThis.xbin?.self ?? ''}`, {
    change: () => connChanged(),
    runs: () => soon('sessions'),
    // a run's change moves what its conversation holds: the strip's context (D332) is read again with the connection, once a burst is over
    event: (ev) => { if (ev.type === 'run') { if (ev.run === S.sel) { soon('cards'); soon('conn', 1500); } soon('sessions'); } },
    reset: () => soon('cards'),
    ...(frame ? { frame } : {}),
  }, { deltas: true, page: 50, compacted: !!summarised });

  const bag = (k) => { let b = S.bags.get(k); if (!b) { if (S.bags.size > 60) S.bags.delete(S.bags.keys().next().value); S.bags.set(k, (b = {})); } return b; };

  // ---- loading ---------------------------------------------------------------------------------

  async function loadState() {
    const r = await readState();
    if (r.ok) S.state = r.data;
    paint();
  }

  async function loadSessions() {
    const r = await ws.sessions();
    if (!r.ok) { S.err = errOf(r, 'The sessions could not be read.'); paint(); return; }
    S.sessions = r.data.sessions || [];
    paint();
  }

  async function loadCards() {
    if (S.sel == null) return;
    const id = S.sel;
    const r = await ws.cards(id);
    if (!r.ok || S.sel !== id) return;
    const before = S.cards;
    S.cards = r.data;
    sayChanges(before, S.cards);
    paint();
  }

  async function loadConnection() {
    const s = current();
    if (!s) return;
    const [b, f] = await Promise.all([ws.connection(s.id), s.handle ? ws.fullConnection(s.handle) : Promise.resolve(null)]);
    if (S.sel !== s.id) return;
    if (b.ok) S.conn = b.data;
    if (f && f.ok) { S.full = f.data; S.fullErr = ''; S.rev++; /* the cards say tiles by xbind's names */ } else S.fullErr = f ? errOf(f, 'xbin could not say which tiles are connected.') : '';
    paint();
  }

  // the backend's connection alone — its budget moves with every turn (D332); xbind's full view, the names, stays
  async function loadBudget() {
    const s = current();
    if (!s) return;
    const b = await ws.connection(s.id);
    if (S.sel === s.id && b.ok) { S.conn = b.data; paint(); }
  }

  async function loadEmpty() {
    const id = S.sel;
    const r = await ws.empty(id);
    if (S.sel === id) { S.empty = r.ok ? r.data : null; paint(); }
  }

  const current = () => S.sessions.find((s) => s.id === S.sel) || null;

  // given: what boot read of the conversation already ({view, cards, empty}); the rest of it then comes when it
  // comes — which tiles and which model are connected waits for xbin's connector, and nobody waits for that to type
  async function select(id, given = null) {
    S.sel = id;
    // a draft written while no session was in view (what the loading state handed over to a boot that failed) is the
    // first shown session's
    if (S.drafts.has(null)) { if (!S.drafts.get(id)) S.drafts.set(id, S.drafts.get(null)); S.drafts.delete(null); }
    S.cards = null; S.conn = null; S.full = null; S.empty = null; S.sd.clear(); S.pop = ''; S.view = 'chat'; S.whatCan = false;
    S.instead = null; // (another conversation: what waited in the last one is no business of a message here)
    S.ctx = { busy: '', err: '' };
    if (given) { S.cards = given.cards || null; S.empty = given.empty || null; }
    hook('reset');
    paint();
    try { await session.select(id, given && given.view); } catch (e) { S.err = String(e.message || e); }
    S.loadedAt = Date.now();
    ws.putPrefs({ lastSession: id });
    const rest = [S.cards ? null : loadCards(), loadConnection(), S.empty ? null : loadEmpty()];
    if (!given) await Promise.all(rest);
  }

  /**
   * opened(): its person opened the view again, on the session in view — said
   * to the backend as a pick says it (PUT /ws/prefs {lastSession}), so a
   * session idle past its mark is summarised before they type (D317). The
   * app's native view sends it when the app shows it again (D324); a pick and
   * the first boot already do (select).
   */
  function opened() {
    if (S.sel == null) return null;
    return ws.putPrefs({ lastSession: S.sel });
  }

  /**
   * boot(): the state, the sessions and the conversation to show, from one
   * answer (POST /ws/boot, D415): the page's entry asked for it while this
   * was on its way (boot.js askBoot: globalThis.wsBooted, taken once); the
   * app's native view, and Try again, ask here. What it leaves out — xbind
   * refused it, or the backend has no such route — is asked for by itself,
   * and its refusal is said.
   */
  async function boot() {
    let b = globalThis.wsBooted;
    globalThis.wsBooted = null;
    if (!b) { const r = await call('/ws/boot', { method: 'POST', body: {} }); b = r.ok ? r.data : {}; }
    const got = (d) => (d ? { ok: true, status: 200, data: d } : null);
    const state = async () => { // (a paused or turned-off agent is refused its own state: xbind says it to the page — api.js state())
      if (!b.state) return readState();
      if (!b.state.delegation && b.state.delegationError) { const d = await ws.delegation(); if (d.ok && d.data) b.state.delegation = d.data; }
      return got(b.state);
    };
    const [st, list, prefs] = await Promise.all([state(), got(b.sessions) || ws.sessions(), got(b.prefs) || ws.prefs()]);
    if (st.ok) S.state = st.data;
    let sessions = list.ok ? list.data.sessions || [] : [];
    if (!sessions.some((s) => s.main)) {
      const m = await ws.main();
      if (!m.ok) { S.err = errOf(m, 'Your agent could not start a session.'); paint(); return; }
      sessions = [m.data.session, ...sessions];
    }
    S.sessions = sessions;
    const last = prefs.ok && prefs.data.lastSession;
    // a conversation the chrome asked for meanwhile (a notification's) in place of the last one; one that isn't here is said
    const want = wanted;
    wanted = null;
    booted = true;
    const has = (id) => sessions.some((s) => s.id === id);
    const show = want != null && has(want) ? want : has(last) ? last : sessions.find((s) => s.main).id;
    const given = show === b.session && b.view ? b : null;
    if (!given) await session.start(); // (the live stream opens on the conversation at once where its view is here)
    await select(show, given);
    if (S.state && !S.state.models) loadState(); // (the models: the connector asks each provider which it has)
    if (want != null && !has(want)) gone();
  }

  // ---- a conversation the chrome names (xbin:agent-conversation: a notification's xbin/agent#c=<id>, D347) ------
  // Before the first session is shown, boot shows it in its place; after, it is shown as a pick in the switcher shows
  // it — the list read again first when it doesn't hold it (a conversation begun since it was read). One that isn't
  // the person's, or is gone, opens the switcher saying so.
  let wanted = null, booted = false;
  function gone() { S.pop = 'sessions'; S.ses.err = W.conversationGone; paint(); }
  async function showConversation(id) {
    if (typeof id !== 'number' || !Number.isSafeInteger(id)) return false;
    if (!booted) { wanted = id; return true; }
    if (!S.sessions.some((s) => s.id === id)) await loadSessions();
    if (!S.sessions.some((s) => s.id === id)) { gone(); return false; }
    S.view = 'chat'; S.ses.err = '';
    sessions.pick(id);
    return true;
  }

  // ---- the conversation's changes, said once (the web's polite live region) ----------------------

  function announce(text) { S.said = text; paint(); }
  function sayChanges(before, after) {
    if (!before) return;
    const old = new Map((before.requests || []).map((q) => [q.id, q.state]));
    for (const q of after.requests || []) {
      if (!old.has(q.id) && (q.state === 'pending' || q.state === 'proposed')) return announce(`A request waits for your approval: ${q.title || q.kind}.`);
      if (old.has(q.id) && old.get(q.id) !== q.state && q.state !== 'running') return announce(`${q.title || 'A request'}: ${requestCard(q, Date.now(), tileName).head}`);
    }
    const was = new Map((before.agents || []).map((a) => [a.id, `${a.status}:${a.waits}`]));
    for (const a of after.agents || []) {
      if (was.get(a.id) !== `${a.status}:${a.waits}`) { const w = agentCard(a, Date.now(), tileName); return announce(`${w.tile}: ${w.word}.`); }
    }
  }

  // ---- the connection: reconnecting, xbin updating, back --------------------------------------------

  {
    const chunk = session.live.chunk.bind(session.live);
    session.live.chunk = (t) => { const r = chunk(t); if (r === 'bye') { S.updating = true; paint(); } return r; };
  }
  function connChanged() {
    const c = session.conn;
    if (c !== S.conn0) {
      if (c === 'reconnecting') S.lostAt = Date.now();
      if (c === 'live') {
        if (S.updating) { S.updating = false; S.afterUpdate = { at: Date.now() }; }
        S.lostAt = 0;
        soon('cards'); soon('sessions'); soon('state');
      }
      S.conn0 = c;
    }
    paint();
  }
  const offline = () => !S.updating && session.conn !== 'live' && !!S.lostAt && Date.now() - S.lostAt > CHOICES.offlineAfterMs;
  const delegation = () => (S.state && S.state.delegation) || {};
  const paused = () => !!delegation().paused;

  // ---- the composer ------------------------------------------------------------------------------

  /** place(): the session's cards set into what the conversation shows now (ws/place.js) — {shown, layout}. */
  function place() {
    const shown = session.shown();
    layout = compose(shown.blocks, S.cards, shown.run, { words: W });
    return { shown, layout };
  }

  function fill(text, focus = true) {
    S.drafts.set(S.sel, text);
    paint();
    if (focus) hook('filled', text);
  }

  async function send(text) {
    text = String(text || '').trim();
    if (!text || S.sel == null || S.sending) return false;
    const cs = composerNow();
    if (cs.disabled || cs.hold) return false;
    const c = S.context && !S.context.none ? (S.context.tile ? { tile: S.context.tile } : { screen: S.context.screen }) : null;
    const instead = insteadIds(); // (written instead of deciding what waited: it goes with the message, D335)
    S.sending = true; S.sendErr = ''; paint();
    const r = await ws.send(S.sel, text, Math.random().toString(36).slice(2), c, instead);
    S.sending = false;
    if (r.status === 409 && r.data && r.data.code === 'agent-off') {
      // the agent's switch is off (xbind said which): the transcript has the line, the words stay here, unsent
      S.sendErr = r.data.error || 'Your agent is off: nothing was sent.';
      await Promise.all([loadState(), loadEmpty()]); // (the empty state says the switch too: GET /ws/empty → off)
      paint();
      return false;
    }
    if (!r.ok) { S.sendErr = errOf(r, 'The message was not sent.'); paint(); return false; }
    S.context = null;
    if (instead.length) S.instead = null;
    if ((S.drafts.get(S.sel) || '').trim() === text) S.drafts.set(S.sel, '');
    S.whatCan = false;
    // the turn this message starts counts as running from here, before the run says so: an approval that waits is not
    // put in the composer's place between the send and the turn (D302) — until the run is seen at work, or the agent
    // has answered after it (a turn quicker than this answer), or ten seconds passed
    S.awaitTurn = { users: userCount() };
    clearTimeout(timers.awaitTurn);
    timers.awaitTurn = setTimeout(() => { S.awaitTurn = false; paint(); }, 10000);
    paint();
    return true;
  }

  const userCount = () => (session.current() ? session.shown().blocks.filter((b) => b.k === 'user').length : 0);
  const hasUserMessage = () => { const v = session.current(); return !!(v && session.shown().blocks.some((b) => b.k === 'user')); };

  function composerNow() {
    const v = session.current();
    const blocks = v ? session.shown().blocks : [];
    return composerState({
      paused: paused(), off: delegation().workspace === false,
      quota: quotaOf(S.state), conn: session.conn, updating: S.updating, offline: offline(),
      empty: !blocks.some((b) => b.k === 'user'), asking: !!(layout.live && layout.live.ask), brief: !!(layout.live && layout.live.brief),
      waits: S.dockAware && waits().length > 0, instead: insteadIds().length > 0,
    });
  }

  // ---- what waits, docked by xbin's chrome where the input is (D302) ---------------------------------

  /** waits(): what waits for the person's approval in the conversation in view, oldest first — [{kind, id}] (xbind's ids). */
  const waits = () => (S.sel != null && S.view === 'chat' && layout.waits) || [];
  /**
   * dockWaits(): what the chrome is told (ws/dock.js waitsMessage) — the ids
   * of what waits here, whether the agent's turn runs, whether the composer
   * holds a draft, and which of the ids the turn running now filed (turn:
   * the chrome holds those until it ends, D381): it decides how to show the
   * approval where the input is. Nothing else of the page reaches it.
   */
  function dockWaits() {
    const v = session.current();
    const running = !!(v && busy(v.run.status));
    if (S.awaitTurn && (running || answered(S.awaitTurn.users))) S.awaitTurn = false; // (the run says it from here)
    const queued = v ? session.queued().length > 0 : false; // (a message queued for when the turn ends starts the next one)
    return { ids: waits().map((w) => w.id), busy: running || queued || S.sending || !!S.awaitTurn, draft: !!String(S.drafts.get(S.sel) || '').trim(),
      turn: running ? waits().filter((w) => w.turn).map((w) => w.id) : [],
      run: v && v.run ? Number(v.run.id) || null : null }; // the conversation on screen: the chrome's Diagnose context opens on it (D355)
  }
  // the agent answered after the person's newest message: the transcript holds more of their messages than `users`, and the
  // last line is not theirs
  function answered(users) {
    const blocks = session.current() ? session.shown().blocks.filter((b) => b.k !== 'draft' && !String(b.id).startsWith('draft-')) : [];
    const last = blocks[blocks.length - 1];
    return blocks.filter((b) => b.k === 'user').length > users && !!last && last.k !== 'user';
  }
  /** onDocked({expanded, instead}): the chrome shows (or no longer shows) an approval in the input's place — the composer hides meanwhile. */
  function onDocked(d) {
    S.dockAware = true;
    S.docked = !!d.expanded;
    insteadFrom(d);
    paint();
  }

  // ---- written instead of deciding (D335) ------------------------------------------------------------
  // The person chose "Or tell your agent what to do instead…" on what waits (the chrome's xbin:agent-docked {instead}:
  // the web's dock; the app's own control, native/ws.js): the message they send next in this conversation takes the
  // place of what waited THEN — its ids go with it, and the agent withdraws them before that turn. Anything else the
  // chrome says (an approval shown again, the caret handed over after a decision) disarms; so does another conversation
  // (select), the message itself (send), and nothing of those ids waiting any more (insteadIds).

  /** insteadFrom(d): armed with what waits now — by the chrome's `instead`; else disarmed. */
  function insteadFrom(d) {
    const ids = d && d.instead ? waits().map((w) => w.id) : [];
    S.instead = ids.length ? { sel: S.sel, ids } : null;
  }
  /** onInstead(d): insteadFrom, drawn (the native view: the app says it beside its docked approval). */
  function onInstead(d) { insteadFrom(d); paint(); }
  /** insteadIds(): the ids the next message takes the place of — those armed in this conversation that still wait here. */
  function insteadIds() {
    const a = S.instead;
    if (!a || a.sel !== S.sel) return [];
    const now = new Set(((S.sel != null && layout.waits) || []).map((w) => w.id));
    return a.ids.filter((id) => now.has(id));
  }

  /** hint(): the standing line under the composer — a state's note, else the nudge until the first message ('' after). */
  function hint() {
    const cs = composerNow();
    if (cs.note) return cs.note;
    return !hasUserMessage() && !cs.disabled ? (S.empty && S.empty.hint) || W.hint : '';
  }

  /** stop(): end the turn; takeBack(id): a queued message comes back into the composer. */
  const stop = () => ws.stop(S.sel);
  function takeBack(id) {
    const q = session.queued().find((x) => String(x.id) === String(id));
    if (q) { ws.takeBack(S.sel, q.id); fill(q.text || '', true); }
  }

  /**
   * replies(): the quick replies above the composer, from what the
   * conversation waits on — "Go ahead" / "Change the plan" while the plan
   * waits for a go, the choices of the question that waits: [{id, label,
   * send | fill, primary}]. They are the agent's suggestions: a tap fills
   * the composer, to edit or send — it never sends by itself (xbin D241).
   */
  function replies() {
    const out = [];
    const take = (b) => { if (b && b.kind === 'host' && b.type === 'replies') (b.data.choices || []).forEach((c, i) => out.push({ id: `go:${i}`, label: c.label, send: c.send || '', fill: c.fill || '', primary: !!c.primary })); };
    for (const e of layout.at.values()) { (e.replace || []).forEach(take); e.after.forEach(take); }
    layout.tail.forEach(take);
    const a = layout.live && layout.live.ask;
    const choices = a && a.kind === 'ask' && a.schema ? a.schema.properties.answer.enum || [] : [];
    choices.forEach((c, i) => out.push({ id: `ask:${i}`, label: c, send: c, fill: '', primary: false }));
    return out;
  }
  function reply(id) {
    const r = replies().find((x) => x.id === id);
    if (!r) return false;
    fill(r.send || r.fill || r.label);
    return true;
  }

  // ---- the context chip (xbin:agent-context) ---------------------------------------------------------

  function tileName(path) {
    const t = S.full && (S.full.tiles || []).find((x) => x.tile === path);
    return (t && t.name) || path;
  }
  function onContext(c) {
    // (the tile's name is read when it is drawn and sent: the chrome may say this before xbind's view of the tiles is here)
    S.context = c.none ? null : c.tile ? { tile: c.tile } : { screen: c.screen };
    paint();
    hook('context');
  }
  function dropContext() { S.context = null; paint(); }
  /** contextNow(): the chip as it is drawn — null, {screen}, or {tile, name, not, reason} (not: the session isn't connected to it). */
  function contextNow() {
    const c = S.context;
    if (!c) return null;
    if (!c.tile) return { screen: c.screen };
    const t = S.full ? (S.full.tiles || []).find((x) => x.tile === c.tile) : null;
    const not = !!(t && t.state !== 'connected');
    return { tile: c.tile, name: (t && t.name) || c.name || tileName(c.tile), not, reason: not ? t.reason || '' : '' };
  }

  // ---- requests and briefs ---------------------------------------------------------------------------

  /** review(q): ask the chrome to open a request (or a change set) by xbind's id; the chrome draws the grant. */
  function review(q) {
    const ok = post(q.kind === 'changeset' ? dock.openChangeset(q.ref) : dock.openRequest(q.ref));
    announce('xbin shows the request to review.');
    return ok;
  }
  /**
   * dismiss(q): the person's Dismiss on a decided request's card that kept a failure mark — kept by the backend
   * (`dismissedMs`), so the card is quiet on every device; the model is told nothing. → '' or the error to show.
   */
  async function dismiss(q) {
    const r = await ws.dismiss(S.sel, q.id);
    if (!r.ok) return errOf(r, 'It could not be dismissed.');
    await loadCards();
    announce(`${q.title || 'The request'}: dismissed.`);
    return '';
  }
  /** openNeeds(): ask the chrome to show the one batch of what waits (D250: a start to try again is there). */
  function openNeeds() {
    const ok = post(dock.openView('needs'));
    announce(ok ? 'xbin shows what waits for you.' : 'Open the workspace agent in xbin to see what waits.');
    return ok;
  }
  /** signIn(harness): ask the chrome for a coding agent's sign-in; the chrome draws it and tells us when the sign-ins changed. */
  function signIn(harness) {
    const ok = post(dock.openSignin(harness));
    announce(ok ? 'xbin shows the sign-in.' : 'Open the workspace agent in xbin to sign in.');
    return ok;
  }
  /** signinsChanged(): the chrome says the person's saved sign-ins changed — what a start would run on is read again. */
  function signinsChanged() { S.sd.clear(); S.rev++; paint(); }
  function startDefaults(b) {
    const key = `${b.id}:${b.harness || ''}:${b.updatedMs || 0}`;
    if (S.sd.has(key)) return S.sd.get(key);
    S.sd.set(key, null);
    ws.startDefaults(S.sel, b.id).then((r) => { if (r.ok) { S.sd.set(key, r.data); S.rev++; paint(); } });
    return null;
  }
  async function briefSave(b, vals) {
    const r = await ws.putBrief(S.sel, b.id, vals);
    if (!r.ok) return errOf(r, 'The brief was not saved.');
    await loadCards();
    return '';
  }
  async function briefStart(b) {
    if (b.state === 'asked') {
      const q = ((S.cards && S.cards.requests) || []).find((x) => x.brief === b.id && x.state === 'pending' && reviewable(x));
      if (q) { review(q); return ''; }
    }
    const r = await ws.startBrief(S.sel, b.id);
    if (!r.ok) return errOf(r, 'It could not be started.');
    if (r.data.request) post(dock.openRequest(r.data.request));
    await loadCards();
    return r.data.started === false && r.data.outcome ? r.data.outcome : '';
  }

  // ---- the scope panel -----------------------------------------------------------------------------

  async function openScope(o = {}) {
    S.pop = 'scope';
    const sc = S.scope;
    Object.assign(sc, { view: o.models ? 'models' : 'tree', err: '', what: null, refused: null, pick: '', busy: false });
    paint();
    if (!S.full) await loadConnection();
    sc.ticks = SM.initialTicks(S.full);
    sc.expanded = new Set(SM.tree(S.full, sc.ticks).filter((x) => x.box === 'mixed' || x.state === 'blocked').map((x) => x.id).slice(0, 3));
    sc.err = S.fullErr;
    paint();
  }
  const models = () => {
    const s = current();
    const list = ((S.state && S.state.models && S.state.models.models) || []).slice();
    if (s && s.model && !list.some((m) => m.id === s.model)) list.unshift({ id: s.model });
    return list;
  };
  async function pickModel(id) {
    const sc = S.scope, s = current();
    Object.assign(sc, { pick: id, what: null, err: '', view: 'whatif' });
    paint();
    if (!s || id === s.model) return;
    const [b, f] = await Promise.all([ws.connection(s.id, id), s.handle ? ws.fullConnection(s.handle, id) : Promise.resolve(null)]);
    if (sc.pick !== id) return;
    if (!b.ok) { sc.err = errOf(b, 'xbin could not say what would change.'); paint(); return; }
    sc.what = SM.whatIf(b.data, f && f.ok ? f.data : null, s.model);
    if (sc.what.refused) { sc.refused = sc.what.refused; sc.view = 'refused'; }
    paint();
  }
  async function switchModel() {
    const sc = S.scope, s = current();
    if (!s || !sc.pick) return;
    sc.busy = true; paint();
    const r = await ws.patch(s.id, { model: sc.pick });
    sc.busy = false;
    if (r.status === 409 && r.data.code === 'model_taint') {
      sc.refused = SM.refusedWords({ model: r.data.model || sc.pick, orgs: r.data.orgs || [], reason: r.data.reason || '', current: s.model });
      sc.view = 'refused';
    } else if (!r.ok) sc.err = errOf(r, 'The model was not changed.');
    else { S.pop = ''; await loadSessions(); await loadConnection(); }
    paint();
  }
  // a held session (GET /ws/sessions → held) moves back to the model it was on
  async function moveHeld(model) {
    const s = current();
    if (!s) return;
    const r = await ws.patch(s.id, { model });
    S.heldErr = r.ok ? '' : errOf(r, 'The session could not move.');
    await loadSessions();
    paint();
  }
  // (from: 'held' — the held banner's offer, whose error the banner shows; else the scope panel's)
  async function newSessionOn(model, from = 'scope') {
    const r = await ws.newSession(S.sel, { model });
    if (!r.ok) { const err = errOf(r, 'A new session could not be started.'); if (from === 'held') S.heldErr = err; else S.scope.err = err; paint(); return; }
    S.heldErr = '';
    S.sessions = [...S.sessions, r.data.session];
    await select(r.data.session.id);
  }
  async function applyScope() {
    const sc = S.scope, s = current();
    sc.busy = true; paint();
    const r = await ws.patch(s.id, { scope: SM.scopeOf(S.full, sc.ticks) });
    sc.busy = false;
    if (!r.ok) { sc.err = errOf(r, 'The scope was not changed.'); paint(); return; }
    S.pop = '';
    await loadSessions(); await loadConnection(); loadEmpty();
  }
  /** scope: the panel's own moves (staged until Apply); a view adds its keys and its way of closing. */
  const scope = {
    filter: (k) => { S.scope.filter = k; paint(); },
    selectAll: () => { S.scope.ticks = SM.allAllowed(S.full); paint(); },
    expand: (id) => { const x = S.scope.expanded; if (x.has(id)) x.delete(id); else x.add(id); S.scope.focus = 'o:' + id; paint(); },
    tickOrg: (id) => { S.scope.ticks = SM.toggleOrg(S.scope.ticks, S.full, id); S.scope.focus = 'o:' + id; paint(); },
    tickTile: (t) => { S.scope.ticks = SM.toggleTile(S.scope.ticks, S.full, t); S.scope.focus = 't:' + t; paint(); },
    models: () => { S.scope.view = 'models'; paint(); },
    back: () => { Object.assign(S.scope, { view: 'tree', pick: '', what: null }); paint(); },
    pick: (id) => pickModel(id),
    switchModel: () => switchModel(),
    newOn: (m) => newSessionOn(m),
    apply: () => applyScope(),
  };
  /** counts(): the chip's numbers and xbin's sentence for the session in view. */
  function counts() {
    const s = current();
    const conn = (S.conn && S.conn.connection) || (s && s.connection) || {};
    return { ...(conn.counts || {}), summary: (S.conn && S.conn.summary) || (s && s.summary) || '' };
  }
  /** openContext(): the context's pop-over; summarise(): POST /compact, what /compact does — true once it is done or under way, false when refused (S.ctx.err says why) or queued behind the running turn (S.ctx.busy says so). */
  function openContext() { S.pop = 'context'; S.ctx = { busy: S.ctx.busy === 'queued' && running() ? 'queued' : '', err: '' }; paint(); loadBudget(); }
  async function summarise() {
    if (S.ctx.busy) return false;
    S.ctx = { busy: 'sending', err: '' }; paint();
    const r = await ws.compact(S.sel);
    const queued = !!(r.ok && r.data && r.data.queued);
    S.ctx = { busy: queued ? 'queued' : '', err: r.ok ? '' : errOf(r, 'Earlier turns were not summarised.') };
    soon('conn', 400);
    paint();
    return r.ok && !queued;
  }
  const running = () => { const v = session.current(); return !!(v && busy(v.run.status)); };
  const isPrivate = () => !!(S.full && S.full.model && S.full.model.private);
  /** budget(): how much of this conversation its model is sent again with each call — {tokens, window, windowFrom, inUse, setting, known?, assumed?, from} (D246, D332), or null. */
  const budget = () => (S.conn && S.conn.budget) || null;

  // ---- sessions -----------------------------------------------------------------------------------

  const sessions = {
    pick: (id) => { S.pop = ''; if (id !== S.sel) select(id); else paint(); },
    create: async () => {
      const r = await ws.newSession(S.sel);
      if (!r.ok) { S.ses.err = errOf(r, 'A new session could not be started.'); paint(); return; }
      S.sessions = [...S.sessions, r.data.session];
      await select(r.data.session.id);
    },
    renaming: (id) => { S.ses.renaming = id; paint(); hook('renaming', id); },
    rename: async (id, name) => {
      if (S.ses.renaming !== id) return;
      S.ses.renaming = null;
      name = String(name || '').trim();
      const s = S.sessions.find((x) => x.id === id);
      if (name && s && name !== s.name) { const r = await ws.patch(id, { name }); if (!r.ok) S.ses.err = errOf(r); await loadSessions(); }
      paint();
    },
    archive: async (id, on) => {
      const r = await ws.patch(id, { archived: on });
      if (!r.ok) { S.ses.err = errOf(r); paint(); return; }
      await loadSessions();
      if (on && id === S.sel) select(S.sessions.find((s) => s.main).id);
    },
  };

  // ---- the notebook ----------------------------------------------------------------------------------

  async function openNotebook() {
    S.view = 'notebook'; S.pop = '';
    Object.assign(S.nb, { open: '', page: null, editing: false, draft: null, confirm: false, err: '' });
    paint();
    const r = await ws.notebook(S.sel);
    S.nb.pages = r.ok ? r.data.pages || [] : [];
    S.nb.err = r.ok ? '' : errOf(r, 'The notebook could not be read.');
    paint();
  }
  const notebook = {
    close: () => { S.view = 'chat'; paint(); },
    list: () => openNotebook(),
    add: () => { Object.assign(S.nb, { open: '+', page: null, editing: true, draft: {}, err: '' }); paint(); },
    read: async (slug) => {
      Object.assign(S.nb, { open: slug, page: null, editing: false, draft: null, confirm: false, err: '' });
      paint();
      const r = await ws.page(slug, S.sel);
      if (r.ok) S.nb.page = r.data.page; else S.nb.err = errOf(r, 'The page could not be read.');
      paint();
    },
    edit: () => { Object.assign(S.nb, { editing: true, draft: {} }); paint(); },
    cancel: () => { if (S.nb.open === '+') return openNotebook(); Object.assign(S.nb, { editing: false, draft: null }); paint(); },
    confirm: (on) => { S.nb.confirm = on; paint(); },
    save: async () => {
      const n = S.nb, p = n.page, d = n.draft || {};
      const title = (d.title ?? (p ? p.title : '')).trim();
      const body = d.body ?? (p ? p.body || '' : '');
      if (!title && n.open === '+') { n.err = 'Give the page a title.'; paint(); return; }
      n.busy = true; paint();
      const slug = n.open === '+' ? slugOf(title) : n.open;
      const r = await ws.putPage(slug, { title, body, base: p ? p.version : 0 });
      n.busy = false;
      if (r.status === 409) { n.err = 'The page changed since you opened it. Your text is still here: read the page again before you save.'; paint(); return; }
      if (!r.ok) { n.err = errOf(r, 'The page was not saved.'); paint(); return; }
      await notebook.read(slug);
    },
    drop: async () => {
      const r = await ws.dropPage(S.nb.open);
      if (!r.ok) { S.nb.err = errOf(r); paint(); return; }
      openNotebook();
    },
  };

  function showWhatCan() { S.whatCan = true; S.pop = ''; S.view = 'chat'; if (!S.empty) loadEmpty(); paint(); hook('whatCan'); }

  // ---- the page's states --------------------------------------------------------------------------------

  /** banners(): what stops the agent, each a glyph, its words and what still works: [{key, tone, icon, bold, text, more?, button?: {label, act}, buttons?: [{key, label, act}]}]. */
  function banners() {
    const out = [];
    const d = delegation();
    if (d.workspace === false) out.push({ key: 'off', tone: 'bad', icon: 'power', bold: 'Turned off for this workspace.', text: 'An admin can turn it back on.' });
    if (d.paused) out.push({ key: 'paused', tone: 'warn', icon: 'pause', bold: `Paused by you${d.pausedAt ? ` at ${clock(Date.parse(d.pausedAt))}` : ''}.`, text: '' });
    const q = quotaOf(S.state);
    if (q) out.push({ key: 'quota', tone: 'warn', icon: 'clock', bold: 'Today’s limit is used up.', text: q.words, more: q.raise });
    const held = current() && current().held;
    if (held) { // it can't go on on its model: why, and the ways forward (the backend refuses every call meanwhile)
      const h = SM.heldWords(held);
      out.push({ key: 'held', tone: 'bad', icon: 'lock', bold: h.bold, text: h.text, more: S.heldErr || '',
        buttons: [...(h.back ? [{ key: 'back', label: h.back.label, act: () => moveHeld(h.back.model) }] : []), { key: 'new', label: h.fresh.label, act: () => newSessionOn(h.fresh.model, 'held') }] });
    }
    if (S.updating) out.push({ key: 'updating', tone: 'info', icon: 'refresh', bold: 'xbin is updating.', text: 'Back in about a minute.' });
    else if (offline()) out.push({ key: 'offline', tone: 'warn', icon: 'signal', bold: 'Can’t reach the workspace.', text: `Showing what was loaded at ${clock(S.loadedAt)}.`, button: { label: 'Try now', act: () => session.live.resync() } });
    if (S.afterUpdate) {
      const ag = (S.cards && S.cards.agents) || [];
      const cut = ag.filter((a) => a.status === 'stopped' || a.status === 'lost');
      const went = ag.filter((a) => ['starting', 'running', 'idle'].includes(a.status));
      const n = cut.length + went.length;
      out.push({ key: 'updated', tone: 'info', icon: 'refresh', bold: `xbin was updated at ${clock(S.afterUpdate.at)}.`,
        text: n ? `${went.length} of ${n} tile agents continued.${cut.length ? ` ${cut.map((a) => possessive(tileName(a.tile))).join(', ')} could not.` : ''}` : '',
        button: { label: 'OK', act: () => { S.afterUpdate = null; paint(); } } });
    }
    return out;
  }

  /** needs(): how many things wait for the person in this agent — requests and change sets to review, tile agents that ask, the agent's own question. */
  function needs() {
    const c = S.cards || {};
    const reqs = (c.requests || []).filter((q) => q.state === 'pending' || q.state === 'proposed').length;
    const agents = (c.agents || []).filter((a) => a.waits && ['starting', 'running', 'idle'].includes(a.status)).length;
    return reqs + agents + (layout.live && layout.live.ask ? 1 : 0);
  }

  /** working(): tile agents at work now (the activity line counts them). */
  const working = () => ((S.cards && S.cards.agents) || []).filter((a) => a.status === 'running' || a.status === 'starting').length;

  /**
   * activeAgents(): this session's tile agents that wait for the person or
   * are at work — {list: [{a, w}] (w: their card's words, agentCard — the
   * same ticking time), those that wait first; needs, working: the counts,
   * one that waits counted only as waiting}. The strip's chip and its
   * pop-over, whatever the conversation's scroll (D313).
   */
  function activeAgents() {
    const now = Date.now();
    const all = ((S.cards && S.cards.agents) || []).map((a) => ({ a, w: agentCard(a, now, tileName) }));
    const needs = all.filter((x) => x.w.waits);
    const work = all.filter((x) => !x.w.waits && (x.a.status === 'running' || x.a.status === 'starting'));
    return { list: [...needs, ...work], needs: needs.length, working: work.length };
  }

  /**
   * wire(): what keeps the page current without a person — xbind's own
   * events (a request decided, a change set, the switches: read again what
   * they name) and the tick that moves running times and turns a dropped
   * connection into "can't reach". Returns the function that stops both.
   */
  function wire() {
    let off = null;
    try { off = globalThis.xbin?.events?.on((ev) => { if (ev && ev.type === 'delegate') { const op = ev.data && ev.data.op; if (op === 'state') soon('state'); else { soon('cards'); soon('sessions'); } } }); } catch { /* no events here */ }
    const t = setInterval(() => { if (offline() || session.conn !== 'live' || ((S.cards && S.cards.agents) || []).some((a) => a.status === 'running')) paint(); }, CHOICES.tick);
    return () => { clearInterval(t); if (typeof off === 'function') off(); };
  }

  return {
    S, session, bag, soon, get layout() { return layout; }, place,
    loadState, loadSessions, loadCards, loadConnection, loadEmpty, current, select, boot, opened, announce, showConversation,
    offline, paused, delegation, fill, send, stop, takeBack, composerNow, hint, hasUserMessage, replies, reply, waits, dockWaits, onDocked, onInstead, insteadIds,
    tileName, onContext, dropContext, contextNow, review, dismiss, openNeeds, chrome: (msg) => post(msg), startDefaults, signIn, signinsChanged, briefSave, briefStart,
    openScope, models, scope, counts, openContext, summarise, isPrivate, budget, sessions, openNotebook, notebook, showWhatCan,
    banners, needs, working, activeAgents, wire, busy: () => { const v = session.current(); return !!(v && busy(v.run.status)); },
  };
}
