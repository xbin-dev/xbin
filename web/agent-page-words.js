/**
 * agent-page-words.js — what the agent's page may ask of xbin's chrome
 * (/vendor/agent-page-words.js): the strict reading of a message from the
 * page (pageMessage), a new session's draft as plain text (plainDraft,
 * DRAFT_FROM), what the dock tells the page (contextMessage,
 * SIGNINS_MESSAGE, dockedMessage, chromeMessage, showMessage). Split from agent-chrome-words.js for the size budget
 * (D253, as agent-result-words.js was, D219) and re-exported there, so the
 * elements, the vectors (native/tools/delegation-words.mjs) and the app's
 * port (AgentBridge.swift) read it as part of the chrome's words. Pure: no
 * DOM, no lit, no imports.
 */

// a request's or change set's id, as xbind mints them (24 lowercase hex digits): nothing else — never a dot segment or a
// path — is read from the page, and it goes into a URL the dock sends with the person's session
const ID = /^[0-9a-f]{24}$/;
const SESSION = /^[A-Za-z0-9_-]{1,64}$/;
const tilePath = (v) => {
  const t = typeof v === 'string' ? v.replace(/^\/+|\/+$/g, '') : '';
  return t && t.length <= 512 && !t.split('/').some((x) => !x || x === '.' || x === '..') ? t : '';
};
/** DRAFT_MAX: the most of a person's words a new session's draft carries, in characters. */
export const DRAFT_MAX = 8000;
// control characters but newline and tab, and the invisible ones that reorder or hide text
const UNSEEN = /[\u0000-\u0008\u000B-\u001F\u007F-\u009F\u200B-\u200F\u202A-\u202E\u2066-\u2069\uFEFF]/g;
/**
 * DRAFT_FROM: how a new session's draft from the agent's page is labelled
 * wherever the chrome shows it. The page renders what a model wrote and
 * its message is untrusted: the text is what the page SUGGESTS, for the
 * person to read and edit — never presented as their own words — and it
 * waits, unsent, until they press Send.
 */
export const DRAFT_FROM = Object.freeze({
  label: 'Suggested by your agent’s page — not your words',
  text: 'Read it and change it as you like. It waits in the new session’s message box: nothing is sent until you press Send.',
  paste: 'paste the text your agent’s page suggests, once you have read it',
  copy: 'Copy the suggested text',
});

/**
 * plainDraft(v): words for a new session's composer, as plain text — never
 * markup, never a command: line ends made \n, control and invisible
 * characters dropped, trimmed, at most DRAFT_MAX characters; '' for
 * anything that isn't a string.
 */
export function plainDraft(v) {
  if (typeof v !== 'string') return '';
  const t = v.replace(/\r\n?/g, '\n').replace(UNSEEN, '').trim();
  // at most DRAFT_MAX UTF-16 units, never half a surrogate pair (a lone half is no character)
  const end = t.length > DRAFT_MAX && /[\uD800-\uDBFF]/.test(t[DRAFT_MAX - 1]) ? DRAFT_MAX - 1 : DRAFT_MAX;
  return t.slice(0, end);
}

/** handoffLink(tile): the plain link to a tile, for a shell that can't open a new session of its agent itself. */
export const handoffLink = (tile) => `/?tile=${encodeURIComponent(tilePath(tile)).replace(/%2F/gi, '/')}`;

/**
 * pageMessage(data): a message from the agent's page, read strictly — the
 * whole of what the page may ask of the chrome:
 *
 *   xbin:agent-open-request {id}      → {type: 'review', kind: 'request', id}
 *   xbin:agent-open-changeset {id}    → {type: 'review', kind: 'changeset', id}
 *   xbin:open-session {session, tile} → {type: 'session', tile, session}
 *   xbin:open-session {session: "new", tile, draft}
 *                                     → {type: 'new-session', tile, draft}  (draft: plainDraft)
 *   xbin:agent-open {view}            → {type: 'open', view}  (needs | approvals: the Approvals panel, one since D412;
 *                                       activity — never prefs)
 *   xbin:agent-open-docs {href}       → {type: 'docs', href}  (a page of xbin's own docs, /docs/<name>.md#<section>: a
 *                                       tip's Learn more, D414 — the page's frame opens no tabs; the dock opens one on
 *                                       the person's own click)
 *   xbin:agent-open-signin {harness}  → {type: 'signin', harness}  (a coding agent's id: the chrome draws the sign-in, D230)
 *   xbin:agent-waits {ids, busy, draft, turn?, run?}
 *                                     → {type: 'waits', ids, busy, draft, turn?, run?}  (what waits in the conversation on
 *                                       screen, oldest first: at most WAITS_MAX ids, each once; two booleans — D302; turn:
 *                                       those of the ids the turn running now filed, which the dock holds until it ends —
 *                                       D381; absent from a page before it, which then holds nothing; that conversation's
 *                                       run when the page says it — the dock's Diagnose context opens on it, D355)
 *   xbin:agent-trace {run | session, at?, view?}
 *                                     → {type: 'trace', run | session, at, view}  (the context debugger, D355: on a
 *                                       conversation of the agent's — its own page in debug mode, which the dock frames —
 *                                       or a tile agent's session, xbind's own; at a node, a view: '' none)
 *
 * or null. Ids and a word — and a new session's draft, the person's own
 * words, kept as plain text for its composer: no other field of a message
 * is ever read (the dock fetches the request from xbind itself), and none
 * of them decides anything — a draft is never sent by being handed over,
 * and what waits is only ever shown as xbind reads it, if xbind lists it as
 * waiting for this person.
 */
export function pageMessage(data) {
  if (!data || typeof data !== 'object') return null;
  const id = typeof data.id === 'string' && ID.test(data.id) ? data.id : '';
  if (data.type === 'xbin:agent-open-request') return id ? { type: 'review', kind: 'request', id } : null;
  if (data.type === 'xbin:agent-open-changeset') return id ? { type: 'review', kind: 'changeset', id } : null;
  if (data.type === 'xbin:open-session') {
    const tile = tilePath(data.tile), session = typeof data.session === 'string' && SESSION.test(data.session) ? data.session : '';
    if (tile && session === 'new') return { type: 'new-session', tile, draft: plainDraft(data.draft) };
    return tile && session ? { type: 'session', tile, session } : null;
  }
  // a coding agent's sign-in: the page names the harness, the chrome draws the card and talks to xbind (D230)
  if (data.type === 'xbin:agent-open-signin') return typeof data.harness === 'string' && HARNESS.test(data.harness) ? { type: 'signin', harness: data.harness } : null;
  // only views that change nothing: Preferences — where the agent's reach widens — opens from the chrome's own menu alone
  if (data.type === 'xbin:agent-open') return PAGE_VIEWS.includes(data.view) ? { type: 'open', view: data.view } : null;
  if (data.type === 'xbin:agent-open-docs') return typeof data.href === 'string' && DOCS.test(data.href) ? { type: 'docs', href: data.href } : null;
  // what waits in the conversation on screen (D302): ids, and whether the turn runs and the composer holds a draft — all
  // of it well-formed or none of it
  if (data.type === 'xbin:agent-waits') {
    const ids = data.ids;
    if (!Array.isArray(ids) || ids.length > WAITS_MAX || !ids.every((x) => typeof x === 'string' && ID.test(x))) return null;
    if (typeof data.busy !== 'boolean' || typeof data.draft !== 'boolean') return null;
    // (this turn's filings, D381: ids of the message's own, or the message is none; an older page says none)
    const turn = data.turn;
    if (turn !== undefined && (!Array.isArray(turn) || turn.length > WAITS_MAX || !turn.every((x) => typeof x === 'string' && ids.includes(x)))) return null;
    // (the conversation on screen, for the dock's own Diagnose context — D355; an older page says none)
    return { type: 'waits', ids: [...new Set(ids)], busy: data.busy, draft: data.draft, ...(turn !== undefined ? { turn: [...new Set(turn)] } : {}), ...(RUN(data.run) ? { run: data.run } : {}) };
  }
  // the context debugger (D355): on one of the agent's conversations (its own page in debug mode, framed here), or a tile
  // agent's session (xbind's own): it only shows
  if (data.type === 'xbin:agent-trace') {
    const at = typeof data.at === 'string' && TRACE_REF.test(data.at) ? data.at : '';
    const view = typeof data.view === 'string' && /^[a-z][a-z0-9._-]{0,63}$/.test(data.view) ? data.view : '';
    if (RUN(data.run)) return { type: 'trace', run: data.run, at, view };
    if (typeof data.session === 'string' && SESSION.test(data.session) && data.session !== 'new') return { type: 'trace', session: data.session, at, view };
    return null;
  }
  return null;
}

// a page of xbin's docs and a section of it: no query, no dot segment, no other host
const DOCS = /^\/docs\/[a-z0-9-]{1,64}(?:\/[a-z0-9-]{1,64}){0,3}\.md(?:#[a-z0-9-]{1,96})?$/;
const RUN = (v) => Number.isSafeInteger(v) && v > 0;
const TRACE_REF = /^(call|part|msg|tool|cmp|run|session|step|analysis|finding):[A-Za-z0-9._:-]{1,128}$/;

/** WAITS_MAX: the most ids xbin:agent-waits may carry (a session holds at most 10 waiting requests, and its plans). */
export const WAITS_MAX = 16;

/**
 * dockedMessage(expanded, focus, instead): what the dock tells the page of
 * its foot (D302) — xbin:agent-docked {expanded}: an approval is shown in
 * the input's place now (the page hides its composer meanwhile); focus: the
 * composer takes the caret; instead (with focus, D335): the person chose
 * "Or tell your agent what to do instead…" — the message they send next
 * takes the place of what waits there (the page sends its ids with it, and
 * the agent withdraws them before that turn).
 */
export const dockedMessage = (expanded, focus = false, instead = false) => ({ type: 'xbin:agent-docked', expanded: !!expanded,
  ...(focus ? { focus: true } : {}), ...(focus && instead && !expanded ? { instead: true } : {}) });

/**
 * chromeMessage(left, right): what the dock tells the page of the row they
 * share (D412) — xbin:agent-chrome {left, right}: how many px of the page's
 * top row, from each edge, the chrome's own parts lie over. The page keeps
 * its controls clear of them; one that hasn't heard it keeps a safe default.
 */
export const chromeMessage = (left, right) => ({ type: 'xbin:agent-chrome', left: px(left), right: px(right) });
const px = (n) => Math.min(ROOM_MAX, Math.max(0, Math.ceil(Number(n) || 0)));
/** ROOM_MAX: the most xbin:agent-chrome says for a side (the page reads no more). */
export const ROOM_MAX = 1200;

/** SHOWS: the page's own views the dock's ⋯ asks it for: its notebook, and what it can do. */
export const SHOWS = Object.freeze(['notebook', 'can']);
/** showMessage(view): xbin:agent-show {view} (D412), or null for no view of the page's. */
export const showMessage = (view) => (SHOWS.includes(view) ? { type: 'xbin:agent-show', view } : null);

// a coding agent's id, as the catalog spells them
const HARNESS = /^[a-z][a-z0-9-]{0,31}$/;

/** SIGNINS_MESSAGE: what the dock tells the page after the person's saved sign-ins changed — re-read what a start would run on. */
export const SIGNINS_MESSAGE = Object.freeze({ type: 'xbin:agent-signins' });

/** PAGE_VIEWS: the dock's views the agent's page may ask for (xbin:agent-open {view}) — the ones that change nothing. */
export const PAGE_VIEWS = Object.freeze(['needs', 'approvals', 'activity']);

/** contextMessage(context): what the dock tells the page it was opened about — xbin:agent-context {tile} or {screen} — or null. */
export function contextMessage(context) {
  if (!context || typeof context !== 'object') return null;
  const tile = tilePath(context.tile);
  if (tile) return { type: 'xbin:agent-context', tile };
  return typeof context.screen === 'string' && context.screen && context.screen.length <= 200 ? { type: 'xbin:agent-context', screen: context.screen } : null;
}

/**
 * conversationMessage(id): what the dock tells the page to show one of the
 * person's conversations with their agent — a notification's link,
 * xbin/agent#c=<id> (D347): xbin:agent-conversation {id}, the session's id
 * as digits — or null for anything else.
 */
export function conversationMessage(id) {
  const v = typeof id === 'number' && Number.isSafeInteger(id) && id >= 0 ? String(id) : id;
  return typeof v === 'string' && /^[0-9]{1,15}$/.test(v) ? { type: 'xbin:agent-conversation', id: v } : null;
}
