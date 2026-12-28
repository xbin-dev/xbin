/**
 * shell-tabgroups.js — tab groups in the shell `s` (D434): what the strip and
 * the sidebar do with them. The rules are tab-groups.js's (pure), the
 * dragging tab-drag.js's, the strip shell-tabs.js's, the sidebar's bracket
 * around a group bx-side.js's. A group is made by dropping a tab onto another,
 * or from a tab's menu; it asks for its name then. In the strip it is one tab
 * with a glyph of its own that unfolds to its tabs beside it. Closing a tab
 * keeps its place in the group; the group goes with its last screen, or by
 * Ungroup. In the sidebar it is where the person put it: the list, or a folder.
 * Pinned tabs and groups (D436) are kept here too, as they share the order.
 */
import { html, nothing } from 'lit';
import { worstStatus, statusIcon } from './shell-kit.js';
import { screenIcon, iconText, screenMode, MODE_INFO } from './modes.js';
import { closeMobile, mobileTabs, openMobile } from './shell-mobile.js';
import { mobileTabIds, orderTabs } from './side-model.js';
import { GROUP, NAME_MAX, readGroups, readPins, groupOf, byId, freeName, place, make, pin, landing } from './tab-groups.js';
import { askIcon, GROUP_ICON } from './shell-icon-pick.js';

const uid = () => Math.random().toString(36).slice(2, 9);
export const groupsOf = (s) => readGroups(s._side);
/** pinsOf(s) → the ids of the pinned tabs (D436), the layout's side.pinnedTabs. */
export const pinsOf = (s) => readPins(s._side, groupsOf(s));
/** frontId(s) → the screen shown: the mobile one over the web one. */
export const frontId = (s) => s._mobileOpen || s._active;
const mobileAll = (s) => [...(s._mobileScreens ?? []), ...(s._orgMobile ?? [])];

/** screenOf(s, id) → {kind, id, s: the screen, open: it is a tab}, or null. */
export function screenOf(s, id) {
  const own = s._screens.find((x) => x.id === id);
  if (own) return { kind: 'personal', id, s: own, open: !own.parked };
  const org = (s._orgScreens ?? []).find((x) => x.id === id);
  if (org) return { kind: 'org', id, s: org, open: !s._hiddenOrg?.[id] };
  const m = mobileAll(s).find((x) => x.id === id);
  return m ? { kind: 'mobile', id, s: m, open: mobileTabs(s).some((t) => t.id === id) } : null;
}
const screensOf = (s, g) => g.tabs.map((id) => screenOf(s, id)).filter(Boolean);
/** untouched(s, screen): nobody named it or put anything on it: it goes with its tab. */
export const untouched = (s, sc) => !sc.tiles.length && !sc.blocks?.length && !sc.icon && /^Screen \d+$/.test(sc.name ?? '') && !s._isTracked(sc.id);

// ---- writing: the groups are side.tabGroups, the order the layout's tabOrder ----
const model = (s) => ({ ids: orderTabs([...s._tabList(), ...mobileTabs(s)], s._tabOrder).map((t) => t.id), groups: groupsOf(s), pins: pinsOf(s) });
function keep(s, { ids, groups, pins }) {
  const gone = groupsOf(s).filter((g) => !groups.some((x) => x.id === g.id)).map((g) => GROUP + g.id);
  s._side = { ...s._side, tabGroups: groups, ...(pins && (pins.length || s._side.pinnedTabs) ? { pinnedTabs: pins } : {}),
    ...(gone.length ? { folders: (s._side.folders ?? []).map((f) => ({ ...f, items: f.items.filter((it) => !gone.includes(it)) })) } : {}) };
  if (ids) s._tabOrder = ids;
  s._save();
}
const patch = (s, id, p) => keep(s, { groups: groupsOf(s).map((g) => (g.id === id ? { ...g, ...p } : g)) });
/** forget(s, id): a screen deleted, out of its group (the caller saves). */
export function forget(s, id) {
  const groups = groupsOf(s);
  if (groupOf(groups, id)) keep(s, { groups: groups.map((g) => ({ ...g, tabs: g.tabs.filter((t) => t !== id) })).filter((g) => g.tabs.length) });
}
/** openTabs(s, ids): each a tab again, none brought to the front. */
export function openTabs(s, ids) {
  const has = (x) => ids.includes(x.id);
  if (s._screens.some((x) => x.parked && has(x))) s._screens = s._screens.map((x) => (x.parked && has(x) ? { ...x, parked: false } : x));
  if (ids.some((i) => s._hiddenOrg?.[i])) s._hiddenOrg = Object.fromEntries(Object.entries(s._hiddenOrg).filter(([i]) => !ids.includes(i)));
  const mob = mobileAll(s).filter(has).map((x) => x.id), open = mobileTabIds(s._side, mobileAll(s));
  if (mob.some((i) => !open.includes(i))) s._side = { ...s._side, mobileTabs: [...new Set([...open, ...mob])] };
  s._save();
}
/** toFront(s, id): the tab id shown, as a click on it does. */
export function toFront(s, id) {
  openTabs(s, [id]);
  if (screenOf(s, id)?.kind === 'mobile') { openMobile(s, id); return; }
  s._active = id;
  closeMobile(s);
  if (s._mobile) s._drawer = false;
  s._save();
}
// the tab of a group to show: the one shown last, else its first that is open, else its first
const lead = (s, g) => { const l = screensOf(s, g), open = l.filter((t) => t.open); return ((open.length ? open : l).find((t) => t.id === g.last) ?? open[0] ?? l[0])?.id ?? ''; };
/** noteFront(s): the shown tab is its group's last (kept with the save its opening made). */
export function noteFront(s) {
  const id = frontId(s), g = groupOf(groupsOf(s), id);
  if (g && g.last !== id) s._side = { ...s._side, tabGroups: groupsOf(s).map((x) => (x.id === g.id ? { ...x, last: id } : x)) };
}

/** toggleGroup(s, id): unfolded in the strip, showing the tab of it shown last; or folded, what is shown stays. */
export function toggleGroup(s, id) {
  const g = byId(groupsOf(s), id);
  if (!g) return;
  patch(s, id, { open: !g.open });
  if (!g.open && !g.tabs.includes(frontId(s))) toFront(s, lead(s, g));
}
/** openGroup(s, id): every tab of it in the strip, unfolded, the one shown last in front. */
export function openGroup(s, id) {
  const g = byId(groupsOf(s), id);
  if (!g) return;
  const front = lead(s, g);
  patch(s, id, { open: true });
  openTabs(s, g.tabs);
  if (!g.tabs.includes(frontId(s))) toFront(s, front);
  if (s._mobile) s._drawer = false;
}
const othersLeft = (s, g) => s._visibleTabs().some((t) => !g.tabs.includes(t.id)); // one web screen stays open
/** closeGroup(s, id): its tabs go, the screens stay in the sidebar, and the group with them. */
export function closeGroup(s, id) {
  const g = byId(groupsOf(s), id);
  if (!g || !othersLeft(s, g)) return;
  const inIt = (x) => g.tabs.includes(x.id), empty = s._screens.filter((x) => inIt(x) && untouched(s, x)).map((x) => x.id);
  if (s._mobileOpen && g.tabs.includes(s._mobileOpen)) closeMobile(s);
  s._screens = s._screens.filter((x) => !empty.includes(x.id)).map((x) => (inIt(x) ? { ...x, parked: true } : x));
  s._hiddenOrg = { ...(s._hiddenOrg ?? {}), ...Object.fromEntries((s._orgScreens ?? []).filter(inIt).map((x) => [x.id, true])) };
  s._side = { ...s._side, mobileTabs: mobileTabIds(s._side, mobileAll(s)).filter((i) => !g.tabs.includes(i)) };
  if (g.tabs.includes(s._active)) s._active = s._visibleTabs()[0]?.id ?? '';
  for (const i of empty) forget(s, i);
  s._save();
}
/** setPin(s, {tab} | {group}, on): pinned, its icon alone at the strip's start; or a tab like the others again. */
export function setPin(s, what, on) { if (what.tab) openTabs(s, [what.tab]); keep(s, pin(model(s), what, on)); }
/** ungroup(s, id): its tabs stand on their own, where they were. */
export const ungroup = (s, id) => keep(s, { ...model(s), groups: groupsOf(s).filter((g) => g.id !== id) });
/** join(s, id, tab, before): a tab into a group, before one of its tabs or at its end. */
export const join = (s, id, tab, before = null) => keep(s, place(model(s), { tab }, { before: before ? { tab: before } : null, group: id }));
/** leave(s, tab): out of its group, beside it. */
export function leave(s, tab) {
  const m = model(s), g = groupOf(m.groups, tab);
  if (!g) return;
  const next = m.ids.slice(Math.max(...g.tabs.map((t) => m.ids.indexOf(t))) + 1)[0];
  keep(s, place(m, { tab }, { before: next ? { tab: next } : null, group: '' }));
}

/** drop(s, drag, to): what tab-drag.js let go, where it showed it; from the sidebar it is a tab first. */
export function drop(s, drag, to) {
  const ids = drag.group ? byId(groupsOf(s), drag.group)?.tabs ?? [] : [drag.tab];
  if (drag.side) openTabs(s, ids);
  if (to.on && !to.group) { newGroup(s, [to.on.tab, drag.tab]); return; }
  const m = model(s), next = place(m, drag, landing(to, to.group ? byId(m.groups, to.group) : null));
  if (next.ids.join('\n') !== m.ids.join('\n') || JSON.stringify([next.groups, next.pins]) !== JSON.stringify([m.groups, m.pins])) keep(s, next);
}

// ---- its name ----
const dialog = (s, title, name, placeholder, go, more) => { s._groupEdit = { ...more, spec: { title, fields: [{ name: 'name', label: 'Name', value: name, placeholder }],
  buttons: [{ label: 'Cancel', value: null }, { label: go, value: 'go', primary: true }] } }; s.requestUpdate(); };
/** newGroup(s, tabs): asks for a name, then makes a group of them where the first of them is. */
export const newGroup = (s, tabs) => dialog(s, 'New tab group', '', freeName(groupsOf(s)), 'Group', { tabs });
export function renameGroup(s, id) { const g = byId(groupsOf(s), id); if (g) dialog(s, 'Rename the tab group', g.name, g.name, 'Rename', { id }); }
function onDialog(s, { button, values }) {
  const e = s._groupEdit;
  s._groupEdit = null;
  s.requestUpdate();
  if (!e || button !== 'go') return;
  const name = String(values.name ?? '').trim().slice(0, NAME_MAX);
  if (e.id) { if (name) patch(s, e.id, { name }); return; }
  keep(s, make(model(s), { id: uid(), name: name || freeName(groupsOf(s)), tabs: e.tabs, open: true }, e.tabs[0]));
}
export const groupDialogTpl = (s) => (s._groupEdit ? html`<bx-dialog open data-dialog="tab-group" .spec=${s._groupEdit.spec} @bx-dialog-resolve=${(ev) => onDialog(s, ev.detail)}></bx-dialog>` : nothing);

// ---- in the sidebar ----
/** listGroup(s, id, on): in the sidebar's list, or out of it and its folder. */
export function listGroup(s, id, on = true) {
  const g = byId(groupsOf(s), id);
  if (!g || !!g.listed === on) return;
  if (!on) s._side = { ...s._side, folders: (s._side.folders ?? []).map((f) => ({ ...f, items: f.items.filter((it) => it !== GROUP + id) })) };
  // it stands with the screens: their view comes up, unless they have a pane of their own
  if (on && !s._side.sec?.screens?.split) s._side = { ...s._side, tab: g.tabs.some((t) => screenOf(s, t)?.kind !== 'mobile') ? 'screens' : 'mobile' };
  patch(s, id, { listed: on });
}
/** sideGroups(s) → the groups in the sidebar, for bx-side: [{id, name, icon, shut, tabs: [{kind, id, s, open}], closed: some of them are no tab}]. */
export const sideGroups = (s) => groupsOf(s).filter((g) => g.listed).map((g) => { const tabs = screensOf(s, g); return { ...g, icon: screenIcon(g), tabs, closed: tabs.some((t) => !t.open) }; }).filter((g) => g.tabs.length);
/** the sidebar's acts on them (bx-shell's _sideActions) */
export const groupActions = (s) => ({
  openGroup: (id) => openGroup(s, id), foldGroup: (id, shut) => patch(s, id, { shut }), listGroup: (id) => listGroup(s, id),
  joinGroup: (id, tab, before) => join(s, id, tab, before), leaveGroup: (tab) => leave(s, tab),
  groupMenu: (e, id, anchor, folder) => showMenu(s, id, e, anchor, folder),
});

// ---- menus ----
const setIcon = (s, g, at) => askIcon(s, { value: screenIcon(g), title: g.name, at }, (icon) => patch(s, g.id, { icon }));
/** groupMenu(s, id, {at, folder}) → a group's menu, its tab's and its bracket's in the sidebar: its screens, then what is done with it. */
export function groupMenu(s, id, { at = {}, folder = null } = {}) {
  const g = byId(groupsOf(s), id);
  if (!g) return [];
  const list = screensOf(s, g), shown = frontId(s);
  return [
    ...list.map((t) => ({ icon: t.kind === 'mobile' ? 'device' : MODE_INFO[screenMode(t.s)].icon, label: t.s.name, hint: t.s.org ?? '', checked: t.id === shown, action: () => toFront(s, t.id) })),
    { kind: 'sep' },
    ...(list.some((t) => !t.open) ? [{ icon: 'window', label: 'Open all its tabs', action: () => openGroup(s, id) }] : []),
    { icon: 'pencil', label: 'Rename…', action: () => renameGroup(s, id) },
    { icon: 'tag', label: 'Icon…', action: () => setIcon(s, g, at) },
    { icon: 'pin', label: g.pinned ? 'Unpin' : 'Pin', title: g.pinned ? '' : 'its icon alone, at the start of the tabs', action: () => setPin(s, { group: id }, !g.pinned) },
    ...(folder ? [{ icon: 'folder', label: 'Take out of its folder', action: folder }] : []),
    g.listed ? { icon: 'minus', label: 'Take out of the sidebar', title: 'its screens stay there', action: () => listGroup(s, id, false) }
      : { icon: 'plus', label: 'Add to the sidebar', title: 'dragging its tab there does the same', action: () => listGroup(s, id) },
    { kind: 'sep' },
    { icon: 'split', label: 'Ungroup', title: 'its tabs stay, each on its own', action: () => ungroup(s, id) },
    ...(list.some((t) => t.open) ? [{ icon: 'xmark', label: 'Close', disabled: !othersLeft(s, g), title: 'closes its tabs; the screens stay in the sidebar', action: () => closeGroup(s, id) }] : []),
  ];
}
/** showMenu(s, id, e, anchor, folder): it, at the pointer or under the anchor. */
export function showMenu(s, id, e, anchor = null, folder = null) {
  const x = e?.clientX ?? anchor?.left ?? 0, y = e?.clientY ?? anchor?.bottom ?? 0;
  s._menu = { items: groupMenu(s, id, { at: anchor ? { anchor } : { x, y }, folder }), x, y, anchor, sheet: s._mobile, title: byId(groupsOf(s), id)?.name ?? '' };
}
/** tabItems(s, id) → a tab's own lines about where it stands: pinned or not, into a group or out of the one it is in. */
export function tabItems(s, id) {
  const groups = groupsOf(s), g = groupOf(groups, id), pinned = pinsOf(s).includes(id);
  const pins = { icon: 'pin', label: pinned ? 'Unpin' : 'Pin', title: pinned ? '' : 'its icon alone, at the start of the tabs', action: () => setPin(s, { tab: id }, !pinned) };
  if (g) return [pins, { icon: GROUP_ICON, label: 'Take out of its group', hint: g.name, action: () => leave(s, id) }];
  return [pins, { icon: GROUP_ICON, label: 'Tab group', title: 'dragging the tab onto another does the same', items: [
    { icon: 'plus', label: 'New group…', action: () => newGroup(s, [id]) },
    ...(groups.length ? [{ kind: 'sep' }, ...groups.map((x) => ({ icon: GROUP_ICON, label: x.name, action: () => { openTabs(s, [id]); join(s, x.id, id); } }))] : []),
  ] }];
}

// ---- its tab in the strip ----
/** groupTab(s, group, tabs, drag): the group's own tab, before its tabs (shell-tabs.js draws those while it is unfolded). */
export function groupTab(s, g, tabs, start) {
  const shown = tabs.find((t) => t.id === frontId(s)), on = !g.open && shown, icon = screenIcon(g);
  const st = g.open ? null : worstStatus(s._status, tabs.flatMap((t) => (t.s.tiles ?? []).map((x) => x.path)));
  const dirty = !g.open && tabs.some((t) => (t.kind === 'mobile' ? s._mobileDrafts?.[t.id]?.dirty : s._orgDrafts?.[t.id]?.dirty));
  const pinned = !!g.pinned; // (its icon alone: its own, else the group's glyph; the line under it while it is unfolded)
  return html`<div class="tab group ${g.open ? 'open' : ''} ${on ? 'on' : ''} ${pinned ? 'pin' : ''} ${st ? `st-${st}` : ''}" draggable="true" role="button" tabindex="0" data-group=${g.id}
      aria-expanded=${g.open ? 'true' : 'false'} aria-label=${`tab group ${g.name}`} title=${`${g.name}: ${tabs.map((t) => t.s.name).join(', ')}`}
      @click=${(e) => { if (e.detail < 2) toggleGroup(s, g.id); }} @dblclick=${() => renameGroup(s, g.id)}
      @keydown=${(e) => { if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); toggleGroup(s, g.id); } }}
      @auxclick=${(e) => { if (e.button === 1) { e.preventDefault(); closeGroup(s, g.id); } }}
      @contextmenu=${(e) => { e.preventDefault(); e.stopPropagation(); showMenu(s, g.id, e); }} @dragstart=${(e) => start(e, { group: g.id, pin: pinned })}>
    ${pinned && icon ? nothing : html`<bx-icon class="mode" name=${GROUP_ICON}></bx-icon>`}${icon ? html`<span class="emo" data-bx-content>${iconText(icon)}</span>` : nothing}${pinned ? nothing : html`<span class="gn">${g.name}</span>`}
    ${on && !pinned ? html`<span class="gs">${shown.s.name}</span>` : nothing}
    ${dirty && pinned ? html`<i class="dot" title="unsaved draft"></i>` : dirty ? html`<bx-icon class="dirty" name="pencil" label="unsaved draft" title="unsaved draft"></bx-icon>` : nothing}
    ${(st === 'warn' || st === 'error') && !pinned ? statusIcon(st) : nothing}
  </div>`;
}
