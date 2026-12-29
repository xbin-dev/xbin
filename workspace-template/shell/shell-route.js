/**
 * shell-route.js — where the person is, in the page's URL (#7): a link to a
 * screen, a tile on it, and a place inside that tile. The shell page's
 * query, readable, the way the limits page takes `?tile=`:
 *
 *   /c/root/?screen=k3x9a2b                      a screen (a tab: personal or org)
 *   /c/root/?screen=k3x9a2b&tile=apps/notes      a tile on it, the active window
 *   /c/root/?tile=apps/notes&at=projects/q3      a tile wherever it is, and its
 *                                                page's fragment (#projects/q3)
 *
 * The URL follows the person: another screen or another tile brought to the
 * front is a new history entry (pushState); a tile's own fragment changing
 * replaces the entry — the tile's frame already added its own history entry
 * when it navigated, so Back steps through both once. Back and forward
 * (popstate) and the page's first load land on the URL's place: the screen
 * activated (an org screen hidden from the tabs comes back; a parked screen
 * is un-parked), the tile found on it — or on another tab that holds it, or
 * opened on the person's own screen when no tab does — brought to the front
 * and scrolled to, and its page sent to `at` (xbin:navigate, /vendor/bx-frame.js
 * navigate()). What a link names but the viewer can't reach — a screen that
 * is gone or not shared with them, a tile that doesn't exist, isn't theirs to
 * read or is offloaded — says so in a strip above the canvas; the rest of the
 * link still applies. `/c/root/` with no query is the workspace as before.
 *
 * A link can also ask for one of the viewer's sessions on the tile —
 * `?tile=apps/notes&session=<id>` (D229): once the tile is in front, its
 * terminal window opens on that session (bx-frame open({session})). The same
 * request comes from a tile's page (xbin.openSession → bx-open-session):
 * the tile is found or opened as for a link, its page left where it is. It
 * is taken once and never written into the URL. The workspace agent's dock
 * (shell-agent.js) alone may ask for a NEW session — {session: "new",
 * draft}: the window opens on a new session's launcher with the person's
 * words for its composer, unsent (bx-frame open({session: "new", draft})).
 * A link's session=new, or a tile page's, opens no session.
 *
 * The shell's own pieces ask for a place as a link names one with the
 * window event bx-open-tile {tile, at} (cancelable: taking it tells the
 * asker this shell has it; {probe: true} only asks whether it would): the
 * import dialogs' line under a refusal of a private host opens the admin
 * console at its setting (D293). A tile the viewer doesn't list isn't taken.
 *
 * The URL's grammar is route.js (pure: hack/shell-route.test.mjs); this is
 * the shell's ends of it: followRoute, routeUpdated and routeBar.
 */
import { html, nothing } from 'lit';
import { frontWindow } from './zorder.js';
import { revealWindow } from './win-max.js'; // under a maximized window, or minimized: shown (D397)
import { offloaded, unlisted } from './menus.js';
import { parseRoute, buildRoute, sameRoute, validTile, cleanAt, sessionId } from './route.js';
import { deletedWords } from './shell-delete.js'; // a link to a tile that was deleted says so (D351)

// followRoute(shell) → stop: take the page's URL as the place to land on once
// the layout and the components are in, and every back/forward after.
export function followRoute(s) {
  s._routeWant = parseRoute(location.search);
  s._routeReplace = true; // the first write describes the page that loaded: no new entry
  const onPop = () => { s._routeWant = parseRoute(location.search); s._routeReplace = true; s.requestUpdate(); };
  // a tile's page moved: the URL's `at` follows the tile it names
  const onLoc = (e) => { if (e.detail?.path && e.detail.path === s._routeTile) s.requestUpdate(); };
  // a tile's page asks for a session's window (xbin.openSession): taking
  // the event tells the frame the shell has it (an older shell leaves it to
  // the frame). For a tile the viewer lists, land on it as a link would;
  // any other is refused, and the asking page is told
  // A new session of the tile's own agent ({session: "new", draft}: the
  // person's words for its composer) is the workspace agent's dock's alone
  // to ask for (shell-agent.js); from anything else it is refused.
  const onSession = (e) => {
    const d = e.detail ?? {};
    e.preventDefault();
    const fresh = d.session === 'new';
    if (!validTile(d.tile) || !sessionId(d.session) || (fresh && d.from !== 'agent') || !s._components.some((c) => c.path === d.tile)) { d.refused = true; return; }
    s._routeWant = { screen: '', tile: d.tile, at: null, session: d.session, ...(fresh ? { fresh: true, draft: typeof d.draft === 'string' ? d.draft : '' } : {}) };
    s.requestUpdate();
  };
  const onOpen = (e) => {
    const d = e.detail ?? {};
    if (!validTile(d.tile) || !s._components.some((c) => c.path === d.tile)) return;
    e.preventDefault();
    if (d.probe) return;
    s._routeWant = { screen: '', tile: d.tile, at: d.at == null ? null : cleanAt(d.at) };
    s.requestUpdate();
  };
  addEventListener('popstate', onPop);
  addEventListener('bx-open-session', onSession);
  addEventListener('bx-open-tile', onOpen);
  s.addEventListener('bx-location', onLoc);
  return () => {
    removeEventListener('popstate', onPop); removeEventListener('bx-open-session', onSession); removeEventListener('bx-open-tile', onOpen);
    s.removeEventListener('bx-location', onLoc);
  };
}

const ready = (s) => s._layoutLoaded && s._compsLoaded;

// a tab's tiles as shown (an org screen's draft, when one is open)
const tilesOf = (s, t) => (t.kind === 'org' ? (s._orgDrafts?.[t.id]?.tiles ?? t.s.tiles) : t.s.tiles) ?? [];

function activate(s, t) {
  if (t.kind === 'org') s._openOrgScreen(t.id); else s._openScreen(t.id);
}

// applyRoute(shell, route): land on route; what can't be reached is
// s._routeMsg.
function applyRoute(s, r) {
  const msgs = [];
  const tabs = s._tabList();
  const target = r.screen ? tabs.find((t) => t.id === r.screen) : null;
  if (r.screen && !target) msgs.push('The screen in this link doesn’t exist any more, or isn’t shared with you.');
  if (target && target.id !== s._active) activate(s, target);
  s._routeTile = '';
  if (r.tile) {
    const c = validTile(r.tile) ? s._components.find((x) => x.path === r.tile) : null;
    if (!c) { s._routeMissing = r.tile; msgs.push(deletedWords(s, r.tile) || `The tile ${r.tile} doesn’t exist, or you don’t have access to it — ask its owner or a workspace admin.`); }
    else if (offloaded(c)) msgs.push(`The tile ${r.tile} is offloaded (archived): it opens again once an admin restores it.`);
    else if (unlisted(c)) msgs.push(`The tile ${r.tile} is switched off (${c.state}): it is on no screen until an admin enables it again in the admin console. Its terminals and agent sessions keep working.`);
    else {
      const holds = (t) => tilesOf(s, t).some((o) => o.path === r.tile);
      const here = s._tabList().find((t) => t.id === s._active);
      if (!(here && holds(here))) {
        // the linked screen doesn't hold it: another visible tab that does, else open it
        const other = !target && s._visibleTabs().find(holds);
        if (other) activate(s, other);
        else if (!s._activeOrgScreen && s._screen) s._toggle(r.tile);
        else s._openOnPersonal(r.tile); // a shared screen never opens a draft from a link
      }
      s._routeTile = r.tile;
      // (a link's session=new is no session: a new one is opened only when the agent's dock asked)
      s._routeFocus = { path: r.tile, at: r.at, query: r.query, session: r.session === 'new' && !r.fresh ? '' : r.session, draft: r.draft, job: r.job, tries: 0 };
    }
  }
  s._routeMsg = msgs.length ? msgs : null;
  s._routeFront = s._front; // the active window before landing: only a later change moves the URL's tile
}

// the linked tile, once its card exists: to the front, into view, its page to `at`
function focusLinked(s) {
  const f = s._routeFocus;
  const fr = s._canvas?.frameFor(f.path);
  if (!fr) {
    if (++f.tries > 40) { s._routeFocus = null; return; } // never drawn (a screen mode without it): give up after ~4 s
    setTimeout(() => s.requestUpdate(), 100);
    return;
  }
  s._routeFocus = null;
  revealWindow(s, f.path);
  frontWindow(`tile:${f.path}`);
  s._routeFront = `tile:${f.path}`;
  fr.closest('.card, .float')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  if (f.query && fr.visit) fr.visit(f.query, f.at || ''); // (a frame from before this opens the page as it is)
  else if (f.at != null) fr.navigate?.(f.at); // (a session asked for from a tile's page leaves the page where it is)
  // the session the link names, in the tile's terminal window; a frame
  // from before open({session}) just opens its window
  if (f.session) Promise.resolve(fr.open?.(f.session === 'new' ? { session: 'new', draft: f.draft || '' } : { session: f.session })).then((ok) => {
    if (ok === false) { s._routeMsg = [...(s._routeMsg ?? []), f.session === 'new' ? `A new session of ${f.path}’s agent couldn’t be opened.` : `The session in this link isn’t one of yours on ${f.path}, or it has been forgotten.`]; s.requestUpdate(); }
  }, () => { });
  else if (f.job) fr.open?.({ job: f.job }); // a scheduled job's (agent-jobs/<job>): the window's Scheduled tab, the job open
}

// the place the page shows now
function current(s) {
  if (s._front !== s._routeFront) { // another window came to the front
    s._routeFront = s._front;
    if (s._front?.startsWith('tile:')) s._routeTile = s._front.slice(5);
  }
  const tile = s._routeTile && (s._shownTiles ?? s._tiles).some((o) => o.path === s._routeTile) ? s._routeTile : ''; // (a deleted tile's kept place is no place shown)
  return { screen: s._active || '', tile, at: tile ? cleanAt(s._canvas?.frameFor(tile)?.hash) : '' };
}

// routeUpdated(shell): after each render — land on a wanted route, else write
// the place shown into the URL when it moved.
export function routeUpdated(s) {
  if (!ready(s)) return;
  if (s._routeWant) { const r = s._routeWant; s._routeWant = null; applyRoute(s, r); s.requestUpdate(); return; }
  if (s._routeFocus) { focusLinked(s); return; }
  const cur = current(s), shown = parseRoute(location.search);
  // (a link's session, job or query was a request, taken on landing: it leaves the URL)
  if (sameRoute(cur, shown) && !shown.session && !shown.job && !shown.query) { s._routeReplace = false; return; }
  const url = location.pathname + buildRoute(cur, location.search) + location.hash;
  const moved = cur.screen !== shown.screen || cur.tile !== shown.tile;
  try {
    if (moved && !s._routeReplace) history.pushState(null, '', url);
    else history.replaceState(null, '', url);
  } catch { /* a document that refuses: the URL stays */ }
  s._routeReplace = false;
}

// routeBar(shell): what a link named but can't be shown, above the canvas
export function routeBar(s) {
  // (held under the first-run sheet, as the shell's alerts are: a reload during its second page still names the
  // token's screen, which isn't the new account's — the sheet's end loads the workspace afresh)
  if (!s._routeMsg || s._firstRun) return nothing;
  return html`<div class="orgbar routemsg" role="alert">
    <bx-icon class="ico" name="warning" label="Warning"></bx-icon>
    <span class="txt">${s._routeMsg.map((m) => html`<div>${m}</div>`)}</span>
    <span class="spacer"></span>
    <button class="act" @click=${() => { s._routeMsg = null; }}>Dismiss</button>
  </div>`;
}
