/**
 * shell-mobile.js — the xbin app's mobile screens in the shell (D348): the
 * sidebar's Mobile screens section (shell/bx-side.js draws it from
 * mobileSide), their tabs among the screens' (D405: shell-tabs.js draws them;
 * which are open is the layout's side.mobileTabs, a key every shell keeps),
 * the editor shown in place of the canvas while one is in front,
 * New mobile screen, and the Layout menu's "Mobile copy" of a web screen
 * (kinds never convert: the web screen stays as it is).
 *
 * The editor is xbind's chrome, /vendor/bx-mobile-screen.js (with
 * /vendor/mobile-screens.js, the writer's rules, and /vendor/mobile-store.js,
 * the org screens' drafts), imported on first use — an xbind without it (a
 * current shell on an older xbind) leaves the group listing the screens and
 * says so when one is opened. Its writes are the shell's own: a person's
 * mobile screens are the layout's `_mobileScreens`, kept aside by
 * splitScreens and saved by the shell's debounced save (so another tab and
 * the app follow through the layout sync, layout-sync.js); an org's through
 * PUT /screens/org, its draft in the mobileDrafts pref (never the layout's
 * drafts.org). The open screen is in the page's URL as ?mobile=<id>, beside
 * the route's own parameters (shell-route.js keeps unknown ones).
 *
 * A card whose tile is switched off (D351) is the editor's static card, its
 * place kept; one whose tile is no longer a component says when it was
 * deleted where GET /tiles/deleted gives the person its record (an admin, a
 * tile manager), read only while the open screen holds such a tile
 * (deletedList, which the inbox's hook shares).
 *
 *   mobileSide(s)        the sidebar section's state: {mine, org, tabs, open, dirty}
 *   mobileTabs(s) / closeMobileTab(s, id) / mobileMenu(s, sc)   its tabs, and their menu
 *   openMobile(s, id) / closeMobile(s) / newMobile(s) / mobileCopy(s, id)
 *   mobileView(s)        the editor, for <main> (nothing while none is open)
 *   mobileToggle(s, path) a sidebar tile's click while it is open: the tile's card added
 *   mobileUpdated(s)     after each update: the URL's ?mobile= once the layout is in
 *   mobileTestApi(s)     the harness's handle (bx-shell testApi)
 *   deletedList(s, who, missing)  GET /tiles/deleted's records for the tiles `missing` names
 */
import { html, nothing } from 'lit';
import { isMobileScreen, screenIcon } from './modes.js';
import { readingOrder } from './mobile-order.js';
import { mobileTabIds } from './side-model.js';
import { openTileItems, tileMenuItems } from './menus.js';
import { agentTileItems } from './shell-agent.js';
import { buildPhaseOf } from './shell-kit.js';
import { askIcon } from './shell-icon-pick.js';
import { forget } from './shell-tabgroups.js';

const uid = () => Math.random().toString(36).slice(2, 9);
const MODS = ['/vendor/mobile-screens.js', '/vendor/mobile-store.js', '/vendor/bx-mobile-screen.js'];
const OLD_XBIND = 'this xbind has no mobile screen editor: update xbind to edit mobile screens';

// the vendor modules, once: {lib, store}, or false on an xbind without them
function load(s) {
  s._mobileMods ??= Promise.all(MODS.map((m) => import(m))).then(([lib, store]) => ({ lib, store }), () => false);
  return s._mobileMods;
}
const say = (s, level, message) => s._pushToast('mobile screens', { level, message });
const fetcher = () => window.xbin?.fetch ?? fetch;

// the URL's ?mobile=: another tab brought to the front is a new history entry, as for a web screen (shell-route.js)
function setParam(id, push = false) {
  const u = new URL(location.href);
  if ((u.searchParams.get('mobile') ?? '') === id) return;
  if (id) u.searchParams.set('mobile', id); else u.searchParams.delete('mobile');
  if (push) history.pushState(null, '', u); else history.replaceState(history.state, '', u);
}
const allMobile = (s) => [...(s._mobileScreens ?? []), ...(s._orgMobile ?? [])];

// ---- as tabs (D405): the ids open are the person's, in the layout's side.mobileTabs ----
/** mobileTabs(s) → [{kind: 'mobile', id, s}] in the strip: the open ones, and always the one shown. */
export function mobileTabs(s) {
  const all = allMobile(s), ids = mobileTabIds(s._side, all);
  if (s._mobileOpen && !ids.includes(s._mobileOpen)) ids.push(s._mobileOpen);
  return ids.map((id) => ({ kind: 'mobile', id, s: all.find((x) => x.id === id) })).filter((t) => t.s);
}
const setTabs = (s, ids) => { s._side = { ...s._side, mobileTabs: ids }; s._save(); };
/** closeMobileTab(s, id): the tab goes, the screen stays in the sidebar; shown, the web screen before it comes back. */
export function closeMobileTab(s, id) {
  setTabs(s, mobileTabIds(s._side, allMobile(s)).filter((x) => x !== id));
  if (s._mobileOpen === id) closeMobile(s);
}
/** mobileMenu(s, sc, {folder, group, at}) → the items of a mobile screen's tab and sidebar row (group: its lines about tab groups; at: where the menu opened). */
export function mobileMenu(s, sc, { folder = null, group = [], at = {} } = {}) {
  const may = !sc.org || !!(s._isAdmin || s._adminOrgs?.has(sc.org)), hint = may ? '' : 'org admins';
  const open = mobileTabIds(s._side, allMobile(s)).includes(sc.id);
  const run = async (fn) => {
    const m = await load(s);
    if (!m) { say(s, 'warn', OLD_XBIND); return; }
    const v = sc.org ? org(s, m, sc.id) : own(s, m, sc.id), r = await fn(v.ops);
    if (r && r.ok === false) say(s, 'error', r.message || 'Not saved.');
  };
  const rename = () => { const now = sc.name ?? '', v = prompt('Mobile screen name:', now)?.trim(); if (v && v !== now) run((ops) => ops.meta({ name: v })); };
  return [
    ...(s._mobileOpen === sc.id ? [] : [{ icon: 'device', label: 'Open', action: () => openMobile(s, sc.id) }]),
    { icon: 'pencil', label: 'Rename…', disabled: !may, hint, action: rename },
    { icon: 'tag', label: 'Icon…', disabled: !may, hint: hint || screenIcon(sc), action: () => askIcon(s, { value: screenIcon(sc), title: sc.name, at }, (icon) => run((ops) => ops.meta({ icon }))) },
    { kind: 'sep' }, ...group,
    ...(folder ? [{ icon: 'folder', label: 'Take out of its folder', action: folder }] : []),
    ...(open ? [{ icon: 'xmark', label: 'Close', title: 'closes the tab; the screen stays in the sidebar', action: () => closeMobileTab(s, sc.id) }] : []),
    { icon: 'trash', label: sc.org ? `Delete for everyone in ${sc.org}…` : 'Delete…', danger: true, disabled: !may, hint,
      action: () => { if (confirm(`Delete the mobile screen "${sc.name}"${sc.org ? ` for everyone in ${sc.org}` : ''}? Its tiles stay.`)) run((ops) => ops.remove()); } },
  ];
}

/** mobileSide(s) → the sidebar's section: the person's mobile screens, their orgs', the open tabs, the one shown, the dirty drafts. */
export function mobileSide(s) {
  return { mine: s._mobileScreens ?? [], org: s._orgMobile ?? [], open: s._mobileOpen ?? '', tabs: new Set(mobileTabs(s).map((t) => t.id)),
    dirty: new Set(Object.entries(s._mobileDrafts ?? {}).filter(([, d]) => d.dirty).map(([id]) => id)) };
}

// fn() once the shell has read its tiles again after an event (at most 2 s on): the editor then judges a card by
// the tile's state now — a lifecycle change's reload never loads a frame of a tile switched off
function afterComponents(s, fn) {
  const was = s._components;
  let n = 0;
  const tick = () => (s._components !== was || ++n > 40 ? fn() : setTimeout(tick, 50));
  setTimeout(tick, 0);
}

/**
 * deletedList(s, who, missing) → the records GET /tiles/deleted gives this
 * person (D351: a workspace admin every one, a tile's recorded managers
 * theirs; anyone else and an older xbind none), as held now. Read again —
 * then a render — when the set of tiles `missing` names (paths that are no
 * longer components) changes for that caller (`who`), and when an admin's
 * deleted-tiles event says a tile was deleted or restored; never while
 * nothing is missing.
 */
export function deletedList(s, who, missing) {
  if (s._deletes?.m) return s._deletes.records; // shell-delete.js holds them (read at load, followed on the person's own socket)
  const d = s._deletedTiles ??= { by: {}, list: [], off: null };
  d.off ??= window.xbin?.events?.on((e) => { if (e.type === 'deleted-tiles') { for (const k of Object.keys(d.by)) d.by[k] = '\u0000'; s.requestUpdate(); } }) ?? true;
  const key = [...new Set(missing)].sort().join('\n');
  if (key !== d.by[who]) {
    d.by[who] = key;
    if (key) {
      fetch('/api/xbin/tiles/deleted', { credentials: 'same-origin' }) // the person's own session: no tile's credential lists these
        .then((r) => (r.ok ? r.json() : null)).catch(() => null)
        .then((j) => { if (d.by[who] !== key) return; d.list = Array.isArray(j?.deleted) ? j.deleted : []; s.requestUpdate(); });
    }
  }
  return d.list;
}

export async function openMobile(s, id, { push = true } = {}) {
  const m = await load(s);
  if (!m) { say(s, 'warn', OLD_XBIND); return false; }
  s._mobileReady = m;
  // a save of a tile's code reloads its live card, as it reloads its window (once, for the page's life)
  s._mobileEvents ??= window.xbin?.events?.on((e) => {
    if (e.type === 'reload' && e.component) afterComponents(s, () => s.renderRoot.querySelector('bx-mobile-screen')?.reload(e.component));
  }) ?? true;
  if (!s._mobileDraftsRead) { s._mobileDraftsRead = true; s._mobileDrafts = { ...(await m.store.readDrafts(fetcher())), ...(s._mobileDrafts ?? {}) }; }
  s._mobileOpen = id;
  s._mobileFrom = s._active;
  if (s._mobile) s._drawer = false;
  const ids = mobileTabIds(s._side, allMobile(s));
  if (!ids.includes(id)) setTabs(s, [...ids, id]);
  setParam(id, push);
  s.requestUpdate();
  return true;
}
/** closeMobile(s): the web screen shows again; the tab stays (closeMobileTab takes it away). */
export function closeMobile(s, { push = s._active === s._mobileFrom } = {}) { // (another web screen now: that is its own entry)
  if (!s._mobileOpen) return;
  s._mobileOpen = '';
  setParam('', push);
  s.requestUpdate();
}

// a person's new mobile screen in the layout, opened with its name to type
async function addOwn(s, make) {
  const m = await load(s);
  if (!m) { say(s, 'warn', OLD_XBIND); return ''; }
  const sc = make(m.lib);
  s._mobileScreens = [...(s._mobileScreens ?? []), sc];
  s._save();
  s.requestUpdate();
  await openMobile(s, sc.id);
  s.updateComplete.then(() => s.renderRoot.querySelector('bx-mobile-screen')?.updateComplete).then(() => {
    const n = s.renderRoot.querySelector('bx-mobile-screen')?.renderRoot.querySelector('.name');
    n?.focus(); n?.select();
  });
  return sc.id;
}
const compOf = (s) => { const m = new Map((s._components ?? []).map((c) => [c.path, c])); return (p) => m.get(p) ?? null; };

/** newMobile(s) → a new, empty mobile screen of the person's, open in the editor. */
export const newMobile = (s) => addOwn(s, (lib) => lib.newMobileScreen({ id: uid(), name: `Mobile screen ${(s._mobileScreens ?? []).length + 1}` }));

/** mobileCopy(s, id) → a mobile copy of the web screen id (personal or org, its draft if one is open): its name, its emoji, its tiles in reading order. */
export function mobileCopy(s, id) {
  const own = s._screens.find((x) => x.id === id), os = (s._orgScreens ?? []).find((x) => x.id === id);
  const d = os ? s._orgDrafts?.[id] : null;
  const web = own ?? (os && (d ? { ...os, tiles: d.tiles, arrange: d.arrange ?? os.arrange } : os));
  if (!web || isMobileScreen(web)) return Promise.resolve('');
  return addOwn(s, (lib) => lib.mobileCopy(web, { id: uid(), paths: readingOrder(web), compOf: compOf(s) }));
}

// ---- the editor's data and ops ----
function common(s, screen) {
  const have = new Set((s._components ?? []).map((c) => c.path));
  const missing = s._compsLoaded ? (screen?.tiles ?? []).map((t) => t?.path).filter((p) => p && !have.has(p)) : [];
  return {
    components: s._components ?? [], status: s._status ?? {}, recent: s._recent ?? [], deleted: deletedList(s, 'mobile', missing),
    building: Object.fromEntries((s._components ?? []).map((c) => [c.path, buildPhaseOf(s._canvas?.frameFor(c.path), c)]).filter(([, p]) => p)),
    prompts: Object.fromEntries([...(s._prompts ?? new Map())].map(([p, v]) => [p, v?.n ?? 0]).filter(([, n]) => n)),
    whoLabel: (u) => s._whoLabel(u),
  };
}
const draftOf = (s, id) => s._mobileDrafts?.[id] ?? null;
function setDraft(s, m, id, d) {
  const { [id]: _, ...rest } = s._mobileDrafts ?? {};
  s._mobileDrafts = d ? { ...rest, [id]: d } : rest;
  clearTimeout(s._mobileDraftT);
  s._mobileDraftT = setTimeout(() => m.store.writeDraft(id, d, fetcher(), s._writer), d ? 400 : 0);
  s.requestUpdate();
}
// the shell's own tile picker (menus.js "Open tile" rows: a find box, the
// recent tiles, every other one) for the editor's Add tiles — every row
// shown, not only once a query is typed (the menu opens with the keys in its find box)
function pickTile(s, screen, anchor) {
  return new Promise((resolve) => {
    const items = openTileItems({ components: s._components, tiles: screen.tiles ?? [], recent: s._recent ?? [], showHidden: s._showHidden },
      { openTile: (p) => resolve(p) }).map((it) => (it.quiet ? { ...it, quiet: false, ...(it.disabled ? { hint: 'on this screen' } : {}) } : it));
    s._menu = { items, x: anchor?.left ?? 0, y: anchor?.bottom ?? 0, anchor: anchor ?? null, sheet: s._mobile, title: 'Add a tile' };
  });
}

// the tile on the web screen behind the editor, which comes back to the front
function openOnWeb(s, p) { closeMobile(s); window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: p } })); }

// the tile's own menu (menus.js) from its card here (D407): its panels open in the window docked beside the phone,
// and what would place it on the web screen behind the editor is left out
function tileMenu(s, path, anchor) {
  const ed = () => s.renderRoot.querySelector('bx-mobile-screen');
  const st = { ...s._menuState(), tiles: [], orgScreen: null, draft: null };
  const items = tileMenuItems(path, st, { ...s._menuActions(), frameOpen: (p, layout) => ed()?.openWindow?.(p, layout), openTile: (p) => openOnWeb(s, p) })
    .map((it) => (it.label === 'Open on this screen' ? { ...it, icon: 'window', label: 'Open on the web screen' } : it));
  s._menu = { items: agentTileItems(s, path, items), x: anchor?.left ?? 0, y: anchor?.bottom ?? 0, anchor: anchor ?? null, sheet: s._mobile, title: path, tile: path };
}

function own(s, m, id) {
  const cur = () => (s._mobileScreens ?? []).find((x) => x.id === id);
  // (the layout's mobile screens aren't a reactive property of the shell's: each write asks for its render)
  const put = (n) => { s._mobileScreens = (s._mobileScreens ?? []).map((x) => (x.id === id ? { ...n, mode: 'mobile', parked: true } : x)); s._save(); s.requestUpdate(); };
  return {
    data: { ...common(s, cur()), screen: cur(), kind: 'personal', adminOrgs: [...(s._adminOrgs ?? [])] },
    ops: {
      edit: (fn) => { const c = cur(); if (c) put(fn(c)); },
      meta: async (patch) => { const c = cur(); if (!c) return { ok: false }; const n = m.lib.withMeta(c, patch); if (n === c && patch.icon !== undefined) return { ok: false, message: 'One emoji, or nothing.' }; put(n); return { ok: true }; },
      remove: async () => {
        s._mobileScreens = (s._mobileScreens ?? []).filter((x) => x.id !== id);
        s._side = m.lib.dropMobile({ screens: [], side: s._side }, id).side ?? s._side; // its #mobile: items in the person's folders go with it
        forget(s, id);
        closeMobile(s); s._save();
        return { ok: true };
      },
      share: async (org) => { const r = await m.store.orgShare(cur(), org); if (r.ok) { s._loadShared(); return { ok: true, message: `Shared with ${org}: its members have it now.` }; } return r; },
      pickTile: (anchor) => pickTile(s, cur(), anchor), tileMenu: (path, anchor) => tileMenu(s, path, anchor),
      openTile: (p) => openOnWeb(s, p),
    },
  };
}

function org(s, m, id) {
  const os = () => (s._orgMobile ?? []).find((x) => x.id === id);
  const o = os(), d = draftOf(s, id), st = m.store;
  const meta = !!(s._isAdmin || s._adminOrgs?.has(o.org));
  const screen = st.orgScreenOf(o, d);
  return {
    data: { ...common(s, screen), screen, kind: 'org', org: st.orgView(o, d, { admin: meta, adminOrgs: [] }), adminOrgs: [] },
    ops: {
      edit: (fn) => { const dd = draftOf(s, id), oo = os(); if (!dd || !oo) return; setDraft(s, m, id, { ...dd, tiles: fn(st.orgScreenOf(oo, dd)).tiles, dirty: true }); },
      meta: async (patch) => { const r = await st.orgMetaPut(os(), patch); if (r.ok) await s._loadShared(); return r; },
      remove: async () => { const r = await st.orgDelete(os()); if (r.ok) { setDraft(s, m, id, null); closeMobile(s); await s._loadShared(); } return r; },
      enterDraft: () => { const oo = os(); if (!oo?.canEdit || draftOf(s, id)) return; s._mobileDrafts = { ...(s._mobileDrafts ?? {}), [id]: { tiles: m.lib.withCards(oo, m.lib.cardsOf(oo, compOf(s))).tiles, baseRev: oo.rev ?? 1, dirty: false } }; s.requestUpdate(); },
      discardDraft: () => setDraft(s, m, id, null),
      publish: async (force = false) => {
        const oo = os(), dd = draftOf(s, id);
        if (!oo || !dd) return { ok: false };
        const r = await st.orgPublish(oo, dd, force);
        await s._loadShared();
        if (!r.ok) return r;
        setDraft(s, m, id, null);
        return { ok: true, message: `Saved: everyone in ${oo.org} sees rev ${r.body.rev}.` };
      },
      copy: async () => { const oo = os(), dd = draftOf(s, id); await addOwn(s, (lib) => lib.newMobileScreen({ id: uid(), name: `${oo.name} (copy)`, icon: oo.icon, cards: lib.cardsOf(st.orgScreenOf(oo, dd), compOf(s)) })); return { ok: true }; },
      pickTile: (anchor) => pickTile(s, st.orgScreenOf(os(), draftOf(s, id)), anchor), tileMenu: (path, anchor) => tileMenu(s, path, anchor),
      openTile: (p) => openOnWeb(s, p),
    },
  };
}

/** mobileToggle(s, path) → true when the editor takes a sidebar tile's click: the tile's card added to the open mobile screen (selected when it is there). */
export function mobileToggle(s, path) {
  const ed = s._mobileOpen ? s.renderRoot.querySelector('bx-mobile-screen') : null;
  if (!ed?.addTile) return false;
  ed.addTile(path);
  if (s._mobile) s._drawer = false;
  return true;
}

/** mobileView(s) → the editor for the open mobile screen, or nothing. */
export function mobileView(s) {
  const id = s._mobileOpen;
  if (!id) return nothing;
  const m = s._mobileReady;
  if (!m) { load(s).then((x) => { s._mobileReady = x; s.requestUpdate(); }); return html`<div class="medit-wait">Loading the editor…</div>`; }
  const v = (s._mobileScreens ?? []).some((x) => x.id === id) ? own(s, m, id) : (s._orgMobile ?? []).some((x) => x.id === id) ? org(s, m, id) : null;
  if (!v) return html`<div class="medit-wait">This mobile screen is gone.</div>`;
  return html`<bx-mobile-screen class="medit" .data=${v.data} .ops=${v.ops}></bx-mobile-screen>`;
}

/** mobileUpdated(s): after each update — open the URL's ?mobile= once the layout is in (and after back and forward); a web screen made active closes the editor. */
export function mobileUpdated(s) {
  if (s._mobileWant === undefined) {
    s._mobileWant = new URLSearchParams(location.search).get('mobile') ?? '';
    addEventListener('popstate', () => { // (after shell-route.js took the screen the entry names)
      const id = new URLSearchParams(location.search).get('mobile') ?? '';
      if (id) s._mobileWant = id; else closeMobile(s, { push: false });
      s.requestUpdate();
    });
  }
  if (s._mobileOpen && s._active !== s._mobileFrom && !s._mobileWant) closeMobile(s);
  if (!s._mobileWant || !s._layoutLoaded || s._routeWant) return;
  const id = s._mobileWant;
  s._mobileWant = '';
  if ((s._mobileScreens ?? []).some((x) => x.id === id) || (s._orgMobile ?? []).some((x) => x.id === id)) openMobile(s, id, { push: false });
  else setParam('');
}

export function mobileTestApi(s) {
  return {
    get mobileScreens() { return s._mobileScreens ?? []; },
    get orgMobile() { return s._orgMobile ?? []; },
    get mobileOpen() { return s._mobileOpen ?? ''; },
    openMobile: (id) => openMobile(s, id),
    closeMobile: () => closeMobile(s),
    closeMobileTab: (id) => closeMobileTab(s, id),
    get mobileTabs() { return mobileTabs(s).map((t) => t.id); },
    newMobileScreen: () => newMobile(s),
    mobileCopy: (id) => mobileCopy(s, id),
    mobileDraft: (id) => draftOf(s, id),
    mobileAddTile: (path) => mobileToggle(s, path), // a sidebar row's click while the editor shows
    // the open editor's own test surface (bx-mobile-screen testApi), null while none is drawn
    mobileEditor: () => s.renderRoot.querySelector('bx-mobile-screen')?.testApi() ?? null,
  };
}
