/**
 * shell-settings.js — the shell's one hook for its settings (D341): what
 * Settings opens, and the top bar's last button, whose menu has it with the
 * docs and the way out (meChip, D436).
 *
 * The window is xbind's own chrome, served with xbind
 * (/vendor/bx-settings.js and what it loads; docs/elements.md §The
 * settings window): this module builds the shell's own sections and hands
 * them to it, each an element of the shell's that it keeps current while
 * the window is open — Appearance (theme, this device, density, font size,
 * grid scale), Account (password, partitions), Devices (the app's devices,
 * bx-devices inline), Notifications (what was dismissed) and, for admins
 * and org admins, This screen (the workspace default, a share to an org).
 * The window adds xbind's own sections (sign-ins, the workspace agent's
 * preferences, the admin console) and owns the frame. The module is
 * imported on the chip's first press (or as the pointer comes over it); on
 * an xbind without it (a current shell on an older xbind) the chip opens
 * the small menu it always had, built from the same section elements.
 *
 *   followSettings(shell)  start: the font size from the prefs, the grid
 *                          scale's zoom hint, Esc for the small menu, the
 *                          window event bx-open-settings {section} (xbind's
 *                          chrome asking for a section: taken, cancelled) → stop
 *   settingsChip(shell)    the chip
 *   settingsLayer(shell)   the window (or the small menu), in the top bar
 *   openSettings(shell, section?)  open it, on a section when one is named;
 *                          → a promise, settled once it shows
 *   closeSettings(shell)   close it, focus back on the chip
 *   setGridScale, saveSettings, shareToOrg, loadGridScale: the settings'
 *                          own actions, which the shell's other parts call
 *   settingsTestApi(shell) the harness's handle (bx-shell's testApi)
 *
 * The font size is the person's (the prefs bucket `settings`, synced); the
 * grid scale is this browser's (D68: localStorage, one layout for everyone,
 * each device its own pixels per grid unit).
 */
import { html, nothing, render } from 'lit';
import { appearance } from '/vendor/bx-theme.js';
import { GRID } from './shell-kit.js';
import { appearanceRows } from './shell-appearance.js';
import { accountMenu, msgRow } from './shell-account.js';
import { notificationsRows, dismissedCount } from './shell-alerts.js';
import { openDevices } from './bx-devices.js';
import { publish, conflictDialog } from './rev-draft.js';
import { layoutFields } from './modes.js';
import { screenMode, orgMeta } from './shell-tabs.js';

const SETTINGS_PREF = 'settings'; // the person's workspace settings (font size)
const GRID_SCALE_KEY = 'xbin-grid-scale';
const ZOOM_TIP_KEY = 'xbin-zoom-tip';
const WINDOW = '/vendor/bx-settings.js';
const clampScale = (v) => Math.min(1.5, Math.max(0.5, Math.round((Number(v) || 1) * 20) / 20));

/** loadGridScale(): this browser's grid scale (D68), 0.5–1.5, 1 when unset. */
export function loadGridScale() {
  try { const v = localStorage.getItem(GRID_SCALE_KEY); return v ? clampScale(v) : 1; } catch { return 1; }
}

export function setGridScale(shell, v) {
  const k = clampScale(v);
  shell._gridScale = k;
  try { if (k === 1) localStorage.removeItem(GRID_SCALE_KEY); else localStorage.setItem(GRID_SCALE_KEY, String(k)); } catch { /* storage off: this session only */ }
}

// Browser zoom (ctrl/cmd +/−/0, ctrl-wheel, pinch) shrinks text along with
// the layout; the grid scale is the knob for the layout alone — say so once
// per browser (D68), with the way to the setting.
function zoomTip(shell) {
  if (shell._gridScale !== 1 || shell._zoomTipped) return;
  try { if (localStorage.getItem(ZOOM_TIP_KEY)) return; localStorage.setItem(ZOOM_TIP_KEY, '1'); } catch { /* storage off: once per load */ }
  shell._zoomTipped = true;
  shell._pushToast('grid scale', {
    level: 'info', action: () => openSettings(shell, 'appearance'),
    message: 'zooming the page? the workspace has its own grid scale in settings (top bar): it resizes the layout and keeps text sharp',
  }, 12000);
}

// ---- the font size: the person's, the whole workspace scaled (13 px = 100 %) ----
async function loadSettings(shell) {
  try {
    const r = await window.xbin?.fetch(`/api/xbin/prefs/${SETTINGS_PREF}`);
    if (r?.ok) {
      const s = await r.json();
      if (s && typeof s === 'object') shell._settings = { fontSize: 13, ...s };
    }
  } catch { /* defaults */ }
  applySettings(shell);
}

export function saveSettings(shell, patch) {
  shell._settings = { ...shell._settings, ...patch };
  applySettings(shell);
  if (shell._who?.readOnly) return; // applied here, saved nowhere (view-as, a preview)
  try {
    window.xbin?.fetch(`/api/xbin/prefs/${SETTINGS_PREF}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(shell._settings),
    });
  } catch { /* transient */ }
}

// The whole workspace scales via zoom; height and width are compensated so
// the zoomed shell still fits the viewport exactly, and --bxs-zoom
// tells what sizes itself by the viewport inside it (the settings window).
// Terminals counter an ambient zoom themselves (bx-terminal): the event
// lets them react at once instead of waiting for their ResizeObserver.
function applySettings(shell) {
  const fs = Math.max(9, Math.min(20, shell._settings?.fontSize || 13));
  const z = fs / 13;
  if (Math.abs(z - 1) < 0.01) {
    shell.style.zoom = ''; shell.style.height = ''; shell.style.width = '';
    shell.style.removeProperty('--bxs-zoom');
  } else {
    shell.style.zoom = String(z);
    shell.style.height = `calc(100vh / ${z})`;
    shell.style.width = `calc(100vw / ${z})`;
    shell.style.setProperty('--bxs-zoom', String(z));
  }
  window.dispatchEvent(new CustomEvent('bx-ambient-zoom', { detail: { zoom: z } }));
}

export function followSettings(shell) {
  shell._settings ??= { fontSize: 13 };
  shell._gridScale = loadGridScale();
  loadSettings(shell);
  let dpr = window.devicePixelRatio;
  // a browser zoom changes the pixel ratio with the screen unchanged
  const onResize = () => { if (window.devicePixelRatio !== dpr) { dpr = window.devicePixelRatio; zoomTip(shell); } };
  const onKey = (e) => {
    if ((e.ctrlKey || e.metaKey) && ['+', '-', '=', '0'].includes(e.key)) zoomTip(shell);
    // the small menu closes on Esc (the window handles its own)
    if (e.key === 'Escape' && !e.defaultPrevented && shell._settingsOpen && shell._settingsWin === false) { e.preventDefault(); closeSettings(shell); }
  };
  const onWheel = (e) => { if (e.ctrlKey) zoomTip(shell); };
  // xbind's chrome asks for a section (a launcher's "Coding agents settings", D340): the window, on it
  const onAsk = (e) => { const id = e.detail && e.detail.section; if (typeof id !== 'string' || !id) return; e.preventDefault(); openSettings(shell, id); };
  window.addEventListener('resize', onResize);
  window.addEventListener('keydown', onKey);
  window.addEventListener('wheel', onWheel, { passive: true });
  window.addEventListener('bx-open-settings', onAsk);
  return () => {
    window.removeEventListener('resize', onResize); window.removeEventListener('keydown', onKey); window.removeEventListener('wheel', onWheel);
    window.removeEventListener('bx-open-settings', onAsk);
  };
}

// ---- the window's module: imported once; false — an older xbind, the small menu ----
function loadWindow(shell) {
  if (shell._settingsLoad) return shell._settingsLoad;
  shell._settingsWin = null;
  shell._settingsLoad = import(WINDOW).then(() => { shell._settingsWin = true; }, () => { shell._settingsWin = false; })
    .then(() => { shell.requestUpdate(); return shell.updateComplete; });
  return shell._settingsLoad;
}

const windowEl = (shell) => (shell._settingsWin === true ? shell.renderRoot.querySelector('bx-settings') : null);

export function openSettings(shell, section = '') {
  shell._look = appearance();
  shell._settingsOpen = true;
  return loadWindow(shell).then(() => shell.updateComplete).then(async () => {
    const w = windowEl(shell);
    if (!w) return;
    if (section) w.show(section);
    await w.updateComplete;
    await w.whenReady();
  });
}

export function closeSettings(shell) {
  shell._settingsOpen = false;
  shell._settingsEls?.account?.querySelector('form.pw')?.reset(); // a typed password doesn't wait in a closed window
  shell.updateComplete.then(() => shell.renderRoot.querySelector('.top button.chip.me')?.focus());
}

// meChip(shell): the bar's last button: the person's menu, with their settings, the docs and the way out (D436)
export function meChip(shell) {
  const open = !!shell._menu?.me, w = shell._who, name = w?.kind === 'user' ? w.name || w.id : '';
  const signOut = () => fetch('/logout', { method: 'POST' }).then(() => location.reload());
  const menu = (e) => {
    const anchor = e.currentTarget.getBoundingClientRect();
    shell._menu = { me: true, x: anchor.left, y: anchor.bottom, anchor, sheet: shell._mobile, title: name, items: [
      ...(name && !shell._mobile ? [{ kind: 'header', label: name }] : []),
      { icon: 'settings', label: 'Settings', action: () => openSettings(shell) },
      { icon: 'doc', label: 'Docs', title: 'in a new tab', action: () => window.open('/docs/', '_blank', 'noopener') },
      { kind: 'sep' }, { icon: 'power', label: 'Sign out', action: signOut }] };
  };
  return html`<button class="chip me ${open || shell._settingsOpen ? 'on' : ''}" title="settings, docs, sign out" aria-label=${`${name ? `${name}: ` : ''}settings, docs, sign out`} aria-haspopup="menu"
    aria-expanded=${open ? 'true' : 'false'} @pointerenter=${() => loadWindow(shell)} @click=${(e) => (open ? (shell._menu = null) : menu(e))}><bx-icon name="person"></bx-icon></button>`;
}

// ---- the shell's sections ----

function appearanceSection(shell) {
  const fs = shell._settings?.fontSize || 13, k = shell._gridScale || 1;
  return html`${appearanceRows(shell)}
    <div class="bxs-row" data-setting="font-size">
      <div class="bxs-label"><span class="bxs-name" id="ap-fs">Font size</span>
        <span class="bxs-about">Scales the whole workspace, text and layout alike, on every device you use. 13 is 100 %.</span></div>
      <div class="bxs-ctl" role="group" aria-labelledby="ap-fs">
        <button class="bxs-step" title="smaller" aria-label="smaller text" ?disabled=${fs <= 9} @click=${() => saveSettings(shell, { fontSize: fs - 1 })}><bx-icon name="minus"></bx-icon></button>
        <span class="bxs-value" data-font-size>${fs}</span>
        <button class="bxs-step" title="larger" aria-label="larger text" ?disabled=${fs >= 20} @click=${() => saveSettings(shell, { fontSize: fs + 1 })}><bx-icon name="plus"></bx-icon></button>
        <span class="bxs-note bxs-num">${Math.round((fs / 13) * 100)} %</span>
        ${fs !== 13 ? html`<button class="quiet" data-reset-font @click=${() => saveSettings(shell, { fontSize: 13 })}>Reset</button>` : nothing}</div></div>
    <div class="bxs-row" data-setting="grid-scale">
      <div class="bxs-label"><span class="bxs-name" id="ap-gs">Grid scale</span>
        <span class="bxs-about">How large the tile layout draws in this browser. Text stays sharp; the layout itself stays the same for everyone.</span></div>
      <div class="bxs-ctl" role="group" aria-labelledby="ap-gs">
        <input type="range" min="0.5" max="1.5" step="0.05" .value=${String(k)} aria-label="grid scale"
          title="how large the tile layout renders in this browser; the layout itself is unchanged" @input=${(e) => setGridScale(shell, e.target.value)}>
        <span class="bxs-value gs" data-grid-scale>${k.toFixed(2)}×</span><span class="bxs-note bxs-num">${Math.round(GRID * k)} px cells</span>
        ${k !== 1 ? html`<button class="quiet" data-reset-scale @click=${() => setGridScale(shell, 1)}>Reset</button>` : nothing}</div></div>`;
}

// the account's partitions button wears the partitioned marker (shell-css.js partCss has it in the small menu)
const accountCss = html`<style>.parts .pm { display: inline-flex; width: 12px; height: 12px; color: var(--bx-part, #3FB5A3); } .parts .pm svg { width: 100%; height: 100%; }</style>`;

// Devices: the window shows them inline, a table (bx-devices inline); the small menu the two buttons it had
function devicesSection(shell, compact) {
  if (!compact) return html`<div class="bxs-block" data-setting="devices"><bx-devices inline></bx-devices></div>`;
  return html`<div class="bxs-row" data-setting="devices">
    <div class="bxs-label"><span class="bxs-name">Devices</span><span class="bxs-about">the xbin app on your phone: a QR code</span></div>
    <div class="bxs-ctl"><button class="act" data-add-device @click=${() => { closeSettings(shell); openDevices({ add: true }); }}>Add a device</button>
      <button class="act" @click=${() => { closeSettings(shell); openDevices(); }}>Devices…</button></div></div>`;
}

function screenSection(shell) {
  if (shell._activeOrgScreen || !shell._screen) {
    return html`<div class="bxs-row" data-setting="share"><div class="bxs-label"><span class="bxs-name">Share this screen</span>
      <span class="bxs-about">This is an organisation's shared screen. Open one of your own screens to share it.</span></div><div class="bxs-ctl"></div></div>${msgRow(shell, 'screen')}`;
  }
  const orgs = [...(shell._adminOrgs ?? [])];
  const org = orgs.includes(shell._shareOrg) ? shell._shareOrg : orgs[0];
  const targets = (shell._orgScreens ?? []).filter((s) => s.org === org);
  return html`
    ${shell._isAdmin ? html`<div class="bxs-row" data-setting="ws-default">
      <div class="bxs-label"><span class="bxs-name" id="sc-def">Workspace default</span>
        <span class="bxs-about">New people's first screen starts as a copy of this one, its tiles and its layout.</span></div>
      <div class="bxs-ctl"><button class="act" data-ws-default aria-describedby="sc-def" title="new users' first screen seeds from this layout (D37)" @click=${() => saveWsDefault(shell)}>Save as the default</button></div></div>` : nothing}
    ${orgs.length ? html`<div class="bxs-row bxs-start" data-setting="share">
      <div class="bxs-label"><span class="bxs-name" id="sc-share">Share to an organisation</span>
        <span class="bxs-about">Its members get this screen as a shared tab, read-only unless you widen its edit setting in the organisations tile. Replacing one keeps its place.</span></div>
      <div class="bxs-ctl col share" role="group" aria-labelledby="sc-share">
        <select id="share-org" class="bxs-field" aria-label="organisation" .value=${org} @change=${(e) => { shell._shareOrg = e.target.value; }}>
          ${orgs.map((o) => html`<option value=${o} ?selected=${o === org}>${o}</option>`)}</select>
        <select id="share-target" class="bxs-field" aria-label="as a new screen, or replacing one" title="create a new org screen, or replace an existing one with this layout (D55)">
          <option value="">As a new org screen</option>
          ${targets.map((s) => html`<option value=${s.id}>Replace "${s.name}" (rev ${s.rev ?? 1})</option>`)}</select>
        <span><button class="act" title="members of the org see it as a shared tab (read-only unless you widen its edit setting in the organisations tile)"
          @click=${() => shareToOrg(shell, org, shell._settingsEls?.screen?.querySelector('#share-target')?.value || '')}>Share screen</button></span></div></div>` : nothing}
    ${msgRow(shell, 'screen')}`;
}

// Screen sharing (D37): a ws-admin pins the CURRENT personal screen as the
// workspace default (what new users seed from); an org admin shares it to
// an org they administer (members get it as a tab).
async function saveWsDefault(shell) {
  const res = await publish('/api/xbin/screens/default', { tiles: shell._tiles, blocks: shell._screen?.blocks ?? [], ...layoutFields(shell._screen) });
  shell._menuMsg = res.status === 'ok' ? { ok: true, at: 'screen', text: 'Saved: new people start from this screen.' } : { ok: false, at: 'screen', text: res.message };
  setTimeout(() => { shell._menuMsg = null; }, 4000);
}

// Share the current personal screen: as a new org screen, or replacing an
// existing one in place (revisioned — a stale replace goes through the same
// conflict dialog as a draft save).
export async function shareToOrg(shell, org, targetId = '', force = false) {
  if (!org) return;
  const target = targetId ? (shell._orgScreens ?? []).find((s) => s.id === targetId && s.org === org) : null;
  // the layout goes with it (D193): its arrange always, its mode where this person may set one (org admins)
  const sc = shell._screen, lay = { tiles: shell._tiles, blocks: sc?.blocks ?? [], arrange: sc?.arrange ?? {} }, mode = screenMode(sc);
  const body = target
    ? { id: target.id, org, ...lay, ...(orgMeta(shell, target) ? { mode } : {}), rev: target.rev ?? 1, force }
    : { org, name: sc?.name || org, ...lay, mode };
  const res = await publish('/api/xbin/screens/org', body);
  const d = res.body ?? {};
  if (res.status === 'conflict' && target) {
    closeSettings(shell);
    shell._conflict = { kind: 'replace', id: target.id, org, spec: conflictDialog({ what: `"${target.name}"`, rev: d.rev,
      by: shell._whoLabel(d.screen?.updatedBy), at: d.screen?.updatedAt, baseRev: target.rev ?? 1, replace: true }) };
    return;
  }
  shell._menuMsg = res.status === 'ok'
    ? { ok: true, at: 'screen', text: target ? `Replaced "${target.name}": now rev ${d.rev}.` : `Shared to ${org}: its members see it as a tab.` }
    : { ok: false, at: 'screen', text: res.message };
  if (res.status === 'ok') shell._loadShared();
  setTimeout(() => { shell._menuMsg = null; }, 4000);
}

// [id, order, title, about(shell), rows(shell, compact), shown(shell)]
const isPerson = (s) => s._who?.kind === 'user';
const HOST = [
  ['appearance', 10, 'Appearance', () => 'How the workspace looks, on all your devices or in this browser alone.', appearanceSection],
  ['account', 20, 'Account', () => 'Who you are signed in as, and your password.', (s, c) => html`${c ? nothing : accountCss}${accountMenu(s)}`, isPerson],
  ['devices', 30, 'Devices', () => 'Phones and tablets signed in with the xbin app, each with a key of its own unlocked by Face ID.', devicesSection, isPerson],
  ['notifications', 70, 'Notifications', () => 'The warnings, grant requests, interfaces to bind, limit prompts and agent notices you dismissed.', notificationsRows],
  ['screen', 80, 'This screen', (s) => `Share the screen you are on${s._screen?.name ? `, ${s._screen.name},` : ''} with the workspace or an organisation.`,
    screenSection, (s) => !!(s._isAdmin || s._adminOrgs?.size)],
];

// hostSections(shell, compact) → [{id, group, order, title, about, el, count?, note?}]: each section's
// element (a div of the shell's, kept a whole page life) drawn now
function hostSections(shell, compact) {
  const els = shell._settingsEls ??= {};
  const out = [];
  for (const [id, order, title, about, rows, shown] of HOST) {
    if (shown && !shown(shell)) continue;
    const el = els[id] ??= Object.assign(document.createElement('div'), { className: 'bxs-host' });
    el.dataset.section = id;
    render(html`<div class="bxs-rows">${rows(shell, compact)}</div>`, el);
    const n = id === 'notifications' ? dismissedCount(shell) : 0;
    out.push({ id, group: 'you', order, title, about: about(shell), el, ...(n ? { count: n, note: `${n} dismissed` } : {}) });
  }
  return out;
}

// the small menu: today's, for a shell on an xbind without the window
function smallMenu(shell) {
  const secs = hostSections(shell, true);
  return html`<div class="ctx-backdrop" @pointerdown=${() => closeSettings(shell)}></div>
    <div class="wsmenu" role="dialog" aria-label="settings" data-settings-menu>
      <div class="hd">Settings</div>
      ${secs.map((s) => html`<div class="hd">${s.title}</div>${s.el}`)}
    </div>`;
}

export function settingsLayer(shell) {
  const open = !!shell._settingsOpen, w = shell._settingsWin;
  if (w === false) return open ? smallMenu(shell) : nothing;
  if (w !== true) return nothing; // not loaded (yet)
  if (open) shell._settingsLast = hostSections(shell, false);
  return html`<bx-settings ?open=${open} .me=${shell._who} .hostSections=${shell._settingsLast || []}
    @bx-settings-close=${() => closeSettings(shell)}></bx-settings>`;
}

export function settingsTestApi(shell) {
  return {
    // openSettings(section?): the window (or the small menu) open, on that section; awaits its showing
    openSettings: (section) => openSettings(shell, section || ''),
    closeSettings: () => closeSettings(shell),
    get settingsOpen() { return !!shell._settingsOpen; },
    // 'window' | 'menu' (an xbind without the window) | 'loading' | '' (never opened)
    get settingsKind() { const w = shell._settingsWin; return w === true ? 'window' : w === false ? 'menu' : w === null ? 'loading' : ''; },
    settingsWindow: () => windowEl(shell)?.testApi() ?? null,
    get gridScale() { return shell._gridScale; },
    setGridScale: (k) => setGridScale(shell, k),
    get fontSize() { return shell._settings?.fontSize || 13; },
  };
}
