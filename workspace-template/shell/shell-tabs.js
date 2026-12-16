/**
 * shell-tabs.js — the shell's screen tabs (D187): the strip, its gestures
 * and the screen actions behind them. On a wide screen the strip sits in
 * the top bar, between the mark and the settings chip, scrolling sideways
 * when the tabs don't fit and keeping the active one in view; below 820px it
 * stays a row of its own under the bar (which holds the menu button and the
 * mark). Drag a tab to reorder it, or into a sidebar folder to park it;
 * double-click to rename; right-click for its menu — Rename…, Add heading /
 * Add text (D192, shell-blocks.js), the screen's Layout (Canvas · Fixed
 * width · Document · Tiled, D187/D193, modes.js, and Mobile copy: a new
 * mobile screen of the xbin app's with this screen's tiles, D348), Emoji…
 * (the screen's own, shown before its name here and in the sidebar, D348),
 * Close. An org screen's name, emoji and mode are its org admins'
 * (meta-only PUT /screens/org, never a revision).
 * Extracted from bx-shell, which is at its size budget: bx-shell renders
 * tabStrip(this) and calls revealActiveTab(this) after each update; the
 * state (_screens, _orgScreens, _tabOrder, _hiddenOrg, _active) stays there.
 */
import { html, nothing } from 'lit';
import { worstStatus, statusIcon } from './shell-kit.js';
import { addItems } from './blocks.js';
import { addBlock } from './shell-blocks.js';
import { MODES, MODE_INFO, screenMode, screenIcon } from './modes.js';
import { closeMobile, mobileCopy } from './shell-mobile.js';

const uid = () => Math.random().toString(36).slice(2, 9);

export { screenMode }; // modes.js: canvas | fixed | doc | tiled

// May this person rename an org screen, or change its layout? Its org's
// admins and workspace admins — the server's rule for meta changes.
export const orgMeta = (s, os) => !!(s._isAdmin || s._adminOrgs?.has(os.org));

const orgPut = async (s, os, patch, what) => {
  try {
    const r = await fetch('/api/xbin/screens/org', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: os.id, org: os.org, ...patch }),
    });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) s._pushToast(os.org, { level: 'error', message: d.error ?? `${what} failed (${r.status})` });
  } catch { /* offline: the reload below shows what holds */ }
  s._loadShared();
};

// addScreen(s, mode): a new screen, Tiled unless asked otherwise (D205; the
// harness asks for a canvas where a pass needs one). Screens already made
// keep whatever mode they have.
export function addScreen(s, mode = 'tiled') {
  const n = { id: uid(), name: `Screen ${s._screens.length + 1}`, tiles: [], ...(MODES.includes(mode) && mode !== 'canvas' ? { mode } : {}) };
  s._screens = [...s._screens, n];
  s._active = n.id;
  s._save();
}

export async function renameScreen(s, id) {
  const os = (s._orgScreens ?? []).find((x) => x.id === id);
  if (os) { // org screens: an org-admin act, meta-only (never bumps the revision)
    if (!orgMeta(s, os)) return;
    const name = prompt('Org screen name:', os.name);
    if (name == null || !name.trim() || name.trim() === os.name) return;
    await orgPut(s, os, { name: name.trim() }, 'rename');
    return;
  }
  const cur = s._screens.find((x) => x.id === id);
  const name = prompt('Screen name:', cur?.name ?? '');
  if (name == null || !name.trim()) return;
  s._screens = s._screens.map((x) => x.id === id ? { ...x, name: name.trim() } : x);
  s._save();
}

// setScreenMode(s, id, mode): one screen's mode (modes.js). A personal
// screen keeps it in the layout pref (`mode`, absent for the canvas); an
// org screen on the server, for everyone, by those who may rename it. The
// tiles are untouched either way: each mode reads its own fields (Document
// its rows from `doc`, or reading order where there is none; Fixed width
// `fixed`, or the canvas place where there is none; Tiled the screen's
// arrange.tiling), so switching back shows the last mode as it was.
export async function setScreenMode(s, id, mode) {
  const m = MODES.includes(mode) && mode !== 'canvas' ? mode : undefined;
  const os = (s._orgScreens ?? []).find((x) => x.id === id);
  if (os) {
    if (!orgMeta(s, os) || screenMode(os) === screenMode({ mode: m })) return;
    s._orgScreens = s._orgScreens.map((x) => x.id === id ? { ...x, mode: m } : x); // at once; the reload confirms
    await orgPut(s, os, { mode: m ?? 'canvas' }, 'layout change');
    return;
  }
  s._screens = s._screens.map((x) => {
    if (x.id !== id) return x;
    const n = { ...x };
    if (m) n.mode = m; else delete n.mode;
    return n;
  });
  s._save();
}

export function closeScreen(s, id) {
  if (s._visibleTabs().length <= 1) return; // keep at least one open tab
  // A screen parked in the folder tree: closing the TAB just parks it (the
  // layout stays, restorable from the tree) instead of deleting it.
  if (s._isTracked(id)) {
    s._screens = s._screens.map((x) => x.id === id ? { ...x, parked: true } : x);
    if (s._active === id) s._active = s._visibleTabs()[0].id;
    s._save();
    return;
  }
  const cur = s._screens.find((x) => x.id === id);
  const what = [cur.tiles.length ? `${cur.tiles.length} tile(s)` : '', cur.blocks?.length ? `${cur.blocks.length} heading(s) and text` : '']
    .filter(Boolean).join(' and '); // blocks are content too (D192)
  if (what && !confirm(`Close screen "${cur.name}" and its ${what}?`)) return;
  s._screens = s._screens.filter((x) => x.id !== id);
  if (s._active === id) s._active = (s._visibleTabs()[0] ?? s._tabList()[0])?.id ?? '';
  s._save();
}

// Hide an org tab for me only; it stays listed under its org in the sidebar.
export function hideOrgTab(s, id) {
  if (s._visibleTabs().length <= 1) return;
  s._hiddenOrg = { ...(s._hiddenOrg ?? {}), [id]: true };
  if (s._active === id) s._active = s._visibleTabs()[0].id;
  s._save();
}

// Reorder tabs (personal and org alike) — the order is personal state.
function moveScreen(s, dragId, beforeId) {
  if (dragId === beforeId) return;
  const ids = s._tabList().map((t) => t.id);
  if (!ids.includes(dragId)) return;
  const rest = ids.filter((x) => x !== dragId);
  const i = beforeId ? rest.indexOf(beforeId) : -1;
  const at = i < 0 ? rest.length : i;
  s._tabOrder = [...rest.slice(0, at), dragId, ...rest.slice(at)];
  s._save();
}

// layoutItems(s, screen, kind): the menu's Layout lines for one screen —
// Canvas · Fixed width · Document · Tiled, the current one checked;
// disabled on an org screen for those who may not rename it — and Mobile
// copy (D348): a NEW mobile screen of the person's from this one's tiles,
// in reading order (mobile-order.js); this screen stays as it is.
export function layoutItems(s, sc, kind) {
  if (!sc) return [];
  const may = kind !== 'org' || orgMeta(s, sc), cur = screenMode(sc);
  const hint = may ? '' : 'org admins';
  return [{ kind: 'header', label: 'Layout' }, ...MODES.map((m) => ({ ...MODE_INFO[m], checked: cur === m, disabled: !may, hint,
    action: () => setScreenMode(s, sc.id, m) })), { kind: 'sep' },
  { icon: 'device', label: 'Mobile copy', hint: 'new mobile screen', title: 'a new mobile screen for the xbin app with this screen\'s tiles, in reading order; this screen stays as it is',
    action: () => mobileCopy(s, sc.id) }];
}

// Emoji… (D348): one emoji for the screen, or none — a personal screen's in
// the layout, an org screen's meta-only for its org admins. bx-dialog asks;
// a value that isn't one emoji (modes.js screenIcon) asks again with why.
export function iconDialog(s, id, value = null, error = '') {
  const os = (s._orgScreens ?? []).find((x) => x.id === id), sc = os ?? s._screens.find((x) => x.id === id);
  if (!sc || (os && !orgMeta(s, os))) return;
  s._iconEdit = { id, spec: { title: `Emoji for ${sc.name}`, error,
    message: 'One emoji, shown before the screen\'s name in the tabs and the sidebar. Empty: none. (Your system\'s emoji picker: Win + . or Ctrl + Cmd + Space.)',
    fields: [{ name: 'icon', label: 'Emoji', value: value ?? screenIcon(sc), placeholder: 'none' }],
    buttons: [{ label: 'Cancel', value: null }, { label: 'Save', value: 'save', primary: true }] } };
  s.requestUpdate();
}
async function onIconDialog(s, { button, values }) {
  const e = s._iconEdit;
  s._iconEdit = null;
  s.requestUpdate();
  if (!e || button !== 'save') return;
  const v = String(values.icon ?? '').trim();
  if (v && !screenIcon({ icon: v })) { iconDialog(s, e.id, v, 'That is not one emoji.'); return; }
  const os = (s._orgScreens ?? []).find((x) => x.id === e.id);
  if (os) { await orgPut(s, os, { icon: v }, 'emoji'); return; } // "" clears
  s._screens = s._screens.map((x) => {
    if (x.id !== e.id) return x;
    const n = { ...x };
    if (v) n.icon = v; else delete n.icon;
    return n;
  });
  s._save();
}
export const iconDialogTpl = (s) => (s._iconEdit ? html`<bx-dialog open .spec=${s._iconEdit.spec}
  @bx-dialog-resolve=${(ev) => onIconDialog(s, ev.detail)}></bx-dialog>` : nothing);

// The tab's menu (right-click): Rename…, Add heading / Add text (onto that
// screen, which becomes the active one), Layout, Close / Hide.
function tabMenu(s, e, kind, sc) {
  e.preventDefault(); e.stopPropagation();
  const many = s._visibleTabs().length > 1;
  const os = kind === 'org' ? sc : null;
  const add = addItems({ orgScreen: os, draft: os ? s._orgDrafts?.[os.id] ?? null : null, tiled: screenMode(sc) === 'tiled' },
    { addBlock: (k) => { s._active = sc.id; addBlock(s, k); } });
  const items = [
    { icon: 'pencil', label: 'Rename…', disabled: kind === 'org' && !orgMeta(s, sc), hint: kind === 'org' && !orgMeta(s, sc) ? 'org admins' : '',
      action: () => renameScreen(s, sc.id) },
    { icon: 'tag', label: 'Emoji…', disabled: kind === 'org' && !orgMeta(s, sc), hint: kind === 'org' && !orgMeta(s, sc) ? 'org admins' : screenIcon(sc),
      action: () => iconDialog(s, sc.id) },
    ...add, { kind: 'sep' }, ...layoutItems(s, sc, kind), { kind: 'sep' },
    kind === 'org'
      ? { icon: 'eye-slash', label: 'Hide from my tabs', disabled: !many, action: () => hideOrgTab(s, sc.id) }
      : { icon: 'xmark', label: 'Close', disabled: !many, action: () => closeScreen(s, sc.id) },
  ];
  s._menu = { items, x: e.clientX, y: e.clientY, anchor: null, sheet: s._mobile, title: sc.name };
}

// revealActiveTab(s): after a render, scroll the strip so the active tab is
// in view — only when the active tab changed, so a strip the person
// scrolled by hand stays where they put it.
const shown = new WeakMap();
export function revealActiveTab(s) {
  const strip = s.renderRoot?.querySelector('.tabs');
  const on = strip?.querySelector('.tab.on');
  if (!on || shown.get(s) === s._active) return;
  shown.set(s, s._active);
  const a = on.offsetLeft - strip.offsetLeft, b = a + on.offsetWidth;
  if (a < strip.scrollLeft) strip.scrollLeft = a;
  else if (b > strip.scrollLeft + strip.clientWidth) strip.scrollLeft = b - strip.clientWidth;
}

// tabStrip(s): the strip — every visible tab, then +.
export function tabStrip(s) {
  const tabs = s._visibleTabs(), many = tabs.length > 1;
  return html`<div class="tabs" role="tablist" aria-label="screens" @wheel=${(e) => {
      const el = e.currentTarget; // a mouse wheel scrolls the strip sideways
      if (!e.deltaX && e.deltaY && el.scrollWidth > el.clientWidth) { el.scrollLeft += e.deltaY; e.preventDefault(); }
    }}>
    ${tabs.map(({ kind, s: sc }) => {
      const tst = worstStatus(s._status, (sc.tiles ?? []).map((t) => t.path));
      const draft = kind === 'org' ? s._orgDrafts?.[sc.id] : null;
      const mode = screenMode(sc), mi = MODE_INFO[mode], emoji = screenIcon(sc);
      const title = tst ? `${sc.name} — a tile here needs attention (${tst})`
        : kind === 'org'
          ? `org screen — shared with ${sc.org}${sc.canEdit ? ' (edit layout to change it for everyone)' : ' (read-only for you)'}${orgMeta(s, sc) ? ' · double-click to rename' : ' · managed by org admins'} · drag to reorder · close hides it for you · right-click for its layout`
          : 'drag to reorder · drag into a sidebar folder to park · double-click to rename · right-click for its layout';
      return html`
      <div class="tab ${sc.id === s._active && !s._mobileOpen ? 'on' : ''} ${tst ? 'st-' + tst : ''} ${kind === 'org' ? 'org' : ''}" draggable="true"
           role="tab" aria-selected=${sc.id === s._active && !s._mobileOpen ? 'true' : 'false'} data-screen=${sc.id}
           @click=${() => { s._active = sc.id; closeMobile(s); s._save(); }}
           @dblclick=${() => renameScreen(s, sc.id)}
           @contextmenu=${(e) => tabMenu(s, e, kind, sc)}
           @dragstart=${(e) => { e.dataTransfer.setData('application/bx-screen', sc.id);
             if (kind === 'org') e.dataTransfer.setData('application/bx-orgscreen', sc.id);
             e.dataTransfer.effectAllowed = 'move'; }}
           @dragover=${(e) => { if (e.dataTransfer.types.includes('application/bx-screen')) e.preventDefault(); }}
           @drop=${(e) => { e.preventDefault(); const d = e.dataTransfer.getData('application/bx-screen'); if (d) moveScreen(s, d, sc.id); }}
           title=${title}>
        ${emoji ? html`<span class="emo" title=${mode !== 'canvas' ? `${mi.label} layout` : ''}>${emoji}</span>`
          : mode !== 'canvas' ? html`<bx-icon class="mode" name=${mi.icon} label="${mi.label} layout" title="${mi.label} layout"></bx-icon>` : nothing}
        <span>${sc.name}</span>
        ${kind === 'org' ? html`<span class="ob">${sc.org}</span>` : nothing}
        ${kind === 'org' && !sc.canEdit ? html`<bx-icon class="ro" name="lock" label="read-only for you" title="read-only for you"></bx-icon>` : nothing}
        ${draft?.dirty ? html`<bx-icon class="dirty" name="pencil" label="unsaved draft" title="unsaved draft — Save and update for everyone"></bx-icon>` : nothing}
        ${tst === 'warn' || tst === 'error' ? statusIcon(tst) : nothing}
        ${many ? html`<button class="x" title=${kind === 'org' ? 'hide this org screen from my tabs (reopen it from the sidebar)' : 'close'}
          aria-label=${kind === 'org' ? `hide ${sc.name}` : `close ${sc.name}`}
          @click=${(e) => { e.stopPropagation(); kind === 'org' ? hideOrgTab(s, sc.id) : closeScreen(s, sc.id); }}><bx-icon name="xmark"></bx-icon></button>` : nothing}
      </div>`;
    })}
    <div class="tab add" role="button" tabindex="0" aria-label="new screen" @click=${() => addScreen(s)}
         @keydown=${(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); addScreen(s); } }} title="new screen"><bx-icon name="plus"></bx-icon></div>
  </div>${iconDialogTpl(s)}`;
}
