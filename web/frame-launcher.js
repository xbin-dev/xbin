/**
 * frame-launcher.js — how you start a session in the terminal window,
 * extracted from bx-frame (the per-browser helpers: the frame is at its
 * size budget). One `+` menu (launcherItems) and an empty pane's start
 * screen (frame-start.js draws it, D439) both offer the same set — Bash, or
 * one of the coding-agent providers — plus the tile's RECENT agent
 * sessions: the transcripts kept when a session ended (GET /agent/history).
 * Open one read-only, or resume it where the agent can reopen its own
 * session (`loadable`). `f` is the BxFrame; this reads its state and calls
 * its handlers. Picking a provider eager-creates the agent session so its
 * model/mode pickers load before the first prompt (bx-agent). Where VM
 * sandboxes can run, the screen also sets whether new sessions on the tile
 * start in one — a per-user, per-tile choice (wantVM) that the title bar's
 * ⧉ VM toggle updates too. The tile-wide live reload state
 * (frame-deploy.js) loads with the rest of the tile state. A coding agent
 * the person hid (Shown to me off, D340: harness-hidden.js) is left out of
 * the cells and the menu, under one "Hidden by you" fold — which still
 * starts it, and leads to the setting. And how the tabs follow the
 * sessions: a listing (listed), a tab's element saying its session
 * (gotSession, restartAgent's answer: claimed, one tab per session), a session
 * opened again as another (restartAgent, goesOnTab).
 */
import { loadHold } from '/vendor/frame-hold.js';
import { kindKey } from '/vendor/start-cells.js';
import { uid, makeStore, tabsFrom, claimTab, standsFor } from '/vendor/term-sessions.js';
import { agentPrefs } from '/vendor/agent-prefs.js';
import { loadDeployIfShown, targetQuery, targetRefused, keepTargets, sessionEcho } from '/vendor/frame-deploy.js';
import { mountedFrames } from '/vendor/events-socket.js';
import { focusPane, setSide } from '/vendor/frame-ide.js';
import { askHome } from '/vendor/frame-home.js';
import { plainDraft } from '/vendor/agent-chrome-words.js';
import { splitHidden, openHarnessSettings, onPrefsChanged, HIDDEN } from '/vendor/harness-hidden.js';
import { isSeveral, setName, splitRows, tilesWord } from '/vendor/several.js';
import { startTiles, guestItems, openSeveral, resumeThere, isElsewhere } from '/vendor/frame-several.js'; // sessions on several tiles

const prefs = makeStore();
// the person changed what they are offered (the settings window's Coding agents): every launcher draws again
onPrefsChanged(() => { for (const f of mountedFrames) f.requestUpdate?.(); });

// The agent providers offered in a tile's launcher (id,name,login,modes,…):
// the harnesses the tile's orgs and the workspace allow there (?cwd=, D229;
// an xbind before it answers the whole catalog), kept per tile and shared by
// its frames. The harnesses that can't start there come along (&all=1), each
// with the reason in `unavailable`: notOffered(cwd) has them, for the start
// screen to say. A listing that failed is kept by nobody: the next one asks.
// For a start on several tiles it is what every one of them allows (&tiles=).
const _provs = new Map(); // cwd (and the tiles beside it) → {p, busy, rows}: the newest ask, and the last answer
const offered = (rows) => rows.filter((p) => !p.unavailable);
const provKey = (cwd, tiles) => (tiles ? tiles.join('\n') : cwd);
function askProviders(cwd, force, tiles = null) {
  const key = provKey(cwd, tiles), was = _provs.get(key);
  if (was?.busy && !force) return was.p;
  const e = { busy: true, rows: was?.rows || null };
  const mine = () => _provs.get(key) === e;
  e.p = fetch(`/api/xbin/agent/providers${cwd ? `?cwd=${encodeURIComponent(cwd)}&all=1` : ''}${(tiles || []).map((t) => `&tiles=${encodeURIComponent(t)}`).join('')}`)
    .then((r) => { if (!r.ok) throw new Error(`agent/providers: ${r.status}`); return r.json(); })
    // (one overtaken by a newer ask answers what that one does)
    .then((rows) => { if (!mine()) return _provs.get(key).p; e.busy = false; e.rows = rows || []; return offered(e.rows); },
      (err) => { if (!mine()) return _provs.get(key).p; e.busy = false; throw err; });
  _provs.set(key, e);
  return e.p;
}
/** agentProviders(cwd): what may start there, asked once; [] where it couldn't be listed (asked again the next time). */
export function agentProviders(cwd = '') {
  const e = _provs.get(cwd);
  return e?.rows && !e.busy ? Promise.resolve(offered(e.rows)) : askProviders(cwd).catch(() => []);
}
export const notOffered = (cwd, tiles = null) => (_provs.get(provKey(cwd, tiles))?.rows || []).filter((p) => p.unavailable);
/**
 * loadProviders(f, how): the frame's own (f._providers; null until they are
 * there, f._provFail: they couldn't be listed). how: '' what is known, else
 * asked; 'again': asked again, what is shown staying until the answer —
 * which harness is signed in changes with a session, D226; 'rules': …and no
 * ask under way will do, it may be older than the rule that changed.
 */
export function loadProviders(f, how = '') {
  const cwd = f.src, tiles = startTiles(f), key = provKey(cwd, tiles), e = _provs.get(key);
  const now = () => f.src === cwd && provKey(cwd, startTiles(f)) === key; // (the ticks moved on meanwhile: their own ask answers)
  const ask = !how && e?.rows && !e.busy ? Promise.resolve(offered(e.rows)) : askProviders(cwd, how === 'rules', tiles);
  return ask.then((rows) => { if (now()) { f._provFail = false; f._providers = rows; } },
    () => { if (now() && !f._providers) { f._provFail = true; f.requestUpdate(); } });
}
export function reloadProviders(f) { if (f._providers || f._provFail) loadProviders(f, 'rules'); }
// a sign-in saved or removed on this page (the settings window's, a session's card): what the cells say of it is asked again
// (an ask under way may be older than the sign-in: a new one, which the tile's other frames share)
window.addEventListener('bx-signins-changed', () => {
  const asked = new Set();
  for (const f of mountedFrames) if (f._termOpen && f._providers) { loadProviders(f, asked.has(f.src) ? 'again' : 'rules'); asked.add(f.src); }
});

// The tile's past agent sessions, newest first — per frame, refetched when
// the directory changes (a session that ended is history now).
export const agentHistory = (cwd) => fetch(`/api/xbin/agent/history?cwd=${encodeURIComponent(cwd)}&several=1`).then((r) => (r.ok ? r.json() : [])).catch(() => []);
export function loadHistory(f) { agentHistory(f.src).then((h) => { if (f.isConnected) f._history = h; }); }

// The tile's persistent terminal layer: f._envOld when it was built on an
// older base image — the chooser and the title bar offer the base update
// before any terminal is open (GET /ws/term/env); f._envAuto when the
// workspace's base auto-update is on, so the chooser says the next session
// moves to it instead (D175). With the history, the tile state the window
// refreshes on open and on every directory change; the layer's state alone
// again on a `workspace-settings` event (an admin turned it on or off).
export const envStatus = (cwd) => fetch(`/ws/term/env?cwd=${encodeURIComponent(cwd)}`).then((r) => (r.ok ? r.json() : {})).catch(() => ({}));
export function loadEnvStatus(f) {
  // vm: whether a VM terminal can open here, and why not (the title bar's toggle)
  envStatus(f.src).then((s) => {
    if (f.isConnected) { f._vmStatus = s.vm || null; f._envOld = !!s.baseOutdated; f._envAuto = !!s.baseAutoUpdate; f.requestUpdate(); }
  });
}
export function loadTileState(f) {
  loadHistory(f);
  loadEnvStatus(f);
  if (f._termOpen) loadProviders(f, 'again'); // a session that started or ended may have signed one in (D226's hint)
  prefs.loadVM(f.src).then((on) => { if (f.isConnected) { f._vmPref = on; f.requestUpdate(); } });
  agentPrefs().load().then(() => { if (f.isConnected) f.requestUpdate(); }); // the launcher's "last" entry (D229)
  agentProviders().then((all) => { _catalog = all; });
  loadDeployIfShown(f); // the live reload state: the chip, the offer, the banner below
  loadHold(f); // saves held while a coding agent works: the status bar's chip (D344)
}

// wantVM: whether a new session on this tile starts in a VM sandbox — the
// user's remembered choice for the tile, while VMs can run here at all.
export const wantVM = (f) => !!(f._vmPref && f._vmStatus?.available);
// rememberVM records that choice (the launcher's switch, the title bar's toggle).
export function rememberVM(f, on) {
  f._vmPref = on;
  prefs.saveVM(f.src, on);
  f.requestUpdate();
}

// The launcher's remembered choice: the person's, kept on the server
// (agent-prefs.js, D229) — in this browser too, as before it, for an xbind
// that keeps none.
export const lastKind = () => agentPrefs().lastKind();
export const rememberKind = (k) => agentPrefs().rememberKind(k);

// ago: a short relative time for a listing ("now", "3m ago", "2h ago", "4d ago").
export function ago(iso) {
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000);
  if (s < 60) return 'now';
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}
export const rowTitle = (r) => r.name || r.preview || (isSeveral(r) ? setName(r.tiles) : `${r.provider} session`);
// a harness's name: among the tile's, else in the whole catalog — a past
// session of one the tile no longer allows still reads by its name
let _catalog = [];
const provName = (f, id) => [...(f._providers || []), ..._catalog].find((p) => p.id === id)?.name || id;
// providerName(f, id): a coding agent's name as the window knows it ("xbin Agent"), else its id — an agent tab
// with no name of its own is called by it
export const providerName = provName;

// openHistory shows a past session read-only: a <bx-agent> in history mode
// (no process, no id — never absorbed into a live row, term-sessions.js).
export function openHistory(f, row) {
  f._sessions = [...f._sessions, { key: uid(), ref: uid(), id: null, kind: 'agent', history: row.id, name: row.name || '', ended: true, ...(isSeveral(row) ? { tiles: row.tiles } : {}) }];
  f._setActive(f._sessions.length - 1);
}

// openSession(f, id) → Promise<boolean>: show one of the person's sessions
// on this tile in the window (open({session}), D229) — its tab when it is
// live, its transcript (read-only, as Recent sessions opens it) when it has
// ended; false when it is neither (not theirs, another tile's, gone). A
// frame still restoring its window waits for that first: the restore
// would otherwise put the pref's tab back in view.
const SESSION_ID = /^[A-Za-z0-9_-]{1,64}$/;
export async function openSession(f, id) {
  id = String(id ?? '');
  if (!SESSION_ID.test(id)) return false;
  await f._restoring?.catch(() => { });
  const live = () => f._sessions.findIndex((t) => standsFor(t, id) && !t.ended); // (or the one it was opened again as)
  // (a listing overtaken by a newer one says nothing, and a session that has just begun brings one of its own: asked again)
  for (let n = 0; n < 5 && live() < 0; n++) { const had = f._lists | 0; await f._relist(); if ((f._lists | 0) !== had) break; }
  let i = live();
  const guest = i < 0 && (f._guests || []).find((r) => standsFor(r, id));
  if (guest) return new Promise((ok) => { askOpenSession(f, { tile: guest.tiles[0], session: guest.id }, ok); }); // its tab is in its first tile's window
  if (i < 0) i = f._sessions.findIndex((t) => t.id === id || t.history === id); // its tab stayed after it ended, or its transcript is open
  if (i < 0) {
    const row = (await agentHistory(f.src)).find((r) => r.id === id);
    if (!row || !f.isConnected) return false;
    openHistory(f, row);
    i = f._sessions.length - 1;
  }
  f._setActive(i);
  await f.updateComplete; // (the frame then brings its tab to the front of its pane: open())
  return true;
}

// A tile's page asked for a session of another tile (or its own) to be
// shown — xbin.openSession, the message xbin:open-session {tile, session}.
// The shell answers when it can (bx-open-session, cancelable: taking it
// says the shell has the request — it finds or opens the tile and calls
// open({session}), or sets detail.refused for a tile its viewer doesn't
// list). A shell that doesn't take it — an older scaffold — still gets
// the session when the tile is on the page,
// and otherwise the link, which it follows as a plain link to the tile:
// only on the click that asked, so a page can't navigate the workspace by
// itself. Only a well-formed tile path and session id go up; whoever opens
// the window lists the viewer's own sessions, so the request grants nothing.
export function askOpenSession(f, d, reply) {
  const tile = typeof d.tile === 'string' ? d.tile.replace(/^\/+|\/+$/g, '') : '';
  const session = String(d.session ?? '');
  // (a new session with a draft is the workspace agent's dock's to ask for, through the shell — never a tile page's)
  if (!tile || tile.length > 512 || tile.split('/').some((s) => !s || s === '.' || s === '..') || !SESSION_ID.test(session) || session === 'new') return reply(false);
  const ev = new CustomEvent('bx-open-session', { bubbles: true, composed: true, cancelable: true, detail: { from: f.src, tile, session } });
  if (!f.dispatchEvent(ev)) return reply(!ev.detail.refused); // the shell took it
  const there = [...mountedFrames].find((x) => x.src === tile && !x.deployment && typeof x.open === 'function');
  if (there) return Promise.resolve(there.open({ session })).then((ok) => reply(ok !== false), () => reply(false));
  if (!navigator.userActivation?.isActive) return reply(false);
  reply(true);
  location.assign(`${location.pathname}?tile=${encodeURIComponent(tile).replace(/%2F/gi, '/')}&session=${session}`);
}

// openNew(f, draft) → Promise<true>: open({session: "new", draft}) — the
// window shows a new session's launcher over its panes, the coding agents
// the tile allows, with the person's words (draft: plain text, at most
// 8000 characters — never interpreted) beside them. Nothing starts until
// the person picks a coding agent; its composer then holds the words,
// unsent, for them to edit and Send (the workspace agent's "Hand this to
// the tile's own agent", D235).
export async function openNew(f, draft) {
  await f._restoring?.catch(() => { });
  if (!f._providers) loadProviders(f);
  await f.updateComplete; // (drawn: its width is known)
  if (f._popEl?.offsetWidth < 640) f._ide = setSide(f._ide, null); // a side panel would lie over it there (frame-ide-view.js)
  f._handoff = { draft: plainDraft(draft) };
  await f.updateComplete;
  return true;
}

// recentRows(f): the past sessions a launcher lists — a scheduled job's runs are under its job (D346).
export const recentRows = (f) => (f._history || []).filter((r) => !r.job).slice(0, 8);

/**
 * begin(f, key, go, pane): one start at a time from the window's start
 * screens and its + menu (key: 'shell' or 'agent:<id>'; pane: the one it was
 * pressed in, or 'handoff'). f._starting says which and where until go() is
 * done — the session's tab is there, or the person turned the home question
 * down — and a second click, on this one or another, starts nothing: a start
 * may wait for xbind's word on the home, and for the person's (D255). go gets
 * {still, into}: whether it is still wanted (dropStart), and its pane taking
 * the session wherever the focus went meanwhile.
 */
export async function begin(f, key, go, pane = f._ide.focus) {
  if (f._starting) return false;
  const me = f._starting = { key, pane }; f.requestUpdate();
  const still = () => f._starting === me;
  try { return await go({ still, into: () => { f._ide = focusPane(f._ide, pane); } }); } finally { if (still()) f._starting = null; f.requestUpdate(); }
}
/** dropStart(f): the start under way isn't wanted any more (Not now; the window was shut), unless its question is before the person already. */
export function dropStart(f) { if (f._starting && !f._homeAsk) { f._starting = null; f.requestUpdate(); } }

// listed(f, rows): the tab list after a session listing (term-sessions.js
// tabsFrom; each tab keeps its target, keepTargets). The listing is kept
// (f._listedRows; how many, f._lists) for claimed() and the testApi. The
// sessions of other tiles that work here too are rows, never tabs (f._guests).
export function listed(f, all) {
  const { own: rows, guests } = splitRows(all, f.src);
  if (guests.length || f._guests?.length) { f._guests = guests; f.requestUpdate(); }
  f._listedRows = rows; f._lists = (f._lists | 0) + 1;
  f._sessions = keepTargets(tabsFrom(rows, f._sessions), f._sessions, rows);
}

// claimed(f, key, id, fields): the element on tab `key` said its session is
// `id` — one tab per session (term-sessions.js claimTab). A listing already
// in flight can't know it (bx-frame _relist reads _idGen); a row the last
// listing left in no tab (whose it was, unknown then, or a guess that named
// another session) is placed by a listing now.
export function claimed(f, key, id, fields) {
  if (!f._sessions.some((t) => t.key === key)) return;
  f._sessions = claimTab(f._sessions, key, id, fields);
  f._idGen = (f._idGen | 0) + 1;
  f._reindex();
  if ((f._listedRows || []).some((r) => !f._sessions.some((t) => t.id === r.id))) f._relist();
}

// gotSession(f, key, ev): the element on tab `key` learned its session id
// (bx-session: bx-terminal's session frame, bx-agent's create).
export function gotSession(f, key, ev) {
  const d = ev.detail;
  claimed(f, key, d.id, (cur) => {
    // The one-shot `run` (a sign-in) is spent: bx-terminal typed it before
    // it said so, and a new element for this tab (the window reopened) must
    // not type it into the live shell again. (A draft, too: its <bx-agent>
    // holds it now.) The server reports the EFFECTIVE scope plus the scopes
    // this user may pick on this tile — the select renders that list (D54).
    const { run, draft, ...c } = cur;
    return { ...c, kind: d.kind || c.kind || 'shell', name: c.name || d.name || '', net: d.net || c.net || null, scopes: d.scopes || c.scopes || null,
      label: d.label || '', baseOutdated: !!d.baseOutdated, ...(isSeveral(d) ? { tiles: d.tiles } : {}), ...sessionEcho(f, ev, key) };
  });
}

// resumeHistory reopens a past session live (POST /term/sessions {resume}:
// the agent replays the earlier turns, then continues). replaceKey swaps the
// read-only tab it was being viewed in for the live one, in place.
export function resumeHistory(f, row, replaceKey) {
  if (isElsewhere(f, row)) return resumeThere(f, row).then((why) => { if (!why && replaceKey) f._closeTerm(replaceKey, true); });
  const i = replaceKey ? f._sessions.findIndex((t) => t.key === replaceKey) : -1;
  // in place of the read-only tab it was viewed in: its ref, so it opens where that tab was (D202)
  const tab = { key: uid(), ref: i >= 0 ? f._sessions[i].ref || uid() : uid(), id: null, kind: 'agent', provider: row.provider, resume: row.id, name: row.name || '', vm: wantVM(f), ...(isSeveral(row) ? { tiles: row.tiles } : {}) };
  f._sessions = i >= 0 ? f._sessions.map((t, j) => (j === i ? tab : t)) : [...f._sessions, tab];
  f._setActive(i >= 0 ? i : f._sessions.length - 1);
}

// restartAgent: an agent tab's network / tile-API / GPU changed, or its
// tiles, or what it signs in with. They are fixed when its sandbox starts,
// so — like a shell — it restarts; unlike a shell it keeps its conversation,
// and its tab: xbind ends the session and opens another in its place (POST
// …/restart), which goes on here with the tab's key, its element and what is
// typed in its box (agent-goes-on.js). A restart asked for elsewhere, or one
// that waited, ends up in the same place by the events and the listing
// (goesOnTab, term-sessions.js tabsFrom). idle: not before the turn that runs
// has ended, which xbind keeps with the session and says of it. A tab whose
// target changed restarts onto it (?deployment=); one the server doesn't echo
// ends (targetRefused, 11-contract §7.4). Resolves false when declined (the
// picker snaps back). signin: the saved sign-in the person chose for this
// session on its own card (D267). asked: called once nothing of it is asked
// (any more), whatever the answer was.
export async function restartAgent(f, i, patch, { what = '', quiet = false, signin = '', idle = false, asked: over = null } = {}) {
  const cur = f._sessions[i];
  if (!cur?.id || cur.ended || cur.restarting) return false;
  // quiet: the person just asked for what needs it (a sign-in they saved, D230)
  const ok = quiet || await f._confirm(`Restart this agent ${what}?`,
    'Its sandbox restarts with the new setting. The conversation continues: Claude Code, Codex and OpenCode reopen their own, another agent is told what was said.',
    'Restart');
  // on more tiles: which home it has there is asked first, where there is no answer (their question, once for all)
  const several = patch.tiles?.length > 1 ? patch.tiles : null, talk = cur.home?.mode === 'own';
  let asked = ok && patch.tiles ? await askHome(f, undefined, several, talk) : null;
  over?.();
  if (!ok || asked === false) return false;
  const want = { ...cur, ...patch }, key = cur.key, { tiles: _, ...picked } = patch;
  const mark = (x) => { f._sessions = f._sessions.map((t) => (t.key === key ? { ...t, ...x } : t)); };
  f._setActive(i);
  if (!idle) mark({ ...patch, restarting: true });
  let id = cur.id;
  try {
    for (let again = 0; ; again++) {
      const r = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(id)}/restart${targetQuery(want)}`, {
        method: 'POST', headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ net: want.net || undefined, api: want.api !== false, gpu: want.gpu || 'none', vm: !!want.vm, signin: signin || undefined, tiles: patch.tiles || undefined,
          when: idle ? 'idle' : undefined, home: asked ? 'ask' : undefined }),
      });
      const j = await r.json().catch(() => ({}));
      if (again < 3 && r.status === 404 && j.to) { id = j.to; continue; } // opened again as that one meanwhile
      if (again < 3 && r.status === 409 && j.needsHome) { // a tile changed since it was answered
        asked = await askHome(f, undefined, several, talk); over?.();
        if (asked === false) { mark({ ...cur, tiles: cur.tiles, restarting: false }); return false; }
        continue;
      }
      if (!r.ok) throw new Error(j.error || `restart failed (${r.status})`);
      if (j.waits) return true;
      const s = j.session, refused = targetRefused(f, want, s);
      if (refused) throw new Error(refused);
      claimed(f, key, s.id, ({ tiles, ended, ...t }) => ({ ...t, ...picked, ...(isSeveral(s) ? { tiles: s.tiles } : {}), restarting: false, was: s.was, home: s.home || t.home,
        net: want.net ?? s.net ?? null, scopes: s.scopes ?? t.scopes, label: s.label || '' }));
      return true;
    }
  } catch (e) {
    // refused before it ended (a sign-in switch the rule refused meanwhile, D361; a picker it can't have): the
    // session runs on — its tab back as it was; else ended, with its (now gone) id
    const live = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(id)}`).then((r) => r.ok, () => false);
    mark(live ? { ...cur, id, tiles: cur.tiles, restarting: false } : { restarting: false, ended: true });
    f._confirm('The agent could not restart', String(e.message || e), 'OK');
  }
  return true;
}

/** goesOnTab(f, key, to): the session on tab `key` said which one takes its place (its row brings it: tabsFrom), or ('') that none could. */
export function goesOnTab(f, key, to) {
  f._sessions = f._sessions.map((t) => (t.key !== key || standsFor(t, to) ? t : { ...t, restarting: !!to, ...(to ? {} : { ended: true }) }));
  f._relist();
}

/** openPast(f, id): a past session's transcript, read-only — also of one that went on as another. */
export async function openPast(f, id) {
  const at = f._sessions.findIndex((t) => t.history === id);
  if (at >= 0) { f._setActive(at); return; }
  const row = (await agentHistory(f.src)).find((r) => r.id === id);
  if (row && f.isConnected) openHistory(f, row);
}

// the launcher menu items (the + button's):
// last choice on top, then Bash and one entry per agent provider, then the
// recent sessions as a submenu.
export function launcherItems(f) {
  const provs = f._providers || [];
  const label = (k) => (k.kind === 'shell' ? 'Bash' : (provs.find((p) => p.id === k.provider)?.name || k.provider || 'Agent'));
  const start = (k) => begin(f, kindKey(k), (o) => f._startKind(k.kind === 'shell' ? 'shell' : 'agent', k.kind === 'shell' ? null : k.provider, { ...o, tiles: startTiles(f) }));
  const agent = (p) => ({ label: p.name, icon: 'agent', action: () => start({ kind: 'agent', provider: p.id }) });
  const items = [];
  const { shown, hidden } = splitHidden(provs);
  const last = lastKind(), on = startTiles(f);
  if (on) items.push({ kind: 'header', label: `On ${tilesWord(on.length)}` }); // (ticked on the start screen: what is started here is on them too)
  if (last && (last.kind === 'shell' || shown.some((p) => p.id === last.provider))) {
    items.push({ label: label(last), hint: 'last', icon: 'refresh', action: () => start(last) });
    items.push({ kind: 'sep' });
  }
  items.push({ label: 'Bash', icon: 'terminal', action: () => start({ kind: 'shell' }) });
  items.push(...shown.map(agent));
  if (hidden.length) {
    items.push({ label: HIDDEN.fold, icon: 'eye-slash', hint: `${hidden.length}`, items: [...hidden.map(agent),
      { kind: 'sep' }, { label: HIDDEN.settings, icon: 'settings', action: () => openHarnessSettings() }] });
  }
  items.push({ kind: 'sep' }, { label: 'Several tiles…', icon: 'grid', hint: on ? tilesWord(on.length) : '', action: () => openSeveral(f) });
  const guests = guestItems(f), recent = recentRows(f);
  if (guests.length) items.push({ kind: 'header', label: 'Running' }, ...guests);
  if (recent.length) {
    items.push({ kind: 'sep' });
    items.push({ label: 'Recent sessions', items: recent.map((r) => ({ label: rowTitle(r), hint: `${provName(f, r.provider)}, ${ago(r.ended)}`, action: () => openHistory(f, r) })) });
  }
  return items;
}
