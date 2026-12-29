// web/term-sessions.js — the browser's view of the terminal session
// directory (D73). Which live sessions a user has on a tile is the SERVER's
// knowledge (GET /api/xbin/term/sessions, docs/protocol.md), so every
// browser the user signs into shows the same tabs and a user switch on one
// browser shows only that user's; a tab's name lives on the session; the
// window's own state (open, active tab, geometry) is a per-user pref.
// Nothing that identifies a session is kept in the browser any more — the
// one legacy record (`localStorage['bx-term:<tile>']`, D66 and before) is
// read once, adopted, and removed.
//
// Imports only several.js (pure) and takes its fetch/storage as arguments, so
// hack/term-sessions.test.mjs runs it under node (`make js-test`).
import { tilesFields } from './several.js';

export const legacyKey = (cwd) => `bx-term:${cwd}`;
// the pref key is one path segment of /api/xbin/prefs/<key>: no slashes
export const prefKey = (cwd) => `term:${cwd.replaceAll('/', ':')}`;
// the tile's VM choice for new sessions: its own key, because the window
// pref is deleted whenever the window closes with no tabs
export const vmPrefKey = (cwd) => `termvm:${cwd.replaceAll('/', ':')}`;
export const uid = () => Math.random().toString(36).slice(2, 9);

const JSON_HDR = { 'Content-Type': 'application/json' };

// Layouts the window pref never records: the Deployments layout
// (<bx-deployments>) is saved as the terminal layout in its place — alone,
// even when the terminal sat beside it (D129) — so a window never reopens
// onto it by itself, and an xbind without tile deployments, which has no
// such layout, never restores one into an empty window body.
const UNSAVED_LAYOUTS = { deployments: 'term' };
// The window's panels, in the layout switcher's order (web/frame-panels.js).
export const PANELS = ['code', 'logs', 'prs', 'deployments'];

// layoutToPref({layout, beside, paneW}) → the layout part of the window pref
// (D129): code beside the terminal as `layout: 'split'` (what older frames
// restore), another panel beside it as `beside: true` (older frames show
// that panel alone), the panel's width (percent) as `paneW`; the
// Deployments layout as the terminal alone.
export function layoutToPref({ layout, beside, paneW }) {
  const p = { layout: layout === 'deployments' || !PANELS.includes(layout) ? 'term' : layout, paneW };
  if (p.layout !== 'term' && beside) {
    if (p.layout === 'code') p.layout = 'split';
    else p.beside = true;
  }
  return p;
}

// layoutFromPref(w) → what a saved window restores: {layout, beside} (absent
// when the pref names a layout this frame doesn't restore — a newer one's,
// or the Deployments layout, NP-10-2), and paneW (absent unless a usable
// percent; an older pref's `codeW`, its code panel's width, when there is
// no paneW), clamped to 10–90.
export function layoutFromPref(w) {
  const out = {};
  const l = w?.layout === 'split' ? 'code' : w?.layout;
  if (l === 'term' || (PANELS.includes(l) && l !== 'deployments')) {
    out.layout = l;
    out.beside = l !== 'term' && (w.layout === 'split' || w.beside === true);
  }
  const pw = Number(w?.paneW ?? w?.codeW);
  if (pw > 0 && pw < 100) out.paneW = Math.max(10, Math.min(90, pw));
  return out;
}

// windowPref(w) → the window state as the pref stores it.
export function windowPref(w) {
  if (!w || !Object.hasOwn(UNSAVED_LAYOUTS, w.layout)) return w;
  const { beside, ...rest } = w;
  return { ...rest, layout: UNSAVED_LAYOUTS[w.layout] };
}

// makeStore({fetch, storage}) → the calls <bx-frame> makes.
export function makeStore({ fetch: f = globalThis.fetch, storage = globalThis.localStorage } = {}) {
  const json = async (url, init) => {
    const r = await f(url, init);
    if (!r.ok) throw new Error(`${r.status}`);
    const t = await r.text();
    return t ? JSON.parse(t) : null;
  };
  return {
    // the caller's live sessions on this tile, oldest first ([] on any failure) — with those of other tiles that work
    // here too (several=1), whose tabs are in their first tile's window (several.js splitRows)
    list: (cwd) => json(`/api/xbin/term/sessions?cwd=${encodeURIComponent(cwd)}&several=1`).then((l) => (Array.isArray(l) ? l : [])).catch(() => []),
    rename: (id, name) => f(`/api/xbin/term/sessions/${encodeURIComponent(id)}`, { method: 'PATCH', headers: JSON_HDR, body: JSON.stringify({ name }) }).catch(() => {}),
    // the window: {open, active, pop} per user (null = never saved)
    loadWindow: (cwd) => json(`/api/xbin/prefs/${encodeURIComponent(prefKey(cwd))}`).then((w) => (w && typeof w === 'object' ? w : null)).catch(() => null),
    saveWindow: (cwd, w) => f(`/api/xbin/prefs/${encodeURIComponent(prefKey(cwd))}`, w ? { method: 'PUT', headers: JSON_HDR, body: JSON.stringify(windowPref(w)) } : { method: 'DELETE' }).catch(() => {}),
    // whether new sessions on this tile start in a VM sandbox (per user;
    // off = no pref at all)
    loadVM: (cwd) => json(`/api/xbin/prefs/${encodeURIComponent(vmPrefKey(cwd))}`).then((v) => v === true).catch(() => false),
    saveVM: (cwd, on) => f(`/api/xbin/prefs/${encodeURIComponent(vmPrefKey(cwd))}`, on ? { method: 'PUT', headers: JSON_HDR, body: 'true' } : { method: 'DELETE' }).catch(() => {}),
    // the legacy browser record, read once and removed: its window state and
    // the tab names it held by session id (the caller adopts the names of
    // the ids the server still lists as the caller's)
    migrateLegacy(cwd) {
      let raw = null;
      try { raw = storage?.getItem(legacyKey(cwd)); if (raw) storage.removeItem(legacyKey(cwd)); } catch { /* storage off */ }
      if (!raw) return null;
      let v;
      try { v = JSON.parse(raw); } catch { return null; }
      const names = {};
      for (const s of v?.sessions ?? []) if (s?.id && s.name) names[s.id] = String(s.name);
      const window = v && ('open' in v || v.pop) ? { open: !!v.open, active: v.active | 0, pop: v.pop && 'dx' in v.pop ? v.pop : null } : null;
      return { window, names };
    },
  };
}

// The Agent tab's guided sign-in (agent-signin.js, D178) runs the CLI's
// login in a shell session of its own, which is never a tab: it opens it
// with /ws/term?purpose=signin, and xbind marks the session from its first
// listing on — purpose "signin", which only xbind sets (a name is anyone's
// to give, so it hides nothing; the security review of D178).
export const SIGNIN_PURPOSE = 'signin';

// visibleRows(rows) → the listing without guided sign-ins' shells; an agent
// session is always a tab.
export function visibleRows(rows) {
  return rows.filter((s) => !((s.kind || 'shell') === 'shell' && s.purpose === SIGNIN_PURPOSE));
}

// newest(fn) → fn, whose answer is null when another call started after it:
// listings can answer out of order on a loaded machine, and one asked before
// a session ended, answered after the listing that ended its tab, would make
// that tab live again. The newer call says what the tabs are now.
export function newest(fn) {
  let last = 0;
  return async (...args) => {
    const n = ++last;
    const r = await fn(...args);
    return n === last ? r : null;
  };
}

// tabsFrom(server, local) → the tab list after a listing: the server's
// rows in its order, each keeping the local tab's `key` (lit's repeat must
// not remount a live terminal) and its `ref` (the window's layout places the
// session by it, D202 — a restart changes the key, never the ref), what the
// session frame told the local tab
// (baseOutdated) and — this matters — the pickers the local tab ASKED for
// (net/gpu/api): the server reports the effective, clamped values, and a
// changed picker attribute restarts a live terminal (bx-terminal), so a
// clamp must not read as a new request. A tab first seen here takes the
// server's values (it reattaches by id; the pickers are display then).
// Then the local tabs the server does not know yet — the ones still
// spawning (id null).
//
// A server row no local tab has is a spawning tab's only where nothing else
// can pair: exactly one tab of the row's kind is spawning and the row is the
// only unknown one of that kind — an "open" event can reach this browser
// before the socket that spawned it gets its session frame, and a fresh tab
// beside the spawning one would show the session twice. That is a GUESS
// (`guess`: the tab as it was, to go back to — claimTab): the tab keeps all
// it asked for and starts with (its element is never handed a guessed id:
// frame-ide-view.js), and shows the row's name, label, status and the scopes
// its picker offers. With more than one to pair, which session is whose is
// unknown until each element says: those rows wait, in no tab, and the
// frame lists again once a tab learns its session (frame-launcher.js
// claimed). (The first spawning tab used to take the row: with a slow start
// among several, the wrong one — and the dedupe then removed that tab,
// 2026-12-17.) With no tab of its kind spawning, the row is a tab of its own
// (another browser's start, a sub-agent's): never one of another kind. A
// guessed tab whose row is gone is spawning again.
//
// A session xbind opened again as another — more tiles, another sign-in, a
// picker, in whichever browser — goes on in the tab it had: the new row says
// which sessions it goes on from (`was`), and that tab takes its id, with the
// same key and ref, so nothing of it moves. Between the end of the one and
// the row of the other the tab is `restarting`, not ended. A spawning tab's
// one-shot `run` command (a sign-in) rides along: the listing can land
// before the terminal's session frame, which is when bx-terminal types it.
export function tabsFrom(server, local) {
  const listed = new Set(server.map((s) => s.id));
  const byId = new Map(local.filter((t) => t.id).map((t) => [t.id, t]));
  // A PAST-session tab (history: a persisted transcript, read-only) has no
  // live id and never gets one: kept as is, never paired with a server row.
  const past = local.filter((t) => !t.id && t.history);
  const pending = local.filter((t) => !t.history && (!t.id || (isGuess(t) && !listed.has(t.id))))
    .map((t) => (t.id ? t.guess : withoutGuess(t)));
  const kindOf = (t) => t.kind || 'shell';
  const went = new Set(server.flatMap((s) => s.was || []));
  const cameFrom = (s) => (s.was || []).map((id) => byId.get(id)).find((t) => t && !isGuess(t) && !listed.has(t.id));
  const unknown = server.filter((s) => !byId.has(s.id) && !cameFrom(s));
  const pairFor = (kind) => {
    const mine = pending.filter((t) => kindOf(t) === kind);
    if (!mine.length) return null;
    return mine.length === 1 && unknown.filter((s) => kindOf(s) === kind).length === 1 ? mine[0] : WAIT;
  };
  const tabs = [];
  for (const s of server) {
    const kind = kindOf(s);
    const was = byId.get(s.id);
    if (was && isGuess(was)) { tabs.push(guessed(s, was, was.guess)); continue; } // still a guess
    const p = was || cameFrom(s) ? null : pairFor(kind);
    if (p === WAIT) continue;
    const from = was || p ? null : cameFrom(s);
    if (p) { pending.splice(pending.indexOf(p), 1); const as = { ...p, key: p.key ?? uid(), ref: p.ref ?? uid() }; tabs.push(guessed(s, as, as)); continue; }
    tabs.push({
      key: (was || from)?.key ?? uid(), ref: (was || from)?.ref ?? uid(), id: s.id, kind,
      provider: s.provider || was?.provider || '', status: s.status || was?.status || '',
      net: was ? (was.net ?? null) : (s.net || null), gpu: was ? (was.gpu || 'none') : (s.gpu || 'none'), api: was ? was.api !== false : s.api !== false,
      vm: s.vm ?? !!was?.vm,
      name: s.name || '', scopes: s.scopes ?? was?.scopes ?? null, label: s.label || '',
      ...(s.origin ? { origin: s.origin } : {}), // "agent": the person's workspace agent started it (D229)
      ...tilesFields(s), // on several tiles: all of them, this window's first
      ...(s.was ? { was: s.was } : {}), // the sessions it goes on from
      ...(s.parent ? { parent: s.parent } : {}), // a sub-agent of that session (D345): its tab sits after its parent's
      ...((s.home ?? was?.home) ? { home: s.home ?? was.home } : {}), // which home it mounts: theirs, or the tile's fresh home (D255)
      baseOutdated: !!was?.baseOutdated,
      ...(was?.run ? { run: was.run } : {}),
    });
  }
  // An AGENT tab whose session the server no longer lists is kept, marked
  // ended: its transcript (and the error that ended it — the login hint, a
  // crash) must outlive the session, until the user dismisses the tab. A
  // shell tab that vanished is dropped as before (its scrollback is gone
  // with the PTY; the emulator convention is that an exited shell closes).
  const ended = local.filter((t) => t.id && !isGuess(t) && !listed.has(t.id) && !went.has(t.id) && t.kind === 'agent').map((t) => (t.restarting ? t : { ...t, ended: true }));
  return [...tabs, ...ended, ...past, ...pending];
}

/** standsFor(row, id): the row (a tab's, a listing's) is session id, or the one it was opened again as. */
export const standsFor = (row, id) => !!id && (row.id === id || !!row.was?.includes(id));

const WAIT = {}; // pairFor: more than one session and spawning tab of a kind to pair
// a tab's id is a listing's guess its element has not confirmed (an id-less tab's `guess` is left from before)
const isGuess = (t) => !!(t.id && t.guess);
const withoutGuess = (t) => { if (!('guess' in t)) return t; const { guess, ...rest } = t; return rest; };
// guessed(s, t, as) → spawning tab t (as it was: `as`) shown as row s's — with its home (D255): a claim that confirms the
// guess brings no listing after it, so the status bar's home is the row's from here (without it, never said)
const guessed = (s, t, as) => ({ ...t, id: s.id, name: s.name || t.name || '', label: s.label || t.label || '', status: s.status || t.status || '', scopes: s.scopes ?? t.scopes ?? null,
  ...(s.home ? { home: s.home } : {}), ...tilesFields(s), guess: as });

// claimTab(tabs, key, id, fields) → the tabs once the element on tab `key`
// said its session is `id` (bx-terminal's session frame, bx-agent's start,
// an agent restart's answer): that tab has it, no guess any more, with
// fields(tab) applied — to the tab as it was before, where a listing had
// guessed another session for it. One tab per session: another tab that
// only GUESSED this one (tabsFrom) goes back to spawning, as it was — the
// same key and ref, its element still starting its own session, the strip
// and the layout unchanged — and a tab that holds it for real (a listing's
// tab of the same session) goes: the element's own tab wins. A key no tab
// has changes nothing.
export function claimTab(tabs, key, id, fields = (t) => t) {
  if (!tabs.some((t) => t.key === key)) return tabs;
  const out = [];
  for (const t of tabs) {
    if (t.key === key) out.push({ ...fields(withoutGuess(isGuess(t) && t.id !== id ? t.guess : t)), id });
    else if (t.id !== id) out.push(t);
    else if (isGuess(t)) out.push(t.guess);
  }
  return out;
}

// clampActive(i, n): the active index inside the tab list.
export const clampActive = (i, n) => (n ? Math.min(Math.max(0, i | 0), n - 1) : 0);

// activeIndex(tabs, key, fallback): the index of the tab with `key` — the
// active tab is tracked by identity, so a tab ending or a listing reordering
// never moves the selection onto a DIFFERENT session — else the clamped
// fallback index.
export function activeIndex(tabs, key, fallback) {
  const i = key ? tabs.findIndex((t) => t.key === key) : -1;
  return i >= 0 ? i : clampActive(fallback, tabs.length);
}
