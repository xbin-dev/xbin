// ws/dock.js — the workspace agent's page and xbin's chrome around it: the
// whole of what they say to each other (API.md §Workspace mode → "The
// page and the chrome"; D232, D235).
//
// The page renders what a model wrote, so xbin treats it as untrusted: it
// never grants anything. It shows that something waits and asks the chrome
// — the dock that frames it (`<bx-agent-dock>`, or `/xbin/agent`) — to open
// it, by id. The chrome reads the id and nothing else, fetches the thing
// from xbind itself and draws the grant in a region this frame can't draw
// in. So every message out carries ids only:
//
//   page → chrome
//     xbin:agent-open-request   {id}               a request (a tile call, a
//                                                   tile agent's start, a new
//                                                   tile) xbind holds for the
//                                                   person's approval — its
//                                                   id is xbind's (`ref`)
//     xbin:agent-open-changeset {id}               an admin change set
//     xbin:open-session         {session, tile}    show a tile agent's
//                                                   session in its tile's
//                                                   window (D229; through
//                                                   xbin.openSession when the
//                                                   client has it)
//                               {session: "new",   open a new session of the
//                                tile, draft}      tile's own agent with their
//                                                   request as a draft, which
//                                                   the chrome labels as this
//                                                   page's suggestion (a redirect: "Hand
//                                                   this to <tile>'s own
//                                                   agent"); nothing is sent
//     xbin:agent-open           {view}             one of the chrome's own
//                                                   panels that change
//                                                   nothing: approvals (needs
//                                                   is the same one, D412) |
//                                                   activity — never
//                                                   Preferences
//     xbin:agent-open-docs      {href}             a page of xbin's docs
//                                                   (/docs/<name>.md#<part>)
//                                                   in a tab: a tip's Learn
//                                                   more (D414) — this frame
//                                                   opens none
//     xbin:agent-open-signin    {harness}          the sign-in for one coding
//                                                   agent (its id): the chrome
//                                                   draws the card and talks
//                                                   to xbind — nothing of a
//                                                   sign-in is ever in this
//                                                   page (D230)
//     xbin:agent-trace          {run | session, at?, view?}   the context
//                                                   debugger (D355) on a
//                                                   conversation of this
//                                                   agent's, or a tile agent's
//                                                   session
//     xbin:agent-waits          {ids, busy, draft,   what waits for the
//                                turn, run?}       person's approval in the
//                                                   conversation on screen
//                                                   (xbind's ids, oldest
//                                                   first, at most 16),
//                                                   whether the agent's turn
//                                                   runs, whether the
//                                                   composer holds a draft,
//                                                   and which of the ids the
//                                                   turn running now filed
//                                                   (turn: the chrome holds
//                                                   those until it ends,
//                                                   D381) — the chrome shows
//                                                   the first where the
//                                                   input is (D302), read
//                                                   from xbind by id
//   chrome → page
//     xbin:agent-signins        {}                 the person's saved
//                                                   sign-ins changed: read
//                                                   what a start would run on
//                                                   again
//     xbin:agent-context        {tile} | {screen}  what the dock was opened
//                                                   about: a tile's path, or
//                                                   a screen — offered as
//                                                   the composer's context
//                                                   chip
//     xbin:agent-docked         {expanded, focus?, whether the chrome shows
//                                instead?}          an approval in the
//                                                   input's place now: the
//                                                   page hides its composer
//                                                   meanwhile (D302); focus:
//                                                   the composer takes the
//                                                   caret; instead: the
//                                                   person chose to tell
//                                                   their agent what to do
//                                                   instead — their next
//                                                   message takes the place
//                                                   of what waits (D335)
//     xbin:agent-conversation   {id}               show this conversation
//                                                   (a session's id: a
//                                                   notification's link,
//                                                   xbin/agent#c=<id>,
//                                                   D347) — as a pick in the
//                                                   switcher shows it; one
//                                                   begun since the list was
//                                                   read is read again, one
//                                                   that is gone is said
//     xbin:agent-chrome         {left, right}      how many px of this
//                                                   page's top row, from each
//                                                   edge, the chrome's own
//                                                   parts lie over (D412):
//                                                   the row keeps clear of
//                                                   them; ROOM until it said
//     xbin:agent-show           {view}             the chrome's ⋯ asks for
//                                                   one of this page's views:
//                                                   notebook | can
//
// A message in is taken only from the window that frames this page, read
// strictly (a path, a short name), and decides nothing: a context chip is
// an offer the person can remove. Pure but for `post` and `listen`.

/** The message names, in one place. */
export const MSG = Object.freeze({
  openRequest: 'xbin:agent-open-request',
  openChangeset: 'xbin:agent-open-changeset',
  openSession: 'xbin:open-session',
  context: 'xbin:agent-context',
  openSignin: 'xbin:agent-open-signin',
  signins: 'xbin:agent-signins',
  waits: 'xbin:agent-waits',
  docked: 'xbin:agent-docked',
  conversation: 'xbin:agent-conversation',
  trace: 'xbin:agent-trace',
  docs: 'xbin:agent-open-docs',
  chrome: 'xbin:agent-chrome',
  show: 'xbin:agent-show',
});

/** ROOM: what the row keeps free at each end until the chrome has said (px): its icon; Approvals with a count, ⋯ and ×. */
export const ROOM = Object.freeze({ left: 40, right: 152 });
const ROOM_MAX = 1200;
/** chromeOf(data): the chrome's xbin:agent-chrome, read strictly — {left, right}, two whole numbers of px — or null. */
export function chromeOf(data) {
  if (!data || typeof data !== 'object' || data.type !== MSG.chrome) return null;
  const ok = (n) => Number.isSafeInteger(n) && n >= 0 && n <= ROOM_MAX;
  return ok(data.left) && ok(data.right) ? { left: data.left, right: data.right } : null;
}
/** makeRoom(room, doc): the row's insets (ws/css.js reads them), on the document: the loading state's row and the page's are the same. */
export function makeRoom(room, doc = globalThis.document) {
  if (!room || !doc || !doc.documentElement) return;
  doc.documentElement.style.setProperty('--wsp-left', `${room.left}px`);
  doc.documentElement.style.setProperty('--wsp-right', `${room.right}px`);
}

/** showOf(data): the view of this page's the chrome's ⋯ asks for — 'notebook' | 'can' — or ''. */
export const showOf = (data) => (data && typeof data === 'object' && data.type === MSG.show && ['notebook', 'can'].includes(data.view) ? data.view : '');

/** docsMessage(href): ask the chrome for a page of xbin's docs in a tab of its own, or null for anything else. */
export const docsMessage = (href) => (typeof href === 'string' && /^\/docs\/[a-z0-9-]+(?:\/[a-z0-9-]+)*\.md(?:#[a-z0-9-]+)?$/.test(href) ? { type: MSG.docs, href } : null);

/** conversationOf(data): the chrome's xbin:agent-conversation, read strictly — the session's id (a number), or null. */
export function conversationOf(data) {
  if (!data || typeof data !== 'object' || data.type !== MSG.conversation) return null;
  const id = typeof data.id === 'number' ? String(data.id) : data.id;
  return typeof id === 'string' && /^[0-9]{1,15}$/.test(id) ? Number(id) : null;
}

/** WAITS_MAX: the most ids xbin:agent-waits carries (the chrome reads no more: agent-page-words.js). */
export const WAITS_MAX = 16;
// xbind's request and change-set ids, as the chrome reads them
const XBIND_ID = /^[0-9a-f]{24}$/;
/**
 * waitsMessage({ids, busy, draft, turn}): what the chrome is told of the
 * conversation on screen (D302) — xbind's ids of what waits there (oldest
 * first, at most WAITS_MAX), two booleans, and `turn`: those of the ids
 * the turn running now filed (D381: the chrome holds exactly those until
 * it ends; always sent, empty when none, so the chrome knows this page
 * says it). Nothing else: the chrome reads each item from xbind itself.
 */
export function waitsMessage({ ids = [], busy = false, draft = false, turn = [], run = null } = {}) {
  const list = (Array.isArray(ids) ? ids : []).filter((x) => typeof x === 'string' && XBIND_ID.test(x));
  const m = { type: MSG.waits, ids: [...new Set(list)].slice(0, WAITS_MAX), busy: busy === true, draft: draft === true };
  const now = new Set(Array.isArray(turn) ? turn : []);
  m.turn = m.ids.filter((x) => now.has(x));
  if (Number.isSafeInteger(run) && run > 0) m.run = run; // the conversation on screen: the chrome's Diagnose context (D355) opens on it
  return m;
}

// a node of a trajectory (docs/protocol/trace.md: <kind>:<id>), a view's id
const REF = /^(call|part|msg|tool|cmp|run|session|step|analysis|finding):[A-Za-z0-9._:-]{1,128}$/;
const VIEW_ID = /^[a-z][a-z0-9._-]{0,63}$/;
/**
 * traceMessage({run, session, at, view}): ask the chrome for the context
 * debugger (D355) — on one of this agent's conversations (run: the page's
 * own debug/ the chrome frames) or on a tile agent's session (session: the
 * chrome's own, over xbind's routes); at, the node to select first; view,
 * the view to show. Null when neither is an id. It shows, and changes nothing.
 */
export function traceMessage({ run = null, session = '', at = '', view = '' } = {}) {
  const m = { type: MSG.trace };
  if (Number.isSafeInteger(run) && run > 0) m.run = run;
  else if (typeof session === 'string' && SESSION.test(session)) m.session = session;
  else return null;
  if (typeof at === 'string' && REF.test(at)) m.at = at;
  if (typeof view === 'string' && VIEW_ID.test(view)) m.view = view;
  return m;
}
/** dockedOf(data): the chrome's xbin:agent-docked, read strictly — {expanded, focus, instead} — or null. */
export function dockedOf(data) {
  if (!data || typeof data !== 'object' || data.type !== MSG.docked || typeof data.expanded !== 'boolean') return null;
  const focus = data.focus === true;
  return { expanded: data.expanded, focus, instead: focus && !data.expanded && data.instead === true };
}

// what an id may look like (the chrome reads the same shapes)
const ID = /^[A-Za-z0-9_.:-]{1,80}$/;
const SESSION = /^[A-Za-z0-9_-]{1,64}$/;

/** tilePath(v): a tile's path as the chrome sends it, or '' when it isn't one. */
export function tilePath(v) {
  const t = typeof v === 'string' ? v.replace(/^\/+|\/+$/g, '') : '';
  return t && t.length <= 512 && !t.split('/').some((x) => !x || x === '.' || x === '..') ? t : '';
}

/** openRequest(id) / openChangeset(id) / openSession(session, tile, draft?): the message, or null when the ids aren't ids (a draft rides only on session "new"). */
export const openRequest = (id) => (typeof id === 'string' && ID.test(id) ? { type: MSG.openRequest, id } : null);
export const openChangeset = (id) => (typeof id === 'string' && ID.test(id) ? { type: MSG.openChangeset, id } : null);
/** openSignin(harness): the message that asks the chrome for a coding agent's sign-in, or null when it isn't an id. */
export const openSignin = (harness) => (typeof harness === 'string' && /^[a-z][a-z0-9-]{0,31}$/.test(harness) ? { type: MSG.openSignin, harness } : null);
/** VIEWS: the chrome's own panels a page may ask for (docs/protocol/delegation.md §The chrome); needs is approvals' older name. */
export const VIEWS = Object.freeze(['needs', 'approvals', 'activity']); // the chrome refuses any other (Preferences are the app's own, its shield menu)
/** openView(view): the message that asks the chrome for one of its panels, or null for anything else. */
export const OPEN_VIEW = 'xbin:agent-open';
export const openView = (view) => (VIEWS.includes(view) ? { type: OPEN_VIEW, view } : null);
export const DRAFT_MAX = 8000;
export function openSession(session, tile, draft) {
  const t = tilePath(tile);
  if (!(typeof session === 'string' && SESSION.test(session) && t)) return null;
  const msg = { type: MSG.openSession, session, tile: t };
  if (session === 'new' && typeof draft === 'string' && draft.trim()) msg.draft = draft.slice(0, DRAFT_MAX);
  return msg;
}

/**
 * contextOf(data): a context message from the chrome, read strictly —
 * {tile: path} or {screen: name} — or null. A cleared context ({} or
 * {tile: ''}) is {none: true}: the dock opened about nothing.
 */
export function contextOf(data) {
  if (!data || typeof data !== 'object' || data.type !== MSG.context) return null;
  const tile = tilePath(data.tile);
  if (tile) return { tile };
  if (typeof data.screen === 'string' && data.screen.trim() && data.screen.length <= 200) return { screen: data.screen.trim() };
  return { none: true };
}

/** post(msg, win): send a message to the chrome (nothing when msg is null or nothing frames the page). */
export function post(msg, win = globalThis.window) {
  if (!msg || !win || !win.parent) return false;
  // a tile frame's origin is opaque: identity is the window, never the origin (xbin-client.js)
  const origin = win.document?.querySelector('meta[name="xbin-workspace-origin"]')?.content || '*';
  win.parent.postMessage(msg, origin);
  return true;
}

/**
 * showSession(session, tile): ask the workspace to show a tile agent's
 * session — xbin.openSession (D229: the same message, with a reply) when
 * the client has it, else the bare message.
 */
export async function showSession(session, tile, win = globalThis.window, draft) {
  const msg = openSession(session, tile, draft);
  if (!msg) return false;
  const x = win && win.xbin;
  if (x && typeof x.openSession === 'function' && msg.session !== 'new') { // (a new session is the chrome's alone: the bare message)
    try { return await x.openSession({ tile: msg.tile, session: msg.session }); } catch { /* the bare message below */ }
  }
  return post(msg, win);
}

/**
 * listen(onContext, win, onSignins, onDocked, onConversation, {onChrome,
 * onShow}): take context messages from the framing window — and its word
 * that the person's saved sign-ins changed (onSignins, no data), whether it
 * shows an approval in the input's place (onDocked {expanded, focus}), a
 * conversation it asks the page to show (onConversation(id)), the room its
 * parts take of the row (onChrome {left, right}) and a view of the page's
 * its ⋯ asks for (onShow(view)) — returns the unsubscribe.
 */
export function listen(onContext, win = globalThis.window, onSignins = null, onDocked = null, onConversation = null, { onChrome = null, onShow = null } = {}) {
  if (!win || typeof win.addEventListener !== 'function') return () => {};
  const h = (e) => {
    if (e.source !== win.parent) return; // only the chrome that frames this page
    if (onSignins && e.data && typeof e.data === 'object' && e.data.type === MSG.signins) { onSignins(); return; }
    const d = onDocked ? dockedOf(e.data) : null;
    if (d) { onDocked(d); return; }
    const v = onConversation ? conversationOf(e.data) : null;
    if (v != null) { onConversation(v); return; }
    const room = onChrome ? chromeOf(e.data) : null;
    if (room) { onChrome(room); return; }
    const view = onShow ? showOf(e.data) : '';
    if (view) { onShow(view); return; }
    const c = contextOf(e.data);
    if (c) onContext(c);
  };
  win.addEventListener('message', h);
  // what the chrome said before this page listened (boot.js kept the last of each: the dock tells a frame when it has loaded)
  const early = contextOf(win.wsEarlyContext);
  if (early) onContext(early);
  const room = onChrome ? chromeOf(win.wsEarlyChrome) : null;
  if (room) onChrome(room);
  const conv = onConversation ? conversationOf(win.wsEarlyConversation) : null;
  if (conv != null) { win.wsEarlyConversation = null; onConversation(conv); }
  return () => win.removeEventListener('message', h);
}
