/**
 * settings-sections.js — xbind's own sections of the settings window (D341;
 * settings-registry.js lists them), loaded with the first of them shown:
 *
 *   Sign-ins          <bx-agent-signin view="manage" bare>: the saved
 *                     coding-agent sign-ins at the window's width (the
 *                     Agent tab's "Sign-ins…" still opens its dialog); the
 *                     navigation counts the ones that need signing in again
 *   Workspace agent   <bx-agent-prefs layout="settings">: the dock's
 *                     Preferences, the same element on the document's one
 *                     store (agent-chrome-store.js), for a person who has a
 *                     workspace agent (the dock's own states: not before
 *                     setup, not for someone without one)
 *   Coding agents     the badge of Workspace → Coding agents (its element is
 *                     harness-admin.js's; You → Coding agents harness-prefs.js's)
 *   Notifications     its needs-you mark while push is off, the person may
 *                     turn it on and a phone of theirs waits (D396; its
 *                     element is inbox-prefs.js's)
 *   Admin console     <bx-settings-admin>: one row that opens the admin
 *                     console tile — in a shell, on the person's screen
 *                     (bx-open-tile, as a link names a tile); anywhere
 *                     else, the link /?tile=tiles/admin
 */
import { LitElement, html } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';

const get = (path) => fetch('/api/xbin' + path, { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null)).catch(() => null);

export async function signinsEl() {
  await import('/vendor/agent-signin.js');
  const el = document.createElement('bx-agent-signin');
  el.setAttribute('view', 'manage');
  el.setAttribute('bare', '');
  return el;
}

/** signinsBadge() → {count, needs}: the saved sign-ins that were refused or expired — each needs signing in again. */
export async function signinsBadge() {
  const d = await get('/agent/signins');
  const now = Date.now();
  const n = ((d && d.harnesses) || []).flatMap((h) => h.signins || []).filter((s) => s.refusedAt || (s.expiresAt && s.expiresAt <= now)).length;
  return n ? { count: n, needs: true } : null;
}

/**
 * harnessBadge() → {count, needs, note}: the coding agents with an update
 * (needs: one failed). ?peek=1 — reading it here is no visit to the
 * section, so it starts no check (docs/protocol/harnesses.md).
 */
export async function harnessBadge() {
  const [v, w] = await Promise.all([get('/agent/harnesses?peek=1'), import('/vendor/harness-words.js')]);
  return v ? w.badgeOf(v) : null;
}

/**
 * notificationsBadge() → {needs, note} | null: Notifications waits for this
 * person when they can turn phone notifications on and a phone of theirs is
 * registered while they are off (D396, push-model.js pushNeedsYou); the note
 * is xbind's sentence. Nothing for anyone else, or where xbind has no GET
 * /push/status. The Notifications row's Turn on asks for it again.
 */
export async function notificationsBadge() {
  const [st, m] = await Promise.all([get('/push/status'), import('/vendor/push-model.js')]);
  return m.pushNeedsYou(st) ? { needs: true, note: String(st.words || '') } : null;
}

/** agentShown(ctx): the person has a workspace agent to set (the dock's states but hidden and setup). */
export async function agentShown(ctx) {
  let words;
  try { words = await import('/vendor/agent-chrome-words.js'); } catch { return false; }
  const [state, llm] = await Promise.all([get('/delegate/state'), get('/llm')]);
  const st = words.dockState({ state, llm, me: ctx.me });
  return st !== 'hidden' && st !== 'setup' && st !== 'offline';
}

export async function agentEl() {
  await import('/vendor/bx-agent-panels.js');
  const el = document.createElement('bx-agent-prefs');
  el.setAttribute('layout', 'settings');
  return el;
}

export const ADMIN_TILE = 'tiles/admin';

// the admin console's one row: light DOM, so it wears the window's rows
class BxSettingsAdmin extends LitElement {
  createRenderRoot() { return this; }

  _open(e) {
    // a shell takes it (shell-route.js: the tile on the person's screen) and the window closes; anywhere else the link goes
    const ask = new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: ADMIN_TILE } });
    window.dispatchEvent(ask);
    if (!ask.defaultPrevented) return;
    e.preventDefault();
    this.settings?.close();
  }

  render() {
    return html`<div class="bxs-rows">
      <div class="bxs-row" data-setting="admin-console">
        <div class="bxs-label"><span class="bxs-name" id="adm-console">Admin console</span>
          <span class="bxs-about">Opens <code>${ADMIN_TILE}</code> on your screen: users, organisations, grants, bindings, tiles, limits and the workspace's settings.</span></div>
        <div class="bxs-ctl"><a class="bxs-btn" data-open-admin href=${`/?tile=${ADMIN_TILE}`} aria-describedby="adm-console" @click=${(e) => this._open(e)}>
          <bx-icon name="arrow-right"></bx-icon>Open the admin console</a></div>
      </div>
    </div>`;
  }
}
if (!customElements.get('bx-settings-admin')) customElements.define('bx-settings-admin', BxSettingsAdmin);

export async function adminEl() { return document.createElement('bx-settings-admin'); }
