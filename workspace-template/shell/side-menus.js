// shell/side-menus.js — the menus of the sidebar's sections, folders and
// screen rows (D405), over the shell `s`: what each header's ⋯ and +, a
// folder's and a screen's ⋯ (right click, long press) do. A tile's row has
// the tile's own menu (menus.js, bx-shell's _openTileMenu).
import { addScreen, screenItems } from './shell-tabs.js';
import { views, pullOut, putBack } from './side-model.js';
import { newMobile, mobileCopy, mobileMenu } from './shell-mobile.js';
import { groupItems } from './shell-tabgroups.js';
import { askIcon } from './shell-icon-pick.js';

function show(s, items, title, e, anchor) {
  s._menu = { items, x: e?.clientX ?? anchor?.left ?? 0, y: e?.clientY ?? anchor?.bottom ?? 0, anchor: anchor ?? null, sheet: s._mobile, title };
}

/** create(s, section): a header's + */
export function create(s, sec) {
  if (sec === 'tiles') s._newTileDialog(); else if (sec === 'mobile') newMobile(s); else { addScreen(s); if (s._mobile) s._drawer = false; }
}

// a section's place: a pane of its own, or the tabs
function placeItem(s, sec) {
  const v = views(s._side), out = pullOut(s._side, sec);
  if (v.split.includes(sec)) return [{ icon: 'chevron-up', label: 'Back into the tabs', action: () => s._saveSide(putBack(s._side, sec)) }];
  return out ? [{ icon: 'split', label: 'Split view', title: 'a pane of its own under the tabs; dragging its tab into the list does the same', action: () => s._saveSide(out) }] : [];
}
/** viewMenu(s, section, at): a switcher tab's right click. */
export function viewMenu(s, sec, e) { const items = placeItem(s, sec); if (items.length) show(s, items, '', e, null); }

/** sectionMenu(s, section, anchor, curated): a header's ⋯. curated: the shared folder sets this person may edit. */
export function sectionMenu(s, sec, anchor, curated = []) {
  const items = [{ icon: 'folder', label: 'New folder…', title: 'a folder of your own: only you see it, and nothing moves on disk', action: () => s._addFolder(s._folderCtx('top'), { for: sec }) }];
  if (sec === 'tiles') {
    for (const c of curated) items.push({ icon: 'pencil', label: `Edit the shared folders: ${c.label}`, title: 'everyone there sees them', action: () => s._enterFolderEdit(c.scope) });
    if (s._hiddenCount) items.push({ kind: 'sep' }, { icon: 'eye', label: 'Show switched-off tiles', hint: String(s._hiddenCount), checked: !!s._showHidden,
      title: 'disabled and hidden tiles are on no screen; an admin enables them in the admin console, a tile\'s manager from its menu here', action: () => { s._showHidden = !s._showHidden; } });
  }
  if (sec === 'mobile') {
    const web = [...s._screens, ...(s._orgScreens ?? [])];
    if (web.length) items.push({ icon: 'device', label: 'From a web screen', title: 'a new mobile screen with its tiles, in reading order', items: web.map((w) => ({ label: w.name, hint: w.org ?? '', action: () => mobileCopy(s, w.id) })) });
  }
  const place = placeItem(s, sec);
  if (place.length) items.push({ kind: 'sep' }, ...place);
  show(s, items, '', null, anchor);
}

/** folderMenu(s, e, folder, ctx, section, anchor): a folder's ⋯, for who may change it. */
export function folderMenu(s, e, f, ctx, sec, anchor) {
  show(s, [
    { icon: 'pencil', label: 'Rename…', action: () => s._folderDialog(f, ctx) },
    { icon: 'tag', label: 'Icon…', action: () => askIcon(s, { value: f.icon ?? '', title: f.name, at: anchor ? { anchor } : { x: e?.clientX ?? 0, y: e?.clientY ?? 0 } },
      (icon) => s._folderCtx(ctx.key).mutate((fs) => fs.map((x) => (x.id === f.id ? { ...x, icon } : x)))) },
    { icon: 'folder', label: 'New folder inside…', action: () => s._addFolder(ctx, { parent: f.id, ...(ctx.shared ? {} : { for: sec }) }) },
    ...((f.parent ?? null) ? [{ icon: 'arrow-left', label: 'Move to the top level', action: () => s._unnestFolder(f.id, ctx) }] : []),
    { kind: 'sep' },
    { icon: 'trash', label: 'Delete the folder', danger: true, title: 'what it holds goes back to its place in the tree', action: () => s._deleteFolder(f, ctx) },
  ], f.name, e, anchor);
}

/** screenMenu(s, e, screen, {mobile, folderId, item, anchor}): a screen row's ⋯, the same as its tab's. */
export function screenMenu(s, e, sc, { mobile, folderId, item, anchor }) {
  const folder = folderId ? () => s._fileInto('', item, s._folderCtx('top')) : null;
  const at = anchor ? { anchor } : { x: e?.clientX ?? 0, y: e?.clientY ?? 0 }, group = groupItems(s, sc.id);
  show(s, mobile ? mobileMenu(s, sc, { folder, group, at }) : screenItems(s, sc.org ? 'org' : 'personal', sc, { folder, at }), sc.name, e, anchor);
}
