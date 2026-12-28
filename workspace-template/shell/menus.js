// shell/menus.js — the shell's context-menu item lists (bx-menu items, see
// web/bx-menu.js) as pure functions over a plain view of the shell's state
// plus an actions object. bx-shell.js builds both (_menuState/_menuActions)
// and renders the result; keeping the builders free of element state is
// what lets `make check` unit-test them (hack/menus.test.mjs): which lines
// an org screen's draft state shows, what "Open tile" lists and disables,
// what the admin block offers per lifecycle state. An item's icon is a
// glyph name of /vendor/bx-icons.js (D184), which bx-menu draws.
//
// state:
//   orgScreen   the active org screen {id, canEdit} or null (personal screen)
//   draft       its draft {dirty} or null
//   owners      [{value, label}] the caller may create tiles for (shell._ownerOptions)
//   components  [{path, state, template, owner}] from /components
//   tiles       [{path, float}] open on this screen
//   recent      recently opened paths, newest first
//   showHidden  the sidebar's show-hidden toggle (D42)
//   canMutate   the screen accepts layout changes (personal, or an org draft)
//   prs         {path: open change proposals}
//   canAdminTile(path)  ws-admin, org admin of the owner org, or user-owner (D24)
// actions (all fire AFTER bx-menu has closed):
//   enterEdit(id) saveOrgDraft(id) discardDraft(id) copyOrgScreen(id)
//   newTileDialog(name, error, owner, {fixed}) addScreen() fitWindows(persist)
//   openTile(path) toggle(path) togglePin(path) frameOpen(path, layout)
//   openFullPage(path) lifecycle(path, state) openAdminWin(path, section)
//   confirm(message) → boolean
//   deleteTile(path)  optional: Admin ▸ Delete… (D351, shell-delete.js); absent, no such line
// optional in state:
//   deployState(path, c)  a tile's deployments state (below); absent, the
//                         lookup shell-kit.js installs answers
//   layoutItems   the screen's Layout lines (shell-tabs.js), a submenu of
//                 the canvas menu (D187)
//   docMode       the screen is in Document mode (D187): a placed tile's
//                 menu gets its Row lines, acting through docCols(path, n),
//                 docStep(path, dir) and docFit(path)
//   docItems      the tiles and blocks the rows are read from (D192,
//                 blocks.js itemsOf); absent, the tiles
//   tiledItems    (path) → the Tiled mode's lines for a placed tile (D193,
//                 shell-tiled.js tiledMenu: Rotate split, Swap with
//                 sibling); null or absent off a Tiled screen
// maximized (a path or ''), minimized ([path…]): this browser tab's (D397, win-max.js)
// optional in actions:
//   maximize(path) (or back), minimize(path), bringBack(path)  the tile's window; absent (a phone), no such lines
//   topPin(path)    into the top bar or out of it (D437, shell-pins.js; state's topPins, a Set of paths, says which);
//                   absent, no such line
//   addBlock(kind)  the workspace section's Add heading or text ▸ (D192);
//                   absent, the section has no such row

import { COLS, docRows, where } from './doc-layout.js';
import { addItems } from './blocks.js';

// Lifecycle predicates over a /components entry (shared with the sidebar).
export const offloaded = (c) => c?.state === 'offloaded' || c?.state === 'offloaded-full';
export const hidden = (c) => c?.state === 'hidden';
// unlisted: a tile that is switched off — disabled, or hidden (D42) — is out
// of every listing the shell draws, for everyone: the sidebar (behind its
// show-hidden toggle), Open tile ▸ and the screens' cards. Its terminals and
// agent sessions keep working, and an admin enables it again in the admin
// console (the owner's ruling of 2026-12-16, D351). A screen keeps its place
// (shownTiles, keepUnlisted): enabling brings the card back where it was.
export const unlisted = (c) => c?.state === 'disabled' || c?.state === 'hidden';
const unlistedPaths = (components) => new Set((components ?? []).filter(unlisted).map((c) => c.path));
// gone: the paths the shell knows were deleted (shell-delete.js goneOf):
// no screen draws them either, and a screen keeps their place, so a
// restore brings the card back where it was (D351).
const offPaths = (components, gone) => {
  const off = unlistedPaths(components);
  for (const p of gone ?? []) off.add(p);
  return off;
};
// shownTiles(tiles, components, gone): a screen's tiles as drawn — an
// unlisted or deleted tile's left out, kept in the screen.
export function shownTiles(tiles, components, gone) {
  const off = offPaths(components, gone);
  return off.size ? (tiles ?? []).filter((o) => !off.has(o.path)) : (tiles ?? []);
}
// keepUnlisted(next, cur, components, gone): a change the canvas made — the
// whole array of what it draws — with the screen's unlisted and deleted
// tiles (cur) kept as they are, so a move or a close of another card never
// drops them.
export function keepUnlisted(next, cur, components, gone) {
  const off = offPaths(components, gone);
  if (!off.size) return next;
  const drawn = new Set((next ?? []).map((o) => o.path));
  return [...(next ?? []), ...(cur ?? []).filter((o) => off.has(o.path) && !drawn.has(o.path))];
}
// What the shell says when a tile is switched off (its tile menu, its
// popover and the admin console ask the same).
// deletable(path): not the workspace chrome (root, shell) nor an essential
// tile under tiles/ — xbind never deletes those; anything else may be
// asked, and the dialog says when this version refuses (a system
// component, a tile holding others, an offloaded one).
export const deletable = (path) => !!path && path !== 'root' && path !== 'shell' && !path.startsWith('tiles/');
export const disableQuestion = (path) => `Disable ${path}? It stops now and leaves everyone's screens; an admin enables it again in the admin console. Its terminals and agent sessions keep working.`;

// ---- tile deployments (docs/tile-deployments.md) ----
// Optional: an xbind without them sends none of this, and every menu is
// today's. A tile with a deployment record carries the primary summary on
// its /components row, `deployments: {primary, pinned, protected}`, the same
// for everyone who sees the row. The rest (the checkpoint a pinned primary
// runs, what the viewer may do) is the tile's deployments state, GET
// /api/xbin/deployments?tile=: undefined while not loaded, null when this
// xbind couldn't answer, else the state in the viewer's view.
let deployLookup = () => undefined;
// useDeployLookup(fn): shell-kit.js's per-page store answers fn(path, c),
// loading a state the first time a tile with a summary asks.
export const useDeployLookup = (fn) => { deployLookup = fn; };

const primaryOf = (st) => (st?.deployments || []).find((d) => d.name === (st.primary || 'main')) || null;
// deploySummary(c, state) → the primary summary, from the state once it is
// loaded (it is fresher than the row), else the row's; null for a tile
// without a record.
export function deploySummary(c, st) {
  if (!st) return c?.deployments || null;
  if (!st.record) return null;
  return { primary: st.primary || 'main', pinned: primaryOf(st)?.liveReload === false, protected: !!st.protectedPrimary };
}
// deployCheckpoint(state) → the checkpoint the primary is pinned to ('' unknown)
export const deployCheckpoint = (st) => primaryOf(st)?.checkpoint?.id || '';
// deployFailed(state) → the primary's last deploy failed
export const deployFailed = (st) => primaryOf(st)?.lastDeploy?.result === 'failed';
// deployHint(summary, state) → the primary's state in a few words
export function deployHint(sum, st) {
  const P = sum.primary || 'main', cp = deployCheckpoint(st);
  if (!sum.pinned) return `${P} follows the work tree`;
  return cp ? `${P} pinned to ${cp}` : `${P} pinned`;
}
// A viewer the state gives only the primary's facts (read access) has
// nothing to operate; while the state isn't known the window decides.
const mayOperate = (st) => !st || (st.view !== 'reader' && st.caller?.level !== 'read');

// ---- the deployment a tile's window shows (docs/tile-deployments.md) ----
// deployNames(state) → what a window may show, the primary first: every
// deployment the viewer's state lists ([] while unknown; a reader's state
// names the primary only, so it offers nothing to switch to).
export function deployNames(st) {
  if (!st?.record) return [];
  const P = st.primary || 'main', ds = (st.deployments || []).map((d) => d.name).filter(Boolean);
  return [P, ...ds.filter((n) => n !== P)];
}
// shownDeployment(want, state) → the non-primary deployment a window shows,
// or '' (the primary): a name the state no longer lists, or the primary's own
// (its alias), shows the primary; while the state is unknown the layout wins.
export function shownDeployment(want, st) {
  if (!want || st === undefined) return want || '';
  const P = st?.primary || 'main';
  return want !== P && deployNames(st).includes(want) ? want : '';
}
// deployMenu(path, c, state, shown, a) → the window head's ⇈ menu: which
// deployment the window shows (a pick; the primary follows the role, so a
// reassignment moves it), dev's full page, and the Deployments panel.
// a: {show(name|''), openPanel(), openPage(ref)}.
export function deployMenu(path, c, st, shown, a) {
  const sum = deploySummary(c, st), P = sum?.primary || 'main', names = deployNames(st);
  const byName = new Map((st?.deployments || []).map((d) => [d.name, d]));
  const items = [{ kind: 'header', label: 'This window shows' }];
  for (const n of names.length ? names : [P]) {
    const d = byName.get(n), cp = d?.checkpoint?.id || '';
    const hint = n === P ? `primary${sum?.pinned ? ` (${cp ? `pinned to ${cp}` : 'pinned'})` : ''}`
      : st?.liveReload === n ? 'live reload' : cp ? `pinned to ${cp}` : '';
    items.push({ label: n, mono: true, hint, checked: (shown || P) === n, action: () => a.show(n === P ? '' : n) });
  }
  if (shown) items.push({ icon: 'popout', label: `Open ${path}+${shown} full page`, action: () => a.openPage(`${path}+${shown}`) });
  if (sum && mayOperate(st)) items.push({ kind: 'sep' }, { icon: 'deploy', label: 'Deployments…', hint: deployHint(sum, st), action: a.openPanel });
  return items;
}

const tidy = (l) => l.replace(/^— | —$/g, '');
const base = (p) => p.slice(p.lastIndexOf('/') + 1);
const dir = (p) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '');

// The canvas (background) menu: org-screen draft lines, the workspace
// section, then the screen's own lines (Layout, bring windows on-screen).
export function canvasMenuItems(s, a) {
  const items = [];
  const os = s.orgScreen;
  if (os) {
    const d = s.draft;
    if (!d && os.canEdit) items.push({ icon: 'pencil', label: 'Edit this org screen', action: () => a.enterEdit(os.id) });
    if (d) {
      items.push({ icon: 'save', label: 'Save and update for everyone', disabled: !d.dirty, action: () => a.saveOrgDraft(os.id) });
      items.push({ icon: 'refresh', label: 'Discard draft', action: () => a.discardDraft(os.id) });
    }
    items.push({ icon: 'copy', label: 'Copy to my screens', action: () => a.copyOrgScreen(os.id) });
    items.push({ kind: 'sep' });
  }
  items.push(...workspaceItems(s, a));
  if (s.layoutItems?.length) {
    const cur = s.layoutItems.find((x) => x.checked);
    items.push({ kind: 'sep' }, { icon: 'doc', label: 'Layout', hint: cur?.label ?? '', items: s.layoutItems });
  } else items.push({ kind: 'sep' });
  items.push({ icon: 'restore', label: 'Bring windows on-screen', hint: 'pop-ups, floats', action: () => a.fitWindows(true) });
  return items;
}

// The workspace section (D247): the same four lines, in the same order and
// words, in the canvas menu and in every tile's menu — Open tile ▸, Create
// a new tile, Add heading or text ▸ (D192's two lines, folded), New screen.
// From a tile's menu the actions carry that tile, so what they open lands
// beside it (bx-shell _menuActions).
export function workspaceItems(s, a) {
  const items = [{ icon: 'window', label: 'Open tile', items: openTileItems(s, a) }];
  const owners = s.owners ?? [];
  if (owners.length >= 2) {
    items.push({ icon: 'plus', label: 'Create a new tile', items: owners.map((o) => ({
      label: tidy(o.label), action: () => a.newTileDialog('', '', o.value, { fixed: true }) })) });
  } else if (owners.length === 1) {
    items.push({ icon: 'plus', label: 'Create a new tile…', hint: tidy(owners[0].label),
      action: () => a.newTileDialog('', '', owners[0].value, { fixed: true }) });
  } else {
    items.push({ icon: 'plus', label: 'Create a new tile…', disabled: true, hint: s.ownerHint ?? 'org-only policy — ask an org admin' });
  }
  if (a.addBlock) { // headings and text, no tile (D192): one row, its two lines behind it
    const add = addItems(s, a), off = add.every((x) => x.disabled);
    items.push({ icon: 'doc', label: 'Add heading or text', hint: add[0].hint, disabled: off, items: add });
  }
  items.push({ icon: 'grid', label: 'New screen', action: () => a.addScreen() });
  return items;
}

// "Open tile ▸": a find box, the five most recent tiles that aren't on this
// screen yet, and every other readable tile behind the filter.
export function openTileItems(s, a) {
  const readable = (s.components ?? []).filter((c) => c.path !== 'root' && !c.template && !offloaded(c)
    && !unlisted(c));
  const byPath = new Map(readable.map((c) => [c.path, c]));
  const open = new Set((s.tiles ?? []).map((o) => o.path));
  const recent = (s.recent ?? []).filter((p) => byPath.has(p) && !open.has(p)).slice(0, 5);
  // a tile is listed by what it calls itself (its manifest's title, D194), found by that or its path
  const named = (p) => byPath.get(p)?.title || base(p);
  // tile: its icon in the row's icon place (D369; bx-menu)
  const row = (p, extra = {}) => ({ label: named(p), tile: p, keywords: `${p} ${byPath.get(p)?.title ?? ''}`.trim(), hint: dir(p), mono: !byPath.get(p)?.title,
    action: () => a.openTile(p), ...extra });
  const rest = readable.filter((c) => !recent.includes(c.path)).sort((x, y) => named(x.path).localeCompare(named(y.path)));
  return [
    { kind: 'input', placeholder: 'Find a tile…', empty: 'No tile matches', hint: 'Type to find a tile — recently opened ones list here' },
    ...(recent.length ? [{ kind: 'header', label: 'Recent' }, ...recent.map((p) => row(p))] : []),
    ...rest.map((c) => row(c.path, open.has(c.path) ? { quiet: true, disabled: true, hint: 'open' } : { quiet: true })),
  ];
}

// Document mode's Row submenu (D187) for a placed tile (or block, D192): its row's width
// (1 · 2 · 4 columns: wider pulls the next tiles up, narrower pushes the
// overflow down), Move up / Move down — the keyboard's way to arrange — and
// back to fitting its content after a fixed height was set.
export function rowItems(path, s, a) {
  const rows = docRows(s.docItems ?? s.tiles), at = where(rows, path);
  const row = at ? rows[at.row] : null, cols = row?.cols ?? 1, ro = !s.canMutate;
  const t = row?.tiles[at.col];
  return { icon: 'split', label: 'Row', hint: ro ? 'view mode' : `${cols} ${cols === 1 ? 'column' : 'columns'}`, disabled: ro || !row, items: [
    ...COLS.map((n) => ({ label: `${n} ${n === 1 ? 'column' : 'columns'}`, checked: n === cols, action: () => a.docCols(path, n) })),
    { kind: 'sep' },
    { icon: 'chevron-up', label: 'Move up', disabled: at?.row === 0 && row.tiles.length === 1, action: () => a.docStep(path, -1) },
    { icon: 'chevron-down', label: 'Move down', disabled: at?.row === rows.length - 1 && row.tiles.length === 1, action: () => a.docStep(path, 1) },
    ...(t?.doc?.h ? [{ kind: 'sep' }, { label: 'Fit height to content', hint: `${t.doc.h} px now`, action: () => a.docFit(path) }] : []),
  ] };
}

// openHere(path, s, a) → the line that opens a tile on the screen shown.
export const openHere = (path, { orgScreen: os, draft }, a) => ({ icon: 'plus', action: () => a.openTile(path),
  label: os && !os.canEdit ? 'Open on my screen' : os && !draft ? 'Open here (starts a draft)' : 'Open on this screen' });

// The tile menu (card head, sidebar row, or relayed from inside the tile):
// the four panels and the tile's own lines first, then the workspace
// section, then Admin ▸ (D247).
export function tileMenuItems(path, s, a) {
  const c = (s.components ?? []).find((x) => x.path === path);
  const state = c?.state ?? 'enabled';
  const tile = (s.tiles ?? []).find((o) => o.path === path);
  const open = !!tile;
  const items = [{ kind: 'grid', cells: [
    { icon: 'terminal', label: 'Terminal', title: `terminal on ${path}`, action: () => a.frameOpen(path, 'term') },
    { icon: 'list', label: 'Logs', title: 'backend logs', action: () => a.frameOpen(path, 'logs') },
    { icon: 'code', label: 'Source', title: 'code browser + review', action: () => a.frameOpen(path, 'code') },
    { icon: 'diff', label: 'Proposals', badge: s.prs?.[path] || null, title: 'change proposals from other tiles', action: () => a.frameOpen(path, 'prs') },
  ] }, { kind: 'sep' }];
  if (unlisted(c)) {
    // switched off: no screen draws its card, so there is none to open or
    // close (its place on a screen is kept); its panels — terminals
    // included — still open, and Admin ▸ enables it (D351)
  } else if (open) {
    items.push({ icon: 'xmark', label: 'Close on this screen', disabled: !s.canMutate, hint: s.canMutate ? '' : 'view mode',
      action: () => a.toggle(path) });
    items.push({ icon: tile?.float ? 'pin' : 'popout', label: tile?.float ? 'Pin to the grid' : 'Unpin into a window',
      disabled: !s.canMutate, action: () => a.togglePin(path) });
    // Maximize and Minimize (D397): this browser tab's view, so a shared screen's reader has them too
    if (a.maximize) items.push(s.maximized === path ? { icon: 'restore', label: 'Restore', action: () => a.maximize(path) }
      : { icon: 'maximize', label: 'Maximize', title: 'over the whole canvas; a double click on its title bar does the same', action: () => a.maximize(path) });
    if (a.minimize && tile.float) items.push(s.minimized?.includes(path) ? { icon: 'window', label: 'Bring back', hint: 'minimized', action: () => a.bringBack(path) }
      : { icon: 'minimize', label: 'Minimize', action: () => a.minimize(path) });
    if (s.docMode && !tile.float) items.push(rowItems(path, s, a));
    if (s.tiledItems && !tile.float) items.push(...s.tiledItems(path));
  } else {
    items.push(openHere(path, s, a));
  }
  items.push({ icon: 'popout', label: 'Open full page', action: () => a.openFullPage(path) });
  if (a.topPin && (s.topPins?.has(path) || !(unlisted(c) || offloaded(c)))) items.push({ icon: 'pin', label: s.topPins?.has(path) ? 'Unpin from the top bar' : 'Pin to the top bar',
    title: 'its icon in the top bar opens it over any screen', action: () => a.topPin(path) });
  // One line, never a fifth square (the phone sheet's grid is four columns):
  // the terminal window's Deployments layout, for a tile with a record.
  const st = (s.deployState ?? deployLookup)(path, c);
  const dsum = deploySummary(c, st);
  if (dsum && mayOperate(st)) {
    items.push({ icon: 'deploy', label: 'Deployments…', hint: deployHint(dsum, st), action: () => a.frameOpen(path, 'deployments') });
  }
  // the workspace section (D247), so a tile's menu reaches it where no
  // canvas shows (Tiled), and Admin ▸ under it: rare and partly dangerous
  items.push({ kind: 'sep' }, { kind: 'header', label: 'Workspace' }, ...workspaceItems(s, a));
  if (s.canAdminTile?.(path)) {
    items.push({ kind: 'sep' }, { icon: 'settings', label: 'Admin', hint: state !== 'enabled' ? state : '', items: adminItems(path, c, state, a) });
  }
  return items;
}

// Admin ▸ (D24; a submenu since D247): the lifecycle lines, then the
// admin window's sections. Disable takes a tile out of every listing
// (unlisted), as Hide did, so Hide is offered no more; a hidden tile is
// still offered Unhide.
function adminItems(path, c, state, a) {
  const items = [];
  if (state !== 'enabled') {
    items.push({ icon: 'play', label: state === 'hidden' ? 'Unhide' : 'Enable', action: () => a.lifecycle(path, 'enabled') });
  } else {
    items.push({ icon: 'pause', label: 'Disable', danger: true,
      action: () => a.confirm(disableQuestion(path)) && a.lifecycle(path, 'disabled') });
  }
  // Delete… (D351): the dialog shows the plan — or why this tile can't be
  // deleted — before anything is typed. Never for the chrome and the
  // essential tiles: they are how a workspace undoes things.
  if (a.deleteTile && deletable(path)) items.push({ icon: 'trash', label: 'Delete…', danger: true, action: () => a.deleteTile(path) });
  items.push({ kind: 'sep' });
  for (const [sec, label] of [['access', 'Access…'], ['runtime', 'Runtime…'], ['vault', 'Vault…'], ['grants', 'Roles & grants…'],
    ['interfaces', 'Interfaces…'], ['backup', 'Backup…'], ['cron', 'Cron…']]) {
    items.push({ icon: sec === 'access' ? 'settings' : '', label, action: () => a.openAdminWin(path, sec) });
  }
  return items;
}
